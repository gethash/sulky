import SulkyKit
import SwiftUI

/// A planner's group row in Needs you (board 216, issue #36 A): what the
/// row shows, and the id the list keys it by.
struct InboxGroupRow: Identifiable, Equatable {
    /// The list section and the planner: with the splits on a planner can
    /// have a group in Approve and another in Ask.
    let id: String
    /// The planner's workspace ref: the key its fold is remembered under.
    let planner: String
    /// The planner's title, also while it is archived.
    let title: String
    /// How many started workspaces wait.
    let total: Int
    /// By state, most urgent first.
    let counts: [InboxGroups.Count]
    let isOpen: Bool

    /// The most urgent child's state: the row's dot.
    var lead: String? { counts.first?.state }

    /// “2 approval · 2 wait”: the project row's own words for what waits
    /// (“2 wait”) and the state words of the other kinds, left out at zero.
    var words: String { counts.map { Self.word($0) }.joined(separator: " · ") }

    static func word(_ c: InboxGroups.Count) -> String {
        if c.state == SessionState.awaitingInput { return ProjectRollup.word(.waits, c.count) }
        return "\(c.count) \(String(localized: StateStyle(c.state).word))"
    }

    /// “Plan the checkout rework, 4 started workspaces need you, 2
    /// approval, 2 wait”: the tooltip's head and VoiceOver's label.
    var head: String {
        String(localized: "\(total) started workspaces need you", comment: "Needs you: a planner's group row, its tooltip and VoiceOver: how many of the workspaces it started wait")
    }

    var spoken: String {
        ([title, head] + counts.map { Self.word($0) }).joined(separator: ", ")
    }
}

/// A row of the Needs-you list as the sidebar shows it.
enum InboxListRow: Identifiable {
    case entry(InboxEntry, nested: Bool)
    case group(InboxGroupRow)

    var id: String {
        switch self {
        case .entry(let e, _): "entry:" + e.rowID
        case .group(let g): "group:" + g.id
        }
    }
}

/// One list of Needs you as the sidebar draws it: its tag, and its entries
/// in the list's order. A section groups on its own.
struct InboxSection {
    let tag: String
    let entries: [InboxEntry]

    static func tag(_ k: InboxKind) -> String {
        switch k {
        case .approve: "approve"
        case .ask: "ask"
        case .review: "review"
        }
    }
}

extension AppModel {
    // MARK: Sections and rows

    /// The lists the sidebar draws: one per kind under All with the splits
    /// on, the split's own, or Needs you and Review. Their entries, joined,
    /// are `listed`.
    var listedSections: [InboxSection] {
        let listed = listed
        if showsSplits, effectiveSplit == .all {
            return InboxKind.allCases.compactMap { k in
                let entries = listed.filter { InboxKind.of($0) == k }
                return entries.isEmpty ? nil : InboxSection(tag: InboxSection.tag(k), entries: entries)
            }
        }
        if showsSplits, let k = effectiveSplit.kind { return [InboxSection(tag: InboxSection.tag(k), entries: listed)] }
        return [InboxSection(tag: "waiting", entries: listed.filter(\.needsYou)), InboxSection(tag: "ready", entries: listed.filter { !$0.needsYou })]
    }

    /// The planner whose group this entry can be in: its workspace was
    /// started by an agent and it needs you. Review entries (a finished
    /// turn, a proposed pull request or workspace) never group.
    func planner(of e: InboxEntry) -> String? {
        guard e.review == nil, e.needsYou else { return nil }
        let p = row(for: e.workspace)?.workspace.startedBy ?? ""
        return p.isEmpty || p == e.workspace ? nil : p
    }

    /// What an entry waits in, as a group counts it.
    func waitState(of e: InboxEntry) -> String {
        e.approvals.contains(where: \.isOpen) ? SessionState.needsApproval : e.state
    }

