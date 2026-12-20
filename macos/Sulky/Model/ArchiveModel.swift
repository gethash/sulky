import Observation
import SulkyKit
import SwiftUI

/// Archive without its sheet: the dry run for the toggles as
/// they are (`workspace.archive_check`), what landed, the consequence and
/// Force's, and the archive itself. Delete branch is offered as safe
/// where the branch landed. The sheet binds to it; the tests drive it.
@Observable final class ArchiveModel {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does
    /// (the app's own model owns this object, so it is unowned above).
    @ObservationIgnored private var stagedOwner: AppModel?
    let ref: String
    private let staged: Bool

    private(set) var checks: [ArchiveCheck]?
    /// The toggles `checks` were made for: Archive acts only on checks of
    /// the toggles shown.
    private(set) var checkedFor: String?
    /// The workspace with `landed` filled (`workspace.list` with landed).
    private(set) var landed: Workspace?
    private(set) var ports: DaemonConfig?
    var deleteBranch = false
    var force = false
    private(set) var refusal: String?
    private(set) var busy = false

    init(model: AppModel, ref: String) {
        self.model = model
        self.ref = ref
        staged = false
    }

    /// The sheet's data without a daemon (the gallery).
    init(model: AppModel, staged ref: String, checks: [ArchiveCheck], landed: Workspace?, ports: DaemonConfig?, deleteBranch: Bool) {
        self.model = model
        stagedOwner = model
        self.ref = ref
        staged = true
        self.checks = checks
        checkedFor = Self.key(deleteBranch: deleteBranch, force: false)
        self.landed = landed
        self.ports = ports
        self.deleteBranch = deleteBranch
    }

    struct Line {
        let color: Color
        let text: String
    }

    // MARK: What it says

    /// “Stops its agent and terminals, runs teardown, removes the worktrees
    /// and frees ports 10080–10089. The transcript stays.” Main and a
    /// direct workspace leave the project folders as they are.
    var consequence: String { consequenceRuns.plain }

    var consequenceRuns: TextRuns { Self.consequence(row: model.row(for: ref), teardown: hasTeardown, ports: ports) }

    private var hasTeardown: Bool {
        !(model.projectConfigs[model.row(for: ref)?.project.id ?? ""]?.teardown ?? "").isEmpty
    }

    /// The workspace works in the project folders themselves: nothing is
    /// removed, discarded or deleted (main, direct).
    var keepsFolders: Bool { model.row(for: ref)?.workspace.keepsFolders ?? false }

    static func consequence(row: BoardRow?, teardown: Bool, ports: DaemonConfig?) -> TextRuns {
        var runs = TextRuns()
        if let w = row?.workspace, w.keepsFolders {
            let paths = (w.repos.isEmpty ? [w.path] : w.repos.map(\.path)).filter { !$0.isEmpty }
                .map { ($0 as NSString).abbreviatingWithTildeInPath }
            runs.add(w.isMain ? String(localized: "Your folder is the project folder: sulky leaves", comment: "Archive sheet: main, before the folders")
                              : String(localized: "This workspace works in the project folder: sulky leaves", comment: "Archive sheet: a direct workspace, before the folders"), Palette.dim)
            // The list in the language's words, each folder in code.
            runs.add(" ", Palette.dim)
            var rest = Substring(paths.formatted(.list(type: .and)))
            for p in paths {
                guard let r = rest.range(of: p) else { continue }
                runs.add(String(rest[..<r.lowerBound]), Palette.dim)
                runs.add(p, Palette.dim, font: .style(.code))
                rest = rest[r.upperBound...]
            }
            runs.add(String(rest), Palette.dim)
            runs.add(" " + (w.isMain
                ? String(localized: "as they are, with their branches and your uncommitted work, and runs no teardown. It stops the folder's agent and terminals and moves the conversation to Archived; the next prompt in the folder starts a new one.", comment: "Archive sheet: main, after the folders")
                : String(localized: "as they are, with their branches and your uncommitted work, and runs no teardown. It stops its agent and terminals and moves its runs to Archived.", comment: "Archive sheet: a direct workspace, after the folders")), Palette.dim)
            return runs
        }
        let text: String
        if let row, row.workspace.portBase > 0, let block = ports?.portBlock, block > 0 {
            let a = String(row.workspace.portBase), b = String(row.workspace.portBase + block - 1)
            text = teardown
                ? String(localized: "Stops its agent and terminals, runs teardown, removes the worktrees and frees ports \(a)–\(b). The transcript stays.", comment: "Archive sheet")
                : String(localized: "Stops its agent and terminals, removes the worktrees and frees ports \(a)–\(b). The transcript stays.", comment: "Archive sheet")
        } else {
            text = teardown
                ? String(localized: "Stops its agent and terminals, runs teardown and removes the worktrees. The transcript stays.", comment: "Archive sheet")
                : String(localized: "Stops its agent and terminals and removes the worktrees. The transcript stays.", comment: "Archive sheet")
        }
        runs.add(text, Palette.dim)
        return runs
    }

