import Observation
import SulkyKit
import SwiftUI

/// Purge N Histories… without its sheet: what each archive says about
/// itself (the day it was archived, its runs, its branch) and the purges,
/// one `workspace.purge` after the other, not all-or-nothing. The sheet
/// binds to it; the tests drive it.
@Observable final class PurgeManyModel {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does.
    @ObservationIgnored private var stagedOwner: AppModel?
    private let staged: Bool

    /// The archives, in the tree's order.
    let workspaces: [Workspace]
    /// How many runs each had, by id, once the daemon said (the archive
    /// list carries none).
    private(set) var runs: [String: Int] = [:]
    private(set) var busy = false
    /// The id being purged now (a spinner on its line).
    private(set) var running: String?

    init(model: AppModel, workspaces: [Workspace]) {
        self.model = model
        staged = false
        self.workspaces = workspaces
    }

    /// The sheet's data without a daemon (the gallery).
    init(model: AppModel, staged workspaces: [Workspace], runs: [String: Int]) {
        self.model = model
        stagedOwner = model
        staged = true
        self.workspaces = workspaces
        self.runs = runs
    }

    var count: Int { workspaces.count }
    /// The gallery's sheet has no daemon and shows the button on.
    var canPurge: Bool { !busy && (staged || model.isOnline) && !workspaces.isEmpty }

    /// The run counts, one `workspace.sessions` each; a line without its
    /// count is still true.
    func load() async {
        guard !staged else { return }
        for w in workspaces {
            guard let r = try? await model.client.call(SulkyMethods.workspaceSessions, WorkspaceSessionsParams(workspace: w.id, limit: 50)) else { continue }
            runs[w.id] = r.sessions.filter { $0.workspaceId == w.id || $0.workspaceId.isEmpty }.count
        }
    }

    /// Purges each archive in turn; true when the sheet closes: always,
    /// once it ran (what failed shows in the result line and stays
    /// selected).
    func purge() async -> Bool {
        guard canPurge else { return false }
        busy = true
        defer { busy = false; running = nil }
        var failed: Set<String> = []
        for w in workspaces {
            running = w.id
            do {
                guard let request = ArchivePurge.request(w, online: model.isOnline, confirmed: true) else {
                    throw SulkyError.disconnected(reason: "archive unavailable")
                }
                try await model.purgeQuietly(w, request)
            } catch {
                failed.insert(w.id)
            }
        }
        let outcome = PurgeBatch.outcome(workspaces.map(\.id), failed: failed)
        let titles = outcome.failed.compactMap { id in workspaces.first { $0.id == id }?.displayTitle }
        model.show(ok: failed.isEmpty, Self.result(purged: outcome.purged.count, failed: titles))
        model.purgedMany(purged: outcome.purged)
        await model.refreshArchived()
        return true
    }

    /// “purged history for 3 archived workspaces”, or “purged 2 histories –
    /// Try a faster cart failed, stays selected”.
    static func result(purged n: Int, failed: [String]) -> String {
        guard !failed.isEmpty else {
            return n == 1 ? String(localized: "purged history for 1 archived workspace", comment: "Result line: Purge N Histories")
                          : String(localized: "purged history for \(n) archived workspaces", comment: "Result line: Purge N Histories")
        }
        let head = switch n {
        case 0: String(localized: "nothing purged", comment: "Result line: Purge N Histories, none went")
        case 1: String(localized: "purged 1 history", comment: "Result line: Purge N Histories, some failed")
        default: String(localized: "purged \(n) histories", comment: "Result line: Purge N Histories, some failed")
        }
        let names = failed.formatted(.list(type: .and))
        return head + " – " + (failed.count == 1 ? String(localized: "\(names) failed, stays selected", comment: "Result line: Purge N Histories, the archive that failed")
                                                 : String(localized: "\(names) failed, stay selected", comment: "Result line: Purge N Histories, the archives that failed"))
    }
}
