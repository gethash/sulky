import SulkyKit
import SwiftUI

/// Which forge a repo or pull request lives on: the daemon's `forge` first
/// (`WorkspaceRepo.forge`, `RepoPR.forge`: the account that serves the
/// origin's host), else the pull request's web URL, since each forge's URLs
/// have their own shape (GitHub `/pull/57`, GitLab `/-/merge_requests/12`,
/// Forgejo and Gitea `/pulls/12`). Every “PR #57” or “merge request !12” in
/// the app goes through here.
enum ForgeKind: Equatable {
    case github, gitlab, forgejo

    /// The daemon's name of a forge (`ForgeType`); nil for none.
    init?(forge: String) {
        switch forge {
        case ForgeType.github: self = .github
        case ForgeType.gitlab: self = .gitlab
        case ForgeType.forgejo: self = .forgejo
        default: return nil
        }
    }

    /// A repo's forge: the daemon's field, else its pull request's URL.
    static func of(_ r: WorkspaceRepo) -> ForgeKind? { ForgeKind(forge: r.forge) ?? ForgeKind(url: r.prUrl) }

    /// A pull request's forge, as the daemon reported it or by its URL.
    static func of(_ p: RepoPR) -> ForgeKind? { ForgeKind(forge: p.forge) ?? ForgeKind(url: p.url) }

    /// “PR #57”, “MR !12” on GitLab: a pull request with its number, for
    /// rows, cards and summaries.
    static func label(_ kind: ForgeKind?, _ number: Int) -> String {
        kind?.mergeRequests == true
            ? String(localized: "MR !\(String(number))", comment: "A GitLab merge request with its number")
            : String(localized: "PR #\(String(number))", comment: "A pull request with its number")
    }

    /// A repo's pull request: “PR #57”, “MR !12”.
    static func label(_ r: WorkspaceRepo) -> String { label(of(r), r.prNumber) }

    /// A pull request by its URL alone (digest, inbox review): “PR #57”,
    /// “MR !12”.
    static func label(url: String, _ number: Int) -> String { label(ForgeKind(url: url), number) }

    /// “#57”, “!12” for a repo's pull request.
    static func ref(_ r: WorkspaceRepo) -> String { (of(r) ?? .github).ref(r.prNumber) }

    init?(url: String) {
        if url.contains("/-/merge_requests/") {
            self = .gitlab
        } else if url.contains("/pulls/") {
            self = .forgejo
        } else if url.contains("/pull/") {
            self = .github
        } else {
            return nil
        }
    }

    /// GitLab calls them merge requests and numbers them with `!`.
    var mergeRequests: Bool { self == .gitlab }

    /// “#57”, “!12”.
    func ref(_ number: Int) -> String { (mergeRequests ? "!" : "#") + String(number) }

    /// GitLab's full reference, “group/shop-api!12”, from the URL
    /// (subgroups included); “#57” elsewhere.
    static func fullRef(url: String, number: Int, kind known: ForgeKind? = nil) -> String {
        guard let kind = known ?? ForgeKind(url: url) else { return "#" + String(number) }
        guard kind == .gitlab, let path = URL(string: url)?.path, let cut = path.range(of: "/-/merge_requests/") else { return kind.ref(number) }
        let project = path[..<cut.lowerBound].trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        return project.isEmpty ? kind.ref(number) : project + kind.ref(number)
    }

    /// What a draft is on this forge: GitLab has no draft flag on
    /// create, Forgejo none at all; sulky marks the title instead.
    var draftHint: String? {
        switch self {
        case .github: nil
        case .gitlab: String(localized: "GitLab marks it with “Draft:” in the title", comment: "Push sheet: beside Draft for a GitLab repo")
        case .forgejo: String(localized: "Forgejo marks it with “WIP:” in the title", comment: "Push sheet: beside Draft for a Forgejo repo")
        }
    }
}

