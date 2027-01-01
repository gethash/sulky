import SulkyKit
import Testing

/// The transcript follows the output while at the end; only the person
/// lets go; “New output” while let go; the pinned prompt.
struct TranscriptFollowTests {
    static func g(_ content: Double, _ offset: Double, viewport: Double = 400) -> TranscriptFollow.Geometry {
        .init(contentHeight: content, viewportHeight: viewport, offset: offset)
    }

    /// A transcript 1000 pt tall, at its end (offset 600 of a 400 pt view).
    static func atEnd() -> TranscriptFollow {
        var f = TranscriptFollow()
        _ = f.update(g(1000, 600))
        return f
    }

    @Test func followsContentAndHeightWhileAtTheEnd() {
        var f = Self.atEnd()
        #expect(f.following && f.atEnd)
        // Output grew below: to the end, without animation.
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false))
        #expect(f.following, "growth our own scroll has not caught yet does not let go")
        #expect(f.update(Self.g(1200, 800)) == nil)
        // Cards above the composer took height: the end comes back.
        #expect(f.update(Self.g(1200, 800, viewport: 300)) == .toEnd(animated: false))
        // A fold closed and the content shrank: to the end too.
        #expect(f.update(Self.g(1100, 900, viewport: 300)) == nil, "already at the end")
        #expect(f.update(Self.g(1500, 800, viewport: 300)) == .toEnd(animated: false))
    }

    @Test func withinTheSlackStillFollows() {
        var f = Self.atEnd()
        _ = f.scrollPhase(person: true)
        _ = f.update(Self.g(1000, 560))
        #expect(f.following, "40 pt from the end is at the end")
        // The hand leaves: back to the very end.
        #expect(f.scrollPhase(person: false) == .toEnd(animated: false))
    }

    @Test func onlyThePersonLetsGo() {
        var f = Self.atEnd()
        // A programmatic scroll up (a fold opened, our own reveal) keeps
        // following: the next change brings the end back.
        _ = f.update(Self.g(1000, 300))
        #expect(f.following)
        #expect(f.update(Self.g(1100, 300)) == .toEnd(animated: false))

        var p = Self.atEnd()
        _ = p.scrollPhase(person: true)
        #expect(p.update(Self.g(1000, 500)) == nil)
        #expect(!p.following, "the person scrolled up")
        _ = p.scrollPhase(person: false)
        #expect(p.update(Self.g(1300, 500)) == nil, "let go: growth does not scroll")
    }

    @Test func newOutputWhileLetGoClearsAtTheEnd() {
        var f = Self.atEnd()
        _ = f.scrollPhase(person: true)
        _ = f.update(Self.g(1000, 200))
        _ = f.scrollPhase(person: false)
        #expect(!f.showsNewOutput)
        _ = f.update(Self.g(1300, 200))
        f.outputArrived()
        #expect(f.unread && f.showsNewOutput)
        // The person scrolls back down to the end: following, read.
        _ = f.scrollPhase(person: true)
        _ = f.update(Self.g(1300, 880))
        #expect(f.following && !f.unread && !f.showsNewOutput)
    }

    @Test func settlingGoesTheRestOfTheWay() {
        var f = Self.atEnd()
        #expect(f.settledAtEnd() == nil, "already at the end")
        _ = f.scrollPhase(person: true)
        _ = f.update(Self.g(1000, 100))
        _ = f.scrollPhase(person: false)
        #expect(f.settledAtEnd() == nil, "let go: no business of ours")
        // The jump's animation ended short: the list grew meanwhile.
        _ = f.jumpToEnd()
        #expect(f.settledAtEnd() == .toEnd(animated: false))
        _ = f.scrollPhase(person: true)
        #expect(f.settledAtEnd() == nil, "never against the person's hand")
    }

    @Test func outputWhileFollowingIsNeverUnread() {
        var f = Self.atEnd()
        f.outputArrived()
        #expect(!f.unread)
    }

    @Test func promptAndJumpFollowAgain() {
        let acts: [(inout TranscriptFollow) -> TranscriptFollow.Scroll] = [{ $0.promptSent() }, { $0.jumpToEnd() }]
        for act in acts {
            var f = Self.atEnd()
            _ = f.scrollPhase(person: true)
            _ = f.update(Self.g(1000, 100))
            _ = f.scrollPhase(person: false)
            _ = f.update(Self.g(1400, 100))
            f.outputArrived()
            #expect(f.showsNewOutput)
            #expect(act(&f) == .toEnd(animated: true))
            #expect(f.following && !f.unread)
            #expect(f.update(Self.g(1500, 100)) == .toEnd(animated: false), "follows from where the animation starts")
        }
    }

    /// A search hit or the pinned prompt lets go, even when the jump starts
    /// at the end; the end is followed again only after leaving it.
    @Test func aJumpElsewhereLetsGo() {
        var f = Self.atEnd()
        f.letGo()
        #expect(!f.following)
        #expect(f.update(Self.g(1000, 590)) == nil, "still at the end, still let go")
        #expect(!f.following)
        _ = f.update(Self.g(1000, 200))
        _ = f.update(Self.g(1200, 200))
        f.outputArrived()
        #expect(f.showsNewOutput)
        // A keyboard scroll (no phase of the person's) to the end follows.
        _ = f.update(Self.g(1200, 790))
        #expect(f.following && !f.unread)
    }

    @Test func entriesLoadedAboveKeepTheView() {
        var f = Self.atEnd()
        _ = f.scrollPhase(person: true)
        _ = f.update(Self.g(1000, 0))
        _ = f.scrollPhase(person: false)
        f.headGrew()
        #expect(f.update(Self.g(1600, 0)) == .by(600))
        #expect(!f.unread, "earlier entries are not new output")
        // The scroll view kept the place itself: nothing more.
        f.headGrew()
        #expect(f.update(Self.g(2200, 600)) == nil)
    }

    @Test func aShortTranscriptIsAtItsEnd() {
        var f = TranscriptFollow()
        #expect(f.atEnd)
        _ = f.update(Self.g(200, 0))
        #expect(f.atEnd && f.following)
        #expect(f.update(Self.g(300, 0)) == nil, "the end is in view: no scroll")
        #expect(f.update(Self.g(500, 0)) == .toEnd(animated: false))
    }

    // MARK: Geometry cycles

    /// A lazy list's heights swing between two values as rows realize: each
    /// height is asked for once, then the loop is cut.
    @Test func aSwingBetweenTwoHeightsIsAskedOnce() {
        var f = Self.atEnd()
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1150, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1200, 600)) == nil)
        #expect(f.update(Self.g(1150, 600)) == nil)
        #expect(f.update(Self.g(1200, 600)) == nil)
        #expect(f.following)
    }

    @Test func outputArrivedAsksAgain() {
        var f = Self.atEnd()
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1150, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1200, 600)) == nil)
        f.outputArrived()
        #expect(f.update(Self.g(1150, 600)) == .toEnd(animated: false))
    }

    @Test func aNewViewportHeightAsksAgain() {
        var f = Self.atEnd()
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1200, 600)) == nil, "no change")
        #expect(f.update(Self.g(1200, 600, viewport: 300)) == .toEnd(animated: false))
    }

    @Test func aStreamingGrowthIsAskedOnEveryStep() {
        var f = Self.atEnd()
        for h in stride(from: 1100.0, through: 2000, by: 100) {
            #expect(f.update(Self.g(h, 600)) == .toEnd(animated: false), "content \(h)")
        }
    }

    @Test func aPhaseChangeOfThePersonAsksAgain() {
        var f = Self.atEnd()
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false))
        _ = f.scrollPhase(person: true)
        _ = f.scrollPhase(person: false)
        #expect(f.update(Self.g(1250, 600)) == .toEnd(animated: false))
        #expect(f.update(Self.g(1200, 600)) == .toEnd(animated: false), "1200 was forgotten")
    }

    @Test func pastEndIsTheOffsetBeyondTheFurthest() {
        #expect(Self.g(1000, 600).pastEnd == 0)
        #expect(Self.g(1000, 900).pastEnd == 300)
        #expect(Self.g(300, 200).pastEnd == 200, "shorter than the view: its top is the furthest")
        #expect(Self.g(300, 0).pastEnd == 0)
    }

    @Test func nearTopIsWithinHalfAView() {
        #expect(Self.g(2000, 0).nearTop)
        #expect(Self.g(2000, 199).nearTop)
        #expect(!Self.g(2000, 200).nearTop)
        #expect(!Self.g(2000, 900).nearTop)
    }

    @Test func requestsMergeWithinOneFrame() {
        typealias S = TranscriptFollow.Scroll
        #expect(S.toEnd(animated: false).merged(with: .toEnd(animated: true)) == .toEnd(animated: true))
        #expect(S.toEnd(animated: true).merged(with: .toEnd(animated: false)) == .toEnd(animated: true))
        #expect(S.toEnd(animated: false).merged(with: .toEnd(animated: false)) == .toEnd(animated: false))
        #expect(S.by(10).merged(with: .by(5)) == .by(15))
        #expect(S.toEnd(animated: true).merged(with: .by(5)) == .toEnd(animated: true))
        #expect(S.by(5).merged(with: .toEnd(animated: false)) == .toEnd(animated: false))
        #expect(S.by(5).merged(with: nil) == .by(5))
        #expect(S.toEnd(animated: true).merged(with: nil) == .toEnd(animated: true))
    }

    // MARK: The pinned prompt

    typealias P = PromptBand.Place

    /// Prompts at blocks 0, 5 and 9.
    static let prompts = [P(id: 10, index: 0), P(id: 50, index: 5), P(id: 90, index: 9)]

    @Test func pinsOnceTheBubbleLeftTheView() {
        // Block 6 is at the top; turn 2's prompt (block 5) still shows.
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: 5, frames: [50: -20...30], height: 30, gap: 14) == nil)
        // Its bottom left the view: pinned, the next prompt far below.
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: 6, frames: [50: -60...(-2)], height: 30, gap: 14)
                == .init(id: 50, y: 0))
        // Laid out no more (far above): still turn 2's.
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: 7, frames: [:], height: 30, gap: 14) == .init(id: 50, y: 0))
    }

    @Test func theNextPromptPushesItOut() {
        let near = PromptBand.pin(prompts: Self.prompts, firstVisible: 8, frames: [90: 30...60], height: 30, gap: 14)
        #expect(near == .init(id: 50, y: -14))
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: 8, frames: [90: 100...130], height: 30, gap: 14)?.y == 0)
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: 8, frames: [90: 10...40], height: 30, gap: 14) == nil,
                "pushed out entirely")
    }

    @Test func nothingBeforeTheFirstPrompt() {
        let late = [P(id: 30, index: 3)]
        #expect(PromptBand.pin(prompts: late, firstVisible: 1, frames: [:], height: 30, gap: 14) == nil)
        #expect(PromptBand.pin(prompts: Self.prompts, firstVisible: nil, frames: [:], height: 30, gap: 14) == nil,
                "nothing of the run in view (an earlier run)")
        #expect(PromptBand.pin(prompts: [], firstVisible: 4, frames: [:], height: 30, gap: 14) == nil)
    }

    /// The outline's rail marks the turn the band names, also while its
    /// bubble still shows (nothing pins then).
    @Test func currentPromptIsTheLastAtOrAboveTheTopBlock() {
        #expect(PromptBand.current(prompts: Self.prompts, firstVisible: 0) == 10)
        #expect(PromptBand.current(prompts: Self.prompts, firstVisible: 4) == 10)
        #expect(PromptBand.current(prompts: Self.prompts, firstVisible: 5) == 50, "bubble in view: not pinned, still current")
        #expect(PromptBand.current(prompts: Self.prompts, firstVisible: 30) == 90)
        #expect(PromptBand.current(prompts: [P(id: 30, index: 3)], firstVisible: 1) == nil)
        #expect(PromptBand.current(prompts: Self.prompts, firstVisible: nil) == nil)
        #expect(PromptBand.current(prompts: [], firstVisible: 4) == nil)
    }

    // MARK: The view's keys and the pinned prompt's line

    /// The entries' count and the last one's length: streaming grows the
    /// last entry's text without a new seq.
    @Test func outputKeyWatchesTheCountAndTheLastLength() {
        #expect(TranscriptFollow.outputKey([]) == [0, -1, 0])
        let e = Entry(seq: 7, ts: 1, kind: "message", text: "hi")
        #expect(TranscriptFollow.outputKey([e]) == [1, 7, 2])
        #expect(TranscriptFollow.outputKey([e, Entry(seq: 7, ts: 1, kind: "message", text: "hi!")]) == [2, 7, 3])
    }

    @Test func headKeyNamesWhatStandsAtTheTop() {
        #expect(TranscriptFollow.headKey([], runs: 0, fork: nil) == "-1#0#")
        let e = Entry(seq: 5, ts: 1, kind: "prompt", text: "go")
        #expect(TranscriptFollow.headKey([e], runs: 2, fork: "abc") == "5#2#abc")
        #expect(TranscriptFollow.headKey([e], runs: 2, fork: nil) == "5#2#")
    }

    @Test func oneLineJoinsThePrompt() {
        #expect(PromptBand.oneLine("go\n\nnow") == "go now")
        #expect(PromptBand.oneLine("  a \n b  ") == "a b")
        #expect(PromptBand.oneLine("") == "")
    }
}
