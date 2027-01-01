import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The transcript asks for its scrolls after the layout pass that
/// measured the geometry, not inside it. The test hosts the real
/// `TranscriptView` in a window and streams into a long running turn while
/// it follows, then at the top where earlier runs wait: the view still
/// follows to the end, and stays where it was let go.
///
/// SwiftUI's own complaints about geometry actions are not read from the
/// log: it prints each once per process, and other suites' views share
/// the process (the run loop this test spins runs them too). Serialized:
/// ⌘↑ is a notification every hosted transcript hears.
@Suite(.serialized) @MainActor struct TranscriptLayoutTests {
    /// A running turn of `count` entries: messages of mixed length (lists,
    /// a table, code) between tool calls, so the lazy stack's estimated
    /// heights differ from the real ones.
    static func turn(_ count: Int) -> [Entry] {
        var entries = [Entry(seq: 1, ts: Fixtures.ago(3000), kind: "prompt", text: "Rework the tax rounding and run every test.")]
        for i in 2...count {
            let ts = Fixtures.ago(3000 - i)
            switch i % 5 {
            case 0:
                entries.append(Entry(seq: i, ts: ts, kind: "tool_call", text: "Read src/cart/file\(i).ts", toolCallId: "t\(i)", toolKind: "read",
                                     files: [Location(path: "src/cart/file\(i).ts")], toolStatus: "completed"))
            case 1:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: """
                Step \(i): the totals per order.

                | order | before | after |
                |---|---|---|
                | \(i) | 10.004 | 10.00 |
                | \(i + 1) | 3.335 | 3.34 |
                """))
            case 2:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: String(repeating: "A longer paragraph about rounding per order rather than per line. ", count: 1 + i % 7)))
            case 3:
                entries.append(Entry(seq: i, ts: ts, kind: "message", text: "- one\n- two\n  - nested \(i)\n- three\n\n```\nlet total = \(i)\n```"))
            default:
                entries.append(Entry(seq: i, ts: ts, kind: "tool_call", text: "npm test -- \(i)", toolCallId: "t\(i)", toolKind: "execute",
                                     toolStatus: "completed"))
            }
        }
        return entries
    }

    /// Earlier runs above the shown one, with more to load.
    static func earlierRuns(_ shown: Session, tables: Bool) -> [EarlierRun] {
        (1...4).map { n in
            let s = Fixtures.session("e\(n)", state: SessionState.stopped, since: Fixtures.ago(10_000 * n))
            let entries = turn(40).filter { tables || !$0.text.contains("|---|") }
            return EarlierRun(session: s, next: shown, blocks: TranscriptBlock.blocks(entries), cut: true)
        }
    }

    /// The window around the view, as the gallery's window renderer makes it.
    /// `asleep` says whether the display sleeps; nil asks the real one.
    private func host(_ model: AppModel, jump: Animation = .smooth(duration: 0.3), asleep: Bool? = nil) -> NSWindow {
        let controller = NSHostingController(rootView: TranscriptView().environment(model)
            .environment(\.transcriptJumpAnimation, jump).environment(\.displayAsleep, asleep)
            .frame(width: 820, height: 640))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 820, height: 640), styleMask: [.titled, .resizable],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.orderFrontRegardless()
        return window
    }

    private func pump(_ seconds: Double) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    /// The transcript's scroll view: the tallest document in the window.
    private func scroller(_ window: NSWindow) -> NSScrollView? {
        // The outer ones only: a table's sideways scroll sits inside.
        func all(_ v: NSView) -> [NSScrollView] {
            if let s = v as? NSScrollView { return [s] }
            return v.subviews.flatMap(all)
        }
        return window.contentView.flatMap { all($0).max { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) } }
    }

    /// How far the end lies below what shows, and how far the top above it.
    private func place(_ window: NSWindow) -> (toEnd: CGFloat, fromTop: CGFloat)? {
        guard let s = scroller(window), let doc = s.documentView else { return nil }
        let shown = s.contentView.documentVisibleRect
        return doc.isFlipped ? (doc.frame.height - shown.maxY, shown.minY) : (shown.minY, doc.frame.height - shown.maxY)
    }

    /// Prose rows drawn in the visible part: their text views, laid out
    /// where the scroll view shows. None while rows exist is the blank view.
    private func proseInView(_ window: NSWindow) -> Int {
        guard let s = scroller(window), let doc = s.documentView else { return 0 }
        let shown = s.contentView.documentVisibleRect
        func all(_ v: NSView) -> [NSView] { (v is ProseTextView ? [v] : []) + v.subviews.flatMap(all) }
        return all(doc).filter { !$0.isHiddenOrHasHiddenAncestor && doc.convert($0.bounds, from: $0).intersects(shown) }.count
    }

    @Test func streamingFollowsAndLetGoHolds() throws {
        try streamThenTop(jump: .smooth(duration: 0.3), asleep: nil)
    }

    /// The display sleeps: no animation moves, so an animated ⌘↑ never
    /// left the end (the runs with the display off failed so, at toEnd
    /// 221, fromTop 86609). The animation here never arrives either, as on
    /// a sleeping display; the jump does not wait for it.
    @Test func letGoLandsWhileTheDisplaySleeps() throws {
        try streamThenTop(jump: .linear(duration: 10_000), asleep: true)
    }

    /// A long turn ends while the view follows: the finished turn folds and
    /// the content shrinks under the view. The view must end at the new
    /// end, not past it, where the lazy stack draws no row at all.
    @Test func turnEndFoldLeavesNoBlankView() throws {
        let row = Fixtures.row(Fixtures.shop, "cart-tax", Fixtures.cartTax)
        let model = AppModel.staged(status: nil, inbox: [])
        var entries = Self.turn(300)
        model.session.stage(row: row, entries: entries)
        model.session.stage(earlierRuns: Self.earlierRuns(Fixtures.cartTax, tables: true), more: false)
        let window = host(model)
        defer { window.close() }
        pump(0.8)
        let before = try #require(place(window))
        #expect(before.toEnd < CGFloat(TranscriptFollow.endSlack), "the view follows the running turn: \(before)")
        let tall = scroller(window)?.documentView?.frame.height ?? 0

        entries.append(Entry(seq: entries.count + 1, ts: Fixtures.ago(1), kind: "turn_end", text: "end_turn"))
        let waiting = Fixtures.session("s6", state: SessionState.awaitingInput, since: Fixtures.ago(1), model: "Sonnet 5.5", used: 76_000, size: 200_000)
        model.session.stage(row: Fixtures.row(Fixtures.shop, "cart-tax", waiting), entries: entries)
        pump(1.0)
        let short = scroller(window)?.documentView?.frame.height ?? 0
        let after = try #require(place(window))
        #expect(short < tall, "the finished turn folds: \(tall) → \(short)")
        #expect(short > 640, "earlier runs keep the content taller than the view: \(short)")
        #expect(after.toEnd > -1, "the view stands within the content, not past its end: \(after), document \(short)")
        #expect(after.toEnd < CGFloat(TranscriptFollow.endSlack), "the view ends at the folded turn's end: \(after)")
        #expect(proseInView(window) > 0, "rows are drawn where the view stands: \(after), document \(short)")
    }

    /// Another session opens at its end with its rows drawn, and so does
    /// the first one again: a switch never leaves the view blank.
    @Test func aSessionSwitchLeavesNoBlankView() throws {
        let model = AppModel.staged(status: nil, inbox: [])
        let a = Fixtures.row(Fixtures.shop, "cart-tax", Fixtures.cartTax)
        let bSession = Fixtures.session("s9", state: SessionState.awaitingInput, since: Fixtures.ago(1))
        let b = Fixtures.row(Fixtures.shop, "search-ui", bSession)
        var bEntries = Self.turn(120)
        bEntries.append(Entry(seq: 121, ts: Fixtures.ago(1), kind: "turn_end", text: "end_turn"))
        bEntries += Self.turn(160).map { e in var e = e; e.seq += 121; if !e.toolCallId.isEmpty { e.toolCallId = "b" + e.toolCallId }; return e }
        model.session.stage(row: a, entries: Self.turn(300))
        let window = host(model)
        defer { window.close() }
        pump(0.8)
        var log: [String] = []
        for (row, entries) in [(b, bEntries), (a, Self.turn(300)), (b, bEntries)] {
            model.session.stage(row: row, entries: entries)
            pump(1.0)
            let p = place(window)
            log.append("\(row.session?.id ?? "") \(String(describing: p)) prose \(proseInView(window))")
            #expect(proseInView(window) > 0, "rows are drawn after the switch: \(log)")
            #expect((p?.toEnd ?? 0) > -1 || (p?.fromTop ?? 0) < 1, "the view stands within the content: \(log)")
        }
    }

    /// `count` finished turns of `each` entries, numbered on from `from`,
    /// with their outline.
    static func turns(_ count: Int, each: Int, from: Int = 0) -> (entries: [Entry], outline: [OutlineTurn]) {
        var entries: [Entry] = [], outline: [OutlineTurn] = []
        for k in 0..<count {
            let base = from + entries.count
            let turn = Self.turn(each).map { e in
                var e = e
                e.seq += base
                if !e.toolCallId.isEmpty { e.toolCallId = "k\(k)" + e.toolCallId }
                return e
            }
            entries += turn
            let end = base + each + 1
            entries.append(Entry(seq: end, ts: Fixtures.ago(1), kind: "turn_end", text: "end_turn"))
            outline.append(OutlineTurn(number: k + 1, promptSeq: base + 1, endSeq: end, prompt: "Turn \(k + 1)"))
        }
        return (entries, outline)
    }

    /// Back to a workspace as the app switches: the session first, with the
    /// other workspace's entries still shown (dimmed) and the view sent to
    /// their end; its snapshot a moment later, then its outline (the rail)
    /// and its earlier runs. Seen blank on 2026-12-30 after coming back from
    /// another workspace, until the person scrolled.
    @Test func switchingBackToAWorkspaceLeavesNoBlankView() throws {
        let model = AppModel.staged(status: nil, inbox: [])
        let aSession = Fixtures.session("s6", state: SessionState.awaitingInput, since: Fixtures.ago(60))
        let a = Fixtures.row(Fixtures.shop, "cart-tax", aSession)
        let bSession = Fixtures.session("s9", state: SessionState.awaitingInput, since: Fixtures.ago(1))
        let b = Fixtures.row(Fixtures.shop, "issues", bSession)
        let long = Self.turns(9, each: 60)
        let short = Self.turns(2, each: 12)
        let other = Self.turns(6, each: 40)
        model.session.stage(row: a, entries: long.entries, outline: long.outline)
        let window = host(model)
        defer { window.close() }
        pump(0.8)
        #expect(proseInView(window) > 0, "rows show at the start")
        var log: [String] = []
        for (delay, theirs) in [(0.05, short), (0.3, short), (0.05, other), (0.3, other), (0.6, other)] {
            // Over to the other workspace.
            model.session.show(row: b)
            pump(delay)
            model.session.stage(snapshot: theirs.entries)
            model.session.stage(outline: theirs.outline)
            pump(0.8)
            // And back.
            model.session.show(row: a)
            pump(delay)
            model.session.stage(snapshot: long.entries)
            pump(0.05)
            model.session.stage(outline: long.outline)
            model.session.stage(earlierRuns: Self.earlierRuns(aSession, tables: false), more: true)
            pump(1.2)
            let p = place(window)
            log.append("d\(delay) o\(theirs.entries.count): end \(Int(p?.toEnd ?? -1)) top \(Int(p?.fromTop ?? -1)) doc \(Int(scroller(window)?.documentView?.frame.height ?? 0)) prose \(proseInView(window))")
            #expect(proseInView(window) > 0, "rows are drawn after switching back: \(log)")
            #expect(model.transcriptShown, "the transcript counts as shown after the switch (its commands stay enabled)")
        }
    }

    /// Back to a workspace with real transcripts, the way the blank view of
    /// 2026-12-30 was reproduced: a list kept across the switch sized rows
    /// with another session's cached heights (block ids are entry seqs).
    /// Opt-in: real transcripts, as `session.transcript` (limit 500) and
    /// `session.outline` returned them, from `SULKY_REAL_TRANSCRIPTS`
    /// (`<name>.transcript.json`, `<name>.outline.json`; the first name in
    /// `SULKY_REAL_ORDER` is the other workspace, the rest are switched
    /// back to). Skipped without them.
    @Test func realTranscriptsSwitchBack() throws {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["SULKY_REAL_TRANSCRIPTS"], let order = env["SULKY_REAL_ORDER"]?.split(separator: ",").map(String.init),
              order.count >= 2 else { return }
        func load(_ name: String) throws -> (BoardRow, [Entry], [OutlineTurn]) {
            let t = try JSONDecoder().decode(SessionTranscriptResult.self, from: Data(contentsOf: URL(fileURLWithPath: "\(dir)/\(name).transcript.json")))
            let o = try JSONDecoder().decode(SessionOutlineResult.self, from: Data(contentsOf: URL(fileURLWithPath: "\(dir)/\(name).outline.json")))
            return (Fixtures.row(Fixtures.shop, name, t.session), t.entries, o.turns)
        }
        let other = try load(order[0])
        let model = AppModel.staged(status: nil, inbox: [])
        var log: [String] = []
        final class Reports: @unchecked Sendable { nonisolated(unsafe) var list: [String] = [] }
        let reports = Reports()
        let token = NotificationCenter.default.addObserver(forName: .transcriptBlank, object: nil, queue: nil) { n in
            reports.list.append(n.object as? String ?? "?")
        }
        var blanks: [String] { reports.list }
        defer { NotificationCenter.default.removeObserver(token) }
        for name in order.dropFirst() {
            let back = try load(name)
            model.session.stage(row: back.0, entries: back.1, outline: back.2)
            let window = host(model)
            defer { window.close() }
            pump(1.0)
            log.append("\(name) start prose \(proseInView(window))")
            for delay in [0.05, 0.3, 0.6, 0.05, 1.0] {
                model.session.show(row: other.0)
                pump(delay)
                model.session.stage(snapshot: other.1)
                model.session.stage(outline: other.2)
                pump(1.0)
                let oProse = proseInView(window), oBlanks = blanks.count
                model.session.show(row: back.0)
                pump(delay)
                model.session.stage(snapshot: back.1, more: true)
                pump(0.05)
                model.session.stage(outline: back.2)
                pump(1.5)
                let p = place(window), prose = proseInView(window)
                log.append("\(name.prefix(6)) d\(delay) other prose \(oProse) blank \(oBlanks) | back end \(Int(p?.toEnd ?? -1)) doc \(Int(scroller(window)?.documentView?.frame.height ?? 0)) prose \(prose) blank \(blanks.count)")
                #expect(oProse > 0 && prose > 0, "rows are drawn on both sides: \(log.last ?? "")")
                #expect(model.transcriptShown, "the transcript counts as shown after the switch (its commands stay enabled)")
            }
        }
        #expect(blanks.isEmpty, "blank: \(blanks.first ?? "") | rounds: \(log.filter { $0.contains("prose 0") || !$0.hasSuffix("blank 0") })")
    }

    /// Quick switches through several workspaces, each with the window's
    /// transcript at another height (the composer, a question card or the
    /// terminal strip differ per workspace), entries loading above and
    /// output streaming in: every switch settles. Seen on 2027-01-01 as a
    /// 60 s hang after the fifth switch in 30 s: SwiftUI logged “Geometry
    /// action is cycling between duplicate values” and the main thread
    /// stayed in the lazy stack's layout. A watchdog samples the main
    /// thread and fails the run instead of letting it hang. With
    /// `SULKY_REAL_TRANSCRIPTS` and `SULKY_REAL_ORDER` it switches through
    /// those workspaces (every name in the order); without them, through
    /// synthetic ones.
    @Test func quickSwitchesSettle() throws {
        let env = ProcessInfo.processInfo.environment
        var spaces: [(row: BoardRow, entries: [Entry], outline: [OutlineTurn])] = []
        if let dir = env["SULKY_REAL_TRANSCRIPTS"], let order = env["SULKY_REAL_ORDER"]?.split(separator: ",").map(String.init), order.count >= 2 {
            for name in order {
                let t = try JSONDecoder().decode(SessionTranscriptResult.self, from: Data(contentsOf: URL(fileURLWithPath: "\(dir)/\(name).transcript.json")))
                let o = try JSONDecoder().decode(SessionOutlineResult.self, from: Data(contentsOf: URL(fileURLWithPath: "\(dir)/\(name).outline.json")))
                spaces.append((Fixtures.row(Fixtures.shop, name, t.session), t.entries, o.turns))
            }
        } else {
            for (k, shape) in [(8, 40), (6, 30), (9, 50), (23, 20)].enumerated() {
                let s = Fixtures.session("q\(k)", state: k % 2 == 0 ? SessionState.running : SessionState.awaitingInput, since: Fixtures.ago(60))
                let t = Self.turns(shape.0, each: shape.1)
                spaces.append((Fixtures.row(Fixtures.shop, "quick-\(k)", s), t.entries, t.outline))
            }
        }
        let model = AppModel.staged(status: nil, inbox: [])
        let first = spaces[0]
        model.session.stage(row: first.row, entries: first.entries, outline: first.outline)
        let controller = NSHostingController(rootView: TranscriptView().environment(model)
            .frame(maxWidth: .infinity, maxHeight: .infinity))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 820, height: 640), styleMask: [.titled, .resizable],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.orderFrontRegardless()
        defer { window.close() }
        let watchdog = MainWatchdog(limit: 10)
        defer { watchdog.stop() }
        pump(1.0)

        // The heights the transcript had on 2027-01-01, one per switch.
        let heights: [CGFloat] = [492, 340, 586, 526, 640, 410]
        var log: [String] = []
        var round = 0
        for delay in [0.3, 0.05, 1.0, 0.1, 0.6, 0.05, 0.3, 0.02] {
            for (i, space) in spaces.enumerated() {
                round += 1
                watchdog.phase = "round \(round): to \(space.row.workspace.name), delay \(delay)"
                // As the app switches: the row, the window's other parts, the
                // snapshot (the tail of the run, more above), the outline.
                model.session.show(row: space.row)
                window.setContentSize(NSSize(width: 820, height: heights[(round + i) % heights.count]))
                pump(delay)
                let cut = max(0, space.entries.count - 200)
                model.session.stage(snapshot: Array(space.entries[cut...]), more: cut > 0)
                pump(0.02)
                model.session.stage(outline: space.outline)
                pump(delay)
                // Entries above, as `loadEarlier` brings them.
                if cut > 0 {
                    model.session.stage(snapshot: space.entries, more: false)
                    pump(0.05)
                }
                // Output streams in.
                var entries = space.entries
                let seq = (entries.last?.seq ?? 0) + 1
                entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "message", text: "Streaming"))
                for j in 0..<6 {
                    entries[entries.count - 1].text += j % 3 == 2 ? "\n\n- item \(j)\n" : " word \(j)"
                    model.session.stage(snapshot: entries)
                    pump(1.0 / 30)
                }
                let p = place(window)
                log.append("\(round) \(space.row.workspace.name) d\(delay): end \(Int(p?.toEnd ?? -1)) doc \(Int(scroller(window)?.documentView?.frame.height ?? 0)) prose \(proseInView(window))")
            }
        }
        pump(1.0)
        #expect(watchdog.stalls.isEmpty, "the main thread stalled: \(watchdog.stalls) | \(log.suffix(4))")
        #expect(proseInView(window) > 0, "rows are drawn at the end: \(log.suffix(4))")
    }

    /// One switch between two real workspaces, as the app makes it, in the
    /// whole session view (header, transcript, subagent strip, composer),
    /// with each session's subagents: the switch that hung the app on
    /// 2027-01-01 (to a running turn of 449 tool calls and 47 subagents).
    /// Opt-in: `SULKY_REAL_TRANSCRIPTS` as for `realTranscriptsSwitchBack`
    /// (with `<name>.subagents.json`), `SULKY_REAL_SWITCH=<from>,<to>`.
    @Test func realSwitchWithSubagents() throws {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["SULKY_REAL_TRANSCRIPTS"], let pair = env["SULKY_REAL_SWITCH"]?.split(separator: ",").map(String.init),
              pair.count == 2 else { return }
        struct Space {
            let row: BoardRow
            let entries: [Entry]
            let outline: [OutlineTurn]
            let subagents: [Subagent]
        }
        func load(_ name: String) throws -> Space {
            func data(_ kind: String) throws -> Data { try Data(contentsOf: URL(fileURLWithPath: "\(dir)/\(name).\(kind).json")) }
            let t = try JSONDecoder().decode(SessionTranscriptResult.self, from: data("transcript"))
            let o = try JSONDecoder().decode(SessionOutlineResult.self, from: data("outline"))
            let a = try JSONDecoder().decode(SessionSubagentsResult.self, from: data("subagents"))
            return Space(row: Fixtures.row(Fixtures.shop, name, t.session), entries: t.entries, outline: o.turns, subagents: a.subagents)
        }
        let from = try load(pair[0]), to = try load(pair[1])
        let status = StatusResult(projects: [ProjectSummary(id: "shop", name: "shop")], rows: [from.row, to.row])
        let model = AppModel.staged(status: status, inbox: [], selected: from.row.ref, entries: from.entries, subagents: from.subagents)
        model.session.stage(outline: from.outline)
        let controller = NSHostingController(rootView: SessionView().environment(model).frame(maxWidth: .infinity, maxHeight: .infinity))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 960, height: 760), styleMask: [.titled, .resizable],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.orderFrontRegardless()
        defer { window.close() }
        let watchdog = MainWatchdog(limit: 10)
        defer { watchdog.stop() }
        pump(1.0)
        var log: [String] = []
        for (round, delay) in [0.05, 0.3, 0.6, 0.02, 1.0, 0.15].enumerated() {
            for (a, b) in [(from, to), (to, from)] {
                watchdog.phase = "round \(round + 1): \(a.row.workspace.name) → \(b.row.workspace.name), delay \(delay)"
                // As `select(ref:)`: the row first, the old entries dimmed;
                // then the snapshot with its subagents, the outline.
                model.select(ref: b.row.ref)
                pump(delay)
                model.session.stage(row: b.row, entries: b.entries, outline: b.outline, subagents: b.subagents)
                model.session.stage(snapshot: b.entries, more: true)
                pump(1.2)
                let p = place(window)
                log.append("\(round + 1) → \(b.row.workspace.name): end \(Int(p?.toEnd ?? -1)) doc \(Int(scroller(window)?.documentView?.frame.height ?? 0)) prose \(proseInView(window))")
            }
        }
        #expect(watchdog.stalls.isEmpty, "the main thread stalled: \(watchdog.stalls) | \(log)")
        // Both end in runs of tool calls: no prose need show at their end.
        let p = place(window)
        #expect((p?.toEnd ?? -1) > -1, "the view stands within the content: \(log)")
    }

    private func streamThenTop(jump: Animation, asleep: Bool?) throws {
        let session = Fixtures.cartTax
        let row = Fixtures.row(Fixtures.shop, "cart-tax", session)
        let model = AppModel.staged(status: nil, inbox: [])
        var entries = Self.turn(300)
        model.session.stage(row: row, entries: entries)
        model.session.stage(earlierRuns: Self.earlierRuns(session, tables: true), more: true)
        let window = host(model, jump: jump, asleep: asleep)
        defer { window.close() }
        pump(0.5)

        // Following at the end while a message streams in.
        var seq = entries.count + 1
        entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "message", text: "Streaming"))
        for i in 0..<120 {
            entries[entries.count - 1].text += i % 9 == 0 ? "\n\n- item \(i)\n" : " word \(i)"
            if i % 30 == 29 {
                seq += 1
                entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "tool_call", text: "npm test", toolCallId: "s\(seq)", toolKind: "execute",
                                     toolStatus: "in_progress"))
                seq += 1
                entries.append(Entry(seq: seq, ts: Fixtures.ago(1), kind: "message", text: "More"))
            }
            model.session.stage(row: row, entries: entries)
            pump(1.0 / 60)
        }
        pump(0.5)
        let following = try #require(place(window))
        #expect(following.toEnd < CGFloat(TranscriptFollow.endSlack), "the view follows the output to its end: \(following)")

        // At the top (⌘↑ lets go), while it streams on.
        NotificationCenter.default.post(name: .transcriptTop, object: nil)
        pump(0.8)
        for i in 0..<120 {
            entries[entries.count - 1].text += " more \(i)"
            model.session.stage(row: row, entries: entries)
            pump(1.0 / 60)
        }
        pump(0.5)
        let atTop = try #require(place(window))
        #expect(atTop.fromTop < 200, "the view let go stays at the top: \(atTop)")
    }
}

