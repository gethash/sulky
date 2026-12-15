import Foundation
import SulkyKit

/// The sidebar's Done today: what finished since midnight, kept current as
/// workspaces come and go, minus what the person hid for the day.
extension AppModel {
    /// The digest since local midnight again: on every change that can add
    /// or move an entry (a pull request merged, a workspace archived).
    func refreshDoneToday() async {
        guard stagedCaughtUp == nil, isOnline else { return }
        guard !doneTodayRunning else { doneTodayDirty = true; return }
        doneTodayRunning = true
        defer { doneTodayRunning = false }
        repeat {
            doneTodayDirty = false
            let midnight = Calendar.current.startOfDay(for: Date())
            guard let digest = try? await client.call(SulkyMethods.digest, DigestParams(since: Int(midnight.timeIntervalSince1970 * 1000))) else { return }
            await showDoneToday(DoneToday.items(digest: digest))
        } while doneTodayDirty
    }

    /// The list for these entries: the hidden ones left out, an archived
    /// workspace's entry pointing at its history.
    func showDoneToday(_ entries: [DoneToday.Entry]) async {
        let visible = doneTodayHidden.visible(entries, on: DoneToday.day(Date()))
        var projects: [String: [Workspace]] = [:]
        var items: [DoneItem] = []
        for entry in visible {
            let text: String
            switch entry.kind {
            case .landed: text = String(localized: "landed", comment: "Sidebar: done today")
            case .opened(let url, let number): text = ForgeKind.label(url: url, number)
            }
            let target = await doneTarget(entry.ref, archivedOf: &projects)
            items.append(DoneItem(id: entry.id, ref: entry.ref, text: text, target: target))
        }
        if doneToday != items { doneToday = items }
    }

    /// Where an entry opens: its workspace while it is on the board, else
    /// the archive of that name (the project's loaded group first, then
    /// its newest archived workspaces, asked for once per pass).
    private func doneTarget(_ ref: String, archivedOf cache: inout [String: [Workspace]]) async -> DoneItem.Target {
        // Before the first board nothing says the workspace is gone.
        guard status != nil, row(for: ref) == nil else { return .live }
        let project = String(ref.split(separator: "/").first ?? "")
        let name = DoneToday.name(ofRef: ref)
        if let w = DoneToday.archived(name: name, in: archived[project]?.items ?? []) {
            return .archived(id: w.id, project: project)
        }
        if cache[project] == nil {
            cache[project] = isOnline
                ? (try? await client.call(SulkyMethods.workspaceList, WorkspaceListParams(project: project, archived: true, limit: 50))) ?? []
                : []
        }
        if let w = DoneToday.archived(name: name, in: cache[project] ?? []) { return .archived(id: w.id, project: project) }
        return .unresolved
    }

    /// Hide: this entry leaves the list and stays away for the day.
    func hideDone(_ item: DoneItem) {
        doneTodayHidden = doneTodayHidden.hiding(item.id, on: DoneToday.day(Date()))
        doneToday.removeAll { $0.id == item.id }
    }

    /// Clear Done today: every entry shown leaves for the day.
    func clearDoneToday() {
        doneTodayHidden = doneTodayHidden.clearing(doneToday.map(\.id), on: DoneToday.day(Date()))
        doneToday = []
    }

    /// A click or ↩ on an entry: the workspace, or the history of its
    /// archive.
    func openDone(_ item: DoneItem) {
        switch item.target {
        case .live:
            view = .inbox
            choose(.entry(item.ref))
        case .archived(let id, let project):
            view = .inbox
            choose(.archived(id, project: project))
        case .unresolved:
            break
        }
    }

    /// The pull requests of the board in one comparable list: what a
    /// merge changes.
    static func pullRequests(_ st: StatusResult?) -> [String] {
        (st?.rows ?? []).flatMap { row in
            row.workspace.repos.filter { $0.prNumber > 0 }.map { "\(row.ref)/\($0.repoId)#\($0.prNumber):\($0.prState)" }
        }
    }
}
