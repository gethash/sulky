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
}
