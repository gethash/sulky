import AppKit
import SulkyKit
import SwiftUI

/// The sidebar lists Needs you in the daemon's order (approval, error, setup
/// failed, rate limit, stalled, waiting), then the projects as a tree with
/// their workspaces by title, and at the foot the plan meter and the
/// daemon (SidebarFoot).
struct Sidebar: View {
    @Environment(AppModel.self) private var model
    @Environment(\.sidebarRowSize) private var rowSize
    @Environment(\.galleryFlat) private var flat
    /// The rows' hints (the hover card in words) are built only for
    /// VoiceOver: every card's text on every board refresh costs more than
    /// the rest of the tree.
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @FocusState private var focused: Bool
    /// What is being dragged, and where a drop would land (SidebarDragDrop).
    @State private var dragging: SidebarDragItem?
    @State private var feedback: DropFeedback?
    /// The foot's details open in this window (⌃⌘U).
    @SceneStorage("sidebar.footExpanded") private var savedFootExpanded = false

    /// The window height below which the foot stays compact.
    nonisolated static let footDetailsHeight: CGFloat = 700

    init() {}

    /// A sidebar in the middle of a drag, for the gallery (board 204).
    init(dragging: SidebarDragItem?, feedback: DropFeedback?) {
        _dragging = State(initialValue: dragging)
        _feedback = State(initialValue: feedback)
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) {
                    // Searching: the rows that match, then transcript hits
                    // instead of the empty sections and the projects.
                    // Transcript hits belong to the Inbox: on the Board the
                    // field only filters, and the projects stay.
                    let searching = model.showsHits
                    if model.showsSplits {
                        // 8 above, 8 below (7 here and the
                        // list's 1), the first head 0 above.
                        TriageSplitsBar(model: model).padding(.top, Space.s2).padding(.bottom, Space.s2 - 1)
                    }
                    needsYou(searching: searching)
                    if let note = model.acknowledgedNote {
                        Text(verbatim: note)
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                            .padding(.horizontal, Space.s2).padding(.vertical, Space.s1)
                    }
                    doneTodaySection
                    let snoozed = model.listedSnoozed
                    if !snoozed.isEmpty {
                        SectionHead(title: LocalizedStringResource("Snoozed", comment: "Sidebar section"), count: snoozed.count)
                        rows(snoozed, section: nil)
                    }
                    projectsSection(searching: searching)
                }
                .padding(.horizontal, 10)
                .padding(.bottom, Space.s3)
            }
            .scrollContentBackground(.hidden)
            .focusable()
            .focused($focused)
            // Not the ring around the whole list: the selected row carries
            // it while the list has focus (RowFocus).
            .focusEffectDisabled()
            // ⌘⌫ archives the selected workspace while the list has focus.
            .onChange(of: focused, initial: true) { _, f in model.sidebarFocused = f }
            .onKeyPress(.downArrow) { move(1, proxy); return .handled }
            .onKeyPress(.upArrow) { move(-1, proxy); return .handled }
            // → / ← unfold and fold a project; on a workspace ← goes to its
            // project (ProjectTreeRow README).
            .onKeyPress(.rightArrow) { fold(false, proxy) }
            .onKeyPress(.leftArrow) { fold(true, proxy) }
            // Space folds a project; elsewhere it stays Peek. The key
            // monitor (RoutedKeys) takes it first, as the list's scroll view
            // keeps this handler from seeing it.
            .onKeyPress(.space) { model.spaceFoldsSelectedProject() ? .handled : .ignored }
            .onKeyPress(.return) { openSelection() }
            // Esc leaves a multi-selection.
            .onKeyPress(.escape) {
                guard model.multi.isMultiple else { return .ignored }
                model.deselectMany()
                return .handled
            }
            .onReceive(NotificationCenter.default.publisher(for: .focusSidebar)) { _ in focused = true }
            // The selected workspace never hides in a folded project: one
            // restored before the status arrived, or whose Needs you row
            // left, unfolds its project.
            .onChange(of: hiddenSelection, initial: true) { _, id in
                if let id { model.foldedProjects.remove(id) }
            }
            .onChange(of: hiddenGroup, initial: true) { _, name in
                if let name { model.foldedGroups.remove(name) }
            }
            // A drag that ended without a drop (Esc, outside the window)
            // gives no event: the button being up says so.
            .task(id: dragging) {
                guard dragging != nil else { return }
                var up = 0
                while !Task.isCancelled {
                    try? await Task.sleep(for: .milliseconds(150))
                    up = NSEvent.pressedMouseButtons & 1 == 0 ? up + 1 : 0
                    if up >= 2 { dragging = nil; feedback = nil; return }
                }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) { SidebarFootHost() }
        // The foot's details stay closed below 700 pt of window height: the
        // sidebar runs the window's full height.
        .onGeometryChange(for: Bool.self) { $0.size.height + $0.safeAreaInsets.top >= Self.footDetailsHeight } action: { fits in
            if model.footFits != fits { model.footFits = fits }
        }
        // The details per window (⌃⌘U); the gallery stages them itself.
        .onAppear { if !flat { model.footExpanded = savedFootExpanded } }
        .onChange(of: model.footExpanded) { _, v in if !flat { savedFootExpanded = v } }
        // Today's numbers on appear and once a minute while online.
        .task(id: model.isOnline) {
            while !Task.isCancelled, model.isOnline {
                await model.refreshFoot()
                try? await Task.sleep(for: .seconds(60))
            }
        }
        .singleKeys()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Sidebar", comment: "Sidebar for VoiceOver"))
    }

    /// What finished today, while nothing waits.
    @ViewBuilder private var doneTodaySection: some View {
        if model.needsYou.isEmpty, !model.doneToday.isEmpty, !model.showsHits {
            SectionHead(title: LocalizedStringResource("Done today", comment: "Sidebar section"), count: model.doneToday.count)
            ForEach(model.doneToday) { item in
                let dim = item.isArchived
                HStack(spacing: Space.s2) {
                    Dot(color: Palette.gray, size: Layout.smallDot, hollow: true)
                    // One text, as in the rows above: “Round tax per order · shop”. An archived
                    // workspace is dim, as in the project tree.
                    TextRuns().adding(model.title(of: item.ref), dim ? Palette.dim : Palette.ink)
                        .adding(" · " + projectID(ofRef: item.ref), Palette.dim).text
                        .lineLimit(1)
                    Spacer(minLength: Space.s2)
                    Text(verbatim: item.text).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                }
                .font(.style(.body))
                .padding(.horizontal, Space.s2)
                .frame(minHeight: 28)
                .contentShape(Rectangle())
                .onTapGesture { model.openDone(item) }
                .contextMenu { doneMenu(item) }
                .accessibilityElement(children: .combine)
                .accessibilityActions { doneMenu(item) }
            }
        }
    }

    /// The projects: the whole tree, or while searching the matching
    /// workspaces under their projects (folded ones too) and the
    /// transcript hits.
    @ViewBuilder private func projectsSection(searching: Bool) -> some View {
        if searching {
            ForEach(model.projects.filter { !model.treeRows(of: $0.id).isEmpty }, id: \.id) { project in
                tree(project, searching: true, level: 0)
            }
            SearchResults(model: model)
        } else {
            SectionHead(title: LocalizedStringResource("Projects", comment: "Sidebar section"),
                        add: (AppCommand.command(.newProject).tooltip, { AppCommand.command(.newProject).run(model) }))
            let layout = model.sidebarLayout
            ForEach(layout.ungrouped, id: \.id) { project in
                tree(project, searching: false, level: 0)
            }
            ForEach(layout.groups, id: \.name) { group in
                groupHeader(group, layout: layout)
                if !model.foldedGroups.contains(group.name) {
                    ForEach(group.projects, id: \.id) { project in
                        tree(project, searching: false, level: 1)
                    }
                }
            }
            dropTail(layout)
        }
    }

    /// ↩ opens the selection: a project's folder, folds a group header,
    /// opens the history, or the row itself.
    private func openSelection() -> KeyPress.Result {
        // ↩ is the person's choice: New workspace makes way (its
        // draft waits for the next ⌘N).
        model.endCreating()
        if let id = model.plannerRowID, let g = model.plannerGroup(id) {
            // ↩ on a planner's group row folds or unfolds it.
            model.togglePlanner(g.planner)
        } else if case .project(let id) = model.selection {
            // The project row is the folder: ↩ opens what main opened.
            model.openFolder(of: id)
        } else if case .group(let name) = model.selection {
            // ↩ on a group header folds it (no project to open).
            toggleGroup(name)
        } else if case .archivedGroup(let p) = model.selection {
            toggleArchived(p)
        } else if case .archived = model.selection {
            // ↩ opens the history; nothing there takes a prompt.
            model.view = .inbox
        } else {
            // ↩ opens the row: a review item counts as looked at.
            if model.treeRef == nil, let e = model.currentEntry { model.open(e) } else { model.view = .inbox }
            NotificationCenter.default.post(name: .focusComposer, object: nil)
        }
        return .handled
    }

    /// The foot: the archive undo note and the daemon's line.

    /// A project, and under it unless folded its facts line and its
    /// workspaces in the board's order. While searching only the matching
    /// workspaces, also of a folded project, without the facts line. `level`
    /// is 1 inside a group: the rows stand `group-indent` further in.
    @ViewBuilder private func tree(_ project: ProjectSummary, searching: Bool, level: Int) -> some View {
        // The project row speaks for all its workspaces, not only the matches.
        let rollup = ProjectRollup(rows: model.rows(of: project.id, matching: false))
        let folded = model.foldedProjects.contains(project.id)
        let selected = model.projectRowSelected(project.id)
        let rowRef = DropSlot.Row.project(project.id)
        ProjectTreeRow(name: project.name.isEmpty ? project.id : project.name, rollup: rollup, folded: folded, selected: selected,
                       dropTarget: feedback?.targets(rowRef) == true, density: Density(rowSize)) { toggle(project.id) }
            .equatable()
            .opacity(dragging == .project(project.id) ? 0.4 : 1)
            .modifier(RowFocus(on: focused && selected))
            .id(RowKey.project(project.id))
            // A click on a project opens its folder, main's view
            // (ProjectTreeRow README), and gives the list the keys: ← → Space
            // act on the row just clicked.
            .onTapGesture { focusList(); model.openFolder(of: project.id) }
            // The archived group's count: its first page loads
            // once the project's tree shows.
            .task(id: "\(project.id) \(folded) \(model.isOnline)") {
                if !folded, !searching { await model.loadArchived(project.id) }
            }
            .contextMenu { projectMenu(project, folded: folded) }
            .accessibilityActions { projectActions(project) }
            .modifier(SidebarDragSource(enabled: !searching, item: .project(project.id), name: project.name.isEmpty ? project.id : project.name, dragging: $dragging))
            .sidebarDrop(owner: "p:" + project.id, enabled: !searching, dragging: { dragging },
                         resolve: { item, point in resolveProject(item, project, point, folded: folded) }, feedback: $feedback, perform: drop)
            .dropLine(feedback, at: rowRef, .top)
            .dropLine(feedback, at: rowRef, .bottom)
            .treeIndent(level)
        if !folded || searching {
            let facts = searching ? "" : rollup.facts
            if !facts.isEmpty {
                Text(verbatim: facts)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                    .padding(.leading, 26).padding(.trailing, Space.s2).padding(.bottom, Space.s1)
                    .treeIndent(level)
                    .accessibilityHidden(true)
            }
            // Started workspaces one level under the workspace that started
            // them.
            ForEach(model.treeRows(of: project.id), id: \.row.ref) { item in
                let row = item.row
                let many = model.multi.contains(.workspace(row.ref))
                let on = isTreeSelected(row.ref) && !model.multi.isMultiple || many
                let startedBy = row.workspace.startedBy.isEmpty ? "" : String(localized: "started by \(model.title(of: row.workspace.startedBy))", comment: "Sidebar tree: tooltip of a workspace an agent started")
                let overlaps = model.status?.conflicts[row.ref]?.count ?? 0
                let fact = ProjectRollup.treeAccessory(row, overlaps: overlaps)
                TreeWorkspaceRow(title: row.workspace.displayTitle, state: ProjectRollup.state(of: row), accessory: fact.plain, fact: fact,
                                 tooltip: row.workspace.tooltip(startedBy),
                                 project: project.name.isEmpty ? project.id : project.name, selected: on,
                                 density: Density(rowSize), nested: item.nested, stale: ProjectRollup.isStale(row),
                                 summary: model.settings.sidebarSummaries ? ProjectRollup.summary(of: row, inbox: model.inbox) : nil,
                                 hint: voiceOver ? WorkspaceCardWords.hint(model.cardFacts(row), row: row) : "",
                                 quickArchive: model.isOnline && model.isLandedRow(row) ? { Task { await model.archiveQuick(ref: row.ref) } } : nil)
                    .equatable()
                    // The card of every fact beside the sidebar; never while
                    // a drag runs or several rows are selected.
                    .workspaceCard(ref: row.ref, project: project.id, enabled: dragging == nil && !model.multi.isMultiple, hover: model.workspaceHover)
                    .accessibilityIdentifier("tree.row." + row.ref)
                    .modifier(RowFocus(on: focused && on))
                    .id(RowKey.workspace(row.ref))
                    // The sidebar stays beside the Board: a workspace opens in the Inbox.
                    // ⌘-click and ⇧-click select several.
                    .onTapGesture { tap(.workspace(row.ref)) }
                    // Rename is available from the menu and by double-clicking the
                    // title. Each workspace menu also offers Archive.
                    .contextMenu { workspaceMenu(row) }
                    .accessibilityActions { workspaceMenu(row) }
                    .treeIndent(level)
            }
            if !searching {
                landedTail(project, level: level)
                archivedGroup(project, level: level)
            }
        }
    }

    /// A project's menu: Open Folder · Prompt in Folder… · New Workspace… ·
    /// Narrow to Project, Clear Folder Conversation… while main has a
    /// conversation, Expand / Collapse, then Move to Group ▸ (every group
    /// with a check on the project's own, No Group) and New Group from
    /// Project.
    @ViewBuilder private func projectMenu(_ project: ProjectSummary, folded: Bool) -> some View {
        Button { model.openFolder(of: project.id) } label: { Text("Open Folder", comment: "Sidebar tree: a project's menu, opens the project folder (main)") }
        Button { model.openFolder(of: project.id, focusComposer: true) } label: { Text("Prompt in Folder…", comment: "Sidebar tree: a project's menu, opens the project folder and focuses its composer") }
        Button { model.startCreating(project: project.id) } label: { Text("New Workspace…", comment: "Menu") }
        Button { model.selection = .project(project.id); model.openProjectDetail() } label: { Text("Narrow to Project", comment: "Menu: Board, Git and Activity show only the selected project") }
        if model.folderHasConversation(project.id) {
            Divider()
            Button { model.askClearFolder(project.id) } label: { Text("Clear Folder Conversation…", comment: "Menu: archives main, the project folder's conversation") }
        }
        Divider()
        Button { toggle(project.id) } label: {
            folded ? Text("Expand", comment: "Sidebar tree: VoiceOver action") : Text("Collapse", comment: "Sidebar tree: VoiceOver action")
        }
        Divider()
        let layout = model.sidebarLayout
        Menu {
            ForEach(layout.groups, id: \.name) { g in
                Toggle(isOn: Binding(get: { project.group == g.name }, set: { _ in model.moveProject(project.id, to: g.name) })) {
                    Text(verbatim: g.name)
                }
            }
            if layout.hasGroups { Divider() }
            Toggle(isOn: Binding(get: { project.group.isEmpty }, set: { _ in model.moveProject(project.id, to: nil) })) {
                Text("No Group", comment: "Sidebar: a project's menu, Move to Group: back among the projects in no group")
            }
        } label: { Text("Move to Group", comment: "Sidebar: a project's menu, the submenu of groups") }
        Button { model.newGroup(from: project.id) } label: { Text("New Group from Project", comment: "Sidebar: a project's menu, makes a group of this project") }
    }

    /// VoiceOver's actions of a project row beside Expand / Collapse: the
    /// folder's, then the moves, so a drag is never the only way.
    @ViewBuilder private func projectActions(_ project: ProjectSummary) -> some View {
        let layout = model.sidebarLayout
        Button { model.openFolder(of: project.id) } label: { Text("Open Folder", comment: "Sidebar tree: a project's menu, opens the project folder (main)") }
        Button { model.openFolder(of: project.id, focusComposer: true) } label: { Text("Prompt in Folder…", comment: "Sidebar tree: a project's menu, opens the project folder and focuses its composer") }
        Button { model.selection = .project(project.id); model.openProjectDetail() } label: { Text("Narrow to Project", comment: "Menu: Board, Git and Activity show only the selected project") }
        if model.folderHasConversation(project.id) {
            Button { model.askClearFolder(project.id) } label: { Text("Clear Folder Conversation…", comment: "Menu: archives main, the project folder's conversation") }
        }
        let arrangement = layout.arrangement
        if arrangement.moved(project.id, by: -1) != nil {
            Button { model.stepProject(project.id, by: -1) } label: { Text("Move Up", comment: "Sidebar tree: VoiceOver action, one place up") }
        }
        if arrangement.moved(project.id, by: 1) != nil {
            Button { model.stepProject(project.id, by: 1) } label: { Text("Move Down", comment: "Sidebar tree: VoiceOver action, one place down") }
        }
        ForEach(layout.groups.filter { $0.name != project.group }, id: \.name) { g in
            Button { model.moveProject(project.id, to: g.name) } label: { Text("Move to \(g.name)", comment: "Sidebar tree: VoiceOver action, into the group of that name") }
        }
        if !project.group.isEmpty {
            Button { model.moveProject(project.id, to: nil) } label: { Text("Move to No Group", comment: "Sidebar tree: VoiceOver action, out of its group") }
        }
        Button { model.newGroup(from: project.id) } label: { Text("New Group from Project", comment: "Sidebar: a project's menu, makes a group of this project") }
    }

    /// A group's header: a chevron and the name; folds on a click, ↩, ← →
    /// and Space. A drag target for projects, draggable among the groups.
    @ViewBuilder private func groupHeader(_ group: SidebarLayout.Group, layout: SidebarLayout) -> some View {
        let name = group.name
        let rowRef = DropSlot.Row.group(name)
        let renaming = model.renamingGroup == name
        let selected = model.selection == .group(name)
        GroupHeaderRow(name: name, projects: group.projects.count, folded: model.foldedGroups.contains(name), selected: selected,
                       dropTarget: feedback?.targets(rowRef) == true, renaming: renaming,
                       fold: { toggleGroup(name) }, commit: { model.renameGroup(name, to: $0) })
            .opacity(dragging == .group(name) ? 0.4 : 1)
            .modifier(RowFocus(on: focused && selected))
            .id(RowKey.group(name))
            .onTapGesture {
                guard !renaming else { return }
                focusList(); model.multi.clear(); model.selectQuietly(.group(name)); toggleGroup(name)
            }
            .contextMenu {
                Button { model.renamingGroup = name } label: { Text("Rename…", comment: "Sidebar: a group's menu, the name opens in place") }
                Button { model.ungroup(name) } label: { Text("Ungroup", comment: "Sidebar: a group's menu, its projects join the end of the ungrouped ones") }
            }
            .accessibilityActions {
                if layout.groups.first?.name != name {
                    Button { model.stepGroup(name, by: -1) } label: { Text("Move Up", comment: "Sidebar tree: VoiceOver action, one place up") }
                }
                if layout.groups.last?.name != name {
                    Button { model.stepGroup(name, by: 1) } label: { Text("Move Down", comment: "Sidebar tree: VoiceOver action, one place down") }
                }
                Button { model.renamingGroup = name } label: { Text("Rename", comment: "Sidebar tree: VoiceOver action, a group's name opens in place") }
                Button { model.ungroup(name) } label: { Text("Ungroup", comment: "Sidebar: a group's menu, its projects join the end of the ungrouped ones") }
            }
            .modifier(SidebarDragSource(enabled: !renaming, item: .group(name), name: name, dragging: $dragging))
            .sidebarDrop(owner: "g:" + name, dragging: { dragging },
                         resolve: { item, point in resolveGroup(item, name, point, layout: layout) }, feedback: $feedback, perform: drop)
            .dropLine(feedback, at: rowRef, .top)
            .padding(.top, 4)
    }

    /// The foot of the list: a drop here puts a project after the last one,
    /// a group last. It gives the line a place under the last row.
    @ViewBuilder private func dropTail(_ layout: SidebarLayout) -> some View {
        if layout.ordered.last != nil {
            Color.clear.frame(height: 14)
                .contentShape(Rectangle())
                .dropLine(feedback, at: .tail, .top)
                .sidebarDrop(owner: "tail", dragging: { dragging }, resolve: { item, _ in resolveTail(item, layout) }, feedback: $feedback, perform: drop)
        }
    }

    // MARK: Drops

    /// What the pointer over a project row means for a dragged project: the
    /// top of the row is the line above it, the middle the row itself (a
    /// group of the two), the bottom of a folded row the line below it.
    /// Inside a group a project is only ever put between rows: a group holds
    /// projects, never groups. Nil when nothing would move.
    private func resolveProject(_ item: SidebarDragItem, _ project: ProjectSummary, _ point: CGPoint, folded: Bool) -> DropFeedback? {
        guard case .project(let dragged) = item, dragged != project.id else { return nil }
        // The project row's own height: summaries only make workspace rows taller.
        let h = ProjectTreeRow.height(Density(rowSize))
        let id = project.id
        let owner = "p:" + id
        let inGroup = !project.group.isEmpty
        let f: DropFeedback
        if inGroup {
            f = point.y < h / 2
                ? DropFeedback(owner: owner, drop: .before(id), slot: DropSlot(row: .project(id), edge: .top), level: 1)
                : DropFeedback(owner: owner, drop: .after(id), slot: DropSlot(row: .project(id), edge: .bottom), level: 1)
        } else if point.y < h * 0.28 {
            f = DropFeedback(owner: owner, drop: .before(id), slot: DropSlot(row: .project(id), edge: .top))
        } else if folded, point.y > h * 0.72 {
            f = DropFeedback(owner: owner, drop: .after(id), slot: DropSlot(row: .project(id), edge: .bottom))
        } else {
            f = DropFeedback(owner: owner, drop: .onto(id), target: .project(id))
        }
        return moves(f, item) ? f : nil
    }

    /// A group header: for a project the header itself (into the group) and,
    /// at its top edge, the line above it – the end of the ungrouped ones
    /// above the first group, else the end of the group above; for a group
    /// the line before it or before the next one.
    private func resolveGroup(_ item: SidebarDragItem, _ name: String, _ point: CGPoint, layout: SidebarLayout) -> DropFeedback? {
        let names = layout.groups.map(\.name)
        guard let i = names.firstIndex(of: name) else { return nil }
        let h = Layout.groupRowH
        let owner = "g:" + name
        let f: DropFeedback
        switch item {
        case .project:
            if point.y < h * 0.28, i == 0 {
                f = DropFeedback(owner: owner, drop: .ungroupedEnd, slot: DropSlot(row: .group(name), edge: .top))
            } else if point.y < h * 0.28, !model.foldedGroups.contains(names[i - 1]), let last = layout.groups[i - 1].projects.last {
                f = DropFeedback(owner: owner, drop: .after(last.id), slot: DropSlot(row: .group(name), edge: .top), level: 1)
            } else {
                f = DropFeedback(owner: owner, drop: .intoGroup(name), target: .group(name))
            }
        case .group(let dragged):
            guard dragged != name else { return nil }
            if point.y < h / 2 {
                f = DropFeedback(owner: owner, drop: .groupBefore(name), slot: DropSlot(row: .group(name), edge: .top))
            } else if i + 1 < names.count {
                f = DropFeedback(owner: owner, drop: .groupBefore(names[i + 1]), slot: DropSlot(row: .group(names[i + 1]), edge: .top))
            } else {
                f = DropFeedback(owner: owner, drop: .groupBefore(nil), slot: DropSlot(row: .tail, edge: .top))
            }
        }
        return moves(f, item) ? f : nil
    }

    private func resolveTail(_ item: SidebarDragItem, _ layout: SidebarLayout) -> DropFeedback? {
        let f: DropFeedback
        switch item {
        case .project(let dragged):
            guard let last = layout.ordered.last, last.id != dragged else { return nil }
            f = DropFeedback(owner: "tail", drop: .after(last.id), slot: DropSlot(row: .tail, edge: .top), level: last.group.isEmpty ? 0 : 1)
        case .group:
            f = DropFeedback(owner: "tail", drop: .groupBefore(nil), slot: DropSlot(row: .tail, edge: .top))
        }
        return moves(f, item) ? f : nil
    }

    /// Whether the drop would change the layout.
    private func moves(_ f: DropFeedback, _ item: SidebarDragItem) -> Bool {
        let now = model.arrangement
        switch item {
        case .project(let id): return now.dropping(project: id, f.drop, newGroupName: AppModel.newGroupName) != now
        case .group(let name): return now.dropping(group: name, f.drop) != now
        }
    }

    private func drop(_ item: SidebarDragItem, _ drop: SidebarDrop) {
        dragging = nil
        switch item {
        case .project(let id):
            if case .onto(let target) = drop {
                model.groupProjects(id, onto: target)
            } else {
                // A folded group would hide the project just put in it.
                if case .intoGroup(let g) = drop { model.foldedGroups.remove(g) }
                let next = model.arrangement.dropping(project: id, drop, newGroupName: AppModel.newGroupName)
                Task { await model.arrange(next) }
            }
        case .group(let name):
            let next = model.arrangement.dropping(group: name, drop)
            Task { await model.arrange(next) }
        }
    }

    /// A workspace row's menu: Open · Rename… · Archive…; with
    /// several selected Archive N…, Purge N Histories… and Deselect.
    @ViewBuilder private func workspaceMenu(_ row: BoardRow) -> some View {
        if model.multi.isMultiple, model.multi.contains(.workspace(row.ref)) {
            multiMenu
        } else {
            singleMenu(row)
        }
    }

    @ViewBuilder private var multiMenu: some View {
        if !model.multiWorkspaces.isEmpty {
            Button { model.askArchiveMany() } label: { MultiSelectionPlaceholder.archiveTitle(model.multiWorkspaces.count) }
                .keyboardShortcut(.delete)
                .disabled(!model.isOnline)
        }
        // Each entry counts its own rows; Purge has no key: it cannot be undone.
        let archived = model.multi.archivedIDs.count
        if archived > 0 {
            Button(role: .destructive) { model.askPurgeMany() } label: { PurgeManySheet.menuTitle(archived) }
                .disabled(model.multiPurgeable.isEmpty)
                .accessibilityIdentifier("tree.multi.purge")
        }
        Divider()
        Button { model.deselectMany() } label: { Text("Deselect", comment: "Sidebar tree: leave the multi-selection") }
            .keyboardShortcut(.escape, modifiers: [])
    }

    @ViewBuilder private func singleMenu(_ row: BoardRow) -> some View {
        Button { openTree(row.ref) } label: { Text("Open", comment: "Sidebar tree: a project's menu") }
            .keyboardShortcut(.return, modifiers: [])
        Button { model.treeRef = row.ref; model.beginRename(ref: row.ref) } label: { Text("Rename…", comment: "Menu: a workspace's title") }
        if row.workspace.titleByPerson {
            Button { Task { await model.rename(ref: row.ref, title: "") } } label: { Text("Use the Agent's Title", comment: "Menu: drop the title you gave a workspace") }
        }
        // Your folder has nothing to archive: its conversation is cleared.
        Button { model.archiveRef = row.ref } label: {
            if row.workspace.isMain {
                Text("Clear Folder Conversation…", comment: "Menu: archives main, the project folder's conversation")
            } else {
                Text("Archive…", comment: "Menu")
            }
        }
        .keyboardShortcut(.delete)
        .disabled(!model.isOnline)
    }

    /// “2 landed · Archive 2” before the Archived group, only while landed
    /// rows exist.
    @ViewBuilder private func landedTail(_ project: ProjectSummary, level: Int) -> some View {
        let landed = model.landedRows(of: project.id)
        if !landed.isEmpty {
            LandedTailRow(count: landed.count, busy: !model.isOnline || model.quickArchiving.contains(project.id), density: Density(rowSize)) {
                Task { await model.archiveLanded(project: project.id) }
            }
            .treeIndent(level)
        }
    }

    /// The project's archived workspaces at the end of its tree: “Archived ·
    /// 7”, folded by default; unfolded, a dim row each with the day it was
    /// archived, and “Show 20 more” while more are left.
    @ViewBuilder private func archivedGroup(_ project: ProjectSummary, level: Int) -> some View {
        if let list = model.archived[project.id], !list.items.isEmpty {
            let open = model.archivedOpen.contains(project.id)
            let head = model.selection == .archivedGroup(project.id)
            let name = project.name.isEmpty ? project.id : project.name
            ArchivedGroupRow(count: list.count, folded: !open, selected: head, density: Density(rowSize)) {
                model.selectQuietly(.archivedGroup(project.id))
                toggleArchived(project.id)
            }
            .accessibilityIdentifier("tree.archived." + project.id)
            .modifier(RowFocus(on: focused && head))
            .id(RowKey.archivedGroup(project.id))
            .treeIndent(level)
            if open {
                ForEach(list.items, id: \.id) { w in
                    let on = model.selection == .archived(w.id, project: project.id) && !model.multi.isMultiple || model.multi.contains(.archived(w.id))
                    TreeWorkspaceRow(title: w.displayTitle, state: nil, accessory: ArchivedDay.text(w.archivedAt), tooltip: Self.archivedTooltip(w),
                                     project: name, selected: on, density: Density(rowSize), nested: true, dim: true,
                                     voice: String(localized: "\(w.displayTitle), archived \(ArchivedDay.spoken(w.archivedAt)), in \(name)",
                                                   comment: "Sidebar tree for VoiceOver: an archived workspace, the day it was archived and its project"))
                        .equatable()
                        .accessibilityIdentifier("tree.archived.row." + w.id)
                        .modifier(RowFocus(on: focused && on))
                        .id(RowKey.archived(w.id, project: project.id))
                        .onTapGesture { tap(.archived(w.id)) }
                        .contextMenu { archivedMenu(w) }
                        .accessibilityActions { archivedMenu(w) }
                        .treeIndent(level)
                }
                if list.more {
                    Button { Task { await model.loadArchived(project.id, more: true) } } label: {
                        Text("Show \(ArchivedPaging.page) more", comment: "Sidebar tree: the next page of archived workspaces")
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .padding(.leading, 26 + TreeWorkspaceRow.indent)
                    .padding(.vertical, Space.s1)
                    .treeIndent(level)
                    .accessibilityIdentifier("tree.archived.more." + project.id)
                }
            }
        }
    }

    /// A Done today entry's menu: Hide · Clear Done today.
    @ViewBuilder private func doneMenu(_ item: DoneItem) -> some View {
        Button { model.hideDone(item) } label: { Text("Hide", comment: "Menu: a Done today entry leaves the list for the day") }
        Button { model.clearDoneToday() } label: { Text("Clear Done today", comment: "Menu: every Done today entry leaves the list for the day") }
    }

    /// An archived row's menu: Open History · Restore… · Copy
    /// Reference.
    @ViewBuilder private func archivedMenu(_ w: Workspace) -> some View {
        if model.multi.isMultiple, model.multi.contains(.archived(w.id)) {
            multiMenu
        } else {
            singleArchivedMenu(w)
        }
    }

    @ViewBuilder private func singleArchivedMenu(_ w: Workspace) -> some View {
        Button { model.openHistory(id: w.id, project: w.projectId) } label: { Text("Open History", comment: "Menu: an archived workspace's runs, read only") }
            .keyboardShortcut(.return, modifiers: [])
        Button { model.askRestore(w) } label: { Text("Restore…", comment: "Menu: an archived workspace back as a new one") }
            .disabled(!model.isOnline)
        Button { model.copyReference(w) } label: { Text("Copy Reference", comment: "Menu: an archived workspace's id") }
            .keyboardShortcut("c", modifiers: [.command, .option])
        Divider()
        Button(role: .destructive) { model.askPurge(w) } label: { Text("Purge History…", comment: "Archive: open the purge confirmation") }
            .disabled(!ArchivePurge.canPurge(w, online: model.isOnline))
            .accessibilityIdentifier("tree.archived.purge." + w.id)
    }

    /// “tax-export · branch kept”, “spike-x · branch deleted”.
    static func archivedTooltip(_ w: Workspace) -> String {
        let states = Set(w.repos.map(\.branchState))
        var tip = w.name
        if states.contains("unknown") { tip = String(localized: "\(w.name) · branch status unknown", comment: "Sidebar tree: an archived workspace's tooltip") }
        else if states.contains("deleted") { tip = String(localized: "\(w.name) · branch deleted", comment: "Sidebar tree: an archived workspace's tooltip") }
        else if states.contains("kept") { tip = String(localized: "\(w.name) · branch kept", comment: "Sidebar tree: an archived workspace's tooltip") }
        // Clean up archived it (`archive_landed`); nothing else marks it.
        if w.archivedBy == "auto" { tip += " · " + String(localized: "archived automatically", comment: "Sidebar tree and history: a workspace Clean up archived") }
        return tip
    }

    private func toggleArchived(_ project: String) {
        if model.archivedOpen.contains(project) {
            // Folding away the selected archived row moves the selection to the group.
            if case .archived(_, let p) = model.selection, p == project { model.selectQuietly(.archivedGroup(project)) }
            model.archivedOpen.remove(project)
        } else {
            model.archivedOpen.insert(project)
        }
    }

    /// A tree row carries the selection when it was chosen there, or when
    /// its workspace has no row under Needs you.
    private func isTreeSelected(_ ref: String) -> Bool {
        guard model.selection == .entry(ref) else { return false }
        return model.treeRef == ref || model.entry(for: ref) == nil
    }

    private func openTree(_ ref: String) {
        model.multi.clear()
        model.openTreeRow(.workspace(ref))
    }

    /// A click on a workspace or archived row: a plain one opens it; with
    /// ⌘ or ⇧ it joins or ranges the selection.
    private func tap(_ row: SelectableRow) {
        focusList()
        let flags = NSEvent.modifierFlags
        let command = flags.contains(.command), shift = flags.contains(.shift)
        if command || shift {
            guard let open = model.clickTreeRow(row, command: command, shift: shift) else { return }
            model.openTreeRow(open)
        } else {
            model.multi.clear()
            model.openTreeRow(row)
        }
    }

    /// A click on a row gives the list the keys (↑↓ ← → Space go on from the
    /// row). Taken after the click's own change of view has settled, which
    /// otherwise moves the focus on.
    private func focusList() {
        DispatchQueue.main.async { focused = true }
    }

    private func toggle(_ id: String) {
        if model.foldedProjects.contains(id) {
            model.foldedProjects.remove(id)
            return
        }
        // Folding away the selected workspace moves the selection to its
        // project, so it never sits on a hidden row.
        if case .entry(let ref) = model.selection, isTreeSelected(ref), model.row(for: ref)?.project.id == id, !model.showsHits {
            model.selectedEntryID = nil
            model.selectQuietly(.project(id))
        }
        model.foldedProjects.insert(id)
    }

    /// The folded project whose workspace row carries the selection.
    private var hiddenSelection: String? {
        guard case .entry(let ref) = model.selection, isTreeSelected(ref), !model.showsHits,
              let id = model.row(for: ref)?.project.id, model.foldedProjects.contains(id) else { return nil }
        return id
    }

    /// The folded group whose project holds the selected workspace row.
    private var hiddenGroup: String? {
        guard !model.showsHits else { return nil }
        let project: String?
        switch model.selection {
        case .entry(let ref)?: project = isTreeSelected(ref) ? model.row(for: ref)?.project.id : nil
        case .project(let id)?: project = id
        case .archived(_, let p)?, .archivedGroup(let p)?: project = p
        default: project = nil
        }
        guard let project, let p = model.projects.first(where: { $0.id == project }), model.groupFolded(p) else { return nil }
        return p.group
    }

    private func toggleGroup(_ name: String) {
        model.toggleGroupFold(name)
    }

    /// Whether a project's workspaces are listed: unfolded, or searching.
    private func listsWorkspaces(of id: String) -> Bool {
        model.showsHits || !model.foldedProjects.contains(id)
    }

    private func fold(_ close: Bool, _ proxy: ScrollViewProxy) -> KeyPress.Result {
        switch currentKey {
        case .planner(let id)?:
            // → unfolds the planner's group, ← folds it.
            if let g = model.plannerGroup(id), close == g.isOpen { model.setPlanner(g.planner, open: !close) }
            return .handled
        case .entry(let key)? where close:
            // ← on a child folds its group and selects the group's row.
            guard let e = model.inbox.first(where: { PeekModel.key($0) == key }), model.foldGroup(of: e), let id = model.plannerRowID else { return .ignored }
            proxy.scrollTo(RowKey.planner(id))
            return .handled
        case .project(let id)?:
            guard close != model.foldedProjects.contains(id) else { return .handled }
            toggle(id)
            return .handled
        case .workspace(let ref)? where close:
            guard let id = model.row(for: ref)?.project.id else { return .ignored }
            model.selectQuietly(.project(id))
            proxy.scrollTo(RowKey.project(id))
            return .handled
        case .group(let name)?:
            // → unfolds the group, ← folds it.
            if close != model.foldedGroups.contains(name) { toggleGroup(name) }
            return .handled
        case .archivedGroup(let p)?:
            // → unfolds the group, ← folds it, then goes to its project.
            if close, !model.archivedOpen.contains(p) {
                model.selectQuietly(.project(p))
                proxy.scrollTo(RowKey.project(p))
            } else if close == model.archivedOpen.contains(p) {
                toggleArchived(p)
            }
            return .handled
        case .archived(_, let p)? where close:
            model.selectQuietly(.archivedGroup(p))
            proxy.scrollTo(RowKey.archivedGroup(p))
            return .handled
        default:
            return .ignored
        }
    }

    /// Needs you: one section, or one per kind under All when the splits
    /// show, or the split's own.
    @ViewBuilder private func needsYou(searching: Bool) -> some View {
        let listed = model.listed
        let split = model.effectiveSplit
        if model.showsSplits, split == .all {
            // Under the inbox filter the first head has 0 above.
            let first = InboxKind.allCases.first { k in listed.contains { InboxKind.of($0) == k } }
            ForEach(InboxKind.allCases, id: \.self) { k in
                let group = listed.filter { InboxKind.of($0) == k }
                if !group.isEmpty {
                    SectionHead(title: k.title, count: group.count, signal: k == .approve, top: k == first ? 0 : 12)
                    rows(group, section: InboxSection.tag(k))
                }
            }
        } else if model.showsSplits, let k = split.kind {
            SectionHead(title: k.title, count: listed.count, signal: k == .approve, top: 0)
            if listed.isEmpty, !searching {
                Text(verbatim: emptySplit(k))
                    .font(.style(.body)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s2).padding(.vertical, 6)
            }
            rows(listed, section: InboxSection.tag(k))
        } else {
            // Every head counts the rows under it: Needs you what waits,
            // Review the pull requests ready to merge (not counted anywhere
            // else).
            let waiting = listed.filter(\.needsYou)
            let ready = listed.filter { !$0.needsYou }
            if !searching || !waiting.isEmpty {
                SectionHead(title: LocalizedStringResource("Needs you", comment: "Sidebar section"), count: waiting.count, signal: true)
            }
            if waiting.isEmpty, !searching {
                Text("Nothing waits for you", comment: "Sidebar: the empty Needs you section")
                    .font(.style(.body))
                    .foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s2)
                    .padding(.vertical, 6)
            } else {
                rows(waiting, section: "waiting")
            }
            if !ready.isEmpty {
                SectionHead(title: InboxKind.review.title, count: ready.count)
                rows(ready, section: "ready")
            }
        }
    }

    /// A list of Needs you: its entries, a planner's two or more as one
    /// group row (board 216). `section` names the list the groups form in;
    /// nil lists the entries as they are (Snoozed).
    @ViewBuilder private func rows(_ entries: [InboxEntry], section: String?) -> some View {
        let items: [InboxListRow] = section.map { model.listRows(entries, section: $0) } ?? entries.map { .entry($0, nested: false) }
        ForEach(items) { item in
            switch item {
            case .entry(let entry, let nested): entryRow(entry, nested: nested)
            case .group(let g): groupRow(g)
            }
        }
    }

    private func entryRow(_ entry: InboxEntry, nested: Bool) -> some View {
        // While the peek is open, its row is the marked one:
        // ↑↓ in the peek shows where you are; the session behind stays.
        let selected = model.peek.isOpen ? model.peek.current == PeekModel.key(entry) : model.isCurrent(entry) && model.treeRef != entry.workspace
        return SidebarInboxRow(model: model, entry: entry, selected: selected, nested: nested)
            .modifier(RowFocus(on: focused && selected))
            .accessibilityIdentifier("inbox.row." + entry.workspace)
            .id(RowKey.entry(PeekModel.key(entry)))
            .onTapGesture { focusList(); model.multi.clear(); model.open(entry) }
            // Only the selected row reports, also when it became selected
            // without moving (↑↓, a click).
            .onGeometryChange(for: CGRect.self, of: { selected ? $0.frame(in: .global) : .null }) { f in
                if !f.isNull { model.selectedRowFrame = f }
            }
    }

    /// A planner's group: a click selects it and folds or unfolds it; its
    /// menu is Open Planner only.
    private func groupRow(_ g: InboxGroupRow) -> some View {
        let selected = model.plannerRowID == g.id
        return PlannerGroupRow(group: g, selected: selected, density: Density(rowSize)) { model.togglePlanner(g.planner) }
            .equatable()
            .modifier(RowFocus(on: focused && selected))
            .accessibilityIdentifier("inbox.group." + g.planner)
            .id(RowKey.planner(g.id))
            .onTapGesture {
                focusList()
                model.multi.clear()
                model.selectPlannerRow(g.id)
                model.togglePlanner(g.planner)
            }
            .contextMenu { plannerMenu(g) }
            .accessibilityActions { plannerMenu(g) }
    }

    @ViewBuilder private func plannerMenu(_ g: InboxGroupRow) -> some View {
        Button { model.openPlanner(g.planner) } label: { Text("Open Planner", comment: "Needs you: a planner's group row menu and VoiceOver action, opens the workspace whose agent started these") }
    }

    /// “No approvals wait · ⌃1 shows all”.
    private func emptySplit(_ k: InboxKind) -> String {
        let all = AppCommand.command(.splitAll).shortcut?.display ?? ""
        switch k {
        case .approve: return String(localized: "No approvals wait · \(all) shows all", comment: "Sidebar: an empty split")
        case .ask: return String(localized: "No questions wait · \(all) shows all", comment: "Sidebar: an empty split")
        case .review: return String(localized: "Nothing to review · \(all) shows all", comment: "Sidebar: an empty split")
        }
    }

    /// A row of the list, for ↑↓ and scrolling.
    private enum RowKey: Hashable {
        case entry(String), project(String), workspace(String)
        case archivedGroup(String), archived(String, project: String)
        case group(String)
        /// A planner's group row in Needs you (`InboxGroupRow.id`).
        case planner(String)
    }

    /// Every row in order, for ↑↓: Needs you, Snoozed, then each project
    /// and, unless folded, its workspaces and its archived group (its rows
    /// when unfolded); while searching only the projects with matches.
    private var keys: [RowKey] {
        // A folded planner group stands for its children: they are not rows.
        let entries = model.listedRows.map { row -> RowKey in
            switch row {
            case .entry(let e, _): .entry(PeekModel.key(e))
            case .group(let g): .planner(g.id)
            }
        } + model.listedSnoozed.map { RowKey.entry(PeekModel.key($0)) }
        func projectKeys(_ p: ProjectSummary) -> [RowKey] {
            let rows = listsWorkspaces(of: p.id) ? model.treeRows(of: p.id).map { RowKey.workspace($0.row.ref) } : []
            if model.showsHits && model.treeRows(of: p.id).isEmpty { return [] }
            return [.project(p.id)] + rows + archivedKeys(p.id)
        }
        // Searching sets the groups aside: the matches stand flat.
        if model.showsHits { return entries + model.projects.flatMap(projectKeys) }
        let layout = model.sidebarLayout
        return entries + layout.ungrouped.flatMap(projectKeys) + layout.groups.flatMap { g in
            [RowKey.group(g.name)] + (model.foldedGroups.contains(g.name) ? [] : g.projects.flatMap(projectKeys))
        }
    }

    /// The archived group's head and, unfolded, its rows.
    private func archivedKeys(_ project: String) -> [RowKey] {
        guard !model.showsHits, !model.foldedProjects.contains(project), let list = model.archived[project], !list.items.isEmpty else { return [] }
        let rows = model.archivedOpen.contains(project) ? list.items.map { RowKey.archived($0.id, project: project) } : []
        return [.archivedGroup(project)] + rows
    }

    private var currentKey: RowKey? {
        let key = rawCurrentKey
        // Whatever sits in a folded group is its header's place.
        if !model.showsHits, let key, let project = Self.project(of: key, model), let p = model.projects.first(where: { $0.id == project }), model.groupFolded(p) {
            return .group(p.group)
        }
        return key
    }

    /// The project a row key belongs to.
    private static func project(of key: RowKey, _ model: AppModel) -> String? {
        switch key {
        case .project(let id), .archivedGroup(let id): id
        case .archived(_, let p): p
        case .workspace(let ref): model.row(for: ref)?.project.id
        case .entry, .group, .planner: nil
        }
    }

    private var rawCurrentKey: RowKey? {
        // A planner's group row carries the selection without moving it.
        if let id = model.plannerRowID { return .planner(id) }
        switch model.selection {
        case .entry(let ref):
            if model.treeRef != ref, let e = model.currentEntry {
                // Hidden in a folded group: the group's row.
                if model.hiddenInFoldedGroup(e), let id = model.groupRowID(of: e) { return .planner(id) }
                return .entry(PeekModel.key(e))
            }
            // A workspace hidden in a folded project: its project's row,
            // so ↑↓ go on from there instead of jumping to an end.
            if let id = model.row(for: ref)?.project.id, !listsWorkspaces(of: id) { return .project(id) }
            // A fresh folder has no row of its own: its project's row.
            if let id = model.row(for: ref)?.project.id, model.projectRowSelected(id) { return .project(id) }
            return .workspace(ref)
        case .project(let id): return .project(id)
        case .group(let name): return .group(name)
        case .archivedGroup(let p):
            return listsWorkspaces(of: p) ? .archivedGroup(p) : .project(p)
        case .archived(let id, let p):
            if !listsWorkspaces(of: p) { return .project(p) }
            return model.archivedOpen.contains(p) ? .archived(id, project: p) : .archivedGroup(p)
        case nil: return nil
        }
    }

    private func move(_ by: Int, _ proxy: ScrollViewProxy) {
        model.multi.clear()
        let all = keys
        guard !all.isEmpty else { return }
        let i = currentKey.flatMap { all.firstIndex(of: $0) } ?? (by > 0 ? -1 : all.count)
        let next = all[max(0, min(all.count - 1, i + by))]
        // Arrows only select: a project row narrows the views on a click
        // or ↩, so the view does not switch under the keys.
        switch next {
        case .entry(let key):
            if let e = model.inbox.first(where: { PeekModel.key($0) == key }) { model.highlight(e) }
        case .workspace(let ref):
            model.selectedEntryID = nil
            model.selectQuietly(.entry(ref))
            model.treeRef = ref
        case .project(let id):
            model.selectQuietly(.project(id))
        case .group(let name):
            model.selectQuietly(.group(name))
        case .planner(let id):
            model.selectPlannerRow(id)
        case .archivedGroup(let p):
            model.selectQuietly(.archivedGroup(p))
        case .archived(let id, let p):
            model.selectedEntryID = nil
            model.view = .inbox
            model.selectQuietly(.archived(id, project: p))
        }
        proxy.scrollTo(next)
    }
}

