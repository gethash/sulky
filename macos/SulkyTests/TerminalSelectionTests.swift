import AppKit
import SwiftTerm
import SwiftUI
import Testing
@testable import Sulky

/// Issue #20: the drawer's selection follows scrolling while the press is
/// held, and auto-scrolls when the pointer leaves the view above or below.
/// Issue #29: output that leaves the selected text alone keeps the
/// selection. The assertions read what `getSelection()` covers, not just
/// whether a selection exists: the bug left a selection that no longer
/// followed the pointer.
@MainActor struct TerminalSelectionTests {
    private static let size = NSSize(width: 600, height: 240)

    /// 100 lines numbered at both ends, then a prompt; the view starts at
    /// the bottom and shows only the last rows. A selection that starts or
    /// ends in the middle of a row still keeps that row's number.
    private static var output: Data {
        var s = ""
        for i in 1...100 { s += "L\(i) drwxr-xr-x berk staff L\(i)\r\n" }
        s += "$ "
        return Data(s.utf8)
    }

    // MARK: Scaffolding

    private func settle(_ window: NSWindow) {
        for _ in 0..<4 {
            window.contentView?.layoutSubtreeIfNeeded()
            window.displayIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        }
    }

    /// Spins the run loop until the condition holds; a fixed sleep would
    /// either be flaky or slow.
    private func waitUntil(timeout: TimeInterval = 2, _ condition: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while !condition() {
            if Date() > deadline { return false }
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        }
        return true
    }

    private func mouse(_ type: NSEvent.EventType, _ p: NSPoint, in view: NSView) -> NSEvent {
        NSEvent.mouseEvent(with: type, location: view.convert(p, to: nil), modifierFlags: [],
                           timestamp: ProcessInfo.processInfo.systemUptime,
                           windowNumber: view.window?.windowNumber ?? 0, context: nil, eventNumber: 0,
                           clickCount: 1, pressure: 1)!
    }

