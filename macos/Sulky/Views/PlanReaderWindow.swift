import AppKit
import SulkyKit
import SwiftUI

/// The Plan window: an agent's plan, read in a window of its own before
/// deciding how to go on (board 409). A sibling of the Diff window, one per
/// workspace, never opened by itself. A header with the state, harness and
/// workspace; the plan as the transcript's Markdown in a 640 pt column; at
/// the foot the Approve Plan card's options with their consequences, or –
/// once decided – one line saying how it ended, or – for Antigravity, which
/// asks nothing – Reply…. A newer plan raises a bar and never swaps by
/// itself. Closing decides nothing.
struct PlanReaderWindow: View {
    @Environment(AppModel.self) private var model
    let ref: String

    var body: some View {
        if let p = model.planReaders[ref] {
            PlanReaderContent(reader: p)
                .modifier(DaemonFilesScope(ref: ref))
        } else if model.status != nil, model.row(for: ref) == nil {
            // Restored for a workspace that is gone: say so, load nothing.
            Text("\(shortName(ref)) no longer exists – it was archived", comment: "Plan window of an archived workspace")
                .font(.style(.body))
                .foregroundStyle(Palette.dim)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Palette.window)
                .navigationTitle(Text("Plan", comment: "Window title"))
        } else {
            Color.clear.onAppear { model.planReader(for: ref) }
        }
    }
}

struct PlanReaderContent: View {
    @Environment(AppModel.self) private var model
    @Environment(\.controlActiveState) private var active
    @Environment(\.dismiss) private var dismiss
    @Bindable var reader: PlanReaderModel
    @FocusState private var focus: Field?

    enum Field: Hashable { case window }

    /// The reading column: at most 640 pt, 20 from the edges, 24 above.
    static let column: CGFloat = 640

    var body: some View {
        frame
            .navigationTitle(Text(verbatim: windowTitle))
            .toolbar(removing: .title)
            .toolbar { toolbarItems }
            .modifier(PlanConfirm(reader: reader))
            .focusable()
            .focusEffectDisabled()
            .focused($focus, equals: .window)
            // (not defaultFocus: it takes the keys back from the reason field)
            .onAppear { DispatchQueue.main.async { focus = .window } }
            .onCopyCommand { copyItems }
            .onKeyPress(phases: .down) { press in key(press) }
            .onChange(of: active, initial: true) { _, state in keyChanged(state) }
            // The reason field takes the keys itself (PlanFootView); back to
            // the window's when it closes.
            .onChange(of: reader.sendBackOpen) { _, open in focus = open ? nil : .window }
            // The approval was answered elsewhere: the field has nothing to send to.
            .onChange(of: reader.foot) { _, foot in
                if foot != .deciding, reader.sendBackOpen { reader.cancelSendBack() }
            }
            .onDisappear { model.dropPlanReader(reader.ref) }
            // What an option means for approvals: the harness's modes and
            // whether the project asks.
            .task(id: reader.harness) {
                guard !AppRuntime.isTesting else { return }
                await model.loadOptions(harness: reader.harness)
                if let project = reader.row?.project.id { model.loadProjectConfig(project) }
            }
            .accessibilityIdentifier("plan.window")
    }

