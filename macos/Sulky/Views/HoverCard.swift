import AppKit
import Observation
import SulkyKit
import SwiftUI

/// What a hover card shows and where it stands: the commit card (board 609)
/// beside a commit row of the files sidebar, the workspace card (board 206)
/// beside a row of the sidebar's tree.
struct HoverCardContent {
    /// Which row asked: a repeated enter on the same row changes nothing.
    var id: String
    /// The side of its row the card stands on.
    var side: HoverCardLayout.Side = .leading
    var width: CGFloat
    /// The arrow's node below the row's top.
    var nodeInRow: CGFloat = 13
    /// How far the card's edge stands from the row's edge facing it: the
    /// files sidebar's surfaces and the tree's list both sit inside their
    /// column.
    var edgeInset: CGFloat = Layout.lensSurface
    /// Runs when the card opens or swaps to this row: loads what it shows.
    var opened: (AppModel) -> Void = { _ in }
    /// The card's lines; the host draws the surface and the arrow.
    var view: (HoverCard) -> AnyView
}

/// What the card's panel draws: the content, and the arrow's distance from
/// the card's top (on the row's node).
@Observable final class HoverCardState {
    var content: HoverCardContent?
    var arrow: CGFloat = HoverCardLayout.nodeFromTop
}

// MARK: - Hover

/// A hover card's life (CommitCard and WorkspaceHoverCard READMEs): it opens
/// after the pointer rests `HoverCardLayout.delay` on a row and swaps at
/// once to the next row; the pointer may cross into the card; it closes when
/// the pointer leaves row and card, on scrolling, a click elsewhere, Esc, or
/// when the window resigns key. Keyboard selection never opens it, and a
/// click on a row keeps it shut until the pointer leaves that row: a click
/// means to open the row, not to read its card. One per
/// kind of card, owned by the model that knows its rows; the panel is a
/// non-activating child of the window, so the list keeps the keys.
final class HoverCard {
    weak var app: AppModel?
    let state = HoverCardState()

    private var panel: HoverCardPanel?
    /// The row the card points at.
    private weak var anchor: NSView?
    /// The row the pointer rests on before the card opens.
    private weak var resting: NSView?
    private var pending: Task<Void, Never>?
    private var closing: Task<Void, Never>?
    private var overCard = false
    private var height: CGFloat = 0
    private var monitor: Any?
    private var resign: NSObjectProtocol?
    /// Watches clicks while a card waits to open or stands open.
    private var clicks: Any?
    /// The row last clicked, by its content's id: it opens no card until the
    /// pointer leaves it. An id, not the view, because selecting a row may
    /// rebuild it under the pointer.
    private var clicked: String?

    init(app: AppModel?) {
        self.app = app
    }

    var isShown: Bool { state.content != nil }

    /// The pointer entered a row.
    func enter(_ c: HoverCardContent, from view: NSView) {
        closing?.cancel()
        pending?.cancel()
        guard view.window?.isKeyWindow == true, c.id != clicked else { return }
        watchClicks()
        if isShown {
            show(c, from: view)
            return
        }
        resting = view
        pending = Task { [weak self, weak view] in
            try? await Task.sleep(for: HoverCardLayout.delay)
            guard !Task.isCancelled, let self, let view, view.window?.isKeyWindow == true else { return }
            show(c, from: view)
        }
    }

    /// The pointer left a row.
    func leave(_ view: NSView, id: String?) {
        if id == clicked { clicked = nil }
        if resting === view {
            pending?.cancel()
            resting = nil
        }
        if anchor === view { closeSoon() }
    }

    /// The row left the window (scrolled away, the list reloaded, or the
    /// card may no longer open on it).
    func detach(_ view: NSView) {
        if resting === view { pending?.cancel() }
        if anchor === view { close() }
    }

    /// The pointer entered or left the card.
    func cardHover(_ inside: Bool) {
        overCard = inside
        if inside { closing?.cancel() } else { closeSoon() }
    }

    /// The card's height changed (the files arrived).
    func fit(height h: CGFloat) {
        guard h > 0, abs(h - height) > 0.5 else { return }
        height = h
        place()
        panel?.invalidateShadow()
    }

