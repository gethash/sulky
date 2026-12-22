import AppKit
import Observation
import SulkyKit
import SwiftUI

/// The commit a card shows, and where it came from: History, or the
/// Timeline of one file (whose file the card lists first).
struct CommitCardContent: Equatable {
    enum Source: Equatable {
        case history
        case timeline(path: String)
    }

    let sha: String
    let subject: String
    let body: String
    let author: String
    let time: Int
    let attribution: Attribution?
    let source: Source

    init(_ c: HistoryCommit) {
        sha = c.sha
        subject = c.subject
        body = c.body
        author = c.author
        time = c.time
        attribution = c.attribution
        source = .history
    }

    init(_ e: FileHistoryEntry, path: String) {
        sha = e.sha
        subject = e.subject
        body = e.body
        author = e.author
        time = e.time
        attribution = e.attribution
        source = .timeline(path: path)
    }
}

extension HoverCardContent {
    /// The commit card of a commit row of History or the Timeline (board
    /// 48h): before the row, its arrow on the row's node 13 below its top.
    /// The files load when it opens.
    static func commit(_ c: CommitCardContent) -> HoverCardContent {
        HoverCardContent(id: c.sha, side: .leading, width: CommitCard.width, nodeInRow: 13, edgeInset: Layout.lensSurface,
                         opened: { app in
                             switch c.source {
                             case .history: app.files.gitLog.loadFiles(c.sha)
                             case .timeline: app.files.timeline.loadFiles(c.sha)
                             }
                         },
                         view: { hover in AnyView(CommitCardBody(c: c, hover: hover)) })
    }
}

extension View {
    /// Opens the commit card while the pointer rests on this row.
    func commitCard(_ content: CommitCardContent?, hover: HoverCard) -> some View {
        hoverCard(content.map(HoverCardContent.commit), hover: hover)
    }
}

// MARK: - The card

/// The commit card's lines (board 609): head, message, files, foot. The
/// surface is the hover card's.
struct CommitCardBody: View {
    @Environment(AppModel.self) private var model
    let c: CommitCardContent
    let hover: HoverCard

    var body: some View {
        card(c)
    }

