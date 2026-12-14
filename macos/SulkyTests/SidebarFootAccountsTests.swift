import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The sidebar's foot across accounts (SidebarFoot): the windows of
/// each block, the dense row of variant B, its words, the head's ages
/// and what VoiceOver gets.
@MainActor struct SidebarFootAccountsTests {
    typealias F = FootUsageFixtures

    func account(_ usage: AccountUsageResult, _ harness: String) throws -> PlanAccount {
        try #require(F.accounts(usage).first { $0.harness == harness })
    }

    @Test func accountsInTheDaemonsOrder() {
        #expect(F.accounts(F.four).map(\.harness) == ["claude", "codex", "antigravity", "claude-team"])
        #expect(PlanFoot.layout(accounts: F.accounts(F.three).count) == .dense)
        #expect(PlanFoot.layout(accounts: F.accounts(F.claudeAndAntigravity).count) == .full)
    }

    @Test func blocksShowOnlyTheWindowsAnAccountHas() throws {
        let claude = try account(F.three, "claude")
        #expect(SidebarFoot.rows(claude).map(\.window.window) == ["five_hour", "seven_day"])
        // Antigravity CLI: its binding group's week alone, no 5-hour row,
        // named “Week” in its block, not “Week · Gemini Models”.
        let agy = try account(F.three, "antigravity")
        let rows = SidebarFoot.rows(agy)
        #expect(rows.count == 1 && rows[0].window.limit == "gemini-models")
        #expect(SidebarFoot.short(rows[0]) == "7d")
        #expect(SidebarFoot.rowName(rows[0], in: agy) == "Week")
        // claude-team: the Opus week binds, so it gets a row of its own.
        let team = try account(F.four, "claude-team")
        let teamRows = SidebarFoot.rows(team)
        #expect(teamRows.map(\.window.window) == ["five_hour", "seven_day", "seven_day_opus"])
        #expect(PlanFoot.otherLimit(teamRows[2].window, of: team.plan) == "Opus")
        #expect(SidebarFoot.rowName(teamRows[2], in: team) == "Week · Opus")
        #expect(SidebarFoot.rowName(teamRows[1], in: team) == "Week")
    }

    @Test func denseRowsNameTheBindingWindow() throws {
        let codex = try account(F.three, "codex")
        let w = try #require(SidebarFoot.denseWindow(codex))
        #expect(w.window.window == "five_hour")
        let reset = try #require(w.reset)
        #expect(SidebarFoot.denseLine(w, in: codex) == "5h · " + w.time(reset), "behind even use: its reset")

        let agy = try account(F.three, "antigravity")
        let week = try #require(SidebarFoot.denseWindow(agy))
        guard case .ahead(_, let runsOut, _)? = week.pace else {
            Issue.record("Antigravity's week runs ahead")
            return
        }
        #expect(runsOut < (week.reset ?? .distantPast))
        let due = try #require(SidebarFoot.due(week))
        #expect(due.hasPrefix("~"), "it runs out before its reset")
        #expect(SidebarFoot.denseLine(week, in: agy) == "7d · " + due)

        let team = try account(F.four, "claude-team")
        let opus = try #require(SidebarFoot.denseWindow(team))
        #expect(SidebarFoot.denseLine(opus, in: team).hasPrefix("7d Opus · ~"))

        // Claude Code names no share: the row says so.
        let claude = try account(F.three, "claude")
        #expect(SidebarFoot.denseWindow(claude) == nil)
        #expect(SidebarFoot.denseQuiet(claude) == "not near the limit")
    }

    @Test func anAccountAtItsLimitStaysAndReadsReached() throws {
        let codex = try account(F.threeAtLimit, "codex")
        let w = try #require(SidebarFoot.denseWindow(codex))
        #expect(w.limitReached)
        #expect(w.used == 1)
        let reset = try #require(w.reset)
        #expect(SidebarFoot.denseLine(w, in: codex) == "5h · " + w.time(reset), "at the limit: its reset")
        let agy = try account(F.antigravityAtLimit, "antigravity")
        let rows = SidebarFoot.rows(agy)
        #expect(rows.count == 1 && rows[0].limitReached)
        #expect(SidebarFoot.due(rows[0]) == rows[0].resetDay, "no pace at the limit: the reset day")
    }

