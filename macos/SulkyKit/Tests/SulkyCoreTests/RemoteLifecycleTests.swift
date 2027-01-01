import Foundation
import SulkyKit
import Testing

/// A daemon on another machine from the app's side: how Terminal.app
/// commands reach it, which homes Uninstall may delete, Copy Update Steps,
/// the log window's lines and the reconnect summary.
struct RemoteLifecycleTests {
    // MARK: DaemonReach and SulkyHome

    @Test func homeOnlyForASocketInRun() {
        #expect(SulkyHome.of(socket: "/Users/me/.sulky/run/sulky.sock") == "/Users/me/.sulky")
        #expect(SulkyHome.of(socket: "/tmp/skdev/run/sulky.sock") == "/tmp/skdev")
        // The app's ssh forward: its folders are nobody's home.
        #expect(SulkyHome.of(socket: "/tmp/sulky-501-devbox.sock") == nil)
        #expect(SulkyHome.of(socket: "/run/sulky.sock") == nil)
        #expect(SulkyHome.of(socket: "/tmp/x.sock") == nil)
    }

    @Test func tunnelAlwaysGoesBySocket() {
        #expect(DaemonReach.of(socket: "/tmp/sulky-501-devbox.sock", tunnel: true) == .socket("/tmp/sulky-501-devbox.sock"))
        // Even a socket that looks like a home's: the home is on devbox.
        #expect(DaemonReach.of(socket: "/tmp/a/run/sulky.sock", tunnel: true) == .socket("/tmp/a/run/sulky.sock"))
        #expect(DaemonReach.of(socket: "/Users/me/.sulky/run/sulky.sock", tunnel: false) == .home("/Users/me/.sulky"))
        #expect(DaemonReach.of(socket: "/tmp/fwd.sock", tunnel: false) == .socket("/tmp/fwd.sock"))
    }

    @Test func scriptQuotesEveryWord() {
        let reach = DaemonReach.socket("/tmp/sulky-501-dev box.sock")
        let s = reach.script(binary: "/Applications/sulky.app/Contents/Helpers/sulky", arguments: ["ws", "term", "shop/it's", "shell"])
        #expect(s == """
        #!/bin/sh
        export SULKY_SOCKET='/tmp/sulky-501-dev box.sock'
        exec /Applications/sulky.app/Contents/Helpers/sulky ws term 'shop/it'\\''s' shell

        """)
        #expect(DaemonReach.home("/Users/me/.sulky").script(binary: "sulky", arguments: ["ui"])
            == "#!/bin/sh\nexport SULKY_HOME=/Users/me/.sulky\nexec sulky ui\n")
        #expect(ShellWords.quote("") == "''")
        #expect(ShellWords.quote("a;rm -rf /") == "'a;rm -rf /'")
        #expect(ShellWords.quote("$(id)") == "'$(id)'")
    }

    @Test func uninstallNeverDeletesASystemFolder() {
        let home = "/Users/me"
        #expect(SulkyHome.deletable("/Users/me/.sulky", userHome: home))
        #expect(SulkyHome.deletable("/tmp/skdev", userHome: home))
        for path in ["/", "/tmp", "/private/tmp", "/Users", "/Users/me", "/Users/me/", "/Users/me/.sulky/..", "/var", "", "relative/.sulky", "/Applications"] {
            #expect(!SulkyHome.deletable(path, userHome: home), "\(path)")
        }
    }

    // MARK: Copy Update Steps

    @Test func updateStepsInstallWithoutSudo() {
        let t = UpdateSteps.text(host: "devbox", version: "0.5.0")
        #expect(t.contains("v=v0.5.0\n"))
        #expect(t.contains("sha256sum --ignore-missing -c SHA256SUMS"))
        #expect(t.contains("mv -f ~/.local/bin/sulky.new ~/.local/bin/sulky"))
        #expect(t.contains("~/.local/bin/sulky install"))
        #expect(t.contains("on devbox"))
        #expect(!t.contains("sudo"))
        // Verified before it is unpacked, unpacked before it is installed.
        let check = t.range(of: "sha256sum")!.lowerBound, unpack = t.range(of: "tar -xzf")!.lowerBound
        #expect(check < unpack)
    }

    @Test func developmentBuildAsksForARelease() {
        for v in ["", "0.0.0", "0.5.0-dev", "abc"] {
            #expect(UpdateSteps.text(host: "h", version: v).contains("v=vX.Y.Z"), "\(v)")
        }
        #expect(UpdateSteps.text(host: "h", version: "v1.2.3").contains("v=v1.2.3\n"))
    }

    // MARK: Log window

    @Test func earlyLinesFollowTheAnswer() {
        var b = LogFollowBuffer()
        b.asked()
        b.notified(["c"])
        #expect(b.lines.isEmpty)
        b.answer(["a", "b"])
        #expect(b.lines == ["a", "b", "c"])
        b.notified(["d"])
        #expect(b.lines == ["a", "b", "c", "d"])
        let g = b.generation
        // Follow off and on again: a fresh answer replaces the lines.
        b.asked()
        b.answer(["x"])
        #expect(b.lines == ["x"])
        #expect(b.generation == g + 1)
    }

    @Test func bufferKeepsTheNewestLines() {
        var b = LogFollowBuffer(cap: 3)
        b.asked()
        b.answer(["1", "2"])
        b.notified(["3", "4", "5"])
        #expect(b.lines == ["3", "4", "5"])
        #expect(b.dropped == 2)
    }

    @Test func noLogFileIsRecognised() {
        // By its id, whatever the wording.
        #expect(LogErrors.noLogFile(logError("kein Logfile", id: "no_log_file")))
        #expect(!LogErrors.noLogFile(logError("started without --log", id: "log_unreadable")))
        // A daemon older than the id: by the wording.
        #expect(LogErrors.noLogFile(logError("this daemon writes no log file: it was started without --log (sulky install and the app start it with --log)")))
        #expect(!LogErrors.noLogFile(logError("read the daemon log: permission denied")))
        #expect(!LogErrors.noLogFile(RPCError(code: -32601, message: "--log")))
    }

    private func logError(_ message: String, id: String? = nil) -> RPCError {
        let data = id.map { JSONValue.object(["error_message": .object(["id": .string($0)])]) }
        return RPCError(code: ErrorCode.app, message: message, data: data)
    }

    // MARK: Reconnect summary

    @Test func summaryCountsOnlyNewWaitsAfterAMinute() {
        let t0 = Date(timeIntervalSince1970: 1_000_000)
        let a = ReconnectSummary.key(id: "e1", state: "needs_approval", since: 1)
        let b = ReconnectSummary.key(id: "e2", state: "awaiting_input", since: 2)
        let c = ReconnectSummary.key(id: "e3", state: "stalled", since: 3)
        let s = ReconnectSummary(since: t0, before: [a])
        #expect(s.waiting(now: [a, b, c], at: t0.addingTimeInterval(61)) == 2)
        // Back within a minute: nothing.
        #expect(s.waiting(now: [a, b, c], at: t0.addingTimeInterval(60)) == nil)
        // Nothing new: nothing, also when an old wait was answered.
        #expect(s.waiting(now: [a], at: t0.addingTimeInterval(600)) == nil)
        #expect(s.waiting(now: [], at: t0.addingTimeInterval(600)) == nil)
        // The same entry with a new ask counts as new.
        #expect(s.waiting(now: [ReconnectSummary.key(id: "e1", state: "awaiting_input", since: 9)], at: t0.addingTimeInterval(600)) == 1)
    }
}
