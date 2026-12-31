import AppKit
import QuickLook
import SulkyKit
import SwiftUI

/// A file the person picked in a tree: Copy Path, ⌘O.
struct PickedFile: Equatable {
    let ref: String
    let repoID: String
    let repoPath: String
    /// Relative to the repo.
    let path: String

    var absolute: String { (repoPath as NSString).appendingPathComponent(path) }
}

/// A workspace's files as a tree (FileTree README): roots are its
/// repos, rows carry git's letter, +/−, and what only sulky knows – the
/// file the agent edits now, overlaps with other workspaces, copy_files.
/// Folders load one level at a time (`workspace.files`); folders that hold
/// changes open by themselves, a folder holding nothing but one folder
/// shows as one row with it (“src/cart”). Indent guides under each open
/// folder, the one holding the selection in `faint`.
///
/// Built on NSOutlineView: the system's selection, keyboard (↑↓, ←→ fold,
/// type to select) and an outline for VoiceOver. The pure `FileTree`
/// decides the rows; this view loads, keeps what is open and selected, and
/// draws each row in SwiftUI.
struct FileTreeView: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    /// The diff's files per repo (numstat, copy_files, untracked).
    let diffs: [RepoDiff]
    var scope: TreeScope = .base
    var filter = ""
    var changedOnly = false
    /// Absolute paths the agent edits in the running turn.
    var editing: Set<String> = []
    /// A click opens (the Diff window's list); else a click selects and
    /// ↩ or a double click opens (the Files browser).
    var clickOpens = false
    let open: (WorkspaceRepo, String) -> Void

    @State private var children: [String: [FileEntry]] = [:]
    @State private var expanded: Set<String> = []
    @State private var selected: String?
    @State private var quickLook: URL?
    /// Folder menu › Show Ignored Files: `workspace.files` with `ignored`.
    @State private var showIgnored = false

    static let indent: CGFloat = 16
    static let rowH: CGFloat = 24

    var body: some View {
        let tree = self.tree
        let rows = tree.visibleRows
        let holding = Set(rows.first { $0.id == selected }?.ancestors ?? [])
        FileOutline(rows: rows, expanded: expanded, selected: selected, rowHeight: Self.rowH,
                    content: { n in FileTreeRow(content: content(n, tree: tree, holding: holding)) },
                    actions: actions(tree))
            .quickLookPreview($quickLook)
            .onAppear(perform: start)
            .onChange(of: diffSignature) { reloadLoaded() }
            .accessibilityLabel(Text("Files of \(row.workspace.displayTitle)", comment: "File tree for VoiceOver"))
    }

    typealias Node = FileTree.Node

    /// The tree as computed from what is loaded now.
    private var tree: FileTree {
        FileTree(repos: row.workspace.repos, diffs: diffs, scope: scope, filter: filter, changedOnly: changedOnly, editing: editing,
                 conflicts: model.status?.conflicts[row.ref] ?? [], children: children, expanded: expanded)
    }

    // MARK: Rows

    /// What a row draws, from the tree's markers.
    private func content(_ n: Node, tree: FileTree, holding: Set<String>) -> FileTreeRow.Content {
        Self.content(n, tree: tree, holding: holding, expanded: expanded.contains(n.id), scope: scope)
    }

    /// What a row draws, from the tree's markers (shared with the files
    /// browser, which adds what the agent has seen).
    static func content(_ n: Node, tree: FileTree, holding: Set<String>, expanded: Bool, scope: TreeScope) -> FileTreeRow.Content {
        let l = tree.letter(n)
        let s = n.dir ? nil : tree.stat(n)
        let dim = tree.noGit(n.repo) || n.ignored
        var c = FileTreeRow.Content(name: n.name, dir: n.dir, root: n.root, depth: n.depth, expanded: expanded,
                                    guides: n.ancestors.map { holding.contains($0) }, dim: dim, letter: l)
        if n.root {
            c.note = tree.rootNote(n.repo)
        } else if n.ignored {
            c.ignoredCount = n.count
        } else if n.dir {
            c.count = dim ? 0 : tree.changedCount(n.repo, under: n.path)
        } else {
            c.editsNow = tree.editsNow(n)
            c.also = tree.also(n)
            // “also cart-tax · +6 −4”; copy_files and, in the
            // uncommitted scope, committed changes carry no numbers.
            c.stat = s.flatMap { l != "copy" && (scope == .base || $0.uncommitted) ? $0 : nil }
        }
        c.help = help(n, stat: s)
        c.voice = voice(n, letter: l, stat: s, tree: tree)
        return c
    }

    /// The renamed file's old path, else the row's path.
    private static func help(_ n: Node, stat s: FileStat?) -> String {
        if let s, !s.oldPath.isEmpty { return String(localized: "renamed from \(s.oldPath)", comment: "File tree tooltip") }
        return n.path.isEmpty ? n.repo.path : n.path
    }

    /// The outline says folder, level and expanded itself; the row adds
    /// what only the tree knows.
    private static func voice(_ n: Node, letter l: String, stat s: FileStat?, tree: FileTree) -> String {
        var parts = [n.name]
        if n.ignored {
            parts.append(String(localized: "ignored folder, \(n.count) files", comment: "File tree for VoiceOver: a folder git ignores"))
        } else if n.dir {
            parts.append(String(localized: "folder", comment: "File tree for VoiceOver"))
            let c = tree.changedCount(n.repo, under: n.path)
            if c > 0 { parts.append(String(localized: "\(c) changed files", comment: "File tree for VoiceOver")) }
        } else {
            if let w = Self.letterWord(l) { parts.append(w) }
            if let s {
                if s.added > 0 { parts.append(String(localized: "\(s.added) added", comment: "File tree for VoiceOver")) }
                if s.deleted > 0 { parts.append(String(localized: "\(s.deleted) removed", comment: "File tree for VoiceOver")) }
            }
            if tree.editsNow(n) { parts.append(String(localized: "the agent edits it now", comment: "File tree for VoiceOver")) }
            if let a = tree.also(n) { parts.append(a) }
        }
        return parts.joined(separator: ", ")
    }

    static func letterWord(_ l: String) -> String? {
        switch l {
        case "M": String(localized: "modified", comment: "git's letter in words")
        case "A": String(localized: "added", comment: "git's letter in words")
        case "U": String(localized: "untracked, new", comment: "git's letter in words")
        case "D": String(localized: "deleted", comment: "git's letter in words")
        case "R": String(localized: "renamed", comment: "git's letter in words")
        case "copy": String(localized: "copy_files, never committed", comment: "git's letter in words")
        case "": nil
        default: l
        }
    }

    // MARK: Menus

    /// A file's menu: Show Changes · Open in <editor> · Reveal in
    /// Finder · Copy Path · Add to Prompt · Ask the Agent About This File…
    private func menu(_ n: Node, tree: FileTree) -> [FileOutline.MenuEntry] {
        if n.dir { return folderMenu(n) }
        return Self.fileMenu(n, changed: !tree.letter(n).isEmpty, row: row, model: model, open: open)
    }

    /// A file's menu, shared with the files sidebar (without Copy
    /// Relative Path): nothing that deletes or discards.
    static func fileMenu(_ n: Node, changed: Bool, row: BoardRow, model: AppModel, relativePath: Bool = true,
                         open: @escaping (WorkspaceRepo, String) -> Void) -> [FileOutline.MenuEntry] {
        let external = row.session?.state == SessionState.external
        let absolute = Self.absolute(n)
        var out: [FileOutline.MenuEntry] = [
            .item(changed ? String(localized: "Show Changes", comment: "File tree menu") : String(localized: "Show Preview", comment: "File tree menu")) {
                open(n.repo, n.path)
            },
        ]
        // Left out, not dimmed, without an editor.
        if let name = model.editorAction.titleName {
            out.append(.item(String(localized: "Open in \(name)", comment: "Menu"), shortcut: AppCommand.command(.openInEditor).shortcut) {
                Task { await model.openInEditor(ref: row.ref, repo: n.repo.repoId, path: n.path) }
            })
        }
        if model.filesAreLocal {
            out.append(.item(String(localized: "Reveal in Finder", comment: "File tree menu")) { reveal(n) })
        }
        out += [
            .separator,
            .item(String(localized: "Copy Path", comment: "Menu"), shortcut: AppCommand.command(.copyPath).shortcut) { copy(absolute) },
        ]
        if relativePath {
            out.append(.item(String(localized: "Copy Relative Path", comment: "File tree menu")) { copy(n.path) })
        }
        // Nothing of the file is on this Mac to reveal; a copy can be made (board 611).
        if !model.filesAreLocal {
            out.append(.item(String(localized: "Save a Copy…", comment: "File tree menu: fetches a file of the daemon's machine and saves it here")) {
                model.saveCopy(ref: row.ref, repo: n.repo, path: n.path)
            })
        }
        out += [
            .separator,
            .item(String(localized: "Add to Prompt", comment: "File tree menu"), enabled: !external) {
                model.prefillComposer(ref: row.ref, attach: absolute)
            },
            .item(String(localized: "Ask the Agent About This File…", comment: "File tree menu"), enabled: !external) {
                model.prefillComposer(ref: row.ref, text: String(localized: "About \(n.repo.repoId.isEmpty ? n.path : repoShortName(n.repo.repoId) + "/" + n.path):", comment: "Composer prefill: Ask the Agent About This File…"))
            },
        ]
        return out
    }

    /// A folder's menu (FileTree README): ignored files on request, its path,
    /// Finder.
    private func folderMenu(_ n: Node) -> [FileOutline.MenuEntry] {
        var out: [FileOutline.MenuEntry] = [
            .item(String(localized: "Show Ignored Files", comment: "File tree menu"), on: showIgnored) {
                showIgnored.toggle()
                reloadLoaded()
            },
            .separator,
            .item(String(localized: "Copy Path", comment: "Menu"), shortcut: AppCommand.command(.copyPath).shortcut) { copy(absolute(n)) },
        ]
        if !n.path.isEmpty {
            out.append(.item(String(localized: "Copy Relative Path", comment: "File tree menu")) { copy(n.path) })
        }
        if model.filesAreLocal {
            out.append(.item(String(localized: "Reveal in Finder", comment: "File tree menu")) { reveal(n) })
        }
        return out
    }

    private func absolute(_ n: Node) -> String { Self.absolute(n) }
    private func reveal(_ n: Node) { Self.reveal(n) }
    private func copy(_ s: String) { Self.copy(s) }

    static func absolute(_ n: Node) -> String { (n.repo.path as NSString).appendingPathComponent(n.path) }

    static func reveal(_ n: Node) {
        NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: absolute(n))])
    }

    static func copy(_ s: String) {
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(s, forType: .string)
    }

    // MARK: Actions

    private func actions(_ tree: FileTree) -> FileOutline.Actions {
        FileOutline.Actions(
            select: { n in select(n) },
            setExpanded: { n, on in setExpanded(n, on) },
            click: { n in
                if clickOpens { activate(n) } else if n.dir { setExpanded(n, !expanded.contains(n.id)) }
            },
            doubleClick: { n in if !clickOpens, !n.dir { open(n.repo, n.path) } },
            activate: { n in activate(n) },
            quickLook: { n in
                guard !n.dir else { return false }
                guard model.filesAreLocal else {
                    model.quickLookRemote(ref: row.ref, repo: n.repo, path: n.path)
                    return true
                }
                quickLook = URL(fileURLWithPath: absolute(n))
                return true
            },
            menu: { n in menu(n, tree: tree) },
            url: { n in model.filesAreLocal ? URL(fileURLWithPath: absolute(n)) : nil },
            promise: model.filesAreLocal ? nil : { n in model.remoteDrag(ref: row.ref, repo: n.repo, path: n.path, dir: n.dir) })
    }

    private func select(_ n: Node?) {
        selected = n?.id
    }

    private func activate(_ n: Node) {
        if n.dir { setExpanded(n, !expanded.contains(n.id)) } else { open(n.repo, n.path) }
    }

    private func setExpanded(_ n: Node, _ on: Bool) {
        guard n.dir, on != expanded.contains(n.id) else { return }
        if on {
            expanded.insert(n.id)
            load(n.repo, dir: n.path)
        } else {
            expanded.remove(n.id)
        }
    }

    // MARK: Loading

    private var diffSignature: [FileStat] { diffs.flatMap(\.numstat) }

    /// Git roots open at first; folders that hold changes follow as they load.
    private func start() {
        if let staged = model.stagedFiles {
            children = staged
            expanded = Set(staged.keys)
            return
        }
        for repo in row.workspace.repos where expanded.isEmpty || !children.keys.contains(FileTree.key(repo.path, "")) {
            let id = FileTree.key(repo.path, "")
            if !tree.noGit(repo) { expanded.insert(id) }
            load(repo, dir: "")
        }
    }

    private func load(_ repo: WorkspaceRepo, dir: String) {
        guard model.stagedFiles == nil else { return }
        let ref = row.ref
        Task {
            guard let list = try? await model.client.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: ref, repo: repo.repoId, dir: dir, ignored: showIgnored)),
                  ref == row.ref else { return }
            children[FileTree.key(repo.path, dir)] = list.entries
            // One tree for the whole pass: its build sorts the loaded
            // folders' listings, and nothing below changes while it runs.
            let tree = self.tree
            // Folders that hold changes open by themselves.
            for e in list.entries where e.dir && tree.changedCount(repo, under: e.path) > 0 {
                let id = FileTree.key(repo.path, e.path)
                if !expanded.contains(id), children[id] == nil {
                    expanded.insert(id)
                    load(repo, dir: e.path)
                }
            }
            // Compact folders: a folder holding one folder shows as one row
            // with it, so that one is listed too.
            if let only = tree.soleFolder(repo, dir: dir), children[FileTree.key(repo.path, only.path)] == nil {
                load(repo, dir: only.path)
            }
        }
    }

    /// The diff changed: the loaded folders' statuses are read again.
    private func reloadLoaded() {
        guard model.stagedFiles == nil else { return }
        for key in children.keys {
            let parts = key.split(separator: "\u{0}", omittingEmptySubsequences: false)
            guard parts.count == 2, let repo = row.workspace.repos.first(where: { $0.path == String(parts[0]) }) else { continue }
            load(repo, dir: String(parts[1]))
        }
    }
}

