import Foundation
import SulkyKit
import Testing

/// The Changes and Agent lenses' pure parts: the repos of Changes, the
/// Agent lens's turns and subagents.
struct FileLensesTests {
    private let web = WorkspaceRepo(repoId: "shop/web", path: "/w/web", branch: "sulky/x", base: "main", isGit: true)

    /// Not committed is the diff's uncommitted files; a repo with nothing
    /// is one line; repos without git are left out.
    @Test func changesPerRepo() {
        let api = WorkspaceRepo(repoId: "shop/api", path: "/w/api", branch: "sulky/x", base: "main", isGit: true)
        let docs = WorkspaceRepo(repoId: "shop/docs", path: "/w/docs")
        let diffs = [RepoDiff(repo: "shop/web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 1, status: "M", uncommitted: true),
                                                                          FileStat(path: "b.ts", added: 2, status: "A")])]
        let list = ChangesRepo.list(repos: [web, api, docs], diffs: diffs)
        #expect(list.map(\.name) == ["web", "api"])
        #expect(list[0].uncommitted.map(\.path) == ["a.ts"] && list[0].changed == 2 && list[0].hasChanges)
        #expect(!list[1].hasChanges)
    }

    /// A turn's length reaches its section; none for Now or for a turn
    /// without a start.
    @Test func agentGroupsCarryTurnSeconds() {
        let seen = [
            SeenFile(repo: web, path: "a.ts", seq: 90, readTurn: 0, stale: false, ts: 0),
            SeenFile(repo: web, path: "b.ts", seq: 80, readTurn: 70, stale: false, ts: 0),
            SeenFile(repo: web, path: "c.ts", seq: 40, readTurn: 30, stale: false, ts: 0),
        ]
        let seconds: [Int: Int] = [0: 5, 70: 100]
        let groups = AgentGroup.groups(seen: seen, editing: [], subagents: [], who: .everyone, staleOnly: false,
                                       turnNumber: { _ in nil }, turnSeconds: { seconds[$0] })
        #expect(groups.map(\.seconds) == [nil, 100, nil])
        #expect(AgentGroup.turnSeconds(startedAt: 1_000, endedAt: 101_500) == 100)
        #expect(AgentGroup.turnSeconds(startedAt: 0, endedAt: 101_500) == nil)
        #expect(AgentGroup.turnSeconds(startedAt: 5_000, endedAt: 1_000) == nil)
    }

    /// Newest first: Now (editing, then what the running turn saw), each
    /// ended turn with its edits before its reads, a file read in one turn
    /// and edited in another in both; a subagent's files under its task,
    /// not in the agent's turns; stale carries “changed since”.
    @Test func agentGroupsByTurn() {
        let seen = [
            SeenFile(repo: web, path: "src/total.ts", seq: 90, readTurn: 0, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/tax.ts", seq: 80, readTurn: 30, editTurn: 70, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/tax.test.ts", seq: 75, editTurn: 70, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/money.ts", seq: 40, readTurn: 30, stale: true, ts: 0),
            SeenFile(repo: web, path: "src/invoice.ts", seq: 35, readTurn: 30, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/fresh.ts", seq: 95, readTurn: 0, stale: false, ts: 0),
        ]
        let sub = AgentGroup.Sub(id: "a1", task: "Find every caller", files: [(repo: web, path: "src/invoice.ts"), (repo: web, path: "src/orders.go")])
        let editing: Set<String> = [FileTree.key("/w/web", "src/total.ts")]
        let numbers: [Int: Int] = [0: 8, 70: 7, 30: 3]
        let groups = AgentGroup.groups(seen: seen, editing: editing, subagents: [sub], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(groups.map(\.kind) == [.now(8), .turn(seq: 70, number: 7), .turn(seq: 30, number: 3), .subagent(id: "a1", task: "Find every caller")])
        #expect(groups[0].rows.map(\.path) == ["src/total.ts", "src/fresh.ts"] && groups[0].rows.map(\.mark) == [.editing, .read])
        #expect(groups[1].rows.map(\.path) == ["src/tax.ts", "src/tax.test.ts"] && groups[1].rows.allSatisfy { $0.mark == .edited })
        #expect(groups[2].rows.map(\.path) == ["src/tax.ts", "src/money.ts"], "invoice.ts sits under the subagent")
        #expect(groups[2].rows.map(\.mark) == [.read, .stale])
        #expect(groups[3].rows.map(\.path) == ["src/invoice.ts", "src/orders.go"] && groups[3].rows.allSatisfy { $0.mark == .read })
        #expect(groups[1].counts == (edited: 2, read: 0) && groups[2].counts == (edited: 0, read: 2))
        // tax.ts edited and read counts once, as edited.
        #expect(AgentGroup.summary(groups) == (files: 7, edited: 3, read: 4, stale: 1))

        // The filter: the agent only, one subagent, changed since.
        let agent = AgentGroup.groups(seen: seen, editing: editing, subagents: [sub], who: .agent, staleOnly: false) { numbers[$0] }
        #expect(!agent.contains { if case .subagent = $0.kind { true } else { false } })
        let one = AgentGroup.groups(seen: seen, editing: editing, subagents: [sub], who: .subagent("a1"), staleOnly: false) { numbers[$0] }
        #expect(one.map(\.id) == ["subagent a1"])
        let stale = AgentGroup.groups(seen: seen, editing: editing, subagents: [sub], who: .everyone, staleOnly: true) { numbers[$0] }
        #expect(stale.map(\.id) == ["turn 30"] && stale[0].rows.map(\.path) == ["src/money.ts"])
        // Turn numbers not loaded yet: still grouped.
        let unknown = AgentGroup.groups(seen: seen, editing: [], subagents: [], who: .everyone, staleOnly: false) { _ in nil }
        #expect(unknown.first?.kind == .now(nil) && unknown.contains { $0.kind == .turn(seq: 70, number: nil) })
    }

    /// Under Now the file being edited carries the dot; one whose edit
    /// finished is an edited row of the turn, also before
    /// `session.files_read` says so; a subagent's finished edit stays
    /// under the subagent.
    @Test func agentNowEditedAfterTheCallEnds() {
        let seen = [
            SeenFile(repo: web, path: "src/total.ts", seq: 90, readTurn: 0, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/tax.ts", seq: 80, editTurn: 0, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/old.ts", seq: 20, readTurn: 10, stale: false, ts: 0),
        ]
        let sub = AgentGroup.Sub(id: "a1", task: "Find", files: [(repo: web, path: "src/theirs.ts")])
        func key(_ path: String) -> String { FileTree.key("/w/web", path) }
        let numbers: [Int: Int] = [0: 4, 10: 3]
        // tax.ts's edit runs: the dot; it ended: edited.
        let running = AgentGroup.groups(seen: seen, editing: [key("src/tax.ts")], subagents: [], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(running[0].kind == .now(4) && running[0].rows.map(\.mark) == [.editing, .read])
        let ended = AgentGroup.groups(seen: seen, editing: [], edited: [key("src/tax.ts")], subagents: [], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(ended[0].rows.map(\.path) == ["src/tax.ts", "src/total.ts"] && ended[0].rows.map(\.mark) == [.edited, .read])
        // Not listed by files_read yet, or only as read: edited under Now.
        let lagging = AgentGroup.groups(seen: seen, editing: [], edited: [key("src/total.ts"), key("src/new.ts"), key("src/theirs.ts")],
                                        subagents: [sub], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(lagging[0].rows.map(\.path) == ["src/tax.ts", "src/new.ts", "src/total.ts"])
        #expect(lagging[0].rows.allSatisfy { $0.mark == .edited })
        #expect(lagging.map(\.id) == ["now", "turn 10", "subagent a1"])
    }

    /// `session.files_read` by caller: the agent's rows, each subagent's;
    /// a subagent no row names counts as recorded before the daemon said
    /// whose a call was, unless it started after a row named one.
    @Test func seenByCaller() {
        let rows = [
            FileReadInfo(repo: "shop/web", rel: "src/a.ts", kind: "read", seq: 10, ts: 1_000, turn: 20),
            FileReadInfo(repo: "shop/web", rel: "src/a.ts", kind: "edit", seq: 30, ts: 3_000, turn: 40, subagent: "a2"),
            FileReadInfo(repo: "shop/web", rel: "src/b.ts", kind: "read", seq: 31, ts: 3_100, turn: 40, subagent: "a2", stale: true),
        ]
        let by = SeenByCaller(rows: rows, repos: [web])
        #expect(by.attributedSince == 3_000)
        #expect(by.of("a2", startedAt: 2_000)?.map(\.path) == ["src/b.ts", "src/a.ts"], "its own rows, newest first")
        #expect(by.of("a1", startedAt: 500) == nil, "started before any row named a subagent")
        #expect(by.of("a3", startedAt: 3_500) == [], "started later, no finished call yet")
        #expect(by.own(attributed: ["a2"]).map(\.path) == ["src/a.ts"] && by.own(attributed: ["a2"])[0].editTurn == nil,
                "the agent read a.ts; the subagent's edit is its own")
        #expect(by.own(attributed: []).first { $0.path == "src/a.ts" }?.editTurn == 40, "a subagent the lens does not know stays with the agent")
        #expect(SeenByCaller(rows: [rows[0]], repos: [web]).attributedSince == nil)
    }

    /// Who changed a stale file: another workspace's session, the agent's
    /// own later call, one of its subagents, or nobody sulky can name
    /// (“outside sulky”); a daemon that did not say when names nobody,
    /// and a file not stale has no change. The Agent lens's stale rows
    /// carry it.
    @Test func staleChangeWriter() {
        let other = FileWriter(session: "s2", workspace: "shop/fix", harness: "codex")
        #expect(FileChange.of(stale: true, at: 5_000, by: other, session: "s1") == FileChange(writer: .workspace("shop/fix"), at: 5_000))
        #expect(FileChange.of(stale: true, at: 5_000, by: FileWriter(session: "s1", workspace: "shop/x"), session: "s1")?.writer == .agent)
        #expect(FileChange.of(stale: true, at: 5_000, by: FileWriter(session: "s1", workspace: "shop/x", subagent: "a1"), session: "s1")?.writer == .subagent("a1"))
        #expect(FileChange.of(stale: true, at: 5_000, by: nil, session: "s1") == FileChange(writer: .outside, at: 5_000))
        #expect(FileChange.of(stale: true, at: 0, by: nil, session: "s1") == nil, "an older daemon: never invent “outside sulky”")
        #expect(FileChange.of(stale: true, at: 0, by: other, session: "s1") == nil, "no time, no line")
        #expect(FileChange.of(stale: false, at: 5_000, by: other, session: "s1") == nil)

        let rows = [
            FileReadInfo(repo: "shop/web", rel: "src/a.ts", kind: "read", seq: 10, ts: 1_000, turn: 20, stale: true, changedAt: 9_000, changedBy: other),
            FileReadInfo(repo: "shop/web", rel: "src/b.ts", kind: "read", seq: 11, ts: 1_100, turn: 20, stale: true, changedAt: 9_500),
            FileReadInfo(repo: "shop/web", rel: "src/c.ts", kind: "read", seq: 12, ts: 1_200, turn: 20),
        ]
        let seen = SeenFile.list(rows, repos: [web], session: "s1")
        let by = Dictionary(uniqueKeysWithValues: seen.map { ($0.path, $0.change) })
        #expect(by["src/a.ts"] == FileChange(writer: .workspace("shop/fix"), at: 9_000))
        #expect(by["src/b.ts"] == FileChange(writer: .outside, at: 9_500))
        #expect(by["src/c.ts"] == .some(nil))
        let groups = AgentGroup.groups(seen: seen, editing: [], subagents: [], who: .everyone, staleOnly: true) { _ in 1 }
        #expect(groups.flatMap(\.rows).map(\.change) == [by["src/b.ts"]!, by["src/a.ts"]!], "the stale rows carry who changed them, newest first")
    }

    /// With `files_read.subagent` a subagent's section is built like the
    /// agent's – edits now, edited, read, stale – and the agent keeps the
    /// files it touched itself, even one the subagent named too. Without
    /// (rows from before) the old way stays: its names as read, not in
    /// the agent's turns.
    @Test func subagentSectionFromItsOwnRows() {
        func key(_ path: String) -> String { FileTree.key("/w/web", path) }
        let own = [
            SeenFile(repo: web, path: "src/shared.ts", seq: 20, readTurn: 30, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/mine.ts", seq: 10, editTurn: 30, stale: false, ts: 0),
        ]
        let theirs = [
            SeenFile(repo: web, path: "src/money.ts", seq: 27, readTurn: 30, stale: true, ts: 0),
            SeenFile(repo: web, path: "src/shared.ts", seq: 26, readTurn: 30, stale: false, ts: 0),
            SeenFile(repo: web, path: "src/fix.ts", seq: 25, editTurn: 30, stale: false, ts: 0),
        ]
        let sub = AgentGroup.Sub(id: "a1", task: "Fix", files: [(repo: web, path: "src/shared.ts")], seen: theirs,
                                 editing: [key("src/now.ts")], edited: [key("src/done.ts")])
        let numbers: [Int: Int] = [30: 2]
        let groups = AgentGroup.groups(seen: own, editing: [], subagents: [sub], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(groups.map(\.id) == ["turn 30", "subagent a1"])
        #expect(groups[0].rows.map(\.path) == ["src/mine.ts", "src/shared.ts"], "the agent keeps shared.ts it read itself")
        #expect(groups[1].rows.map(\.path) == ["src/now.ts", "src/fix.ts", "src/done.ts", "src/money.ts", "src/shared.ts"])
        #expect(groups[1].rows.map(\.mark) == [.editing, .edited, .edited, .stale, .read])
        #expect(groups[1].counts == (edited: 2, read: 2))
        let one = AgentGroup.groups(seen: own, editing: [], subagents: [sub], who: .subagent("a1"), staleOnly: true) { numbers[$0] }
        #expect(one.map(\.id) == ["subagent a1"] && one[0].rows.map(\.path) == ["src/money.ts"])

        // Recorded before: shared.ts sits under the subagent alone.
        let old = AgentGroup.Sub(id: "a1", task: "Fix", files: [(repo: web, path: "src/shared.ts")])
        let before = AgentGroup.groups(seen: own, editing: [], subagents: [old], who: .everyone, staleOnly: false) { numbers[$0] }
        #expect(before[0].rows.map(\.path) == ["src/mine.ts"] && before[1].rows.map(\.mark) == [.read])
    }

    /// Before the first diff arrives the count is unknown (nil), not 0;
    /// once loaded, 0 means no changes. The lens falls back to All either way.
    @Test func changedCountIsUnknownUntilLoaded() {
        let diffs = [RepoDiff(repo: "web", numstat: [FileStat(path: "a", added: 1), FileStat(path: "b", added: 2)]), RepoDiff(repo: "api")]
        #expect(FileBrowsing.changedCount([], loaded: false) == nil)
        #expect(FileBrowsing.changedCount(diffs, loaded: false) == nil)
        #expect(FileBrowsing.changedCount([], loaded: true) == 0)
        #expect(FileBrowsing.changedCount(diffs, loaded: true) == 2)
    }
}