    private func card(_ c: CommitCardContent) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            head(c)
            Text(verbatim: c.subject.isEmpty ? GitHistory.short(c.sha) : c.subject)
                .font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .lineSpacing(TypeStyle.bodyMedium.lineSpacing)
                .lineLimit(4)
                .fixedSize(horizontal: false, vertical: true)
            let paragraphs = CommitCard.paragraphs(c.body)
            if !paragraphs.isEmpty {
                Text(Self.body(paragraphs))
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .lineSpacing(TypeStyle.body.lineSpacing)
                    .lineLimit(CommitCard.bodyLines + paragraphs.count - 1)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            rule
            files(c)
            rule
            foot(c)
        }
    }

    /// The paragraphs with a gap of about 6 pt between them: the blank
    /// line between two paragraphs is set in a 4 pt font.
    static func body(_ paragraphs: [String]) -> AttributedString {
        var out = AttributedString()
        for (i, p) in paragraphs.enumerated() {
            if i > 0 {
                var gap = AttributedString("\n\n")
                gap.font = .system(size: 4)
                out += gap
            }
            out += AttributedString(p)
        }
        return out
    }

    private var rule: some View {
        Rectangle().fill(Palette.line).frame(height: 0.5).padding(.horizontal, -Space.s4)
    }

    /// The badge (or the author) and the age; under it the author and the
    /// date in `dim`.
    private func head(_ c: CommitCardContent) -> some View {
        let badge = GitHistory.badge(c.attribution)
        let date = c.time > 0
            ? Date(timeIntervalSince1970: TimeInterval(c.time) / 1000).formatted(.dateTime.day().month(.abbreviated).year().hour().minute())
            : ""
        let second = badge == nil ? date : [c.author, date].filter { !$0.isEmpty }.joined(separator: " · ")
        return VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: Space.s2) {
                if let badge {
                    Text(verbatim: badge)
                        .font(.style(.meta)).foregroundStyle(Palette.ink)
                        .lineLimit(1).truncationMode(.tail)
                        .padding(.horizontal, 6)
                        .frame(height: 16)
                        .background(Palette.fill1, in: Capsule())
                } else {
                    Text(verbatim: c.author).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                }
                Spacer(minLength: Space.s2)
                if c.time > 0 {
                    Text("\(age(since: c.time)) ago", comment: "Commit card: how long ago the commit was made (compact age)")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
                }
            }
            .frame(minHeight: 18)
            if !second.isEmpty {
                Text(verbatim: second).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
            }
        }
    }

    // MARK: Files

    private func commitFiles(_ c: CommitCardContent) -> CommitFiles? {
        switch c.source {
        case .history: model.files.gitLog.state.files[c.sha]
        case .timeline: model.files.timeline.files[c.sha]
        }
    }

    @ViewBuilder private func files(_ c: CommitCardContent) -> some View {
        switch commitFiles(c) {
        case .loaded(let list)?:
            let first: String? = if case .timeline(let p) = c.source { p } else { nil }
            let f = CommitCard.files(list, first: first)
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: Space.s2) {
                    Text("\(f.count) files changed", comment: "Commit card: the head of its file list")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                    Spacer(minLength: Space.s2)
                    LineCounts(stat: FileStat(added: f.added, deleted: f.deleted))
                }
                .frame(height: 18)
                ForEach(f.shown, id: \.path) { s in
                    fileRow(s, this: s.path == first)
                }
                if f.more > 0 {
                    Text("and \(f.more) more files · → opens the commit", comment: "Commit card: the files it does not list")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(height: 18)
                }
            }
        case .failed(let e)?:
            Text(verbatim: e).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(2)
        case .loading?, nil:
            HStack(spacing: 6) {
                ProgressView().controlSize(.mini)
                Text("Loading files…", comment: "Commit card: while the commit's files load")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .frame(height: 18)
        }
    }

    /// A file as Changes draws it: name, folder, +/−, git's letter; the
    /// Timeline's own file in medium.
    private func fileRow(_ s: FileStat, this: Bool) -> some View {
        let name = (s.path as NSString).lastPathComponent
        let folder = (s.path as NSString).deletingLastPathComponent
        let deleted = s.status.hasPrefix("D")
        return HStack(spacing: 6) {
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(verbatim: name)
                .font(.style(this ? .bodyMedium : .body))
                .foregroundStyle(deleted ? Palette.dim : Palette.ink)
                .strikethrough(deleted)
                .lineLimit(1).truncationMode(.middle)
                .layoutPriority(1)
            if !folder.isEmpty {
                Text(verbatim: folder).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            }
            Spacer(minLength: 6)
            LineCounts(stat: s)
            Text(verbatim: String(s.status.prefix(1))).font(.style(.meta)).foregroundStyle(Palette.dim).frame(minWidth: 10, alignment: .trailing)
        }
        .frame(height: 22)
        .accessibilityElement(children: .combine)
    }

    // MARK: Foot

    /// The short hash (a click copies it), Open on GitHub, Jump to Turn.
    private func foot(_ c: CommitCardContent) -> some View {
        let (url, forge) = remote(c)
        let session = GitHistory.badge(c.attribution) != nil
        return HStack(spacing: Space.s3) {
            Button {
                GitLogModel.copyHash(c.sha, app: model)
            } label: {
                HStack(spacing: Space.s1) {
                    Text(verbatim: GitHistory.short(c.sha)).font(.system(size: TypeStyle.meta.size, design: .monospaced))
                    Image(systemName: "doc.on.doc").font(.system(size: 10))
                }
                .foregroundStyle(Palette.dim)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(Text("Copy Hash", comment: "History: a commit's menu"))
            .accessibilityLabel(Text("Copy Hash", comment: "History: a commit's menu"))
            Spacer(minLength: Space.s2)
            if let url {
                link(CommitMenu.openOn(forge)) {
                    NSWorkspace.shared.open(url)
                    hover.close()
                }
            }
            if session, let a = c.attribution {
                link(Text("Jump to Turn", comment: "Menu")) {
                    jump(a, c)
                    hover.close()
                }
                .disabled(!GitHistory.canJump(a))
                .help(GitHistory.canJump(a) ? Text(verbatim: "")
                                            : Text("Jump to Turn – the turn is still running", comment: "History: the badge's tooltip while the commit's turn has not ended"))
            }
        }
        .frame(height: 18)
    }

    private func link(_ label: Text, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            label.font(.style(.meta)).foregroundStyle(Palette.ink).modifier(LinkUnderline())
        }
        .buttonStyle(.plain)
    }

    private func remote(_ c: CommitCardContent) -> (URL?, String?) {
        switch c.source {
        case .history:
            let log = model.files.gitLog
            return (GitHistory.commitURL(log.log?.commitUrl ?? "", sha: c.sha), log.forge)
        case .timeline:
            let t = model.files.timeline
            return (t.remoteURL(sha: c.sha), t.forge)
        }
    }

    private func jump(_ a: Attribution, _ c: CommitCardContent) {
        switch c.source {
        case .history: model.files.gitLog.jump(a)
        case .timeline: model.files.timeline.jump(a)
        }
    }
}
