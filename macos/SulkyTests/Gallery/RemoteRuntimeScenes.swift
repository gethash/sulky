import SulkyKit
import SwiftUI
@testable import Sulky

/// Ports, editors and Hand Off with a daemon on another machine (board
/// 523): the dev server's chip and popover through a forward, the question
/// for a port outside the block, the editor on devbox in Settings and in
/// the repo head, and the Hand Off card with the command to run there.
extension Fixtures {
    private static func remoteInfo(_ id: String, _ name: String, remote: Bool) -> EditorInfo { EditorInfo(id: id, name: name, remote: remote) }

    /// What the daemon knows of editors: the VS Code family and Zed have a
    /// remote form, the others have none.
    static let remoteKnown = [
        remoteInfo("vscode", "VS Code", remote: true), remoteInfo("grokbuild", "Grok Build", remote: true),
        remoteInfo("windsurf", "Windsurf", remote: true), remoteInfo("zed", "Zed", remote: true),
        remoteInfo("goland", "GoLand", remote: false), remoteInfo("vscodium", "VSCodium", remote: false),
        remoteInfo("sublime", "Sublime Text", remote: false), remoteInfo("textmate", "TextMate", remote: false),
        remoteInfo("xcode", "Xcode", remote: false),
    ]

    private static func resolved(_ id: String, _ name: String) -> RemoteEditorCommand.Outcome {
        .resolved(.init(id: id, editor: name, argv: ["code", "--remote", "ssh-remote+devbox", "/"]))
    }

    /// The bundled sulky's answers on a Mac with VS Code and Zed.
    static let remoteProbes: [String: RemoteEditorCommand.Outcome] = [
        "auto": resolved("vscode", "VS Code"), "vscode": resolved("vscode", "VS Code"),
        "zed": resolved("zed", "Zed"),
        "grokbuild": .unavailable("Grok Build is not installed on this machine"),
        "windsurf": .unavailable("Windsurf is not installed on this machine"),
    ]

    /// The board with checkout-v2's dev server running `npm run dev` and a
    /// pull request on its repo.
    static let remoteStatus: StatusResult = {
        var status = Fixtures.status
        if let i = status.rows.firstIndex(where: { $0.ref == "shop/checkout-v2" }) {
            status.rows[i].workspace.repos[0].prNumber = 57
            if let t = status.rows[i].terminals.firstIndex(where: { $0.name == "run" }) { status.rows[i].terminals[t].command = ["npm", "run", "dev"] }
        }
        return status
    }()

    static let remoteRepoDiff = [
        RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true)], ahead: 3, behindOrigin: 0),
        RepoDiff(repo: "api", path: "/w/api"),
    ]
}

