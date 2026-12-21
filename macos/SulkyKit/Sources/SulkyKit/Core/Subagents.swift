import Foundation

/// Subagents beside the transcript: the tree the lanes,
/// the strip and the timeline all walk, without a view.
///
/// The tree comes from `Subagent.parent` alone. The daemon's list may be
/// partial (a parent from an earlier run, a child session it never saw) or,
/// from a broken log, even cyclic: every walk here guards against both, so
/// a subagent is never dropped, shown twice or walked forever.
public enum SubagentTree {
    /// The subagents from the top one down to `id`, by `Subagent.parent`;
    /// just `[id]` when its parents are unknown. A cycle stops the walk.
    public static func chain(_ id: String, byID: [String: Subagent]) -> [String] {
        var chain = [id]
        var seen: Set<String> = [id]
        var p = byID[id]?.parent ?? ""
        while !p.isEmpty, byID[p] != nil, seen.insert(p).inserted {
            chain.insert(p, at: 0)
            p = byID[p]?.parent ?? ""
        }
        return chain
    }

    /// Tree order: depth-first from the roots (parent "" or a parent not in
    /// the list), siblings by start, then id.
    public static func ordered(_ subs: [Subagent]) -> [Subagent] {
        nested(subs).map(\.subagent)
    }

    /// Tree order with each subagent's nesting: 1 for a root, one more per
    /// level. The depth is counted in the list, not taken from
    /// `Subagent.depth`, so that an indent never jumps past a missing
    /// parent. Subagents only reachable through a cycle start again as
    /// roots, the earliest first, so every one appears exactly once.
    public static func nested(_ subs: [Subagent]) -> [(subagent: Subagent, depth: Int)] {
        let before: (Subagent, Subagent) -> Bool = {
            $0.startedAt != $1.startedAt ? $0.startedAt < $1.startedAt : $0.id < $1.id
        }
        var byID: [String: Subagent] = [:]
        for s in subs where byID[s.id] == nil { byID[s.id] = s }
        let unique = byID.values.sorted(by: before)
        var children: [String: [Subagent]] = [:]
        for s in unique where !s.parent.isEmpty && byID[s.parent] != nil {
            children[s.parent, default: []].append(s)
        }
        var out: [(subagent: Subagent, depth: Int)] = []
        var seen: Set<String> = []
        func walk(_ s: Subagent, _ depth: Int) {
            guard seen.insert(s.id).inserted else { return }
            out.append((s, depth))
            for c in children[s.id] ?? [] { walk(c, depth + 1) }
        }
        for s in unique where s.parent.isEmpty || byID[s.parent] == nil { walk(s, 1) }
        for s in unique where !seen.contains(s.id) { walk(s, 1) }
        return out
    }

    /// Tree order, newest first: the top-level runs newest first, each
    /// followed by the runs it started (by `parent`), again newest first,
    /// at any depth. A run whose parent is not in the list counts as top
    /// level; a cycle in `parent` cannot hide or repeat a run.
    public static func newestFirst(_ subs: [Subagent]) -> [Subagent] {
        let ids = Set(subs.map(\.id))
        let newestFirst = Array(subs.reversed())
        var children: [String: [Subagent]] = [:]
        for a in newestFirst where !a.parent.isEmpty && ids.contains(a.parent) && a.parent != a.id {
            children[a.parent, default: []].append(a)
        }
        var out: [Subagent] = []
        var seen: Set<String> = []
        func walk(_ a: Subagent) {
            guard seen.insert(a.id).inserted else { return }
            out.append(a)
            for c in children[a.id] ?? [] { walk(c) }
        }
        for a in newestFirst where a.parent.isEmpty || !ids.contains(a.parent) || a.parent == a.id { walk(a) }
        // Runs only reachable through a cycle: still listed, newest first.
        for a in newestFirst { walk(a) }
        return out
    }

    /// The tree's rows in `newestFirst`'s order, without the subagents
    /// under a folded one.
    public static func visible(_ subs: [Subagent], folded: Set<String>) -> [Subagent] {
        let byID = Dictionary(subs.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        return newestFirst(subs).filter { a in
            var p = a.parent
            var seen: Set<String> = [a.id]
            while !p.isEmpty, let up = byID[p], seen.insert(p).inserted {
                if folded.contains(p) { return false }
                p = up.parent
            }
            return true
        }
    }

    /// Whether a subagent is over: done, failed, cancelled, or unknown (its
    /// end was never seen; it does not run any more as far as we know).
    public static func ended(_ status: String) -> Bool {
        status != SubagentStatus.running && status != SubagentStatus.waits
    }
}

/// Which subagent lane is open: one lane at a time, the
/// subagents above it folded to rails at its left. Opening a nested one
/// from a lane folds that lane to a rail; opening an unrelated one
/// replaces the stack.
public struct LaneStack: Equatable, Sendable {
    /// Outermost first; the last is the open lane, the others are rails.
    public private(set) var ids: [String] = []
    /// The lane takes the chat column's place (⌘↩).
    public var widened = false

