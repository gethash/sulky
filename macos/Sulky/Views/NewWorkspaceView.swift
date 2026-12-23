import SulkyKit
import SwiftUI

/// New workspace (N, ⌘N, the toolbar's + and a Board column's
/// +): the session's place shows a composer whose head says where the
/// workspace goes – project, place, agent – and what the dry run says will
/// happen. ↩ with nothing typed opens it at once (no agent yet); the first
/// prompt otherwise names it and starts the agent: no sheet, no
/// name field. ↩ creates, ⇧↩ adds a line, ⌥⌘P opens the place menu, Esc
/// leaves.
struct NewWorkspaceView: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The words sit above the composer, where the eye already is.
            Spacer(minLength: Space.s6)
            VStack(alignment: .leading, spacing: Space.s2) {
                Group {
                    if draft.isMany {
                        Text("New workspace in \(draft.target.count) projects", comment: "New workspace: the heading, several projects")
                    } else {
                        Text("New workspace in \(projectName(draft.project))", comment: "New workspace: the heading")
                    }
                }
                .font(.style(.title)).foregroundStyle(Palette.ink)
                Group {
                    if draft.isMany {
                        Text("One prompt, one workspace in each: the same short name on a new branch from each project’s default branch. Each project’s own agent starts it; the agent in each picks its title as it goes.",
                             comment: "New workspace in several projects: what the first prompt does")
                    } else {
                        Text("Start it now, or say what to do first. ↩ with nothing typed opens the workspace at once: drop files, open its own files and terminals, and your first message starts the agent. Your first prompt names the branch.",
                             comment: "New workspace: what ↩ does with and without a prompt")
                    }
                }
                .font(.style(.body)).foregroundStyle(Palette.dim)
                if let refusal = draft.refusal {
                    Text(verbatim: refusal).font(.style(.meta)).foregroundStyle(Palette.red)
                } else if !draft.plan.isEmpty {
                    Text(verbatim: draft.plan).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .accessibilityIdentifier("newWorkspace.plan")
                }
            }
            // No fixedSize on these lines: the split view asks its columns
            // for their least size at almost no width, where a fixed text
            // wraps after each word and grows thousands of points tall –
            // the window then laid every column out beyond its edges.
            // Their priority lets the spacer above give way first.
            .layoutPriority(1)
            .frame(maxWidth: 640, alignment: .leading)
            .padding(.horizontal, Space.s6)
            .padding(.bottom, Space.s4)
            CreatingComposer(draft: draft)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: draft.project) {
            guard !AppRuntime.isTesting else { return }
            await draft.load()
        }
        .task(id: previewKey) {
            guard !AppRuntime.isTesting else { return }
            // Typing: ask once the words rest a moment.
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            await draft.refreshPreview(prompt: draft.composer.promptText)
        }
    }

    /// What the dry run depends on: the place and the prompt's first words.
    private var previewKey: String {
        let words = draft.composer.plainText.split(whereSeparator: \.isWhitespace).prefix(6).joined(separator: " ")
        return [draft.targetIDs.joined(separator: ","), draft.place.rawValue, draft.base, draft.branch, draft.customName ?? "", draft.start.harness, draft.start.model,
                draft.start.effort, draft.start.stop, words].joined(separator: "\u{0}")
    }

    private func projectName(_ id: String) -> String {
        model.projects.first { $0.id == id }.map { $0.name.isEmpty ? $0.id : $0.name } ?? id
    }
}

