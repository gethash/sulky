import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// Tool output per call (board 15h): the opened calls and their fetched
/// output kept per session, failures on their call's row, thoughts with
/// inline Markdown, links that read as links beside search hits.
@MainActor struct ToolOutputTests {
    /// A store whose daemon answers from `answers` and counts the asks.
    @MainActor final class Daemon {
        var answers: [String: ToolOutputs.Output] = [:]
        var asked: [String] = []
        var offline = false
    }

    static func store(_ d: Daemon) -> ToolOutputs {
        ToolOutputs(session: "s1") { session, id in
            #expect(session == "s1")
            d.asked.append(id)
            if d.offline { return nil }
            return d.answers[id] ?? ToolOutputs.Output(text: "", cut: 0)
        }
    }

    static func settle(_ until: () -> Bool) async {
        for _ in 0..<200 where !until() { await Task.yield() }
    }

    @Test func openingAsksOnceAndShowAllResetsOnClose() async {
        let d = Daemon()
        d.answers["t1"] = .init(text: "a\nb\n", cut: 0)
        let o = Self.store(d)
        o.setOpen("t1", true)
        o.ask("t1")
        await Self.settle { o.output("t1") != nil }
        #expect(o.output("t1")?.text == "a\nb\n")
        #expect(d.asked == ["t1"], "one ask while it is on its way or known")
        o.showAll("t1")
        #expect(o.isOpen("t1") && o.showsAll("t1"))
        o.setOpen("t1", false)
        #expect(!o.isOpen("t1") && !o.showsAll("t1"), "reopened, it starts at the last ten lines again")
    }

    @Test func aRunningCallIsAskedAgainAfterItsFrames() async {
        let d = Daemon()
        let o = Self.store(d)
        o.ask("t1")
        await Self.settle { o.output("t1") != nil }
        #expect(o.output("t1")?.isEmpty == true, "running, no output yet: no chevron")
        o.touched("t2")
        d.answers["t1"] = .init(text: "PASS\n", cut: 0)
        o.touched("t1")
        o.refreshStale()
        await Self.settle { o.output("t1")?.isEmpty == false }
        #expect(o.output("t1")?.text == "PASS\n")
        #expect(d.asked == ["t1", "t1"], "a call never asked for is not asked after its frames")
    }

    @Test func noAnswerIsAskedAgainLater() async {
        let d = Daemon()
        d.offline = true
        let o = Self.store(d)
        o.ask("t1")
        await Self.settle { d.asked.count == 1 }
        await Self.settle { false }
        #expect(o.output("t1") == nil)
        d.offline = false
        d.answers["t1"] = .init(text: "ok", cut: 0)
        #expect(await o.text("t1") == "ok", "Copy Output on a closed row asks for it")
    }

