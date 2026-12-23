import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// New workspace: ↩ with nothing typed creates the workspace at once and
/// starts no agent (board 501); the daemon names it with a word.
@MainActor struct NewWorkspaceEmptyTests {
    private func draft(also: [String] = []) -> NewWorkspaceDraft {
        NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: nil, branches: [], also: also)
    }

    /// Nothing typed and no name of the person's: no name goes along, not
    /// even in the dry run, so the daemon answers with the real word.
    @Test func emptyCallSendsNoName() {
        let d = draft()
        #expect(d.params(prompt: "", dryRun: true).name.isEmpty)
        #expect(d.params(prompt: "").name.isEmpty)
        d.branchField = "round-shipping"
        #expect(d.params(prompt: "", dryRun: true).name == "round-shipping", "the person's own name still goes")
    }

    /// The field may send while empty only for one project, and only in the
    /// composer that creates.
    @Test func emptyFieldSendsOnlyWhileCreatingOneProject() {
        let one = draft()
        #expect(one.composer.promptText.isEmpty && one.nothingTyped)
        #expect(one.composer.canSend)
        one.composer.setDraft("fix the login")
        #expect(one.composer.canSend && !one.nothingTyped)
        one.composer.setDraft("")
        #expect(one.composer.canSend)

        let many = draft(also: ["blog"])
        #expect(many.isMany && !many.nothingTyped)
        #expect(!many.composer.canSend, "several projects need a prompt")
        many.composer.setDraft("one prompt")
        #expect(many.composer.canSend)

        // Attachments without words: the daemon starts no agent only for a
        // call with nothing at all, so the field waits for words.
        one.composer.prefill(text: "", attach: "/tmp/a.png")
        #expect(one.composer.promptAttachments.count == 1 && !one.composer.canSend)
    }

    /// A session's composer keeps an empty ↩ a no-op.
    @Test func sessionComposerRefusesEmpty() {
        let c = ComposerModel(ref: "shop/main", app: nil)
        #expect(c.promptText.isEmpty && !c.canSend)
        c.setDraft("hello")
        #expect(c.canSend)
    }

    /// The Branch field reads the dry run's word with nothing typed, and
    /// the dry run's line says the first prompt renames it.
    @Test func branchIsAWordUntilTheFirstPrompt() {
        let repo = WorkspaceRepo(repoId: "shop", path: "/w/shop", branch: "sulky/linden", base: "main", isWorktree: true)
        let preview = Workspace(name: "linden", kind: "worktree", repos: [repo])
        let d = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: preview, branches: [])
        #expect(d.newBranchName == "sulky/linden")
        #expect(d.branchFromWord)
        #expect(d.plan.contains("sulky/linden") && d.plan.contains("renamed from your first prompt"))
        #expect(d.branchState == .follows(derived: "linden"))
        d.composer.setDraft("ship rounds")
        #expect(!d.branchFromWord && !d.plan.contains("renamed from"))
        d.composer.setDraft("")
        d.branchField = "mine"
        #expect(!d.branchFromWord)
    }

    /// Each new word cancels the dry run still waiting; the cancelled call
    /// is no refusal, so the plan line never flashes red while typing.
    @Test func cancelledDryRunIsNoRefusal() async {
        let app = AppModel(settings: AppSettings(store: MemoryStore()))
        for also in [[], ["blog"]] {
            let d = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: nil, branches: [], app: app, also: also)
            let t = Task { @MainActor in await d.refreshPreview(prompt: "manc") }
            t.cancel()
            await t.value
            #expect(d.refusal == nil, "projects: \(["shop"] + also)")
        }
    }
}
