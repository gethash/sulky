import SulkyKit
import SwiftUI

/// First run in its own window (103-alerts): the rail of
/// steps as the sidebar, the title bar says “Welcome to sulky”. Five steps
/// – Daemon, Shell PATH, Command line, Notifications, Check – each says
/// what it does before macOS asks. The buttons sit at the foot: Back (⌘[)
/// on the leading side from step 2 on, the default (↩) on the right; Esc
/// quits setup. Skipped with an external daemon.
struct FirstRunView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismissWindow) private var dismissWindow
    @State private var step = Step.daemon
    @State private var done: Set<Step> = []
    @State private var skipped: Set<Step> = []
    /// The Check step found something to look at: its dot turns yellow.
    @State private var needsLook = false
    /// What the gallery sets instead of asking the system (nil: ask).
    private var staged: Staged?

    /// A step's data as the boards show it, for the gallery.
    struct Staged {
        var legacy = false
        var legacyProgram = ""
        var running = true
        var shellPath: String?
        var effective = ""
        var linked = false
        var check: SystemCheckResult?
    }

    init() {}

    /// The gallery's first run: on `step`, with the steps before it done
    /// (`skipped` ones say so) and the step's data given.
    init(staged step: Step, skipped: Set<Step> = [], data: Staged = Staged()) {
        _step = State(initialValue: step)
        _done = State(initialValue: Set(Step.allCases.filter { $0.rawValue < step.rawValue && !skipped.contains($0) }))
        _skipped = State(initialValue: skipped)
        _needsLook = State(initialValue: CheckStep.toLookAt(data.check) > 0)
        staged = data
    }

    enum Step: Int, CaseIterable {
        case daemon, path, cli, alerts, check

        var title: LocalizedStringResource {
            switch self {
            case .daemon: LocalizedStringResource("Daemon", comment: "Setup step")
            case .path: LocalizedStringResource("Shell PATH", comment: "Setup step")
            case .cli: LocalizedStringResource("Command line", comment: "Setup step")
            case .alerts: LocalizedStringResource("Notifications", comment: "Setup step")
            case .check: LocalizedStringResource("Check", comment: "Setup step")
            }
        }
    }

    var body: some View {
        // A plain rail beside the page, not a NavigationSplitView: in this
        // fixed-size window the split view laid itself out thousands of
        // points tall (and saved that frame), so the window showed only its
        // empty bottom end. The gallery draws the same layout.
        HStack(spacing: 0) {
            rail.frame(width: 200).frame(maxHeight: .infinity).background(Palette.sidebar)
            Rectangle().fill(Palette.line).frame(width: 0.5)
            page
        }
        .navigationTitle(Text("Welcome to sulky", comment: "First run window title"))
        .font(.style(.body))
        .frame(width: 1000, height: 600)
        .onKeyPress(.escape) {
            close()
            return .handled
        }
    }

    private var rail: some View {
        SetupSteps(steps: Step.allCases.map(\.title), current: step.rawValue,
                   done: Set(done.map(\.rawValue)), skipped: Set(skipped.map(\.rawValue)),
                   attention: needsLook ? [Step.check.rawValue] : []) { i in
            if let s = Step(rawValue: i), done.contains(s) || skipped.contains(s) { step = s }
        }
    }

    private var page: some View {
        Group {
            switch step {
            case .daemon: DaemonStep(next: { advance() }, staged: staged)
            case .path: PathStep(back: back, next: { advance() }, skip: { advance(skip: true) }, staged: staged)
            case .cli: CLIStep(back: back, next: { advance() }, skip: { advance(skip: true) }, staged: staged)
            case .alerts: AlertsStep(back: back, next: { advance() }, skip: { advance(skip: true) })
            case .check: CheckStep(back: back, done: finish, needsLook: $needsLook, staged: staged)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(Palette.window)
    }

    private func advance(skip: Bool = false) {
        if skip {
            skipped.insert(step)
            done.remove(step)
        } else {
            done.insert(step)
            skipped.remove(step)
        }
        if let next = Step(rawValue: step.rawValue + 1) { step = next }
    }

    private func back() {
        if let prev = Step(rawValue: step.rawValue - 1) { step = prev }
    }

    private func finish() {
        model.settings.firstRunDone = true
        model.openWindow?()
        close()
    }

    private func close() {
        guard staged == nil else { return }
        dismissWindow(id: "welcome")
    }
}

/// The rail of setup steps (SetupSteps README): done with a check, the
/// current one on `fill-2` with its name in medium, upcoming as rings,
/// skipped ones say so, a step that needs a look has a yellow dot; “Step 2
/// of 5” at its foot. A done or skipped step is clickable to go back.
struct SetupSteps: View {
    let steps: [LocalizedStringResource]
    let current: Int
    var done: Set<Int> = []
    var skipped: Set<Int> = []
    var attention: Set<Int> = []
    var select: (Int) -> Void = { _ in }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(steps.indices, id: \.self) { i in
                    row(i)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Step \(current + 1) of \(steps.count)", comment: "Setup steps: VoiceOver label of the rail"))
            Spacer()
            Rectangle().fill(Palette.line).frame(height: 0.5)
            Text("Step \(current + 1) of \(steps.count)", comment: "Setup steps foot").font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Space.s2)
                .padding(.vertical, Space.s2)
        }
        .padding(.horizontal, 10)
        .padding(.top, Space.s2)
    }

    private func row(_ i: Int) -> some View {
        let isCurrent = i == current
        let reachable = !isCurrent && (done.contains(i) || skipped.contains(i))
        return Button { if reachable { select(i) } } label: {
            HStack(spacing: Space.s2) {
                Group {
                    if done.contains(i) && !isCurrent {
                        Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(Palette.ink)
                    } else if attention.contains(i) {
                        Dot(color: Palette.yellow, size: Layout.smallDot)
                    } else {
                        Dot(color: isCurrent ? Palette.ink : Palette.gray, size: Layout.smallDot, hollow: !isCurrent)
                    }
                }
                .frame(width: 12)
                Text(steps[i])
                    .font(.style(isCurrent ? .bodyMedium : .body))
                    .foregroundStyle(isCurrent ? Palette.ink : Palette.dim)
                    .lineLimit(1)
                    .fixedSize()
                Spacer(minLength: Space.s1)
                if skipped.contains(i) && !isCurrent {
                    Text("skipped", comment: "Setup step").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
            }
            .padding(.horizontal, Space.s2)
            .frame(height: 28)
            .background(isCurrent ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!reachable && !isCurrent)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(stateLabel(i)))
        .accessibilityAddTraits(isCurrent ? .isSelected : [])
    }

    private func stateLabel(_ i: Int) -> String {
        let name = String(localized: steps[i])
        if i == current {
            return String(localized: "Step \(current + 1) of \(steps.count), \(name), current", comment: "Setup steps: VoiceOver, the current step")
        }
        if skipped.contains(i) { return String(localized: "\(name), skipped", comment: "Setup steps: VoiceOver") }
        if done.contains(i) { return String(localized: "\(name), done", comment: "Setup steps: VoiceOver") }
        return name
    }
}

