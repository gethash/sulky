import SulkyKit
import SwiftUI
@testable import Sulky

/// Board 409: the Plan window in its states, the plan line after the
/// decision, the inbox row's menu and the peek of an Approve Plan row.
extension Fixtures {
    static let boardPlan = """
    # Round tax once per order

    ## Context
    VAT is rounded on the invoice total, not per line. `lineTax()` rounds each item today, so an order of three items can differ from its invoice by a cent ([docs/accounting.md](docs/accounting.md)).

    ## Changes
    1. Move the rounding from `lineTax()` into `orderTotal()` in `src/cart/tax.ts`: line items stay exact, the order rounds once.
    2. Update `src/cart/tax.test.ts` for per-order rounding and add the three-item case from the invoice bug.
    3. Check the other callers of `lineTax()` (`CartTotals.tsx`, `src/invoice/export.ts`) for rounding of their own.
    4. Run `npm test -- cart` and the invoice export snapshot.

    ## The new total
    ```ts
    export function orderTotal(order: Order): number {
      const net = sum(order.items.map(lineNet));
      const tax = round(sum(order.items.map(lineTax)));
      return net + tax;
    }
    ```

    ## Verification
    - `npm test -- cart` passes with the new cases.
    - The invoice export snapshot is unchanged.
    """

    static let codexOptions = #"[{"optionId":"revise_plan","name":"Keep planning","kind":"reject_once"},{"optionId":"implement_plan","name":"Implement plan","kind":"allow_once"}]"#

    /// shop/checkout-v2 with `harness` writing `plan`; `approval` open in
    /// its inbox entry. The selected workspace is another one, so the
    /// window reads the board, not the main window's session.
    @MainActor static func planApp(harness: String = "claude", modelName: String = "Opus 5.5", state: String = SessionState.needsApproval,
                                   plan: LastPlan, approval: Approval? = nil) -> AppModel {
        var status = Fixtures.status
        let i = status.rows.firstIndex { $0.ref == "shop/checkout-v2" }!
        var s = Fixtures.session("s1", state: state, since: Fixtures.ago(state == SessionState.running ? 14 : 120), harness: harness, model: modelName)
        s.lastPlan = plan
        status.rows[i].session = s
        status.rows[i].approvals = approval.map { [$0] } ?? []
        var inbox = Fixtures.needs
        inbox[0] = Fixtures.entry(Fixtures.shop, "checkout-v2", s, approvals: approval.map { [$0] } ?? [])
        let m = AppModel.staged(status: status, inbox: inbox, selected: "shop/search-ui", options: Fixtures.claudeAsk)
        m.harnessOptions["claude"] = Fixtures.claudeAsk
        m.projectConfigs["shop"] = Fixtures.shopConfig
        return m
    }

    static func lastPlan(markdown: String = boardPlan, path: String = "/etc/hosts", ago minutes: Int = 25, decided: PlanDecision? = nil) -> LastPlan {
        LastPlan(markdown: markdown, path: path, at: ago(minutes * 60), turn: 0, decided: decided)
    }
}

