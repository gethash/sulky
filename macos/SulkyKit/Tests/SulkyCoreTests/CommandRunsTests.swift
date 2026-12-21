import Foundation
import SulkyKit
import Testing

/// A stretch of 3 or more calls folds into one node (Transcript README,
/// “Command runs”, board 15i); the facts line of a command's card.
struct CommandRunsTests {
    static func call(_ seq: Int, _ title: String, kind: String = "execute", status: String = "completed", ts: Int = 0,
                     started: Int = 0, ended: Int = 0) -> Entry {
        Entry(seq: seq, ts: ts == 0 ? seq * 1000 : ts, kind: "tool_call", text: title, toolCallId: "c\(seq)", toolKind: kind, toolStatus: status,
              startedTs: started, endedTs: ended)
    }

    static func edit(_ seq: Int) -> Entry { call(seq, "Edit src/a.ts +1 −1", kind: "edit") }

    static func rows(_ s: CommandSegment) -> [Int]? {
        if case .rows(let es) = s { es.map(\.seq) } else { nil }
    }

    static func run(_ s: CommandSegment) -> (run: CommandRun, calls: [Int], kept: [Int])? {
        if case .run(let r, let calls, let kept) = s { (r, calls.map(\.seq), kept.map(\.seq)) } else { nil }
    }

    @Test func oneOrTwoCallsStayRows() {
        #expect(CommandRuns.segments([]) .isEmpty)
        let two = [Self.call(1, "Run a"), Self.call(2, "Read b", kind: "read")]
        #expect(CommandRuns.segments(two).map(Self.rows) == [[1, 2]])
    }

    @Test func threeCallsFoldIntoOneHead() throws {
        let es = [Self.call(1, "Run a"), Self.call(2, "Run b"), Self.call(3, "Read c", kind: "read"), Self.call(4, "Grep d", kind: "search")]
        let segs = CommandRuns.segments(es)
        #expect(segs.count == 1)
        let r = try #require(Self.run(segs[0]))
        #expect(r.calls == [1, 2, 3, 4])
        #expect(r.kept.isEmpty)
        #expect(r.run.key == "c1")
        #expect(r.run.hidden == [1, 2, 3, 4])
        #expect(r.run.counts == [.command: 2, .read: 1, .search: 1])
        #expect(r.run.parts.map(\.category) == [.command, .read, .search])
        #expect(r.run.failed == 0)
    }

    @Test func theHeadCountsInItsOwnOrder() throws {
        let es = [Self.call(1, "Fetch x", kind: "fetch"), Self.call(2, "Mcp", kind: "think"), Self.call(3, "Grep", kind: "search"),
                  Self.call(4, "Read", kind: "read"), Self.call(5, "Run", kind: "execute")]
        let r = try #require(Self.run(CommandRuns.segments(es)[0]))
        #expect(r.run.parts.map(\.category) == [.command, .read, .search, .fetch, .other])
    }

    @Test func anEditSplitsAStretchAndKeepsItsRow() throws {
        // 3 + edit + 2: the first three fold, the edit and the last two stay rows.
        let es = [Self.call(1, "Run a"), Self.call(2, "Run b"), Self.call(3, "Run c"), Self.edit(4), Self.call(5, "Run d"), Self.call(6, "Run e")]
        let segs = CommandRuns.segments(es)
        #expect(segs.count == 2)
        #expect(Self.run(segs[0])?.calls == [1, 2, 3])
        #expect(Self.rows(segs[1]) == [4, 5, 6])
        // 3 + edit + 3: two heads around the edit.
        let both = CommandRuns.segments(es + [Self.call(7, "Run f")])
        #expect(both.count == 3)
        #expect(Self.run(both[0])?.calls == [1, 2, 3])
        #expect(Self.rows(both[1]) == [4])
        #expect(Self.run(both[2])?.calls == [5, 6, 7])
    }

    @Test func aFailedCallStaysARowAndIsNotCountedTwice() throws {
        let es = [Self.call(1, "Run a"), Self.call(2, "Read b", kind: "read"), Self.call(3, "Run npm test", status: "failed"), Self.call(4, "Read c", kind: "read")]
        let r = try #require(Self.run(CommandRuns.segments(es)[0]))
        #expect(r.kept == [3])
        #expect(r.run.counts == [.command: 1, .read: 2])
        #expect(r.run.failed == 1)
        #expect(!r.run.hidden.contains(3))
        #expect(r.run.all == [1, 2, 3, 4])
    }

