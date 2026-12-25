import AppKit
import SulkyKit
import SwiftUI
import Synchronization

extension ActivityLineHost {
    /// A fixed-size surface: only changed text goes through SwiftUI. The
    /// display and three dots animate without entering either view graph.
    final class Host: NSView {
        private var inputs: ActivityAnimation.Inputs
        private let ticker = ActivityTicker()
        private var timer: Timer?
        private var cadence = ActivityLineSchedule.stopped
        private var dismantled = false
        private var transitioning = false
        private var style: Style?
        private var words: [(content: SpinnerLine.Content, width: CGFloat, raster: ActivityRaster)] = []
        private var details: (text: String, width: CGFloat, raster: ActivityRaster)?
        private var transition: ActivityRaster?
        private var detailsKey: DetailsKey?
        private var detailsText = ""
        private var textInk = Palette.ink
        private var detailsInk = Palette.dim
        private let wordLayer = CALayer()
        private let detailsLayer = CALayer()
        private let displayLayer = CALayer()
        private let litLayer = CALayer()
        private let unlitLayer = CAShapeLayer()
        private let cursorOffLayer = CAShapeLayer()
        private let columns = (0..<ActivityDisplayMotion.columns).map { _ in CAShapeLayer() }
        private let dots = (0..<3).map { _ in CAShapeLayer() }

        private(set) var renders = 0
        private(set) var textRenders = 0
        var isTicking: Bool { timer != nil }
        var tickInterval: TimeInterval? { timer?.timeInterval }
        var cachedTextCount: Int {
            words.filter { $0.raster.image != nil }.count + (details == nil ? 0 : 1) + (transition == nil ? 0 : 1)
        }

        init(inputs: ActivityAnimation.Inputs) {
            self.inputs = inputs
            super.init(frame: .zero)
            wantsLayer = true
            layer?.masksToBounds = true
            for child in [displayLayer, wordLayer, detailsLayer] + dots { layer?.addSublayer(child) }
            displayLayer.addSublayer(unlitLayer)
            displayLayer.addSublayer(cursorOffLayer)
            displayLayer.addSublayer(litLayer)
            litLayer.frame = CGRect(origin: .zero, size: DotGrid.activitySize)
            for column in columns { litLayer.addSublayer(column) }
            makePaths()
            postsFrameChangedNotifications = true
            let center = NotificationCenter.default
            for name in [NSWindow.didChangeOcclusionStateNotification, NSWindow.didMiniaturizeNotification,
                         NSWindow.didDeminiaturizeNotification, NSWindow.didResizeNotification,
                         NSWindow.didChangeScreenNotification,
                         NSView.boundsDidChangeNotification, NSView.frameDidChangeNotification] {
                center.addObserver(self, selector: #selector(visibilityChanged(_:)), name: name, object: nil)
            }
            for name in [NSWorkspace.screensDidSleepNotification, NSWorkspace.screensDidWakeNotification] {
                NSWorkspace.shared.notificationCenter.addObserver(self, selector: #selector(displayChanged(_:)),
                                                                  name: name, object: nil)
            }
        }

        required init?(coder: NSCoder) { nil }
        override var isFlipped: Bool { true }
        override var wantsUpdateLayer: Bool { true }

        func apply(_ value: ActivityAnimation.Inputs) {
            guard inputs != value else { return }
            inputs = value
            needsDisplay = true
            updateTimer()
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if window == nil { clearImages() }
            needsDisplay = true
            updateTimer()
        }

        override func viewDidHide() { super.viewDidHide(); updateTimer() }
        override func viewDidUnhide() { super.viewDidUnhide(); needsDisplay = true; updateTimer() }
        override func viewDidChangeBackingProperties() {
            super.viewDidChangeBackingProperties()
            style = nil
            needsDisplay = true
        }
        override func viewDidChangeEffectiveAppearance() {
            super.viewDidChangeEffectiveAppearance()
            style = nil
            needsDisplay = true
        }

        @objc private func visibilityChanged(_ note: Foundation.Notification) {
            if let changed = note.object as? NSWindow {
                guard changed === window else { return }
            } else if let changed = note.object as? NSView {
                guard changed === self || isDescendant(of: changed) else { return }
                if changed === self, note.name == NSView.frameDidChangeNotification { needsDisplay = true }
            } else { return }
            updateTimer()
        }

        private var visible: Bool {
            window.map { $0.isVisible && !$0.isMiniaturized && $0.occlusionState.contains(.visible) } == true
                && !isHiddenOrHasHiddenAncestor && !visibleRect.isEmpty && bounds.width > 0 && displayAwake
        }

        @objc private func displayChanged(_ note: Foundation.Notification) {
            updateTimer()
            if cadence != .stopped { needsDisplay = true }
        }

        private var displayAwake: Bool {
            guard let screen = window?.screen,
                  let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else { return true }
            return CGDisplayIsAsleep(CGDirectDisplayID(number.uint32Value)) == 0
        }

        private func updateTimer() {
            let next = ActivityLineSchedule(shown: inputs.shown && !dismantled, visible: visible,
                                            waiting: inputs.activity.waitingForYou && !transitioning)
            guard next != cadence else { return }
            timer?.invalidate()
            timer = nil
            cadence = next
            Perf.event(next == .stopped ? "activity.pause" : "activity.resume", log: false)
            guard let interval = next.interval else { return }
            needsDisplay = true
            let first = next == .seconds
                ? ActivityLineSchedule.nextSecond(after: Date(), started: inputs.activity.turnStarted)
                : Date().addingTimeInterval(interval)
            let timer = Timer(fire: first, interval: interval, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.updateTimer()
                    if self.cadence != .stopped { self.needsDisplay = true }
                }
            }
            timer.tolerance = next == .seconds ? 0.02 : 0.004
            self.timer = timer
            RunLoop.main.add(timer, forMode: .common)
        }

