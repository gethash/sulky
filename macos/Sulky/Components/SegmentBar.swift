import AppKit
import SwiftUI

/// A filter of a few choices as one bar: the standard small
/// `NSSegmentedControl`, spanning its row from one surface line to the
/// other. Each segment is as wide as its words (or image), and what is
/// left of the row is shared out equally. When the row is too narrow for
/// the words, a pop-up button as wide as the row that shows the choice in
/// use takes the bar's place (its menu has no keys). The files sidebar's
/// lenses and the left sidebar's inbox filter (TriageSplitsBar) use it.
struct SegmentBar<Value: Hashable>: View {
    struct Segment {
        let value: Value
        /// The segment's words, and the pop-up's item.
        let title: String
        /// Shown in the segment instead of the title (the Search lens's
        /// magnifier with its count).
        var image: NSImage? = nil
        var help = ""
        /// VoiceOver's label for the segment; empty: the title.
        var voice = ""
        /// The pop-up's menu sets the segment apart with a separator.
        var separated = false
        /// The pop-up's menu shows it after the title, quieter (History's
        /// repo pop-up: the repo's branch); the closed pop-up shows the
        /// title alone.
        var detail = ""
    }

    let segments: [Segment]
    @Binding var selection: Value
    /// The bar's name for VoiceOver.
    let label: Text
    var identifier = ""
    /// The pop-up's title from its surface's edge: the rows' text line
    /// less the surface's inset (16 − 8 in the files sidebar, 18 − 10 in
    /// the left one).
    var titleInset = Layout.lensText - Layout.lensSurface

    var body: some View {
        ViewThatFits(in: .horizontal) {
            // ViewThatFits would place the bar at its natural width: the
            // frame hands it the whole row.
            SegmentBarControl.Representable(segments: segments, selection: $selection, identifier: identifier)
                .frame(maxWidth: .infinity)
                .accessibilityLabel(label)
            SegmentPopUp(segments: segments, selection: $selection, identifier: identifier.isEmpty ? "" : identifier + ".menu",
                         titleInset: titleInset)
                .accessibilityLabel(label)
        }
        // SwiftUI hands its control size to the AppKit controls: small.
        .controlSize(.small)
    }
}

/// The segmented control of `SegmentBar`: it knows its natural width (the
/// segments as wide as their words) and stretches to the width it is
/// given by widening every segment by the same amount.
final class SegmentBarControl: NSSegmentedControl {
    /// VoiceOver's label per segment (the count spoken with its word).
    var voices: [String] = []

    /// What the measurements below were taken for: the segments' words
    /// and images, the font and the size (SwiftUI sets the size later).
    private var measuredFor = ""
    private var measuredNatural: CGFloat = 0
    /// Per segment: its width as the control fits it to its content.
    private var fitted: [CGFloat] = []

    /// The width with every segment as wide as its content.
    var natural: CGFloat {
        measure()
        return measuredNatural
    }

    private var signature: String {
        (0..<segmentCount).map { "\(label(forSegment: $0) ?? "")|\(image(forSegment: $0)?.size.width ?? 0)" }.joined(separator: "\u{1}")
            + "|\(font?.pointSize ?? 0)|\(controlSize.rawValue)"
    }

    /// Measures the segments when they or their metrics changed, on a
    /// copy outside any window: in a window the cell's size waits for a
    /// layout pass. A width set with `setWidth` is the segment's whole
    /// width; a fitted segment is its content plus the control's padding,
    /// found from the two sums.
    private func measure() {
        let key = signature
        guard key != measuredFor else { return }
        measuredFor = key
        let n = segmentCount
        let ruler = NSSegmentedControl()
        ruler.controlSize = controlSize
        ruler.font = font
        ruler.segmentDistribution = .fit
        ruler.segmentCount = n
        for i in 0..<n {
            ruler.setLabel(label(forSegment: i) ?? "", forSegment: i)
            ruler.setImage(image(forSegment: i), forSegment: i)
        }
        guard n > 0, let cell = ruler.cell else {
            measuredNatural = 0
            fitted = []
            return
        }
        measuredNatural = ceil(cell.cellSize.width)
        let content = (0..<n).map { contentWidth($0) }
        for i in 0..<n { ruler.setWidth(content[i], forSegment: i) }
        let pad = max(0, (measuredNatural - cell.cellSize.width) / CGFloat(n))
        fitted = content.map { $0 + pad }
        for (i, f) in fitted.enumerated() { setWidth(f, forSegment: i) }
        stretch()
        invalidateIntrinsicContentSize()
    }

