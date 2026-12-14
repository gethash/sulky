import Foundation
import Markdown

/// A GitHub-style table of an agent's message: the header's cells, each
/// column's alignment from the separator row, the body rows padded to the
/// header's width. Cells are inline Markdown, `\|` already a plain pipe.
public struct MarkdownTable: Equatable, Sendable {
    public enum Alignment: Equatable, Sendable {
        case leading, center, trailing
    }

    public var header: [String]
    public var alignments: [Alignment]
    public var rows: [[String]]

    public init(header: [String], alignments: [Alignment], rows: [[String]]) {
        self.header = header
        self.alignments = alignments
        self.rows = rows
    }
}

/// A list of an agent's message: bullets or numbers from `start`, items
/// with their own blocks (nested lists among them).
public struct MarkdownList: Equatable, Sendable {
    public var ordered: Bool
    public var start: Int
    public var items: [MarkdownListItem]

    public init(ordered: Bool, start: Int = 1, items: [MarkdownListItem]) {
        self.ordered = ordered
        self.start = start
        self.items = items
    }
}

/// One item of a list. `checked` is nil for a plain item, else the task
/// box's state (`- [x]`, `- [ ]`).
public struct MarkdownListItem: Equatable, Sendable {
    public var checked: Bool?
    public var blocks: [MarkdownBlock]

    public init(checked: Bool? = nil, blocks: [MarkdownBlock]) {
        self.checked = checked
        self.blocks = blocks
    }
}

/// One block of an agent's message. Text, headings and cells are inline
/// Markdown, left for the app to style; everything else is structure.
public enum MarkdownBlock: Equatable, Sendable {
    /// A paragraph (also raw HTML, which stays text).
    case text(String)
    case heading(level: Int, text: String)
    case list(MarkdownList)
    case quote([MarkdownBlock])
    case rule
    /// A paragraph that is only an image: its source as written (a path or
    /// a URL) and its alt text.
    case image(source: String, alt: String)
    case table(MarkdownTable)
    /// `language` is the first word of the fence's info string, nil when
    /// it has none.
    case code(language: String?, text: String)
}

/// Splits a message into blocks. Built for a message that streams in: a
/// table counts only once its separator row has arrived (before that its
/// lines stay text), a fence not yet closed is code up to the end. Tables
/// and fences inside a fence are code. Never fails: odd input is text.
public enum MarkdownBlocks {
    public static func split(_ s: String) -> [MarkdownBlock] {
        let lines = s.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline)
        var blocks: [MarkdownBlock] = []
        var text: [Substring] = []

        func flushText() {
            if let t = trimmed(text) { blocks += structure(t) }
            text = []
        }