    /// The agent first (the daemon names it only when one is active: it
    /// stops with the archive, yellow mid-turn, or refuses), then each repo:
    /// clean, or why archive refuses – yellow where Force overrides it now.
    var lines: [Line] { checks.map { Self.lines($0, keepsFolders: keepsFolders) } ?? [] }

    /// `lines` for any dry run. `many`: the Archive N sheet,
    /// which names what Force does at the foot and says here only that a
    /// workspace stays, and joins the clean repos in one line.
    static func lines(_ checks: [ArchiveCheck], keepsFolders: Bool, many: Bool = false) -> [Line] {
        var out: [Line] = []
        if let s = checks.first(where: { $0.kind == "session" || $0.kind == "stop" }) {
            out.append(Line(color: color(ArchiveTone.of(s)), text: said(s.message, else: s.reason)))
        } else {
            out.append(Line(color: Palette.ok, text: String(localized: "agent idle", comment: "Archive sheet: a check that passes")))
        }
        if keepsFolders {
            out.append(Line(color: Palette.ok, text: String(localized: "the folders stay – nothing in them is discarded", comment: "Archive sheet: main or a direct workspace")))
        }
        let clean = checks.filter { $0.kind == "" && $0.ok }.map { repoName($0.repo) }
        if many, !clean.isEmpty {
            out.append(Line(color: Palette.ok, text: String(localized: "\(clean.joined(separator: ", ")) clean", comment: "Archive N sheet: the repos of a workspace without changes")))
        }
        for c in checks where c.kind != "session" && c.kind != "stop" {
            let repo = repoName(c.repo)
            let words = said(c.message, else: c.reason)
            switch (c.kind, c.ok) {
            case ("", _):
                if !many { out.append(Line(color: Palette.ok, text: String(localized: "\(repo) clean", comment: "Archive sheet: a repo without changes"))) }
            case ("changes", false), ("branch", false):
                out.append(Line(color: Palette.red, text: many ? String(localized: "\(words) – stays unless Force", comment: "Archive N sheet: the daemon's refusal")
                    : c.kind == "changes" ? String(localized: "\(words) – commit first, or archive with Force", comment: "Archive sheet: the daemon's refusal and what to do")
                    : String(localized: "\(words) – keep the branch, or archive with Force", comment: "Archive sheet: the daemon's refusal and what to do")))
            case ("changes", true):
                out.append(Line(color: Palette.yellow, text: String(localized: "\(words) – discarded with Force", comment: "Archive sheet")))
            case ("branch", true):
                out.append(Line(color: Palette.yellow, text: String(localized: "\(words) – deleted with Force", comment: "Archive sheet")))
            default:
                out.append(Line(color: c.ok ? Palette.yellow : Palette.red, text: words))
            }
        }
        return out
    }

    static func color(_ tone: ArchiveTone) -> Color {
        switch tone {
        case .ok: Palette.ok
        case .warn: Palette.yellow
        case .refuse: Palette.red
        }
    }

    /// “web” from “shop/web”.
    static func repoName(_ id: String) -> String { id.split(separator: "/").last.map(String.init) ?? id }

    var worktrees: [WorkspaceRepo] {
        (landed ?? model.row(for: ref)?.workspace)?.repos.filter { $0.isWorktree && !$0.branch.isEmpty } ?? []
    }

    var hasBranches: Bool { !worktrees.isEmpty }

    var allLanded: Bool { landed != nil && !worktrees.isEmpty && worktrees.allSatisfy(\.landed) }

    /// The branches Delete branch names, once each.
    var branches: [String] {
        var out: [String] = []
        for b in worktrees.map(\.branch) where !out.contains(b) { out.append(b) }
        return out
    }

    /// “landed in PR #41 – safe”, “not merged – needs Force”, or that it is
    /// still being checked.
    var branchNote: String {
        if landed == nil {
            return String(localized: "checking whether it landed…", comment: "Archive sheet: Delete branch")
        } else if allLanded, let r = worktrees.first {
            return String(localized: "\(Self.landedPhrase(r)) – safe", comment: "Archive sheet: Delete branch, e.g. “landed in PR #41 – safe”")
        }
        return String(localized: "not merged – needs Force", comment: "Archive sheet: Delete branch")
    }