    public init() {}

    /// The subagent whose lane is open.
    public var open: String? { ids.last }
    /// The folded lanes, outermost first.
    public var rails: [String] { Array(ids.dropLast()) }
    public var isEmpty: Bool { ids.isEmpty }

    /// Opens `id`'s lane. `chain` is `SubagentTree.chain(id, …)`, so it
    /// ends with `id`. A rail or the open lane itself cuts the stack back
    /// to it; a subagent below one in the stack keeps the stack down to
    /// that one and adds the levels between; any other replaces the stack.
    public mutating func open(_ id: String, chain: [String]) {
        let wasEmpty = ids.isEmpty
        defer { if wasEmpty { widened = false } }
        if let i = ids.firstIndex(of: id) {
            ids.removeSubrange((i + 1)...)
            return
        }
        if let i = ids.lastIndex(where: { chain.contains($0) }), let j = chain.firstIndex(of: ids[i]) {
            ids = Array(ids[...i]) + chain[(j + 1)...].filter { !ids[...i].contains($0) }
            if ids.last != id { ids.append(id) }
            return
        }
        ids = [id]
    }

    /// Esc: one level up; the last lane closes the stack.
    public mutating func up() {
        _ = ids.popLast()
        if ids.isEmpty { widened = false }
    }

    public mutating func close() {
        ids = []
        widened = false
    }

    /// Keeps the lanes whose subagents still exist; below the first that
    /// vanished nothing stays (a new run, another workspace).
    public mutating func retain(_ existing: Set<String>) {
        if let i = ids.firstIndex(where: { !existing.contains($0) }) {
            ids.removeSubrange(i...)
        }
        if ids.isEmpty { widened = false }
    }

    /// ⌥↑ ⌥↓: the subagent `step` places from the open one in `ordered`
    /// (tree order); nil past either end or with no lane open. An open
    /// subagent missing from `ordered` counts as before the first for a
    /// step down and after the last for a step up.
    public func neighbor(_ step: Int, in ordered: [String]) -> String? {
        guard let open, step != 0 else { return nil }
        let at: Int
        if let i = ordered.firstIndex(of: open) {
            at = i + step
        } else {
            at = step > 0 ? step - 1 : ordered.count + step
        }
        return ordered.indices.contains(at) ? ordered[at] : nil
    }
}

/// What a strip tile says under its task (live strip).
public enum StripNow: Equatable, Sendable {
    /// Its newest call (or the permission it waits on): the call's ACP
    /// kind and the first line of its title.
    case call(kind: String, text: String)
    /// The permission it waits on is an MCP tool call: the app words it
    /// like the approval card (`MCPCallWords`), not by the harness's title.
    case mcpAsk(MCPCallWords)
    /// Nothing from it for `StripTiles.quietAfterMs`; since its last entry.
    case quiet(sinceMs: Int)
    /// An ended one: the first line of its report.
    case report(String)
    case none
}

/// One subagent in the live strip above the composer.
public struct StripTile: Equatable, Sendable, Identifiable {
    public var id: String
    public var task: String
    public var status: String
    /// Nesting in the tree, 1 for the agent's own.
    public var depth: Int
    public var startedAt: Int
    public var endedAt: Int
    public var now: StripNow

    public init(id: String, task: String, status: String, depth: Int, startedAt: Int, endedAt: Int, now: StripNow) {
        self.id = id
        self.task = task
        self.status = status
        self.depth = depth
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.now = now
    }

    public var waits: Bool { status == SubagentStatus.waits }
    public var ended: Bool { SubagentTree.ended(status) }
}

/// The live strip's tiles: what runs or waits now, and what
/// ended during this turn, so a person sees the work without opening the
/// list.
public enum StripTiles {
    /// A running subagent with no entry for this long reads as quiet.
    public static let quietAfterMs = 60_000