/// A step's page: the headline in `display`, the content, and the buttons
/// at the foot – Back (⌘[) leading, the rest right-aligned.
private struct StepPage<Content: View, Buttons: View>: View {
    let title: Text
    var back: (() -> Void)?
    @ViewBuilder let content: () -> Content
    @ViewBuilder let buttons: () -> Buttons

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            title.font(.style(.display)).foregroundStyle(Palette.ink).fixedSize(horizontal: false, vertical: true)
            content()
            Spacer(minLength: 0)
            HStack(spacing: Space.s2) {
                if let back {
                    Button(action: back) { Text("Back", comment: "First run: the previous step") }
                        .keyboardShortcut("[", modifiers: .command)
                }
                Spacer()
                buttons()
            }
        }
        .font(.style(.body))
        .foregroundStyle(Palette.ink)
        .padding(.horizontal, 40)
        .padding(.vertical, Space.s6)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

/// A paragraph at reading width.
private struct Paragraph: View {
    let text: Text
    var dim = false
    var small = false

    init(_ text: Text, dim: Bool = false, small: Bool = false) {
        self.text = text
        self.dim = dim
        self.small = small
    }

    var body: some View {
        text.font(.style(small ? .meta : .body))
            .foregroundStyle(dim ? Palette.dim : Palette.ink)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: 640, alignment: .leading)
    }
}

/// A raised card at reading width (`mx-card`).
private struct SetupCard<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 6) { content() }
            .padding(Space.s3)
            .frame(maxWidth: 640, alignment: .leading)
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
    }
}

