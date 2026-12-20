import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// ⌘F across transcripts, Project › Activity
/// and the Usage window's numbers, against the daemon's index.
@Suite(.serialized)
struct R4dSearchTests {
    /// Waits until the daemon's index answers a query with n hits.
    static func indexed(_ api: SulkyClient, _ query: String, hits n: Int) async throws {
        try await waitUntil("\(query) indexed") {
            (try? await api.call(SulkyMethods.sessionSearch, SessionSearchParams(query: query, limit: 50)))?.hits.count == n
        }
    }

    /// Hits are counted per session, and the underline sits on the word –
    /// also after umlauts and an emoji (offsets in code points).
    @Test func hitsCountSessionsAndHighlightOffsets() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "Grüße 🎉 banana bread")
            try await startSession(api, workspace: "web/b", prompt: "banana split")
            try await Self.indexed(api, "banana", hits: 4)
            model.search = "banana"
            #expect(model.showsHits)
            try await waitUntil("hits") { model.transcriptSearch.phase == .done && model.transcriptSearch.hits.count == 4 }
            let search = model.transcriptSearch
            #expect(search.sessions == 2)
            let emoji = try #require(search.hits.first { $0.kind == "prompt" && $0.snippet.contains("🎉") })
            #expect(emoji.matchedWords == ["banana"])
            let underlined = emoji.highlighted.runs.filter { $0.underlineStyle != nil }.map { String(emoji.highlighted[$0.range].characters) }
            #expect(underlined == ["banana"])
            #expect(emoji.speaker == "You")
            #expect(search.hits.contains { $0.kind == "message" && $0.speaker == "Agent" })
        }
    }

    /// Typing fast never shows an older query's hits: a new query clears
    /// them at once, and only its own answer lands.
    @Test func fastTypingNeverShowsOlderHits() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "banana bread")
            try await Self.indexed(api, "banana", hits: 2)
            model.search = "banana"
            try await waitUntil("hits") { model.transcriptSearch.hits.count == 2 }
            model.search = "zzzq"
            #expect(model.transcriptSearch.hits.isEmpty && model.transcriptSearch.phase == .searching)
            model.search = "bread"
            try await waitUntil("the last query's answer") { model.transcriptSearch.phase == .done }
            #expect(model.transcriptSearch.hits.count == 2 && model.transcriptSearch.query == "bread")
            #expect(model.transcriptSearch.hits.allSatisfy { $0.matchedWords == ["bread"] })

            model.transcriptSearch.move(1)
            #expect(model.transcriptSearch.selected == 0)
            model.transcriptSearch.move(5)
            #expect(model.transcriptSearch.selected == 1)
            model.search = ""
            #expect(model.transcriptSearch.phase == .idle && model.transcriptSearch.hits.isEmpty && !model.showsHits)
        }
    }

    /// Only punctuation: no hits and no error.
    @Test func punctuationOnlyNoHitsNoError() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            model.search = "???"
            try await waitUntil("answered") { model.transcriptSearch.phase != .searching }
            #expect(model.transcriptSearch.phase == .done && model.transcriptSearch.hits.isEmpty)
        }
    }

    /// ↩ on a hit opens the workspace at the entry; a hit older than the
    /// loaded tail is fetched (the app reaches back).
    @Test func openHitRevealsAndReachesBack() async throws {
        try await withApp { d, model, api in
            // 1400 entries: the hit lies more than one page before the tail.
            try await startSession(api, workspace: "web/l", prompt: "LONG:700")
            try await waitUntil("the long turn", timeout: 30) { model.row("web/l")?.session?.lastSummary == "long 700" }
            try await Self.indexed(api, "\"line 3\"", hits: 1)
            model.search = "\"line 3\""
            try await waitUntil("the hit") { model.transcriptSearch.hits.count == 1 }
            let hit = try #require(model.transcriptSearch.hits.first)
            model.openHit(hit)
            #expect(model.selection == .entry("web/l") && model.view == .inbox && model.hitPeek == nil)
            #expect(model.session.revealSeq == hit.seq && model.session.revealWords == hit.matchedWords && !hit.matchedWords.isEmpty)
            try await waitUntil("reached back to the hit", timeout: 15) {
                (model.session.entries.first?.seq ?? .max) <= hit.seq && model.session.entries.count > 2 * SessionModel.tail
            }
            // The pages went in front of the tail, in order.
            let seqs = model.session.entries.map(\.seq)
            #expect(seqs == seqs.sorted())
            #expect(model.session.entries.contains { $0.text.contains("long 700") }, "the tail stays")
        }
    }

    /// A hit in an earlier session, or an archived workspace, opens in a
    /// sheet instead.
    @Test func hitInEarlierSessionOrArchivedOpensSheet() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/e", prompt: "ancient okapi")
            try await waitUntil("done") { model.row("web/e")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/e"))
            try await waitUntil("stopped") { model.row("web/e")?.session?.isActive != true }
            try await startSession(api, workspace: "web/e", prompt: "fresh start", create: false)
            try await waitUntil("the new session") { model.row("web/e")?.session?.lastSummary == "echo: fresh start" }
            try await Self.indexed(api, "okapi", hits: 2)
            model.search = "okapi"
            try await waitUntil("hits") { model.transcriptSearch.hits.count == 2 }
            let old = try #require(model.transcriptSearch.hits.first)
            #expect(old.sessionId != model.row("web/e")?.session?.id)
            model.openHit(old)
            #expect(model.hitPeek == old)
            model.hitPeek = nil

            try await startSession(api, workspace: "web/old", prompt: "a lemur story")
            try await waitUntil("done") { model.row("web/old")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/old"))
            try await waitUntil("stopped") { model.row("web/old")?.session?.isActive != true }
            _ = try await api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/old"))
            try await waitUntil("archived") { model.row("web/old") == nil }
            try await Self.indexed(api, "lemur", hits: 2)
            model.search = "lemur"
            try await waitUntil("hits") { model.transcriptSearch.hits.count == 2 }
            let archived = try #require(model.transcriptSearch.hits.first)
            #expect(archived.archived)
            model.openHit(archived)
            #expect(model.hitPeek == archived)
        }
    }

    /// On the Board the search only filters cards: no hit list.
    @Test func boardViewOnlyFiltersCards() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "banana bread")
            try await startSession(api, workspace: "web/b", prompt: "cherry pie")
            try await waitUntil("both") { model.row("web/a") != nil && model.row("web/b") != nil }
            model.view = .board
            model.search = "banana"
            #expect(!model.showsHits)
            try await waitUntil("filtered") { model.filtered(model.inbox).map(\.workspace) == ["web/a"] }
            model.view = .inbox
            #expect(model.showsHits)
        }
    }

    /// Project › Activity: a lane per workspace with its turns (tool calls
    /// in the detail) and commits, over the range.
    @Test func activityTapesTurnsToolsAndCommits() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms" // commits come with the git check
        try await withApp(o) { d, model, api in
            let now = Date()
            #expect(ActivityRange.hour1.from(now: now) == Int(now.timeIntervalSince1970 - 3600) * 1000)
            // Today starts at midnight: before four hours ago only after 04:00.
            #expect(ActivityRange.today.from(now: now) == Int(Calendar.current.startOfDay(for: now).timeIntervalSince1970) * 1000)

            // DELAY: a turn that runs long enough to leave a running span.
            try await startSession(api, workspace: "web/x", prompt: "DELAY EDIT")
            try await waitUntil("edited") { model.row("web/x")?.session?.lastSummary == "edited" }
            let path = try #require(model.row("web/x")?.workspace.repos.first?.path)
            try d.write("done.txt", "d\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/x", message: "From this turn"))
            var result: ProjectActivityResult?
            try await waitUntil("the lane with its turn and commit") {
                let to = Int(Date().timeIntervalSince1970 * 1000)
                result = try? await api.call(SulkyMethods.projectActivity, ProjectActivityParams(project: "web", from: ActivityRange.hour1.from(now: now), to: to))
                let lane = result?.lanes.first { $0.workspace == "web/x" }
                return lane?.spans.contains { $0.state == SessionState.running } == true && lane?.commits.count == 1
            }
            let r = try #require(result)
            let lane = try #require(r.lanes.first { $0.workspace == "web/x" })
            let tape = ActivityTape(lane, to: r.to)
            #expect(tape.turns.count == 1 && tape.events.count >= 2, "\(tape.events)")
            #expect(tape.events.contains { if case .commit(let c) = $0 { c.subject == "From this turn" } else { false } })
            #expect(tape.live?.state == SessionState.awaitingInput)
            let turn = try #require(tape.turns.first)
            #expect(tape.number(of: turn) == 1)
            let transcript = try await api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: turn.session))
            #expect(transcript.entries.contains { $0.kind == "tool_call" && $0.toolKind == "edit" })
        }
    }

    /// The Usage window's numbers equal `project.usage`: sessions, what
    /// was costed, per currency; the ranges start where they should.
    @Test func usageMatchesProjectUsageAndRanges() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await startSession(api, workspace: "web/b", prompt: "COST:1.5 pricey")
            try await waitUntil("costs reported") { model.row("web/a")?.session?.cost == 0.25 && model.row("web/b")?.session?.cost == 1.5 }
            let now = Date()
            let today = UsageRange.today.since(now: now, calendar: .current)
            let week = UsageRange.week.since(now: now, calendar: .current)
            let month = UsageRange.month.since(now: now, calendar: .current)
            #expect(week < today && month < week)
            let rows = try await api.call(SulkyMethods.projectUsage, ProjectUsageParams(project: "web", since: today)).rows
            let row = try #require(rows.first)
            #expect(rows.count == 1 && row.sessions == 2 && row.costed == 2 && row.cost == 1.75 && row.currency == "USD")
            #expect(billed(row) && account(row.harness, row.authMode).hasSuffix("provider"))
            let c = try #require(cost(rows))
            #expect(c.text == money(1.75, "USD") && c.partial == nil)
            #expect(cost([]) == nil)
            let partial = try #require(cost([UsageRow(harness: "fake", authMode: "provider", currency: "USD", sessions: 3, costed: 2, cost: 1.75)]))
            #expect(partial.text.hasPrefix("≥ ") && partial.partial == "2 of 3 reported")
            let later = try await api.call(SulkyMethods.projectUsage, ProjectUsageParams(project: "web", since: Int(now.timeIntervalSince1970 * 1000) + 3_600_000)).rows
            #expect(later.isEmpty)

            // Busiest workspaces, Where it went by model and the 30 local
            // days come from the same call, as the Usage window asks for it.
            let full = try await api.call(SulkyMethods.projectUsage, UsageWindow.params(project: "web", range: .today, now: now))
            #expect(Set(full.byWorkspace.map(\.workspace)) == ["web/a", "web/b"] && full.byWorkspace.allSatisfy { $0.turns == 1 }, "\(full.byWorkspace)")
            #expect(full.byModel.reduce(0) { $0 + $1.turns } == 2, "\(full.byModel)")
            var u = UsageData.Usage(today: full.rows)
            u.days = full.byDay
            let sums = try #require(UsageData(projects: [("web", u), ("api", u)]).dayTokens(.all))
            let days = TokensPerDay.cells(sums, range: .today, now: now, calendar: .current)
            #expect(full.byDay.count == 30 && days.count == 30, "\(full.byDay)")
            #expect(days.last.map { $0.tokens > 0 && $0.framed } == true && days.first?.tokens == 0 && days.filter(\.framed).count == 1, "\(days)")
            let top = days.map(\.tokens).max() ?? 0
            #expect(TokensPerDay.step(0, max: top) == 0 && TokensPerDay.step(top, max: top) == 4 && TokensPerDay.step(1, max: top) == 1)
        }
    }
}
