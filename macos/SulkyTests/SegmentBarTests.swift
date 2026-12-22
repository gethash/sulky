import AppKit
import SwiftUI
import Testing
@testable import Sulky

/// SegmentBar's control: the segments as wide as their words,
/// the row's leftover width shared out equally, each segment spoken with
/// its count.
@MainActor
struct SegmentBarTests {
    private func control(_ labels: [String]) -> SegmentBarControl {
        let c = SegmentBarControl()
        c.controlSize = .small
        c.font = .systemFont(ofSize: NSFont.systemFontSize(for: .small))
        c.segmentDistribution = .fit
        c.segmentCount = labels.count
        for (i, l) in labels.enumerated() { c.setLabel(l, forSegment: i) }
        return c
    }

    @Test func stretchesToTheRowEvenly() {
        let c = control(["All", "Approve 2", "Ask 1", "Review 2"])
        let natural = c.natural
        #expect(natural > 100 && natural < 260, "as wide as the words: \(natural)")
        let fitted = (0..<4).map { c.width(forSegment: $0) }
        // The control's own border lies outside the segments (2–3 pt on
        // macOS 26, none on 27): the whole cell, not the segments' sum,
        // is as wide as the words.
        #expect(abs((c.cell?.cellSize.width ?? 0) - natural) <= 1, "fitted, the bar is its natural width: \(fitted)")
        c.frame = NSRect(x: 0, y: 0, width: natural + 40, height: 22)
        let stretched = (0..<4).map { c.width(forSegment: $0) }
        for i in 0..<4 {
            #expect(abs(stretched[i] - fitted[i] - 10) < 0.5, "segment \(i) gets an equal share: \(fitted[i]) → \(stretched[i])")
        }
        #expect(abs((c.cell?.cellSize.width ?? 0) - (natural + 40)) <= 1, "the bar spans the row")
        #expect(c.natural == natural, "the stretch does not count as natural")
        // New words: measured again.
        c.setLabel("Approve 12", forSegment: 1)
        #expect(c.natural > natural)
    }

