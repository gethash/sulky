import Observation
import SulkyKit
import SwiftUI

/// Archive N Workspaces without its sheet: the dry run for
/// each workspace as if archived alone (`workspace.archive_check` with
/// stop), one Delete branches and one Force for all, what will actually go,
/// and the archives, one after the other (each under its own lock in the
/// daemon). The sheet binds to it; the tests drive it.
@Observable final class ArchiveManyModel {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does.
    @ObservationIgnored private var stagedOwner: AppModel?
    private let staged: Bool

    /// One per workspace, in the tree's order.
    private(set) var entries: [ArchiveEntry]
    /// The toggles the dry runs were made for.
    private(set) var checkedFor: String?
    /// Each workspace with `landed` filled, by ref.
    private(set) var landed: [String: Workspace] = [:]
    var deleteBranch = false
    var force = false
    private(set) var refusal: String?
    private(set) var busy = false
    /// The ref being archived now (a spinner on its block).
    private(set) var running: String?

    init(model: AppModel, refs: [String]) {
        self.model = model
        staged = false
        entries = refs.map { ArchiveEntry(ref: $0, title: model.row(for: $0)?.workspace.displayTitle ?? shortName($0)) }
    }

    /// The sheet's data without a daemon (the gallery).
    init(model: AppModel, staged entries: [ArchiveEntry], landed: [String: Workspace], deleteBranch: Bool, force: Bool = false) {
        self.model = model
        stagedOwner = model
        staged = true
        self.entries = entries
        self.landed = landed
        self.deleteBranch = deleteBranch
        self.force = force
        checkedFor = Self.key(deleteBranch: deleteBranch, force: force)
    }

    // MARK: What it says

    func entry(_ ref: String) -> ArchiveEntry? { entries.first { $0.ref == ref } }

    private func keepsFolders(_ ref: String) -> Bool { model.row(for: ref)?.workspace.keepsFolders ?? false }

    /// A workspace's lines: its agent, then each repo.
    func lines(_ e: ArchiveEntry) -> [ArchiveModel.Line] {
        guard let checks = e.checks else { return [] }
        return ArchiveModel.lines(checks, keepsFolders: keepsFolders(e.ref), many: true)
    }

    var going: [ArchiveEntry] { ArchiveBatch.going(entries) }
    var staying: [ArchiveEntry] { ArchiveBatch.staying(entries) }

    /// “Archive 2 Workspaces”: what will actually go.
    var buttonCount: Int { going.count }

    /// What the branches of the workspaces that go are worth: the ones sulky
    /// created that landed, once each.
    var branches: [String] {
        ArchiveBatch.landedBranches(entries.map { createdLandedBranches($0.ref) })
    }

    /// The branches sulky created for a workspace, where all its worktrees
    /// landed (empty while that is not known or does not hold).
    private func createdLandedBranches(_ ref: String) -> [String] {
        guard let w = landed[ref] else { return [] }
        let trees = w.repos.filter { $0.isWorktree && !$0.branch.isEmpty }
        guard !trees.isEmpty, trees.allSatisfy(\.landed) else { return [] }
        return trees.filter(\.createdBranch).map(\.branch)
    }

    var hasBranches: Bool { !branches.isEmpty }

    /// “1 · sulky/coupon-api”.
    var branchNote: String {
        branches.isEmpty ? "" : "\(branches.count) · "
    }

    /// The titles Force would discard something in: “discards uncommitted
    /// changes in Tax on discounted items”.
    var forceConsequence: String {
        let names = ArchiveBatch.forceTitles(entries)
        guard !names.isEmpty else { return String(localized: "overrides the checks above", comment: "Archive sheet: what Force does") }
        return String(localized: "discards uncommitted changes in \(names.formatted(.list(type: .and)))", comment: "Archive N sheet: what Force does, the workspaces' titles")
    }

    var forceable: Bool { !ArchiveBatch.forceTitles(entries).isEmpty }

    /// “Tax on discounted items stays: uncommitted changes”, left of the
    /// buttons; empty while nothing stays.
    var stayNote: String {
        let stay = staying.filter { $0.checks != nil }
        guard let first = stay.first else { return "" }
        if stay.count == 1 {
            let reason = first.blocker.map { said($0.message, else: $0.reason) } ?? ""
            return String(localized: "\(first.title) stays: \(reason)", comment: "Archive N sheet: a workspace that is refused, and why")
        }
        return String(localized: "\(stay.map(\.title).formatted(.list(type: .and))) stay – see the checks above", comment: "Archive N sheet: several workspaces that are refused")
    }

