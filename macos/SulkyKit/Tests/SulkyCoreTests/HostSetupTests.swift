import Foundation
import SulkyKit
import Testing

/// Setting up sulky on a host from the app (boards 117, 805): which steps a
/// host needs, the release asset and its checksum, the shell lines, and the
/// host rows of Settings › Daemon.
struct HostSetupTests {
    private func check(os: String = "Linux aarch64", bin: String = "", path: String = "", linger: String = "no", onPath: String = "yes") -> String {
        "uname=\(os)\nuser=berk\nhome=/home/berk\npath=\(path)\nbin=\(bin)\nlinger=\(linger)\nonpath=\(onPath)\n"
    }

    // MARK: The check

    @Test func parsesTheCheckOutput() {
        let f = HostSetupPlan.parse(check: check(bin: "sulky version v0.4.0", path: "/usr/local/bin/sulky"))
        #expect(f.isLinux && f.arch == "arm64" && f.platform == "Linux arm64")
        #expect(f.binaryVersion == "0.4.0" && f.onPath == "/usr/local/bin/sulky")
        #expect(f.user == "berk" && f.home == "/home/berk")
        #expect(f.linger == .off && f.localBinOnPath)
        #expect(HostSetupPlan.parse(check: check(os: "Linux x86_64", linger: "yes")).arch == "amd64")
        #expect(HostSetupPlan.parse(check: check(linger: "")).linger == .unknown)
        #expect(HostSetupPlan.parse(check: "").os.isEmpty)
        // Noise around the lines (a login banner) does not matter.
        #expect(HostSetupPlan.parse(check: "Welcome\n" + check()).user == "berk")
    }

    @Test func versionLines() {
        #expect(HostSetupPlan.binaryVersion("sulky version v0.3.0") == "0.3.0")
        #expect(HostSetupPlan.binaryVersion("sulky version 0.3.0") == "0.3.0")
        #expect(HostSetupPlan.binaryVersion("sulky version v0.3.0-4-gabc1234-dirty") == "0.3.0-4-gabc1234-dirty")
        #expect(HostSetupPlan.binaryVersion("sulky version dev") == "dev")
        #expect(HostSetupPlan.binaryVersion("  \n") == nil)
    }

    @Test func checkCommandIsOneQuotedWord() {
        let c = HostSetupPlan.checkCommand()
        #expect(c.hasPrefix("sh -c '"))
        #expect(c.contains("loginctl show-user") && c.contains("command -v sulky"))
        #expect(c.contains(#"b="$HOME/.local/bin/sulky""#))
        #expect(HostSetupPlan.checkCommand(binary: "/opt/my tools/sulky").contains("b='\\''/opt/my tools/sulky'\\''"))
        // Only the one wrapping pair of single quotes: the script holds none.
        #expect(c.filter { $0 == "'" }.count == 2)
    }

    // MARK: The lines `make linux-systemd` runs

    /// The repository's `packaging/linux/hostsetup/<name>`: the strings the
    /// functions below produce, which `packaging/linux/check.sh` runs over a
    /// real ssh master against a Debian sshd. A file is the string and one
    /// final newline; argument lists are one argument per line. A change to
    /// the Swift that is not made in the files fails here, so the Linux
    /// check never tests lines the app no longer sends.
    private func hostsetupFile(_ name: String) throws -> String {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<5 { url.deleteLastPathComponent() }  // Tests/SulkyCoreTests/ → the repository
        return try String(contentsOf: url.appendingPathComponent("packaging/linux/hostsetup/" + name), encoding: .utf8)
    }

    private func lines(_ command: String) -> String { command + "\n" }

    /// The check with its default binary (`"$HOME/.local/bin/sulky"`), the
    /// copy, and the install for the path the check's copy puts the binary
    /// at on the container's user `sk`.
    @Test func theLinuxCheckRunsTheLinesTheAppSends() throws {
        #expect(try hostsetupFile("check.sh") == lines(HostSetupPlan.checkCommand()))
        #expect(try hostsetupFile("copy.sh") == lines(HostSetupPlan.copyCommand()))
        #expect(try hostsetupFile("install.sh") == lines(HostSetupPlan.installCommand(binary: HostSetupPlan.binaryPath(home: "/home/sk"))))
    }

