import AppKit
import SulkyKit
import SwiftUI

/// Files on a daemon's other machine in the window (board 611): what the
/// tree, the lenses, the preview pane and the transcript ask for when the
/// daemon's files are not this Mac's. Each reads the file through the
/// daemon (`RemoteFileService`), never its path here.
extension AppModel {
    /// The fetching of the daemon's files and the copies kept of them.
    var remoteFiles: RemoteFileService {
        if let s = remoteFilesStorage { return s }
        let s = RemoteFileService(app: self)
        remoteFilesStorage = s
        return s
    }

    /// A file of workspace `ref`, in the repo as the tree names it.
    func remoteRequest(ref: String, repo: WorkspaceRepo, path: String) -> RemoteFileRequest {
        .file(workspace: ref, repo: repo.repoId, path: path)
    }

    /// Space on a file of the daemon's machine: fetch, then Quick Look.
    func quickLookRemote(ref: String, repo: WorkspaceRepo, path: String) {
        RemotePresenter.shared.preview(remoteRequest(ref: ref, repo: repo, path: path), service: remoteFiles)
    }

    /// The same for a row that names its repo by folder (the lenses' tabs);
    /// false when no workspace is in front or the repo is not one of its.
    @discardableResult
    func quickLookRemote(repoPath: String, path: String) -> Bool {
        guard let ref = selectedRef, let repo = row(for: ref)?.workspace.repos.first(where: { $0.path == repoPath }) else { return false }
        quickLookRemote(ref: ref, repo: repo, path: path)
        return true
    }

    /// Save a Copy… in a file's menu.
    func saveCopy(ref: String, repo: WorkspaceRepo, path: String) {
        RemotePresenter.shared.saveCopy(remoteRequest(ref: ref, repo: repo, path: path), service: remoteFiles)
    }

    /// What a drag out of the tree carries when the files are elsewhere: a
    /// promise that starts the fetch at the drop. A folder carries nothing.
    func remoteDrag(ref: String, repo: WorkspaceRepo, path: String, dir: Bool) -> NSPasteboardWriting? {
        guard !filesAreLocal, !dir, !path.isEmpty else { return nil }
        return RemoteFilePromise(request: remoteRequest(ref: ref, repo: repo, path: path), service: remoteFiles)
    }

    /// What the transcript of workspace `ref` may fetch: nil while the
    /// daemon's files are this Mac's.
    func remoteFilesScope(ref: String?) -> RemoteFilesScope? {
        guard !filesAreLocal, let ref else { return nil }
        let id = ref == selectedRef ? (session.session?.id ?? "") : ""
        return RemoteFilesScope(service: remoteFiles, workspace: ref, session: id)
    }
}

/// What a transcript needs to fetch an image or a file of its workspace
/// from the daemon's machine (`\.remoteFiles`): the service and whose
/// transcript it is. The session when it is known, else the workspace's
/// latest one answers.
struct RemoteFilesScope: Equatable {
    let service: RemoteFileService
    let workspace: String
    let session: String

    static func == (a: Self, b: Self) -> Bool {
        a.service === b.service && a.workspace == b.workspace && a.session == b.session
    }

    /// The request for an image of the message at `seq`: a file inside a
    /// repo through `workspace.blob` (its absolute path as the daemon
    /// names it), any other through `session.image`.
    func request(_ source: DaemonFiles.ImageSource, seq: Int) -> RemoteFileRequest? {
        switch source {
        case .asBefore: nil
        case .blob(let root, let path): limited(.file(workspace: workspace, path: (root as NSString).appendingPathComponent(path)))
        case .session(let src): .image(session: session, workspace: session.isEmpty ? workspace : "", seq: seq, src: src)
        }
    }

    /// An image in the transcript is at most what `session.image` sends.
    private func limited(_ r: RemoteFileRequest) -> RemoteFileRequest {
        var r = r
        r.limit = Self.maxImage
        return r
    }

    static let maxImage = 10 << 20

    /// The request a link's Download… makes.
    func download(src: String, seq: Int) -> RemoteFileRequest {
        .image(session: session, workspace: session.isEmpty ? workspace : "", seq: seq, src: src)
    }
}

extension EnvironmentValues {
    /// What the transcript may fetch from the daemon's machine; nil: the
    /// daemon's files are this Mac's, or no workspace is in view.
    @Entry var remoteFiles: RemoteFilesScope? = nil
    /// The seq of the message being drawn: which message an image or a link
    /// belongs to when the daemon is asked for it (`session.image`).
    @Entry var messageSeq: Int? = nil
}
