import AppKit
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The composer's text field in a window, laid out by SwiftUI as the
/// session view places it: it spans the field, grows with its lines
/// (wrapped ones too) up to `ComposerTextField.maxLines`, then scrolls
/// with the caret in sight.
@MainActor
struct ComposerFieldTests {
    private struct Hosted {
        let window: NSWindow
        let host: NSView
        let scroll: NSScrollView
        let text: ComposerNSTextView

        /// Lets SwiftUI and AppKit settle (state set from AppKit lands a
        /// turn of the run loop later).
        func settle() {
            for _ in 0..<8 {
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.02))
            }
        }

        /// Settles until `done` holds or two seconds pass: the field
        /// follows a new width a run loop turn after the text view, and a
        /// slow runner needs more turns than `settle()` gives.
        func settle(until done: () -> Bool) {
            let deadline = Date().addingTimeInterval(2)
            while !done(), Date() < deadline { settle() }
        }

        func type(_ s: String) {
            text.insertText(s, replacementRange: text.selectedRange())
            settle()
        }

        func resize(width: CGFloat) {
            var f = window.frame
            f.size.width = width
            window.setFrame(f, display: true)
            host.frame = NSRect(origin: .zero, size: f.size)
            settle()
        }

        var line: CGFloat { text.layoutManager?.defaultLineHeight(for: text.font ?? .systemFont(ofSize: 13)) ?? 16 }
        /// The field's height for `n` lines of plain text.
        func height(lines n: Int) -> CGFloat { ceil(line * CGFloat(n) + text.textContainerInset.height * 2) }
    }

    /// Composer.swift's `ComposerField` as the session view stacks it: a
    /// leading VStack in padding, in a flexible column beside an HStack
    /// sibling (the stacks probe their children with 0 and ∞).
    private struct Field: View {
        let c: ComposerModel
        let shell: Bool

        var body: some View {
            HStack(spacing: 0) {
                VStack(spacing: 0) {
                    Color.clear.frame(maxHeight: .infinity)
                    VStack(alignment: .leading, spacing: 6) {
                        Text(verbatim: "chips")
                        ComposerTextField(composer: c, placeholder: "Message", editable: true, shell: shell, vim: false,
                                          revision: c.revision, focusToken: c.focusToken, popover: c.popover) { _ in }
                        Text(verbatim: "status")
                    }
                    .padding(.vertical, 10)
                    .padding(.horizontal, 14)
                    .padding(.horizontal, 24)
                }
                .frame(maxWidth: .infinity)
            }
        }
    }

    private func hosted(width: CGFloat = 640, shell: Bool = false, text: String = "") throws -> Hosted {
        let c = ComposerModel(ref: "shop/x", app: nil)
        if !text.isEmpty { c.setDraft(text) }
        let host = NSHostingView(rootView: Field(c: c, shell: shell))
        let rect = NSRect(x: 0, y: 0, width: width, height: 500)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        func find(_ v: NSView) -> NSScrollView? {
            if let s = v as? NSScrollView, s.documentView is ComposerNSTextView { return s }
            return v.subviews.lazy.compactMap(find).first
        }
        var scroll: NSScrollView?
        for _ in 0..<8 where scroll == nil {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
            scroll = find(host)
        }
        let s = try #require(scroll)
        let tv = try #require(s.documentView as? ComposerNSTextView)
        let h = Hosted(window: window, host: host, scroll: s, text: tv)
        h.settle()
        window.makeFirstResponder(tv)
        tv.setSelectedRange(NSRange(location: (tv.string as NSString).length, length: 0))
        return h
    }

    /// (a) The field and its text span the composer, wrapping at its edge.
    @Test func spansTheField() throws {
        let h = try hosted()
        defer { h.window.close() }
        let inner: CGFloat = 640 - 2 * 24 - 2 * 14
        #expect(abs(h.scroll.frame.width - inner) <= 1, "the field spans the composer: \(h.scroll.frame.width) of \(inner)")
        #expect(abs(h.text.frame.width - h.scroll.contentSize.width) <= 1, "the text spans the field: \(h.text.frame.width) of \(h.scroll.contentSize.width)")
        let container = try #require(h.text.textContainer)
        #expect(abs(container.size.width - h.text.frame.width) <= 1, "the text wraps at the field's edge: \(container.size.width) of \(h.text.frame.width)")
        #expect(abs(h.scroll.frame.height - h.height(lines: 1)) <= 1, "one line when empty: \(h.scroll.frame.height)")
        // Narrower: the text follows.
        h.resize(width: 420)
        #expect(abs(h.scroll.frame.width - (420 - 2 * 24 - 2 * 14)) <= 1, "narrower, still the field's width: \(h.scroll.frame.width)")
        #expect(abs(container.size.width - h.text.frame.width) <= 1 && abs(h.text.frame.width - h.scroll.contentSize.width) <= 1,
                "narrower, the text wraps at the edge: \(container.size.width), \(h.text.frame.width), \(h.scroll.contentSize.width)")
    }

    /// (b) Typed lines grow the field, up to six; then it scrolls with
    /// the caret in sight.
    @Test func growsWithItsLinesThenScrolls() throws {
        let h = try hosted()
        defer { h.window.close() }
        let one = h.scroll.frame.height
        #expect(abs(one - h.height(lines: 1)) <= 1, "one line: \(one)")
        h.type("first")
        h.text.insertNewlineIgnoringFieldEditor(nil)
        h.type("second")
        #expect(abs(h.scroll.frame.height - h.height(lines: 2)) <= 1, "two lines: \(h.scroll.frame.height), one was \(one)")
        #expect(h.scroll.contentView.bounds.origin.y == 0, "both lines in sight, from the top")
        #expect(!h.scroll.hasVerticalScroller || h.scroll.verticalScroller?.isHidden != false, "no scroller while it fits")
        h.type("\nthree\nfour\nfive\nsix\nseven")
        let six = h.height(lines: Int(ComposerTextField.maxLines))
        #expect(abs(h.scroll.frame.height - six) <= 1, "stops at six lines: \(h.scroll.frame.height) for \(six)")
        #expect(h.scroll.hasVerticalScroller, "a scroller once it scrolls")
        #expect(h.text.frame.height > h.scroll.contentSize.height, "the text runs past the field")
        let caret = try #require(caretRect(h))
        #expect(h.scroll.contentView.documentVisibleRect.contains(caret), "the caret's line in sight: \(caret) in \(h.scroll.contentView.documentVisibleRect)")
        // Lines removed: the field shrinks back and shows from the top.
        h.text.selectAll(nil)
        h.type("one line again")
        #expect(abs(h.scroll.frame.height - h.height(lines: 1)) <= 1, "back to one line: \(h.scroll.frame.height)")
        #expect(h.scroll.contentView.bounds.origin.y == 0)
    }

    /// A long line without a newline wraps, and the wrapped lines count;
    /// a narrower window wraps it into more.
    @Test func wrappedLinesCount() throws {
        let h = try hosted()
        defer { h.window.close() }
        // With a mouse (CI's runner) macOS asks for legacy scrollers, which
        // would take the text's width once it scrolls.
        h.scroll.scrollerStyle = .legacy
        #expect(h.scroll.scrollerStyle == .overlay, "the scroller never takes the text's width")
        h.type(String(repeating: "lorem ipsum dolor ", count: 14))
        let lines = Int((h.text.layoutManager.map { usedLines($0, h.text) }) ?? 0)
        #expect(lines >= 2 && lines <= 6, "wraps into a few lines: \(lines)")
        #expect(abs(h.scroll.frame.height - h.height(lines: lines)) <= 1, "\(lines) wrapped lines: \(h.scroll.frame.height)")
        h.resize(width: 420)
        func wrapped() -> Int { Int((h.text.layoutManager.map { usedLines($0, h.text) }) ?? 0) }
        h.settle { wrapped() > lines && abs(h.scroll.frame.height - h.height(lines: min(wrapped(), 6))) <= 1 }
        let narrow = wrapped()
        #expect(narrow > lines, "narrower: more lines (\(lines) → \(narrow))")
        #expect(abs(h.scroll.frame.height - h.height(lines: min(narrow, 6))) <= 1, "narrower: \(h.scroll.frame.height) for \(narrow) lines")
    }

    /// `!` mode sets SF Mono 12: its own line height.
    @Test func shellModeLines() throws {
        let h = try hosted(shell: true, text: "!ls")
        defer { h.window.close() }
        #expect(h.text.font?.isFixedPitch == true)
        h.text.setSelectedRange(NSRange(location: 3, length: 0))
        h.type("\n-la\n-h")
        #expect(abs(h.scroll.frame.height - h.height(lines: 3)) <= 1, "three mono lines: \(h.scroll.frame.height) for \(h.height(lines: 3))")
    }

    /// A draft loaded from outside (recall, prefill) sizes the field too.
    @Test func loadedDraftSizes() throws {
        let h = try hosted(text: "a\nb\nc")
        defer { h.window.close() }
        #expect(abs(h.scroll.frame.height - h.height(lines: 3)) <= 1, "a draft of three lines at the start: \(h.scroll.frame.height)")
        let c = try #require((h.text.delegate as? ComposerTextRepresentable.Coordinator)?.composer)
        c.setDraft("one\ntwo")
        h.settle()
        #expect(abs(h.scroll.frame.height - h.height(lines: 2)) <= 1, "a draft of two lines loaded later: \(h.scroll.frame.height)")
    }

    private func usedLines(_ layout: NSLayoutManager, _ tv: NSTextView) -> CGFloat {
        guard let container = tv.textContainer else { return 0 }
        layout.ensureLayout(for: container)
        var n: CGFloat = 0
        layout.enumerateLineFragments(forGlyphRange: layout.glyphRange(for: container)) { _, _, _, _, _ in n += 1 }
        return n
    }

    private func caretRect(_ h: Hosted) -> NSRect? {
        guard let layout = h.text.layoutManager, let container = h.text.textContainer else { return nil }
        let loc = h.text.selectedRange().location
        let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: max(0, loc - 1), length: loc > 0 ? 1 : 0), actualCharacterRange: nil)
        var r = layout.boundingRect(forGlyphRange: glyphs, in: container)
        r.origin.y += h.text.textContainerOrigin.y
        return r.insetBy(dx: 0, dy: 1)
    }
}