    /// A failed call counts toward the 3, but when nothing is left to hide
    /// there is no head.
    @Test func nothingToHideIsNoHead() {
        let es = [Self.call(1, "Run a", status: "failed"), Self.call(2, "Run b", status: "failed"), Self.call(3, "Run c", status: "failed")]
        #expect(CommandRuns.segments(es).map(Self.rows) == [[1, 2, 3]])
        let two = [Self.call(1, "Run a", status: "failed"), Self.call(2, "Run b", status: "failed"), Self.call(3, "Run c")]
        #expect(CommandRuns.segments(two).first.flatMap(Self.run)?.run.counts == [.command: 1])
    }

    @Test func aWaitingPermissionStaysAndItsDecisionAnswers() throws {
        var asked = Entry(seq: 5, ts: 5000, kind: "permission", text: "Run rm -rf tmp", toolCallId: "c4", toolKind: "execute")
        asked.approval = "s:5"
        let es = [Self.call(1, "Run a"), Self.call(2, "Run b"), Self.call(3, "Run c"), asked]
        let waiting = try #require(Self.run(CommandRuns.segments(es)[0]))
        #expect(waiting.kept == [5])
        #expect(waiting.run.counts == [.command: 3])
        // Answered, the request is an ordinary entry again and folds with the rest.
        var decided = Entry(seq: 6, ts: 6000, kind: "decision", text: "allow_once: Run rm -rf tmp", toolCallId: "c4", toolKind: "execute")
        decided.approval = "s:5"
        let answered = try #require(Self.run(CommandRuns.segments(es + [decided])[0]))
        #expect(answered.kept.isEmpty)
    }

    @Test func theRunningTurnKeepsTheNewestAndTheCallInFlight() throws {
        let es = [Self.call(1, "Run a"), Self.call(2, "Run b"), Self.call(3, "Run c", status: "in_progress")]
        let live = try #require(Self.run(CommandRuns.segments(es, live: true)[0]))
        #expect(live.kept == [3])
        #expect(live.run.counts == [.command: 2])
        #expect(live.run.live)
        // A finished turn folds all three.
        let done = try #require(Self.run(CommandRuns.segments(es)[0]))
        #expect(done.kept.isEmpty)
        #expect(!done.run.live)
        // Two calls running at once, a newest that has ended: both stay.
        let more = [Self.call(1, "Run a"), Self.call(2, "Run b", status: "in_progress"), Self.call(3, "Run c"), Self.call(4, "Run d")]
        #expect(Self.run(CommandRuns.segments(more, live: true)[0])?.kept == [2, 4])
    }

    @Test func theClockGoesFromTheFirstHiddenStartToTheLastEnd() throws {
        let es = [Self.call(1, "Run a", started: 100_000, ended: 101_000), Self.call(2, "Run b", started: 103_000, ended: 104_000),
                  Self.call(3, "Run c", started: 108_000, ended: 112_000), Self.call(4, "Run d", status: "in_progress", started: 113_000)]
        let r = try #require(Self.run(CommandRuns.segments(es, live: true)[0]))
        #expect(r.run.startMs == 100_000 && r.run.endMs == 112_000, "the newest call is not hidden")
        #expect(r.run.clock(now: 120_000) == 20_000, "to now while the turn runs")
        var finished = es
        finished[3] = Self.call(4, "Run d", started: 113_000, ended: 115_000)
        let done = try #require(Self.run(CommandRuns.segments(finished)[0]))
        #expect(done.run.clock(now: 999_000) == 15_000, "a finished turn's clock stops at the last end")
        #expect(CommandRun(key: "k", all: [], hidden: [], counts: [:], failed: 0).clock(now: 5) == nil)
    }