/// The splits above the inbox (TriageSplits README): the
/// standard small segmented control from one surface line of the sidebar
/// to the other, each split with its count in the label (“Approve 3”) and
/// All without one – it is the sum of the others; ⌃1–⌃4. When the sidebar
/// is too narrow for the four, a pop-up button that shows the split in use.
struct TriageSplitsBar: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel

    var body: some View {
        let segments = InboxSplit.allCases.map { s in
            let n = model.count(s)
            let word = String(localized: s.title)
            return SegmentBar<InboxSplit>.Segment(
                value: s,
                title: s == .all ? word : String(localized: "\(word) \(n)", comment: "Inbox filter: a split and its count, as the segment shows it"),
                help: AppCommand.command(s.command).tooltip,
                voice: String(localized: "\(word), \(n) items", comment: "Splits for VoiceOver: one split and its count"))
        }
        SegmentBar(segments: segments, selection: Binding(get: { model.effectiveSplit }, set: { model.show(split: $0) }),
                   label: Text("Inbox filter", comment: "Splits for VoiceOver"), identifier: "inbox.splits")
    }
}

/// A row dragged in the sidebar: starts the drag with the lifted preview and
/// says what is dragged. Off while a search flattens the list.
struct SidebarDragSource: ViewModifier {
    let enabled: Bool
    let item: SidebarDragItem
    let name: String
    @Binding var dragging: SidebarDragItem?

