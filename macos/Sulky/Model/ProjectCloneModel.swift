import Foundation
import Observation
import SulkyKit

/// Clone from URL in New Project (board 522): `project.clone`, then the
/// host's progress and end as bus events, matched by clone id. The call
/// carries the agent the sheet chose (the daemon refuses bad settings before
/// git starts) and the daemon adds the project, with it, when the clone is
/// done; the sheet then reports. The pure parts (the form, git's line, the failures,
/// the flow's phases) are Core's `CloneForm`, `CloneProgressLine`,
/// `CloneFailure` and `CloneFlow`.
@Observable final class ProjectCloneModel {
    var form: CloneForm
    private(set) var flow = CloneFlow()
    /// Cancel was asked before the daemon answered `project.clone`.
    @ObservationIgnored private var cancelAsked = false
    /// Ends the event subscription of the clone in progress.
    @ObservationIgnored private var stopWatching: (() -> Void)?

    init(form: CloneForm = CloneForm(), flow: CloneFlow = CloneFlow()) {
        self.form = form
        self.flow = flow
    }

    /// Clones into `form`'s target and runs until the end. Resolves when the
    /// flow is over (done, failed or cancelled); `flow.phase` says which.
    func clone(app: AppModel, id: String, name: String, agent: ProjectAgentSettings = ProjectAgentSettings()) async {
        guard !flow.isBusy else { return }
        flow.begin()
        cancelAsked = false
        // Subscribe first: the events can arrive before the call returns.
        let watch = app.watchClones()
        stopWatching = watch.stop
        defer {
            watch.stop()
            stopWatching = nil
        }
        let started: ProjectCloneResult
        do {
            started = try await app.client.call(SulkyMethods.projectClone, form.params(id: id, name: name, agent: agent))
        } catch {
            flow.refused(SulkyError(error).description)
            return
        }
        flow.started(started)
        if cancelAsked { await sendCancel(app: app) }
        for await update in watch.stream {
            flow.apply(update)
            if !flow.isBusy { break }
        }
    }

    /// Cancel Clone: git stops and the daemon removes what the clone wrote;
    /// the end arrives as the done event.
    func cancel(app: AppModel) {
        switch flow.phase {
        case .starting:
            cancelAsked = true
        case .running:
            Task { await sendCancel(app: app) }
        default:
            break
        }
    }

    private func sendCancel(app: AppModel) async {
        flow.cancelRequested()
        do {
            _ = try await app.client.call(SulkyMethods.projectCloneCancel, ProjectCloneRef(cloneId: flow.cloneID))
        } catch {
            // The clone ended meanwhile ("no clone in progress"): its
            // done event is on its way.
        }
    }

    /// The board has the project although no end came (the connection
    /// dropped while the clone ran).
    func boardChanged(_ projectIDs: [String]) {
        flow.boardHasProject(projectIDs)
        if !flow.isBusy { stopWatching?() }
    }

    func reset() { flow.reset() }
}
