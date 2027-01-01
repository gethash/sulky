import AppKit
import SulkyKit
import SwiftUI

/// A chip of the header's row (HeaderChips README): 22 pt high with 11 pt
/// text, the label in `ink`, the value in `dim`. The capsule means live
/// (`HeaderChipLook`): a `fill-1` capsule while something goes on or asks
/// for you, otherwise plain text in the same place that shows the capsule
/// on hover; `fill-2` while its popover is open. No symbols and no
/// `signal`: yellow and red only as a 6 pt dot.
struct HeaderChip<Label: View>: View {
    var open = false
    var live = false
    /// The chip opens a popover (VoiceOver hears “pop-up”); Branch and PR
    /// open the files sidebar instead.
    var popup = true
    let action: () -> Void
    @ViewBuilder let label: () -> Label
    @State private var hovering = false
    @Environment(\.isEnabled) private var enabled

    private var fill: Color {
        if open { return Palette.fill2 }
        return live || (hovering && enabled) ? Palette.fill1 : .clear
    }

    var body: some View {
        Button(action: action) {
            label()
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .padding(.horizontal, 9)
                .frame(height: 22)
                .background(fill, in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .pointerStyle(live ? nil : .link)
        .fixedSize()
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(popup ? Text("pop-up", comment: "Header chips for VoiceOver: a chip opens a popover")
                                 : Text("shows Changes", comment: "Header chips for VoiceOver: the Branch and PR chips open the files sidebar on Changes"))
    }
}

/// The chips after Agent: Branch, PR, Plan, Tasks, Run and Subagents, each only
/// when it has something to say, in two groups (the identity chips, a
/// hairline, the object chips); the shim note closes the row. Branch and PR are the summary of the files
/// sidebar's Changes lens and open it; Run, Subagents and Started keep
/// their popovers. Commit, Push and the dev server keep their own
/// commands; only Subagents has a single key (`v`).
struct HeaderChips: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @State private var runOpen = false
    @State private var startedOpen = false
    @State private var moreOpen = false
    /// The folded chip whose facts the “+n” popover shows; nil: the list.
    @State private var moreShown: Kind?
    /// The width the row may take, and each chip's own (measured off
    /// screen, without popovers), so the fold is computed once per change.
    @State private var available: CGFloat = .infinity
    @State private var widths: [Kind: CGFloat] = [:]
    @State private var moreWidth: CGFloat = 30
    @State private var noteWidth: CGFloat = 0

    /// The chips in their order (HeaderChips README).
    typealias Kind = HeaderChipKind

    static let spacing = HeaderChipFold.spacing

    var body: some View {
        let kinds = self.kinds
        let objectsFrom = kinds.firstIndex(where: \.isObject)
        let shown = Self.shown(kinds.map { widths[$0] }, objectsFrom: objectsFrom, more: moreWidth, available: available)
        let folded = Array(kinds.suffix(kinds.count - shown))
        let shownKinds = Array(kinds.prefix(shown))
        let facts = self.facts
        // One row: what fits, then “+n” for the chips from the end that do
        // not (HeaderChips README). Each popover exists once, at its chip
        // or in the “+n” list. The hairline stands between the groups
        // while an object chip is in the row.
        HStack(spacing: Self.spacing) {
            ForEach(shownKinds.filter { !$0.isObject }, id: \.self) { chip($0, facts) }
            if HeaderChipLook.showsRule(shownKinds) { rule }
            ForEach(shownKinds.filter(\.isObject), id: \.self) { chip($0, facts) }
            if !folded.isEmpty { more(folded, facts) }
        }
        .fixedSize()
        .background(alignment: .leading) { measure(kinds) }
        // minWidth 0: without it the frame never gets narrower than the
        // fixed row, so the measured width would always fit every chip.
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
        // The shim note, at the row's trailing edge; the first thing to go.
        .overlay(alignment: .trailing) {
            if let old = shimOld, folded.isEmpty,
               HeaderChipFold.noteFits(chips: HeaderChipFold.width(kinds.map { widths[$0] }, count: kinds.count, objectsFrom: objectsFrom),
                                       note: noteWidth, available: available) {
                ShimNote(old: old).environment(model)
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { available = $0 }
        .onChange(of: model.showAgent) { _, open in if open { moreOpen = false } }
        // `v` either shows Subagents in this popover (folded: it stays open
        // through showSubagents) or opens their own; again, it closes.
        .onChange(of: model.showSubagents) { moreOpen = false; moreShown = nil }
        .onChange(of: model.showTasks) { moreOpen = false; moreShown = nil }
    }

    /// How many chips fit in `available` before “+n” (all when every chip
    /// fits; widths not measured yet count as fitting); the hairline counts
    /// once an object chip is shown (`objectsFrom`: the first one's index).
    static func shown(_ widths: [CGFloat?], objectsFrom: Int? = nil, more: CGFloat, available: CGFloat) -> Int {
        HeaderChipFold.shown(widths, objectsFrom: objectsFrom, more: more, available: available)
    }

    /// The hairline between the identity chips and the object chips; its
    /// margins are the row's spacing.
    private var rule: some View {
        Rectangle().fill(Palette.lineStrong)
            .frame(width: HeaderChipFold.ruleWidth, height: 14)
            .accessibilityHidden(true)
    }

    /// The chips' own widths, measured hidden behind the row.
    private func measure(_ kinds: [Kind]) -> some View {
        HStack(spacing: Self.spacing) {
            ForEach(kinds, id: \.self) { k in
                HeaderChip(action: {}) { label(k) }
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { widths[k] = $0 }
            }
            HeaderChip(action: {}) { Text(verbatim: "+\(max(kinds.count, 1))") }
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { moreWidth = $0 }
            if let old = shimOld {
                ShimNote(old: old).environment(model)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { noteWidth = $0 }
            }
        }
        .fixedSize()
        .hidden()
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    var kinds: [Kind] {
        var out: [Kind] = []
        if branchRuns != nil { out.append(.branch) } else if folderRuns != nil { out.append(.folder) }
        if prLabel != nil { out.append(.pr) }
        if planChip != nil { out.append(.plan) }
        if tasksChip != nil { out.append(.tasks) }
        if runChip != nil { out.append(.run) }
        if !subagents.isEmpty { out.append(.subagents) }
        // The last chip: what this workspace's agent started, or who
        // started this one (one level, never both).
        if !row.workspace.startedBy.isEmpty {
            out.append(.startedBy)
        } else if model.startedSummary(row.ref) != nil {
            out.append(.started)
        }
        return out
    }

    private var subagents: [Subagent] { model.session.row?.ref == row.ref ? model.session.subagents : [] }

    /// What decides which chips are live (`HeaderChipLook`).
    private var facts: HeaderChipFacts {
        let counts = HeaderChipFacts.subagentCounts(subagents)
        var planToApprove = false
        if case .toApprove? = planChip?.state { planToApprove = true }
        let turnRunning = model.session.row?.ref == row.ref && model.session.turnRunning
        return HeaderChipFacts(planToApprove: planToApprove, tasksOpen: HeaderChipLook.tasksOpen(tasks, turnRunning: turnRunning), run: runChip?.look, subagentsRunning: counts.running,
                               subagentsWaiting: counts.waiting, startedWaiting: model.startedWaiting(row.ref))
    }

    /// The shim's version when this session runs on an older shim than the
    /// daemon.
    private var shimOld: String? {
        guard let s = model.session.session ?? row.session, !s.shimVersion.isEmpty,
              let daemon = model.version?.daemon, !daemon.isEmpty, s.shimVersion != daemon else { return nil }
        return s.shimVersion
    }

    @ViewBuilder private func chip(_ kind: Kind, _ facts: HeaderChipFacts) -> some View {
        @Bindable var model = model
        let live = HeaderChipLook.isLive(kind, facts)
        switch kind {
        case .branch:
            HeaderChip(open: changesShown, live: live, popup: false, action: { Self.openChanges(model) }) { label(.branch) }
                .help(Text(verbatim: branchTooltip))
                .accessibilityLabel(Text(verbatim: branchSpoken))
                .accessibilityIdentifier("header.branch")
        case .folder:
            // A folder without git: no branch to show, only that it is
            // shared.
            label(.folder)
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .padding(.horizontal, 9)
                .frame(height: 22)
                .fixedSize()
                .accessibilityIdentifier("header.folder")
        case .pr:
            HeaderChip(open: changesShown, live: live, popup: false, action: { Self.openChanges(model) }) { label(.pr) }
                .help(Text(verbatim: Self.changesTooltip))
                .accessibilityIdentifier("header.pr")
        case .plan:
            // No popover: a click opens the plan window, as Read Plan does.
            HeaderChip(live: live, popup: false, action: { model.readPlan(ref: row.ref) }) { label(.plan) }
                .disabled(!model.canReadPlan(row.ref))
                .help(Text(verbatim: Self.planTooltip))
                .accessibilityLabel(Text(verbatim: planChip?.spoken ?? ""))
                .accessibilityHint(Text("opens the plan window", comment: "Header chip for VoiceOver: the Plan chip opens the plan window"))
                .accessibilityIdentifier("header.plan")
        case .tasks:
            HeaderChip(open: model.showTasks, live: live, action: { model.showAgent = false; model.showSubagents = false; model.showTasks.toggle() }) { label(.tasks) }
                .help(Text(verbatim: AppCommand.command(.showTasks).tooltip))
                .popover(isPresented: $model.showTasks, arrowEdge: .bottom) { content(.tasks) }
                .accessibilityLabel(Text(verbatim: tasksChip?.spoken ?? ""))
                .accessibilityHint(Text("opens the tasks list", comment: "Header chip for VoiceOver: the Tasks chip opens the checklist"))
                .accessibilityIdentifier("header.tasks")
        case .run:
            HeaderChip(open: runOpen, live: live, action: { runOpen.toggle() }) { label(.run) }
                .help(Text(verbatim: forwardTooltip))
                .popover(isPresented: $runOpen, arrowEdge: .bottom) { content(.run) }
                .accessibilityLabel(Text(verbatim: runChip?.spoken ?? ""))
                .accessibilityIdentifier("header.run")
        case .subagents:
            HeaderChip(open: model.showSubagents, live: live, action: { model.showAgent = false; model.showSubagents.toggle() }) { label(.subagents) }
                .help(Text(verbatim: AppCommand.command(.showSubagents).tooltip))
                .popover(isPresented: $model.showSubagents, arrowEdge: .bottom) { content(.subagents) }
                .accessibilityIdentifier("header.subagents")
        case .started:
            HeaderChip(open: startedOpen, live: live, action: { startedOpen.toggle() }) { label(.started) }
                .popover(isPresented: $startedOpen, arrowEdge: .bottom) { content(.started, close: { startedOpen = false }) }
                .accessibilityLabel(Text(verbatim: startedSpoken))
                .accessibilityIdentifier("header.started")
        case .startedBy:
            // No popover: a click opens the workspace that started it.
            HeaderChip(live: live, action: openStarter) { label(.startedBy) }
                .accessibilityLabel(Text("Started by \(model.title(of: row.workspace.startedBy))", comment: "Header chip for VoiceOver: the workspace whose agent started this one"))
                .accessibilityHint(Text("opens it", comment: "Header chip for VoiceOver: the Started by chip opens the other workspace"))
                .accessibilityIdentifier("header.startedBy")
        }
    }

    /// Branch and PR: the files sidebar opens on Changes, where the
    /// branch, its commits and the pull request are.
    static func openChanges(_ model: AppModel) {
        model.showFilesLens(.changed)
    }

    /// The sidebar shows Changes: Branch and PR carry `fill-2`, as a chip
    /// whose popover is open.
    private var changesShown: Bool {
        model.filesSidebarOpen && model.files.ref == row.ref && model.files.lens == .changed
    }

    /// The Branch chip's tooltip: “Show Changes ⌥⌘1”, with where a direct
    /// workspace works in front.
    private var branchTooltip: String {
        row.workspace.kind == "worktree" ? Self.changesTooltip : Self.directNote + " · " + Self.changesTooltip
    }

    static var directNote: String {
        String(localized: "direct in the project folder", comment: "Header chip tooltip and VoiceOver: a workspace that works in the project folder, without a branch of its own")
    }

    /// The dev server chip's tooltip once its port is forwarded: “10040 →
    /// localhost:52011”, the daemon's port first, as the popover reads it.
    private var forwardTooltip: String {
        guard let local = model.forwardedLocal(ref: row.ref) else { return "" }
        return PortForwards.arrow(port: row.workspace.portBase, local: local)
    }

    /// “Show Changes ⌥⌘1”.
    static var changesTooltip: String {
        String(localized: "Show Changes", comment: "Header chip tooltip: the Branch and PR chips open the files sidebar on Changes")
            + " " + (AppCommand.command(.filesLensChanged).shortcut?.display ?? "")
    }

    /// Started by: the workspace whose agent started this one (⌘[ comes back).
    private func openStarter() {
        model.jump(to: row.workspace.startedBy)
    }

    /// “Started, 3 workspaces, 1 waits for you”.
    private var startedSpoken: String {
        let n = model.startedWorkspaces(by: row.ref).count
        return [String(localized: "Started", comment: "Header chip: the workspaces this workspace's agent started"),
                String(localized: "\(n) workspaces", comment: "Header chip for VoiceOver: how many workspaces the agent started"),
                model.startedSummary(row.ref)?.components(separatedBy: " · ").dropFirst().joined(separator: ", ") ?? ""]
            .filter { !$0.isEmpty }.joined(separator: ", ")
    }

    /// A chip's words, also as a row of the “+n” popover.
    @ViewBuilder private func label(_ kind: Kind) -> some View {
        switch kind {
        case .branch:
            if let branch = branchRuns {
                // Another workspace changes the same files: the 6 pt
                // attention dot, the only colour a chip carries.
                if overlaps.isEmpty {
                    branch.text
                } else {
                    HStack(spacing: 5) {
                        branch.adding(" ·", Palette.dim).text
                        Dot(color: Palette.attention, size: Layout.smallDot)
                        Text("overlaps", comment: "Header chip: another workspace changes the same files")
                    }
                }
            }
        case .folder:
            folderRuns?.text
        case .pr:
            prLabel
        case .plan:
            planChip?.text
        case .tasks:
            tasksChip?.text
        case .run:
            if let run = runChip {
                HStack(spacing: 5) {
                    Dot(color: run.color, size: Layout.smallDot, hollow: run.hollow)
                    run.text
                }
            }
        case .subagents:
            TextRuns().adding(String(localized: "Subagents", comment: "Header chip: the subagents of the workspace"), Palette.ink)
                .adding(" " + SubagentWords.summary(subagents), Palette.dim).text
        case .started:
            TextRuns().adding(String(localized: "Started", comment: "Header chip: the workspaces this workspace's agent started"), Palette.ink)
                .adding(" " + (model.startedSummary(row.ref) ?? ""), Palette.dim).text
        case .startedBy:
            TextRuns().adding(String(localized: "Started by", comment: "Header chip: the workspace whose agent started this one"), Palette.ink)
                .adding(" " + model.title(of: row.workspace.startedBy), Palette.dim).text
        }
    }

    /// A chip's popover; `close` ends the popover it lies in (a picked
    /// subagent leaves for its focus).
    @ViewBuilder private func content(_ kind: Kind, close: @escaping () -> Void = {}) -> some View {
        switch kind {
        // Branch and PR open no popover (`more` opens Changes for them).
        case .branch, .pr, .folder, .plan: label(kind).font(.style(.meta)).padding(Space.s4)
        case .tasks: TasksPopover(entries: tasks.entries)
        case .run: RunPopover(row: row).environment(model)
        case .subagents:
            SubagentsPopover(subagents: subagents, harness: model.session.session?.harness ?? "",
                             singleKeys: model.settings.singleKeyShortcuts, active: model.session.session?.isActive == true,
                             entries: model.session.ref == row.ref ? model.session.entries : [],
                             numbers: model.session.turnFacts.mapValues(\.number), finished: model.session.history.count,
                             windowWidth: NSApp.mainWindow?.frame.width,
                             select: { model.subagentListSelection = $0 },
                             stop: { a in Task { await model.stopSubagent(a) } }) { id, seq in
                if id.isEmpty {
                    // The agent's own row: its transcript, at the step.
                    model.showSubagents = false
                    model.view = .inbox
                    model.files.showChat()
                    if let seq { model.session.reveal(seq: seq) }
                } else {
                    // The lane scrolls to the step once it opens; opening a lane drops
                    // an earlier step first.
                    model.focusSubagent(id)
                    model.laneScrollTo = seq
                }
                close()
            }
        case .started:
            StartedList(ref: row.ref, close: close).environment(model)
        case .startedBy:
            // In the “+n” list: the chip again, which opens it.
            HeaderChip(live: false, action: { close(); openStarter() }) { label(.startedBy) }.padding(Space.s3)
        }
    }

    /// “+2”: the folded chips as rows; a click shows that chip's popover in
    /// its place. `v` opens the Subagents list in the same popover when its
    /// chip folded, so there is one popover at this chip.
    private func more(_ folded: [Kind], _ facts: HeaderChipFacts) -> some View {
        let subagentsHere = folded.contains(.subagents)
        let tasksHere = folded.contains(.tasks)
        let open = Binding(get: { moreOpen || (subagentsHere && model.showSubagents) || (tasksHere && model.showTasks) },
                           set: {
                               if !$0 {
                                   moreOpen = false
                                   moreShown = nil
                                   if subagentsHere { model.showSubagents = false }
                                   if tasksHere { model.showTasks = false }
                               }
                           })
        return HeaderChip(open: open.wrappedValue, action: {
            if open.wrappedValue { open.wrappedValue = false } else { moreShown = nil; moreOpen = true }
        }) {
            Text(verbatim: "+\(folded.count)").foregroundStyle(Palette.ink)
        }
        .popover(isPresented: open, arrowEdge: .bottom) {
            let close = { open.wrappedValue = false }
            if subagentsHere && model.showSubagents {
                content(.subagents, close: close)
            } else if tasksHere && model.showTasks {
                content(.tasks, close: close)
            } else if let k = moreShown {
                content(k, close: close)
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(folded, id: \.self) { k in
                        let changes = k == .branch || k == .pr
                        HeaderChip(live: HeaderChipLook.isLive(k, facts), popup: !changes && k != .plan, action: {
                            if k == .plan {
                                close()
                                model.readPlan(ref: row.ref)
                            } else if changes {
                                close()
                                Self.openChanges(model)
                            } else {
                                moreShown = k
                            }
                        }) { label(k) }
                            .disabled(k == .folder || (k == .plan && !model.canReadPlan(row.ref)))
                    }
                }
                .padding(Space.s3)
            }
        }
        .accessibilityLabel(Text("\(folded.count) more facts", comment: "Header chips for VoiceOver: the chips folded into “+n”"))
        .accessibilityIdentifier("header.more")
    }

    // MARK: Branch

    /// The workspaces that change the same files (`status.conflicts`).
    private var overlaps: [String] {
        (model.status?.conflicts[row.ref] ?? []).map(\.with)
    }

    /// The repos the chip speaks for: git repos of the workspace.
    private var gitRepos: [WorkspaceRepo] { row.workspace.repos.filter(\.isGit) }

    /// “sulky/round-tax ↑3 · +36 −7”; your own checkout (`main`, which
    /// behaves like direct) just “main” (the tooltip and VoiceOver say it
    /// works directly in the project folder); “· shared with …”.
    private var branchRuns: TextRuns? {
        guard let first = gitRepos.first(where: { !$0.branch.isEmpty }) ?? gitRepos.first else { return nil }
        var runs = TextRuns()
        runs.add(first.branch.isEmpty ? "–" : first.branch, Palette.ink, font: .style(.code).weight(.regular))
        let ahead = gitRepos.reduce(0) { $0 + $1.ahead }
        let added = gitRepos.reduce(0) { $0 + $1.added }
        let deleted = gitRepos.reduce(0) { $0 + $1.deleted }
        if ahead > 0 || added > 0 || deleted > 0 {
            runs.add(" ", Palette.dim)
            Accessory.add(.git(ahead: ahead, added: added, deleted: deleted), to: &runs)
        }
        // A workspace an agent started from its own branch (base “parent”).
        if !row.workspace.startedBy.isEmpty, !first.base.isEmpty,
           model.row(for: row.workspace.startedBy)?.workspace.repos.contains(where: { $0.isGit && $0.branch == first.base }) == true {
            runs.add(" · " + String(localized: "from", comment: "Header chip: the branch a started workspace branched from") + " ", Palette.dim)
            runs.add(first.base, Palette.dim, font: .style(.code).weight(.regular))
        }
        if gitRepos.count > 1 {
            runs.add(" · " + String(localized: "\(gitRepos.count) repos", comment: "Header chip: a workspace over several repos"), Palette.dim)
        }
        let shared = (row.session?.sharedWith ?? []).map { model.sharerName($0) }
        if !shared.isEmpty {
            runs.add(" · " + String(localized: "shared with \(shared.formatted(.list(type: .and)))", comment: "Header chip: other workspaces work in the same folder"), Palette.dim)
        }
        return runs
    }

    /// “direct · shared with …” for a direct workspace without git that
    /// shares the project folder.
    private var folderRuns: TextRuns? {
        let shared = (row.session?.sharedWith ?? []).map { model.sharerName($0) }
        guard row.workspace.kind != "worktree", !shared.isEmpty else { return nil }
        return TextRuns().adding(String(localized: "direct", comment: "Header chip: a workspace in the project folder, without a branch of its own"), Palette.ink)
            .adding(" · " + String(localized: "shared with \(shared.formatted(.list(type: .and)))", comment: "Header chip: other workspaces work in the same folder"), Palette.dim)
    }

    private var branchSpoken: String {
        let first = gitRepos.first
        return [String(localized: "Branch", comment: "Header chip for VoiceOver"), first?.branch ?? "",
                row.workspace.kind == "worktree" ? "" : Self.directNote,
                (first?.ahead ?? 0) > 0 ? String(localized: "\(first?.ahead ?? 0) ahead", comment: "Header chip for VoiceOver") : "",
                (first?.added ?? 0) > 0 ? String(localized: "\(first?.added ?? 0) added", comment: "Header chip for VoiceOver") : "",
                (first?.deleted ?? 0) > 0 ? String(localized: "\(first?.deleted ?? 0) removed", comment: "Header chip for VoiceOver") : "",
                overlaps.isEmpty ? "" : String(localized: "overlaps with \(overlaps.map { model.title(of: $0) }.formatted(.list(type: .and)))", comment: "Header chip for VoiceOver: other workspaces change the same files")]
            .filter { !$0.isEmpty }.joined(separator: ", ")
    }

    // MARK: PR

    /// “PR #57 draft”, “PR #57 open”, “PR #54 merged”, “PR proposed”.
    private var prLabel: Text? {
        if let r = row.workspace.repos.first(where: { $0.prNumber > 0 && ($0.prState == "open" || $0.prState == "draft") })
            ?? row.workspace.repos.first(where: { $0.prNumber > 0 }) {
            return TextRuns().adding(ForgeKind.label(r), Palette.ink).adding(" " + PullRequestWords.state(r), Palette.dim).text
        }
        if row.proposal != nil || model.proposal(for: row.ref) != nil {
            return TextRuns().adding(String(localized: "PR", comment: "Header chip: a pull request"), Palette.ink)
                .adding(" " + String(localized: "proposed", comment: "Header chip: the agent proposed a pull request"), Palette.dim).text
        }
        return nil
    }

    // MARK: Plan

    /// “Plan 14:01” for a plan nobody was asked about, “Plan to approve”
    /// while its Approve Plan card is open, “Plan approved 11:18”, “Plan
    /// sent back 11:20”, “Plan closed 11:20”: “Plan” in `ink`, the rest in
    /// `dim`. Only for a workspace with a plan to read (not OpenCode, which
    /// delivers none).
    private var planChip: (text: Text, spoken: String, state: PlanReader.Chip)? {
        guard let s = row.session, let plan = PlanReader.plan(of: s) else { return nil }
        let open = row.approvals.contains { $0.isOpen && $0.toolKind == "switch_mode" }
        func time(_ at: Int) -> String { clockTime(unixSeconds: at / 1000) }
        let state = PlanReader.chip(for: plan, approvalOpen: open)
        let words: String
        var spoken: String?
        switch state {
        case .toApprove: words = String(localized: "Plan to approve", comment: "Header chip: the plan waits for your approval")
        case .approved(let at): words = String(localized: "Plan approved \(time(at))", comment: "Header chip: the plan was approved at a time")
        case .sentBack(let at): words = String(localized: "Plan sent back \(time(at))", comment: "Header chip: the plan was sent back at a time")
        case .closed(let at): words = String(localized: "Plan closed \(time(at))", comment: "Header chip: the plan's request ended without an answer at a time")
        case .written(let at):
            words = String(localized: "Plan \(time(at))", comment: "Header chip: a plan nobody was asked about, written at a time")
            spoken = String(localized: "Plan written \(time(at))", comment: "Header chip for VoiceOver: a plan nobody was asked about, written at a time")
        }
        // The first word in ink, the rest in dim.
        var runs = TextRuns()
        if let r = words.firstIndex(of: " ") {
            runs.add(String(words[..<r]), Palette.ink)
            runs.add(String(words[r...]), Palette.dim)
        } else {
            runs.add(words, Palette.ink)
        }
        return (runs.text, spoken ?? words, state)
    }

    /// “Read Plan ⌃⌘P”.
    static var planTooltip: String {
        String(localized: "Read Plan", comment: "Approve plan card, row menu and plan line: open the plan in its own window")
            + " " + (AppCommand.command(.readPlan).shortcut?.display ?? "")
    }

    // MARK: Tasks

    /// The agent's checklist (`Session.plan`), which stays after the turn.
    private var tasks: TaskProgress { model.tasks(of: row.ref) }

    /// “Tasks 6/10”, “Tasks 10/10 done”: “Tasks” in `ink`, the rest in
    /// `dim`; only while the agent reported a checklist.
    private var tasksChip: (text: Text, spoken: String)? {
        let progress = tasks
        guard progress.total > 0 else { return nil }
        let runs = TextRuns().adding(TaskWords.title, Palette.ink).adding(" " + TaskWords.chipCount(progress), Palette.dim)
        return (runs.text, TaskWords.spoken(progress))
    }

    // MARK: Run

    private struct RunChip {
        let text: Text
        let color: Color
        let hollow: Bool
        let look: HeaderChipRun
        let spoken: String
    }

    /// “run :10040” (green), “run :10040 exited 1” (red), “run :10040”
    /// (ring, stopped; VoiceOver says so). It shows while a run terminal exists, when the
    /// project has a run script, and whenever the workspace has a port, so
    /// the port stays in sight before the first start.
    private var runChip: RunChip? {
        let run = row.terminals.first { $0.name == "run" }
        let portBase = row.workspace.portBase
        let label = TextRuns().adding("run", Palette.ink).adding(portBase > 0 ? " :" + String(portBase) : "", Palette.dim)
        // VoiceOver hears the port only when there is one.
        func spoken(_ words: String) -> String {
            portBase > 0 ? String(localized: "Dev server \(words), port \(String(portBase))", comment: "Header chip for VoiceOver: the dev server's state and port")
                : String(localized: "Dev server \(words)", comment: "Header chip for VoiceOver")
        }
        if let run, run.running {
            return RunChip(text: label.text, color: Palette.ok, hollow: false, look: .running,
                           spoken: spoken(String(localized: "running", comment: "Header chip for VoiceOver: the dev server runs")))
        }
        if let run, let code = run.exitCode, code != 0 {
            let words = String(localized: "exited \(code)", comment: "Header chip: the dev server ended with an error")
            return RunChip(text: label.adding(" " + words, Palette.dim).text, color: Palette.red, hollow: false, look: .failed, spoken: spoken(words))
        }
        let configured = !(model.projectConfigs[row.project.id]?.run ?? "").isEmpty
        guard run != nil || configured || portBase > 0 else { return nil }
        let words = String(localized: "stopped", comment: "Header chip: the dev server does not run")
        return RunChip(text: label.text, color: Palette.gray, hollow: true, look: .stopped, spoken: spoken(words))
    }
}

/// The shim note at the row's trailing edge: “shim 0.3.0 is old · Reclaim to
/// update”. The link runs Reclaim (⇧⌘R) and is disabled where that is.
struct ShimNote: View {
    @Environment(AppModel.self) private var model
    let old: String
    @State private var hovering = false

    var body: some View {
        let reclaim = AppCommand.command(.reclaim)
        let enabled = reclaim.isEnabled(model)
        HStack(spacing: 0) {
            Text("shim \(old) is old", comment: "Header row: the session runs on an older shim than the daemon")
            Text(verbatim: " · ")
            Button { reclaim.perform(model) } label: {
                Text("Reclaim to update", comment: "Header row: the link after the old-shim note, runs Reclaim")
                    .foregroundStyle(hovering && enabled ? Palette.ink : Palette.dim)
                    .underline(color: hovering && enabled ? Palette.ink : Palette.lineStrong)
            }
            .buttonStyle(.plain)
            .disabled(!enabled)
            .onHover { hovering = $0 }
            .pointerStyle(enabled ? .link : nil)
            .help(Text(verbatim: reclaim.tooltip))
            .accessibilityIdentifier("header.reclaim")
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .lineLimit(1)
        .fixedSize()
    }
}

/// A popover that takes the keyboard when it opens. A popover whose content
/// focuses nothing leaves its window without a key view, and Esc then goes
/// to the main window instead of closing the popover.
struct PopoverTakesKeys: ViewModifier {
    var enabled = true
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        if enabled {
            content
                .focusable()
                .focused($focused)
                .focusEffectDisabled()
                .onAppear { focused = true }
        } else {
            content
        }
    }
}

extension View {
    /// See `PopoverTakesKeys`; `false` where something inside takes the focus itself.
    func popoverTakesKeys(_ enabled: Bool = true) -> some View { modifier(PopoverTakesKeys(enabled: enabled)) }
}

/// A chip's popover: 330 pt of key–value rows.
private struct ChipPopover<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) { content() }
            .font(.style(.body))
            .foregroundStyle(Palette.ink)
            .padding(.horizontal, Space.s4)
            .padding(.vertical, 14)
            .frame(width: 330, alignment: .leading)
            .popoverTakesKeys()
    }
}

