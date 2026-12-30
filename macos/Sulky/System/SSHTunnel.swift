import AppKit
import Darwin
import Foundation
import Network
import SulkyKit

/// The app's own ssh connection to a daemon on another machine, and the
/// socket forward the app dials (board 805).
///
/// One control master runs under `sulky ssh-guard`, whose stdin is a pipe
/// the app holds: when the app goes, even killed, the guard ends ssh. The
/// master forwards nothing from the person's config; once it runs, a mux
/// client adds the one forward, `<local socket>:<remote socket>`
/// (`SSHCommand`). ssh asks its questions through `sulky ssh-askpass` and
/// the app's `AskpassServer`: a new host key becomes the sheet of board 115,
/// a security key the touch panel, and a passphrase, PIN or password a
/// needs-you state; the only answer the app ever gives is "yes" to a host key
/// the person trusted.
///
/// One attempt runs at a time, serialised by `generation`: a new attempt,
/// Reconnect or a stop bumps it, which ends every client of the old one and
/// makes its steps return. Failures go into `ReconnectPolicy`: what time can
/// fix is tried again, what needs the person waits for Reconnect. A wake or
/// a network change first probes the running connection and starts again
/// only when the probe fails.
@MainActor @Observable final class SSHTunnel {
    enum Phase: Equatable {
        /// No external daemon over SSH.
        case idle
        /// An attempt runs: master, its check, `$HOME`, the forward.
        case connecting
        /// The forward runs; the app dials the local socket.
        case ready
        /// Down; the next try is at `next`.
        case waiting(Problem, next: Date)
        /// Down while the network is away; tried again when it returns.
        case paused(Problem)
        /// Down until the person acts and presses Reconnect.
        case needsYou(Problem)
    }

    /// Why the connection is down.
    struct Problem: Equatable {
        /// What ssh's words mean; nil for a problem of the app's own (a
        /// directory that is not ours, the helper missing, a bad host).
        var failure: SSHFailure?
        /// The line to show, verbatim in mono: ssh's last, or the app's own.
        var line: String
        /// ssh's whole warning, for a changed host key.
        var block: String? = nil
    }

    /// ssh's question about a host key it does not know yet (board 115).
    struct HostKeyQuestion: Identifiable, Equatable {
        let id: Int
        let keyType: String
        let otherTypesKnown: Bool
        /// ssh's prompt, verbatim.
        let text: String
    }

    /// ssh waits for a touch of a security key.
    struct Presence: Equatable {
        let id: Int
        let keyType: String?
    }

    private(set) var phase: Phase = .idle
    /// The host as configured (the ssh alias).
    private(set) var host = ""
    private(set) var hostKeyQuestion: HostKeyQuestion?
    private(set) var presence: Presence?
    /// The forward runs but the far end refused the socket ("open failed"):
    /// no daemon listens there. Cleared when the feed connects.
    private(set) var daemonNotRunning = false

    /// Called after every change of `phase` and when a host key question
    /// arrives (AppModel starts or stops its feed, brings the window front).
    @ObservationIgnored var onChange: (() -> Void)?

    @ObservationIgnored private var remote = ""
    @ObservationIgnored private var local = ""
    @ObservationIgnored private var control = ""
    @ObservationIgnored private var policy = ReconnectPolicy()
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var master: Master?
    @ObservationIgnored private var retiring: [Master] = []
    @ObservationIgnored private var clients: Set<Process> = []
    @ObservationIgnored private var retryTask: Task<Void, Never>?
    @ObservationIgnored private var nudgeTask: Task<Void, Never>?
    @ObservationIgnored private var askpass: AskpassServer?
    /// What an askpass prompt of this attempt said ssh needs (a passphrase,
    /// PIN or password): it wins over ssh's last line.
    @ObservationIgnored private var askpassFailure: Problem?
    @ObservationIgnored private var activity: NSObjectProtocol?
    @ObservationIgnored private var pathMonitor: NWPathMonitor?
    @ObservationIgnored private var pathSatisfied: Bool?
    @ObservationIgnored private var wakeObserver: NSObjectProtocol?

