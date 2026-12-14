import SulkyKit
import SwiftUI

/// The Usage window's ranges.
enum UsageRange: String, CaseIterable, Hashable {
    case today, week, month

    var title: LocalizedStringResource {
        switch self {
        case .today: LocalizedStringResource("Today", comment: "Usage range")
        case .week: LocalizedStringResource("7 days", comment: "Usage range")
        case .month: LocalizedStringResource("30 days", comment: "Usage range")
        }
    }

    /// The range's start in unix ms.
    func since(now: Date) -> Int {
        switch self {
        case .today: Int(Calendar.current.startOfDay(for: now).timeIntervalSince1970) * 1000
        case .week: Int(now.timeIntervalSince1970 - 7 * 86400) * 1000
        case .month: Int(now.timeIntervalSince1970 - 30 * 86400) * 1000
        }
    }
}

/// What the Usage window shows: `project.usage` per project for each range,
/// with its groups by model and workspace and its 28 days.
struct UsageData {
    struct Usage {
        var today: [UsageRow] = []
        var week: [UsageRow] = []
        var month: [UsageRow] = []
        /// `by_model` and `by_workspace` per range.
        var models: [UsageRange: [UsageModel]] = [:]
        var workspaces: [UsageRange: [UsageWorkspace]] = [:]
        /// `by_day`: the 28 UTC days up to today, oldest first, whatever the
        /// range.
        var days: [UsageDay] = []

        func rows(_ range: UsageRange) -> [UsageRow] {
            switch range {
            case .today: today
            case .week: week
            case .month: month
            }
        }
    }

    /// By project id, in the sidebar's order.
    var projects: [(id: String, usage: Usage)] = []
    var updated: Date?
}

/// Billed per use: an API key, or a cloud provider's account.
func billed(_ row: UsageRow) -> Bool { row.authMode != "subscription" }

/// What rows of one account cost: amounts per currency (never added
/// across currencies), “≥” when only some sessions reported one, nil when
/// none did. A reported $0.00 is a cost (OpenCode names no price for a
/// provider's models): `positive` tells it from an amount, which is shown in
/// the money colour.
func cost(_ rows: [UsageRow]) -> (text: String, partial: String?, positive: Bool)? {
    let reported = rows.filter { $0.costed > 0 }
    guard !reported.isEmpty else { return nil }
    let amounts = Dictionary(grouping: reported, by: { $0.currency.isEmpty ? "USD" : $0.currency })
        .map { money($0.value.reduce(0) { $0 + $1.cost }, $0.key) }
        .sorted()
        .joined(separator: " + ")
    let costed = rows.reduce(0) { $0 + $1.costed }, sessions = rows.reduce(0) { $0 + $1.sessions }
    let positive = reported.contains { $0.cost > 0 }
    guard costed < sessions else { return (amounts, nil, positive) }
    return ("≥ " + amounts, String(localized: "\(costed) of \(sessions) reported", comment: "Usage window: only some sessions reported a cost"), positive)
}

/// A cost nobody reported.
var notReported: String { String(localized: "not reported", comment: "Usage window: no session reported a cost") }

/// An account in the Usage window's sidebar: its name, what it cost or
/// its binding share (“87% · 7d”), the tooltip.
struct UsageAccountRow: Equatable {
    let name: String
    let trailing: String
    var money = false
    var note: String?
}

