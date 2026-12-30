import Foundation
import SulkyKit
@testable import Sulky

/// Shared project, workspace and session fixtures keep gallery scenes
/// comparable.
enum Fixtures {
    static let now: Date = {
        var c = Calendar.current.dateComponents([.year, .month, .day], from: Date())
        c.hour = 13
        c.minute = 57
        return Calendar.current.date(from: c)!
    }()

    /// Unix milliseconds `seconds` before now.
    static func ago(_ seconds: Int) -> Int { (Int(now.timeIntervalSince1970) - seconds) * 1000 }
    /// Unix seconds at a clock time today.
    static func today(_ hour: Int, _ minute: Int) -> Int {
        var c = Calendar.current.dateComponents([.year, .month, .day], from: now)
        c.hour = hour
        c.minute = minute
        return Int(Calendar.current.date(from: c)!.timeIntervalSince1970)
    }

    static let shop = Project(id: "shop", name: "shop", harness: "claude")
    static let blog = Project(id: "blog", name: "blog", harness: "claude")
    static let infra = Project(id: "infra", name: "infra", harness: "claude")
    static let website = Project(id: "website", name: "website", harness: "claude")
    static let api = Project(id: "api", name: "api", harness: "claude")
    static let dotfiles = Project(id: "dotfiles", name: "dotfiles", harness: "claude")
    static let recipes = Project(id: "recipes", name: "recipes", harness: "claude")

