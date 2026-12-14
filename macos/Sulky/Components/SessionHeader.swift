import SulkyKit
import SwiftUI

/// The top of the workspace (SessionHeader, HeaderChips): line 1 the title
/// and “· project”, the context gauge and icon buttons; line 2 the state as
/// a dot and word with its age, then one row of chips – Agent · Branch · PR
/// · Run · Subagents – each with a popover. The Agent chip is the old facts
/// pill (⌘I); the chips after it come from `chips`.
struct SessionHeader: View {
    /// The workspace's title (its short name while it has none).
    let workspace: String
    let project: String
    let session: Session?
    var options: SessionOptions? = nil
    /// The short name and folder, as the title's tooltip.
    var tooltip = ""
    /// The daemon's version, to tell a session on an old shim.
    var daemonVersion = ""
    var buttons: [HeaderButton] = [.diff, .handOff]
    var perform: (HeaderButton) -> Void = { _ in }
    var configure: (String, String) -> Void = { _, _ in }
    /// The Agent chip's popover (⌘I) and the context popover (⌃⌘K), owned
    /// by the window so the menu commands open them too.
    var showInfo: Binding<Bool> = .constant(false)
    var showContext: Binding<Bool> = .constant(false)
    var contextPopover: () -> AnyView = { AnyView(EmptyView()) }
    /// The mode button (`StopButton`) until the composer's
    /// status line takes it.
    var modeButton: () -> AnyView = { AnyView(EmptyView()) }
    /// The Agent popover opens with its first menu focused.
    var focusMenu = false
    /// When the context last dropped by half or more between two turns: a
    /// compaction (ContextGauge README), shown once until the next report.
    var compactedAt: Date? = nil
    /// What API keys cost the project this week, loaded when
    /// the Agent popover opens.
    var weekSpend: () async -> String? = { nil }
    /// The transcript below still shows the previous session's entries
    /// while this one's load: a small spinner beside the title.
    var loading = false
    /// The chips after Agent: Branch, PR, Run, Subagents (HeaderChips).
    var chips: () -> AnyView = { AnyView(EmptyView()) }
    /// K-Q1: a double-click on the title (or Workspace › Rename…) makes it
    /// a field; ↩ renames, Esc keeps. Folder and branch keep `shortName`.
    var renaming: Binding<Bool> = .constant(false)
    var shortName = ""
    var rename: (String) -> Void = { _ in }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: 14) {
                HStack(spacing: Space.s2) {
                    if renaming.wrappedValue {
                        RenameField(title: workspace, shortName: shortName, project: project, done: { t in
                            renaming.wrappedValue = false
                            if let t { rename(t) }
                        })
                    } else {
                        titleText
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .help(Text(verbatim: tooltip))
                            .accessibilityAddTraits(.isHeader)
                            .onTapGesture(count: 2) { renaming.wrappedValue = true }
                            .accessibilityAction(named: Text("Rename", comment: "Session header: rename the workspace for VoiceOver")) { renaming.wrappedValue = true }
                    }
                    if loading {
                        ProgressView().controlSize(.mini)
                            .accessibilityLabel(Text("Loading the transcript", comment: "Session header: the new session's transcript loads"))
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .layoutPriority(1)
                if let session, session.contextSize > 0 {
                    Button { showContext.wrappedValue.toggle() } label: {
                        ContextGauge(fill: ContextFill(used: session.contextUsed, size: session.contextSize, compactedAt: compactedAt))
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("header.context")
                    .help(Text(verbatim: AppCommand.command(.showContext).tooltip))
                    .popover(isPresented: showContext, arrowEdge: .bottom) { contextPopover() }
                }
                if session?.isActive == true {
                    modeButton()
                }
                HStack(spacing: Space.s1) {
                    ForEach(buttons, id: \.self) { b in
                        Button { perform(b) } label: { Image(systemName: b.symbol).frame(width: 28, height: 28) }
                            .buttonStyle(.borderless)
                            .foregroundStyle(Palette.dim)
                            .help(Text(verbatim: AppCommand.command(b.command).tooltip))
                            .accessibilityLabel(Text(b.title))
                    }
                }
            }
            // The chips never widen the header: they lie over a spacer as
            // wide as the column; what does not fit folds into “+n”
            // (HeaderChips), the rest is clipped at its edge.
            Color.clear
                .frame(maxWidth: .infinity)
                .frame(height: 22)
                .overlay(alignment: .leading) {
                    HStack(spacing: 6) {
                        stateLine.fixedSize()
                        if let session {
                            AgentChip(session: session, open: showInfo.wrappedValue) { showInfo.wrappedValue.toggle() }
                                .popover(isPresented: showInfo, arrowEdge: .bottom) {
                                    AgentInfo(workspace: workspace, session: session, options: options, configure: configure, focusMenu: focusMenu,
                                              project: project, weekSpend: weekSpend)
                                }
                        }
                        chips()
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .clipped()
                .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Workspace facts", comment: "Header chips for VoiceOver"))
        }
        .padding(.horizontal, Space.s6)
        .padding(.top, Space.s4)
        .padding(.bottom, Space.s3)
        .accessibilityElement(children: .contain)
    }

    /// “Round tax per order · shop”: one size, the project regular in `dim`.
    private var titleText: Text {
        var runs = TextRuns()
        runs.add(workspace, Palette.ink)
        if !project.isEmpty { runs.add(" · " + project, Palette.dim, font: .style(.title).weight(.regular)) }
        return runs.text.font(.style(.title))
    }

    /// The state's dot and word with its age (“approval · 2m”), “approvals
    /// off” when the mode never asks, an old shim.
    private var stateLine: some View {
        HStack(spacing: 6) {
            if let session {
                StateBadge(state: session.state, variant: .header)
                Text(verbatim: "·")
                Text(verbatim: age(since: session.stateSince)).monospacedDigit()
            } else {
                // A state is a dot and a word, also before a start.
                Dot(color: Palette.gray, size: Layout.smallDot, hollow: true)
                Text("idle", comment: "State word: a workspace without a running agent (API stopped)").font(.style(.section)).foregroundStyle(Palette.ink)
            }
            if options?.approvalsOff == true {
                Text(verbatim: "·")
                Text("approvals off", comment: "Session header: the mode never asks").fontWeight(.medium).foregroundStyle(Palette.ink)
            }
            if let session, !session.shimVersion.isEmpty, !daemonVersion.isEmpty, session.shimVersion != daemonVersion {
                Text(verbatim: "·")
                Text("shim \(session.shimVersion) – reclaim to update", comment: "Session header")
            }
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .lineLimit(1)
        .fixedSize()
        .padding(.trailing, 6)
    }
}

/// The header's icon buttons (SF Symbols stay in the header).
enum HeaderButton: Hashable {
    case diff, handOff, reclaim, rerunSetup, cancelTurn

    var symbol: String {
        switch self {
        case .diff: "plus.forwardslash.minus"
        case .handOff: "arrow.up.forward.app"
        case .reclaim: "arrow.uturn.backward"
        case .rerunSetup: "arrow.clockwise"
        case .cancelTurn: "xmark.circle"
        }
    }

    var title: LocalizedStringResource {
        switch self {
        case .diff: LocalizedStringResource("Diff", comment: "Header button")
        case .handOff: LocalizedStringResource("Hand Off", comment: "Header button")
        case .reclaim: LocalizedStringResource("Reclaim", comment: "Header button")
        case .rerunSetup: LocalizedStringResource("Rerun Setup", comment: "Header button")
        case .cancelTurn: LocalizedStringResource("Cancel Turn", comment: "Header button")
        }
    }

    /// The register's command, whose tooltip names the shortcut.
    var command: CommandID {
        switch self {
        case .diff: .diff
        case .handOff: .handOff
        case .reclaim: .reclaim
        case .rerunSetup: .rerunSetup
        case .cancelTurn: .cancelTurn
        }
    }

    /// What applies to a session in this state (board header variants).
    static func applicable(_ s: Session?) -> [HeaderButton] {
        guard let s else { return [.diff] }
        switch s.state {
        case SessionState.setupFailed: return [.diff, .rerunSetup]
        case SessionState.external: return [.diff, .reclaim]
        case SessionState.stopped, SessionState.error: return [.diff, .reclaim]
        // A stalled turn offers Cancel Turn in the head.
        case SessionState.stalled: return [.cancelTurn]
        default: return s.isActive ? [.diff, .handOff] : [.diff, .reclaim]
        }
    }
}

/// The Agent chip (HeaderChips; was the facts pill): “Claude Code Opus
/// 5.5”, per API key “OpenCode Sonnet 5.5 · API key $4.18” with the money
/// in `money`. Subscriptions never show dollars. ⌘I opens its popover.
struct AgentChip: View {
    let session: Session
    var open = false
    let action: () -> Void

    var body: some View {
        HeaderChip(open: open, action: action) { label }
            .help(Text(verbatim: AppCommand.command(.sessionInfo).tooltip))
            .accessibilityLabel(accessibility)
            .accessibilityIdentifier("header.agent")
    }

    private var label: Text {
        var runs = TextRuns()
        runs.add(harnessName(session.harness), Palette.ink)
        if !session.modelLabel.isEmpty { runs.add(" " + session.modelLabel, Palette.dim) }
        if session.billedPerKey {
            runs.add(" · ", Palette.dim)
            runs.add(Self.money(session), Palette.money)
        }
        return runs.text
    }

    /// “API key $4.18”, or “API key $” before the first report.
    static func money(_ s: Session) -> String {
        let amount = s.cost > 0 ? s.cost.formatted(.currency(code: s.costCurrency.isEmpty ? "USD" : s.costCurrency)) : "$"
        return String(localized: "API key \(amount)", comment: "Money of a session billed per API key")
    }

    private var accessibility: Text {
        let base = Text("\(harnessName(session.harness)), \(session.modelLabel)")
        if session.billedPerKey {
            return Text("\(base), billed per API key, \(session.cost.formatted(.currency(code: session.costCurrency.isEmpty ? "USD" : session.costCurrency))) so far")
        }
        return Text("\(base), \(session.authMode)")
    }
}

/// The Agent chip's popover (⌘I, the old Session Info): billing, harness,
/// the switchers, context, resume.
struct AgentInfo: View {
    let workspace: String
    let session: Session
    let options: SessionOptions?
    var configure: (String, String) -> Void = { _, _ in }
    var focusMenu = false
    var project = ""
    var weekSpend: () async -> String? = { nil }
    @State private var week: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            // The popover's name in meta, its key on the right.
            HStack(alignment: .firstTextBaseline) {
                Text("Agent", comment: "The Agent chip's popover: head").font(.style(.meta)).foregroundStyle(Palette.dim)
                Spacer()
                Text(verbatim: AppCommand.command(.sessionInfo).shortcut?.display ?? "").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .padding(.bottom, 4)
            // The agent's own title for the session leads; beside the workspace
            // it is only the title's tooltip.
            if !session.title.isEmpty {
                Text(verbatim: session.title)
                    .font(.style(.bodyMedium))
                    .lineLimit(2)
                    .textSelection(.enabled)
                    .padding(.bottom, 4)
            }
            // The billing mode, then what this session and the
            // project's week cost on a key.
            KeyValue(key: LocalizedStringResource("Billing", comment: "Session info")) {
                Text(verbatim: session.authMode.isEmpty ? "–" : authWord(session.authMode))
                    .foregroundStyle(session.billedPerKey ? Palette.money : Palette.ink)
            }
            if session.billedPerKey {
                KeyValue(key: LocalizedStringResource("This run", comment: "Session info: its cost")) {
                    Text(verbatim: session.cost > 0 ? money(session.cost, session.costCurrency.isEmpty ? "USD" : session.costCurrency) : "–")
                        .foregroundStyle(Palette.money).monospacedDigit()
                }
                if let week, !project.isEmpty {
                    KeyValue(key: LocalizedStringResource("\(project) this week", comment: "Session info: the project's API-key spend this week")) {
                        Text(verbatim: week).foregroundStyle(Palette.money).monospacedDigit()
                    }
                }
            }
            KeyValue(key: LocalizedStringResource("Harness", comment: "Session info")) {
                Text(verbatim: [harnessName(session.harness), plainVersion(session.harnessVersion) ?? ""].filter { !$0.isEmpty }.joined(separator: " "))
            }
            OptionsSwitcher(session: session, options: options, configure: configure, focusFirst: focusMenu)
            if session.contextSize > 0 {
                KeyValue(key: LocalizedStringResource("Context", comment: "Session info")) {
                    Text(verbatim: "\(ContextFill.tokens(session.contextUsed)) / \(ContextFill.tokens(session.contextSize))")
                }
            }
            // What a subscription's turns would cost, under the line.
            if !session.billedPerKey, session.cost > 0 {
                Rectangle().fill(Palette.line).frame(height: 1).padding(.vertical, 6)
                KeyValue(key: LocalizedStringResource("At list price", comment: "Session info")) {
                    Text("≈ \(session.cost.formatted(.currency(code: session.costCurrency.isEmpty ? "USD" : session.costCurrency))) · not billed",
                         comment: "Session info: what a subscription session would cost")
                        .foregroundStyle(Palette.dim)
                }
            }
            if !session.resumeHint.isEmpty {
                Rectangle().fill(Palette.line).frame(height: 1).padding(.vertical, 6)
                (TextRuns().adding(String(localized: "Resume in Terminal: ", comment: "Session info"), Palette.dim)
                    .adding(session.resumeHint, Palette.dim, font: .style(.code)).text)
                    .font(.style(.meta))
                    .textSelection(.enabled)
            }
        }
        .font(.style(.body))
        .foregroundStyle(Palette.ink)
        .padding(.horizontal, Space.s4)
        .padding(.vertical, 14)
        .frame(width: 330)
        .popoverTakesKeys(!focusMenu)
        .task(id: session.id) { if session.billedPerKey { week = await weekSpend() } }
    }
}

/// A key–value row: the key in `dim`, the value on the right (22 pt rows).
struct KeyValue<Value: View>: View {
    let key: LocalizedStringResource
    @ViewBuilder let value: () -> Value

    var body: some View {
        HStack(spacing: 10) {
            Text(key).foregroundStyle(Palette.dim).lineLimit(1)
            Spacer(minLength: 10)
            value().monospacedDigit().lineLimit(1)
        }
        .frame(minHeight: 22)
    }
}

/// The title as a field: ↩ renames, Esc keeps it; an empty
/// title gives the title back to the agent.
struct RenameField: View {
    let title: String
    let shortName: String
    let project: String
    let done: (String?) -> Void
    @State private var text = ""
    /// The title when the field opened: words left as they were rename
    /// nothing, also when the agent's title changed meanwhile.
    @State private var original = ""
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: Space.s2) {
            TextField(text: $text, prompt: Text(verbatim: shortName)) { Text("Title", comment: "Session header: the rename field") }
                .textFieldStyle(.plain)
                .font(.style(.title))
                .foregroundStyle(Palette.ink)
                .focused($focused)
                .onSubmit { done(Self.renamed(text, from: original)) }
                .onKeyPress(.escape) { done(nil); return .handled }
                .frame(minWidth: 160, maxWidth: 360)
                .padding(.horizontal, 4)
                .background(Palette.fill1, in: RoundedRectangle(cornerRadius: 5))
                .accessibilityIdentifier("header.rename")
            if !project.isEmpty {
                Text(verbatim: "· " + project).font(.style(.title).weight(.regular)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            Text("↩ rename · esc keep · folder and branch stay \(shortName)", comment: "Session header: keys while renaming")
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
        }
        .onAppear {
            text = title
            original = title
            focused = true
        }
        .onChange(of: focused) { if !focused { done(nil) } }
    }

    /// ↩: the new title, or nil (keep) when the words did not change.
    static func renamed(_ text: String, from original: String) -> String? {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return t == original.trimmingCharacters(in: .whitespacesAndNewlines) ? nil : text
    }
}
