import AppKit
import SulkyKit
import SwiftUI

/// The middle column's content: Chat – the transcript, or a
/// subagent in its place – and the files opened beside it as tabs. The
/// tab row shows only while a file is open; Esc returns to Chat, ⌘W
/// closes the tab in front. ⌘P opens the palette's panel
/// (`PaletteFiles.swift`), so it works with the sidebar closed; a hit of
/// the Search lens opens here as a preview tab (“hit 3 of 7”).
struct FileTabsHost<Chat: View>: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @ViewBuilder let chat: () -> Chat

    var body: some View {
        let files = model.files
        let tabs = files.ref == row.ref ? files.tabs : FileTabs()
        VStack(spacing: 0) {
            if !tabs.isEmpty {
                FileTabRow(tabs: tabs)
                Divider()
            }
            if let tab = tabs.active {
                Group {
                    switch tab {
                    case .file, .filePatch: FilePreviewPane(row: row, tab: tab)
                    case .commit(let repo, let sha): CommitPatchPane(row: row, repo: repo, sha: sha)
                    case .turn(let repo, let path, let session, let seq, let turn):
                        TurnPatchPane(repo: repo, path: path, session: session, seq: seq, turn: turn)
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .onExitCommand { files.showChat() }
            } else {
                chat()
            }
        }
    }
}

/// Chat, then the tabs: a click brings one forward, a double
/// click keeps a preview tab (its name in italics until then), ✕ closes;
/// “esc back to Chat · ⌘W close” on the trailing side, while a search hit
/// is in front the keys that step the hits.
struct FileTabRow: View {
    @Environment(AppModel.self) private var model
    let tabs: FileTabs

    var body: some View {
        let files = model.files
        HStack(spacing: Space.s1) {
            Button { files.showChat() } label: {
                Text("Chat", comment: "Tab row: the transcript")
                    .font(.style(tabs.active == nil ? .bodyMedium : .body))
                    .foregroundStyle(tabs.active == nil ? Palette.ink : Palette.dim)
                    .padding(.horizontal, 8)
                    .frame(height: 22)
                    .background(tabs.active == nil ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 6))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(tabs.active == nil ? .isSelected : [])
            .accessibilityIdentifier("files.tab.chat")
            ForEach(tabs.tabs, id: \.self) { t in
                FileTabChip(tab: t, active: tabs.active == t, preview: tabs.preview == t)
            }
            Spacer(minLength: Space.s2)
            Group {
                if let t = tabs.active, files.hitLabel(for: t) != nil {
                    Text("⌃⌘G next hit · ⌃⇧⌘G previous · esc back to Chat", comment: "Tab row: its keys while a hit of the Search lens is in front")
                } else {
                    Text("esc back to Chat · ⌘W close", comment: "Tab row: its keys")
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.faint)
            .lineLimit(1)
        }
        .padding(.horizontal, Space.s6)
        .padding(.vertical, 6)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Tabs", comment: "Tab row for VoiceOver"))
    }
}

/// One tab: its kind's symbol, its name (italics while it is the preview
/// tab), ✕.
private struct FileTabChip: View {
    @Environment(AppModel.self) private var model
    let tab: FileTab
    let active: Bool
    let preview: Bool
    @State private var hover = false

    var body: some View {
        let files = model.files
        HStack(spacing: 5) {
            Image(systemName: symbol).font(.system(size: 10)).foregroundStyle(Palette.dim)
            Text(verbatim: tab.title)
                .font(.style(active ? .bodyMedium : .body))
                .italic(preview)
                .foregroundStyle(active ? Palette.ink : Palette.dim)
                .lineLimit(1)
            if let hit = files.hitLabel(for: tab) {
                Text(verbatim: hit).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().lineLimit(1).fixedSize()
            }
            Button { files.closeTab(tab) } label: {
                Image(systemName: "xmark").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim)
                    .frame(width: 14, height: 14)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .opacity(active || hover ? 1 : 0.5)
            .help(Text(verbatim: String(localized: "Close Tab", comment: "Menu: close the file tab in front (⌘W)") + " ⌘W"))
            .accessibilityLabel(Text("Close \(tab.title)", comment: "Tab row: close a tab for VoiceOver"))
        }
        .padding(.leading, 8)
        .padding(.trailing, 4)
        .frame(height: 22)
        .background(active ? Palette.fill2 : hover ? Palette.fill1 : .clear, in: RoundedRectangle(cornerRadius: 6))
        .contentShape(Rectangle())
        .onHover { hover = $0 }
        .onTapGesture(count: 2) { files.keepTab(tab) }
        .onTapGesture { files.show(tab: tab) }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(active ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { files.show(tab: tab) }
        .accessibilityIdentifier("files.tab")
    }

    private var symbol: String {
        switch tab {
        case .file: "doc"
        case .filePatch: "plus.forwardslash.minus"
        case .commit: "smallcircle.filled.circle"
        case .turn: "square"
        }
    }
}

/// A commit's tab: its files, each with its patch.
struct CommitPatchPane: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    let repo: String
    let sha: String

    var body: some View {
        let files = model.files
        let r = files.resolve(repo: repo)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "smallcircle.filled.circle").font(.system(size: 11)).foregroundStyle(Palette.dim)
                Text(verbatim: r.map { repoShortName($0.repoId, path: $0.path) } ?? repo).font(.style(.body)).foregroundStyle(Palette.dim)
                Text(verbatim: String(sha.prefix(12))).font(.style(.code)).foregroundStyle(Palette.ink)
                // The subject and age as History lists them.
                if let c = files.commit(repo, sha: sha) {
                    Text(verbatim: c.subject).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                    Text(verbatim: age(since: c.time)).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
                Spacer(minLength: Space.s2)
            }
            .padding(.horizontal, Space.s4)
            .frame(height: 40)
            Divider()
            if let patch = files.commitPatch(repo, sha: sha) {
                PatchFilesList(patch: patch, base: r?.base ?? "", focus: files.commitFocus, identifier: "files.commit") {
                    files.commitFocus = nil
                }
            } else if let error = files.commitError(repo, sha: sha) {
                Text(verbatim: error)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }
}

/// What one turn did to one file (the Timeline's Diff with Previous on an
/// agent's edit): “Edited in turn 7”, the file, its patch.
struct TurnPatchPane: View {
    @Environment(AppModel.self) private var model
    let repo: String
    let path: String
    let session: String
    let seq: Int
    let turn: Int

    var body: some View {
        let files = model.files
        let r = files.resolve(repo: repo)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "square").font(.system(size: 11)).foregroundStyle(Palette.dim)
                Text(verbatim: r.map { repoShortName($0.repoId, path: $0.path) } ?? repo).font(.style(.body)).foregroundStyle(Palette.dim)
                Text(verbatim: FileTimelineRowView.editTitle(FileHistoryEntry(kind: "edit", attribution: Attribution(session: session, turn: turn, seq: seq))))
                    .font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1)
                Text(verbatim: path).font(.style(.code)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
                Spacer(minLength: Space.s2)
            }
            .padding(.horizontal, Space.s4)
            .frame(height: 40)
            Divider()
            if let patch = files.turnPatch(repo, path: path, session: session, seq: seq) {
                if patch.isEmpty {
                    Text("The turn left no change in this file.", comment: "Files: a turn's tab whose patch of the file is empty")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    PatchFilesList(patch: patch, base: r?.base ?? "", focus: nil, identifier: "files.turn") {}
                }
            } else if let error = files.turnError(repo, path: path, session: session, seq: seq) {
                Text(verbatim: error)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }
}

/// A patch's files, each under a line with its path, letter and counts:
/// a commit's tab and a turn's.
struct PatchFilesList: View {
    let patch: [DiffFile]
    let base: String
    /// A file to scroll to once (a file row of an opened commit in History).
    let focus: String?
    let identifier: String
    /// The scroll to `focus` happened.
    let focused: () -> Void

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(patch) { f in
                        HStack(spacing: 6) {
                            Text(verbatim: f.path).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                            Text(verbatim: f.letter).font(.style(.meta)).foregroundStyle(Palette.dim)
                            Spacer()
                            Text(verbatim: "+\(f.stat.added)").foregroundStyle(Palette.add)
                            Text(verbatim: "−\(f.stat.deleted)").foregroundStyle(Palette.del)
                        }
                        .font(.style(.meta))
                        .monospacedDigit()
                        .padding(.horizontal, Space.s4)
                        .padding(.top, Space.s3)
                        .padding(.bottom, Space.s1)
                        .id(f.path)
                        ChangesPatch(file: f, base: base, chips: { _ in [] }, embedded: true)
                    }
                }
            }
            .accessibilityIdentifier(identifier)
            .onAppear { scroll(proxy) }
            .onChange(of: focus) { scroll(proxy) }
        }
    }

    /// To the file asked for, once.
    private func scroll(_ proxy: ScrollViewProxy) {
        guard let focus, patch.contains(where: { $0.path == focus }) else { return }
        proxy.scrollTo(focus, anchor: .top)
        focused()
    }
}

