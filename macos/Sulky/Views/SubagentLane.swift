import SulkyKit
import SwiftUI

/// The lane's place beside the chat column: the open
/// subagent's parents folded to 34 pt rails, then its 430 pt lane, a
/// hairline on the leading edge. Esc anywhere in it steps up one level,
/// so Esc in the composer still interrupts the turn.
struct SubagentLaneColumn: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    static let laneWidth: CGFloat = 430
    static let railWidth: CGFloat = 34
    /// Below this window width the lane covers the chat column from the
    /// trailing edge instead of squeezing it.
    static let besideFrom: CGFloat = 1100

    var body: some View {
        if let id = model.lanes.open {
            HStack(spacing: 0) {
                ForEach(model.lanes.rails, id: \.self) { rail in
                    SubagentRail(id: rail)
                    Rectangle().fill(Palette.line).frame(width: 0.5)
                }
                SubagentLane(id: id, row: row, scrollTo: model.laneScrollTo)
                    .id(id)
                    .frame(width: Self.laneWidth)
            }
            .frame(maxHeight: .infinity)
            .background(Palette.window)
            .overlay(alignment: .leading) { Rectangle().fill(Palette.line).frame(width: 0.5) }
            .onKeyPress(.escape) {
                model.laneUp()
                return .handled
            }
        }
    }
}

/// A lane folded to a rail: on `sidebar`, its dot and task set
/// vertically; a click opens it again.
struct SubagentRail: View {
    @Environment(AppModel.self) private var model
    let id: String

    var body: some View {
        let a = model.session.subagentsByID[id]
        let task = SubagentLane.task(of: a)
        let status = a?.status ?? SubagentStatus.unknown
        let (color, hollow) = SubagentWords.dot(status)
        Button { model.focusSubagent(id) } label: {
            VStack(spacing: Space.s2) {
                Dot(color: color, size: Layout.smallDot, hollow: hollow)
                    .padding(.top, 14)
                GeometryReader { g in
                    // Read from the bottom up, its end under the dot.
                    Text(verbatim: task)
                        .font(.style(.meta))
                        .foregroundStyle(Palette.ink)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .frame(width: g.size.height, alignment: .trailing)
                        .rotationEffect(.degrees(-90))
                        .frame(width: g.size.width, height: g.size.height)
                }
                .padding(.bottom, Space.s3)
            }
            .frame(width: SubagentLaneColumn.railWidth)
            .frame(maxHeight: .infinity)
            .background(Palette.sidebar)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: task))
        .accessibilityLabel(Text("\(task), \(SubagentWords.status(status)), open", comment: "VoiceOver: a subagent's lane folded to a rail beside its child's"))
        .accessibilityIdentifier("subagent.rail.\(id)")
    }
}

/// One subagent beside the transcript (SubagentLane), or at
/// the chat column's width (`widened`, SubagentFocus): its head, the task
/// the agent gave it, its own entries on their own trail, its report and
/// the files it named once it ended, the keys and Stop Subagent in its
/// foot. It reads its newest page again when its own facts change
/// (status, tools, its last entry) and older pages as their row comes
/// into view. The caller gives it `.id(id)`, so another subagent starts
/// from nothing.
struct SubagentLane: View {
    @Environment(AppModel.self) private var model
    let id: String
    let row: BoardRow
    var widened = false
    /// An entry to scroll to once it is loaded (the Timeline's tick).
    var scrollTo: Int?
    @State private var entries: [Entry] = []
    @State private var loaded: Subagent?
    @State private var loading = true
    /// Entries older than the first shown are left to page in.
    @State private var older = false
    @State private var earlierLoads = 0
    @State private var position = ScrollPosition(edge: .top)
    @FocusState private var focused: Bool

    private var agent: Subagent? { model.session.subagentsByID[id] ?? loaded }
    private var task: String { Self.task(of: agent) }
    private var status: String { agent?.status ?? SubagentStatus.unknown }
    private var stateWords: String { SubagentWords.state(status, agent.map { SubagentWords.duration($0) } ?? "") }
    /// The subagent that started this one, when it is listed.
    private var parent: Subagent? { agent.flatMap { model.session.subagentsByID[$0.parent] } }

