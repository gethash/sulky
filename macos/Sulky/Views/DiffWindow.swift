import AppKit
import SulkyKit
import SwiftUI

/// The Diff window (⌘D): a workspace's
/// changes per repo, the agent's turns above the files, the patch unified
/// or split, by Last turn, All turns, Branch or Uncommitted, each hunk
/// naming the turn that wrote it; the view menu wraps lines, hides
/// whitespace and shows more context; comments on selected lines collect
/// in a tray and go back to the agent as one prompt. One window per
/// workspace.
struct DiffWindow: View {
    @Environment(AppModel.self) private var model
    let ref: String

    var body: some View {
        if let d = model.diffModels[ref] {
            DiffWindowContent(diff: d)
        } else if gone {
            // Restored for a workspace that is gone: say so, load nothing.
            GoneState(name: shortName(ref))
        } else {
            // A window restored at launch: its state is made on first sight.
            Color.clear.onAppear { _ = model.diffModel(for: ref) }
        }
    }

    /// The workspace is gone (the daemon answered and has no such row).
    private var gone: Bool { model.status != nil && model.row(for: ref) == nil }
}

struct DiffWindowContent: View {
    @Environment(AppModel.self) private var model
    @Environment(\.controlActiveState) private var active
    @Bindable var diff: DiffModel
    /// The view options every Diff window shares: one changed in another
    /// window (or its menu) shows here too.
    @AppStorage(DiffModel.prefsKey, store: AppRuntime.store as? UserDefaults) private var stored = DiffPrefs()

    var body: some View {
        HStack(spacing: 0) {
            DiffSidebar(diff: diff)
                .frame(width: 260)
                .background(Palette.sidebar)
            Rectangle().fill(Palette.line).frame(width: 0.5)
            VStack(spacing: 0) {
                DiffDetail(diff: diff)
                if let result = model.result, model.keyDiff === diff {
                    ResultLine(message: result).transition(.opacity)
                }
                if !diff.comments.isEmpty {
                    CommentTray(diff: diff)
                        .padding(.horizontal, Space.s5)
                        .padding(.vertical, Space.s3)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Palette.window)
            // Split needs 900 pt of diff (`split-min-w`).
            .onGeometryChange(for: Double.self) { Double($0.size.width) } action: { diff.detailWidth = $0 }
        }
        .frame(minWidth: 820, minHeight: 480)
        .navigationTitle(Text("\(diff.workspaceName) · Diff", comment: "Diff window title"))
        .toolbar(removing: .title)
        .toolbar {
            // The title free in the title bar, a fixed spacer,
            // the layout capsule and the view menu beside it (as the
            // project's name and tabs); Commit… at the end.
            ToolbarItem(placement: .navigation) {
                HStack(spacing: Space.s2) {
                    Text("\(diff.workspaceName) · Diff", comment: "Diff window title").font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    RemoteHostLabel()
                }
                .padding(.leading, Space.s2)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("diff.title")
                // The fixed spacer below measured 3 pt on macOS 26 (VM);
                // this brings the gap to the board's 16.
                .padding(.trailing, Space.s3)
            }
            .sharedBackgroundVisibility(.hidden)
            ToolbarSpacer(.fixed, placement: .navigation)
            ToolbarItem(placement: .navigation) {
                LayoutPicker(diff: diff)
            }
            ToolbarItem(placement: .navigation) {
                DiffViewMenu(diff: diff)
            }
            ToolbarSpacer(.flexible)
            if model.canCommit(diff.ref) {
                ToolbarItem {
                    Button { diff.showCommit = true } label: {
                        HStack(spacing: Space.s2) {
                            Text("Commit…", comment: "Inspector")
                            Text(verbatim: AppCommand.command(.commit).shortcut?.display ?? "")
                                .font(.style(.meta)).foregroundStyle(Palette.dim)
                        }
                        // A label of its own gets almost no inset from the
                        // glass; the board's capsule has 12 pt inside.
                        .padding(.horizontal, Space.s2)
                    }
                    .help(Text(verbatim: AppCommand.command(.commit).tooltip))
                    .accessibilityIdentifier("diff.commit")
                }
            }
        }
        .onChange(of: stored) { _, p in diff.adopt(p) }
        .sheet(isPresented: $diff.showCommit) { CommitSheet(ref: diff.ref) }
        .sheet(isPresented: $diff.showPush) { PushSheet(ref: diff.ref) }
        // Its own confirmations show here, also while the alert has the key.
        .alert(Text("Confirm"), isPresented: Binding(get: { model.pendingConfirm?.origin == diff.confirmOrigin },
                                                      set: { if !$0 { model.pendingConfirm = nil } }),
               presenting: model.pendingConfirm) { pending in
            Button("Cancel", role: .cancel) {}
            Button("Continue", role: .destructive) { Task { await pending.resend() } }
        } message: { pending in
            Text(verbatim: pending.message)
        }
        .animation(.easeOut(duration: 0.2), value: model.result)
        .onChange(of: active, initial: true) { _, state in
            if state == .key { model.keyDiff = diff } else if model.keyDiff === diff { model.keyDiff = nil }
        }
        .onAppear { model.files.refsLease.hold(diff.watchHolder, ref: diff.ref) }
        .onDisappear {
            model.files.refsLease.release(diff.watchHolder)
            if model.keyDiff === diff { model.keyDiff = nil }
            // Closed without comments: nothing worth keeping.
            if diff.comments.isEmpty { model.dropDiffModel(diff.ref) }
        }
        .task(id: model.isOnline) {
            guard model.isOnline else { return }
            if diff.diffs == nil { await diff.load() } else { diff.noteActivity() }
        }
        // The diff never moves under your eyes: a change of the workspace
        // (a turn, a git check) only raises the stale bar.
        .onChange(of: staleKey) { diff.noteActivity() }
    }

    private var staleKey: String {
        let row = diff.row
        let repos = (row?.workspace.repos ?? []).map { "\($0.added)/\($0.deleted)/\($0.changed)/\($0.ahead)" }.joined(separator: ",")
        // The turn's tools and files, not `lastEventSeq`: the board keeps no
        // current seq (`AppModel.differs`), and a frame that calls no tool
        // changes no file.
        let s = row?.session
        let turn = s.map { "\($0.state)/\($0.turnStartedAt)/\($0.turnTools)/\($0.turnFiles)" } ?? ""
        let gitCheck = row?.gitCheckRevision ?? model.status?.gitCheckedAt ?? 0
        return "\(turn)#\(repos)#\(gitCheck)"
    }
}

/// A Diff window of a workspace that no longer exists.
private struct GoneState: View {
    let name: String

    var body: some View {
        Text("\(name) no longer exists – it was archived", comment: "Diff window of an archived workspace")
            .font(.style(.body))
            .foregroundStyle(Palette.dim)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Palette.window)
            .navigationTitle(Text("\(name) · Diff", comment: "Diff window title"))
    }
}

// MARK: - Toolbar

