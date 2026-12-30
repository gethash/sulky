import AppKit
import SwiftUI

/// The menu bar, built from the register. Each item runs its command
/// through `run`, which reads the state again when the key is pressed:
/// `disabled` follows the observed model, but nothing captured while the
/// menu was built may decide what an action acts on.
struct MenuCommands: Commands {
    let model: AppModel

    var body: some Commands {
        // The application menu groups updates and settings with installation,
        // uninstall and quit actions.
        CommandGroup(replacing: .appInfo) { items(.app, only: [.about, .checkForUpdates]) }
        CommandGroup(after: .appSettings) { items(.app, only: [.installCLI]) }
        CommandGroup(replacing: .appTermination) {
            item(AppCommand.command(.uninstall))
            // Quit sulky, with ⌥ held: Quit and Stop Daemon.
            let quit = AppCommand.command(.quit)
            let stop = AppCommand.command(.quitAndStopDaemon)
            Button { quit.run(model) } label: { Label { Text(quit.title) } icon: { Image(systemName: "power") } }
                .keyboardShortcut(quit.shortcut?.keyboardShortcut)
                .modifierKeyAlternate(.option) {
                    Button { stop.run(model) } label: { Label { Text(stop.title) } icon: { Image(systemName: "power") } }
                        .disabled(!stop.isEnabled(model))
                }
        }
        CommandGroup(replacing: .newItem) { items(.file) }
        CommandGroup(before: .sidebar) {
            items(.view)
            // The Diff window's commands (4-keyboard.md: every action has a
            // menu item); enabled while a Diff window is key.
            Menu { diffItems } label: { Text("Diff", comment: "Menu: View › Diff") }
            Divider()
        }
        CommandMenu(Text("Go", comment: "Menu")) {
            items(.go)
            // Go › Project: the toolbar's pop-up as a menu; its
            // items are the projects of the moment, so not in the register.
            Divider()
            Menu { ScopePicker(model: model).pickerStyle(.inline).labelsHidden() } label: { Text("Project", comment: "Menu: Go › Project, the scope of Board, Git and Activity") }
        }
        // The Workspace menu groups the agent commands above the workspace
        // commands.
        CommandMenu(Text("Workspace", comment: "Menu")) {
            items(.session)
            Divider()
            items(.workspace)
        }
        CommandMenu(Text("Inbox", comment: "Menu")) {
            item(AppCommand.command(.peek))
            // Inbox › Show: the splits (⌃1–⌃4).
            Menu { items(.inbox, only: Set(InboxSplit.allCases.map(\.command))) } label: { Text("Show", comment: "Menu: Inbox › Show") }
            Divider()
            items(.inbox, except: Set(InboxSplit.allCases.map(\.command)).union([.peek]))
        }
        CommandGroup(before: .windowList) {
            if !AppCommand.items(in: .window).isEmpty {
                items(.window)
                Divider()
            }
        }
        CommandGroup(replacing: .help) { items(.help) }
    }

    /// A menu's ready commands in the register's order. One that shares
    /// its shortcut with another item (Archive… with Deny's ⌘⌫) is listed
    /// too, without the key: a click on it is unambiguous.
    @ViewBuilder private func items(_ menu: MenuID, except: Set<CommandID> = [], only: Set<CommandID>? = nil) -> some View {
        ForEach(AppCommand.all.filter { $0.menu == menu && $0.ready && !except.contains($0.id) && (only?.contains($0.id) ?? true) }) { c in
            if c.owner == nil { item(c) } else { routed(c) }
        }
    }

    /// Keys of the Diff window that are its alone (⌃⌘1–4, ⌥⌘R/U/S) show
    /// here; bare keys it shares with the main window (↑↓, ↩, ⌥↩) stay
    /// routed (RoutedKeys), a key equivalent would take them app-wide.
    @ViewBuilder private var diffItems: some View {
        ForEach(AppCommand.all.filter { $0.scope == .diff && $0.ready }) { c in
            // The view options sit after the layout, behind a separator.
            if c.id == .wrapLines || c.id == .commentLines { Divider() }
            if let k = c.shortcut, k.modifiers.contains(.command), !k.modifiers.intersection([.option, .control]).isEmpty {
                Group {
                    if let on = c.isOn {
                        // Wrap Lines, Unified, Split: a checkmark while it holds.
                        Toggle(isOn: Binding(get: { on(model) }, set: { _ in c.run(model) })) { Text(c.title(for: model)) }
                    } else {
                        Button { c.run(model) } label: { Text(c.title(for: model)) }
                    }
                }
                .keyboardShortcut(k.keyboardShortcut)
                .disabled(!c.isEnabled(model))
            } else {
                routed(c)
            }
        }
    }

