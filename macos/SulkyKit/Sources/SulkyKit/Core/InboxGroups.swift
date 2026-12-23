import Foundation

/// A planner's started workspaces in one Needs-you row (board 216, issue #36
/// A): two or more entries whose workspaces the same planner started
/// become one group row, folded by default. Pure: the entries come in the
/// list's order (urgency, then age), and the app says which entry belongs
/// to which planner and what state it waits in.
public enum InboxGroups {
    /// What waits under a group, by state.
    public struct Count: Equatable, Sendable {
        public var state: String
        public var count: Int

        public init(state: String, count: Int) {
            self.state = state
            self.count = count
        }
    }

    /// One group: the planner, its entries in the list's order, and what
    /// they wait for.
    public struct Group<Entry> {
        /// The planner's workspace ref; also the key its fold is
        /// remembered under.
        public var planner: String
        public var children: [Entry]
        /// Counts by state, most urgent first, zeros left out.
        public var counts: [Count]
        public var isOpen: Bool

        /// The state of the most urgent child: the row's dot.
        public var lead: String? { counts.first?.state }
        public var total: Int { children.count }
    }

    /// A row of the visible list: an entry, or a group's head.
    public enum Row<Entry> {
        /// `nested`: a child of an open group, one level in.
        case entry(Entry, nested: Bool)
        case group(Group<Entry>)

        public var entry: Entry? {
            if case .entry(let e, _) = self { return e }
            return nil
        }
    }

    /// The visible rows of one list (a section, or one split).
    /// - `planner`: the planner's ref for an entry that may group, nil for
    ///   one that never does (review entries, a workspace nobody started).
    /// - `state`: the state an entry waits in, as the counts name it.
    /// - `order`: the states, most urgent first.
    /// - `open`: the planners whose group is unfolded; every other is
    ///   folded.
    ///
    /// A group stands where its first (most urgent) child stands, and holds
    /// all of its children, which keep the list's order. A single entry of
    /// a planner stays a normal row.
    public static func rows<Entry>(_ entries: [Entry], planner: (Entry) -> String?, state: (Entry) -> String,
                                   order: [String], open: Set<String>) -> [Row<Entry>] {
        var members: [String: [Entry]] = [:]
        for e in entries {
            if let p = planner(e) { members[p, default: []].append(e) }
        }
        var emitted: Set<String> = []
        var out: [Row<Entry>] = []
        for e in entries {
            guard let p = planner(e), let all = members[p], all.count >= 2 else {
                out.append(.entry(e, nested: false))
                continue
            }
            guard emitted.insert(p).inserted else { continue }
            let isOpen = open.contains(p)
            out.append(.group(Group(planner: p, children: all, counts: counts(all.map(state), order: order), isOpen: isOpen)))
            if isOpen { out += all.map { .entry($0, nested: true) } }
        }
        return out
    }

    /// The counts of a list of states, most urgent first (`order`; a state
    /// the order does not name comes last, in first-seen order).
    public static func counts(_ states: [String], order: [String]) -> [Count] {
        var tally: [String: Int] = [:]
        var seen: [String] = []
        for s in states {
            if tally[s] == nil { seen.append(s) }
            tally[s, default: 0] += 1
        }
        let known = order.filter { tally[$0] != nil }
        let rest = seen.filter { !order.contains($0) }
        return (known + rest).map { Count(state: $0, count: tally[$0] ?? 0) }
    }

    /// The planners that have a group in these entries: two or more.
    public static func planners<Entry>(_ entries: [Entry], planner: (Entry) -> String?) -> Set<String> {
        var n: [String: Int] = [:]
        for e in entries { if let p = planner(e) { n[p, default: 0] += 1 } }
        return Set(n.filter { $0.value >= 2 }.keys)
    }
}

extension InboxGroups.Group: Equatable where Entry: Equatable {}
extension InboxGroups.Row: Equatable where Entry: Equatable {}
extension InboxGroups.Group: Sendable where Entry: Sendable {}
extension InboxGroups.Row: Sendable where Entry: Sendable {}
