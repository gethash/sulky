import Foundation

/// A transcript as blocks: your prompt, the agent's words, a run of tool
/// lines, a subagent, the end of a turn. Consecutive tool calls form one
/// quiet group; a subagent's entries (`parent` = the spawn's tool call id,
/// at any depth) sit inside its branch. Every block of a turn is a node on
/// its one spine (`StepTrail`); each knows whether the spine goes on
/// before and after it (`TrailLink`). Your prompt and the daemon's own
/// lines stand between spines; a turn end is its spine's last node.
/// Equatable by its entries and spine, so a transcript's memo can tell an
/// unchanged fold from a changed one without rebuilding it.
public enum TranscriptBlock: Identifiable, Equatable, Sendable {
    case prompt(Entry)
    case message(Entry, trail: TrailLink = .none)
    case thought(Entry, trail: TrailLink = .none)
    case tools([Entry], trail: TrailLink)
    /// The calls a folded finished turn keeps (its failures, a waiting
    /// permission): a failed command's card stays a closed row there.
    case kept([Entry], trail: TrailLink)
    /// A stretch of 3 or more calls that are not edits, as one node with
    /// the rows that stay under it (`CommandRuns`).
    case run(RunBlock, trail: TrailLink = .none)
    /// `ended`: the subagent's status says it is over (done, failed,
    /// cancelled, or unknown once the run that started it ended); never
    /// because its spawn call completed (a background one completes at
    /// launch, docs/spikes/claude-code.md).
    case subagent(spawn: Entry, children: [Entry], ended: Bool, trail: TrailLink)
    case turnEnd(Entry, seconds: Int?, trail: TrailLink = .none)
    case error(Entry, trail: TrailLink = .none)
    case other(Entry)
    /// A finished turn's work in one row (`folded`): it stands first on
    /// the turn's spine.
    case fold(TurnFold, trail: TrailLink = .none)
    /// A finished step of the running turn in one row, under the message
    /// or thought that heads it (`Steps`).
    case step(StepFold, trail: TrailLink = .none)
    /// The activity line under the running turn, off its spine (`folded`
    /// adds it; the transcript draws it).
    case activity(trail: TrailLink = .none)
    /// A plan of the session, at the end of the turn that made it: the plan
    /// line with its disclosure. The session's last plan also has its
    /// outcome and Read Plan (`placingLast`).
    case plan(PlanItem, trail: TrailLink = .none)

    public var id: Int {
        switch self {
        case .prompt(let e), .message(let e, _), .thought(let e, _), .turnEnd(let e, _, _), .error(let e, _), .other(let e): e.seq
        case .tools(let es, _), .kept(let es, _): es.first?.seq ?? 0
        // Apart from every seq, so the head never takes a row's place.
        case .run(let r, _): Int.min / 4 + (r.calls.first?.seq ?? 0)
        case .subagent(let spawn, _, _, _): spawn.seq
        // Below every seq: a fold row never takes a block's place.
        case .fold(let f, _): -1 - f.end
        // Apart from every seq and from the runs' and plans' ids.
        case .step(let s, _): Int.min / 8 + s.head
        case .activity: Int.max - 1
        case .plan(let p, _): Int.min / 2 - p.anchor
        }
    }

    /// Your prompt (or another agent's): a turn's start, pinned once it
    /// scrolled away.
    public var isPrompt: Bool { if case .prompt = self { true } else { false } }

    /// Your prompt and the agent's words show a hit's words underlined;
    /// other blocks are marked on `fill-2`.
    public var underlines: Bool {
        switch self {
        case .prompt, .message: true
        default: false
        }
    }

    /// The entries a block shows, for finding a search hit in it.
    public var seqs: [Int] {
        switch self {
        case .prompt(let e), .message(let e, _), .thought(let e, _), .turnEnd(let e, _, _), .error(let e, _), .other(let e): [e.seq]
        case .tools(let es, _), .kept(let es, _): es.map(\.seq)
        case .run(let r, _): r.calls.map(\.seq)
        case .subagent(let spawn, let children, _, _): [spawn.seq] + children.map(\.seq)
        // A plan entry shares its seq with the permission entry after it
        // (Claude), so a plan row claims none: a hit finds the other block.
        case .fold, .step, .activity, .plan: []
        }
    }