/// An error as the app shows them: a red dot and the words in `ink`.
private struct ErrorLine: View {
    let text: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Dot(color: Palette.red).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 2 }
            Text(verbatim: text).foregroundStyle(Palette.ink).fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: 640, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// Register the bundled daemon and wait for it; take over `sulky install`;
/// refuse to run translocated.
private struct DaemonStep: View {
    @Environment(AppModel.self) private var model
    let next: () -> Void
    @State private var legacy: Bool
    @State private var legacyProgram: String
    @State private var error: String?
    @State private var starting = false
    private let staged: FirstRunView.Staged?

    init(next: @escaping () -> Void, staged: FirstRunView.Staged?) {
        self.next = next
        _legacy = State(initialValue: staged?.legacy ?? false)
        _legacyProgram = State(initialValue: staged?.legacyProgram ?? "")
        self.staged = staged
    }

    var body: some View {
        Group {
            if DaemonService.isTranslocated {
                translocated
            } else if legacy {
                takeover
            } else {
                register
            }
        }
        .task {
            guard staged == nil else { return }
            let program = await Task.detached { DaemonService.installAgentProgram() }.value
            legacy = program != nil
            legacyProgram = program ?? ""
        }
    }

    /// Explain how to move the app from Downloads or a mounted disk
    /// image.
    private var translocated: some View {
        StepPage(title: Text("Move sulky to Applications first", comment: "First run: translocated")) {
            Paragraph(Text("sulky is running from Downloads or a disk image. macOS runs apps from there in a temporary place, so the background daemon could not be registered and a command-line link would break.", comment: "First run: translocated"))
            Paragraph(Text("sulky moves itself to /Applications and opens again. Installed with Homebrew, it is there already.", comment: "First run: translocated"), dim: true)
            if let error { ErrorLine(text: error) }
        } buttons: {
            Button { NSApp.terminate(nil) } label: { Text("Quit", comment: "First run: translocated") }
            Button {
                do { try DaemonService.moveToApplications() } catch let e { error = e.localizedDescription }
            } label: { Text("Move to Applications", comment: "First run: translocated") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
        }
    }

    /// `sulky install`'s agent runs the daemon.
    private var takeover: some View {
        StepPage(title: Text("sulky is already started by an older install", comment: "First run: takeover")) {
            Paragraph(codeRuns(legacyProgram.isEmpty
                ? String(localized: "A launchd agent from `sulky install` (local.sulky.daemon) runs the daemon. Only one may start it.", comment: "First run: takeover; keep the backticks")
                : String(localized: "A launchd agent from `sulky install` (local.sulky.daemon) runs the daemon from `\(legacyProgram)`. Only one may start it.", comment: "First run: takeover; keep the backticks")))
            SetupCard {
                HStack(spacing: Space.s2) {
                    Dot(color: Palette.yellow)
                    Text("daemon", comment: "First run: takeover card").font(.style(.bodyMedium))
                    Spacer()
                    Text("started by install", comment: "First run: takeover card").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                Text("Taking over stops that launch agent and starts the bundled daemon; your coding agents keep running in their shims and are reattached.", comment: "First run: takeover")
                    .fixedSize(horizontal: false, vertical: true)
            }
            Paragraph(Text("Keep it if you build sulky yourself; the app then connects as to an external daemon.", comment: "First run: takeover"), dim: true)
            if let error { ErrorLine(text: error) }
        } buttons: {
            Button {
                model.settings.useExternalDaemon = true
                model.connect()
                next()
            } label: { Text("Keep Install", comment: "First run: takeover button") }
            Button {
                do {
                    try DaemonService.takeOver()
                    Task { await waitForDaemon() }
                } catch let e {
                    error = e.localizedDescription
                }
            } label: { Text("Take Over", comment: "First run: takeover button") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(starting)
        }
    }

    /// Explain why the daemon keeps running after the app closes.
    private var register: some View {
        StepPage(title: Text("sulky keeps your agents running in the background", comment: "First run: daemon step")) {
            // The wordmark: “sulky” and the cursor, as on the board.
            (TextRuns().adding("sulky", Palette.ink, font: .system(size: 34, weight: .bold, design: .monospaced))
                .adding("_", Palette.attention, font: .system(size: 34, weight: .bold, design: .monospaced)).text)
                .accessibilityHidden(true)
            Paragraph(Text("A small daemon starts your agents, keeps them alive when you close this window or restart the app, and collects what needs you. It runs as a login item from inside sulky.app; nothing is written to ~/Library/LaunchAgents.", comment: "First run: daemon step"))
            SetupCard {
                HStack(spacing: Space.s2) {
                    Text("Daemon", comment: "First run").font(.style(.bodyMedium))
                    Spacer()
                    if let v = model.version, staged == nil || staged?.running == true {
                        Dot(color: Palette.ok)
                        Text("running \(v.daemon) · API \(v.api)", comment: "First run: the daemon")
                    } else if starting {
                        ProgressView().controlSize(.small)
                        Text("starting…", comment: "First run: the daemon")
                    } else {
                        Dot(color: Palette.gray, hollow: true)
                        Text("not running yet", comment: "First run: the daemon")
                    }
                }
                Text(verbatim: "\(DaemonService.label) · Contents/Helpers/sulky daemon · " + String(localized: "data in ~/.sulky", comment: "First run"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            SetupCard {
                Text("When you quit sulky", comment: "First run").font(.style(.bodyMedium))
                Text("The daemon keeps running, so your agents go on and notifications still reach you. macOS will ask whether sulky may run in the background: choose Allow. If you don’t, sulky works only while the app is open. Quit and Stop Daemon in the sulky menu stops it until the next start.", comment: "First run: daemon step")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if DaemonService.agentState == .requiresApproval {
                Button("Open Login Items Settings") { DaemonService.openLoginItemsSettings() }
            }
            if let error { ErrorLine(text: error) }
        } buttons: {
            Button {
                model.settings.useExternalDaemon = true
                model.connect()
                next()
            } label: { Text("Use an External Daemon…", comment: "First run") }
            Button {
                do {
                    if DaemonService.agentState != .enabled { try DaemonService.register() }
                    Task { await waitForDaemon() }
                } catch let e {
                    error = e.localizedDescription
                }
            } label: { Text("Continue", comment: "First run") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(starting)
        }
    }

    /// The step waits until the daemon answers on its socket.
    private func waitForDaemon() async {
        starting = true
        error = nil
        defer { starting = false }
        model.connect()
        for _ in 0..<60 {
            if model.isOnline {
                next()
                return
            }
            try? await Task.sleep(for: .milliseconds(250))
        }
        error = String(localized: "The daemon did not answer. If macOS asked about background activity, allow sulky under System Settings › General › Login Items, then Continue again.", comment: "First run: the daemon did not start")
    }
}

/// Read the login shell's PATH once and store it as [daemon] path.
private struct PathStep: View {
    @Environment(AppModel.self) private var model
    let back: () -> Void
    let next: () -> Void
    let skip: () -> Void
    @State private var shellPath: String?
    @State private var effective: String
    private let staged: Bool

    init(back: @escaping () -> Void, next: @escaping () -> Void, skip: @escaping () -> Void, staged: FirstRunView.Staged?) {
        self.back = back
        self.next = next
        self.skip = skip
        _shellPath = State(initialValue: staged?.shellPath)
        _effective = State(initialValue: staged?.effective ?? "")
        self.staged = staged != nil
    }

    var body: some View {
        if model.filesAreLocal { local } else { elsewhere }
    }

    /// A daemon on another machine runs with the PATH `sulky install` saved
    /// there: this Mac's shell has nothing to give it.
    private var elsewhere: some View {
        let host = model.remoteHost ?? String(localized: "another machine", comment: "First run: PATH step, the daemon's host while unknown")
        return StepPage(title: Text("Your shell's PATH, for the daemon", comment: "First run: PATH step"), back: back) {
            Paragraph(codeRuns(String(localized: "The daemon runs on \(host). `sulky install` there saved the PATH of the shell it ran in; change it there with `sulky path --save`.", comment: "First run: PATH step with a daemon on another machine; keep the backticks")))
        } buttons: {
            Button(action: next) { Text("Continue", comment: "First run") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
        }
    }

    private var local: some View {
        StepPage(title: Text("Your shell's PATH, for the daemon", comment: "First run: PATH step"), back: back) {
            Paragraph(Text("A login item starts without your shell, so it would not find node, npx or claude. sulky read the PATH of your login shell once:", comment: "First run: PATH step"))
            if let shellPath {
                PathDiff(path: shellPath, effective: effective)
                Paragraph(codeRuns(String(localized: "Saved as `[daemon] path` in config.toml; comments in the file stay. Change it later in Settings › Daemon.", comment: "First run: PATH step; keep the backticks"), color: Palette.dim), small: true)
            } else {
                ProgressView().controlSize(.small)
            }
        } buttons: {
            Button(action: skip) { Text("Skip", comment: "First run") }
            Button {
                guard let shellPath else { return }
                Task {
                    if await model.perform(SulkyMethods.configSetPath, ConfigSetPathParams(path: shellPath)) != nil { next() }
                }
            } label: { Text("Save PATH", comment: "First run: PATH step") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(shellPath == nil || !model.isOnline)
        }
        .task {
            guard !staged else { return }
            effective = (try? await model.client.call(SulkyMethods.configPath))?.effective ?? ""
            shellPath = await Task.detached { DaemonService.loginShellPATH() }.value
        }
    }
}

/// The login shell's PATH against the daemon's: what is new on its own
/// lines with a + on `add-bg`, the rest as one line.
struct PathDiff: View {
    let path: String
    let effective: String

    var body: some View {
        let have = Set(effective.split(separator: ":").map(String.init))
        let parts = path.split(separator: ":").map(String.init)
        let added = parts.filter { !have.contains($0) }
        let rest = parts.filter { have.contains($0) }
        VStack(alignment: .leading, spacing: 0) {
            ForEach(added, id: \.self) { p in
                HStack(spacing: Space.s2) {
                    Text(verbatim: "+").foregroundStyle(Palette.add).fontWeight(.semibold)
                    Text(verbatim: p).foregroundStyle(Palette.ink)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 3)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Palette.addBg)
            }
            if !rest.isEmpty {
                Text(verbatim: "  " + rest.joined(separator: ":")).foregroundStyle(Palette.dim)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 3)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .font(.style(.code))
        .lineLimit(1)
        .truncationMode(.middle)
        .textSelection(.enabled)
        .frame(maxWidth: 700, alignment: .leading)
        .background(Palette.window, in: RoundedRectangle(cornerRadius: Radius.row))
        .clipShape(RoundedRectangle(cornerRadius: Radius.row))
        .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.line, lineWidth: 0.5))
    }
}

/// Link the bundled CLI into /usr/local/bin.
private struct CLIStep: View {
    let back: () -> Void
    let next: () -> Void
    let skip: () -> Void
    @State private var error: String?
    @State private var linked: Bool

    init(back: @escaping () -> Void, next: @escaping () -> Void, skip: @escaping () -> Void, staged: FirstRunView.Staged?) {
        self.back = back
        self.next = next
        self.skip = skip
        _linked = State(initialValue: staged.map(\.linked) ?? DaemonService.cliLinked)
    }

    var body: some View {
        StepPage(title: Text("Use sulky in Terminal too", comment: "First run: CLI step"), back: back) {
            Paragraph(codeRuns(String(localized: "The same binary is the CLI and the TUI. sulky links it as `sulky` into a folder every shell has on its PATH:", comment: "First run: CLI step; keep the backticks")))
            SetupCard {
                HStack(spacing: Space.s2) {
                    Text(verbatim: DaemonService.cliLink).font(.style(.code))
                    Spacer()
                    if linked {
                        Dot(color: Palette.ok)
                        Text("linked", comment: "First run: CLI step")
                    } else {
                        Text("asks for your password once", comment: "First run: CLI step").font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
                Text("a link into sulky.app, so it updates with the app", comment: "First run: CLI step").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            Paragraph(Text("Installed with Homebrew? The cask links it already, and this step is done. Later: sulky › Install Command Line Tool…", comment: "First run: CLI step"), dim: true)
            if let error { ErrorLine(text: error) }
        } buttons: {
            if linked {
                Button(action: next) { Text("Continue", comment: "First run") }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            } else {
                Button(action: skip) { Text("Skip", comment: "First run") }
                Button {
                    Task {
                        do {
                            try await DaemonService.linkCLI()
                            linked = true
                            next()
                        } catch let e {
                            error = e.localizedDescription
                        }
                    }
                } label: { Text("Install", comment: "First run: CLI step") }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            }
        }
    }
}

/// Ask for notification permission here, where the step can say why: a
/// sample of what an approval looks like, then macOS asks once.
private struct AlertsStep: View {
    let back: () -> Void
    let next: () -> Void
    let skip: () -> Void

    var body: some View {
        StepPage(title: Text("sulky tells you when an agent needs you", comment: "First run: notifications step"), back: back) {
            Paragraph(Text("A notification when an agent asks for approval, waits for your answer, hits a rate limit, stalls or fails: once per state, never for the workspace you are looking at.", comment: "First run: notifications step"))
            NotificationSample()
            Paragraph(Text("macOS asks once. Changed your mind? System Settings › Notifications › sulky. The count in the menu bar works either way.", comment: "First run: notifications step"), dim: true)
        } buttons: {
            Button(action: skip) { Text("Not Now", comment: "First run: notifications step") }
                .keyboardShortcut(.cancelAction)
            Button {
                Task {
                    _ = await DaemonService.requestNotificationPermission()
                    await Notifier.shared.refreshPermission()
                    next()
                }
            } label: { Text("Allow Notifications", comment: "First run: notifications step") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
        }
    }
}

/// A drawn sample of an approval notification (Notification component,
/// board 103): the app icon, the workspace's title, the state word and
/// project, the ask and its buttons – the three lines `Notifier` writes.
private struct NotificationSample: View {
    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(nsImage: NSApp.applicationIconImage ?? NSImage()).resizable().frame(width: 34, height: 34)
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text("Round tax per order", comment: "Notification sample: a workspace's title")
                        .font(.system(size: 13, weight: .semibold))
                    Spacer()
                    Text("now", comment: "Notification sample: its age").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                Text(verbatim: String(localized: StateStyle(SessionState.needsApproval).word) + " · shop")
                    .font(.system(size: 13, weight: .medium))
                Text(verbatim: "Run npm test -- --watch=false")
                HStack(spacing: 6) {
                    ForEach([String(localized: "Allow Once", comment: "Notification action"), String(localized: "Deny", comment: "Notification action"),
                             String(localized: "Options", comment: "Notification sample: more actions")], id: \.self) { title in
                        Text(verbatim: title).font(.style(.meta))
                            .padding(.horizontal, 10).padding(.vertical, 3)
                            .background(Palette.fill2, in: RoundedRectangle(cornerRadius: 6))
                    }
                }
                .padding(.top, 6)
            }
        }
        .padding(12)
        .frame(width: 380)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(Palette.line, lineWidth: 0.5))
        .shadow(color: .black.opacity(0.12), radius: 12, y: 4)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("Sample notification: Approval needed: Run npm test, with Allow Once and Deny", comment: "First run: VoiceOver"))
    }
}

/// What the machine still needs, from `system.check`: the
/// headline says the result, each item a row with its dot.
private struct CheckStep: View {
    @Environment(AppModel.self) private var model
    let back: () -> Void
    let done: () -> Void
    @Binding var needsLook: Bool
    @State private var check: SystemCheckResult?
    private let staged: Bool

    init(back: @escaping () -> Void, done: @escaping () -> Void, needsLook: Binding<Bool>, staged: FirstRunView.Staged?) {
        self.back = back
        self.done = done
        _needsLook = needsLook
        _check = State(initialValue: staged?.check)
        self.staged = staged != nil
    }

    /// Items that warn or fail.
    static func toLookAt(_ check: SystemCheckResult?) -> Int {
        check?.items.filter { $0.status == CheckStatus.warn || $0.status == CheckStatus.error }.count ?? 0
    }

    var body: some View {
        StepPage(title: headline, back: back) {
            if let check {
                CheckList(items: check.items).frame(maxWidth: 760)
                Paragraph(Text("Terminal is only needed for a harness login: Copy, then run it in Terminal. Recheck runs the check again.", comment: "First run: check step"), dim: true)
            } else {
                ProgressView().controlSize(.small)
            }
        } buttons: {
            Button { Task { await load() } } label: { Text("Recheck", comment: "First run: check step") }
                .keyboardShortcut("r", modifiers: .command)
            Button(action: done) { Text("Open sulky", comment: "First run: check step") }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
        }
        .task {
            guard !staged else { return }
            await load()
        }
    }

    private var headline: Text {
        guard check != nil else { return Text("Checking your Mac…", comment: "First run: check step headline") }
        let n = Self.toLookAt(check)
        return n == 0 ? Text("Ready", comment: "First run: check step headline")
            : Text("Ready – \(n) things to look at", comment: "First run: check step headline")
    }

    private func load() async {
        check = try? await model.client.call(SulkyMethods.systemCheck, SystemCheckParams())
        needsLook = Self.toLookAt(check) > 0
    }
}
