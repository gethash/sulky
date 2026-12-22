import AppKit
import SulkyKit
import SwiftUI

/// The project folder in the sidebar (ProjectTreeRow README, board 205):
/// the project row is the folder, so a click or ↩ on it opens main's view
/// and the selection stays on the project row.
extension AppModel {
    /// A project's main workspace, the folder itself.
    func mainRow(of project: String) -> BoardRow? {
        status?.rows.first { $0.project.id == project && $0.workspace.isMain }
    }

    /// Main has a conversation: its own row stands in the tree, and Clear
    /// Folder Conversation… is offered.
    func folderHasConversation(_ project: String) -> Bool {
        mainRow(of: project)?.session != nil
    }

    /// The workspace a project row selects while the detail follows it:
    /// the folder, else the first workspace.
    func selectedRefOfProject(_ id: String) -> String? {
        let rows = (status?.rows ?? []).filter { $0.project.id == id && !justArchived.contains($0.ref) }
        return (rows.first { $0.workspace.isMain } ?? rows.first)?.ref
    }

    /// A click or ↩ on a project row, Open Folder: main's view in the
    /// Inbox, as a click on main's own row opens it
    /// (`openTreeRow(.workspace(mainRef))`), and the selection on the
    /// project row. `focusComposer` is Prompt in Folder…. Without a main
    /// workspace there is no folder: the project's detail opens.
    func openFolder(of project: String, focusComposer: Bool = false) {
        guard let main = mainRow(of: project) else {
            selection = .project(project)
            openProjectDetail()
            return
        }
        multi.clear()
        openTreeRow(.workspace(main.ref))
        selection = .project(project)
        if focusComposer { NotificationCenter.default.post(name: .focusComposer, object: nil) }
    }

    /// The project row carries the selection: it was chosen, or main's view
    /// shows without a row of its own (a fresh folder opened from the Board
    /// or a jump).
    func projectRowSelected(_ project: String) -> Bool {
        if selection == .project(project) { return true }
        guard case .entry(let ref)? = selection, let row = row(for: ref), row.project.id == project, row.workspace.isMain,
              !FolderRow.shows(kind: row.workspace.kind, hasSession: row.session != nil) else { return false }
        return treeRef == ref || entry(for: ref) == nil
    }

    /// A workspace that works in the same folder, as “shares the folder
    /// with …” names it: the folder's own workspace by its agent, as
    /// “shares the folder with Your folder” would say the folder shares
    /// itself.
    func sharerName(_ ref: String) -> String {
        if row(for: ref)?.workspace.isMain == true {
            return String(localized: "your folder's agent", comment: "Shares the folder with …: the agent working in the project folder itself (main)")
        }
        return title(of: ref)
    }

    /// Clear Folder Conversation…: today's archive of main, in the same
    /// sheet, worded for the folder. Only while main has a conversation.
    func askClearFolder(_ project: String) {
        guard isOnline, folderHasConversation(project), let main = mainRow(of: project) else { return }
        archiveRef = main.ref
    }
}
