import SulkyKit
import SwiftUI

/// Start in 3 Projects? (board 521): what ↩ opens in a new workspace for
/// several projects – the Branch name every project gets, the prompt, and
/// one row per project with agent · model · stop · “API key $” and its dry
/// run (ready, name taken – next free name, repo without commits). Only
/// ready, ticked projects start; nothing is renamed for you. The sheet
/// stays open as the result: a dot per project, Done. The state is a
/// `StartManyModel`.
struct StartManySheet: View {
    @Environment(\.dismiss) private var dismiss
    @Bindable var a: StartManyModel

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            VStack(alignment: .leading, spacing: Space.s1) {
                title.font(.style(.title)).accessibilityAddTraits(.isHeader)
                Text("\(a.scope) · one prompt, one workspace each", comment: "Start in several projects sheet: the projects, and what happens")
                    .foregroundStyle(Palette.dim)
            }
            if a.phase == .choose {
                Text("One workspace in each, started with the prompt below. Each project’s own agent, model and mode apply unless you chose one in the composer; the dry run has checked every project.",
                     comment: "Start in several projects sheet: what starting means")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                branchField
                Text(verbatim: "“\(a.prompt.trimmingCharacters(in: .whitespacesAndNewlines))”")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(2)
                    .accessibilityLabel(Text("Prompt: \(a.prompt)", comment: "Start in several projects sheet, VoiceOver: the prompt"))
            }
            ScrollView {
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 10) {
                    ForEach(a.rows, id: \.self) { id in rows(id) }
                    if !a.checked, a.refusal == nil, a.phase == .choose {
                        GridRow { ProgressView().controlSize(.small).gridCellColumns(5) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if let refusal = a.refusal { RefusalList(refusals: ["": refusal]) }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: 360)
            .fixedSize(horizontal: false, vertical: true)
            HStack {
                if a.phase == .choose, a.checked, !a.staying.isEmpty {
                    Text(verbatim: stayNote).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                }
                Spacer()
                if a.phase == .result {
                    Button { a.close(); dismiss() } label: { Text("Done", comment: "Sheet button") }
                        .keyboardShortcut(.defaultAction)
                        .accessibilityIdentifier("startMany.done")
                } else {
                    Button { a.close(); dismiss() } label: { Text("Cancel", comment: "Button") }
                        .keyboardShortcut(.cancelAction)
                        .disabled(a.phase == .running)
                    Button { Task { await a.start() } } label: { Self.button(a.buttonCount) }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!a.canStart)
                        .accessibilityIdentifier("startMany.start")
                }
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 600)
        .interactiveDismissDisabled(a.phase != .choose)
        .task(id: a.field) {
            // The first run at once, typing once the words rest a moment.
            if a.checked || a.refusal != nil { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled else { return }
            await a.check()
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("startMany.sheet")
    }

    private var title: Text {
        if a.phase == .result {
            let r = a.resultCount
            return Text("Started \(r.started) of \(r.of) Workspaces", comment: "Start All sheet: the title after Start")
        }
        return Self.title(a.projects.count)
    }

    /// “Start in 3 Projects?”.
    static func title(_ n: Int) -> Text {
        n == 1 ? Text("Start in 1 Project?", comment: "Start in several projects sheet: title") : Text("Start in \(n) Projects?", comment: "Start in several projects sheet: title")
    }

    /// “Start in 2 Projects”.
    static func button(_ n: Int) -> Text {
        n == 1 ? Text("Start in 1 Project", comment: "Start in several projects sheet: the button") : Text("Start in \(n) Projects", comment: "Start in several projects sheet: the button")
    }

    /// “Branch  sulky/ round-shipping”: the name every project gets.
    private var branchField: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Text("Branch", comment: "Place menu: the label of the new branch's name field")
                .font(.style(.meta)).foregroundStyle(Palette.dim).frame(width: 44, alignment: .leading)
            HStack(spacing: 0) {
                Text(verbatim: BranchName.prefix).font(.system(size: 12, design: .monospaced)).foregroundStyle(Palette.dim)
                TextField(text: $a.field, prompt: Text(verbatim: a.derivedName.isEmpty ? "…" : a.derivedName)) {
                    Text("Branch", comment: "Place menu: the label of the new branch's name field")
                }
                .textFieldStyle(.plain)
                .font(.system(size: 12, design: .monospaced))
                .foregroundStyle(Palette.ink)
                .onChange(of: a.field) { _, typed in
                    let name = BranchName.normalize(typed)
                    if name != typed { a.field = name }
                }
                .accessibilityLabel(Text("Branch", comment: "Place menu: the label of the new branch's name field"))
                .accessibilityIdentifier("startMany.branch")
            }
            .padding(.horizontal, 6)
            .frame(height: 24)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        }
    }

