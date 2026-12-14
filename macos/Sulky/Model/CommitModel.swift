import Observation
import SwiftUI
import SulkyKit

/// Commit without its sheet: the dry run (`workspace.commit_check`,
/// nothing changes), the files per repo with their numbers, the trailers,
/// and the commit itself – which stages what is there now, so a dry run
/// that differs from the one shown is shown first and asked again. The
/// sheet binds to it; the tests drive it.
@Observable final class CommitModel {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does
    /// (the app's own model owns this object, so it is unowned above).
    @ObservationIgnored private var stagedOwner: AppModel?
    let ref: String
    private let staged: Bool

    var message = ""
    /// Note agents in commits: this commit's switch, from the project's
    /// `commit_trailer` (unknown: from what the dry run adds).
    var trailers = true
    /// The project's setting, for the switch's note.
    private(set) var projectTrailers = true
    /// Whether `projectTrailers` was read (`project.config`): only then may
    /// the switch override it either way.
    private(set) var projectKnown = false
    private(set) var preview: WorkspaceCommitResult?
    private(set) var stats: [RepoDiff] = []
    private(set) var busy = false
    /// The files changed between the dry run and the click: shown again.
    private(set) var filesChanged = false

    init(model: AppModel, ref: String) {
        self.model = model
        self.ref = ref
        staged = false
    }

    /// A given dry run and diff (the gallery).
    init(model: AppModel, staged ref: String, message: String, preview: WorkspaceCommitResult, stats: [RepoDiff], trailers: Bool = true, projectTrailers: Bool = true) {
        self.model = model
        stagedOwner = model
        self.ref = ref
        staged = true
        self.trailers = trailers
        self.projectTrailers = projectTrailers
        projectKnown = true
        self.message = message
        self.preview = preview
        self.stats = stats
    }

    /// The project's trailer default, the dry run and the numbers.
    func load() async {
        guard !staged else { return }
        if let row = model.row(for: ref) {
            if model.projectConfigs[row.project.id] == nil,
               let c = try? await model.client.call(SulkyMethods.projectConfig, ProjectRef(project: row.project.id)) {
                model.projectConfigs[c.id] = c
            }
            if let c = model.projectConfigs[row.project.id] { trailers = c.commitTrailer; projectTrailers = c.commitTrailer; projectKnown = true }
        }
        preview = await model.perform(SulkyMethods.workspaceCommitCheck, Self.check(ref, projectKnown: projectKnown))
        // Without the project's keys the dry run (asked as the project
        // would) says what it decides: that is the project's setting here.
        if !projectKnown, let preview { trailers = !preview.trailers.isEmpty; projectTrailers = trailers }
        stats = (try? await model.client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: ref))) ?? []
    }

    /// The dry run. With the project's setting known it asks for the lines
    /// even where the project turns them off, so the switch can show them
    /// (a dry run changes nothing); unknown, it asks as the project would.
    static func check(_ ref: String, projectKnown: Bool) -> WorkspaceCommitParams {
        WorkspaceCommitParams(workspace: ref, trailer: projectKnown, dryRun: true)
    }

    /// The commit's flags: none while the switch is the project's (or the
    /// project is unknown and the switch on), `no_trailer` when turned off,
    /// `trailer` only when turned on against a project known to say no.
    static func flags(trailers: Bool, projectTrailers: Bool, projectKnown: Bool) -> (noTrailer: Bool, trailer: Bool) {
        if !trailers { return (true, false) }
        return (false, projectKnown && !projectTrailers)
    }

    /// The lines this commit adds: none with the switch off.
    var shownTrailers: [String] { trailers ? preview?.trailers ?? [] : [] }

    var canCommit: Bool {
        !busy && !message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && (preview?.commits.contains { !$0.files.isEmpty } ?? false)
    }

    /// The numbers of a file in a repo's dry run.
    func numstat(repo: String, file: String) -> FileStat? {
        stats.first { $0.repo == repo }?.numstat.first { $0.path == file }
    }

    /// “web 1a2b3c4, api 5d6e7f8”.
    static func committed(_ r: WorkspaceCommitResult) -> String {
        r.commits.filter { !$0.commit.isEmpty }.map { "\(repoShortName($0.repo)) \($0.commit.prefix(7))" }.joined(separator: ", ")
    }

    /// What a commit takes, per repo: its files and the excluded ones.
    /// With the switch on, the trailers too: an agent that worked since
    /// the dry run adds a line, which is shown before it is committed.
    static func contents(_ r: WorkspaceCommitResult?, trailers: Bool = false) -> [String: [String]] {
        var out = Dictionary((r?.commits ?? []).map { ($0.repo, $0.files.sorted() + ["\u{0}"] + $0.excluded.sorted()) }, uniquingKeysWith: { a, _ in a })
        if trailers { out["\u{0}trailers"] = r?.trailers ?? [] }
        return out
    }

    /// Commits; true when done (the sheet closes). With push, pushes after.
    /// False when the files changed since the dry run (shown again), or
    /// the commit failed – a failure in one repo may have committed others
    /// (error.data): the result line says so and the rest stays to commit.
    func commit(push: Bool) async -> Bool {
        guard canCommit else { return false }
        busy = true
        defer { busy = false }
        guard let fresh = await model.perform(SulkyMethods.workspaceCommitCheck, Self.check(ref, projectKnown: projectKnown)) else { return false }
        if Self.contents(fresh, trailers: trailers) != Self.contents(preview, trailers: trailers) {
            preview = fresh
            stats = (try? await model.client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: ref))) ?? stats
            filesChanged = true
            AccessibilityNotification.Announcement(String(localized: "The files changed – check them and commit again.", comment: "Commit sheet: the dry run differs from the click")).post()
            return false
        }
        filesChanged = false
        let f = Self.flags(trailers: trailers, projectTrailers: projectTrailers, projectKnown: projectKnown)
        let params = WorkspaceCommitParams(workspace: ref, message: message, noTrailer: f.noTrailer, trailer: f.trailer)
        do {
            let r = try await model.client.call(SulkyMethods.workspaceCommit, params)
            model.show(ok: true, String(localized: "committed \(Self.committed(r))"))
            if push { await PushSheet.push(ref: ref, model: model) }
            return true
        } catch {
            let e = SulkyError(error)
            if case .rpc(let rpc) = e, let part = rpc.partial(as: WorkspaceCommitResult.self),
               part.commits.contains(where: { !$0.commit.isEmpty }) {
                model.show(ok: false, String(localized: "committed \(Self.committed(part)), then: \(rpc.message)"))
                preview = await model.perform(SulkyMethods.workspaceCommitCheck, Self.check(ref, projectKnown: projectKnown))
            } else {
                model.report(error)
            }
            return false
        }
    }
}

extension AppModel {
    /// `C` or `P` in a folder without git: the menu item stays disabled
    /// as the Mac does, but a single key that does nothing would look
    /// broken, so it says why in the result line. True when it did: the
    /// key is handled.
    @discardableResult
    func noteNoGit(_ ref: String?) -> Bool {
        guard isOnline, let row = row(for: ref), !row.workspace.hasGit else { return false }
        show(ok: false, String(localized: "no git in this folder – nothing to commit", comment: "Result line: Commit or Push in a workspace without git"))
        return true
    }
}
