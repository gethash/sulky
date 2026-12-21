import SulkyKit
import SwiftUI
import Synchronization

/// A transcript as blocks: your prompt, the agent's words, a run of tool
/// lines, a subagent, the end of a turn. Consecutive tool calls form one
/// quiet group; a subagent's entries (`parent` = the spawn's tool call id,
/// at any depth) sit inside its branch. Every block of a turn is a node on
/// its one spine (`StepTrail`); each knows whether the spine goes on
/// before and after it (`TrailLink`). Your prompt and the daemon's own
/// lines stand between spines; a turn end is its spine's last node.
enum TranscriptBlock: Identifiable {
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
    /// The activity line under the running turn, off its spine (`folded`
    /// adds it; the transcript draws it).
    case activity(trail: TrailLink = .none)
    /// A plan of the session, at the end of the turn that made it: the plan
    /// line with its disclosure. The session's last plan also has its
    /// outcome and Read Plan (`placingLast`).
    case plan(PlanItem, trail: TrailLink = .none)

    var id: Int {
        switch self {
        case .prompt(let e), .message(let e, _), .thought(let e, _), .turnEnd(let e, _, _), .error(let e, _), .other(let e): e.seq
        case .tools(let es, _), .kept(let es, _): es.first?.seq ?? 0
        // Apart from every seq, so the head never takes a row's place.
        case .run(let r, _): Int.min / 4 + (r.calls.first?.seq ?? 0)
        case .subagent(let spawn, _, _, _): spawn.seq
        // Below every seq: a fold row never takes a block's place.
        case .fold(let f, _): -1 - f.end
        case .activity: Int.max - 1
        case .plan(let p, _): Int.min / 2 - p.anchor
        }
    }

    /// Your prompt and the agent's words show a hit's words underlined;
    /// other blocks are marked on `fill-2`.
    var underlines: Bool {
        switch self {
        case .prompt, .message: true
        default: false
        }
    }

    /// The entries a block shows, for finding a search hit in it.
    var seqs: [Int] {
        switch self {
        case .prompt(let e), .message(let e, _), .thought(let e, _), .turnEnd(let e, _, _), .error(let e, _), .other(let e): [e.seq]
        case .tools(let es, _), .kept(let es, _): es.map(\.seq)
        case .run(let r, _): r.calls.map(\.seq)
        case .subagent(let spawn, let children, _, _): [spawn.seq] + children.map(\.seq)
        // A plan entry shares its seq with the permission entry after it
        // (Claude), so a plan row claims none: a hit finds the other block.
        case .fold, .activity, .plan: []
        }
    }

    /// A node of a spine: everything of a turn; not your prompt, not the
    /// daemon's own lines, not the activity line (it is about the turn,
    /// not a step of it: it stands a block's gap below).
    var onTrail: Bool {
        switch self {
        case .prompt, .other, .activity: false
        default: true
        }
    }

    /// The agent's words and thoughts: the spine leaves `StepTrail.prose`
    /// around them, so prose breathes.
    var isProse: Bool {
        switch self {
        case .message, .thought: true
        default: false
        }
    }

    /// Where the block stands on its spine; `.none` off it.
    var trail: TrailLink {
        switch self {
        case .message(_, let t), .thought(_, let t), .tools(_, let t), .kept(_, let t), .run(_, let t), .subagent(_, _, _, let t),
             .turnEnd(_, _, let t), .error(_, let t), .fold(_, let t), .activity(let t), .plan(_, let t): t
        case .prompt, .other: .none
        }
    }

    /// The block at another place on the spine.
    func with(_ t: TrailLink) -> Self {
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
        case .activity: .activity(trail: t)
        case .plan(let p, _): .plan(p, trail: t)
        case .prompt, .other: self
        }
    }

    /// The agent's message still being written: while a turn runs, the
    /// last block when it is a message (the daemon's own lines after it do
    /// not count). Chunks extend that message; a tool call or a turn end
    /// after it means it is done. Nil when no turn runs.
    static func streaming(_ blocks: [TranscriptBlock], running: Bool) -> Int? {
        guard running, let last = blocks.last(where: { if case .other = $0 { false } else { true } }),
              case .message(let e, _) = last else { return nil }
        return e.seq
    }

    /// The plan's row among the shown blocks, where `PlanReader.placement`
    /// puts it: before the end of the turn that made it, else under the
    /// running turn (before its activity line). Blocks the plan has no
    /// place in (its turn is not loaded) come back as they are.
    static func placing(_ item: PlanItem?, _ placement: PlanReader.Placement, in blocks: [TranscriptBlock]) -> [TranscriptBlock] {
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
    static func placingLast(_ item: PlanItem?, entrySeq: Int?, _ placement: @autoclosure () -> PlanReader.Placement,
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
    static func id(of seq: Int, in blocks: [TranscriptBlock]) -> Int? {
        blocks.first { $0.seqs.contains(seq) }?.id ?? blocks.last { $0.id >= 0 && $0.id <= seq }?.id
    }

    /// `lastTurnEnd`: the seq of the last turn end of the transcript the
    /// entries belong to, when they are only part of it (a branch's,
    /// the focus's); a spawn without a status reads unknown after it.
    static func blocks(_ entries: [Entry], lastTurnEnd outer: Int? = nil) -> [TranscriptBlock] {
        let p = Perf.begin("blocks", log: false); defer { Perf.end(p, "\(entries.count)") }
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
    static func markFailed(_ id: String, in out: inout [TranscriptBlock]) -> Bool {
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
    static func cycleRoots(_ spawnList: [Entry], _ spawns: Set<String>) -> Set<String> {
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
    static func descendants(of spawn: String, in children: [String: [Entry]]) -> [Entry] {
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
    static func status(of spawn: Entry, lastTurnEnd: Int, after: Int) -> String {
        if !spawn.agentStatus.isEmpty { return spawn.agentStatus }
        return lastTurnEnd > after ? SubagentStatus.unknown : SubagentStatus.running
    }

    /// Over, as far as anyone knows: everything but running and waiting.
    static func ended(_ status: String) -> Bool {
        SubagentTree.ended(status)
    }

    /// A branch is over by its subagent's status in `session.subagents`
    /// when there is one (it moves before the transcript is read again),
    /// else by the block's own `ended`.
    static func ended(_ spawn: Entry, _ ended: Bool, _ info: [String: Subagent]) -> Bool {
        guard !spawn.spawns.isEmpty, let a = info[spawn.spawns] else { return ended }
        return Self.ended(a.status)
    }


    /// Ties the blocks of each turn into its spine: from the turn's first
    /// agent block to its end. Your prompt and the daemon's own lines stand
    /// between spines; a turn end closes one.
    static func linked(_ blocks: [TranscriptBlock]) -> [TranscriptBlock] {
        func node(_ i: Int) -> Bool { blocks.indices.contains(i) && blocks[i].onTrail }
        func closes(_ i: Int) -> Bool { if case .turnEnd = blocks[i] { true } else { false } }
        var out = blocks
        for i in out.indices where node(i) {
            let joined = node(i - 1) && !closes(i - 1)
            let goesOn = node(i + 1) && !closes(i)
            out[i] = out[i].with(TrailLink(joined: joined, goesOn: goesOn,
                                           above: joined ? gap(blocks[i - 1], blocks[i]) : 0,
                                           below: goesOn ? gap(blocks[i], blocks[i + 1]) : 0))
        }
        return out
    }

    /// The space between two nodes of a spine: `StepTrail.prose` around
    /// the agent's words and thoughts, else `StepTrail.tight`.
    static func gap(_ a: TranscriptBlock, _ b: TranscriptBlock) -> CGFloat {
        a.isProse || b.isProse ? StepTrail.prose : StepTrail.tight
    }

    /// The transcript as it shows (StepTrail): every finished turn, the
    /// latest too, folds its work into one row unless the person opened it
    /// (`open`, by `TurnFolds.key` with `run`). Your prompt, the last
    /// answer, a failure, a waiting permission, a running subagent and the
    /// turn end stay. `keepOpen` (⌥⌘O, the tools' output shown): nothing
    /// folds. `activity`: the activity line stands last, under the running
    /// turn.
    static func folded(_ blocks: [TranscriptBlock], open: [String: Bool] = [:], runs: [String: Bool] = [:], run: String = "",
                       info: [String: Subagent] = [:], keepOpen: Bool = false, activity: Bool = false) -> [TranscriptBlock] {
        let stretches = StretchState(open: runs, run: run, keepOpen: keepOpen)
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
                let key = TurnFolds.key(run: run, end: end.seq)
                out += foldTurn(spine, end: end, prompt: prompt, key: key, open: open[key] ?? false, info: info, stretches: stretches)
            } else {
                out += grouped(spine, stretches)
            }
            i = j
        }
        if activity { out.append(.activity()) }
        return linked(out)
    }

    /// One finished turn: the fold row, then what stays (all of it when
    /// open); the turn as it was when there is nothing to fold.
    static func foldTurn(_ spine: ArraySlice<TranscriptBlock>, end: Entry, prompt: Entry?, key: String, open: Bool,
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
    /// told: its runs by `TurnFolds.runKey`.
    struct StretchState {
        var open: [String: Bool] = [:]
        var run = ""
        /// ⌥⌘O: every run is open unless the person closed it.
        var keepOpen = false
    }

    /// One spine's tool blocks with their stretches folded (`CommandRuns`):
    /// 3 or more consecutive calls that are not edits are a head with the
    /// rows that stay under it. A spine without a turn end is the running
    /// turn: its newest call stays visible.
    static func grouped(_ spine: ArraySlice<TranscriptBlock>, _ state: StretchState) -> [TranscriptBlock] {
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
                    let key = TurnFolds.runKey(run: state.run, call: run.key)
                    out.append(.run(RunBlock(run: run, key: key, calls: calls, kept: kept, open: state.open[key] ?? state.keepOpen), trail: .none))
                }
            }
        }
        return out
    }
}

/// A command run in the transcript (board 15i): the head and the rows that
/// stay under it, which are every call while it is open.
struct RunBlock: Equatable {
    let run: CommandRun
    /// What `TurnFolds.runs` keeps the person's choice by.
    let key: String
    /// Every entry of the stretch.
    let calls: [Entry]
    /// The ones that stay when it is closed.
    let kept: [Entry]
    let open: Bool

    var rows: [Entry] { open ? calls : kept }

    /// ⌘C on the head: the commands, one per line.
    var commands: String {
        calls.filter { $0.kind == "tool_call" && $0.toolKind == "execute" }.map(CommandInput.command).joined(separator: "\n")
    }
}

/// The plan's row in the transcript: its Markdown and how it ended
/// (“approved 11:18”, nil: nothing to say).
struct PlanItem: Equatable {
    var markdown: String
    var outcome: String?
    /// Whether Read Plan shows (online); the action is the environment's.
    var canRead = true
    /// The seq of the turn end it stands before (0: under the running
    /// turn), which keeps its identity while the transcript grows above it.
    var anchor = 0
    /// The seq of the transcript's plan entry it shows (0: the row of
    /// `Session.last_plan` of an older daemon, which has no such entry).
    var seq = 0
}

/// A finished turn's fold row (StepTrail): “Worked 1m 40s · 4 reads ·
/// 2 edits +18 −4 · 2 commands”.
struct TurnFold: Equatable {
    /// The person's choice is kept by it (`TurnFolds`).
    let key: String
    /// The seq of the turn end.
    let end: Int
    let summary: TurnSummary
    let open: Bool
    /// The entries the closed fold hides: a search hit in one opens it.
    let hidden: [Int]
}

/// Which finished turns the person opened or closed, by `key`: kept per
/// session, so a turn keeps its fold when the lazy list rebuilds it.
@MainActor @Observable final class TurnFolds {
    var open: [String: Bool] = [:]
    /// The command runs the person opened or closed (board 15i), by
    /// `runKey`: a call being read never moves while its run grows.
    var runs: [String: Bool] = [:]

    /// The shown run's turns by the seq that ended each; an earlier run's
    /// with its session first, since seqs are per log.
    nonisolated static func key(run: String = "", end: Int) -> String {
        run.isEmpty ? "\(end)" : "\(run)/\(end)"
    }

    /// A command run by its first call's id, an earlier run's with its
    /// session first.
    nonisolated static func runKey(run: String = "", call: String) -> String {
        run.isEmpty ? "call:\(call)" : "call:\(run)/\(call)"
    }

    /// Opens the fold that hides `seq` (a search hit), if one does: a
    /// finished turn's, then the command run that holds it.
    func reveal(_ seq: Int, in blocks: [TranscriptBlock]) {
        for case .fold(let f, _) in blocks where !f.open && f.hidden.contains(seq) { open[f.key] = true }
        for case .run(let r, _) in blocks where !r.open && r.run.hidden.contains(seq) { runs[r.key] = true }
    }
}

/// A block's place on its turn's spine.
nonisolated struct TrailLink: Equatable, Sendable {
    /// The block before it is on the same spine: it stands `above` below
    /// it, not a block's gap.
    var joined = false
    /// The spine goes on after it: its line reaches the next node's mark,
    /// `below` further down.
    var goesOn = false
    var above: CGFloat = 0
    var below: CGFloat = 0

    static let none = TrailLink()
}

/// The spine's geometry (StepTrail README): a 1 px `line-strong` hairline
/// at the centre of the 13 pt symbol column, from 2 pt below a node's mark
/// to 2 pt above the next one's. Rows are 18 pt; calls stand `Space.s1`
/// apart, the agent's words and thoughts `Space.s3`; a subagent's calls
/// and the agent's words stand 21 pt in.
nonisolated enum StepTrail {
    static let x: CGFloat = 6.5
    static let row: CGFloat = 18
    /// The symbol column.
    static let column: CGFloat = 13
    /// 2 pt below an 11 pt symbol centred in the row.
    static let below: CGFloat = row / 2 + 5.5 + 2
    /// Between calls (`Space.s1`) and around prose (`Space.s3`).
    static let tight: CGFloat = 4
    static let prose: CGFloat = 12
    /// From a node's bottom to 2 pt above the next mark, `gap` on.
    static func reach(after gap: CGFloat) -> CGFloat { gap + (row / 2 - 5.5) - 2 }
    /// The reach to the next call.
    static let reach: CGFloat = reach(after: tight)
    /// 13 + `Space.s2` (8): a subagent's calls, tool output, the agent's words.
    static let indent: CGFloat = 21
    /// The gap between blocks of the transcript's stack.
    static let blockGap: CGFloat = 14
}

/// One segment of the trail: from `from` (below the top) to `beyond` past
/// the bottom, or to `to` when given.
nonisolated struct TrailPath: Shape {
    var x = StepTrail.x
    var from: CGFloat
    var beyond: CGFloat = StepTrail.reach
    var to: CGFloat?

    func path(in r: CGRect) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: x, y: from))
        p.addLine(to: CGPoint(x: x, y: to ?? r.height + beyond))
        return p
    }
}

