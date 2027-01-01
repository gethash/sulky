import CryptoKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The host setup runner (board 117) against a fake ssh and a fake release:
/// the steps in order, what each failure keeps done, Retry starting at the
/// failed step, the checksum gate in front of the host, Cancel until the
/// copy. The pure rules are in SulkyCoreTests' HostSetupTests.
@MainActor
struct HostSetupRunnerTests {
    /// The host, the release and the app's side effects, all faked.
    @MainActor final class Fake {
        var checkOutput = Fake.check()
        var checkStatus: Int32 = 0
        var copyResult = HostShellResult(status: 0, out: "", err: "")
        var installResult = HostShellResult(status: 0, out: "installed /home/berk/.config/systemd/user/sulky.service\n  binary: /home/berk/.local/bin/sulky\n", err: "")
        var archive = Data("archive bytes".utf8)
        /// What SHA256SUMS says; the archive's real digest when nil.
        var sumsDigest: String?
        var sumsFetchError: Error?
        var includeSumsLine = true
        var downloadError: Error?
        var hang = false

        var commands: [String] = []
        var copyInputs: [URL?] = []
        var downloads = 0
        var discarded = 0
        var remembered: [String] = []
        var reconnects = 0
        var directories: [URL] = []

        static func check(os: String = "Linux aarch64", bin: String = "", linger: String = "no") -> String {
            "uname=\(os)\nuser=berk\nhome=/home/berk\npath=\nbin=\(bin)\nlinger=\(linger)\nonpath=no\n"
        }

        static func digest(_ d: Data) -> String { SHA256.hash(data: d).map { String(format: "%02x", $0) }.joined() }

        func env(version: String = "v0.9.0", matches: Bool = false, agents: Int = 4) -> HostSetupEnvironment {
            HostSetupEnvironment(
                host: "devbox", appVersion: version, remembered: nil, daemonMatches: matches, agents: agents,
                shell: { [self] command, input in
                    commands.append(command)
                    if command.contains("command -v sulky") { return HostShellResult(status: checkStatus, out: checkOutput, err: checkStatus == 0 ? "" : "ssh: connect to host devbox port 22: Connection refused") }
                    if command.contains("sulky.new") { copyInputs.append(input); return copyResult }
                    return installResult
                },
                fetchText: { [self] url in
                    if let sumsFetchError { throw sumsFetchError }
                    let digest = sumsDigest ?? Fake.digest(archive)
                    return (includeSumsLine ? "\(digest)  sulky-v0.9.0-linux-arm64.tar.gz\n" : "") + "\(String(repeating: "0", count: 64))  other.dmg\n"
                },
                download: { [self] url, progress in
                    downloads += 1
                    if hang { try await Task.sleep(for: .seconds(60)) }
                    if let downloadError { throw downloadError }
                    progress(10_000_000, 21_000_000)
                    let dir = FileManager.default.temporaryDirectory.appending(path: "sulky-release-test-\(UUID().uuidString)")
                    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
                    directories.append(dir)
                    let file = dir.appending(path: "archive.tar.gz")
                    try archive.write(to: file)
                    return file
                },
                unpack: { archive, member in
                    #expect(member == "sulky-v0.9.0-linux-arm64/sulky")
                    let out = archive.deletingLastPathComponent().appending(path: "sulky")
                    try Data("binary".utf8).write(to: out)
                    return out
                },
                discard: { [self] _ in discarded += 1 },
                remember: { [self] path in remembered.append(path) },
                reconnect: { [self] in reconnects += 1 })
        }

        isolated deinit {
            for d in directories { try? FileManager.default.removeItem(at: d) }
        }
    }

    private func run(_ fake: Fake, version: String = "v0.9.0", matches: Bool = false, entry: HostSetupPlan.Entry = .setup) async -> HostSetupRunner {
        let r = HostSetupRunner(env: fake.env(version: version, matches: matches), entry: entry)
        r.start()
        await r.finished()
        return r
    }

    // MARK: The whole run