    private func contentWidth(_ i: Int) -> CGFloat {
        if let image = image(forSegment: i) { return ceil(image.size.width) }
        let words = label(forSegment: i) ?? ""
        return ceil((words as NSString).size(withAttributes: [.font: font ?? .systemFont(ofSize: NSFont.smallSystemFontSize)]).width)
    }

    /// Every segment gets an equal share of the width beyond the natural
    /// one, so the bar meets both surface lines. It compares with the
    /// segments' widths as they stand, not with the width it last
    /// stretched to: a bar made anew when its section comes back (History
    /// after Changes → All → Changes) can have its widths reset after the
    /// first stretch, and then sat at its natural width, centred.
    func stretch() {
        measure()
        let width = bounds.width
        guard width > 0, fitted.count == segmentCount, !fitted.isEmpty else { return }
        let share = max(0, width - measuredNatural) / CGFloat(fitted.count)
        for (i, f) in fitted.enumerated() where abs(self.width(forSegment: i) - (f + share)) > 0.5 {
            setWidth(f + share, forSegment: i)
        }
    }

    override func layout() {
        super.layout()
        stretch()
    }

    /// SwiftUI sizes the view without asking it to lay out.
    override func setFrameSize(_ newSize: NSSize) {
        super.setFrameSize(newSize)
        stretch()
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        stretch()
    }

    override class var cellClass: AnyClass? {
        get { Cell.self }
        set {}
    }

    /// The segments speak their own labels: “Approve, 3 items”. VoiceOver
    /// finds them under the cell, which makes them anew when asked.
    final class Cell: NSSegmentedCell {
        override func accessibilityChildren() -> [Any]? {
            let kids = super.accessibilityChildren()
            guard let voices = (controlView as? SegmentBarControl)?.voices else { return kids }
            for (i, kid) in (kids ?? []).enumerated() where voices.indices.contains(i) && !voices[i].isEmpty {
                (kid as? NSAccessibilityElement)?.setAccessibilityLabel(voices[i])
            }
            return kids
        }
    }

    struct Representable<Value: Hashable>: NSViewRepresentable {
        let segments: [SegmentBar<Value>.Segment]
        @Binding var selection: Value
        var identifier = ""

        func makeNSView(context: Context) -> SegmentBarControl {
            let c = SegmentBarControl()
            c.trackingMode = .selectOne
            c.controlSize = .small
            c.font = .systemFont(ofSize: NSFont.systemFontSize(for: .small))
            c.segmentDistribution = .fit
            c.target = context.coordinator
            c.action = #selector(Coordinator.changed(_:))
            if !identifier.isEmpty { c.setAccessibilityIdentifier(identifier) }
            return c
        }

        func updateNSView(_ c: SegmentBarControl, context: Context) {
            context.coordinator.parent = self
            if c.segmentCount != segments.count { c.segmentCount = segments.count }
            for (i, s) in segments.enumerated() {
                let words = s.image == nil ? s.title : ""
                if c.label(forSegment: i) != words { c.setLabel(words, forSegment: i) }
                if !Self.same(c.image(forSegment: i), s.image) { c.setImage(s.image, forSegment: i) }
                let help = s.help.isEmpty ? nil : s.help
                if c.toolTip(forSegment: i) != help { c.setToolTip(help, forSegment: i) }
            }
            c.voices = segments.map { $0.voice.isEmpty ? $0.title : $0.voice }
            c.selectedSegment = segments.firstIndex { $0.value == selection } ?? -1
            // Measures again only when a segment's words changed (the
            // signature); puts the widths back when anything reset them.
            c.stretch()
        }

        /// An image made again for every update (the Search segment's)
        /// is the same while its size and its description are.
        static func same(_ a: NSImage?, _ b: NSImage?) -> Bool {
            guard let a, let b else { return a == nil && b == nil }
            return a === b || (a.size == b.size && a.accessibilityDescription == b.accessibilityDescription && !(a.accessibilityDescription ?? "").isEmpty)
        }

        /// The natural width when asked for the ideal (ViewThatFits), the
        /// whole row when it is at least that wide; the control's own height.
        func sizeThatFits(_ proposal: ProposedViewSize, nsView c: SegmentBarControl, context: Context) -> CGSize? {
            let height = c.intrinsicContentSize.height
            guard let w = proposal.width, w.isFinite else { return CGSize(width: c.natural, height: height) }
            return CGSize(width: max(w, c.natural), height: height)
        }