    func body(content: Content) -> some View {
        if enabled {
            content.onDrag {
                dragging = item
                return NSItemProvider(object: name as NSString)
            } preview: {
                DragPreview(name: name)
            }
        } else {
            content
        }
    }
}

/// Keyboard focus is always visible (README › Selection and focus): while
/// the list has focus, the selected row carries the focus ring in
/// `accent` around its `fill-2`.
struct RowFocus: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content.overlay {
            if on {
                RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.accent, lineWidth: 2).allowsHitTesting(false)
            }
        }
    }
}

extension InboxEntry {
    /// A row's identity: an entry can be a session's and a pull request's
    /// for one workspace.
    var rowID: String { PeekModel.key(self) }
}

/// An inbox entry in the sidebar list: the row component with the
/// session's context, its quick actions and context menu. No swipe: the
/// list is a custom one (decision 13), where `.swipeActions` does nothing.
struct SidebarInboxRow: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    @Environment(\.sidebarRowSize) private var rowSize
    let entry: InboxEntry
    var selected = false
    /// A child of an open planner group, one level in.
    var nested = false

    var body: some View {
        let session = model.row(for: entry.workspace)?.session
        let context = session.flatMap { $0.contextSize > 0 ? ContextFill(used: $0.contextUsed, size: $0.contextSize) : nil }
        InboxRow(entry: entry, context: context, selected: selected, density: Density(rowSize), nested: nested, actions: quick,
                 sessionName: { model.sessionName($0) }, stop: session?.isActive == true ? session?.stop ?? "" : "", title: model.title(of: entry.workspace),
                 agent: { model.proposedAgent($0) })
            .opacity(entry.isSnoozed || entry.declineOnly ? 0.75 : 1)
            .accessibilityAddTraits(selected ? .isSelected : [])
            .contextMenu { menu }
            .accessibilityActions { menu }
    }

    /// Hover: Deny, Allow for an approval; Reply for a question; Decline,
    /// Open for a proposal; Decline, Start for a proposed workspace.
    private var quick: RowActions {
        if entry.isWorkspaceProposal, !entry.isSnoozed {
            return RowActions(items: [
                .init(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal")) {
                    Task { await model.declineWorkspaceProposal(entry) }
                },
                .init(title: LocalizedStringResource("Start", comment: "Row quick action: start the workspace an agent proposed"), primary: true,
                      disabled: entry.declineOnly, help: entry.declineOnly ? DeclineOnly.help : "") {
                    Task { await model.startProposal(entry) }
                },
            ])
        }
        if entry.isProposal, !entry.isSnoozed {
            // While it opens both stay, dimmed and unchanged: the result
            // line carries the words.
            let buttons = model.proposalActions(for: entry.workspace)
            let decline = RowActions.Item(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal"), disabled: !buttons.canDecline) {
                Task { await model.declineProposal(entry) }
            }
            if buttons.offersSendBack {
                // Rejected by origin: Decline and Send; the card and Peek
                // keep Open Pull Request.
                return RowActions(items: [
                    decline,
                    .init(title: LocalizedStringResource("Send", comment: "Row quick action: send a rejected push to the agent that proposed the pull request"), primary: true, disabled: !buttons.canSendBack,
                          help: String(localized: "Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again"),
                          accessibility: LocalizedStringResource("Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again")) {
                        Task { await model.sendBackProposal(entry) }
                    },
                ])
            }
            return RowActions(items: [
                decline,
                .init(title: LocalizedStringResource("Open", comment: "Row quick action: open the pull request an agent proposed"), primary: true, disabled: !buttons.canOpen) {
                    Task { await model.openProposal(entry) }
                },
            ])
        }
        // A question: Skip only; answering needs its options (board 318).
        if let q = entry.approvals.open.first, q.isQuestion {
            return RowActions(items: [
                .init(title: LocalizedStringResource("Skip", comment: "Row quick action: skip the agent's question")) { Task { await model.skip(q) } },
            ])
        }
        if !entry.approvals.open.isEmpty {
            return RowActions(items: [
                .init(title: LocalizedStringResource("Deny", comment: "Row quick action")) { Task { await model.decideFirst(in: entry, decision: Decision.rejectOnce) } },
                .init(title: LocalizedStringResource("Allow", comment: "Row quick action"), primary: true) { Task { await model.decideFirst(in: entry, decision: Decision.allowOnce) } },
            ])
        }
        if entry.state == SessionState.awaitingInput, entry.review == nil, !entry.isSnoozed {
            return RowActions(items: [.init(title: LocalizedStringResource("Reply", comment: "Row quick action")) {
                model.open(entry)
                NotificationCenter.default.post(name: .focusComposer, object: nil)
            }])
        }
        return RowActions()
    }

    @ViewBuilder private var menu: some View {
        if entry.isWorkspaceProposal {
            workspaceProposalMenu
        } else {
            entryMenu
        }
    }

    /// Titled with the name and who proposed it; Open the
    /// proposing workspace, Start Workspace, Start With Another Agent…,
    /// Snooze, and Decline Proposal… in Acknowledge's place.
    @ViewBuilder private var workspaceProposalMenu: some View {
        let name = entry.review?.title ?? ""
        Section(String(localized: "\(name) · proposed by \(model.title(of: entry.workspace))", comment: "Row menu head: a proposed workspace and the workspace whose agent proposed it")) {
            Button { model.open(entry) } label: { Text("Open \(model.title(of: entry.workspace))", comment: "Row menu: open the workspace that proposed it") }
            Group {
                Button { Task { await model.startProposal(entry) } } label: { Text("Start Workspace", comment: "Workspace proposal card: start the proposed workspace") }
                Button { model.startWithAnotherAgent(entry) } label: { Text("Start With Another Agent…", comment: "Row menu: start a proposed workspace with another harness or model") }
                let open = model.workspaceProposals(for: entry.workspace).count
                if ProposalBatch.offered(open: open) {
                    Button { model.askStartAll(planner: entry.workspace) } label: { Text("Start All \(open) Proposals…", comment: "Row menu: start every open proposal of the planner") }
                        .accessibilityIdentifier("wsproposal.menu.startAll")
                }
            }
            .disabled(entry.declineOnly)
            .help(entry.declineOnly ? DeclineOnly.help : "")
        }
        Divider()
        if !entry.isSnoozed {
            Button { model.highlight(entry); model.peek.open(model) } label: { Text("Peek", comment: "Row menu") }
        }
        snoozeMenu
        if entry.declineOnly {
            Button { model.askDecline(entry) } label: { Text("Decline Proposal", comment: "Row menu: drop an agent's proposed workspace whose proposing workspace was archived") }
        } else {
            Button { model.askDecline(entry) } label: { Text("Decline Proposal…", comment: "Row menu: drop an agent's proposed workspace, with a reason") }
        }
    }

    @ViewBuilder private var snoozeMenu: some View {
        Menu {
            ForEach(model.snoozeChoices(entry)) { c in
                if c.kind == .session {
                    Menu(c.title) {
                        ForEach(c.sessions, id: \.ref) { r in
                            Button(model.title(of: r.ref)) { Task { await model.snooze(entry, c, session: r.session?.id ?? "") } }
                        }
                    }
                } else {
                    Button(c.accessory.isEmpty ? c.title : "\(c.title) · \(c.accessory)") { Task { await model.snooze(entry, c) } }
                }
            }
        } label: { Text("Snooze…", comment: "Row menu") }
    }

    @ViewBuilder private var entryMenu: some View {
        let plan = entry.approvals.open.first { $0.toolKind == "switch_mode" }
        if let plan {
            // Approve Plan: the agent's own options, never the two that
            // turn approvals off (they confirm in the card or the window).
            if let o = PlanReader.peekOptions(plan.choices) {
                Button(o.accept.name) { Task { await model.decide(plan, decision: o.accept.kind, optionID: o.accept.optionId) } }
                if let reject = o.reject {
                    Button(reject.name) { Task { await model.decide(plan, decision: reject.kind, optionID: reject.optionId) } }
                }
            }
        } else if let q = entry.approvals.open.first, q.isQuestion {
            Button { model.openQuestion(ref: entry.workspace) } label: { Text("Answer…", comment: "Row menu, Peek, Board card: open the workspace on the agent's question") }
            Button { Task { await model.skip(q) } } label: { Text("Skip Question", comment: "Row menu: skip the agent's question") }
        } else if !entry.approvals.open.isEmpty {
            Button("Allow Once") { Task { await model.decideFirst(in: entry, decision: Decision.allowOnce) } }
            Button("Always Allow") { Task { await model.decideFirst(in: entry, decision: Decision.allowAlways) } }
            Button("Deny") { Task { await model.decideFirst(in: entry, decision: Decision.rejectOnce) } }
        }
        Button("Open") { model.open(entry) }
        if plan != nil, model.canReadPlan(entry.workspace) {
            // Opens the plan window and decides nothing.
            Button { model.readPlan(ref: entry.workspace) } label: { Text("Read Plan", comment: "Approve plan card, row menu and plan line: open the plan in its own window") }
                .keyboardShortcut("p", modifiers: [.command, .control])
        }
        if entry.isProposal {
            let buttons = model.proposalActions(for: entry.workspace)
            if buttons.offersSendBack {
                Button { Task { await model.sendBackProposal(entry) } } label: { Text("Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again") }
                    .disabled(!buttons.canSendBack)
            }
            Button { Task { await model.openProposal(entry) } } label: { Text("Open Pull Request", comment: "Peek: a pull request ready to merge") }
                .disabled(!buttons.canOpen)
        }
        if !entry.isSnoozed {
            Button { model.highlight(entry); model.peek.open(model) } label: { Text("Peek", comment: "Row menu") }
        }
        if !entry.id.isEmpty {
            // SnoozeMenu README: only the events that apply, then Acknowledge.
            snoozeMenu
            if entry.isProposal {
                // Acknowledging a proposal declines it: say so.
                Button { Task { await model.declineProposal(entry) } } label: { Text("Decline Proposal", comment: "Snooze menu: drop an agent's pull request proposal") }
                    .disabled(!model.proposalActions(for: entry.workspace).canDecline)
            } else {
                Button { Task { await model.acknowledge(entry) } } label: { Text("Acknowledge", comment: "Row menu") }
            }
        }
        // A workspace's row offers Archive… wherever it is listed.
        if let row = model.row(for: entry.workspace) {
            Divider()
            Button { model.archiveRef = row.ref } label: { Text("Archive…", comment: "Menu") }
                .disabled(!model.isOnline)
        }
    }
}

