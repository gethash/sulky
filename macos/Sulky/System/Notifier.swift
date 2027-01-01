import AppKit
import SulkyKit
import SwiftUI
import UserNotifications

/// The app's notifications (Notification README): the
/// app holds `notify.claim` while it runs, so the daemon skips Notification
/// Center, and posts what the daemon decided to send with buttons – Allow
/// Once and Deny for an approval (the rest under Options), Reply for a
/// session that waits. One per session (a newer replaces the older),
/// grouped per project, none for the session on screen in the key window.
/// Finished work goes to the summary instead (`digest`).
final class Notifier: NSObject {
    /// One for the app: the delegate must be set before launch finishes,
    /// so an answer that relaunches sulky reaches it.
    static let shared = Notifier(center: defaultCenter())

    /// Notification Center, or a file in a UI test of the system's own
    /// (`AppRuntime.testSystem`).
    private static func defaultCenter() -> NotificationCenterLike {
        if AppRuntime.testSystem, let file = ProcessInfo.processInfo.environment["SULKY_TEST_NOTIFY_FILE"], !file.isEmpty {
            return FileNotificationCenter(path: file)
        }
        return SystemNotificationCenter()
    }

    /// Notification Center, or a recorder in tests.
    let center: NotificationCenterLike

    init(center: NotificationCenterLike = SystemNotificationCenter()) {
        self.center = center
    }

    weak var model: AppModel?
    /// macOS lets sulky post.
    private(set) var asked = false
    /// The app holds `notify.claim` once macOS has an answer, yes or no:
    /// a no is a no, so the daemon does not post through osascript
    /// instead. Before the first answer the daemon's own come.
    var claims: Bool { status != .notDetermined }
    /// What macOS answered last, for Settings › Notifications.
    private(set) var status: UNAuthorizationStatus = .notDetermined
    /// Answers that came before the daemon was connected.
    private var pending: [(String, [String: String], String?)] = []
    /// When the person last went away (for “While you were away”).
    private(set) var awayFrom: Date?
    private var lastTick = Date()
    private var digestTimer: Timer?
    /// When the person was last seen, and when the last summary went out.
    private var lastActive = Date()
    private var lastDigest = Date()
    private var away = false

    static let summaryCategory = "SUMMARY"
    static let replyAction = "reply"
    /// A question's option button: `answer:` and the option's index (`api.ActionAnswer`).
    static let answerAction = "answer:"
    /// A question's Answer… (opens the main window on the card) and Skip.
    static let answerOpenAction = "answerOpen"
    /// A confirmation's Continue (board 319); its Decline is `skipAction`.
    static let continueAction = "continue"
    static let skipAction = "skip"
    static let showAction = "show"
    /// Plan alerts: Show Usage, and Resume at Reset while
    /// sessions wait for the limit.
    static let planCategory = "PLAN"
    static let planResumeCategory = "PLAN.resume"
    static let resumeAction = "resumeAtReset"
    static let usageAction = "showUsage"
    /// The plan alerts' states already sent (`PlanAlert.key`), kept across
    /// launches so a limit still reached is not announced again.
    static let planSentKey = "planAlertsSent"

    /// Called in applicationWillFinishLaunching.
    func install() {
        center.setDelegate(self)
    }

    /// Reads what macOS allows; reconnects (claiming, or no longer) when
    /// that changed – also after a change in System Settings, read when
    /// the app becomes active again.
    func refreshPermission() async {
        let was = claims
        status = await center.authorizationStatus()
        asked = status == .authorized || status == .provisional
        if claims != was { model?.connect() }
    }

    /// Notifications are off for sulky in System Settings.
    var deniedByMacOS: Bool { status == .denied }

    /// Answers held while offline go out once the daemon is connected.
    func flush() {
        guard let model, model.isOnline, !pending.isEmpty else { return }
        let held = pending
        pending = []
        for (a, i, r) in held { Task { await handle(action: a, info: i, reply: r) } }
    }

    /// Takes away notifications whose ask is gone (answered elsewhere).
    func withdraw(sessions: [String]) {
        guard !sessions.isEmpty else { return }
        let ids = sessions.map { "session:" + $0 }
        center.removeDelivered(ids: ids)
    }