extension Scenes {
    /// One Plan window on `m`, as a framed window of the board.
    @MainActor private static func planWindow(_ m: AppModel, shown: LastPlan?, sentReason: String? = nil, sendBack: String? = nil,
                                              height: CGFloat = 560) -> some View {
        let reader = PlanReaderModel.staged(ref: "shop/checkout-v2", app: m, plan: shown, sentReason: sentReason)
        if let sendBack { reader.beginSendBack(); reader.reason = sendBack }
        return PlanReaderContent(reader: reader)
            .environment(m)
            .frame(width: 760, height: height)
            .background(Palette.window)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Palette.line, lineWidth: 0.5))
    }

    static let planReaderScenes: [GalleryScene] = [
        GalleryScene(id: "316-outline-plan", source: .board, title: "The plan window: the same rail over the plan's headings, the panel grows out of it with whole ticks and no facts", width: 820) {
            let open = Fixtures.lastPlan()
            let m = Fixtures.planApp(plan: open, approval: Fixtures.planApproval)
            @MainActor func window(_ stage: OutlineStage) -> some View {
                let reader = PlanReaderModel.staged(ref: "shop/checkout-v2", app: m, plan: open)
                reader.stagedOutline = stage
                return PlanReaderContent(reader: reader).environment(m)
                    .frame(width: 780, height: 460)
                    .background(Palette.window)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                    .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Palette.line, lineWidth: 0.5))
            }
            return AnyView(VStack(alignment: .leading, spacing: 16) {
                VStack(alignment: .leading) { Caption("At rest: a tick per heading, “Changes” in view"); window(OutlineStage(open: .none, current: 2)) }
                VStack(alignment: .leading) { Caption("Hover: the headings, indented by level"); window(OutlineStage(open: .hover(row: "p3"), current: 2)) }
            }.padding(20).environment(m))
        },
        GalleryScene(id: "409-plan-window", source: .board, title: "The plan window: deciding, decided, stale, Codex, Antigravity", width: 1580) {
            let at = Fixtures.ago(25 * 60)
            let open = Fixtures.lastPlan()
            let approved = Fixtures.lastPlan(decided: PlanDecision(kind: "allow_once", name: "Exit Plan, Keep Asking", at: Fixtures.ago(20 * 60)))
            let sentBack = Fixtures.lastPlan(decided: PlanDecision(kind: "reject_once", name: "Keep Planning", at: Fixtures.ago(20 * 60)))
            let codexApproval = Approval(id: "s1:51", sessionId: "s1", requestSeq: 51, requestedAt: Fixtures.ago(60), toolKind: "switch_mode",
                                         title: "Implement this plan?", options: Fixtures.codexOptions)
            let newer = Fixtures.lastPlan(markdown: "# Round tax once per order, per rate\n\n1. Group lines by rate.", ago: 5)
            let deciding = Fixtures.planApp(plan: open, approval: Fixtures.planApproval)
            let staleApp = Fixtures.planApp(state: SessionState.running, plan: newer)
            _ = at
            return AnyView(Grid(alignment: .topLeading, horizontalSpacing: 20, verticalSpacing: 16) {
                GridRow {
                    VStack(alignment: .leading) { Caption("Deciding – the card's options, keys 1–4, the plan scrolls above"); planWindow(deciding, shown: open) }
                    VStack(alignment: .leading) {
                        Caption("Decided – read-only, one line says how")
                        planWindow(Fixtures.planApp(state: SessionState.running, plan: approved), shown: approved)
                    }
                }
                GridRow {
                    VStack(alignment: .leading) {
                        Caption("Sent back with a reason: the words are quoted")
                        planWindow(Fixtures.planApp(state: SessionState.awaitingInput, plan: sentBack), shown: sentBack, sentReason: "Keep the invoice export as it is.")
                    }
                    VStack(alignment: .leading) {
                        Caption("Codex – plan review: Implement plan and Keep planning")
                        planWindow(Fixtures.planApp(harness: "codex", modelName: "gpt-6.1-terra", plan: open, approval: codexApproval), shown: open)
                    }
                }
                GridRow {
                    VStack(alignment: .leading) {
                        Caption("A newer plan: a bar, never a swap under the reader")
                        planWindow(staleApp, shown: Fixtures.lastPlan(ago: 25), height: 420)
                    }
                    VStack(alignment: .leading) {
                        Caption("Send Back with Reason… – the foot turns into the field")
                        planWindow(deciding, shown: open, sendBack: "Keep the invoice export as it is. Only the cart rounds; the old invoices keep per-line rounding.")
                    }
                }
                GridRow {
                    VStack(alignment: .leading) {
                        Caption("Antigravity – a plan file, no approval: Reply…")
                        planWindow(Fixtures.planApp(harness: "antigravity", modelName: "Gemini 3.1 Pro", state: SessionState.awaitingInput, plan: open), shown: open)
                    }
                    Color.clear.frame(width: 760, height: 1)
                }
            }.padding(20).environment(deciding))
        },
        GalleryScene(id: "409-plan-window-full", source: .board, title: "The plan window with its toolbar", width: 960, height: 860, window: true) {
            let open = Fixtures.lastPlan()
            let m = Fixtures.planApp(plan: open, approval: Fixtures.planApproval)
            return AnyView(PlanReaderContent(reader: PlanReaderModel.staged(ref: "shop/checkout-v2", app: m, plan: open)).environment(m))
        },
        GalleryScene(id: "409-plan-line", source: .board, title: "The plan line as the transcript row has it, with Read Plan; the checklist alone above the cards", width: 760) {
            let plan = PlanList(entries: [], markdown: Fixtures.boardPlan, outcome: "approved 14:02", read: {})
            let running = PlanList(entries: Fixtures.plan)
            return AnyView(VStack(alignment: .leading, spacing: 20) {
                VStack(alignment: .leading) { Caption("Decided: the row at the end of its turn"); plan }
                VStack(alignment: .leading) { Caption("A turn runs: only the live checklist is pinned"); running }
            }.padding(24).frame(width: 760, alignment: .leading))
        },
        GalleryScene(id: "409-plan-card", source: .board, title: "Approve plan: Read Plan on the card", width: 900) {
            AnyView(ApprovalCard(approval: Fixtures.planApproval, readPlan: {}).padding(24)
                .environment(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)))
        },
    ]
}
