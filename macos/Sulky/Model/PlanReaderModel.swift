import AppKit
import SulkyKit
import SwiftUI

/// The Plan window's state of one workspace (PlanReaderWindow): the plan it
/// shows – a snapshot, so a newer plan never swaps under the reader –, the
/// foot's state per harness, and the actions of the foot. It reads the
/// board's session (`Session.last_plan`) and the inbox's open approval; it
/// has no state the daemon cannot rebuild but the words of a reason sent
/// from here.
@Observable @MainActor
final class PlanReaderModel {
    let ref: String
    weak var app: AppModel?
    /// The plan on screen; nil while the workspace has none to read.
    private(set) var shown: LastPlan? {
        didSet {
            blocks = shown.map { messageBlocks($0.markdown) } ?? []
            outline = shown.map { PlanReader.outline($0.markdown) } ?? PlanReader.Outline(title: "", rest: [])
            headings = shown.map { PlanOutline.headings($0.markdown) } ?? []
        }
    }
    private(set) var blocks: [MessageBlock] = []
    /// The plan's headings of level 1–3: the window's outline.
    private(set) var headings: [PlanOutline.Heading] = []
    /// The outline's panel the gallery shows without a pointer, and the
    /// heading it marks.
    var stagedOutline: OutlineStage?
    private(set) var outline = PlanReader.Outline(title: "", rest: [])
    /// Send Back with Reason…: the foot is a field.
    var sendBackOpen = false
    var reason = ""
    private(set) var sending = false
    /// The words sent back from this window for the plan written at
    /// `sentFor`: the decided line quotes them.
    private(set) var sentReason: String?
    private var sentFor = 0

    init(ref: String, app: AppModel?) {
        self.ref = ref
        self.app = app
        shown = Self.current(ref: ref, app: app)
        blocks = shown.map { messageBlocks($0.markdown) } ?? []
        outline = shown.map { PlanReader.outline($0.markdown) } ?? PlanReader.Outline(title: "", rest: [])
        headings = shown.map { PlanOutline.headings($0.markdown) } ?? []
    }

    private static func current(ref: String, app: AppModel?) -> LastPlan? {
        app?.row(for: ref)?.session.flatMap(PlanReader.plan(of:))
    }

    // MARK: What the board says now

    var row: BoardRow? { app?.row(for: ref) }
    var session: Session? { row?.session }
    /// The session's newest plan; `shown` is older once another one replaced it.
    var current: LastPlan? { Self.current(ref: ref, app: app) }
    var isStale: Bool { shown.map { PlanReader.isStale(shown: $0, current: current) } ?? false }
    /// The plan's open approval request (Claude, Codex); nil for Antigravity.
    var approval: Approval? {
        app?.entry(for: ref)?.approvals.first { $0.isOpen && $0.toolKind == "switch_mode" }
    }
    var harness: String { session?.harness ?? "" }
    /// The plan after the one on screen, for the stale bar.
    var title: String { outline.title }

    /// The shown plan with what the board learned since (its decision, its
    /// file): the text stays the one on screen.
    private var live: LastPlan? { shown.map { PlanReader.refreshed(shown: $0, current: current) } }

    var foot: PlanReader.Foot {
        guard let plan = live else { return .none }
        return PlanReader.foot(harness: harness, plan: plan, current: !isStale, approvalOpen: approval != nil)
    }

    /// The plan's file, when the harness wrote one this machine can open:
    /// none while the daemon runs on another machine (its paths are remote).
    var file: String? {
        guard let p = live?.path, !p.isEmpty, app?.filesAreLocal == true,
              FileManager.default.fileExists(atPath: p) else { return nil }
        return p
    }

    /// The turn's number among the session's turns, when its list is the
    /// one in the main window.
    var turn: Int? {
        guard let app, let shown, let s = session, app.session.session?.id == s.id else { return nil }
        return PlanReader.turnNumber(planTurn: shown.turn, finished: app.session.history.map(\.startSeq))
    }

