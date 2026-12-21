import Foundation

/// The counts at the end of a tool call's title: “Edit src/cart/tax.ts
/// +12 −3” → “Edit src/cart/tax.ts”, 12, 3. A minus may be “-” or “−”.
public enum ToolCounts {
    public static func split(_ s: String) -> (rest: String, added: Int?, deleted: Int?) {
        var words = s.split(separator: " ", omittingEmptySubsequences: false)
        var added: Int?, deleted: Int?
        while let last = words.last, last.count > 1, let f = last.first, "+-−".contains(f),
              last.dropFirst().allSatisfy({ $0.isASCII && $0.isNumber }), let n = Int(last.dropFirst()) {
            if f == "+" { added = n } else { deleted = n }
            words.removeLast()
        }
        return (words.joined(separator: " "), added, deleted)
    }
}

/// What a folded turn counts a call as (StepTrail: “4 reads · 2 edits
/// +18 −4 · 2 commands”), in the order the fold names them.
public enum ToolCategory: Int, CaseIterable, Comparable, Sendable {
    case read, search, edit, command, fetch, subagent, other

    /// By the call's ACP kind; a delete or a move changes files as an
    /// edit does.
    public init(toolKind: String) {
        switch toolKind {
        case "read": self = .read
        case "search": self = .search
        case "edit", "delete", "move": self = .edit
        case "execute": self = .command
        case "fetch": self = .fetch
        default: self = .other
        }
    }

    public static func < (a: Self, b: Self) -> Bool { a.rawValue < b.rawValue }
}

/// One finished turn as its fold shows it (StepTrail): how long it
/// worked, what it did by kind with the edits' +/−, and what is never
/// folded away – a failure, a permission that waits, a subagent still
/// running – and the last answer, which stays open under the fold.
///
/// The input is one turn's entries in the log's order: its prompt (when
/// there is one), everything up to its turn end. Entries inside a
/// subagent's branch count as the subagent, not one by one. Thoughts
/// fold but are not counted; nothing that stays visible is counted.
public struct TurnSummary: Equatable, Sendable {
    /// From the prompt (else the first entry) to the turn end; nil
    /// without a turn end.
    public var seconds: Int?
    /// Folded calls by what they are; kinds without a call are absent.
    public var counts: [ToolCategory: Int] = [:]
    /// The folded edits' +/−, summed from their titles.
    public var added = 0
    public var deleted = 0
    /// Failures: a failed call's line, an error; a call marked failed only
    /// when no failure line of its own follows (sulky's tools).
    public var failed: [Int] = []
    /// The last permission no decision answered.
    public var waiting: Int?
    /// Subagents still running or waiting, by their spawn's seq.
    public var running: [Int] = []
    /// The last of the agent's messages: it stays open below the fold.
    public var lastMessage: Int?

    /// What stays on the spine while the turn is folded.
    public var kept: Set<Int> {
        var s = Set(failed + running)
        if let waiting { s.insert(waiting) }
        if let lastMessage { s.insert(lastMessage) }
        return s
    }

    /// Nothing to fold: no call that the fold would count.
    public var isEmpty: Bool { counts.isEmpty }

    /// The counts in the fold's order.
    public var parts: [(category: ToolCategory, count: Int)] {
        counts.sorted { $0.key < $1.key }.map { ($0.key, $0.value) }
    }

    public init(seconds: Int? = nil, counts: [ToolCategory: Int] = [:], added: Int = 0, deleted: Int = 0, failed: [Int] = [],
                waiting: Int? = nil, running: [Int] = [], lastMessage: Int? = nil) {
        self.seconds = seconds
        self.counts = counts
        self.added = added
        self.deleted = deleted
        self.failed = failed
        self.waiting = waiting
        self.running = running
        self.lastMessage = lastMessage
    }

    /// `isRunning`: whether a subagent still works; the app passes what
    /// `session.subagents` knows, which moves before the transcript does.
    public init(_ entries: [Entry], isRunning: (Entry) -> Bool = TurnSummary.isRunning) {
        let spawns = Set(entries.lazy.filter { $0.kind == "subagent" && !$0.toolCallId.isEmpty }.map(\.toolCallId))
        // The turn's own entries: a subagent's calls are its branch's.
        let own = entries.filter { $0.parent.isEmpty || !spawns.contains($0.parent) }
        if let end = own.last(where: { $0.kind == "turn_end" }) {
            let start = own.first { $0.kind == "prompt" } ?? own.first
            seconds = start.map { max(0, (end.ts - $0.ts) / 1000) }
        }
        lastMessage = own.last { $0.kind == "message" }?.seq
        waiting = Self.unanswered(own).last
        failed = Self.failures(in: own)
        let failedSet = Set(failed)
        for e in own {
            switch e.kind {
            case "tool_call":
                if failedSet.contains(e.seq) { continue }
                let category = ToolCategory(toolKind: e.toolKind)
                counts[category, default: 0] += 1
                if category == .edit {
                    let c = ToolCounts.split(e.text.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? "")
                    added += c.added ?? 0
                    deleted += c.deleted ?? 0
                }
            case "subagent":
                if isRunning(e) {
                    running.append(e.seq)
                } else {
                    counts[.subagent, default: 0] += 1
                }
            default:
                break
            }
        }
    }

    /// What never folds away as a failure, in order: a failure line, an
    /// error; a call marked failed only when no failure line of its own
    /// follows (sulky's tools). A command run keeps the same.
    public static func failures(in entries: [Entry]) -> [Int] {
        let lines = Set(entries.lazy.filter { $0.kind == "tool_failed" && !$0.toolCallId.isEmpty }.map(\.toolCallId))
        var out: [Int] = []
        for e in entries {
            switch e.kind {
            case "tool_failed", "error": out.append(e.seq)
            case "tool_call" where e.toolStatus == "failed" && (e.toolCallId.isEmpty || !lines.contains(e.toolCallId)): out.append(e.seq)
            default: break
            }
        }
        return out
    }

    /// A subagent works on while the daemon says it runs or waits.
    public static func isRunning(_ spawn: Entry) -> Bool {
        spawn.agentStatus == SubagentStatus.running || spawn.agentStatus == SubagentStatus.waits
    }

    /// The permissions no decision answered, in order. A decision names
    /// its request (`<session>:<seq>`); one without a name answers the
    /// earliest open request before it, unless the harness's own reviewer
    /// made it (`decidedBy` "reviewer"): that one answers none of sulky's.
    public static func unanswered(_ entries: [Entry]) -> [Int] {
        var open: [Int] = []
        for e in entries {
            switch e.kind {
            case "permission": open.append(e.seq)
            case "decision" where e.decidedBy == "reviewer": break
            case "decision":
                if let colon = e.approval.lastIndex(of: ":"), let seq = Int(e.approval[e.approval.index(after: colon)...]) {
                    open.removeAll { $0 == seq }
                } else if !open.isEmpty {
                    open.removeFirst()
                }
            default: break
            }
        }
        return open
    }
}
