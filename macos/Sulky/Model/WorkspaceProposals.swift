import SulkyKit
import SwiftUI

/// Workspaces an agent proposed or started through sulky's tools
/// (`start_workspace`, `agent_workspaces`): a proposal
/// waits under Review and above the composer of the workspace that
/// proposed it until you start or decline it; what started is listed in
/// that workspace's Started chip and nested under it in the tree.
extension InboxEntry {
    /// A workspace an agent proposed (`wsproposal:<id>`).
    var isWorkspaceProposal: Bool { review?.kind == ReviewKind.workspaceProposed }
    /// Either kind of proposal: acknowledging one declines it.
    var isAgentProposal: Bool { isProposal || isWorkspaceProposal }
    /// A proposed workspace whose proposing workspace (the planner's) was
    /// archived: it can only be declined, without a reason, since no
    /// agent runs there to hear one (`planner_archived`).
    var declineOnly: Bool { isWorkspaceProposal && review?.plannerArchived == true }
}

/// Why a proposal can only be declined: its row and card say it, Start
/// and Change give it as their help.
enum DeclineOnly {
    static var words: String {
        String(localized: "decline only: the workspace that proposed it was archived", comment: "A proposed workspace whose proposing workspace was archived: row and card")
    }
    static var help: String {
        String(localized: "The workspace that proposed it was archived, so it can only be declined.", comment: "Help on Start and Change of a proposed workspace whose proposing workspace was archived")
    }
}

extension Workspace {
    /// The workspace whose agent started this one (`spawned_by_workspace`,
    /// a ref); "" when you started it.
    var startedBy: String { spawnedByWorkspace }
}

extension AppModel {
    // MARK: What a workspace's agent proposed and started

    /// The proposals that wait in a workspace, oldest first: the card
    /// shows one at a time (“1 of 3”).
    func workspaceProposals(for ref: String) -> [InboxEntry] {
        inbox.filter { $0.workspace == ref && $0.isWorkspaceProposal && !$0.isSnoozed }.sorted { ($0.since, $0.id) < ($1.since, $1.id) }
    }

    /// The proposal the card shows: the one whose row you chose, else the
    /// oldest.
    func shownWorkspaceProposal(for ref: String) -> InboxEntry? {
        let all = workspaceProposals(for: ref)
        return all.first { $0.id == selectedEntryID } ?? all.first
    }

    /// The workspaces a workspace's agent started, newest first like every
    /// list of workspaces (`Workspace.spawned_by_workspace`).
    func startedWorkspaces(by ref: String) -> [BoardRow] {
        WorkspaceOrder.newestFirst((status?.rows ?? []).filter { $0.workspace.startedBy == ref && $0.ref != ref },
                                   createdAt: { $0.workspace.createdAt }, ref: { $0.ref })
    }

    /// The tree's workspaces of a project (ProjectTreeRow README): each
    /// workspace an agent started one level under the one that started
    /// it, newest first; the rest in the workspaces' order (main first, then
    /// newest first).
    /// A started workspace whose starter is not listed (archived, or not
    /// matching a search) stays at the top level. Main is listed only while
    /// it has a session (`FolderRow`): the project row is the folder.
    func treeRows(of project: String) -> [(row: BoardRow, nested: Bool)] {
        let rows = rows(of: project).filter { FolderRow.shows(kind: $0.workspace.kind, hasSession: $0.session != nil) }
        let byRef = Dictionary(rows.map { ($0.ref, $0) }, uniquingKeysWith: { a, _ in a })
        // Only one level: a starter is a row that was not started by a listed one.
        func parent(_ r: BoardRow) -> String? {
            let p = r.workspace.startedBy
            guard !p.isEmpty, p != r.ref, let up = byRef[p] else { return nil }
            let grand = up.workspace.startedBy
            return grand.isEmpty || byRef[grand] == nil || grand == p ? p : nil
        }
        var children: [String: [BoardRow]] = [:]
        for r in rows { if let p = parent(r) { children[p, default: []].append(r) } }
        var out: [(row: BoardRow, nested: Bool)] = []
        for r in rows where parent(r) == nil {
            out.append((r, false))
            let kids = WorkspaceOrder.newestFirst(children[r.ref] ?? [], createdAt: { $0.workspace.createdAt }, ref: { $0.ref })
            out += kids.map { ($0, true) }
        }
        return out
    }

