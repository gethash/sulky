import AppKit
import SulkyKit
import SwiftUI

// A message's prose as one selectable text. SwiftUI selects each `Text` on
// its own, so a message drawn as a stack of paragraphs, headings and list
// items could only be selected one paragraph at a time. Its prose is laid
// out instead in one text view per run between code blocks, tables,
// images and rules, which stay views of their own. SwiftUI's `Text`
// ignores paragraph styles, so hanging indents need AppKit.
//
// The text views run on TextKit 1. TextKit 2 lays out only what it takes
// for its viewport and estimates the rest, and its text view then
// resized itself to that estimate behind SwiftUI's back: a message
// stood beside its row, blank, until an update measured it again, and a
// long plan opened with a gap above it. TextKit 1 lays out the whole
// run and keeps the frame SwiftUI gives it.
//
// The layout matches the stack it replaces (board “Markdown in the
// transcript”): the same gaps, 20 pt per list level, markers in `dim`, task
// boxes, quote bars; within a point after headings, where SwiftUI rounds
// each Text's height.

/// What stands before a list item's first line.
nonisolated enum ProseMarker: Equatable, Sendable {
    /// • at the top level, ◦ nested.
    case bullet(nested: Bool)
    case number(String)
    case task(checked: Bool)
}

/// A leaf of a message's block tree, placed: a paragraph, a heading or a
/// block drawn as a view of its own.
nonisolated struct ProseLeaf: Equatable, Sendable {
    enum Content: Equatable, Sendable {
        case text(AttributedString)
        case heading(level: Int, AttributedString)
        /// A rule, image, table or fenced code.
        case block(MessageBlock)
    }

    /// A marker on the leaf's first line, at `x`.
    struct Marker: Equatable, Sendable {
        var marker: ProseMarker
        var x: CGFloat
    }

    var content: Content
    /// Where the words start: 20 pt per list level, 12 per quote.
    var indent: CGFloat = 0
    /// The space above it, from the leaf before; 0 for the first.
    var gap: CGFloat = 0
    /// The markers of the list items this leaf opens, outermost first.
    var markers: [Marker] = []
    /// In a quote or a done task: the words in `dim`.
    var dim = false
    /// The x of each quote bar beside it, outermost first.
    var quotes: [CGFloat] = []

    var isProse: Bool {
        if case .block = content { false } else { true }
    }

    /// A heading of the message's own top level (none inside a list or a
    /// quote): what the outline lists and jumps to.
    var isTopLevelHeading: Bool {
        if case .heading = content { indent == 0 && quotes.isEmpty && markers.isEmpty } else { false }
    }
}

/// A run of prose leaves (one text view) or one block view.
nonisolated enum ProseSegment: Equatable, Sendable {
    case prose([ProseLeaf])
    case block(ProseLeaf)

    var first: ProseLeaf {
        switch self {
        case .prose(let ls): ls[0]
        case .block(let l): l
        }
    }

    /// Its words in `dim`: an interim message (board 307). Tables, code
    /// and images keep their look.
    var dimmed: ProseSegment {
        guard case .prose(let ls) = self else { return self }
        return .prose(ls.map { var l = $0; l.dim = true; return l })
    }

    var last: ProseLeaf {
        switch self {
        case .prose(let ls): ls[ls.count - 1]
        case .block(let l): l
        }
    }
}