/// The Usage window (⌘5): accounts and ranges in the sidebar; a
/// pace chart per plan window (`account.usage`), where the tokens went by
/// project and model, the busiest workspaces by their share of tokens, 28
/// days of tokens, and what API keys billed.
struct UsageWindow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.galleryFlat) private var flat
    /// The range the content shows. Plain view state: as `@SceneStorage`
    /// in this single `Window` scene (the app's only one), a click on the
    /// range list switched nothing.
    @State private var range = UsageRange.week
    @State private var data = UsageData()
    @State private var generation = 0
    @State private var columns = NavigationSplitViewVisibility.all
    /// The content's width: three pace charts a row where they fit.
    @State private var width: CGFloat = 0

    var body: some View {
        split
            .navigationTitle(Text("Usage", comment: "Window title"))
            .toolbar(removing: .title)
            .toolbar {
                ToolbarItem(placement: .navigation) {
                    HStack(spacing: Space.s2) {
                        Text("Usage", comment: "Window title").font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                        RemoteHostLabel()
                    }
                    // Beside the sidebar the title starts at the content's
                    // edge (Space.s6; the toolbar itself insets the item by
                    // about 4 pt); after the sidebar button, as the Diff
                    // window's.
                    .padding(.leading, columns == .detailOnly ? Space.s2 : Space.s5)
                }
                .sharedBackgroundVisibility(.hidden)
            }
            .frame(minWidth: 820, minHeight: 520)
            // Every range is loaded at once: a new range needs no reload.
            .task(id: "\(model.projects.map(\.id))#\(model.isOnline)") {
                await load()
                // Costs arrive after each turn: once a minute while open.
                while !Task.isCancelled, model.stagedUsage == nil {
                    try? await Task.sleep(for: .seconds(60))
                    if Task.isCancelled { return }
                    await load()
                }
            }
    }

    @ViewBuilder private var split: some View {
        if flat {
            HStack(spacing: 0) {
                sidebar.frame(width: Layout.sidebarW).background(Palette.sidebar)
                Rectangle().fill(Palette.line).frame(width: 0.5)
                content
            }
        } else {
            NavigationSplitView(columnVisibility: $columns) {
                sidebar.navigationSplitViewColumnWidth(min: 220, ideal: Layout.sidebarW, max: 360)
            } detail: {
                content
            }
        }
    }

    /// Three charts a row (each about 320 pt), two in a narrow window.
    private var chartColumns: Int { width == 0 || width >= 3 * 220 + 2 * AccountPlans.gap ? 3 : 2 }

    /// The harnesses that report no plan windows (`account.usage`'s
    /// `silent`): “No plan limits from OpenCode”, and why when it bills an
    /// API key the table below lists.
    private var silentLines: [String] {
        let measured = Set(measuredAccounts.map(\.harness))
        return model.silentHarnesses.filter { !measured.contains($0) }.map { h in
            let billedHere = data.projects.contains { $0.usage.month.contains { $0.harness == h && billed($0) && $0.cost > 0 } }
            return billedHere
                ? String(localized: "No plan limits from \(harnessName(h)) – it bills its API key per token (below).",
                         comment: "Usage window: a harness that reports no plan windows and bills an API key, listed in the table below")
                : String(localized: "No plan limits from \(harnessName(h))", comment: "Sidebar foot: a harness that reports no plan windows")
        }
    }

    /// The silent harnesses' accounts with turns in the range: a row each
    /// with what was measured.
    private var measuredAccounts: [(harness: String, auth: String)] {
        UsageMeasured.accounts(silent: model.silentHarnesses, rows: data.projects.flatMap { $0.usage.rows(range) })
    }

    /// Without plan windows: “updated 1m ago · costs as the harnesses
    /// report them”.
    private var updated: Text {
        guard let at = data.updated else { return Text(verbatim: "") }
        let ago = compactDuration(Int(AppClock.now.timeIntervalSince(at)))
        return Text("updated \(ago) ago · costs as the harnesses report them", comment: "Usage window: the header's note")
    }

    /// After the accounts with plan windows: a row per silent account that
    /// ran turns in the range.
    @ViewBuilder private var measuredRows: some View {
        let models = data.projects.flatMap { $0.usage.models[range] ?? [] }
        ForEach(Array(measuredAccounts.enumerated()), id: \.offset) { _, k in
            let rows = data.projects.flatMap { $0.usage.rows(range) }.filter { $0.harness == k.harness && $0.authMode == k.auth }
            MeasuredAccount(harness: k.harness, auth: k.auth, rows: rows, range: range, columns: chartColumns == 3 ? 4 : 2,
                            model: UsageMeasured.onlyModel(models, harness: k.harness, auth: k.auth))
        }
    }

    // MARK: Data

    private func load() async {
        if let staged = model.stagedUsage { data = staged; return }
        guard model.isOnline else { return }
        generation += 1
        let gen = generation
        let now = Date()
        var next = UsageData()
        for p in model.projects {
            var u = UsageData.Usage()
            for r in UsageRange.allCases {
                let result = try? await model.client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: p.id, since: r.since(now: now)))
                let rows = result?.rows ?? []
                switch r {
                case .today: u.today = rows
                case .week: u.week = rows
                case .month: u.month = rows
                }
                u.models[r] = result?.byModel ?? []
                u.workspaces[r] = result?.byWorkspace ?? []
                if let days = result?.byDay, !days.isEmpty { u.days = days }
            }
            next.projects.append((p.id, u))
            guard gen == generation else { return }
        }
        next.updated = now
        guard gen == generation else { return }
        data = next
    }

    // MARK: Sidebar

    private var sidebar: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 1) {
                SectionHead(title: LocalizedStringResource("Accounts", comment: "Usage window: sidebar section"))
                if accounts.isEmpty {
                    Text("No usage yet", comment: "Usage window: no accounts")
                        .font(.style(.body)).foregroundStyle(Palette.dim)
                        .padding(.horizontal, Space.s2).padding(.vertical, 6)
                }
                ForEach(accounts, id: \.name) { (a: UsageAccountRow) in
                    HStack(spacing: Space.s2) {
                        Text(verbatim: a.name).font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1).layoutPriority(1)
                        Spacer(minLength: Space.s2)
                        Text(verbatim: a.trailing).font(.style(.meta)).monospacedDigit()
                            .foregroundStyle(a.money ? Palette.money : Palette.dim)
                            .lineLimit(1).fixedSize()
                    }
                    .padding(.horizontal, Space.s2)
                    .frame(minHeight: Layout.row1Regular)
                    .help(Text(verbatim: a.note ?? ""))
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: [a.name, a.trailing, a.note].compactMap { $0 }.joined(separator: ", ")))
                    .accessibilityIdentifier("usage.account")
                }
                SectionHead(title: LocalizedStringResource("Range", comment: "Usage window: sidebar section"))
                RangeList(range: $range)
            }
            .padding(.horizontal, 10)
            .padding(.bottom, Space.s3)
        }
        .scrollContentBackground(.hidden)
    }

    private var accounts: [UsageAccountRow] { Self.accounts(data.projects, range: range, plans: model.planAccounts) }

    /// Every harness and billing mode of the last 30 days, in the fixed
    /// order (`UsageAccounts.sorted`); what a billed one cost in the range
    /// (as far as reported), a subscription with plan windows its binding
    /// share, else its sessions.
    static func accounts(_ projects: [(id: String, usage: UsageData.Usage)], range: UsageRange, plans: [PlanAccount]) -> [UsageAccountRow] {
        var seen: [String: (harness: String, auth: String)] = [:]
        for p in projects { for r in p.usage.month { seen[r.harness + "\u{0}" + r.authMode] = (r.harness, r.authMode) } }
        // An account that reports plan windows is listed without runs too
        // (Codex, polled by the daemon).
        for a in plans { seen[a.harness + "\u{0}subscription"] = (a.harness, "subscription") }
        return UsageAccounts.sorted(Array(seen.values)).map { k in
            let rows = projects.flatMap { $0.usage.rows(range) }.filter { $0.harness == k.harness && $0.authMode == k.auth }
            let name = account(k.harness, k.auth)
            guard k.auth != "subscription" else {
                if let plan = plans.first(where: { $0.harness == k.harness }) { return planRow(plan) }
                return UsageAccountRow(name: name, trailing: String(localized: "\(rows.reduce(0) { $0 + $1.sessions }) runs", comment: "Usage window: runs started"))
            }
            guard rows.contains(where: { $0.sessions > 0 }) else { return UsageAccountRow(name: name, trailing: "–") }
            let c = cost(rows)
            if let c, c.positive { return UsageAccountRow(name: name, trailing: c.text, money: true, note: c.partial) }
            // Nothing reported or $0.00 (OpenCode with its own provider):
            // the tokens say more.
            let tokens = UsageMeasured.Figures(rows: rows).tokens
            if tokens > 0 {
                return UsageAccountRow(name: name, trailing: String(localized: "\(UsageMeasured.compact(tokens, locale: PlanPace.appLocale)) tokens",
                                                                    comment: "Usage window: a billed account's tokens in the sidebar, where no cost above zero was reported"))
            }
            return UsageAccountRow(name: name, trailing: c?.text ?? notReported)
        }
    }

    /// A subscription by its harness and its binding share with the
    /// window, “87% · 7d”; “–” while no window names a share (Claude Code
    /// below its warning level).
    static func planRow(_ a: PlanAccount) -> UsageAccountRow {
        let shown = UsageAccounts.shown(a.plan, now: a.now).flatMap { s in a.windows.first { $0.window.ref == s.ref } }
        guard let shown, let share = shown.used ?? (shown.limitReached ? 1 : nil) else {
            return UsageAccountRow(name: a.name, trailing: "–", note: a.windows.first.map { [$0.name, $0.value].joined(separator: ", ") })
        }
        return UsageAccountRow(name: a.name, trailing: PlanPace.percent(share) + " · " + SidebarFoot.short(shown),
                               note: [shown.name, shown.value].joined(separator: ", "))
    }

    // MARK: Content

    private var content: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.s8) {
                // Where the numbers come from, above them (the toolbar is
                // too narrow for it in German): per account in its row's
                // head, else when the costs were read.
                let plans = model.planAccounts
                let silent = silentLines
                let measured = measuredAccounts
                if plans.isEmpty {
                    updated.font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(maxWidth: .infinity, alignment: .trailing)
                        .padding(.bottom, -Space.s5)
                    if !silent.isEmpty { SilentLines(lines: silent) }
                } else {
                    // One row per account in the daemon's order; the silent harnesses'
                    // line in the last row's free cell.
                    VStack(alignment: .leading, spacing: Space.s3) {
                        ForEach(Array(plans.enumerated()), id: \.element.id) { i, a in
                            AccountPlans(account: a, columns: chartColumns, silent: i == plans.count - 1 ? silent : [])
                        }
                        measuredRows
                    }
                    .onGeometryChange(for: CGFloat.self, of: { $0.size.width }) { width = $0 }
                }
                if plans.isEmpty, !measured.isEmpty {
                    VStack(alignment: .leading, spacing: Space.s3) { measuredRows }
                        .onGeometryChange(for: CGFloat.self, of: { $0.size.width }) { width = $0 }
                }
                HStack(alignment: .top, spacing: Space.s8) {
                    WhereItWent(range: range, projects: data.projects).frame(maxWidth: .infinity, alignment: .topLeading)
                    VStack(alignment: .leading, spacing: Space.s4) {
                        Busiest(range: range, projects: data.projects)
                        TokensPerDay(projects: data.projects)
                    }
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                CostTable(projects: data.projects, billed: true)
                if data.projects.contains(where: { $0.usage.month.contains { !billed($0) && $0.costed > 0 } }) {
                    CostTable(projects: data.projects, billed: false)
                }
            }
            .padding(Space.s6)
            .frame(maxWidth: .infinity, alignment: .topLeading)
        }
        // The column runs under the transparent toolbar of macOS 26: a hard
        // top edge (a window-coloured band and a hairline once the content
        // scrolls under it) keeps the title legible.
        .scrollEdgeEffectStyle(.hard, for: .top)
        .background(Palette.window)
        .overlay {
            if data.updated == nil {
                if model.isOnline { ProgressView().controlSize(.small) } else {
                    Text("Daemon not reachable", comment: "Usage window offline").font(.style(.body)).foregroundStyle(Palette.dim)
                }
            }
        }
    }
}

