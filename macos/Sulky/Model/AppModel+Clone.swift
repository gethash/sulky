import Foundation
import SulkyKit

/// New Project on any daemon (board 522): the sheet's one way to look at a
/// folder (`project.inspect_path`), the host's folders as one types
/// (`fs.dirs`), and Clone from URL, whose progress and end arrive as bus
/// events (`project.clone_progress`, `project.clone_done`).
extension AppModel {
    /// A subscription to the clone events: made before `project.clone` is
    /// called, so no event is missed (they can reach the app before the
    /// call returns). The sheet matches them by clone id.
    struct CloneWatch {
        let stream: AsyncStream<CloneUpdate>
        let stop: () -> Void
    }

    func watchClones() -> CloneWatch {
        let (stream, continuation) = AsyncStream<CloneUpdate>.makeStream(bufferingPolicy: .unbounded)
        let id = UUID()
        cloneWatchers[id] = continuation
        return CloneWatch(stream: stream, stop: { [weak self] in
            self?.cloneWatchers[id]?.finish()
            self?.cloneWatchers[id] = nil
        })
    }

    func publishClone(_ update: CloneUpdate) {
        for continuation in cloneWatchers.values { continuation.yield(update) }
    }

    /// What the daemon says about `path` (its own machine's, `~` allowed).
    /// Nil with the refusal shown when the daemon cannot answer.
    func inspect(path: String) async -> RepoFacts? {
        do {
            return RepoFacts(try await client.call(SulkyMethods.projectInspectPath, ProjectInspectParams(path: path)))
        } catch {
            report(error)
            return nil
        }
    }

    /// The folders of the daemon's machine that match `typed`; nil when it
    /// cannot say (the field keeps what it shows).
    func completions(for typed: String) async -> FSDirsResult? {
        try? await client.call(SulkyMethods.fsDirs, FSDirsParams(path: typed))
    }

    /// The machine a folder or a clone lives on, in the sheet's words:
    /// the daemon's host, or this Mac.
    var hostWord: String {
        remoteHost ?? String(localized: "this Mac", comment: "New Project: the machine the daemon runs on, when it is this one")
    }

    /// A cloned project is in: its agent as the sheet chose it, then the
    /// result line as for Add Project, with where it was cloned.
    func finishClonedProject(id: String, dir: String, update: ProjectUpdateParams?) async {
        var refusal: String?
        if var u = update {
            u.project = id
            do { _ = try await client.call(SulkyMethods.projectUpdate, u) } catch { refusal = SulkyError(error).description }
        }
        let host = remoteHost
        let head = host.map { String(localized: "added project \(id) – cloned into \(dir) on \($0)", comment: "Result line: a project was cloned on another machine and added; its id, the folder, the machine") }
            ?? String(localized: "added project \(id) – cloned into \(dir)", comment: "Result line: a project was cloned on this Mac and added; its id, the folder")
        if let refusal {
            show(warning: String(localized: "\(head) – its agent was not set: \(refusal)", comment: "Result line: a cloned project is in, the sheet's agent choice was refused; the line before, the daemon's refusal"))
            return
        }
        let findings = (try? await client.call(SulkyMethods.projectCheck, WorkspaceRef(workspace: id))) ?? []
        let found = findings.filter { $0.level == CheckStatus.ok }.map(\.repo)
        if let m = findings.first(where: { $0.level == CheckStatus.warn && $0.msg?.id == "repo_no_commits" })?.msg {
            let repo = repoShortName(m.args["repo"] ?? "")
            show(warning: String(localized: "\(head) · \(repo) has no commits yet", comment: "Result line: a cloned project whose repo has no commit; the line before, the repo's name"))
        } else if !found.isEmpty {
            show(ok: true, String(localized: "\(head) · AGENTS.md found in \(found.formatted(.list(type: .and)))", comment: "Result line: a cloned project in; the line before, the repos with AGENTS.md"))
        } else {
            show(ok: true, head)
        }
    }

    /// A clone was cancelled: git stopped and the daemon took away what it wrote.
    func reportCloneCancelled(dir: String) {
        show(ok: true, String(localized: "cloning cancelled – the partial clone in \(dir) was removed", comment: "Result line: Cancel Clone in New Project; the folder"))
    }
}
