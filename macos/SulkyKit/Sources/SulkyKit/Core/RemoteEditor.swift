import Foundation

/// Opening a file of a daemon on another machine in an editor on this Mac
/// (boards 511 and 523): the bundled sulky's hidden `editor argv` looks the
/// editors up here and prints the command that opens the folder over ssh;
/// the app only builds the call, reads the answer and runs it.
public enum RemoteEditorCommand {
    /// What `sulky editor argv` prints on success: one line of JSON.
    public struct Resolved: Equatable, Sendable, Decodable {
        public var id: String
        public var editor: String
        public var argv: [String]
        public var remote: Bool

        public init(id: String, editor: String, argv: [String], remote: Bool = true) {
            (self.id, self.editor, self.argv, self.remote) = (id, editor, argv, remote)
        }

        /// How the editor is told to go over ssh, for the note beside the
        /// Settings pop-up: `ssh-remote+devbox` (the VS Code family),
        /// `ssh://devbox` (Zed); nil when the command shows neither.
        public func form(host: String) -> String? {
            if argv.contains("ssh-remote+" + host) { return "ssh-remote+" + host }
            if argv.contains(where: { $0.hasPrefix("ssh://" + host + "/") }) { return "ssh://" + host }
            return nil
        }
    }

    /// The command's answer.
    public enum Outcome: Equatable, Sendable {
        case resolved(Resolved)
        /// Why none opens, in the command's words (“GoLand cannot open
        /// files on another machine”).
        case unavailable(String)

        public var resolved: Resolved? {
            if case .resolved(let r) = self { return r }
            return nil
        }

        public var reason: String? {
            if case .unavailable(let r) = self { return r }
            return nil
        }
    }

    /// The arguments after the bundled sulky's path. `pref` is the daemon's
    /// `[editor] remote` (`auto`, `off` or an editor id): passed always, so
    /// the command never dials the daemon. `editor` names one for this call
    /// (a probe). `folders` and `codeWorkspace` are what `workspace.open`
    /// returned for a workspace with several repos.
    public static func arguments(host: String, pref: String, editor: String = "", folders: [String] = [], codeWorkspace: String = "",
                                 folder: String, file: String = "", line: Int = 0) -> [String] {
        var out = ["editor", "argv", "--remote", host, "--remote-pref", pref.isEmpty ? "auto" : pref]
        if !editor.isEmpty { out += ["--editor", editor] }
        for f in folders { out += ["--folder", f] }
        if !codeWorkspace.isEmpty { out += ["--code-workspace", codeWorkspace] }
        // A path that starts with '-' is the folder, not an option.
        out += ["--", folder]
        if !file.isEmpty { out.append(line > 0 ? "\(file):\(line)" : file) }
        return out
    }

    /// The command's exit status and what it printed (stdout and stderr
    /// together): the JSON line on 0, else the reason after `sulky: `.
    public static func parse(status: Int32, output: String) -> Outcome {
        let lines = output.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        if status == 0 {
            for line in lines.reversed() where line.hasPrefix("{") {
                if let r = try? JSONDecoder().decode(Resolved.self, from: Data(line.utf8)), !r.argv.isEmpty { return .resolved(r) }
            }
            return .unavailable("the editor command answered nothing usable")
        }
        let last = lines.last ?? "exit \(status)"
        return .unavailable(last.hasPrefix("sulky: ") ? String(last.dropFirst("sulky: ".count)) : last)
    }

    /// The reason without the editor's own name and verb in front, to
    /// stand beside the name: “VS Code is not installed on this machine”
    /// reads “not installed on this machine”.
    public static func shortReason(_ reason: String, name: String) -> String {
        var r = reason
        if !name.isEmpty, r.hasPrefix(name + " ") { r = String(r.dropFirst(name.count + 1)) }
        if r.hasPrefix("is ") { r = String(r.dropFirst(3)) }
        return r
    }
}

/// The “Editor on devbox” pop-up of Settings › Daemon (board 523): what
/// Automatic would pick, the editors that open files over ssh, the ones
/// that cannot and why, Off. `probes` holds the command's answer per
/// choice, keyed by `auto` or the editor's id (`EditorInfo.remote` says
/// which editors have a remote form at all).
public struct RemoteEditorChoices: Equatable, Sendable {
    public struct Item: Equatable, Sendable {
        public var id: String
        public var name: String
        /// Why it cannot open files on another machine from here, in the
        /// command's words; nil for an editor that can.
        public var reason: String?
    }

    /// The line beside the pop-up.
    public enum Note: Equatable, Sendable {
        /// The command's form: `ssh-remote+devbox`.
        case via(String)
        /// What opens has no recognizable form.
        case opens
        /// Nothing opens; the command's reason.
        case none(reason: String)
        /// The setting is off.
        case off
        /// Not probed yet.
        case unknown
    }

    /// What Automatic picks, nil when nothing here opens files over ssh.
    public var automatic: RemoteEditorCommand.Resolved?
    /// Editors with a remote form that work here.
    public var opens: [Item]
    /// Editors with a remote form that are not installed here, or have no
    /// command to start.
    public var unavailable: [Item]
    /// Editors without a remote form (the app words why: no reason here).
    public var noForm: [Item]
    /// `auto`, `off` or an editor's id.
    public var selection: String
    public var note: Note

    public init(_ c: EditorConfig, probes: [String: RemoteEditorCommand.Outcome], host: String) {
        let pref = c.remote.isEmpty ? "auto" : c.remote
        selection = pref
        automatic = probes["auto"]?.resolved
        var opens: [Item] = [], unavailable: [Item] = [], noForm: [Item] = []
        for e in c.known {
            if !e.remote {
                noForm.append(Item(id: e.id, name: e.name, reason: nil))
            } else if let reason = probes[e.id]?.reason {
                unavailable.append(Item(id: e.id, name: e.name, reason: RemoteEditorCommand.shortReason(reason, name: e.name)))
            } else {
                opens.append(Item(id: e.id, name: e.name, reason: nil))
            }
        }
        (self.opens, self.unavailable, self.noForm) = (opens, unavailable, noForm)
        if pref == "off" {
            note = .off
        } else if let o = probes[pref] {
            switch o {
            case .resolved(let r): note = r.form(host: host).map(Note.via) ?? .opens
            case .unavailable(let reason): note = .none(reason: reason)
            }
        } else {
            note = .unknown
        }
    }
}
