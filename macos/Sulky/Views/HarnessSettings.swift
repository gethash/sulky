import SulkyKit
import SwiftUI

/// Settings › Harnesses: version, auth mode, login or key and
/// how “ask” is applied per harness, with Update (`harness.update` pins a
/// new adapter version); API keys are stored and removed in the daemon's
/// keychain (`harness.set_key`, `.delete_key`) and never come back. Below,
/// one account row per forge the daemon knows – GitHub, each GitLab and
/// Forgejo host – with its token (`forge.status`, `.set_token`, `.logout`,
/// by forge and host). The list is
/// the app model's (`AppModel.harnesses`), refreshed when the pane opens.
struct HarnessSettings: View {
    @Environment(AppModel.self) private var model
    /// The gallery's harnesses; live, the model's.
    @State private var stagedHarnesses: [HarnessInfo] = []
    /// `system.check`'s harness rows: whether a subscription login was found.
    @State private var checks: [String: CheckItem] = [:]
    @State private var forge: ForgeStatusResult?
    /// `system.check`'s `key_store`: where the daemon keeps keys (board 802).
    @State private var keyStore: KeyStoreInfo?
    @State private var updates: [String: String] = [:]
    @State private var refusals: [String: String] = [:]
    @State private var settingKey: HarnessInfo?
    @State private var removingKey: HarnessInfo?
    @State private var settingToken: ForgeRef?
    @State private var signingOut: ForgeRef?
    @State private var addingAccount = false
    @State private var updating: String?
    private let staged: Bool
    /// The pane's height follows its content within these bounds (the
    /// window shows it as is); the pane scrolls past the upper one.
    var fit: ClosedRange<CGFloat>?
    @State private var contentHeight: CGFloat = 0

    init(fit: ClosedRange<CGFloat>? = nil) {
        staged = false
        self.fit = fit
    }