    /// A node of a spine: everything of a turn; not your prompt, not the
    /// daemon's own lines, not the activity line (it is about the turn,
    /// not a step of it: it stands a block's gap below).
    public var onTrail: Bool {
        switch self {
        case .prompt, .other, .activity: false
        default: true
        }
    }

    /// The agent's words and thoughts: each starts a step.
    public var isProse: Bool {
        switch self {
        case .message, .thought: true
        default: false
        }
    }

    /// Where the block stands on its spine; `.none` off it.
    public var trail: TrailLink {
        switch self {
        case .message(_, let t), .thought(_, let t), .tools(_, let t), .kept(_, let t), .run(_, let t), .subagent(_, _, _, let t),
             .turnEnd(_, _, let t), .error(_, let t), .fold(_, let t), .step(_, let t), .activity(let t), .plan(_, let t): t
        case .prompt, .other: .none
        }
    }

    /// The block at another place on the spine.
    public func with(_ t: TrailLink) -> Self {
        switch self {
        case .message(let e, _): .message(e, trail: t)
        case .thought(let e, _): .thought(e, trail: t)
        case .tools(let es, _): .tools(es, trail: t)
        case .kept(let es, _): .kept(es, trail: t)
        case .run(let r, _): .run(r, trail: t)
        case .subagent(let spawn, let kids, let ended, _): .subagent(spawn: spawn, children: kids, ended: ended, trail: t)
        case .turnEnd(let e, let s, _): .turnEnd(e, seconds: s, trail: t)
        case .error(let e, _): .error(e, trail: t)
        case .fold(let f, _): .fold(f, trail: t)
        case .step(let f, _): .step(f, trail: t)
        case .activity: .activity(trail: t)
        case .plan(let p, _): .plan(p, trail: t)
        case .prompt, .other: self
        }
    }

    /// The agent's message still being written: while a turn runs, the
    /// last block when it is a message (the daemon's own lines after it do
    /// not count). Chunks extend that message; a tool call or a turn end
    /// after it means it is done. Nil when no turn runs.
    public static func streaming(_ blocks: [TranscriptBlock], running: Bool) -> Int? {
        guard running, let last = blocks.last(where: { if case .other = $0 { false } else { true } }),
              case .message(let e, _) = last else { return nil }
        return e.seq
    }

    /// The agent's thought still being written: while a turn runs, the
    /// last block when it is a thought. It shows three lines; once anything
    /// follows it (or the turn ends) it ends and takes one line.
    public static func streamingThought(_ blocks: [TranscriptBlock], running: Bool) -> Int? {
        guard running, let last = blocks.last(where: { if case .other = $0 { false } else { true } }),
              case .thought(let e, _) = last else { return nil }
        return e.seq
    }

    /// The plan's row among the shown blocks, where `PlanReader.placement`
    /// puts it: before the end of the turn that made it, else under the
    /// running turn (before its activity line). Blocks the plan has no
    /// place in (its turn is not loaded) come back as they are.
    public static func placing(_ item: PlanItem?, _ placement: PlanReader.Placement, in blocks: [TranscriptBlock]) -> [TranscriptBlock] {
        guard let item else { return blocks }
        var out = blocks
        var row = item
        let at: Int
        switch placement {
        case .notLoaded:
            return blocks
        case .beforeTurnEnd(let seq):
            guard let i = out.firstIndex(where: { if case .turnEnd(let e, _, _) = $0 { e.seq == seq } else { false } }) else { return blocks }
            at = i
            row.anchor = seq
        case .atEnd:
            if case .activity? = out.last { at = out.count - 1 } else { at = out.count }
            row.anchor = 0
        }
        out.insert(.plan(row), at: at)
        return linked(out)
    }

