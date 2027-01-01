import AppKit
import Foundation
import Security
import SulkyKit
import ServiceManagement
import UserNotifications

/// What the app does on the machine itself, outside the API: register the
/// bundled daemon as a login item, take over an old `sulky install` agent,
/// read the login shell's PATH, link the CLI, open Terminal, the log and
/// the editor. Everything else goes through the daemon.
///
/// None of this runs in tests: SMAppService, launchctl and the
/// administrator prompt change the person's system.
enum DaemonService {
    /// The launchd agent of `sulky install` (internal/service.InstallLabel).
    nonisolated static let installLabel = "local.sulky.daemon"

    /// The app's own agent: <bundle id>.daemon (io.sulky.daemon in
    /// release, io.sulky.dev.daemon in development builds).
    static var label: String { (Bundle.main.bundleIdentifier ?? "io.sulky") + ".daemon" }
    static var plistName: String { label + ".plist" }
    static var agent: SMAppService { SMAppService.agent(plistName: plistName) }

    /// Contents/Helpers/sulky: daemon, shim, CLI and TUI in one binary.
    static var helperURL: URL {
        Bundle.main.bundleURL.appending(path: "Contents/Helpers/sulky")
    }

    // MARK: Registration

    nonisolated enum AgentState: Equatable, Sendable {
        case enabled, requiresApproval, notRegistered, notFound
    }

    static var agentState: AgentState {
        switch agent.status {
        case .enabled: .enabled
        case .requiresApproval: .requiresApproval
        case .notFound: .notFound
        default: .notRegistered
        }
    }

    /// Registers the bundled daemon. macOS 26 then asks the person whether
    /// sulky may run in the background; the first-run step says so first.
    static func register() throws {
        try agent.register()
        UserDefaults.standard.set(helperStamp, forKey: registeredHelperKey)
    }

    static func unregister() async throws {
        try await agent.unregister()
        UserDefaults.standard.removeObject(forKey: registeredHelperKey)
    }

    // MARK: Daemon registration during updates

    /// Set before Sparkle installs an update, cleared once the new version
    /// registered the agent again.
    static let pendingUpdateKey = "agentUnregisteredForUpdate"
    /// The bundle version the app last re-registered the agent for after the
    /// daemon reported another version (AgentUpdate.reregisterAfterConnect).
    static let versionReregisterKey = "agentReregisteredForVersion"

    /// The Go helper's version this bundle carries (`git describe`, from the
    /// build setting SULKY_VERSION); "" in builds that did not set it.
    static var bundledHelperVersion: String {
        (Bundle.main.object(forInfoDictionaryKey: "SulkyVersion") as? String) ?? ""
    }

    /// Registers the agent, trying again after “Operation not permitted”.
    static func registerRetrying() async throws {
        try await AgentUpdate.retrying { try register() }
    }

    /// Unregisters and registers the agent again: the old daemon stops
    /// (sessions keep running in their shims), launchd starts the bundle's.
    static func reregister() async throws {
        // Fails when nothing is registered; registering is right either way.
        try? await agent.unregister()
        try await registerRetrying()
    }

    /// Called from Sparkle's willInstallUpdate on the main thread, right
    /// before the app quits for the update: unregisters the agent so that
    /// launchd lets go of the old helper, and notes that the next start
    /// must register it again. Waits at most a few seconds; the daemon
    /// stops with it, the sessions keep running in their shims.
    static func unregisterBeforeUpdate() {
        guard agentState == .enabled else { return }
        UserDefaults.standard.set(true, forKey: pendingUpdateKey)
        let service = agent
        _ = try? AgentUpdate.retryingNow { () throws -> Void in
            let result = Unregistered()
            service.unregister { error in result.finish(error) }
            if let error = result.wait(seconds: 5) { throw error }
        }
        UserDefaults.standard.removeObject(forKey: registeredHelperKey)
    }