        func stop() {
            dismantled = true
            timer?.invalidate()
            timer = nil
            cadence = .stopped
            NotificationCenter.default.removeObserver(self)
            NSWorkspace.shared.notificationCenter.removeObserver(self)
            clearImages()
        }

        private func clearImages() {
            words.removeAll()
            details = nil
            transition = nil
            style = nil
            detailsKey = nil
            wordLayer.contents = nil
            detailsLayer.contents = nil
        }

        override func updateLayer() {
            guard inputs.shown, visible else { return }
            draw(at: Date())
        }

        /// The explicit clock lets tests exercise many frames and second
        /// boundaries without waiting on the run loop or a real agent.
        func draw(at now: Date) {
            guard !dismantled, let window, bounds.width > 0 else { return }
            let span = Perf.begin("activity.frame", log: false)
            defer { Perf.end(span) }
            renders += 1
            let nextStyle = Style(inputs: inputs, size: bounds.size, scale: window.backingScaleFactor,
                                  appearance: effectiveAppearance.name.rawValue)
            if style != nextStyle {
                clearImages()
                style = nextStyle
                applyColors()
            }
            let frame = ticker.frame(at: now, inputs.activity, animated: true)
            if transitioning != (frame.previous != nil) {
                transitioning = frame.previous != nil
                updateTimer()
            }
            words.removeAll { $0.content != frame.current && $0.content != frame.previous }
            let showsDots = !inputs.activity.waitingForYou
            let room = CGFloat(ActivityLineLayout.wordRoom(width: bounds.width, dots: showsDots))
            let current = word(frame.current, room: room)
            let previous = frame.previous.map { word($0, room: room) }
            let progress = previous == nil ? 1 : SpinnerMotion.widthProgress(at: frame.elapsed)
            let idealWidth = (previous?.idealWidth ?? current.idealWidth)
                + (current.idealWidth - (previous?.idealWidth ?? current.idealWidth)) * progress
            let wordWidth = min(room, idealWidth)
            let available = max(0, room - wordWidth)
            let key = DetailsKey(inputs: inputs, now: now)
            if key != detailsKey {
                detailsKey = key
                detailsText = ActivityAnimation.details(inputs, now: now,
                                                        quiet: now.timeIntervalSince(inputs.activity.lastOutput))
            }
            if details?.text != detailsText || details?.width != available {
                details = (detailsText, available, raster(ActivityDetails(text: detailsText, ink: detailsInk), width: available))
            }
            guard let metadata = details?.raster else { return }
            let positions = ActivityLineLayout(width: bounds.width, height: bounds.height,
                wordWidth: wordWidth, wordBaseline: current.baseline,
                detailsWidth: metadata.size.width, detailsHeight: metadata.size.height,
                detailsBaseline: metadata.baseline, dots: showsDots, rightToLeft: inputs.layoutDirection == .rightToLeft)
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            defer { CATransaction.commit() }
            if previous != nil {
                // Width changes can change truncation during a transition.
                // Keep the existing word-only SwiftUI effects for these few
                // frames; settled words never enter this renderer.
                transition = raster(ActivityWord(frame: frame, dots: false, ink: textInk).font(.style(.body))
                    .frame(width: wordWidth, height: 16), width: wordWidth, padding: 8)
                for word in words { word.raster.image = nil }
                installWord(transition, in: positions.word)
            } else {
                transition = nil
                if current.image == nil {
                    let replacement = raster(ActivityWordText(content: frame.current, ink: textInk).font(.style(.body))
                        .frame(height: 16), width: room, padding: 8)
                    words = [(frame.current, room, replacement)]
                    installWord(replacement, in: positions.word)
                } else { installWord(current, in: positions.word) }
            }
            install(metadata, on: detailsLayer, at: positions.details.origin)
            displayLayer.frame = positions.display
            let quiet = now.timeIntervalSince(inputs.activity.lastOutput)
            let display = showsDots ? ticker.display(at: now, quiet: quiet, sinceWord: frame.elapsed)
                : ActivityDisplay.State()
            cursorOffLayer.isHidden = display.cursor
            for (i, column) in columns.enumerated() {
                column.isHidden = i >= DotMark.columns && !display.cursor
                column.opacity = Float(ActivityDisplayMotion.opacity(level: display.level,
                    lit: ActivityDisplayMotion.column(i, sinceWord: display.sinceWord)))
            }
            for (i, dot) in dots.enumerated() {
                dot.isHidden = !showsDots
                let motion = SpinnerMotion.dot(i, phase: frame.phase ?? 0)
                let slot = inputs.layoutDirection == .rightToLeft ? 2 - i : i
                dot.frame = CGRect(x: positions.dots.minX + CGFloat(slot) * 6,
                                   y: positions.dots.minY - motion.lift, width: 3.5, height: 3.5)
                dot.opacity = Float(motion.opacity)
            }
        }