/// The hairline itself: `line-strong` (its -hc value under Increase
/// Contrast), 1 px, never coloured by state, never moving, not read.
struct TrailLine: View {
    let path: TrailPath
    @Environment(\.displayScale) private var scale

    var body: some View {
        path.stroke(Palette.lineStrong, lineWidth: 1 / max(scale, 1))
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

extension View {
    /// A node that goes on the spine above stands its gap under it.
    func joinedOnTrail(_ trail: TrailLink) -> some View {
        padding(.top, trail.joined ? trail.above - StepTrail.blockGap : 0)
    }

    /// The node's segment of the spine, down to the next node's mark.
    func spineBelow(_ trail: TrailLink) -> some View {
        background(alignment: .topLeading) {
            if trail.goesOn { TrailLine(path: TrailPath(from: StepTrail.below, beyond: StepTrail.reach(after: trail.below))) }
        }
    }
}

/// A node with words beside it (the agent's text, a thought, an error):
/// its mark in the symbol column on the words' first line, the words 21 pt
/// in.
struct SpineRow<Mark: View, Content: View>: View {
    let trail: TrailLink
    @ViewBuilder var mark: Mark
    @ViewBuilder var content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: StepTrail.indent - StepTrail.column) {
            mark
                .frame(width: StepTrail.column, height: StepTrail.row)
                // The mark's centre on the first line's middle.
                .alignmentGuide(.firstTextBaseline) { _ in StepTrail.row / 2 + 4 }
            content
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .spineBelow(trail)
        .joinedOnTrail(trail)
    }
}

/// A search hit's block on `fill-2`; the layout stays.
struct HitMark: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content
            .padding(.vertical, Space.s1)
            .padding(.horizontal, Space.s2)
            .background(on ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .padding(.vertical, -Space.s1)
            .padding(.horizontal, -Space.s2)
            .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// One block of the transcript, as the Transcript component describes it.
struct TranscriptBlockView: View {
    @Environment(\.turnFacts) private var turnFacts
    @Environment(\.markdownMemo) private var markdownMemo
    @Environment(\.streamingMessage) private var streamingMessage
    @Environment(\.readPlan) private var readPlan
    @Environment(\.startWarnings) private var startWarnings
    let block: TranscriptBlock
    /// A search hit's matched words, underlined in your prompt or the
    /// agent's words.
    var marks: [String] = []

    var body: some View {
        switch block {
        case .prompt(let e) where e.from != nil:
            // A prompt another workspace's agent sent: a quiet block on the
            // leading side, never your bubble.
            let from = e.from ?? EntryFrom()
            let title = from.title.isEmpty ? shortName(from.workspace) : from.title
            VStack(alignment: .leading, spacing: 4) {
                Self.fromHead(title: title, ts: e.ts)
                Text(linked(underlined(autolinked(AttributedString(e.text)), marks)))
                    .foregroundStyle(Palette.ink)
                    .textSelection(.enabled)
                    .modifier(LinkClicks())
                if !e.attachments.isEmpty {
                    Text(verbatim: e.attachments.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            .padding(.vertical, Space.s2)
            .padding(.horizontal, Space.s3)
            .frame(maxWidth: 660, alignment: .leading)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text("Prompt from the agent in \(title): \(e.text)", comment: "Transcript for VoiceOver: a prompt another workspace's agent sent"))
            .accessibilityIdentifier("transcript.agentPrompt")
        case .prompt(let e):
            VStack(alignment: .trailing, spacing: 4) {
                Text(linked(underlined(autolinked(AttributedString(e.text)), marks)))
                    .foregroundStyle(Palette.ink)
                    .modifier(LinkClicks())
                    .padding(.vertical, Space.s2)
                    .padding(.horizontal, Space.s3)
                    .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.panel))
                if !e.attachments.isEmpty {
                    Text(verbatim: e.attachments.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            .containerRelativeFrame(.horizontal, alignment: .trailing) { w, _ in w * 0.72 }
            .frame(maxWidth: .infinity, alignment: .trailing)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text("You: \(e.text)"))
        case .message(let e, let trail):
            // The agent's words: a 5 pt `ink` dot on the spine; text,
            // tables and fenced code (MessageBody), the sources it ends in
            // as chips below (`SourceChips`).
            // While it streams its sources are cut before they complete;
            // the chips show once there is one.
            let cited = CitedText.split(e.text, streaming: streamingMessage == e.seq)
            let sources = cited?.sources ?? []
            let blocks = cited?.body ?? markdownMemo?.blocks(e) ?? messageBlocks(e.text)
            SpineRow(trail: trail) {
                Dot(color: Palette.ink, size: 5)
            } content: {
                VStack(alignment: .leading, spacing: Space.s2) {
                    if !blocks.isEmpty {
                        MessageBody(blocks: blocks, marks: marks, message: e.text, entry: e.seq)
                            .frame(maxWidth: 660, alignment: .leading)
                    }
                    if !sources.isEmpty { SourceChips(sources: sources).frame(maxWidth: 660, alignment: .leading) }
                }
            }
            // The label on the row, not on the Text: the transcript's text
            // is selectable, so AppKit backs the Text, and SwiftUI then
            // resolves a label set on it by asking AppKit, which asks the
            // label again – an accessibility client's first read of it
            // (XCUITest, VoiceOver) overflowed the stack. With sources the
            // row contains its children, so each source is a link.
            .accessibilityElement(children: sources.isEmpty ? .ignore : .contain)
            .accessibilityLabel(Text("Agent: \(e.text)"))
            .modifier(CodeCopyActions(blocks: blocks, message: e.text))
        case .thought(let e, let trail):
            // A thought: a hollow `faint` ring, the words in italic `dim`,
            // their inline Markdown (a Codex heading's bold) rendered.
            SpineRow(trail: trail) {
                Circle().strokeBorder(Palette.faint, lineWidth: 1.2).frame(width: 7, height: 7).accessibilityHidden(true)
            } content: {
                Text(linked(InlineMemo.inline(ThoughtText.trimmed(e.text)))).italic().foregroundStyle(Palette.dim).lineLimit(3)
                    .frame(maxWidth: 660, alignment: .leading)
                    .modifier(LinkClicks())
            }
        case .tools(let es, let trail):
            toolRows(es, trail: trail, opensFailed: true)
        case .kept(let es, let trail):
            // A finished turn folded: its failed rows stay closed rows.
            toolRows(es, trail: trail, opensFailed: false)
        case .run(let run, let trail):
            CommandRunView(block: run, trail: trail)
        case .subagent(let spawn, let children, let ended, let trail):
            SubagentBranch(spawn: spawn, children: children, ended: ended, trailBelow: trail.goesOn,
                           reach: StepTrail.reach(after: trail.below))
                .joinedOnTrail(trail)
        case .turnEnd(let e, let seconds, let trail):
            TurnDivider(entry: e, text: turnEnd(stripGlyph(e.text), seconds, number: turnFacts[e.seq]?.number), fact: turnFacts[e.seq])
                .joinedOnTrail(trail)
        case .error(let e, let trail):
            SpineRow(trail: trail) {
                Dot(color: Palette.red)
            } content: {
                Text("Error · \(stripGlyph(e.text))", comment: "Transcript: an error entry").foregroundStyle(Palette.ink)
            }
        case .fold(let fold, let trail):
            TurnFoldRow(fold: fold)
                .spineBelow(trail)
                .joinedOnTrail(trail)
        case .activity:
            // The transcript draws the activity line itself (`ActivityRow`).
            EmptyView()
        case .plan(let item, let trail):
            // The plan line: a node on the turn's spine, folding open in place.
            PlanList(entries: [], markdown: item.markdown, outcome: item.outcome,
                     read: item.canRead && readPlan != nil ? { readPlan?(()) } : nil)
                .spineBelow(trail)
                .joinedOnTrail(trail)
                .accessibilityIdentifier("transcript.plan")
        case .other(let e):
            if !StartWarnings.lines(of: e, known: startWarnings).isEmpty {
                StartWarningRow(text: stripGlyph(e.text))
            } else {
                Text(verbatim: stripGlyph(e.text)).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }

    private func toolRows(_ es: [Entry], trail: TrailLink, opensFailed: Bool) -> some View {
        VStack(alignment: .leading, spacing: StepTrail.tight) {
            ForEach(Array(zip(es.indices, es)), id: \.1.seq) { i, e in
                let last = i == es.count - 1
                ToolLine(entry: e, trailBelow: !last || trail.goesOn,
                         reach: StepTrail.reach(after: last ? trail.below : StepTrail.tight), opensFailed: opensFailed)
            }
        }
        .joinedOnTrail(trail)
    }

    /// “turn ended after 1m 40s”; ACP's other stop reasons in words.
    /// “Prompt from the agent in **Plan the checkout rework** · 14:02”:
    /// the words in `meta`, the title in `ink`.
    static func fromHead(title: String, ts: Int) -> Text {
        let template = String(localized: "Prompt from the agent in %@", comment: "Transcript: a prompt another workspace's agent sent; %@ is that workspace's title")
        let parts = template.components(separatedBy: "%@")
        var runs = TextRuns()
        runs.add(parts.first ?? "", Palette.dim)
        runs.add(title, Palette.ink)
        if parts.count > 1 { runs.add(parts[1...].joined(separator: "%@"), Palette.dim) }
        if ts > 0 { runs.add(" · " + clockTime(unixSeconds: ts / 1000), Palette.dim) }
        return runs.text.font(.style(.meta))
    }

    private func turnEnd(_ reason: String, _ seconds: Int?, number: Int? = nil) -> String {
        let after = seconds.map { " " + String(localized: "after \(Duration.seconds($0).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow)))", comment: "Turn end duration") } ?? ""
        switch reason {
        case "end_turn", "":
            if let number { return String(localized: "turn \(number) ended", comment: "Transcript: the divider after a turn") + after }
            return String(localized: "turn ended", comment: "Transcript") + after
        case "cancelled":
            if let number { return String(localized: "turn \(number) cancelled", comment: "Transcript: the divider after a turn") + after }
            return String(localized: "turn cancelled", comment: "Transcript") + after
        // A run the agent started on its own (a background subagent's).
        case "self-started": return String(localized: "self-started run ended", comment: "Transcript: the end of a run the agent began by itself") + after
        case "max_tokens": return String(localized: "turn ended: output limit", comment: "Transcript")
        case "refusal": return String(localized: "turn ended: the agent refused", comment: "Transcript")
        default: return reason
        }
    }
}

/// A tool call as a quiet line: its kind's symbol and verb in `dim`, the
/// argument in SF Mono `ink`, “+12 −3” in `add`/`del`; a decision or a
/// waiting permission at the end in words. A call with output ends in a
/// chevron: a click or → opens its output block under it (`ToolOutputs`),
/// ⌥⌘O opens every call's. The row is a button, not selectable text (that
/// would take the click): its context menu and ⌘C copy the command.
struct ToolLine: View {
    let entry: Entry
    /// The run goes on below: its trail segment runs from under the symbol
    /// to the next one's, beside the output when it shows.
    var trailBelow = false
    /// How far past its bottom the segment runs: to the next node's mark.
    var reach = StepTrail.reach
    /// A failed command's card opens by itself (board 15j) – in the
    /// running turn and under a fold the person opened – unless the person
    /// closed it.
    var opensFailed = false
    @Environment(\.inSubagent) private var inSubagent
    @Environment(\.waitingRequests) private var waitingRequests
    @Environment(\.editHunks) private var editHunks
    @Environment(\.editPatches) private var editPatches
    @Environment(\.editLines) private var editLines
    @Environment(\.modelNames) private var modelNames
    @Environment(\.editFolds) private var editFolds
    @Environment(\.toolOutputs) private var toolOutputs
    @State private var localOpen = false
    @FocusState private var focused: Bool

    @Environment(\.expandToolOutput) private var expandAll

    var body: some View {
        let card = cardOpen
        let block = card ? nil : shownOutput
        VStack(alignment: .leading, spacing: 2) {
            if let patch {
                foldRow
                if patchOpen { EditPatch(patch: patch) }
            } else if toolOutputs != nil {
                outputRow(open: card || block != nil)
            } else {
                toolRow
            }
            // sulky's own tools: a short line of the answer, the prompt it
            // sends or the error under the call (the TUI's).
            if block == nil, !card, let detail = entry.sulkyWords(modelName: { modelNames[$0]?[$1] })?.detail, !detail.isEmpty {
                Text(verbatim: detail).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                    .padding(.leading, StepTrail.indent)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityIdentifier("transcript.sulkyDetail")
            }
            if card {
                CommandCard(command: CommandInput.command(entry), output: cardOutput, facts: CommandFacts(entry),
                            all: toolOutputs?.showsAll(openKey) ?? false, showAll: { toolOutputs?.showAll(openKey) })
            } else if let block {
                ToolOutputBlock(output: block.text, cut: block.cut, all: toolOutputs?.showsAll(openKey) ?? false,
                                showAll: { toolOutputs?.showAll(openKey) })
            }
        }
        .background(alignment: .topLeading) {
            if trailBelow { TrailLine(path: TrailPath(from: StepTrail.below, beyond: reach)) }
        }
        // A card that opened by itself needs its output.
        .task(id: autoOpen) { if autoOpen { toolOutputs?.ask(entry.toolCallId) } }
    }

    // MARK: Command card

    /// An execute call, opened as the IN/OUT card instead of the plain
    /// output block (sulky's own tools and MCP calls keep theirs).
    private var isCommandCall: Bool {
        entry.kind == "tool_call" && entry.toolKind == "execute" && words == nil && mcpCall == nil && patch == nil
    }

    /// Whether the row has more to show than its line: output, a command
    /// it cannot show whole, a failure.
    private var commandHasMore: Bool {
        CommandInput.hasMore(entry, hasOutput: hasOutput, failed: failed)
    }

    /// What the card's OUT shows: the output; nothing, in words, when the
    /// daemon says the call put out none; nil while it is on its way.
    private var cardOutput: (text: String, cut: Int)? {
        if let o = output { return o }
        if !entry.hasOutput || toolOutputs?.output(entry.toolCallId)?.isEmpty == true { return ("", 0) }
        return nil
    }

    /// A failed command whose card opens by itself.
    private var autoOpen: Bool {
        opensFailed && isCommandCall && failed && toolOutputs?.opensItself(openKey) == true
    }

    /// The card shows: ⌥⌘O, opened by hand, or a failure's own opening –
    /// and the row has something to open.
    private var cardOpen: Bool {
        guard isCommandCall, toolOutputs != nil, commandHasMore else { return false }
        return expandAll || toolOutputs?.isOpen(openKey) == true || autoOpen
    }

    /// The hunks the edit folds open to (EditPatch); nil: it does not fold.
    private var patch: EditHunks.Patch? {
        entry.kind == "tool_call" ? editPatches[entry.toolCallId] : nil
    }

    private var patchOpen: Bool {
        guard patch != nil else { return false }
        return editFolds.map { $0.open.contains(entry.toolCallId) } ?? localOpen
    }

    /// The hunk words after the counts: “· 1 hunk” on an edit that folds
    /// open, “· 2 hunks · d shows them” on one whose lines the patch lacks.
    private var hunkWords: String? {
        if let patch { return EditHunks.count(patch.hunks.count) }
        guard entry.kind == "tool_call", let n = editHunks[entry.toolCallId] else { return nil }
        return EditHunks.words(n)
    }

    /// An edit that folds open (EditPatch): a chevron after its
    /// words; a click or → opens it, ← folds it.
    private var foldRow: some View {
        let open = patchOpen
        return toolRow
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture { fold(!open) }
            .help(open ? Text("Fold the hunks", comment: "Transcript: the tooltip and VoiceOver action of an open edit")
                       : Text("Show the hunks", comment: "Transcript: the tooltip and VoiceOver action of a folded edit"))
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(keys: [.rightArrow, .leftArrow]) { press in
                guard let next = Self.foldAction(press.key, press.modifiers) else { return .ignored }
                fold(next)
                return .handled
            }
            .modifier(rowCopy)
            .accessibilityValue(Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                          : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { fold(!open) }
            .accessibilityAction(named: open ? Text("Fold the hunks", comment: "Transcript: the tooltip and VoiceOver action of an open edit")
                                             : Text("Show the hunks", comment: "Transcript: the tooltip and VoiceOver action of a folded edit")) { fold(!open) }
            .accessibilityIdentifier("transcript.editRow")
    }

    private func fold(_ open: Bool) {
        if let editFolds {
            if open { editFolds.open.insert(entry.toolCallId) } else { editFolds.open.remove(entry.toolCallId) }
        } else {
            localOpen = open
        }
    }

    /// → opens an edit, ← folds it; nil: not a fold key.
    static func foldAction(_ key: KeyEquivalent, _ modifiers: EventModifiers) -> Bool? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return true
        case .leftArrow: return false
        default: return nil
        }
    }

    // MARK: Output

    /// The row asks the daemon for its call's output: a call's own row
    /// (a permission or decision shares the call's id, and would open it
    /// twice), in a transcript that keeps opened outputs.
    private var fetches: Bool {
        toolOutputs != nil && patch == nil && !entry.toolCallId.isEmpty && ["tool_call", "tool_failed"].contains(entry.kind)
    }

    /// What `ToolOutputs` keeps the row's state by: its call, or for a
    /// permission or decision (whose output is its arguments) the entry.
    private var openKey: String {
        fetches ? entry.toolCallId : "seq:\(entry.seq)"
    }

    /// The output the row's block shows; nil: it has none. ⌥⌘O brings it
    /// with the transcript (`Entry.output`), a row opened by hand fetched
    /// it (`ToolOutputs`); a permission or decision shows what it holds
    /// itself (`localOutput`).
    private var output: (text: String, cut: Int)? {
        if !entry.output.isEmpty { return (entry.output, entry.outputCut) }
        if fetches, let o = toolOutputs?.output(entry.toolCallId), !o.isEmpty { return (o.text, o.cut) }
        return localOutput.map { ($0, 0) }
    }

    /// Whether the row offers its output: what it holds, or what the
    /// daemon says its call put out (`Entry.hasOutput`) before it is
    /// fetched.
    private var hasOutput: Bool {
        output != nil || (fetches && entry.hasOutput && toolOutputs?.output(entry.toolCallId)?.isEmpty != true)
    }

    /// The output when its block shows: ⌥⌘O, or opened by hand.
    private var shownOutput: (text: String, cut: Int)? {
        guard patch == nil, expandAll || toolOutputs?.isOpen(openKey) == true else { return nil }
        return output
    }

    /// An MCP call's arguments as `key: value` lines, never the JSON the
    /// entry holds after its title; a permission's or decision's lines
    /// after its first; nil when nothing. A call's own row shows only what
    /// it put out, never the rest of a multi-line command.
    private var localOutput: String? {
        if let call = mcpCall {
            let lines = call.lines().joined(separator: "\n")
            return lines.isEmpty ? nil : lines
        }
        guard !["tool_call", "tool_failed"].contains(entry.kind) else { return nil }
        let lines = entry.text.components(separatedBy: "\n")
        guard lines.count > 1 else { return nil }
        let rest = lines.dropFirst().joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        return rest.isEmpty ? nil : rest
    }

    private func setOpen(_ on: Bool) {
        toolOutputs?.setOpen(openKey, on)
    }

    /// The row in a transcript that opens outputs: a button with a
    /// chevron when the call has output; focusable everywhere, for ⌘C.
    private func outputRow(open: Bool) -> some View {
        let has = isCommandCall ? commandHasMore : hasOutput
        let hint = open ? Text("Hide Output", comment: "Transcript: the tooltip and VoiceOver action of a tool row whose output shows")
                        : Text("Show Output", comment: "Transcript: the tooltip and VoiceOver action of a tool row with output")
        return toolRow
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture { if has { setOpen(!open) } }
            // Selectable text would take the click for itself.
            .textSelection(.disabled)
            .help(has ? hint : Text(verbatim: ""))
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(keys: [.rightArrow, .leftArrow]) { press in
                guard has, let next = Self.foldAction(press.key, press.modifiers) else { return .ignored }
                setOpen(next)
                return .handled
            }
            .modifier(rowCopy)
            .accessibilityValue(has ? Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                                : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")) : Text(verbatim: ""))
            .accessibilityAddTraits(has ? .isButton : [])
            .accessibilityActions {
                if has { Button { setOpen(!open) } label: { hint } }
            }
            .accessibilityIdentifier("transcript.toolRow")
    }

    /// Copy Command and Copy Output in the row's menu and for VoiceOver,
    /// ⌘C while it has focus; the focused row on `fill-1`.
    private var rowCopy: ToolRowCopy {
        ToolRowCopy(command: fullCommand, focused: focused,
                    hasOutput: hasOutput, copyOutput: copyOutput)
    }

    private func copyOutput() {
        if let o = output {
            FencedCode.copy(o.text)
            return
        }
        guard fetches, let toolOutputs else { return }
        let id = entry.toolCallId
        Task { if let text = await toolOutputs.text(id) { FencedCode.copy(text) } }
    }

    /// The whole command or title, not the row's middle cut: a decision's
    /// title, a failure without its leading “failed”, sulky's own tools
    /// and MCP calls in their words.
    var fullCommand: String {
        if let w = words { return w.plain }
        if let call = mcpCall { return call.lineWords }
        if isCommandCall, !entry.command.isEmpty { return entry.command }
        let text = stripGlyph(entry.text).trimmingCharacters(in: .whitespacesAndNewlines)
        switch entry.kind {
        case "decision": return Self.decision(text)?.title ?? text
        case "tool_failed":
            guard text.lowercased().hasPrefix("failed") else { return text }
            return String(text.dropFirst(6)).trimmingCharacters(in: CharacterSet(charactersIn: ": ").union(.whitespaces))
        default: return text
        }
    }

    private var toolRow: some View {
        let parts = withLines(Self.split(subject))
        return HStack(spacing: Space.s2) {
            // A failure: a red dot beside the words, not a symbol.
            if failed {
                Dot(color: Palette.red).frame(width: 13)
            } else if entry.kind == "permission", inSubagent || waitingRequests.contains(entry.seq) {
                // A call that waits on you carries the approval dot, a
                // subagent's ask always.
                StateDot(state: SessionState.needsApproval).frame(width: 13)
            } else if !isCommand, entry.kind == "decision", Self.decision(entry.text)?.allowed == true {
                Image(systemName: "checkmark.circle")
                    .font(.system(size: 11))
                    .frame(width: 13)
                    .foregroundStyle(Palette.dim)
            } else if let glyph = words != nil ? .other : ToolMotion.Kind(toolKind: entry.toolKind) {
                // Drawn, and at work while the call runs.
                ToolGlyph(kind: glyph, running: entry.kind == "tool_call" && ["pending", "in_progress"].contains(entry.toolStatus))
            } else {
                Image(systemName: toolSymbol(entry.toolKind))
                    .font(.system(size: 11))
                    .frame(width: 13)
                    .foregroundStyle(Palette.dim)
            }
            (words?.runs.text ?? mcpCall.map(mcpLine) ?? (isCommand ? commandLine(parts) : line(parts)))
                .lineLimit(1)
                .truncationMode(.middle)
            // After the words: an edit's hunks, or the call's output.
            if patch != nil || (toolOutputs != nil && (isCommandCall ? commandHasMore : output != nil)) {
                Image(systemName: (patch != nil ? patchOpen : isCommandCall ? cardOpen : shownOutput != nil) ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10))
                    .foregroundStyle(Palette.dim)
                    .accessibilityHidden(true)
            }
        }
        .frame(minHeight: StepTrail.row)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
    }

    /// The row for VoiceOver; an edit that folds open with its hunks
    /// (“Edit src/cart/tax.ts +12 −3, 1 hunk”, then its state).
    private var spoken: String {
        if let w = words { return [w.plain, w.detail].filter { !$0.isEmpty }.joined(separator: ", ") }
        if let call = mcpCall { return [call.lineWords, mcpState].filter { !$0.isEmpty }.joined(separator: " · ") }
        var text = stripGlyph(entry.text)
        if let n = daemonLines {
            text += ", " + String(localized: "\(n.added) lines added, \(n.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”")
        }
        guard patch != nil, let h = hunkWords else { return text }
        return text + ", " + h
    }

    /// The daemon's counts for an edit whose lines can be named, when its
    /// title has none of its own (`EditHunks.lines`).
    private var daemonLines: EditHunks.Lines? {
        guard entry.kind == "tool_call", let n = editLines[entry.toolCallId] else { return nil }
        let own = ToolCounts.split(entry.text)
        return own.added == nil && own.deleted == nil ? n : nil
    }

    /// The title's parts with the daemon's counts where it has none:
    /// “Edit src/cart/tax.ts +12 −3”, a 0 left out.
    private func withLines(_ p: (verb: String, arg: String, added: String, deleted: String)) -> (verb: String, arg: String, added: String, deleted: String) {
        guard p.added.isEmpty, p.deleted.isEmpty, let n = daemonLines else { return p }
        return (p.verb, p.arg, n.added > 0 ? "+\(n.added)" : "", n.deleted > 0 ? "−\(n.deleted)" : "")
    }

    /// A call of sulky's own tools in words, instead of the harness's
    /// title (“sulky: wait”, “execute”).
    private var words: SulkyWords? { entry.sulkyWords(modelName: { modelNames[$0]?[$1] }) }

    /// A permission for an MCP tool, and its decision, in words (subject,
    /// arguments), instead of the harness's title and the JSON after it.
    private var mcpCall: MCPCallWords? { MCPCallWords(call: entry) }

    /// What the MCP call's line says after its words: that it waits, or the
    /// decision's own outcome (“allowed once”, “denied”).
    private var mcpState: String {
        switch entry.kind {
        case "permission": waitingWords
        case "decision": Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule)?.words ?? ""
        default: ""
        }
    }

    private var waitingWords: String {
        inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                   : String(localized: "waiting for you", comment: "Tool line: a permission waits")
    }

    /// “Propose pull request “Builder 2026.12.139” · waiting for you”, or
    /// “Propose pull request · allowed once” for its decision.
    private func mcpLine(_ call: MCPCallWords) -> Text {
        var runs = TextRuns()
        runs.add(call.lineWords, Palette.ink)
        if !mcpState.isEmpty { runs.add(" · " + mcpState, Palette.dim) }
        return runs.text
    }

    private var failed: Bool { entry.kind == "tool_failed" || entry.toolStatus == "failed" }

    /// A command the agent ran: the verb from its status, the whole
    /// command in SF Mono (Transcript README).
    private var isCommand: Bool { entry.toolKind == "execute" && ["tool_call", "tool_failed", "decision", "permission"].contains(entry.kind) }

    /// “Ran npm test search”, “Ran npm run lint · allowed by policy
    /// “lint””, “Ran npm run build · failed – exited 2”.
    private func commandLine(_ p: (verb: String, arg: String, added: String, deleted: String)) -> Text {
        var runs = TextRuns()
        var command = p.arg.isEmpty ? p.verb : (p.verb.hasSuffix("·") ? p.arg : p.verb + " " + p.arg)
        var reason = ""
        if entry.kind == "tool_failed", let r = command.range(of: " – ", options: .backwards) {
            reason = String(command[r.upperBound...])
            command = String(command[..<r.lowerBound])
        }
        for prefix in ["Run ", "Ran ", "Running "] where command.hasPrefix(prefix) { command = String(command.dropFirst(prefix.count)) }
        let running = entry.kind == "tool_call" && ["pending", "in_progress"].contains(entry.toolStatus)
        let verb = entry.kind == "permission" ? String(localized: "Run", comment: "Tool line: a command that waits for approval")
            : running ? String(localized: "Running", comment: "Tool line: a command that runs")
            : String(localized: "Ran", comment: "Tool line: a command that ran")
        runs.add(verb + " ", Palette.dim)
        runs.add(command, Palette.ink, font: .style(.code))
        switch entry.kind {
        case "permission":
            runs.add(" · " + (inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                                         : String(localized: "waiting for you", comment: "Tool line: a permission waits")), Palette.dim)
        case "tool_failed":
            runs.add(" · " + String(localized: "failed", comment: "Tool line") + (reason.isEmpty ? "" : " – " + reason), Palette.ink)
        case "decision":
            if let d = Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule) { runs.add(" · " + d.words, Palette.dim) }
        default:
            if failed { runs.add(" · " + String(localized: "failed", comment: "Tool line"), Palette.ink) }
        }
        return runs.text
    }

    private func line(_ p: (verb: String, arg: String, added: String, deleted: String)) -> Text {
        var runs = TextRuns()
        runs.add(p.verb, Palette.dim)
        if !p.arg.isEmpty { runs.add(" " + p.arg, Palette.ink, font: .style(.code)) }
        if !p.added.isEmpty { runs.add(" " + p.added, Palette.add) }
        if !p.deleted.isEmpty { runs.add(" " + p.deleted, Palette.del) }
        // “Edit src/cart/tax.ts +12 −3 · 1 hunk ›”, or “· 2 hunks ·
        // d shows them” where the patch lacks the lines.
        if let hunkWords { runs.add(" · " + hunkWords, Palette.dim) }
        switch entry.kind {
        case "permission":
            runs.add(" · " + (inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                                         : String(localized: "waiting for you", comment: "Tool line: a permission waits")), Palette.dim)
        case "tool_failed": runs.add(" · " + String(localized: "failed", comment: "Tool line"), Palette.ink)
        case "decision": if let d = Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule) { runs.add(" · " + d.words, Palette.dim) }
        default: break
        }
        return runs.text
    }

    /// The line's subject: a decision's tool title, a failure without its
    /// leading “failed”, else the entry's first line.
    private var subject: String {
        let first = stripGlyph(entry.text.components(separatedBy: "\n").first ?? entry.text)
        switch entry.kind {
        case "decision":
            // The reviewer's “run docker compose up -d db” starts with a
            // capital, like every row's verb.
            let title = Self.decision(first)?.title ?? first
            return entry.decidedBy == "reviewer" && title.hasPrefix("run ") ? "Run " + title.dropFirst(4) : title
        case "tool_failed":
            guard first.lowercased().hasPrefix("failed") else { return first }
            return String(first.dropFirst(6)).trimmingCharacters(in: CharacterSet(charactersIn: ": ").union(.whitespaces))
        default: return first
        }
    }

    /// “allow_once: Run npm test” → the title and the decision in words.
    /// A decision's words: who answered when a rule did (“allowed by
    /// policy “lint””, the rule's pattern when it has no name), else how.
    static func decision(_ text: String, by: String = "", rule: String = "") -> (title: String, words: String, allowed: Bool)? {
        guard let r = text.range(of: ": ") else { return nil }
        let kind = String(text[..<r.lowerBound]), title = String(text[r.upperBound...])
        if by == "reviewer" {
            // The harness's own reviewer (Codex's Guardian Review): no
            // request of sulky's, the risk it named in place of a rule.
            let allowed = kind == Decision.allowOnce || kind == Decision.allowAlways
            let words = allowed ? String(localized: "allowed by the agent's reviewer", comment: "Tool line: the harness's own reviewer let the call run")
                                : String(localized: "denied by the agent's reviewer", comment: "Tool line: the harness's own reviewer stopped the call")
            return (title, rule.isEmpty ? words : words + " · " + String(localized: "risk \(rule)", comment: "Tool line: the risk level the agent's reviewer named"), allowed)
        }
        if by == "policy" {
            switch kind {
            case Decision.allowOnce, Decision.allowAlways:
                return (title, rule.isEmpty ? String(localized: "allowed by policy", comment: "Tool line: a rule allowed it")
                                            : String(localized: "allowed by policy “\(rule)”", comment: "Tool line: the named rule allowed it"), true)
            case Decision.rejectOnce, Decision.rejectAlways:
                return (title, rule.isEmpty ? String(localized: "denied by policy", comment: "Tool line: a rule denied it")
                                            : String(localized: "denied by policy “\(rule)”", comment: "Tool line: the named rule denied it"), false)
            default: break
            }
        }
        switch kind {
        case Decision.allowOnce: return (title, String(localized: "allowed once", comment: "Tool line: a decision"), true)
        case Decision.allowAlways: return (title, String(localized: "always allowed", comment: "Tool line: a decision"), true)
        case Decision.rejectOnce, Decision.rejectAlways: return (title, String(localized: "denied", comment: "Tool line: a decision"), false)
        case "cancelled": return (title, String(localized: "cancelled", comment: "Tool line: the request was cancelled"), false)
        default: return nil
        }
    }

    /// “Edit src/cart/tax.ts +12 −3” → verb, argument, counts. A decision
    /// (“Allowed by policy “lint” · npm run lint”) keeps its words; the part
    /// after the last “ · ” is the command.
    static func split(_ s: String) -> (verb: String, arg: String, added: String, deleted: String) {
        ToolLineParts.split(s)
    }
}

/// A subagent on the trail (SubagentHead): a node with its task
/// and how far it is, no card; its calls hang 21 pt in as an inner trail
/// while it runs or waits, and it folds to its report's first line once it
/// ended. A click on the row folds it; a click on the task or ↩ opens its
/// lane beside the transcript (`SubagentLane`) when the daemon named the
/// subagent, Space its Quick Look (`SubagentQuickLook`); while it shows
/// there the head stays closed with “beside →”. ⌘↩ (its lane widened) is
/// routed, not handled here: Allow Once would take it before any view
/// while an approval waits.
struct SubagentBranch: View {
    let spawn: Entry
    let children: [Entry]
    let ended: Bool
    /// The spine goes on after it: the line runs on beside the branch,
    /// `reach` past its bottom.
    var trailBelow = false
    var reach = StepTrail.reach
    @Environment(\.subagentInfo) private var info
    @Environment(\.subagentFolds) private var folds
    @Environment(\.openSubagent) private var openSubagent
    @Environment(\.subagentInLane) private var inLane
    @Environment(\.subagentHeadFocus) private var headFocus
    @State private var localOpen: Bool?
    @State private var quickLook = false
    @FocusState private var focused: Bool

    /// The subagent's id in the API (`Entry.spawns`); empty where the
    /// daemon names none, and then there is no focus to open.
    private var id: String { spawn.spawns }
    /// Folds are the spawn call's: there is one for every branch.
    private var foldKey: String { spawn.toolCallId }
    private var agent: Subagent? { id.isEmpty ? nil : info[id] }
    private var isEnded: Bool { TranscriptBlock.ended(spawn, ended, info) }
    /// Its lane is open beside the transcript.
    private var beside: Bool { !id.isEmpty && id == inLane }

    var body: some View {
        // Folded until the person opens it, also while it runs: several
        // subagents at once (a background one outlives its turn) would
        // bury the agent's own words under their calls. The strip and the
        // lane show what one does now.
        let isOpen = !beside && (folds?.open[foldKey] ?? localOpen ?? false)
        // Its nested spawns already carry a status (`blocks`).
        let inner = isOpen ? TranscriptBlock.blocks(children) : []
        VStack(alignment: .leading, spacing: 0) {
            head(isOpen)
            if isOpen, !inner.isEmpty {
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(inner) { TranscriptBlockView(block: $0) }
                }
                .environment(\.inSubagent, true)
                .padding(.leading, StepTrail.indent)
                .padding(.top, Space.s1)
                // The inner trail hangs from the head's lower edge.
                .background(alignment: .topLeading) {
                    if inner.first?.onTrail == true {
                        TrailLine(path: TrailPath(x: StepTrail.indent + StepTrail.x, from: 0, to: StepTrail.reach))
                    }
                }
            } else if !isOpen, let report {
                Text(verbatim: report)
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.leading, StepTrail.indent)
                    .padding(.top, 2)
            }
        }
        .background(alignment: .topLeading) {
            if trailBelow { TrailLine(path: TrailPath(from: StepTrail.below, beyond: reach)) }
        }
    }

