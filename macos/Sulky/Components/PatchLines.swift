import AppKit
import SulkyKit
import SwiftUI

/// Where a line's cards go (the Diff window's comments): under the line
/// at `index` in the file's flat line list, on the right (new) side or the
/// left; `other` is a split row's old line when it has one.
struct PatchAnchor: Hashable {
    let index: Int
    let right: Bool
    let other: Int?
}

/// The shared line rows of a patch (Diff README): hunk heads on `fill-1`,
/// then the lines, unified (one number column; + and − carry the change
/// besides the color) or split (old and new aligned, the empty side
/// blank). Number 40, sign 22, code, a 12 pt trailing inset in both
/// layouts; added lines on `add-bg`, removed on `del-bg`, changed words
/// on `add-strong`/`del-strong`; code shaded without color
/// (`FileHighlight`).
///
/// Used by the Diff window (with its selection, comments and VoiceOver as
/// `chrome` and `below`), Files › Changes and a commit's tab (read-only),
/// and the transcript's edits (read-only, with a row cap).
struct PatchLines<Chrome: ViewModifier, Below: View, Accessory: View>: View {
    /// One file's hunks; their `start`s count in the file's flat line list.
    let hunks: [DiffHunk]
    /// The file's path: it picks the shading's language.
    let path: String
    var layout: DiffLayout = .unified
    /// On: a long line wraps and hangs under its own code. Off: a line
    /// never wraps and takes its full width, for a card that scrolls
    /// sideways (the caller's horizontal `ScrollView`).
    var wrap = true
    /// At most this many line rows (unified lines or split rows); the
    /// caller says how many more there are (`PatchRows.count`).
    var cap: Int?
    /// Changed words per line (Character offsets into the line's text),
    /// drawn on `add-strong`/`del-strong` behind added and removed lines.
    var marks: [DiffLine.Key: [Range<Int>]] = [:]
    /// The rows to draw instead of computing them: the Diff window memoises
    /// them per (file, layout, gaps) so a sideways scroll or a selection
    /// change does not rebuild them for the whole file. Nil: computed from
    /// `hunks`, `layout`, `cap` and the gap rows as below.
    var rows: [PatchRow]? = nil
    /// Wrap Lines off in the Diff window: how far the code has
    /// moved sideways. Every line's code moves by it, clipped at the sign
    /// column, so all lines move as one block while numbers, signs, hunk
    /// heads and cards stay; a 0.5 pt `line-strong` marks the pinned edge
    /// once moved. Nil: the code is laid out as `wrap` says, unmoved.
    var shift: CGFloat?
    /// More Context: a gap row above the first hunk and
    /// between hunks names the unchanged lines git left out, with this
    /// action. Nil: no gap rows.
    var moreContext: (() -> Void)?
    /// What a line has besides its ground: selection, click, VoiceOver.
    /// Gets the line's index in the file's flat line list.
    let chrome: (Int, DiffLine) -> Chrome
    /// Cards under a line or split row (comments).
    let below: (PatchAnchor) -> Below
    /// The hunk head's trailing part (turn chips); gets the hunk and its
    /// index.
    let accessory: (DiffHunk, Int) -> Accessory