    /// The session's last plan on its own row among the blocks: the row of
    /// the plan entry `entrySeq` (`PlanReader.lastEntrySeq`) gets the
    /// outcome and Read Plan, the other plan rows stay as they are. Without
    /// such an entry (an older daemon, which writes none) the row stands
    /// where `PlanReader.placement` puts it (`placing`).
    public static func placingLast(_ item: PlanItem?, entrySeq: Int?, _ placement: @autoclosure () -> PlanReader.Placement,
                            in blocks: [TranscriptBlock]) -> [TranscriptBlock] {
        guard let item else { return blocks }
        guard let entrySeq, let i = blocks.firstIndex(where: { if case .plan(let p, _) = $0 { p.seq == entrySeq } else { false } }),
              case .plan(var row, let trail) = blocks[i] else {
            return placing(item, placement(), in: blocks)
        }
        row.outcome = item.outcome
        row.canRead = item.canRead
        var out = blocks
        out[i] = .plan(row, trail: trail)
        return out
    }

    /// The block that shows the entry `seq`, or the last one before it.
    public static func id(of seq: Int, in blocks: [TranscriptBlock]) -> Int? {
        blocks.first { $0.seqs.contains(seq) }?.id ?? blocks.last { $0.id >= 0 && $0.id <= seq }?.id
    }

    /// `lastTurnEnd`: the seq of the last turn end of the transcript the
    /// entries belong to, when they are only part of it (a branch's,
    /// the focus's); a spawn without a status reads unknown after it.
    public static func blocks(_ entries: [Entry], lastTurnEnd outer: Int? = nil) -> [TranscriptBlock] {
        let spawnList = entries.filter { $0.kind == "subagent" }
        let spawns = Set(spawnList.map(\.toolCallId))
        let children = Dictionary(grouping: entries.filter { !$0.parent.isEmpty && spawns.contains($0.parent) }, by: \.parent)
        let roots = cycleRoots(spawnList, spawns)
        // "A turn ended after x" is "the last turn end is after x": one
        // pass instead of a scan per subagent.
        let lastTurnEnd = max(outer ?? Int.min, entries.last { $0.kind == "turn_end" }?.seq ?? Int.min)
        var out: [TranscriptBlock] = []
        var lastPrompt: Entry?
        // A turn's plan stands at its end, before the turn end, not where
        // the plan arrived: the entries wait for it.
        var plans: [Entry] = []
        func flushPlans() {
            out += plans.map { TranscriptBlock.plan(PlanItem(markdown: $0.text, canRead: false, anchor: $0.seq, seq: $0.seq)) }
            plans = []
        }
        for e in entries {
            // Inside a branch, unless it heads one of a parent cycle.
            if !e.parent.isEmpty, spawns.contains(e.parent), !(e.kind == "subagent" && roots.contains(e.toolCallId)) { continue }
            switch e.kind {
            case "prompt":
                lastPrompt = e
                out.append(.prompt(e))
            case "message": out.append(.message(e))
            case "thought":
                // A thought of only white space (Codex's first chunk) has
                // no node.
                if !ThoughtText.trimmed(e.text).isEmpty { out.append(.thought(e)) }
            case "tool_call", "tool_failed", "permission", "decision":
                // A failure marks its call's row (red dot, “· failed”)
                // instead of a second line; one only when the row is gone.
                if e.kind == "tool_failed", markFailed(e.toolCallId, in: &out) { continue }
                if case .tools(var run, _)? = out.last {
                    run.append(e)
                    out[out.count - 1] = .tools(run, trail: .none)
                } else {
                    out.append(.tools([e], trail: .none))
                }
            case "subagent":
                var kids = descendants(of: e.toolCallId, in: children)
                // Nested spawns without a status of their own judge by
                // this transcript's turn ends, not by their branch's.
                for i in kids.indices where kids[i].kind == "subagent" && kids[i].agentStatus.isEmpty {
                    let after = descendants(of: kids[i].toolCallId, in: children).last?.seq ?? kids[i].seq
                    kids[i].agentStatus = status(of: kids[i], lastTurnEnd: lastTurnEnd, after: after)
                }
                let status = status(of: e, lastTurnEnd: lastTurnEnd, after: kids.last?.seq ?? e.seq)
                out.append(.subagent(spawn: e, children: kids, ended: ended(status), trail: .none))
            case "plan":
                // Never a dim text entry; a plan without text, or a
                // subagent's, has no row.
                if e.parent.isEmpty, !e.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { plans.append(e) }
            case "turn_end":
                if e.parent.isEmpty { flushPlans() }
                let secs = lastPrompt.map { max(0, (e.ts - $0.ts) / 1000) }
                out.append(.turnEnd(e, seconds: secs))
            case "error": out.append(.error(e))
            default: out.append(.other(e))
            }
        }
        // The running turn's plan: under its work so far.
        flushPlans()
        return linked(out)
    }

