import SulkyKit
import SwiftUI

/// The sidebar's foot, an instrument (SidebarFoot). Compact: the plan's
/// source and age with a chevron, the 5-hour window as a small pace chart
/// with its share and when it runs out (else resets), the week as a meter
/// with its reset day, today's turns, agent time and tokens over every
/// project, the daemon with live counts. Expanded (the chevron, ⌃⌘U): the
/// 5-hour chart large with the pace in words, the week, 14 days of turns
/// and a grid of today's numbers. Each account shows only the windows it
/// has (a week alone for Antigravity), another limit's window only when it
/// binds (“7d · Opus 81%”); from three accounts the compact foot is one
/// head and a row per account with its binding window, without the meter
/// below 240 pt. The numbers are the daemon's; nothing is estimated. A
/// click on them opens the Usage window, one on the daemon line Settings ›
/// Daemon; a hairline sets that line apart from the numbers.
/// The daemon line is a `foot-h` row on the sidebar's bottom edge, its
/// line the window's foot line. It never
/// scrolls with the list. While the daemon is not reachable only its line
/// stays.
struct SidebarFoot: View {
    /// The accounts that report plan windows (`account.usage`).
    let accounts: [PlanAccount]
    /// Harnesses in use that report none: “No plan limits from OpenCode”.
    var silent: [String] = []
    let online: Bool
    /// Still connecting (the grace period, `ConnectionGrace`): a hollow
    /// `gray` ring beside the line, not the red dot.
    var connecting = false
    let daemon: String
    /// Workspaces whose agent works, and those that wait for you.
    var working = 0
    var waiting = 0
    /// Today's numbers over every project; nil until loaded (or from a
    /// daemon that wants a project).
    var today: FootUsage?
    /// The details are open (⌃⌘U, the chevron).
    var expanded = false
    /// Opens or closes the details; nil while the window is too low for
    /// them: no chevron, compact.
    var toggle: (() -> Void)?
    var openUsage: () -> Void = {}
    var openDaemon: () -> Void = {}

    /// The compact pace chart shares its row with the account label.
    static let spark = CGSize(width: 96, height: 16)