    private func routed(_ c: AppCommand) -> some View {
        entry(c, run: { c.run(model) })
            .disabled(!c.isEnabled(model))
    }

    private func item(_ c: AppCommand) -> some View {
        entry(c, run: { AppCommand.dispatch(c, model) })
            .keyboardShortcut(c.shortcut?.keyboardShortcut)
            // Its own state: a shared shortcut reaches the routed command
            // before the menu (RoutedKeys), so a click here runs only this one.
            .disabled(!c.isEnabled(model))
    }

    /// The menu item: a button, or for a command that turns a setting on
    /// and off (`isOn`) a toggle, which the menu draws with a checkmark
    /// while it holds.
    @ViewBuilder private func entry(_ c: AppCommand, run: @escaping () -> Void) -> some View {
        if let on = c.isOn {
            Toggle(isOn: Binding(get: { on(model) }, set: { _ in run() })) { Text(c.title(for: model)) }
        } else {
            Button(action: run) {
                // The observed model: “Show Files” turns into “Show Chat” as
                // Files open.
                if let symbol = c.symbol {
                    Label { Text(c.title(for: model)) } icon: { Image(systemName: symbol) }
                } else {
                    Text(c.title(for: model))
                }
            }
        }
    }
}

extension AppCommand {
    /// Scopes whose keys never act on the session behind an open peek,
    /// palette or new workspace. Typed lists, as the inferred literals
    /// took the type checker too long.
    private static let sessionScopes: [CommandScope] = [.approvalCard, .planCard, .questionCard, .workspace, .queuedLine, .suggestedRule]
    private static let subagentSteps: [CommandID] = [.previousSubagent, .nextSubagent]

    /// Runs a menu item's own command, by click or by its key equivalent.
    static func dispatch(_ c: AppCommand, _ model: AppModel) {
        let keyDown: Bool = NSApp.currentEvent?.type == .keyDown
        // Approval keys pressed while the person types belong to the text
        // (⌘⌫ deletes to the line's start), not to the card. Deny with
        // Reason… is typed in the composer, so it always goes to the card.
        if c.scope == .approvalCard, c.id != .denyWithReason, keyDown,
           TypingGuard.swallows(deleteToLineStart: c.shortcut?.key == .delete) { return }
        if subagentSteps.contains(c.id), TypingGuard.handsBack() { return }
        // While the peek or the palette is open, keys never act on the
        // session behind them (⌘↩ is Send there, ⌘⌫ the text's).
        // New workspace hides the selected session: its keys never answer
        // a card there either.
        let covered: Bool = model.peek.isOpen || model.palette.isKey || model.creating != nil
        if covered, keyDown, sessionScopes.contains(c.scope) { return }
        // The Plan window answers its own plan (Send Back with Reason…): no
        // card of the main window behind it hears ⌘⌫ or Allow.
        if model.keyPlan != nil, keyDown, c.scope == .approvalCard, c.id != .denyWithReason { return }
        // In the Diff window a key shared with one of its own commands (⌘↩
        // Send, ⌘↓ Next File) that cannot run now does nothing: it never
        // answers an approval or switches the main window behind it.
        if model.keyDiff != nil, keyDown {
            if c.scope == .approvalCard { return }
            if let s = c.shortcut, all.contains(where: { $0.scope == .diff && $0.shortcut == s }) { return }
        }
        c.run(model)
    }

    /// The routed command a key event runs now: one with an `owner`, or
    /// one of a window of its own (the Diff window's, in no menu); its
    /// scope is active and it may run.
    static func routed(for event: NSEvent, _ model: AppModel) -> AppCommand? {
        let scopes = model.activeScopes
        return all.first { c in
            (c.owner != nil || (c.menu == .none && c.scope != .main)) && c.ready && scopes.contains(c.scope)
                && c.shortcut?.matches(event) == true && c.isEnabled(model)
        }
    }
}