    @ViewBuilder private func rows(_ id: String) -> some View {
        let result = a.result(id)
        let ready = a.states[id]?.ready ?? false
        GridRow {
            marker(id, result)
            Text(verbatim: a.title(id)).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1)
            Text(verbatim: a.agent(id)).foregroundStyle(Palette.dim).fixedSize()
            Text(verbatim: a.stop(id) ?? "").foregroundStyle(Palette.ink)
            if a.billedPerKey(id) {
                Text("API key $", comment: "Workspace proposal card: the chosen harness bills per key").font(.style(.meta)).foregroundStyle(Palette.money)
            } else {
                Color.clear.frame(width: 1, height: 1)
            }
        }
        .opacity(a.phase == .choose && a.checked && !ready ? 0.55 : 1)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: voiceOver(id, result)))
        if let line = note(id, result) {
            GridRow {
                Color.clear.frame(width: 1, height: 1)
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    if let dot = line.dot { Dot(color: dot) }
                    Text(verbatim: line.text).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                }
                .gridCellColumns(4)
            }
            .padding(.top, -6)
        }
    }

    @ViewBuilder private func marker(_ id: String, _ result: StartManyModel.RowResult?) -> some View {
        switch a.phase {
        case .choose:
            Toggle(isOn: Binding(get: { a.isTicked(id) }, set: { _ in a.toggle(id) })) { Text(verbatim: a.title(id)) }
                .toggleStyle(.checkbox)
                .labelsHidden()
                .disabled(a.states[id]?.ready != true)
        case .running:
            ProgressView().controlSize(.mini)
        case .result:
            Dot(color: result.map { if case .started = $0 { Palette.green } else { Palette.red } } ?? Palette.dim)
        }
    }

    private struct Note {
        var dot: Color?
        var text: String
    }

    private func note(_ id: String, _ result: StartManyModel.RowResult?) -> Note? {
        if let result {
            switch result {
            case .started(let branch):
                return Note(dot: nil, text: branch.isEmpty ? String(localized: "started", comment: "Start All sheet: a proposal started")
                            : String(localized: "started on \(branch)", comment: "Start All sheet: a proposal started, the branch"))
            case .failed(let why): return Note(dot: nil, text: why)
            }
        }
        guard a.phase == .choose, let s = a.state(id) else { return nil }
        return Note(dot: s.dot, text: s.text)
    }

    private func voiceOver(_ id: String, _ result: StartManyModel.RowResult?) -> String {
        var parts = [a.title(id), a.agent(id)]
        if let s = a.stop(id) { parts.append(s) }
        if a.billedPerKey(id) { parts.append(String(localized: "API key", comment: "Start All sheet, VoiceOver: the harness bills per key")) }
        if let result {
            switch result {
            case .started: parts.append(String(localized: "started", comment: "Start All sheet: a proposal started"))
            case .failed(let why): parts.append(String(localized: "failed: \(why)", comment: "Start All sheet, VoiceOver: a proposal did not start; the daemon's words"))
            }
        } else if let s = a.state(id) {
            parts.append(s.text)
            if a.states[id]?.ready == true {
                parts.append(a.isTicked(id) ? String(localized: "checkbox, ticked", comment: "Start All sheet, VoiceOver") : String(localized: "checkbox, unticked", comment: "Start All sheet, VoiceOver"))
            } else {
                parts.append(String(localized: "dimmed, unchecked", comment: "Start All sheet, VoiceOver: a row that cannot start"))
            }
        }
        return parts.joined(separator: ", ")
    }

    /// “blog and docs stay out”.
    private var stayNote: String {
        let names = a.staying.map(a.title).formatted(.list(type: .and))
        return a.staying.count == 1 ? String(localized: "\(names) stays out", comment: "Start in several projects sheet: the project left out")
                                    : String(localized: "\(names) stay out", comment: "Start in several projects sheet: the projects left out")
    }
}
