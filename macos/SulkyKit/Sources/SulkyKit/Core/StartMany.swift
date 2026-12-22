import Foundation

/// The projects a new workspace goes to: one, several ticked in the
/// project chip's pop-over, or a whole sidebar group (board 521). Never
/// empty: the last one cannot be unticked.
public struct ManyTarget: Equatable, Sendable {
    public private(set) var ids: Set<String>

    public init(_ ids: [String]) {
        self.ids = Set(ids)
    }

    public var count: Int { ids.count }
    public var isMany: Bool { ids.count > 1 }

    public func contains(_ id: String) -> Bool { ids.contains(id) }

    /// Ticks or unticks a project; the last one stays.
    public mutating func toggle(_ id: String) {
        if ids.contains(id) {
            if ids.count > 1 { ids.remove(id) }
        } else {
            ids.insert(id)
        }
    }

    /// “Whole group: sites”: ticks every member, or – when all are ticked –
    /// unticks them, as far as another project stays ticked.
    public mutating func toggleGroup(_ members: [String]) {
        guard !members.isEmpty else { return }
        if isWhole(members) {
            let rest = ids.subtracting(members)
            if !rest.isEmpty { ids = rest }
        } else {
            ids.formUnion(members)
        }
    }

    /// Every member of the group is ticked.
    public func isWhole(_ members: [String]) -> Bool {
        !members.isEmpty && members.allSatisfy(ids.contains)
    }

    /// The projects in the sidebar's order: the ungrouped, then each
    /// group's; ones the layout does not know follow in id order.
    public func ordered(in layout: SidebarLayout) -> [String] {
        let known = layout.ordered.map(\.id).filter(ids.contains)
        return known + ids.subtracting(known).sorted()
    }

    /// What the project chip says.
    public enum Chip: Equatable, Sendable {
        /// One project (its id).
        case project(String)
        /// Two: “shop, blog”.
        case some([String])
        /// Three or more: “3 projects”.
        case count(Int)
        /// Exactly one sidebar group: “sites (3)”.
        case group(String, Int)
    }

    public func chip(in layout: SidebarLayout) -> Chip {
        let list = ordered(in: layout)
        if list.count == 1 { return .project(list[0]) }
        if let g = layout.groups.first(where: { $0.projects.count == list.count && Set($0.projects.map(\.id)) == ids }) {
            return .group(g.name, list.count)
        }
        return list.count == 2 ? .some(list) : .count(list.count)
    }

    /// The group that exactly these projects make, for the dry run's
    /// “(group sites)”.
    public func group(in layout: SidebarLayout) -> String? {
        if case .group(let name, _) = chip(in: layout) { return name }
        return nil
    }
}

/// What the dry run says about one project of a new workspace in several.
public enum ManyState: Equatable, Sendable {
    /// Ready: the base the new branch starts from (“main”; "" unknown).
    case ready(base: String)
    /// The name is held by an active workspace; the next free one. The
    /// project stays out until the name changes: nothing is renamed.
    case taken(suggestion: String)
    /// The repo has no commit: red, skipped.
    case noCommits
    /// Anything else the daemon refused, in its words.
    case failed(String)

    public var ready: Bool {
        if case .ready = self { return true }
        return false
    }
}

/// New workspace in several projects: the dry run's rows, what ticks, what
/// is sent and what the answer says.
public enum StartMany {
    public static let nameTaken = "workspace_name_taken"
    public static let repoNoCommits = "repo_no_commits"

    /// A project's state from its item of `workspace.create_many`. `text`
    /// is the daemon's message in the app's language, else its English
    /// error is used.
    public static func state(of item: WorkspaceCreateManyItem, text: String? = nil) -> ManyState {
        if item.error.isEmpty {
            let base = item.workspace?.repos.first { $0.isWorktree }?.base ?? ""
            return .ready(base: base)
        }
        switch item.errorMessage?.id {
        case nameTaken: return .taken(suggestion: item.errorMessage?.args["suggestion"] ?? "")
        case repoNoCommits: return .noCommits
        default: return .failed(text ?? item.error)
        }
    }

    /// The projects that start ticked: those the dry run found ready.
    public static func initialTicks(_ states: [String: ManyState]) -> Set<String> {
        Set(states.filter { $0.value.ready }.keys)
    }

    /// The projects that start, in the target's order: ready and ticked.
    public static func going(_ order: [String], states: [String: ManyState], ticked: Set<String>) -> [String] {
        order.filter { (states[$0]?.ready ?? false) && ticked.contains($0) }
    }

    /// “Start in 2 Projects”: what will start.
    public static func buttonCount(_ order: [String], states: [String: ManyState], ticked: Set<String>) -> Int {
        going(order, states: states, ticked: ticked).count
    }

    /// The projects left out, in order: unticked, in conflict or not
    /// checked yet.
    public static func staying(_ order: [String], states: [String: ManyState], ticked: Set<String>) -> [String] {
        order.filter { !((states[$0]?.ready ?? false) && ticked.contains($0)) }
    }

    /// What the answer of the start says per project: the workspace
    /// started, or not.
    public struct Outcome: Equatable, Sendable {
        /// Project → the branch it started on ("" when the answer names none).
        public var started: [String: String] = [:]
        public var failed: [String] = []

        public init(started: [String: String] = [:], failed: [String] = []) {
            self.started = started
            self.failed = failed
        }
    }

    public static func outcome(_ went: [String], items: [WorkspaceCreateManyItem]) -> Outcome {
        var o = Outcome()
        for id in went {
            if let item = items.first(where: { $0.project == id }), item.done {
                o.started[id] = item.workspace?.repos.first { $0.isWorktree && !$0.branch.isEmpty }?.branch ?? ""
            } else {
                o.failed.append(id)
            }
        }
        return o
    }
}
