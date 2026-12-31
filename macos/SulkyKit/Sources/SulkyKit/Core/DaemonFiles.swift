import Foundation

/// What the transcript may do with a path an agent names (board 301): with
/// the daemon on this Mac everything stays as it is; with the daemon on
/// another machine a host path is never read here, because whatever has
/// that path on this Mac is a different file. A file link inside one of
/// the workspace's repos opens sulky's own file tab, which reads it through
/// the daemon; an image outside them can be downloaded (board 611: the
/// daemon serves an image the message names, `session.image`); any other
/// path is inert.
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
        /// An image outside every repo that the message names: a dialog
        /// offers Download…, `session.image` serves it. `src` is the
        /// path as written.
        case download(src: String)
    }

    /// Where an image of a message is read from.
    public enum ImageSource: Equatable, Sendable {
        /// Web or other URLs, a local daemon: as before, never through the daemon.
        case asBefore
        /// A file inside a repo of the workspace: `workspace.blob`.
        case blob(root: String, path: String)
        /// Any other file of the daemon's machine the message names:
        /// `session.image`, with the source as written.
        case session(src: String)
    }

    /// The extensions `session.image` sends (no SVG).
    public static let imageExtensions: Set<String> = ["png", "jpg", "jpeg", "gif", "webp"]

    /// Whether a path names an image `session.image` could send.
    public static func isImagePath(_ path: String) -> Bool {
        guard let dot = path.lastIndex(of: ".") else { return false }
        return imageExtensions.contains(path[path.index(after: dot)...].lowercased())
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
        if path.hasPrefix("/"), let (root, rel) = Self.locate(path, in: roots) { return .open(root: root, path: rel) }
        // Outside the repos only an image can be fetched, and only as the
        // message wrote it; a `file://` link keeps its URL form.
        guard Self.isImagePath(path) else { return .inert }
        return .download(src: url.absoluteString)
    }

    /// Where an image source of a message comes from. A local daemon and
    /// web URLs: `asBefore`. Another machine's: a file inside a repo goes
    /// through `workspace.blob`, every other file (absolute, `file://`, `~/`
    /// or relative to the session's folder) through `session.image`.
    public func imageSource(_ source: String) -> ImageSource {
        guard !local else { return .asBefore }
        let lower = source.lowercased()
        if lower.hasPrefix("file://") {
            guard let url = URL(string: source) else { return .session(src: source) }
            return located(url.path(percentEncoded: false), src: source)
        }
        if lower.contains("://") || lower.hasPrefix("data:") { return .asBefore }
        if source.hasPrefix("/") { return located(source, src: source) }
        return .session(src: source)
    }

    private func located(_ path: String, src: String) -> ImageSource {
        if let (root, rel) = Self.locate(path, in: roots) { return .blob(root: root, path: rel) }
        return .session(src: src)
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