nonisolated enum MessageProse {
    /// A list level's indent, the marker's column.
    static let listIndent: CGFloat = 20
    /// A quote's indent; its bar (2 pt) stands at the quote's left edge.
    static let quoteIndent: CGFloat = 12
    static let quoteBar: CGFloat = 2

    /// The blocks as leaves in reading order, each with its indent, the gap
    /// above it and the markers on its first line, as `MessageBlocks`
    /// spaces them.
    static func leaves(_ blocks: [MessageBlock]) -> [ProseLeaf] {
        var out: [ProseLeaf] = []
        walk(blocks, indent: 0, dim: false, tight: false, depth: 0, quotes: [], gap: 0, markers: [], into: &out)
        return out
    }

    private static func walk(_ blocks: [MessageBlock], indent: CGFloat, dim: Bool, tight: Bool, depth: Int,
                             quotes: [CGFloat], gap first: CGFloat, markers: [ProseLeaf.Marker], into out: inout [ProseLeaf]) {
        for (i, b) in blocks.enumerated() {
            let gap = i == 0 ? first : (tight ? 2 : MessageBlocks.gap(blocks[i - 1], b))
            let opens = i == 0 ? markers : []
            func leaf(_ c: ProseLeaf.Content) -> ProseLeaf {
                ProseLeaf(content: c, indent: indent, gap: gap, markers: opens, dim: dim, quotes: quotes)
            }
            switch b {
            case .text(let a):
                out.append(leaf(.text(a)))
            case .heading(let level, let a):
                out.append(leaf(.heading(level: level, a)))
            case .list(let list):
                for (j, item) in list.items.enumerated() {
                    let marker: ProseMarker = item.checked.map { .task(checked: $0) }
                        ?? (list.ordered ? .number("\(list.start + j).") : .bullet(nested: depth > 0))
                    let mine = (j == 0 ? opens : []) + [ProseLeaf.Marker(marker: marker, x: indent)]
                    let itemGap = j == 0 ? gap : 2
                    let itemDim = dim || item.checked == true
                    if item.blocks.isEmpty {
                        // An item with no words still shows its marker.
                        out.append(ProseLeaf(content: .text(AttributedString()), indent: indent + listIndent, gap: itemGap,
                                             markers: mine, dim: itemDim, quotes: quotes))
                    } else {
                        walk(item.blocks, indent: indent + listIndent, dim: itemDim, tight: true, depth: depth + 1,
                             quotes: quotes, gap: itemGap, markers: mine, into: &out)
                    }
                }
            case .quote(let q):
                walk(q, indent: indent + quoteIndent, dim: true, tight: false, depth: depth,
                     quotes: quotes + [indent], gap: gap, markers: opens, into: &out)
            case .rule, .image, .table, .code:
                out.append(leaf(.block(b)))
            }
        }
    }

    /// Consecutive prose leaves as one run; each other block on its own.
    static func segments(_ leaves: [ProseLeaf]) -> [ProseSegment] {
        var out: [ProseSegment] = []
        var run: [ProseLeaf] = []
        for l in leaves {
            if l.isProse {
                run.append(l)
            } else {
                if !run.isEmpty { out.append(.prose(run)); run = [] }
                out.append(.block(l))
            }
        }
        if !run.isEmpty { out.append(.prose(run)) }
        return out
    }

    /// The quote bars that run through the gap above a segment: those of
    /// the quotes both it and the segment above stand in.
    static func barsAcross(_ above: ProseSegment?, _ s: ProseSegment) -> [CGFloat] {
        guard let above else { return [] }
        let a = above.last.quotes
        return s.first.quotes.filter { a.contains($0) }
    }

    /// Plain text for the clipboard: a task box as `[ ]` or `[x]`, a line
    /// break inside a paragraph as a newline.
    static func plain(_ s: NSAttributedString) -> String {
        var out = ""
        let ns = s.string as NSString
        var at = 0
        while at < ns.length {
            var r = NSRange()
            let task = s.attribute(.proseTask, at: at, effectiveRange: &r) as? String
            let piece = ns.substring(with: r)
            if let task {
                out += piece.replacingOccurrences(of: "\u{FFFC}", with: task)
            } else {
                out += piece
            }
            at = NSMaxRange(r)
        }
        return out.replacingOccurrences(of: "\u{2028}", with: "\n")
    }
}

/// A message's prose layout — its leaves and segments — kept per message
/// instead of rebuilt in every body pass: the blocks are memoised upstream
/// (`MarkdownMemo`, by entry), and the layout follows them. Keyed by the
/// entry and checked against the message's text and the blocks themselves:
/// the blocks change while a message streams, when its sources end is cut
/// from the body, and when the Markdown memo's parse lands, and the layout
/// must follow them.
@MainActor enum ProseLayoutMemo {
    struct Layout {
        let leaves: [ProseLeaf]
        let segments: [ProseSegment]
    }

    private struct Memo {
        var message: String
        var blocks: [MessageBlock]
        var layout: Layout
    }

    private static var memo: [Int: Memo] = [:]
    /// The entries in insertion order, for the bound's eviction.
    private static var order: [Int] = []
    static let limit = 200

