import Foundation
import Observation
import SulkyKit

/// Workspace › Prune… without its sheet: the report (`workspace.prune`
/// without apply), the purge section's list (`workspace.purge` without
/// confirm), and the run – prune first, bound to the report's refs
/// (`only`), then exactly the listed archives, one `workspace.purge` each.
/// The sheet binds to it; the tests drive it.
@Observable final class PruneModel {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does.
    @ObservationIgnored private var stagedOwner: AppModel?
    private let staged: Bool

    /// The project Prune… follows (the one in view, as Workspace › Fetch
    /// does); empty prunes and purges every project.
    let project: String

    var days = PruneChoices.defaultPruneDays
    /// Stop agents that wait for you: a workspace whose agent only waits
    /// is pruned too, its agent stopped first.
    var stop = true
    /// The purge section, off until the person turns it on.
    var purgeOn = false
    var purgeDays = PruneChoices.defaultPurgeDays

    private(set) var report: WorkspacePruneResult?
    /// The archives older than `purgeDays`, as the daemon listed them at
    /// `cutoff`; nil until it answered.
    private(set) var purgeList: [PurgeItem]?
    /// The cutoff the list was made for, fixed so the run purges exactly
    /// these.
    private(set) var cutoff = 0
    private(set) var refusal: String?
    /// A daemon that cannot list archives says so under the checkbox; prune
    /// still works.
    private(set) var purgeRefusal: String?
    /// The clock the cutoff reads (the tests set it).
    @ObservationIgnored var now: () -> Date = { AppClock.now }
    private(set) var reporting = false
    private(set) var purgeLoading = false
    private(set) var running = false
    /// The id being purged now (a spinner on its line).
    private(set) var purging: String?
    /// How the listed archives ended, once the run reached them: the ids
    /// purged, and the daemon's reason for each that failed.
    private(set) var purgedIDs: Set<String> = []
    private(set) var purgeErrors: [String: String] = [:]
    /// The run is over: the table and the list show what happened.
    private(set) var applied = false
    /// The newest call of each kind: an older one that ends later changes
    /// nothing.
    private var reportGeneration = 0
    private var purgeGeneration = 0

    init(model: AppModel, project: String = "") {
        self.model = model
        self.project = project
        staged = false
    }

    /// The sheet's data without a daemon (the gallery).
    init(model: AppModel, staged report: WorkspacePruneResult, purge: [PurgeItem], purgeOn: Bool, days: Int, purgeDays: Int, project: String = "") {
        self.model = model
        stagedOwner = model
        staged = true
        self.project = project
        self.report = report
        purgeList = purge
        self.purgeOn = purgeOn
        self.days = days
        self.purgeDays = purgeDays
    }

    var online: Bool { staged || model.isOnline }
    /// Controls are off while a report is made or the run goes.
    var locked: Bool { applied || running || (reporting && report != nil) }
    /// What Prune archives: an item nothing keeps.
    var prunable: Int { PruneChoices.prunableRefs(report?.items ?? []).count }
    /// The archives the purge would take: the list, with the section on.
    var purgeable: Int { purgeList?.count ?? 0 }

    var action: PruneChoices.Action {
        // With the section on, the button waits for its list: which button
        // it is depends on it.
        if purgeOn && purgeLoading { return .none }
        return PruneChoices.action(prunable: prunable, purgeOn: purgeOn, purgeable: purgeable, online: online, applied: applied)
    }

    // MARK: Reports

    func loadReport() async {
        guard !staged else { return }
        reportGeneration += 1
        let g = reportGeneration
        // A report for another age is not this one's: Prune waits for it.
        report = nil
        reporting = true
        do {
            let r = try await model.client.call(SulkyMethods.workspacePrune, WorkspacePruneParams(olderThan: "\(days)d", project: project, stop: stop))
            guard g == reportGeneration else { return }
            reporting = false
            report = r
            refusal = nil
        } catch is CancellationError {
            if g == reportGeneration { reporting = false }
        } catch {
            guard g == reportGeneration else { return }
            reporting = false
            refusal = Self.refusal(error)
        }
    }

    /// The archives to purge: a dry run with a cutoff fixed now. Made with
    /// the section off too, for its count.
    func loadPurge() async {
        guard !staged else { return }
        purgeGeneration += 1
        let g = purgeGeneration
        purgeList = nil
        purgeRefusal = nil
        purgeLoading = true
        let at = PruneChoices.cutoff(days: purgeDays, now: now())
        do {
            let r = try await model.client.call(SulkyMethods.workspacePurge, WorkspacePurgeParams(archivedBefore: at, project: project))
            guard g == purgeGeneration else { return }
            purgeLoading = false
            cutoff = at
            purgeList = r.items
        } catch is CancellationError {
            if g == purgeGeneration { purgeLoading = false }
        } catch {
            guard g == purgeGeneration else { return }
            purgeLoading = false
            purgeList = []
            purgeRefusal = Self.refusal(error)
        }
    }

