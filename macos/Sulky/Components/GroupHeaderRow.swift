import AppKit
import SulkyKit
import SwiftUI

/// The look of what a dragged project would land on or in (`drop-target`):
/// the row's `fill-2` with a 1 pt `line-strong` edge inside. The fill is the
/// row's own background; this draws the edge.
struct DropTargetEdge: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content.overlay {
            if on {
                RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.lineStrong, lineWidth: Layout.dropTarget).allowsHitTesting(false)
            }
        }
    }
}

/// Where a dragged project or group will land (`drop-line`): 2 pt in `ink`,
/// radius 1, between two rows, indented to the level it lands in. It never
/// shows together with a `DropTargetEdge`.
struct DropLine: View {
    /// 8 pt in from the row's edge, plus the level.
    var indent: CGFloat = 0

    var body: some View {
        RoundedRectangle(cornerRadius: 1).fill(Palette.ink)
            .frame(height: Layout.dropLine)
            .padding(.leading, Space.s2 + indent).padding(.trailing, Space.s2)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// A group of projects in the sidebar (ProjectTreeRow README, Group
/// header): a chevron and the name, nothing else – no dot, no counts, since
/// a group is a place and what waits stands in Needs you. 26 pt, the name
/// 12 pt medium in `dim`. While `renaming` the name is a field.
struct GroupHeaderRow: View {
    let name: String
    let projects: Int
    var folded = false
    var selected = false
    var dropTarget = false
    var renaming = false
    var fold: () -> Void = {}
    var commit: (String) -> Void = { _ in }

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
            if renaming {
                GroupNameField(name: name, commit: commit)
            } else {
                Text(verbatim: name)
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, Space.s2)
        .frame(height: Layout.groupRowH)
        .background(selected || dropTarget ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .modifier(DropTargetEdge(on: dropTarget))
        .contentShape(Rectangle())
        .help(Text(verbatim: name))
        .accessibilityElement(children: renaming ? .contain : .ignore)
        .accessibilityLabel(Text("\(name), group", comment: "Sidebar for VoiceOver: a group of projects"))
        .accessibilityValue(folded ? Text("collapsed, \(projects) projects", comment: "Sidebar for VoiceOver: a folded group and how many projects it holds")
                                   : Text("expanded, \(projects) projects", comment: "Sidebar for VoiceOver: an open group and how many projects it holds"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction(named: folded ? Text("Expand", comment: "Sidebar tree: VoiceOver action") : Text("Collapse", comment: "Sidebar tree: VoiceOver action"), fold)
    }
}

/// A group's name open in place: the text selected, ↩ keeps what was typed,
/// Esc keeps the name it had, a click elsewhere keeps what was typed (board
/// 10c). `commit` gets the text; the model ignores an empty or unchanged
/// one.
struct GroupNameField: View {
    let name: String
    let commit: (String) -> Void
    @State private var text: String
    @FocusState private var focused: Bool
    /// Whether the field gave its answer (↩ or Esc): losing focus
    /// afterwards says nothing more.
    @State private var done = false

    init(name: String, commit: @escaping (String) -> Void) {
        self.name = name
        self.commit = commit
        _text = State(initialValue: name)
    }

    var body: some View {
        TextField(text: $text) { Text("Group name", comment: "Sidebar: the field a group's name is typed in (VoiceOver)") }
            .textFieldStyle(.plain)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(Palette.ink)
            .focused($focused)
            .padding(.horizontal, 5).frame(height: 20)
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: 5))
            .overlay(RoundedRectangle(cornerRadius: 5).strokeBorder(Palette.focusRing, lineWidth: 2))
            .padding(.leading, -5)
            .onSubmit { finish(text) }
            .onExitCommand { finish(name) }
            .onChange(of: focused) { _, now in if !now { finish(text) } }
            .task {
                // The field is new in the list: focus it once it stands,
                // then select the words so typing replaces them.
                for _ in 0..<6 {
                    focused = true
                    try? await Task.sleep(for: .milliseconds(40))
                    if focused { break }
                }
                NSApp.sendAction(#selector(NSResponder.selectAll(_:)), to: nil, from: nil)
            }
    }

    private func finish(_ typed: String) {
        guard !done else { return }
        done = true
        commit(typed)
    }
}