    private var frame: some View {
        VStack(spacing: 0) {
            PlanHeaderBar(reader: reader)
            Rectangle().fill(Palette.line).frame(height: 0.5)
            if reader.isStale { PlanStaleBar(reader: reader) }
            if let plan = reader.shown {
                PlanBody(reader: reader, plan: plan)
            } else {
                Text("This workspace has no plan to read.", comment: "Plan window: nothing to read")
                    .font(.style(.body)).foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            PlanFootView(reader: reader)
        }
        .frame(minWidth: 560, minHeight: 420)
        .background(Palette.window)
    }

    @ToolbarContentBuilder private var toolbarItems: some ToolbarContent {
        ToolbarItem(placement: .navigation) {
            Text(verbatim: windowTitle).font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.ink).lineLimit(1)
                .padding(.leading, Space.s2)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("plan.title")
        }
        .sharedBackgroundVisibility(.hidden)
        ToolbarSpacer(.flexible)
        ToolbarItemGroup {
            // Left out, not dimmed, without a file this Mac can open or an editor.
            if reader.canOpenInEditor, let name = model.editorAction.shownName {
                Button(action: reader.openInEditor) {
                    HStack(spacing: Space.s2) {
                        Text("Open in \(name)", comment: "Menu")
                        Text(verbatim: AppCommand.command(.openInEditor).shortcut?.display ?? "⌘O").font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                    .padding(.horizontal, Space.s2)
                }
                .help(Text("Open the plan file in \(name)", comment: "Plan window: tooltip"))
                .accessibilityIdentifier("plan.openInEditor")
            }
            Button(action: reader.copyPlan) {
                Image(systemName: "doc.on.doc")
            }
            .help(Text("Copy Plan", comment: "Plan window: tooltip, the Markdown source"))
            .accessibilityLabel(Text("Copy Plan", comment: "Plan window: tooltip, the Markdown source"))
            .accessibilityIdentifier("plan.copy")
            .disabled(reader.shown == nil)
        }
    }

    /// Cmd-C with nothing selected: the whole plan's Markdown.
    private var copyItems: [NSItemProvider] {
        guard let plan = reader.shown else { return [] }
        return [NSItemProvider(object: plan.markdown as NSString)]
    }

    private func keyChanged(_ state: ControlActiveState) {
        if state == .key { model.keyPlan = reader } else if model.keyPlan === reader { model.keyPlan = nil }
    }

    private var windowTitle: String { reader.title.isEmpty ? String(localized: "Plan", comment: "Window title") : reader.title }

    /// The window's single keys, while no field has the keys: 1–4 pick an
    /// option, x sends back with a reason, o opens the file, p replies
    /// (Antigravity); Esc closes and decides nothing.
    private func key(_ press: KeyPress) -> KeyPress.Result {
        if press.key == .escape {
            if reader.sendBackOpen { reader.cancelSendBack() } else { dismiss() }
            return .handled
        }
        guard !reader.sendBackOpen, model.settings.singleKeyShortcuts, press.modifiers.subtracting(.shift).isEmpty else { return .ignored }
        switch press.characters {
        case "1", "2", "3", "4":
            guard let n = Int(press.characters), reader.foot == .deciding else { return .ignored }
            reader.pick(n - 1)
        case "x" where reader.canSendBack: reader.beginSendBack()
        case "o" where reader.canOpenInEditor: reader.openInEditor()
        case "p" where reader.foot == .waitsForReply: reader.reply()
        default: return .ignored
        }
        return .handled
    }
}

// MARK: - Header

/// The bar under the title: state and age, the agent, the workspace, and at
/// the trailing edge when and where the plan was written. 44 pt, inset 20.
private struct PlanHeaderBar: View {
    @Bindable var reader: PlanReaderModel

    var body: some View {
        let s = reader.session
        HStack(spacing: Space.s2) {
            if let s {
                StateDot(state: s.state)
                Text(verbatim: "\(String(localized: StateStyle(s.state).word)) · \(age(since: s.stateSince))")
                    .font(.style(.meta)).foregroundStyle(Palette.ink)
                    .padding(.trailing, Space.s1)
                PlanChip {
                    Text(verbatim: harnessName(s.harness)).foregroundStyle(Palette.ink)
                    if !s.modelName.isEmpty { Text(verbatim: " " + s.modelName).foregroundStyle(Palette.dim) }
                }
                .accessibilityLabel(Text(verbatim: [harnessName(s.harness), s.modelName].filter { !$0.isEmpty }.joined(separator: " ")))
            }
            Button(action: reader.showWorkspace) {
                PlanChip {
                    Text(verbatim: reader.app?.title(of: reader.ref) ?? shortName(reader.ref)).foregroundStyle(Palette.ink)
                    Text(verbatim: " · " + (reader.row?.project.id ?? "")).foregroundStyle(Palette.dim)
                }
            }
            .buttonStyle(.plain)
            .help(Text("Show the workspace in the main window", comment: "Plan window: the workspace chip"))
            .accessibilityHint(Text("shows the workspace in the main window", comment: "Plan window: VoiceOver hint of the workspace chip"))
            Spacer(minLength: Space.s2)
            Text(verbatim: PlanReaderText.meta(turn: reader.turn, at: reader.shown?.at ?? 0, lines: reader.outline.lineCount))
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
        }
        .padding(.horizontal, Space.s5)
        .frame(height: Layout.diffBarH)
        .background(Palette.window)
        .accessibilityElement(children: .contain)
    }
}

/// A `fill-1` capsule 22 pt high with 11 pt text (the header chips').
private struct PlanChip<Label: View>: View {
    @ViewBuilder let label: () -> Label

