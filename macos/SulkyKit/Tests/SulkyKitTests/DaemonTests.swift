import Foundation
import Testing
@testable import SulkyKit

/// SulkyKit against a real daemon built from this repo, with the fake agent
/// (internal/acp/acptest/fakeagent) as harness.
@Suite(.serialized) struct DaemonTests {
    @Test func statusAndVersion() async throws {
        let d = try DaemonFixture()
        do {
            try await d.start()
            let client = SulkyClient(socketPath: d.socket)
            let v = try await client.connect()
            #expect(v.api == SulkyAPI.version)
            #expect(v.methods.contains("status"))
            #expect(await client.supports("system.check"))

            let st = try await client.call(SulkyMethods.status)
            #expect(st.projects.map(\.id) == ["web"])
            #expect(st.rows.map(\.ref) == ["web/main"] || st.rows.count == 1)

            let check = try await client.call(SulkyMethods.systemCheck, SystemCheckParams())
            #expect(check.api == SulkyAPI.version)
            #expect(!check.items.isEmpty)

            let path = try await client.call(SulkyMethods.configPath)
            #expect(!path.effective.isEmpty)

            let cfg = try await client.call(SulkyMethods.projectConfig, ProjectRef(project: "web"))
            #expect(cfg.harness == "fake")
            await client.close()
        } catch {
            Issue.record("\(error)\n\(d.daemonLog.suffix(3000))")
        }
        await d.stop()
        #expect(await d.leftovers().isEmpty)
    }

    /// Start a session, prompt it, decide an approval (fake agent keyword
    /// PERMIT) and see it all through subscribe: the board feed (topic all)
    /// and the session feed (transcript, then session.event).
    @Test func sessionPromptApprovalAndEvents() async throws {
        let d = try DaemonFixture()
        do {
            try await d.start()
            let client = SulkyClient(socketPath: d.socket)
            try await client.connect()
            let (board, boardTask) = record(SulkyFeed.board(socketPath: d.socket))
            defer { boardTask.cancel() }
            try await eventually("board snapshot") { await board.snapshots.count >= 1 }

            let started = try await client.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web", prompt: "hello"))
            #expect(started.harness == "fake")
            let sid = started.id
            try await eventually("first turn ends") {
                try await client.call(SulkyMethods.sessionGet, Target(session: sid)).state == SessionState.awaitingInput
            }
            try await eventually("state change on the board feed") {
                await board.events.contains { $0.type == EventType.sessionStateChanged && $0.sessionId == sid
                    && $0.stateSnapshot?.state == SessionState.awaitingInput }
            }

            let (sessionFeed, sessionTask) = record(SulkyFeed.session(socketPath: d.socket, id: sid))
            defer { sessionTask.cancel() }
            try await eventually("transcript snapshot") { await sessionFeed.snapshots.count >= 1 }
            let transcript = try #require(await sessionFeed.snapshots.first)
            #expect(transcript.entries.contains { $0.kind == "prompt" && $0.text.contains("hello") })

            _ = try await client.call(SulkyMethods.sessionPrompt, SessionPromptParams(session: sid, text: "PERMIT"))
            try await eventually("approval opened") {
                await board.events.contains { $0.type == EventType.approvalOpened && $0.sessionId == sid }
            }
            let open = try await client.call(SulkyMethods.approvalList, ApprovalListParams(session: sid))
            let approval = try #require(open.first)
            #expect(approval.isOpen)
            #expect(approval.choices.contains { $0.kind == Decision.allowOnce })
            let inbox = try await client.call(SulkyMethods.inboxList, InboxListParams())
            #expect(inbox.entries.contains { $0.sessionId == sid && $0.state == SessionState.needsApproval })

            let decided = try await client.call(SulkyMethods.approvalDecide, ApprovalDecideParams(id: approval.id, decision: Decision.allowOnce))
            #expect(decided.decision == Decision.allowOnce)
            try await eventually("approval decided on the feed") {
                await board.events.contains { $0.type == EventType.approvalDecided && $0.sessionId == sid }
            }
            try await eventually("second turn ends") {
                try await client.call(SulkyMethods.sessionGet, Target(session: sid)).state == SessionState.awaitingInput
            }
            try await eventually("live frames on the session feed") {
                await sessionFeed.events.contains { $0.type == EventType.sessionEvent && $0.sessionEvent?.kind == "permission" }
            }
            // Board events never carry raw frames.
            #expect(await !board.events.contains { $0.type == EventType.sessionEvent })
            #expect(await board.disconnects == 0)
            await client.close()
        } catch {
            Issue.record("\(error)\n\(d.daemonLog.suffix(3000))")
        }
        await d.stop()
        #expect(await d.leftovers().isEmpty)
    }