    /// Waiting ones first (they need the person), then running ones in tree
    /// order, then those that ended at or after `turnStartMs`, newest end
    /// first. Waiting and running ones are never cut; ended ones beyond
    /// `maxTiles` tiles in all are counted in `moreDone` instead. A "now"
    /// only ever comes from the subagent's own entries.
    public static func make(subagents: [Subagent], entries: [Entry], turnStartMs: Int, nowMs: Int,
                            maxTiles: Int = 5) -> (tiles: [StripTile], moreDone: Int) {
        let own = Dictionary(grouping: entries.filter { !$0.subagent.isEmpty }, by: \.subagent)
        var waits: [StripTile] = [], running: [StripTile] = [], done: [StripTile] = []
        for (s, depth) in SubagentTree.nested(subagents) {
            let es = own[s.id] ?? []
            let ended = SubagentTree.ended(s.status)
            if ended, s.endedAt == 0 || s.endedAt < turnStartMs { continue }
            let tile = StripTile(id: s.id, task: s.task, status: s.status, depth: depth,
                                 startedAt: s.startedAt, endedAt: s.endedAt,
                                 now: now(s, es, nowMs: nowMs))
            if ended {
                done.append(tile)
            } else if s.status == SubagentStatus.waits {
                waits.append(tile)
            } else {
                running.append(tile)
            }
        }
        // Stable: equal ends keep tree order.
        done = done.enumerated().sorted {
            $0.element.endedAt != $1.element.endedAt ? $0.element.endedAt > $1.element.endedAt : $0.offset < $1.offset
        }.map(\.element)
        let room = max(0, maxTiles - waits.count - running.count)
        let shown = Array(done.prefix(room))
        return (waits + running + shown, done.count - shown.count)
    }

    /// Keep every active tile. Finished tiles take only the room left on
    /// the first row, including space for the button that opens the list.
    /// The caller wraps active tiles and the button if they need more rows.
    public static func fit(_ tiles: [StripTile], moreDone: Int, width: Double, tileWidth: Double,
                           moreWidth: Double, spacing: Double) -> (tiles: [StripTile], moreDone: Int) {
        let active = tiles.prefix { !$0.ended }.count
        let done = tiles.count - active
        for shown in stride(from: done, to: 0, by: -1) {
            let hidden = moreDone + done - shown
            let count = active + shown
            let required = Double(count) * tileWidth + Double(count - 1) * spacing + (hidden > 0 ? spacing + moreWidth : 0)
            if required <= width { return (Array(tiles.prefix(count)), hidden) }
        }
        return (Array(tiles.prefix(active)), moreDone + done)
    }

    static func now(_ s: Subagent, _ es: [Entry], nowMs: Int) -> StripNow {
        if SubagentTree.ended(s.status) {
            let line = firstLine(s.report)
            return line.isEmpty ? .none : .report(line)
        }
        let call = es.last { ["tool_call", "tool_failed", "permission", "subagent"].contains($0.kind) }
        if s.status == SubagentStatus.waits {
            if let p = es.last(where: { $0.kind == "permission" }) {
                if let call = MCPCallWords(permission: p) { return .mcpAsk(call) }
                return .call(kind: "permission", text: firstLine(p.text))
            }
            return call.map { .call(kind: $0.toolKind, text: firstLine($0.text)) } ?? .none
        }
        let last = es.map(\.ts).max() ?? s.startedAt
        if nowMs - last >= quietAfterMs { return .quiet(sinceMs: last) }
        return call.map { .call(kind: $0.toolKind, text: firstLine($0.text)) } ?? .none
    }
}

/// The first line with text in it, trimmed; "" when there is none.
func firstLine(_ s: String) -> String {
    for line in s.split(whereSeparator: \.isNewline) {
        let t = line.trimmingCharacters(in: .whitespaces)
        if !t.isEmpty { return t }
    }
    return ""
}

/// A call on a timeline row.
public struct TimelineTick: Equatable, Sendable {
    /// Seconds from the turn's start.
    public var t: Double
    /// The entry's seq: a click scrolls the lane to it.
    public var seq: Int
    /// The call changes files (edit, delete, move).
    public var edit: Bool
    /// The first line of the call's title, for the tooltip.
    public var text: String

    public init(t: Double, seq: Int, edit: Bool, text: String) {
        self.t = t
        self.seq = seq
        self.edit = edit
        self.text = text
    }
}

/// One row of the timeline: the agent's own (`id` "") or a subagent's.
public struct TimelineRow: Equatable, Sendable, Identifiable {
    /// The subagent; "" for the agent's own row.
    public var id: String
    public var task: String
    /// 0 for the agent, 1 for its own subagents, one more per level.
    public var depth: Int
    public var status: String
    /// The bar, in seconds from the turn's start; `end` nil while it runs
    /// (the bar reaches the now line).
    public var start: Double
    public var end: Double?
    public var ticks: [TimelineTick]
    /// Where it asked for permission.
    public var asks: [Double]
    /// A running one that has said nothing for a minute: quiet from here.
    public var quietFrom: Double?
    public var failed: Bool
    public var ended: Bool
    /// Seconds from the subagent's own start to now while it runs or waits:
    /// what the list says, which the bar cannot when the turn has ended
    /// (or it started before it) while the subagent still works. nil for an
    /// ended one and the agent's own row.
    public var openFor: Double?