/// Unified | Split (⌥⌘U / ⌥⌘S), remembered app-wide. Under 900 pt of
/// diff the capsule shows Unified and Split is disabled, its tooltip says
/// why; the choice stays Split and returns when the window is wider.
private struct LayoutPicker: View {
    @Bindable var diff: DiffModel
    /// A segmented picker in the toolbar ignores a disabled segment (VM,
    /// macOS 26): a click on Split below 900 pt selects it while Unified
    /// stays. A new id puts the control back on what shows.
    @State private var resync = 0

    var body: some View {
        Picker(selection: Binding(get: { diff.effectiveLayout }, set: {
            diff.layout = $0
            if $0 != diff.effectiveLayout { resync += 1 }
        })) {
            Text("Unified", comment: "Menu: diff layout").tag(DiffLayout.unified)
            Text("Split", comment: "Menu: diff layout").tag(DiffLayout.split)
                .disabled(!diff.splitFits)
        } label: {
            Text("Layout", comment: "Diff window: unified or split")
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .fixedSize()
        .id(resync)
        .help(diff.splitFits ? Text(verbatim: "\(AppCommand.command(.unifiedDiff).tooltip) · \(AppCommand.command(.splitDiff).tooltip)")
                             : Self.narrow)
        .accessibilityHint(diff.splitFits ? Text(verbatim: "") : Self.narrow)
        .accessibilityIdentifier("diff.layout")
    }

    static let narrow = Text("Split needs a wider window – the diff is under 900 pt", comment: "Diff window: the disabled Split segment's tooltip")
}

/// The view menu beside Unified | Split (`slider.horizontal.3`),
/// the same items as View › Diff: Wrap Lines, Hide Whitespace, More
/// Context, Default Context.
private struct DiffViewMenu: View {
    @Bindable var diff: DiffModel

    var body: some View {
        let wrap = AppCommand.command(.wrapLines), ws = AppCommand.command(.hideWhitespace)
        let more = AppCommand.command(.moreContext), back = AppCommand.command(.defaultContext)
        Menu {
            // Split always wraps: the item waits for Unified.
            Toggle(isOn: Binding(get: { diff.wraps }, set: { diff.wrap = $0 })) { Text(wrap.title) }
                .keyboardShortcut(wrap.shortcut?.keyboardShortcut)
                .disabled(diff.effectiveLayout == .split)
            Button { diff.ignoreWhitespace.toggle() } label: {
                Text(diff.ignoreWhitespace ? LocalizedStringResource("Show Whitespace", comment: "Menu: the Diff window's view options (⌃⌘W); a whitespace-only file's button") : ws.title)
            }
            .keyboardShortcut(ws.shortcut?.keyboardShortcut)
            Divider()
            Button { diff.moreContext() } label: { Text(more.title) }
                .keyboardShortcut(more.shortcut?.keyboardShortcut)
                .disabled(!diff.canMoreContext)
            Button { diff.defaultContext() } label: { Text(back.title) }
                .disabled(!diff.canDefaultContext)
        } label: {
            Label { Text("View Options", comment: "Diff window: the toolbar's view menu (tooltip, VoiceOver)") } icon: { Image(systemName: "slider.horizontal.3") }
        }
        .menuIndicator(.hidden)
        .help(Text("View Options", comment: "Diff window: the toolbar's view menu (tooltip, VoiceOver)"))
        .accessibilityIdentifier("diff.viewOptions")
    }
}

// MARK: - Sidebar

/// The file list: per repo “web · 3 files” and a row per file with +/−;
/// copy_files say so; Changed | All Files switches to the whole tree.
private struct DiffSidebar: View {
    @Environment(AppModel.self) private var model
    @Environment(\.sidebarRowSize) private var rowSize
    @Bindable var diff: DiffModel

    var body: some View {
        let rail = !diff.turns.isEmpty || diff.running
        VStack(alignment: .leading, spacing: 0) {
            // The 44 pt band, level with the scope bar so the two rules
            // meet: the rail's head, else Changed | All Files.
            ZStack(alignment: .leading) {
                if rail { TurnRailHead(diff: diff) } else { listPicker }
            }
            .padding(.horizontal, Space.s4)
            .frame(maxWidth: .infinity, minHeight: DiffBand.height, maxHeight: DiffBand.height, alignment: .leading)
            .overlay(alignment: .bottom) { DiffBand.rule }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("diff.sidebarBand")
            if rail {
                TurnRail(diff: diff, density: Density(rowSize))
                    .padding(.horizontal, Space.s2)
                    .padding(.top, Space.s2)
                Rectangle().fill(Palette.line).frame(height: 0.5).padding(.top, Space.s3)
                listPicker
                    .padding(.horizontal, Space.s4)
                    .padding(.top, Space.s3)
            }
            ScrollView {
                switch diff.listMode {
                case .changed: changed
                case .all:
                    if let row = diff.row {
                        FileTreeView(row: row, diffs: diff.diffs ?? [], scope: diff.scope == .uncommitted ? .uncommitted : .base, clickOpens: true) { repo, path in
                            diff.open(repo: repo, path: path)
                        }
                        .padding(.horizontal, Space.s2)
                        .padding(.top, Space.s2)
                    }
                }
            }
        }
    }

    private var listPicker: some View {
        Picker(selection: $diff.listMode) {
            Text("Changed", comment: "Diff window: the file list shows changed files").tag(DiffListMode.changed)
            Text("All Files", comment: "Diff window: the file list shows the whole tree").tag(DiffListMode.all)
        } label: {
            Text("Files", comment: "Inspector tab")
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .controlSize(.small)
        .fixedSize()
    }

    private var changed: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(diff.diffs ?? [], id: \.path) { repo in
                let files = diff.visibleFiles.filter { $0.repoPath == repo.path }
                // copy_files never get committed: listed, not counted.
                let counted = files.filter { !$0.copyFile }.count
                let name = repoShortName(repo.repo, path: repo.path)
                Group {
                    if !repo.error.isEmpty {
                        Text(verbatim: "\(name) · \(repo.error)")
                    } else if files.isEmpty {
                        Text("\(name) · no changes", comment: "Diff window: a repo without changes")
                    } else {
                        Text(verbatim: "\(name) · " + String(localized: "\(counted) files", comment: "Inspector: number of changed files"))
                    }
                }
                // The sidebar head of every window (`SectionHead`'s style).
                .font(.style(.section))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .padding(.horizontal, Space.s2)
                .padding(.top, Space.s3)
                .padding(.bottom, Space.s1)
                .accessibilityAddTraits(.isHeader)
                ForEach(files) { f in
                    FileRow(file: f, stat: diff.shownStat(f, ignoringWhitespace: diff.ignoreWhitespace), selected: diff.selectedFile == f.id, height: Density(rowSize).oneLine) { diff.select(file: f.id) }
                }
            }
        }
        .padding(.horizontal, Space.s2)
        .padding(.bottom, Space.s3)
    }
}

