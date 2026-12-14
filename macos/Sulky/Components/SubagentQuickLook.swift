import SulkyKit
import SwiftUI

extension View {
    /// Space on a subagent (a strip tile, its head on the trail): its last
    /// steps in a popover, without opening anything (SubagentQuickLook).
    /// Without an `AppModel` in the environment (the gallery's still
    /// components) nothing opens.
    func subagentQuickLook(id: String, isPresented: Binding<Bool>) -> some View {
        modifier(SubagentQuickLookModifier(id: id, isPresented: isPresented))
    }
}

struct SubagentQuickLookModifier: ViewModifier {
    @Environment(AppModel.self) private var model: AppModel?
    let id: String
    @Binding var isPresented: Bool

    func body(content: Content) -> some View {
        content.popover(isPresented: model == nil || id.isEmpty ? .constant(false) : $isPresented, arrowEdge: .top) {
            if let model {
                SubagentQuickLook(id: id) { isPresented = false }
                    .environment(model)
            }
        }
    }
}

extension AppModel {
    /// Quick Look's ↩ and ⌘↩: the subagent's lane, widened with ⌘↩.
    func openFromQuickLook(_ id: String, widened: Bool) {
        focusSubagent(id)
        if widened, !lanes.widened { toggleLaneWidened() }
    }
}

/// The live popover: the subagent as the session knows it now, its own
/// entries from the transcript the session holds and the page
/// `session.transcript {subagent}` gives when it opens. ↩ opens the lane,
/// ⌘↩ widened, Space and Esc close.
struct SubagentQuickLook: View {
    @Environment(AppModel.self) private var model
    let id: String
    let close: () -> Void
    @State private var loaded: [Entry] = []
    @State private var fetched: Subagent?
    @FocusState private var focused: Bool

    var body: some View {
        let agent = model.session.subagentsByID[id] ?? fetched ?? Subagent(id: id, status: SubagentStatus.unknown)
        let entries = QuickLookWords.merge(loaded, model.session.entries, of: id)
        let live = !SubagentTree.ended(agent.status)
        TimelineView(.periodic(from: Date(timeIntervalSinceReferenceDate: 0), by: live ? 1 : 3600)) { ctx in
            SubagentQuickLookCard(agent: agent, entries: entries, now: AppClock.fixed ?? ctx.date)
        }
        .background {
            // ⌘↩ as a key equivalent of the popover's window, before the
            // main menu's Allow Once can take it.
            Button { open(widened: true) } label: { Text(verbatim: "") }
                .keyboardShortcut(.return, modifiers: .command)
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onAppear { focused = true }
        .onKeyPress(keys: [.return, .space, .escape]) { press in
            guard press.modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return .ignored }
            if press.key == .return { open(widened: false) } else { close() }
            return .handled
        }
        .task(id: id) {
            guard let r = await model.session.subagentTranscript(id), !Task.isCancelled else { return }
            loaded = r.entries
            fetched = r.agent
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Quick Look, \(QuickLookWords.task(agent))", comment: "VoiceOver: the Quick Look popover of a subagent"))
        .accessibilityIdentifier("subagent.quicklook")
    }

    private func open(widened: Bool) {
        close()
        model.openFromQuickLook(id, widened: widened)
    }
}

/// The popover's content (440 pt): the dot, the task and how far it is;
/// the task the agent gave it; its last three calls on a trail with what
/// they returned; its newest message cut after two lines; the keys.
struct SubagentQuickLookCard: View {
    let agent: Subagent
    /// Its own entries (`Entry.subagent` is its id), oldest first.
    let entries: [Entry]
    var now: Date = AppClock.now

    static let width: CGFloat = 440