    private func head(_ isOpen: Bool) -> some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "rectangle.stack")
                .font(.system(size: 11))
                .frame(width: 13)
                .foregroundStyle(Palette.dim)
            Text("Subagent", comment: "Transcript: a subagent's head").foregroundStyle(Palette.ink)
            Text(verbatim: task)
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(Text(verbatim: task))
                .onTapGesture { open() }
            Spacer(minLength: Space.s2)
            if beside { BesideTag() }
            Text(verbatim: facts)
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10))
                .frame(width: 10)
                .foregroundStyle(Palette.dim)
        }
        .frame(minHeight: StepTrail.row)
        .contentShape(Rectangle())
        .onTapGesture { if beside { open() } else { toggle(!isOpen) } }
        // → unfolds, ← folds, ↩ opens the lane, Space a Quick
        // Look.
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        // Where ⌘↩ opens its lane widened (scope `.lane`); a head the lazy
        // list drops gives that up.
        .onChange(of: focused) { _, f in if !id.isEmpty { headFocus?.callAsFunction((id: id, focused: f)) } }
        .onDisappear { if !id.isEmpty { headFocus?.callAsFunction((id: id, focused: false)) } }
        .onKeyPress(keys: [.rightArrow, .leftArrow, .return, .space]) { press in
            switch Self.action(press.key, press.modifiers) {
            case .fold(let open)?: toggle(open)
            case .focus?: guard canOpen else { return .ignored }; open()
            case .quickLook?: guard !id.isEmpty else { return .ignored }; quickLook.toggle()
            case nil: return .ignored
            }
            return .handled
        }
        .subagentQuickLook(id: id, isPresented: $quickLook)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: ([String(localized: "Subagent", comment: "Transcript: a subagent's head"), task, facts]
                + (beside ? [BesideTag.spoken] : [])).joined(separator: ", ")))
        .accessibilityValue(Text(isOpen ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                        : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAction(named: Text(isOpen ? String(localized: "Close", comment: "VoiceOver action: fold a subagent") : String(localized: "Open", comment: "VoiceOver action: unfold a subagent"))) { toggle(!isOpen) }
        .accessibilityAction(named: Text("Open Beside", comment: "VoiceOver action: open a subagent in its lane beside the transcript")) { open() }
        .accessibilityAction(named: Text("Quick Look", comment: "VoiceOver action: a subagent's last steps in a popover")) { if !id.isEmpty { quickLook = true } }
    }

    /// What a key on the head does.
    enum HeadAction: Equatable { case fold(Bool), focus, quickLook }

    static func action(_ key: KeyEquivalent, _ modifiers: EventModifiers) -> HeadAction? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return .fold(true)
        case .leftArrow: return .fold(false)
        case .return: return .focus
        case .space: return .quickLook
        default: return nil
        }
    }

    private var canOpen: Bool { !id.isEmpty && openSubagent != nil }

    private func open() {
        guard canOpen else { return }
        openSubagent?.callAsFunction(id)
    }

    private func toggle(_ open: Bool) {
        if let folds { folds.open[foldKey] = open } else { localOpen = open }
    }

    private var task: String {
        let t = stripGlyph(spawn.text)
        if !t.isEmpty { return t }
        return agent?.task ?? String(localized: "Subagent", comment: "Transcript: a subagent's head")
    }

    /// “running 2m · 9 tools · 3 files”, from the daemon's numbers, else
    /// counted from its entries.
    private var facts: String {
        if let a = agent { return SubagentWords.headline(a) }
        let status = spawn.agentStatus.isEmpty ? (isEnded ? SubagentStatus.unknown : SubagentStatus.running) : spawn.agentStatus
        let tools = children.filter { ["tool_call", "tool_failed", "permission"].contains($0.kind) && $0.parent == spawn.toolCallId }.count
        let end = isEnded ? (children.last?.ts ?? spawn.ts) : 0
        return SubagentWords.headline(status: status, startedAt: spawn.ts, endedAt: end, tools: tools, files: 0)
    }

    /// Its report's first line when folded: the daemon's report, else its
    /// last message.
    private var report: String? {
        let r = agent?.report ?? ""
        let text = r.isEmpty ? (children.last { $0.kind == "message" && $0.parent == spawn.toolCallId }?.text ?? "") : r
        let first = text.split(separator: "\n", omittingEmptySubsequences: true).first.map(String.init) ?? ""
        return first.isEmpty ? nil : first
    }
}

