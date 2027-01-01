import AppKit
import SulkyKit
import SwiftUI

/// Lookups in the board snapshot and the inbox, and moving between
/// what they list.
extension AppModel {
    /// The sidebar lists transcript hits: a query, in the Inbox.
    var showsHits: Bool { view == .inbox && !transcriptSearch.query.isEmpty }

    /// Opens a transcript hit: the workspace in the Inbox, scrolled to the
    /// entry, when the hit is in its current session; else in a sheet.
    func openHit(_ hit: SearchHit) {
        if let i = transcriptSearch.hits.firstIndex(of: hit) { transcriptSearch.selected = i }
        if !hit.archived, let row = row(for: hit.workspace), row.workspace.id == hit.workspaceId || hit.workspaceId.isEmpty,
           row.session?.id == hit.sessionId {
            view = .inbox
            choose(.entry(hit.workspace))
            session.reveal(seq: hit.seq, words: hit.matchedWords)
        } else {
            hitPeek = hit
        }
    }

    /// Board rows of a project that match the search (ref, title, last
    /// summary); all of them with `matching` false. In the order of every
    /// list of workspaces: `main` first, then newest first (`WorkspaceOrder`);
    /// urgency orders only Needs you.
    func rows(of project: String, matching: Bool = true) -> [BoardRow] {
        let rows = boardIndex.byProject[project] ?? []
        let q = matching ? search.trimmingCharacters(in: .whitespaces).lowercased() : ""
        guard !q.isEmpty else { return rows }
        // Filtering the sorted list keeps the order: the sort is stable.
        return rows.filter { "\($0.ref) \($0.workspace.title) \($0.session?.lastSummary ?? "")".lowercased().contains(q) }
    }

    /// Running, starting and handed-off sessions that do not wait for you:
    /// the sidebar's Working section, in the board's order.
    var working: [BoardRow] {
        let waiting = Set(active.map(\.workspace))
        return (status?.rows ?? []).filter { row in
            guard let s = row.session, !waiting.contains(row.ref) else { return false }
            return [SessionState.running, SessionState.starting, SessionState.external].contains(s.state)
        }
    }

    /// The number of a project's workspaces.
    func workspaceCount(of project: String) -> Int {
        boardIndex.byProject[project]?.count ?? 0
    }

    /// Active sessions, for the daemon line.
    var activeSessions: Int { (status?.rows ?? []).filter { $0.session?.isActive == true }.count }

    func row(for ref: String?) -> BoardRow? {
        guard let ref else { return nil }
        return boardIndex.byRef[ref]
    }

    /// Display the workspace title when available, falling back to its
    /// short name.
    func title(of ref: String) -> String {
        row(for: ref)?.workspace.displayTitle ?? shortName(ref)
    }

    var selectedRow: BoardRow? { row(for: selectedRef) }

    /// The project of what is selected: a project row, or the selected
    /// workspace's project.
    var selectedProjectID: String? {
        if case .project(let id) = selection { return id }
        return selectedRow?.project.id
    }

    // MARK: View and scope

    /// The project the view shown is narrowed to: none in the Inbox, nor
    /// for a scope whose project is gone.
    var narrowedProject: ProjectSummary? {
        guard view.narrows, let id = scope else { return nil }
        return projects.first { $0.id == id }
    }

    /// A project as the interface names it: its name, else its id.
    func projectName(_ id: String) -> String {
        guard let p = projects.first(where: { $0.id == id }), !p.name.isEmpty else { return id }
        return p.name
    }

    /// Narrows Board, Git and Activity to a project, nil widens to every
    /// project: a click or ↩ on a project row, ⌘↓, a Board column's head,
    /// the toolbar's pop-up, Go › Project. From the Inbox a project opens
    /// its Board; in Board, Git and Activity the view stays.
    func narrow(to project: String?) {
        go(view == .inbox && project != nil ? .board : view, scope: project)
    }

    /// Narrow to Project: ⌘↓ (Go menu) and the project row's menu. A click
    /// or ↩ on a project row opens its folder instead (`openFolder`).
    func openProjectDetail() {
        guard let id = selectedProjectID else { return }
        narrow(to: id)
    }

    /// Esc in Board, Git or Activity: every project again.
    func widen() {
        if scope != nil { scope = nil }
    }