private struct FileRow: View {
    let file: DiffFile
    /// The +/− the row shows (`DiffFile.shownStat`: without the whitespace
    /// changes while Hide Whitespace is on).
    let stat: FileStat
    let selected: Bool
    /// The main sidebar's one-line row (28, 24 compact).
    var height = Layout.row1Regular
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Text(verbatim: file.path).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.head)
                Spacer(minLength: Space.s2)
                if file.copyFile {
                    Text(verbatim: "copy_files").font(.style(.meta)).foregroundStyle(Palette.dim)
                } else {
                    // Untracked files say “new” (Diff README).
                    if file.untracked { Text("new", comment: "Diff window: an untracked file").font(.style(.meta)).foregroundStyle(Palette.dim) }
                    CommitSheet.numbers(stat).font(.style(.meta))
                }
            }
            .padding(.horizontal, Space.s2)
            .frame(height: height)
            .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: voice))
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var voice: String {
        var parts = [file.path]
        if file.copyFile { parts.append(String(localized: "copy_files, never committed", comment: "git's letter in words")) }
        if file.untracked { parts.append(String(localized: "new", comment: "Diff window: an untracked file")) }
        if stat.added > 0 { parts.append(String(localized: "\(stat.added) added", comment: "File tree for VoiceOver")) }
        if stat.deleted > 0 { parts.append(String(localized: "\(stat.deleted) removed", comment: "File tree for VoiceOver")) }
        return parts.joined(separator: ", ")
    }
}

// MARK: - Detail

/// The two top bands (`diff-bar-h`): the sidebar's and the scope bar, each
/// 44 pt with a 0.5 pt `line` at its foot, so the two rules meet.
enum DiffBand {
    static let height = Layout.diffBarH

    static var rule: some View { Rectangle().fill(Palette.line).frame(height: 0.5) }
}