/// “beside →” on `fill-2` before a head's status while its lane is open.
struct BesideTag: View {
    static var spoken: String { String(localized: "shown beside the transcript", comment: "VoiceOver: a subagent's head whose lane is open") }

    var body: some View {
        Text("beside →", comment: "Transcript: a subagent's head whose lane is open beside the transcript")
            .font(.style(.meta))
            .foregroundStyle(Palette.ink)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Palette.fill2, in: RoundedRectangle(cornerRadius: Radius.key))
            .accessibilityLabel(Text(verbatim: Self.spoken))
            .accessibilityIdentifier("subagent.beside")
    }
}

/// Which subagents the person opened or closed, by id: kept per session,
/// so a branch keeps its state when the lazy list rebuilds it.
@MainActor @Observable final class SubagentFolds {
    var open: [String: Bool] = [:]
}

/// Underlines every occurrence of `words` (ignoring case), a search
/// hit: always in `ink`, never the text's colour – in `dim` words it would
/// read as a link (`linked`).
func underlined(_ text: AttributedString, _ words: [String]) -> AttributedString {
    var a = text
    for w in words where !w.isEmpty {
        var from = a.startIndex
        while from < a.endIndex, let r = a[from...].range(of: w, options: .caseInsensitive) {
            a[r].underlineStyle = Text.LineStyle(pattern: .solid, color: Palette.ink)
            from = r.upperBound
        }
    }
    return a
}

