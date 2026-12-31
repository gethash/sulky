import SulkyKit
import SwiftUI

/// Settings › Notifications with a daemon on another machine (board 804):
/// ntfy is the way to reach the person while the app is closed, so the
/// section is where such a host starts. The server (ntfy.sh unless named),
/// a generated topic with Regenerate and Copy, the token of a private
/// server (it goes to the host's key store and never comes back), Send Test
/// with what happened beside it, and a QR code of the topic's URL for the
/// ntfy app. The URL is written through `config.set_notify` `ntfy_url`, the
/// topic being the last segment of its path.
struct NtfyPhoneSettings: View {
    /// The daemon's host as the titles name it (“devbox”).
    let host: String
    /// `config.notify`'s answer; nil until it arrived.
    let config: NotifyConfig?
    /// Writes a patch and hands the new config to the owner.
    let apply: (NotifyPatch) async -> Void
    /// Send Test through the ntfy sender.
    let test: () async -> NotifyTestResult?

    @State private var server = ""
    @State private var token = ""
    @State private var outcome: NtfyTestOutcome?
    @State private var testing = false
    @State private var asking = false
    @State private var copied = false
    /// The topic URL's QR code, made once per URL: the owner builds this
    /// view anew when the URL changes.
    private let modules: [[Bool]]?
    @FocusState private var focus: Field?

    private enum Field { case server, token }

    init(host: String, config: NotifyConfig?, outcome: NtfyTestOutcome? = nil,
         apply: @escaping (NotifyPatch) async -> Void, test: @escaping () async -> NotifyTestResult?) {
        self.host = host
        self.config = config
        self.apply = apply
        self.test = test
        let s = NtfySetup(url: config?.ntfyUrl ?? "")
        _server = State(initialValue: s.server)
        _token = State(initialValue: NtfyToken.shown(isSet: config?.ntfyTokenSet == true))
        _outcome = State(initialValue: outcome)
        modules = s.url.flatMap { QRMatrix.modules(for: $0) }
    }

