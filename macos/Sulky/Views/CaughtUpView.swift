import SulkyKit
import SwiftUI

/// All caught up: shown when nothing waits and no workspace is
/// selected. What is working with what it does now, what happened while
/// you were away (the digest since the inbox last emptied or the app
/// started), and what is next (workspaces that can be pruned).
struct CaughtUpView: View {
    @Environment(AppModel.self) private var model
    @State private var digest: DigestResult?
    @State private var prunable: [PruneItem] = []
    /// Bumped when the window becomes key again; the task id carries it, so
    /// SwiftUI cancels a load still running and starts a new one.
    @State private var reloadTick = 0

    var body: some View {
        let working = model.working
        CaughtUp(sentence: sentence(working.count),
                 working: working.map { row in
                     let s = row.session
                     // Show when the session is running outside sulky.
                     let what = s?.state == SessionState.external ? String(localized: StateStyle(SessionState.external).word) : stripGlyph(s?.lastSummary ?? "")
                     return CaughtUp.Line(key: row.workspace.displayTitle,
                                          value: [what, s.map { age(since: $0.stateSince) } ?? ""]
                                              .filter { !$0.isEmpty }.joined(separator: " · "))
                 },
                 awaySince: digest.map { _ in clockTime(unixSeconds: Int(since.timeIntervalSince1970)) },
                 away: away,
                 next: next)
            .task(id: "\(model.needsYou.isEmpty)#\(reloadTick)") { await load() }
            // Back at the window: what happened meanwhile; the tick changes
            // the task id, so a load still running is cancelled.
            .onReceive(NotificationCenter.default.publisher(for: NSWindow.didBecomeKeyNotification)) { _ in reloadTick += 1 }
    }

    /// Next: the first workspace to prune with its key, then
    /// where the plan limits are.
    private var next: [CaughtUp.Line] {
        var lines = prunable.enumerated().map { i, p in
            CaughtUp.Line(key: title(p.workspace), value: String(localized: "can be pruned", comment: "Caught up: next") + (i == 0 ? " · " : ""),
                          code: i == 0 ? AppCommand.command(.archive).shortcut?.display ?? "" : "")
        }
        // “Plan limits · in the menu bar · Usage… ⌘5”.
        lines.append(CaughtUp.Line(key: String(localized: "Plan limits", comment: "Caught up: next"),
                                   value: String(localized: "in the menu bar · Usage… ", comment: "Caught up: next; the shortcut follows"),
                                   code: AppCommand.command(.usage).shortcut?.display ?? ""))
        return lines
    }

    /// Since you were last away, or since the inbox last emptied.
    private var since: Date { max(model.notifier.awayFrom ?? model.awaySince, model.awaySince) }

    private func sentence(_ working: Int) -> String {
        working == 0 ? String(localized: "Nothing waits for you.", comment: "Caught up")
            : String(localized: "Nothing waits for you. \(working) agents are working; sulky tells you when one needs you.", comment: "Caught up")
    }

    private var away: [CaughtUp.Line] {
        guard let d = digest else { return [] }
        var lines: [CaughtUp.Line] = []
        if d.policyAnswers > 0 { lines.append(.init(key: String(localized: "Approvals answered by policy", comment: "Caught up"), value: "\(d.policyAnswers)")) }
        if d.turns > 0 { lines.append(.init(key: String(localized: "Turns finished", comment: "Caught up"), value: "\(d.turns)")) }
        for pr in d.merged {
            let landed = repo(of: pr)?.landed == true
            lines.append(.init(key: title(pr.workspace), value: String(localized: "\(ForgeKind.label(url: pr.url, pr.number)) merged", comment: "Summary: a pull request, e.g. “PR #41 merged”, “MR !12 merged”")
                + (landed ? " · " + String(localized: "landed", comment: "Caught up: a merged pull request's branch is in base") : "")))
        }
        for pr in d.opened where !d.merged.contains(where: { $0.number == pr.number && $0.repo == pr.repo }) {
            let open = repo(of: pr).map { $0.prState == "open" || $0.prState == "draft" } ?? false
            let checks = open && repo(of: pr)?.prChecks == "success" ? " · " + String(localized: "checks passing", comment: "Inspector: pull request") : ""
            lines.append(.init(key: title(pr.workspace), value: String(localized: "\(ForgeKind.label(url: pr.url, pr.number)) opened", comment: "Summary: a pull request, e.g. “PR #57 opened”, “MR !12 opened”") + checks))
        }
        return lines
    }

    /// A workspace's title, as everywhere outside the Git view; the short
    /// name stands in when the row is gone (archived meanwhile).
    private func title(_ ref: String) -> String {
        model.row(for: ref)?.workspace.displayTitle ?? shortName(ref)
    }

    private func repo(of pr: DigestPR) -> WorkspaceRepo? {
        model.row(for: pr.workspace)?.workspace.repos.first { $0.prNumber == pr.number }
    }

    private func load() async {
        if let staged = model.stagedCaughtUp {
            digest = staged.away
            show(prunable: staged.prunable)
            await model.showDoneToday(DoneToday.items(digest: staged.today))
            return
        }
        guard model.isOnline else { return }
        digest = try? await model.client.call(SulkyMethods.digest, DigestParams(since: Int(since.timeIntervalSince1970 * 1000)))
        let pruned = try? await model.client.call(SulkyMethods.workspacePrune, WorkspacePruneParams())
        show(prunable: pruned?.items)
        await model.refreshDoneToday()
    }

    private func show(prunable items: [PruneItem]?) {
        if let items {
            prunable = items.filter { $0.keep.isEmpty }
            model.caughtUpPrunable = prunable.first?.workspace
        }
    }
}
