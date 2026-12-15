import AppKit
import SulkyKit
import SwiftUI

/// A reference in the text view: one attachment character, drawn as the
/// board's token (SF Mono 12 on `fill-1`), so ⌫ removes it whole and the
/// caret never enters it.
nonisolated final class TokenAttachment: NSTextAttachment {
    let token: ComposerToken

    init(_ token: ComposerToken) {
        self.token = token
        super.init(data: nil, ofType: nil)
        let font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
        let label = token.label as NSString
        let attrs: [NSAttributedString.Key: Any] = [.font: font]
        let w = ceil(label.size(withAttributes: attrs).width) + 10
        let h: CGFloat = 18
        // Drawn when shown, in the view's appearance: the colors follow
        // light and dark.
        image = NSImage(size: NSSize(width: w, height: h), flipped: false) { rect in
            let path = NSBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), xRadius: 4, yRadius: 4)
            (NSColor(named: "fill-1") ?? .quaternaryLabelColor).setFill()
            path.fill()
            let ink = NSColor(named: "ink") ?? .labelColor
            label.draw(at: NSPoint(x: 5, y: (h - font.ascender + font.descender) / 2 - font.descender - 0.5), withAttributes: [.font: font, .foregroundColor: ink])
            return true
        }
        bounds = CGRect(x: 0, y: -4, width: w, height: h)
    }

    required init?(coder: NSCoder) { fatalError("not coded") }
}

/// The composer's keys and paste, asked before the text view acts.
@MainActor protocol ComposerKeys: AnyObject {
    func key(_ e: NSEvent, in view: ComposerNSTextView) -> Bool
    func paste() -> Bool
}

/// The text view under the composer: keys before NSTextView's own, a
/// paste that folds, a copy that writes tokens as `@path`, a placeholder.
final class ComposerNSTextView: NSTextView {
    weak var keys: ComposerKeys?
    var placeholder = "" { didSet { if placeholder != oldValue { needsDisplay = true } } }
    var onFocus: ((Bool) -> Void)?
    /// The width changed: the lines wrap anew.
    var onWidth: (() -> Void)?
    var vim = VimKeys()

    override func setFrameSize(_ size: NSSize) {
        let rewraps = size.width != frame.width
        super.setFrameSize(size)
        if rewraps { onWidth?() }
    }

    override func keyDown(with e: NSEvent) {
        if !hasMarkedText(), keys?.key(e, in: self) == true { return }
        super.keyDown(with: e)
    }

    override func paste(_ sender: Any?) {
        if keys?.paste() == true { return }
        pasteAsPlainText(sender)
    }

    /// Tokens copy as their label (“@web/src/cart/total.ts”).
    override func writeSelection(to pboard: NSPasteboard, types: [NSPasteboard.PasteboardType]) -> Bool {
        guard let storage = textStorage else { return false }
        let r = selectedRange()
        guard r.length > 0 else { return false }
        pboard.clearContents()
        return pboard.setString(Self.plain(storage.attributedSubstring(from: r)), forType: .string)
    }

    static func plain(_ s: NSAttributedString) -> String {
        var out = ""
        s.enumerateAttributes(in: NSRange(location: 0, length: s.length)) { attrs, range, _ in
            if let t = attrs[.attachment] as? TokenAttachment { out += t.token.label } else { out += (s.string as NSString).substring(with: range) }
        }
        return out
    }

    override func becomeFirstResponder() -> Bool {
        let ok = super.becomeFirstResponder()
        if ok { onFocus?(true) }
        return ok
    }

    override func resignFirstResponder() -> Bool {
        let ok = super.resignFirstResponder()
        if ok { onFocus?(false) }
        return ok
    }

    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        guard string.isEmpty, !placeholder.isEmpty else { return }
        let attrs: [NSAttributedString.Key: Any] = [.font: font ?? NSFont.systemFont(ofSize: 13), .foregroundColor: NSColor(named: "dim") ?? .placeholderTextColor]
        (placeholder as NSString).draw(at: NSPoint(x: textContainerInset.width + (textContainer?.lineFragmentPadding ?? 0), y: textContainerInset.height), withAttributes: attrs)
    }

    /// The caret's rectangle in this view, for the list at the caret.
    var caretRect: NSRect {
        guard let window else { return .zero }
        let screen = firstRect(forCharacterRange: NSRange(location: selectedRange().location, length: 0), actualRange: nil)
        let inWindow = window.convertFromScreen(screen)
        var r = convert(inWindow, from: nil)
        r.size.width = max(r.width, 1)
        return r
    }

    /// The caret is on the text's first line (↑ recalls then).
    var caretOnFirstLine: Bool {
        let ns = string as NSString
        let loc = min(selectedRange().location, ns.length)
        return ns.range(of: "\n", options: [], range: NSRange(location: 0, length: loc)).location == NSNotFound
    }

    var caretOnLastLine: Bool {
        let ns = string as NSString
        let loc = min(selectedRange().location, ns.length)
        return ns.range(of: "\n", options: [], range: NSRange(location: loc, length: ns.length - loc)).location == NSNotFound
    }
}