    var body: some View {
        let calls = QuickLookWords.calls(entries)
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: 6) {
                let dot = SubagentWords.dot(agent.status)
                Dot(color: dot.0, size: Layout.smallDot, hollow: dot.1)
                Text(verbatim: QuickLookWords.task(agent))
                    .font(.style(.bodyMedium))
                    .foregroundStyle(Palette.ink)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Text(verbatim: SubagentWords.headline(agent, now: now))
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .monospacedDigit()
                    .lineLimit(1)
                    .fixedSize()
                Spacer(minLength: 0)
            }
            if !agent.prompt.isEmpty {
                Text("Task: \(agent.prompt)", comment: "Subagent Quick Look: the task the agent gave the subagent")
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .lineLimit(3)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !calls.isEmpty {
                VStack(alignment: .leading, spacing: StepTrail.tight) {
                    ForEach(Array(calls.enumerated()), id: \.element.seq) { i, e in
                        HStack(spacing: 0) {
                            ToolLine(entry: e, trailBelow: i < calls.count - 1)
                                .layoutPriority(1)
                            let back = QuickLookWords.returned(e)
                            if !back.isEmpty {
                                Text(verbatim: " · " + back)
                                    .foregroundStyle(Palette.dim)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                            }
                            Spacer(minLength: 0)
                        }
                    }
                }
                .environment(\.inSubagent, true)
                .environment(\.expandToolOutput, false)
            }
            if let said = QuickLookWords.said(entries, agent: agent) {
                Text(verbatim: said)
                    .foregroundStyle(Palette.dim)
                    .lineLimit(2)
                    .truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 14) {
                Text("↩ opens in a lane", comment: "Subagent Quick Look: the keys at its foot")
                Text("⌘↩ widened", comment: "Subagent Quick Look: the keys at its foot – the lane takes the chat's width")
                Spacer(minLength: Space.s2)
                Text("space closes", comment: "Subagent Quick Look: the keys at its foot")
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
            .accessibilityElement(children: .combine)
        }
        .font(.style(.body))
        .padding(.vertical, Space.s3)
        .padding(.horizontal, 14)
        .frame(width: Self.width, alignment: .leading)
    }
}

/// Quick Look's choices, without a view (tested in `SubagentStripTests`).
enum QuickLookWords {
    /// Its task, else its type, else a word for one without.
    static func task(_ a: Subagent) -> String {
        if !a.task.isEmpty { return a.task }
        if !a.type.isEmpty { return a.type }
        return String(localized: "Subagent", comment: "Subagent without a task")
    }

    /// Its own entries from the page it loaded and the session's live
    /// tail, by seq: the tail wins where both hold one.
    static func merge(_ loaded: [Entry], _ live: [Entry], of id: String) -> [Entry] {
        var bySeq: [Int: Entry] = [:]
        for e in loaded where e.subagent == id { bySeq[e.seq] = e }
        for e in live where e.subagent == id { bySeq[e.seq] = e }
        return bySeq.values.sorted { $0.seq < $1.seq }
    }

    /// Its last `limit` calls, one per tool call: a call's later entry (its
    /// result, a decision) stands in its first one's place.
    static func calls(_ entries: [Entry], limit: Int = 3) -> [Entry] {
        var latest: [String: Entry] = [:]
        var order: [String] = []
        for e in entries where ["tool_call", "tool_failed", "permission", "decision"].contains(e.kind) {
            let key = e.toolCallId.isEmpty ? "#\(e.seq)" : e.toolCallId
            if latest[key] == nil { order.append(key) }
            latest[key] = e
        }
        return order.suffix(limit).compactMap { latest[$0] }
    }

    /// What a call returned, in a line: the first line of its output, else
    /// of what its entry holds below the title (“4 matches”).
    static func returned(_ e: Entry) -> String {
        let rest = e.output.isEmpty ? e.text.split(separator: "\n", omittingEmptySubsequences: true).dropFirst().joined(separator: "\n") : e.output
        for line in rest.split(whereSeparator: \.isNewline) {
            let t = line.trimmingCharacters(in: .whitespaces)
            if !t.isEmpty { return t }
        }
        return ""
    }

    /// Its newest message; once it ended without one, its report.
    static func said(_ entries: [Entry], agent: Subagent) -> String? {
        let last = entries.last { $0.kind == "message" }?.text.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !last.isEmpty { return last }
        let report = agent.report.trimmingCharacters(in: .whitespacesAndNewlines)
        return report.isEmpty ? nil : report
    }
}