/// Shortcuts shared with another menu item (⌘⌫: Remove on the queued line,
/// Archive on a workspace; Deny keeps the menu item) are taken before the
/// menu sees them, so the owner's menu item keeps its own enabled state
/// and a click on it never runs another command.
enum RoutedKeys {
    static func install(_ model: AppModel) -> Any? {
        // AppKit calls local monitors on the main thread.
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { @MainActor [weak model] event in
            guard let model else { return event }
            return handle(event, model)
        }
    }

    /// Commands whose keys a text field with the caret keeps.
    private static let textScopes: [CommandScope] = [.workspace, .suggestedRule]
    private static let fileMoves: [CommandID] = [.nextFile, .previousFile]
    private static let transcriptMoves: [CommandID] = [.transcriptTop, .transcriptEnd]

    /// What the monitor does with a key event: nil when it took it. A
    /// function of its own: inside the monitor's closure it took the type
    /// checker too long.
    private static func handle(_ event: NSEvent, _ model: AppModel) -> NSEvent? {
        // The palette's ⌘↩ runs on the next that needs you, never the
        // menu's Allow Once on the window behind it.
        if model.palette.handles(event, model) { return nil }
        // New workspace: ⌘↩ in its field creates, before the menu's
        // Allow Once of the session it hides can take it.
        if let d = model.creating, model.composerFocused, Shortcut(.return).matches(event) {
            Task { await d.composer.sendNow() }
            return nil
        }
        // ⌘W while the terminal strip has focus closes its focused tab
        // (asking while it runs), as in Terminal.app; everywhere else it
        // stays the window's (4-keyboard.md › Conflicts).
        // Only in the main window the strip is in, and never while its
        // rename field has the keys: ⌘W in the Diff, Usage or Settings
        // window is theirs. With the strip focused ⌘W never falls
        // through to closing the window.
        let drawer = model.terminalDrawer
        if drawer.stripFocused, drawer.renamingID == nil, model.keyDiff == nil,
           event.window?.identifier?.rawValue.hasPrefix("main") == true, Shortcut("w").matches(event) {
            if let t = drawer.target { drawer.requestClose(t) }
            return nil
        }
        // ⌘W closes the active file tab. With Chat selected, the window handles the
        // shortcut.
        if model.fileTabInFront, model.keyDiff == nil,
           event.window?.identifier?.rawValue.hasPrefix("main") == true, Shortcut("w").matches(event) {
            AppCommand.command(.closeFileTab).run(model)
            return nil
        }
        // ⇧⇥ from the strip goes back to the composer before SwiftUI's
        // focus loop moves it elsewhere.
        if drawer.stripFocused, drawer.renamingID == nil, event.keyCode == 48,
           event.modifierFlags.intersection([.command, .control, .option, .shift]) == .shift,
           event.window?.identifier?.rawValue.hasPrefix("main") == true {
            NotificationCenter.default.post(name: .focusComposer, object: nil)
            return nil
        }
        // Space on the selected project in the focused sidebar folds it
        // (elsewhere it stays Peek).
        if event.keyCode == 49, event.modifierFlags.intersection(.deviceIndependentFlagsMask).isEmpty,
           event.window?.identifier?.rawValue.hasPrefix("main") == true,
           !((NSApp.keyWindow?.firstResponder as? NSTextView)?.isEditable ?? false),
           model.spaceFoldsSelectedProject() {
            return nil
        }
        // The Approve Plan card's Space and 1–4 reach it from anywhere in
        // the main window (issue #75): at once where focus would only
        // swallow them, otherwise at the end of the window's chain.
        if let window = event.window, PlanCardKeyRoute.isMain(window) {
            PlanCardKeyCatcher.ensure(in: window, model)
            if PlanCardKeyRoute.run(event, model, unhandled: false) { return nil }
        }
        // The Plan window steps through its headings with the transcript's
        // prompt keys (⌥⌘↑ / ⌥⌘↓); its scope is its own, so they are taken here.
        if model.keyPlan != nil, event.window?.identifier?.rawValue.hasPrefix("main") != true {
            for id in [CommandID.previousPrompt, .nextPrompt] {
                let c = AppCommand.command(id)
                if c.shortcut?.matches(event) == true {
                    c.run(model)
                    return nil
                }
            }
        }
        guard let c = AppCommand.routed(for: event, model) else { return event }
        // A workspace key typed in a text field is the text's (⌘⌫
        // deletes to the line's start there). Removing the queued prompt
        // works from the composer too (Composer README: ⌘⌫). Create Rule
        // (⌘↩) waits until you are out of the composer.
        if textScopes.contains(c.scope), let text = NSApp.keyWindow?.firstResponder as? NSTextView, text.isEditable { return event }
        // ⌘↑ and ⌘↓ in a comment being written move in its text.
        if fileMoves.contains(c.id), let text = NSApp.keyWindow?.firstResponder as? NSTextView, text.isEditable { return event }
        // ⌘↑ and ⌘↓ in a text field move in its text; ⌘↓ with the
        // caret at the composer's end, where it would move nothing,
        // goes on to the transcript's end.
        if transcriptMoves.contains(c.id), let text = NSApp.keyWindow?.firstResponder as? NSTextView, text.isEditable {
            let caret = text.selectedRange()
            let atEnd = caret.length == 0 && caret.location >= (text.string as NSString).length
            if !(c.id == .transcriptEnd && model.composerFocused && atEnd) { return event }
        }
        c.run(model)
        return nil
    }
}

