import AppKit
import SulkyKit
import SwiftUI

// The Timeline under the All lens (FileTimeline README, board 610): what
// happened to one file – its commits and the agent's own edits, mixed by
// time – behind the same split as History. The rows come from SulkyKit's
// `FileTimeline`; `FileTimelineModel` loads them; `CommitGraph` draws the
// one lane.

/// The All lens over the Timeline, its position and fold kept per window
/// under the Timeline's own keys.
struct TimelineSplit<Top: View>: View {
    let row: BoardRow
    @ViewBuilder let top: () -> Top

    var body: some View {
        LensSplit(shareKey: "filesTimelineShare", foldedKey: "filesTimelineFolded",
                  label: Text("Timeline splitter", comment: "Timeline: the split between the All lens's tree and the Timeline, for VoiceOver"),
                  identifier: "files.timeline.split", top: top) { folded in
            FileTimelineSection(row: row, folded: folded)
        }
    }
}

/// The Timeline's head and rows.
struct FileTimelineSection: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @Binding var folded: Bool
    @FocusState private var focused: Bool

    var body: some View {
        let files = model.files
        let timeline = files.timeline
        let target = timeline.follow(files)
        let file = target.map { $0.repo.path + "/" + $0.path } ?? ""
        VStack(alignment: .leading, spacing: 0) {
            sectionHead(target)
            if !folded {
                content(timeline, target: target)
            }
        }
        .padding(.horizontal, Layout.lensSurface)
        .task(id: "\(row.ref) \(file) \(folded)") {
            timeline.show(ref: row.ref, target: target, lease: !folded)
        }
        .onDisappear { timeline.hide() }
        .onChange(of: focused) { timeline.focused = focused }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: [String(localized: "Timeline", comment: "Timeline: the section under the All lens's tree"), target?.name ?? ""]
                .filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityIdentifier("files.timeline")
    }

    // MARK: Head

    /// “Timeline” and, at the trailing end, the file's name and the
    /// disclosure.
    private func sectionHead(_ target: FileTimelineModel.Target?) -> some View {
        Button {
            folded.toggle()
        } label: {
            HStack(spacing: Space.s2) {
                Text("Timeline", comment: "Timeline: the section under the All lens's tree").font(.style(.section))
                Spacer(minLength: Space.s2)
                if let target {
                    Text(verbatim: target.name).font(.style(.meta)).lineLimit(1).truncationMode(.middle)
                }
                Image(systemName: folded ? "chevron.right" : "chevron.down").font(.system(size: 10, weight: .semibold)).frame(width: 14)
            }
            .foregroundStyle(Palette.dim)
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .padding(.vertical, Space.s1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(folded ? Text("Show Timeline", comment: "Timeline: the disclosure while folded") : Text("Hide Timeline", comment: "Timeline: the disclosure while open"))
        .accessibilityLabel(folded ? Text("Show Timeline", comment: "Timeline: the disclosure while folded") : Text("Hide Timeline", comment: "Timeline: the disclosure while open"))
        .accessibilityValue(Text(verbatim: target?.name ?? ""))
        .accessibilityAddTraits(.isHeader)
        .accessibilityIdentifier("files.timeline.fold")
    }

    // MARK: Rows

    @ViewBuilder private func content(_ timeline: FileTimelineModel, target: FileTimelineModel.Target?) -> some View {
        let rows = timeline.rows(diffs: model.diff(for: row.ref))
        if target == nil {
            note(String(localized: "Select a file to see its history", comment: "Timeline: no file picked"))
            Spacer(minLength: 0)
        } else if timeline.unavailable {
            note(String(localized: "The Timeline needs a newer daemon.", comment: "Timeline: the daemon has no workspace.file_history"))
            Spacer(minLength: 0)
        } else if rows.isEmpty {
            if let e = timeline.error {
                note(e)
            } else if let n = timeline.state.history?.note, !n.isEmpty {
                note(n)
            } else if timeline.state.history != nil {
                note(String(localized: "No history yet", comment: "Timeline: a file with no commits and no edits"))
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(.vertical, Space.s2)
            }
            Spacer(minLength: 0)
        } else {
            if let e = timeline.error {
                // The last list stays under the reason.
                note(e)
            }
            list(rows, timeline: timeline)
        }
    }

    private func note(_ text: String) -> some View {
        Text(verbatim: text)
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .padding(.top, Space.s1)
            .padding(.bottom, Space.s2)
    }

    private func list(_ rows: [FileTimelineRow], timeline: FileTimelineModel) -> some View {
        let files = model.files
        return ScrollViewReader { proxy in
            ScrollView {
                // No spacing: the lane runs on from row to row.
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(rows) { r in
                        FileTimelineRowView(model: model, row: r)
                    }
                }
                .padding(.bottom, Space.s2)
            }
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(phases: .down) { press in key(press, rows: rows, proxy: proxy) }
            .onCopyCommand {
                guard let r = rows.first(where: { $0.id == files.lensSelected }), r.canCopyHash, let sha = r.entry?.sha else { return [] }
                return [NSItemProvider(object: sha as NSString)]
            }
            .environment(\.lensActivate, LensActivate { item, keep in
                focused = true
                files.lensSelected = item.id
                guard let r = rows.first(where: { $0.id == item.id }) else { return }
                if case .more = r.kind {
                    timeline.loadMore()
                } else if keep {
                    // A double-click: Diff with Previous.
                    timeline.diffWithPrevious(r, keep: true)
                }
            })
            .environment(\.lensFocused, focused)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Timeline", comment: "Timeline: the section under the All lens's tree"))
    }

    private func key(_ press: KeyPress, rows: [FileTimelineRow], proxy: ScrollViewProxy) -> KeyPress.Result {
        let files = model.files
        let timeline = files.timeline
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        let selected = rows.first { $0.id == files.lensSelected }
        switch press.key {
        case .upArrow where mods.isEmpty, .downArrow where mods.isEmpty:
            guard let next = FileTimeline.step(rows, from: selected?.id, by: press.key == .upArrow ? -1 : 1) else { return .ignored }
            files.lensSelected = next
            proxy.scrollTo(next)
            return .handled
        case .return where mods.isEmpty:
            guard let selected else { return .ignored }
            if case .more = selected.kind { timeline.loadMore() } else { timeline.diffWithPrevious(selected, keep: false) }
            return .handled
        case .return where mods == .option:
            // ⌥↩: the file as a reference in the prompt; nothing is sent.
            guard let t = timeline.target else { return .ignored }
            files.addReference(FileReference(repo: FileBrowsing.refName(t.repo), path: t.path))
            return .handled
        case .escape where mods.isEmpty && model.fileTabInFront:
            files.showChat()
            return .handled
        default:
            return SingleKeys.handle(press.characters, modifiers: press.modifiers, model: model, scopes: [.files],
                                     firstResponder: NSApp.keyWindow?.firstResponder)
        }
    }
}

/// One row of the Timeline: the lane in the leading slot, then the
/// entry's words.
struct FileTimelineRowView: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let row: FileTimelineRow

    var body: some View {
        let height = row.tall ? Layout.rowCommit : 24
        let graph = CommitGraph(cell: row.graph, lanes: 1, height: height, nodeY: row.tall ? 13 : 12)
        // The text starts 10 after the lane: on the name line (36).
        let lead = Layout.lensText - Layout.lensSurface + Layout.graphLaneW + 10
        LensRow(model: model, item: LensItem(id: row.id, tab: tab), voice: voice, leading: lead, height: height, underlay: AnyView(graph),
                menu: row.kind == .more ? nil : AnyView(FileTimelineMenu(model: model, row: row))) { content }
            .accessibilityActions { actions }
            .accessibilityHint(Text(verbatim: hint))
            .help(help)
            .commitCard(card, hover: model.files.commitHover)
            .accessibilityIdentifier(identifier)
    }

    private var timeline: FileTimelineModel { model.files.timeline }
    private var selected: Bool { model.files.lensSelected == row.id }

    /// The commit card of a commit's row, the file as the commit named it
    /// listed first; nil for every other row.
    private var card: CommitCardContent? {
        guard case .commit(let e) = row.kind, let t = timeline.target else { return nil }
        return CommitCardContent(e, path: e.path.isEmpty ? t.path : e.path)
    }

    /// VoiceOver reads a commit's body after its row.
    private var hint: String {
        guard case .commit(let e) = row.kind else { return "" }
        return CommitCard.paragraphs(e.body).joined(separator: " ")
    }

    /// For an edit whose turn still runs, why Diff with Previous is dimmed.
    private var help: Text {
        row.kind != .more && !row.canDiff
            ? Text("Diff with Previous – the turn is still running", comment: "Timeline: an edit of a turn that has not ended")
            : Text(verbatim: "")
    }

    /// The tab Diff with Previous opens, for `LensItem`; the row's own
    /// activation decides what a click does.
    private var tab: FileTab {
        let t = timeline.target
        return .file(repo: t?.repo.path ?? "", path: t?.path ?? "")
    }

    private var identifier: String {
        switch row.kind {
        case .uncommitted: "timeline.uncommitted"
        case .commit(let e): "timeline.commit." + GitHistory.short(e.sha)
        case .edit(let e): "timeline.edit.\(e.attribution?.turn ?? 0)"
        case .more: "timeline.more"
        }
    }

    @ViewBuilder private var content: some View {
        switch row.kind {
        case .uncommitted(let f):
            Text("Uncommitted · \(timeline.target?.name ?? (f.path as NSString).lastPathComponent)",
                 comment: "Timeline: the top row while the file differs from the last commit (the file's name)")
                .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)
            LineCounts(stat: f)
        case .edit(let e):
            twoLines(title: Self.editTitle(e), time: e.time) {
                if let a = e.attribution, let badge = GitHistory.badge(a) {
                    AttributionBadge(text: badge, attribution: a, selected: selected) { timeline.jump(a) }
                }
            }
        case .commit(let e):
            twoLines(title: e.subject.isEmpty ? GitHistory.short(e.sha) : e.subject, time: e.time) {
                if let a = e.attribution, let badge = GitHistory.badge(a) {
                    AttributionBadge(text: badge, attribution: a, selected: selected) { timeline.jump(a) }
                } else if !e.author.isEmpty {
                    Text(verbatim: e.author).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                        .layoutPriority(-1)
                }
                Text(verbatim: GitHistory.short(e.sha))
                    .font(.system(size: TypeStyle.meta.size, design: .monospaced)).foregroundStyle(Palette.dim)
                    .fixedSize()
                if !row.renamedFrom.isEmpty {
                    Text("was \(row.renamedFrom)", comment: "Timeline: the path a commit moved the file from")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
                        .layoutPriority(-2)
                }
            }
        case .more:
            Text("Load \(FileTimeline.page) more", comment: "History: the row that loads the next page")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .underline(color: Palette.lineStrong)
            Spacer(minLength: 0)
        }
    }

    /// “Edited in turn 7”; a turn without a number yet, “Edited in the
    /// running turn”.
    static func editTitle(_ e: FileHistoryEntry) -> String {
        if let n = e.attribution?.turn, n > 0 {
            return String(localized: "Edited in turn \(n)", comment: "Timeline: an agent's edit of the file (the turn's number)")
        }
        return String(localized: "Edited in the running turn", comment: "Timeline: an agent's edit in the turn that runs now")
    }

    /// The title and age; then the second line.
    private func twoLines<Second: View>(title: String, time: Int, @ViewBuilder second: () -> Second) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s2) {
                Text(verbatim: title)
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .lineLimit(1).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if time > 0 {
                    Text(verbatim: age(since: time)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
                }
            }
            .frame(height: 18)
            HStack(spacing: Space.s1) { second() }
                .frame(height: 14)
        }
        .padding(.vertical, Space.s1)
    }

    // MARK: VoiceOver

    @ViewBuilder private var actions: some View {
        if row.canDiff {
            Button { timeline.diffWithPrevious(row, keep: false) } label: { Text("Diff with Previous", comment: "Timeline: an entry's menu") }
        }
        if row.canJump, let a = row.entry?.attribution {
            Button { timeline.jump(a) } label: { Text("Jump to Turn", comment: "Menu") }
        }
        if row.canCopyHash {
            Button { timeline.copyHash(row) } label: { Text("Copy Hash", comment: "History: a commit's menu") }
        }
    }

    /// “Edited in turn 7, 14 minutes ago, Round tax per order, Claude”;
    /// “Fix rounding of zero-rated items, commit 6d1c0ab, 3 days ago, Tax
    /// on discounted items, Claude”.
    private var voice: String {
        switch row.kind {
        case .uncommitted(let f):
            var parts = [String(localized: "Uncommitted · \(timeline.target?.name ?? (f.path as NSString).lastPathComponent)",
                                comment: "Timeline: the top row while the file differs from the last commit (the file's name)")]
            if f.added > 0 { parts.append(String(localized: "\(f.added) added", comment: "Header chip for VoiceOver")) }
            if f.deleted > 0 { parts.append(String(localized: "\(f.deleted) removed", comment: "Header chip for VoiceOver")) }
            return parts.joined(separator: ", ")
        case .edit(let e):
            return ([Self.editTitle(e)] + when(e.time) + who(e)).joined(separator: ", ")
        case .commit(let e):
            var parts = [e.subject.isEmpty ? GitHistory.short(e.sha) : e.subject,
                         String(localized: "commit \(GitHistory.short(e.sha))", comment: "Timeline for VoiceOver: a commit's short hash")]
            parts += when(e.time) + who(e)
            if !row.renamedFrom.isEmpty {
                parts.append(String(localized: "was \(row.renamedFrom)", comment: "Timeline: the path a commit moved the file from"))
            }
            return parts.joined(separator: ", ")
        case .more:
            return String(localized: "Load \(FileTimeline.page) more", comment: "History: the row that loads the next page")
        }
    }

    private func when(_ time: Int) -> [String] {
        let ago = time > 0 ? spokenAge(since: time) : ""
        return ago.isEmpty ? [] : [String(localized: "\(ago) ago", comment: "History for VoiceOver: how long ago a commit was made")]
    }

    /// The workspace and agent, else the author.
    private func who(_ e: FileHistoryEntry) -> [String] {
        if let badge = GitHistory.badge(e.attribution) {
            return badge.components(separatedBy: " · ")
        }
        return e.author.isEmpty ? [] : [e.author]
    }
}

/// An entry's menu: Diff with Previous, Jump to Turn, Copy Hash. Nothing
/// in it changes the file or its history.
struct FileTimelineMenu: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let row: FileTimelineRow

    var body: some View {
        let timeline = model.files.timeline
        Button { timeline.diffWithPrevious(row, keep: true) } label: {
            Text("Diff with Previous", comment: "Timeline: an entry's menu")
        }
        .keyboardShortcut(.return, modifiers: [])
        .disabled(!row.canDiff)
        .help(row.canDiff ? Text(verbatim: "") : Text("Diff with Previous – the turn is still running", comment: "Timeline: an edit of a turn that has not ended"))
        Divider()
        Button { if let a = row.entry?.attribution { timeline.jump(a) } } label: { Text("Jump to Turn", comment: "Menu") }
            .keyboardShortcut("t")
            .disabled(!row.canJump)
        Button { timeline.copyHash(row) } label: { Text("Copy Hash", comment: "History: a commit's menu") }
            .keyboardShortcut("c")
            .disabled(!row.canCopyHash)
    }
}
