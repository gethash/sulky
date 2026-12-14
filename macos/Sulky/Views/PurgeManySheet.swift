import SulkyKit
import SwiftUI

/// Purge N Histories… (the rows' menu or the placeholder, with several
/// archived workspaces selected): what goes, and one line per archive with
/// the day it was archived, its runs and its branch. Purging cannot be
/// undone, so Cancel is the default button (↩ and esc cancel) and the
/// action has no shortcut. The state is a `PurgeManyModel`.
struct PurgeManySheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let workspaces: [Workspace]
    /// The gallery's state; the app's lives here.
    @State private var stagedModel: PurgeManyModel?
    @State private var liveModel: PurgeManyModel?

    init(workspaces: [Workspace]) {
        self.workspaces = workspaces
    }

    /// The sheet with given data (the gallery).
    init(staged workspaces: [Workspace], runs: [String: Int]) {
        self.workspaces = workspaces
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _stagedModel = State(initialValue: PurgeManyModel(model: m, staged: workspaces, runs: runs))
    }

    var body: some View {
        if let p = stagedModel ?? liveModel {
            content(p)
        } else {
            Color.clear.frame(width: 1, height: 1).onAppear { liveModel = PurgeManyModel(model: model, workspaces: workspaces) }
        }
    }

    private func content(_ p: PurgeManyModel) -> some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Self.title(p.count).font(.style(.title))
                .accessibilityAddTraits(.isHeader)
            Text("This permanently removes each archived workspace’s sessions, turn history and snapshots. Their branches and the commits on them stay.",
                 comment: "Purge N Histories sheet describes what is removed")
                .foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("purge.many.details")
            ScrollView {
                VStack(alignment: .leading, spacing: Space.s2) {
                    ForEach(p.workspaces, id: \.id) { w in line(w, p) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: 300)
            .fixedSize(horizontal: false, vertical: true)
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }
                    .keyboardShortcut(.defaultAction)
                    .disabled(p.busy)
                    .accessibilityIdentifier("purge.many.cancel")
                Button(role: .destructive) { Task { if await p.purge() { dismiss() } } } label: { Self.button(p.count) }
                    .disabled(!p.canPurge)
                    .accessibilityIdentifier("purge.many.confirm")
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 560)
        .interactiveDismissDisabled(p.busy)
        .task { await p.load() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("purge.many.sheet")
    }

    /// One archive: its title, then “archived 3 Dec · 2 runs · sulky/tax-export kept”.
    private func line(_ w: Workspace, _ p: PurgeManyModel) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: Palette.gray, size: Layout.smallDot)
            Text(verbatim: w.displayTitle).fontWeight(.medium).lineLimit(1)
            if p.running == w.id { ProgressView().controlSize(.small) }
            Self.facts(w, runs: p.runs[w.id]).font(.style(.meta)).lineLimit(1)
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
    }

    /// “archived 3 Dec · 2 runs · sulky/tax-export kept”: what the client
    /// knows; the runs follow once the daemon said, a direct workspace has
    /// no branch.
    static func facts(_ w: Workspace, runs: Int?) -> Text {
        var out = TextRuns()
        out.add(String(localized: "archived \(ArchivedDay.text(w.archivedAt))", comment: "History header: the day the workspace was archived"), Palette.dim)
        if let runs {
            out.add(" · " + String(localized: "\(runs) runs", comment: "History header: how many runs the archived workspace had"), Palette.dim)
        }
        if let b = HistoryBranch(w, commits: nil) {
            out.add(" · ", Palette.dim)
            out.add(b.name, Palette.dim, font: .style(.code))
            out.add(" " + (b.kept ? String(localized: "kept", comment: "History: the archived workspace's branch still exists")
                                  : String(localized: "deleted", comment: "History: the archived workspace's branch was deleted")), Palette.dim)
        }
        return out.text
    }

    /// “Purge 3 Histories?”.
    static func title(_ n: Int) -> Text {
        n == 1 ? Text("Purge 1 History?", comment: "Purge N Histories sheet: title, one") : Text("Purge \(n) Histories?", comment: "Purge N Histories sheet: title")
    }

    /// “Purge 3 Histories”.
    static func button(_ n: Int) -> Text {
        n == 1 ? Text("Purge 1 History", comment: "Purge N Histories sheet: the button, one") : Text("Purge \(n) Histories", comment: "Purge N Histories sheet: the button")
    }

    /// “Purge 3 Histories…”, in the menu and the placeholder.
    static func menuTitle(_ n: Int) -> Text {
        n == 1 ? Text("Purge 1 History…", comment: "Menu and placeholder: Purge N, one") : Text("Purge \(n) Histories…", comment: "Menu and placeholder: Purge N")
    }
}