    var body: some View {
        let blocks = TranscriptBlock.blocks(entries, lastTurnEnd: lastTurnEnd)
        VStack(spacing: 0) {
            head
            Rectangle().fill(Palette.line).frame(height: 0.5)
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    taskBlock
                    if blocks.isEmpty, loading {
                        ProgressView().controlSize(.small).frame(maxWidth: .infinity)
                    }
                    if older, !entries.isEmpty {
                        Text("earlier entries load as you scroll up", comment: "Subagent focus: the top, where its older entries load")
                            .font(.style(.meta)).foregroundStyle(Palette.faint)
                            .frame(maxWidth: .infinity, alignment: .center)
                            .task(id: earlierLoads) { await loadEarlier() }
                    }
                    VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                        ForEach(blocks) { TranscriptBlockView(block: $0) }
                        if let report = shownReport {
                            TranscriptBlockView(block: .message(Entry(seq: Int.max, kind: "message", text: report)))
                        }
                    }
                    .scrollTargetLayout()
                    .environment(\.turnFacts, [:])
                    .environment(\.markdownMemo, nil)
                    .environment(\.expandToolOutput, model.session.expandToolOutput)
                    .environment(\.toolOutputs, model.session.toolOutputs)
                    .environment(\.subagentInfo, model.session.subagentsByID)
                    .environment(\.subagentFolds, model.session.subagentFolds)
                    .environment(\.openSubagent, EnvironmentAction(id: ObjectIdentifier(model)) { model.focusSubagent($0) })
                    .environment(\.subagentHeadFocus, EnvironmentAction(id: ObjectIdentifier(model)) { model.headFocused($0.id, $0.focused) })
                    // Its asks carry the approval dot, as in its branch.
                    .environment(\.inSubagent, true)
                    filesBlock
                }
                .font(.style(.body))
                .textSelection(.enabled)
                .padding(.horizontal, widened ? Space.s6 : Space.s4)
                .padding(.vertical, Space.s3)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            // It opens at its top and follows its end while it runs.
            .defaultScrollAnchor(.top, for: .initialOffset)
            .defaultScrollAnchor(.bottom, for: .sizeChanges)
            .scrollPosition($position)
            .focusable(interactions: .edit)
            .focusEffectDisabled()
            .focused($focused)
            Rectangle().fill(Palette.line).frame(height: 0.5)
            foot
        }
        .background(Palette.window)
        // Esc goes one level up (a nested subagent's parent, then closed);
        // only here, so the composer, the drawer and search keep theirs.
        .onKeyPress(.escape) {
            model.laneUp()
            return .handled
        }
        .onAppear { focused = true }
        // Not cleared when it disappears: the lane widened or back beside
        // is a new view that takes the focus first. Closing clears it.
        .onChange(of: focused) { _, f in model.laneFocused = f }
        // Again when its own facts change, not on every entry of the
        // session.
        .task(id: reloadKey) { await load() }
        .onChange(of: "\(scrollTo ?? -1)#\(blocks.count)", initial: true) {
            if let seq = scrollTo, let hit = TranscriptBlock.id(of: seq, in: blocks) {
                position.scrollTo(id: hit, anchor: .center)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Subagent: \(task), \(stateWords)", comment: "VoiceOver: a subagent's lane beside the transcript"))
        .accessibilityIdentifier(widened ? "subagent.lane.widened" : "subagent.lane")
    }

    // MARK: Head

    private var head: some View {
        let (color, hollow) = SubagentWords.dot(status)
        return VStack(alignment: .leading, spacing: 3) {
            if widened {
                SubagentCrumb(workspace: row.workspace.displayTitle, chain: chain) { level in
                    if let level { model.focusSubagent(level) } else { model.closeLane() }
                }
            }
            HStack(spacing: Space.s2) {
                Text(verbatim: task)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(Palette.ink)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(Text(verbatim: task))
                    .accessibilityAddTraits(.isHeader)
                HStack(spacing: 5) {
                    Dot(color: color, size: Layout.smallDot, hollow: hollow)
                    Text(verbatim: stateWords).font(.style(.meta)).foregroundStyle(Palette.ink).monospacedDigit()
                }
                .fixedSize()
                Spacer(minLength: Space.s2)
                LaneIconButton(symbol: widened ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right",
                               help: widened ? String(localized: "Back beside the transcript", comment: "Subagent lane: the button that narrows a widened lane")
                                             : String(localized: "Widen", comment: "Subagent lane: the button that widens it to the chat column"),
                               key: "⌘↩", identifier: "subagent.lane.widen") { model.toggleLaneWidened() }
                LaneIconButton(symbol: "xmark", help: String(localized: "Close", comment: "Subagent lane: the button that closes it"),
                               key: "esc", identifier: "subagent.lane.close") { model.closeLane() }
            }
            Text(verbatim: meta).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
        }
        .padding(.horizontal, widened ? Space.s6 : Space.s4)
        .padding(.top, Space.s3)
        .padding(.bottom, 10)
    }

    /// The top subagent down to this one.
    private var chain: [(id: String, task: String)] {
        SubagentTree.chain(id, byID: model.session.subagentsByID).map { ($0, Self.task(of: $0 == id ? agent : model.session.subagentsByID[$0])) }
    }

    /// “Claude Code · Haiku 4.5 · 4 tools · 1 file · tokens not reported
    /// per subagent”; a nested one says who started it instead.
    private var meta: String {
        let harness = model.session.session?.harness ?? ""
        var parts = [harnessName(harness.isEmpty ? "claude" : harness)]
        if let a = agent {
            if !a.model.isEmpty { parts.append(a.modelName.isEmpty ? a.model : a.modelName) }
            parts.append(a.tools == 1 ? String(localized: "1 tool", comment: "Subagent: one tool call it made") : String(localized: "\(a.tools) tools", comment: "Subagent: tool calls it made"))
            if !a.files.isEmpty {
                parts.append(a.files.count == 1 ? String(localized: "1 file", comment: "Subagent: one file it changed") : String(localized: "\(a.files.count) files", comment: "Subagent: files it changed"))
            }
            if let tokens = SubagentWords.tokens(a) {
                parts.append(tokens)
            } else if a.parent.isEmpty {
                parts.append(String(localized: "tokens not reported per subagent", comment: "Subagent focus: where a token count would be"))
            }
            if !a.parent.isEmpty {
                parts.append(String(localized: "started by a subagent", comment: "Subagent lane: a subagent another subagent started"))
            }
        }
        return parts.joined(separator: " · ")
    }

    // MARK: Body

    /// The prompt it was given, on `fill-1`, never like your own prompt's
    /// bubble; Codex sends none.
    @ViewBuilder private var taskBlock: some View {
        let prompt = agent?.prompt ?? ""
        let codex = model.session.session?.harness == "codex"
        if !prompt.isEmpty || codex {
            VStack(alignment: .leading, spacing: 2) {
                Group {
                    if let parent {
                        Text("Task from “\(Self.task(of: parent))”", comment: "Subagent lane: the prompt another subagent gave this one")
                    } else {
                        Text("Task from the agent", comment: "Subagent focus: the prompt the agent gave the subagent")
                    }
                }
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                if prompt.isEmpty {
                    Text("Codex does not report the task it gave", comment: "Subagent focus: Codex sends no prompt").foregroundStyle(Palette.dim)
                } else {
                    Text(verbatim: prompt).foregroundStyle(Palette.ink)
                }
            }
            .padding(.vertical, Space.s2)
            .padding(.horizontal, Space.s3)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        }
    }

    /// Its report as an agent message once it ended, unless its last
    /// message already says it.
    private var shownReport: String? {
        guard let a = agent, TranscriptBlock.ended(a.status), !a.report.isEmpty else { return nil }
        let last = entries.last { $0.kind == "message" && $0.subagent == id }?.text ?? ""
        return last.trimmingCharacters(in: .whitespacesAndNewlines) == a.report.trimmingCharacters(in: .whitespacesAndNewlines) ? nil : a.report
    }

    /// The files its own tool calls named (`Subagent.paths`: reads and
    /// edits), each opening in Files with the Agent lens filtered to them.
    @ViewBuilder private var filesBlock: some View {
        if let a = agent, !a.paths.isEmpty {
            VStack(alignment: .leading, spacing: Space.s1) {
                Text("Files it read or changed", comment: "Subagent focus: the files its own tool calls named").font(.style(.section)).foregroundStyle(Palette.dim)
                let seen = model.files.ref == row.ref ? model.files.callers?.of(a.id, startedAt: a.startedAt) : nil
                ForEach(a.paths, id: \.self) { path in
                    Button { model.openSubagentFile(path, subagent: a, row: row) } label: {
                        HStack(spacing: Space.s2) {
                            Image(systemName: Self.fileSymbol(path, of: a, seen: seen, in: row.workspace))
                                .font(.system(size: 11)).frame(width: 13).foregroundStyle(Palette.dim)
                            Text(verbatim: shown(path)).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.middle)
                            Text("· opens in Files, Agent lens", comment: "Subagent focus: where a file it changed opens").font(.style(.meta)).foregroundStyle(Palette.dim)
                                .lineLimit(1)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(AppModel.repoFile(path, in: row.workspace) == nil)
                    .accessibilityIdentifier("subagent.file.\(path)")
                }
            }
        }
    }

    // MARK: Foot

    /// The keys in `meta`, Stop Subagent at the trailing end while the
    /// harness can stop this one alone (absent, not disabled, otherwise).
    private var foot: some View {
        HStack(spacing: Space.s3) {
            ForEach(Array(keys.enumerated()), id: \.offset) { _, k in
                Text(verbatim: k).lineLimit(1).fixedSize()
            }
            Spacer(minLength: Space.s2)
            stopButton
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .frame(minHeight: 28)
        .padding(.horizontal, widened ? Space.s6 : Space.s4)
        .padding(.vertical, Space.s2)
    }

    private var keys: [String] {
        let nested = model.lanes.ids.count > 1
        let esc = nested ? String(localized: "esc back to its parent", comment: "Subagent lane foot: Esc goes to the parent's lane")
            : String(localized: "esc closes", comment: "Subagent lane foot: Esc closes the lane")
        let more = model.session.subagents.count > 1
        if widened {
            return [String(localized: "⌘↩ back beside the transcript", comment: "Subagent lane foot: ⌘↩ narrows the widened lane"), esc]
                + (more ? [String(localized: "⌥↑ ⌥↓ previous, next subagent", comment: "Subagent lane foot: ⌥↑ ⌥↓ step through the subagents")] : [])
        }
        return [esc, String(localized: "⌘↩ widens", comment: "Subagent lane foot: ⌘↩ widens the lane")]
            + (more && !nested ? [String(localized: "⌥↑ ⌥↓ next", comment: "Subagent lane foot, short: ⌥↑ ⌥↓ step through the subagents")] : [])
    }

    /// Stop Subagent while the harness can stop this one alone
    /// and the session runs. No confirm: the turn goes on.
    @ViewBuilder private var stopButton: some View {
        if let a = agent, AppModel.canStop(a), model.session.session?.isActive == true {
            Button { Task { await model.stopSubagent(a) } } label: {
                HStack(spacing: 6) {
                    Text("Stop Subagent", comment: "Button: stop the selected subagent; the turn goes on")
                    Text(verbatim: AppCommand.command(.stopSubagent).shortcut?.display ?? "").opacity(0.6)
                }
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .font(.style(.meta))
            .help(Text("Stops only this subagent – the turn goes on and the agent answers the stop", comment: "Stop Subagent: tooltip"))
            .accessibilityIdentifier("subagent.stop")
        }
    }

    // MARK: Loading

    /// The subagent and those it started: their facts and the last entry
    /// of theirs the session shows.
    private var reloadKey: String {
        let byID = model.session.subagentsByID
        let tree = Set(model.session.subagents.filter { SubagentTree.chain($0.id, byID: byID).contains(id) }.map(\.id)).union([id])
        let facts = model.session.subagents.filter { tree.contains($0.id) }.map { "\($0.id):\($0.status):\($0.tools):\($0.endedAt)" }.sorted()
        let last = model.session.entries.last { tree.contains($0.subagent) }?.seq ?? 0
        return "\(id)|\(last)|\(facts.joined(separator: ","))"
    }

    /// The session's last turn end: a nested spawn the daemon could not
    /// link reads unknown once the run that started it is over.
    private var lastTurnEnd: Int? { model.session.entries.last { $0.kind == "turn_end" }?.seq }

    private func load() async {
        let want = id
        let r = await model.session.subagentTranscript(want)
        guard !Task.isCancelled, want == id else { return }
        defer { loading = false }
        guard let r else {
            entries = []
            older = false
            return
        }
        // The newest page; older pages loaded before stay in front of it.
        let first = r.entries.first?.seq ?? Int.max
        let kept = r.more ? entries.filter { $0.seq < first } : []
        let next = kept + r.entries
        if next != entries { entries = next }
        if kept.isEmpty { older = r.more }
        if let a = r.agent { loaded = a }
    }

    private func loadEarlier() async {
        guard older, let first = entries.first?.seq else { return }
        let want = id
        guard let r = await model.session.subagentTranscript(want, before: first), !Task.isCancelled, want == id,
              entries.first?.seq == first else { return }
        older = r.more
        if !r.entries.isEmpty { entries = r.entries + entries }
        earlierLoads += 1
    }

    // MARK: Words

    static func task(of a: Subagent?) -> String {
        if let a, !a.task.isEmpty { return a.task }
        if let a, !a.type.isEmpty { return a.type }
        return String(localized: "Subagent", comment: "Subagent without a task")
    }

    /// A file of its list as the Agent lens marks it: changed since it saw
    /// it, edited, or only named. `session.files_read` decides where it
    /// lists the subagent's own calls (`seen`); before the daemon said
    /// whose call a row was, the files its edits named (`Subagent.files`).
    static func fileSymbol(_ path: String, of a: Subagent, seen: [SeenFile]?, in w: Workspace) -> String {
        if let seen, let (repo, rel) = AppModel.repoFile(path, in: w), let f = seen.first(where: { $0.id == FileTree.key(repo.path, rel) }) {
            if f.stale { return "eye.trianglebadge.exclamationmark" }
            if f.editTurn != nil { return "pencil" }
            return "doc.text"
        }
        return a.files.contains(where: { $0 == path || $0.hasSuffix("/" + path) }) ? "pencil" : "doc.text"
    }

    /// A path as the workspace names it: relative to its repo when the
    /// workspace has more than one, else as the daemon gives it.
    private func shown(_ path: String) -> String {
        if row.workspace.repos.count == 1, let (_, rel) = AppModel.repoFile(path, in: row.workspace) { return rel }
        return path.hasPrefix("/") ? (path as NSString).abbreviatingWithTildeInPath : path
    }
}

/// A 22 pt icon button of the lane's head: widen or back, close.
private struct LaneIconButton: View {
    let symbol: String
    let help: String
    let key: String
    let identifier: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(Palette.dim)
                .frame(width: 22, height: 22)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: "\(help) \(key)"))
        .accessibilityLabel(Text(verbatim: help))
        .accessibilityIdentifier(identifier)
    }
}