        private func word(_ content: SpinnerLine.Content, room: CGFloat) -> ActivityRaster {
            if let cached = words.first(where: { $0.content == content && $0.width == room }) { return cached.raster }
            words.removeAll { $0.content == content }
            let image = raster(ActivityWordText(content: content, ink: textInk).font(.style(.body)).frame(height: 16),
                               width: room, padding: 8)
            words.append((content, room, image))
            return image
        }

        private func raster(_ view: some View, width: CGFloat, padding: CGFloat = 0) -> ActivityRaster {
            guard width > 0 else { return ActivityRaster(padding: padding) }
            textRenders += 1
            let span = Perf.begin("activity.text", log: false)
            defer { Perf.end(span) }
            let result = ActivityRaster(padding: padding)
            let renderer = ImageRenderer(content: ActivityRasterLayout(result: result) {
                view.lineLimit(1).monospacedDigit()
            }
            .padding(padding)
            .environment(\.colorScheme, inputs.colorScheme)
            .environment(\.font, inputs.font)
            .environment(\.layoutDirection, inputs.layoutDirection)
            .environment(\.locale, inputs.locale))
            renderer.proposedSize = ProposedViewSize(width: width + 2 * padding, height: nil)
            renderer.scale = window?.backingScaleFactor ?? 1
            result.image = renderer.cgImage
            return result
        }

        private func installWord(_ raster: ActivityRaster?, in slot: CGRect) {
            var point = slot.origin
            // Truncation can return a glyph run narrower than its proposal.
            // Its leading edge is the right edge in a right-to-left row.
            if inputs.layoutDirection == .rightToLeft, let raster {
                point.x += slot.width - raster.size.width
            }
            install(raster, on: wordLayer, at: point)
        }

        private func install(_ raster: ActivityRaster?, on target: CALayer, at point: CGPoint) {
            guard let raster else { target.contents = nil; return }
            let scale = window?.backingScaleFactor ?? 1
            if target.contentsScale != scale { target.contentsScale = scale }
            if let image = raster.image {
                let installed = target.contents as AnyObject?
                if installed !== image { target.contents = image }
            } else if target.contents != nil { target.contents = nil }
            let frame = CGRect(x: point.x - raster.padding, y: point.y - raster.padding,
                               width: raster.size.width + 2 * raster.padding,
                               height: raster.size.height + 2 * raster.padding)
            if target.frame != frame { target.frame = frame }
        }

        private func makePaths() {
            let lit = [Set(DotMark.s.map { $0.column * 8 + $0.row }),
                       Set(DotMark.cursor.map { $0.column * 8 + $0.row })]
            let unlit = CGMutablePath(), cursor = CGMutablePath()
            let paths = columns.map { _ in CGMutablePath() }
            for cell in 0..<2 {
                for column in 0..<DotMark.columns {
                    for row in 0..<DotMark.rows {
                        let p = DotGrid.activityDisplay.center(cell: cell, column: column, row: row)
                        let r = DotGrid.activityDot
                        let rect = CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r)
                        if lit[cell].contains(column * 8 + row) {
                            paths[cell * DotMark.columns + column].addEllipse(in: rect)
                            if cell == 1 { cursor.addEllipse(in: rect) }
                        } else { unlit.addEllipse(in: rect) }
                    }
                }
            }
            unlitLayer.path = unlit
            cursorOffLayer.path = cursor
            for (column, path) in zip(columns, paths) { column.path = path }
            for dot in dots { dot.path = CGPath(ellipseIn: CGRect(x: 0, y: 0, width: 3.5, height: 3.5), transform: nil) }
        }

