import Foundation

/// Where the Approve Plan card's single keys (Space for Read Plan, `1`–`4`
/// for an option) are heard in the main window. The card never takes
/// focus, so the keys cannot wait for it: they reach it from wherever focus
/// is, unless the place with the keys types them or uses them itself
/// (issue #75, sulky - Mac `4-keyboard.md`).
public enum PlanCardKeys {
    /// What a key does on the card.
    public enum Action: Equatable, Sendable {
        case readPlan
        /// The option at this 1-based position, in the card's order.
        case option(Int)
    }

    /// What has the keys in the main window, as far as the card cares.
    public enum Responder: Equatable, Sendable {
        /// The window itself, or nothing.
        case nothing
        /// Text that can be selected but not typed into (the transcript,
        /// an agent's message): it swallows Space and digits without using
        /// them.
        case readOnlyText
        /// A list (the sidebar's): it takes Space and digits for type
        /// select, which the card's keys win over.
        case list
        /// A field with a cursor: the composer, a search field, a reply.
        case typing
        /// A terminal or the terminal strip: keys go to the shell.
        case terminal
        /// A button or another control with keyboard focus: Space presses it.
        case control
        /// The files sidebar's tree or a file's preview: `1`–`4` switch its
        /// lenses, Space opens Quick Look.
        case files
        /// A view of the window's own (SwiftUI): a fold row, a subagent
        /// tile or a file row may use the key, so it gets it first.
        case view
    }

    /// When the card hears a key.
    public enum Route: Equatable, Sendable {
        /// Before anything else: the responder would only swallow it.
        case now
        /// Only if the responder and its chain leave it unhandled.
        case ifUnhandled
        /// Never: the responder types or uses the key.
        case never
    }

    /// The card's action for a key, nil for every other key. A key with
    /// ⌘, ⌥ or ⌃ is a shortcut, never the card's; Shift is allowed, as for
    /// every single key.
    public static func action(_ characters: String, command: Bool, option: Bool, control: Bool) -> Action? {
        guard !command, !option, !control else { return nil }
        switch characters {
        case " ": return .readPlan
        case "1", "2", "3", "4": return Int(characters).map(Action.option)
        default: return nil
        }
    }

    /// The window itself takes no digit or Space, and does not hand them
    /// on to the end of its chain either, so with nothing focused the card
    /// hears them at once (seen in the VM after the question card's field
    /// gave focus back).
    public static func route(_ responder: Responder) -> Route {
        switch responder {
        case .readOnlyText, .list, .nothing: return .now
        case .view: return .ifUnhandled
        case .typing, .terminal, .control, .files: return .never
        }
    }
}