    var body: some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(rows ?? PatchRows.rows(hunks, layout: layout, cap: cap, gaps: moreContext != nil), id: \.self) { row in
                switch row {
                case .gap(let n, let lines):
                    gap(lines, above: n == 0)
                case .head(let n):
                    head(hunks[n], index: n)
                case .line(let n, let i):
                    unified(line(n, i), index: i)
                    below(PatchAnchor(index: i, right: true, other: nil))
                case .split(let n, let r):
                    split(r, hunk: n)
                    below(PatchAnchor(index: r.right ?? r.left ?? -1, right: r.right != nil, other: r.left))
                }
            }
        }
        // Rows carry `.id(line index)` for `scrollTo`, and a unified line
        // and a split row share that id: without a new identity per
        // layout the lazy stack keeps the old layout's rows.
        .id(layout)
        // A patch reads left to right in every language.
        .environment(\.layoutDirection, .leftToRight)
    }

    /// The line at `index` of the file, found in its own hunk, so a caller
    /// may pass a few hunks of a file (the transcript does).
    private func line(_ hunk: Int, _ index: Int) -> DiffLine {
        hunks[hunk].lines[index - hunks[hunk].start]
    }

    private func head(_ h: DiffHunk, index: Int) -> some View {
        HStack(spacing: Space.s2) {
            Group {
                if layout == .split {
                    HStack(spacing: 0) {
                        Text(verbatim: h.oldHeader).frame(maxWidth: .infinity, alignment: .leading)
                        Text(verbatim: h.newHeader).frame(maxWidth: .infinity, alignment: .leading)
                    }
                } else {
                    Text(verbatim: h.header).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("hunk \(h.header)", comment: "Diff for VoiceOver"))
            accessory(h, index)
        }
        .font(.style(.code))
        .foregroundStyle(Palette.dim)
        .lineLimit(1)
        .padding(.horizontal, Space.s3)
        .padding(.vertical, 2)
        .background(Palette.fill1)
        .accessibilityElement(children: .contain)
    }

    /// “17 unchanged lines above” and More Context ⌥⌘X: a quiet 24 pt row
    /// on `window`, its text where the code starts.
    private func gap(_ lines: Int, above: Bool) -> some View {
        let what = above ? String(localized: "\(lines) unchanged lines above", comment: "Diff window: the gap row above the first hunk (More Context)")
            : String(localized: "\(lines) unchanged lines", comment: "Diff window: the gap row between two hunks (More Context)")
        let more = AppCommand.command(.moreContext)
        return HStack(spacing: Space.s2) {
            Image(systemName: "arrow.up.and.down").font(.system(size: 10)).accessibilityHidden(true)
            Text(verbatim: what)
            Spacer(minLength: Space.s2)
            Button { moreContext?() } label: {
                HStack(spacing: Space.s1) {
                    Text(more.title)
                    Text(verbatim: more.shortcut?.display ?? "")
                }
            }
            .buttonStyle(.borderless)
            .help(Text(verbatim: more.tooltip))
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .lineLimit(1)
        .padding(.leading, Layout.patchNumW + Layout.patchSignW)
        .padding(.trailing, Space.s3)
        .frame(height: 24)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.window)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: what))
        .accessibilityAction(named: Text(more.title)) { moreContext?() }
    }

    private func unified(_ l: DiffLine, index: Int) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Text(verbatim: l.number.map(String.init) ?? "").foregroundStyle(Palette.dim).frame(width: Layout.patchNumW, alignment: .trailing)
            Text(verbatim: l.sign).foregroundStyle(PatchText.signColor(l)).frame(width: Layout.patchSignW)
                .overlay(alignment: .trailing) {
                    if let shift, shift > 0 { Rectangle().fill(Palette.lineStrong).frame(width: 0.5).padding(.vertical, -1) }
                }
            code(l)
        }
        .font(.style(.code))
        .padding(.vertical, 1)
        .padding(.trailing, Space.s3)
        .background(PatchText.ground(l))
        .modifier(chrome(index, l))
        .id(index)
    }

    /// A unified line's code: wrapped or on one row; with `shift`, one row
    /// moved sideways and clipped, its height and baseline from a blank
    /// row so the moving text never sizes the row.
    @ViewBuilder private func code(_ l: DiffLine) -> some View {
        let text = PatchText.text(l, path: path, wrap: shift == nil ? wrap : false, marks: marks[l.key] ?? [])
            .foregroundStyle(l.kind == .note ? Palette.dim : Palette.ink)
        if let shift {
            Text(verbatim: " ")
                .frame(maxWidth: .infinity, alignment: .leading)
                .overlay(alignment: .leading) { text.fixedSize().offset(x: -shift) }
                .clipped()
        } else {
            text.frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func split(_ r: SplitRow, hunk: Int) -> some View {
        HStack(spacing: 0) {
            half(r.left, hunk: hunk, old: true)
            Rectangle().fill(Palette.line).frame(width: 0.5)
            half(r.right, hunk: hunk, old: false)
        }
        .id(r.right ?? r.left ?? -1)
    }

    @ViewBuilder private func half(_ i: Int?, hunk: Int, old: Bool) -> some View {
        if let i {
            let l = line(hunk, i)
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text(verbatim: (old ? l.old : l.new).map(String.init) ?? "").foregroundStyle(Palette.dim).frame(width: Layout.patchNumW, alignment: .trailing)
                Text(verbatim: l.sign).foregroundStyle(PatchText.signColor(l)).frame(width: Layout.patchSignW)
                PatchText.text(l, path: path, wrap: wrap, marks: marks[l.key] ?? []).foregroundStyle(Palette.ink)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.style(.code))
            .padding(.vertical, 1)
            .padding(.trailing, Space.s3)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(PatchText.ground(l))
            .modifier(chrome(i, l))
        } else {
            Color.clear.frame(maxWidth: .infinity)
        }
    }
}

extension PatchLines where Chrome == EmptyModifier, Below == EmptyView {
    /// Read-only lines (Files › Changes, a commit's tab, the transcript):
    /// no selection, no comments; the hunk head may carry chips.
    init(hunks: [DiffHunk], path: String, layout: DiffLayout = .unified, wrap: Bool = true, cap: Int? = nil,
         marks: [DiffLine.Key: [Range<Int>]] = [:], @ViewBuilder accessory: @escaping (DiffHunk, Int) -> Accessory) {
        self.init(hunks: hunks, path: path, layout: layout, wrap: wrap, cap: cap, marks: marks,
                  chrome: { _, _ in EmptyModifier() }, below: { _ in EmptyView() }, accessory: accessory)
    }
}

extension PatchLines where Chrome == EmptyModifier, Below == EmptyView, Accessory == EmptyView {
    /// Read-only lines with plain hunk heads.
    init(hunks: [DiffHunk], path: String, layout: DiffLayout = .unified, wrap: Bool = true, cap: Int? = nil,
         marks: [DiffLine.Key: [Range<Int>]] = [:]) {
        self.init(hunks: hunks, path: path, layout: layout, wrap: wrap, cap: cap, marks: marks) { _, _ in EmptyView() }
    }
}

