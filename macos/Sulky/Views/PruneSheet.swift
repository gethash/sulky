import SulkyKit
import SwiftUI

/// Workspace › Prune…: `workspace.prune` with apply:false shows
/// the report – what would be archived and why, what stays and why, and
/// folders without a workspace – then the button runs it again with
/// apply:true. Branches go only under the Landed rule; orphans are listed,
/// never deleted. A plain table: names in SF Pro, no colored words.
struct PruneSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var days = 14
    /// Stop agents that wait for you: on, a workspace whose
    /// agent only waits is pruned too, its agent stopped first.
    @State private var stop = true
    @State private var report: WorkspacePruneResult?
    @State private var refusal: String?
    @State private var busy = false
    /// The newest call: an older one that ends later changes nothing.
    @State private var generation = 0
    private let staged: Bool

    init() { staged = false }

    /// The sheet with a given report (the gallery).
    init(staged report: WorkspacePruneResult) {
        staged = true
        _report = State(initialValue: report)
    }

    private static let ages = [7, 14, 30, 90]

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Text("Prune Workspaces", comment: "Prune sheet: title").font(.style(.title))
            HStack(spacing: Space.s2) {
                Text("Older than", comment: "Prune sheet: unused workspaces older than")
                Picker(selection: $days) {
                    ForEach(Self.ages, id: \.self) { d in Text("\(d) days", comment: "Prune sheet: an age").tag(d) }
                } label: {
                    Text("Older than", comment: "Prune sheet: unused workspaces older than")
                }
                .labelsHidden()
                .fixedSize()
                .disabled(report?.applied == true || (busy && report != nil))
                Spacer()
                Text(report?.applied == true ? String(localized: "pruned – the table shows what happened", comment: "Prune sheet: after Prune")
                                            : String(localized: "report – nothing changes until you press Prune", comment: "Prune sheet"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            Toggle(isOn: $stop) {
                TextRuns()
                    .adding(String(localized: "Stop agents that wait for you", comment: "Prune sheet: the checkbox"), Palette.ink)
                    .adding(" " + String(localized: "an agent mid-turn or an open approval keeps its workspace", comment: "Prune sheet: what the checkbox leaves alone"), Palette.dim, font: .style(.meta))
                    .text
            }
            .toggleStyle(.checkbox)
            .disabled(report?.applied == true || (busy && report != nil))
            table
            if let orphans = report?.orphans, !orphans.isEmpty {
                TextRuns()
                    .adding(String(localized: "Orphaned folders (never deleted):", comment: "Prune sheet") + " ", Palette.dim)
                    .adding(orphans.map { ($0 as NSString).abbreviatingWithTildeInPath }.joined(separator: ", "), Palette.dim, font: .style(.code))
                    .text
                    .font(.style(.meta))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let refusal { RefusalList(refusals: ["": refusal]) }
            Spacer(minLength: 0)
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Close", comment: "Button") }.keyboardShortcut(.cancelAction)
                if report?.applied != true {
                    Button { Task { await prune(apply: true) } } label: {
                        Text("Prune \(prunable) Workspaces", comment: "Prune sheet: the button")
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || prunable == 0)
                }
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 900, height: 490)
        .task(id: "\(days) \(stop)") { await prune(apply: false) }
    }

    /// What Prune archives: an item nothing keeps.
    private var prunable: Int { (report?.items ?? []).filter { $0.keep.isEmpty }.count }

    private var table: some View {
        let items = report?.items ?? []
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
            if report != nil, items.isEmpty {
                Text("Nothing to prune: no workspace has landed or stayed unused that long.", comment: "Prune sheet: an empty report")
                    .foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, Space.s3)
            } else if report == nil, refusal == nil {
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

    private func prune(apply: Bool) async {
        guard !staged else { return }
        generation += 1
        let g = generation
        // A report for another age is not this one's: Prune waits for it.
        if !apply { report = nil }
        busy = true
        do {
            let r = try await model.client.call(SulkyMethods.workspacePrune, WorkspacePruneParams(olderThan: "\(days)d", apply: apply, stop: stop))
            guard g == generation else { return }
            busy = false
            report = r
            refusal = nil
            if apply {
                let done = r.items.filter(\.done).count
                let failed = r.items.filter { !$0.error.isEmpty }.count
                model.show(ok: failed == 0, failed == 0 ? String(localized: "pruned: \(done) archived", comment: "Result line")
                                                        : String(localized: "pruned: \(done) archived, \(failed) failed", comment: "Result line"))
            }
        } catch is CancellationError {
            if g == generation { busy = false }
        } catch {
            guard g == generation else { return }
            busy = false
            let e = SulkyError(error)
            refusal = e.isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : e.description
        }
    }
}
