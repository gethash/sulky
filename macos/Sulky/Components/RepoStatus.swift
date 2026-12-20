import AppKit
import SulkyKit
import SwiftUI

/// A popover's section head (the Run chip): the symbol and name in
/// `section`, an optional value on the right.
struct InspectorHead: View {
    var symbol: String? = nil
    let title: String
    var trailing: String? = nil
    var trailingMono = false

    var body: some View {
        HStack(spacing: Space.s2) {
            HStack(spacing: 6) {
                if let symbol { Image(systemName: symbol).font(.system(size: 11)) }
                Text(verbatim: title)
            }
            Spacer(minLength: Space.s2)
            if let trailing {
                Text(verbatim: trailing)
                    .font(trailingMono ? .style(.code) : .style(.meta))
                    .lineLimit(1).truncationMode(.middle)
            }
        }
        .font(.style(.section))
        .foregroundStyle(Palette.dim)
        .padding(.bottom, 6)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A repository header in the Changes lens shows the repo and how many files
/// changed, the branch in SF Mono with ahead and behind, whether origin
/// moved, the pull request with its state and checks, then – under the
/// first repo with changes – Commit…, Push and Open in <editor> (Archive…
/// once the branch landed). A repo without changes is one line: its
/// branch, “even with main”.
struct RepoStatus: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let row: BoardRow
    let repo: ChangesRepo
    /// The workspace's buttons sit under this repo.
    var actions = false
    var first = false

    var body: some View {
        let r = repo.repo
        VStack(alignment: .leading, spacing: 1) {
            LensSectionHead(title: repo.name, trailing: sectionNote, top: first ? 0 : Space.s3)
            branchLine
            ForEach(subLines, id: \.self) { line in
                Text(verbatim: line)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, Layout.lensText - Layout.lensSurface + 20).padding(.trailing, Layout.lensText - Layout.lensSurface)
            }
            if r.prNumber > 0 {
                pullRequest(r)
            } else if actions, let proposal = model.proposal(for: row.ref) {
                // The agent's proposal: its card above the composer holds
                // Open Pull Request and Decline (ProposalCard).
                HStack(spacing: 6) {
                    Dot(color: Palette.gray, size: Layout.smallDot, hollow: true).padding(.horizontal, 4)
                    Text("PR · proposed by the agent", comment: "Changes lens: the agent proposed a pull request")
                        .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
                    Spacer(minLength: 6)
                }
                .padding(.horizontal, Layout.lensText - Layout.lensSurface)
                .frame(minHeight: 24)
                .help(Text(verbatim: proposal.review?.title ?? ""))
            }
            if actions { buttons }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: spoken))
    }

    // MARK: Lines

    /// “5 changed”, “landed”, “no changes”, git's error.
    private var sectionNote: String {
        if !repo.error.isEmpty { return String(localized: "git failed", comment: "Changes lens: git could not read the repo") }
        if repo.repo.landed && repo.changed == 0 { return String(localized: "landed", comment: "Changes lens: the branch is in its base") }
        if !repo.hasChanges { return String(localized: "no changes", comment: "Inspector: a repo without changes") }
        return String(localized: "\(repo.changed) changed", comment: "Changes lens: files changed against the base in a repo")
    }

    private var direct: Bool { row.workspace.kind != "worktree" }

    private var branchLine: some View {
        let r = repo.repo
        return HStack(spacing: 6) {
            Image(systemName: "arrow.triangle.branch").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(verbatim: r.branch.isEmpty ? "–" : r.branch)
                .font(.style(.code)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.middle)
                .textSelection(.enabled)
            Spacer(minLength: 6)
            Text(verbatim: branchNote).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().lineLimit(1).fixedSize()
        }
        .padding(.horizontal, Layout.lensText - Layout.lensSurface)
        .frame(minHeight: 24)
    }

    /// “↑3 ↓0”, “direct”, “in main”, “even with main”.
    private var branchNote: String {
        let r = repo.repo
        if direct { return String(localized: "direct", comment: "Header chip: a workspace in the project folder, without a branch of its own") }
        if r.landed { return String(localized: "in \(Self.base(r))", comment: "Changes lens: the branch landed in its base") }
        if !repo.hasChanges, r.behind == 0 { return String(localized: "even with \(Self.base(r))", comment: "Changes lens: a branch with nothing of its own") }
        return "↑\(r.ahead) ↓\(r.behind)"
    }

    /// The lines under the branch: how it landed or which base it left,
    /// who shares the folder, which workspaces change the same files.
    private var subLines: [String] {
        let r = repo.repo
        var out: [String] = []
        if r.landed {
            if r.landedBy == "pr", r.prNumber > 0 {
                out.append(String(localized: "merged by \(ForgeKind.label(r))", comment: "Changes lens: how the branch landed"))
            }
        } else if !direct, repo.hasChanges, !r.base.isEmpty {
            // How far origin's base moved is History's head now.
            out.append(String(localized: "from \(Self.base(r))", comment: "Changes lens: the base the branch started from"))
        }
        if first {
            let shared = (row.session?.sharedWith ?? []).map { model.sharerName($0) }
            if !shared.isEmpty {
                out.append(String(localized: "shares the folder with \(shared.formatted(.list(type: .and)))", comment: "Header chip: other workspaces work in the same folder"))
            }
            if let conflicts = model.status?.conflicts[row.ref], !conflicts.isEmpty {
                for c in conflicts {
                    out.append(String(localized: "overlaps with \(model.title(of: c.with)): \(c.files.joined(separator: ", "))",
                                      comment: "Changes lens: another workspace changes the same files"))
                }
            }
        }
        return out
    }

    static func base(_ r: WorkspaceRepo) -> String {
        r.base.isEmpty ? String(localized: "base", comment: "Files sidebar foot: the base branch when the repos differ") : r.base
    }

    // MARK: Pull request

    private func pullRequest(_ r: WorkspaceRepo) -> some View {
        let (color, hollow) = Self.prDot(r)
        return HStack(spacing: 6) {
            Dot(color: color, size: Layout.smallDot, hollow: hollow).padding(.horizontal, 4)
            Text(verbatim: ForgeKind.label(r) + " · " + prStateWord(r.prState))
                .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
            Spacer(minLength: 6)
            if let checks = ProjectGit.checksWord(r) {
                Text(verbatim: checks).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            if let url = URL(string: r.prUrl), !r.prUrl.isEmpty {
                Button { NSWorkspace.shared.open(url) } label: {
                    Image(systemName: "arrow.up.right.square").font(.system(size: 11)).foregroundStyle(Palette.dim)
                }
                .buttonStyle(.borderless)
                .help(Text("Open in Browser", comment: "Header chip popover"))
                .accessibilityLabel(Text("Open \(ForgeKind.label(r)) in the browser", comment: "Changes lens: the pull request's button for VoiceOver"))
            }
        }
        .padding(.horizontal, Layout.lensText - Layout.lensSurface)
        .frame(minHeight: 24)
        .accessibilityElement(children: .combine)
    }

    /// The pull request's 6 pt dot: green while open, red when its checks
    /// fail, gray once merged or closed.
    static func prDot(_ r: WorkspaceRepo) -> (Color, Bool) {
        switch r.prState {
        case "merged": (Palette.gray, false)
        case "closed": (Palette.gray, true)
        default: (r.prChecks == "failure" ? Palette.red : Palette.ok, false)
        }
    }

    // MARK: Buttons

    @ViewBuilder private var buttons: some View {
        // Landed and nothing left uncommitted: a fresh branch counts as
        // landed (its base holds it), but files changed in it still want
        // Commit…, not Archive… (found by FilesUITests).
        let landed = row.workspace.repos.filter(\.isGit).allSatisfy { $0.landed && $0.changed == 0 } && !direct
        // The buttons on one line, Open in <editor> under them.
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                if landed, !row.workspace.isMain {
                    LensButton(title: Text("Archive…", comment: "Menu"), shortcut: AppCommand.command(.archive).shortcut?.display ?? "") {
                        model.archiveRef = row.ref
                    }
                } else {
                    LensButton(title: Text("Commit…", comment: "Inspector"), shortcut: AppCommand.command(.commit).shortcut?.display ?? "") {
                        model.showCommit(ref: row.ref)
                    }
                    .accessibilityIdentifier("changes.commit")
                    LensButton(title: Text("Push", comment: "Header chip popover: push the branch"), shortcut: AppCommand.command(.push).shortcut?.display ?? "") {
                        model.showPush(ref: row.ref)
                    }
                    .accessibilityIdentifier("changes.push")
                }
                fetch
            }
            .fixedSize()
            // Left out, not dimmed, without an editor; nothing under it moves.
            if let name = model.editorAction.titleName {
                Button { Task { await model.openInEditor(ref: row.ref) } } label: {
                    Text("Open in \(name)", comment: "Inspector")
                }
                .buttonStyle(.borderless)
                .controlSize(.small)
                .foregroundStyle(Palette.dim)
                // Several repos open as one multi-root workspace file in the
                // VS Code family; the other editors open the folders.
                .help(row.workspace.repos.count > 1 && model.editorAction.opensCodeWorkspace
                    ? Text("\(row.project.id) has \(row.workspace.repos.count) repos: opens \(row.project.id)-\(row.workspace.name).code-workspace", comment: "Inspector: what Open in <editor> opens (the VS Code family)")
                    : Text(verbatim: ""))
            }
        }
        .padding(.horizontal, Layout.lensText - Layout.lensSurface)
        .padding(.top, 8)
        .padding(.bottom, 2)
    }

    /// Fetch after Push (board 40c cell 14): ahead, behind and origin above
    /// are only as fresh as the last fetch. Left out without an origin; while
    /// the project fetches it is dimmed and keeps its label, since
    /// “Fetching…” would wrap the row in a 300 pt sidebar. The hint itself
    /// stays in History's head, so no fact stands twice.
    @ViewBuilder private var fetch: some View {
        let project = row.project.id
        if row.workspace.repos.contains(where: FetchHints.hasOrigin) {
            let busy = model.fetching.contains(project)
            LensButton(title: Text("Fetch", comment: "Button: fetch the project's remote-tracking refs")) {
                Task { await model.fetch([project]) }
            }
            .disabled(busy || !model.isOnline)
            .accessibilityLabel(busy ? Text("Fetching", comment: "History: the hint row's Fetch button while it runs, for VoiceOver")
                                     : Text("Fetch", comment: "Button: fetch the project's remote-tracking refs"))
            .accessibilityIdentifier("changes.fetch")
        }
    }

    /// “web, branch sulky/checkout-v2 from main, 3 ahead, 5 changed, PR #57 draft, checks running”.
    private var spoken: String {
        let r = repo.repo
        var parts = [repo.name, String(localized: "branch \(r.branch)", comment: "Changes lens for VoiceOver")]
        if r.ahead > 0 { parts.append(String(localized: "\(r.ahead) ahead", comment: "Header chip for VoiceOver")) }
        if r.behind > 0 { parts.append(String(localized: "\(r.behind) behind", comment: "Changes lens for VoiceOver: commits of the base the branch lacks")) }
        parts.append(sectionNote)
        if r.prNumber > 0 { parts.append(ForgeKind.label(r) + " " + prStateWord(r.prState)) }
        if let checks = ProjectGit.checksWord(r) { parts.append(checks) }
        return parts.joined(separator: ", ")
    }
}

/// A small bordered button of the Changes lens with its shortcut in `dim`.
struct LensButton: View {
    let title: Text
    var shortcut = ""
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                title
                if !shortcut.isEmpty { Text(verbatim: shortcut).foregroundStyle(Palette.dim) }
            }
        }
        .controlSize(.small)
    }
}
