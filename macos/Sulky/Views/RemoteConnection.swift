import SulkyKit
import SwiftUI

/// What the app shows about its own ssh connection to a daemon on another
/// machine: the offline pane (board 113), the host key sheet and the
/// security key panel (board 115), and the status row of Settings › Daemon
/// (board 805). The state comes from `SSHTunnel`; ssh's own words stay
/// verbatim in mono.

/// The offline pane while the daemon is on another machine: the host, what
/// happens next, ssh's last line, what to do.
struct RemoteOffline: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if daemonAway, model.tunnel.daemonNotRunning {
            // ssh works but nothing answers on the socket: sulky is not on
            // the host or not started. Setting it up is the way on (board 117).
            EmptyState.remoteNoDaemon(host: model.tunnel.host, socket: model.settings.remoteSocket,
                                      setUp: { model.beginHostSetup(.setup) },
                                      openSettings: { model.settingsTab = .daemon; model.openSettings?() },
                                      reconnect: { model.reconnect() })
        } else {
            pane
        }
    }

    private var pane: some View {
        let tunnel = model.tunnel
        let host = tunnel.host
        return VStack(spacing: Space.s3) {
            Text(verbatim: title(host)).font(.style(.display)).foregroundStyle(Palette.ink).multilineTextAlignment(.center)
            message(host)
                .foregroundStyle(Palette.dim)
                .multilineTextAlignment(.center)
            if let detail {
                Text(verbatim: detail)
                    .font(.style(.code))
                    .foregroundStyle(Palette.ink)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.s3)
                    .padding(.vertical, Space.s2)
                    .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                    .accessibilityIdentifier("remote.offline.line")
            }
            if let hint = hint(host) {
                hint
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: Space.s2) {
                if showsSettings {
                    Button { model.settingsTab = .daemon; model.openSettings?() } label: { Text("Open Settings", comment: "Remote offline pane") }
                        .buttonStyle(.bordered)
                }
                Button { model.reconnect() } label: { Text("Reconnect", comment: "Remote offline pane") }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("remote.reconnect")
            }
            .controlSize(.large)
            .padding(.top, Space.s1)
        }
        .font(.style(.body))
        .frame(maxWidth: 560)
        .padding(Space.s6)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .contain)
    }

    private var problem: SSHTunnel.Problem? {
        switch model.tunnel.phase {
        case .waiting(let p, _), .paused(let p), .needsYou(let p): p
        case .idle, .connecting, .ready: nil
        }
    }

    private var needsYou: Bool {
        if case .needsYou = model.tunnel.phase { return true }
        return false
    }

    /// The tunnel runs but the feed does not reach a daemon.
    private var daemonAway: Bool { model.tunnel.phase == .ready }

    private func title(_ host: String) -> String {
        if daemonAway {
            return String(localized: "The daemon on \(host) is not reachable", comment: "Remote offline pane")
        }
        guard needsYou, let p = problem else { return String(localized: "\(host) not reachable", comment: "Remote offline pane") }
        switch p.failure {
        case .hostKeyChanged: return String(localized: "The host key of \(host) changed", comment: "Remote offline pane")
        case .hostKeyDeclined: return String(localized: "The host key of \(host) is not trusted", comment: "Remote offline pane")
        case .publicKeyDenied: return String(localized: "\(host) refused the key", comment: "Remote offline pane")
        case .passphraseNeeded: return String(localized: "The key needs its passphrase", comment: "Remote offline pane")
        case .pinNeeded: return String(localized: "The security key needs its PIN", comment: "Remote offline pane")
        case .passwordNeeded: return String(localized: "\(host) asks for a password", comment: "Remote offline pane")
        default: return String(localized: "Not connected to \(host)", comment: "Remote offline pane")
        }
    }

    @ViewBuilder private func message(_ host: String) -> some View {
        switch model.tunnel.phase {
        case .waiting(_, let next):
            TimelineView(.periodic(from: .now, by: 1)) { _ in
                Text("next try in \(RemoteWords.seconds(until: next)) s – your agents keep running on \(host)", comment: "Remote offline pane: the countdown")
            }
        case .paused:
            Text("waiting for the network – your agents keep running on \(host)", comment: "Remote offline pane")
        case .connecting:
            Text("connecting… – your agents keep running on \(host)", comment: "Remote offline pane")
        case .ready:
            Text("retrying every 2s – your agents keep running on \(host)", comment: "Remote offline pane")
        case .needsYou(let p):
            switch p.failure {
            case .hostKeyChanged:
                Text("sulky does not connect. ssh refuses a changed key, and so does sulky – there is nothing to accept here.", comment: "Remote offline pane")
            case .passphraseNeeded, .pinNeeded:
                Text("sulky never asks for passphrases, passwords or one-time codes.", comment: "Remote offline pane")
            case .passwordNeeded:
                Text("sulky signs in with keys only.", comment: "Remote offline pane")
            default:
                Text("No retry until you change something – then Reconnect.", comment: "Remote offline pane")
            }
        case .idle:
            EmptyView()
        }
    }

    /// ssh's words: the whole warning for a changed key, else its last line.
    private var detail: String? {
        if daemonAway { return model.offlineReason }
        guard let p = problem else { return nil }
        return p.block ?? p.line
    }

    private func hint(_ host: String) -> Text? {
        guard needsYou, let p = problem else { return nil }
        switch p.failure {
        case .hostKeyChanged:
            return Text("If \(host) was reinstalled: check its new key on \(host), then remove the old one in Terminal with `ssh-keygen -R \(host)` and reconnect.", comment: "Remote offline pane: changed host key")
        case .hostKeyDeclined:
            return Text("Reconnect asks again – unless `~/.ssh/config` says `StrictHostKeyChecking yes`: then connect once with `ssh \(host)` in Terminal.", comment: "Remote offline pane: host key not trusted")
        case .publicKeyDenied, .passwordNeeded:
            return Text("sulky signs in with keys from your ssh agent only. Add yours with `ssh-add --apple-use-keychain ~/.ssh/id_ed25519`, or name an agent such as 1Password with `IdentityAgent` in `~/.ssh/config`.", comment: "Remote offline pane: refused key")
        case .passphraseNeeded:
            let key = RemoteWords.keyPath(p.line) ?? "~/.ssh/id_ed25519"
            return Text("Put the key in your agent once – `ssh-add --apple-use-keychain \(key)` – and reconnect.", comment: "Remote offline pane: passphrase")
        case .pinNeeded:
            return Text("Load the key into your ssh agent with its PIN first – `ssh-add -K` – then reconnect.", comment: "Remote offline pane: PIN")
        default:
            return nil
        }
    }

    private var showsSettings: Bool {
        guard needsYou, let p = problem else { return true }
        return p.failure != .publicKeyDenied && p.failure != .passphraseNeeded && p.failure != .pinNeeded && p.failure != .passwordNeeded
    }
}