    /// The blocks as leaves and segments, kept per entry; without an entry
    /// or the message's text there is nothing to key by, and the layout is
    /// built as before.
    static func layout(_ blocks: [MessageBlock], message: String?, entry: Int?) -> (leaves: [ProseLeaf], segments: [ProseSegment]) {
        guard let message, let entry else {
            let leaves = MessageProse.leaves(blocks)
            return (leaves, MessageProse.segments(leaves))
        }
        if let m = memo[entry], m.message == message, m.blocks == blocks { return (m.layout.leaves, m.layout.segments) }
        let leaves = MessageProse.leaves(blocks)
        let layout = Layout(leaves: leaves, segments: MessageProse.segments(leaves))
        if memo[entry] == nil { order.append(entry) }
        memo[entry] = Memo(message: message, blocks: blocks, layout: layout)
        // Over the bound: the oldest message's layout goes, one at a time.
        while memo.count > limit, let old = order.first {
            order.removeFirst()
            memo.removeValue(forKey: old)
        }
        return (layout.leaves, layout.segments)
    }
}

extension NSAttributedString.Key {
    /// A task box's plain text (`[ ]`, `[x]`).
    nonisolated static let proseTask = NSAttributedString.Key("io.sulky.proseTask")
    /// The x of the quote bars beside a paragraph (`[CGFloat]`).
    nonisolated static let proseQuotes = NSAttributedString.Key("io.sulky.proseQuotes")
}

// MARK: - Attributes

/// The fonts and metrics of the prose, as `MessageBlockView` sets them.
@MainActor enum ProseStyle {
    static var body: NSFont { .systemFont(ofSize: TypeStyle.body.size) }
    static var code: NSFont { .monospacedSystemFont(ofSize: TypeStyle.code.size, weight: .regular) }

    /// h1 17/22, h2 15/20, h3–h6 13/18, semibold.
    static func heading(_ level: Int) -> (font: NSFont, lineHeight: CGFloat) {
        let (size, line): (CGFloat, CGFloat) = switch level {
        case 1: (17, 22)
        case 2: (15, 20)
        default: (13, 18)
        }
        return (.systemFont(ofSize: size, weight: .semibold), line)
    }

    /// A leaf's font and line height: the board's 13/18 for words.
    static func metrics(_ leaf: ProseLeaf) -> (font: NSFont, lineHeight: CGFloat) {
        if case .heading(let level, _) = leaf.content { heading(level) } else { (body, TypeStyle.body.lineHeight) }
    }

    private static let typesetter = NSLayoutManager()

    /// The fonts `NSFontManager.convert` produces, by input font: the
    /// conversion searches the font manager's list, and the same few fonts
    /// (body, code, headings, their bold and italic forms) come back run
    /// after run. The fonts are stable objects, so identity keys them; the
    /// bound only guards against a font ever coming back as a new object.
    private static var boldFonts: [NSFont: NSFont] = [:]
    private static var italicFonts: [NSFont: NSFont] = [:]
    static let fontLimit = 64

    private static func bold(_ f: NSFont) -> NSFont {
        if let c = boldFonts[f] { return c }
        let c = NSFontManager.shared.convert(f, toHaveTrait: .boldFontMask)
        if boldFonts.count >= fontLimit { boldFonts = [:] }
        boldFonts[f] = c
        return c
    }

    private static func italic(_ f: NSFont) -> NSFont {
        if let c = italicFonts[f] { return c }
        let c = NSFontManager.shared.convert(f, toHaveTrait: .italicFontMask)
        if italicFonts.count >= fontLimit { italicFonts = [:] }
        italicFonts[f] = c
        return c
    }

    /// What a line of `leaf` has above its glyphs beyond the font's own
    /// line: TextKit puts a fixed line height's extra space there.
    static func lead(_ leaf: ProseLeaf) -> CGFloat {
        let (font, line) = metrics(leaf)
        return max(0, line - typesetter.defaultLineHeight(for: font))
    }

    /// The first leaf's `lead`: the run stands that much higher, so its
    /// glyphs sit where a Text's would.
    static func lead(_ leaves: [ProseLeaf]) -> CGFloat {
        leaves.first.map(lead) ?? 0
    }

    static func color(_ name: String) -> NSColor { NSColor(named: name) ?? .labelColor }

    /// The tooltip of a path on the daemon's machine that sulky cannot
    /// open (board 301).
    static func fileElsewhere(_ host: String?) -> String {
        let host = host ?? String(localized: "another machine", comment: "Transcript: the daemon's host while unknown")
        return String(localized: "a file on \(host) – outside the workspace, sulky cannot open it here", comment: "Transcript: tooltip of a path on the daemon's machine")
    }

