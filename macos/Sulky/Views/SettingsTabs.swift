import AppKit
import Carbon.HIToolbox
import SulkyKit
import SwiftUI

/// The flat form every Settings tab shares: labels
/// right-aligned in one column, the controls beside them, no boxes.
/// The pane is as tall as its content plus the margins (22 pt above and
/// below), up to `maxHeight`, where it scrolls: the
/// window follows the tab, never a height copied from a board.
struct SettingsForm<Content: View>: View {
    /// The pane's own margins: 40 pt at the sides, 22 above and below.
    static var inset: CGFloat { 40 }
    static var margin: CGFloat { 22 }
    /// The pane's height before it measured its content.
    private static var first: CGFloat { 120 }

    var maxHeight: CGFloat = 640
    @ViewBuilder let content: () -> Content
    @State private var contentHeight: CGFloat = 0
    @State private var width: CGFloat = 0
    @State private var labelWidth: CGFloat = 0

    private var fitted: CGFloat { contentHeight > 0 ? min(contentHeight, maxHeight) : Self.first }

    var body: some View {
        ScrollView {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 12) {
                content()
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, Self.inset)
            .padding(.vertical, Self.margin)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
            .onPreferenceChange(FormLabelWidth.self) { labelWidth = $0 }
        }
        // The fields that reach the trailing margin take what the labels leave.
        .environment(\.formValueWidth, width > 0 && labelWidth > 0 ? max(0, width - 2 * Self.inset - labelWidth - Space.s4) : nil)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .scrollBounceBehavior(.basedOnSize)
        .font(.style(.body))
        .foregroundStyle(Palette.ink)
        .frame(minHeight: fitted, maxHeight: fitted, alignment: .top)
        .background(Palette.window)
    }
}

/// A checkbox with a dim note after its title (`mx-chk` on the boards).
struct NoteToggle: View {
    @Binding var isOn: Bool
    let title: Text
    var note: Text?

    var body: some View {
        Toggle(isOn: $isOn) {
            HStack(spacing: 6) {
                title
                if let note { note.font(.style(.meta)).foregroundStyle(Palette.dim) }
            }
        }
        .toggleStyle(.checkbox)
    }
}

/// Settings › Daemon: the bundled daemon – what started it,
/// PATH, the stalled threshold, ports, log, the CLI link, unregister – or
/// an external one, on this Mac or over SSH.
struct DaemonSettings: View {
    @Environment(AppModel.self) private var model
    @State private var check: SystemCheckResult?
    @State private var path: ConfigPathResult?
    @State private var daemon: DaemonConfig?
    @State private var shellPath: String?
    @State private var showCheck = false
    @State private var confirmUnregister = false
    @State private var linked = DaemonService.cliLinked
    @State private var host = ""
    @State private var socket = ""
    private var staged = false
    /// The gallery's answer of the push check (board 805).
    private var stagedHostCredentials: HostRows.Credentials?

    init() {}

    /// The gallery's tab: the check and the PATH given instead of asked.
    init(staged check: SystemCheckResult, path: ConfigPathResult, daemon: DaemonConfig? = nil, hostCredentials: HostRows.Credentials? = nil) {
        _check = State(initialValue: check)
        _path = State(initialValue: path)
        _daemon = State(initialValue: daemon)
        staged = true
        stagedHostCredentials = hostCredentials
    }