extension AppModel {
    /// The reason in an offline connection, else empty.
    var offlineReason: String {
        if case .offline(let r) = connection { return r }
        return ""
    }
}

/// Small words shared by the remote views.
enum RemoteWords {
    /// Whole seconds until `date`, at least 0.
    static func seconds(until date: Date) -> Int {
        max(0, Int(date.timeIntervalSince(AppClock.now).rounded(.up)))
    }

    /// The key file in ssh's "Enter passphrase for key '/path':".
    static func keyPath(_ prompt: String) -> String? {
        prompt.firstMatch(of: #/'([^']+)'/#).map { String($0.1) }
    }

    /// The status row's short note after ssh's line (board 805).
    static func note(_ phase: SSHTunnel.Phase, host: String) -> String? {
        switch phase {
        case .waiting(_, let next):
            return String(localized: "next try in \(seconds(until: next)) s", comment: "Settings › Daemon: status note")
        case .paused:
            return String(localized: "waiting for the network", comment: "Settings › Daemon: status note")
        case .needsYou(let p):
            switch p.failure {
            case .publicKeyDenied, .passwordNeeded: return String(localized: "add your key to the ssh agent, then Reconnect", comment: "Settings › Daemon: status note")
            case .passphraseNeeded, .pinNeeded: return String(localized: "put the key in your ssh agent, then Reconnect", comment: "Settings › Daemon: status note")
            case .hostKeyChanged: return String(localized: "the host key changed – see the main window", comment: "Settings › Daemon: status note")
            case .hostKeyDeclined: return String(localized: "the host key was not trusted – Reconnect asks again", comment: "Settings › Daemon: status note")
            default: return String(localized: "Reconnect tries again", comment: "Settings › Daemon: status note")
            }
        case .idle, .connecting, .ready:
            return nil
        }
    }
}

/// Settings › Daemon's status row while the daemon is on another machine
/// and not connected (board 805): ssh's last line in mono, a short note,
/// Reconnect; Cancel while ssh waits for a security key.
struct RemoteStatusRow: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        let tunnel = model.tunnel
        HStack(spacing: 6) {
            switch tunnel.phase {
            case .connecting, .idle:
                ProgressView().controlSize(.small)
                if tunnel.presence != nil {
                    Text("connecting – touch your security key for \(tunnel.host)", comment: "Settings › Daemon: status")
                } else if tunnel.hostKeyQuestion != nil {
                    Text("connecting – check the host key in the main window", comment: "Settings › Daemon: status")
                } else {
                    Text("connecting…", comment: "Settings › Daemon: status")
                }
            case .ready where model.offlineReason.isEmpty:
                // The tunnel runs; the feed dials the daemon.
                ProgressView().controlSize(.small)
                Text("connecting…", comment: "Settings › Daemon: status")
            case .ready:
                // The tunnel runs, the feed does not reach the daemon.
                Dot(color: Palette.red)
                if tunnel.daemonNotRunning {
                    Text("connected, but no daemon answers on \(tunnel.host)", comment: "Settings › Daemon: status").lineLimit(1)
                    Text("· sulky is not installed there, or not started", comment: "Settings › Daemon: status note").font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                } else {
                    Text(verbatim: model.offlineReason).font(.style(.code)).lineLimit(1).truncationMode(.middle)
                }
            case .waiting(let p, _), .paused(let p), .needsYou(let p):
                Dot(color: Palette.red)
                Text(verbatim: p.line).font(.style(.code)).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                    .accessibilityIdentifier("daemon.ssh.line")
                TimelineView(.periodic(from: .now, by: 1)) { _ in
                    if let note = RemoteWords.note(tunnel.phase, host: tunnel.host) {
                        Text(verbatim: "· " + note).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                    }
                }
            }
            Spacer(minLength: Space.s2)
            if tunnel.presence != nil {
                Button { tunnel.cancelPresence() } label: { Text("Cancel", comment: "Settings › Daemon: stop waiting for the security key") }
            } else {
                // A host that answers ssh but not sulky (board 805): set it up.
                if tunnel.phase == .ready, tunnel.daemonNotRunning {
                    Button { model.beginHostSetup(.setup) } label: { Text("Set up \(tunnel.host)…", comment: "Settings › Daemon: opens the host setup sheet") }
                        .accessibilityIdentifier("daemon.setup")
                }
                Button { model.reconnect() } label: { Text("Reconnect", comment: "Settings › Daemon") }
            }
        }
    }
}