    /// The tooltip of a link to an image on the daemon's machine that can
    /// be downloaded (board 611).
    static func imageElsewhere(_ host: String?) -> String {
        let host = host ?? String(localized: "another machine", comment: "Transcript: the daemon's host while unknown")
        return String(localized: "an image on \(host) – click to download it", comment: "Transcript: tooltip of a link to an image on the daemon's machine")
    }

    /// A body line's own height, without the board's extra space.
    static var lineBox: CGFloat { typesetter.defaultLineHeight(for: body) }

    /// The first line's baseline from the text view's top: where the row's
    /// mark aligns.
    static func firstBaseline(_ leaves: [ProseLeaf]) -> CGFloat {
        guard let first = leaves.first else { return 0 }
        return lead(first) + ceil(metrics(first).font.ascender)
    }

    /// The leaves as one attributed string: a paragraph each, the gaps as
    /// the space before it. Lines have the board's fixed height, the extra
    /// space above the glyphs; a SwiftUI Text has it between lines, so a
    /// paragraph's gap is that much smaller (a list item's 2 pt becomes 0).
    /// With the daemon's files elsewhere (`files`), a link to a path sulky
    /// cannot show is no link: `ink` over a `line-strong` underline, its
    /// tooltip says why (board 301).
    static func attributed(_ leaves: [ProseLeaf], marks: [String], files: DaemonFiles = DaemonFiles()) -> NSAttributedString {
        let out = NSMutableAttributedString()
        var headings = 0
        for (k, leaf) in leaves.enumerated() {
            let (font, lineHeight) = metrics(leaf)
            let words: AttributedString = switch leaf.content {
            case .text(let a), .heading(_, let a): a
            case .block: AttributedString()
            }
            let ps = NSMutableParagraphStyle()
            ps.minimumLineHeight = lineHeight
            ps.maximumLineHeight = lineHeight
            ps.paragraphSpacingBefore = k == 0 ? 0 : max(0, leaf.gap - lead(leaf))
            ps.firstLineHeadIndent = leaf.markers.first?.x ?? leaf.indent
            ps.headIndent = leaf.indent
            ps.tabStops = (leaf.markers.dropFirst().map(\.x) + (leaf.markers.isEmpty ? [] : [leaf.indent]))
                .map { NSTextTab(textAlignment: .left, location: $0) }
            ps.defaultTabInterval = 28

            var base: [NSAttributedString.Key: Any] = [.font: font, .paragraphStyle: ps]
            if !leaf.quotes.isEmpty { base[.proseQuotes] = leaf.quotes }
            let para = NSMutableAttributedString()
            for m in leaf.markers {
                para.append(marker(m.marker, base: base))
                para.append(NSAttributedString(string: "\t", attributes: base))
            }
            para.append(inline(words, font: font, color: color(leaf.dim ? "dim" : "ink"), base: base, marks: marks, files: files))
            // The outline finds a top-level heading by its place (`HeadingAnchors`).
            if leaf.isTopLevelHeading {
                para.addAttribute(.proseHeading, value: headings, range: NSRange(location: 0, length: para.length))
                headings += 1
            }
            if k < leaves.count - 1 {
                para.append(NSAttributedString(string: "\n", attributes: base))
            }
            out.append(para)
        }
        return out
    }

    private static func marker(_ m: ProseMarker, base: [NSAttributedString.Key: Any]) -> NSAttributedString {
        var a = base
        a[.foregroundColor] = color("dim")
        switch m {
        case .bullet(let nested):
            return NSAttributedString(string: nested ? "◦" : "•", attributes: a)
        case .number(let n):
            a[.font] = NSFont.monospacedDigitSystemFont(ofSize: TypeStyle.body.size, weight: .regular)
            return NSAttributedString(string: n, attributes: a)
        case .task(let checked):
            let box = NSTextAttachment()
            box.image = taskBox(checked)
            box.image?.accessibilityDescription = checked
                ? String(localized: "done", comment: "Transcript for VoiceOver: a checked task in a list")
                : String(localized: "not done", comment: "Transcript for VoiceOver: an unchecked task in a list")
            // The box's bottom 1 pt under the baseline, as `ProseMarkerView` sets it.
            box.bounds = CGRect(x: 0, y: -1, width: 12, height: 12)
            let s = NSMutableAttributedString(attachment: box)
            s.addAttributes(base, range: NSRange(location: 0, length: s.length))
            s.addAttribute(.proseTask, value: checked ? "[x]" : "[ ]", range: NSRange(location: 0, length: s.length))
            return s
        }
    }

