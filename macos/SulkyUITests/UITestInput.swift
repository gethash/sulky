import AppKit
import Carbon
import Foundation
import XCTest

/// Input that XCUITest delivers in the VM only in a particular way. What
/// each helper says about the VM was measured (macOS 26 in
/// UTM, German layout, the test runner without Accessibility) by probes
/// whose findings are summed up here and in InputItemsUITests.
///
/// Not reachable from XCUITest there: a drag on a split view's divider
/// (the files sidebar's edge, the left sidebar's edge: `press(forDuration:
/// thenDragTo:)` on the splitter or a few points either side of it left
/// the width as it was), and Page Up in the transcript (no scroll after a
/// click into it, nor with fn↑), and hover on a recent search in the files
/// sidebar's Search lens (the row looked the same, its × never showed,
/// while hover in the transcript works). Notification banners (“App
/// Background Activity”, Xcode's) can cover the window's top right
/// corner: there a hover or click reaches the banner, not the app.
extension UITestApp {
    // MARK: Keys

    /// Esc to a popover (or any element of a window of its own). In the VM
    /// Esc closed the Agent, Run, Subagents and Started popovers, sent to
    /// the popover, its window or the app, once the popover stood still
    /// (`settled`); an Esc the moment the Agent popover appeared left it
    /// open.
    func pressEscape(on element: XCUIElement) {
        element.typeKey(.escape, modifierFlags: [])
    }

    /// Esc Esc in the composer (`field`: its text view, focused): two
    /// Escapes within the composer's 0.5 s. `app.typeKey` and the field's
    /// own `typeKey` arrived too (about 0.29 s apiece); `typeText` with two
    /// ESC characters sends both in one go and leaves the most room.
    func escEsc(in field: XCUIElement) {
        field.typeText("\u{1b}\u{1b}")
    }

    /// Runs `body` with the US keyboard layout selected, then selects the
    /// layout that was on before (also when the test ends inside `body`:
    /// a teardown block of `test`). XCUITest types a character as the key
    /// that makes it on the current layout, so on the VM's German layout
    /// ⌘/ arrives as ⇧⌘7 (Help's search), ⇧⌘[ as ⌥⇧⌘5 and ⇧⌘. as ⇧⌘:,
    /// none of them the app's shortcut. With the US layout selected from
    /// the runner (Text Input Sources, no permission needed; the VM had it
    /// enabled already) ⌘/, ⇧⌘[, ⇧⌘], ⌘[ and ⇧⌘. reach the app's commands.
    /// The layout is the login session's: everything in the VM types on it
    /// while `body` runs.
    func withUSLayout(_ test: XCTestCase, _ body: () async throws -> Void) async throws {
        let original = KeyboardLayout.current()
        let r = KeyboardLayout.select(KeyboardLayout.us)
        guard r.status == noErr, KeyboardLayout.current() == KeyboardLayout.us else {
            XCTFail("the US layout could not be selected (status \(r.status), now \(KeyboardLayout.current() ?? "nil"))")
            return
        }
        let enabled = r.enabled
        let restore: @Sendable () -> Void = {
            // HIToolbox wants the main thread; XCTest runs a synchronous
            // teardown block there.
            guard Thread.isMainThread else { return }
            MainActor.assumeIsolated {
                if let original { KeyboardLayout.select(original) }
                if enabled { KeyboardLayout.disable(KeyboardLayout.us) }
            }
        }
        test.addTeardownBlock(restore)
        defer { restore() }
        try await body()
    }

    /// ⌃⇥ from the composer (`field`: its text view) gives the terminal
    /// strip the keys; returns once it has them. The strip shows its keys
    /// as a hint (“… x close”) only while it is focused, so the hint is the
    /// condition: a key (`e`, `x`, ← →) typed before it shows goes to the
    /// composer instead (seen in about one run of five in the VM). The
    /// strip may still hold the keys from before (after an `x` or a Stop
    /// and Close): the click takes them back and the stale hint must be
    /// gone before ⌃⇥, or the hint seen after it would prove nothing.
    @discardableResult
    func focusTerminalStrip(from field: XCUIElement) async -> Bool {
        let hint = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'x close' OR value CONTAINS 'x close'")).firstMatch
        let stale = hint.exists
        field.click()
        if stale { _ = await holds(within: 3) { !hint.exists } }
        field.typeKey(.tab, modifierFlags: .control)
        if await holds(within: 10, { hint.exists }) { return true }
        let focus = app.descendants(matching: .any).matching(NSPredicate(format: "hasKeyboardFocus == true")).allElementsBoundByIndex
            .map { "\($0.elementType.rawValue)@\(Int($0.frame.minX)),\(Int($0.frame.minY))" }
        XCTFail("⌃⇥ gave the strip no keys: the hint “x close” never showed; the element with keyboard focus: \(focus)")
        return false
    }

    // MARK: The pointer