        private func applyColors() {
            let scale = window?.backingScaleFactor ?? 1
            for child in [displayLayer, litLayer, unlitLayer, cursorOffLayer] + columns + dots {
                child.contentsScale = scale
            }
            let dark = inputs.colorScheme == .dark
            let name: NSAppearance.Name = inputs.contrast == .increased
                ? (dark ? .accessibilityHighContrastDarkAqua : .accessibilityHighContrastAqua)
                : (dark ? .darkAqua : .aqua)
            let appearance = NSAppearance(named: name) ?? effectiveAppearance
            appearance.performAsCurrentDrawingAppearance {
                let ink = (NSColor(named: "ink") ?? .labelColor).cgColor
                textInk = Color(cgColor: ink)
                detailsInk = Color(cgColor: (NSColor(named: "dim") ?? .secondaryLabelColor).cgColor)
                for column in columns { column.fillColor = ink }
                unlitLayer.fillColor = ink
                cursorOffLayer.fillColor = ink
                unlitLayer.opacity = Float(ActivityDisplayMotion.unlit)
                cursorOffLayer.opacity = Float(ActivityDisplayMotion.unlit)
                litLayer.shadowColor = ink
                litLayer.shadowRadius = 1.2
                litLayer.shadowOffset = .zero
                litLayer.shadowOpacity = dark ? 1 : 0
                for dot in dots { dot.fillColor = (NSColor(named: "green") ?? NSColor.systemGreen).cgColor }
            }
        }

        // The transcript still owns drag selection and scrolling over the row.
        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        private struct Style: Equatable {
            let font: Font?
            let locale: Locale
            let direction: LayoutDirection
            let scheme: ColorScheme
            let contrast: ColorSchemeContrast
            let size: CGSize
            let scale: CGFloat
            let appearance: String

            init(inputs: ActivityAnimation.Inputs, size: CGSize, scale: CGFloat, appearance: String) {
                font = inputs.font
                locale = inputs.locale
                direction = inputs.layoutDirection
                scheme = inputs.colorScheme
                contrast = inputs.contrast
                self.size = size
                self.scale = scale
                self.appearance = appearance
            }
        }

        private struct DetailsKey: Equatable {
            let turn: Int
            let quiet: Int
            let tools: Int
            let context: Int?
            let note: String
            let esc: Bool
            let waiting: Bool
            init(inputs: ActivityAnimation.Inputs, now: Date) {
                turn = Int(now.timeIntervalSince(inputs.activity.turnStarted))
                quiet = Int(now.timeIntervalSince(inputs.activity.lastOutput))
                tools = inputs.activity.tools
                context = inputs.activity.contextAdded
                note = inputs.activity.note
                esc = inputs.escCancels
                waiting = inputs.activity.waitingForYou
            }
        }
    }
}

/// Only two word measurements and the current metadata survive a frame.
/// During a transition the word images give way to its temporary image.
nonisolated private final class ActivityRaster: Sendable {
    private struct State: Sendable {
        var image: CGImage?
        var size = CGSize.zero
        var idealWidth: CGFloat = 0
        var baseline: CGFloat = 0
    }

    // Layout is Sendable and SwiftUI may measure it off the main actor.
    // The host reads only after rendering; the lock also protects that
    // handoff without asserting that SwiftUI always measures on one thread.
    private let state = Mutex(State())
    let padding: CGFloat

    var image: CGImage? {
        get { state.withLock { $0.image } }
        set { state.withLock { $0.image = newValue } }
    }
    var size: CGSize { state.withLock { $0.size } }
    var idealWidth: CGFloat { state.withLock { $0.idealWidth } }
    var baseline: CGFloat { state.withLock { $0.baseline } }

    func measure(size: CGSize, idealWidth: CGFloat, baseline: CGFloat) {
        state.withLock {
            $0.size = size
            $0.idealWidth = idealWidth
            $0.baseline = baseline
        }
    }
    init(padding: CGFloat) { self.padding = padding }
}

/// ImageRenderer supplies the actual SwiftUI baseline and truncation. No
/// observable state is changed while this private rendering graph lays out.
private struct ActivityRasterLayout: SwiftUI.Layout {
    let result: ActivityRaster
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let text = subviews.first else { return .zero }
        let d = text.dimensions(in: proposal)
        let size = CGSize(width: d.width, height: d.height)
        result.measure(size: size, idealWidth: text.sizeThatFits(.unspecified).width,
                       baseline: d[.firstTextBaseline])
        return size
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, anchor: .topLeading, proposal: proposal)
    }
}
