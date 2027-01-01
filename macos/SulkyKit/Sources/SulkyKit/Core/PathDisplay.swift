import Foundation

/// Paths as a row shows them (Transcript README, “Paths in rows”; board
/// 15k): relative inside the workspace root, `~/…` under home, `/tmp` and
/// `/var` without macOS's `/private`, and when that is still too long a
/// cut in the middle that keeps the last two segments (folder and file)
/// whole. The full text stays one step away (tooltip, IN card, Copy), so
/// this is only ever for the eye. The TUI applies the same rule.
public struct PathDisplay: Equatable, Sendable {
    /// The workspace's folder, absolute; empty: nothing is relative.
    public var root: String
    /// The person's home folder; empty: no `~`.
    public var home: String

    public init(root: String = "", home: String = NSHomeDirectory()) {
        self.root = Self.unprivate(Self.trimmed(root))
        self.home = Self.unprivate(Self.trimmed(home))
    }

    /// Paths against the daemon's machine: `remoteHome` is nil while the
    /// daemon's files are this Mac's (this Mac's home reads `~`), else the
    /// daemon's home there; empty while unknown, so no path reads `~` by
    /// this Mac's home.
    public init(root: String = "", remoteHome: String?) {
        self.init(root: root, home: remoteHome ?? NSHomeDirectory())
    }

    /// The marker a middle cut leaves in place of the segments it took.
    public static let ellipsis = "…"

    // MARK: One path

    /// `path` without a cut: relative to the root, else `~/…`, `/private`
    /// dropped before `/tmp` and `/var`. The root itself reads “.”. A path
    /// that is not absolute (and not `~`) comes back as it is.
    public func short(_ path: String) -> String {
        guard path.hasPrefix("/") else { return path }
        let p = Self.unprivate(path)
        if !root.isEmpty, root != "/" {
            if p == root || p == root + "/" { return "." }
            if p.hasPrefix(root + "/") { return String(p.dropFirst(root.count + 1)) }
        }
        if !home.isEmpty, home != "/" {
            if p == home { return "~" }
            if p.hasPrefix(home + "/") { return "~" + p.dropFirst(home.count) }
        }
        return p
    }

    /// `path` shortened, then cut in the middle until `fits` accepts it.
    /// The first segment and the last two stay; when even that does not
    /// fit, the result is the shortest form (“…/folder/file”).
    public func cut(_ path: String, fits: (String) -> Bool) -> String {
        let levels = Self.levels(short(path))
        return levels.first(where: fits) ?? levels[levels.count - 1]
    }

    /// `path` cut to at most `max` characters where the rule allows.
    public func cut(_ path: String, max: Int) -> String {
        cut(path, fits: { $0.count <= max })
    }

    /// A path's cuts from none to the most, each one middle segment
    /// shorter. The first segment and the last two stay; at each level the
    /// run of segments taken is the one that saves the most characters
    /// (the later one on a tie, so the start reads as it is), which drops
    /// the long generated names (`-Users-…`, a UUID) before the short
    /// folders a person recognises. A path with no segment to spare has
    /// one level, itself.
    public static func levels(_ path: String) -> [String] {
        let slash = path.hasSuffix("/") && path.count > 1
        let body = slash ? String(path.dropLast()) : path
        let absolute = body.hasPrefix("/")
        var segments = body.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        if absolute { segments.removeFirst() }
        let removable = segments.count - 3
        guard removable > 0 else { return [path] }
        func join(_ s: [String]) -> String { (absolute ? "/" : "") + s.joined(separator: "/") + (slash ? "/" : "") }
        var out = [path]
        for k in 1...removable {
            var best = 1, saved = -1
            for start in 1...(removable - k + 1) {
                let n = segments[start..<(start + k)].reduce(0) { $0 + $1.count }
                if n >= saved { best = start; saved = n }
            }
            out.append(join(Array(segments[..<best]) + [ellipsis] + Array(segments[(best + k)...])))
        }
        // Not even the first segment fits: “…/folder/file”.
        out.append((absolute ? "/" : "") + ellipsis + "/" + segments.suffix(2).joined(separator: "/") + (slash ? "/" : ""))
        return out
    }

    // MARK: Paths inside a text

    /// Every absolute path in `text` (a tool's title, a command) as
    /// `short` gives it; the rest of the text stays as it is.
    public func shortText(_ text: String) -> String {
        Self.replacePaths(in: text) { short($0) }
    }

    /// The text's paths shortened, then cut a step further at each level
    /// (every path with room loses one more middle segment per level),
    /// first the whole text, last its shortest form. The row shows the
    /// first level that fits (`ViewThatFits`, or `fits` below).
    public func textLevels(_ text: String) -> [String] {
        let shortened = shortText(text)
        let paths = Self.pathRanges(in: shortened).map { String(shortened[$0]) }
        guard !paths.isEmpty else { return [shortened] }
        let cuts = Dictionary(paths.map { ($0, Self.levels($0)) }, uniquingKeysWith: { a, _ in a })
        let depth = cuts.values.map(\.count).max() ?? 1
        var out: [String] = []
        for level in 0..<depth {
            let s = Self.replacePaths(in: shortened) { p in
                guard let l = cuts[p] else { return p }
                return l[min(level, l.count - 1)]
            }
            if out.last != s { out.append(s) }
        }
        return out
    }

    /// The text with its paths cut until `fits` accepts it, else its
    /// shortest form.
    public func text(_ text: String, fits: (String) -> Bool) -> String {
        let levels = textLevels(text)
        return levels.first(where: fits) ?? levels[levels.count - 1]
    }

    public func text(_ text: String, max: Int) -> String {
        self.text(text, fits: { $0.count <= max })
    }