/// One row of the tree, drawn in SwiftUI inside the outline's cell: the
/// chevron, icon, name and what sits at the right edge.
struct FileTreeRow: View {
    struct Content: Equatable {
        var name: String
        var dir: Bool
        var root: Bool
        var depth: Int
        var expanded: Bool
        /// One per open folder above, outermost first: whether it holds the
        /// selection (its guide in `faint`).
        var guides: [Bool]
        /// A folder without git: dimmed, no markers.
        var dim: Bool
        var letter: String
        var stat: FileStat?
        var also: String?
        var editsNow = false
        /// A root's “3 changed”, “no git”.
        var note = ""
        /// A folder's changed files.
        var count = 0
        var help = ""
        var voice = ""
        /// The files browser: the agent read the file this
        /// session (`eye`), or it changed after it read it.
        var read = false
        var stale = false
        /// The folder in `dim` after the name (the Agent lens's flat list).
        var detail = ""
        /// An ignored folder's file count (“ignored · 1,284”).
        var ignoredCount: Int? = nil
        /// From the outline's edge to a top-level chevron, and from the
        /// trailing marks to the other edge: the files sidebar puts both
        /// on its text line.
        var lead: CGFloat = 4
        var trail: CGFloat = 6
    }

    let content: Content

    var body: some View {
        let c = content
        HStack(spacing: 5) {
            Group {
                if c.dir {
                    // The outline's own disclosure triangle is hidden: this
                    // chevron keeps the look of the boards.
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                        .rotationEffect(.degrees(c.expanded ? 90 : 0))
                } else {
                    Color.clear
                }
            }
            .frame(width: 10)
            .foregroundStyle(Palette.dim)
            Image(systemName: c.dir ? "folder" : "doc").font(.system(size: 11)).foregroundStyle(Palette.dim)
            Text(verbatim: c.name)
                .font(c.root ? .style(.bodyMedium) : .style(.body))
                .foregroundStyle(c.dim ? Palette.dim : Palette.ink)
                .strikethrough(c.letter == "D")
                .lineLimit(1)
                .truncationMode(.middle)
                .layoutPriority(1)
            if !c.detail.isEmpty {
                Text(verbatim: c.detail).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            }
            Spacer(minLength: 6)
            trailing
        }
        .padding(.leading, CGFloat(c.depth) * FileTreeView.indent + c.lead)
        .padding(.trailing, c.trail)
        .frame(height: FileTreeView.rowH)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(alignment: .leading) {
            // Indent guides: a hairline under each open folder's chevron.
            ZStack(alignment: .leading) {
                ForEach(Array(c.guides.enumerated()), id: \.offset) { level, holds in
                    Rectangle()
                        .fill(holds ? Palette.faint : Palette.lineStrong)
                        .frame(width: 1)
                        .offset(x: CGFloat(level) * FileTreeView.indent + c.lead + 4.5)
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: c.voice))
    }

    @ViewBuilder private var trailing: some View {
        let c = content
        if c.root {
            Text(verbatim: c.note).font(.style(.meta)).foregroundStyle(Palette.dim)
        } else if let n = c.ignoredCount {
            Text("ignored · \(n)", comment: "File tree: a folder git ignores, counted instead of listed").font(.style(.meta)).foregroundStyle(Palette.dim)
                .monospacedDigit()
        } else if c.dir {
            if c.count > 0 { Text(verbatim: "\(c.count)").font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit() }
        } else {
            HStack(spacing: 6) {
                if c.editsNow { Dot(color: Palette.green) }
                if c.read || c.stale {
                    ReadMark(stale: c.stale)
                }
                // Narrow: the file's name stays whole, the numbers too; the
                // note gives way first.
                if let a = c.also {
                    Text(verbatim: c.stat == nil ? a : a + " ·").font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.tail)
                }
                if let s = c.stat { Self.numberRuns(s).text.font(.style(.meta)).monospacedDigit().fixedSize() }
                if !c.letter.isEmpty {
                    // Git's letter in SF Pro 11, dim – mono is for code only.
                    Text(verbatim: c.letter).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(minWidth: c.letter.count > 1 ? nil : 10, alignment: .trailing)
                }
            }
        }
    }

