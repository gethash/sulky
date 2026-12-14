import Foundation

/// How a line of the Archive sheet reads: green
/// passes, yellow warns (an agent that stops mid-turn, changes Force
/// discards), red refuses.
public enum ArchiveTone: Equatable, Sendable {
    case ok, warn, refuse

    /// The tone of one check of `workspace.archive_check`.
    public static func of(_ c: ArchiveCheck) -> ArchiveTone {
        switch c.kind {
        case "stop": c.ok ? (c.midTurn ? .warn : .ok) : .refuse
        case "session": .refuse
        case "": c.ok ? .ok : .refuse
        default: c.ok ? .warn : .refuse
        }
    }
}

/// One workspace of an Archive N sheet: its dry run.
public struct ArchiveEntry: Equatable, Sendable {
    public var ref: String
    public var title: String
    /// The dry run for the sheet's toggles; nil while it is made or when it
    /// failed.
    public var checks: [ArchiveCheck]?

    public init(ref: String, title: String, checks: [ArchiveCheck]? = nil) {
        self.ref = ref
        self.title = title
        self.checks = checks
    }

    /// Nothing refuses it: the workspace goes.
    public var goes: Bool { checks?.allSatisfy(\.ok) == true }

    /// The check that keeps it (the agent first, then the repos), if any.
    public var blocker: ArchiveCheck? {
        guard let checks else { return nil }
        return checks.first { !$0.ok && ($0.kind == "session" || $0.kind == "stop") } ?? checks.first { !$0.ok }
    }

    /// The repos Force would discard changes in, or commits of.
    public var forceable: [ArchiveCheck] { (checks ?? []).filter { $0.kind == "changes" || $0.kind == "branch" } }
}

/// What the Archive N sheet decides from its entries.
public enum ArchiveBatch {
    /// The entries that go, in order.
    public static func going(_ entries: [ArchiveEntry]) -> [ArchiveEntry] { entries.filter(\.goes) }

    /// The entries that stay: refused, or not checked yet.
    public static func staying(_ entries: [ArchiveEntry]) -> [ArchiveEntry] { entries.filter { !$0.goes } }

    /// The titles of the workspaces where Force would discard something.
    public static func forceTitles(_ entries: [ArchiveEntry]) -> [String] {
        entries.filter { !$0.forceable.isEmpty }.map(\.title)
    }

    /// Whether every entry has its dry run.
    public static func checked(_ entries: [ArchiveEntry]) -> Bool { entries.allSatisfy { $0.checks != nil } }

    /// The branches sulky created that landed, once each: what the Delete
    /// branches checkbox names. `perWorkspace` is each workspace's branches
    /// that landed (empty where one did not).
    public static func landedBranches(_ perWorkspace: [[String]]) -> [String] {
        var out: [String] = []
        for b in perWorkspace.joined() where !out.contains(b) { out.append(b) }
        return out
    }

    /// The outcome of running the entries that go: who was archived and who
    /// stayed (refused or failed), by ref and in the sheet's order.
    public struct Outcome: Equatable, Sendable {
        public var archived: [String] = []
        public var stayed: [String] = []

        public init(archived: [String] = [], stayed: [String] = []) {
            self.archived = archived
            self.stayed = stayed
        }
    }

    /// The outcome once `failed` of the `entries` that went did not.
    public static func outcome(_ entries: [ArchiveEntry], failed: Set<String>) -> Outcome {
        var o = Outcome()
        for e in entries {
            if e.goes, !failed.contains(e.ref) { o.archived.append(e.ref) } else { o.stayed.append(e.ref) }
        }
        return o
    }
}