    public init(id: String, task: String, depth: Int, status: String, start: Double, end: Double?,
                ticks: [TimelineTick] = [], asks: [Double] = [], quietFrom: Double? = nil,
                failed: Bool = false, ended: Bool = false, openFor: Double? = nil) {
        self.id = id
        self.task = task
        self.depth = depth
        self.status = status
        self.start = start
        self.end = end
        self.ticks = ticks
        self.asks = asks
        self.quietFrom = quietFrom
        self.failed = failed
        self.ended = ended
        self.openFor = openFor
    }

    /// How long it ran, or has run so far: to its end, else from its own
    /// start to now, else to the turn's end `duration`.
    public func ran(turnDuration duration: Double) -> Double {
        openFor ?? ((end ?? duration) - start)
    }
}

/// The turn's timeline: one row per subagent at work in the
/// turn under the agent's own, on a shared time axis that always fits the
/// width – a long turn is compressed, never scrolled.
public struct TimelineLayout: Equatable, Sendable {
    public var rows: [TimelineRow]
    /// Seconds from the turn's start to its end (or now), at least 1.
    public var duration: Double
    public var turnStartMs: Int

    public init(rows: [TimelineRow], duration: Double, turnStartMs: Int) {
        self.rows = rows
        self.duration = duration
        self.turnStartMs = turnStartMs
    }

    /// The axis steps, in seconds, from the finest up.
    public static let steps: [Double] = [30, 60, 120, 300, 600, 1200, 1800, 3600]

    /// The current turn: from the agent's last prompt to the first turn end
    /// after it (nil while it runs); nil without a prompt.
    public static func turnBounds(_ entries: [Entry]) -> (startMs: Int, endMs: Int?)? {
        guard let p = entries.lastIndex(where: { $0.kind == "prompt" && $0.subagent.isEmpty }) else { return nil }
        let end = entries[(p + 1)...].first { $0.kind == "turn_end" && $0.subagent.isEmpty }
        return (entries[p].ts, end?.ts)
    }

    /// Rows for the turn from `turnStartMs` to `turnEndMs` (nil: it runs,
    /// up to `nowMs`). The agent's row comes first; then every subagent
    /// that overlaps the turn, in tree order: started by the turn's end
    /// and not ended before its start.
    public static func make(subagents: [Subagent], entries: [Entry], turnStartMs: Int, turnEndMs: Int?,
                            nowMs: Int) -> TimelineLayout {
        let endMs = turnEndMs ?? nowMs
        let duration = max(1, Double(endMs - turnStartMs) / 1000)
        func sec(_ ms: Int) -> Double { min(duration, max(0, Double(ms - turnStartMs) / 1000)) }
        let inTurn = entries.filter { $0.ts >= turnStartMs && $0.ts <= endMs }
        let own = Dictionary(grouping: inTurn, by: \.subagent)
        let all = Dictionary(grouping: entries.filter { !$0.subagent.isEmpty }, by: \.subagent)

        func ticks(_ es: [Entry]) -> [TimelineTick] {
            es.filter { $0.kind == "tool_call" || $0.kind == "tool_failed" }.map {
                TimelineTick(t: sec($0.ts), seq: $0.seq, edit: ["edit", "delete", "move"].contains($0.toolKind),
                             text: firstLine($0.text))
            }
        }
        func asks(_ es: [Entry]) -> [Double] { es.filter { $0.kind == "permission" }.map { sec($0.ts) } }

        let mine = own[""] ?? []
        var rows = [TimelineRow(id: "", task: "", depth: 0,
                                status: turnEndMs == nil ? SubagentStatus.running : SubagentStatus.done,
                                start: 0, end: turnEndMs == nil ? nil : duration,
                                ticks: ticks(mine), asks: asks(mine), ended: turnEndMs != nil)]
        for (s, depth) in SubagentTree.nested(subagents) {
            let ended = SubagentTree.ended(s.status)
            let es = own[s.id] ?? []
            if s.startedAt > endMs { continue }
            if ended {
                // An end never seen (unknown): judged by its start or its entries.
                if s.endedAt > 0 ? s.endedAt < turnStartMs : s.startedAt < turnStartMs && es.isEmpty { continue }
            }
            let start = sec(s.startedAt)
            var end: Double?
            if ended {
                end = max(start, s.endedAt > 0 ? sec(s.endedAt) : es.map { sec($0.ts) }.max() ?? start)
            }
            var quiet: Double?
            if s.status == SubagentStatus.running {
                let last = all[s.id]?.map(\.ts).max() ?? s.startedAt
                if nowMs - last >= StripTiles.quietAfterMs { quiet = max(start, sec(last)) }
            }
            rows.append(TimelineRow(id: s.id, task: s.task, depth: depth, status: s.status, start: start, end: end,
                                    ticks: ticks(es), asks: asks(es), quietFrom: quiet,
                                    failed: s.status == SubagentStatus.failed, ended: ended,
                                    openFor: !ended && s.startedAt > 0 ? max(0, Double(nowMs - s.startedAt) / 1000) : nil))
        }
        return TimelineLayout(rows: rows, duration: duration, turnStartMs: turnStartMs)
    }