    var body: some View {
        HStack(spacing: 0) { label() }
            .font(.style(.meta))
            .lineLimit(1)
            .padding(.horizontal, 9)
            .frame(height: 22)
            .background(Palette.fill1, in: Capsule())
            .contentShape(Capsule())
    }
}

/// The words of the window that more than one view needs.
enum PlanReaderText {
    /// “turn 7 · written 14:01 · 21 lines”; what is not known is left out.
    static func meta(turn: Int?, at: Int, lines: Int) -> String {
        var parts: [String] = []
        if let turn { parts.append(String(localized: "turn \(turn)", comment: "Plan window header: the turn that wrote the plan")) }
        if at > 0 { parts.append(String(localized: "written \(clockTime(unixSeconds: at / 1000))", comment: "Plan window header: when the plan was written")) }
        if lines > 0 { parts.append(String(localized: "\(lines) lines", comment: "Plan window header: the plan's length")) }
        return parts.joined(separator: " · ")
    }

    /// “approved · Exit Plan, Keep Asking”, “sent back · Keep Planning”.
    static func decided(_ outcome: PlanReader.Outcome, name: String) -> String {
        switch outcome {
        case .approved: String(localized: "approved · \(name)", comment: "Plan window foot: the plan was approved with this option")
        case .sentBack: String(localized: "sent back · \(name)", comment: "Plan window foot: the plan was rejected with this option")
        case .closed: String(localized: "closed without an answer", comment: "Plan window foot: the request ended without an option")
        }
    }

    /// The transcript row's tail: how the plan ended, “to approve” while its
    /// Approve Plan card is open, nothing for a plan nobody was asked about.
    static func rowOutcome(_ plan: LastPlan, approvalOpen: Bool) -> String? {
        if let d = plan.decided { return lineOutcome(d) }
        return approvalOpen ? String(localized: "to approve", comment: "Plan row: the plan waits for your approval") : nil
    }

    /// The plan line's tail: “approved 14:02”.
    static func lineOutcome(_ d: PlanDecision) -> String {
        let at = clockTime(unixSeconds: d.at / 1000)
        switch PlanReader.outcome(of: d) {
        case .approved: return String(localized: "approved \(at)", comment: "Plan line: when the plan was approved")
        case .sentBack: return String(localized: "sent back \(at)", comment: "Plan line: when the plan was sent back")
        case .closed: return String(localized: "closed \(at)", comment: "Plan line: when the plan's request ended without an answer")
        }
    }
}

// MARK: - Stale bar

/// A newer plan replaced the one on screen: said in a bar, swapped only on
/// Show Newer Plan.
private struct PlanStaleBar: View {
    @Bindable var reader: PlanReaderModel

    var body: some View {
        let at = clockTime(unixSeconds: (reader.current?.at ?? 0) / 1000)
        HStack(spacing: Space.s2) {
            Text("A newer plan replaced this one at \(at)", comment: "Plan window: the open plan is stale")
                .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
            Spacer(minLength: Space.s2)
            Button { reader.showNewer() } label: {
                Text("Show Newer Plan", comment: "Plan window: swap to the newer plan")
            }
            .buttonStyle(.plain).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
            .accessibilityIdentifier("plan.showNewer")
        }
        .padding(.vertical, Space.s2)
        .padding(.horizontal, Space.s3)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .padding(.horizontal, Space.s5)
        .padding(.vertical, Space.s2)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("plan.stale")
        .onAppear {
            AccessibilityNotification.Announcement(String(localized: "A newer plan replaced this one at \(at)", comment: "Plan window: the open plan is stale")).post()
        }
    }
}

// MARK: - Body

/// The plan: the transcript's Markdown renderer, selectable, in the
/// reading column. It scrolls under the foot. With 3 or more headings in a
/// window 720 pt wide the outline's rail stands at its trailing edge
/// (board 316, panel 5).
private struct PlanBody: View {
    @Bindable var reader: PlanReaderModel
    let plan: LastPlan
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var position = ScrollPosition()
    @State private var anchors = HeadingAnchors()
    @State private var outline = OutlineState()
    /// The scroll view's own `contentOffset.y`, for `scrollTo(y:)`.
    @State private var offset: CGFloat = 0
    @State private var width: CGFloat = 0
    /// The heading in view (its place in `reader.headings`).
    @State private var current: Int?

