import Foundation

/// A finished step of the running turn as one row (StepTrail, “A finished
/// step folds in the running turn”; board 307): the step's calls in the
/// Worked fold's words, “1 edit +4 −1 · 1 command · 1 subagent · 1m 4s ·
/// 1 failed”. It stands under the message or thought that heads the step;
/// what never folds stays as rows under it.
public struct StepFold: Equatable, Sendable {
    /// The person's choice is kept by it (`key(run:head:)`).
    public let key: String
    /// The seq the step is known by: its head's, or its first entry's for
    /// the calls before the turn's first words.
    public let head: Int
    /// The step's calls by kind, failed ones included (the row counts
    /// them, then says how many failed); a running subagent is not
    /// counted, it stays a row.
    public let counts: [ToolCategory: Int]
    /// The edits' +/−, from their titles.
    public let added: Int
    public let deleted: Int
    public let failed: Int
    /// Unix ms: when its first call began and when the next message or
    /// thought came; nil when the log has no time for them.
    public let startMs: Int?
    public let endMs: Int?
    public let open: Bool
    /// The entries the closed row hides: a search hit in one opens it.
    public let hidden: [Int]

    public init(key: String, head: Int, counts: [ToolCategory: Int], added: Int = 0, deleted: Int = 0, failed: Int = 0,
                startMs: Int? = nil, endMs: Int? = nil, open: Bool = false, hidden: [Int] = []) {
        self.key = key
        self.head = head
        self.counts = counts
        self.added = added
        self.deleted = deleted
        self.failed = failed
        self.startMs = startMs
        self.endMs = endMs
        self.open = open
        self.hidden = hidden
    }

    /// The counts as a `TurnSummary` without a time, so the row reuses the
    /// Worked fold's words and order.
    public var summary: TurnSummary {
        TurnSummary(counts: counts, added: added, deleted: deleted)
    }

    /// How long the step worked, in ms; nil when unknown.
    public var clockMs: Int? {
        guard let startMs, let endMs else { return nil }
        return max(0, endMs - startMs)
    }

    /// A step by its head's seq; an earlier run's with its session first,
    /// since seqs are per log.
    public static func key(run: String = "", head: Int) -> String {
        run.isEmpty ? "step:\(head)" : "step:\(run)/\(head)"
    }
}

/// Steps in the running turn (StepTrail; board 307). A step is a message
/// or a thought and the calls after it, up to the next message or thought;
/// the calls before the turn's first words are a step without a head.
/// When the next message or thought arrives, a finished step with 2 or
/// more calls folds into one row under its head. The newest step stays
/// open. A failed call, a permission that waits, a running subagent and an
/// approval decision never fold; nor do errors and plan rows. Command runs
/// fold inside an open step as before (`TranscriptBlock.grouped`, after
/// this). Once the turn ends the Worked fold takes over.
public enum Steps {
    /// A step with fewer calls stays as it is: one row for one row saves
    /// nothing.
    public static let minCalls = 2

    /// What the person decided about steps, and how a step is told.
    public struct State: Sendable {
        public var open: [String: Bool] = [:]
        public var run = ""
        /// ⌥⌘O: every step is open unless the person closed it.
        public var keepOpen = false
        /// The session's subagents (`session.subagents`), which say a
        /// subagent ended before the transcript does.
        public var info: [String: Subagent] = [:]

        public init(open: [String: Bool] = [:], run: String = "", keepOpen: Bool = false, info: [String: Subagent] = [:]) {
            self.open = open
            self.run = run
            self.keepOpen = keepOpen
            self.info = info
        }
    }

    /// A message or a thought: it starts a step.
    public static func isHead(_ b: TranscriptBlock) -> Bool {
        switch b {
        case .message, .thought: true
        default: false
        }
    }

    /// A block that holds calls (or stands for them): what makes a message
    /// before it interim and what a step folds.
    public static func isCall(_ b: TranscriptBlock) -> Bool {
        switch b {
        case .tools, .kept, .run, .subagent, .step: true
        default: false
        }
    }

    /// The running turn's spine with its finished steps folded. The spine
    /// holds no turn end; command runs are not grouped yet.
    public static func folded(_ spine: ArraySlice<TranscriptBlock>, _ state: State) -> [TranscriptBlock] {
        var segments: [(head: TranscriptBlock?, body: [TranscriptBlock])] = []
        for b in spine {
            if isHead(b) {
                segments.append((b, []))
            } else if segments.isEmpty {
                segments.append((nil, [b]))
            } else {
                segments[segments.count - 1].body.append(b)
            }
        }
        guard segments.count > 1 else { return Array(spine) }
        var out: [TranscriptBlock] = []
        out.reserveCapacity(spine.count)
        for (k, seg) in segments.enumerated() {
            if let head = seg.head { out.append(head) }
            // The newest step stays open: what runs now is always in view.
            guard k < segments.count - 1,
                  let fold = fold(seg.head, seg.body, next: segments[k + 1].head, state) else {
                out += seg.body
                continue
            }
            out.append(.step(fold.row))
            out += fold.row.open ? seg.body : fold.stays
        }
        return out
    }

