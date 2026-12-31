import Foundation
import Observation
import SulkyKit

/// What the setup runner reaches for outside itself: the host through the
/// app's ssh connection, the release on GitHub, the archive on this Mac.
/// The app wires the real ones (`live`); the tests fake all of them.
struct HostSetupEnvironment {
    var host: String
    /// This app's sulky (git describe): the release the host gets.
    var appVersion: String
    /// The absolute binary path an earlier setup remembered.
    var remembered: String?
    /// The daemon the app reaches on the host already speaks this app's API.
    var daemonMatches: Bool
    /// Sessions running on the host now; they survive the restart.
    var agents: Int
    /// A command on the host, with a file as its stdin.
    var shell: (String, URL?) async -> HostShellResult
    var fetchText: (URL) async throws -> String
    var download: (URL, @escaping @Sendable (Int64, Int64?) -> Void) async throws -> URL
    var unpack: (URL, String) throws -> URL
    var discard: (URL?) -> Void
    /// The absolute path of the installed binary.
    var remember: (String) -> Void
    /// Connects the app to the daemon again (after the service restarted).
    var reconnect: () -> Void

    /// The real one for a host over the app's own ssh connection.
    @MainActor static func live(host: String, remote: String, appVersion: String, remembered: String?, daemonMatches: Bool, agents: Int,
                                remember: @escaping (String) -> Void, reconnect: @escaping () -> Void) -> HostSetupEnvironment {
        let exec = SSHTunnel.exec(host: host, remote: remote)
        return HostSetupEnvironment(
            host: host, appVersion: appVersion, remembered: remembered, daemonMatches: daemonMatches, agents: agents,
            shell: { command, input in await exec.run(command, input: input, timeout: command.contains("install") ? 120 : 60) },
            fetchText: { try await ReleaseFetch.text($0) },
            download: { url, progress in try await ReleaseFetch.download(url, progress: progress) },
            unpack: { try ReleaseFetch.unpack($0, member: $1) },
            discard: { ReleaseFetch.discard($0) },
            remember: remember, reconnect: reconnect)
    }
}

/// Sets up or updates sulky on a Linux host (board 117): checks the host,
/// downloads the release that fits, checks it against SHA256SUMS, copies it
/// over the app's ssh connection by a rename, runs `sulky install` and
/// leaves the one step that needs sudo (linger) as a command to copy.
///
/// The state is `HostSetupPlan.State`, so a step's failure keeps the earlier
/// steps done and Retry starts at the failed one; nothing runs on the host
/// until the download passed its check. Closing the window ends nothing:
/// Cancel is only there until the copy starts, and after it the run
/// finishes the step it is in.
@MainActor @Observable final class HostSetupRunner {
    private(set) var state: HostSetupPlan.State
    @ObservationIgnored private let env: HostSetupEnvironment?
    @ObservationIgnored private var task: Task<Void, Never>?
    /// The verified archive and the binary taken out of it, kept until the
    /// copy is done so a Retry of the copy does not download again.
    @ObservationIgnored private var archive: URL?
    @ObservationIgnored private var binary: URL?
    @ObservationIgnored private var sums: [String: String] = [:]
    @ObservationIgnored private var checksumFailures = 0
    @ObservationIgnored private var reinstalling = false

    init(env: HostSetupEnvironment, entry: HostSetupPlan.Entry) {
        self.env = env
        state = HostSetupPlan.State(host: env.host, entry: entry)
    }

    /// The gallery's sheet: a state given, nothing runs.
    init(staged: HostSetupPlan.State) {
        env = nil
        state = staged
    }

    /// Whether the window may close without asking: nothing is running.
    var isRunning: Bool {
        if case .running = state.phase { return true }
        return false
    }

    // MARK: What the sheet's buttons call

    func start() {
        guard let env, task == nil else { return }
        if HostSetupPlan.isDevelopment(env.appVersion) {
            state.phase = .noRelease
            state.current = nil
            return
        }
        launch(from: .check)
    }

