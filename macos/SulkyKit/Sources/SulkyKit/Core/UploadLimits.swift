import Foundation

/// What the daemon takes of one upload (board 404): the most one file may
/// be, and what one workspace's upload folder holds. The daemon says both in
/// `system.check` (`upload_max` is already the smaller of its setting and the
/// quota); a daemon that predates them sends nothing, and its defaults
/// (`internal/config`: 200 MiB, 1 GiB) apply. The app refuses at the drop
/// what the daemon would refuse at `upload.begin`, so a 4 GB file is never
/// hashed and a folder never packed for nothing.
public struct UploadLimits: Equatable, Sendable {
    public static let defaultMax = 200 << 20
    public static let defaultQuota = 1 << 30

    public var max: Int
    public var quota: Int

    public init(max: Int = defaultMax, quota: Int = defaultQuota) {
        self.max = max
        self.quota = quota
    }

    /// From the two values as the API carries them: 0 (absent) is the default.
    public init(uploadMax: Int?, uploadQuota: Int?) {
        self.init(max: (uploadMax ?? 0) > 0 ? uploadMax ?? 0 : Self.defaultMax,
                  quota: (uploadQuota ?? 0) > 0 ? uploadQuota ?? 0 : Self.defaultQuota)
    }

    /// From the daemon's `system.check`; nil while it has not answered.
    public init(system: SystemCheckResult?) {
        self.init(uploadMax: system?.uploadMax, uploadQuota: system?.uploadQuota)
    }

    /// The most a folder's tar may come to: it uploads like a file, so the
    /// file limit holds for it, and the quota bounds it.
    public var folderLimit: Int { Swift.min(max, quota) }

    /// Why a file of `bytes` is refused at the drop; nil when it may go.
    /// The daemon answers `upload_too_large` for it (its `max` is never
    /// above the quota), and so does this.
    public func refusal(file bytes: Int) -> RemoteRefusal? {
        bytes > max ? .overLimit(bytes: bytes, limit: max) : nil
    }

    /// Why a folder whose files (or whose tar) come to `bytes` is refused:
    /// over the quota it says what the workspace holds at most; over only
    /// the file limit, that one.
    public func refusal(folder bytes: Int) -> RemoteRefusal? {
        if bytes > quota { return .overQuota(bytes: bytes, limit: quota, used: nil) }
        return refusal(file: bytes)
    }
}
