import AppKit
import Observation
import SulkyKit
import SwiftUI

/// The commit a card shows, and where it came from: History, or the
/// Timeline of one file (whose file the card lists first).
struct CommitCardContent: Equatable {
    enum Source: Equatable {
        case history
        case timeline(path: String)
    }

    let sha: String
    let subject: String
    let body: String
    let author: String
    let time: Int
    let attribution: Attribution?
    let source: Source

    init(_ c: HistoryCommit) {
        sha = c.sha
        subject = c.subject
        body = c.body
        author = c.author
        time = c.time
        attribution = c.attribution
        source = .history
    }

    init(_ e: FileHistoryEntry, path: String) {
        sha = e.sha
        subject = e.subject
        body = e.body
        author = e.author
        time = e.time
        attribution = e.attribution
        source = .timeline(path: path)
    }
}

/// What the card's panel draws: the commit, and the arrow's distance from
/// the card's top (on the row's node).
@Observable final class CommitCardState {
    var content: CommitCardContent?
    var arrow: CGFloat = CommitCard.nodeFromTop
}

// MARK: - Hover

/// The commit card's life (CommitCard README): it opens after the pointer
/// rests `CommitCard.delay` on a commit row and swaps at once to the next
/// commit row; the pointer may cross into the card; it closes when the
/// pointer leaves row and card, on scrolling, a click elsewhere, Esc, or
/// when the window resigns key. Keyboard selection never opens it. One
/// per app, owned by `FileBrowserModel`; the panel is a non-activating
/// child of the window, so the list keeps the keys.
final class CommitHover {
    weak var app: AppModel?
    let state = CommitCardState()

    private var panel: CommitCardPanel?
    /// The row the card points at.
    private weak var anchor: NSView?
    /// The row the pointer rests on before the card opens.
    private weak var resting: NSView?
    private var pending: Task<Void, Never>?
    private var closing: Task<Void, Never>?
    private var overCard = false
    private var height: CGFloat = 0
    private var monitor: Any?
    private var resign: NSObjectProtocol?

    init(app: AppModel?) {
        self.app = app
    }

    var isShown: Bool { state.content != nil }

    /// The pointer entered a commit row.
    func enter(_ c: CommitCardContent, from view: NSView) {
        closing?.cancel()
        pending?.cancel()
        guard view.window?.isKeyWindow == true else { return }
        if isShown {
            show(c, from: view)
            return
        }
        resting = view
        pending = Task { [weak self, weak view] in
            try? await Task.sleep(for: CommitCard.delay)
            guard !Task.isCancelled, let self, let view, view.window?.isKeyWindow == true else { return }
            show(c, from: view)
        }
    }

    /// The pointer left a commit row.
    func leave(_ view: NSView) {
        if resting === view {
            pending?.cancel()
            resting = nil
        }
        if anchor === view { closeSoon() }
    }

    /// The row left the window (scrolled away, the list reloaded).
    func detach(_ view: NSView) {
        if resting === view { pending?.cancel() }
        if anchor === view { close() }
    }

    /// The pointer entered or left the card.
    func cardHover(_ inside: Bool) {
        overCard = inside
        if inside { closing?.cancel() } else { closeSoon() }
    }

    /// The card's height changed (the files arrived).
    func fit(height h: CGFloat) {
        guard h > 0, abs(h - height) > 0.5 else { return }
        height = h
        place()
        panel?.invalidateShadow()
    }

    func close() {
        pending?.cancel()
        closing?.cancel()
        state.content = nil
        anchor = nil
        overCard = false
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        if let resign { NotificationCenter.default.removeObserver(resign) }
        resign = nil
        if let panel {
            panel.parent?.removeChildWindow(panel)
            panel.orderOut(nil)
        }
    }

    private func closeSoon() {
        closing?.cancel()
        closing = Task { [weak self] in
            try? await Task.sleep(for: CommitCard.grace)
            guard !Task.isCancelled, let self, !overCard else { return }
            close()
        }
    }

    private func show(_ c: CommitCardContent, from view: NSView) {
        guard let app, let window = view.window else { return }
        switch c.source {
        case .history: app.files.gitLog.loadFiles(c.sha)
        case .timeline: app.files.timeline.loadFiles(c.sha)
        }
        anchor = view
        resting = nil
        state.content = c
        let panel = self.panel ?? make(app)
        self.panel = panel
        if panel.parent !== window {
            panel.parent?.removeChildWindow(panel)
            window.addChildWindow(panel, ordered: .above)
        }
        if height == 0 { height = panel.contentView?.fittingSize.height ?? 200 }
        place()
        if !panel.isVisible {
            let reduce = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
            panel.alphaValue = reduce ? 1 : 0
            panel.orderFront(nil)
            if !reduce {
                NSAnimationContext.runAnimationGroup { ctx in
                    ctx.duration = Motion.duration
                    panel.animator().alphaValue = 1
                }
            }
        }
        watch(window)
    }

