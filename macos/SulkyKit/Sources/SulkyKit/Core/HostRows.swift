import Foundation

/// The host rows of Settings › Daemon for a daemon on another machine (board
/// 805): the push-credential check's states grouped for the summary row and
/// the per-project card, the forge host a hint names, the service and
/// linger facts, and the key store. Words and colours are the view's; this
/// holds the decisions.
public enum HostRows {
    /// A push check's state (`CredentialCheck.state`); an unknown word from a
    /// newer daemon counts as `.unreachable`, the state that asks for a look.
    public enum Access: Int, Sendable, Comparable {
        case ok, noOrigin, passphrase, missing, unreachable

        public init(state: String) {
            switch state {
            case "ok": self = .ok
            case "no_origin": self = .noOrigin
            case "passphrase": self = .passphrase
            case "missing": self = .missing
            default: self = .unreachable
            }
        }

        public static func < (a: Access, b: Access) -> Bool { a.rawValue < b.rawValue }
    }

    /// One repository's line in the per-project card.
    public struct Line: Sendable, Equatable, Identifiable {
        public var id: String { project + "\u{0}" + repo }
        /// The project, or `project/repo` when the project has several repos.
        public var label: String
        public var project: String
        public var repo: String
        public var access: Access
        public var remote: String
        /// The forge host of `remote` ("gitlab.example.com"), for the hint.
        public var forgeHost: String?
        /// git's own line, verbatim.
        public var detail: String
    }

    /// The projects in one state.
    public struct Group: Sendable, Equatable {
        public var access: Access
        public var projects: [String]
    }

    /// The card's lines, in the daemon's order, and the summary: the
    /// projects per state (a project with repos in two states counts in the
    /// worse one), best state first, each project once.
    public struct Credentials: Sendable, Equatable {
        public var lines: [Line]
        public var summary: [Group]
    }

    /// The answer of `system.check` with `credentials: true`.
    public struct Entry: Sendable {
        public var project: String
        public var repo: String
        public var remote: String
        public var state: String
        public var detail: String

        public init(project: String, repo: String, remote: String = "", state: String, detail: String = "") {
            self.project = project
            self.repo = repo
            self.remote = remote
            self.state = state
            self.detail = detail
        }
    }

    public static func credentials(_ entries: [Entry]) -> Credentials {
        var perProject: [String: Int] = [:]
        for e in entries { perProject[e.project, default: 0] += 1 }
        let lines = entries.map { e in
            Line(label: perProject[e.project, default: 1] > 1 ? e.project + "/" + e.repo : e.project,
                 project: e.project, repo: e.repo, access: Access(state: e.state), remote: e.remote,
                 forgeHost: forgeHost(of: e.remote), detail: e.detail)
        }
        var worst: [String: Access] = [:]
        var order: [String] = []
        for l in lines {
            if worst[l.project] == nil { order.append(l.project) }
            worst[l.project] = max(worst[l.project] ?? .ok, l.access)
        }
        var summary: [Group] = []
        for access in [Access.ok, .noOrigin, .passphrase, .missing, .unreachable] {
            let names = order.filter { worst[$0] == access }
            if !names.isEmpty { summary.append(Group(access: access, projects: names)) }
        }
        return Credentials(lines: lines, summary: summary)
    }

    /// The host in a git remote: `https://host/…`, `ssh://git@host:22/…`,
    /// `git@host:path`. nil for a local path or anything else.
    public static func forgeHost(of remote: String) -> String? {
        let r = remote.trimmingCharacters(in: .whitespaces)
        if let schemeEnd = r.range(of: "://") {
            var rest = r[schemeEnd.upperBound...]
            if let slash = rest.firstIndex(of: "/") { rest = rest[..<slash] }
            if let at = rest.lastIndex(of: "@") { rest = rest[rest.index(after: at)...] }
            if let colon = rest.firstIndex(of: ":") { rest = rest[..<colon] }
            return rest.isEmpty ? nil : String(rest)
        }
        // scp-like: [user@]host:path, not a path.
        guard !r.hasPrefix("/"), !r.hasPrefix("."), let colon = r.firstIndex(of: ":") else { return nil }
        var host = r[..<colon]
        if let at = host.lastIndex(of: "@") { host = host[host.index(after: at)...] }
        return host.isEmpty || host.contains("/") ? nil : String(host)
    }

    // MARK: Service and linger

    /// What the Service row says, from `system.check`.
    public struct Service: Sendable, Equatable {
        public enum Kind: Sendable, Equatable {
            /// The unit `sulky install` wrote.
            case userService
            /// Started by hand or by another supervisor.
            case manual
            /// Another owner (the macOS app): no row.
            case other
        }

        public var kind: Kind
        public var linger: HostSetupPlan.Linger

        /// Copy Linger Command is offered while a user service has linger off.
        public var offersLingerCommand: Bool { kind == .userService && linger == .off }
    }

    /// `owner` is `SystemCheckResult.owner`; `lingerItem` is the check item
    /// with id "linger", status `ok`, `info` or `warn`. Without that item
    /// (not Linux, no loginctl) linger is unknown.
    public static func service(owner: String, lingerItemStatus: String?) -> Service {
        let kind: Service.Kind = owner == "install" ? .userService : owner == "manual" ? .manual : .other
        let linger: HostSetupPlan.Linger
        switch lingerItemStatus {
        case nil: linger = .unknown
        case "ok": linger = .on
        default: linger = .off
        }
        return Service(kind: kind, linger: linger)
    }

    /// "~/.local/bin/sulky" for a path under `home`, else the path itself.
    public static func tilde(_ path: String, home: String) -> String {
        guard !home.isEmpty, path.hasPrefix(home + "/") else { return path }
        return "~" + path.dropFirst(home.count)
    }
}
