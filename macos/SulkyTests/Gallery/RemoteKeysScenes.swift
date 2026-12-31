import SulkyKit
import SwiftUI
@testable import Sulky

/// Harnesses and notifications with a daemon on another machine (boards 802
/// and 804): keys go to devbox's own key store and the login runs there;
/// ntfy is the way to reach the person while the app is closed.
enum RemoteKeysFixtures {
    /// What devbox reports: Claude signed in by a file, OpenCode with a key,
    /// Codex not signed in, Antigravity CLI signed in without a login
    /// command (it signs in with a browser).
    static let harnesses = [
        HarnessInfo(name: "claude", command: ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.9.3"], auth: "subscription", ask: "mode default",
                    installed: true, path: "/usr/bin/npx", version: "@agentclientprotocol/claude-agent-acp@0.9.3", login: "file:~/.claude/.credentials.json",
                    loginChecked: true, loginCommand: ["claude", "/login"], loginProvider: "Claude", cliVersion: "2.1.240"),
        HarnessInfo(name: "opencode", command: ["opencode", "acp"], auth: "api_key", keyEnv: "ANTHROPIC_API_KEY", keyStored: true,
                    ask: "env OPENCODE_PERMISSION", askSkipsMcp: true, installed: true, path: "/usr/bin/opencode", version: "opencode 1.4.2",
                    loginCommand: ["opencode", "auth", "login"]),
        HarnessInfo(name: "codex", command: ["npx", "-y", "@agentclientprotocol/codex-acp@2.13.0"], auth: "subscription", keyEnv: "OPENAI_API_KEY",
                    ask: "mode read-only", installed: true, path: "/usr/bin/npx", version: "@agentclientprotocol/codex-acp@2.13.0",
                    loginChecked: true, loginCommand: ["codex", "login"], loginProvider: "ChatGPT"),
        HarnessInfo(name: "antigravity", command: ["agy", "acp"], auth: "subscription", ask: "mode default", installed: true, path: "/usr/bin/agy",
                    version: "agy 1.5.28", login: "file:~/.config/agy/auth.json", loginChecked: true, loginProvider: "Google"),
    ]

    static let checks = [
        CheckItem(id: "harness:claude", title: "harness claude", status: CheckStatus.ok),
        CheckItem(id: "harness:codex", title: "harness codex", status: CheckStatus.warn, fix: "codex login"),
        CheckItem(id: "harness:antigravity", title: "harness antigravity", status: CheckStatus.ok),
    ]

    static let creds = KeyStoreInfo(kind: KeyStoreKind.systemdCreds, setting: KeyStoreKind.auto, path: "/home/berk/.sulky/keys")
    static let file = KeyStoreInfo(kind: KeyStoreKind.file, setting: KeyStoreKind.auto, path: "/home/berk/.sulky/keys",
                                   detail: "systemd-creds is not usable here (systemd 252)")

    /// The daemon's forge accounts: tokens in its key store.
    static let forge = Fixtures.github

    /// devbox with its key store.
    @MainActor static func model(_ store: KeyStoreInfo) -> AppModel {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.os, devbox.owner, devbox.home) = ("devbox", "linux", "install", "/home/berk")
        devbox.keyStore = store
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: devbox)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        return m
    }

    static let config = NotifyConfig(macos: false, ntfyUrl: "https://ntfy.sh/sulky-k3j9x2m7q1v8b4n6c0d5w2z9ht", minInterval: "1m",
                                     projects: ["shop": true, "blog": true, "infra": false])
}

extension Scenes {
    static let remoteKeysScenes: [GalleryScene] = [
        GalleryScene(id: "802-harnesses-remote", source: .board, title: "Settings › Harnesses with a daemon on another machine: keys in systemd-creds, Log in on devbox…", width: 940, height: 520) {
            AnyView(HarnessSettings(staged: RemoteKeysFixtures.harnesses, checks: RemoteKeysFixtures.checks, forge: RemoteKeysFixtures.forge, keyStore: RemoteKeysFixtures.creds)
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
        GalleryScene(id: "802-harnesses-remote-file", source: .board, title: "Settings › Harnesses with a daemon on another machine: a host without systemd-creds, the file key store", width: 940, height: 520) {
            AnyView(HarnessSettings(staged: RemoteKeysFixtures.harnesses, checks: RemoteKeysFixtures.checks, forge: RemoteKeysFixtures.forge, keyStore: RemoteKeysFixtures.file)
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.file)))
        },
        GalleryScene(id: "802-key-sheet-remote", source: .board, title: "Replace a key: the sheet says where it lands, in systemd-creds and in the file key store", width: 920) {
            AnyView(HStack(alignment: .top, spacing: 20) {
                keySheet(RemoteKeysFixtures.creds, replace: true)
                keySheet(RemoteKeysFixtures.file, replace: false)
            })
        },
        GalleryScene(id: "804-notify-remote", source: .board, title: "Settings › Notifications with a daemon on another machine: ntfy with a topic, a QR code, a test", width: 940) {
            AnyView(NotificationSettings(staged: RemoteKeysFixtures.config, outcome: .sent)
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
        GalleryScene(id: "804-notify-remote-start", source: .board, title: "Settings › Notifications with a daemon on another machine: before a topic exists", width: 940) {
            var c = RemoteKeysFixtures.config
            c.ntfyUrl = ""
            return AnyView(NotificationSettings(staged: c)
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
        GalleryScene(id: "804-notify-remote-401", source: .board, title: "Settings › Notifications with a daemon on another machine: a private server answers 401 – add a token", width: 940) {
            var c = RemoteKeysFixtures.config
            c.ntfyUrl = "https://ntfy.example.com/sulky-k3j9x2m7q1v8b4n6c0d5w2z9ht"
            return AnyView(NotificationSettings(staged: c, outcome: .answered(status: 401, token: .add))
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
        GalleryScene(id: "804-notify-remote-token", source: .board, title: "Settings › Notifications with a daemon on another machine: a token is set, shown as dots", width: 940) {
            var c = RemoteKeysFixtures.config
            c.ntfyUrl = "https://ntfy.example.com/sulky-k3j9x2m7q1v8b4n6c0d5w2z9ht"
            c.ntfyTokenSet = true
            return AnyView(NotificationSettings(staged: c, outcome: .answered(status: 403, token: .check))
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
        GalleryScene(id: "804-notify-remote-unreachable", source: .board, title: "Settings › Notifications with a daemon on another machine: devbox cannot reach ntfy.sh", width: 940) {
            AnyView(NotificationSettings(staged: RemoteKeysFixtures.config, outcome: .unreachable)
                .environment(RemoteKeysFixtures.model(RemoteKeysFixtures.creds)))
        },
    ]

    /// The sheet of Set Key… / Replace Key… for OpenCode on devbox.
    @MainActor private static func keySheet(_ store: KeyStoreInfo, replace: Bool) -> some View {
        SecretSheet(title: "API key for OpenCode on devbox",
                    message: "OpenCode bills its use to this key, per token. sulky sends it to devbox once and never shows it again.",
                    note: HarnessSettings.keyNote(store, host: "devbox", home: "/home/berk"),
                    saveTitle: replace ? LocalizedStringResource("Replace Key", comment: "") : LocalizedStringResource("Save Key", comment: "")) { _ in nil }
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: 12))
    }
}