    static let approvalTest = Approval(
        id: "s1:42", sessionId: "s1", requestSeq: 42, requestedAt: ago(120), toolKind: "execute",
        title: "npm test -- --watch=false", detail: "npm test -- --watch=false",
        options: #"[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"always","name":"Always allow","kind":"allow_always"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]"#)

    static let planApproval = Approval(
        id: "s1:50", sessionId: "s1", requestSeq: 50, requestedAt: ago(60), toolKind: "switch_mode",
        title: "Approve Plan",
        detail: "Round tax once per order · 21 lines",
        options: #"[{"optionId":"keep","name":"Exit Plan, Keep Asking","kind":"allow_once"},{"optionId":"auto","name":"Exit Plan, Auto…","kind":"allow_always"},{"optionId":"bypass","name":"Exit Plan, Bypass…","kind":"allow_always"},{"optionId":"plan","name":"Keep Planning","kind":"reject_once"}]"#)

    static func session(_ id: String, state: String, since: Int, harness: String = "claude", model: String = "Opus 5.5",
                        auth: String = "subscription", used: Int = 0, size: Int = 0, cost: Double = 0,
                        lastError: String = "", lastErrorMessage: Message? = nil, resets: Int = 0, summary: String = "", resume: String = "") -> Session {
        Session(id: id, harness: harness, harnessVersion: harness == "claude" ? "2.1.240" : "1.4.0", model: model, modelName: model,
                mode: "default", effort: "high", authMode: auth, resumeHint: resume, state: state, stateSince: since,
                lastSummary: summary, lastError: lastError, lastErrorMessage: lastErrorMessage, rateLimitResetsAt: resets, contextUsed: used, contextSize: size,
                cost: cost, costCurrency: cost > 0 ? "USD" : "", createdAt: since)
    }

    static let checkout = session("s1", state: SessionState.needsApproval, since: ago(120), used: 34_000, size: 200_000,
                                  resume: "claude --resume 3f2a91c0")
    static let searchUI = session("s2", state: SessionState.awaitingInput, since: ago(360), harness: "opencode", model: "Sonnet 5.5",
                                  auth: "api_key", used: 142_000, size: 200_000, cost: 4.18,
                                  summary: "Should I also migrate the old facet filters?")
    /// A setup failure with an exit status for the app to localize.
    static let setupFailed = Message(id: "setup_failed", args: ["command": "npm ci", "exit": "1"])
    static let redesign = session("s3", state: SessionState.setupFailed, since: ago(300), lastError: "setup failed (exit 1) – see `sulky ws term blog/redesign setup`",
                                  lastErrorMessage: setupFailed)
    static let rssFix = session("s4", state: SessionState.rateLimited, since: ago(840), used: 88_000, size: 200_000,
                                lastError: "Rate limit reached for claude-opus-5-5.", resets: today(14, 20))
    static let tfUpgrade = session("s5", state: SessionState.stalled, since: ago(720), used: 186_000, size: 200_000,
                                   summary: "no output for 12m during a turn")
    static let cartTax = session("s6", state: SessionState.running, since: ago(40), model: "Sonnet 5.5", used: 76_000, size: 200_000,
                                 summary: "⚙ Edit src/cart/tax.ts")
    static let dnsCleanup = session("s7", state: SessionState.external, since: ago(3600),
                                    resume: "cd ~/.sulky/worktrees/infra/dns-cleanup/tf && claude --resume 3f2a91c0")

    static func entry(_ p: Project, _ ws: String, _ s: Session, approvals: [Approval] = []) -> InboxEntry {
        InboxEntry(projectId: p.id, projectName: p.name, workspace: "\(p.id)/\(ws)", sessionId: s.id, state: s.state, since: s.stateSince,
                   harness: s.harness, summary: s.lastSummary, lastError: s.lastError, lastErrorMessage: s.lastErrorMessage, approvals: approvals, rateLimitResetsAt: s.rateLimitResetsAt,
                   id: "session:\(s.id)")
    }

    /// Needs you, most urgent first.
    static let needs: [InboxEntry] = [
        entry(shop, "checkout-v2", checkout, approvals: [approvalTest]),
        entry(shop, "search-ui", searchUI),
        entry(blog, "redesign", redesign),
        entry(blog, "rss-fix", rssFix),
        entry(infra, "tf-upgrade", tfUpgrade),
    ]

    static let contexts: [String: ContextFill] = [
        "shop/checkout-v2": ContextFill(used: 34_000, size: 200_000),
        "shop/search-ui": ContextFill(used: 142_000, size: 200_000),
        "infra/tf-upgrade": ContextFill(used: 186_000, size: 200_000),
    ]

    /// Rss-fix before its limit, tf-upgrade before it stalled.
    static let rssTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(900), kind: "tool_call", text: "Edit src/feed/rss.ts +22 −9", toolCallId: "r1", toolKind: "edit",
              files: [Location(path: "src/feed/rss.ts")], toolStatus: "completed"),
    ]
    static let tfTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(720), kind: "tool_call", text: "terraform plan -out=tfplan", toolCallId: "f1", toolKind: "execute", toolStatus: "in_progress"),
    ]

    static let transcript: [Entry] = [
        Entry(seq: 1, ts: ago(300), kind: "prompt", text: "Tax should be rounded per order, not per line item. Fix it and run the tests."),
        Entry(seq: 2, ts: ago(290), kind: "message", text: "I'll move the rounding into `orderTotal()` and keep line items exact."),
        Entry(seq: 3, ts: ago(280), kind: "tool_call", text: "Read src/cart/tax.ts", toolCallId: "t1", toolKind: "read",
              files: [Location(path: "src/cart/tax.ts")]),
        Entry(seq: 4, ts: ago(270), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "t2", toolKind: "edit",
              files: [Location(path: "src/cart/tax.ts")]),
        Entry(seq: 5, ts: ago(260), kind: "tool_call", text: "Edit src/cart/tax.test.ts +18", toolCallId: "t3", toolKind: "edit",
              files: [Location(path: "src/cart/tax.test.ts")]),
        Entry(seq: 6, ts: ago(250), kind: "decision", text: "allow_once: npm run lint", toolKind: "execute", approval: "s1:5", decidedBy: "policy", rule: "lint"),
        Entry(seq: 7, ts: ago(130), kind: "message", text: "Both edits are in. I need to run the test suite to confirm the totals."),
    ]

    // MARK: The window

    static func repo(_ name: String, branch: String, ahead: Int = 0, origin: Int = 0, pr: Int = 0, prState: String = "",
                     added: Int = 0, deleted: Int = 0, changed: Int = 0, landed: Bool = false) -> WorkspaceRepo {
        WorkspaceRepo(repoId: name, path: "/w/\(name)", branch: branch, base: "main", isWorktree: true, isGit: true, prNumber: pr, prState: prState,
                      ahead: ahead, behindOrigin: origin, added: added, deleted: deleted, changed: changed,
                      landed: landed, landedBy: landed ? "pr" : "", ownCommits: landed)
    }

    /// When each workspace was made: the tree and the Board list the newest
    /// first after `main`, which is the oldest (board 203).
    static let made: [String: Int] = [
        "cart-tax": ago(120), "search-ui": ago(480), "checkout-v2": ago(14_400), "coupon-api": ago(86_400),
        "rss-fix": ago(3_600), "redesign": ago(18_000), "tf-upgrade": ago(7_200), "dns-cleanup": ago(172_800),
        "rate-limit-headers": ago(600), "try-prompt": ago(259_200),
    ]

    static func row(_ p: Project, _ name: String, _ s: Session?, repos: [WorkspaceRepo] = [], approvals: [Approval] = [],
                    kind: String = "worktree", state: String = "ready", detail: String = "", since: Int = 0, port: Int = 0,
                    detailMessage: Message? = nil, terminals: [TerminalInfo] = [], approvalsOff: Bool = false) -> BoardRow {
        BoardRow(project: p, workspace: Workspace(id: "\(p.id)-\(name)", projectId: p.id, name: name, kind: kind, portBase: port,
                                                  state: state, stateDetail: detail, stateMessage: detailMessage, stateSince: since,
                                                  createdAt: kind == "main" ? ago(2_592_000) : made[name] ?? 0, repos: repos,
                                                  title: titles[name] ?? ""),
                 session: s, approvals: approvals, terminals: terminals, approvalsOff: approvalsOff)
    }

    /// The workspaces' titles as the boards show them (the agent's; the
    /// short name stays the folder and the branch).
    nonisolated static let titles = [
        "checkout-v2": "Round tax per order", "search-ui": "New facet panel", "cart-tax": "Tax on discounted items",
        "coupon-api": "Coupon endpoint", "rss-fix": "Fix RSS feed dates", "redesign": "Blog redesign",
        "tf-upgrade": "Upgrade Terraform", "dns-cleanup": "Clean up DNS records", "price-rules": "Price rules per region",
        "tidy-invoice": "Tidy the invoice module", "login-redirect": "Fix login redirect",
        "rate-limit-headers": "Add rate limit headers", "try-prompt": "Try the new prompt",
    ]

    static let rows: [BoardRow] = [
        row(shop, "checkout-v2", checkout, repos: [repo("web", branch: "sulky/checkout-v2", ahead: 3, origin: 1, added: 36, deleted: 7, changed: 3),
                                                  repo("api", branch: "sulky/checkout-v2")],
            approvals: [approvalTest], port: 10040,
            terminals: [TerminalInfo(id: "t1", name: "run", running: true), TerminalInfo(id: "t2", name: "shell")]),
        row(shop, "search-ui", searchUI, repos: [repo("web", branch: "sulky/search-ui", pr: 58, prState: "draft", added: 41, deleted: 17, changed: 4)]),
        row(shop, "cart-tax", cartTax, repos: [repo("web", branch: "sulky/cart-tax")], approvalsOff: true),
        row(shop, "coupon-api", nil, repos: [repo("api", branch: "sulky/coupon-api", pr: 41, prState: "merged", landed: true)]),
        // Shop's own folder with two uncommitted files.
        row(shop, "main", nil, repos: [WorkspaceRepo(repoId: "web", path: "/code/shop-web", base: "main", isGit: true, changed: 2)], kind: "main"),
        row(blog, "rss-fix", rssFix, repos: [repo("site", branch: "sulky/rss-fix", pr: 12, prState: "open")]),
        row(blog, "redesign", nil, state: "error", detail: "setup failed (exit 1) – see `sulky ws term blog/redesign setup`", since: ago(300), detailMessage: setupFailed),
        row(blog, "main", nil, kind: "main"),
        row(infra, "tf-upgrade", tfUpgrade, repos: [repo("tf", branch: "sulky/tf-upgrade", ahead: 2, added: 120, deleted: 88, changed: 6)]),
        row(infra, "dns-cleanup", dnsCleanup),
    ]

    // MARK: First run and Settings › Daemon

    static let shellPath = "/Users/you/.nvm/versions/node/v22.11.0/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
    static let effectivePath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

    /// The log of the daemon on devbox as `system.log` sends it, secrets
    /// already redacted (board 116).
    static let remoteLog = [
        #"time=2026-12-31T09:14:02.118Z level=INFO msg="daemon started" version=0.5.0 api=1 pid=48211 owner=install"#,
        #"time=2026-12-31T09:14:02.164Z level=INFO msg="sessions reattached" count=4 took=41ms"#,
        #"time=2026-12-31T09:14:03.007Z level=INFO msg="forge poll" project=shop prs=2 took=412ms"#,
        #"time=2026-12-31T09:15:41.552Z level=INFO msg="workspace created" ref=shop/cart-tax port_base=10040"#,
        #"time=2026-12-31T09:15:42.930Z level=INFO msg="session started" ref=shop/cart-tax harness=claude model=opus"#,
        #"time=2026-12-31T09:16:10.004Z level=WARN msg="harness stderr" session=q6hbvkj6pmph line="token=[redacted] refresh failed, retrying in 2s""#,
        #"time=2026-12-31T09:16:12.210Z level=INFO msg="approval" ref=shop/cart-tax kind=execute rule=ask"#,
        #"time=2026-12-31T09:18:55.871Z level=INFO msg="git fetch" repo=shop took=1.2s moved=origin/main"#,
        #"time=2026-12-31T09:21:30.115Z level=INFO msg="api client" peer=uid:1000 via=socket"#,
        #"time=2026-12-31T09:21:30.402Z level=WARN msg="mcp server env" session=q6hbvkj6pmph name=LINEAR_API_KEY value=[redacted]"#,
        #"time=2026-12-31T09:22:04.660Z level=INFO msg="turn ended" ref=shop/cart-tax files=3 tools=11 cost=0.21"#,
        #"time=2026-12-31T09:22:05.012Z level=INFO msg="notify ntfy" topic=[redacted] title="cart-tax waits""#,
    ]

    static let doctor = SystemCheckResult(daemon: "0.9.0", api: 2, owner: "app", host: "mac", os: "darwin", arch: "arm64", items: [
        CheckItem(id: "daemon", title: "daemon", status: CheckStatus.ok, detail: "started by sulky.app (io.sulky.daemon)"),
        CheckItem(id: "path", title: "path", status: CheckStatus.ok, detail: "[daemon] path is set"),
        CheckItem(id: "git", title: "git", status: CheckStatus.ok, detail: "git 2.47.1"),
        CheckItem(id: "node", title: "node", status: CheckStatus.ok, detail: "node 22.11.0, npx found"),
        CheckItem(id: "harness:claude", title: "harness:claude-code", status: CheckStatus.ok, detail: "Claude Code 2.1.240 · signed in (keychain)"),
        CheckItem(id: "harness:opencode", title: "harness:opencode", status: CheckStatus.warn, detail: "OpenCode 1.4.2 · no login found", fix: "opencode auth login"),
        CheckItem(id: "cli", title: "cli", status: CheckStatus.info, detail: "sulky is not on your PATH", fix: "sulky › Install Command Line Tool…"),
        CheckItem(id: "shims", title: "shims", status: CheckStatus.warn, detail: "2 sessions run on shim 0.8.2", fix: "reclaim them to update"),
    ])

    /// Every card names its run terminal, its port and a crashed dev server.
    static let boardTerminals: StatusResult = {
        var s = status
        s.rows[2].workspace.portBase = 10050
        s.rows[2].terminals = [TerminalInfo(id: "t5", name: "run", command: ["npm", "run", "dev"], running: false, exitCode: 1)]
        s.rows[4].workspace.portBase = 10060
        s.rows[4].terminals = [TerminalInfo(id: "t6", name: "run", command: ["hugo", "server"], running: true)]
        return s
    }()

    /// A subagent's work under its spawn entry, one ask of it.
    /// One subagent asks, another one is done.
    static let subagentTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(130), kind: "prompt", text: "Make sure nothing else rounds per line item."),
        // Claude's background Task call completes at launch; the
        // status comes from the daemon (`agent_status`), so the first still
        // works and asks while the second is done.
        Entry(seq: 2, ts: ago(128), kind: "subagent", text: "Find every caller of lineTax()", toolCallId: "sa1", spawns: "agent-1", agentStatus: "waits",
              toolKind: "other", toolStatus: "completed"),
        Entry(seq: 3, ts: ago(127), kind: "tool_call", text: "Grep lineTax src/", toolCallId: "t3", parent: "sa1", subagent: "agent-1", toolKind: "search", toolStatus: "completed"),
        Entry(seq: 4, ts: ago(126), kind: "tool_call", text: "Read src/cart/total.ts", toolCallId: "t4", parent: "sa1", subagent: "agent-1", toolKind: "read",
              files: [Location(path: "src/cart/total.ts")], toolStatus: "completed"),
        // The first subagent starts one of its own (depth 2).
        Entry(seq: 5, ts: ago(125), kind: "subagent", text: "Read the invoice callers", toolCallId: "sb1", parent: "sa1", subagent: "agent-1", spawns: "agent-1-b",
              agentStatus: "running", toolKind: "other", toolStatus: "completed"),
        Entry(seq: 6, ts: ago(125), kind: "tool_call", text: "Read src/api/invoice.ts", toolCallId: "t5", parent: "sb1", subagent: "agent-1-b", toolKind: "read",
              files: [Location(path: "src/api/invoice.ts")], toolStatus: "completed"),
        Entry(seq: 7, ts: ago(124), kind: "subagent", text: "Check the tax tests for per-line rounding", toolCallId: "sa2", spawns: "agent-2", agentStatus: "done",
              toolKind: "other", toolStatus: "completed"),
    ] + (0..<6).map { i in
        Entry(seq: 8 + i, ts: ago(123 - i), kind: "tool_call", text: "Read src/cart/tax.test.ts", toolCallId: "u\(i)", parent: "sa2", subagent: "agent-2", toolKind: "read", toolStatus: "completed")
    } + [
        // The turn ends while the first subagent works on and asks: the
        // divider, then the sentence under it.
        Entry(seq: 14, ts: ago(65), kind: "turn_end", text: "end_turn"),
        Entry(seq: 15, ts: ago(60), kind: "permission", text: "Run grep -rn lineTax src", toolCallId: "t14", parent: "sa1", subagent: "agent-1", toolKind: "execute"),
    ]

    /// Sample subagents as reported by session.subagents.
    static let subagents: [Subagent] = [
        Subagent(id: "agent-1", task: "Find every caller of lineTax()", type: "general-purpose",
                 prompt: "Find every caller of lineTax() in src/ and list file and line.", status: "waits", tracked: true,
                 startedAt: ago(128), tools: 9, waiting: "s1:15", cancellable: true, depth: 1, spawn: "sa1", model: "Haiku 4.5"),
        Subagent(id: "agent-2", task: "Check the tax tests for per-line rounding", type: "general-purpose",
                 prompt: "Read test/cart/*.test.ts and list every assertion that expects tax rounded per line item, with file, line and the expected value. Mark each one with a TODO(per-order) comment; change nothing else.",
                 report: "Two tests assert per-line rounding: cart.test.ts:41 and :88.", status: "done", tracked: true,
                 startedAt: ago(124), endedAt: ago(59), tools: 4, files: ["/w/web/test/cart/cart.test.ts"], depth: 1, spawn: "sa2", model: "Haiku 4.5"),
        Subagent(id: "agent-1-b", task: "Read the invoice callers", status: "running", tracked: true, startedAt: ago(40), tools: 3,
                 depth: 2, parent: "agent-1", spawn: "sb1", model: "Haiku 4.5"),
    ]

    /// The prompts displayed in the subagent lanes.
    static let laneSubagents: [Subagent] = subagents.map { a in
        var a = a
        switch a.id {
        case "agent-1": a.prompt = "Find every function in src/ that calls lineTax(), with file and line, and say whether it rounds the result itself. Read only; change nothing."
        case "agent-1-b": a.prompt = "Read src/api/invoice.ts and src/api/credit.ts and say where they call lineTax()."
        case "agent-2": a.paths = ["test/cart/cart.test.ts"]
        default: break
        }
        return a
    }

    /// Entries for a subagent that started a child and is waiting on a
    /// tool call.
    static let laneEntries: [Entry] = [
        Entry(seq: 30, ts: ago(127), kind: "message", text: "I’ll grep for the call sites first, then read each caller.", subagent: "agent-1"),
        Entry(seq: 31, ts: ago(127), kind: "tool_call", text: "Grep lineTax src/", toolCallId: "l1", subagent: "agent-1", toolKind: "search", toolStatus: "completed"),
        Entry(seq: 32, ts: ago(126), kind: "tool_call", text: "Read src/cart/total.ts", toolCallId: "l2", subagent: "agent-1", toolKind: "read", toolStatus: "completed"),
        Entry(seq: 33, ts: ago(125), kind: "tool_call", text: "Read src/cart/line.ts", toolCallId: "l3", subagent: "agent-1", toolKind: "read", toolStatus: "completed"),
        Entry(seq: 34, ts: ago(40), kind: "subagent", text: "Read the invoice callers", toolCallId: "sb1", subagent: "agent-1", spawns: "agent-1-b",
              agentStatus: "running", toolKind: "other", toolStatus: "completed"),
        Entry(seq: 35, ts: ago(60), kind: "permission", text: "Run grep -rn lineTax src", toolCallId: "t14", subagent: "agent-1", toolKind: "execute"),
    ]

    /// The nested subagent’s entries.
    static let nestedLaneEntries: [Entry] = [
        Entry(seq: 40, ts: ago(39), kind: "tool_call", text: "Grep invoice src/api", toolCallId: "n1", subagent: "agent-1-b", toolKind: "search", toolStatus: "completed"),
        Entry(seq: 41, ts: ago(38), kind: "tool_call", text: "Read src/api/invoice.ts", toolCallId: "n2", subagent: "agent-1-b", toolKind: "read", toolStatus: "completed"),
        Entry(seq: 42, ts: ago(37), kind: "tool_call", text: "Read src/api/credit.ts", toolCallId: "n3", subagent: "agent-1-b", toolKind: "read", toolStatus: "completed"),
    ]

    /// The ended subagent's lane, its own entries.
    static let subagentFocusEntries: [Entry] = [
        Entry(seq: 20, ts: ago(123), kind: "message", text: "I'll look for rounding in the cart tests first.", subagent: "agent-2"),
        Entry(seq: 21, ts: ago(122), kind: "tool_call", text: "Grep \"round(\" test/cart", toolCallId: "f1", subagent: "agent-2", toolKind: "search", toolStatus: "completed"),
        Entry(seq: 22, ts: ago(121), kind: "tool_call", text: "Read test/cart/cart.test.ts", toolCallId: "f2", subagent: "agent-2", toolKind: "read", toolStatus: "completed"),
        Entry(seq: 23, ts: ago(120), kind: "tool_call", text: "Read test/fixtures/totals.json", toolCallId: "f3", subagent: "agent-2", toolKind: "read", toolStatus: "completed"),
        Entry(seq: 24, ts: ago(119), kind: "tool_call", text: "Edit test/cart/cart.test.ts +2", toolCallId: "f4", subagent: "agent-2", toolKind: "edit", toolStatus: "completed"),
        Entry(seq: 25, ts: ago(60), kind: "message", text: "Two tests assert per-line rounding: cart.test.ts:41 and :88.", subagent: "agent-2"),
    ]

    /// Turn four ends at sequence 14 with 4k tokens.
    static let subagentHistory: [Turn] = [(-3, 20_000), (-2, 24_000), (-1, 30_000), (14, 34_000)].map { seq, used in
        Turn(seq: seq, ts: ago(65), contextUsed: used, contextSize: 200_000)
    }

    static let approvalSubagent = Approval(
        id: "s1:15", sessionId: "s1", requestSeq: 15, requestedAt: ago(60), toolKind: "execute",
        title: "grep -rn lineTax src", detail: "grep -rn lineTax src",
        options: #"[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"always","name":"Always allow","kind":"allow_always"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]"#,
        subagent: "Find every caller of lineTax()")

    /// Three sessions work, nothing waits; coupon-api landed,
    /// search-ui opened its pull request.
    static var caughtUpStatus: StatusResult {
        var status = Fixtures.status
        for i in status.rows.indices {
            switch status.rows[i].ref {
            case "shop/checkout-v2":
                status.rows[i].session = session("s1", state: SessionState.running, since: ago(120), used: 34_000, size: 200_000, summary: "⚙ Bash npm test")
            case "blog/rss-fix":
                status.rows[i].session = session("s4", state: SessionState.running, since: ago(360), summary: "Resumed after the rate limit")
            case "shop/search-ui":
                status.rows[i].session = nil
                status.rows[i].workspace.repos = [repo("web", branch: "sulky/search-ui", pr: 57, prState: "open")]
                status.rows[i].workspace.repos[0].prChecks = "success"
            case "shop/coupon-api":
                status.rows[i].workspace.repos[0].landed = true
            case "blog/redesign":
                status.rows[i].workspace.state = WorkspaceState.ready
                status.rows[i].workspace.stateDetail = ""
            case "infra/tf-upgrade", "infra/dns-cleanup":
                status.rows[i].session = nil
            default: break
            }
        }
        return status
    }

    static let caughtUpDigest = (
        away: DigestResult(turns: 6, policyAnswers: 4, merged: [DigestPR(workspace: "shop/coupon-api", repo: "api", number: 41)],
                           opened: [DigestPR(workspace: "shop/search-ui", repo: "web", number: 57)]),
        today: DigestResult(merged: [DigestPR(workspace: "shop/coupon-api", repo: "api", number: 41)],
                            opened: [DigestPR(workspace: "shop/search-ui", repo: "web", number: 57)]),
        prunable: [PruneItem(workspace: "shop/coupon-api", reason: "landed")])

    static let agentCommands = [AgentCommand(name: "compact", description: "Clear the conversation but keep a summary"),
                                AgentCommand(name: "review", description: "Review the current changes", hint: "<focus>")]

    /// The facet panel and the tax card overlap.
    static let status: StatusResult = {
        var s = StatusResult(projects: [ProjectSummary(id: "shop", name: "shop"), ProjectSummary(id: "blog", name: "blog"),
                                        ProjectSummary(id: "infra", name: "infra")], rows: rows)
        s.conflicts = ["shop/cart-tax": [Conflict(with: "shop/search-ui", repo: "web", files: ["src/search/facets.tsx"])],
                       "shop/search-ui": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/search/facets.tsx"])]]
        return s
    }()

    /// The sidebar after the person's layout (boards 203, 204 and 211): shop,
    /// blog and website in no group, Work with infra and api, Private with
    /// dotfiles and recipes. The daemon sends the projects in this order.
    static let groupedStatus: StatusResult = {
        var s = status
        let apiRun = session("s8", state: SessionState.running, since: ago(180), summary: "⚙ Edit limits.go")
        s.rows += [
            row(website, "main", nil, kind: "main"),
            row(api, "main", nil, kind: "main"),
            row(api, "rate-limit-headers", apiRun, repos: [repo("api", branch: "sulky/rate-limit-headers")]),
            row(dotfiles, "main", nil, kind: "main"),
            row(dotfiles, "try-prompt", nil),
            row(recipes, "main", nil, kind: "main"),
        ]
        s.projects = [ProjectSummary(id: "shop", name: "shop"), ProjectSummary(id: "blog", name: "blog"), ProjectSummary(id: "website", name: "website"),
                      ProjectSummary(id: "infra", name: "infra", group: "Work"), ProjectSummary(id: "api", name: "api", group: "Work"),
                      ProjectSummary(id: "dotfiles", name: "dotfiles", group: "Private"), ProjectSummary(id: "recipes", name: "recipes", group: "Private")]
        return s
    }()

    /// Board 204, cell 4: blog dropped onto shop made the first group.
    static let newGroupStatus: StatusResult = {
        var s = groupedStatus
        s.projects = [ProjectSummary(id: "website", name: "website"),
                      ProjectSummary(id: "shop", name: "shop", group: "New Group"), ProjectSummary(id: "blog", name: "blog", group: "New Group"),
                      ProjectSummary(id: "infra", name: "infra", group: "Work"), ProjectSummary(id: "api", name: "api", group: "Work"),
                      ProjectSummary(id: "dotfiles", name: "dotfiles", group: "Private"), ProjectSummary(id: "recipes", name: "recipes", group: "Private")]
        return s
    }()

    static let checkoutDiff: [RepoDiff] = [
        RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3),
                                                        FileStat(path: "src/cart/tax.test.ts", added: 18),
                                                        FileStat(path: "src/cart/total.ts", added: 6, deleted: 4)], ahead: 3, behindOrigin: 1),
        RepoDiff(repo: "api", path: "/w/api"),
    ]

    // MARK: Git, diff, files

    static let taxPatch = """
    diff --git a/src/cart/tax.ts b/src/cart/tax.ts
    index 1a2b3c4..5d6e7f8 100644
    --- a/src/cart/tax.ts
    +++ b/src/cart/tax.ts
    @@ -18,7 +18,9 @@ export function lineTax(item)
       const rate = rates[item.region];
    -  return round(item.net * rate);
    +  return item.net * rate;
    +  // rounded once per order in orderTotal()
     }
    @@ -40,4 +42,6 @@ export function orderTotal(order)
       const net = sum(order.items.map(lineNet));
    +  const tax = round(sum(order.items.map(lineTax)));
    +  return net + tax;
    diff --git a/src/cart/tax.test.ts b/src/cart/tax.test.ts
    new file mode 100644
    --- /dev/null
    +++ b/src/cart/tax.test.ts
    @@ -0,0 +1,4 @@
    +import { orderTotal } from "./tax";
    +test("rounds once per order", () => {
    +  expect(orderTotal(order)).toBe(10.07);
    +});
    diff --git a/src/cart/total.ts b/src/cart/total.ts
    --- a/src/cart/total.ts
    +++ b/src/cart/total.ts
    @@ -3,4 +3,4 @@ import { lineTax } from "./tax";
     export function total(order) {
    -  return order.items.reduce((s, i) => s + lineTax(i), 0);
    +  return orderTotal(order);
     }
    diff --git a/.env b/.env
    new file mode 100644
    --- /dev/null
    +++ b/.env
    @@ -0,0 +1 @@
    +STRIPE_KEY=sk_test_local
    """

    /// checkout-v2's changes with their patch.
    static let patchDiff: [RepoDiff] = [
        RepoDiff(repo: "web", path: "/w/web", branch: "sulky/checkout-v2", base: "main", mergeBase: "4e1f0aa",
                 untracked: [".env"],
                 numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true),
                           FileStat(path: "src/cart/tax.test.ts", added: 18, status: "A"),
                           FileStat(path: "src/cart/total.ts", added: 6, deleted: 4, status: "M"),
                           FileStat(path: ".env", added: 1, status: "A", uncommitted: true)],
                 copyFiles: [".env"], ahead: 3, behindOrigin: 1, patch: taxPatch),
        RepoDiff(repo: "api", path: "/w/api", branch: "sulky/checkout-v2", base: "main", mergeBase: "9c0d1e2"),
    ]

    /// Checkout-v2's session, its turns (turn n ended at
    /// seq n·100), and which turns wrote each hunk.
    static let turnSession = Session(id: "s-checkout", harness: "claude", modelName: "Opus 5.5", state: SessionState.needsApproval, turnStartedAt: ago(60))
    static let diffTurns: [DiffTurn] = [
        (0, "Read the cart code"), (0, "Where are taxes computed?"), (0, "Plan the change"), (2, "Totals in cart"),
        (0, "Explain the rounding"), (1, "Fix test fixture"), (3, "Round per order"),
    ].enumerated().map { i, t in
        DiffTurn(number: i + 1, seq: (i + 1) * 100, startSeq: (i + 1) * 100 - 90, startedAt: ago((7 - i) * 600 + 240), files: t.0, prompt: t.1,
                 added: i == 0 ? nil : [0, 2_100, 3_400, 9_800, 1_200, 3_100, 28_000][i])
    }
    static let provenanceDiff: [RepoDiff] = {
        var d = patchDiff
        d[0].hunks = [Hunk(path: "src/cart/tax.ts", oldStart: 18, oldLines: 7, newStart: 18, newLines: 9, turns: [400]),
                      Hunk(path: "src/cart/tax.ts", oldStart: 40, oldLines: 4, newStart: 42, newLines: 6, turns: [700]),
                      Hunk(path: "src/cart/tax.test.ts", oldStart: 0, oldLines: 0, newStart: 1, newLines: 4, turns: [700]),
                      Hunk(path: "src/cart/total.ts", oldStart: 3, oldLines: 4, newStart: 3, newLines: 4, turns: [400])]
        return d
    }()

    /// Turn seven’s edit of tax.ts, agent message and divider.
    static let provenanceTurn: [Entry] = [
        Entry(seq: 690, ts: ago(160), kind: "prompt", text: "Tax should be rounded per order, not per line item."),
        Entry(seq: 695, ts: ago(120), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "e695", toolKind: "edit",
              files: [Location(path: "/w/web/src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 698, ts: ago(70), kind: "message", text: "Both edits are in."),
        Entry(seq: 700, ts: ago(60), kind: "turn_end", text: "end_turn"),
    ]

    /// A transcript containing three edits, a test run and the end of
    /// turn seven.
    static let turnSevenEdits: [Entry] = [
        Entry(seq: 690, ts: ago(160), kind: "prompt", text: "Tax should be rounded per order, not per line item. Fix it and run the tests."),
        Entry(seq: 695, ts: ago(150), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "e695", toolKind: "edit",
              files: [Location(path: "/w/web/src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 696, ts: ago(140), kind: "tool_call", text: "Edit src/cart/tax.test.ts +18", toolCallId: "e696", toolKind: "edit",
              files: [Location(path: "/w/web/src/cart/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 697, ts: ago(130), kind: "tool_call", text: "Edit src/cart/total.ts +6 −4", toolCallId: "e697", toolKind: "edit",
              files: [Location(path: "/w/web/src/cart/total.ts")], toolStatus: "completed"),
        Entry(seq: 698, ts: ago(100), kind: "tool_call", text: "Run npm test cart", toolCallId: "c698", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 699, ts: ago(62), kind: "message", text: "Tax is now rounded once per order; line items stay exact. The cart tests pass."),
        Entry(seq: 700, ts: ago(60), kind: "turn_end", text: "end_turn"),
    ]

    /// The session's diff those edits fold open to: tax.ts and total.ts as
    /// in `taxPatch`, the new test file whole (18 lines), every
    /// hunk by turn 7.
    static let turnSevenDiff: [RepoDiff] = {
        let test = """
        import { describe, it, expect } from "vitest";
        import { lineTax, orderTotal } from "./tax";
        import type { LineItem } from "./types";

        describe("orderTotal", () => {
          it("rounds tax once per order", () => {
            const order = { items: [item(0.335), item(0.335)] };
            expect(orderTotal(order)).toBe(1.67);
          });

          it("keeps line items exact", () => {
            expect(lineTax(item(0.335))).toBe(0.06365);
          });
        });

        function item(rate: number): LineItem {
          return { net: 1, rate, region: "de" };
        }
        """
        let testPatch = "diff --git a/src/cart/tax.test.ts b/src/cart/tax.test.ts\nnew file mode 100644\n--- /dev/null\n+++ b/src/cart/tax.test.ts\n@@ -0,0 +1,18 @@\n"
            + test.split(separator: "\n", omittingEmptySubsequences: false).map { "+" + $0 }.joined(separator: "\n") + "\n"
        let parts = taxPatch.components(separatedBy: "diff --git a/src/cart/tax.test.ts")
        let rest = parts[1].components(separatedBy: "diff --git a/src/cart/total.ts")[1]
        var d = patchDiff
        d[0].patch = parts[0] + testPatch + "diff --git a/src/cart/total.ts" + rest
        d[0].hunks = [Hunk(path: "src/cart/tax.ts", oldStart: 18, oldLines: 7, newStart: 18, newLines: 9, turns: [400]),
                      Hunk(path: "src/cart/tax.ts", oldStart: 40, oldLines: 4, newStart: 42, newLines: 6, turns: [700]),
                      Hunk(path: "src/cart/tax.test.ts", oldStart: 0, oldLines: 0, newStart: 1, newLines: 18, turns: [700]),
                      Hunk(path: "src/cart/total.ts", oldStart: 3, oldLines: 4, newStart: 3, newLines: 4, turns: [700])]
        return d
    }()

    /// The same, plus a deleted and an untracked file.
    static let filesDiff: [RepoDiff] = {
        var d = patchDiff
        d[0].numstat += [FileStat(path: "src/cart/round.ts", deleted: 9, status: "D"),
                         FileStat(path: "notes.md", added: 7, status: "A", uncommitted: true)]
        d[0].untracked.append("notes.md")
        return d
    }()

    /// `workspace.files` of checkout-v2 by repo path and folder.
    static let checkoutFiles: [String: [FileEntry]] = [
        "/w/web\u{0}": [FileEntry(name: ".github", path: ".github", dir: true), FileEntry(name: "src", path: "src", dir: true, status: "M"),
                        FileEntry(name: ".env", path: ".env", status: "?"), FileEntry(name: "notes.md", path: "notes.md", status: "?"),
                        FileEntry(name: "package.json", path: "package.json"), FileEntry(name: "README.md", path: "README.md")],
        "/w/web\u{0}src": [FileEntry(name: "cart", path: "src/cart", dir: true, status: "M"), FileEntry(name: "search", path: "src/search", dir: true)],
        "/w/web\u{0}src/cart": [FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M"),
                                FileEntry(name: "tax.test.ts", path: "src/cart/tax.test.ts"),
                                FileEntry(name: "total.ts", path: "src/cart/total.ts")],
        "/w/api\u{0}": [FileEntry(name: "src", path: "src", dir: true), FileEntry(name: "package.json", path: "package.json")],
    ]

    // MARK: Files in the session's place

    /// checkout-v2's diff with money.ts, which the person changed after the
    /// agent read it.
    static let browserDiff: [RepoDiff] = {
        var d = filesDiff
        d[0].numstat.append(FileStat(path: "src/lib/money.ts", added: 2, deleted: 1, status: "M", uncommitted: true))
        return d
    }()

    /// Sample repository tree with source folders and an ignored node_modules
    /// directory.
    static let browserFiles: [String: [FileEntry]] = [
        "/w/web\u{0}": [FileEntry(name: ".github", path: ".github", dir: true), FileEntry(name: "src", path: "src", dir: true, status: "M"),
                        FileEntry(name: "node_modules", path: "node_modules", dir: true, status: "!", ignored: true, count: 1284),
                        FileEntry(name: ".env", path: ".env", status: "?"), FileEntry(name: "notes.md", path: "notes.md", status: "?"),
                        FileEntry(name: "package.json", path: "package.json", read: true, readTurn: 300)],
        "/w/web\u{0}src": [FileEntry(name: "cart", path: "src/cart", dir: true, status: "M"), FileEntry(name: "lib", path: "src/lib", dir: true, status: "M"),
                           FileEntry(name: "search", path: "src/search", dir: true)],
        "/w/web\u{0}src/cart": [FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M", read: true, readTurn: 700),
                                FileEntry(name: "tax.test.ts", path: "src/cart/tax.test.ts", read: true, readTurn: 500),
                                FileEntry(name: "total.ts", path: "src/cart/total.ts", read: true, readTurn: 700)],
        "/w/web\u{0}src/lib": [FileEntry(name: "money.ts", path: "src/lib/money.ts", status: "M", read: true, readTurn: 300, stale: true),
                               FileEntry(name: "format.ts", path: "src/lib/format.ts")],
        "/w/api\u{0}": [FileEntry(name: "internal", path: "internal", dir: true)],
        "/w/api\u{0}internal": [FileEntry(name: "order", path: "internal/order", dir: true)],
        "/w/api\u{0}internal/order": [FileEntry(name: "totals.go", path: "internal/order/totals.go", read: true, readTurn: 200),
                                      FileEntry(name: "totals_test.go", path: "internal/order/totals_test.go")],
    ]

    /// `session.files_read` of checkout-v2 (turn n ended at seq n·100).
    static let browserSeen: [FileReadInfo] = [
        FileReadInfo(path: "/w/api/internal/order/totals.go", repo: "api", rel: "internal/order/totals.go", kind: "read", seq: 150, turn: 200),
        FileReadInfo(path: "/w/web/src/lib/money.ts", repo: "web", rel: "src/lib/money.ts", kind: "read", seq: 250, turn: 300, stale: true,
                     changedAt: ago(12 * 60)), // changed outside sulky
        FileReadInfo(path: "/w/web/src/cart/tax.ts", repo: "web", rel: "src/cart/tax.ts", kind: "read", seq: 260, turn: 300),
        FileReadInfo(path: "/w/web/package.json", repo: "web", rel: "package.json", kind: "read", seq: 270, turn: 300),
        FileReadInfo(path: "/w/web/src/cart/tax.test.ts", repo: "web", rel: "src/cart/tax.test.ts", kind: "edit", seq: 450, turn: 500),
        FileReadInfo(path: "/w/web/src/cart/tax.ts", repo: "web", rel: "src/cart/tax.ts", kind: "edit", seq: 650, turn: 700),
        FileReadInfo(path: "/w/web/src/cart/total.ts", repo: "web", rel: "src/cart/total.ts", kind: "read", seq: 690, turn: 0),
    ]

    /// Seven finished turns, so “turn 7” is seq 700.
    static let browserHistory: [Turn] = (1...7).map { Turn(seq: $0 * 100, ts: ago(900 - $0 * 100), startedAt: ago(900 - $0 * 100 + 40 + $0 * 12), contextUsed: 4_000 + $0 * 4_000, contextSize: 200_000) }

    /// File content annotated with the turns that wrote each line.
    static let taxFile = FileContent(repo: "web", path: "src/cart/tax.ts", size: 812, text: """
    import { round } from '../lib/money'
    import type { LineItem } from './types'

    /** Tax for one line, exact – no rounding here. */
    export function lineTax(item: LineItem): number {
      return item.price * item.qty * item.rate
    }

    /** Tax for the whole order, rounded once. */
    export function orderTax(items: LineItem[]): number {
      const exact = items.reduce((sum, i) => sum + lineTax(i), 0)
      return round(exact, 2)
    }

    export function taxBreakdown(items: LineItem[]) {
      const byRate = new Map<number, number>()
      for (const i of items) {
        byRate.set(i.rate, (byRate.get(i.rate) ?? 0) + lineTax(i))
      }
      return [...byRate].map(([rate, exact]) => ({
        rate,
        amount: round(exact, 2),
      }))
    }

    export const TAX_ROUNDING = 'per-order' as const
    """, turns: [LineTurns(from: 4, to: 7, turn: 700, session: "s1"), LineTurns(from: 15, to: 17, turn: 400, session: "s1"),
                 LineTurns(from: 18, to: 18, turn: 700, session: "s1"), LineTurns(from: 19, to: 24, turn: 400, session: "s1"),
                 LineTurns(from: 26, to: 26, turn: 700, session: "s1")])

    /// ⌘P for “tot” and ⇧⌘F for “round(”.
    static let quickTot: [FileEntry] = [
        FileEntry(name: "total.ts", path: "src/cart/total.ts", status: "M", repo: "web", why: "changed", read: true, readTurn: 700),
        FileEntry(name: "totals.go", path: "internal/order/totals.go", repo: "api", why: "read", read: true, readTurn: 200),
        FileEntry(name: "totals_test.go", path: "internal/order/totals_test.go", repo: "api"),
        FileEntry(name: "checkout-total.png", path: "img/checkout-total.png", repo: "docs"),
    ]
    /// ⌘P with nothing typed: the daemon's ranking by why.
    static let quickEmpty: [FileEntry] = [
        FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M", repo: "web", why: "changed", read: true, readTurn: 700),
        FileEntry(name: "tax.test.ts", path: "src/cart/tax.test.ts", status: "A", repo: "web", why: "changed"),
        FileEntry(name: "total.ts", path: "src/cart/total.ts", status: "M", repo: "web", why: "changed"),
        FileEntry(name: "money.ts", path: "src/lib/money.ts", repo: "web", why: "read", read: true, readTurn: 200),
        FileEntry(name: "totals.go", path: "internal/order/totals.go", repo: "api", why: "read", read: true, readTurn: 200),
        FileEntry(name: "notes.md", path: "notes.md", repo: "web", why: "recent"),
    ]
    static let grepRound: [GrepHit] = [
        GrepHit(repo: "web", path: "src/cart/tax.ts", line: 12, column: 10, text: "  return round(exact, 2)"),
        GrepHit(repo: "web", path: "src/cart/tax.ts", line: 22, column: 13, text: "    amount: round(exact, 2),"),
        GrepHit(repo: "web", path: "src/cart/total.ts", line: 31, column: 17, text: "  const total = round(sub - discount, 2)"),
        GrepHit(repo: "web", path: "src/lib/money.ts", line: 4, column: 17, text: "export function round(n: number, d = 2) {"),
    ]

    static let packageJSON = FileContent(repo: "web", path: "package.json", size: 160, text: """
    {
      "name": "shop-web",
      "private": true,
      "scripts": {
        "dev": "vite --port $PORT",
        "test": "vitest run"
      }
    }
    """)

    /// Overlaps: checkout-v2 and cart-tax change the same lines
    /// of tax.ts; search-ui and cart-tax different lines of facets.tsx.
    static let conflicts: [String: [Conflict]] = [
        "shop/checkout-v2": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/cart/tax.ts"], sameLines: ["src/cart/tax.ts"],
                                      ranges: ["src/cart/tax.ts": [LineRange(from: 18, to: 21)]])],
        "shop/cart-tax": [Conflict(with: "shop/checkout-v2", repo: "web", files: ["src/cart/tax.ts"], sameLines: ["src/cart/tax.ts"],
                                   ranges: ["src/cart/tax.ts": [LineRange(from: 18, to: 21)]]),
                          Conflict(with: "shop/search-ui", repo: "web", files: ["src/search/facets.tsx"])],
        "shop/search-ui": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/search/facets.tsx"])],
    ]

    /// Project › Git: `workspace.list` of shop with landed.
    static let shopGit: ProjectGitData = {
        func ws(_ name: String, _ repos: [WorkspaceRepo]) -> Workspace {
            Workspace(id: "shop-\(name)", projectId: "shop", name: name, kind: "worktree", state: "ready", repos: repos, title: titles[name] ?? "")
        }
        func r(_ name: String, _ branch: String, ahead: Int, origin: Int, added: Int = 0, deleted: Int = 0, pr: Int = 0, state: String = "",
               checks: String = "", landed: Bool = false) -> WorkspaceRepo {
            WorkspaceRepo(repoId: name, path: "/w/\(name)", branch: "sulky/\(branch)", base: "main", isWorktree: true, prNumber: pr, prUrl: pr > 0 ? "https://github.com/shop/\(name)/pull/\(pr)" : "",
                          prState: state, prChecks: checks, ahead: ahead, behindOrigin: origin, added: added, deleted: deleted, landed: landed, landedBy: landed ? "pr" : "")
        }
        return ProjectGitData(workspaces: [
            ws("checkout-v2", [r("web", "checkout-v2", ahead: 3, origin: 1, added: 36, deleted: 7), r("api", "checkout-v2", ahead: 0, origin: 0)]),
            ws("search-ui", [r("web", "search-ui", ahead: 5, origin: 1, added: 41, deleted: 17, pr: 58, state: "draft", checks: "pending")]),
            ws("cart-tax", [r("web", "cart-tax", ahead: 1, origin: 0, added: 8, deleted: 2)]),
            ws("coupon-api", [r("api", "coupon-api", ahead: 0, origin: 0, pr: 41, state: "merged", checks: "success", landed: true)]),
            ws("promo", [r("web", "promo", ahead: 2, origin: 4, pr: 33, state: "closed")]),
        ], forge: github, orphans: [NSHomeDirectory() + "/.sulky/worktrees/shop/tmp-1/web"], interval: "30s")
    }()

    /// Git across every project: shop, blog on GitHub, infra
    /// on GitLab, notes without a workspace.
    static let gitAcross: [String: ProjectGitData] = {
        func ws(_ project: String, _ name: String, _ repos: [WorkspaceRepo]) -> Workspace {
            Workspace(id: "\(project)-\(name)", projectId: project, name: name, kind: "worktree", state: "ready", repos: repos, title: titles[name] ?? "")
        }
        func r(_ name: String, _ branch: String, ahead: Int, origin: Int, added: Int = 0, deleted: Int = 0, pr: Int = 0, state: String = "",
               checks: String = "", landed: Bool = false, gitlab: Bool = false) -> WorkspaceRepo {
            var repo = WorkspaceRepo(repoId: name, path: "/w/\(name)", branch: "sulky/\(branch)", base: "main", isWorktree: true, prNumber: pr,
                                     prUrl: pr > 0 ? "https://github.com/o/\(name)/pull/\(pr)" : "", prState: state, prChecks: checks, ahead: ahead,
                                     behindOrigin: origin, added: added, deleted: deleted, landed: landed, landedBy: landed ? "pr" : "")
            repo.ownCommits = landed
            repo.forge = gitlab ? ForgeType.gitlab : ForgeType.github
            repo.forgeHost = gitlab ? "gitlab.example.com" : "github.com"
            return repo
        }
        return [
            "shop": ProjectGitData(workspaces: [
                ws("shop", "checkout-v2", [r("web", "checkout-v2", ahead: 3, origin: 1, added: 36, deleted: 7)]),
                ws("shop", "search-ui", [r("web", "search-ui", ahead: 5, origin: 1, added: 41, deleted: 17, pr: 58, state: "draft", checks: "pending")]),
                ws("shop", "cart-tax", [r("web", "cart-tax", ahead: 1, origin: 0, added: 8, deleted: 2)]),
                ws("shop", "coupon-api", [r("api", "coupon-api", ahead: 0, origin: 0, pr: 41, state: "merged", checks: "success", landed: true)]),
            ], forge: github),
            "blog": ProjectGitData(workspaces: [
                ws("blog", "rss-fix", [r("site", "rss-fix", ahead: 2, origin: 0, added: 14, deleted: 3, pr: 12, state: "open", checks: "success")]),
                ws("blog", "redesign", [r("site", "redesign", ahead: 0, origin: 0)]),
            ], forge: github),
            "infra": ProjectGitData(workspaces: [
                ws("infra", "tf-upgrade", [r("infra", "tf-upgrade", ahead: 0, origin: 2, added: 120, deleted: 88, gitlab: true)]),
                ws("infra", "dns-cleanup", [r("infra", "dns-cleanup", ahead: 1, origin: 0, added: 6, deleted: 2, pr: 7, state: "open", gitlab: true)]),
            ], forge: github),
            "notes": ProjectGitData(forge: github),
        ]
    }()

    /// Two workspaces change overlapping lines of tax.ts.
    static let gitAcrossConflicts: [String: [Conflict]] = [
        "shop/search-ui": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/cart/tax.ts"], sameLines: ["src/cart/tax.ts"],
                                    ranges: ["src/cart/tax.ts": [LineRange(from: 18, to: 24)]])],
        "shop/cart-tax": [Conflict(with: "shop/search-ui", repo: "web", files: ["src/cart/tax.ts"], sameLines: ["src/cart/tax.ts"],
                                   ranges: ["src/cart/tax.ts": [LineRange(from: 18, to: 24)]])],
    ]

    static let history: [Turn] = [6, 9, 12, 15, 18, 24, 33, 51, 63, 78, 92, 142].enumerated().map { i, k in
        Turn(seq: i + 1, ts: ago(600 - i * 40), contextUsed: k * 1000, contextSize: 200_000)
    }
    // MARK: Settings

    static let shopConfig = ProjectConfig(
        id: "shop", name: "shop", harness: "claude", model: "opus", mode: "default", effort: "high", defaultStop: "ask", approvals: "ask",
        copyFiles: [".env", ".env.local"], setup: "npm ci", run: "npm run dev", notify: true, commitTrailer: true, sulkyTools: true, agentPrs: "propose", maxAgentWorkspaces: 3,
        repos: [ProjectRepo(name: "web", path: NSHomeDirectory() + "/code/shop-web", defaultBranch: "main"),
                ProjectRepo(name: "api", path: NSHomeDirectory() + "/code/shop-api", defaultBranch: "main"),
                ProjectRepo(name: "docs", path: NSHomeDirectory() + "/code/shop-docs")],
        mcp: [MCPInfo(name: "github", command: ["github-mcp"], envKeys: ["GITHUB_TOKEN"]),
              MCPInfo(name: "docs", type: "http", url: "https://docs.example/mcp", headerKeys: ["Authorization"])],
        guarded: true)

    static let shopFindings = [InstructionFinding(repo: "api", level: "ok", message: "AGENTS.md is the single source for all harnesses"),
                               InstructionFinding(repo: "web", level: "ok", message: "AGENTS.md is the single source for all harnesses")]

    /// What Claude's adapter offers in a project that asks.
    static let claudeOptions = SessionOptions(sessionId: "s1", options: [
        SessionOption(id: "model", name: "Model", kind: OptionKind.model, current: "opus",
                      values: [OptionValue(value: "opus", name: "Opus 5.5"), OptionValue(value: "sonnet", name: "Sonnet 5.5")]),
        SessionOption(id: "mode", name: "Mode", kind: OptionKind.mode, current: "default",
                      values: [OptionValue(value: "default", asks: true), OptionValue(value: "plan", asks: true), OptionValue(value: "acceptEdits"),
                               OptionValue(value: "auto"), OptionValue(value: "bypassPermissions")]),
        SessionOption(id: "effort", name: "Effort", kind: OptionKind.effort, current: "high",
                      values: ["low", "medium", "high", "max"].map { OptionValue(value: $0) }),
    ], guarded: true)

    static let harnesses = [
        HarnessInfo(name: "claude", command: ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.9.3"], auth: "subscription",
                    ask: "mode default", installed: true, path: "/opt/homebrew/bin/npx", version: "@agentclientprotocol/claude-agent-acp@0.9.3",
                    loginProvider: "Claude", cliVersion: "2.1.240"),
        HarnessInfo(name: "opencode", command: ["opencode", "acp"], auth: "api_key", keyEnv: "ANTHROPIC_API_KEY", keyStored: true,
                    ask: "env OPENCODE_PERMISSION", askSkipsMcp: true, installed: true, path: "/opt/homebrew/bin/opencode", version: "opencode 1.4.2"),
    ]

    /// Codex signs in with ChatGPT (a login file). Only Settings ›
    /// Harnesses lists it, so the creating sheets keep two harnesses.
    static let codex = HarnessInfo(name: "codex", command: ["npx", "-y", "@agentclientprotocol/codex-acp@2.13.0"], auth: "subscription", keyEnv: "OPENAI_API_KEY",
                                   ask: "mode read-only", installed: true, path: "/opt/homebrew/bin/npx", version: "@agentclientprotocol/codex-acp@2.13.0",
                                   login: "file:~/.codex/auth.json", loginChecked: true, loginProvider: "ChatGPT")

    /// What OpenCode offers.
    static let openCodeOptions = SessionOptions(sessionId: "s2", options: [
        SessionOption(id: "model", name: "Model", kind: OptionKind.model, current: "sonnet",
                      values: [OptionValue(value: "sonnet", name: "Sonnet 5.5"), OptionValue(value: "opus", name: "Opus 5.5")]),
        SessionOption(id: "mode", name: "Mode", kind: OptionKind.mode, current: "build", values: [OptionValue(value: "build"), OptionValue(value: "plan")]),
        SessionOption(id: "effort", name: "Effort", kind: OptionKind.effort, current: "high", values: ["low", "medium", "high"].map { OptionValue(value: $0) }),
    ])

    /// A model for the creating sheets: the project's
    /// keys, what Claude offers, the harnesses, and shop's own checkout.
    static func creating(_ base: StatusResult = status) -> AppModel {
        var status = base
        status.rows.removeAll { $0.ref == "shop/main" }
        status.rows.append(row(shop, "main", nil, repos: ["web", "api", "docs"].map { name in
            WorkspaceRepo(repoId: "shop/\(name)", path: "/code/shop-\(name)", base: name == "docs" ? "" : "main")
        }, kind: "main"))
        let m = AppModel.staged(status: status, inbox: [], harnesses: harnesses)
        var config = shopConfig
        config.teardown = "docker compose down"
        m.projectConfigs["shop"] = config
        m.harnessOptions["claude"] = claudeOptions
        return m
    }

    /// The dry run of New Workspace: web and api get worktrees
    /// from main, docs is referenced, the next block is free.
    static let newWorkspace = Workspace(projectId: "shop", name: "checkout-v3", kind: "worktree", portBase: 10070, state: "setting_up",
                                        repos: ["web", "api"].map { WorkspaceRepo(repoId: "shop/\($0)", path: "/code/shop/checkout-v3/\($0)", branch: "sulky/checkout-v3",
                                                                                   base: "main", isWorktree: true) }
                                            + [WorkspaceRepo(repoId: "shop/docs", path: "/code/shop-docs")])

    static let harnessChecks = [CheckItem(id: "harness:claude", title: "harness claude", status: CheckStatus.ok),
                                CheckItem(id: "harness:codex", title: "harness codex", status: CheckStatus.ok)]

    /// Two forge accounts backed by keychain credentials.
    static let github = ForgeStatusResult(name: "github", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: "keychain", user: "octo-dev",
                                          forges: [ForgeAccount(forge: "github", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: "keychain", user: "octo-dev"),
                                                   ForgeAccount(forge: "gitlab", host: "gitlab.example.com", apiUrl: "https://gitlab.example.com/api/v4",
                                                                hosts: ["gitlab.example.com"], tokenSource: "keychain", user: "octo")])

    static let shopRules = [
        PolicyRule(index: 0, kind: "read", action: PolicyAction.allow, hash: "h0", hits7d: 412),
        PolicyRule(index: 1, name: "lint", kind: "execute", command: "^(npm (test|run lint)|go test)", action: PolicyAction.allow, hash: "h1", hits7d: 96),
        PolicyRule(index: 2, name: "push", kind: "execute", command: "^git push", action: PolicyAction.ask, hash: "h2", hits7d: 4),
        PolicyRule(index: 3, kind: "execute", command: "rm -rf|sudo", action: PolicyAction.deny, hash: "h3", hits7d: 1),
    ]
    // MARK: Search, activity, usage

    /// A hit with the matches of `words` underlined (code points).
    static func hit(_ ws: String, _ project: String, session: String, seq: Int, ago seconds: Int, kind: String, _ snippet: String,
                    words: [String], archived: Bool = false) -> SearchHit {
        let scalars = Array(snippet.lowercased().unicodeScalars)
        var ranges: [SearchRange] = []
        for w in words {
            let needle = Array(w.lowercased().unicodeScalars)
            var i = 0
            while i + needle.count <= scalars.count {
                if Array(scalars[i..<(i + needle.count)]) == needle { ranges.append(SearchRange(from: i, to: i + needle.count)); i += needle.count } else { i += 1 }
            }
        }
        return SearchHit(sessionId: session, workspace: "\(project)/\(ws)", workspaceId: "\(project)-\(ws)", archived: archived, projectId: project,
                         seq: seq, ts: ago(seconds), kind: kind, snippet: snippet, highlights: ranges)
    }

    /// “rounding” across sessions.
    static let roundingHits: [SearchHit] = [
        hit("checkout-v2", "shop", session: "s1", seq: 1, ago: 2 * 3600, kind: "prompt",
            "Tax should be rounded per order, not per line item. Fix it and run the tests.", words: ["rounded"]),
        hit("cart-tax", "shop", session: "s6", seq: 14, ago: 86400, kind: "message",
            "…keeps line items unrounded until the order total is known", words: ["round"]),
        hit("coupon-api", "shop", session: "s8", seq: 9, ago: 3 * 86400, kind: "tool_call", "Edit src/coupon/round.ts", words: ["round"]),
        hit("rss-fix", "blog", session: "s4", seq: 22, ago: 5 * 86400, kind: "message",
            "dates are rounded to the day before they go into the feed", words: ["rounded"]),
        hit("promo", "shop", session: "s9", seq: 3, ago: 9 * 86400, kind: "prompt",
            "Round the discount before tax, like checkout does", words: ["round"], archived: true),
    ]

    /// Unix ms at a clock time today.
    static func at(_ hour: Int, _ minute: Int) -> Int { today(hour, minute) * 1000 }

    static func span(_ session: String, _ state: String, _ from: (Int, Int), _ to: (Int, Int)) -> StateSpan {
        StateSpan(session: session, state: state, from: at(from.0, from.1), to: at(to.0, to.1))
    }

    /// shop over the last four hours: checkout-v2 waits for an
    /// approval, search-ui for an answer, cart-tax runs, coupon-api ran in
    /// the morning.
    static let shopActivity = ProjectActivityResult(project: "shop", from: at(9, 57), to: at(13, 57), lanes: [
        ActivityLane(workspace: "shop/checkout-v2", workspaceId: "shop-checkout-v2", spans: [
            span("s1", SessionState.running, (12, 20), (12, 41)), span("s1", SessionState.awaitingInput, (12, 41), (12, 58)),
            span("s1", SessionState.running, (12, 58), (13, 4)), span("s1", SessionState.needsApproval, (13, 4), (13, 6)),
            span("s1", SessionState.running, (13, 6), (13, 30)), span("s1", SessionState.awaitingInput, (13, 30), (13, 48)),
            span("s1", SessionState.running, (13, 48), (13, 55)), span("s1", SessionState.needsApproval, (13, 55), (13, 57)),
        ], commits: [CommitInfo(repo: "web", sha: "a41c2e0f3b", subject: "Round tax per order", time: at(13, 15))]),
        ActivityLane(workspace: "shop/search-ui", workspaceId: "shop-search-ui", spans: [
            span("s2", SessionState.running, (12, 35), (13, 15)), span("s2", SessionState.awaitingInput, (13, 15), (13, 28)),
            span("s2", SessionState.running, (13, 28), (13, 51)), span("s2", SessionState.awaitingInput, (13, 51), (13, 57)),
        ]),
        ActivityLane(workspace: "shop/cart-tax", workspaceId: "shop-cart-tax", spans: [
            span("s6", SessionState.running, (11, 5), (12, 0)), span("s6", SessionState.awaitingInput, (12, 0), (13, 52)),
            span("s6", SessionState.running, (13, 52), (13, 57)),
        ], commits: [CommitInfo(repo: "web", sha: "77e01bd9c2", subject: "Keep line items exact", time: at(11, 58))]),
        ActivityLane(workspace: "shop/coupon-api", workspaceId: "shop-coupon-api", spans: [
            span("s8", SessionState.running, (10, 20), (10, 52)),
        ], commits: [CommitInfo(repo: "api", sha: "5c9d2a17e4", subject: "Round coupons like tax", time: at(10, 50))]),
    ])

    /// blog over the same four hours: rss-fix ran into its
    /// limit, redesign's setup failed right after it started.
    static let blogActivity = ProjectActivityResult(project: "blog", from: at(9, 57), to: at(13, 57), lanes: [
        ActivityLane(workspace: "blog/main", workspaceId: "blog-main"),
        ActivityLane(workspace: "blog/redesign", workspaceId: "blog-redesign", spans: [
            span("s3", SessionState.starting, (13, 49), (13, 52)), span("s3", SessionState.setupFailed, (13, 52), (13, 57)),
        ]),
        ActivityLane(workspace: "blog/rss-fix", workspaceId: "blog-rss-fix", spans: [
            span("s4", SessionState.running, (11, 9), (11, 52)), span("s4", SessionState.awaitingInput, (11, 52), (12, 45)),
            span("s4", SessionState.running, (12, 45), (13, 43)), span("s4", SessionState.rateLimited, (13, 43), (13, 57)),
        ]),
    ])

    /// infra over the same four hours: tf-upgrade stalled in
    /// its second turn, dns-cleanup was handed off an hour ago.
    static let infraActivity = ProjectActivityResult(project: "infra", from: at(9, 57), to: at(13, 57), lanes: [
        ActivityLane(workspace: "infra/dns-cleanup", workspaceId: "infra-dns-cleanup", spans: [
            span("s7", SessionState.running, (10, 45), (11, 30)), span("s7", SessionState.awaitingInput, (11, 30), (11, 40)),
            span("s7", SessionState.running, (11, 40), (12, 57)), span("s7", SessionState.external, (12, 57), (13, 57)),
        ]),
        ActivityLane(workspace: "infra/tf-upgrade", workspaceId: "infra-tf-upgrade", spans: [
            span("s5", SessionState.running, (10, 16), (11, 28)), span("s5", SessionState.awaitingInput, (11, 28), (12, 21)),
            span("s5", SessionState.running, (12, 21), (13, 45)), span("s5", SessionState.stalled, (13, 45), (13, 57)),
        ], commits: [CommitInfo(repo: "tf", sha: "c03be71a58", subject: "Bump the AWS provider to 6.0", time: at(11, 20))]),
    ])

    /// checkout-v2's last turn, for the pane under the tape.
    static let shopActivityEntries: [String: [Entry]] = [
        "s1": [
            Entry(seq: 60, ts: at(13, 48), kind: "prompt", text: "Run the tests again after the rounding change."),
            Entry(seq: 61, ts: at(13, 49), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolKind: "edit"),
            Entry(seq: 62, ts: at(13, 51), kind: "decision", text: "allow_once: npm run lint", toolKind: "execute"),
            Entry(seq: 63, ts: at(13, 55), kind: "permission", text: "npm test -- --watch=false", toolKind: "execute"),
        ],
    ]

    /// `tokens` in thousands, split as a turn's usage roughly is (most of
    /// it read from the cache).
    static func usage(_ harness: String, _ auth: String, _ sessions: Int, cost: Double = 0, costed: Int? = nil, tokens: Int = 0) -> UsageRow {
        UsageRow(harness: harness, authMode: auth, currency: cost > 0 ? "USD" : "", sessions: sessions, costed: costed ?? (cost > 0 ? sessions : 0), cost: cost,
                 turns: sessions * 6, inputTokens: tokens * 100, outputTokens: tokens * 50, cacheReadTokens: tokens * 800, cacheWriteTokens: tokens * 50)
    }

    /// Seven days of usage and the plan windows reported by Claude.
    static let planWindows: [PlanWindow] = {
        let reading = { (h: Int, m: Int, u: Double) in PlanReading(ts: today(h, m) * 1000, utilization: u) }
        let five = PlanWindow(harness: "claude", window: "five_hour", status: "allowed_warning", utilization: 0.70, resetsAt: today(15, 40),
                              updatedAt: ago(12 * 60), sessionId: "s1",
                              readings: [reading(11, 20, 0.14), reading(12, 5, 0.31), reading(12, 50, 0.48), reading(13, 20, 0.60), reading(13, 45, 0.70)])
        let monday = Calendar.current.nextDate(after: now, matching: DateComponents(hour: 9, minute: 0, weekday: 2), matchingPolicy: .nextTime)!
        let start = monday.addingTimeInterval(-7 * 86400)
        let weekReadings = [0.08, 0.17, 0.26, 0.33].enumerated().compactMap { i, u -> PlanReading? in
            let at = start.addingTimeInterval(Double(i + 1) * 86400 * 0.6)
            return at < now ? PlanReading(ts: Int(at.timeIntervalSince1970 * 1000), utilization: u) : nil
        } + [PlanReading(ts: ago(12 * 60), utilization: 0.41)]
        let week = PlanWindow(harness: "claude", window: "seven_day", status: "allowed", utilization: 0.41, resetsAt: Int(monday.timeIntervalSince1970),
                              updatedAt: ago(12 * 60), sessionId: "s1", readings: weekReadings)
        return [five, week]
    }()

    /// Plan windows for two accounts: Claude
    /// Code's 5-hour window at 62 %, reported 12 minutes ago, its week at
    /// 31 % (Monday 09:00); Codex as the daemon polls it, a minute ago: the
    /// 5-hour window at 34 % (resets 17:10), the week at 12 % (Tuesday
    /// 10:00). In `account.usage`'s order, Claude Code first. The board's
    /// reset of 15:40 would put 62 % right on even use; 15:50 keeps the
    /// board's “ahead” with its projection.
    static let twoAccountPlanWindows: [PlanWindow] = {
        let reading = { (h: Int, m: Int, u: Double) in PlanReading(ts: today(h, m) * 1000, utilization: u) }
        let claudeFive = PlanWindow(harness: "claude", window: "five_hour", status: "allowed", utilization: 0.62, resetsAt: today(15, 50),
                                    updatedAt: ago(12 * 60), sessionId: "s1",
                                    readings: [reading(11, 20, 0.12), reading(12, 5, 0.27), reading(12, 50, 0.42), reading(13, 20, 0.53), reading(13, 45, 0.62)])
        let clock = now
        let next = { (weekday: Int, hour: Int) -> Date in
            Calendar.current.nextDate(after: clock, matching: DateComponents(hour: hour, minute: 0, weekday: weekday), matchingPolicy: .nextTime)!
        }
        let weekReadings = { (end: Date, shares: [Double], last: Double, age: Int) -> [PlanReading] in
            let start = end.addingTimeInterval(-7 * 86400)
            let at = clock.addingTimeInterval(-Double(age))
            return shares.enumerated().compactMap { i, u -> PlanReading? in
                let t = start.addingTimeInterval(Double(i + 1) * 86400 * 0.6)
                return t < at ? PlanReading(ts: Int(t.timeIntervalSince1970 * 1000), utilization: min(u, last)) : nil
            } + [PlanReading(ts: Int(at.timeIntervalSince1970 * 1000), utilization: last)]
        }
        let monday = next(2, 9)
        let claudeWeek = PlanWindow(harness: "claude", window: "seven_day", status: "allowed", utilization: 0.31, resetsAt: Int(monday.timeIntervalSince1970),
                                    updatedAt: ago(12 * 60), sessionId: "s1", readings: weekReadings(monday, [0.06, 0.13, 0.20, 0.26], 0.31, 12 * 60))
        let codexFive = PlanWindow(harness: "codex", window: "five_hour", status: "allowed", utilization: 0.34, resetsAt: today(17, 10),
                                   updatedAt: ago(60),
                                   readings: [reading(12, 40, 0.06), reading(13, 5, 0.16), reading(13, 30, 0.26), reading(13, 56, 0.34)])
        let tuesday = next(3, 10)
        let codexWeek = PlanWindow(harness: "codex", window: "seven_day", status: "allowed", utilization: 0.12, resetsAt: Int(tuesday.timeIntervalSince1970),
                                   updatedAt: ago(60), readings: weekReadings(tuesday, [0.03, 0.06, 0.09], 0.12, 60))
        return [claudeFive, claudeWeek, codexFive, codexWeek]
    }()

    /// The same two accounts with Codex at its 5-hour limit (“Two
    /// accounts, one at its limit”): the tile follows Codex.
    static let codexLimitPlanWindows: [PlanWindow] = twoAccountPlanWindows.map { w in
        guard w.harness == "codex", w.window == "five_hour" else { return w }
        var l = w
        l.utilization = 1
        l.status = "rejected"
        l.updatedAt = ago(30)
        l.readings = w.readings + [PlanReading(ts: ago(30), utilization: 1)]
        return l
    }

    /// Today over every project (`project.usage` without a project): 37
    /// turns in 4 workspaces, 3h 12m of agent time, 1.24M tokens of which
    /// 92 % came from the cache, $4.18 on an API key, and the boards' 14
    /// days of turns (DAYS14).
    static let footUsage: ProjectUsageResult = {
        let days = [5, 9, 7, 14, 3, 2, 11, 16, 12, 18, 9, 6, 15, 20]
        let start = Calendar.current.date(byAdding: .day, value: -13, to: now)!
        return ProjectUsageResult(
            rows: [UsageRow(harness: "claude", authMode: "subscription", sessions: 4, turns: 31,
                            inputTokens: 30_000, outputTokens: 31_200, cacheReadTokens: 1_100_000, cacheWriteTokens: 18_000),
                   UsageRow(harness: "opencode", authMode: "api_key", currency: "USD", sessions: 1, costed: 1, cost: 4.18, turns: 6,
                            inputTokens: 10_000, outputTokens: 8_000, cacheReadTokens: 40_800, cacheWriteTokens: 2_000)],
            byWorkspace: [UsageWorkspace(workspace: "shop/checkout-v2", turns: 16, turnSeconds: 5_400),
                          UsageWorkspace(workspace: "shop/search-ui", turns: 10, turnSeconds: 3_600),
                          UsageWorkspace(workspace: "blog/redesign", turns: 6, turnSeconds: 1_800),
                          UsageWorkspace(workspace: "infra/tf-upgrade", turns: 5, turnSeconds: 720)],
            byDay: days.enumerated().map { i, n in
                UsageDay(day: Calendar.current.date(byAdding: .day, value: i, to: start)!.formatted(.iso8601.year().month().day()), turns: n)
            })
    }()
    static let footDigest = DigestResult(merged: [DigestPR(workspace: "shop/coupon-api", repo: "api", number: 41),
                                                  DigestPR(workspace: "blog/rss-fix", repo: "blog", number: 12)])
    static let foot = FootUsage(footUsage, digest: footDigest)

    /// The same windows while Claude names no share (“not near
    /// the limit”), reported 3 minutes ago.
    static let quietPlanWindows: [PlanWindow] = planWindows.map { w in
        var q = w
        q.utilization = nil
        q.status = "allowed"
        q.updatedAt = ago(3 * 60)
        q.readings = []
        return q
    }

    /// The last local days up to today as `by_day` names them, one per
    /// step (0 none, 1…4 up to 1M tokens), oldest first.
    static func usageDays(_ steps: [Int]) -> [UsageDay] {
        let kilo = [0, 200, 450, 700, 1_000]
        return zip(UsageScope.days(now: now, calendar: .current, count: steps.count), steps).map { day, step in
            let k = kilo[step]
            return UsageDay(day: day, turns: k / 50, inputTokens: k * 100, outputTokens: k * 50, cacheReadTokens: k * 800, cacheWriteTokens: k * 50)
        }
    }

    static let usageData: UsageData = {
        var d = UsageData()
        d.projects = [
            // Shares of tokens over 7 days: shop 54 %, blog 28 %, infra 18 %.
            ("shop", UsageData.Usage(today: [usage("claude", "subscription", 3, cost: 4.1, tokens: 400), usage("opencode", "api_key", 2, cost: 6.4, tokens: 150)],
                                     week: [usage("claude", "subscription", 14, cost: 38.2, tokens: 2_100), usage("opencode", "api_key", 5, cost: 31.4, tokens: 600)],
                                     month: [usage("claude", "subscription", 30, cost: 88, tokens: 5_000), usage("opencode", "api_key", 9, cost: 88.2, tokens: 1_600)])),
            ("blog", UsageData.Usage(today: [usage("claude", "subscription", 2, tokens: 300)], week: [usage("claude", "subscription", 7, tokens: 1_400)],
                                     month: [usage("claude", "subscription", 12, tokens: 2_600), usage("opencode", "api_key", 2, cost: 4.1, costed: 1, tokens: 200)])),
            ("infra", UsageData.Usage(week: [usage("claude", "subscription", 5, tokens: 900)], month: [usage("claude", "subscription", 9, tokens: 1_700)])),
        ]
        // Models over 7 days: Opus 5.5 71 %, Sonnet 5.5 27 %, Haiku 5.5 2 %
        // (tokens in thousands, as `usage`).
        let model = { (name: String, turns: Int, k: Int) in
            UsageModel(model: name, harness: "claude", authMode: "subscription", turns: turns, inputTokens: k * 100, outputTokens: k * 50,
                       cacheReadTokens: k * 800, cacheWriteTokens: k * 50)
        }
        let workspace = { (ref: String, turns: Int, k: Int) in
            UsageWorkspace(workspace: ref, workspaceId: ref.replacingOccurrences(of: "/", with: "-"), turns: turns,
                           inputTokens: k * 100, outputTokens: k * 50, cacheReadTokens: k * 800, cacheWriteTokens: k * 50, turnSeconds: turns * 90)
        }
        d.projects[0].usage.models[.week] = [model("Opus 5.5", 40, 2_000), model("Sonnet 5.5", 30, 600), model("Haiku 5.5", 20, 100)]
        d.projects[1].usage.models[.week] = [model("Opus 5.5", 20, 1_000), model("Sonnet 5.5", 11, 400)]
        d.projects[2].usage.models[.week] = [model("Opus 5.5", 12, 550), model("Sonnet 5.5", 7, 350)]
        // Today: shop 63 %, blog 37 %; Opus 5.5 80 %, Sonnet 5.5 20 %.
        d.projects[0].usage.models[.today] = [model("Opus 5.5", 10, 300), model("Sonnet 5.5", 4, 100)]
        d.projects[1].usage.models[.today] = [model("Opus 5.5", 6, 260), model("Sonnet 5.5", 2, 40)]
        // Busiest: checkout-v2 31 % · 48 turns, redesign 17 % · 22 turns,
        // search-ui 14 % · 30 turns, then three smaller ones.
        d.projects[0].usage.workspaces[.week] = [workspace("shop/checkout-v2", 48, 1_550), workspace("shop/search-ui", 30, 700), workspace("shop/cart-fix", 12, 450)]
        d.projects[1].usage.workspaces[.week] = [workspace("blog/redesign", 22, 850), workspace("blog/rss-fix", 9, 550)]
        d.projects[2].usage.workspaces[.week] = [workspace("infra/tf-upgrade", 14, 600), workspace("infra/dns", 5, 300)]
        d.projects[0].usage.workspaces[.today] = [workspace("shop/checkout-v2", 12, 260), workspace("shop/search-ui", 4, 115)]
        d.projects[1].usage.workspaces[.today] = [workspace("blog/redesign", 6, 220)]
        // 30 local squares, oldest first: 0 none, 1…4 up to the busiest
        // day (1M tokens).
        d.projects[0].usage.days = usageDays([0, 2, 0, 1, 2, 3, 0, 0, 1, 2, 3, 4, 3, 2, 0,
                                              0, 1, 2, 2, 3, 4, 1, 0, 3, 4, 4, 3, 2, 0, 1])
        d.updated = now.addingTimeInterval(-60)
        return d
    }()

    // MARK: Triage, peek, palette

    /// search-ui's last turn: the prompt, an edit, the tests, the question
    /// with the choices the agent offered.
    static let searchTurn: [Entry] = [
        Entry(seq: 20, ts: ago(900), kind: "prompt", text: "Replace the facet sidebar with the new panel from the design, keep the URLs stable."),
        Entry(seq: 21, ts: ago(800), kind: "tool_call", text: "Edit src/search/facets.tsx +41 −17", toolCallId: "f1", toolKind: "edit",
              files: [Location(path: "src/search/facets.tsx")]),
        Entry(seq: 22, ts: ago(700), kind: "tool_call", text: "npm test search", toolCallId: "f2", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 23, ts: ago(360), kind: "message", text: """
        The new facet panel is in place and the tests pass. Should I also migrate the old facet filters? They're still used by the saved searches in `src/search/saved.ts`.

        1. Yes, migrate them
        2. No, open an issue instead
        3. Show me saved.ts first
        """),
    ]

    /// A question without suggested responses.
    static let searchTurnPlain: [Entry] = Array(searchTurn.prefix(3)) + [
        Entry(seq: 23, ts: ago(360), kind: "message", text: "The new facet panel is in place and the tests pass. Should I also migrate the old facet filters? They're still used by the saved searches in `src/search/saved.ts`."),
    ]

    static let cartTaxApproval = Approval(
        id: "s6:12", sessionId: "s6", requestSeq: 12, requestedAt: ago(60), toolKind: "execute", title: "npm test cart", detail: "npm test cart",
        options: approvalTest.options)

    static let cartTaxAsking = session("s6", state: SessionState.needsApproval, since: ago(60), model: "Sonnet 5.5", used: 76_000, size: 200_000)
    static let blogTheme = session("s10", state: SessionState.awaitingInput, since: ago(480), summary: "The theme now uses the new tokens.")

    /// Two approvals, a question, a snoozed rate limit, a pull
    /// request ready to merge and a finished turn.
    static let triage: [InboxEntry] = {
        var rss = entry(blog, "rss-fix", rssFix)
        rss.snoozed = InboxHold(entry: rss.id, kind: "snooze", since: rss.since, untilKind: "reset", untilAt: rssFix.rateLimitResetsAt)
        var theme = entry(blog, "blog-theme", blogTheme)
        theme.review = InboxReview(kind: "turn_ended", files: 4)
        let coupon = InboxEntry(projectId: "shop", projectName: "shop", workspace: "shop/coupon-api", since: ago(1800), id: "pr:shop-coupon-api/api",
                                review: InboxReview(kind: "pr_ready", repo: "api", prNumber: 41, prUrl: "https://github.com/shop/api/pull/41", checks: "success"))
        return [needs[0], entry(shop, "cart-tax", cartTaxAsking, approvals: [cartTaxApproval]), needs[1], coupon, theme, rss]
    }()

    /// An agent proposed a draft pull request through sulky's
    /// tools; it waits under Review beside a pull request ready to merge.
    static let priceRules = session("s11", state: SessionState.awaitingInput, since: ago(180), used: 34_000, size: 200_000,
                                    summary: "The tests pass. I proposed a draft pull request through sulky.")
    static let proposalEntry = InboxEntry(projectId: "shop", projectName: "shop", workspace: "shop/price-rules", sessionId: "s11",
                                          state: SessionState.awaitingInput, since: ago(180), harness: "claude", id: "proposal:shop-price-rules",
                                          review: InboxReview(kind: "pr_proposed", title: "Round tax per order, not per line item",
                                                              body: "Tax was rounded per line item, so carts with many items came out a cent high.\nThis rounds once per order in orderTotal().\n\n- lineTax() returns the exact amount\n- orderTotal() rounds once\n- two tests assert the new totals",
                                                              draft: true))
    /// The same proposal after origin refused the push (board 312, 6a): the
    /// daemon's stored failure on the entry.
    static func rejectedProposalEntry(sentBack: Bool = false) -> InboxEntry {
        var e = proposalEntry
        e.lastErrorMessage = Message(id: "push_rejected", args: ["repo": "shop/web", "branch": "sulky/price-rules", "commits": "2", "cause": "rewritten"])
        e.lastError = "push rejected in shop/web: origin/sulky/price-rules has 2 commits that are not here – the branch was rebased or amended after it was pushed"
        if sentBack { e.review?.sentBackAt = ago(120) / 1000 }
        return e
    }
    static let proposalInbox: [InboxEntry] = {
        let coupon = InboxEntry(projectId: "shop", projectName: "shop", workspace: "shop/coupon-api", since: ago(1800), id: "pr:shop-coupon-api/api",
                                review: InboxReview(kind: "pr_ready", repo: "api", prNumber: 41, prUrl: "https://github.com/shop/api/pull/41", checks: "success"))
        return [needs[0], needs[1], needs[2], proposalEntry, coupon]
    }()
    static let proposalStatus: StatusResult = {
        var st = status
        st.rows.insert(row(shop, "price-rules", priceRules, repos: [repo("web", branch: "sulky/price-rules", ahead: 2, added: 30, deleted: 3, changed: 2)],
                           terminals: [TerminalInfo(id: "p1", name: "shell", running: true)]), at: 0)
        return st
    }()
    static let proposalTranscript: [Entry] = [
        Entry(seq: 1, ts: ago(340), kind: "prompt", text: "Tax should be rounded per order, not per line item. Fix it, run the tests and propose a pull request."),
        Entry(seq: 2, ts: ago(330), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "p2", toolKind: "edit", files: [Location(path: "src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(320), kind: "tool_call", text: "Edit src/cart/tax.test.ts +18", toolCallId: "p3", toolKind: "edit", files: [Location(path: "src/cart/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(300), kind: "tool_call", text: "npm test -- cart", toolCallId: "p4", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 5, ts: ago(190), kind: "message", text: "The tests pass. I proposed a draft pull request through sulky: it waits in your inbox until you open or decline it."),
        Entry(seq: 6, ts: ago(180), kind: "turn_end", text: "end_turn"),
    ]

    static let triageStatus: StatusResult = {
        var st = status
        st.rows[2].session = cartTaxAsking
        st.rows[2].approvals = [cartTaxApproval]
        st.rows.append(row(blog, "blog-theme", blogTheme, repos: [repo("site", branch: "sulky/blog-theme", added: 30, deleted: 12, changed: 4)]))
        return st
    }()

    /// Checkout-v2 was allowed and runs again.
    static let afterAllow: StatusResult = {
        var st = status
        var s = checkout
        s.state = SessionState.running
        s.stateSince = ago(5)
        st.rows[0].session = s
        st.rows[0].approvals = []
        return st
    }()

    /// The offer after the fourth `npm test` today.
    static let npmTestOffer = RuleOffer(project: "shop", session: "s1", command: "npm test -- --watch=false", count: 4,
                                        rule: Policy(kind: "execute", command: "^npm test( |$)", action: PolicyAction.allow), shown: "npm test *",
                                        guarded: false, preview: RulePreview(checked: 20, same: 14, different: []))

    // MARK: Modes

    /// The ring's four stops with the harness mode each maps to.
    static func stops(_ modes: [String: String], current: String, unavailable: Set<String> = [], locked: Set<String> = []) -> [Stop] {
        StopRing.order.map { id in
            Stop(id: id, name: StopRing.word(id), available: !unavailable.contains(id), locked: locked.contains(id), mode: modes[id] ?? "", current: id == current)
        }
    }

    /// Claude Code in shop, ⇧⇥ from Ask to Edits.
    static let claudeStops = SessionOptions(sessionId: "s1", options: claudeOptions.options, guarded: true,
                                            stops: stops([StopID.plan: "plan", StopID.ask: "default", StopID.edits: "acceptEdits", StopID.auto: "auto"], current: StopID.edits),
                                            stop: StopID.edits)
    /// Claude Code in shop at Ask: the window scenes' session (the
    /// composer's status line shows the stop, model and effort).
    static let claudeAsk = SessionOptions(sessionId: "s1", options: claudeOptions.options,
                                          stops: stops([StopID.plan: "plan", StopID.ask: "default", StopID.edits: "acceptEdits", StopID.auto: "auto"], current: StopID.ask),
                                          stop: StopID.ask)
    /// OpenCode in blog: Plan is its plan agent, the rest its build agent.
    static let openCodeStops = SessionOptions(sessionId: "s2", options: openCodeOptions.options,
                                              stops: stops([StopID.plan: "plan", StopID.ask: "build", StopID.edits: "build", StopID.auto: "build"], current: StopID.plan),
                                              stop: StopID.plan)
    /// An agent that lists no plan mode: Plan struck through.
    static let noPlanStops = SessionOptions(sessionId: "s8", options: [
        SessionOption(id: "mode", name: "Mode", kind: OptionKind.mode, current: "default", values: [OptionValue(value: "default"), OptionValue(value: "yolo")]),
    ], stops: stops([StopID.ask: "default", StopID.edits: "default", StopID.auto: "default"], current: StopID.ask, unavailable: [StopID.plan]),
       stop: StopID.ask)
    /// infra asks for approvals: Edits and Auto locked.
    static let guardedStops = SessionOptions(sessionId: "s5", options: claudeOptions.options, guarded: true,
                                             stops: stops([StopID.plan: "plan", StopID.ask: "default", StopID.edits: "acceptEdits", StopID.auto: "auto"], current: StopID.ask,
                                                          locked: [StopID.edits, StopID.auto]),
                                             stop: StopID.ask)

    /// A session model showing one workspace with these stops, for the
    /// mode button.
    static func stopModel(_ p: Project, _ ws: String, harness: String, model: String, options: SessionOptions, switched: AgentSwitch? = nil) -> SessionModel {
        var s = session(options.sessionId, state: SessionState.awaitingInput, since: ago(40), harness: harness, model: model)
        s.stop = options.stop
        let m = SessionModel()
        m.stage(row: row(p, ws, s), entries: [], options: options)
        m.agentSwitch = switched
        return m
    }

    /// A plan of eight entries, four done.
    static let plan: [PlanEntry] = [
        "Read the tax module", "Find where rounding happens", "Move rounding into orderTotal()", "Update tax.test.ts",
        "Run npm test", "Fix the failing snapshot", "Update the changelog", "Summarize the change",
    ].enumerated().map { i, c in
        PlanEntry(content: c, priority: "medium", status: i < 3 ? PlanStatus.completed : i == 3 ? PlanStatus.inProgress : PlanStatus.pending)
    }

    /// Claude's plan mode: the plan it asked to leave plan mode with.
    static let markdownPlan = """
    # Round tax per order

    1. Move the rounding from `lineTax` to `orderTax` in `src/cart/tax.ts`.
    2. Round each rate's subtotal, then sum.
    3. Update `tax.test.ts`: one order, three lines, two rates.

    ## Checks
    - `npm test -- cart` passes.
    """

    /// “com” in a transcript.
    static let componentHit = hit("search-ui", "shop", session: "s2", seq: 30, ago: 2 * 86400, kind: "message",
                                  "keep the component tree flat", words: ["com"])

    // MARK: The composer

    static let webRepo = repo("web", branch: "checkout-v2")

    /// “Look at @tot”: the daemon's ranking, then a folder, a terminal and
    /// the selection in Files.
    static let referenceRows: [ReferenceRow] = {
        func file(_ name: String, _ folder: String, detail: String = "", read: Bool = false, symbol: String = "doc", added: Int = 0, deleted: Int = 0) -> ReferenceRow {
            let label = "@" + folder + "/" + name
            return ReferenceRow(id: label, section: .files, symbol: symbol, name: name, folder: folder, detail: detail, read: read,
                                token: ComposerToken(kind: .file, label: label, attachment: Attachment(path: "/w/" + folder + "/" + name)),
                                added: added, deleted: deleted)
        }
        let folder = ComposerToken(kind: .folder, label: "@api/internal/totals/", attachment: Attachment(path: "/w/api/internal/totals"))
        return [
            file("total.ts", "web/src/cart", detail: "M", read: true, added: 6, deleted: 4),
            file("totals.go", "api/internal/order"),
            file("checkout-total.png", "docs/img", detail: "image", symbol: "photo"),
            ReferenceRow(id: "dir", section: .files, symbol: "folder", name: "totals/", folder: "api/internal", detail: "folder", read: false, token: folder),
            ReferenceRow(id: "dev", section: .terminals, symbol: "terminal", name: "dev", folder: "npm run dev · :10040", detail: "last 200 lines", read: false,
                         token: ComposerToken(kind: .terminal, label: "@dev", attachment: Attachment(terminal: AttachmentTerminal(id: "shop-checkout-v2:dev", lines: 200)))),
            ReferenceRow(id: "lines", section: .terminals, symbol: "text.cursor", name: "tax.ts:15-24", folder: "your selection in Files", detail: "lines", read: false,
                         token: ComposerToken(kind: .lines, label: "@tax.ts:15-24", attachment: Attachment(path: "/w/web/src/cart/tax.ts", range: AttachmentRange(from: 15, to: 24)))),
        ]
    }()

    /// ⌃R “round”: this session's prompts, then the project's.
    static let promptHits: [PromptHit] = [
        PromptHit(session: "s1", workspace: "checkout-v2", project: "shop", seq: 40, ts: ago(3600), snippet: "Tax should be rounded per order, not per line item. Fix it and run the tests.",
                  highlights: [SearchRange(from: 14, to: 19)], mine: true, turn: 7),
        PromptHit(session: "s1", workspace: "checkout-v2", project: "shop", seq: 22, ts: ago(5400), snippet: "Round the breakdown per rate too, it has to match the invoice",
                  highlights: [SearchRange(from: 0, to: 5)], mine: true, turn: 4),
        PromptHit(session: "s9", workspace: "cart-tax", project: "shop", seq: 12, ts: ago(86400), snippet: "Round shipping the same way as tax",
                  highlights: [SearchRange(from: 0, to: 5)], mine: false),
    ]

    // MARK: Runs, places, direct

    /// Checkout-v2's second run (OpenCode, idle) under its
    /// first, with the divider between them.
    static let secondRun: Session = {
        var s = session("s1b", state: SessionState.stopped, since: ago(180), harness: "opencode", model: "Sonnet 5.5", auth: "api_key",
                        used: 142_000, size: 200_000, cost: 0.84)
        s.createdAt = today(13, 40) * 1000
        return s
    }()
    static let firstRun: Session = {
        var s = session("s1a", state: SessionState.stopped, since: ago(1800), harness: "opencode", model: "Sonnet 5.5", auth: "api_key")
        s.createdAt = today(13, 10) * 1000
        return s
    }()
    static let firstRunEntries: [Entry] = [
        Entry(seq: 1, ts: ago(1700), kind: "prompt", text: "Show the totals in the cart, with tax per line."),
        Entry(seq: 2, ts: ago(1690), kind: "tool_call", text: "Read src/cart/total.ts", toolCallId: "r1", toolKind: "read",
              files: [Location(path: "src/cart/total.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(1680), kind: "tool_call", text: "Edit src/cart/total.ts +14 −2", toolCallId: "r2", toolKind: "edit",
              files: [Location(path: "src/cart/total.ts")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(1650), kind: "message", text: "The cart shows the totals now."),
        Entry(seq: 5, ts: ago(1650), kind: "turn_end", text: "end_turn"),
    ]
    static let secondRunEntries: [Entry] = [
        Entry(seq: 1, ts: ago(300), kind: "prompt", text: "Tax should be rounded per order, not per line item. Fix it and run the tests."),
        Entry(seq: 2, ts: ago(280), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "u1", toolKind: "edit",
              files: [Location(path: "src/cart/tax.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(250), kind: "tool_call", text: "npm test -- cart", toolCallId: "u2", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 4, ts: ago(190), kind: "message", text: "Rounding happens once in `orderTotal()` now; the cart tests pass."),
        Entry(seq: 5, ts: ago(188), kind: "turn_end", text: "end_turn"),
    ]

    /// A project without git, on OpenCode.
    static let notesConfig = ProjectConfig(id: "notes", name: "notes", harness: "opencode", model: "sonnet", effort: "high", defaultStop: "ask", noGit: true)

    /// Shop's branches, newest first; one is open in another
    /// workspace, main is the project folder's own.
    static let shopBranches: [RepoBranches] = [
        RepoBranches(repo: "web", defaultBranch: "main", branches: [
            Branch(name: "fix/vat-rounding", remote: "origin", committedAt: ago(3 * 86400)),
            Branch(name: "fix/login-redirect", remote: "origin", committedAt: ago(4 * 86400),
                   checkedOut: BranchHolder(workspace: "shop/login-redirect", title: "Fix login redirect")),
            Branch(name: "main", remote: "origin", committedAt: ago(5 * 86400), default: true,
                   checkedOut: BranchHolder(workspace: "shop/main", main: true)),
        ]),
    ]

    /// Two direct workspaces in shop's folder, each knowing the other.
    static let directStatus: StatusResult = {
        var s = status
        let folder = WorkspaceRepo(repoId: "web", path: "/code/shop-web", branch: "main", base: "main", isGit: true)
        var tidy = session("s8", state: SessionState.awaitingInput, since: ago(120), used: 34_000, size: 200_000,
                           summary: "The helpers are in helpers.ts and re-exported from the index. Should I also move their tests?")
        tidy.sharedWith = ["shop/login-redirect"]
        var login = session("s9", state: SessionState.running, since: ago(60), used: 52_000, size: 200_000, summary: "⚙ Edit src/auth/redirect.ts")
        login.sharedWith = ["shop/tidy-invoice"]
        s.rows.insert(row(shop, "tidy-invoice", tidy, repos: [folder], kind: "direct", port: 10090), at: 0)
        s.rows.insert(row(shop, "login-redirect", login, repos: [folder], kind: "direct", port: 10100), at: 1)
        return s
    }()
    static let directEntries: [Entry] = [
        Entry(seq: 1, ts: ago(240), kind: "prompt", text: "Split the invoice helpers into their own module, keep the exports."),
        Entry(seq: 2, ts: ago(230), kind: "tool_call", text: "Read src/invoice/index.ts", toolCallId: "d1", toolKind: "read",
              files: [Location(path: "src/invoice/index.ts")], toolStatus: "completed"),
        Entry(seq: 3, ts: ago(200), kind: "tool_call", text: "Edit src/invoice/helpers.ts +64", toolCallId: "d2", toolKind: "edit",
              files: [Location(path: "src/invoice/helpers.ts")], toolStatus: "completed"),
        Entry(seq: 4, ts: ago(180), kind: "tool_call", text: "Edit src/invoice/index.ts +3 −58", toolCallId: "d3", toolKind: "edit",
              files: [Location(path: "src/invoice/index.ts")], toolStatus: "completed"),
        Entry(seq: 5, ts: ago(125), kind: "message", text: "The helpers are in `helpers.ts` and re-exported from the index. Should I also move their tests?"),
        Entry(seq: 6, ts: ago(120), kind: "turn_end", text: "end_turn"),
    ]

    /// Esc Esc: the turns of checkout-v2, newest first.
    static let rewindTurns: [RewindTurn] = [
        RewindTurn(number: 8, prompt: "Run the tests again, only cart", afterTurn: 70, before: 7, files: 0, restores: 0, running: true),
        RewindTurn(number: 7, prompt: "Tax should be rounded per order, not per line item. Fix it and run the tests.", afterTurn: 52, before: 6, files: 3, restores: 3, running: false),
        RewindTurn(number: 6, prompt: "Fix the test fixture for the new totals", afterTurn: 40, before: 5, files: 1, restores: 4, running: false),
        RewindTurn(number: 4, prompt: "Show the totals in the cart", afterTurn: 20, before: 3, files: 2, restores: 6, running: false),
    ]
}
