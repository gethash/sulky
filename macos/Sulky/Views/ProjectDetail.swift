import SulkyKit
import SwiftUI

/// The Board narrowed to a project: the project's column
/// opened up into Waiting (what needs you, most urgent first), Working,
/// Done (turn ended, idle, landed), with the wide Board's cards and their
/// quick reply (CardReply). Git and Activity narrow the same way (⌘3,
/// ⌘4). No composer: ↩ on a card opens the workspace; Esc widens to every
/// project.
struct ProjectDetail: View {
    @Environment(AppModel.self) private var model
    let project: ProjectSummary
    /// Workspaces whose branches landed with nothing left (`workspace.list`
    /// with `landed`; `status` does not ask the forge).
    @State private var landed: Set<String> = []
    @FocusState private var focused: Bool

    enum Column: CaseIterable {
        case waiting, working, done

        var title: String {
            switch self {
            case .waiting: String(localized: "Waiting", comment: "Board narrowed to a project: column of what needs you")
            case .working: String(localized: "Working", comment: "Board narrowed to a project: column of running agents")
            case .done: String(localized: "Done", comment: "Board narrowed to a project: column of ended turns, idle and landed workspaces")
            }
        }
    }

    /// In this order: a failed setup or start (workspace in error) waits,
    /// whatever its session; a setup that runs or a start held for it
    /// works; a session that ended in an error (a crash) waits; a handed-off
    /// one works (in your terminal). Then: no session or a stopped one is
    /// Done; a turn that ended without a question (the inbox's “Turn
    /// ended” review) is Done; an ask (approval, question, stall, rate
    /// limit) waits; anything else works.
    static func column(_ row: BoardRow, inbox: [InboxEntry]) -> Column {
        let w = row.workspace
        if w.state == WorkspaceState.error { return .waiting }
        if w.state == WorkspaceState.settingUp || w.startPending { return .working }
        if let s = row.session, s.state == SessionState.error { return .waiting }
        if let s = row.session, s.state == SessionState.external { return .working }
        guard let s = row.session, s.isActive else { return .done }
        if s.state == SessionState.awaitingInput {
            let e = inbox.first { $0.sessionId == s.id && $0.state == s.state }
            return e == nil || e?.review?.kind == ReviewKind.turnEnded ? .done : .waiting
        }
        return StateStyle.waits(s.state) ? .waiting : .working
    }