    /// A task item's box: a `line-strong` outline, or filled `ink` with a
    /// check in the ground's colour. Drawn when shown, so it follows the
    /// appearance.
    private static func taskBox(_ checked: Bool) -> NSImage {
        NSImage(size: NSSize(width: 12, height: 12), flipped: false) { r in
            let path = NSBezierPath(roundedRect: r.insetBy(dx: 0.5, dy: 0.5), xRadius: 3, yRadius: 3)
            if checked {
                color("ink").setFill()
                NSBezierPath(roundedRect: r, xRadius: 3, yRadius: 3).fill()
                let config = NSImage.SymbolConfiguration(pointSize: 8, weight: .bold)
                    .applying(NSImage.SymbolConfiguration(paletteColors: [color("window")]))
                if let check = NSImage(systemSymbolName: "checkmark", accessibilityDescription: nil)?.withSymbolConfiguration(config) {
                    let s = check.size
                    check.draw(in: NSRect(x: (r.width - s.width) / 2, y: (r.height - s.height) / 2, width: s.width, height: s.height))
                }
            } else {
                color("line-strong").setStroke()
                path.lineWidth = 1
                path.stroke()
            }
            return true
        }
    }

    /// The words with their inline Markdown: bold, italic, code spans in
    /// SF Mono 12, strikethrough, links in `ink` with a `dim` underline,
    /// search hits underlined in `ink`. A line break inside the paragraph
    /// stays in it (U+2028), so it gets no paragraph gap.
    private static func inline(_ a: AttributedString, font: NSFont, color: NSColor,
                               base: [NSAttributedString.Key: Any], marks: [String], files: DaemonFiles) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for run in a.runs {
            let text = String(a[run.range].characters).replacingOccurrences(of: "\n", with: "\u{2028}")
            var attrs = base
            attrs[.foregroundColor] = color
            let intent = run.inlinePresentationIntent ?? []
            var f = intent.contains(.code) ? code : font
            if intent.contains(.stronglyEmphasized) {
                f = bold(f)
                if !intent.contains(.code) { f = .systemFont(ofSize: f.pointSize, weight: .bold) }
            }
            if intent.contains(.emphasized) {
                f = italic(f)
            }
            attrs[.font] = f
            if intent.contains(.strikethrough) {
                attrs[.strikethroughStyle] = NSUnderlineStyle.single.rawValue
            }
            let action = run.link.map { files.link($0) }
            if action == .inert {
                attrs[.foregroundColor] = Self.color("ink")
                attrs[.underlineStyle] = NSUnderlineStyle.single.rawValue
                attrs[.underlineColor] = Self.color("line-strong")
                attrs[.toolTip] = fileElsewhere(files.host)
            } else if case .download? = action, let url = run.link {
                // Clickable (the card offers Download…), drawn like a path
                // that does not open.
                attrs[.link] = url
                attrs[.foregroundColor] = Self.color("ink")
                attrs[.underlineStyle] = NSUnderlineStyle.single.rawValue
                attrs[.underlineColor] = Self.color("line-strong")
                attrs[.toolTip] = imageElsewhere(files.host)
            } else if let url = run.link {
                attrs[.link] = url
                attrs[.foregroundColor] = Self.color("ink")
                attrs[.underlineStyle] = NSUnderlineStyle.single.rawValue
                attrs[.underlineColor] = Self.color("dim")
            }
            out.append(NSAttributedString(string: text, attributes: attrs))
        }
        let ns = out.string as NSString
        for w in marks where !w.isEmpty {
            var from = 0
            while from < ns.length {
                let r = ns.range(of: w, options: .caseInsensitive, range: NSRange(location: from, length: ns.length - from))
                if r.location == NSNotFound { break }
                out.addAttributes([.underlineStyle: NSUnderlineStyle.single.rawValue, .underlineColor: Self.color("ink")], range: r)
                from = NSMaxRange(r)
            }
        }
        return out
    }
}

// MARK: - The view