/// One account's plan windows in the Usage window: a hairline, the account
/// and its source line (“plan windows from agy usage · polled 2m ago”) as
/// the row's head, then a pace chart per window and model group, the main
/// limit first, each limit's shortest window first. The heads name window
/// and group; VoiceOver hears the account on each chart.
private struct AccountPlans: View {
    let account: PlanAccount
    let columns: Int
    /// The silent harnesses' lines, in the last account's free cell.
    var silent: [String] = []

    static let gap: CGFloat = 22

    var body: some View {
        let paces = account.windows.filter { $0.length != nil }
        VStack(alignment: .leading, spacing: Space.s3) {
            AccountHead(name: account.name, source: source)
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: Self.gap, alignment: .top), count: columns),
                      alignment: .leading, spacing: Space.s3) {
                ForEach(paces, id: \.key) { p in
                    PaceChart(pace: p, account: account.name, group: UsageAccounts.groupFirst(p.window, in: account.plan))
                }
                if !silent.isEmpty {
                    // Beside the charts, level with them.
                    SilentLines(lines: silent).frame(minHeight: PaceChart.chartHeight + 60, alignment: .leading)
                }
            }
        }
    }

    /// “plan windows from Claude Code · reported 12m ago”, “plan windows
    /// from agy usage · polled 2m ago”.
    private var source: String {
        guard let newest = account.newest else { return "" }
        let from = UsageAccounts.source(account.harness) ?? account.name
        let age = UsageAccounts.polled(account.plan)
            ? String(localized: "polled \(compactDuration(Int(newest.now.timeIntervalSince(newest.reportedAt)))) ago",
                     comment: "Usage window: the age of plan windows the daemon polls (Codex, Antigravity CLI)")
            : newest.reported
        return String(localized: "plan windows from \(from) · \(age)", comment: "Usage window: the header's note")
    }
}

