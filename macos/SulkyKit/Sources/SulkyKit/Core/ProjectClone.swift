import Foundation

/// The repository's name in a clone URL, as the daemon reads it
/// (`workspace.ParseCloneURL`): the last path component without `.git`.
public enum CloneURL {
    /// "git@github.com:gethash/sulky.git" and "https://github.com/gethash/sulky/"
    /// are both "sulky". Nil while the URL names none yet (the field is
    /// still being typed).
    public static func repoName(_ raw: String) -> String? {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while s.hasSuffix("/") { s.removeLast() }
        guard !s.isEmpty else { return nil }
        // A URL's path starts after its host: a bare host names no repository.
        if let scheme = s.range(of: "://") {
            let rest = s[scheme.upperBound...]
            guard let slash = rest.firstIndex(of: "/") else { return nil }
            s = String(rest[slash...])
            while s.hasSuffix("/") { s.removeLast() }
            guard !s.isEmpty else { return nil }
        }
        // After the last "/" or, for user@host:name, the last ":".
        var last = s
        if let i = s.lastIndex(where: { $0 == "/" || $0 == ":" }) {
            last = String(s[s.index(after: i)...])
        }
        if last.hasSuffix(".git") { last.removeLast(4) }
        guard let first = last.unicodeScalars.first, first.isASCII, CharacterSet.alphanumerics.contains(first) else { return nil }
        let rest = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-")
        guard last.unicodeScalars.allSatisfy({ rest.contains($0) }), !last.contains("..") else { return nil }
        return last
    }
}

/// The Clone from URL half of New Project: what the person typed, and
/// the target it leads to. Empty "Into" follows the URL, `<clone_dir>/<name>`.
public struct CloneForm: Equatable, Sendable {
    public var url = ""
    /// What was typed into “Into”; nil: the default.
    public var typedInto: String?
    /// `[daemon] clone_dir` as the daemon has it ("~/src" until known).
    public var cloneDir: String

    public init(url: String = "", typedInto: String? = nil, cloneDir: String = "~/src") {
        self.url = url
        self.typedInto = typedInto
        self.cloneDir = cloneDir.isEmpty ? "~/src" : cloneDir
    }

    /// The repository's name in the URL.
    public var name: String? { CloneURL.repoName(url) }

    /// `<clone_dir>/<name>`; nil until the URL has a name.
    public var defaultInto: String? {
        name.map { Self.join(cloneDir, $0) }
    }

    /// What “Into” shows: the typed text, else the default.
    public var into: String {
        get { typedInto ?? defaultInto ?? "" }
        set {
            let t = newValue.trimmingCharacters(in: .whitespaces)
            typedInto = t.isEmpty || t == defaultInto ? nil : newValue
        }
    }

    /// The target as the daemon is asked: empty for the default (the
    /// daemon puts it under its own clone_dir).
    public var dir: String { (typedInto ?? "").trimmingCharacters(in: .whitespaces) }

    /// Where the clone lands, for the sentences: the typed target or the default.
    public var target: String { dir.isEmpty ? (defaultInto ?? "") : dir }

    public var canClone: Bool {
        !url.trimmingCharacters(in: .whitespaces).isEmpty && !target.isEmpty
    }

    /// "~/src/sulky" → "~/src/sulky-2" → "~/src/sulky-3".
    public var nextFreeTarget: String { Self.nextFree(target) }

    /// The clone carries the agent settings the sheet chose, so the daemon
    /// refuses bad ones before git starts and adds the project with them.
    public func params(id: String, name displayName: String, agent: ProjectAgentSettings = ProjectAgentSettings()) -> ProjectCloneParams {
        ProjectCloneParams(url: url.trimmingCharacters(in: .whitespaces), dir: dir, id: id, name: displayName,
                           harness: agent.harness, model: agent.model, mode: agent.mode, effort: agent.effort, stop: agent.stop,
                           approvals: agent.approvals, branching: agent.branching, commitTrailer: agent.commitTrailer)
    }

    static func join(_ dir: String, _ name: String) -> String {
        var d = dir
        while d.count > 1, d.hasSuffix("/") { d.removeLast() }
        return d == "/" ? "/" + name : d + "/" + name
    }

    public static func nextFree(_ path: String) -> String {
        var base = path
        while base.count > 1, base.hasSuffix("/") { base.removeLast() }
        if let dash = base.lastIndex(of: "-"), let n = Int(base[base.index(after: dash)...]), n >= 1,
           base[..<dash].contains(where: { $0 != "/" }) {
            return String(base[..<dash]) + "-" + String(n + 1)
        }
        return base + "-2"
    }
}

/// The agent settings New Project's sheet sets on a project, in the words of
/// `project.add` and `project.clone` (empty = the daemon's default). One
/// place maps the sheet's choice, so Add and Clone from URL stay identical.
public struct ProjectAgentSettings: Equatable, Sendable {
    public var harness: String
    public var model: String
    public var mode: String
    public var effort: String
    public var stop: String
    public var approvals: String
    public var branching: String
    public var commitTrailer: Bool?