    static func numberRuns(_ s: FileStat) -> TextRuns {
        var runs = TextRuns()
        if s.binary { runs.add(String(localized: "binary", comment: "Inspector"), Palette.dim) }
        if s.added > 0 { runs.add("+\(s.added)", Palette.add) }
        if s.added > 0, s.deleted > 0 { runs.add(" ", Palette.dim) }
        if s.deleted > 0 { runs.add("−\(s.deleted)", Palette.del) }
        return runs
    }
}

// MARK: - Outline

/// The tree's rows in an NSOutlineView. Its items are the visible rows
/// (a folder's children are the rows whose last ancestor it is), so the
/// outline holds what `FileTree` computed and nothing else; open folders
/// and the selection follow the SwiftUI state, and what the person does in
/// the outline goes back through `actions`.
///
/// It does not scroll: it is as tall as its rows and lives in the
/// Files browser's and the Diff window's scroll views, as the SwiftUI tree did.
struct FileOutline: NSViewRepresentable {
    let rows: [FileTree.Node]
    let expanded: Set<String>
    let selected: String?
    let rowHeight: CGFloat
    let content: (FileTree.Node) -> FileTreeRow
    let actions: Actions
    /// Names the outline for the key routing (the files browser's tree
    /// takes `1`–`4` and ⌥↩, the Diff window's does not).
    var outlineID: String? = nil