/// A row of small buttons at a popover's foot, each with its shortcut.
private struct PopoverButton: View {
    let title: Text
    var shortcut = ""
    var enabled = true
    /// The tooltip, here for why it is off.
    var help: Text? = nil
    let action: () -> Void

    var body: some View {
        if let help { button.help(help) } else { button }
    }

    private var button: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                title
                if !shortcut.isEmpty { Text(verbatim: shortcut).foregroundStyle(Palette.dim) }
            }
        }
        .controlSize(.small)
        .disabled(!enabled)
    }
}

/// Words for a pull request on the PR chip.
enum PullRequestWords {
    /// The chip shows the pull request state. The Changes lens lists its checks.
    static func state(_ r: WorkspaceRepo) -> String {
        prStateWord(r.prState)
    }
}

/// The Run chip's popover: the dev server's command and port,
/// Stop and Restart or Start, the page in the browser.
struct RunPopover: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let run = row.terminals.first { $0.name == "run" }
        ChipPopover {
            InspectorHead(title: String(localized: "Dev server", comment: "Inspector section"))
                .padding(.bottom, -Space.s2)
            VStack(alignment: .leading, spacing: 0) {
                KeyValue(key: LocalizedStringResource("Command", comment: "Header chip popover: the dev server's command")) {
                    if let run, !run.command.isEmpty {
                        Text(verbatim: run.command.joined(separator: " ")).font(.style(.code)).truncationMode(.middle)
                    } else {
                        Text("not started", comment: "Inspector: dev server").foregroundStyle(Palette.dim)
                    }
                }
                if row.workspace.portBase > 0 {
                    KeyValue(key: LocalizedStringResource("Port", comment: "Inspector: dev server")) {
                        // Host port first, as the chip's tooltip says it.
                        if let local = model.forwardedLocal(ref: row.ref) {
                            Text(verbatim: ":\(PortForwards.arrow(port: row.workspace.portBase, local: local))").font(.style(.code))
                        } else {
                            Text(verbatim: ":\(String(row.workspace.portBase))").font(.style(.code))
                        }
                    }
                }
                if let run, !run.running, let code = run.exitCode {
                    KeyValue(key: LocalizedStringResource("Exit code", comment: "Header chip popover: how the dev server ended")) {
                        Text(verbatim: String(code)).foregroundStyle(code == 0 ? Palette.dim : Palette.red)
                    }
                }
            }
            .textSelection(.enabled)
            HStack(spacing: 6) {
                if run?.running == true {
                    PopoverButton(title: Text("Stop", comment: "Inspector: dev server")) { runScript(stop: true) }
                    PopoverButton(title: Text("Restart", comment: "Inspector: dev server")) { runScript(restart: true) }
                } else {
                    // Without a run script there is nothing to start (a port alone).
                    let script = model.projectConfigs[row.project.id].map { !$0.run.isEmpty } ?? true
                    PopoverButton(title: Text("Start", comment: "Inspector: dev server"), shortcut: AppCommand.command(.toggleDevServer).shortcut?.display ?? "",
                                  enabled: script || run != nil) { runScript() }
                }
                if run?.running == true, row.workspace.portBase > 0 {
                    // localhost is this Mac: a dev server on another machine
                    // is reached through a forward of the app's ssh
                    // connection (board 523).
                    let can = model.canOpenDevServer
                    PopoverButton(title: Text("Open in Browser", comment: "Header chip popover"), enabled: can,
                                  help: can ? nil : Text("The dev server runs on \(model.portsHost); its ports can go through the app's own ssh connection only", comment: "Header chip popover: Open in Browser is off with a daemon on another machine and no ssh connection of the app's")) {
                        Task { await model.openDevServer(ref: row.ref) }
                    }
                }
            }
            if run?.running == true, row.workspace.portBase > 0, !model.filesAreLocal, model.canOpenDevServer {
                forwardNote
            }
        }
    }

    /// With a daemon elsewhere: what Open in Browser does, and once it did,
    /// where the port is.
    @ViewBuilder private var forwardNote: some View {
        let base = row.workspace.portBase
        if let local = model.forwardedLocal(ref: row.ref) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Dot(color: Palette.ok, size: Layout.smallDot)
                Text("forwarding \(String(base)) from \(model.portsHost) to localhost:\(String(local)) · until you disconnect", comment: "Dev server popover: the port is forwarded to this Mac")
            }
            .font(.style(.meta)).foregroundStyle(Palette.ink)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("run.forwarded")
        } else {
            Text("Open in Browser forwards port \(String(base)) from \(model.portsHost) to localhost on this Mac, for as long as the connection lasts.", comment: "Dev server popover: what Open in Browser does with a daemon on another machine")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func runScript(stop: Bool = false, restart: Bool = false) {
        Task {
            await model.perform(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: row.ref, stop: stop, restart: restart),
                                done: stop ? String(localized: "dev server stopped", comment: "Result line") : String(localized: "dev server started", comment: "Result line"))
        }
    }
}

