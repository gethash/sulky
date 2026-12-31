import AppKit
import QuickLook
import SulkyKit
import SwiftUI

extension Foundation.Notification.Name {
    /// ↩ on an unchanged file: focus into the preview.
    static let focusFilePreview = Foundation.Notification.Name("io.sulky.focusFilePreview")
}

// MARK: - Preview

/// A file's tab beside Chat: a breadcrumb with File | Diff vs
/// main (while the file differs from its base) and Open in <editor>, then
/// the file with its context line and gutter, or its patch with each
/// hunk's turn.
struct FilePreviewPane: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    let tab: FileTab
    /// The selected lines' top in the text's visible area, for the bar.
    @State private var selectionTop: CGFloat?

    var body: some View {
        let files = model.files
        let repo = files.resolve(repo: tab.repo)
        VStack(spacing: 0) {
            if let repo, let path = tab.path {
                breadcrumb(repo, path)
                if tab.isPatch {
                    if let change = files.change(repo, path) {
                        ChangesPatch(file: change, base: repo.base, chips: files.chips, open: files.openTurn)
                    } else if !changed(repo, path) {
                        Text("No changes against the base branch", comment: "Files: the Changes lens is empty")
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                } else if let p = files.preview, p.id == FileTree.key(repo.path, path) {
                    contextLine(p)
                    Divider()
                    content(p)
                } else {
                    ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            } else {
                Text("This file is not in the workspace any more", comment: "Files: a tab whose repo is gone")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    private func changed(_ repo: WorkspaceRepo, _ path: String) -> Bool {
        model.diff(for: row.ref).first { $0.path == repo.path || $0.repo == repo.repoId }?.numstat.contains { $0.path == path } ?? false
    }

    /// “web › src › cart › tax.ts”, then File | Diff vs main and Open in
    /// <editor>; on the patch also Open in Its Own Window (the Diff window).
    private func breadcrumb(_ repo: WorkspaceRepo, _ path: String) -> some View {
        let parts = [repoShortName(repo.repoId, path: repo.path)] + path.split(separator: "/").map(String.init)
        let base = repo.base.isEmpty ? String(localized: "base", comment: "Files sidebar foot: the base branch when the repos differ") : repo.base
        return HStack(spacing: 6) {
            ForEach(Array(parts.enumerated()), id: \.offset) { i, part in
                if i > 0 { Image(systemName: "chevron.right").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.faint) }
                Text(verbatim: part)
                    .font(i == parts.count - 1 ? .style(.bodyMedium) : .style(.body))
                    .foregroundStyle(i == parts.count - 1 ? Palette.ink : Palette.dim)
                    .lineLimit(1)
            }
            Spacer(minLength: Space.s2)
            if row.workspace.hasGit, tab.isPatch || changed(repo, path) {
                Picker(selection: Binding(get: { tab.isPatch }, set: { if $0 != tab.isPatch { model.files.toggleKind() } })) {
                    Text("File", comment: "File tab: the file itself").tag(false)
                    Text("Diff vs \(base)", comment: "File tab: the file's patch against its base branch").tag(true)
                } label: {
                    Text("File or Diff", comment: "File tab: the capsule for VoiceOver")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .controlSize(.small)
                .fixedSize()
                .accessibilityIdentifier("files.tab.kind")
            }
            if tab.isPatch {
                // The Diff window: the whole workspace's changes, this file
                // selected.
                Button {
                    model.showDiff(ref: row.ref, repo: repo, path: path)
                } label: {
                    HStack(spacing: 6) {
                        Text("Open in Its Own Window", comment: "Files preview: the file's changes in the Diff window")
                        Text(verbatim: AppCommand.command(.diff).shortcut?.display ?? "").foregroundStyle(Palette.dim)
                    }
                }
                .controlSize(.small)
            }
            // Left out, not dimmed, without an editor.
            if let name = model.editorAction.titleName {
                Button {
                    Task { await model.openInEditor(ref: row.ref, repo: repo.repoId, path: path, line: model.files.lineSelection?.lowerBound ?? 0) }
                } label: {
                    HStack(spacing: 6) {
                        Text("Open in \(name)", comment: "Menu")
                        Text(verbatim: AppCommand.command(.openInEditor).shortcut?.display ?? "").foregroundStyle(Palette.dim)
                    }
                }
                .controlSize(.small)
            }
        }
        .padding(.horizontal, Space.s4)
        .frame(height: 40)
        .accessibilityElement(children: .contain)
    }

    /// “In the agent's context: read in turn 3 …” and the lines-by-turn toggle.
    private func contextLine(_ p: BrowserFile) -> some View {
        @Bindable var files = model.files
        let seen = files.seen(p.id)
        return HStack(spacing: 6) {
            Image(systemName: seen?.stale == true ? "eye.trianglebadge.exclamationmark" : "eye")
                .font(.system(size: 11)).foregroundStyle(Palette.dim)
            Text(verbatim: files.contextLine(seen))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .lineLimit(1).truncationMode(.tail)
            Spacer(minLength: Space.s2)
            if !(p.content?.turns.isEmpty ?? true) {
                Toggle(isOn: $files.linesByTurn) { Text("lines by turn", comment: "Files preview: the gutter's turn labels") }
                    .toggleStyle(.switch)
                    .controlSize(.mini)
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
            }
        }
        .padding(.horizontal, Space.s4)
        .padding(.bottom, Space.s2)
    }

    @ViewBuilder private func content(_ p: BrowserFile) -> some View {
        let files = model.files
        if !p.error.isEmpty {
            Text(verbatim: p.error).font(.style(.meta)).foregroundStyle(Palette.dim)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let c = p.content {
            if c.binary {
                VStack(spacing: Space.s2) {
                    Text(model.filesAreLocal ? String(localized: "A binary file – Space in the tree opens it in Quick Look", comment: "Files preview: a binary file")
                                             : String(localized: "A binary file – it stays on \(model.remoteHost ?? String(localized: "the daemon's machine", comment: "Files preview: the host while unknown")); Space in the tree fetches it for Quick Look", comment: "Files preview: a binary file of a daemon on another machine"))
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                    // The same fetch as Space in the tree (board 611).
                    if !model.filesAreLocal, let repo = model.files.resolve(repo: tab.repo), let path = tab.path {
                        Button {
                            model.quickLookRemote(ref: row.ref, repo: repo, path: path)
                        } label: {
                            Text("Fetch and Preview", comment: "Files preview: fetches a binary file of the daemon's machine and shows it in Quick Look")
                        }
                        .controlSize(.small)
                        .accessibilityIdentifier("files.fetchPreview")
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if !c.link.isEmpty {
                Text("A symbolic link to \(c.link)", comment: "Files preview: a link")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ZStack(alignment: .topTrailing) {
                    FilePreviewText(text: c.text, path: p.path, marks: GutterMark.marks(c.turns, session: row.session?.id ?? "", number: files.turnNumber),
                                    showTurns: files.linesByTurn, selection: files.lineSelection,
                                    hits: files.grepRanges(p.repo, p.path, text: c.text),
                                    scrollLine: files.scrollTarget?.line ?? 0, scrollToken: files.scrollTarget?.token ?? 0,
                                    onSelect: { lines, top in
                                        if files.lineSelection != lines { files.lineSelection = lines }
                                        if selectionTop != top { selectionTop = top }
                                    })
                    if let r = files.reference, r.from > 0, let top = selectionTop {
                        SelectionBar(reference: r, add: { files.addReference() }, ask: { ask(r) }, copy: { FileTreeView.copy(r.text) })
                            .padding(.trailing, Space.s4)
                            .offset(y: max(4, top - 34))
                    }
                }
                if c.truncated {
                    Text("Showing the first \(ByteCountFormatter.string(fromByteCount: Int64(c.text.utf8.count), countStyle: .file)) of \(ByteCountFormatter.string(fromByteCount: Int64(c.size), countStyle: .file))",
                         comment: "Files preview: a long file is cut")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .padding(.vertical, 4)
                }
            }
        } else {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// Ask About Lines 15–24: the reference with a question's start in the
    /// composer; nothing is sent.
    private func ask(_ r: FileReference) {
        model.pendingReference = r
        NotificationCenter.default.post(name: .prefillComposer, object: nil,
                                        userInfo: ["text": String(localized: "About \(r.text):", comment: "Composer prefill: Ask the Agent About This File…")])
    }
}

/// The Changes lens's preview: the file's patch against its
/// base, each hunk with the turns that wrote it (`workspace.diff`
/// provenance). Read-only; the Diff window comments and steps through.
/// A chip names the turn in its own run (`turn_refs`) and opens it there.
struct ChangesPatch: View {
    let file: DiffFile
    let base: String
    let chips: (DiffHunk) -> [HunkChip]
    var open: (HunkChip) -> Void = { _ in }
    /// Inside a scroll of several files (a commit's tab): no line above,
    /// no scroll of its own.
    var embedded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !embedded {
                Text("vs \(base.isEmpty ? "base" : base) · each hunk with the turn that wrote it", comment: "Files preview: the Changes lens's patch")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s4)
                    .padding(.bottom, Space.s2)
                Divider()
            }
            if file.hunks.isEmpty {
                Text(file.stat.binary ? String(localized: "A binary file – no lines to show", comment: "Files preview: a binary change")
                     : file.partial ? String(localized: "The patch was cut off before this file – Open in Its Own Window shows the rest", comment: "Files preview: past the patch's cap")
                     : String(localized: "No lines changed", comment: "Files preview: a change without hunks (a mode or a rename)"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(embedded ? Space.s2 : 0)
                    .frame(maxWidth: .infinity, maxHeight: embedded ? nil : .infinity, alignment: embedded ? .leading : .center)
            } else if embedded {
                hunks
            } else {
                ScrollView([.vertical]) { hunks }
                    .accessibilityIdentifier("files.changes")
            }
        }
    }

    /// The shared line rows, read-only; the text selects as text.
    private var hunks: some View {
        PatchLines(hunks: file.hunks, path: file.path) { h, _ in chipsRow(h) }
            .textSelection(.enabled)
    }

    /// “@@ −18,7 +18,9 @@ … turn 7”: the hunk's turns as chips; a click
    /// shows the turn in its run's transcript.
    @ViewBuilder private func chipsRow(_ h: DiffHunk) -> some View {
        ForEach(chips(h)) { c in
            Button { open(c) } label: {
                TurnChip(text: c.label, on: false, ground: Palette.raised)
            }
            .buttonStyle(.plain)
            .help(Text(c.earlier ? String(localized: "Show this turn of the earlier run", comment: "Files: a hunk's chip of an earlier run, tooltip")
                       : String(localized: "Show this turn in the transcript", comment: "Files: a hunk's chip, tooltip")))
            .accessibilityLabel(Text("written in \(c.label)", comment: "Files: a hunk's turn chip for VoiceOver"))
            .accessibilityIdentifier("files.turnChip")
        }
    }
}

/// The bar over selected lines: Add to Prompt ⌥↩ · Ask About
/// Lines 15–24 · Copy Reference.
struct SelectionBar: View {
    let reference: FileReference
    let add: () -> Void
    let ask: () -> Void
    let copy: () -> Void

    var body: some View {
        HStack(spacing: 2) {
            Button(action: add) {
                HStack(spacing: 6) {
                    Text("Add to Prompt", comment: "File tree menu")
                    Text(verbatim: "⌥↩").opacity(0.7)
                }
                .padding(.horizontal, 10).padding(.vertical, 4)
                .foregroundStyle(Color("on-accent"))
                .background(Palette.ink, in: RoundedRectangle(cornerRadius: 6))
            }
            Button(action: ask) {
                Text("Ask About Lines \(reference.lines)", comment: "Files preview: ask the agent about the selected lines")
                    .padding(.horizontal, 8).padding(.vertical, 4)
            }
            Button(action: copy) {
                Text("Copy Reference", comment: "Files preview: copy @file:from-to")
                    .foregroundStyle(Palette.dim)
                    .padding(.horizontal, 8).padding(.vertical, 4)
            }
        }
        .buttonStyle(.plain)
        .font(.style(.body))
        .padding(3)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: 9))
        .overlay(RoundedRectangle(cornerRadius: 9).strokeBorder(Palette.line))
        .shadow(color: .black.opacity(0.08), radius: 6, y: 2)
    }
}

// MARK: - Text and gutter

/// A range of lines and the turn that wrote them, as the gutter draws it:
/// a 3 pt bar in `add` for this session's turns, in `faint` for earlier
/// sessions', and “turn 7” at the range's first line.
struct GutterMark: Equatable {
    let from: Int
    let to: Int
    let label: String
    let current: Bool

    static func marks(_ turns: [LineTurns], session: String, number: (Int) -> Int?) -> [GutterMark] {
        turns.map { t in
            let current = session.isEmpty || t.session == session
            let n = current ? number(t.turn) : nil
            return GutterMark(from: t.from, to: t.to,
                              label: n.map { String(localized: "turn \($0)", comment: "Files preview gutter: the turn that wrote these lines") } ?? "",
                              current: current)
        }
    }
}

/// The preview's text: a read-only TextKit 2 `NSTextView` in SF Mono 12
/// with a fixed line height, no wrapping, a gutter (line numbers and the
/// turns' bars) as its vertical ruler, the turns' labels at the right edge
/// and the selected lines as a band. A selection maps to whole lines.
struct FilePreviewText: NSViewRepresentable {
    let text: String
    let path: String
    let marks: [GutterMark]
    let showTurns: Bool
    let selection: ClosedRange<Int>?
    /// The Search lens's matches in this file, underlined in `ink`.
    var hits: [NSRange] = []
    let scrollLine: Int
    let scrollToken: Int
    /// The selected lines and their top in the visible area.
    let onSelect: (ClosedRange<Int>?, CGFloat?) -> Void

    static let lineHeight: CGFloat = 18
    static let inset = NSSize(width: 10, height: 10)

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        scroll.drawsBackground = false
        scroll.borderType = .noBorder
        let tv = FilePreviewTextView(usingTextLayoutManager: true)
        tv.isEditable = false
        tv.isSelectable = true
        tv.isRichText = false
        tv.drawsBackground = false
        tv.usesFindBar = true
        tv.isIncrementalSearchingEnabled = true
        tv.textContainerInset = Self.inset
        tv.isHorizontallyResizable = true
        tv.isVerticallyResizable = true
        tv.minSize = .zero
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = [.width]
        tv.textContainer?.widthTracksTextView = false
        tv.textContainer?.containerSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        tv.textContainer?.lineFragmentPadding = 0
        // The selection shows as the lines' band (drawn below the text).
        tv.selectedTextAttributes = [.backgroundColor: NSColor.clear]
        tv.setAccessibilityLabel(String(localized: "File preview", comment: "Files preview for VoiceOver"))
        tv.delegate = context.coordinator
        scroll.documentView = tv
        let ruler = GutterRuler(scrollView: scroll, orientation: .verticalRuler)
        ruler.clientView = tv
        ruler.text = tv
        scroll.verticalRulerView = ruler
        scroll.hasVerticalRuler = true
        scroll.rulersVisible = true
        scroll.contentView.postsBoundsChangedNotifications = true
        let c = context.coordinator
        c.textView = tv
        c.ruler = ruler
        NotificationCenter.default.addObserver(c, selector: #selector(Coordinator.scrolled(_:)), name: NSView.boundsDidChangeNotification, object: scroll.contentView)
        NotificationCenter.default.addObserver(c, selector: #selector(Coordinator.focus(_:)), name: .focusFilePreview, object: nil)
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        let c = context.coordinator
        c.parent = self
        guard let tv = c.textView, let ruler = c.ruler else { return }
        c.syncing = true
        defer { c.syncing = false }
        if c.shownText != text || c.shownPath != path {
            c.shownText = text
            c.shownPath = path
            c.lineStarts = Self.lineStarts(text)
            tv.textStorage?.setAttributedString(Self.styled(text, path: path))
            tv.setSelectedRange(NSRange(location: 0, length: 0))
            tv.scroll(.zero)
            c.shownHits = []
        }
        if c.shownHits != hits, let storage = tv.textStorage {
            c.shownHits = hits
            storage.removeAttribute(.underlineStyle, range: NSRange(location: 0, length: storage.length))
            for r in hits where NSMaxRange(r) <= storage.length {
                storage.addAttribute(.underlineStyle, value: NSUnderlineStyle.single.rawValue, range: r)
            }
        }
        tv.marks = showTurns ? marks : marks.map { GutterMark(from: $0.from, to: $0.to, label: "", current: $0.current) }
        tv.band = selection
        ruler.marks = marks
        ruler.lineCount = c.lineStarts.count
        let digits = CGFloat(max(3, String(c.lineStarts.count).count))
        let thickness = digits * 7.5 + 22
        if ruler.ruleThickness != thickness { ruler.ruleThickness = thickness }
        // A selection from elsewhere (a search hit, the gallery).
        if let s = selection, c.lines(of: tv.selectedRange()) != s, let r = c.range(of: s) {
            tv.setSelectedRange(r)
        }
        if scrollToken != c.scrolledToken, scrollLine > 0 {
            c.scrolledToken = scrollToken
            // A file shown for the first time (⌘P, a search hit) is not laid
            // out yet in this update: the text view has no height and the
            // scroll would stop at the top. Scroll after this pass, with the
            // height every line of fixed height gives.
            let line = scrollLine
            DispatchQueue.main.async { [weak tv, weak scroll] in
                guard let tv, let scroll else { return }
                let y = Self.inset.height + CGFloat(line - 1) * tv.lineHeight
                let height = Self.inset.height * 2 + CGFloat(c.lineStarts.count) * tv.lineHeight
                if tv.frame.height < height { tv.setFrameSize(NSSize(width: tv.frame.width, height: height)) }
                let visible = scroll.contentView.bounds.height
                tv.scroll(NSPoint(x: 0, y: max(0, y - visible / 3)))
            }
        }
        tv.needsDisplay = true
        ruler.needsDisplay = true
        c.report()
    }

    static func dismantleNSView(_ scroll: NSScrollView, coordinator: Coordinator) {
        NotificationCenter.default.removeObserver(coordinator)
    }

    /// The UTF-16 offset where each line starts.
    nonisolated static func lineStarts(_ text: String) -> [Int] {
        var out = [0]
        var i = 0
        for u in text.utf16 {
            i += 1
            if u == 10 { out.append(i) }
        }
        // A final newline does not start a line of its own.
        if out.count > 1, out.last == text.utf16.count { out.removeLast() }
        return out
    }

    /// SF Mono 12 on an 18 pt line in `ink`, shaded without color
    /// (`FileHighlight`): keywords Medium, strings `dim`, comments `dim`
    /// italic.
    static func styled(_ text: String, path: String) -> NSAttributedString {
        let para = NSMutableParagraphStyle()
        para.minimumLineHeight = lineHeight
        para.maximumLineHeight = lineHeight
        let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
        let out = NSMutableAttributedString(string: text, attributes: [
            .font: font, .foregroundColor: NSColor(named: "ink") ?? .labelColor, .paragraphStyle: para,
            // Centers the glyphs in the fixed line.
            .baselineOffset: (lineHeight - font.ascender + font.descender) / 4,
        ])
        let dim = NSColor(named: "dim") ?? .secondaryLabelColor
        let medium = NSFont.monospacedSystemFont(ofSize: 12, weight: .medium)
        let italic = NSFont(descriptor: font.fontDescriptor.withSymbolicTraits(.italic), size: 12) ?? font
        for span in FileHighlight.spans(text, path: path) where NSMaxRange(span.range) <= out.length {
            switch span.kind {
            case .keyword:
                out.addAttribute(.font, value: medium, range: span.range)
            case .string:
                out.addAttribute(.foregroundColor, value: dim, range: span.range)
            case .comment:
                out.addAttributes([.foregroundColor: dim, .font: italic], range: span.range)
            }
        }
        return out
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var parent: FilePreviewText?
        weak var textView: FilePreviewTextView?
        weak var ruler: GutterRuler?
        var shownText: String?
        var shownPath: String?
        var shownHits: [NSRange] = []
        var lineStarts: [Int] = [0]
        var scrolledToken = 0
        var syncing = false

        /// The 1-based line holding a UTF-16 offset.
        func line(at offset: Int) -> Int {
            var lo = 0, hi = lineStarts.count - 1
            while lo < hi {
                let mid = (lo + hi + 1) / 2
                if lineStarts[mid] <= offset { lo = mid } else { hi = mid - 1 }
            }
            return lo + 1
        }

        func lines(of r: NSRange) -> ClosedRange<Int>? {
            guard r.length > 0 else { return nil }
            let a = line(at: r.location)
            let b = line(at: max(r.location, NSMaxRange(r) - 1))
            return a...b
        }

        func range(of lines: ClosedRange<Int>) -> NSRange? {
            guard let total = textView?.textStorage?.length, lines.lowerBound >= 1, lines.lowerBound <= lineStarts.count else { return nil }
            let start = lineStarts[lines.lowerBound - 1]
            let end = lines.upperBound < lineStarts.count ? lineStarts[lines.upperBound] : total
            return NSRange(location: start, length: max(0, end - start))
        }

        func textViewDidChangeSelection(_ notification: Foundation.Notification) {
            guard !syncing else { return }
            report()
        }

        @objc func focus(_ note: Foundation.Notification) {
            guard let tv = textView else { return }
            tv.window?.makeFirstResponder(tv)
        }

        @objc func scrolled(_ note: Foundation.Notification) {
            ruler?.needsDisplay = true
            report()
        }

        /// The selected lines and the top of the first, in the visible area.
        func report() {
            guard let tv = textView, let p = parent else { return }
            let lines = lines(of: tv.selectedRange())
            tv.band = lines
            tv.needsDisplay = true
            var top: CGFloat?
            if let lines {
                let y = tv.textContainerInset.height + CGFloat(lines.lowerBound - 1) * tv.lineHeight
                top = y - tv.visibleRect.minY
            }
            let onSelect = p.onSelect
            // Out of the view update: SwiftUI state changes after it.
            Task { @MainActor in onSelect(lines, top) }
        }
    }
}

/// The preview's text view: the selected lines' band and the turns'
/// labels drawn behind the text; ⌥↩ and Space handled when the register
/// did not take them.
final class FilePreviewTextView: NSTextView {
    var marks: [GutterMark] = []
    var band: ClosedRange<Int>?

    /// A line's height as TextKit 2 lays it out (it does not keep to the
    /// paragraph's 18 pt exactly: the gallery showed 17); the gutter, the
    /// band, the labels and the selection bar count lines with it.
    var lineHeight: CGFloat {
        guard let tlm = textLayoutManager, let f = tlm.textLayoutFragment(for: tlm.documentRange.location) else { return FilePreviewText.lineHeight }
        let lines = f.textLineFragments.count
        let h = f.layoutFragmentFrame.height / CGFloat(max(1, lines))
        return h > 1 ? h : FilePreviewText.lineHeight
    }

    override func drawBackground(in rect: NSRect) {
        super.drawBackground(in: rect)
        let h = lineHeight
        let top = textContainerInset.height
        if let band {
            (NSColor(named: "fill-2") ?? .selectedTextBackgroundColor).setFill()
            NSRect(x: visibleRect.minX, y: top + CGFloat(band.lowerBound - 1) * h, width: visibleRect.width, height: CGFloat(band.count) * h).fill()
        }
        // The turn labels only where they show: as the gutter skips the
        // marks outside the visible lines, a mark off-screen costs no
        // attributed string to create and measure.
        let visible = visibleRect
        let first = max(1, Int((visible.minY - top) / h) + 1)
        let last = Int((visible.maxY - top) / h) + 1
        guard first <= last else { return }
        let attrs: [NSAttributedString.Key: Any] = [.font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor(named: "dim") ?? .secondaryLabelColor]
        for m in marks where !m.label.isEmpty && m.to >= first && m.from <= last {
            let s = NSAttributedString(string: m.label, attributes: attrs)
            let size = s.size()
            let y = top + CGFloat(m.from - 1) * h + (h - size.height) / 2
            s.draw(at: NSPoint(x: visible.maxX - size.width - 12, y: y))
        }
    }

    override func keyDown(with event: NSEvent) {
        let mods = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if event.keyCode == 36 || event.keyCode == 76, mods == .option {
            NSApp.sendAction(#selector(FilePreviewTextView.addFileReference(_:)), to: nil, from: self)
            return
        }
        // Esc: back to Chat; the text view would complete.
        if event.keyCode == 53, mods.subtracting([.numericPad, .function]).isEmpty {
            NotificationCenter.default.post(name: .showChat, object: nil)
            return
        }
        super.keyDown(with: event)
    }

    @objc func addFileReference(_ sender: Any?) {
        NotificationCenter.default.post(name: .addFileReference, object: nil)
    }
}

extension Foundation.Notification.Name {
    /// ⌥↩ in the preview when the register did not route it.
    static let addFileReference = Foundation.Notification.Name("io.sulky.addFileReference")
}

/// The gutter: line numbers in `faint`, and a 3 pt bar per range a turn
/// wrote (`add` for this session, `faint` for earlier ones) at its edge
/// beside the text.
final class GutterRuler: NSRulerView {
    weak var text: NSTextView?
    var marks: [GutterMark] = []
    var lineCount = 0

    override var isFlipped: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        drawHashMarksAndLabels(in: dirtyRect)
    }

    override func drawHashMarksAndLabels(in rect: NSRect) {
        guard let text else { return }
        let h = (text as? FilePreviewTextView)?.lineHeight ?? FilePreviewText.lineHeight
        let inset = text.textContainerInset.height
        let visible = text.visibleRect
        let first = max(1, Int((visible.minY - inset) / h) + 1)
        let last = min(lineCount, Int((visible.maxY - inset) / h) + 1)
        guard first <= last else { return }
        let offset = convert(NSPoint.zero, from: text).y
        let attrs: [NSAttributedString.Key: Any] = [
            .font: NSFont.monospacedDigitSystemFont(ofSize: 11, weight: .regular),
            .foregroundColor: NSColor(named: "faint") ?? .tertiaryLabelColor,
        ]
        for line in first...last {
            let y = offset + inset + CGFloat(line - 1) * h
            let s = NSAttributedString(string: "\(line)", attributes: attrs)
            let size = s.size()
            s.draw(at: NSPoint(x: ruleThickness - 12 - size.width, y: y + (h - size.height) / 2))
        }
        for m in marks where m.to >= first && m.from <= last {
            (NSColor(named: m.current ? "add" : "faint") ?? .systemGreen).setFill()
            let a = max(m.from, first), b = min(m.to, last)
            NSRect(x: ruleThickness - 4, y: offset + inset + CGFloat(a - 1) * h, width: 3, height: CGFloat(b - a + 1) * h).fill()
        }
    }
}
