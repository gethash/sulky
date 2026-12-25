import AppKit
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// A running tool icon moves through its own layer: one shared timer,
/// frames drawn once per loop, and no layout or constraint work in the
/// window it sits in. Laying out the whole window per frame was the cost
/// this host removes. Test runs have no visible display, so most tests
/// give the host a clock of its own that takes an attached, unhidden view
/// for visible; the real window check is opt-in, like the activity
/// line's (`SULKY_ACTIVITY_PROFILE=1`).
@Suite(.serialized) @MainActor
struct ToolGlyphHostTests {
    /// A clock that counts an attached, unhidden view as on screen.
    static func clock() -> ToolGlyphClock {
        ToolGlyphClock { $0.window != nil && !$0.isHiddenOrHasHiddenAncestor }
    }

    /// A host inside a plain container, so the container's and window's
    /// layout flags can be read after ticks.
    static func host(_ kind: ToolMotion.Kind = .other, size: CGFloat = 13, show: Bool = true,
                     clock given: ToolGlyphClock? = nil) -> (ToolGlyphHost.Host, NSWindow) {
        let clock = given ?? Self.clock()
        let host = ToolGlyphHost.Host(kind: kind, size: size, clock: clock)
        let rect = CGRect(x: 0, y: 0, width: 120, height: 40)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.backgroundColor = .black
        window.setFrameOrigin(NSPoint(x: 40, y: 40))
        let container = NSView(frame: rect)
        window.contentView = container
        host.frame = CGRect(x: 10, y: 10, width: size, height: size)
        container.addSubview(host)
        if show { window.orderFrontRegardless() }
        container.layoutSubtreeIfNeeded()
        container.displayIfNeeded()
        // Occlusion arrives later as a notification; decide now.
        clock.reevaluate()
        return (host, window)
    }

    static func close(_ hosts: [ToolGlyphHost.Host], _ window: NSWindow) {
        for host in hosts { host.stop() }
        window.close()
    }

    @Test func animatesOnlyWhileRunningWithMotion() {
        #expect(ToolGlyph.animates(running: true, reduceMotion: false, fixedClock: false))
        #expect(!ToolGlyph.animates(running: false, reduceMotion: false, fixedClock: false))
        #expect(!ToolGlyph.animates(running: true, reduceMotion: true, fixedClock: false))
        #expect(!ToolGlyph.animates(running: true, reduceMotion: false, fixedClock: true))
    }

    @Test func showsAFrameOnItsLayer() {
        let (host, window) = Self.host(.fetch)
        defer { Self.close([host], window) }
        host.show(at: 0.5)
        #expect(host.shownFrame == ToolMotion.frame(of: .fetch, at: 0.5, fps: ToolGlyphHost.fps))
        #expect(host.layer?.sublayers?.first?.contents != nil)
    }

    @Test func theClockRunsOnlyWhileAnIconIsVisibleAndAttached() {
        let clock = Self.clock()
        let (host, window) = Self.host(clock: clock)
        defer { Self.close([host], window) }
        #expect(clock.contains(host))
        #expect(host.isTicking)

        host.isHidden = true
        #expect(!clock.isRunning, "a hidden icon stops the clock")
        host.isHidden = false
        #expect(clock.isRunning)

        host.removeFromSuperview()
        #expect(!clock.contains(host))
        #expect(!clock.isRunning, "the last icon leaving stops the clock")
    }

    /// With the real check: a window never ordered in is not on screen,
    /// with or without a display.
    @Test func aWindowNotOnScreenNeverStartsTheClock() {
        let clock = ToolGlyphClock()
        let (host, window) = Self.host(show: false, clock: clock)
        defer { Self.close([host], window) }
        #expect(clock.contains(host))
        #expect(!clock.isRunning)
    }

    @Test func stoppedHostsLeaveTheClock() {
        let clock = Self.clock()
        let (host, window) = Self.host(clock: clock)
        defer { window.close() }
        #expect(clock.isRunning)
        host.stop()
        #expect(!clock.contains(host))
        #expect(!clock.isRunning)
        host.show(at: 1)
        #expect(host.shownFrame == nil, "a stopped host draws nothing")
    }

