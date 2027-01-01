import Foundation

/// How a folder reads in New Project, whichever machine it is on: the
/// daemon's own look at it (`project.inspect_path`, `fs.dirs`), never a
/// read of this Mac's files. The words are the app's.
public enum RepoLabel: Equatable, Sendable {
    /// No `.git`: the folder is referenced and works direct.
    case noGit
    /// A repository whose HEAD names a branch with no commit yet.
    case noCommits
    /// A repository on `branch` ("" when the branch is not known).
    case git(branch: String)
    /// A repository with a detached HEAD.
    case detached
}

/// What the daemon says about a folder that is about to become a repo of
/// a project (`project.inspect_path`).
public struct RepoFacts: Equatable, Sendable {
    /// Why the folder cannot be added.
    public enum Problem: Equatable, Sendable {
        case missing
        case notAFolder
        /// The daemon looked and refused (git would not read it).
        case refused(String)
    }

    /// Absolute, `~` resolved by the daemon.
    public var path: String
    public var label: RepoLabel
    public var defaultBranch: String
    public var branches: [String]
    public var remotes: [InspectRemote]
    public var problem: Problem?

    public init(path: String, label: RepoLabel, defaultBranch: String = "", branches: [String] = [], remotes: [InspectRemote] = [], problem: Problem? = nil) {
        self.path = path
        self.label = label
        self.defaultBranch = defaultBranch
        self.branches = branches
        self.remotes = remotes
        self.problem = problem
    }

    public init(_ r: ProjectInspectResult) {
        let label: RepoLabel
        if !r.isGit {
            label = .noGit
        } else if !r.error.isEmpty {
            // git refused the folder: it is a repo, what is in it unknown
            label = .git(branch: "")
        } else if !r.hasCommits {
            label = .noCommits
        } else if r.currentBranch.isEmpty {
            label = .detached
        } else {
            label = .git(branch: r.currentBranch)
        }
        var problem: Problem?
        if !r.exists {
            problem = .missing
        } else if !r.isDir {
            problem = .notAFolder
        } else if !r.error.isEmpty, !r.isGit {
            problem = .refused(r.error)
        }
        self.init(path: r.path, label: label, defaultBranch: r.defaultBranch, branches: r.branches, remotes: r.remotes, problem: problem)
    }

    public var isGit: Bool { label != .noGit }
}

public extension RepoLabel {
    /// A completion row's label: what `fs.dirs` read from the folder.
    init(_ dir: FSDir) {
        if !dir.git {
            self = .noGit
        } else if dir.detached {
            self = .detached
        } else {
            self = .git(branch: dir.branch)
        }
    }
}