/// Words for subagents (SubagentList README): status, the chip's summary.
enum SubagentWords {
    /// “2 · 1 running”, “3 · 1 waits for you”.
    static func summary(_ list: [Subagent]) -> String {
        var parts = [String(list.count)]
        let waits = list.filter { $0.status == SubagentStatus.waits }.count
        let running = list.filter { $0.status == SubagentStatus.running }.count
        if waits > 0 { parts.append(String(localized: "\(waits) waits for you", comment: "Header chip: subagents that wait for an answer")) }
        if running > 0 { parts.append(String(localized: "\(running) running", comment: "Header chip: subagents that run")) }
        return parts.joined(separator: " · ")
    }

    static func status(_ s: String) -> String {
        switch s {
        case SubagentStatus.running: String(localized: "running", comment: "Subagent status")
        case SubagentStatus.waits: String(localized: "waits for you", comment: "Subagent status")
        case SubagentStatus.done: String(localized: "done", comment: "Subagent status")
        case SubagentStatus.failed: String(localized: "failed", comment: "Subagent status")
        case SubagentStatus.cancelled: String(localized: "cancelled", comment: "Subagent status")
        default: String(localized: "unknown", comment: "Subagent status: the harness never said it ended")
        }
    }

    /// Running green, waiting `signal`, failed red; the rest a hollow ring.
    static func dot(_ s: String) -> (Color, Bool) {
        switch s {
        case SubagentStatus.running: (Palette.ok, false)
        case SubagentStatus.waits: (Palette.attention, false)
        case SubagentStatus.failed: (Palette.red, false)
        default: (Palette.gray, true)
        }
    }