/// The agent's copy of a file is out of date: a card above
/// the composer, shown whether the files sidebar is open or not. Tell the
/// Agent queues a prompt for the turn's end; Show What Changed opens the
/// file's patch as a tab; nothing is sent without a click.
struct StaleCard: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let files = model.files
        if files.ref == row.ref, let stale = files.staleFile {
            let turn = (stale.readTurn ?? stale.editTurn).flatMap(files.turnNumber)
            StaleCardView(file: stale, turn: turn,
                          origin: stale.change.map { StaleCardView.changeLine($0, title: model.title(of:)) },
                          canTell: row.session?.isActive == true && row.session?.state != SessionState.external,
                          changed: changed(stale.repo, stale.path),
                          tell: { Task { await files.tellAgent(stale) } },
                          showChanges: { files.openTab(.filePatch(repo: stale.repo.path, path: stale.path), keep: true) },
                          dismiss: { files.dismiss(stale) })
                .padding(.horizontal, Space.s6)
                .padding(.bottom, 10)
        }
    }

    private func changed(_ repo: WorkspaceRepo, _ path: String) -> Bool {
        model.diff(for: row.ref).first { $0.path == repo.path || $0.repo == repo.repoId }?.numstat.contains { $0.path == path } ?? false
    }
}

/// The stale card itself (raised, `line-strong` edge): `eye.trianglebadge`,
/// what changed, Tell the Agent · Show What Changed, Dismiss on the
/// trailing side.
struct StaleCardView: View {
    let file: SeenFile
    /// The turn number of the read it still works from.
    let turn: Int?
    /// Who changed it and when (`changeLine`); nil when the daemon did not say.
    var origin: String? = nil
    let canTell: Bool
    let changed: Bool
    let tell: () -> Void
    let showChanges: () -> Void
    let dismiss: () -> Void