    private nonisolated static let uid = UInt32(getuid())
    /// How long the master may take to answer `-O check`, not counting the
    /// time a question waits for the person.
    private static let readyTimeout: Duration = .seconds(15)

    /// Where the local end lives for a host and remote socket.
    nonisolated static func localSocket(host: String, remote: String) -> String {
        SSHCommand.localSocket(uid: uid, host: host, remote: remote)
    }

    var waitingOnPerson: Bool { hostKeyQuestion != nil || presence != nil }

    var isReady: Bool { phase == .ready }

    /// The local end of the forward; empty before the first `connect`.
    var localSocket: String { local }

    // MARK: What the app calls

    /// Starts the connection to `host` afresh: the policy starts over and
    /// any running attempt or master ends first.
    func connect(host: String, remote: String) {
        let remote = remote.isEmpty ? SSHCommand.defaultRemoteSocket : remote
        self.host = host
        self.remote = remote
        local = SSHCommand.localSocket(uid: Self.uid, host: host, remote: remote)
        control = SSHCommand.controlPath(uid: Self.uid, host: host, remote: remote)
        policy.reset()
        watch()
        if let problem = SSHCommand.validate(host: host, remote: remote) {
            generation += 1
            retryTask?.cancel()
            killClients()
            Task { await retireMaster() }
            set(.needsYou(Problem(failure: nil, line: Self.words(problem))))
            return
        }
        attempt()
    }

    /// Reconnect: the same host, the policy from its first step.
    func reconnect() {
        guard !host.isEmpty else { return }
        connect(host: host, remote: remote)
    }

    /// Ends the connection for good (the setting changed).
    func stop() {
        generation += 1
        retryTask?.cancel()
        nudgeTask?.cancel()
        killClients()
        hostKeyQuestion = nil
        presence = nil
        unwatch()
        Task { await retireMaster() }
        set(.idle)
    }

    /// At Quit: SIGTERM to every ssh, synchronously, and the sockets go.
    /// No `-O exit`: the app does not wait for anything while it ends.
    func terminateNow() {
        generation += 1
        for m in [master].compactMap({ $0 }) + retiring {
            kill(m.process.processIdentifier, SIGTERM)
            try? m.lifeline.close()
        }
        for p in clients where p.isRunning { kill(p.processIdentifier, SIGTERM) }
        askpass?.stop()
        if !local.isEmpty { unlink(local) }
    }

    /// The person's answer to the host key sheet.
    func answerHostKey(trust: Bool) {
        guard let q = hostKeyQuestion else { return }
        hostKeyQuestion = nil
        askpass?.answer(q.id, yes: trust)
    }

    /// Cancel on the security key panel: the attempt ends and waits for
    /// Reconnect.
    func cancelPresence() {
        guard let p = presence else { return }
        presence = nil
        askpass?.close(p.id)
        generation += 1
        killClients()
        Task { await retireMaster() }
        set(.needsYou(Problem(failure: nil, line: String(localized: "cancelled while ssh waited for the security key", comment: "SSH tunnel: the person cancelled the touch panel"))))
    }

    /// The feed reached the daemon: the far end's socket answers.
    func noteDaemonAnswered() {
        if daemonNotRunning { daemonNotRunning = false }
    }

    // MARK: One attempt

    private enum Stop: Error {
        /// A newer generation took over: return quietly.
        case superseded
        case problem(Problem)
    }

    private func attempt() {
        retryTask?.cancel()
        generation += 1
        let gen = generation
        killClients()
        askpassFailure = nil
        daemonNotRunning = false
        hostKeyQuestion = nil
        presence = nil
        set(.connecting)
        Task { await run(gen) }
    }

