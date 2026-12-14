import Foundation

/// The person's project layout and the moves that change it: the pure side
/// of dragging a project between rows, onto another project and onto a
/// group header, and of the menus and VoiceOver actions that do the same.
/// Every move returns a new layout; `params` is what `project.arrange`
/// takes (the full layout: the ungrouped ids in order, then the groups in
/// order).
///
/// The rules: one level of groups; a group left empty disappears; a project
/// is in the layout once; names are trimmed, at most `maxName` characters
/// and unique. A move that cannot happen (an unknown id, a drop on itself)
/// returns the layout unchanged, so the caller can compare and skip the
/// call.
public struct ProjectArrangement: Equatable, Sendable {
    public struct Group: Equatable, Sendable {
        public var name: String
        public var projects: [String]

        public init(name: String, projects: [String]) {
            self.name = name
            self.projects = projects
        }
    }

    /// The daemon's limit (`config.MaxGroupName`).
    public static let maxName = 64

    public var ungrouped: [String]
    public var groups: [Group]

    public init(ungrouped: [String] = [], groups: [Group] = []) {
        self.ungrouped = ungrouped
        self.groups = groups
    }

    /// What `project.arrange` takes.
    public var params: ProjectArrangeParams {
        ProjectArrangeParams(projects: ungrouped, groups: groups.map { ProjectGroup(name: $0.name, projects: $0.projects) })
    }

    /// Every project id in layout order.
    public var ordered: [String] { ungrouped + groups.flatMap(\.projects) }

    /// Where a project goes: among the ungrouped or in a group, before
    /// another project of that list (`before` nil, or not in the list: at
    /// its end).
    public enum Place: Equatable, Sendable {
        case ungrouped(before: String?)
        case group(String, before: String?)
    }

    public func group(of project: String) -> String? {
        groups.first { $0.projects.contains(project) }?.name
    }

    // MARK: Projects

    /// `project` taken out of where it is and put at `place`.
    public func moving(_ project: String, to place: Place) -> ProjectArrangement {
        guard ordered.contains(project) else { return self }
        var out = removing(project)
        switch place {
        case .ungrouped(let before):
            if before == project { return self }
            out.ungrouped.insert(project, at: out.ungrouped.firstIndex { $0 == before } ?? out.ungrouped.count)
        case .group(let name, let before):
            if before == project { return self }
            guard let g = out.groups.firstIndex(where: { $0.name == name }) else { return self }
            out.groups[g].projects.insert(project, at: out.groups[g].projects.firstIndex { $0 == before } ?? out.groups[g].projects.count)
        }
        return out.droppingEmptyGroups()
    }

    /// `project` right before another project, in the other's list: the
    /// drop line above a row.
    public func moving(_ project: String, before other: String) -> ProjectArrangement {
        guard project != other, let place = place(of: other, after: false) else { return self }
        return moving(project, to: place)
    }

    /// `project` right after another project, in the other's list: the drop
    /// line below a row.
    public func moving(_ project: String, after other: String) -> ProjectArrangement {
        guard project != other, let place = place(of: other, after: true) else { return self }
        return moving(project, to: place)
    }

    /// Dropping `project` onto the row of `target`: a group of the two, the
    /// target first, as the first group, named `name` (made unique). Onto a
    /// row that already sits in a group the project joins that group right
    /// after the target: a group holds projects only.
    public func grouping(_ project: String, onto target: String, name: String) -> ProjectArrangement {
        guard project != target, ordered.contains(project), ordered.contains(target) else { return self }
        if group(of: target) != nil { return moving(project, after: target) }
        var out = removing(project).removing(target)
        out.groups.insert(Group(name: out.uniqueName(name), projects: [target, project]), at: 0)
        return out.droppingEmptyGroups()
    }

    /// A group made from one project: New Group from Project.
    public func grouping(_ project: String, name: String) -> ProjectArrangement {
        guard ordered.contains(project) else { return self }
        var out = removing(project)
        out.groups.insert(Group(name: out.uniqueName(name), projects: [project]), at: 0)
        return out.droppingEmptyGroups()
    }

    /// Dropping onto a group header: the end of the group.
    public func moving(_ project: String, intoGroup name: String) -> ProjectArrangement {
        moving(project, to: .group(name, before: nil))
    }

    /// No Group: the end of the ungrouped.
    public func ungrouping(_ project: String) -> ProjectArrangement {
        moving(project, to: .ungrouped(before: nil))
    }

