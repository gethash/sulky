import Foundation

/// Where a new workspace works when the person has not chosen: the
/// project's `branching` ("new", "pick", "direct"; "" is "new"). A folder
/// without git and a git repo without a commit can only work in the
/// folder: there is nothing a worktree could start from. The project's
/// setting itself never changes, so the composer follows it again once the
/// repo has its first commit.
public enum PlaceDefault {
    public enum Kind: String, Sendable, Equatable {
        case new, branch, direct
    }

    public static func of(noGit: Bool, noCommits: Bool, branching: String) -> Kind {
        if noGit || noCommits { return .direct }
        switch branching {
        case "pick": return .branch
        case "direct": return .direct
        default: return .new
        }
    }
}
