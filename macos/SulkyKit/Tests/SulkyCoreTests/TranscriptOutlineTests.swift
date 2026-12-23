import SulkyKit
import Testing

/// The outline's decisions (board 316): the turn in view agrees with the
/// pinned band's rule, the dot of each turn, whether the rail shows, which
/// ticks fit, where ⌥⌘↑ / ⌥⌘↓ land.
struct TranscriptOutlineTests {
    /// Turns 1–5; turn 3 started by the agent itself (no prompt), turn 5
    /// still running.
    static let turns: [OutlineTurn] = [
        OutlineTurn(number: 1, promptSeq: 10, endSeq: 30, startedAt: 1_000, endedAt: 66_000, prompt: "one", files: 2),
        OutlineTurn(number: 2, promptSeq: 40, endSeq: 70, startedAt: 70_000, endedAt: 170_000, prompt: "two", failed: true),
        OutlineTurn(number: 3, endSeq: 90, startedAt: 171_000, endedAt: 190_000, selfStarted: true,
                    headings: [OutlineHeading(seq: 85, level: 2, text: "Found", index: 0)]),
        OutlineTurn(number: 4, promptSeq: 100, endSeq: 120, startedAt: 200_000, endedAt: 240_000, prompt: "four", files: 1),
        OutlineTurn(number: 5, promptSeq: 130, startedAt: 250_000, prompt: "five", waiting: true, files: 3),
    ]

