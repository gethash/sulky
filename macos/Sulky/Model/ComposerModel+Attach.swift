import Foundation
import SulkyKit

/// Files from this Mac in the composer (board 404): where each goes for a
/// daemon on another machine, and what ↩ does while uploads run.
extension ComposerModel {
    /// Files from this Mac – Attach…, a drop, a pasted file. With the
    /// daemon's files here they go as paths; with a daemon on another
    /// machine a picture or text that fits goes as content, read off the
    /// main thread, and anything else, a folder too, uploads to the
    /// workspace while you type.
    func attachFiles(_ urls: [URL]) async {
        defer { focus() }
        let urls = urls.filter(\.isFileURL)
        guard app?.filesAreLocal == false else {
            for url in urls where !attachments.contains(where: { $0.path == url.path }) {
                attachments.append(Attachment(path: url.path))
            }
            return
        }
        for url in urls {
            let read = await Task.detached(priority: .userInitiated) { LocalAttachments.read(url) }.value
            place(read, url: url)
        }
    }

    /// A pasted image: its bytes go as content within the daemon's limits;
    /// over them it uploads for a daemon on another machine, and stays a
    /// refused chip for one here.
    func attachPasted(_ data: Data, name: String) {
        switch RemoteAttach.admit(RemoteAttach.decide(name: name, data: data, convert: LocalAttachments.png), after: attachments) {
        case .accepted(let a):
            if !attachments.contains(a) { attachments.append(a) }
        case .upload:
            if create != nil {
                uploads.addRefused(name: name, .noWorkspace)
            } else if app?.filesAreLocal == false {
                uploads.addPaste(data, name: name)
            } else {
                // The daemon reads the files here and uploads nothing: no limit is named.
                uploads.addRefused(name: name, .overLimit(bytes: data.count, limit: 0))
            }
        case .refused(let reason):
            uploads.addRefused(name: name, reason)
        }
    }

    /// Puts a file from this Mac where it goes.
    private func place(_ read: LocalAttachments.Read, url: URL) {
        let name = url.lastPathComponent
        switch read {
        case .content(let a):
            switch RemoteAttach.admit(.accepted(a), after: attachments) {
            case .accepted(let a):
                if !attachments.contains(a) { attachments.append(a) }
            default:
                // It would tip the prompt over 20 MB as content: it goes as a file.
                upload(url, bytes: LocalAttachments.size(url))
            }
        case .upload(let bytes):
            upload(url, bytes: bytes)
        case .folder:
            if create != nil {
                uploads.addRefused(name: name + "/", kind: .folder, .noWorkspace)
            } else {
                uploads.addFolder(url)
            }
        case .refused(let reason):
            uploads.addRefused(name: name, reason)
        }
    }

    private func upload(_ url: URL, bytes: Int) {
        // A new workspace has no folder to upload to yet.
        if create != nil {
            uploads.addRefused(name: url.lastPathComponent, .noWorkspace)
        } else {
            uploads.addFile(url, size: bytes)
        }
    }

    /// The uploads changed: a message queued behind them goes out with the
    /// last commit.
    func uploadsChanged() {
        guard let queued = queuedSend, uploads.gate == .clear else { return }
        queuedSend = nil
        sendsWhenUploadsFinish = false
        Task { await queued() }
    }

    /// ↩ while uploads run: the message waits.
    func sendWhenUploadsFinish(_ send: @escaping () async -> Void) {
        queuedSend = send
        sendsWhenUploadsFinish = true
    }

    /// Esc: the queued message comes back to the field.
    func takeBackQueuedSend() {
        queuedSend = nil
        sendsWhenUploadsFinish = false
    }
}