    func start(model: AppModel) {
        // Safe to call twice: a second start replaces the digest timer and
        // re-adds the workspace observers instead of stacking them.
        digestTimer?.invalidate()
        NSWorkspace.shared.notificationCenter.removeObserver(self)
        self.model = model
        center.setDelegate(self)
        Task { await refreshPermission() }
        registerAllCategories()
        let ws = NSWorkspace.shared.notificationCenter
        ws.addObserver(self, selector: #selector(cameBack), name: NSWorkspace.screensDidWakeNotification, object: nil)
        ws.addObserver(self, selector: #selector(cameBack), name: NSWorkspace.sessionDidBecomeActiveNotification, object: nil)
        digestTimer = Timer.scheduledTimer(withTimeInterval: AppRuntime.testSeconds("SULKY_TEST_DIGEST_TICK") ?? 60, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.tick() }
        }
    }

    // MARK: Posting

    /// Posts a notification the daemon decided to send.
    func post(_ n: SulkyKit.Notification) {
        // Denied in macOS: the claim keeps the daemon quiet, and nothing
        // goes out.
        guard let model, asked else { return }
        // None for the session on screen in the key window: the
        // person sees it already; VoiceOver hears it instead.
        if model.settings.quietForShownSession, !n.test, NSApp.isActive, NSApp.keyWindow?.identifier?.rawValue.hasPrefix("main") == true,
           model.view == .inbox, !n.sessionId.isEmpty, model.session.session?.id == n.sessionId {
            AccessibilityNotification.Announcement(Self.announcement(n, name: model.title(of: n.workspace))).post()
            return
        }
        let request = Self.request(for: n, name: model.title(of: n.workspace), settings: model.settings, category: category(for: n))
        Task { try? await center.add(request) }
    }

    /// The request for a notification the daemon decided to send, as the
    /// app posts it and as the daemon posts it through the app while the
    /// app is closed (`HeadlessPoster`): the same identifier, so either
    /// replaces the other. `name` is the workspace's title; `category` its
    /// buttons, empty for none.
    static func request(for n: SulkyKit.Notification, name: String, settings: AppSettings, category: String) -> UNNotificationRequest {
        let content = UNMutableNotificationContent()
        // Three lines (board 110): which workspace, what happened, what it
        // is about. The workspace by its title, as everywhere in the app;
        // the daemon's own title (“sulky · shop/a”) names its ref and is
        // only for a notification about no workspace (the test).
        content.title = n.workspace.isEmpty ? n.title : name
        content.subtitle = subtitle(n)
        // The daemon's lines in the app's language without the state the
        // subtitle says; its English body for an id this build does not know.
        content.body = n.localizedWhat ?? body(n.body)
        content.userInfo = ["session": n.sessionId, "workspace": n.workspace, "approval": n.approvalId]
        if settings.groupNotificationsByProject { content.threadIdentifier = n.projectId }
        content.categoryIdentifier = category
        // Approvals come through a Focus that allows time-sensitive
        // notifications; without the entitlement (development
        // signature) macOS treats them as active.
        content.interruptionLevel = n.state == SessionState.needsApproval ? .timeSensitive : .active
        // “Sound for approvals only”: on, only approvals make a sound; off,
        // every notification may.
        if !settings.soundForApprovals || n.state == SessionState.needsApproval { content.sound = .default }
        // A newer notification of the same session replaces the older one;
        // a proposal (`review`) only the workspace's last of its kind.
        let id = !n.review.isEmpty ? "ws:\(n.workspace):\(n.review)" : n.sessionId.isEmpty ? "ws:" + n.workspace : "session:" + n.sessionId
        return UNNotificationRequest(identifier: id, content: content, trigger: nil)
    }

    /// The banner's text: the daemon's, without the command-line hint
    /// (`sulky approve …`) that only osascript and ntfy need – the banner
    /// has buttons.
    static func body(_ text: String) -> String {
        text.split(separator: "\n", omittingEmptySubsequences: false)
            .filter { !$0.hasPrefix("sulky approve ") }
            .joined(separator: "\n")
    }

    /// A notification's subtitle: what happened, then the project –
    /// “approval · shop”, “pull request proposed · shop” (board 110). The
    /// state words are the app's everywhere; empty for a notification
    /// about no workspace.
    static func subtitle(_ n: SulkyKit.Notification) -> String {
        guard !n.workspace.isEmpty else { return "" }
        let what: String
        switch n.review {
        case _ where questionKind(n) == .confirm: what = String(localized: "confirm", comment: "Notification subtitle: an MCP server or the harness asks for a yes; the project follows")
        case _ where questionKind(n) == .link: what = String(localized: "open a page", comment: "Notification subtitle: an MCP server asks you to open a page; the project follows")
        case _ where isQuestion(n): what = String(localized: "choose", comment: "Notification subtitle: the agent asks a question with choices; the project follows")
        case "workspace_proposed": what = String(localized: "workspace proposed", comment: "Notification subtitle: an agent proposed a workspace; the project follows")
        case "pr_proposed": what = String(localized: "pull request proposed", comment: "Notification subtitle: an agent proposed a pull request; the project follows")
        default: what = n.state.isEmpty ? "" : String(localized: StateStyle(n.state).word)
        }
        return [what, n.projectId].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// Whether a notification is about a question: the agent's with
    /// choices, a confirmation or a page to open (board 319).
    static func isQuestion(_ n: SulkyKit.Notification) -> Bool { questionKind(n) != nil }

    /// What kind of question a notification is about, by its first line.
    static func questionKind(_ n: SulkyKit.Notification) -> QuestionAsker.Kind? {
        guard n.state == SessionState.needsApproval else { return nil }
        switch n.lines.first?.id {
        case "question_asked": return .choose
        case "question_confirm": return .confirm
        case "question_link": return .link
        default: return nil
        }
    }

    /// What VoiceOver says instead of a banner for the workspace on
    /// screen; `name` is its title.
    static func announcement(_ n: SulkyKit.Notification, name: String) -> String {
        let ws = name
        // A proposal: what was proposed, in the workspace that proposed it.
        if !n.review.isEmpty { return ws + ": " + (n.localizedBody ?? n.body) }
        switch n.state {
        case SessionState.needsApproval: return String(localized: "\(ws) needs your approval", comment: "VoiceOver instead of a notification")
        case SessionState.rateLimited: return String(localized: "\(ws) hit a rate limit", comment: "VoiceOver instead of a notification")
        case SessionState.stalled: return String(localized: "\(ws) has stalled", comment: "VoiceOver instead of a notification")
        case SessionState.error: return String(localized: "\(ws) stopped with an error", comment: "VoiceOver instead of a notification")
        case SessionState.setupFailed: return String(localized: "the setup of \(ws) failed", comment: "VoiceOver instead of a notification")
        default: return String(localized: "\(ws) is waiting for you", comment: "VoiceOver instead of a notification")
        }
    }

    /// The category of a notification: its actions in the order a banner
    /// shows two of them – Allow Once, Deny, then the rest under Options.
    /// A waiting session with Reply gets its own, so the field names it.
    private func category(for n: SulkyKit.Notification) -> String {
        if n.test { return "INFO" }
        if n.state == SessionState.awaitingInput, n.actions.contains(Self.replyAction), !n.workspace.isEmpty {
            let id = Self.replyCategory(n.workspace)
            registerReply(n.workspace, name: model?.title(of: n.workspace))
            return id
        }
        // A question (board 318): one single choice of up to three
        // options has them as the buttons, by their labels (`answer:<i>`),
        // then Skip; any other has Answer… and Skip.
        // A confirmation has Continue and Decline; a page to open none ever
        // (a click opens the card, where the host and the URL are read).
        if Self.questionKind(n) == .link {
            let id = "QUESTION.link"
            if registered[id] == nil {
                registered[id] = UNNotificationCategory(identifier: id, actions: [], intentIdentifiers: [])
                center.setCategories(Set(registered.values))
            }
            return id
        }
        if Self.questionKind(n) == .confirm {
            let id = "QUESTION.confirm"
            if registered[id] == nil {
                registered[id] = UNNotificationCategory(identifier: id, actions: [
                    UNNotificationAction(identifier: Self.continueAction, title: String(localized: "Continue", comment: "Question card: go on with what the MCP server or the harness asked")),
                    UNNotificationAction(identifier: Self.skipAction, title: String(localized: "Decline", comment: "Question card: turn down a confirmation or a page to open")),
                ], intentIdentifiers: [])
                center.setCategories(Set(registered.values))
            }
            return id
        }
        if Self.isQuestion(n) {
            let answers = n.actions.filter { $0.hasPrefix(Self.answerAction) }
            let id = (["QUESTION"] + answers.map { "\($0)=\(n.actionTitles[$0] ?? "")" }).joined(separator: "|")
            if registered[id] == nil {
                var list = answers.map { UNNotificationAction(identifier: $0, title: n.actionTitles[$0] ?? $0) }
                if answers.isEmpty {
                    list.append(UNNotificationAction(identifier: Self.answerOpenAction, title: String(localized: "Answer…", comment: "Row menu, Peek, Board card: open the workspace on the agent's question"),
                                                     options: [.foreground]))
                }
                list.append(UNNotificationAction(identifier: Self.skipAction, title: String(localized: "Skip", comment: "Card reply, question card: skip the agent's question")))
                registered[id] = UNNotificationCategory(identifier: id, actions: list, intentIdentifiers: [])
                center.setCategories(Set(registered.values))
            }
            return id
        }
        // Approve Plan: the agent's names for its options, in a
        // category of their own (the action ids stay the kinds).
        if n.state == SessionState.needsApproval, !n.actionTitles.isEmpty {
            let id = (["APPROVAL.named"] + Self.decisionOrder.filter(n.actions.contains).map { "\($0)=\(n.actionTitles[$0] ?? "")" }).joined(separator: "|")
            if registered[id] == nil { register("APPROVAL", actions: n.actions, titles: n.actionTitles, id: id) }
            return id
        }
        let base: String
        switch n.state {
        case SessionState.needsApproval: base = "APPROVAL"
        case SessionState.awaitingInput: base = "WAITING"
        case SessionState.rateLimited: base = "LIMIT"
        default: base = "INFO"
        }
        let id = Self.categoryID(base, actions: n.actions)
        // Every category is registered at start; one the daemon invents
        // later is registered now (its first banner may miss the buttons:
        // setNotificationCategories is asynchronous).
        if registered[id] == nil { register(base, actions: n.actions) }
        return id
    }

    /// The category id: the base and the actions it carries, in the
    /// banner's order.
    private static func categoryID(_ base: String, actions: [String]) -> String {
        ([base] + decisionOrder.filter(actions.contains) + (actions.contains(replyAction) ? [replyAction] : [])).joined(separator: ".")
    }
    private static let decisionOrder = [Decision.allowOnce, Decision.rejectOnce, Decision.allowAlways, Decision.rejectAlways]

    /// Registers every category up front, so the first notification of a
    /// kind has its buttons: an approval with any set of the four
    /// decisions, a waiting session with Reply, a rate limit, a note and
    /// the summary.
    private func registerAllCategories() {
        for mask in 0..<(1 << Self.decisionOrder.count) {
            let actions = Self.decisionOrder.enumerated().filter { mask & (1 << $0.offset) != 0 }.map(\.element)
            register("APPROVAL", actions: actions, apply: false)
        }
        register("WAITING", actions: [Self.replyAction], apply: false)
        register("WAITING", actions: [], apply: false)
        register("LIMIT", actions: [], apply: false)
        register("INFO", actions: [], apply: false)
        register(Self.summaryCategory, actions: [Self.showAction], apply: false)
        let usage = UNNotificationAction(identifier: Self.usageAction, title: String(localized: "Show Usage", comment: "Notification action: a plan alert"))
        let resume = UNNotificationAction(identifier: Self.resumeAction, title: String(localized: "Resume at Reset", comment: "Notification action: the sessions waiting for the limit go on when it resets"))
        registered[Self.planCategory] = UNNotificationCategory(identifier: Self.planCategory, actions: [usage], intentIdentifiers: [])
        registered[Self.planResumeCategory] = UNNotificationCategory(identifier: Self.planResumeCategory, actions: [resume, usage], intentIdentifiers: [])
        center.setCategories(Set(registered.values))
    }

    private func register(_ base: String, actions: [String], titles: [String: String] = [:], id given: String? = nil, apply: Bool = true) {
        let id = given ?? (base == Self.summaryCategory ? base : Self.categoryID(base, actions: actions))
        guard registered[id] == nil else { return }
        var list: [UNNotificationAction] = []
        for kind in Self.decisionOrder where actions.contains(kind) {
            let title = titles[kind].flatMap { $0.isEmpty ? nil : $0 } ?? Self.title(kind)
            list.append(UNNotificationAction(identifier: kind, title: title, options: kind.hasPrefix("reject") ? [.destructive] : []))
        }
        if actions.contains(Self.replyAction) {
            list.append(UNTextInputNotificationAction(identifier: Self.replyAction, title: String(localized: "Reply", comment: "Notification action"),
                                                      options: [], textInputButtonTitle: String(localized: "Send", comment: "Notification action"),
                                                      textInputPlaceholder: String(localized: "Reply…", comment: "Notification reply field")))
        }
        if actions.contains(Self.showAction) {
            list.append(UNNotificationAction(identifier: Self.showAction, title: String(localized: "Show", comment: "Summary notification action")))
        }
        registered[id] = UNNotificationCategory(identifier: id, actions: list, intentIdentifiers: [])
        if apply { center.setCategories(Set(registered.values)) }
    }
    private var registered: [String: UNNotificationCategory] = [:]

    static func replyCategory(_ ref: String) -> String { "WAITING.reply@" + ref }

    /// Reply for one workspace: the field says where the answer goes
    /// (“Reply to shop/search-ui…”).
    /// Registers the reply category of `ref` with its title in the field;
    /// again when the title changed since (a rename, the agent's title).
    /// Reports whether it registered.
    @discardableResult
    private func registerReply(_ ref: String, name: String? = nil, apply: Bool = true) -> Bool {
        let id = Self.replyCategory(ref)
        let shown = name ?? shortName(ref)
        guard registered[id] == nil || replyNames[id] != shown else { return false }
        replyNames[id] = shown
        let reply = UNTextInputNotificationAction(identifier: Self.replyAction, title: String(localized: "Reply", comment: "Notification action"),
                                                  options: [], textInputButtonTitle: String(localized: "Send", comment: "Notification action"),
                                                  textInputPlaceholder: String(localized: "Reply to \(shown)…", comment: "Notification reply field"))
        registered[id] = UNNotificationCategory(identifier: id, actions: [reply], intentIdentifiers: [])
        if apply { center.setCategories(Set(registered.values)) }
        return true
    }
    /// The title each reply category's field names.
    private var replyNames: [String: String] = [:]

    /// The name a workspace's reply field says (tests).
    func replyName(_ ref: String) -> String? { replyNames[Self.replyCategory(ref)] }

    /// Reply categories for every workspace with a session, ahead of their
    /// first question (setNotificationCategories is asynchronous).
    func registerReplyCategories() {
        guard let rows = model?.status?.rows else { return }
        var changed = false
        // The title comes from the row being registered: `title(of:)` scans
        // every row to find one, and asking it per row made this O(rows²)
        // per board refresh. A row whose title did not change is skipped by
        // `registerReply`, so only a rename or a first registration rebuilds.
        for row in rows where row.session != nil {
            let ref = row.project.id + "/" + row.workspace.name
            if registerReply(ref, name: row.workspace.displayTitle, apply: false) { changed = true }
        }
        if changed { center.setCategories(Set(registered.values)) }
    }

    /// The categories the app registered (tests).
    var categories: [String] { registered.keys.sorted() }

    static func title(_ kind: String) -> String {
        switch kind {
        case Decision.allowOnce: String(localized: "Allow Once", comment: "Notification action")
        case Decision.allowAlways: String(localized: "Always Allow", comment: "Notification action")
        case Decision.rejectOnce: String(localized: "Deny", comment: "Notification action")
        case Decision.rejectAlways: String(localized: "Always Deny", comment: "Notification action")
        default: kind
        }
    }

    // MARK: Plan limits

    /// The plan alerts due after a reading of `account.usage` or a minute
    /// passing (a reset needs no event): the limit reached, its reset, the
    /// weekly pace, each once per state. The daemon sends none
    /// of these; they come only while the app runs.
    func plan(_ windows: [PlanWindow], now: Date = AppClock.now) {
        guard let model else { return }
        let store = model.settings.store
        let sent = Set((store.object(forKey: Self.planSentKey) as? [String]) ?? [])
        let due = PlanAlert.due(windows, inbox: model.inbox, sent: sent, now: now, name: { model.title(of: $0) })
        guard !due.keys.isEmpty else { return }
        store.set(PlanAlert.pruned(sent.union(due.keys), now: now).sorted(), forKey: Self.planSentKey)
        guard asked, model.settings.notificationsInApp else { return }
        for a in due.alerts { post(plan: a) }
    }

    private func post(plan a: PlanAlert) {
        guard let model else { return }
        let content = UNMutableNotificationContent()
        content.title = a.title
        content.body = a.body
        content.userInfo = ["plan": a.harness, "sessions": a.waiting.joined(separator: ",")]
        content.threadIdentifier = "plan:" + a.harness
        content.categoryIdentifier = a.kind == .reached && !a.waiting.isEmpty ? Self.planResumeCategory : Self.planCategory
        content.interruptionLevel = a.kind == .pace ? .passive : .active
        if !model.settings.soundForApprovals { content.sound = .default }
        // The reset replaces the banner of the limit reached, a model
        // group's only its own.
        let id = (a.kind == .pace ? "plan-pace:" : "plan:") + a.harness + (a.limit.isEmpty ? "" : "/" + a.limit)
        Task { try? await center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil)) }
    }