    @Test func iconsShareOneClockAndMoveInStep() {
        let clock = Self.clock()
        let (a, window) = Self.host(.execute, clock: clock)
        let b = ToolGlyphHost.Host(kind: .execute, size: 13, clock: clock)
        b.frame = CGRect(x: 60, y: 10, width: 13, height: 13)
        window.contentView?.addSubview(b)
        defer { Self.close([a, b], window) }
        #expect(clock.count == 2)
        let date = Date(timeIntervalSinceReferenceDate: 820_000_000.5)
        clock.tick(at: date)
        #expect(a.shownFrame != nil && a.shownFrame == b.shownFrame)
        #expect(a.shownFrame == ToolMotion.frame(of: .execute, at: ToolMotion.clock(date), fps: ToolGlyphHost.fps))
    }

    @Test(arguments: ToolMotion.Kind.allCases)
    func aLoopIsDrawnOnceThenReused(kind: ToolMotion.Kind) {
        let (host, window) = Self.host(kind, size: 17)
        defer { Self.close([host], window) }
        let period = ToolMotion.period(of: kind)
        let step = 1 / ToolGlyphHost.fps
        for t in stride(from: 0, to: period, by: step / 2) { host.show(at: t) }
        let firstLoop = host.renders
        #expect(firstLoop <= ToolMotion.frames(of: kind, fps: ToolGlyphHost.fps))
        for t in stride(from: period, to: 3 * period, by: step / 3) { host.show(at: t) }
        #expect(host.renders == firstLoop, "later loops reuse the drawn frames")
    }

    /// The regression guard: ticks must not invalidate layout or
    /// constraints of the host, its container or the window.
    @Test func ticksLeaveLayoutAlone() throws {
        let clock = Self.clock()
        let (host, window) = Self.host(.search, clock: clock)
        defer { Self.close([host], window) }
        let container = try #require(window.contentView)
        container.layoutSubtreeIfNeeded()
        container.updateConstraintsForSubtreeIfNeeded()
        let start = Date(timeIntervalSinceReferenceDate: 820_000_000)
        for i in 0..<60 {
            clock.tick(at: start.addingTimeInterval(Double(i) / ToolGlyphHost.fps))
            for view in [host, container] {
                #expect(!view.needsLayout, "frame \(i)")
                #expect(!view.needsUpdateConstraints, "frame \(i)")
            }
        }
        #expect(host.shownFrame != nil)
    }

    @Test func anotherAppearanceDrawsUnderItsOwnKey() throws {
        let (host, window) = Self.host(.edit, size: 19)
        defer { Self.close([host], window) }
        func image() -> AnyObject? { host.layer?.sublayers?.first?.contents as AnyObject? }
        host.appearance = NSAppearance(named: .darkAqua)
        host.show(at: 0.2)
        let dark = try #require(image())
        host.appearance = NSAppearance(named: .aqua)
        host.show(at: 0.2)
        let light = try #require(image())
        #expect(light !== dark, "light ink is a frame of its own")
        host.appearance = NSAppearance(named: .darkAqua)
        let before = host.renders
        host.show(at: 0.2)
        #expect(image() === dark, "dark comes back from the cache")
        #expect(host.renders == before)
    }

    /// On a real, awake display the shared clock starts by itself and the
    /// icon moves. Opt-in: needs a visible, unoccluded display.
    @Test(.enabled(if: ProcessInfo.processInfo.environment["SULKY_ACTIVITY_PROFILE"] == "1"))
    func aVisibleWindowMovesTheIconOnTheSharedClock() throws {
        let (host, window) = Self.host(.other, clock: .shared)
        defer { Self.close([host], window) }
        func wait(_ condition: () -> Bool) -> Bool {
            let deadline = AwakeDeadline(seconds: 2)
            while !condition() {
                if deadline.passed { return false }
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            return true
        }
        try #require(wait { host.isTicking }, "The opt-in profile needs a visible, unoccluded display")
        let first = host.shownFrame
        #expect(wait { host.shownFrame != first }, "the gear turns")
        window.orderOut(nil)
        #expect(wait { !host.isTicking }, "an ordered-out window stops the clock")
    }
}