    /// Move Up / Move Down, a place at a time through the whole layout: past
    /// a list's edge the project goes into the neighbouring list (the
    /// ungrouped, then each group in order). Nil when it is already at the
    /// end it moves toward.
    public func moved(_ project: String, by step: Int) -> ProjectArrangement? {
        let lists: [[String]] = [ungrouped] + groups.map(\.projects)
        guard let l = lists.firstIndex(where: { $0.contains(project) }), let i = lists[l].firstIndex(of: project) else { return nil }
        func place(_ list: Int, before: String?) -> Place {
            list == 0 ? .ungrouped(before: before) : .group(groups[list - 1].name, before: before)
        }
        let result: ProjectArrangement
        if step < 0 {
            if i > 0 { result = moving(project, to: place(l, before: lists[l][i - 1])) }
            else if l > 0 { result = moving(project, to: place(l - 1, before: nil)) }
            else { return nil }
        } else {
            if i + 1 < lists[l].count {
                result = moving(project, to: place(l, before: i + 2 < lists[l].count ? lists[l][i + 2] : nil))
            } else if l + 1 < lists.count {
                result = moving(project, to: place(l + 1, before: lists[l + 1].first))
            } else { return nil }
        }
        return result == self ? nil : result
    }

    // MARK: Groups

    /// A group dragged to stand before another group (`other` nil: last).
    /// Dropping at the end of the ungrouped block is the same as before the
    /// first group. A group never lands inside another.
    public func movingGroup(_ name: String, before other: String?) -> ProjectArrangement {
        guard let i = groups.firstIndex(where: { $0.name == name }), other != name else { return self }
        var out = self
        let g = out.groups.remove(at: i)
        out.groups.insert(g, at: out.groups.firstIndex { $0.name == other } ?? out.groups.count)
        return out
    }

    /// Move Up / Move Down for a group header; nil at the end it moves
    /// toward.
    public func movedGroup(_ name: String, by step: Int) -> ProjectArrangement? {
        guard let i = groups.firstIndex(where: { $0.name == name }) else { return nil }
        let j = i + (step < 0 ? -1 : 1)
        guard groups.indices.contains(j) else { return nil }
        var out = self
        out.groups.swapAt(i, j)
        return out
    }

    /// The name trimmed and checked: nil when empty, too long or another
    /// group's. The group's own name (`renaming`) counts as free.
    public func validName(_ name: String, renaming old: String? = nil) -> String? {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !n.isEmpty, n.count <= Self.maxName else { return nil }
        if groups.contains(where: { $0.name == n && $0.name != old }) { return nil }
        return n
    }

    /// Renaming keeps the position; an invalid name leaves the layout as it
    /// is.
    public func renaming(_ old: String, to name: String) -> ProjectArrangement {
        guard let i = groups.firstIndex(where: { $0.name == old }), let n = validName(name, renaming: old), n != old else { return self }
        var out = self
        out.groups[i].name = n
        return out
    }

    /// Ungroup: the group's projects join the end of the ungrouped, in
    /// their order, and the group goes.
    public func ungroupingGroup(_ name: String) -> ProjectArrangement {
        guard let i = groups.firstIndex(where: { $0.name == name }) else { return self }
        var out = self
        out.ungrouped += out.groups.remove(at: i).projects
        return out
    }

    /// The layout without groups that hold no project.
    public func droppingEmptyGroups() -> ProjectArrangement {
        var out = self
        out.groups.removeAll { $0.projects.isEmpty }
        return out
    }

    // MARK: Helpers

    private func removing(_ project: String) -> ProjectArrangement {
        var out = self
        out.ungrouped.removeAll { $0 == project }
        for i in out.groups.indices { out.groups[i].projects.removeAll { $0 == project } }
        return out
    }

    /// The place right before or after another project, in its own list.
    private func place(of other: String, after: Bool) -> Place? {
        if let i = ungrouped.firstIndex(of: other) {
            return .ungrouped(before: after ? (i + 1 < ungrouped.count ? ungrouped[i + 1] : nil) : other)
        }
        for g in groups {
            if let i = g.projects.firstIndex(of: other) {
                return .group(g.name, before: after ? (i + 1 < g.projects.count ? g.projects[i + 1] : nil) : other)
            }
        }
        return nil
    }

    /// `name` trimmed and cut to the limit, numbered when a group has it:
    /// "New Group", "New Group 2".
    private func uniqueName(_ name: String) -> String {
        let base = String(name.trimmingCharacters(in: .whitespacesAndNewlines).prefix(Self.maxName - 4))
        let taken = Set(groups.map(\.name))
        guard taken.contains(base) else { return base }
        var n = 2
        while taken.contains("\(base) \(n)") { n += 1 }
        return "\(base) \(n)"
    }
}
