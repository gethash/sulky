import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The outline's jumps in a real, hosted `TranscriptView` (board 316):
/// ⌥⌘↑ / ⌥⌘↓ step between prompts, and a jump to a heading lands that
/// heading, found in the message's text, near the top of the view without a
/// search mark. Serialized: the prompt keys are notifications every hosted
/// transcript hears.
@Suite(.serialized) @MainActor struct TranscriptOutlineJumpTests {
    static let turns = 8

    /// Eight finished turns; each answers with a message of two headings
    /// between long paragraphs, so turns are taller than the view.
    static func entries() -> [Entry] {
        var out: [Entry] = []
        for t in 1...turns {
            let base = t * 100
            out.append(Entry(seq: base, ts: Fixtures.ago(5000 - t * 100), kind: "prompt", text: "Prompt of turn \(t)"))
            let paragraph = String(repeating: "A longer paragraph about rounding per order rather than per line. ", count: 6)
            out.append(Entry(seq: base + 1, ts: Fixtures.ago(4990 - t * 100), kind: "message",
                             text: "# Alpha \(t)\n\n\(paragraph)\n\n\(paragraph)\n\n## Beta \(t)\n\n\(paragraph)\n\n\(paragraph)"))
            out.append(Entry(seq: base + 9, ts: Fixtures.ago(4980 - t * 100), kind: "turn_end", text: "end_turn"))
        }
        return out
    }

    static func outline() -> [OutlineTurn] {
        (1...turns).map { t in
            OutlineTurn(number: t, promptSeq: t * 100, endSeq: t * 100 + 9, startedAt: Fixtures.ago(5000 - t * 100), endedAt: Fixtures.ago(4980 - t * 100),
                        prompt: "Prompt of turn \(t)",
                        headings: [OutlineHeading(seq: t * 100 + 1, level: 1, text: "Alpha \(t)", index: 0),
                                   OutlineHeading(seq: t * 100 + 1, level: 2, text: "Beta \(t)", index: 1)])
        }
    }

    private func host(_ model: AppModel) -> NSWindow {
        let controller = NSHostingController(rootView: TranscriptView().environment(model).frame(width: 820, height: 640))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 820, height: 640), styleMask: [.titled, .resizable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.orderFrontRegardless()
        return window
    }

    /// Lets the run loop and the main actor's tasks (the heading jump waits on
    /// one) run: a synchronous run-loop spin alone never resumes a task.
    private func pump(_ seconds: Double) async {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            spin()
            try? await Task.sleep(for: .milliseconds(10))
        }
    }

    private func spin() {
        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
    }

    private func all<V: NSView>(_ type: V.Type, in v: NSView) -> [V] {
        (v as? V).map { [$0] } ?? [] + v.subviews.flatMap { all(type, in: $0) }
    }

    /// The transcript's scroll view: the tallest document in the window.
    private func scroller(_ window: NSWindow) -> NSScrollView? {
        func scrolls(_ v: NSView) -> [NSScrollView] { v is NSScrollView ? [v as! NSScrollView] : v.subviews.flatMap(scrolls) }
        return window.contentView.flatMap { scrolls($0).max { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) } }
    }

    private func fromTop(_ window: NSWindow) -> CGFloat? {
        guard let s = scroller(window), let doc = s.documentView else { return nil }
        let shown = s.contentView.documentVisibleRect
        return doc.isFlipped ? shown.minY : doc.frame.height - shown.maxY
    }

    /// The distance of the heading `text` from the scroll view's top, as the
    /// outline measures it; nil while it is not laid out.
    private func headingTop(_ text: String, in window: NSWindow) -> CGFloat? {
        guard let root = window.contentView else { return nil }
        for view in all(ProseTextView.self, in: root) {
            guard let storage = view.textStorage else { continue }
            var found: Int?
            storage.enumerateAttribute(.proseHeading, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
                if let n = value as? Int, (storage.string as NSString).substring(with: range).hasPrefix(text) { found = n }
            }
            if let found { return view.headingTop(ordinal: found) }
        }
        return nil
    }

    private func stage(_ entries: [Entry], outline: [OutlineTurn]) -> AppModel {
        let model = AppModel.staged(status: nil, inbox: [])
        model.session.stage(row: Fixtures.row(Fixtures.shop, "cart-tax", Fixtures.session("s6", state: SessionState.awaitingInput, since: Fixtures.ago(40))),
                            entries: entries, outline: outline)
        return model
    }

    @Test func stepsBetweenPrompts() async throws {
        let model = stage(Self.entries(), outline: Self.outline())
        let window = host(model)
        defer { window.close() }
        await pump(0.6)
        NotificationCenter.default.post(name: .transcriptTop, object: nil)
        await pump(0.8)
        let top = try #require(fromTop(window))
        #expect(top < 40, "⌘↑: at the first prompt: \(top)")

        // From turn 1 the next prompt is turn 2's, a screen or more below.
        NotificationCenter.default.post(name: .stepPrompt, object: 1)
        await pump(0.9)
        let second = try #require(fromTop(window))
        #expect(second > 200, "⌥⌘↓ lands on the second prompt: \(second)")
        NotificationCenter.default.post(name: .stepPrompt, object: 1)
        await pump(0.9)
        let third = try #require(fromTop(window))
        #expect(third > second + 200, "and again on the third: \(third) after \(second)")

        // Back: one prompt up, then the first.
        NotificationCenter.default.post(name: .stepPrompt, object: -1)
        await pump(0.9)
        let back = try #require(fromTop(window))
        #expect(abs(back - second) < 40, "⌥⌘↑ returns to the second prompt: \(back) vs \(second)")
        #expect(model.session.revealSeq == nil, "stepping sets no search mark")
    }

    @Test func aHeadingJumpLandsTheHeadingNearTheTop() async throws {
        let model = stage(Self.entries(), outline: Self.outline())
        let window = host(model)
        defer { window.close() }
        await pump(0.6)
        NotificationCenter.default.post(name: .transcriptTop, object: nil)
        await pump(0.8)

        // Turn 5's second heading, far below: the message lands at the top
        // first, then the view moves to the heading inside it.
        model.session.reveal(seq: 501, mark: false, heading: 1)
        await pump(1.6)
        let y = try #require(headingTop("Beta 5", in: window), "the heading is laid out after the jump")
        #expect(y > -2 && y < 40, "the heading stands near the top of the view: \(y)")
        #expect(model.session.revealSeq == nil && model.session.revealMark, "the jump leaves nothing marked")

        // The first heading of an earlier turn: the message's top.
        model.session.reveal(seq: 201, mark: false, heading: 0)
        await pump(1.8)
        let alpha = try #require(headingTop("Alpha 2", in: window))
        #expect(alpha > -2 && alpha < 40, "the message's first heading: \(alpha)")
    }
}
