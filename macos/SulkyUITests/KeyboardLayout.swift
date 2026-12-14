import Carbon
import Foundation

/// The Mac's keyboard layout, switched from the test runner through Text
/// Input Sources. XCUITest types a key as the key that makes its character
/// on the current layout: on a German layout `[` is ⌥5 and `/` is ⇧7, so
/// ⇧⌘[ and ⌘/ never reach the app's menu as ⇧⌘[ and ⌘/. With the US
/// layout selected they do. Selecting an input source needs no permission;
/// it changes the layout of the whole login session, so a test puts the
/// one it found back (`UITestApp.withUSLayout`). HIToolbox wants its
/// callers on the main thread.
enum KeyboardLayout {
    static let us = "com.apple.keylayout.US"

    /// The current keyboard input source's id
    /// (`com.apple.keylayout.German`).
    @MainActor
    static func current() -> String? {
        guard let source = TISCopyCurrentKeyboardInputSource()?.takeRetainedValue() else { return nil }
        return id(of: source)
    }

    /// Enables (if needed) and selects the input source with this id;
    /// returns the OSStatus of the step that failed, or noErr, and whether
    /// it had to be enabled.
    @MainActor
    @discardableResult
    static func select(_ id: String) -> (status: OSStatus, enabled: Bool) {
        guard let source = find(id, includeAllInstalled: false) ?? find(id, includeAllInstalled: true) else {
            return (OSStatus(paramErr), false)
        }
        var enabled = false
        if !isEnabled(source) {
            let s = TISEnableInputSource(source)
            if s != noErr { return (s, false) }
            enabled = true
        }
        return (TISSelectInputSource(source), enabled)
    }

    /// Disables an input source this runner enabled, so the person's list
    /// of input sources stays as it was.
    @MainActor
    @discardableResult
    static func disable(_ id: String) -> OSStatus {
        guard let source = find(id, includeAllInstalled: false) else { return noErr }
        return TISDisableInputSource(source)
    }

    @MainActor
    private static func find(_ id: String, includeAllInstalled: Bool) -> TISInputSource? {
        let filter = [kTISPropertyInputSourceID as String: id] as CFDictionary
        guard let list = TISCreateInputSourceList(filter, includeAllInstalled)?.takeRetainedValue() as? [TISInputSource] else { return nil }
        return list.first
    }

    @MainActor
    private static func id(of source: TISInputSource) -> String? {
        guard let p = TISGetInputSourceProperty(source, kTISPropertyInputSourceID) else { return nil }
        return Unmanaged<CFString>.fromOpaque(p).takeUnretainedValue() as String
    }

    @MainActor
    private static func isEnabled(_ source: TISInputSource) -> Bool {
        guard let p = TISGetInputSourceProperty(source, kTISPropertyInputSourceIsEnabled) else { return false }
        return CFBooleanGetValue(Unmanaged<CFBoolean>.fromOpaque(p).takeUnretainedValue())
    }
}
