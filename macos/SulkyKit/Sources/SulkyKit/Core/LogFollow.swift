import Foundation

/// The lines of the log window (board 116): `system.log`'s answer, then
/// the lines its follow sends as `system.log.lines`. The daemon may send
/// the first notification before the answer that names the follow; those
/// lines are newer than the answer's, so they wait and go after them.
public struct LogFollowBuffer: Equatable, Sendable {
    /// The lines shown, oldest first, at most `cap`.
    public private(set) var lines: [String] = []
    /// Counts each time `lines` is replaced rather than appended to, so a
    /// view that appends knows when to draw everything again.
    public private(set) var generation = 0
    /// How many lines fell off the front since the last replacement.
    public private(set) var dropped = 0
    public let cap: Int
    private var early: [String] = []
    private var answered = false

    public init(cap: Int = 5000) {
        self.cap = max(1, cap)
    }

    /// A new `system.log` call goes out: notifications from here on wait
    /// for its answer.
    public mutating func asked() {
        answered = false
        early = []
    }

    /// The call's answer: its lines replace what was shown, the lines that
    /// came early follow.
    public mutating func answer(_ answerLines: [String]) {
        lines = answerLines + early
        early = []
        answered = true
        generation += 1
        dropped = 0
        trim()
    }

    /// A `system.log.lines` notification of the follow.
    public mutating func notified(_ new: [String]) {
        guard answered else {
            early += new
            return
        }
        lines += new
        trim()
    }

    private mutating func trim() {
        let over = lines.count - cap
        guard over > 0 else { return }
        lines.removeFirst(over)
        dropped += over
    }
}

/// Whether a daemon's `system.log` error means it writes no log file (it
/// was started without `--log`): the window says so instead of the raw
/// error.
public enum LogErrors {
    /// The message id the daemon sends with that error (internal/msg).
    public static let noLogFileID = "no_log_file"

    public static func noLogFile(_ error: RPCError) -> Bool {
        if let id = error.errorMessage?.id, !id.isEmpty { return id == noLogFileID }
        // A daemon older than the id says it only in words; this fallback
        // can go once those daemons are gone.
        return error.code == ErrorCode.app && error.message.contains("--log")
    }
}