    /// The popover's order: top-level runs newest first, each followed by
    /// the runs it started (by `parent`), again newest first, at any depth.
    /// A run whose parent is not in the list counts as top level; a cycle
    /// in `parent` cannot hide or repeat a run.
    static func ordered(_ list: [Subagent]) -> [Subagent] { SubagentTree.newestFirst(list) }

    /// The head's words (SubagentHead): “running 2m · 9 tools · 3 files”,
    /// “done · 4m 12s · 14 tools”, “unknown · started 6m ago · 3 tools”.
    static func headline(_ a: Subagent, now: Date = AppClock.now) -> String {
        headline(status: a.status, startedAt: a.startedAt, endedAt: a.endedAt, tools: a.tools, files: a.files.count, now: now)
    }

    static func headline(status: String, startedAt: Int, endedAt: Int, tools: Int, files: Int, now: Date = AppClock.now) -> String {
        let d = elapsed(startedAt: startedAt, endedAt: endedAt, now: now)
        var parts = [state(status, d)]
        parts.append(tools == 1 ? String(localized: "1 tool", comment: "Subagent: one tool call it made") : String(localized: "\(tools) tools", comment: "Subagent: tool calls it made"))
        if files > 0 {
            parts.append(files == 1 ? String(localized: "1 file", comment: "Subagent: one file it changed") : String(localized: "\(files) files", comment: "Subagent: files it changed"))
        }
        return parts.joined(separator: " · ")
    }

