import AppKit
import ApplicationServices
import SulkyKit
import XCTest

/// The menu bar against the register's tables in docs/reference/app-keys.md
/// (which `HelpOverlayTests.keyReferenceMatchesRegister` pins to the
/// register): every command under “Menus” is an item of its menu, and the
/// one that carries a shortcut there carries it in the menu bar; the Diff
/// window's own ⌘ shortcuts are items of View › Diff.
final class MenusUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    @MainActor
    func testEveryMenuCommandIsInItsMenu() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")

        let rows = try KeyTable.menus()
        XCTAssertGreaterThan(rows.count, 60, "the Menus tables of app-keys.md")
        for (menu, items) in Dictionary(grouping: rows, by: \.menu).sorted(by: { $0.key < $1.key }) {
            let bar = t.menuBarItem(menu)
            XCTAssertTrue(bar.waitForExistence(timeout: 5), "the \(menu) menu")
            bar.click()
            for row in items {
                if let why = KeyRow.missing[row.command] {
                    // Looked up outside the closure: a waitFor… inside
                    // XCTExpectFailure blocks an async test for good.
                    let found = t.menuItem(row, in: bar)
                    XCTExpectFailure(why) { XCTAssertTrue(found, "\(menu) › \(row.title) (\(row.command))") }
                } else {
                    XCTAssertTrue(t.menuItem(row, in: bar), "\(menu) › \(row.title) (\(row.command))")
                }
            }
            t.escape()
            t.escape()
        }
    }

    @MainActor
    func testMenuShortcutsAreTheRegistersShortcuts() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let shown = try MenuShortcuts.read(t)

        let rows = try KeyTable.menus()
        // A shortcut listed for more than one command (⌘⌫: Deny, Remove
        // Queued Prompt, Archive…) is on the first item; the others are
        // routed by scope and carry none (MenuCommands.items).
        var taken = Set<String>()
        for row in rows {
            let path = row.menu + " › " + row.title
            guard let found = row.titles.lazy.compactMap({ shown[row.menu]?[$0] }).first else {
                if KeyRow.missing[row.command] == nil { XCTFail("\(path) (\(row.command)) is not in the menu bar") }
                continue
            }
            let want = row.shortcut.flatMap { taken.insert($0).inserted ? $0 : nil }
            XCTAssertEqual(found, want ?? "", "\(path) (\(row.command))")
        }

        // View › Diff: the Diff window's ⌘ shortcuts with ⌥ or ⌃ are its
        // items' own; bare and plain-⌘ keys stay routed (no key there).
        let diff = try KeyTable.rows(under: "Diff window")
        XCTAssertGreaterThan(diff.count, 10, "the Diff window table of app-keys.md")
        for row in diff {
            guard let found = shown["View › Diff"]?[row.title] else {
                XCTFail("View › Diff › \(row.title) (\(row.command)) is not in the menu bar")
                continue
            }
            let own = row.shortcut.map { $0.contains("⌘") && ($0.contains("⌥") || $0.contains("⌃")) } ?? false
            XCTAssertEqual(found, own ? row.shortcut! : "", "View › Diff › \(row.title) (\(row.command))")
        }
    }
}

/// A row of a register table of docs/reference/app-keys.md.
struct KeyRow {
    let menu: String
    let command: String
    let shortcut: String?
    let title: String

    /// The titles the item may carry: some change with the state (Show
    /// Files is Hide Files while they show).
    var titles: [String] { [title] + (KeyRow.stateTitles[title] ?? []) }

    static let stateTitles = [
        "Show Files": ["Hide Files"],
        "Show Terminal": ["Hide Terminal"],
        "Expand All Tool Output": ["Collapse All Tool Output"],
        "Rerun Setup": ["Retry Start"],
    ]

    /// Known gaps between the register and the menu bar.
    static let missing = [
        "restartDaemon": "Restart Daemon is in the register's sulky menu, but MenuCommands places only About, Check for Updates…, Install Command Line Tool…, Uninstall sulky… and Quit there",
    ]

    /// Items in a submenu of their menu (Inbox › Show).
    static let submenus = ["splitAll": "Show", "splitApprove": "Show", "splitAsk": "Show", "splitReview": "Show"]
}

enum KeyTable {
    static func text() throws -> String {
        try String(contentsOfFile: DaemonFixture.repoRoot + "/docs/reference/app-keys.md", encoding: .utf8)
    }

    /// The tables under “## Menus”, each row with its menu bar title.
    static func menus() throws -> [KeyRow] {
        var out: [KeyRow] = []
        var inMenus = false
        var menu = ""
        for line in try text().components(separatedBy: "\n") {
            if line.hasPrefix("## ") { inMenus = line == "## Menus"; continue }
            guard inMenus else { continue }
            if line.hasPrefix("### ") {
                // “### Workspace menu: the agent” is the Workspace menu.
                let head = String(line.dropFirst(4))
                menu = head.components(separatedBy: " menu").first ?? head
                continue
            }
            if let row = row(line, menu: menu) { out.append(row) }
        }
        return out
    }

    /// The table under a “### ” heading outside the menus.
    static func rows(under heading: String) throws -> [KeyRow] {
        var out: [KeyRow] = []
        var inside = false
        for line in try text().components(separatedBy: "\n") {
            if line.hasPrefix("#") { inside = line == "### " + heading; continue }
            if inside, let row = row(line, menu: heading) { out.append(row) }
        }
        return out
    }

