import Foundation

/// Lines of a file as a reference for the composer. The composer rework
/// takes it from `AppModel.pendingReference` as an inline token; until then
/// the composer gets its text.
public struct FileReference: Equatable, Hashable, Sendable {
    /// The repo's short name (“web”), "" when the workspace names none.
    public let repo: String
    /// Relative to the repo.
    public let path: String
    /// 1-based, both included; 0 for the whole file.
    public var from = 0
    public var to = 0

    public init(repo: String, path: String, from: Int = 0, to: Int = 0) {
        self.repo = repo
        self.path = path
        self.from = from
        self.to = to
    }

    /// “@web/src/cart/tax.ts:15-24”, “@web/src/cart/tax.ts:4”, or the file.
    public var text: String {
        var s = "@" + (repo.isEmpty ? path : repo + "/" + path)
        if from > 0 { s += ":\(from)" + (to > from ? "-\(to)" : "") }
        return s
    }

    /// “15–24” as the selection bar names the lines.
    public var lines: String { to > from ? "\(from)–\(to)" : "\(from)" }
}

/// The files sidebar's four lenses: git against
/// the base branch, what the agent read or edited, the repos, a search in
/// the files' contents.
public enum FileLens: String, CaseIterable, Hashable, Sendable {
    case changed, agent, all, search
}

/// Who changed a file since the agent last saw it, and when, from
/// `FileReadInfo.changed_by` and `.changed_at` (or a listing's entry): the
/// stale card's and the Agent lens's “Changed by … · 5m ago”.
public struct FileChange: Equatable, Sendable {
    public enum Writer: Equatable, Sendable {
        /// Nobody sulky can name (`changed_by` empty): a terminal, the
        /// person, another program, or something after sulky's last edit.
        case outside
        /// A later call of the session's own agent.
        case agent
        /// One of the session's subagents (its id).
        case subagent(String)
        /// A session of a workspace (its ref): another one on the same
        /// folder, or an earlier run of this one.
        case workspace(String)
    }

    public let writer: Writer
    /// The file's modification time (unix ms).
    public let at: Int

    public init(writer: Writer, at: Int) {
        self.writer = writer
        self.at = at
    }

    /// What a stale row says about its change, for the agent's session
    /// `session`; nil when it is not stale, or when the daemon did not say
    /// when (one from before `changed_at`, which sets it on every stale
    /// row): then nobody is named, not even “outside sulky”.
    public static func of(stale: Bool, at: Int, by: FileWriter?, session: String) -> FileChange? {
        guard stale, at > 0 else { return nil }
        guard let by, !by.session.isEmpty else { return FileChange(writer: .outside, at: at) }
        if by.session == session { return FileChange(writer: by.subagent.isEmpty ? .agent : .subagent(by.subagent), at: at) }
        return FileChange(writer: .workspace(by.workspace), at: at)
    }
}

/// A file the agent read or edited this session, from `session.files_read`
/// (one row per tool call and path), folded to one per file.
public struct SeenFile: Equatable, Identifiable, Sendable {
    public let repo: WorkspaceRepo
    /// Relative to the repo.
    public let path: String
    /// The newest call's seq: the Agent lens lists newest first.
    public var seq: Int
    /// The turns (by the seq that ended each, 0 while it runs) of the last
    /// read and the last edit; nil when there was none.
    public var readTurn: Int?
    public var editTurn: Int?
    /// The file changed after the agent's newest read or edit.
    public var stale: Bool
    /// When it saw it last (unix ms).
    public var ts: Int
    /// Who changed it since, and when; nil when it is not stale or the
    /// daemon did not say.
    public var change: FileChange?

    public init(repo: WorkspaceRepo, path: String, seq: Int, readTurn: Int? = nil, editTurn: Int? = nil, stale: Bool, ts: Int, change: FileChange? = nil) {
        self.repo = repo
        self.path = path
        self.seq = seq
        self.readTurn = readTurn
        self.editTurn = editTurn
        self.stale = stale
        self.ts = ts
        self.change = change
    }