    /// In a window, as SwiftUI lays it out in the files sidebar's row: the
    /// bar meets both surface lines (a window's cell measures late, so
    /// the control measures on a copy).
    @Test func spansTheRowInAWindow() throws {
        let segs = ["Changes 6", "Agent 9", "All"].map { SegmentBar<String>.Segment(value: $0, title: $0) }
        let view = SegmentBar(segments: segs, selection: .constant("All"), label: Text(verbatim: "Lens"))
            .padding(.horizontal, Layout.lensSurface)
            .frame(width: 300, height: 40, alignment: .top)
        let host = NSHostingView(rootView: view)
        let rect = NSRect(x: 0, y: 0, width: 300, height: 40)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        defer { window.close() }
        for _ in 0..<6 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
        }
        func find(_ v: NSView) -> SegmentBarControl? {
            if let c = v as? SegmentBarControl { return c }
            return v.subviews.lazy.compactMap(find).first
        }
        let c = try #require(find(host))
        #expect(c.frame.width == 300 - 2 * Layout.lensSurface)
        let widths = (0..<c.segmentCount).map { c.width(forSegment: $0) }
        #expect(abs((c.cell?.cellSize.width ?? 0) - c.frame.width) <= 1, "the segments fill the bar: \(widths)")
    }

    /// The narrow pop-up's title starts on the rows' text line,
    /// 8 from its surface (16 − 8, 18 − 10), not at the cell's own 10 (5
    /// for a title it cuts off); as wide as its words, and a long title
    /// still stops where the cell's would, before the arrows.
    @Test func popUpTitleOnTheTextLine() throws {
        let b = SegmentPopUpButton(frame: NSRect(x: 0, y: 0, width: 184, height: 20), pullsDown: false)
        b.controlSize = .small
        b.font = .systemFont(ofSize: NSFont.systemFontSize(for: .small))
        let titles = ["Changes 6", "Search 1", String(repeating: "Freigeben ", count: 30)]
        b.addItems(withTitles: titles)
        let cell = try #require(b.cell as? SegmentPopUpButton.Cell)
        #expect(b.titleInset == Layout.lensText - Layout.lensSurface)
        let plain = NSPopUpButtonCell(textCell: "", pullsDown: false)
        plain.controlSize = .small
        plain.font = b.font
        plain.addItems(withTitles: titles)
        for i in [0, 2] {
            b.selectItem(at: i)
            plain.selectItem(at: i)
            let r = cell.titleRect(forBounds: b.bounds)
            let native = plain.titleRect(forBounds: b.bounds)
            #expect(r.minX == 8, "item \(i): the title from the edge: \(r)")
            // AppKit's own: 10 for a short title, 5 for one it cuts off.
            #expect(native.minX != r.minX, "item \(i): AppKit's own inset differs: \(native)")
            #expect(r.width == min(native.width, native.maxX - 8), "item \(i): the words' width, before the arrows: \(r) vs \(native)")
        }
        b.titleInset = 5
        #expect(cell.titleRect(forBounds: b.bounds).minX == 5)
    }

    /// In a window, too narrow for the segments: SegmentBar shows the
    /// pop-up from one surface line to the other, its title on the text
    /// line 16 from the column's edge.
    @Test func popUpInAWindow() throws {
        let segs = ["Changes 6", "Agent 9", "All", "Search 1"].map { SegmentBar<String>.Segment(value: $0, title: $0) }
        let view = SegmentBar(segments: segs, selection: .constant("Agent 9"), label: Text(verbatim: "Lens"))
            .padding(.horizontal, Layout.lensSurface)
            .frame(width: 160, height: 40, alignment: .top)
        let host = NSHostingView(rootView: view)
        let rect = NSRect(x: 0, y: 0, width: 160, height: 40)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.appearance = NSAppearance(named: .aqua)
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        defer { window.close() }
        for _ in 0..<6 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
        }
        func find(_ v: NSView) -> SegmentPopUpButton? {
            if let b = v as? SegmentPopUpButton { return b }
            return v.subviews.lazy.compactMap(find).first
        }
        let b = try #require(find(host))
        let frame = b.convert(b.bounds, to: host)
        #expect(frame.minX == Layout.lensSurface && frame.maxX == 160 - Layout.lensSurface, "from surface line to surface line: \(frame)")
        let title = try #require(b.cell?.titleRect(forBounds: b.bounds))
        #expect(frame.minX + title.minX == Layout.lensText, "the title on the text line: \(title)")
        #expect(b.titleOfSelectedItem == "Agent 9")
        // And drawn there: AppKit's own drawing on macOS 26 lays the title
        // out itself, at 18.5. The first dark column of the pop-up's middle
        // rows is the A's first ink, half a point after the line.
        let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        let scale = CGFloat(rep.pixelsWide) / host.bounds.width
        let top = host.isFlipped ? frame.minY : host.bounds.height - frame.maxY
        let rows = Int((top + 1) * scale)..<Int((top + frame.height - 1) * scale)
        let ink = (Int(frame.minX * scale)..<Int(frame.midX * scale)).first { x in
            rows.contains { y in (rep.colorAt(x: x, y: y)?.alphaComponent ?? 0) > 0.5 }
        }
        let first = CGFloat(try #require(ink)) / scale
        #expect(first >= Layout.lensText && first <= Layout.lensText + 1, "the title's first ink: \(first)")
    }

    /// History's repo pop-up (board 608): closed, a folder on the text
    /// line and the repo's name after it, without its branch; the menu
    /// names each repo with its branch.
    @Test func popUpWithSymbolAndDetail() throws {
        let segs = [SegmentBar<String>.Segment(value: "/w/web", title: "web", detail: "sulky/checkout-v2"),
                    SegmentBar<String>.Segment(value: "/w/api", title: "api", detail: "sulky/checkout-v2")]
        let view = SegmentPopUp(segments: segs, selection: .constant("/w/web"), symbol: "folder")
            .controlSize(.small)
            .frame(height: 20)
            .padding(.horizontal, Layout.lensSurface)
            .frame(width: 300, height: 40, alignment: .top)
        let host = NSHostingView(rootView: view)
        let rect = NSRect(x: 0, y: 0, width: 300, height: 40)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.appearance = NSAppearance(named: .aqua)
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        defer { window.close() }
        for _ in 0..<6 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
        }
        func find(_ v: NSView) -> SegmentPopUpButton? {
            if let b = v as? SegmentPopUpButton { return b }
            return v.subviews.lazy.compactMap(find).first
        }
        let b = try #require(find(host))
        #expect(b.indexOfSelectedItem == 0)
        #expect(b.itemArray.map { $0.representedObject as? String } == ["web", "api"], "the names the closed pop-up shows")
        #expect(b.itemArray.map { $0.attributedTitle?.string } == ["web  sulky/checkout-v2", "api  sulky/checkout-v2"])
        let frame = b.convert(b.bounds, to: host)
        let title = try #require(b.cell?.titleRect(forBounds: b.bounds))
        #expect(frame.minX + title.minX > Layout.lensText + Space.s1, "the name after the folder: \(title)")

        let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        let scale = CGFloat(rep.pixelsWide) / host.bounds.width
        let top = host.isFlipped ? frame.minY : host.bounds.height - frame.maxY
        let rows = Int((top + 1) * scale)..<Int((top + frame.height - 1) * scale)
        func inked(_ x: Int) -> Bool { rows.contains { y in (rep.colorAt(x: x, y: y)?.alphaComponent ?? 0) > 0.5 } }
        // The folder's first ink on the text line.
        let first = CGFloat(try #require((Int(frame.minX * scale)..<Int(frame.midX * scale)).first(where: inked))) / scale
        #expect(first >= Layout.lensText && first <= Layout.lensText + 1.5, "the folder's first ink: \(first)")
        // Nothing between the name and the arrows: the branch is the menu's.
        let name = NSAttributedString(string: "web", attributes: [.font: b.font as Any]).size().width
        let gap = Int((frame.minX + title.minX + name + Space.s1) * scale)..<Int((frame.maxX - Space.s5) * scale)
        #expect(!gap.contains(where: inked), "the closed pop-up shows the name alone")
    }

    /// All carries no count, so the German splits
    /// fit the left sidebar's default width between its 10 pt lines.
    @Test func germanSplitsFitTheDefaultSidebar() {
        let c = control(["Alle", "Freigeben 3", "Fragen 1", "Prüfen 2"])
        #expect(c.natural <= Layout.sidebarW - 20, "\(c.natural)")
    }

    @Test func segmentsSpeakTheirCounts() throws {
        let c = control(["All", "Approve 2"])
        c.voices = ["All, 6 items", "Approve, 2 items"]
        // VoiceOver: the control, its cell (the radio group), the segments.
        let cell = try #require(c.accessibilityChildren()?.first as? NSSegmentedCell)
        let labels = (cell.accessibilityChildren() ?? []).compactMap { ($0 as? NSAccessibilityElement)?.accessibilityLabel() }
        #expect(labels == ["All, 6 items", "Approve, 2 items"])
    }
}
