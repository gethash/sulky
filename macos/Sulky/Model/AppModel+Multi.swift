import AppKit
import SulkyKit
import SwiftUI

/// Several workspaces selected in the sidebar's tree: ⌘-click
/// and ⇧-click, the placeholder in the detail, Archive N….
extension AppModel {
    /// Every row of the tree that can join a selection, in the order on
    /// screen: each unfolded project's workspaces, then its archived rows
    /// while that group is open (never while searching).
    var selectableRows: [SelectableRow] {
        var out: [SelectableRow] = []
        for p in projects where showsHits ? !rows(of: p.id).isEmpty : !foldedProjects.contains(p.id) && !groupFolded(p) {
            out += treeRows(of: p.id).map { .workspace($0.row.ref) }
            if !showsHits, archivedOpen.contains(p.id) { out += (archived[p.id]?.items ?? []).map { .archived($0.id) } }
        }
        return out
    }

    /// The tree row the detail shows now, where a ⌘-click or ⇧-click starts.
    var currentTreeRow: SelectableRow? {
        switch selection {
        case .entry(let ref)?: treeRef == ref ? .workspace(ref) : nil
        case .archived(let id, _)?: .archived(id)
        default: nil
        }
    }

    /// A ⌘-click or ⇧-click on a tree row (a plain click clears the
    /// selection in `Sidebar`). The row to open, when the click leaves one.
    func clickTreeRow(_ row: SelectableRow, command: Bool, shift: Bool) -> SelectableRow? {
        var next = multi
        let visible = selectableRows
        let result = next.click(row, visible: visible, current: currentTreeRow, command: command, shift: shift)
        multi = next
        if case .open(let r) = result { return r }
        // The shown workspace stays selected beside the others; its
        // composer, cards and keys make way for the placeholder.
        endCreating()
        return nil
    }

    /// Opens a tree row as a click does.
    func openTreeRow(_ row: SelectableRow) {
        switch row {
        case .workspace(let ref):
            endCreating()
            selectedEntryID = nil
            view = .inbox
            selection = .entry(ref)
            treeRef = ref
        case .archived(let id):
            guard let w = archivedWorkspace(id) else { return }
            openHistory(id: id, project: w.projectId)
        }
    }

    /// The selected workspaces that exist, in the tree's order: archived
    /// rows are selected too but are nothing to archive.
    var multiWorkspaces: [BoardRow] { multi.workspaces.compactMap { row(for: $0) } }

    /// The selected archived workspaces Purge can act on, in the tree's
    /// order (none while offline).
    var multiPurgeable: [Workspace] {
        PurgeBatch.purgeable(multi, archived: { archivedWorkspace($0) }, online: isOnline)
    }

    /// Purge N Histories… for the selected archives (the rows' menu, the
    /// placeholder): the sheet; the live rows are none of its business.
    func askPurgeMany() {
        let list = multiPurgeable
        guard multi.isMultiple, !list.isEmpty else { return }
        purgeMany = list
    }

    /// Archive N… for the selection (⌘⌫, the placeholder, a row's menu).
    func askArchiveMany() {
        let refs = multiWorkspaces.map(\.ref)
        guard isOnline, refs.count > 1 || (refs.count == 1 && multi.isMultiple) else { return }
        archiveMany = refs
    }

    /// Selection and rows that left the tree drop out (an archive, a fold).
    func trimMulti() {
        guard !multi.isEmpty else { return }
        multi.keep(only: selectableRows)
    }

    /// Leaves the multi-selection: the shown workspace stays selected.
    func deselectMany() { multi.clear() }

    /// After Archive N: the archived leave the tree (a fresh main, which
    /// has main's ref, is no archived row); what stayed stays selected, one
    /// left opens as usual, nothing left moves the selection to the project.
    func archivedMany(archived refs: [String], fresh: Set<String>, stayed: [String], project: String) {
        clearArchiveUndo()
        // Each archived workspace's composer leaves the cache and its tasks
        // stop, so nothing keeps polling a workspace that is gone.
        for r in refs { ComposerModel.forget(self, ref: r) }
        justArchived.formUnion(refs.filter { !fresh.contains($0) })
        multi.clear()
        if let last = stayed.last, stayed.count > 1 {
            // The shown row is a stayed one, then the others join it.
            selection = .entry(last)
            treeRef = last
            multi.select(stayed.map { .workspace($0) })
        } else if let only = stayed.first {
            openTreeRow(.workspace(only))
        } else if let shown = selectedRef, refs.contains(shown), !fresh.contains(shown) {
            forgetSelectedWorkspace()
            treeRef = nil
            selection = project.isEmpty ? nil : .project(project)
        }
    }

    /// After Purge N Histories…: the purged archives leave the selection
    /// (and the shown history, if one of them), what failed and the live
    /// rows stay selected; one left opens as usual.
    func purgedMany(purged: [String]) {
        let gone = Set(purged)
        guard !gone.isEmpty else { return }
        var next = multi
        let open = next.settle(purged: gone)
        let shownGone: Bool
        if case .archived(let id, _)? = selection { shownGone = gone.contains(id) } else { shownGone = false }
        if shownGone {
            guard let row = open ?? next.rows.last else {
                selection = nil
                return
            }
            // The shown row is a purged one: another selected row takes its place.
            switch row {
            case .workspace(let ref):
                selection = .entry(ref)
                treeRef = ref
            case .archived(let id):
                selection = .archived(id, project: archivedWorkspace(id)?.projectId ?? "")
            }
            multi = next
        } else if let open {
            openTreeRow(open)
            multi.clear()
        } else {
            multi = next
        }
    }
}