    var body: some View {
        let headings = reader.headings
        let shows = PlanOutline.shows(headings: headings.count, width: width)
        ScrollView {
            MessageBody(blocks: reader.blocks)
                .font(.style(.body))
                .textSelection(.enabled)
                .environment(\.headingAnchors, anchors)
                .frame(maxWidth: PlanReaderContent.column, alignment: .leading)
                .padding(.horizontal, Space.s5)
                .padding(.top, Space.s6)
                .padding(.bottom, Space.s6)
                .frame(maxWidth: .infinity)
                .accessibilityIdentifier("plan.body")
        }
        .id(plan.at)
        .scrollPosition($position)
        .onScrollGeometryChange(for: CGFloat.self) { $0.contentOffset.y.rounded() } action: { _, y in
            offset = y
            measure()
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .task(id: plan.at) {
            // The text views lay out after the first pass.
            for _ in 0..<3 {
                try? await Task.sleep(for: .milliseconds(120))
                measure()
            }
        }
        .overlay(alignment: .trailing) {
            let spec = spec(headings)
            OutlineHost(spec: spec, state: outline, showsRail: shows, jump: { go($0) }, step: { step($0) })
                .onReceive(NotificationCenter.default.publisher(for: .showPlanOutline)) { _ in
                    guard !headings.isEmpty else { return }
                    outline.openKeyboard(at: spec.currentRow?.id ?? spec.rows.first?.id)
                }
                .onReceive(NotificationCenter.default.publisher(for: .stepPlanHeading)) { n in
                    if let d = n.object as? Int { step(d) }
                }
                .task(id: reader.stagedOutline) {
                    if let staged = reader.stagedOutline {
                        current = staged.current
                        outline.stage(staged.open)
                    }
                }
        }
    }

    private func spec(_ headings: [PlanOutline.Heading]) -> OutlineSpec {
        let rows = OutlineWords.rows(headings, current: current)
        return OutlineSpec(
            dots: headings.map { _ in nil }, current: current, rows: rows, plan: true,
            label: current.map { String(localized: "Outline, heading \($0 + 1) of \(headings.count)", comment: "Plan window's outline rail for VoiceOver: the heading in view") }
                ?? String(localized: "Outline, \(headings.count) headings", comment: "Plan window's outline rail for VoiceOver, no heading in view"),
            value: current.map { headings[$0].text } ?? "")
    }

    /// Which heading is at the top now.
    private func measure() {
        guard reader.stagedOutline == nil else { return }
        let tops = reader.headings.map { anchors.top(scope: 0, index: $0.index).map(Double.init) }
        let c = PlanOutline.current(tops: tops, slack: 16)
        if c != current { current = c }
    }

    private func go(_ target: OutlineTarget) {
        guard case .item(let i) = target, reader.headings.indices.contains(i),
              let top = anchors.top(scope: 0, index: reader.headings[i].index) else { return }
        let y = max(0, offset + top - Space.s3)
        if reduceMotion { position.scrollTo(y: y) } else { withAnimation(.smooth(duration: 0.3)) { position.scrollTo(y: y) } }
    }

    /// ⌥⌘↑ / ⌥⌘↓: the previous or next heading.
    private func step(_ direction: Int) {
        let n = reader.headings.count
        guard n > 0 else { return }
        let i = (current ?? (direction > 0 ? -1 : n)) + direction
        if reader.headings.indices.contains(i) { go(.item(i)) }
    }
}

// MARK: - Foot

/// The foot: the Approve Plan card's options while it waits, one line once
/// it is decided, Reply… for a harness that asks nothing.
private struct PlanFootView: View {
    @Environment(AppModel.self) private var model
    @Bindable var reader: PlanReaderModel
    @FocusState private var reasonFocused: Bool

