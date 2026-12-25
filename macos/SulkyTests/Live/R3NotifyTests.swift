import Foundation
import SulkyKit
import Testing
import UserNotifications
@testable import Sulky

/// The app's notifications – when it claims
/// them from the daemon, what it posts with which buttons, and the summary
/// – against a daemon that writes its own notifications to a stand-in
/// script instead of Notification Center.
@Suite(.serialized)
struct R3NotifyTests {
    /// macOS notifications on, no rate limit between them: the settle time
    /// is the only wait, 300 ms here (the daemon's least) instead of 1.5 s.
    static var options: DaemonFixture.Options {
        var o = DaemonFixture.Options()
        o.notify = ["macos": "true", "min_interval": "0s"]
        o.env["SULKY_TEST_NOTIFY_SETTLE"] = "300ms"
        return o
    }

    /// Lets the notifier start like the app does and waits until its
    /// permission check reconnected the model.
    static func startNotifier(_ model: AppModel) async throws {
        // No quiet for the session on screen: it holds only while the app
        // is active, which the hosted app is in a VM and not on a desk
        // where another app is in front, so these tests would hang on it.
        model.settings.quietForShownSession = false
        model.notifier.start(model: model)
        try await waitUntil("permission read") { model.notifier.status != .notDetermined }
        try await waitUntil("online") { model.isOnline }
    }

    /// The app claims the notifications once macOS answered, yes or no:
    /// denied, neither the app nor the daemon posts; authorized, the app
    /// posts and the daemon stays quiet.
    @Test func claimsAlsoWhenDenied() async throws {
        let denied = RecordingCenter(status: .denied)
        try await withApp(Self.options, notifier: Notifier(center: denied)) { d, model, api in
            try await Self.startNotifier(model)
            #expect(!model.notifier.asked && model.notifier.deniedByMacOS && model.notifier.claims)
            try await waitUntil("the claim held") { try await api.call(SulkyMethods.configNotify).claimed }
            let sid = try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("the approval in the inbox") { model.needsYou.contains { $0.workspace == "web/a" } }
            #expect(d.osascriptLog.isEmpty, "the daemon leaves Notification Center to the app")
            #expect(denied.last(session: sid) == nil, "and the app posts nothing macOS forbids")
        }

        let allowed = RecordingCenter(status: .authorized)
        try await withApp(Self.options, notifier: Notifier(center: allowed)) { d, model, api in
            try await Self.startNotifier(model)
            #expect(model.notifier.asked && !model.notifier.deniedByMacOS)
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
            try await waitUntil("listed") { model.row("web/a") != nil }
            try await retitle(api, model, "web/a", "Allow the tests")
            let sid = try await startSession(api, workspace: "web/a", prompt: "PERMIT", create: false)
            try await waitUntil("the app got it") { allowed.last(session: sid) != nil }
            #expect(d.osascriptLog.isEmpty)
            let request = try #require(allowed.last(session: sid))
            // The workspace by its title, as everywhere in the app; the
            // state word and the project under it (board 110).
            #expect(request.content.title == "Allow the tests", "\(request.content.title)")
            #expect(request.content.subtitle == "approval · web", "\(request.content.subtitle)")
            // The reply field follows a new title: registered again.
            try await waitUntil("the reply field names the title") { model.notifier.replyName("web/a") == "Allow the tests" }
            try await retitle(api, model, "web/a", "Run the tests")
            try await waitUntil("registered again") { model.notifier.replyName("web/a") == "Run the tests" }
            let field = allowed.categories.first { $0.identifier == Notifier.replyCategory("web/a") }?.actions.first as? UNTextInputNotificationAction
            #expect(field?.textInputPlaceholder == "Reply to Run the tests…")
        }
    }

    /// Every category is registered when the notifier starts, so the first
    /// banner of a kind has its buttons (finding 13).
    @Test func allCategoriesRegisteredAtStart() async throws {
        let center = RecordingCenter(status: .authorized)
        try await withApp(Self.options, notifier: Notifier(center: center)) { d, model, api in
            try await Self.startNotifier(model)
            let ids = center.categories.map(\.identifier)
            for want in ["APPROVAL.allow_once.reject_once", "APPROVAL.allow_once.reject_once.allow_always.reject_always", "APPROVAL",
                         "WAITING.reply", "WAITING", "LIMIT", "INFO", "SUMMARY"] {
                #expect(ids.contains(want), "\(want) registered")
            }
            let approval = try #require(center.categories.first { $0.identifier == "APPROVAL.allow_once.reject_once" })
            #expect(approval.actions.map(\.title) == ["Allow Once", "Deny"])
            #expect(center.categories.first { $0.identifier == "WAITING.reply" }?.actions.first is UNTextInputNotificationAction)
        }
    }

    /// Approve Plan's banner names its buttons by the agent's options, so
    /// “allow” says which mode it enters.
    @Test func approvePlanButtonsCarryTheAgentsNames() async throws {
        let center = RecordingCenter(status: .authorized)
        try await withApp(Self.options, notifier: Notifier(center: center)) { d, model, api in
            try await Self.startNotifier(model)
            let sid = try await startSession(api, workspace: "web/a", prompt: "PLANEXIT")
            try await waitUntil("the plan's banner") { center.last(session: sid) != nil }
            let request = try #require(center.last(session: sid))
            let category = try #require(center.categories.first { $0.identifier == request.content.categoryIdentifier })
            #expect(category.actions.map(\.title) == ["Yes, manually approve edits", "No, keep planning", "Yes, and use auto mode"], "\(category.actions.map(\.title))")
            #expect(category.actions.map(\.identifier) == [Decision.allowOnce, Decision.rejectOnce, Decision.allowAlways])
        }
    }

