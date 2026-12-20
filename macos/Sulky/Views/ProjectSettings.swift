import AppKit
import SulkyKit
import SwiftUI

/// Settings › Projects: the projects on the left, the selected
/// project's keys as a form. `project.config` reads them, `project.update`
/// writes each change as a text edit of config.toml (a field left out
/// stays, an empty one removes the key), `project.add_repo` and
/// `.remove_repo` change the repo list. The list is focusable (↑↓) with
/// + and − under it; − asks, then `project.remove` takes the project out
/// of config.toml (its workspaces stay on disk). What the daemon refuses
/// shows in place under the form. Turning “Ask before tools run” off needs
/// a confirmation (−32010, then `confirm`).
struct ProjectSettings: View {
    @Environment(AppModel.self) private var model
    /// The gallery's editor; the app's lives on the model.
    @State private var stagedEditor: ProjectEditor?
    @State private var addingProject = false
    @State private var added: [ProjectSummary] = []
    /// Projects removed here that the status has not dropped yet.
    @State private var removed: Set<String> = []
    @FocusState private var listFocused: Bool

    init() {}

    /// A project's keys without a daemon (the gallery).
    init(staged config: ProjectConfig, findings: [InstructionFinding] = [], options: SessionOptions? = nil,
         bases: [String: String] = [:], refusals: [String: String] = [:]) {
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _stagedEditor = State(initialValue: ProjectEditor(model: m, staged: config, findings: findings, options: options, bases: bases, refusals: refusals))
    }

    private var editor: ProjectEditor { stagedEditor ?? model.projectEditor }

    private var projects: [ProjectSummary] {
        (model.projects + added.filter { a in !model.projects.contains { $0.id == a.id } })
            .filter { !removed.contains($0.id) }
    }