    private func run(_ gen: Int) async {
        do {
            try prepareDirectory()
            try prepareAskpass()
            await retireMaster()
            try live(gen)
            // A master an earlier app left (a crash before its guard saw
            // it) and the dead socket files: a dead control socket would
            // make the new master run without multiplexing.
            _ = await client(SSHCommand.clientArguments(control: control, host: host, operation: ["-O", "exit"]), timeout: 3)
            try live(gen)
            unlink(control)
            unlink(local)
            removeOldLayout()
            let config = await client(["-G", "--", host], timeout: 5)
            try live(gen)
            let m = try startMaster(strictYes: SSHCommand.strictKeepsYes(sshG: config.out))
            try await awaitMaster(m, gen)
            let resolved = try await resolveRemote(m, gen)
            let forward = await client(SSHCommand.clientArguments(control: control, host: host, operation: SSHCommand.forward(local: local, remote: resolved)), timeout: 10)
            try live(gen)
            guard forward.status == 0 else { throw Stop.problem(await problem(m, client: forward)) }
            policy.connected(at: AppClock.now)
            set(.ready)
        } catch Stop.superseded {
            return
        } catch Stop.problem(let p) {
            guard gen == generation else { return }
            generation += 1
            let next = generation
            killClients()
            await retireMaster()
            guard next == generation else { return }
            failed(p)
        } catch {
            guard gen == generation else { return }
            failed(Problem(failure: nil, line: String(describing: error)))
        }
    }

    private func live(_ gen: Int) throws {
        if gen != generation { throw Stop.superseded }
    }

    /// Polls `-O check` until it names the new master (a child of its
    /// guard), the master ends, or `readyTimeout` passes outside of the
    /// time a question waits for the person.
    private func awaitMaster(_ m: Master, _ gen: Int) async throws {
        let clock = ContinuousClock()
        var waited: Duration = .zero
        while true {
            try live(gen)
            if m.ended { throw Stop.problem(await problem(m, client: nil)) }
            let start = clock.now
            let personBefore = waitingOnPerson
            let check = await client(SSHCommand.clientArguments(control: control, host: host, operation: ["-O", "check"]), timeout: 3)
            try live(gen)
            if check.status == 0, let pid = SSHCommand.masterPID(check: check.err + check.out),
               Self.parentPID(of: pid) == m.process.processIdentifier {
                return
            }
            try? await Task.sleep(for: .milliseconds(200))
            if !personBefore && !waitingOnPerson { waited += clock.now - start }
            if waited >= Self.readyTimeout {
                throw Stop.problem(Problem(failure: .timeout, line: SSHFailure.lastLine(m.stderr)
                    ?? String(localized: "ssh to \(host) did not come up within 15 s", comment: "SSH tunnel")))
            }
        }
    }