    var body: some View {
        let foot = reader.foot
        if foot != .none {
            VStack(spacing: 0) {
                Rectangle().fill(Palette.line).frame(height: 0.5)
                Group {
                    switch foot {
                    case .deciding: deciding
                    case .decided(let outcome, let name, let at): decided(outcome, name, at)
                    case .waitsForReply: waits
                    case .none: EmptyView()
                    }
                }
                .padding(.horizontal, Space.s5)
                .padding(.vertical, Space.s3)
            }
            .background(Palette.window)
        }
    }

    // MARK: Deciding

    @ViewBuilder private var deciding: some View {
        if let a = reader.approval {
            let keys = model.settings.singleKeyShortcuts
            if reader.sendBackOpen {
                sendBack(a)
            } else {
                let codex = reader.harness == "codex" && !a.title.isEmpty
                AskCardFrame(state: SessionState.needsApproval,
                             label: codex ? Text(verbatim: stripGlyph(a.title)) : Text(ApprovalCard.what(a)),
                             meta: [codex ? String(localized: "plan review", comment: "Plan window foot: Codex' plan review")
                                          : String(localized: "exit plan mode", comment: "Approval card: Approve plan"),
                                    String(localized: "asked \(age(since: a.requestedAt)) ago", comment: "Approval card")],
                             approval: true) {
                    PlanOptionsList(rows: PlanReader.rows(a.choices), showKeys: keys,
                                    consequence: { kind, _ in model.planConsequence(ref: reader.ref, kind: kind) },
                                    decide: { kind, option in reader.decide(ApprovalOption(optionId: option, name: "", kind: kind), a) },
                                    sendBack: reader.canSendBack ? { reader.beginSendBack() } : nil)
                }
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text("Approve plan, asked \(spokenAge(since: a.requestedAt)) ago", comment: "Plan window foot for VoiceOver"))
                .accessibilityIdentifier("plan.foot")
            }
        }
    }