    /// Where `t` seconds lie on a timeline `width` points wide: 0…duration
    /// fits 0…width, clamped to it.
    public func x(_ t: Double, width: Double) -> Double {
        min(width, max(0, t / duration * width))
    }

    /// The labelled axis times in seconds: every step of the finest one
    /// whose labels stay `minLabelGap` points apart, from 0 to the end.
    public func axis(width: Double, minLabelGap: Double = 70) -> [Double] {
        let step = Self.steps.first { $0 / duration * width >= minLabelGap } ?? Self.steps.last!
        return Array(stride(from: 0, through: duration, by: step))
    }

    /// "m:ss", from an hour "h:mm:ss".
    public static func label(_ t: Double) -> String {
        let s = max(0, Int(t.rounded(.down)))
        let (h, m, r) = (s / 3600, s / 60 % 60, s % 60)
        return h > 0 ? String(format: "%d:%02d:%02d", h, m, r) : String(format: "%d:%02d", m, r)
    }

    /// An axis label closer than `gap` points to the now line would collide
    /// with the now label: it is left out.
    public func hidesLabel(_ t: Double, nowAt: Double?, width: Double, gap: Double = 24) -> Bool {
        guard let nowAt else { return false }
        return abs(x(t, width: width) - x(nowAt, width: width)) < gap
    }

    /// What a click at `x` on row `row` hits: the nearest tick within
    /// `tolerance` points (the lane scrolls to its entry), else the row's
    /// bar (the lane opens), else nothing.
    public func hit(x: Double, row: Int, width: Double, tolerance: Double = 4) -> (subagent: String, seq: Int?)? {
        guard rows.indices.contains(row) else { return nil }
        let r = rows[row]
        let near = r.ticks.map { ($0, abs(self.x($0.t, width: width) - x)) }
            .filter { $0.1 <= tolerance }
            .min { $0.1 < $1.1 }
        if let near { return (r.id, near.0.seq) }
        let from = self.x(r.start, width: width), to = self.x(r.end ?? duration, width: width)
        return x >= from && x <= to ? (r.id, nil) : nil
    }
}

/// A turn of the loaded transcript, for the timeline's turn menu.
public struct TimelineTurn: Equatable, Sendable {
    public var startMs: Int
    /// nil while it runs.
    public var endMs: Int?
    /// The turn end's seq, which numbers the turn in the session's
    /// history; nil while it runs or when it ended without one.
    public var endSeq: Int?

    public init(startMs: Int, endMs: Int?, endSeq: Int?) {
        self.startMs = startMs
        self.endMs = endMs
        self.endSeq = endSeq
    }
}

extension TimelineLayout {
    /// Every turn the loaded entries show, oldest first: from a prompt of
    /// the agent's to the first turn end after it. A turn a later prompt
    /// overtook without an end ends at that prompt; only the last one can
    /// still run. The last one matches `turnBounds`.
    public static func turns(_ entries: [Entry]) -> [TimelineTurn] {
        let prompts = entries.indices.filter { entries[$0].kind == "prompt" && entries[$0].subagent.isEmpty }
        return prompts.enumerated().map { n, p in
            let next = n + 1 < prompts.count ? prompts[n + 1] : nil
            let end = entries[(p + 1)...].first { $0.kind == "turn_end" && $0.subagent.isEmpty }
            if let end, next.map({ end.seq < entries[$0].seq }) ?? true {
                return TimelineTurn(startMs: entries[p].ts, endMs: end.ts, endSeq: end.seq)
            }
            return TimelineTurn(startMs: entries[p].ts, endMs: next.map { entries[$0].ts }, endSeq: nil)
        }
    }
}
