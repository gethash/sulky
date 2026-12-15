import Foundation

/// Reading an agent's plan in its own window (the Plan window, the plan
/// line, Read Plan in the card, the row's menu and the peek): which plan a
/// session has to read, what its title and length are, what the foot of the
/// window offers and when the open plan is stale. Pure: the words and the
/// drawing stay in the app.
public enum PlanReader {
    // MARK: The plan

    /// A markdown plan's title (its first heading, else its first line,
    /// without the marks) and the lines after it.
    public struct Outline: Equatable, Sendable {
        public var title: String
        public var rest: [String]

        public init(title: String = "", rest: [String] = []) {
            self.title = title
            self.rest = rest
        }

        /// The lines after the title: what “21 lines” counts.
        public var lineCount: Int { rest.count }
    }

    public static func outline(_ md: String) -> Outline {
        var lines = md.components(separatedBy: "\n")
        while let f = lines.first, f.trimmingCharacters(in: .whitespaces).isEmpty { lines.removeFirst() }
        guard !lines.isEmpty else { return Outline(title: "", rest: []) }
        let i = lines.firstIndex { $0.hasPrefix("#") } ?? 0
        let title = heading(lines[i]) ?? lines[i].trimmingCharacters(in: .whitespaces)
        var rest = Array(lines[(i + 1)...])
        if i > 0 { rest = Array(lines[..<i]) + rest }
        while let f = rest.first, f.trimmingCharacters(in: .whitespaces).isEmpty { rest.removeFirst() }
        while let l = rest.last, l.trimmingCharacters(in: .whitespaces).isEmpty { rest.removeLast() }
        return Outline(title: title, rest: rest)
    }

    /// A Markdown heading's text (“## Steps” → “Steps”); nil for other lines.
    public static func heading(_ line: String) -> String? {
        let t = line.trimmingCharacters(in: .whitespaces)
        let marks = t.prefix { $0 == "#" }
        guard !marks.isEmpty, marks.count <= 6, t.dropFirst(marks.count).first == " " else { return nil }
        return t.dropFirst(marks.count).trimmingCharacters(in: .whitespaces)
    }

    /// The plan a session has to read: the daemon's last plan, else (an
    /// older daemon) the markdown plan of a turn that runs or waits. nil:
    /// nothing to read, as with OpenCode.
    public static func plan(of s: Session) -> LastPlan? {
        if let p = s.lastPlan, hasText(p.markdown) { return p }
        guard hasText(s.planMarkdown) else { return nil }
        return LastPlan(markdown: s.planMarkdown, path: "", at: s.stateSince, turn: 0, decided: nil)
    }