        func makeCoordinator() -> Coordinator { Coordinator(parent: self) }

        final class Coordinator: NSObject {
            var parent: Representable
            init(parent: Representable) { self.parent = parent }

            @objc func changed(_ c: NSSegmentedControl) {
                guard parent.segments.indices.contains(c.selectedSegment) else { return }
                parent.selection = parent.segments[c.selectedSegment].value
            }
        }
    }
}

/// `SegmentBar`'s narrow form: a small pop-up button as wide as the row
/// (SwiftUI's menu picker keeps its natural width), its text on the
/// row's text line.
struct SegmentPopUp<Value: Hashable>: NSViewRepresentable {
    let segments: [SegmentBar<Value>.Segment]
    @Binding var selection: Value
    var identifier = ""
    /// The title from the button's edge (`SegmentBar.titleInset`).
    var titleInset = Layout.lensText - Layout.lensSurface
    /// An SF Symbol the closed pop-up draws before its title (History's
    /// repo pop-up: a folder); the menu's items have none.
    var symbol = ""

    func makeNSView(context: Context) -> SegmentPopUpButton {
        let b = SegmentPopUpButton(frame: .zero, pullsDown: false)
        b.controlSize = .small
        b.font = .systemFont(ofSize: NSFont.systemFontSize(for: .small))
        b.target = context.coordinator
        b.action = #selector(Coordinator.picked(_:))
        if !identifier.isEmpty { b.setAccessibilityIdentifier(identifier) }
        return b
    }

    func updateNSView(_ b: SegmentPopUpButton, context: Context) {
        context.coordinator.parent = self
        b.titleInset = titleInset
        b.symbol = symbol
        let titles = segments.map { ($0.separated ? "-" : "") + $0.title + "\u{1}" + $0.detail }
        if context.coordinator.titles != titles {
            context.coordinator.titles = titles
            let menu = NSMenu()
            var values: [Value?] = []
            for s in segments {
                if s.separated {
                    menu.addItem(.separator())
                    values.append(nil)
                }
                let item = menu.addItem(withTitle: s.title, action: nil, keyEquivalent: "")
                if !s.detail.isEmpty {
                    // The detail beside the title, quieter, as the snooze
                    // menu's reset times. AppKit makes the attributed
                    // string the item's title too: the closed pop-up finds
                    // the title alone in representedObject.
                    item.representedObject = s.title
                    let font = b.font ?? .menuFont(ofSize: 0)
                    let t = NSMutableAttributedString(string: s.title + "  ", attributes: [.font: font])
                    t.append(NSAttributedString(string: s.detail, attributes: [.font: font, .foregroundColor: NSColor.secondaryLabelColor]))
                    item.attributedTitle = t
                }
                values.append(s.value)
            }
            b.menu = menu
            context.coordinator.values = values
        }
        if let i = context.coordinator.values.firstIndex(of: selection) { b.selectItem(at: i) }
        b.toolTip = segments.first { $0.value == selection }?.help
    }

    /// The row's width; the minimum is what the words need.
    func sizeThatFits(_ proposal: ProposedViewSize, nsView b: SegmentPopUpButton, context: Context) -> CGSize? {
        let ideal = b.intrinsicContentSize
        guard let w = proposal.width, w.isFinite else { return ideal }
        return CGSize(width: max(w, 0), height: ideal.height)
    }

    func makeCoordinator() -> Coordinator { Coordinator(parent: self) }

    final class Coordinator: NSObject {
        var parent: SegmentPopUp
        var titles: [String] = []
        var values: [Value?] = []
        init(parent: SegmentPopUp) { self.parent = parent }

        @objc func picked(_ b: NSPopUpButton) {
            let i = b.indexOfSelectedItem
            guard values.indices.contains(i), let v = values[i] else { return }
            parent.selection = v
        }
    }
}

/// The button of `SegmentPopUp`: AppKit's own pop-up, bezel and arrows,
/// with its title `titleInset` from the edge instead of the cell's own
/// 10 pt. The arrows stay where AppKit draws them: their ink ends 8.5 pt
/// from the edge (its soft edge at 8), as the title's first glyph starts
/// about 0.5 pt after its line.
final class SegmentPopUpButton: NSPopUpButton {
    var titleInset: CGFloat {
        get { (cell as? Cell)?.titleInset ?? 0 }
        set {
            guard let cell = cell as? Cell, cell.titleInset != newValue else { return }
            cell.titleInset = newValue
            needsDisplay = true
        }
    }