extension Shortcut {
    /// Whether a key event is this shortcut.
    func matches(_ e: NSEvent) -> Bool {
        let flags = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
        var mods: EventModifiers = []
        if flags.contains(.command) { mods.insert(.command) }
        if flags.contains(.option) { mods.insert(.option) }
        if flags.contains(.control) { mods.insert(.control) }
        if flags.contains(.shift) { mods.insert(.shift) }
        guard mods == modifiers else { return false }
        switch key {
        case .delete: return e.keyCode == 51
        case .return: return e.keyCode == 36 || e.keyCode == 76
        case .up: return e.keyCode == 126
        case .down: return e.keyCode == 125
        case .escape: return e.keyCode == 53
        case .tab: return e.keyCode == 48
        case .space: return e.keyCode == 49
        case .char(let c): return e.charactersIgnoringModifiers?.lowercased() == String(c).lowercased()
        }
    }
}

/// The TUI's single keys on a list, card, the transcript or the peek:
/// never inside a text field, and only while Settings › Keyboard has them on.
struct SingleKeys: ViewModifier {
    @Environment(AppModel.self) private var model
    var scope: CommandScope = .main
    /// Only this scope's keys: a window of its own (the Diff window) where
    /// the main window's keys would act on something not on screen.
    var only = false

    func body(content: Content) -> some View {
        content.onKeyPress(phases: .down) { press in
            Self.handle(press.characters, modifiers: press.modifiers, model: model, scopes: only ? [scope] : model.activeScopes.union([scope]),
                        firstResponder: NSApp.keyWindow?.firstResponder)
        }
    }

    /// A single key, unless text is being typed: a field inside the view
    /// with the keys (a Board card's Reply…) gets its letters, as
    /// `RoutedKeys` leaves workspace keys to an editable text view.
    static func handle(_ characters: String, modifiers: EventModifiers, model: AppModel, scopes: Set<CommandScope>,
                       firstResponder: NSResponder?) -> KeyPress.Result {
        if let text = firstResponder as? NSTextView, text.isEditable { return .ignored }
        guard model.settings.singleKeyShortcuts, modifiers.subtracting(.shift).isEmpty,
              let c = AppCommand.forKey(characters, scopes: scopes) else { return .ignored }
        guard c.isEnabled(model) else {
            // C or P on your own checkout: the menu item stays disabled, the key
            // says why.
            if c.id == .commit || c.id == .push, model.noteNoGit(model.actionRef) { return .handled }
            return .ignored
        }
        c.run(model)
        return .handled
    }
}

extension View {
    func singleKeys(_ scope: CommandScope = .main, only: Bool = false) -> some View { modifier(SingleKeys(scope: scope, only: only)) }
}
