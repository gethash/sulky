import AppKit
import Foundation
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

        let view = ProseTextView(usingTextLayoutManager: true)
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

    @Test func layoutMatchesTheTextItReplaces() {
        let words = "First paragraph with enough words that it wraps over more than one line in the column we give it here."
        let width: CGFloat = 300
        let old = NSHostingController(rootView: Text(words)
            .font(.style(.body))
            .lineSpacing(TypeStyle.body.lineSpacing)
            .fixedSize(horizontal: false, vertical: true))
            .sizeThatFits(in: CGSize(width: width, height: 10_000))
        let leaves = MessageProse.leaves(messageBlocks(words))
        let view = ProseTextView(usingTextLayoutManager: true)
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

    @Test func streamingKeepsTheSelection() {
        let view = ProseTextView(usingTextLayoutManager: true)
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
        let view = ProseTextView(usingTextLayoutManager: true)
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
