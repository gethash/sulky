import Foundation

/// Purge N Histories: the archived rows of a selection purged one after
/// the other, each by its exact archived id, not all-or-nothing.
public enum PurgeBatch {
    /// The archived workspaces of a selection that can be purged now, in
    /// the selection's order; ids the client no longer lists drop out.
    public static func purgeable(_ selection: RowSelection, archived: (String) -> Workspace?, online: Bool) -> [Workspace] {
        selection.archivedIDs.compactMap(archived).filter { ArchivePurge.canPurge($0, online: online) }
    }

    /// What a run did: the ids that were purged and the ids that failed,
    /// each in the order of the plan.
    public struct Outcome: Equatable, Sendable {
        public var purged: [String]
        public var failed: [String]

        public init(purged: [String], failed: [String]) {
            self.purged = purged
            self.failed = failed
        }
    }

    public static func outcome(_ plan: [String], failed: Set<String>) -> Outcome {
        Outcome(purged: plan.filter { !failed.contains($0) }, failed: plan.filter { failed.contains($0) })
    }
}