    // MARK: A command's leading cd

    /// A command's leading `cd <dir> &&` taken off: the folder and the
    /// rest; nil when it has none (or nothing follows it). The daemon does
    /// the same (`Entry.command`, `Entry.cwd`); this serves titles of calls
    /// it did not split.
    public static func splitCd(_ command: String) -> (dir: String, rest: String)? {
        var s = Substring(command)
        guard s.hasPrefix("cd"), let afterCd = s.dropFirst(2).first, afterCd == " " || afterCd == "\t" else { return nil }
        s = s.dropFirst(2).drop { $0 == " " || $0 == "\t" }
        var dir = ""
        if let q = s.first, q == "\"" || q == "'" {
            let rest = s.dropFirst()
            guard let end = rest.firstIndex(of: q) else { return nil }
            dir = String(rest[..<end])
            guard !dir.isEmpty else { return nil }
            s = rest[rest.index(after: end)...]
        } else {
            let end = s.firstIndex { " \t;&|\"'".contains($0) } ?? s.endIndex
            dir = String(s[..<end])
            guard !dir.isEmpty else { return nil }
            s = s[end...]
        }
        s = s.drop { $0 == " " || $0 == "\t" }
        guard s.hasPrefix("&&") else { return nil }
        let rest = s.dropFirst(2).drop { $0 == " " || $0 == "\t" }
        guard !rest.isEmpty else { return nil }
        return (dir, String(rest))
    }

    /// What an execute row shows: the command without its `cd` and the
    /// folder it ran in (short, nil at the workspace root). `Entry.command`
    /// and `Entry.cwd` when the daemon has them, else the title's own
    /// leading `cd`.
    public func command(_ e: Entry) -> (command: String, dir: String?) {
        let full = CommandInput.command(e)
        if !e.command.isEmpty {
            // The daemon split the cd off already; an older daemon left it in.
            if let s = Self.splitCd(full) { return (s.rest, folder(s.dir)) }
            return (full, folder(e.cwd))
        }
        if let s = Self.splitCd(full) { return (s.rest, folder(s.dir)) }
        return (full, nil)
    }

    /// A command's folder for the row and the facts line: relative to the
    /// root by the same rule, nil when it is the root.
    public func folder(_ dir: String) -> String? {
        let d = dir.trimmingCharacters(in: .whitespaces)
        guard !d.isEmpty, d != ".", d != "./" else { return nil }
        let s = short(d)
        return s == "." ? nil : s
    }

    // MARK: Helpers

    /// `/private/tmp/…` and `/private/var/…` as macOS also names them.
    static func unprivate(_ p: String) -> String {
        for dir in ["/private/tmp", "/private/var"] where p == dir || p.hasPrefix(dir + "/") {
            return String(p.dropFirst("/private".count))
        }
        return p
    }

    static func trimmed(_ p: String) -> String {
        var s = p.trimmingCharacters(in: .whitespaces)
        while s.count > 1, s.hasSuffix("/") { s.removeLast() }
        return s
    }

    /// Where an absolute path may start: the text's start, a space, a
    /// quote, `=`, or an opening bracket. Not after a colon, so a URL's
    /// `//` is never taken for a path.
    static let before: Set<Character> = [" ", "\t", "\n", "\"", "'", "=", "(", "[", "`"]
    /// What ends a path inside a text.
    static let after: Set<Character> = [" ", "\t", "\n", "\"", "'", ")", "]", ",", ";", "|", "&", ">", "<", "`"]

    /// The ranges of absolute paths (`/a/b`, `~/a`) in `text` that have at
    /// least one segment after the slash.
    static func pathRanges(in text: String) -> [Range<String.Index>] {
        var out: [Range<String.Index>] = []
        var i = text.startIndex
        while i < text.endIndex {
            let c = text[i]
            let starts = (c == "/" || (c == "~" && text.index(after: i) < text.endIndex && text[text.index(after: i)] == "/"))
                && (i == text.startIndex || before.contains(text[text.index(before: i)]))
            guard starts else {
                i = text.index(after: i)
                continue
            }
            var j = i
            while j < text.endIndex, !after.contains(text[j]) { j = text.index(after: j) }
            let token = text[i..<j]
            // A lone slash, `//`, and `~/` alone are no paths.
            if token.contains(where: { $0 != "/" && $0 != "~" }) { out.append(i..<j) }
            i = j
        }
        return out
    }

    static func replacePaths(in text: String, _ transform: (String) -> String) -> String {
        let ranges = pathRanges(in: text)
        guard !ranges.isEmpty else { return text }
        var out = ""
        var at = text.startIndex
        for r in ranges {
            out += text[at..<r.lowerBound]
            out += transform(String(text[r]))
            at = r.upperBound
        }
        out += text[at...]
        return out
    }
}

extension CommandInput {
    /// The command as the harness ran it, its leading `cd` included: what
    /// the IN card, Copy Command and ⌘C give. The daemon keeps the command
    /// without its `cd` (`Entry.command`); the title still has it.
    public static func asRun(_ e: Entry) -> String {
        let command = command(e)
        guard !e.command.isEmpty, PathDisplay.splitCd(command) == nil else { return command }
        let first = e.text.components(separatedBy: "\n").first ?? e.text
        var title = first.trimmingCharacters(in: .whitespacesAndNewlines)
        for verb in ["Run ", "Ran ", "Running "] where title.hasPrefix(verb) { title = String(title.dropFirst(verb.count)) }
        if let s = PathDisplay.splitCd(title) {
            let dir = s.dir.contains(where: \.isWhitespace) ? "\"\(s.dir)\"" : s.dir
            return "cd \(dir) && \(command)"
        }
        return command
    }
}