    public var id: String { FileTree.key(repo.path, path) }
    public var name: String { (path as NSString).lastPathComponent }

    /// Folds the daemon's rows per file; rows whose repo is not one of the
    /// workspace's are left out. Newest first. `session`: whose rows they
    /// are (`SessionFilesReadResult.session`), to tell its own later calls
    /// from another session's.
    public static func list(_ rows: [FileReadInfo], repos: [WorkspaceRepo], session: String = "") -> [SeenFile] {
        var byKey: [String: SeenFile] = [:]
        for r in rows.sorted(by: { $0.seq < $1.seq }) where !r.rel.isEmpty {
            guard let repo = FileBrowsing.repo(r.repo, in: repos) else { continue }
            let key = FileTree.key(repo.path, r.rel)
            var f = byKey[key] ?? SeenFile(repo: repo, path: r.rel, seq: r.seq, stale: r.stale, ts: r.ts)
            f.seq = r.seq
            f.ts = r.ts
            // The newest call decides: an edit after an outside change
            // brings the agent's copy up to date again.
            f.stale = r.stale
            f.change = FileChange.of(stale: r.stale, at: r.changedAt, by: r.changedBy, session: session)
            if r.kind == "edit" { f.editTurn = r.turn } else { f.readTurn = r.turn }
            byKey[key] = f
        }
        return byKey.values.sorted { $0.seq > $1.seq }
    }
}

/// `session.files_read` by whose call a row was: the agent's own and each
/// subagent's (`FileReadInfo.subagent`), for the Agent lens's sections.
/// Rows without a subagent ID are attributed to the parent agent.
public struct SeenByCaller: Equatable, Sendable {
    public let rows: [FileReadInfo]
    public let repos: [WorkspaceRepo]
    /// Whose rows they are (`SessionFilesReadResult.session`).
    public let session: String

    public init(rows: [FileReadInfo], repos: [WorkspaceRepo], session: String = "") {
        self.rows = rows
        self.repos = repos
        self.session = session
    }

    /// When the first row naming a subagent was taken (unix ms): from
    /// then on the daemon said whose call each row was.
    public var attributedSince: Int? { rows.filter { !$0.subagent.isEmpty }.map(\.ts).min() }

    /// A subagent's files as its own calls left them; nil when its calls
    /// were recorded without its id: no row names it, and it started
    /// before any row named a subagent (a subagent that started later and
    /// has no finished call yet has none).
    public func of(_ id: String, startedAt: Int) -> [SeenFile]? {
        let own = rows.filter { $0.subagent == id }
        if own.isEmpty {
            guard let since = attributedSince, startedAt >= since else { return nil }
        }
        return SeenFile.list(own, repos: repos, session: session)
    }

    /// The agent's own files, with those of every subagent not in
    /// `attributed` (one the lens does not know, or whose rows carry no
    /// id): they stay with the agent as before.
    public func own(attributed: Set<String>) -> [SeenFile] {
        SeenFile.list(rows.filter { $0.subagent.isEmpty || !attributed.contains($0.subagent) }, repos: repos, session: session)
    }
}

/// The preview's file: its content with the turns that wrote its lines.
public struct BrowserFile: Equatable, Sendable {
    public let repo: WorkspaceRepo
    public let path: String
    public var content: FileContent?
    public var error = ""

    public init(repo: WorkspaceRepo, path: String, content: FileContent? = nil, error: String = "") {
        self.repo = repo
        self.path = path
        self.content = content
        self.error = error
    }

    public var id: String { FileTree.key(repo.path, path) }
    public var name: String { (path as NSString).lastPathComponent }
}

/// Hits of a search in files, grouped by file (the Search lens, ⇧⌘F).
public struct GrepGroup: Equatable, Identifiable, Sendable {
    public let repo: String
    public let path: String
    public var hits: [GrepHit]

    public init(repo: String, path: String, hits: [GrepHit]) {
        self.repo = repo
        self.path = path
        self.hits = hits
    }