/// Push and Open Pull Requests… (⇧⌘P): says what will be pushed
/// – the repos with commits, the branch, never forced – and asks whether
/// the pull requests are drafts. `workspace.pr` pushes each repo with
/// commits and opens or finds its pull request; the outcome stays in the
/// sheet, one line per repo, also when one repo fails after others worked.
/// A repo on GitLab says merge request and `!12` instead and names its
/// host, known from the daemon's `forge` before the first merge
/// request exists.
struct PushSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let ref: String
    @State private var draft = false
    @State private var busy = false
    @State private var outcome: [Outcome]?
    /// Per repo, how far behind its upstream the branch is once a fetch
    /// made it exact (`workspace.history`'s behind_upstream).
    @State private var behind: [String: Int] = [:]

    /// One line of the outcome: a dot and words.
    struct Outcome: Hashable {
        let ok: Bool
        let text: String
        /// Nothing happened there (a repo without commits): a gray dot,
        /// green is for what succeeded.
        var skipped = false
    }

    init(ref: String) { self.ref = ref }

    /// The sheet with a given outcome (the gallery).
    init(staged ref: String, outcome: [Outcome]? = nil) {
        self.ref = ref
        _outcome = State(initialValue: outcome)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Group {
                if mergeRequests {
                    Text("Push and open merge requests?", comment: "Push sheet: title for GitLab repos")
                } else {
                    Text("Push and open pull requests?", comment: "Push sheet: title")
                }
            }
            .font(.style(.title))
            .accessibilityAddTraits(.isHeader)
            // The branch in SF Mono.
            codeRuns(summary, color: Palette.dim).font(.style(.body))
                .fixedSize(horizontal: false, vertical: true)
            if let outcome {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(outcome, id: \.self) { o in
                        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                            Dot(color: o.skipped ? Palette.gray : o.ok ? Palette.ok : Palette.red, hollow: o.skipped)
                            Text(verbatim: o.text).foregroundStyle(Palette.ink).textSelection(.enabled)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
            } else {
                fetchRows
                Toggle(isOn: $draft) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text("Draft", comment: "Push sheet: open the pull requests as drafts")
                        if let hint = draftHint { Text(verbatim: hint).font(.style(.meta)).foregroundStyle(Palette.dim) }
                    }
                }
                .toggleStyle(.checkbox)
            }
            HStack(spacing: Space.s2) {
                Spacer()
                if outcome != nil {
                    Button { dismiss() } label: { Text("Done", comment: "Button") }
                        .keyboardShortcut(.defaultAction)
                } else {
                    Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                    Button { run() } label: {
                        if busy {
                            Text("Pushing…", comment: "Push sheet: the button while the push and the pull requests run")
                        } else if mergeRequests {
                            Text("Push and Open MR", comment: "Push sheet: the button for GitLab repos")
                        } else {
                            Text("Push and Open PR", comment: "Push sheet: the button")
                        }
                    }
                        .keyboardShortcut(.defaultAction)
                        .buttonStyle(.borderedProminent)
                        .disabled(busy || model.isOpeningPR(ref) || !model.isOnline)
                }
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 440)
    }

    private var repos: [WorkspaceRepo] { (model.row(for: ref)?.workspace.repos ?? []).filter(\.isWorktree) }

    // MARK: Fetch first

    /// The repos being pushed whose pull request branch the forge says has
    /// new commits, until a fetch has made the number exact (a hint can be
    /// stale: Push stays on, and a rejected push says so).
    private var moved: [WorkspaceRepo] { pushed.filter { $0.branchMoved && behind[$0.repoId] == nil } }

    private var project: String { model.row(for: ref)?.project.id ?? "" }

    /// The row in its three states (board 707): “origin/<branch> has new
    /// commits – fetch first” with Fetch; while it runs “fetching…” with
    /// “Fetching…”; afterwards how far behind, without a button.
    @ViewBuilder private var fetchRows: some View {
        let running = model.fetching.contains(project)
        let branches = moved.reduce(into: [String]()) { if !$0.contains($1.branch) { $0.append($1.branch) } }
        ForEach(branches, id: \.self) { branch in
            let count = Self.newCommits(moved.filter { $0.branch == branch })
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Group {
                    if running {
                        Text("fetching…", comment: "Push sheet: the fetch is under way")
                    } else {
                        Text(verbatim: FetchWords.branchFetchFirst(branch, count))
                    }
                }
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: Space.s2)
                Button { fetchMoved() } label: {
                    if running { Text("Fetching…", comment: "Button: a fetch is under way") } else { Text("Fetch", comment: "Button: fetch the project's remote-tracking refs") }
                }
                .controlSize(.small)
                .disabled(running || busy || !model.isOnline)
                .accessibilityIdentifier("push.fetch")
            }
            .accessibilityElement(children: .contain)
        }
        ForEach(pushed.filter { (behind[$0.repoId] ?? 0) > 0 }, id: \.repoId) { r in
            Text("\(repoShortName(r.repoId, path: r.path)) is \(behind[r.repoId] ?? 0) behind origin/\(r.branch) – merge or rebase it into the workspace, then push",
                 comment: "Push sheet: after a fetch, the branch lacks commits of its upstream; the repo, the count, the branch")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// The count a branch's row names: its repos' counts added up, unknown
    /// while one of them has not been read (the section head's rule).
    static func newCommits(_ repos: [WorkspaceRepo]) -> FetchHints.NewCommits {
        FetchHints.NewCommits(repos.contains { $0.branchNew <= 0 } ? 0 : repos.reduce(0) { $0 + $1.branchNew })
    }

    /// Fetch the moved repos, then read how far behind each branch is.
    private func fetchMoved() {
        let targets = moved
        guard !targets.isEmpty else { return }
        Task {
            // A failed fetch keeps the hint row: nothing new to count.
            guard await model.fetch([project], repos: targets.map(\.repoId)) else { return }
            for r in targets {
                let rows = try? await model.client.call(SulkyMethods.workspaceHistory, WorkspaceHistoryParams(workspace: ref, repo: r.repoId, scope: GitLogScope.branch.rawValue, limit: 1))
                if let h = rows.flatMap({ GitLogModel.pick($0, r) }) { behind[r.repoId] = h.behindUpstream ?? 0 }
            }
        }
    }

    /// The repos that will be pushed; all repos when none has commits
    /// known yet.
    private var pushed: [WorkspaceRepo] {
        let ahead = repos.filter { $0.ahead > 0 }
        return ahead.isEmpty ? repos : ahead
    }

    /// The forges of the repos that will be pushed, as far as known.
    private var forges: [ForgeKind] { pushed.compactMap(ForgeKind.of) }

    /// Show the destination host when the pushed repositories share a
    /// host other than github.com.
    private var host: String? { Self.host(pushed) }

    static func host(_ repos: [WorkspaceRepo]) -> String? {
        let hosts = Set(repos.map(\.forgeHost))
        guard hosts.count == 1, let h = hosts.first, !h.isEmpty,
              repos.allSatisfy({ ForgeKind.of($0).map { $0 != .github } ?? false }) else { return nil }
        return h
    }

    /// Every repo known goes to GitLab: the sheet says merge request.
    private var mergeRequests: Bool { !forges.isEmpty && forges.allSatisfy(\.mergeRequests) }

    private var draftHint: String? {
        let kinds = Set(forges.compactMap(\.draftHint))
        return kinds.count == 1 ? kinds.first : nil
    }

    /// “Pushes web (3 commits) to origin as sulky/checkout-v2 and opens a
    /// pull request. api has nothing to push. Never forced.”
    private var summary: String { Self.summary(repos: repos, mergeRequests: mergeRequests, host: host) }

    static func summary(repos: [WorkspaceRepo], mergeRequests: Bool, host: String?) -> String {
        let target = host.map { String(localized: "origin on \($0)", comment: "Push sheet: where it pushes, e.g. “origin on gitlab.example.com”") } ?? "origin"
        let ahead = repos.filter { $0.ahead > 0 }
        let idle = repos.filter { $0.ahead == 0 }.map { repoShortName($0.repoId, path: $0.path) }
        var parts: [String] = []
        if !ahead.isEmpty {
            let names = ahead.map { r in
                repoShortName(r.repoId, path: r.path) + " (" + String(localized: "\(r.ahead) commits", comment: "Push sheet: a repo's commits") + ")"
            }.formatted(.list(type: .and))
            let branches = Set(ahead.map(\.branch))
            if mergeRequests {
                if branches.count == 1, let b = branches.first {
                    parts.append(ahead.count == 1
                        ? String(localized: "Pushes \(names) to \(target) as `\(b)` and opens a merge request.", comment: "Push sheet, GitLab: repos, origin (with its host), the branch; the backticks set it in SF Mono")
                        : String(localized: "Pushes \(names) to \(target) as `\(b)` and opens a merge request for each.", comment: "Push sheet, GitLab: repos, origin (with its host), the branch; the backticks set it in SF Mono"))
                } else {
                    parts.append(String(localized: "Pushes \(names) to \(target) and opens a merge request for each.", comment: "Push sheet, GitLab: repos, origin (with its host)"))
                }
            } else if branches.count == 1, let b = branches.first {
                parts.append(ahead.count == 1
                    ? String(localized: "Pushes \(names) to \(target) as `\(b)` and opens a pull request.", comment: "Push sheet: repos, origin (with its host on Forgejo), the branch; the backticks set it in SF Mono")
                    : String(localized: "Pushes \(names) to \(target) as `\(b)` and opens a pull request for each.", comment: "Push sheet: repos, origin (with its host on Forgejo), the branch; the backticks set it in SF Mono"))
            } else {
                parts.append(String(localized: "Pushes \(names) to \(target) and opens a pull request for each.", comment: "Push sheet: repos, origin (with its host on Forgejo)"))
            }
        } else {
            parts.append(String(localized: "Pushes each repo with commits to origin and opens its pull request.", comment: "Push sheet: no commits known yet"))
        }
        if !ahead.isEmpty, !idle.isEmpty {
            let names = idle.formatted(.list(type: .and))
            parts.append(idle.count == 1 ? String(localized: "\(names) has nothing to push.", comment: "Push sheet")
                                         : String(localized: "\(names) have nothing to push.", comment: "Push sheet"))
        }
        parts.append(String(localized: "Never forced.", comment: "Push sheet"))
        return parts.joined(separator: " ")
    }

    private func run() {
        // One request per workspace: the proposal card, row, Peek and z
        // read the same set.
        guard model.openingPR.begin(ref) else { return }
        busy = true
        model.showBusy(String(localized: "pushing \(model.title(of: ref))…", comment: "Result line: the Push sheet is pushing the workspace; its title"))
        Task {
            defer { model.openingPR.end(ref) }
            let params = WorkspacePRParams(workspace: ref, draft: draft)
            do {
                let r = try await model.client.call(SulkyMethods.workspacePr, params)
                outcome = Self.lines(r)
                model.show(ok: true, Self.headline(r, ref: ref))
            } catch {
                // What worked before the failure (error.data), then the failure.
                let e = SulkyError(error)
                var lines: [Outcome] = []
                if case .rpc(let rpc) = e, let part = rpc.partial(as: WorkspacePRResult.self) { lines = Self.lines(part) }
                let text = Self.reason(e)
                lines.append(Outcome(ok: false, text: text))
                outcome = lines
                model.show(ok: false, text)
            }
            busy = false
        }
    }

    /// Why it failed, in the app's words where the app has the remedy: a
    /// missing token is set in Settings, not with the CLI.
    static func reason(_ e: SulkyError) -> String {
        if e.isDaemonOlder { return String(localized: "The daemon is older than the app – restart it") }
        if case .rpc(let rpc) = e, let text = rpc.errorMessage?.text { return text }
        // An older daemon without the message id: “no token for GitLab
        // (gitlab.example.com) – run `sulky forge login …`”.
        if case .rpc(let rpc) = e, rpc.message.hasPrefix("no token for ") {
            let forge = rpc.message.dropFirst("no token for ".count).components(separatedBy: " – ").first ?? ""
            return Message.noToken(forge)
        }
        return e.description
    }

    /// One line per repo: “pushed web, opened PR #57”, “pushed web, PR #57
    /// was open already”, “api has nothing to push”, or the daemon's
    /// reason to skip it.
    static func lines(_ r: WorkspacePRResult) -> [Outcome] {
        r.prs.map { p in
            let name = repoShortName(p.repo)
            if let text = p.skippedMessage?.text { return Outcome(ok: true, text: text, skipped: true) }
            if p.skipped.hasPrefix("no commits") {
                return Outcome(ok: true, text: String(localized: "\(name) has nothing to push", comment: "Push sheet: outcome"), skipped: true)
            }
            if !p.skipped.isEmpty { return Outcome(ok: true, text: "\(name): \(p.skipped)", skipped: true) }
            // “pushed api, opened merge request group/shop-api!12”.
            if let kind = ForgeKind.of(p), kind.mergeRequests {
                let mr = ForgeKind.fullRef(url: p.url, number: p.number, kind: kind)
                return Outcome(ok: true, text: p.created
                    ? String(localized: "pushed \(name), opened merge request \(mr)", comment: "Push sheet: outcome on GitLab")
                    : String(localized: "pushed \(name), merge request \(mr) was open already", comment: "Push sheet: outcome on GitLab"))
            }
            return Outcome(ok: true, text: p.created
                ? String(localized: "pushed \(name), opened PR #\(String(p.number))", comment: "Push sheet: outcome")
                : String(localized: "pushed \(name), PR #\(String(p.number)) was open already", comment: "Push sheet: outcome"))
        }
    }

    /// “pushed web, opened PR #57 (shop/checkout-v2)”.
    static func headline(_ r: WorkspacePRResult, ref: String) -> String {
        let done = r.prs.filter { $0.number > 0 }
        if done.isEmpty { return String(localized: "nothing to push in \(ref)", comment: "Result line") }
        let names = done.map { repoShortName($0.repo) }.formatted(.list(type: .and))
        let opened = done.filter(\.created).map(prName)
        let open = done.filter { !$0.created }.map(prName)
        var what: [String] = []
        if !opened.isEmpty { what.append(String(localized: "opened \(opened.formatted(.list(type: .and)))", comment: "Result line: pull requests just opened")) }
        if !open.isEmpty { what.append(String(localized: "\(open.formatted(.list(type: .and))) open already", comment: "Result line: pull requests that were open")) }
        return String(localized: "pushed \(names), \(what.joined(separator: ", ")) (\(ref))", comment: "Result line: repos, what happened to their pull requests, the workspace")
    }

    /// “PR #57”, “merge request group/shop-api!12”, “PR #12” on Forgejo.
    static func prName(_ p: RepoPR) -> String {
        guard let kind = ForgeKind.of(p), kind.mergeRequests else { return ForgeKind.label(ForgeKind.of(p), p.number) }
        return String(localized: "merge request \(ForgeKind.fullRef(url: p.url, number: p.number, kind: kind))", comment: "Result line: a GitLab merge request just opened or open already")
    }

    /// Commit and Push: `workspace.push`, the outcome in the result line.
    static func push(ref: String, model: AppModel) async {
        do {
            let r = try await model.client.call(SulkyMethods.workspacePush, WorkspaceRef(workspace: ref))
            let pushed = r.pushed.map { repoShortName($0) }
            model.show(ok: true, pushed.isEmpty ? String(localized: "nothing to push in \(ref)", comment: "Result line")
                                                : String(localized: "pushed \(pushed.formatted(.list(type: .and)))", comment: "Result line"))
        } catch {
            let e = SulkyError(error)
            // “pushed web; api failed: rejected (non-fast-forward) –
            // pull and push again”.
            if case .rpc(let rpc) = e, let part = rpc.partial(as: WorkspacePushResult.self), !part.pushed.isEmpty {
                model.show(ok: false, String(localized: "pushed \(part.pushed.map { repoShortName($0) }.formatted(.list(type: .and))); \(rpc.errorMessage?.text ?? rpc.message)",
                                             comment: "Result line: what was pushed, then why the next repo failed"))
            } else if case .rpc(let rpc) = e, let text = rpc.errorMessage?.text {
                model.show(ok: false, text)
            } else {
                model.report(error)
            }
        }
    }
}