/// An account row's head: a hairline, the account's name in ink medium on
/// the left, where its numbers come from on the right.
private struct AccountHead: View {
    let name: String
    let source: String

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(verbatim: name).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1).layoutPriority(1)
            Spacer(minLength: Space.s2)
            Text(verbatim: source).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
        }
        .padding(.top, 10)
        .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// An account without plan windows (OpenCode) that ran turns in the range:
/// no window to chart, so the row shows what sulky measured from the
/// agent's reports after each turn – tokens, output speed, the largest
/// context of one turn and the cost as reported – in four equal columns
/// (two in a narrow window).
private struct MeasuredAccount: View {
    let harness: String
    let auth: String
    /// The account's rows of the range, one per project.
    let rows: [UsageRow]
    let range: UsageRange
    let columns: Int
    /// The one model the account used in the range, if exactly one.
    var model: String?

    var body: some View {
        let f = UsageMeasured.Figures(rows: rows)
        let locale = PlanPace.appLocale
        let compact = { (n: Int) in UsageMeasured.compact(n, locale: locale) }
        VStack(alignment: .leading, spacing: Space.s3) {
            AccountHead(name: account(harness, auth),
                        source: String(localized: "no plan limits · measured from what \(harnessName(harness)) reports after each turn",
                                       comment: "Usage window: an account row's source line, where the harness reports no plan windows"))
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: AccountPlans.gap, alignment: .top), count: columns),
                      alignment: .leading, spacing: Space.s3) {
                tokens(f, compact)
                speed(f)
                context(f, compact)
                costFigure
            }
        }
    }

    private func tokens(_ f: UsageMeasured.Figures, _ compact: (Int) -> String) -> some View {
        let sub = f.thoughtTokens > 0
            ? String(localized: "\(compact(f.inputTokens)) in · \(compact(f.outputTokens)) out, \(compact(f.thoughtTokens)) of it thinking",
                     comment: "Usage window, measured row: input and output tokens, of which thinking")
            : String(localized: "\(compact(f.inputTokens)) in · \(compact(f.outputTokens)) out", comment: "Usage window, measured row: input and output tokens")
        let title = String(localized: "Tokens", comment: "Usage window, measured row: heading")
        let qualifier = String(localized: range.title) + " · " + String(localized: "\(f.turns) turns", comment: "Activity")
        return Figure(title: title, qualifier: qualifier, value: compact(f.tokens), sub: sub,
                      spoken: [title, qualifier, compact(f.tokens), sub].joined(separator: ", "))
    }

    private func speed(_ f: UsageMeasured.Figures) -> some View {
        let title = String(localized: "Output speed", comment: "Usage window, measured row: heading")
        guard let n = f.tokensPerSecond else {
            let sub = String(localized: "too few turns without tool calls", comment: "Usage window, measured row: output speed needs 10 s of generating")
            return Figure(title: title, qualifier: model ?? "", value: "–", sub: sub,
                          spoken: String(localized: "Output speed, not measured: \(sub)", comment: "Usage window, measured row, VoiceOver"))
        }
        let value = Self.speed(n)
        let sub = String(localized: "over turns without tool calls", comment: "Usage window, measured row: what the output speed covers")
        return Figure(title: title, qualifier: model ?? "", value: value, sub: sub,
                      spoken: String(localized: "Output speed, about \(n) tokens per second, \(sub)", comment: "Usage window, measured row, VoiceOver"))
    }

    /// “≈ 70 tok/s”.
    static func speed(_ n: Int) -> String {
        String(localized: "≈ \(n) tok/s", comment: "Usage window: output speed in tokens per second")
    }

    private func context(_ f: UsageMeasured.Figures, _ compact: (Int) -> String) -> some View {
        let title = String(localized: "Largest context", comment: "Usage window, measured row: heading")
        let qualifier = String(localized: "of one turn", comment: "Usage window, measured row: the largest context is one turn's")
        guard f.contextPeak > 0 else {
            return Figure(title: title, qualifier: qualifier, value: "–", sub: "", spoken: String(localized: "Largest context, not reported", comment: "Usage window, measured row, VoiceOver"))
        }
        guard let share = f.contextShare else {
            return Figure(title: title, qualifier: qualifier, value: compact(f.contextPeak), sub: "",
                          spoken: String(localized: "Largest context of one turn: \(compact(f.contextPeak)) tokens", comment: "Usage window, measured row, VoiceOver"))
        }
        let percent = PlanPace.percent(share)
        let value = String(localized: "\(compact(f.contextPeak)) of \(compact(f.contextSize))", comment: "Usage window, measured row: 35k of 262k")
        let sub = String(localized: "\(percent) of the model’s window", comment: "Usage window, measured row: share of the context window")
        return Figure(title: title, qualifier: qualifier, value: value, sub: sub, meter: ContextFill(used: f.contextPeak, size: f.contextSize),
                      spoken: String(localized: "Largest context of one turn, \(value) tokens, \(sub)", comment: "Usage window, measured row, VoiceOver"))
    }

    private var costFigure: some View {
        let title = String(localized: "Cost", comment: "Usage window, measured row: heading")
        let qualifier = String(localized: "as reported", comment: "Usage window, measured row: the cost is the harness's")
        let c = cost(rows)
        let value = c?.text ?? notReported
        let sub = c != nil && c?.positive == false && billed(UsageRow(authMode: auth))
            ? String(localized: "\(harnessName(harness)) names no price for this provider", comment: "Usage window, measured row: the cost is $0.00")
            : (c?.partial ?? "")
        return Figure(title: title, qualifier: qualifier, value: value, sub: sub, positive: c?.positive == true,
                      spoken: String(localized: "Cost, as reported: \(value). \(sub)", comment: "Usage window, measured row, VoiceOver"))
    }

    /// One figure: a heading with a dim qualifier on the right, the value in
    /// the display size, an optional context meter, a dim line below.
    private struct Figure: View {
        let title: String
        let qualifier: String
        let value: String
        let sub: String
        var meter: ContextFill?
        /// A cost above zero, in the money colour.
        var positive = false
        let spoken: String

        var body: some View {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: Space.s2) {
                    Text(verbatim: title).font(.style(.section)).foregroundStyle(Palette.ink)
                    Spacer(minLength: Space.s2)
                    Text(verbatim: qualifier).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                }
                .padding(.bottom, 2)
                Text(verbatim: value).font(.style(.display)).monospacedDigit()
                    .foregroundStyle(positive ? Palette.money : Palette.ink)
                    .lineLimit(1).minimumScaleFactor(0.6)
                if let meter {
                    GeometryReader { g in
                        ZStack(alignment: .leading) {
                            Capsule().fill(Palette.fill2)
                            Capsule().fill(meter.color).frame(width: max(4, g.size.width * meter.fraction))
                        }
                    }
                    .frame(height: 6)
                    .padding(.vertical, 2)
                }
                if !sub.isEmpty {
                    Text(verbatim: sub).font(.style(.body)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: spoken.trimmingCharacters(in: .whitespaces)))
        }
    }
}