    var body: some View {
        @Bindable var settings = model.settings
        SettingsForm {
            GridRow {
                FormLabel(LocalizedStringResource("Daemon", comment: "Settings › Daemon"))
                // One choice, one checkbox: off is the bundled
                // daemon, named above it; on connects to another one.
                VStack(alignment: .leading, spacing: 8) {
                    if !settings.useExternalDaemon {
                        HStack(spacing: 6) {
                            Text("Bundled, started by sulky.app", comment: "Settings › Daemon")
                            Text(verbatim: bundledNote).font(.style(.meta)).foregroundStyle(Palette.dim)
                        }
                    }
                    NoteToggle(isOn: Binding(get: { settings.useExternalDaemon }, set: { v in choose(external: v) }),
                               title: Text("Use an external daemon", comment: "Settings › Daemon: the one checkbox"),
                               note: settings.useExternalDaemon && !settings.sshHost.isEmpty
                                   ? Text("over SSH", comment: "Settings › Daemon: note beside “Use an external daemon”")
                                   : Text("only connect, manage nothing", comment: "Settings › Daemon: note beside “Use an external daemon”"))
                }
            }
            if settings.useExternalDaemon { external } else { bundled }
        }
        .sheet(isPresented: $showCheck) { checkSheet }
        .confirmationDialog(Text("Unregister the daemon?", comment: "Settings › Daemon"), isPresented: $confirmUnregister) {
            Button(role: .destructive) {
                Task {
                    do {
                        try await DaemonService.unregister()
                        model.show(ok: true, String(localized: "unregistered the daemon – agents keep running in their shims until stopped", comment: "Settings › Daemon"))
                    } catch {
                        model.show(ok: false, error.localizedDescription)
                    }
                }
            } label: { Text("Unregister Daemon", comment: "Settings › Daemon") }
        } message: {
            Text("sulky stops starting its daemon at login. Running agents keep running in their shims until they are stopped.", comment: "Settings › Daemon")
        }
        .task {
            host = settings.externalSSHHost
            socket = settings.sshHost.isEmpty ? settings.externalSocketPath : settings.externalRemoteSocket
            guard !staged else { return }
            await load()
        }
    }

    private var bundledNote: String {
        [DaemonService.label, model.version.map { $0.daemon }, model.version.map { "API \($0.api)" }]
            .compactMap { $0 }.joined(separator: " · ")
    }

