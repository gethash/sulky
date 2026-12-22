import Foundation

/// A stretch of consecutive tool calls folded into one node of the spine
/// (Transcript README, “Command runs”; board 305): “Ran 4 commands · read
/// 3 files · 12 s · 1 failed”. It holds what the head says and which of
/// the stretch's entries stay rows under it; the words are the app's.
public struct CommandRun: Equatable, Sendable {
    /// What the person's choice is kept by: the first call's id (the
    /// seq's name for an entry without one), so a call being read never
    /// moves while the run grows below it.
    public var key: String
    /// Every entry of the stretch, in the log's order.
    public var all: [Int]
    /// The entries the closed head hides: a search hit in one opens it.
    public var hidden: [Int]
    /// What the head hides, by kind of call.
    public var counts: [ToolCategory: Int]
    /// The stretch's failed calls; they stay rows under the head and are
    /// not counted twice.
    public var failed: Int
    /// Unix ms: when the first hidden call began to run and when the last
    /// one ended; nil when the log has no time for them.
    public var startMs: Int?
    public var endMs: Int?
    /// The turn still runs and this stretch is its newest: the clock runs
    /// to now.
    public var live: Bool

    public init(key: String, all: [Int], hidden: [Int], counts: [ToolCategory: Int], failed: Int,
                startMs: Int? = nil, endMs: Int? = nil, live: Bool = false) {
        self.key = key
        self.all = all
        self.hidden = hidden
        self.counts = counts
        self.failed = failed
        self.startMs = startMs
        self.endMs = endMs
        self.live = live
    }

    /// The head's parts in its order: commands, reads, searches, fetches,
    /// other tools (a subagent, which a run never holds, counts there).
    public var parts: [(category: ToolCategory, count: Int)] {
        let other = (counts[.other] ?? 0) + (counts[.subagent] ?? 0)
        var out: [(ToolCategory, Int)] = []
        for c in [ToolCategory.command, .read, .search, .fetch] {
            if let n = counts[c], n > 0 { out.append((c, n)) }
        }
        if other > 0 { out.append((.other, other)) }
        return out
    }

    /// The head's clock in ms: from the first hidden call's start to the
    /// last one's end, to `now` (unix ms) while it runs; nil when unknown.
    public func clock(now: Int) -> Int? {
        guard let startMs else { return nil }
        let end = live ? now : endMs
        return end.map { max(0, $0 - startMs) }
    }
}

/// What one tool block becomes: calls that stay rows, or a stretch that
/// folds.
public enum CommandSegment: Equatable, Sendable {
    case rows([Entry])
    /// `calls`: the whole stretch as rows (the open head); `kept`: those
    /// that stay under the closed head.
    case run(CommandRun, calls: [Entry], kept: [Entry])
}

/// Groups a block of tool entries into rows and folds (Transcript README,
/// board 305). A stretch is 3 or more consecutive calls that are not
/// edits; an edit ends one and keeps its own row. Under the head stay what
/// the turn fold never folds away (`TurnSummary`: a failure, a permission
/// that waits) with the decisions on those, and while the turn runs the
/// call in flight and the newest one.
public enum CommandRuns {
    public static let minCalls = 3

    /// `entries`: one block's tool entries (tool_call, tool_failed,
    /// permission, decision) in order. `live`: the turn still runs and the
    /// block is its newest, so its last call stays visible.
    public static func segments(_ entries: [Entry], live: Bool = false) -> [CommandSegment] {
        var out: [CommandSegment] = []
        var rows: [Entry] = []
        var stretch: [Entry] = []
        func flushRows() {
            if !rows.isEmpty { out.append(.rows(rows)) }
            rows = []
        }
        func flushStretch(last: Bool) {
            defer { stretch = [] }
            guard !stretch.isEmpty else { return }
            if let run = fold(stretch, live: live && last) {
                flushRows()
                out.append(.run(run.run, calls: stretch, kept: run.kept))
            } else {
                rows += stretch
            }
        }
        for e in entries {
            if ToolCategory(toolKind: e.toolKind) == .edit {
                flushStretch(last: false)
                rows.append(e)
            } else {
                stretch.append(e)
            }
        }
        flushStretch(last: true)
        flushRows()
        return out
    }