    /// Where a branch landed (`WorkspaceRepo.landed_by`).
    static func landedPhrase(_ r: WorkspaceRepo) -> String {
        switch r.landedBy {
        case "pr" where r.prNumber > 0: String(localized: "landed in \(ForgeKind.label(r))", comment: "Archive sheet: e.g. “landed in main”")
        case "origin": String(localized: "landed in origin/\(r.base)", comment: "Archive sheet")
        case "gone": String(localized: "the branch is gone", comment: "Archive sheet")
        default: String(localized: "landed in \(r.base)", comment: "Archive sheet: e.g. “landed in main”")
        }
    }

    /// The refusals Force would override.
    var forceable: [ArchiveCheck] {
        (checks ?? []).filter { $0.kind == "changes" || $0.kind == "branch" }
    }

    /// “discards uncommitted changes in web”.
    var forceConsequence: String {
        let changes = forceable.filter { $0.kind == "changes" }.map { Self.repoName($0.repo) }
        let branches = forceable.filter { $0.kind == "branch" }.map { Self.repoName($0.repo) }
        var parts: [String] = []
        if !changes.isEmpty {
            parts.append(String(localized: "discards uncommitted changes in \(changes.formatted(.list(type: .and)))", comment: "Archive sheet: what Force does"))
        }
        if !branches.isEmpty {
            parts.append(String(localized: "deletes unmerged commits in \(branches.formatted(.list(type: .and)))", comment: "Archive sheet: what Force does"))
        }
        if parts.isEmpty { return String(localized: "overrides the checks above", comment: "Archive sheet: what Force does") }
        return parts.joined(separator: " · ")
    }

    private static func key(deleteBranch: Bool, force: Bool) -> String { "\(deleteBranch) \(force)" }

    var toggles: String { Self.key(deleteBranch: deleteBranch, force: force) }

    var canArchive: Bool {
        guard !busy, let checks, checkedFor == toggles else { return false }
        return checks.allSatisfy(\.ok)
    }

    // MARK: Calls

    /// The ports, the project's keys (teardown) and whether the branches
    /// landed; Delete branch is offered checked where every branch landed.
    func load() async {
        guard !staged, let row = model.row(for: ref) else { return }
        ports = try? await model.client.call(SulkyMethods.configDaemon)
        if let c = try? await model.client.call(SulkyMethods.projectConfig, ProjectRef(project: row.project.id)) { model.projectConfigs[c.id] = c }
        landed = (try? await model.client.call(SulkyMethods.workspaceList, WorkspaceListParams(project: row.project.id, landed: true)))?
            .first { $0.ref == ref }
        if allLanded { deleteBranch = true }
    }

    /// The dry run for the toggles as they are now. The last result stays
    /// on screen meanwhile, but Archive waits for the one made for these
    /// toggles (`checkedFor`).
    func check() async {
        guard !staged else { return }
        let key = toggles
        let params = WorkspaceArchiveParams(workspace: ref, force: force, deleteBranch: deleteBranch, stop: true)
        checkedFor = nil
        do {
            let r = try await model.client.call(SulkyMethods.workspaceArchiveCheck, params)
            guard !Task.isCancelled, key == toggles else { return }
            checks = r.checks
            checkedFor = key
            refusal = nil
        } catch is CancellationError {
            return
        } catch {
            guard !Task.isCancelled, key == toggles else { return }
            checks = nil
            refusal = SulkyError(error).isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : SulkyError(error).description
        }
    }

    /// Archives; true when done (the sheet closes), false with the refusal
    /// shown and the checks run again.
    func archive() async -> Bool {
        guard canArchive else { return false }
        busy = true
        defer { busy = false }
        let project = model.row(for: ref)?.project.id ?? String(ref.split(separator: "/").first ?? "")
        do {
            let r = try await model.client.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: ref, force: force, deleteBranch: deleteBranch, stop: true))
            if !r.main.isEmpty {
                model.show(ok: true, String(localized: "cleared the folder conversation in \(model.projectName(project)) – see Archived", comment: "Result line: main archived, the project folder's conversation cleared"))
            } else if r.teardown.isEmpty || r.teardown == "ok" {
                model.show(ok: true, String(localized: "archived \(ref)", comment: "Result line"))
            } else {
                model.show(ok: false, String(localized: "archived \(ref) – teardown \(r.teardown)", comment: "Result line"))
            }
            // Move selection to the project when archiving a workspace.
            // Archiving main creates a fresh main workspace.
            model.archivedFromHere(ref: ref, project: project, fresh: r.main)
            return true
        } catch {
            let e = SulkyError(error).description
            await check()
            refusal = e
            return false
        }
    }
}

