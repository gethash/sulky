import SulkyKit
import SwiftUI

/// The Board (⌘2): a column per project with its counts (only
/// “needs you” in `signal`), a card per workspace and “+ New Workspace in
/// …” at its foot, and a dashed last column to add a project. ↩ or a
/// double click opens the selected card in the Inbox. Narrowed to a
/// project the Board is that project's column opened up by state
/// (ProjectDetail); a click on a column's head narrows.
struct BoardView: View {
    @Environment(AppModel.self) private var model
    @FocusState private var focused: Bool
    @State private var width: CGFloat = 0

    var body: some View {
        if let project = model.narrowedProject {
            ProjectDetail(project: project)
        } else {
            columns
        }
    }

    private var columns: some View {
        ScrollViewReader { proxy in
            ScrollView([.horizontal, .vertical]) {
                HStack(alignment: .top, spacing: Space.s4) {
                    ForEach(model.projects, id: \.id) { project in
                        BoardColumn(project: project, rows: model.rows(of: project.id), width: columnWidth)
                            .id(project.id)
                    }
                    AddProjectTile()
                }
                .padding(.horizontal, Space.s5)
                .padding(.vertical, Space.s4)
                .frame(maxWidth: .infinity, alignment: .topLeading)
            }
            .scrollIndicators(.automatic)
            // Takes what the sidebars leave and no more: the columns scroll
            // sideways, so the files inspector keeps its own width.
            .frame(minWidth: 0, maxWidth: .infinity)
            // The visible width, not the content's.
            .onScrollGeometryChange(for: CGFloat.self, of: { $0.containerSize.width - $0.contentInsets.leading - $0.contentInsets.trailing }) { _, w in width = w }
            .onChange(of: model.selection, initial: true) { _, item in
                if case .project(let id) = item { withAnimation { proxy.scrollTo(id, anchor: .leading) } }
            }
        }
        // Inside the safe area: the toolbar's glass shows above.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        // Arrows move between cards and columns, ↩ opens the card
        // in the Inbox; a, A, x answer an expanded approval (single keys).
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onAppear { focused = true }
        .onMoveCommand { move($0) }
        .onKeyPress(.return) {
            guard let ref = model.selectedRow?.ref else { return .ignored }
            model.view = .inbox
            model.choose(.entry(ref))
            return .handled
        }
        .singleKeys()
    }

    /// 310 pt, narrower down to 240 pt while that keeps every column in
    /// view; below that the board scrolls sideways.
    private var columnWidth: CGFloat {
        let n = CGFloat(max(1, model.projects.count))
        let free = width - 2 * Space.s5 - n * Space.s4 - 150
        return min(310, max(240, (free / n).rounded(.down)))
    }

    private func move(_ direction: MoveCommandDirection) {
        let columns = model.projects.map { model.rows(of: $0.id) }.filter { !$0.isEmpty }
        guard !columns.isEmpty else { return }
        let ref = model.selectedRow?.ref
        let c = columns.firstIndex { $0.contains { $0.ref == ref } }
        let r = c.flatMap { ci in columns[ci].firstIndex { $0.ref == ref } }
        guard let c, let r else {
            if let first = columns.first?.first { model.select(ref: first.ref) }
            return
        }
        switch direction {
        case .up: if r > 0 { model.select(ref: columns[c][r - 1].ref) }
        case .down: if r + 1 < columns[c].count { model.select(ref: columns[c][r + 1].ref) }
        case .left: if c > 0 { model.select(ref: columns[c - 1][min(r, columns[c - 1].count - 1)].ref) }
        case .right: if c + 1 < columns.count { model.select(ref: columns[c + 1][min(r, columns[c + 1].count - 1)].ref) }
        @unknown default: break
        }
    }
}