    // MARK: Answers

    fileprivate func handle(action: String, info: [String: String], reply: String?) async {
        guard let model, model.isOnline || action == UNNotificationDefaultActionIdentifier || action == Self.showAction || action == Self.usageAction else {
            pending.append((action, info, reply))
            return
        }
        let workspace = info["workspace"] ?? ""
        let session = info["session"] ?? ""
        let approval = info["approval"] ?? ""
        switch action {
        case Decision.allowOnce, Decision.allowAlways, Decision.rejectOnce, Decision.rejectAlways:
            _ = await model.perform(SulkyMethods.approvalDecide, ApprovalDecideParams(id: approval, decision: action),
                                    done: String(localized: "answered \(model.title(of: workspace)) from the notification", comment: "Result line"))
        case let a where a.hasPrefix(Self.answerAction):
            // An option button of a question: that option, as on the card.
            guard let i = Int(a.dropFirst(Self.answerAction.count)),
                  let q = model.inbox.flatMap(\.approvals).first(where: { $0.id == approval && $0.isQuestion }) else {
                model.openWindow?()
                if !workspace.isEmpty { model.openQuestion(ref: workspace) }
                return
            }
            var d = QuestionDraft(q.question ?? Question())
            guard d.pick(i) else { return }
            await model.answer(q, draft: d)
        case Self.continueAction:
            // A confirmation's Continue; a page's link is never opened from a banner.
            guard let q = model.inbox.flatMap(\.approvals).first(where: { $0.id == approval && $0.question?.confirm == true }) else {
                model.openWindow?()
                if !workspace.isEmpty { model.openQuestion(ref: workspace) }
                return
            }
            await model.confirmOrOpen(q)
        case Self.answerOpenAction:
            model.openWindow?()
            if !workspace.isEmpty { model.openQuestion(ref: workspace) }
        case Self.skipAction:
            _ = await model.perform(SulkyMethods.approvalAnswer, ApprovalAnswerParams(id: approval, action: "decline"),
                                    done: String(localized: "skipped the question in \(model.title(of: workspace))", comment: "Result line: a question skipped"))
        case Self.replyAction:
            guard let reply, !reply.isEmpty, !session.isEmpty else { return }
            _ = await model.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: session, text: reply, afterTurn: true),
                                    done: String(localized: "sent to \(model.title(of: workspace))", comment: "Result line"))
        case Self.usageAction:
            model.openUsageWindow?()
        case Self.resumeAction:
            // Each waiting session says “continue” when the limit resets
            // (`after_reset`); one that holds a prompt already keeps it.
            let held = Set(model.inbox.filter { $0.promptQueuedFor > 0 }.map(\.sessionId))
            let sessions = (info["sessions"] ?? "").split(separator: ",").map(String.init).filter { !held.contains($0) }
            var resumed = 0
            for s in sessions {
                if await model.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: s, text: "continue", afterReset: true)) != nil { resumed += 1 }
            }
            if resumed > 0 {
                model.show(ok: true, resumed == 1 ? String(localized: "1 agent goes on when the limit resets", comment: "Result line: Resume at Reset")
                                                  : String(localized: "\(resumed) agents go on when the limit resets", comment: "Result line: Resume at Reset"))
            }
        case Self.showAction, Self.summaryCategory:
            // The summary opens All caught up.
            model.openWindow?()
            model.view = .inbox
            model.selection = nil
        default:
            // A click on the banner opens the session.
            model.openWindow?()
            if !workspace.isEmpty {
                model.view = .inbox
                model.choose(.entry(workspace))
            }
        }
    }

    // MARK: Summary

    /// Back after the screen woke or the session became active again.
    @objc private func cameBack() { checkAway() }

    /// Every minute: on the hour, or when you come back after 15 minutes
    /// away, a summary of what happened without you – never while
    /// something waits (then the inbox is the summary), never empty.
    func tick(now: Date = Date()) {
        // A gap in the ticks is sleep: away since the last tick.
        if now.timeIntervalSince(lastTick) >= 15 * 60, !away {
            away = true
            awayFrom = lastTick
            lastActive = lastTick
        }
        checkAway()
        // On the hour, also when the timer ran late (App Nap).
        let cal = Calendar.current
        let shortened = AppRuntime.testSeconds("SULKY_TEST_DIGEST_EVERY").map { now.timeIntervalSince(lastDigest) >= $0 } ?? false
        if cal.component(.hour, from: now) != cal.component(.hour, from: lastTick) || now.timeIntervalSince(lastDigest) > 2 * 3600 || shortened {
            Task { await sendDigest(since: lastDigest, back: false) }
        }
        lastTick = now
    }

    private func checkAway() {
        let idle = CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: CGEventType(rawValue: ~0)!)
        if idle >= (AppRuntime.testSeconds("SULKY_TEST_AWAY_AFTER") ?? 15 * 60) {
            if !away {
                away = true
                awayFrom = Date().addingTimeInterval(-idle)
                lastActive = Date().addingTimeInterval(-idle)
            }
            return
        }
        if away {
            away = false
            let since = lastActive
            Task { await sendDigest(since: since, back: true) }
        }
        lastActive = Date()
    }

    /// A daemon on another machine is back after more than a minute out of
    /// reach: while the app was offline it held no claim, so what began to
    /// wait meanwhile never reached this Mac. One notification says how
    /// much; the inbox has the rest. As the away summary: only with the
    /// app's own notifications on and macOS allowing them.
    func reconnected(host: String, waiting: Int) {
        guard let model, asked, model.settings.notificationsInApp, waiting > 0 else { return }
        let content = UNMutableNotificationContent()
        content.title = String(localized: "sulky · back on \(host)", comment: "Notification title after a daemon on another machine is reachable again")
        content.body = String(localized: "\(waiting) waiting on \(host)", comment: "Notification after reconnecting: what began to wait while offline")
        content.categoryIdentifier = Self.summaryCategory
        content.threadIdentifier = "summary"
        content.interruptionLevel = .active
        Task { try? await center.add(UNNotificationRequest(identifier: "reconnected", content: content, trigger: nil)) }
    }

    func sendDigest(since: Date, back: Bool) async {
        guard let model, model.settings.sendSummary, model.isOnline, model.settings.notificationsInApp else { return }
        guard let d = try? await model.client.call(SulkyMethods.digest, DigestParams(since: Int(since.timeIntervalSince1970 * 1000))) else { return }
        lastDigest = Date()
        // The app's Needs you counts finished turns too; the daemon's
        // `waiting` does not. Nothing is summed up while either waits.
        guard d.waiting == 0, model.needsYou.isEmpty, let sentence = Self.sentence(d, since: since, back: back, name: { model.title(of: $0) }) else { return }
        let content = UNMutableNotificationContent()
        content.title = String(localized: "sulky · summary", comment: "Summary notification title")
        content.body = sentence
        content.categoryIdentifier = Self.summaryCategory
        content.threadIdentifier = "summary"
        content.interruptionLevel = .passive
        try? await center.add(UNNotificationRequest(identifier: "summary", content: content, trigger: nil))
    }

    /// “Since 13:05: 6 turns finished, 4 approvals answered by policy, PR
    /// #41 merged.” or “While you were away: … Nothing waits for you.”;
    /// nil when nothing happened.
    static func sentence(_ d: DigestResult, since: Date, back: Bool, name: (String) -> String = { shortName($0) }) -> String? {
        let parts = Self.parts(d, name: name)
        guard !parts.isEmpty else { return nil }
        let list = parts.formatted(.list(type: .and, width: .narrow))
        if back {
            return String(localized: "While you were away: \(list). Nothing waits for you.", comment: "Summary notification after coming back")
        }
        return String(localized: "Since \(clockTime(unixSeconds: Int(since.timeIntervalSince1970))): \(list).", comment: "Summary notification on the hour")
    }

    /// The pieces of a summary, also for All caught up; a pull request
    /// names its workspace by `name` (the title in the app).
    static func parts(_ d: DigestResult, name: (String) -> String = { shortName($0) }) -> [String] {
        var parts: [String] = []
        if d.turns > 0 { parts.append(String(localized: "\(d.turns) turns finished", comment: "Summary")) }
        if d.policyAnswers > 0 { parts.append(String(localized: "\(d.policyAnswers) approvals answered by policy", comment: "Summary")) }
        for pr in d.merged {
            let label = ForgeKind.label(url: pr.url, pr.number)
            parts.append(pr.workspace.isEmpty ? String(localized: "\(label) merged", comment: "Summary: a pull request, e.g. “PR #41 merged”, “MR !12 merged”")
                : String(localized: "\(label) merged (\(name(pr.workspace)))", comment: "Summary: a pull request and its workspace's title, e.g. “PR #41 merged (Round tax)”"))
        }
        for pr in d.opened where !d.merged.contains(where: { $0.number == pr.number && $0.repo == pr.repo }) {
            let label = ForgeKind.label(url: pr.url, pr.number)
            parts.append(pr.workspace.isEmpty ? String(localized: "\(label) opened", comment: "Summary: a pull request, e.g. “PR #57 opened”, “MR !12 opened”")
                : String(localized: "\(label) opened (\(name(pr.workspace)))", comment: "Summary: a pull request and its workspace's title, e.g. “PR #57 opened (Search)”"))
        }
        return parts
    }
}

