import SulkyKit
import SwiftUI

/// Uninstall sulky…: sulky stops its daemon and removes what it
/// put outside the app; stopping sessions and deleting ~/.sulky are
/// opt-in. Then you drag sulky.app to the Trash.
struct UninstallSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var unregister = true
    @State private var unlink = true
    @State private var stopSessions = false
    @State private var deleteHome = false
    @State private var working = false
    @State private var done = false

    var body: some View {
        let running = (model.status?.rows ?? []).filter { $0.session?.isActive == true }
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(done ? LocalizedStringResource("sulky is uninstalled", comment: "Uninstall")
                      : LocalizedStringResource("Uninstall sulky?", comment: "Uninstall")).font(.style(.title))
            if done {
                Text("Drag sulky.app to the Trash. Worktrees and branches stay in your repos.", comment: "Uninstall")
                    .foregroundStyle(Palette.dim)
            } else {
                Text("sulky stops its daemon and removes what it put outside the app. Then drag sulky.app to the Trash.", comment: "Uninstall")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                option($unregister, LocalizedStringResource("Unregister the daemon", comment: "Uninstall"),
                       detail: String(localized: "\(DaemonService.label), the Login Items entry", comment: "Uninstall"))
                    .disabled(deleteHome)
                option($unlink, LocalizedStringResource("Remove the command-line link", comment: "Uninstall"), detail: "/usr/local/bin/sulky")
                option($stopSessions, running.isEmpty ? LocalizedStringResource("Stop running agents", comment: "Uninstall")
                                                      : LocalizedStringResource("Stop \(running.count) running agents", comment: "Uninstall"),
                       detail: String(localized: "otherwise they run on until they end", comment: "Uninstall"))
                    .disabled(deleteHome)
                // Only a home on this Mac: over ssh the daemon's ~/.sulky is
                // on its own machine, and the forward's folder is /tmp.
                if deletableHome != nil {
                    option($deleteHome.onSet { if deleteHome { unregister = true; stopSessions = true } },
                           label: TextRuns().adding(String(localized: "Delete ", comment: "Uninstall: before the path ~/.sulky"), Palette.ink)
                               .adding("~/.sulky", Palette.ink, font: .style(.code)).text,
                           detail: String(localized: "config.toml, transcripts, logs – cannot be undone", comment: "Uninstall"))
                }
                Text("Worktrees and branches stay in your repos. Installed with Homebrew: brew uninstall --cask sulky-app (add --zap to delete ~/.sulky).", comment: "Uninstall")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                Spacer()
                if done {
                    Button { NSApp.terminate(nil) } label: { Text("Quit sulky", comment: "Uninstall") }.buttonStyle(.borderedProminent)
                } else {
                    // A confirmation that can lose data: Cancel is the default (↩),
                    // Uninstall is marked destructive, not prominent.
                    Button(role: .cancel) { dismiss() } label: { Text("Cancel", comment: "Uninstall") }
                        .keyboardShortcut(.defaultAction)
                    Button(role: .destructive) { Task { await uninstall(running) } } label: { Text("Uninstall", comment: "Uninstall") }
                        .disabled(working || !(unregister || unlink || stopSessions || deleteHome))
                }
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 460)
    }

    private func option(_ on: Binding<Bool>, _ title: LocalizedStringResource, detail: String) -> some View {
        option(on, label: Text(title), detail: detail)
    }

    private func option(_ on: Binding<Bool>, label: Text, detail: String) -> some View {
        Toggle(isOn: on) {
            HStack(spacing: 6) {
                label
                Text(verbatim: detail).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        .toggleStyle(.checkbox)
    }

    /// The home Delete ~/.sulky removes: the daemon's on this Mac, never a
    /// folder `SulkyHome.deletable` refuses; nil hides the option.
    private var deletableHome: String? {
        guard let home = model.settings.sulkyHome, SulkyHome.deletable(home, userHome: NSHomeDirectory()) else { return nil }
        return home
    }

    private func uninstall(_ running: [BoardRow]) async {
        working = true
        defer { working = false }
        if stopSessions {
            for row in running { if let id = row.session?.id { _ = await model.perform(SulkyMethods.sessionStop, Target(session: id)) } }
        }
        do {
            if unregister { try await DaemonService.unregister() }
            if unlink { try await DaemonService.unlinkCLI() }
            if deleteHome, let home = deletableHome {
                // Only once the daemon is gone: its socket disappears when it
                // exits (sessions were stopped above).
                model.disconnect()
                let socket = model.settings.socketPath
                for _ in 0..<50 where FileManager.default.fileExists(atPath: socket) {
                    try? await Task.sleep(for: .milliseconds(200))
                }
                guard !FileManager.default.fileExists(atPath: socket) else {
                    throw DictationError(String(localized: "The daemon still runs – ~/.sulky was kept.", comment: "Uninstall"))
                }
                try FileManager.default.removeItem(atPath: home)
            }
            model.settings.firstRunDone = false
            done = true
        } catch {
            model.show(ok: false, error.localizedDescription)
        }
    }
}