    /// The remote socket with `~/` replaced by the far end's `$HOME`,
    /// asked over the master.
    private func resolveRemote(_ m: Master, _ gen: Int) async throws -> String {
        if !remote.hasPrefix("~/") { return remote }
        let r = await client(SSHCommand.clientArguments(control: control, host: host, command: #"printf %s "$HOME""#), timeout: 10)
        try live(gen)
        guard r.status == 0 else { throw Stop.problem(await problem(m, client: r)) }
        guard let path = SSHCommand.resolve(remote: remote, home: r.out) else {
            throw Stop.problem(Problem(failure: nil, line: String(localized: "\(host) reports no usable home for \(remote)", comment: "SSH tunnel")))
        }
        return path
    }

    /// Why an attempt failed: an askpass prompt's need first, then the
    /// master's words if it ended, else the client's.
    private func problem(_ m: Master, client: Output?) async -> Problem {
        if let askpassFailure { return askpassFailure }
        if !m.ended {
            // A client failed because the master is going: let it end.
            try? await Task.sleep(for: .milliseconds(300))
        }
        if m.ended {
            // The last stderr may still be in the pipe.
            try? await Task.sleep(for: .milliseconds(100))
            return Self.problem(stderr: m.stderr)
        }
        return Self.problem(stderr: client?.err ?? "")
    }

    private static func problem(stderr: String) -> Problem {
        let failure = SSHFailure.classify(stderr)
        let line = SSHFailure.lastLine(stderr) ?? String(localized: "ssh ended without saying why", comment: "SSH tunnel")
        let block = failure == .hostKeyChanged ? stderr.trimmingCharacters(in: .whitespacesAndNewlines) : nil
        return Problem(failure: failure, line: line, block: block)
    }

    /// A failed attempt or a dropped connection: try again later, or wait
    /// for the person.
    private func failed(_ p: Problem) {
        hostKeyQuestion = nil
        presence = nil
        if let f = p.failure { policy.failed(f) }
        guard !(p.failure?.needsPerson ?? true) else {
            set(.needsYou(p))
            return
        }
        guard let delay = policy.nextDelay() else {
            set(.paused(p))
            return
        }
        let c = delay.components
        set(.waiting(p, next: AppClock.now.addingTimeInterval(Double(c.seconds) + Double(c.attoseconds) / 1e18)))
        let gen = generation
        retryTask = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard let self, !Task.isCancelled, gen == generation, case .waiting = phase else { return }
            attempt()
        }
    }

    private func set(_ p: Phase) {
        let changed = p != phase
        phase = p
        switch p {
        case .connecting, .waiting: beginActivity()
        default: endActivity()
        }
        if changed { onChange?() }
    }

    // MARK: The master

    /// One guard and the ssh master it runs.
    nonisolated final class Master: @unchecked Sendable {
        let process: Process
        let lifeline: FileHandle
        private let lock = NSLock()
        private var tail = StderrTail()
        private var done = false

        init(process: Process, lifeline: FileHandle) {
            self.process = process
            self.lifeline = lifeline
        }

        var stderr: String { lock.withLock { tail.text } }
        var ended: Bool { lock.withLock { done } }
        func append(_ d: Data) { lock.withLock { tail.append(d) } }
        func end() { lock.withLock { done = true } }
    }

    private func startMaster(strictYes: Bool) throws -> Master {
        let helper = DaemonService.helperURL
        guard FileManager.default.isExecutableFile(atPath: helper.path) else {
            throw Stop.problem(Problem(failure: nil, line: String(localized: "the bundled sulky helper is missing: \(helper.path)", comment: "SSH tunnel")))
        }
        let p = Process()
        p.executableURL = helper
        p.arguments = ["ssh-guard", "--", SSHCommand.ssh]
            + SSHCommand.masterArguments(control: control, host: host, strictYes: strictYes, knownHosts: Self.testKnownHosts)
        // The inherited environment keeps SSH_AUTH_SOCK; the additions send
        // ssh's questions to the app.
        var env = ProcessInfo.processInfo.environment
        if let askpass {
            env["SSH_ASKPASS"] = askpassScript
            env["SSH_ASKPASS_REQUIRE"] = "force"
            env["SULKY_ASKPASS_SOCKET"] = askpass.path
            env["SULKY_ASKPASS_TOKEN"] = askpass.token
        }
        p.environment = env
        let lifeline = Pipe()
        let err = Pipe()
        p.standardInput = lifeline
        p.standardOutput = FileHandle.nullDevice
        p.standardError = err
        let m = Master(process: p, lifeline: lifeline.fileHandleForWriting)
        // Drained all the time: a master that runs for days and logs every
        // refused dial must never block on a full pipe.
        err.fileHandleForReading.readabilityHandler = { [weak self] h in
            let d = h.availableData
            guard !d.isEmpty else {
                h.readabilityHandler = nil
                return
            }
            m.append(d)
            if String(decoding: d, as: UTF8.self).contains("open failed") {
                Task { @MainActor in self?.sawOpenFailed(m) }
            }
        }
        p.terminationHandler = { [weak self] _ in
            m.end()
            Task { @MainActor in self?.masterEnded(m) }
        }
        do {
            try p.run()
        } catch {
            throw Stop.problem(Problem(failure: nil, line: error.localizedDescription))
        }
        try? lifeline.fileHandleForReading.close()
        try? err.fileHandleForWriting.close()
        master = m
        return m
    }

    /// The master ended. While connecting, the attempt sees it; once ready
    /// it is a drop.
    private func masterEnded(_ m: Master) {
        retiring.removeAll { $0 === m }
        guard m === master else { return }
        master = nil
        guard phase == .ready else { return }
        policy.dropped(at: AppClock.now)
        generation += 1
        killClients()
        let gen = generation
        Task {
            try? await Task.sleep(for: .milliseconds(100))
            guard gen == generation else { return }
            failed(Self.problem(stderr: m.stderr))
        }
    }

    private func sawOpenFailed(_ m: Master) {
        guard m === master, phase == .ready, !daemonNotRunning else { return }
        daemonNotRunning = true
    }

    /// Ends the current master and waits until its guard is gone (at most
    /// 5 s: the guard's own SIGKILL follows 3 s after the lifeline closed).
    private func retireMaster() async {
        guard let m = master else { return }
        master = nil
        retiring.append(m)
        if m.process.isRunning { m.process.terminate() }
        try? m.lifeline.close()
        let clock = ContinuousClock()
        let deadline = clock.now + .seconds(5)
        while !m.ended, clock.now < deadline {
            try? await Task.sleep(for: .milliseconds(50))
        }
    }

    // MARK: Clients

    private struct Output {
        var status: Int32
        var out: String
        var err: String
    }

    private nonisolated final class Collected: @unchecked Sendable {
        private let lock = NSLock()
        private var out = Data()
        private var err = Data()
        func add(_ d: Data, err isErr: Bool) { lock.withLock { if isErr { err.append(d) } else { out.append(d) } } }
        var texts: (String, String) { lock.withLock { (String(decoding: out, as: UTF8.self), String(decoding: err, as: UTF8.self)) } }
    }

    /// Runs `/usr/bin/ssh` with `args`, ended after `timeout` or when the
    /// generation changes (`killClients`).
    private func client(_ args: [String], timeout: TimeInterval) async -> Output {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: SSHCommand.ssh)
        p.arguments = args
        p.standardInput = FileHandle.nullDevice
        let out = Pipe(), err = Pipe()
        p.standardOutput = out
        p.standardError = err
        let collected = Collected()
        out.fileHandleForReading.readabilityHandler = { h in collected.add(h.availableData, err: false) }
        err.fileHandleForReading.readabilityHandler = { h in collected.add(h.availableData, err: true) }
        let result: Output = await withCheckedContinuation { cont in
            p.terminationHandler = { p in
                out.fileHandleForReading.readabilityHandler = nil
                err.fileHandleForReading.readabilityHandler = nil
                // What was written before the exit and not yet handed over.
                collected.add((try? out.fileHandleForReading.readToEnd()) ?? Data(), err: false)
                collected.add((try? err.fileHandleForReading.readToEnd()) ?? Data(), err: true)
                let (o, e) = collected.texts
                cont.resume(returning: Output(status: p.terminationStatus, out: o, err: e))
            }
            do {
                try p.run()
            } catch {
                cont.resume(returning: Output(status: -1, out: "", err: error.localizedDescription))
                return
            }
            try? out.fileHandleForWriting.close()
            try? err.fileHandleForWriting.close()
            clients.insert(p)
            Task { [weak p] in
                try? await Task.sleep(for: .seconds(timeout))
                if let p, p.isRunning { p.terminate() }
            }
        }
        clients.remove(p)
        return result
    }

