import SulkyKit
import SwiftUI
@testable import Sulky

/// Gallery scenes for tables, fenced code, source chips and tool activity
/// in the transcript.
extension Fixtures {
    static let fountainAnswer = """
    Einen klaren Testsieger gibt es nicht. Stiftung Warentest hat Schokobrunnen bisher nicht getestet. Häufig genannt werden:

    | Modell | Ungefährer Preis | Für wen | Schwäche |
    | --- | ---: | --- | --- |
    | Princess 292999 | ca. 30 € | Familie, gelegentlich | eher klein |
    | Clatronic SKB 3248 | günstig | Einsteiger | eher klein |
    | Rosenstein & Söhne | ca. 68 € | Partys, größere Runden | Motor laut |
    | Tristar CF-1603 | mittel | Allround | heizt langsam auf, laut |
    | Mophorn (Edelstahl) | höher | Feiern, viele Gäste | groß und teuer |
    """

    static let roundingAnswer = """
    Rounding per line and per order differ by a cent where the tax has a third digit:

    | Currency | Smallest unit | Order | Rate | Per line | Per order | Difference | Rounded at | Where it shows |
    | --- | ---: | --- | ---: | ---: | ---: | ---: | --- | --- |
    | EUR | 0.01 | 3 × 4.99 | 19 % | 17.82 | 17.81 | 0.01 | each line | the invoice total |
    | CHF | 0.05 | 3 × 4.95 | 8.1 % | 16.05 | 16.05 | 0.00 | the order | nowhere |
    | JPY | 1 | 3 × 333 | 10 % | 1,098 | 1,099 | 1 | each line | the receipt |
    """

    static let codeAnswer = """
    Round once per order instead of per line:

    ```ts
    export function orderTax(lines: Line[], rate: number): number {
      const net = lines.reduce((sum, l) => sum + l.price * l.qty, 0)
      return Math.round(net * rate * 100) / 100 // one rounding for the whole order, not one per line
    }
    ```
    """

    /// A table while it streams: the separator row has not arrived.
    static let streamingTable = """
    Häufig genannt werden:

    | Modell | Ungefährer Preis | Für wen | Schwäche |
    """

    static let f1Answer = """
    Kimi Antonelli ist Formel-1-Weltmeister 2026. Mit 20 Jahren und 68 Tagen ist er der jüngste Weltmeister der Geschichte und löst Sebastian Vettel als Rekordhalter ab.

    Sources:
    - [Formel-1-Weltmeisterschaft 2026](https://de.wikipedia.org/wiki/Formel-1-Weltmeisterschaft_2026)
    - [Kimi Antonelli ist Formel-1-Weltmeister 2026](https://de.motorsport.com/f1/news/kimi-antonelli-ist-formel-1-weltmeister-2026/3456307/)
    - [Antonelli krönt sich zum Formel-1-Weltmeister](https://www.sportschau.de/motorsport/formel1/antonelli-kroent-sich-zum-formel-1-weltmeister-100.html)
    - [Thronwechsel in der Formel 1](https://www.motorsport-magazin.com/formel1/news-300892-thronwechsel-in-der-formel-1/)
    """

    static let manySources = f1Answer + """

    - [Formel 1: Ergebnisse und Wertung](https://www.kicker.de/formel-1/wm-stand)
    - [F1 standings 2026](https://www.formula1.com/en/results/2026/drivers)
    - [Antonelli: the youngest champion](https://www.bbc.co.uk/sport/formula1/articles/antonelli)
    """

    /// Board 301's message: every block Markdown has.
    static let everyBlock = """
    # Rounding tax per order

    ## What changed

    **Rounding** now happens once in `orderTotal()`, not per line item – as the [VAT rounding rules](https://example.com/vat) ask for. Line items stay *exact*.

    - `src/cart/tax.ts` – rounding moved
      - `lineTax()` returns exact values
      - `orderTotal()` rounds once
    - `src/cart/tax.test.ts` – three new tests

    1. Run the tests
    2. Check the cart page
    3. Merge

    - [x] tests pass
    - [ ] update the changelog

    > Rounding per order can change a total by one cent compared to the old invoices.

    ---

    ### Before and after

    | Cart | Before | After |
    |---|--:|--:|
    | 3 × 4.11 | 12.33 | 12.34 |
    | 2 × 4.05 | 8.10 | 8.10 |

    ```ts
    export function orderTotal(lines: Line[]): number {
      const exact = lines.reduce((sum, l) => sum + lineTax(l), 0);
      return Math.round(exact * 100) / 100;
    }
    ```

    ![Totals in the cart](docs/cart-totals.png)
    """

