import SulkyKit
import Testing

/// The activity display's motion: the scan, the blink, the sinking level
/// and the way back up.
struct ActivityDisplayMotionTests {
    typealias M = ActivityDisplayMotion

    /// “quiet for 3s · 3s” said the same twice: a turn that has said nothing
    /// is quiet as long as it runs, and only the turn's time shows.
    @Test func quietIsSaidOnlyBeyondTheTurnsOwnTime() {
        #expect(!M.saysQuiet(quiet: 2, turn: 10))
        #expect(!M.saysQuiet(quiet: 3, turn: 3))
        #expect(!M.saysQuiet(quiet: 3.4, turn: 3.9))
        #expect(!M.saysQuiet(quiet: 40, turn: 40))
        #expect(M.saysQuiet(quiet: 3, turn: 12))
        #expect(M.saysQuiet(quiet: 30, turn: 95))
    }

    /// Full while chunks arrive, then 75 % at 6 s, 55 % at 10 s, 45 % as
    /// the floor.
    @Test func level() {
        #expect(M.level(quiet: 0) == 1)
        #expect(M.level(quiet: 3) == 1)
        #expect(abs(M.level(quiet: 6) - 0.75) < 1e-9)
        #expect(abs(M.level(quiet: 10) - 0.55) < 1e-9)
        #expect(M.level(quiet: 14) == M.floor)
        #expect(M.level(quiet: 600) == M.floor)
        #expect(M.level(quiet: 4.5) < 1 && M.level(quiet: 4.5) > 0.75)
    }

    /// Column by column, 30 ms apart: the first is up after 30 ms, the
    /// last after 0.3 s.
    @Test func scan() {
        #expect(M.column(0, sinceWord: 0) == 0)
        #expect(M.column(0, sinceWord: 0.03) == 1)
        #expect(M.column(9, sinceWord: 0.27) == 0)
        #expect(abs(M.column(9, sinceWord: 0.285) - 0.5) < 1e-9)
        #expect(M.column(9, sinceWord: 0.3) == 1)
        #expect(M.column(5, sinceWord: 10) == 1)
    }

    /// The cursor row blinks every 0.6 s while output flows and stands
    /// once it is quiet.
    @Test func blink() {
        #expect(M.cursorVisible(at: 0.1, quiet: 0.5))
        #expect(!M.cursorVisible(at: 0.7, quiet: 0.5))
        #expect(M.cursorVisible(at: 1.3, quiet: 0.5))
        #expect(M.cursorVisible(at: 0.7, quiet: 3))
    }

    /// A lit dot between the unlit share and its level.
    @Test func opacity() {
        #expect(M.opacity(level: 1, lit: 0) == M.unlit)
        #expect(M.opacity(level: 1, lit: 1) == 1)
        #expect(M.opacity(level: M.floor, lit: 1) == M.floor)
    }

    /// Down at once, back up from the floor within 0.15 s.
    @Test func follower() {
        var f = M.Follower()
        #expect(f.advance(to: 1, at: 0) == 1)
        #expect(f.advance(to: M.floor, at: 20) == M.floor)
        let mid = f.advance(to: 1, at: 20.075)
        #expect(mid > M.floor && mid < 1)
        #expect(f.advance(to: 1, at: 20.15) == 1)
    }
}