    @Test func aFreshHostGoesThroughEveryStep() async {
        let fake = Fake()
        let r = await run(fake)
        let s = r.state
        #expect(s.phase == .finished(lingerOff: true))
        #expect(HostSetupPlan.Step.allCases.map { s.marks[$0] } == [.done, .done, .done, .done, .attention])
        #expect(s.notes[.check] == "Linux arm64" && s.notes[.download] == "verified" && s.notes[.copy] == "in place")
        #expect(s.notes[.install] == "0.9.0 · API \(SulkyAPI.version)" && s.notes[.linger] == "off")
        // The order of what ran on the host: check, copy (with the binary as stdin), install.
        #expect(fake.commands.count == 3)
        #expect(fake.commands[0].contains("command -v sulky"))
        #expect(fake.commands[1] == HostSetupPlan.copyCommand())
        #expect(fake.commands[2] == #""$SHELL" -lc '/home/berk/.local/bin/sulky install'"#)
        #expect(fake.copyInputs.count == 1 && fake.copyInputs[0]?.lastPathComponent == "sulky")
        #expect(fake.remembered == ["/home/berk/.local/bin/sulky"])
        #expect(fake.reconnects == 1)
        #expect(s.log.first?.hasPrefix("✓ Linux arm64 · sulky not found") == true)
        #expect(s.installOutput.first?.hasPrefix("installed ") == true)
        #expect(s.foot == .doneExcept(.linger))
        #expect(!s.isUpdate)
    }

    @Test func anUpdateSkipsLingerThatIsOn() async {
        let fake = Fake()
        fake.checkOutput = Fake.check(bin: "sulky version v0.4.0", linger: "yes")
        let r = await run(fake, entry: .update)
        let s = r.state
        #expect(s.phase == .finished(lingerOff: false))
        #expect(s.notes[.check] == "0.4.0 → 0.9.0" && s.marks[.linger] == .skipped && s.notes[.linger] == "already on")
        #expect(s.isUpdate && s.agents == 4)
        #expect(fake.downloads == 1)
    }

    // MARK: Failures

    @Test func aFailedCopyKeepsTheDownloadAndRetryDoesNotRepeatIt() async {
        let fake = Fake()
        fake.copyResult = HostShellResult(status: 1, out: "", err: "cat: /home/berk/.local/bin/sulky.new: No space left on device\n")
        let r = await run(fake)
        guard case .failed(let f) = r.state.phase else { Issue.record("expected a failure"); return }
        #expect(f.step == .copy && f.kind == .command)
        // The step's own line, verbatim.
        #expect(f.line == "cat: /home/berk/.local/bin/sulky.new: No space left on device")
        #expect(r.state.marks[.check] == .done && r.state.marks[.download] == .done && r.state.marks[.copy] == .failed)
        #expect(r.state.marks[.install] == .waiting && fake.commands.count == 2 && fake.reconnects == 0)
        #expect(r.state.canRetry)
        fake.copyResult = HostShellResult(status: 0, out: "", err: "")
        r.retry()
        await r.finished()
        #expect(fake.downloads == 1, "Retry starts at the failed step")
        #expect(fake.commands.filter { $0.contains("command -v sulky") }.count == 1)
        #expect(r.state.phase == .finished(lingerOff: true))
        #expect(r.state.marks[.copy] == .done)
    }

    @Test func aFailedCheckOfTheHostShowsSshsLine() async {
        let fake = Fake()
        fake.checkStatus = 255
        let r = await run(fake)
        guard case .failed(let f) = r.state.phase else { Issue.record("expected a failure"); return }
        #expect(f.step == .check && f.line == "ssh: connect to host devbox port 22: Connection refused")
        #expect(fake.downloads == 0 && fake.commands.count == 1)
        fake.checkStatus = 0
        r.retry()
        await r.finished()
        #expect(r.state.phase == .finished(lingerOff: true))
    }

