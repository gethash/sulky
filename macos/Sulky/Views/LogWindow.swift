import AppKit
import SulkyKit
import SwiftUI

/// The daemon's log in a window, for a daemon on another machine (board
/// 116): the app cannot open a file there, so Open Log reads it through the
/// API. Follow on the leading edge, the log's path and Copy on the
/// trailing one, the lines in mono with the time dim, a foot that says what
/// the window does. A daemon on this Mac keeps Console.app.
struct LogWindow: View {
    @Environment(AppModel.self) private var model
    @State private var log: LogWindowModel?
    /// The gallery's window.
    private let staged: LogWindowModel?

    init(staged: LogWindowModel? = nil) {
        self.staged = staged
        _log = State(initialValue: staged)
    }

    var body: some View {
        let host = model.remoteHost ?? (model.settings.sshHost.isEmpty ? nil : model.settings.sshHost)
        Group {
            if let log {
                content(log, host: host)
            } else {
                Color.clear
            }
        }
        .frame(minWidth: 640, minHeight: 360)
        .background(Palette.window)
        .navigationTitle(host.map { String(localized: "Log on \($0)", comment: "Window title: the log window of a daemon on another machine") }
            ?? String(localized: "Daemon Log", comment: "Window title: the log window while the daemon's host is unknown"))
        // A new socket is another daemon: its own connection, its own lines.
        .task(id: staged == nil ? model.settings.socketPath : "") {
            guard staged == nil else { return }
            log?.close()
            let l = LogWindowModel(socketPath: model.settings.socketPath)
            log = l
            await l.open()
        }
        .onDisappear {
            guard staged == nil else { return }
            log?.close()
            log = nil
        }
    }

    @ViewBuilder private func content(_ log: LogWindowModel, host: String?) -> some View {
        let place = host ?? String(localized: "the daemon's machine", comment: "Log window: the host while unknown")
        switch log.state {
        case .noLogFile:
            EmptyState(title: LocalizedStringResource("No log file on \(place)", comment: "Log window"),
                       message: String(localized: "This daemon was started without --log, so it writes to its terminal. sulky install and the app start it with a log file.", comment: "Log window: a daemon without a log file"))
        case .olderDaemon:
            EmptyState(title: LocalizedStringResource("No log from this daemon", comment: "Log window"),
                       message: String(localized: "The daemon on \(place) is older than this app and cannot send its log – update sulky there, or read ~/.sulky/logs/sulky.log on \(place).", comment: "Log window: a daemon without system.log"))
        case .failed(let error) where log.buffer.lines.isEmpty:
            EmptyState(title: LocalizedStringResource("The log could not be read", comment: "Log window"),
                       message: String(localized: "The daemon on \(place) did not send its log.", comment: "Log window"),
                       detail: error,
                       actions: [CardAction(title: LocalizedStringResource("Try Again", comment: "Log window"), role: .primary) { Task { await log.open() } }])
        default:
            VStack(spacing: 0) {
                head(log, host: host)
                Divider()
                LogTextView(buffer: log.buffer, follow: log.following)
                    .accessibilityIdentifier("log.lines")
                Divider()
                foot(log)
            }
        }
    }

    private func head(_ log: LogWindowModel, host: String?) -> some View {
        HStack(spacing: Space.s2) {
            Toggle(isOn: Binding(get: { log.following || log.state == .loading },
                                 set: { on in Task { if on { await log.open() } else { await log.pause() } } })) {
                Text("Follow", comment: "Log window: keep reading new lines")
            }
            .toggleStyle(.checkbox)
            .accessibilityIdentifier("log.follow")
            Spacer(minLength: Space.s2)
            if !log.path.isEmpty {
                Text(verbatim: pathLine(log.path, host: host))
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
            }
            Button {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(log.text, forType: .string)
            } label: { Text("Copy", comment: "Log window: copy every line shown") }
                .disabled(log.buffer.lines.isEmpty)
                .accessibilityIdentifier("log.copy")
        }
        .font(.style(.body))
        .padding(.horizontal, Space.s4)
        .padding(.vertical, Space.s2)
    }

    private func pathLine(_ path: String, host: String?) -> String {
        let short = model.pathDisplay(root: "").short(path)
        return host.map { String(localized: "\(short) on \($0)", comment: "Log window: the log's path on the daemon's host") } ?? short
    }

