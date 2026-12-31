import Foundation
import SulkyKit
import Testing

/// Board 802 with a daemon on another machine: where a key lands, and the
/// login that runs in a Terminal through ssh.
struct RemoteKeysTests {
    @Test func theKeyStoreNamesThePlace() {
        #expect(KeyPlace.of(nil) == nil)
        #expect(KeyPlace.of(KeyStoreInfo(kind: "")) == nil)
        #expect(KeyPlace.of(KeyStoreInfo(kind: "keychain", setting: "auto")) == .keychain)
        #expect(KeyPlace.of(KeyStoreInfo(kind: "systemd-creds", setting: "auto", path: "/home/b/.sulky/keys")) == .systemdCreds)
        #expect(KeyPlace.of(KeyStoreInfo(kind: "file", setting: "auto", path: "/home/b/.sulky/keys", detail: "systemd-creds is not usable here (x)"))
            == .file(path: "/home/b/.sulky/keys"))
        #expect(KeyPlace.of(KeyStoreInfo(kind: "vault")) == .other(kind: "vault"))
        // An error wins: the configured store cannot be used.
        #expect(KeyPlace.of(KeyStoreInfo(kind: "systemd-creds", setting: "systemd-creds", error: "systemd-creds needs systemd 256"))
            == .unusable(error: "systemd-creds needs systemd 256"))
    }

    @Test func aFileStoreIsPlainAndItsFolderReadsShort() {
        #expect(KeyPlace.file(path: "/x").isPlainFile)
        #expect(!KeyPlace.systemdCreds.isPlainFile && !KeyPlace.keychain.isPlainFile)
        #expect(KeyPlace.shortPath("/home/berk/.sulky/keys", home: "/home/berk") == "~/.sulky/keys")
        #expect(KeyPlace.shortPath("/srv/sulky/keys", home: "/home/berk") == "/srv/sulky/keys")
        // The home is unknown: nothing reads as ~.
        #expect(KeyPlace.shortPath("/home/berk/.sulky/keys", home: nil) == "/home/berk/.sulky/keys")
        #expect(KeyPlace.shortPath("/home/berk/.sulky/keys", home: "") == "/home/berk/.sulky/keys")
    }

    @Test func aLoginNeedsACommandAndAHostSshTakes() {
        #expect(RemoteLogin.canLogin(command: ["claude", "/login"], host: "devbox"))
        // Antigravity CLI has no login command: no button.
        #expect(!RemoteLogin.canLogin(command: [], host: "devbox"))
        #expect(!RemoteLogin.canLogin(command: ["codex", "login"], host: ""))
        #expect(!RemoteLogin.canLogin(command: ["codex", "login"], host: "-oProxyCommand=x"))
        #expect(!RemoteLogin.canLogin(command: ["codex", "login"], host: "dev box"))
        #expect(!RemoteLogin.canLogin(command: ["codex", "login"], host: "dev\nbox"))
        #expect(!RemoteLogin.canLogin(command: ["codex", ""], host: "devbox"))
        #expect(RemoteLogin.script(host: "-x", command: ["codex"]) == nil)
    }

    @Test func theLoginIsOneQuotedArgumentForTheFarShell() {
        #expect(RemoteLogin.remoteLine(["codex", "login"]) == "codex login")
        #expect(RemoteLogin.script(host: "devbox", command: ["codex", "login"])
            == "#!/bin/sh\nexec /usr/bin/ssh -t devbox 'codex login'\n")
        #expect(RemoteLogin.script(host: "devbox", command: ["claude", "/login"])
            == "#!/bin/sh\nexec /usr/bin/ssh -t devbox 'claude /login'\n")
        // A word with a space or a quote arrives whole at the far end, and a
        // shell metacharacter in a host alias stays one word here.
        #expect(RemoteLogin.remoteLine(["tool", "log in", "it's"]) == "tool 'log in' 'it'\\''s'")
        #expect(RemoteLogin.script(host: "me@dev;box", command: ["tool", "log in"])
            == "#!/bin/sh\nexec /usr/bin/ssh -t 'me@dev;box' 'tool '\\''log in'\\'''\n")
        #expect(RemoteLogin.display(host: "devbox", command: ["codex", "login"]) == "ssh -t devbox codex login")
    }
}