/// The scope capsule with its summary, the stale bar, then the selected
/// file's patch or an unchanged file's preview.
private struct DiffDetail: View {
    @Environment(AppModel.self) private var model
    @Bindable var diff: DiffModel
    @FocusState private var focused: Bool
    /// Wrap Lines off: how far the patch's code has moved sideways.
    @State private var shift: CGFloat = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The scope bar (DiffScope): a fixed band that never scrolls.
            HStack(spacing: Space.s3) {
                // A commit compared from History selects no segment; a
                // click on one goes back to that scope.
                Picker(selection: Binding<DiffScope?>(get: { diff.compare == nil ? diff.scope : nil }, set: { if let s = $0 { diff.setScope(s) } })) {
                    if diff.archived != nil {
                        // An archived workspace's turn or run.
                        Text("Turn", comment: "Diff window of an archived workspace: one turn").tag(DiffScope?.some(.lastTurn))
                        Text("Run", comment: "Diff window of an archived workspace: every turn of the run").tag(DiffScope?.some(.session))
                    } else {
                        Text("Last turn", comment: "Diff window: scope capsule").tag(DiffScope?.some(.lastTurn))
                        Text("All turns", comment: "Diff window: scope capsule").tag(DiffScope?.some(.session))
                        Text("Branch", comment: "Menu: diff scope").tag(DiffScope?.some(.branch))
                        Text("Uncommitted", comment: "Menu: diff scope").tag(DiffScope?.some(.uncommitted))
                    }
                } label: {
                    Text("Diff scope", comment: "Diff window: the scope capsule for VoiceOver")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                .help(Text(verbatim: [AppCommand.ID.diffLastTurn, .diffSession, .diffBranch, .diffUncommitted].map { AppCommand.command($0).tooltip }.joined(separator: " · ")))
                .accessibilityIdentifier("diff.scope")
                Spacer(minLength: Space.s2)
                summary.font(.style(.meta)).lineLimit(1)
                    .accessibilityIdentifier("diff.summary")
            }
            .padding(.leading, Space.s5)
            .padding(.trailing, DiffDetail.summaryTrailing)
            .frame(height: DiffBand.height)
            .overlay(alignment: .bottom) { DiffBand.rule }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("diff.scopeBar")
            if diff.staleFiles > 0 { stale }
            // The keys live on this container, not on the patch: another
            // file or scope replaces the patch's views (`.id`), and a
            // focus on a view that goes away is lost with it, so plain keys
            // (], [, 1–4, Esc) would do nothing until a line was clicked.
            ZStack { content }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .focusable()
                .focusEffectDisabled()
                .focused($focused)
                .onKeyPress(phases: .down) { press in key(press) }
                // ⌘C copies the selected lines, as every Mac diff tool does.
                .onCopyCommand {
                    guard let text = diff.copiedText else { return [] }
                    return [NSItemProvider(object: text as NSString)]
                }
                .singleKeys(.diff, only: true)
                .defaultFocus($focused, true)
        }
        // Another file, or the lines wrap again: the code starts unmoved.
        .onChange(of: diff.selectedFile) { shift = 0 }
        .onChange(of: diff.wraps) { shift = 0 }
    }

    /// The summary ends on the detail's 20 pt inset, over the file head
    /// and the patch card (board 704). Commit… sits where macOS puts it,
    /// a few points from the window's edge: lining the summary up with it
    /// pushed the text to the edge (testHeaderSummaryEndsOnInset).
    static let summaryTrailing: CGFloat = Space.s5

    /// “vs main · 3 commits · 6 files · +36 −7”, “2 files not committed”.
    private var summary: Text {
        // copy_files are never committed: not in the counts.
        let files = diff.visibleFiles.filter { !$0.copyFile }
        var runs = TextRuns()
        if let c = diff.compare {
            let short = GitHistory.short(c.sha)
            runs.add((c.against == "upstream"
                ? String(localized: "commit \(short) against the upstream", comment: "Diff window: summary of a commit compared from History with the upstream")
                : String(localized: "commit \(short) against the base", comment: "Diff window: summary of a commit compared from History with the base")) + " · ", Palette.dim)
            runs.add(String(localized: "\(files.count) files", comment: "Inspector: number of changed files"), Palette.dim)
        } else if diff.scope == .lastTurn, let t = diff.shownTurn {
            runs.add(String(localized: "turn \(t.number)", comment: "Diff window: a turn without a prompt") + " · ", Palette.dim)
            runs.add(String(localized: "\(files.count) files", comment: "Inspector: number of changed files"), Palette.dim)
        } else if diff.scope == .session {
            runs.add(String(localized: "all turns · \(files.count) files", comment: "Diff window: the summary of All turns (DiffScope)"), Palette.dim)
        } else if diff.scope == .uncommitted {
            runs.add(String(localized: "\(files.count) files not committed", comment: "Diff window: summary of Uncommitted"), Palette.dim)
        } else {
            let bases = Set((diff.diffs ?? []).map(\.base).filter { !$0.isEmpty && $0 != "HEAD" })
            if bases.count == 1, let b = bases.first { runs.add(String(localized: "vs \(b)", comment: "Diff window: summary") + " · ", Palette.dim) }
            let ahead = (diff.diffs ?? []).map(\.ahead).reduce(0, +)
            if ahead > 0 { runs.add(String(localized: "\(ahead) commits", comment: "Push sheet: a repo's commits") + " · ", Palette.dim) }
            runs.add(String(localized: "\(files.count) files", comment: "Inspector: number of changed files"), Palette.dim)
        }
        let stats = files.map { diff.shownStat($0, ignoringWhitespace: diff.ignoreWhitespace) }
        let added = stats.map(\.added).reduce(0, +), deleted = stats.map(\.deleted).reduce(0, +)
        if added > 0 || deleted > 0 { runs.add(" · ", Palette.dim) }
        if added > 0 { runs.add("+\(added)", Palette.add) }
        if added > 0, deleted > 0 { runs.add(" ", Palette.dim) }
        if deleted > 0 { runs.add("−\(deleted)", Palette.del) }
        // The counts leave the whitespace changes out too (`shownStat`).
        if diff.ignoreWhitespace {
            runs.add(" · " + String(localized: "whitespace hidden", comment: "Diff window: the scope bar's summary, after “·”, while Hide Whitespace is on"), Palette.dim)
        }
        return runs.text
    }

    /// The agent wrote while you read: one line, Refresh.
    private var stale: some View {
        HStack(spacing: Space.s2) {
            Text("\(diff.staleFiles) files changed while you were reading", comment: "Diff window: the stale bar").foregroundStyle(Palette.ink)
            Spacer()
            Button { diff.refresh() } label: {
                HStack(spacing: Space.s2) {
                    Text("Refresh", comment: "Menu: diff window")
                    Text(verbatim: AppCommand.command(.refreshDiff).key ?? "").foregroundStyle(Palette.dim)
                }
            }
            .controlSize(.small)
            .help(Text(verbatim: AppCommand.command(.refreshDiff).tooltip))
        }
        .font(.style(.body))
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s2)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .padding(.horizontal, Space.s5)
        .padding(.top, Space.s3)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private var content: some View {
        if diff.gone {
            GoneState(name: diff.workspaceName)
        } else if diff.diffs == nil {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let p = diff.preview, diff.file == nil {
            FilePreview(diff: diff, content: p)
        } else if let f = diff.file {
            let sideways = !diff.wraps
            let reach = sideways ? reach(f) : 0
            ScrollViewReader { proxy in
                // Wrap Lines off: the scroll view also scrolls
                // sideways, by as far as the widest line reaches past the
                // card. The page itself stays put (its leading edge follows
                // the scroll): only the code moves, as one block, so the
                // numbers, signs, hunk heads and cards stay and the patch
                // stays lazy.
                ScrollView(sideways && reach > 0 ? [.horizontal, .vertical] : .vertical) {
                    ZStack(alignment: .topLeading) {
                        if sideways, reach > 0 { Color.clear.frame(width: max(diff.detailWidth, 0) + reach, height: 1) }
                        page(f, shift: sideways ? min(shift, reach) : nil)
                            .frame(width: sideways && reach > 0 ? max(diff.detailWidth, 0) : nil)
                            .frame(maxWidth: sideways && reach > 0 ? nil : .infinity, alignment: .leading)
                            .padding(.leading, sideways ? min(shift, reach) : 0)
                    }
                }
                .onScrollGeometryChange(for: CGFloat.self, of: { max($0.contentOffset.x, 0) }) { _, x in
                    if sideways { shift = x }
                }
                .onChange(of: diff.selection) { _, sel in
                    if let sel { withAnimation(.easeOut(duration: Motion.duration)) { proxy.scrollTo(sel.upperBound) } }
                }
            }
            .id(f.id)
        } else {
            VStack(spacing: Space.s2) {
                Text(empty).font(.style(.body)).foregroundStyle(Palette.dim)
                if let e = diff.loadError { Text(verbatim: e).font(.style(.code)).foregroundStyle(Palette.dim) }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// The selected file: its head, its patch (or what stands for it), the
    /// hunk's source, the notes.
    private func page(_ f: DiffFile, shift: CGFloat?) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            FileHead(diff: diff, file: f)
            if diff.whitespaceOnly(f) {
                WhitespaceOnly(diff: diff)
            } else {
                PatchView(diff: diff, file: f, shift: shift)
            }
            if let o = diff.openHunk, o.fileID == f.id, f.hunks.indices.contains(o.index) {
                HunkSource(diff: diff, hunk: f.hunks[o.index])
            }
            if !diff.turns.isEmpty, f.hunks.contains(where: { $0.turns.isEmpty && $0.lines.contains { $0.kind == .add } }),
               f.hunks.contains(where: { !$0.turns.isEmpty }) {
                HStack(spacing: Space.s2) {
                    TurnChip(text: String(localized: "not from a turn", comment: "Diff window: a hunk no turn wrote"), on: false)
                    Text("edits made by hand, or before the agent's first turn", comment: "Diff window: what a hunk without a turn is")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                .accessibilityElement(children: .combine)
            }
            notes(f)
        }
        .padding(.horizontal, Space.s5)
        .padding(.vertical, Space.s3)
    }

    /// How far the widest line reaches past the card's code column with
    /// Wrap Lines off (SF Mono: every character as wide as the next).
    private func reach(_ f: DiffFile) -> CGFloat {
        let column = diff.detailWidth - 2 * Space.s5 - Layout.patchNumW - Layout.patchSignW - Space.s3
        guard column.isFinite else { return 0 }
        return max(CGFloat(diff.widest(f)) * PatchText.advance - column + Space.s2, 0).rounded(.up)
    }

    private var empty: LocalizedStringResource {
        if diff.scope == .lastTurn, diff.shownTurn == nil {
            return LocalizedStringResource("No finished turn yet – Branch shows what the pull request holds", comment: "Diff window: Last turn without turns")
        }
        if diff.scope == .lastTurn, let t = diff.shownTurn {
            return LocalizedStringResource("Turn \(t.number) changed no files", comment: "Diff window: a turn without changes")
        }
        if diff.scope == .uncommitted, !diff.files.isEmpty {
            return LocalizedStringResource("Everything is committed – Branch shows what the pull request holds", comment: "Diff window: Uncommitted without files")
        }
        return LocalizedStringResource("No changes in \(diff.workspaceName)", comment: "Diff window: empty")
    }

    @ViewBuilder private func notes(_ f: DiffFile) -> some View {
        if f.stat.binary {
            Text("binary file – no patch", comment: "Diff window").font(.style(.meta)).foregroundStyle(Palette.dim)
        } else if f.partial, f.hunks.isEmpty {
            // The clause naming the editor goes with its button.
            Group {
                if let name = diff.editorAction.titleName {
                    Text("the patch is longer than shown – Open in \(name)", comment: "Diff window")
                } else {
                    Text("the patch is longer than shown", comment: "Diff window: no editor to open it in")
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
        } else if f.partial {
            Group {
                if let name = diff.editorAction.titleName {
                    Text("the patch is cut off here – the rest of this file is not shown; Open in \(name)", comment: "Diff window: a truncated patch")
                } else {
                    Text("the patch is cut off here – the rest of this file is not shown", comment: "Diff window: a truncated patch, no editor to open it in")
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        if f.copyFile {
            Text("copy_files – never committed", comment: "Diff window").font(.style(.meta)).foregroundStyle(Palette.dim)
        }
    }

    private func key(_ press: KeyPress) -> KeyPress.Result {
        switch press.key {
        case .downArrow, .upArrow:
            guard press.modifiers.subtracting(.shift).isEmpty else { return .ignored }
            diff.moveSelection(press.key == .downArrow ? 1 : -1, extend: press.modifiers.contains(.shift))
            return .handled
        case .escape:
            if diff.draft != nil { diff.cancelDraft(); return .handled }
            if diff.selection != nil { diff.selection = nil; return .handled }
            return .ignored
        default:
            // `C` without git: Commit… is disabled, the key says why.
            if press.characters == "C", press.modifiers.subtracting(.shift).isEmpty, model.settings.singleKeyShortcuts,
               !model.canCommit(diff.ref), model.noteNoGit(diff.ref) {
                return .handled
            }
            return .ignored
        }
    }
}

/// The file's head: its path in SF Mono, then repo and what it is compared
/// with; Open in <editor> on the right (left out without an editor).
private struct FileHead: View {
    let diff: DiffModel
    let file: DiffFile

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Text(verbatim: file.path).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.head)
                .textSelection(.enabled)
            Text(verbatim: against).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Spacer(minLength: Space.s2)
            ForEach(fileTurns, id: \.self) { n in
                TurnChip(text: String(localized: "turn \(n.number)", comment: "Diff window: a turn without a prompt"), on: n.seq == diff.shownTurn?.seq && diff.scope == .lastTurn)
            }
            EditorButton(diff: diff)
        }
        .frame(minHeight: 24)
    }

    /// The turns that wrote the file's hunks, oldest first.
    private var fileTurns: [DiffTurn] {
        Set(file.hunks.flatMap { diff.turns(of: $0) }).sorted { $0.number < $1.number }
    }

    /// “web · sulky/checkout-v2 vs merge-base with main”; your own checkout
    /// says it shows what you have not committed.
    private var against: String {
        let repo = (diff.diffs ?? []).first { $0.path == file.repoPath }
        let name = file.repoName
        guard let repo, !repo.branch.isEmpty else {
            return String(localized: "\(name) · your own checkout – uncommitted changes", comment: "Diff window: the main workspace")
        }
        return String(localized: "\(name) · \(repo.branch) vs merge-base with \(repo.base)", comment: "Diff window: file head")
    }
}

/// Hide Whitespace on and the file changed only in whitespace: it
/// keeps its row (without +/−), its patch says so, with Show Whitespace
/// ⌃⌘W.
private struct WhitespaceOnly: View {
    let diff: DiffModel

    var body: some View {
        let ws = AppCommand.command(.hideWhitespace)
        VStack(spacing: Space.s2) {
            Text("Only whitespace changed in this file", comment: "Diff window: a whitespace-only file while Hide Whitespace is on")
                .font(.style(.body)).foregroundStyle(Palette.dim)
            Button { diff.ignoreWhitespace = false } label: {
                HStack(spacing: Space.s2) {
                    Text("Show Whitespace", comment: "Menu: the Diff window's view options (⌃⌘W); a whitespace-only file's button")
                    Text(verbatim: ws.shortcut?.display ?? "").foregroundStyle(Palette.dim)
                }
            }
            .controlSize(.small)
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s5)
        .patchCard()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("diff.whitespaceOnly")
    }
}

/// Open in <editor> on a file head: absent, not dimmed, without an editor.
private struct EditorButton: View {
    let diff: DiffModel

    var body: some View {
        if let name = diff.editorAction.titleName {
            Button { diff.openInEditor() } label: {
                HStack(spacing: Space.s2) {
                    Text("Open in \(name)", comment: "Menu")
                    Text(verbatim: AppCommand.command(.openInEditor).shortcut?.display ?? "").foregroundStyle(Palette.dim)
                }
            }
            .controlSize(.small)
            .accessibilityIdentifier("diff.openInEditor")
        }
    }
}

// MARK: - Patch

/// A file's hunks in one card (`PatchLines`): unified (one number column,
/// + and − carry the change besides the color) or split (old and new
/// aligned). Lines are selectable (click, ⇧-click, ↑↓); comments sit under
/// their lines.
struct PatchView: View {
    @Bindable var diff: DiffModel
    let file: DiffFile
    /// Wrap Lines off: how far the code has moved sideways.
    var shift: CGFloat?

    var body: some View {
        if !file.hunks.isEmpty {
            let marks = diff.marks
            PatchLines(hunks: file.hunks, path: file.path, layout: diff.effectiveLayout, wrap: diff.wraps, marks: marks,
                       // The rows are memoised per (file, layout, gaps): a
                       // sideways scroll or a selection change re-runs this
                       // body and must not rebuild them for the whole file.
                       rows: diff.patchRows(file, layout: diff.effectiveLayout, gaps: diff.showsGaps),
                       shift: diff.effectiveLayout == .unified ? shift : nil,
                       moreContext: diff.showsGaps ? { diff.moreContext() } : nil,
                       chrome: { i, l in LineChrome(diff: diff, index: i, voice: voice(l, index: i, marks: marks[l.key] ?? [])) },
                       below: { a in below(a.index, right: a.right, other: a.other) },
                       accessory: { h, n in turns(h, index: n) })
                .patchCard()
                .accessibilityIdentifier("diff.patch")
        }
    }

    /// The hunk head's chips: the turns that wrote it (a click says where
    /// it came from), or that an earlier run wrote it.
    @ViewBuilder private func turns(_ h: DiffHunk, index: Int) -> some View {
        let turns = diff.turns(of: h)
        if !turns.isEmpty {
            Button { diff.toggleProvenance(file: file.id, hunk: index) } label: {
                HStack(spacing: Space.s1) {
                    ForEach(turns) { t in
                        TurnChip(text: String(localized: "turn \(t.number)", comment: "Diff window: a turn without a prompt"),
                                 on: diff.openHunk == DiffModel.OpenHunk(fileID: file.id, index: index), ground: Palette.raised)
                    }
                }
            }
            .buttonStyle(.plain)
            .help(Text("Where this hunk came from", comment: "Diff window: a hunk's turn chip"))
            .accessibilityLabel(Text("written in \(turns.map { String(localized: "turn \($0.number)", comment: "Diff window: a turn without a prompt") }.formatted(.list(type: .and)))", comment: "Diff window: a hunk's turns for VoiceOver"))
        }
        // Written in an earlier run of the workspace: named, not
        // numbered (Files › Changes opens that run's turn).
        if diff.fromEarlierRun(h) {
            TurnChip(text: String(localized: "earlier run", comment: "Files: a hunk's chip, written in an earlier run of the workspace"), on: false, ground: Palette.raised)
                .help(Text("Written in an earlier run of this workspace", comment: "Diff window: a hunk's earlier-run chip"))
        }
    }

    /// Comments that end on this line, and the comment being written under
    /// the selection's last line.
    @ViewBuilder private func below(_ i: Int, right: Bool, other: Int? = nil) -> some View {
        let here = (diff.commentEnds[i] ?? []) + (other.flatMap { $0 != i ? diff.commentEnds[$0] : nil } ?? [])
        ForEach(here) { c in
            placed(right: right && c.lines.last?.new != nil) { CommentCard(diff: diff, comment: c) }
        }
        if diff.draft != nil, let sel = diff.selection, file.lines.indices.contains(sel.upperBound),
           sel.upperBound == i || (other != nil && sel.upperBound == other) {
            placed(right: right && file.lines[sel.upperBound].new != nil) { DraftCard(diff: diff) }
        }
    }

    /// A card under its lines: in a split view under the side it is about.
    @ViewBuilder private func placed<V: View>(right: Bool, @ViewBuilder _ card: () -> V) -> some View {
        if diff.effectiveLayout == .split {
            HStack(spacing: 0) {
                if right { Color.clear.frame(maxWidth: .infinity, maxHeight: 1) }
                card().frame(maxWidth: .infinity)
                if !right { Color.clear.frame(maxWidth: .infinity, maxHeight: 1) }
            }
            .padding(Space.s2)
        } else {
            card().padding(.leading, Layout.patchNumW + Layout.patchSignW).padding(.trailing, Space.s3).padding(.vertical, Space.s2)
        }
    }

    private func voice(_ l: DiffLine, index: Int, marks: [Range<Int>]) -> String {
        var s: String
        switch l.kind {
        case .add: s = String(localized: "added: \(l.text)", comment: "Diff for VoiceOver")
        case .del: s = String(localized: "removed: \(l.text)", comment: "Diff for VoiceOver")
        case .context, .note: s = l.text
        }
        // Word marks: the words that changed inside a paired line.
        let words = PatchRows.markedWords(marks, text: l.text)
        if !words.isEmpty {
            s += ", " + String(localized: "changed: \(words.joined(separator: " … "))", comment: "VoiceOver: the words that changed inside a diff line (word marks)")
        }
        if diff.commentedLines.contains(index) { s += ", " + String(localized: "commented", comment: "Diff for VoiceOver: a line with a comment") }
        return s
    }
}

/// What a line of the Diff window has besides its ground (`PatchLines`
/// draws that): the selection, the comment mark, the click and its
/// VoiceOver traits and action.
private struct LineChrome: ViewModifier {
    let diff: DiffModel
    let index: Int
    let voice: String

    func body(content: Content) -> some View {
        let selected = diff.selection?.contains(index) == true
        content
            // A selected or commented line keeps its add/del
            // ground and gets the 3 pt mark at its edge.
            .overlay(alignment: .leading) {
                if selected || diff.commentedLines.contains(index) { Rectangle().fill(Palette.accent).frame(width: 3) }
            }
            .contentShape(Rectangle())
            .onTapGesture { diff.click(line: index, extend: NSEvent.modifierFlags.contains(.shift)) }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: voice))
            .accessibilityAddTraits(selected ? .isSelected : [])
            .accessibilityAction { diff.click(line: index, extend: false) }
    }
}

/// A comment under its lines: “Your comment on lines 19–20”, the words;
/// Edit and Delete on hover.
private struct CommentCard: View {
    let diff: DiffModel
    let comment: DiffComment
    @State private var hovering = false
    @State private var confirmDelete = false
    @FocusState private var focused: Bool

    // The card, then its keys and VoiceOver: as one chain the body took the
    // type checker too long.
    var body: some View {
        let label: String = "\(CommentCard.head(comment, path: true)): \(comment.text)"
        return keys(card)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text(verbatim: label))
            .accessibilityAction(named: Text("Edit", comment: "Diff comment")) { diff.edit(comment) }
            .accessibilityAction(named: Text("Delete", comment: "Diff comment")) { diff.remove(comment) }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: Space.s2) {
                Text(verbatim: CommentCard.head(comment, path: false)).font(.style(.meta)).foregroundStyle(Palette.dim)
                Spacer(minLength: 0)
                if hovering || focused {
                    Button { diff.edit(comment) } label: { Text("Edit", comment: "Diff comment") }
                    Button { confirmDelete = true } label: { Text("Delete", comment: "Diff comment") }
                }
            }
            .buttonStyle(.borderless)
            .controlSize(.small)
            Text(verbatim: comment.text).font(.style(.body)).foregroundStyle(Palette.ink)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s3)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .onHover { hovering = $0 }
    }

    // CommentTray README: a focused comment takes ⌫ (asks first) and ↩ (edit).
    private func keys(_ card: some View) -> some View {
        card
            .focusable()
            .focused($focused)
            .onKeyPress(.delete) { confirmDelete = true; return .handled }
            .onKeyPress(.return) { diff.edit(comment); return .handled }
            .confirmationDialog(Text("Delete this comment?", comment: "Diff comment"), isPresented: $confirmDelete) {
                Button(role: .destructive) { diff.remove(comment) } label: { Text("Delete", comment: "Diff comment") }
            } message: {
                Text(verbatim: comment.text)
            }
    }

    /// “Your comment on lines 19–20”, “… on src/cart/tax.ts line 23”, and
    /// “line changed since” when the agent changed it meanwhile.
    static func head(_ c: DiffComment, path: Bool) -> String {
        var s: String
        // Only removed lines: their numbers are the old file's.
        switch (path, c.plural, c.removedOnly) {
        case (false, true, true): s = String(localized: "Your comment on removed old lines \(c.lineLabel)", comment: "Diff comment")
        case (false, false, true): s = String(localized: "Your comment on removed old line \(c.lineLabel)", comment: "Diff comment")
        case (true, true, true): s = String(localized: "Your comment on \(c.path) removed old lines \(c.lineLabel)", comment: "Diff comment for VoiceOver")
        case (true, false, true): s = String(localized: "Your comment on \(c.path) removed old line \(c.lineLabel)", comment: "Diff comment for VoiceOver")
        case (false, true, false): s = String(localized: "Your comment on lines \(c.lineLabel)", comment: "Diff comment")
        case (false, false, false): s = String(localized: "Your comment on line \(c.lineLabel)", comment: "Diff comment")
        case (true, true, false): s = String(localized: "Your comment on \(c.path) lines \(c.lineLabel)", comment: "Diff comment for VoiceOver")
        case (true, false, false): s = String(localized: "Your comment on \(c.path) line \(c.lineLabel)", comment: "Diff comment for VoiceOver")
        }
        if c.outdated { s += " · " + String(localized: "line changed since", comment: "Diff comment: the agent changed the line") }
        return s
    }
}