/// Inline Markdown of the agent's words; code spans in SF Mono, bare
/// URLs as links.
func markdown(_ s: String) -> AttributedString {
    let p = Perf.begin("markdown", log: false); defer { Perf.end(p) }
    return markdown(s, code: .style(.code))
}

/// Inline Markdown parsed once per text, for what the body draws again
/// and again without a memo of its own (thoughts); bounded.
@MainActor enum InlineMemo {
    private static var parsed: [String: AttributedString] = [:]
    static let limit = 2000

    static func inline(_ s: String) -> AttributedString {
        if let a = parsed[s] { return a }
        if parsed.count >= limit { parsed = [:] }
        let a = markdown(s)
        parsed[s] = a
        return a
    }
}

/// `markdown` off the main actor: the code font comes in.
nonisolated func markdown(_ s: String, code: Font) -> AttributedString {
    var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s)
    for run in a.runs where run.inlinePresentationIntent?.contains(.code) == true {
        a[run.range].font = code
    }
    return autolinked(a)
}

/// The agent's words as blocks (`messageBlocks`: text, tables, fenced
/// code, inline Markdown parsed) by entry, parsed once per text instead
/// of in every body pass (C0: `markdown` per message per pass). Parsing
/// many runs off the main actor: a new session's before its entries show
/// (`prepare`), a refresh's in the background with the words plain until
/// it lands; a few at a time (a streaming message) parse in place, so
/// they never flash plain. Per session (`owner`), bounded.
@Observable final class MarkdownMemo {
    struct Parsed {
        let text: String
        let value: [MessageBlock]
    }

