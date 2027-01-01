import SulkyKit
import SwiftUI

/// Activity's window: the last hour, four hours, or today.
enum ActivityRange: String, CaseIterable, Hashable {
    case hour1, hours4, today

    var title: LocalizedStringResource {
        switch self {
        case .hour1: LocalizedStringResource("1h", comment: "Activity range: the last hour")
        case .hours4: LocalizedStringResource("4h", comment: "Activity range: the last four hours")
        case .today: LocalizedStringResource("Today", comment: "Activity range")
        }
    }

    /// The window's start in unix ms.
    func from(now: Date) -> Int {
        switch self {
        case .hour1: Int(now.timeIntervalSince1970 - 3600) * 1000
        case .hours4: Int(now.timeIntervalSince1970 - 4 * 3600) * 1000
        case .today: Int(Calendar.current.startOfDay(for: now).timeIntervalSince1970) * 1000
        }
    }
}

/// The range capsule in the toolbar. Regular size, like the
/// view capsule: a small control sat inside regular glass with a wide
/// margin on one side and none on the other.
struct ActivityRangePicker: View {
    @Binding var range: ActivityRange

    var body: some View {
        Picker(selection: $range) {
            ForEach(ActivityRange.allCases, id: \.self) { Text($0.title).tag($0) }
        } label: {
            Text("Range", comment: "Activity: the time range")
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .fixedSize()
    }
}

/// Activity (⌘4): narrowed to a project, its tape; across every
/// project, the tapes grouped by project. The range capsule
/// sits in the toolbar either way.
struct ActivityView: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if let project = model.narrowedProject {
            ProjectActivity(projects: [project], across: false)
        } else {
            ProjectActivity(projects: model.projects, across: true)
        }
    }
}

/// Activity's tape: “what happened while I was away”. A lane per
/// workspace over the range: turns as `gray` spans (the selected one
/// `ink`), the current state's hue only on the last span, commits as
/// ticks. ←→ move between a lane's events, ↑↓ between lanes; the pane
/// below shows the selected turn's tool calls and commits, or the commit.
///
/// Narrowed to a project every workspace of it has a lane.
/// Across every project the lanes are grouped under a head per
/// project (its name narrows to it, its facts beside it); only workspaces
/// where something happened have a lane, and the projects where nothing
/// did share one line at the end. `project.activity` is asked once per
/// project, all at once for the same range, so every lane shares one axis.
struct ProjectActivity: View {
    @Environment(AppModel.self) private var model
    let projects: [ProjectSummary]
    /// Every project: group heads, quiet workspaces and projects left out.
    let across: Bool
    @State private var results: [String: ProjectActivityResult] = [:]
    @State private var failures: [String: String] = [:]
    @State private var selected: EventKey?
    @State private var transcripts: [String: Fetched] = [:]
    @State private var generation = 0
    @FocusState private var focused: Bool

    /// An event by lane, time and what it is (a commit's sha, a turn's
    /// session): two commits in one second stay apart; it survives a reload.
    struct EventKey: Hashable {
        let lane: String
        let time: Int
        let commit: Bool
        let mark: String

        init(_ e: ActivityTape.Event, lane: String) {
            self.lane = lane
            time = e.time
            switch e {
            case .turn(let t): commit = false; mark = t.session
            case .commit(let c): commit = true; mark = c.sha
            }
        }
    }

    /// A session's entries and when they were fetched (unix ms): a turn
    /// that runs on past that is fetched again.
    struct Fetched {
        let entries: [Entry]
        let upTo: Int
    }

    /// A project's lanes in the order they show; across every project, a
    /// project whose call failed before anything came has none, only why.
    struct Group {
        let project: ProjectSummary
        let tapes: [ActivityTape]
        let failure: String?
    }

    static let labelW: CGFloat = 180
    static let laneH: CGFloat = 44