struct BoardColumn: View {
    @Environment(AppModel.self) private var model
    let project: ProjectSummary
    let rows: [BoardRow]
    var width: CGFloat = 310

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Text(verbatim: project.name.isEmpty ? project.id : project.name).font(.style(.body)).foregroundStyle(Palette.ink)
                // One line: the column's cards start level.
                // No + here: the foot holds New Workspace (ProjectRollup).
                counts.font(.style(.meta)).lineLimit(1).truncationMode(.tail)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 4)
            .padding(.bottom, 6)
            // A click on the head narrows the Board to the project.
            .contentShape(Rectangle())
            .onTapGesture { model.narrow(to: project.id) }
            .help(Text("Show only \(project.name.isEmpty ? project.id : project.name)", comment: "Board: tooltip of a column's head, a click narrows to the project"))
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits([.isHeader, .isButton])
            .accessibilityAction { model.narrow(to: project.id) }
            ForEach(rows, id: \.ref) { row in
                BoardCard(row: row, landed: BoardCard.cleansUp(row))
            }
            Button { newWorkspace() } label: {
                // A button's words in title case (6-localization.md).
                Text("+ New Workspace in \(project.name.isEmpty ? project.id : project.name)", comment: "Board column: below its cards")
                    .font(.style(.body)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .padding(.horizontal, 6)
            .padding(.top, 6)
        }
        .frame(width: width)
    }

    private func newWorkspace() {
        model.view = .inbox
        model.startCreating(project: project.id)
    }

    /// “2 wait · 1 working · 1 dev server”: the sidebar's words
    /// (ProjectRollup), only the waiting in `signal`; idle is left to the
    /// cards; dev servers and overlaps counted too.
    private var counts: Text {
        var runs = TextRuns()
        var parts: [(String, Color)] = []
        for c in ProjectRollup(rows: rows).counts where c.group != .idle {
            parts.append((ProjectRollup.word(c.group, c.count), c.group == .waits ? Palette.attention : Palette.dim))
        }
        let servers = rows.filter { $0.terminals.contains { $0.name == "run" && $0.running } }.count
        // Short, so the head stays one line: “1 dev server”.
        if servers > 0 { parts.append((String(localized: "\(servers) dev servers", comment: "Board column head: running dev servers"), Palette.dim)) }
        let overlaps = rows.filter { !(model.status?.conflicts[$0.ref] ?? []).isEmpty }.count
        if overlaps > 0 { parts.append((String(localized: "\(overlaps) overlaps", comment: "Board column head: workspaces that overlap another"), Palette.dim)) }
        for (i, p) in parts.enumerated() {
            if i > 0 { runs.add(" · ", Palette.dim) }
            runs.add(p.0, p.1)
        }
        return runs.text
    }
}

