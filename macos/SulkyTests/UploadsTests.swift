import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Files from this Mac uploaded for a daemon on another machine (board 404),
/// against a stand-in for the daemon's four calls: what goes as content
/// and what uploads, the chips' phases, Retry where the daemon holds the
/// file, what a refusal looks like, and ↩ while uploads run. The rules are
/// in SulkyCoreTests (RemoteAttachTests, UploadPlanTests, TarArchiveTests).
@MainActor
struct UploadsTests {
    private static let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01])

    /// The composer holds its model weakly: the tests keep it here.
    private let app: AppModel

    init() {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.machineId) = ("devbox.lan", "0123456789abcdef0123456789abcdef")
        app = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", system: devbox)
        app.settings.useExternalDaemon = true
    }

    private func composer(_ fake: FakeUploadDaemon) -> ComposerModel {
        let c = ComposerModel(ref: "shop/checkout-v2", app: app)
        c.uploads.transport = { fake }
        return c
    }

    private func scratch() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: "uploads-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    /// A file just over what a picture may be: it uploads without being read as content.
    private func big(_ dir: URL, _ name: String = "build.log", bytes: Int = 6 << 20) throws -> URL {
        let url = dir.appending(path: name)
        try Data(repeating: 0x61, count: bytes).write(to: url)
        return url
    }

    private func allReady(_ c: ComposerModel) -> Bool {
        !c.uploads.isEmpty && c.uploads.items.allSatisfy { $0.phase == .ready }
    }

    /// Pictures and text go as content, as before; a PDF, a log over 1 MB
    /// and a folder upload while you type, and what the prompt then holds
    /// is their paths on the daemon's machine and a note for the folder.
    @Test func contentGoesAlongAndTheRestUploads() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let named: [(String, Data)] = [
            ("rounding.txt", Data("19.99 + 3.80 = 23.79\n".utf8)),
            ("checkout-mobile.png", Self.png),
            ("invoice.pdf", Data("%PDF-1.7\n\u{0}\u{1}".utf8)),
            ("build.log", Data(repeating: 0x61, count: AttachmentRule.maxText + 1)),
        ]
        for (name, data) in named { try data.write(to: dir.appending(path: name)) }
        try FileManager.default.createDirectory(at: dir.appending(path: "assets"), withIntermediateDirectories: true)
        try Data("x".utf8).write(to: dir.appending(path: "assets/a.txt"))

        let fake = FakeUploadDaemon()
        let c = composer(fake)
        await c.attachFiles(named.map { dir.appending(path: $0.0) } + [dir.appending(path: "assets")])

        #expect(c.attachments.map(\.name) == ["rounding.txt", "checkout-mobile.png"])
        #expect(c.uploads.items.map(\.name) == ["invoice.pdf", "build.log", "assets/"])
        #expect(c.uploads.items.map(\.kind) == [.file, .file, .folder])
        try await waitUntil("all uploads ready") { allReady(c) }

        let held = await fake.committed.values.map(\.name).sorted()
        #expect(held == ["assets.tar", "build.log", "invoice.pdf"])
        #expect(await fake.openCount() == 0)
        let paths = c.promptAttachments.map(\.path)
        #expect(paths.count == 5 && paths.filter { $0.isEmpty }.count == 2)
        #expect(paths.contains { $0.hasSuffix("-invoice.pdf") } && paths.contains { $0.hasSuffix("-assets.tar") })
        #expect(c.uploads.gate == .clear && c.uploads.strip == .none)

        c.setDraft("Compare the invoice")
        #expect(c.canSend)
        #expect(c.sentText.hasPrefix("Compare the invoice\n\nThe folder assets is attached as the tar archive .sulky/uploads/"))
        #expect(c.sentText.contains("tar -xf .sulky/uploads/") && c.sentText.hasSuffix("-C .sulky/uploads`; the files are then in .sulky/uploads/assets/."))
    }

    /// A lost connection leaves a failed chip that blocks sending; Retry
    /// continues where the daemon holds the file instead of beginning again.
    @Test func retryContinuesWhereTheDaemonHoldsTheFile() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = try big(dir)
        let fake = FakeUploadDaemon()
        await fake.configure(failPutAt: 1)
        let c = composer(fake)
        c.setDraft("Run the log through it")
        await c.attachFiles([file])

        try await waitUntil("the upload failed") { c.uploads.items.first?.phase == .failed }
        let item = try #require(c.uploads.items.first)
        #expect(item.failure == .lost && item.sent == 2 << 20 && item.total == 6 << 20)
        #expect(c.uploads.gate == .blocked && !c.canSend)
        #expect(c.uploads.strip == .blocked(failed: 1, refused: 0))
        #expect(UploadWords.how(item) == "upload failed · connection lost")

        c.uploads.retry(item.id)
        try await waitUntil("the upload is ready") { allReady(c) }
        #expect(await fake.beginCount() == 1)
        #expect(await fake.putOffsets == [0, 2 << 20, 2 << 20, 4 << 20])
        #expect(c.canSend && c.promptAttachments.count == 1)
    }

    /// When the daemon dropped the upload meanwhile, Retry begins it again.
    @Test func retryBeginsAgainWhenTheDaemonForgot() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        await fake.configure(failPutAt: 1, forgetOnFail: true)
        let c = composer(fake)
        await c.attachFiles([try big(dir)])
        try await waitUntil("the upload failed") { c.uploads.items.first?.phase == .failed }
        c.uploads.retry(c.uploads.items[0].id)
        try await waitUntil("the upload is ready") { allReady(c) }
        #expect(await fake.beginCount() == 2)
        #expect(await fake.committed.values.first?.data.count == 6 << 20)
    }

    /// A file over the daemon's limit, or over what the workspace's quota
    /// holds, stays as a refused chip with its reason; it blocks sending
    /// until × removes it.
    @Test func theDaemonRefusesWhatIsTooLarge() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        await fake.configure(max: 5 << 20)
        let c = composer(fake)
        c.setDraft("Run the migration")
        await c.attachFiles([try big(dir, "dump.sql", bytes: 6 << 20)])
        try await waitUntil("refused") { c.uploads.items.first?.phase == .refused }
        let limit = try #require(c.uploads.items.first)
        #expect(limit.refusal == .overLimit(bytes: 6 << 20, limit: 5 << 20))
        #expect(UploadWords.how(limit, host: "devbox") == "over devbox’s 5 MB limit · 6 MB")

        await fake.configure(max: 200 << 20, quota: 1 << 30, used: (1 << 30) - (4 << 20))
        await c.attachFiles([try big(dir, "export.zip", bytes: 6 << 20)])
        try await waitUntil("refused by quota") { c.uploads.items.count == 2 && c.uploads.items[1].phase == .refused }
        let quota = c.uploads.items[1]
        #expect(quota.refusal == .overQuota(bytes: 6 << 20, limit: 1 << 30, used: (1 << 30) - (4 << 20)))
        #expect(UploadWords.how(quota, host: "devbox") == "over this workspace’s 1 GB · 1020 MB used, 6 MB more")

        #expect(c.uploads.strip == .blocked(failed: 0, refused: 2) && !c.canSend)
        #expect(UploadWords.blocked(failed: 1, refused: 2, host: "devbox") == "1 upload failed and 2 files are too large for devbox – Retry, or remove them to send")
        c.uploads.remove(limit.id)
        c.uploads.remove(quota.id)
        #expect(c.uploads.isEmpty && c.canSend)
    }

    /// × on a running upload cancels it and tells the daemon.
    @Test func removingARunningUploadAbortsIt() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        await fake.pause()
        let c = composer(fake)
        await c.attachFiles([try big(dir)])
        try await waitUntil("begun") { await fake.beginCount() == 1 }
        c.uploads.remove(c.uploads.items[0].id)
        #expect(c.uploads.isEmpty)
        await fake.resume()
        try await waitUntil("aborted") { await fake.aborted == ["up1"] }
        let open = await fake.openCount()
        let committed = await fake.committed
        #expect(open == 0 && committed.isEmpty)
    }

    /// × on a chip the daemon holds deletes it there, by the stored name (the
    /// commit's last path element, the short id included); a chip that is
    /// cleared after the message went keeps its file, the agent has it.
    @Test func aRemovedReadyChipIsDeletedOnTheHost() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        let c = composer(fake)
        await c.attachFiles([try big(dir, "sent.log"), try big(dir, "dropped.log")])
        try await waitUntil("ready") { c.uploads.items.count == 2 && allReady(c) }
        let relative = try #require(c.uploads.items[1].result?.relative)
        #expect(relative.hasSuffix("-dropped.log") && c.uploads.items[1].result?.name == "dropped.log")

        c.uploads.remove(c.uploads.items[0].id, deleting: false)
        c.uploads.remove(c.uploads.items[0].id)
        try await waitUntil("deleted") { await fake.deleted.count == 1 }
        #expect(await fake.deleted == [["shop/checkout-v2", (relative as NSString).lastPathComponent]])
        #expect(c.uploads.isEmpty)
    }

    /// What ↩ sent is not deleted: clear() runs after a send.
    @Test func aSentMessageKeepsItsUploads() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        let c = composer(fake)
        await c.attachFiles([try big(dir, "sent.log")])
        try await waitUntil("ready") { allReady(c) }
        c.clear()
        #expect(c.uploads.isEmpty)
        // A later removal is the marker: by then a delete for the first would have landed.
        await c.attachFiles([try big(dir, "later.log")])
        try await waitUntil("ready again") { allReady(c) }
        c.uploads.remove(c.uploads.items[0].id)
        try await waitUntil("deleted") { await fake.deleted.count == 1 }
        #expect(await fake.deleted.map { $0[1] }.allSatisfy { $0.hasSuffix("-later.log") })
    }

    /// A chip still uploading is aborted, not deleted; a dropped draft
    /// deletes what it holds on the host, a parked one keeps it.
    @Test func aDroppedDraftDeletesItsUploads() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        let dropped = NewWorkspaceDraft(project: "shop", fixed: false, app: app)
        dropped.composer.uploads.transport = { fake }
        // A draft's chips wait for the workspace; this one is made to upload, to see a drop delete it.
        dropped.composer.uploads.defers = { false }
        dropped.composer.uploads.addFile(try big(dir, "a.log"), size: 6 << 20)
        try await waitUntil("ready") { allReady(dropped.composer) }
        app.creating = dropped
        app.endCreating()
        #expect(app.creating == nil && app.parkedDraft == nil)
        try await waitUntil("deleted") { await fake.deleted.count == 1 }

        let parked = NewWorkspaceDraft(project: "shop", fixed: false, app: app)
        parked.composer.uploads.transport = { fake }
        parked.composer.uploads.defers = { false }
        parked.composer.uploads.addFile(try big(dir, "b.log"), size: 6 << 20)
        try await waitUntil("ready") { allReady(parked.composer) }
        parked.composer.setDraft("words keep the draft")
        app.creating = parked
        app.endCreating()
        #expect(app.parkedDraft === parked && !parked.composer.uploads.isEmpty)
        #expect(await fake.deleted.count == 1)
    }

    /// ↩ while an upload runs: the message waits, Esc takes it back, and
    /// what waits goes out by itself with the last commit.
    @Test func returnWaitsForTheLastUpload() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        await fake.pause()
        let c = composer(fake)
        c.setDraft("Run the log through it")
        await c.attachFiles([try big(dir)])
        try await waitUntil("begun") { await fake.beginCount() == 1 }
        #expect(c.uploads.gate == .wait && c.canSend)

        #expect(await c.send() == false)
        #expect(c.sendsWhenUploadsFinish)
        #expect(c.escape() && !c.sendsWhenUploadsFinish)

        _ = await c.send()
        var sent = false
        c.queuedSend = { sent = true }
        await fake.resume()
        try await waitUntil("the queued message goes out") { sent }
        #expect(!c.sendsWhenUploadsFinish && allReady(c))
    }

    /// A paste over the image limit uploads for a daemon elsewhere; for one
    /// here it stays a refused chip, as before.
    @Test func aLargePasteUploads() async throws {
        let fake = FakeUploadDaemon()
        let c = composer(fake)
        let paste = Self.png + Data(repeating: 0, count: AttachmentRule.maxImage)
        c.attachPasted(paste, name: "pasted-image.png")
        #expect(c.uploads.items.first?.kind == .paste)
        try await waitUntil("ready") { allReady(c) }
        #expect(await fake.committed.values.first?.data == paste)

        let local = AppModel.staged(status: Fixtures.status, inbox: [])
        let here = ComposerModel(ref: "shop/checkout-v2", app: local)
        here.attachPasted(paste, name: "pasted-image.png")
        #expect(here.uploads.items.first?.refusal == .overLimit(bytes: paste.count, limit: 0))
        #expect(here.uploads.items.first.map { UploadWords.how($0) } == "too large to send · 5 MB")
    }

    /// A new workspace has no folder to upload to yet: a file, a paste and a
    /// folder keep their source in a pending chip that says so, and nothing
    /// is begun; content that fits still goes within the prompt.
    @Test func aNewWorkspaceKeepsItsFilesPending() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let assets = dir.appending(path: "assets")
        try FileManager.default.createDirectory(at: assets, withIntermediateDirectories: true)
        try Data("x".utf8).write(to: assets.appending(path: "a.txt"))
        try Data("19.99".utf8).write(to: dir.appending(path: "rounding.txt"))
        let fake = FakeUploadDaemon()
        let c = composer(fake)
        c.create = { _, _ in true }
        await c.attachFiles([try big(dir), dir.appending(path: "rounding.txt"), assets])
        c.attachPasted(Self.png + Data(repeating: 0, count: AttachmentRule.maxImage), name: "pasted-image.png")
        try await waitUntil("pending") { c.uploads.items.count == 3 && c.uploads.items.allSatisfy { $0.phase == .pending } }
        #expect(c.attachments.map(\.name) == ["rounding.txt"])
        #expect(c.uploads.pendingCount == 3 && c.uploads.gate == .clear && c.uploads.strip == .none)
        #expect(UploadWords.how(c.uploads.items[0]) == "6 MB · uploads when the workspace is created")
        #expect(c.uploads.items.map(\.kind) == [.file, .folder, .paste])
        #expect(c.uploads.items[1].files == 1)
        // A chip in waiting needs words: the empty ↩ would lose it.
        c.attachments = []
        c.createsEmpty = { true }
        #expect(!c.canSend)
        c.setDraft("Compare")
        #expect(c.canSend)
        #expect(await fake.beginCount() == 0)
    }

    /// ↩ in a new workspace with files for a daemon elsewhere: the
    /// workspace is created without the prompt, named as the dry run named
    /// it, the chips upload into it, and only then the session starts with
    /// the prompt, the uploaded paths and the folder's note.
    @Test func aNewWorkspaceUploadsAfterCreateThenStarts() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let assets = dir.appending(path: "assets")
        try FileManager.default.createDirectory(at: assets, withIntermediateDirectories: true)
        try Data("x".utf8).write(to: assets.appending(path: "a.txt"))
        let fake = FakeUploadDaemon()
        let draft = NewWorkspaceDraft(project: "shop", fixed: false, app: app)
        draft.composer.uploads.transport = { fake }
        var events: [String] = []
        var created: [WorkspaceCreateParams] = []
        var started: [SessionStartParams] = []
        draft.calls = .init(
            create: { p in
                if p.dryRun {
                    events.append("dry run")
                    return Workspace(name: "round-shipping")
                }
                events.append("create")
                created.append(p)
                #expect(await fake.beginCount() == 0, "the workspace exists before anything uploads")
                return Workspace(projectId: "shop", name: "round-shipping", state: WorkspaceState.settingUp, startPending: true)
            },
            start: { p in
                events.append("start")
                started.append(p)
                #expect(await fake.beginCount() == 2 && p.afterSetup)
                return Session()
            })
        draft.start = StartChoice(harness: "claude", model: "haiku", stop: "plan")
        draft.composer.setDraft("Compare the invoice")
        await draft.composer.attachFiles([try big(dir, "invoice.pdf"), assets])
        try await waitUntil("pending") { draft.composer.uploads.pendingCount == 2 }
        app.creating = draft

        #expect(await draft.composer.send())
        #expect(events == ["dry run", "create", "start"])
        let q = try #require(created.first)
        #expect(q.name == "round-shipping" && q.prompt.isEmpty && q.attachments.isEmpty && q.harness.isEmpty && q.stop.isEmpty)
        #expect(await fake.begins.map(\.workspace) == ["shop/round-shipping", "shop/round-shipping"])
        let s = try #require(started.first)
        #expect(s.workspace == "shop/round-shipping" && s.harness == "claude" && s.model == "haiku" && s.stop == "plan")
        #expect(s.attachments.count == 2 && s.attachments.allSatisfy { $0.path.contains("/.sulky/uploads/") })
        #expect(s.prompt.hasPrefix("Compare the invoice\n\nThe folder assets is attached as the tar archive .sulky/uploads/"))
        // Sent: the chips are gone without a delete, and the draft is done.
        #expect(draft.composer.uploads.isEmpty && app.creating == nil)
        #expect(app.selection == .entry("shop/round-shipping"))
        #expect(await fake.deleted.isEmpty)
    }

    /// An upload that fails after the workspace exists archives nothing: the
    /// workspace opens with the prompt and the chips in its composer, and
    /// Retry there lets ↩ start the agent.
    @Test func aFailedUploadLeavesThePromptInTheNewWorkspace() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let fake = FakeUploadDaemon()
        await fake.configure(failPutAt: 0)
        let draft = NewWorkspaceDraft(project: "shop", fixed: false, app: app)
        draft.composer.uploads.transport = { fake }
        var started = 0
        draft.calls = .init(
            create: { p in p.dryRun ? Workspace(name: "lost-words") : Workspace(projectId: "shop", name: "lost-words") },
            start: { _ in started += 1; return Session() })
        draft.composer.setDraft("Run the log through it")
        await draft.composer.attachFiles([try big(dir)])
        try await waitUntil("pending") { draft.composer.uploads.pendingCount == 1 }
        app.creating = draft

        #expect(await draft.composer.send())
        #expect(started == 0)
        let target = app.composer(for: "shop/lost-words")
        target.uploads.transport = { fake }
        #expect(target.plainText == "Run the log through it")
        #expect(target.uploads.items.map(\.phase) == [.failed] && !target.canSend)
        #expect(draft.composer.uploads.isEmpty && app.creating == nil && app.selection == .entry("shop/lost-words"))

        target.uploads.retry(target.uploads.items[0].id)
        try await waitUntil("ready") { target.uploads.items.first?.phase == .ready }
        #expect(target.canSend && target.promptAttachments.count == 1)
        // Retry continues the upload the daemon holds: one begin in all.
        #expect(await fake.begins.map(\.workspace) == ["shop/lost-words"])
    }

    /// Several projects take no attachments, as before: a waiting chip is one.
    @Test func severalProjectsRefuseWaitingFiles() async throws {
        let draft = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: nil, branches: [], app: app, also: ["blog"])
        draft.composer.uploads.addPaste(Data(repeating: 1, count: 6 << 20), name: "pasted-image.png")
        #expect(draft.composer.uploads.pendingCount == 1)
        #expect(await draft.create(prompt: "one prompt", attachments: []) == false)
        #expect(draft.confirming == nil)
    }

    /// A folder over the quota is refused before it is packed.
    @Test func aFolderOverTheQuotaIsRefusedBeforePacking() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let folder = dir.appending(path: "node_modules")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        // Sparse: no space is used, the size is.
        let handle = try { () -> FileHandle in
            FileManager.default.createFile(atPath: folder.appending(path: "big.bin").path, contents: nil)
            return try FileHandle(forWritingTo: folder.appending(path: "big.bin"))
        }()
        try handle.truncate(atOffset: UInt64(UploadLimits.defaultQuota) + 1)
        try handle.close()

        let c = composer(FakeUploadDaemon())
        await c.attachFiles([folder])
        try await waitUntil("refused") { c.uploads.items.first?.phase == .refused }
        let item = try #require(c.uploads.items.first)
        #expect(item.kind == .folder && item.refusal == .overQuota(bytes: UploadLimits.defaultQuota + 1, limit: UploadLimits.defaultQuota, used: nil))
        #expect(UploadWords.how(item, host: "devbox") == "folder · over this workspace’s 1 GB · 1 GB")
    }

    /// The daemon's own limits (`system.check`) decide at the drop: a file
    /// over `upload_max` and a folder over what fits are refused before
    /// anything is hashed, packed or begun; what fits still uploads.
    @Test func theDaemonsLimitsRefuseAtTheDrop() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        var small = Fixtures.doctor
        (small.host, small.machineId, small.uploadMax, small.uploadQuota) = ("devbox.lan", "0123456789abcdef0123456789abcdef", 5 << 20, 8 << 20)
        let limited = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", system: small)
        limited.settings.useExternalDaemon = true
        #expect(limited.uploadLimits == UploadLimits(max: 5 << 20, quota: 8 << 20))

        let fake = FakeUploadDaemon()
        let c = ComposerModel(ref: "shop/checkout-v2", app: limited)
        c.uploads.transport = { fake }
        await c.attachFiles([try big(dir, "dump.sql", bytes: 6 << 20)])
        let folder = dir.appending(path: "assets")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        _ = try big(folder, "a.bin", bytes: 6 << 20)
        _ = try big(folder, "b.bin", bytes: 6 << 20)
        await c.attachFiles([folder])
        try await waitUntil("folder refused") { c.uploads.items.count == 2 && c.uploads.items[1].phase == .refused }
        #expect(c.uploads.items[0].refusal == .overLimit(bytes: 6 << 20, limit: 5 << 20))
        #expect(c.uploads.items[1].refusal == .overQuota(bytes: 12 << 20, limit: 8 << 20, used: nil))
        c.attachPasted(Self.png + Data(repeating: 0, count: 6 << 20), name: "pasted-image.png")
        #expect(c.uploads.items[2].refusal == .overLimit(bytes: Self.png.count + (6 << 20), limit: 5 << 20))
        #expect(await fake.beginCount() == 0)

        // What fits goes.
        await c.attachFiles([try big(dir, "fits.log", bytes: 5 << 20)])
        try await waitUntil("ready") { c.uploads.items.last?.phase == .ready }
        #expect(await fake.beginCount() == 1)
    }

    /// The words of board 404's strip.
    @Test func theStripSaysWhatRuns() {
        let mb = 1 << 20
        let strip = UploadStrip.uploading(files: 3, sent: Int(12.8 * Double(mb)), total: Int(27.6 * Double(mb)))
        #expect(UploadWords.strip(strip, host: "devbox") == "Uploading 3 files to devbox · 12.8 of 27.6 MB")
        #expect(UploadWords.strip(.uploading(files: 1, sent: 0, total: mb), host: "devbox") == "Uploading 1 file to devbox · 0 of 1 MB")
        #expect(UploadWords.strip(.none, host: "devbox") == nil)
        #expect(UploadWords.blocked(failed: 2, refused: 0, host: "devbox") == "2 uploads failed – Retry, or remove them to send")
        #expect(UploadWords.blocked(failed: 0, refused: 1, host: nil) == "1 file is too large for the daemon – remove them to send")
    }

    /// A local daemon behaves as before: files go as paths and nothing uploads.
    @Test func aLocalDaemonUploadsNothing() async throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let local = AppModel.staged(status: Fixtures.status, inbox: [])
        let c = ComposerModel(ref: "shop/checkout-v2", app: local)
        let file = try big(dir)
        await c.attachFiles([file])
        #expect(c.attachments.map(\.path) == [file.path] && c.uploads.isEmpty)
    }
}
