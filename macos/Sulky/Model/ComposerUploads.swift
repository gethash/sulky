import Foundation
import Observation
import OSLog
import SulkyKit

/// The files of one composer that go to the workspace before the prompt
/// does, for a daemon on another machine (board 404): each chip uploads
/// while you type, shows its progress, can be cancelled with × and retried
/// after a failure (continuing where the daemon holds it). What the prompt
/// then needs – the uploaded paths as attachments, a note for each folder –
/// comes from here; the composer decides when ↩ sends (`UploadGate`).
@Observable final class ComposerUploads {
    /// One chip.
    struct Item: Identifiable, Equatable {
        enum Kind: Equatable { case file, folder, paste }

        let id: UUID
        /// As the chip says it: `invoice.pdf`, `assets/`.
        var name: String
        var kind: Kind
        var phase: UploadFacts.Phase
        /// Bytes the daemon holds, of what goes in all (a folder's tar once packed).
        var sent = 0
        var total = 0
        /// A folder's regular files, once counted.
        var files = 0
        var failure: UploadFailure?
        var refusal: RemoteRefusal?
        var result: UploadCommitResult?

        var facts: UploadFacts { UploadFacts(phase: phase, sent: sent, total: total) }
    }

    nonisolated private static let log = Logger(subsystem: "io.sulky", category: "uploads")

    private(set) var items: [Item] = []

    /// The workspace's ref, and the calls to reach its daemon with (nil
    /// while there is none); the composer sets both.
    @ObservationIgnored var workspace: () -> String = { "" }
    @ObservationIgnored var transport: () -> UploadTransport? = { nil }
    /// What the daemon takes (`system.check`); a file or folder over it is
    /// refused at the drop, before it is hashed or packed.
    @ObservationIgnored var limits: () -> UploadLimits = { UploadLimits() }
    /// True in a new workspace's composer: there is no folder to upload to
    /// yet, so a chip keeps its source (`.pending`) until `startPending`.
    @ObservationIgnored var defers: () -> Bool = { false }
    /// After any chip changed phase: the composer sends a queued message
    /// when the last upload commits.
    @ObservationIgnored var changed: (() -> Void)?

    /// What each chip needs to run or retry: not shown, so not observed.
    private struct Work {
        var source: UploadSource
        var uploadName: String
        var checkpoint = UploadRunner.Checkpoint()
        /// A folder's tar in the temporary folder, removed when it is no longer needed.
        var tar: URL?
        var task: Task<Void, Never>?
    }

    @ObservationIgnored private var work: [UUID: Work] = [:]

    var facts: [UploadFacts] { items.map(\.facts) }
    var gate: UploadGate { UploadGate(facts) }
    var strip: UploadStrip { UploadStrip(facts) }
    var isEmpty: Bool { items.isEmpty }

    /// How much of what uploads is on the daemon's machine, 0 to 1.
    var fraction: Double {
        if case .uploading(_, let sent, let total) = strip, total > 0 { return Double(sent) / Double(total) }
        return 1
    }

    // MARK: What the prompt takes

    /// The uploaded files, in the chips' order, as the paths on the daemon's machine.
    var attachments: [Attachment] {
        items.compactMap { $0.phase == .ready ? $0.result.map { Attachment(path: $0.path) } : nil }
    }

    /// The agent's note for each uploaded folder: it came as a tar to unpack.
    var notes: [String] {
        items.compactMap { item in
            guard item.kind == .folder, item.phase == .ready, let r = item.result else { return nil }
            return UploadPlan.folderNote(name: item.name.hasSuffix("/") ? String(item.name.dropLast()) + ".tar" : item.name, relative: r.relative)
        }
    }

    // MARK: Adding

    /// A file on this Mac to upload as it is.
    func addFile(_ url: URL, size: Int) {
        let name = url.lastPathComponent
        if let reason = limits().refusal(file: size) { return addRefused(name: name, reason) }
        let id = append(Item(id: UUID(), name: name, kind: .file, phase: .preparing, total: size), Work(source: .file(url), uploadName: name))
        run(id)
    }