    @Test func aFailedInstallRetriesTheInstallOnly() async {
        let fake = Fake()
        fake.installResult = HostShellResult(status: 1, out: "", err: "refusing to overwrite a sulky.service that sulky install did not write\n")
        let r = await run(fake)
        guard case .failed(let f) = r.state.phase else { Issue.record("expected a failure"); return }
        #expect(f.step == .install && f.line.hasPrefix("refusing to overwrite"))
        #expect(fake.reconnects == 0 && fake.remembered.isEmpty)
        fake.installResult = HostShellResult(status: 0, out: "installed x\n", err: "")
        r.retry()
        await r.finished()
        #expect(fake.downloads == 1 && fake.commands.filter { $0.contains("sulky.new") }.count == 1)
        #expect(r.state.phase == .finished(lingerOff: true) && fake.reconnects == 1)
    }

    @Test func aDownloadThatDoesNotMatchNeverReachesTheHost() async {
        let fake = Fake()
        fake.sumsDigest = String(repeating: "7", count: 64)
        let r = await run(fake)
        guard case .failed(let f) = r.state.phase, case .checksum(let expected, let got, let second) = f.kind else { Issue.record("expected a checksum failure"); return }
        #expect(f.step == .download && f.line == "sulky-v0.9.0-linux-arm64.tar.gz: FAILED")
        #expect(expected == String(repeating: "7", count: 64) && got == Fake.digest(fake.archive) && !second)
        #expect(r.state.notes[.download] == "SHA256 differs" && r.state.canRetry)
        #expect(fake.commands.count == 1, "only the check ran on the host")
        #expect(fake.discarded >= 1)
        // Retry downloads again; a second failure in a row ends the retries.
        r.retry()
        await r.finished()
        guard case .failed(let f2) = r.state.phase, case .checksum(_, _, let second2) = f2.kind else { Issue.record("expected a second failure"); return }
        #expect(second2 && !r.state.canRetry && fake.downloads == 2 && fake.commands.count == 1)
        r.retry()
        await r.finished()
        #expect(fake.downloads == 2, "no retry after the second failure")
    }

    @Test func aMismatchThenAGoodDownloadPasses() async {
        let fake = Fake()
        fake.sumsDigest = String(repeating: "7", count: 64)
        let r = await run(fake)
        fake.sumsDigest = nil
        r.retry()
        await r.finished()
        #expect(r.state.phase == .finished(lingerOff: true) && fake.downloads == 2)
    }

    @Test func aReleaseWithoutALineForTheArchiveCannotBeChecked() async {
        let fake = Fake()
        fake.includeSumsLine = false
        let r = await run(fake)
        guard case .failed(let f) = r.state.phase else { Issue.record("expected a failure"); return }
        #expect(f.kind == .noSumsLine && f.step == .download && f.line.contains("sulky-v0.9.0-linux-arm64.tar.gz"))
        #expect(fake.commands.count == 1)
    }

    @Test func networkFailuresStopAtTheDownload() async {
        struct Offline: Error, CustomStringConvertible { var description: String { "The Internet connection appears to be offline." } }
        let sums = Fake()
        sums.sumsFetchError = Offline()
        let r1 = await run(sums)
        guard case .failed(let f1) = r1.state.phase else { Issue.record("expected a failure"); return }
        #expect(f1.kind == .network && f1.line == "The Internet connection appears to be offline.")
        let archive = Fake()
        archive.downloadError = Offline()
        let r2 = await run(archive)
        guard case .failed(let f2) = r2.state.phase else { Issue.record("expected a failure"); return }
        #expect(f2.kind == .network && archive.commands.count == 1)
    }

    // MARK: Hosts that need nothing, or cannot

    @Test func aCurrentHostGetsOneCheckAndCanReinstall() async {
        let fake = Fake()
        fake.checkOutput = Fake.check(bin: "sulky version v0.9.0", linger: "yes")
        let r = await run(fake, matches: true)
        #expect(r.state.phase == .upToDate)
        #expect(r.state.marks[.check] == .done && r.state.notes[.check] == "0.9.0 · current")
        #expect(HostSetupPlan.Step.allCases.dropFirst().allSatisfy { r.state.marks[$0] == .skipped })
        #expect(fake.commands.count == 1 && fake.downloads == 0)
        #expect(r.state.foot == .nothingToDo)
        r.reinstall()
        await r.finished()
        #expect(r.state.phase == .finished(lingerOff: false))
        #expect(fake.downloads == 1 && fake.commands.count == 4)
    }