    static func hasText(_ s: String) -> Bool { !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    /// The plan the open window shows is old once another plan (a different
    /// text, not older) replaced it; the window never swaps by itself.
    public static func isStale(shown: LastPlan, current: LastPlan?) -> Bool {
        guard let current else { return false }
        return current.markdown != shown.markdown && current.at >= shown.at
    }

    /// The plan on screen as the board knows it now: a window keeps the
    /// text it showed, but the same text's decision and file arrive later
    /// (the person answers while the window is open). Another text is not
    /// the same plan: the snapshot stays and the window says it is stale.
    public static func refreshed(shown: LastPlan, current: LastPlan?) -> LastPlan {
        guard let current, current.markdown == shown.markdown else { return shown }
        return current
    }

    /// The turn's number (1-based) among the session's finished turns, from
    /// their start sequences; a turn that has not ended yet comes next.
    /// nil without the plan's turn or the turns.
    public static func turnNumber(planTurn: Int, finished startSeqs: [Int]) -> Int? {
        guard planTurn > 0, !startSeqs.isEmpty else { return nil }
        if let i = startSeqs.firstIndex(of: planTurn) { return i + 1 }
        return planTurn > (startSeqs.max() ?? 0) ? startSeqs.count + 1 : nil
    }

    // MARK: The header chip and the transcript row

    /// What the Plan chip says about the session's plan: how it stands.
    public enum Chip: Equatable, Sendable {
        /// Its Approve Plan card is open.
        case toApprove
        case approved(at: Int)
        case sentBack(at: Int)
        /// The request ended without an option.
        case closed(at: Int)
        /// No decision to speak of (a harness that asks nothing, a plan
        /// nobody was asked about): when it was written.
        case written(at: Int)
    }

    /// `approvalOpen`: the session has an open `switch_mode` approval, the
    /// Approve Plan card.
    public static func chip(for plan: LastPlan, approvalOpen: Bool) -> Chip {
        if approvalOpen, plan.decided == nil { return .toApprove }
        guard let d = plan.decided else { return .written(at: plan.at) }
        switch outcome(of: d) {
        case .approved: return .approved(at: d.at)
        case .sentBack: return .sentBack(at: d.at)
        case .closed: return .closed(at: d.at)
        }
    }

    /// Where the plan's row stands in a transcript.
    public enum Placement: Equatable, Sendable {
        /// At the end of the turn that wrote it: before the turn end with
        /// this seq.
        case beforeTurnEnd(Int)
        /// The turn has not ended (or its start is unknown): the end of the
        /// transcript, under the work so far.
        case atEnd
        /// The turn is above what is loaded, or nothing is loaded: no row
        /// until it is.
        case notLoaded
    }

    /// The plan's row among the transcript's entries. `turn` is
    /// `LastPlan.turn`, the seq the turn started at (0: unknown, an older
    /// daemon); the turn's end is the first turn end after it. `complete`:
    /// the entries reach back to the start of the run.
    public static func placement(turn: Int, entries: [Entry], complete: Bool) -> Placement {
        guard let first = entries.first else { return .notLoaded }
        if turn <= 0 { return .atEnd }
        if turn < first.seq, !complete { return .notLoaded }
        if let end = entries.first(where: { $0.kind == "turn_end" && $0.parent.isEmpty && $0.seq > turn }) {
            return .beforeTurnEnd(end.seq)
        }
        return .atEnd
    }

    // MARK: Plan entries in the transcript

    /// The transcript's plan entries (`kind` "plan": the plan's Markdown at
    /// the seq where it arrived, one per turn) of the agent itself, with
    /// text, in seq order.
    public static func planEntries(in entries: [Entry]) -> [Entry] {
        entries.filter { $0.kind == "plan" && $0.parent.isEmpty && hasText($0.text) }
    }

    /// The seq of the plan entry that is the session's last plan: the newest
    /// whose text is the last plan's Markdown. Only that row has an outcome
    /// and Read Plan (the Plan window reads the last plan). nil: no plan
    /// entry says it (an older daemon, or the entry is not loaded): the
    /// caller places `LastPlan` itself with `placement`.
    public static func lastEntrySeq(in entries: [Entry], last: LastPlan?) -> Int? {
        guard let last else { return nil }
        let want = last.markdown.trimmingCharacters(in: .whitespacesAndNewlines)
        return planEntries(in: entries).last { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == want }?.seq
    }

    // MARK: The foot

    /// How an approval's decision reads.
    public enum Outcome: Equatable, Sendable {
        case approved, sentBack
        /// Closed without an option (the request ended, the agent went on).
        case closed
    }

    public static func outcome(of d: PlanDecision) -> Outcome {
        switch d.kind {
        case "allow_once", "allow_always": .approved
        case "reject_once", "reject_always": .sentBack
        default: .closed
        }
    }

    /// What the window's foot is.
    public enum Foot: Equatable, Sendable {
        /// The plan's approval is open: its options, answerable here.
        case deciding
        /// Read-only: how the approval ended and when (unix ms).
        case decided(Outcome, name: String, at: Int)
        /// A harness that asks nothing: the agent waits for your reply.
        case waitsForReply
        /// Nothing to answer: an older plan, or a plan no one asked about.
        case none
    }

    /// The foot of the window for the plan it shows. `current` says the plan
    /// is the session's newest: an older one is never decidable. A harness
    /// without approval requests (Antigravity) waits for a reply instead.
    public static func foot(harness: String, plan: LastPlan, current: Bool, approvalOpen: Bool) -> Foot {
        if current, approvalOpen, plan.decided == nil { return .deciding }
        if let d = plan.decided { return .decided(outcome(of: d), name: d.name, at: d.at) }
        if current, harness == "antigravity" { return .waitsForReply }
        return .none
    }

    // MARK: The options

    /// One option of the foot: the allows (the agent's first is the
    /// default), then the rejects, as the Approve Plan card lists them.
    public struct OptionRow: Equatable, Sendable {
        public var option: ApprovalOption
        /// “↩” on the default, “2” to “4” on the next ones; nil past four.
        public var key: String?
        public var isDefault: Bool
    }

    public static func order(_ choices: [ApprovalOption]) -> [ApprovalOption] {
        choices.filter { !$0.kind.hasPrefix("reject") } + choices.filter { $0.kind.hasPrefix("reject") }
    }

    public static func rows(_ choices: [ApprovalOption]) -> [OptionRow] {
        order(choices).enumerated().map { i, o in
            OptionRow(option: o, key: i == 0 ? "↩" : (i < 4 ? "\(i + 1)" : nil), isDefault: i == 0)
        }
    }

    /// What answering an Approve Plan option does to approvals.
    public enum Consequence: Equatable, Sendable {
        case staysInPlan
        case approvalsStayOn
        /// `confirms`: the project asks (approvals = "ask"), so the daemon
        /// wants a confirmation first.
        case approvalsOff(confirms: Bool)
    }

    /// Judged by the option's kind, as the daemon judges it: an
    /// `allow_always` answer to a plan switches to a mode that does not
    /// ask. Option ids (Claude's `exit-plan-auto`, Codex's `implement_plan`)
    /// are never mode names.
    public static func consequence(kind: String, guarded: Bool) -> Consequence {
        if kind.hasPrefix("reject") { return .staysInPlan }
        if kind == "allow_always" { return .approvalsOff(confirms: guarded) }
        return .approvalsStayOn
    }

    /// The option Send Back with Reason… rejects with: the first
    /// `reject_once`, else the first reject; nil when the agent offers none.
    public static func sendBackOption(_ choices: [ApprovalOption]) -> ApprovalOption? {
        choices.first { $0.kind == "reject_once" } ?? choices.first { $0.kind.hasPrefix("reject") }
    }

    /// The options the peek answers in place: the default and the first
    /// reject (Keep Planning), never the two that turn approvals off.
    public static func peekOptions(_ choices: [ApprovalOption]) -> (accept: ApprovalOption, reject: ApprovalOption?)? {
        guard let accept = order(choices).first(where: { !$0.kind.hasPrefix("reject") }) else { return nil }
        return (accept, sendBackOption(choices))
    }
}
