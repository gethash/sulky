import Foundation
import SulkyKit
import XCTest

/// Opening a proposed pull request (issue #4): the push and the forge take
/// seconds, and for those seconds Open Pull Request reads “Opening…” and
/// cannot be pressed, Decline… cannot either, and the result line says
/// what is under way until the answer replaces it. The fake forge holds the
/// pull request for a while; the card is the one above the composer.
final class ProposalUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// The result line's words, by its spoken label.
    @MainActor
    private func line(_ t: UITestApp, _ text: String) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
    }

    @MainActor
    func testOpenPullRequestShowsItIsOpening() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let found = try await t.row("web/a")
        let path = try XCTUnwrap(found?.workspace.repos.first?.path, "web/a's repo")
        try t.daemon.write("alpha.txt", "agent\n", in: path)
        try await t.say("web/a", #"MCPCALL:sulky.commit {"message":"agent change"}"#, want: "committed")
        try await t.say("web/a", #"MCPCALL:sulky.pull_request {"title":"Alpha change"}"#, want: "Proposed")
        try await t.daemon.fakeGH?.setDelay(ms: 3000)
        await t.launchSelecting("web/a")

        let open = t.element("proposal.open")
        let decline = t.element("proposal.decline")
        guard await t.until("the proposal card", timeout: 15, { open.exists }) else { return }
        XCTAssertTrue(open.isEnabled && decline.isEnabled, "both buttons usable before")
        XCTAssertEqual(open.label, "Open Pull Request")

        open.click()
        await t.until("Opening… at once") { open.label == "Opening…" }
        XCTAssertFalse(open.isEnabled, "Opening… cannot be pressed")
        XCTAssertFalse(decline.isEnabled, "Decline… waits for the answer")
        XCTAssertTrue(line(t, "opening the pull request in Alpha…").waitForExistence(timeout: 5), "the result line says what is under way")

        await t.until("the card leaves", timeout: 20) { !open.exists }
        XCTAssertTrue(line(t, "pushed web, opened PR #1").waitForExistence(timeout: 10), "the answer replaces the line")
        let pulls = try await t.daemon.fakeGH?.pulls("web") ?? []
        XCTAssertEqual(pulls.count, 1, "one pull request, however often it was clicked: \(pulls)")
    }
}
