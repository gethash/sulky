import SulkyKit
import SwiftUI
import UniformTypeIdentifiers

// Dragging projects and groups in the sidebar (ProjectTreeRow README, Drag
// and drop; board 204). The sidebar is a custom list, so SwiftUI draws no
// line between rows: each row measures the pointer's place and the sidebar
// draws the line (`DropLine`) or the target look (`DropTargetEdge`) itself.
// The rules of what a drop does live in SulkyKit (`SidebarDrop`,
// `ProjectArrangement`); this file is the pointer side.

/// What is dragged: a project row or a group header.
enum SidebarDragItem: Equatable {
    case project(String)
    case group(String)
}

/// A row's edge where a drop line is drawn.
struct DropSlot: Equatable {
    enum Row: Equatable {
        case project(String)
        case group(String)
        /// The foot of the list, under the last row.
        case tail
    }

    enum Edge { case top, bottom }

    var row: Row
    var edge: Edge = .top
}

/// What the pointer means right now: what the drop does and how it shows,
/// as a line or as a target.
struct DropFeedback: Equatable {
    /// The row that decided it, so leaving that row takes it away and
    /// leaves what a neighbour set.
    var owner: String
    var drop: SidebarDrop
    var slot: DropSlot?
    /// How many levels in the line is drawn: 1 inside a group.
    var level = 0
    /// The project row or group header drawn as `drop-target`.
    var target: DropSlot.Row?

    /// The line at an edge of a row, if it is where this feedback draws it.
    func line(at row: DropSlot.Row, _ edge: DropSlot.Edge) -> Int? {
        slot == DropSlot(row: row, edge: edge) ? level : nil
    }

    func targets(_ row: DropSlot.Row) -> Bool { target == row }
}

/// The drop destination of one row: asks the sidebar what the pointer
/// means, keeps it in `feedback` while the pointer is over the row, and
/// performs it on release.
struct SidebarDropDelegate: DropDelegate {
    let owner: String
    let dragging: () -> SidebarDragItem?
    let resolve: (SidebarDragItem, CGPoint) -> DropFeedback?
    @Binding var feedback: DropFeedback?
    let perform: (SidebarDragItem, SidebarDrop) -> Void

    func validateDrop(info: DropInfo) -> Bool {
        guard let item = dragging() else { return false }
        return resolve(item, info.location) != nil
    }

    func dropEntered(info: DropInfo) { update(info) }

    func dropUpdated(info: DropInfo) -> DropProposal? {
        update(info)
        return DropProposal(operation: feedback?.owner == owner ? .move : .cancel)
    }

    func dropExited(info: DropInfo) {
        if feedback?.owner == owner { feedback = nil }
    }

    func performDrop(info: DropInfo) -> Bool {
        defer { feedback = nil }
        guard let item = dragging(), let f = resolve(item, info.location) else { return false }
        perform(item, f.drop)
        return true
    }

    private func update(_ info: DropInfo) {
        guard let item = dragging() else { return }
        if let f = resolve(item, info.location) {
            if feedback != f { feedback = f }
        } else if feedback?.owner == owner {
            feedback = nil
        }
    }
}

extension View {
    /// A drop destination for the sidebar's drags, off while `enabled` is
    /// false (a search flattens the list).
    func sidebarDrop(owner: String, enabled: Bool = true, dragging: @escaping () -> SidebarDragItem?,
                     resolve: @escaping (SidebarDragItem, CGPoint) -> DropFeedback?, feedback: Binding<DropFeedback?>,
                     perform: @escaping (SidebarDragItem, SidebarDrop) -> Void) -> some View {
        onDrop(of: [.plainText], delegate: SidebarDropDelegate(owner: owner, dragging: enabled ? dragging : { nil }, resolve: resolve,
                                                              feedback: feedback, perform: perform))
    }

    /// The row indented to its level in the tree: a group's projects stand
    /// `group-indent` in, their workspaces with them.
    func treeIndent(_ level: Int) -> some View {
        padding(.leading, CGFloat(level) * Layout.groupIndent)
    }

    /// The drop line at an edge of this row, when `feedback` says so.
    func dropLine(_ feedback: DropFeedback?, at row: DropSlot.Row, _ edge: DropSlot.Edge) -> some View {
        overlay(alignment: edge == .top ? .top : .bottom) {
            if let level = feedback?.line(at: row, edge) {
                // Centred on the row's edge, in the 1 pt gap between rows.
                DropLine(indent: CGFloat(level) * Layout.groupIndent).offset(y: edge == .top ? -1 : 1)
            }
        }
    }
}

/// The lifted row a drag shows under the pointer: the name on `raised`
/// with the popover shadow.
struct DragPreview: View {
    let name: String

    var body: some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
            Text(verbatim: name).font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
        }
        .padding(.leading, 10).padding(.trailing, 12)
        .frame(height: 28)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: 8))
        .shadow(color: .black.opacity(0.18), radius: 8, y: 2)
        .padding(10)
    }
}