    /// ⇧⌘[ / ⇧⌘]: the capsule's previous or next view, wrapping (⌘[ stays
    /// Back).
    func stepView(_ by: Int) {
        let all = MainView.allCases
        let i = all.firstIndex(of: view) ?? 0
        view = all[(i + by + all.count) % all.count]
    }

    /// The view and the scope at once: one step back, not two.
    func go(_ v: MainView, scope s: String?) {
        let from = ViewScope(view: view, scope: scope)
        quietly {
            scope = s
            view = v
        }
        remember(from)
    }

    /// ⌘[ (Go › Back): what the window showed before, and the workspace
    /// a jump left (`jump(to:)`).
    func goBack() {
        guard let last = backStack.popLast() else { return }
        quietly {
            scope = last.scope
            view = last.view
        }
        if let ref = last.ref, ref != selectedRef, row(for: ref) != nil {
            choose(.entry(ref))
        }
    }

    /// Opens another workspace from this one's header (Started, Started
    /// by) in the Inbox: Back comes back to this one.
    func jump(to ref: String) {
        let from = ViewScope(view: view, scope: scope, ref: selectedRef)
        quietly { view = .inbox }
        if from.ref != ref || from.shown != ViewScope(view: view, scope: scope).shown, backStack.last != from {
            backStack.append(from)
            if backStack.count > 20 { backStack.removeFirst(backStack.count - 20) }
        }
        choose(.entry(ref))
    }

    /// Sets view or scope without a step back (restoring a window).
    func quietly(_ change: () -> Void) {
        let was = navigatingQuietly
        navigatingQuietly = true
        change()
        navigatingQuietly = was
    }

    /// A step back to `from`, when what shows changed; consecutive
    /// duplicates fold into one.
    func remember(_ from: ViewScope) {
        guard !navigatingQuietly, from.shown != ViewScope(view: view, scope: scope).shown else { return }
        if backStack.last == from { return }
        backStack.append(from)
        if backStack.count > 20 { backStack.removeFirst(backStack.count - 20) }
    }

    func entry(for ref: String?) -> InboxEntry? {
        inbox.first { $0.workspace == ref && !$0.isSnoozed } ?? inbox.first { $0.workspace == ref }
    }

    /// The next waiting item after the selected one (n, ⌘J, the global
    /// hotkey): the rows of the split, in the sidebar's order.
    func nextWaiting() {
        // What needs you in the split; a split of only pull requests ready
        // to merge still steps through them.
        let waiting = listed.filter(\.needsYou)
        let rows = waiting.isEmpty ? listed : waiting
        guard !rows.isEmpty else {
            show(ok: true, String(localized: "nothing waits for you"))
            return
        }
        view = .inbox
        let i = selectedEntry.flatMap { c in rows.firstIndex { $0.id == c.id && $0.workspace == c.workspace } }
        let next = rows[i.map { ($0 + 1) % rows.count } ?? 0]
        // n reaches every child: a folded group unfolds around it.
        revealInGroup(next)
        selectedEntryID = next.id
        selection = .entry(next.workspace)
    }

    /// The projects in the person's layout (`status.projects` arrives in
    /// it): the ungrouped, then each group's. Every list of projects
    /// follows this order.
    var projects: [ProjectSummary] { status?.projects ?? [] }

    /// The same projects as sections: the ungrouped and the groups.
    var sidebarLayout: SidebarLayout { SidebarLayout(projects: projects) }
}

/// One board's lookups, built once per board instead of a scan of every
/// row per call: the sidebar asks for each project's rows and for rows by
/// ref many times while it draws, and the board changes far less often.
struct BoardIndex {
    /// Each project's rows in the workspaces' order (`WorkspaceOrder`).
    let byProject: [String: [BoardRow]]
    /// Every row by ref; the first of two with the same ref.
    let byRef: [String: BoardRow]

    init(_ rows: [BoardRow]) {
        byRef = Dictionary(rows.map { ($0.ref, $0) }, uniquingKeysWith: { first, _ in first })
        // Grouping keeps the daemon's order within a project, which the
        // stable sort keeps for equal keys.
        byProject = Dictionary(grouping: rows, by: \.project.id).mapValues { project in
            WorkspaceOrder.sorted(project, isMain: { $0.workspace.isMain }, createdAt: { $0.workspace.createdAt }, ref: { $0.ref })
        }
    }
}