    /// The outcome of SMAppService's completion handler, which runs on a
    /// queue of its own, for a caller on the main thread.
    private nonisolated final class Unregistered: @unchecked Sendable {
        private let done = DispatchSemaphore(value: 0)
        private let lock = NSLock()
        private var error: Error?
        func finish(_ e: Error?) {
            lock.lock(); error = e; lock.unlock()
            done.signal()
        }
        func wait(seconds: Double) -> Error? {
            _ = done.wait(timeout: .now() + seconds)
            lock.lock(); defer { lock.unlock() }
            return error
        }
    }

    // MARK: A new build

    private static let registeredHelperKey = "registeredHelper"

    /// The helper as launchd knows it: its path and code directory hash.
    static var helperStamp: String {
        helperURL.path + "#" + (codeHash(helperURL) ?? "")
    }

    /// Registers the agent again when the helper is not the one registered
    /// last. SMAppService pins the agent to the signature it saw (a launch
    /// constraint): an ad hoc signature changes with every build, and
    /// launchd then refuses to start the new helper (OS_REASON_CODESIGNING).
    /// And after an update or a move, the old daemon would keep running
    /// from memory. Unregistering stops it (sessions keep running in their
    /// shims); registering starts the new one. True if it registered.
    static func reregisterIfHelperChanged() async throws -> Bool {
        guard agentState == .enabled,
              UserDefaults.standard.string(forKey: registeredHelperKey) != helperStamp else { return false }
        // Fails when nothing is registered; registering is right either way.
        try? await agent.unregister()
        try register()
        return true
    }

    /// Whether the helper is signed ad hoc (no team). Its launch constraint
    /// is then the hash: after a rebuild launchd keeps refusing it even when
    /// registered again, until sulky is turned off and on under Login Items.
    static var helperIsAdHoc: Bool {
        signingInfo(helperURL)?[kSecCodeInfoTeamIdentifier as String] == nil
    }

    nonisolated static func signingInfo(_ url: URL) -> [String: Any]? {
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess, let code else { return nil }
        var info: CFDictionary?
        guard SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess else { return nil }
        return info as? [String: Any]
    }

    nonisolated static func codeHash(_ url: URL) -> String? {
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess, let code else { return nil }
        var info: CFDictionary?
        guard SecCodeCopySigningInformation(code, [], &info) == errSecSuccess,
              let dict = info as? [String: Any],
              let hash = dict[kSecCodeInfoUnique as String] as? Data else { return nil }
        return hash.map { String(format: "%02x", $0) }.joined()
    }

    /// Opens System Settings › Login Items when macOS waits for approval.
    static func openLoginItemsSettings() {
        SMAppService.openSystemSettingsLoginItems()
    }

    // MARK: Takeover of `sulky install`

    /// Whether `sulky install`'s agent is loaded. SMAppService cannot see a
    /// job started with `launchctl bootstrap`, so the app asks launchctl.
    nonisolated static func installAgentLoaded() -> Bool {
        run("/bin/launchctl", ["print", "gui/\(getuid())/\(installLabel)"]).status == 0
    }

    /// The executable used by the loaded sulky install agent, or an empty
    /// string when launchctl omits it.
    nonisolated static func installAgentProgram() -> String? {
        let out = run("/bin/launchctl", ["print", "gui/\(getuid())/\(installLabel)"])
        guard out.status == 0 else { return nil }
        for line in out.output.split(separator: "\n") {
            let l = line.trimmingCharacters(in: .whitespaces)
            if l.hasPrefix("program = ") { return String(l.dropFirst("program = ".count)) }
        }
        return ""
    }

    /// Unloads `sulky install`'s agent, then registers the app's. Sessions
    /// survive: they run in their shims and the new daemon reattaches them.
    /// The plist in ~/Library/LaunchAgents stays; `sulky install` would load
    /// it again, so it is disabled; the person removes it with `sulky
    /// uninstall` when ready.
    static func takeOver() throws {
        let out = run("/bin/launchctl", ["bootout", "gui/\(getuid())/\(installLabel)"])
        guard out.status == 0 || !installAgentLoaded() else {
            throw ServiceError(String(localized: "Could not stop the agent of sulky install: \(out.output)"))
        }
        // Its plist stays in ~/Library/LaunchAgents with RunAtLoad: without
        // this, both agents would start at the next login and the loser
        // would be restarted forever. `disable` persists and deletes nothing;
        // `launchctl enable` undoes it.
        _ = run("/bin/launchctl", ["disable", "gui/\(getuid())/\(installLabel)"])
        try register()
    }