    var body: some View {
        let groups = groups
        let tapes = groups.flatMap(\.tapes)
        let axis = ActivityAcross.axis(groups.compactMap { results[$0.project.id] })
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(groups, id: \.project.id) { group in
                            if across { GroupHead(project: group.project, facts: ActivityFacts(group.tapes), failure: group.failure) }
                            ForEach(group.tapes, id: \.lane.workspaceId) { tape in
                                LaneRow(tape: tape, row: row(of: tape.lane), from: axis?.from ?? 0, to: axis?.to ?? 0,
                                        selected: selected?.lane == tape.lane.workspaceId ? selected : nil,
                                        openHistory: tape.lane.archived && !tape.lane.workspaceId.isEmpty
                                            ? { model.openHistory(id: tape.lane.workspaceId, project: group.project.id) } : nil) { key in
                                    selected = key
                                    focused = true
                                }
                                .id(tape.lane.workspaceId)
                                Rectangle().fill(Palette.line).frame(height: 0.5)
                            }
                        }
                        if let axis, !tapes.isEmpty { axisLine(axis.from) }
                        if across { quietLine }
                    }
                    .accessibilityElement(children: .contain)
                    .accessibilityLabel(title)
                }
                // ↑↓ never leaves the selected lane out of view.
                .onChange(of: selected?.lane) { _, lane in
                    if let lane { withAnimation(.easeOut(duration: Motion.duration)) { proxy.scrollTo(lane) } }
                }
            }
            .overlay { empty(tapes) }
            .frame(maxHeight: .infinity)
            detailPane(tapes)
        }
        // Inside the safe area: the toolbar's glass shows.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        .task(id: "\(projectKey)#\(model.activityRange)#\(liveKey)") { await load() }
        // The tape moves on while you look: once a minute, while shown.
        .task(id: "\(projectKey)#\(model.activityRange)") {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                if Task.isCancelled { return }
                await load()
            }
        }
        .task(id: "\(String(describing: selected))#\(axis?.to ?? 0)") { await loadTranscript(tapes) }
        // VoiceOver says what ←→ ↑↓ or a click selected.
        .onChange(of: selected) { old, new in
            guard old != nil, let new, let tape = tapes.first(where: { $0.lane.workspaceId == new.lane }), let e = event(new, tapes) else { return }
            let words = [laneTitle(tape.lane)] + (across ? [projectName(of: tape)] : []) + [ActivityWords.event(e, in: tape)]
            AccessibilityNotification.Announcement(words.joined(separator: ", ")).post()
        }
        .focusable()
        .focused($focused)
        .focusEffectDisabled()
        .onKeyPress(.leftArrow) { step(-1, tapes); return .handled }
        .onKeyPress(.rightArrow) { step(1, tapes); return .handled }
        .onKeyPress(.upArrow) { lane(-1, tapes); return .handled }
        .onKeyPress(.downArrow) { lane(1, tapes); return .handled }
        // Narrowed, Esc shows every project; across them nothing is wider.
        .onKeyPress(.escape) { model.widen(); return .handled }
        .defaultFocus($focused, true)
    }

    // MARK: Data

    private var projectKey: String { projects.map(\.id).joined(separator: ",") }

    /// The projects' sessions' states: a change reloads the tape.
    private var liveKey: String {
        let ids = Set(projects.map(\.id))
        return (model.status?.rows ?? []).filter { ids.contains($0.project.id) }
            .map { "\($0.ref):\($0.session?.state ?? ""):\($0.session?.stateSince ?? 0)" }.joined(separator: ",")
    }

    /// The groups in the projects' order. Narrowed: the project's every
    /// lane once it is loaded. Across: the lanes where something happened;
    /// a project without any is left out (`quietLine`), one whose call
    /// failed before anything came says why.
    private var groups: [Group] {
        projects.compactMap { p in
            guard let r = results[p.id] else {
                guard across, let failure = failures[p.id] else { return nil }
                return Group(project: p, tapes: [], failure: failure)
            }
            let tapes = tapes(of: r).filter { !across || $0.happened }
            return across && tapes.isEmpty ? nil : Group(project: p, tapes: tapes, failure: nil)
        }
    }

    /// Lanes in the inbox's order: what needs you first, then what runs,
    /// then by the last thing that happened.
    private func tapes(of r: ProjectActivityResult) -> [ActivityTape] {
        func rank(_ lane: ActivityLane) -> Int {
            guard !lane.archived, let row = row(of: lane), let s = ProjectRollup.state(of: row) else { return 1000 }
            return Counts.order.firstIndex(of: s) ?? 500
        }
        func last(_ lane: ActivityLane) -> Int {
            max(lane.spans.map(\.to).max() ?? 0, lane.commits.map(\.time).max() ?? 0)
        }
        return r.lanes.sorted { (rank($0), -last($0), $0.workspace) < (rank($1), -last($1), $1.workspace) }
            .map { ActivityTape($0, to: r.to) }
    }

    /// A lane's name as its label shows it: the title, or the short name
    /// of an archived lane.
    private func laneTitle(_ lane: ActivityLane) -> String {
        row(of: lane)?.workspace.displayTitle ?? shortName(lane.workspace)
    }

    private func row(of lane: ActivityLane) -> BoardRow? {
        guard !lane.archived, let row = model.row(for: lane.workspace), row.workspace.id == lane.workspaceId || lane.workspaceId.isEmpty else { return nil }
        return row
    }

    /// The project a lane belongs to, as the interface names it.
    private func projectName(of tape: ActivityTape) -> String {
        model.projectName(String(tape.lane.workspace.prefix { $0 != "/" }))
    }

    private var title: Text {
        if across { return Text("Activity across every project", comment: "Activity: the tape for VoiceOver, with no project picked") }
        let name = projects.first.map { $0.name.isEmpty ? $0.id : $0.name } ?? ""
        return Text("Activity of \(name)", comment: "Activity: the tape or a lane for VoiceOver")
    }

    /// Every project's activity at once, for one range ending now: the
    /// lanes share one axis. The gallery's staged answers stand in; a
    /// project it stages none for did nothing.
    private func load() async {
        let ids = projects.map(\.id)
        if let staged = model.stagedActivity {
            let from = staged.first?.from ?? 0, to = staged.first?.to ?? 0
            results = Dictionary(ids.map { id in (id, staged.first { $0.project == id } ?? ProjectActivityResult(project: id, from: from, to: to)) },
                                 uniquingKeysWith: { a, _ in a })
            transcripts = model.stagedActivityEntries.mapValues { Fetched(entries: $0, upTo: to) }
            selectDefault()
            return
        }
        generation += 1
        let gen = generation
        let now = Date()
        let from = model.activityRange.from(now: now), to = Int(now.timeIntervalSince1970 * 1000)
        let client = model.client
        let answers = await withTaskGroup(of: (String, Result<ProjectActivityResult, any Error>).self) { group in
            for id in ids {
                group.addTask {
                    do {
                        return (id, .success(try await client.call(SulkyMethods.projectActivity, ProjectActivityParams(project: id, from: from, to: to))))
                    } catch {
                        return (id, .failure(error))
                    }
                }
            }
            var all: [(String, Result<ProjectActivityResult, any Error>)] = []
            for await answer in group { all.append(answer) }
            return all
        }
        guard gen == generation else { return }
        // A project whose call failed keeps what it showed before.
        var next = results.filter { ids.contains($0.key) }
        var failed: [String: String] = [:]
        for (id, answer) in answers {
            switch answer {
            case .success(let r): next[id] = r
            case .failure(let error): failed[id] = SulkyError(error).description
            }
        }
        results = next
        failures = failed
        selectDefault()
    }

    /// The selected turn's session: its entries for the pane; again when
    /// the turn ran on after they were fetched.
    private func loadTranscript(_ tapes: [ActivityTape]) async {
        guard model.stagedActivity == nil, case .turn(let t)? = event(selected, tapes) else { return }
        if let have = transcripts[t.session], have.upTo >= t.to { return }
        let at = Int(Date().timeIntervalSince1970 * 1000)
        // Back to the turn's start, however far.
        if let entries = try? await SessionModel.pages(model.client, session: t.session, until: { $0.ts < t.from - 1000 }) {
            transcripts[t.session] = Fetched(entries: entries, upTo: at)
        }
    }

    /// Keeps the selection when it still exists; else the newest event of
    /// the first lane.
    private func selectDefault() {
        let tapes = groups.flatMap(\.tapes)
        if let s = selected, event(s, tapes) != nil { return }
        if let s = selected, let tape = tapes.first(where: { $0.lane.workspaceId == s.lane }),
           let e = tape.events.min(by: { abs($0.time - s.time) < abs($1.time - s.time) }) {
            selected = key(e, in: tape)
            return
        }
        guard let tape = tapes.first(where: { !$0.events.isEmpty }), let e = tape.events.last else { selected = nil; return }
        selected = key(e, in: tape)
    }

    private func key(_ e: ActivityTape.Event, in tape: ActivityTape) -> EventKey {
        EventKey(e, lane: tape.lane.workspaceId)
    }

    private func event(_ key: EventKey?, _ tapes: [ActivityTape]) -> ActivityTape.Event? {
        guard let key, let tape = tapes.first(where: { $0.lane.workspaceId == key.lane }) else { return nil }
        return tape.events.first { self.key($0, in: tape) == key }
    }

    // MARK: Keys

    private func step(_ by: Int, _ tapes: [ActivityTape]) {
        guard let s = selected, let tape = tapes.first(where: { $0.lane.workspaceId == s.lane }) else { selectDefault(); return }
        guard let i = tape.events.firstIndex(where: { key($0, in: tape) == s }) else { return }
        let j = max(0, min(tape.events.count - 1, i + by))
        selected = key(tape.events[j], in: tape)
    }

    /// ↑↓: the next lane with events, over the groups' heads.
    private func lane(_ by: Int, _ tapes: [ActivityTape]) {
        let withEvents = tapes.filter { !$0.events.isEmpty }
        guard !withEvents.isEmpty else { return }
        let i = selected.flatMap { s in withEvents.firstIndex { $0.lane.workspaceId == s.lane } } ?? (by > 0 ? -1 : withEvents.count)
        let tape = withEvents[max(0, min(withEvents.count - 1, i + by))]
        let time = selected?.time ?? Int.max
        if let e = tape.events.min(by: { abs($0.time - time) < abs($1.time - time) }) { selected = key(e, in: tape) }
    }

    // MARK: Parts

    /// The range's start and end under the lanes.
    private func axisLine(_ from: Int) -> some View {
        HStack(spacing: 0) {
            Color.clear.frame(width: Self.labelW)
            Text(verbatim: clock(from))
            Spacer()
            Text("now", comment: "Activity: the end of the tape")
        }
        .font(.style(.meta))
        .monospacedDigit()
        .foregroundStyle(Palette.dim)
        .padding(.horizontal, Space.s5)
        .padding(.vertical, Space.s2)
    }

    /// Across every project: the projects where nothing happened, in one
    /// line at the end (“notes, infra: nothing in the last 4 hours”).
    @ViewBuilder private var quietLine: some View {
        let quiet = ActivityAcross.quiet(projects.map(\.id), results)
        if !quiet.isEmpty {
            Text(verbatim: ActivityWords.nothing(in: quiet.map { model.projectName($0) }, model.activityRange))
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.s5)
                .padding(.vertical, Space.s3)
        }
    }

    @ViewBuilder private func empty(_ tapes: [ActivityTape]) -> some View {
        if across {
            if projects.isEmpty {
                Text("No projects yet", comment: "Empty state").font(.style(.body)).foregroundStyle(Palette.dim)
            } else if results.isEmpty, failures.isEmpty {
                ProgressView().controlSize(.small)
            }
        } else if let p = projects.first {
            if let failure = failures[p.id], results[p.id] == nil {
                Text(verbatim: failure).font(.style(.body)).foregroundStyle(Palette.dim).padding()
            } else if results[p.id] == nil {
                ProgressView().controlSize(.small)
            } else if tapes.isEmpty {
                Text("Nothing happened in \(p.name.isEmpty ? p.id : p.name) in this range", comment: "Activity: no lanes")
                    .font(.style(.body)).foregroundStyle(Palette.dim)
            }
        }
    }

    @ViewBuilder private func detailPane(_ tapes: [ActivityTape]) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            if let s = selected, let tape = tapes.first(where: { $0.lane.workspaceId == s.lane }), let e = event(s, tapes) {
                EventDetail(tape: tape, title: laneTitle(tape.lane), event: e, project: across ? projectName(of: tape) : nil, entries: entries(for: e), commits: commits(for: e, in: tape))
            } else {
                Text("Select a turn or commit – ←→ move between events, ↑↓ between workspaces", comment: "Activity: the empty detail pane")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        .padding(.horizontal, Space.s5)
        .padding(.vertical, Space.s4)
        .frame(maxWidth: .infinity, minHeight: 116, alignment: .topLeading)
        .background(Palette.sidebar)
        .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
    }

    /// A turn's tool calls and prompts, from its session's transcript.
    private func entries(for e: ActivityTape.Event) -> [Entry]? {
        guard case .turn(let t) = e, let all = transcripts[t.session]?.entries else { return nil }
        return all.filter { $0.ts >= t.from - 1000 && $0.ts <= t.to + 1000 && ["prompt", "tool_call", "tool_failed", "decision", "permission"].contains($0.kind) }
    }

    /// Commits made during a turn (or up to a minute after it).
    private func commits(for e: ActivityTape.Event, in tape: ActivityTape) -> [CommitInfo] {
        guard case .turn(let t) = e else { return [] }
        return tape.lane.commits.filter { $0.time >= t.from && $0.time <= t.to + 60_000 }
    }
}