/// What the notifier needs from Notification Center, so tests can record
/// what would be posted instead of posting it.
protocol NotificationCenterLike: AnyObject {
    func setDelegate(_ delegate: UNUserNotificationCenterDelegate?)
    func authorizationStatus() async -> UNAuthorizationStatus
    func add(_ request: UNNotificationRequest) async throws
    func removeDelivered(ids: [String])
    func setCategories(_ categories: Set<UNNotificationCategory>)
}

/// The system's Notification Center.
final class SystemNotificationCenter: NotificationCenterLike {
    private var center: UNUserNotificationCenter { UNUserNotificationCenter.current() }
    func setDelegate(_ delegate: UNUserNotificationCenterDelegate?) { center.delegate = delegate }
    func authorizationStatus() async -> UNAuthorizationStatus { await center.notificationSettings().authorizationStatus }
    func add(_ request: UNNotificationRequest) async throws { try await center.add(request) }
    func removeDelivered(ids: [String]) { center.removeDeliveredNotifications(withIdentifiers: ids) }
    func setCategories(_ categories: Set<UNNotificationCategory>) { center.setNotificationCategories(categories) }
}

extension Notifier: UNUserNotificationCenterDelegate {
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let action = response.actionIdentifier
        let info = response.notification.request.content.userInfo
        let reply = (response as? UNTextInputNotificationResponse)?.userText
        let pairs = info.compactMap { k, v -> (String, String)? in
            guard let k = k as? String, let v = v as? String else { return nil }
            return (k, v)
        }
        let plain = Dictionary(uniqueKeysWithValues: pairs)
        await handle(action: action, info: plain, reply: reply)
    }
}