    /// Stops the app's daemon until the app starts it again (⌥⌘Q). Its
    /// KeepAlive restarts it only after a crash, not after a clean exit.
    static func stopDaemon() {
        _ = run("/bin/launchctl", ["kill", "SIGTERM", "gui/\(getuid())/\(label)"])
    }

    /// Starts the registered daemon if it is not running; with restart, also
    /// one that runs (`kickstart -k`: after an app update the old daemon
    /// keeps running from memory). Registers the agent again when it is
    /// gone (removed under Login Items, the app moved).
    static func kickstartDaemon(restart: Bool) throws {
        switch agentState {
        case .enabled: break
        case .requiresApproval:
            openLoginItemsSettings()
            throw ServiceError(String(localized: "Allow sulky under System Settings › General › Login Items, then try again."))
        case .notRegistered, .notFound:
            try register()
        }
        let out = run("/bin/launchctl", ["kickstart"] + (restart ? ["-k"] : []) + ["gui/\(getuid())/\(label)"])
        guard out.status == 0 else {
            throw ServiceError(String(localized: "Could not start the daemon: \(out.output)"))
        }
    }

    // MARK: Translocation

    /// An app opened from Downloads or a disk image runs from a random
    /// read-only path: no login item, no CLI link from there.
    static var isTranslocated: Bool {
        Bundle.main.bundlePath.contains("/AppTranslocation/")
    }

    /// Move to Applications: copies the running bundle to
    /// /Applications, opens the copy and quits this one.
    static func moveToApplications() throws {
        let fm = FileManager.default
        let target = URL(fileURLWithPath: "/Applications").appending(path: Bundle.main.bundleURL.lastPathComponent)
        if fm.fileExists(atPath: target.path) {
            // Another copy may be the one the daemon runs from, or Homebrew's.
            let alert = NSAlert()
            alert.messageText = String(localized: "Replace sulky in Applications?", comment: "Move to Applications")
            alert.informativeText = String(localized: "The copy there goes to the Trash.", comment: "Move to Applications")
            alert.addButton(withTitle: String(localized: "Replace", comment: "Move to Applications"))
            alert.addButton(withTitle: String(localized: "Cancel", comment: "Move to Applications"))
            guard alert.runModal() == .alertFirstButtonReturn else { return }
        }
        // Copy beside it first, then swap: a failed copy leaves the old one.
        let staged = target.deletingLastPathComponent().appending(path: ".sulky-moving.app")
        try? fm.removeItem(at: staged)
        try fm.copyItem(at: Bundle.main.bundleURL, to: staged)
        if fm.fileExists(atPath: target.path) { try fm.trashItem(at: target, resultingItemURL: nil) }
        try fm.moveItem(at: staged, to: target)
        _ = run("/usr/bin/xattr", ["-dr", "com.apple.quarantine", target.path])
        let config = NSWorkspace.OpenConfiguration()
        config.createsNewApplicationInstance = true
        NSWorkspace.shared.openApplication(at: target, configuration: config) { @Sendable _, _ in
            DispatchQueue.main.async { NSApp.terminate(nil) }
        }
    }

    // MARK: PATH

    /// The PATH of the person's interactive login shell, read once ($SHELL
    /// -ilc: zsh reads ~/.zshrc only when interactive, and that is where
    /// nvm, fnm and volta put node). A login item starts without it and
    /// would not find node, npx or claude.
    nonisolated static func loginShellPATH() -> String? {
        let shell = ProcessInfo.processInfo.environment["SHELL"].flatMap { $0.isEmpty ? nil : $0 } ?? "/bin/zsh"
        let marker = "__SULKY_PATH__"
        let out = run(shell, ["-ilc", "printf '\(marker)%s\(marker)' \"$PATH\""], timeout: 10)
        guard out.status == 0,
              let start = out.output.range(of: marker),
              let end = out.output.range(of: marker, range: start.upperBound..<out.output.endIndex) else { return nil }
        let path = String(out.output[start.upperBound..<end.lowerBound])
        return path.isEmpty ? nil : path
    }

