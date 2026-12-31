import AppKit
import SulkyKit
import SwiftUI

// The agent's words as blocks: paragraphs, headings, lists with task
// boxes, quotes, rules, images, tables as a grid, fenced code on `fill-1`
// with its language and Copy (board “Markdown in the transcript”).
// `MarkdownBlocks` (SulkyKit Core) splits; this renders.

/// One block of an agent's message, parsed: what `MarkdownMemo` keeps.
nonisolated enum MessageBlock: Equatable, Sendable {
    case text(AttributedString)
    case heading(level: Int, AttributedString)
    case list(MessageList)
    case quote([MessageBlock])
    case rule
    case image(source: String, alt: String)
    case table(MessageTable)
    case code(language: String?, text: String)
}

/// A list with its items' blocks parsed.
nonisolated struct MessageList: Equatable, Sendable {
    var ordered: Bool
    var start: Int
    var items: [Item]

    struct Item: Equatable, Sendable {
        /// nil: a plain item; else its task box's state.
        var checked: Bool?
        var blocks: [MessageBlock]
    }
}

/// A table with its cells' inline Markdown parsed.
nonisolated struct MessageTable: Equatable, Sendable {
    var header: [AttributedString]
    var alignments: [MarkdownTable.Alignment]
    var rows: [[AttributedString]]
}

/// The agent's words as blocks, each text and cell parsed as `markdown`.
func messageBlocks(_ s: String) -> [MessageBlock] {
    let p = Perf.begin("markdown", log: false); defer { Perf.end(p) }
    return messageBlocks(s, code: .style(.code))
}

/// `messageBlocks` off the main actor: the code font comes in.
nonisolated func messageBlocks(_ s: String, code: Font) -> [MessageBlock] {
    messageBlocks(MarkdownBlocks.split(s), code: code)
}

nonisolated private func messageBlocks(_ blocks: [MarkdownBlock], code: Font) -> [MessageBlock] {
    blocks.map { b in
        switch b {
        case .text(let t):
            .text(markdown(t, code: code))
        case .heading(let level, let t):
            .heading(level: level, markdown(t, code: code))
        case .list(let l):
            .list(MessageList(ordered: l.ordered, start: l.start, items: l.items.map {
                MessageList.Item(checked: $0.checked, blocks: messageBlocks($0.blocks, code: code))
            }))
        case .quote(let q):
            .quote(messageBlocks(q, code: code))
        case .rule:
            .rule
        case .image(let source, let alt):
            .image(source: source, alt: alt)
        case .table(let t):
            .table(MessageTable(
                header: t.header.map { markdown($0, code: code) },
                alignments: t.alignments,
                rows: t.rows.map { $0.map { markdown($0, code: code) } }))
        case .code(let language, let text):
            .code(language: language, text: text)
        }
    }
}

/// The body of an agent's message: its blocks, spaced as board “Markdown
/// in the transcript” draws them. Search hits (`marks`) are underlined in
/// text, cells and code alike. A link opens in the browser; ⌘-click
/// copies it. The prose between code, tables, images and rules is one
/// selectable text (`ProseText`); with `message`, its context menu copies
/// the whole message.
struct MessageBody: View {
    let blocks: [MessageBlock]
    var marks: [String] = []
    /// The message's Markdown source, for Copy Message.
    var message: String?
    /// The message's seq: its place in the transcript's selection across
    /// messages (`proseSelection`); nil: it selects on its own.
    var entry: Int?
    /// An interim message: its words in `dim` (board 307).
    var quiet = false

    var body: some View {
        // One stack also for a lone paragraph: a table or fence that
        // arrives while the message streams keeps the text's identity
        // (and its selection).
        MessageBlocks(blocks: blocks, marks: marks, message: message, entry: entry, quiet: quiet)
            .modifier(LinkClicks())
            .environment(\.messageSeq, entry)
    }

    /// The code of the blocks, also inside lists and quotes, for the
    /// row's accessibility actions.
    static func code(_ blocks: [MessageBlock]) -> [String] {
        blocks.flatMap { b -> [String] in
            switch b {
            case .code(_, let text): [text]
            case .quote(let q): code(q)
            case .list(let l): l.items.flatMap { code($0.blocks) }
            default: []
            }
        }
    }
}