    /// Bytes from a paste.
    func addPaste(_ data: Data, name: String) {
        if let reason = limits().refusal(file: data.count) { return addRefused(name: name, reason) }
        let id = append(Item(id: UUID(), name: name, kind: .paste, phase: .preparing, total: data.count), Work(source: .data(data), uploadName: name))
        run(id)
    }

    /// A folder: packed into one tar first (regular files and folders
    /// only), then uploaded like a file.
    func addFolder(_ url: URL) {
        let name = url.lastPathComponent + "/"
        let id = UUID()
        items.append(Item(id: id, name: name, kind: .folder, phase: .preparing))
        var w = Work(source: .data(Data()), uploadName: url.lastPathComponent + ".tar")
        let limits = limits()
        w.task = Task { [weak self] in
            let packed = await Self.pack(url, limit: limits.folderLimit)
            guard let self, !Task.isCancelled, self.work[id] != nil else {
                if case .success(let (tar, _)) = packed { try? FileManager.default.removeItem(at: tar) }
                return
            }
            switch packed {
            case .success(let (tar, summary)):
                self.work[id]?.source = .file(tar)
                self.work[id]?.tar = tar
                self.work[id]?.uploadName = summary.name
                self.work[id]?.checkpoint.sha256 = summary.sha256
                self.update(id) { $0.files = summary.files; $0.total = summary.size }
                self.work[id]?.task = nil
                self.run(id)
            case .failure(let error):
                self.refuse(id, error, limits)
            }
        }
        work[id] = w
    }

    /// A chip for a file that stays here, with its reason.
    func addRefused(name: String, kind: Item.Kind = .file, _ reason: RemoteRefusal) {
        items.append(Item(id: UUID(), name: name, kind: kind, phase: .refused, refusal: reason))
        changed?()
    }

    @concurrent private static func pack(_ url: URL, limit: Int) async -> Result<(URL, TarSummary), TarPackError> {
        do {
            return .success(try TarPacker.pack(folder: url, into: FileManager.default.temporaryDirectory, limit: limit, isCancelled: { Task.isCancelled }))
        } catch let e as TarPackError {
            return .failure(e)
        } catch {
            return .failure(.unreadable(error.localizedDescription))
        }
    }

    private func refuse(_ id: UUID, _ error: TarPackError, _ limits: UploadLimits) {
        let reason: RemoteRefusal
        switch error {
        case .tooBig(let bytes): reason = limits.refusal(folder: bytes) ?? .overQuota(bytes: bytes, limit: limits.quota, used: nil)
        case .unreadable: reason = .unreadable
        case .cancelled: return
        }
        update(id) { $0.phase = .refused; $0.refusal = reason }
        work[id]?.task = nil
        changed?()
    }

    private func append(_ item: Item, _ w: Work) -> UUID {
        items.append(item)
        work[item.id] = w
        return item.id
    }

    // MARK: Running

    /// Starts or continues an item's upload; in a new workspace's composer
    /// it waits (`force` is `startPending`'s).
    private func run(_ id: UUID, force: Bool = false) {
        guard let w = work[id], let item = items.first(where: { $0.id == id }) else { return }
        if !force, defers() {
            update(id) { $0.phase = .pending }
            changed?()
            return
        }
        guard let transport = transport() else {
            update(id) { $0.phase = .failed; $0.failure = .lost }
            changed?()
            return
        }
        let ws = workspace()
        update(id) { $0.phase = $0.sent > 0 ? .uploading : .preparing; $0.failure = nil }
        let size = item.total
        let cp = w.checkpoint
        work[id]?.task = Task { [weak self] in
            let (outcome, checkpoint) = await UploadRunner.run(workspace: ws, name: w.uploadName, source: w.source, size: size, from: cp, transport: transport) { sent in
                Task { @MainActor in self?.progressed(id, sent) }
            }
            self?.finished(id, outcome, checkpoint)
        }
    }