        var i = 0
        while i < lines.count {
            let line = lines[i]
            if let fence = Fence(line) {
                flushText()
                var body: [Substring] = []
                i += 1
                while i < lines.count {
                    if fence.closes(lines[i]) {
                        i += 1
                        break
                    }
                    body.append(dedent(lines[i], fence.indent))
                    i += 1
                }
                blocks.append(.code(language: fence.language, text: trimmed(body) ?? ""))
                continue
            }
            if i + 1 < lines.count, let header = Row(line), !header.cells.isEmpty,
               let alignments = separator(lines[i + 1]), alignments.count == header.cells.count {
                flushText()
                let width = header.cells.count
                var rows: [[String]] = []
                i += 2
                while i < lines.count, !isBlank(lines[i]), Fence(lines[i]) == nil, let row = Row(lines[i]) {
                    rows.append(padded(row.cells, to: width))
                    i += 1
                }
                blocks.append(.table(MarkdownTable(header: header.cells, alignments: alignments, rows: rows)))
                continue
            }
            text.append(line)
            i += 1
        }
        flushText()
        return blocks
    }

    /// The blocks of text without tables and fences: headings, lists,
    /// quotes, rules, images, paragraphs (cmark-gfm via swift-markdown).
    /// Inline content stays Markdown source.
    static func structure(_ text: String) -> [MarkdownBlock] {
        // Smart punctuation off: “---” stays three hyphens, quotes stay
        // as the agent typed them.
        blocks(Document(parsing: text, options: [.disableSmartOpts]).children)
    }

    private static func blocks(_ children: MarkupChildren) -> [MarkdownBlock] {
        children.compactMap(block)
    }

    private static func block(_ m: Markup) -> MarkdownBlock? {
        switch m {
        case let p as Paragraph:
            let parts = Array(p.inlineChildren).filter { !(($0 as? Markdown.Text)?.string.allSatisfy(\.isWhitespace) ?? false) }
            if parts.count == 1, let image = parts[0] as? Markdown.Image, let source = image.source, !source.isEmpty {
                return .image(source: source, alt: image.plainText)
            }
            return inline(p).map(MarkdownBlock.text)
        case let h as Heading:
            return .heading(level: h.level, text: inline(h) ?? "")
        case let l as UnorderedList:
            return .list(MarkdownList(ordered: false, items: l.listItems.map(item)))
        case let l as OrderedList:
            return .list(MarkdownList(ordered: true, start: Int(l.startIndex), items: l.listItems.map(item)))
        case let q as BlockQuote:
            return .quote(blocks(q.children))
        case is ThematicBreak:
            return .rule
        case let c as CodeBlock:
            var code = c.code
            if code.hasSuffix("\n") { code.removeLast() }
            return .code(language: c.language.flatMap { $0.split(whereSeparator: \.isWhitespace).first.map(String.init) }, text: code)
        case let h as HTMLBlock:
            let raw = h.rawHTML.trimmingCharacters(in: .whitespacesAndNewlines)
            return raw.isEmpty ? nil : .text(raw)
        default:
            let raw = m.format().trimmingCharacters(in: .whitespacesAndNewlines)
            return raw.isEmpty ? nil : .text(raw)
        }
    }

    private static func item(_ i: ListItem) -> MarkdownListItem {
        let checked: Bool? = switch i.checkbox {
        case .checked: true
        case .unchecked: false
        case nil: nil
        }
        return MarkdownListItem(checked: checked, blocks: blocks(i.children))
    }

    /// A container's inline children as Markdown source again, for the
    /// app's inline styling; nil when nothing is left. Written from the
    /// nodes rather than `format()`, which drops soft breaks and prefixes
    /// a quote's lines with its marker.
    private static func inline(_ m: Markup) -> String? {
        let s = m.children.map(inlineSource).joined().trimmingCharacters(in: .whitespacesAndNewlines)
        return s.isEmpty ? nil : s
    }

    static func inlineSource(_ m: Markup) -> String {
        let inner = { m.children.map(inlineSource).joined() }
        switch m {
        case let t as Markdown.Text: return escaped(t.string)
        case is SoftBreak, is LineBreak: return "\n"
        case let c as InlineCode:
            // A fence one backtick longer than any run inside, padded when
            // the code starts or ends with one.
            let longest = c.code.split(whereSeparator: { $0 != "`" }).map(\.count).max() ?? 0
            let fence = String(repeating: "`", count: longest + 1)
            let pad = c.code.hasPrefix("`") || c.code.hasSuffix("`") ? " " : ""
            return fence + pad + c.code + pad + fence
        case is Emphasis: return "*" + inner() + "*"
        case is Strong: return "**" + inner() + "**"
        case is Strikethrough: return "~~" + inner() + "~~"
        case let l as Markdown.Link:
            guard let d = l.destination, !d.isEmpty else { return inner() }
            return "[" + inner() + "](<" + d + ">)"
        case let i as Markdown.Image:
            return escaped(i.plainText)
        case let h as InlineHTML: return escaped(h.rawHTML)
        default: return escaped(m.format())
        }
    }

    /// Text with the characters inline Markdown would read escaped.
    private static func escaped(_ s: String) -> String {
        var out = ""
        for c in s {
            if "\\`*_[]<>~!".contains(c) { out.append("\\") }
            out.append(c)
        }
        return out
    }

    /// The lines joined, without blank lines at either end; nil when
    /// nothing is left.
    private static func trimmed(_ lines: [Substring]) -> String? {
        guard let first = lines.firstIndex(where: { !isBlank($0) }),
              let last = lines.lastIndex(where: { !isBlank($0) }) else { return nil }
        return lines[first...last].joined(separator: "\n")
    }

    private static func isBlank(_ line: Substring) -> Bool {
        line.allSatisfy(\.isWhitespace)
    }

    /// Up to `n` leading spaces off, as the fence's own indent (CommonMark).
    private static func dedent(_ line: Substring, _ n: Int) -> Substring {
        var l = line
        var k = 0
        while k < n, l.first == " " {
            l = l.dropFirst()
            k += 1
        }
        return l
    }

    private static func padded(_ cells: [String], to width: Int) -> [String] {
        cells.count >= width ? Array(cells.prefix(width)) : cells + Array(repeating: "", count: width - cells.count)
    }

    /// The alignments of a separator row (`|:--|:-:|--:|`), nil when the
    /// line is not one. It needs a pipe, so `---` stays a rule or a
    /// heading's underline.
    private static func separator(_ line: Substring) -> [MarkdownTable.Alignment]? {
        guard let row = Row(line), !row.cells.isEmpty else { return nil }
        var out: [MarkdownTable.Alignment] = []
        for cell in row.cells {
            var c = Substring(cell)
            let left = c.first == ":"
            if left { c = c.dropFirst() }
            let right = c.last == ":"
            if right { c = c.dropLast() }
            guard !c.isEmpty, c.allSatisfy({ $0 == "-" }) else { return nil }
            out.append(left && right ? .center : right ? .trailing : .leading)
        }
        return out
    }

    /// A table row: its cells, split on pipes that are neither escaped
    /// (`\|`, which becomes a plain pipe) nor inside a code span; one pipe
    /// at either end is the row's edge. Nil without any such pipe.
    private struct Row {
        var cells: [String]

        init?(_ raw: Substring) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            var cells: [String] = []
            var cell = ""
            var pipes = 0
            var endsWithPipe = false
            var i = line.startIndex
            while i < line.endIndex {
                let c = line[i]
                endsWithPipe = false
                if c == "\\" {
                    let next = line.index(after: i)
                    if next < line.endIndex {
                        if line[next] == "|" {
                            cell.append("|")
                        } else {
                            cell.append(c)
                            cell.append(line[next])
                        }
                        i = line.index(after: next)
                    } else {
                        cell.append(c)
                        i = next
                    }
                    continue
                }
                if c == "`" {
                    let run = Self.run(of: "`", in: line, from: i)
                    if let close = Self.closing(run.count, in: line, from: run.end) {
                        cell += line[i..<close].replacingOccurrences(of: "\\|", with: "|")
                        i = close
                    } else {
                        cell += line[i..<run.end]
                        i = run.end
                    }
                    continue
                }
                if c == "|" {
                    cells.append(cell)
                    cell = ""
                    pipes += 1
                    endsWithPipe = true
                } else {
                    cell.append(c)
                }
                i = line.index(after: i)
            }
            cells.append(cell)
            guard pipes > 0 else { return nil }
            if line.first == "|" { cells.removeFirst() }
            if endsWithPipe, !cells.isEmpty { cells.removeLast() }
            self.cells = cells.map { $0.trimmingCharacters(in: .whitespaces) }
        }

        private static func run(of c: Character, in s: String, from i: String.Index) -> (count: Int, end: String.Index) {
            var j = i
            var n = 0
            while j < s.endIndex, s[j] == c {
                n += 1
                j = s.index(after: j)
            }
            return (n, j)
        }

        /// The end of the backtick run of exactly `n` that closes a code
        /// span opened by one of `n`; nil when none does.
        private static func closing(_ n: Int, in s: String, from i: String.Index) -> String.Index? {
            var j = i
            while j < s.endIndex {
                if s[j] == "`" {
                    let r = run(of: "`", in: s, from: j)
                    if r.count == n { return r.end }
                    j = r.end
                } else {
                    j = s.index(after: j)
                }
            }
            return nil
        }
    }

    /// An opening code fence: ``` or ~~~ (three or more), indented by at
    /// most three spaces, with an optional info string.
    private struct Fence: Equatable {
        let char: Character
        let count: Int
        let indent: Int
        let language: String?

        init?(_ line: Substring) {
            let indent = line.prefix(while: { $0 == " " }).count
            guard indent <= 3 else { return nil }
            let rest = line.dropFirst(indent)
            guard let c = rest.first, c == "`" || c == "~" else { return nil }
            let count = rest.prefix(while: { $0 == c }).count
            guard count >= 3 else { return nil }
            let info = rest.dropFirst(count).trimmingCharacters(in: .whitespaces)
            // A backtick fence's info has no backtick (CommonMark): ```a`
            // is inline code, not a fence.
            if c == "`", info.contains("`") { return nil }
            self.char = c
            self.count = count
            self.indent = indent
            self.language = info.split(whereSeparator: \.isWhitespace).first.map(String.init)
        }

        func closes(_ line: Substring) -> Bool {
            let indent = line.prefix(while: { $0 == " " }).count
            guard indent <= 3 else { return false }
            let rest = line.dropFirst(indent)
            let n = rest.prefix(while: { $0 == char }).count
            return n >= count && rest.dropFirst(n).allSatisfy(\.isWhitespace)
        }
    }
}
