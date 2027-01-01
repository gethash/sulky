import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The whole main window against a real daemon, clicked quickly through
/// workspaces with long transcripts of unequal rows (`MIXED`) while
/// another session streams and the window changes height: every switch
/// settles. On 2027-01-01 the app hung for 60 s after the fifth switch in
/// 30 s, the main thread in the transcript's lazy stack layout and SwiftUI
/// logging “Geometry action is cycling between duplicate values”; the
/// transcript hosted alone (`TranscriptLayoutTests.quickSwitchesSettle`)
/// settled with the same transcripts. `MainWatchdog` samples a main thread
/// stuck for 10 s and ends the run. Runs only with SULKY_STRESS=1
/// (`TEST_RUNNER_SULKY_STRESS=1`), so `make app-test` stays fast.
@Suite(.serialized, .enabled(if: ProcessInfo.processInfo.environment["SULKY_STRESS"] == "1"))
@MainActor struct TranscriptSwitchStressTests {
    static let refs = (1...5).map { "web/h\($0)" }

    @Test func quickSwitchesInTheWindowSettle() async throws {
        try await withApp { _, model, api in
            // Five workspaces of several finished turns each: folded turns,
            // an outline, transcripts longer than the feed's first page.
            for (k, ref) in Self.refs.enumerated() {
                try await startSession(api, workspace: ref, prompt: "MIXED:\(60 + 20 * k)")
            }
            try await Self.waitIdle(model, Self.refs)
            for round in 0..<3 {
                for (k, ref) in Self.refs.enumerated() {
                    _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: "MIXED:\(30 + 10 * ((k + round) % 4))"))
                }
                try await Self.waitIdle(model, Self.refs)
            }

            let controller = NSHostingController(rootView: MainWindow().environment(model))
            controller.sizingOptions = []
            let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 1200, height: 760),
                                  styleMask: [.titled, .resizable, .closable, .miniaturizable, .fullSizeContentView],
                                  backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentViewController = controller
            window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
            window.orderFrontRegardless()
            defer { window.close() }
            let watchdog = MainWatchdog(limit: 10)
            defer { watchdog.stop() }
            model.select(ref: Self.refs[0])
            try await Task.sleep(for: .seconds(1.5))

            // Another session streams all along, as agents did then.
            try await startSession(api, workspace: "web/busy", prompt: "SLOW")
            let busy = Task { @MainActor in
                while !Task.isCancelled {
                    _ = try? await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/busy", text: "SLOW"))
                    try? await Task.sleep(for: .milliseconds(1200))
                }
            }
            defer { busy.cancel() }

            let heights: [CGFloat] = [760, 620, 880, 700, 820, 650]
            var step = 0
            for delay in [0.5, 0.1, 1.2, 0.2, 0.8, 0.05, 0.4, 0.15] {
                for ref in Self.refs {
                    step += 1
                    watchdog.phase = "switch \(step): \(ref), delay \(delay)"
                    model.select(ref: ref)
                    window.setContentSize(NSSize(width: 1200, height: heights[step % heights.count]))
                    // Every third switch: output streams into the shown transcript.
                    if step % 3 == 0 {
                        _ = try? await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: "MIXED:8"))
                    }
                    try await Task.sleep(for: .seconds(delay))
                }
            }
            try await Task.sleep(for: .seconds(2))
            #expect(watchdog.stalls.isEmpty, "the main thread stalled: \(watchdog.stalls)")
            // The window really laid the transcript out: its prose rows exist.
            @MainActor func prose(_ v: NSView) -> Int { (v is ProseTextView ? 1 : 0) + v.subviews.reduce(0) { $0 + prose($1) } }
            let rows = window.contentView.map(prose) ?? 0
            #expect(model.transcriptShown && rows > 0, "the transcript is drawn after \(step) switches: shown \(model.transcriptShown), prose views \(rows)")
            print("STRESS switches \(step), prose views \(rows), entries \(model.session.entries.count)")
        }
    }

    /// Every workspace's session waits for input again.
    static func waitIdle(_ model: AppModel, _ refs: [String]) async throws {
        try await waitUntil("sessions idle", timeout: 90) {
            refs.allSatisfy { model.row($0)?.session?.state == SessionState.awaitingInput }
        }
    }
}