    private func progressed(_ id: UUID, _ sent: Int) {
        guard work[id] != nil else { return }
        update(id) {
            guard $0.phase == .preparing || $0.phase == .uploading else { return }
            $0.phase = .uploading
            $0.sent = max($0.sent, sent)
        }
    }

    private func finished(_ id: UUID, _ outcome: UploadRunner.Outcome, _ checkpoint: UploadRunner.Checkpoint) {
        guard work[id] != nil else { return }
        work[id]?.checkpoint = checkpoint
        work[id]?.task = nil
        switch outcome {
        case .done(let result):
            update(id) { $0.phase = .ready; $0.sent = $0.total; $0.result = result }
            discardTar(id)
        case .refused(let reason):
            update(id) { $0.phase = .refused; $0.refusal = reason }
            discardTar(id)
        case .failed(let failure):
            update(id) { $0.phase = .failed; $0.failure = failure; $0.sent = checkpoint.sent }
        case .cancelled:
            return
        }
        changed?()
    }

    private func update(_ id: UUID, _ change: (inout Item) -> Void) {
        guard let i = items.firstIndex(where: { $0.id == id }) else { return }
        var item = items[i]
        change(&item)
        if item != items[i] { items[i] = item }
    }

    // MARK: A new workspace

    /// How many chips wait for the workspace to exist.
    var pendingCount: Int { items.filter { $0.phase == .pending }.count }

    /// The workspace exists (`workspace()` names it now): the waiting chips
    /// upload, all at once; returns when each has ended, ready, failed or
    /// refused.
    func startPending() async {
        let ids = items.filter { $0.phase == .pending }.map(\.id)
        var tasks: [Task<Void, Never>] = []
        for id in ids {
            run(id, force: true)
            if let t = work[id]?.task { tasks.append(t) }
        }
        for t in tasks { await t.value }
    }

    /// The chips of `other` move here with what they need to run or retry:
    /// a new workspace's composer hands them to the workspace it made.
    func take(_ other: ComposerUploads) {
        guard other !== self, !other.items.isEmpty else { return }
        items += other.items
        for (id, w) in other.work { work[id] = w }
        other.items = []
        other.work = [:]
        changed?()
    }

    // MARK: The person's choices

    /// Retry on a failed chip: continues where the daemon holds the file.
    func retry(_ id: UUID) {
        guard items.first(where: { $0.id == id })?.phase == .failed else { return }
        run(id)
        changed?()
    }

    /// × on a chip: an upload under way is cancelled and the daemon told; a
    /// file the daemon already holds is deleted there (`deleting`: false
    /// once the message that carries it was sent, when the agent has it).
    func remove(_ id: UUID, deleting: Bool = true) {
        let was = items.first { $0.id == id }
        let w = work.removeValue(forKey: id)
        w?.task?.cancel()
        if let w, let upload = w.checkpoint.id, was?.phase != .ready, let t = transport() {
            // A failed upload keeps its partial file on the daemon until told.
            Task.detached { await t.abort(id: upload) }
        }
        if deleting, was?.phase == .ready, let relative = was?.result?.relative, let t = transport() {
            // The UI never waits on the daemon: a file that stays is swept with its workspace.
            let ws = workspace()
            let name = UploadPlan.storedName(relative: relative)
            Task.detached {
                do { try await t.delete(workspace: ws, name: name) } catch {
                    Self.log.error("upload.delete \(name, privacy: .public) in \(ws, privacy: .public): \(String(describing: error), privacy: .public)")
                }
            }
        }
        if let tar = w?.tar { try? FileManager.default.removeItem(at: tar) }
        items.removeAll { $0.id == id }
        changed?()
    }

    /// Everything goes. `deleting` is true where the draft is dropped (the
    /// files on the daemon's machine go with it) and false after the message
    /// was sent (the agent has them now).
    func removeAll(deleting: Bool) {
        for id in items.map(\.id) { remove(id, deleting: deleting) }
    }

    private func discardTar(_ id: UUID) {
        if let tar = work[id]?.tar { try? FileManager.default.removeItem(at: tar) }
        work[id]?.tar = nil
    }
}
