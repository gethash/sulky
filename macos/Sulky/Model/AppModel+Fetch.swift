import Foundation
import SulkyKit

/// Fetch (boards 40c, 40, 40b, 43, 48g): `project.fetch` brings a project's
/// remote-tracking refs up to date and nothing else, so it asks nothing
/// first. The Git view's section heads, History's hint row, the Push
/// sheet's row and Workspace › Fetch all come through `fetch(_:repos:)`;
/// the result line says what happened.
extension AppModel {
    private var fetchWorkspaces: [Workspace] { (status?.rows ?? []).map(\.workspace) }

    /// The projects Workspace › Fetch looks at: the narrowed project, in
    /// the Inbox the project of the workspace in front, else every project
    /// (All Projects).
    var fetchScope: [String] {
        if let p = narrowedProject { return [p.id] }
        if view == .inbox, let id = selectedRow?.project.id { return [id] }
        return projects.map(\.id)
    }

    /// What Workspace › Fetch fetches: the projects in view with an origin.
    var fetchTargets: [String] { FetchHints.projectsWithOrigin(fetchWorkspaces, among: fetchScope) }

    /// Workspace › Fetch is on while something in view has an origin and
    /// none of it is being fetched already.
    var canFetch: Bool {
        let targets = fetchTargets
        return isOnline && !targets.isEmpty && !targets.contains(where: fetching.contains)
    }

    /// Workspace › Fetch.
    func fetchInView() {
        let targets = fetchTargets
        guard canFetch else { return }
        Task { await fetch(targets) }
    }

    /// One project's answer: what it fetched, and why it did not when it
    /// failed (the partial result comes with the error).
    struct FetchAnswer: Sendable {
        let project: String
        var result = ProjectFetchResult()
        var error: SulkyError?
    }

    /// Fetches the projects at once (all their git repos, or only `repos`)
    /// and says so in the result line: “fetching shop…” until the answers
    /// are in, then “fetched web, api”, or what failed. True when every
    /// project fetched without an error.
    @discardableResult
    func fetch(_ ids: [String], repos: [String] = []) async -> Bool {
        let ids = ids.filter { !fetching.contains($0) }
        guard isOnline, !ids.isEmpty else { return false }
        fetching.formUnion(ids)
        showBusy(String(localized: "fetching \(ids.map(projectName).formatted(.list(type: .and)))…", comment: "Result line: a fetch is under way; the projects"))
        let client = self.client
        let answers = await withTaskGroup(of: FetchAnswer.self) { group in
            for id in ids {
                group.addTask {
                    do {
                        return FetchAnswer(project: id, result: try await client.call(SulkyMethods.projectFetch, ProjectFetchParams(project: id, repos: repos)))
                    } catch {
                        let e = SulkyError(error)
                        var partial = ProjectFetchResult()
                        if case .rpc(let rpc) = e, let p = rpc.partial(as: ProjectFetchResult.self) { partial = p }
                        return FetchAnswer(project: id, result: partial, error: e)
                    }
                }
            }
            var out: [FetchAnswer] = []
            for await a in group { out.append(a) }
            return ids.compactMap { id in out.first { $0.project == id } }
        }
        fetching.subtract(ids)
        presentFetch(answers)
        return answers.allSatisfy { $0.error == nil && !$0.result.fetched.isEmpty }
    }

    /// The result line for the answers. A lone failure with nothing else
    /// to say goes through `report(_:)` (the daemon's own words); else it
    /// lists what worked and what did not: “fetched web; api failed: …”,
    /// “fetched web; api has no origin”.
    private func presentFetch(_ answers: [FetchAnswer]) {
        let names = FetchHints.fetchedNames(answers.map { (name: projectName($0.project), repos: $0.result.fetched) })
        let noOrigin = answers.flatMap { $0.result.skippedMessages.map { repoShortName($0.args["repo"] ?? "") } }
        let failures = answers.compactMap(\.error)
        if failures.count == 1, names.isEmpty, noOrigin.isEmpty, let e = failures.first {
            report(e)
            return
        }
        var parts: [String] = []
        if !names.isEmpty { parts.append(String(localized: "fetched \(names.formatted(.list(type: .and)))", comment: "Result line: the repos (or projects) a fetch reached")) }
        for name in noOrigin { parts.append(String(localized: "\(name) has no origin", comment: "Result line: a repo without an origin remote has nothing to fetch")) }
        for e in failures {
            guard case .rpc(let rpc) = e, let m = rpc.errorMessage else { parts.append(e.description); continue }
            let detail = m.args["detail"] ?? rpc.message
            parts.append(names.isEmpty ? (m.text ?? rpc.message)
                                       : String(localized: "\(repoShortName(m.args["repo"] ?? "")) failed: \(detail)", comment: "Result line: a repo's fetch failed after others worked; git's words"))
        }
        if parts.isEmpty { parts.append(String(localized: "nothing to fetch", comment: "Result line: the projects have no repo with an origin")) }
        show(ok: failures.isEmpty && !names.isEmpty, parts.joined(separator: "; "))
    }
}