    /// Beside the row, the arrow on its node (13 below a commit row's top),
    /// inside the window.
    private func place() {
        guard let panel, let view = anchor, let window = view.window else { return }
        let row = window.convertToScreen(view.convert(view.bounds, to: nil))
        let bounds = window.convertToScreen(window.contentLayoutRect)
        let size = CGSize(width: CommitCard.width, height: max(height, 60))
        let (frame, arrow) = CommitCard.place(card: size, rowLeading: row.minX - Layout.lensSurface, nodeY: row.maxY - 13, in: bounds)
        state.arrow = arrow
        panel.setFrame(NSRect(x: frame.minX, y: frame.minY, width: frame.width + CommitCard.tip, height: frame.height), display: true)
    }

    private func watch(_ window: NSWindow) {
        if monitor == nil {
            monitor = NSEvent.addLocalMonitorForEvents(matching: [.scrollWheel, .leftMouseDown, .rightMouseDown, .otherMouseDown, .keyDown]) { @MainActor [weak self] e in
                guard let self, self.isShown else { return e }
                if e.type == .keyDown {
                    guard e.keyCode == 53 else { return e }
                    self.close()
                    return nil
                }
                if e.window !== self.panel { self.close() }
                return e
            }
        }
        if let resign { NotificationCenter.default.removeObserver(resign) }
        // AppKit posts on the main thread.
        resign = NotificationCenter.default.addObserver(forName: NSWindow.didResignKeyNotification, object: window, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.close() }
        }
    }

    private func make(_ app: AppModel) -> CommitCardPanel {
        let panel = CommitCardPanel(contentRect: NSRect(x: 0, y: 0, width: CommitCard.width + CommitCard.tip, height: 200),
                                    styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.hidesOnDeactivate = true
        panel.isReleasedWhenClosed = false
        panel.animationBehavior = .none
        let host = CommitCardHost(rootView: AnyView(CommitCardView(state: state, hover: self).environment(app)))
        host.sizingOptions = []
        host.onHover = { [weak self] inside in self?.cardHover(inside) }
        panel.contentView = host
        return panel
    }
}

/// The card's window: never key, so the list keeps the keys.
final class CommitCardPanel: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

/// The card's content: its links take the first click of a window that is
/// not key, and it tells when the pointer is over it.
final class CommitCardHost: NSHostingView<AnyView> {
    var onHover: ((Bool) -> Void)?

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        for t in trackingAreas where t.owner === self { removeTrackingArea(t) }
        addTrackingArea(NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeAlways, .inVisibleRect], owner: self))
    }

    override func mouseEntered(with event: NSEvent) {
        super.mouseEntered(with: event)
        onHover?(true)
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        onHover?(false)
    }
}

/// Behind a commit row: tells `CommitHover` when the pointer enters and
/// leaves it. It takes no clicks.
struct CommitHoverAnchor: NSViewRepresentable {
    let content: CommitCardContent
    let hover: CommitHover

    func makeNSView(context: Context) -> AnchorView {
        let v = AnchorView()
        v.content = content
        v.hover = hover
        return v
    }

    func updateNSView(_ v: AnchorView, context: Context) {
        v.content = content
        v.hover = hover
    }

    final class AnchorView: NSView {
        var content: CommitCardContent?
        weak var hover: CommitHover?

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            for t in trackingAreas where t.owner === self { removeTrackingArea(t) }
            addTrackingArea(NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self))
        }

        override func mouseEntered(with event: NSEvent) {
            if let content { hover?.enter(content, from: self) }
        }

        override func mouseExited(with event: NSEvent) {
            hover?.leave(self)
        }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            if newWindow == nil { hover?.detach(self) }
            super.viewWillMove(toWindow: newWindow)
        }
    }
}

extension View {
    /// Opens the commit card while the pointer rests on this row.
    func commitCard(_ content: CommitCardContent?, hover: CommitHover) -> some View {
        background { if let content { CommitHoverAnchor(content: content, hover: hover) } }
    }
}

// MARK: - The card

