import SulkyKit
import SwiftUI

/// What a finished turn changed, as a card under its end node
/// (TurnChanges): “3 files changed +36 −7” and Review ⌘D, up to four file
/// rows with their +/−, then “and 3 more files”. Review opens the Diff
/// window on the turn, as a click on the end node does; a row opens it on
/// that file. A finished turn never changes, so the card never moves once
/// drawn.
struct TurnChangesCard: View {
    /// The seq of the turn_end that ended the turn.
    let turn: Int
    let changes: TurnChanges
    @Environment(\.openTurnDiff) private var openTurnDiff
    @Environment(\.openTurnFile) private var openTurnFile

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s1) {
            head.padding(.bottom, Space.s1)
            ForEach(changes.shown) { f in
                FileRow(file: f) { open(f) }
            }
            if changes.more > 0 {
                Text("and \(changes.more) more files", comment: "TurnChanges: the files past the card's four rows (plural)")
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
            }
        }
        .padding(Space.s3)
        .frame(maxWidth: 660, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .textSelection(.disabled)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("transcript.turnChanges")
    }

    private var head: some View {
        HStack(spacing: Space.s2) {
            Group {
                Text(Self.filesChanged(changes.files.count)).fontWeight(.medium).foregroundStyle(Palette.ink)
                Self.counts(added: changes.added, deleted: changes.deleted)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: Self.filesChanged(changes.files.count) + ", " + Self.spoken(added: changes.added, deleted: changes.deleted)))
            Spacer(minLength: Space.s2)
            Button { openTurnDiff?(turn) } label: {
                HStack(spacing: Space.s1) {
                    Text("Review", comment: "Menu: Inbox › Show")
                    Text(verbatim: "⌘D").foregroundStyle(Palette.dim)
                }
            }
            .controlSize(.small)
            .accessibilityLabel(Text("Review", comment: "Menu: Inbox › Show"))
            .accessibilityIdentifier("transcript.turnChanges.review")
        }
    }

    private func open(_ f: TurnChanges.File) {
        if let openTurnFile {
            openTurnFile(TurnFileTarget(turn: turn, file: f.id))
        } else {
            openTurnDiff?(turn)
        }
    }

    /// “3 files changed”.
    static func filesChanged(_ n: Int) -> String {
        String(localized: "\(n) files changed", comment: "Turn ended: files the turn edited")
    }

    /// “+36 −7” in `add`/`del`; a side that is zero left out.
    static func counts(added: Int, deleted: Int) -> Text {
        var runs = TextRuns()
        if added > 0 { runs.add("+\(added)", Palette.add) }
        if deleted > 0 { runs.add((added > 0 ? " " : "") + "−\(deleted)", Palette.del) }
        return runs.text.font(.style(.meta)).monospacedDigit()
    }

    /// “36 lines added, 7 removed”.
    static func spoken(added: Int, deleted: Int) -> String {
        String(localized: "\(added) lines added, \(deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”")
    }

    /// A file of the turn: its path in SF Mono, cut at the head as in the
    /// Diff window's list, “+12 −3” at the trailing edge; a click or ↩
    /// opens the Diff window on it.
    struct FileRow: View {
        let file: TurnChanges.File
        let action: () -> Void
        @FocusState private var focused: Bool

        var body: some View {
            HStack(spacing: Space.s2) {
                Text(verbatim: file.path)
                    .font(.style(.code))
                    .foregroundStyle(Palette.ink)
                    .lineLimit(1)
                    .truncationMode(.head)
                Spacer(minLength: Space.s2)
                TurnChangesCard.counts(added: file.added, deleted: file.deleted)
                    .lineLimit(1)
                    .fixedSize()
            }
            .frame(height: 20)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture(perform: action)
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(.return) { action(); return .handled }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: file.path + ", " + TurnChangesCard.spoken(added: file.added, deleted: file.deleted)))
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { action() }
            .accessibilityIdentifier("transcript.turnChanges.file")
        }
    }
}

/// What the transcript's finished turns changed, by the seq that ended
/// each (TurnChanges): one session's, fetched when a turn's end node comes
/// on screen (`want`) and kept, since a finished turn never changes. Each
/// turn once, at most `limit` fetches at a time; a node that leaves the
/// screen before its fetch starts gives it up (`FetchQueue`).
@Observable final class TurnChangesStore {
    /// The session whose turns these are.
    let owner: String
    private(set) var changes: [Int: TurnChanges] = [:]
    @ObservationIgnored private var queue = FetchQueue<Int>(limit: TurnChangesStore.limit)
    /// A turn's numstat (`workspace.diff`, `scope: turn`, no patch); nil
    /// when it could not be read.
    @ObservationIgnored private let fetch: @MainActor (Int) async -> [RepoDiff]?
    /// The fetches started, for tests.
    @ObservationIgnored private(set) var fetches = 0
    static let limit = 3

    init(owner: String, fetch: @escaping @MainActor (Int) async -> [RepoDiff]?) {
        self.owner = owner
        self.fetch = fetch
    }

    /// A turn's end node is on screen.
    func want(_ seq: Int) {
        guard changes[seq] == nil else { return }
        for s in queue.want(seq) { start(s) }
    }

    /// It left the screen.
    func drop(_ seq: Int) {
        queue.drop(seq)
    }

    /// The gallery's turns: shown without a daemon.
    func stage(_ seq: Int, _ c: TurnChanges) {
        changes[seq] = c
    }

    private func start(_ seq: Int) {
        fetches += 1
        Task { [weak self, fetch] in
            let d = await fetch(seq)
            guard let self else { return }
            if let d { changes[seq] = TurnChanges(d) }
            for s in queue.finished(seq, ok: d != nil) { start(s) }
        }
    }
}
