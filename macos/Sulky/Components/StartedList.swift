import SulkyKit
import SwiftUI

/// One row of the Started list: a workspace the agent started, or a
/// proposal that waits for you.
enum StartedItem: Identifiable {
    case started(BoardRow)
    case proposed(InboxEntry)

    var id: String {
        switch self {
        case .started(let r): "ws:" + r.ref
        case .proposed(let e): e.id
        }
    }
}

/// What a workspace's agent started (StartedList README): the
/// popover of the Started chip – one row per workspace in the order they
/// were started, then the proposals not yet decided; ↑↓ move, ↩ opens.
struct StartedList: View {
    @Environment(AppModel.self) private var model
    let ref: String
    var close: () -> Void = {}
    @State private var selected: String?
    @FocusState private var focused: Bool

    var body: some View {
        let items = Self.items(model, ref)
        let started = items.filter { if case .started = $0 { true } else { false } }.count
        let proposed = items.count - started
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Text("Started by this workspace's agent", comment: "Started list head")
                    .font(.style(.section)).foregroundStyle(Palette.dim)
                Spacer(minLength: Space.s3)
                Text(verbatim: Self.counts(started: started, proposed: proposed))
                    .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
            }
            .padding(.horizontal, Space.s3)
            .padding(.top, Space.s3)
            .padding(.bottom, Space.s2)
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(items) { item in
                        row(item)
                            .background(selected == item.id ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
                            .contentShape(Rectangle())
                            .onTapGesture { open(item) }
                            .accessibilityAddTraits(selected == item.id ? [.isButton, .isSelected] : .isButton)
                            .accessibilityAction { open(item) }
                    }
                }
                .padding(.horizontal, 6)
            }
            .frame(maxHeight: 420)
            .fixedSize(horizontal: false, vertical: true)
            Divider().padding(.top, Space.s2)
            VStack(alignment: .leading, spacing: 2) {
                Text("Only this workspace's agent prompts them; you open and answer each like any other workspace.", comment: "Started list foot")
                    .fixedSize(horizontal: false, vertical: true)
                Text("↩ opens · esc closes", comment: "Started list foot: keys")
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .padding(.horizontal, Space.s3)
            .padding(.vertical, Space.s2)
        }
        .frame(width: 440, alignment: .leading)
        .focusable()
        .focused($focused)
        .focusEffectDisabled()
        .onAppear { focused = true; if selected == nil { selected = items.first?.id } }
        .onKeyPress(.downArrow) { step(1, items); return .handled }
        .onKeyPress(.upArrow) { step(-1, items); return .handled }
        .onKeyPress(.return) {
            guard let item = items.first(where: { $0.id == selected }) else { return .ignored }
            open(item)
            return .handled
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Started by this workspace's agent", comment: "Started list head"))
        .accessibilityIdentifier("started.list")
    }

    /// The workspaces in the order they were started, then the proposals.
    static func items(_ model: AppModel, _ ref: String) -> [StartedItem] {
        model.startedWorkspaces(by: ref).map(StartedItem.started) + model.workspaceProposals(for: ref).map(StartedItem.proposed)
    }

    /// “3 · 1 proposed”.
    static func counts(started: Int, proposed: Int) -> String {
        proposed > 0 ? String(localized: "\(started) · \(proposed) proposed", comment: "Started list head: started and proposed workspaces") : "\(started)"
    }

    private func step(_ by: Int, _ items: [StartedItem]) {
        guard !items.isEmpty else { return }
        let i = items.firstIndex { $0.id == selected } ?? (by > 0 ? -1 : items.count)
        selected = items[max(0, min(items.count - 1, i + by))].id
    }

    /// ↩: a workspace opens; a proposal shows its card in this workspace.
    private func open(_ item: StartedItem) {
        close()
        switch item {
        case .started(let r):
            model.jump(to: r.ref)
        case .proposed(let e):
            model.open(e, acknowledgeReview: false)
        }
    }

    @ViewBuilder private func row(_ item: StartedItem) -> some View {
        switch item {
        case .started(let r): startedRow(r)
        case .proposed(let e): proposedRow(e)
        }
    }

    /// The dot, the title and its state; the agent, money, branch and
    /// pull request; its ask, or the first two lines of its last answer.
    private func startedRow(_ r: BoardRow) -> some View {
        let s = r.session
        let state = ProjectRollup.state(of: r)
        let entry = model.inbox.first { $0.workspace == r.ref && $0.needsYou }
        return HStack(alignment: .firstTextBaseline, spacing: 9) {
            if let state { StateDot(state: state) } else { Dot(color: Palette.gray, size: Layout.dot, hollow: true) }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(verbatim: r.workspace.displayTitle).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                    Spacer(minLength: Space.s2)
                    Text(verbatim: Self.stateWords(r)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().lineLimit(1).fixedSize()
                }
                facts(r).font(.style(.meta)).lineLimit(1).truncationMode(.tail)
                if let entry {
                    let ask = Ask.of(entry, sessionName: { model.sessionName($0) })
                    AskLine(label: ask.label, detail: ask.detail)
                } else if let answer = s.map(\.lastSummary).map(Self.excerpt), !answer.isEmpty {
                    Text("“\(answer)”", comment: "Workspace card: the agent's last summary in quotes").font(.style(.body)).foregroundStyle(Palette.dim).lineLimit(2).truncationMode(.tail)
                }
            }
        }
        .font(.style(.body))
        .padding(.vertical, 6)
        .padding(.horizontal, Space.s2)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("started.row." + r.ref)
    }

    /// A proposal: the short name, “proposed”, the agent, “waits for you
    /// to start it” and the prompt's first line.
    private func proposedRow(_ e: InboxEntry) -> some View {
        let r = e.review ?? InboxReview()
        return HStack(alignment: .firstTextBaseline, spacing: 9) {
            Dot(color: Palette.ok, size: Layout.dot)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(verbatim: r.title).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1)
                    Spacer(minLength: Space.s2)
                    Text("proposed", comment: "Started list: a workspace the agent proposed").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
                Text(verbatim: [model.proposedAgent(e), String(localized: "waits for you to start it", comment: "Started list: a proposal not yet decided")]
                    .filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                Text(verbatim: Ask.lastLine(r.body.components(separatedBy: "\n").first ?? r.body))
                    .foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
            }
        }
        .font(.style(.body))
        .padding(.vertical, 6)
        .padding(.horizontal, Space.s2)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("started.row." + e.id)
    }

    /// “OpenCode · Sonnet 5.5 · Plan · API key $0.42 · sulky/tax-tests ↑1 · PR #12”.
    private func facts(_ r: BoardRow) -> Text {
        var runs = TextRuns()
        var first = true
        func sep() { if !first { runs.add(" · ", Palette.dim) }; first = false }
        if let s = r.session {
            sep()
            // The stop of a running agent; an ended one has none to name.
            runs.add(model.agentWords(harness: s.harness, model: s.model, stop: s.isActive ? s.stop : ""), Palette.dim)
            if s.billedPerKey {
                runs.add(" · ", Palette.dim)
                runs.add(AgentChip.money(s), Palette.money)
            }
        }
        let git = r.workspace.repos.filter(\.isGit)
        if let repo = git.first(where: { !$0.branch.isEmpty }) {
            sep()
            runs.add(repo.branch, Palette.dim)
            let ahead = git.reduce(0) { $0 + $1.ahead }
            if ahead > 0 { runs.add(" ↑\(ahead)", Palette.dim) }
        }
        if let pr = r.workspace.repos.first(where: { $0.prNumber > 0 }) {
            sep()
            runs.add(ForgeKind.label(pr), Palette.dim)
        }
        return runs.text
    }

    /// “running 3m”, “approval · 1m”, “idle · 6m”.
    static func stateWords(_ r: BoardRow) -> String {
        guard let s = r.session, s.isActive else {
            let since = r.session?.endedAt ?? 0
            let idle = String(localized: "idle", comment: "State word: a workspace without a running agent (API stopped)")
            return since > 0 ? "\(idle) · \(age(since: since))" : idle
        }
        let word = String(localized: StateStyle(s.state).word)
        return s.state == SessionState.running ? "\(word) \(age(since: s.stateSince))" : "\(word) · \(age(since: s.stateSince))"
    }

    /// The first two lines of the last answer, without sulky's glyphs.
    static func excerpt(_ s: String) -> String {
        stripGlyph(s).split(whereSeparator: \.isNewline).prefix(2).joined(separator: "\n")
    }
}

extension AppModel {
    /// How many workspaces this one's agent started wait for you.
    func startedWaiting(_ ref: String) -> Int {
        startedWorkspaces(by: ref).filter { r in inbox.contains { $0.workspace == r.ref && $0.needsYou } }.count
    }

    /// The Started chip's words (HeaderChips README): “none yet · 3
    /// proposed”, “3”, “3 · 1 waits for you”.
    func startedSummary(_ ref: String) -> String? {
        let started = startedWorkspaces(by: ref)
        let proposed = workspaceProposals(for: ref).count
        guard !started.isEmpty || proposed > 0 else { return nil }
        let waiting = startedWaiting(ref)
        var parts = [started.isEmpty ? String(localized: "none yet", comment: "Started chip: nothing started yet") : "\(started.count)"]
        if waiting > 0 {
            parts.append(String(localized: "\(waiting) waits for you", comment: "Started chip: started workspaces that need you"))
        } else if proposed > 0 {
            parts.append(String(localized: "\(proposed) proposed", comment: "Started chip: proposals not yet decided"))
        }
        return parts.joined(separator: " · ")
    }
}