    private(set) var parsed: [Int: Parsed] = [:]
    /// The session the parsed entries belong to.
    @ObservationIgnored private var owner: String?
    /// The messages' texts of the latest `fill`: a batch that lands late
    /// keeps only what is still current.
    @ObservationIgnored private var latest: [Int: String] = [:]
    @ObservationIgnored private var generation = 0
    /// Batches still parsing (tests wait for 0).
    @ObservationIgnored private(set) var pending = 0
    static let limit = 2000
    static let inPlace = 8
    /// Batches parsed off the main actor, started and done, for a test's
    /// diagnosis of a switch that never shows: a batch the pool never ran
    /// against one that never finished.
    nonisolated private static let batches = Mutex((started: 0, done: 0))
    nonisolated static var batchStats: String { batches.withLock { "\($0.started) started, \($0.done) done" } }

    /// The entry's blocks; one plain text block until they are parsed.
    func blocks(_ e: Entry) -> [MessageBlock] {
        if let p = parsed[e.seq], p.text == e.text { return p.value }
        return [.text(AttributedString(e.text))]
    }

    func clear() {
        generation += 1
        latest = [:]
        if !parsed.isEmpty { parsed = [:] }
    }

    /// Parses what `entries` lack: in place when few or `now`, else off
    /// the main actor.
    func fill(_ entries: [Entry], for owner: String? = nil, now: Bool = false) {
        if owner != self.owner {
            self.owner = owner
            clear()
        }
        latest = Self.texts(entries)
        let missing = latest.filter { parsed[$0.key]?.text != $0.value }.map { (seq: $0.key, text: $0.value) }
        guard !missing.isEmpty else { return }
        let code = Font.style(.code)
        if now || missing.count <= Self.inPlace {
            merge(missing.map { ($0.seq, $0.text, messageBlocks($0.text, code: code)) })
            return
        }
        let gen = generation
        pending += 1
        Task { [weak self] in
            let done = await Self.parse(missing, code: code)
            guard let self else { return }
            pending -= 1
            guard generation == gen else { return }
            merge(done)
        }
    }

