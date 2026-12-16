import AppKit
import SulkyKit
import SwiftUI

/// New Project… (⇧⌘N, the sidebar's Projects +, the Board's
/// dashed column, Settings › Projects, ⌘N with no project yet): a name,
/// the repo folders (git found here, on this Mac) and the agent the
/// project starts sessions with, its stop on the ring (Plan · Ask · Edits
/// · Auto) or one of the harness's modes. `project.add`, then `project.check` for
/// the result line. The daemon checks the name; its refusal shows in place.
struct NewProjectSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    var added: (Project) -> Void = { _ in }
    @State private var name = ""
    /// Repo folders as paths: picked here, or typed for an external daemon
    /// (“~/code/web” stays as typed; the daemon expands it).
    @State private var folders: [String] = []
    @State private var choice = StartChoice(harness: "claude")
    @State private var refusal: String?
    @State private var busy = false
    /// `branching` and `commit_trailer`; both keys stay out of
    /// config.toml at their defaults.
    @State private var branching = "new"
    @State private var trailer = true
    /// Git as found per folder; the gallery stages it.
    private var labels: [String: String] = [:]

    init(added: @escaping (Project) -> Void = { _ in }) {
        self.added = added
    }

    /// The sheet with given data (the gallery).
    init(staged name: String, folders: [String], choice: StartChoice, labels: [String: String], branching: String = "new", trailer: Bool = true) {
        self.labels = labels
        _branching = State(initialValue: branching)
        _trailer = State(initialValue: trailer)
        _name = State(initialValue: name)
        _folders = State(initialValue: folders)
        _choice = State(initialValue: choice)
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
                GridRow {
                    FormLabel(LocalizedStringResource("Branching", comment: "Settings › Projects: where new workspaces work"))
                    BranchingPicker(value: branching, noGit: noGit) { branching = $0 }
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
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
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
    }

    /// No folder has git (as found on this Mac): the project works
    /// directly. Unknown with an external daemon, whose host has the folders.
    private var noGit: Bool {
        guard !folders.isEmpty, !model.settings.useExternalDaemon else { return false }
        return folders.allSatisfy { path in
            labels[path].map { $0.hasPrefix("no git") } ?? (Self.gitBranch(URL(filePath: path)) == nil)
        }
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

    private var repos: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !folders.isEmpty {
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s3, verticalSpacing: 6) {
                    ForEach(folders, id: \.self) { path in
                        let folder = (path as NSString).lastPathComponent
                        GridRow {
                            Image(systemName: "folder").foregroundStyle(Palette.dim)
                            Text(verbatim: folder)
                            Text(verbatim: (path as NSString).abbreviatingWithTildeInPath)
                                .font(.style(.code)).lineLimit(1).truncationMode(.middle)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Text(verbatim: labels[path] ?? (model.settings.useExternalDaemon ? "" : Self.gitLabel(URL(filePath: path)))).font(.style(.meta)).foregroundStyle(Palette.dim).gridColumnAlignment(.trailing)
                            Button { folders.removeAll { $0 == path } } label: {
                                Image(systemName: "minus").font(.system(size: 10, weight: .semibold)).frame(width: 10, height: 14)
                            }
                            .help(Text("Remove \(folder)", comment: "New Project: the − of a folder"))
                            .accessibilityLabel(Text("Remove \(folder)", comment: "New Project: the − of a folder"))
                        }
                    }
                }
            }
            if model.settings.useExternalDaemon {
                // The repos live on the daemon's host: typed, and git is the
                // daemon's to find.
                TypedPathField { p in
                    if !folders.contains(p) { folders.append(p) }
                    if name.isEmpty { name = (p as NSString).lastPathComponent }
                }
            } else {
                Button { choose() } label: { Text("Add Folder…", comment: "New Project") }
            }
        }
    }

    /// “git · main”, “git · no commits yet”, or “no git – referenced”:
    /// found here, as the daemon would find it on this Mac.
    static func gitLabel(_ url: URL) -> String {
        guard let branch = gitBranch(url) else { return String(localized: "no git – referenced", comment: "New Project: a folder that is no git repository") }
        if hasNoCommits(url) { return String(localized: "git · no commits yet", comment: "New Project: a git repository whose HEAD has no commit") }
        return branch.isEmpty ? "git" : "git · \(branch)"
    }

    /// nil: no git repository; "": git, branch unknown (a detached HEAD).
    static func gitBranch(_ url: URL) -> String? {
        guard let gitDir = gitDir(url) else { return nil }
        guard let ref = headRef(gitDir) else { return "" }
        return ref.hasPrefix("ref: refs/heads/") ? String(ref.dropFirst("ref: refs/heads/".count)) : ""
    }

    /// A repo whose HEAD names a branch that does not exist yet (`git
    /// init`, nothing committed). Read from the files, no git run.
    static func hasNoCommits(_ url: URL) -> Bool {
        guard let gitDir = gitDir(url), let ref = headRef(gitDir), ref.hasPrefix("ref: refs/heads/") else { return false }
        let name = String(ref.dropFirst("ref: ".count))
        // A worktree keeps its refs in the main git dir.
        var common = gitDir
        if let c = try? String(contentsOf: gitDir.appending(path: "commondir"), encoding: .utf8) {
            let path = c.trimmingCharacters(in: .whitespacesAndNewlines)
            common = path.hasPrefix("/") ? URL(filePath: path) : gitDir.appending(path: path)
        }
        if FileManager.default.fileExists(atPath: common.appending(path: name).path) { return false }
        let packed = (try? String(contentsOf: common.appending(path: "packed-refs"), encoding: .utf8)) ?? ""
        return !packed.split(separator: "\n").contains { $0.hasSuffix(" " + name) }
    }

    /// The repo's git dir; nil without `.git`.
    private static func gitDir(_ url: URL) -> URL? {
        let dotGit = url.appending(path: ".git")
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: dotGit.path, isDirectory: &isDir) else { return nil }
        if isDir.boolValue { return dotGit }
        // A worktree's .git is a file that names its git dir.
        guard let line = try? String(contentsOf: dotGit, encoding: .utf8), line.hasPrefix("gitdir:") else { return dotGit }
        let path = line.dropFirst("gitdir:".count).trimmingCharacters(in: .whitespacesAndNewlines)
        return path.hasPrefix("/") ? URL(filePath: path) : url.appending(path: path)
    }

    private static func headRef(_ gitDir: URL) -> String? {
        (try? String(contentsOf: gitDir.appending(path: "HEAD"), encoding: .utf8))?.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private func choose() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = true
        panel.prompt = String(localized: "Add", comment: "New Project: the open panel's button")
        guard panel.runModal() == .OK else { return }
        for url in panel.urls where !folders.contains(url.path) { folders.append(url.path) }
        if name.isEmpty, let first = folders.first { name = (first as NSString).lastPathComponent }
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