/// Blocks one above the other: 8 pt between paragraphs and lists, 10
/// around tables and code, 14 before a heading and around a rule, 6 after
/// a heading, 2 inside a list item. A run of prose is one text view; a
/// block inside a list item or quote keeps its indent, its item's marker
/// beside it and the quote's bar.
struct MessageBlocks: View {
    let blocks: [MessageBlock]
    var marks: [String] = []
    var message: String?
    var entry: Int?
    var quiet = false
    @Environment(\.proseSelection) private var selection

    var body: some View {
        // The layout is kept per message (`ProseLayoutMemo`), not rebuilt
        // in every body pass.
        let (_, laid) = ProseLayoutMemo.layout(blocks, message: message, entry: entry)
        let segments = quiet ? laid.map(\.dimmed) : laid
        let joined = entry != nil && selection != nil
        // How many top-level headings the runs before each one hold.
        let headings = segments.reduce(into: [0]) { counts, s in
            if case .prose(let leaves) = s { counts.append(counts[counts.count - 1] + leaves.filter(\.isTopLevelHeading).count) } else { counts.append(counts[counts.count - 1]) }
        }
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(segments.enumerated()), id: \.offset) { i, s in
                let gap = i == 0 ? 0 : s.first.gap
                segment(s, key: joined ? entry.map { ProseKey(entry: $0, segment: i) } : nil,
                        anchor: ProseText.Anchor(scope: entry ?? 0, base: headings[i]))
                    .padding(.top, gap - lead(s))
                    .overlay(alignment: .topLeading) {
                        // A quote's bar through the gap between two segments.
                        ForEach(MessageProse.barsAcross(i == 0 ? nil : segments[i - 1], s), id: \.self) { x in
                            Rectangle().fill(Palette.lineStrong)
                                .frame(width: MessageProse.quoteBar, height: gap)
                                .offset(x: x)
                        }
                    }
            }
        }
    }

    /// A prose run's space above its first glyphs, inside the text view:
    /// the gap above it shrinks by that much (above the first one too).
    private func lead(_ s: ProseSegment) -> CGFloat {
        if case .prose(let leaves) = s { ProseStyle.lead(leaves) } else { 0 }
    }

    @ViewBuilder private func segment(_ s: ProseSegment, key: ProseKey?, anchor: ProseText.Anchor) -> some View {
        switch s {
        case .prose(let leaves):
            let baseline = ProseStyle.firstBaseline(leaves)
            ProseText(leaves: leaves, marks: marks, message: message, key: key, anchor: anchor)
                .alignmentGuide(.firstTextBaseline) { _ in baseline }
        case .block(let leaf):
            if case .block(let b) = leaf.content {
                ProseBlock(leaf: leaf, block: b, marks: marks, message: message, key: key)
            }
        }
    }

    /// The gap above `b`, after `above`.
    nonisolated static func gap(_ above: MessageBlock, _ b: MessageBlock) -> CGFloat {
        switch (above, b) {
        case (_, .heading): return 14
        case (.heading, _): return 6
        case (.rule, _), (_, .rule): return 14
        case (.table, _), (_, .table), (.code, _), (_, .code): return 10
        default: return 8
        }
    }
}

/// A block drawn as a view of its own, at its leaf's place: indented, the
/// markers of the list items it opens beside it, quote bars to its left.
private struct ProseBlock: View {
    let leaf: ProseLeaf
    let block: MessageBlock
    let marks: [String]
    let message: String?
    let key: ProseKey?
    @Environment(\.proseSelection) private var selection

    var body: some View {
        let start = leaf.markers.first?.x ?? leaf.indent
        let covered = key.map { selection?.covers($0) == true } ?? false
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            ForEach(Array(leaf.markers.enumerated()), id: \.offset) { k, m in
                let next = k + 1 < leaf.markers.count ? leaf.markers[k + 1].x : leaf.indent
                ProseMarkerView(marker: m.marker)
                    .frame(width: next - m.x, alignment: .leading)
            }
            MessageBlockView(block: block, marks: marks)
                // Inside a selection across messages: copied whole.
                .overlay {
                    if covered {
                        RoundedRectangle(cornerRadius: Radius.row)
                            .fill(Color(nsColor: .selectedTextBackgroundColor).opacity(0.5))
                            .allowsHitTesting(false)
                    }
                }
        }
        .padding(.leading, start)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .topLeading) {
            ForEach(leaf.quotes, id: \.self) { x in
                Rectangle().fill(Palette.lineStrong)
                    .frame(width: MessageProse.quoteBar)
                    .frame(maxHeight: .infinity)
                    .offset(x: x)
            }
        }
        // The prose's text view has its own menu with the same item.
        .contextMenu {
            if let message {
                Button {
                    FencedCode.copy(message)
                } label: {
                    Text("Copy Message", comment: "Transcript: copies the agent's whole message (context menu, VoiceOver action)")
                }
            }
        }
    }
}

