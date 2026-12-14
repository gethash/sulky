import AppKit
import SulkyKit
import SwiftUI

/// The person's project layout in the sidebar: groups, their folds, and the
/// moves (drag, menus, VoiceOver actions) that go to the daemon as
/// `project.arrange`. The pure rules are `ProjectArrangement`.
extension AppModel {
    /// The layout as ids, for the moves.
    var arrangement: ProjectArrangement { sidebarLayout.arrangement }

    /// The name a group made by a drop or New Group from Project starts
    /// with.
    static var newGroupName: String { String(localized: "New Group", comment: "Sidebar: the name of a group made by dropping a project on another, or by New Group from Project") }

    /// Whether the project's group is folded in the sidebar (the Board and
    /// the pickers ignore the fold).
    func groupFolded(_ project: ProjectSummary) -> Bool {
        !project.group.isEmpty && foldedGroups.contains(project.group)
    }

    func toggleGroupFold(_ name: String) {
        if foldedGroups.contains(name) {
            foldedGroups.remove(name)
            return
        }
        // Folding away the selected workspace or project moves the
        // selection to the group, so it never sits on a hidden row.
        if let id = selectedSidebarProject, projects.first(where: { $0.id == id })?.group == name, !showsHits {
            selectedEntryID = nil
            selectQuietly(.group(name))
        }
        foldedGroups.insert(name)
    }

    /// The project of the selected project or tree workspace row.
    private var selectedSidebarProject: String? {
        switch selection {
        case .project(let id)?: id
        case .entry(let ref)?: treeRef == ref || entry(for: ref) == nil ? row(for: ref)?.project.id : nil
        case .archived(_, let p)?, .archivedGroup(let p)?: p
        default: nil
        }
    }

    /// Sends a layout. The sidebar shows it at once; the daemon's answer is
    /// the truth: a refusal says why and the board is fetched again. Returns
    /// whether the daemon took it.
    @discardableResult
    func arrange(_ next: ProjectArrangement) async -> Bool {
        let before = arrangement
        guard next != before else { return true }
        applyLocally(next)
        guard await perform(SulkyMethods.projectArrange, next.params) != nil else {
            await reloadStatus()
            return false
        }
        await reloadStatus()
        return true
    }

    /// The projects of the board in `layout`'s order and groups, so the
    /// sidebar does not wait for the daemon.
    private func applyLocally(_ layout: ProjectArrangement) {
        let current = projects
        let byID = Dictionary(current.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var out: [ProjectSummary] = []
        func add(_ ids: [String], group: String) {
            for id in ids { if var p = byID[id] { p.group = group; out.append(p) } }
        }
        add(layout.ungrouped, group: "")
        for g in layout.groups { add(g.projects, group: g.name) }
        // A project the layout does not list keeps its place at the end.
        out += current.filter { p in !out.contains { $0.id == p.id } }
        showProjects(out)
    }

    // MARK: Moves

    /// Dropped onto a project row: a group of the two, named New Group,
    /// with its name open.
    func groupProjects(_ project: String, onto target: String) {
        let next = arrangement.grouping(project, onto: target, name: Self.newGroupName)
        openNewGroup(in: next)
    }

    /// New Group from Project.
    func newGroup(from project: String) {
        openNewGroup(in: arrangement.grouping(project, name: Self.newGroupName))
    }

    /// A layout that may have made a group (the first one): its name opens
    /// in place once the sidebar shows it.
    private func openNewGroup(in next: ProjectArrangement) {
        let old = Set(arrangement.groups.map(\.name))
        let made = next.groups.first.map(\.name).flatMap { old.contains($0) ? nil : $0 }
        Task {
            guard await arrange(next) else { return }
            if let made { renamingGroup = made }
        }
    }

    /// Rename… for a name typed: the group keeps its place, its fold and its
    /// selection. An empty or unchanged name leaves it; a name another
    /// group has, or one too long, says so.
    func renameGroup(_ old: String, to typed: String) {
        renamingGroup = nil
        let name = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, name != old else { return }
        let layout = arrangement
        guard let valid = layout.validName(name, renaming: old) else {
            let id = name.count > ProjectArrangement.maxName ? "arrange_group_too_long" : "arrange_group_twice"
            show(ok: false, Message(id: id, args: ["name": name, "max": String(ProjectArrangement.maxName)]).text ?? name)
            return
        }
        if foldedGroups.contains(old) { foldedGroups.remove(old); foldedGroups.insert(valid) }
        if selection == .group(old) { selectQuietly(.group(valid)) }
        Task {
            let ok = await arrange(layout.renaming(old, to: valid))
            if !ok, foldedGroups.contains(valid) { foldedGroups.remove(valid); foldedGroups.insert(old) }
        }
    }

    func ungroup(_ name: String) {
        if foldedGroups.contains(name) { foldedGroups.remove(name) }
        // The header goes; the projects stay where the person is looking.
        if selection == .group(name) { selection = nil }
        Task { await arrange(arrangement.ungroupingGroup(name)) }
    }

    func moveProject(_ id: String, to group: String?) {
        let layout = arrangement
        let next = group.map { layout.moving(id, intoGroup: $0) } ?? layout.ungrouping(id)
        Task { await arrange(next) }
        // A folded group would hide the project just put in it.
        if let group { foldedGroups.remove(group) }
    }

    /// VoiceOver's Move Up / Move Down.
    func stepProject(_ id: String, by step: Int) {
        guard let next = arrangement.moved(id, by: step) else { return }
        Task { await arrange(next) }
    }

    func stepGroup(_ name: String, by step: Int) {
        guard let next = arrangement.movedGroup(name, by: step) else { return }
        Task { await arrange(next) }
    }
}
