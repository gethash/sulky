import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The files sidebar's rules without a daemon: the
/// lens a workspace opens on, the narrow window, the tabs beside Chat.
@MainActor
struct FileTabsTests {
    /// Changes when the workspace has changes, else All; the chosen one
    /// wins; without git never Changes.
    @Test func lensDefaultPerWorkspace() {
        #expect(FileBrowsing.lens(chosen: nil, hasGit: true, changed: 3) == .changed)
        #expect(FileBrowsing.lens(chosen: nil, hasGit: true, changed: 0) == .all)
        #expect(FileBrowsing.lens(chosen: .agent, hasGit: true, changed: 3) == .agent)
        #expect(FileBrowsing.lens(chosen: .all, hasGit: true, changed: 3) == .all)
        #expect(FileBrowsing.lens(chosen: nil, hasGit: false, changed: 3) == .all)
        #expect(FileBrowsing.lens(chosen: .changed, hasGit: false, changed: 3) == .all)
        #expect(FileBrowsing.lens(chosen: .agent, hasGit: false, changed: 0) == .agent)
    }

    /// The lens is kept per workspace, not across them.
    @Test func lensKeptPerWorkspace() {
        var status = Fixtures.status
        let refs = status.rows.prefix(2).map(\.ref)
        for i in status.rows.indices { for j in status.rows[i].workspace.repos.indices { status.rows[i].workspace.repos[j].isGit = true } }
        let model = AppModel.staged(status: status, inbox: [], selected: refs[0])
        let files = model.files
        files.stage(ref: refs[0], children: [:], seen: [], lens: .agent, preview: nil)
        #expect(files.lens == .agent)
        files.stage(ref: refs[1], children: [:], seen: [], lens: .all, preview: nil)
        #expect(files.lens == .all)
        files.follow(ref: refs[0])
        #expect(files.lens == .agent, "back in the first workspace, its own lens")
    }

    /// Below 1,180 pt: a narrower window closes files first; opening files
    /// hides the left sidebar; showing the left sidebar closes files. Wide
    /// windows keep both.
    @Test func narrowWindowRule() {
        func r(_ w: CGFloat, _ files: Bool, _ sidebar: Bool, _ c: FilesLayout.Change) -> [Bool] {
            let x = FilesLayout.resolve(width: w, files: files, sidebar: sidebar, change: c)
            return [x.files, x.sidebar]
        }
        #expect(r(1400, true, true, .width) == [true, true])
        #expect(r(1179, true, true, .width) == [false, true])
        #expect(r(1000, true, true, .files) == [true, false])
        #expect(r(1000, true, true, .sidebar) == [false, true])
        #expect(r(1000, true, false, .width) == [true, false], "one of them open: nothing to do")
        #expect(r(1000, false, true, .sidebar) == [false, true])
        #expect(r(0, true, true, .width) == [true, true], "not measured yet")
        #expect(r(FilesLayout.narrowWidth, true, true, .files) == [true, true])
    }

    /// A single click opens a preview tab that the next click replaces in
    /// its place; a double click keeps it; the same file again is brought
    /// forward, and File ↔ Diff vs main is the same tab.
    @Test func previewReplacesKeepStays() {
        let a = FileTab.file(repo: "web", path: "a.ts")
        let b = FileTab.file(repo: "web", path: "b.ts")
        let c = FileTab.file(repo: "web", path: "c.ts")
        var t = FileTabs()
        #expect(t.isEmpty && t.active == nil)
        t.open(a, keep: false)
        #expect(t.tabs == [a] && t.preview == a && t.active == a)
        t.open(b, keep: false)
        #expect(t.tabs == [b] && t.preview == b, "the preview tab is replaced")
        t.open(b, keep: true)
        #expect(t.tabs == [b] && t.preview == nil, "a double click keeps it")
        t.open(a, keep: false)
        t.open(c, keep: false)
        #expect(t.tabs == [b, c] && t.preview == c && t.active == c, "replaced in its place, beside the kept one")
        t.open(b, keep: false)
        #expect(t.tabs == [b, c] && t.active == b && t.preview == c, "an open tab comes forward; the preview stays")
        t.open(b.toggled, keep: false)
        #expect(t.tabs == [b.toggled, c] && t.active == b.toggled && t.preview == c, "Diff vs main is the same tab")
        t.keep()
        #expect(t.preview == c, "keep acts on the active tab only when it is the preview")
        t.show(c)
        t.keep()
        #expect(t.preview == nil)
        let commit = FileTab.commit(repo: "web", sha: "abc1234def")
        t.open(commit, keep: true)
        #expect(t.tabs.last == commit && commit.title == "abc1234" && commit.path == nil && commit.toggled == commit)
    }

    /// Esc shows Chat and keeps the tabs; ⌘W closes the tab in front and
    /// brings the one before it forward, after the last one Chat.
    @Test func escAndCloseTab() {
        let a = FileTab.file(repo: "web", path: "a.ts")
        let b = FileTab.filePatch(repo: "web", path: "b.ts")
        let c = FileTab.commit(repo: "api", sha: "0123456789")
        var t = FileTabs()
        t.open(a, keep: true)
        t.open(b, keep: true)
        t.open(c, keep: false)
        t.show(nil)
        #expect(t.active == nil && t.tabs.count == 3, "Esc: Chat, the tabs stay")
        t.close()
        #expect(t.tabs.count == 3, "⌘W with Chat in front closes nothing")
        t.show(b)
        t.close()
        #expect(t.tabs == [a, c] && t.active == a, "the one before comes forward")
        t.close(c)
        #expect(t.tabs == [a] && t.active == a && t.preview == nil, "closing a tab behind keeps the front")
        t.close()
        #expect(t.isEmpty && t.active == nil, "after the last one, Chat")
    }

    /// Through the model: a tab opens in the shown workspace, Esc and ⌘W
    /// act on it, and the tab row is per workspace.
    @Test func tabsThroughTheModel() throws {
        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let repo = try #require(model.selectedRow?.workspace.repos.first)
        model.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: BrowserFile(repo: repo, path: "src/cart/tax.ts"))
        #expect(model.fileTabInFront && model.files.activeTab == .file(repo: repo.path, path: "src/cart/tax.ts"))
        #expect(model.files.picked?.path == "src/cart/tax.ts", "Copy Path and ⌘O take the tab's file")
        model.files.showChat()
        #expect(!model.fileTabInFront && model.files.picked == nil)
        model.view = .board
        #expect(!model.fileTabInFront, "the tabs are the Inbox's")
    }
}
