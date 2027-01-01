import Foundation

/// How a new workspace starts when its first prompt carries files that
/// upload (board 404): the folder to upload to exists only once the
/// workspace does, so for a daemon on another machine the create goes first
/// and the prompt follows the uploads (the CLI's order, `cmd/sulky/wsnew.go`).
/// Without such files the create carries the prompt, as it always did.
public struct NewWorkspaceStart: Equatable, Sendable {
    public enum Step: Equatable, Sendable {
        /// `workspace.create`; `withPrompt`: the daemon starts the agent
        /// itself once setup is ready (prompt, attachments and the agent's
        /// choice go along).
        case create(withPrompt: Bool)
        /// The chips that waited run against the new workspace.
        case upload
        /// `session.start` with `after_setup`: the prompt, the uploaded
        /// paths and the folder notes.
        case start
    }

    public let steps: [Step]

    /// `pendingUploads`: the chips that still wait for a workspace.
    public init(pendingUploads: Int) {
        steps = pendingUploads > 0 ? [.create(withPrompt: false), .upload, .start] : [.create(withPrompt: true)]
    }

    public var createsWithPrompt: Bool { steps == [.create(withPrompt: true)] }

    /// Whether the session starts once the uploads ended: only when every
    /// chip is ready. A failed or refused one stops here, and the prompt
    /// goes to the new workspace's composer with the chips instead.
    public static func starts(after phases: [UploadFacts.Phase]) -> Bool {
        phases.allSatisfy { $0 == .ready }
    }

    /// The name the create call carries: the person's own, else the one the
    /// dry run made from the prompt (so the branch is named for the prompt
    /// although the prompt starts later); empty leaves it to the daemon. A
    /// workspace that is not a new branch has no name to give.
    public static func name(chosen: String, dryRun: String?, newBranch: Bool) -> String {
        guard newBranch else { return chosen }
        return chosen.isEmpty ? dryRun ?? "" : chosen
    }
}
