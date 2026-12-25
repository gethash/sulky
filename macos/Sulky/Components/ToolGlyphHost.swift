import AppKit
import SulkyKit
import SwiftUI

/// A running tool call's icon, drawn through a layer. A SwiftUI timeline
/// in the transcript made its hosting view update constraints every
/// frame, which laid out the whole window 30 times a second; here a tick
/// only swaps one 13 pt layer's image. Each kind's motion loops
/// (`ToolMotion.period(of:)`), so its frames are drawn once with
/// `ToolGlyph.draw` and reused by every icon of that kind and look.
struct ToolGlyphHost: NSViewRepresentable {
    let kind: ToolMotion.Kind
    let size: CGFloat

    func makeNSView(context: Context) -> Host { Host(kind: kind, size: size) }

    func updateNSView(_ host: Host, context: Context) {
        host.apply(kind: kind, size: size)
    }

    static func dismantleNSView(_ host: Host, coordinator: ()) {
        host.stop()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: Host, context: Context) -> CGSize? {
        CGSize(width: size, height: size)
    }
}

extension ToolGlyphHost {
    static let fps = 1 / ActivityLineSchedule.frameInterval

    /// One drawn frame's identity: what it shows, how large, in which ink.
    struct FrameKey: Hashable {
        var kind: ToolMotion.Kind
        var frame: Int
        var size: CGFloat
        var scale: CGFloat
        var ink: [CGFloat]
    }

    /// The frames drawn so far, shared by every icon. Bounded by kinds ×
    /// frames per loop × the looks in use; emptied should it ever grow
    /// past that, say after many appearance switches.
    @MainActor enum Frames {
        static var images: [FrameKey: CGImage] = [:]
        static let limit = 4000

        static func image(_ key: FrameKey, render: () -> CGImage?) -> (image: CGImage?, rendered: Bool) {
            if let image = images[key] { return (image, false) }
            if images.count >= limit { images.removeAll() }
            let image = render()
            images[key] = image
            return (image, true)
        }
    }

    final class Host: NSView {
        private(set) var kind: ToolMotion.Kind
        private(set) var size: CGFloat
        /// The clock that moves it: the shared one, a test's own.
        let clock: ToolGlyphClock
        private let glyphLayer = CALayer()
        private var shown: FrameKey?
        private var ink: [CGFloat]?
        private var stopped = false
        /// Frames this host had to draw itself (cache misses).
        private(set) var renders = 0
        /// The frame on screen, for tests.
        var shownFrame: Int? { shown?.frame }
        var isTicking: Bool { clock.isRunning && clock.contains(self) }

        init(kind: ToolMotion.Kind, size: CGFloat, clock: ToolGlyphClock = .shared) {
            self.kind = kind
            self.size = size
            self.clock = clock
            super.init(frame: CGRect(x: 0, y: 0, width: size, height: size))
            wantsLayer = true
            layer?.addSublayer(glyphLayer)
            glyphLayer.contentsGravity = .resizeAspect
            postsFrameChangedNotifications = true
        }

        required init?(coder: NSCoder) { nil }
        override var isFlipped: Bool { true }
        override var wantsUpdateLayer: Bool { true }
        override var intrinsicContentSize: NSSize { NSSize(width: size, height: size) }

        func apply(kind: ToolMotion.Kind, size: CGFloat) {
            guard kind != self.kind || size != self.size else { return }
            self.kind = kind
            self.size = size
            shown = nil
            invalidateIntrinsicContentSize()
            showNow()
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            ink = nil
            shown = nil
            if window == nil || stopped {
                clock.remove(self)
            } else {
                clock.add(self)
                showNow()
            }
        }

        override func viewDidHide() { super.viewDidHide(); clock.reevaluate() }
        override func viewDidUnhide() { super.viewDidUnhide(); clock.reevaluate() }

        override func viewDidChangeBackingProperties() {
            super.viewDidChangeBackingProperties()
            shown = nil
            showNow()
        }

        override func viewDidChangeEffectiveAppearance() {
            super.viewDidChangeEffectiveAppearance()
            ink = nil
            shown = nil
            showNow()
        }

        override func setFrameSize(_ newSize: NSSize) {
            super.setFrameSize(newSize)
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            glyphLayer.frame = bounds
            CATransaction.commit()
        }

        override func updateLayer() {
            if shown == nil { showNow() }
        }

        func stop() {
            stopped = true
            clock.remove(self)
            glyphLayer.contents = nil
            shown = nil
        }

        private func showNow() {
            show(at: ToolMotion.clock(AppClock.fixed ?? Date()))
        }

