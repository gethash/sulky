import AppKit
import SulkyKit
import SwiftUI

/// Settings › Daemon's rows for a daemon on another machine that answers
/// (board 805): the log, sulky's version and path with Set up host…, the
/// service and its linger, the key store, and whether a push finds its
/// credentials. The facts are the daemon's own `system.check`; the push
/// check talks to the network, so it runs only when Check is pressed.
struct DaemonHostRows: View {
    @Environment(AppModel.self) private var model
    @State private var credentials: HostRows.Credentials?
    @State private var checking = false
    @State private var lingerCopied = false

    init() {}

    /// The gallery's rows: the push check's answer given.
    init(staged credentials: HostRows.Credentials?) {
        _credentials = State(initialValue: credentials)
    }

    private var host: String { model.settings.sshHost }
    private var system: SystemCheckResult? { model.daemonSystem }

    var body: some View {
        logRow
        sulkyRow
        serviceRow
        keyStoreRow
        pushRow
    }

    // MARK: Log

    private var logRow: some View {
        GridRow {
            FormLabel(LocalizedStringResource("Log", comment: "Settings › Daemon"))
            HStack(spacing: Space.s2) {
                Button { model.openLog() } label: { Text("Open Log", comment: "Settings › Daemon") }
                    .accessibilityIdentifier("daemon.openLog")
                Text("the daemon's log on \(host), in a window", comment: "Settings › Daemon: beside Open Log").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }

    // MARK: sulky

    private var sulkyRow: some View {
        GridRow {
            FormLabel(LocalizedStringResource("sulky", comment: "Settings › Daemon: the row for sulky on the host"))
            HStack(spacing: Space.s2) {
                Text(verbatim: system?.daemon ?? model.version?.daemon ?? "–").font(.style(.code))
                Text(verbatim: "API \(system?.api ?? model.version?.api ?? SulkyAPI.version)").font(.style(.meta)).foregroundStyle(Palette.dim)
                if let path = remembered {
                    Text(verbatim: "· " + path).font(.system(size: TypeStyle.meta.size, design: .monospaced)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.middle)
                }
                Spacer(minLength: Space.s2)
                Button { model.beginHostSetup(model.hostSetupEntry) } label: { Text("Set up \(host)…", comment: "Settings › Daemon: opens the host setup sheet") }
                    .accessibilityIdentifier("daemon.setupHost")
            }
            .formValueWidth()
        }
    }

    /// The path the app installed to, as `~/…` where it can.
    private var remembered: String? {
        model.settings.sulkyPathOnHost.map { HostRows.tilde($0, home: system?.home ?? "") }
    }

    // MARK: Service

    private var service: HostRows.Service {
        HostRows.service(owner: system?.owner ?? "", lingerItemStatus: system?.items.first { $0.id == "linger" }?.status)
    }

    @ViewBuilder private var serviceRow: some View {
        let s = service
        if s.kind != .other, system != nil {
            GridRow {
                FormLabel(LocalizedStringResource("Service", comment: "Settings › Daemon: the daemon's service on the host"))
                HStack(spacing: Space.s2) {
                    switch s.kind {
                    case .userService:
                        Dot(color: s.linger == .off ? Palette.stateStalled : Palette.green)
                        Text("user service running", comment: "Settings › Daemon: the systemd user unit runs")
                        switch s.linger {
                        case .off:
                            Text("· linger is off", comment: "Settings › Daemon: linger")
                            Text("– it stops when you log out of \(host)", comment: "Settings › Daemon: what linger off means")
                                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                        case .on:
                            Text("· linger is on", comment: "Settings › Daemon: linger")
                            Text("– it keeps running after you log out", comment: "Settings › Daemon: what linger on means")
                                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                        case .unknown:
                            EmptyView()
                        }
                    case .manual:
                        Dot(color: Palette.gray, hollow: true)
                        Text("not started as a service", comment: "Settings › Daemon: the daemon was started by hand")
                        Text("· sulky install makes it one", comment: "Settings › Daemon").font(.style(.meta)).foregroundStyle(Palette.dim)
                    case .other:
                        EmptyView()
                    }
                    Spacer(minLength: Space.s2)
                    if s.offersLingerCommand {
                        Button { copyLinger() } label: {
                            Label {
                                if lingerCopied {
                                    Text("Copied", comment: "Settings › Daemon: after Copy Linger Command")
                                } else {
                                    Text("Copy Linger Command", comment: "Settings › Daemon: copies sudo loginctl enable-linger")
                                }
                            } icon: { Image(systemName: lingerCopied ? "checkmark" : "doc.on.doc") }
                        }
                        .accessibilityIdentifier("daemon.copyLinger")
                    }
                }
                .formValueWidth()
            }
        }
    }

    private func copyLinger() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(HostSetupPlan.lingerCommand(user: ""), forType: .string)
        lingerCopied = true
        Task {
            try? await Task.sleep(for: .seconds(2))
            lingerCopied = false
        }
    }

    // MARK: Key store

    @ViewBuilder private var keyStoreRow: some View {
        if let ks = system?.keyStore {
            GridRow {
                FormLabel(LocalizedStringResource("Key store", comment: "Settings › Daemon: where the daemon keeps API keys and tokens"))
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: Space.s2) {
                        if !ks.error.isEmpty { Dot(color: Palette.red) }
                        Text(verbatim: Self.kindName(ks.kind))
                        Text(verbatim: "· " + Self.kindNote(ks, host: host)).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                    }
                    if !ks.error.isEmpty {
                        Text(verbatim: ks.error).font(.style(.code)).foregroundStyle(Palette.ink).textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .formValueWidth(alignment: .leading)
            }
        }
    }

    static func kindName(_ kind: String) -> String {
        switch kind {
        case "systemd-creds": "systemd-creds"
        case "file": String(localized: "plain files", comment: "Settings › Daemon: the key store is files")
        case "keychain": String(localized: "keychain", comment: "Settings › Daemon: the key store is the macOS keychain")
        default: kind
        }
    }

    static func kindNote(_ ks: KeyStoreInfo, host: String) -> String {
        let what = String(localized: "API keys and tokens", comment: "Settings › Daemon: what the key store holds")
        var parts: [String]
        switch ks.kind {
        case "systemd-creds": parts = [String(localized: "encrypted to \(host)", comment: "Settings › Daemon: systemd-creds encrypts to the host"), what]
        case "file": parts = [(ks.path.isEmpty ? "" : ks.path + " · ") + String(localized: "readable by your user only", comment: "Settings › Daemon: file mode 0600"), what]
        case "keychain": parts = [String(localized: "the keychain of \(host)", comment: "Settings › Daemon"), what]
        default: parts = [what]
        }
        if ks.setting != "auto", !ks.setting.isEmpty {
            parts.append(String(localized: "key_store = \(ks.setting)", comment: "Settings › Daemon: the setting in config.toml"))
        }
        return parts.joined(separator: " · ")
    }

    // MARK: Git push

    private var pushRow: some View {
        GridRow {
            FormLabel(LocalizedStringResource("Git push", comment: "Settings › Daemon: whether a push finds its credentials on the host"))
            VStack(alignment: .leading, spacing: Space.s2) {
                HStack(spacing: Space.s3) {
                    summary
                    Spacer(minLength: Space.s2)
                    Button { Task { await check() } } label: { Text("Check", comment: "Settings › Daemon: asks the host whether a push finds its credentials") }
                        .disabled(checking)
                        .accessibilityIdentifier("daemon.pushCheck")
                }
                if let credentials, !credentials.lines.isEmpty { card(credentials) }
                Text("Checked when you press Check: \(host) runs git ls-remote on each project's origin with its own keys. Nothing runs in the background, and this Mac's ssh agent is never forwarded.", comment: "Settings › Daemon: under Git push")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            }
            .formValueWidth(alignment: .leading)
        }
    }

    @ViewBuilder private var summary: some View {
        if checking {
            ProgressView().controlSize(.small)
            Text("checking…", comment: "Settings › Daemon: the push check runs")
        } else if let credentials {
            if credentials.summary.isEmpty {
                Text("no projects to check", comment: "Settings › Daemon: the push check found no repositories").foregroundStyle(Palette.dim)
            } else {
                ForEach(Array(credentials.summary.enumerated()), id: \.offset) { _, group in
                    HStack(spacing: 6) {
                        dot(group.access)
                        Text(verbatim: Self.word(group.access))
                        Text(verbatim: "· " + group.projects.joined(separator: ", ")).foregroundStyle(Palette.dim).lineLimit(1)
                    }
                }
            }
        } else {
            Text("not checked", comment: "Settings › Daemon: the push check has not run").foregroundStyle(Palette.dim)
        }
    }

    private func card(_ c: HostRows.Credentials) -> some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            ForEach(c.lines) { line in
                VStack(alignment: .leading, spacing: 2) {
                    HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                        dot(line.access)
                        Text(verbatim: line.label).foregroundStyle(Palette.dim)
                        Text(verbatim: Self.word(line.access))
                        if !line.remote.isEmpty { Text(verbatim: line.remote).font(.style(.code)).lineLimit(1).truncationMode(.middle) }
                    }
                    if let hint = Self.hint(line, host: host) {
                        Text(verbatim: hint).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                            .padding(.leading, 14)
                    }
                    if line.access != .ok, !line.detail.isEmpty {
                        Text(verbatim: line.detail).font(.system(size: TypeStyle.meta.size, design: .monospaced)).foregroundStyle(Palette.dim)
                            .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                            .padding(.leading, 14)
                    }
                }
            }
            Text("Pushes and fetches run on \(host), so they use \(host)'s credentials. A host key or a deploy key per forge is the guide's advice.", comment: "Settings › Daemon: under the per-project push results")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        }
        .padding(Space.s3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
        .accessibilityIdentifier("daemon.pushCard")
    }

    @ViewBuilder private func dot(_ a: HostRows.Access) -> some View {
        switch a {
        case .ok: Dot(color: Palette.green)
        case .passphrase: Dot(color: Palette.stateStalled)
        case .missing, .unreachable: Dot(color: Palette.red)
        case .noOrigin: Dot(color: Palette.gray, hollow: true)
        }
    }

    static func word(_ a: HostRows.Access) -> String {
        switch a {
        case .ok: String(localized: "ok", comment: "Settings › Daemon: a push finds its credentials")
        case .missing: String(localized: "missing", comment: "Settings › Daemon: no key, token or login for the remote")
        case .passphrase: String(localized: "passphrase needed", comment: "Settings › Daemon: the ssh key needs a passphrase no agent holds")
        case .unreachable: String(localized: "unreachable", comment: "Settings › Daemon: no answer from the remote")
        case .noOrigin: String(localized: "no origin", comment: "Settings › Daemon: the repository has no remote named origin")
        }
    }

    /// What to do about a state, in the words of board 805; an ok line says
    /// nothing but git's own line (the daemon's `detail`).
    static func hint(_ line: HostRows.Line, host: String) -> String? {
        switch line.access {
        case .ok:
            return line.detail.isEmpty ? nil : line.detail
        case .missing:
            let forge = line.forgeHost
            return forge.map { String(localized: "no key or token for \($0) on \(host) – add a token under Accounts, or a deploy key", comment: "Settings › Daemon: a push finds no credentials") }
                ?? String(localized: "no key, token or login for this remote on \(host) – add a token under Accounts, or a deploy key", comment: "Settings › Daemon: a push finds no credentials, forge unknown")
        case .passphrase:
            return String(localized: "\(host)'s key is encrypted and no ssh-agent holds it – run systemctl --user enable --now ssh-agent and ssh-add on \(host)", comment: "Settings › Daemon: the key needs a passphrase")
        case .unreachable:
            let forge = line.forgeHost ?? String(localized: "the remote", comment: "Settings › Daemon: the remote when its host is unknown")
            return String(localized: "\(host) got no answer from \(forge) – check its network, its host key and the repository's name", comment: "Settings › Daemon: the remote does not answer")
        case .noOrigin:
            return String(localized: "this repository has no remote named origin – there is nothing to push to", comment: "Settings › Daemon")
        }
    }

    private func check() async {
        checking = true
        defer { checking = false }
        guard let r = await model.perform(SulkyMethods.systemCheck, SystemCheckParams(credentials: true)) else { return }
        credentials = HostRows.credentials(r.credentials.map {
            HostRows.Entry(project: $0.project, repo: $0.repo, remote: $0.remote, state: $0.state, detail: $0.detail)
        })
        model.noteSystemCheck(r)
    }
}
