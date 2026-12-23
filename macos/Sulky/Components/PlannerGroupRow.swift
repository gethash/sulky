import SulkyKit
import SwiftUI

/// A planner's started workspaces that wait, in one Needs-you row (board
/// 216, issue #36 A). Drawn like a project row of the tree
/// (`ProjectTreeRow`): the chevron where the rows have their dot, the
/// planner's title, and on the trailing side the dot of its most urgent
/// child beside the counts by state (“2 approval · 2 wait”). One line, no
/// age; the counts stay while it is open.
struct PlannerGroupRow: View, Equatable {
    /// An open group's children stand this far in: their dot in the
    /// group's text column (chevron, gap).
    static let childIndent: CGFloat = 10 + Space.s2

    let group: InboxGroupRow
    var selected = false
    var density: Density = .regular
    var fold: () -> Void = {}

    var body: some View {
        HStack(spacing: Space.s2) {
            Button(action: fold) {
                Image(systemName: "chevron.right")
                    .font(.system(size: 9, weight: .semibold))
                    .rotationEffect(.degrees(group.isOpen ? 90 : 0))
                    .frame(width: 10, height: 10)
                    .contentShape(Rectangle().inset(by: -6))
            }
            .buttonStyle(.plain)
            .foregroundStyle(Palette.dim)
            .accessibilityHidden(true)
            Text(verbatim: group.title)
                .font(.style(.body))
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: Space.s2)
            if let lead = group.lead {
                HStack(spacing: 5) {
                    StateDot(state: lead)
                    Text(verbatim: group.words)
                        .font(.style(.meta))
                        .monospacedDigit()
                        .foregroundStyle(Palette.dim)
                        .lineLimit(1)
                }
                // The counts stay whole; a long title is cut at the tail
                // (a project row cuts its counts first).
                .fixedSize()
            }
        }
        .padding(.horizontal, Space.s2)
        .frame(minHeight: ProjectTreeRow.height(density))
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .help(Text(verbatim: [group.head, group.words].joined(separator: " · ")))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: group.spoken))
        .accessibilityValue(group.isOpen ? Text("expanded", comment: "Sidebar tree for VoiceOver: an open project")
                                         : Text("collapsed", comment: "Sidebar tree for VoiceOver: a folded project"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction(named: group.isOpen ? Text("Collapse", comment: "Sidebar tree: VoiceOver action") : Text("Expand", comment: "Sidebar tree: VoiceOver action"), fold)
    }

    static func == (a: Self, b: Self) -> Bool {
        a.group == b.group && a.selected == b.selected && a.density == b.density
    }
}
