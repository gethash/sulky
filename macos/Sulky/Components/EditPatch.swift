import SulkyKit
import SwiftUI

/// An edit in the transcript folded open to its hunks (EditPatch): “as
/// the file stands now” in `meta`, then the shared line rows
/// (`PatchLines`) on a card, at most 12 lines; past them a foot “6 more
/// lines · Open in Diff ⌘D” that opens the Diff window on the edit's turn
/// and file. The hunks are the session's net diff cut to the file and the
/// turn (`EditHunks.patches`), not the tool call's own change, hence the
/// label. Read only: no selection, no comments.
struct EditPatch: View {
    let patch: EditHunks.Patch
    @Environment(\.openTurnFile) private var openTurnFile
    @Environment(\.openTurnDiff) private var openTurnDiff

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s1) {
            Text("as the file stands now", comment: "EditPatch: the label above an edit's hunks, which are the session's diff, not the tool call's")
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
            VStack(alignment: .leading, spacing: 0) {
                PatchLines(hunks: patch.hunks, path: patch.path, cap: EditHunks.Patch.cap, marks: patch.marks)
                if patch.more > 0 { foot }
            }
            .patchCard()
            .frame(maxWidth: 660, alignment: .leading)
        }
        .padding(.leading, StepTrail.indent)
        .padding(.top, Space.s1)
        .frame(maxWidth: .infinity, alignment: .leading)
        .textSelection(.disabled)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("transcript.editPatch")
    }

    /// “6 more lines · Open in Diff ⌘D” on `raised` with a hairline above,
    /// level with the code column.
    private var foot: some View {
        let words = Self.more(patch.more)
        return Button(action: open) {
            Self.footText(words)
                .font(.style(.meta))
                .lineLimit(1)
                .padding(.leading, Layout.patchNumW + Layout.patchSignW)
                .padding(.trailing, Space.s3)
                .padding(.vertical, Space.s1)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .background(Palette.raised)
        .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
        .accessibilityLabel(Text(verbatim: words.replacingOccurrences(of: " · ", with: ", ")))
        .accessibilityIdentifier("transcript.editPatch.more")
    }

    /// “6 more lines · Open in Diff”.
    static func more(_ n: Int) -> String {
        String(localized: "\(n) more lines · Open in Diff", comment: "EditPatch: the foot past 12 lines; it opens the Diff window (plural)")
    }

    /// The count in `dim`, the action in `ink`, then ⌘D.
    static func footText(_ words: String) -> Text {
        var runs = TextRuns()
        if let r = words.range(of: " · ", options: .backwards) {
            runs.add(String(words[..<r.upperBound]), Palette.dim)
            runs.add(String(words[r.upperBound...]), Palette.ink)
        } else {
            runs.add(words, Palette.ink)
        }
        runs.add(" ⌘D", Palette.ink)
        return runs.text
    }

    private func open() {
        if let openTurnFile {
            openTurnFile(TurnFileTarget(turn: patch.turn, file: patch.file))
        } else {
            openTurnDiff?(patch.turn)
        }
    }
}

/// A turn and a file of it, for the Diff window (`DiffFile.id`).
struct TurnFileTarget: Equatable {
    /// The seq of the turn_end that ended the turn.
    let turn: Int
    let file: String
}

/// The edits the person folded open, by tool call id: kept per session,
/// so a row keeps its fold when the lazy list rebuilds it.
@Observable final class EditFolds {
    var open: Set<String> = []
}