    /// A failure marks its own call's row, also across the agent's words
    /// and for any tool; a second line only when the row is not there.
    @Test func aFailureMarksItsCallsRow() {
        let es = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "tool_call", text: "git ls-files | head -100", toolCallId: "c1", toolKind: "execute", toolStatus: "failed"),
            Entry(seq: 3, kind: "message", text: "Let me look."),
            Entry(seq: 4, kind: "tool_failed", text: "failed git ls-files | head -100", toolCallId: "c1", toolKind: "execute"),
            Entry(seq: 5, kind: "tool_failed", text: "failed npm test", toolCallId: "gone", toolKind: "execute"),
        ]
        let blocks = TranscriptBlock.blocks(es)
        #expect(blocks.map(TranscriptBlockTests.sig) == ["prompt 1", "tools [2]", "message 3", "tools [5]"])
        guard case .tools(let run, _) = blocks[1] else { Issue.record("no run"); return }
        #expect(run[0].toolStatus == "failed")
        // Never across turns: the next prompt ends the search.
        let next = TranscriptBlock.blocks(Array(es.prefix(2)) + [Entry(seq: 3, kind: "prompt", text: "again"), es[3]])
        #expect(next.map(TranscriptBlockTests.sig) == ["prompt 1", "tools [2]", "prompt 3", "tools [4]"])
    }

    @Test func aThoughtOfWhiteSpaceHasNoNode() {
        let blocks = TranscriptBlock.blocks([Entry(seq: 1, kind: "prompt", text: "go"), Entry(seq: 2, kind: "thought", text: "\n\n"),
                                             Entry(seq: 3, kind: "thought", text: "\n\n**Starting check**\n\nI look.")])
        #expect(blocks.map(TranscriptBlockTests.sig) == ["prompt 1", "thought 3"])
        let a = InlineMemo.inline(ThoughtText.trimmed("\n\n**Starting check**\n\nI look."))
        #expect(String(a.characters) == "Starting check\n\nI look.", "no asterisks, no blank lines before")
        #expect(a.runs.contains { $0.inlinePresentationIntent?.contains(.stronglyEmphasized) == true })
    }

    /// Links: `ink` text with a `dim` underline; a hit's `ink` underline
    /// stays on its own characters. Bare URLs become links, not in code
    /// and not inside a Markdown link.
    @Test func linksAndHitsStayApart() {
        typealias Line = AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute
        let a = linked(underlined(markdown("See https://sulky.io/docs, or [the guide](https://a.io) and `https://code.io`."), ["docs"]))
        var links: [String: Int] = [:]
        for run in a.runs {
            guard let url = run.link else { continue }
            links[url.absoluteString, default: 0] += 1
            #expect(run[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] == Palette.ink)
            let text = String(a[run.range].characters)
            if text == "docs" {
                #expect(run[Line.self] == Text.LineStyle(pattern: .solid, color: Palette.ink), "the hit wins on its characters")
            } else {
                #expect(run[Line.self] == Text.LineStyle(pattern: .solid, color: Palette.dim), "\(text)")
            }
        }
        #expect(Set(links.keys) == ["https://sulky.io/docs", "https://a.io"], "code stays code")
        // A hit outside a link: an explicit ink underline, never the text's colour.
        let hit = underlined(AttributedString("npm test"), ["test"])
        #expect(hit.runs.contains { $0[Line.self] == Text.LineStyle(pattern: .solid, color: Palette.ink) })
        // Your prompt's and a tool output's bare URLs.
        #expect(autolinked(AttributedString("open http://localhost:3000/x.")).runs.compactMap { $0.link } == [URL(string: "http://localhost:3000/x")!])
    }

    /// Copy Command copies the whole command, not the row's middle cut.
    @Test func copyCommandIsTheWholeCommand() {
        let long = "rg -n 'tool_output' internal/ macos/ | head -100 && echo " + String(repeating: "x", count: 200)
        #expect(ToolLine(entry: Entry(kind: "tool_call", text: long, toolCallId: "c1", toolKind: "execute")).fullCommand == long)
        #expect(ToolLine(entry: Entry(kind: "tool_failed", text: "failed npm test", toolCallId: "c1", toolKind: "execute")).fullCommand == "npm test")
        #expect(ToolLine(entry: Entry(kind: "decision", text: "allow_once: run docker compose up -d db", toolCallId: "c1")).fullCommand == "run docker compose up -d db")
    }

    static func height(_ e: Entry, _ o: ToolOutputs, opensFailed: Bool = false) -> CGFloat {
        NSHostingController(rootView: ToolLine(entry: e, opensFailed: opensFailed).environment(\.toolOutputs, o).frame(width: 600))
            .sizeThatFits(in: CGSize(width: 600, height: 10_000)).height
    }

    /// An execute call opens as the IN/OUT card: the whole command (every
    /// line) over its output; a short silent command has nothing to open.
    @Test func anExecuteCallOpensAsACard() {
        let o = Self.store(Daemon())
        let out = (1...6).map { "line \($0)" }.joined(separator: "\n")
        let plain = Entry(seq: 1, kind: "tool_call", text: "Run npm test", toolCallId: "t1", toolKind: "execute", toolStatus: "completed", output: out, hasOutput: true,
                          command: "npm test")
        let closed = Self.height(plain, o)
        o.setOpen("t1", true)
        let card = Self.height(plain, o)
        #expect(card > closed + 40, "IN and OUT stand under the row: \(closed) vs \(card)")
        // A command of several lines shows all of them in IN.
        let multi = Entry(seq: 2, kind: "tool_call", text: "Run git diff", toolCallId: "t2", toolKind: "execute", toolStatus: "completed", output: out, hasOutput: true,
                          command: "git diff --stat \\\n  && npm run lint \\\n  && npm test")
        o.setOpen("t2", true)
        let one = Self.height(multi, o)
        var single = multi
        single.command = "git diff --stat"
        #expect(one > Self.height(single, o) + 20, "the whole command, every line")
        // The facts line adds a line.
        var facts = plain
        facts.exitCode = 2
        facts.startedTs = 1000
        facts.endedTs = 5200
        #expect(Self.height(facts, o) > card + 8)
    }

    /// A short command with no output and no failure has no chevron and no
    /// card: opening changes nothing.
    @Test func aShortSilentCommandHasNothingToOpen() {
        let o = Self.store(Daemon())
        let e = Entry(seq: 1, kind: "tool_call", text: "Run mkdir -p tmp/cache", toolCallId: "t1", toolKind: "execute", toolStatus: "completed", command: "mkdir -p tmp/cache")
        let closed = Self.height(e, o)
        o.setOpen("t1", true)
        #expect(Self.height(e, o) == closed)
        #expect(!CommandInput.hasMore(e, hasOutput: false, failed: false))
    }

    /// A failed command's card opens by itself where the transcript says so,
    /// and stays closed once the person closed it, also after scrolling.
    @Test func aFailedCommandOpensItselfUntilClosed() {
        let o = Self.store(Daemon())
        let e = Entry(seq: 1, kind: "tool_call", text: "Run npm test", toolCallId: "t1", toolKind: "execute", toolStatus: "failed", output: "boom", hasOutput: true,
                      command: "npm test", exitCode: 2)
        let row = Self.height(e, o, opensFailed: false)
        let open = Self.height(e, o, opensFailed: true)
        #expect(open > row + 40, "a folded turn's kept row stays a row; \(row) vs \(open)")
        o.setOpen("t1", false)
        #expect(Self.height(e, o, opensFailed: true) == row, "closed by hand: closed for that call")
        o.setOpen("t1", true)
        #expect(Self.height(e, o, opensFailed: true) == open)
    }

    /// The block shows the last ten lines under a “Show all” line; a row
    /// with a store and an open call shows it in the transcript.
    @Test func theBlockShowsTheLastTenLines() {
        let out = (1...42).map { "line \($0)" }.joined(separator: "\n")
        func height(_ all: Bool) -> CGFloat {
            NSHostingController(rootView: ToolOutputBlock(output: out, cut: 0, all: all).frame(width: 600))
                .sizeThatFits(in: CGSize(width: 600, height: 10_000)).height
        }
        let ten = height(false), every = height(true)
        #expect(every > ten * 3, "\(ten) vs \(every)")

        let d = Daemon()
        let o = Self.store(d)
        let e = Entry(seq: 1, kind: "tool_call", text: "npm test", toolCallId: "t1", toolKind: "execute", toolStatus: "completed", output: out)
        func rowHeight() -> CGFloat {
            NSHostingController(rootView: ToolLine(entry: e).environment(\.toolOutputs, o).frame(width: 600))
                .sizeThatFits(in: CGSize(width: 600, height: 10_000)).height
        }
        let closed = rowHeight()
        o.setOpen("t1", true)
        #expect(rowHeight() > closed + ten / 2, "opened, the block stands under the row")
    }
}
