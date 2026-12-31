import SulkyKit
import SwiftUI
@testable import Sulky

/// A new project on another machine (board 522): the path field that
/// completes from the host, Clone from URL and its states, and the two
/// result lines. The daemon is devbox.
extension Scenes {
    /// The sheet for sulky on devbox with the repos part in `source`.
    @MainActor private static func cloneSheet(source: NewProjectSheet.Source = .clone, clone: ProjectCloneModel? = nil,
                                              path: (text: String, completion: PathCompletion, note: String?)? = nil) -> AnyView {
        AnyView(NewProjectSheet(staged: "sulky", folders: [], choice: StartChoice(harness: "claude"), facts: [:],
                                source: source, clone: clone, path: path)
            .environment(devboxModel()))
    }

    private static let cloneURL = "git@github.com:gethash/sulky.git"

    private static func cloneForm() -> CloneForm {
        CloneForm(url: cloneURL, cloneDir: "~/src")
    }

    /// A clone that started on devbox, with what happened since.
    private static func cloneFlow(_ updates: [CloneUpdate] = []) -> CloneFlow {
        var flow = CloneFlow()
        flow.begin()
        flow.started(ProjectCloneResult(cloneId: "c1", dir: "/home/berk/src/sulky", id: "sulky"))
        updates.forEach { flow.apply($0) }
        return flow
    }

    static let cloneScenes: [GalleryScene] = [
        GalleryScene(id: "522-path-completion", source: .board, title: "A project on another machine: the path field completes from devbox", width: 600) {
            var completion = PathCompletion()
            let dirs = [
                FSDir(name: "sulky", path: "/home/berk/src/sulky", git: true, branch: "main"),
                FSDir(name: "sulky-website", path: "/home/berk/src/sulky-website", git: true, branch: "gh-pages"),
                FSDir(name: "sulky-notes", path: "/home/berk/src/sulky-notes"),
                FSDir(name: "sulphur", path: "/home/berk/src/sulphur", git: true, branch: "master"),
            ]
            completion.update(typed: "~/src/sul", result: FSDirsResult(dir: "/home/berk/src", prefix: "sul", dirs: dirs))
            return cloneSheet(source: .folder, path: ("~/src/sul", completion, nil))
        },
        GalleryScene(id: "522-path-missing", source: .board, title: "A typed folder that devbox does not have", width: 600) {
            cloneSheet(source: .folder, path: ("~/src/sulk", PathCompletion(), "~/src/sulk does not exist on devbox"))
        },
        GalleryScene(id: "522-clone", source: .board, title: "Clone from URL: the target defaults to ~/src/<name>", width: 600) {
            cloneSheet(clone: ProjectCloneModel(form: cloneForm()))
        },
        GalleryScene(id: "522-cloning", source: .board, title: "Cloning: the remote's own progress; Cancel removes what was written", width: 600) {
            let progress = CloneProgress(cloneId: "c1", phase: "receiving", percent: 42, detail: "Receiving objects:  42% (3812/9044), 18.4 MiB | 3.1 MiB/s")
            return cloneSheet(clone: ProjectCloneModel(form: cloneForm(), flow: cloneFlow([.progress(progress)])))
        },
        GalleryScene(id: "522-clone-credentials", source: .board, title: "Errors in place: devbox's credentials, in devbox's words", width: 600) {
            let done = CloneDone(cloneId: "c1", dir: "/home/berk/src/sulky",
                                 error: "git clone failed: git@github.com: Permission denied (publickey).; fatal: Could not read from remote repository.")
            return cloneSheet(clone: ProjectCloneModel(form: cloneForm(), flow: cloneFlow([.done(done)])))
        },
        GalleryScene(id: "522-clone-exists", source: .board, title: "The target exists: nothing is overwritten, two ways forward", width: 600) {
            var flow = CloneFlow()
            flow.begin()
            flow.refused("/home/berk/src/sulky already exists and is not empty")
            return cloneSheet(clone: ProjectCloneModel(form: cloneForm(), flow: flow))
        },
        GalleryScene(id: "522-clone-results", source: .board, title: "When it ends: the window's result line", width: 760) {
            let m = devboxModel()
            return AnyView(VStack(alignment: .leading, spacing: Space.s3) {
                ResultLine(message: ResultMessage(ok: true, text: "added project sulky – cloned into ~/src/sulky on devbox · AGENTS.md found in sulky"))
                ResultLine(message: ResultMessage(ok: true, text: "cloning cancelled – the partial clone in ~/src/sulky was removed"))
            }
            .environment(m)
            .padding(Space.s4))
        },
    ]
}
