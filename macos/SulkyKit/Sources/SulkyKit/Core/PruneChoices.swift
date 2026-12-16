import Foundation

/// Workspace › Prune… without its sheet: the ages the pop-ups offer, the
/// cutoff the purge list is fixed to, which button the sheet shows and
/// what the sheet's outcome says. No localized text; the sheet and its
/// model word it.
public enum PruneChoices {
    /// The ages of both pop-ups, in days (`sulky ws prune --older-than 1d`
    /// has 1 as well).
    public static let ages = [1, 7, 14, 30, 90]
    /// What the age pop-ups start at: prune's as it always was, purge's
    /// longer because a purge is final.
    public static let defaultPruneDays = 14
    public static let defaultPurgeDays = 30

    /// “Archived more than `days` ago” as the daemon's `archived_before`
    /// takes it, a point in time in unix milliseconds. The sheet fixes it
    /// when the report is made so the archives it lists are the ones that
    /// go: whatever is archived later, by this very prune too, is newer.
    public static func cutoff(days: Int, now: Date) -> Int {
        Int((now.timeIntervalSince1970 * 1000).rounded(.down)) - days * 86_400_000
    }

    /// What the sheet's main button does.
    public enum Action: Equatable, Sendable {
        /// No button works: offline, or nothing to do.
        case none
        /// Prune N Workspaces, the default button (↩).
        case prune
        /// Prune and Purge…: asks once, no shortcut.
        case pruneAndPurge
        /// Purge N Histories…: nothing is left to prune; asks once, no shortcut.
        case purgeOnly

        /// Only a plain prune is undone by Restore, so only it may be the
        /// default button; anything that purges leaves ↩ to Close.
        public var isDefault: Bool { self == .prune }
        /// A purge is final: it asks first, with Cancel the default.
        public var asks: Bool { self == .pruneAndPurge || self == .purgeOnly }
        public var prunes: Bool { self == .prune || self == .pruneAndPurge }
        public var purges: Bool { self == .pruneAndPurge || self == .purgeOnly }
    }

    /// The button for what the sheet shows. Purge on with no archive that
    /// old is purge off: with nothing to purge there is nothing final to
    /// guard. Offline, and an applied report, leave no button.
    public static func action(prunable: Int, purgeOn: Bool, purgeable: Int, online: Bool, applied: Bool = false) -> Action {
        guard online, !applied else { return .none }
        let purges = purgeOn && purgeable > 0
        switch (prunable > 0, purges) {
        case (true, false): return .prune
        case (true, true): return .pruneAndPurge
        case (false, true): return .purgeOnly
        case (false, false): return .none
        }
    }

    /// What a run did, for the result line.
    public struct Outcome: Equatable, Sendable {
        /// Archived by the prune and failed there.
        public var archived: Int
        public var archiveFailed: Int
        /// Whether the prune step ran at all.
        public var pruned: Bool
        /// The purge step's ids that went and that failed, in the report's order.
        public var purge: PurgeBatch.Outcome
        /// Whether the purge step ran at all.
        public var purged: Bool

        public init(archived: Int = 0, archiveFailed: Int = 0, pruned: Bool = false, purge: PurgeBatch.Outcome = .init(purged: [], failed: []), purged: Bool = false) {
            self.archived = archived
            self.archiveFailed = archiveFailed
            self.pruned = pruned
            self.purge = purge
            self.purged = purged
        }

        /// Green only when nothing failed in either step.
        public var ok: Bool { archiveFailed == 0 && purge.failed.isEmpty }
    }

    /// One archive's branches for its line: each branch once (a project's
    /// repos often share the branch name), kept or deleted, in the
    /// daemon's order. A state the app does not know reads as kept, which
    /// is what a purge always leaves.
    public static func branches(_ item: PurgeItem) -> [(name: String, kept: Bool)] {
        var seen: Set<String> = []
        var out: [(name: String, kept: Bool)] = []
        for b in item.branches where !b.branch.isEmpty {
            let kept = b.state != "deleted"
            guard seen.insert("\(b.branch) \(kept)").inserted else { continue }
            out.append((b.branch, kept))
        }
        return out
    }
}
