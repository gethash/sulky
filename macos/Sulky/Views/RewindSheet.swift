import SulkyKit
import SwiftUI

/// Rewind's words for what `session.fork` did (`RewindTurn` and its list
/// are in SulkyKit's Core).
extension RewindTurn {
    /// The result line after `session.fork`: how the conversation went on
    /// (a fork, the whole session, a new session with the transcript, or
    /// before the first turn a new run).
    static func result(_ r: SessionForkResult, turn: RewindTurn, conversation: Bool, files: Bool) -> String {
        var parts: [String] = []
        if conversation {
            switch r.method {
            case ForkMethod.turn:
                parts.append(String(localized: "rewound to after turn \(turn.before)", comment: "Result line: rewind forked the conversation"))
            case ForkMethod.transcript:
                parts.append(String(localized: "no fork: a new run with the transcript", comment: "Result line: the harness cannot fork"))
            case ForkMethod.new:
                parts.append(String(localized: "a new run, as before turn 1", comment: "Result line: rewind went back to before the first turn"))
            default:
                parts.append(String(localized: "the whole conversation was forked", comment: "Result line: rewind could not cut at the turn"))
            }
            if !r.note.isEmpty { parts.append(r.note) }
        }
        if files {
            let n = r.restored.values.reduce(0) { $0 + $1.count }
            parts.append(turn.first
                         ? String(localized: "files back as before turn 1 (\(n) files)", comment: "Result line: rewind restored the files from before the first turn")
                         : String(localized: "files back as after turn \(turn.before) (\(n) files)", comment: "Result line: rewind restored the files"))
            if let w = r.workspace { parts.append(String(localized: "the files as they were stay in \(w.name)", comment: "Result line: rewind kept the files in a new workspace")) }
        }
        return parts.joined(separator: " · ")
    }
}

/// Rewind (Esc Esc, Session › Rewind…): the session's turns with their file counts, then Cancel ·
/// Conversation Only · Files Only · Both ↩ (every text 16 pt in). The sheet's text says what each part does
/// before it is done; the daemon's `confirm` comes from here.
struct RewindSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var selected: Int?
    @State private var working = false
    /// The gallery's list: shown without a daemon.
    var staged: [RewindTurn]?

    var body: some View {
        let s = model.session
        let turns = staged ?? s.rewindTurns
        let name = s.row?.workspace.displayTitle ?? ""
        // The daemon names the kept folder after the workspace's name, not its title.
        let folder = s.row?.workspace.name ?? ""
        let pick = turns.first { $0.number == selected } ?? turns.first
        // While another workspace works in the same folder its
        // edits would go back too; without git there are no snapshots.
        let shared = (s.session?.sharedWith ?? []).map { model.title(of: $0) }
        let noFiles = !shared.isEmpty || s.row.map { !$0.workspace.hasGit } ?? false
        VStack(alignment: .leading, spacing: 0) {
            Text("Rewind \(name) to before…", comment: "Rewind sheet head").font(.style(.section)).foregroundStyle(Palette.dim)
                .padding(.horizontal, 16).padding(.top, 12).padding(.bottom, 6)
            if turns.isEmpty {
                Text("Nothing to rewind yet – a rewind goes back to before a turn after the first, or before the first where its files were saved before it.", comment: "Rewind sheet: no turns")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).padding(16)
            }
            ScrollView {
                VStack(spacing: 2) {
                    ForEach(turns) { t in
                        Button { selected = t.number } label: {
                            HStack {
                                Text(verbatim: t.prompt.isEmpty ? String(localized: "turn \(t.number)", comment: "Rewind row without its prompt") : t.prompt.replacingOccurrences(of: "\n", with: " "))
                                    .foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                                Spacer(minLength: Space.s3)
                                Text(verbatim: Self.facts(t)).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                            }
                            .padding(.horizontal, 10).frame(minHeight: 26)
                            .background(t == pick ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 6))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(t == pick ? .isSelected : [])
                    }
                }
                .padding(.horizontal, 6)
            }
            .frame(maxHeight: 260)
            if noFiles {
                Text(verbatim: shared.isEmpty
                     ? String(localized: "Files can’t go back in a folder without git. The conversation can.", comment: "Rewind sheet: no git")
                     : String(localized: "Files can’t go back while \(shared.formatted(.list(type: .and))) works in the same folder: its edits would go too. The conversation can.", comment: "Rewind sheet: the folder is shared"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 16).padding(.top, 10)
                    .accessibilityIdentifier("rewind.shared")
            } else if let pick {
                Text(verbatim: Self.explanation(pick, workspace: folder))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 16).padding(.top, 10)
            }
            HStack {
                Button { dismiss() } label: { Text("Cancel", comment: "Rewind sheet") }
                    .keyboardShortcut(.cancelAction)
                Spacer()
                if noFiles {
                    Button { run(pick, conversation: false, files: true) } label: { Text("Files Only", comment: "Rewind sheet") }.disabled(true)
                    Button { run(pick, conversation: true, files: true) } label: { Text("Both", comment: "Rewind sheet") }.disabled(true)
                    Button { run(pick, conversation: true, files: false) } label: { conversationOnly(pick) }
                        .keyboardShortcut(.defaultAction)
                } else {
                    Button { run(pick, conversation: true, files: false) } label: { conversationOnly(pick) }
                    Button { run(pick, conversation: false, files: true) } label: { Text("Files Only", comment: "Rewind sheet") }
                        // The daemon refuses to restore files under a running turn.
                        .disabled(s.turnRunning)
                    Button { run(pick, conversation: true, files: true) } label: { Text("Both", comment: "Rewind sheet") }
                        .keyboardShortcut(.defaultAction)
                }
            }
            .disabled(pick == nil || working)
            .padding(16)
        }
        .frame(width: 560)
        .background(Palette.raised)
    }

    /// “turn 7 · 3 files”, “turn 8 · now”.
    static func facts(_ t: RewindTurn) -> String {
        if t.running { return String(localized: "turn \(t.number) · now", comment: "Rewind row: the running turn") }
        return String(localized: "turn \(t.number) · \(t.files) files", comment: "Rewind row: the turn and the files it changed")
    }

    /// Conversation Only; before the first turn there is no conversation
    /// to fork: a new run.
    @ViewBuilder private func conversationOnly(_ t: RewindTurn?) -> some View {
        if t?.first == true {
            Text("New Run", comment: "Rewind sheet: Conversation Only before the first turn, which starts a new run")
        } else {
            Text("Conversation Only", comment: "Rewind sheet")
        }
    }

    /// What Both does, in the board's words.
    static func explanation(_ t: RewindTurn, workspace: String) -> String {
        if t.first {
            return String(localized: "The prompt of turn 1 goes back into the composer, for a new run: before the first turn there is no conversation to fork. Files return to how they were before it; every turn stays readable in the run before, the files as they are now in \(workspace)-before-rewind.",
                          comment: "Rewind sheet: what happens before the first turn")
        }
        return String(localized: "The prompt of turn \(t.number) goes back into the composer. Files return to the snapshot after turn \(t.before) (\(t.restores) files); turns \(t.number) and later stay readable in the run before, the files as they are now in \(workspace)-before-rewind.",
               comment: "Rewind sheet: what happens")
    }

    private func run(_ t: RewindTurn?, conversation: Bool, files: Bool) {
        guard let t else { return }
        working = true
        Task {
            await model.session.rewind(to: t, conversation: conversation, files: files)
            working = false
            dismiss()
        }
    }
}