/// A list item's marker beside a block that opens it (a fence or table as
/// an item's first block); in prose the text view draws it.
private struct ProseMarkerView: View {
    let marker: ProseMarker

    var body: some View {
        switch marker {
        case .bullet(let nested):
            Text(verbatim: nested ? "◦" : "•").foregroundStyle(Palette.dim)
        case .number(let n):
            Text(verbatim: n).foregroundStyle(Palette.dim).monospacedDigit()
        case .task(let checked):
            RoundedRectangle(cornerRadius: 3)
                .strokeBorder(checked ? Color.clear : Palette.lineStrong, lineWidth: 1)
                .background(RoundedRectangle(cornerRadius: 3).fill(checked ? Palette.ink : Color.clear))
                .overlay {
                    if checked {
                        Image(systemName: "checkmark").font(.system(size: 8, weight: .bold)).foregroundStyle(Palette.window)
                    }
                }
                .frame(width: 12, height: 12)
                .alignmentGuide(.firstTextBaseline) { $0[.bottom] - 1 }
                .accessibilityHidden(true)
        }
    }
}

/// A block that is not prose: a rule, an image, a table, fenced code.
struct MessageBlockView: View {
    let block: MessageBlock
    var marks: [String] = []

    var body: some View {
        switch block {
        case .rule:
            Rectangle().fill(Palette.lineStrong).frame(height: 0.5).frame(maxWidth: .infinity)
                .accessibilityHidden(true)
        case .image(let source, let alt): MessageImage(source: source, alt: alt)
        case .table(let t): MessageTableView(table: t, marks: marks)
        case .code(let language, let text): FencedCode(language: language, code: text, marks: marks)
        case .text, .heading, .list, .quote:
            // Prose: `ProseText` lays it out.
            EmptyView()
        }
    }
}

/// Links in the transcript: `ink` with a solid `dim` underline, never
/// blue, so they read as links beside `dim` words too. A search hit's
/// `ink` underline (`underlined`, applied first) stays on its own
/// characters: the only other `ink` underline is a hovered chrome link.
func linked(_ a: AttributedString) -> AttributedString {
    var a = a
    for run in a.runs where run.link != nil {
        a[run.range].foregroundColor = Palette.ink
        if run[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] == nil {
            a[run.range].underlineStyle = Text.LineStyle(pattern: .solid, color: Palette.dim)
        }
    }
    return a
}

/// The http(s) URLs written out in plain text as links (`BareURLs`): not
/// inside a Markdown link already, not in code.
nonisolated func autolinked(_ a: AttributedString) -> AttributedString {
    let text = String(a.characters)
    let found = BareURLs.find(in: text)
    guard !found.isEmpty else { return a }
    var a = a
    var at = a.startIndex
    var offset = 0
    for m in found {
        guard let url = URL(string: m.url) else { continue }
        let start = a.characters.index(at, offsetBy: m.start - offset)
        let end = a.characters.index(start, offsetBy: m.count)
        at = end
        offset = m.start + m.count
        let r = start..<end
        let taken = a[r].runs.contains { $0.link != nil || $0.inlinePresentationIntent?.contains(.code) == true }
        if !taken { a[r].link = url }
    }
    return a
}

/// A click on a link in the transcript opens the browser; ⌘-click copies
/// it. With the daemon's files elsewhere a file link opens sulky's file
/// tab or nothing, never the file with that path on this Mac (board 301).
struct LinkClicks: ViewModifier {
    @Environment(\.daemonFiles) private var files
    @Environment(\.openDaemonFile) private var open
    @Environment(\.remoteFiles) private var remote
    @Environment(\.messageSeq) private var seq

    func body(content: Content) -> some View {
        content.environment(\.openURL, OpenURLAction { url in
            if NSEvent.modifierFlags.contains(.command) {
                FencedCode.copy(url.absoluteString)
                return .handled
            }
            return DaemonLinks.route(url, files: files, open: open, remote: remote, seq: seq, anchor: .pointer) ? .handled : .systemAction
        })
    }
}