    public var id: String { repo + "\u{0}" + path }
    public var name: String { (path as NSString).lastPathComponent }

    public static func groups(_ hits: [GrepHit]) -> [GrepGroup] {
        var out: [GrepGroup] = []
        for h in hits {
            if let i = out.firstIndex(where: { $0.repo == h.repo && $0.path == h.path }) { out[i].hits.append(h) } else {
                out.append(GrepGroup(repo: h.repo, path: h.path, hits: [h]))
            }
        }
        return out
    }
}

/// The files sidebar's rules that need no model: the lens a workspace
/// shows, the repo an answer names, a reference's repo name, the end of
/// a turn.
public enum FileBrowsing {
    /// The lens a workspace shows: the chosen one, else Changes when it
    /// has changes, else All; without git never Changes.
    public static func lens(chosen: FileLens?, hasGit: Bool, changed: Int) -> FileLens {
        let l = chosen ?? (changed > 0 ? .changed : .all)
        return l == .changed && !hasGit ? .all : l
    }

    /// The files the Changes lens and the files foot count: nil until the
    /// first `workspace.diff` answer for the workspace has arrived, so the
    /// views show no number instead of a 0 that reads as "no changes".
    public static func changedCount(_ diffs: [RepoDiff], loaded: Bool) -> Int? {
        loaded ? diffs.reduce(0) { $0 + $1.numstat.count } : nil
    }

    /// The repo a daemon answer names: by id (“shop/web”) or short name
    /// (“web”, as search hits carry it).
    public static func repo(_ name: String, in repos: [WorkspaceRepo]) -> WorkspaceRepo? {
        if name.isEmpty { return repos.count == 1 ? repos.first : nil }
        return repos.first { $0.repoId == name } ?? repos.first { repoShortName($0.repoId, path: $0.path) == name }
            ?? repos.first { $0.repoId.hasSuffix("/" + name) }
    }

    /// The repo's name in a reference: its short name (“web”).
    public static func refName(_ repo: WorkspaceRepo) -> String {
        repo.repoId.isEmpty ? "" : repoShortName(repo.repoId, path: repo.path)
    }

    /// A turn ended: the session left work for a state that waits or
    /// rests (its last snapshot names the turn of each hunk now).
    public static func turnEnded(_ old: String, _ new: String) -> Bool {
        old != new && [SessionState.awaitingInput, SessionState.error, SessionState.rateLimited, SessionState.stopped].contains(new)
    }
}

/// What ⇧⌘F searched for, to find the matches in a hit's line again
/// (`workspace.grep` names only the first match's column): the fixed
/// string, or the pattern as a regular expression (ICU's, which reads
/// git's extended ones alike).
nonisolated public struct GrepMatch: Equatable, Sendable {
    public var query = ""
    public var regex = false
    public var matchCase = false

    public init(query: String = "", regex: Bool = false, matchCase: Bool = false) {
        self.query = query
        self.regex = regex
        self.matchCase = matchCase
    }

    public func ranges(in text: String) -> [Range<String.Index>] {
        guard !query.isEmpty else { return [] }
        if regex {
            guard let re = try? NSRegularExpression(pattern: query, options: matchCase ? [] : [.caseInsensitive]) else { return [] }
            return re.matches(in: text, range: NSRange(text.startIndex..., in: text)).compactMap { m in
                m.range.length > 0 ? Range(m.range, in: text) : nil
            }
        }
        var out: [Range<String.Index>] = []
        var from = text.startIndex
        let options: String.CompareOptions = matchCase ? [.literal] : [.literal, .caseInsensitive]
        while from < text.endIndex, let r = text.range(of: query, options: options, range: from..<text.endIndex) {
            out.append(r)
            from = r.upperBound
        }
        return out
    }
}

