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
/// copies it.
struct MessageBody: View {
    let blocks: [MessageBlock]
    var marks: [String] = []

    var body: some View {
        // One stack also for a lone paragraph: a table or fence that
        // arrives while the message streams keeps the text's identity
        // (and its selection).
        MessageBlocks(blocks: blocks, marks: marks)
            .modifier(LinkClicks())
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
/// a heading; 2 inside a list item. `dim` for a quote and a done task.
struct MessageBlocks: View {
    let blocks: [MessageBlock]
    var marks: [String] = []
    var dim = false
    /// Inside a list item: the item's blocks sit 2 pt apart.
    var tight = false
    var depth = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { i, b in
                MessageBlockView(block: b, marks: marks, dim: dim, depth: depth)
                    .padding(.top, i == 0 ? 0 : gap(blocks[i - 1], b))
            }
        }
    }

    private func gap(_ above: MessageBlock, _ b: MessageBlock) -> CGFloat {
        if tight { return 2 }
        switch (above, b) {
        case (_, .heading): return 14
        case (.heading, _): return 6
        case (.rule, _), (_, .rule): return 14
        case (.table, _), (_, .table), (.code, _), (_, .code): return 10
        default: return 8
        }
    }
}

/// One block of a message.
struct MessageBlockView: View {
    let block: MessageBlock
    var marks: [String] = []
    var dim = false
    var depth = 0

    var body: some View {
        switch block {
        case .text(let a): paragraph(a)
        case .heading(let level, let a): heading(level, a)
        case .list(let l): MessageListView(list: l, marks: marks, dim: dim, depth: depth)
        case .quote(let q):
            MessageBlocks(blocks: q, marks: marks, dim: true, depth: depth)
                .padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(Palette.lineStrong).frame(width: 2) }
        case .rule:
            Rectangle().fill(Palette.lineStrong).frame(height: 0.5).frame(maxWidth: .infinity)
                .accessibilityHidden(true)
        case .image(let source, let alt): MessageImage(source: source, alt: alt)
        case .table(let t): MessageTableView(table: t, marks: marks)
        case .code(let language, let text): FencedCode(language: language, code: text, marks: marks)
        }
    }

    private func paragraph(_ a: AttributedString) -> some View {
        // Every line, always: a stack that is short of height must not
        // cut the words to their first line.
        Text(linked(underlined(a, marks)))
            .foregroundStyle(dim ? Palette.dim : Palette.ink)
            .lineSpacing(TypeStyle.body.lineSpacing)
            .fixedSize(horizontal: false, vertical: true)
    }

    /// h1 17/22, h2 15/20, h3–h6 13/18, all semibold `ink`; no rule under
    /// a heading.
    private func heading(_ level: Int, _ a: AttributedString) -> some View {
        let (size, line): (CGFloat, CGFloat) = switch level {
        case 1: (17, 22)
        case 2: (15, 20)
        default: (13, 18)
        }
        let natural = NSFont.systemFont(ofSize: size).ascender - NSFont.systemFont(ofSize: size).descender
        return Text(linked(underlined(a, marks)))
            .font(.system(size: size, weight: .semibold))
            .foregroundStyle(Palette.ink)
            .lineSpacing(max(0, line - natural))
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.isHeader)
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
/// it.
struct LinkClicks: ViewModifier {
    func body(content: Content) -> some View {
        content.environment(\.openURL, OpenURLAction { url in
            guard NSEvent.modifierFlags.contains(.command) else { return .systemAction }
            FencedCode.copy(url.absoluteString)
            return .handled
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

/// A list: bullets and numbers in `dim`, 20 pt in per level, nested
/// bullets as rings; a task item has a 12 pt box instead (filled `ink`
/// when done, its words then `dim`). The boxes show state only.
struct MessageListView: View {
    let list: MessageList
    var marks: [String] = []
    var dim = false
    var depth = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(Array(list.items.enumerated()), id: \.offset) { i, item in
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    marker(i, item)
                        .frame(width: 20, alignment: .leading)
                    MessageBlocks(blocks: item.blocks, marks: marks, dim: dim || item.checked == true, tight: true, depth: depth + 1)
                }
                .accessibilityElement(children: .combine)
                .accessibilityValue(item.checked.map { $0 ? Text("done", comment: "Transcript for VoiceOver: a checked task in a list") : Text("not done", comment: "Transcript for VoiceOver: an unchecked task in a list") } ?? Text(verbatim: ""))
            }
        }
    }

    @ViewBuilder private func marker(_ i: Int, _ item: MessageList.Item) -> some View {
        if let checked = item.checked {
            TaskBox(checked: checked)
                .alignmentGuide(.firstTextBaseline) { $0[.bottom] - 1 }
        } else if list.ordered {
            Text(verbatim: "\(list.start + i).").foregroundStyle(Palette.dim).monospacedDigit()
        } else {
            Text(verbatim: depth == 0 ? "•" : "◦").foregroundStyle(Palette.dim)
        }
    }
}

/// A task item's box: a `line-strong` outline, or filled `ink` with a
/// check in the ground's colour.
private struct TaskBox: View {
    let checked: Bool

    var body: some View {
        RoundedRectangle(cornerRadius: 3)
            .strokeBorder(checked ? Color.clear : Palette.lineStrong, lineWidth: 1)
            .background(RoundedRectangle(cornerRadius: 3).fill(checked ? Palette.ink : Color.clear))
            .overlay {
                if checked {
                    Image(systemName: "checkmark").font(.system(size: 8, weight: .bold)).foregroundStyle(Palette.window)
                }
            }
            .frame(width: 12, height: 12)
            .accessibilityHidden(true)
    }
}

/// An image in a message. A local file (an absolute path) shows as a
/// thumbnail up to 320 × 150 with its path and size, Quick Look on click;
/// a remote image is not loaded until you click its chip (a request the
/// agent did not make); a relative path shows as a chip with the path.
struct MessageImage: View {
    let source: String
    let alt: String
    @State private var quickLook: URL?
    @State private var load = false

    var body: some View {
        if let url = localURL, let image = NSImage(contentsOf: url) {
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

/// The row's accessibility actions: one Copy per code block, as the row
/// is one element and the corners' buttons are out of reach.
struct CodeCopyActions: ViewModifier {
    let blocks: [MessageBlock]

    func body(content: Content) -> some View {
        // One shape with or without code: a fence that opens while the
        // message streams keeps the row's identity.
        let codes = MessageBody.code(blocks)
        content.accessibilityActions {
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
