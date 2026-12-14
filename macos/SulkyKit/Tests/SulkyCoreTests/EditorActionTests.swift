import Foundation
import SulkyKit
import Testing

/// Open in <editor>: when it is offered and what it says, the file argv for
/// a file in no workspace, and the Settings pop-up's items.
struct EditorActionTests {
    private func info(_ id: String, _ name: String, _ path: String = "") -> EditorInfo {
        EditorInfo(id: id, name: name, path: path.isEmpty ? "/usr/local/bin/" + id : path)
    }

    private func config(name: String = "auto", found: [EditorInfo], label: String = "") -> EditorConfig {
        let r = name == "auto" ? found.first : found.first { $0.id == name }
        return EditorConfig(name: name, nameLabel: label, resolved: r, available: r != nil, found: found,
                            known: [info("vscode", "VS Code"), info("zed", "Zed"), info("nova", "Nova")])
    }

    @Test func namedWhenFound() {
        let a = EditorAction(config: config(found: [info("zed", "Zed")]), remote: false)
        #expect(a.menuEnabled && a.inlineVisible)
        #expect(a.titleName == "Zed")
        #expect(!a.opensCodeWorkspace)
        #expect(EditorAction(config: config(found: [info("vscode", "VS Code")]), remote: false).opensCodeWorkspace)
        #expect(EditorAction(config: config(found: [info("grokbuild", "Grok Build")]), remote: false).opensCodeWorkspace)
        #expect(!EditorAction(config: config(found: [info("goland", "GoLand")]), remote: false).opensCodeWorkspace)
    }

    /// Nothing found: no editor to name, the menu item off, no button.
    @Test func noneFound() {
        let a = EditorAction(config: config(found: []), remote: false)
        #expect(!a.menuEnabled && !a.inlineVisible)
        #expect(a.titleName == nil)
        #expect(!a.opensCodeWorkspace)
    }

    /// A daemon on another machine: the editor here cannot open its files.
    @Test func remoteDaemon() {
        let a = EditorAction(config: config(found: [info("zed", "Zed")]), remote: true)
        #expect(!a.menuEnabled && !a.inlineVisible)
        #expect(a.titleName == nil)
        #expect(!a.opensCodeWorkspace)
    }

    /// Before config.editor answered nothing shows; an older daemon (no such
    /// method) keeps VS Code.
    @Test func unknownAndOlderDaemon() {
        #expect(!EditorAction(config: nil, remote: false).menuEnabled)
        let old = EditorAction(config: nil, legacy: true, remote: false)
        #expect(old.menuEnabled && old.inlineVisible)
        #expect(old.titleName == "VS Code")
        #expect(old.opensCodeWorkspace)
        #expect(!EditorAction(config: nil, legacy: true, remote: true).menuEnabled)
    }

    @Test func fileArgv() {
        let zed = config(found: [info("zed", "Zed", "/usr/local/bin/zed")])
        #expect(EditorAction.argv(opening: "/p/plan.md", with: zed) == ["/usr/local/bin/zed", "/p/plan.md"])
        // An editor found as an app only.
        let app = config(found: [info("bbedit", "BBEdit", "/Applications/BBEdit.app")])
        #expect(EditorAction.argv(opening: "/p/plan.md", with: app) == ["open", "-a", "/Applications/BBEdit.app", "/p/plan.md"])
        let nova = config(found: [info("nova", "Nova", "/Applications/Nova.app/Contents/SharedSupport/nova")])
        #expect(EditorAction.argv(opening: "/p/plan.md", with: nova) == ["/Applications/Nova.app/Contents/SharedSupport/nova", "open", "/p/plan.md"])
        #expect(EditorAction.argv(opening: "/p/plan.md", with: config(found: [])) == nil)
        #expect(EditorAction.argv(opening: "/p/plan.md", with: nil) == nil)
        #expect(EditorAction.argv(opening: "", with: zed) == nil)
    }

    @Test func automaticNamesTheFirstFound() {
        let c = EditorChoices(config(found: [info("vscode", "VS Code"), info("zed", "Zed")]))
        #expect(c.selection == "auto")
        #expect(c.automatic.name == "VS Code")
        #expect(c.found.map(\.id) == ["vscode", "zed"])
        #expect(c.missing == nil)
        #expect(c.note == .found(path: "/usr/local/bin/vscode"))
    }

    @Test func nothingFound() {
        let c = EditorChoices(config(found: []))
        #expect(c.automatic.name == nil)
        #expect(c.found.isEmpty)
        #expect(c.note == .noneFound)
    }

    /// An editor set in config.toml that is not installed stays, checked.
    @Test func setButMissingStays() {
        let c = EditorChoices(config(name: "nova", found: [info("vscode", "VS Code")], label: "Nova"))
        #expect(c.selection == "nova")
        #expect(c.missing == EditorChoices.Item(id: "nova", name: "Nova", installed: false))
        #expect(c.found.map(\.id) == ["vscode"])
        #expect(c.note == .missing)
        // Without the daemon's label the known list names it, then the id.
        #expect(EditorChoices(config(name: "nova", found: [])).missing?.name == "Nova")
        #expect(EditorChoices(EditorConfig(name: "x", found: [])).missing?.name == "x")
    }

    @Test func setAndInstalled() {
        let c = EditorChoices(config(name: "zed", found: [info("vscode", "VS Code"), info("zed", "Zed")]))
        #expect(c.selection == "zed")
        #expect(c.missing == nil)
        #expect(c.note == .found(path: "/usr/local/bin/zed"))
    }
}
