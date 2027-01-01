import SulkyKit
import SwiftUI

/// sulky for macOS: a client of the sulky daemon, like the TUI. It shows
/// what waits for you across every project and harness and lets you answer
/// it from the keyboard, the menu bar or the window. Quitting leaves the
/// daemon running. Started by `SulkyMain`.
struct SulkyApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model = AppModel(settings: AppSettings(store: AppRuntime.store))
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings

    var body: some Scene {
        Window(Text(verbatim: "sulky"), id: "main") {
            if AppRuntime.isTesting {
                // Tests render views on their own; the app stays off the
                // daemon, the menu bar and the screen.
                EmptyView()
            } else {
                MainWindow()
                    .environment(model)
                    .task { start() }
            }
        }
        .defaultSize(width: AppRuntime.testMinimumMainWindow ? Layout.windowMinW : 1200,
                     height: AppRuntime.testMinimumMainWindow ? Layout.windowMinH : 760)
        .restorationBehavior(AppRuntime.testMinimumMainWindow ? .disabled : .automatic)
        .commands { MenuCommands(model: model) }

        // ⌘D: a Diff window per workspace (one for each ref; opening it
        // again brings it forward).
        WindowGroup(Text("Diff", comment: "Window title"), id: "diff", for: String.self) { $ref in
            if !AppRuntime.isTesting, let ref {
                DiffWindow(ref: ref).environment(model)
            }
        }
        .defaultSize(width: 1180, height: 720)
        .commandsRemoved()

        // ⌃⌘P: a Plan window per workspace, read before deciding. Never
        // restored at launch: a plan is only opened when asked for.
        WindowGroup(Text("Plan", comment: "Window title"), id: "plan", for: String.self) { $ref in
            if !AppRuntime.isTesting, let ref {
                PlanReaderWindow(ref: ref).environment(model)
            }
        }
        .defaultSize(width: 960, height: 860)
        .restorationBehavior(.disabled)
        .commandsRemoved()

        // ⌘5: what the agents used and cost. Its menu item is the
        // register's Usage…, not the scene's own.
        Window(Text("Usage", comment: "Window title"), id: "usage") {
            if !AppRuntime.isTesting {
                UsageWindow().environment(model)
            }
        }
        .defaultSize(width: 1100, height: 760)
        .commandsRemoved()

        // Open Log with a daemon on another machine (board 116): its log
        // over the API, on a connection of its own. Not restored: it opens
        // only when asked for.
        Window(Text("Daemon Log", comment: "Window title"), id: "log") {
            if !AppRuntime.isTesting {
                LogWindow().environment(model)
            }
        }
        .defaultSize(width: 1000, height: 560)
        .restorationBehavior(.disabled)
        .commandsRemoved()

        // Set up or update sulky on the daemon's host (board 117): the rail
        // of steps. Not restored; closing it ends nothing on the host.
        Window(Text("Set up host", comment: "Window title: setting up or updating sulky on the daemon's host"), id: "host-setup") {
            if !AppRuntime.isTesting {
                HostSetupWindow().environment(model)
            }
        }
        .windowResizability(.contentSize)
        .restorationBehavior(.disabled)
        .commandsRemoved()

        MenuBarExtra(isInserted: .constant(!AppRuntime.isTesting)) {
            MenuBarContent().environment(model)
        } label: {
            MenuBarLabel().environment(model)
        }
        .menuBarExtraStyle(.window)

        // First run in its own window.
        Window(Text("Welcome to sulky", comment: "First run window title"), id: "welcome") {
            if !AppRuntime.isTesting {
                FirstRunView().environment(model)
            }
        }
        .windowResizability(.contentSize)
        .commandsRemoved()

        // sulky › About sulky: our own window instead of the
        // standard panel, as tall as its content.
        Window(Text("About sulky", comment: "Menu"), id: "about") {
            if !AppRuntime.isTesting {
                AboutWindow().environment(model)
            }
        }
        .windowStyle(.hiddenTitleBar)
        .windowResizability(.contentSize)
        .defaultPosition(.center)
        .restorationBehavior(.disabled)
        .commandsRemoved()

        Settings {
            SettingsView().environment(model)
        }
    }

    private func start() {
        guard delegate.model == nil else { return }
        delegate.model = model
        HangWatch.shared.start()
        delegate.routedKeys = RoutedKeys.install(model)
        model.startDaemonIfStopped()
        if !AppRuntime.isUITesting || AppRuntime.testSystem { model.notifier.start(model: model) }
        model.ambient.attach(model)
        model.openWindow = { [openWindow] in
            NSApp.activate()
            openWindow(id: "main")
        }
        model.openDiffWindow = { [openWindow] ref in
            NSApp.activate()
            openWindow(id: "diff", value: ref)
        }
        model.openPlanWindow = { [openWindow] ref in
            NSApp.activate()
            openWindow(id: "plan", value: ref)
        }
        model.openUsageWindow = { [openWindow] in
            NSApp.activate()
            openWindow(id: "usage")
        }
        model.openAboutWindow = { [openWindow] in
            NSApp.activate()
            openWindow(id: "about")
        }
        model.openHostSetupWindow = { [openWindow] in
            NSApp.activate()
            openWindow(id: "host-setup")
        }
        model.openLogWindow = { [openWindow] in
            NSApp.activate()
            openWindow(id: "log")
        }
        model.openSettings = { [openSettings] in
            NSApp.activate()
            openSettings()
        }
        model.connect()
        // Release builds only: development builds carry no update key.
        if !AppRuntime.isUITesting { AppUpdater.shared.start() }
        if !model.settings.firstRunDone && !model.settings.useExternalDaemon {
            openWindow(id: "welcome")
        }
        guard !AppRuntime.isUITesting || AppRuntime.testSystem else { return }
        // The global hotkey from Settings › Keyboard; registered again when
        // it changes there.
        model.applyHotKey = { [delegate, model, openWindow] in
            delegate.hotKey?.unregister()
            delegate.hotKey = nil
            let s = model.settings
            guard s.hotKeyEnabled, s.hotKeyCode >= 0 else { return }
            delegate.hotKey = GlobalHotKey(keyCode: UInt32(s.hotKeyCode), modifiers: UInt32(s.hotKeyModifiers)) {
                // The ambient panel, when it is up, takes the keyboard
                // without bringing sulky forward.
                if model.ambient.isShowing, !NSApp.isActive {
                    model.ambient.focus()
                    return
                }
                NSApp.activate()
                openWindow(id: "main")
                model.nextWaiting()
            }
        }
        model.applyHotKey?()
    }
}