    /// The project's harness, for a proposal that names none.
    func projectHarness(_ project: String) -> String {
        if let h = projectConfigs[project]?.harness, !h.isEmpty { return h }
        return status?.rows.first { $0.project.id == project }?.project.harness ?? ""
    }

    /// The harness a proposal asks for, the project's when it names none.
    func proposedHarness(_ e: InboxEntry) -> String {
        let h = e.review?.harness ?? ""
        return h.isEmpty ? projectHarness(e.projectId) : h
    }

    /// “OpenCode · Sonnet 5.5 · Plan”: the harness and the model by the
    /// names the harness gives them, then the stop when it is not Ask (the
    /// rule of every row).
    func agentWords(harness: String, model: String, stop: String = "") -> String {
        var parts = [harnessName(harness)]
        if !model.isEmpty { parts.append(StartPickers.label(harnessOptions[harness], OptionKind.model, model)) }
        if ProposalStart.namesStop(stop) { parts.append(StopRing.word(stop)) }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// A proposal's agent in words, for its row and card.
    func proposedAgent(_ e: InboxEntry) -> String {
        agentWords(harness: proposedHarness(e), model: e.review?.model ?? "", stop: e.review?.stop ?? "")
    }

    // MARK: Start and decline

    /// Start Workspace: `workspace.accept_proposal`, with another harness,
    /// model, effort or stop when the person picked one. The agent hears
    /// it after its turn; selection stays on the workspace that proposed it.
    @discardableResult
    func startProposal(_ e: InboxEntry, harness: String? = nil, model: String? = nil, effort: String? = nil, stop: String? = nil) async -> Bool {
        // The daemon refuses it too; say why without asking.
        if e.declineOnly {
            show(ok: false, DeclineOnly.help)
            return false
        }
        let r = e.review ?? InboxReview()
        let proposed = proposedHarness(e)
        let h = harness ?? proposed
        let m = model ?? r.model
        // Another harness: the proposal's effort does not apply.
        let chosen = ProposalChoice(harness: h, model: m, effort: effort ?? (h == proposed ? r.effort : ""), stop: stop ?? r.stop)
        let p = ProposalStart.acceptParams(proposal: r.proposal.isEmpty ? Self.proposalID(e) : r.proposal, proposedHarness: proposed, review: r, chosen: chosen)
        // The proposing agent hears that it started and runs a turn, so its
        // entry leaves the inbox; that is not an answer from elsewhere, and
        // All caught up must not take the content.
        keep(e.workspace)
        do {
            let w = try await client.call(SulkyMethods.workspaceAcceptProposal, p)
            show(ok: true, String(localized: "started \(w.name.isEmpty ? r.title : w.name) with \(agentWords(harness: h, model: m, stop: chosen.stop)), the agent hears it after its turn",
                                  comment: "Result line: a proposed workspace started; the name, then agent and model"))
            await refreshInbox()
            return true
        } catch {
            report(error)
            await refreshInbox()
            return false
        }
    }

    /// Decline: drops the proposal; a reason reaches the agent after its
    /// turn (refused when the agent that proposed it has ended, and never
    /// sent for one whose proposing workspace was archived).
    @discardableResult
    func declineWorkspaceProposal(_ e: InboxEntry, reason: String = "") async -> Bool {
        let why = e.declineOnly ? "" : reason.trimmingCharacters(in: .whitespacesAndNewlines)
        // A reason reaches the agent as a turn: keep its work on screen.
        if !why.isEmpty { keep(e.workspace) }
        do {
            let r = try await client.call(SulkyMethods.inboxAcknowledge, InboxEntryParams(entry: e.id, reason: why))
            applyInbox(r.entries)
            show(ok: true, why.isEmpty
                ? String(localized: "declined the workspace proposed in \(title(of: e.workspace))", comment: "Result line: an agent's proposed workspace dropped")
                : String(localized: "declined the workspace proposed in \(title(of: e.workspace)), the agent hears why", comment: "Result line: an agent's proposed workspace dropped with a reason sent to the agent"))
            return true
        } catch {
            if case .rpc(let rpc) = SulkyError(error), let text = rpc.errorMessage?.text {
                show(ok: false, text)
            } else {
                report(error)
            }
            return false
        }
    }

    /// Decline Proposal… (the row's menu, z then e): opens the proposal
    /// in its workspace and asks for the reason there.
    func askDecline(_ e: InboxEntry) {
        // No agent to hear a reason: declined at once.
        if e.declineOnly {
            Task { await declineWorkspaceProposal(e) }
            return
        }
        open(e, acknowledgeReview: false)
        decliningProposal = e.id
    }

    /// Start With Another Agent…: opens the card with its harness pop-up
    /// focused.
    func startWithAnotherAgent(_ e: InboxEntry) {
        guard !e.declineOnly else { return show(ok: false, DeclineOnly.help) }
        open(e, acknowledgeReview: false)
        proposalFocus = e.id
    }

    /// Start All N… for a planner's open proposals (the card, a row's menu).
    func askStartAll(planner: String) {
        guard isOnline, ProposalBatch.offered(open: workspaceProposals(for: planner).count) else { return }
        startAll = planner
    }

    /// The proposal's id from the entry's (`wsproposal:<id>`) when the
    /// review does not carry it.
    static func proposalID(_ e: InboxEntry) -> String {
        e.id.hasPrefix("wsproposal:") ? String(e.id.dropFirst("wsproposal:".count)) : e.id
    }
}

/// A workspace an agent proposed (WorkspaceProposalCard README): the
/// card above the composer of the workspace that proposed it – the short
/// name and where it branches from, the agent and model as pop-ups, the
/// stop it starts in, the prompt, Decline… and Start Workspace. One at a
/// time.
struct WorkspaceProposalCard: View {
    @Environment(AppModel.self) private var model
    let entry: InboxEntry
    var index = 1
    var count = 1
    /// The proposing workspace's branch, for “new branch from …”.
    var parentBranch = ""
    @State private var choice: ProposalChoice?
    @State private var reason = ""
    @State private var wholePrompt = false
    @FocusState private var harnessFocused: Bool