    private static func key(deleteBranch: Bool, force: Bool) -> String { "\(deleteBranch) \(force)" }

    var toggles: String { Self.key(deleteBranch: deleteBranch, force: force) }

    var canArchive: Bool {
        !busy && checkedFor == toggles && ArchiveBatch.checked(entries) && buttonCount > 0
    }

    // MARK: Calls

    /// Whether each workspace's branches landed; Delete branches is offered
    /// checked where any did.
    func load() async {
        guard !staged else { return }
        var seen = Set<String>()
        for e in entries {
            guard let project = model.row(for: e.ref)?.project.id, seen.insert(project).inserted else { continue }
            let list = (try? await model.client.call(SulkyMethods.workspaceList, WorkspaceListParams(project: project, landed: true))) ?? []
            for w in list where entries.contains(where: { $0.ref == w.ref }) { landed[w.ref] = w }
        }
        if hasBranches { deleteBranch = true }
    }

    /// The dry run for each workspace for the toggles as they are now.
    /// Delete branch goes only with the workspaces whose branches landed.
    func check() async {
        guard !staged else { return }
        let key = toggles
        checkedFor = nil
        var next = entries
        for i in next.indices { next[i].checks = nil }
        do {
            for i in next.indices {
                let ref = next[i].ref
                let params = WorkspaceArchiveParams(workspace: ref, force: force, deleteBranch: deleteBranch && !createdLandedBranches(ref).isEmpty, stop: true)
                let r = try await model.client.call(SulkyMethods.workspaceArchiveCheck, params)
                guard !Task.isCancelled, key == toggles else { return }
                next[i].checks = r.checks
            }
            entries = next
            checkedFor = key
            refusal = nil
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, key == toggles else { return }
            refusal = SulkyError(error).isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : SulkyError(error).description
        }
    }

    /// Archives what goes, one after the other; true when the sheet closes:
    /// always, once it ran (what failed or stayed shows in the result line
    /// and stays selected).
    func archive() async -> Bool {
        guard canArchive else { return false }
        busy = true
        defer { busy = false; running = nil }
        let plan = entries
        var failed: [String: String] = [:]
        var teardown: [String] = []
        var fresh = Set<String>()
        for e in plan where e.goes {
            running = e.ref
            do {
                let params = WorkspaceArchiveParams(workspace: e.ref, force: force, deleteBranch: deleteBranch && !createdLandedBranches(e.ref).isEmpty, stop: true)
                let r = try await model.client.call(SulkyMethods.workspaceArchive, params)
                if !r.teardown.isEmpty, r.teardown != "ok" { teardown.append(e.title) }
                if !r.main.isEmpty { fresh.insert(e.ref) }
            } catch {
                failed[e.ref] = SulkyError(error).description
            }
        }
        let outcome = ArchiveBatch.outcome(plan, failed: Set(failed.keys))
        let titles = { (refs: [String]) in refs.compactMap { ref in plan.first { $0.ref == ref }?.title } }
        model.show(ok: failed.isEmpty && teardown.isEmpty,
                   Self.result(archived: outcome.archived.count, stayed: titles(outcome.stayed),
                               failed: failed.isEmpty ? nil : failed.values.sorted().first, teardown: teardown))
        let project = model.row(for: outcome.archived.first ?? "")?.project.id ?? String((outcome.archived.first ?? "").split(separator: "/").first ?? "")
        model.archivedMany(archived: outcome.archived, fresh: fresh, stayed: outcome.stayed, project: project)
        return true
    }

    /// “archived 2 workspaces – Tax on discounted items stays”.
    static func result(archived n: Int, stayed: [String], failed: String? = nil, teardown: [String] = []) -> String {
        var text = n == 1 ? String(localized: "archived 1 workspace", comment: "Result line: Archive N")
                          : String(localized: "archived \(n) workspaces", comment: "Result line: Archive N")
        if !stayed.isEmpty {
            let names = stayed.formatted(.list(type: .and))
            text += " – " + (stayed.count == 1 ? String(localized: "\(names) stays", comment: "Result line: Archive N, the workspace that stayed")
                                                : String(localized: "\(names) stay", comment: "Result line: Archive N, the workspaces that stayed"))
        }
        if let failed { text += ": " + failed }
        if !teardown.isEmpty {
            text += " – " + String(localized: "teardown failed in \(teardown.formatted(.list(type: .and)))", comment: "Result line: Archive N, a teardown script failed")
        }
        return text
    }
}
