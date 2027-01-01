import SulkyKit
import SwiftUI

/// The workspace card (WorkspaceHoverCard README, board 206): every fact of
/// a tree row, read-only, beside the sidebar while the pointer rests on the
/// row. The lines come from `WorkspaceFacts`; this file says them in words.
extension AppModel {
    /// What the card says about a row, from plain values.
    func cardFacts(_ row: BoardRow) -> WorkspaceFacts.Input {
        let repos = row.workspace.repos.filter(\.isGit).map { r in
            WorkspaceFacts.Repo(branch: r.branch, base: r.base, ahead: r.ahead, behind: r.behind, behindOrigin: r.behindOrigin, added: r.added,
                                deleted: r.deleted, changed: r.changed, pullRequest: r.prNumber, prState: r.prState, prChecks: r.prChecks,
                                prMergeable: r.prMergeable)
        }
        let overlaps = (status?.conflicts[row.ref] ?? []).map { WorkspaceFacts.Overlap(with: title(of: $0.with), files: $0.files.count) }
        var agent: WorkspaceFacts.Agent?
        if let s = row.session {
            let total = workspaceUsage.totals[row.workspace.id]
            agent = WorkspaceFacts.Agent(
                harness: harnessName(s.harness), model: s.modelLabel, effort: s.effort,
                contextPercent: s.contextSize > 0 ? ContextFill(used: s.contextUsed, size: s.contextSize).percent : nil,
                billedPerKey: s.billedPerKey, cost: s.cost, currency: s.costCurrency, turns: total?.turns, agentSeconds: total?.seconds,
                summary: stripGlyph(s.lastSummary), lastTurn: max(s.stateSince, s.endedAt))
        }
        return WorkspaceFacts.Input(title: row.workspace.displayTitle, isFolder: row.workspace.isMain, repos: repos, overlaps: overlaps, agent: agent,
                                    created: row.workspace.createdAt, plan: tasks(of: row.ref).entries)
    }
}

extension HoverCardContent {
    /// The card of a tree row: after the row, its arrow on the row's node,
    /// the turns and agent time loading as it opens.
    static func workspace(ref: String, project: String) -> HoverCardContent {
        HoverCardContent(id: ref, side: .trailing, width: WorkspaceCardBody.width, nodeInRow: 13, edgeInset: Layout.sidebarListInset,
                         opened: { app in app.workspaceUsage.load(project: project, app: app) },
                         view: { _ in AnyView(WorkspaceCardBody(ref: ref)) })
    }
}

extension View {
    /// Opens the workspace card while the pointer rests on this tree row;
    /// none while `enabled` is false (a drag, several rows selected).
    func workspaceCard(ref: String, project: String, enabled: Bool, hover: HoverCard) -> some View {
        hoverCard(enabled ? HoverCardContent.workspace(ref: ref, project: project) : nil, hover: hover)
    }
}

extension Layout {
    /// The sidebar list's inset from the column's edges.
    static let sidebarListInset: CGFloat = 10
}

/// A line of the card in words: an optional 6 pt dot and its runs, the
/// bold-looking part in `ink`, the rest `dim`.
struct WorkspaceCardLine {
    var dot: Color? = nil
    var runs: TextRuns
    /// A row under the line, led by an `ink` dot and wrapped: the checklist's open entry.
    var detail: String? = nil

    var plain: String { detail.map { runs.plain + ", " + $0 } ?? runs.plain }
}

enum WorkspaceCardWords {
    private static let mono = Font.system(size: TypeStyle.meta.size, design: .monospaced)

