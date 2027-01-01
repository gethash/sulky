import SulkyKit
import SwiftUI

/// The words of board 404's upload chips, strip and queue note.
enum UploadWords {
    /// What the meta of a chip says: the size and how far it is, ready, or
    /// why it failed (`host` is the daemon's machine, nil when not known).
    static func how(_ item: ComposerUploads.Item, host: String? = nil) -> String {
        let folder = item.kind == .folder
        switch item.phase {
        case .pending:
            let size = UploadSizeWords.size(item.total)
            return folder ? String(localized: "folder · \(size) · uploads when the workspace is created", comment: "Upload chip in a new workspace: a folder waits until the workspace exists; its size")
                : String(localized: "\(size) · uploads when the workspace is created", comment: "Upload chip in a new workspace: the file waits until the workspace exists; its size")
        case .preparing:
            if folder {
                return item.files > 0 ? String(localized: "folder · \(files(item.files)) · packing…", comment: "Upload chip: a folder is being read into one .tar; its file count")
                    : String(localized: "folder · packing…", comment: "Upload chip: a folder is being read into one .tar")
            }
            return item.total > 0 ? String(localized: "\(UploadSizeWords.size(item.total)) · preparing", comment: "Upload chip: the file is being hashed before it is sent; its size")
                : String(localized: "preparing", comment: "Upload chip: the file is being hashed before it is sent")
        case .uploading:
            let progress = UploadSizeWords.progress(sent: item.sent, total: item.total)
            return folder ? String(localized: "folder · \(files(item.files)) · \(progress) as .tar", comment: "Upload chip: a folder goes as one .tar; its file count, then “4.3 of 12 MB”")
                : progress
        case .ready:
            return String(localized: "\(UploadSizeWords.size(item.total)) · ready", comment: "Upload chip: the file is on the daemon's machine; its size")
        case .failed:
            return String(localized: "upload failed · \(failure(item.failure))", comment: "Upload chip: the upload failed; why, e.g. “connection lost”")
        case .refused:
            let why = item.refusal.map { AttachmentChip.reason($0, host: host) } ?? ""
            return folder ? String(localized: "folder · \(why)", comment: "Refused upload chip: a folder; why") : why
        }
    }

    /// Why an upload failed, in a few words.
    static func failure(_ f: UploadFailure?) -> String {
        switch f {
        case .lost, nil: return String(localized: "connection lost", comment: "Upload chip: the connection to the daemon ended")
        case .gone: return String(localized: "the daemon dropped it", comment: "Upload chip: the daemon no longer holds the upload (nothing was sent for 10 minutes)")
        case .mismatch: return String(localized: "the file changed", comment: "Upload chip: the bytes did not hash to what was announced")
        case .other(let text): return String(text.split(separator: "\n").first.map(String.init)?.prefix(60) ?? "")
        case .offset, .tooLarge, .quota: return String(localized: "the daemon refused a chunk", comment: "Upload chip: a chunk was not taken")
        }
    }

    /// “1 file”, “3 files”.
    static func files(_ n: Int) -> String {
        n == 1 ? String(localized: "1 file", comment: "Upload words: one file")
            : String(localized: "\(n) files", comment: "Upload words: a number of files, two or more")
    }

    /// The strip's line (nil for none): `host` the daemon's machine.
    static func strip(_ strip: UploadStrip, host: String?) -> String? {
        switch strip {
        case .none:
            return nil
        case .uploading(let files, let sent, let total):
            let progress = UploadSizeWords.progress(sent: sent, total: total)
            let count = Self.files(files)
            let words = host.map { String(localized: "Uploading \(count) to \($0) · \(progress)", comment: "Composer: above the field while files upload to the daemon's machine; “3 files”, the machine, “12.8 of 27.6 MB”") }
            return words ?? String(localized: "Uploading \(count) · \(progress)", comment: "Composer: above the field while files upload to a daemon whose machine is not known; “3 files”, “12.8 of 27.6 MB”")
        case .blocked(let failed, let refused):
            return blocked(failed: failed, refused: refused, host: host)
        }
    }

    /// “1 upload failed and 2 files are too large for devbox – Retry, or remove them to send”.
    static func blocked(failed: Int, refused: Int, host: String?) -> String {
        let machine = host ?? String(localized: "the daemon", comment: "Composer: how a daemon is named when its machine is not known")
        let failedWords = failed == 1 ? String(localized: "1 upload failed", comment: "Composer: above the field, one upload failed")
            : String(localized: "\(failed) uploads failed", comment: "Composer: above the field, several uploads failed (two or more)")
        let refusedWords = refused == 1 ? String(localized: "1 file is too large for \(machine)", comment: "Composer: above the field, the daemon refuses one file; its machine")
            : String(localized: "\(refused) files are too large for \(machine)", comment: "Composer: above the field, the daemon refuses several files (two or more); its machine")
        switch (failed, refused) {
        case (_, 0):
            return String(localized: "\(failedWords) – Retry, or remove them to send", comment: "Composer: above the field, uploads failed; sending waits")
        case (0, _):
            return String(localized: "\(refusedWords) – remove them to send", comment: "Composer: above the field, files are refused; sending waits")
        default:
            return String(localized: "\(failedWords) and \(refusedWords) – Retry, or remove them to send", comment: "Composer: above the field, uploads failed and files are refused; sending waits")
        }
    }
}
/// An upload as a chip (board 404): the name in `ink`, how far or why not
/// in `dim`, × cancels or removes. A running upload carries a 2 pt bar at
/// its foot; a failed one a red dot, a full red bar and Retry; a refused one
/// the hairline instead of the fill, a red dot and everything in `dim`.
struct UploadChip: View {
    let item: ComposerUploads.Item
    var host: String? = nil
    var retry: () -> Void = {}
    var remove: () -> Void = {}
    @FocusState private var focused: Bool