/// The comment being written (⌥↩ on selected lines).
private struct DraftCard: View {
    @Bindable var diff: DiffModel
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            Text(verbatim: head).font(.style(.meta)).foregroundStyle(Palette.dim)
            TextEditor(text: Binding(get: { diff.draft ?? "" }, set: { diff.draft = $0 }))
                .font(.style(.body))
                .scrollContentBackground(.hidden)
                .frame(minHeight: 40, maxHeight: 120)
                .fixedSize(horizontal: false, vertical: true)
                .focused($focused)
                .onKeyPress(.escape) { diff.cancelDraft(); return .handled }
                .accessibilityLabel(Text(verbatim: head))
            HStack(spacing: Space.s2) {
                Text("⌥↩ adds to the tray · Esc cancels", comment: "Diff comment being written").font(.style(.meta)).foregroundStyle(Palette.dim)
                Spacer(minLength: Space.s2)
                Button { diff.addDraft() } label: {
                    HStack(spacing: Space.s2) {
                        Text("Add Comment", comment: "Diff comment being written")
                        Text(verbatim: AppCommand.command(.commentLines).shortcut?.display ?? "").opacity(0.7)
                    }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .disabled((diff.draft ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s3)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .background(TakeKeys())
        .onAppear { focused = true }
    }

    private var head: String {
        guard let f = diff.file, let sel = diff.selection, f.lines.indices.contains(sel.lowerBound), f.lines.indices.contains(sel.upperBound) else { return "" }
        let c = DiffComment(fileID: f.id, repoName: f.repoName, path: f.path, lines: f.lines[sel].filter { $0.kind != .note }, text: "")
        return CommentCard.head(c, path: false)
    }
}

/// Gives the comment's text view the keys when the card appears. The
/// card's `@FocusState` alone left them with the patch (the text view is
/// not in the window yet while SwiftUI asks for the focus), so Esc and the
/// typed words never reached the draft until it was clicked.
private struct TakeKeys: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { Taker() }
    func updateNSView(_ view: NSView, context: Context) {}

    final class Taker: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if window != nil { take(tries: 20) }
        }

