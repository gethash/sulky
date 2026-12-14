import Foundation

/// The sidebar's sections as the person laid them out: the projects that
/// belong to no group first, then each group with its projects, one level.
/// Built from `status.projects`, which the daemon sends in layout order with
/// `ProjectSummary.group` (empty = ungrouped). The same order serves the
/// Board's columns, the scope pop-up and Go › Project.
public struct SidebarLayout: Equatable, Sendable {
    public struct Group: Equatable, Sendable {
        public var name: String
        public var projects: [ProjectSummary]

        public init(name: String, projects: [ProjectSummary]) {
            self.name = name
            self.projects = projects
        }
    }

    /// The projects in no group, in order.
    public var ungrouped: [ProjectSummary]
    /// The groups in order, each with at least one project.
    public var groups: [Group]

    public init(ungrouped: [ProjectSummary] = [], groups: [Group] = []) {
        self.ungrouped = ungrouped
        self.groups = groups
    }

    /// Sections from projects in the daemon's order. A group stands where
    /// its first project does; the projects of one group are gathered even
    /// if they arrive apart.
    public init(projects: [ProjectSummary]) {
        var ungrouped: [ProjectSummary] = []
        var groups: [Group] = []
        for p in projects {
            if p.group.isEmpty {
                ungrouped.append(p)
            } else if let i = groups.firstIndex(where: { $0.name == p.group }) {
                groups[i].projects.append(p)
            } else {
                groups.append(Group(name: p.group, projects: [p]))
            }
        }
        self.init(ungrouped: ungrouped, groups: groups)
    }

    /// Every project in layout order: the ungrouped, then each group's.
    public var ordered: [ProjectSummary] {
        ungrouped + groups.flatMap(\.projects)
    }

    public var hasGroups: Bool { !groups.isEmpty }

    /// The name of the group that holds `project`; nil when ungrouped or
    /// unknown.
    public func group(of project: String) -> String? {
        groups.first { $0.projects.contains { $0.id == project } }?.name
    }

    /// The layout, for the moves that change it.
    public var arrangement: ProjectArrangement {
        ProjectArrangement(ungrouped: ungrouped.map(\.id),
                           groups: groups.map { ProjectArrangement.Group(name: $0.name, projects: $0.projects.map(\.id)) })
    }
}