    @ViewBuilder private var bundled: some View {
        GridRow {
            FormLabel(LocalizedStringResource("PATH", comment: "Settings › Daemon"))
            VStack(alignment: .leading, spacing: 8) {
                Text(verbatim: path?.effective ?? "–").font(.style(.code)).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                if let shellPath {
                    PathDiff(path: shellPath, effective: path?.effective ?? "")
                }
                HStack(spacing: Space.s2) {
                    if let shellPath {
                        Button {
                            Task {
                                path = await model.perform(SulkyMethods.configSetPath, ConfigSetPathParams(path: shellPath),
                                                           done: String(localized: "saved [daemon] path", comment: "Settings › Daemon")) ?? path
                                self.shellPath = nil
                                // The editors are looked up along this PATH.
                                await model.refreshEditor()
                            }
                        } label: { Text("Save PATH", comment: "Settings › Daemon") }
                    } else {
                        Button {
                            Task.detached {
                                let p = DaemonService.loginShellPATH()
                                await MainActor.run { shellPath = p }
                            }
                        } label: { Text("Read from Shell", comment: "Settings › Daemon") }
                    }
                    Button { showCheck = true } label: { Text("Check…", comment: "Settings › Daemon") }
                        .accessibilityIdentifier("daemon.check")
                    Button { model.openLog() } label: { Text("Open Log", comment: "Settings › Daemon") }
                    Button { model.restartDaemon() } label: { Text("Restart", comment: "Settings › Daemon: restart the daemon") }
                }
            }
        }
        editorRow
        GridRow {
            FormLabel(LocalizedStringResource("Stalled after", comment: "Settings › Daemon"))
            Picker(selection: Binding(get: { stalledMinutes }, set: { m in setDaemon(DaemonPatch(stalledAfter: "\(m)m")) })) {
                ForEach(Self.stalledChoices(including: stalledMinutes), id: \.self) { m in
                    Text("\(m) minutes", comment: "Settings › Daemon: stalled threshold").tag(m)
                }
            } label: { EmptyView() }
                .labelsHidden()
                .pickerStyle(.menu)
                .fixedSize()
        }
        GridRow {
            FormLabel(LocalizedStringResource("Ports", comment: "Settings › Daemon"))
            HStack(spacing: 6) {
                Text("blocks of \(daemon?.portBlock ?? 10) from \(String(daemon?.portRange.first ?? 10000))", comment: "Settings › Daemon: port blocks")
                if let every = daemon.flatMap({ goDurationSeconds($0.conflictCheck) }) {
                    Text("conflict check every \(compactDuration(every))", comment: "Settings › Daemon").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
        }
        configFileRow(reveal: true)
        GridRow {
            FormLabel(LocalizedStringResource("CLI", comment: "Settings › Daemon"))
            HStack(spacing: Space.s2) {
                if linked {
                    Dot(color: Palette.ok)
                    Text(verbatim: DaemonService.cliLink).font(.style(.code))
                    Text(verbatim: "→ sulky.app")
                    Button {
                        Task {
                            do {
                                try await DaemonService.unlinkCLI()
                                linked = DaemonService.cliLinked
                            } catch { model.show(ok: false, error.localizedDescription) }
                        }
                    } label: { Text("Remove Link", comment: "Settings › Daemon") }
                } else {
                    Dot(color: Palette.gray, hollow: true)
                    Text("not linked", comment: "Settings › Daemon: the CLI link")
                    Button {
                        Task {
                            do {
                                try await DaemonService.linkCLI()
                                linked = DaemonService.cliLinked
                            } catch { model.show(ok: false, error.localizedDescription) }
                        }
                    } label: { Text("Install Command Line Tool…", comment: "Settings › Daemon") }
                }
            }
        }
        GridRow {
            FormLabel(LocalizedStringResource("Remove", comment: "Settings › Daemon"))
            HStack(spacing: Space.s2) {
                Button { confirmUnregister = true } label: { Text("Unregister Daemon…", comment: "Settings › Daemon") }
                Text("agents keep running in their shims until stopped", comment: "Settings › Daemon").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }

    /// The daemon's config.toml (`config.daemon` `config_file`), the
    /// source of truth for projects and harnesses. Show in Finder only for
    /// the bundled daemon: an external one may sit behind a socket forward,
    /// where a file at the same path on this Mac is not its file.
    @ViewBuilder private func configFileRow(reveal: Bool) -> some View {
        if let file = daemon?.configFile, !file.isEmpty {
            GridRow {
                FormLabel(LocalizedStringResource("Config file", comment: "Settings › Daemon: the daemon's config.toml"))
                HStack(spacing: Space.s2) {
                    Text(verbatim: (file as NSString).abbreviatingWithTildeInPath).font(.style(.code))
                        .lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                        // Without a button beside it, the path takes the width like the fields above.
                        .formValueWidth(!reveal, alignment: .leading)
                        .accessibilityIdentifier("daemon.configFile")
                    if reveal {
                        Button {
                            NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: file)])
                        } label: { Text("Show in Finder", comment: "Settings › Daemon: reveal config.toml") }
                            .disabled(!FileManager.default.fileExists(atPath: file))
                    }
                }
            }
        }
    }

    @ViewBuilder private var external: some View {
        @Bindable var settings = model.settings
        GridRow {
            FormLabel(LocalizedStringResource("Host", comment: "Settings › Daemon"))
            TextField(text: $host, prompt: Text("this Mac", comment: "Settings › Daemon: no SSH host")) { EmptyView() }
                .font(.style(.code))
                .formValueWidth()
                .onSubmit { apply() }
        }
        GridRow {
            FormLabel(settings.sshHost.isEmpty && host.trimmingCharacters(in: .whitespaces).isEmpty
                      ? LocalizedStringResource("Socket", comment: "Settings › Daemon")
                      : LocalizedStringResource("Remote socket", comment: "Settings › Daemon"))
            TextField(text: $socket, prompt: Text(verbatim: host.isEmpty ? SulkyClient.defaultSocketPath() : "~/.sulky/run/sulky.sock")) { EmptyView() }
                .font(.style(.code))
                .formValueWidth()
                .onSubmit { apply() }
        }
        GridRow {
            FormLabel(LocalizedStringResource("Status", comment: "Settings › Daemon"))
            if !settings.sshHost.isEmpty, model.connection != .connected, !isMismatch {
                // Over SSH: ssh's own line, the next try, Reconnect.
                RemoteStatusRow().formValueWidth()
            } else {
            HStack(spacing: 6) {
                switch model.connection {
                case .connected:
                    Dot(color: Palette.ok)
                    Text(verbatim: connectedLine).lineLimit(1).truncationMode(.middle)
                case .connecting:
                    ProgressView().controlSize(.small)
                    Text("connecting…", comment: "Settings › Daemon: status")
                case .offline(let error):
                    Dot(color: Palette.red)
                    Text(verbatim: error).lineLimit(2)
                case .mismatch:
                    Dot(color: Palette.red)
                    Text(verbatim: model.daemonLine).lineLimit(2)
                }
                Spacer(minLength: Space.s2)
                // An older daemon on another machine: update sulky there
                // (board 805), or the steps to do it by hand.
                if case .mismatch(let d, let a) = model.connection, d < a, settings.tunnel {
                    Button { model.beginHostSetup(.update) } label: { Text("Update sulky on \(settings.sshHost)…", comment: "Settings › Daemon: opens the host setup sheet") }
                        .accessibilityIdentifier("daemon.update")
                    Button { model.copyUpdateSteps() } label: { Text("Copy Update Steps", comment: "Settings › Daemon") }
                }
                Button { apply(reconnect: true) } label: { Text("Reconnect", comment: "Settings › Daemon") }
            }
            // One line, Reconnect on the trailing margin.
            .formValueWidth()
            }
        }
        // A daemon on another machine that answers: what runs there (board 805).
        if settings.tunnel, model.connection == .connected {
            DaemonHostRows(staged: stagedHostCredentials)
        }
        if model.editorRemote { RemoteEditorRow() } else { editorRow }
        configFileRow(reveal: false)
        GridRow {
            Color.clear.gridCellUnsizedAxes([.horizontal, .vertical])
            Group {
                if settings.sshHost.isEmpty {
                    Text("An external daemon (development, a socket forward you run yourself) is only connected to: sulky does not register, restart or take it over.", comment: "Settings › Daemon")
                } else {
                    Text("sulky keeps its own ssh connection to \(settings.sshHost) – keys or your agent only, the host key checked as ssh does, nothing forwarded to \(settings.sshHost) – and talks to the daemon through it. Notifications come to this Mac; terminals and the TUI run this app's sulky through it; Open in Editor is off.", comment: "Settings › Daemon")
                }
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// The Editor row (EditorPicker): which editor Open in <editor> uses, from
    /// what the daemon found. With a daemon on another machine `RemoteEditorRow`
    /// takes its place.
    @ViewBuilder private var editorRow: some View {
        GridRow {
            FormLabel(LocalizedStringResource("Editor", comment: "Settings › Daemon: the editor Open in Editor uses"))
            if let c = model.editorConfig {
                let choices = EditorChoices(c)
                HStack(spacing: Space.s2) {
                    Picker(selection: Binding(get: { choices.selection }, set: { id in Task { await model.setEditor(id) } })) {
                        if let name = choices.automatic.name {
                            Text("Automatic (\(name))", comment: "Settings › Daemon: the Editor pop-up's first item, the first editor found").tag("auto")
                        } else {
                            Text("Automatic", comment: "Settings › Daemon: the Editor pop-up's first item, no editor found").tag("auto")
                        }
                        if !choices.found.isEmpty { Divider() }
                        ForEach(choices.found, id: \.id) { Text(verbatim: $0.name ?? $0.id).tag($0.id) }
                        // Set in config.toml but not installed: it stays, checked.
                        if let m = choices.missing {
                            Divider()
                            Text(verbatim: (m.name ?? m.id) + " – " + String(localized: "not found", comment: "Settings › Daemon: the Editor pop-up's item for an editor that is set but not installed")).tag(m.id)
                        }
                    } label: { EmptyView() }
                        .labelsHidden()
                        .pickerStyle(.menu)
                        .fixedSize()
                        .frame(minWidth: 170, alignment: .leading)
                        .accessibilityLabel(Text("Editor", comment: "Settings › Daemon: the editor Open in Editor uses"))
                        .accessibilityIdentifier("daemon.editor")
                    Text(Self.editorNote(choices.note)).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.middle)
                        .accessibilityIdentifier("daemon.editor.note")
                }
            } else {
                // Not asked yet (or an older daemon without the setting).
                Text(verbatim: "–").foregroundStyle(Palette.dim)
            }
        }
    }

    /// The line beside the Editor pop-up; the path of a found editor in SF Mono.
    private static func editorNote(_ note: EditorChoices.Note) -> AttributedString {
        switch note {
        case .found(let path):
            var a = AttributedString(String(localized: "found: \(path)", comment: "Settings › Daemon: under the Editor pop-up, the file that opens"))
            if let r = a.range(of: path) { a[r].font = .style(.code) }
            return a
        case .noneFound:
            return AttributedString(String(localized: "No editor found – install one, or check PATH", comment: "Open in Editor: the daemon found no editor (also Settings › Daemon, the Editor row)"))
        case .missing:
            return AttributedString(String(localized: "not found – pick another editor, or check PATH", comment: "Settings › Daemon: the editor that is set is not installed"))
        }
    }

    private var isMismatch: Bool {
        if case .mismatch = model.connection { return true }
        return false
    }

    private var connectedLine: String {
        let v = model.version?.daemon ?? ""
        let sessions = String(localized: "\(model.activeSessions) agents", comment: "Daemon line: agents running")
        if let s = model.daemonSystem, !s.host.isEmpty {
            return String(localized: "connected · daemon \(v) on \(s.host) (\(Self.osName(s.os)), \(s.arch)) · \(sessions)", comment: "Settings › Daemon: status")
        }
        return String(localized: "connected · daemon \(v) · \(sessions)", comment: "Settings › Daemon: status")
    }

    private static func osName(_ os: String) -> String {
        switch os {
        case "darwin": "macOS"
        case "linux": "Linux"
        default: os
        }
    }

    private var stalledMinutes: Int {
        (daemon.flatMap { goDurationSeconds($0.stalledAfter) } ?? 600) / 60
    }

    static func stalledChoices(including m: Int) -> [Int] {
        Array(Set([5, 10, 15, 20, 30, 60, m])).filter { $0 > 0 }.sorted()
    }

    private var checkSheet: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Text("What your Mac needs", comment: "Settings › Daemon: check sheet").font(.style(.title))
            if let check { CheckList(items: check.items) } else { ProgressView().controlSize(.small) }
            HStack {
                Spacer()
                Button { Task { check = await model.perform(SulkyMethods.systemCheck, SystemCheckParams()) } } label: { Text("Recheck", comment: "Settings › Daemon") }
                    .keyboardShortcut("r", modifiers: .command)
                Button { showCheck = false } label: { Text("Done", comment: "Settings › Daemon") }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(Space.s6)
        .frame(width: 760)
        .task {
            guard !staged else { return }
            check = await model.perform(SulkyMethods.systemCheck, SystemCheckParams())
        }
    }

    private func choose(external: Bool) {
        guard external != model.settings.useExternalDaemon else { return }
        model.settings.useExternalDaemon = external
        model.connect()
    }

    /// Host and socket as typed: over SSH the socket is the remote one.
    /// Reconnect starts the connection afresh even when nothing changed.
    private func apply(reconnect: Bool = false) {
        let h = host.trimmingCharacters(in: .whitespaces)
        model.settings.externalSSHHost = h
        if h.isEmpty {
            model.settings.externalSocketPath = socket
        } else {
            model.settings.externalRemoteSocket = socket.isEmpty ? "~/.sulky/run/sulky.sock" : socket
        }
        if reconnect { model.reconnect() } else { model.connect() }
    }

    private func setDaemon(_ p: DaemonPatch) {
        Task {
            if let d = await model.perform(SulkyMethods.configSetDaemon, p) { daemon = d }
        }
    }

    private func load() async {
        path = await model.perform(SulkyMethods.configPath, Empty())
        daemon = await model.perform(SulkyMethods.configDaemon, Empty())
        // An editor installed since the app last asked shows up.
        await model.refreshEditor()
    }
}

/// Settings › Keyboard: the single-key switch, the global hotkey and,
/// read-only, every command of the register that works.
struct KeyboardSettings: View {
    @Environment(AppModel.self) private var model
    @State private var recording = false
    @State private var monitor: Any?

    var body: some View {
        @Bindable var settings = model.settings
        SettingsForm(maxHeight: 560) {
            GridRow {
                FormLabel(LocalizedStringResource("Single keys", comment: "Settings › Keyboard"))
                NoteToggle(isOn: $settings.singleKeyShortcuts,
                           title: Text("Single-key shortcuts (n, a, A, x, p) in lists", comment: "Settings › Keyboard"),
                           note: Text("the ⌘ shortcuts and menus always work", comment: "Settings › Keyboard"))
            }
            GridRow {
                FormLabel(LocalizedStringResource("Composer", comment: "Settings › Keyboard: section"))
                VStack(alignment: .leading, spacing: 6) {
                    NoteToggle(isOn: $settings.vimKeys,
                               title: Text("Vim keys", comment: "Settings › Keyboard"),
                               note: Text("Esc to Normal, i a o to Insert, h j k l, w b 0 $, x, dd; Esc in Normal interrupts", comment: "Settings › Keyboard"))
                    HStack(spacing: Space.s2) {
                        Button { settings.composerHintUses = [:] } label: { Text("Show Composer Hints", comment: "Settings › Keyboard (brings the faded hints back)") }
                            .disabled(ComposerHints.shown(settings.composerHintUses).count == ComposerHints.keys.count)
                        Text("each hint under the field fades once you used its key three times", comment: "Settings › Keyboard")
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Global hotkey", comment: "Settings › Keyboard"))
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: Space.s2) {
                        Toggle(isOn: $settings.hotKeyEnabled.onSet { model.applyHotKey?() }) { EmptyView() }
                            .toggleStyle(.checkbox)
                            .labelsHidden()
                            .accessibilityLabel(Text("Global hotkey", comment: "Settings › Keyboard"))
                        Button { recording ? stopRecording() : startRecording() } label: {
                            if recording {
                                Text("Type the shortcut…", comment: "Settings › Keyboard: recording the hotkey")
                            } else {
                                Text(verbatim: GlobalHotKey.display(keyCode: settings.hotKeyCode, modifiers: settings.hotKeyModifiers))
                                    .font(.style(.body)).monospacedDigit()
                            }
                        }
                        .disabled(!settings.hotKeyEnabled)
                        if settings.hotKeyCode != GlobalHotKey.defaultKeyCode || settings.hotKeyModifiers != GlobalHotKey.defaultModifiers {
                            Button {
                                settings.hotKeyCode = GlobalHotKey.defaultKeyCode
                                settings.hotKeyModifiers = GlobalHotKey.defaultModifiers
                                model.applyHotKey?()
                            } label: { Text("Reset", comment: "Settings › Keyboard: the hotkey's default") }
                        }
                    }
                    Text("next waiting item from any app", comment: "Settings › Keyboard").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Commands", comment: "Settings › Keyboard: section"))
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: Space.s3) {
                        Spacer()
                        Text("Shortcut", comment: "Settings › Keyboard: column").frame(width: 70, alignment: .leading)
                        Text("Single key", comment: "Settings › Keyboard: column").frame(width: 70, alignment: .leading)
                    }
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.bottom, 4)
                    ForEach(AppCommand.all.filter(\.ready)) { c in
                        HStack(spacing: Space.s3) {
                            Text(c.title).lineLimit(1)
                            Spacer()
                            Group {
                                if let s = c.shortcut { KeyCap(s.display) } else { Text(verbatim: "") }
                            }
                            .frame(width: 70, alignment: .leading)
                            Group {
                                if let k = c.key { KeyCap(k == " " ? String(localized: "Space", comment: "Key cap") : k) } else { Text(verbatim: "") }
                            }
                            .frame(width: 70, alignment: .leading)
                            .opacity(settings.singleKeyShortcuts ? 1 : 0.4)
                        }
                        .frame(minHeight: 24)
                        .overlay(alignment: .bottom) { Rectangle().fill(Palette.line).frame(height: 0.5) }
                        .accessibilityElement(children: .combine)
                    }
                }
            }
        }
        .onDisappear { stopRecording() }
    }

    /// The next key with at least one of ⌘ ⌃ ⌥ becomes the hotkey; Esc
    /// cancels.
    private func startRecording() {
        recording = true
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            if Int(event.keyCode) == kVK_Escape {
                stopRecording()
                return nil
            }
            let mods = GlobalHotKey.carbonModifiers(event.modifierFlags)
            guard mods & (cmdKey | controlKey | optionKey) != 0 else { return nil }
            model.settings.hotKeyCode = Int(event.keyCode)
            model.settings.hotKeyModifiers = mods
            model.applyHotKey?()
            stopRecording()
            return nil
        }
    }