    /// Retry starts at the step that failed.
    func retry() {
        guard state.canRetry, case .failed(let f) = state.phase else { return }
        if case .checksum = f.kind { archive = nil; binary = nil }
        launch(from: f.step)
    }

    /// Reinstall on an up-to-date host: every step again.
    func reinstall() {
        guard case .upToDate = state.phase else { return }
        reinstalling = true
        launch(from: .check)
    }

    /// Check Again after the linger command: asks the host once more.
    func checkAgain() {
        guard let env, case .finished = state.phase else { return }
        task = Task { [weak self] in
            guard let self else { return }
            let r = await env.shell(HostSetupPlan.checkCommand(binary: env.remembered ?? state.facts.map { HostSetupPlan.binaryPath(home: $0.home) }), nil)
            guard !Task.isCancelled, r.status == 0 else { return }
            let facts = HostSetupPlan.parse(check: r.out)
            state.facts?.linger = facts.linger
            switch facts.linger {
            case .on:
                state.marks[.linger] = .done
                state.notes[.linger] = "on"
                state.phase = .finished(lingerOff: false)
            case .off, .unknown:
                break
            }
        }
    }

    /// Cancel before the copy: ends the run; nothing changed on the host.
    func cancel() {
        guard state.canCancel else { return }
        task?.cancel()
        if case .running = state.phase { state.phase = .cancelled }
        env?.discard(archive)
        archive = nil
        binary = nil
    }

    /// The window closed: the temporary files go; a run in its last steps
    /// finishes by itself.
    func windowClosed() {
        if state.canCancel { cancel() } else if !isRunning { env?.discard(archive); archive = nil }
    }

    /// Waits for the run in progress (tests).
    func finished() async { await task?.value }

    // MARK: The run

    private func launch(from first: HostSetupPlan.Step) {
        task?.cancel()
        task = Task { [weak self] in await self?.execute(from: first) }
    }

    private func mark(_ step: HostSetupPlan.Step, _ m: HostSetupPlan.Mark, note: String? = nil) {
        state.marks[step] = m
        state.notes[step] = note
        if m == .running { state.current = step }
    }

    private func fail(_ step: HostSetupPlan.Step, _ kind: HostSetupPlan.FailureKind, _ line: String, note: String? = nil) {
        mark(step, .failed, note: note ?? String(localized: "failed", comment: "Host setup: a step's note on the rail"))
        state.current = step
        state.phase = .failed(.init(step: step, kind: kind, line: line))
    }

    private func execute(from first: HostSetupPlan.Step) async {
        guard let env else { return }
        state.phase = .running
        // The steps from `first` on start over.
        for s in HostSetupPlan.Step.allCases where s >= first { mark(s, .waiting) }
        if first <= .check { state.log = [] }
        if first <= .check, !(await check(env)) { return }
        guard let plan = state.plan, let facts = state.facts else { return }
        let linger = facts.linger
        for s in HostSetupPlan.Step.allCases where s > .check && s != .linger && s >= first && !plan.runs(s, linger: linger) {
            mark(s, .skipped)
        }
        if first <= .download, plan.runs(.download, linger: linger), !(await download(env, plan)) { return }
        if first <= .copy, plan.runs(.copy, linger: linger), !(await copy(env, facts)) { return }
        if first <= .install, plan.runs(.install, linger: linger), !(await install(env, facts)) { return }
        finish(facts: facts)
    }