    /// Marks the call `id` failed in the turn's tool runs so far (back to
    /// its prompt); false when no row of it is there.
    public static func markFailed(_ id: String, in out: inout [TranscriptBlock]) -> Bool {
        guard !id.isEmpty else { return false }
        for b in out.indices.reversed() {
            switch out[b] {
            case .prompt: return false
            case .tools(var run, let trail):
                guard let i = run.lastIndex(where: { $0.kind == "tool_call" && $0.toolCallId == id }) else { continue }
                run[i].toolStatus = "failed"
                out[b] = .tools(run, trail: trail)
                return true
            default: continue
            }
        }
        return false
    }

    /// Spawns whose parent chain runs in a circle without reaching a spawn
    /// outside it: the earliest of each circle heads a branch of its own
    /// (the others hang under it), so none of them is lost.
    public static func cycleRoots(_ spawnList: [Entry], _ spawns: Set<String>) -> Set<String> {
        let nested = spawnList.filter { spawns.contains($0.parent) }
        guard !nested.isEmpty else { return [] }
        let byID = Dictionary(spawnList.map { ($0.toolCallId, $0) }, uniquingKeysWith: { a, _ in a })
        var roots: Set<String> = []
        for s in nested {
            var path: [String] = [s.toolCallId]
            var at: [String: Int] = [s.toolCallId: 0]
            var p = s.parent
            while let up = byID[p] {
                if let i = at[p] {
                    let circle = path[i...]
                    if let first = circle.min(by: { (byID[$0]?.seq ?? 0) < (byID[$1]?.seq ?? 0) }) { roots.insert(first) }
                    break
                }
                at[p] = path.count
                path.append(p)
                p = up.parent
            }
        }
        return roots
    }

    /// The entries of a subagent and of the subagents it started, in the
    /// log's order; a cycle in `parent` cannot repeat one, nor bring the
    /// subagent itself back.
    public static func descendants(of spawn: String, in children: [String: [Entry]]) -> [Entry] {
        guard let direct = children[spawn] else { return [] }
        guard direct.contains(where: { $0.kind == "subagent" }) else { return direct }
        var out: [Entry] = []
        var seen: Set<String> = [spawn]
        var queue = [spawn]
        while let id = queue.popLast() {
            for e in children[id] ?? [] {
                if e.kind == "subagent" {
                    guard seen.insert(e.toolCallId).inserted else { continue }
                    queue.append(e.toolCallId)
                }
                out.append(e)
            }
        }
        return out.sorted { $0.seq < $1.seq }
    }

    /// The subagent's status as the daemon reports it (`agent_status`);
    /// without one (a spawn it could not link), running until a turn ended
    /// after it, then unknown – never done because its call completed.
    public static func status(of spawn: Entry, lastTurnEnd: Int, after: Int) -> String {
        if !spawn.agentStatus.isEmpty { return spawn.agentStatus }
        return lastTurnEnd > after ? SubagentStatus.unknown : SubagentStatus.running
    }

    /// Over, as far as anyone knows: everything but running and waiting.
    public static func ended(_ status: String) -> Bool {
        SubagentTree.ended(status)
    }

