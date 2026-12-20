import SulkyKit
import SwiftUI

/// A project in the sidebar's tree (ProjectTreeRow): a
/// chevron that folds it, its name, and on the trailing side the 7 pt dot
/// of its most urgent state beside its words with counts (“2 wait · 1
/// working”). No marks: one dot, beside the word it belongs to.
struct ProjectTreeRow: View {
    let name: String
    let rollup: ProjectRollup
    var folded = false
    var selected = false
    /// A dragged project would land on this row: a group of the two.
    var dropTarget = false
    var density: Density = .regular
    var fold: () -> Void = {}

    var body: some View {
        HStack(spacing: Space.s2) {
            Button(action: fold) {
                Image(systemName: "chevron.right")
                    .font(.system(size: 9, weight: .semibold))
                    .rotationEffect(.degrees(folded ? 0 : 90))
                    .frame(width: 10, height: 10)
                    .contentShape(Rectangle().inset(by: -6))
            }
            .buttonStyle(.plain)
            .foregroundStyle(Palette.dim)
            .accessibilityHidden(true)
            Text(verbatim: name)
                .font(.style(.body))
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: Space.s2)
            if let state = rollup.state, !rollup.counts.isEmpty {
                HStack(spacing: 5) {
                    StateDot(state: state)
                    Text(verbatim: rollup.words)
                        .font(.style(.meta))
                        .monospacedDigit()
                        .foregroundStyle(Palette.dim)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .layoutPriority(-1)
            }
        }
        .padding(.horizontal, Space.s2)
        .frame(minHeight: density.oneLine)
        .background(selected || dropTarget ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .modifier(DropTargetEdge(on: dropTarget))
        .contentShape(Rectangle())
        .help(Text(verbatim: [name, rollup.words, rollup.facts].filter { !$0.isEmpty }.joined(separator: " · ")))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
        .accessibilityValue(folded ? Text("collapsed", comment: "Sidebar tree for VoiceOver: a folded project")
                                   : Text("expanded", comment: "Sidebar tree for VoiceOver: an open project"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction(named: folded ? Text("Expand", comment: "Sidebar tree: VoiceOver action") : Text("Collapse", comment: "Sidebar tree: VoiceOver action"), fold)
    }

    /// “shop, project, 1 waits, 2 working, 1 idle, PR 2 · run :10040”.
    private var spoken: String {
        ([name, String(localized: "project", comment: "Sidebar tree for VoiceOver: what a row is")]
            + rollup.counts.map { ProjectRollup.word($0.group, $0.count) } + [rollup.facts].filter { !$0.isEmpty })
            .joined(separator: ", ")
    }
}

/// A workspace under its project in the tree: the state dot, its title,
/// the state word or age (“running 40s”, “approval”, “idle”). The short
/// name and folder are the tooltip.
struct TreeWorkspaceRow: View {
    /// How much further in a started workspace sits.
    static let indent: CGFloat = 16

    let title: String
    let state: String?
    let accessory: String
    var tooltip = ""
    var project = ""
    var selected = false
    var density: Density = .regular
    /// A workspace an agent started, one level under the workspace that
    /// started it: 16 pt further in, on the file tree's 1 pt
    /// `line-strong` guide under the starter's dot.
    var nested = false
    /// An archived workspace in its project's group: the
    /// title in `dim`, what VoiceOver hears given whole.
    var dim = false
    var voice: String? = nil
    /// A landed worktree row's quick archive: “Archive” takes the
    /// accessory's place while the pointer is over the row.
    var quickArchive: (() -> Void)? = nil

    @State private var hovering = false

    var body: some View {
        HStack(spacing: 9) {
            if let state { StateDot(state: state) } else { Dot(color: Palette.gray, size: Layout.dot, hollow: true) }
            Text(verbatim: title)
                .font(.style(.body))
                .foregroundStyle(dim ? Palette.dim : Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if hovering, let quickArchive {
                QuickArchiveButton(action: quickArchive)
            } else {
                Text(verbatim: accessory)
                    .font(.style(.meta))
                    .monospacedDigit()
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
        .padding(.leading, nested ? 26 + Self.indent : 26)
        .padding(.trailing, Space.s2)
        .frame(minHeight: density.oneLine)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .overlay(alignment: .leading) {
            if nested {
                // Through the row and the 1 pt gap to the next, so the
                // guide reads as one line.
                Rectangle().fill(Palette.lineStrong).frame(width: 1)
                    .padding(.bottom, -1)
                    .padding(.leading, 26 + Layout.dot / 2 - 0.5)
                    .accessibilityHidden(true)
            }
        }
        .contentShape(Rectangle())
        .onHover { hovering = $0 }
        .help(Text(verbatim: tooltip))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(voice.map { Text(verbatim: $0) } ?? Text("\(title), \(accessory), in \(project)", comment: "Sidebar tree for VoiceOver: a workspace, its state and its project"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}

/// A project's archived workspaces, folded at the end of its tree: one
/// level in like a workspace, the chevron in the dot's column and
/// “Archived · 7” in `dim`. → or a click unfolds it.
struct ArchivedGroupRow: View {
    let count: String
    var folded = true
    var selected = false
    var density: Density = .regular
    var toggle: () -> Void = {}

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: "chevron.right")
                .font(.system(size: 9, weight: .semibold))
                .rotationEffect(.degrees(folded ? 0 : 90))
                .frame(width: Layout.dot + 3, height: 10)
                .foregroundStyle(Palette.dim)
                .accessibilityHidden(true)
            Text("Archived · \(count)", comment: "Sidebar tree: a project's folded group of archived workspaces and how many")
                .font(.style(.body))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.leading, 26 - 2)
        .padding(.trailing, Space.s2)
        .frame(minHeight: density.oneLine)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .onTapGesture(perform: toggle)
        .help(Text("\(count) archived workspaces · ↩ or → shows them", comment: "Sidebar tree: the archived group's tooltip"))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Archived workspaces, \(count)", comment: "Sidebar tree for VoiceOver: the archived group"))
        .accessibilityValue(folded ? Text("collapsed", comment: "Sidebar tree for VoiceOver: a folded project")
                                   : Text("expanded", comment: "Sidebar tree for VoiceOver: an open project"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction(named: folded ? Text("Expand", comment: "Sidebar tree: VoiceOver action") : Text("Collapse", comment: "Sidebar tree: VoiceOver action"), toggle)
    }
}
