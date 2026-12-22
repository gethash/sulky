import Foundation

/// What a drop in the sidebar does to the layout (board 204). The view
/// decides which of these a pointer position means; the layout answers
/// with the new layout, unchanged when nothing would move.
public enum SidebarDrop: Equatable, Sendable {
    /// A project between two rows: before / after another project, in the
    /// other's list.
    case before(String)
    case after(String)
    /// Onto a project row: a group of the two.
    case onto(String)
    /// Onto or into a group header: the end of that group.
    case intoGroup(String)
    /// The line above the first group header: the end of the ungrouped.
    case ungroupedEnd
    /// A group before another group (nil: after the last one); dropping at
    /// the end of the ungrouped block is the same as before the first.
    case groupBefore(String?)
}

extension ProjectArrangement {
    /// The layout after dropping a project. A group-only drop leaves it
    /// as it is.
    public func dropping(project: String, _ drop: SidebarDrop, newGroupName: String) -> ProjectArrangement {
        switch drop {
        case .before(let other): moving(project, before: other)
        case .after(let other): moving(project, after: other)
        case .onto(let target): grouping(project, onto: target, name: newGroupName)
        case .intoGroup(let name): moving(project, intoGroup: name)
        case .ungroupedEnd: ungrouping(project)
        case .groupBefore: self
        }
    }

    /// The layout after dropping a group header: only among the groups,
    /// never onto a project or into a group.
    public func dropping(group: String, _ drop: SidebarDrop) -> ProjectArrangement {
        if case .groupBefore(let other) = drop { return movingGroup(group, before: other) }
        return self
    }

    /// Whether the project's list is a group's (the drop line indents).
    public func isGrouped(_ project: String) -> Bool { group(of: project) != nil }
}
