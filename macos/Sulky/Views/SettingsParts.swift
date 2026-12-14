import SulkyKit
import SwiftUI

// Pieces the settings tabs share: a field that writes when you leave it, a
// form row with its label on the right edge of a column, a status dot and
// the daemon's refusals under a form.

/// A text field that writes when you press ↩ or leave it, not on every key.
/// It shows what the daemon has after a write; a refused value stays in the
/// field until you change it.
struct CommitField: View {
    let label: LocalizedStringResource
    let value: String
    var mono = false
    var prompt: String? = nil
    let commit: (String) -> Void
    @State private var text: String
    @FocusState private var focused: Bool

    init(_ label: LocalizedStringResource, value: String, mono: Bool = false, prompt: String? = nil, commit: @escaping (String) -> Void) {
        self.label = label
        self.value = value
        self.mono = mono
        self.prompt = prompt
        self.commit = commit
        _text = State(initialValue: value)
    }

    var body: some View {
        TextField(text: $text, prompt: prompt.map { Text(verbatim: $0) }) { Text(label) }
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
            .font(mono ? .style(.code) : .style(.body))
            .focused($focused)
            .onSubmit(send)
            .onChange(of: focused) { if !focused { send() } }
            .onChange(of: value) { text = value }
    }

    private func send() {
        if text != value { commit(text) }
    }
}

/// A label in the form's left column, right-aligned like a macOS form. It
/// reports its width, so `SettingsForm` knows the column's.
struct FormLabel: View {
    let text: LocalizedStringResource
    init(_ text: LocalizedStringResource) { self.text = text }

    var body: some View {
        Text(text)
            .foregroundStyle(Palette.dim)
            .lineLimit(1)
            .gridColumnAlignment(.trailing)
            .background { GeometryReader { Color.clear.preference(key: FormLabelWidth.self, value: $0.size.width) } }
    }
}

/// The widest label of a form: its left column.
struct FormLabelWidth: PreferenceKey {
    static let defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) { value = max(value, nextValue()) }
}

extension EnvironmentValues {
    /// The width that is left for a form's value column (the form's width
    /// less its margins, the labels and the gap), nil outside a
    /// `SettingsForm` and until it is measured. A `Grid` sizes its columns
    /// to their cells' ideal widths: a `frame(maxWidth: .infinity)` does
    /// not stretch a column beside a text that wraps, so the fields that
    /// reach the trailing margin take this width.
    @Entry var formValueWidth: CGFloat?
}

/// What the daemon refused, in place: one red dot line per key, with the
/// daemon's words.
struct RefusalList: View {
    let refusals: [String: String]

    var body: some View {
        if !refusals.isEmpty {
            VStack(alignment: .leading, spacing: Space.s1) {
                ForEach(refusals.keys.sorted(), id: \.self) { key in
                    HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                        Dot(color: Palette.red).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 1 }
                        Text(verbatim: key.isEmpty ? refusals[key]! : "\(key): \(refusals[key]!)")
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text("Refused: \(refusals.keys.sorted().map { refusals[$0]! }.joined(separator: "; "))",
                                     comment: "Accessibility: the daemon's refusals under a settings form"))
        }
    }
}

/// A sheet that asks for a secret (an API key, a token) and never shows it
/// again: a SecureField, a note on where it goes, Cancel and Save.
struct SecretSheet: View {
    let title: String
    let message: String
    let note: String
    let saveTitle: LocalizedStringResource
    let save: (String) async -> String?
    @Environment(\.dismiss) private var dismiss
    @State private var secret = ""
    @State private var refusal: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(verbatim: title).font(.style(.title))
            Text(verbatim: message).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            SecureField(text: $secret) { Text(verbatim: title) }
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .font(.style(.code))
                .onSubmit { Task { await submit() } }
            Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            if let refusal { RefusalList(refusals: ["": refusal]) }
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { Task { await submit() } } label: { Text(saveTitle) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(secret.trimmingCharacters(in: .whitespaces).isEmpty || busy)
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 440)
    }

    private func submit() async {
        let s = secret.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty, !busy else { return }
        busy = true
        defer { busy = false }
        if let r = await save(s) {
            refusal = r
        } else {
            secret = ""
            dismiss()
        }
    }
}

/// A folder typed as a path: with an external daemon the repos live on
/// its host, where no open panel reaches. The daemon expands “~” and says
/// whether the path is a git repository.
struct TypedPathField: View {
    let add: (String) -> Void
    @State private var path = ""

    var body: some View {
        HStack(spacing: Space.s2) {
            TextField(text: $path, prompt: Text(verbatim: "~/code/shop-web")) {
                Text("Path on the daemon's host", comment: "A repo folder typed for an external daemon")
            }
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
            .font(.style(.code))
            .onSubmit(submit)
            Button(action: submit) { Text("Add", comment: "Add a typed repo path") }
                .disabled(path.trimmingCharacters(in: .whitespaces).isEmpty)
        }
        .help(Text("Path on the daemon's host", comment: "A repo folder typed for an external daemon"))
    }