    private func stopRecording() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        recording = false
    }
}

/// Settings › Notifications: where notifications go, the panel,
/// the summary, per project, ntfy, timing. The [notify] keys are written
/// to config.toml through `config.set_notify`; the rest are app
/// preferences.
struct NotificationSettings: View {
    @Environment(AppModel.self) private var model
    @State private var config: NotifyConfig?
    @State private var ntfy = ""
    @State private var testResult = ""
    private var staged = false
    private var stagedOutcome: NtfyTestOutcome?

    init() {}

    /// The gallery's tab with a daemon's config given instead of asked.
    init(staged config: NotifyConfig, outcome: NtfyTestOutcome? = nil) {
        _config = State(initialValue: config)
        _ntfy = State(initialValue: config.ntfyUrl)
        staged = true
        stagedOutcome = outcome
    }

    /// The daemon's host while it runs on another machine without a
    /// Notification Center (a Linux host): ntfy is the way out while sulky
    /// is closed, and the tab says so (board 804). A remote Mac keeps the
    /// tab as it is.
    private var phoneHost: String? {
        NtfySetup.phoneHost(remoteHost: model.remoteHost, os: model.daemonSystem?.os)
    }

    var body: some View {
        @Bindable var settings = model.settings
        SettingsForm {
            if let host = phoneHost {
                GridRow {
                    FormLabel(LocalizedStringResource("This Mac", comment: "Settings › Notifications: the app's own notifications with a daemon on another machine"))
                    VStack(alignment: .leading, spacing: 8) {
                        NoteToggle(isOn: $settings.notificationsInApp.onSet { model.connect() },
                                   title: Text("Through sulky.app, while it runs", comment: "Settings › Notifications"),
                                   note: Text("\(host)'s agents notify you here, with buttons", comment: "Settings › Notifications: with a daemon on another machine"))
                        Toggle(isOn: $settings.quietForShownSession) { Text("Not for the workspace on screen", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                        Toggle(isOn: $settings.groupNotificationsByProject) { Text("Group by project", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                        Toggle(isOn: $settings.soundForApprovals) { Text("Sound for approvals only", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                    }
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Phone", comment: "Settings › Notifications: ntfy with a daemon on another machine"))
                    NtfyPhoneSettings(host: host, config: config, outcome: stagedOutcome,
                                      apply: { p in await applyPatch(p) },
                                      test: { await model.perform(SulkyMethods.notifyTest, NotifyTestParams(sender: "ntfy")) })
                        .id(config?.ntfyUrl ?? "")
                }
            } else {
                GridRow {
                    FormLabel(LocalizedStringResource("macOS", comment: "Settings › Notifications"))
                    VStack(alignment: .leading, spacing: 8) {
                        NoteToggle(isOn: Binding(get: { config?.macos ?? true }, set: { v in patch(NotifyPatch(macos: v)) }),
                                   title: Text("Notification Center", comment: "Settings › Notifications"),
                                   note: Text("while sulky is closed the daemon posts them, as sulky, without buttons", comment: "Settings › Notifications"))
                        NoteToggle(isOn: $settings.notificationsInApp.onSet { model.connect() },
                                   title: Text("Through sulky.app, while it runs", comment: "Settings › Notifications"),
                                   note: Text("with buttons; otherwise the daemon posts plain notifications", comment: "Settings › Notifications"))
                        if model.notifier.deniedByMacOS {
                            // A no in macOS is a no: the app keeps its claim, so nothing posts
                            // around it.
                            HStack(spacing: 6) {
                                Dot(color: Palette.yellow)
                                Text("Off for sulky in macOS – turn them on in System Settings › Notifications", comment: "Settings › Notifications: macOS denied notifications")
                                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                                Button {
                                    if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") { NSWorkspace.shared.open(url) }
                                } label: { Text("Open System Settings", comment: "Settings › Notifications") }
                                    .controlSize(.small)
                            }
                        }
                        Toggle(isOn: $settings.quietForShownSession) { Text("Not for the workspace on screen", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                        Toggle(isOn: $settings.groupNotificationsByProject) { Text("Group by project", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                        Toggle(isOn: $settings.soundForApprovals) { Text("Sound for approvals only", comment: "Settings › Notifications") }
                            .toggleStyle(.checkbox)
                    }
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Panel", comment: "Settings › Notifications"))
                NoteToggle(isOn: $settings.ambientPanel.onSet { model.ambient.update() },
                           title: Text("Show a panel while something needs you", comment: "Settings › Notifications"),
                           note: Text("off by default", comment: "Settings › Notifications"))
            }
            GridRow {
                FormLabel(LocalizedStringResource("Summary", comment: "Settings › Notifications"))
                NoteToggle(isOn: $settings.sendSummary,
                           title: Text("Send a summary of what happened", comment: "Settings › Notifications"),
                           note: Text("on the hour, or when you come back", comment: "Settings › Notifications"))
            }
            if !model.projects.isEmpty {
                GridRow {
                    FormLabel(LocalizedStringResource("Per project", comment: "Settings › Notifications"))
                    HStack(spacing: Space.s4) {
                        ForEach(model.projects, id: \.id) { p in
                            Toggle(isOn: Binding(get: { config?.projects[p.id] ?? true }, set: { v in patch(NotifyPatch(projects: [p.id: v])) })) {
                                Text(verbatim: p.name.isEmpty ? p.id : p.name)
                            }
                            .toggleStyle(.checkbox)
                        }
                        Text("off silences macOS and ntfy", comment: "Settings › Notifications").font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
            }
            if phoneHost == nil {
                GridRow {
                    FormLabel(LocalizedStringResource("ntfy", comment: "Settings › Notifications"))
                    VStack(alignment: .leading, spacing: 8) {
                        HStack {
                            TextField(text: $ntfy, prompt: Text(verbatim: "https://ntfy.sh/your-topic")) { EmptyView() }
                                .font(.style(.code))
                                .frame(maxWidth: 420)
                                .onSubmit { patch(NotifyPatch(ntfyUrl: ntfy)) }
                            Button { Task { await test() } } label: { Text("Send Test", comment: "Settings › Notifications") }
                        }
                        NoteToggle(isOn: Binding(get: { config?.ntfyDetails ?? false }, set: { v in patch(NotifyPatch(ntfyDetails: v)) }),
                                   title: Text("Include agent text and commands", comment: "Settings › Notifications"),
                                   note: Text("– the topic may be on someone else's server", comment: "Settings › Notifications"))
                        if !testResult.isEmpty { Text(verbatim: testResult).font(.style(.meta)).foregroundStyle(Palette.dim) }
                    }
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Timing", comment: "Settings › Notifications"))
                Text("at most one per workspace every \(timing)", comment: "Settings › Notifications")
            }
            GridRow {
                FormLabel(LocalizedStringResource("Global hotkey", comment: "Settings › Notifications"))
                HStack(spacing: 6) {
                    KeyCap(GlobalHotKey.display(keyCode: settings.hotKeyCode, modifiers: settings.hotKeyModifiers))
                    // Wraps instead of cutting off (815-l10n-pseudo: no truncation outside rows).
                    // the hotkey opens the main window on the next waiting item and focuses no
                    // panel.
                    Text("next waiting item", comment: "Settings › Notifications: what the global hotkey does")
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if let host = phoneHost {
                GridRow {
                    Color.clear.gridCellUnsizedAxes([.horizontal, .vertical])
                    Text("There is no Notification Center switch: \(host) has none.", comment: "Settings › Notifications: foot with a daemon on another machine")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .task { if !staged { await load() } }
    }

    private var timing: String {
        let raw = config?.minInterval ?? "60s"
        return goDurationSeconds(raw).map(compactDuration) ?? raw
    }

    private func load() async {
        if let c = try? await model.client.call(SulkyMethods.configNotify) {
            config = c
            ntfy = c.ntfyUrl
        }
    }

    private func patch(_ p: NotifyPatch) {
        Task { await applyPatch(p) }
    }

    private func applyPatch(_ p: NotifyPatch) async {
        if staged {
            // The gallery has no daemon: what the person did shows as the daemon would.
            config?.ntfyDetails = p.ntfyDetails ?? config?.ntfyDetails ?? false
            if let url = p.ntfyUrl { config?.ntfyUrl = url }
            if let t = p.ntfyToken { config?.ntfyTokenSet = !t.isEmpty }
            return
        }
        if let c = await model.perform(SulkyMethods.configSetNotify, p) {
            config = c
        }
    }

    private func test() async {
        if !ntfy.isEmpty, ntfy != config?.ntfyUrl, let c = await model.perform(SulkyMethods.configSetNotify, NotifyPatch(ntfyUrl: ntfy)) {
            config = c
        }
        if let r = await model.perform(SulkyMethods.notifyTest, NotifyTestParams()) {
            testResult = r.sent.map { "\($0.sender): \($0.status)\($0.detail.isEmpty ? "" : " – " + $0.detail)" }.joined(separator: " · ")
        }
    }
}
