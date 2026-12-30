import Foundation
import SulkyKit
import Testing

/// The tunnel reconnect backoff: the step delays with their jitter,
/// pausing, the stable-connection restart, and the failures that stop
/// retrying.
struct ReconnectPolicyTests {
    /// Seconds behind a Duration, for the jitter bounds.
    private func seconds(_ d: Duration) -> Double {
        let c = d.components
        return Double(c.seconds) + Double(c.attoseconds) / 1e18
    }

    /// With random() = 0.5 the factor is exactly 1: 1, 2, 5, 10, 30, 30 s.
    @Test func stepsWithHalfJitter() {
        var p = ReconnectPolicy(random: { 0.5 })
        #expect(p.nextDelay() == .seconds(1))
        #expect(p.nextDelay() == .seconds(2))
        #expect(p.nextDelay() == .seconds(5))
        #expect(p.nextDelay() == .seconds(10))
        #expect(p.nextDelay() == .seconds(30))
        #expect(p.nextDelay() == .seconds(30))
    }

    /// The jitter bounds: 0.8 s at random() = 0, just under 1.2 s at
    /// random() → 0.999.
    @Test func jitterBounds() {
        var low = ReconnectPolicy(random: { 0 })
        #expect(low.nextDelay() == .milliseconds(800))
        var high = ReconnectPolicy(random: { 0.999 })
        let d = high.nextDelay()!
        #expect(seconds(d) > 1.19 && seconds(d) < 1.2)
    }

    /// Pausing holds the first step: no delay, no advance.
    @Test func pausedDoesNotAdvance() {
        var p = ReconnectPolicy(random: { 0.5 })
        p.paused = true
        #expect(p.nextDelay() == nil)
        #expect(p.nextDelay() == nil)
        p.paused = false
        #expect(p.nextDelay() == .seconds(1))
    }

    /// A drop after a stable connection restarts at 1 s; a short drop keeps
    /// counting.
    @Test func droppedRestartsOnlyAfterStable() {
        let t = Date(timeIntervalSince1970: 1_000)
        var stable = ReconnectPolicy(random: { 0.5 })
        _ = stable.nextDelay()
        _ = stable.nextDelay()
        stable.connected(at: t)
        stable.dropped(at: t.addingTimeInterval(61))
        #expect(stable.nextDelay() == .seconds(1))

        var short = ReconnectPolicy(random: { 0.5 })
        _ = short.nextDelay()
        short.connected(at: t)
        short.dropped(at: t.addingTimeInterval(10))
        #expect(short.nextDelay() == .seconds(2))
    }

    /// A failure that needs the person stops the retries until reset.
    @Test func publicKeyDeniedStopsRetrying() {
        var p = ReconnectPolicy(random: { 0.5 })
        p.failed(.publicKeyDenied)
        #expect(p.needsPerson)
        #expect(p.nextDelay() == nil)
        p.reset()
        #expect(!p.needsPerson)
        #expect(p.nextDelay() == .seconds(1))
    }

    /// A transient failure keeps retrying.
    @Test func dnsKeepsRetrying() {
        var p = ReconnectPolicy(random: { 0.5 })
        p.failed(.dns)
        #expect(p.nextDelay() == .seconds(1))
        #expect(p.nextDelay() == .seconds(2))
    }
}