/// “No plan limits from OpenCode”, one line per harness in `meta` `dim`.
private struct SilentLines: View {
    let lines: [String]

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(lines, id: \.self) { Text(verbatim: $0) }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .fixedSize(horizontal: false, vertical: true)
    }
}

/// A section's head: the title in `section` `ink`, a note on the right.
private struct UsageHead: View {
    let title: String
    var note: String = ""

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(verbatim: title).font(.style(.section)).foregroundStyle(Palette.ink)
            Spacer(minLength: Space.s2)
            Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .padding(.bottom, Space.s2)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A row with a share as a bar: the name, the bar, the number.
private struct ShareBar: View {
    let name: String
    let share: Double
    let value: String
    var strong = true
    /// The place in its group: the bars step down in tone.
    var rank = 0
    var accessibility: String
    /// The output speed of a model's row, “≈ 70 tok/s” or “–”: a column
    /// of its own, right of the share.
    var speed: String?
    /// The name column: as wide as the widest name of the block.
    var nameWidth: CGFloat = 0
    var measured: (CGFloat) -> Void = { _ in }

    /// Projects 8 pt in ink, dim, faint; accounts 6 pt in dim, faint, fill-2.
    private var tone: Color {
        let tones = strong ? [Palette.ink, Palette.dim, Palette.faint] : [Palette.dim, Palette.faint, Palette.fill2]
        return tones[min(rank, tones.count - 1)]
    }