        /// The window's editable text view (the card is the only one in the
        /// Diff window), asked again a few times while it is being built.
        private func take(tries: Int) {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.03) { [weak self] in
                guard let self, let window = self.window else { return }
                if let text = Self.editor(in: window.contentView), !(window.firstResponder === text) {
                    window.makeFirstResponder(text)
                } else if tries > 0, Self.editor(in: window.contentView) == nil {
                    self.take(tries: tries - 1)
                }
            }
        }

        private static func editor(in view: NSView?) -> NSTextView? {
            guard let view else { return nil }
            if let text = view as? NSTextView, text.isEditable, !text.isFieldEditor { return text }
            for sub in view.subviews { if let found = editor(in: sub) { return found } }
            return nil
        }
    }
}

/// The tray: “2 comments for checkout-v2”, Clear, Send as One Prompt.
struct CommentTray: View {
    @Environment(AppModel.self) private var model
    let diff: DiffModel

    var body: some View {
        HStack(spacing: Space.s2) {
            // One plural string, never two joined (6-localization).
            Text("\(diff.comments.count) comments for \(diff.workspaceName)", comment: "Comment tray: how many and whose").foregroundStyle(Palette.ink)
            if let why = diff.sendBlocker {
                Text(verbatim: "· " + why).foregroundStyle(Palette.dim).lineLimit(1)
            }
            Spacer(minLength: Space.s2)
            Button { diff.comments = [] } label: { Text("Clear", comment: "Comment tray") }
            Button { Task { await diff.send() } } label: {
                HStack(spacing: Space.s2) {
                    Text("Send as One Prompt", comment: "Menu")
                    Text(verbatim: AppCommand.command(.sendComments).shortcut?.display ?? "").opacity(0.7)
                }
            }
            .buttonStyle(.borderedProminent)
            .disabled(!diff.canSend)
        }
        .font(.style(.body))
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s3)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
        .accessibilityElement(children: .contain)
    }
}