    /// The SF Symbol before the title (`SegmentPopUp.symbol`).
    var symbol: String {
        get { (cell as? Cell)?.symbol ?? "" }
        set {
            guard let cell = cell as? Cell, cell.symbol != newValue else { return }
            cell.symbol = newValue
            invalidateIntrinsicContentSize()
            needsDisplay = true
        }
    }

    override class var cellClass: AnyClass? {
        get { Cell.self }
        set {}
    }

    final class Cell: NSPopUpButtonCell {
        var titleInset = Layout.lensText - Layout.lensSurface
        var symbol = ""

        /// The symbol at the title's size, in `color`.
        private func symbolImage(_ color: NSColor) -> NSImage? {
            guard !symbol.isEmpty else { return nil }
            let size = (font ?? .systemFont(ofSize: NSFont.systemFontSize(for: controlSize))).pointSize
            let config = NSImage.SymbolConfiguration(pointSize: size, weight: .regular).applying(.init(paletteColors: [color]))
            return NSImage(systemSymbolName: symbol, accessibilityDescription: nil)?.withSymbolConfiguration(config)
        }

        /// What the symbol takes before the title: its width and a gap.
        private var symbolSpace: CGFloat {
            symbolImage(.controlTextColor).map { $0.size.width + Space.s1 } ?? 0
        }

        /// The title starts `titleInset` from the leading edge (after the
        /// symbol, when there is one), as wide as the cell's own (its
        /// words' width; the cell centres them in a wider rect) and never
        /// past the cell's own trailing end, so a long one still stops
        /// before the arrows.
        override func titleRect(forBounds rect: NSRect) -> NSRect {
            var r = super.titleRect(forBounds: rect)
            let inset = titleInset + symbolSpace
            if userInterfaceLayoutDirection == .rightToLeft {
                let end = rect.maxX - inset
                r.size.width = min(r.width, end - r.minX)
                r.origin.x = end - r.width
            } else {
                let x = rect.minX + inset
                r.size.width = min(r.width, r.maxX - x)
                r.origin.x = x
            }
            return r
        }

        /// Overridden first to be called: on macOS 26 the button draws
        /// through a hosted view of its own that lays out the title itself
        /// and never asks `titleRect`; a cell that overrides a drawing
        /// method draws through the cell (`drawInterior` → `titleRect` →
        /// here), with the same bezel and arrows in every appearance.
        /// An item with a detail shows its title alone here, and the
        /// symbol goes before it in the title's color.
        override func drawTitle(_ title: NSAttributedString, withFrame frame: NSRect, in controlView: NSView) -> NSRect {
            guard title.length > 0 else { return super.drawTitle(title, withFrame: frame, in: controlView) }
            var attrs = title.attributes(at: 0, effectiveRange: nil)
            let color = attrs[.foregroundColor] as? NSColor ?? (isEnabled ? .controlTextColor : .disabledControlTextColor)
            var shown = title
            if let item = selectedItem, item.attributedTitle != nil, let name = item.representedObject as? String {
                attrs[.foregroundColor] = color
                shown = NSAttributedString(string: name, attributes: attrs)
            }
            let rtl = userInterfaceLayoutDirection == .rightToLeft
            var f = frame
            if shown !== title {
                f.size.width = min(frame.width, ceil(shown.size().width))
                if rtl { f.origin.x = frame.maxX - f.width }
            }
            if let image = symbolImage(color) {
                let x = rtl ? f.maxX + Space.s1 : f.minX - Space.s1 - image.size.width
                let r = NSRect(x: x, y: (f.midY - image.size.height / 2).rounded(), width: image.size.width, height: image.size.height)
                image.draw(in: r, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
            }
            return super.drawTitle(shown, withFrame: f, in: controlView)
        }

        /// AppKit opens the menu with the chosen item's title on the
        /// cell's own title, placed from the frame it tracks in rather than
        /// from `titleRect`: that frame moves by as much as the title did.
        /// Drawing keeps the button's bounds.
        override func trackMouse(with event: NSEvent, in cellFrame: NSRect, of controlView: NSView, untilMouseUp flag: Bool) -> Bool {
            let ours = titleRect(forBounds: cellFrame), native = super.titleRect(forBounds: cellFrame)
            let dx = userInterfaceLayoutDirection == .rightToLeft ? ours.maxX - native.maxX : ours.minX - native.minX
            return super.trackMouse(with: event, in: cellFrame.offsetBy(dx: dx, dy: 0), of: controlView, untilMouseUp: flag)
        }
    }
}