/// Code shaded without color: keywords
/// in SF Mono Medium, string literals in `dim`, comments in `dim` italic;
/// color stays for change and state. A light scanner, no grammar: line
/// comments (`//`, `#`, `--`), block comments (`/* */`), strings in ", '
/// or `, and a short keyword list per language.
///
/// A patch starts mid-file, so its lines are shaded line by line
/// (`lineLocal`): nothing carries from one line to the next, an unclosed
/// `/*` runs to the line's end and an unclosed backtick string is none.
public enum FileHighlight {
    public enum Kind: Sendable, Equatable { case keyword, string, comment }

    public struct Span: Sendable, Equatable {
        /// UTF-16, into the text given.
        public let range: NSRange
        public let kind: Kind

        public init(range: NSRange, kind: Kind) {
            self.range = range
            self.kind = kind
        }
    }

    /// The ranges (UTF-16) to draw in `dim`: strings and comments.
    public static func dimRanges(_ text: String, path: String) -> [NSRange] {
        spans(text, path: path).filter { $0.kind != .keyword }.map(\.range)
    }

    /// The shaded spans in text order; the rest stays plain `ink`.
    public static func spans(_ text: String, path: String, lineLocal: Bool = false) -> [Span] {
        let lang = Language(path: path)
        let s = Array(text.utf16)
        var out: [Span] = []
        var i = 0
        let slash = UInt16(UInt8(ascii: "/")), star = UInt16(UInt8(ascii: "*")), hash = UInt16(UInt8(ascii: "#")), dash = UInt16(UInt8(ascii: "-"))
        let nl = UInt16(UInt8(ascii: "\n")), backslash = UInt16(UInt8(ascii: "\\")), backtick = UInt16(UInt8(ascii: "`"))
        let quotes: Set<UInt16> = [UInt16(UInt8(ascii: "\"")), UInt16(UInt8(ascii: "'")), backtick]
        func toEOL(_ from: Int) -> Int {
            var j = from
            while j < s.count, s[j] != nl { j += 1 }
            return j
        }
        func add(_ from: Int, _ to: Int, _ kind: Kind) {
            if to > from { out.append(Span(range: NSRange(location: from, length: to - from), kind: kind)) }
        }
        while i < s.count {
            let c = s[i]
            let next = i + 1 < s.count ? s[i + 1] : 0
            if lang.slashComments, c == slash, next == slash {
                let end = toEOL(i)
                add(i, end, .comment)
                i = end
            } else if lang.slashComments, c == slash, next == star {
                var j = i + 2
                while j + 1 < s.count, !(s[j] == star && s[j + 1] == slash), !(lineLocal && s[j] == nl) { j += 1 }
                let end = j + 1 < s.count && s[j] == star ? j + 2 : (lineLocal ? toEOL(i) : s.count)
                add(i, end, .comment)
                i = end
            } else if lang.hashComments, c == hash {
                let end = toEOL(i)
                add(i, end, .comment)
                i = end
            } else if lang.dashComments, c == dash, next == dash {
                let end = toEOL(i)
                add(i, end, .comment)
                i = end
            } else if lang.strings, quotes.contains(c) {
                // A string ends at its quote, or at the line's end for " and '
                // (an apostrophe in a comment-less line must not dim the rest);
                // a backtick string spans lines, but not in a patch.
                var j = i + 1
                while j < s.count, s[j] != c, s[j] != nl || (c == backtick && !lineLocal) {
                    j += s[j] == backslash ? 2 : 1
                }
                if j < s.count, s[j] == c {
                    add(i, j + 1, .string)
                    i = j + 1
                } else {
                    i += 1
                }
            } else if isWordStart(c), i == 0 || !isWord(s[i - 1]) && s[i - 1] != UInt16(UInt8(ascii: ".")) {
                var j = i + 1
                while j < s.count, isWord(s[j]) { j += 1 }
                if !lang.keywords.isEmpty {
                    let word = String(decoding: s[i..<j], as: UTF16.self)
                    if lang.keywords.contains(lang.caseless ? word.lowercased() : word) { add(i, j, .keyword) }
                }
                i = j
            } else if isWord(c) {
                // The rest of a word or number: no keyword starts inside it.
                var j = i + 1
                while j < s.count, isWord(s[j]) { j += 1 }
                i = j
            } else {
                i += 1
            }
        }
        return out
    }

