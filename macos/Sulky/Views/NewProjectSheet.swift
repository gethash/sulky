import AppKit
import SulkyKit
import SwiftUI

/// New Project… (⇧⌘N, the sidebar's Projects +, the Board's
/// dashed column, Settings › Projects, ⌘N with no project yet): a name,
/// the repos and the agent the project starts sessions with, its stop on
/// the ring (Plan · Ask · Edits · Auto) or one of the harness's modes.
/// The repos are folders the daemon sees (Add Folder… with a daemon on this
/// Mac, a path that completes from the host with one elsewhere; boards 506
/// and 522) or a repository the daemon clones from a URL. Every folder is
/// read by the daemon (`project.inspect_path`), never from this Mac's files.
/// `project.add`, then `project.check` for the result line. The daemon
/// checks the name; its refusal shows in place.
struct NewProjectSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    var added: (Project) -> Void = { _ in }

    /// Where the repos come from.
    enum Source: Hashable { case folder, clone }

    @State private var name = ""
    /// The name the sheet took from a folder or a URL, until it is edited.
    @State private var autoName = ""
    /// Repo folders as the daemon resolved them (absolute, on its machine).
    @State private var folders: [String] = []
    /// What the daemon said about each folder.
    @State private var facts: [String: RepoFacts] = [:]
    @State private var source: Source = .folder
    @State private var clone = ProjectCloneModel()
    @State private var choice = StartChoice(harness: "claude")
    @State private var refusal: String?
    @State private var busy = false
    /// Esc while a clone runs asks first.
    @State private var askCancelClone = false
    /// `branching` and `commit_trailer`; both keys stay out
    /// of config.toml at their defaults.
    @State private var branching = "new"
    @State private var trailer = true
    /// The gallery stages the path field.
    private var stagedPath: (text: String, completion: PathCompletion, note: String?)?

    init(added: @escaping (Project) -> Void = { _ in }) {
        self.added = added
    }

    /// The sheet with given data (the gallery).
    init(staged name: String, folders: [String], choice: StartChoice, facts: [String: RepoFacts], branching: String = "new", trailer: Bool = true,
         source: Source = .folder, clone: ProjectCloneModel? = nil, path: (text: String, completion: PathCompletion, note: String?)? = nil) {
        stagedPath = path
        _branching = State(initialValue: branching)
        _trailer = State(initialValue: trailer)
        _name = State(initialValue: name)
        _folders = State(initialValue: folders)
        _facts = State(initialValue: facts)
        _choice = State(initialValue: choice)
        _source = State(initialValue: source)
        _clone = State(initialValue: clone ?? ProjectCloneModel())
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Text("New Project", comment: "Sheet title").font(.style(.title))
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s3, verticalSpacing: 14) {
                GridRow {
                    FormLabel(LocalizedStringResource("Name", comment: "New Project"))
                    TextField(text: $name, prompt: Text(verbatim: "shop")) { Text("Name", comment: "New Project") }
                        .labelsHidden()
                        .textFieldStyle(.roundedBorder)
                        .accessibilityIdentifier("newProject.name")
                }
                GridRow {
                    FormLabel(LocalizedStringResource("ID", comment: "New Project: the project's id"))
                    idLine
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Repos", comment: "New Project"))
                    repos
                }
                if source == .folder {
                    GridRow {
                        FormLabel(LocalizedStringResource("Branching", comment: "Settings › Projects: where new workspaces work"))
                        BranchingPicker(value: branching, noGit: noGit) { branching = $0 }
                    }
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Commits", comment: "Settings › Projects"))
                    CommitTrailerToggle(isOn: $trailer).toggleStyle(.checkbox)
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Agent", comment: "New Project"))
                    VStack(alignment: .leading, spacing: 6) {
                        StartPickers(choice: $choice, harnesses: model.harnesses, options: model.harnessOptions[choice.harness], controlSize: .regular, twoRows: true)
                        StartAuth(harness: model.harnesses.first { $0.name == choice.harness }).font(.style(.meta))
                    }
                }
            }
            Text("Approvals, scripts and copy_files can be set in Settings › Projects once the project exists. sulky writes it to config.toml; comments in the file stay.",
                 comment: "New Project: the foot")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            if let refusal { RefusalList(refusals: ["": refusal]) }
            buttons
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 600)
        // The sheet takes its height at this width: measured without it,
        // the wrapping hints count one line and are cut short.
        .fixedSize(horizontal: false, vertical: true)
        .task(id: choice.harness) {
            guard !AppRuntime.isTesting, model.harnessOptions[choice.harness] == nil else { return }
            await model.loadOptions(harness: choice.harness)
        }
        .task {
            // Where a clone lands without a target: the daemon's `clone_dir`.
            guard !AppRuntime.isTesting, let c = try? await model.client.call(SulkyMethods.configDaemon), !c.cloneDir.isEmpty else { return }
            clone.form.cloneDir = c.cloneDir
        }
        .onChange(of: clone.form.url) { _, _ in nameFromURL() }
        .onChange(of: clone.flow.phase) { _, phase in cloneEnded(phase) }
        // A clone whose end event was lost (the connection dropped) shows as the board's new project.
        .onChange(of: model.projects.map(\.id)) { _, ids in clone.boardChanged(ids) }
        .confirmationDialog(Text("Cancel the clone?", comment: "New Project: Esc while a clone runs"), isPresented: $askCancelClone) {
            Button(role: .destructive) { clone.cancel(app: model) } label: { Text("Cancel Clone", comment: "New Project: stop the running clone") }
            Button(role: .cancel) {} label: { Text("Keep Cloning", comment: "New Project: leave the clone running") }
        } message: {
            Text("git stops and what it wrote is removed.", comment: "New Project: what Cancel Clone does")
        }
    }

    /// No folder is a git repository, as the daemon found: the project works
    /// directly. Unknown until each folder has been read.
    private var noGit: Bool {
        guard !folders.isEmpty else { return false }
        return folders.allSatisfy { facts[$0]?.label == .noGit }
    }

    /// The id: the name in lower case, spaces and dots as one “-”, only
    /// what a ref and a config.toml key carry (`ProjectID`).
    private var id: String { ProjectID.derive(from: name) }

    private var idLine: Text {
        let shown = id.isEmpty ? "–" : id
        return TextRuns()
            .adding(shown, Palette.ink)
            .adding(" " + String(localized: "– in refs like \(shown)/checkout-v2, fixed once added", comment: "New Project: what the id is for"), Palette.dim)
            .text
    }

    // MARK: Repos

    private var repos: some View {
        VStack(alignment: .leading, spacing: 10) {
            Picker(selection: $source) {
                Text("Choose folder", comment: "New Project: the repos come from a folder").tag(Source.folder)
                Text("Clone from URL", comment: "New Project: the repos come from a clone").tag(Source.clone)
            } label: {
                Text("Repos", comment: "New Project")
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            .disabled(clone.flow.isBusy)
            .accessibilityIdentifier("newProject.source")
            switch source {
            case .folder: folderRepos
            case .clone: cloneRepos
            }
        }
    }

    private var folderRepos: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !folders.isEmpty {
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s3, verticalSpacing: 6) {
                    ForEach(folders, id: \.self) { path in
                        let folder = (path as NSString).lastPathComponent
                        GridRow {
                            Image(systemName: "folder").foregroundStyle(Palette.dim)
                            Text(verbatim: folder)
                            Text(verbatim: model.pathDisplay(root: "").short(path))
                                .font(.style(.code)).lineLimit(1).truncationMode(.middle)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Text(verbatim: facts[path].map { Self.rowLabel($0.label) } ?? "").font(.style(.meta)).foregroundStyle(Palette.dim).gridColumnAlignment(.trailing)
                            Button { folders.removeAll { $0 == path } } label: {
                                Image(systemName: "minus").font(.system(size: 10, weight: .semibold)).frame(width: 10, height: 14)
                            }
                            .help(Text("Remove \(folder)", comment: "New Project: the − of a folder"))
                            .accessibilityLabel(Text("Remove \(folder)", comment: "New Project: the − of a folder"))
                        }
                    }
                }
            }
            if let stagedPath {
                TypedPathField(staged: stagedPath.text, completion: stagedPath.completion, note: stagedPath.note)
            } else if !model.filesAreLocal {
                // The repos live on the daemon's host: typed there, completed from it.
                TypedPathField(checked: { await addFolder($0) })
            } else {
                Button { choose() } label: { Text("Add Folder…", comment: "New Project") }
            }
        }
    }

    /// “git · main”, “git · no commits yet”, “no git – referenced”: the
    /// daemon's look at the folder.
    static func rowLabel(_ label: RepoLabel) -> String {
        switch label {
        case .noGit: String(localized: "no git – referenced", comment: "New Project: a folder that is no git repository")
        default: TypedPathField.labelText(label)
        }
    }

    private func choose() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = true
        panel.prompt = String(localized: "Add", comment: "New Project: the open panel's button")
        guard panel.runModal() == .OK else { return }
        let picked = panel.urls.map(\.path)
        Task {
            for path in picked where !folders.contains(path) {
                if let problem = await addFolder(path) { model.show(ok: false, problem) }
            }
        }
    }

    /// Asks the daemon about the folder and adds it with what it found.
    /// The refusal in words, nil when it is added.
    private func addFolder(_ path: String) async -> String? {
        guard let found = await model.inspect(path: path) else {
            return String(localized: "Could not look at \(path)", comment: "New Project: the daemon did not answer for a folder; the path")
        }
        if let problem = found.problem { return Self.problemText(problem, path: path, host: model.remoteHost) }
        if !folders.contains(found.path) {
            folders.append(found.path)
            facts[found.path] = found
        }
        if name.isEmpty || name == autoName, let first = folders.first {
            name = (first as NSString).lastPathComponent
            autoName = name
        }
        return nil
    }

    static func problemText(_ problem: RepoFacts.Problem, path: String, host: String?) -> String {
        switch problem {
        case .missing:
            host.map { String(localized: "\(path) does not exist on \($0)", comment: "New Project: a typed folder the daemon's machine does not have; the path, the machine") }
                ?? String(localized: "\(path) does not exist", comment: "New Project: a typed folder that does not exist; the path")
        case .notAFolder:
            String(localized: "\(path) is not a folder", comment: "New Project: a typed path that is a file; the path")
        case .refused(let why):
            why
        }
    }

    // MARK: Clone from URL

    private var cloneRepos: some View {
        let flow = clone.flow
        return VStack(alignment: .leading, spacing: 10) {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s3, verticalSpacing: 10) {
                GridRow {
                    FormLabel(LocalizedStringResource("URL", comment: "New Project: the repository's address"))
                    TextField(text: $clone.form.url, prompt: Text(verbatim: "git@github.com:gethash/sulky.git")) { Text("URL", comment: "New Project: the repository's address") }
                        .labelsHidden()
                        .textFieldStyle(.roundedBorder)
                        .font(.style(.code))
                        .accessibilityIdentifier("newProject.cloneURL")
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Into", comment: "New Project: the folder a clone is written to"))
                    HStack(spacing: Space.s3) {
                        TextField(text: $clone.form.into, prompt: Text(verbatim: "~/src/shop-web")) { Text("Into", comment: "New Project: the folder a clone is written to") }
                            .labelsHidden()
                            .textFieldStyle(.roundedBorder)
                            .font(.style(.code))
                            .accessibilityIdentifier("newProject.cloneInto")
                        Text("default: \(model.hostWord)'s \(clone.form.cloneDir)", comment: "New Project: where a clone lands without a target; the machine, the folder")
                            .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                    }
                }
            }
            .disabled(flow.isBusy)
            cloneStatus(flow)
        }
    }

    @ViewBuilder
    private func cloneStatus(_ flow: CloneFlow) -> some View {
        switch flow.phase {
        case .idle:
            Text(cloneNote).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        case .starting, .running, .cancelling:
            cloneProgress(flow)
        case .failed(let failure):
            cloneFailure(failure)
        case .cancelled, .done:
            EmptyView()
        }
    }

    private var cloneNote: String {
        model.remoteHost.map { String(localized: "\($0) clones it with its own git credentials and runs nothing from the repo. The project is added when the clone is done.", comment: "New Project: Clone from URL; the machine") }
            ?? String(localized: "This Mac clones it with its own git credentials and runs nothing from the repo. The project is added when the clone is done.", comment: "New Project: Clone from URL on a daemon on this Mac")
    }

    private func cloneProgress(_ flow: CloneFlow) -> some View {
        let line = flow.line()
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.s3) {
                ProgressView(value: flow.fraction).progressViewStyle(.linear).tint(Palette.ink)
                Text(verbatim: line?.percent.map { "\($0) %" } ?? "").font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                    .frame(minWidth: 36, alignment: .trailing)
            }
            Text(verbatim: line?.text ?? String(localized: "Starting…", comment: "New Project: a clone has begun, git has not reported yet"))
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.middle)
            Text("Cancel stops git and removes what it had written; the sheet stays open with your URL.", comment: "New Project: what Cancel Clone does")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityElement(children: .combine)
    }

    /// The error in place, in the host's own words, with the sheet's sentence
    /// above them.
    private func cloneFailure(_ failure: CloneFailure) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            switch failure {
            case .credentials(let lines):
                sentence(model.remoteHost.map { String(localized: "\($0)'s git credentials cannot read this repository.", comment: "New Project: a clone was refused; the machine") }
                         ?? String(localized: "This Mac's git credentials cannot read this repository.", comment: "New Project: a clone was refused, on this Mac"))
                hostLines(lines)
                Text(credentialsHint).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
            case .targetExists(let lines):
                let target = model.pathDisplay(root: "").short(clone.form.target)
                sentence(model.remoteHost.map { String(localized: "\(target) already exists on \($0) and is not empty. sulky never writes into it.", comment: "New Project: the clone's target exists; the folder, the machine") }
                         ?? String(localized: "\(target) already exists and is not empty. sulky never writes into it.", comment: "New Project: the clone's target exists on this Mac; the folder"))
                hostLines(lines)
                HStack(spacing: Space.s2) {
                    Button { startClone(into: clone.form.nextFreeTarget) } label: {
                        Text("Clone into \(CloneForm.nextFree(clone.form.target))", comment: "New Project: clone into the next free folder; the folder")
                    }
                    Button { useExistingFolder() } label: { Text("Add the existing folder instead", comment: "New Project: use the folder that is in the way") }
                }
            case .idTaken(let message):
                sentence(message)
            case .other(let lines):
                if lines.count == 1, let one = lines.first, !one.hasPrefix("fatal:"), !one.hasPrefix("error:") {
                    sentence(one)
                } else {
                    sentence(String(localized: "The clone did not work.", comment: "New Project: a clone failed; the host's own words follow"))
                    hostLines(lines)
                }
            }
        }
    }

    private var credentialsHint: String {
        model.remoteHost.map { String(localized: "The clone runs on \($0), so it needs \($0)'s key – not the one of this Mac. Add a key or a token there (Settings › Daemon › Git push, Settings › Harnesses › Accounts), then try again.", comment: "New Project: the clone was refused for credentials; the machine twice") }
            ?? String(localized: "The clone runs on this Mac with the keys git finds here. Add a key or a token (Settings › Daemon › Git push, Settings › Harnesses › Accounts), then try again.", comment: "New Project: the clone was refused for credentials on this Mac")
    }

    private func sentence(_ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: Palette.red).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 1 }
            Text(verbatim: text).fixedSize(horizontal: false, vertical: true)
        }
    }

    /// The host's lines as they came, in the code face.
    @ViewBuilder
    private func hostLines(_ lines: [String]) -> some View {
        if !lines.isEmpty {
            Text(verbatim: lines.joined(separator: "\n"))
                .font(.style(.code))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, Space.s3).padding(.vertical, Space.s2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        }
    }

    // MARK: Buttons

    private var buttons: some View {
        HStack {
            Spacer()
            if clone.flow.isBusy {
                Button { clone.cancel(app: model) } label: { Text("Cancel Clone", comment: "New Project: stop the running clone") }
                    .disabled(clone.flow.phase == .cancelling)
                    .accessibilityIdentifier("newProject.cancelClone")
                // Esc asks first, so the sheet does not close under a clone.
                Button { askCancelClone = true } label: { Text("Cancel", comment: "Button") }
                    .keyboardShortcut(.cancelAction)
                    .frame(width: 0, height: 0).opacity(0).accessibilityHidden(true)
                Button {} label: { Text("Cloning…", comment: "New Project: the button while a clone runs") }
                    .buttonStyle(.borderedProminent)
                    .disabled(true)
            } else {
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                if source == .clone {
                    Button { startClone() } label: {
                        HStack(spacing: 6) {
                            if retry {
                                Text("Try Again", comment: "New Project: the clone button after credentials were refused")
                            } else {
                                Text("Clone and Add", comment: "New Project: the button of Clone from URL")
                            }
                            Text(verbatim: "⌘↩").font(.style(.meta)).opacity(0.6)
                        }
                    }
                    .keyboardShortcut(.return, modifiers: .command)
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || id.isEmpty || !clone.form.canClone)
                    .accessibilityIdentifier("newProject.clone")
                } else {
                    Button { add() } label: {
                        HStack(spacing: 6) {
                            Text("Add Project", comment: "New Project: the button")
                            Text(verbatim: "⌘↩").font(.style(.meta)).opacity(0.6)
                        }
                    }
                    .keyboardShortcut(.return, modifiers: .command)
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || id.isEmpty || folders.isEmpty)
                    .accessibilityIdentifier("newProject.add")
                }
            }
        }
    }

    /// The credentials were refused: the button says Try Again.
    private var retry: Bool {
        if case .failed(.credentials) = clone.flow.phase { return true }
        return false
    }

    // MARK: Actions

    /// The URL names a repository: the name follows it until it is edited.
    private func nameFromURL() {
        guard name.isEmpty || name == autoName else { return }
        name = clone.form.name ?? ""
        autoName = name
    }

    private func startClone(into target: String? = nil) {
        guard !clone.flow.isBusy, !id.isEmpty else { return }
        if let target { clone.form.into = target }
        clone.reset()
        refusal = nil
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        let project = id
        let display = trimmed == project ? "" : trimmed
        Task { await clone.clone(app: model, id: project, name: display) }
    }

    /// The target exists: its folder becomes the repo instead of a clone.
    private func useExistingFolder() {
        let target = clone.form.target
        clone.reset()
        source = .folder
        Task {
            if let problem = await addFolder(target) { refusal = problem }
        }
    }

    private func cloneEnded(_ phase: CloneFlow.Phase) {
        switch phase {
        case .done(let project, let dir):
            let shown = model.pathDisplay(root: "").short(dir)
            let update = agentUpdate()
            Task {
                await model.finishClonedProject(id: project, dir: shown, update: update)
                added(Project(id: project))
                dismiss()
            }
        case .cancelled(let dir):
            model.reportCloneCancelled(dir: model.pathDisplay(root: "").short(dir))
            // The sheet stays open with the URL.
            clone.reset()
        default:
            break
        }
    }

    /// What the sheet's agent choice sets on a project the daemon added
    /// with its defaults.
    private func agentUpdate() -> ProjectUpdateParams {
        func set(_ s: String) -> String? { s.isEmpty ? nil : s }
        return ProjectUpdateParams(harness: set(choice.harness), model: set(choice.model), mode: choice.stop.isEmpty ? set(choice.mode) : nil,
                                   effort: set(choice.effort), defaultStop: set(choice.stop),
                                   commitTrailer: trailer ? nil : false, branching: branching == "new" ? nil : branching)
    }

    private func add() {
        guard !busy, !id.isEmpty, !folders.isEmpty else { return }
        busy = true
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        let params = ProjectAddParams(id: id, name: trimmed == id ? "" : trimmed, harness: choice.harness, model: choice.model, mode: choice.stop.isEmpty ? choice.mode : "",
                                      effort: choice.effort, stop: choice.stop,
                                      branching: noGit || branching == "new" ? "" : branching, commitTrailer: trailer ? nil : false,
                                      repos: folders.map { ProjectRepo(name: ($0 as NSString).lastPathComponent, path: $0) })
        Task {
            let (p, refused) = await model.addProject(params)
            busy = false
            if let refused { refusal = refused; return }
            if let p { added(p) }
            dismiss()
        }
    }
}
