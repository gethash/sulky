import Foundation

/// How a file goes to the workspace of a daemon on another machine in
/// chunks (`upload.begin`, `upload.put`, `upload.commit`; board 404, the
/// reference is `api.Client.Upload` and `internal/attention/remote.go`):
/// the chunk size, where to continue after a failure, and what a failure
/// means for the chip.
public struct UploadPlan: Equatable, Sendable {
    /// The most one `upload.put` carries from here. The daemon allows 4 MiB;
    /// smaller chunks keep the connection free for the app's other calls
    /// and let the bar move on a slow link.
    public static let ceiling = 2 << 20

    public let size: Int
    public let chunk: Int

    /// `offered` is the chunk size `upload.begin` answered.
    public init(size: Int, offered: Int) {
        self.size = max(size, 0)
        chunk = max(1, min(offered > 0 ? offered : Self.ceiling, Self.ceiling))
    }

    public enum Step: Equatable, Sendable {
        /// Send `length` bytes of the file from `offset`.
        case put(offset: Int, length: Int)
        case commit
    }

    /// What follows once the daemon holds `received` bytes.
    public func step(at received: Int) -> Step {
        guard received < size else { return .commit }
        let at = max(received, 0)
        return .put(offset: at, length: min(chunk, size - at))
    }

    /// How many puts are left from `received`.
    public func puts(from received: Int) -> Int {
        let left = size - max(received, 0)
        return left <= 0 ? 0 : (left + chunk - 1) / chunk
    }

    /// The text the agent is told for a folder that came as a tar: the
    /// same words as the CLI (`folderNote` in cmd/sulky/attach.go).
    /// `name` is the tar's name (`assets.tar`), `relative` the path
    /// `upload.commit` returned under the workspace.
    public static func folderNote(name: String, relative: String) -> String {
        let folder = name.hasSuffix(".tar") ? String(name.dropLast(4)) : name
        let into = ".sulky/uploads"
        return "The folder \(folder) is attached as the tar archive \(relative), in this workspace. Unpack it first with `tar -xf \(relative) -C \(into)`; the files are then in \(into)/\(folder)/."
    }

    /// The name `upload.delete` takes for a committed file: the last element
    /// of `UploadCommitResult.relative` (`a1b2c3-shot.png`, the daemon's
    /// short id included), not `UploadCommitResult.name`, which lacks the id.
    public static func storedName(relative: String) -> String {
        relative.split(separator: "/").last.map(String.init) ?? relative
    }

