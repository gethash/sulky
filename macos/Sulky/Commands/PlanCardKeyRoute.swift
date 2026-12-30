import AppKit
import SulkyKit

/// The Approve Plan card's Space (Read Plan) and `1`–`4`, and the question
/// card's `1`–`9`, ↑/↓, Space, ⇥, ↩ and `x`, in the main window (issue #75). The card never takes focus, so its keys cannot wait
/// for it: `RoutedKeys` runs them before dispatch where focus would only
/// swallow them (the transcript, an agent's message, the sidebar's list), and
/// `PlanCardKeyCatcher`, the main window's last responder, runs them when
/// nothing before it used them, so a fold row, a subagent tile, a file row
/// or a focused button keeps its own Space. `PlanCardKeys` holds the rule.
@MainActor
enum PlanCardKeyRoute {
    /// Runs the card's command for `event`. `unhandled`: the responder chain
    /// left the key alone (the catcher); otherwise it has not seen it yet
    /// (the key monitor). True when the key was the card's.
    static func run(_ event: NSEvent, _ model: AppModel, unhandled: Bool) -> Bool {
        guard event.type == .keyDown, let window = event.window, isMain(window), model.settings.singleKeyShortcuts,
              let characters = event.charactersIgnoringModifiers else { return false }
        let scopes = model.activeScopes
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        let command = flags.contains(.command), option = flags.contains(.option), control = flags.contains(.control)
        // The question card (board 317): heard where the plan card's keys
        // are; ↑/↓ only when nothing before used them.
        var c: AppCommand?
        let held = responder(window.firstResponder, model)
        // ⇥ is taken at once wherever it would not type: the window would
        // use it to move focus before the catcher hears it.
        var early = false
        if scopes.contains(.questionCard), let action = QuestionKeys.action(characters, command: command, option: option, control: control) {
            // With the window itself focused nothing else hears them,
            // and the window hands no key on to the catcher.
            if QuestionKeys.onlyIfUnhandled(action), !unhandled, held != .nothing { return false }
            switch action {
            case .pick: c = AppCommand.forKey(characters, scopes: [.questionCard])
            case .send: c = AppCommand.command(.sendAnswer)
            case .skip: c = AppCommand.command(.skipQuestion)
            case .up: c = AppCommand.command(.questionRowUp)
            case .down: c = AppCommand.command(.questionRowDown)
            case .toggle: c = AppCommand.command(.toggleQuestionRow)
            case .other:
                c = AppCommand.command(.questionOtherField)
                early = true
            }
        } else if scopes.contains(.planCard), PlanCardKeys.action(characters, command: command, option: option, control: control) != nil {
            c = AppCommand.forKey(characters, scopes: [.planCard])
        }
        guard let c else { return false }
        let route = PlanCardKeys.route(held)
        guard unhandled || early ? route != .never : route == .now else { return false }
        guard c.isEnabled(model) else { return false }
        c.run(model)
        return true
    }

    /// What has the keys, as far as the card cares.
    static func responder(_ r: NSResponder?, _ model: AppModel) -> PlanCardKeys.Responder {
        if model.terminalDrawer.stripFocused { return .terminal }
        if model.filesHaveFocus { return .files }
        // The transcript itself (not a row inside it) is focusable for
        // reading and swallows Space without using it (seen in the VM).
        // Its rows keep their own focus: a subagent head reports it.
        if model.transcriptFocused, model.focusedHead == nil { return .readOnlyText }
        switch r {
        case nil, is NSWindow: return .nothing
        case let text as NSTextView: return text.isEditable ? .typing : .readOnlyText
        case is TerminalFocusable: return .terminal
        // Only the sidebar's list; another list may use Space in its own
        // key handler (the Changes lens: Quick Look).
        case is NSTableView: return model.sidebarFocused ? .list : .view
        case is NSControl: return .control
        default: return .view
        }
    }

    static func isMain(_ window: NSWindow) -> Bool {
        window.identifier?.rawValue.hasPrefix("main") == true
    }
}

/// The main window's last responder: a key no view used ends here, before
/// the window's own next responder and the system beep. Only the Approve
/// Plan card's keys stop here; every other key goes on unchanged.
@MainActor
final class PlanCardKeyCatcher: NSResponder {
    private weak var model: AppModel?

    init(_ model: AppModel) {
        self.model = model
        super.init()
    }

    required init?(coder: NSCoder) { nil }

    override func keyDown(with event: NSEvent) {
        if let model, PlanCardKeyRoute.run(event, model, unhandled: true) { return }
        super.keyDown(with: event)
    }

    /// Puts a catcher right after `window` in its responder chain, once.
    /// Called for every key of a main window, so a chain that was rebuilt
    /// (a new window controller) gets one again before the key is sent.
    static func ensure(in window: NSWindow, _ model: AppModel) {
        var next = window.nextResponder
        while let r = next {
            if r is PlanCardKeyCatcher { return }
            next = r.nextResponder
        }
        let catcher = PlanCardKeyCatcher(model)
        catcher.nextResponder = window.nextResponder
        window.nextResponder = catcher
    }
}