    private var tokenSet: Bool { config?.ntfyTokenSet == true }
    /// The server as typed, the topic the daemon has.
    private var setup: NtfySetup { NtfySetup(server: server, topic: NtfySetup(url: config?.ntfyUrl ?? "").topic) }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            HStack(spacing: Space.s2) {
                Text("ntfy", comment: "Settings › Notifications: the phone service").fontWeight(.medium)
                Text("reaches you while sulky is closed or this Mac sleeps – \(host) sends it itself", comment: "Settings › Notifications: what ntfy is for with a daemon on another machine")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            // Beside the fields where the value column is wide enough, as
            // board 804 draws it; under them in a narrower window, so the
            // fields keep their width instead of collapsing.
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .top, spacing: 24) {
                    fields
                    qr
                }
                VStack(alignment: .leading, spacing: Space.s3) {
                    fields
                    qr
                }
            }
        }
        .confirmationDialog(Text("Generate a new topic?", comment: "Settings › Notifications: confirmation"), isPresented: $asking) {
            Button(role: .destructive) { generate() } label: { Text("Regenerate", comment: "Settings › Notifications: confirmation button") }
        } message: {
            Text("Anyone who knows the topic can read what \(host) sends. The phone must scan the new code; the old topic stops reaching it.",
                 comment: "Settings › Notifications: confirmation text")
        }
        // The owner builds this view anew when the URL changes (`.id`): the
        // server field and the code start from it. A token set or removed
        // elsewhere shows as dots or nothing.
        .onChange(of: config?.ntfyTokenSet) { _, _ in
            if focus != .token { token = NtfyToken.shown(isSet: tokenSet) }
        }
        .onChange(of: focus) { old, new in
            if old == .token, new != .token { commitToken(submitted: false) }
            if old == .server, new != .server { commitServer() }
            // A set token shows dots; typing a new one starts from an empty field.
            if new == .token, token == NtfyToken.dots { token = "" }
        }
    }

    @ViewBuilder private var qr: some View {
        if let url = NtfySetup(url: config?.ntfyUrl ?? "").url, let modules {
            VStack(spacing: Space.s2) {
                QRCode(modules: modules)
                    .accessibilityLabel(Text("QR code of \(url)", comment: "Settings › Notifications: VoiceOver for the ntfy topic's QR code"))
                Text("Scan with the ntfy app to subscribe", comment: "Settings › Notifications: under the ntfy topic's QR code")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(width: 150)
        }
    }

    // MARK: Fields

    private var fields: some View {
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 9) {
            GridRow {
                label("Server")
                VStack(alignment: .leading, spacing: 3) {
                    TextField(text: $server, prompt: Text(verbatim: NtfySetup.defaultServer)) { Text("Server", comment: "Settings › Notifications: ntfy field") }
                        .labelsHidden().textFieldStyle(.roundedBorder).font(.style(.code))
                        .frame(width: 260)
                        .focused($focus, equals: .server)
                        .onSubmit { commitServer() }
                        .accessibilityIdentifier("ntfy.server")
                    Text("default · or your own", comment: "Settings › Notifications: the ntfy server field's hint").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
            }
            GridRow {
                label("Topic")
                topic
            }
            GridRow {
                label("Token")
                VStack(alignment: .leading, spacing: 3) {
                    SecureField(text: $token, prompt: Text("optional · for a private server", comment: "Settings › Notifications: the ntfy token field's prompt")) { Text("Token", comment: "Settings › Notifications: ntfy field") }
                        .labelsHidden().textFieldStyle(.roundedBorder).font(.style(.code))
                        .frame(width: 260)
                        .focused($focus, equals: .token)
                        .onSubmit { commitToken(submitted: true) }
                        .help(Text("Empty and ↩ removes the token", comment: "Settings › Notifications: tooltip of the ntfy token field"))
                        .accessibilityIdentifier("ntfy.token")
                    Text("stored in \(host)'s key store", comment: "Settings › Notifications: where the ntfy token goes").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
            }
            GridRow {
                label("Test")
                HStack(spacing: Space.s2) {
                    Button { Task { await sendTest() } } label: { Text("Send Test", comment: "Settings › Notifications") }
                        .controlSize(.small)
                        .disabled(setup.url == nil || testing)
                        .accessibilityIdentifier("ntfy.test")
                    result
                }
            }
            GridRow {
                Color.clear.gridCellUnsizedAxes([.horizontal, .vertical])
                NoteToggle(isOn: Binding(get: { config?.ntfyDetails ?? false }, set: { v in Task { await apply(NotifyPatch(ntfyDetails: v)) } }),
                           title: Text("Include agent text and commands", comment: "Settings › Notifications"),
                           note: Text("– the topic may be on someone else's server", comment: "Settings › Notifications"))
            }
        }
    }

    private func label(_ key: LocalizedStringResource) -> some View {
        Text(key).foregroundStyle(Palette.dim).lineLimit(1).gridColumnAlignment(.trailing)
    }

    @ViewBuilder private var topic: some View {
        HStack(spacing: Space.s2) {
            if setup.topic.isEmpty {
                Text("none yet", comment: "Settings › Notifications: no ntfy topic generated").foregroundStyle(Palette.dim)
                Button { generate() } label: { Text("Generate", comment: "Settings › Notifications: make the ntfy topic") }
                    .controlSize(.small)
                    .disabled(setup.serverURL == nil)
                    .accessibilityIdentifier("ntfy.generate")
            } else {
                // The topic whole on its line, its buttons under it: beside it
                // they would be squeezed to empty capsules in the value column.
                VStack(alignment: .leading, spacing: 3) {
                    Text(verbatim: setup.topic).font(.style(.code)).textSelection(.enabled).fixedSize()
                    HStack(spacing: Space.s2) {
                        Button { asking = true } label: { Text("Regenerate", comment: "Settings › Notifications: a new ntfy topic, after asking") }
                            .controlSize(.small)
                            .accessibilityIdentifier("ntfy.regenerate")
                        Button { copyURL() } label: { Text(copied ? "Copied" : "Copy", comment: "Settings › Notifications: copy the ntfy topic's URL") }
                            .controlSize(.small)
                            .help(Text("Copies the topic's URL", comment: "Settings › Notifications: tooltip of Copy"))
                            .accessibilityIdentifier("ntfy.copy")
                    }
                    .fixedSize()
                }
            }
        }
    }

    @ViewBuilder private var result: some View {
        if testing {
            Text("sending…", comment: "Settings › Notifications: Send Test is running").font(.style(.meta)).foregroundStyle(Palette.dim)
        } else if let outcome {
            HStack(spacing: Space.s2) {
                Dot(color: color(outcome))
                Text(verbatim: Self.words(outcome, serverHost: setup.host, daemonHost: host))
            }
            .accessibilityElement(children: .combine)
        }
    }

    private func color(_ o: NtfyTestOutcome) -> Color {
        switch o {
        case .sent: Palette.ok
        case .notSet: Palette.faint
        case .answered, .unreachable, .failed: Palette.red
        }
    }

    /// What Send Test answered, in the board's words (804): “sent”,
    /// “ntfy.sh answered 401 – add a token”, “devbox cannot reach ntfy.sh”.
    static func words(_ o: NtfyTestOutcome, serverHost: String, daemonHost: String) -> String {
        switch o {
        case .sent:
            return String(localized: "sent – it should be on your phone", comment: "Settings › Notifications: Send Test went out")
        case .notSet:
            return String(localized: "no topic yet – generate one first", comment: "Settings › Notifications: Send Test without an ntfy topic")
        case .answered(let status, .add):
            return String(localized: "\(serverHost) answered \(status) – add a token", comment: "Settings › Notifications: Send Test, the server wants a token")
        case .answered(let status, .check):
            return String(localized: "\(serverHost) answered \(status) – check the token", comment: "Settings › Notifications: Send Test, the server refused the token")
        case .answered(let status, .none):
            return String(localized: "\(serverHost) answered \(status)", comment: "Settings › Notifications: Send Test, the server's status")
        case .unreachable:
            return String(localized: "\(daemonHost) cannot reach \(serverHost)", comment: "Settings › Notifications: Send Test, the daemon's machine cannot connect to the ntfy server")
        case .failed(let detail):
            return detail
        }
    }

    // MARK: Actions

    private func generate() {
        let next = NtfySetup(server: server, topic: NtfyTopic.generate())
        guard let url = next.url else { return }
        outcome = nil
        Task { await apply(NotifyPatch(ntfyUrl: url)) }
    }

    /// The server field: written with the topic the daemon has; before
    /// there is one, kept for Generate.
    private func commitServer() {
        guard !setup.topic.isEmpty, let url = setup.url, url != NtfySetup(url: config?.ntfyUrl ?? "").url else { return }
        outcome = nil
        Task { await apply(NotifyPatch(ntfyUrl: url)) }
    }

    private func commitToken(submitted: Bool) {
        let isSet = tokenSet
        switch NtfyToken.commit(text: token, isSet: isSet, submitted: submitted) {
        case .none:
            token = NtfyToken.shown(isSet: isSet)
        case .set(let t):
            Task {
                await apply(NotifyPatch(ntfyToken: t))
                token = NtfyToken.shown(isSet: tokenSet)
            }
        case .remove:
            Task {
                await apply(NotifyPatch(ntfyToken: ""))
                token = NtfyToken.shown(isSet: tokenSet)
            }
        }
    }

    private func copyURL() {
        guard let url = NtfySetup(url: config?.ntfyUrl ?? "").url else { return }
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(url, forType: .string)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            copied = false
        }
    }

    private func sendTest() async {
        testing = true
        defer { testing = false }
        // What is typed counts: the test goes through what the daemon has.
        if focus == .token || (token != NtfyToken.dots && !token.isEmpty) { commitToken(submitted: false) }
        if focus == .server { commitServer() }
        guard let r = await test() else { return }
        outcome = NtfyTestOutcome.of(r, tokenSet: tokenSet)
    }
}

