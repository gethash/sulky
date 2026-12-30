import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// A message's prose as one selectable text: its leaves placed as the
/// block stack placed them, its attributes, plain-text copy, and a layout
/// within a point of the SwiftUI Text it replaces.
@MainActor struct MessageProseTests {
    private func words(_ l: ProseLeaf) -> String {
        switch l.content {
        case .text(let a), .heading(_, let a): String(a.characters)
        case .block: "<block>"
        }
    }

    @Test func leavesKeepTheStacksPlaces() {
        let text = """
        Intro

        ## Head

        - one
        - two
          - nested

        1. first

        - [x] done

        > quoted

        ```
        code
        ```

        after
        """
        let leaves = MessageProse.leaves(messageBlocks(text))
        #expect(leaves.map(words) == ["Intro", "Head", "one", "two", "nested", "first", "done", "quoted", "<block>", "after"])
        #expect(leaves.map(\.gap) == [0, 14, 6, 2, 2, 8, 8, 8, 10, 10])
        #expect(leaves.map(\.indent) == [0, 0, 20, 20, 40, 20, 20, 12, 0, 0])
        #expect(leaves[2].markers == [.init(marker: .bullet(nested: false), x: 0)])
        #expect(leaves[4].markers == [.init(marker: .bullet(nested: true), x: 20)])
        #expect(leaves[5].markers == [.init(marker: .number("1."), x: 0)])
        #expect(leaves[6].markers == [.init(marker: .task(checked: true), x: 0)])
        // A done task and a quote are dim; only the quote has a bar.
        #expect(leaves.map(\.dim) == [false, false, false, false, false, false, true, true, false, false])
        #expect(leaves[7].quotes == [0])
        #expect(leaves.filter { !$0.quotes.isEmpty }.count == 1)
    }

    @Test func codeInAListItemSplitsTheRun() {
        // A fence inside an item: MarkdownBlocks takes a fence indented by
        // up to 3 spaces as a block of its own, so this one is indented 4.
        let text = "- intro\n\n    ```\n    x\n    ```\n- next"
        let segments = MessageProse.segments(MessageProse.leaves(messageBlocks(text)))
        #expect(segments.count == 3)
        guard segments.count == 3, case .block(let code) = segments[1], case .prose(let after) = segments[2] else {
            Issue.record("segments: \(segments)")
            return
        }
        #expect(code.indent == 20)
        #expect(code.gap == 2)
        #expect(code.markers.isEmpty)
        #expect(after.map(\.markers) == [[.init(marker: .bullet(nested: false), x: 0)]])
    }

    @Test func barsRunThroughTheGapOnlyInsideOneQuote() {
        let inQuote = MessageProse.segments(MessageProse.leaves(messageBlocks("> a\n>\n> ```\n> x\n> ```")))
        #expect(inQuote.count == 2)
        #expect(MessageProse.barsAcross(inQuote[0], inQuote[1]) == [0])
        let after = MessageProse.segments(MessageProse.leaves(messageBlocks("> a\n\n```\nx\n```")))
        #expect(MessageProse.barsAcross(after[0], after[1]).isEmpty)
    }

    @Test func attributesFollowTheInlineMarkdown() {
        let leaves = MessageProse.leaves(messageBlocks("**bold** `code` [link](https://example.com) plain"))
        let s = ProseStyle.attributed(leaves, marks: ["plain"])
        let ns = s.string as NSString
        func attr(_ key: NSAttributedString.Key, _ word: String) -> Any? {
            s.attribute(key, at: ns.range(of: word).location, effectiveRange: nil)
        }
        #expect((attr(.font, "bold") as? NSFont).map { NSFontManager.shared.traits(of: $0).contains(.boldFontMask) } == true)
        #expect((attr(.font, "code") as? NSFont)?.isFixedPitch == true)
        #expect((attr(.link, "link") as? URL)?.absoluteString == "https://example.com")
        #expect(attr(.underlineStyle, "plain") as? Int == NSUnderlineStyle.single.rawValue)
        #expect(attr(.underlineStyle, "bold") == nil)
    }

    @Test func listsHangOnTabStops() {
        let leaves = MessageProse.leaves(messageBlocks("- a long item\n- b"))
        let s = ProseStyle.attributed(leaves, marks: [])
        #expect(s.string == "•\ta long item\n•\tb")
        let ps = s.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle
        #expect(ps?.firstLineHeadIndent == 0)
        #expect(ps?.headIndent == 20)
        #expect(ps?.tabStops.map(\.location) == [20])
        #expect(ps?.minimumLineHeight == 18 && ps?.maximumLineHeight == 18)
        // The items' 2 pt is the space a line has above its glyphs.
        let second = s.attribute(.paragraphStyle, at: (s.string as NSString).range(of: "b").location, effectiveRange: nil) as? NSParagraphStyle
        #expect(second?.paragraphSpacingBefore == 0)
    }