    struct Actions {
        let select: (FileTree.Node?) -> Void
        /// The outline folded or unfolded a folder (←→, ⌥-click).
        let setExpanded: (FileTree.Node, Bool) -> Void
        let click: (FileTree.Node) -> Void
        let doubleClick: (FileTree.Node) -> Void
        /// ↩.
        let activate: (FileTree.Node) -> Void
        /// Space; false when there is nothing to look at.
        let quickLook: (FileTree.Node) -> Bool
        let menu: (FileTree.Node) -> [MenuEntry]
        /// What a drag carries: the file's URL; nil: no drag (the daemon's
        /// files are on another machine, so no URL here names them).
        let url: (FileTree.Node) -> URL?
        /// What a drag carries instead of a URL when the daemon's files are
        /// on another machine: a promise, fetched at the drop (board 611).
        var promise: ((FileTree.Node) -> NSPasteboardWriting?)? = nil
        /// Keys before the outline's own (the files browser's lenses); true
        /// when taken. The selected row, if any.
        var key: ((NSEvent, FileTree.Node?) -> Bool)? = nil
    }

    enum MenuEntry {
        case item(String, shortcut: Shortcut? = nil, on: Bool = false, enabled: Bool = true, action: () -> Void)
        case separator
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> OutlineContainer {
        let box = OutlineContainer(frame: .zero)
        let o = box.outline
        let c = context.coordinator
        o.dataSource = c
        o.delegate = c
        o.target = c
        o.action = #selector(Coordinator.clicked(_:))
        o.doubleAction = #selector(Coordinator.doubleClicked(_:))
        o.onKey = { [weak c] e in c?.key(e) ?? false }
        if let outlineID { o.identifier = NSUserInterfaceItemIdentifier(outlineID) }
        let menu = NSMenu()
        menu.delegate = c
        o.menu = menu
        c.outline = o
        return box
    }

