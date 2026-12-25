import AppKit
import Darwin
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// A synthetic view/model workload, not a harness replay: staging parses
/// Markdown synchronously and assigns the snapshot fields unconditionally.
/// Compare following/let-go under that same workload, not with live-agent CPU.
@Suite(.serialized, .enabled(if: ProcessInfo.processInfo.environment["SULKY_TRANSCRIPT_PROFILE"] == "1"))
@MainActor struct TranscriptProfileTests {
    @Test(arguments: TranscriptProfileScenarios.selected)
    func profile(_ scenario: String) throws {
        let now = Date()
        let milliseconds = Int(now.timeIntervalSince1970 * 1000)
        var session = Fixtures.cartTax
        session.state = scenario == "idle" ? SessionState.awaitingInput : SessionState.running
        session.turnStartedAt = milliseconds - 60_000
        let row = Fixtures.row(Fixtures.shop, "cart-tax", session)
        let model = AppModel.staged(status: nil, inbox: [])
        var entries = TranscriptLayoutTests.turn(300)
        entries.append(Entry(seq: 301, ts: milliseconds, kind: "message", text: "Streaming"))
        let driver = TranscriptProfileDriver(model: model, row: row, entries: entries)
        model.session.stage(row: row, entries: entries)
        let controller = NSHostingController(rootView: TranscriptView().environment(model)
            .environment(\.displayAsleep, true).frame(width: 820, height: 640))
        controller.sizingOptions = []
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 820, height: 640),
                              styleMask: [.titled, .resizable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentViewController = controller
        window.setFrameOrigin(NSPoint(x: 80, y: 160))
        window.orderFrontRegardless()
        defer {
            driver.stop()
            for host in Self.activityHosts(window.contentView) { host.stop() }
            window.contentViewController = nil
            window.contentView = nil
            window.close()
        }
        RunLoop.main.run(until: Date().addingTimeInterval(2))
        let hosts = Self.activityHosts(window.contentView)
        if scenario == "letgo" { NotificationCenter.default.post(name: .transcriptTop, object: nil) }
        if scenario == "hidden" { window.orderOut(nil) }
        RunLoop.main.run(until: Date().addingTimeInterval(2))
        let baseSeconds = scenario == "idle" || scenario == "hidden" ? 60.0 : 30.0
        let requested = Double(ProcessInfo.processInfo.environment["SULKY_TRANSCRIPT_PROFILE_SECONDS"] ?? "") ?? baseSeconds
        let seconds = requested.isFinite ? min(600, max(1, requested)) : baseSeconds
        if scenario != "idle" { driver.start() }
        let framesBefore = hosts.map(\.renders)
        let start = Date()
        let cpu = ActivityHostTests.cpuSeconds()
        let resources = ActivityHostTests.resourceUse()
        print("TRANSCRIPT_PROFILE begin scenario=\(scenario) pid=\(getpid()) entries=300 interval=0.25 seconds=\(seconds) footprint=\(resources.footprint)")
        RunLoop.main.run(until: start.addingTimeInterval(seconds))
        driver.stop()
        let wall = Date().timeIntervalSince(start)
        let used = ActivityHostTests.cpuSeconds() - cpu
        let after = ActivityHostTests.resourceUse()
        let frames = zip(hosts, framesBefore).reduce(0) { $0 + $1.0.renders - $1.1 }
        print(String(format: "TRANSCRIPT_PROFILE end scenario=%@ wall=%.3f cpu_seconds=%.3f cpu_percent=%.2f", scenario, wall, used, 100 * used / wall))
        print("TRANSCRIPT_RESOURCES scenario=\(scenario) footprint=\(after.footprint) interrupt_wakeups=\(after.interrupts - resources.interrupts) idle_wakeups=\(after.idleWakeups - resources.idleWakeups) stage_updates=\(driver.updates) activity_frames=\(frames) activity_hosts=\(hosts.count)")
        if scenario == "idle" { #expect(hosts.isEmpty) }
        if scenario == "hidden" {
            #expect(!hosts.isEmpty, "The hidden workload must begin with a painted activity row")
            #expect(hosts.allSatisfy { !$0.isTicking })
            #expect(frames == 0)
        }
        if scenario == "follow" {
            #expect(Self.settled(window, following: true), "The streamed transcript settles at its end")
        }
        if scenario == "letgo" {
            #expect(Self.settled(window, following: false), "The transcript stays at the top after letting go")
        }
    }

    static func activityHosts(_ view: NSView?) -> [ActivityLineHost.Host] {
        guard let view else { return [] }
        return (view as? ActivityLineHost.Host).map { [$0] } ?? view.subviews.flatMap { activityHosts($0) }
    }

    static func settled(_ window: NSWindow, following: Bool) -> Bool {
        let deadline = AwakeDeadline(seconds: 5)
        while !deadline.passed {
            if let position = position(window),
               following ? position.toEnd < CGFloat(TranscriptFollow.endSlack) : position.fromTop < 200 { return true }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        return false
    }

    static func position(_ window: NSWindow) -> (toEnd: CGFloat, fromTop: CGFloat)? {
        func scrollers(_ view: NSView) -> [NSScrollView] {
            if let scroll = view as? NSScrollView { return [scroll] }
            return view.subviews.flatMap(scrollers)
        }
        guard let view = window.contentView,
              let scroll = scrollers(view).max(by: { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) }),
              let document = scroll.documentView else { return nil }
        let shown = scroll.contentView.documentVisibleRect
        return document.isFlipped ? (document.frame.height - shown.maxY, shown.minY)
            : (shown.minY, document.frame.height - shown.maxY)
    }
}

nonisolated private enum TranscriptProfileScenarios {
    static var selected: [String] {
        let all = ["follow", "letgo", "idle", "hidden"]
        if let one = ProcessInfo.processInfo.environment["SULKY_TRANSCRIPT_PROFILE_STATE"], all.contains(one) { return [one] }
        return all
    }
}

@MainActor private final class TranscriptProfileDriver {
    let model: AppModel
    let row: BoardRow
    var entries: [Entry]
    private var timer: Timer?
    private(set) var updates = 0

    init(model: AppModel, row: BoardRow, entries: [Entry]) {
        self.model = model
        self.row = row
        self.entries = entries
    }

    func start() {
        let timer = Timer(fire: Date().addingTimeInterval(0.25), interval: 0.25, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.advance() }
        }
        self.timer = timer
        RunLoop.main.add(timer, forMode: .common)
    }

    func stop() { timer?.invalidate(); timer = nil }

    private func advance() {
        updates += 1
        entries[entries.count - 1].text += updates % 9 == 0 ? "\n\n- item \(updates)\n" : " word \(updates)"
        entries[entries.count - 1].ts = Int(Date().timeIntervalSince1970 * 1000)
        if updates % 30 == 0 {
            let seq = entries[entries.count - 1].seq
            entries.append(Entry(seq: seq + 1, ts: entries[entries.count - 1].ts, kind: "tool_call",
                                 text: "npm test", toolCallId: "profile-\(seq)", toolKind: "execute", toolStatus: "in_progress"))
            entries.append(Entry(seq: seq + 2, ts: entries[entries.count - 1].ts, kind: "message", text: "More"))
        }
        model.session.stage(row: row, entries: entries)
    }
}