    /// Positive lines scroll up, toward older output.
    private func scroll(_ lines: Int32) -> NSEvent {
        let cg = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1, wheel1: lines, wheel2: 0, wheel3: 0)!
        return NSEvent(cgEvent: cg)!
    }

    private func window(_ content: NSView, size: NSSize = TerminalSelectionTests.size) -> NSWindow {
        let rect = NSRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.contentView = content
        content.frame = rect
        window.orderFrontRegardless()
        return window
    }

    /// A drawer terminal with output, scrolled to the bottom. Synthetic
    /// events press no real button, so the held state is faked.
    private func setup() -> (DrawerTerminalView, NSWindow) {
        let drawer = TerminalDrawerModel(app: nil, store: MemoryStore())
        let t = DrawerTerminalView(drawer: drawer, id: "t")
        let w = window(t)
        settle(w)
        t.feed(Self.output)
        settle(w)
        t.isButtonHeld = { true }
        return (t, w)
    }

    private func find(_ v: NSView) -> DrawerTerminalView? {
        if let c = v as? DrawerTerminalView { return c }
        return v.subviews.lazy.compactMap(find).first
    }

    /// Mirrors AppKit: the local monitor sees the event first, then the
    /// window dispatches it, so both our routing and SwiftTerm's own
    /// mouseDown/mouseDragged run.
    private func deliver(_ e: NSEvent, to t: DrawerTerminalView, in w: NSWindow) {
        if let e = t.route(e) { w.sendEvent(e) }
        settle(w)
    }

    /// SwiftTerm starts the selection at the mouse-down's cell once a drag
    /// leaves that cell.
    private func press(_ t: DrawerTerminalView, _ w: NSWindow, at p: NSPoint) {
        deliver(mouse(.leftMouseDown, p, in: t), to: t, in: w)
    }

    private func drag(_ t: DrawerTerminalView, _ w: NSWindow, to p: NSPoint) {
        deliver(mouse(.leftMouseDragged, p, in: t), to: t, in: w)
    }

    private func release(_ t: DrawerTerminalView, _ w: NSWindow, at p: NSPoint) {
        deliver(mouse(.leftMouseUp, p, in: t), to: t, in: w)
    }

    /// Scrolls as AppKit would: the monitor first, the view under the
    /// pointer when the monitor lets the event through. Returns whether the
    /// monitor swallowed it.
    @discardableResult
    private func wheel(_ lines: Int32, _ t: DrawerTerminalView, _ w: NSWindow) -> Bool {
        let e = scroll(lines)
        let passed = t.route(e)
        if let passed { t.scrollWheel(with: passed) }
        settle(w)
        return passed == nil
    }

    /// The first and last line number in the selection.
    private func selectedLines(_ t: DrawerTerminalView) -> ClosedRange<Int>? {
        guard let text = t.getSelection() else { return nil }
        let numbers = text.matches(of: /L(\d+)/).compactMap { Int($0.output.1) }
        guard let lo = numbers.min(), let hi = numbers.max() else { return nil }
        return lo...hi
    }

    private func yDisp(_ t: DrawerTerminalView) -> Int { t.terminalStateSnapshot().viewportRow }

    /// Press near the top row, drag a little down: the selection covers a
    /// few lines at the top of the screen.
    private func topSelection(_ t: DrawerTerminalView, _ w: NSWindow) throws -> ClosedRange<Int> {
        let h = t.bounds.height
        press(t, w, at: NSPoint(x: 100, y: h - 8))
        drag(t, w, to: NSPoint(x: 100, y: h - 40))
        return try #require(selectedLines(t), "no selection after drag: active=\(t.selectionActive) text=\(t.getSelection() ?? "nil")")
    }

    // MARK: Held scrolling

    /// The shared flow: while the press is held, a wheel scroll up extends the
    /// selection to the older lines under the pointer.
    private func checkHeldScrollUp(_ t: DrawerTerminalView, _ w: NSWindow) throws {
        let r0 = try topSelection(t, w)
        let y0 = yDisp(t)
        let swallowed = wheel(10, t, w)
        let r1 = try #require(selectedLines(t), "selection lost on scroll")
        #expect(swallowed, "the held scroll should be swallowed by the monitor")
        // The start stays; the end moves with the text under the pointer,
        // as many lines as the view scrolled.
        let d = y0 - yDisp(t)
        let end = r0.upperBound - d
        #expect(d > r0.count, "did not scroll past the start: yDisp \(y0) -> \(yDisp(t))")
        #expect(r1 == min(end, r0.lowerBound)...max(end, r0.lowerBound), "\(r0) scrolled \(d) up -> \(r1)")
        release(t, w, at: NSPoint(x: 100, y: t.bounds.height - 40))
    }

    @Test func heldScrollUpExtendsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        try checkHeldScrollUp(t, w)
    }

    @Test func heldScrollDownExtendsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        t.scrollUp(lines: 40)
        settle(w)
        let h = t.bounds.height
        press(t, w, at: NSPoint(x: 100, y: h - 8))
        drag(t, w, to: NSPoint(x: 100, y: 20))
        let r0 = try #require(selectedLines(t), "no selection after drag: active=\(t.selectionActive) text=\(t.getSelection() ?? "nil")")
        let y0 = yDisp(t)
        let swallowed = wheel(-10, t, w)
        let r1 = try #require(selectedLines(t), "selection lost on scroll")
        #expect(swallowed, "the held scroll should be swallowed by the monitor")
        let d = yDisp(t) - y0
        #expect(d > 0, "did not scroll: yDisp \(y0) -> \(yDisp(t))")
        #expect(r1 == r0.lowerBound...(r0.upperBound + d), "\(r0) scrolled \(d) down -> \(r1)")
        release(t, w, at: NSPoint(x: 100, y: 20))
    }

    // MARK: Auto-scroll past the edges

    // SwiftTerm runs the timer itself; these check that the drawer's monitor
    // leaves it working and adds no second scroll of its own.

    @Test func dragBelowAutoScrolls() throws {
        let (t, w) = setup()
        defer { w.close() }
        t.scrollUp(lines: 40)
        settle(w)
        let h = t.bounds.height
        press(t, w, at: NSPoint(x: 100, y: h - 8))
        drag(t, w, to: NSPoint(x: 100, y: -30))
        let r0 = try #require(selectedLines(t), "no selection after drag: active=\(t.selectionActive) text=\(t.getSelection() ?? "nil")")
        let y0 = yDisp(t)
        #expect(waitUntil { yDisp(t) > y0 }, "did not scroll: yDisp \(y0) -> \(yDisp(t))")
        let r1 = try #require(selectedLines(t), "selection lost on auto-scroll")
        #expect(r1.upperBound > r0.upperBound, "selection did not grow downward: \(r0) -> \(r1)")
        release(t, w, at: NSPoint(x: 100, y: -30))
        let y1 = yDisp(t)
        settle(w)
        #expect(yDisp(t) == y1, "mouse up should stop auto-scroll: yDisp \(y1) -> \(yDisp(t))")
    }

    @Test func dragAboveAutoScrolls() throws {
        let (t, w) = setup()
        defer { w.close() }
        let h = t.bounds.height
        press(t, w, at: NSPoint(x: 100, y: 20))
        drag(t, w, to: NSPoint(x: 100, y: h + 30))
        let r0 = try #require(selectedLines(t), "no selection after drag: active=\(t.selectionActive) text=\(t.getSelection() ?? "nil")")
        let y0 = yDisp(t)
        #expect(waitUntil { yDisp(t) < y0 }, "did not scroll: yDisp \(y0) -> \(yDisp(t))")
        let r1 = try #require(selectedLines(t), "selection lost on auto-scroll")
        #expect(r1.lowerBound < r0.lowerBound, "selection did not grow upward: \(r0) -> \(r1)")
        release(t, w, at: NSPoint(x: 100, y: h + 30))
        let y1 = yDisp(t)
        settle(w)
        #expect(yDisp(t) == y1, "mouse up should stop auto-scroll: yDisp \(y1) -> \(yDisp(t))")
    }

    // MARK: When extending must stop

    @Test func releaseEndsExtending() throws {
        let (t, w) = setup()
        defer { w.close() }
        _ = try topSelection(t, w)
        release(t, w, at: NSPoint(x: 100, y: t.bounds.height - 40))
        let r0 = try #require(selectedLines(t), "selection lost on release")
        let swallowed = wheel(5, t, w)
        #expect(!swallowed, "a scroll after release must reach SwiftTerm")
        #expect(selectedLines(t) == r0, "selection changed after release: \(r0) -> \(String(describing: selectedLines(t)))")
    }

    /// A mouse-up lost to another window must not leave the selection
    /// following the wheel forever.
    @Test func scrollWithoutPressLeavesSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        _ = try topSelection(t, w)
        t.isButtonHeld = { false }
        let r0 = try #require(selectedLines(t))
        let swallowed = wheel(5, t, w)
        #expect(!swallowed, "without a held button the scroll must reach SwiftTerm")
        #expect(selectedLines(t) == r0, "selection changed without a press: \(r0) -> \(String(describing: selectedLines(t)))")
    }

    @Test func unchangedFrameKeepsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        _ = try topSelection(t, w)
        release(t, w, at: NSPoint(x: 100, y: t.bounds.height - 40))
        let text = try #require(t.getSelection(), "no selection to keep")
        t.setFrameSize(t.frame.size)
        settle(w)
        #expect(t.getSelection() == text, "a no-op resize cleared or changed the selection")
    }

    // MARK: Output (issue #29)

    /// A selection made and released, as before copying with ⌘C.
    private func releasedSelection(_ t: DrawerTerminalView, _ w: NSWindow) throws -> String {
        _ = try topSelection(t, w)
        release(t, w, at: NSPoint(x: 100, y: t.bounds.height - 40))
        return try #require(t.getSelection(), "no selection")
    }

    /// New lines below, as a dev server's log writes them, leave the
    /// selected text alone, so the selection stays.
    @Test func outputKeepsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        let text = try releasedSelection(t, w)
        for i in 1...5 {
            t.feed(Data("log \(i)\r\n".utf8))
            settle(w)
        }
        #expect(t.selectionActive, "output cleared the selection")
        #expect(t.getSelection() == text, "output changed the selection")
    }

    /// Output that overwrites the selected text ends the selection.
    @Test func clearedScreenDropsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        _ = try releasedSelection(t, w)
        t.clear()
        settle(w)
        #expect(!t.selectionActive, "the selection outlived the text it covered")
    }

    /// Known gap: SwiftTerm 1.99.6 still drops the selection when the
    /// columns change. If this fails, upstream keeps it now: update
    /// docs/open-points.md and drop this test.
    @Test func resizeDropsSelection() throws {
        let (t, w) = setup()
        defer { w.close() }
        _ = try releasedSelection(t, w)
        t.setFrameSize(NSSize(width: t.frame.width - 120, height: t.frame.height))
        settle(w)
        #expect(!t.selectionActive, "SwiftTerm kept the selection across a resize")
    }

    // MARK: Hosted

    @Test func hostedDrawerHeldScroll() throws {
        let drawer = TerminalDrawerModel(app: nil, store: MemoryStore())
        let screen = TerminalScreen(id: "t", drawer: drawer, focusPending: false, label: "Terminal")
            .frame(width: Self.size.width, height: Self.size.height)
        let host = NSHostingView(rootView: screen)
        let w = window(host)
        defer { w.close() }
        settle(w)
        let t = try #require(find(host))
        t.feed(Self.output)
        settle(w)
        t.isButtonHeld = { true }
        try checkHeldScrollUp(t, w)
    }
}