    func updateNSView(_ box: OutlineContainer, context: Context) {
        context.coordinator.update(self)
        box.height = CGFloat(rows.count) * rowHeight
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: OutlineContainer, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 240, height: CGFloat(rows.count) * rowHeight)
    }

    /// An outline item: one visible row and the visible rows under it.
    /// NSOutlineView keeps items by identity, so they are rebuilt only when
    /// the rows change.
    final class Item: NSObject {
        var node: FileTree.Node
        var kids: [Item] = []
        init(_ node: FileTree.Node) { self.node = node }
    }

    final class Coordinator: NSObject, NSOutlineViewDataSource, NSOutlineViewDelegate, NSMenuDelegate {
        var parent: FileOutline?
        weak var outline: OutlineView?
        private var roots: [Item] = []
        private var byID: [String: Item] = [:]
        private var ids: [String] = []
        /// Set while the outline is brought in line with the state, so its
        /// notifications are not taken for the person's doing.
        private var syncing = false

        func update(_ p: FileOutline) {
            parent = p
            guard let o = outline else { return }
            syncing = true
            defer { syncing = false }
            let now = p.rows.map(\.id)
            if now != ids {
                build(p.rows)
                ids = now
                o.reloadData()
            } else {
                for n in p.rows { byID[n.id]?.node = n }
            }
            // Open folders, outermost first (the rows come in that order).
            for n in p.rows where n.dir {
                guard let item = byID[n.id] else { continue }
                let want = p.expanded.contains(n.id)
                if want, !o.isItemExpanded(item) { o.expandItem(item) } else if !want, o.isItemExpanded(item) { o.collapseItem(item) }
            }
            let row = p.selected.flatMap { byID[$0] }.map { o.row(forItem: $0) } ?? -1
            if row >= 0 {
                if o.selectedRow != row {
                    o.selectRowIndexes(IndexSet(integer: row), byExtendingSelection: false)
                    // Picked elsewhere (⌘P, a search hit): into view.
                    o.scrollRowToVisible(row)
                }
            } else if o.selectedRow >= 0 {
                o.deselectAll(nil)
            }
            // Rows whose markers changed (a letter, the green dot, the
            // guides of the selection) draw again without a reload.
            for r in 0..<o.numberOfRows {
                guard let item = o.item(atRow: r) as? Item, let cell = o.view(atColumn: 0, row: r, makeIfNecessary: false) as? Cell else { continue }
                cell.show(p.content(item.node))
            }
        }