    /// Board 301's remote panel: an image and two file links an agent on
    /// devbox names, one outside the workspace, one inside.
    static let remotePaths = """
    The cart page after the change – the screenshot is on devbox:

    ![](/tmp/cart-after.png)

    Details are in [/home/berk/notes/rounding.md](/home/berk/notes/rounding.md) and in [src/cart/tax.ts](/home/berk/w/shop/src/cart/tax.ts).
    """

    static func message(_ seq: Int, _ text: String) -> Entry {
        Entry(seq: seq, ts: ago(30), kind: "message", text: text)
    }
}

extension Scenes {
    static let chatViewScenes: [GalleryScene] = [
        GalleryScene(id: "MessageBlocks", source: .component, title: "The agent's words as blocks: a table, a wide table that scrolls sideways, fenced code, a table while it streams", width: 760) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("A table: the header in dim, a rule under it, hairlines between rows, alignment from the separator row")
                TranscriptBlockView(block: .message(Fixtures.message(1, Fixtures.fountainAnswer), trail: .none))
                Caption("Wider than 660 pt: cells wrap at 240 pt, then the table scrolls sideways with a fade at the cut")
                TranscriptBlockView(block: .message(Fixtures.message(2, Fixtures.roundingAnswer), trail: .none))
                Caption("Fenced code on fill-1 with its language and Copy; long lines scroll, never wrap")
                TranscriptBlockView(block: .message(Fixtures.message(3, Fixtures.codeAnswer), trail: .none))
                Caption("While it streams: text until the separator row arrives")
                TranscriptBlockView(block: .message(Fixtures.message(4, Fixtures.streamingTable), trail: .none))
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "301-markdown", source: .board, title: "Markdown in the transcript: every block of one agent message", width: 760) {
            AnyView(TranscriptBlockView(block: .message(Fixtures.message(5, Fixtures.everyBlock), trail: .none))
                .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "301-markdown-remote", source: .board, title: "Markdown in the transcript with a daemon on another machine: an image is a chip, a path outside the workspace is inert", width: 760) {
            AnyView(TranscriptBlockView(block: .message(Fixtures.message(6, Fixtures.remotePaths), trail: .none))
                .environment(\.daemonFiles, DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop"]))
                .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "SourceChips", source: .component, title: "Sources an answer ends in: chips with the site's icon (letter tiles in the gallery, which fetches nothing) and the domain, wrapping", width: 760) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Four sources: a 24 pt capsule on fill-1 each, the domain in ink without “www.”")
                TranscriptBlockView(block: .message(Fixtures.message(1, Fixtures.f1Answer), trail: .none))
                Caption("Seven: every one shows, the chips wrap 6 pt apart")
                TranscriptBlockView(block: .message(Fixtures.message(2, Fixtures.manySources), trail: .none))
                Caption("Hovered: fill-2 (the title and the whole URL as tooltip); a long domain stops at 240 pt, cut in the middle")
                ChipFlow(spacing: SourceChip.gap, itemWidth: SourceChip.maxWidth) {
                    SourceChip(source: SourceLink(title: "Formel-1-Weltmeisterschaft 2026", url: URL(string: "https://de.wikipedia.org/wiki/x")!), hovered: true)
                    SourceChip(source: SourceLink(title: "Results", url: URL(string: "https://results-and-standings.motorsport-statistics.example.com/2026")!))
                }
                .padding(.leading, StepTrail.indent)
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "ToolGlyph", source: .component, title: "Tool icons: running in ink (frames of their motion), done at rest in dim", width: 760) {
            let kinds = ToolMotion.Kind.allCases
            let frames: [Double] = [0, 0.3, 0.6, 0.9, 1.2]
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Frames at 0, 0.3, 0.6, 0.9 and 1.2 s, drawn at 28 pt; then at rest in dim")
                Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 10) {
                    ForEach(kinds, id: \.self) { kind in
                        GridRow {
                            Text(verbatim: kind.rawValue).font(.style(.meta)).foregroundStyle(Palette.dim)
                            ForEach(frames, id: \.self) { t in
                                Canvas { g, size in ToolGlyph.draw(kind, at: t, in: &g, size: size, color: Palette.ink) }
                                    .frame(width: 28, height: 28)
                            }
                            ToolGlyph(kind: kind, size: 28)
                        }
                    }
                }
                Caption("In the transcript at 13 pt: running, then done")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.blocks(Fixtures.glyphCalls)) { TranscriptBlockView(block: $0) }
                }
            }
            .font(.style(.body)).padding(16))
        },
    ]
}