    var body: some View {
        HStack(alignment: .top, spacing: Space.s6) {
            projectList
            Group {
                if let config = editor.config, config.id == editor.selected {
                    ScrollView {
                        // The bottom margin keeps the foot off the window's
                        // edge once the form scrolls (German runs longer).
                        form(config)
                            .padding(.top, Space.s1)
                            .padding(.bottom, Space.s6)
                            .padding(.trailing, Space.s6)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                } else if projects.isEmpty {
                    VStack(spacing: Space.s3) {
                        Text("No projects yet").foregroundStyle(Palette.dim)
                        Button { addingProject = true } label: { Text("Add Project…", comment: "Settings › Projects") }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    VStack(alignment: .leading) {
                        RefusalList(refusals: editor.refusals)
                        Spacer()
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .frame(maxWidth: .infinity, alignment: .topLeading)
        }
        .font(.style(.body))
        .padding(.top, Space.s5)
        .padding(.leading, 30)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(Palette.window)
        .task(id: editor.selected) { await editor.load(projects: projects) }
        .onChange(of: model.projects.map(\.id)) { if editor.selected == nil { editor.selected = projects.first?.id } }
        .onAppear {
            editor.onRemoved = { [editor] id in
                let rest = projects.filter { $0.id != id }
                removed.insert(id)
                added.removeAll { $0.id == id }
                editor.selected = rest.first?.id
            }
        }
        .sheet(isPresented: $addingProject) {
            NewProjectSheet { p in
                added.append(ProjectSummary(id: p.id, name: p.name))
                editor.selected = p.id
            }
        }
        .alert(Text(verbatim: editor.pending?.title ?? ""), isPresented: Binding(get: { editor.pending != nil }, set: { if !$0 { editor.pending = nil } }),
               presenting: editor.pending) { p in
            Button(role: .cancel) {} label: { Text("Cancel", comment: "Button") }
            Button(p.button) { p.resend() }
        } message: { p in
            Text(verbatim: p.message)
        }
    }

    // MARK: The list

    private func projectRow(_ p: ProjectSummary) -> some View {
        let selected = editor.selected == p.id
        return Text(verbatim: p.name.isEmpty ? p.id : p.name)
            .foregroundStyle(Palette.ink)
            .lineLimit(1)
            .padding(.horizontal, Space.s2)
            .frame(maxWidth: .infinity, minHeight: Layout.row1Regular, alignment: .leading)
            .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(Rectangle())
            .onTapGesture {
                editor.selected = p.id
                listFocused = true
            }
            .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// Keyboard selection and the add and remove controls share one project
    /// list.
    private var projectList: some View {
        VStack(spacing: 0) {
            ScrollView {
                LazyVStack(spacing: 0) {
                    // The person's layout from the sidebar: the ungrouped
                    // first, then each group under its name in `dim`. No
                    // drag here.
                    let layout = SidebarLayout(projects: projects)
                    ForEach(layout.ungrouped, id: \.id) { p in projectRow(p) }
                    ForEach(layout.groups, id: \.name) { g in
                        Text(verbatim: g.name)
                            .font(.style(.section)).foregroundStyle(Palette.dim)
                            .lineLimit(1)
                            .padding(.horizontal, Space.s2).padding(.top, Space.s2).padding(.bottom, Space.s1)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .accessibilityAddTraits(.isHeader)
                        ForEach(g.projects, id: \.id) { p in projectRow(p) }
                    }
                }
                .padding(Space.s1)
            }
            .focusable()
            .focused($listFocused)
            .onKeyPress(keys: [.upArrow, .downArrow]) { press in
                if let id = Self.step(press.key == .upArrow ? -1 : 1, from: editor.selected, in: SidebarLayout(projects: projects).ordered.map(\.id)) { editor.selected = id }
                return .handled
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Projects", comment: "Settings › Projects: the list"))
            Divider()
            HStack(spacing: 0) {
                Button { addingProject = true } label: {
                    Image(systemName: "plus").frame(width: 22, height: 20).contentShape(Rectangle())
                }
                .help(Text("Add Project…", comment: "Settings › Projects"))
                .accessibilityLabel(Text("Add Project…", comment: "Settings › Projects"))
                Button { removeSelected() } label: {
                    Image(systemName: "minus").frame(width: 22, height: 20).contentShape(Rectangle())
                }
                .disabled(editor.selected == nil || editor.config?.id != editor.selected)
                .help(Text("Remove Project…", comment: "Settings › Projects: the − under the list"))
                .accessibilityLabel(Text("Remove Project…", comment: "Settings › Projects: the − under the list"))
                Spacer()
            }
            .buttonStyle(.borderless)
            .font(.system(size: 11, weight: .medium))
            .padding(.horizontal, 4)
            .frame(height: 24)
        }
        .frame(width: 184)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Palette.sidebar, in: RoundedRectangle(cornerRadius: Radius.row))
        .clipShape(RoundedRectangle(cornerRadius: Radius.row))
        .padding(.bottom, Space.s6)
    }

    /// ↑↓: the next project up or down, stopping at the ends; from none (or
    /// a project that is gone), the first or the last.
    static func step(_ delta: Int, from selected: String?, in ids: [String]) -> String? {
        guard !ids.isEmpty else { return nil }
        guard let selected, let i = ids.firstIndex(of: selected) else { return delta > 0 ? ids.first : ids.last }
        return ids[min(max(i + delta, 0), ids.count - 1)]
    }

    private func removeSelected() {
        guard let id = editor.selected, let p = projects.first(where: { $0.id == id }) else { return }
        editor.confirmRemoveProject(id, name: p.name)
    }

    // MARK: The form

    private func form(_ c: ProjectConfig) -> some View {
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 10) {
            GridRow {
                FormLabel(LocalizedStringResource("Name", comment: "Settings › Projects"))
                CommitField(LocalizedStringResource("Name", comment: "Settings › Projects"), value: c.name) { v in
                    editor.update("name", c.id) { $0.name = v }
                }
                .frame(width: 220)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Repos", comment: "Settings › Projects"))
                repos(c)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Branching", comment: "Settings › Projects: where new workspaces work"))
                BranchingPicker(value: c.branching, noGit: c.noGit) { editor.setBranching($0, c.id) }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Agent", comment: "Settings › Projects"))
                agent(c)
            }
            GridRow {
                FormLabel(LocalizedStringResource("New workspaces start in", comment: "Settings › Projects: the project's default stop"))
                stopMenu(c)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Approvals", comment: "Settings › Projects"))
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Toggle(isOn: Binding(get: { c.approvals == "ask" }, set: { on in editor.update("approvals", c.id) { $0.approvals = on ? "ask" : "" } })) {
                        Text("Ask before tools run", comment: "Settings › Projects")
                    }
                    .fixedSize()
                    if c.approvals == "ask" {
                        Text("– modes that never ask are not offered as default", comment: "Settings › Projects")
                            .modifier(FormHint())
                    }
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("copy_files", comment: "Settings › Projects: the config key, not translated"))
                CommitField(LocalizedStringResource("copy_files", comment: "Settings › Projects: the config key, not translated"),
                            value: c.copyFiles.joined(separator: ", "), mono: true, prompt: "–") { v in
                    let files = v.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                    editor.update("copy_files", c.id) { $0.copyFiles = files }
                }
                .frame(width: 300)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Scripts", comment: "Settings › Projects"))
                scripts(c)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Commits", comment: "Settings › Projects"))
                CommitTrailerToggle(isOn: Binding(get: { c.commitTrailer }, set: { v in editor.update("commit_trailer", c.id) { $0.commitTrailer = v } }))
            }
            GridRow {
                FormLabel(LocalizedStringResource("sulky tools", comment: "Settings › Projects: sulky's MCP server for sessions"))
                sulkyTools(c)
            }
            GridRow {
                FormLabel(LocalizedStringResource("Notifications", comment: "Settings › Projects"))
                Toggle(isOn: Binding(get: { c.notify }, set: { v in editor.update("notify", c.id) { $0.notify = v } })) {
                    Text("Notify for this project", comment: "Settings › Projects")
                }
            }
            GridRow {
                FormLabel(LocalizedStringResource("Clean up", comment: "Settings › Projects: archives landed workspaces by itself"))
                CleanUpPicker(value: c.archiveLanded) { editor.setArchiveLanded($0, c.id) }
            }
            if !c.mcp.isEmpty {
                GridRow {
                    FormLabel(LocalizedStringResource("MCP servers", comment: "Settings › Projects"))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(mcpLine(c.mcp))
                        Text("values stay in config.toml and are never shown", comment: "Settings › Projects: MCP servers")
                            .font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
            }
            if !editor.findings.isEmpty {
                GridRow {
                    FormLabel(LocalizedStringResource("Instructions", comment: "Settings › Projects"))
                    instructions
                }
            }
            GridRow {
                Color.clear.frame(width: 1, height: 1).gridCellUnsizedAxes([.horizontal, .vertical])
                VStack(alignment: .leading, spacing: Space.s2) {
                    Text(footer(c)).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                    RefusalList(refusals: editor.refusals)
                }
            }
        }
        .toggleStyle(.checkbox)
    }

    /// Sulky's own MCP server for sessions (`sulky_tools`) and what its
    /// pull_request tool does (`agent_prs`).
    private func sulkyTools(_ c: ProjectConfig) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Toggle(isOn: Binding(get: { c.sulkyTools }, set: { v in editor.setSulkyTools(v, c.id) })) {
                    Text("Give agents sulky's tools", comment: "Settings › Projects")
                }
                .fixedSize()
                Text("commit, pull_request, pr_status · never in your own checkout", comment: "Settings › Projects: sulky's tools; the tool names are not translated")
                    .modifier(FormHint())
            }
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text("Agent pull requests", comment: "Settings › Projects")
                    .fixedSize()
                Picker(selection: Binding(get: { c.agentPrs.isEmpty ? "propose" : c.agentPrs }, set: { v in editor.setAgentPRs(v, c.id) })) {
                    ForEach(ProjectEditor.agentPRChoices, id: \.value) { choice in Text(choice.title).tag(choice.value) }
                } label: { Text("Agent pull requests", comment: "Settings › Projects") }
                    .labelsHidden()
                    .fixedSize()
                Text("into the inbox for you to open · Open pushes and opens at once", comment: "Settings › Projects: what Propose and Open do")
                    .modifier(FormHint())
            }
            .disabled(!c.sulkyTools)
            agentWorkspaces(c)
                .disabled(!c.sulkyTools)
        }
    }

    /// What sulky's start_workspace tool does
    /// (`agent_workspaces`); in a project that asks whose agent runs MCP
    /// tools without asking, Start proposes and says so.
    private func agentWorkspaces(_ c: ProjectConfig) -> some View {
        let opencode = editor.startProposes(c, harnesses: model.harnesses)
        return VStack(alignment: .leading, spacing: Space.s1) {
            HStack(spacing: 6) {
                Text("Agent workspaces", comment: "Settings › Projects")
                Picker(selection: Binding(get: { c.agentWorkspaces.isEmpty ? AgentWorkspaces.propose : c.agentWorkspaces },
                                          set: { v in editor.setAgentWorkspaces(v, c.id) })) {
                    ForEach(ProjectEditor.agentWorkspaceChoices, id: \.value) { choice in
                        if choice.value == AgentWorkspaces.start, let opencode {
                            Text("Start (\(opencode) proposes)", comment: "Settings › Projects: Start acts as Propose for a harness that runs MCP tools without asking").tag(choice.value)
                        } else {
                            Text(choice.title).tag(choice.value)
                        }
                    }
                } label: { Text("Agent workspaces", comment: "Settings › Projects") }
                    .labelsHidden()
                    .fixedSize()
                    .accessibilityIdentifier("settings.agentWorkspaces")
                Text("Max active", comment: "Settings › Projects: maximum simultaneous workspaces started by one agent")
                    .foregroundStyle(Palette.dim)
                    .fixedSize()
                CommitField(LocalizedStringResource("Max active", comment: "Settings › Projects: maximum simultaneous workspaces started by one agent"),
                            value: String(c.maxAgentWorkspaces), mono: true) {
                    editor.setMaxAgentWorkspaces($0, c.id)
                }
                .id(c.id)
                .frame(width: 56)
                .accessibilityIdentifier("settings.maxAgentWorkspaces")
                .help(Text("Maximum active workspaces started by an agent. 0 allows any number. Clear the field to restore the default of 3.",
                           comment: "Settings › Projects: agent workspace limit tooltip"))
            }
            Text("An agent may start workspaces with another agent and model and prompt them. Propose waits in your inbox for Start; Start starts them at once; Off gives agents no workspace tools. A started workspace cannot start more.",
                 comment: "Settings › Projects: what Agent workspaces does")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 520, alignment: .leading)
            if let opencode {
                Text("\(opencode) runs sulky's tools without asking, so with Start its workspaces still wait for you.", comment: "Settings › Projects: Start acts as Propose in a project that asks")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: 520, alignment: .leading)
            }
        }
    }

    private func repos(_ c: ProjectConfig) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s5, verticalSpacing: 6) {
                ForEach(c.repos, id: \.name) { r in
                    GridRow {
                        Text(verbatim: r.name)
                        Text(verbatim: (r.path as NSString).abbreviatingWithTildeInPath)
                            .font(.style(.code)).lineLimit(1).truncationMode(.middle)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(verbatim: editor.branch(r)).font(.style(.meta)).foregroundStyle(Palette.dim).gridColumnAlignment(.trailing)
                        Button { editor.confirmRemoveRepo(r.name, from: c) } label: { Image(systemName: "minus").font(.system(size: 10, weight: .semibold)).frame(width: 10, height: 14) }
                            .disabled(c.repos.count < 2)
                            .help(Text("Remove \(r.name) from the project", comment: "Settings › Projects: the − of a repo"))
                            .accessibilityLabel(Text("Remove \(r.name) from the project", comment: "Settings › Projects: the − of a repo"))
                    }
                }
            }
            if model.settings.useExternalDaemon {
                // The daemon's host holds the folders: typed, not picked here.
                TypedPathField { editor.addRepo(path: $0) }.frame(width: 360)
            } else {
                Button { addRepo() } label: { Text("Add Repo…", comment: "Settings › Projects") }
            }
        }
    }

    /// Harness, model, mode and effort as pop-up buttons (`Picker(.menu)`,
    /// ⌃⌄): the button names the current value, the menu checks it. Values
    /// come from what the agent offers; an empty value removes the key (the
    /// agent's default).
    /// Harness, model, mode and effort: one line where the tab's width
    /// holds them, else two, so a long mode name never pushes
    /// the row past the window.
    private func agent(_ c: ProjectConfig) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: Space.s2) {
                harnessAndModel(c)
                modeAndEffort(c)
            }
            VStack(alignment: .leading, spacing: Space.s2) {
                HStack(spacing: Space.s2) { harnessAndModel(c) }
                HStack(spacing: Space.s2) { modeAndEffort(c) }
            }
        }
    }

    @ViewBuilder private func harnessAndModel(_ c: ProjectConfig) -> some View {
        popUp(LocalizedStringResource("Harness", comment: "Settings › Projects"), c.harness) { h in
            editor.update("harness", c.id) { $0.harness = h }
        } items: {
            ForEach(editor.harnessNames(c), id: \.self) { h in
                Text(verbatim: harnessName(h)).tag(h)
            }
        }
        popUp(LocalizedStringResource("Model", comment: "Settings › Projects"), c.model) { v in
            editor.update("model", c.id) { $0.model = v }
        } items: {
            Text("default model", comment: "Settings › Projects: no model key, the agent's own default").tag("")
            ForEach(editor.values(OptionKind.model, c.model), id: \.value) { v in
                Text(verbatim: name(v)).tag(v.value)
            }
        }
    }

    @ViewBuilder private func modeAndEffort(_ c: ProjectConfig) -> some View {
        modeMenu(c)
        popUp(LocalizedStringResource("Effort", comment: "Settings › Projects"), c.effort) { v in
            editor.update("effort", c.id) { $0.effort = v }
        } items: {
            Text("default effort", comment: "Settings › Projects: no effort key, the agent's own default").tag("")
            ForEach(editor.values(OptionKind.effort, c.effort), id: \.value) { v in
                Text("effort \(name(v))", comment: "Settings › Projects: an effort level, e.g. “effort high”").tag(v.value)
            }
        }
    }

    /// In a project that asks, modes that never ask are listed apart under
    /// “Never ask” and cannot be chosen as the default. A header, not a
    /// suffix per row: the pop-up is as wide as its widest row, so a suffix
    /// widened it, and the Agent row with it, as soon as asking was on.
    private func modeMenu(_ c: ProjectConfig) -> some View {
        let all = editor.values(OptionKind.mode, c.mode)
        let never = all.filter(editor.neverAsks)
        return popUp(LocalizedStringResource("Mode", comment: "Settings › Projects"), c.mode) { v in
            guard !never.contains(where: { $0.value == v }) else { return }
            editor.update("mode", c.id) { $0.mode = v }
        } items: {
            Text("default mode", comment: "Settings › Projects: no mode key, the agent's own default").tag("")
            ForEach(all.filter { !editor.neverAsks($0) }, id: \.value) { v in
                Text(verbatim: name(v)).tag(v.value)
            }
            if !never.isEmpty {
                Section {
                    ForEach(never, id: \.value) { v in
                        Text(verbatim: name(v))
                            .tag(v.value)
                            .disabled(v.value != c.mode)
                    }
                } header: {
                    Text("Never ask", comment: "Settings › Projects: menu header over the modes a project that asks does not offer as its default")
                }
            }
        }
    }

    /// The stop new sessions start in (`default_stop`): one of
    /// the ring's four or the harness's own mode. In a project that asks,
    /// Edits and Auto are not offered as the default (the daemon refuses
    /// them); a session can still be switched to them, with your yes.
    private func stopMenu(_ c: ProjectConfig) -> some View {
        let asks = ProjectEditor.asks(c)
        return HStack(alignment: .firstTextBaseline, spacing: 6) {
            popUp(LocalizedStringResource("New workspaces start in", comment: "Settings › Projects: the project's default stop"), c.defaultStop) { v in
                editor.setDefaultStop(v, c.id)
            } items: {
                Text("the mode setting", comment: "Settings › Projects: no default stop, the Mode pop-up decides").tag("")
                Divider()
                ForEach(StopRing.order, id: \.self) { id in
                    if asks, ProjectEditor.asksLess(id) {
                        Text("\(StopRing.word(id)) – asks first", comment: "Settings › Projects: a stop a project that asks does not start in")
                            .tag(id)
                            .disabled(id != c.defaultStop)
                    } else {
                        Text(verbatim: StopRing.word(id)).tag(id)
                    }
                }
            }
            if !c.defaultStop.isEmpty {
                Text("– new agents start in it instead of Mode", comment: "Settings › Projects: beside the default stop; the project's mode key is then ignored")
                    .modifier(FormHint())
            }
        }
    }

    /// A pop-up button over fixed values; choosing the current one writes
    /// nothing.
    private func popUp<Items: View>(_ what: LocalizedStringResource, _ value: String, _ choose: @escaping (String) -> Void,
                                    @ViewBuilder items: () -> Items) -> some View {
        Picker(selection: Binding(get: { value }, set: { v in if v != value { choose(v) } })) {
            items()
        } label: {
            Text(what)
        }
        .pickerStyle(.menu)
        .labelsHidden()
        .fixedSize()
    }

    private func scripts(_ c: ProjectConfig) -> some View {
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 6) {
            GridRow {
                Text("setup", comment: "Settings › Projects: the setup script").foregroundStyle(Palette.dim)
                CommitField(LocalizedStringResource("setup", comment: "Settings › Projects: the setup script"), value: c.setup, mono: true, prompt: "–") { v in
                    editor.update("setup", c.id) { $0.setup = v }
                }
            }
            GridRow {
                Text("run", comment: "Settings › Projects: the run script").foregroundStyle(Palette.dim)
                CommitField(LocalizedStringResource("run", comment: "Settings › Projects: the run script"), value: c.run, mono: true, prompt: "–") { v in
                    editor.update("run", c.id) { $0.run = v }
                }
            }
            GridRow {
                Text("teardown", comment: "Settings › Projects: the teardown script").foregroundStyle(Palette.dim)
                CommitField(LocalizedStringResource("teardown", comment: "Settings › Projects: the teardown script"), value: c.teardown, mono: true, prompt: "–") { v in
                    editor.update("teardown", c.id) { $0.teardown = v }
                }
            }
        }
        .frame(width: 320)
    }

    /// “github stdio · env GITHUB_TOKEN · docs http · header Authorization”:
    /// names of env variables and headers, never their values.
    private func mcpLine(_ servers: [MCPInfo]) -> AttributedString {
        var out = AttributedString()
        for (i, m) in servers.enumerated() {
            if i > 0 { out += AttributedString(" · ") }
            var name = AttributedString(m.name)
            name.font = .style(.code)
            out += name
            var meta = " " + (m.type.isEmpty ? "stdio" : m.type)
            if !m.envKeys.isEmpty { meta += " · env " + m.envKeys.joined(separator: ", ") }
            if !m.headerKeys.isEmpty { meta += " · header " + m.headerKeys.joined(separator: ", ") }
            var rest = AttributedString(meta)
            rest.font = .style(.meta)
            rest.foregroundColor = Palette.dim
            out += rest
        }
        return out
    }

    private var instructions: some View {
        let ok = editor.findings.filter { $0.level == CheckStatus.ok }.map(\.repo)
        let other = editor.findings.filter { $0.level != CheckStatus.ok }
        return VStack(alignment: .leading, spacing: 4) {
            if !ok.isEmpty {
                HStack(spacing: Space.s2) {
                    Dot(color: Palette.ok)
                    Text("AGENTS.md in \(ok.formatted(.list(type: .and)))", comment: "Settings › Projects: the repos whose instructions are in AGENTS.md")
                }
            }
            ForEach(other, id: \.repo) { f in
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    Dot(color: f.level == CheckStatus.warn ? Palette.yellow : Palette.faint)
                    Text(verbatim: "\(f.repo): \(f.message)").fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func footer(_ c: ProjectConfig) -> String {
        let saved = String(localized: "Saved to config.toml as you change it; comments stay.", comment: "Settings › Projects: foot")
        let note = c.note.isEmpty ? String(localized: "Running agents keep their settings.", comment: "Settings › Projects: foot") : c.note
        return saved + " " + note
    }

    private func name(_ v: OptionValue) -> String { v.name.isEmpty ? v.value : v.name }

    private func addRepo() {
        guard editor.config != nil else { return }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = String(localized: "Add Repo", comment: "Settings › Projects: the open panel's button")
        guard panel.runModal() == .OK, let url = panel.url else { return }
        editor.addRepo(path: url.path)
    }

}

/// Branching: a pop-up of new, pick and direct; a project
/// without git always works directly, so it shows that and stays fixed.
struct BranchingPicker: View {
    let value: String
    let noGit: Bool
    let set: (String) -> Void

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Picker(selection: Binding(get: { noGit ? "direct" : (value.isEmpty ? "new" : value) }, set: { set($0) })) {
                ForEach(ProjectEditor.branchingChoices, id: \.value) { choice in Text(choice.title).tag(choice.value) }
            } label: { Text("Branching", comment: "Settings › Projects: where new workspaces work") }
                .labelsHidden()
                .fixedSize()
                .disabled(noGit)
                .accessibilityIdentifier("project.branching")
            Text(noGit ? String(localized: "– no git here, so every workspace works in the folder", comment: "Settings › Projects: branching without git")
                 : String(localized: "– where new workspaces work · the place chip changes it per workspace", comment: "Settings › Projects: what branching does"))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                // Not fixedSize(vertical:): a Grid measures such a Text at a
                // narrow width and keeps the tall row (a gap above it).
                .lineLimit(3)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

/// Clean up: `archive_landed` as a pop-up. A custom age set in
/// config.toml (`36h`) shows verbatim as one more choice rather than
/// being rewritten.
struct CleanUpPicker: View {
    let value: String
    let set: (String) -> Void

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Picker(selection: Binding(get: { CleanUp.current(value) }, set: { set($0) })) {
                ForEach(CleanUp.values, id: \.self) { v in Text(ProjectEditor.cleanUpTitle(v)).tag(v) }
                if let custom = CleanUp.custom(value) { Text(verbatim: custom).tag(custom) }
            } label: { Text("Clean up", comment: "Settings › Projects: archives landed workspaces by itself") }
                .labelsHidden()
                .fixedSize()
                .accessibilityIdentifier("project.cleanUp")
            Text("– archives landed workspaces with no changes; stops waiting agents", comment: "Settings › Projects: what Clean up does")
                .modifier(FormHint())
        }
    }
}

/// “Note agents in commits” (`commit_trailer`): the default of
/// the commit sheet's switch.
struct CommitTrailerToggle: View {
    @Binding var isOn: Bool

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Toggle(isOn: $isOn) { Text("Note agents in commits", comment: "Settings › Projects, New Project, commit sheet: commit_trailer") }
                .fixedSize()
                .accessibilityIdentifier("project.commitTrailer")
            Text("– an Assisted-by line per agent, visible in the commit message", comment: "Settings › Projects: what commit_trailer does")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                // Not fixedSize(vertical:): a Grid measures such a Text at a
                // narrow width and keeps the tall row (a gap above it).
                .lineLimit(3)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

/// A hint beside a control in a settings form: small, dim, and wrapping
/// instead of widening the form's column. Not fixedSize(vertical:): a Grid
/// measures such a Text at a narrow width and keeps the tall row.
struct FormHint: ViewModifier {
    func body(content: Content) -> some View {
        content
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .lineLimit(3)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}