/// The transcripts below it learn whether the daemon's files are this
/// Mac's and which repos open in the file tab (`daemonFiles`): those of
/// workspace `ref`, or of the selected one.
struct DaemonFilesScope: ViewModifier {
    @Environment(AppModel.self) private var model
    var ref: String?

    func body(content: Content) -> some View {
        let shown = ref ?? model.selectedRef
        content
            .environment(\.daemonFiles, model.daemonFiles(ref: shown))
            .environment(\.remoteFiles, model.remoteFilesScope(ref: shown))
            .environment(\.openDaemonFile, shown.map { r in
                EnvironmentAction(id: r) { model.openLinkedFile(ref: r, root: $0.root, path: $0.path) }
            })
    }
}

/// A link in the app's own chrome (About, the commit card): `ink` with a
/// `dim` underline at rest, an `ink` one and the pointing hand under the
/// pointer.
struct LinkUnderline: ViewModifier {
    @State private var hovering = false

    func body(content: Content) -> some View {
        content
            .underline(color: hovering ? Palette.ink : Palette.dim)
            .onHover { hovering = $0 }
            .pointerStyle(.link)
    }
}

/// An image in a message. A local file (an absolute path) shows as a
/// thumbnail up to 320 × 150 with its path and size, Quick Look on click;
/// a remote image is not loaded until you click its chip (a request the
/// agent did not make); a relative path shows as a chip with the path.
/// With the daemon on another machine a host path is never read here
/// (whatever has that path on this Mac is another file): the image comes
/// through the daemon (`RemoteMessageImage`, board 611); where that is not
/// possible (no workspace in view) a chip with the path and “image on
/// <host>” (board 301).
struct MessageImage: View {
    let source: String
    let alt: String
    @Environment(\.daemonFiles) private var files
    @Environment(\.remoteFiles) private var remote
    @Environment(\.messageSeq) private var seq
    @State private var quickLook: URL?
    @State private var load = false

    var body: some View {
        if let remote, let seq, let request = remote.request(files.imageSource(source), seq: seq) {
            // Another machine's file, fetched through the daemon (board 611).
            RemoteMessageImage(request: request, source: source, alt: alt, scope: remote)
        } else if files.imageIsElsewhere(source) {
            elsewhere
        } else if let url = localURL, let image = NSImage(contentsOf: url) {
            VStack(alignment: .leading, spacing: 4) {
                Button { quickLook = url } label: {
                    Image(nsImage: image)
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                        .frame(maxWidth: 320, maxHeight: 150, alignment: .leading)
                        .clipShape(RoundedRectangle(cornerRadius: Radius.row))
                }
                .buttonStyle(.plain)
                .quickLookPreview($quickLook)
                Text(verbatim: "\(source) · \(Int(image.size.width)) × \(Int(image.size.height))")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text(verbatim: alt.isEmpty ? source : alt))
        } else if let url = remoteURL, load {
            AsyncImage(url: url) { image in
                image.resizable().aspectRatio(contentMode: .fit)
                    .frame(maxWidth: 320, maxHeight: 150, alignment: .leading)
                    .clipShape(RoundedRectangle(cornerRadius: Radius.row))
            } placeholder: {
                chip(url.host() ?? source)
            }
            .accessibilityLabel(Text(verbatim: alt.isEmpty ? source : alt))
        } else if let url = remoteURL {
            Button { load = true } label: { chip(url.host() ?? source) }
                .buttonStyle(.plain)
                .help(Text("Load the image from \(url.absoluteString)", comment: "Transcript: tooltip of a remote image not loaded yet"))
        } else {
            chip(source)
        }
    }

    private var localURL: URL? {
        if source.hasPrefix("file://") { return URL(string: source) }
        return source.hasPrefix("/") ? URL(fileURLWithPath: source) : nil
    }

    private var remoteURL: URL? {
        guard let u = URL(string: source), u.scheme == "https" || u.scheme == "http" else { return nil }
        return u
    }

