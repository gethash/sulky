import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Harnesses and notifications with a daemon on another machine (boards 802
/// and 804): the words of the keys foot and of the sheets, what Send Test
/// says, which buttons a harness gets. The pure rules are in SulkyCoreTests'
/// RemoteKeysTests and NtfySetupTests.
@MainActor
struct RemoteKeysAppTests {
    private let harnesses = [
        HarnessInfo(name: "claude", auth: "subscription", loginCommand: ["claude", "/login"]),
        HarnessInfo(name: "codex", auth: "subscription", loginCommand: ["codex", "login"]),
        HarnessInfo(name: "antigravity", auth: "subscription", loginCommand: ["agy", "acp", "--login"]),
    ]

    @Test func theFootSaysWhereTheHostKeepsItsKeys() {
        let creds = HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .systemdCreds, home: "/home/berk", sshAlias: "devbox")
        #expect(creds.contains("stored in devbox's encrypted key store (systemd-creds), never on this Mac"))
        #expect(creds.contains("ssh -t devbox codex login"))
        // Phase 1's “keys do not reach the daemon yet” is gone, and so is the Mac's keychain.
        #expect(!creds.contains("yet") && !creds.contains("keychain"))
        let file = HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .file(path: "/home/berk/.sulky/keys"), home: "/home/berk", sshAlias: "devbox")
        #expect(file.contains("file key store, ~/.sulky/keys, readable by your user"))
        // A folder outside the host's home is shown whole.
        let elsewhere = HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .file(path: "/srv/sulky/keys"), home: "/home/berk", sshAlias: "devbox")
        #expect(elsewhere.contains("/srv/sulky/keys"))
        let broken = HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .unusable(error: "systemd-creds needs systemd 256"), home: nil, sshAlias: "devbox")
        #expect(broken.contains("cannot be used: systemd-creds needs systemd 256"))
        // An older daemon reports no store.
        #expect(HarnessSettings.foot(harnesses, remoteHost: "devbox", place: nil, home: nil, sshAlias: "devbox").contains("devbox's key store"))
    }

    @Test func theLoginExampleNeedsAnAliasAndPrefersCodex() {
        let noAlias = HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .systemdCreds, home: nil, sshAlias: "")
        #expect(!noAlias.contains("Log in on"))
        let onlyClaude = HarnessSettings.foot([harnesses[0], harnesses[2]], remoteHost: "devbox", place: .systemdCreds, home: nil, sshAlias: "devbox")
        #expect(onlyClaude.contains("e.g. ssh -t devbox claude /login"))
        #expect(HarnessSettings.foot(harnesses, remoteHost: "devbox", place: .systemdCreds, home: nil, sshAlias: "devbox").contains("e.g. ssh -t devbox codex login"))
    }

    @Test func aLocalDaemonKeepsItsFoot() {
        let foot = HarnessSettings.foot(harnesses)
        #expect(foot.contains("Mac the daemon runs on") && foot.contains("Antigravity CLI signs in with Google"))
        #expect(!foot.contains("Log in on"))
    }

    @Test func theSheetNoteNamesTheHostsStore() {
        let creds = KeyStoreInfo(kind: "systemd-creds", setting: "auto", path: "/home/berk/.sulky/keys")
        #expect(HarnessSettings.keyNote(creds, host: "devbox", home: "/home/berk") == "Stored in devbox's encrypted key store (systemd-creds).")
        let file = KeyStoreInfo(kind: "file", setting: "auto", path: "/home/berk/.sulky/keys")
        #expect(HarnessSettings.keyNote(file, host: "devbox", home: "/home/berk")
            == "Stored in devbox's file key store, ~/.sulky/keys, readable by your user. A host without systemd-creds 256 or newer uses it.")
        // Chosen on purpose, not as a fallback: the sentence about hosts without systemd-creds does not apply.
        let chosen = KeyStoreInfo(kind: "file", setting: "file", path: "/home/berk/.sulky/keys")
        #expect(!HarnessSettings.keyNote(chosen, host: "devbox", home: "/home/berk").contains("systemd-creds 256"))
        #expect(HarnessSettings.keyNote(nil, host: "devbox", home: nil) == "Stored in devbox's key store.")
        #expect(HarnessSettings.keyNote(KeyStoreInfo(kind: "systemd-creds", error: "boom"), host: "devbox", home: nil) == "devbox's key store cannot be used: boom")
    }

    @Test func sendTestSaysItInTheBoardsWords() {
        func words(_ o: NtfyTestOutcome) -> String { NtfyPhoneSettings.words(o, serverHost: "ntfy.sh", daemonHost: "devbox") }
        #expect(words(.sent) == "sent – it should be on your phone")
        #expect(words(.answered(status: 401, token: .add)) == "ntfy.sh answered 401 – add a token")
        #expect(words(.answered(status: 401, token: .check)) == "ntfy.sh answered 401 – check the token")
        #expect(words(.answered(status: 500, token: .none)) == "ntfy.sh answered 500")
        #expect(words(.unreachable) == "devbox cannot reach ntfy.sh")
        #expect(words(.failed("odd")) == "odd")
    }

    /// An existing remote's Notifications tab is the phone's; a remote Mac keeps the tab as it is.
    @Test func aLinuxHostGetsTheNtfySetup() {
        func tab(os: String) -> String? {
            var system = Fixtures.doctor
            (system.host, system.os, system.home) = ("devbox", os, "/home/berk")
            let m = AppModel.staged(status: Fixtures.status, inbox: [], system: system)
            m.settings.useExternalDaemon = true
            m.settings.externalSSHHost = "devbox"
            return NtfySetup.phoneHost(remoteHost: m.remoteHost, os: m.daemonSystem?.os)
        }
        #expect(tab(os: "linux") == "devbox")
        #expect(tab(os: "darwin") == nil)
        // A daemon on this Mac has no remote host.
        let local = AppModel.staged(status: Fixtures.status, inbox: [])
        #expect(NtfySetup.phoneHost(remoteHost: local.remoteHost, os: local.daemonSystem?.os) == nil)
    }
}