    /// The fold of one stretch of non-edit entries; nil: it stays rows (too
    /// few calls, or nothing it could hide).
    static func fold(_ stretch: [Entry], live: Bool) -> (run: CommandRun, kept: [Entry])? {
        let calls = stretch.filter { $0.kind == "tool_call" }
        let callIDs = Set(calls.lazy.map(\.toolCallId).filter { !$0.isEmpty })
        // A failure line whose call row is gone, and a request whose call
        // is not in the stretch, are calls of their own.
        let lone = stretch.filter {
            ($0.kind == "tool_failed" || $0.kind == "permission") && ($0.toolCallId.isEmpty || !callIDs.contains($0.toolCallId))
        }
        guard calls.count + lone.count >= minCalls else { return nil }

        let failedSeqs = Set(TurnSummary.failures(in: stretch))
        let waiting = Set(TurnSummary.unanswered(stretch))
        var keptSeqs = failedSeqs.union(waiting)
        if live {
            // The call in flight, and the newest one.
            for c in calls where ["pending", "in_progress"].contains(c.toolStatus) { keptSeqs.insert(c.seq) }
            if let newest = stretch.last(where: { $0.kind == "tool_call" || $0.kind == "tool_failed" }) { keptSeqs.insert(newest.seq) }
        }
        // The decisions and failure lines of a call that stays.
        let keptCalls = Set(stretch.lazy.filter { keptSeqs.contains($0.seq) }.map(\.toolCallId).filter { !$0.isEmpty })
        for e in stretch where e.kind == "decision" || e.kind == "tool_failed" {
            if keptCalls.contains(e.toolCallId) { keptSeqs.insert(e.seq) }
        }
        let kept = stretch.filter { keptSeqs.contains($0.seq) }
        let hiddenEntries = stretch.filter { !keptSeqs.contains($0.seq) }
        let hiddenCalls = hiddenEntries.filter { $0.kind == "tool_call" }
        guard !hiddenCalls.isEmpty else { return nil }

        var counts: [ToolCategory: Int] = [:]
        for c in hiddenCalls { counts[ToolCategory(toolKind: c.toolKind), default: 0] += 1 }
        let first = hiddenCalls[0], last = hiddenCalls[hiddenCalls.count - 1]
        let start = first.startedTs > 0 ? first.startedTs : first.ts
        let end: Int? = {
            if last.endedTs > 0 { return last.endedTs }
            // No end of its own: when the next entry began.
            if let i = stretch.firstIndex(where: { $0.seq == last.seq }), i + 1 < stretch.count { return stretch[i + 1].ts }
            return last.ts
        }()
        let failedCalls = stretch.filter { failedSeqs.contains($0.seq) && ($0.kind == "tool_call" || $0.kind == "tool_failed") }.count
        let firstCall = calls.first ?? stretch[0]
        let run = CommandRun(key: key(of: firstCall), all: stretch.map(\.seq), hidden: hiddenEntries.map(\.seq), counts: counts,
                             failed: failedCalls, startMs: start > 0 ? start : nil, endMs: end, live: live)
        return (run, kept)
    }

    /// A run is kept by its first call.
    public static func key(of e: Entry) -> String {
        e.toolCallId.isEmpty ? "seq:\(e.seq)" : e.toolCallId
    }
}

/// What a command's facts line says (Transcript README, “The IN/OUT card”;
/// board 306): “exit 2 · 4.2 s · in web/”. Each fact the log does not
/// know is left out; the words and the number format are the app's.
public struct CommandFacts: Equatable, Sendable {
    /// Only when not 0: a success says its time only. A harness that
    /// reports a non-zero exit on a call it says completed (grep's 1) gets
    /// it here too: the facts say it, the row does not call it failed.
    public var exit: Int?
    /// From when the call began to run to its end.
    public var span: Span?
    /// The folder, ending in a slash (“web/”); nil at the workspace root.
    public var folder: String?

    /// A duration for display: tenths under 10 s, whole seconds under a
    /// minute, then minutes and seconds.
    public enum Span: Equatable, Sendable {
        case tenths(Double)
        case seconds(Int)
        case minutes(Int, Int)

        public init(ms: Int) {
            let ms = max(0, ms)
            if ms < 10_000 {
                // 9 950 ms rounds to “10.0”: that is 10 s.
                let t = (Double(ms) / 100).rounded() / 10
                self = t >= 10 ? .seconds(10) : .tenths(t)
            } else {
                let s = Int((Double(ms) / 1000).rounded())
                self = s < 60 ? .seconds(s) : .minutes(s / 60, s % 60)
            }
        }

        /// A head's clock (“12 s”, “1m 12s”): whole seconds, never tenths.
        public init(wholeSecondsOf ms: Int) {
            let s = Int((Double(max(0, ms)) / 1000).rounded())
            self = s < 60 ? .seconds(s) : .minutes(s / 60, s % 60)
        }

        /// Whole seconds, for VoiceOver's “12 seconds”.
        public var totalSeconds: Int {
            switch self {
            case .tenths(let t): Int(t.rounded())
            case .seconds(let s): s
            case .minutes(let m, let s): m * 60 + s
            }
        }
    }

    public init(exit: Int? = nil, span: Span? = nil, folder: String? = nil) {
        self.exit = exit
        self.span = span
        self.folder = folder
    }

    public init(_ e: Entry) {
        if let code = e.exitCode, code != 0 { exit = code }
        if e.startedTs > 0, e.endedTs >= e.startedTs { span = Span(ms: e.endedTs - e.startedTs) }
        let dir = e.cwd.trimmingCharacters(in: .whitespaces)
        if !dir.isEmpty, dir != ".", dir != "./" { folder = dir.hasSuffix("/") ? dir : dir + "/" }
    }

    /// Nothing known: the card has no facts line.
    public var isEmpty: Bool { exit == nil && span == nil && folder == nil }
}

/// What the IN section of a command's card shows, and whether the row has
/// something to open (board 306, decision 4).
public enum CommandInput {
    /// The whole command: `Entry.command` when the daemon has it, else the
    /// title without its leading verb (“Run npm test” → “npm test”).
    public static func command(_ e: Entry) -> String {
        if !e.command.isEmpty { return e.command }
        let first = e.text.components(separatedBy: "\n").first ?? e.text
        let title = first.trimmingCharacters(in: .whitespacesAndNewlines)
        for verb in ["Run ", "Ran ", "Running "] where title.hasPrefix(verb) { return String(title.dropFirst(verb.count)) }
        return title
    }

    /// About how many characters the row shows of a command before its
    /// width cuts it in the middle.
    public static let rowChars = 80

    /// An execute row has a chevron when there is more to show: output, a
    /// command the row cannot show whole (several lines, or longer than
    /// the row), or a failure.
    public static func hasMore(_ e: Entry, hasOutput: Bool, failed: Bool) -> Bool {
        let command = command(e)
        return hasOutput || failed || command.contains("\n") || command.count > rowChars
    }
}
