import Foundation
import Testing
@testable import Sulky

/// Install Command Line Tool…: the administrator prompt waits for the
/// person, so it must not hold the main actor (a UI test saw the main
/// thread busy for 30 s behind it).
@MainActor struct PrivilegedStepTests {
    /// A stand-in for the prompt that blocks its thread for a while: the
    /// main actor keeps running meanwhile, and the script reaches the runner
    /// quoted as `do shell script … with administrator privileges`.
    @Test func theMainActorStaysFreeWhileThePromptWaits() async throws {
        let seen = Seen()
        let step = Task {
            try await DaemonService.runPrivileged("ln -sfn 'a b' /x", failure: "unused") { source in
                seen.set(source, onMain: Thread.isMainThread)
                Thread.sleep(forTimeInterval: 0.6)
                return nil
            }
        }
        var ticks = 0
        let start = Date()
        while Date().timeIntervalSince(start) < 0.5 {
            try await Task.sleep(for: .milliseconds(20))
            ticks += 1
        }
        #expect(ticks >= 10, "the main actor ran \(ticks) times in 0.5 s while the step blocked")
        try await step.value
        #expect(seen.onMain == false, "the prompt ran off the main thread")
        #expect(seen.source == "do shell script \"ln -sfn 'a b' /x\" with administrator privileges")
    }

    /// An AppleScript error becomes the thrown message; one without a
    /// message falls back to the step's own words.
    @Test func failuresCarryTheirMessage() async {
        do {
            try await DaemonService.runPrivileged("true", failure: "fallback") { _ in "User canceled." }
            Issue.record("did not throw")
        } catch { #expect(error.localizedDescription == "User canceled.") }
        do {
            try await DaemonService.runPrivileged("true", failure: "fallback") { _ in "" }
            Issue.record("did not throw")
        } catch { #expect(error.localizedDescription == "fallback") }
    }

    private nonisolated final class Seen: @unchecked Sendable {
        private let lock = NSLock()
        private var _source: String?
        private var _onMain: Bool?
        var source: String? { lock.withLock { _source } }
        var onMain: Bool? { lock.withLock { _onMain } }
        func set(_ s: String, onMain: Bool) { lock.withLock { _source = s; _onMain = onMain } }
    }
}