    /// One column: its head with the count, its cards, and below the
    /// working ones the button that starts a workspace.
    private func column(_ column: Column, _ cards: [BoardRow]) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: Space.s2) {
                Text(verbatim: column.title).font(.style(.body)).foregroundStyle(Palette.ink)
                Text(verbatim: "\(cards.count)").font(.style(.meta)).monospacedDigit()
                    .foregroundStyle(column == .waiting && !cards.isEmpty ? Palette.attention : Palette.dim)
            }
            .padding(.horizontal, 4)
            .padding(.bottom, 6)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            .accessibilityIdentifier("overview.column.\(String(describing: column))")
            ForEach(cards, id: \.ref) { row in
                BoardCard(row: row, landed: column == .done && landed.contains(row.workspace.id))
            }
            if column == .working {
                Button {
                    model.view = .inbox
                    model.startCreating(project: project.id)
                } label: {
                    Text("+ New Workspace in \(project.name.isEmpty ? project.id : project.name)", comment: "Board column: below its cards")
                        .font(.style(.body)).foregroundStyle(Palette.dim)
                }
                .buttonStyle(.plain)
                .padding(.horizontal, 6)
                .padding(.top, 6)
            }
        }
        .frame(maxWidth: 420, alignment: .topLeading)
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }

    /// What loadLanded depends on: each card's repos' git facts.
    private static func landedKey(_ rows: [BoardRow]) -> [String] {
        rows.map { row in
            let repos: [String] = row.workspace.repos.map { "\($0.ahead)/\($0.added)/\($0.deleted)/\($0.changed)/\($0.prState)" }
            return "\(row.ref)#\(repos)"
        }
    }

    // The columns apart and the keys typed: as one body it took the type
    // checker too long.
    var body: some View {
        let rows: [BoardRow] = model.rows(of: project.id)
        let columns: [(Column, [BoardRow])] = Column.allCases.map { c in (c, rows.filter { Self.column($0, inbox: model.inbox) == c }) }
        let landedKey: [String] = Self.landedKey(rows)
        ScrollView(.vertical) {
            HStack(alignment: .top, spacing: Space.s4) {
                ForEach(columns, id: \.0) { column, cards in
                    self.column(column, cards)
                }
            }
            .padding(.horizontal, Space.s5)
            .padding(.vertical, Space.s4)
        }
        // Inside the safe area: the toolbar's glass shows above.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        .task(id: landedKey) {
            await loadLanded()
        }
        // Keys: arrows move between cards and columns, ↩ opens the card's
        // workspace, a A x p z answer it (single keys), Esc widens to every
        // project.
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onAppear { focused = true }
        .onMoveCommand { move($0, columns.map(\.1)) }
        .onKeyPress(.return) {
            guard let ref = model.selectedRow?.ref, rows.contains(where: { $0.ref == ref }) else { return .ignored }
            model.view = .inbox
            model.choose(.entry(ref))
            return .handled
        }
        .onKeyPress(.escape) { model.widen(); return .handled }
        .singleKeys()
    }

    private func move(_ direction: MoveCommandDirection, _ all: [[BoardRow]]) {
        let columns = all.filter { !$0.isEmpty }
        guard !columns.isEmpty else { return }
        let ref = model.selectedRow?.ref
        guard let c = columns.firstIndex(where: { $0.contains { $0.ref == ref } }),
              let r = columns[c].firstIndex(where: { $0.ref == ref }) else {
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

    /// Worktrees whose git branches all landed with nothing changed
    /// (`workLanded`): the Done card offers to clean them up.
    private func loadLanded() async {
        if let staged = model.stagedGit { landed = Self.landed(staged.workspaces); return }
        guard let list = await ProjectGitData.workspaces(client: model.client, project: project.id) else { return }
        landed = Self.landed(list)
    }

    static func landed(_ list: [Workspace]) -> Set<String> {
        Set(list.filter { WorkspaceRepo.workspaceLanded(kind: $0.kind, $0.repos) }.map(\.id))
    }
}

/// The project's block, one card: every session by how full its context
/// is (fullest first: the tokens and the percentage beside a 190 pt bar),
/// then what each API-key session cost, with a bar for its share of this
/// week's spend.
private struct ProjectGlance: View {
    @Environment(AppModel.self) private var model
    let project: ProjectSummary
    let rows: [BoardRow]
    @State private var week: [UsageRow] = []

    var body: some View {
        // (ref, title, session): titles can repeat, refs cannot.
        let filled = rows.compactMap { r -> (String, String, Session)? in
            guard let s = r.session, s.contextSize > 0 else { return nil }
            return (r.ref, r.workspace.displayTitle, s)
        }.sorted { Double($0.2.contextUsed) / Double($0.2.contextSize) > Double($1.2.contextUsed) / Double($1.2.contextSize) }
        let keyed = rows.compactMap { r -> (String, String, Session)? in
            guard let s = r.session, s.billedPerKey, s.cost > 0 else { return nil }
            return (r.ref, r.workspace.displayTitle, s)
        }.sorted { $0.2.cost > $1.2.cost }
        let spent = max(0.01, keyed.reduce(0) { $0 + $1.2.cost })
        if !filled.isEmpty || !keyed.isEmpty {
            HStack(spacing: 0) {
                VStack(alignment: .leading, spacing: 0) {
                    if !filled.isEmpty {
                        head(Text("\(project.id) · context", comment: "Project detail: sessions by context"),
                             Text("fullest first", comment: "Project detail: how the context list is sorted"))
                        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: Space.s3) {
                            ForEach(filled.prefix(5), id: \.0) { _, name, s in
                                let fill = ContextFill(used: s.contextUsed, size: s.contextSize)
                                GridRow {
                                    Text(verbatim: name).fontWeight(.medium).foregroundStyle(Palette.ink).lineLimit(1).frame(width: 110, alignment: .leading)
                                    ContextBar(fill: fill).frame(width: 190)
                                    Text(verbatim: "\(ContextFill.tokens(s.contextUsed)) / \(ContextFill.tokens(s.contextSize))")
                                        .foregroundStyle(Palette.ink).monospacedDigit().frame(width: 110, alignment: .leading)
                                    Text(verbatim: fill.percentText).foregroundStyle(Palette.dim).monospacedDigit().frame(width: 110, alignment: .leading)
                                }
                                .accessibilityElement(children: .combine)
                            }
                        }
                    }
                    if !filled.isEmpty, !keyed.isEmpty {
                        Rectangle().fill(Palette.line).frame(height: 0.5).padding(.top, 18).padding(.bottom, 14)
                    }
                    if !keyed.isEmpty {
                        head(Text("\(project.id) · this week", comment: "Project detail: API-key spend"),
                             Text("API-key agents only", comment: "Project detail: API-key spend"))
                            .help(Text(verbatim: cost(week.filter { $0.authMode == "api_key" })?.text ?? ""))
                        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: Space.s2) {
                            ForEach(keyed, id: \.0) { _, name, s in
                                let amount = money(s.cost, s.costCurrency.isEmpty ? "USD" : s.costCurrency)
                                GridRow {
                                    Text(verbatim: name).fontWeight(.medium).foregroundStyle(Palette.ink).lineLimit(1).frame(width: 110, alignment: .leading)
                                    GeometryReader { geo in
                                        Capsule().fill(Palette.dim)
                                            .frame(width: max(4, geo.size.width * min(1, s.cost / spent)), height: 6)
                                            .frame(maxHeight: .infinity)
                                    }
                                    .frame(width: 344, height: 18)
                                    Text(verbatim: amount).foregroundStyle(Palette.money).monospacedDigit().frame(width: 70, alignment: .trailing)
                                }
                                .accessibilityElement(children: .ignore)
                                .accessibilityLabel(Text(verbatim: "\(name), \(amount)"))
                            }
                        }
                    }
                }
                .padding(.vertical, 18)
                .padding(.horizontal, 20)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
                .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
                Spacer(minLength: 0)
            }
            .font(.style(.body))
            .task(id: project.id) {
                let start = Calendar.current.dateInterval(of: .weekOfYear, for: Date())?.start ?? Date()
                week = (try? await model.client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: project.id, since: Int(start.timeIntervalSince1970 * 1000))))?.rows ?? []
            }
        }
    }

    /// A section's head: the title in medium `ink`, a note in `meta` on
    /// the right.
    private func head(_ title: Text, _ note: Text) -> some View {
        HStack(spacing: Space.s2) {
            title.fontWeight(.medium).foregroundStyle(Palette.ink)
            Spacer(minLength: Space.s4)
            note.font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .padding(.bottom, 10)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}