/// A project's head across every project: its name, which
/// narrows to it, and its facts (“4 workspaces · 9 turns · 3 commits”);
/// when its activity could not be loaded, why.
private struct GroupHead: View {
    @Environment(AppModel.self) private var model
    let project: ProjectSummary
    let facts: ActivityFacts
    let failure: String?

    var body: some View {
        let name = project.name.isEmpty ? project.id : project.name
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: name)
                    .font(.style(.bodyMedium))
                    .foregroundStyle(Palette.ink)
                    .contentShape(Rectangle())
                    .onTapGesture { model.narrow(to: project.id) }
                    .help(Text("Show only \(name)", comment: "Board: tooltip of a column's head, a click narrows to the project"))
                if failure == nil {
                    Text(verbatim: "· " + ActivityWords.facts(facts)).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                Spacer(minLength: 0)
            }
            if let failure {
                Text(verbatim: failure).font(.style(.meta)).foregroundStyle(Palette.dim).truncationMode(.tail)
            }
        }
        .lineLimit(1)
        .padding(.horizontal, Space.s5)
        .padding(.top, Space.s4)
        .padding(.bottom, Space.s1)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) { Rectangle().fill(Palette.line).frame(height: 0.5) }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits([.isHeader, .isButton])
        .accessibilityAction { model.narrow(to: project.id) }
        .accessibilityIdentifier("activity.group." + project.id)
    }
}