        private func build(_ rows: [FileTree.Node]) {
            var items: [String: Item] = [:]
            var top: [Item] = []
            for n in rows {
                let item = Item(n)
                items[n.id] = item
                if let up = n.ancestors.last, let parent = items[up] { parent.kids.append(item) } else { top.append(item) }
            }
            roots = top
            byID = items
        }

        // MARK: Data

        func outlineView(_ outlineView: NSOutlineView, numberOfChildrenOfItem item: Any?) -> Int {
            (item as? Item)?.kids.count ?? roots.count
        }

        func outlineView(_ outlineView: NSOutlineView, child index: Int, ofItem item: Any?) -> Any {
            (item as? Item)?.kids[index] ?? roots[index]
        }

        /// Folders fold even before they are listed: lazy folders load on
        /// opening.
        func outlineView(_ outlineView: NSOutlineView, isItemExpandable item: Any) -> Bool {
            (item as? Item)?.node.dir ?? false
        }

        func outlineView(_ outlineView: NSOutlineView, viewFor tableColumn: NSTableColumn?, item: Any) -> NSView? {
            guard let item = item as? Item, let p = parent else { return nil }
            let cell = outlineView.makeView(withIdentifier: Cell.id, owner: nil) as? Cell ?? Cell()
            cell.identifier = Cell.id
            cell.show(p.content(item.node))
            return cell
        }

        func outlineView(_ outlineView: NSOutlineView, rowViewForItem item: Any) -> NSTableRowView? { RowView() }

        func outlineView(_ outlineView: NSOutlineView, heightOfRowByItem item: Any) -> CGFloat { parent?.rowHeight ?? 24 }

        /// Type to select: the next row whose name starts with what was typed.
        func outlineView(_ outlineView: NSOutlineView, typeSelectStringFor tableColumn: NSTableColumn?, item: Any) -> String? {
            (item as? Item)?.node.name
        }

        func outlineView(_ outlineView: NSOutlineView, pasteboardWriterForItem item: Any) -> (any NSPasteboardWriting)? {
            guard let item = item as? Item, let p = parent, !item.node.root else { return nil }
            if let promise = p.actions.promise { return promise(item.node) }
            return p.actions.url(item.node).map { $0 as NSURL }
        }

        // MARK: What the person does

        func outlineViewSelectionDidChange(_ notification: Foundation.Notification) {
            guard !syncing, let o = outline, let p = parent else { return }
            p.actions.select((o.item(atRow: o.selectedRow) as? Item)?.node)
        }

