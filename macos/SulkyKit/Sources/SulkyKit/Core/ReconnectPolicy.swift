import Foundation

/// Backoff for reconnecting the SSH tunnel: 1, 2, 5, 10, 30 seconds, then
/// 30 seconds, each ±20 % so many sessions do not retry in lockstep. The
/// app drives it: `paused` while the network is unsatisfied, `failed` when
/// a dial ends, `connected`/`dropped` around a live connection, and
/// `reset` from the Reconnect button.
public struct ReconnectPolicy: Sendable {
    /// The backoff steps in seconds; after the last one it stays there.
    private static let steps: [Double] = [1, 2, 5, 10, 30]

    /// A connection that stayed up this long counts as established: a drop
    /// after that starts over from the first step.
    public static let stableAfter: Duration = .seconds(60)

    /// The injected randomness, 0..<1, scaled to a ±20 % factor.
    private let random: @Sendable () -> Double

    private var stepIndex = 0
    private var connectedAt: Date?

    /// Set by the app while the network is unsatisfied; pausing does not
    /// advance the steps.
    public var paused = false

    /// Set by `failed` when ssh says the person has to act first; no
    /// automatic retry until `reset`.
    public private(set) var needsPerson = false

    public init(random: @Sendable @escaping () -> Double = { Double.random(in: 0..<1) }) {
        self.random = random
    }

    /// The delay before the next attempt, and advances the step. nil while
    /// paused or while the person has to act first.
    public mutating func nextDelay() -> Duration? {
        guard !paused, !needsPerson else { return nil }
        let last = Self.steps.count - 1
        let step = Self.steps[min(stepIndex, last)]
        stepIndex = min(stepIndex + 1, last)
        let factor = 0.8 + 0.4 * random()
        return .milliseconds(Int((step * factor * 1000).rounded(.down)))
    }

    /// Records when a connection came up, for `dropped` to judge.
    public mutating func connected(at date: Date) {
        connectedAt = date
    }

    /// A connection went down. If it had been up long enough to count as
    /// established, the next attempt starts from the first step; otherwise
    /// the backoff keeps counting.
    public mutating func dropped(at date: Date) {
        if let connectedAt, date.timeIntervalSince(connectedAt) >= Self.seconds(Self.stableAfter) {
            stepIndex = 0
        }
        self.connectedAt = nil
    }

    /// A dial ended with this failure. Failures that need the person stop
    /// the automatic retries until `reset`.
    public mutating func failed(_ failure: SSHFailure) {
        if failure.needsPerson {
            needsPerson = true
        }
    }

    /// Back to the first step and ready to retry (the Reconnect button).
    public mutating func reset() {
        stepIndex = 0
        needsPerson = false
        connectedAt = nil
    }

    private static func seconds(_ d: Duration) -> Double {
        let c = d.components
        return Double(c.seconds) + Double(c.attoseconds) / 1e18
    }
}
