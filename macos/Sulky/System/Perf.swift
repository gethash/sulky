import Foundation
import OSLog

/// Points of interest for Instruments (os_signpost, subsystem io.sulky):
/// where a click spends its time between the sidebar and the transcript.
/// With SULKY_TRACE=1 the intervals that do not run inside view bodies
/// also log "<name> <ms>ms" at debug level, for `log stream` without
/// Instruments (`--level debug`).
enum Perf {
    static let signposter = OSSignposter(subsystem: "io.sulky", category: .pointsOfInterest)
    static let logger = Logger(subsystem: "io.sulky", category: "perf")
    static let trace = ProcessInfo.processInfo.environment["SULKY_TRACE"] == "1"

    struct Span {
        let name: StaticString
        let state: OSSignpostIntervalState
        let start: ContinuousClock.Instant
        let log: Bool
    }

    /// Begins an interval; `log: false` for the ones inside view bodies,
    /// which run too often to log.
    static func begin(_ name: StaticString, log: Bool = true) -> Span {
        Span(name: name, state: signposter.beginInterval(name, id: signposter.makeSignpostID()), start: .now, log: log)
    }

    static func end(_ s: Span, _ detail: String = "") {
        signposter.endInterval(s.name, s.state, "\(detail, privacy: .public)")
        guard trace, s.log else { return }
        logger.debug("\(String(describing: s.name), privacy: .public) \(ms(since: s.start), format: .fixed(precision: 1), privacy: .public)ms \(detail, privacy: .public)")
    }

    static func event(_ name: StaticString, _ detail: String = "", log: Bool = true) {
        signposter.emitEvent(name, "\(detail, privacy: .public)")
        if trace, log { logger.debug("\(String(describing: name), privacy: .public) \(detail, privacy: .public)") }
    }

    // MARK: Selecting a workspace

    /// The open `select` interval: from the click on a sidebar row to the
    /// new session's transcript on screen.
    private static var selecting: (span: Span, ref: String)?
    /// The click's time, until the approvals and options that follow the
    /// transcript have loaded too (`select.settled`).
    private static var clicked: (start: ContinuousClock.Instant, ref: String)?

    static func beginSelect(_ ref: String) {
        if let s = selecting { end(s.span, "\(s.ref) superseded") }
        event("select.click", ref)
        selecting = (begin("select"), ref)
        clicked = (.now, ref)
    }

    /// Ends `select`: "shown" when the transcript arrived, "no session" for
    /// a workspace without one. A no-op without an open interval, so the
    /// feed's later snapshots (resync, reconnect) do not count.
    static func endSelect(_ how: String) {
        guard let s = selecting else { return }
        selecting = nil
        end(s.span, "\(s.ref) \(how)")
        if how != "shown" { clicked = nil }
    }

    static func selectSettled() {
        guard let c = clicked else { return }
        clicked = nil
        event("select.settled", "\(c.ref) \(String(format: "%.1f", ms(since: c.start)))ms")
    }

    private static func ms(since start: ContinuousClock.Instant) -> Double {
        let d = ContinuousClock.now - start
        return Double(d.components.seconds) * 1000 + Double(d.components.attoseconds) / 1e15
    }
}