    private var failed: Bool { item.phase == .failed }
    private var refused: Bool { item.phase == .refused }
    private var running: Bool { item.phase == .preparing || item.phase == .uploading }

    private var symbol: String {
        switch item.kind {
        case .folder: "archivebox"
        case .paste: "photo"
        case .file: "doc"
        }
    }

    var body: some View {
        HStack(spacing: 6) {
            if failed || refused {
                Dot(color: Palette.red)
            } else {
                Image(systemName: symbol).font(.system(size: 10)).foregroundStyle(Palette.dim).accessibilityHidden(true)
            }
            Text(verbatim: item.name).font(.style(.meta)).foregroundStyle(refused ? Palette.dim : Palette.ink).lineLimit(1)
            Text(verbatim: UploadWords.how(item, host: host)).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                .monospacedDigit()
            if failed {
                Button(action: retry) {
                    Text("Retry", comment: "Upload chip: tries the failed upload again").font(.style(.meta)).fontWeight(.medium).foregroundStyle(Palette.ink)
                        .overlay(alignment: .bottom) { Rectangle().fill(Palette.lineStrong).frame(height: 1).offset(y: 1) }
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("composer.uploadRetry")
            }
            Button(action: remove) {
                Image(systemName: "xmark").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(running ? Text("Cancel upload of \(item.name)", comment: "Upload chip: VoiceOver") : Text("Remove \(item.name)", comment: "Attachment chip: VoiceOver"))
        }
        .padding(.horizontal, Space.s2)
        .frame(height: 22)
        .background(refused ? .clear : Palette.fill1, in: Capsule())
        .overlay(alignment: .bottom) { bar }
        .clipShape(Capsule())
        .overlay(Capsule().strokeBorder(focused ? Palette.ink : refused ? Palette.lineStrong : .clear, lineWidth: 1))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(.delete) { remove(); return .handled }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: "\(item.name), \(UploadWords.how(item, host: host))"))
        .accessibilityIdentifier("composer.upload")
    }

    /// The thin bar: `fill-2` track, `ink` at 70 % for what the daemon holds.
    @ViewBuilder private var bar: some View {
        if running || failed {
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Rectangle().fill(Palette.fill2)
                    Rectangle().fill(failed ? Palette.red : Palette.ink.opacity(0.7))
                        .frame(width: g.size.width * (failed ? 1 : fraction))
                }
            }
            .frame(height: 2)
            .accessibilityHidden(true)
        }
    }

    private var fraction: CGFloat {
        item.total > 0 ? CGFloat(min(max(item.sent, 0), item.total)) / CGFloat(item.total) : 0
    }
}

/// The line between transcript and composer while files upload, or while
/// one blocks sending (board 404): a ring with the progress, or a red dot.
struct UploadStripLine: View {
    let strip: UploadStrip
    let host: String?

    var body: some View {
        if let words = UploadWords.strip(strip, host: host) {
            HStack(spacing: Space.s2) {
                switch strip {
                case .blocked:
                    Dot(color: Palette.red)
                case .uploading(_, let sent, let total):
                    UploadRing(fraction: total > 0 ? Double(sent) / Double(total) : 0)
                case .none:
                    EmptyView()
                }
                Text(verbatim: words).font(.style(.body)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.s6)
            .frame(minHeight: Layout.row1Regular)
            .background(Palette.window)
            .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text(verbatim: words))
            .accessibilityIdentifier("composer.uploadStrip")
        }
    }
}

/// The ring of the queue note and the strip: the same track and stroke as the context ring.
struct UploadRing: View {
    let fraction: Double

    var body: some View {
        ZStack {
            Circle().stroke(Palette.fill2, lineWidth: Layout.ringStroke)
            Circle().trim(from: 0, to: max(0.02, min(1, fraction)))
                .stroke(Palette.dim, style: StrokeStyle(lineWidth: Layout.ringStroke, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .padding(1.75)
        .frame(width: Layout.ring, height: Layout.ring)
        .accessibilityHidden(true)
    }
}

/// ↩ while uploads run (board 404): what the message waits for.
struct UploadQueuedNote: View {
    let fraction: Double

    var body: some View {
        HStack(spacing: Space.s2) {
            UploadRing(fraction: fraction)
            Text("Sends when uploads finish", comment: "Composer: ↩ was pressed while files upload; the message goes out with the last one")
                .fontWeight(.medium).foregroundStyle(Palette.ink)
            Text("· Esc takes it back", comment: "Composer: Esc takes a message that waits for uploads back").foregroundStyle(Palette.dim)
        }
        .lineLimit(1)
        .accessibilityElement(children: .combine)
    }
}