    /// A new session's messages, parsed off the main actor while the
    /// previous session's transcript stays on screen; the memo changes
    /// owner only when they are done, so the switch shows them parsed.
    func prepare(_ entries: [Entry], for owner: String?) async {
        let texts = Self.texts(entries)
        let known = owner == self.owner ? parsed : [:]
        let missing = texts.filter { known[$0.key]?.text != $0.value }.map { (seq: $0.key, text: $0.value) }
        let gen = generation
        let done = missing.isEmpty ? [] : await Self.parse(missing, code: Font.style(.code))
        guard generation == gen else { return }
        if owner != self.owner {
            self.owner = owner
            generation += 1
            parsed = [:]
        }
        latest = texts
        merge(done)
    }

    private static func texts(_ entries: [Entry]) -> [Int: String] {
        Dictionary(entries.lazy.filter { $0.kind == "message" }.map { ($0.seq, $0.text) }, uniquingKeysWith: { $1 })
    }

    private static func parse(_ missing: [(seq: Int, text: String)], code: Font) async -> [(Int, String, [MessageBlock])] {
        let p = Perf.begin("markdown.batch")
        let done = await Task.detached {
            batches.withLock { $0.started += 1 }
            defer { batches.withLock { $0.done += 1 } }
            return missing.map { ($0.seq, $0.text, messageBlocks($0.text, code: code)) }
        }.value
        Perf.end(p, "\(done.count)")
        return done
    }

    private func merge(_ done: [(Int, String, [MessageBlock])]) {
        guard !done.isEmpty else { return }
        var next = parsed
        // Over the bound: only what the transcript still shows.
        if next.count + done.count > Self.limit { next = next.filter { latest[$0.key] != nil } }
        for (seq, text, value) in done where latest[seq] == text { next[seq] = Parsed(text: text, value: value) }
        parsed = next
    }
}

extension EnvironmentValues {
    /// Inside a subagent's branch: its asks carry the approval dot.
    @Entry var inSubagent = false
    /// The session's subagents by id (`session.subagents`), for the heads'
    /// status and numbers; empty: counted from the entries.
    @Entry var subagentInfo: [String: Subagent] = [:]
    /// The branches the person opened or closed; nil: kept by each view.
    @Entry var subagentFolds: SubagentFolds? = nil
    /// The finished turns the person opened or closed; nil: a fold row
    /// does not open.
    @Entry var turnFolds: TurnFolds? = nil
    /// The requests that wait on you now (`Approval.request_seq`): their
    /// calls carry the approval dot.
    @Entry var waitingRequests: Set<Int> = []
    /// Opens a subagent's lane (by `Subagent.id`).
    @Entry var openSubagent: EnvironmentAction<String>? = nil
    /// The subagent whose lane is open beside this transcript: its head
    /// stays closed and says “beside →”.
    @Entry var subagentInLane: String? = nil
    /// A subagent's head gained or lost keyboard focus (⌘↩ opens its lane
    /// widened).
    @Entry var subagentHeadFocus: EnvironmentAction<(id: String, focused: Bool)>? = nil
    /// The session's finished turns by the seq that ended each, for the
    /// turn dividers; empty: plain “turn ended” lines.
    @Entry var turnFacts: [Int: TurnFact] = [:]
    /// The workspaces that share the session's folder now, by title, for
    /// the note under a shared turn (`TurnFact.shared`); empty: unknown.
    @Entry var sharedFolderWith: [String] = []
    /// Opens the Diff window on a turn (by the seq that ended it).
    @Entry var openTurnDiff: EnvironmentAction<Int>? = nil
    /// The shown session's parsed Markdown; nil: parsed in the body.
    @Entry var markdownMemo: MarkdownMemo? = nil
    /// The seq of the agent's message still being written (the running
    /// turn's last block, `TranscriptBlock.streaming`): its sources list
    /// is cut from the body before it completes; nil: none streams.
    @Entry var streamingMessage: Int? = nil
    /// The hunks of each edit, by tool call id (`EditHunks`); empty: the
    /// edit lines say nothing about hunks.
    @Entry var editHunks: [String: Int] = [:]
    /// The hunks each edit folds open to (EditPatch), by tool call id;
    /// an edit without one does not fold.
    @Entry var editPatches: [String: EditHunks.Patch] = [:]
    /// The lines each edit added and removed (“+12 −3”), the daemon's
    /// counts by tool call id (`EditHunks.lines`); an edit without them
    /// shows only what its title says.
    @Entry var editLines: [String: EditHunks.Lines] = [:]
    /// Models as their harness lists them, by harness and value
    /// (`AppModel.modelNames`), for sulky's start calls on the trail.
    @Entry var modelNames: [String: [String: String]] = [:]
    /// The edits the person folded open; nil: kept by each row.
    @Entry var editFolds: EditFolds? = nil
    /// Opens the Diff window on a turn at a file (`TurnFileTarget`); nil:
    /// on the turn alone (`openTurnDiff`).
    @Entry var openTurnFile: EnvironmentAction<TurnFileTarget>? = nil
    /// What each finished turn changed, for the cards under the turn ends
    /// (TurnChanges); nil: no cards.
    @Entry var turnChanges: TurnChangesStore? = nil
    /// ⌥⌘O: every tool call shows its output block.
    @Entry var expandToolOutput = false
    /// The session's opened tool outputs (`ToolOutputs`); nil: tool rows
    /// do not open (a Quick Look, the project's activity).
    @Entry var toolOutputs: ToolOutputs? = nil
    /// Opens the Plan window of the shown workspace (the plan row's Read
    /// Plan); nil: not offered.
    @Entry var readPlan: EnvironmentAction<Void>? = nil
    /// The warnings the shown run began with (`Session.warnings`): the
    /// fallback for a daemon that does not flag the entry (`Entry.warning`);
    /// a `system` entry made of them is drawn as a warning row.
    @Entry var startWarnings: [String] = []
}

/// A start warning in the transcript, at its run's start: the result
/// line's look (a 6 pt yellow dot, the statement in `ink`) without its
/// hairline or slab, one line; the tooltip has all of it. Off the spine.
struct StartWarningRow: View {
    let text: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: Palette.yellow)
            Text(verbatim: text.replacingOccurrences(of: "\n", with: " · "))
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: 0)
        }
        .frame(minHeight: StepTrail.row)
        .help(Text(verbatim: text))
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("Warning: \(text)", comment: "VoiceOver: a warning from starting a session"))
        .accessibilityIdentifier("transcript.startWarning")
    }
}

/// An action in the environment (open a turn's diff, open a subagent),
/// called like a function as SwiftUI's `OpenURLAction`. Equal by `id` and
/// not by its closure, which never compares equal: a closure in the
/// environment would count as changed on every pass and redraw every row
/// that reads it. `id` names what the closure acts on (the shown session,
/// the app model), so a closure for something else is a change.
struct EnvironmentAction<Input>: Equatable {
    let id: AnyHashable
    let handler: (Input) -> Void

