import Foundation
import OSLog
import SulkyKit

/// Notices a main thread that stops answering and writes to the system log
/// what the app did just before (`HangTrail`): macOS's own hang report
/// shows where the thread runs, not what set it off. Costs a ping a second
/// while the app runs; changes nothing the app does.
///
/// Read with `log show --predicate 'subsystem == "io.sulky" AND category == "hang"' --last 1h`.
nonisolated final class HangWatch: @unchecked Sendable {
    static let shared = HangWatch()
    static let logger = Logger(subsystem: "io.sulky", category: "hang")

    private let lock = NSLock()
    private var trail = HangTrail()
    private var watch = StallWatch()
    private var timer: DispatchSourceTimer?

    private static var now: Double { ProcessInfo.processInfo.systemUptime }

    /// Something that may explain a stall: a switch, a scroll asked for.
    func note(_ what: String) {
        let at = Self.now
        lock.withLock { trail.note(what, at: at) }
    }

    /// The transcript's scroll geometry as it changes.
    func geometry(content: Double, viewport: Double, offset: Double) {
        let at = Self.now
        lock.withLock { trail.geometry(content: content, viewport: viewport, offset: offset, at: at) }
    }

    /// Starts the pings; once per process, never in tests.
    func start() {
        lock.withLock {
            guard timer == nil else { return }
            let t = DispatchSource.makeTimerSource(queue: .global(qos: .utility))
            t.schedule(deadline: .now() + 1, repeating: 1, leeway: .milliseconds(250))
            t.setEventHandler { [weak self] in self?.tick() }
            timer = t
            t.resume()
        }
    }

    private func tick() {
        let now = Self.now
        let (change, report, send) = lock.withLock { () -> (StallWatch.Change?, String, Bool) in
            let c = watch.check(at: now)
            return (c, c == nil ? "" : trail.report(now: now), watch.ping(at: now))
        }
        if let change { Self.log(change, report) }
        guard send else { return }
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            let at = Self.now
            if let change = lock.withLock({ watch.answered(at: at) }) { Self.log(change, "") }
        }
    }

    private static func log(_ change: StallWatch.Change, _ report: String) {
        switch change {
        case .began(let late):
            logger.notice("main thread stalled \(late, format: .fixed(precision: 1), privacy: .public)s · \(report, privacy: .public)")
        case .still(let late):
            logger.notice("main thread still stalled \(late, format: .fixed(precision: 1), privacy: .public)s · \(report, privacy: .public)")
        case .ended(let after):
            logger.notice("main thread answered again after \(after, format: .fixed(precision: 1), privacy: .public)s")
        }
    }
}
