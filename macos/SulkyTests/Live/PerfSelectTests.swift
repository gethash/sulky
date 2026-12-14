import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The baseline for a click on a sidebar row (cleanup C0): how long from
/// `select(ref:)` until the new session's transcript is in the model
/// (`shown`) and until its approvals and options followed (`settled`), for
/// five workspaces with long transcripts, quiet and while another session
/// streams. Prints p50/p95; it asserts nothing about time, since machines
/// differ. Runs only with SULKY_PERF=1 (`TEST_RUNNER_SULKY_PERF=1` for
/// xcodebuild), so `make app-test` stays fast.
@Suite(.serialized, .enabled(if: ProcessInfo.processInfo.environment["SULKY_PERF"] == "1"))
struct PerfSelectTests {
    static let refs = (1...5).map { "web/p\($0)" }

    @Test func selectBaseline() async throws {
        try await withApp { d, model, api in
            for ref in Self.refs {
                try await startSession(api, workspace: ref, prompt: "LONG:500")
            }
            try await waitUntil("five long sessions done", timeout: 60) {
                Self.refs.allSatisfy { model.row($0)?.session?.state == SessionState.awaitingInput }
            }
            var quiet = Samples()
            for _ in 0..<2 {
                for ref in Self.refs { quiet.add(try await Self.select(ref, model)) }
            }
            // Another session streams: every chunk is a bus event, and each
            // batch of them refreshes status, inbox and diff.
            try await startSession(api, workspace: "web/busy", prompt: "SLOW LONG:400")
            var busy = Samples()
            for _ in 0..<2 {
                for ref in Self.refs { busy.add(try await Self.select(ref, model)) }
            }
            print("PERF select quiet: \(quiet.summary)")
            print("PERF select busy:  \(busy.summary)")
        }
    }

    /// Selects ref (another workspace than the shown one, so every select
    /// starts a session feed) and returns (shown, settled) in ms.
    static func select(_ ref: String, _ model: AppModel) async throws -> (Double, Double) {
        let clock = ContinuousClock()
        let start = clock.now
        model.select(ref: ref)
        let id = model.row(ref)?.session?.id
        try await poll("\(ref) shown") {
            model.session.session?.id == id && !model.session.loading && !model.session.entries.isEmpty
        }
        let shown = clock.now - start
        try await poll("\(ref) settled") { model.session.options != nil }
        let settled = clock.now - start
        // 3 s apart in the plan; 300 ms keep the run short and still let
        // the coalesced refreshes of the previous select finish.
        try await Task.sleep(for: .milliseconds(300))
        return (ms(shown), ms(settled))
    }

    /// waitUntil's 50 ms steps are too coarse for a click: 5 ms here.
    static func poll(_ what: String, _ ok: () -> Bool) async throws {
        let deadline = AwakeDeadline(seconds: 20)
        while !ok() {
            guard !deadline.passed else { throw FixtureError("timed out waiting for: \(what)") }
            try await Task.sleep(for: .milliseconds(5))
        }
    }

    static func ms(_ d: Duration) -> Double {
        Double(d.components.seconds) * 1000 + Double(d.components.attoseconds) / 1e15
    }

    struct Samples {
        var shown: [Double] = []
        var settled: [Double] = []
        mutating func add(_ s: (Double, Double)) {
            shown.append(s.0)
            settled.append(s.1)
        }
        var summary: String {
            func p(_ v: [Double], _ q: Double) -> Double {
                let s = v.sorted()
                return s[min(s.count - 1, Int((Double(s.count - 1) * q).rounded()))]
            }
            return String(format: "n=%d shown p50 %.0f ms p95 %.0f ms · settled p50 %.0f ms p95 %.0f ms",
                          shown.count, p(shown, 0.5), p(shown, 0.95), p(settled, 0.5), p(settled, 0.95))
        }
    }
}