    private func killClients() {
        for p in clients where p.isRunning { p.terminate() }
        clients.removeAll()
    }

    // MARK: Files

    /// `/tmp/sulky-<uid>/`, made when missing; it must be a real directory
    /// of this user (lstat: no symlink), mode 0700.
    private func prepareDirectory() throws {
        let dir = SSHCommand.directory(uid: Self.uid)
        var st = stat()
        if lstat(dir, &st) != 0 {
            guard errno == ENOENT, mkdir(dir, 0o700) == 0, lstat(dir, &st) == 0 else {
                throw Stop.problem(Problem(failure: nil, line: String(localized: "cannot make \(dir): \(String(cString: strerror(errno)))", comment: "SSH tunnel")))
            }
        }
        guard st.st_mode & S_IFMT == S_IFDIR, st.st_uid == getuid() else {
            throw Stop.problem(Problem(failure: nil, line: String(localized: "\(dir) is not a directory of yours – remove it and reconnect", comment: "SSH tunnel")))
        }
        if st.st_mode & 0o777 != 0o700, chmod(dir, 0o700) != 0 {
            throw Stop.problem(Problem(failure: nil, line: String(localized: "cannot make \(dir) private: \(String(cString: strerror(errno)))", comment: "SSH tunnel")))
        }
    }