        func outlineViewItemDidExpand(_ notification: Foundation.Notification) {
            guard !syncing, let item = notification.userInfo?["NSObject"] as? Item else { return }
            parent?.actions.setExpanded(item.node, true)
        }

        func outlineViewItemDidCollapse(_ notification: Foundation.Notification) {
            guard !syncing, let item = notification.userInfo?["NSObject"] as? Item else { return }
            parent?.actions.setExpanded(item.node, false)
        }

        @objc func clicked(_ sender: Any?) {
            // The second click of a double click is the double click's.
            guard (NSApp.currentEvent?.clickCount ?? 1) == 1, let node = clickedNode else { return }
            parent?.actions.click(node)
        }

        @objc func doubleClicked(_ sender: Any?) {
            guard let node = clickedNode else { return }
            parent?.actions.doubleClick(node)
        }

        private var clickedNode: FileTree.Node? {
            guard let o = outline, o.clickedRow >= 0 else { return nil }
            return (o.item(atRow: o.clickedRow) as? Item)?.node
        }

        private var selectedNode: FileTree.Node? {
            guard let o = outline, o.selectedRow >= 0 else { return nil }
            return (o.item(atRow: o.selectedRow) as? Item)?.node
        }

        /// ↩ opens, Space looks; everything else is the outline's.
        func key(_ e: NSEvent) -> Bool {
            if let hook = parent?.actions.key, hook(e, selectedNode) { return true }
            guard e.modifierFlags.intersection(.deviceIndependentFlagsMask).subtracting([.numericPad, .function]).isEmpty,
                  let node = selectedNode, let p = parent else { return false }
            switch e.keyCode {
            case 36, 76:
                p.actions.activate(node)
                return true
            case 49:
                return p.actions.quickLook(node)
            default:
                return false
            }
        }

        func menuNeedsUpdate(_ menu: NSMenu) {
            menu.removeAllItems()
            guard let node = clickedNode, let p = parent else { return }
            for entry in p.actions.menu(node) {
                switch entry {
                case .separator:
                    menu.addItem(.separator())
                case .item(let title, let shortcut, let on, let enabled, let action):
                    let item = NSMenuItem(title: title, action: #selector(menuFired(_:)), keyEquivalent: "")
                    item.target = self
                    item.representedObject = MenuAction(action)
                    item.state = on ? .on : .off
                    item.isEnabled = enabled
                    // The shortcut only shows: the command menus own it.
                    if let shortcut, case .char(let c) = shortcut.key {
                        item.keyEquivalent = String(c).lowercased()
                        item.keyEquivalentModifierMask = Self.flags(shortcut.modifiers)
                    }
                    menu.addItem(item)
                }
            }
        }

        @objc func menuFired(_ sender: NSMenuItem) {
            (sender.representedObject as? MenuAction)?.run()
        }

        private static func flags(_ m: EventModifiers) -> NSEvent.ModifierFlags {
            var f: NSEvent.ModifierFlags = []
            if m.contains(.command) { f.insert(.command) }
            if m.contains(.option) { f.insert(.option) }
            if m.contains(.shift) { f.insert(.shift) }
            if m.contains(.control) { f.insert(.control) }
            return f
        }
    }

    /// Holds the outline at the height of its rows.
    final class OutlineContainer: NSView {
        let outline = OutlineView()
        var height: CGFloat = 0 {
            didSet { if height != oldValue { invalidateIntrinsicContentSize() } }
        }

        override init(frame: NSRect) {
            super.init(frame: frame)
            let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("name"))
            column.resizingMask = .autoresizingMask
            outline.addTableColumn(column)
            outline.outlineTableColumn = column
            outline.headerView = nil
            outline.style = .plain
            outline.backgroundColor = .clear
            outline.intercellSpacing = .zero
            outline.indentationPerLevel = 0
            outline.focusRingType = .none
            outline.allowsTypeSelect = true
            outline.allowsMultipleSelection = false
            outline.allowsEmptySelection = true
            outline.autoresizesOutlineColumn = false
            outline.columnAutoresizingStyle = .uniformColumnAutoresizingStyle
            outline.setDraggingSourceOperationMask(.copy, forLocal: false)
            outline.setAccessibilityLabel(String(localized: "Files", comment: "Inspector tab"))
            addSubview(outline)
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

        override var isFlipped: Bool { true }

