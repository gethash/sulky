import Darwin
import Foundation
import SulkyKit

/// A real sulky daemon for one test, like internal/testenv does for the Go
/// tests: binaries built from this repo (once per test process, see
/// `binaries`), a short throwaway SULKY_HOME under /tmp (socket paths are
/// limited to 104 bytes), the fake agent as harness, a free port range,
/// macOS notifications off and a minimal environment (own HOME, no
/// keychain, no launchd agents, no git config of the person). `Options`
/// adds projects with setup and run scripts, policies and approvals, the
/// fake GitHub (`fakegh`), keys and extra environment.
///
/// `stop()` stops every session and ends every terminal (setups, dev
/// servers, shells) through the API, then the daemon by signal to its own
/// pid, checks that no process of this home is left (shims, terminal shims,
/// fake agents, the fake forge, scripts) and removes the directory. Nothing
/// is ever killed by name.
///
/// This file is shared by symlink with the app's test targets, so it
/// imports only Foundation and SulkyKit.
final class DaemonFixture: @unchecked Sendable {
    /// One project of config.toml. Its repos are created under
    /// `home/repos/<name>` (git init on main, one empty commit).
    struct Project {
        var id = "web"
        var name = ""
        var harness = "fake"
        /// "" (the harness's own) or "ask".
        var approvals = ""
        var setup = ""
        var run = ""
        var teardown = ""
        var copyFiles: [String] = []
        var repos = ["web"]
        /// Bodies of `[[project.<id>.policy]]` tables, e.g.
        /// `kind = "execute"\ncommand = "^echo"\naction = "allow"`.
        var policies: [String] = []
        /// Extra keys of the `[project.<id>]` table, raw TOML lines.
        var extra = ""

        static let web = Project()
    }

    /// What a test asks the daemon for.
    struct Options {
        /// Extra `[daemon]` keys (conflict_check, stalled_after, …); the
        /// port range is always set. Values are quoted unless they look like
        /// a TOML number, boolean or array.
        var daemon: [String: String] = [:]
        /// `[notify]` keys; macos = false by default. With macos = "true"
        /// the daemon posts through a stand-in script that appends to
        /// `osascriptLog` instead of Notification Center.
        var notify: [String: String] = ["macos": "false"]
        /// Extra environment of the daemon (SULKY_TEST_PR_CHECK, GH_TOKEN, …).
        var env: [String: String] = [:]
        /// `[harness.fake] env` (FAKE_NOLOAD, FAKE_NOIMAGE).
        var harnessEnv: [String: String] = [:]
        /// Extra `[harness.fake]` lines, raw TOML (`ask_mode = "default"`
        /// for projects with approvals = "ask", `key_env = "FAKE_KEY"`).
        var harnessExtra = ""
        /// `[harness.fake] auth`: provider, or api_key for a harness that
        /// bills a key (with `key_env` in `harnessExtra`).
        var harnessAuth = "provider"
        /// More harnesses that run the fake agent, by name, each with its
        /// own `env` (a second agent to pick, as `fake2`).
        var extraHarnesses: [String: [String: String]] = [:]
        /// More lines of those harnesses' tables, raw TOML by name
        /// (`limits_command = […]`).
        var extraHarnessLines: [String: String] = [:]
        /// The projects; empty for a fresh home without any.
        var projects: [Project] = [.web]
        /// Start the fake GitHub: `[forge.github]` points at it, every repo
        /// gets `origin` on gh.test with pushes to a bare repository under
        /// `home/origin/`, and keys.json holds the token (unless
        /// `forgeToken` is false).
        var forge = false
        var forgeToken = true
        /// keys.json entries (harness keys by harness name).
        var keys: [String: String] = [:]
        /// A comment written under the first project: tests of `config.Edit`
        /// check it survives.
        var comment = "# kept by config.Edit"
        /// Appended last: new tables only.
        var extraConfig = ""

        init() {}
    }