    private static func isWordStart(_ c: UInt16) -> Bool {
        (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || c == 95
    }

    private static func isWord(_ c: UInt16) -> Bool {
        isWordStart(c) || (c >= 48 && c <= 57) || c == 36 || c > 127
    }

    /// What the scanner knows of a file's language, from its name.
    struct Language {
        var hashComments = false
        var slashComments = false
        var dashComments = false
        var strings = true
        var keywords: Set<String> = []
        /// SQL: keywords in any case.
        var caseless = false

        init(path: String) {
            let name = (path as NSString).lastPathComponent.lowercased()
            let ext = (name as NSString).pathExtension
            hashComments = ["py", "rb", "sh", "bash", "zsh", "yml", "yaml", "toml", "mk", "pl", "r", "conf", "ini", "dockerfile"].contains(ext)
                || ["makefile", "dockerfile", "gemfile", "rakefile"].contains(name)
            slashComments = !["md", "markdown", "txt", "json", "csv", "tsv"].contains(ext) && !hashComments
            dashComments = ["sql", "lua", "hs"].contains(ext)
            strings = !["md", "markdown", "txt"].contains(ext)
            switch ext {
            case "swift": keywords = Self.swift
            case "go": keywords = Self.go
            case "ts", "tsx", "js", "jsx", "mjs", "cjs", "mts", "cts": keywords = Self.script
            case "py": keywords = Self.python
            case "rb": keywords = Self.ruby
            case "rs": keywords = Self.rust
            case "sh", "bash", "zsh": keywords = Self.shell
            case "c", "h", "cc", "cpp", "cxx", "hpp", "hh", "m", "mm", "java", "kt", "kts", "cs", "scala", "dart": keywords = Self.cFamily
            case "lua": keywords = Self.lua
            case "sql":
                keywords = Self.sql
                caseless = true
            default:
                if name == "gemfile" || name == "rakefile" { keywords = Self.ruby }
            }
        }

        static let swift: Set<String> = ["actor", "any", "as", "associatedtype", "async", "await", "break", "case", "catch", "class", "continue", "default", "defer", "deinit", "do", "else", "enum", "extension", "false", "fileprivate", "final", "for", "func", "guard", "if", "import", "in", "init", "inout", "internal", "is", "lazy", "let", "mutating", "nil", "nonisolated", "open", "operator", "override", "private", "protocol", "public", "repeat", "rethrows", "return", "self", "Self", "some", "static", "struct", "subscript", "super", "switch", "throw", "throws", "true", "try", "typealias", "var", "weak", "where", "while"]
        static let go: Set<String> = ["break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough", "false", "for", "func", "go", "goto", "if", "import", "interface", "iota", "map", "nil", "package", "range", "return", "select", "struct", "switch", "true", "type", "var"]
        static let script: Set<String> = ["as", "async", "await", "break", "case", "catch", "class", "const", "continue", "default", "delete", "do", "else", "enum", "export", "extends", "false", "finally", "for", "from", "function", "if", "implements", "import", "in", "instanceof", "interface", "let", "new", "null", "of", "private", "protected", "public", "readonly", "return", "static", "super", "switch", "this", "throw", "true", "try", "type", "typeof", "undefined", "var", "void", "while", "yield"]
        static let python: Set<String> = ["and", "as", "assert", "async", "await", "break", "class", "continue", "def", "del", "elif", "else", "except", "False", "finally", "for", "from", "global", "if", "import", "in", "is", "lambda", "None", "nonlocal", "not", "or", "pass", "raise", "return", "self", "True", "try", "while", "with", "yield"]
        static let ruby: Set<String> = ["alias", "and", "begin", "break", "case", "class", "def", "do", "else", "elsif", "end", "ensure", "false", "for", "if", "in", "module", "next", "nil", "not", "or", "redo", "require", "rescue", "retry", "return", "self", "super", "then", "true", "unless", "until", "when", "while", "yield"]
        static let rust: Set<String> = ["as", "async", "await", "break", "const", "continue", "crate", "dyn", "else", "enum", "extern", "false", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod", "move", "mut", "pub", "ref", "return", "self", "Self", "static", "struct", "super", "trait", "true", "type", "unsafe", "use", "where", "while"]
        static let shell: Set<String> = ["case", "do", "done", "elif", "else", "esac", "export", "fi", "for", "function", "if", "in", "local", "readonly", "return", "then", "until", "while"]
        static let cFamily: Set<String> = ["abstract", "break", "case", "catch", "class", "const", "continue", "default", "do", "else", "enum", "extends", "extern", "false", "final", "finally", "for", "fun", "if", "implements", "import", "include", "interface", "namespace", "new", "null", "nullptr", "object", "override", "package", "private", "protected", "public", "return", "static", "struct", "super", "switch", "this", "throw", "true", "try", "typedef", "using", "val", "var", "virtual", "void", "when", "while"]
        static let lua: Set<String> = ["and", "break", "do", "else", "elseif", "end", "false", "for", "function", "if", "in", "local", "nil", "not", "or", "repeat", "return", "then", "true", "until", "while"]
        static let sql: Set<String> = ["alter", "and", "as", "asc", "by", "create", "delete", "desc", "distinct", "drop", "exists", "from", "group", "having", "index", "insert", "into", "is", "join", "left", "limit", "not", "null", "on", "or", "order", "primary", "references", "select", "set", "table", "union", "update", "values", "where"]
    }
}

/// A turn chip on a hunk of the Changes lens: a turn of the
/// shown run by its number, or one of an earlier run of the workspace.
/// Seqs count per session, so a bare seq names no turn across runs: the
/// chips follow `Hunk.turn_refs` and fall back to the bare `turns` (taken
/// as the shown run's) only from a daemon that sends no sessions.
public struct HunkChip: Hashable, Identifiable, Sendable {
    public let session: String
    /// The seq that ended the turn; for an earlier run whose numbers are
    /// not known yet, its newest one.
    public let seq: Int
    /// The turn's number in its own run; nil while that run's turns are
    /// not loaded.
    public let number: Int?
    /// Another run of the workspace than the one shown.
    public let earlier: Bool

    public init(session: String, seq: Int, number: Int?, earlier: Bool) {
        self.session = session
        self.seq = seq
        self.number = number
        self.earlier = earlier
    }

    public var id: String { "\(session)\u{0}\(number.map(String.init) ?? "?")" }

    /// The hunk's chips: the shown run's turns by number, then each earlier
    /// run's (one chip per run while its numbers are unknown). A turn of the
    /// shown run without a number (its turns not loaded) gets none.
    public static func list(_ h: DiffHunk, current: String, number: (String, Int) -> Int?) -> [HunkChip] {
        let refs = h.turnRefs.isEmpty ? h.turns.filter { $0 > 0 }.map { HunkTurnRef(seq: $0, session: current) } : h.turnRefs
        var shown: [HunkChip] = []
        var earlier: [HunkChip] = []
        for r in refs {
            let n = number(r.session, r.seq)
            let chip = HunkChip(session: r.session, seq: r.seq, number: n, earlier: r.session != current)
            if !chip.earlier {
                if n != nil, !shown.contains(where: { $0.id == chip.id }) { shown.append(chip) }
            } else if let i = earlier.firstIndex(where: { $0.id == chip.id }) {
                if n == nil, chip.seq > earlier[i].seq { earlier[i] = chip }
            } else {
                earlier.append(chip)
            }
        }
        return shown.sorted { ($0.number ?? 0) < ($1.number ?? 0) } + earlier
    }

    /// A turn's number in its run: its place among the run's turns.
    public static func number(of seq: Int, in turns: [Turn]) -> Int? {
        turns.map(\.seq).sorted().firstIndex(of: seq).map { $0 + 1 }
    }
}