        override var intrinsicContentSize: NSSize { NSSize(width: NSView.noIntrinsicMetric, height: height) }

        override func layout() {
            super.layout()
            outline.frame = bounds
            outline.tableColumns.first?.width = bounds.width
        }
    }

    final class OutlineView: NSOutlineView {
        var onKey: ((NSEvent) -> Bool)?

        override func keyDown(with event: NSEvent) {
            if onKey?(event) == true { return }
            super.keyDown(with: event)
        }

        /// The disclosure triangle is the row's own chevron (the boards'
        /// look); ←→ and VoiceOver still fold through the outline.
        override func frameOfOutlineCell(atRow row: Int) -> NSRect { .zero }

        /// Without a scroll view of its own the outline would make only the
        /// rows it thinks are visible; the scroll view around it is
        /// SwiftUI's, so every row is made (folders load lazily, so the
        /// rows stay few).
        override var visibleRect: NSRect { bounds }
    }

    /// A row's cell: the SwiftUI row in a hosting view that lets clicks
    /// through to the outline (selection, double click, drag, menu).
    final class Cell: NSTableCellView {
        static let id = NSUserInterfaceItemIdentifier("FileTreeCell")
        private var host: Host?

        func show(_ row: FileTreeRow) {
            toolTip = row.content.help
            if let host {
                if host.rootView.content != row.content { host.rootView = row }
                return
            }
            let h = Host(rootView: row)
            h.sizingOptions = []
            h.translatesAutoresizingMaskIntoConstraints = false
            addSubview(h)
            NSLayoutConstraint.activate([
                h.leadingAnchor.constraint(equalTo: leadingAnchor),
                h.trailingAnchor.constraint(equalTo: trailingAnchor),
                h.topAnchor.constraint(equalTo: topAnchor),
                h.bottomAnchor.constraint(equalTo: bottomAnchor),
            ])
            host = h
        }
    }

    final class Host: NSHostingView<FileTreeRow> {
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    /// The selection as the app draws it everywhere (`fill-2`, rounded).
    final class RowView: NSTableRowView {
        override func drawSelection(in dirtyRect: NSRect) {
            guard selectionHighlightStyle != .none else { return }
            (NSColor(named: "fill-2") ?? .unemphasizedSelectedContentBackgroundColor).setFill()
            NSBezierPath(roundedRect: bounds, xRadius: 6, yRadius: 6).fill()
        }
    }

    /// What a menu item runs, carried as its represented object.
    final class MenuAction: NSObject {
        let run: () -> Void
        init(_ run: @escaping () -> Void) { self.run = run }
    }
}

extension AppModel {
    /// The files the agent edits right now in the shown session's running
    /// turn (the 6 pt green dot): an edit call still pending or in
    /// progress. A finished edit of the turn has no dot.
    var editingNow: Set<String> { turnEdits.editing }

    /// The running turn's edits: the files an edit call is changing right
    /// now, and those whose edit call finished (the Agent lens lists them
    /// as edited under Now).
    var turnEdits: (editing: Set<String>, edited: Set<String>) {
        guard session.turnRunning, session.row?.ref == selectedRef else { return ([], []) }
        return Self.turnEdits(session.entries)
    }

    /// `turnEdits` from a transcript: the entries after its last prompt.
    /// A call counts as running while its status is pending or in
    /// progress, as the step trail says “Running”; a failed one edited
    /// nothing.
    static func turnEdits(_ entries: [Entry]) -> (editing: Set<String>, edited: Set<String>) {
        var editing: Set<String> = [], edited: Set<String> = []
        for e in entries.reversed().prefix(while: { $0.kind != "prompt" }) where e.kind == "tool_call" && e.toolKind == "edit" {
            switch e.toolStatus {
            case "pending", "in_progress": editing.formUnion(e.files.map(\.path))
            case "failed": continue
            default: edited.formUnion(e.files.map(\.path))
            }
        }
        return (editing, edited.subtracting(editing))
    }

    /// `turnEdits` by whose call it was: "" the agent's, else the
    /// subagent's id (`Entry.subagent`), for the Agent lens's sections.
    var turnEditsByCaller: [String: (editing: Set<String>, edited: Set<String>)] {
        guard session.turnRunning, session.row?.ref == selectedRef else { return [:] }
        let calls = Dictionary(grouping: session.entries.reversed().prefix { $0.kind != "prompt" }.filter { $0.kind == "tool_call" }, by: \.subagent)
        return calls.mapValues { Self.turnEdits(Array($0.reversed())) }
    }
}