/// A QR code drawn module by module on pixel boundaries (board 804):
/// black on white whatever the appearance, so a phone's camera reads it.
struct QRCode: View {
    let modules: [[Bool]]
    /// The code's side in points, without the white margin.
    var side: CGFloat = 126
    private static let margin: CGFloat = 8
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let n = modules.count
        let scale = max(displayScale, 1)
        Canvas { context, size in
            guard n > 0 else { return }
            // Whole device pixels per module, so no module is blurred.
            let pixels = max(1, (min(size.width, size.height) * scale / CGFloat(n)).rounded(.down))
            let module = pixels / scale
            let total = module * CGFloat(n)
            let x0 = ((size.width - total) * scale / 2).rounded() / scale
            let y0 = ((size.height - total) * scale / 2).rounded() / scale
            var path = Path()
            for (y, row) in modules.enumerated() {
                for (x, dark) in row.enumerated() where dark {
                    path.addRect(CGRect(x: x0 + CGFloat(x) * module, y: y0 + CGFloat(y) * module, width: module, height: module))
                }
            }
            context.fill(path, with: .color(.black), style: FillStyle(antialiased: false))
        }
        .frame(width: side, height: side)
        .padding(Self.margin)
        .background(Color.white, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay { RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Palette.lineStrong, lineWidth: 0.5) }
        .accessibilityElement(children: .ignore)
    }
}
