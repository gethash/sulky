import SulkyKit
import SwiftUI

/// A 20 pt button on a row or a note: 11 pt, `fill` with a 0.5 pt
/// `line-strong` edge (the quick archive's Archive and Undo).
struct NoteButtonStyle: ButtonStyle {
    var fill: Color = Palette.fill1

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.style(.meta))
            .foregroundStyle(Palette.ink)
            .padding(.horizontal, Space.s2)
            .frame(height: 20)
            .background(fill, in: RoundedRectangle(cornerRadius: Radius.key + 2))
            .overlay(RoundedRectangle(cornerRadius: Radius.key + 2).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
            .opacity(configuration.isPressed ? 0.7 : 1)
            .contentShape(Rectangle())
    }
}

/// “Archive” in place of “landed” while the pointer is over a landed
/// worktree row (the InboxRow's hover actions, in a tree row): the row's
/// height does not change.
struct QuickArchiveButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) { Text("Archive", comment: "Sidebar tree: the hover button on a landed workspace row, archives it at once") }
            .buttonStyle(NoteButtonStyle())
            .fixedSize()
            // A 20 pt button is taller than the 11 pt line it replaces;
            // with no height of its own it stays centred and reaches into
            // the row's padding (InboxRow does the same).
            .frame(height: 0)
            .help(Text("Archives it without the sheet; Undo follows", comment: "Sidebar tree: tooltip of the hover Archive button"))
            .accessibilityIdentifier("tree.quickArchive")
    }
}

/// “Archived Coupon endpoint · Undo” above the sidebar's foot
/// (ArchiveUndoNote): what the quick archive just did and the way back. A
/// refusal shows the daemon's words with a red dot and no button.
struct ArchiveUndoNote: View {
    let undo: QuickArchive.Undo
    var onUndo: () -> Void = {}

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// “Archived Coupon endpoint”, “Archived 2 workspaces”.
    static func title(_ entries: [QuickArchive.Undo.Entry]) -> String {
        entries.count == 1 ? entries[0].title : String(localized: "\(entries.count) workspaces", comment: "Archive undo note: how many workspaces were archived at once")
    }

    static func words(_ entries: [QuickArchive.Undo.Entry]) -> TextRuns {
        let name = title(entries)
        let full = String(localized: "Archived \(name)", comment: "Archive undo note: what was archived, the workspace's title or “2 workspaces”")
        var runs = TextRuns()
        if let r = full.range(of: name) {
            runs.add(String(full[..<r.lowerBound]), Palette.dim)
            runs.add(name, Palette.ink)
            runs.add(String(full[r.upperBound...]), Palette.dim)
        } else {
            runs.add(full, Palette.ink)
        }
        return runs
    }

    private var spoken: String { undo.refusal ?? Self.words(undo.entries).plain }

    var body: some View {
        HStack(alignment: undo.refusal == nil ? .center : .firstTextBaseline, spacing: Space.s2) {
            Dot(color: undo.refusal == nil ? Palette.gray : Palette.red, size: Layout.dot, hollow: undo.refusal == nil)
            if let refusal = undo.refusal {
                Text(verbatim: refusal)
                    .font(.style(.meta)).foregroundStyle(Palette.ink)
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .fixedSize(horizontal: false, vertical: true)
            } else {
                Self.words(undo.entries).text
                    .font(.style(.meta))
                    .lineLimit(1).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button(action: onUndo) { Text("Undo", comment: "Sidebar: undoes the last quick archive") }
                    .buttonStyle(NoteButtonStyle(fill: Palette.raised))
                    .help(Text("Restores it with its branch", comment: "Sidebar: tooltip of Undo after an archive"))
                    .accessibilityLabel(Text("Undo archive of \(Self.title(undo.entries))", comment: "Sidebar, for VoiceOver: the Undo button of the archive note, the title archived"))
                    .accessibilityHint(Text("Restores it with its branch", comment: "Sidebar: tooltip of Undo after an archive"))
                    .accessibilityIdentifier("sidebar.archiveUndo")
            }
        }
        .padding(.horizontal, Space.s2 + 2)
        .padding(.vertical, Space.s1 + 2)
        .frame(minHeight: 28)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.row))
        .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .padding(.horizontal, Space.s2)
        .padding(.bottom, 6)
        .transition(reduceMotion ? .identity : .opacity.animation(.easeOut(duration: 0.15)))
        .accessibilityElement(children: undo.refusal == nil ? .contain : .combine)
        // Announced once, politely, when it appears (not when it goes).
        .onAppear { AccessibilityNotification.Announcement(spoken).post() }
        .accessibilityIdentifier("sidebar.archiveNote")
    }
}

/// “2 landed · Archive 2” at the end of a project's workspaces, above its
/// Archived group; only while landed rows exist.
struct LandedTailRow: View {
    let count: Int
    var busy = false
    var density: Density = .regular
    let action: () -> Void

    var body: some View {
        HStack(spacing: Space.s2) {
            Text("\(count) landed", comment: "Sidebar tree: how many workspaces of a project landed, left of Archive N")
                .font(.style(.body)).foregroundStyle(Palette.dim)
                .lineLimit(1)
            Spacer(minLength: Space.s2)
            Button(action: action) { Text("Archive \(count)", comment: "Sidebar tree: archives every landed workspace of the project") }
                .buttonStyle(NoteButtonStyle())
                .disabled(busy)
                .help(Text("Archives the landed workspaces without the sheet when each is safe; else the sheet opens", comment: "Sidebar tree: tooltip of the landed tail's Archive N"))
                .accessibilityIdentifier("tree.archiveLanded")
        }
        .padding(.leading, 26)
        .padding(.trailing, Space.s2)
        .frame(minHeight: density.oneLine)
        .accessibilityElement(children: .contain)
    }
}
