import Foundation

/// Whether “Compact” (the composer's button and Session › Compact Context)
/// is there, and whether it works now. Compacting sends the agent's own
/// `/compact`; it never queues, so it waits while a turn runs.
public enum CompactAvailability: Equatable, Sendable {
    /// The agent offers no `/compact`, or no session runs here.
    case hidden
    /// A turn runs: shown dimmed, with the reason in its tooltip.
    case waiting
    case enabled

    /// `offered`: the session's commands contain one named `compact`.
    /// `active`: the session runs here (not ended, not handed off).
    public static func of(offered: Bool, active: Bool, turnRunning: Bool) -> CompactAvailability {
        guard offered, active else { return .hidden }
        return turnRunning ? .waiting : .enabled
    }

    /// Whether the context readout (ring and numbers) shows: the harness
    /// reported a size, and the composer is not locked or ended.
    public static func showsContext(size: Int, active: Bool) -> Bool {
        size > 0 && active
    }
}
