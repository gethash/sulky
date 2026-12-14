import Foundation
import Synchronization

/// One answer an agent offers for an approval (ACP's permission option).
/// Pick by `kind`, never by `optionId`: the ids differ per harness. Send
/// the id only to choose between two options of one kind (Approve Plan).
public struct ApprovalOption: Codable, Sendable, Equatable, Hashable {
    public var optionId: String
    public var name: String
    public var kind: String

    public init(optionId: String, name: String, kind: String) {
        self.optionId = optionId
        self.name = name
        self.kind = kind
    }
}

extension Approval {
    /// The options the agent offers. `Approval.options` carries them as
    /// JSON text (ACP's `PermissionOption` list), decoded once per text:
    /// views ask for them in every body pass.
    public var choices: [ApprovalOption] {
        guard !options.isEmpty else { return [] }
        if let known = Self.decoded.withLock({ $0[options] }) { return known }
        let list = (options.data(using: .utf8)).flatMap { try? JSONDecoder().decode([ApprovalOption].self, from: $0) } ?? []
        Self.decoded.withLock { memo in
            // Open approvals are few; the bound only stops a long run growing.
            if memo.count >= 256 { memo.removeAll() }
            memo[options] = list
        }
        return list
    }

    private static let decoded = Mutex<[String: [ApprovalOption]]>([:])

    public var isOpen: Bool { decision.isEmpty }
}

extension Workspace {
    /// "project/name", as the API addresses workspaces.
    public var ref: String { projectId + "/" + name }
}

extension BoardRow {
    public var ref: String { workspace.ref }
}

extension Session {
    /// Ended sessions keep their row; only active ones take prompts.
    public var isActive: Bool { endedAt == 0 }
}

extension Event {
    /// The data of `session.state_changed` and `session.summary`.
    public var stateSnapshot: StateSnapshot? { try? decodeData(as: StateSnapshot.self) }
    /// The data of `session.event` (one frame of a session, readable).
    public var sessionEvent: SessionEventData? { try? decodeData(as: SessionEventData.self) }
    /// The data of `notification` (topic `notify`).
    public var notification: Notification? { try? decodeData(as: Notification.self) }
}