    private func submit() {
        let p = path.trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty else { return }
        add(p)
        path = ""
    }
}

/// A change the daemon wants confirmed (−32010), shown as an alert.
struct PendingChange: Identifiable {
    let id = UUID()
    let title: String
    let message: String
    let button: String
    let resend: () -> Void
}

/// The rows of `system.check` as a table: a 7 pt dot for the
/// status (green ok, yellow warn, hollow info, red error), the name, the
/// detail in words, and the fix – a command in SF Mono with Copy, anything
/// else as a dim hint. No ✓ or ! glyphs: the dot carries the hue, the
/// words the meaning.
struct CheckList: View {
    let items: [CheckItem]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(items, id: \.id) { item in
                HStack(alignment: .center, spacing: 10) {
                    dot(item.status)
                    Text(verbatim: item.title).font(.style(.bodyMedium)).lineLimit(1).frame(width: 170, alignment: .leading)
                    Text(verbatim: item.detail).foregroundStyle(Palette.ink).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                    if let command = Self.command(item.fix) {
                        Text(verbatim: command).font(.style(.code)).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                        Button {
                            AppRuntime.pasteboard.clearContents()
                            AppRuntime.pasteboard.setString(command, forType: .string)
                        } label: { Text("Copy", comment: "Check list: copy the fix command") }
                            .controlSize(.small)
                            .accessibilityLabel(Text("Copy \(command)", comment: "Check list: VoiceOver"))
                    } else if !item.fix.isEmpty {
                        Text(verbatim: item.fix).font(.style(.body)).foregroundStyle(Palette.dim).lineLimit(2)
                            .multilineTextAlignment(.trailing).frame(maxWidth: 260, alignment: .trailing)
                    }
                }
                .padding(.vertical, 7)
                .overlay(alignment: .bottom) { Rectangle().fill(Palette.line).frame(height: 1) }
                .accessibilityElement(children: .combine)
                .accessibilityLabel(Text(verbatim: [item.title, Self.statusWord(item.status), item.detail, item.fix].filter { !$0.isEmpty }.joined(separator: ", ")))
            }
        }
    }

    /// A fix that is a command line to run, else nil: the whole fix when it
    /// starts with a known tool, or the part in backticks.
    static func command(_ fix: String) -> String? {
        if let open = fix.firstIndex(of: "`"), let close = fix[fix.index(after: open)...].firstIndex(of: "`") {
            return String(fix[fix.index(after: open)..<close])
        }
        let tools = ["sulky ", "brew ", "ln ", "opencode ", "claude ", "agy ", "curl ", "xcode-select ", "npm ", "npx "]
        guard tools.contains(where: fix.hasPrefix), !fix.contains(","), !fix.contains("("), !fix.contains("›"), !fix.contains("…") else { return nil }
        return fix
    }

    static func statusWord(_ s: String) -> String {
        switch s {
        case CheckStatus.ok: String(localized: "ok", comment: "Check list: VoiceOver status")
        case CheckStatus.warn: String(localized: "needs a look", comment: "Check list: VoiceOver status")
        case CheckStatus.error: String(localized: "error", comment: "Check list: VoiceOver status")
        default: String(localized: "info", comment: "Check list: VoiceOver status")
        }
    }

    @ViewBuilder private func dot(_ s: String) -> some View {
        switch s {
        case CheckStatus.ok: Dot(color: Palette.ok, size: 7)
        case CheckStatus.warn: Dot(color: Palette.yellow, size: 7)
        case CheckStatus.error: Dot(color: Palette.red, size: 7)
        default: Dot(color: Palette.gray, size: 7, hollow: true)
        }
    }
}

extension Binding {
    /// Runs `after` once the new value is set.
    func onSet(_ after: @escaping () -> Void) -> Binding {
        Binding(get: { wrappedValue }, set: { wrappedValue = $0; after() })
    }
}

/// A cell as wide as the form's value column (`formValueWidth`); a no-op
/// outside a form or while it is not measured. Read in a child view: the
/// form sets the value for its content, not for the view that builds it.
private struct FormValueWidth: ViewModifier {
    @Environment(\.formValueWidth) private var width
    let on: Bool
    let alignment: Alignment

    func body(content: Content) -> some View {
        content.frame(width: on ? width : nil, alignment: alignment)
    }
}

extension View {
    func formValueWidth(_ on: Bool = true, alignment: Alignment = .center) -> some View {
        modifier(FormValueWidth(on: on, alignment: alignment))
    }
}
