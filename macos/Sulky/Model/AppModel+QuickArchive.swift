import AppKit
import SulkyKit
import SwiftUI

/// The quick archive: a worktree workspace whose dry run is green on every
/// check goes without the sheet, and a note above the sidebar's foot offers
/// Undo (a Restore with the archived branch). Anything the checks do not
/// pass opens today's sheet; the daemon's checks decide, the app adds none.
extension AppModel {
    /// The seconds the Undo note stays.
    static let archiveUndoSeconds = 10

    // MARK: Which rows

    /// A landed worktree row at rest: what the tree marks “landed” and the
    /// hover button and the tail line act on.
    func isLandedRow(_ row: BoardRow) -> Bool {
        row.workspace.kind == WorkspaceKind.worktree
            && ProjectRollup.group(of: ProjectRollup.state(of: row)) == .idle
            && WorkspaceRepo.workspaceLanded(kind: row.workspace.kind, row.workspace.repos)
    }

    /// A project's landed rows in the tree's order.
    func landedRows(of project: String) -> [BoardRow] {
        treeRows(of: project).map(\.row).filter { isLandedRow($0) }
    }

    // MARK: One workspace

    /// ⌘⌫ and the hover button: archives `ref` at once when its dry run is
    /// green on every check (`stop: true`, the branch deleted when every
    /// branch landed), else opens the sheet. A workspace whose repos worked
    /// on different branches has no Undo, so it opens the sheet too.
    func archiveQuick(ref: String) async {
        guard isOnline, let row = row(for: ref) else { return }
        guard quickArchiving.insert(ref).inserted else { return }
        defer { quickArchiving.remove(ref) }
        let w = row.workspace
        guard w.kind == WorkspaceKind.worktree,
              let undo = QuickArchive.undoParams(id: w.id, name: w.name, repos: w.repos),
              let params = await quickParams(ref: ref, row: row)
        else {
            archiveRef = ref
            return
        }
        // Where the selection goes: the row below, else the one above.
        let shown = selection == .entry(ref) || selectedRef == ref
        let next = rowAfter(ref, in: row.project.id)
        do {
            let r = try await client.call(SulkyMethods.workspaceArchive, params)
            archivedFromHere(ref: ref, project: row.project.id, fresh: r.main)
            if shown, let next { openTreeRow(.workspace(next)) }
            if !r.teardown.isEmpty, r.teardown != "ok" {
                show(ok: false, ArchiveManyModel.result(archived: 1, stayed: [], teardown: [w.displayTitle]))
            }
            showArchiveUndo([QuickArchive.Undo.Entry(title: w.displayTitle, params: undo)])
            await refreshArchived()
        } catch {
            show(ok: false, SulkyError(error).description)
        }
    }

    /// The archive's params when the dry run passes, else nil (the sheet
    /// opens, which says why).
    private func quickParams(ref: String, row: BoardRow) async -> WorkspaceArchiveParams? {
        let params = WorkspaceArchiveParams(workspace: ref, deleteBranch: QuickArchive.deletesBranch(row.workspace.repos), stop: true)
        guard let r = try? await client.call(SulkyMethods.workspaceArchiveCheck, params),
              QuickArchive.isClean(kind: row.workspace.kind, checks: r.checks) else { return nil }
        return params
    }

    private func rowAfter(_ ref: String, in project: String) -> String? {
        let refs = treeRows(of: project).map(\.row.ref)
        guard let i = refs.firstIndex(of: ref) else { return nil }
        let rest = refs[(i + 1)...] + refs[..<i].reversed()
        return rest.first { !justArchived.contains($0) && row(for: $0)?.workspace.isMain == false }
    }

    // MARK: A project's landed work

    /// The tail line's “Archive N”: every landed row of the project, at once
    /// with one Undo when each is green, else Archive N Workspaces… with
    /// them preselected.
    func archiveLanded(project: String) async {
        guard isOnline, quickArchiving.insert(project).inserted else { return }
        defer { quickArchiving.remove(project) }
        let rows = landedRows(of: project)
        guard !rows.isEmpty else { return }
        var plan: [(row: BoardRow, params: WorkspaceArchiveParams, undo: WorkspaceRestoreParams)] = []
        for row in rows {
            let w = row.workspace
            guard let undo = QuickArchive.undoParams(id: w.id, name: w.name, repos: w.repos),
                  let params = await quickParams(ref: row.ref, row: row) else {
                archiveMany = rows.map(\.ref)
                return
            }
            plan.append((row, params, undo))
        }
        var entries: [QuickArchive.Undo.Entry] = []
        var archived: [String] = []
        var failed: [String: String] = [:]
        var teardown: [String] = []
        for p in plan {
            do {
                let r = try await client.call(SulkyMethods.workspaceArchive, p.params)
                archived.append(p.row.ref)
                entries.append(QuickArchive.Undo.Entry(title: p.row.workspace.displayTitle, params: p.undo))
                if !r.teardown.isEmpty, r.teardown != "ok" { teardown.append(p.row.workspace.displayTitle) }
            } catch {
                failed[p.row.ref] = SulkyError(error).description
            }
        }
        archivedMany(archived: archived, fresh: [], stayed: [], project: project)
        if !failed.isEmpty || !teardown.isEmpty {
            let stayed = plan.filter { failed[$0.row.ref] != nil }.map(\.row.workspace.displayTitle)
            show(ok: false, ArchiveManyModel.result(archived: archived.count, stayed: stayed, failed: failed.values.sorted().first, teardown: teardown))
        }
        if !entries.isEmpty { showArchiveUndo(entries) }
        await refreshArchived()
    }

    // MARK: The note

    /// The note after an archive: it replaces the one before and goes after
    /// 10 s.
    func showArchiveUndo(_ entries: [QuickArchive.Undo.Entry]) {
        archiveUndoTask?.cancel()
        archiveUndo = QuickArchive.Undo(entries: entries)
        archiveUndoTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(Self.archiveUndoSeconds))
            if !Task.isCancelled { self?.archiveUndo = nil }
        }
    }

    /// A normal archive (the sheet) takes the note away: it no longer says
    /// what happened last.
    func clearArchiveUndo() {
        archiveUndoTask?.cancel()
        archiveUndo = nil
    }

    /// Undo: `workspace.restore` for each archived workspace with its
    /// branch, then the Archived groups again. A refusal (the name is taken
    /// since) shows the daemon's words and stays until the next archive; the
    /// ones that did come back leave the note.
    func undoArchive() async {
        guard let undo = archiveUndo, undo.refusal == nil, !undo.entries.isEmpty, isOnline else { return }
        archiveUndoTask?.cancel()
        var restored = Set<String>()
        var refusal: String?
        for e in undo.entries {
            do {
                _ = try await client.call(SulkyMethods.workspaceRestore, e.params)
                restored.insert(e.params.workspace)
            } catch {
                refusal = SulkyError(error).description
                break
            }
        }
        await refreshArchived()
        // A newer archive replaced the note meanwhile: it keeps its own.
        guard archiveUndo?.entries == undo.entries else { return }
        if let refusal {
            archiveUndo = QuickArchive.Undo(entries: undo.remaining(afterRestoring: restored), refusal: refusal)
        } else {
            archiveUndo = nil
        }
    }
}