    init(id: AnyHashable, _ handler: @escaping (Input) -> Void) {
        self.id = id
        self.handler = handler
    }

    func callAsFunction(_ input: Input) { handler(input) }

    static func == (a: Self, b: Self) -> Bool { a.id == b.id }
}

/// The words of an edit's hunks (`EditHunks` in SulkyKit names them).
extension EditHunks {
    /// “2 hunks · d shows them”: d is Show Diff. For an edit whose hunks
    /// the session's patch does not hold, so it does not fold open.
    static func words(_ n: Int) -> String {
        n == 1 ? String(localized: "1 hunk · d shows it", comment: "Transcript: an edit's hunks and the key that opens the diff")
               : String(localized: "\(n) hunks · d shows them", comment: "Transcript: an edit's hunks and the key that opens the diff")
    }

    /// “1 hunk”, “2 hunks”: an edit that folds open (EditPatch).
    static func count(_ n: Int) -> String {
        String(localized: "\(n) hunks", comment: "Transcript: the hunks of an edit that folds open (plural)")
    }
}


/// The end of a turn (TurnRail), its spine's last node:
/// a hollow 9 pt square, “turn 7 ended after 1m 40s · 3 files”,
/// the weight badge and “+18k context”; no hairline across the transcript.
/// A click opens the Diff window on the turn. Under it, once the turn's
/// numbers are in, the TurnChanges card: fetched when
/// the node comes on screen, never for a turn that changed no files.
struct TurnDivider: View {
    @Environment(\.openTurnDiff) private var openTurnDiff
    @Environment(\.sharedFolderWith) private var sharedWith
    @Environment(\.turnChanges) private var turnChanges
    let entry: Entry
    let text: String
    let fact: TurnFact?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            node
            if let changes {
                TurnChangesCard(turn: entry.seq, changes: changes)
                    .padding(.leading, StepTrail.indent)
            }
        }
        // On screen: ask for its numbers (again once the turn's facts say
        // it changed files); off screen before the fetch began: give it up.
        .task(id: "\(turnChanges?.owner ?? "")/\(entry.seq)/\(fact?.files ?? 0)") {
            if let turnChanges, let fact, fact.files > 0 { turnChanges.want(entry.seq) }
        }
        .onDisappear { turnChanges?.drop(entry.seq) }
    }

    /// The card's numbers: none while loading, none for a turn without files.
    private var changes: TurnChanges? {
        guard let fact, fact.files > 0, let c = turnChanges?.changes[entry.seq], !c.files.isEmpty else { return nil }
        return c
    }

    @ViewBuilder private var node: some View {
        let line = HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            RoundedRectangle(cornerRadius: 2).strokeBorder(Palette.lineStrong, lineWidth: 1)
                .frame(width: 9, height: 9)
                .frame(width: StepTrail.column, height: StepTrail.row)
                .alignmentGuide(.firstTextBaseline) { _ in StepTrail.row / 2 + 4 }
                .accessibilityHidden(true)
            Text(verbatim: words).font(.style(.meta)).foregroundStyle(Palette.dim)
            if let w = fact?.weight { WeightBadge(weight: w) }
            if let a = fact?.added, a > 0 {
                Text("+\(ContextFill.tokens(a)) context", comment: "Transcript: the context a turn added").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            if let note = sharedNote {
                Text(verbatim: "· " + note).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
        if let fact, fact.files > 0, let openTurnDiff {
            Button { openTurnDiff(entry.seq) } label: { line.contentShape(Rectangle()) }
                .buttonStyle(.plain)
                .help(Text("Show this turn's changes", comment: "Transcript: the turn divider opens the Diff window"))
                .accessibilityAddTraits(.isButton)
        } else {
            line
        }
    }

    private var words: String {
        guard let fact, fact.files > 0 else { return text }
        let files = fact.files == 1 ? String(localized: "1 file", comment: "Diff window: a turn's files")
                                    : String(localized: "\(fact.files) files", comment: "Inspector: number of changed files")
        return text + " · " + files
    }

    private var spoken: String {
        var parts = [words]
        if let w = fact?.weight { parts.append(w.spoken) }
        if let a = fact?.added, a > 0 { parts.append(String(localized: "+\(ContextFill.tokens(a)) context", comment: "Transcript: the context a turn added")) }
        if let note = sharedNote { parts.append(note) }
        return parts.joined(separator: ", ")
    }

    /// The turn's snapshot saw another workspace's edits in the
    /// same folder, so its changes may hold them.
    private var sharedNote: String? {
        guard fact?.shared == true else { return nil }
        let who = sharedWith.isEmpty
            ? String(localized: "another workspace", comment: "Transcript: the note under a shared turn when no workspace that shares the folder is known")
            : sharedWith.formatted(.list(type: .and))
        return String(localized: "the folder is shared: its changes may include \(who)’s",
                      comment: "Transcript: under a turn whose snapshot may hold another workspace's edits; the argument names the workspaces that share the folder")
    }
}

/// A finished turn's work folded into one node (StepTrail): a
/// chevron in the symbol column, “Worked 1m 40s” in `ink`, then in `dim`
/// “· 4 reads · 2 edits +18 −4 · 2 commands”. A click, ↩ or Space opens
/// and closes it, → opens it, ← closes it.
struct TurnFoldRow: View {
    let fold: TurnFold
    @Environment(\.turnFolds) private var folds
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: Space.s2) {
            Image(systemName: fold.open ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .medium))
                .frame(width: StepTrail.column)
                .foregroundStyle(Palette.dim)
            // The transcript's stack selects its text, and selectable text
            // takes the click for itself; the row's words are a button's label.
            Self.words(fold.summary).text
                .lineLimit(1)
                .truncationMode(.tail)
                .textSelection(.disabled)
        }
        .frame(minHeight: StepTrail.row)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .onTapGesture { toggle(!fold.open) }
        .help(fold.open ? Text("Hide the steps", comment: "Transcript: the tooltip of an open turn's fold row")
                        : Text("Show the steps", comment: "Transcript: the tooltip of a folded turn's row"))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(keys: [.rightArrow, .leftArrow, .return, .space]) { press in
            guard let open = Self.action(press.key, press.modifiers, open: fold.open) else { return .ignored }
            toggle(open)
            return .handled
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: Self.spoken(fold.summary)))
        .accessibilityValue(Text(fold.open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                           : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { toggle(!fold.open) }
        .accessibilityIdentifier("transcript.turnFold")
    }

    private func toggle(_ open: Bool) {
        folds?.open[fold.key] = open
    }

    /// What a key on the row does: the fold's next state, nil for none.
    static func action(_ key: KeyEquivalent, _ modifiers: EventModifiers, open: Bool) -> Bool? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return true
        case .leftArrow: return false
        case .return, .space: return !open
        default: return nil
        }
    }

    /// “Worked 1m 40s · 4 reads · 2 edits +18 −4 · 2 commands”.
    static func words(_ s: TurnSummary) -> TextRuns {
        var runs = TextRuns()
        runs.add(worked(s.seconds, width: .narrow), Palette.ink)
        for p in s.parts {
            runs.add(" · " + count(p.category, p.count), Palette.dim)
            guard p.category == .edit else { continue }
            if s.added > 0 { runs.add(" +\(s.added)", Palette.add) }
            if s.deleted > 0 { runs.add(" −\(s.deleted)", Palette.del) }
        }
        return runs
    }

    /// “Worked 1 minute, 40 seconds, 4 reads, 2 edits, 18 lines added, 4 removed”.
    static func spoken(_ s: TurnSummary) -> String {
        var parts = [worked(s.seconds, width: .wide)]
        for p in s.parts {
            parts.append(count(p.category, p.count))
            if p.category == .edit, s.added + s.deleted > 0 {
                parts.append(String(localized: "\(s.added) lines added, \(s.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”"))
            }
        }
        return parts.joined(separator: ", ")
    }

    static func worked(_ seconds: Int?, width: Duration.UnitsFormatStyle.UnitWidth) -> String {
        guard let seconds else { return String(localized: "Worked", comment: "Transcript: a folded turn whose time is not known") }
        let took = Duration.seconds(seconds).formatted(.units(allowed: [.hours, .minutes, .seconds], width: width))
        return String(localized: "Worked \(took)", comment: "Transcript: a folded turn's time, “Worked 1m 40s”")
    }

    /// A kind of call and how many the turn made, in words.
    static func count(_ category: ToolCategory, _ n: Int) -> String {
        switch category {
        case .read: String(localized: "\(n) reads", comment: "Transcript: a folded turn's calls that read a file")
        case .search: String(localized: "\(n) searches", comment: "Transcript: a folded turn's searches")
        case .edit: String(localized: "\(n) edits", comment: "Transcript: a folded turn's calls that changed files")
        case .command: String(localized: "\(n) commands", comment: "Transcript: a folded turn's commands")
        case .fetch: String(localized: "\(n) fetches", comment: "Transcript: a folded turn's web fetches")
        case .subagent: String(localized: "\(n) subagents", comment: "Transcript: a folded turn's subagents")
        case .other: String(localized: "\(n) other tools", comment: "Transcript: a folded turn's other tool calls")
        }
    }
}

/// S, M, L or XL in a 4 pt box with a hairline (`mx-weight`).
struct WeightBadge: View {
    let weight: TurnWeight

    var body: some View {
        Text(verbatim: weight.rawValue)
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .padding(.horizontal, 5)
            .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
            .help(Text(verbatim: weight.spoken))
    }
}
