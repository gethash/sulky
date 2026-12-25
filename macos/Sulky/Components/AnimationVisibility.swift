import AppKit

/// When a layer-drawn animation may tick: one rule for the activity line
/// and the running tool icons, so neither keeps a timer for a view nobody
/// can see.
extension NSView {
    /// On screen: its window visible, not miniaturized and not occluded,
    /// the view itself not hidden, inside its scroll view's visible part,
    /// and its display awake.
    var isAnimationVisible: Bool {
        window.map { $0.isVisible && !$0.isMiniaturized && $0.occlusionState.contains(.visible) } == true
            && !isHiddenOrHasHiddenAncestor && !visibleRect.isEmpty && bounds.width > 0 && isDisplayAwake
    }

    /// False while the window's display sleeps, which occlusion alone does
    /// not report; true without a screen.
    var isDisplayAwake: Bool {
        guard let screen = window?.screen,
              let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else { return true }
        return CGDisplayIsAsleep(CGDirectDisplayID(number.uint32Value)) == 0
    }

    /// The notifications after which `isAnimationVisible` may have changed.
    static let animationVisibilityNotifications: [Foundation.Notification.Name] = [
        NSWindow.didChangeOcclusionStateNotification, NSWindow.didMiniaturizeNotification,
        NSWindow.didDeminiaturizeNotification, NSWindow.didResizeNotification,
        NSWindow.didChangeScreenNotification,
        NSView.boundsDidChangeNotification, NSView.frameDidChangeNotification,
    ]

    /// The workspace notifications for the display's sleep and wake.
    static let displaySleepNotifications: [Foundation.Notification.Name] = [
        NSWorkspace.screensDidSleepNotification, NSWorkspace.screensDidWakeNotification,
    ]
}