    public init(harness: String = "", model: String = "", mode: String = "", effort: String = "", stop: String = "",
                approvals: String = "", branching: String = "", commitTrailer: Bool? = nil) {
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.stop = stop
        self.approvals = approvals
        self.branching = branching
        self.commitTrailer = commitTrailer
    }

    /// The sheet's choice. A stop of the ring wins over `mode` (the daemon
    /// ignores the mode then); "new" is the daemon's default branching, and a
    /// folder without git has none; the trailer is only sent when it is off.
    public init(harness: String, model: String, mode: String, effort: String, stop: String,
                branching: String, trailer: Bool, noGit: Bool = false) {
        self.init(harness: harness, model: model, mode: stop.isEmpty ? mode : "", effort: effort, stop: stop,
                  branching: noGit || branching == "new" ? "" : branching, commitTrailer: trailer ? nil : false)
    }
}

extension ProjectAddParams {
    public init(id: String, name: String, agent: ProjectAgentSettings, repos: [ProjectRepo]) {
        self.init(id: id, name: name, harness: agent.harness, model: agent.model, mode: agent.mode, effort: agent.effort, stop: agent.stop,
                  approvals: agent.approvals, branching: agent.branching, commitTrailer: agent.commitTrailer, repos: repos)
    }
}

/// git's progress line as the sheet writes it under the bar:
/// "Receiving objects:  42% (3812/9044), 18.4 MiB | 3.1 MiB/s" becomes
/// "Receiving objects: 42 % (3,812 of 9,044) · 18.4 MiB · 3.1 MiB/s". The
/// words and the units are git's own (the daemon runs git in English).
public struct CloneProgressLine: Equatable, Sendable {
    public var text: String
    /// 0–100 within git's current phase; nil when git gave none.
    public var percent: Int?

    public init(text: String, percent: Int?) {
        self.text = text
        self.percent = percent
    }

    /// Nil while there is nothing to say (git has not written a line yet).
    public static func make(_ p: CloneProgress, locale: Locale = .current) -> CloneProgressLine? {
        let percent = p.percent >= 0 ? min(p.percent, 100) : nil
        var line = p.detail.trimmingCharacters(in: .whitespacesAndNewlines)
        if line.hasPrefix("remote:") { line = String(line.dropFirst("remote:".count)).trimmingCharacters(in: .whitespaces) }
        guard !line.isEmpty else { return nil }
        // "Label:  42% (21/50), 1.2 MiB | 3.0 MiB/s, done."
        guard let colon = line.firstIndex(of: ":") else { return CloneProgressLine(text: line, percent: percent) }
        let label = String(line[..<colon])
        var rest = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
        var parts: [String] = []
        if let pct = rest.firstIndex(of: "%"), let n = Int(rest[..<pct].trimmingCharacters(in: .whitespaces)) {
            parts.append("\(n) %")
            rest = String(rest[rest.index(after: pct)...]).trimmingCharacters(in: .whitespaces)
        } else {
            return CloneProgressLine(text: line, percent: percent)
        }
        var counts: String?
        if rest.hasPrefix("("), let close = rest.firstIndex(of: ")") {
            let inner = rest[rest.index(after: rest.startIndex)..<close].split(separator: "/")
            if inner.count == 2, let a = Int(inner[0]), let b = Int(inner[1]) {
                let f = IntegerFormatStyle<Int>().locale(locale)
                counts = "(\(a.formatted(f)) of \(b.formatted(f)))"
            } else {
                counts = String(rest[...close])
            }
            rest = String(rest[rest.index(after: close)...])
        }
        var text = label + ": " + parts[0]
        if let counts { text += " " + counts }
        let extras = rest.split(whereSeparator: { $0 == "," || $0 == "|" })
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty && $0 != "done." && $0 != "done" }
        for e in extras { text += " · " + e }
        return CloneProgressLine(text: text, percent: percent ?? Int(parts[0].dropLast(2)))
    }
}

/// Why a clone did not happen, as the sheet words it. `lines` are the
/// host's own words (git's fatal lines), shown verbatim in a box.
public enum CloneFailure: Equatable, Sendable {
    /// The host's git could not read the repository: a missing or wrong
    /// key or token.
    case credentials(lines: [String])
    /// The target exists and is not empty; nothing is written into it.
    case targetExists(lines: [String])
    /// The project id is taken (by a project or by another clone).
    case idTaken(String)
    /// Anything else, in the daemon's words.
    case other(lines: [String])

    /// A refusal before the clone began (invalid params).
    public static func classify(refusal message: String) -> CloneFailure {
        if message.contains("already exists and is not empty") || message.contains("exists and is not a folder") {
            return .targetExists(lines: [])
        }
        if message.contains("exists already (or is being cloned)") {
            return .idTaken(message)
        }
        return .other(lines: [message])
    }