    /// The status word with its time: “running 2m”, “done · 4m 12s”.
    static func state(_ status: String, _ d: String) -> String {
        guard !d.isEmpty else { return self.status(status) }
        switch status {
        case SubagentStatus.running: return String(localized: "running \(d)", comment: "Subagent: running for a while")
        case SubagentStatus.waits: return String(localized: "waits for you · \(d)", comment: "Subagent: waits for an answer, running for a while")
        case SubagentStatus.done: return String(localized: "done · \(d)", comment: "Subagent: done after a while")
        case SubagentStatus.failed: return String(localized: "failed · \(d)", comment: "Subagent: failed after a while")
        case SubagentStatus.cancelled: return String(localized: "cancelled · \(d)", comment: "Subagent: cancelled after a while")
        default: return String(localized: "unknown · started \(d) ago", comment: "Subagent: the harness never said it ended")
        }
    }

    /// Tokens only where the harness reported them for this subagent.
    static func tokens(_ a: Subagent) -> String? {
        guard let t = a.tokens else { return nil }
        let n = t.totalTokens > 0 ? t.totalTokens : t.inputTokens + t.outputTokens + t.cachedReadTokens + t.cachedWriteTokens
        guard n > 0 else { return nil }
        return String(localized: "\(ContextFill.tokens(n)) tokens", comment: "Subagent: tokens the harness reported for it")
    }