/// ssh's question about a host key it does not know (board 115): ssh's own
/// prompt verbatim, where to check the fingerprint, and Cancel as the
/// default: trusting a key takes a deliberate click, as typing "yes" does.
struct HostKeySheet: View {
    let host: String
    let question: SSHTunnel.HostKeyQuestion
    let answer: (Bool) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(question.otherTypesKnown
                 ? String(localized: "Trust another key of \(host)?", comment: "Host key sheet: title when a key of another type is known")
                 : String(localized: "Trust the host key of \(host)?", comment: "Host key sheet: title"))
                .font(.style(.title))
                .foregroundStyle(Palette.ink)
            if question.otherTypesKnown {
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    Dot(color: Palette.stateStalled)
                    Text("\(host) already has a trusted key of another type. A new type can be routine after an update – or someone between this Mac and \(host). Compare before you trust it.", comment: "Host key sheet")
                }
                .foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            } else {
                Text("sulky connects to \(host) for the first time. ssh sees this key; it is \(host)'s only if it matches the one on \(host) itself.", comment: "Host key sheet")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
            prompt
                .font(.style(.code))
                .foregroundStyle(Palette.ink)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.s3)
                .padding(.vertical, Space.s2)
                .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                .accessibilityIdentifier("hostkey.prompt")
            Group {
                if let file = SSHCommand.hostKeyFile(keyType: question.keyType) {
                    Text("On \(host), `ssh-keygen -lf \(file)` prints its fingerprint. Trust adds the key to `~/.ssh/known_hosts`, as ssh does.", comment: "Host key sheet: where to compare")
                } else {
                    Text("Trust adds the key to `~/.ssh/known_hosts`, as ssh does.", comment: "Host key sheet")
                }
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: Space.s2) {
                Spacer()
                Button { answer(true) } label: { Text("Trust and Connect", comment: "Host key sheet") }
                    .accessibilityIdentifier("hostkey.trust")
                Button { answer(false) } label: { Text("Cancel", comment: "Host key sheet") }
                    .keyboardShortcut(.defaultAction)
                    .accessibilityIdentifier("hostkey.cancel")
            }
            .padding(.top, Space.s1)
        }
        .font(.style(.body))
        .padding(Space.s5)
        .frame(width: 540)
        .onExitCommand { answer(false) }
        .accessibilityIdentifier("hostkey.sheet")
    }

    /// ssh's prompt without its closing question, which the buttons ask;
    /// the line that says other key types are known is bold.
    private var prompt: Text {
        let lines = question.text.split(separator: "\n", omittingEmptySubsequences: false)
            .map(String.init)
            .filter { !$0.hasPrefix("Are you sure you want to continue connecting") }
        var text = AttributedString()
        for (i, line) in lines.enumerated() {
            var piece = AttributedString(line + (i < lines.count - 1 ? "\n" : ""))
            if line.contains("keys of different type are already known") { piece.inlinePresentationIntent = .stronglyEmphasized }
            text += piece
        }
        return Text(text)
    }
}

/// While ssh waits for a touch of a security key: a small panel over the
/// connecting window, gone once touched (board 115). Esc cancels.
struct SecurityKeyPanel: View {
    let host: String
    let presence: SSHTunnel.Presence
    let cancel: () -> Void

    var body: some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "key.horizontal").foregroundStyle(Palette.dim)
            Text("**Touch your security key** for \(host)", comment: "Security key panel")
                .foregroundStyle(Palette.ink)
            if let type = presence.keyType {
                Text(verbatim: "· " + type).foregroundStyle(Palette.dim)
            }
            Spacer(minLength: Space.s3)
            Button(action: cancel) { Text("Cancel", comment: "Security key panel") }
                .keyboardShortcut(.cancelAction)
        }
        .font(.style(.body))
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s2)
        .frame(maxWidth: 520)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
        .shadow(color: .black.opacity(0.12), radius: 12, y: 4)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("securitykey.panel")
    }
}
