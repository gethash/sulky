import SulkyKit
import SwiftUI
@testable import Sulky

/// Open in Editor (board 22d): the editor found, none found, a configured
/// one that is missing, and a daemon on another machine. The other boards
/// draw VS Code (`AppModel.stagedEditor`).
extension Fixtures {
    private static func editorInfo(_ id: String, _ name: String) -> EditorInfo {
        EditorInfo(id: id, name: name, path: "/usr/local/bin/" + (id == "vscode" ? "code" : id == "sublime" ? "subl" : id))
    }

    /// Automatic picked Zed.
    static let editorZed = EditorConfig(name: "auto", resolved: editorInfo("zed", "Zed"), available: true,
                                        found: [editorInfo("zed", "Zed"), editorInfo("sublime", "Sublime Text")])
    /// Nothing found; Automatic.
    static let editorNone = EditorConfig(name: "auto", found: [])
    /// Nova is set in config.toml but not installed.
    static let editorNovaMissing = EditorConfig(name: "nova", nameLabel: "Nova",
                                                found: [editorInfo("vscode", "VS Code"), editorInfo("zed", "Zed"), editorInfo("sublime", "Sublime Text")])
}

extension Scenes {
    /// checkout-v2's Changes lens (the repo head with its buttons) with the
    /// given editor.
    static func repoHead(editor: EditorConfig?) -> AnyView {
        var status = Fixtures.status
        if let i = status.rows.firstIndex(where: { $0.ref == "shop/checkout-v2" }) {
            status.rows[i].workspace.repos[0].prNumber = 57
            status.rows[i].workspace.repos[0].prState = "draft"
        }
        let diff = [RepoDiff(repo: "web", path: "/w/web",
                             numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true)], ahead: 3, behindOrigin: 0),
                    RepoDiff(repo: "api", path: "/w/api")]
        let m = AppModel.staged(status: status, inbox: [], selected: "shop/checkout-v2", diff: diff, editor: editor)
        m.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .changed, preview: nil)
        return AnyView(ChangesLens(row: m.row(for: "shop/checkout-v2")!).environment(m)
            .frame(width: 300, height: 460, alignment: .top).background(Palette.sidebar))
    }

    static func diffWindow(editor: EditorConfig?) -> AnyView {
        var status = Fixtures.status
        status.conflicts = Fixtures.conflicts
        let m = AppModel.staged(status: status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk, editor: editor)
        return AnyView(DiffWindowContent(diff: DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.patchDiff, selected: "src/cart/tax.ts"))
            .environment(m))
    }

    static func daemonTab(editor: EditorConfig?) -> AnyView {
        AnyView(DaemonSettings(staged: Fixtures.doctor, path: ConfigPathResult(configured: Fixtures.shellPath, effective: Fixtures.shellPath))
            .environment(AppModel.staged(status: Fixtures.status, inbox: [], editor: editor)))
    }

    static let editorScenes: [GalleryScene] = [
        GalleryScene(id: "22d-editor", source: .board, title: "Open in Editor: the repo head with an editor and without", width: 640) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top, spacing: 24) {
                    VStack(alignment: .leading, spacing: 4) { Caption("found: Zed"); repoHead(editor: Fixtures.editorZed) }
                    VStack(alignment: .leading, spacing: 4) { Caption("not found: the button is gone, nothing moves up"); repoHead(editor: Fixtures.editorNone) }
                }
            }.padding(16))
        },
        GalleryScene(id: "22d-editor-diff", source: .board, title: "The Diff window's file head with Open in Zed", width: 1180, height: 540, window: true) {
            diffWindow(editor: Fixtures.editorZed)
        },
        GalleryScene(id: "22d-editor-diff-none", source: .board, title: "The Diff window's file head without an editor: the chip keeps the trailing edge", width: 1180, height: 540, window: true) {
            diffWindow(editor: Fixtures.editorNone)
        },
        GalleryScene(id: "22d-editor-settings-none", source: .board, title: "The Editor row when nothing opens", width: 940) {
            daemonTab(editor: Fixtures.editorNone)
        },
        GalleryScene(id: "22d-editor-settings-missing", source: .board, title: "The Editor row: Nova is set but not installed", width: 940) {
            daemonTab(editor: Fixtures.editorNovaMissing)
        },
    ]
}