    /// The prompt's text with a note for each folder appended, as the CLI does.
    public static func text(_ text: String, notes: [String]) -> String {
        guard !notes.isEmpty else { return text }
        return ([text] + notes).joined(separator: "\n\n").trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// Why an upload call failed, from the error the daemon (or the
/// connection) answered with.
public enum UploadFailure: Equatable, Sendable {
    /// `upload_too_large`: over what one file may be (`upload_max`).
    case tooLarge(limit: Int)
    /// `upload_quota`: the workspace holds `free` of its `limit` still.
    case quota(free: Int, limit: Int)
    /// `upload_gone`: the daemon does not know the upload (dropped after 10
    /// minutes without a chunk, or its workspace left).
    case gone
    /// `upload_mismatch`: the bytes did not hash to what begin said; the
    /// daemon dropped the upload.
    case mismatch
    /// A put at the wrong offset or a commit that came early: the daemon
    /// holds `received` bytes, continue there.
    case offset(received: Int)
    /// The connection ended; the upload may still be there.
    case lost
    case other(String)

    /// What `error` means for an upload.
    public static func classify(_ error: Error) -> UploadFailure {
        switch SulkyError(error) {
        case .disconnected, .connect: return .lost
        case .rpc(let e):
            if let m = e.errorMessage {
                func n(_ key: String) -> Int { Int(m.args[key] ?? "") ?? 0 }
                switch m.id {
                case "upload_too_large": return .tooLarge(limit: n("limit"))
                case "upload_quota": return .quota(free: n("free"), limit: n("limit"))
                case "upload_gone": return .gone
                case "upload_mismatch": return .mismatch
                default: break
                }
            }
            struct Held: Decodable { var received: Int? }
            if let received = e.partial(as: Held.self)?.received { return .offset(received: received) }
            return .other(e.message)
        case .apiMismatch, .decode: return .other(SulkyError(error).description)
        }
    }

    /// What the runner does about it.
    public enum Recovery: Equatable, Sendable {
        /// Put on from this offset.
        case continueAt(Int)
        /// Begin again from nothing.
        case restart
        /// The daemon will not take the file.
        case refuse(RemoteRefusal)
        /// The chip says it failed and offers Retry.
        case fail
    }

    /// `restarts` is how many times the upload began again already: once
    /// is cured, a second time the file is the problem.
    public func recovery(size: Int, restarts: Int) -> Recovery {
        switch self {
        case .offset(let received):
            return received >= 0 && received <= size ? .continueAt(received) : (restarts < 1 ? .restart : .fail)
        case .gone, .mismatch:
            return restarts < 1 ? .restart : .fail
        case .tooLarge(let limit):
            return .refuse(.overLimit(bytes: size, limit: limit))
        case .quota(let free, let limit):
            return .refuse(.overQuota(bytes: size, limit: limit, used: max(limit - free, 0)))
        case .lost, .other:
            return .fail
        }
    }
}

/// What the strip above the composer and Send know about the files that
/// are uploading (board 404).
public struct UploadFacts: Equatable, Sendable {
    public enum Phase: Equatable, Sendable {
        /// A new workspace's chip: the file waits here until the workspace
        /// exists (`NewWorkspaceStart`), then uploads.
        case pending
        /// Hashing or packing a folder: nothing sent yet.
        case preparing
        case uploading
        case ready
        case failed
        case refused
    }

    public var phase: Phase
    /// Bytes the daemon holds, and what the upload comes to in all.
    public var sent: Int
    public var total: Int

    public init(phase: Phase, sent: Int = 0, total: Int = 0) {
        self.phase = phase
        self.sent = sent
        self.total = total
    }
}

/// The line between transcript and composer while files upload.
public enum UploadStrip: Equatable, Sendable {
    case none
    /// “Uploading 3 files to devbox · 12.8 of 27.6 MB”: every upload of the
    /// prompt while one is under way.
    case uploading(files: Int, sent: Int, total: Int)
    /// A failed upload or a refused file blocks sending.
    case blocked(failed: Int, refused: Int)

    public init(_ items: [UploadFacts]) {
        let failed = items.filter { $0.phase == .failed }.count
        let refused = items.filter { $0.phase == .refused }.count
        if failed + refused > 0 {
            self = .blocked(failed: failed, refused: refused)
            return
        }
        let uploads = items.filter { $0.phase != .refused && $0.phase != .pending }
        guard uploads.contains(where: { $0.phase == .preparing || $0.phase == .uploading }) else {
            self = .none
            return
        }
        self = .uploading(files: uploads.count, sent: uploads.reduce(0) { $0 + min($1.sent, $1.total) }, total: uploads.reduce(0) { $0 + $1.total })
    }
}

/// What ↩ does with the files of the prompt.
public enum UploadGate: Equatable, Sendable {
    /// Nothing is left to upload: send.
    case clear
    /// Uploads run: the message waits and goes out by itself with the last
    /// commit.
    case wait
    /// A failed upload or a refused file: sending waits for Retry or ×.
    case blocked

    public init(_ items: [UploadFacts]) {
        if items.contains(where: { $0.phase == .failed || $0.phase == .refused }) {
            self = .blocked
        } else if items.contains(where: { $0.phase == .preparing || $0.phase == .uploading }) {
            self = .wait
        } else {
            self = .clear
        }
    }
}
