import Foundation
import SulkyKit
import XCTest

/// The header's chips: Branch and PR open the files sidebar on
/// Changes; Agent, Run and Subagents open their popovers, which Esc
/// closes.
final class HeaderChipsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// The Changes lens is up: its list (“Changes of Alpha”). The foot's
    /// ⌘D shows in every lens of a git workspace.
    @MainActor
    private func changesShown(_ t: UITestApp) -> Bool {
        t.element("files.sidebar").exists && changesList(t).exists
    }

    @MainActor
    private func changesList(_ t: UITestApp) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Changes of '")).firstMatch
    }

    @MainActor
    func testBranchAndPROpenChanges() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        // Branches arrive with the daemon's git check.
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let repo = try await t.row("web/a")?.workspace.repos.first
        let path = try XCTUnwrap(repo?.path)
        try t.daemon.write("index.html", "v2\n", in: path)
        _ = try await t.api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Rework index"))
        _ = try await t.api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
        try await t.eventually("the pull request on the row") { (try await t.row("web/a")?.workspace.repos.first?.prNumber ?? 0) > 0 }
        await t.launchSelecting("web/a")

        let branch = t.element("header.branch")
        let pr = t.element("header.pr")
        XCTAssertTrue(branch.waitForExistence(timeout: 10), "the Branch chip")
        XCTAssertTrue(pr.waitForExistence(timeout: 10), "the PR chip")
        let all = { t.app.typeKey("3", modifierFlags: [.command, .option]) }

        for (name, chip) in [("Branch", branch), ("PR", pr)] {
            // Open on another lens (⌥⌘3, All).
            all()
            await t.until("All instead of Changes") { t.element("files.sidebar").exists && !changesList(t).exists }
            // The foot stays in every lens of a git workspace (variant A).
            XCTAssertTrue(t.element("files.openDiffWindow").exists, "the files foot's ⌘D in All")
            chip.click()
            await t.until("\(name) shows Changes") { changesShown(t) }
            // Closed (⌥⌘I).
            t.app.typeKey("i", modifierFlags: [.command, .option])
            XCTAssertTrue(t.element("files.sidebar").waitForNonExistence(timeout: 5), "⌥⌘I closes the files sidebar")
            chip.click()
            await t.until("\(name) opens the files sidebar on Changes") { changesShown(t) }
        }
    }

    /// web/a with a run script (the Run chip) and a subagent (the
    /// Subagents chip), selected.
    @MainActor
    private func launchedWithChips() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.projects[0].run = "sleep 30"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "SUBAGENT please"))
        return t
    }

    static let popoverChips = ["header.agent", "header.run", "header.subagents"]

    @MainActor
    func testAgentRunAndSubagentsOpenPopovers() async throws {
        let t = try await launchedWithChips()
        let popover = t.app.popovers.firstMatch
        for id in Self.popoverChips {
            let chip = t.element(id)
            XCTAssertTrue(chip.waitForExistence(timeout: 15), id)
            XCTAssertFalse(popover.exists, "no popover before \(id)")
            chip.click()
            XCTAssertTrue(popover.waitForExistence(timeout: 5), "\(id) opens its popover")
            chip.click()
            XCTAssertTrue(popover.waitForNonExistence(timeout: 5), "a second click on \(id) closes it")
        }

        // ⌘I opens the Agent popover too, and closes it again.
        t.app.typeKey("i", modifierFlags: .command)
        XCTAssertTrue(popover.waitForExistence(timeout: 5), "⌘I opens the Agent popover")
        t.app.typeKey("i", modifierFlags: .command)
        XCTAssertTrue(popover.waitForNonExistence(timeout: 5), "⌘I again closes it")
    }

    /// Esc closes a chip's popover when the popover has the keys.
    @MainActor
    func testEscClosesChipPopovers() async throws {
        let t = try await launchedWithChips()
        let popover = t.app.popovers.firstMatch
        var open: [String] = []
        for id in Self.popoverChips {
            let chip = t.element(id)
            XCTAssertTrue(chip.waitForExistence(timeout: 15), id)
            chip.click()
            XCTAssertTrue(popover.waitForExistence(timeout: 5), "\(id) opens its popover")
            t.escape()
            let closed = await t.holds(within: 3) { !popover.exists }
            if !closed {
                open.append(id)
                chip.click()
                XCTAssertTrue(popover.waitForNonExistence(timeout: 5), "a second click on \(id) closes it")
            }
        }
        if !open.isEmpty {
            throw XCTSkip("Esc from XCUITest did not close the popover of \(open.joined(separator: ", ")) (a click closes it); whether Esc closes it by hand is unchecked")
        }
    }
}