    /// The board's chip on `fill-1`: the photo symbol, the path in SF Mono,
    /// where it is in `dim`.
    private var elsewhere: some View {
        let host = files.host ?? String(localized: "another machine", comment: "Transcript: the daemon's host while unknown")
        return HStack(spacing: Space.s2) {
            Image(systemName: "photo").foregroundStyle(Palette.dim)
            Text(verbatim: source).font(.style(.code)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.middle)
            Text("image on \(host)", comment: "Transcript: an image whose path is on the daemon's machine")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(RoundedRectangle(cornerRadius: Radius.row).fill(Palette.fill1))
        .accessibilityElement(children: .combine)
    }

    private func chip(_ label: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "photo").foregroundStyle(Palette.dim)
            Text(verbatim: alt.isEmpty ? label : "\(alt) · \(label)").foregroundStyle(Palette.ink).lineLimit(1)
        }
        .font(.style(.meta))
        .padding(.horizontal, Space.s2)
        .frame(height: 24)
        .background(Capsule().fill(Palette.fill1))
    }
}

/// A Markdown table as a grid: the header in `dim` 500 over a
/// `line-strong` rule, hairlines between rows, no frame, no stripes;
/// columns aligned as the separator row says. Wider than the message
/// column, it scrolls sideways with a fade at the cut edge.
struct MessageTableView: View {
    let table: MessageTable
    var marks: [String] = []
    /// A cell wraps beyond this width, so one long cell does not push the
    /// table past the column.
    static let cellCap: CGFloat = 240

    var body: some View {
        let ascent = BlockMetrics.bodyAscent
        SideScroll { grid }
            .alignmentGuide(.firstTextBaseline) { _ in ascent }
    }

    private var grid: some View {
        Grid(alignment: .leading, horizontalSpacing: Space.s4, verticalSpacing: 0) {
            GridRow {
                ForEach(table.header.indices, id: \.self) { c in
                    cell(table.header[c], c)
                        .font(.style(.bodyMedium))
                        .foregroundStyle(Palette.dim)
                        .padding(.bottom, 6)
                        .gridColumnAlignment(Self.horizontal(alignment(c)))
                }
            }
            rule(Palette.lineStrong)
            ForEach(Array(table.rows.enumerated()), id: \.offset) { r, row in
                GridRow {
                    ForEach(row.indices, id: \.self) { c in
                        cell(row[c], c)
                            .foregroundStyle(Palette.ink)
                            .padding(.vertical, 6)
                    }
                }
                if r < table.rows.count - 1 { rule(Palette.line) }
            }
        }
        .font(.style(.body))
    }

    private func alignment(_ c: Int) -> MarkdownTable.Alignment {
        c < table.alignments.count ? table.alignments[c] : .leading
    }

    private func cell(_ a: AttributedString, _ c: Int) -> some View {
        CappedWidth(cap: Self.cellCap) {
            Text(linked(underlined(a, marks)))
                .multilineTextAlignment(Self.text(alignment(c)))
                .lineSpacing(TypeStyle.body.lineSpacing)
        }
    }

    private func rule(_ color: Color) -> some View {
        Rectangle().fill(color).frame(height: 1).gridCellUnsizedAxes(.horizontal)
    }

    static func horizontal(_ a: MarkdownTable.Alignment) -> HorizontalAlignment {
        switch a {
        case .leading: .leading
        case .center: .center
        case .trailing: .trailing
        }
    }

    static func text(_ a: MarkdownTable.Alignment) -> TextAlignment {
        switch a {
        case .leading: .leading
        case .center: .center
        case .trailing: .trailing
        }
    }
}

/// A fenced code block: `fill-1`, a small radius, SF Mono 12, long lines
/// scroll sideways; the language and Copy (on hover) in the top-right
/// corner.
struct FencedCode: View {
    let language: String?
    let code: String
    var marks: [String] = []
    @State private var hovering = false
    @State private var copied = false

    var body: some View {
        let baseline = 10 + BlockMetrics.codeAscent
        SideScroll {
            Text(underlined(AttributedString(code), marks))
                .font(.style(.code))
                .lineSpacing(TypeStyle.code.lineSpacing)
                .foregroundStyle(Palette.ink)
                .fixedSize()
                .padding(.vertical, 10)
                .padding(.horizontal, Space.s3)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .overlay(alignment: .topTrailing) { corner }
        .onHover { hovering = $0 }
        .alignmentGuide(.firstTextBaseline) { _ in baseline }
    }

    private var corner: some View {
        HStack(spacing: 10) {
            if let language {
                Text(verbatim: language).foregroundStyle(Palette.dim)
            }
            Button(action: copy) {
                Group {
                    if copied {
                        Text("Copied", comment: "Code block in the transcript: its code is on the clipboard")
                    } else {
                        Text("Copy")
                    }
                }
                // Always there, as the board draws it: dim at rest, ink
                // under the pointer or once copied.
                .foregroundStyle(hovering || copied ? Palette.ink : Palette.dim)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("transcript.code.copy")
        }
        .font(.style(.meta))
        .padding(.horizontal, Space.s1)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.key))
        .padding(.top, 6)
        .padding(.trailing, 6)
    }

