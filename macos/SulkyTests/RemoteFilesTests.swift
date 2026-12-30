import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The model's one switch for a daemon on another machine
/// (`AppModel.filesAreLocal`, the pure rule: SulkyCoreTests' RemoteRule
/// and DaemonFiles): what follows from it for the editor, paths and the
/// transcript.
@MainActor
struct RemoteFilesTests {
    @Test func theBundledDaemonsFilesAreThisMacs() {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        #expect(m.filesAreLocal && m.remoteHost == nil && !m.editorRemote)
        #expect(m.remoteHome == nil)
        #expect(m.daemonFiles(ref: "shop/checkout-v2") == DaemonFiles())
    }

    /// An external daemon that names neither its machine nor its host is
    /// elsewhere, without an “on <host>” label.
    @Test func anUnknownExternalDaemonCountsAsElsewhere() {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        m.settings.useExternalDaemon = true
        #expect(!m.filesAreLocal && m.remoteHost == nil && m.editorRemote)
        #expect(m.remoteHome == "")
        #expect(m.daemonFiles(ref: nil) == DaemonFiles(local: false))
    }

    /// devbox's machine id is not this Mac's: its host labels the title,
    /// its home reads `~`, the workspace's repos open in the file tab.
    @Test func aDaemonOnDevbox() throws {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.machineId, devbox.home) = ("devbox.lan", "0123456789abcdef0123456789abcdef", "/home/berk")
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: devbox)
        m.settings.useExternalDaemon = true
        #expect(!m.filesAreLocal && m.remoteHost == "devbox" && m.editorRemote)
        #expect(m.pathDisplay(root: "").short("/home/berk/notes.md") == "~/notes.md")
        let row = try #require(m.row(for: "shop/checkout-v2"))
        let files = m.daemonFiles(ref: row.ref)
        #expect(files.host == "devbox" && files.roots == row.workspace.repos.map(\.path) && !files.roots.isEmpty)
    }

    /// A daemon that reports this Mac's machine id is local, external or not.
    @Test func thisMacsMachineIDIsLocal() throws {
        let here = try #require(LocalMachine.id)
        var same = Fixtures.doctor
        (same.host, same.machineId) = ("devbox", here)
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: same)
        m.settings.useExternalDaemon = true
        #expect(m.filesAreLocal && m.remoteHost == nil && m.remoteHome == nil)
    }

    // MARK: Attachments from this Mac (board 404; the rule: RemoteAttachTests)

    private static let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01])

    private func devbox() -> AppModel {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.machineId) = ("devbox.lan", "0123456789abcdef0123456789abcdef")
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: devbox)
        m.settings.useExternalDaemon = true
        return m
    }

    /// A folder of the files board 404 shows, removed afterwards.
    private func files() throws -> (dir: URL, urls: [URL]) {
        let dir = FileManager.default.temporaryDirectory.appending(path: "remote-attach-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let named: [(String, Data)] = [
            ("rounding.txt", Data("19.99 + 3.80 = 23.79\n".utf8)),
            ("checkout-mobile.png", Self.png),
            ("invoice.pdf", Data("%PDF-1.7\n\u{0}\u{1}".utf8)),
            ("build.log", Data(repeating: 0x61, count: AttachmentRule.maxText + 1)),
        ]
        for (name, data) in named { try data.write(to: dir.appending(path: name)) }
        try FileManager.default.createDirectory(at: dir.appending(path: "assets"), withIntermediateDirectories: true)
        return (dir, named.map { dir.appending(path: $0.0) } + [dir.appending(path: "assets")])
    }

    /// With the daemon on devbox, files from this Mac go as content with
    /// their type, never as a path; a PDF, a large log and a folder stay as
    /// refused chips that sending leaves out, and the line under the
    /// transcript names devbox until the last of them is removed.
    @Test func filesFromThisMacGoAsContentToADaemonElsewhere() async throws {
        let m = devbox()
        let (dir, urls) = try files()
        defer { try? FileManager.default.removeItem(at: dir) }
        let c = ComposerModel(ref: "shop/checkout-v2", app: m)
        await c.attachFiles(urls)

        #expect(c.attachments == [
            SulkyKit.Attachment(data: Data("19.99 + 3.80 = 23.79\n".utf8), mimeType: "text/plain", name: "rounding.txt"),
            SulkyKit.Attachment(data: Self.png, mimeType: "image/png", name: "checkout-mobile.png"),
        ])
        #expect(c.refused.map(\.name) == ["invoice.pdf", "build.log", "assets"])
        #expect(c.refused.map(\.reason) == [.notPictureOrText, .tooLarge(bytes: AttachmentRule.maxText + 1), .folder])
        #expect(c.promptAttachments.count == 2 && c.promptAttachments.allSatisfy { $0.path.isEmpty })
        #expect(AttachmentChip.reason(.tooLarge(bytes: 7_200_000), host: m.remoteHost).hasPrefix("too large for devbox · 7"))

        let line = try #require(m.result?.text)
        #expect(line.hasPrefix("3 files stay here") && line.contains("devbox"))
        c.removeRefused([c.refused[0].id])
        #expect(m.result?.text == line)
        c.removeRefused(c.refused.map(\.id))
        #expect(m.result == nil)
    }

    /// With the daemon's files here, the same files go as paths.
    @Test func filesStayPathsForTheDaemonHere() async throws {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        let (dir, urls) = try files()
        defer { try? FileManager.default.removeItem(at: dir) }
        let c = ComposerModel(ref: "shop/checkout-v2", app: m)
        await c.attachFiles(urls)
        #expect(c.attachments.map(\.path) == urls.map(\.path) && c.refused.isEmpty)
    }

    /// A pasted image goes as PNG data either way; one over the image
    /// limit stays as a refused chip.
    @Test func aPasteOverTheImageLimitIsRefusedOnItsChip() {
        let c = ComposerModel(ref: "shop/checkout-v2", app: devbox())
        c.attachPasted(Self.png, name: "pasted-image.png")
        c.attachPasted(Self.png + Data(repeating: 0, count: AttachmentRule.maxImage), name: "pasted-image.png")
        #expect(c.attachments == [SulkyKit.Attachment(data: Self.png, mimeType: "image/png", name: "pasted-image.png")])
        #expect(c.refused.map(\.reason) == [.tooLarge(bytes: Self.png.count + AttachmentRule.maxImage)])
    }

    /// A chip never looks up the daemon's path on this Mac.
    @Test func aChipShowsNoSizeForTheDaemonsPath() {
        let a = SulkyKit.Attachment(path: "/home/berk/shots/checkout.png")
        #expect(AttachmentChip.how(a, roots: [], local: false) == "image")
        #expect(AttachmentChip.thumbnail(a, local: false) == nil)
        #expect(AttachmentChip.how(SulkyKit.Attachment(path: "/home/berk/notes.txt"), roots: [], local: false) == "embedded")
    }
}