    var body: some View {
        HStack(spacing: Space.s3) {
            Text(verbatim: name).font(strong ? .style(.bodyMedium) : .style(.body)).foregroundStyle(strong ? Palette.ink : Palette.dim).lineLimit(1)
                .fixedSize()
                .onGeometryChange(for: CGFloat.self, of: { $0.size.width }, action: measured)
                .frame(minWidth: nameWidth, alignment: .leading)
            GeometryReader { geo in
                Capsule().fill(tone)
                    .frame(width: max(4, geo.size.width * share), height: strong ? 8 : 6)
                    .frame(maxHeight: .infinity)
            }
            .frame(height: 18)
            Text(verbatim: value).font(.style(.body)).monospacedDigit().foregroundStyle(strong ? Palette.ink : Palette.dim)
                .frame(minWidth: 44, alignment: .trailing)
            if let speed {
                Text(verbatim: speed).font(.style(.body)).monospacedDigit().foregroundStyle(Palette.dim)
                    .frame(width: 76, alignment: .trailing)
            }
        }
        .frame(minHeight: 26)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: accessibility))
    }
}

/// “Where it went · 7 days”: each project's and each model's share of the
/// tokens the turns in the range used (`project.usage`: input, output and
/// cache); each group's bars scale to its own largest. A daemon
/// that reports no tokens yet: the share of the sessions started per
/// project and account, said so in the hint.
private struct WhereItWent: View {
    let range: UsageRange
    let projects: [(id: String, usage: UsageData.Usage)]
    @State private var nameWidth: CGFloat = 0

    static func tokens(_ r: UsageRow) -> Int { r.inputTokens + r.outputTokens + r.cacheReadTokens + r.cacheWriteTokens }
    static func tokens(_ m: UsageModel) -> Int { m.inputTokens + m.outputTokens + m.cacheReadTokens + m.cacheWriteTokens }

    /// The second group: tokens and output speed per model as the agents
    /// name them (“” is “unknown model”), merged over projects and accounts,
    /// most tokens first.
    static func models(_ projects: [(id: String, usage: UsageData.Usage)], _ range: UsageRange)
        -> [(name: String, n: Int, speed: Int?)] {
        UsageMeasured.merge(projects.flatMap { $0.usage.models[range] ?? [] }).map { m in
            (name: m.name.isEmpty ? String(localized: "unknown model", comment: "Usage window: turns whose session named no model") : m.name,
             n: m.tokens, speed: m.tokensPerSecond)
        }
    }

    var body: some View {
        let byTokens = projects.contains { $0.usage.rows(range).contains { Self.tokens($0) > 0 } }
        let count: (UsageRow) -> Int = byTokens ? Self.tokens : { $0.sessions }
        let perProject = projects.map { (name: $0.id, n: $0.usage.rows(range).reduce(0) { $0 + count($1) }) }.filter { $0.n > 0 }.sorted { $0.n > $1.n }
        var second = byTokens ? Self.models(projects, range) : []
        let withSpeed = !second.isEmpty
        if second.isEmpty {
            var perAccount: [String: Int] = [:]
            for p in projects { for r in p.usage.rows(range) { perAccount[account(r.harness, r.authMode), default: 0] += count(r) } }
            second = perAccount.filter { $0.value > 0 }.map { (name: $0.key, n: $0.value, speed: nil) }.sorted { ($0.n, $1.name) > ($1.n, $0.name) }
        }
        let total = max(1, perProject.reduce(0) { $0 + $1.n })
        let secondTotal = max(1, second.reduce(0) { $0 + $1.n })
        return VStack(alignment: .leading, spacing: 0) {
            UsageHead(title: String(localized: "Where it went · \(String(localized: range.title))", comment: "Usage window: section"),
                      note: !byTokens ? String(localized: "share of runs started", comment: "Usage window: what the shares count")
                          : withSpeed ? String(localized: "share of tokens · output speed", comment: "Usage window: what the shares and the last column count")
                          : String(localized: "share of tokens", comment: "Usage window: what the shares count"))
            if perProject.isEmpty {
                Text("No runs in this range", comment: "Usage window").font(.style(.body)).foregroundStyle(Palette.dim)
            }
            ForEach(Array(perProject.enumerated()), id: \.element.name) { i, p in
                bar(p.name, p.n, total, perProject.first?.n ?? 1, byTokens: byTokens, strong: true, rank: i)
            }
            if !second.isEmpty { Spacer().frame(height: Space.s2) }
            ForEach(Array(second.enumerated()), id: \.element.name) { i, m in
                bar(m.name, m.n, secondTotal, second.first?.n ?? 1, byTokens: byTokens, strong: false, rank: i, speed: withSpeed ? .some(m.speed) : nil)
            }
        }
    }

    /// `speed`: nil for a row without the column, `.some(nil)` for “–”.
    private func bar(_ name: String, _ n: Int, _ total: Int, _ largest: Int, byTokens: Bool, strong: Bool, rank: Int, speed: Int?? = nil) -> some View {
        let share = Double(n) / Double(total)
        let percent = PlanPace.percent(share)
        let amount = byTokens ? String(localized: "\(ContextFill.tokens(n)) tokens", comment: "Usage window: a share's tokens")
                              : String(localized: "\(n) runs", comment: "Usage window: runs started")
        // Bars scale to their group's largest, so its first runs the full width.
        let speedText = speed.map { $0.map(MeasuredAccount.speed) ?? "–" }
        let spoken = speed.map { s in
            s.map { String(localized: "about \($0) tokens per second", comment: "Usage window: a model's output speed, VoiceOver") }
                ?? String(localized: "output speed not measured", comment: "Usage window: a model's output speed, VoiceOver")
        }
        return ShareBar(name: name, share: Double(n) / Double(max(1, largest)), value: percent, strong: strong, rank: rank,
                        accessibility: (["\(name)", percent, amount] + [spoken].compactMap { $0 }).joined(separator: ", "), speed: speedText,
                        nameWidth: nameWidth, measured: { w in if w > nameWidth { nameWidth = min(w, 260) } })
            .help(Text(verbatim: amount))
    }
}