    func close() {
        pending?.cancel()
        closing?.cancel()
        state.content = nil
        anchor = nil
        overCard = false
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        if let resign { NotificationCenter.default.removeObserver(resign) }
        resign = nil
        if let panel {
            panel.parent?.removeChildWindow(panel)
            panel.orderOut(nil)
        }
    }

    /// A click in the window: on the row the card waits for or points at,
    /// it keeps that row's card shut until the pointer leaves the row.
    private func watchClicks() {
        guard clicks == nil else { return }
        clicks = NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown, .otherMouseDown]) { @MainActor [weak self] e in
            self?.noteClick(e)
            return e
        }
    }

    private func noteClick(_ e: NSEvent) {
        guard e.window !== panel, let row = resting ?? anchor, row.window === e.window,
              row.bounds.contains(row.convert(e.locationInWindow, from: nil)) else { return }
        clicked = (row as? HoverCardAnchor.AnchorView)?.content?.id
        pending?.cancel()
        resting = nil
    }

    private func closeSoon() {
        closing?.cancel()
        closing = Task { [weak self] in
            try? await Task.sleep(for: HoverCardLayout.grace)
            guard !Task.isCancelled, let self, !overCard else { return }
            close()
        }
    }

    private func show(_ c: HoverCardContent, from view: NSView) {
        guard let app, let window = view.window else { return }
        c.opened(app)
        anchor = view
        resting = nil
        state.content = c
        let panel = self.panel ?? make(app)
        self.panel = panel
        if panel.parent !== window {
            panel.parent?.removeChildWindow(panel)
            window.addChildWindow(panel, ordered: .above)
        }
        if height == 0 { height = panel.contentView?.fittingSize.height ?? 200 }
        place()
        if !panel.isVisible {
            let reduce = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
            panel.alphaValue = reduce ? 1 : 0
            panel.orderFront(nil)
            if !reduce {
                NSAnimationContext.runAnimationGroup { ctx in
                    ctx.duration = Motion.duration
                    panel.animator().alphaValue = 1
                }
            }
        }
        watch(window)
    }

    /// Beside the row, the arrow on its node, inside the window.
    private func place() {
        guard let panel, let c = state.content, let view = anchor, let window = view.window else { return }
        let row = window.convertToScreen(view.convert(view.bounds, to: nil))
        let bounds = window.convertToScreen(window.contentLayoutRect)
        let size = CGSize(width: c.width, height: max(height, 60))
        let edge = c.side == .leading ? row.minX - c.edgeInset : row.maxX + c.edgeInset
        let (frame, arrow) = HoverCardLayout.place(card: size, edge: edge, side: c.side, nodeY: row.maxY - c.nodeInRow, in: bounds)
        state.arrow = arrow
        // The panel also holds the arrow's tip, on the side facing the row.
        let tip = HoverCardLayout.tip
        let x = c.side == .leading ? frame.minX : frame.minX - tip
        panel.setFrame(NSRect(x: x, y: frame.minY, width: frame.width + tip, height: frame.height), display: true)
    }

    private func watch(_ window: NSWindow) {
        if monitor == nil {
            monitor = NSEvent.addLocalMonitorForEvents(matching: [.scrollWheel, .leftMouseDown, .rightMouseDown, .otherMouseDown, .keyDown]) { @MainActor [weak self] e in
                guard let self, self.isShown else { return e }
                if e.type == .keyDown {
                    guard e.keyCode == 53 else { return e }
                    self.close()
                    return nil
                }
                if e.window !== self.panel {
                    self.noteClick(e)
                    self.close()
                }
                return e
            }
        }
        if let resign { NotificationCenter.default.removeObserver(resign) }
        // AppKit posts on the main thread.
        resign = NotificationCenter.default.addObserver(forName: NSWindow.didResignKeyNotification, object: window, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.close() }
        }
    }

    private func make(_ app: AppModel) -> HoverCardPanel {
        let panel = HoverCardPanel(contentRect: NSRect(x: 0, y: 0, width: 340 + HoverCardLayout.tip, height: 200),
                                   styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.hidesOnDeactivate = true
        panel.isReleasedWhenClosed = false
        panel.animationBehavior = .none
        let host = HoverCardHost(rootView: AnyView(HoverCardView(state: state, hover: self).environment(app)))
        host.sizingOptions = []
        host.onHover = { [weak self] inside in self?.cardHover(inside) }
        panel.contentView = host
        return panel
    }
}

