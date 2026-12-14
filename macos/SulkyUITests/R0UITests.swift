import SulkyKit
import XCTest

/// Round R0 of the hand test, through the real window: the inbox lists a
/// session that waits, an approval is answered by key and by click, ⌘F
/// focuses the toolbar's search field (finding 5).
final class R0UITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    @MainActor
    func testSearchFieldTakesFocusOnCommandF() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let api = t.api
        _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        _ = try await api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/a", prompt: "PERMIT"))
        t.launch()
        let row = t.element("inbox.row.web/a")
        XCTAssertTrue(row.waitForExistence(timeout: 15), "the waiting workspace in the sidebar")

        // From the sidebar.
        row.click()
        t.app.typeKey("f", modifierFlags: .command)
        // The system's toolbar search field (`.searchable`).
        let field = t.app.searchFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        t.app.typeText("bana")
        XCTAssertEqual(field.value as? String, "bana", "⌘F from the sidebar focuses the search field")
        t.app.typeKey(.escape, modifierFlags: [])
        XCTAssertEqual(field.value as? String, "", "Esc clears it")

        // From the composer.
        let composer = t.app.textViews.matching(NSPredicate(format: "label BEGINSWITH 'Message to'")).firstMatch
        if composer.waitForExistence(timeout: 5) {
            composer.click()
            t.app.typeKey("f", modifierFlags: .command)
            t.app.typeText("nana")
            XCTAssertEqual(field.value as? String, "nana", "⌘F from the composer focuses the search field")
            t.app.typeKey(.escape, modifierFlags: [])
        }
        await t.stop()
    }

    @MainActor
    func testApprovalAnsweredByKeyAndClick() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let api = t.api
        _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        _ = try await api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/a", prompt: "PERMIT:2"))
        t.launch()
        let row = t.element("inbox.row.web/a")
        XCTAssertTrue(row.waitForExistence(timeout: 15))
        row.click()
        let allow = t.app.buttons["approval.allowOnce"].firstMatch
        XCTAssertTrue(allow.waitForExistence(timeout: 10), "the approval card")

        // ⌘↩ with the sidebar focused answers the first approval.
        t.app.typeKey(.return, modifierFlags: .command)
        try await t.eventually("the first approval answered") {
            let open = try await api.call(SulkyMethods.approvalList, ApprovalListParams(all: true))
            return open.filter { !$0.decision.isEmpty }.count == 1
        }
        // The second one, by click.
        XCTAssertTrue(allow.waitForExistence(timeout: 10), "the second approval card")
        allow.click()
        try await t.eventually("the second approval answered") {
            let all = try await api.call(SulkyMethods.approvalList, ApprovalListParams(all: true))
            return all.count == 2 && all.allSatisfy { !$0.decision.isEmpty }
        }
        XCTAssertTrue(allow.waitForNonExistence(timeout: 10), "the card leaves")
        await t.stop()
    }
}