    // MARK: CLI link

    static let cliLink = "/usr/local/bin/sulky"

    /// Whether /usr/local/bin/sulky points into this app.
    static var cliLinked: Bool {
        (try? FileManager.default.destinationOfSymbolicLink(atPath: cliLink)) == helperURL.path
    }

    /// Links the helper as /usr/local/bin/sulky: first without privileges,
    /// then with an administrator prompt (mkdir -m 755 if the folder is
    /// missing). Refuses while translocated: the link would dangle. The
    /// prompt waits for the person, so it never blocks the main actor.
    static func linkCLI() async throws {
        guard !isTranslocated else {
            throw ServiceError(String(localized: "Move sulky to Applications first."))
        }
        let fm = FileManager.default
        let target = helperURL.path
        if (try? fm.destinationOfSymbolicLink(atPath: cliLink)) != nil {
            try? fm.removeItem(atPath: cliLink)
        } else if fm.fileExists(atPath: cliLink) {
            // A real file is someone's own install: never replace it.
            throw ServiceError(String(localized: "\(cliLink) is a file, not a link – remove it first, then install again.", comment: "CLI link: refused"))
        }
        if (try? fm.createSymbolicLink(atPath: cliLink, withDestinationPath: target)) != nil { return }
        try await runPrivileged("mkdir -p -m 755 /usr/local/bin && ln -sfn \(shellQuote(target)) \(cliLink)",
                                failure: String(localized: "The link was not created."))
    }

    /// Removes /usr/local/bin/sulky if it is this app's link (Uninstall…).
    static func unlinkCLI() async throws {
        let fm = FileManager.default
        guard let dest = try? fm.destinationOfSymbolicLink(atPath: cliLink), dest == helperURL.path else { return }
        if (try? fm.removeItem(atPath: cliLink)) != nil { return }
        try await runPrivileged("rm -f " + cliLink, failure: String(localized: "The link was not removed."))
    }

    /// One serial queue for every administrator prompt: NSAppleScript is not
    /// thread-safe, but used from this one queue only it is fine, and the
    /// main thread (and Swift's cooperative pool) stay free while the
    /// password dialog waits.
    private nonisolated static let privilegedQueue = DispatchQueue(label: "io.sulky.privileged", qos: .userInitiated)

    /// Runs `source` as AppleScript and returns the error's message (empty
    /// when it has none), nil on success. Only `privilegedQueue` calls it.
    nonisolated static let runAppleScript: @Sendable (String) -> String? = { source in
        var error: NSDictionary?
        NSAppleScript(source: source)?.executeAndReturnError(&error)
        guard let error else { return nil }
        return error[NSAppleScript.errorMessage] as? String ?? ""
    }

    /// Runs a shell script with an administrator prompt, off the main actor.
    /// `execute` is the AppleScript runner; tests pass a stand-in.
    static func runPrivileged(_ script: String, failure: String,
                              execute: @escaping @Sendable (String) -> String? = runAppleScript) async throws {
        let source = "do shell script \(appleScriptQuote(script)) with administrator privileges"
        let message: String? = await withCheckedContinuation { continuation in
            privilegedQueue.async { continuation.resume(returning: execute(source)) }
        }
        if let message { throw ServiceError(message.isEmpty ? failure : message) }
    }

    // MARK: Notifications