    var body: some View {
        let r = entry.review ?? InboxReview()
        let proposed = ProposalChoice(harness: model.proposedHarness(entry), model: r.model, effort: r.effort, stop: r.stop)
        let c = choice ?? proposed
        let changed = c.harness != proposed.harness || c.model != proposed.model || c.stop != proposed.stop
        let config = model.projectConfigs[entry.projectId]
        let declineOnly = entry.declineOnly
        AskCardFrame(state: entry.state, label: Text("Workspace proposed", comment: "Ask label: an agent proposed a workspace"), meta: meta) {
            if declineOnly {
                Text(verbatim: DeclineOnly.words).font(.style(.meta)).foregroundStyle(Palette.ink)
                    .accessibilityIdentifier("wsproposal.declineOnly")
            }
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 10) {
                GridRow {
                    head(LocalizedStringResource("Name", comment: "Workspace proposal card: the short name"))
                    HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                        Text(verbatim: r.title).font(.style(.code)).foregroundStyle(Palette.ink).textSelection(.enabled)
                        if let from = branchWords(r) {
                            Text(verbatim: from).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                        }
                    }
                }
                GridRow {
                    head(LocalizedStringResource("Agent", comment: "Workspace proposal card: harness and model"))
                    HStack(spacing: Space.s2) {
                        harnessPicker(c, proposed: proposed)
                        modelPicker(c)
                        if model.harnesses.first(where: { $0.name == c.harness })?.auth == "api_key" {
                            Text("API key $", comment: "Workspace proposal card: the chosen harness bills per key").font(.style(.meta)).foregroundStyle(Palette.money)
                        }
                        if changed {
                            Text("proposed: \(model.agentWords(harness: proposed.harness, model: proposed.model, stop: proposed.stop))", comment: "Workspace proposal card: what the agent asked for, after a change")
                                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                                .accessibilityIdentifier("wsproposal.proposed")
                        }
                    }
                }
                GridRow(alignment: .firstTextBaseline) {
                    head(LocalizedStringResource("Mode", comment: "Start pickers"))
                    modeRow(c, proposed: proposed, config: config)
                }
                GridRow(alignment: .top) {
                    head(LocalizedStringResource("Prompt", comment: "Workspace proposal card: the first prompt"))
                    Text(verbatim: r.body)
                        .font(.style(.body))
                        .foregroundStyle(Palette.ink)
                        .lineLimit(6)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.vertical, Space.s2)
                        .padding(.horizontal, 10)
                        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                }
            }
            // Its planner's workspace was archived: what it proposed stays
            // readable, quieter, and only Decline acts.
            .opacity(declineOnly ? 0.6 : 1)
            CardActions(actions: [
                CardAction(title: LocalizedStringResource("Show Whole Prompt", comment: "Workspace proposal card"), role: .plain,
                           identifier: "wsproposal.wholePrompt") { wholePrompt = true },
                declineAction,
            ] + (startAllAction.map { [$0] } ?? []) + [
                CardAction(title: LocalizedStringResource("Start Workspace", comment: "Workspace proposal card: start the proposed workspace"), role: .primary,
                           identifier: "wsproposal.start", disabled: declineOnly, help: declineOnly ? DeclineOnly.help : "") {
                    let picked = c
                    Task { await model.startProposal(entry, harness: picked.harness, model: picked.model, effort: picked.effort, stop: picked.stop) }
                },
            ], showKeys: false)
        }
        .accessibilityLabel(Text("Workspace proposed by \(model.title(of: entry.workspace)): \(r.title), \(model.agentWords(harness: c.harness, model: c.model, stop: c.stop)), \(index) of \(count)",
                                 comment: "Workspace proposal card for VoiceOver"))
        .accessibilityIdentifier("wsproposal.card")
        .task { model.loadProjectConfig(entry.projectId) }
        .onChange(of: model.proposalFocus, initial: true) { _, id in
            if id == entry.id {
                harnessFocused = true
                model.proposalFocus = nil
            }
        }
        .alert(Text("Decline the proposed workspace?", comment: "Alert: decline an agent's proposed workspace"),
               isPresented: Binding(get: { model.decliningProposal == entry.id }, set: { if !$0 { model.decliningProposal = nil } })) {
            TextField(String(localized: "Reason for the agent (optional)", comment: "Alert field: why the proposal is declined"), text: $reason)
            Button(role: .destructive) {
                let why = reason
                reason = ""
                Task { await model.declineWorkspaceProposal(entry, reason: why) }
            } label: { Text("Decline", comment: "Row quick action: drop an agent's pull request proposal") }
            Button(role: .cancel) { reason = "" } label: { Text("Cancel", comment: "Alert button") }
        } message: {
            Text(entry.ended
                ? String(localized: "The agent's run has ended, so a reason cannot reach it.", comment: "Alert: decline a proposal of an ended session")
                : String(localized: "A reason goes to the agent once its turn ends.", comment: "Alert: decline a proposal"))
        }
        .sheet(isPresented: $wholePrompt) { WholePromptSheet(title: r.title, prompt: r.body) }
    }

    /// Start All N… (board 313): beside Start Workspace while the planner
    /// has two or more open proposals; it opens the list of all of them.
    private var startAllAction: CardAction? {
        let n = model.workspaceProposals(for: entry.workspace).count
        guard ProposalBatch.offered(open: n) else { return nil }
        return CardAction(title: LocalizedStringResource("Start All \(n)…", comment: "Workspace proposal card: start every open proposal of the planner"),
                          identifier: "wsproposal.startAll") { model.askStartAll(planner: entry.workspace) }
    }

    /// Decline… asks for a reason for the agent; with its planner's
    /// workspace archived there is none to hear it, so Decline acts at once.
    private var declineAction: CardAction {
        if entry.declineOnly {
            return CardAction(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal"),
                              identifier: "wsproposal.decline") { Task { await model.declineWorkspaceProposal(entry) } }
        }
        return CardAction(title: LocalizedStringResource("Decline…", comment: "Ask card: drop an agent's pull request proposal"),
                          identifier: "wsproposal.decline") { model.decliningProposal = entry.id }
    }

    /// “· 3m ago · 1 of 3”.
    private var meta: [String] {
        var m = [String(localized: "\(age(since: entry.since)) ago", comment: "Ask card: since when")]
        if count > 1 { m.append(String(localized: "\(index) of \(count)", comment: "Approval card: several wait")) }
        return m
    }

    private func head(_ title: LocalizedStringResource) -> some View {
        Text(title).font(.style(.meta)).foregroundStyle(Palette.dim).gridColumnAlignment(.leading)
    }

    /// “new branch from sulky/plan-checkout”: base “parent” is the
    /// proposing workspace's branch; nothing for a folder without git.
    private func branchWords(_ r: InboxReview) -> String? {
        if r.place == "direct" { return String(localized: "in the project folder", comment: "Workspace proposal card: a project without git") }
        let base = r.base == "parent" ? parentBranch : r.base
        guard !base.isEmpty else { return String(localized: "new branch", comment: "Workspace proposal card: from the default branch") }
        return String(localized: "new branch from \(base)", comment: "Workspace proposal card: where the new branch starts")
    }

    private func harnessPicker(_ c: ProposalChoice, proposed: ProposalChoice) -> some View {
        var names = model.harnesses.map(\.name)
        if !names.contains(c.harness) { names.insert(c.harness, at: 0) }
        return Picker(selection: Binding(get: { c.harness }, set: { h in
            // Another agent: its own model and effort, unless it is the
            // one the agent proposed. The stop is harness-neutral and stays.
            choice = h == proposed.harness
                ? ProposalChoice(harness: h, model: proposed.model, effort: proposed.effort, stop: c.stop)
                : ProposalChoice(harness: h, model: "", effort: "", stop: c.stop)
        })) {
            ForEach(names, id: \.self) { h in Text(verbatim: harnessName(h)).tag(h) }
        } label: { Text("Agent", comment: "Workspace proposal card: harness and model") }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
            .disabled(entry.declineOnly)
            .help(entry.declineOnly ? DeclineOnly.help : "")
            .focused($harnessFocused)
            .accessibilityLabel(Text("Agent, \(harnessName(c.harness))", comment: "Workspace proposal card for VoiceOver: the harness pop-up"))
            .accessibilityIdentifier("wsproposal.harness")
    }

    private func modelPicker(_ c: ProposalChoice) -> some View {
        let options = model.harnessOptions[c.harness]
        var values = options?.options.first { $0.kind == OptionKind.model }?.values ?? []
        if !c.model.isEmpty, !values.contains(where: { $0.value == c.model }) { values.insert(OptionValue(value: c.model), at: 0) }
        return Picker(selection: Binding(get: { c.model }, set: { m in
            var n = c
            n.model = m
            choice = n
        })) {
            Text("default model", comment: "Start pickers: the agent's own model").tag("")
            ForEach(values, id: \.value) { v in Text(verbatim: StartPickers.name(v)).tag(v.value) }
        } label: { Text("Model", comment: "Start pickers") }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
            .disabled(entry.declineOnly)
            .help(entry.declineOnly ? DeclineOnly.help : "")
            .accessibilityLabel(Text("Model, \(c.model.isEmpty ? String(localized: "default model", comment: "Start pickers: the agent's own model") : StartPickers.label(options, OptionKind.model, c.model))",
                                     comment: "Workspace proposal card for VoiceOver: the model pop-up"))
            .accessibilityIdentifier("wsproposal.model")
    }

    // MARK: Mode

    /// The Mode row: the stop pop-up, what it means in `dim` beside it, and
    /// under them – in `ink` – why the proposal waits when the project's own
    /// stop is below what the agent asked for.
    private func modeRow(_ c: ProposalChoice, proposed: ProposalChoice, config: ProjectConfig?) -> some View {
        let projectStop = config?.defaultStop ?? ""
        let held = ProposalStart.heldBack(stop: c.stop, projectStop: projectStop, agentWorkspaces: config?.agentWorkspaces ?? "")
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: Space.s2) {
                stopPicker(c, proposedStop: proposed.stop, guarded: config.map(ProjectEditor.asks) ?? false)
                Text(verbatim: Self.meaning(c.stop)).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                    .accessibilityIdentifier("wsproposal.meaning")
            }
            if held {
                Text("waits for you: \(StopRing.word(c.stop)) asks less than this project’s \(StopRing.word(projectStop.isEmpty ? StopID.ask : projectStop))",
                     comment: "Workspace proposal card: the agent asked for a stop that asks less than the project's own, so the proposal waits")
                    .font(.style(.meta)).foregroundStyle(Palette.ink)
                    .accessibilityIdentifier("wsproposal.heldBack")
            }
        }
        .opacity(entry.declineOnly ? 0.6 : 1)
    }

    /// The composer's line for a stop without its leading word
    /// (“Plan · reads and plans, …” → “reads and plans, …”).
    static func meaning(_ stop: String) -> String {
        guard let line = StopRing.meaning(stop) else {
            return String(localized: "starts in the project’s mode", comment: "Workspace proposal card: no stop chosen, the agent starts in the project's own mode")
        }
        guard let cut = line.range(of: " · ") else { return line }
        return String(line[cut.upperBound...])
    }

    /// The mode button's face (`StopInkStyle`, without ⇧⇥ and without a
    /// chevron) over a menu of “default mode” and the four stops – never
    /// the harness's own modes. In a project that asks first Edits and Auto
    /// are shown as “– asks first” and cannot be chosen.
    private func stopPicker(_ c: ProposalChoice, proposedStop: String, guarded: Bool) -> some View {
        let word = c.stop.isEmpty ? String(localized: "default mode", comment: "Start pickers: the agent's own mode") : StopRing.word(c.stop)
        func item(_ text: Text, on: Bool, _ choose: @escaping () -> Void) -> some View {
            Toggle(isOn: Binding(get: { on }, set: { _ in if !on { choose() } })) { text }
        }
        return ZStack {
            // Every word, unseen: they hold the button's width.
            StopButton.label(String(localized: "default mode", comment: "Start pickers: the agent's own mode"), glyph: "").hidden()
            ForEach(StopRing.order, id: \.self) { id in StopButton.label(StopRing.word(id), glyph: id).hidden() }
            StopButton.label(word, glyph: c.stop).accessibilityHidden(true)
        }
        .font(.style(.meta).weight(.medium))
        .padding(.horizontal, 12)
        .frame(height: 22)
        .overlay {
            Menu {
                // The daemon takes an empty stop as “as proposed”: a stop the
                // agent chose cannot be cleared, only replaced.
                item(Text("default mode", comment: "Start pickers: the agent's own mode"), on: c.stop.isEmpty) {
                    var n = c
                    n.stop = ""
                    choice = n
                }
                .disabled(!proposedStop.isEmpty)
                ForEach(ProposalStart.offeredStops(guarded: guarded), id: \.id) { offer in
                    if offer.asksFirst {
                        item(Text("\(StopRing.word(offer.id)) – asks first", comment: "Settings › Projects: a stop a project that asks does not start in"), on: false) {}
                            .disabled(true)
                    } else {
                        item(Text(verbatim: StopRing.word(offer.id)), on: c.stop == offer.id) {
                            var n = c
                            n.stop = offer.id
                            choice = n
                        }
                    }
                }
            } label: { StopButton.label(word, glyph: c.stop).hidden() }
                .menuStyle(.button)
                .buttonStyle(.borderless)
                .menuIndicator(.hidden)
                .font(.style(.meta).weight(.medium))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .disabled(entry.declineOnly)
                .help(entry.declineOnly ? DeclineOnly.help : "")
                .accessibilityLabel(Text("Mode, \(word)", comment: "Mode button: VoiceOver"))
                .accessibilityIdentifier("wsproposal.mode")
        }
        .contentShape(StopInkStyle.shape)
        .modifier(StopInkStyle(stop: c.stop))
    }
}

/// Show Whole Prompt: the proposal's prompt in full.
struct WholePromptSheet: View {
    @Environment(\.dismiss) private var dismiss
    let title: String
    let prompt: String

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(verbatim: title).font(.style(.code)).foregroundStyle(Palette.ink)
            ScrollView {
                Text(verbatim: prompt).font(.style(.body)).foregroundStyle(Palette.ink).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 120, maxHeight: 420)
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Done", comment: "Sheet button") }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(Space.s5)
        .frame(width: 520)
    }
}
