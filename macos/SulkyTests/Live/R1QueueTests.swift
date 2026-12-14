import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Prompts held until the turn ends, and a pull
/// request that becomes ready to merge from the forge's checks.
@Suite(.serialized)
struct R1QueueTests {
    /// ↩ during a turn queues the prompt (“sends when the turn ends”); the
    /// daemon sends it once the turn ends.
    @Test func promptDuringTurnQueuesAndGoesAfterTurn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("web/a running") { model.row("web/a")?.session?.state == SessionState.running }
            model.select(ref: "web/a")
            try await waitUntil("the turn runs in the shown session") { model.session.turnRunning }
            #expect(await model.session.send("second", attachments: []))
            #expect(model.result?.text.contains("sends when the turn ends") == true)
            try await waitUntil("the queued line") { model.session.session?.promptQueued == "second" }
            #expect(model.activeScopes.contains(.queuedLine))

            await model.session.cancelTurn()
            try await waitUntil("the prompt went out after the turn") {
                model.session.entries.contains { $0.kind == "message" && $0.text == "echo: second" }
            }
            #expect(model.session.session?.promptQueued.isEmpty == true)
        }
    }

    /// ⌘⌫ on the queued line removes the held prompt.
    @Test func removeQueuedPrompt() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("web/a running") { model.row("web/a")?.session?.state == SessionState.running }
            model.select(ref: "web/a")
            // Its own transcript, not the one shown before (it stays until
            // the new snapshot).
            try await waitUntil("shown") { !model.session.loading && !model.session.isStale }
            try await waitUntil("the turn runs") { model.session.turnRunning }
            _ = await model.session.send("second", attachments: [])
            try await waitUntil("queued") { model.session.session?.promptQueued == "second" }
            await model.session.unqueue()
            #expect(model.result?.text == "queued prompt removed")
            try await waitUntil("the queued line leaves") { model.session.session?.promptQueued.isEmpty == true }
            await model.session.cancelTurn()
            try await waitUntil("the turn ended") { model.session.session?.state == SessionState.awaitingInput }
            #expect(!model.session.entries.contains { $0.text == "echo: second" })
        }
    }

    /// Prompts queue as a list (QueueList): a second ↩ goes behind the
    /// first without asking, ⌘⌫ drops the last, and they go out one per
    /// turn in order.
    @Test func secondQueuedPromptGoesBehind() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("web/a running") { model.row("web/a")?.session?.state == SessionState.running }
            model.select(ref: "web/a")
            try await waitUntil("the turn runs") { model.session.turnRunning }
            #expect(await model.session.send("one", attachments: []))
            try await waitUntil("queued") { model.session.queued.map(\.text) == ["one"] }
            #expect(await model.session.send("two", attachments: []))
            #expect(model.pendingConfirm == nil)
            #expect(model.result?.text.contains("as 2") == true)
            try await waitUntil("behind it") { model.session.queued.map(\.text) == ["one", "two"] }
            // The old field still names the first.
            #expect(model.session.session?.promptQueued == "one")
            #expect(AppCommand.command(.removeQueued).isEnabled(model))
            await model.session.cancelTurn()
            try await waitUntil("both went out, in order") {
                let texts = model.session.entries.filter { $0.kind == "message" }.map(\.text)
                guard let one = texts.firstIndex(of: "echo: one"), let two = texts.firstIndex(of: "echo: two") else { return false }
                return one < two
            }
            #expect(model.session.queued.isEmpty)
        }
    }

    /// A pull request with green checks is a review entry “ready to merge”:
    /// listed, but it does not need you (no badge).
    @Test func pullRequestReadyAfterGreenChecks() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.env["SULKY_TEST_PR_CHECK"] = "200ms"
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            let path = try #require(model.row("web/a")?.workspace.repos.first?.path)
            try d.write("index.html", "v2\n", in: path)
            let commit = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Rework index"))
            #expect(commit.commits.count == 1)
            let pr = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
            #expect(pr.prs.first?.created == true)
            let badge = NSApp.dockTile.badgeLabel

            try await d.fakeGH!.setChecks("pending")
            try await waitUntil("checks pending on the row") { model.row("web/a")?.workspace.repos.first?.prChecks == "pending" }
            #expect(!model.inbox.contains { $0.isPRReady })

            try await d.fakeGH!.setChecks("success")
            try await waitUntil("ready to merge in the inbox") { model.inbox.contains { $0.isPRReady && $0.workspace == "web/a" } }
            let ready = try #require(model.inbox.first { $0.isPRReady })
            #expect(!ready.needsYou)
            #expect(ready.review?.prNumber == 1)
            #expect(InboxKind.of(ready) == .review)
            #expect(NSApp.dockTile.badgeLabel == badge)
        }
    }
}
