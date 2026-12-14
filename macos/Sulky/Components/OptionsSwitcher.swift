import SulkyKit
import SwiftUI

/// Model, mode and effort as menus inside Session Info, filled from what
/// the agent offers; values as the agent names them. A mode that never asks
/// carries “approvals off” in words. The menus show what the daemon says
/// after a change, never what was sent.
struct OptionsSwitcher: View {
    let session: Session
    let options: SessionOptions?
    var configure: (String, String) -> Void = { _, _ in }
    /// ⇧⌘M: the first menu takes the keyboard.
    var focusFirst = false
    @FocusState private var focused: String?

    var body: some View {
        let offered = session.isActive && session.state != SessionState.external ? (options?.options ?? []) : []
        let first = offered.first.map { $0.kind }
        return Group {
            row(OptionKind.model, LocalizedStringResource("Model", comment: "Session info"), session.modelLabel, offered)
            row(OptionKind.mode, LocalizedStringResource("Mode", comment: "Session info"), session.mode, offered)
            row(OptionKind.effort, LocalizedStringResource("Effort", comment: "Session info"), session.effort, offered)
            ForEach(offered.filter { ![OptionKind.model, OptionKind.mode, OptionKind.effort].contains($0.kind) }, id: \.id) { o in
                KeyValue(key: LocalizedStringResource(stringLiteral: o.name)) { menu(o, change: "option:" + o.id) }
            }
            if session.state == SessionState.external {
                Text("handed off – reclaim to change model or mode", comment: "Session info").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        .onAppear { if focusFirst { focused = first } }
    }

    @ViewBuilder private func row(_ kind: String, _ key: LocalizedStringResource, _ current: String, _ offered: [SessionOption]) -> some View {
        if let o = offered.first(where: { $0.kind == kind }) {
            KeyValue(key: key) { menu(o) }
        } else if !current.isEmpty {
            KeyValue(key: key) { Text(verbatim: current) }
        }
    }

    /// The pop-up's width: Model, Mode and Effort line up on both edges, on
    /// the same trailing edge as the text values above and below.
    static let width: CGFloat = 160

    /// A pop-up button of one width that names only the value (not “Auto –
    /// approvals off”, that wording stays in the menu's rows and the
    /// header's sub-line). Modes come in two groups, those that ask and
    /// those that do not, each named so.
    private func menu(_ o: SessionOption, change: String? = nil) -> some View {
        let asking = o.values.filter { o.kind != OptionKind.mode || $0.asks }
        let silent = o.kind == OptionKind.mode ? o.values.filter { !$0.asks } : []
        let shown = name(o.values.first { $0.value == o.current }) ?? o.current
        return Menu {
            Picker(selection: Binding(get: { o.current }, set: { configure(change ?? o.kind, $0) })) {
                ForEach(asking, id: \.value) { v in label(v, o).tag(v.value) }
                if !silent.isEmpty {
                    Divider()
                    ForEach(silent, id: \.value) { v in label(v, o).tag(v.value) }
                }
            } label: { EmptyView() }
                .pickerStyle(.inline)
                .labelsHidden()
        } label: {
            // A longer value truncates in the middle; the open menu shows it whole.
            Text(verbatim: shown).lineLimit(1).truncationMode(.middle)
        }
        .menuStyle(.button)
        .buttonSizing(.flexible)
        .controlSize(.small)
        .frame(width: Self.width)
        .help(Text(verbatim: AppCommand.command(.changeOptions).tooltip))
        .accessibilityLabel(Text(verbatim: o.name))
        .accessibilityValue(Text(verbatim: shown))
        .focused($focused, equals: o.kind)
    }

    private func label(_ v: OptionValue, _ o: SessionOption) -> Text {
        // Only modes say whether they ask.
        guard o.kind == OptionKind.mode else { return Text(verbatim: name(v) ?? v.value) }
        return v.asks ? Text("\(name(v) ?? v.value) – asks", comment: "A mode that asks, in the mode menu")
            : Text("\(name(v) ?? v.value) – approvals off", comment: "A mode that never asks, in the mode menu")
    }

    private func name(_ v: OptionValue?) -> String? {
        guard let v else { return nil }
        return v.name.isEmpty ? v.value : v.name
    }
}