    /// A branch is over by its subagent's status in `session.subagents`
    /// when there is one (it moves before the transcript is read again),
    /// else by the block's own `ended`.
    public static func ended(_ spawn: Entry, _ ended: Bool, _ info: [String: Subagent]) -> Bool {
        guard !spawn.spawns.isEmpty, let a = info[spawn.spawns] else { return ended }
        return Self.ended(a.status)
    }


    /// Ties the blocks of each turn into its spine: from the turn's first
    /// agent block to its end. Your prompt and the daemon's own lines stand
    /// between spines; a turn end closes one. Each node learns its gaps
    /// (`gap`) and whether it is an interim message.
    public static func linked(_ blocks: [TranscriptBlock]) -> [TranscriptBlock] {
        func node(_ i: Int) -> Bool { blocks.indices.contains(i) && blocks[i].onTrail }
        func closes(_ i: Int) -> Bool { if case .turnEnd = blocks[i] { true } else { false } }
        // Backwards through each spine: whether calls follow a message (it
        // is interim) and whether a turn end closes its spine (a message no
        // call follows there is the turn's answer).
        var interim = Array(repeating: false, count: blocks.count)
        var answer = Array(repeating: false, count: blocks.count)
        var callAfter = false, ended = false
        for i in blocks.indices.reversed() {
            guard node(i) else {
                callAfter = false
                ended = false
                continue
            }
            if closes(i) {
                callAfter = false
                ended = true
                continue
            }
            if Steps.isCall(blocks[i]) {
                callAfter = true
            } else if case .message = blocks[i] {
                interim[i] = callAfter
                answer[i] = ended && !callAfter
            }
            // The spine's first node: what lies before belongs to another.
            if !node(i - 1) {
                callAfter = false
                ended = false
            }
        }
        var out = blocks
        for i in out.indices where node(i) {
            let joined = node(i - 1) && !closes(i - 1)
            let goesOn = node(i + 1) && !closes(i)
            out[i] = out[i].with(TrailLink(joined: joined, goesOn: goesOn,
                                           above: joined ? gap(blocks[i - 1], blocks[i], answer: answer[i - 1] || answer[i]) : 0,
                                           below: goesOn ? gap(blocks[i], blocks[i + 1], answer: answer[i] || answer[i + 1]) : 0,
                                           interim: interim[i]))
        }
        return out
    }

    /// The space between two nodes of a spine (board 307): `prose` around
    /// a finished turn's answer and before a turn end after words; `step`
    /// before a message or thought, a new step; `own` from one to its own
    /// calls; `tight` between calls.
    public static func gap(_ a: TranscriptBlock, _ b: TranscriptBlock, answer: Bool = false) -> CGFloat {
        if answer { return StepTrail.prose }
        if case .turnEnd = b { return a.isProse ? StepTrail.prose : StepTrail.tight }
        if b.isProse { return StepTrail.step }
        if a.isProse { return StepTrail.own }
        return StepTrail.tight
    }