    /// Asks for permission to post notifications (first run, step Alerts).
    static func requestNotificationPermission() async -> Bool {
        (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])) ?? false
    }

    // MARK: Opening things

    /// Runs `sulky ui` in Terminal.app, through a .command file: no Apple
    /// Events, so no automation permission.
    /// `sshHost` is the ssh alias of a daemon on another machine: the TUI's
    /// `o` and `sulky s handoff` use it (`SULKY_SSH_HOST`).
    static func openTUI(reach: DaemonReach, external: Bool, sshHost: String? = nil) {
        openCommandFile(reach.script(binary: terminalBinary(reach: reach, external: external), arguments: ["ui"], sshHost: sshHost), name: "sulky-ui")
    }

    /// Attaches Terminal.app to a terminal the daemon holds for a workspace: `sulky ws term <ws> shell|run|setup`, Ctrl-]
    /// detaches. A daemon on another machine is reached through the app's
    /// ssh forward on this Mac (decision 5): the terminal lives as long as
    /// the app's connection.
    static func openWorkspaceTerminal(ref: String, name: String, reach: DaemonReach, external: Bool, sshHost: String? = nil) {
        openCommandFile(reach.script(binary: terminalBinary(reach: reach, external: external), arguments: ["ws", "term", ref, name], sshHost: sshHost), name: "sulky-term")
    }

    /// Log in on devbox… (board 802): the harness's own login command
    /// (`HarnessInfo.login_command`) run on the daemon's machine, in
    /// Terminal.app here, through `ssh -t` to the alias the app connects to.
    /// The person's ssh config and agent apply; nothing of it passes through
    /// the app.
    static func openRemoteLogin(host: String, command: [String]) {
        guard let script = RemoteLogin.script(host: host, command: command) else { return }
        openCommandFile(script, name: "sulky-login")
    }

    /// The sulky a Terminal.app command runs: this bundle's, for the bundled
    /// daemon and over the app's ssh forward (it speaks this app's API and
    /// knows `SULKY_SOCKET`); for an external daemon on this Mac the one on
    /// the PATH, which matches that daemon.
    private static func terminalBinary(reach: DaemonReach, external: Bool) -> String {
        let bundled = FileManager.default.isExecutableFile(atPath: helperURL.path)
        let viaSocket = if case .socket = reach { true } else { false }
        if bundled, !external || viaSocket { return helperURL.path }
        return "sulky"
    }

    /// Opens a shell in Terminal.app in the given folder.
    static func openTerminal(at path: String) {
        let script = "#!/bin/sh\ncd \(shellQuote(path)) && exec \"${SHELL:-/bin/zsh}\" -l\n"
        openCommandFile(script, name: "sulky-shell")
    }

    /// The log of a daemon on this Mac in Console.
    static func openLog(sulkyHome: String) {
        let log = URL(fileURLWithPath: sulkyHome).appending(path: "logs/sulky.log")
        let console = URL(fileURLWithPath: "/System/Applications/Utilities/Console.app")
        NSWorkspace.shared.open([log], withApplicationAt: console, configuration: NSWorkspace.OpenConfiguration())
    }

    /// Starts the editor with the command the daemon built (`workspace.open`
    /// `argv`): run directly, no shell, off the main thread. A command that
    /// is still running after `timeout` is the editor itself and is left
    /// alone; one that ends with an error is reported with what it printed.
    static func openInEditor(argv: [String], name: String, timeout: TimeInterval = 15) async throws {
        guard !argv.isEmpty else { return }
        if let failure = await Task.detached(operation: { launch(argv, timeout: timeout) }).value {
            throw ServiceError(String(localized: "\(name) did not start: \(failure)", comment: "Result line: an editor's command failed; what it said"))
        }
    }

    /// A daemon without `config.editor` answers `workspace.open` with a
    /// folder only: `code <target> [--goto file:line]` on the login shell's
    /// PATH, as sulky did before the editor setting.
    static func openInVSCodeLegacy(target: String, file: String?, line: Int) async throws {
        var args = [target]
        if let file, !file.isEmpty { args += ["--goto", line > 0 ? "\(file):\(line)" : file] }
        let command = (["code"] + args.map(shellQuote)).joined(separator: " ")
        let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
        // A login shell can take seconds: never on the main thread.
        let out = await Task.detached { run(shell, ["-lc", command], timeout: 15) }.value
        if out.status != 0 {
            let said = out.output.split(whereSeparator: \.isNewline).last.map(String.init) ?? "exit \(out.status)"
            throw ServiceError(String(localized: "\("VS Code") did not start: \(said)", comment: "Result line: an editor's command failed; what it said"))
        }
    }

    /// Runs `argv` (its first word a path, else found through `env`) and
    /// waits at most `timeout`: nil when it ended with 0 or is still
    /// running, else why it did not start. Its error output goes to a file,
    /// so a child that keeps a pipe open cannot hold this call.
    private nonisolated static func launch(_ argv: [String], timeout: TimeInterval) -> String? {
        let p = Process()
        if argv[0].hasPrefix("/") {
            p.executableURL = URL(fileURLWithPath: argv[0])
            p.arguments = Array(argv.dropFirst())
        } else {
            p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
            p.arguments = argv
        }
        let log = FileManager.default.temporaryDirectory.appending(path: "sulky-editor-\(UUID().uuidString.prefix(8)).log")
        FileManager.default.createFile(atPath: log.path, contents: nil)
        defer { try? FileManager.default.removeItem(at: log) }
        let err = try? FileHandle(forWritingTo: log)
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = err ?? FileHandle.nullDevice
        do { try p.run() } catch { return error.localizedDescription }
        try? err?.close()
        let deadline = Date().addingTimeInterval(timeout)
        while p.isRunning && Date() < deadline { usleep(20_000) }
        if p.isRunning || p.terminationStatus == 0 { return nil }
        let said = (try? String(contentsOf: log, encoding: .utf8)) ?? ""
        return said.split(whereSeparator: \.isNewline).last.map { String($0.prefix(200)) } ?? "exit \(p.terminationStatus)"
    }

    private static func openCommandFile(_ script: String, name: String) {
        let url = FileManager.default.temporaryDirectory.appending(path: "\(name)-\(UUID().uuidString.prefix(8)).command")
        do {
            try script.write(to: url, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
        } catch {
            return
        }
        let terminal = URL(fileURLWithPath: "/System/Applications/Utilities/Terminal.app")
        NSWorkspace.shared.open([url], withApplicationAt: terminal, configuration: NSWorkspace.OpenConfiguration())
    }

    // MARK: Helpers

    struct ServiceError: LocalizedError {
        let message: String
        init(_ message: String) { self.message = message }
        var errorDescription: String? { message }
    }

    nonisolated static func shellQuote(_ s: String) -> String {
        "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    private static func appleScriptQuote(_ s: String) -> String {
        "\"" + s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") + "\""
    }

    private nonisolated final class Collected: @unchecked Sendable {
        private let lock = NSLock()
        private var data = Data()
        func set(_ d: Data) { lock.lock(); data = d; lock.unlock() }
        func get() -> Data { lock.lock(); defer { lock.unlock() }; return data }
    }

    nonisolated struct Output: Sendable {
        let status: Int32
        let output: String
    }

    /// Runs a program and waits at most `timeout` seconds.
    @discardableResult
    nonisolated static func run(_ exe: String, _ args: [String], timeout: TimeInterval = 10) -> Output {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = args
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe
        p.standardInput = FileHandle.nullDevice
        do { try p.run() } catch { return Output(status: -1, output: error.localizedDescription) }
        // Read while the program runs (a full pipe would block it) and never
        // wait for EOF without a limit: a grandchild may keep the pipe open.
        let collected = Collected()
        let reader = pipe.fileHandleForReading
        let done = DispatchSemaphore(value: 0)
        DispatchQueue.global().async {
            collected.set(reader.readDataToEndOfFile())
            done.signal()
        }
        let deadline = Date().addingTimeInterval(timeout)
        while p.isRunning && Date() < deadline { usleep(20_000) }
        if p.isRunning {
            p.terminate()
            p.waitUntilExit()
        }
        _ = done.wait(timeout: .now() + 1)
        return Output(status: p.isRunning ? -1 : p.terminationStatus, output: String(decoding: collected.get(), as: UTF8.self))
    }
}
