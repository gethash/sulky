import SulkyKit
import SwiftUI

/// What a new session starts with: harness, model, a stop of the ring or a
/// raw mode, and effort. An empty value leaves the choice to the project
/// (harness, stop) or the agent.
struct StartChoice: Equatable {
    var harness = ""
    var model = ""
    var mode = ""
    var effort = ""
    /// A stop of the ring; the daemon then ignores `mode`.
    var stop = ""

    /// The project's keys.
    init(_ c: ProjectConfig) {
        harness = c.harness
        model = c.model
        mode = c.mode
        effort = c.effort
        stop = c.defaultStop
    }

    init(harness: String = "", model: String = "", mode: String = "", effort: String = "", stop: String = "") {
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.stop = stop
    }

    func params(workspace: String, prompt: String = "", attachments: [Attachment] = []) -> SessionStartParams {
        SessionStartParams(workspace: workspace, harness: harness, model: model, mode: mode, effort: effort, stop: stop, prompt: prompt, attachments: attachments)
    }

    /// “Claude Code · Opus 5.5 · Ask”: what is set, by name; the stop in
    /// place of the raw mode.
    func summary(options: SessionOptions?) -> String {
        var parts = [harnessName(harness)]
        if !model.isEmpty { parts.append(StartPickers.label(options, OptionKind.model, model)) }
        if !stop.isEmpty {
            parts.append(StopRing.word(stop))
        } else if !mode.isEmpty {
            parts.append(StartPickers.label(options, OptionKind.mode, mode))
        }
        if !effort.isEmpty {
            parts.append(String(localized: "effort \(StartPickers.label(options, OptionKind.effort, effort))", comment: "Start pickers: an effort level, e.g. “effort high”"))
        }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// Harness, model, stop and effort as small pop-up buttons (Composer
/// README › Start a session). Values come from what the harness
/// offers (`harness.list`: what its newest session was offered, in any
/// project); before its first session only the current value and the
/// agent's default are offered. The mode pop-up offers the ring's stops
/// first and the harness's modes under “More from …”; in a
/// project that asks, Edits, Auto and modes that never ask cannot be
/// chosen.
struct StartPickers: View {
    @Binding var choice: StartChoice
    let harnesses: [HarnessInfo]
    let options: SessionOptions?
    var guarded = false
    var controlSize: ControlSize = .small
    /// Two rows (agent and model, then mode and effort) for a sheet whose
    /// column is too narrow for four pop-ups side by side.
    var twoRows = false
    /// Which pickers show: the composer's status line puts mode, model and
    /// effort where the running session shows them – the mode as the mode
    /// button it becomes – and the harness apart.
    var parts: Parts = .all
    /// Quiet menus (no bezel, no indicator), as the status line's model
    /// and effort are while the session runs.
    var quiet = false

    enum Parts { case all, options, harness }

    var body: some View {
        Group {
            switch parts {
            case .options:
                HStack(spacing: Space.s2) { stopButton; modelMenu; effortMenu }
            case .harness:
                harnessMenu
            case .all:
                allPickers
            }
        }
        .controlSize(controlSize)
    }

    @ViewBuilder private var allPickers: some View {
        Group {
            if twoRows {
                VStack(alignment: .leading, spacing: Space.s2) {
                    HStack(spacing: Space.s2) { harnessMenu; modelMenu }
                    HStack(spacing: Space.s2) { stopMenu; effortMenu }
                }
            } else {
                HStack(spacing: Space.s2) { harnessMenu; modelMenu; stopMenu; effortMenu }
            }
        }
    }

    private var harnessMenu: some View {
        popUp(harnessName(choice.harness), LocalizedStringResource("Harness", comment: "Start pickers"), id: "start.harness") {
            ForEach(harnessNames, id: \.self) { h in
                item(Text(verbatim: harnessName(h)), on: h == choice.harness) {
                    // Models and modes differ per harness: the agent's defaults.
                    choice = StartChoice(harness: h)
                }
            }
        }
    }

    private var modelMenu: some View {
        popUp(choice.model.isEmpty ? String(localized: "default model", comment: "Start pickers: the agent's own model")
                                   : Self.label(options, OptionKind.model, choice.model),
              LocalizedStringResource("Model", comment: "Start pickers"), id: "start.model") {
            item(Text("default model", comment: "Start pickers: the agent's own model"), on: choice.model.isEmpty) { choice.model = "" }
            ForEach(values(OptionKind.model, choice.model), id: \.value) { v in
                item(Text(verbatim: Self.name(v)), on: v.value == choice.model) { choice.model = v.value }
            }
        }
    }

    private var effortMenu: some View {
        // Quiet, beside the model, the level alone – as the running
        // composer shows it.
        popUp(choice.effort.isEmpty ? String(localized: "default effort", comment: "Start pickers: the agent's own effort")
                                    : quiet ? Self.label(options, OptionKind.effort, choice.effort)
                                    : String(localized: "effort \(Self.label(options, OptionKind.effort, choice.effort))", comment: "Start pickers: an effort level, e.g. “effort high”"),
              LocalizedStringResource("Effort", comment: "Start pickers"), id: "start.effort") {
            item(Text("default effort", comment: "Start pickers: the agent's own effort"), on: choice.effort.isEmpty) { choice.effort = "" }
            ForEach(values(OptionKind.effort, choice.effort), id: \.value) { v in
                item(Text(verbatim: Self.name(v)), on: v.value == choice.effort) { choice.effort = v.value }
            }
        }
    }

    private var stopTitle: String {
        !choice.stop.isEmpty ? StopRing.word(choice.stop)
            : !choice.mode.isEmpty ? Self.label(options, OptionKind.mode, choice.mode)
            : String(localized: "default mode", comment: "Start pickers: the agent's own mode")
    }

    private var stopMenu: some View {
        popUp(stopTitle, LocalizedStringResource("Mode", comment: "Start pickers"), id: "start.mode") { stopItems }
    }

    /// The composer's start mode (Composer README › Before the agent
    /// starts, board 403): the mode button the stop becomes once the agent
    /// runs – its face, its ink step and “⇧⇥” beside it – with this menu.
    /// ⇧⇥ turns it through `AppModel.cycleStartStop`.
    private var stopButton: some View {
        let word = stopTitle
        return HStack(spacing: 6) {
            ZStack {
                // Every stop's word, unseen: they hold the button's width,
                // as the running one does.
                ForEach(StopRing.order, id: \.self) { id in
                    StopButton.label(StopRing.word(id), glyph: id).hidden()
                }
                StopButton.label(word, glyph: choice.stop).accessibilityHidden(true)
            }
            .font(.style(.meta).weight(.medium))
            .padding(.horizontal, 12)
            .frame(height: 22)
            .overlay {
                Menu { stopItems } label: { StopButton.label(word, glyph: choice.stop).hidden() }
                    .menuStyle(.button)
                    .buttonStyle(.borderless)
                    .menuIndicator(.hidden)
                    .font(.style(.meta).weight(.medium))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .help(String(localized: "Mode: \(word) (⇧⇥ next)", comment: "Mode button tooltip"))
                    .accessibilityLabel(Text(verbatim: "\(String(localized: "Mode", comment: "Start pickers")), \(word)"))
                    .accessibilityIdentifier("start.mode")
            }
            .contentShape(StopInkStyle.shape)
            .modifier(StopInkStyle(stop: choice.stop))
            Text(verbatim: AppCommand.command(.nextStop).shortcut?.display ?? "⇧⇥")
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .accessibilityHidden(true)
        }
    }

    /// The ring's stops, then the harness's modes. Choosing one clears the
    /// other: the daemon takes a stop over a mode.
    @ViewBuilder private var stopItems: some View {
        let modes = values(OptionKind.mode, choice.mode)
        item(Text("default mode", comment: "Start pickers: the agent's own mode"), on: choice.mode.isEmpty && choice.stop.isEmpty) {
            choice.mode = ""
            choice.stop = ""
        }
        Section(String(localized: "Ring · ⇧⇥", comment: "Mode menu head")) {
            ForEach(StopRing.order, id: \.self) { id in
                if guarded, ProjectEditor.asksLess(id) {
                    item(Text("\(StopRing.word(id)) – asks first", comment: "Settings › Projects: a stop a project that asks does not start in"), on: false) {}
                        .disabled(true)
                } else {
                    item(Text(verbatim: StopRing.word(id)), on: choice.stop == id) {
                        choice.stop = id
                        choice.mode = ""
                    }
                }
            }
        }
        if !modes.isEmpty {
            Section(String(localized: "More from \(harnessName(choice.harness))", comment: "Mode menu: the harness's other modes")) {
                ForEach(modes, id: \.value) { v in
                    if neverAsks(v) {
                        item(Text("\(Self.name(v)) – never asks", comment: "Start pickers: a mode a project that asks does not start with"), on: false) {}
                            .disabled(true)
                    } else {
                        item(Text(verbatim: Self.name(v)), on: choice.stop.isEmpty && v.value == choice.mode) {
                            choice.mode = v.value
                            choice.stop = ""
                        }
                    }
                }
            }
        }
    }

    private var harnessNames: [String] {
        var names = harnesses.map(\.name)
        if !choice.harness.isEmpty, !names.contains(choice.harness) { names.insert(choice.harness, at: 0) }
        return names
    }

    private func values(_ kind: String, _ current: String) -> [OptionValue] {
        var vs = options?.options.first { $0.kind == kind }?.values ?? []
        if !current.isEmpty, !vs.contains(where: { $0.value == current }) { vs.insert(OptionValue(value: current), at: 0) }
        return vs
    }

    /// Only options with ask marks (`guarded`) say which modes ask.
    private func neverAsks(_ v: OptionValue) -> Bool {
        ProjectEditor.neverAsks(v, guarded: guarded, options: options)
    }

    @ViewBuilder private func popUp<Items: View>(_ title: String, _ what: LocalizedStringResource, id: String, @ViewBuilder _ items: () -> Items) -> some View {
        let label = Text(verbatim: "\(String(localized: what)), \(title)")
        if quiet {
            Menu { items() } label: { Text(verbatim: title) }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .accessibilityLabel(label)
                .accessibilityIdentifier(id)
        } else {
            Menu { items() } label: { Text(verbatim: title) }
                .menuStyle(.button)
                .fixedSize()
                .accessibilityLabel(label)
                .accessibilityIdentifier(id)
        }
    }

    private func item(_ text: Text, on: Bool, _ choose: @escaping () -> Void) -> some View {
        Toggle(isOn: Binding(get: { on }, set: { _ in if !on { choose() } })) { text }
    }

    static func name(_ v: OptionValue) -> String { v.name.isEmpty ? v.value : v.name }

    static func label(_ options: SessionOptions?, _ kind: String, _ value: String) -> String {
        options?.options.first { $0.kind == kind }?.values.first { $0.value == value }.map(name) ?? value
    }
}

/// The auth of the chosen harness before the session exists: “subscription”
/// in `dim`, or “API key $ · billed per token” in `money`.
struct StartAuth: View {
    let harness: HarnessInfo?

    var body: some View {
        if let h = harness {
            if h.auth == "api_key" {
                Text("API key $ · billed per token", comment: "Start pickers: the harness bills a key").foregroundStyle(Palette.money)
            } else if !h.auth.isEmpty {
                Text(verbatim: h.auth == "subscription" ? String(localized: "subscription", comment: "Start pickers: the harness's auth") : h.auth)
                    .foregroundStyle(Palette.dim)
            }
        }
    }

    /// “OpenCode bills this workspace to the key in your keychain
    /// (ANTHROPIC_API_KEY).” – for an API-key harness only.
    static func billing(_ h: HarnessInfo?) -> String? {
        guard let h, h.auth == "api_key" else { return nil }
        let name = harnessName(h.name)
        guard h.keyStored else {
            return String(localized: "\(name) bills this workspace per token; no key is stored – Settings › Harnesses.", comment: "Start pickers: an API-key harness without a key")
        }
        return h.keyEnv.isEmpty
            ? String(localized: "\(name) bills this workspace to the key in your keychain.", comment: "Start pickers: where the money goes")
            : String(localized: "\(name) bills this workspace to the key in your keychain (\(h.keyEnv)).", comment: "Start pickers: where the money goes; the key's variable")
    }
}