// MARK: - Preview

/// An unchanged file from All Files: read-only, with line numbers.
private struct FilePreview: View {
    let diff: DiffModel
    let content: FileContent

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.s2) {
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    Text(verbatim: "\(repoShortName(content.repo, path: diff.previewRepo))/\(content.path)").font(.style(.code)).foregroundStyle(Palette.ink)
                        .lineLimit(1).truncationMode(.head)
                    Text("unchanged · read-only preview", comment: "Diff window: a file preview").font(.style(.meta)).foregroundStyle(Palette.dim)
                    Spacer(minLength: Space.s2)
                    EditorButton(diff: diff)
                }
                if content.binary {
                    Text("binary file – no preview", comment: "Diff window: a file preview").font(.style(.meta)).foregroundStyle(Palette.dim)
                } else if !content.link.isEmpty {
                    Text("a link to \(content.link)", comment: "Diff window: a symlink's preview").font(.style(.meta)).foregroundStyle(Palette.dim)
                } else if content.text.isEmpty, content.size == 0, content.repo.isEmpty {
                    ProgressView().controlSize(.small)
                } else {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(lines.enumerated()), id: \.offset) { i, l in
                            HStack(alignment: .firstTextBaseline, spacing: 0) {
                                Text(verbatim: "\(i + 1)").foregroundStyle(Palette.dim).frame(width: 40, alignment: .trailing)
                                Text(verbatim: l.isEmpty ? " " : l).foregroundStyle(Palette.ink).padding(.leading, Space.s3)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }
                            .font(.style(.code))
                            .padding(.vertical, 1)
                        }
                    }
                    .padding(.vertical, Space.s2)
                    .padding(.trailing, Space.s3)
                    .background(Palette.raised)
                    .clipShape(RoundedRectangle(cornerRadius: Radius.card))
                    .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
                    .textSelection(.enabled)
                    .environment(\.layoutDirection, .leftToRight)
                    if content.truncated {
                        Group {
                            if let name = diff.editorAction.titleName {
                                Text("the file is longer than shown – Open in \(name)", comment: "Diff window: a file preview")
                            } else {
                                Text("the file is longer than shown", comment: "Diff window: a file preview, no editor to open it in")
                            }
                        }
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
            }
            .padding(.horizontal, Space.s5)
            .padding(.vertical, Space.s3)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var lines: [String] {
        var l = content.text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        if l.last == "" { l.removeLast() }
        return l
    }
}


// MARK: - Turns

/// The turn rail's head in the sidebar's 44 pt band: “checkout-v2 ·
/// turns” and how many.
private struct TurnRailHead: View {
    let diff: DiffModel