extension View {
    /// A file's patch as a card: `raised`, `radius-card`, a 0.5 pt `line`
    /// edge (the Diff window, the transcript's edits).
    func patchCard() -> some View {
        background(Palette.raised)
            .clipShape(RoundedRectangle(cornerRadius: Radius.card))
            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
    }
}

/// A patch line's parts: its text with the hanging indent, shading and
/// word marks; its sign's color and its ground.
enum PatchText {
    /// One column of code: SF Mono's advance at the `code` size (every
    /// weight and the italic keep it).
    static let advance: CGFloat = {
        let font = NSFont.monospacedSystemFont(ofSize: TypeStyle.code.size, weight: .regular)
        return ("0" as NSString).size(withAttributes: [.font: font]).width
    }()

    /// A line's text; a very long one (minified code) is cut and shown on
    /// at most four rows, so one line cannot stall the list. A wrapped line
    /// hangs under its own code: the leading whitespace is a column of its
    /// own, so the continuation starts where the code starts, not at the
    /// left edge of the code column. Without `wrap` the line stays on one
    /// row at its full width.
    ///
    /// The code is shaded without color, line by line, as the preview is
    /// (`FileHighlight`); a note and a cut line stay plain. `marks` (word
    /// marks, offsets into the line's text) sit on `add-strong` or
    /// `del-strong`; a cut line has none (`WordDiff` skips it as well).
    static func text(_ l: DiffLine, path: String, wrap: Bool = true, marks: [Range<Int>] = []) -> some View {
        let long = l.text.utf8.count > 600
        let s = long ? String(l.text.prefix(2000)) : l.text
        let (indent, code) = DiffLine.hanging(s)
        let ground = markGround(l)
        return HStack(alignment: .firstTextBaseline, spacing: 0) {
            if !indent.isEmpty { Text(verbatim: indent).fixedSize() }
            Group {
                if code.isEmpty {
                    Text(verbatim: " ")
                } else if long || l.kind == .note {
                    Text(verbatim: code)
                } else {
                    Text(shaded(code, path: path, marks: ground == nil ? [] : PatchRows.codeMarks(marks, text: s), ground: ground ?? .clear))
                }
            }
            .lineLimit(wrap ? (long ? 4 : nil) : 1)
            .fixedSize(horizontal: !wrap, vertical: wrap ? !long : true)
        }
    }

    /// One line of code in runs: keywords SF Mono Medium, strings `dim`,
    /// comments `dim` italic; the rest takes the view's color. The ranges
    /// in `marks` (Character offsets into `code`) get `ground` behind them.
    static func shaded(_ code: String, path: String, marks: [Range<Int>] = [], ground: Color = .clear) -> AttributedString {
        var out = shading(code, path: path)
        let count = out.characters.count
        for r in marks where r.lowerBound >= 0 && r.upperBound <= count && !r.isEmpty {
            let a = out.characters.index(out.startIndex, offsetBy: r.lowerBound)
            let b = out.characters.index(a, offsetBy: r.count)
            out[a..<b].backgroundColor = ground
        }
        return out
    }

    private static func shading(_ code: String, path: String) -> AttributedString {
        let spans = FileHighlight.spans(code, path: path, lineLocal: true)
        guard !spans.isEmpty else { return AttributedString(code) }
        let ns = code as NSString
        let mono = TypeStyle.code
        var out = AttributedString()
        var at = 0
        for span in spans where span.range.location >= at && NSMaxRange(span.range) <= ns.length {
            if span.range.location > at { out.append(AttributedString(ns.substring(with: NSRange(location: at, length: span.range.location - at)))) }
            var run = AttributedString(ns.substring(with: span.range))
            switch span.kind {
            case .keyword:
                run.font = .system(size: mono.size, weight: .medium, design: .monospaced)
            case .string:
                run.foregroundColor = Palette.dim
            case .comment:
                run.foregroundColor = Palette.dim
                run.font = mono.font.italic()
            }
            out.append(run)
            at = NSMaxRange(span.range)
        }
        if at < ns.length { out.append(AttributedString(ns.substring(from: at))) }
        return out
    }

    static func signColor(_ l: DiffLine) -> Color {
        switch l.kind {
        case .add: Palette.add
        case .del: Palette.del
        case .context, .note: Palette.dim
        }
    }

    /// A line's ground: `add-bg`, `del-bg`, or none.
    static func ground(_ l: DiffLine) -> Color {
        switch l.kind {
        case .add: Palette.addBg
        case .del: Palette.delBg
        case .context, .note: .clear
        }
    }

    /// The ground of a line's changed words; none on context and notes.
    private static func markGround(_ l: DiffLine) -> Color? {
        switch l.kind {
        case .add: Palette.addStrong
        case .del: Palette.delStrong
        case .context, .note: nil
        }
    }
}
