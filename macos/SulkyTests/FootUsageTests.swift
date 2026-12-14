import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The sidebar's foot (SidebarFoot): today's numbers derived
/// from `project.usage` over every project and `digest`, their words, and
/// View › Show Usage Details (⌃⌘U).
@MainActor struct FootUsageTests {
    @Test func derivesTodayFromUsageAndDigest() {
        let f = FootUsage(Fixtures.footUsage, digest: Fixtures.footDigest)
        #expect(f.turns == 37)
        #expect(f.agents == 4)
        #expect(f.agentSeconds == 11_520)
        #expect(f.tokens == 1_240_000)
        #expect(abs((f.cached ?? 0) - 0.92) < 1e-9)
        #expect(f.apiCost == money(4.18, "USD"), "only the API-key rows, with their currency")
        #expect(f.days == [5, 9, 7, 14, 3, 2, 11, 16, 12, 18, 9, 6, 15, 20])
        #expect(f.merged == 2)
        #expect(f.tokenCount == "1.24M")
        #expect(f.turnsText == "37 turns")
        #expect(f.cachedText == "tokens · \(PlanPace.percent(0.92)) cached")
        #expect(f.spoken.hasPrefix("Today, 37 turns, ") && f.spoken.hasSuffix(", 1.24M tokens"))
    }

    @Test func keepsTheLastFourteenDaysAndWhatIsMissing() {
        // 28 days of turns: the strip keeps the last 14, today last.
        let days = (1...28).map { UsageDay(day: "d\($0)", turns: $0) }
        let subscription = UsageRow(harness: "claude", authMode: "subscription", sessions: 2, costed: 2, cost: 9, turns: 5)
        let f = FootUsage(ProjectUsageResult(rows: [subscription], byDay: days), digest: nil)
        #expect(f.days == Array(15...28))
        #expect(f.apiCost == nil, "a subscription's cost is no API-key spend")
        #expect(f.merged == nil, "no digest: no pull requests counted")
        #expect(f.cached == nil && f.cachedText == nil, "no tokens: no share")
        #expect(f.agents == 0 && f.agentSeconds == 0 && f.turns == 5)
    }

    @Test func compactNumbers() {
        #expect(FootUsage.tokens(940) == "940")
        #expect(FootUsage.tokens(812_400) == "812k")
        #expect(FootUsage.tokens(1_240_000) == "1.24M")
        #expect(FootUsage.tokens(12_400_000) == "12.4M")
        #expect(FootUsage.tokens(124_000_000) == "124M")
        let time = FootUsage.duration(11_520)
        #expect(time.hasPrefix("3") && time.contains("12"), "\(time): hours and minutes")
        #expect(FootUsage.duration(11_520) != compactDuration(11_520), "two units, not one")
    }

    /// ⌃⌘U shows and hides the details, by its state; below 700 pt of
    /// window height it is off and the foot stays compact.
    @Test func detailsCommandFollowsState() {
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        let c = AppCommand.command(.footDetails)
        #expect(c.ready && c.menu == .view && c.shortcut == Shortcut("u", [.control, .command]))
        #expect(c.shortcut?.display == "⌃⌘U")
        #expect(String(localized: c.title(for: model)) == "Show Usage Details")
        #expect(c.isEnabled(model))
        c.run(model)
        #expect(model.footExpanded && model.footOpen)
        #expect(String(localized: c.title(for: model)) == "Hide Usage Details")
        model.footFits = false
        #expect(!model.footOpen && !c.isEnabled(model))
        #expect(String(localized: c.title(for: model)) == "Show Usage Details", "a low window keeps it closed")
        model.footFits = true
        c.run(model)
        #expect(!model.footExpanded)
    }

    /// The gallery's staged numbers win over loaded ones, and an offline
    /// model loads nothing.
    @Test func stagedFootWins() async {
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        #expect(model.footUsage == nil)
        await model.refreshFoot()
        #expect(model.foot == nil, "offline: nothing loaded")
        model.stagedFoot = Fixtures.foot
        #expect(model.footUsage == Fixtures.foot)
    }
}
