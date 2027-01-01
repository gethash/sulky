import Foundation

/// What “Open in <editor>” may do and say, from what the daemon found
/// (`config.editor`) and whether its files are on this Mac. One rule for
/// every place that offers it: the Workspace menu keeps its item and turns
/// it off, an inline button or a context item is left out, and the label
/// names the editor. Pure: the words and the drawing stay in the app.
public struct EditorAction: Equatable, Sendable {
    /// The editor the daemon resolved, when this Mac can use it.
    public let usable: Bool
    public let id: String
    /// The editor's name as the daemon returns it (“Zed”, “GoLand”); empty
    /// when none resolves.
    public let name: String
    /// The daemon's machine, when the editor runs here and opens its files
    /// over ssh (board 523): the title then reads “VS Code on devbox”.
    public let onHost: String?

    /// - config: `config.editor`, nil until it arrived or when the call failed.
    /// - legacy: the daemon is older than the setting (no `config.editor`):
    ///   it only knows VS Code, which `workspace.open` opens by the old way.
    /// - remote: the daemon runs on another machine, so an editor found on
    ///   that machine cannot open its files here. What can is the editor on
    ///   this Mac that `sulky editor argv --remote` resolved
    ///   (`remoteEditor`, with the ssh `host` it goes through); without one
    ///   Open in Editor is off.
    public init(config: EditorConfig?, legacy: Bool = false, remote: Bool,
                remoteEditor: RemoteEditorCommand.Outcome? = nil, host: String? = nil) {
        if remote {
            if let r = remoteEditor?.resolved, let host, !host.isEmpty {
                (id, name, usable, onHost) = (r.id, r.editor, true, host)
            } else {
                (id, name, usable, onHost) = ("", "", false, nil)
            }
            return
        }
        onHost = nil
        if let r = config?.resolved, config?.available == true {
            (id, name, usable) = (r.id, r.name, true)
        } else if config == nil, legacy {
            (id, name, usable) = ("vscode", "VS Code", true)
        } else {
            (id, name, usable) = ("", "", false)
        }
    }

    /// The Workspace menu's item (⌘O) works.
    public var menuEnabled: Bool { usable }

    /// An inline button or a context item shows at all.
    public var inlineVisible: Bool { usable }

    /// The editor's name for “Open in %@”; nil gives “Open in Editor”,
    /// which the menu shows disabled.
    public var titleName: String? {
        guard usable, !name.isEmpty else { return nil }
        return onHost.map { "\(name) on \($0)" } ?? name
    }

    /// The editors that take several repos as one `.code-workspace` file;
    /// the others open the folders, so the repo head's tooltip about the
    /// file is only true for this family.
    public static let codeWorkspaceFamily: Set<String> = ["vscode", "grokbuild", "windsurf", "vscodium"]

    public var opensCodeWorkspace: Bool { usable && Self.codeWorkspaceFamily.contains(id) }

    /// The command that opens one file in the editor, for a file that is in
    /// no workspace (a plan the harness wrote): the editor's command, or
    /// `open -a` for one found only as an app. Nova takes `open <file>`.
    /// nil when no editor is usable or the daemon gives none.
    public static func argv(opening file: String, with config: EditorConfig?) -> [String]? {
        guard let r = config?.resolved, config?.available == true, !r.path.isEmpty, !file.isEmpty else { return nil }
        if r.path.hasSuffix(".app") || r.path.hasSuffix(".app/") { return ["open", "-a", r.path, file] }
        if r.id == "nova" { return [r.path, "open", file] }
        return [r.path, file]
    }
}

/// The Editor row of Settings › Daemon: the pop-up's items, what is checked
/// and the one line beside it.
public struct EditorChoices: Equatable, Sendable {
    public struct Item: Equatable, Sendable {
        /// “auto”, or an editor's id.
        public var id: String
        /// For `auto` the first editor found (“Automatic (VS Code)”); nil
        /// when none is found (“Automatic”).
        public var name: String?
        /// False for an editor that is set in config.toml but not installed.
        public var installed: Bool

        public init(id: String, name: String? = nil, installed: Bool = true) {
            (self.id, self.name, self.installed) = (id, name, installed)
        }
    }

    /// What the line beside the pop-up says.
    public enum Note: Equatable, Sendable {
        /// “found: /usr/local/bin/code”.
        case found(path: String)
        /// Automatic and nothing found.
        case noneFound
        /// The set editor is not installed.
        case missing
    }

    /// Automatic, then the editors found in the order Automatic tries them,
    /// then (below a separator) a set editor that is not installed.
    public var items: [Item]
    /// The id of the checked item.
    public var selection: String
    public var note: Note

    public var automatic: Item { items[0] }
    public var found: [Item] { items.dropFirst().filter(\.installed) }
    public var missing: Item? { items.dropFirst().first { !$0.installed } }

    public init(_ c: EditorConfig) {
        let auto = c.name.isEmpty || c.name == "auto"
        selection = auto ? "auto" : c.name
        var items = [Item(id: "auto", name: c.found.first?.name, installed: true)]
        items += c.found.map { Item(id: $0.id, name: $0.name, installed: true) }
        if !auto, !c.found.contains(where: { $0.id == c.name }) {
            let label = !c.nameLabel.isEmpty ? c.nameLabel : c.known.first { $0.id == c.name }?.name ?? c.name
            items.append(Item(id: c.name, name: label, installed: false))
        }
        self.items = items
        if let r = c.resolved, c.available {
            note = .found(path: r.path)
        } else {
            note = auto ? .noneFound : .missing
        }
    }
}