    /// `| command | shortcut | key | scope | title | help |`.
    private static func row(_ line: String, menu: String) -> KeyRow? {
        guard line.hasPrefix("| ") else { return nil }
        let cells = line.split(separator: "|", omittingEmptySubsequences: false).dropFirst().dropLast()
            .map { $0.trimmingCharacters(in: .whitespaces) }
        guard cells.count == 6, cells[0] != "Command", !cells[0].hasPrefix("---") else { return nil }
        return KeyRow(menu: menu, command: cells[0], shortcut: cells[1] == "–" ? nil : cells[1], title: cells[4])
    }
}

extension UITestApp {
    /// Whether a register row's item is in its open menu: in a submenu
    /// after hovering it; Quit and Stop Daemon shows while ⌥ is held.
    func menuItem(_ row: KeyRow, in bar: XCUIElement) -> Bool {
        var scope = bar
        if let sub = KeyRow.submenus[row.command] {
            let parent = bar.menuItems[sub].firstMatch
            guard parent.waitForExistence(timeout: 2) else { return false }
            parent.hover()
            scope = parent
        }
        if row.titles.contains(where: { scope.menuItems[$0].firstMatch.exists }) { return true }
        if scope.menuItems[row.title].firstMatch.waitForExistence(timeout: 2) { return true }
        var alternate = false
        XCUIElement.perform(withKeyModifiers: .option) {
            alternate = row.titles.contains { scope.menuItems[$0].firstMatch.exists }
        }
        return alternate
    }
}

/// The menu bar's items and their key equivalents as the app's
/// accessibility reports them (AXMenuItemCmdChar, …Modifiers, …Glyph),
/// which XCUITest does not expose: “⇧⌘C”, "" for none. Keyed by menu bar
/// title, then item title; a submenu is its own menu (“View › Diff”).
enum MenuShortcuts {
    static func read(_ t: UITestApp) throws -> [String: [String: String]] {
        guard AXIsProcessTrusted() else {
            throw XCTSkip("the UI test runner may not use the accessibility API (System Settings › Privacy & Security › Accessibility): shortcuts unchecked, testEveryMenuCommandIsInItsMenu still checks the items")
        }
        let pid = try XCTUnwrap(NSRunningApplication.runningApplications(withBundleIdentifier: "io.sulky.dev")
            .filter { $0.bundleURL?.path.contains("DerivedData") == true }
            .max { ($0.launchDate ?? .distantPast) < ($1.launchDate ?? .distantPast) }?.processIdentifier, "the app under test")
        let app = AXUIElementCreateApplication(pid)
        let bar = try XCTUnwrap(attribute(app, kAXMenuBarAttribute) as AXUIElement?, "the app's menu bar")
        var out: [String: [String: String]] = [:]
        for item in children(bar) {
            let title: String = attribute(item, kAXTitleAttribute) ?? ""
            guard !title.isEmpty, title != "Apple" else { continue }
            for menu in children(item) { collect(menu, name: title, into: &out) }
        }
        return out
    }

    private static func collect(_ menu: AXUIElement, name: String, into out: inout [String: [String: String]]) {
        for item in children(menu) {
            let title: String = attribute(item, kAXTitleAttribute) ?? ""
            guard !title.isEmpty else { continue }
            out[name, default: [:]][title] = shortcut(item)
            for sub in children(item) { collect(sub, name: name + " › " + title, into: &out) }
        }
    }

    private static func shortcut(_ item: AXUIElement) -> String {
        let char: String = attribute(item, kAXMenuItemCmdCharAttribute) ?? ""
        let glyph: Int = attribute(item, kAXMenuItemCmdGlyphAttribute) ?? 0
        let virtual: Int = attribute(item, kAXMenuItemCmdVirtualKeyAttribute) ?? -1
        let mods: Int = attribute(item, kAXMenuItemCmdModifiersAttribute) ?? 0
        let key: String
        switch char {
        case "\r", "\u{3}": key = "↩"
        case "\u{8}", "\u{7f}": key = "⌫"
        case "\u{F700}": key = "↑"
        case "\u{F701}": key = "↓"
        case "": key = glyphs[glyph] ?? virtualKeys[virtual] ?? ""
        default: key = char.uppercased()
        }
        guard !key.isEmpty else { return "" }
        var s = ""
        if mods & 4 != 0 { s += "⌃" }
        if mods & 2 != 0 { s += "⌥" }
        if mods & 1 != 0 { s += "⇧" }
        if mods & 8 == 0 { s += "⌘" }
        return s + key
    }

    /// kMenuReturnGlyph, kMenuEnterGlyph, kMenuDeleteLeftGlyph, the arrows.
    private static let glyphs = [0x0B: "↩", 0x04: "↩", 0x17: "⌫", 0x68: "↑", 0x6A: "↓"]
    private static let virtualKeys = [36: "↩", 76: "↩", 51: "⌫", 126: "↑", 125: "↓"]

    private static func attribute<T>(_ e: AXUIElement, _ name: String) -> T? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(e, name as CFString, &value) == .success, let value else { return nil }
        if T.self == AXUIElement.self, CFGetTypeID(value) == AXUIElementGetTypeID() { return (value as! T) }
        return value as? T
    }

    private static func children(_ e: AXUIElement) -> [AXUIElement] {
        attribute(e, kAXChildrenAttribute) ?? []
    }
}