    /// The master and a mux client as the app starts them, for the control
    /// socket, host and known_hosts of the container's user `client`.
    @Test func theLinuxCheckStartsTheMasterAndClientsAsTheAppDoes() throws {
        let master = SSHCommand.masterArguments(
            control: "/tmp/client/cm", host: "sk@localhost", strictYes: true, knownHosts: "/home/client/.ssh/sulky_known_hosts")
        #expect(try hostsetupFile("master.args") == master.joined(separator: "\n") + "\n")
        let client = SSHCommand.clientArguments(control: "/tmp/client/cm", host: "sk@localhost")
        #expect(try hostsetupFile("client.args") == client.joined(separator: "\n") + "\n")
    }

    // MARK: The plan

    private func plan(_ facts: HostSetupPlan.Facts, app: String = "v0.9.0", matches: Bool = false) -> HostSetupPlan.Plan {
        HostSetupPlan.plan(facts: facts, appVersion: app, daemonMatches: matches)
    }

    @Test func aHostWithoutSulkyGetsEveryStep() {
        let p = plan(HostSetupPlan.parse(check: check()))
        #expect(p.outcome == .install && p.tag == "v0.9.0" && p.arch == "arm64")
        for s in HostSetupPlan.Step.allCases { #expect(p.runs(s, linger: .off), "\(s)") }
        // Linger is a step only while it is off.
        #expect(!p.runs(.linger, linger: .on) && !p.runs(.linger, linger: .unknown))
        #expect(p.runs(.install, linger: .on))
    }

    @Test func anOlderBinaryIsUpdated() {
        let p = plan(HostSetupPlan.parse(check: check(bin: "sulky version v0.4.0")))
        #expect(p.outcome == .update && p.installed == "0.4.0")
        // A development build of the host is not this release either.
        #expect(plan(HostSetupPlan.parse(check: check(bin: "sulky version dev"))).outcome == .update)
    }

    @Test func theSameReleaseNeedsNothingOrOnlyTheRestart() {
        let f = HostSetupPlan.parse(check: check(bin: "sulky version v0.9.0"))
        #expect(plan(f, matches: true).outcome == .current)
        let p = plan(f, matches: false)
        #expect(p.outcome == .restart)
        #expect(!p.runs(.download, linger: .off) && !p.runs(.copy, linger: .off))
        #expect(p.runs(.install, linger: .on) && p.runs(.linger, linger: .off))
        let c = plan(f, matches: true)
        #expect(!c.runs(.install, linger: .off) && c.runs(.check, linger: .off))
    }

    @Test func aDevelopmentBuildHasNoRelease() {
        for v in ["", "dev", "0.0.0", "v0.9.0-3-gabc", "v0.9.0-dirty"] {
            #expect(plan(HostSetupPlan.parse(check: check()), app: v).outcome == .noRelease, "\(v)")
            #expect(HostSetupPlan.isDevelopment(v))
        }
        #expect(!HostSetupPlan.isDevelopment("v0.9.0"))
    }

    @Test func onlyLinuxOnAKnownArchitecture() {
        #expect(plan(HostSetupPlan.parse(check: check(os: "Darwin arm64"))).outcome == .notLinux(os: "Darwin"))
        #expect(plan(HostSetupPlan.parse(check: check(os: "Linux riscv64"))).outcome == .unsupportedArch(machine: "riscv64"))
        #expect(plan(HostSetupPlan.parse(check: "")).outcome == .notLinux(os: "?"))
    }

    // MARK: The release

    @Test func assetNamesAreTheReleasesOwn() {
        #expect(HostSetupPlan.assetName(tag: "v0.9.0", arch: "arm64") == "sulky-v0.9.0-linux-arm64.tar.gz")
        #expect(HostSetupPlan.memberPath(tag: "v0.9.0", arch: "amd64") == "sulky-v0.9.0-linux-amd64/sulky")
        #expect(HostSetupPlan.assetURL(tag: "v0.9.0", arch: "arm64")?.absoluteString
                == "https://github.com/gethash/sulky/releases/download/v0.9.0/sulky-v0.9.0-linux-arm64.tar.gz")
        #expect(HostSetupPlan.sumsURL(tag: "v0.9.0")?.absoluteString
                == "https://github.com/gethash/sulky/releases/download/v0.9.0/SHA256SUMS")
    }

    private let hexA = String(repeating: "a", count: 64)
    private let hexB = String(repeating: "b", count: 64)

    @Test func sumsParseBothFormsAndSkipNoise() {
        let text = """
        \(hexA)  sulky-v0.9.0-linux-amd64.tar.gz
        \(hexB.uppercased()) *sulky-v0.9.0-linux-arm64.tar.gz
        \(hexA)  sulky-0.9.0.dmg
        not a line
        abc  short.tar.gz

        """
        let sums = HostSetupPlan.parse(sums: text)
        #expect(sums.count == 3)
        #expect(sums["sulky-v0.9.0-linux-amd64.tar.gz"] == hexA)
        #expect(sums["sulky-v0.9.0-linux-arm64.tar.gz"] == hexB)
        #expect(sums["short.tar.gz"] == nil)
    }

    @Test func verification() {
        let sums = ["x.tar.gz": hexA]
        #expect(HostSetupPlan.verify(asset: "x.tar.gz", sha256: hexA, sums: sums) == .ok)
        #expect(HostSetupPlan.verify(asset: "x.tar.gz", sha256: hexA.uppercased(), sums: sums) == .ok)
        #expect(HostSetupPlan.verify(asset: "x.tar.gz", sha256: hexB, sums: sums) == .mismatch(expected: hexA, got: hexB))
        #expect(HostSetupPlan.verify(asset: "y.tar.gz", sha256: hexA, sums: sums) == .noLine)
        #expect(HostSetupPlan.short(digest: "7c1e0000000000000000a9f4") == "7c1e…a9f4")
    }

    @Test func digestOfAFile() throws {
        let url = FileManager.default.temporaryDirectory.appending(path: "sulky-digest-\(UUID().uuidString)")
        try Data("abc".utf8).write(to: url)
        defer { try? FileManager.default.removeItem(at: url) }
        // The well-known SHA-256 of "abc".
        #expect(FileDigest.sha256(of: url) == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
    }

    // MARK: Lines that run on the host

    @Test func copyIsAtomicAndWithoutSudo() {
        let c = HostSetupPlan.copyCommand()
        #expect(c.hasPrefix("sh -c '"))
        #expect(c.contains(#"n="$d/sulky.new""#) && c.contains("mv -f"))
        #expect(c.contains("--version") && c.contains("rm -f"))
        #expect(!c.contains("sudo"))
        #expect(c.filter { $0 == "'" }.count == 2)
    }

    @Test func installRunsThroughTheLoginShell() {
        let c = HostSetupPlan.installCommand(binary: "/home/berk/.local/bin/sulky")
        #expect(c == #""$SHELL" -lc '/home/berk/.local/bin/sulky install'"#)
        #expect(HostSetupPlan.installCommand(binary: "/home/a b/sulky").hasPrefix(#""$SHELL" -lc '"#))
        #expect(HostSetupPlan.installCommand(binary: "/home/a b/sulky").contains("a b/sulky"))
        #expect(HostSetupPlan.binaryPath(home: "/home/berk") == "/home/berk/.local/bin/sulky")
    }

    @Test func lingerCommandNamesTheUserOnlyWhenSafe() {
        #expect(HostSetupPlan.lingerCommand(user: "berk") == "sudo loginctl enable-linger berk")
        #expect(HostSetupPlan.lingerCommand(user: "ber k; rm") == #"sudo loginctl enable-linger "$USER""#)
        #expect(HostSetupPlan.lingerCommand(user: "") == #"sudo loginctl enable-linger "$USER""#)
    }

    // MARK: The sheet's state

    @Test func cancelEndsAtTheCopy() {
        var s = HostSetupPlan.State(host: "devbox", entry: .setup)
        for step in [HostSetupPlan.Step.check, .download] { s.current = step; #expect(s.canCancel, "\(step)") }
        for step in [HostSetupPlan.Step.copy, .install, .linger] { s.current = step; #expect(!s.canCancel, "\(step)") }
        // After the end Cancel is Close: always there.
        s.phase = .finished(lingerOff: true)
        #expect(s.canCancel)
    }

    @Test func retryStopsAfterTheSecondChecksumFailure() {
        func failed(_ k: HostSetupPlan.FailureKind) -> HostSetupPlan.State {
            var s = HostSetupPlan.State(host: "h", entry: .setup)
            s.phase = .failed(.init(step: .download, kind: k, line: "x"))
            return s
        }
        #expect(failed(.checksum(expected: "a", got: "b", second: false)).canRetry)
        #expect(!failed(.checksum(expected: "a", got: "b", second: true)).canRetry)
        #expect(failed(.command).canRetry && failed(.network).canRetry)
        #expect(!HostSetupPlan.State(host: "h", entry: .setup).canRetry)
    }

    @Test func footWords() {
        var s = HostSetupPlan.State(host: "h", entry: .update)
        s.current = .download
        #expect(s.foot == .step(2, of: 5))
        s.phase = .finished(lingerOff: true)
        #expect(s.foot == .doneExcept(.linger))
        s.phase = .upToDate
        #expect(s.foot == .nothingToDo)
        #expect(s.isUpdate)
        s.facts = HostSetupPlan.parse(check: check())
        #expect(!s.isUpdate)
    }

    // MARK: Settings › Daemon's host rows

    @Test func forgeHosts() {
        #expect(HostRows.forgeHost(of: "git@github.com:acme/shop.git") == "github.com")
        #expect(HostRows.forgeHost(of: "https://gitlab.example.com/acme/blog.git") == "gitlab.example.com")
        #expect(HostRows.forgeHost(of: "ssh://git@host.example:2222/acme/x.git") == "host.example")
        #expect(HostRows.forgeHost(of: "https://user@host.example:8443/x") == "host.example")
        #expect(HostRows.forgeHost(of: "/srv/git/x.git") == nil)
        #expect(HostRows.forgeHost(of: "") == nil)
    }

    @Test func credentialsGroupByProject() {
        let c = HostRows.credentials([
            .init(project: "shop", repo: "web", remote: "git@github.com:acme/shop.git", state: "ok"),
            .init(project: "blog", repo: "blog", remote: "https://gitlab.example.com/acme/blog.git", state: "missing", detail: "no key"),
            .init(project: "infra", repo: "tf", remote: "git@github.com:acme/infra.git", state: "passphrase"),
            .init(project: "shop", repo: "api", remote: "git@github.com:acme/api.git", state: "unreachable"),
            .init(project: "docs", repo: "docs", remote: "", state: "no_origin"),
            .init(project: "new", repo: "x", state: "from-the-future"),
        ])
        // shop has two repos: labelled with the repo, and counted in the worse state.
        #expect(c.lines.map(\.label) == ["shop/web", "blog", "infra", "shop/api", "docs", "new"])
        #expect(c.summary.map(\.access) == [.noOrigin, .passphrase, .missing, .unreachable])
        #expect(c.summary.last?.projects == ["shop", "new"])
        #expect(c.lines[1].forgeHost == "gitlab.example.com" && c.lines[1].detail == "no key")
        #expect(c.lines[4].forgeHost == nil)
        #expect(HostRows.credentials([]).summary.isEmpty)
        let ok = HostRows.credentials([.init(project: "shop", repo: "web", state: "ok"), .init(project: "blog", repo: "b", state: "ok")])
        #expect(ok.summary.count == 1 && ok.summary[0].access == .ok && ok.summary[0].projects == ["shop", "blog"])
    }

    @Test func serviceRow() {
        let off = HostRows.service(owner: "install", lingerItemStatus: "warn")
        #expect(off.kind == .userService && off.linger == .off && off.offersLingerCommand)
        #expect(HostRows.service(owner: "install", lingerItemStatus: "info").linger == .off)
        let on = HostRows.service(owner: "install", lingerItemStatus: "ok")
        #expect(on.linger == .on && !on.offersLingerCommand)
        #expect(HostRows.service(owner: "manual", lingerItemStatus: "warn").kind == .manual)
        #expect(!HostRows.service(owner: "manual", lingerItemStatus: "warn").offersLingerCommand)
        #expect(HostRows.service(owner: "app", lingerItemStatus: nil).kind == .other)
        #expect(HostRows.service(owner: "install", lingerItemStatus: nil).linger == .unknown)
    }

    @Test func tildePaths() {
        #expect(HostRows.tilde("/home/berk/.local/bin/sulky", home: "/home/berk") == "~/.local/bin/sulky")
        #expect(HostRows.tilde("/opt/sulky", home: "/home/berk") == "/opt/sulky")
        #expect(HostRows.tilde("/home/berkeley/x", home: "/home/berk") == "/home/berkeley/x")
        #expect(HostRows.tilde("/x", home: "") == "/x")
    }
}
