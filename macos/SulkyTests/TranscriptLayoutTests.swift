import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The transcript asks for its scrolls after the layout pass that
/// measured the geometry, not inside it. The test hosts the real
/// `TranscriptView` in a window and streams into a long running turn while
/// it follows, then at the top where earlier runs wait: the view still
/// follows to the end, and stays where it was let go.
///
/// SwiftUI's own complaints about geometry actions are not read from the
/// log: it prints each once per process, and other suites' views share
/// the process (the run loop this test spins runs them too). Serialized:
/// ⌘↑ is a notification every hosted transcript hears.
@Suite(.serialized) @MainActor struct TranscriptLayoutTests {
    /// A running turn of `count` entries: messages of mixed length (lists,
    /// a table, code) between tool calls, so the lazy stack's estimated
    /// heights differ from the real ones.
    static func turn(_ count: Int) -> [Entry] {
        var entries = [Entry(seq: 1, ts: Fixtures.ago(3000), kind: "prompt", text: "Rework the tax rounding and run every test.")]
        for i in 2...count {
            let ts = Fixtures.ago(3000 - i)
            switch i % 5 {
            case 0:
                entries.append(Entry(seq: i, ts: ts, kind: "tool_call", text: "Read src/cart/file\(i).ts", toolCallId: "t\(i)", toolKind: "read",
                                     files: [Location(path: "src/cart/file\(i).ts")], toolStatus: "completed"))
            case 1:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: """
                Step \(i): the totals per order.

                | order | before | after |
                |---|---|---|
                | \(i) | 10.004 | 10.00 |
                | \(i + 1) | 3.335 | 3.34 |
                """))
            case 2:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: String(repeating: "A longer paragraph about rounding per order rather than per line. ", count: 1 + i % 7)))
            case 3:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: "- one\n- two\n  - nested \(i)\n- three\n\n```\nlet total = \(i)\n```"))
            default:
                entries.append(Entry(seq: i, ts: ts, kind: "tool_call", text: "npm test -- \(i)", toolCallId: "t\(i)", toolKind: "execute",
                                     toolStatus: "completed"))
            }
        }
        return entries
    }

    /// Earlier runs above the shown one, with more to load.
    static func earlierRuns(_ shown: Session, tables: Bool) -> [EarlierRun] {
        (1...4).map { n in
            let s = Fixtures.session("e\(n)", state: SessionState.stopped, since: Fixtures.ago(10_000 * n))
            let entries = turn(40).filter { tables || !$0.text.contains("|---|") }
            return EarlierRun(session: s, next: shown, blocks: TranscriptBlock.blocks(entries), cut: true)
        }
    }

    /// The window around the view, as the gallery's window renderer makes it.
    /// `asleep` says whether the display sleeps; nil asks the real one.
    private func host(_ model: AppModel, jump: Animation = .smooth(duration: 0.3), asleep: Bool? = nil) -> NSWindow {
        let controller = NSHostingController(rootView: TranscriptView().environment(model)
            .environment(\.transcriptJumpAnimation, jump).environment(\.displayAsleep, asleep)
            .frame(width: 820, height: 640))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 820, height: 640), styleMask: [.titled, .resizable],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.orderFrontRegardless()
        return window
    }

    private func pump(_ seconds: Double) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    /// The transcript's scroll view: the tallest document in the window.
    private func scroller(_ window: NSWindow) -> NSScrollView? {
        // The outer ones only: a table's sideways scroll sits inside.
        func all(_ v: NSView) -> [NSScrollView] {
            if let s = v as? NSScrollView { return [s] }
            return v.subviews.flatMap(all)
        }
        return window.contentView.flatMap { all($0).max { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) } }
    }

    /// How far the end lies below what shows, and how far the top above it.
    private func place(_ window: NSWindow) -> (toEnd: CGFloat, fromTop: CGFloat)? {
        guard let s = scroller(window), let doc = s.documentView else { return nil }
        let shown = s.contentView.documentVisibleRect
        return doc.isFlipped ? (doc.frame.height - shown.maxY, shown.minY) : (shown.minY, doc.frame.height - shown.maxY)
    }

    @Test func streamingFollowsAndLetGoHolds() throws {
        try streamThenTop(jump: .smooth(duration: 0.3), asleep: nil)
    }

    /// The display sleeps: no animation moves, so an animated ⌘↑ never
    /// left the end (the runs with the display off failed so, at toEnd
    /// 221, fromTop 86609). The animation here never arrives either, as on
    /// a sleeping display; the jump does not wait for it.
    @Test func letGoLandsWhileTheDisplaySleeps() throws {
        try streamThenTop(jump: .linear(duration: 10_000), asleep: true)
    }

    private func streamThenTop(jump: Animation, asleep: Bool?) throws {
        let session = Fixtures.cartTax
        let row = Fixtures.row(Fixtures.shop, "cart-tax", session)
        let model = AppModel.staged(status: nil, inbox: [])
        var entries = Self.turn(300)
        model.session.stage(row: row, entries: entries)
        model.session.stage(earlierRuns: Self.earlierRuns(session, tables: true), more: true)
        let window = host(model, jump: jump, asleep: asleep)
        defer { window.close() }
        pump(0.5)

        // Following at the end while a message streams in.
        var seq = entries.count + 1
        entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "message", text: "Streaming"))
        for i in 0..<120 {
            entries[entries.count - 1].text += i % 9 == 0 ? "\n\n- item \(i)\n" : " word \(i)"
            if i % 30 == 29 {
                seq += 1
                entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "tool_call", text: "npm test", toolCallId: "s\(seq)", toolKind: "execute",
                                     toolStatus: "in_progress"))
                seq += 1
                entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "message", text: "More"))
            }
            model.session.stage(row: row, entries: entries)
            pump(1.0 / 60)
        }
        pump(0.5)
        let following = try #require(place(window))
        #expect(following.toEnd < CGFloat(TranscriptFollow.endSlack), "the view follows the output to its end: \(following)")

        // At the top (⌘↑ lets go), while it streams on.
        NotificationCenter.default.post(name: .transcriptTop, object: nil)
        pump(0.8)
        for i in 0..<120 {
            entries[entries.count - 1].text += " more \(i)"
            model.session.stage(row: row, entries: entries)
            pump(1.0 / 60)
        }
        pump(0.5)
        let atTop = try #require(place(window))
        #expect(atTop.fromTop < 200, "the view let go stays at the top: \(atTop)")
    }
}