    let home: String
    let bin: String
    /// The first project's first repo (home/repos/web).
    let repo: String
    var socket: String { home + "/run/sulky.sock" }
    private(set) var options = Options()
    private(set) var portRange = (0, 0)
    private(set) var fakeGH: FakeGH?
    private var daemon: Process?

    nonisolated static let repoRoot: String = {
        // The first directory above this file with a go.mod; the app's
        // tests compile it through a link from macos/SulkyTests/Live.
        var url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while url.path != "/", !FileManager.default.fileExists(atPath: url.appending(path: "go.mod").path) {
            url.deleteLastPathComponent()
        }
        return url.path
    }()

    init() throws {
        var template = Array("/tmp/skk.XXXXXX".utf8CString)
        guard let dir = mkdtemp(&template) else { throw FixtureError("mkdtemp failed") }
        home = String(cString: dir)
        bin = home + "/bin"
        repo = home + "/repos/web"
        try FileManager.default.createDirectory(atPath: bin, withIntermediateDirectories: true)
    }

    // MARK: Binaries, once per process

    /// Builds sulky, the fake agent and the fake GitHub once per test
    /// process into a temporary directory (removed at exit), or takes them
    /// from `SULKY_TEST_BINS` when the Makefile built them already.
    nonisolated static func binaries() throws -> String {
        binLock.lock()
        defer { binLock.unlock() }
        if let dir = fixtureBinDir { return dir }
        let names = ["sulky", "fakeagent", "fakegh"]
        if let pre = ProcessInfo.processInfo.environment["SULKY_TEST_BINS"],
           names.allSatisfy({ FileManager.default.isExecutableFile(atPath: pre + "/" + $0) }) {
            fixtureBinDir = pre
            return pre
        }
        var template = Array("/tmp/skk-bin.XXXXXX".utf8CString)
        guard let dir = mkdtemp(&template) else { throw FixtureError("mkdtemp failed") }
        let out = String(cString: dir)
        for (name, pkg) in [("sulky", "./cmd/sulky"), ("fakeagent", "./internal/acp/acptest/fakeagent"), ("fakegh", "./internal/forge/forgetest/fakegh")] {
            try run("/usr/bin/env", ["go", "build", "-o", out + "/" + name, pkg], cwd: repoRoot, timeout: 600)
        }
        fixtureBinDir = out
        fixtureBinOwned = true
        atexit {
            if fixtureBinOwned, let dir = fixtureBinDir { try? FileManager.default.removeItem(atPath: dir) }
        }
        return out
    }
    private nonisolated static let binLock = NSLock()

    // MARK: Start and stop

    /// Starts with the default project `web` and `extraConfig` appended
    /// (new tables only).
    func start(extraConfig: String = "") async throws {
        var o = Options()
        o.extraConfig = extraConfig
        try await start(o)
    }

    /// Links the binaries, writes the repos, keys and config and starts the
    /// daemon.
    func start(_ options: Options) async throws {
        self.options = options
        // A build (without SULKY_TEST_BINS) takes minutes, and every other
        // test waits for its lock meanwhile: off the pool.
        let shared = try await Self.offPool { try Self.binaries() }
        for name in ["sulky", "fakeagent", "fakegh"] {
            // A hard link keeps this home's command lines unique (leftovers()).
            let dst = bin + "/" + name
            if link(shared + "/" + name, dst) != 0 {
                try FileManager.default.copyItem(atPath: shared + "/" + name, toPath: dst)
            }
        }
        for p in options.projects {
            for r in p.repos where !FileManager.default.fileExists(atPath: home + "/repos/" + r) {
                _ = try await createRepo(r)
            }
        }
        var keys = options.keys
        if options.forge {
            let binary = bin + "/fakegh"
            let gh = try await Self.offPool { try FakeGH(binary: binary) }
            fakeGH = gh
            if options.forgeToken { keys["forge:github"] = FakeGH.token }
            try FileManager.default.createDirectory(atPath: home + "/origin", withIntermediateDirectories: true)
            for r in Set(options.projects.flatMap(\.repos)) {
                let bare = home + "/origin/" + r + ".git"
                try await git(home, "init", "-q", "--bare", bare)
                try await git(home + "/repos/" + r, "remote", "add", "origin", "https://gh.test/\(FakeGH.owner)/\(r).git")
                try await git(home + "/repos/" + r, "remote", "set-url", "--push", "origin", bare)
                try await gh.setBare(repo: r, path: bare)
            }
        }
        if !keys.isEmpty { try writeKeys(keys) }
        portRange = try Self.freePortRange()
        try config().write(toFile: home + "/config.toml", atomically: true, encoding: .utf8)
        try await launch()
    }

