import Foundation
import SulkyKit

/// Fetch (boards 608, 701, 702, 703 and 707): `project.fetch` brings a project's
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

/// The words of the forge's hints with their counts (boards 701, 702 and 703,
/// 43, 48g): which count says what is `FetchHints`' (SulkyKit), these are
/// the localized sentences. A count the daemon has not read yet leaves the
/// words as they were before; the count itself never breaks inside, and
/// a narrow row wraps before the “·” that leads to it.
enum FetchWords {
    typealias Count = FetchHints.NewCommits

    /// “origin/main moved” and, once read, “ · 3 new commits”.
    static func moved(_ base: String, _ count: Count) -> String {
        let head = String(localized: "origin/\(base) moved", comment: "Git: the forge says origin/<base> is newer than the local copy")
        guard let n = newCommits(count) else { return head }
        return head + FetchHints.tail(n)
    }

    /// “origin main has moved, 3 new commits” (VoiceOver reads the slash badly).
    static func movedSpoken(_ base: String, _ count: Count) -> String {
        let head = String(localized: "origin \(base.replacingOccurrences(of: "/", with: " ")) has moved", comment: "Git: origin/<base> moved, for VoiceOver")
        guard let n = newCommits(count, spoken: true) else { return head }
        return head + ", " + n
    }

    /// “3 new commits”, “1 new commit”, “99+ new commits”; nil while the
    /// count is not read.
    static func newCommits(_ count: Count, spoken: Bool = false) -> String? {
        switch count {
        case .unknown: nil
        case .few(let n): String(localized: "\(n) new commits", comment: "Git: how many commits the forge has that the local copy lacks, after “origin/main moved ·”")
        case .many: spoken ? String(localized: "more than 99 new commits", comment: "Git: the forge has 100 or more new commits, for VoiceOver")
                           : String(localized: "99+ new commits", comment: "Git: the forge has 100 or more commits that the local copy lacks")
        }
    }

    /// “origin/sulky/x has 2 new commits”, “origin/sulky/x has new commits”.
    static func branchHas(_ branch: String, _ count: Count) -> String {
        "origin/\(branch) " + has(count)
    }

    /// “origin sulky x has 2 new commits” (VoiceOver).
    static func branchHasSpoken(_ branch: String, _ count: Count) -> String {
        "origin \(branch.replacingOccurrences(of: "/", with: " ")) " + has(count, spoken: true)
    }

    /// The Push sheet's row: “origin/sulky/x has 2 new commits – fetch first”.
    static func branchFetchFirst(_ branch: String, _ count: Count) -> String {
        guard count.isKnown else {
            return String(localized: "origin/\(branch) has new commits – fetch first", comment: "Push sheet: the forge says the pull request's branch has commits the local branch lacks")
        }
        return String(localized: "\(branchHas(branch, count)) – fetch first", comment: "Push sheet: the branch and how many new commits it has on the forge, then what to do")
    }

    private static func has(_ count: Count, spoken: Bool = false) -> String {
        switch count {
        case .unknown: String(localized: "has new commits", comment: "Git: the pull request's branch has commits the local branch lacks, no count yet")
        case .few(let n): FetchHints.unbreakable(String(localized: "has \(n) new commits", comment: "Git: the pull request's branch has commits the local branch lacks; the count"))
        case .many: FetchHints.unbreakable(spoken ? String(localized: "has more than 99 new commits", comment: "Git: the pull request's branch has 100 or more new commits, for VoiceOver")
                                                  : String(localized: "has 99+ new commits", comment: "Git: the pull request's branch has 100 or more commits the local branch lacks"))
        }
    }

    /// The Git view's State cell: “branch moved · 2 new”, “branch moved”.
    static func branchState(_ count: Count) -> String {
        let head = String(localized: "branch moved", comment: "Project › Git: state, the pull request's branch has new commits on the forge")
        switch count {
        case .unknown: return head
        case .few(let n): return head + FetchHints.tail(String(localized: "\(n) new", comment: "Project › Git: state, after “branch moved ·”: how many commits the branch has on the forge"))
        case .many: return head + FetchHints.tail(String(localized: "99+ new", comment: "Project › Git: state, after “branch moved ·”: 100 or more commits"))
        }
    }

    static func branchStateSpoken(_ count: Count) -> String {
        guard let n = newCommits(count, spoken: true) else {
            return String(localized: "branch moved, the pull request's branch has new commits", comment: "Project › Git: state for VoiceOver")
        }
        return String(localized: "branch moved, \(n)", comment: "Project › Git: state for VoiceOver; the count, e.g. 2 new commits")
    }
}
