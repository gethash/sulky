import Foundation
import SulkyKit

/// What a tab beside Chat shows: a file's preview, a
/// file's patch against its base, one commit's patch, or what one turn
/// did to one file (the Timeline's Diff with Previous on an agent's edit). `repo` names the repo as the daemon does – its id
/// (`WorkspaceRepo.repoId`, “shop/web”), its short name (“web”) or its
/// path; `FileBrowserModel.resolve(repo:)` finds it among the workspace's
/// repos.
enum FileTab: Hashable {
    case file(repo: String, path: String)
    case filePatch(repo: String, path: String)
    case commit(repo: String, sha: String)
    /// The turn ended at `seq` of `session`, its patch of `path`; `turn` is
    /// the turn's number for the head (0: not known).
    case turn(repo: String, path: String, session: String, seq: Int, turn: Int)

    var repo: String {
        switch self {
        case .file(let r, _), .filePatch(let r, _), .commit(let r, _), .turn(let r, _, _, _, _): r
        }
    }

    /// The file a file, patch or turn tab shows; nil for a commit.
    var path: String? {
        switch self {
        case .file(_, let p), .filePatch(_, let p), .turn(_, let p, _, _, _): p
        case .commit: nil
        }
    }

    var isPatch: Bool { if case .filePatch = self { true } else { false } }

    /// A file's preview and its patch are one tab whose File | Diff vs
    /// main capsule switches between them: they share this.
    var slot: String {
        switch self {
        case .file(let r, let p), .filePatch(let r, let p): "f\u{0}" + r + "\u{0}" + p
        case .commit(let r, let s): "c\u{0}" + r + "\u{0}" + s
        case .turn(let r, let p, let s, let seq, _): "t\u{0}" + r + "\u{0}" + p + "\u{0}" + s + "\u{0}\(seq)"
        }
    }

    /// The tab's name: the file's, or the commit's short sha.
    var title: String {
        switch self {
        case .file(_, let p), .filePatch(_, let p), .turn(_, let p, _, _, _): (p as NSString).lastPathComponent
        case .commit(_, let s): String(s.prefix(7))
        }
    }

    /// The same file as the other kind (File ↔ Diff vs main); a commit
    /// stays itself.
    var toggled: FileTab {
        switch self {
        case .file(let r, let p): .filePatch(repo: r, path: p)
        case .filePatch(let r, let p): .file(repo: r, path: p)
        case .commit, .turn: self
        }
    }
}

/// The tab row of one workspace: Chat, then the tabs in the
/// order they opened. At most one of them is the preview tab, which the
/// next single click replaces (its name in italics); a double click, an
/// edit (⌥↩) or a click on the tab keeps it. Pure, so the rules are tested
/// without a view.
struct FileTabs: Equatable {
    private(set) var tabs: [FileTab] = []
    /// The tab a single click replaces; one of `tabs`.
    private(set) var preview: FileTab?
    /// The tab in front; nil: Chat.
    private(set) var active: FileTab?

    /// The row shows only while a file is open.
    var isEmpty: Bool { tabs.isEmpty }

    /// Opens `tab` in front. One already open for the same file (or
    /// commit) is brought forward and takes the asked kind; `keep` keeps it.
    /// Otherwise a single click (`keep: false`) replaces the preview tab in
    /// its place, a kept one is added at the end.
    mutating func open(_ tab: FileTab, keep: Bool) {
        if let i = tabs.firstIndex(where: { $0.slot == tab.slot }) {
            let wasPreview = preview == tabs[i]
            tabs[i] = tab
            if wasPreview { preview = keep ? nil : tab }
            active = tab
            return
        }
        if !keep, let p = preview, let i = tabs.firstIndex(of: p) {
            tabs[i] = tab
            preview = tab
        } else {
            tabs.append(tab)
            if !keep { preview = tab }
        }
        active = tab
    }

    /// Keeps a tab (the active one when nil): the next click opens beside it.
    mutating func keep(_ tab: FileTab? = nil) {
        guard let t = tab ?? active, preview == t else { return }
        preview = nil
    }

    /// Closes a tab (the active one when nil); the one before it comes to
    /// the front, else the one after it, else Chat.
    mutating func close(_ tab: FileTab? = nil) {
        guard let t = tab ?? active, let i = tabs.firstIndex(of: t) else { return }
        tabs.remove(at: i)
        if preview == t { preview = nil }
        guard active == t else { return }
        active = tabs.isEmpty ? nil : tabs[max(0, i - 1)]
    }

    /// Brings an open tab to the front; nil shows Chat (Esc).
    mutating func show(_ tab: FileTab?) {
        guard let tab else { active = nil; return }
        if tabs.contains(tab) { active = tab }
    }
}

/// A commit's tab against a daemon older than `workspace.diff` scope
/// "commit": it rejects the scope as unknown (invalid params).
struct CommitPatchUnavailable: LocalizedError {
    var errorDescription: String? {
        String(localized: "This daemon cannot show one commit's patch yet.", comment: "Files: a commit's tab while the daemon serves no patch of a single commit")
    }

    /// The daemon's answer to a scope it does not know: `unknown_scope`,
    /// or, from daemons released before that id, the words alone.
    static func olderDaemon(_ error: any Error) -> Bool {
        guard case .rpc(let e) = SulkyError(error) else { return false }
        return e.isMethodNotFound || (e.code == RPCCode.invalidParams
            && (e.errorMessage?.id == "unknown_scope" || e.message.hasPrefix("unknown scope")))
    }
}

/// The window's columns as its width allows: below 1,180 pt
/// the files sidebar closes first; opening it there hides the left
/// sidebar, and showing the left sidebar there closes files. The middle
/// keeps its width.
enum FilesLayout {
    static let narrowWidth: CGFloat = 1180
    static let minWidth: CGFloat = 260
    static let maxWidth: CGFloat = 420

    /// What just changed.
    enum Change { case width, files, sidebar }

    /// Which of the two sidebars stay open after `change`.
    static func resolve(width: CGFloat, files: Bool, sidebar: Bool, change: Change) -> (files: Bool, sidebar: Bool) {
        guard width > 0, width < narrowWidth, files, sidebar else { return (files, sidebar) }
        switch change {
        case .files: return (true, false)
        case .width, .sidebar: return (false, true)
        }
    }
}