/// The card's window: never key, so the list keeps the keys.
final class HoverCardPanel: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

/// The card's content: its links take the first click of a window that is
/// not key, and it tells when the pointer is over it.
final class HoverCardHost: NSHostingView<AnyView> {
    var onHover: ((Bool) -> Void)?

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        for t in trackingAreas where t.owner === self { removeTrackingArea(t) }
        addTrackingArea(NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeAlways, .inVisibleRect], owner: self))
    }

    override func mouseEntered(with event: NSEvent) {
        super.mouseEntered(with: event)
        onHover?(true)
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        onHover?(false)
    }
}

/// Behind a row: tells `HoverCard` when the pointer enters and leaves it. It
/// takes no clicks. Taking it out of the row's background (the card may not
/// open now: a drag, several rows selected) closes a card on that row.
struct HoverCardAnchor: NSViewRepresentable {
    let content: HoverCardContent
    let hover: HoverCard

    func makeNSView(context: Context) -> AnchorView {
        let v = AnchorView()
        v.content = content
        v.hover = hover
        return v
    }

    func updateNSView(_ v: AnchorView, context: Context) {
        v.content = content
        v.hover = hover
    }

    final class AnchorView: NSView {
        var content: HoverCardContent?
        weak var hover: HoverCard?

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            for t in trackingAreas where t.owner === self { removeTrackingArea(t) }
            addTrackingArea(NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self))
        }

        override func mouseEntered(with event: NSEvent) {
            if let content { hover?.enter(content, from: self) }
        }

        override func mouseExited(with event: NSEvent) {
            hover?.leave(self, id: content?.id)
        }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            if newWindow == nil { hover?.detach(self) }
            super.viewWillMove(toWindow: newWindow)
        }
    }
}

extension View {
    /// Opens a hover card while the pointer rests on this row; none while
    /// `content` is nil.
    func hoverCard(_ content: HoverCardContent?, hover: HoverCard) -> some View {
        background { if let content { HoverCardAnchor(content: content, hover: hover) } }
    }
}

// MARK: - The surface

/// The card's surface (boards 206 and 609): `raised`, radius 12, a 0.5 pt
/// edge, the window's shadow, text 16 pt in and 12 pt top and bottom; the
/// arrow on the edge facing the row points at its node.
struct HoverCardView: View {
    @Environment(\.colorSchemeContrast) private var contrast
    let state: HoverCardState
    let hover: HoverCard

    var body: some View {
        Group {
            if let c = state.content {
                let leading = c.side == .leading
                c.view(hover)
                    .padding(.horizontal, Space.s4)
                    .padding(.vertical, Space.s3)
                    .frame(width: c.width, alignment: .leading)
                    .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
                    .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(edge, lineWidth: 0.5))
                    .overlay(alignment: leading ? .topTrailing : .topLeading) {
                        CardArrow(fill: Palette.raised, edge: edge)
                            .frame(width: HoverCardLayout.tip + 1, height: 12)
                            .scaleEffect(x: leading ? 1 : -1)
                            .offset(x: leading ? HoverCardLayout.tip : -HoverCardLayout.tip, y: state.arrow - 6)
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { hover.fit(height: $0) }
                    .accessibilityElement(children: .contain)
                    .padding(leading ? .trailing : .leading, HoverCardLayout.tip)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var edge: Color { contrast == .increased ? Palette.lineStrong : Palette.line }
}

/// The arrow at the card's edge: filled like the card, its two outer edges
/// in the card's edge colour; it points right, the other side mirrors it.
private struct CardArrow: View {
    let fill: Color
    let edge: Color

    var body: some View {
        Canvas { ctx, size in
            let h = size.height
            var shape = Path()
            shape.move(to: CGPoint(x: 0, y: 0))
            shape.addLine(to: CGPoint(x: size.width, y: h / 2))
            shape.addLine(to: CGPoint(x: 0, y: h))
            shape.closeSubpath()
            ctx.fill(shape, with: .color(fill))
            var outline = Path()
            outline.move(to: CGPoint(x: 1, y: 0))
            outline.addLine(to: CGPoint(x: size.width, y: h / 2))
            outline.addLine(to: CGPoint(x: 1, y: h))
            ctx.stroke(outline, with: .color(edge), lineWidth: 0.5)
        }
        .accessibilityHidden(true)
    }
}
