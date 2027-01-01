import Foundation
import SulkyKit
import Testing

/// Uploading to a daemon on another machine (board 404): the chunks, what
/// each failure means, and what the strip and ↩ know.
struct UploadPlanTests {
    /// The steps cover the file in chunks of at most the ceiling, then commit.
    @Test func stepsFromWhereTheDaemonIs() {
        let plan = UploadPlan(size: 5 << 20, offered: 4 << 20)
        #expect(plan.chunk == UploadPlan.ceiling)
        #expect(plan.step(at: 0) == .put(offset: 0, length: 2 << 20))
        #expect(plan.step(at: 4 << 20) == .put(offset: 4 << 20, length: 1 << 20))
        #expect(plan.step(at: 5 << 20) == .commit)
        #expect(plan.puts(from: 0) == 3 && plan.puts(from: 3 << 20) == 1 && plan.puts(from: 5 << 20) == 0)
        #expect(UploadPlan(size: 0, offered: 4 << 20).step(at: 0) == .commit)
        #expect(UploadPlan(size: 100, offered: 10).chunk == 10)
        #expect(UploadPlan(size: 100, offered: 0).chunk == UploadPlan.ceiling)
    }

    /// The agent's note for a folder, word for word the CLI's, and the
    /// prompt's text with the notes after it.
    @Test func theFolderNote() {
        let note = UploadPlan.folderNote(name: "assets.tar", relative: ".sulky/uploads/a1b2c3-assets.tar")
        #expect(note == "The folder assets is attached as the tar archive .sulky/uploads/a1b2c3-assets.tar, in this workspace. Unpack it first with `tar -xf .sulky/uploads/a1b2c3-assets.tar -C .sulky/uploads`; the files are then in .sulky/uploads/assets/.")
        #expect(UploadPlan.text("Look", notes: [note]) == "Look\n\n" + note)
        #expect(UploadPlan.text("", notes: [note]) == note)
        #expect(UploadPlan.text("Look", notes: []) == "Look")
    }

    /// `upload.delete` takes the stored name, the short id included.
    @Test func theStoredName() {
        #expect(UploadPlan.storedName(relative: ".sulky/uploads/a1b2c3-shot.png") == "a1b2c3-shot.png")
        #expect(UploadPlan.storedName(relative: "a1b2c3-shot.png") == "a1b2c3-shot.png")
        #expect(UploadPlan.storedName(relative: "") == "")
    }

    private func rpc(_ id: String, _ args: [String: String] = [:]) -> SulkyError {
        let message = JSONValue.object(["id": .string(id), "args": .object(args.mapValues { .string($0) })])
        return .rpc(RPCError(code: -32000, message: "english", data: .object(["error_message": message])))
    }

    /// The daemon's message ids, a held offset and a dropped connection.
    @Test func failuresAreTold() {
        #expect(UploadFailure.classify(rpc("upload_too_large", ["name": "dump.sql", "size": "431000000", "limit": "209715200"])) == .tooLarge(limit: 209_715_200))
        #expect(UploadFailure.classify(rpc("upload_quota", ["workspace": "shop/x", "free": "100", "limit": "1000"])) == .quota(free: 100, limit: 1000))
        #expect(UploadFailure.classify(rpc("upload_gone")) == .gone)
        #expect(UploadFailure.classify(rpc("upload_mismatch")) == .mismatch)
        let held = SulkyError.rpc(RPCError(code: RPCCode.invalidParams, message: "chunk at offset 9", data: .object(["received": .number(4_194_304)])))
        #expect(UploadFailure.classify(held) == .offset(received: 4_194_304))
        #expect(UploadFailure.classify(SulkyError.disconnected(reason: "eof")) == .lost)
        #expect(UploadFailure.classify(SulkyError.rpc(RPCError(code: -32000, message: "disk full"))) == .other("disk full"))
    }

    /// Continue where the daemon is, begin again once for a dropped
    /// upload, refuse what the daemon will not take, and leave the rest to Retry.
    @Test func whatToDoAboutIt() {
        let size = 10_000
        #expect(UploadFailure.offset(received: 4096).recovery(size: size, restarts: 0) == .continueAt(4096))
        #expect(UploadFailure.offset(received: size + 1).recovery(size: size, restarts: 0) == .restart)
        #expect(UploadFailure.gone.recovery(size: size, restarts: 0) == .restart)
        #expect(UploadFailure.gone.recovery(size: size, restarts: 1) == .fail)
        #expect(UploadFailure.mismatch.recovery(size: size, restarts: 1) == .fail)
        #expect(UploadFailure.tooLarge(limit: 5000).recovery(size: size, restarts: 0) == .refuse(.overLimit(bytes: size, limit: 5000)))
        #expect(UploadFailure.quota(free: 400, limit: 1000).recovery(size: size, restarts: 0) == .refuse(.overQuota(bytes: size, limit: 1000, used: 600)))
        #expect(UploadFailure.lost.recovery(size: size, restarts: 0) == .fail)
        #expect(UploadFailure.other("x").recovery(size: size, restarts: 0) == .fail)
    }

    /// Binary units like the daemon's limits, a zero decimal dropped, the
    /// sent bytes in the total's unit.
    @Test func sizesAsTheChipSaysThem() {
        let mb = 1 << 20
        #expect(UploadSizeWords.size(200 * mb) == "200 MB" && UploadSizeWords.size(1 << 30) == "1 GB")
        #expect(UploadSizeWords.size(Int(8.4 * Double(mb))) == "8.4 MB" && UploadSizeWords.size(412 << 10) == "412 KB")
        #expect(UploadSizeWords.size(0) == "0 bytes" && UploadSizeWords.size(900) == "900 bytes")
        #expect(UploadSizeWords.progress(sent: Int(2.1 * Double(mb)), total: Int(8.4 * Double(mb))) == "2.1 of 8.4 MB")
        #expect(UploadSizeWords.progress(sent: 900 << 10, total: 8 * mb) == "0.9 of 8 MB")
        #expect(UploadSizeWords.progress(sent: 5, total: 3) == "3 of 3 bytes")
    }

    private func facts(_ phases: [(UploadFacts.Phase, Int, Int)]) -> [UploadFacts] {
        phases.map { UploadFacts(phase: $0.0, sent: $0.1, total: $0.2) }
    }

    /// The strip counts every upload of the prompt while one is under way,
    /// summing sent against total; ready ones count as sent.
    @Test func theStripWhileUploading() {
        let items = facts([(.uploading, 2, 8), (.ready, 8, 8), (.preparing, 0, 12)])
        #expect(UploadStrip(items) == .uploading(files: 3, sent: 10, total: 28))
        #expect(UploadGate(items) == .wait)
        let done = facts([(.ready, 8, 8), (.ready, 12, 12)])
        #expect(UploadStrip(done) == .none && UploadGate(done) == .clear)
        #expect(UploadStrip([]) == .none && UploadGate([]) == .clear)
    }

    /// A failed upload or a refused file blocks sending, whatever else runs.
    @Test func failedOrRefusedBlocks() {
        let items = facts([(.failed, 3, 8), (.refused, 0, 0), (.refused, 0, 0), (.uploading, 1, 5)])
        #expect(UploadStrip(items) == .blocked(failed: 1, refused: 2))
        #expect(UploadGate(items) == .blocked)
        #expect(UploadGate(facts([(.refused, 0, 0)])) == .blocked)
    }
}