    /// One finished step as its row and what stays under it; nil: it stays
    /// as it is (fewer than `minCalls` calls, or nothing it could hide).
    static func fold(_ head: TranscriptBlock?, _ body: [TranscriptBlock], next: TranscriptBlock?,
                     _ state: State) -> (row: StepFold, stays: [TranscriptBlock])? {
        var tools: [Entry] = []
        var spawns: [(spawn: Entry, running: Bool)] = []
        for b in body {
            switch b {
            case .tools(let es, _), .kept(let es, _): tools += es
            case .subagent(let spawn, _, let ended, _):
                spawns.append((spawn, !TranscriptBlock.ended(spawn, ended, state.info)))
            default: break
            }
        }
        let callRows = tools.filter { $0.kind == "tool_call" }
        let callIDs = Set(callRows.lazy.map(\.toolCallId).filter { !$0.isEmpty })
        // A failure line whose call row is gone, and a request whose call is
        // not in the step, are calls of their own.
        let lone = tools.filter {
            ($0.kind == "tool_failed" || $0.kind == "permission") && ($0.toolCallId.isEmpty || !callIDs.contains($0.toolCallId))
        }
        guard callRows.count + lone.count + spawns.count >= minCalls else { return nil }

        let failedSeqs = Set(TurnSummary.failures(in: tools))
        var keptSeqs = failedSeqs.union(TurnSummary.unanswered(tools))
        for e in tools where e.kind == "decision" && keepsDecision(e) { keptSeqs.insert(e.seq) }
        // The decisions and failure lines of a call that stays. A kept
        // decision names its command itself; its call may fold.
        let keptCalls = Set(tools.lazy.filter { keptSeqs.contains($0.seq) }.map(\.toolCallId).filter { !$0.isEmpty })
        for e in tools where keptCalls.contains(e.toolCallId) && ["decision", "tool_failed"].contains(e.kind) { keptSeqs.insert(e.seq) }

        let hiddenTools = tools.filter { !keptSeqs.contains($0.seq) }
        let hiddenSpawns = spawns.filter { !$0.running }
        guard hiddenTools.contains(where: { $0.kind == "tool_call" || $0.kind == "tool_failed" }) || !hiddenSpawns.isEmpty else { return nil }

        var counts: [ToolCategory: Int] = [:]
        var added = 0, deleted = 0
        for e in callRows + lone where e.kind != "permission" || !keptSeqs.contains(e.seq) {
            let category = ToolCategory(toolKind: e.toolKind)
            counts[category, default: 0] += 1
            if category == .edit, e.kind == "tool_call" {
                let c = ToolCounts.split(e.text.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? "")
                added += c.added ?? 0
                deleted += c.deleted ?? 0
            }
        }
        if !hiddenSpawns.isEmpty { counts[.subagent, default: 0] += hiddenSpawns.count }
        let failed = tools.filter { failedSeqs.contains($0.seq) && ($0.kind == "tool_call" || $0.kind == "tool_failed") }.count

        // The step worked from its first call's start until the next
        // message or thought came.
        let firstCall = (callRows + lone + spawns.map(\.spawn)).min { $0.seq < $1.seq }
        let start = firstCall.map { $0.startedTs > 0 ? $0.startedTs : $0.ts } ?? 0
        let nextTs = next.flatMap { b -> Int? in
            switch b {
            case .message(let e, _), .thought(let e, _): e.ts
            default: nil
            }
        } ?? 0
        let lastEnd = (tools + spawns.map(\.spawn)).map { max($0.endedTs, $0.ts) }.max() ?? 0
        let end = nextTs > 0 ? nextTs : lastEnd

        var stays: [TranscriptBlock] = []
        var hidden: [Int] = []
        for b in body {
            switch b {
            case .tools(let es, _), .kept(let es, _):
                let k = es.filter { keptSeqs.contains($0.seq) }
                hidden += es.lazy.filter { !keptSeqs.contains($0.seq) }.map(\.seq)
                if !k.isEmpty { stays.append(.kept(k, trail: .none)) }
            case .subagent(let spawn, _, let ended, _):
                if TranscriptBlock.ended(spawn, ended, state.info) { hidden += b.seqs } else { stays.append(b) }
            default:
                // An error, a plan row: never folded away.
                stays.append(b)
            }
        }
        let headSeq: Int = {
            switch head {
            case .message(let e, _)?, .thought(let e, _)?: return e.seq
            default: return body.lazy.flatMap(\.seqs).first ?? 0
            }
        }()
        let key = StepFold.key(run: state.run, head: headSeq)
        let row = StepFold(key: key, head: headSeq, counts: counts, added: added, deleted: deleted, failed: failed,
                           startMs: start > 0 ? start : nil, endMs: start > 0 && end >= start ? end : nil,
                           open: state.open[key] ?? state.keepOpen, hidden: hidden)
        return (row, stays)
    }

    /// An approval decision stays a row: the person's answer, and any
    /// denial. A rule's or the harness's own reviewer's allow is routine
    /// and folds with its call.
    static func keepsDecision(_ e: Entry) -> Bool {
        let kind = e.text.range(of: ": ").map { String(e.text[..<$0.lowerBound]) } ?? ""
        let allowed = kind == Decision.allowOnce || kind == Decision.allowAlways
        return !(allowed && (e.decidedBy == "policy" || e.decidedBy == "reviewer"))
    }
}
