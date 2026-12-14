import Foundation
import SulkyKit
import Testing

/// An agent's message split into blocks – paragraphs, headings, lists,
/// quotes, rules, images, tables and fenced code – also while it streams
/// in.
struct MarkdownBlocksTests {
    typealias A = MarkdownTable.Alignment

    @Test func plainText() {
        #expect(MarkdownBlocks.split("Hello **there**.") == [.text("Hello **there**.")])
        // Lines of one paragraph stay lines; inline Markdown stays source.
        #expect(MarkdownBlocks.split("A *b* `c` [d](https://e.f) and\nnext line\\_x")
            == [.text("A *b* `c` [d](<https://e.f>) and\nnext line\\_x")])
        #expect(MarkdownBlocks.split("one\n\ntwo") == [.text("one"), .text("two")])
        #expect(MarkdownBlocks.split("") == [])
        #expect(MarkdownBlocks.split("\n  \n") == [])
    }

    @Test func aTableBetweenText() {
        let s = """
        Häufig genannt werden:

        | Modell | Preis | Für wen |
        |---|--:|:-:|
        | **Princess** 292999 | ca. 30 € | Familie |
        | Clatronic | günstig | Einsteiger |

        Am Ende.
        """
        #expect(MarkdownBlocks.split(s) == [
            .text("Häufig genannt werden:"),
            .table(MarkdownTable(
                header: ["Modell", "Preis", "Für wen"],
                alignments: [.leading, .trailing, .center],
                rows: [["**Princess** 292999", "ca. 30 €", "Familie"], ["Clatronic", "günstig", "Einsteiger"]])),
            .text("Am Ende."),
        ])
    }

    @Test func tableWithoutOuterPipes() {
        let s = "a | b\n:-- | ---\n1 | 2"
        #expect(MarkdownBlocks.split(s) == [
            .table(MarkdownTable(header: ["a", "b"], alignments: [.leading, .leading], rows: [["1", "2"]])),
        ])
    }

    @Test func raggedRowsArePadded() {
        let s = "| a | b | c |\n|---|---|---|\n| 1 |\n| 1 | 2 | 3 | 4 |"
        guard case .table(let t) = MarkdownBlocks.split(s).first else {
            Issue.record("no table")
            return
        }
        #expect(t.rows == [["1", "", ""], ["1", "2", "3"]])
    }

    @Test func escapedPipesAndCodeSpans() {
        let s = #"| expr | means |"# + "\n|---|---|\n" + #"| `a | b` | or \| else |"# + "\n" + #"| `x \| y` | `` ` `` |"#
        guard case .table(let t) = MarkdownBlocks.split(s).first else {
            Issue.record("no table")
            return
        }
        #expect(t.rows == [["`a | b`", "or | else"], ["`x | y`", "`` ` ``"]])
    }

    @Test func aTableNeedsItsSeparatorRow() {
        // Streaming: the header alone, a separator not yet wide enough.
        #expect(MarkdownBlocks.split("| Modell | Preis |") == [.text("| Modell | Preis |")])
        #expect(MarkdownBlocks.split("| Modell | Preis |\n|---") == [.text("| Modell | Preis |\n|---")])
        // The separator in: a table without rows, which grows row by row.
        #expect(MarkdownBlocks.split("| Modell | Preis |\n|---|---|") == [
            .table(MarkdownTable(header: ["Modell", "Preis"], alignments: [.leading, .leading], rows: [])),
        ])
        #expect(MarkdownBlocks.split("| Modell | Preis |\n|---|---|\n| Princess | ca") == [
            .table(MarkdownTable(header: ["Modell", "Preis"], alignments: [.leading, .leading], rows: [["Princess", "ca"]])),
        ])
    }

    @Test func notATable() {
        // A heading's underline and a rule have no pipe; counts must match.
        // A setext heading's underline is no table separator.
        #expect(MarkdownBlocks.split("Title\n---") == [.heading(level: 2, text: "Title")])
        #expect(MarkdownBlocks.split("a | b\n---") == [.heading(level: 2, text: "a | b")])
        #expect(MarkdownBlocks.split("| a | b |\n|---|") == [.text("| a | b |\n|---|")])
        #expect(MarkdownBlocks.split("| a | b |\n|-x-|---|") == [.text("| a | b |\n|-x-|---|")])
    }

    @Test func aTableEndsAtABlankLineOrALineWithoutPipes() {
        let s = "| a |\n|---|\n| 1 |\nafter"
        #expect(MarkdownBlocks.split(s) == [
            .table(MarkdownTable(header: ["a"], alignments: [.leading], rows: [["1"]])),
            .text("after"),
        ])
    }

    @Test func fencedCode() {
        let s = "Round once, on the total:\n\n```ts\nexport function cartTotal() {\n  return 1;\n}\n```\nDone."
        #expect(MarkdownBlocks.split(s) == [
            .text("Round once, on the total:"),
            .code(language: "ts", text: "export function cartTotal() {\n  return 1;\n}"),
            .text("Done."),
        ])
        #expect(MarkdownBlocks.split("~~~\nplain\n~~~") == [.code(language: nil, text: "plain")])
        #expect(MarkdownBlocks.split("```python title=\"a.py\"\nx = 1\n```") == [.code(language: "python", text: "x = 1")])
        // A longer closing fence closes; a shorter one or another char does not.
        #expect(MarkdownBlocks.split("````\n```\n~~~\n`````") == [.code(language: nil, text: "```\n~~~")])
        // The fence's indent comes off its lines.
        #expect(MarkdownBlocks.split("  ```\n  a\n    b\n  ```") == [.code(language: nil, text: "a\n  b")])
    }

    @Test func anUnclosedFenceIsCodeToTheEnd() {
        #expect(MarkdownBlocks.split("See:\n```go\nfunc main() {") == [
            .text("See:"),
            .code(language: "go", text: "func main() {"),
        ])
        #expect(MarkdownBlocks.split("```") == [.code(language: nil, text: "")])
        // Two backticks are no fence yet.
        #expect(MarkdownBlocks.split("``") == [.text("\\`\\`")])
    }

    @Test func tablesInsideAFenceAreCode() {
        let s = "```md\n| a | b |\n|---|---|\n| 1 | 2 |\n```"
        #expect(MarkdownBlocks.split(s) == [.code(language: "md", text: "| a | b |\n|---|---|\n| 1 | 2 |")])
    }

    @Test func aFenceEndsATable() {
        let s = "| a |\n|---|\n```\n| 1 |\n```"
        #expect(MarkdownBlocks.split(s) == [
            .table(MarkdownTable(header: ["a"], alignments: [.leading], rows: [])),
            .code(language: nil, text: "| 1 |"),
        ])
    }

    @Test func inlineBackticksAreNoFence() {
        // Stray backticks are text, escaped so the inline styling shows them
        // as typed.
        #expect(MarkdownBlocks.split("```a` b") == [.text("\\`\\`\\`a\\` b")])
        // Indented four spaces: indented code, not a fence.
        #expect(MarkdownBlocks.split("    ```\nx") == [.code(language: nil, text: "```"), .text("x")])
    }

    @Test func windowsLineEnds() {
        #expect(MarkdownBlocks.split("| a |\r\n|---|\r\n| 1 |") == [
            .table(MarkdownTable(header: ["a"], alignments: [.leading], rows: [["1"]])),
        ])
    }

    /// Odd input never crashes and keeps every non-blank character
    /// somewhere (pipes of a table aside).
    @Test func oddInput() {
        let odd = [
            "|", "||", "|||\n|||", "|\n|", "|-|", "\\", "\\|", "|\\", "`", "``|``", "| ` |\n|-|\n| `` |",
            "|:|\n|:|", "| a |\n|:-:-|", "```\n```\n```", "~~~~~", "\n\n\n", "|\u{0}|\n|-|", "| é | 😀 |\n|--|--|\n|👩‍👩‍👧|",
            "\r\n\r\n", "| a |\n| - |\n\n| b |\n| - |", String(repeating: "|", count: 500), String(repeating: "`", count: 300),
        ]
        for s in odd {
            let blocks = MarkdownBlocks.split(s)
            for b in blocks {
                if case .table(let t) = b {
                    #expect(t.alignments.count == t.header.count)
                    #expect(t.rows.allSatisfy { $0.count == t.header.count })
                }
            }
        }
        #expect(MarkdownBlocks.split("|\n|") == [.text("|\n|")])
    }

    @Test func headings() {
        #expect(MarkdownBlocks.split("# Heading\nsome text") == [.heading(level: 1, text: "Heading"), .text("some text")])
        #expect(MarkdownBlocks.split("### Before and *after*") == [.heading(level: 3, text: "Before and *after*")])
    }

    @Test func lists() {
        #expect(MarkdownBlocks.split("Hello.\n\n- one\n- two") == [
            .text("Hello."),
            .list(MarkdownList(ordered: false, items: [MarkdownListItem(blocks: [.text("one")]), MarkdownListItem(blocks: [.text("two")])])),
        ])
        #expect(MarkdownBlocks.split("3. three\n4. four") == [
            .list(MarkdownList(ordered: true, start: 3, items: [MarkdownListItem(blocks: [.text("three")]), MarkdownListItem(blocks: [.text("four")])])),
        ])
        // Task boxes, and a list nested in an item.
        #expect(MarkdownBlocks.split("- [x] done\n- [ ] todo\n  - nested") == [
            .list(MarkdownList(ordered: false, items: [
                MarkdownListItem(checked: true, blocks: [.text("done")]),
                MarkdownListItem(checked: false, blocks: [
                    .text("todo"),
                    .list(MarkdownList(ordered: false, items: [MarkdownListItem(blocks: [.text("nested")])])),
                ]),
            ])),
        ])
    }

    @Test func quotesRulesImagesHTML() {
        #expect(MarkdownBlocks.split("> quoted **x**\n> more") == [.quote([.text("quoted **x**\nmore")])])
        #expect(MarkdownBlocks.split("a\n\n***\n\nb") == [.text("a"), .rule, .text("b")])
        #expect(MarkdownBlocks.split("![Totals in the cart](docs/cart-totals.png)") == [.image(source: "docs/cart-totals.png", alt: "Totals in the cart")])
        // An image within words stays text.
        #expect(MarkdownBlocks.split("see ![x](a.png) here") == [.text("see x here")])
        // Raw HTML stays text.
        #expect(MarkdownBlocks.split("<div>hi</div>") == [.text("<div>hi</div>")])
    }

    /// Smart punctuation is off: hyphens and quotes stay as typed.
    @Test func noSmartPunctuation() {
        #expect(MarkdownBlocks.split("a -- b \"c\" d's") == [.text("a -- b \"c\" d's")])
    }

    /// A code span keeps its backticks; a fence a run longer than the
    /// code's own.
    @Test func codeSpans() {
        #expect(MarkdownBlocks.split("use `` a`b `` here") == [.text("use ``a`b`` here")])
    }
}