    /// Harnesses and the forge without a daemon (the gallery).
    init(staged harnesses: [HarnessInfo], checks: [CheckItem] = [], forge: ForgeStatusResult? = nil, keyStore: KeyStoreInfo? = nil) {
        staged = true
        _keyStore = State(initialValue: keyStore)
        _stagedHarnesses = State(initialValue: harnesses)
        _checks = State(initialValue: Dictionary(checks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a }))
        _forge = State(initialValue: forge)
    }

    private var fitted: CGFloat? { fit.map { min(max(contentHeight, $0.lowerBound), $0.upperBound) } }

    private var harnesses: [HarnessInfo] { staged ? stagedHarnesses : model.harnesses }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.s3) {
                table
                footView
                if !updates.isEmpty {
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(updates.keys.sorted(), id: \.self) { n in
                            Text(verbatim: "\(harnessName(n)): \(updates[n]!)").font(.style(.meta)).foregroundStyle(Palette.dim)
                        }
                    }
                }
                if let forge { accounts(forge) }
                RefusalList(refusals: refusals)
            }
            .padding(.horizontal, 30)
            .padding(.vertical, Space.s5)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .font(.style(.body))
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .frame(minHeight: fitted, maxHeight: fitted ?? .infinity, alignment: .topLeading)
        .background(Palette.window)
        .task { await load() }
        // A login made in Terminal ends outside the app: look again when it is back.
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            if !staged, remote != nil { Task { await load() } }
        }
        .sheet(item: $settingKey) { h in
            SecretSheet(
                title: remote.map { String(localized: "API key for \(harnessName(h.name)) on \($0)", comment: "Settings › Harnesses: sheet title with a daemon on another machine") }
                    ?? String(localized: "API key for \(harnessName(h.name))", comment: "Settings › Harnesses: sheet title"),
                message: remote.map { String(localized: "\(harnessName(h.name)) bills its use to this key, per token. sulky sends it to \($0) once and never shows it again.",
                                             comment: "Settings › Harnesses: sheet text with a daemon on another machine") }
                    ?? String(localized: "\(harnessName(h.name)) bills its use to this key, per token. sulky stores it in the keychain and never shows it again.",
                              comment: "Settings › Harnesses: sheet text"),
                note: whereNote,
                saveTitle: h.keyStored
                    ? LocalizedStringResource("Replace Key", comment: "Settings › Harnesses: sheet button when a key is already stored")
                    : LocalizedStringResource("Save Key", comment: "Settings › Harnesses: sheet button")) { key in
                    guard let r = await call("key:" + h.name, { try await model.client.call(SulkyMethods.harnessSetKey, HarnessKeyParams(name: h.name, key: key)) })
                    else { return refusals.removeValue(forKey: "key:" + h.name) }
                    model.replaceHarness(r)
                    return nil
                }
        }
        .sheet(item: $settingToken) { a in
            SecretSheet(
                title: String(localized: "Token for \(a.title)", comment: "Settings › Harnesses: sheet title"),
                message: remote.map { String(localized: "Push and pull requests use this token. sulky sends it to \($0) once and never shows it again.",
                                             comment: "Settings › Harnesses: sheet text with a daemon on another machine") }
                    ?? String(localized: "Push and pull requests use this token. sulky stores it in the keychain and never shows it again.",
                              comment: "Settings › Harnesses: sheet text"),
                note: whereNote,
                saveTitle: LocalizedStringResource("Save Token", comment: "Settings › Harnesses: sheet button")) { token in
                    guard let r = await call(a.key, { try await model.client.call(SulkyMethods.forgeSetToken, ForgeTokenParams(forge: a.forge, host: a.host, token: token)) })
                    else { return refusals.removeValue(forKey: a.key) }
                    forge = r
                    return nil
                }
        }
        .sheet(isPresented: $addingAccount) {
            AddAccountSheet(sentTo: remote) { params in
                let key = "forge:add"
                guard let r = await call(key, { try await model.client.call(SulkyMethods.forgeSetToken, params) })
                else { return refusals.removeValue(forKey: key) }
                forge = r
                return nil
            }
        }
        .confirmationDialog(Text("Remove the API key for \(harnessName(removingKey?.name ?? ""))?", comment: "Settings › Harnesses: confirmation"),
                            isPresented: Binding(get: { removingKey != nil }, set: { if !$0 { removingKey = nil } }), presenting: removingKey) { h in
            Button(role: .destructive) {
                Task {
                    if let r = await call("key:" + h.name, { try await model.client.call(SulkyMethods.harnessDeleteKey, HarnessKeyParams(name: h.name)) }) {
                        model.replaceHarness(r)
                    }
                }
            } label: { Text("Remove Key", comment: "Settings › Harnesses: confirmation button") }
        } message: { h in
            Text("Agents of \(harnessName(h.name)) cannot start until a new key is set.", comment: "Settings › Harnesses: confirmation text")
        }
        .confirmationDialog(Text("Sign out of \(signingOut?.title ?? "")?", comment: "Settings › Harnesses: confirmation"),
                            isPresented: Binding(get: { signingOut != nil }, set: { if !$0 { signingOut = nil } }), presenting: signingOut) { a in
            Button(role: .destructive) {
                Task {
                    if let r = await call(a.key, { try await model.client.call(SulkyMethods.forgeLogout, ForgeTokenParams(forge: a.forge, host: a.host)) }) {
                        forge = r
                    }
                }
            } label: { Text("Sign Out", comment: "Settings › Harnesses") }
        } message: { _ in
            if let host = remote {
                Text("sulky removes the token from the key store of \(host). Push and pull requests need a new one.", comment: "Settings › Harnesses: confirmation text with a daemon on another machine")
            } else {
                Text("sulky removes the token from the keychain. Push and pull requests need a new one.", comment: "Settings › Harnesses: confirmation text")
            }
        }
    }

    // MARK: Harnesses

    /// Column widths of the table.
    private enum Col {
        // “Antigravity CLI” in full.
        static let name: CGFloat = 110
        static let version: CGFloat = 100
        static let auth: CGFloat = 84
        static let ask: CGFloat = 150
    }

    private var table: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s4) {
                head(LocalizedStringResource("Harness", comment: "Settings › Harnesses: column")).frame(width: Col.name, alignment: .leading)
                head(LocalizedStringResource("Version", comment: "Settings › Harnesses: column")).frame(width: Col.version, alignment: .leading)
                head(LocalizedStringResource("Auth", comment: "Settings › Harnesses: column")).frame(width: Col.auth, alignment: .leading)
                head(LocalizedStringResource("Login / key", comment: "Settings › Harnesses: column")).frame(maxWidth: .infinity, alignment: .leading)
                head(LocalizedStringResource("Ask", comment: "Settings › Harnesses: column, how approvals are enforced")).frame(width: Col.ask, alignment: .leading)
                // Holds the place of the buttons, whose width follows the language.
                actions(nil).hidden()
            }
            .padding(.bottom, Space.s2)
            ForEach(harnesses, id: \.name) { h in
                Divider()
                row(h)
            }
            Divider()
        }
    }

    private func head(_ t: LocalizedStringResource) -> some View {
        Text(t).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
    }

    private func row(_ h: HarnessInfo) -> some View {
        HStack(alignment: .center, spacing: Space.s4) {
            Text(verbatim: harnessName(h.name)).fontWeight(.medium).lineLimit(1).frame(width: Col.name, alignment: .leading)
            version(h).lineLimit(1).frame(width: Col.version, alignment: .leading)
            auth(h).lineLimit(1).frame(width: Col.auth, alignment: .leading)
            login(h).frame(maxWidth: .infinity, alignment: .leading)
            ask(h).lineLimit(1).frame(width: Col.ask, alignment: .leading)
            // Rows without a login (Antigravity CLI) keep Update at the edge.
            ZStack(alignment: .trailing) {
                actions(nil).hidden()
                actions(h)
            }
        }
        .frame(minHeight: 38)
        // One element per harness (5-accessibility.md: rows are one
        // element); the buttons stay reachable as its actions.
        .accessibilityElement(children: .combine)
    }

    /// Log in on devbox… (a daemon on another machine) and Update.
    private func actions(_ h: HarnessInfo?) -> some View {
        HStack(spacing: Space.s2) {
            if let host = remote, RemoteLogin.validHost(sshAlias), h.map({ canLogin($0) }) ?? true {
                Button {
                    if let h { openLogin(h) }
                } label: { Text("Log in on \(host)…", comment: "Settings › Harnesses: open the harness's login in Terminal on this Mac through ssh") }
                    .fixedSize()
                    .disabled(h == nil || h?.installed == false)
                    .help(h.map { Text(verbatim: RemoteLogin.display(host: sshAlias, command: $0.loginCommand)) } ?? Text(verbatim: ""))
                    .accessibilityIdentifier("harness.login")
            }
            updateButton(h)
        }
    }

    private func updateButton(_ h: HarnessInfo?) -> some View {
        Button {
            if let h { Task { await update(h) } }
        } label: { Text("Update", comment: "Settings › Harnesses: pin a newer adapter version") }
            .disabled(h?.installed == false || updating != nil)
            .fixedSize()
    }

    @ViewBuilder private func version(_ h: HarnessInfo) -> some View {
        if !h.installed {
            HStack(spacing: 6) {
                Dot(color: Palette.red)
                Text("not installed", comment: "Settings › Harnesses")
            }
            .help(Text(verbatim: h.error))
        } else if let adapter = Self.adapterVersion(h) {
            // An npx-pinned adapter: the agent it bundles (Claude Code
            // 2.1.240) once npx installed it, the adapter's pin beneath.
            VStack(alignment: .leading, spacing: 0) {
                if !h.cliVersion.isEmpty { Text(verbatim: h.cliVersion) }
                Text("adapter \(adapter)", comment: "Settings › Harnesses: the version of an npx-pinned ACP adapter")
                    .font(h.cliVersion.isEmpty ? Font.style(.body) : Font.style(.meta))
                    .foregroundStyle(Palette.dim)
            }
        } else {
            Text(verbatim: h.version.split(separator: " ").last.map(String.init) ?? h.version)
        }
    }

    /// The pinned version of an npx adapter (“…claude-agent-acp@0.9.3” →
    /// “0.9.3”), nil for a harness that runs a binary of its own.
    static func adapterVersion(_ h: HarnessInfo) -> String? {
        guard let at = h.version.lastIndex(of: "@"), at != h.version.startIndex else { return nil }
        return String(h.version[h.version.index(after: at)...])
    }

    @ViewBuilder private func auth(_ h: HarnessInfo) -> some View {
        if h.auth == "api_key" {
            Text("API key $", comment: "Settings › Harnesses: billed per API key").foregroundStyle(Palette.money)
        } else if h.auth == "subscription" {
            Text("subscription", comment: "Settings › Harnesses: auth mode")
        } else {
            Text(verbatim: h.auth.isEmpty ? "–" : h.auth)
        }
    }

    /// A key's line with a daemon on another machine (board 802): the state,
    /// then Replace Key… and Remove Key…, wrapping where the column ends.
    private func remoteKeyLine(_ h: HarnessInfo) -> some View {
        ChipFlow(spacing: Space.s2, itemWidth: 400) {
            HStack(spacing: Space.s2) {
                Dot(color: h.keyStored ? Palette.ok : Palette.yellow)
                if h.keyStored {
                    Text("key stored · \(provider(h.keyEnv))", comment: "Settings › Harnesses: an API key is in the keychain; its provider, e.g. ANTHROPIC")
                        .help(Text(verbatim: h.keyEnv))
                } else {
                    Text("no key", comment: "Settings › Harnesses")
                }
            }
            if h.keyStored {
                Button { settingKey = h } label: { Text("Replace Key…", comment: "Settings › Harnesses: a key is stored") }.fixedSize()
                    .accessibilityIdentifier("harness.replaceKey")
                Button { removingKey = h } label: { Text("Remove Key…", comment: "Settings › Harnesses") }.fixedSize()
            } else {
                Button { settingKey = h } label: { Text("Set Key…", comment: "Settings › Harnesses") }.fixedSize()
                    .accessibilityIdentifier("harness.setKey")
            }
            if h.keyInEnv {
                Text("\(h.keyEnv) in the environment is not used", comment: "Settings › Harnesses: the API key variable is set in the daemon's environment, but sessions get only the keychain's key")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .help(Text("Agents get only the key in the keychain; \(h.keyEnv) in the daemon's environment never reaches them.",
                               comment: "Settings › Harnesses: tooltip of a key in the daemon's environment"))
            }
        }
    }

    @ViewBuilder private func login(_ h: HarnessInfo) -> some View {
        if h.auth == "api_key", remote != nil {
            remoteKeyLine(h)
        } else if h.auth == "api_key" {
            HStack(spacing: Space.s2) {
                Dot(color: h.keyStored ? Palette.ok : Palette.yellow)
                if h.keyStored {
                    // The provider, as the board names it; the whole variable in the tooltip.
                    Text("key stored · \(provider(h.keyEnv))", comment: "Settings › Harnesses: an API key is in the keychain; its provider, e.g. ANTHROPIC")
                        .lineLimit(2)
                        .help(Text(verbatim: h.keyEnv))
                    Button { settingKey = h } label: { Text("Replace Key…", comment: "Settings › Harnesses: a key is stored") }.fixedSize()
                        .accessibilityIdentifier("harness.replaceKey")
                    Button { removingKey = h } label: { Text("Remove Key…", comment: "Settings › Harnesses") }.fixedSize()
                } else {
                    Text("no key", comment: "Settings › Harnesses")
                    Button { settingKey = h } label: { Text("Set Key…", comment: "Settings › Harnesses") }.fixedSize()
                        .accessibilityIdentifier("harness.setKey")
                }
                if h.keyInEnv {
                    // sulky passes on only the keychain's key (“API keys come
                    // only from the keychain”), so the buttons stay.
                    Text("\(h.keyEnv) in the environment is not used", comment: "Settings › Harnesses: the API key variable is set in the daemon's environment, but sessions get only the keychain's key")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(2)
                        .help(Text("Agents get only the key in the keychain; \(h.keyEnv) in the daemon's environment never reaches them.",
                                   comment: "Settings › Harnesses: tooltip of a key in the daemon's environment"))
                }
            }
        } else if h.auth == "subscription", let c = checks["harness:" + h.name], h.installed {
            HStack(spacing: Space.s2) {
                if c.status == CheckStatus.ok {
                    Dot(color: Palette.ok)
                    // Where it was found: “signed in (keychain)”.
                    if h.login.hasPrefix("keychain") {
                        Text("signed in (keychain)", comment: "Settings › Harnesses: the login is a keychain item").help(Text(verbatim: h.login))
                    } else if !h.login.isEmpty {
                        Text("signed in (file)", comment: "Settings › Harnesses: the login is a file").help(Text(verbatim: h.login))
                    } else {
                        Text("signed in", comment: "Settings › Harnesses: a subscription login was found")
                    }
                    // Whose login it is: Codex's is a ChatGPT login; a harness named
                    // after its provider (Claude Code's Claude login) says nothing more.
                    if let provider = Self.loginProvider(h) {
                        Text(verbatim: "· " + provider).font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                } else if remote != nil {
                    // Log in on devbox… sits beside it.
                    Dot(color: Palette.red)
                    Text("not signed in", comment: "Settings › Harnesses: a subscription harness without a login on the daemon's machine").help(Text(verbatim: c.fix))
                } else {
                    Dot(color: Palette.yellow)
                    Text("no login found", comment: "Settings › Harnesses").help(Text(verbatim: c.fix))
                }
            }
        } else {
            Text(verbatim: "–").foregroundStyle(Palette.faint)
        }
    }

    /// The table's foot: where keys live; with Codex or
    /// Antigravity CLI on a subscription how they sign in and where their
    /// plan windows come from.
    /// With a daemon on another machine (`remoteHost`, board 802) the foot
    /// says where its keys live (`place`, from `system.check`'s `key_store`),
    /// that they never are on this Mac, and – with an ssh alias to log in
    /// through – what Log in on devbox… runs.
    static func foot(_ harnesses: [HarnessInfo], remoteHost: String? = nil, place: KeyPlace? = nil, home: String? = nil,
                     sshAlias: String = "") -> String {
        if let host = remoteHost { return remoteFoot(harnesses, host: host, place: place, home: home, sshAlias: sshAlias) }
        func listed(_ name: String) -> Bool { harnesses.contains { $0.name == name && $0.auth == "subscription" } }
        var parts = [listed("codex")
            ? String(localized: "API keys live only in the keychain of the Mac the daemon runs on. An agent on a subscription never receives ANTHROPIC_API_KEY. Codex signs in with ChatGPT (~/.codex/auth.json); the daemon reads its plan limits from Codex.",
                     comment: "Settings › Harnesses: foot of the table when Codex is listed")
            : String(localized: "API keys live only in the keychain of the Mac the daemon runs on. An agent on a subscription never receives ANTHROPIC_API_KEY.",
                     comment: "Settings › Harnesses: foot of the table")]
        if listed("antigravity") {
            parts.append(String(localized: "Antigravity CLI signs in with Google; plan windows from agy usage, polled (a week per model group, no tokens spent).",
                                comment: "Settings › Harnesses: foot of the table when Antigravity CLI is listed, after the sentences about keys and Codex"))
        }
        return parts.joined(separator: " ")
    }

    /// The foot with a daemon on another machine.
    private static func remoteFoot(_ harnesses: [HarnessInfo], host: String, place: KeyPlace?, home: String?, sshAlias: String) -> String {
        var parts: [String]
        switch place {
        case .systemdCreds:
            parts = [String(localized: "Keys: stored in \(host)'s encrypted key store (systemd-creds), never on this Mac and never shown again.",
                            comment: "Settings › Harnesses: foot with a daemon on another machine, keys in systemd-creds")]
        case .file(let path):
            parts = [String(localized: "Keys: stored in \(host)'s file key store, \(KeyPlace.shortPath(path, home: home)), readable by your user, never on this Mac and never shown again.",
                            comment: "Settings › Harnesses: foot with a daemon on another machine, keys in a 0600 file; the folder")]
        case .keychain:
            parts = [String(localized: "Keys: stored in \(host)'s keychain, never on this Mac and never shown again.",
                            comment: "Settings › Harnesses: foot with a daemon on another machine, keys in its keychain")]
        case .unusable(let error):
            parts = [String(localized: "Keys: \(host)'s key store cannot be used: \(error)",
                            comment: "Settings › Harnesses: foot with a daemon on another machine whose key store does not work; the daemon's reason")]
        case .other, nil:
            parts = [String(localized: "Keys: stored in \(host)'s key store, never on this Mac and never shown again.",
                            comment: "Settings › Harnesses: foot with a daemon on another machine, key store unknown")]
        }
        parts.append(String(localized: "An agent on a subscription never receives ANTHROPIC_API_KEY.", comment: "Settings › Harnesses: foot of the table"))
        // The example: Codex's login when listed, else the first harness with one.
        let withLogin = harnesses.filter { RemoteLogin.canLogin(command: $0.loginCommand, host: sshAlias) }
        if let example = withLogin.first(where: { $0.name == "codex" }) ?? withLogin.first {
            parts.append(String(localized: "Log in on \(host)… opens Terminal on this Mac with ssh -t \(sshAlias) and the harness's own login command, e.g. \(RemoteLogin.display(host: sshAlias, command: example.loginCommand)).",
                                comment: "Settings › Harnesses: foot with a daemon on another machine: what Log in does; the ssh alias; an example line"))
        }
        return parts.joined(separator: " ")
    }

    /// The note under a key's field with a daemon on another machine: where
    /// it lands, in the board's words (802); a file store the daemon took
    /// because the setting is auto says who else uses it.
    static func keyNote(_ info: KeyStoreInfo?, host: String, home: String?) -> String {
        switch KeyPlace.of(info) {
        case .systemdCreds:
            return String(localized: "Stored in \(host)'s encrypted key store (systemd-creds).", comment: "Settings › Harnesses: sheet note, keys in systemd-creds on the daemon's machine")
        case .file(let path):
            let base = String(localized: "Stored in \(host)'s file key store, \(KeyPlace.shortPath(path, home: home)), readable by your user.",
                              comment: "Settings › Harnesses: sheet note, keys in a 0600 file on the daemon's machine; the folder")
            guard info?.setting == KeyStoreKind.auto else { return base }
            return base + " " + String(localized: "A host without systemd-creds 256 or newer uses it.",
                                       comment: "Settings › Harnesses: sheet note, after the file store's, when the setting is auto")
        case .keychain:
            return String(localized: "Stored in \(host)'s keychain.", comment: "Settings › Harnesses: sheet note, keys in the keychain of the daemon's machine")
        case .unusable(let error):
            return String(localized: "\(host)'s key store cannot be used: \(error)", comment: "Settings › Harnesses: sheet note, the daemon's key store does not work; its reason")
        case .other, nil:
            return String(localized: "Stored in \(host)'s key store.", comment: "Settings › Harnesses: sheet note, key store of the daemon's machine unknown")
        }
    }

    /// The daemon's host as the titles name it while it is another machine
    /// (the ssh alias while its own name is not known yet); nil for a daemon
    /// on this Mac.
    private var remote: String? {
        model.remoteHost ?? (model.settings.tunnel ? model.settings.sshHost : nil)
    }

    /// The ssh alias Log in on devbox… goes to.
    private var sshAlias: String { model.settings.sshHost }

    private func canLogin(_ h: HarnessInfo) -> Bool {
        RemoteLogin.canLogin(command: h.loginCommand, host: sshAlias)
    }

    private func openLogin(_ h: HarnessInfo) {
        DaemonService.openRemoteLogin(host: sshAlias, command: h.loginCommand)
    }

    @ViewBuilder private var footView: some View {
        let text = Self.foot(harnesses, remoteHost: remote, place: KeyPlace.of(keyStore), home: model.remoteHome, sshAlias: sshAlias)
        if remote != nil {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "lock").font(.style(.meta)).accessibilityHidden(true)
                Text(verbatim: text)
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        } else {
            Text(verbatim: text)
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        }
    }

    /// The provider of a subscription login (`HarnessInfo.login_provider`),
    /// unless the harness's name already says it (“Claude Code”).
    static func loginProvider(_ h: HarnessInfo) -> String? {
        let p = h.loginProvider.trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty, !harnessName(h.name).localizedCaseInsensitiveContains(p) else { return nil }
        return p
    }

    private func provider(_ env: String) -> String {
        env.hasSuffix("_API_KEY") ? String(env.dropLast(8)) : env
    }

    /// “mode default”, or the environment variables that make it ask.
    @ViewBuilder private func ask(_ h: HarnessInfo) -> some View {
        if h.ask.hasPrefix("env ") {
            Text(verbatim: String(h.ask.dropFirst(4))).font(.style(.code))
        } else if h.ask.hasPrefix("mode ") {
            Text("mode \(String(h.ask.dropFirst(5)))", comment: "Settings › Harnesses: “ask” is applied through this mode")
        } else {
            Text(verbatim: h.ask.isEmpty ? "–" : h.ask)
        }
    }

    // MARK: Accounts

    /// One row per forge account: GitHub, then each GitLab and
    /// Forgejo host. A token from the daemon's environment has no buttons.
    private func accounts(_ f: ForgeStatusResult) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Accounts", comment: "Settings › Harnesses: section").fontWeight(.medium)
                Spacer()
                // A GitLab or Forgejo host with its token.
                Button { addingAccount = true } label: { Text("Add Account…", comment: "Settings › Harnesses: add a forge account") }
                    .accessibilityIdentifier("harness.addAccount")
                    .disabled(!staged && !model.isOnline)
            }
            .padding(.top, Space.s4).padding(.bottom, Space.s2)
            ForEach(Self.accountList(f), id: \.ref.id) { a in
                accountRow(a)
                Divider()
            }
            Text("Push and pull requests use these tokens. A token from the daemon's environment (GH_TOKEN, GITLAB_TOKEN, FORGEJO_TOKEN) or, for GitHub, from the GitHub CLI's login (gh auth token) shows “from …” and cannot be changed here.",
                 comment: "Settings › Harnesses: foot of Accounts")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                .padding(.top, Space.s3)
        }
    }

    private func accountRow(_ a: ForgeAccount) -> some View {
        let ref = a.ref
        let signedIn = !a.user.isEmpty
        let hasToken = !a.tokenSource.isEmpty
        return HStack(spacing: Space.s2) {
            Text(verbatim: ref.name).fontWeight(.medium).frame(width: 110, alignment: .leading)
            // Without a token the daemon says how to add one: not an error.
            Dot(color: signedIn ? Palette.ok : (hasToken && !a.error.isEmpty ? Palette.red : Palette.faint), hollow: !signedIn && !hasToken)
            if signedIn {
                Text("signed in as \(a.user)", comment: "Settings › Harnesses: the forge account")
            } else if hasToken, !a.error.isEmpty {
                Text(verbatim: a.error).lineLimit(2)
            } else {
                Text("not signed in", comment: "Settings › Harnesses: no forge token")
                    .help(Text(verbatim: a.error))
            }
            Group {
                if !a.host.isEmpty { Text(verbatim: "· " + a.host) }
                source(a.tokenSource)
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Spacer()
            if a.tokenSource == "keychain" {
                Button { signingOut = ref } label: { Text("Sign Out", comment: "Settings › Harnesses") }
            } else if !hasToken {
                Button { settingToken = ref } label: { Text("Set Token…", comment: "Settings › Harnesses") }
                    .accessibilityIdentifier("harness.setToken")
            }
        }
        .frame(minHeight: 38)
        .accessibilityElement(children: .combine)
        // Spelled out: the combined row's own label can come back empty.
        .accessibilityLabel(Text(verbatim: accountWords(a)))
        .accessibilityIdentifier("harness.account." + ref.id)
    }

    private func accountWords(_ a: ForgeAccount) -> String {
        var parts = [a.ref.name]
        if !a.user.isEmpty {
            parts.append(String(localized: "signed in as \(a.user)", comment: "Settings › Harnesses: the forge account"))
        } else if !a.tokenSource.isEmpty, !a.error.isEmpty {
            parts.append(a.error)
        } else {
            parts.append(String(localized: "not signed in", comment: "Settings › Harnesses: no forge token"))
        }
        if !a.host.isEmpty { parts.append(a.host) }
        switch a.tokenSource {
        case "": break
        case "keychain":
            parts.append(remote != nil
                ? String(localized: "· token in the key store", comment: "Settings › Harnesses: where the forge token comes from, with a daemon on another machine")
                : String(localized: "· token in the keychain", comment: "Settings › Harnesses: where the forge token comes from"))
        case "gh": parts.append(String(localized: "· from the GitHub CLI", comment: "Settings › Harnesses: the GitHub token comes from the GitHub CLI's login (gh auth token)"))
        default: parts.append(String(localized: "· from \(a.tokenSource)", comment: "Settings › Harnesses: the forge token comes from this environment variable"))
        }
        return parts.joined(separator: " ")
    }

    @ViewBuilder private func source(_ tokenSource: String) -> some View {
        switch tokenSource {
        case "": EmptyView()
        case "keychain":
            if remote != nil {
                Text("· token in the key store", comment: "Settings › Harnesses: where the forge token comes from, with a daemon on another machine")
            } else {
                Text("· token in the keychain", comment: "Settings › Harnesses: where the forge token comes from")
            }
        case "gh": Text("· from the GitHub CLI", comment: "Settings › Harnesses: the GitHub token comes from the GitHub CLI's login (gh auth token)")
        default: Text("· from \(tokenSource)", comment: "Settings › Harnesses: the forge token comes from this environment variable")
        }
    }

    /// The daemon's forge accounts; an older daemon reports GitHub only, in
    /// the top-level fields.
    static func accountList(_ f: ForgeStatusResult) -> [ForgeAccount] {
        if !f.forges.isEmpty { return f.forges }
        return [ForgeAccount(forge: f.name.isEmpty ? "github" : f.name, apiUrl: f.apiUrl, hosts: f.hosts, tokenSource: f.tokenSource, user: f.user, error: f.error)]
    }

    private var whereNote: String {
        if let host = remote { return Self.keyNote(keyStore, host: host, home: model.remoteHome) }
        return !model.filesAreLocal
            ? String(localized: "An external daemon is connected: the key goes to the keychain of the machine it runs on.", comment: "Settings › Harnesses: sheet note")
            : String(localized: "The daemon runs on this Mac. With an external daemon the key goes to that machine's keychain.", comment: "Settings › Harnesses: sheet note")
    }

    // MARK: Calls

    private func load() async {
        if staged { return }
        refusals["harness.list"] = await model.refreshHarnesses()
        if let c = try? await model.client.call(SulkyMethods.systemCheck, SystemCheckParams()) {
            checks = Dictionary(c.items.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            keyStore = c.keyStore
        }
        forge = try? await model.client.call(SulkyMethods.forgeStatus, ForgeStatusParams())
    }

    /// A call whose refusal shows under the table (and in a sheet, which
    /// gets it back).
    private func call<R>(_ key: String, _ f: () async throws -> R) async -> R? {
        do {
            let r = try await f()
            refusals[key] = nil
            return r
        } catch {
            refusals[key] = SulkyError(error).description
            return nil
        }
    }

    private func update(_ h: HarnessInfo) async {
        updating = h.name
        defer { updating = nil }
        guard let r = await call("update:" + h.name, { try await model.client.call(SulkyMethods.harnessUpdate, HarnessUpdateParams(name: h.name)) }) else { return }
        if !r.note.isEmpty {
            updates[h.name] = r.note
        } else if r.from == r.to {
            updates[h.name] = String(localized: "\(r.to) is the latest", comment: "Settings › Harnesses: update result")
        } else {
            updates[h.name] = String(localized: "\(r.from) → \(r.to), written to config.toml", comment: "Settings › Harnesses: update result")
        }
        await model.refreshHarnesses()
    }
}

/// Add Account…: a GitLab or Forgejo host and its token.
/// `forge.set_token` stores the token in the daemon's keychain and adds a
/// host the config does not list yet to `[forge.<kind>] hosts`; GitHub
/// has its own row (Set Token…).
struct AddAccountForm: Equatable {
    var forge = ForgeType.gitlab
    var host = ""
    var token = ""

    static let forges = [ForgeType.gitlab, ForgeType.forgejo]

    /// The host as the daemon keys it: lowercase, without a scheme or a
    /// path when a URL was pasted.
    var hostName: String {
        let h = host.trimmingCharacters(in: .whitespacesAndNewlines)
        if h.contains("://"), let u = URL(string: h)?.host() { return u.lowercased() }
        return (h.split(separator: "/").first.map(String.init) ?? h).lowercased()
    }

    var canAdd: Bool { !hostName.isEmpty && !token.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var params: ForgeTokenParams {
        ForgeTokenParams(forge: forge, host: hostName, token: token.trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// The host field's example per forge.
    var hostPrompt: String { forge == ForgeType.forgejo ? "codeberg.org" : "gitlab.example.com" }
}

/// The sheet of Add Account…: Forge, Host and Token as a form,
/// the note that a new host goes into config.toml. The refusal of the
/// daemon stays in the sheet.
struct AddAccountSheet: View {
    /// The daemon's host while it is another machine: the token goes to its
    /// key store, not to a keychain here.
    var sentTo: String?
    let add: (ForgeTokenParams) async -> String?
    @Environment(\.dismiss) private var dismiss
    @State private var form = AddAccountForm()
    @State private var refusal: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text("Add Account", comment: "Settings › Harnesses: sheet title").font(.style(.title))
            Text(verbatim: sentTo.map { String(localized: "Push and pull requests on this host use the token. sulky sends it to \($0) once and never shows it again.",
                                                comment: "Settings › Harnesses: Add Account sheet text with a daemon on another machine") }
                    ?? String(localized: "Push and pull requests on this host use the token. sulky stores it in the keychain and never shows it again.",
                              comment: "Settings › Harnesses: Add Account sheet text"))
                .foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            Form {
                Picker(selection: $form.forge) {
                    ForEach(AddAccountForm.forges, id: \.self) { f in Text(verbatim: ForgeRef(forge: f, host: "").name).tag(f) }
                } label: { Text("Forge", comment: "Settings › Harnesses: Add Account field") }
                    .accessibilityIdentifier("addAccount.forge")
                TextField(text: $form.host, prompt: Text(verbatim: form.hostPrompt)) { Text("Host", comment: "Settings › Harnesses: Add Account field") }
                    .font(.style(.code))
                    .accessibilityIdentifier("addAccount.host")
                SecureField(text: $form.token) { Text("Token", comment: "Settings › Harnesses: Add Account field") }
                    .font(.style(.code))
                    .accessibilityIdentifier("addAccount.token")
                    .onSubmit { Task { await submit() } }
            }
            .formStyle(.columns)
            .textFieldStyle(.roundedBorder)
            Text("A new host goes into config.toml with its token; GitHub has its own row.", comment: "Settings › Harnesses: Add Account sheet note")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            if let refusal { RefusalList(refusals: ["": refusal]) }
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { Task { await submit() } } label: { Text("Add Account", comment: "Settings › Harnesses: Add Account sheet button") }
                    .keyboardShortcut(.defaultAction)
                    .accessibilityIdentifier("addAccount.add")
                    .disabled(!form.canAdd || busy)
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 440)
    }

    private func submit() async {
        guard form.canAdd, !busy else { return }
        busy = true
        defer { busy = false }
        if let r = await add(form.params) {
            refusal = r
        } else {
            form.token = ""
            dismiss()
        }
    }
}

extension HarnessInfo: @retroactive Identifiable {
    public var id: String { name }
}

/// A forge account as Set Token… and Sign Out name it: forge and host.
struct ForgeRef: Identifiable, Hashable {
    let forge: String
    let host: String
    var id: String { forge + "/" + host }
    /// The refusal's key under the table.
    var key: String { "forge:" + id }
    var name: String {
        switch forge {
        case "github": "GitHub"
        case "gitlab": "GitLab"
        case "forgejo": "Forgejo"
        default: forge
        }
    }
    /// “GitLab (gitlab.example.com)” where the host tells accounts apart.
    var title: String { host.isEmpty ? name : "\(name) (\(host))" }
}

extension ForgeAccount {
    var ref: ForgeRef { ForgeRef(forge: forge, host: host) }
}