    private func foot(_ log: LogWindowModel) -> some View {
        let count = log.buffer.lines.count
        let (color, words): (Color, String) = switch log.state {
        case .following: (Palette.green, String(localized: "following · last \(count) lines · secrets show as [redacted]", comment: "Log window foot"))
        case .loading: (Palette.gray, String(localized: "reading…", comment: "Log window foot"))
        case .closed: (Palette.red, String(localized: "the connection ended – the lines up to then stay; Follow reads again", comment: "Log window foot"))
        case .failed(let e): (Palette.red, e)
        default: (Palette.gray, String(localized: "not following · \(count) lines · secrets show as [redacted]", comment: "Log window foot"))
        }
        return HStack(spacing: Space.s2) {
            Circle().fill(color).frame(width: Layout.smallDot, height: Layout.smallDot)
            Text(verbatim: words).lineLimit(1).truncationMode(.tail)
            Spacer(minLength: 0)
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .padding(.horizontal, Space.s4)
        .padding(.vertical, Space.s2)
        .accessibilityElement(children: .combine)
    }
}

/// The lines in a read-only text view: selectable across lines (⌘C), new
/// lines appended instead of drawn again, kept at the end while Follow is
/// on and the view was at the end.
struct LogTextView: NSViewRepresentable {
    let buffer: LogFollowBuffer
    let follow: Bool

    final class Coordinator {
        var generation = -1
        var dropped = 0
        /// The UTF-16 length of each line shown, with its newline.
        var lengths: [Int] = []
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        scroll.drawsBackground = false
        scroll.hasHorizontalScroller = true
        if let text = scroll.documentView as? NSTextView {
            text.isEditable = false
            text.isSelectable = true
            text.drawsBackground = false
            text.isRichText = false
            text.textContainerInset = NSSize(width: Space.s3, height: Space.s3)
            // Long lines scroll sideways instead of wrapping, as a log viewer does.
            text.isHorizontallyResizable = true
            text.textContainer?.widthTracksTextView = false
            text.textContainer?.containerSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
            text.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        }
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let text = scroll.documentView as? NSTextView, let storage = text.textStorage else { return }
        let c = context.coordinator
        let atEnd = scroll.documentVisibleRect.maxY >= text.bounds.maxY - 24
        storage.beginEditing()
        if c.generation != buffer.generation {
            storage.setAttributedString(Self.attributed(buffer.lines))
            c.lengths = buffer.lines.map { ($0 as NSString).length + 1 }
            c.generation = buffer.generation
            c.dropped = buffer.dropped
        } else {
            // Lines that fell off the front, then the new ones at the end.
            let off = buffer.dropped - c.dropped
            if off > 0 {
                let n = min(off, c.lengths.count)
                storage.deleteCharacters(in: NSRange(location: 0, length: c.lengths.prefix(n).reduce(0, +)))
                c.lengths.removeFirst(n)
                c.dropped = buffer.dropped
            }
            let new = buffer.lines.suffix(max(0, buffer.lines.count - c.lengths.count))
            if !new.isEmpty {
                storage.append(Self.attributed(Array(new)))
                c.lengths += new.map { ($0 as NSString).length + 1 }
            }
        }
        storage.endEditing()
        if follow, atEnd { text.scrollToEndOfDocument(nil) }
    }

    /// Mono lines, the leading `time=…` dim; nothing else is colored.
    static func attributed(_ lines: [String]) -> NSAttributedString {
        let font = NSFont.monospacedSystemFont(ofSize: TypeStyle.code.size, weight: .regular)
        let ink: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: NSColor(named: "ink") ?? .labelColor]
        let dim: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: NSColor(named: "dim") ?? .secondaryLabelColor]
        let out = NSMutableAttributedString()
        for line in lines {
            if line.hasPrefix("time="), let space = line.firstIndex(of: " ") {
                out.append(NSAttributedString(string: String(line[..<space]), attributes: dim))
                out.append(NSAttributedString(string: String(line[space...]) + "\n", attributes: ink))
            } else {
                out.append(NSAttributedString(string: line + "\n", attributes: ink))
            }
        }
        return out
    }
}