extension Fixtures {
    /// One call of each drawn kind running, then the same done.
    static let glyphCalls: [Entry] = {
        let calls: [(String, String)] = [("fetch", "Fetch https://vergleich.org/schokobrunnen"), ("read", "Read src/cart/tax.ts"),
                                         ("search", "Grep lineTax src/"), ("edit", "Edit src/cart/tax.ts"),
                                         ("execute", "npm test"), ("other", "mcp: linear.create_issue")]
        var out: [Entry] = []
        for (i, (kind, text)) in calls.enumerated() {
            out.append(Entry(seq: 100 + i, ts: ago(60), kind: "tool_call", text: text, toolCallId: "g\(i)", toolKind: kind, toolStatus: "in_progress"))
        }
        for (i, (kind, text)) in calls.enumerated() {
            out.append(Entry(seq: 200 + i, ts: ago(50), kind: "tool_call", text: text, toolCallId: "h\(i)", toolKind: kind, toolStatus: "completed"))
        }
        return out
    }()
}

/// Board 316: the outline of a long run of round-tax-per-order.
extension Fixtures {
    static func outlineTurn(_ n: Int, _ prompt: String, _ seconds: Int, files: Int = 0, failed: Bool = false, waiting: Bool = false, running: Bool = false,
                            from: String? = nil, headings: [(Int, String)] = [], more: Int = 0) -> OutlineTurn {
        let start = ago(4000 - n * 300)
        let seq = n * 10
        return OutlineTurn(number: n, promptSeq: seq, endSeq: running || waiting ? 0 : seq + 3, startedAt: start, endedAt: running || waiting ? 0 : start + seconds * 1000,
                           prompt: prompt, from: from.map { EntryFrom(session: "p1", workspace: "shop/checkout-plan", title: $0) },
                           failed: failed, waiting: waiting, files: files,
                           headings: headings.enumerated().map { OutlineHeading(seq: seq + 1, level: $1.0, text: $1.1, index: $0) }, moreHeadings: more)
    }

    /// Twelve turns: turn 4 is in view, 5 came from a planner, 7 failed, 11 waits, 12 runs.
    static let outlineTurns: [OutlineTurn] = [
        outlineTurn(1, "Where is the cart total computed?", 31, headings: []),
        outlineTurn(2, "Read the cart code and explain how totals are built", 65, headings: [(1, "How totals are built"), (1, "Where tax comes in")]),
        outlineTurn(3, "Round the shipping the same way", 52),
        outlineTurn(4, "Tax should be rounded per order, not per line item", 100, files: 2, headings: [(1, "The rounding"), (2, "Where it happens"), (2, "Tests")]),
        outlineTurn(5, "Write tests for orderTotal() that pin per-order rounding", 130, files: 3, from: "Plan the checkout rework"),
        outlineTurn(6, "Fix the test fixture for the new totals", 38, files: 1),
        outlineTurn(7, "Run the tests again, only cart", 72, failed: true, headings: [(1, "Failing tests")]),
        outlineTurn(8, "Why does the cart total differ from the invoice?", 110, headings: [(1, "Cause"), (2, "What the invoice does"), (2, "What the cart does"), (1, "Options"),
                                                                                           (2, "A: round in the cart"), (2, "B: round in the invoice"), (1, "Recommendation"), (2, "Why A")], more: 2),
        outlineTurn(9, "Apply option A", 44, files: 2),
        outlineTurn(10, "Ship it: commit and open the pull request", 40, files: 1),
        outlineTurn(11, "Check the failing CI job", 125, waiting: true),
        outlineTurn(12, "Update the changelog", 40, running: true),
    ]