/// A workspace as a card: the dot, its name, the age; the ask; one line of
/// accessories; context at the foot from 60 %. A selected card with an
/// open approval expands in place with the command and its buttons.
struct BoardCard: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    /// The branch landed and nothing is left (the narrowed Board, from
    /// `workspace.list` with `landed`): “landed – clean up? Archive…”.
    var landed = false
    @State private var hover = false

    var body: some View {
        let s = row.session
        let entry = askEntry
        let ask = entry.map { Ask.of($0) }
        let selected = model.selectedRow?.ref == row.ref
        // CardReply on the selected or hovered card: allow, deny, a one-line
        // reply, snooze.
        let reply = (selected || hover) && CardReply.shows(row, entry: entry, selected: selected)
        WorkspaceRow(name: row.workspace.displayTitle, state: s?.state ?? (row.workspace.state == WorkspaceState.error ? SessionState.setupFailed : nil),
                     age: s.map { s in StopRing.rowWord(s.isActive ? s.stop : "").map { "\($0) · \(age(since: s.stateSince))" } ?? age(since: s.stateSince) }
                         ?? (row.workspace.state == WorkspaceState.error ? age(since: row.workspace.stateSince)
                         : row.workspace.kind == "main" ? String(localized: "idle", comment: "State word: a workspace without a running agent (API stopped)") : ""),
                     askLabel: ask?.label, ask: ask?.detail ?? running,
                     accessories: accessories, context: s.flatMap { $0.contextSize > 0 ? ContextFill(used: $0.contextUsed, size: $0.contextSize) : nil },
                     selected: selected, idle: s == nil && row.workspace.state != WorkspaceState.error,
                     footer: reply ? AnyView(CardReply(row: row, entry: entry, selected: selected))
                         : landed ? AnyView(LandedLine(ref: row.ref)) : nil)
        .contentShape(Rectangle())
        .onHover { hover = $0 }
        // The single click as a simultaneous gesture: it selects at once
        // instead of waiting out the double-click time.
        .onTapGesture(count: 2) { open() }
        .simultaneousGesture(TapGesture().onEnded { model.select(ref: row.ref) })
        .contextMenu {
            // Always Allow lives here and on A, not on the card (CardReply).
            if let a = CardReply.approval(row), model.canQuickDecide(a, Decision.allowAlways) {
                Button { Task { await model.decide(a, decision: Decision.allowAlways) } } label: { Text("Always Allow", comment: "Menu") }
                Divider()
            }
            Button("Open in Inbox") { open() }
            if let name = model.editorAction.titleName {
                Button { Task { await model.openInEditor(ref: row.ref) } } label: { Text("Open in \(name)", comment: "Menu") }
            }
            Button { model.beginRename(ref: row.ref) } label: { Text("Rename…", comment: "Menu: a workspace's title") }
            Divider()
            Button { model.select(ref: row.ref); model.archiveRef = row.ref } label: { Text("Archive…", comment: "Menu") }
        }
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { open() }
        // The same actions as the sidebar's row (WorkspaceRow README).
        .accessibilityActions {
            if let a = row.approvals.first(where: \.isOpen) {
                if model.canQuickDecide(a, Decision.allowOnce) {
                    Button { Task { await model.decide(a, decision: Decision.allowOnce) } } label: { Text("Allow Once", comment: "Card") }
                }
                if model.canQuickDecide(a, Decision.allowAlways) {
                    Button { Task { await model.decide(a, decision: Decision.allowAlways) } } label: { Text("Always Allow", comment: "Menu") }
                }
                if model.canQuickDecide(a, Decision.rejectOnce) {
                    Button { Task { await model.decide(a, decision: Decision.rejectOnce) } } label: { Text("Deny", comment: "Card") }
                }
            }
            if let e = askEntry, !e.id.isEmpty {
                Button { model.showSnoozeMenu(for: e) } label: { Text("Snooze…", comment: "Menu") }
            }
            if landed {
                Button { model.select(ref: row.ref); model.archiveRef = row.ref } label: { Text("Archive…", comment: "Menu") }
            }
            Button { model.showDiff(ref: row.ref) } label: { Text("Diff", comment: "Header button") }
            if row.workspace.hasGit {
                Button { model.showCommit(ref: row.ref) } label: { Text("Commit…", comment: "Inspector") }
            }
            if let name = model.editorAction.titleName {
                Button { Task { await model.openInEditor(ref: row.ref) } } label: { Text("Open in \(name)", comment: "Inspector") }
            }
        }
        .accessibilityIdentifier("board.card." + row.ref)
    }

    private func open() {
        model.view = .inbox
        model.choose(.entry(row.ref))
    }

    /// The global Board's card offers “landed – clean up?” when no agent
    /// runs and every branch landed with work of its own (from `status`'
    /// git check; narrowed, the Board asks `workspace.list` with the forge).
    static func cleansUp(_ row: BoardRow) -> Bool {
        row.session?.isActive != true && WorkspaceRepo.workspaceLanded(kind: row.workspace.kind, row.workspace.repos)
    }

    /// The row as an inbox entry, for the same ask the sidebar shows.
    private var askEntry: InboxEntry? { Self.askEntry(row, inbox: model.inbox) }

    /// The entry the card's ask comes from. The daemon's own inbox entry of
    /// the session when it has one in the same state: it alone tells a
    /// finished turn (“Turn ended”, a review) from a question, so the card
    /// says what the sidebar row says. Otherwise one built from the row.
    static func askEntry(_ row: BoardRow, inbox: [InboxEntry]) -> InboxEntry? {
        if row.workspace.state == WorkspaceState.error, row.session == nil {
            return InboxEntry(workspace: row.ref, state: SessionState.setupFailed, since: row.workspace.stateSince, lastError: row.workspace.stateDetail, lastErrorMessage: row.workspace.stateMessage)
        }
        guard let s = row.session, StateStyle.waits(s.state) || s.state == SessionState.external else { return nil }
        if var e = inbox.first(where: { $0.sessionId == s.id && $0.state == s.state && ($0.review == nil || $0.review?.kind == ReviewKind.turnEnded) }) {
            // A snooze is the inbox's business; the card shows the session.
            e.snoozed = nil
            e.approvals = row.approvals
            return e
        }
        return InboxEntry(workspace: row.ref, sessionId: s.id, state: s.state, since: s.stateSince, harness: s.harness, summary: s.state == SessionState.external ? "" : s.lastSummary,
                          lastError: s.lastError, lastErrorMessage: s.lastErrorMessage, approvals: row.approvals, rateLimitResetsAt: s.rateLimitResetsAt)
    }

    /// A running session: what it does now (its last line); a handed-off
    /// one: the resume command.
    private var running: AskDetail? {
        guard let s = row.session else { return nil }
        if s.state == SessionState.external, !s.resumeHint.isEmpty {
            return AskDetail(template: String(localized: "Handed off · %@", comment: "Board card: the resume command in SF Mono"), code: lastResume(s.resumeHint))
        }
        if s.state == SessionState.running, !s.lastSummary.isEmpty { return AskDetail(stripGlyph(s.lastSummary)) }
        return nil
    }

    /// “claude --resume 3f2a91c0” from “cd … && claude --resume …”.
    private func lastResume(_ hint: String) -> String {
        hint.components(separatedBy: "&&").last?.trimmingCharacters(in: .whitespaces) ?? hint
    }

    /// One line: the model, money for API-key sessions, git, the dev
    /// server's port, approvals off, overlaps, the pull request.
    private var accessories: [Accessory] {
        var out: [Accessory] = []
        let s = row.session
        if row.workspace.kind == "main", s == nil {
            // The project folder itself and how much is not committed.
            let changed = row.workspace.repos.map(\.changed).reduce(0, +)
            out.append(.text(changed > 0 ? String(localized: "direct in the project folder · \(changed) uncommitted files", comment: "Board card: the main workspace")
                                         : String(localized: "direct in the project folder", comment: "Board card: the main workspace")))
            return out
        }
        if row.workspace.state == WorkspaceState.error, s == nil {
            out.append(.text(String(localized: "\(AppCommand.command(.rerunSetup).key ?? "u") reruns setup · no agent yet", comment: "Board card: a failed setup")))
            return out
        }
        if let s {
            if s.state == SessionState.external {
                out.append(.text(String(localized: "sulky sends it nothing until you reclaim it", comment: "Board card: handed off")))
                return out
            }
            out.append(.text(s.modelLabel))
            if s.billedPerKey { out.append(.money(AgentChip.money(s))) }
            // A safety note on every card, from status.
            if row.approvalsOff { out.append(.ink(String(localized: "approvals off", comment: "Board card"))) }
        }
        let ahead = row.workspace.repos.map(\.ahead).reduce(0, +)
        let added = row.workspace.repos.map(\.added).reduce(0, +)
        let deleted = row.workspace.repos.map(\.deleted).reduce(0, +)
        if ahead > 0 || added > 0 || deleted > 0 { out.append(.git(ahead: ahead, added: added, deleted: deleted)) }
        // The run terminal with its port, a crash or a stop; other
        // terminals that run by name. No terminal symbols on cards.
        if let run = row.terminals.first(where: { $0.name == "run" }) {
            if run.running {
                out.append(.text(row.workspace.portBase > 0 ? "run :\(String(row.workspace.portBase))" : "run"))
            } else if let code = run.exitCode, code != 0 {
                // The port says which server crashed.
                if row.workspace.portBase > 0 { out.append(.text("run :\(String(row.workspace.portBase))")) }
                out.append(.text(String(localized: "run exited \(code)", comment: "Board card: the dev server crashed")))
            } else {
                out.append(.text(String(localized: "run stopped", comment: "Board card: the dev server")))
            }
        }
        for t in row.terminals where t.name != "run" && t.name != "setup" && t.running {
            out.append(.text(t.name))
        }
        if let s, let fill = Optional(ContextFill(used: s.contextUsed, size: s.contextSize)), s.contextSize > 0, fill.band != .normal {
            out.append(.text("\(ContextFill.tokens(s.contextUsed)) / \(ContextFill.tokens(s.contextSize))"))
        }
        if let conflicts = model.status?.conflicts[row.ref], let first = conflicts.first {
            out.append(.text(String(localized: "overlaps \(model.title(of: first.with))", comment: "Board card")))
        }
        for r in row.workspace.repos where r.prNumber > 0 {
            out.append(.text(ForgeKind.label(r) + " " + prStateWord(r.prState)))
            // The landed line at the card's foot says it otherwise.
            if r.workLanded, !landed { out.append(.text(String(localized: "landed, can be pruned", comment: "Board card"))) }
        }
        return out
    }
}