/// A UI test's Notification Center: every request is appended to a file as a
/// JSON line (`id`, `title`, `subtitle`, `body`, `category`) and macOS "allows" it, so
/// a test sees what the app would post without the system's permission
/// prompt or a banner.
final class FileNotificationCenter: NotificationCenterLike {
    private let path: String

    init(path: String) { self.path = path }

    func setDelegate(_ delegate: UNUserNotificationCenterDelegate?) {}
    func authorizationStatus() async -> UNAuthorizationStatus { .authorized }
    func removeDelivered(ids: [String]) {}
    func setCategories(_ categories: Set<UNNotificationCategory>) {}

    func add(_ request: UNNotificationRequest) async throws {
        let line: [String: String] = ["id": request.identifier, "title": request.content.title, "subtitle": request.content.subtitle,
                                      "body": request.content.body, "category": request.content.categoryIdentifier]
        guard var data = try? JSONSerialization.data(withJSONObject: line, options: [.sortedKeys]) else { return }
        data.append(0x0A)
        if !FileManager.default.fileExists(atPath: path) { FileManager.default.createFile(atPath: path, contents: nil) }
        guard let handle = FileHandle(forWritingAtPath: path) else { return }
        defer { try? handle.close() }
        _ = try? handle.seekToEnd()
        try? handle.write(contentsOf: data)
    }
}