    var headline: String {
        String(localized: "\(file.name) changed after the agent read it.", comment: "Files: the stale banner, turn unknown")
    }

    var detail: String? {
        guard let turn else { return nil }
        return String(localized: "The agent read it in turn \(turn) and still works from that version.", comment: "Stale card: the read the agent still works from")
    }

    /// “Changed by checkout-v2 · 5m ago”, “Changed outside sulky · 5m ago”:
    /// who changed a stale file (a workspace by its title) and when.
    static func changeLine(_ c: FileChange, title: (String) -> String) -> String {
        let ago = age(since: c.at)
        switch c.writer {
        case .outside:
            return String(localized: "Changed outside sulky · \(ago) ago", comment: "Files: who changed a stale file – nobody sulky can name (a terminal, the person, another program) – and how long ago")
        case .agent:
            return String(localized: "Changed by the agent · \(ago) ago", comment: "Files: who changed a stale file – a later call of the agent itself – and how long ago")
        case .subagent:
            return String(localized: "Changed by a subagent · \(ago) ago", comment: "Files: who changed a stale file – one of the agent's subagents – and how long ago")
        case .workspace(let ref):
            return String(localized: "Changed by \(title(ref)) · \(ago) ago", comment: "Files: who changed a stale file – a session of the workspace named – and how long ago")
        }
    }

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "eye.trianglebadge.exclamationmark").font(.system(size: 13)).foregroundStyle(Palette.dim)
            VStack(alignment: .leading, spacing: 8) {
                // The texts wrap but never insist on their height: the card
                // is docked outside the transcript's scroll view, and
                // measured for the window's minimum at a sliver of width a
                // fixed-height text claimed ~2000 pt, which pushed the
                // window's content past its top and bottom.
                VStack(alignment: .leading, spacing: 2) {
                    TextRuns().adding(headline, Palette.ink, font: .style(.bodyMedium)).adding(detail.map { " " + $0 } ?? "", Palette.ink, font: .style(.body)).text
                    if let origin {
                        Text(verbatim: origin).font(.style(.meta)).foregroundStyle(Palette.dim)
                            .accessibilityIdentifier("stale.origin")
                    }
                }
                HStack(spacing: Space.s2) {
                    Button(action: tell) { Text("Tell the Agent", comment: "Files: the stale banner") }
                        .buttonStyle(.bordered)
                        .disabled(!canTell)
                        .accessibilityIdentifier("stale.tell")
                    if changed {
                        Button(action: showChanges) { Text("Show What Changed", comment: "Files: the stale banner") }
                            .buttonStyle(.borderless)
                            .accessibilityIdentifier("stale.showChanges")
                    }
                    Spacer(minLength: Space.s2)
                    Button(action: dismiss) { Text("Dismiss", comment: "Files: the stale banner") }
                        .buttonStyle(.borderless)
                        .foregroundStyle(Palette.dim)
                }
                .font(.style(.body))
                .controlSize(.small)
            }
        }
        .padding(.vertical, 12)
        .padding(.horizontal, 14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.lineStrong, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("stale.card")
        .onAppear { AccessibilityNotification.Announcement([headline, origin].compactMap { $0 }.joined(separator: " ")).post() }
    }
}