    /// Step 1: what the host has.
    private func check(_ env: HostSetupEnvironment) async -> Bool {
        mark(.check, .running)
        let r = await env.shell(HostSetupPlan.checkCommand(binary: env.remembered), nil)
        guard !Task.isCancelled else { return false }
        guard r.status == 0 else {
            fail(.check, .command, r.lastLine.isEmpty ? "ssh exited with status \(r.status)" : r.lastLine, note: String(localized: "failed", comment: "Host setup: a step's note on the rail"))
            return false
        }
        let facts = HostSetupPlan.parse(check: r.out)
        guard !facts.os.isEmpty else {
            fail(.check, .command, String(localized: "the host's answer was empty", comment: "Host setup: the check printed nothing"))
            return false
        }
        var plan = HostSetupPlan.plan(facts: facts, appVersion: env.appVersion, daemonMatches: env.daemonMatches)
        if reinstalling, plan.outcome == .current || plan.outcome == .restart { plan.outcome = .update }
        state.facts = facts
        state.plan = plan
        state.agents = env.agents
        let have = facts.binaryVersion.map { String(localized: "sulky \($0)", comment: "Host setup: the version found on the host") }
            ?? String(localized: "sulky not found", comment: "Host setup: no sulky on the host")
        let path = facts.localBinOnPath
            ? String(localized: "~/.local/bin is on PATH", comment: "Host setup: the check's line")
            : String(localized: "~/.local/bin is not on PATH", comment: "Host setup: the check's line")
        state.log = ["✓ " + [facts.platform, have, path].joined(separator: " · ")]
        let tag = plan.tag.map { String($0.dropFirst()) } ?? ""
        switch plan.outcome {
        case .install:
            mark(.check, .done, note: facts.platform)
        case .update, .restart:
            mark(.check, .done, note: facts.binaryVersion.map { $0 == tag ? $0 : "\($0) → \(tag)" })
        case .current:
            mark(.check, .done, note: String(localized: "\(tag) · current", comment: "Host setup: the check's note when sulky is up to date"))
            for s in HostSetupPlan.Step.allCases where s > .check { mark(s, .skipped) }
            state.current = nil
            state.phase = .upToDate
            return false
        case .noRelease:
            mark(.check, .done, note: facts.platform)
            state.current = nil
            state.phase = .noRelease
            return false
        case .notLinux(let os):
            fail(.check, .command, facts.os, note: os)
            state.phase = .notLinux(os: os)
            return false
        case .unsupportedArch(let machine):
            fail(.check, .command, facts.machine, note: machine)
            state.phase = .unsupportedArch(machine: machine)
            return false
        }
        return true
    }

    /// Step 2: SHA256SUMS, the archive, the check, the binary.
    private func download(_ env: HostSetupEnvironment, _ plan: HostSetupPlan.Plan) async -> Bool {
        guard let tag = plan.tag, let arch = plan.arch,
              let sumsURL = HostSetupPlan.sumsURL(tag: tag), let url = HostSetupPlan.assetURL(tag: tag, arch: arch) else { return false }
        let asset = HostSetupPlan.assetName(tag: tag, arch: arch)
        mark(.download, .running)
        state.asset = asset
        state.received = 0
        state.total = nil
        if archive != nil, binary != nil {
            mark(.download, .done, note: String(localized: "verified", comment: "Host setup: the download passed its check"))
            return true
        }
        do {
            sums = HostSetupPlan.parse(sums: try await env.fetchText(sumsURL))
        } catch {
            guard !Task.isCancelled else { return false }
            fail(.download, .network, String(describing: error))
            return false
        }
        state.log.append("✓ " + String(localized: "SHA256SUMS of \(tag) fetched – checked when the download ends", comment: "Host setup: the checksum file arrived"))
        let file: URL
        do {
            file = try await env.download(url) { [weak self] received, total in
                Task { @MainActor in self?.progress(received, total) }
            }
        } catch {
            guard !Task.isCancelled else { return false }
            fail(.download, .network, String(describing: error))
            return false
        }
        guard !Task.isCancelled else { env.discard(file); return false }
        guard let digest = await Task.detached(operation: { FileDigest.sha256(of: file) }).value else {
            env.discard(file)
            fail(.download, .network, String(localized: "the downloaded archive could not be read", comment: "Host setup: hashing the downloaded release failed"))
            return false
        }
        switch HostSetupPlan.verify(asset: asset, sha256: digest, sums: sums) {
        case .ok:
            break
        case .noLine:
            env.discard(file)
            fail(.download, .noSumsLine, String(localized: "SHA256SUMS has no line for \(asset)", comment: "Host setup: the release lacks the archive"))
            return false
        case .mismatch(let expected, let got):
            env.discard(file)
            checksumFailures += 1
            fail(.download, .checksum(expected: expected, got: got, second: checksumFailures >= 2), "\(asset): FAILED",
                 note: String(localized: "SHA256 differs", comment: "Host setup: the download's note on the rail"))
            return false
        }
        do {
            binary = try env.unpack(file, HostSetupPlan.memberPath(tag: tag, arch: arch))
        } catch {
            env.discard(file)
            fail(.download, .archive, String(describing: error))
            return false
        }
        archive = file
        checksumFailures = 0
        if let total = state.total { state.received = total }
        mark(.download, .done, note: String(localized: "verified", comment: "Host setup: the download passed its check"))
        return true
    }