    /// An approval's banner has Allow Once and Deny; a newer notification
    /// of the session replaces it (same id), grouped by project; answering
    /// takes it away.
    @Test func approvalNotificationHasButtonsAndNewerReplacesOlder() async throws {
        let center = RecordingCenter(status: .authorized)
        try await withApp(Self.options, notifier: Notifier(center: center)) { d, model, api in
            try await Self.startNotifier(model)
            let sid = try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("the approval's banner") { center.last(session: sid) != nil }
            let first = try #require(center.last(session: sid))
            #expect(center.buttons(of: first) == ["Allow Once", "Deny"])
            #expect(first.content.threadIdentifier == "web")
            #expect(first.content.userInfo["approval"] as? String != "")

            model.select(ref: "web/a")
            // Withdrawal compares consecutive inbox snapshots. The session
            // can receive the approval before the first snapshot includes it.
            try await waitUntil("the approval in the session and inbox") {
                guard let id = model.session.openApprovals.first?.id else { return false }
                return model.entry("web/a")?.approvals.contains { $0.id == id && $0.isOpen } == true
            }
            await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
            // The ask is answered: its banner leaves, though the finished
            // turn keeps the session in the inbox.
            try await waitUntil("the banner withdrawn") { center.removed.contains("session:" + sid) }

            try await waitUntil("the turn ended") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(session: sid, text: "which one?"))
            try await waitUntil("the question's banner") { center.last(session: sid).map { $0.content.categoryIdentifier.hasPrefix("WAITING") } == true }
            let second = try #require(center.last(session: sid))
            #expect(second.identifier == first.identifier)
            #expect(center.buttons(of: second) == ["Reply"])
        }
    }

    /// “Through sulky.app” off: no claim, the daemon posts itself.
    @Test func throughAppOffDaemonPostsItself() async throws {
        let center = RecordingCenter(status: .authorized)
        try await withApp(Self.options, settings: { $0.notificationsInApp = false }, notifier: Notifier(center: center)) { d, model, api in
            try await Self.startNotifier(model)
            let sid = try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("the daemon posted it itself") { d.osascriptLog.contains("web/a") }
            #expect(center.last(session: sid) == nil)
        }
    }

    /// The summary never goes out while something waits – an approval,
    /// then the finished turn – and tells what happened once nothing does.
    @Test func digestNeverWhileSomethingWaits() async throws {
        let center = RecordingCenter(status: .authorized)
        try await withApp(Self.options, notifier: Notifier(center: center)) { d, model, api in
            try await Self.startNotifier(model)
            let since = Date().addingTimeInterval(-3600)
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("the approval waits") { model.entry("web/a") != nil }
            await model.notifier.sendDigest(since: since, back: false)
            #expect(!center.requests.contains { $0.identifier == "summary" }, "no summary while an approval waits")

            model.select(ref: "web/a")
            try await waitUntil("the approval in the session") { !model.session.openApprovals.isEmpty }
            await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
            try await waitUntil("the finished turn waits") { model.entry("web/a")?.review?.kind == ReviewKind.turnEnded }
            await model.notifier.sendDigest(since: since, back: false)
            #expect(!center.requests.contains { $0.identifier == "summary" }, "no summary while a finished turn waits")

            await model.acknowledge(try #require(model.entry("web/a")))
            try await waitUntil("nothing waits") { model.needsYou.isEmpty }
            // Nothing waits: the summary names the turn (an attempt that
            // posted nothing has not moved `since` here).
            await model.notifier.sendDigest(since: since, back: false)
            try await waitUntil("the summary") { center.requests.contains { $0.identifier == "summary" } }
            let summary = try #require(center.requests.last { $0.identifier == "summary" })
            #expect(summary.content.body.contains("finished"))
            #expect(summary.content.categoryIdentifier == "SUMMARY")
        }
    }

    /// The plan windows of the menu bar tile, its menu and the Usage window: the fake agent reports them like Claude, the
    /// event `account.usage` brings each report into the model.
    @Test func planWindowsArriveWithTheirEvent() async throws {
        var o = DaemonFixture.Options()
        o.harnessAuth = "subscription"
        try await withApp(o) { _, model, api in
            try await waitUntil("online") { model.isOnline }
            #expect(model.planWindows.isEmpty)
            _ = try await startSession(api, workspace: "web/a", prompt: "PLANLIMIT:0.8")
            try await waitUntil("the first report") { model.planAccounts.first?.fiveHour?.used == 0.8 }
            try await waitUntil("the turn ended") { model.entry("web/a")?.review?.kind == ReviewKind.turnEnded }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PLANLIMIT:0.9"))
            try await waitUntil("the second report") { model.planAccounts.first?.fiveHour?.used == 0.9 }
            let a = try #require(model.planAccounts.first)
            #expect(a.windows.map(\.window.window) == ["five_hour", "seven_day"])
            #expect(a.fiveHour?.window.readings.map(\.utilization) == [0.8, 0.9])
            #expect(a.fiveHour?.stale == false && a.quiet == false)
            #expect(MenuBarLabel.label(down: false, count: 0, five: a.fiveHour) == "sulky: nothing waits, 5-hour window 90 percent")
        }
    }
}