/// One workspace's lane: its name and state, the tape.
private struct LaneRow: View {
    let tape: ActivityTape
    let row: BoardRow?
    let from: Int
    let to: Int
    let selected: ProjectActivity.EventKey?
    /// An archived lane's label opens its history.
    var openHistory: (() -> Void)? = nil
    let select: (ProjectActivity.EventKey) -> Void

    var body: some View {
        HStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: row?.workspace.displayTitle ?? shortName(tape.lane.workspace))
                    .font(.style(.body)).foregroundStyle(tape.lane.archived ? Palette.dim : Palette.ink).lineLimit(1)
                state.font(.style(.meta)).lineLimit(1)
            }
            .frame(width: ProjectActivity.labelW, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture { openHistory?() }
            .help(openHistory == nil ? Text(verbatim: "") : Text("Open History", comment: "Menu: an archived workspace's runs, read only"))
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(openHistory == nil ? [] : .isButton)
            .accessibilityActions {
                if let openHistory {
                    Button(action: openHistory) { Text("Open History", comment: "Menu: an archived workspace's runs, read only") }
                }
            }
            track
        }
        .padding(.horizontal, Space.s5)
        .frame(height: ProjectActivity.laneH)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder private var state: some View {
        if tape.lane.archived {
            HStack(spacing: 6) {
                Dot(color: Palette.gray, size: Layout.dot, hollow: true)
                Text("archived", comment: "Activity: an archived workspace's lane").foregroundStyle(Palette.dim)
            }
        } else if let row, let s = ProjectRollup.state(of: row) {
            // A failed setup has no session: the workspace's own state and time.
            let since = row.session?.stateSince ?? row.workspace.stateSince
            HStack(spacing: 6) {
                StateDot(state: s)
                Text(verbatim: "\(String(localized: StateStyle(s).word)) \(age(since: since))").foregroundStyle(Palette.dim)
            }
        } else {
            Text("idle", comment: "State word: a workspace without a running agent (API stopped)").foregroundStyle(Palette.dim)
        }
    }

    private var track: some View {
        let span = max(1, to - from)
        return GeometryReader { geo in
            let w = geo.size.width
            let x = { (t: Int) -> CGFloat in CGFloat(t - from) / CGFloat(span) * w }
            Canvas { ctx, size in
                let mid = size.height / 2
                let bar: CGFloat = 6
                for t in tape.turns {
                    let x0 = max(0, x(t.from)), x1 = min(w, max(x(t.to), x0 + 3))
                    let on = selected == ProjectActivity.EventKey(.turn(t), lane: tape.lane.workspaceId)
                    ctx.fill(Path(roundedRect: CGRect(x: x0, y: mid - bar / 2, width: x1 - x0, height: bar), cornerRadius: bar / 2),
                             // `gray` holds 3:1 against the ground in every theme
                             // (5-accessibility.md: marks that carry information);
                             // the selected span in `ink`.
                             with: .color(on ? Palette.ink : Palette.gray))
                }
                if let live = tape.live {
                    let x0 = max(0, x(live.from)), x1 = min(w, max(x(live.to), x0 + 6))
                    ctx.fill(Path(roundedRect: CGRect(x: x0, y: mid - bar / 2, width: x1 - x0, height: bar), cornerRadius: bar / 2),
                             with: .color(StateStyle(live.state).color))
                }
                for c in tape.lane.commits {
                    let on = selected == ProjectActivity.EventKey(.commit(c), lane: tape.lane.workspaceId)
                    let tw: CGFloat = on ? 3 : 1.5
                    ctx.fill(Path(CGRect(x: x(c.time) - tw / 2, y: mid - 8, width: tw, height: 16)), with: .color(Palette.ink))
                }
            }
            .contentShape(Rectangle())
            .onTapGesture { p in
                // The event nearest the click.
                let t = from + Int(p.x / max(1, w) * CGFloat(span))
                if let e = tape.events.min(by: { abs($0.time - t) < abs($1.time - t) }) {
                    select(ProjectActivity.EventKey(e, lane: tape.lane.workspaceId))
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Activity of \(row?.workspace.displayTitle ?? shortName(tape.lane.workspace))", comment: "Activity: the tape or a lane for VoiceOver"))
        .accessibilityValue(Text(verbatim: summary))
        .accessibilityChildren {
            ForEach(Array(tape.events.enumerated()), id: \.offset) { _, e in
                let key = ProjectActivity.EventKey(e, lane: tape.lane.workspaceId)
                Text(verbatim: ActivityWords.event(e, in: tape))
                    .accessibilityAddTraits(selected == key ? [.isButton, .isSelected] : .isButton)
                    .accessibilityAction { select(key) }
            }
        }
    }

    /// “6 turns, 2 commits”.
    private var summary: String {
        [String(localized: "\(tape.turns.count) turns", comment: "Activity"), String(localized: "\(tape.lane.commits.count) commits")]
            .joined(separator: ", ")
    }
}

/// The selected event under the tape: “checkout-v2 at 13:15 · 4m · turn
/// 4 of 6” (across every project “checkout-v2 · shop · at 13:15 …”), then
/// the turn's prompt and tool calls and the commits made in it – or the
/// commit.
private struct EventDetail: View {
    let tape: ActivityTape
    /// The workspace's title, as the lane's label says it.
    let title: String
    let event: ActivityTape.Event
    /// Across every project: the lane's project, named beside the workspace.
    let project: String?
    /// The turn's entries; nil while its transcript loads.
    let entries: [Entry]?
    let commits: [CommitInfo]

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            head
            switch event {
            case .turn:
                if let entries {
                    let tools = entries.filter { $0.kind != "prompt" }
                    if let prompt = entries.first(where: { $0.kind == "prompt" }) {
                        TextRuns().adding(String(localized: "You", comment: "Search hit: your prompt") + " · ", Palette.dim).adding(prompt.text, Palette.ink).text
                            .font(.style(.body)).lineLimit(1)
                    }
                    ForEach(Array(tools.suffix(5)), id: \.seq) { ToolLine(entry: $0).font(.style(.body)) }
                    if tools.count > 5 {
                        Text("and \(tools.count - 5) more", comment: "Activity: more tool calls in a turn").font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
                ForEach(commits, id: \.sha) { CommitLine(commit: $0, fromTurn: true) }
            case .commit(let c):
                CommitLine(commit: c, fromTurn: false)
            }
        }
    }

    private var head: some View {
        var runs = TextRuns()
        runs.add(title, Palette.ink, font: .style(.bodyMedium))
        let lead = project.map { " · \($0) · " } ?? "  "
        runs.add(lead + ActivityWords.event(event, in: tape) + " · " + String(localized: "←→ move between events", comment: "Activity: hint"),
                 Palette.dim, font: .style(.meta))
        return runs.text.lineLimit(1)
    }
}

/// “13:15  commit a41c2e0 Round tax per order · from this turn”.
private struct CommitLine: View {
    let commit: CommitInfo
    let fromTurn: Bool

    var body: some View {
        var runs = TextRuns()
        runs.add(clock(commit.time) + "  ", Palette.dim)
        runs.add(String(localized: "commit", comment: "Activity: before a commit's hash") + " ", Palette.dim)
        runs.add(String(commit.sha.prefix(7)), Palette.ink, font: .style(.code))
        runs.add(" " + commit.subject, Palette.ink)
        if fromTurn { runs.add(" · " + String(localized: "from this turn", comment: "Activity: a commit made in the turn"), Palette.dim) }
        return runs.text.font(.style(.body)).lineLimit(1).truncationMode(.middle)
    }
}

/// Words for the tape's events (the pane and VoiceOver).
enum ActivityWords {
    /// “at 13:15 · 4m · turn 4 of 6” or “at 13:15 · commit a41c2e0 Round tax”.
    static func event(_ e: ActivityTape.Event, in tape: ActivityTape) -> String {
        switch e {
        case .turn(let t):
            let at = String(localized: "at \(clock(t.from))", comment: "Activity: when an event happened")
            let turn = String(localized: "turn \(tape.number(of: t)) of \(tape.turns.count)", comment: "Activity")
            return [at, compactDuration(max(0, (t.to - t.from) / 1000)), turn].joined(separator: " · ")
        case .commit(let c):
            let at = String(localized: "at \(clock(c.time))", comment: "Activity: when an event happened")
            return [at, String(localized: "commit \(String(c.sha.prefix(7)) + " " + c.subject)", comment: "Activity: a commit, its short sha and subject")].joined(separator: " · ")
        }
    }

    /// A group head's facts across every project: “4 workspaces · 9 turns
    /// · 3 commits”; commits only when there are any.
    static func facts(_ f: ActivityFacts) -> String {
        var parts = [String(localized: "\(f.workspaces) workspaces", comment: "Palette: a project's workspaces"),
                     String(localized: "\(f.turns) turns", comment: "Activity")]
        if f.commits > 0 { parts.append(String(localized: "\(f.commits) commits")) }
        return parts.joined(separator: " · ")
    }

    /// The projects where nothing happened across every project: “notes,
    /// infra: nothing in the last 4 hours”.
    static func nothing(in projects: [String], _ range: ActivityRange) -> String {
        let names = projects.joined(separator: ", ")
        return switch range {
        case .hour1: String(localized: "\(names): nothing in the last hour", comment: "Activity across every project: the projects where nothing happened")
        case .hours4: String(localized: "\(names): nothing in the last 4 hours", comment: "Activity across every project: the projects where nothing happened")
        case .today: String(localized: "\(names): nothing today", comment: "Activity across every project: the projects where nothing happened")
        }
    }
}

/// Unix ms as a local clock time.
private func clock(_ millis: Int) -> String {
    clockTime(unixSeconds: millis / 1000)
}