    /// Stops the daemon (sessions keep running in their shims) and starts it again.
    func restart() async throws {
        await terminateDaemon()
        try await launch()
    }

    /// Stops the daemon only; the home stays (offline tests).
    func stopDaemon() async {
        await terminateDaemon()
    }

    private func launch() async throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: bin + "/sulky")
        p.arguments = ["daemon"]
        p.environment = daemonEnv
        let log = FileHandle(forWritingAtPath: try touch(home + "/daemon-test.log"))
        log?.seekToEndOfFile()
        p.standardOutput = log
        p.standardError = log
        try p.run()
        daemon = p
        let deadline = AwakeDeadline(seconds: 15)
        while !deadline.passed {
            if FileManager.default.fileExists(atPath: socket), (try? Self.probe(socket)) == true { return }
            try await Task.sleep(for: .milliseconds(50))
        }
        throw FixtureError("daemon did not come up; see \(home)/daemon-test.log")
    }

    /// Stops sessions, then the daemon and the fake GitHub, checks for
    /// leftovers and removes home. Callers fail on what is left
    /// (`#expect(d.leftovers().isEmpty)`, or the returned list).
    @discardableResult
    func stop() async -> [String] {
        let left = await stopAll()
        await fakeGH?.stop()
        try? FileManager.default.removeItem(atPath: home)
        return left
    }

    private func stopAll() async -> [String] {
        guard let daemon else { return [] }
        // A daemon that died leaves its sessions running in their shims:
        // start it once more, so it reattaches them and stops them through
        // the API. Nothing is killed from outside.
        if !daemon.isRunning, !(await leftovers()).isEmpty {
            do { try await launch() } catch { return await leftovers() }
        }
        guard self.daemon?.isRunning == true else { return await leftovers() }
        let client = SulkyClient(socketPath: socket)
        // A start the daemon still runs (a held prompt, an agent coming up)
        // would make its session after one status pass: wait for it first
        // (bounded: a setup that hangs or a failed start stays pending).
        let settle = AwakeDeadline(seconds: 10)
        while !settle.passed, let st = try? await client.call(SulkyMethods.status),
              st.rows.contains(where: { r in
                  (r.workspace.startPending && [WorkspaceState.ready, WorkspaceState.settingUp].contains(r.workspace.state))
                      || r.session?.state == SessionState.starting
              }) {
            try? await Task.sleep(for: .milliseconds(50))
        }
        // Stop what runs, then look again until a pass finds nothing.
        let deadline = AwakeDeadline(seconds: 20)
        while !deadline.passed {
            guard let st = try? await client.call(SulkyMethods.status) else { break }
            let active = st.rows.filter { $0.session?.isActive == true || $0.session?.state == SessionState.starting }
            if active.isEmpty { break }
            for row in active {
                _ = try? await client.call(SulkyMethods.sessionStop, Target(workspace: row.ref))
            }
            try? await Task.sleep(for: .milliseconds(100))
        }
        // Terminals run in shims of their own and outlive the daemon: a
        // setup still waiting, a dev server, a shell. End them through the
        // API while the daemon is there to take their exit, then wait for
        // their processes (a terminal shim waits up to 10 s for that ack).
        if let st = try? await client.call(SulkyMethods.status) {
            for t in st.rows.flatMap(\.terminals) where t.running {
                _ = try? await client.call(SulkyMethods.terminalKill, TerminalID(id: t.id))
            }
        }
        let ended = AwakeDeadline(seconds: 12)
        while !ended.passed, await leftovers().contains(where: { $0.contains(" tshim ") }) {
            try? await Task.sleep(for: .milliseconds(100))
        }
        await client.close()
        await terminateDaemon()
        // The fake forge runs from this home's binaries too: it ends with
        // its stdin, before the check below counts it as left behind.
        await fakeGH?.stop()

        // No shim or fake agent of this home may outlive the test.
        // (A while loop: `for _ in 0..<n where …` would only skip the
        // sleep and still run pgrep n times, 6 s per test.)
        let gone = AwakeDeadline(seconds: 3)
        while !gone.passed, !(await leftovers()).isEmpty { try? await Task.sleep(for: .milliseconds(50)) }
        let left = await leftovers()
        if !left.isEmpty {
            FileHandle.standardError.write(Data("processes left behind in \(home): \(left)\n".utf8))
        }
        return left
    }

    /// SIGTERM to our own child, after checking it is the daemon of this home
    /// (running this home's binary, or else the one holding the socket).
    /// ps answers in milliseconds; lsof, which looks through every
    /// process's files (~0.3 s), runs only when ps does not settle it.
    private func terminateDaemon() async {
        guard let daemon, daemon.isRunning else { return }
        let pid = daemon.processIdentifier
        let command = (try? await Self.output("/bin/ps", ["-o", "command=", "-p", String(pid)])) ?? ""
        var ours = command.contains(bin + "/sulky")
        if !ours {
            let holders = (try? await Self.output("/usr/sbin/lsof", ["-t", socket])) ?? ""
            ours = holders.split(separator: "\n").compactMap { Int32($0) }.contains(pid)
        }
        if ours { kill(pid, SIGTERM) }
        let deadline = AwakeDeadline(seconds: 10)
        while daemon.isRunning && !deadline.passed { try? await Task.sleep(for: .milliseconds(50)) }
        if daemon.isRunning { kill(pid, SIGKILL) }
    }

    /// Processes of this home (pgrep on its unique path): `sulky shim` and
    /// `sulky tshim`, the fake agent and the fake forge from its binaries,
    /// and anything else whose command line names the home (a script).
    func leftovers() async -> [String] {
        let out = (try? await Self.output("/usr/bin/pgrep", ["-fl", home + "/"])) ?? ""
        return out.split(separator: "\n").map(String.init)
    }

    var daemonLog: String { (try? String(contentsOfFile: home + "/daemon-test.log", encoding: .utf8)) ?? "" }

    /// What the daemon would have told Notification Center: one line per
    /// osascript call (`-e display notification "…" with title "…"`).
    var osascriptLog: String { (try? String(contentsOfFile: home + "/osascript.log", encoding: .utf8)) ?? "" }

    // MARK: Config

    private func config() throws -> String {
        var daemon = options.daemon
        daemon["port_range"] = "[\(portRange.0), \(portRange.1)]"
        daemon["port_block"] = daemon["port_block"] ?? "10"
        var s = "[daemon]\n" + Self.keys(daemon)
        s += "\n[notify]\n" + Self.keys(options.notify)
        if let gh = fakeGH {
            s += "\n[forge.github]\napi_url = \(Self.q(gh.url))\nhosts   = [\"gh.test\"]\n"
        }
        s += "\n[harness.fake]\ncommand = [\(Self.q(bin + "/fakeagent"))]\nauth    = \(Self.q(options.harnessAuth))\n"
        if !options.harnessEnv.isEmpty {
            s += "env = { " + options.harnessEnv.sorted { $0.key < $1.key }.map { "\($0.key) = \(Self.q($0.value))" }.joined(separator: ", ") + " }\n"
        }
        if !options.harnessExtra.isEmpty { s += options.harnessExtra + "\n" }
        for (name, env) in options.extraHarnesses.sorted(by: { $0.key < $1.key }) {
            s += "\n[harness.\(name)]\ncommand = [\(Self.q(bin + "/fakeagent"))]\nauth    = \(Self.q(options.harnessAuth))\n"
            if !env.isEmpty {
                s += "env = { " + env.sorted { $0.key < $1.key }.map { "\($0.key) = \(Self.q($0.value))" }.joined(separator: ", ") + " }\n"
            }
            if let lines = options.extraHarnessLines[name], !lines.isEmpty { s += lines + "\n" }
        }
        for (i, p) in options.projects.enumerated() {
            s += "\n[project.\(p.id)]\n"
            if i == 0, !options.comment.isEmpty { s += options.comment + "\n" }
            s += "harness = \(Self.q(p.harness))\n"
            if !p.name.isEmpty { s += "name = \(Self.q(p.name))\n" }
            if !p.approvals.isEmpty { s += "approvals = \(Self.q(p.approvals))\n" }
            if !p.setup.isEmpty { s += "setup = \(Self.q(p.setup))\n" }
            if !p.run.isEmpty { s += "run = \(Self.q(p.run))\n" }
            if !p.teardown.isEmpty { s += "teardown = \(Self.q(p.teardown))\n" }
            if !p.copyFiles.isEmpty { s += "copy_files = [" + p.copyFiles.map(Self.q).joined(separator: ", ") + "]\n" }
            if !p.extra.isEmpty { s += p.extra + "\n" }
            for r in p.repos {
                s += "[[project.\(p.id).repo]]\nname = \(Self.q(r))\npath = \(Self.q(home + "/repos/" + r))\n"
            }
            for body in p.policies {
                s += "[[project.\(p.id).policy]]\n" + body + "\n"
            }
        }
        if !options.extraConfig.isEmpty { s += "\n" + options.extraConfig + "\n" }
        return s
    }

    /// Renders keys in a stable order; a value that looks like a TOML
    /// number, boolean or array is written as is, else quoted.
    private static func keys(_ m: [String: String]) -> String {
        m.sorted { $0.key < $1.key }.map { "\($0.key) = \(tomlValue($0.value))\n" }.joined()
    }

    private static func tomlValue(_ v: String) -> String {
        if v == "true" || v == "false" || v.hasPrefix("[") || Double(v) != nil { return v }
        return q(v)
    }

    /// A TOML basic string.
    static func q(_ s: String) -> String {
        "\"" + s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") + "\""
    }

    private var daemonEnv: [String: String] {
        var env = [
            "PATH": ProcessInfo.processInfo.environment["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin",
            "HOME": home,
            "SHELL": "/bin/sh",
            "TMPDIR": NSTemporaryDirectory(),
            "LANG": "C.UTF-8",
            "SULKY_HOME": home,
            "SULKY_TEST_KEYFILE": home + "/keys.json",
            "SULKY_TEST_LAUNCHD": "-",
            // No GitHub CLI to ask for a token: never the person's login.
            "SULKY_TEST_GH": "-",
            // No editor app of this Mac is found: a test that wants an editor
            // names one in [editor] (`Options.extraConfig`), or points this at
            // a folder of fake apps.
            "SULKY_TEST_EDITOR_APPS": "-",
            "GIT_TERMINAL_PROMPT": "0",
        ].merging(Self.gitEnv) { $1 }
        if options.notify["macos"] == "true", options.env["SULKY_TEST_OSASCRIPT"] == nil {
            let script = home + "/osascript.sh"
            try? "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \(home)/osascript.log\n".write(toFile: script, atomically: true, encoding: .utf8)
            chmod(script, 0o755)
            env["SULKY_TEST_OSASCRIPT"] = script
        }
        return env.merging(options.env) { $1 }
    }

    /// A git identity and no config of the person, for every git call of
    /// the fixture and the daemon.
    static let gitEnv: [String: String] = [
        "GIT_AUTHOR_NAME": "sulky test", "GIT_AUTHOR_EMAIL": "test@sulky.invalid",
        "GIT_COMMITTER_NAME": "sulky test", "GIT_COMMITTER_EMAIL": "test@sulky.invalid",
        "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
    ]

    private func touch(_ path: String) throws -> String {
        FileManager.default.createFile(atPath: path, contents: nil)
        return path
    }

    // MARK: Repos, files, keys

    /// Runs git in dir with the fixture's identity; returns its output.
    @discardableResult
    func git(_ dir: String, _ args: String...) async throws -> String {
        try await Self.run("/usr/bin/git", ["-C", dir] + args, env: Self.gitEnv)
    }

    /// A repository `home/repos/<name>` on main with one empty commit.
    func createRepo(_ name: String) async throws -> String {
        let dir = home + "/repos/" + name
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try await git(dir, "init", "-q", "-b", "main")
        try await git(dir, "commit", "-q", "--allow-empty", "-m", "init")
        return dir
    }

    /// Writes a text file under dir (subdirectories are created).
    func write(_ name: String, _ contents: String, in dir: String) throws {
        try writeBytes(name, Data(contents.utf8), in: dir)
    }

    func writeBytes(_ name: String, _ data: Data, in dir: String) throws {
        let path = dir + "/" + name
        try FileManager.default.createDirectory(atPath: (path as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
        try data.write(to: URL(fileURLWithPath: path))
    }

    /// `git add -A && git commit` in dir.
    func commit(in dir: String, _ message: String) async throws {
        try await git(dir, "add", "-A")
        try await git(dir, "commit", "-q", "-m", message)
    }

    /// Merges entries into keys.json, the keychain stand-in of the daemon
    /// (harness keys by harness name, `forge:github` for the token).
    func writeKeys(_ entries: [String: String]) throws {
        let path = home + "/keys.json"
        var all: [String: String] = [:]
        if let data = FileManager.default.contents(atPath: path), let old = try? JSONDecoder().decode([String: String].self, from: data) {
            all = old
        }
        all.merge(entries) { $1 }
        try JSONEncoder().encode(all).write(to: URL(fileURLWithPath: path))
        chmod(path, 0o600)
    }

    /// A free port outside the daemon's range.
    func freePort() -> Int {
        for _ in 0..<100 {
            let port = 30000 + Int.random(in: 0..<20000)
            if Self.canBind(port) { return port }
        }
        return 0
    }

    // MARK: helpers

    // Programs run in two forms. The synchronous one blocks its thread and
    // is for synchronous callers only (UI tests' helpers). Async code gets
    // the async overloads, which wait on a GCD thread: a test that blocks
    // holds either the main actor (the app's tests default to it), which
    // the models it watches need, or one of the cooperative pool's few
    // threads (one per core), which every other task needs. Both forms end
    // the program after `timeout` instead of waiting for ever.

    /// Runs a program; its output (stdout and stderr) when it exits 0.
    @discardableResult
    nonisolated static func run(_ exe: String, _ args: [String], cwd: String? = nil, env: [String: String]? = nil,
                                timeout: TimeInterval = 60) throws -> String {
        let r = try execute(exe, args, cwd: cwd, env: env, stderr: true, timeout: timeout)
        guard r.status == 0 else {
            throw FixtureError("\(exe) \(args.joined(separator: " ")): \(String(decoding: r.out, as: UTF8.self))")
        }
        return String(decoding: r.out, as: UTF8.self)
    }

    @discardableResult
    static func run(_ exe: String, _ args: [String], cwd: String? = nil, env: [String: String]? = nil,
                    timeout: TimeInterval = 60) async throws -> String {
        try await offPool { try run(exe, args, cwd: cwd, env: env, timeout: timeout) }
    }

    /// A program's stdout, whatever its exit status.
    nonisolated static func output(_ exe: String, _ args: [String], timeout: TimeInterval = 20) throws -> String {
        String(decoding: try execute(exe, args, cwd: nil, env: nil, stderr: false, timeout: timeout).out, as: UTF8.self)
    }

    static func output(_ exe: String, _ args: [String], timeout: TimeInterval = 20) async throws -> String {
        try await offPool { try output(exe, args, timeout: timeout) }
    }

    /// Runs blocking work on a GCD thread and waits for it there.
    nonisolated static func offPool<T: Sendable>(_ work: @escaping @Sendable () throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { c in
            DispatchQueue.global(qos: .userInitiated).async { c.resume(with: Result(catching: work)) }
        }
    }

    private nonisolated static func execute(_ exe: String, _ args: [String], cwd: String?, env: [String: String]?,
                                           stderr: Bool, timeout: TimeInterval) throws -> (status: Int32, out: Data) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = args
        if let cwd { p.currentDirectoryURL = URL(fileURLWithPath: cwd) }
        if let env { p.environment = ProcessInfo.processInfo.environment.merging(env) { $1 } }
        let pipe = Pipe()
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = pipe
        p.standardError = stderr ? pipe : FileHandle.nullDevice
        let exited = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in exited.signal() }
        try p.run()
        // Read while it runs (a full pipe would stop it), chunk by chunk:
        // EOF may never come when a grandchild keeps the pipe open, and
        // what came before it is kept (DaemonService.run).
        let out = FixtureOutput()
        let drained = DispatchSemaphore(value: 0)
        let reader = pipe.fileHandleForReading
        DispatchQueue.global(qos: .userInitiated).async {
            while true {
                let chunk = reader.availableData
                if chunk.isEmpty { break }
                out.append(chunk)
            }
            drained.signal()
        }
        if exited.wait(timeout: .now() + timeout) == .timedOut {
            p.terminate()
            _ = exited.wait(timeout: .now() + 2)
            throw FixtureError("\(exe) \(args.joined(separator: " ")): still running after \(Int(timeout)) s")
        }
        _ = drained.wait(timeout: .now() + 2)
        return (p.terminationStatus, out.get())
    }

    /// Connects once to see whether the daemon listens.
    static func probe(_ path: String) throws -> Bool {
        let fd = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        defer { Darwin.close(fd) }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        let rc = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        return rc == 0
    }

    /// A range of 100 ports whose block bases (every 10th) are free now.
    static func freePortRange() throws -> (Int, Int) {
        for _ in 0..<100 {
            let from = 20000 + Int.random(in: 0..<400) * 100
            var free = true
            for port in stride(from: from, to: from + 100, by: 10) where free {
                free = canBind(port)
            }
            if free { return (from, from + 99) }
        }
        throw FixtureError("no free port range")
    }

    private static func canBind(_ port: Int) -> Bool {
        let fd = Darwin.socket(AF_INET, SOCK_STREAM, 0)
        defer { Darwin.close(fd) }
        var addr = sockaddr_in()
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = in_port_t(UInt16(port).bigEndian)
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        return withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        } == 0
    }
}