    /// The transcript as it shows (StepTrail): every finished turn, the
    /// latest too, folds its work into one row unless the person opened it
    /// (`open`, by `TurnFold.key` with `run`). Your prompt, the last
    /// answer, a failure, a waiting permission, a running subagent and the
    /// turn end stay. The running turn folds its finished steps instead
    /// (`Steps`; the person's choices by `StepFold.key` with `run`, in
    /// `steps`). `keepOpen` (⌥⌘O, the tools' output shown): nothing folds
    /// unless the person closed it. `activity`: the activity line stands
    /// last, under the running turn.
    public static func folded(_ blocks: [TranscriptBlock], open: [String: Bool] = [:], runs: [String: Bool] = [:],
                       steps: [String: Bool] = [:], run: String = "", info: [String: Subagent] = [:],
                       keepOpen: Bool = false, activity: Bool = false) -> [TranscriptBlock] {
        let stretches = StretchState(open: runs, run: run, keepOpen: keepOpen)
        let stepState = Steps.State(open: steps, run: run, keepOpen: keepOpen, info: info)
        var out: [TranscriptBlock] = []
        out.reserveCapacity(blocks.count + 1)
        var i = blocks.startIndex
        while i < blocks.endIndex {
            guard blocks[i].onTrail else {
                out.append(blocks[i])
                i += 1
                continue
            }
            // One spine: its nodes up to its turn end.
            var j = i
            while j < blocks.endIndex, blocks[j].onTrail {
                j += 1
                if case .turnEnd = blocks[j - 1] { break }
            }
            let spine = blocks[i..<j]
            if !keepOpen, spine.count > 1, case .turnEnd(let end, _, _)? = spine.last {
                let prompt: Entry? = {
                    if i > blocks.startIndex, case .prompt(let p) = blocks[i - 1] { return p }
                    return nil
                }()
                let key = TurnFold.key(run: run, end: end.seq)
                out += foldTurn(spine, end: end, prompt: prompt, key: key, open: open[key] ?? false, info: info, stretches: stretches)
            } else if case .turnEnd? = spine.last {
                out += grouped(spine, stretches)
            } else {
                // The running turn: its finished steps fold, then the
                // command runs of what shows.
                out += grouped(Steps.folded(spine, stepState)[...], stretches)
            }
            i = j
        }
        if activity { out.append(.activity()) }
        return linked(out)
    }

    /// One finished turn: the fold row, then what stays (all of it when
    /// open); the turn as it was when there is nothing to fold.
    public static func foldTurn(_ spine: ArraySlice<TranscriptBlock>, end: Entry, prompt: Entry?, key: String, open: Bool,
                         info: [String: Subagent], stretches: StretchState = StretchState()) -> [TranscriptBlock] {
        var entries: [Entry] = prompt.map { [$0] } ?? []
        var running: Set<Int> = []
        for b in spine {
            switch b {
            case .tools(let es, _): entries += es
            case .subagent(let spawn, _, let ended, _):
                entries.append(spawn)
                if !Self.ended(spawn, ended, info) { running.insert(spawn.seq) }
            case .message(let e, _), .thought(let e, _), .error(let e, _), .turnEnd(let e, _, _): entries.append(e)
            default: break
            }
        }
        let summary = TurnSummary(entries, isRunning: { running.contains($0.seq) })
        guard !summary.isEmpty else { return Array(spine) }
        let kept = summary.kept
        var stays: [TranscriptBlock] = []
        var hidden: [Int] = []
        for b in spine.dropLast() {
            switch b {
            case .tools(let es, _):
                let k = es.filter { kept.contains($0.seq) }
                hidden += es.lazy.filter { !kept.contains($0.seq) }.map(\.seq)
                if !k.isEmpty { stays.append(.kept(k, trail: .none)) }
            case .plan: stays.append(b)
            default:
                if let first = b.seqs.first, kept.contains(first) { stays.append(b) } else { hidden += b.seqs }
            }
        }
        let row = TranscriptBlock.fold(TurnFold(key: key, end: end.seq, summary: summary, open: open, hidden: hidden))
        guard let last = spine.last else { return [row] }
        return open ? [row] + grouped(spine, stretches) : [row] + stays + [last]
    }

    /// What the person decided about command runs, and how a stretch is
    /// told: its runs by `RunBlock.key`.
    public struct StretchState: Sendable {
        public var open: [String: Bool] = [:]
        public var run = ""
        /// ⌥⌘O: every run is open unless the person closed it.
        public var keepOpen = false

        public init(open: [String: Bool] = [:], run: String = "", keepOpen: Bool = false) {
            self.open = open
            self.run = run
            self.keepOpen = keepOpen
        }
    }