    /// The reason's words next to a “sent back” line.
    var reasonSent: String? { shown.flatMap { $0.at == sentFor ? sentReason : nil } }

    var confirmOrigin: String { "plan:" + ref }

    // MARK: Actions

    /// Show Newer Plan.
    func showNewer() {
        guard let c = current else { return }
        shown = c
        sendBackOpen = false
        reason = ""
    }

    /// The plan's option at `index` in the foot's order (keys 1–4, ↩ is 0).
    func pick(_ index: Int) {
        guard foot == .deciding, let a = approval else { return }
        let rows = PlanReader.rows(a.choices)
        guard rows.indices.contains(index) else { return }
        decide(rows[index].option, a)
    }

    func decide(_ option: ApprovalOption, _ a: Approval? = nil) {
        guard let app, let a = a ?? approval else { return }
        sendBackOpen = false
        Task { await app.decide(a, decision: option.kind, optionID: option.optionId, origin: confirmOrigin) }
    }

    var canSendBack: Bool {
        guard foot == .deciding, let a = approval else { return false }
        return PlanReader.sendBackOption(a.choices) != nil
    }

    /// Send Back with Reason… (x, ⌥⌘⌫): the foot turns into the field.
    func beginSendBack() {
        guard canSendBack else { return }
        sendBackOpen = true
    }

    func cancelSendBack() {
        sendBackOpen = false
        reason = ""
    }

    var canSend: Bool { !reason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !sending }

    /// Rejects with Keep Planning, then sends the words as the next prompt:
    /// the way Deny with Reason… does.
    func sendBack() async {
        guard let app, canSend, let a = approval, let option = PlanReader.sendBackOption(a.choices), let plan = shown else { return }
        let words = reason.trimmingCharacters(in: .whitespacesAndNewlines)
        sending = true
        defer { sending = false }
        guard await app.perform(SulkyMethods.approvalDecide, ApprovalDecideParams(id: a.id, decision: option.kind, optionId: option.optionId)) != nil else { return }
        let done = String(localized: "plan sent back – your reason goes to \(app.title(of: ref)) when the turn ends", comment: "Result line: the Plan window's Send Back with Reason…")
        guard await app.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: a.sessionId, text: words, afterTurn: true), done: done) != nil else { return }
        sentReason = words
        sentFor = plan.at
        sendBackOpen = false
        reason = ""
        await app.session.refreshApprovals()
    }

    /// Open in <editor> (⌘O) is offered: a plan file this machine can open
    /// and an editor that can open it (AppModel+Editor).
    var canOpenInEditor: Bool { file != nil && app?.editorAction.inlineVisible == true }

    /// Open in <editor> (⌘O): the plan's file.
    func openInEditor() {
        guard canOpenInEditor, let file, let app else { return }
        Task { await app.openFileInEditor(file) }
    }

    /// Copy Plan (⌘C without a selection): the Markdown source.
    func copyPlan() {
        guard let shown else { return }
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(shown.markdown, forType: .string)
    }

    /// Reply… (p, ⌘R; Antigravity): the main window forward, the workspace
    /// selected and its composer focused. This window stays.
    func reply() {
        guard let app else { return }
        app.showWorkspace(ref)
        Task {
            try? await Task.sleep(for: .milliseconds(150))
            NotificationCenter.default.post(name: .focusComposer, object: nil)
        }
    }

    /// The workspace chip: the workspace in the main window.
    func showWorkspace() { app?.showWorkspace(ref) }

    // MARK: Gallery and tests

    /// A reader on a staged plan: the gallery's scenes, the unit tests.
    static func staged(ref: String, app: AppModel, plan: LastPlan?, sentReason: String? = nil) -> PlanReaderModel {
        let m = PlanReaderModel(ref: ref, app: app)
        m.shown = plan
        if let sentReason, let plan { m.sentReason = sentReason; m.sentFor = plan.at }
        return m
    }
}
