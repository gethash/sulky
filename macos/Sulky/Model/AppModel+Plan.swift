import AppKit
import SulkyKit
import SwiftUI

/// Reading a plan: the plan window's opening places (Read Plan on the
/// card, the plan line, Workspace › Read Plan ⌃⌘P, the inbox row, the
/// peek). Nothing here opens by itself: a plan arriving only changes the
/// row, the card and the plan line.
extension AppModel {
    /// The plan a workspace has to read: its last plan, else the markdown
    /// plan of a turn that runs or waits. nil: Claude Code without a plan,
    /// OpenCode, a workspace without a session.
    func plan(for ref: String?) -> LastPlan? {
        row(for: ref)?.session.flatMap(PlanReader.plan(of:))
    }

    /// The agent's checklist of a workspace (board 414): the shown session's
    /// own, which the live feed keeps fresh, else the row's.
    func tasks(of ref: String?) -> TaskProgress {
        let s = session.row?.ref == ref ? session.session : row(for: ref)?.session
        return TaskProgress(s?.plan ?? [])
    }

    /// Read Plan may open the window of `ref`.
    func canReadPlan(_ ref: String?) -> Bool { isOnline && plan(for: ref) != nil }

    /// Opens the Plan window of a workspace, or brings it forward: one per
    /// workspace. Decides nothing.
    func readPlan(ref: String) {
        guard plan(for: ref) != nil else { return }
        planReader(for: ref)
        openPlanWindow?(ref)
    }

    /// The workspace Read Plan (⌃⌘P) acts on: the Plan window's own while
    /// it is key, the one the peek shows, else the selected one.
    var planTarget: String? {
        if let keyPlan { return keyPlan.ref }
        if peek.isOpen, let e = peek.entry(in: self) { return e.workspace }
        return selectedRef
    }

    /// Workspace › Read Plan (⌃⌘P), Space on the card.
    func readPlanOfSelection() {
        guard let ref = planTarget else { return }
        peek.close()
        readPlan(ref: ref)
    }

    /// The workspace in the main window: Inbox, selected, forward.
    func showWorkspace(_ ref: String) {
        view = .inbox
        endCreating()
        if selection != .entry(ref) { selection = .entry(ref) }
        openWindow?()
    }

    /// What an Approve Plan option means for approvals, by its kind as the
    /// daemon judges it (PlanReader.consequence).
    func planConsequence(ref: String, kind: String) -> String? {
        let project = row(for: ref)?.project.id ?? ""
        switch PlanReader.consequence(kind: kind, guarded: projectConfigs[project]?.guarded ?? true) {
        case .staysInPlan: return String(localized: "stays in plan mode", comment: "Approve plan: what an option means")
        case .approvalsStayOn: return String(localized: "approvals stay on", comment: "Approve plan: what an option means")
        case .approvalsOff(confirms: true): return String(localized: "approvals off – asks to confirm", comment: "Approve plan: what an option means")
        case .approvalsOff(confirms: false): return String(localized: "approvals off", comment: "Approve plan: what an option means")
        }
    }
}
