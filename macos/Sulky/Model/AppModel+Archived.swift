import AppKit
import SulkyKit
import SwiftUI

/// One project's archived workspaces as the sidebar's group lists them: newest archived first, a page at a time.
struct ArchivedList: Equatable {
    var items: [Workspace] = []
    /// More are left after the last.
    var more = false
    /// The first page arrived.
    var loaded = false

    /// “7”, “20+”.
    var count: String { ArchivedPaging.count(items.count, more: more) }
}

/// Archived workspaces: the sidebar's groups, the
/// history, Restore and the ways into them.
extension AppModel {
    /// The first page of a project's archived workspaces, once (the
    /// project's tree shows); `more`: the next page (“Show 20 more”).
    func loadArchived(_ project: String, more: Bool = false) async {
        let list = archived[project] ?? ArchivedList()
        guard !archivedLoading.contains(project), more ? list.more : !list.loaded, isOnline else { return }
        archivedLoading.insert(project)
        defer { archivedLoading.remove(project) }
        let before = more ? ArchivedPaging.before(list.items) : 0
        guard let page = try? await client.call(SulkyMethods.workspaceList,
                                                 WorkspaceListParams(project: project, archived: true, before: before, limit: ArchivedPaging.page)) else { return }
        var next = archived[project] ?? ArchivedList()
        next.items = more ? ArchivedPaging.merge(next.items, page) : page
        next.more = ArchivedPaging.more(page.count)
        next.loaded = true
        if archived[project] != next { archived[project] = next }
    }

    /// The groups loaded so far again, as many as they showed: a
    /// workspace was archived or restored.
    func refreshArchived() async {
        for (project, list) in archived where list.loaded {
            let limit = max(ArchivedPaging.page, list.items.count)
            guard let page = try? await client.call(SulkyMethods.workspaceList,
                                                     WorkspaceListParams(project: project, archived: true, limit: limit)) else { continue }
            let next = ArchivedList(items: page, more: ArchivedPaging.more(page.count, limit: limit), loaded: true)
            if archived[project] != next { archived[project] = next }
        }
    }

    /// An archived workspace a group listed.
    func archivedWorkspace(_ id: String) -> Workspace? {
        for list in archived.values {
            if let w = list.items.first(where: { $0.id == id }) { return w }
        }
        return nil
    }

    /// Finds an archived workspace by its id among its project's archived
    /// ones, paging past what the group loaded.
    func findArchived(_ id: String, project: String) async -> Workspace? {
        if let w = archivedWorkspace(id) { return w }
        var before = 0
        for _ in 0..<20 {
            guard let page = try? await client.call(SulkyMethods.workspaceList,
                                                     WorkspaceListParams(project: project, archived: true, before: before, limit: 100)) else { return nil }
            if let w = page.first(where: { $0.id == id }) { return w }
            guard ArchivedPaging.more(page.count, limit: 100) else { return nil }
            before = ArchivedPaging.before(page)
        }
        return nil
    }

    /// Open History (an archived row, a search hit, an Activity lane):
    /// the history in the Inbox, scrolled to an entry when given.
    func openHistory(id: String, project: String, session: String? = nil, seq: Int? = nil, words: [String] = []) {
        endCreating()
        view = .inbox
        openWindow?()
        selection = .archived(id, project: project)
        if let session, let seq, let h = history, h.id == id {
            Task { await h.reveal(session: session, seq: seq, words: words) }
        }
    }

    /// Restore… for an archived workspace.
    func askRestore(_ w: Workspace) {
        restoring = RestoreModel(w, app: self, commits: history?.id == w.id ? history?.commits : nil)
    }

    /// Restore… from the history or Workspace › Restore….
    var restorable: Workspace? {
        guard isOnline, case .archived = selection, let w = history?.workspace else { return nil }
        return w
    }

    func askPurge(_ workspace: Workspace) {
        guard ArchivePurge.canPurge(workspace, online: isOnline) else { return }
        purgeCandidate = workspace
    }

    func purge(_ workspace: Workspace) async throws {
        guard let request = ArchivePurge.request(workspace, online: isOnline, confirmed: true) else {
            throw SulkyError.disconnected(reason: "archive unavailable")
        }
        try await purgeQuietly(workspace, request)
        if case .archived(let id, _) = selection, id == workspace.id {
            selection = nil
        }
        purgeCandidate = nil
        show(ok: true, String(localized: "Purged history for \(workspace.displayTitle)", comment: "Result line after deleting an archive"))
        await refreshArchived()
    }

    /// `workspace.purge` for one archive and its row out of the group, with
    /// no selection or result line of its own (Purge N Histories… adds them
    /// up).
    func purgeQuietly(_ workspace: Workspace, _ request: WorkspacePurgeParams) async throws {
        _ = try await client.call(SulkyMethods.workspacePurge, request)
        if var list = archived[workspace.projectId] {
            list.items.removeAll { $0.id == workspace.id }
            archived[workspace.projectId] = list
        }
    }

    /// Copy Reference (⌥⌘C on an archived row): the id, which names this
    /// archived workspace alone (`sulky ws sessions <id>`).
    func copyReference(_ w: Workspace) {
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(w.id, forType: .string)
        show(ok: true, String(localized: "copied \(w.id)", comment: "Result line: an archived workspace's id was copied"))
    }

    /// The Diff window of an archived workspace's run, on a
    /// turn when given: by the workspace's id, its run's turns and diffs.
    func openHistoryDiff(_ w: Workspace, session: Session, turn: Int? = nil, file: String? = nil) {
        let d = diffModel(for: w.id)
        d.showArchived(DiffModel.ArchivedRun(workspace: w, session: session))
        openDiffWindow?(w.id)
        if let turn { d.pick(turn: turn) } else { d.setScope(.session) }
        if let file { d.select(file: file) }
    }
}

/// The day a workspace was archived, as the group and the history say it:
/// “3 Dec”, with the year when it was another year's.
enum ArchivedDay {
    static func text(_ ms: Int, now: Date = AppClock.now) -> String {
        let at = Date(timeIntervalSince1970: TimeInterval(ms) / 1000)
        let sameYear = Calendar.current.component(.year, from: at) == Calendar.current.component(.year, from: now)
        return sameYear ? at.formatted(.dateTime.day().month(.abbreviated)) : at.formatted(.dateTime.day().month(.abbreviated).year())
    }

    /// “3 December”, for VoiceOver.
    static func spoken(_ ms: Int) -> String {
        Date(timeIntervalSince1970: TimeInterval(ms) / 1000).formatted(.dateTime.day().month(.wide))
    }

    /// “3 Dec 18:40”.
    static func withTime(_ ms: Int, now: Date = AppClock.now) -> String {
        let at = Date(timeIntervalSince1970: TimeInterval(ms) / 1000)
        return text(ms, now: now) + " " + at.formatted(date: .omitted, time: .shortened)
    }
}