    /// The tree's rows in `ordered`'s order, without the subagents under
    /// a folded one.
    static func visible(_ list: [Subagent], folded: Set<String>) -> [Subagent] { SubagentTree.visible(list, folded: folded) }

    /// How long it ran, or runs for: “2m”.
    static func duration(_ a: Subagent, now: Date = AppClock.now) -> String {
        elapsed(startedAt: a.startedAt, endedAt: a.endedAt, now: now)
    }

    /// From the start to the end, or to now while it runs; empty without
    /// a start.
    private static func elapsed(startedAt: Int, endedAt: Int, now: Date) -> String {
        guard startedAt > 0 else { return "" }
        let end = endedAt > 0 ? endedAt : Int(now.timeIntervalSince1970 * 1000)
        return compactDuration(max(0, end - startedAt) / 1000)
    }
}

/// The Subagents chip's popover (SubagentList, `v`, Workspace › Show
/// Subagents): every subagent of the session as a tree, nested under the
/// one that started it, with its status, time, tools and files and the
/// model when the harness says it; or one turn as a timeline
/// (SubagentTimeline). The capsule or `L` switches, and the
/// choice stays. ↑↓ move, ↩ or a click opens it in its lane, → ← fold a
/// level (in the list), Space shows its Quick Look, `x` or Stop Subagent (⇧⌘.) stops the selected one
/// while the harness can stop it alone, Esc closes.
struct SubagentsPopover: View {
    let subagents: [Subagent]
    var harness = ""
    /// Settings › Keyboard › single keys: `x` stops and `L` switches only
    /// with them on.
    var singleKeys = true
    /// The agent's session is active: only then can a subagent be stopped.
    var active = true
    /// The loaded transcript, for the timeline's turns, ticks and asks.
    var entries: [Entry] = []
    /// The turns' numbers by the seq of their turn end (`turnFacts`), and
    /// how many turns the session finished: the running one is the next.
    var numbers: [Int: Int] = [:]
    var finished = 0
    /// The main window's width: the timeline is about 880 pt, never wider
    /// than the window.
    var windowWidth: CGFloat? = nil
    /// The selected row, for Workspace › Stop Subagent (nil once closed).
    var select: (String?) -> Void = { _ in }
    /// Stops a subagent; nil: no Stop (the gallery's still list).
    var stop: ((Subagent) -> Void)? = nil
    /// Opens a subagent (in its lane, at the entry's seq when a tick was
    /// clicked) or, for "", the agent's own transcript.
    var open: (String, Int?) -> Void = { _, _ in }
    /// The gallery's view and tooltip, whatever is stored.
    var staged: SubagentsView? = nil
    var stagedHover: SubagentTimeline.Hover? = nil
    @AppStorage(SubagentsView.key) private var stored = SubagentsView.list.rawValue
    @State private var selected: String?
    @State private var folded: Set<String> = []
    /// The turn the timeline shows, by its start; nil: the newest.
    @State private var turnStart: Int?
    /// Space on the selected subagent: its Quick Look.
    @State private var quickLook = false
    @FocusState private var focused: Bool

    private var mode: SubagentsView { staged ?? SubagentsView(rawValue: stored) ?? .list }