/// The scroll view around the composer's text: tells when SwiftUI gave
/// it a new size (a new width wraps the lines, a new height may hide the
/// caret's line).
final class ComposerScrollView: NSScrollView {
    var onResize: (() -> Void)?

    /// Always overlay scrollers, also with a mouse instead of a trackpad:
    /// a legacy scroller appears once the text reaches the sixth line and
    /// takes its width from the text, which then wraps into one line more
    /// than the field was measured for.
    override var scrollerStyle: NSScroller.Style {
        get { .overlay }
        set { super.scrollerStyle = .overlay }
    }

    override func setFrameSize(_ size: NSSize) {
        let resized = size != frame.size
        super.setFrameSize(size)
        if resized { onResize?() }
    }
}

/// The composer's text: an `NSTextView` with inline reference tokens
/// (Composer README › Build), as wide as the field and as tall as its
/// lines (one to six, wrapped ones count; then it scrolls), and the list
/// at the caret in an `NSPopover`.
struct ComposerTextField: View {
    let composer: ComposerModel
    var placeholder: String
    var editable: Bool
    /// `!` mode: SF Mono.
    var shell: Bool
    var vim: Bool
    /// Read so SwiftUI updates the view when they change.
    var revision: Int
    var focusToken: Int
    var popover: ComposerPopover?
    var onFocus: (Bool) -> Void

    static let maxLines: CGFloat = 6

    /// The text's height as the text view measured it at its own width.
    /// SwiftUI does not see typing (the text lives in the text view), so
    /// the view tells it here.
    @State private var height: CGFloat?

    init(composer: ComposerModel, placeholder: String, editable: Bool, shell: Bool, vim: Bool,
         revision: Int, focusToken: Int, popover: ComposerPopover?, onFocus: @escaping (Bool) -> Void) {
        self.composer = composer
        self.placeholder = placeholder
        self.editable = editable
        self.shell = shell
        self.vim = vim
        self.revision = revision
        self.focusToken = focusToken
        self.popover = popover
        self.onFocus = onFocus
    }

    var body: some View {
        ComposerTextRepresentable(composer: composer, placeholder: placeholder, editable: editable, shell: shell, vim: vim,
                                  revision: revision, focusToken: focusToken, popover: popover, onFocus: onFocus, height: $height)
            // A fixed height: the window never sizes to the text.
            .frame(height: height ?? ComposerTextRepresentable.oneLine(shell: shell))
    }
}

/// The text view behind `ComposerTextField`.
struct ComposerTextRepresentable: NSViewRepresentable {
    let composer: ComposerModel
    var placeholder: String
    var editable: Bool
    var shell: Bool
    var vim: Bool
    var revision: Int
    var focusToken: Int
    var popover: ComposerPopover?
    var onFocus: (Bool) -> Void
    var height: Binding<CGFloat?>

    static let inset = NSSize(width: 0, height: 2)

    static func font(shell: Bool) -> NSFont { shell ? .monospacedSystemFont(ofSize: 12, weight: .regular) : .systemFont(ofSize: 13) }

    /// The empty field's height, until the text view measured itself.
    static func oneLine(shell: Bool) -> CGFloat {
        ceil(NSLayoutManager().defaultLineHeight(for: font(shell: shell)) + inset.height * 2)
    }

    func makeCoordinator() -> Coordinator { Coordinator(composer: composer) }