// MARK: - The composer's chip

extension AppModel {
    /// The task of the subagent the composer's chip names: the open lane's,
    /// unless the chip was removed.
    var laneMention: String? {
        guard !laneMentionOff, let id = lanes.open else { return nil }
        return SubagentLane.task(of: session.subagentsByID[id])
    }
}

extension ComposerModel {
    /// The draft as it goes out: while the chip names a subagent, a line
    /// about it first (text only, no API); a folder uploaded as a tar adds
    /// the note on unpacking it (board 404).
    var sentText: String {
        var text = promptText
        if create == nil, let app, app.session.ref == ref, let task = app.laneMention { text = Self.mentioning(task, promptText) }
        return UploadPlan.text(text, notes: uploads.notes)
    }

    static func mentioning(_ task: String, _ prompt: String) -> String {
        String(localized: "About the subagent “\(task)”:", comment: "The line sent before a prompt written while a subagent's lane is open") + "\n" + prompt
    }
}

/// The composer's chip while a subagent's lane is open:
/// `rectangle.stack` “Subagent · <task>”; the prompt then goes with a line
/// naming it. ✕ removes it until another lane opens.
struct SubagentMentionChip: View {
    @Environment(AppModel.self) private var model
    let c: ComposerModel

    var body: some View {
        if c.create == nil, let task = model.laneMention {
            ComposerChip(symbol: "rectangle.stack", name: String(localized: "Subagent", comment: "Composer: the chip naming the subagent in the lane"), how: task) {
                model.laneMentionOff = true
            }
            .help(Text("The agent gets your prompt with a line naming this subagent", comment: "Composer: the subagent chip's tooltip"))
            .accessibilityLabel(Text("About the subagent \(task), remove", comment: "VoiceOver: the composer's chip naming the subagent in the lane"))
            .accessibilityIdentifier("composer.subagent")
        }
    }
}