    /// One list as the sidebar shows it: its entries, a planner's two or
    /// more as a group row (children after it while it is open).
    func listRows(_ entries: [InboxEntry], section: String) -> [InboxListRow] {
        InboxGroups.rows(entries, planner: { planner(of: $0) }, state: { waitState(of: $0) }, order: Counts.order, open: openPlanners).map { row in
            switch row {
            case .entry(let e, let nested): .entry(e, nested: nested)
            case .group(let g): .group(InboxGroupRow(id: section + "|" + g.planner, planner: g.planner, title: plannerTitle(g.planner),
                                                     total: g.total, counts: g.counts, isOpen: g.isOpen))
            }
        }
    }

    /// Every row ↑↓ moves over in the lists above the projects: a folded
    /// group's children are not rows.
    var listedRows: [InboxListRow] {
        listedSections.flatMap { listRows($0.entries, section: $0.tag) }
    }

    /// A planner's title; an archived planner keeps its own.
    func plannerTitle(_ ref: String) -> String {
        if let w = row(for: ref)?.workspace { return w.displayTitle }
        let project = ref.split(separator: "/", maxSplits: 1).first.map(String.init) ?? ""
        if let w = archived[project]?.items.first(where: { $0.ref == ref }) { return w.displayTitle }
        return shortName(ref)
    }

    /// The group row with this id among the listed rows.
    func plannerGroup(_ id: String) -> InboxGroupRow? {
        for case .group(let g) in listedRows where g.id == id { return g }
        return nil
    }

    // MARK: Fold and select

    func togglePlanner(_ planner: String) {
        if openPlanners.contains(planner) { openPlanners.remove(planner) } else { openPlanners.insert(planner) }
    }

    /// Opens a group (→, ↩) or folds it (←).
    func setPlanner(_ planner: String, open: Bool) {
        if open { openPlanners.insert(planner) } else { openPlanners.remove(planner) }
    }

    /// The group row carries the selection; the detail keeps what it
    /// showed.
    func selectPlannerRow(_ id: String) {
        plannerRowID = id
    }

    /// The id of the group row an entry stands under (the planner has two
    /// or more entries in its section), nil for one that is a normal row.
    func groupRowID(of e: InboxEntry) -> String? {
        guard let p = planner(of: e) else { return nil }
        for s in listedSections where s.entries.contains(where: { $0.id == e.id && $0.workspace == e.workspace }) {
            if InboxGroups.planners(s.entries, planner: { planner(of: $0) }).contains(p) { return s.tag + "|" + p }
        }
        return nil
    }

    /// ← on a child: its group folds and its row carries the selection.
    /// False for an entry that is not in a group.
    func foldGroup(of e: InboxEntry) -> Bool {
        guard let id = groupRowID(of: e), let p = planner(of: e) else { return false }
        setPlanner(p, open: false)
        selectPlannerRow(id)
        return true
    }

    /// Whether an entry stands in a group that is folded: its row is not
    /// in the list.
    func hiddenInFoldedGroup(_ e: InboxEntry) -> Bool {
        guard let p = planner(of: e), !openPlanners.contains(p) else { return false }
        return groupRowID(of: e) != nil
    }

    /// An entry selected some other way than by its row (n, the peek, a
    /// notification) unfolds the group it hides in.
    func revealInGroup(_ e: InboxEntry) {
        guard hiddenInFoldedGroup(e), let p = planner(of: e) else { return }
        openPlanners.insert(p)
    }

    /// Open Planner: the planner's own workspace; an archived one opens its
    /// history.
    func openPlanner(_ ref: String) {
        if row(for: ref) != nil {
            openTreeRow(.workspace(ref))
            return
        }
        let project = ref.split(separator: "/", maxSplits: 1).first.map(String.init) ?? ""
        if let w = archived[project]?.items.first(where: { $0.ref == ref }) { openHistory(id: w.id, project: w.projectId) }
    }
}
