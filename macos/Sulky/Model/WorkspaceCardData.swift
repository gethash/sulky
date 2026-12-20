import Foundation
import Observation
import SulkyKit

/// The turns and agent time of a workspace, which the workspace card shows
/// beside its cost and which `status` does not carry: from `project.usage`
/// (all time), asked when the card opens and kept for a minute so a pointer
/// moving down the list asks once per project.
@Observable final class WorkspaceCardUsage {
    struct Total: Equatable {
        var turns: Int
        var seconds: Int
    }

    /// By workspace id.
    private(set) var totals: [String: Total] = [:]
    @ObservationIgnored private var asked: [String: Date] = [:]

    static let fresh: TimeInterval = 60

    /// Loads a project's totals unless they are fresh. Without a daemon, or
    /// when it refuses, the card shows no turns.
    @MainActor func load(project: String, app: AppModel, now: Date = Date()) {
        guard app.isOnline, !project.isEmpty else { return }
        if let at = asked[project], now.timeIntervalSince(at) < Self.fresh { return }
        asked[project] = now
        Task { [weak self] in
            guard let usage = try? await app.client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: project, since: 0)) else { return }
            guard let self else { return }
            for w in usage.byWorkspace { totals[w.workspaceId] = Total(turns: w.turns, seconds: w.turnSeconds) }
        }
    }

    /// Stages totals (tests, the gallery).
    func stage(_ t: [String: Total]) { totals = t }
}