    @Test func expandedWeekSaysWhenItRunsOut() throws {
        let agy = try account(F.three, "antigravity")
        let week = try #require(SidebarFoot.rows(agy).first)
        #expect(SidebarFoot.expandedValue(week).hasPrefix(week.value + " · runs out ~"))
        let codex = try account(F.three, "codex")
        let codexWeek = try #require(SidebarFoot.rows(codex).last)
        #expect(SidebarFoot.expandedValue(codexWeek) == codexWeek.value, "behind even use: share and reset only")
    }

    @Test func voiceOverReadsOneLabelPerAccountInOrder() throws {
        // Dense (three accounts): each row its binding window only.
        let three = F.accounts(F.three)
        let labels = three.map { SidebarFoot.spoken($0, dense: true) }
        #expect(labels.count == 3)
        #expect(labels[0].hasPrefix(three[0].name + "; "))
        #expect(labels[1].hasPrefix(three[1].name + "; "))
        #expect(labels[2].hasPrefix(three[2].name + "; "))
        // Claude Code names no share: the row says so.
        #expect(labels[0].contains("not near the limit"))
        // Codex's binding window is the 5-hour one: no week in its row.
        #expect(!labels[1].contains("Week"))
        // Antigravity CLI: the week alone, as the block names it.
        let agy = try account(F.three, "antigravity")
        let week = try #require(SidebarFoot.rows(agy).first)
        #expect(labels[2].contains("Week, " + week.value))
        #expect(labels[2].hasSuffix("; " + week.reported))
        for l in labels { #expect(!l.contains("Gemini Models"), "the block's own group is unnamed") }
    }

    @Test func aBlockReadsEveryWindowItShows() throws {
        let claude = try account(F.three, "claude")
        let block = SidebarFoot.spoken(claude, dense: false)
        let rows = SidebarFoot.rows(claude)
        #expect(rows.count == 2)
        #expect(block.hasPrefix(claude.name + "; "))
        for w in rows { #expect(block.contains(SidebarFoot.rowName(w, in: claude) + ", " + w.value)) }
        // claude-team: the Opus week binds and is named in its own part.
        let team = try account(F.four, "claude-team")
        #expect(SidebarFoot.spoken(team, dense: false).contains("Week · Opus, "))
        #expect(SidebarFoot.spoken(team, dense: true).contains("Week · Opus, "))
        #expect(SidebarFoot.spoken(team, dense: true) != SidebarFoot.spoken(team, dense: false), "a dense row only its binding window")
    }

    @Test func aReachedLimitReadsReached() throws {
        let codex = try account(F.threeAtLimit, "codex")
        #expect(SidebarFoot.spoken(codex, dense: true).contains("limit reached"))
        let agy = try account(F.antigravityAtLimit, "antigravity")
        #expect(SidebarFoot.spoken(agy, dense: false).contains("limit reached"))
        // One account, one label, however many accounts there are.
        #expect(F.accounts(F.threeAtLimit).map { SidebarFoot.spoken($0, dense: true) }.count == 3)
    }

    @Test func aSilentHarnessReadsItsOwnLine() {
        #expect(SidebarFoot.spokenSilent("opencode") == "No plan limits from OpenCode")
    }

    @Test func theHeadSaysTheAgesAsARange() {
        // Claude Code 3m, Codex 1m, Antigravity CLI 2m.
        #expect(SidebarFoot.ages(F.accounts(F.three)) == "1–3m ago")
        #expect(SidebarFoot.ages(F.accounts(F.opus)) == "8m ago")
        #expect(SidebarFoot.ages([]) == nil)
    }

    @Test func compactWindowTimes() throws {
        // Five hours: when it runs out (Claude Code ahead), else the reset.
        let claude = try account(F.board10, "claude")
        let five = try #require(claude.fiveHour)
        #expect(SidebarFoot.due(five) == five.due)
        #expect(SidebarFoot.due(five)?.hasPrefix("~") == true)
        // A week: the day it runs out while ahead, else the day it resets.
        let week = try #require(claude.week)
        if case .ahead? = week.pace {
            #expect(SidebarFoot.due(week)?.hasPrefix("~") == true)
        } else {
            #expect(SidebarFoot.due(week) == week.resetDay)
        }
        #expect(SidebarFoot.short(week, limit: "Opus") == "7d Opus")
        #expect(SidebarFoot.short(week, limit: nil) == "7d")
    }
}