    /// `project.clone_done`'s error: "git clone failed: fatal: …; fatal: …".
    public static func classify(error message: String) -> CloneFailure {
        var text = message.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.hasPrefix("git clone failed: ") { text.removeFirst("git clone failed: ".count) }
        let lines = text.components(separatedBy: "; ").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        let lower = text.lowercased()
        if lower.contains("destination path") && lower.contains("already exists") {
            return .targetExists(lines: lines)
        }
        let unreachable = ["could not resolve", "unable to access", "not found", "does not appear to be a git repository", "timed out"]
        let denied = ["permission denied", "authentication failed", "could not read username", "terminal prompts disabled",
                      "host key verification failed", "publickey", "access denied", "invalid username or password"]
        if denied.contains(where: { lower.contains($0) }) { return .credentials(lines: lines) }
        if lower.contains("could not read from remote repository"), !unreachable.contains(where: { lower.contains($0) }) {
            return .credentials(lines: lines)
        }
        return .other(lines: lines.isEmpty ? [text] : lines)
    }
}

/// What the bus tells about a clone (`project.clone_progress`, `project.clone_done`).
public enum CloneUpdate: Equatable, Sendable {
    case progress(CloneProgress)
    case done(CloneDone)

    public var cloneID: String {
        switch self {
        case .progress(let p): p.cloneId
        case .done(let d): d.cloneId
        }
    }

    /// The update an event carries; nil for other events.
    public init?(_ event: Event) {
        switch event.type {
        case EventType.projectCloneProgress:
            guard let p = try? event.decodeData(as: CloneProgress.self) else { return nil }
            self = .progress(p)
        case EventType.projectCloneDone:
            guard let d = try? event.decodeData(as: CloneDone.self) else { return nil }
            self = .done(d)
        default:
            return nil
        }
    }
}

/// One Clone and Add, from the click to the end: the sheet's state. The
/// updates of other clones are ignored; the ones that came before the
/// call returned are applied after `started`, in order.
public struct CloneFlow: Equatable, Sendable {
    public enum Phase: Equatable, Sendable {
        case idle
        /// `project.clone` is on its way.
        case starting
        case running
        /// Cancel was asked; the end comes as an event.
        case cancelling
        case failed(CloneFailure)
        /// Cancelled; the daemon removed the partial clone in `dir`.
        case cancelled(dir: String)
        /// The project is added. `error` is set when cloning worked and
        /// adding did not (the clone stays in `dir`).
        case done(project: String, dir: String)
    }

    public private(set) var phase: Phase = .idle
    public private(set) var cloneID = ""
    public private(set) var dir = ""
    public private(set) var projectID = ""
    public private(set) var progress: CloneProgress?

    public init() {}

    public var isBusy: Bool {
        switch phase {
        case .starting, .running, .cancelling: true
        default: false
        }
    }

    public var isRunning: Bool { phase == .running }

    public mutating func begin() {
        self = CloneFlow()
        phase = .starting
    }

    public mutating func started(_ r: ProjectCloneResult) {
        guard phase == .starting else { return }
        cloneID = r.cloneId
        dir = r.dir
        projectID = r.id
        phase = .running
    }

    /// `project.clone` refused before it began.
    public mutating func refused(_ message: String) {
        phase = .failed(CloneFailure.classify(refusal: message))
    }

    /// Back to the form, as after Try Again.
    public mutating func reset() { self = CloneFlow() }

    public mutating func cancelRequested() {
        if phase == .running { phase = .cancelling }
    }

    public mutating func apply(_ u: CloneUpdate) {
        guard !cloneID.isEmpty, u.cloneID == cloneID, isBusy else { return }
        switch u {
        case .progress(let p):
            progress = p
        case .done(let d):
            if d.cancelled {
                phase = .cancelled(dir: d.dir.isEmpty ? dir : d.dir)
            } else if !d.error.isEmpty {
                phase = .failed(CloneFailure.classify(error: d.error))
            } else {
                phase = .done(project: d.project.isEmpty ? projectID : d.project, dir: d.dir.isEmpty ? dir : d.dir)
            }
        }
    }

    /// The project exists on the board although no end arrived (the
    /// connection dropped while the clone ran): it was added.
    public mutating func boardHasProject(_ ids: [String]) {
        guard isBusy, phase != .starting, !projectID.isEmpty, ids.contains(projectID) else { return }
        phase = .done(project: projectID, dir: dir)
    }

    /// The bar: 0…1 within git's phase; nil before git said a percentage.
    public var fraction: Double? {
        guard phase == .running || phase == .cancelling, let p = progress, p.percent >= 0 else { return nil }
        return Double(min(p.percent, 100)) / 100
    }

    public func line(locale: Locale = .current) -> CloneProgressLine? {
        progress.flatMap { CloneProgressLine.make($0, locale: locale) }
    }
}
