import AppKit
import SulkyKit
import SwiftUI

/// Answering approvals: the result line, Approve Plan's options, the
/// quick paths.
extension AppModel {
    func decide(_ approval: Approval, decision: String, optionID: String = "", confirm: Bool = false, origin: String? = nil) async {
        let params = ApprovalDecideParams(id: approval.id, decision: decision, optionId: optionID, confirm: confirm)
        // Answering the selected entry's last approval: the next row is
        // selected once this one leaves.
        let ref = (status?.rows ?? []).first { $0.session?.id == approval.sessionId }?.ref
        do {
            _ = try await client.call(SulkyMethods.approvalDecide, params)
            let call = approval.mcpCall
            let what = call?.words ?? stripGlyph(approval.title.isEmpty ? approval.detail : approval.title)
            result = ResultMessage(ok: true, text: String(localized: "\(decisionWord(decision)): \(what)"), ref: ref ?? "",
                                   code: approval.toolKind == "execute" && call == nil ? what : "")
            scheduleResultClear()
            if let ref, entry(for: ref)?.approvals.filter(\.isOpen).count ?? 0 <= 1 { markAnswered(ref) }
            await session.refreshApprovals()
            if decision == Decision.allowOnce || decision == Decision.allowAlways { offerRule(after: approval) }
        } catch SulkyError.rpc(let e) where e.needsConfirm {
            // Approve Plan into a mode that never asks (OptionsSwitcher README).
            let option = approval.choices.first { $0.optionId == optionID }?.name ?? ""
            var pending = PendingConfirm.approvalsOff(workspace: shortName(ref ?? ""), mode: option, project: ref.map { projectID(ofRef: $0) } ?? "",
                                                      fallback: e.message) { [weak self] in
                await self?.decide(approval, decision: decision, optionID: optionID, confirm: true)
            }
            // Asked from the Plan window: the alert shows there.
            pending.origin = origin
            pendingConfirm = pending
        } catch {
            report(error)
        }
    }

    func decisionWord(_ decision: String) -> String {
        switch decision {
        case Decision.allowOnce: String(localized: "allowed once")
        case Decision.allowAlways: String(localized: "always allowed")
        case Decision.rejectOnce, Decision.rejectAlways: String(localized: "denied")
        default: decision
        }
    }

    /// The approval the Session menu's shortcuts answer: the shown session's
    /// first open one, unless it is Approve Plan, which only its bar answers.
    var answerableApproval: Approval? {
        // The Plan window has the keys: nothing answers the card behind it.
        if keyPlan != nil { return nil }
        // A planner's group row has no approval of its own: the keys act on
        // a child only.
        if plannerRowID != nil, sidebarFocused { return nil }
        // A question has its own keys (questionApproval).
        return session.openApprovals.first.flatMap { $0.toolKind == "switch_mode" || $0.isQuestion ? nil : $0 }
    }

    /// The shown session's Approve Plan, whose options the keys 1–4 pick
    /// (⌘1–⌘4 are the main window's views).
    var planApproval: Approval? {
        session.openApprovals.first.flatMap { $0.toolKind == "switch_mode" ? $0 : nil }
    }

    /// Picks the plan's option at `index` in the card's order: the allows
    /// (the default first), then the rejects.
    func pickPlanOption(_ index: Int) {
        guard let a = planApproval else { return }
        let options = ApprovalCard.planOrder(a.choices)
        guard options.indices.contains(index) else { return }
        Task { await decide(a, decision: options[index].kind, optionID: options[index].optionId) }
    }

    /// Whether a quick path (a key in the inbox, a context menu, the menu
    /// bar) may answer with just a kind. Approve Plan offers several options
    /// of one kind, named by the agent: the person picks one in its bar. A
    /// kind the agent does not offer would only be refused.
    func canQuickDecide(_ a: Approval, _ decision: String) -> Bool {
        a.toolKind != "switch_mode" && !a.isQuestion && (a.choices.isEmpty || a.choices.contains { $0.kind == decision })
    }

    /// Answers the shown session's first open approval (menu, single keys).
    func answerShown(_ decision: String) {
        guard let a = answerableApproval, canQuickDecide(a, decision) else { return }
        Task { await decide(a, decision: decision) }
    }

    /// Answers the first open approval of a workspace (inbox row); one a
    /// quick answer cannot settle opens the session instead.
    func decideFirst(in entry: InboxEntry, decision: String) async {
        guard let a = entry.approvals.first(where: \.isOpen) else { return }
        guard canQuickDecide(a, decision) else {
            view = .inbox
            choose(.entry(entry.workspace))
            if !a.isQuestion {
                show(ok: false, String(localized: "Choose in the workspace: the agent offers its own options here"))
            }
            return
        }
        await decide(a, decision: decision)
    }
}