    var body: some View {
        let shown = mode == .timeline ? timeline(now: AppClock.now) : nil
        // The timeline moves on each second while its turn runs.
        TimelineView(.periodic(from: .now, by: shown?.choice.running == true ? 1 : 3600)) { _ in
            content(shown == nil ? nil : timeline(now: AppClock.now))
        }
        .font(.style(.body))
        .foregroundStyle(Palette.ink)
        .padding(.horizontal, Space.s4)
        .padding(.vertical, 14)
        .frame(width: mode == .timeline ? timelineWidth + 2 * Space.s4 : 680, alignment: .leading)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onAppear {
            focused = true
            if selected == nil { selected = firstRow(mode) }
        }
        .onChange(of: selected, initial: true) { select(selected?.isEmpty == false ? selected : nil) }
        .onChange(of: mode) { _, m in
            if !rowIDs(m).contains(selected ?? "-") { selected = firstRow(m) }
        }
        .onDisappear { select(nil) }
        // `x` on the focused row stops it (Deny elsewhere): the list has
        // no text field, so nothing is being typed here.
        .onKeyPress(characters: CharacterSet(charactersIn: "x"), phases: .down) { press in
            guard singleKeys, press.modifiers.intersection([.command, .option, .control, .shift]).isEmpty,
                  let a = stoppable, let stop else { return .ignored }
            stop(a)
            return .handled
        }
        .onKeyPress(characters: CharacterSet(charactersIn: "lL"), phases: .down) { press in
            guard singleKeys, press.modifiers.intersection([.command, .option, .control]).isEmpty else { return .ignored }
            setMode(mode.other)
            return .handled
        }
        .onKeyPress(.downArrow) { move(1, rowIDs(mode)); return .handled }
        .onKeyPress(.upArrow) { move(-1, rowIDs(mode)); return .handled }
        .onKeyPress(.return) {
            guard let id = selected else { return .ignored }
            open(id, nil)
            return .handled
        }
        .onKeyPress(.space) {
            guard let id = selected, !id.isEmpty else { return .ignored }
            quickLook.toggle()
            return .handled
        }
        .subagentQuickLook(id: selected ?? "", isPresented: $quickLook)
        .onKeyPress(.rightArrow) {
            guard mode == .list else { return .ignored }
            if let id = selected { folded.remove(id) }
            return .handled
        }
        .onKeyPress(.leftArrow) {
            guard mode == .list else { return .ignored }
            guard let id = selected else { return .handled }
            if subagents.contains(where: { $0.parent == id }), !folded.contains(id) {
                folded.insert(id)
            } else if let parent = subagents.first(where: { $0.id == id })?.parent,
                      SubagentWords.visible(subagents, folded: folded).contains(where: { $0.id == parent }) {
                selected = parent
            }
            return .handled
        }
    }