/// “Busiest workspaces · 7 days”: each workspace's share of the tokens of
/// the turns in the range and its turns (`project.usage` `by_workspace`);
/// archived workspaces count too.
private struct Busiest: View {
    @Environment(AppModel.self) private var model
    let range: UsageRange
    let projects: [(id: String, usage: UsageData.Usage)]

    /// Maximum number of rows in the workspace summary.
    static let shown = 3

    static func tokens(_ w: UsageWorkspace) -> Int { w.inputTokens + w.outputTokens + w.cacheReadTokens + w.cacheWriteTokens }

    var body: some View {
        let items = projects.flatMap { p in (p.usage.workspaces[range] ?? []).map { (project: p.id, w: $0) } }
            .filter { $0.w.turns > 0 }
            .sorted { (Self.tokens($0.w), $1.w.workspace) > (Self.tokens($1.w), $0.w.workspace) }
        let total = max(1, items.reduce(0) { $0 + Self.tokens($1.w) })
        return VStack(alignment: .leading, spacing: 0) {
            UsageHead(title: String(localized: "Busiest workspaces", comment: "Usage window: section"), note: String(localized: range.title))
            if items.isEmpty {
                Text("No turns in this range", comment: "Usage window").font(.style(.body)).foregroundStyle(Palette.dim)
            }
            ForEach(Array(items.prefix(Self.shown).enumerated()), id: \.offset) { _, i in
                let name = model.title(of: i.w.workspace)
                let share = PlanPace.percent(Double(Self.tokens(i.w)) / Double(total))
                let turns = String(localized: "\(i.w.turns) turns", comment: "Activity")
                HStack(spacing: Space.s2) {
                    RowRef(workspace: name, project: i.project)
                    Spacer(minLength: Space.s2)
                    Text(verbatim: [share, turns].joined(separator: " · "))
                        .font(.style(.body)).monospacedDigit().foregroundStyle(Palette.ink)
                }
                .frame(minHeight: 26)
                .help(Text(verbatim: String(localized: "\(ContextFill.tokens(Self.tokens(i.w))) tokens", comment: "Usage window: a share's tokens")))
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(name), \(i.project), \(share), \(turns)"))
            }
        }
    }
}

/// “28 days · tokens per day”: the last 28 UTC days of all
/// projects as two rows of 14 squares, oldest first, in five steps of
/// tone from none (`fill-1`) to the busiest day's quarter (`ink`).
struct TokensPerDay: View {
    let projects: [(id: String, usage: UsageData.Usage)]

    /// The days summed over the projects, oldest first.
    static func days(_ projects: [(id: String, usage: UsageData.Usage)]) -> [(day: String, tokens: Int)] {
        var sums: [String: Int] = [:]
        for p in projects {
            for d in p.usage.days { sums[d.day, default: 0] += d.inputTokens + d.outputTokens + d.cacheReadTokens + d.cacheWriteTokens }
        }
        return sums.map { (day: $0.key, tokens: $0.value) }.sorted { $0.day < $1.day }
    }

    /// 0 for a day without tokens, else 1…4 by its share of the busiest.
    static func step(_ tokens: Int, max top: Int) -> Int {
        guard tokens > 0, top > 0 else { return 0 }
        return min(4, Int((Double(tokens) / Double(top) * 4).rounded(.up)))
    }

    private static let tones = [Palette.fill1, Palette.fill2, Palette.faint, Palette.dim, Palette.ink]

    var body: some View {
        let days = Self.days(projects)
        let top = days.map(\.tokens).max() ?? 0
        if !days.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                UsageHead(title: String(localized: "28 days", comment: "Usage window: section, tokens per day"),
                          note: String(localized: "tokens per day", comment: "Usage window: what the day squares count"))
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 3), count: 14), spacing: 3) {
                    ForEach(days, id: \.day) { d in
                        let words = Self.label(d.day, d.tokens)
                        RoundedRectangle(cornerRadius: 3)
                            .fill(Self.tones[Self.step(d.tokens, max: top)])
                            .aspectRatio(1, contentMode: .fit)
                            .help(Text(verbatim: words))
                            .accessibilityElement()
                            .accessibilityLabel(Text(verbatim: words))
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text("Tokens per day, last 28 days", comment: "Usage window: VoiceOver"))
            }
        }
    }

    /// “Thu 3 Dec · 1.2M tokens”, the day as the daemon names it (UTC).
    static func label(_ day: String, _ tokens: Int) -> String {
        let parse = Date.ISO8601FormatStyle(timeZone: .gmt).year().month().day().dateSeparator(.dash)
        let amount = String(localized: "\(ContextFill.tokens(tokens)) tokens", comment: "Usage window: a share's tokens")
        guard let date = try? parse.parse(day) else { return day + " · " + amount }
        return date.formatted(Date.FormatStyle(timeZone: .gmt).weekday(.abbreviated).day().month(.abbreviated)) + " · " + amount
    }
}