    private static func refusal(_ error: any Error) -> String {
        let e = SulkyError(error)
        return e.isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : e.description
    }

    // MARK: The run

    /// Prune, then the listed archives one after the other. A refused
    /// prune ends the run before anything is purged: what the person
    /// confirmed was both steps.
    func run() async {
        let action = action
        guard action != .none, !running else { return }
        running = true
        // A report still on its way must not replace the answer.
        reportGeneration += 1
        purgeGeneration += 1
        reporting = false
        purgeLoading = false
        defer { running = false; purging = nil }
        let listed = action.purges ? (purgeList ?? []) : []
        // The rows the sheet showed as going: the apply touches no other.
        let shown = PruneChoices.prunableRefs(report?.items ?? [])
        var outcome = PruneChoices.Outcome()
        if action.prunes {
            do {
                let r = try await model.client.call(SulkyMethods.workspacePrune, WorkspacePruneParams(olderThan: "\(days)d", apply: true, project: project, stop: stop, only: shown))
                report = r
                refusal = nil
                outcome.pruned = true
                outcome.archived = r.items.filter(\.done).count
                outcome.archiveFailed = r.items.filter { !$0.error.isEmpty }.count
            } catch {
                refusal = Self.refusal(error)
                return
            }
        }
        var failed: Set<String> = []
        for item in listed {
            purging = item.id
            do {
                _ = try await model.client.call(SulkyMethods.workspacePurge, WorkspacePurgeParams(workspace: item.id, confirm: true))
                purgedIDs.insert(item.id)
            } catch {
                failed.insert(item.id)
                purgeErrors[item.id] = SulkyError(error).description
            }
        }
        if action.purges {
            outcome.purged = true
            outcome.purge = PurgeBatch.outcome(listed.map(\.id), failed: failed)
        }
        applied = true
        let titles = outcome.purge.failed.compactMap { id in listed.first { $0.id == id }.map(Self.name) }
        model.show(ok: outcome.ok, Self.result(outcome, failedNames: titles))
        if outcome.purged {
            model.purgedMany(purged: outcome.purge.purged)
        }
        await model.refreshArchived()
    }

    /// An archive as a line names it: its title, else its ref.
    static func name(_ item: PurgeItem) -> String { item.title.isEmpty ? item.workspace : item.title }

    // MARK: Words

    /// “pruned: 4 archived · purged history for 3 archives”, or what failed:
    /// “pruned: 4 archived · purged 2 histories – Cart icons failed, stays
    /// archived”.
    static func result(_ o: PruneChoices.Outcome, failedNames: [String]) -> String {
        var parts: [String] = []
        if o.pruned {
            parts.append(o.archiveFailed == 0 ? String(localized: "pruned: \(o.archived) archived", comment: "Result line")
                                              : String(localized: "pruned: \(o.archived) archived, \(o.archiveFailed) failed", comment: "Result line"))
        }
        if o.purged { parts.append(purgeWords(purged: o.purge.purged.count, failed: failedNames)) }
        return parts.joined(separator: " · ")
    }

    /// “purged history for 3 archives”, or “purged 2 histories – Cart icons
    /// failed, stays archived”.
    static func purgeWords(purged n: Int, failed: [String]) -> String {
        guard !failed.isEmpty else {
            return n == 1 ? String(localized: "purged history for 1 archive", comment: "Result line: Prune and Purge, the purge step")
                          : String(localized: "purged history for \(n) archives", comment: "Result line: Prune and Purge, the purge step")
        }
        let head = switch n {
        case 0: String(localized: "nothing purged", comment: "Result line: Purge N Histories, none went")
        case 1: String(localized: "purged 1 history", comment: "Result line: Purge N Histories, some failed")
        default: String(localized: "purged \(n) histories", comment: "Result line: Purge N Histories, some failed")
        }
        let names = failed.formatted(.list(type: .and))
        return head + " – " + (failed.count == 1 ? String(localized: "\(names) failed, stays archived", comment: "Result line: Prune and Purge, the archive that failed")
                                                 : String(localized: "\(names) failed, stay archived", comment: "Result line: Prune and Purge, the archives that failed"))
    }
}

extension AppModel {
    /// The project Workspace › Prune… follows: the narrowed one, none on
    /// All Projects. Unlike Fetch it never takes the selected row's
    /// project in the Inbox: a cleanup that silently narrows to whatever
    /// row happens to be in front would leave the other projects as they
    /// were, as the TUI's `W` in the Inbox doesn't.
    var pruneScope: ProjectSummary? { narrowedProject }
}
