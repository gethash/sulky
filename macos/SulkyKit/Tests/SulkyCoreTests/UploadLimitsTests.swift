import SulkyKit
import Testing

/// What the daemon takes of one upload, as the app reads it from
/// `system.check` (board 404).
struct UploadLimitsTests {
    /// A daemon that predates the limits sends 0: its defaults apply.
    @Test func absentValuesAreTheDefaults() {
        #expect(UploadLimits(system: nil) == UploadLimits(max: 200 << 20, quota: 1 << 30))
        #expect(UploadLimits(system: SystemCheckResult()) == UploadLimits())
        #expect(UploadLimits(uploadMax: nil, uploadQuota: nil) == UploadLimits())
        #expect(UploadLimits(uploadMax: -1, uploadQuota: 0) == UploadLimits())
    }

    /// The daemon's numbers win; one of the two may be missing.
    @Test func theDaemonsNumbersWin() {
        let system = SystemCheckResult(uploadMax: 5 << 20, uploadQuota: 8 << 20)
        #expect(UploadLimits(system: system) == UploadLimits(max: 5 << 20, quota: 8 << 20))
        #expect(UploadLimits(uploadMax: 5 << 20, uploadQuota: nil) == UploadLimits(max: 5 << 20, quota: 1 << 30))
    }

    /// A file is refused over the limit, and only over it.
    @Test func aFileOverTheLimitIsRefused() {
        let limits = UploadLimits(max: 5 << 20, quota: 8 << 20)
        #expect(limits.refusal(file: 5 << 20) == nil)
        #expect(limits.refusal(file: (5 << 20) + 1) == .overLimit(bytes: (5 << 20) + 1, limit: 5 << 20))
        // Above the quota the daemon still answers with the file limit (it is never above the quota).
        #expect(limits.refusal(file: 9 << 20) == .overLimit(bytes: 9 << 20, limit: 5 << 20))
    }

    /// A folder over the quota names the quota; between the file limit
    /// and the quota it names the limit; the tar may not pass the smaller.
    @Test func aFolderOverTheQuotaIsRefused() {
        let limits = UploadLimits(max: 5 << 20, quota: 8 << 20)
        #expect(limits.folderLimit == 5 << 20)
        #expect(limits.refusal(folder: 5 << 20) == nil)
        #expect(limits.refusal(folder: 6 << 20) == .overLimit(bytes: 6 << 20, limit: 5 << 20))
        #expect(limits.refusal(folder: 9 << 20) == .overQuota(bytes: 9 << 20, limit: 8 << 20, used: nil))
        #expect(UploadLimits().refusal(folder: (1 << 30) + 1) == .overQuota(bytes: (1 << 30) + 1, limit: 1 << 30, used: nil))
    }
}