extension Foundation.Notification.Name {
    /// p, ⌘R: focus the composer of the selected session.
    static let focusComposer = Foundation.Notification.Name("io.sulky.focusComposer")
}

/// The sidebar's foot: the archive's undo note and `SidebarFoot`, in a view
/// of its own so what it reads (the plan meters, today's usage, the daemon,
/// the minute's tick) redraws the foot and not the whole tree.
private struct SidebarFootHost: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        // Redrawn once a minute: the reading's age, a reset passing.
        let _ = model.planTick
        VStack(spacing: 0) {
            if let undo = model.archiveUndo {
                ArchiveUndoNote(undo: undo) { Task { await model.undoArchive() } }
                    // A new archive is a new note, announced again.
                    .id(undo.entries.map(\.params.workspace))
            }
            SidebarFoot(accounts: model.planAccounts, silent: model.silentHarnesses, online: model.isOnline, connecting: model.connection == .connecting, daemon: model.footDaemonLine,
                        working: model.working.count, waiting: model.needsYou.count, today: model.footUsage,
                        expanded: model.footExpanded, toggle: model.footFits ? { model.footExpanded.toggle() } : nil,
                        openUsage: { model.openUsageWindow?() },
                        openDaemon: { model.settingsTab = .daemon; model.openSettings?() })
        }
    }
}