    var body: some View {
        HStack {
            Text("\(diff.workspaceName) · turns", comment: "Diff window: the turn rail's head").font(.style(.meta)).foregroundStyle(Palette.dim)
                .lineLimit(1)
            Spacer()
            Text(verbatim: "\(diff.turns.count + (diff.running ? 1 : 0))").font(.style(.meta)).monospacedDigit().foregroundStyle(Palette.dim)
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// The agent's turns above the files: those that changed
/// files, the one running now, the rest folded into one line.
private struct TurnRail: View {
    @Bindable var diff: DiffModel
    /// The main sidebar's row height (28, 24 compact).
    var density: Density = .regular
    /// The rail takes focus like the file list: ↑/↓ then move
    /// between turns; ⌥⌘↑/⌥⌘↓ work from anywhere.
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 1) {
                        ForEach(diff.railTurns) { t in
                            row(t.title, files(t.files), weight: t.weight, selected: diff.scope == .lastTurn && diff.shownTurn?.seq == t.seq) {
                                focused = true
                                diff.pick(turn: t.seq)
                            }
                            .id(t.seq)
                        }
                        if diff.running {
                            let n = diff.turns.count + 1
                            let state = diff.row?.session?.state ?? SessionState.running
                            HStack(spacing: Space.s2) {
                                StateDot(state: state)
                                Text(verbatim: diff.runningPrompt.isEmpty ? String(localized: "turn \(n)", comment: "Diff window: a turn without a prompt") : "\(n) · \(diff.runningPrompt)")
                                    .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
                                Spacer(minLength: Space.s2)
                                Text(StateStyle(state).word).font(.style(.meta)).foregroundStyle(Palette.dim)
                            }
                            .padding(.horizontal, Space.s2)
                            .frame(height: density.oneLine)
                            .accessibilityElement(children: .combine)
                        }
                    }
                }
                .frame(maxHeight: 200)
                .fixedSize(horizontal: false, vertical: true)
                .onAppear { if let s = diff.shownTurn?.seq { proxy.scrollTo(s) } }
                .focusable()
                .focusEffectDisabled()
                .focused($focused)
                .onKeyPress(.upArrow) { step(-1, proxy) }
                .onKeyPress(.downArrow) { step(1, proxy) }
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text("Turns", comment: "Diff window: the turn rail for VoiceOver"))
            }
            let quiet = diff.quietTurns
            if !quiet.isEmpty {
                Button { diff.showAllTurns.toggle() } label: {
                    Text(verbatim: diff.showAllTurns ? String(localized: "Show Turns with Changes", comment: "Diff window: the rail lists only turns that changed files")
                                                     : quietLine(quiet))
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .buttonStyle(.plain)
                .padding(.horizontal, Space.s2)
                .padding(.top, Space.s2)
            }
        }
    }

    /// ↑/↓ in the focused rail: the turn before or after, kept in view.
    private func step(_ by: Int, _ proxy: ScrollViewProxy) -> KeyPress.Result {
        guard diff.canStepTurn(by) else { return .ignored }
        diff.stepTurn(by)
        if let s = diff.shownTurn?.seq { proxy.scrollTo(s) }
        return .handled
    }

    /// “Turns 1, 2, 3 and 5 changed no files · Show All Turns”.
    private func quietLine(_ quiet: [DiffTurn]) -> String {
        let numbers = quiet.map { String($0.number) }.formatted(.list(type: .and))
        let what = quiet.count == 1 ? String(localized: "Turn \(numbers) changed no files", comment: "Diff window: the rail's folded turns")
                                    : String(localized: "Turns \(numbers) changed no files", comment: "Diff window: the rail's folded turns")
        return what + " · " + String(localized: "Show All Turns", comment: "Diff window: the rail lists every turn")
    }

    private func files(_ n: Int) -> String {
        n == 1 ? String(localized: "1 file", comment: "Diff window: a turn's files") : String(localized: "\(n) files", comment: "Inspector: number of changed files")
    }

    private func row(_ title: String, _ accessory: String, weight: TurnWeight? = nil, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Text(verbatim: title).font(selected ? .style(.bodyMedium) : .style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
                Spacer(minLength: Space.s2)
                Text(verbatim: accessory).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
                if let weight { WeightBadge(weight: weight) }
            }
            .padding(.horizontal, Space.s2)
            .frame(height: density.oneLine)
            .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            // The focused rail rings its selected turn, as the sidebar does.
            .overlay { if selected && focused { RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.accent, lineWidth: 2) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: [title, accessory, weight?.spoken].compactMap { $0 }.joined(separator: ", ")))
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// A turn as a chip (`mx-chip`): `fill-1` and `dim`, the current one on
/// `fill-2` in `ink`.
struct TurnChip: View {
    let text: String
    let on: Bool
    /// The chip's ground when off: `fill-1`, or `raised` on a `fill-1`
    /// hunk head, where it would vanish.
    var ground: Color = Palette.fill1

    var body: some View {
        Text(verbatim: text)
            .font(on ? .style(.section) : .style(.meta))
            .foregroundStyle(on ? Palette.ink : Palette.dim)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(height: 18)
            .background(on ? Palette.fill2 : ground, in: Capsule())
            .fixedSize()
    }
}

/// “this hunk came from”: the turn, when, the harness and
/// model, the prompt, Show in Transcript.
private struct HunkSource: View {
    let diff: DiffModel
    let hunk: DiffHunk

    var body: some View {
        let turns = diff.turns(of: hunk)
        VStack(alignment: .leading, spacing: Space.s2) {
            Text("this hunk came from", comment: "Diff window: provenance").font(.style(.meta)).foregroundStyle(Palette.dim)
            ForEach(turns) { t in
                HStack(spacing: Space.s2) {
                    Text("turn \(t.number)", comment: "Diff window: a turn without a prompt").font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    Text(verbatim: facts(t)).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                }
                if !t.prompt.isEmpty {
                    Text("“\(t.prompt)”", comment: "Workspace card: the agent's last summary in quotes").font(.style(.body)).foregroundStyle(Palette.dim)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
            }
            Button { diff.jumpToTurn() } label: {
                HStack(spacing: Space.s2) {
                    Text("Show in Transcript", comment: "Diff window: provenance")
                    Text(verbatim: AppCommand.command(.jumpToTurn).key ?? "").foregroundStyle(Palette.dim)
                }
            }
            .controlSize(.small)
            .help(Text(verbatim: AppCommand.command(.jumpToTurn).tooltip))
        }
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .accessibilityElement(children: .contain)
    }

    /// “13:13 · Claude Code · Opus 5.5”.
    private func facts(_ t: DiffTurn) -> String {
        var parts: [String] = []
        if t.startedAt > 0 { parts.append(Date(timeIntervalSince1970: TimeInterval(t.startedAt) / 1000).formatted(date: .omitted, time: .shortened)) }
        if let s = diff.turnSession {
            parts.append(harnessName(s.harness))
            let model = s.modelName.isEmpty ? s.model : s.modelName
            if !model.isEmpty { parts.append(model) }
        }
        return parts.joined(separator: " · ")
    }
}