    func makeNSView(context: Context) -> NSScrollView {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        storage.addLayoutManager(layout)
        let container = NSTextContainer(size: NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        layout.addTextContainer(container)
        let tv = ComposerNSTextView(frame: .zero, textContainer: container)
        tv.isRichText = false
        tv.importsGraphics = false
        tv.allowsUndo = true
        tv.drawsBackground = false
        tv.isAutomaticQuoteSubstitutionEnabled = false
        tv.isAutomaticDashSubstitutionEnabled = false
        tv.isAutomaticTextReplacementEnabled = false
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.minSize = .zero
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = [.width]
        tv.textContainerInset = Self.inset
        // Files dropped on the field go to the session's drop target.
        tv.unregisterDraggedTypes()
        tv.delegate = context.coordinator
        tv.keys = context.coordinator
        tv.setAccessibilityRoleDescription(String(localized: "text area", comment: "Composer: VoiceOver role"))
        context.coordinator.textView = tv
        let scroll = ComposerScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder
        scroll.documentView = tv
        // A new width wraps the lines anew; a new height (SwiftUI took
        // the measured one) puts the caret's line back in sight.
        let c = context.coordinator
        tv.onWidth = { [weak c] in c?.measureSoon() }
        scroll.onResize = { [weak c] in c?.measureSoon() }
        c.height = height
        c.load(into: tv, font: font)
        return scroll
    }

    private var font: NSFont { Self.font(shell: shell) }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? ComposerNSTextView else { return }
        let c = context.coordinator
        c.composer = composer
        c.height = height
        tv.placeholder = placeholder
        tv.isEditable = editable
        tv.onFocus = onFocus
        tv.vim.enabled = vim
        if tv.font != font {
            tv.font = font
            tv.typingAttributes = c.attributes(font)
            if let s = tv.textStorage, s.length > 0 {
                s.addAttributes(c.attributes(font), range: NSRange(location: 0, length: s.length))
            }
            c.measureSoon()
        }
        if c.revision != revision { c.load(into: tv, font: font) }
        if c.focusToken != focusToken {
            c.focusToken = focusToken
            DispatchQueue.main.async { tv.window?.makeFirstResponder(tv) }
        }
        c.showPopover(popover, at: tv)
    }

    static func dismantleNSView(_ scroll: NSScrollView, coordinator: Coordinator) {
        coordinator.closePopover()
    }