    /// One spine's tool blocks with their stretches folded (`CommandRuns`):
    /// 3 or more consecutive calls that are not edits are a head with the
    /// rows that stay under it. A spine without a turn end is the running
    /// turn: its newest call stays visible.
    public static func grouped(_ spine: ArraySlice<TranscriptBlock>, _ state: StretchState) -> [TranscriptBlock] {
        guard spine.contains(where: { if case .tools = $0 { true } else { false } }) else { return Array(spine) }
        var running = true
        if case .turnEnd? = spine.last { running = false }
        var out: [TranscriptBlock] = []
        for (n, b) in spine.enumerated() {
            guard case .tools(let es, _) = b else {
                out.append(b)
                continue
            }
            // The turn's newest tools: nothing but a plan stands after them.
            let newest = running && spine.dropFirst(n + 1).allSatisfy { if case .plan = $0 { true } else { false } }
            for segment in CommandRuns.segments(es, live: newest) {
                switch segment {
                case .rows(let rows):
                    out.append(.tools(rows, trail: .none))
                case .run(let run, let calls, let kept):
                    let key = RunBlock.key(run: state.run, call: run.key)
                    out.append(.run(RunBlock(run: run, key: key, calls: calls, kept: kept, open: state.open[key] ?? state.keepOpen), trail: .none))
                }
            }
        }
        return out
    }
}

/// A command run in the transcript (board 305): the head and the rows that
/// stay under it, which are every call while it is open.
public struct RunBlock: Equatable, Sendable {
    public let run: CommandRun
    /// What the app keeps the person's choice by (`key(run:call:)`).
    public let key: String
    /// Every entry of the stretch.
    public let calls: [Entry]
    /// The ones that stay when it is closed.
    public let kept: [Entry]
    public let open: Bool

    public init(run: CommandRun, key: String, calls: [Entry], kept: [Entry], open: Bool) {
        self.run = run
        self.key = key
        self.calls = calls
        self.kept = kept
        self.open = open
    }

    /// A command run by its first call's id, an earlier run's with its
    /// session first: a call being read never moves while its run grows.
    public static func key(run: String = "", call: String) -> String {
        run.isEmpty ? "call:\(call)" : "call:\(run)/\(call)"
    }

    public var rows: [Entry] { open ? calls : kept }

    /// ⌘C on the head: the commands as they ran (a leading `cd` kept),
    /// one per line.
    public var commands: String {
        calls.filter { $0.kind == "tool_call" && $0.toolKind == "execute" }.map(CommandInput.asRun).joined(separator: "\n")
    }
}

/// The plan's row in the transcript: its Markdown and how it ended
/// (“approved 11:18”, nil: nothing to say).
public struct PlanItem: Equatable, Sendable {
    public var markdown: String
    public var outcome: String?
    /// Whether Read Plan shows (online); the action is the environment's.
    public var canRead = true
    /// The seq of the turn end it stands before (0: under the running
    /// turn), which keeps its identity while the transcript grows above it.
    public var anchor = 0
    /// The seq of the transcript's plan entry it shows (0: the row of
    /// `Session.last_plan` of an older daemon, which has no such entry).
    public var seq = 0

    public init(markdown: String, outcome: String? = nil, canRead: Bool = true, anchor: Int = 0, seq: Int = 0) {
        self.markdown = markdown
        self.outcome = outcome
        self.canRead = canRead
        self.anchor = anchor
        self.seq = seq
    }
}

/// A finished turn's fold row (StepTrail): “Worked 1m 40s · 4 reads ·
/// 2 edits +18 −4 · 2 commands”.
public struct TurnFold: Equatable, Sendable {
    /// The person's choice is kept by it (`key(run:end:)`).
    public let key: String
    /// The seq of the turn end.
    public let end: Int
    public let summary: TurnSummary
    public let open: Bool
    /// The entries the closed fold hides: a search hit in one opens it.
    public let hidden: [Int]

    public init(key: String, end: Int, summary: TurnSummary, open: Bool, hidden: [Int]) {
        self.key = key
        self.end = end
        self.summary = summary
        self.open = open
        self.hidden = hidden
    }

    /// The shown run's turns by the seq that ended each; an earlier run's
    /// with its session first, since seqs are per log.
    public static func key(run: String = "", end: Int) -> String {
        run.isEmpty ? "\(end)" : "\(run)/\(end)"
    }
}