/// A program's output, read on another thread (DaemonFixture.execute).
private nonisolated final class FixtureOutput: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()
    func append(_ d: Data) { lock.lock(); data.append(d); lock.unlock() }
    func get() -> Data { lock.lock(); defer { lock.unlock() }; return data }
}

/// The shared binaries of this process (DaemonFixture.binaries).
nonisolated(unsafe) private var fixtureBinDir: String?
nonisolated(unsafe) private var fixtureBinOwned = false

/// The fake GitHub (internal/forge/forgetest) as a process: it prints its
/// URL first and ends when its stdin closes. Steered over `/_control/`.
final class FakeGH: @unchecked Sendable {
    static let token = "gh-test-token"
    static let user = "octo"
    static let owner = "acme"

    let url: String
    private let process: Process
    private let stdin: Pipe

    /// Blocks until fakegh printed its URL: async callers run it off the
    /// pool (`DaemonFixture.offPool`).
    nonisolated init(binary: String) throws {
        process = Process()
        process.executableURL = URL(fileURLWithPath: binary)
        stdin = Pipe()
        process.standardInput = stdin
        let out = Pipe()
        process.standardOutput = out
        process.standardError = FileHandle.standardError
        try process.run()
        var line = Data()
        while !line.contains(UInt8(ascii: "\n")) {
            let b = out.fileHandleForReading.readData(ofLength: 1)
            if b.isEmpty { throw FixtureError("fakegh ended before printing its URL") }
            line.append(b)
        }
        url = String(decoding: line, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    func stop() async {
        try? stdin.fileHandleForWriting.close()
        let deadline = AwakeDeadline(seconds: 5)
        while process.isRunning && !deadline.passed { try? await Task.sleep(for: .milliseconds(20)) }
        if process.isRunning { process.terminate() }
    }

    /// One control call; the body is JSON.
    @discardableResult
    func control(_ what: String, _ body: [String: Any] = [:], method: String = "POST") async throws -> Data {
        var req = URLRequest(url: URL(string: url + "/_control/" + what)!)
        req.httpMethod = method
        if method == "POST" {
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let (data, resp) = try await URLSession.shared.data(for: req)
        guard let code = (resp as? HTTPURLResponse)?.statusCode, code == 200 else {
            throw FixtureError("fakegh control \(what): \(String(decoding: data, as: UTF8.self))")
        }
        return data
    }

    /// The state of every commit's checks: "" (none), pending, success or failure.
    func setChecks(_ state: String) async throws { try await control("checks", ["state": state]) }
    func setMerged(_ merged: Bool) async throws { try await control("merged", ["merged": merged]) }
    func setUnmergeable(_ unmergeable: Bool) async throws { try await control("mergeable", ["unmergeable": unmergeable]) }
    func setDraft(repo: String, number: Int, draft: Bool) async throws {
        try await control("draft", ["repo": repo, "number": number, "draft": draft])
    }
    func setBare(repo: String, path: String) async throws { try await control("bare", ["repo": repo, "path": path]) }
    /// Holds every request that creates a pull request for `ms` milliseconds (0 turns it off).
    func setDelay(ms: Int) async throws { try await control("delay", ["ms": ms]) }

    /// The pull requests created for a repo (number, title, body, base, head.ref, draft).
    func pulls(_ repo: String) async throws -> [[String: Any]] {
        let data = try await control("pulls?repo=" + repo, method: "GET")
        return (try JSONSerialization.jsonObject(with: data) as? [[String: Any]]) ?? []
    }
}

nonisolated struct FixtureError: Error, CustomStringConvertible {
    let description: String
    init(_ d: String) { description = d }
}

/// A deadline that counts only time the Mac is awake: `SuspendingClock`
/// stops while it sleeps (`ContinuousClock` and `Date` go on). A machine
/// that sleeps mid-wait otherwise runs out of time while nothing could
/// run: the daemon came up after its 15 s had passed during sleep.
struct AwakeDeadline {
    private let end: SuspendingClock.Instant

    init(_ timeout: Duration) { end = SuspendingClock().now + timeout }
    init(seconds: Double) { self.init(.milliseconds(Int(seconds * 1000))) }

    var passed: Bool { SuspendingClock().now >= end }
}

/// Polls cond every 50 ms until it holds or the timeout passes.
func eventually(_ what: String, timeout: Duration = .seconds(10), _ cond: () async throws -> Bool) async throws {
    let deadline = AwakeDeadline(timeout)
    while !deadline.passed {
        if (try? await cond()) == true { return }
        try await Task.sleep(for: .milliseconds(50))
    }
    throw FixtureError("timed out after \(timeout): \(what)")
}
