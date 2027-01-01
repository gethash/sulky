import SulkyKit
import Testing

/// The order in which a new workspace starts (board 404).
struct NewWorkspaceStartTests {
    /// No file waits for the workspace: one create carries the prompt.
    @Test func withoutUploadsOneCreateCarriesThePrompt() {
        let plan = NewWorkspaceStart(pendingUploads: 0)
        #expect(plan.steps == [.create(withPrompt: true)] && plan.createsWithPrompt)
    }

    /// With files: create without the prompt, upload, then start the session.
    @Test func withUploadsTheCreateComesFirst() {
        let plan = NewWorkspaceStart(pendingUploads: 2)
        #expect(plan.steps == [.create(withPrompt: false), .upload, .start] && !plan.createsWithPrompt)
    }

    /// The session starts only when every chip is ready.
    @Test func aFailedUploadStopsTheStart() {
        #expect(NewWorkspaceStart.starts(after: [.ready, .ready]))
        #expect(!NewWorkspaceStart.starts(after: [.ready, .failed]))
        #expect(!NewWorkspaceStart.starts(after: [.refused]))
        #expect(!NewWorkspaceStart.starts(after: [.pending]))
    }

    /// The person's name wins, then the dry run's; only a new branch is named.
    @Test func theNameComesFromThePersonOrTheDryRun() {
        #expect(NewWorkspaceStart.name(chosen: "mine", dryRun: "round-shipping", newBranch: true) == "mine")
        #expect(NewWorkspaceStart.name(chosen: "", dryRun: "round-shipping", newBranch: true) == "round-shipping")
        #expect(NewWorkspaceStart.name(chosen: "", dryRun: nil, newBranch: true) == "")
        #expect(NewWorkspaceStart.name(chosen: "", dryRun: "round-shipping", newBranch: false) == "")
    }
}
