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
    @FocusState private var focused: Bool
    /// The foot's details open in this window (⌃⌘U).
    @SceneStorage("sidebar.footExpanded") private var savedFootExpanded = false

    /// The window height below which the foot stays compact.
    nonisolated static let footDetailsHeight: CGFloat = 700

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
                        TriageSplitsBar().padding(.top, Space.s2).padding(.bottom, Space.s2 - 1)
                    }
                    needsYou(searching: searching)
                    if let note = model.acknowledgedNote {
                        Text(verbatim: note)
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                            .padding(.horizontal, Space.s2).padding(.vertical, Space.s1)
                    }
                    // What finished today, while nothing waits.
                    if model.needsYou.isEmpty, !model.doneToday.isEmpty, !searching {
                        SectionHead(title: LocalizedStringResource("Done today", comment: "Sidebar section"), count: model.doneToday.count)
                        ForEach(model.doneToday) { item in
                            HStack(spacing: Space.s2) {
                                Dot(color: Palette.gray, size: Layout.smallDot, hollow: true)
                                // One text, as in the rows above: “Round tax per order · shop”.
                                TextRuns().adding(model.title(of: item.ref), Palette.ink)
                                    .adding(" · " + String(item.ref.split(separator: "/").first ?? ""), Palette.dim).text
                                    .lineLimit(1)
                                Spacer(minLength: Space.s2)
                                Text(verbatim: item.text).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                            }
                            .font(.style(.body))
                            .padding(.horizontal, Space.s2)
                            .frame(minHeight: 28)
                            .contentShape(Rectangle())
                            .onTapGesture { model.view = .inbox; model.choose(.entry(item.ref)) }
                            .accessibilityElement(children: .combine)
                        }
                    }
                    let snoozed = model.listedSnoozed
                    if !snoozed.isEmpty {
                        SectionHead(title: LocalizedStringResource("Snoozed", comment: "Sidebar section"), count: snoozed.count)
                        rows(snoozed)
                    }
                    if searching {
                        // The workspaces whose title or short name matches,
                        // under their projects (folded ones too), then the
                        // transcript hits.
                        ForEach(model.projects.filter { !model.rows(of: $0.id).isEmpty }, id: \.id) { project in
                            tree(project, searching: true)
                        }
                        SearchResults()
                    } else {
                        SectionHead(title: LocalizedStringResource("Projects", comment: "Sidebar section"),
                                    add: (AppCommand.command(.newProject).tooltip, { AppCommand.command(.newProject).run(model) }))
                        ForEach(model.projects, id: \.id) { project in
                            tree(project, searching: false)
                        }
                    }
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
            .onKeyPress(.return) {
                // ↩ is the person's choice: New workspace makes way (its
                // draft waits for the next ⌘N).
                model.endCreating()
                if case .project = model.selection {
                    model.openProjectDetail()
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
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            // Redrawn once a minute: the reading's age, a reset passing.
            let _ = model.planTick
            SidebarFoot(accounts: model.planAccounts, silent: model.silentHarnesses, online: model.isOnline, connecting: model.connection == .connecting, daemon: model.footDaemonLine,
                        working: model.working.count, waiting: model.needsYou.count, today: model.footUsage,
                        expanded: model.footExpanded, toggle: model.footFits ? { model.footExpanded.toggle() } : nil,
                        openUsage: { model.openUsageWindow?() },
                        openDaemon: { model.settingsTab = .daemon; model.openSettings?() })
        }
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

    /// A project, and under it unless folded its facts line and its
    /// workspaces in the board's order. While searching only the matching
    /// workspaces, also of a folded project, without the facts line.
    @ViewBuilder private func tree(_ project: ProjectSummary, searching: Bool) -> some View {
        // The project row speaks for all its workspaces, not only the matches.
        let rollup = ProjectRollup(rows: model.rows(of: project.id, matching: false))
        let folded = model.foldedProjects.contains(project.id)
        let selected = model.selection == .project(project.id)
        ProjectTreeRow(name: project.name.isEmpty ? project.id : project.name, rollup: rollup, folded: folded, selected: selected,
                       density: Density(rowSize)) { toggle(project.id) }
            .modifier(RowFocus(on: focused && selected))
            .id(RowKey.project(project.id))
            // A click on a project narrows to it (ProjectTreeRow README), and
            // gives the list the keys: ← → Space act on the row just clicked.
            .onTapGesture { focusList(); model.multi.clear(); model.selection = .project(project.id); model.openProjectDetail() }
            // The archived group's count: its first page loads
            // once the project's tree shows.
            .task(id: "\(project.id) \(folded) \(model.isOnline)") {
                if !folded, !searching { await model.loadArchived(project.id) }
            }
            .contextMenu {
                Button { model.selection = .project(project.id); model.openProjectDetail() } label: { Text("Open", comment: "Sidebar tree: a project's menu") }
                Button { model.startCreating(project: project.id) } label: { Text("New Workspace…", comment: "Menu") }
                Button { toggle(project.id) } label: {
                    folded ? Text("Expand", comment: "Sidebar tree: VoiceOver action") : Text("Collapse", comment: "Sidebar tree: VoiceOver action")
                }
            }
        if !folded || searching {
            let facts = searching ? "" : rollup.facts
            if !facts.isEmpty {
                Text(verbatim: facts)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                    .padding(.leading, 26).padding(.trailing, Space.s2).padding(.bottom, Space.s1)
                    .accessibilityHidden(true)
            }
            // Started workspaces one level under the workspace that started
            // them.
            ForEach(model.treeRows(of: project.id), id: \.row.ref) { item in
                let row = item.row
                let many = model.multi.contains(.workspace(row.ref))
                let on = isTreeSelected(row.ref) && !model.multi.isMultiple || many
                let startedBy = row.workspace.startedBy.isEmpty ? "" : String(localized: "started by \(model.title(of: row.workspace.startedBy))", comment: "Sidebar tree: tooltip of a workspace an agent started")
                TreeWorkspaceRow(title: row.workspace.displayTitle, state: ProjectRollup.state(of: row), accessory: ProjectRollup.accessory(row),
                                 tooltip: row.workspace.tooltip(startedBy),
                                 project: project.name.isEmpty ? project.id : project.name, selected: on,
                                 density: Density(rowSize), nested: item.nested)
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
            }
            if !searching { archivedGroup(project) }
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
        Button { model.archiveRef = row.ref } label: { Text("Archive…", comment: "Menu") }
            .keyboardShortcut(.delete)
            .disabled(!model.isOnline)
    }

    /// The project's archived workspaces at the end of its tree: “Archived ·
    /// 7”, folded by default; unfolded, a dim row each with the day it was
    /// archived, and “Show 20 more” while more are left.
    @ViewBuilder private func archivedGroup(_ project: ProjectSummary) -> some View {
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
            if open {
                ForEach(list.items, id: \.id) { w in
                    let on = model.selection == .archived(w.id, project: project.id) && !model.multi.isMultiple || model.multi.contains(.archived(w.id))
                    TreeWorkspaceRow(title: w.displayTitle, state: nil, accessory: ArchivedDay.text(w.archivedAt), tooltip: Self.archivedTooltip(w),
                                     project: name, selected: on, density: Density(rowSize), nested: true, dim: true,
                                     voice: String(localized: "\(w.displayTitle), archived \(ArchivedDay.spoken(w.archivedAt)), in \(name)",
                                                   comment: "Sidebar tree for VoiceOver: an archived workspace, the day it was archived and its project"))
                        .accessibilityIdentifier("tree.archived.row." + w.id)
                        .modifier(RowFocus(on: focused && on))
                        .id(RowKey.archived(w.id, project: project.id))
                        .onTapGesture { tap(.archived(w.id)) }
                        .contextMenu { archivedMenu(w) }
                        .accessibilityActions { archivedMenu(w) }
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
                    .accessibilityIdentifier("tree.archived.more." + project.id)
                }
            }
        }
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
        if states.contains("deleted") { return String(localized: "\(w.name) · branch deleted", comment: "Sidebar tree: an archived workspace's tooltip") }
        if states.contains("kept") { return String(localized: "\(w.name) · branch kept", comment: "Sidebar tree: an archived workspace's tooltip") }
        return w.name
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

    /// Whether a project's workspaces are listed: unfolded, or searching.
    private func listsWorkspaces(of id: String) -> Bool {
        model.showsHits || !model.foldedProjects.contains(id)
    }

    private func fold(_ close: Bool, _ proxy: ScrollViewProxy) -> KeyPress.Result {
        switch currentKey {
        case .project(let id)?:
            guard close != model.foldedProjects.contains(id) else { return .handled }
            toggle(id)
            return .handled
        case .workspace(let ref)? where close:
            guard let id = model.row(for: ref)?.project.id else { return .ignored }
            model.selectQuietly(.project(id))
            proxy.scrollTo(RowKey.project(id))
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
                    rows(group)
                }
            }
        } else if model.showsSplits, let k = split.kind {
            SectionHead(title: k.title, count: listed.count, signal: k == .approve, top: 0)
            if listed.isEmpty, !searching {
                Text(verbatim: emptySplit(k))
                    .font(.style(.body)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s2).padding(.vertical, 6)
            }
            rows(listed)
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
                rows(waiting)
            }
            if !ready.isEmpty {
                SectionHead(title: InboxKind.review.title, count: ready.count)
                rows(ready)
            }
        }
    }

    private func rows(_ entries: [InboxEntry]) -> some View {
        ForEach(entries, id: \.rowID) { entry in
            // While the peek is open, its row is the marked one:
            // ↑↓ in the peek shows where you are; the session behind stays.
            let selected = model.peek.isOpen ? model.peek.current == PeekModel.key(entry) : model.isCurrent(entry) && model.treeRef != entry.workspace
            SidebarInboxRow(entry: entry, selected: selected)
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
    }

    /// Every row in order, for ↑↓: Needs you, Snoozed, then each project
    /// and, unless folded, its workspaces and its archived group (its rows
    /// when unfolded); while searching only the projects with matches.
    private var keys: [RowKey] {
        let entries = (model.listed + model.listedSnoozed).map { RowKey.entry(PeekModel.key($0)) }
        return entries + model.projects.flatMap { p -> [RowKey] in
            let all = model.rows(of: p.id)
            if model.showsHits && all.isEmpty { return [] }
            let rows = listsWorkspaces(of: p.id) ? model.treeRows(of: p.id).map { RowKey.workspace($0.row.ref) } : []
            return [.project(p.id)] + rows + archivedKeys(p.id)
        }
    }

    /// The archived group's head and, unfolded, its rows.
    private func archivedKeys(_ project: String) -> [RowKey] {
        guard !model.showsHits, !model.foldedProjects.contains(project), let list = model.archived[project], !list.items.isEmpty else { return [] }
        let rows = model.archivedOpen.contains(project) ? list.items.map { RowKey.archived($0.id, project: project) } : []
        return [.archivedGroup(project)] + rows
    }

    private var currentKey: RowKey? {
        switch model.selection {
        case .entry(let ref):
            if model.treeRef != ref, let e = model.currentEntry { return .entry(PeekModel.key(e)) }
            // A workspace hidden in a folded project: its project's row,
            // so ↑↓ go on from there instead of jumping to an end.
            if let id = model.row(for: ref)?.project.id, !listsWorkspaces(of: id) { return .project(id) }
            return .workspace(ref)
        case .project(let id): return .project(id)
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
    @Environment(AppModel.self) private var model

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
    @Environment(AppModel.self) private var model
    @Environment(\.sidebarRowSize) private var rowSize
    let entry: InboxEntry
    var selected = false

    var body: some View {
        let session = model.row(for: entry.workspace)?.session
        let context = session.flatMap { $0.contextSize > 0 ? ContextFill(used: $0.contextUsed, size: $0.contextSize) : nil }
        InboxRow(entry: entry, context: context, selected: selected, density: Density(rowSize), actions: quick,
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
            return RowActions(items: [
                .init(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal")) {
                    Task { await model.declineProposal(entry) }
                },
                .init(title: LocalizedStringResource("Open", comment: "Row quick action: open the pull request an agent proposed"), primary: true) {
                    Task { await model.openProposal(entry) }
                },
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
            Button { Task { await model.openProposal(entry) } } label: { Text("Open Pull Request", comment: "Peek: a pull request ready to merge") }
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