/// A run of a message's prose, selectable as one text: a drag crosses
/// paragraphs, headings and list items. ⌘C copies plain text; a link opens
/// on click and is copied on ⌘-click; the context menu adds Copy Message.
struct ProseText: NSViewRepresentable {
    let leaves: [ProseLeaf]
    var marks: [String] = []
    /// The whole message's text, for Copy Message; nil: no such item.
    var message: String?
    /// Its place in the transcript's selection across messages; nil: it
    /// selects on its own.
    var key: ProseKey?
    /// The message it belongs to and how many of the message's top-level
    /// headings the runs before it hold: where the outline finds its headings.
    var anchor: Anchor?

    struct Anchor: Equatable {
        var scope: Int
        var base: Int
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> ProseTextView {
        let v = ProseTextView.make()
        v.delegate = context.coordinator
        return v
    }

    func updateNSView(_ v: ProseTextView, context: Context) {
        v.message = message
        let c = context.coordinator
        let files = context.environment.daemonFiles
        c.open = context.environment.openDaemonFile
        c.remote = context.environment.remoteFiles
        c.seq = context.environment.messageSeq
        if c.leaves != leaves || c.marks != marks || c.files != files {
            c.leaves = leaves
            c.marks = marks
            c.files = files
            v.show(ProseStyle.attributed(leaves, marks: marks, files: files))
        }
        v.join(key.flatMap { k in context.environment.proseSelection.map { ($0, k) } })
        if let anchor, let registry = context.environment.headingAnchors {
            registry.register(v, scope: anchor.scope, base: anchor.base)
        } else {
            v.headingAnchors?.unregister(v)
        }
    }

    static func dismantleNSView(_ v: ProseTextView, coordinator: Coordinator) {
        v.join(nil)
        v.headingAnchors?.unregister(v)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView v: ProseTextView, context: Context) -> CGSize? {
        v.fit(width: proposal.width)
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var leaves: [ProseLeaf]?
        var marks: [String] = []
        var files = DaemonFiles()
        var open: EnvironmentAction<(root: String, path: String)>?
        var remote: RemoteFilesScope?
        var seq: Int?

        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            if NSEvent.modifierFlags.contains(.command) {
                let url = (link as? URL)?.absoluteString ?? (link as? String) ?? ""
                FencedCode.copy(url)
                return true
            }
            // A file of the daemon's machine opens as sulky's file tab, never
            // as the file with that path on this Mac.
            guard let url = (link as? URL) ?? (link as? String).flatMap({ URL(string: $0) }) else { return false }
            return DaemonLinks.route(url, files: files, open: open, remote: remote, seq: seq, anchor: .text(textView, charIndex))
        }
    }
}

/// The text view behind `ProseText`: read-only, transparent, no insets,
/// sized by SwiftUI at the width it offers.
final class ProseTextView: NSTextView {
    var message: String?
    /// The registry that knows where this view's headings stand.
    weak var headingAnchors: HeadingAnchors?
    private var measured: (width: CGFloat, size: CGSize)?
    /// The transcript's selection this view takes part in, and its place.
    private(set) weak var group: ProseSelection?
    private(set) var key: ProseKey?
    /// The part of the group's selection drawn on it.
    private var drawn: NSRange?

    var textLength: Int { textStorage?.length ?? 0 }

    func join(_ to: (ProseSelection, ProseKey)?) {
        if group === to?.0, key == to?.1 { return }
        if let group, let key { group.unregister(self, as: key) }
        showSelection(nil)
        group = to?.0
        key = to?.1
        if let group, let key { group.register(self, as: key) }
    }

    /// A text view on TextKit 1 (see the file's top).
    static func make() -> ProseTextView { ProseTextView(usingTextLayoutManager: false) }

    // Both designated initializers, so `init(usingTextLayoutManager:)` is
    // inherited.
    override init(frame: NSRect) {
        super.init(frame: frame)
        setUp()
    }

    override init(frame: NSRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        setUp()
    }

    private func setUp() {
        isEditable = false
        isSelectable = true
        isRichText = true
        drawsBackground = false
        textContainerInset = .zero
        textContainer?.lineFragmentPadding = 0
        // TextKit 1 holds a tracking container to the view's width, which is
        // 0 while SwiftUI measures, so every message measured 0 pt tall: the
        // width is set in `fit` and `setFrameSize` instead.
        textContainer?.widthTracksTextView = false
        isVerticallyResizable = false
        isHorizontallyResizable = false
        usesFontPanel = false
        allowsUndo = false
        focusRingType = .none
        // Our own colours and underline stay; only the pointer changes.
        linkTextAttributes = [.cursor: NSCursor.pointingHand]
    }

