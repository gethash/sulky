import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Approve plan in the inbox row (issue #8, board 408): the row says what
/// approving does, never the request's detail, which is the daemon's
/// English plan summary (or, from an older daemon, the request's JSON).
@MainActor struct PlanApprovalTests {
    private func plan(_ detail: String, subagent: String = "") -> Approval {
        Approval(id: "s1:50", sessionId: "s1", requestSeq: 50, toolKind: "switch_mode", title: "Approve Plan", detail: detail, subagent: subagent)
    }

    @Test func theRowSaysExitPlanMode() {
        #expect(Ask.approvalDetail(plan("Round tax once per order · 21 lines")).plain == "exit plan mode")
        #expect(Ask.approvalDetail(plan(##"{"plan":"# Round tax once per order\n\n## Context"}"##)).plain == "exit plan mode", "no JSON from an older daemon")
        #expect(Ask.approvalDetail(plan("Round tax once per order · 21 lines", subagent: "Find callers")).plain == "subagent: exit plan mode")
        #expect(String(localized: ApprovalCard.what(plan(""))) == "Approve plan")
    }
}
