import Foundation
import Testing
@testable import Sulky

/// The help overlay (`?`) and docs/reference/app-keys.md both
/// come from the register: these tests keep them from drifting.
@MainActor
struct HelpOverlayTests {
    /// Pin the commands and stops shown in each shortcut group.
    @Test func overlayShowsBoard72() {
        let shown = HelpGroup.allCases.map { g in HelpOverlay.rows(g, singleKeys: true).map { "\($0.key) \(english($0.text))" } }
        #expect(shown == [
            ["n next waiting", "a allow once", "A always allow", "x deny", "p reply"],
            ["Space peek", "z snooze", "e acknowledge", "⌃1–4 splits"],
            ["c cancel turn", "s stop agent", "H hand off", "R reclaim", "⌘I agent", "v subagents", "⇧⌘. stop subagent"],
            ["N new", "d diff", "C commit", "P push and PR", "u rerun setup", "⌥⌘I files"],
        ])
        // Without single keys the ⌘ shortcuts, and rows without one leave.
        let off = HelpGroup.allCases.flatMap { HelpOverlay.rows($0, singleKeys: false).map(\.key) }
        #expect(off == ["⌘J", "⌘↩", "⇧⌘↩", "⌘⌫", "⌘R", "⌘Y", "⌃⌘E", "⌃1–4", "⌘.", "⌥⌘.", "⇧⌘H", "⇧⌘R", "⌘I", "⇧⌘.", "⌘N", "⌘D", "⇧⌘C", "⇧⌘P", "⇧⌘U", "⌥⌘I"])
    }

    @Test func groupsInOrderAndNotEmpty() {
        #expect(HelpGroup.allCases == [.attention, .triage, .session, .workspace])
        for g in HelpGroup.allCases {
            #expect(!HelpOverlay.rows(g, singleKeys: true).isEmpty, "\(g) shows no row")
            #expect(!HelpOverlay.rows(g, singleKeys: false).isEmpty, "\(g) shows no row without single keys")
        }
    }

    /// A command's help text shows in the overlay: a row of the register
    /// never ends up hidden by a missing key. Commands kept out have no
    /// row at all (the reason is a comment in the register).
    @Test func everyHelpTextShows() {
        let shown = Set(HelpGroup.allCases.flatMap { HelpOverlay.rows($0, singleKeys: true).map(\.id) })
        for c in AppCommand.all {
            guard let h = c.help else { continue }
            #expect(!english(h.text).isEmpty, "\(c.id): empty help text")
            if c.ready { #expect(shown.contains(c.id), "\(c.id) has help text but no row") }
        }
        // Gallery: every row, ready or not.
        let all = Set(HelpGroup.allCases.flatMap { HelpOverlay.rows($0, singleKeys: true, includeUnready: true).map(\.id) })
        #expect(all == Set(AppCommand.all.filter { $0.help != nil }.map(\.id)))
    }

    @Test func noDuplicateRows() {
        for g in HelpGroup.allCases {
            let orders = AppCommand.all.compactMap { $0.help?.group == g ? $0.help?.order : nil }.sorted()
            #expect(orders == Array(stride(from: 1, through: orders.count, by: 1)), "\(g): places \(orders) are not 1…n")
        }
        for singleKeys in [true, false] {
            let keys = HelpGroup.allCases.flatMap { HelpOverlay.rows($0, singleKeys: singleKeys).map(\.key) }
            #expect(Set(keys).count == keys.count, "a key shows twice: \(keys)")
            let texts = HelpGroup.allCases.flatMap { HelpOverlay.rows($0, singleKeys: singleKeys).map { english($0.text) } }
            #expect(Set(texts).count == texts.count, "a text shows twice: \(texts)")
        }
    }

    /// A run (⌃1–4) spans commands with the same modifiers, and only its
    /// first has a row.
    @Test func runsAreOneRow() {
        for c in AppCommand.all {
            guard case .through(let lastID)? = c.help?.cap else { continue }
            let last = AppCommand.command(lastID)
            #expect(last.help == nil, "\(lastID) has a row of its own inside \(c.id)'s run")
            #expect(c.shortcut != nil && c.shortcut?.modifiers == last.shortcut?.modifiers, "\(c.id)…\(lastID) differ in modifiers")
            let ids = AppCommand.all.map(\.id)
            if let a = ids.firstIndex(of: c.id), let b = ids.firstIndex(of: lastID) {
                #expect(a < b, "\(c.id)'s run ends before it starts")
                for inner in ids[(a + 1)...b] {
                    #expect(AppCommand.command(inner).help == nil, "\(inner) sits inside \(c.id)'s run with a row of its own")
                }
            }
        }
        #expect(HelpOverlay.cap(AppCommand.command(.splitAll), singleKeys: true) == "⌃1–4")
    }

    // MARK: docs/reference/app-keys.md

    /// The reference lists every command of the register under its menu or
    /// scope, with exactly the register's shortcut, key, scope, title and
    /// help text, and the overlay's rows in the overlay's order.
    @Test func keyReferenceMatchesRegister() throws {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appending(path: "docs/reference/app-keys.md")
        let text = try String(contentsOf: file, encoding: .utf8)
        let doc = KeyReference(text)

        // The register tables.
        var listed: [CommandID: Int] = [:]
        for row in doc.commands {
            guard let id = CommandID(rawValue: row.cells[0]) else {
                Issue.record("app-keys.md lists \(row.cells[0]), which the register does not have")
                continue
            }
            listed[id, default: 0] += 1
            let c = AppCommand.command(id)
            let want = [id.rawValue, c.shortcut?.display ?? "–", c.key.map(Self.keyName) ?? "–", c.scope.rawValue,
                        english(c.title), c.help.map { english($0.text) } ?? "–"]
            #expect(row.cells == want, "app-keys.md: \(id) says \(row.cells), the register \(want)")
            #expect(row.heading == Self.heading(c), "app-keys.md: \(id) is under “\(row.heading)”, belongs under “\(Self.heading(c))”")
        }
        for id in CommandID.allCases where listed[id] != 1 {
            Issue.record("app-keys.md lists \(id) \(listed[id] ?? 0) times")
        }

        // The overlay's table, row by row.
        let want = HelpGroup.allCases.flatMap { g in
            let off = Dictionary(uniqueKeysWithValues: HelpOverlay.rows(g, singleKeys: false).map { ($0.id, $0.key) })
            return HelpOverlay.rows(g, singleKeys: true).map { [english(g.title), $0.key, off[$0.id] ?? "–", english($0.text), $0.id.rawValue] }
        }
        #expect(doc.overlay.map(\.cells) == want, "app-keys.md: the help overlay table differs from the overlay")
    }

    /// The heading a command's row sits under: its menu, else its scope.
    static func heading(_ c: AppCommand) -> String {
        switch c.menu {
        case .app: return "sulky menu"
        case .file: return "File menu"
        case .view: return "View menu"
        case .go: return "Go menu"
        case .session: return "Workspace menu: the agent"
        case .inbox: return "Inbox menu"
        case .workspace: return "Workspace menu: the workspace"
        case .window: return "Window menu"
        case .help: return "Help menu"
        case .none:
            switch c.scope {
            case .main: return "Elsewhere"
            case .approvalCard: return "Approval card"
            case .planCard: return "Approve Plan card"
            case .questionCard: return "Question card"
            case .workspace: return "Workspace"
            case .queuedLine: return "Queued prompt"
            case .composer: return "Composer"
            case .diff: return "Diff window"
            case .peek: return "Peek"
            case .suggestedRule: return "Suggested rule"
            case .files: return "Files"
            case .terminalStrip: return "Terminal strip"
            case .subagentList: return "Subagents list"
            case .lane: return "Subagent lane"
            case .transcript: return "Transcript"
            }
        }
    }

    static func keyName(_ key: String) -> String { key == " " ? "Space" : key }
}