/// The composer of a new workspace: its head (project, place, agent), the
/// field, the status line with the stop and Create.
struct CreatingComposer: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft
    @State private var focused = false
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let c = draft.composer
        let shape = RoundedRectangle(cornerRadius: Radius.panel)
        VStack(alignment: .leading, spacing: 6) {
            CreatingHead(draft: draft)
            ComposerChips(c: c)
            ComposerTextField(composer: c, placeholder: placeholder, editable: c.editorApp == nil && !draft.busy, shell: c.mode == .shell,
                              vim: model.settings.vimKeys, revision: c.revision, focusToken: c.focusToken, popover: c.popover) { on in
                focused = on
                model.composerFocused = on
            }
            .accessibilityLabel(Text("First prompt of the new workspace", comment: "New workspace: the field for VoiceOver"))
            HStack(spacing: Space.s2) {
                StopMenu(draft: draft)
                if draft.eachAgent {
                    // Several projects, no agent chosen: each project's own.
                    Text("each default", comment: "New workspace in several projects: every project's own model and effort").lineLimit(1).foregroundStyle(Palette.ink)
                        .accessibilityIdentifier("newWorkspace.agentWords")
                } else if let words = draft.agentWords(model.harnessOptions[draft.harness]) {
                    // The model and effort the agent starts with:
                    // the project's until the Agent chip picks others.
                    Text(verbatim: words).lineLimit(1).foregroundStyle(Palette.ink)
                        .help(Text("The model and effort the agent starts with – the Agent chip changes them", comment: "New workspace: tooltip of the model and effort"))
                        .accessibilityIdentifier("newWorkspace.agentWords")
                }
                if !draft.eachAgent, let billing = StartAuth.billing(harness) {
                    Text(verbatim: billing).lineLimit(1).truncationMode(.tail)
                }
                Spacer(minLength: Space.s2)
                Text(draft.isMany ? LocalizedStringResource("↩ lists them · ⇧↩ new line", comment: "New workspace in several projects: keys")
                     : draft.nameIsTaken ? LocalizedStringResource("the name is taken", comment: "New workspace: the Branch field's name is held by an active workspace, nothing is created")
                     : draft.goesThere ? LocalizedStringResource("this branch is already checked out", comment: "New workspace: the chosen branch is open elsewhere")
                     : draft.nothingTyped ? LocalizedStringResource("↩ starts · ⇧↩ new line", comment: "New workspace: keys while the field is empty, ↩ opens the workspace without a prompt")
                                          : LocalizedStringResource("↩ creates · ⇧↩ new line", comment: "New workspace: keys"))
                    .lineLimit(1)
                SendButton(title: draft.isMany ? LocalizedStringResource("Start in \(draft.target.count) Projects", comment: "New workspace in several projects: the button")
                                               : draft.goesThere ? LocalizedStringResource("Go There", comment: "New workspace: open the workspace that has the branch")
                                                  : LocalizedStringResource("Create", comment: "New workspace: the button"),
                           enabled: !draft.busy && !draft.nameIsTaken && (draft.goesThere || c.canSend)) {
                    // Go There needs no words: it takes what is typed along.
                    if draft.goesThere { draft.goThere() } else { Task { _ = await c.send() } }
                }
                .accessibilityIdentifier("newWorkspace.create")
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
        }
        .padding(.vertical, 10)
        .padding(.horizontal, 14)
        .background(Palette.window, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(focused ? Palette.ink : Palette.lineStrong, lineWidth: ComposerEdge.width(displayScale)))
        .padding(.horizontal, Space.s6)
        .padding(.bottom, Space.s4)
        .disabled(!model.isOnline)
        .onDisappear { model.composerFocused = false }
        .onAppear { c.focus() }
        // ↩ with several projects lists them first (board 521).
        .sheet(isPresented: Binding(get: { draft.confirming != nil }, set: { if !$0 { draft.confirming = nil } })) {
            if let many = draft.confirming { StartManySheet(a: many) }
        }
        .task(id: draft.start.harness) {
            let h = draft.start.harness.isEmpty ? draft.config?.harness ?? "" : draft.start.harness
            guard !h.isEmpty, model.harnessOptions[h] == nil, !AppRuntime.isTesting else { return }
            await model.loadOptions(harness: h)
        }
    }

    private var harness: HarnessInfo? {
        model.harnesses.first { $0.name == draft.harness }
    }

    private var placeholder: String {
        String(localized: "Say what to do, or ↩ to start without a prompt", comment: "New workspace: the field's placeholder; ↩ with nothing typed opens the workspace")
    }
}