extension Scenes {
    /// The app connected over ssh to devbox with the editors of this Mac
    /// asked and checkout-v2's dev server forwarded (or not).
    @MainActor static func remoteRuntimeModel(status: StatusResult = Fixtures.remoteStatus, selected: String? = nil, entries: [Entry] = [], diff: [RepoDiff] = [],
                                              forwarded: Bool = true, remote: String = "",
                                              probes: [String: RemoteEditorCommand.Outcome] = Fixtures.remoteProbes) -> AppModel {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.os, devbox.owner, devbox.home) = ("devbox", "linux", "install", "/home/berk")
        let config = EditorConfig(name: "auto", remote: remote, known: Fixtures.remoteKnown)
        let m = AppModel.staged(status: status, inbox: [], selected: selected, entries: entries, diff: diff, editor: config, system: devbox)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        m.remoteEditorProbes = probes
        m.remotePorts.blockSize = 10
        let block = forwarded ? Dictionary(uniqueKeysWithValues: (0..<10).map { (10040 + $0, 52011 + $0) }) : [:]
        m.remotePorts.stage(forwards: block)
        return m
    }

    /// The Dev server popover of checkout-v2, its dev server running.
    @MainActor static func devServerPopover(_ m: AppModel) -> AnyView {
        AnyView(popover { RunPopover(row: m.row(for: "shop/checkout-v2")!).environment(m) })
    }

    /// checkout-v2's Changes lens with the repo head on devbox.
    @MainActor static func remoteRepoHead() -> AnyView {
        let app = remoteRuntimeModel(selected: "shop/checkout-v2", diff: Fixtures.remoteRepoDiff)
        app.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .changed, preview: nil)
        return AnyView(ChangesLens(row: app.row(for: "shop/checkout-v2")!).environment(app)
            .frame(width: 300, height: 460, alignment: .top).background(Palette.sidebar))
    }

    /// The pop-up's items as it lists them open: Automatic, what opens,
    /// what does not and why, Off.
    private struct EditorMenuPreview: View {
        let choices: RemoteEditorChoices
        let host: String

        var body: some View {
            VStack(alignment: .leading, spacing: 0) {
                row(choices.automatic.map { "Automatic (\($0.editor))" } ?? "Automatic", checked: choices.selection == "auto")
                section("Opens files on \(host)")
                ForEach(choices.opens, id: \.id) { row($0.name, checked: choices.selection == $0.id) }
                section("Not for another machine")
                ForEach(choices.unavailable, id: \.id) { row($0.name, reason: $0.reason, dim: true) }
                ForEach(choices.noForm, id: \.id) { row($0.name, reason: "can't open files on another machine", dim: true) }
                Rectangle().fill(Palette.line).frame(height: 1).padding(.vertical, 4)
                row("Off", checked: choices.selection == "off")
            }
            .font(.style(.body))
            .padding(6)
            .frame(width: 340)
        }

        private func section(_ title: String) -> some View {
            Text(verbatim: title).font(.style(.meta)).foregroundStyle(Palette.dim).padding(.horizontal, 22).padding(.vertical, 4)
        }

        private func row(_ name: String, reason: String? = nil, checked: Bool = false, dim: Bool = false) -> some View {
            HStack(spacing: 6) {
                Text(verbatim: checked ? "✓" : "").frame(width: 12)
                Text(verbatim: name)
                Spacer(minLength: 8)
                if let reason { Text(verbatim: reason).font(.style(.meta)) }
            }
            .foregroundStyle(dim ? Palette.dim : Palette.ink)
            .padding(.horizontal, 4).padding(.vertical, 3)
        }
    }

    static let remoteRuntimeScenes: [GalleryScene] = [
        GalleryScene(id: "523-remote-runtime", source: .board, title: "Ports and editors on another machine: the chip, Open in Browser, the question, the repo head", width: 1240) {
            let m = remoteRuntimeModel(selected: "shop/checkout-v2")
            let ask = RemotePorts.Ask(port: 5173, local: 52014, host: "devbox", block: 10040...10049)
            return AnyView(VStack(alignment: .leading, spacing: 24) {
                HStack(alignment: .top, spacing: 32) {
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("The dev server's chip: its tooltip says where the port goes on this Mac")
                        wideChips
                        Text(verbatim: PortForwards.arrow(port: 10040, local: 52011))
                            .font(.style(.meta)).foregroundStyle(Palette.ink)
                            .padding(.horizontal, 8).padding(.vertical, 3)
                            .background(Palette.raised, in: RoundedRectangle(cornerRadius: 6))
                            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Palette.line, lineWidth: 0.5))
                            .padding(.leading, 250)
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("Open in Browser goes through a forward")
                        devServerPopover(m)
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("A link to another localhost port asks once")
                        popover { ForwardPortSheet(ask: ask) { _ in } }
                    }
                }
                HStack(alignment: .top, spacing: 32) {
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("Before the first use")
                        devServerPopover(remoteRuntimeModel(selected: "shop/checkout-v2", forwarded: false))
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("The repo head: Open in VS Code on devbox")
                        remoteRepoHead()
                    }
                }
            }.padding(16))
        },
        GalleryScene(id: "523-remote-editor", source: .board, title: "Settings › Daemon: the editor on devbox, and its pop-up open", width: 960) {
            let m = remoteRuntimeModel()
            let choices = RemoteEditorChoices(m.editorConfig!, probes: m.remoteEditorProbes, host: "devbox")
            let nothing = remoteRuntimeModel(probes: ["auto": .unavailable("no editor here can open files on another machine: install VS Code, Grok Build, Windsurf or Zed")])
            let off = remoteRuntimeModel(remote: "off")
            return AnyView(VStack(alignment: .leading, spacing: 16) {
                DaemonSettings(staged: Fixtures.doctor, path: ConfigPathResult(configured: Fixtures.shellPath, effective: Fixtures.shellPath))
                    .environment(m)
                    .frame(height: 380)
                HStack(alignment: .top, spacing: 24) {
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("The pop-up open")
                        popover { EditorMenuPreview(choices: choices, host: "devbox") }
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("Nothing here opens files on devbox")
                        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4) { RemoteEditorRow().environment(nothing) }
                        Caption("Off")
                        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4) { RemoteEditorRow().environment(off) }
                    }
                }
            }.padding(16))
        },
        GalleryScene(id: "523-remote-handoff", source: .board, title: "Hand Off: the command to run on devbox", width: 1328, height: 740, window: true) {
            mainWindow(remoteRuntimeModel(selected: "infra/dns-cleanup", entries: Array(Fixtures.transcript.prefix(3))))
        },
    ]
}