    @Test func currentIsTheLastPromptAtOrAboveTheTop() {
        // The band's rule on prompts: the last whose place is at or above the top.
        #expect(TranscriptOutline.current(Self.turns, promptSeq: nil) == nil)
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 5) == nil, "above the first prompt")
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 10) == 0)
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 40) == 1)
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 100) == 3, "the agent's own turn is never the one in view")
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 130) == 4)
        #expect(TranscriptOutline.current([], promptSeq: 10) == nil)
    }

    @Test func aPromptTheOutlineDoesNotListBelongsToTheTurnBefore() {
        #expect(TranscriptOutline.current(Self.turns, promptSeq: 55) == 1, "a second prompt inside turn 2")
    }

    @Test func currentMatchesThePinnedBandOnTheSamePrompts() {
        // Prompt blocks at indices 1, 6, 12, 20 of the shown blocks; the
        // outline's turns have the same prompts, by seq.
        let places = [PromptBand.Place(id: 10, index: 1), .init(id: 40, index: 6), .init(id: 100, index: 12), .init(id: 130, index: 20)]
        for first in [0, 1, 5, 6, 11, 12, 19, 20, 30] {
            let band = places.lastIndex { $0.index <= first }.map { places[$0].id }
            let outline = TranscriptOutline.current(Self.turns, promptSeq: band)
            if let band {
                #expect(outline.map { Self.turns[$0].promptSeq } == band, "first visible \(first)")
            } else {
                #expect(outline == nil, "first visible \(first)")
            }
        }
    }

    @Test func railShowsFromThreeTurns() {
        #expect(!TranscriptOutline.showsRail(turns: 0))
        #expect(!TranscriptOutline.showsRail(turns: 2))
        #expect(TranscriptOutline.showsRail(turns: 3))
        #expect(TranscriptOutline.showsRail(turns: 40))
    }

    @Test func dotIsWaitingBeforeFailedBeforeRunning() {
        #expect(TranscriptOutline.dot(Self.turns[0]) == nil, "a finished turn carries none")
        #expect(TranscriptOutline.dot(Self.turns[1]) == .failed)
        #expect(TranscriptOutline.dot(Self.turns[4]) == .waiting)
        let running = OutlineTurn(number: 6, promptSeq: 140, startedAt: 1)
        #expect(TranscriptOutline.dot(running) == .running)
        var both = running
        both.waiting = true
        both.failed = true
        #expect(TranscriptOutline.dot(both) == .waiting)
        both.waiting = false
        #expect(TranscriptOutline.dot(both) == .failed)
    }

    @Test func factsCountTimeAndFiles() {
        #expect(TranscriptOutline.facts(Self.turns[0], now: 999_000) == .init(state: .done, seconds: 65, files: 2))
        #expect(TranscriptOutline.facts(Self.turns[1], now: 999_000) == .init(state: .failed, seconds: 100, files: 0))
        // Running or waiting: how long it has run.
        #expect(TranscriptOutline.facts(Self.turns[4], now: 290_000) == .init(state: .waiting, seconds: 40, files: 3))
        let running = OutlineTurn(number: 6, promptSeq: 140, startedAt: 300_000, files: 1)
        #expect(TranscriptOutline.facts(running, now: 340_500) == .init(state: .running, seconds: 40, files: 1))
        // No start time: no duration, never a negative one.
        #expect(TranscriptOutline.facts(OutlineTurn(number: 7, promptSeq: 150, endSeq: 160), now: 1).seconds == nil)
        #expect(TranscriptOutline.facts(OutlineTurn(number: 7, startedAt: 500, endedAt: 400), now: 1).seconds == nil)
    }

    @Test func targetIsThePromptElseTheHeadingElseTheEnd() {
        #expect(TranscriptOutline.target(of: Self.turns[0]) == 10)
        #expect(TranscriptOutline.target(of: Self.turns[2]) == 85, "started by the agent: its first heading")
        #expect(TranscriptOutline.target(of: OutlineTurn(number: 9, endSeq: 200, selfStarted: true)) == 200)
        #expect(TranscriptOutline.target(of: OutlineTurn(number: 9, selfStarted: true)) == nil)
    }

    @Test func steppingGoesBetweenPrompts() {
        // Stops: turns 1, 2, 4, 5 (indices 0, 1, 3, 4).
        #expect(TranscriptOutline.step(Self.turns, from: 1, by: -1) == 0)
        #expect(TranscriptOutline.step(Self.turns, from: 1, by: 1) == 3, "over the agent's own turn")
        #expect(TranscriptOutline.step(Self.turns, from: 3, by: -1) == 1)
        #expect(TranscriptOutline.step(Self.turns, from: 4, by: 1) == nil, "at the last")
        #expect(TranscriptOutline.step(Self.turns, from: 0, by: -1) == nil, "at the first")
        #expect(TranscriptOutline.step(Self.turns, from: nil, by: 1) == 0, "none in view: the first is next")
        #expect(TranscriptOutline.step(Self.turns, from: nil, by: -1) == nil)
        #expect(TranscriptOutline.step([], from: nil, by: 1) == nil)
        #expect(TranscriptOutline.step([OutlineTurn(number: 1, selfStarted: true)], from: nil, by: 1) == nil)
    }

    @Test func ticksTwelvePointsApartWhileTheyFit() {
        // 800 pt: 736 pt of room, 61 ticks.
        #expect(TranscriptOutline.rail(count: 12, current: 4, height: 800) == .init(shown: 0..<12, pitch: 12))
        #expect(TranscriptOutline.rail(count: 61, current: 4, height: 800) == .init(shown: 0..<61, pitch: 12))
        #expect(TranscriptOutline.rail(count: 0, current: nil, height: 800).shown.isEmpty)
    }

    @Test func ticksCloserThenAWindowAroundTheTurnInView() {
        // 62 ticks no longer fit at 12 pt; they fit at 11.
        #expect(TranscriptOutline.rail(count: 62, current: 4, height: 800) == .init(shown: 0..<62, pitch: 11))
        // 200 do not fit even at 6 pt (122 do): a window of 122, 6 pt apart.
        let mid = TranscriptOutline.rail(count: 200, current: 100, height: 800)
        #expect(mid.pitch == 6 && mid.shown.count == 122 && mid.shown.contains(100))
        #expect(mid.shown == 39..<161)
        #expect(TranscriptOutline.rail(count: 200, current: 2, height: 800).shown == 0..<122, "at the start")
        #expect(TranscriptOutline.rail(count: 200, current: 199, height: 800).shown == 78..<200, "at the end")
        #expect(TranscriptOutline.rail(count: 200, current: nil, height: 800).shown == 78..<200, "none in view: the newest")
        // A scroller shorter than its margins still shows one tick.
        #expect(TranscriptOutline.rail(count: 5, current: 2, height: 40).shown.count == 1)
    }

    @Test func planOutlineListsHeadingsOfLevelOneToThree() {
        let md = """
        # Round tax once per order

        ## Context
        Text.

        ```
        # not a heading
        ```

        ### Changes
        #### Deep
        > ## Quoted
        ## `Where` it **happens**
        """
        let h = PlanOutline.headings(md)
        #expect(h.map(\.text) == ["Round tax once per order", "Context", "Changes", "Where it happens"])
        #expect(h.map(\.level) == [1, 2, 3, 2])
        // The index counts every top-level heading, also the level-4 one.
        #expect(h.map(\.index) == [0, 1, 2, 4])
    }

    @Test func planRailShowsFromThreeHeadingsAndSevenTwentyPoints() {
        #expect(!PlanOutline.shows(headings: 2, width: 900))
        #expect(!PlanOutline.shows(headings: 3, width: 719))
        #expect(PlanOutline.shows(headings: 3, width: 720))
    }

    @Test func planCurrentHeadingIsTheLastAtTheTop() {
        #expect(PlanOutline.current(tops: []) == nil)
        #expect(PlanOutline.current(tops: [300, 500, 900]) == 0, "none reached the top: the first")
        #expect(PlanOutline.current(tops: [-400, -20, 6, 500]) == 2)
        #expect(PlanOutline.current(tops: [-400, nil, nil]) == 0, "not laid out counts as below")
    }

    @Test func keyboardCursorSkipsRowsThatCannotBeJumpedTo() {
        // turn, heading, “+n more”, turn
        let rows = [true, true, false, true]
        #expect(OutlineCursor.move(selectable: rows, from: nil, by: 1) == 0)
        #expect(OutlineCursor.move(selectable: rows, from: nil, by: -1) == 3)
        #expect(OutlineCursor.move(selectable: rows, from: 1, by: 1) == 3, "over the “+n more” row")
        #expect(OutlineCursor.move(selectable: rows, from: 3, by: -1) == 1)
        #expect(OutlineCursor.move(selectable: rows, from: 3, by: 1) == 3, "stops at the end")
        #expect(OutlineCursor.move(selectable: rows, from: 0, by: -1) == 0, "stops at the start")
        #expect(OutlineCursor.move(selectable: [false, false], from: nil, by: 1) == nil)
        #expect(OutlineCursor.move(selectable: [], from: nil, by: 1) == nil)
    }
}