    required init?(coder: NSCoder) { fatalError("not used") }

    /// New words; the selection stays where it still fits (a streaming
    /// message only grows).
    func show(_ s: NSAttributedString) {
        let kept = selectedRanges
        textStorage?.setAttributedString(s)
        measured = nil
        let length = s.length
        let fits = kept.map(\.rangeValue).filter { NSMaxRange($0) <= length }
        if !fits.isEmpty, fits.contains(where: { $0.length > 0 }) {
            selectedRanges = fits.map { NSValue(range: $0) }
        }
        if let group, let key { showSelection(group.selected(key, length: length)) }
        invalidateIntrinsicContentSize()
    }

    /// Only one text view can be first responder. Each view draws its own
    /// part of the selection behind its glyphs, using TextKit’s line breaks.
    func showSelection(_ range: NSRange?) {
        guard drawn != range else { return }
        drawn = range
        needsDisplay = true
    }

    private func drawSelection(in rect: NSRect) {
        guard let r = drawn, r.length > 0, NSMaxRange(r) <= textLength,
              let lm = layoutManager, let container = textContainer else { return }
        let glyphs = lm.glyphRange(forCharacterRange: r, actualCharacterRange: nil)
        let origin = textContainerOrigin
        NSColor.selectedTextBackgroundColor.setFill()
        lm.enumerateEnclosingRects(forGlyphRange: glyphs, withinSelectedGlyphRange: glyphs, in: container) { frame, _ in
            let box = frame.offsetBy(dx: origin.x, dy: origin.y)
            if box.intersects(rect) { box.fill() }
        }
    }

    // MARK: Selecting across messages

    /// A drag that starts here selects into the transcript's other prose
    /// runs; a click without a drag follows a link. A double or triple
    /// click, or a shift-click, is the text view's own and stays in it.
    override func mouseDown(with event: NSEvent) {
        guard let group, let key, let window, event.clickCount == 1,
              !event.modifierFlags.contains(.shift) else {
            group?.clear()
            super.mouseDown(with: event)
            return
        }
        window.makeFirstResponder(self)
        let start = characterIndexForInsertion(at: convert(event.locationInWindow, from: nil))
        group.begin(ProseSelection.Point(key: key, offset: start))
        var dragged = false
        var last = event
        let scroller = enclosingScrollView
        NSEvent.startPeriodicEvents(afterDelay: 0.1, withPeriod: 0.05)
        defer { NSEvent.stopPeriodicEvents() }
        while let next = window.nextEvent(matching: [.leftMouseDragged, .leftMouseUp, .periodic]) {
            if next.type == .leftMouseDragged { last = next; dragged = true }
            if dragged {
                // Mouse-up may be farther along than the last drag event.
                // Periodic events have no pointer location of their own.
                if next.type != .leftMouseUp { scroller?.contentView.autoscroll(with: last) }
                let location = next.type == .periodic ? last.locationInWindow : next.locationInWindow
                if let p = group.point(at: location, in: window) { group.extend(p) }
            }
            if next.type == .leftMouseUp { break }
        }
        group.end()
        guard dragged, !group.isEmpty else {
            group.clear()
            if !dragged { followLink(at: start) }
            return
        }
        // The view it started in may have scrolled out; the keys go to one
        // that is still there, for ⌘C.
        if self.window == nil, let focus = group.focus, let v = group.view(focus.key) {
            v.window?.makeFirstResponder(v)
        }
    }

    private func followLink(at index: Int) {
        guard index < textLength, let link = textStorage?.attribute(.link, at: index, effectiveRange: nil) else { return }
        clicked(onLink: link, at: index)
    }

    override func resignFirstResponder() -> Bool {
        let ok = super.resignFirstResponder()
        if ok, let group, !group.tracking { group.clear() }
        return ok
    }

    override func validateUserInterfaceItem(_ item: any NSValidatedUserInterfaceItem) -> Bool {
        if item.action == #selector(copy(_:)), let group, !group.isEmpty { return true }
        return super.validateUserInterfaceItem(item)
    }

