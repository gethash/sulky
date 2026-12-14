import Foundation
import SulkyKit
import XCTest

/// Window restoration across ⌘Q and a relaunch: the selected workspace and
/// the files sidebar come back from the scene's state (`@SceneStorage`),
/// a folded project from the settings.
final class RestorationUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    @MainActor
    func testSelectionFoldsAndFilesSurviveRelaunch() async throws {
        var o = DaemonFixture.Options()
        var api = DaemonFixture.Project()
        api.id = "api"
        api.repos = ["api"]
        o.projects = [.web, api]
        let t = try await UITestApp(o)
        let saved = SavedState()
        t.stopAfter(self) { saved.restore() }
        try await t.idle("web/a", title: "Alpha")
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "api", name: "c"))
        // macOS drops the saved state on ⌘Q unless windows are kept, and
        // UITestApp launches with it ignored.
        t.app.launchArguments = t.app.launchArguments.replacing(
            ["-ApplePersistenceIgnoreState", "YES"],
            with: ["-ApplePersistenceIgnoreState", "NO", "-NSQuitAlwaysKeepsWindows", "YES"])
        await t.launchSelecting("web/b")
        // The files sidebar starts open in the Inbox, unless a saved state
        // the test could not set aside closed it: open it, then close it
        // (⌥⌘I).
        let files = t.element("files.sidebar")
        if !files.waitForExistence(timeout: 5) {
            t.app.typeKey("i", modifierFlags: [.command, .option])
            XCTAssertTrue(files.waitForExistence(timeout: 5), "⌥⌘I opens the files sidebar")
        }
        t.app.typeKey("i", modifierFlags: [.command, .option])
        XCTAssertTrue(files.waitForNonExistence(timeout: 5), "⌥⌘I closes the files sidebar")
        // Fold api from its menu.
        let project = t.projectRow("api")
        XCTAssertTrue(t.treeRow("api/c").waitForExistence(timeout: 5))
        project.rightClick()
        t.app.menuItems["Collapse"].firstMatch.click()
        XCTAssertTrue(t.treeRow("api/c").waitForNonExistence(timeout: 5), "api folded")

        try await relaunch(t)
        XCTAssertTrue(t.treeRow("web/b").waitForExistence(timeout: 15))
        // The fold is a setting of the app's own.
        XCTAssertFalse(t.treeRow("api/c").exists, "api stays folded")
        XCTAssertEqual(t.projectRow("api").value as? String, "collapsed")
        // Selection and files sidebar are the scene's: only with a saved state.
        guard FileManager.default.fileExists(atPath: saved.path) else {
            throw XCTSkip("no saved window state after ⌘Q: XCUITest launches the app with ApplePersistenceIgnoreState, which a launch argument does not undo; the selected workspace and the files sidebar (@SceneStorage) are unchecked, the fold (a setting) is checked")
        }
        XCTAssertTrue(t.header("Beta").waitForExistence(timeout: 10), "web/b selected again")
        XCTAssertFalse(files.exists, "the files sidebar stays closed")

        // The other way: files open, api unfolded, another workspace.
        t.app.typeKey("i", modifierFlags: [.command, .option])
        XCTAssertTrue(files.waitForExistence(timeout: 5), "⌥⌘I opens the files sidebar")
        t.projectRow("api").rightClick()
        t.app.menuItems["Expand"].firstMatch.click()
        XCTAssertTrue(t.treeRow("api/c").waitForExistence(timeout: 5), "api unfolded")
        t.treeRow("web/a").click()
        await t.until("web/a selected") { t.treeRow("web/a").isSelected }

        try await relaunch(t)
        XCTAssertTrue(t.treeRow("web/a").waitForExistence(timeout: 15))
        XCTAssertTrue(t.header("Alpha").waitForExistence(timeout: 10), "web/a selected again")
        XCTAssertTrue(files.waitForExistence(timeout: 10), "the files sidebar opens again")
        XCTAssertTrue(t.treeRow("api/c").exists, "api stays unfolded")
    }

    /// ⌘Q (Quit sulky saves the window's state), then a launch.
    @MainActor
    private func relaunch(_ t: UITestApp) async throws {
        t.app.typeKey("q", modifierFlags: .command)
        XCTAssertTrue(t.app.wait(for: .notRunning, timeout: 15), "⌘Q quits")
        t.launch()
    }
}

/// Set aside the shared Debug window state for this test and restore it
/// afterwards.
struct SavedState {
    static let id = "io.sulky.dev"
    let path: String
    let aside: String

    init() {
        path = Self.locate()
        aside = path + ".uitest-" + UUID().uuidString
        if FileManager.default.fileExists(atPath: path) { try? FileManager.default.moveItem(atPath: path, toPath: aside) }
    }

    /// Drops what the test saved (wherever macOS put it by now) and puts
    /// the person's state back.
    func restore() {
        let fm = FileManager.default
        for p in Set([path, Self.locate()]) { try? fm.removeItem(atPath: p) }
        if fm.fileExists(atPath: aside) { try? fm.moveItem(atPath: aside, toPath: path) }
    }

    static func locate() -> String {
        let fm = FileManager.default
        let containers = NSHomeDirectory() + "/Library/Daemon Containers"
        for c in (try? fm.contentsOfDirectory(atPath: containers)) ?? [] {
            let dir = "\(containers)/\(c)/Data/Library/Saved Application State"
            guard let data = fm.contents(atPath: dir + "/ApplicationMapping.plist"),
                  let list = try? PropertyListSerialization.propertyList(from: data, format: nil) as? [Any] else { continue }
            // Pairs: the app's identity, then its state's UUID.
            for i in stride(from: 0, to: list.count - 1, by: 2) {
                let entry = (list[i] as? [String: Any])?["protected"] as? [String: Any]
                if entry?["signingIdentifier"] as? String == id, let uuid = list[i + 1] as? String {
                    return "\(dir)/\(uuid).savedState"
                }
            }
        }
        return NSHomeDirectory() + "/Library/Saved Application State/\(id).savedState"
    }
}
