import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The Changes and Agent lenses' parts that need the app: the rows the
/// keys move over, the running turn's edits, the Agent filter, a
/// commit's patch from an older daemon (the pure parts:
/// SulkyCoreTests).
@MainActor
struct FileLensesTests {
    private let web = WorkspaceRepo(repoId: "shop/web", path: "/w/web", branch: "sulky/x", base: "main", isGit: true)

    /// The keys move over Not committed (the repos themselves:
    /// SulkyCoreTests); History's rows are items of their own, a commit's
    /// file with its reference.
    @Test func changesLensKeys() {
        let diffs = [RepoDiff(repo: "shop/web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 1, status: "M", uncommitted: true),
                                                                          FileStat(path: "c.ts", added: 1, status: "M", uncommitted: true),
                                                                          FileStat(path: "b.ts", added: 2, status: "A")])]
        let list = ChangesRepo.list(repos: [web], diffs: diffs)
        let items = ChangesLens.items(list)
        #expect(items.map(\.tab) == [.filePatch(repo: "/w/web", path: "a.ts"), .filePatch(repo: "/w/web", path: "c.ts")])
        #expect(Set(items.map(\.id)).count == items.count)
        #expect(items[0].reference?.text == "@web/a.ts")
        #expect(LensItem.step(items, from: nil, by: 1)?.id == items[0].id)
        #expect(LensItem.step(items, from: nil, by: -1)?.id == items[1].id)
        #expect(LensItem.step(items, from: items[0].id, by: 1)?.id == items[1].id)
        #expect(LensItem.step(items, from: items[1].id, by: 1)?.id == items[1].id, "stays at the end")
        let file = GitHistoryRow(id: GitHistoryRow.fileID("c1", "b.ts"), kind: .file(sha: "c1", FileStat(path: "b.ts")), graph: .empty)
        let commit = GitHistoryRow(id: GitHistoryRow.commitID("c1"), kind: .commit(HistoryCommit(sha: "c1")), graph: .empty)
        #expect(LensItem.history(file, repo: web).tab == .commit(repo: "/w/web", sha: "c1") && LensItem.history(file, repo: web).reference?.text == "@web/b.ts")
        #expect(LensItem.history(commit, repo: web).reference == nil && LensItem.history(commit, repo: web).id == commit.id)
        #expect(LensItem.step([], from: nil, by: 1) == nil)
        // Space: Quick Look on a file's row, not on a commit, not for a
        // daemon on another Mac.
        #expect(items[0].quickLookURL(remote: false) == URL(fileURLWithPath: "/w/web/a.ts"))
        #expect(LensItem.history(commit, repo: web).quickLookURL(remote: false) == nil && items[0].quickLookURL(remote: true) == nil)
    }

    /// The Agent lens's own running edits: the agent's, and those of a
    /// subagent without a section built from its own rows; a subagent
    /// whose rows carry its id keeps its edits.
    @Test func ownEditsLeaveAttributedSubagentsOut() {
        let w = Workspace(path: "/w/web", repos: [web])
        let subs = [AgentGroup.Sub(id: "new", task: "A", files: [], seen: []), AgentGroup.Sub(id: "old", task: "B", files: [])]
        let edits: [String: (editing: Set<String>, edited: Set<String>)] = [
            "": (["/w/web/a.ts"], ["/w/web/b.ts"]),
            "new": (["/w/web/c.ts"], ["/w/web/d.ts"]),
            "old": ([], ["/w/web/e.ts"]),
            "unknown": (["/w/web/f.ts"], []),
        ]
        let own = FileBrowserModel.ownEdits(edits, subs: subs, in: w)
        func key(_ p: String) -> String { FileTree.key("/w/web", p) }
        #expect(own.editing == [key("a.ts"), key("f.ts")])
        #expect(own.edited == [key("b.ts"), key("e.ts")])
    }

    /// The green dot marks only a file an edit call changes right now
    /// (pending or in progress); a finished edit of the running turn is
    /// edited, a failed one neither, and the turn starts after its
    /// prompt.
    @Test func editingNowIsTheRunningCall() {
        func call(_ seq: Int, _ path: String, _ status: String, kind: String = "edit") -> Entry {
            Entry(seq: seq, kind: "tool_call", toolCallId: "t\(seq)", toolKind: kind, files: [Location(path: path)], toolStatus: status)
        }
        let entries = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            call(2, "/w/web/earlier.ts", "pending"),
            Entry(seq: 3, kind: "prompt", text: "again"),
            call(4, "/w/web/done.ts", "completed"),
            call(5, "/w/web/failed.ts", "failed"),
            call(6, "/w/web/read.ts", "in_progress", kind: "read"),
            call(7, "/w/web/now.ts", "in_progress"),
            call(8, "/w/web/asks.ts", "pending"),
            call(9, "/w/web/quiet.ts", ""),
            call(10, "/w/web/again.ts", "completed"),
            call(11, "/w/web/again.ts", "in_progress"),
        ]
        let e = AppModel.turnEdits(entries)
        #expect(e.editing == ["/w/web/now.ts", "/w/web/asks.ts", "/w/web/again.ts"])
        #expect(e.edited == ["/w/web/done.ts", "/w/web/quiet.ts"], "edited again: the dot wins")
        // The calls finish: no dot, edited files of the turn.
        let finished = entries.map { e in
            var e = e
            if e.toolStatus == "in_progress" || e.seq == 8 { e.toolStatus = "completed" }
            return e
        }
        let f = AppModel.turnEdits(finished)
        #expect(f.editing.isEmpty)
        #expect(f.edited == ["/w/web/done.ts", "/w/web/now.ts", "/w/web/asks.ts", "/w/web/quiet.ts", "/w/web/again.ts"])
        #expect(AppModel.turnEdits([]).editing.isEmpty && AppModel.turnEdits([]).edited.isEmpty)
    }

    /// The model's filter: a subagent's focus filter shows as that
    /// subagent; The agent only clears it; Everyone clears both.
    @Test func agentFilterInTheModel() {
        let m = FileBrowserModel()
        m.stage(ref: "shop/x", children: [:], seen: [], lens: .agent, preview: nil)
        let sub = AgentGroup.Sub(id: "a1", task: "Find", files: [(repo: web, path: "a.ts")])
        #expect(m.agentWho == .everyone)
        m.setAgentWho(.subagent("a1"), subagents: [sub])
        #expect(m.agentWho == .subagent("a1") && m.subagentFilter?.task == "Find" && m.agentCount == 1)
        m.setAgentWho(.agent, subagents: [sub])
        #expect(m.agentWho == .agent && m.subagentFilter == nil)
        m.setAgentWho(.everyone, subagents: [sub])
        #expect(m.agentWho == .everyone && !m.agentOnly)
        m.setAgentWho(.subagent("gone"), subagents: [sub])
        #expect(m.agentWho == .everyone, "an unknown subagent changes nothing")
    }

    /// An older daemon rejects the commit scope as unknown: the tab says
    /// it needs a newer one; any other error stays itself.
    @Test func olderDaemonForACommitsPatch() {
        #expect(CommitPatchUnavailable.olderDaemon(RPCError(code: RPCCode.invalidParams, message: "unknown scope \"commit\" (base, uncommitted, turn or session)")))
        #expect(CommitPatchUnavailable.olderDaemon(RPCError(code: RPCCode.invalidParams, message: "reworded",
            data: .object(["error_message": .object(["id": .string("unknown_scope"), "args": .object(["scope": .string("commit")])])]))))
        #expect(CommitPatchUnavailable.olderDaemon(RPCError(code: RPCCode.methodNotFound, message: "no such method")))
        #expect(!CommitPatchUnavailable.olderDaemon(RPCError(code: RPCCode.invalidParams, message: "scope commit needs a commit id")))
        #expect(!CommitPatchUnavailable.olderDaemon(URLError(.badURL)))
    }

    /// The stale card sits below the transcript, outside any scroll view:
    /// measured for the window's minimum (a sliver of width, no height) it
    /// stays small, or the whole window's content overflows its top and
    /// bottom.
    @Test func staleCardMinimumHeightStaysSmall() {
        let file = SeenFile(repo: web, path: "macos/Sulky/Components/PatchLines.swift", seq: 1, readTurn: 1, stale: true, ts: 0,
                            change: FileChange(writer: .workspace("sulky/main"), at: 0))
        let card = StaleCardView(file: file, turn: 1, origin: "Changed by Nicht committete Änderungen in PatchLines.swift · 5m ago",
                                 canTell: true, changed: true, tell: {}, showChanges: {}, dismiss: {})
        let size = NSHostingController(rootView: card).sizeThatFits(in: CGSize(width: 1, height: 0))
        #expect(size.height < 200, "the card claimed \(size.height) pt at its minimum")
    }
}