    @Test func theRightBinaryOnAnOldDaemonOnlyRestarts() async {
        let fake = Fake()
        fake.checkOutput = Fake.check(bin: "sulky version v0.9.0", linger: "yes")
        let r = await run(fake, matches: false)
        #expect(r.state.phase == .finished(lingerOff: false))
        #expect(fake.downloads == 0)
        #expect(fake.commands.count == 2 && fake.commands[1].contains("install"))
        #expect(r.state.marks[.download] == .skipped && r.state.marks[.copy] == .skipped)
    }

    @Test func aDevelopmentBuildTouchesNothing() async {
        let fake = Fake()
        for v in ["", "dev", "0.0.0", "v0.9.0-3-gabc1234"] {
            let r = await run(fake, version: v)
            #expect(r.state.phase == .noRelease, "\(v)")
        }
        #expect(fake.commands.isEmpty && fake.downloads == 0)
    }

    @Test func aHostThatIsNotLinuxStops() async {
        let fake = Fake()
        fake.checkOutput = Fake.check(os: "Darwin arm64")
        let r = await run(fake)
        #expect(r.state.phase == .notLinux(os: "Darwin"))
        let other = Fake()
        other.checkOutput = Fake.check(os: "Linux riscv64")
        #expect(await run(other).state.phase == .unsupportedArch(machine: "riscv64"))
        #expect(fake.downloads == 0 && other.downloads == 0)
    }

    // MARK: Cancel and linger

    @Test func cancelBeforeTheCopyEndsEverything() async {
        let fake = Fake()
        fake.hang = true
        let r = HostSetupRunner(env: fake.env(), entry: .setup)
        r.start()
        // The download is the step that hangs.
        while r.state.marks[.download] != .running { await Task.yield() }
        #expect(r.state.canCancel)
        r.cancel()
        await r.finished()
        #expect(r.state.phase == .cancelled)
        #expect(fake.commands.count == 1, "nothing but the check ran on the host")
    }

    /// After a failure Cancel only closes the window: the state stays.
    @Test func cancelAfterAFailureKeepsItsState() async {
        let fake = Fake()
        fake.copyResult = HostShellResult(status: 1, out: "", err: "x")
        let r = await run(fake)
        r.cancel()
        guard case .failed = r.state.phase else { Issue.record("the failure stays"); return }
        #expect(r.state.canRetry)
    }

    @Test func checkAgainSeesLingerTurnedOn() async {
        let fake = Fake()
        let r = await run(fake)
        #expect(r.state.phase == .finished(lingerOff: true))
        fake.checkOutput = Fake.check(linger: "yes")
        r.checkAgain()
        await r.finished()
        #expect(r.state.phase == .finished(lingerOff: false))
        #expect(r.state.marks[.linger] == .done && r.state.notes[.linger] == "on")
    }

    // MARK: Real pieces

    /// The archive `make dist` writes, unpacked by the real `tar`.
    @Test func unpacksTheBinaryOutOfTheReleaseArchive() throws {
        let root = FileManager.default.temporaryDirectory.appending(path: "sulky-release-test-\(UUID().uuidString)")
        let name = "sulky-v0.9.0-linux-arm64"
        let src = root.appending(path: "src/\(name)")
        try FileManager.default.createDirectory(at: src, withIntermediateDirectories: true)
        try Data("#!/bin/sh\necho binary\n".utf8).write(to: src.appending(path: "sulky"))
        try Data("readme".utf8).write(to: src.appending(path: "README.md"))
        let archive = root.appending(path: "archive.tar.gz")
        let tar = Process()
        tar.executableURL = URL(fileURLWithPath: "/usr/bin/tar")
        tar.arguments = ["-C", root.appending(path: "src").path, "-czf", archive.path, name]
        try tar.run()
        tar.waitUntilExit()
        #expect(tar.terminationStatus == 0)
        defer { ReleaseFetch.discard(archive) }
        let bin = try ReleaseFetch.unpack(archive, member: "\(name)/sulky")
        #expect(try String(contentsOf: bin, encoding: .utf8) == "#!/bin/sh\necho binary\n")
        #expect(throws: (any Error).self) { try ReleaseFetch.unpack(archive, member: "\(name)/nothing") }
        ReleaseFetch.discard(archive)
        #expect(!FileManager.default.fileExists(atPath: root.path))
    }