    /// The editor setting and Open in <editor>: `[editor]` with a command of
    /// its own, what config.editor says of it, the argv workspace.open builds
    /// for a file at a line, a patch through config.set_editor, and the
    /// answer when no editor is found (an empty argv and a message, no error).
    @Test func editorConfigAndOpen() async throws {
        let d = try DaemonFixture()
        do {
            let script = d.home + "/zed-stand-in"
            try "#!/bin/sh\n".write(toFile: script, atomically: true, encoding: .utf8)
            chmod(script, 0o755)
            try await d.start(extraConfig: "[editor]\nname = \"zed\"\ncommand = \"\(script)\"\n")
            try "one\ntwo\nthree\n".write(toFile: d.repo + "/a.txt", atomically: true, encoding: .utf8)
            let client = SulkyClient(socketPath: d.socket)
            try await client.connect()
            #expect(await client.supports("config.editor"))

            let c = try await client.call(SulkyMethods.configEditor)
            #expect(c.name == "zed" && c.command == script && c.nameLabel == "Zed")
            #expect(c.available && c.resolved?.id == "zed" && c.resolved?.name == "Zed" && c.resolved?.path == script)
            #expect(c.known.contains { $0.id == "vscode" && $0.name == "VS Code" })
            #expect(EditorAction(config: c, remote: false).titleName == "Zed")

            let open = try await client.call(SulkyMethods.workspaceOpen, WorkspaceOpenParams(workspace: "web/main", path: "a.txt", line: 3))
            #expect(open.editor == "Zed" && open.msg == nil)
            #expect(open.argv.first == script && open.argv.last?.hasSuffix("/a.txt:3") == true)

            // A name the daemon does not know is refused; nothing changes.
            await #expect(throws: SulkyError.self) { try await client.call(SulkyMethods.configSetEditor, EditorPatch(name: "nope")) }
            #expect(try await client.call(SulkyMethods.configEditor).name == "zed")

            // Xcode has no command to find with this folder of apps off: nothing opens.
            let none = try await client.call(SulkyMethods.configSetEditor, EditorPatch(name: "xcode", command: ""))
            #expect(none.name == "xcode" && none.nameLabel == "Xcode" && !none.available && none.resolved == nil)
            #expect(!EditorAction(config: none, remote: false).menuEnabled)
            #expect(EditorChoices(none).note == .missing)
            let nothing = try await client.call(SulkyMethods.workspaceOpen, WorkspaceOpenParams(workspace: "web/main"))
            #expect(nothing.argv.isEmpty && nothing.msg?.id == "no_editor")
            await client.close()
        } catch {
            Issue.record("\(error)\n\(d.daemonLog.suffix(3000))")
        }
        await d.stop()
        #expect(await d.leftovers().isEmpty)
    }

    /// A feed survives a daemon restart: it reports the loss, reconnects and
    /// brings a fresh snapshot, while the session keeps running in its shim.
    @Test func feedReconnectsAfterDaemonRestart() async throws {
        let d = try DaemonFixture()
        do {
            try await d.start()
            let (board, task) = record(SulkyFeed.board(socketPath: d.socket, backoff: Backoff(initial: .milliseconds(100))))
            defer { task.cancel() }
            try await eventually("snapshot") { await board.snapshots.count == 1 }
            try await d.restart()
            try await eventually("reconnected", timeout: .seconds(15)) { await board.snapshots.count >= 2 }
            #expect(await board.disconnects >= 1)
        } catch {
            Issue.record("\(error)\n\(d.daemonLog.suffix(3000))")
        }
        await d.stop()
        #expect(await d.leftovers().isEmpty)
    }
}