/// Watches the main thread from a thread of its own: a timer on the main
/// run loop beats every 0.1 s. A beat late by more than 2 s is a stall,
/// kept with the phase the test set; one late by `limit` seconds is a hang:
/// the main thread is sampled (`sample`, into the temporary folder) and the
/// process ends, since a main thread stuck in layout never returns to the
/// test. What a person saw on 2027-01-01 as a spinning cursor for 60 s.
nonisolated final class MainWatchdog: @unchecked Sendable {
    private let lock = NSLock()
    private var beat = ProcessInfo.processInfo.systemUptime
    private var _phase = ""
    private var _stalls: [String] = []
    private var running = true
    private var timer: Timer?

    var phase: String {
        get { lock.withLock { _phase } }
        set { lock.withLock { _phase = newValue } }
    }

    var stalls: [String] { lock.withLock { _stalls } }

    @MainActor init(limit: Double) {
        let t = Timer(timeInterval: 0.1, repeats: true) { [weak self] _ in
            guard let self else { return }
            self.lock.withLock { self.beat = ProcessInfo.processInfo.systemUptime }
        }
        RunLoop.main.add(t, forMode: .common)
        timer = t
        Thread.detachNewThread { [self] in
            var stalled = false
            while lock.withLock({ running }) {
                Thread.sleep(forTimeInterval: 0.25)
                let (late, phase) = lock.withLock { (ProcessInfo.processInfo.systemUptime - beat, _phase) }
                if late > 2, !stalled {
                    stalled = true
                    lock.withLock { _stalls.append("\(phase) (\(Int(late)) s+)") }
                } else if late < 0.5 {
                    stalled = false
                }
                if late > limit {
                    let file = NSTemporaryDirectory() + "transcript-hang-\(getpid()).txt"
                    let p = Process()
                    p.executableURL = URL(fileURLWithPath: "/usr/bin/sample")
                    p.arguments = ["\(getpid())", "2", "-file", file]
                    try? p.run()
                    p.waitUntilExit()
                    FileHandle.standardError.write(Data("MainWatchdog: main thread stuck \(Int(late)) s in \(phase); sample: \(file)\n".utf8))
                    Issue.record("MainWatchdog: main thread stuck \(Int(late)) s in \(phase); sample: \(file)")
                    exit(86)
                }
            }
        }
    }

    @MainActor func stop() {
        timer?.invalidate()
        lock.withLock { running = false }
    }
}