    private var open: Bool { expanded && toggle != nil }
    /// One row per account (variant B): from three accounts, compact.
    private var dense: Bool { !open && PlanFoot.layout(accounts: accounts.count) == .dense }
    /// The foot's width, the sidebar's: below 240 pt the dense rows drop
    /// their meter.
    @State private var width: CGFloat = 0
    private var numbers: Bool { online && (!accounts.isEmpty || !silent.isEmpty || today != nil) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if numbers {
                // One accessibility element per account (block or dense row),
                // per silent harness and for today, each opening the Usage
                // window; the chevron stays a button of its own. The 6 pt
                // between them sit inside the elements, so a click anywhere
                // on the foot's numbers still lands on one of them.
                VStack(alignment: .leading, spacing: 0) {
                    if dense {
                        element(nil, first: true) { denseHead }
                        ForEach(accounts) { a in
                            element(Self.spoken(a, dense: true), first: false, id: "foot.account") { denseRow(a) }
                        }
                    } else {
                        ForEach(accounts) { a in
                            element(Self.spoken(a, dense: false), first: a.id == accounts.first?.id, id: "foot.account") {
                                VStack(alignment: .leading, spacing: 6) {
                                    head(a)
                                    if open { expandedWindows(a) } else { compactWindows(a) }
                                }
                            }
                        }
                    }
                    ForEach(silent, id: \.self) { h in
                        element(Self.spokenSilent(h), first: accounts.isEmpty && h == silent.first) {
                            Text("No plan limits from \(harnessName(h))", comment: "Sidebar foot: a harness that reports no plan windows")
                                .lineLimit(1).truncationMode(.tail)
                                .padding(.trailing, chevronRoom(first: accounts.isEmpty && h == silent.first))
                        }
                    }
                    if let today {
                        element(today.spoken, first: accounts.isEmpty && silent.isEmpty) {
                            // Several views when open: stacked as before.
                            VStack(alignment: .leading, spacing: 6) {
                                if open { expandedToday(today) } else { compactToday(today) }
                            }
                        }
                    }
                }
                // The chevron sits on the first line, its own button.
                .overlay(alignment: .topTrailing) { chevron }
                // The foot's padding sits around the numbers: 8 above them
                // and 8 between the last one and the daemon row's line.
                .padding(.vertical, Space.s2)
            }
            // The daemon row, `foot-h` high on the sidebar's bottom edge: its
            // top line is the window's foot line, with the terminal strip's and
            // the files foot's (one foot line). Dot and words centred in it.
            Button(action: openDaemon) {
                HStack(spacing: 6) {
                    if connecting {
                        Dot(color: Palette.gray, hollow: true)
                    } else {
                        Dot(color: online ? Palette.ok : Palette.red)
                    }
                    Text(verbatim: daemonLine).lineLimit(1).truncationMode(.tail)
                    Spacer(minLength: 0)
                }
                .frame(height: Layout.footH)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            // Under the numbers the foot's own hairline again, across the
            // sidebar's full width: the machine apart from the plan. Alone
            // (daemon down, no numbers) the foot's own top line is the row's: no
            // second one.
            .overlay(alignment: .top) {
                if numbers {
                    Rectangle().fill(Palette.line).frame(height: 0.5)
                        .padding(.horizontal, -Space.s4)
                        .accessibilityHidden(true)
                }
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("foot.daemon")
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .monospacedDigit()
        .padding(.horizontal, Space.s4)
        // Fixed at the sidebar's foot: rows scroll under it, never through
        // its text.
        .background(Palette.sidebar)
        .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    // MARK: Parts

    /// One part of the foot's numbers as its own accessibility element: a
    /// button that opens the Usage window, read as `label` (nil: not read,
    /// its words are in the account rows). The label sits on the container,
    /// never on a selectable Text (AppKit recurses on that).
    private func element<C: View>(_ label: String?, first: Bool, id: String = "", @ViewBuilder _ content: () -> C) -> some View {
        Button(action: openUsage) {
            content()
                .padding(.top, first ? 0 : 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: AppCommand.command(.usage).tooltip))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: label ?? ""))
        .accessibilityHint(Text("Opens the Usage window", comment: "Sidebar foot for VoiceOver"))
        .accessibilityIdentifier(id)
        .accessibilityHidden(label == nil)
    }

    /// “Claude Code · 12m ago”.
    private func head(_ a: PlanAccount) -> some View {
        HStack(spacing: 4) {
            Text(verbatim: a.name).font(.style(.section)).foregroundStyle(Palette.ink)
            if let n = a.newest { Text(verbatim: "· " + n.age) }
            Spacer(minLength: 0)
        }
        .lineLimit(1)
        .padding(.trailing, chevronRoom(first: a.id == accounts.first?.id))
        // Each further head a little lower.
        .padding(.top, a.id == accounts.first?.id ? 0 : 2)
    }

    /// “Plan limits · 1–8m ago”: the one head over the dense rows.
    private var denseHead: some View {
        HStack(spacing: 4) {
            Text("Plan limits", comment: "Sidebar foot: the head over one row per account, from three accounts on")
                .font(.style(.section)).foregroundStyle(Palette.ink)
            if let ages = Self.ages(accounts) { Text(verbatim: "· " + ages) }
            Spacer(minLength: 0)
        }
        .lineLimit(1)
        .padding(.trailing, chevronRoom(first: true))
    }

    /// “Codex ▬ 34% · 5h · 17:10”: the account, a 36 pt meter of its binding
    /// window (not below 240 pt), its share, window and time; “not near the
    /// limit” while it names no share. The name gives way first.
    private func denseRow(_ a: PlanAccount) -> some View {
        HStack(spacing: 6) {
            // The name takes the rest, 6 pt from the meter.
            Text(verbatim: a.name).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let w = Self.denseWindow(a), let used = w.used ?? (w.limitReached ? 1 : nil) {
                if PlanFoot.showsMeter(width: width) {
                    SmallMeter(used: used, even: w.even, week: !Self.fiveHourOrLess(w)).frame(width: 36)
                }
                Self.share(used, Self.denseLine(w, in: a))
                    .lineLimit(1).fixedSize().layoutPriority(1)
            } else {
                Text(verbatim: Self.denseQuiet(a)).lineLimit(1).truncationMode(.tail).layoutPriority(1)
            }
        }
    }

    /// 5h as a small pace chart, 7d as a meter; a window without a share
    /// says so in words. Only the windows the account has, another limit's
    /// window only when it binds (“7d ▬ Opus 81% · ~Fri”).
    @ViewBuilder private func compactWindows(_ a: PlanAccount) -> some View {
        ForEach(Self.rows(a), id: \.key) { w in
            HStack(spacing: Space.s2) {
                Text(verbatim: Self.short(w)).frame(width: 18, alignment: .leading)
                if let used = w.used ?? (w.limitReached ? 1 : nil) {
                    // The share and its time keep their words (a 12-hour
                    // clock is longer); the chart or meter gives way.
                    Group {
                        if w.rank == 0 {
                            PaceSpark(pace: w)
                        } else {
                            SmallMeter(used: used, even: w.even, week: true)
                        }
                    }
                    .frame(minWidth: 40, maxWidth: Self.spark.width)
                    .frame(height: Self.spark.height)
                    Spacer(minLength: Space.s2)
                    Self.share(used, Self.due(w), limit: PlanFoot.otherLimit(w.window, of: a.plan)).lineLimit(1).fixedSize().layoutPriority(1)
                } else {
                    // Claude names a share only near its limit (SidebarFoot README).
                    Text(verbatim: w.value).lineLimit(1).truncationMode(.tail)
                    Spacer(minLength: 0)
                }
            }
        }
    }

    /// The 5-hour window large with its start, reset and pace in words,
    /// then the week with its meter; a week-only account its week alone, a
    /// binding limit's week under its own key (“Week · Opus”).
    @ViewBuilder private func expandedWindows(_ a: PlanAccount) -> some View {
        ForEach(Self.rows(a), id: \.key) { w in
            if w.rank == 0 { expandedFive(w) } else { expandedWeek(w, name: Self.rowName(w, in: a)) }
        }
        Rectangle().fill(Palette.line).frame(height: 0.5).padding(.vertical, 2)
    }

    /// The 5-hour window large: its share, the chart, start, reset and the
    /// pace in words.
    @ViewBuilder private func expandedFive(_ f: PlanPace) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(verbatim: f.name)
            Spacer(minLength: Space.s2)
            if let used = f.used ?? (f.limitReached ? 1 : nil) {
                Text(verbatim: PlanPace.percent(used)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
            }
        }
        PaceSpark(pace: f).frame(height: 40)
        // The pace in words between start and reset, or under them
        // where a 12-hour clock leaves no room.
        let words = Self.paceWords(f).map { Text(verbatim: $0).foregroundStyle(Palette.ink) }
        ViewThatFits(in: .horizontal) {
            HStack(spacing: Space.s2) {
                if let start = f.start { Text(verbatim: f.time(start)).fixedSize() }
                Spacer(minLength: 0)
                words?.fixedSize()
                Spacer(minLength: 0)
                if let reset = f.reset { Text(verbatim: f.time(reset)).fixedSize() }
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: Space.s2) {
                    if let start = f.start { Text(verbatim: f.time(start)) }
                    Spacer(minLength: 0)
                    if let reset = f.reset { Text(verbatim: f.time(reset)) }
                }
                words?.lineLimit(1).truncationMode(.tail)
            }
        }
    }

    /// A week (or another window) under its key with its meter: “Week 87% ·
    /// resets Fri · runs out ~Thu 05:00”, “Week · Opus 81% · resets Sat”.
    @ViewBuilder private func expandedWeek(_ w: PlanPace, name: String) -> some View {
        let row = { (value: String) in
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Text(verbatim: name).fixedSize()
                Spacer(minLength: Space.s2)
                Text(verbatim: value).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
            }
        }
        // When it runs out: on the line where it fits, else under it (a
        // 12-hour clock is longer).
        ViewThatFits(in: .horizontal) {
            row(Self.expandedValue(w))
            VStack(alignment: .trailing, spacing: 2) {
                row(w.value)
                if let at = Self.runsOut(w) {
                    Text("runs out \(at)", comment: "Sidebar foot, expanded: under a week's share and reset where one line has no room for when it runs out at this pace (~Thu 05:00)")
                        .foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                }
            }
        }
        .padding(.top, 2)
        if let used = w.used ?? (w.limitReached ? 1 : nil) {
            SmallMeter(used: used, even: w.even, week: true)
        }
    }

    /// “today 37 turns · 3h 12m · 1.24M tok”.
    private func compactToday(_ t: FootUsage) -> some View {
        TextRuns()
            .adding(String(localized: "today", comment: "Sidebar foot: before today's turns, agent time and tokens over every project") + " ", Palette.dim)
            .adding(t.turnsText, Palette.ink)
            .adding(" · " + t.agentTime + " · " + String(localized: "\(t.tokenCount) tok", comment: "Sidebar foot: today's tokens, short"), Palette.dim)
            .text
            .lineLimit(1).truncationMode(.tail)
            .padding(.trailing, chevronRoom(first: accounts.isEmpty && silent.isEmpty))
    }

    /// Today: 14 days of turns, then turns · agents, agent time, tokens
    /// with the cached share, API-key spend (else pull requests merged).
    @ViewBuilder private func expandedToday(_ t: FootUsage) -> some View {
        HStack(alignment: .bottom, spacing: Space.s2) {
            Text("Today", comment: "Menu bar: API-key spend").font(.style(.section)).foregroundStyle(Palette.ink)
            Spacer(minLength: Space.s2)
            DayStrip(days: t.days)
        }
        .padding(.trailing, chevronRoom(first: accounts.isEmpty && silent.isEmpty))
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: Space.s3) {
                cell(t.turnsText, String(localized: "\(t.agents) agents", comment: "Daemon line: agents running"))
                cell(t.agentTime, String(localized: "agents working", comment: "Sidebar foot, expanded: under the time agents worked today"))
            }
            HStack(alignment: .top, spacing: Space.s3) {
                cell(t.tokenCount, t.cachedText ?? String(localized: "tokens", comment: "Sidebar foot, expanded: under today's tokens"), short: t.cachedShort)
                if let cost = t.apiCost {
                    cell(cost, String(localized: "API keys", comment: "Menu bar section"), money: true)
                } else if let merged = t.merged {
                    cell("\(merged)", String(localized: "PRs merged", comment: "Sidebar foot, expanded: pull requests merged today"))
                } else {
                    Color.clear.frame(maxWidth: .infinity, maxHeight: 0)
                }
            }
        }
    }

    private func cell(_ number: String, _ label: String, short: String? = nil, money: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(verbatim: number).font(.style(.body)).foregroundStyle(money ? Palette.money : Palette.ink)
            if let short {
                ViewThatFits(in: .horizontal) {
                    Text(verbatim: label).fixedSize()
                    Text(verbatim: short)
                }
            } else {
                Text(verbatim: label)
            }
        }
        .lineLimit(1).truncationMode(.tail)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var chevron: some View {
        if let toggle {
            Button(action: toggle) {
                Image(systemName: open ? "chevron.down" : "chevron.up")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(Palette.dim)
                    .frame(width: 14, height: 14)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(Text(verbatim: [String(localized: Self.detailsTitle(open: open)), AppCommand.command(.footDetails).shortcut?.display ?? ""].joined(separator: " ")))
            .accessibilityLabel(Text(Self.detailsTitle(open: open)))
            .accessibilityIdentifier("sidebar.foot.chevron")
        }
    }

    /// Room on the first line for the chevron over it.
    private func chevronRoom(first: Bool) -> CGFloat { first && toggle != nil ? 16 : 0 }

    /// “daemon 0.9.0 · 2 working · 1 waits”.
    private var daemonLine: String {
        guard online else { return daemon }
        var parts = [daemon]
        if working > 0 { parts.append(String(localized: "\(working) working", comment: "Sidebar tree: workspaces of a project whose agent works")) }
        if waiting > 0 { parts.append(String(localized: "\(waiting) waits", comment: "Sidebar tree: workspaces of a project that wait for you (1 waits, 2 wait)")) }
        return parts.joined(separator: " · ")
    }

    // MARK: Words

    /// The command's and the chevron's title by the state.
    static func detailsTitle(open: Bool) -> LocalizedStringResource {
        open ? LocalizedStringResource("Hide Usage Details", comment: "Menu: close the sidebar foot's details (⌃⌘U)")
            : LocalizedStringResource("Show Usage Details", comment: "Menu: open the sidebar foot's details (⌃⌘U)")
    }

    /// “5h”, “7d”, “1d” (de “5 h”, “7 T”, “1 T”) by the window's length; a
    /// length sulky has no word for as a duration, an unknown one as the
    /// window's id.
    static func short(_ w: PlanPace) -> String {
        switch Int(w.length ?? 0) {
        case 5 * 3600: String(localized: "5h", comment: "Sidebar foot: the 5-hour plan window, short")
        case 7 * 86400: String(localized: "7d", comment: "Sidebar foot: the weekly plan window, short")
        case 86400: String(localized: "1d", comment: "Sidebar foot: the daily plan window, short")
        case 0: w.window.window
        case let secs: compactDuration(secs)
        }
    }

    /// The short window with another limit's name: “7d Opus”.
    static func short(_ w: PlanPace, limit: String?) -> String {
        [short(w), limit].compactMap { $0 }.joined(separator: " ")
    }

    /// “74 % · ~16:20”: the share in `ink`, the time in `dim`; another
    /// limit's name before it in `dim` (“Opus 81 % · ~Fri”).
    static func share(_ used: Double, _ due: String?, limit: String? = nil) -> Text {
        TextRuns().adding(limit.map { $0 + " " } ?? "", Palette.dim).adding(PlanPace.percent(used), Palette.ink)
            .adding(due.map { " · " + $0 } ?? "", Palette.dim).text
    }

    // MARK: Accounts

    /// The windows of an account's block (`PlanFoot.windows`): the main
    /// limit's, then the binding window of another limit.
    static func rows(_ a: PlanAccount) -> [PlanPace] {
        PlanFoot.windows(a.plan).compactMap { w in a.windows.first { $0.window.ref == w.ref } }
    }

    /// A window's key in the expanded block: “Week”; the block's own group
    /// unnamed (Antigravity's “Gemini Models” week is its “Week”), another
    /// limit named (“Week · Opus”).
    static func rowName(_ w: PlanPace, in a: PlanAccount) -> String {
        guard !w.window.limit.isEmpty, PlanFoot.otherLimit(w.window, of: a.plan) == nil else { return w.name }
        var plain = w.window
        plain.limit = ""
        plain.limitName = ""
        return PlanPace(plain, now: w.now).name
    }

    /// Five hours or shorter: a time beside the share, a pace chart and an
    /// `ink` meter; longer windows a day and a `dim` meter.
    static func fiveHourOrLess(_ w: PlanPace) -> Bool { (w.length ?? .infinity) <= 5 * 3600 }

    /// The time beside a share: for five hours when it runs out (“~15:10”),
    /// else its reset (“17:10”); for a week the day it runs out (“~Thu”),
    /// else the day it resets (“Mon”).
    static func due(_ w: PlanPace) -> String? {
        if fiveHourOrLess(w) { return w.due }
        guard !w.outdated, w.reset != nil else { return nil }
        if case .ahead(_, let runsOut, _)? = w.pace {
            return "~" + (Calendar.current.isDate(runsOut, inSameDayAs: w.now) ? w.time(runsOut) : runsOut.formatted(.dateTime.weekday(.abbreviated)))
        }
        return w.resetDay
    }

    /// The window a dense row shows: the binding one while it names a share
    /// or is at its limit (`PlanFoot.denseWindow`).
    static func denseWindow(_ a: PlanAccount) -> PlanPace? {
        PlanFoot.denseWindow(a.plan, now: a.now).flatMap { w in a.windows.first { $0.window.ref == w.ref } }
    }

    /// The dense row after the share: “5h · ~15:10”, “7d Opus · ~Fri”.
    static func denseLine(_ w: PlanPace, in a: PlanAccount) -> String {
        [short(w, limit: PlanFoot.otherLimit(w.window, of: a.plan)), due(w)].compactMap { $0 }.joined(separator: " · ")
    }

    /// A dense row without a share: “not near the limit”, or that the
    /// binding window has no reading since its reset.
    static func denseQuiet(_ a: PlanAccount) -> String {
        if let b = a.binding, b.outdated { return b.value }
        return String(localized: "not near the limit", comment: "Sidebar foot, expanded: Claude names no share below the warning level")
    }

    /// The dense head's ages: “3m ago”, “1–8m ago” from the youngest to the
    /// oldest account's newest reading.
    static func ages(_ accounts: [PlanAccount]) -> String? {
        guard let now = accounts.first?.now, let ages = PlanFoot.ages(accounts.map(\.plan), now: now) else { return nil }
        let range = PlanFoot.range(compactDuration(ages.low), compactDuration(ages.high))
        return String(localized: "\(range) ago", comment: "Sidebar foot: the age of the plan windows' last report")
    }

    /// When a window runs out at its pace, before its reset: “~Thu 05:00”.
    static func runsOut(_ w: PlanPace) -> String? {
        guard case .ahead(_, let at, _)? = w.pace else { return nil }
        return "~" + w.time(at)
    }

    /// The expanded week's value:“87 % · resets Fri · runs out ~Thu 05:00”
    /// while it runs ahead, else “31 % · resets Mon”.
    static func expandedValue(_ w: PlanPace) -> String {
        guard let at = runsOut(w) else { return w.value }
        return String(localized: "\(w.value) · runs out \(at)",
                      comment: "Sidebar foot, expanded: a week's share and reset, then when it runs out at this pace (~Thu 05:00)")
    }

    /// The pace under the expanded chart: “ahead · runs out ~16:20”, “6 %
    /// in reserve”, “limit reached”, “not near the limit”.
    static func paceWords(_ p: PlanPace) -> String? {
        if p.outdated { return p.value }
        if p.limitReached { return String(localized: "limit reached", comment: "Sidebar foot, expanded: the 5-hour window is used up") }
        guard p.used != nil else { return String(localized: "not near the limit", comment: "Sidebar foot, expanded: Claude names no share below the warning level") }
        switch p.pace {
        case .ahead(_, let runsOut, _)?:
            return String(localized: "ahead · runs out \("~" + p.time(runsOut))", comment: "Sidebar foot, expanded: ahead of even use and when the window runs out at this pace")
        case .reserve(let by)?:
            return String(localized: "\(PlanPace.percent(by)) in reserve", comment: "Sidebar foot, expanded: behind even use")
        default:
            return nil
        }
    }

    /// What VoiceOver reads of one account: its name, then each window it
    /// shows by name (“Week · Opus”) with share and reset or run-out, a
    /// dense row its binding window only, and when it was reported.
    static func spoken(_ a: PlanAccount, dense: Bool) -> String {
        var parts = [a.name]
        let windows: [PlanPace]? = dense ? denseWindow(a).map { [$0] } : rows(a)
        if let windows {
            for w in windows {
                parts.append([rowName(w, in: a), w.value, w.paceLine].compactMap { $0 }.joined(separator: ", "))
            }
        } else {
            parts.append(denseQuiet(a))
        }
        if let r = a.newest?.reported { parts.append(r) }
        return parts.joined(separator: "; ")
    }

    /// The silent harness's line.
    static func spokenSilent(_ harness: String) -> String {
        String(localized: "No plan limits from \(harnessName(harness))", comment: "Sidebar foot: a harness that reports no plan windows")
    }
}