    private func progress(_ received: Int64, _ total: Int64?) {
        guard state.marks[.download] == .running else { return }
        if received - state.received > 64 << 10 || received == total {
            state.received = received
            state.total = total
        }
    }

    /// Step 3: stdin to `sulky.new`, then `mv`.
    private func copy(_ env: HostSetupEnvironment, _ facts: HostSetupPlan.Facts) async -> Bool {
        guard let binary else {
            fail(.copy, .archive, "the downloaded binary is gone")
            return false
        }
        mark(.copy, .running)
        let r = await env.shell(HostSetupPlan.copyCommand(), binary)
        guard r.status == 0 else {
            fail(.copy, .command, r.lastLine.isEmpty ? "ssh exited with status \(r.status)" : r.lastLine)
            return false
        }
        env.discard(archive)
        archive = nil
        self.binary = nil
        mark(.copy, .done, note: String(localized: "in place", comment: "Host setup: the binary is on the host"))
        return true
    }

    /// Step 4: `sulky install`, which restarts the unit.
    private func install(_ env: HostSetupEnvironment, _ facts: HostSetupPlan.Facts) async -> Bool {
        mark(.install, .running)
        // The binary the copy just put there; with no copy, the one the check ran.
        let path = state.plan?.outcome == .restart ? (env.remembered ?? HostSetupPlan.binaryPath(home: facts.home)) : HostSetupPlan.binaryPath(home: facts.home)
        guard path.hasPrefix("/") else {
            fail(.install, .command, String(localized: "the host's home directory is unknown", comment: "Host setup"))
            return false
        }
        let r = await env.shell(HostSetupPlan.installCommand(binary: path), nil)
        guard !Task.isCancelled else { return false }
        guard r.status == 0 else {
            state.installOutput = r.out.split(whereSeparator: \.isNewline).map(String.init)
            fail(.install, .command, r.lastLine.isEmpty ? "sulky install exited with status \(r.status)" : r.lastLine)
            return false
        }
        state.installOutput = r.out.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        env.remember(path)
        let tag = state.plan?.tag.map { String($0.dropFirst()) } ?? ""
        state.daemon = tag
        mark(.install, .done, note: "\(tag) · API \(SulkyAPI.version)")
        env.reconnect()
        return true
    }

    /// Step 5 and the end.
    private func finish(facts: HostSetupPlan.Facts) {
        switch facts.linger {
        case .off:
            mark(.linger, .attention, note: String(localized: "off", comment: "Host setup: linger is off"))
            state.current = nil
            state.phase = .finished(lingerOff: true)
        case .on:
            if state.marks[.linger] == .waiting { mark(.linger, .skipped, note: String(localized: "already on", comment: "Host setup: linger is on")) }
            state.current = nil
            state.phase = .finished(lingerOff: false)
        case .unknown:
            mark(.linger, .skipped)
            state.current = nil
            state.phase = .finished(lingerOff: false)
        }
    }
}
