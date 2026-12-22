import Foundation

/// The project folder as the sidebar's tree shows it (ProjectTreeRow
/// README, board 205). The project row is the folder: a click on it opens
/// main's view. Main's own row appears under the project only once an
/// agent has talked there, and goes again when the conversation is cleared.
/// The Board and Needs you keep a fresh folder, as a dashed card.
public enum FolderRow {
    /// Whether the tree lists a workspace. Every workspace but main is
    /// listed; main only while it has a session.
    public static func shows(kind: String, hasSession: Bool) -> Bool {
        kind != "main" || hasSession
    }

    /// The facts the folder adds to the project's line: its branch and how
    /// many files are not committed.
    public struct Facts: Equatable, Sendable {
        /// Where the folder's checkouts stand.
        public enum Branch: Equatable, Sendable {
            /// Nothing to say: no git, or a detached checkout.
            case none
            /// Every repo is on this branch.
            case one(String)
            /// The repos sit on this many different branches.
            case several(Int)
        }

        public let branch: Branch
        public let changed: Int

        /// `branches` are the branch names of the folder's git repos, one
        /// per repo (a detached checkout has none and is left out);
        /// `changed` is their changed files summed, the number the Board's
        /// main card shows.
        public init(branches: [String], changed: Int) {
            let distinct = Set(branches.filter { !$0.isEmpty })
            switch distinct.count {
            case 0: branch = .none
            case 1: branch = .one(distinct.first ?? "")
            default: branch = .several(distinct.count)
            }
            self.changed = max(0, changed)
        }
    }
}