    @ViewBuilder private func content(_ shown: ShownTurn?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            topLine(shown)
            if mode == .list {
                list
            } else if let shown {
                ScrollView {
                    SubagentTimeline(layout: shown.layout, number: shown.choice.number, running: shown.choice.running,
                                     width: timelineWidth, selected: $selected, open: open, hover: stagedHover)
                }
                .frame(maxHeight: 420)
                .fixedSize(horizontal: false, vertical: true)
            } else {
                Text("The loaded transcript shows no turn yet", comment: "Subagent timeline: no prompt of the agent's in the loaded transcript")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.vertical, Space.s3)
            }
            Rectangle().fill(Palette.line).frame(height: 0.5).padding(.vertical, Space.s2)
            if mode == .list { listFoot } else { timelineFoot }
        }
    }

    /// “Subagents”, the capsule List | Timeline, and in the timeline its
    /// turn: “turn 4 · 2m 48s so far”, a menu when earlier turns had
    /// subagents too.
    private func topLine(_ shown: ShownTurn?) -> some View {
        HStack(spacing: Space.s3) {
            Text("Subagents", comment: "Header chip: the subagents of the workspace")
                .font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: Space.s2)
            SubagentsViewCapsule(view: mode) { setMode($0) }
            if let shown {
                let words = SubagentTimelineWords.head(shown.choice, duration: shown.layout.duration)
                if shown.choices.count > 1 {
                    Menu {
                        ForEach(shown.choices) { c in
                            Button {
                                turnStart = c.id == shown.choices.first?.id ? nil : c.id
                            } label: {
                                Text(verbatim: SubagentTimelineWords.head(c, duration: Self.duration(c, now: AppClock.now)))
                            }
                        }
                    } label: {
                        Text(verbatim: words).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                    }
                    .menuStyle(.borderlessButton)
                    .fixedSize()
                    .help(Text("Earlier turns", comment: "Subagent timeline: tooltip of the turn menu"))
                    .accessibilityIdentifier("subagents.turn")
                } else {
                    Text(verbatim: words).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
                }
            }
        }
        .padding(.bottom, Space.s3)
    }

    // MARK: List

    private var list: some View {
        let rows = SubagentWords.visible(subagents, folded: folded)
        return ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 12) {
                    Color.clear.frame(width: 7, height: 1)
                    head(String(localized: "Task", comment: "Subagent list: column")).frame(maxWidth: .infinity, alignment: .leading)
                    head(String(localized: "Status", comment: "Subagent list: column")).frame(width: Col.status, alignment: .leading)
                    head(String(localized: "Time", comment: "Subagent list: column")).frame(width: Col.time, alignment: .trailing)
                    head(String(localized: "Tools · files", comment: "Subagent list: column")).frame(width: Col.counts, alignment: .trailing)
                    head(String(localized: "Model", comment: "Subagent list: column")).frame(width: Col.model, alignment: .trailing)
                }
                .padding(.horizontal, Space.s2)
                .padding(.bottom, Space.s1)
                ForEach(rows, id: \.id) { a in row(a, hasChildren: subagents.contains { $0.parent == a.id }) }
            }
        }
        .frame(maxHeight: 360)
        .fixedSize(horizontal: false, vertical: true)
    }

    private var listFoot: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !foot.isEmpty { Text(verbatim: foot).fixedSize(horizontal: false, vertical: true) }
            HStack(spacing: Space.s3) {
                if stoppable != nil, singleKeys {
                    Text("↩ opens · space Quick Look · → ← fold · L timeline · x stops · esc closes", comment: "Subagent list: its keys, the selected one can be stopped; L shows the timeline").fixedSize()
                } else if singleKeys {
                    Text("↩ opens · space Quick Look · → ← fold · L timeline · esc closes", comment: "Subagent list: its keys; L shows the timeline").fixedSize()
                } else {
                    Text("↩ opens · space Quick Look · → ← fold · esc closes", comment: "Subagent list: its keys").fixedSize()
                }
                Spacer(minLength: 0)
                stopButton
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
    }

    // MARK: Timeline

    /// The legend and the keys on one line, the legend above the keys
    /// where they do not fit.
    private var timelineFoot: some View {
        let keys = timelineKeys
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: Space.s3) {
                legend
                Spacer(minLength: Space.s3)
                keys.fixedSize()
                stopButton
            }
            VStack(alignment: .leading, spacing: 6) {
                legend
                HStack(spacing: Space.s3) {
                    keys.fixedSize()
                    Spacer(minLength: 0)
                    stopButton
                }
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
    }

    private var legend: some View {
        HStack(spacing: 14) {
            Text("bar: from start to end", comment: "Subagent timeline legend: what a bar shows")
            Text("tick: a tool call · ink: an edit", comment: "Subagent timeline legend: what the ticks show, an edit's in ink")
            HStack(spacing: 4) {
                Diamond().fill(Palette.stateApproval).frame(width: 8, height: 8)
                Text(verbatim: SubagentWords.status(SubagentStatus.waits))
            }
            Text("dashed: quiet", comment: "Subagent timeline legend: a dashed line, the subagent has said nothing for a minute")
        }
        .lineLimit(1)
        .fixedSize()
        .accessibilityElement(children: .combine)
    }

    private var timelineKeys: Text {
        if singleKeys, stoppable != nil {
            return Text("↑↓ rows · ↩ opens in a lane · space Quick Look · L list · x stops · esc closes", comment: "Subagent timeline: its keys, the selected one can be stopped; L shows the list")
        }
        if singleKeys {
            return Text("↑↓ rows · ↩ opens in a lane · space Quick Look · L list · esc closes", comment: "Subagent timeline: its keys; L shows the list")
        }
        return Text("↑↓ rows · ↩ opens in a lane · space Quick Look · esc closes", comment: "Subagent timeline: its keys without single keys")
    }

    /// The turn the timeline shows, the turns it can show, and its rows.
    struct ShownTurn {
        let choices: [TimelineTurnChoice]
        let choice: TimelineTurnChoice
        let layout: TimelineLayout
    }

    private func timeline(now: Date) -> ShownTurn? {
        let choices = SubagentTimelineWords.choices(subagents: subagents, entries: entries, numbers: numbers, finished: finished)
        guard let choice = choices.first(where: { $0.id == turnStart }) ?? choices.first else { return nil }
        let layout = TimelineLayout.make(subagents: subagents, entries: entries, turnStartMs: choice.turn.startMs,
                                         turnEndMs: choice.turn.endMs, nowMs: Int(now.timeIntervalSince1970 * 1000))
        return ShownTurn(choices: choices, choice: choice, layout: layout)
    }

    /// A turn's length in seconds: to its end, or to now while it runs.
    static func duration(_ c: TimelineTurnChoice, now: Date) -> Double {
        max(1, Double((c.turn.endMs ?? Int(now.timeIntervalSince1970 * 1000)) - c.turn.startMs) / 1000)
    }

    /// About 880 pt, never wider than the window allows.
    private var timelineWidth: CGFloat {
        min(880, max(640, (windowWidth ?? 960) - 80)) - 2 * Space.s4
    }

    // MARK: Selection and keys

    private func setMode(_ m: SubagentsView) {
        stored = m.rawValue
    }

    /// The rows ↑↓ walk: the list's visible ones, or the timeline's (the
    /// agent's own is "").
    private func rowIDs(_ m: SubagentsView) -> [String] {
        m == .list ? SubagentWords.visible(subagents, folded: folded).map(\.id) : (timeline(now: AppClock.now)?.layout.rows.map(\.id) ?? [])
    }

    /// The first subagent's row; the agent's when the turn has none.
    private func firstRow(_ m: SubagentsView) -> String? {
        let ids = rowIDs(m)
        return ids.first { !$0.isEmpty } ?? ids.first
    }

    /// The selected subagent when it can be stopped now: the agent runs
    /// and the harness can stop this one alone.
    private var stoppable: Subagent? {
        guard stop != nil, active, let id = selected, let a = subagents.first(where: { $0.id == id }), AppModel.canStop(a) else { return nil }
        return a
    }

    /// Absent, not disabled, where the harness cannot stop one subagent
    /// alone or it ended.
    @ViewBuilder private var stopButton: some View {
        if let a = stoppable, let stop {
            Button { stop(a) } label: {
                HStack(spacing: 6) {
                    Text("Stop Subagent", comment: "Button: stop the selected subagent; the turn goes on")
                    Text(verbatim: AppCommand.command(.stopSubagent).shortcut?.display ?? "").opacity(0.6)
                }
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .help(Text("Stops only this subagent – the turn goes on and the agent answers the stop", comment: "Stop Subagent: tooltip"))
            .accessibilityIdentifier("subagents.stop")
        }
    }

    /// Column widths: the task takes what is left.
    private enum Col {
        static let status: CGFloat = 100
        static let time: CGFloat = 40
        static let counts: CGFloat = 96
        static let model: CGFloat = 90
    }

    private func head(_ s: String) -> some View {
        Text(verbatim: s).font(.style(.section)).foregroundStyle(Palette.dim).lineLimit(1)
    }

    private func move(_ by: Int, _ rows: [String]) {
        guard !rows.isEmpty else { return }
        let i = rows.firstIndex { $0 == selected } ?? (by > 0 ? -1 : rows.count)
        selected = rows[max(0, min(rows.count - 1, i + by))]
    }

    private func row(_ a: Subagent, hasChildren: Bool) -> some View {
        let (color, hollow) = SubagentWords.dot(a.status)
        let task = a.task.isEmpty ? (a.type.isEmpty ? String(localized: "Subagent", comment: "Subagent without a task") : a.type) : a.task
        let counts = "\(a.tools) · \(a.files.count)"
        let model = [a.modelName.isEmpty ? a.model : a.modelName, SubagentWords.tokens(a) ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
        let on = selected == a.id
        return HStack(spacing: 12) {
            Dot(color: color, size: Layout.dot, hollow: hollow).frame(width: 7)
            HStack(spacing: 4) {
                if hasChildren {
                    Image(systemName: folded.contains(a.id) ? "chevron.right" : "chevron.down")
                        .font(.system(size: 9)).foregroundStyle(Palette.dim)
                        .onTapGesture { if folded.contains(a.id) { folded.remove(a.id) } else { folded.insert(a.id) } }
                }
                Text(verbatim: task).lineLimit(1).truncationMode(.tail)
            }
            .padding(.leading, CGFloat(max(0, min(a.depth, 4) - 1)) * 16)
            .frame(maxWidth: .infinity, alignment: .leading)
            Text(verbatim: SubagentWords.status(a.status)).font(.style(.meta)).foregroundStyle(Palette.ink)
                .lineLimit(1).frame(width: Col.status, alignment: .leading)
            Text(verbatim: SubagentWords.duration(a)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                .lineLimit(1).frame(width: Col.time, alignment: .trailing)
            Text(verbatim: counts).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                .lineLimit(1).frame(width: Col.counts, alignment: .trailing)
            Text(verbatim: model.isEmpty ? "–" : model).font(.style(.meta)).foregroundStyle(Palette.dim)
                .lineLimit(1).truncationMode(.tail).frame(width: Col.model, alignment: .trailing)
        }
        .padding(.horizontal, Space.s2)
        .frame(minHeight: 26)
        .background(on ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .onTapGesture { selected = a.id; open(a.id, nil) }
        .help(Text(verbatim: a.prompt.isEmpty ? task : a.prompt))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [task, SubagentWords.status(a.status), SubagentWords.duration(a),
                                            String(localized: "\(a.tools) tools", comment: "Subagent: tool calls it made"),
                                            String(localized: "\(a.files.count) files", comment: "Subagent: files it changed"), a.modelName.isEmpty ? a.model : a.modelName,
                                            String(localized: "level \(a.depth)", comment: "Subagent list: VoiceOver, how deep a subagent is nested")]
                                            .filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityAddTraits(on ? [.isSelected, .isButton] : .isButton)
        .accessibilityAction { open(a.id, nil) }
    }

    /// Honest numbers (SubagentList README): no tokens, no cost, unless
    /// every subagent's were reported.
    private var foot: String {
        if !subagents.isEmpty, subagents.allSatisfy({ SubagentWords.tokens($0) != nil }) { return "" }
        if harness == "codex" {
            return String(localized: "Codex reports each subagent's context, not its tokens", comment: "Subagent list: foot")
        }
        let name = harnessName(harness.isEmpty ? "claude" : harness)
        return String(localized: "Tokens and cost are not reported per subagent by \(name)", comment: "Subagent list: foot")
    }
}

/// The legend's ◆: where a subagent waits for you.
nonisolated struct Diamond: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: r.midX, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.midY))
        p.addLine(to: CGPoint(x: r.midX, y: r.maxY))
        p.addLine(to: CGPoint(x: r.minX, y: r.midY))
        p.closeSubpath()
        return p
    }
}