/// Done card: the branch landed, so the workspace can go; Archive… opens
/// the archive sheet, which checks Delete Branch when every branch landed
/// (the daemon's rule decides).
struct LandedLine: View {
    @Environment(AppModel.self) private var model
    let ref: String

    var body: some View {
        HStack(spacing: 4) {
            Text("landed – clean up?", comment: "Board card: the branch landed").foregroundStyle(Palette.dim)
            Button {
                model.select(ref: ref)
                model.archiveRef = ref
            } label: {
                Text("Archive…", comment: "Menu").foregroundStyle(Palette.ink).underline()
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("card.cleanUp")
        }
        .font(.style(.meta))
    }
}

/// The dashed last column: Add Project… opens New Project.
struct AddProjectTile: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        Button { AppCommand.command(.newProject).run(model) } label: {
            VStack(alignment: .leading, spacing: 4) {
                Text("Add Project…", comment: "Board: the last column").font(.style(.body)).foregroundStyle(Palette.ink)
                Text("one or more folders the agents work in, with or without git · \(AppCommand.command(.newProject).shortcut?.display ?? "")", comment: "Board: Add Project…")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(14)
            .frame(width: 150, alignment: .leading)
            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, style: StrokeStyle(lineWidth: 0.5, dash: [3, 2])))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: AppCommand.command(.newProject).tooltip))
    }
}