    /// The askpass server, and the script ssh runs as SSH_ASKPASS: ssh
    /// passes only the prompt, so the script adds the subcommand.
    private func prepareAskpass() throws {
        if askpass == nil {
            askpass = try AskpassServer(
                path: SSHCommand.askpassSocket(uid: Self.uid, pid: getpid()),
                onQuestion: { [weak self] q in Task { @MainActor in self?.asked(q) } },
                onClosed: { [weak self] id in Task { @MainActor in self?.questionClosed(id) } }
            )
        }
        let helper = DaemonService.helperURL.path.replacingOccurrences(of: "'", with: #"'\''"#)
        let script = "#!/bin/sh\nexec '\(helper)' ssh-askpass \"$@\"\n"
        let tmp = askpassScript + ".tmp"
        guard FileManager.default.createFile(atPath: tmp, contents: Data(script.utf8), attributes: [.posixPermissions: 0o700]),
              rename(tmp, askpassScript) == 0
        else {
            throw Stop.problem(Problem(failure: nil, line: String(localized: "cannot write \(askpassScript)", comment: "SSH tunnel")))
        }
    }

    private var askpassScript: String { SSHCommand.directory(uid: Self.uid) + "/askpass" }

    /// The earlier app's `/tmp/sulky-<uid>-<host>.sock`, if it is a socket
    /// of this user.
    private func removeOldLayout() {
        let old = SSHCommand.oldLayoutSocket(uid: Self.uid, host: host)
        var st = stat()
        if lstat(old, &st) == 0, st.st_mode & S_IFMT == S_IFSOCK, st.st_uid == getuid() { unlink(old) }
    }

    /// A known_hosts file of the UI test's own, so the host key sheet shows
    /// against this Mac's sshd. Only in a debug build driven by a UI test.
    private static var testKnownHosts: String? {
        #if DEBUG
        guard AppRuntime.isUITesting, let v = ProcessInfo.processInfo.environment["SULKY_TEST_KNOWN_HOSTS"], !v.isEmpty else { return nil }
        return v
        #else
        return nil
        #endif
    }

    // MARK: Questions

    private func asked(_ q: AskpassServer.Question) {
        guard phase == .connecting, master != nil else {
            askpass?.answer(q.id, yes: false)
            return
        }
        switch AskpassPrompt.classify(prompt: q.prompt, hint: q.hint.isEmpty ? nil : q.hint) {
        case let .newHostKey(_, keyType, _, otherTypesKnown, text):
            hostKeyQuestion = HostKeyQuestion(id: q.id, keyType: keyType, otherTypesKnown: otherTypesKnown, text: text)
            onChange?()
        case let .presence(text):
            presence = Presence(id: q.id, keyType: SSHCommand.presenceKeyType(text))
        case let .passphrase(text):
            askpassFailure = Problem(failure: .passphraseNeeded, line: text.trimmingCharacters(in: .whitespacesAndNewlines))
            askpass?.answer(q.id, yes: false)
        case let .pin(text):
            askpassFailure = Problem(failure: .pinNeeded, line: text.trimmingCharacters(in: .whitespacesAndNewlines))
            askpass?.answer(q.id, yes: false)
        case let .password(text):
            askpassFailure = Problem(failure: .passwordNeeded, line: text.trimmingCharacters(in: .whitespacesAndNewlines))
            askpass?.answer(q.id, yes: false)
        case .otherConfirm, .unknown:
            askpass?.answer(q.id, yes: false)
        }
    }

    /// The helper hung up (ssh gave up or the key was touched).
    private func questionClosed(_ id: Int) {
        if hostKeyQuestion?.id == id { hostKeyQuestion = nil }
        if presence?.id == id { presence = nil }
    }

    // MARK: Network and wake

    private func watch() {
        if pathMonitor == nil {
            let monitor = NWPathMonitor()
            monitor.pathUpdateHandler = { [weak self] path in
                let satisfied = path.status == .satisfied
                Task { @MainActor in self?.pathChanged(satisfied: satisfied) }
            }
            monitor.start(queue: DispatchQueue(label: "io.sulky.tunnel.path"))
            pathMonitor = monitor
        }
        if wakeObserver == nil {
            wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.didWakeNotification, object: nil, queue: .main) { [weak self] _ in
                Task { @MainActor in self?.nudge() }
            }
        }
    }

