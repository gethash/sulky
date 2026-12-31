import SulkyKit
import SwiftUI
@testable import Sulky

/// Setting up sulky on a host (board 117), the panes of board 113 for a
/// daemon on another machine, and the host rows of Settings › Daemon (board
/// 805). The sheet's states are drawn from `HostSetupPlan.State`, as the
/// runner would leave them.
extension Fixtures {
    private static func facts(bin: String = "", linger: HostSetupPlan.Linger = .off) -> HostSetupPlan.Facts {
        var f = HostSetupPlan.Facts()
        (f.os, f.machine, f.user, f.home, f.localBinOnPath, f.linger) = ("Linux", "aarch64", "berk", "/home/berk", true, linger)
        f.binaryVersion = bin.isEmpty ? nil : bin
        return f
    }

    /// A sheet state: the marks per step in order, the notes beside them.
    private static func setup(update: Bool = false, bin: String = "", linger: HostSetupPlan.Linger = .off, outcome: HostSetupPlan.Outcome = .install,
                              marks: [HostSetupPlan.Mark], notes: [String?], current: HostSetupPlan.Step?, phase: HostSetupPlan.Phase = .running) -> HostSetupPlan.State {
        var s = HostSetupPlan.State(host: "devbox", entry: update ? .update : .setup)
        let f = facts(bin: bin, linger: linger)
        s.facts = f
        s.plan = HostSetupPlan.Plan(outcome: outcome, tag: "v0.9.0", arch: "arm64", installed: f.binaryVersion)
        for (i, step) in HostSetupPlan.Step.allCases.enumerated() {
            s.marks[step] = marks[i]
            s.notes[step] = notes[i]
        }
        s.current = current
        s.phase = phase
        s.agents = 4
        return s
    }

    static let setupDownloading: HostSetupPlan.State = {
        var s = setup(marks: [.done, .running, .waiting, .waiting, .waiting], notes: ["Linux arm64", nil, nil, nil, nil], current: .download)
        s.asset = "sulky-v0.9.0-linux-arm64.tar.gz"
        s.received = 14_000_000
        s.total = 21_000_000
        s.log = ["✓ Linux aarch64 · sulky not found · ~/.local/bin is on PATH", "✓ SHA256SUMS of v0.9.0 fetched – checked when the download ends"]
        return s
    }()

    static let setupDone = setup(marks: [.done, .done, .done, .done, .attention], notes: ["Linux arm64", "verified", "in place", "0.9.0 · API 1", "off"],
                                 current: nil, phase: .finished(lingerOff: true))

    static let setupUpdating: HostSetupPlan.State = {
        var s = setup(update: true, bin: "0.4.0", linger: .on, outcome: .update, marks: [.done, .done, .done, .running, .skipped],
                      notes: ["0.4.0 → 0.9.0", "verified", "in place", nil, "already on"], current: .install)
        s.installOutput = ["installed /home/berk/.config/systemd/user/sulky.service", "binary: /home/berk/.local/bin/sulky"]
        return s
    }()

    static let setupCopyFailed = setup(marks: [.done, .done, .failed, .waiting, .waiting], notes: ["Linux arm64", "verified", "failed", nil, nil], current: .copy,
                                       phase: .failed(.init(step: .copy, kind: .command, line: "cat: /home/berk/.local/bin/sulky.new: No space left on device")))

    static func setupChecksum(second: Bool) -> HostSetupPlan.State {
        setup(marks: [.done, .failed, .waiting, .waiting, .waiting], notes: ["Linux arm64", "SHA256 differs", nil, nil, nil], current: .download,
              phase: .failed(.init(step: .download, kind: .checksum(expected: "7c1e" + String(repeating: "0", count: 56) + "a9f4",
                                                                   got: "b02d" + String(repeating: "0", count: 56) + "51ce", second: second),
                                   line: "sulky-v0.9.0-linux-arm64.tar.gz: FAILED")))
    }

    static let setupCurrent = setup(bin: "0.9.0", linger: .on, outcome: .current, marks: [.done, .skipped, .skipped, .skipped, .skipped],
                                    notes: ["0.9.0 · current", nil, nil, nil, nil], current: nil, phase: .upToDate)

    static let setupDevelopment = setup(outcome: .noRelease, marks: [.waiting, .waiting, .waiting, .waiting, .waiting], notes: [nil, nil, nil, nil, nil],
                                        current: nil, phase: .noRelease)