    @Test func rememberedPathsAreKeptPerHost() {
        let settings = AppSettings(store: MemoryStore())
        settings.externalSSHHost = "devbox"
        #expect(settings.sulkyPathOnHost == nil)
        settings.hostSulkyPaths["devbox"] = "/home/berk/.local/bin/sulky"
        settings.hostSulkyPaths["other"] = "/opt/sulky"
        #expect(settings.sulkyPathOnHost == "/home/berk/.local/bin/sulky")
        settings.externalSSHHost = "other"
        #expect(settings.sulkyPathOnHost == "/opt/sulky")
        settings.externalSSHHost = ""
        #expect(settings.sulkyPathOnHost == nil)
    }
}

/// The words of Settings › Daemon's host rows (board 805).
@MainActor
struct HostRowsTextTests {
    @Test func keyStoreLines() {
        let creds = KeyStoreInfo(kind: "systemd-creds", setting: "auto", path: "/home/berk/.sulky/keys")
        #expect(DaemonHostRows.kindName("systemd-creds") == "systemd-creds")
        #expect(DaemonHostRows.kindNote(creds, host: "devbox") == "encrypted to devbox · API keys and tokens")
        let file = KeyStoreInfo(kind: "file", setting: "file", path: "/home/berk/.sulky/keys")
        #expect(DaemonHostRows.kindNote(file, host: "devbox") == "/home/berk/.sulky/keys · readable by your user only · API keys and tokens · key_store = file")
        #expect(DaemonHostRows.kindName("something-new") == "something-new")
    }

    @Test func pushHintsNameTheFix() {
        let lines = HostRows.credentials([
            .init(project: "blog", repo: "blog", remote: "https://gitlab.example.com/acme/blog.git", state: "missing", detail: "fatal: could not read Username"),
            .init(project: "infra", repo: "tf", remote: "git@github.com:acme/infra.git", state: "passphrase"),
            .init(project: "shop", repo: "web", remote: "git@github.com:acme/shop.git", state: "ok"),
            .init(project: "lab", repo: "lab", remote: "git@down.example:x.git", state: "unreachable"),
            .init(project: "docs", repo: "docs", state: "no_origin"),
        ]).lines
        let hints = lines.map { DaemonHostRows.hint($0, host: "devbox") }
        #expect(hints[0]?.contains("no key or token for gitlab.example.com on devbox") == true)
        #expect(hints[1]?.contains("systemctl --user enable --now ssh-agent") == true)
        #expect(hints[2] == nil, "an ok line without git's detail says nothing more")
        #expect(hints[3]?.contains("no answer from down.example") == true)
        #expect(hints[4]?.contains("no remote named origin") == true)
        #expect(lines.map { DaemonHostRows.word($0.access) } == ["missing", "passphrase needed", "ok", "unreachable", "no origin"])
    }

    @Test func theEntryDependsOnTheMismatch() {
        let older = AppModel.staged(status: Fixtures.status, inbox: [], connection: .mismatch(daemon: 1, app: 2))
        #expect(older.hostSetupEntry == .update)
        let newer = AppModel.staged(status: Fixtures.status, inbox: [], connection: .mismatch(daemon: 3, app: 2))
        #expect(newer.hostSetupEntry == .setup)
        #expect(AppModel.staged(status: Fixtures.status, inbox: []).hostSetupEntry == .setup)
    }

    /// Nothing starts without the app's own ssh connection.
    @Test func noSetupWithoutATunnel() {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        var opened = false
        m.openHostSetupWindow = { opened = true }
        m.beginHostSetup(.setup)
        #expect(m.hostSetup == nil && !opened)
    }
}