/// The register's source text, in English whatever the test machine's
/// language.
@MainActor
private func english(_ r: LocalizedStringResource) -> String {
    var r = r
    r.locale = Locale(identifier: "en")
    return String(localized: r)
}

/// The tables of app-keys.md: rows of the register tables with the `###`
/// heading above them, and the help overlay's table.
private struct KeyReference {
    struct Row {
        let heading: String
        let cells: [String]
    }

    static let commandHeader = "| Command | Shortcut | Key | Scope | Title | Help |"
    static let overlayHeader = "| Group | Key | Single keys off | Says | Command |"

    var commands: [Row] = []
    var overlay: [Row] = []

    init(_ text: String) {
        var heading = ""
        var table: String?
        for raw in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("#") {
                heading = line.drop { $0 == "#" }.trimmingCharacters(in: .whitespaces)
                table = nil
                continue
            }
            guard line.hasPrefix("|") else { table = nil; continue }
            if line == Self.commandHeader || line == Self.overlayHeader { table = line; continue }
            guard let t = table, !line.hasPrefix("|---") else { continue }
            let cells = line.dropFirst().dropLast().split(separator: "|", omittingEmptySubsequences: false)
                .map { $0.trimmingCharacters(in: .whitespaces) }
            if t == Self.commandHeader { commands.append(Row(heading: heading, cells: cells)) } else { overlay.append(Row(heading: heading, cells: cells)) }
        }
    }
}