    @Test func aCallWithoutTimesFallsBackToTheLog() throws {
        let es = [Self.call(1, "Read a", kind: "read", ts: 10_000), Self.call(2, "Read b", kind: "read", ts: 14_000), Self.call(3, "Read c", kind: "read", ts: 19_000)]
        let r = try #require(Self.run(CommandRuns.segments(es)[0]))
        #expect(r.run.startMs == 10_000)
        #expect(r.run.endMs == 19_000)
        #expect(r.run.clock(now: 0) == 9000)
    }

    // MARK: Facts

    @Test func exitShowsOnlyWhenItIsNotZero() {
        #expect(CommandFacts(Entry(exitCode: 0)).exit == nil)
        #expect(CommandFacts(Entry(exitCode: 2)).exit == 2)
        #expect(CommandFacts(Entry(exitCode: nil)).exit == nil)
        #expect(CommandFacts(Entry(exitCode: -1)).exit == -1)
    }

    @Test func theSpanComesFromStartAndEnd() {
        func span(_ ms: Int) -> CommandFacts.Span? { CommandFacts(Entry(startedTs: 1000, endedTs: 1000 + ms)).span }
        #expect(span(200) == .tenths(0.2))
        #expect(span(4_200) == .tenths(4.2))
        #expect(span(9_960) == .seconds(10), "rounds up out of the tenths")
        #expect(span(38_000) == .seconds(38))
        #expect(span(72_000) == .minutes(1, 12))
        #expect(span(0) == .tenths(0))
        #expect(CommandFacts(Entry(startedTs: 0, endedTs: 5000)).span == nil)
        #expect(CommandFacts(Entry(startedTs: 5000, endedTs: 0)).span == nil)
        #expect(CommandFacts.Span.minutes(1, 12).totalSeconds == 72)
        #expect(CommandFacts.Span.tenths(4.2).totalSeconds == 4)
    }

    @Test func aHeadsClockIsInWholeSeconds() {
        #expect(CommandFacts.Span(wholeSecondsOf: 0) == .seconds(0))
        #expect(CommandFacts.Span(wholeSecondsOf: 3_400) == .seconds(3))
        #expect(CommandFacts.Span(wholeSecondsOf: 12_000) == .seconds(12))
        #expect(CommandFacts.Span(wholeSecondsOf: 59_600) == .minutes(1, 0))
        #expect(CommandFacts.Span(wholeSecondsOf: 72_000) == .minutes(1, 12))
    }

    @Test func theFolderEndsInASlashAndTheRootIsLeftOut() {
        #expect(CommandFacts(Entry(cwd: "web")).folder == "web/")
        #expect(CommandFacts(Entry(cwd: "web/")).folder == "web/")
        #expect(CommandFacts(Entry(cwd: "")).folder == nil)
        #expect(CommandFacts(Entry(cwd: ".")).folder == nil)
    }

    @Test func aUnknownFactIsLeftOut() {
        #expect(CommandFacts(Entry()).isEmpty)
        #expect(!CommandFacts(Entry(exitCode: 2)).isEmpty)
        let all = CommandFacts(Entry(cwd: "web", exitCode: 2, startedTs: 1000, endedTs: 5200))
        #expect(all == CommandFacts(exit: 2, span: .tenths(4.2), folder: "web/"))
    }

    @Test func theCardsCommandIsTheWholeOneOrTheTitle() {
        #expect(CommandInput.command(Entry(text: "Run npm test", command: "npm test -- cart")) == "npm test -- cart")
        #expect(CommandInput.command(Entry(text: "Run npm test\nmore")) == "npm test")
        #expect(CommandInput.command(Entry(text: "git status")) == "git status")
    }

    @Test func anExecuteRowHasAChevronOnlyWhenThereIsMoreToShow() {
        let short = Entry(text: "Run mkdir -p tmp/cache", command: "mkdir -p tmp/cache")
        #expect(!CommandInput.hasMore(short, hasOutput: false, failed: false))
        #expect(CommandInput.hasMore(short, hasOutput: true, failed: false))
        #expect(CommandInput.hasMore(short, hasOutput: false, failed: true))
        #expect(CommandInput.hasMore(Entry(command: "a \\\n && b"), hasOutput: false, failed: false), "several lines")
        #expect(CommandInput.hasMore(Entry(command: String(repeating: "x", count: 120)), hasOutput: false, failed: false), "cut in the row")
    }
}