    /// What `system.check` says of a daemon on devbox: a user service with
    /// linger off, the key store systemd-creds.
    static var devboxSystem: SystemCheckResult {
        var s = doctor
        (s.host, s.os, s.arch, s.owner, s.home, s.api) = ("devbox", "linux", "arm64", "install", "/home/berk", 1)
        s.items.append(CheckItem(id: "linger", title: "after logout", status: CheckStatus.warn,
                                 detail: "linger is off: the daemon and every session stop when your last login session ends", fix: "loginctl enable-linger"))
        s.keyStore = KeyStoreInfo(kind: "systemd-creds", setting: "auto", path: "/home/berk/.sulky/keys", detail: "systemd-creds works here")
        return s
    }

    static let pushChecked = HostRows.credentials([
        .init(project: "shop", repo: "web", remote: "git@github.com:acme/shop.git", state: "ok",
              detail: "ls-remote answered in 0.4 s with devbox's key ~/.ssh/id_ed25519"),
        .init(project: "blog", repo: "blog", remote: "https://gitlab.example.com/acme/blog.git", state: "missing"),
        .init(project: "infra", repo: "infra", remote: "git@github.com:acme/infra.git", state: "passphrase"),
    ])
}

extension Scenes {
    @MainActor static func hostSetup(_ state: HostSetupPlan.State) -> AnyView {
        AnyView(HostSetupView(runner: HostSetupRunner(staged: state)))
    }

    /// Settings › Daemon with a daemon on devbox that answers.
    @MainActor static func hostRows(lingerOff: Bool, credentials: HostRows.Credentials?) -> AnyView {
        var system = Fixtures.devboxSystem
        if !lingerOff, let i = system.items.firstIndex(where: { $0.id == "linger" }) { system.items[i].status = CheckStatus.ok }
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: system)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        m.settings.hostSulkyPaths["devbox"] = "/home/berk/.local/bin/sulky"
        return AnyView(DaemonSettings(staged: system, path: ConfigPathResult(configured: Fixtures.shellPath, effective: Fixtures.shellPath), hostCredentials: credentials)
            .environment(m))
    }

    static let hostSetupScenes: [GalleryScene] = [
        GalleryScene(id: "117-host-setup", source: .board, title: "Set up devbox: the download runs", width: 820, height: 400) {
            hostSetup(Fixtures.setupDownloading)
        },
        GalleryScene(id: "117-host-setup-done", source: .board, title: "devbox is set up: linger is a command to copy", width: 820, height: 400) {
            hostSetup(Fixtures.setupDone)
        },
        GalleryScene(id: "117-host-setup-update", source: .board, title: "Update sulky on devbox: the service restarts", width: 820, height: 400) {
            hostSetup(Fixtures.setupUpdating)
        },
        GalleryScene(id: "117-host-setup-copy-failed", source: .board, title: "A step fails: its own line, Retry starts there", width: 820, height: 400) {
            hostSetup(Fixtures.setupCopyFailed)
        },
        GalleryScene(id: "117-host-setup-checksum", source: .board, title: "The download fails its check", width: 820, height: 400) {
            hostSetup(Fixtures.setupChecksum(second: false))
        },
        GalleryScene(id: "117-host-setup-checksum-twice", source: .board, title: "The second failed check: the error stays, no Retry", width: 820, height: 400) {
            hostSetup(Fixtures.setupChecksum(second: true))
        },
        GalleryScene(id: "117-host-setup-current", source: .board, title: "Already up to date", width: 820, height: 400) {
            hostSetup(Fixtures.setupCurrent)
        },
        GalleryScene(id: "117-host-setup-development", source: .board, title: "A development build has no release", width: 820, height: 400) {
            hostSetup(Fixtures.setupDevelopment)
        },
        GalleryScene(id: "113-remote-no-daemon", source: .board, title: "Connected, but no daemon: the same sheet from step 1", width: 700, height: 360) {
            AnyView(EmptyState.remoteNoDaemon(host: "devbox", socket: "~/.sulky/run/sulky.sock", setUp: {}, openSettings: {}, reconnect: {}))
        },
        GalleryScene(id: "805-daemon-host", source: .board, title: "Settings › Daemon: the host rows, linger off, Git push checked", width: 940) {
            hostRows(lingerOff: true, credentials: Fixtures.pushChecked)
        },
        GalleryScene(id: "805-daemon-host-fresh", source: .board, title: "Settings › Daemon: the host rows before Check, linger on", width: 940) {
            hostRows(lingerOff: false, credentials: nil)
        },
    ]
}
