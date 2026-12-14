import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The Plan window's model against the daemon: Claude's plan mode through
/// the fake agent (PLANEXIT) – the plan with its approval, the decision on
/// the window's foot, the plan kept afterwards, and Send Back with Reason….
@Suite(.serialized)
struct R9PlanReaderTests {
    /// Read Plan on a plan that waits: the foot decides, then reads
    /// “approved”, and the plan stays readable after the agent went on.
    @Test func decideFromTheWindowAndReadItAfterwards() async throws {
        try await withApp { _, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PLANEXIT")
            try await waitUntil("web/a asks") { model.row("web/a")?.session?.state == SessionState.needsApproval }
            try await waitUntil("the plan to read") { model.canReadPlan("web/a") }
            let reader = model.planReader(for: "web/a")
            try await waitUntil("the plan's approval") { reader.foot == .deciding }
            #expect(reader.outline.title == "Write hi.txt" && reader.shown?.decided == nil)
            #expect(reader.canSendBack)
            reader.pick(0)
            try await waitUntil("approved") { model.plan(for: "web/a")?.decided?.kind == Decision.allowOnce }
            // The window keeps its snapshot; the board holds the decision.
            let after = try #require(model.plan(for: "web/a"))
            #expect(after.markdown.hasPrefix("# Write hi.txt") && after.decided?.kind == Decision.allowOnce)
            #expect(model.canReadPlan("web/a"), "readable after the card is gone")
        }
    }

    /// Send Back with Reason…: Keep Planning, then the words as a prompt.
    @Test func sendBackWithAReason() async throws {
        try await withApp { _, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PLANEXIT")
            try await waitUntil("web/a asks") { model.row("web/a")?.session?.state == SessionState.needsApproval }
            let reader = model.planReader(for: "web/a")
            try await waitUntil("the plan's approval") { reader.foot == .deciding }
            reader.beginSendBack()
            #expect(reader.sendBackOpen && !reader.canSend)
            reader.reason = "Keep it to one file."
            await reader.sendBack()
            #expect(!reader.sendBackOpen && reader.sentReason == "Keep it to one file.")
            try await waitUntil("sent back") { model.plan(for: "web/a")?.decided?.kind == Decision.rejectOnce }
            #expect(reader.reasonSent == nil || reader.reasonSent == "Keep it to one file.")
        }
    }
}