/// The card (board 48h): head, message, files, foot. 340 wide, `raised`,
/// radius 12, the window's shadow; its arrow points at the row's node.
struct CommitCardView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.colorSchemeContrast) private var contrast
    let state: CommitCardState
    let hover: CommitHover

    var body: some View {
        Group {
            if let c = state.content {
                card(c)
                    .padding(.horizontal, Space.s4)
                    .padding(.vertical, Space.s3)
                    .frame(width: CommitCard.width, alignment: .leading)
                    .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
                    .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(edge, lineWidth: 0.5))
                    .overlay(alignment: .topTrailing) {
                        CardArrow(fill: Palette.raised, edge: edge)
                            .frame(width: CommitCard.tip + 1, height: 12)
                            .offset(x: CommitCard.tip, y: state.arrow - 6)
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { hover.fit(height: $0) }
                    .accessibilityElement(children: .contain)
            }
        }
        .padding(.trailing, CommitCard.tip)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var edge: Color { contrast == .increased ? Palette.lineStrong : Palette.line }

    private func card(_ c: CommitCardContent) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            head(c)
            Text(verbatim: c.subject.isEmpty ? GitHistory.short(c.sha) : c.subject)
                .font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .lineSpacing(TypeStyle.bodyMedium.lineSpacing)
                .lineLimit(4)
                .fixedSize(horizontal: false, vertical: true)
            let paragraphs = CommitCard.paragraphs(c.body)
            if !paragraphs.isEmpty {
                Text(Self.body(paragraphs))
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .lineSpacing(TypeStyle.body.lineSpacing)
                    .lineLimit(CommitCard.bodyLines + paragraphs.count - 1)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            rule
            files(c)
            rule
            foot(c)
        }
    }

    /// The paragraphs with a gap of about 6 pt between them: the blank
    /// line between two paragraphs is set in a 4 pt font.
    static func body(_ paragraphs: [String]) -> AttributedString {
        var out = AttributedString()
        for (i, p) in paragraphs.enumerated() {
            if i > 0 {
                var gap = AttributedString("\n\n")
                gap.font = .system(size: 4)
                out += gap
            }
            out += AttributedString(p)
        }
        return out
    }

    private var rule: some View {
        Rectangle().fill(Palette.line).frame(height: 0.5).padding(.horizontal, -Space.s4)
    }

    /// The badge (or the author) and the age; under it the author and the
    /// date in `dim`.
    private func head(_ c: CommitCardContent) -> some View {
        let badge = GitHistory.badge(c.attribution)
        let date = c.time > 0
            ? Date(timeIntervalSince1970: TimeInterval(c.time) / 1000).formatted(.dateTime.day().month(.abbreviated).year().hour().minute())
            : ""
        let second = badge == nil ? date : [c.author, date].filter { !$0.isEmpty }.joined(separator: " · ")
        return VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: Space.s2) {
                if let badge {
                    Text(verbatim: badge)
                        .font(.style(.meta)).foregroundStyle(Palette.ink)
                        .lineLimit(1).truncationMode(.tail)
                        .padding(.horizontal, 6)
                        .frame(height: 16)
                        .background(Palette.fill1, in: Capsule())
                } else {
                    Text(verbatim: c.author).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                }
                Spacer(minLength: Space.s2)
                if c.time > 0 {
                    Text("\(age(since: c.time)) ago", comment: "Commit card: how long ago the commit was made (compact age)")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
                }
            }
            .frame(minHeight: 18)
            if !second.isEmpty {
                Text(verbatim: second).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
            }
        }
    }

    // MARK: Files

    private func commitFiles(_ c: CommitCardContent) -> CommitFiles? {
        switch c.source {
        case .history: model.files.gitLog.state.files[c.sha]
        case .timeline: model.files.timeline.files[c.sha]
        }
    }

    @ViewBuilder private func files(_ c: CommitCardContent) -> some View {
        switch commitFiles(c) {
        case .loaded(let list)?:
            let first: String? = if case .timeline(let p) = c.source { p } else { nil }
            let f = CommitCard.files(list, first: first)
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: Space.s2) {
                    Text("\(f.count) files changed", comment: "Commit card: the head of its file list")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                    Spacer(minLength: Space.s2)
                    LineCounts(stat: FileStat(added: f.added, deleted: f.deleted))
                }
                .frame(height: 18)
                ForEach(f.shown, id: \.path) { s in
                    fileRow(s, this: s.path == first)
                }
                if f.more > 0 {
                    Text("and \(f.more) more files · → opens the commit", comment: "Commit card: the files it does not list")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(height: 18)
                }
            }
        case .failed(let e)?:
            Text(verbatim: e).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(2)
        case .loading?, nil:
            HStack(spacing: 6) {
                ProgressView().controlSize(.mini)
                Text("Loading files…", comment: "Commit card: while the commit's files load")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .frame(height: 18)
        }
    }

    /// A file as Changes draws it: name, folder, +/−, git's letter; the
    /// Timeline's own file in medium.
    private func fileRow(_ s: FileStat, this: Bool) -> some View {
        let name = (s.path as NSString).lastPathComponent
        let folder = (s.path as NSString).deletingLastPathComponent
        let deleted = s.status.hasPrefix("D")
        return HStack(spacing: 6) {
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(verbatim: name)
                .font(.style(this ? .bodyMedium : .body))
                .foregroundStyle(deleted ? Palette.dim : Palette.ink)
                .strikethrough(deleted)
                .lineLimit(1).truncationMode(.middle)
                .layoutPriority(1)
            if !folder.isEmpty {
                Text(verbatim: folder).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            }
            Spacer(minLength: 6)
            LineCounts(stat: s)
            Text(verbatim: String(s.status.prefix(1))).font(.style(.meta)).foregroundStyle(Palette.dim).frame(minWidth: 10, alignment: .trailing)
        }
        .frame(height: 22)
        .accessibilityElement(children: .combine)
    }

    // MARK: Foot

    /// The short hash (a click copies it), Open on GitHub, Jump to Turn.
    private func foot(_ c: CommitCardContent) -> some View {
        let (url, forge) = remote(c)
        let session = GitHistory.badge(c.attribution) != nil
        return HStack(spacing: Space.s3) {
            Button {
                GitLogModel.copyHash(c.sha, app: model)
            } label: {
                HStack(spacing: Space.s1) {
                    Text(verbatim: GitHistory.short(c.sha)).font(.system(size: TypeStyle.meta.size, design: .monospaced))
                    Image(systemName: "doc.on.doc").font(.system(size: 10))
                }
                .foregroundStyle(Palette.dim)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(Text("Copy Hash", comment: "History: a commit's menu"))
            .accessibilityLabel(Text("Copy Hash", comment: "History: a commit's menu"))
            Spacer(minLength: Space.s2)
            if let url {
                link(CommitMenu.openOn(forge)) {
                    NSWorkspace.shared.open(url)
                    hover.close()
                }
            }
            if session, let a = c.attribution {
                link(Text("Jump to Turn", comment: "Menu")) {
                    jump(a, c)
                    hover.close()
                }
                .disabled(!GitHistory.canJump(a))
                .help(GitHistory.canJump(a) ? Text(verbatim: "")
                                            : Text("Jump to Turn – the turn is still running", comment: "History: the badge's tooltip while the commit's turn has not ended"))
            }
        }
        .frame(height: 18)
    }

    private func link(_ label: Text, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            label.font(.style(.meta)).foregroundStyle(Palette.ink).underline(color: Palette.lineStrong)
        }
        .buttonStyle(.plain)
    }

    private func remote(_ c: CommitCardContent) -> (URL?, String?) {
        switch c.source {
        case .history:
            let log = model.files.gitLog
            return (GitHistory.commitURL(log.log?.commitUrl ?? "", sha: c.sha), log.forge)
        case .timeline:
            let t = model.files.timeline
            return (t.remoteURL(sha: c.sha), t.forge)
        }
    }

    private func jump(_ a: Attribution, _ c: CommitCardContent) {
        switch c.source {
        case .history: model.files.gitLog.jump(a)
        case .timeline: model.files.timeline.jump(a)
        }
    }
}

/// The arrow at the card's trailing edge: filled like the card, its two
/// outer edges in the card's edge colour.
private struct CardArrow: View {
    let fill: Color
    let edge: Color

    var body: some View {
        Canvas { ctx, size in
            let h = size.height
            var shape = Path()
            shape.move(to: CGPoint(x: 0, y: 0))
            shape.addLine(to: CGPoint(x: size.width, y: h / 2))
            shape.addLine(to: CGPoint(x: 0, y: h))
            shape.closeSubpath()
            ctx.fill(shape, with: .color(fill))
            var outline = Path()
            outline.move(to: CGPoint(x: 1, y: 0))
            outline.addLine(to: CGPoint(x: size.width, y: h / 2))
            outline.addLine(to: CGPoint(x: 1, y: h))
            ctx.stroke(outline, with: .color(edge), lineWidth: 0.5)
        }
        .accessibilityHidden(true)
    }
}
