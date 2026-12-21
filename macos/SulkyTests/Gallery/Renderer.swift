import AppKit
import SwiftUI
@testable import Sulky

/// Renders a SwiftUI view off screen, as AppKit draws it in a window: an
/// NSHostingView in a borderless window that is never ordered in.
enum Renderer {
    /// The four themes of the design system.
    enum Theme: String, CaseIterable {
        case light, dark, lightHC = "light-hc", darkHC = "dark-hc"

        var appearance: NSAppearance? {
            switch self {
            case .light: NSAppearance(named: .aqua)
            case .dark: NSAppearance(named: .darkAqua)
            case .lightHC: NSAppearance(named: .accessibilityHighContrastAqua)
            case .darkHC: NSAppearance(named: .accessibilityHighContrastDarkAqua)
            }
        }
    }

    /// PNG data of the view at `size` (points; drawn at the screen's scale).
    /// A nil height fits the content to the width.
    static func png<V: View>(_ view: V, width: CGFloat, height: CGFloat?, theme: Theme, ground: Color) -> Data? {
        let root = view
            .frame(width: width, height: height, alignment: .topLeading)
            .background(ground)
            .environment(\.colorScheme, theme == .dark || theme == .darkHC ? .dark : .light)
            .environment(\.controlActiveState, .key)
        let host = NSHostingView(rootView: root)
        let fit = height ?? max(1, host.fittingSize.height)
        let rect = CGRect(x: 0, y: 0, width: width, height: fit)
        // A key window far off screen: controls draw active (the prominent
        // button in `accent`), as in the frontmost window.
        let window = KeyWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.appearance = theme.appearance
        host.appearance = theme.appearance
        window.contentView = host
        host.frame = rect
        NSApp.activate()
        window.orderFrontRegardless()
        window.makeKey()
        // Let SwiftUI lay out, resolve async state (task, onAppear, measured sizes that feed back) and draw.
        for _ in 0..<8 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
        }
        // Sizes measured after the first pass (a table's capped cells) can
        // make the content taller than it fitted at first; a fixed height
        // would then squeeze its texts to their first line. Fit again.
        if height == nil {
            for _ in 0..<3 {
                let now = max(1, host.fittingSize.height)
                guard abs(now - host.frame.height) > 0.5 else { break }
                let grown = CGRect(x: 0, y: 0, width: width, height: now)
                window.setContentSize(grown.size)
                host.frame = grown
                for _ in 0..<4 {
                    host.layoutSubtreeIfNeeded()
                    RunLoop.main.run(until: Date().addingTimeInterval(0.03))
                }
            }
        }
        host.display()
        guard let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { return nil }
        host.cacheDisplay(in: host.bounds, to: rep)
        release(window)
        return rep.representation(using: .png, properties: [:])
    }
}

extension Renderer {
    /// PNG data of a whole window: a titled window with a unified toolbar
    /// (the SwiftUI toolbar bridged through NSHostingController), drawn
    /// with its frame, as on the boards' window mockups.
    static func windowPNG<V: View>(_ view: V, width: CGFloat, height: CGFloat, theme: Theme) -> Data? {
        let root = view
            .environment(\.colorScheme, theme == .dark || theme == .darkHC ? .dark : .light)
            .environment(\.controlActiveState, .key)
        let controller = NSHostingController(rootView: root)
        controller.sceneBridgingOptions = [.toolbars, .title]
        controller.sizingOptions = []
        let rect = CGRect(x: 0, y: 0, width: width, height: height)
        let window = KeyWindow(contentRect: rect, styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
                               backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = theme.appearance
        window.toolbarStyle = .unified
        window.titlebarAppearsTransparent = false
        window.contentViewController = controller
        window.setContentSize(rect.size)
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        NSApp.activate()
        window.orderFrontRegardless()
        window.makeKey()
        for _ in 0..<6 {
            window.contentView?.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        guard let frame = window.contentView?.superview else { return nil }
        frame.display()
        guard let rep = frame.bitmapImageRepForCachingDisplay(in: frame.bounds) else { return nil }
        frame.cacheDisplay(in: frame.bounds, to: rep)
        release(window)
        return rep.representation(using: .png, properties: [:])
    }

    /// Closes the window and tears its SwiftUI graph down now. A closed
    /// window kept its hosting view, and with it the view's attribute
    /// graph: over the whole gallery (every scene in four themes)
    /// AttributeGraph's table ran out of room and aborted the run
    /// (precondition_failure in AG::data::table::grow_region).
    private static func release(_ window: NSWindow) {
        window.orderOut(nil)
        window.contentViewController = nil
        window.contentView = nil
        window.close()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
    }
}

private final class KeyWindow: NSWindow {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { true }
}
