import Foundation
import SulkyKit

/// Fetching a release of sulky from GitHub on this Mac and taking the Linux
/// binary out of its archive (board 117). The runner takes these as
/// closures, so its tests never touch the network or `tar`.
nonisolated enum ReleaseFetch {
    nonisolated struct Failure: Error, CustomStringConvertible {
        var description: String
    }

    /// A small text file (SHA256SUMS).
    static func text(_ url: URL) async throws -> String {
        var request = URLRequest(url: url)
        request.timeoutInterval = 30
        let (data, response) = try await URLSession.shared.data(for: request)
        try check(response, url)
        return String(decoding: data, as: UTF8.self)
    }

    /// The archive into a file of its own in a new temporary folder, with
    /// progress as (received, expected or nil).
    static func download(_ url: URL, progress: @escaping @Sendable (Int64, Int64?) -> Void) async throws -> URL {
        let loader = Loader(progress: progress)
        return try await withTaskCancellationHandler {
            try await loader.start(url)
        } onCancel: {
            loader.cancel()
        }
    }

    /// `member` of a .tar.gz archive as a file of its own, by `tar` (bsdtar
    /// ships with macOS).
    static func unpack(_ archive: URL, member: String) throws -> URL {
        let dir = archive.deletingLastPathComponent().appending(path: "unpacked", directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/tar")
        p.arguments = ["-xzf", archive.path, "-C", dir.path, "--", member]
        let err = Pipe()
        p.standardError = err
        p.standardOutput = FileHandle.nullDevice
        try p.run()
        let text = String(decoding: (try? err.fileHandleForReading.readToEnd()) ?? Data(), as: UTF8.self)
        p.waitUntilExit()
        let file = dir.appending(path: member)
        guard p.terminationStatus == 0, FileManager.default.isReadableFile(atPath: file.path) else {
            let line = text.split(whereSeparator: \.isNewline).last.map(String.init) ?? "tar exited with \(p.terminationStatus)"
            throw Failure(description: line)
        }
        return file
    }

    /// Removes the folder `download` made for `archive` (and what `unpack`
    /// put beside it), after the run ends.
    static func discard(_ archive: URL?) {
        guard let dir = archive?.deletingLastPathComponent(), dir.lastPathComponent.hasPrefix("sulky-release-") else { return }
        try? FileManager.default.removeItem(at: dir)
    }

    private static func check(_ response: URLResponse, _ url: URL) throws {
        if let http = response as? HTTPURLResponse, !(200..<300).contains(http.statusCode) {
            throw Failure(description: "\(url.lastPathComponent): HTTP \(http.statusCode)")
        }
    }

    /// One download with progress. A download task of the shared session
    /// would give no progress; this one has its own delegate.
    private nonisolated final class Loader: NSObject, URLSessionDownloadDelegate, @unchecked Sendable {
        private let progress: @Sendable (Int64, Int64?) -> Void
        private let lock = NSLock()
        private var continuation: CheckedContinuation<URL, Error>?
        private var task: URLSessionDownloadTask?
        private var session: URLSession?
        private var cancelled = false

        init(progress: @escaping @Sendable (Int64, Int64?) -> Void) {
            self.progress = progress
        }

        func start(_ url: URL) async throws -> URL {
            try await withCheckedThrowingContinuation { (cont: CheckedContinuation<URL, Error>) in
                lock.lock()
                if cancelled {
                    lock.unlock()
                    cont.resume(throwing: CancellationError())
                    return
                }
                continuation = cont
                let s = URLSession(configuration: .ephemeral, delegate: self, delegateQueue: nil)
                session = s
                let t = s.downloadTask(with: url)
                task = t
                lock.unlock()
                t.resume()
            }
        }

        func cancel() {
            lock.lock()
            cancelled = true
            let t = task
            lock.unlock()
            t?.cancel()
        }

        private func finish(_ result: Result<URL, Error>) {
            lock.lock()
            let c = continuation
            continuation = nil
            let s = session
            session = nil
            lock.unlock()
            s?.finishTasksAndInvalidate()
            guard let c else { return }
            switch result {
            case .success(let u): c.resume(returning: u)
            case .failure(let e): c.resume(throwing: e)
            }
        }

        func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didWriteData bytesWritten: Int64,
                        totalBytesWritten: Int64, totalBytesExpectedToWrite: Int64) {
            progress(totalBytesWritten, totalBytesExpectedToWrite > 0 ? totalBytesExpectedToWrite : nil)
        }

        func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {
            if let http = downloadTask.response as? HTTPURLResponse, !(200..<300).contains(http.statusCode) {
                let name = downloadTask.originalRequest?.url?.lastPathComponent ?? "download"
                finish(.failure(Failure(description: "\(name): HTTP \(http.statusCode)")))
                return
            }
            // The system deletes `location` when this returns: move it.
            do {
                let dir = FileManager.default.temporaryDirectory.appending(path: "sulky-release-\(UUID().uuidString)", directoryHint: .isDirectory)
                try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
                let file = dir.appending(path: "archive.tar.gz")
                try FileManager.default.moveItem(at: location, to: file)
                finish(.success(file))
            } catch {
                finish(.failure(error))
            }
        }

        func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
            if let error { finish(.failure((error as? URLError)?.code == .cancelled ? CancellationError() : error)) }
        }
    }
}