    @Test func copyIsPlainText() {
        let tasks = ProseStyle.attributed(MessageProse.leaves(messageBlocks("- [ ] open\n- [x] done")), marks: [])
        #expect(MessageProse.plain(tasks) == "[ ]\topen\n[x]\tdone")
        // A line break inside a paragraph stays in it, and copies as one.
        let soft = ProseStyle.attributed(MessageProse.leaves(messageBlocks("line one\nline two")), marks: [])
        #expect(!soft.string.contains("\n"))
        #expect(MessageProse.plain(soft) == "line one\nline two")

        let view = ProseTextView.make()
        view.show(ProseStyle.attributed(MessageProse.leaves(messageBlocks("First paragraph.\n\n- item")), marks: []))
        view.selectAll(nil)
        view.copy(nil)
        #expect(AppRuntime.pasteboard.string(forType: .string) == "First paragraph.\n•\titem")
    }

    /// Copy Link selects the link and asks the view for URL types only
    /// (#24). The menu writes to the general pasteboard; the test asks for
    /// the same types on the test pasteboard.
    @Test func copyLinkWritesTheURL() throws {
        let view = ProseTextView(usingTextLayoutManager: true)
        view.show(ProseStyle.attributed(MessageProse.leaves(messageBlocks("see [example](https://example.com/x) here")), marks: []))
        let storage = try #require(view.textStorage)
        var link = NSRange(location: NSNotFound, length: 0)
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            if value != nil { link = range }
        }
        #expect(link.location != NSNotFound)
        view.setSelectedRange(link)
        let pb = AppRuntime.pasteboard
        #expect(view.writeSelection(to: pb, types: [.URL, NSPasteboard.PasteboardType("WebURLsWithTitlesPboardType")]))
        #expect(pb.string(forType: .URL) == "https://example.com/x")
    }

    /// With the daemon on another machine (board 301): a path outside the
    /// workspace is no link and its tooltip says why; one inside stays a
    /// link (it opens the file tab), as does a web link; locally all stay.
    @Test func aPathOnTheDaemonsMachineIsInert() {
        let text = "see [notes](/home/berk/notes/a.md), [tax](/home/berk/w/shop/tax.ts) and [web](https://example.com)"
        let leaves = MessageProse.leaves(messageBlocks(text))
        func links(_ s: NSAttributedString) -> [String] {
            var out: [String] = []
            s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
                if let u = v as? URL { out.append(u.absoluteString) }
            }
            return out
        }
        let remote = ProseStyle.attributed(leaves, marks: [], files: DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop"]))
        #expect(links(remote) == ["/home/berk/w/shop/tax.ts", "https://example.com"])
        let notes = (remote.string as NSString).range(of: "notes")
        let tip = remote.attribute(.toolTip, at: notes.location, effectiveRange: nil) as? String
        #expect(tip?.contains("devbox") == true)
        #expect(links(ProseStyle.attributed(leaves, marks: [])).count == 3)
    }

    @Test func layoutMatchesTheTextItReplaces() {
        let words = "First paragraph with enough words that it wraps over more than one line in the column we give it here."
        let width: CGFloat = 300
        let old = NSHostingController(rootView: Text(words)
            .font(.style(.body))
            .lineSpacing(TypeStyle.body.lineSpacing)
            .fixedSize(horizontal: false, vertical: true))
            .sizeThatFits(in: CGSize(width: width, height: 10_000))
        let leaves = MessageProse.leaves(messageBlocks(words))
        let view = ProseTextView.make()
        view.show(ProseStyle.attributed(leaves, marks: []))
        let new = view.fit(width: width)
        // The run stands `lead` higher; its lines keep the board's 18 pt,
        // where the Text's came out a little taller (≤ 1 pt per line).
        let shown = new.height - ProseStyle.lead(leaves)
        #expect(shown <= old.height && old.height - shown <= 2, "TextKit \(shown), SwiftUI \(old.height)")
        #expect(ProseStyle.firstBaseline(leaves) - ProseStyle.lead(leaves) == ceil(NSFont.systemFont(ofSize: 13).ascender))
        #expect(new.width == width)
        // Measured again at the same width, the same.
        #expect(view.fit(width: width) == new)
        // The ideal size keeps the words on one line.
        #expect(view.fit(width: nil).height < new.height)
    }

    @Test func runsOnTextKit1() {
        // TextKit 2 resized its view to its layout estimate (issue #22).
        let view = ProseTextView.make()
        #expect(view.textLayoutManager == nil)
        #expect(view.layoutManager != nil)
    }

    @Test func streamingKeepsTheSelection() {
        let view = ProseTextView.make()
        view.show(ProseStyle.attributed(MessageProse.leaves(messageBlocks("Hello world")), marks: []))
        view.setSelectedRange(NSRange(location: 0, length: 5))
        view.show(ProseStyle.attributed(MessageProse.leaves(messageBlocks("Hello world, and more")), marks: []))
        #expect(view.selectedRange() == NSRange(location: 0, length: 5))
    }

    @Test func selectionAcrossMessagesCopiesInOrder() {
        let sel = ProseSelection()
        sel.update([.init(entry: 1, text: "First para.\n\n```\ncode\n```\n\nAfter code."),
                    .init(entry: 5, text: "Second message.")])
        let a = ProseSelection.Point(key: ProseKey(entry: 1, segment: 0), offset: 6)
        let b = ProseSelection.Point(key: ProseKey(entry: 5, segment: 0), offset: 6)
        sel.begin(a)
        #expect(sel.isEmpty)
        sel.extend(b)
        #expect(sel.text == "para.\n\ncode\n\nAfter code.\n\nSecond")
        #expect(sel.covers(ProseKey(entry: 1, segment: 1)))
        #expect(sel.selected(ProseKey(entry: 1, segment: 0), length: 11) == NSRange(location: 6, length: 5))
        #expect(sel.selected(ProseKey(entry: 1, segment: 2), length: 11) == NSRange(location: 0, length: 11))
        #expect(sel.selected(ProseKey(entry: 5, segment: 0), length: 15) == NSRange(location: 0, length: 6))
        // Dragged upwards: the same.
        sel.begin(b)
        sel.extend(a)
        #expect(sel.text == "para.\n\ncode\n\nAfter code.\n\nSecond")
        // Within one run, a block after it stays out.
        sel.begin(ProseSelection.Point(key: ProseKey(entry: 1, segment: 0), offset: 0))
        sel.extend(ProseSelection.Point(key: ProseKey(entry: 1, segment: 0), offset: 5))
        #expect(sel.text == "First")
        #expect(!sel.covers(ProseKey(entry: 1, segment: 1)))
        sel.clear()
        #expect(sel.isEmpty && sel.text.isEmpty)
    }

    @Test func copyTracksFoldingAndStreamingWithoutNeedingViews() {
        let sel = ProseSelection()
        let first = ProseSelection.Message(entry: 1, text: "🌱 start")
        let table = ProseSelection.Message(entry: 2, text: "| A | B |\n| --- | --- |\n| 1 | **2** |")
        var last = ProseSelection.Message(entry: 3, text: "end", streaming: true)
        sel.update([first, table, last])
        sel.begin(.init(key: .init(entry: 1, segment: 0), offset: 3))
        sel.extend(.init(key: .init(entry: 3, segment: 0), offset: 3))
        sel.end()
        #expect(sel.text == "start\n\nA\tB\n1\t2\n\nend")
        last.text += " of the answer"
        sel.update([first, last])
        #expect(sel.text == "start\n\nend")
    }

    @Test func aViewDrawsItsPartAndCopiesTheWhole() {
        let sel = ProseSelection()
        let text = "Hello world"
        let leaves = MessageProse.leaves(messageBlocks(text))
        sel.update([.init(entry: 2, text: text), .init(entry: 3, text: "Next one")])
        let view = ProseTextView.make()
        view.show(ProseStyle.attributed(leaves, marks: []))
        view.join((sel, ProseKey(entry: 2, segment: 0)))
        sel.begin(.init(key: ProseKey(entry: 2, segment: 0), offset: 6))
        sel.extend(.init(key: ProseKey(entry: 3, segment: 0), offset: 4))
        view.copy(nil)
        #expect(AppRuntime.pasteboard.string(forType: .string) == "world\n\nNext")
        // Scrolling the view away keeps the selection. Folding it away clears it.
        view.join(nil)
        #expect(sel.text == "world\n\nNext")
        sel.update([.init(entry: 3, text: "Next one")])
        #expect(sel.isEmpty)
    }
}

