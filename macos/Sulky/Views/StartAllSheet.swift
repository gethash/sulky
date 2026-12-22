import SulkyKit
import SwiftUI

/// Start All N… (StartAllSheet README, board 315): every open proposal of
/// one planner listed before anything starts – a checkbox, the short name,
/// agent · model, the stop when it is not Ask, “API key $” for a harness
/// billed per key. A row that cannot start stays unticked and says why. The
/// sheet stays open as the result: a dot per row with its branch or the
/// daemon's words, and Done. Agent, model and mode are changed on the card,
/// not here. The state is a `StartAllModel`.
struct StartAllSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let planner: String
    /// The gallery's state; the app's lives here.
    @State private var stagedModel: StartAllModel?
    @State private var liveModel: StartAllModel?

    init(planner: String) {
        self.planner = planner
    }

    /// The sheet with given data (the gallery).
    init(staged entries: [ProposalEntry], planner: String, project: String = "shop", unticked: Set<String> = [], phase: StartAllModel.Phase = .choose,
         items: [WorkspaceAcceptProposalsItem] = [], app: AppModel) {
        self.planner = planner
        _stagedModel = State(initialValue: StartAllModel(model: app, planner: planner, staged: entries, unticked: unticked, phase: phase, items: items))
    }

    var body: some View {
        if let a = stagedModel ?? liveModel {
            content(a)
        } else {
            Color.clear.frame(width: 1, height: 1).onAppear { liveModel = StartAllModel(model: model, planner: planner) }
        }
    }

    private func content(_ a: StartAllModel) -> some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            VStack(alignment: .leading, spacing: Space.s1) {
                title(a).font(.style(.title)).accessibilityAddTraits(.isHeader)
                Text("proposed by \(a.plannerTitle) · \(a.projectName)", comment: "Start All sheet: who proposed them, and the project")
                    .foregroundStyle(Palette.dim)
            }
            if a.phase == .choose {
                Text("Each starts as its own card would start it: a worktree from \(parentBranch(a)), the agent and its prompt. Change an agent, model or mode on its card before you start them all.",
                     comment: "Start All sheet: what starting means")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ScrollView {
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 10) {
                    ForEach(a.rows) { e in rows(e, a) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: 360)
            .fixedSize(horizontal: false, vertical: true)
            HStack {
                if a.phase == .choose {
                    Text(verbatim: stayNote(a)).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                }
                Spacer()
                if a.phase == .result {
                    Button { dismiss() } label: { Text("Done", comment: "Sheet button") }
                        .keyboardShortcut(.defaultAction)
                        .accessibilityIdentifier("startAll.done")
                } else {
                    Button { dismiss() } label: { Text("Cancel", comment: "Button") }
                        .keyboardShortcut(.cancelAction)
                        .disabled(a.phase == .running)
                    Button { Task { await a.start() } } label: { Self.button(a.buttonCount) }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!a.canStart)
                        .accessibilityIdentifier("startAll.start")
                }
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 600)
        .interactiveDismissDisabled(a.phase == .running)
        // The project's approvals decide which rows start.
        .task { model.loadProjectConfig(projectID(ofRef: a.planner)) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("startAll.sheet")
    }

    /// The branch the proposals start from: the planner's own.
    private func parentBranch(_ a: StartAllModel) -> String {
        model.row(for: a.planner)?.workspace.repos.first(where: \.isGit)?.branch ?? ""
    }

    @ViewBuilder private func rows(_ e: ProposalEntry, _ a: StartAllModel) -> some View {
        let result = a.result(e.id)
        let dimmed = !e.startable
        GridRow {
            marker(e, a, result)
            Text(verbatim: e.name).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1)
            Text(verbatim: a.agent(e)).foregroundStyle(Palette.dim).fixedSize()
            Text(verbatim: a.stop(e) ?? "").foregroundStyle(Palette.ink)
            if e.billedPerKey {
                Text("API key $", comment: "Workspace proposal card: the chosen harness bills per key").font(.style(.meta)).foregroundStyle(Palette.money)
            } else {
                Color.clear.frame(width: 1, height: 1)
            }
        }
        .opacity(dimmed ? 0.55 : 1)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: voiceOver(e, a, result)))
        if let line = note(e, a, result) {
            GridRow {
                Color.clear.frame(width: 1, height: 1)
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    if let dot = line.dot { Dot(color: dot) }
                    Text(verbatim: line.text).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .gridCellColumns(4)
                .opacity(dimmed ? 0.8 : 1)
            }
            .padding(.top, -6)
        }
    }

    /// The checkbox while choosing, a dot in the result.
    @ViewBuilder private func marker(_ e: ProposalEntry, _ a: StartAllModel, _ result: StartAllModel.RowResult?) -> some View {
        if a.phase == .choose {
            Toggle(isOn: Binding(get: { a.isTicked(e.id) }, set: { _ in a.toggle(e.id) })) { Text(verbatim: e.name) }
                .toggleStyle(.checkbox)
                .labelsHidden()
                .disabled(!e.startable)
        } else if a.phase == .running {
            ProgressView().controlSize(.mini)
        } else {
            Dot(color: result.map { if case .started = $0 { Palette.green } else { Palette.red } } ?? Palette.dim)
        }
    }

    private struct Note {
        var dot: Color?
        var text: String
    }

    /// The line under a row: why it cannot start, or its result.
    private func note(_ e: ProposalEntry, _ a: StartAllModel, _ result: StartAllModel.RowResult?) -> Note? {
        if let result {
            switch result {
            case .started(let branch):
                return Note(dot: nil, text: branch.isEmpty ? String(localized: "started", comment: "Start All sheet: a proposal started")
                            : String(localized: "started on \(branch)", comment: "Start All sheet: a proposal started, the branch"))
            case .failed(let why):
                return Note(dot: nil, text: why)
            }
        }
        if a.phase == .choose, let r = e.refusal { return Note(dot: Palette.red, text: a.reason(r)) }
        return nil
    }

    private func voiceOver(_ e: ProposalEntry, _ a: StartAllModel, _ result: StartAllModel.RowResult?) -> String {
        var parts = [e.name, a.agent(e)]
        if let s = a.stop(e) { parts.append(s) }
        if e.billedPerKey { parts.append(String(localized: "API key", comment: "Start All sheet, VoiceOver: the harness bills per key")) }
        if let result {
            switch result {
            case .started: parts.append(String(localized: "started", comment: "Start All sheet: a proposal started"))
            case .failed(let why): parts.append(String(localized: "failed: \(why)", comment: "Start All sheet, VoiceOver: a proposal did not start; the daemon's words"))
            }
        } else if let r = e.refusal {
            parts.append(a.reason(r))
            parts.append(String(localized: "dimmed, unchecked", comment: "Start All sheet, VoiceOver: a row that cannot start"))
        } else if a.phase == .choose {
            parts.append(a.isTicked(e.id) ? String(localized: "checkbox, ticked", comment: "Start All sheet, VoiceOver") : String(localized: "checkbox, unticked", comment: "Start All sheet, VoiceOver"))
        }
        return parts.joined(separator: ", ")
    }

    /// “2 stay on their cards”, “nothing can start”.
    private func stayNote(_ a: StartAllModel) -> String {
        if a.entries.allSatisfy({ !$0.startable }) { return String(localized: "nothing can start", comment: "Start All sheet: every proposal is refused") }
        let n = a.stayCount
        return n == 0 ? "" : String(localized: "\(n) stay on their cards", comment: "Start All sheet: the rows that will not start")
    }

    private func title(_ a: StartAllModel) -> Text {
        if a.phase == .result {
            let r = a.resultCount
            return Text("Started \(r.started) of \(r.of) Workspaces", comment: "Start All sheet: the title after Start")
        }
        return Self.title(a.entries.count)
    }

    /// “Start 3 Workspaces?”.
    static func title(_ n: Int) -> Text {
        n == 1 ? Text("Start 1 Workspace?", comment: "Start All sheet: title") : Text("Start \(n) Workspaces?", comment: "Start All sheet: title")
    }

    /// “Start 2 Workspaces”.
    static func button(_ n: Int) -> Text {
        n == 1 ? Text("Start 1 Workspace", comment: "Start All sheet: the button") : Text("Start \(n) Workspaces", comment: "Start All sheet: the button")
    }

    /// “Start All 3…”.
    static func menuTitle(_ n: Int) -> Text {
        Text("Start All \(n)…", comment: "Workspace proposal card: start every open proposal of the planner")
    }
}