    /// The line in words; nil for the title and the rule, which the card
    /// draws itself.
    static func line(_ l: WorkspaceFacts.Line, row: BoardRow) -> WorkspaceCardLine? {
        var runs = TextRuns()
        switch l {
        case .title, .rule:
            return nil
        case .branch(let branch, let base):
            if let base {
                runs.add(branch, Palette.ink, font: mono)
                runs.add(" → " + base, Palette.dim)
            } else {
                let parts = String(localized: "on %@", comment: "Workspace card: the folder's branch").components(separatedBy: "%@")
                runs.add(parts.first ?? "", Palette.dim)
                runs.add(branch, Palette.ink, font: mono)
                runs.add(parts.dropFirst().joined(separator: "%@"), Palette.dim)
            }
        case .branches(let n):
            runs.add(String(localized: "on \(n) branches", comment: "Workspace card: the repos stand on different branches"), Palette.dim)
        case .ahead(let ahead, let behind, let moved):
            var first = true
            func part(_ s: String, _ color: Color) {
                runs.add((first ? "" : " · ") + s, color)
                first = false
            }
            if ahead > 0 { part(String(localized: "\(ahead) ahead"), Palette.ink) }
            if behind > 0 { part(String(localized: "\(behind) behind"), Palette.dim) }
            if moved { part(String(localized: "base moved", comment: "Workspace card: origin's base has commits the branch lacks"), Palette.dim) }
        case .diff(let added, let deleted, let files):
            if added > 0 { runs.add("+\(added)", Palette.add) }
            if added > 0, deleted > 0 { runs.add(" ", Palette.dim) }
            if deleted > 0 { runs.add("−\(deleted)", Palette.del) }
            if files > 0 { runs.add(" " + String(localized: "in \(files) files", comment: "Workspace card: the diff's files, after +added −deleted"), Palette.dim) }
        case .changed(let n):
            if n > 0 {
                runs.add(String(localized: "\(n) changed", comment: "Workspace card: the folder's changed files"), Palette.ink)
            } else {
                runs.add(String(localized: "clean", comment: "Workspace card: the folder has nothing uncommitted"), Palette.dim)
            }
        case .pullRequest(let number, let state, let checks, let mergeable):
            let repo = row.workspace.repos.first { $0.prNumber == number }
            runs.add(repo.map { ForgeKind.label($0) } ?? ForgeKind.label(nil, number), Palette.ink)
            let open = state == "open" || state == "draft"
            var rest: [String] = []
            if open {
                if let words = checks.words { rest.append(words) }
                if let mergeable {
                    rest.append(mergeable ? String(localized: "mergeable", comment: "Workspace card: the pull request merges cleanly")
                                : String(localized: "not mergeable", comment: "Workspace card: the pull request has conflicts"))
                }
            } else {
                rest.append(prStateWord(state))
            }
            if !rest.isEmpty { runs.add(" · " + rest.joined(separator: " · "), Palette.dim) }
            return WorkspaceCardLine(dot: open ? TreeWorkspaceRow.dotColor(checks) : nil, runs: runs)
        case .overlap(let with, let files):
            runs.add(String(localized: "Overlaps", comment: "Workspace card: another workspace changes the same files"), Palette.ink)
            runs.add(" \(with) · " + String(localized: "\(files) files"), Palette.dim)
            return WorkspaceCardLine(dot: Palette.yellow, runs: runs)
        case .tasks(let done, let total, let current):
            runs.add(TaskWords.title, Palette.ink)
            guard let current else {
                runs.add(" · " + String(localized: "all \(total) done", comment: "Tasks: every entry of the checklist is done"), Palette.dim)
                return WorkspaceCardLine(runs: runs)
            }
            runs.add(" " + String(localized: "\(done) of \(total)", comment: "Tasks: how many entries of the checklist are done"), Palette.ink)
            return WorkspaceCardLine(runs: runs, detail: current)
        case .agent(let harness, let model, let effort, let percent):
            runs.add(harness, Palette.ink)
            var rest = [model, effort].filter { !$0.isEmpty }
            if let percent { rest.append(String(localized: "context \(PlanPace.percent(Double(percent) / 100))", comment: "Workspace card: how full the agent's context is")) }
            if !rest.isEmpty { runs.add((harness.isEmpty ? "" : " · ") + rest.joined(separator: " · "), Palette.dim) }
        case .spend(let cost, let currency, let turns, let seconds):
            var first = true
            func part(_ s: String, _ color: Color) {
                runs.add((first ? "" : " · ") + s, color)
                first = false
            }
            if let cost {
                let amount = cost > 0 ? cost.formatted(.currency(code: currency.isEmpty ? "USD" : currency)) : "$"
                part(String(localized: "API key \(amount)", comment: "Money of a session billed per API key"), Palette.money)
            }
            if let turns { part(String(localized: "\(turns) turns", comment: "Context popover: number of finished turns"), Palette.dim) }
            if let seconds, seconds > 0 {
                part(String(localized: "\(FootUsage.duration(seconds)) agent time", comment: "Workspace card: how long agents worked on turns in this workspace"), Palette.dim)
            }
        case .summary(let text):
            runs.add(String(localized: "“\(text)”", comment: "Workspace card: the agent's last summary in quotes"), Palette.ink)
        case .when(let created, let lastTurn):
            var parts: [String] = []
            if created > 0 { parts.append(String(localized: "created \(age(since: created)) ago", comment: "Workspace card: how long ago the workspace began (compact age)")) }
            if lastTurn > 0 { parts.append(String(localized: "last turn \(age(since: lastTurn)) ago", comment: "Workspace card: how long ago the agent's last turn moved (compact age)")) }
            runs.add(parts.joined(separator: " · "), Palette.dim)
        }
        return WorkspaceCardLine(runs: runs)
    }

    /// The card's lines as VoiceOver's hint on the row: everything but the
    /// title and the rule, one phrase each.
    static func hint(_ input: WorkspaceFacts.Input, row: BoardRow) -> String {
        WorkspaceFacts.lines(input).compactMap { line($0, row: row)?.plain }.joined(separator: ", ")
    }
}

/// The card's lines (board 206), 11 pt, 6 pt apart; the title in 13 medium.
struct WorkspaceCardBody: View {
    /// Width 320, text 16 pt in from both edges.
    static let width: CGFloat = 320

    @Environment(AppModel.self) private var model
    let ref: String

    var body: some View {
        if let row = model.row(for: ref) {
            let lines = WorkspaceFacts.lines(model.cardFacts(row))
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, l in
                    switch l {
                    case .title(let t):
                        Text(verbatim: t).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(2).truncationMode(.tail)
                    case .rule:
                        Rectangle().fill(Palette.line).frame(height: 0.5).padding(.horizontal, -Space.s4).padding(.vertical, 2)
                    default:
                        if let line = WorkspaceCardWords.line(l, row: row) {
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    if let dot = line.dot { Dot(color: dot, size: Layout.smallDot) }
                                    line.runs.text
                                        .font(.style(.meta))
                                        .monospacedDigit()
                                        .lineLimit(summaryLines(l))
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                                if let detail = line.detail {
                                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                                        Dot(color: Palette.ink, size: Layout.smallDot)
                                        Text(verbatim: detail)
                                            .font(.style(.meta))
                                            .foregroundStyle(Palette.ink)
                                            .fixedSize(horizontal: false, vertical: true)
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    /// A line stays one run; the summary takes up to three.
    private func summaryLines(_ l: WorkspaceFacts.Line) -> Int {
        if case .summary = l { return 3 }
        return 1
    }
}
