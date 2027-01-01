import SulkyKit
import SwiftUI
@testable import Sulky

/// The bottom of the session (board 201): the Plan chip, the plan as a row
/// of the transcript, a start warning at its run's start, the compact
/// proposal card and an MCP call in words.
extension Fixtures {
    /// The Round tax session's turn with its plan: the plan's turn starts at
    /// seq 1 and ends at seq 8.
    static let planTurn: [Entry] = [
        Entry(seq: 1, ts: ago(900), kind: "prompt", text: "Plan the per-order rounding, then wait for me."),
        Entry(seq: 2, ts: ago(890), kind: "tool_call", text: "Read src/cart/tax.ts", toolCallId: "p1", toolKind: "read", files: [Location(path: "src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(860), kind: "tool_call", text: "Read src/cart/tax.test.ts", toolCallId: "p2", toolKind: "read", files: [Location(path: "src/cart/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(800), kind: "message", text: "The plan is written: round once in `orderTotal()`, keep line items exact."),
        Entry(seq: 8, ts: ago(790), kind: "turn_end", text: "end_turn"),
        Entry(seq: 9, ts: ago(700), kind: "prompt", text: "Go ahead."),
        Entry(seq: 10, ts: ago(600), kind: "message", text: "Both edits are in; the tests pass."),
    ]

    static let startWarning = "the agent's default model “gpt-5.5” is not available to this account – using gpt-6.3-astra"

    /// An MCP approval of another server's tool, and one of sulky's own.
    static let githubIssueApproval = Approval(
        id: "s1:60", sessionId: "s1", requestSeq: 60, requestedAt: ago(12), toolKind: "execute", title: "github: create_issue",
        detail: #"{"repo":"gethash/sulky","title":"Crash when the daemon restarts during a turn","body":"Steps: 1. start a session 2. restart the daemon 3. the app shows a blank transcript until it is reselected","labels":["bug","ui"]}"#,
        mcp: "github.create_issue",
        options: #"[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"always","name":"Always allow","kind":"allow_always"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]"#)
    static let sulkyPRApproval = Approval(
        id: "s1:61", sessionId: "s1", requestSeq: 61, requestedAt: ago(12), toolKind: "execute", title: "sulky: pull_request",
        detail: #"{"title":"Builder 2026.12.139 round tax once per order","body":"Tax was rounded per line item.\nThis rounds once per order in orderTotal().","draft":true}"#,
        mcp: "sulky.pull_request",
        options: githubIssueApproval.options)
}

extension Scenes {
    static let bottomScenes: [GalleryScene] = [
        GalleryScene(id: "PlanChip", source: .component, title: "The Plan chip after the PR chip: to approve, approved, sent back; folded into +n", width: 860) {
            @MainActor func header(_ caption: String, plan: LastPlan, approval: Approval?, tasks: [PlanEntry] = [], width: CGFloat? = nil) -> some View {
                let m = Fixtures.planApp(plan: plan, tasks: tasks, approval: approval)
                let row = m.row(for: "shop/checkout-v2") ?? Fixtures.rows[0]
                return VStack(alignment: .leading, spacing: 4) {
                    Caption(caption)
                    HeaderChips(row: row).environment(m).frame(width: width, alignment: .leading)
                }
            }
            let approved = PlanDecision(kind: "allow_once", name: "Exit Plan, Keep Asking", at: Fixtures.ago(60))
            let sentBack = PlanDecision(kind: "reject_once", name: "Keep Planning", at: Fixtures.ago(60))
            return AnyView(VStack(alignment: .leading, spacing: 14) {
                header("Its Approve Plan card is open", plan: Fixtures.lastPlan(), approval: Fixtures.planApproval)
                header("Approved", plan: Fixtures.lastPlan(decided: approved), approval: nil)
                header("Sent back with Keep Planning", plan: Fixtures.lastPlan(decided: sentBack), approval: nil)
                header("Narrow: the Tasks chip folds into +n before the Plan chip", plan: Fixtures.lastPlan(decided: approved), approval: nil, tasks: Fixtures.plan, width: 330)
            }.padding(16))
        },
        GalleryScene(id: "414-tasks", source: .board, title: "Tasks: the agent's checklist in the header, live while a turn runs, plain after it; its popover", width: 760) {
            @MainActor func app(_ state: String, _ plan: [PlanEntry]) -> AppModel {
                var status = Fixtures.status
                let i = status.rows.firstIndex { $0.ref == "shop/checkout-v2" }!
                var s = Fixtures.session("s1", state: state, since: Fixtures.ago(60), harness: "claude", model: "Opus 5.5")
                s.plan = plan
                status.rows[i].session = s
                return AppModel.staged(status: status, inbox: [], selected: "shop/checkout-v2")
            }
            @MainActor func header(_ caption: String, _ state: String, _ plan: [PlanEntry], width: CGFloat? = nil) -> some View {
                let m = app(state, plan)
                return VStack(alignment: .leading, spacing: 4) {
                    Caption(caption)
                    HeaderChips(row: m.row(for: "shop/checkout-v2") ?? Fixtures.rows[0]).environment(m).frame(width: width, alignment: .leading)
                }
            }
            let finished = Fixtures.plan.map { PlanEntry(content: $0.content, priority: $0.priority, status: PlanStatus.completed) }
            return AnyView(VStack(alignment: .leading, spacing: 14) {
                header("A turn runs with an entry open: the capsule", SessionState.running, Fixtures.plan)
                header("After the turn: plain, the chip stays", SessionState.awaitingInput, Fixtures.plan)
                header("Every entry done", SessionState.awaitingInput, finished)
                header("Narrow: folded into +n", SessionState.running, Fixtures.plan, width: 150)
                Caption("Its popover: done dim with a check, the open entry with the ink dot, the rest a ring")
                Scenes.popover { TasksPopover(entries: Fixtures.plan) }
            }.padding(16))
        },
        GalleryScene(id: "PlanRow", source: .component, title: "The plan once, at the end of its turn, before the turn end", width: 700) {
            let plan = Fixtures.lastPlan(decided: PlanDecision(kind: "allow_once", name: "Exit Plan, Keep Asking", at: Fixtures.ago(780)))
            let entries = Fixtures.planTurn
            let item = PlanItem(markdown: plan.markdown, outcome: PlanReaderText.rowOutcome(plan, approvalOpen: false))
            let placement = PlanReader.placement(turn: 1, entries: entries, complete: true)
            let blocks = TranscriptBlock.placing(item, placement, in: TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true))
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Transcript: the plan line is a node of the first turn's spine, its Read Plan at the trailing end")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(blocks) { TranscriptBlockView(block: $0) }
                }
                .environment(\.readPlan, EnvironmentAction(id: "gallery") { _ in })
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "PlanRows", source: .component, title: "A plan row per plan of the session: an older one readable in place, the last with its outcome and Read Plan", width: 700) {
            let older = "# Round tax per line\n\n1. Round each line item in `lineTax`.\n2. Update `tax.test.ts`."
            let plan = Fixtures.lastPlan(markdown: Fixtures.markdownPlan, decided: PlanDecision(kind: "allow_once", name: "Exit Plan, Keep Asking", at: Fixtures.ago(780)))
            let entries: [Entry] = [
                Entry(seq: 1, ts: Fixtures.ago(1800), kind: "prompt", text: "Plan the tax rounding."),
                Entry(seq: 2, ts: Fixtures.ago(1790), kind: "plan", text: older),
                Entry(seq: 3, ts: Fixtures.ago(1780), kind: "message", text: "Here is a first plan; say if it should round per order instead."),
                Entry(seq: 4, ts: Fixtures.ago(1770), kind: "turn_end", text: "end_turn"),
                Entry(seq: 5, ts: Fixtures.ago(900), kind: "prompt", text: "Per order, please."),
                Entry(seq: 6, ts: Fixtures.ago(890), kind: "plan", text: Fixtures.markdownPlan),
                Entry(seq: 7, ts: Fixtures.ago(880), kind: "message", text: "The plan is written: round once in `orderTotal()`."),
                Entry(seq: 8, ts: Fixtures.ago(870), kind: "turn_end", text: "end_turn"),
            ]
            let item = PlanItem(markdown: plan.markdown, outcome: PlanReaderText.rowOutcome(plan, approvalOpen: false))
            let blocks = TranscriptBlock.placingLast(item, entrySeq: PlanReader.lastEntrySeq(in: entries, last: plan),
                                                     PlanReader.placement(turn: plan.turn, entries: entries, complete: true),
                                                     in: TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true))
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("The first turn's plan: its Markdown opens in place, no outcome, no Read Plan; the second turn's is the last plan")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(blocks) { TranscriptBlockView(block: $0) }
                }
                .environment(\.readPlan, EnvironmentAction(id: "gallery") { _ in })
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "MCPDecisionRow", source: .component, title: "An MCP call's permission and its decision in words, never “sulky: pull_request” raw", width: 700) {
            let entries: [Entry] = [
                Entry(seq: 1, ts: Fixtures.ago(300), kind: "prompt", text: "Open a pull request for this."),
                Entry(seq: 2, ts: Fixtures.ago(290), kind: "permission", text: "sulky: pull_request\n" + Fixtures.sulkyPRApproval.detail, toolCallId: "m1", toolKind: "execute", mcp: "sulky.pull_request"),
                Entry(seq: 3, ts: Fixtures.ago(280), kind: "decision", text: "allow_once: sulky: pull_request", toolKind: "execute", mcp: "sulky.pull_request"),
                Entry(seq: 4, ts: Fixtures.ago(270), kind: "decision", text: "reject_once: github: create_issue", toolKind: "execute", mcp: "github.create_issue"),
                Entry(seq: 5, ts: Fixtures.ago(260), kind: "decision", text: "allow_once: sulky: commit", toolKind: "execute", mcp: "sulky.commit", decidedBy: "policy", rule: "sulky tools"),
                Entry(seq: 6, ts: Fixtures.ago(250), kind: "message", text: "The pull request is open."),
            ]
            return AnyView(VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                ForEach(TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true)) { TranscriptBlockView(block: $0) }
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "StartWarningRow", source: .component, title: "A start warning at its run's start: the result line's look, a yellow dot, never a card", width: 700) {
            let entries = [
                Entry(seq: 1, ts: Fixtures.ago(300), kind: "system", text: "harness started (pid 4711)"),
                Entry(seq: 2, ts: Fixtures.ago(300), kind: "system", text: Fixtures.startWarning, warning: true),
                Entry(seq: 3, ts: Fixtures.ago(290), kind: "prompt", text: "Tax should be rounded per order, not per line item."),
                Entry(seq: 4, ts: Fixtures.ago(280), kind: "message", text: "I'll move the rounding into `orderTotal()`."),
            ]
            return AnyView(VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                ForEach(TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true)) { TranscriptBlockView(block: $0) }
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "ProposalCard", source: .component, title: "The compact proposal card: title, the body's first line, a Description disclosure", width: 720) {
            let m = AppModel.staged(status: Fixtures.proposalStatus, inbox: Fixtures.proposalInbox, selected: "shop/price-rules", options: Fixtures.claudeAsk)
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Closed")
                ProposalCard(entry: Fixtures.proposalEntry)
                Caption("Description open: the existing monospace body, a dozen lines, then it scrolls")
                ProposalCard(entry: Fixtures.proposalEntry, described: true)
            }.padding(16).environment(m))
        },
        GalleryScene(id: "ProposalCard-opening", source: .component, title: "A proposal while its pull request opens: Opening… and Decline… dimmed, the result line under way; then it failed and the buttons are back", width: 720) {
            let m = AppModel.staged(status: Fixtures.proposalStatus, inbox: Fixtures.proposalInbox, selected: "shop/price-rules", options: Fixtures.claudeAsk)
            m.openingPR.begin("shop/price-rules")
            let back = AppModel.staged(status: Fixtures.proposalStatus, inbox: Fixtures.proposalInbox, selected: "shop/price-rules", options: Fixtures.claudeAsk)
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Opening")
                ProposalCard(entry: Fixtures.proposalEntry).environment(m)
                ResultLine(message: ResultMessage(ok: true, text: "opening the pull request in price-rules…", busy: true))
                Caption("Failed: the card as it was, the buttons back, the reason in red")
                ProposalCard(entry: Fixtures.proposalEntry).environment(back)
                ResultLine(message: ResultMessage(ok: false, text: "push failed in web: rejected (non-fast-forward) – pull and push again"))
            }.padding(16))
        },
        GalleryScene(id: "ProposalCard-rejected", source: .component, title: "A proposal whose push origin refused: the reason in the card, Send to Agent leads; after sending, Open Pull Request leads again", width: 720) {
            @MainActor func model(_ e: InboxEntry) -> AppModel {
                AppModel.staged(status: Fixtures.proposalStatus, inbox: [e], selected: "shop/price-rules", options: Fixtures.claudeAsk)
            }
            let rejected = Fixtures.rejectedProposalEntry()
            let sent = Fixtures.rejectedProposalEntry(sentBack: true)
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Rejected: the card says why; the result line only that it happened")
                ProposalCard(entry: rejected).environment(model(rejected))
                ResultLine(message: ResultMessage(ok: false, text: "push rejected in web"))
                Caption("After Send to Agent: the dim line says when, Open Pull Request leads again")
                ProposalCard(entry: sent).environment(model(sent))
                ResultLine(message: ResultMessage(ok: true, text: "sent to the agent in price-rules"))
                Caption("Rows: the first words say where the proposal stands")
                SidebarList {
                    InboxRow(entry: rejected)
                    InboxRow(entry: sent)
                }
                .frame(width: 300)
                Caption("The agent has ended")
                ProposalCard(entry: rejected).environment(model(rejected))
                ResultLine(message: ResultMessage(ok: false, text: "the agent has ended – pull in the terminal, then open it again"))
            }.padding(16))
        },
        GalleryScene(id: "MCPApproval", source: .component, title: "An MCP approval in words: the inbox row, the card and the peek's head; the arguments as key: value lines", width: 720) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            @MainActor func entry(_ a: Approval) -> InboxEntry { Fixtures.entry(Fixtures.shop, "checkout-v2", Fixtures.checkout, approvals: [a]) }
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Inbox rows: “server: tool”; sulky's own tools in sulky's words")
                SidebarList {
                    InboxRow(entry: entry(Fixtures.githubIssueApproval))
                    InboxRow(entry: entry(Fixtures.sulkyPRApproval))
                }
                .frame(width: 300)
                Caption("Cards")
                ApprovalCard(approval: Fixtures.githubIssueApproval, denyWithReason: {})
                ApprovalCard(approval: Fixtures.sulkyPRApproval, denyWithReason: {})
                Caption("Above the composer in the inbox: the arguments cut to one line each")
                ApprovalSubject(approval: Fixtures.githubIssueApproval, maxValue: 60)
            }.padding(16).environment(m))
        },
        GalleryScene(id: "MCPPermissionEntry", source: .component, title: "An MCP call's permission entry in the transcript: words instead of the harness's title; ⌥⌘O adds the arguments as key: value lines", width: 720) {
            let entries = [
                Entry(seq: 1, ts: Fixtures.ago(60), kind: "permission", text: Fixtures.githubIssueApproval.title + "\n" + Fixtures.githubIssueApproval.detail,
                      toolCallId: "m1", toolKind: "other", mcp: "github.create_issue"),
                Entry(seq: 2, ts: Fixtures.ago(50), kind: "permission", text: Fixtures.sulkyPRApproval.title + "\n" + Fixtures.sulkyPRApproval.detail,
                      toolCallId: "m2", toolKind: "other", mcp: "sulky.pull_request"),
            ]
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("The line")
                ForEach(entries, id: \.seq) { ToolLine(entry: $0) }
                Caption("⌥⌘O: the arguments")
                VStack(alignment: .leading, spacing: 4) { ForEach(entries, id: \.seq) { ToolLine(entry: $0) } }
                    .environment(\.expandToolOutput, true)
            }.font(.style(.body)).padding(16))
        },
    ]
}