    /// Send Back with Reason…: the foot is a field; Send Back ↩ rejects with
    /// Keep Planning and sends the words as the next prompt, Cancel Esc.
    private func sendBack(_ a: Approval) -> some View {
        let name = PlanReader.sendBackOption(a.choices)?.name ?? ""
        return AskCardFrame(state: SessionState.needsApproval, label: Text("Send the plan back", comment: "Plan window foot: the reason field"),
                            meta: [String(localized: "the agent reads your reason with the rejection", comment: "Plan window foot: the reason field")], approval: true) {
            TextField(String(localized: "Why does the plan need to change?", comment: "Plan window foot: the reason field's placeholder"),
                      text: $reader.reason, axis: .vertical)
                .textFieldStyle(.plain)
                .lineLimit(2...6)
                .focused($reasonFocused)
                // The field is made after sendBackOpen changed: asking for
                // its focus in the window's onChange reaches no field yet.
                .task {
                    for _ in 0..<5 where !reasonFocused {
                        try? await Task.sleep(for: .milliseconds(80))
                        reasonFocused = true
                    }
                }
                .onExitCommand { reader.cancelSendBack() }
                .padding(Space.s2)
                .background(Palette.window, in: RoundedRectangle(cornerRadius: Radius.row))
                .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.ink, lineWidth: 1))
                .onKeyPress(.return, phases: .down) { press in
                    if press.modifiers.contains(.option) || press.modifiers.contains(.shift) { reader.reason += "\n"; return .handled }
                    Task { await reader.sendBack() }
                    return .handled
                }
                .accessibilityIdentifier("plan.reason")
            HStack(spacing: Space.s2) {
                Text("\(name), then your words go to the agent as a prompt", comment: "Plan window foot: what Send Back does; the first part is the reject option's name")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                Spacer(minLength: Space.s2)
                Button { reader.cancelSendBack() } label: {
                    HStack(spacing: Space.s2) {
                        Text("Cancel", comment: "Button")
                        if model.settings.singleKeyShortcuts { Text(verbatim: "esc").font(.style(.meta)).opacity(0.6) }
                    }
                }
                .buttonStyle(.bordered).controlSize(.large)
                .accessibilityIdentifier("plan.cancelSendBack")
                Button { Task { await reader.sendBack() } } label: {
                    HStack(spacing: Space.s2) {
                        Text("Send Back", comment: "Plan window foot: reject the plan and send the reason")
                        Text(verbatim: "↩").font(.style(.meta)).opacity(0.6)
                    }
                }
                .buttonStyle(.borderedProminent).controlSize(.large)
                .disabled(!reader.canSend)
                .accessibilityIdentifier("plan.confirmSendBack")
            }
        }
        .accessibilityIdentifier("plan.foot")
    }

    // MARK: Decided

    /// One line: a check, how it ended, the reason's words in `dim`, the
    /// time at the trailing edge.
    private func decided(_ outcome: PlanReader.Outcome, _ name: String, _ at: Int) -> some View {
        let words = outcome == .sentBack ? reader.reasonSent : nil
        let time = clockTime(unixSeconds: at / 1000)
        return HStack(spacing: Space.s2) {
            Image(systemName: "checkmark").font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.dim)
            Text(verbatim: PlanReaderText.decided(outcome, name: name)).foregroundStyle(Palette.ink)
            if let words { Text("“\(words)”", comment: "Workspace card: the agent's last summary in quotes").foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail) }
            Spacer(minLength: Space.s2)
            Text(verbatim: time).font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .font(.style(.body))
        .frame(minHeight: 24)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken(outcome, name, time, words)))
        .accessibilityIdentifier("plan.decided")
    }

    private func spoken(_ outcome: PlanReader.Outcome, _ name: String, _ time: String, _ words: String?) -> String {
        let head: String
        switch outcome {
        case .approved: head = String(localized: "Approved: \(name), \(time)", comment: "Plan window foot for VoiceOver")
        case .sentBack: head = String(localized: "Sent back: \(name), \(time)", comment: "Plan window foot for VoiceOver")
        case .closed: head = String(localized: "Closed without an answer, \(time)", comment: "Plan window foot for VoiceOver")
        }
        return words.map { head + ". " + $0 } ?? head
    }

    // MARK: Antigravity

    private var waits: some View {
        let harness = harnessName(reader.harness)
        return AskCardFrame(state: SessionState.awaitingInput,
                            label: Text("\(harness) waits for your reply", comment: "Plan window foot: a harness that asks nothing"),
                            meta: [String(localized: "it asks you to reply to approve; there is no approval to answer", comment: "Plan window foot: Antigravity")]) {
            HStack(spacing: Space.s3) {
                Button(action: reader.reply) {
                    HStack(spacing: Space.s2) {
                        Text("Reply…", comment: "Plan window foot: focus the composer")
                        if model.settings.singleKeyShortcuts { Text(verbatim: "p").font(.style(.meta)).opacity(0.6) }
                    }
                }
                .buttonStyle(.borderedProminent).controlSize(.large)
                .accessibilityIdentifier("plan.reply")
                Text("focuses the composer of \(reader.app?.title(of: reader.ref) ?? "") in the main window", comment: "Plan window foot: what Reply… does")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
        }
        .accessibilityIdentifier("plan.foot")
    }
}

/// The alert of a confirmation asked here (Exit Plan, Auto in a guarded
/// project): it shows in this window, also while the alert has the key.
private struct PlanConfirm: ViewModifier {
    @Environment(AppModel.self) private var model
    let reader: PlanReaderModel

    func body(content: Content) -> some View {
        content.alert(Text(verbatim: model.pendingConfirm?.title ?? String(localized: "Confirm")),
                      isPresented: Binding(get: { model.pendingConfirm?.origin == reader.confirmOrigin },
                                           set: { if !$0 { model.pendingConfirm = nil } }),
                      presenting: model.pendingConfirm) { pending in
            Button("Cancel", role: .cancel) {}
            Button(role: pending.destructive ? .destructive : nil) { Task { await pending.resend() } } label: {
                Text(verbatim: pending.button ?? String(localized: "Continue"))
            }
        } message: { pending in
            Text(verbatim: pending.message)
        }
    }
}