/// How the process runs.
enum AppRuntime {
    /// Hosting the unit tests (SulkyTests): no daemon, no menu bar item.
    static let isTesting = ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil
    #if DEBUG
    private static let debugBuild = true
    #else
    private static let debugBuild = false
    #endif
    /// The UI tests' `SULKY_TEST_*` variables: honoured only in a Debug
    /// build driven by a UI test, so a Release app reads none.
    static let hooks = TestHooks(environment: ProcessInfo.processInfo.environment, debugBuild: debugBuild)
    /// Driven by the UI tests (SulkyUITests, `SULKY_TEST_NO_NOTIFY=1`): the
    /// window and the menu bar item as usual, but no Notification Center
    /// and no global hotkey, which would fight with the installed app's.
    static let isUITesting = hooks.uiTesting
    /// A UI test of what the system decides (HandSystemUITests): the
    /// notifier and the global hotkey run as in the installed app.
    /// `SULKY_TEST_NOTIFY_FILE` then replaces Notification Center by a file
    /// of JSON lines, and `SULKY_TEST_DIGEST_TICK`, `_DIGEST_EVERY` and
    /// `_AWAY_AFTER` (seconds) shorten the summary's minute, hour and
    /// 15 minutes away.
    static let testSystem = isUITesting && hooks.flag("SULKY_TEST_SYSTEM")
    static let testMinimumMainWindow = hooks.flag("SULKY_TEST_MINIMUM_MAIN_WINDOW")
    /// A number of seconds a UI test of the system set, else nil.
    static func testSeconds(_ name: String) -> TimeInterval? {
        testSystem ? hooks.seconds(name) : nil
    }
    /// Where the settings live: a suite the UI tests name (and clean up),
    /// else the app's own domain.
    static let store: KeyValueStore = hooks.value("SULKY_TEST_DEFAULTS").flatMap { UserDefaults(suiteName: $0) } ?? UserDefaults.standard
    /// The clipboard: the system's, or one of our own while tests run, so
    /// they never overwrite what you copied.
    static let pasteboard: NSPasteboard = isTesting ? NSPasteboard(name: NSPasteboard.Name("io.sulky.tests")) : .general
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    var model: AppModel?
    var hotKey: GlobalHotKey?
    /// The monitor that routes shared shortcuts (RoutedKeys).
    var routedKeys: Any?

    func applicationWillFinishLaunching(_ notification: Foundation.Notification) {
        SulkyClient.trace = Perf.trace
        if !AppRuntime.isTesting, !AppRuntime.isUITesting || AppRuntime.testSystem { Notifier.shared.install() }
    }

    /// Back from System Settings: what macOS allows may have changed.
    func applicationDidBecomeActive(_ notification: Foundation.Notification) {
        guard let model else { return }
        Task {
            await model.notifier.refreshPermission()
            // An editor installed meanwhile shows up.
            await model.refreshEditor()
        }
    }

    /// ⌘Q quits the app only: the daemon is a login item and keeps
    /// running, so agents go on and notifications still reach you.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationWillTerminate(_ notification: Foundation.Notification) {
        hotKey?.unregister()
        // The app's own ssh to a remote daemon ends with it (the guard would
        // also end it once the lifeline closes).
        model?.tunnel.terminateNow()
    }
}