    /// Opens or closes a finished turn's fold row (`transcript.turnFold`)
    /// with a click in its symbol column (the chevron, 13 pt wide), and
    /// waits for the row to say so; returns whether it is open then. In
    /// the VM only a click there toggles the row: one at its middle, on
    /// its words or in the space beside them leaves it as it was (see
    /// InputItemsUITests.testFoldRowOpensOnClick). Once clicked the row
    /// has the keys: → opens it, ← closes it.
    @discardableResult
    func clickFold(_ row: XCUIElement) async -> Bool {
        let expanded = { (row.value as? String) == "expanded" }
        let was = expanded()
        row.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: 7, dy: row.frame.height / 2)).click()
        _ = await holds(within: 3) { expanded() != was }
        return expanded()
    }

    /// Hovers `element` (the pointer first on `away`) and returns how
    /// many pixels of `watch` (default: the element) changed: a hover
    /// state the accessibility tree does not show, such as a colour. In
    /// the VM `hover()` and a coordinate's `hover()` reached SwiftUI's
    /// `onHover` in the transcript (a code block's Copy, dim to ink: 421
    /// pixels).
    func hoverChange(_ element: XCUIElement, watch: XCUIElement? = nil, away: XCUIElement) async -> Int {
        let watched = watch ?? element
        away.hover()
        let rest = await settled(watched)
        element.hover()
        var changed = 0
        _ = await holds(within: 2) {
            changed = Self.pixelsChanged(rest, watched.screenshot())
            return changed > 0
        }
        return changed
    }

    /// A shot of the element once two in a row are the same (an
    /// animation or a hover state that is going away has ended), at most
    /// after two seconds.
    func settled(_ element: XCUIElement) async -> XCUIScreenshot {
        var last = element.screenshot()
        _ = await holds(within: 2) {
            let next = element.screenshot()
            defer { last = next }
            return Self.pixelsChanged(last, next) == 0
        }
        return last
    }

    /// The scroll wheel over `element`, `points` towards the top (a
    /// negative value towards the end). In the VM `scroll(byDeltaX:
    /// deltaY:)` moved the transcript by exactly that much and counted as
    /// the person's own scroll: the transcript let go of the output and
    /// showed “New output” when more arrived.
    func wheel(_ element: XCUIElement, up points: CGFloat) {
        element.scroll(byDeltaX: 0, deltaY: points)
    }

    /// A wheel that has to take effect: sent again (up to `attempts`
    /// times, each given `within` seconds) until `done` holds. A single
    /// event can be lost in a long run when the VM is busy (the app is
    /// still catching up with the pointer that XCUITest moved onto the
    /// element, or with layout), and nothing says so but the missing
    /// effect: the wheel is not a state to wait for, its effect is. A
    /// repeated wheel does no harm, the views it goes to clamp at their
    /// ends. Returns whether `done` held.
    func wheel(_ element: XCUIElement, byDeltaX dx: CGFloat = 0, deltaY dy: CGFloat = 0,
               attempts: Int = 4, within: TimeInterval = 3, until done: () -> Bool) async -> Bool {
        for _ in 0..<attempts {
            element.scroll(byDeltaX: dx, deltaY: dy)
            if await holds(within: within, done) { return true }
        }
        return false
    }

    /// Waits until `read` gives the same value `samples` times in a row,
    /// 100 ms apart (a scroll position that layout or an animation still
    /// moves is not one to wheel from or to compare with); at most
    /// `timeout` seconds. Returns the last value.
    func stable<V: Equatable>(timeout: TimeInterval = 5, samples: Int = 5, _ read: () -> V) async -> V {
        var last = read()
        var same = 1
        let deadline = Date().addingTimeInterval(timeout)
        while same < samples, Date() < deadline {
            try? await Task.sleep(for: .milliseconds(100))
            let next = read()
            same = next == last ? same + 1 : 1
            last = next
        }
        return last
    }

    // MARK: Pixels

    /// How many pixels of two shots of the same element differ (any colour
    /// channel by more than 24 of 255); -1 when their sizes differ.
    static func pixelsChanged(_ a: XCUIScreenshot, _ b: XCUIScreenshot) -> Int {
        guard let ra = NSBitmapImageRep(data: a.pngRepresentation), let rb = NSBitmapImageRep(data: b.pngRepresentation),
              ra.pixelsWide == rb.pixelsWide, ra.pixelsHigh == rb.pixelsHigh,
              ra.samplesPerPixel == rb.samplesPerPixel, ra.bytesPerRow == rb.bytesPerRow,
              ra.bitsPerSample == 8, rb.bitsPerSample == 8,
              let da = ra.bitmapData, let db = rb.bitmapData else { return -1 }
        let spp = ra.samplesPerPixel, bpr = ra.bytesPerRow
        var n = 0
        for y in 0..<ra.pixelsHigh {
            for x in 0..<ra.pixelsWide {
                let o = y * bpr + x * spp
                for c in 0..<min(spp, 3) where abs(Int(da[o + c]) - Int(db[o + c])) > 24 {
                    n += 1
                    break
                }
            }
        }
        return n
    }
}