/// Turns per day at the expanded foot: 6 pt bars in `line-strong`, today in
/// `ink`, the busiest day 20 pt tall.
struct DayStrip: View {
    let days: [Int]

    var body: some View {
        let top = CGFloat(max(1, days.max() ?? 1))
        HStack(alignment: .bottom, spacing: 2) {
            ForEach(Array(days.enumerated()), id: \.offset) { i, n in
                RoundedRectangle(cornerRadius: 1)
                    .fill(i == days.count - 1 ? Palette.ink : Palette.lineStrong)
                    .frame(width: 6, height: max(1, 20 * CGFloat(n) / top))
            }
        }
        .frame(height: 20, alignment: .bottom)
        .accessibilityHidden(true)
    }
}

/// The plan meter at the sidebar's foot: 4 pt, the pace tick 8 pt
/// (`mx-sbfoot .mx-meter`); the 5-hour window in `ink`, the week in `dim`.
/// No yellow or red: the meter is the account's, not a state.
struct SmallMeter: View {
    let used: Double
    let even: Double?
    var week = false

    var body: some View {
        GeometryReader { geo in
            ZStack(alignment: .leading) {
                Capsule().fill(Palette.fill2)
                Capsule().fill(week ? Palette.dim : Palette.ink).frame(width: max(0, geo.size.width * min(1, used)))
            }
            .frame(width: geo.size.width, height: 4)
            .overlay(alignment: .leading) {
                if let even {
                    RoundedRectangle(cornerRadius: 1).fill(Palette.contextTick)
                        .frame(width: 1.5, height: 8)
                        .offset(x: geo.size.width * even - 0.75)
                }
            }
            .frame(maxHeight: .infinity)
        }
        .frame(height: 8)
        .accessibilityHidden(true)
    }
}