/// “New workspace in [shop ▾] [new branch from main ▾] [Claude Code ▾] ·
/// note”: the head row.
private struct CreatingHead: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        HStack(spacing: 6) {
            Text("New workspace in", comment: "New workspace: before the chips").foregroundStyle(Palette.dim)
            if draft.fixed {
                HeadChip(title: projectName(draft.project), menu: false)
            } else {
                Button { draft.projectsOpen.toggle() } label: { HeadChip(title: draft.chipTitle) }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Project, \(draft.chipTitle)", comment: "New workspace: the project chip for VoiceOver"))
                    .accessibilityIdentifier("newWorkspace.project")
                    .popover(isPresented: $draft.projectsOpen, arrowEdge: .bottom) { ProjectPicker(draft: draft) }
            }
            Button { draft.placeOpen.toggle() } label: { HeadChip(title: draft.placeTitle) }
                .buttonStyle(.plain)
                .help(Text(verbatim: AppCommand.command(.choosePlace).tooltip))
                .accessibilityLabel(Text("Place, \(draft.placeTitle)", comment: "New workspace: the place chip for VoiceOver"))
                .accessibilityIdentifier("newWorkspace.place")
                .popover(isPresented: $draft.placeOpen, arrowEdge: .bottom) { PlaceMenu(draft: draft) }
            CreatingAgentChip(draft: draft)
            if let note = draft.placeNote {
                Text(verbatim: "· " + note).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                    .accessibilityIdentifier("newWorkspace.placeNote")
            }
            Spacer(minLength: 0)
        }
        .font(.style(.meta))
    }

    private func name(_ p: ProjectSummary) -> String { p.name.isEmpty ? p.id : p.name }

    private func projectName(_ id: String) -> String {
        model.projects.first { $0.id == id }.map(name) ?? id
    }
}

/// The project chip's pop-over (board 521): checkmarks that stay while you
/// tick – the ungrouped projects first, then a section per sidebar group
/// (the order of `ScopePicker`) with “Whole group: sites” – so one prompt can
/// start a workspace in several projects. The last ticked project stays.
struct ProjectPicker: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        let layout = draft.layout
        VStack(alignment: .leading, spacing: 0) {
            ForEach(layout.ungrouped, id: \.id) { p in project(p) }
            ForEach(layout.groups, id: \.name) { g in
                Rectangle().fill(Palette.line).frame(height: 0.5).padding(.vertical, Space.s1).padding(.horizontal, Space.s2)
                Text(verbatim: g.name).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, 10).padding(.top, 2).padding(.bottom, 2)
                    .accessibilityAddTraits(.isHeader)
                if g.projects.count > 1 {
                    let members = g.projects.map(\.id)
                    row(on: draft.target.isWhole(members), id: "newWorkspace.group.\(g.name)", action: { draft.toggleGroup(members) }) {
                        Text("Whole group: \(g.name)", comment: "New workspace: the project pop-over ticks every project of a sidebar group")
                    } trailing: {
                        Text("\(members.count) projects", comment: "New workspace: the size of a sidebar group").font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
                ForEach(g.projects, id: \.id) { p in project(p) }
            }
            Text("\(draft.target.count) projects · stays open while you tick · esc closes", comment: "New workspace: foot of the project pop-over")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, 10).padding(.top, 8).padding(.bottom, Space.s1)
        }
        .padding(6)
        .frame(width: 320)
        .background(Palette.raised)
        .font(.style(.body))
    }

    private func project(_ p: ProjectSummary) -> some View {
        let words = ProjectRollup(rows: model.rows(of: p.id, matching: false)).words
        return row(on: draft.target.contains(p.id), id: "newWorkspace.project.\(p.id)", action: { draft.toggleProject(p.id) }) {
            Text(verbatim: p.name.isEmpty ? p.id : p.name)
        } trailing: {
            Text(verbatim: words).font(.style(.meta)).foregroundStyle(Palette.dim)
        }
    }

    private func row<L: View, T: View>(on: Bool, id: String, action: @escaping () -> Void, @ViewBuilder label: () -> L, @ViewBuilder trailing: () -> T) -> some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Image(systemName: "checkmark").font(.system(size: 10, weight: .semibold)).opacity(on ? 1 : 0).frame(width: 14)
                label().foregroundStyle(Palette.ink).lineLimit(1)
                Spacer(minLength: Space.s2)
                trailing()
            }
            .padding(.horizontal, 6)
            .frame(height: 26)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier(id)
    }
}

/// A chip of the head: the value in `ink`, a chevron when it opens a menu.
private struct HeadChip: View {
    let title: String
    var menu = true

    var body: some View {
        HStack(spacing: 3) {
            Text(verbatim: title).foregroundStyle(Palette.ink).lineLimit(1)
            if menu { Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim) }
        }
        .font(.style(.meta))
        .padding(.horizontal, 8)
        .frame(height: 22)
        .background(Palette.fill1, in: Capsule())
        .contentShape(Capsule())
    }
}