/// “API keys · what was billed” (or, for subscriptions, what the use
/// would cost at list price, not billed): per project and account, today,
/// 7 and 30 days, as the harnesses reported after each turn.
private struct CostTable: View {
    let projects: [(id: String, usage: UsageData.Usage)]
    let billed: Bool

    struct Line {
        let project: String
        let account: String
        let values: [Cell]
    }

    /// A range's cost: the amount, or “–” without sessions, or “not
    /// reported”; a note when only some sessions reported one.
    struct Cell {
        let text: String
        var note: String?
        var amount = false
        /// A reported $0.00: ink, never the money colour.
        var zero = false
    }

    var body: some View {
        let lines = self.lines
        VStack(alignment: .leading, spacing: 0) {
            if billed {
                UsageHead(title: String(localized: "API keys · what was billed", comment: "Usage window: section"),
                          note: String(localized: "reported by the harness after each turn", comment: "Usage window"))
            } else {
                UsageHead(title: String(localized: "Subscriptions · at list price", comment: "Usage window: section"),
                          note: String(localized: "not billed – what the use would cost", comment: "Usage window"))
            }
            if lines.isEmpty {
                Text("Nothing billed per API key in the last 30 days", comment: "Usage window").font(.style(.body)).foregroundStyle(Palette.dim)
            } else {
                Grid(alignment: .leading, horizontalSpacing: Space.s4, verticalSpacing: 0) {
                    GridRow {
                        Text("Project", comment: "Usage window: column").frame(width: 120, alignment: .leading)
                        Text("Account", comment: "Usage window: column").frame(maxWidth: .infinity, alignment: .leading)
                        ForEach(UsageRange.allCases, id: \.self) { Text($0.title).frame(width: 110, alignment: .trailing) }
                    }
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .frame(minHeight: 28)
                    Rectangle().fill(Palette.line).frame(height: 0.5).gridCellUnsizedAxes(.horizontal)
                    ForEach(Array(lines.enumerated()), id: \.offset) { _, l in
                        GridRow {
                            Text(verbatim: l.project).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                            Text(verbatim: l.account).foregroundStyle(billed ? Palette.ink : Palette.dim)
                            ForEach(Array(l.values.enumerated()), id: \.offset) { _, v in
                                VStack(alignment: .trailing, spacing: 0) {
                                    Text(verbatim: v.text).monospacedDigit()
                                        .foregroundStyle(v.zero && billed ? Palette.ink : v.amount && billed ? Palette.money : Palette.dim)
                                    if let note = v.note {
                                        Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim)
                                    }
                                }
                                .lineLimit(1)
                                .frame(width: 110, alignment: .trailing)
                            }
                        }
                        .font(.style(.body))
                        .frame(minHeight: 32)
                        .accessibilityElement(children: .combine)
                        Rectangle().fill(Palette.line).frame(height: 0.5).gridCellUnsizedAxes(.horizontal)
                    }
                }
            }
        }
    }

    /// One line per project and account: every billed one with sessions
    /// in the last 30 days, a subscription only with a reported cost.
    private var lines: [Line] {
        projects.flatMap { p in
            p.usage.month.filter { billed ? billedRow($0) && $0.sessions > 0 : !billedRow($0) && $0.costed > 0 }.map { m in
                let values = UsageRange.allCases.map { r -> Cell in
                    let rows = p.usage.rows(r).filter { $0.harness == m.harness && $0.authMode == m.authMode && $0.sessions > 0 }
                    guard !rows.isEmpty else { return Cell(text: "–") }
                    guard let c = cost(rows) else { return Cell(text: notReported) }
                    return Cell(text: billed ? c.text : "≈ " + c.text, note: c.partial, amount: c.positive, zero: !c.positive)
                }
                return Line(project: p.id, account: account(m.harness, m.authMode), values: values)
            }
        }
    }

    private func billedRow(_ r: UsageRow) -> Bool { r.authMode != "subscription" }
}

/// The Usage window's ranges as a list in its sidebar:
/// one focus stop, ↑↓ move the selection, a click selects; VoiceOver hears
/// a list of selectable rows.
private struct RangeList: View {
    @Binding var range: UsageRange
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            ForEach(UsageRange.allCases, id: \.self) { r in
                Text(r.title)
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .padding(.horizontal, Space.s2)
                    .frame(maxWidth: .infinity, minHeight: Layout.row1Regular, alignment: .leading)
                    .background(r == range ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
                    // The focused list marks its selection like a sidebar
                    // with the key: a ring around the selected row.
                    .overlay {
                        if focused, r == range {
                            RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.accent.opacity(0.5), lineWidth: 1)
                        }
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {
                        focused = true
                        range = r
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(r == range ? [.isButton, .isSelected] : .isButton)
                    .accessibilityAction { range = r }
            }
        }
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(phases: .down) { press in
            guard press.modifiers.isEmpty, press.key == .downArrow || press.key == .upArrow else { return .ignored }
            let all = UsageRange.allCases
            let i = all.firstIndex(of: range) ?? 0
            let j = i + (press.key == .downArrow ? 1 : -1)
            if all.indices.contains(j) { range = all[j] }
            return .handled
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Range", comment: "Usage window: sidebar section"))
    }
}