    /// The width SwiftUI offers, the height `ComposerTextField` holds.
    /// Never lays the text out for a proposal: SwiftUI also asks with
    /// widths it does not use (nil, 0, ∞), and the text container is the
    /// text view's, which tracks its real width.
    func sizeThatFits(_ proposal: ProposedViewSize, nsView scroll: NSScrollView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 400, height: proposal.height ?? height.wrappedValue ?? Self.oneLine(shell: shell))
    }

    @MainActor final class Coordinator: NSObject, NSTextViewDelegate, ComposerKeys {
        var composer: ComposerModel
        weak var textView: ComposerNSTextView?
        var revision = -1
        var focusToken = 0
        var height: Binding<CGFloat?>?
        private var applying = false
        private var measuring = false
        /// The measured text runs past six lines.
        private var scrolls = false
        private var popover: NSPopover?
        private var shownKind: ComposerPopover?

        init(composer: ComposerModel) {
            self.composer = composer
            focusToken = composer.focusToken
        }

        func attributes(_ font: NSFont) -> [NSAttributedString.Key: Any] {
            [.font: font, .foregroundColor: NSColor(named: "ink") ?? .labelColor]
        }

        /// The model's draft into the view (it changed from elsewhere).
        func load(into tv: ComposerNSTextView, font: NSFont) {
            applying = true
            defer { applying = false }
            revision = composer.revision
            let out = NSMutableAttributedString()
            let attrs = attributes(font)
            var run = ""
            var i = 0
            for ch in composer.text {
                if ch == tokenMark, i < composer.tokens.count {
                    if !run.isEmpty { out.append(NSAttributedString(string: run, attributes: attrs)); run = "" }
                    let a = NSMutableAttributedString(attachment: TokenAttachment(composer.tokens[i]))
                    a.addAttributes(attrs, range: NSRange(location: 0, length: a.length))
                    out.append(a)
                    i += 1
                } else {
                    run.append(ch)
                }
            }
            if !run.isEmpty { out.append(NSAttributedString(string: run, attributes: attrs)) }
            tv.textStorage?.setAttributedString(out)
            tv.typingAttributes = attrs
            let n = out.length
            let sel = composer.selection
            tv.setSelectedRange(NSRange(location: min(sel.location, n), length: min(sel.length, n - min(sel.location, n))))
            tv.needsDisplay = true
            // Called from SwiftUI's update: the height follows after it.
            measureSoon()
        }

        // MARK: The height

        /// Measures on the next turn of the run loop, once for many calls:
        /// called while SwiftUI updates or lays out, whose state changes a
        /// turn later. The run loop's own block, not the main queue's: it
        /// also runs in a run loop turned from a main-queue block (a sheet,
        /// a test).
        func measureSoon() {
            guard !measuring else { return }
            measuring = true
            RunLoop.main.perform(inModes: [.common]) { [weak self] in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.measuring = false
                    self.measure()
                    self.settleScroll()
                }
            }
        }

        /// The text's lines at the text view's width: as tall as they are
        /// up to `maxLines` (a line with a token is taller), then six lines
        /// and the scroller.
        func measure() {
            guard let tv = textView, let layout = tv.layoutManager, let container = tv.textContainer, let height else { return }
            // Not laid out yet: its size will tell (`onWidth`).
            let width = tv.frame.width - tv.textContainerInset.width * 2
            guard width > 0 else { return }
            // The container follows the text view (`widthTracksTextView`);
            // a width set before the view had its own does not linger.
            if abs(container.size.width - width) > 0.5 {
                container.size = NSSize(width: width, height: .greatestFiniteMagnitude)
            }
            layout.ensureLayout(for: container)
            var bottoms: [CGFloat] = []
            layout.enumerateLineFragments(forGlyphRange: layout.glyphRange(for: container)) { rect, _, _, _, _ in
                bottoms.append(rect.maxY)
            }
            // After a trailing newline the caret sits on a line of its own.
            let extra = layout.extraLineFragmentRect
            if extra.height > 0 { bottoms.append(extra.maxY) }
            let line = layout.defaultLineHeight(for: tv.font ?? ComposerTextRepresentable.font(shell: false))
            let most = Int(ComposerTextField.maxLines)
            scrolls = bottoms.count > most
            let text = scrolls ? bottoms[most - 1] : max(bottoms.last ?? line, line)
            let h = ceil(text + tv.textContainerInset.height * 2)
            if abs((height.wrappedValue ?? 0) - h) > 0.5 { height.wrappedValue = h }
        }

        /// While the text fits it shows from its first line; once it
        /// scrolls, the caret's line stays in sight.
        private func settleScroll() {
            guard let tv = textView, let scroll = tv.enclosingScrollView else { return }
            if scrolls {
                tv.scrollRangeToVisible(tv.selectedRange())
            } else if scroll.contentView.bounds.origin != .zero {
                scroll.contentView.scroll(to: .zero)
                scroll.reflectScrolledClipView(scroll.contentView)
            }
            // The field moved: the list follows its caret.
            if let popover, popover.isShown { popover.positioningRect = tv.caretRect }
        }

        func textDidChange(_ note: Foundation.Notification) {
            guard !applying, let tv = textView, let storage = tv.textStorage else { return }
            var tokens: [ComposerToken] = []
            storage.enumerateAttribute(.attachment, in: NSRange(location: 0, length: storage.length)) { v, _, _ in
                if let t = v as? TokenAttachment { tokens.append(t.token) }
            }
            composer.viewChanged(text: storage.string, tokens: tokens, selection: tv.selectedRange())
            // The height follows the lines, at once while typing.
            measure()
        }

        func textViewDidChangeSelection(_ note: Foundation.Notification) {
            guard !applying, let tv = textView else { return }
            composer.viewSelected(tv.selectedRange())
            if let popover, popover.isShown { popover.positioningRect = tv.caretRect }
        }

        // MARK: Keys

        func key(_ e: NSEvent, in tv: ComposerNSTextView) -> Bool {
            let c = composer
            let mods = e.modifierFlags.intersection([.command, .option, .control, .shift])
            if tv.vim.handle(e, in: tv, escape: { c.escape() }) { return true }
            switch e.keyCode {
            case 36, 76: // ↩
                if mods == .shift {
                    tv.insertNewlineIgnoringFieldEditor(nil)
                } else if mods == .option {
                    if c.popover == .references { Task { await c.pick(folder: true) } } else { tv.insertNewlineIgnoringFieldEditor(nil) }
                } else if mods == .command {
                    Task { await c.sendNow() }
                } else if mods.isEmpty {
                    Task { await c.submit() }
                } else {
                    return false
                }
                return true
            case 53: // Esc
                return mods.isEmpty && c.escape()
            case 126: // ↑
                guard mods.isEmpty else { return false }
                if c.popover != nil { c.move(-1); return true }
                return tv.caretOnFirstLine && c.up()
            case 125: // ↓
                guard mods.isEmpty else { return false }
                if c.popover != nil { c.move(1); return true }
                return tv.caretOnLastLine && c.down()
            case 48: // ⇥
                // New workspace: ⇧⇥ / ⌥⇧⇥ turn the new agent's stop.
                if let cycle = c.cycleStop, mods == .shift || mods == [.shift, .option] {
                    cycle(mods == .shift)
                    return true
                }
                // ⌃⇥ / ⌃⇧⇥ leave the composer (the macOS way for a text
                // view that uses Tab); ⇧⇥ reaches here only when the ring
                // has nowhere to go (RoutedKeys takes it before).
                if mods == .control {
                    // The next stop is the terminal strip (5-accessibility.md) when it
                    // has tabs; else the window's next view.
                    if c.cycleStop != nil || c.app?.terminalDrawer.focusStrip() != true {
                        tv.window?.selectNextKeyView(tv)
                    }
                    return true
                }
                if mods == [.control, .shift] || mods == .shift {
                    tv.window?.selectPreviousKeyView(tv)
                    return true
                }
                // ⇥ completes; with nothing to complete it does nothing.
                if mods.isEmpty { c.complete(); return true }
                return false
            case 51: // ⌫
                if c.popover == .history, mods.isEmpty { c.searchBackspace(); return true }
                return false
            case 11 where mods == .control: // ⌃B
                guard c.hasRunningRun else { return false }
                c.moveRunToDrawer()
                return true
            default:
                if c.popover == .history, mods.subtracting(.shift).isEmpty, let s = e.characters, !s.isEmpty,
                   s.unicodeScalars.allSatisfy({ !CharacterSet.controlCharacters.contains($0) }) {
                    c.searchType(s)
                    return true
                }
                return false
            }
        }

        func paste() -> Bool {
            if let atts = Composer.pastedAttachments() {
                composer.attachments += atts
                return true
            }
            if let s = NSPasteboard.general.string(forType: .string), PasteFold.folds(s) {
                composer.addPaste(s)
                return true
            }
            return false
        }

        // MARK: The list at the caret

        func showPopover(_ kind: ComposerPopover?, at tv: ComposerNSTextView) {
            // The gallery draws its lists beside the composer.
            guard let kind, tv.window != nil, composer.staged == nil else {
                closePopover()
                return
            }
            if popover == nil {
                let p = NSPopover()
                p.behavior = .applicationDefined
                p.animates = false
                let host = NSHostingController(rootView: ReferencePopover(composer: composer))
                host.sizingOptions = .preferredContentSize
                p.contentViewController = host
                popover = p
            }
            guard let popover else { return }
            if !popover.isShown || shownKind != kind {
                shownKind = kind
                popover.show(relativeTo: tv.caretRect, of: tv, preferredEdge: .minY)
                // The text keeps focus: ↑↓ ↩ ⇥ Esc reach the list through it.
                tv.window?.makeFirstResponder(tv)
            } else {
                popover.positioningRect = tv.caretRect
            }
        }

        func closePopover() {
            popover?.close()
            shownKind = nil
        }
    }
}