/// The agent chip: one menu for the first run's agent – every
/// harness the daemon knows with how it bills, the chosen harness's models
/// and its effort. Defaults are the project's.
private struct CreatingAgentChip: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        let current = draft.harness
        let title = draft.eachAgent ? String(localized: "each project’s agent", comment: "New workspace in several projects: no agent chosen, each project starts its own") : harnessName(current)
        Button { draft.agentOpen.toggle() } label: { HeadChip(title: title) }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Agent, \(title)", comment: "New workspace: the agent chip for VoiceOver"))
            .accessibilityValue(Text(verbatim: draft.agentWords(model.harnessOptions[current]) ?? ""))
            .accessibilityIdentifier("newWorkspace.agent")
            .popover(isPresented: $draft.agentOpen, arrowEdge: .bottom) { AgentMenu(draft: draft) }
    }
}

/// The Agent chip's menu: Agent (harness and billing), Model ·
/// <harness>, Effort as a segmented row.
struct AgentMenu: View {
    @Environment(AppModel.self) private var model
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        let options = model.harnessOptions[draft.harness]
        VStack(alignment: .leading, spacing: 2) {
            head(String(localized: "Agent", comment: "Agent chip menu: the harness section"))
            ForEach(names, id: \.self) { h in
                row(on: h == draft.harness && !draft.eachAgent, trailing: auth(h)) {
                    draft.choose(harness: h)
                } label: {
                    Text(verbatim: harnessName(h))
                }
            }
            if draft.eachAgent {
                // The models belong to one harness: each project keeps its own
                // until an agent is picked for all of them.
                Divider().padding(.vertical, 4)
                Text("Each project starts with its own agent, model and effort. Pick an agent to start them all with it.", comment: "Agent chip menu, several projects: no agent chosen")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 6).padding(.bottom, 2)
            } else {
            Divider().padding(.vertical, 4)
            head(String(localized: "Model · \(harnessName(draft.harness))", comment: "Agent chip menu: the model section, with the harness"))
            // Default: the project's model for its own harness, else the
            // agent's own; Create then sends none.
            row(on: draft.start.model.isEmpty, trailing: defaultWords(options, OptionKind.model, draft.defaultModel)) {
                draft.start.model = ""
            } label: {
                Text("Default", comment: "Agent chip menu: the project's (or the agent's own) model or effort; nothing is sent")
            }
            .accessibilityIdentifier("newWorkspace.model.default")
            ForEach(values(options, OptionKind.model, draft.start.model), id: \.value) { v in
                row(on: v.value == draft.start.model) { draft.start.model = v.value } label: { Text(verbatim: StartPickers.name(v)) }
            }
            let efforts = values(options, OptionKind.effort, draft.start.effort)
            if !efforts.isEmpty {
                Divider().padding(.vertical, 4)
                head(String(localized: "Effort", comment: "Start pickers"))
                // The first segment is Default ("" sends none), as for the model.
                Picker(selection: Binding(get: { draft.start.effort }, set: { draft.start.effort = $0 })) {
                    Text("Default", comment: "Agent chip menu: the project's (or the agent's own) model or effort; nothing is sent").tag("")
                    ForEach(efforts, id: \.value) { v in Text(verbatim: StartPickers.name(v)).tag(v.value) }
                } label: {
                    Text("Effort", comment: "Start pickers")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .controlSize(.small)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, Space.s2)
                .padding(.vertical, 4)
                .accessibilityIdentifier("newWorkspace.effort")
            }
            }
        }
        .padding(Space.s2)
        // At least 300 pt, wider when the effort row needs it: a segmented
        // control never shrinks below its segments, and a fixed width let
        // six of them push every row out of the popover's left edge.
        .frame(minWidth: 300)
        .fixedSize()
        .font(.style(.body))
    }

    private var names: [String] {
        var n = model.harnesses.map(\.name)
        if !draft.harness.isEmpty, !n.contains(draft.harness) { n.insert(draft.harness, at: 0) }
        return n
    }

    /// What the harness offers; the current value first when it is not
    /// among them (before the harness's first session).
    private func values(_ options: SessionOptions?, _ kind: String, _ current: String) -> [OptionValue] {
        var vs = options?.options.first { $0.kind == kind }?.values ?? []
        if !current.isEmpty, !vs.contains(where: { $0.value == current }) { vs.insert(OptionValue(value: current), at: 0) }
        return vs
    }

    /// What Default stands for: the project's value by its name, or the
    /// agent's own.
    private func defaultWords(_ options: SessionOptions?, _ kind: String, _ value: String) -> String {
        value.isEmpty ? String(localized: "agent's own", comment: "Agent chip menu: Default means the agent's own model")
            : StartPickers.label(options, kind, value)
    }

    /// “subscription”, “API key $”.
    private func auth(_ h: String) -> String {
        guard let info = model.harnesses.first(where: { $0.name == h }), !info.auth.isEmpty else { return "" }
        if info.auth == "api_key" { return String(localized: "API key $", comment: "Agent chip: the harness bills a key") }
        return info.auth == "subscription" ? String(localized: "subscription", comment: "Start pickers: the harness's auth") : info.auth
    }

    private func head(_ title: String) -> some View {
        Text(verbatim: title).font(.style(.meta)).foregroundStyle(Palette.dim).padding(.horizontal, 6).padding(.top, 2)
    }

    private func row<L: View>(on: Bool, trailing: String = "", _ action: @escaping () -> Void, @ViewBuilder label: () -> L) -> some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Image(systemName: "checkmark").font(.system(size: 10, weight: .semibold)).opacity(on ? 1 : 0).frame(width: 18)
                label().foregroundStyle(Palette.ink)
                Spacer(minLength: Space.s2)
                if !trailing.isEmpty {
                    Text(verbatim: trailing).font(.style(.meta)).foregroundStyle(trailing.contains("$") ? Palette.money : Palette.dim)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// The stop the agent starts in: the ring's stops; in a project that asks,
/// Edits and Auto are not offered (they answer requests themselves).
private struct StopMenu: View {
    @Bindable var draft: NewWorkspaceDraft

    var body: some View {
        let current = draft.stop
        let guarded = draft.config?.guarded == true
        Menu {
            Button { draft.start.stop = "" } label: {
                if draft.start.stop.isEmpty { Label { Text("Project's stop", comment: "New workspace: the stop of the project") } icon: { Image(systemName: "checkmark") } }
                else { Text("Project's stop", comment: "New workspace: the stop of the project") }
            }
            Divider()
            ForEach(StopRing.order, id: \.self) { id in
                Button { draft.start.stop = id } label: {
                    if draft.start.stop == id { Label(StopRing.word(id), systemImage: "checkmark") } else { Text(verbatim: StopRing.word(id)) }
                }
                .disabled(guarded && ProjectEditor.asksLess(id))
            }
        } label: {
            Text(verbatim: current.isEmpty ? String(localized: "default mode", comment: "Start pickers: the agent's own mode") : StopRing.word(current))
                .foregroundStyle(Palette.ink)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .accessibilityLabel(Text("Mode, \(current.isEmpty ? String(localized: "default mode", comment: "Start pickers: the agent's own mode") : StopRing.word(current))", comment: "New workspace: the stop for VoiceOver"))
    }
}

/// The place menu (⌥⌘P): a new branch from a base, an existing
/// branch with a filter, or the project folder itself.
struct PlaceMenu: View {
    @Bindable var draft: NewWorkspaceDraft
    @State private var branches = false
    @State private var filter = ""
    @FocusState private var filterFocused: Bool
    @FocusState private var branchFocused: Bool

    init(draft: NewWorkspaceDraft) {
        self.draft = draft
    }

    /// The gallery's menu: the branch list open, filtered.
    init(staged draft: NewWorkspaceDraft, list: Bool, filter: String = "") {
        self.draft = draft
        _branches = State(initialValue: list)
        _filter = State(initialValue: filter)
    }

    var body: some View {
        let list = branches && !draft.noGit
        VStack(alignment: .leading, spacing: 0) {
            if list {
                branchList
            } else {
                choices
            }
        }
        .padding(6)
        // The menu is 400 pt wide, the branch list 460.
        .frame(width: list ? 460 : 400)
        // Use an opaque raised surface so the window and desktop do not show
        // through the menu.
        .background(Palette.raised)
        .font(.style(.body))
        .onAppear { branches = draft.place == .branch && draft.branch.isEmpty }
        // Tab goes into the Branch field (the rows are not in the key loop).
        .onKeyPress(.tab) {
            guard !list, !draft.noGit, !draft.noCommits else { return .ignored }
            branchFocused = true
            return .handled
        }
        // The first commit may have landed since the composer opened.
        .task { if draft.noCommits { await draft.reloadBranches() } }
    }

    /// Radio rows: the same geometry as every menu, the
    /// highlight 6 pt in and the text 16 pt in, rows 26 pt.
    @ViewBuilder private var choices: some View {
        if !draft.noGit {
            PlaceRow(on: draft.place == .new, off: draft.noCommits, action: {
                draft.chosenPlace = .new
                draft.placeOpen = false
            }, label: {
                if draft.isMany {
                    Text("New branch from each default branch", comment: "Place menu: several projects, each branches from its own default")
                } else {
                    newBranchTitle(draft.base.isEmpty ? draft.defaultBase : draft.base)
                }
            }, trailing: {
                if draft.noCommits {
                    needsFirstCommit
                } else if !draft.isMany {
                    baseChoice
                }
            })
            // Across projects an existing branch or the folder itself make no sense.
            PlaceRow(on: draft.place == .branch, off: draft.noCommits || draft.isMany, action: { branches = true }, label: {
                Text("Existing branch…", comment: "Place menu")
            }, trailing: {
                if draft.isMany { oneProjectOnly } else if draft.noCommits { needsFirstCommit }
            })
        }
        PlaceRow(on: draft.place == .direct, off: draft.isMany, action: {
            draft.chosenPlace = .direct
            draft.placeOpen = false
        }, label: {
            Text("Direct in the project folder", comment: "Place menu")
        }, trailing: {
            if draft.isMany {
                oneProjectOnly
            } else {
                Text("no setup", comment: "Place menu: direct skips setup").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        })
        .accessibilityIdentifier("place.direct")
        if !draft.noGit || draft.isMany {
            Rectangle().fill(Palette.line).frame(height: 0.5).padding(.vertical, Space.s1).padding(.horizontal, Space.s2)
            if draft.noCommits, !draft.isMany {
                // What changes after the first commit; it wraps, never truncates.
                Text("\(repoShortName(draft.branches.first { $0.noCommits }?.repo ?? draft.project)) has no commits yet, so no branch can start from it. Direct works in the folder now; after the first commit the project’s Branching applies again.",
                     comment: "Place menu foot: a repo without a commit; the repo's name")
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 10)
                    .padding(.top, 6)
                    .padding(.bottom, Space.s1)
                    .accessibilityIdentifier("place.noCommits")
            } else {
                BranchField(draft: draft, focus: $branchFocused)
            }
        }
    }

    /// The reason beside a row that does not apply to several projects.
    private var oneProjectOnly: some View {
        Text("one project only", comment: "Place menu: with several projects, an existing branch or the folder itself apply to one project")
            .font(.style(.meta)).foregroundStyle(Palette.dim)
    }

    /// “base main ▾”: where a new branch starts.
    private var baseChoice: some View {
        HStack(spacing: Space.s2) {
            Text("base", comment: "Place menu: the base of a new branch").font(.style(.meta)).foregroundStyle(Palette.dim)
            Picker(selection: $draft.base) {
                Text(verbatim: draft.defaultBase).tag("")
                ForEach(draft.branchList.filter { $0.name != draft.defaultBase }, id: \.name) { b in Text(verbatim: b.name).tag(b.name) }
            } label: {
                Text("Base", comment: "Place menu")
            }
            .labelsHidden()
            .controlSize(.small)
            .fixedSize()
            .onChange(of: draft.base) { draft.chosenPlace = .new }
        }
    }

    /// The reason beside a dimmed row.
    private var needsFirstCommit: some View {
        Text("needs a first commit", comment: "Place menu: New and Existing branch wait until the repo has a commit")
            .font(.style(.meta)).foregroundStyle(Palette.dim)
    }

    /// “New branch from main”, the base in mono.
    private func newBranchTitle(_ base: String) -> Text {
        var a = AttributedString(String(localized: "New branch from \(base)", comment: "Place menu: a new branch"))
        if let r = a.range(of: base, options: .backwards) { a[r].font = .system(size: 12, design: .monospaced) }
        return Text(a)
    }

    @ViewBuilder private var branchList: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass").foregroundStyle(Palette.dim)
            TextField(text: $filter, prompt: Text("Filter branches", comment: "Place menu: the branch filter")) { Text("Filter", comment: "Place menu") }
                .textFieldStyle(.plain)
                .focused($filterFocused)
                .onSubmit { if let b = shown.first { use(b) } }
        }
        .padding(.horizontal, 6)
        .frame(height: 26)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .onAppear { filterFocused = true }
        ScrollView {
            VStack(alignment: .leading, spacing: 1) {
                ForEach(shown, id: \.name) { b in
                    Button { use(b) } label: {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(verbatim: b.name).font(.style(.code)).foregroundStyle(Palette.ink)
                            Text(verbatim: meta(b)).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 3)
                        .background(b.name == draft.branch ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                if shown.isEmpty {
                    Text("no branch matches", comment: "Place menu: the filter found nothing").font(.style(.meta)).foregroundStyle(Palette.dim).padding(6)
                }
            }
        }
        .frame(maxHeight: 260)
        .padding(.top, Space.s1)
        Text("↩ use · esc back", comment: "Place menu: keys of the branch list").font(.style(.meta)).foregroundStyle(Palette.dim)
            .padding(.horizontal, 10).padding(.top, 6).padding(.bottom, Space.s1)
            .onKeyPress(.escape) { branches = false; return .handled }
    }

    private var shown: [Branch] {
        let f = filter.trimmingCharacters(in: .whitespaces).lowercased()
        return draft.branchList.filter { f.isEmpty || $0.name.lowercased().contains(f) }
    }

    /// “3d · origin”, “open in Fix login redirect → go there”, “checked
    /// out in the project folder → direct”.
    private func meta(_ b: Branch) -> String {
        if let h = b.checkedOut {
            return h.main ? String(localized: "checked out in the project folder → direct", comment: "Place chip: the branch is the project folder's own")
                : String(localized: "open in \(draft.holderTitle(h)) → go there", comment: "Place menu: a branch checked out in another workspace")
        }
        var parts: [String] = []
        if b.committedAt > 0 { parts.append(age(since: b.committedAt)) }
        if !b.remote.isEmpty { parts.append(b.remote) }
        if b.default { parts.append(String(localized: "default", comment: "Place menu: the default branch")) }
        return parts.joined(separator: " · ")
    }

    private func use(_ b: Branch) {
        draft.chosenPlace = .branch
        draft.branch = b.name
        draft.placeOpen = false
    }
}

/// A radio row of the place menu: the radio, the label, and
/// on the trailing side what goes with it. The highlight is 6 pt from the
/// menu's edge, the text 16 pt in, the row 26 pt tall. The label is the
/// button; the trailing part keeps its own controls.
private struct PlaceRow<Label: View, Trailing: View>: View {
    let on: Bool
    /// Not possible now (a repo without a commit): dimmed, no action; the
    /// trailing text says why.
    let off: Bool
    let action: () -> Void
    @ViewBuilder let label: () -> Label
    @ViewBuilder let trailing: () -> Trailing
    @State private var hover = false

    var body: some View {
        HStack(spacing: Space.s2) {
            Button(action: action) {
                HStack(spacing: Space.s2) {
                    Circle()
                        .strokeBorder(on ? Palette.accent : Palette.lineStrong, lineWidth: on ? 4 : 1)
                        .frame(width: 12, height: 12)
                    label().foregroundStyle(off ? Palette.dim : Palette.ink).lineLimit(1)
                    Spacer(minLength: Space.s4)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(off)
            .accessibilityAddTraits(on ? .isSelected : [])
            trailing()
        }
        .padding(.horizontal, 10)
        .frame(height: 26)
        .background(hover && !off ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 6))
        .onHover { hover = $0 }
        // “New branch from main, dimmed, needs a first commit”.
        .combinedForVoiceOver(off)
    }
}

private extension View {
    /// One VoiceOver element: the row and its reason read together.
    @ViewBuilder func combinedForVoiceOver(_ on: Bool) -> some View {
        if on { accessibilityElement(children: .combine) } else { self }
    }
}


/// The Branch field at the foot of the place menu: “Branch” beside the name
/// of a new branch (a fixed “sulky/” and the short name), and under it one
/// line that says whose the name is. Empty, the prompt names the branch and
/// the field shows that name dim; typing makes the name the person's; a
/// name an active workspace holds is offered the next free one; a name
/// whose branch exists continues it. The line wraps, never truncates.
private struct BranchField: View {
    @Bindable var draft: NewWorkspaceDraft
    var focus: FocusState<Bool>.Binding

    private var mono: Font { .system(size: 12, design: .monospaced) }

    var body: some View {
        let state = draft.branchState
        let taken: Bool = { if case .taken = state { return true } else { return false } }()
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Text("Branch", comment: "Place menu: the label of the new branch's name field")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .frame(width: 44, alignment: .leading)
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 0) {
                    Text(verbatim: BranchName.prefix).font(mono).foregroundStyle(Palette.dim)
                    TextField(text: $draft.branchField, prompt: Text(verbatim: derived(state) ?? "…")) {
                        Text("Branch", comment: "Place menu: the label of the new branch's name field")
                    }
                    .textFieldStyle(.plain)
                    .font(mono)
                    .foregroundStyle(Palette.ink)
                    .focused(focus)
                    .onChange(of: draft.branchField) { _, typed in
                        // What typing leaves of a name; an empty field is
                        // the prompt's again.
                        let name = BranchName.normalize(typed)
                        if name != typed { draft.branchField = name }
                    }
                    .onSubmit {
                        // ↩ goes back to the prompt.
                        draft.placeOpen = false
                        Task {
                            try? await Task.sleep(for: .milliseconds(80))
                            draft.composer.focus()
                        }
                    }
                    .accessibilityLabel(Text("Branch", comment: "Place menu: the label of the new branch's name field"))
                    .accessibilityValue(Text(verbatim: BranchName.prefix + (BranchName.chosen(draft.branchField) ?? derived(state) ?? "")))
                    .accessibilityHint(Text(verbatim: words(state)))
                    .accessibilityIdentifier("place.branchField")
                }
                .padding(.horizontal, 6)
                .frame(height: 24)
                .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                // A taken name keeps the ring a focused field has.
                .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.ink, lineWidth: focus.wrappedValue || taken ? 1 : 0))
                note(state)
            }
        }
        .padding(.horizontal, 10)
        .padding(.top, 6)
        .padding(.bottom, Space.s1)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("place.branchName")
    }

    /// The name the prompt gives, shown dim in the empty field.
    private func derived(_ state: BranchName.State) -> String? {
        if case .follows(let d) = state { return d }
        return nil
    }

    /// The line under the field, as one sentence (VoiceOver's hint too).
    private func words(_ state: BranchName.State) -> String {
        switch state {
        case .follows where draft.isMany:
            String(localized: "the same name in every project · also each folder’s name · from your prompt until you type your own", comment: "Place menu, Branch field with several projects: the prompt names the branch")
        case .own where draft.isMany:
            String(localized: "the same name in every project · also each folder’s name · empty follows the prompt again", comment: "Place menu, Branch field with several projects: the person typed the name")
        case .follows where draft.nothingTyped:
            String(localized: "a word until your first prompt names it · the folder keeps the word · type to choose your own", comment: "Place menu, Branch field: nothing is typed yet, the daemon's word stands in")
        case .follows:
            String(localized: "from your prompt · also the folder’s name · type to choose your own", comment: "Place menu, Branch field: the prompt names the branch")
        case .own:
            String(localized: "your name · also the folder’s name · empty follows the prompt again", comment: "Place menu, Branch field: the person typed the name")
        case .taken(let t):
            String(localized: "“\(t.name)” is taken by an active workspace.", comment: "Restore sheet: the name is taken")
        case .continues(let name):
            String(localized: "continues \(BranchName.prefix + name)", comment: "Place menu, Branch field: the name's branch exists and is continued")
        }
    }

    @ViewBuilder private func note(_ state: BranchName.State) -> some View {
        switch state {
        case .follows, .own:
            Text(verbatim: words(state)).foregroundStyle(Palette.dim)
                .font(.style(.meta)).fixedSize(horizontal: false, vertical: true)
        case .taken(let t):
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Text(verbatim: words(state)).foregroundStyle(Palette.ink)
                    .fixedSize(horizontal: false, vertical: true)
                if !t.suggestion.isEmpty {
                    Button { draft.useSuggestedName() } label: { Text("Use \(t.suggestion)", comment: "Restore sheet: take the next free name") }
                        .controlSize(.small)
                        .accessibilityIdentifier("place.useSuggestion")
                }
            }
            .font(.style(.meta))
        case .continues(let name):
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                Image(systemName: "arrow.triangle.branch").font(.system(size: 10)).foregroundStyle(Palette.dim)
                continuesText(name).fixedSize(horizontal: false, vertical: true)
            }
            .font(.style(.meta))
        }
    }

    /// “continues sulky/tax”, the branch in mono.
    private func continuesText(_ name: String) -> Text {
        let branch = BranchName.prefix + name
        var a = AttributedString(String(localized: "continues \(branch)", comment: "Place menu, Branch field: the name's branch exists and is continued"))
        a.foregroundColor = Palette.ink
        if let r = a.range(of: branch, options: .backwards) { a[r].font = .system(size: 11, design: .monospaced) }
        return Text(a)
    }
}