        /// Puts the frame for clock time `t` on the layer: drawn once,
        /// then taken from `Frames`. Touches neither frame, constraints
        /// nor layout.
        func show(at t: Double) {
            guard !stopped, window != nil else { return }
            let scale = window?.backingScaleFactor ?? 1
            let color = resolvedInk()
            let key = FrameKey(kind: kind, frame: ToolMotion.frame(of: kind, at: t, fps: ToolGlyphHost.fps),
                               size: size, scale: scale, ink: color)
            guard key != shown else { return }
            let found = Frames.image(key) { render(key) }
            if found.rendered { renders += 1 }
            shown = key
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            if glyphLayer.contentsScale != scale { glyphLayer.contentsScale = scale }
            if glyphLayer.frame != bounds { glyphLayer.frame = bounds }
            glyphLayer.contents = found.image
            CATransaction.commit()
        }

        /// `Palette.ink` in this view's appearance, increased contrast
        /// included, as the image's color and its cache key.
        private func resolvedInk() -> [CGFloat] {
            if let ink { return ink }
            var components: [CGFloat] = [0, 0, 0, 1]
            effectiveAppearance.performAsCurrentDrawingAppearance {
                let color = (NSColor(named: "ink") ?? .labelColor).usingColorSpace(.sRGB) ?? .labelColor
                components = [color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent]
            }
            ink = components
            return components
        }

        private func render(_ key: FrameKey) -> CGImage? {
            let span = Perf.begin("toolglyph.frame", log: false)
            defer { Perf.end(span) }
            let color = Color(.sRGB, red: key.ink[0], green: key.ink[1], blue: key.ink[2], opacity: key.ink[3])
            let t = ToolMotion.time(ofFrame: key.frame, fps: ToolGlyphHost.fps)
            let kind = key.kind
            let renderer = ImageRenderer(content: Canvas { g, sz in
                ToolGlyph.draw(kind, at: t, in: &g, size: sz, color: color)
            }
            .frame(width: key.size, height: key.size))
            renderer.scale = key.scale
            renderer.isOpaque = false
            return renderer.cgImage
        }
    }
}

/// One timer for every running tool icon, so they move in step and a
/// transcript with several running calls still wakes 30 times a second,
/// not 30 times per icon. It runs only while one of its icons is on
/// screen (`isAnimationVisible`) and watches the visibility notifications
/// once for all of them.
@MainActor final class ToolGlyphClock: NSObject {
    static let shared = ToolGlyphClock()

    private struct Entry { weak var host: ToolGlyphHost.Host? }
    /// Whether an icon is on screen; tests without a visible display
    /// replace it.
    private let visible: @MainActor (NSView) -> Bool
    private var hosts: [ObjectIdentifier: Entry] = [:]
    private var timer: Timer?
    private var observing = false
    private(set) var ticks = 0

    var isRunning: Bool { timer != nil }
    var count: Int { hosts.values.filter { $0.host != nil }.count }
    func contains(_ host: ToolGlyphHost.Host) -> Bool { hosts[ObjectIdentifier(host)]?.host != nil }

    init(visible: @escaping @MainActor (NSView) -> Bool = { $0.isAnimationVisible }) {
        self.visible = visible
        super.init()
    }

    func add(_ host: ToolGlyphHost.Host) {
        hosts[ObjectIdentifier(host)] = Entry(host: host)
        observe(true)
        reevaluate()
    }

    func remove(_ host: ToolGlyphHost.Host) {
        hosts[ObjectIdentifier(host)] = nil
        reevaluate()
    }

    /// Starts the timer while an icon is visible, stops it otherwise.
    func reevaluate() {
        hosts = hosts.filter { $0.value.host != nil }
        if hosts.isEmpty { observe(false) }
        let anyVisible = hosts.values.contains { $0.host.map { visible($0) } == true }
        if anyVisible, timer == nil {
            let timer = Timer(timeInterval: ActivityLineSchedule.frameInterval, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated { self?.tick() }
            }
            timer.tolerance = 0.004
            RunLoop.main.add(timer, forMode: .common)
            self.timer = timer
            Perf.event("toolglyph.resume", log: false)
        } else if !anyVisible, let timer {
            timer.invalidate()
            self.timer = nil
            Perf.event("toolglyph.pause", log: false)
        }
    }

    /// One frame for every visible icon, at the same clock.
    func tick(at date: Date = Date()) {
        ticks += 1
        let t = ToolMotion.clock(date)
        var anyVisible = false
        for entry in hosts.values {
            guard let host = entry.host, visible(host) else { continue }
            anyVisible = true
            host.show(at: t)
        }
        if !anyVisible { reevaluate() }
    }

    private func observe(_ on: Bool) {
        guard on != observing else { return }
        observing = on
        let center = NotificationCenter.default
        let workspace = NSWorkspace.shared.notificationCenter
        if on {
            for name in NSView.animationVisibilityNotifications {
                center.addObserver(self, selector: #selector(visibilityChanged(_:)), name: name, object: nil)
            }
            for name in NSView.displaySleepNotifications {
                workspace.addObserver(self, selector: #selector(visibilityChanged(_:)), name: name, object: nil)
            }
        } else {
            center.removeObserver(self)
            workspace.removeObserver(self)
        }
    }

    @objc private func visibilityChanged(_ note: Foundation.Notification) {
        reevaluate()
    }
}