// MARK: - The frame SwiftUI gives

/// The transcript's rows, switched and scrolled as a person would.
@Observable @MainActor private final class Rows {
    var session = "A"
    var count = 6
    var position = ScrollPosition(edge: .bottom)
}

/// A prose text keeps the frame SwiftUI gives it. On TextKit 2 the text
/// view resized itself to its layout estimate behind SwiftUI's back: a
/// long plan opened with a gap above it, and a message stood beside its
/// row, blank, until an update measured it again (issue #22).
extension MessageProseTests {
    private struct Hosted {
        let window: NSWindow
        let host: NSView

        /// Lets SwiftUI and AppKit settle: layout runs, then a turn of
        /// the run loop for what that layout scheduled.
        func settle() {
            for _ in 0..<10 {
                host.layoutSubtreeIfNeeded()
                window.displayIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.02))
            }
        }

        func resize(width: CGFloat) {
            var f = window.frame
            f.size.width = width
            window.setFrame(f, display: true)
            host.frame = NSRect(origin: .zero, size: window.contentRect(forFrameRect: f).size)
        }

        var proseViews: [ProseTextView] {
            func all(_ v: NSView) -> [ProseTextView] {
                ((v as? ProseTextView).map { [$0] } ?? []) + v.subviews.flatMap(all)
            }
            return all(host)
        }
    }

    private func host(_ view: some View, width: CGFloat, height: CGFloat) -> Hosted {
        let host = NSHostingView(rootView: view)
        let rect = NSRect(x: 0, y: 0, width: width, height: height)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        let hosted = Hosted(window: window, host: host)
        hosted.settle()
        return hosted
    }

    private func paragraphs(_ name: String, _ n: Int) -> String {
        (0..<n).map { "\(name) paragraph \($0): " + String(repeating: "Lorem ipsum dolor sit amet, consectetur adipiscing elit. ", count: 3) }
            .joined(separator: "\n\n")
    }

    /// Where each prose view in the window stands against the slot SwiftUI
    /// made for it; empty when every one fills its slot.
    private func offSlot(_ h: Hosted) -> [String] {
        h.proseViews.compactMap { v in
            guard v.window != nil, let slot = v.superview else { return nil }
            if abs(v.frame.height - slot.bounds.height) <= 1, abs(v.frame.minY) <= 1 { return nil }
            return "frame y \(v.frame.minY) h \(v.frame.height) in a slot \(slot.bounds.height) high"
        }
    }

    @Test func aLongRunKeepsTheFrameSwiftUIGivesIt() {
        // The Plan window's body: one run several thousand points high.
        let text = paragraphs("plan", 130)
        let leaves = MessageProse.leaves(messageBlocks(text))
        let h = host(ScrollView {
            MessageBody(blocks: messageBlocks(text))
                .frame(maxWidth: 640, alignment: .leading)
                .padding(.top, 24)
                .frame(maxWidth: .infinity)
        }, width: 955, height: 700)
        defer { h.window.close() }
        let views = h.proseViews
        #expect(views.count == 1)
        guard let v = views.first, let doc = v.enclosingScrollView?.documentView else {
            Issue.record("no prose view in a scroll view")
            return
        }
        #expect(offSlot(h).isEmpty, "\(offSlot(h))")
        let top = doc.convert(v.bounds, from: v).minY
        #expect(abs(top - (24 - ProseStyle.lead(leaves))) <= 2, "the text starts at \(top)")
    }

    @Test func messagesKeepTheirSlotAcrossAResize() {
        let rows = Rows()
        let sizes = [2, 8, 40, 90]
        let h = host(ScrollView {
            LazyVStack(alignment: .leading, spacing: 14) {
                ForEach(0..<rows.count, id: \.self) { i in
                    Group {
                        if i % 2 == 0 {
                            Text(verbatim: "tool row \(rows.session)\(i)")
                        } else {
                            // The message row: a dot on the spine, the body at most 660 wide.
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Circle().frame(width: 5, height: 5)
                                VStack(alignment: .leading, spacing: 8) {
                                    MessageBody(blocks: messageBlocks(paragraphs("\(rows.session)\(i)", sizes[(i / 2) % 4])))
                                        .frame(maxWidth: 660, alignment: .leading)
                                }
                            }
                        }
                    }
                    .id("\(rows.session)-\(i)")
                }
            }
            .padding()
            .scrollTargetLayout()
        }
        .defaultScrollAnchor(.top, for: .alignment)
        .defaultScrollAnchor(.bottom, for: .initialOffset)
        .scrollPosition(Binding(get: { rows.position }, set: { rows.position = $0 })),
        width: 800, height: 600)
        defer { h.window.close() }
        // Another, longer session, opened at its end, then read upwards.
        rows.session = "B"
        rows.count = 40
        rows.position.scrollTo(edge: .bottom)
        h.settle()
        for id in ["B-21", "B-5"] {
            rows.position.scrollTo(id: id, anchor: .top)
            h.settle()
            #expect(offSlot(h).isEmpty, "at \(id): \(offSlot(h))")
        }
        h.resize(width: 700)
        h.settle()
        #expect(!h.proseViews.filter { $0.window != nil }.isEmpty)
        #expect(offSlot(h).isEmpty, "after a resize: \(offSlot(h))")
    }
}