/// Minimal Vim keys on the composer (Settings › Keyboard): Esc to Normal,
/// i a o to Insert, h j k l, w b 0 $, x, dd. In Normal mode Esc does what
/// it does without Vim (interrupt, Esc Esc rewind).
struct VimKeys {
    var enabled = false {
        didSet { if !enabled { normal = false } }
    }
    private(set) var normal = false
    private var pendingD = false

    mutating func handle(_ e: NSEvent, in tv: NSTextView, escape: () -> Bool) -> Bool {
        guard enabled else { return false }
        let mods = e.modifierFlags.intersection([.command, .option, .control])
        guard mods.isEmpty else { return false }
        if e.keyCode == 53 {
            if normal { return escape() }
            normal = true
            tv.moveBackward(nil)
            return true
        }
        guard normal, let ch = e.characters, ch.count == 1 else { return false }
        if ch != "d" { pendingD = false }
        switch ch {
        case "i": normal = false
        case "a": tv.moveForward(nil); normal = false
        case "o": tv.moveToEndOfParagraph(nil); tv.insertNewlineIgnoringFieldEditor(nil); normal = false
        case "h": tv.moveBackward(nil)
        case "l": tv.moveForward(nil)
        case "j": tv.moveDown(nil)
        case "k": tv.moveUp(nil)
        case "w": tv.moveWordForward(nil)
        case "b": tv.moveWordBackward(nil)
        case "0": tv.moveToBeginningOfParagraph(nil)
        case "$": tv.moveToEndOfParagraph(nil)
        case "x": tv.deleteForward(nil)
        case "d":
            if pendingD {
                pendingD = false
                tv.moveToBeginningOfParagraph(nil)
                tv.moveToEndOfParagraphAndModifySelection(nil)
                tv.moveForwardAndModifySelection(nil)
                tv.delete(nil)
            } else {
                pendingD = true
            }
        default:
            // Other keys do nothing in Normal mode (no text typed by accident).
            break
        }
        return true
    }
}