    static let outlineEntries: [Entry] = [
        Entry(seq: 40, ts: ago(2400), kind: "prompt", text: "Tax should be rounded per order, not per line item"),
        Entry(seq: 41, ts: ago(2380), kind: "message", text: """
        # The rounding

        `lineTax()` rounds every item, so a cart of three items can differ from its invoice by a cent.

        - `orderTotal()` in `src/cart/tax.ts` now rounds once
        - line items stay exact

        ## Where it happens

        One place: the sum of the exact line taxes.

        ## Tests

        I added the three-item case from the invoice bug and ran the cart tests: all pass.
        """),
        Entry(seq: 43, ts: ago(2300), kind: "turn_end", text: "end_turn"),
        Entry(seq: 50, ts: ago(2100), kind: "prompt", text: "Write tests for orderTotal() that pin per-order rounding: carts with 1, 3 and 40 items.",
              from: EntryFrom(session: "p1", workspace: "shop/checkout-plan", title: "Plan the checkout rework")),
        Entry(seq: 51, ts: ago(2090), kind: "message", text: "Writing the tests next to the existing ones."),
    ]
}

extension Scenes {
    /// A transcript at the board's window crop, with the outline staged.
    @MainActor private static func outlineApp(turns: [OutlineTurn], stage: OutlineStage?, entries: [Entry] = Fixtures.outlineEntries) -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let s = Fixtures.session("s1", state: SessionState.awaitingInput, since: Fixtures.ago(60), harness: "claude", model: "Opus 5.5")
        let row = Fixtures.row(Fixtures.shop, "checkout-v2", s, repos: [Fixtures.webRepo])
        m.session.stage(row: row, entries: entries, outline: turns)
        m.session.stagedOutline = stage
        return m
    }

    @MainActor private static func outlineWindow(_ m: AppModel, width: CGFloat = 560, height: CGFloat = 330) -> some View {
        TranscriptView()
            .environment(m)
            .frame(width: width, height: height)
            .background(Palette.window)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Palette.line, lineWidth: 0.5))
    }

    static let outlineScenes: [GalleryScene] = [
        GalleryScene(id: "316-outline-rail", source: .board, title: "The outline at rest: a rail of ticks, turn 4 long and ink, a failed dot, a waiting one, the running turn a ring", width: 620) {
            AnyView(VStack(alignment: .leading) {
                Caption("At rest: the turn in view is the long tick")
                outlineWindow(outlineApp(turns: Fixtures.outlineTurns, stage: OutlineStage(open: .none, current: 3)))
            }.padding(20))
        },
        GalleryScene(id: "316-outline-hover", source: .board, title: "The pointer rests on the rail: the panel grows out of it, the ticks stay put, a band and a long ink tick on turn 4, the fill under the pointer", width: 620, height: 440) {
            AnyView(VStack(alignment: .leading) {
                Caption("Hover: turns with number, time and facts, their headings, a planner's prompt, “+2 more”")
                outlineWindow(outlineApp(turns: Fixtures.outlineTurns, stage: OutlineStage(open: .hover(row: "t5"), current: 3)), height: 380)
            }.padding(20))
        },
        GalleryScene(id: "316-outline-keyboard", source: .board, title: "⇧⌘O: the same panel for the keyboard; the band is where you are, the fill and the dim tick where ↩ goes, the keys in the foot", width: 620, height: 440) {
            AnyView(VStack(alignment: .leading) {
                Caption("Keyboard: cursor on turn 6, the foot names the keys")
                outlineWindow(outlineApp(turns: Fixtures.outlineTurns, stage: OutlineStage(open: .keyboard(row: "t5"), current: 3)), height: 380)
            }.padding(20))
        },
        GalleryScene(id: "316-outline-few", source: .board, title: "Fewer than 3 turns: no rail", width: 620) {
            AnyView(VStack(alignment: .leading) {
                Caption("Two turns: nothing to find, the transcript keeps its 24 pt margin")
                outlineWindow(outlineApp(turns: Array(Fixtures.outlineTurns[0..<2]), stage: nil))
            }.padding(20))
        },
    ]
}