    /// The size at `width`; without one, the words on as few lines as their
    /// breaks allow, as a Text's ideal size.
    func fit(width: CGFloat?) -> CGSize {
        let w = width.map { max(1, $0) } ?? .greatestFiniteMagnitude
        if let m = measured, m.width == w { return m.size }
        guard let lm = layoutManager, let container = textContainer else { return .zero }
        container.size = NSSize(width: w, height: .greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let used = lm.usedRect(for: container)
        let size = CGSize(width: width ?? ceil(used.width), height: ceil(used.height))
        measured = (w, size)
        // Back to the width it is shown at.
        if bounds.width > 0, bounds.width != w {
            container.size = NSSize(width: bounds.width, height: .greatestFiniteMagnitude)
        }
        return size
    }

    override func setFrameSize(_ size: NSSize) {
        super.setFrameSize(size)
        if let container = textContainer, size.width > 0, container.size.width != size.width {
            container.size = NSSize(width: size.width, height: .greatestFiniteMagnitude)
        }
    }

    override var intrinsicContentSize: NSSize { NSSize(width: NSView.noIntrinsicMetric, height: NSView.noIntrinsicMetric) }

    // MARK: Copy

    override func copy(_ sender: Any?) {
        let text = selectedPlain()
        guard !text.isEmpty else { return }
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(text, forType: .string)
    }

    override var writablePasteboardTypes: [NSPasteboard.PasteboardType] { [.string] }

    /// Plain text for the string type. The URL types that the context
    /// menu's Copy Link asks for go to AppKit, which writes the link's URL.
    override func writeSelection(to pboard: NSPasteboard, type: NSPasteboard.PasteboardType) -> Bool {
        guard type == .string else { return super.writeSelection(to: pboard, type: type) }
        return pboard.setString(selectedPlain(), forType: .string)
    }

    private func selectedPlain() -> String {
        if let group, !group.isEmpty { return group.text }
        guard let storage = textStorage else { return "" }
        return selectedRanges.map(\.rangeValue)
            .filter { $0.length > 0 && NSMaxRange($0) <= storage.length }
            .map { MessageProse.plain(storage.attributedSubstring(from: $0)) }
            .joined(separator: "\n")
    }

    @objc private func copyMessage(_ sender: Any?) {
        guard let message else { return }
        FencedCode.copy(message)
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        let menu = super.menu(for: event) ?? NSMenu()
        guard message != nil else { return menu }
        let item = NSMenuItem(title: String(localized: "Copy Message", comment: "Transcript: copies the agent's whole message (context menu, VoiceOver action)"),
                              action: #selector(copyMessage(_:)), keyEquivalent: "")
        item.target = self
        menu.insertItem(item, at: 0)
        menu.insertItem(.separator(), at: 1)
        return menu
    }

    // MARK: Quote bars

    override func drawBackground(in rect: NSRect) {
        super.drawBackground(in: rect)
        drawSelection(in: rect)
        guard let storage = textStorage, storage.length > 0, let lm = layoutManager,
              let container = textContainer else { return }
        // Each bar from the first line of the first paragraph that has it to
        // the last line of the last one in a row.
        var open: [CGFloat: (top: CGFloat, bottom: CGFloat)] = [:]
        var spans: [(x: CGFloat, top: CGFloat, bottom: CGFloat)] = []
        // A Text's line around the glyphs: from the ascender above the
        // baseline to the descent below it.
        let ascent = ceil(ProseStyle.body.ascender)
        let line = ProseStyle.lineBox
        lm.enumerateLineFragments(forGlyphRange: lm.glyphRange(for: container)) { frame, _, _, glyphs, _ in
            let offset = lm.characterIndexForGlyph(at: glyphs.location)
            let bars = offset < storage.length ? (storage.attribute(.proseQuotes, at: offset, effectiveRange: nil) as? [CGFloat] ?? []) : []
            let baseline = frame.minY + lm.location(forGlyphAt: glyphs.location).y
            let top = baseline - ascent
            let bottom = baseline + (line - ascent)
            for x in open.keys where !bars.contains(x) {
                if let s = open.removeValue(forKey: x) { spans.append((x, s.top, s.bottom)) }
            }
            for x in bars {
                if let s = open[x] { open[x] = (s.top, bottom) } else { open[x] = (top, bottom) }
            }
        }
        spans += open.map { ($0.key, $0.value.top, $0.value.bottom) }
        guard !spans.isEmpty else { return }
        ProseStyle.color("line-strong").setFill()
        for s in spans {
            NSRect(x: s.x, y: s.top, width: MessageProse.quoteBar, height: s.bottom - s.top).fill()
        }
    }
}