    private func unwatch() {
        pathMonitor?.cancel()
        pathMonitor = nil
        pathSatisfied = nil
        if let wakeObserver { NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver) }
        wakeObserver = nil
    }

    private func pathChanged(satisfied: Bool) {
        let was = pathSatisfied
        pathSatisfied = satisfied
        // The monitor's first report is the state at start, not a change.
        guard let was, was != satisfied || satisfied else { return }
        policy.paused = !satisfied
        if !satisfied {
            nudgeTask?.cancel()
            if case .waiting(let p, _) = phase {
                retryTask?.cancel()
                set(.paused(p))
            }
            return
        }
        nudge()
    }

    /// After a wake or a network change, debounced: probe a running
    /// connection, try a waiting one at once.
    private func nudge() {
        nudgeTask?.cancel()
        nudgeTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard let self, !Task.isCancelled, pathSatisfied != false else { return }
            switch phase {
            case .ready: await probe()
            case .waiting, .paused: attempt()
            case .idle, .connecting, .needsYou: break
            }
        }
    }

    /// Whether the master still runs and the far end still answers: `-O
    /// check` names our master, and `true` runs over it within 5 s. A
    /// failed probe starts again at once.
    private func probe() async {
        guard phase == .ready, let m = master else { return }
        let gen = generation
        let check = await client(SSHCommand.clientArguments(control: control, host: host, operation: ["-O", "check"]), timeout: 3)
        var ok = check.status == 0
            && SSHCommand.masterPID(check: check.err + check.out).flatMap(Self.parentPID(of:)) == m.process.processIdentifier
        if ok {
            ok = await client(SSHCommand.clientArguments(control: control, host: host, command: "true"), timeout: 5).status == 0
        }
        guard gen == generation, phase == .ready, !ok else { return }
        policy.dropped(at: AppClock.now)
        attempt()
    }

    // MARK: App Nap

    /// Keeps the retry timers on time while the app is in the background.
    private func beginActivity() {
        guard activity == nil else { return }
        activity = ProcessInfo.processInfo.beginActivity(options: [.userInitiatedAllowingIdleSystemSleep], reason: "Reconnecting to the daemon over SSH")
    }

    private func endActivity() {
        guard let activity else { return }
        ProcessInfo.processInfo.endActivity(activity)
        self.activity = nil
    }

    // MARK: Helpers

    /// The parent of a process (the master's guard), or nil.
    private nonisolated static func parentPID(of pid: Int32) -> Int32? {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        guard sysctl(&mib, 4, &info, &size, nil, 0) == 0, size > 0 else { return nil }
        return info.kp_eproc.e_ppid
    }

    private static func words(_ p: SSHCommand.Problem) -> String {
        switch p {
        case .emptyHost: String(localized: "no host", comment: "SSH tunnel: the host field is empty")
        case .hostLooksLikeOption: String(localized: "a host cannot start with -", comment: "SSH tunnel")
        case .hostHasSpace: String(localized: "a host cannot hold spaces", comment: "SSH tunnel")
        case .remoteHasColon: String(localized: "the remote socket cannot hold a colon", comment: "SSH tunnel")
        case .remoteNotAbsolute: String(localized: "the remote socket must start with / or ~/", comment: "SSH tunnel")
        }
    }
}
