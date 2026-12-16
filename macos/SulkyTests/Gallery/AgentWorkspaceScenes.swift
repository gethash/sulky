import SulkyKit
import SwiftUI
@testable import Sulky

/// Sample planner with proposed and started child workspaces.
extension Fixtures {
    static let planner = session("s20", state: SessionState.awaitingInput, since: ago(180), used: 34_000, size: 200_000,
                                 summary: "They wait for you in the inbox.")
    static let plannerRepo = repo("web", branch: "sulky/plan-checkout", ahead: 1, added: 46, changed: 1)

    static func wsProposal(_ id: String, name: String, harness: String, model: String, since: Int, prompt: String, stop: String = "") -> InboxEntry {
        InboxEntry(projectId: "shop", projectName: "shop", workspace: "shop/plan-checkout", sessionId: "s20",
                   state: SessionState.awaitingInput, since: since, harness: "claude", id: "wsproposal:\(id)",
                   review: InboxReview(kind: ReviewKind.workspaceProposed, title: name, body: prompt, proposal: id,
                                       harness: harness, model: model, place: "new", base: "parent", stop: stop))
    }

    static let taxTestsPrompt = "Write tests for orderTotal() that pin per-order rounding: carts with 1, 3 and 40 items, mixed tax rates and a discount. Put them in src/cart/tax.test.ts next to the existing ones and leave src/cart/tax.ts alone. Run npm test -- cart and tell me what fails."
    static let taxTestsPlanPrompt = "Plan the tests for orderTotal() that pin per-order rounding: carts with 1, 3 and 40 items, mixed tax rates and a discount. Read src/cart/tax.test.ts, list the cases you would add and where each goes, and change nothing until I have approved the plan."
    static let wsProposals: [InboxEntry] = [
        wsProposal("p1", name: "tax-tests", harness: "opencode", model: "sonnet", since: ago(180), prompt: taxTestsPlanPrompt, stop: "plan"),
        wsProposal("p2", name: "invoice-round", harness: "codex", model: "gpt-5.5", since: ago(179),
                   prompt: "Move invoiceTotal() to the per-order helper in src/cart/tax.ts and update its five call sites."),
        wsProposal("p3", name: "tax-docs", harness: "claude", model: "haiku", since: ago(178),
                   prompt: "Explain per-order rounding in docs/tax.md with two worked examples and add a changelog entry."),
    ]

    static let wsProposalInbox: [InboxEntry] = {
        let coupon = InboxEntry(projectId: "shop", projectName: "shop", workspace: "shop/coupon-api", since: ago(1800), id: "pr:shop-coupon-api/api",
                                review: InboxReview(kind: "pr_ready", repo: "api", prNumber: 41, prUrl: "https://github.com/shop/api/pull/41", checks: "success"))
        return [needs[0], needs[1]] + wsProposals + [coupon]
    }()

    static func plannerRow() -> BoardRow {
        var r = row(shop, "plan-checkout", planner, repos: [plannerRepo], terminals: [TerminalInfo(id: "p1", name: "shell", running: true)])
        r.workspace.title = "Plan the checkout rework"
        r.workspace.createdAt = ago(900)
        return r
    }

    static let wsProposalStatus: StatusResult = {
        var st = status
        st.rows.insert(plannerRow(), at: 0)
        return st
    }()

