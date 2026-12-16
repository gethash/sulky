import SulkyKit
import SwiftUI

/// Workspace › Prune…: `workspace.prune` with apply:false shows
/// the report – what would be archived and why, what stays and why, and
/// folders without a workspace – then the button runs it again with
/// apply:true. Branches go only under the Landed rule; orphans are listed,
/// never deleted. A plain table: names in SF Pro, no colored words.
///
/// The purge section below it (off until turned on) lists the archives
/// older than its own age; with it on the button asks once, since a purge
/// cannot be undone, and Close is the default. The sheet follows the
/// project in view, as Workspace › Fetch does. The state is a `PruneModel`.
struct PruneSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var prune: PruneModel?
    @State private var confirming = false
    /// The project's name for the title, nil on All Projects.
    private let scopeName: String?

    init() { scopeName = nil }

    /// The sheet with given data (the gallery).
    init(staged report: WorkspacePruneResult, purge: [PurgeItem] = [], purgeOn: Bool = false, days: Int = PruneChoices.defaultPruneDays,
         purgeDays: Int = PruneChoices.defaultPurgeDays, project: String? = nil) {
        scopeName = project
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _prune = State(initialValue: PruneModel(model: m, staged: report, purge: purge, purgeOn: purgeOn, days: days, purgeDays: purgeDays, project: project ?? ""))
    }

    var body: some View {
        if let p = prune {
            content(p)
        } else {
            // The scope is the project in view when the sheet opens.
            Color.clear.frame(width: 1, height: 1).onAppear { prune = PruneModel(model: model, project: model.pruneScope?.id ?? "") }
        }
    }

    private func content(_ p: PruneModel) -> some View {
        @Bindable var p = p
        return VStack(alignment: .leading, spacing: Space.s4) {
            title(p).font(.style(.title)).accessibilityAddTraits(.isHeader)
            HStack(spacing: Space.s2) {
                Text("Older than", comment: "Prune sheet: unused workspaces older than")
                agePicker($p.days, label: Text("Older than", comment: "Prune sheet: unused workspaces older than"))
                    .disabled(p.locked)
                    .accessibilityIdentifier("prune.age")
                Spacer()
                Text(p.applied ? String(localized: "pruned – the table shows what happened", comment: "Prune sheet: after Prune")
                               : String(localized: "report – nothing changes until you press Prune", comment: "Prune sheet"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            Toggle(isOn: $p.stop) {
                TextRuns()
                    .adding(String(localized: "Stop agents that wait for you", comment: "Prune sheet: the checkbox"), Palette.ink)
                    .adding(" " + String(localized: "an agent mid-turn or an open approval keeps its workspace", comment: "Prune sheet: what the checkbox leaves alone"), Palette.dim, font: .style(.meta))
                    .text
            }
            .toggleStyle(.checkbox)
            .disabled(p.locked)
            table(p)
            if let orphans = p.report?.orphans, !orphans.isEmpty {
                TextRuns()
                    .adding(String(localized: "Orphaned folders (never deleted):", comment: "Prune sheet") + " ", Palette.dim)
                    .adding(orphans.map { ($0 as NSString).abbreviatingWithTildeInPath }.joined(separator: ", "), Palette.dim, font: .style(.code))
                    .text
                    .font(.style(.meta))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let refusal = p.refusal { RefusalList(refusals: ["": refusal]) }
            Divider()
            purgeSection(p)
            buttons(p)
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 900, height: 640)
        .interactiveDismissDisabled(p.running)
        .task(id: "\(p.days) \(p.stop)") { await p.loadReport() }
        // The cutoff is fixed whenever a report is made, so it follows the
        // prune report's inputs as well as its own age.
        .task(id: "\(p.days) \(p.stop) \(p.purgeDays)") { await p.loadPurge() }
        .alert(Self.alertTitle(prune: p.prunable, purge: p.purgeable, action: p.action), isPresented: $confirming) {
            Button(role: .cancel) {} label: { Text("Cancel", comment: "Button") }
            Button(role: .destructive) { Task { await p.run() } } label: {
                p.action.prunes ? Text("Prune and Purge", comment: "Prune sheet: the alert's button") : PurgeManySheet.button(p.purgeable)
            }
        } message: {
            Self.alertMessage(prune: p.prunable, purge: p.purgeable, action: p.action)
        }
    }

    private func title(_ p: PruneModel) -> Text {
        if let name = scopeName ?? (p.project.isEmpty ? nil : model.projectName(p.project)) {
            return Text("Prune Workspaces in \(name)", comment: "Prune sheet: title when narrowed to one project")
        }
        return Text("Prune Workspaces", comment: "Prune sheet: title")
    }

    /// An age pop-up: 1, 7, 14, 30, 90 days.
    private func agePicker(_ selection: Binding<Int>, label: Text) -> some View {
        Picker(selection: selection) {
            ForEach(PruneChoices.ages, id: \.self) { d in Text("\(d) days", comment: "Prune sheet: an age").tag(d) }
        } label: {
            label
        }
        .labelsHidden()
        .fixedSize()
    }

    // MARK: The purge section

    private func purgeSection(_ p: PruneModel) -> some View {
        @Bindable var p = p
        return VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: Space.s2) {
                Toggle(isOn: $p.purgeOn) {
                    Text("Also purge histories archived more than", comment: "Prune sheet: the purge section's checkbox")
                        .foregroundStyle(p.purgeOn ? Palette.ink : Palette.dim)
                }
                .toggleStyle(.checkbox)
                .disabled(p.locked)
                // The whole sentence with its age, which sits in a pop-up beside it.
                .accessibilityLabel(Text("Also purge histories archived more than \(p.purgeDays) days ago", comment: "Prune sheet: the purge checkbox for VoiceOver"))
                .accessibilityIdentifier("prune.purge.toggle")
                agePicker($p.purgeDays, label: Text("Purge age", comment: "Prune sheet: the purge pop-up for VoiceOver"))
                    .disabled(p.locked)
                    .accessibilityIdentifier("prune.purge.age")
                Text("ago", comment: "Prune sheet: after the purge age").foregroundStyle(p.purgeOn ? Palette.ink : Palette.dim).accessibilityHidden(true)
                Spacer()
                if p.purgeLoading { ProgressView().controlSize(.small) } else if p.purgeRefusal == nil { countText(p) }
            }
            .lineLimit(1)
            if let refusal = p.purgeRefusal {
                RefusalList(refusals: ["": refusal]).padding(.leading, Self.indent)
            } else if p.purgeOn, !p.purgeLoading, let list = p.purgeList {
                if list.isEmpty {
                    Text("no archive was archived that long ago", comment: "Prune sheet: the purge section is on and no archive is that old")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .padding(.leading, Self.indent)
                } else {
                    archives(list, p)
                }
            }
        }
    }

    /// The width of a checkbox and its gap: what sits under it lines up
    /// with its label.
    private static let indent: CGFloat = 26

    /// “3 archives” with the section on, “3 archives that old” while it is off.
    @ViewBuilder private func countText(_ p: PruneModel) -> some View {
        let n = p.purgeable
        Group {
            if n == 0 {
                if !p.purgeOn { Text("no archives that old", comment: "Prune sheet: the purge section is off and no archive is that old") }
            } else if p.purgeOn {
                Text("\(n) archives", comment: "Prune sheet: how many archives the purge takes")
            } else {
                Text("\(n) archives that old", comment: "Prune sheet: how many archives the purge would take, section off")
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .accessibilityIdentifier("prune.purge.count")
    }

    /// Each archive the purge takes, in the words of Purge N Histories: past
    /// five lines the list scrolls in place; every archive is listed.
    private func archives(_ list: [PurgeItem], _ p: PruneModel) -> some View {
        VStack(alignment: .leading, spacing: Self.listGap) {
            ScrollView {
                VStack(alignment: .leading, spacing: Self.listGap) {
                    ForEach(list, id: \.id) { item in line(item, p) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: Self.visibleLines * 20 + (Self.visibleLines - 1) * (Self.listGap))
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("prune.purge.list")
            Text("removes their sessions, turn history and snapshots for good; branches and their commits stay", comment: "Prune sheet: what the purge removes")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .padding(.leading, Self.indent)
    }

    private static let visibleLines: CGFloat = 5
    private static let listGap: CGFloat = 6

    private func line(_ item: PurgeItem, _ p: PruneModel) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: p.purgeErrors[item.id] == nil ? Palette.gray : Palette.red, size: Layout.smallDot)
            Text(verbatim: PruneModel.name(item)).fontWeight(.medium).lineLimit(1)
            if p.purging == item.id { ProgressView().controlSize(.small) }
            Self.facts(item).font(.style(.meta)).lineLimit(1)
            Spacer(minLength: 0)
            if p.purgedIDs.contains(item.id) {
                Text("purged", comment: "Prune sheet: an archive's history went").font(.style(.meta)).foregroundStyle(Palette.dim)
            } else if let why = p.purgeErrors[item.id] {
                Text(verbatim: why).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
        }
        .accessibilityElement(children: .combine)
    }

    /// “archived 14 Nov · 2 runs · sulky/checkout-v1 deleted”.
    static func facts(_ item: PurgeItem) -> Text {
        var out = TextRuns()
        out.add(String(localized: "archived \(ArchivedDay.text(item.archivedAt))", comment: "History header: the day the workspace was archived"), Palette.dim)
        out.add(" · " + String(localized: "\(item.runs) runs", comment: "History header: how many runs the archived workspace had"), Palette.dim)
        for b in PruneChoices.branches(item) {
            out.add(" · ", Palette.dim)
            out.add(b.name, Palette.dim, font: .style(.code))
            out.add(" " + (b.kept ? String(localized: "kept", comment: "History: the archived workspace's branch still exists")
                                  : String(localized: "deleted", comment: "History: the archived workspace's branch was deleted")), Palette.dim)
        }
        return out.text
    }

    // MARK: Buttons and the alert

    private func buttons(_ p: PruneModel) -> some View {
        let action = p.action
        return HStack {
            Spacer()
            // A purge is final, so with it in play ↩ belongs to Close.
            Button { dismiss() } label: { Text("Close", comment: "Button") }
                .keyboardShortcut(action.asks ? .defaultAction : .cancelAction)
                .disabled(p.running)
                .accessibilityIdentifier("prune.close")
            if !p.applied {
                let button = Button {
                    if action.asks { confirming = true } else { Task { await p.run() } }
                } label: { Self.primaryLabel(action, prunable: p.prunable, purgeable: p.purgeable) }
                    .disabled(p.running || action == .none)
                    .accessibilityIdentifier("prune.primary")
                // No shortcut on a button that purges.
                if action.asks { button } else { button.keyboardShortcut(.defaultAction) }
            }
        }
    }

    /// The button's words: “Prune 4 Workspaces”, “Prune and Purge…” (no
    /// counts; the section and the alert count), “Purge 3 Histories…”.
    static func primaryLabel(_ action: PruneChoices.Action, prunable: Int, purgeable: Int) -> Text {
        switch action {
        case .pruneAndPurge: Text("Prune and Purge…", comment: "Prune sheet: the button when the purge section is on")
        case .purgeOnly: PurgeManySheet.menuTitle(purgeable)
        case .prune, .none: Text("Prune \(prunable) Workspaces", comment: "Prune sheet: the button")
        }
    }

    /// “Prune 4 Workspaces and Purge 3 Histories?”, one step's title alone.
    static func alertTitle(prune n: Int, purge m: Int, action: PruneChoices.Action) -> Text {
        guard action != .purgeOnly else { return PurgeManySheet.title(m) }
        switch (n == 1, m == 1) {
        case (true, true): return Text("Prune 1 Workspace and Purge 1 History?", comment: "Prune sheet: the alert's title")
        case (true, false): return Text("Prune 1 Workspace and Purge \(m) Histories?", comment: "Prune sheet: the alert's title")
        case (false, true): return Text("Prune \(n) Workspaces and Purge 1 History?", comment: "Prune sheet: the alert's title")
        case (false, false): return Text("Prune \(n) Workspaces and Purge \(m) Histories?", comment: "Prune sheet: the alert's title")
        }
    }

    /// A line for each step: what prune does (Restore undoes it), what the
    /// purge removes (nothing undoes it).
    static func alertMessage(prune n: Int, purge m: Int, action: PruneChoices.Action) -> Text {
        let purgeLine = (m == 1 ? String(localized: "Purge the history of 1 archive.", comment: "Prune sheet: the alert's purge line")
                                : String(localized: "Purge the history of \(m) archives.", comment: "Prune sheet: the alert's purge line"))
            + " " + (m == 1 ? String(localized: "Its sessions, turn history and snapshots go for good; its branches and their commits stay.", comment: "Prune sheet: the alert's purge line, what goes, one archive")
                            : String(localized: "Their sessions, turn history and snapshots go for good; branches and their commits stay.", comment: "Prune sheet: the alert's purge line, what goes"))
        guard action.prunes else { return Text(verbatim: purgeLine) }
        let pruneLine = (n == 1 ? String(localized: "Archive 1 workspace.", comment: "Prune sheet: the alert's prune line")
                                : String(localized: "Archive \(n) workspaces.", comment: "Prune sheet: the alert's prune line"))
            + " " + String(localized: "Landed branches are deleted; Restore brings a workspace back.", comment: "Prune sheet: the alert's prune line, what happens")
        return Text(verbatim: pruneLine + "\n" + purgeLine)
    }

    // MARK: The table

    private func table(_ p: PruneModel) -> some View {
        let items = p.report?.items ?? []
        return ScrollView {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 0) {
                GridRow {
                    head(LocalizedStringResource("Workspace", comment: "Prune sheet: column"))
                    head(LocalizedStringResource("Reason", comment: "Prune sheet: column"))
                    head(LocalizedStringResource("Branch", comment: "Prune sheet: column"))
                    head(LocalizedStringResource("Result", comment: "Prune sheet: column"))
                }
                Divider()
                ForEach(items, id: \.workspace) { item in
                    let kept = !item.keep.isEmpty
                    GridRow {
                        Text(verbatim: item.workspace).foregroundStyle(kept ? Palette.dim : Palette.ink).fontWeight(kept ? .regular : .medium)
                        // A kept one says why it stays, in the app's words.
                        Text(verbatim: Self.reasonWords(item)).foregroundStyle(kept ? Palette.dim : Palette.ink)
                        Text(verbatim: kept ? "" : String(localized: "landed – deleted", comment: "Prune sheet: the branch of a pruned workspace"))
                        Text(verbatim: result(item)).foregroundStyle(kept ? Palette.dim : Palette.ink)
                    }
                    .padding(.vertical, 9)
                    .accessibilityElement(children: .combine)
                    Divider()
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if p.report != nil, items.isEmpty {
                Text("Nothing to prune: no workspace has landed or stayed unused that long.", comment: "Prune sheet: an empty report")
                    .foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, Space.s3)
            } else if p.report == nil, p.refusal == nil {
                ProgressView().controlSize(.small).padding(.vertical, Space.s3)
            }
        }
        .scrollBounceBehavior(.basedOnSize)
    }

    private func head(_ title: LocalizedStringResource) -> some View {
        Text(title).font(.style(.meta)).foregroundStyle(Palette.dim).padding(.bottom, 6)
    }

    /// The Reason column: why it goes (“pull request merged · agent waits,
    /// stops”), or why it stays – with an agent, the reason it would go for
    /// before the agent (“branch merged · agent working”).
    static func reasonWords(_ item: PruneItem) -> String {
        if item.keep.isEmpty {
            return item.stops ? item.reason + " · " + String(localized: "agent waits, stops", comment: "Prune sheet: the agent waits and prune stops it") : item.reason
        }
        let words = keepWords(item.keep)
        return agentKeeps.contains(item.keep) && !item.reason.isEmpty ? item.reason + " · " + words : words
    }

    /// The `keep`s of an agent that stays (with stop).
    private static let agentKeeps: Set<String> = ["agent working", "approval waits", "handed off"]

    /// Why a workspace stays: the daemon's `keep` is API text (“session
    /// active”), shown in the interface's words and language; an unknown
    /// one as the daemon sent it.
    static func keepWords(_ keep: String) -> String {
        let unmerged = "commits not merged in "
        switch keep {
        case "session active": return String(localized: "agent running", comment: "Prune sheet: a workspace stays while its agent runs")
        case "agent working": return String(localized: "agent working", comment: "Prune sheet: a workspace stays while its agent is mid-turn")
        case "approval waits": return String(localized: "an approval waits", comment: "Prune sheet: a workspace stays while an approval is open")
        case "handed off": return String(localized: "handed off to your terminal", comment: "Prune sheet: a workspace stays while its agent runs in your terminal")
        case "uncommitted changes": return String(localized: "uncommitted changes", comment: "Prune sheet: a workspace stays for its uncommitted changes")
        case let k where k.hasPrefix(unmerged):
            let repo = String(k.dropFirst(unmerged.count))
            return String(localized: "commits not merged in \(repo)", comment: "Prune sheet: a workspace stays for commits of a repo not in its base")
        default: return keep
        }
    }

    private func result(_ item: PruneItem) -> String {
        if !item.keep.isEmpty { return String(localized: "keep", comment: "Prune sheet: a workspace that stays") }
        if !item.error.isEmpty { return item.error }
        if item.done { return String(localized: "archived", comment: "Prune sheet: done") }
        return String(localized: "archive", comment: "Prune sheet: what Prune will do")
    }
}