/// What New Workspace says will happen: the daemon's dry run
/// (`workspace.create` with `dry_run`) – each repo's branch and base,
/// whether an existing branch is reused, the port block it would get now.
enum NewWorkspacePreview {
    /// The name a dry run uses while the field is empty, so the repos and
    /// the port block show before you type; the branch then reads
    /// sulky/… and nothing counts as reused.
    static let placeholder = "new"

    /// The daemon's answer for `name` in `project` (the placeholder while
    /// it is empty), or its refusal (an invalid or taken name).
    static func load(_ client: SulkyClient, project: String, name: String) async -> Result<Workspace, SulkyError> {
        do {
            let w = try await client.call(SulkyMethods.workspaceCreate,
                                          WorkspaceCreateParams(project: project, name: name.isEmpty ? placeholder : name, dryRun: true))
            return .success(w)
        } catch {
            return .failure(SulkyError(error))
        }
    }

    /// “web, api – a worktree each on sulky/checkout-v3 from main; docs is
    /// referenced, no worktree”, the branch in SF Mono; a branch that
    /// exists already (from an archived workspace) is named as reused.
    static func repos(_ w: Workspace, name: String) -> TextRuns {
        let fresh = w.repos.filter { $0.isWorktree && !($0.reused && !name.isEmpty) }
        let reused = name.isEmpty ? [] : w.repos.filter { $0.isWorktree && $0.reused }
        let plain = w.repos.filter { !$0.isWorktree }
        let branch = "sulky/" + (name.isEmpty ? "…" : name)
        var runs = TextRuns()
        func separate() { if !runs.plain.isEmpty { runs.add("; ", Palette.ink) } }
        if !fresh.isEmpty {
            let names = fresh.map(repoName).joined(separator: ", ")
            let lead = fresh.count == 1 ? String(localized: "\(names) – a worktree on", comment: "New Workspace: before the branch name")
                                        : String(localized: "\(names) – a worktree each on", comment: "New Workspace: before the branch name")
            runs.add(lead + " ", Palette.ink)
            runs.add(branch, Palette.ink, font: .style(.code))
            let bases = Set(fresh.map(\.base))
            if bases.count == 1, let b = bases.first, !b.isEmpty {
                runs.add(" " + String(localized: "from \(shortBase(b))", comment: "New Workspace: the base branch"), Palette.ink)
            }
        }
        if !reused.isEmpty {
            separate()
            let names = reused.map(repoName).joined(separator: ", ")
            runs.add((reused.count == 1 ? String(localized: "\(names) – a worktree on the existing branch", comment: "New Workspace: before the name of a branch that exists already and is reused")
                                        : String(localized: "\(names) – a worktree each on the existing branch", comment: "New Workspace: before the name of a branch that exists already and is reused")) + " ", Palette.ink)
            runs.add(branch, Palette.ink, font: .style(.code))
            runs.add(" " + String(localized: "(reused)", comment: "New Workspace: after the name of a branch that is reused"), Palette.dim)
        }
        if !plain.isEmpty {
            separate()
            let names = plain.map(repoName).joined(separator: ", ")
            runs.add(plain.count == 1 ? String(localized: "\(names) is referenced, no worktree", comment: "New Workspace: a repo that is no git repository")
                                      : String(localized: "\(names) are referenced, no worktree", comment: "New Workspace: repos that are no git repositories"), Palette.ink)
        }
        return runs
    }

    /// The block the dry run picked, `portBlock` ports wide.
    static func portBlock(_ w: Workspace?, _ d: DaemonConfig?) -> ClosedRange<Int>? {
        guard let w, w.portBase > 0, let d, d.portBlock > 0 else { return nil }
        return w.portBase...(w.portBase + d.portBlock - 1)
    }

    /// “shop/web” → “web”.
    static func repoName(_ r: WorkspaceRepo) -> String {
        r.repoId.split(separator: "/").last.map(String.init) ?? r.repoId
    }

    /// A detached main checkout's base is a commit: its short form.
    private static func shortBase(_ b: String) -> String {
        b.count == 40 && b.allSatisfy(\.isHexDigit) ? String(b.prefix(7)) : b
    }
}
