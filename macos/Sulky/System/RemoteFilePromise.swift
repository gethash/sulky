import AppKit
import SulkyKit
import UniformTypeIdentifiers

/// A file of the daemon's other machine dragged out of the tree (board
/// 611): the drag carries a promise, and the fetch starts at the drop. The
/// file is written where it lands under its own name, as a normal file the
/// person may edit; nothing goes back to the host. While it comes, the
/// Finder shows the transfer's progress on the file.
nonisolated final class RemoteFilePromise: NSFilePromiseProvider, NSFilePromiseProviderDelegate {
    private let request: RemoteFileRequest
    private let service: RemoteFileService

    init(request: RemoteFileRequest, service: RemoteFileService) {
        self.request = request
        self.service = service
        super.init()
        let ext = (request.name as NSString).pathExtension
        fileType = (UTType(filenameExtension: ext) ?? .data).identifier
        // The provider is its own delegate: the drag keeps it alive until the
        // drop is served.
        delegate = self
    }

    func filePromiseProvider(_ provider: NSFilePromiseProvider, fileNameForType fileType: String) -> String {
        request.name
    }

    /// The drop is on the main queue, so the transfer starts there.
    func operationQueue(for provider: NSFilePromiseProvider) -> OperationQueue { .main }

    func filePromiseProvider(_ provider: NSFilePromiseProvider, writePromiseTo url: URL, completionHandler: @escaping @Sendable (Error?) -> Void) {
        let service = self.service, request = self.request
        MainActor.assumeIsolated {
            let transfer = service.start(request)
            let progress = Progress(totalUnitCount: 0)
            progress.kind = .file
            progress.setUserInfoObject(Progress.FileOperationKind.downloading, forKey: .fileOperationKindKey)
            progress.fileURL = url
            progress.isCancellable = true
            progress.cancellationHandler = { Task { @MainActor in transfer.cancel() } }
            progress.publish()
            transfer.onProgress = { received, total in
                progress.totalUnitCount = Int64(total)
                progress.completedUnitCount = Int64(received)
            }
            Task { @MainActor in
                defer { progress.unpublish() }
                do {
                    let copy = try await transfer.wait()
                    try RemoteFileService.write(copy: copy, to: url)
                    completionHandler(nil)
                } catch {
                    completionHandler(error)
                }
            }
        }
    }
}
