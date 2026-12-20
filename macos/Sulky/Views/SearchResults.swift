import SulkyKit
import SwiftUI

/// Transcript hits in the sidebar: “14 results in 5 sessions”,
/// then one row per hit – the ref and age, who spoke and the snippet with
/// the matched words underlined. A click or ↩ in the search field opens
/// the hit; hits of archived workspaces and earlier sessions say so.
struct SearchResults: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel

    var body: some View {
        let search = model.transcriptSearch
        VStack(alignment: .leading, spacing: 1) {
            head(search)
            ForEach(Array(search.hits.enumerated()), id: \.offset) { i, hit in
                SearchHitRow(model: model, hit: hit, note: note(hit), selected: search.selected == i)
                    .onTapGesture { model.openHit(hit) }
            }
        }
    }

    @ViewBuilder private func head(_ search: TranscriptSearch) -> some View {
        switch search.phase {
        case .searching where search.hits.isEmpty:
            SectionHead(title: LocalizedStringResource("Searching transcripts…", comment: "Sidebar: transcript search runs"))
        case .failed(let reason):
            SectionHead(title: LocalizedStringResource("Transcripts", comment: "Sidebar section: transcript search"))
            Text(verbatim: reason)
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Space.s2)
        case .done where search.hits.isEmpty:
            SectionHead(title: LocalizedStringResource("Transcripts", comment: "Sidebar section: transcript search"))
            Text("No transcript mentions “\(search.query)”", comment: "Sidebar: transcript search without hits")
                .font(.style(.body)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Space.s2)
                .padding(.vertical, 6)
        default:
            // At the cap there are more than shown: “50+ results” (the
            // daemon gives no total).
            let results = search.hits.count >= TranscriptSearch.limit
                ? String(localized: "\(search.hits.count)+ results", comment: "Sidebar: transcript search at its cap; more exist")
                : String(localized: "\(search.hits.count) results", comment: "Sidebar: transcript search")
            let sessions = String(localized: "\(search.sessions) runs", comment: "Sidebar: transcript search, the runs with hits")
            SectionHead(title: LocalizedStringResource("\(results) in \(sessions)", comment: "Sidebar: 14 results in 5 sessions"))
        }
    }

    /// Hits the session view cannot show open in a sheet; the row says why.
    private func note(_ hit: SearchHit) -> String? {
        if hit.archived { return String(localized: "archived", comment: "Search hit: the workspace is archived") }
        if let row = model.row(for: hit.workspace), row.session?.id == hit.sessionId { return nil }
        return String(localized: "earlier run", comment: "Search hit: not the workspace's current session")
    }
}

/// One hit: line 1 the workspace, project and age; line 2 who spoke and
/// the snippet in `dim` with the matches underlined in `ink`.
struct SearchHitRow: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let hit: SearchHit
    var note: String?
    var selected = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 9) {
                ref.frame(maxWidth: .infinity, alignment: .leading)
                Text(verbatim: age(since: hit.ts))
                    .font(.style(.meta)).monospacedDigit().foregroundStyle(Palette.dim)
                    .fixedSize()
            }
            line
                .font(.style(.body))
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .padding(.vertical, 6)
        .padding(.leading, Layout.dot + 9 + Space.s2)
        .padding(.trailing, Space.s2)
        .frame(minHeight: Layout.row2Regular)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .help(Text(verbatim: hit.snippet))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [model.title(of: hit.workspace), hit.projectId, note, hit.speaker, hit.snippet, age(since: hit.ts)]
            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }

    private var ref: some View {
        var runs = TextRuns()
        runs.add(model.title(of: hit.workspace), hit.archived ? Palette.dim : Palette.ink)
        if !hit.projectId.isEmpty { runs.add(" · " + hit.projectId, Palette.dim) }
        return runs.text.font(.style(.body)).lineLimit(1).truncationMode(.tail)
    }

    /// “earlier session” or “archived” leads line 2 in dim, like
    /// an ask label, so line 1 keeps workspace and project whole.
    private var line: Text {
        var runs = TextRuns()
        if let note { runs.add(note + " · ", Palette.dim) }
        runs.add(hit.speaker, Palette.ink)
        runs.add(" · ", Palette.dim)
        var value = runs.value
        value.append(hit.highlighted)
        return Text(value)
    }
}

/// A hit the session view cannot show – an earlier session of the
/// workspace or an archived one – read-only, scrolled to the entry.
struct HitPeekSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let hit: SearchHit
    var staged: [Entry]?
    @State private var entries: [Entry] = []
    @State private var failure: String?
    @State private var position = ScrollPosition(edge: .top)

    var body: some View {
        let blocks = TranscriptBlock.blocks(entries)
        let mark = TranscriptBlock.id(of: hit.seq, in: blocks)
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                RowRef(workspace: model.title(of: hit.workspace), project: hit.projectId)
                Text(verbatim: subtitle).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            .padding(.horizontal, Space.s5)
            .padding(.vertical, Space.s3)
            Divider()
            if let failure {
                Text(verbatim: failure).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s5).padding(.vertical, Space.s2)
            }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    ForEach(blocks) { TranscriptBlockView(block: $0, marks: $0.id == mark ? hit.matchedWords : []).modifier(HitMark(on: $0.id == mark && !$0.underlines)) }
                }
                .scrollTargetLayout()
                .font(.style(.body))
                .textSelection(.enabled)
                .padding(.horizontal, Space.s5)
                .padding(.vertical, Space.s4)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollPosition($position)
            .onChange(of: mark, initial: true) { if let mark { position.scrollTo(id: mark, anchor: .center) } }
            .overlay {
                if entries.isEmpty, failure == nil { ProgressView().controlSize(.small) }
            }
            Divider()
            HStack {
                Spacer()
                // An archived workspace's hit opens its history
                // in the main window, at the entry.
                if hit.archived, !hit.workspaceId.isEmpty {
                    Button {
                        dismiss()
                        model.openHistory(id: hit.workspaceId, project: hit.projectId, session: hit.sessionId, seq: hit.seq, words: hit.matchedWords)
                    } label: { Text("Open History", comment: "Menu: an archived workspace's runs, read only") }
                        .accessibilityIdentifier("hit.openHistory")
                }
                Button { dismiss() } label: { Text("Done", comment: "Button: close the hit's transcript") }
                    .keyboardShortcut(.defaultAction)
            }
            .padding(Space.s3)
        }
        .frame(width: 680, height: 520)
        .background(Palette.window)
        .task(id: hit.sessionId) { await load() }
    }

    /// “archived · Refactor the tax rounding · 3d ago”.
    private var subtitle: String {
        var parts = [hit.archived ? String(localized: "archived workspace", comment: "Hit sheet")
                                  : String(localized: "earlier run", comment: "Search hit: not the workspace's current session")]
        if !hit.title.isEmpty { parts.append(hit.title) }
        parts.append(Date(timeIntervalSince1970: TimeInterval(hit.ts) / 1000).formatted(date: .abbreviated, time: .shortened))
        return parts.joined(separator: " · ")
    }

    private func load() async {
        if let staged { entries = staged; return }
        do {
            // Back to the hit, however far.
            entries = try await SessionModel.pages(model.client, session: hit.sessionId) { $0.seq <= hit.seq }
        } catch {
            failure = SulkyError(error).description
        }
    }
}
