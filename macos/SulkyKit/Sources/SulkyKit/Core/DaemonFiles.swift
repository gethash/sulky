import Foundation

/// What the transcript may do with a path an agent names (board 301): with
/// the daemon on this Mac everything stays as it is; with the daemon on
/// another machine a host path is never read here, because whatever has
/// that path on this Mac is a different file. A file link inside one of
/// the workspace's repos opens sulky's own file tab, which reads it through
/// the daemon; any other path is inert.
public struct DaemonFiles: Equatable, Sendable {
    /// Whether the daemon's files are this Mac's (`RemoteRule.filesAreLocal`).
    public var local: Bool
    /// The daemon's host for “on <host>”; nil while unknown.
    public var host: String?
    /// The shown workspace's repo folders, absolute, as the daemon names them.
    public var roots: [String]
    /// The shown workspace's ref, for what a link needs it for (a port of
    /// its block).
    public var workspace: String?

    public init(local: Bool = true, host: String? = nil, roots: [String] = [], workspace: String? = nil) {
        self.local = local
        self.host = host
        self.roots = roots
        self.workspace = workspace
    }

    /// What a click on a link does.
    public enum LinkAction: Equatable, Sendable {
        /// As with a local daemon: the browser, the system.
        case asBefore
        /// The file tab of `path` inside the repo at `root`.
        case open(root: String, path: String)
        /// Nothing: a path on the daemon's machine sulky cannot show.
        case inert
        /// `http://localhost:<port>` names the daemon's machine, not this
        /// Mac: the port goes through the app's ssh forward (board 523).
        case forward(port: Int)
    }

    /// The action for a link. Locally, and for a link with a scheme other
    /// than `file` (web links, mail), always `asBefore`. Remote, a
    /// `file://` or absolute-path link opens the file tab when a repo holds
    /// it; it and every other path (relative, `~`) are inert otherwise.
    public func link(_ url: URL) -> LinkAction {
        guard !local else { return .asBefore }
        let path: String
        switch url.scheme?.lowercased() {
        case "file":
            path = url.path(percentEncoded: false)
        case nil:
            path = url.path(percentEncoded: false)
        default:
            return LocalhostLink.port(of: url).map { .forward(port: $0) } ?? .asBefore
        }
        guard path.hasPrefix("/"), let (root, rel) = Self.locate(path, in: roots) else { return .inert }
        return .open(root: root, path: rel)
    }

    /// Whether an image source is a path on the daemon's machine that this
    /// Mac must not read: a `file://` URL or an absolute path, remote only.
    public func imageIsElsewhere(_ source: String) -> Bool {
        guard !local else { return false }
        return Self.isHostPath(source)
    }

    /// A `file://` URL or an absolute path.
    public static func isHostPath(_ source: String) -> Bool {
        source.lowercased().hasPrefix("file://") || source.hasPrefix("/")
    }

    /// The repo that holds `path` (the deepest one when repos nest) and
    /// the path inside it; nil outside every root, for a root itself, and
    /// for a path that is not absolute. `.` and `..` are resolved first, so
    /// a path that climbs out of a root is outside it.
    public static func locate(_ path: String, in roots: [String]) -> (root: String, path: String)? {
        guard let p = normalized(path) else { return nil }
        var best: (root: String, path: String)?
        for root in roots {
            guard let r = normalized(root), r != "/" else { continue }
            guard p.hasPrefix(r + "/") else { continue }
            let rel = String(p.dropFirst(r.count + 1))
            guard !rel.isEmpty else { continue }
            if best.map({ r.count > $0.root.count }) ?? true { best = (root, rel) }
        }
        return best
    }

    /// An absolute path without `.`, `..`, empty segments and a trailing
    /// slash; nil when not absolute.
    static func normalized(_ path: String) -> String? {
        guard path.hasPrefix("/") else { return nil }
        var out: [Substring] = []
        for seg in path.split(separator: "/", omittingEmptySubsequences: true) {
            switch seg {
            case ".": continue
            case "..": if !out.isEmpty { out.removeLast() }
            default: out.append(seg)
            }
        }
        return "/" + out.joined(separator: "/")
    }
}