    static let plannerTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(400), kind: "prompt", text: "Plan the per-order tax rework, commit the plan, then hand the parts to cheaper agents: tests on OpenCode, the invoice module on Codex, the docs on Haiku."),
        Entry(seq: 2, ts: ago(390), kind: "tool_call", text: "Read src/cart/tax.ts", toolCallId: "q1", toolKind: "read", files: [Location(path: "src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(380), kind: "tool_call", text: "Edit plan.md +46", toolCallId: "q2", toolKind: "edit", files: [Location(path: "plan.md")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(370), kind: "tool_call", text: "git commit -m \"Plan per-order tax\"", toolCallId: "q3", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 5, ts: ago(190), kind: "message", text: "The plan is in `plan.md` on `sulky/plan-checkout`. I asked to start three workspaces from this branch, one per part. They wait for you in the inbox. Once you start them I'll prompt each, wait for it and read its answer."),
        Entry(seq: 6, ts: ago(180), kind: "turn_end", text: "end_turn"),
    ]

    // MARK: Three started workspaces and one proposal

    static func child(_ name: String, title: String, _ s: Session, branch: String, ahead: Int, created: Int) -> BoardRow {
        var r = row(shop, name, s, repos: [repo("web", branch: "sulky/\(name)", ahead: ahead, added: 44, changed: 1)])
        r.workspace.title = title
        r.workspace.spawnedBy = "s20"
        r.workspace.spawnedByWorkspace = "shop/plan-checkout"
        r.workspace.createdAt = created
        r.workspace.repos[0].base = "sulky/plan-checkout"
        return r
    }

    static let taxTests = session("s21", state: SessionState.needsApproval, since: ago(60), harness: "opencode", model: "Sonnet 5.5",
                                  auth: "api_key", used: 61_000, size: 200_000, cost: 0.42)
    static let taxTestsApproval = Approval(id: "s21:4", sessionId: "s21", requestSeq: 4, requestedAt: ago(60), toolKind: "execute",
                                           title: "npm test -- cart", detail: "npm test -- cart",
                                           options: #"[{"optionId":"once","name":"Allow once","kind":"allow_once"},{"optionId":"always","name":"Always","kind":"allow_always"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]"#)
    static let invoiceRound: Session = {
        var s = session("s22", state: SessionState.running, since: ago(180), harness: "codex", model: "gpt-5.5",
                        summary: "Moving invoiceTotal() to the per-order helper; 2 of 5 call sites done, the tests for them pass.")
        s.stop = "edits"
        return s
    }()
    static let taxDocs: Session = {
        var s = session("s23", state: SessionState.stopped, since: ago(360), model: "Haiku 4.5",
                        summary: "docs/tax.md explains per-order rounding with two worked examples; the changelog has an entry under 2.4.")
        s.endedAt = ago(360)
        return s
    }()

    static let startedStatus: StatusResult = {
        var st = status
        var planner = plannerRow()
        planner.session?.stateSince = ago(272)
        st.rows.insert(contentsOf: [
            planner,
            child("tax-tests", title: "Write the tax tests", taxTests, branch: "sulky/tax-tests", ahead: 1, created: ago(700)),
            child("invoice-round", title: "Round invoices per order", invoiceRound, branch: "sulky/invoice-round", ahead: 2, created: ago(690)),
            child("tax-docs", title: "Document per-order tax", taxDocs, branch: "sulky/tax-docs", ahead: 1, created: ago(680)),
        ], at: 0)
        st.rows[1].approvals = [taxTestsApproval]
        return st
    }()

    static let startedInbox: [InboxEntry] = {
        let tax = entry(shop, "tax-tests", taxTests, approvals: [taxTestsApproval])
        let fixtures = wsProposal("p4", name: "cart-fixtures", harness: "opencode", model: "haiku", since: ago(240),
                                  prompt: "Plan fixtures for carts with 40 items and three tax rates in test/fixtures.", stop: "plan")
        return [tax, needs[1], fixtures]
    }()

    static let childTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(700), kind: "prompt", text: taxTestsPrompt,
              from: EntryFrom(session: "s20", workspace: "shop/plan-checkout", title: "Plan the checkout rework")),
        Entry(seq: 2, ts: ago(690), kind: "message", text: "I'll add the cases next to the existing tests and leave `tax.ts` alone."),
        Entry(seq: 3, ts: ago(680), kind: "tool_call", text: "Read src/cart/tax.test.ts", toolCallId: "c1", toolKind: "read", files: [Location(path: "src/cart/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(670), kind: "tool_call", text: "Edit src/cart/tax.test.ts +44", toolCallId: "c2", toolKind: "edit", files: [Location(path: "src/cart/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 5, ts: ago(60), kind: "permission", text: "npm test -- cart", toolCallId: "c3", toolKind: "execute", approval: "s21:4"),
    ]

    // MARK: sulky's own tools on the planner's trail

    static func sulkyCall(_ seq: Int, _ id: String, _ tool: String, _ input: SulkyInput, result: String = "", status: String = "completed",
                          title: String? = nil, kind: String = "other") -> Entry {
        Entry(seq: seq, ts: ago(300 - seq), kind: "tool_call", text: title ?? "mcp__sulky__\(tool)", toolCallId: id, toolKind: kind, toolStatus: status,
              sulky: SulkyCall(tool: tool, input: input, result: result))
    }

    /// The planner after the person started its proposals: every phrase
    /// the trail has for sulky's tools, a failure, and a wait that runs.
    static let sulkyTrail: [Entry] = [
        Entry(seq: 1, ts: ago(320), kind: "prompt", text: "Hand the parts to cheaper agents and tell me when they are done."),
        sulkyCall(2, "m1", "harnesses", SulkyInput(), result: "claude: …"),
        sulkyCall(3, "m2", "start_workspace", SulkyInput(prompt: "Write tests for orderTotal() that pin per-order rounding.", harness: "opencode", model: "sonnet-5.5", name: "tax-tests", stop: "plan"),
                  result: "Proposed (proposal p1). The person decides…"),
        sulkyCall(4, "m3", "start_workspace", SulkyInput(prompt: "Move invoiceTotal() to the per-order helper.", harness: "codex", model: "gpt-5.5", name: "invoice-round"),
                  result: "Started workspace shop/invoice-round. Its agent begins…"),
        sulkyCall(5, "m4", "send_prompt", SulkyInput(workspace: "invoice-round", text: "Also update the five call sites."), result: "Queued for shop/invoice-round: …"),
        sulkyCall(6, "m5", "send_prompt", SulkyInput(workspace: "tax-docs", text: "Add a changelog entry."), result: "no workspace tax-docs", status: "failed"),
        Entry(seq: 7, ts: ago(293), kind: "tool_failed", text: "failed mcp__sulky__send_prompt", toolCallId: "m5"),
        sulkyCall(8, "m6", "wait", SulkyInput(workspaces: ["tax-tests", "invoice-round"]), result: "Changed:\nshop/invoice-round: waits for input"),
        sulkyCall(9, "m7", "read_answer", SulkyInput(workspace: "invoice-round"), result: "shop/invoice-round (waits for input):\nAll five call sites round per order; the tests pass.\nMore."),
        sulkyCall(10, "m8", "commit", SulkyInput(message: "Plan per-order tax\n\nbody"), result: "web: committed 4f2a91c (1 file)"),
        sulkyCall(11, "m9", "pull_request", SulkyInput(title: "Per-order tax"), result: "Proposed the pull request \"Per-order tax\" for shop/plan-checkout."),
        Entry(seq: 12, ts: ago(280), kind: "message", text: "Invoices are done. I'll wait for the tests."),
        sulkyCall(13, "m10", "wait", SulkyInput(), status: "in_progress", title: "execute", kind: "execute"),
    ]

    /// The planner inside its wait.
    static let plannerWaiting: Session = {
        var s = planner
        s.state = SessionState.running
        s.turnStartedAt = ago(320)
        return s
    }()

    /// A proposal the project's own stop held back: under agent_workspaces =
    /// "start" the agent asked for Auto in a project that stops at Ask.
    static let heldProposal = wsProposal("p5", name: "invoice-fix", harness: "codex", model: "gpt-5.5", since: ago(120),
                                         prompt: "Move invoiceTotal() to the per-order rounding helper, update its call sites and run npm test -- invoice until it passes.",
                                         stop: "auto")

    /// The project as the proposals' scenes see it: not asking first,
    /// stopping at Ask, workspaces of agents proposed or started at once.
    static func openConfig(agentWorkspaces: String) -> ProjectConfig {
        var c = shopConfig
        c.approvals = ""
        c.guarded = false
        c.defaultStop = ""
        c.agentWorkspaces = agentWorkspaces
        return c
    }

    /// A proposal whose planner's workspace was archived: decline only.
    static let archivedProposal: InboxEntry = {
        var e = wsProposals[0]
        e.review?.plannerArchived = true
        return e
    }()
}

extension Scenes {
    /// A staged window on the planner with its proposals.
    @MainActor static func proposalsApp(agentWorkspaces: String = AgentWorkspaces.propose) -> AppModel {
        let m = AppModel.staged(status: Fixtures.wsProposalStatus, inbox: Fixtures.wsProposalInbox, selected: "shop/plan-checkout",
                                options: Fixtures.claudeAsk, entries: Fixtures.plannerTranscript, harnesses: Fixtures.harnesses + [Fixtures.codex])
        m.harnessOptions["opencode"] = Fixtures.openCodeOptions
        m.harnessOptions["claude"] = Fixtures.claudeOptions
        m.projectConfigs["shop"] = Fixtures.openConfig(agentWorkspaces: agentWorkspaces)
        return m
    }

    @MainActor static func startedApp(selected: String, entries: [Entry]) -> AppModel {
        let row = Fixtures.startedStatus.rows.first { $0.ref == selected }
        let m = AppModel.staged(status: Fixtures.startedStatus, inbox: Fixtures.startedInbox, selected: selected,
                                options: Fixtures.claudeAsk, entries: entries, approvals: row?.approvals ?? [],
                                harnesses: Fixtures.harnesses + [Fixtures.codex])
        m.harnessOptions["opencode"] = Fixtures.openCodeOptions
        m.harnessOptions["claude"] = Fixtures.claudeOptions
        return m
    }

    static let agentWorkspaceScenes: [GalleryScene] = [
        GalleryScene(id: "19b-workspace-proposals", source: .board, title: "Workspace proposals: start or decline", width: 1328, height: 740, window: true) {
            mainWindow(proposalsApp())
        },
        GalleryScene(id: "19c-started-workspaces", source: .board, title: "What an agent started: the Started chip, the nested tree", width: 1328, height: 740, window: true) {
            mainWindow(startedApp(selected: "shop/plan-checkout", entries: Fixtures.plannerTranscript))
        },
        GalleryScene(id: "19c-started-by", source: .board, title: "A started workspace: Started by, the prompt from the agent", width: 1328, height: 740, window: true) {
            mainWindow(startedApp(selected: "shop/tax-tests", entries: Fixtures.childTranscript))
        },
        GalleryScene(id: "WorkspaceProposalCard", source: .component, title: "A proposed workspace above the composer; another agent chosen", width: 720) {
            let m = proposalsApp()
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("As proposed, 1 of 3")
                WorkspaceProposalCard(entry: Fixtures.wsProposals[0], index: 1, count: 3, parentBranch: "sulky/plan-checkout")
                Caption("The Review rows, the second hovered")
                SidebarList {
                    ForEach(Array(Fixtures.wsProposals.enumerated()), id: \.offset) { i, e in
                        InboxRow(entry: e, hovered: i == 1,
                                 actions: RowActions(items: [.init(title: "Decline") {}, .init(title: "Start", primary: true) {}]),
                                 title: "Plan the checkout rework", agent: { m.proposedAgent($0) })
                    }
                }
                .frame(width: 300)
            }.padding(16).environment(m))
        },
        GalleryScene(id: "WorkspaceProposalCard-held", source: .component, title: "Held back by the project's own stop: Auto under agent_workspaces = start", width: 720) {
            let m = proposalsApp(agentWorkspaces: AgentWorkspaces.start)
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("The agent asked for Auto in a project that stops at Ask, so it waits for you and says why")
                WorkspaceProposalCard(entry: Fixtures.heldProposal, parentBranch: "sulky/plan-checkout")
            }.padding(16).environment(m))
        },
        GalleryScene(id: "WorkspaceProposalCard-archived", source: .component, title: "A proposal whose planner's workspace was archived: decline only", width: 720) {
            let m = proposalsApp()
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Dimmed, Start and the agent pop-ups disabled, Decline without a reason")
                WorkspaceProposalCard(entry: Fixtures.archivedProposal, parentBranch: "sulky/plan-checkout")
                Caption("Its Review row, hovered")
                SidebarList {
                    InboxRow(entry: Fixtures.archivedProposal, hovered: true,
                             actions: RowActions(items: [.init(title: "Decline") {}, .init(title: "Start", primary: true, disabled: true) {}]),
                             title: "Plan the checkout rework", agent: { m.proposedAgent($0) })
                }
                .opacity(0.75)
                .frame(width: 300)
            }.padding(16).environment(m))
        },
        GalleryScene(id: "StepTrail-sulky", source: .component, title: "sulky's own tools on the turn's spine, worded as the TUI words them", width: 680) {
            let activity = ActivityLine.Activity.from(Fixtures.sulkyTrail, session: Fixtures.plannerWaiting) ?? .init(what: "", turnStarted: Fixtures.now, lastOutput: Fixtures.now)
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("What the planner did to its workspaces, a line of each answer under it; a failure in words; a wait that runs; the activity line at the spine's end")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.folded(TranscriptBlock.blocks(Fixtures.sulkyTrail), activity: true)) { b in
                        if case .activity(let trail) = b {
                            ActivityRow(activity: activity, trail: trail)
                        } else {
                            TranscriptBlockView(block: b)
                        }
                    }
                }
                Caption("A prompt the planner queued for a started workspace")
                QueueList(prompts: [QueuedPrompt(id: "q1", text: "Also update the five call sites.", after: QueueAfter.turn,
                                                 from: PromptFrom(session: "s20", workspace: "shop/plan-checkout", title: "Plan the checkout rework")),
                                    QueuedPrompt(id: "q2", text: "Push when the tests are green.", after: QueueAfter.turn)])
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "StartedList", source: .component, title: "The Started chip's popover; Started by", width: 520) {
            let m = startedApp(selected: "shop/plan-checkout", entries: [])
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Started by this workspace's agent, three started and one proposed")
                popover { StartedList(ref: "shop/plan-checkout") }
                Caption("The chips: Started on the planner, Started by on a started workspace")
                HStack(spacing: 6) {
                    HeaderChip(action: {}) {
                        TextRuns().adding("Started", Palette.ink).adding(" " + (m.startedSummary("shop/plan-checkout") ?? ""), Palette.dim).text
                    }
                    HeaderChip(action: {}) { TextRuns().adding("Started by", Palette.ink).adding(" Plan the checkout rework", Palette.dim).text }
                }
            }.padding(16).environment(m))
        },
        GalleryScene(id: "ProjectTreeRow", source: .component, title: "Started workspaces nested under the workspace that started them", width: 320) {
            let m = startedApp(selected: "shop/tax-tests", entries: [])
            return AnyView(SidebarList {
                ForEach(m.treeRows(of: "shop"), id: \.row.ref) { item in
                    TreeWorkspaceRow(title: item.row.workspace.displayTitle, state: ProjectRollup.state(of: item.row), accessory: ProjectRollup.accessory(item.row),
                                     project: "shop", selected: item.row.ref == "shop/tax-tests", nested: item.nested)
                }
            }
            .frame(width: 300).padding(10).environment(m))
        },
    ]
}
