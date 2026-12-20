import Foundation

/// The quick archive: a worktree workspace whose dry run is green on every
/// check goes without the sheet, and its Undo is a Restore with the branch
/// it had. The daemon's checks decide; nothing is invented here.
public enum QuickArchive {
    /// Whether the dry run lets a workspace go without the sheet: a worktree
    /// (never the folder, never a direct workspace) where every check reads
    /// green. An agent that stops mid-turn, changes Force would discard and
    /// anything the daemon refuses send the person to the sheet.
    public static func isClean(kind: String, checks: [ArchiveCheck]) -> Bool {
        kind == WorkspaceKind.worktree && checks.allSatisfy { ArchiveTone.of($0) == .ok }
    }

    /// Whether `workspace.archive` should delete the branches sulky created:
    /// every worktree repo landed, so nothing is lost with them. The same
    /// rule as the sheet's Delete branches default.
    public static func deletesBranch(_ repos: [WorkspaceRepo]) -> Bool {
        let trees = repos.filter { $0.isWorktree && !$0.branch.isEmpty }
        return !trees.isEmpty && trees.allSatisfy(\.landed) && trees.contains(where: \.createdBranch)
    }

    /// `workspace.restore` for Undo: the archived workspace's name and the
    /// branch it worked on, so it returns with the branch at the head it was
    /// archived with. Nil when the worktree repos worked on different
    /// branches (the restore takes one branch for all) or on none: the quick
    /// path then never runs and the sheet opens.
    public static func undoParams(id: String, name: String, repos: [WorkspaceRepo]) -> WorkspaceRestoreParams? {
        let branches = Set(repos.filter(\.isWorktree).map(\.branch))
        guard branches.count == 1, let branch = branches.first, !branch.isEmpty else { return nil }
        return WorkspaceRestoreParams(workspace: id, name: name, branch: branch)
    }

    /// What the Undo note holds after a quick archive: the workspaces it
    /// brings back, newest note replacing the one before.
    public struct Undo: Equatable, Sendable {
        public struct Entry: Equatable, Sendable {
            public var title: String
            public var params: WorkspaceRestoreParams

            public init(title: String, params: WorkspaceRestoreParams) {
                self.title = title
                self.params = params
            }
        }

        public var entries: [Entry]
        /// The daemon's words once an Undo was refused (the name is taken):
        /// the note then has no button and stays until the next archive.
        public var refusal: String?

        public init(entries: [Entry], refusal: String? = nil) {
            self.entries = entries
            self.refusal = refusal
        }

        /// The entries Undo is yet to restore, after `restored` came back.
        public func remaining(afterRestoring restored: Set<String>) -> [Entry] {
            entries.filter { !restored.contains($0.params.workspace) }
        }
    }
}

/// Settings › Projects › Clean up: `archive_landed` as the form's pop-up.
/// The words belong to the app; this holds the values and what to offer.
public enum CleanUp {
    /// The pop-up's values in its order: never, right away, after 1 day,
    /// after 7 days.
    public static let values = ["never", "now", "1d", "7d"]

    /// The value the pop-up shows: the daemon's, `never` while unset.
    public static func current(_ value: String) -> String { value.isEmpty ? "never" : value }

    /// The value as one more choice when it is none of the pop-up's own (a
    /// `36h` set in config.toml), shown verbatim and kept selected rather
    /// than rewritten.
    public static func custom(_ value: String) -> String? {
        let v = current(value)
        return values.contains(v) ? nil : v
    }
}
