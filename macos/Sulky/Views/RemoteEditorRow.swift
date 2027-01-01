import SulkyKit
import SwiftUI

/// Settings › Daemon with a daemon on another machine: “Editor on devbox”
/// (board 523). The editor that opens its files runs on this Mac and goes
/// over ssh, so the pop-up lists what works here (the VS Code family, Zed:
/// `EditorInfo.remote`, asked of the bundled sulky), what does not and why,
/// and Off. It writes `[editor] remote`.
struct RemoteEditorRow: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        let host = model.portsHost
        GridRow {
            FormLabel(LocalizedStringResource("Editor on \(host)", comment: "Settings › Daemon: the editor that opens the files of a daemon on another machine"))
            if model.editorSSHHost == nil {
                Text("needs the app's own ssh connection – Open in Editor is off for a socket you forward yourself", comment: "Settings › Daemon: the remote Editor row without an ssh host")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .accessibilityIdentifier("daemon.remoteEditor.note")
            } else if let c = model.editorConfig {
                picker(RemoteEditorChoices(c, probes: model.remoteEditorProbes, host: model.editorSSHHost ?? host), host: host)
            } else {
                Text(verbatim: "–").foregroundStyle(Palette.dim)
            }
        }
        .task(id: model.editorConfig?.known.map(\.id)) { await model.probeRemoteEditors() }
    }

    private func picker(_ choices: RemoteEditorChoices, host: String) -> some View {
        HStack(spacing: Space.s2) {
            Picker(selection: Binding(get: { choices.selection }, set: { id in Task { await model.setRemoteEditor(id) } })) {
                if let a = choices.automatic {
                    Text("Automatic (\(a.editor))", comment: "Settings › Daemon: the remote Editor pop-up's first item, the editor Automatic picks").tag("auto")
                } else {
                    Text("Automatic", comment: "Settings › Daemon: the remote Editor pop-up's first item, none can open files on another machine").tag("auto")
                }
                if !choices.opens.isEmpty {
                    Section {
                        ForEach(choices.opens, id: \.id) { Text(verbatim: $0.name).tag($0.id) }
                    } header: {
                        Text("Opens files on \(host)", comment: "Settings › Daemon: the remote Editor pop-up, editors that open files over ssh")
                    }
                }
                if !choices.unavailable.isEmpty || !choices.noForm.isEmpty {
                    Section {
                        ForEach(choices.unavailable, id: \.id) { item in
                            // A set editor that stopped working stays, checked.
                            Text(verbatim: "\(item.name) – \(item.reason ?? "")").tag(item.id).disabled(item.id != choices.selection)
                        }
                        ForEach(choices.noForm, id: \.id) { item in
                            Text("\(item.name) – can't open files on another machine", comment: "Settings › Daemon: the remote Editor pop-up, an editor without a remote form")
                                .tag(item.id).disabled(true)
                        }
                    } header: {
                        Text("Not for another machine", comment: "Settings › Daemon: the remote Editor pop-up, editors that cannot open files over ssh")
                    }
                }
                Divider()
                Text("Off", comment: "Settings › Daemon: the remote Editor pop-up, never open files on another machine").tag("off")
            } label: { EmptyView() }
                .labelsHidden()
                .pickerStyle(.menu)
                .fixedSize()
                .frame(minWidth: 170, alignment: .leading)
                .accessibilityLabel(Text("Editor on \(host)", comment: "Settings › Daemon: the editor that opens the files of a daemon on another machine"))
                .accessibilityIdentifier("daemon.remoteEditor")
            note(choices.note, host: host)
        }
    }

    @ViewBuilder private func note(_ note: RemoteEditorChoices.Note, host: String) -> some View {
        Group {
            switch note {
            case .via(let form): Text(verbatim: form).font(.style(.code))
            case .opens, .unknown: EmptyView()
            case .none(let reason): Text(verbatim: reason)
            case .off: Text("Open in Editor is off for \(host)'s files", comment: "Settings › Daemon: the remote Editor is Off")
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .lineLimit(1).truncationMode(.middle)
        .accessibilityIdentifier("daemon.remoteEditor.note")
    }
}
