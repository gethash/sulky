import AppKit

/// The approval shortcuts (⌘↩, ⇧⌘↩, ⌘⌫) are key equivalents, which AppKit
/// offers the window and the menu before a text field sees the key. While
/// the person types they belong to the text: ⌘⌫ deletes to the line's start
/// and no approval is answered by accident. A click still answers.
enum TypingGuard {
    /// True if the key that triggered the action belongs to a text field.
    static func swallows(deleteToLineStart: Bool = false) -> Bool {
        guard NSApp.currentEvent?.type == .keyDown,
              let text = NSApp.keyWindow?.firstResponder as? NSTextView, text.isEditable else { return false }
        if deleteToLineStart { text.deleteToBeginningOfLine(nil) }
        return true
    }

    /// True if the key belongs to a text field; it gets the key as if no
    /// menu item had it (⌥↑ ⌥↓ move by paragraph there, not between
    /// subagents).
    static func handsBack() -> Bool {
        guard let e = NSApp.currentEvent, e.type == .keyDown,
              let text = NSApp.keyWindow?.firstResponder as? NSTextView, text.isEditable else { return false }
        text.keyDown(with: e)
        return true
    }
}