    private func copy() {
        FencedCode.copy(code)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            copied = false
        }
    }

    static func copy(_ code: String) {
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(code, forType: .string)
    }
}

/// The row's accessibility actions: Copy Message, and one Copy per code
/// block, as the row is one element and the corners' buttons are out of
/// reach.
struct CodeCopyActions: ViewModifier {
    let blocks: [MessageBlock]
    /// The message's Markdown source: a Copy Message action too.
    var message: String?

    func body(content: Content) -> some View {
        // One shape with or without code: a fence that opens while the
        // message streams keeps the row's identity.
        let codes = MessageBody.code(blocks)
        content.accessibilityActions {
            if let message {
                Button {
                    FencedCode.copy(message)
                } label: {
                    Text("Copy Message", comment: "Transcript: copies the agent's whole message (context menu, VoiceOver action)")
                }
            }
            ForEach(Array(codes.enumerated()), id: \.offset) { i, code in
                Button {
                    FencedCode.copy(code)
                } label: {
                    if codes.count == 1 {
                        Text("Copy Code", comment: "Transcript for VoiceOver: an action that copies a message's code block")
                    } else {
                        Text("Copy Code \(i + 1)", comment: "Transcript for VoiceOver: an action that copies one of a message's code blocks, by number")
                    }
                }
            }
        }
    }
}

/// The first baseline of a block that does not start with text the row's
/// mark can find (a scroll view hides it): the mark sits on the first line.
private enum BlockMetrics {
    static let bodyAscent = ceil(NSFont.systemFont(ofSize: TypeStyle.body.size).ascender)
    static let codeAscent = ceil(NSFont.monospacedSystemFont(ofSize: TypeStyle.code.size, weight: .regular).ascender)
}

/// Content at its own width when it fits; else a sideways scroll whose cut
/// edges fade, so it shows there is more.
struct SideScroll<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        ViewThatFits(in: .horizontal) {
            content
            FadingScroll { content }
        }
    }
}

private struct FadingScroll<Content: View>: View {
    @ViewBuilder var content: Content
    @State private var cut = Cut()

    struct Cut: Equatable {
        var leading = false
        var trailing = true
    }

    var body: some View {
        ScrollView(.horizontal) { content }
            .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
            .onScrollGeometryChange(for: Cut.self) { g in
                Cut(leading: g.contentOffset.x > 1,
                    trailing: g.contentOffset.x + g.containerSize.width < g.contentSize.width - 1)
            } action: { _, now in
                cut = now
            }
            .mask {
                HStack(spacing: 0) {
                    LinearGradient(colors: [.clear, .black], startPoint: .leading, endPoint: .trailing)
                        .frame(width: cut.leading ? 24 : 0)
                    Rectangle()
                    LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing)
                        .frame(width: cut.trailing ? 56 : 0)
                }
            }
    }
}

/// Its content at most `cap` wide: up to its ideal width, wrapping beyond.
/// Asked for its ideal size (a grid in a sideways scroll), a Text would
/// otherwise take one line however long.
///
/// The width ignores the proposal, so a table is the same size wherever it
/// stands, and when it is too wide the sideways scroll takes over. If a
/// cell yielded to the proposal, the grid would split a narrow offer
/// evenly (a URL column squeezed to a fifth of the message), and the
/// transcript's stacks, measuring with different offers, would get
/// different heights for one row. The text then ran past its row's end
/// and under the turn divider.
private struct CappedWidth: SwiftUI.Layout {
    let cap: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let s = subviews.first else { return .zero }
        let width = min(s.sizeThatFits(.unspecified).width, cap)
        return CGSize(width: width, height: s.sizeThatFits(ProposedViewSize(width: width, height: nil)).height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: bounds.width, height: nil))
    }
}
