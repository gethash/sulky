// Generated from internal/api by `make api` (internal/api/contract). Do not edit.
// The sulky daemon API: JSON-RPC 2.0 as NDJSON over $SULKY_HOME/run/sulky.sock.

import Foundation

public enum SulkyAPI {
    /// api.Version: additions keep it, removals and changed meanings bump it.
    public static let version = 1
    /// api.MinDaemonVersion: the oldest daemon API this client works with.
    /// A daemon is compatible when its api is at least this and its api_min
    /// (its api when absent) at most `version` (APIRange.compatible).
    public static let minDaemonVersion = 1
}

/// Parameters of a method that takes none, or a result without content.
public struct Empty: Codable, Sendable, Equatable {
    public init() {}
}

/// JSON whose shape the contract leaves open (Event.data, raw frames).
public enum JSONValue: Codable, Sendable, Equatable, Hashable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let v = try? c.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? c.decode(Double.self) {
            self = .number(v)
        } else if let v = try? c.decode(String.self) {
            self = .string(v)
        } else if let v = try? c.decode([JSONValue].self) {
            self = .array(v)
        } else {
            self = .object(try c.decode([String: JSONValue].self))
        }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let v): try c.encode(v)
        case .number(let v): try c.encode(v)
        case .string(let v): try c.encode(v)
        case .array(let v): try c.encode(v)
        case .object(let v): try c.encode(v)
        }
    }
}

extension Event {
    /// Decodes data into the type EventType names for this event's type.
    public func decodeData<T: Decodable>(as type: T.Type) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONEncoder().encode(data))
    }
}

public struct AccountUsageResult: Codable, Sendable, Equatable {
    public var windows: [PlanWindow]
    public var accounts: [PlanAccountSummary]
    public var silent: [String]

    public init(windows: [PlanWindow] = [], accounts: [PlanAccountSummary] = [], silent: [String] = []) {
        self.windows = windows
        self.accounts = accounts
        self.silent = silent
    }

    enum CodingKeys: String, CodingKey {
        case windows
        case accounts
        case silent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        windows = try c.decodeIfPresent([PlanWindow].self, forKey: .windows) ?? []
        accounts = try c.decodeIfPresent([PlanAccountSummary].self, forKey: .accounts) ?? []
        silent = try c.decodeIfPresent([String].self, forKey: .silent) ?? []
    }
}

public struct ActivityLane: Codable, Sendable, Equatable {
    public var workspace: String
    public var workspaceId: String
    public var archived: Bool
    public var spans: [StateSpan]
    public var commits: [CommitInfo]

    public init(workspace: String = "", workspaceId: String = "", archived: Bool = false, spans: [StateSpan] = [], commits: [CommitInfo] = []) {
        self.workspace = workspace
        self.workspaceId = workspaceId
        self.archived = archived
        self.spans = spans
        self.commits = commits
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case workspaceId = "workspace_id"
        case archived
        case spans
        case commits
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
        spans = try c.decodeIfPresent([StateSpan].self, forKey: .spans) ?? []
        commits = try c.decodeIfPresent([CommitInfo].self, forKey: .commits) ?? []
    }
}

public struct AgentCommand: Codable, Sendable, Equatable {
    public var name: String
    public var description: String
    public var hint: String

    public init(name: String = "", description: String = "", hint: String = "") {
        self.name = name
        self.description = description
        self.hint = hint
    }

    enum CodingKeys: String, CodingKey {
        case name
        case description
        case hint
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        hint = try c.decodeIfPresent(String.self, forKey: .hint) ?? ""
    }
}

public struct Approval: Codable, Sendable, Equatable {
    public var id: String
    public var sessionId: String
    public var requestSeq: Int
    public var rpcId: String
    public var requestedAt: Int
    public var toolKind: String
    public var title: String
    public var detail: String
    public var mcp: String
    public var options: String
    public var decision: String
    public var optionId: String
    public var subagent: String
    public var decidedBy: String
    public var decidedAt: Int
    public var rule: Int?
    public var ruleHash: String
    public var question: Question?
    public var answer: String

    public init(id: String = "", sessionId: String = "", requestSeq: Int = 0, rpcId: String = "", requestedAt: Int = 0, toolKind: String = "", title: String = "", detail: String = "", mcp: String = "", options: String = "", decision: String = "", optionId: String = "", subagent: String = "", decidedBy: String = "", decidedAt: Int = 0, rule: Int? = nil, ruleHash: String = "", question: Question? = nil, answer: String = "") {
        self.id = id
        self.sessionId = sessionId
        self.requestSeq = requestSeq
        self.rpcId = rpcId
        self.requestedAt = requestedAt
        self.toolKind = toolKind
        self.title = title
        self.detail = detail
        self.mcp = mcp
        self.options = options
        self.decision = decision
        self.optionId = optionId
        self.subagent = subagent
        self.decidedBy = decidedBy
        self.decidedAt = decidedAt
        self.rule = rule
        self.ruleHash = ruleHash
        self.question = question
        self.answer = answer
    }

    enum CodingKeys: String, CodingKey {
        case id
        case sessionId = "session_id"
        case requestSeq = "request_seq"
        case rpcId = "rpc_id"
        case requestedAt = "requested_at"
        case toolKind = "tool_kind"
        case title
        case detail
        case mcp
        case options
        case decision
        case optionId = "option_id"
        case subagent
        case decidedBy = "decided_by"
        case decidedAt = "decided_at"
        case rule
        case ruleHash = "rule_hash"
        case question
        case answer
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        requestSeq = try c.decodeIfPresent(Int.self, forKey: .requestSeq) ?? 0
        rpcId = try c.decodeIfPresent(String.self, forKey: .rpcId) ?? ""
        requestedAt = try c.decodeIfPresent(Int.self, forKey: .requestedAt) ?? 0
        toolKind = try c.decodeIfPresent(String.self, forKey: .toolKind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        mcp = try c.decodeIfPresent(String.self, forKey: .mcp) ?? ""
        options = try c.decodeIfPresent(String.self, forKey: .options) ?? ""
        decision = try c.decodeIfPresent(String.self, forKey: .decision) ?? ""
        optionId = try c.decodeIfPresent(String.self, forKey: .optionId) ?? ""
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
        decidedBy = try c.decodeIfPresent(String.self, forKey: .decidedBy) ?? ""
        decidedAt = try c.decodeIfPresent(Int.self, forKey: .decidedAt) ?? 0
        rule = try c.decodeIfPresent(Int.self, forKey: .rule)
        ruleHash = try c.decodeIfPresent(String.self, forKey: .ruleHash) ?? ""
        question = try c.decodeIfPresent(Question.self, forKey: .question)
        answer = try c.decodeIfPresent(String.self, forKey: .answer) ?? ""
    }
}

public struct ApprovalAnswerParams: Codable, Sendable, Equatable {
    public var id: String
    public var action: String
    public var answers: [String: JSONValue]

    public init(id: String = "", action: String = "", answers: [String: JSONValue] = [:]) {
        self.id = id
        self.action = action
        self.answers = answers
    }

    enum CodingKeys: String, CodingKey {
        case id
        case action
        case answers
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        answers = try c.decodeIfPresent([String: JSONValue].self, forKey: .answers) ?? [:]
    }
}

public struct ApprovalDecideParams: Codable, Sendable, Equatable {
    public var id: String
    public var decision: String
    public var optionId: String
    public var confirm: Bool

    public init(id: String = "", decision: String = "", optionId: String = "", confirm: Bool = false) {
        self.id = id
        self.decision = decision
        self.optionId = optionId
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case id
        case decision
        case optionId = "option_id"
        case confirm
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        decision = try c.decodeIfPresent(String.self, forKey: .decision) ?? ""
        optionId = try c.decodeIfPresent(String.self, forKey: .optionId) ?? ""
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
    }
}

public struct ApprovalListParams: Codable, Sendable, Equatable {
    public var all: Bool
    public var session: String

    public init(all: Bool = false, session: String = "") {
        self.all = all
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case all
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        all = try c.decodeIfPresent(Bool.self, forKey: .all) ?? false
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct ArchiveCheck: Codable, Sendable, Equatable {
    public var repo: String
    public var ok: Bool
    public var kind: String
    public var reason: String
    public var midTurn: Bool
    public var message: Message?

    public init(repo: String = "", ok: Bool = false, kind: String = "", reason: String = "", midTurn: Bool = false, message: Message? = nil) {
        self.repo = repo
        self.ok = ok
        self.kind = kind
        self.reason = reason
        self.midTurn = midTurn
        self.message = message
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case ok
        case kind
        case reason
        case midTurn = "mid_turn"
        case message
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        midTurn = try c.decodeIfPresent(Bool.self, forKey: .midTurn) ?? false
        message = try c.decodeIfPresent(Message.self, forKey: .message)
    }
}

public struct Attachment: Codable, Sendable, Equatable {
    public var path: String
    public var data: Data
    public var mimeType: String
    public var name: String
    public var range: AttachmentRange?
    public var terminal: AttachmentTerminal?

    public init(path: String = "", data: Data = Data(), mimeType: String = "", name: String = "", range: AttachmentRange? = nil, terminal: AttachmentTerminal? = nil) {
        self.path = path
        self.data = data
        self.mimeType = mimeType
        self.name = name
        self.range = range
        self.terminal = terminal
    }

    enum CodingKeys: String, CodingKey {
        case path
        case data
        case mimeType = "mime_type"
        case name
        case range
        case terminal
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
        mimeType = try c.decodeIfPresent(String.self, forKey: .mimeType) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        range = try c.decodeIfPresent(AttachmentRange.self, forKey: .range)
        terminal = try c.decodeIfPresent(AttachmentTerminal.self, forKey: .terminal)
    }
}

public struct AttachmentRange: Codable, Sendable, Equatable {
    public var from: Int
    public var to: Int

    public init(from: Int = 0, to: Int = 0) {
        self.from = from
        self.to = to
    }

    enum CodingKeys: String, CodingKey {
        case from
        case to
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
    }
}

public struct AttachmentTerminal: Codable, Sendable, Equatable {
    public var id: String
    public var lines: Int

    public init(id: String = "", lines: Int = 0) {
        self.id = id
        self.lines = lines
    }

    enum CodingKeys: String, CodingKey {
        case id
        case lines
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        lines = try c.decodeIfPresent(Int.self, forKey: .lines) ?? 0
    }
}

public struct Attribution: Codable, Sendable, Equatable {
    public var session: String
    public var turn: Int
    public var seq: Int
    public var startSeq: Int
    public var workspace: String
    public var workspaceRef: String
    public var workspaceTitle: String
    public var sessionTitle: String
    public var harness: String
    public var model: String
    public var archived: Bool
    public var unknown: Bool

    public init(session: String = "", turn: Int = 0, seq: Int = 0, startSeq: Int = 0, workspace: String = "", workspaceRef: String = "", workspaceTitle: String = "", sessionTitle: String = "", harness: String = "", model: String = "", archived: Bool = false, unknown: Bool = false) {
        self.session = session
        self.turn = turn
        self.seq = seq
        self.startSeq = startSeq
        self.workspace = workspace
        self.workspaceRef = workspaceRef
        self.workspaceTitle = workspaceTitle
        self.sessionTitle = sessionTitle
        self.harness = harness
        self.model = model
        self.archived = archived
        self.unknown = unknown
    }

    enum CodingKeys: String, CodingKey {
        case session
        case turn
        case seq
        case startSeq = "start_seq"
        case workspace
        case workspaceRef = "workspace_ref"
        case workspaceTitle = "workspace_title"
        case sessionTitle = "session_title"
        case harness
        case model
        case archived
        case unknown
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        startSeq = try c.decodeIfPresent(Int.self, forKey: .startSeq) ?? 0
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        workspaceRef = try c.decodeIfPresent(String.self, forKey: .workspaceRef) ?? ""
        workspaceTitle = try c.decodeIfPresent(String.self, forKey: .workspaceTitle) ?? ""
        sessionTitle = try c.decodeIfPresent(String.self, forKey: .sessionTitle) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
        unknown = try c.decodeIfPresent(Bool.self, forKey: .unknown) ?? false
    }
}

public struct BoardRow: Codable, Sendable, Equatable {
    public var project: Project
    public var workspace: Workspace
    public var session: Session?
    public var approvals: [Approval]
    public var proposal: PRProposal?
    public var terminals: [TerminalInfo]
    public var gitCheckRevision: Int?
    public var approvalsOff: Bool

    public init(project: Project = Project(), workspace: Workspace = Workspace(), session: Session? = nil, approvals: [Approval] = [], proposal: PRProposal? = nil, terminals: [TerminalInfo] = [], gitCheckRevision: Int? = nil, approvalsOff: Bool = false) {
        self.project = project
        self.workspace = workspace
        self.session = session
        self.approvals = approvals
        self.proposal = proposal
        self.terminals = terminals
        self.gitCheckRevision = gitCheckRevision
        self.approvalsOff = approvalsOff
    }

    enum CodingKeys: String, CodingKey {
        case project
        case workspace
        case session
        case approvals
        case proposal
        case terminals
        case gitCheckRevision = "git_check_revision"
        case approvalsOff = "approvals_off"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(Project.self, forKey: .project) ?? Project()
        workspace = try c.decodeIfPresent(Workspace.self, forKey: .workspace) ?? Workspace()
        session = try c.decodeIfPresent(Session.self, forKey: .session)
        approvals = try c.decodeIfPresent([Approval].self, forKey: .approvals) ?? []
        proposal = try c.decodeIfPresent(PRProposal.self, forKey: .proposal)
        terminals = try c.decodeIfPresent([TerminalInfo].self, forKey: .terminals) ?? []
        gitCheckRevision = try c.decodeIfPresent(Int.self, forKey: .gitCheckRevision)
        approvalsOff = try c.decodeIfPresent(Bool.self, forKey: .approvalsOff) ?? false
    }
}

public struct Branch: Codable, Sendable, Equatable {
    public var name: String
    public var remote: String
    public var commit: String
    public var subject: String
    public var committedAt: Int
    public var `default`: Bool
    public var checkedOut: BranchHolder?

    public init(name: String = "", remote: String = "", commit: String = "", subject: String = "", committedAt: Int = 0, `default`: Bool = false, checkedOut: BranchHolder? = nil) {
        self.name = name
        self.remote = remote
        self.commit = commit
        self.subject = subject
        self.committedAt = committedAt
        self.`default` = `default`
        self.checkedOut = checkedOut
    }

    enum CodingKeys: String, CodingKey {
        case name
        case remote
        case commit
        case subject
        case committedAt = "committed_at"
        case `default`
        case checkedOut = "checked_out"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        remote = try c.decodeIfPresent(String.self, forKey: .remote) ?? ""
        commit = try c.decodeIfPresent(String.self, forKey: .commit) ?? ""
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        committedAt = try c.decodeIfPresent(Int.self, forKey: .committedAt) ?? 0
        `default` = try c.decodeIfPresent(Bool.self, forKey: .`default`) ?? false
        checkedOut = try c.decodeIfPresent(BranchHolder.self, forKey: .checkedOut)
    }
}

public struct BranchCommit: Codable, Sendable, Equatable {
    public var sha: String
    public var subject: String
    public var time: Int
    public var merge: Bool
    public var files: [FileStat]

    public init(sha: String = "", subject: String = "", time: Int = 0, merge: Bool = false, files: [FileStat] = []) {
        self.sha = sha
        self.subject = subject
        self.time = time
        self.merge = merge
        self.files = files
    }

    enum CodingKeys: String, CodingKey {
        case sha
        case subject
        case time
        case merge
        case files
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sha = try c.decodeIfPresent(String.self, forKey: .sha) ?? ""
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        time = try c.decodeIfPresent(Int.self, forKey: .time) ?? 0
        merge = try c.decodeIfPresent(Bool.self, forKey: .merge) ?? false
        files = try c.decodeIfPresent([FileStat].self, forKey: .files) ?? []
    }
}

public struct BranchHolder: Codable, Sendable, Equatable {
    public var workspaceId: String
    public var workspace: String
    public var title: String
    public var path: String
    public var main: Bool

    public init(workspaceId: String = "", workspace: String = "", title: String = "", path: String = "", main: Bool = false) {
        self.workspaceId = workspaceId
        self.workspace = workspace
        self.title = title
        self.path = path
        self.main = main
    }

    enum CodingKeys: String, CodingKey {
        case workspaceId = "workspace_id"
        case workspace
        case title
        case path
        case main
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        main = try c.decodeIfPresent(Bool.self, forKey: .main) ?? false
    }
}

public struct CancelParams: Codable, Sendable, Equatable {
    public var id: Int

    public init(id: Int = 0) {
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(Int.self, forKey: .id) ?? 0
    }
}

public struct CheckItem: Codable, Sendable, Equatable {
    public var id: String
    public var title: String
    public var status: String
    public var detail: String
    public var fix: String

    public init(id: String = "", title: String = "", status: String = "", detail: String = "", fix: String = "") {
        self.id = id
        self.title = title
        self.status = status
        self.detail = detail
        self.fix = fix
    }

    enum CodingKeys: String, CodingKey {
        case id
        case title
        case status
        case detail
        case fix
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        fix = try c.decodeIfPresent(String.self, forKey: .fix) ?? ""
    }
}

public struct CloneDone: Codable, Sendable, Equatable {
    public var cloneId: String
    public var dir: String
    public var project: String
    public var cancelled: Bool
    public var error: String

    public init(cloneId: String = "", dir: String = "", project: String = "", cancelled: Bool = false, error: String = "") {
        self.cloneId = cloneId
        self.dir = dir
        self.project = project
        self.cancelled = cancelled
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case cloneId = "clone_id"
        case dir
        case project
        case cancelled
        case error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cloneId = try c.decodeIfPresent(String.self, forKey: .cloneId) ?? ""
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        cancelled = try c.decodeIfPresent(Bool.self, forKey: .cancelled) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct CloneProgress: Codable, Sendable, Equatable {
    public var cloneId: String
    public var phase: String
    public var percent: Int
    public var detail: String

    public init(cloneId: String = "", phase: String = "", percent: Int = 0, detail: String = "") {
        self.cloneId = cloneId
        self.phase = phase
        self.percent = percent
        self.detail = detail
    }

    enum CodingKeys: String, CodingKey {
        case cloneId = "clone_id"
        case phase
        case percent
        case detail
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cloneId = try c.decodeIfPresent(String.self, forKey: .cloneId) ?? ""
        phase = try c.decodeIfPresent(String.self, forKey: .phase) ?? ""
        percent = try c.decodeIfPresent(Int.self, forKey: .percent) ?? 0
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }
}

public struct CommitInfo: Codable, Sendable, Equatable {
    public var repo: String
    public var sha: String
    public var subject: String
    public var time: Int

    public init(repo: String = "", sha: String = "", subject: String = "", time: Int = 0) {
        self.repo = repo
        self.sha = sha
        self.subject = subject
        self.time = time
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case sha
        case subject
        case time
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        sha = try c.decodeIfPresent(String.self, forKey: .sha) ?? ""
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        time = try c.decodeIfPresent(Int.self, forKey: .time) ?? 0
    }
}

public struct ConfigPathResult: Codable, Sendable, Equatable {
    public var configured: String
    public var effective: String

    public init(configured: String = "", effective: String = "") {
        self.configured = configured
        self.effective = effective
    }

    enum CodingKeys: String, CodingKey {
        case configured
        case effective
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        configured = try c.decodeIfPresent(String.self, forKey: .configured) ?? ""
        effective = try c.decodeIfPresent(String.self, forKey: .effective) ?? ""
    }
}

public struct ConfigSetPathParams: Codable, Sendable, Equatable {
    public var path: String

    public init(path: String = "") {
        self.path = path
    }

    enum CodingKeys: String, CodingKey {
        case path
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
    }
}

public struct Conflict: Codable, Sendable, Equatable {
    public var with: String
    public var repo: String
    public var files: [String]
    public var sameLines: [String]
    public var ranges: [String: [LineRange]]

    public init(with: String = "", repo: String = "", files: [String] = [], sameLines: [String] = [], ranges: [String: [LineRange]] = [:]) {
        self.with = with
        self.repo = repo
        self.files = files
        self.sameLines = sameLines
        self.ranges = ranges
    }

    enum CodingKeys: String, CodingKey {
        case with
        case repo
        case files
        case sameLines = "same_lines"
        case ranges
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        with = try c.decodeIfPresent(String.self, forKey: .with) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        files = try c.decodeIfPresent([String].self, forKey: .files) ?? []
        sameLines = try c.decodeIfPresent([String].self, forKey: .sameLines) ?? []
        ranges = try c.decodeIfPresent([String: [LineRange]].self, forKey: .ranges) ?? [:]
    }
}

public struct ConflictsResult: Codable, Sendable, Equatable {
    public var checkedAt: Int
    public var conflicts: [String: [Conflict]]

    public init(checkedAt: Int = 0, conflicts: [String: [Conflict]] = [:]) {
        self.checkedAt = checkedAt
        self.conflicts = conflicts
    }

    enum CodingKeys: String, CodingKey {
        case checkedAt = "checked_at"
        case conflicts
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        checkedAt = try c.decodeIfPresent(Int.self, forKey: .checkedAt) ?? 0
        conflicts = try c.decodeIfPresent([String: [Conflict]].self, forKey: .conflicts) ?? [:]
    }
}

public struct CredentialCheck: Codable, Sendable, Equatable {
    public var project: String
    public var repo: String
    public var remote: String
    public var state: String
    public var detail: String

    public init(project: String = "", repo: String = "", remote: String = "", state: String = "", detail: String = "") {
        self.project = project
        self.repo = repo
        self.remote = remote
        self.state = state
        self.detail = detail
    }

    enum CodingKeys: String, CodingKey {
        case project
        case repo
        case remote
        case state
        case detail
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        remote = try c.decodeIfPresent(String.self, forKey: .remote) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }
}

public struct DaemonConfig: Codable, Sendable, Equatable {
    public var path: String
    public var stalledAfter: String
    public var conflictCheck: String
    public var portRange: [Int]
    public var portBlock: Int
    public var keyStore: String
    public var cloneDir: String
    public var note: String
    public var configFile: String

    public init(path: String = "", stalledAfter: String = "", conflictCheck: String = "", portRange: [Int] = [], portBlock: Int = 0, keyStore: String = "", cloneDir: String = "", note: String = "", configFile: String = "") {
        self.path = path
        self.stalledAfter = stalledAfter
        self.conflictCheck = conflictCheck
        self.portRange = portRange
        self.portBlock = portBlock
        self.keyStore = keyStore
        self.cloneDir = cloneDir
        self.note = note
        self.configFile = configFile
    }

    enum CodingKeys: String, CodingKey {
        case path
        case stalledAfter = "stalled_after"
        case conflictCheck = "conflict_check"
        case portRange = "port_range"
        case portBlock = "port_block"
        case keyStore = "key_store"
        case cloneDir = "clone_dir"
        case note
        case configFile = "config_file"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        stalledAfter = try c.decodeIfPresent(String.self, forKey: .stalledAfter) ?? ""
        conflictCheck = try c.decodeIfPresent(String.self, forKey: .conflictCheck) ?? ""
        portRange = try c.decodeIfPresent([Int].self, forKey: .portRange) ?? []
        portBlock = try c.decodeIfPresent(Int.self, forKey: .portBlock) ?? 0
        keyStore = try c.decodeIfPresent(String.self, forKey: .keyStore) ?? ""
        cloneDir = try c.decodeIfPresent(String.self, forKey: .cloneDir) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        configFile = try c.decodeIfPresent(String.self, forKey: .configFile) ?? ""
    }
}

public struct DaemonPatch: Codable, Sendable, Equatable {
    public var stalledAfter: String?
    public var conflictCheck: String?
    public var portRange: [Int]?
    public var portBlock: Int?
    public var keyStore: String?
    public var cloneDir: String?

    public init(stalledAfter: String? = nil, conflictCheck: String? = nil, portRange: [Int]? = nil, portBlock: Int? = nil, keyStore: String? = nil, cloneDir: String? = nil) {
        self.stalledAfter = stalledAfter
        self.conflictCheck = conflictCheck
        self.portRange = portRange
        self.portBlock = portBlock
        self.keyStore = keyStore
        self.cloneDir = cloneDir
    }

    enum CodingKeys: String, CodingKey {
        case stalledAfter = "stalled_after"
        case conflictCheck = "conflict_check"
        case portRange = "port_range"
        case portBlock = "port_block"
        case keyStore = "key_store"
        case cloneDir = "clone_dir"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stalledAfter = try c.decodeIfPresent(String.self, forKey: .stalledAfter)
        conflictCheck = try c.decodeIfPresent(String.self, forKey: .conflictCheck)
        portRange = try c.decodeIfPresent([Int].self, forKey: .portRange)
        portBlock = try c.decodeIfPresent(Int.self, forKey: .portBlock)
        keyStore = try c.decodeIfPresent(String.self, forKey: .keyStore)
        cloneDir = try c.decodeIfPresent(String.self, forKey: .cloneDir)
    }
}

public struct DigestPR: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var number: Int
    public var url: String

    public init(workspace: String = "", repo: String = "", number: Int = 0, url: String = "") {
        self.workspace = workspace
        self.repo = repo
        self.number = number
        self.url = url
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case number
        case url
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        number = try c.decodeIfPresent(Int.self, forKey: .number) ?? 0
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
    }
}

public struct DigestParams: Codable, Sendable, Equatable {
    public var since: Int

    public init(since: Int = 0) {
        self.since = since
    }

    enum CodingKeys: String, CodingKey {
        case since
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
    }
}

public struct DigestResult: Codable, Sendable, Equatable {
    public var since: Int
    public var until: Int
    public var turns: Int
    public var policyAnswers: Int
    public var merged: [DigestPR]
    public var opened: [DigestPR]
    public var waiting: Int
    public var workspaces: [DigestWorkspace]

    public init(since: Int = 0, until: Int = 0, turns: Int = 0, policyAnswers: Int = 0, merged: [DigestPR] = [], opened: [DigestPR] = [], waiting: Int = 0, workspaces: [DigestWorkspace] = []) {
        self.since = since
        self.until = until
        self.turns = turns
        self.policyAnswers = policyAnswers
        self.merged = merged
        self.opened = opened
        self.waiting = waiting
        self.workspaces = workspaces
    }

    enum CodingKeys: String, CodingKey {
        case since
        case until
        case turns
        case policyAnswers = "policy_answers"
        case merged
        case opened
        case waiting
        case workspaces
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        until = try c.decodeIfPresent(Int.self, forKey: .until) ?? 0
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        policyAnswers = try c.decodeIfPresent(Int.self, forKey: .policyAnswers) ?? 0
        merged = try c.decodeIfPresent([DigestPR].self, forKey: .merged) ?? []
        opened = try c.decodeIfPresent([DigestPR].self, forKey: .opened) ?? []
        waiting = try c.decodeIfPresent(Int.self, forKey: .waiting) ?? 0
        workspaces = try c.decodeIfPresent([DigestWorkspace].self, forKey: .workspaces) ?? []
    }
}

public struct DigestWorkspace: Codable, Sendable, Equatable {
    public var workspace: String
    public var turns: Int
    public var files: Int
    public var policyAnswers: Int

    public init(workspace: String = "", turns: Int = 0, files: Int = 0, policyAnswers: Int = 0) {
        self.workspace = workspace
        self.turns = turns
        self.files = files
        self.policyAnswers = policyAnswers
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case turns
        case files
        case policyAnswers = "policy_answers"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        files = try c.decodeIfPresent(Int.self, forKey: .files) ?? 0
        policyAnswers = try c.decodeIfPresent(Int.self, forKey: .policyAnswers) ?? 0
    }
}

public struct EditorConfig: Codable, Sendable, Equatable {
    public var name: String
    public var command: String
    public var remote: String
    public var nameLabel: String
    public var resolved: EditorInfo?
    public var available: Bool
    public var found: [EditorInfo]
    public var known: [EditorInfo]

    public init(name: String = "", command: String = "", remote: String = "", nameLabel: String = "", resolved: EditorInfo? = nil, available: Bool = false, found: [EditorInfo] = [], known: [EditorInfo] = []) {
        self.name = name
        self.command = command
        self.remote = remote
        self.nameLabel = nameLabel
        self.resolved = resolved
        self.available = available
        self.found = found
        self.known = known
    }

    enum CodingKeys: String, CodingKey {
        case name
        case command
        case remote
        case nameLabel = "name_label"
        case resolved
        case available
        case found
        case known
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        remote = try c.decodeIfPresent(String.self, forKey: .remote) ?? ""
        nameLabel = try c.decodeIfPresent(String.self, forKey: .nameLabel) ?? ""
        resolved = try c.decodeIfPresent(EditorInfo.self, forKey: .resolved)
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        found = try c.decodeIfPresent([EditorInfo].self, forKey: .found) ?? []
        known = try c.decodeIfPresent([EditorInfo].self, forKey: .known) ?? []
    }
}

public struct EditorInfo: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var path: String
    public var remote: Bool

    public init(id: String = "", name: String = "", path: String = "", remote: Bool = false) {
        self.id = id
        self.name = name
        self.path = path
        self.remote = remote
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case path
        case remote
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        remote = try c.decodeIfPresent(Bool.self, forKey: .remote) ?? false
    }
}

public struct EditorPatch: Codable, Sendable, Equatable {
    public var name: String?
    public var command: String?
    public var remote: String?

    public init(name: String? = nil, command: String? = nil, remote: String? = nil) {
        self.name = name
        self.command = command
        self.remote = remote
    }

    enum CodingKeys: String, CodingKey {
        case name
        case command
        case remote
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name)
        command = try c.decodeIfPresent(String.self, forKey: .command)
        remote = try c.decodeIfPresent(String.self, forKey: .remote)
    }
}

public struct Entry: Codable, Sendable, Equatable {
    public var seq: Int
    public var ts: Int
    public var kind: String
    public var text: String
    public var toolCallId: String
    public var parent: String
    public var subagent: String
    public var spawns: String
    public var agentStatus: String
    public var toolKind: String
    public var attachments: [String]
    public var from: EntryFrom?
    public var files: [Location]
    public var toolStatus: String
    public var output: String
    public var outputCut: Int
    public var hasOutput: Bool
    public var command: String
    public var cwd: String
    public var exitCode: Int?
    public var startedTs: Int
    public var endedTs: Int
    public var sulky: SulkyCall?
    public var mcp: String
    public var ask: EntryAsk?
    public var warning: Bool
    public var approval: String
    public var decidedBy: String
    public var rule: String

    public init(seq: Int = 0, ts: Int = 0, kind: String = "", text: String = "", toolCallId: String = "", parent: String = "", subagent: String = "", spawns: String = "", agentStatus: String = "", toolKind: String = "", attachments: [String] = [], from: EntryFrom? = nil, files: [Location] = [], toolStatus: String = "", output: String = "", outputCut: Int = 0, hasOutput: Bool = false, command: String = "", cwd: String = "", exitCode: Int? = nil, startedTs: Int = 0, endedTs: Int = 0, sulky: SulkyCall? = nil, mcp: String = "", ask: EntryAsk? = nil, warning: Bool = false, approval: String = "", decidedBy: String = "", rule: String = "") {
        self.seq = seq
        self.ts = ts
        self.kind = kind
        self.text = text
        self.toolCallId = toolCallId
        self.parent = parent
        self.subagent = subagent
        self.spawns = spawns
        self.agentStatus = agentStatus
        self.toolKind = toolKind
        self.attachments = attachments
        self.from = from
        self.files = files
        self.toolStatus = toolStatus
        self.output = output
        self.outputCut = outputCut
        self.hasOutput = hasOutput
        self.command = command
        self.cwd = cwd
        self.exitCode = exitCode
        self.startedTs = startedTs
        self.endedTs = endedTs
        self.sulky = sulky
        self.mcp = mcp
        self.ask = ask
        self.warning = warning
        self.approval = approval
        self.decidedBy = decidedBy
        self.rule = rule
    }

    enum CodingKeys: String, CodingKey {
        case seq
        case ts
        case kind
        case text
        case toolCallId = "tool_call_id"
        case parent
        case subagent
        case spawns
        case agentStatus = "agent_status"
        case toolKind = "tool_kind"
        case attachments
        case from
        case files
        case toolStatus = "tool_status"
        case output
        case outputCut = "output_cut"
        case hasOutput = "has_output"
        case command
        case cwd
        case exitCode = "exit_code"
        case startedTs = "started_ts"
        case endedTs = "ended_ts"
        case sulky
        case mcp
        case ask
        case warning
        case approval
        case decidedBy = "decided_by"
        case rule
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        toolCallId = try c.decodeIfPresent(String.self, forKey: .toolCallId) ?? ""
        parent = try c.decodeIfPresent(String.self, forKey: .parent) ?? ""
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
        spawns = try c.decodeIfPresent(String.self, forKey: .spawns) ?? ""
        agentStatus = try c.decodeIfPresent(String.self, forKey: .agentStatus) ?? ""
        toolKind = try c.decodeIfPresent(String.self, forKey: .toolKind) ?? ""
        attachments = try c.decodeIfPresent([String].self, forKey: .attachments) ?? []
        from = try c.decodeIfPresent(EntryFrom.self, forKey: .from)
        files = try c.decodeIfPresent([Location].self, forKey: .files) ?? []
        toolStatus = try c.decodeIfPresent(String.self, forKey: .toolStatus) ?? ""
        output = try c.decodeIfPresent(String.self, forKey: .output) ?? ""
        outputCut = try c.decodeIfPresent(Int.self, forKey: .outputCut) ?? 0
        hasOutput = try c.decodeIfPresent(Bool.self, forKey: .hasOutput) ?? false
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode)
        startedTs = try c.decodeIfPresent(Int.self, forKey: .startedTs) ?? 0
        endedTs = try c.decodeIfPresent(Int.self, forKey: .endedTs) ?? 0
        sulky = try c.decodeIfPresent(SulkyCall.self, forKey: .sulky)
        mcp = try c.decodeIfPresent(String.self, forKey: .mcp) ?? ""
        ask = try c.decodeIfPresent(EntryAsk.self, forKey: .ask)
        warning = try c.decodeIfPresent(Bool.self, forKey: .warning) ?? false
        approval = try c.decodeIfPresent(String.self, forKey: .approval) ?? ""
        decidedBy = try c.decodeIfPresent(String.self, forKey: .decidedBy) ?? ""
        rule = try c.decodeIfPresent(String.self, forKey: .rule) ?? ""
    }
}

public struct EntryAsk: Codable, Sendable, Equatable {
    public var from: String
    public var server: String
    public var kind: String
    public var host: String

    public init(from: String = "", server: String = "", kind: String = "", host: String = "") {
        self.from = from
        self.server = server
        self.kind = kind
        self.host = host
    }

    enum CodingKeys: String, CodingKey {
        case from
        case server
        case kind
        case host
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
        server = try c.decodeIfPresent(String.self, forKey: .server) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
    }
}

public struct EntryFrom: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var title: String

    public init(session: String = "", workspace: String = "", title: String = "") {
        self.session = session
        self.workspace = workspace
        self.title = title
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case title
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
    }
}

public struct Event: Codable, Sendable, Equatable {
    public var rev: Int
    public var type: String
    public var projectId: String
    public var workspaceId: String
    public var sessionId: String
    public var data: JSONValue

    public init(rev: Int = 0, type: String = "", projectId: String = "", workspaceId: String = "", sessionId: String = "", data: JSONValue = .null) {
        self.rev = rev
        self.type = type
        self.projectId = projectId
        self.workspaceId = workspaceId
        self.sessionId = sessionId
        self.data = data
    }

    enum CodingKeys: String, CodingKey {
        case rev
        case type
        case projectId = "project_id"
        case workspaceId = "workspace_id"
        case sessionId = "session_id"
        case data
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        projectId = try c.decodeIfPresent(String.self, forKey: .projectId) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        data = try c.decodeIfPresent(JSONValue.self, forKey: .data) ?? .null
    }
}

public struct EventRow: Codable, Sendable, Equatable {
    public var sessionId: String
    public var seq: Int
    public var ts: Int
    public var direction: String
    public var method: String
    public var kind: String
    public var summary: String

    public init(sessionId: String = "", seq: Int = 0, ts: Int = 0, direction: String = "", method: String = "", kind: String = "", summary: String = "") {
        self.sessionId = sessionId
        self.seq = seq
        self.ts = ts
        self.direction = direction
        self.method = method
        self.kind = kind
        self.summary = summary
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case seq
        case ts
        case direction
        case method
        case kind
        case summary
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        direction = try c.decodeIfPresent(String.self, forKey: .direction) ?? ""
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
    }
}

public struct FSDir: Codable, Sendable, Equatable {
    public var name: String
    public var path: String
    public var git: Bool
    public var branch: String
    public var detached: Bool

    public init(name: String = "", path: String = "", git: Bool = false, branch: String = "", detached: Bool = false) {
        self.name = name
        self.path = path
        self.git = git
        self.branch = branch
        self.detached = detached
    }

    enum CodingKeys: String, CodingKey {
        case name
        case path
        case git
        case branch
        case detached
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        git = try c.decodeIfPresent(Bool.self, forKey: .git) ?? false
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        detached = try c.decodeIfPresent(Bool.self, forKey: .detached) ?? false
    }
}

public struct FSDirsParams: Codable, Sendable, Equatable {
    public var path: String
    public var hidden: Bool

    public init(path: String = "", hidden: Bool = false) {
        self.path = path
        self.hidden = hidden
    }

    enum CodingKeys: String, CodingKey {
        case path
        case hidden
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        hidden = try c.decodeIfPresent(Bool.self, forKey: .hidden) ?? false
    }
}

public struct FSDirsResult: Codable, Sendable, Equatable {
    public var dir: String
    public var prefix: String
    public var dirs: [FSDir]
    public var truncated: Bool

    public init(dir: String = "", prefix: String = "", dirs: [FSDir] = [], truncated: Bool = false) {
        self.dir = dir
        self.prefix = prefix
        self.dirs = dirs
        self.truncated = truncated
    }

    enum CodingKeys: String, CodingKey {
        case dir
        case prefix
        case dirs
        case truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        prefix = try c.decodeIfPresent(String.self, forKey: .prefix) ?? ""
        dirs = try c.decodeIfPresent([FSDir].self, forKey: .dirs) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
}

public struct FileContent: Codable, Sendable, Equatable {
    public var repo: String
    public var path: String
    public var size: Int
    public var text: String
    public var truncated: Bool
    public var binary: Bool
    public var link: String
    public var turns: [LineTurns]

    public init(repo: String = "", path: String = "", size: Int = 0, text: String = "", truncated: Bool = false, binary: Bool = false, link: String = "", turns: [LineTurns] = []) {
        self.repo = repo
        self.path = path
        self.size = size
        self.text = text
        self.truncated = truncated
        self.binary = binary
        self.link = link
        self.turns = turns
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case path
        case size
        case text
        case truncated
        case binary
        case link
        case turns
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        link = try c.decodeIfPresent(String.self, forKey: .link) ?? ""
        turns = try c.decodeIfPresent([LineTurns].self, forKey: .turns) ?? []
    }
}

public struct FileEntry: Codable, Sendable, Equatable {
    public var name: String
    public var path: String
    public var dir: Bool
    public var size: Int
    public var status: String
    public var ignored: Bool
    public var count: Int
    public var repo: String
    public var score: Int
    public var why: String
    public var added: Int
    public var deleted: Int
    public var read: Bool
    public var readTurn: Int
    public var stale: Bool
    public var changedAt: Int
    public var changedBy: FileWriter?

    public init(name: String = "", path: String = "", dir: Bool = false, size: Int = 0, status: String = "", ignored: Bool = false, count: Int = 0, repo: String = "", score: Int = 0, why: String = "", added: Int = 0, deleted: Int = 0, read: Bool = false, readTurn: Int = 0, stale: Bool = false, changedAt: Int = 0, changedBy: FileWriter? = nil) {
        self.name = name
        self.path = path
        self.dir = dir
        self.size = size
        self.status = status
        self.ignored = ignored
        self.count = count
        self.repo = repo
        self.score = score
        self.why = why
        self.added = added
        self.deleted = deleted
        self.read = read
        self.readTurn = readTurn
        self.stale = stale
        self.changedAt = changedAt
        self.changedBy = changedBy
    }

    enum CodingKeys: String, CodingKey {
        case name
        case path
        case dir
        case size
        case status
        case ignored
        case count
        case repo
        case score
        case why
        case added
        case deleted
        case read
        case readTurn = "read_turn"
        case stale
        case changedAt = "changed_at"
        case changedBy = "changed_by"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        dir = try c.decodeIfPresent(Bool.self, forKey: .dir) ?? false
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        ignored = try c.decodeIfPresent(Bool.self, forKey: .ignored) ?? false
        count = try c.decodeIfPresent(Int.self, forKey: .count) ?? 0
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        score = try c.decodeIfPresent(Int.self, forKey: .score) ?? 0
        why = try c.decodeIfPresent(String.self, forKey: .why) ?? ""
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        deleted = try c.decodeIfPresent(Int.self, forKey: .deleted) ?? 0
        read = try c.decodeIfPresent(Bool.self, forKey: .read) ?? false
        readTurn = try c.decodeIfPresent(Int.self, forKey: .readTurn) ?? 0
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale) ?? false
        changedAt = try c.decodeIfPresent(Int.self, forKey: .changedAt) ?? 0
        changedBy = try c.decodeIfPresent(FileWriter.self, forKey: .changedBy)
    }
}

public struct FileHistory: Codable, Sendable, Equatable {
    public var repo: String
    public var path: String
    public var entries: [FileHistoryEntry]
    public var nextCursor: String
    public var error: String
    public var note: String
    public var commitUrl: String

    public init(repo: String = "", path: String = "", entries: [FileHistoryEntry] = [], nextCursor: String = "", error: String = "", note: String = "", commitUrl: String = "") {
        self.repo = repo
        self.path = path
        self.entries = entries
        self.nextCursor = nextCursor
        self.error = error
        self.note = note
        self.commitUrl = commitUrl
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case path
        case entries
        case nextCursor = "next_cursor"
        case error
        case note
        case commitUrl = "commit_url"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        entries = try c.decodeIfPresent([FileHistoryEntry].self, forKey: .entries) ?? []
        nextCursor = try c.decodeIfPresent(String.self, forKey: .nextCursor) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        commitUrl = try c.decodeIfPresent(String.self, forKey: .commitUrl) ?? ""
    }
}

public struct FileHistoryEntry: Codable, Sendable, Equatable {
    public var kind: String
    public var time: Int
    public var path: String
    public var sha: String
    public var subject: String
    public var body: String
    public var author: String
    public var status: String
    public var oldPath: String
    public var attribution: Attribution?

    public init(kind: String = "", time: Int = 0, path: String = "", sha: String = "", subject: String = "", body: String = "", author: String = "", status: String = "", oldPath: String = "", attribution: Attribution? = nil) {
        self.kind = kind
        self.time = time
        self.path = path
        self.sha = sha
        self.subject = subject
        self.body = body
        self.author = author
        self.status = status
        self.oldPath = oldPath
        self.attribution = attribution
    }

    enum CodingKeys: String, CodingKey {
        case kind
        case time
        case path
        case sha
        case subject
        case body
        case author
        case status
        case oldPath = "old_path"
        case attribution
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        time = try c.decodeIfPresent(Int.self, forKey: .time) ?? 0
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        sha = try c.decodeIfPresent(String.self, forKey: .sha) ?? ""
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        author = try c.decodeIfPresent(String.self, forKey: .author) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        oldPath = try c.decodeIfPresent(String.self, forKey: .oldPath) ?? ""
        attribution = try c.decodeIfPresent(Attribution.self, forKey: .attribution)
    }
}

public struct FileList: Codable, Sendable, Equatable {
    public var repo: String
    public var dir: String
    public var entries: [FileEntry]
    public var truncated: Bool

    public init(repo: String = "", dir: String = "", entries: [FileEntry] = [], truncated: Bool = false) {
        self.repo = repo
        self.dir = dir
        self.entries = entries
        self.truncated = truncated
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case dir
        case entries
        case truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        entries = try c.decodeIfPresent([FileEntry].self, forKey: .entries) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
}

public struct FileReadInfo: Codable, Sendable, Equatable {
    public var path: String
    public var repo: String
    public var rel: String
    public var kind: String
    public var seq: Int
    public var ts: Int
    public var turn: Int
    public var hash: String
    public var size: Int
    public var mtime: Int
    public var subagent: String
    public var stale: Bool
    public var changedAt: Int
    public var changedBy: FileWriter?

    public init(path: String = "", repo: String = "", rel: String = "", kind: String = "", seq: Int = 0, ts: Int = 0, turn: Int = 0, hash: String = "", size: Int = 0, mtime: Int = 0, subagent: String = "", stale: Bool = false, changedAt: Int = 0, changedBy: FileWriter? = nil) {
        self.path = path
        self.repo = repo
        self.rel = rel
        self.kind = kind
        self.seq = seq
        self.ts = ts
        self.turn = turn
        self.hash = hash
        self.size = size
        self.mtime = mtime
        self.subagent = subagent
        self.stale = stale
        self.changedAt = changedAt
        self.changedBy = changedBy
    }

    enum CodingKeys: String, CodingKey {
        case path
        case repo
        case rel
        case kind
        case seq
        case ts
        case turn
        case hash
        case size
        case mtime
        case subagent
        case stale
        case changedAt = "changed_at"
        case changedBy = "changed_by"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        rel = try c.decodeIfPresent(String.self, forKey: .rel) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        hash = try c.decodeIfPresent(String.self, forKey: .hash) ?? ""
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        mtime = try c.decodeIfPresent(Int.self, forKey: .mtime) ?? 0
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale) ?? false
        changedAt = try c.decodeIfPresent(Int.self, forKey: .changedAt) ?? 0
        changedBy = try c.decodeIfPresent(FileWriter.self, forKey: .changedBy)
    }
}

public struct FileStat: Codable, Sendable, Equatable {
    public var path: String
    public var added: Int
    public var deleted: Int
    public var binary: Bool
    public var status: String
    public var oldPath: String
    public var uncommitted: Bool

    public init(path: String = "", added: Int = 0, deleted: Int = 0, binary: Bool = false, status: String = "", oldPath: String = "", uncommitted: Bool = false) {
        self.path = path
        self.added = added
        self.deleted = deleted
        self.binary = binary
        self.status = status
        self.oldPath = oldPath
        self.uncommitted = uncommitted
    }

    enum CodingKeys: String, CodingKey {
        case path
        case added
        case deleted
        case binary
        case status
        case oldPath = "old_path"
        case uncommitted
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        deleted = try c.decodeIfPresent(Int.self, forKey: .deleted) ?? 0
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        oldPath = try c.decodeIfPresent(String.self, forKey: .oldPath) ?? ""
        uncommitted = try c.decodeIfPresent(Bool.self, forKey: .uncommitted) ?? false
    }
}

public struct FileWriter: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var harness: String
    public var subagent: String

    public init(session: String = "", workspace: String = "", harness: String = "", subagent: String = "") {
        self.session = session
        self.workspace = workspace
        self.harness = harness
        self.subagent = subagent
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case harness
        case subagent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
    }
}

public struct ForgeAccount: Codable, Sendable, Equatable {
    public var forge: String
    public var host: String
    public var apiUrl: String
    public var hosts: [String]
    public var tokenSource: String
    public var user: String
    public var error: String
    public var checkedAt: Int

    public init(forge: String = "", host: String = "", apiUrl: String = "", hosts: [String] = [], tokenSource: String = "", user: String = "", error: String = "", checkedAt: Int = 0) {
        self.forge = forge
        self.host = host
        self.apiUrl = apiUrl
        self.hosts = hosts
        self.tokenSource = tokenSource
        self.user = user
        self.error = error
        self.checkedAt = checkedAt
    }

    enum CodingKeys: String, CodingKey {
        case forge
        case host
        case apiUrl = "api_url"
        case hosts
        case tokenSource = "token_source"
        case user
        case error
        case checkedAt = "checked_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        forge = try c.decodeIfPresent(String.self, forKey: .forge) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        apiUrl = try c.decodeIfPresent(String.self, forKey: .apiUrl) ?? ""
        hosts = try c.decodeIfPresent([String].self, forKey: .hosts) ?? []
        tokenSource = try c.decodeIfPresent(String.self, forKey: .tokenSource) ?? ""
        user = try c.decodeIfPresent(String.self, forKey: .user) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        checkedAt = try c.decodeIfPresent(Int.self, forKey: .checkedAt) ?? 0
    }
}

public struct ForgeStatusParams: Codable, Sendable, Equatable {
    public var project: String

    public init(project: String = "") {
        self.project = project
    }

    enum CodingKeys: String, CodingKey {
        case project
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
    }
}

public struct ForgeStatusResult: Codable, Sendable, Equatable {
    public var name: String
    public var apiUrl: String
    public var hosts: [String]
    public var tokenSource: String
    public var user: String
    public var error: String
    public var forges: [ForgeAccount]

    public init(name: String = "", apiUrl: String = "", hosts: [String] = [], tokenSource: String = "", user: String = "", error: String = "", forges: [ForgeAccount] = []) {
        self.name = name
        self.apiUrl = apiUrl
        self.hosts = hosts
        self.tokenSource = tokenSource
        self.user = user
        self.error = error
        self.forges = forges
    }

    enum CodingKeys: String, CodingKey {
        case name
        case apiUrl = "api_url"
        case hosts
        case tokenSource = "token_source"
        case user
        case error
        case forges
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        apiUrl = try c.decodeIfPresent(String.self, forKey: .apiUrl) ?? ""
        hosts = try c.decodeIfPresent([String].self, forKey: .hosts) ?? []
        tokenSource = try c.decodeIfPresent(String.self, forKey: .tokenSource) ?? ""
        user = try c.decodeIfPresent(String.self, forKey: .user) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        forges = try c.decodeIfPresent([ForgeAccount].self, forKey: .forges) ?? []
    }
}

public struct ForgeTokenParams: Codable, Sendable, Equatable {
    public var forge: String
    public var host: String
    public var token: String

    public init(forge: String = "", host: String = "", token: String = "") {
        self.forge = forge
        self.host = host
        self.token = token
    }

    enum CodingKeys: String, CodingKey {
        case forge
        case host
        case token
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        forge = try c.decodeIfPresent(String.self, forKey: .forge) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        token = try c.decodeIfPresent(String.self, forKey: .token) ?? ""
    }
}

public struct GraphEdge: Codable, Sendable, Equatable {
    public var from: Int
    public var to: Int
    public var kind: String

    public init(from: Int = 0, to: Int = 0, kind: String = "") {
        self.from = from
        self.to = to
        self.kind = kind
    }

    enum CodingKeys: String, CodingKey {
        case from
        case to
        case kind
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
    }
}

public struct GraphRow: Codable, Sendable, Equatable {
    public var lane: Int
    public var lanes: Int
    public var edges: [GraphEdge]

    public init(lane: Int = 0, lanes: Int = 0, edges: [GraphEdge] = []) {
        self.lane = lane
        self.lanes = lanes
        self.edges = edges
    }

    enum CodingKeys: String, CodingKey {
        case lane
        case lanes
        case edges
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        lane = try c.decodeIfPresent(Int.self, forKey: .lane) ?? 0
        lanes = try c.decodeIfPresent(Int.self, forKey: .lanes) ?? 0
        edges = try c.decodeIfPresent([GraphEdge].self, forKey: .edges) ?? []
    }
}

public struct GrepHit: Codable, Sendable, Equatable {
    public var repo: String
    public var path: String
    public var line: Int
    public var column: Int
    public var text: String

    public init(repo: String = "", path: String = "", line: Int = 0, column: Int = 0, text: String = "") {
        self.repo = repo
        self.path = path
        self.line = line
        self.column = column
        self.text = text
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case path
        case line
        case column
        case text
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        column = try c.decodeIfPresent(Int.self, forKey: .column) ?? 0
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
    }
}

public struct HandoffResult: Codable, Sendable, Equatable {
    public var session: Session
    public var resumeHint: String
    public var note: String

    public init(session: Session = Session(), resumeHint: String = "", note: String = "") {
        self.session = session
        self.resumeHint = resumeHint
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case session
        case resumeHint = "resume_hint"
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        resumeHint = try c.decodeIfPresent(String.self, forKey: .resumeHint) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct HarnessInfo: Codable, Sendable, Equatable {
    public var name: String
    public var command: [String]
    public var auth: String
    public var keyEnv: String
    public var keyStored: Bool
    public var ask: String
    public var askSkipsMcp: Bool
    public var skipEndsTurn: Bool
    public var installed: Bool
    public var path: String
    public var version: String
    public var error: String
    public var login: String
    public var loginChecked: Bool
    public var loginCommand: [String]
    public var loginProvider: String
    public var cliVersion: String
    public var keyInEnv: Bool
    public var options: [SessionOption]

    public init(name: String = "", command: [String] = [], auth: String = "", keyEnv: String = "", keyStored: Bool = false, ask: String = "", askSkipsMcp: Bool = false, skipEndsTurn: Bool = false, installed: Bool = false, path: String = "", version: String = "", error: String = "", login: String = "", loginChecked: Bool = false, loginCommand: [String] = [], loginProvider: String = "", cliVersion: String = "", keyInEnv: Bool = false, options: [SessionOption] = []) {
        self.name = name
        self.command = command
        self.auth = auth
        self.keyEnv = keyEnv
        self.keyStored = keyStored
        self.ask = ask
        self.askSkipsMcp = askSkipsMcp
        self.skipEndsTurn = skipEndsTurn
        self.installed = installed
        self.path = path
        self.version = version
        self.error = error
        self.login = login
        self.loginChecked = loginChecked
        self.loginCommand = loginCommand
        self.loginProvider = loginProvider
        self.cliVersion = cliVersion
        self.keyInEnv = keyInEnv
        self.options = options
    }

    enum CodingKeys: String, CodingKey {
        case name
        case command
        case auth
        case keyEnv = "key_env"
        case keyStored = "key_stored"
        case ask
        case askSkipsMcp = "ask_skips_mcp"
        case skipEndsTurn = "skip_ends_turn"
        case installed
        case path
        case version
        case error
        case login
        case loginChecked = "login_checked"
        case loginCommand = "login_command"
        case loginProvider = "login_provider"
        case cliVersion = "cli_version"
        case keyInEnv = "key_in_env"
        case options
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        command = try c.decodeIfPresent([String].self, forKey: .command) ?? []
        auth = try c.decodeIfPresent(String.self, forKey: .auth) ?? ""
        keyEnv = try c.decodeIfPresent(String.self, forKey: .keyEnv) ?? ""
        keyStored = try c.decodeIfPresent(Bool.self, forKey: .keyStored) ?? false
        ask = try c.decodeIfPresent(String.self, forKey: .ask) ?? ""
        askSkipsMcp = try c.decodeIfPresent(Bool.self, forKey: .askSkipsMcp) ?? false
        skipEndsTurn = try c.decodeIfPresent(Bool.self, forKey: .skipEndsTurn) ?? false
        installed = try c.decodeIfPresent(Bool.self, forKey: .installed) ?? false
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        login = try c.decodeIfPresent(String.self, forKey: .login) ?? ""
        loginChecked = try c.decodeIfPresent(Bool.self, forKey: .loginChecked) ?? false
        loginCommand = try c.decodeIfPresent([String].self, forKey: .loginCommand) ?? []
        loginProvider = try c.decodeIfPresent(String.self, forKey: .loginProvider) ?? ""
        cliVersion = try c.decodeIfPresent(String.self, forKey: .cliVersion) ?? ""
        keyInEnv = try c.decodeIfPresent(Bool.self, forKey: .keyInEnv) ?? false
        options = try c.decodeIfPresent([SessionOption].self, forKey: .options) ?? []
    }
}

public struct HarnessKeyParams: Codable, Sendable, Equatable {
    public var name: String
    public var key: String

    public init(name: String = "", key: String = "") {
        self.name = name
        self.key = key
    }

    enum CodingKeys: String, CodingKey {
        case name
        case key
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        key = try c.decodeIfPresent(String.self, forKey: .key) ?? ""
    }
}

public struct HarnessUpdateParams: Codable, Sendable, Equatable {
    public var name: String
    public var version: String

    public init(name: String = "", version: String = "") {
        self.name = name
        self.version = version
    }

    enum CodingKeys: String, CodingKey {
        case name
        case version
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
    }
}

public struct HarnessUpdateResult: Codable, Sendable, Equatable {
    public var name: String
    public var package: String
    public var from: String
    public var to: String
    public var note: String

    public init(name: String = "", package: String = "", from: String = "", to: String = "", note: String = "") {
        self.name = name
        self.package = package
        self.from = from
        self.to = to
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case name
        case package
        case from
        case to
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        package = try c.decodeIfPresent(String.self, forKey: .package) ?? ""
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
        to = try c.decodeIfPresent(String.self, forKey: .to) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct HistoryCommit: Codable, Sendable, Equatable {
    public var sha: String
    public var parents: [String]
    public var subject: String
    public var author: String
    public var authorEmail: String
    public var time: Int
    public var commitTime: Int
    public var refs: [RefChip]
    public var graph: GraphRow
    public var incoming: Bool
    public var onBase: Bool
    public var session: String
    public var turn: Int
    public var assistedBy: [String]
    public var body: String
    public var attribution: Attribution?

    public init(sha: String = "", parents: [String] = [], subject: String = "", author: String = "", authorEmail: String = "", time: Int = 0, commitTime: Int = 0, refs: [RefChip] = [], graph: GraphRow = GraphRow(), incoming: Bool = false, onBase: Bool = false, session: String = "", turn: Int = 0, assistedBy: [String] = [], body: String = "", attribution: Attribution? = nil) {
        self.sha = sha
        self.parents = parents
        self.subject = subject
        self.author = author
        self.authorEmail = authorEmail
        self.time = time
        self.commitTime = commitTime
        self.refs = refs
        self.graph = graph
        self.incoming = incoming
        self.onBase = onBase
        self.session = session
        self.turn = turn
        self.assistedBy = assistedBy
        self.body = body
        self.attribution = attribution
    }

    enum CodingKeys: String, CodingKey {
        case sha
        case parents
        case subject
        case author
        case authorEmail = "author_email"
        case time
        case commitTime = "commit_time"
        case refs
        case graph
        case incoming
        case onBase = "on_base"
        case session
        case turn
        case assistedBy = "assisted_by"
        case body
        case attribution
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sha = try c.decodeIfPresent(String.self, forKey: .sha) ?? ""
        parents = try c.decodeIfPresent([String].self, forKey: .parents) ?? []
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        author = try c.decodeIfPresent(String.self, forKey: .author) ?? ""
        authorEmail = try c.decodeIfPresent(String.self, forKey: .authorEmail) ?? ""
        time = try c.decodeIfPresent(Int.self, forKey: .time) ?? 0
        commitTime = try c.decodeIfPresent(Int.self, forKey: .commitTime) ?? 0
        refs = try c.decodeIfPresent([RefChip].self, forKey: .refs) ?? []
        graph = try c.decodeIfPresent(GraphRow.self, forKey: .graph) ?? GraphRow()
        incoming = try c.decodeIfPresent(Bool.self, forKey: .incoming) ?? false
        onBase = try c.decodeIfPresent(Bool.self, forKey: .onBase) ?? false
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        assistedBy = try c.decodeIfPresent([String].self, forKey: .assistedBy) ?? []
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        attribution = try c.decodeIfPresent(Attribution.self, forKey: .attribution)
    }
}

public struct Hunk: Codable, Sendable, Equatable {
    public var path: String
    public var oldStart: Int
    public var oldLines: Int
    public var newStart: Int
    public var newLines: Int
    public var turns: [Int]
    public var turnRefs: [TurnRef]

    public init(path: String = "", oldStart: Int = 0, oldLines: Int = 0, newStart: Int = 0, newLines: Int = 0, turns: [Int] = [], turnRefs: [TurnRef] = []) {
        self.path = path
        self.oldStart = oldStart
        self.oldLines = oldLines
        self.newStart = newStart
        self.newLines = newLines
        self.turns = turns
        self.turnRefs = turnRefs
    }

    enum CodingKeys: String, CodingKey {
        case path
        case oldStart = "old_start"
        case oldLines = "old_lines"
        case newStart = "new_start"
        case newLines = "new_lines"
        case turns
        case turnRefs = "turn_refs"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        oldStart = try c.decodeIfPresent(Int.self, forKey: .oldStart) ?? 0
        oldLines = try c.decodeIfPresent(Int.self, forKey: .oldLines) ?? 0
        newStart = try c.decodeIfPresent(Int.self, forKey: .newStart) ?? 0
        newLines = try c.decodeIfPresent(Int.self, forKey: .newLines) ?? 0
        turns = try c.decodeIfPresent([Int].self, forKey: .turns) ?? []
        turnRefs = try c.decodeIfPresent([TurnRef].self, forKey: .turnRefs) ?? []
    }
}

public struct InboxEntry: Codable, Sendable, Equatable {
    public var projectId: String
    public var projectName: String
    public var workspace: String
    public var sessionId: String
    public var state: String
    public var since: Int
    public var harness: String
    public var summary: String
    public var lastError: String
    public var lastErrorMessage: Message?
    public var ended: Bool
    public var approvals: [Approval]
    public var rateLimitResetsAt: Int
    public var promptQueuedFor: Int
    public var id: String
    public var review: InboxReview?
    public var snoozed: InboxHold?

    public init(projectId: String = "", projectName: String = "", workspace: String = "", sessionId: String = "", state: String = "", since: Int = 0, harness: String = "", summary: String = "", lastError: String = "", lastErrorMessage: Message? = nil, ended: Bool = false, approvals: [Approval] = [], rateLimitResetsAt: Int = 0, promptQueuedFor: Int = 0, id: String = "", review: InboxReview? = nil, snoozed: InboxHold? = nil) {
        self.projectId = projectId
        self.projectName = projectName
        self.workspace = workspace
        self.sessionId = sessionId
        self.state = state
        self.since = since
        self.harness = harness
        self.summary = summary
        self.lastError = lastError
        self.lastErrorMessage = lastErrorMessage
        self.ended = ended
        self.approvals = approvals
        self.rateLimitResetsAt = rateLimitResetsAt
        self.promptQueuedFor = promptQueuedFor
        self.id = id
        self.review = review
        self.snoozed = snoozed
    }

    enum CodingKeys: String, CodingKey {
        case projectId = "project_id"
        case projectName = "project_name"
        case workspace
        case sessionId = "session_id"
        case state
        case since
        case harness
        case summary
        case lastError = "last_error"
        case lastErrorMessage = "last_error_message"
        case ended
        case approvals
        case rateLimitResetsAt = "rate_limit_resets_at"
        case promptQueuedFor = "prompt_queued_for"
        case id
        case review
        case snoozed
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projectId = try c.decodeIfPresent(String.self, forKey: .projectId) ?? ""
        projectName = try c.decodeIfPresent(String.self, forKey: .projectName) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError) ?? ""
        lastErrorMessage = try c.decodeIfPresent(Message.self, forKey: .lastErrorMessage)
        ended = try c.decodeIfPresent(Bool.self, forKey: .ended) ?? false
        approvals = try c.decodeIfPresent([Approval].self, forKey: .approvals) ?? []
        rateLimitResetsAt = try c.decodeIfPresent(Int.self, forKey: .rateLimitResetsAt) ?? 0
        promptQueuedFor = try c.decodeIfPresent(Int.self, forKey: .promptQueuedFor) ?? 0
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        review = try c.decodeIfPresent(InboxReview.self, forKey: .review)
        snoozed = try c.decodeIfPresent(InboxHold.self, forKey: .snoozed)
    }
}

public struct InboxEntryParams: Codable, Sendable, Equatable {
    public var entry: String
    public var reason: String

    public init(entry: String = "", reason: String = "") {
        self.entry = entry
        self.reason = reason
    }

    enum CodingKeys: String, CodingKey {
        case entry
        case reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        entry = try c.decodeIfPresent(String.self, forKey: .entry) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
    }
}

public struct InboxHold: Codable, Sendable, Equatable {
    public var entry: String
    public var kind: String
    public var since: Int
    public var untilKind: String
    public var untilRef: String
    public var untilAt: Int
    public var createdAt: Int

    public init(entry: String = "", kind: String = "", since: Int = 0, untilKind: String = "", untilRef: String = "", untilAt: Int = 0, createdAt: Int = 0) {
        self.entry = entry
        self.kind = kind
        self.since = since
        self.untilKind = untilKind
        self.untilRef = untilRef
        self.untilAt = untilAt
        self.createdAt = createdAt
    }

    enum CodingKeys: String, CodingKey {
        case entry
        case kind
        case since
        case untilKind = "until_kind"
        case untilRef = "until_ref"
        case untilAt = "until_at"
        case createdAt = "created_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        entry = try c.decodeIfPresent(String.self, forKey: .entry) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        untilKind = try c.decodeIfPresent(String.self, forKey: .untilKind) ?? ""
        untilRef = try c.decodeIfPresent(String.self, forKey: .untilRef) ?? ""
        untilAt = try c.decodeIfPresent(Int.self, forKey: .untilAt) ?? 0
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
    }
}

public struct InboxListParams: Codable, Sendable, Equatable {
    public var all: Bool

    public init(all: Bool = false) {
        self.all = all
    }

    enum CodingKeys: String, CodingKey {
        case all
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        all = try c.decodeIfPresent(Bool.self, forKey: .all) ?? false
    }
}

public struct InboxResult: Codable, Sendable, Equatable {
    public var rev: Int
    public var entries: [InboxEntry]

    public init(rev: Int = 0, entries: [InboxEntry] = []) {
        self.rev = rev
        self.entries = entries
    }

    enum CodingKeys: String, CodingKey {
        case rev
        case entries
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        entries = try c.decodeIfPresent([InboxEntry].self, forKey: .entries) ?? []
    }
}

public struct InboxReview: Codable, Sendable, Equatable {
    public var kind: String
    public var files: Int
    public var repo: String
    public var prNumber: Int
    public var prUrl: String
    public var checks: String
    public var title: String
    public var body: String
    public var draft: Bool
    public var sentBackAt: Int
    public var proposal: String
    public var harness: String
    public var model: String
    public var effort: String
    public var place: String
    public var base: String
    public var stop: String
    public var plannerArchived: Bool

    public init(kind: String = "", files: Int = 0, repo: String = "", prNumber: Int = 0, prUrl: String = "", checks: String = "", title: String = "", body: String = "", draft: Bool = false, sentBackAt: Int = 0, proposal: String = "", harness: String = "", model: String = "", effort: String = "", place: String = "", base: String = "", stop: String = "", plannerArchived: Bool = false) {
        self.kind = kind
        self.files = files
        self.repo = repo
        self.prNumber = prNumber
        self.prUrl = prUrl
        self.checks = checks
        self.title = title
        self.body = body
        self.draft = draft
        self.sentBackAt = sentBackAt
        self.proposal = proposal
        self.harness = harness
        self.model = model
        self.effort = effort
        self.place = place
        self.base = base
        self.stop = stop
        self.plannerArchived = plannerArchived
    }

    enum CodingKeys: String, CodingKey {
        case kind
        case files
        case repo
        case prNumber = "pr_number"
        case prUrl = "pr_url"
        case checks
        case title
        case body
        case draft
        case sentBackAt = "sent_back_at"
        case proposal
        case harness
        case model
        case effort
        case place
        case base
        case stop
        case plannerArchived = "planner_archived"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        files = try c.decodeIfPresent(Int.self, forKey: .files) ?? 0
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        prNumber = try c.decodeIfPresent(Int.self, forKey: .prNumber) ?? 0
        prUrl = try c.decodeIfPresent(String.self, forKey: .prUrl) ?? ""
        checks = try c.decodeIfPresent(String.self, forKey: .checks) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        draft = try c.decodeIfPresent(Bool.self, forKey: .draft) ?? false
        sentBackAt = try c.decodeIfPresent(Int.self, forKey: .sentBackAt) ?? 0
        proposal = try c.decodeIfPresent(String.self, forKey: .proposal) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        place = try c.decodeIfPresent(String.self, forKey: .place) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        plannerArchived = try c.decodeIfPresent(Bool.self, forKey: .plannerArchived) ?? false
    }
}

public struct InboxSendBackParams: Codable, Sendable, Equatable {
    public var entry: String

    public init(entry: String = "") {
        self.entry = entry
    }

    enum CodingKeys: String, CodingKey {
        case entry
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        entry = try c.decodeIfPresent(String.self, forKey: .entry) ?? ""
    }
}

public struct InboxSnoozeParams: Codable, Sendable, Equatable {
    public var entry: String
    public var until: String
    public var session: String
    public var at: Int

    public init(entry: String = "", until: String = "", session: String = "", at: Int = 0) {
        self.entry = entry
        self.until = until
        self.session = session
        self.at = at
    }

    enum CodingKeys: String, CodingKey {
        case entry
        case until
        case session
        case at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        entry = try c.decodeIfPresent(String.self, forKey: .entry) ?? ""
        until = try c.decodeIfPresent(String.self, forKey: .until) ?? ""
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        at = try c.decodeIfPresent(Int.self, forKey: .at) ?? 0
    }
}

public struct InspectRemote: Codable, Sendable, Equatable {
    public var name: String
    public var url: String

    public init(name: String = "", url: String = "") {
        self.name = name
        self.url = url
    }

    enum CodingKeys: String, CodingKey {
        case name
        case url
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
    }
}

public struct InstructionFinding: Codable, Sendable, Equatable {
    public var repo: String
    public var level: String
    public var message: String
    public var msg: Message?

    public init(repo: String = "", level: String = "", message: String = "", msg: Message? = nil) {
        self.repo = repo
        self.level = level
        self.message = message
        self.msg = msg
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case level
        case message
        case msg
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        level = try c.decodeIfPresent(String.self, forKey: .level) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        msg = try c.decodeIfPresent(Message.self, forKey: .msg)
    }
}

public struct KeyStoreInfo: Codable, Sendable, Equatable {
    public var kind: String
    public var setting: String
    public var path: String
    public var detail: String
    public var error: String

    public init(kind: String = "", setting: String = "", path: String = "", detail: String = "", error: String = "") {
        self.kind = kind
        self.setting = setting
        self.path = path
        self.detail = detail
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case kind
        case setting
        case path
        case detail
        case error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        setting = try c.decodeIfPresent(String.self, forKey: .setting) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct LastPlan: Codable, Sendable, Equatable {
    public var markdown: String
    public var path: String
    public var at: Int
    public var turn: Int
    public var decided: PlanDecision?

    public init(markdown: String = "", path: String = "", at: Int = 0, turn: Int = 0, decided: PlanDecision? = nil) {
        self.markdown = markdown
        self.path = path
        self.at = at
        self.turn = turn
        self.decided = decided
    }

    enum CodingKeys: String, CodingKey {
        case markdown
        case path
        case at
        case turn
        case decided
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        markdown = try c.decodeIfPresent(String.self, forKey: .markdown) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        at = try c.decodeIfPresent(Int.self, forKey: .at) ?? 0
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        decided = try c.decodeIfPresent(PlanDecision.self, forKey: .decided)
    }
}

public struct LineRange: Codable, Sendable, Equatable {
    public var from: Int
    public var to: Int

    public init(from: Int = 0, to: Int = 0) {
        self.from = from
        self.to = to
    }

    enum CodingKeys: String, CodingKey {
        case from
        case to
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
    }
}

public struct LineTurns: Codable, Sendable, Equatable {
    public var from: Int
    public var to: Int
    public var turn: Int
    public var session: String

    public init(from: Int = 0, to: Int = 0, turn: Int = 0, session: String = "") {
        self.from = from
        self.to = to
        self.turn = turn
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case from
        case to
        case turn
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct Location: Codable, Sendable, Equatable {
    public var path: String
    public var line: Int

    public init(path: String = "", line: Int = 0) {
        self.path = path
        self.line = line
    }

    enum CodingKeys: String, CodingKey {
        case path
        case line
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
    }
}

public struct MCPInfo: Codable, Sendable, Equatable {
    public var name: String
    public var type: String
    public var command: [String]
    public var url: String
    public var envKeys: [String]
    public var headerKeys: [String]

    public init(name: String = "", type: String = "", command: [String] = [], url: String = "", envKeys: [String] = [], headerKeys: [String] = []) {
        self.name = name
        self.type = type
        self.command = command
        self.url = url
        self.envKeys = envKeys
        self.headerKeys = headerKeys
    }

    enum CodingKeys: String, CodingKey {
        case name
        case type
        case command
        case url
        case envKeys = "env_keys"
        case headerKeys = "header_keys"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        command = try c.decodeIfPresent([String].self, forKey: .command) ?? []
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        envKeys = try c.decodeIfPresent([String].self, forKey: .envKeys) ?? []
        headerKeys = try c.decodeIfPresent([String].self, forKey: .headerKeys) ?? []
    }
}

public struct Message: Codable, Sendable, Equatable {
    public var id: String
    public var args: [String: String]

    public init(id: String = "", args: [String: String] = [:]) {
        self.id = id
        self.args = args
    }

    enum CodingKeys: String, CodingKey {
        case id
        case args
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        args = try c.decodeIfPresent([String: String].self, forKey: .args) ?? [:]
    }
}

public struct Notification: Codable, Sendable, Equatable {
    public var sessionId: String
    public var projectId: String
    public var workspace: String
    public var state: String
    public var review: String
    public var stateSince: Int
    public var title: String
    public var body: String
    public var priority: String
    public var approvalId: String
    public var actions: [String]
    public var actionTitles: [String: String]
    public var lines: [Message]
    public var test: Bool

    public init(sessionId: String = "", projectId: String = "", workspace: String = "", state: String = "", review: String = "", stateSince: Int = 0, title: String = "", body: String = "", priority: String = "", approvalId: String = "", actions: [String] = [], actionTitles: [String: String] = [:], lines: [Message] = [], test: Bool = false) {
        self.sessionId = sessionId
        self.projectId = projectId
        self.workspace = workspace
        self.state = state
        self.review = review
        self.stateSince = stateSince
        self.title = title
        self.body = body
        self.priority = priority
        self.approvalId = approvalId
        self.actions = actions
        self.actionTitles = actionTitles
        self.lines = lines
        self.test = test
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case projectId = "project_id"
        case workspace
        case state
        case review
        case stateSince = "state_since"
        case title
        case body
        case priority
        case approvalId = "approval_id"
        case actions
        case actionTitles = "action_titles"
        case lines
        case test
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        projectId = try c.decodeIfPresent(String.self, forKey: .projectId) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        review = try c.decodeIfPresent(String.self, forKey: .review) ?? ""
        stateSince = try c.decodeIfPresent(Int.self, forKey: .stateSince) ?? 0
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        priority = try c.decodeIfPresent(String.self, forKey: .priority) ?? ""
        approvalId = try c.decodeIfPresent(String.self, forKey: .approvalId) ?? ""
        actions = try c.decodeIfPresent([String].self, forKey: .actions) ?? []
        actionTitles = try c.decodeIfPresent([String: String].self, forKey: .actionTitles) ?? [:]
        lines = try c.decodeIfPresent([Message].self, forKey: .lines) ?? []
        test = try c.decodeIfPresent(Bool.self, forKey: .test) ?? false
    }
}

public struct NotifyClaimResult: Codable, Sendable, Equatable {
    public var claims: Int

    public init(claims: Int = 0) {
        self.claims = claims
    }

    enum CodingKeys: String, CodingKey {
        case claims
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        claims = try c.decodeIfPresent(Int.self, forKey: .claims) ?? 0
    }
}

public struct NotifyConfig: Codable, Sendable, Equatable {
    public var macos: Bool
    public var ntfyUrl: String
    public var ntfyDetails: Bool
    public var ntfyTokenSet: Bool
    public var minInterval: String
    public var projects: [String: Bool]
    public var claimed: Bool

    public init(macos: Bool = false, ntfyUrl: String = "", ntfyDetails: Bool = false, ntfyTokenSet: Bool = false, minInterval: String = "", projects: [String: Bool] = [:], claimed: Bool = false) {
        self.macos = macos
        self.ntfyUrl = ntfyUrl
        self.ntfyDetails = ntfyDetails
        self.ntfyTokenSet = ntfyTokenSet
        self.minInterval = minInterval
        self.projects = projects
        self.claimed = claimed
    }

    enum CodingKeys: String, CodingKey {
        case macos
        case ntfyUrl = "ntfy_url"
        case ntfyDetails = "ntfy_details"
        case ntfyTokenSet = "ntfy_token_set"
        case minInterval = "min_interval"
        case projects
        case claimed
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        macos = try c.decodeIfPresent(Bool.self, forKey: .macos) ?? false
        ntfyUrl = try c.decodeIfPresent(String.self, forKey: .ntfyUrl) ?? ""
        ntfyDetails = try c.decodeIfPresent(Bool.self, forKey: .ntfyDetails) ?? false
        ntfyTokenSet = try c.decodeIfPresent(Bool.self, forKey: .ntfyTokenSet) ?? false
        minInterval = try c.decodeIfPresent(String.self, forKey: .minInterval) ?? ""
        projects = try c.decodeIfPresent([String: Bool].self, forKey: .projects) ?? [:]
        claimed = try c.decodeIfPresent(Bool.self, forKey: .claimed) ?? false
    }
}

public struct NotifyPatch: Codable, Sendable, Equatable {
    public var macos: Bool?
    public var ntfyUrl: String?
    public var ntfyDetails: Bool?
    public var ntfyToken: String?
    public var minInterval: String?
    public var projects: [String: Bool]

    public init(macos: Bool? = nil, ntfyUrl: String? = nil, ntfyDetails: Bool? = nil, ntfyToken: String? = nil, minInterval: String? = nil, projects: [String: Bool] = [:]) {
        self.macos = macos
        self.ntfyUrl = ntfyUrl
        self.ntfyDetails = ntfyDetails
        self.ntfyToken = ntfyToken
        self.minInterval = minInterval
        self.projects = projects
    }

    enum CodingKeys: String, CodingKey {
        case macos
        case ntfyUrl = "ntfy_url"
        case ntfyDetails = "ntfy_details"
        case ntfyToken = "ntfy_token"
        case minInterval = "min_interval"
        case projects
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        macos = try c.decodeIfPresent(Bool.self, forKey: .macos)
        ntfyUrl = try c.decodeIfPresent(String.self, forKey: .ntfyUrl)
        ntfyDetails = try c.decodeIfPresent(Bool.self, forKey: .ntfyDetails)
        ntfyToken = try c.decodeIfPresent(String.self, forKey: .ntfyToken)
        minInterval = try c.decodeIfPresent(String.self, forKey: .minInterval)
        projects = try c.decodeIfPresent([String: Bool].self, forKey: .projects) ?? [:]
    }
}

public struct NotifySend: Codable, Sendable, Equatable {
    public var sender: String
    public var status: String
    public var detail: String

    public init(sender: String = "", status: String = "", detail: String = "") {
        self.sender = sender
        self.status = status
        self.detail = detail
    }

    enum CodingKeys: String, CodingKey {
        case sender
        case status
        case detail
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sender = try c.decodeIfPresent(String.self, forKey: .sender) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }
}

public struct NotifyTestParams: Codable, Sendable, Equatable {
    public var sender: String

    public init(sender: String = "") {
        self.sender = sender
    }

    enum CodingKeys: String, CodingKey {
        case sender
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sender = try c.decodeIfPresent(String.self, forKey: .sender) ?? ""
    }
}

public struct NotifyTestResult: Codable, Sendable, Equatable {
    public var sent: [NotifySend]

    public init(sent: [NotifySend] = []) {
        self.sent = sent
    }

    enum CodingKeys: String, CodingKey {
        case sent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sent = try c.decodeIfPresent([NotifySend].self, forKey: .sent) ?? []
    }
}

public struct OptionValue: Codable, Sendable, Equatable {
    public var value: String
    public var name: String
    public var description: String
    public var asks: Bool

    public init(value: String = "", name: String = "", description: String = "", asks: Bool = false) {
        self.value = value
        self.name = name
        self.description = description
        self.asks = asks
    }

    enum CodingKeys: String, CodingKey {
        case value
        case name
        case description
        case asks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        value = try c.decodeIfPresent(String.self, forKey: .value) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        asks = try c.decodeIfPresent(Bool.self, forKey: .asks) ?? false
    }
}

public struct OutlineHeading: Codable, Sendable, Equatable {
    public var seq: Int
    public var level: Int
    public var text: String
    public var index: Int

    public init(seq: Int = 0, level: Int = 0, text: String = "", index: Int = 0) {
        self.seq = seq
        self.level = level
        self.text = text
        self.index = index
    }

    enum CodingKeys: String, CodingKey {
        case seq
        case level
        case text
        case index
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        level = try c.decodeIfPresent(Int.self, forKey: .level) ?? 0
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        index = try c.decodeIfPresent(Int.self, forKey: .index) ?? 0
    }
}

public struct OutlineTurn: Codable, Sendable, Equatable {
    public var number: Int
    public var promptSeq: Int
    public var endSeq: Int
    public var startedAt: Int
    public var endedAt: Int
    public var prompt: String
    public var from: EntryFrom?
    public var selfStarted: Bool
    public var failed: Bool
    public var waiting: Bool
    public var files: Int
    public var headings: [OutlineHeading]
    public var moreHeadings: Int

    public init(number: Int = 0, promptSeq: Int = 0, endSeq: Int = 0, startedAt: Int = 0, endedAt: Int = 0, prompt: String = "", from: EntryFrom? = nil, selfStarted: Bool = false, failed: Bool = false, waiting: Bool = false, files: Int = 0, headings: [OutlineHeading] = [], moreHeadings: Int = 0) {
        self.number = number
        self.promptSeq = promptSeq
        self.endSeq = endSeq
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.prompt = prompt
        self.from = from
        self.selfStarted = selfStarted
        self.failed = failed
        self.waiting = waiting
        self.files = files
        self.headings = headings
        self.moreHeadings = moreHeadings
    }

    enum CodingKeys: String, CodingKey {
        case number
        case promptSeq = "prompt_seq"
        case endSeq = "end_seq"
        case startedAt = "started_at"
        case endedAt = "ended_at"
        case prompt
        case from
        case selfStarted = "self_started"
        case failed
        case waiting
        case files
        case headings
        case moreHeadings = "more_headings"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        number = try c.decodeIfPresent(Int.self, forKey: .number) ?? 0
        promptSeq = try c.decodeIfPresent(Int.self, forKey: .promptSeq) ?? 0
        endSeq = try c.decodeIfPresent(Int.self, forKey: .endSeq) ?? 0
        startedAt = try c.decodeIfPresent(Int.self, forKey: .startedAt) ?? 0
        endedAt = try c.decodeIfPresent(Int.self, forKey: .endedAt) ?? 0
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        from = try c.decodeIfPresent(EntryFrom.self, forKey: .from)
        selfStarted = try c.decodeIfPresent(Bool.self, forKey: .selfStarted) ?? false
        failed = try c.decodeIfPresent(Bool.self, forKey: .failed) ?? false
        waiting = try c.decodeIfPresent(Bool.self, forKey: .waiting) ?? false
        files = try c.decodeIfPresent(Int.self, forKey: .files) ?? 0
        headings = try c.decodeIfPresent([OutlineHeading].self, forKey: .headings) ?? []
        moreHeadings = try c.decodeIfPresent(Int.self, forKey: .moreHeadings) ?? 0
    }
}

public struct PRProposal: Codable, Sendable, Equatable {
    public var workspaceId: String
    public var sessionId: String
    public var title: String
    public var body: String
    public var draft: Bool
    public var createdAt: Int
    public var failureText: String
    public var failure: Message?
    public var failedAt: Int
    public var sentBackAt: Int

    public init(workspaceId: String = "", sessionId: String = "", title: String = "", body: String = "", draft: Bool = false, createdAt: Int = 0, failureText: String = "", failure: Message? = nil, failedAt: Int = 0, sentBackAt: Int = 0) {
        self.workspaceId = workspaceId
        self.sessionId = sessionId
        self.title = title
        self.body = body
        self.draft = draft
        self.createdAt = createdAt
        self.failureText = failureText
        self.failure = failure
        self.failedAt = failedAt
        self.sentBackAt = sentBackAt
    }

    enum CodingKeys: String, CodingKey {
        case workspaceId = "workspace_id"
        case sessionId = "session_id"
        case title
        case body
        case draft
        case createdAt = "created_at"
        case failureText = "failure_text"
        case failure
        case failedAt = "failed_at"
        case sentBackAt = "sent_back_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        draft = try c.decodeIfPresent(Bool.self, forKey: .draft) ?? false
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
        failureText = try c.decodeIfPresent(String.self, forKey: .failureText) ?? ""
        failure = try c.decodeIfPresent(Message.self, forKey: .failure)
        failedAt = try c.decodeIfPresent(Int.self, forKey: .failedAt) ?? 0
        sentBackAt = try c.decodeIfPresent(Int.self, forKey: .sentBackAt) ?? 0
    }
}

public struct PlanAccountSummary: Codable, Sendable, Equatable {
    public var harness: String
    public var binding: PlanWindowRef?

    public init(harness: String = "", binding: PlanWindowRef? = nil) {
        self.harness = harness
        self.binding = binding
    }

    enum CodingKeys: String, CodingKey {
        case harness
        case binding
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        binding = try c.decodeIfPresent(PlanWindowRef.self, forKey: .binding)
    }
}

public struct PlanDecision: Codable, Sendable, Equatable {
    public var kind: String
    public var name: String
    public var at: Int

    public init(kind: String = "", name: String = "", at: Int = 0) {
        self.kind = kind
        self.name = name
        self.at = at
    }

    enum CodingKeys: String, CodingKey {
        case kind
        case name
        case at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        at = try c.decodeIfPresent(Int.self, forKey: .at) ?? 0
    }
}

public struct PlanEntry: Codable, Sendable, Equatable {
    public var content: String
    public var priority: String
    public var status: String

    public init(content: String = "", priority: String = "", status: String = "") {
        self.content = content
        self.priority = priority
        self.status = status
    }

    enum CodingKeys: String, CodingKey {
        case content
        case priority
        case status
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        content = try c.decodeIfPresent(String.self, forKey: .content) ?? ""
        priority = try c.decodeIfPresent(String.self, forKey: .priority) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
    }
}

public struct PlanReading: Codable, Sendable, Equatable {
    public var ts: Int
    public var utilization: Double

    public init(ts: Int = 0, utilization: Double = 0) {
        self.ts = ts
        self.utilization = utilization
    }

    enum CodingKeys: String, CodingKey {
        case ts
        case utilization
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        utilization = try c.decodeIfPresent(Double.self, forKey: .utilization) ?? 0
    }
}

public struct PlanWindow: Codable, Sendable, Equatable {
    public var harness: String
    public var limit: String
    public var limitName: String
    public var limitPos: Int
    public var window: String
    public var windowSecs: Int
    public var status: String
    public var utilization: Double?
    public var resetsAt: Int
    public var overageStatus: String
    public var usingOverage: Bool
    public var surpassedThreshold: Double
    public var updatedAt: Int
    public var sessionId: String
    public var readings: [PlanReading]

    public init(harness: String = "", limit: String = "", limitName: String = "", limitPos: Int = 0, window: String = "", windowSecs: Int = 0, status: String = "", utilization: Double? = nil, resetsAt: Int = 0, overageStatus: String = "", usingOverage: Bool = false, surpassedThreshold: Double = 0, updatedAt: Int = 0, sessionId: String = "", readings: [PlanReading] = []) {
        self.harness = harness
        self.limit = limit
        self.limitName = limitName
        self.limitPos = limitPos
        self.window = window
        self.windowSecs = windowSecs
        self.status = status
        self.utilization = utilization
        self.resetsAt = resetsAt
        self.overageStatus = overageStatus
        self.usingOverage = usingOverage
        self.surpassedThreshold = surpassedThreshold
        self.updatedAt = updatedAt
        self.sessionId = sessionId
        self.readings = readings
    }

    enum CodingKeys: String, CodingKey {
        case harness
        case limit
        case limitName = "limit_name"
        case limitPos = "limit_pos"
        case window
        case windowSecs = "window_secs"
        case status
        case utilization
        case resetsAt = "resets_at"
        case overageStatus = "overage_status"
        case usingOverage = "using_overage"
        case surpassedThreshold = "surpassed_threshold"
        case updatedAt = "updated_at"
        case sessionId = "session_id"
        case readings
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        limit = try c.decodeIfPresent(String.self, forKey: .limit) ?? ""
        limitName = try c.decodeIfPresent(String.self, forKey: .limitName) ?? ""
        limitPos = try c.decodeIfPresent(Int.self, forKey: .limitPos) ?? 0
        window = try c.decodeIfPresent(String.self, forKey: .window) ?? ""
        windowSecs = try c.decodeIfPresent(Int.self, forKey: .windowSecs) ?? 0
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        utilization = try c.decodeIfPresent(Double.self, forKey: .utilization)
        resetsAt = try c.decodeIfPresent(Int.self, forKey: .resetsAt) ?? 0
        overageStatus = try c.decodeIfPresent(String.self, forKey: .overageStatus) ?? ""
        usingOverage = try c.decodeIfPresent(Bool.self, forKey: .usingOverage) ?? false
        surpassedThreshold = try c.decodeIfPresent(Double.self, forKey: .surpassedThreshold) ?? 0
        updatedAt = try c.decodeIfPresent(Int.self, forKey: .updatedAt) ?? 0
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        readings = try c.decodeIfPresent([PlanReading].self, forKey: .readings) ?? []
    }
}

public struct PlanWindowRef: Codable, Sendable, Equatable {
    public var limit: String
    public var window: String

    public init(limit: String = "", window: String = "") {
        self.limit = limit
        self.window = window
    }

    enum CodingKeys: String, CodingKey {
        case limit
        case window
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        limit = try c.decodeIfPresent(String.self, forKey: .limit) ?? ""
        window = try c.decodeIfPresent(String.self, forKey: .window) ?? ""
    }
}

public struct Policy: Codable, Sendable, Equatable {
    public var name: String
    public var kind: String
    public var command: String
    public var path: String
    public var tool: String
    public var action: String
    public var allowCompound: Bool

    public init(name: String = "", kind: String = "", command: String = "", path: String = "", tool: String = "", action: String = "", allowCompound: Bool = false) {
        self.name = name
        self.kind = kind
        self.command = command
        self.path = path
        self.tool = tool
        self.action = action
        self.allowCompound = allowCompound
    }

    enum CodingKeys: String, CodingKey {
        case name
        case kind
        case command
        case path
        case tool
        case action
        case allowCompound = "allow_compound"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        allowCompound = try c.decodeIfPresent(Bool.self, forKey: .allowCompound) ?? false
    }
}

public struct PolicyAddParams: Codable, Sendable, Equatable {
    public var project: String
    public var rule: Policy
    public var index: Int?

    public init(project: String = "", rule: Policy = Policy(), index: Int? = nil) {
        self.project = project
        self.rule = rule
        self.index = index
    }

    enum CodingKeys: String, CodingKey {
        case project
        case rule
        case index
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        rule = try c.decodeIfPresent(Policy.self, forKey: .rule) ?? Policy()
        index = try c.decodeIfPresent(Int.self, forKey: .index)
    }
}

public struct PolicyListResult: Codable, Sendable, Equatable {
    public var project: String
    public var rules: [PolicyRule]

    public init(project: String = "", rules: [PolicyRule] = []) {
        self.project = project
        self.rules = rules
    }

    enum CodingKeys: String, CodingKey {
        case project
        case rules
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        rules = try c.decodeIfPresent([PolicyRule].self, forKey: .rules) ?? []
    }
}

public struct PolicyMoveParams: Codable, Sendable, Equatable {
    public var project: String
    public var from: Int?
    public var to: Int?
    public var hash: String

    public init(project: String = "", from: Int? = nil, to: Int? = nil, hash: String = "") {
        self.project = project
        self.from = from
        self.to = to
        self.hash = hash
    }

    enum CodingKeys: String, CodingKey {
        case project
        case from
        case to
        case hash
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        from = try c.decodeIfPresent(Int.self, forKey: .from)
        to = try c.decodeIfPresent(Int.self, forKey: .to)
        hash = try c.decodeIfPresent(String.self, forKey: .hash) ?? ""
    }
}

public struct PolicyRemoveParams: Codable, Sendable, Equatable {
    public var project: String
    public var index: Int?
    public var hash: String

    public init(project: String = "", index: Int? = nil, hash: String = "") {
        self.project = project
        self.index = index
        self.hash = hash
    }

    enum CodingKeys: String, CodingKey {
        case project
        case index
        case hash
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        index = try c.decodeIfPresent(Int.self, forKey: .index)
        hash = try c.decodeIfPresent(String.self, forKey: .hash) ?? ""
    }
}

public struct PolicyRule: Codable, Sendable, Equatable {
    public var index: Int
    public var name: String
    public var kind: String
    public var command: String
    public var path: String
    public var tool: String
    public var action: String
    public var allowCompound: Bool
    public var hash: String
    public var hits7d: Int

    public init(index: Int = 0, name: String = "", kind: String = "", command: String = "", path: String = "", tool: String = "", action: String = "", allowCompound: Bool = false, hash: String = "", hits7d: Int = 0) {
        self.index = index
        self.name = name
        self.kind = kind
        self.command = command
        self.path = path
        self.tool = tool
        self.action = action
        self.allowCompound = allowCompound
        self.hash = hash
        self.hits7d = hits7d
    }

    enum CodingKeys: String, CodingKey {
        case index
        case name
        case kind
        case command
        case path
        case tool
        case action
        case allowCompound = "allow_compound"
        case hash
        case hits7d = "hits_7d"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        index = try c.decodeIfPresent(Int.self, forKey: .index) ?? 0
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        allowCompound = try c.decodeIfPresent(Bool.self, forKey: .allowCompound) ?? false
        hash = try c.decodeIfPresent(String.self, forKey: .hash) ?? ""
        hits7d = try c.decodeIfPresent(Int.self, forKey: .hits7d) ?? 0
    }
}

public struct PolicyTestParams: Codable, Sendable, Equatable {
    public var project: String
    public var kind: String
    public var command: String
    public var paths: [String]
    public var tool: String
    public var stop: String
    public var workspace: String
    public var rules: [Policy]?

    public init(project: String = "", kind: String = "", command: String = "", paths: [String] = [], tool: String = "", stop: String = "", workspace: String = "", rules: [Policy]? = nil) {
        self.project = project
        self.kind = kind
        self.command = command
        self.paths = paths
        self.tool = tool
        self.stop = stop
        self.workspace = workspace
        self.rules = rules
    }

    enum CodingKeys: String, CodingKey {
        case project
        case kind
        case command
        case paths
        case tool
        case stop
        case workspace
        case rules
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        paths = try c.decodeIfPresent([String].self, forKey: .paths) ?? []
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        rules = try c.decodeIfPresent([Policy].self, forKey: .rules)
    }
}

public struct PolicyTestResult: Codable, Sendable, Equatable {
    public var action: String
    public var rule: Int
    public var reason: String
    public var trace: [RuleCheck]
    public var stop: String

    public init(action: String = "", rule: Int = 0, reason: String = "", trace: [RuleCheck] = [], stop: String = "") {
        self.action = action
        self.rule = rule
        self.reason = reason
        self.trace = trace
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case action
        case rule
        case reason
        case trace
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        rule = try c.decodeIfPresent(Int.self, forKey: .rule) ?? 0
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        trace = try c.decodeIfPresent([RuleCheck].self, forKey: .trace) ?? []
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct PolicyUpdateParams: Codable, Sendable, Equatable {
    public var project: String
    public var index: Int?
    public var hash: String
    public var rule: Policy

    public init(project: String = "", index: Int? = nil, hash: String = "", rule: Policy = Policy()) {
        self.project = project
        self.index = index
        self.hash = hash
        self.rule = rule
    }

    enum CodingKeys: String, CodingKey {
        case project
        case index
        case hash
        case rule
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        index = try c.decodeIfPresent(Int.self, forKey: .index)
        hash = try c.decodeIfPresent(String.self, forKey: .hash) ?? ""
        rule = try c.decodeIfPresent(Policy.self, forKey: .rule) ?? Policy()
    }
}

public struct Project: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var harness: String
    public var model: String
    public var mode: String
    public var createdAt: Int
    public var archived: Bool

    public init(id: String = "", name: String = "", harness: String = "", model: String = "", mode: String = "", createdAt: Int = 0, archived: Bool = false) {
        self.id = id
        self.name = name
        self.harness = harness
        self.model = model
        self.mode = mode
        self.createdAt = createdAt
        self.archived = archived
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case harness
        case model
        case mode
        case createdAt = "created_at"
        case archived
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
    }
}

public struct ProjectActivityParams: Codable, Sendable, Equatable {
    public var project: String
    public var from: Int
    public var to: Int

    public init(project: String = "", from: Int = 0, to: Int = 0) {
        self.project = project
        self.from = from
        self.to = to
    }

    enum CodingKeys: String, CodingKey {
        case project
        case from
        case to
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
    }
}

public struct ProjectActivityResult: Codable, Sendable, Equatable {
    public var project: String
    public var from: Int
    public var to: Int
    public var lanes: [ActivityLane]

    public init(project: String = "", from: Int = 0, to: Int = 0, lanes: [ActivityLane] = []) {
        self.project = project
        self.from = from
        self.to = to
        self.lanes = lanes
    }

    enum CodingKeys: String, CodingKey {
        case project
        case from
        case to
        case lanes
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
        lanes = try c.decodeIfPresent([ActivityLane].self, forKey: .lanes) ?? []
    }
}

public struct ProjectAddParams: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var harness: String
    public var model: String
    public var mode: String
    public var effort: String
    public var stop: String
    public var approvals: String
    public var branching: String
    public var commitTrailer: Bool?
    public var repos: [ProjectRepo]

    public init(id: String = "", name: String = "", harness: String = "", model: String = "", mode: String = "", effort: String = "", stop: String = "", approvals: String = "", branching: String = "", commitTrailer: Bool? = nil, repos: [ProjectRepo] = []) {
        self.id = id
        self.name = name
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.stop = stop
        self.approvals = approvals
        self.branching = branching
        self.commitTrailer = commitTrailer
        self.repos = repos
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case harness
        case model
        case mode
        case effort
        case stop
        case approvals
        case branching
        case commitTrailer = "commit_trailer"
        case repos
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        approvals = try c.decodeIfPresent(String.self, forKey: .approvals) ?? ""
        branching = try c.decodeIfPresent(String.self, forKey: .branching) ?? ""
        commitTrailer = try c.decodeIfPresent(Bool.self, forKey: .commitTrailer)
        repos = try c.decodeIfPresent([ProjectRepo].self, forKey: .repos) ?? []
    }
}

public struct ProjectAddRepoParams: Codable, Sendable, Equatable {
    public var project: String
    public var repo: ProjectRepo

    public init(project: String = "", repo: ProjectRepo = ProjectRepo()) {
        self.project = project
        self.repo = repo
    }

    enum CodingKeys: String, CodingKey {
        case project
        case repo
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        repo = try c.decodeIfPresent(ProjectRepo.self, forKey: .repo) ?? ProjectRepo()
    }
}

public struct ProjectArrangeParams: Codable, Sendable, Equatable {
    public var projects: [String]
    public var groups: [ProjectGroup]

    public init(projects: [String] = [], groups: [ProjectGroup] = []) {
        self.projects = projects
        self.groups = groups
    }

    enum CodingKeys: String, CodingKey {
        case projects
        case groups
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projects = try c.decodeIfPresent([String].self, forKey: .projects) ?? []
        groups = try c.decodeIfPresent([ProjectGroup].self, forKey: .groups) ?? []
    }
}

public struct ProjectBranchesParams: Codable, Sendable, Equatable {
    public var project: String
    public var limit: Int

    public init(project: String = "", limit: Int = 0) {
        self.project = project
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case project
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct ProjectBranchesResult: Codable, Sendable, Equatable {
    public var project: String
    public var repos: [RepoBranches]

    public init(project: String = "", repos: [RepoBranches] = []) {
        self.project = project
        self.repos = repos
    }

    enum CodingKeys: String, CodingKey {
        case project
        case repos
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        repos = try c.decodeIfPresent([RepoBranches].self, forKey: .repos) ?? []
    }
}

public struct ProjectCloneParams: Codable, Sendable, Equatable {
    public var url: String
    public var dir: String
    public var id: String
    public var name: String
    public var harness: String
    public var model: String
    public var mode: String
    public var effort: String
    public var stop: String
    public var approvals: String
    public var branching: String
    public var commitTrailer: Bool?

    public init(url: String = "", dir: String = "", id: String = "", name: String = "", harness: String = "", model: String = "", mode: String = "", effort: String = "", stop: String = "", approvals: String = "", branching: String = "", commitTrailer: Bool? = nil) {
        self.url = url
        self.dir = dir
        self.id = id
        self.name = name
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.stop = stop
        self.approvals = approvals
        self.branching = branching
        self.commitTrailer = commitTrailer
    }

    enum CodingKeys: String, CodingKey {
        case url
        case dir
        case id
        case name
        case harness
        case model
        case mode
        case effort
        case stop
        case approvals
        case branching
        case commitTrailer = "commit_trailer"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        approvals = try c.decodeIfPresent(String.self, forKey: .approvals) ?? ""
        branching = try c.decodeIfPresent(String.self, forKey: .branching) ?? ""
        commitTrailer = try c.decodeIfPresent(Bool.self, forKey: .commitTrailer)
    }
}

public struct ProjectCloneRef: Codable, Sendable, Equatable {
    public var cloneId: String

    public init(cloneId: String = "") {
        self.cloneId = cloneId
    }

    enum CodingKeys: String, CodingKey {
        case cloneId = "clone_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cloneId = try c.decodeIfPresent(String.self, forKey: .cloneId) ?? ""
    }
}

public struct ProjectCloneResult: Codable, Sendable, Equatable {
    public var cloneId: String
    public var dir: String
    public var id: String

    public init(cloneId: String = "", dir: String = "", id: String = "") {
        self.cloneId = cloneId
        self.dir = dir
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case cloneId = "clone_id"
        case dir
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cloneId = try c.decodeIfPresent(String.self, forKey: .cloneId) ?? ""
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
    }
}

public struct ProjectConfig: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var harness: String
    public var model: String
    public var mode: String
    public var effort: String
    public var defaultStop: String
    public var approvals: String
    public var copyFiles: [String]
    public var setup: String
    public var run: String
    public var teardown: String
    public var notify: Bool
    public var commitTrailer: Bool
    public var sulkyTools: Bool
    public var agentPrs: String
    public var agentWorkspaces: String
    public var maxAgentWorkspaces: Int
    public var branching: String
    public var archiveLanded: String
    public var noGit: Bool
    public var repos: [ProjectRepo]
    public var mcp: [MCPInfo]
    public var policies: [PolicyRule]
    public var guarded: Bool
    public var note: String

    public init(id: String = "", name: String = "", harness: String = "", model: String = "", mode: String = "", effort: String = "", defaultStop: String = "", approvals: String = "", copyFiles: [String] = [], setup: String = "", run: String = "", teardown: String = "", notify: Bool = false, commitTrailer: Bool = false, sulkyTools: Bool = false, agentPrs: String = "", agentWorkspaces: String = "", maxAgentWorkspaces: Int = 0, branching: String = "", archiveLanded: String = "", noGit: Bool = false, repos: [ProjectRepo] = [], mcp: [MCPInfo] = [], policies: [PolicyRule] = [], guarded: Bool = false, note: String = "") {
        self.id = id
        self.name = name
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.defaultStop = defaultStop
        self.approvals = approvals
        self.copyFiles = copyFiles
        self.setup = setup
        self.run = run
        self.teardown = teardown
        self.notify = notify
        self.commitTrailer = commitTrailer
        self.sulkyTools = sulkyTools
        self.agentPrs = agentPrs
        self.agentWorkspaces = agentWorkspaces
        self.maxAgentWorkspaces = maxAgentWorkspaces
        self.branching = branching
        self.archiveLanded = archiveLanded
        self.noGit = noGit
        self.repos = repos
        self.mcp = mcp
        self.policies = policies
        self.guarded = guarded
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case harness
        case model
        case mode
        case effort
        case defaultStop = "default_stop"
        case approvals
        case copyFiles = "copy_files"
        case setup
        case run
        case teardown
        case notify
        case commitTrailer = "commit_trailer"
        case sulkyTools = "sulky_tools"
        case agentPrs = "agent_prs"
        case agentWorkspaces = "agent_workspaces"
        case maxAgentWorkspaces = "max_agent_workspaces"
        case branching
        case archiveLanded = "archive_landed"
        case noGit = "no_git"
        case repos
        case mcp
        case policies
        case guarded
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        defaultStop = try c.decodeIfPresent(String.self, forKey: .defaultStop) ?? ""
        approvals = try c.decodeIfPresent(String.self, forKey: .approvals) ?? ""
        copyFiles = try c.decodeIfPresent([String].self, forKey: .copyFiles) ?? []
        setup = try c.decodeIfPresent(String.self, forKey: .setup) ?? ""
        run = try c.decodeIfPresent(String.self, forKey: .run) ?? ""
        teardown = try c.decodeIfPresent(String.self, forKey: .teardown) ?? ""
        notify = try c.decodeIfPresent(Bool.self, forKey: .notify) ?? false
        commitTrailer = try c.decodeIfPresent(Bool.self, forKey: .commitTrailer) ?? false
        sulkyTools = try c.decodeIfPresent(Bool.self, forKey: .sulkyTools) ?? false
        agentPrs = try c.decodeIfPresent(String.self, forKey: .agentPrs) ?? ""
        agentWorkspaces = try c.decodeIfPresent(String.self, forKey: .agentWorkspaces) ?? ""
        maxAgentWorkspaces = try c.decodeIfPresent(Int.self, forKey: .maxAgentWorkspaces) ?? 0
        branching = try c.decodeIfPresent(String.self, forKey: .branching) ?? ""
        archiveLanded = try c.decodeIfPresent(String.self, forKey: .archiveLanded) ?? ""
        noGit = try c.decodeIfPresent(Bool.self, forKey: .noGit) ?? false
        repos = try c.decodeIfPresent([ProjectRepo].self, forKey: .repos) ?? []
        mcp = try c.decodeIfPresent([MCPInfo].self, forKey: .mcp) ?? []
        policies = try c.decodeIfPresent([PolicyRule].self, forKey: .policies) ?? []
        guarded = try c.decodeIfPresent(Bool.self, forKey: .guarded) ?? false
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct ProjectFetchParams: Codable, Sendable, Equatable {
    public var project: String
    public var repos: [String]

    public init(project: String = "", repos: [String] = []) {
        self.project = project
        self.repos = repos
    }

    enum CodingKeys: String, CodingKey {
        case project
        case repos
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        repos = try c.decodeIfPresent([String].self, forKey: .repos) ?? []
    }
}

public struct ProjectFetchResult: Codable, Sendable, Equatable {
    public var fetched: [String]
    public var skipped: [String]
    public var skippedMessages: [Message]

    public init(fetched: [String] = [], skipped: [String] = [], skippedMessages: [Message] = []) {
        self.fetched = fetched
        self.skipped = skipped
        self.skippedMessages = skippedMessages
    }

    enum CodingKeys: String, CodingKey {
        case fetched
        case skipped
        case skippedMessages = "skipped_messages"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        fetched = try c.decodeIfPresent([String].self, forKey: .fetched) ?? []
        skipped = try c.decodeIfPresent([String].self, forKey: .skipped) ?? []
        skippedMessages = try c.decodeIfPresent([Message].self, forKey: .skippedMessages) ?? []
    }
}

public struct ProjectGroup: Codable, Sendable, Equatable {
    public var name: String
    public var projects: [String]

    public init(name: String = "", projects: [String] = []) {
        self.name = name
        self.projects = projects
    }

    enum CodingKeys: String, CodingKey {
        case name
        case projects
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        projects = try c.decodeIfPresent([String].self, forKey: .projects) ?? []
    }
}

public struct ProjectInspectParams: Codable, Sendable, Equatable {
    public var path: String

    public init(path: String = "") {
        self.path = path
    }

    enum CodingKeys: String, CodingKey {
        case path
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
    }
}

public struct ProjectInspectResult: Codable, Sendable, Equatable {
    public var path: String
    public var exists: Bool
    public var isDir: Bool
    public var isGit: Bool
    public var hasCommits: Bool
    public var defaultBranch: String
    public var currentBranch: String
    public var branches: [String]
    public var remotes: [InspectRemote]
    public var project: String
    public var error: String

    public init(path: String = "", exists: Bool = false, isDir: Bool = false, isGit: Bool = false, hasCommits: Bool = false, defaultBranch: String = "", currentBranch: String = "", branches: [String] = [], remotes: [InspectRemote] = [], project: String = "", error: String = "") {
        self.path = path
        self.exists = exists
        self.isDir = isDir
        self.isGit = isGit
        self.hasCommits = hasCommits
        self.defaultBranch = defaultBranch
        self.currentBranch = currentBranch
        self.branches = branches
        self.remotes = remotes
        self.project = project
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case path
        case exists
        case isDir = "is_dir"
        case isGit = "is_git"
        case hasCommits = "has_commits"
        case defaultBranch = "default_branch"
        case currentBranch = "current_branch"
        case branches
        case remotes
        case project
        case error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        exists = try c.decodeIfPresent(Bool.self, forKey: .exists) ?? false
        isDir = try c.decodeIfPresent(Bool.self, forKey: .isDir) ?? false
        isGit = try c.decodeIfPresent(Bool.self, forKey: .isGit) ?? false
        hasCommits = try c.decodeIfPresent(Bool.self, forKey: .hasCommits) ?? false
        defaultBranch = try c.decodeIfPresent(String.self, forKey: .defaultBranch) ?? ""
        currentBranch = try c.decodeIfPresent(String.self, forKey: .currentBranch) ?? ""
        branches = try c.decodeIfPresent([String].self, forKey: .branches) ?? []
        remotes = try c.decodeIfPresent([InspectRemote].self, forKey: .remotes) ?? []
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct ProjectLayout: Codable, Sendable, Equatable {
    public var projects: [String]
    public var groups: [ProjectGroup]

    public init(projects: [String] = [], groups: [ProjectGroup] = []) {
        self.projects = projects
        self.groups = groups
    }

    enum CodingKeys: String, CodingKey {
        case projects
        case groups
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projects = try c.decodeIfPresent([String].self, forKey: .projects) ?? []
        groups = try c.decodeIfPresent([ProjectGroup].self, forKey: .groups) ?? []
    }
}

public struct ProjectRef: Codable, Sendable, Equatable {
    public var project: String

    public init(project: String = "") {
        self.project = project
    }

    enum CodingKeys: String, CodingKey {
        case project
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
    }
}

public struct ProjectRemoveParams: Codable, Sendable, Equatable {
    public var project: String
    public var confirm: Bool

    public init(project: String = "", confirm: Bool = false) {
        self.project = project
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case project
        case confirm
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
    }
}

public struct ProjectRemoveRepoParams: Codable, Sendable, Equatable {
    public var project: String
    public var name: String

    public init(project: String = "", name: String = "") {
        self.project = project
        self.name = name
    }

    enum CodingKeys: String, CodingKey {
        case project
        case name
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
    }
}

public struct ProjectRemoveResult: Codable, Sendable, Equatable {
    public var project: String
    public var stopped: [String]
    public var note: String

    public init(project: String = "", stopped: [String] = [], note: String = "") {
        self.project = project
        self.stopped = stopped
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case project
        case stopped
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        stopped = try c.decodeIfPresent([String].self, forKey: .stopped) ?? []
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct ProjectRepo: Codable, Sendable, Equatable {
    public var name: String
    public var path: String
    public var defaultBranch: String

    public init(name: String = "", path: String = "", defaultBranch: String = "") {
        self.name = name
        self.path = path
        self.defaultBranch = defaultBranch
    }

    enum CodingKeys: String, CodingKey {
        case name
        case path
        case defaultBranch = "default_branch"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        defaultBranch = try c.decodeIfPresent(String.self, forKey: .defaultBranch) ?? ""
    }
}

public struct ProjectSummary: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var state: String
    public var counts: [String: Int]
    public var label: String
    public var inbox: Int
    public var group: String

    public init(id: String = "", name: String = "", state: String = "", counts: [String: Int] = [:], label: String = "", inbox: Int = 0, group: String = "") {
        self.id = id
        self.name = name
        self.state = state
        self.counts = counts
        self.label = label
        self.inbox = inbox
        self.group = group
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case state
        case counts
        case label
        case inbox
        case group
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        counts = try c.decodeIfPresent([String: Int].self, forKey: .counts) ?? [:]
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        inbox = try c.decodeIfPresent(Int.self, forKey: .inbox) ?? 0
        group = try c.decodeIfPresent(String.self, forKey: .group) ?? ""
    }
}

public struct ProjectUpdateParams: Codable, Sendable, Equatable {
    public var project: String
    public var name: String?
    public var harness: String?
    public var model: String?
    public var mode: String?
    public var effort: String?
    public var defaultStop: String?
    public var approvals: String?
    public var copyFiles: [String]?
    public var setup: String?
    public var run: String?
    public var teardown: String?
    public var notify: Bool?
    public var commitTrailer: Bool?
    public var sulkyTools: Bool?
    public var agentPrs: String?
    public var agentWorkspaces: String?
    public var maxAgentWorkspaces: Int?
    public var branching: String?
    public var archiveLanded: String?
    public var confirm: Bool

    public init(project: String = "", name: String? = nil, harness: String? = nil, model: String? = nil, mode: String? = nil, effort: String? = nil, defaultStop: String? = nil, approvals: String? = nil, copyFiles: [String]? = nil, setup: String? = nil, run: String? = nil, teardown: String? = nil, notify: Bool? = nil, commitTrailer: Bool? = nil, sulkyTools: Bool? = nil, agentPrs: String? = nil, agentWorkspaces: String? = nil, maxAgentWorkspaces: Int? = nil, branching: String? = nil, archiveLanded: String? = nil, confirm: Bool = false) {
        self.project = project
        self.name = name
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.defaultStop = defaultStop
        self.approvals = approvals
        self.copyFiles = copyFiles
        self.setup = setup
        self.run = run
        self.teardown = teardown
        self.notify = notify
        self.commitTrailer = commitTrailer
        self.sulkyTools = sulkyTools
        self.agentPrs = agentPrs
        self.agentWorkspaces = agentWorkspaces
        self.maxAgentWorkspaces = maxAgentWorkspaces
        self.branching = branching
        self.archiveLanded = archiveLanded
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case project
        case name
        case harness
        case model
        case mode
        case effort
        case defaultStop = "default_stop"
        case approvals
        case copyFiles = "copy_files"
        case setup
        case run
        case teardown
        case notify
        case commitTrailer = "commit_trailer"
        case sulkyTools = "sulky_tools"
        case agentPrs = "agent_prs"
        case agentWorkspaces = "agent_workspaces"
        case maxAgentWorkspaces = "max_agent_workspaces"
        case branching
        case archiveLanded = "archive_landed"
        case confirm
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name)
        harness = try c.decodeIfPresent(String.self, forKey: .harness)
        model = try c.decodeIfPresent(String.self, forKey: .model)
        mode = try c.decodeIfPresent(String.self, forKey: .mode)
        effort = try c.decodeIfPresent(String.self, forKey: .effort)
        defaultStop = try c.decodeIfPresent(String.self, forKey: .defaultStop)
        approvals = try c.decodeIfPresent(String.self, forKey: .approvals)
        copyFiles = try c.decodeIfPresent([String].self, forKey: .copyFiles)
        setup = try c.decodeIfPresent(String.self, forKey: .setup)
        run = try c.decodeIfPresent(String.self, forKey: .run)
        teardown = try c.decodeIfPresent(String.self, forKey: .teardown)
        notify = try c.decodeIfPresent(Bool.self, forKey: .notify)
        commitTrailer = try c.decodeIfPresent(Bool.self, forKey: .commitTrailer)
        sulkyTools = try c.decodeIfPresent(Bool.self, forKey: .sulkyTools)
        agentPrs = try c.decodeIfPresent(String.self, forKey: .agentPrs)
        agentWorkspaces = try c.decodeIfPresent(String.self, forKey: .agentWorkspaces)
        maxAgentWorkspaces = try c.decodeIfPresent(Int.self, forKey: .maxAgentWorkspaces)
        branching = try c.decodeIfPresent(String.self, forKey: .branching)
        archiveLanded = try c.decodeIfPresent(String.self, forKey: .archiveLanded)
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
    }
}

public struct ProjectUsageParams: Codable, Sendable, Equatable {
    public var project: String
    public var since: Int
    public var harness: String
    public var authMode: String
    public var tz: String
    public var days: Int

    public init(project: String = "", since: Int = 0, harness: String = "", authMode: String = "", tz: String = "", days: Int = 0) {
        self.project = project
        self.since = since
        self.harness = harness
        self.authMode = authMode
        self.tz = tz
        self.days = days
    }

    enum CodingKeys: String, CodingKey {
        case project
        case since
        case harness
        case authMode = "auth_mode"
        case tz
        case days
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        authMode = try c.decodeIfPresent(String.self, forKey: .authMode) ?? ""
        tz = try c.decodeIfPresent(String.self, forKey: .tz) ?? ""
        days = try c.decodeIfPresent(Int.self, forKey: .days) ?? 0
    }
}

public struct ProjectUsageResult: Codable, Sendable, Equatable {
    public var project: String
    public var since: Int
    public var rows: [UsageRow]
    public var byModel: [UsageModel]
    public var byWorkspace: [UsageWorkspace]
    public var byDay: [UsageDay]

    public init(project: String = "", since: Int = 0, rows: [UsageRow] = [], byModel: [UsageModel] = [], byWorkspace: [UsageWorkspace] = [], byDay: [UsageDay] = []) {
        self.project = project
        self.since = since
        self.rows = rows
        self.byModel = byModel
        self.byWorkspace = byWorkspace
        self.byDay = byDay
    }

    enum CodingKeys: String, CodingKey {
        case project
        case since
        case rows
        case byModel = "by_model"
        case byWorkspace = "by_workspace"
        case byDay = "by_day"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        rows = try c.decodeIfPresent([UsageRow].self, forKey: .rows) ?? []
        byModel = try c.decodeIfPresent([UsageModel].self, forKey: .byModel) ?? []
        byWorkspace = try c.decodeIfPresent([UsageWorkspace].self, forKey: .byWorkspace) ?? []
        byDay = try c.decodeIfPresent([UsageDay].self, forKey: .byDay) ?? []
    }
}

public struct PromptFrom: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var title: String

    public init(session: String = "", workspace: String = "", title: String = "") {
        self.session = session
        self.workspace = workspace
        self.title = title
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case title
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
    }
}

public struct PruneItem: Codable, Sendable, Equatable {
    public var workspace: String
    public var reason: String
    public var keep: String
    public var stops: Bool
    public var done: Bool
    public var error: String

    public init(workspace: String = "", reason: String = "", keep: String = "", stops: Bool = false, done: Bool = false, error: String = "") {
        self.workspace = workspace
        self.reason = reason
        self.keep = keep
        self.stops = stops
        self.done = done
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case reason
        case keep
        case stops
        case done
        case error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        keep = try c.decodeIfPresent(String.self, forKey: .keep) ?? ""
        stops = try c.decodeIfPresent(Bool.self, forKey: .stops) ?? false
        done = try c.decodeIfPresent(Bool.self, forKey: .done) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct PurgeBranch: Codable, Sendable, Equatable {
    public var repo: String
    public var branch: String
    public var state: String

    public init(repo: String = "", branch: String = "", state: String = "") {
        self.repo = repo
        self.branch = branch
        self.state = state
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case branch
        case state
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
    }
}

public struct PurgeItem: Codable, Sendable, Equatable {
    public var id: String
    public var workspace: String
    public var title: String
    public var archivedAt: Int
    public var runs: Int
    public var branches: [PurgeBranch]
    public var done: Bool
    public var error: String

    public init(id: String = "", workspace: String = "", title: String = "", archivedAt: Int = 0, runs: Int = 0, branches: [PurgeBranch] = [], done: Bool = false, error: String = "") {
        self.id = id
        self.workspace = workspace
        self.title = title
        self.archivedAt = archivedAt
        self.runs = runs
        self.branches = branches
        self.done = done
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case id
        case workspace
        case title
        case archivedAt = "archived_at"
        case runs
        case branches
        case done
        case error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        archivedAt = try c.decodeIfPresent(Int.self, forKey: .archivedAt) ?? 0
        runs = try c.decodeIfPresent(Int.self, forKey: .runs) ?? 0
        branches = try c.decodeIfPresent([PurgeBranch].self, forKey: .branches) ?? []
        done = try c.decodeIfPresent(Bool.self, forKey: .done) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct Question: Codable, Sendable, Equatable {
    public var fields: [QuestionField]
    public var afterTurn: Bool
    public var from: String
    public var server: String
    public var link: QuestionLink?
    public var confirm: Bool
    public var message: String

    public init(fields: [QuestionField] = [], afterTurn: Bool = false, from: String = "", server: String = "", link: QuestionLink? = nil, confirm: Bool = false, message: String = "") {
        self.fields = fields
        self.afterTurn = afterTurn
        self.from = from
        self.server = server
        self.link = link
        self.confirm = confirm
        self.message = message
    }

    enum CodingKeys: String, CodingKey {
        case fields
        case afterTurn = "after_turn"
        case from
        case server
        case link
        case confirm
        case message
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        fields = try c.decodeIfPresent([QuestionField].self, forKey: .fields) ?? []
        afterTurn = try c.decodeIfPresent(Bool.self, forKey: .afterTurn) ?? false
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
        server = try c.decodeIfPresent(String.self, forKey: .server) ?? ""
        link = try c.decodeIfPresent(QuestionLink.self, forKey: .link)
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
    }
}

public struct QuestionField: Codable, Sendable, Equatable {
    public var id: String
    public var kind: String
    public var title: String
    public var question: String
    public var required: Bool
    public var options: [QuestionOption]
    public var other: QuestionOther?

    public init(id: String = "", kind: String = "", title: String = "", question: String = "", required: Bool = false, options: [QuestionOption] = [], other: QuestionOther? = nil) {
        self.id = id
        self.kind = kind
        self.title = title
        self.question = question
        self.required = required
        self.options = options
        self.other = other
    }

    enum CodingKeys: String, CodingKey {
        case id
        case kind
        case title
        case question
        case required
        case options
        case other
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        question = try c.decodeIfPresent(String.self, forKey: .question) ?? ""
        required = try c.decodeIfPresent(Bool.self, forKey: .required) ?? false
        options = try c.decodeIfPresent([QuestionOption].self, forKey: .options) ?? []
        other = try c.decodeIfPresent(QuestionOther.self, forKey: .other)
    }
}

public struct QuestionLink: Codable, Sendable, Equatable {
    public var url: String
    public var host: String
    public var elicitationId: String

    public init(url: String = "", host: String = "", elicitationId: String = "") {
        self.url = url
        self.host = host
        self.elicitationId = elicitationId
    }

    enum CodingKeys: String, CodingKey {
        case url
        case host
        case elicitationId = "elicitation_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        elicitationId = try c.decodeIfPresent(String.self, forKey: .elicitationId) ?? ""
    }
}

public struct QuestionOption: Codable, Sendable, Equatable {
    public var value: String
    public var label: String
    public var description: String
    public var preview: String

    public init(value: String = "", label: String = "", description: String = "", preview: String = "") {
        self.value = value
        self.label = label
        self.description = description
        self.preview = preview
    }

    enum CodingKeys: String, CodingKey {
        case value
        case label
        case description
        case preview
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        value = try c.decodeIfPresent(String.self, forKey: .value) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        preview = try c.decodeIfPresent(String.self, forKey: .preview) ?? ""
    }
}

public struct QuestionOther: Codable, Sendable, Equatable {
    public var id: String
    public var label: String

    public init(id: String = "", label: String = "") {
        self.id = id
        self.label = label
    }

    enum CodingKeys: String, CodingKey {
        case id
        case label
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
    }
}

public struct QueuedPrompt: Codable, Sendable, Equatable {
    public var id: String
    public var text: String
    public var after: String
    public var attachments: Int
    public var queuedAt: Int
    public var queuedFor: Int
    public var from: PromptFrom?

    public init(id: String = "", text: String = "", after: String = "", attachments: Int = 0, queuedAt: Int = 0, queuedFor: Int = 0, from: PromptFrom? = nil) {
        self.id = id
        self.text = text
        self.after = after
        self.attachments = attachments
        self.queuedAt = queuedAt
        self.queuedFor = queuedFor
        self.from = from
    }

    enum CodingKeys: String, CodingKey {
        case id
        case text
        case after
        case attachments
        case queuedAt = "queued_at"
        case queuedFor = "queued_for"
        case from
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        after = try c.decodeIfPresent(String.self, forKey: .after) ?? ""
        attachments = try c.decodeIfPresent(Int.self, forKey: .attachments) ?? 0
        queuedAt = try c.decodeIfPresent(Int.self, forKey: .queuedAt) ?? 0
        queuedFor = try c.decodeIfPresent(Int.self, forKey: .queuedFor) ?? 0
        from = try c.decodeIfPresent(PromptFrom.self, forKey: .from)
    }
}

public struct ReclaimResult: Codable, Sendable, Equatable {
    public var session: Session
    public var restored: Bool
    public var how: String
    public var note: String

    public init(session: Session = Session(), restored: Bool = false, how: String = "", note: String = "") {
        self.session = session
        self.restored = restored
        self.how = how
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case session
        case restored
        case how
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        restored = try c.decodeIfPresent(Bool.self, forKey: .restored) ?? false
        how = try c.decodeIfPresent(String.self, forKey: .how) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct RefChip: Codable, Sendable, Equatable {
    public var name: String
    public var kind: String

    public init(name: String = "", kind: String = "") {
        self.name = name
        self.kind = kind
    }

    enum CodingKeys: String, CodingKey {
        case name
        case kind
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
    }
}

public struct RepoBranches: Codable, Sendable, Equatable {
    public var repo: String
    public var defaultBranch: String
    public var branches: [Branch]
    public var truncated: Bool
    public var error: String
    public var noCommits: Bool

    public init(repo: String = "", defaultBranch: String = "", branches: [Branch] = [], truncated: Bool = false, error: String = "", noCommits: Bool = false) {
        self.repo = repo
        self.defaultBranch = defaultBranch
        self.branches = branches
        self.truncated = truncated
        self.error = error
        self.noCommits = noCommits
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case defaultBranch = "default_branch"
        case branches
        case truncated
        case error
        case noCommits = "no_commits"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        defaultBranch = try c.decodeIfPresent(String.self, forKey: .defaultBranch) ?? ""
        branches = try c.decodeIfPresent([Branch].self, forKey: .branches) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        noCommits = try c.decodeIfPresent(Bool.self, forKey: .noCommits) ?? false
    }
}

public struct RepoCommit: Codable, Sendable, Equatable {
    public var repo: String
    public var commit: String
    public var files: [String]
    public var excluded: [String]
    public var skipped: String

    public init(repo: String = "", commit: String = "", files: [String] = [], excluded: [String] = [], skipped: String = "") {
        self.repo = repo
        self.commit = commit
        self.files = files
        self.excluded = excluded
        self.skipped = skipped
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case commit
        case files
        case excluded
        case skipped
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        commit = try c.decodeIfPresent(String.self, forKey: .commit) ?? ""
        files = try c.decodeIfPresent([String].self, forKey: .files) ?? []
        excluded = try c.decodeIfPresent([String].self, forKey: .excluded) ?? []
        skipped = try c.decodeIfPresent(String.self, forKey: .skipped) ?? ""
    }
}

public struct RepoCommits: Codable, Sendable, Equatable {
    public var repo: String
    public var branch: String
    public var base: String
    public var commits: [BranchCommit]
    public var truncated: Bool
    public var error: String
    public var note: String

    public init(repo: String = "", branch: String = "", base: String = "", commits: [BranchCommit] = [], truncated: Bool = false, error: String = "", note: String = "") {
        self.repo = repo
        self.branch = branch
        self.base = base
        self.commits = commits
        self.truncated = truncated
        self.error = error
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case branch
        case base
        case commits
        case truncated
        case error
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        commits = try c.decodeIfPresent([BranchCommit].self, forKey: .commits) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct RepoDiff: Codable, Sendable, Equatable {
    public var repo: String
    public var path: String
    public var realPath: String
    public var branch: String
    public var base: String
    public var mergeBase: String
    public var files: [String]
    public var untracked: [String]
    public var numstat: [FileStat]
    public var copyFiles: [String]
    public var ahead: Int
    public var behind: Int
    public var behindOrigin: Int
    public var stat: String
    public var patch: String
    public var truncated: Bool
    public var error: String
    public var hunks: [Hunk]
    public var turnLines: [TurnLines]

    public init(repo: String = "", path: String = "", realPath: String = "", branch: String = "", base: String = "", mergeBase: String = "", files: [String] = [], untracked: [String] = [], numstat: [FileStat] = [], copyFiles: [String] = [], ahead: Int = 0, behind: Int = 0, behindOrigin: Int = 0, stat: String = "", patch: String = "", truncated: Bool = false, error: String = "", hunks: [Hunk] = [], turnLines: [TurnLines] = []) {
        self.repo = repo
        self.path = path
        self.realPath = realPath
        self.branch = branch
        self.base = base
        self.mergeBase = mergeBase
        self.files = files
        self.untracked = untracked
        self.numstat = numstat
        self.copyFiles = copyFiles
        self.ahead = ahead
        self.behind = behind
        self.behindOrigin = behindOrigin
        self.stat = stat
        self.patch = patch
        self.truncated = truncated
        self.error = error
        self.hunks = hunks
        self.turnLines = turnLines
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case path
        case realPath = "real_path"
        case branch
        case base
        case mergeBase = "merge_base"
        case files
        case untracked
        case numstat
        case copyFiles = "copy_files"
        case ahead
        case behind
        case behindOrigin = "behind_origin"
        case stat
        case patch
        case truncated
        case error
        case hunks
        case turnLines = "turn_lines"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        realPath = try c.decodeIfPresent(String.self, forKey: .realPath) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        mergeBase = try c.decodeIfPresent(String.self, forKey: .mergeBase) ?? ""
        files = try c.decodeIfPresent([String].self, forKey: .files) ?? []
        untracked = try c.decodeIfPresent([String].self, forKey: .untracked) ?? []
        numstat = try c.decodeIfPresent([FileStat].self, forKey: .numstat) ?? []
        copyFiles = try c.decodeIfPresent([String].self, forKey: .copyFiles) ?? []
        ahead = try c.decodeIfPresent(Int.self, forKey: .ahead) ?? 0
        behind = try c.decodeIfPresent(Int.self, forKey: .behind) ?? 0
        behindOrigin = try c.decodeIfPresent(Int.self, forKey: .behindOrigin) ?? 0
        stat = try c.decodeIfPresent(String.self, forKey: .stat) ?? ""
        patch = try c.decodeIfPresent(String.self, forKey: .patch) ?? ""
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        hunks = try c.decodeIfPresent([Hunk].self, forKey: .hunks) ?? []
        turnLines = try c.decodeIfPresent([TurnLines].self, forKey: .turnLines) ?? []
    }
}

public struct RepoHistory: Codable, Sendable, Equatable {
    public var repo: String
    public var branch: String
    public var base: String
    public var upstream: String
    public var state: String
    public var shallow: Bool
    public var mergeBase: String
    public var aheadBase: Int
    public var behindBase: Int
    public var aheadUpstream: Int?
    public var behindUpstream: Int?
    public var commits: [HistoryCommit]
    public var nextCursor: String
    public var error: String
    public var pr: Int
    public var landedBy: [Attribution]
    public var commitUrl: String
    public var note: String

    public init(repo: String = "", branch: String = "", base: String = "", upstream: String = "", state: String = "", shallow: Bool = false, mergeBase: String = "", aheadBase: Int = 0, behindBase: Int = 0, aheadUpstream: Int? = nil, behindUpstream: Int? = nil, commits: [HistoryCommit] = [], nextCursor: String = "", error: String = "", pr: Int = 0, landedBy: [Attribution] = [], commitUrl: String = "", note: String = "") {
        self.repo = repo
        self.branch = branch
        self.base = base
        self.upstream = upstream
        self.state = state
        self.shallow = shallow
        self.mergeBase = mergeBase
        self.aheadBase = aheadBase
        self.behindBase = behindBase
        self.aheadUpstream = aheadUpstream
        self.behindUpstream = behindUpstream
        self.commits = commits
        self.nextCursor = nextCursor
        self.error = error
        self.pr = pr
        self.landedBy = landedBy
        self.commitUrl = commitUrl
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case branch
        case base
        case upstream
        case state
        case shallow
        case mergeBase = "merge_base"
        case aheadBase = "ahead_base"
        case behindBase = "behind_base"
        case aheadUpstream = "ahead_upstream"
        case behindUpstream = "behind_upstream"
        case commits
        case nextCursor = "next_cursor"
        case error
        case pr
        case landedBy = "landed_by"
        case commitUrl = "commit_url"
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        upstream = try c.decodeIfPresent(String.self, forKey: .upstream) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        shallow = try c.decodeIfPresent(Bool.self, forKey: .shallow) ?? false
        mergeBase = try c.decodeIfPresent(String.self, forKey: .mergeBase) ?? ""
        aheadBase = try c.decodeIfPresent(Int.self, forKey: .aheadBase) ?? 0
        behindBase = try c.decodeIfPresent(Int.self, forKey: .behindBase) ?? 0
        aheadUpstream = try c.decodeIfPresent(Int.self, forKey: .aheadUpstream)
        behindUpstream = try c.decodeIfPresent(Int.self, forKey: .behindUpstream)
        commits = try c.decodeIfPresent([HistoryCommit].self, forKey: .commits) ?? []
        nextCursor = try c.decodeIfPresent(String.self, forKey: .nextCursor) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        pr = try c.decodeIfPresent(Int.self, forKey: .pr) ?? 0
        landedBy = try c.decodeIfPresent([Attribution].self, forKey: .landedBy) ?? []
        commitUrl = try c.decodeIfPresent(String.self, forKey: .commitUrl) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct RepoPR: Codable, Sendable, Equatable {
    public var repo: String
    public var forge: String
    public var number: Int
    public var url: String
    public var state: String
    public var created: Bool
    public var skipped: String
    public var skippedMessage: Message?

    public init(repo: String = "", forge: String = "", number: Int = 0, url: String = "", state: String = "", created: Bool = false, skipped: String = "", skippedMessage: Message? = nil) {
        self.repo = repo
        self.forge = forge
        self.number = number
        self.url = url
        self.state = state
        self.created = created
        self.skipped = skipped
        self.skippedMessage = skippedMessage
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case forge
        case number
        case url
        case state
        case created
        case skipped
        case skippedMessage = "skipped_message"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        forge = try c.decodeIfPresent(String.self, forKey: .forge) ?? ""
        number = try c.decodeIfPresent(Int.self, forKey: .number) ?? 0
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        created = try c.decodeIfPresent(Bool.self, forKey: .created) ?? false
        skipped = try c.decodeIfPresent(String.self, forKey: .skipped) ?? ""
        skippedMessage = try c.decodeIfPresent(Message.self, forKey: .skippedMessage)
    }
}

public struct RestoredRepo: Codable, Sendable, Equatable {
    public var repo: String
    public var how: String
    public var branch: String
    public var oldBranch: String
    public var oldBranchDeleted: Bool
    public var oldBranchUnknown: Bool
    public var base: String
    public var note: String

    public init(repo: String = "", how: String = "", branch: String = "", oldBranch: String = "", oldBranchDeleted: Bool = false, oldBranchUnknown: Bool = false, base: String = "", note: String = "") {
        self.repo = repo
        self.how = how
        self.branch = branch
        self.oldBranch = oldBranch
        self.oldBranchDeleted = oldBranchDeleted
        self.oldBranchUnknown = oldBranchUnknown
        self.base = base
        self.note = note
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case how
        case branch
        case oldBranch = "old_branch"
        case oldBranchDeleted = "old_branch_deleted"
        case oldBranchUnknown = "old_branch_unknown"
        case base
        case note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        how = try c.decodeIfPresent(String.self, forKey: .how) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        oldBranch = try c.decodeIfPresent(String.self, forKey: .oldBranch) ?? ""
        oldBranchDeleted = try c.decodeIfPresent(Bool.self, forKey: .oldBranchDeleted) ?? false
        oldBranchUnknown = try c.decodeIfPresent(Bool.self, forKey: .oldBranchUnknown) ?? false
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

public struct RuleCheck: Codable, Sendable, Equatable {
    public var rule: Int
    public var outcome: String
    public var stop: String

    public init(rule: Int = 0, outcome: String = "", stop: String = "") {
        self.rule = rule
        self.outcome = outcome
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case rule
        case outcome
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rule = try c.decodeIfPresent(Int.self, forKey: .rule) ?? 0
        outcome = try c.decodeIfPresent(String.self, forKey: .outcome) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct SearchHit: Codable, Sendable, Equatable {
    public var sessionId: String
    public var workspace: String
    public var workspaceId: String
    public var archived: Bool
    public var projectId: String
    public var title: String
    public var seq: Int
    public var ts: Int
    public var kind: String
    public var turn: Int
    public var snippet: String
    public var highlights: [SearchRange]

    public init(sessionId: String = "", workspace: String = "", workspaceId: String = "", archived: Bool = false, projectId: String = "", title: String = "", seq: Int = 0, ts: Int = 0, kind: String = "", turn: Int = 0, snippet: String = "", highlights: [SearchRange] = []) {
        self.sessionId = sessionId
        self.workspace = workspace
        self.workspaceId = workspaceId
        self.archived = archived
        self.projectId = projectId
        self.title = title
        self.seq = seq
        self.ts = ts
        self.kind = kind
        self.turn = turn
        self.snippet = snippet
        self.highlights = highlights
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case workspace
        case workspaceId = "workspace_id"
        case archived
        case projectId = "project_id"
        case title
        case seq
        case ts
        case kind
        case turn
        case snippet
        case highlights
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
        projectId = try c.decodeIfPresent(String.self, forKey: .projectId) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        snippet = try c.decodeIfPresent(String.self, forKey: .snippet) ?? ""
        highlights = try c.decodeIfPresent([SearchRange].self, forKey: .highlights) ?? []
    }
}

public struct SearchRange: Codable, Sendable, Equatable {
    public var from: Int
    public var to: Int

    public init(from: Int = 0, to: Int = 0) {
        self.from = from
        self.to = to
    }

    enum CodingKeys: String, CodingKey {
        case from
        case to
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
    }
}

public struct Session: Codable, Sendable, Equatable {
    public var id: String
    public var workspaceId: String
    public var harness: String
    public var harnessVersion: String
    public var adapterVersion: String
    public var model: String
    public var modelName: String
    public var mode: String
    public var effort: String
    public var authMode: String
    public var acpSessionId: String
    public var resumeHint: String
    public var driver: String
    public var state: String
    public var stateSince: Int
    public var lastEventSeq: Int
    public var lastSummary: String
    public var lastError: String
    public var lastErrorMessage: Message?
    public var pid: Int
    public var shimVersion: String
    public var rateLimitResetsAt: Int
    public var promptQueuedFor: Int
    public var promptQueuedAfterTurn: Bool
    public var promptQueued: String
    public var promptsQueued: [QueuedPrompt]
    public var plan: [PlanEntry]
    public var planMarkdown: String
    public var lastPlan: LastPlan?
    public var turnStartedAt: Int
    public var turnTools: Int
    public var turnFiles: Int
    public var contextUsed: Int
    public var contextSize: Int
    public var cost: Double
    public var costCurrency: String
    public var title: String
    public var compactedAt: Int
    public var exitCode: Int?
    public var createdAt: Int
    public var endedAt: Int
    public var notifiedSince: Int
    public var filesRead: Int
    public var stop: String
    public var forkedFrom: String
    public var sharedWith: [String]
    public var warnings: [String]

    public init(id: String = "", workspaceId: String = "", harness: String = "", harnessVersion: String = "", adapterVersion: String = "", model: String = "", modelName: String = "", mode: String = "", effort: String = "", authMode: String = "", acpSessionId: String = "", resumeHint: String = "", driver: String = "", state: String = "", stateSince: Int = 0, lastEventSeq: Int = 0, lastSummary: String = "", lastError: String = "", lastErrorMessage: Message? = nil, pid: Int = 0, shimVersion: String = "", rateLimitResetsAt: Int = 0, promptQueuedFor: Int = 0, promptQueuedAfterTurn: Bool = false, promptQueued: String = "", promptsQueued: [QueuedPrompt] = [], plan: [PlanEntry] = [], planMarkdown: String = "", lastPlan: LastPlan? = nil, turnStartedAt: Int = 0, turnTools: Int = 0, turnFiles: Int = 0, contextUsed: Int = 0, contextSize: Int = 0, cost: Double = 0, costCurrency: String = "", title: String = "", compactedAt: Int = 0, exitCode: Int? = nil, createdAt: Int = 0, endedAt: Int = 0, notifiedSince: Int = 0, filesRead: Int = 0, stop: String = "", forkedFrom: String = "", sharedWith: [String] = [], warnings: [String] = []) {
        self.id = id
        self.workspaceId = workspaceId
        self.harness = harness
        self.harnessVersion = harnessVersion
        self.adapterVersion = adapterVersion
        self.model = model
        self.modelName = modelName
        self.mode = mode
        self.effort = effort
        self.authMode = authMode
        self.acpSessionId = acpSessionId
        self.resumeHint = resumeHint
        self.driver = driver
        self.state = state
        self.stateSince = stateSince
        self.lastEventSeq = lastEventSeq
        self.lastSummary = lastSummary
        self.lastError = lastError
        self.lastErrorMessage = lastErrorMessage
        self.pid = pid
        self.shimVersion = shimVersion
        self.rateLimitResetsAt = rateLimitResetsAt
        self.promptQueuedFor = promptQueuedFor
        self.promptQueuedAfterTurn = promptQueuedAfterTurn
        self.promptQueued = promptQueued
        self.promptsQueued = promptsQueued
        self.plan = plan
        self.planMarkdown = planMarkdown
        self.lastPlan = lastPlan
        self.turnStartedAt = turnStartedAt
        self.turnTools = turnTools
        self.turnFiles = turnFiles
        self.contextUsed = contextUsed
        self.contextSize = contextSize
        self.cost = cost
        self.costCurrency = costCurrency
        self.title = title
        self.compactedAt = compactedAt
        self.exitCode = exitCode
        self.createdAt = createdAt
        self.endedAt = endedAt
        self.notifiedSince = notifiedSince
        self.filesRead = filesRead
        self.stop = stop
        self.forkedFrom = forkedFrom
        self.sharedWith = sharedWith
        self.warnings = warnings
    }

    enum CodingKeys: String, CodingKey {
        case id
        case workspaceId = "workspace_id"
        case harness
        case harnessVersion = "harness_version"
        case adapterVersion = "adapter_version"
        case model
        case modelName = "model_name"
        case mode
        case effort
        case authMode = "auth_mode"
        case acpSessionId = "acp_session_id"
        case resumeHint = "resume_hint"
        case driver
        case state
        case stateSince = "state_since"
        case lastEventSeq = "last_event_seq"
        case lastSummary = "last_summary"
        case lastError = "last_error"
        case lastErrorMessage = "last_error_message"
        case pid
        case shimVersion = "shim_version"
        case rateLimitResetsAt = "rate_limit_resets_at"
        case promptQueuedFor = "prompt_queued_for"
        case promptQueuedAfterTurn = "prompt_queued_after_turn"
        case promptQueued = "prompt_queued"
        case promptsQueued = "prompts_queued"
        case plan
        case planMarkdown = "plan_markdown"
        case lastPlan = "last_plan"
        case turnStartedAt = "turn_started_at"
        case turnTools = "turn_tools"
        case turnFiles = "turn_files"
        case contextUsed = "context_used"
        case contextSize = "context_size"
        case cost
        case costCurrency = "cost_currency"
        case title
        case compactedAt = "compacted_at"
        case exitCode = "exit_code"
        case createdAt = "created_at"
        case endedAt = "ended_at"
        case notifiedSince = "notified_since"
        case filesRead = "files_read"
        case stop
        case forkedFrom = "forked_from"
        case sharedWith = "shared_with"
        case warnings
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        harnessVersion = try c.decodeIfPresent(String.self, forKey: .harnessVersion) ?? ""
        adapterVersion = try c.decodeIfPresent(String.self, forKey: .adapterVersion) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        modelName = try c.decodeIfPresent(String.self, forKey: .modelName) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        authMode = try c.decodeIfPresent(String.self, forKey: .authMode) ?? ""
        acpSessionId = try c.decodeIfPresent(String.self, forKey: .acpSessionId) ?? ""
        resumeHint = try c.decodeIfPresent(String.self, forKey: .resumeHint) ?? ""
        driver = try c.decodeIfPresent(String.self, forKey: .driver) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        stateSince = try c.decodeIfPresent(Int.self, forKey: .stateSince) ?? 0
        lastEventSeq = try c.decodeIfPresent(Int.self, forKey: .lastEventSeq) ?? 0
        lastSummary = try c.decodeIfPresent(String.self, forKey: .lastSummary) ?? ""
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError) ?? ""
        lastErrorMessage = try c.decodeIfPresent(Message.self, forKey: .lastErrorMessage)
        pid = try c.decodeIfPresent(Int.self, forKey: .pid) ?? 0
        shimVersion = try c.decodeIfPresent(String.self, forKey: .shimVersion) ?? ""
        rateLimitResetsAt = try c.decodeIfPresent(Int.self, forKey: .rateLimitResetsAt) ?? 0
        promptQueuedFor = try c.decodeIfPresent(Int.self, forKey: .promptQueuedFor) ?? 0
        promptQueuedAfterTurn = try c.decodeIfPresent(Bool.self, forKey: .promptQueuedAfterTurn) ?? false
        promptQueued = try c.decodeIfPresent(String.self, forKey: .promptQueued) ?? ""
        promptsQueued = try c.decodeIfPresent([QueuedPrompt].self, forKey: .promptsQueued) ?? []
        plan = try c.decodeIfPresent([PlanEntry].self, forKey: .plan) ?? []
        planMarkdown = try c.decodeIfPresent(String.self, forKey: .planMarkdown) ?? ""
        lastPlan = try c.decodeIfPresent(LastPlan.self, forKey: .lastPlan)
        turnStartedAt = try c.decodeIfPresent(Int.self, forKey: .turnStartedAt) ?? 0
        turnTools = try c.decodeIfPresent(Int.self, forKey: .turnTools) ?? 0
        turnFiles = try c.decodeIfPresent(Int.self, forKey: .turnFiles) ?? 0
        contextUsed = try c.decodeIfPresent(Int.self, forKey: .contextUsed) ?? 0
        contextSize = try c.decodeIfPresent(Int.self, forKey: .contextSize) ?? 0
        cost = try c.decodeIfPresent(Double.self, forKey: .cost) ?? 0
        costCurrency = try c.decodeIfPresent(String.self, forKey: .costCurrency) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        compactedAt = try c.decodeIfPresent(Int.self, forKey: .compactedAt) ?? 0
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode)
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
        endedAt = try c.decodeIfPresent(Int.self, forKey: .endedAt) ?? 0
        notifiedSince = try c.decodeIfPresent(Int.self, forKey: .notifiedSince) ?? 0
        filesRead = try c.decodeIfPresent(Int.self, forKey: .filesRead) ?? 0
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        forkedFrom = try c.decodeIfPresent(String.self, forKey: .forkedFrom) ?? ""
        sharedWith = try c.decodeIfPresent([String].self, forKey: .sharedWith) ?? []
        warnings = try c.decodeIfPresent([String].self, forKey: .warnings) ?? []
    }
}

public struct SessionCancelSubagentParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var subagent: String

    public init(session: String = "", workspace: String = "", subagent: String = "") {
        self.session = session
        self.workspace = workspace
        self.subagent = subagent
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case subagent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
    }
}

public struct SessionCommands: Codable, Sendable, Equatable {
    public var sessionId: String
    public var commands: [AgentCommand]

    public init(sessionId: String = "", commands: [AgentCommand] = []) {
        self.sessionId = sessionId
        self.commands = commands
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case commands
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        commands = try c.decodeIfPresent([AgentCommand].self, forKey: .commands) ?? []
    }
}

public struct SessionConfigureParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var model: String
    public var mode: String
    public var effort: String
    public var options: [String: String]
    public var stop: String
    public var confirm: Bool

    public init(session: String = "", workspace: String = "", model: String = "", mode: String = "", effort: String = "", options: [String: String] = [:], stop: String = "", confirm: Bool = false) {
        self.session = session
        self.workspace = workspace
        self.model = model
        self.mode = mode
        self.effort = effort
        self.options = options
        self.stop = stop
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case model
        case mode
        case effort
        case options
        case stop
        case confirm
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        options = try c.decodeIfPresent([String: String].self, forKey: .options) ?? [:]
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
    }
}

public struct SessionConfigureResult: Codable, Sendable, Equatable {
    public var session: Session
    public var options: SessionOptions
    public var warnings: [String]

    public init(session: Session = Session(), options: SessionOptions = SessionOptions(), warnings: [String] = []) {
        self.session = session
        self.options = options
        self.warnings = warnings
    }

    enum CodingKeys: String, CodingKey {
        case session
        case options
        case warnings
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        options = try c.decodeIfPresent(SessionOptions.self, forKey: .options) ?? SessionOptions()
        warnings = try c.decodeIfPresent([String].self, forKey: .warnings) ?? []
    }
}

public struct SessionContextHistoryResult: Codable, Sendable, Equatable {
    public var session: Session
    public var turns: [Turn]
    public var beforeFirst: Bool

    public init(session: Session = Session(), turns: [Turn] = [], beforeFirst: Bool = false) {
        self.session = session
        self.turns = turns
        self.beforeFirst = beforeFirst
    }

    enum CodingKeys: String, CodingKey {
        case session
        case turns
        case beforeFirst = "before_first"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        turns = try c.decodeIfPresent([Turn].self, forKey: .turns) ?? []
        beforeFirst = try c.decodeIfPresent(Bool.self, forKey: .beforeFirst) ?? false
    }
}

public struct SessionEventData: Codable, Sendable, Equatable {
    public var seq: Int
    public var ts: Int
    public var dir: String
    public var method: String
    public var kind: String
    public var summary: String
    public var text: String
    public var turn: Int
    public var messageId: String
    public var toolCallId: String
    public var parent: String
    public var subagent: String
    public var spawns: String
    public var toolKind: String
    public var toolStatus: String
    public var toolTitle: String
    public var spawned: String
    public var attachments: [String]
    public var from: EntryFrom?
    public var files: [Location]
    public var sulky: SulkyCall?
    public var decidedBy: String
    public var rule: String
    public var mcp: String
    public var command: String
    public var cwd: String
    public var exitCode: Int?
    public var startedTs: Int
    public var endedTs: Int

    public init(seq: Int = 0, ts: Int = 0, dir: String = "", method: String = "", kind: String = "", summary: String = "", text: String = "", turn: Int = 0, messageId: String = "", toolCallId: String = "", parent: String = "", subagent: String = "", spawns: String = "", toolKind: String = "", toolStatus: String = "", toolTitle: String = "", spawned: String = "", attachments: [String] = [], from: EntryFrom? = nil, files: [Location] = [], sulky: SulkyCall? = nil, decidedBy: String = "", rule: String = "", mcp: String = "", command: String = "", cwd: String = "", exitCode: Int? = nil, startedTs: Int = 0, endedTs: Int = 0) {
        self.seq = seq
        self.ts = ts
        self.dir = dir
        self.method = method
        self.kind = kind
        self.summary = summary
        self.text = text
        self.turn = turn
        self.messageId = messageId
        self.toolCallId = toolCallId
        self.parent = parent
        self.subagent = subagent
        self.spawns = spawns
        self.toolKind = toolKind
        self.toolStatus = toolStatus
        self.toolTitle = toolTitle
        self.spawned = spawned
        self.attachments = attachments
        self.from = from
        self.files = files
        self.sulky = sulky
        self.decidedBy = decidedBy
        self.rule = rule
        self.mcp = mcp
        self.command = command
        self.cwd = cwd
        self.exitCode = exitCode
        self.startedTs = startedTs
        self.endedTs = endedTs
    }

    enum CodingKeys: String, CodingKey {
        case seq
        case ts
        case dir
        case method
        case kind
        case summary
        case text
        case turn
        case messageId = "message_id"
        case toolCallId = "tool_call_id"
        case parent
        case subagent
        case spawns
        case toolKind = "tool_kind"
        case toolStatus = "tool_status"
        case toolTitle = "tool_title"
        case spawned
        case attachments
        case from
        case files
        case sulky
        case decidedBy = "decided_by"
        case rule
        case mcp
        case command
        case cwd
        case exitCode = "exit_code"
        case startedTs = "started_ts"
        case endedTs = "ended_ts"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        messageId = try c.decodeIfPresent(String.self, forKey: .messageId) ?? ""
        toolCallId = try c.decodeIfPresent(String.self, forKey: .toolCallId) ?? ""
        parent = try c.decodeIfPresent(String.self, forKey: .parent) ?? ""
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
        spawns = try c.decodeIfPresent(String.self, forKey: .spawns) ?? ""
        toolKind = try c.decodeIfPresent(String.self, forKey: .toolKind) ?? ""
        toolStatus = try c.decodeIfPresent(String.self, forKey: .toolStatus) ?? ""
        toolTitle = try c.decodeIfPresent(String.self, forKey: .toolTitle) ?? ""
        spawned = try c.decodeIfPresent(String.self, forKey: .spawned) ?? ""
        attachments = try c.decodeIfPresent([String].self, forKey: .attachments) ?? []
        from = try c.decodeIfPresent(EntryFrom.self, forKey: .from)
        files = try c.decodeIfPresent([Location].self, forKey: .files) ?? []
        sulky = try c.decodeIfPresent(SulkyCall.self, forKey: .sulky)
        decidedBy = try c.decodeIfPresent(String.self, forKey: .decidedBy) ?? ""
        rule = try c.decodeIfPresent(String.self, forKey: .rule) ?? ""
        mcp = try c.decodeIfPresent(String.self, forKey: .mcp) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode)
        startedTs = try c.decodeIfPresent(Int.self, forKey: .startedTs) ?? 0
        endedTs = try c.decodeIfPresent(Int.self, forKey: .endedTs) ?? 0
    }
}

public struct SessionEventsParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var afterSeq: Int
    public var limit: Int

    public init(session: String = "", workspace: String = "", afterSeq: Int = 0, limit: Int = 0) {
        self.session = session
        self.workspace = workspace
        self.afterSeq = afterSeq
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case afterSeq = "after_seq"
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        afterSeq = try c.decodeIfPresent(Int.self, forKey: .afterSeq) ?? 0
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct SessionEventsResult: Codable, Sendable, Equatable {
    public var session: Session
    public var events: [EventRow]

    public init(session: Session = Session(), events: [EventRow] = []) {
        self.session = session
        self.events = events
    }

    enum CodingKeys: String, CodingKey {
        case session
        case events
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        events = try c.decodeIfPresent([EventRow].self, forKey: .events) ?? []
    }
}

public struct SessionFilesReadResult: Codable, Sendable, Equatable {
    public var session: String
    public var files: [FileReadInfo]

    public init(session: String = "", files: [FileReadInfo] = []) {
        self.session = session
        self.files = files
    }

    enum CodingKeys: String, CodingKey {
        case session
        case files
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        files = try c.decodeIfPresent([FileReadInfo].self, forKey: .files) ?? []
    }
}

public struct SessionForkParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var afterTurn: Int
    public var beforeFirst: Bool
    public var files: Bool
    public var filesOnly: Bool
    public var confirm: Bool

    public init(session: String = "", workspace: String = "", afterTurn: Int = 0, beforeFirst: Bool = false, files: Bool = false, filesOnly: Bool = false, confirm: Bool = false) {
        self.session = session
        self.workspace = workspace
        self.afterTurn = afterTurn
        self.beforeFirst = beforeFirst
        self.files = files
        self.filesOnly = filesOnly
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case afterTurn = "after_turn"
        case beforeFirst = "before_first"
        case files
        case filesOnly = "files_only"
        case confirm
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        afterTurn = try c.decodeIfPresent(Int.self, forKey: .afterTurn) ?? 0
        beforeFirst = try c.decodeIfPresent(Bool.self, forKey: .beforeFirst) ?? false
        files = try c.decodeIfPresent(Bool.self, forKey: .files) ?? false
        filesOnly = try c.decodeIfPresent(Bool.self, forKey: .filesOnly) ?? false
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
    }
}

public struct SessionForkResult: Codable, Sendable, Equatable {
    public var session: Session?
    public var method: String
    public var note: String
    public var workspace: Workspace?
    public var restored: [String: [String]]

    public init(session: Session? = nil, method: String = "", note: String = "", workspace: Workspace? = nil, restored: [String: [String]] = [:]) {
        self.session = session
        self.method = method
        self.note = note
        self.workspace = workspace
        self.restored = restored
    }

    enum CodingKeys: String, CodingKey {
        case session
        case method
        case note
        case workspace
        case restored
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session)
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        workspace = try c.decodeIfPresent(Workspace.self, forKey: .workspace)
        restored = try c.decodeIfPresent([String: [String]].self, forKey: .restored) ?? [:]
    }
}

public struct SessionImageParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var seq: Int
    public var src: String

    public init(session: String = "", workspace: String = "", seq: Int = 0, src: String = "") {
        self.session = session
        self.workspace = workspace
        self.seq = seq
        self.src = src
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case seq
        case src
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        src = try c.decodeIfPresent(String.self, forKey: .src) ?? ""
    }
}

public struct SessionImageResult: Codable, Sendable, Equatable {
    public var data: Data
    public var mime: String
    public var size: Int
    public var sha256: String

    public init(data: Data = Data(), mime: String = "", size: Int = 0, sha256: String = "") {
        self.data = data
        self.mime = mime
        self.size = size
        self.sha256 = sha256
    }

    enum CodingKeys: String, CodingKey {
        case data
        case mime
        case size
        case sha256
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
        mime = try c.decodeIfPresent(String.self, forKey: .mime) ?? ""
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
    }
}

public struct SessionOption: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var kind: String
    public var category: String
    public var current: String
    public var values: [OptionValue]

    public init(id: String = "", name: String = "", kind: String = "", category: String = "", current: String = "", values: [OptionValue] = []) {
        self.id = id
        self.name = name
        self.kind = kind
        self.category = category
        self.current = current
        self.values = values
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case kind
        case category
        case current
        case values
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        category = try c.decodeIfPresent(String.self, forKey: .category) ?? ""
        current = try c.decodeIfPresent(String.self, forKey: .current) ?? ""
        values = try c.decodeIfPresent([OptionValue].self, forKey: .values) ?? []
    }
}

public struct SessionOptions: Codable, Sendable, Equatable {
    public var sessionId: String
    public var options: [SessionOption]
    public var guarded: Bool
    public var approvalsOff: Bool
    public var stops: [Stop]
    public var stop: String
    public var byAgent: Bool

    public init(sessionId: String = "", options: [SessionOption] = [], guarded: Bool = false, approvalsOff: Bool = false, stops: [Stop] = [], stop: String = "", byAgent: Bool = false) {
        self.sessionId = sessionId
        self.options = options
        self.guarded = guarded
        self.approvalsOff = approvalsOff
        self.stops = stops
        self.stop = stop
        self.byAgent = byAgent
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case options
        case guarded
        case approvalsOff = "approvals_off"
        case stops
        case stop
        case byAgent = "by_agent"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        options = try c.decodeIfPresent([SessionOption].self, forKey: .options) ?? []
        guarded = try c.decodeIfPresent(Bool.self, forKey: .guarded) ?? false
        approvalsOff = try c.decodeIfPresent(Bool.self, forKey: .approvalsOff) ?? false
        stops = try c.decodeIfPresent([Stop].self, forKey: .stops) ?? []
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        byAgent = try c.decodeIfPresent(Bool.self, forKey: .byAgent) ?? false
    }
}

public struct SessionOutlineParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String

    public init(session: String = "", workspace: String = "") {
        self.session = session
        self.workspace = workspace
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
    }
}

public struct SessionOutlineResult: Codable, Sendable, Equatable {
    public var session: Session
    public var turns: [OutlineTurn]

    public init(session: Session = Session(), turns: [OutlineTurn] = []) {
        self.session = session
        self.turns = turns
    }

    enum CodingKeys: String, CodingKey {
        case session
        case turns
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        turns = try c.decodeIfPresent([OutlineTurn].self, forKey: .turns) ?? []
    }
}

public struct SessionPlan: Codable, Sendable, Equatable {
    public var sessionId: String
    public var plan: [PlanEntry]
    public var planMarkdown: String
    public var lastPlan: LastPlan?

    public init(sessionId: String = "", plan: [PlanEntry] = [], planMarkdown: String = "", lastPlan: LastPlan? = nil) {
        self.sessionId = sessionId
        self.plan = plan
        self.planMarkdown = planMarkdown
        self.lastPlan = lastPlan
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case plan
        case planMarkdown = "plan_markdown"
        case lastPlan = "last_plan"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        plan = try c.decodeIfPresent([PlanEntry].self, forKey: .plan) ?? []
        planMarkdown = try c.decodeIfPresent(String.self, forKey: .planMarkdown) ?? ""
        lastPlan = try c.decodeIfPresent(LastPlan.self, forKey: .lastPlan)
    }
}

public struct SessionPromptParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var text: String
    public var attachments: [Attachment]
    public var afterReset: Bool
    public var afterTurn: Bool
    public var releaseHeld: Bool
    public var from: String

    public init(session: String = "", workspace: String = "", text: String = "", attachments: [Attachment] = [], afterReset: Bool = false, afterTurn: Bool = false, releaseHeld: Bool = false, from: String = "") {
        self.session = session
        self.workspace = workspace
        self.text = text
        self.attachments = attachments
        self.afterReset = afterReset
        self.afterTurn = afterTurn
        self.releaseHeld = releaseHeld
        self.from = from
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case text
        case attachments
        case afterReset = "after_reset"
        case afterTurn = "after_turn"
        case releaseHeld = "release_held"
        case from
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        attachments = try c.decodeIfPresent([Attachment].self, forKey: .attachments) ?? []
        afterReset = try c.decodeIfPresent(Bool.self, forKey: .afterReset) ?? false
        afterTurn = try c.decodeIfPresent(Bool.self, forKey: .afterTurn) ?? false
        releaseHeld = try c.decodeIfPresent(Bool.self, forKey: .releaseHeld) ?? false
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
    }
}

public struct SessionQueued: Codable, Sendable, Equatable {
    public var queuedFor: Int
    public var afterTurn: Bool
    public var text: String
    public var prompts: [QueuedPrompt]

    public init(queuedFor: Int = 0, afterTurn: Bool = false, text: String = "", prompts: [QueuedPrompt] = []) {
        self.queuedFor = queuedFor
        self.afterTurn = afterTurn
        self.text = text
        self.prompts = prompts
    }

    enum CodingKeys: String, CodingKey {
        case queuedFor = "queued_for"
        case afterTurn = "after_turn"
        case text
        case prompts
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        queuedFor = try c.decodeIfPresent(Int.self, forKey: .queuedFor) ?? 0
        afterTurn = try c.decodeIfPresent(Bool.self, forKey: .afterTurn) ?? false
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        prompts = try c.decodeIfPresent([QueuedPrompt].self, forKey: .prompts) ?? []
    }
}

public struct SessionReadTerminalParams: Codable, Sendable, Equatable {
    public var session: String
    public var name: String
    public var lines: Int

    public init(session: String = "", name: String = "", lines: Int = 0) {
        self.session = session
        self.name = name
        self.lines = lines
    }

    enum CodingKeys: String, CodingKey {
        case session
        case name
        case lines
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        lines = try c.decodeIfPresent(Int.self, forKey: .lines) ?? 0
    }
}

public struct SessionReadTerminalResult: Codable, Sendable, Equatable {
    public var workspace: String
    public var terminals: [TerminalInfo]
    public var text: String
    public var lines: Int
    public var truncated: Bool

    public init(workspace: String = "", terminals: [TerminalInfo] = [], text: String = "", lines: Int = 0, truncated: Bool = false) {
        self.workspace = workspace
        self.terminals = terminals
        self.text = text
        self.lines = lines
        self.truncated = truncated
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case terminals
        case text
        case lines
        case truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        terminals = try c.decodeIfPresent([TerminalInfo].self, forKey: .terminals) ?? []
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        lines = try c.decodeIfPresent(Int.self, forKey: .lines) ?? 0
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
}

public struct SessionReport: Codable, Sendable, Equatable {
    public var sessionId: String
    public var contextUsed: Int
    public var contextSize: Int
    public var cost: Double
    public var costCurrency: String
    public var title: String
    public var compactedAt: Int

    public init(sessionId: String = "", contextUsed: Int = 0, contextSize: Int = 0, cost: Double = 0, costCurrency: String = "", title: String = "", compactedAt: Int = 0) {
        self.sessionId = sessionId
        self.contextUsed = contextUsed
        self.contextSize = contextSize
        self.cost = cost
        self.costCurrency = costCurrency
        self.title = title
        self.compactedAt = compactedAt
    }

    enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case contextUsed = "context_used"
        case contextSize = "context_size"
        case cost
        case costCurrency = "cost_currency"
        case title
        case compactedAt = "compacted_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        contextUsed = try c.decodeIfPresent(Int.self, forKey: .contextUsed) ?? 0
        contextSize = try c.decodeIfPresent(Int.self, forKey: .contextSize) ?? 0
        cost = try c.decodeIfPresent(Double.self, forKey: .cost) ?? 0
        costCurrency = try c.decodeIfPresent(String.self, forKey: .costCurrency) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        compactedAt = try c.decodeIfPresent(Int.self, forKey: .compactedAt) ?? 0
    }
}

public struct SessionRequeueParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var id: String
    public var text: String?
    public var before: String?

    public init(session: String = "", workspace: String = "", id: String = "", text: String? = nil, before: String? = nil) {
        self.session = session
        self.workspace = workspace
        self.id = id
        self.text = text
        self.before = before
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case id
        case text
        case before
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text)
        before = try c.decodeIfPresent(String.self, forKey: .before)
    }
}

public struct SessionSearchParams: Codable, Sendable, Equatable {
    public var query: String
    public var project: String
    public var workspace: String
    public var limit: Int
    public var kinds: [String]

    public init(query: String = "", project: String = "", workspace: String = "", limit: Int = 0, kinds: [String] = []) {
        self.query = query
        self.project = project
        self.workspace = workspace
        self.limit = limit
        self.kinds = kinds
    }

    enum CodingKeys: String, CodingKey {
        case query
        case project
        case workspace
        case limit
        case kinds
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        query = try c.decodeIfPresent(String.self, forKey: .query) ?? ""
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
        kinds = try c.decodeIfPresent([String].self, forKey: .kinds) ?? []
    }
}

public struct SessionSearchResult: Codable, Sendable, Equatable {
    public var hits: [SearchHit]

    public init(hits: [SearchHit] = []) {
        self.hits = hits
    }

    enum CodingKeys: String, CodingKey {
        case hits
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hits = try c.decodeIfPresent([SearchHit].self, forKey: .hits) ?? []
    }
}

public struct SessionStartParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var harness: String
    public var model: String
    public var mode: String
    public var effort: String
    public var stop: String
    public var prompt: String
    public var attachments: [Attachment]
    public var afterSetup: Bool

    public init(workspace: String = "", harness: String = "", model: String = "", mode: String = "", effort: String = "", stop: String = "", prompt: String = "", attachments: [Attachment] = [], afterSetup: Bool = false) {
        self.workspace = workspace
        self.harness = harness
        self.model = model
        self.mode = mode
        self.effort = effort
        self.stop = stop
        self.prompt = prompt
        self.attachments = attachments
        self.afterSetup = afterSetup
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case harness
        case model
        case mode
        case effort
        case stop
        case prompt
        case attachments
        case afterSetup = "after_setup"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        attachments = try c.decodeIfPresent([Attachment].self, forKey: .attachments) ?? []
        afterSetup = try c.decodeIfPresent(Bool.self, forKey: .afterSetup) ?? false
    }
}

public struct SessionSubagentsResult: Codable, Sendable, Equatable {
    public var session: Session
    public var subagents: [Subagent]

    public init(session: Session = Session(), subagents: [Subagent] = []) {
        self.session = session
        self.subagents = subagents
    }

    enum CodingKeys: String, CodingKey {
        case session
        case subagents
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        subagents = try c.decodeIfPresent([Subagent].self, forKey: .subagents) ?? []
    }
}

public struct SessionToolOutputParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var toolCallId: String

    public init(session: String = "", workspace: String = "", toolCallId: String = "") {
        self.session = session
        self.workspace = workspace
        self.toolCallId = toolCallId
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case toolCallId = "tool_call_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        toolCallId = try c.decodeIfPresent(String.self, forKey: .toolCallId) ?? ""
    }
}

public struct SessionToolOutputResult: Codable, Sendable, Equatable {
    public var output: String
    public var outputCut: Int

    public init(output: String = "", outputCut: Int = 0) {
        self.output = output
        self.outputCut = outputCut
    }

    enum CodingKeys: String, CodingKey {
        case output
        case outputCut = "output_cut"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        output = try c.decodeIfPresent(String.self, forKey: .output) ?? ""
        outputCut = try c.decodeIfPresent(Int.self, forKey: .outputCut) ?? 0
    }
}

public struct SessionTranscriptParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var limit: Int
    public var beforeSeq: Int
    public var output: Bool
    public var subagent: String

    public init(session: String = "", workspace: String = "", limit: Int = 0, beforeSeq: Int = 0, output: Bool = false, subagent: String = "") {
        self.session = session
        self.workspace = workspace
        self.limit = limit
        self.beforeSeq = beforeSeq
        self.output = output
        self.subagent = subagent
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case limit
        case beforeSeq = "before_seq"
        case output
        case subagent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
        beforeSeq = try c.decodeIfPresent(Int.self, forKey: .beforeSeq) ?? 0
        output = try c.decodeIfPresent(Bool.self, forKey: .output) ?? false
        subagent = try c.decodeIfPresent(String.self, forKey: .subagent) ?? ""
    }
}

public struct SessionTranscriptResult: Codable, Sendable, Equatable {
    public var session: Session
    public var entries: [Entry]
    public var lastSeq: Int
    public var more: Bool
    public var subagent: Subagent?

    public init(session: Session = Session(), entries: [Entry] = [], lastSeq: Int = 0, more: Bool = false, subagent: Subagent? = nil) {
        self.session = session
        self.entries = entries
        self.lastSeq = lastSeq
        self.more = more
        self.subagent = subagent
    }

    enum CodingKeys: String, CodingKey {
        case session
        case entries
        case lastSeq = "last_seq"
        case more
        case subagent
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(Session.self, forKey: .session) ?? Session()
        entries = try c.decodeIfPresent([Entry].self, forKey: .entries) ?? []
        lastSeq = try c.decodeIfPresent(Int.self, forKey: .lastSeq) ?? 0
        more = try c.decodeIfPresent(Bool.self, forKey: .more) ?? false
        subagent = try c.decodeIfPresent(Subagent.self, forKey: .subagent)
    }
}

public struct SessionUnqueueParams: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String
    public var id: String

    public init(session: String = "", workspace: String = "", id: String = "") {
        self.session = session
        self.workspace = workspace
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
    }
}

public struct StateSnapshot: Codable, Sendable, Equatable {
    public var state: String
    public var since: Int
    public var summary: String
    public var lastError: String
    public var ended: Bool
    public var turnStartedAt: Int
    public var turnTools: Int
    public var turnFiles: Int

    public init(state: String = "", since: Int = 0, summary: String = "", lastError: String = "", ended: Bool = false, turnStartedAt: Int = 0, turnTools: Int = 0, turnFiles: Int = 0) {
        self.state = state
        self.since = since
        self.summary = summary
        self.lastError = lastError
        self.ended = ended
        self.turnStartedAt = turnStartedAt
        self.turnTools = turnTools
        self.turnFiles = turnFiles
    }

    enum CodingKeys: String, CodingKey {
        case state
        case since
        case summary
        case lastError = "last_error"
        case ended
        case turnStartedAt = "turn_started_at"
        case turnTools = "turn_tools"
        case turnFiles = "turn_files"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        since = try c.decodeIfPresent(Int.self, forKey: .since) ?? 0
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError) ?? ""
        ended = try c.decodeIfPresent(Bool.self, forKey: .ended) ?? false
        turnStartedAt = try c.decodeIfPresent(Int.self, forKey: .turnStartedAt) ?? 0
        turnTools = try c.decodeIfPresent(Int.self, forKey: .turnTools) ?? 0
        turnFiles = try c.decodeIfPresent(Int.self, forKey: .turnFiles) ?? 0
    }
}

public struct StateSpan: Codable, Sendable, Equatable {
    public var session: String
    public var state: String
    public var from: Int
    public var to: Int

    public init(session: String = "", state: String = "", from: Int = 0, to: Int = 0) {
        self.session = session
        self.state = state
        self.from = from
        self.to = to
    }

    enum CodingKeys: String, CodingKey {
        case session
        case state
        case from
        case to
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        from = try c.decodeIfPresent(Int.self, forKey: .from) ?? 0
        to = try c.decodeIfPresent(Int.self, forKey: .to) ?? 0
    }
}

public struct StatusResult: Codable, Sendable, Equatable {
    public var rev: Int
    public var projects: [ProjectSummary]
    public var rows: [BoardRow]
    public var conflicts: [String: [Conflict]]
    public var gitCheckedAt: Int
    public var recovering: Int

    public init(rev: Int = 0, projects: [ProjectSummary] = [], rows: [BoardRow] = [], conflicts: [String: [Conflict]] = [:], gitCheckedAt: Int = 0, recovering: Int = 0) {
        self.rev = rev
        self.projects = projects
        self.rows = rows
        self.conflicts = conflicts
        self.gitCheckedAt = gitCheckedAt
        self.recovering = recovering
    }

    enum CodingKeys: String, CodingKey {
        case rev
        case projects
        case rows
        case conflicts
        case gitCheckedAt = "git_checked_at"
        case recovering
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
        projects = try c.decodeIfPresent([ProjectSummary].self, forKey: .projects) ?? []
        rows = try c.decodeIfPresent([BoardRow].self, forKey: .rows) ?? []
        conflicts = try c.decodeIfPresent([String: [Conflict]].self, forKey: .conflicts) ?? [:]
        gitCheckedAt = try c.decodeIfPresent(Int.self, forKey: .gitCheckedAt) ?? 0
        recovering = try c.decodeIfPresent(Int.self, forKey: .recovering) ?? 0
    }
}

public struct Stop: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
    public var available: Bool
    public var locked: Bool
    public var mode: String
    public var current: Bool

    public init(id: String = "", name: String = "", available: Bool = false, locked: Bool = false, mode: String = "", current: Bool = false) {
        self.id = id
        self.name = name
        self.available = available
        self.locked = locked
        self.mode = mode
        self.current = current
    }

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case available
        case locked
        case mode
        case current
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        locked = try c.decodeIfPresent(Bool.self, forKey: .locked) ?? false
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        current = try c.decodeIfPresent(Bool.self, forKey: .current) ?? false
    }
}

public struct Subagent: Codable, Sendable, Equatable {
    public var id: String
    public var session: String
    public var task: String
    public var type: String
    public var prompt: String
    public var report: String
    public var status: String
    public var tracked: Bool
    public var startedAt: Int
    public var endedAt: Int
    public var tools: Int
    public var files: [String]
    public var paths: [String]
    public var waiting: String
    public var cancellable: Bool
    public var depth: Int
    public var parent: String
    public var spawn: String
    public var model: String
    public var modelName: String
    public var tokens: TokenUsage?

    public init(id: String = "", session: String = "", task: String = "", type: String = "", prompt: String = "", report: String = "", status: String = "", tracked: Bool = false, startedAt: Int = 0, endedAt: Int = 0, tools: Int = 0, files: [String] = [], paths: [String] = [], waiting: String = "", cancellable: Bool = false, depth: Int = 0, parent: String = "", spawn: String = "", model: String = "", modelName: String = "", tokens: TokenUsage? = nil) {
        self.id = id
        self.session = session
        self.task = task
        self.type = type
        self.prompt = prompt
        self.report = report
        self.status = status
        self.tracked = tracked
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.tools = tools
        self.files = files
        self.paths = paths
        self.waiting = waiting
        self.cancellable = cancellable
        self.depth = depth
        self.parent = parent
        self.spawn = spawn
        self.model = model
        self.modelName = modelName
        self.tokens = tokens
    }

    enum CodingKeys: String, CodingKey {
        case id
        case session
        case task
        case type
        case prompt
        case report
        case status
        case tracked
        case startedAt = "started_at"
        case endedAt = "ended_at"
        case tools
        case files
        case paths
        case waiting
        case cancellable
        case depth
        case parent
        case spawn
        case model
        case modelName = "model_name"
        case tokens
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        task = try c.decodeIfPresent(String.self, forKey: .task) ?? ""
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        report = try c.decodeIfPresent(String.self, forKey: .report) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        tracked = try c.decodeIfPresent(Bool.self, forKey: .tracked) ?? false
        startedAt = try c.decodeIfPresent(Int.self, forKey: .startedAt) ?? 0
        endedAt = try c.decodeIfPresent(Int.self, forKey: .endedAt) ?? 0
        tools = try c.decodeIfPresent(Int.self, forKey: .tools) ?? 0
        files = try c.decodeIfPresent([String].self, forKey: .files) ?? []
        paths = try c.decodeIfPresent([String].self, forKey: .paths) ?? []
        waiting = try c.decodeIfPresent(String.self, forKey: .waiting) ?? ""
        cancellable = try c.decodeIfPresent(Bool.self, forKey: .cancellable) ?? false
        depth = try c.decodeIfPresent(Int.self, forKey: .depth) ?? 0
        parent = try c.decodeIfPresent(String.self, forKey: .parent) ?? ""
        spawn = try c.decodeIfPresent(String.self, forKey: .spawn) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        modelName = try c.decodeIfPresent(String.self, forKey: .modelName) ?? ""
        tokens = try c.decodeIfPresent(TokenUsage.self, forKey: .tokens)
    }
}

public struct SubscribeParams: Codable, Sendable, Equatable {
    public var topics: [String]

    public init(topics: [String] = []) {
        self.topics = topics
    }

    enum CodingKeys: String, CodingKey {
        case topics
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        topics = try c.decodeIfPresent([String].self, forKey: .topics) ?? []
    }
}

public struct SubscribeResult: Codable, Sendable, Equatable {
    public var rev: Int

    public init(rev: Int = 0) {
        self.rev = rev
    }

    enum CodingKeys: String, CodingKey {
        case rev
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rev = try c.decodeIfPresent(Int.self, forKey: .rev) ?? 0
    }
}

public struct SulkyCall: Codable, Sendable, Equatable {
    public var tool: String
    public var input: SulkyInput?
    public var result: String
    public var more: [SulkyCall]

    public init(tool: String = "", input: SulkyInput? = nil, result: String = "", more: [SulkyCall] = []) {
        self.tool = tool
        self.input = input
        self.result = result
        self.more = more
    }

    enum CodingKeys: String, CodingKey {
        case tool
        case input
        case result
        case more
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        input = try c.decodeIfPresent(SulkyInput.self, forKey: .input)
        result = try c.decodeIfPresent(String.self, forKey: .result) ?? ""
        more = try c.decodeIfPresent([SulkyCall].self, forKey: .more) ?? []
    }
}

public struct SulkyInput: Codable, Sendable, Equatable {
    public var prompt: String
    public var harness: String
    public var model: String
    public var effort: String
    public var name: String
    public var base: String
    public var stop: String
    public var workspace: String
    public var text: String
    public var workspaces: [String]
    public var timeoutS: Int
    public var message: String
    public var title: String
    public var body: String
    public var draft: Bool

    public init(prompt: String = "", harness: String = "", model: String = "", effort: String = "", name: String = "", base: String = "", stop: String = "", workspace: String = "", text: String = "", workspaces: [String] = [], timeoutS: Int = 0, message: String = "", title: String = "", body: String = "", draft: Bool = false) {
        self.prompt = prompt
        self.harness = harness
        self.model = model
        self.effort = effort
        self.name = name
        self.base = base
        self.stop = stop
        self.workspace = workspace
        self.text = text
        self.workspaces = workspaces
        self.timeoutS = timeoutS
        self.message = message
        self.title = title
        self.body = body
        self.draft = draft
    }

    enum CodingKeys: String, CodingKey {
        case prompt
        case harness
        case model
        case effort
        case name
        case base
        case stop
        case workspace
        case text
        case workspaces
        case timeoutS = "timeout_s"
        case message
        case title
        case body
        case draft
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        workspaces = try c.decodeIfPresent([String].self, forKey: .workspaces) ?? []
        timeoutS = try c.decodeIfPresent(Int.self, forKey: .timeoutS) ?? 0
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        draft = try c.decodeIfPresent(Bool.self, forKey: .draft) ?? false
    }
}

public struct SystemCheckParams: Codable, Sendable, Equatable {
    public var credentials: Bool

    public init(credentials: Bool = false) {
        self.credentials = credentials
    }

    enum CodingKeys: String, CodingKey {
        case credentials
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        credentials = try c.decodeIfPresent(Bool.self, forKey: .credentials) ?? false
    }
}

public struct SystemCheckResult: Codable, Sendable, Equatable {
    public var daemon: String
    public var api: Int
    public var owner: String
    public var host: String
    public var os: String
    public var arch: String
    public var machineId: String
    public var home: String
    public var uploadMax: Int
    public var uploadQuota: Int
    public var keyStore: KeyStoreInfo?
    public var credentials: [CredentialCheck]
    public var credentialsChecked: Bool
    public var items: [CheckItem]

    public init(daemon: String = "", api: Int = 0, owner: String = "", host: String = "", os: String = "", arch: String = "", machineId: String = "", home: String = "", uploadMax: Int = 0, uploadQuota: Int = 0, keyStore: KeyStoreInfo? = nil, credentials: [CredentialCheck] = [], credentialsChecked: Bool = false, items: [CheckItem] = []) {
        self.daemon = daemon
        self.api = api
        self.owner = owner
        self.host = host
        self.os = os
        self.arch = arch
        self.machineId = machineId
        self.home = home
        self.uploadMax = uploadMax
        self.uploadQuota = uploadQuota
        self.keyStore = keyStore
        self.credentials = credentials
        self.credentialsChecked = credentialsChecked
        self.items = items
    }

    enum CodingKeys: String, CodingKey {
        case daemon
        case api
        case owner
        case host
        case os
        case arch
        case machineId = "machine_id"
        case home
        case uploadMax = "upload_max"
        case uploadQuota = "upload_quota"
        case keyStore = "key_store"
        case credentials
        case credentialsChecked = "credentials_checked"
        case items
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        daemon = try c.decodeIfPresent(String.self, forKey: .daemon) ?? ""
        api = try c.decodeIfPresent(Int.self, forKey: .api) ?? 0
        owner = try c.decodeIfPresent(String.self, forKey: .owner) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        os = try c.decodeIfPresent(String.self, forKey: .os) ?? ""
        arch = try c.decodeIfPresent(String.self, forKey: .arch) ?? ""
        machineId = try c.decodeIfPresent(String.self, forKey: .machineId) ?? ""
        home = try c.decodeIfPresent(String.self, forKey: .home) ?? ""
        uploadMax = try c.decodeIfPresent(Int.self, forKey: .uploadMax) ?? 0
        uploadQuota = try c.decodeIfPresent(Int.self, forKey: .uploadQuota) ?? 0
        keyStore = try c.decodeIfPresent(KeyStoreInfo.self, forKey: .keyStore)
        credentials = try c.decodeIfPresent([CredentialCheck].self, forKey: .credentials) ?? []
        credentialsChecked = try c.decodeIfPresent(Bool.self, forKey: .credentialsChecked) ?? false
        items = try c.decodeIfPresent([CheckItem].self, forKey: .items) ?? []
    }
}

public struct SystemLogLines: Codable, Sendable, Equatable {
    public var followId: String
    public var lines: [String]

    public init(followId: String = "", lines: [String] = []) {
        self.followId = followId
        self.lines = lines
    }

    enum CodingKeys: String, CodingKey {
        case followId = "follow_id"
        case lines
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        followId = try c.decodeIfPresent(String.self, forKey: .followId) ?? ""
        lines = try c.decodeIfPresent([String].self, forKey: .lines) ?? []
    }
}

public struct SystemLogParams: Codable, Sendable, Equatable {
    public var lines: Int
    public var follow: Bool

    public init(lines: Int = 0, follow: Bool = false) {
        self.lines = lines
        self.follow = follow
    }

    enum CodingKeys: String, CodingKey {
        case lines
        case follow
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        lines = try c.decodeIfPresent(Int.self, forKey: .lines) ?? 0
        follow = try c.decodeIfPresent(Bool.self, forKey: .follow) ?? false
    }
}

public struct SystemLogResult: Codable, Sendable, Equatable {
    public var path: String
    public var lines: [String]
    public var truncated: Bool
    public var followId: String

    public init(path: String = "", lines: [String] = [], truncated: Bool = false, followId: String = "") {
        self.path = path
        self.lines = lines
        self.truncated = truncated
        self.followId = followId
    }

    enum CodingKeys: String, CodingKey {
        case path
        case lines
        case truncated
        case followId = "follow_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        lines = try c.decodeIfPresent([String].self, forKey: .lines) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        followId = try c.decodeIfPresent(String.self, forKey: .followId) ?? ""
    }
}

public struct SystemLogStopParams: Codable, Sendable, Equatable {
    public var followId: String

    public init(followId: String = "") {
        self.followId = followId
    }

    enum CodingKeys: String, CodingKey {
        case followId = "follow_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        followId = try c.decodeIfPresent(String.self, forKey: .followId) ?? ""
    }
}

public struct Target: Codable, Sendable, Equatable {
    public var session: String
    public var workspace: String

    public init(session: String = "", workspace: String = "") {
        self.session = session
        self.workspace = workspace
    }

    enum CodingKeys: String, CodingKey {
        case session
        case workspace
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
    }
}

public struct TerminalAttachParams: Codable, Sendable, Equatable {
    public var id: String
    public var offset: Int

    public init(id: String = "", offset: Int = 0) {
        self.id = id
        self.offset = offset
    }

    enum CodingKeys: String, CodingKey {
        case id
        case offset
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
    }
}

public struct TerminalAttachResult: Codable, Sendable, Equatable {
    public var snapshot: Data
    public var offset: Int
    public var nextOffset: Int
    public var startedAt: Int

    public init(snapshot: Data = Data(), offset: Int = 0, nextOffset: Int = 0, startedAt: Int = 0) {
        self.snapshot = snapshot
        self.offset = offset
        self.nextOffset = nextOffset
        self.startedAt = startedAt
    }

    enum CodingKeys: String, CodingKey {
        case snapshot
        case offset
        case nextOffset = "next_offset"
        case startedAt = "started_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        snapshot = try c.decodeIfPresent(Data.self, forKey: .snapshot) ?? Data()
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
        nextOffset = try c.decodeIfPresent(Int.self, forKey: .nextOffset) ?? 0
        startedAt = try c.decodeIfPresent(Int.self, forKey: .startedAt) ?? 0
    }
}

public struct TerminalExit: Codable, Sendable, Equatable {
    public var id: String
    public var code: Int

    public init(id: String = "", code: Int = 0) {
        self.id = id
        self.code = code
    }

    enum CodingKeys: String, CodingKey {
        case id
        case code
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        code = try c.decodeIfPresent(Int.self, forKey: .code) ?? 0
    }
}

public struct TerminalID: Codable, Sendable, Equatable {
    public var id: String

    public init(id: String = "") {
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
    }
}

public struct TerminalInfo: Codable, Sendable, Equatable {
    public var id: String
    public var workspaceId: String
    public var name: String
    public var command: [String]
    public var pid: Int
    public var running: Bool
    public var exitCode: Int?
    public var startedAt: Int
    public var endedAt: Int
    public var title: String

    public init(id: String = "", workspaceId: String = "", name: String = "", command: [String] = [], pid: Int = 0, running: Bool = false, exitCode: Int? = nil, startedAt: Int = 0, endedAt: Int = 0, title: String = "") {
        self.id = id
        self.workspaceId = workspaceId
        self.name = name
        self.command = command
        self.pid = pid
        self.running = running
        self.exitCode = exitCode
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.title = title
    }

    enum CodingKeys: String, CodingKey {
        case id
        case workspaceId = "workspace_id"
        case name
        case command
        case pid
        case running
        case exitCode = "exit_code"
        case startedAt = "started_at"
        case endedAt = "ended_at"
        case title
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        command = try c.decodeIfPresent([String].self, forKey: .command) ?? []
        pid = try c.decodeIfPresent(Int.self, forKey: .pid) ?? 0
        running = try c.decodeIfPresent(Bool.self, forKey: .running) ?? false
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode)
        startedAt = try c.decodeIfPresent(Int.self, forKey: .startedAt) ?? 0
        endedAt = try c.decodeIfPresent(Int.self, forKey: .endedAt) ?? 0
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
    }
}

public struct TerminalOpenParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var name: String
    public var command: String
    public var rows: UInt16
    public var cols: UInt16

    public init(workspace: String = "", name: String = "", command: String = "", rows: UInt16 = 0, cols: UInt16 = 0) {
        self.workspace = workspace
        self.name = name
        self.command = command
        self.rows = rows
        self.cols = cols
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case name
        case command
        case rows
        case cols
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        rows = try c.decodeIfPresent(UInt16.self, forKey: .rows) ?? 0
        cols = try c.decodeIfPresent(UInt16.self, forKey: .cols) ?? 0
    }
}

public struct TerminalOutput: Codable, Sendable, Equatable {
    public var id: String
    public var data: Data
    public var offset: Int

    public init(id: String = "", data: Data = Data(), offset: Int = 0) {
        self.id = id
        self.data = data
        self.offset = offset
    }

    enum CodingKeys: String, CodingKey {
        case id
        case data
        case offset
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
    }
}

public struct TerminalReadResult: Codable, Sendable, Equatable {
    public var output: Data

    public init(output: Data = Data()) {
        self.output = output
    }

    enum CodingKeys: String, CodingKey {
        case output
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        output = try c.decodeIfPresent(Data.self, forKey: .output) ?? Data()
    }
}

public struct TerminalRenameParams: Codable, Sendable, Equatable {
    public var id: String
    public var title: String

    public init(id: String = "", title: String = "") {
        self.id = id
        self.title = title
    }

    enum CodingKeys: String, CodingKey {
        case id
        case title
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
    }
}

public struct TerminalResizeParams: Codable, Sendable, Equatable {
    public var id: String
    public var rows: UInt16
    public var cols: UInt16

    public init(id: String = "", rows: UInt16 = 0, cols: UInt16 = 0) {
        self.id = id
        self.rows = rows
        self.cols = cols
    }

    enum CodingKeys: String, CodingKey {
        case id
        case rows
        case cols
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        rows = try c.decodeIfPresent(UInt16.self, forKey: .rows) ?? 0
        cols = try c.decodeIfPresent(UInt16.self, forKey: .cols) ?? 0
    }
}

public struct TerminalResizeResult: Codable, Sendable, Equatable {
    public var rows: UInt16
    public var cols: UInt16

    public init(rows: UInt16 = 0, cols: UInt16 = 0) {
        self.rows = rows
        self.cols = cols
    }

    enum CodingKeys: String, CodingKey {
        case rows
        case cols
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        rows = try c.decodeIfPresent(UInt16.self, forKey: .rows) ?? 0
        cols = try c.decodeIfPresent(UInt16.self, forKey: .cols) ?? 0
    }
}

public struct TerminalWriteParams: Codable, Sendable, Equatable {
    public var id: String
    public var data: Data

    public init(id: String = "", data: Data = Data()) {
        self.id = id
        self.data = data
    }

    enum CodingKeys: String, CodingKey {
        case id
        case data
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
    }
}

public struct TokenUsage: Codable, Sendable, Equatable {
    public var inputTokens: Int
    public var outputTokens: Int
    public var thoughtTokens: Int
    public var cachedReadTokens: Int
    public var cachedWriteTokens: Int
    public var totalTokens: Int

    public init(inputTokens: Int = 0, outputTokens: Int = 0, thoughtTokens: Int = 0, cachedReadTokens: Int = 0, cachedWriteTokens: Int = 0, totalTokens: Int = 0) {
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.thoughtTokens = thoughtTokens
        self.cachedReadTokens = cachedReadTokens
        self.cachedWriteTokens = cachedWriteTokens
        self.totalTokens = totalTokens
    }

    enum CodingKeys: String, CodingKey {
        case inputTokens
        case outputTokens
        case thoughtTokens
        case cachedReadTokens
        case cachedWriteTokens
        case totalTokens
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
        cachedReadTokens = try c.decodeIfPresent(Int.self, forKey: .cachedReadTokens) ?? 0
        cachedWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cachedWriteTokens) ?? 0
        totalTokens = try c.decodeIfPresent(Int.self, forKey: .totalTokens) ?? 0
    }
}

public struct Turn: Codable, Sendable, Equatable {
    public var seq: Int
    public var ts: Int
    public var startedAt: Int
    public var startSeq: Int
    public var contextUsed: Int
    public var contextSize: Int
    public var cost: Double
    public var costCurrency: String
    public var files: Int
    public var tools: Int
    public var inputTokens: Int
    public var outputTokens: Int
    public var cacheReadTokens: Int
    public var cacheWriteTokens: Int
    public var thoughtTokens: Int
    public var shared: Bool

    public init(seq: Int = 0, ts: Int = 0, startedAt: Int = 0, startSeq: Int = 0, contextUsed: Int = 0, contextSize: Int = 0, cost: Double = 0, costCurrency: String = "", files: Int = 0, tools: Int = 0, inputTokens: Int = 0, outputTokens: Int = 0, cacheReadTokens: Int = 0, cacheWriteTokens: Int = 0, thoughtTokens: Int = 0, shared: Bool = false) {
        self.seq = seq
        self.ts = ts
        self.startedAt = startedAt
        self.startSeq = startSeq
        self.contextUsed = contextUsed
        self.contextSize = contextSize
        self.cost = cost
        self.costCurrency = costCurrency
        self.files = files
        self.tools = tools
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.thoughtTokens = thoughtTokens
        self.shared = shared
    }

    enum CodingKeys: String, CodingKey {
        case seq
        case ts
        case startedAt = "started_at"
        case startSeq = "start_seq"
        case contextUsed = "context_used"
        case contextSize = "context_size"
        case cost
        case costCurrency = "cost_currency"
        case files
        case tools
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cacheReadTokens = "cache_read_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case thoughtTokens = "thought_tokens"
        case shared
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        ts = try c.decodeIfPresent(Int.self, forKey: .ts) ?? 0
        startedAt = try c.decodeIfPresent(Int.self, forKey: .startedAt) ?? 0
        startSeq = try c.decodeIfPresent(Int.self, forKey: .startSeq) ?? 0
        contextUsed = try c.decodeIfPresent(Int.self, forKey: .contextUsed) ?? 0
        contextSize = try c.decodeIfPresent(Int.self, forKey: .contextSize) ?? 0
        cost = try c.decodeIfPresent(Double.self, forKey: .cost) ?? 0
        costCurrency = try c.decodeIfPresent(String.self, forKey: .costCurrency) ?? ""
        files = try c.decodeIfPresent(Int.self, forKey: .files) ?? 0
        tools = try c.decodeIfPresent(Int.self, forKey: .tools) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        cacheReadTokens = try c.decodeIfPresent(Int.self, forKey: .cacheReadTokens) ?? 0
        cacheWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cacheWriteTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
        shared = try c.decodeIfPresent(Bool.self, forKey: .shared) ?? false
    }
}

public struct TurnLines: Codable, Sendable, Equatable {
    public var path: String
    public var turn: Int
    public var session: String
    public var added: Int
    public var deleted: Int

    public init(path: String = "", turn: Int = 0, session: String = "", added: Int = 0, deleted: Int = 0) {
        self.path = path
        self.turn = turn
        self.session = session
        self.added = added
        self.deleted = deleted
    }

    enum CodingKeys: String, CodingKey {
        case path
        case turn
        case session
        case added
        case deleted
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        deleted = try c.decodeIfPresent(Int.self, forKey: .deleted) ?? 0
    }
}

public struct TurnRef: Codable, Sendable, Equatable {
    public var seq: Int
    public var session: String

    public init(seq: Int = 0, session: String = "") {
        self.seq = seq
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case seq
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decodeIfPresent(Int.self, forKey: .seq) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct UploadAbortParams: Codable, Sendable, Equatable {
    public var id: String

    public init(id: String = "") {
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
    }
}

public struct UploadBeginParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var name: String
    public var size: Int
    public var sha256: String

    public init(workspace: String = "", name: String = "", size: Int = 0, sha256: String = "") {
        self.workspace = workspace
        self.name = name
        self.size = size
        self.sha256 = sha256
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case name
        case size
        case sha256
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
    }
}

public struct UploadBeginResult: Codable, Sendable, Equatable {
    public var id: String
    public var chunk: Int
    public var max: Int
    public var free: Int

    public init(id: String = "", chunk: Int = 0, max: Int = 0, free: Int = 0) {
        self.id = id
        self.chunk = chunk
        self.max = max
        self.free = free
    }

    enum CodingKeys: String, CodingKey {
        case id
        case chunk
        case max
        case free
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        chunk = try c.decodeIfPresent(Int.self, forKey: .chunk) ?? 0
        max = try c.decodeIfPresent(Int.self, forKey: .max) ?? 0
        free = try c.decodeIfPresent(Int.self, forKey: .free) ?? 0
    }
}

public struct UploadCommitParams: Codable, Sendable, Equatable {
    public var id: String

    public init(id: String = "") {
        self.id = id
    }

    enum CodingKeys: String, CodingKey {
        case id
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
    }
}

public struct UploadCommitResult: Codable, Sendable, Equatable {
    public var path: String
    public var relative: String
    public var name: String
    public var size: Int

    public init(path: String = "", relative: String = "", name: String = "", size: Int = 0) {
        self.path = path
        self.relative = relative
        self.name = name
        self.size = size
    }

    enum CodingKeys: String, CodingKey {
        case path
        case relative
        case name
        case size
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        relative = try c.decodeIfPresent(String.self, forKey: .relative) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
    }
}

public struct UploadDeleteParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var name: String

    public init(workspace: String = "", name: String = "") {
        self.workspace = workspace
        self.name = name
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case name
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
    }
}

public struct UploadPutParams: Codable, Sendable, Equatable {
    public var id: String
    public var offset: Int
    public var data: Data

    public init(id: String = "", offset: Int = 0, data: Data = Data()) {
        self.id = id
        self.offset = offset
        self.data = data
    }

    enum CodingKeys: String, CodingKey {
        case id
        case offset
        case data
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
    }
}

public struct UploadPutResult: Codable, Sendable, Equatable {
    public var received: Int

    public init(received: Int = 0) {
        self.received = received
    }

    enum CodingKeys: String, CodingKey {
        case received
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        received = try c.decodeIfPresent(Int.self, forKey: .received) ?? 0
    }
}

public struct UsageDay: Codable, Sendable, Equatable {
    public var day: String
    public var turns: Int
    public var inputTokens: Int
    public var outputTokens: Int
    public var cacheReadTokens: Int
    public var cacheWriteTokens: Int
    public var thoughtTokens: Int

    public init(day: String = "", turns: Int = 0, inputTokens: Int = 0, outputTokens: Int = 0, cacheReadTokens: Int = 0, cacheWriteTokens: Int = 0, thoughtTokens: Int = 0) {
        self.day = day
        self.turns = turns
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.thoughtTokens = thoughtTokens
    }

    enum CodingKeys: String, CodingKey {
        case day
        case turns
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cacheReadTokens = "cache_read_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case thoughtTokens = "thought_tokens"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        day = try c.decodeIfPresent(String.self, forKey: .day) ?? ""
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        cacheReadTokens = try c.decodeIfPresent(Int.self, forKey: .cacheReadTokens) ?? 0
        cacheWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cacheWriteTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
    }
}

public struct UsageModel: Codable, Sendable, Equatable {
    public var model: String
    public var harness: String
    public var authMode: String
    public var turns: Int
    public var inputTokens: Int
    public var outputTokens: Int
    public var cacheReadTokens: Int
    public var cacheWriteTokens: Int
    public var thoughtTokens: Int
    public var genTokens: Int
    public var genMs: Int
    public var contextPeak: Int
    public var contextSize: Int

    public init(model: String = "", harness: String = "", authMode: String = "", turns: Int = 0, inputTokens: Int = 0, outputTokens: Int = 0, cacheReadTokens: Int = 0, cacheWriteTokens: Int = 0, thoughtTokens: Int = 0, genTokens: Int = 0, genMs: Int = 0, contextPeak: Int = 0, contextSize: Int = 0) {
        self.model = model
        self.harness = harness
        self.authMode = authMode
        self.turns = turns
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.thoughtTokens = thoughtTokens
        self.genTokens = genTokens
        self.genMs = genMs
        self.contextPeak = contextPeak
        self.contextSize = contextSize
    }

    enum CodingKeys: String, CodingKey {
        case model
        case harness
        case authMode = "auth_mode"
        case turns
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cacheReadTokens = "cache_read_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case thoughtTokens = "thought_tokens"
        case genTokens = "gen_tokens"
        case genMs = "gen_ms"
        case contextPeak = "context_peak"
        case contextSize = "context_size"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        authMode = try c.decodeIfPresent(String.self, forKey: .authMode) ?? ""
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        cacheReadTokens = try c.decodeIfPresent(Int.self, forKey: .cacheReadTokens) ?? 0
        cacheWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cacheWriteTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
        genTokens = try c.decodeIfPresent(Int.self, forKey: .genTokens) ?? 0
        genMs = try c.decodeIfPresent(Int.self, forKey: .genMs) ?? 0
        contextPeak = try c.decodeIfPresent(Int.self, forKey: .contextPeak) ?? 0
        contextSize = try c.decodeIfPresent(Int.self, forKey: .contextSize) ?? 0
    }
}

public struct UsageRow: Codable, Sendable, Equatable {
    public var harness: String
    public var authMode: String
    public var currency: String
    public var sessions: Int
    public var costed: Int
    public var cost: Double
    public var turns: Int
    public var inputTokens: Int
    public var outputTokens: Int
    public var cacheReadTokens: Int
    public var cacheWriteTokens: Int
    public var thoughtTokens: Int
    public var genTokens: Int
    public var genMs: Int
    public var contextPeak: Int
    public var contextSize: Int

    public init(harness: String = "", authMode: String = "", currency: String = "", sessions: Int = 0, costed: Int = 0, cost: Double = 0, turns: Int = 0, inputTokens: Int = 0, outputTokens: Int = 0, cacheReadTokens: Int = 0, cacheWriteTokens: Int = 0, thoughtTokens: Int = 0, genTokens: Int = 0, genMs: Int = 0, contextPeak: Int = 0, contextSize: Int = 0) {
        self.harness = harness
        self.authMode = authMode
        self.currency = currency
        self.sessions = sessions
        self.costed = costed
        self.cost = cost
        self.turns = turns
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.thoughtTokens = thoughtTokens
        self.genTokens = genTokens
        self.genMs = genMs
        self.contextPeak = contextPeak
        self.contextSize = contextSize
    }

    enum CodingKeys: String, CodingKey {
        case harness
        case authMode = "auth_mode"
        case currency
        case sessions
        case costed
        case cost
        case turns
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cacheReadTokens = "cache_read_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case thoughtTokens = "thought_tokens"
        case genTokens = "gen_tokens"
        case genMs = "gen_ms"
        case contextPeak = "context_peak"
        case contextSize = "context_size"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        authMode = try c.decodeIfPresent(String.self, forKey: .authMode) ?? ""
        currency = try c.decodeIfPresent(String.self, forKey: .currency) ?? ""
        sessions = try c.decodeIfPresent(Int.self, forKey: .sessions) ?? 0
        costed = try c.decodeIfPresent(Int.self, forKey: .costed) ?? 0
        cost = try c.decodeIfPresent(Double.self, forKey: .cost) ?? 0
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        cacheReadTokens = try c.decodeIfPresent(Int.self, forKey: .cacheReadTokens) ?? 0
        cacheWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cacheWriteTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
        genTokens = try c.decodeIfPresent(Int.self, forKey: .genTokens) ?? 0
        genMs = try c.decodeIfPresent(Int.self, forKey: .genMs) ?? 0
        contextPeak = try c.decodeIfPresent(Int.self, forKey: .contextPeak) ?? 0
        contextSize = try c.decodeIfPresent(Int.self, forKey: .contextSize) ?? 0
    }
}

public struct UsageWorkspace: Codable, Sendable, Equatable {
    public var workspace: String
    public var workspaceId: String
    public var turns: Int
    public var inputTokens: Int
    public var outputTokens: Int
    public var cacheReadTokens: Int
    public var cacheWriteTokens: Int
    public var thoughtTokens: Int
    public var turnSeconds: Int

    public init(workspace: String = "", workspaceId: String = "", turns: Int = 0, inputTokens: Int = 0, outputTokens: Int = 0, cacheReadTokens: Int = 0, cacheWriteTokens: Int = 0, thoughtTokens: Int = 0, turnSeconds: Int = 0) {
        self.workspace = workspace
        self.workspaceId = workspaceId
        self.turns = turns
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.thoughtTokens = thoughtTokens
        self.turnSeconds = turnSeconds
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case workspaceId = "workspace_id"
        case turns
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cacheReadTokens = "cache_read_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case thoughtTokens = "thought_tokens"
        case turnSeconds = "turn_seconds"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        workspaceId = try c.decodeIfPresent(String.self, forKey: .workspaceId) ?? ""
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        cacheReadTokens = try c.decodeIfPresent(Int.self, forKey: .cacheReadTokens) ?? 0
        cacheWriteTokens = try c.decodeIfPresent(Int.self, forKey: .cacheWriteTokens) ?? 0
        thoughtTokens = try c.decodeIfPresent(Int.self, forKey: .thoughtTokens) ?? 0
        turnSeconds = try c.decodeIfPresent(Int.self, forKey: .turnSeconds) ?? 0
    }
}

public struct VersionResult: Codable, Sendable, Equatable {
    public var api: Int
    public var apiMin: Int
    public var daemon: String
    public var methods: [String]
    public var recovering: Int
    public var machineId: String
    public var home: String

    public init(api: Int = 0, apiMin: Int = 0, daemon: String = "", methods: [String] = [], recovering: Int = 0, machineId: String = "", home: String = "") {
        self.api = api
        self.apiMin = apiMin
        self.daemon = daemon
        self.methods = methods
        self.recovering = recovering
        self.machineId = machineId
        self.home = home
    }

    enum CodingKeys: String, CodingKey {
        case api
        case apiMin = "api_min"
        case daemon
        case methods
        case recovering
        case machineId = "machine_id"
        case home
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        api = try c.decodeIfPresent(Int.self, forKey: .api) ?? 0
        apiMin = try c.decodeIfPresent(Int.self, forKey: .apiMin) ?? 0
        daemon = try c.decodeIfPresent(String.self, forKey: .daemon) ?? ""
        methods = try c.decodeIfPresent([String].self, forKey: .methods) ?? []
        recovering = try c.decodeIfPresent(Int.self, forKey: .recovering) ?? 0
        machineId = try c.decodeIfPresent(String.self, forKey: .machineId) ?? ""
        home = try c.decodeIfPresent(String.self, forKey: .home) ?? ""
    }
}

public struct Workspace: Codable, Sendable, Equatable {
    public var id: String
    public var projectId: String
    public var name: String
    public var kind: String
    public var path: String
    public var portBase: Int
    public var state: String
    public var stateDetail: String
    public var stateMessage: Message?
    public var stateSince: Int
    public var createdAt: Int
    public var archivedAt: Int
    public var repos: [WorkspaceRepo]
    public var startPending: Bool
    public var title: String
    public var titleByPerson: Bool
    public var start: WorkspaceStart?
    public var spawnedBy: String
    public var spawnedByWorkspace: String
    public var restoredFrom: String
    public var archivedBy: String
    public var branchAuto: Bool

    public init(id: String = "", projectId: String = "", name: String = "", kind: String = "", path: String = "", portBase: Int = 0, state: String = "", stateDetail: String = "", stateMessage: Message? = nil, stateSince: Int = 0, createdAt: Int = 0, archivedAt: Int = 0, repos: [WorkspaceRepo] = [], startPending: Bool = false, title: String = "", titleByPerson: Bool = false, start: WorkspaceStart? = nil, spawnedBy: String = "", spawnedByWorkspace: String = "", restoredFrom: String = "", archivedBy: String = "", branchAuto: Bool = false) {
        self.id = id
        self.projectId = projectId
        self.name = name
        self.kind = kind
        self.path = path
        self.portBase = portBase
        self.state = state
        self.stateDetail = stateDetail
        self.stateMessage = stateMessage
        self.stateSince = stateSince
        self.createdAt = createdAt
        self.archivedAt = archivedAt
        self.repos = repos
        self.startPending = startPending
        self.title = title
        self.titleByPerson = titleByPerson
        self.start = start
        self.spawnedBy = spawnedBy
        self.spawnedByWorkspace = spawnedByWorkspace
        self.restoredFrom = restoredFrom
        self.archivedBy = archivedBy
        self.branchAuto = branchAuto
    }

    enum CodingKeys: String, CodingKey {
        case id
        case projectId = "project_id"
        case name
        case kind
        case path
        case portBase = "port_base"
        case state
        case stateDetail = "state_detail"
        case stateMessage = "state_message"
        case stateSince = "state_since"
        case createdAt = "created_at"
        case archivedAt = "archived_at"
        case repos
        case startPending = "start_pending"
        case title
        case titleByPerson = "title_by_person"
        case start
        case spawnedBy = "spawned_by"
        case spawnedByWorkspace = "spawned_by_workspace"
        case restoredFrom = "restored_from"
        case archivedBy = "archived_by"
        case branchAuto = "branch_auto"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        projectId = try c.decodeIfPresent(String.self, forKey: .projectId) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        portBase = try c.decodeIfPresent(Int.self, forKey: .portBase) ?? 0
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        stateDetail = try c.decodeIfPresent(String.self, forKey: .stateDetail) ?? ""
        stateMessage = try c.decodeIfPresent(Message.self, forKey: .stateMessage)
        stateSince = try c.decodeIfPresent(Int.self, forKey: .stateSince) ?? 0
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
        archivedAt = try c.decodeIfPresent(Int.self, forKey: .archivedAt) ?? 0
        repos = try c.decodeIfPresent([WorkspaceRepo].self, forKey: .repos) ?? []
        startPending = try c.decodeIfPresent(Bool.self, forKey: .startPending) ?? false
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        titleByPerson = try c.decodeIfPresent(Bool.self, forKey: .titleByPerson) ?? false
        start = try c.decodeIfPresent(WorkspaceStart.self, forKey: .start)
        spawnedBy = try c.decodeIfPresent(String.self, forKey: .spawnedBy) ?? ""
        spawnedByWorkspace = try c.decodeIfPresent(String.self, forKey: .spawnedByWorkspace) ?? ""
        restoredFrom = try c.decodeIfPresent(String.self, forKey: .restoredFrom) ?? ""
        archivedBy = try c.decodeIfPresent(String.self, forKey: .archivedBy) ?? ""
        branchAuto = try c.decodeIfPresent(Bool.self, forKey: .branchAuto) ?? false
    }
}

public struct WorkspaceAcceptProposalParams: Codable, Sendable, Equatable {
    public var proposal: String
    public var harness: String
    public var model: String
    public var effort: String
    public var name: String
    public var stop: String

    public init(proposal: String = "", harness: String = "", model: String = "", effort: String = "", name: String = "", stop: String = "") {
        self.proposal = proposal
        self.harness = harness
        self.model = model
        self.effort = effort
        self.name = name
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case proposal
        case harness
        case model
        case effort
        case name
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        proposal = try c.decodeIfPresent(String.self, forKey: .proposal) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct WorkspaceAcceptProposalsItem: Codable, Sendable, Equatable {
    public var proposal: String
    public var workspace: String
    public var done: Bool
    public var error: String
    public var errorMessage: Message?

    public init(proposal: String = "", workspace: String = "", done: Bool = false, error: String = "", errorMessage: Message? = nil) {
        self.proposal = proposal
        self.workspace = workspace
        self.done = done
        self.error = error
        self.errorMessage = errorMessage
    }

    enum CodingKeys: String, CodingKey {
        case proposal
        case workspace
        case done
        case error
        case errorMessage = "error_message"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        proposal = try c.decodeIfPresent(String.self, forKey: .proposal) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        done = try c.decodeIfPresent(Bool.self, forKey: .done) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        errorMessage = try c.decodeIfPresent(Message.self, forKey: .errorMessage)
    }
}

public struct WorkspaceAcceptProposalsParams: Codable, Sendable, Equatable {
    public var proposals: [String]
    public var from: String

    public init(proposals: [String] = [], from: String = "") {
        self.proposals = proposals
        self.from = from
    }

    enum CodingKeys: String, CodingKey {
        case proposals
        case from
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        proposals = try c.decodeIfPresent([String].self, forKey: .proposals) ?? []
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
    }
}

public struct WorkspaceAcceptProposalsResult: Codable, Sendable, Equatable {
    public var items: [WorkspaceAcceptProposalsItem]

    public init(items: [WorkspaceAcceptProposalsItem] = []) {
        self.items = items
    }

    enum CodingKeys: String, CodingKey {
        case items
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        items = try c.decodeIfPresent([WorkspaceAcceptProposalsItem].self, forKey: .items) ?? []
    }
}

public struct WorkspaceArchiveCheckResult: Codable, Sendable, Equatable {
    public var checks: [ArchiveCheck]

    public init(checks: [ArchiveCheck] = []) {
        self.checks = checks
    }

    enum CodingKeys: String, CodingKey {
        case checks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        checks = try c.decodeIfPresent([ArchiveCheck].self, forKey: .checks) ?? []
    }
}

public struct WorkspaceArchiveParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var force: Bool
    public var deleteBranch: Bool
    public var stop: Bool

    public init(workspace: String = "", force: Bool = false, deleteBranch: Bool = false, stop: Bool = false) {
        self.workspace = workspace
        self.force = force
        self.deleteBranch = deleteBranch
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case force
        case deleteBranch = "delete_branch"
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        force = try c.decodeIfPresent(Bool.self, forKey: .force) ?? false
        deleteBranch = try c.decodeIfPresent(Bool.self, forKey: .deleteBranch) ?? false
        stop = try c.decodeIfPresent(Bool.self, forKey: .stop) ?? false
    }
}

public struct WorkspaceArchiveResult: Codable, Sendable, Equatable {
    public var teardown: String
    public var stopped: String
    public var main: String

    public init(teardown: String = "", stopped: String = "", main: String = "") {
        self.teardown = teardown
        self.stopped = stopped
        self.main = main
    }

    enum CodingKeys: String, CodingKey {
        case teardown
        case stopped
        case main
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        teardown = try c.decodeIfPresent(String.self, forKey: .teardown) ?? ""
        stopped = try c.decodeIfPresent(String.self, forKey: .stopped) ?? ""
        main = try c.decodeIfPresent(String.self, forKey: .main) ?? ""
    }
}

public struct WorkspaceBlobParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var path: String
    public var offset: Int
    public var length: Int
    public var commit: String
    public var turn: Int
    public var session: String

    public init(workspace: String = "", repo: String = "", path: String = "", offset: Int = 0, length: Int = 0, commit: String = "", turn: Int = 0, session: String = "") {
        self.workspace = workspace
        self.repo = repo
        self.path = path
        self.offset = offset
        self.length = length
        self.commit = commit
        self.turn = turn
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case path
        case offset
        case length
        case commit
        case turn
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
        length = try c.decodeIfPresent(Int.self, forKey: .length) ?? 0
        commit = try c.decodeIfPresent(String.self, forKey: .commit) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct WorkspaceBlobResult: Codable, Sendable, Equatable {
    public var repo: String
    public var path: String
    public var offset: Int
    public var length: Int
    public var data: Data
    public var size: Int
    public var mtime: Int
    public var sha256: String

    public init(repo: String = "", path: String = "", offset: Int = 0, length: Int = 0, data: Data = Data(), size: Int = 0, mtime: Int = 0, sha256: String = "") {
        self.repo = repo
        self.path = path
        self.offset = offset
        self.length = length
        self.data = data
        self.size = size
        self.mtime = mtime
        self.sha256 = sha256
    }

    enum CodingKeys: String, CodingKey {
        case repo
        case path
        case offset
        case length
        case data
        case size
        case mtime
        case sha256
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        offset = try c.decodeIfPresent(Int.self, forKey: .offset) ?? 0
        length = try c.decodeIfPresent(Int.self, forKey: .length) ?? 0
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
        size = try c.decodeIfPresent(Int.self, forKey: .size) ?? 0
        mtime = try c.decodeIfPresent(Int.self, forKey: .mtime) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
    }
}

public struct WorkspaceChild: Codable, Sendable, Equatable {
    public var workspace: String
    public var title: String
    public var spawnedBy: String
    public var state: String
    public var stateDetail: String
    public var startPending: Bool
    public var branch: String
    public var sessionId: String
    public var sessionState: String
    public var sessionSince: Int
    public var harness: String
    public var model: String
    public var stop: String
    public var promptsQueued: Int
    public var lastAnswer: String
    public var lastError: String
    public var prs: [RepoPR]

    public init(workspace: String = "", title: String = "", spawnedBy: String = "", state: String = "", stateDetail: String = "", startPending: Bool = false, branch: String = "", sessionId: String = "", sessionState: String = "", sessionSince: Int = 0, harness: String = "", model: String = "", stop: String = "", promptsQueued: Int = 0, lastAnswer: String = "", lastError: String = "", prs: [RepoPR] = []) {
        self.workspace = workspace
        self.title = title
        self.spawnedBy = spawnedBy
        self.state = state
        self.stateDetail = stateDetail
        self.startPending = startPending
        self.branch = branch
        self.sessionId = sessionId
        self.sessionState = sessionState
        self.sessionSince = sessionSince
        self.harness = harness
        self.model = model
        self.stop = stop
        self.promptsQueued = promptsQueued
        self.lastAnswer = lastAnswer
        self.lastError = lastError
        self.prs = prs
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case title
        case spawnedBy = "spawned_by"
        case state
        case stateDetail = "state_detail"
        case startPending = "start_pending"
        case branch
        case sessionId = "session_id"
        case sessionState = "session_state"
        case sessionSince = "session_since"
        case harness
        case model
        case stop
        case promptsQueued = "prompts_queued"
        case lastAnswer = "last_answer"
        case lastError = "last_error"
        case prs
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        spawnedBy = try c.decodeIfPresent(String.self, forKey: .spawnedBy) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        stateDetail = try c.decodeIfPresent(String.self, forKey: .stateDetail) ?? ""
        startPending = try c.decodeIfPresent(Bool.self, forKey: .startPending) ?? false
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        sessionState = try c.decodeIfPresent(String.self, forKey: .sessionState) ?? ""
        sessionSince = try c.decodeIfPresent(Int.self, forKey: .sessionSince) ?? 0
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        promptsQueued = try c.decodeIfPresent(Int.self, forKey: .promptsQueued) ?? 0
        lastAnswer = try c.decodeIfPresent(String.self, forKey: .lastAnswer) ?? ""
        lastError = try c.decodeIfPresent(String.self, forKey: .lastError) ?? ""
        prs = try c.decodeIfPresent([RepoPR].self, forKey: .prs) ?? []
    }
}

public struct WorkspaceChildrenParams: Codable, Sendable, Equatable {
    public var session: String

    public init(session: String = "") {
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct WorkspaceChildrenResult: Codable, Sendable, Equatable {
    public var proposals: [WorkspaceProposalInfo]
    public var children: [WorkspaceChild]

    public init(proposals: [WorkspaceProposalInfo] = [], children: [WorkspaceChild] = []) {
        self.proposals = proposals
        self.children = children
    }

    enum CodingKeys: String, CodingKey {
        case proposals
        case children
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        proposals = try c.decodeIfPresent([WorkspaceProposalInfo].self, forKey: .proposals) ?? []
        children = try c.decodeIfPresent([WorkspaceChild].self, forKey: .children) ?? []
    }
}

public struct WorkspaceCommitParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var message: String
    public var noTrailer: Bool
    public var trailer: Bool
    public var dryRun: Bool
    public var session: String

    public init(workspace: String = "", message: String = "", noTrailer: Bool = false, trailer: Bool = false, dryRun: Bool = false, session: String = "") {
        self.workspace = workspace
        self.message = message
        self.noTrailer = noTrailer
        self.trailer = trailer
        self.dryRun = dryRun
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case message
        case noTrailer = "no_trailer"
        case trailer
        case dryRun = "dry_run"
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        noTrailer = try c.decodeIfPresent(Bool.self, forKey: .noTrailer) ?? false
        trailer = try c.decodeIfPresent(Bool.self, forKey: .trailer) ?? false
        dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct WorkspaceCommitResult: Codable, Sendable, Equatable {
    public var commits: [RepoCommit]
    public var trailers: [String]
    public var dryRun: Bool

    public init(commits: [RepoCommit] = [], trailers: [String] = [], dryRun: Bool = false) {
        self.commits = commits
        self.trailers = trailers
        self.dryRun = dryRun
    }

    enum CodingKeys: String, CodingKey {
        case commits
        case trailers
        case dryRun = "dry_run"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        commits = try c.decodeIfPresent([RepoCommit].self, forKey: .commits) ?? []
        trailers = try c.decodeIfPresent([String].self, forKey: .trailers) ?? []
        dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
    }
}

public struct WorkspaceCommitsParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String

    public init(workspace: String = "", repo: String = "") {
        self.workspace = workspace
        self.repo = repo
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
    }
}

public struct WorkspaceCreateManyItem: Codable, Sendable, Equatable {
    public var project: String
    public var workspace: Workspace?
    public var done: Bool
    public var error: String
    public var errorMessage: Message?

    public init(project: String = "", workspace: Workspace? = nil, done: Bool = false, error: String = "", errorMessage: Message? = nil) {
        self.project = project
        self.workspace = workspace
        self.done = done
        self.error = error
        self.errorMessage = errorMessage
    }

    enum CodingKeys: String, CodingKey {
        case project
        case workspace
        case done
        case error
        case errorMessage = "error_message"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        workspace = try c.decodeIfPresent(Workspace.self, forKey: .workspace)
        done = try c.decodeIfPresent(Bool.self, forKey: .done) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        errorMessage = try c.decodeIfPresent(Message.self, forKey: .errorMessage)
    }
}

public struct WorkspaceCreateManyParams: Codable, Sendable, Equatable {
    public var projects: [String]
    public var group: String
    public var name: String
    public var prompt: String
    public var base: String
    public var harness: String
    public var model: String
    public var effort: String
    public var stop: String
    public var dryRun: Bool

    public init(projects: [String] = [], group: String = "", name: String = "", prompt: String = "", base: String = "", harness: String = "", model: String = "", effort: String = "", stop: String = "", dryRun: Bool = false) {
        self.projects = projects
        self.group = group
        self.name = name
        self.prompt = prompt
        self.base = base
        self.harness = harness
        self.model = model
        self.effort = effort
        self.stop = stop
        self.dryRun = dryRun
    }

    enum CodingKeys: String, CodingKey {
        case projects
        case group
        case name
        case prompt
        case base
        case harness
        case model
        case effort
        case stop
        case dryRun = "dry_run"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projects = try c.decodeIfPresent([String].self, forKey: .projects) ?? []
        group = try c.decodeIfPresent(String.self, forKey: .group) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
    }
}

public struct WorkspaceCreateManyResult: Codable, Sendable, Equatable {
    public var name: String
    public var items: [WorkspaceCreateManyItem]
    public var applied: Bool

    public init(name: String = "", items: [WorkspaceCreateManyItem] = [], applied: Bool = false) {
        self.name = name
        self.items = items
        self.applied = applied
    }

    enum CodingKeys: String, CodingKey {
        case name
        case items
        case applied
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        items = try c.decodeIfPresent([WorkspaceCreateManyItem].self, forKey: .items) ?? []
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
    }
}

public struct WorkspaceCreateParams: Codable, Sendable, Equatable {
    public var project: String
    public var name: String
    public var place: String
    public var branch: String
    public var base: String
    public var prompt: String
    public var harness: String
    public var model: String
    public var effort: String
    public var stop: String
    public var attachments: [Attachment]
    public var dryRun: Bool

    public init(project: String = "", name: String = "", place: String = "", branch: String = "", base: String = "", prompt: String = "", harness: String = "", model: String = "", effort: String = "", stop: String = "", attachments: [Attachment] = [], dryRun: Bool = false) {
        self.project = project
        self.name = name
        self.place = place
        self.branch = branch
        self.base = base
        self.prompt = prompt
        self.harness = harness
        self.model = model
        self.effort = effort
        self.stop = stop
        self.attachments = attachments
        self.dryRun = dryRun
    }

    enum CodingKeys: String, CodingKey {
        case project
        case name
        case place
        case branch
        case base
        case prompt
        case harness
        case model
        case effort
        case stop
        case attachments
        case dryRun = "dry_run"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        place = try c.decodeIfPresent(String.self, forKey: .place) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        attachments = try c.decodeIfPresent([Attachment].self, forKey: .attachments) ?? []
        dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
    }
}

public struct WorkspaceDiffParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var patch: Bool
    public var scope: String
    public var turn: Int
    public var session: String
    public var provenance: Bool
    public var commit: String
    public var against: String
    public var repo: String
    public var ignoreWhitespace: Bool
    public var context: Int
    public var path: String

    public init(workspace: String = "", patch: Bool = false, scope: String = "", turn: Int = 0, session: String = "", provenance: Bool = false, commit: String = "", against: String = "", repo: String = "", ignoreWhitespace: Bool = false, context: Int = 0, path: String = "") {
        self.workspace = workspace
        self.patch = patch
        self.scope = scope
        self.turn = turn
        self.session = session
        self.provenance = provenance
        self.commit = commit
        self.against = against
        self.repo = repo
        self.ignoreWhitespace = ignoreWhitespace
        self.context = context
        self.path = path
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case patch
        case scope
        case turn
        case session
        case provenance
        case commit
        case against
        case repo
        case ignoreWhitespace = "ignore_whitespace"
        case context
        case path
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        patch = try c.decodeIfPresent(Bool.self, forKey: .patch) ?? false
        scope = try c.decodeIfPresent(String.self, forKey: .scope) ?? ""
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        provenance = try c.decodeIfPresent(Bool.self, forKey: .provenance) ?? false
        commit = try c.decodeIfPresent(String.self, forKey: .commit) ?? ""
        against = try c.decodeIfPresent(String.self, forKey: .against) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        ignoreWhitespace = try c.decodeIfPresent(Bool.self, forKey: .ignoreWhitespace) ?? false
        context = try c.decodeIfPresent(Int.self, forKey: .context) ?? 0
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
    }
}

public struct WorkspaceFileHistoryParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var path: String
    public var repo: String
    public var cursor: String
    public var limit: Int

    public init(workspace: String = "", path: String = "", repo: String = "", cursor: String = "", limit: Int = 0) {
        self.workspace = workspace
        self.path = path
        self.repo = repo
        self.cursor = cursor
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case path
        case repo
        case cursor
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        cursor = try c.decodeIfPresent(String.self, forKey: .cursor) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct WorkspaceFileParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var path: String
    public var maxBytes: Int
    public var turns: Bool
    public var turn: Int
    public var session: String

    public init(workspace: String = "", repo: String = "", path: String = "", maxBytes: Int = 0, turns: Bool = false, turn: Int = 0, session: String = "") {
        self.workspace = workspace
        self.repo = repo
        self.path = path
        self.maxBytes = maxBytes
        self.turns = turns
        self.turn = turn
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case path
        case maxBytes = "max_bytes"
        case turns
        case turn
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        maxBytes = try c.decodeIfPresent(Int.self, forKey: .maxBytes) ?? 0
        turns = try c.decodeIfPresent(Bool.self, forKey: .turns) ?? false
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct WorkspaceFilesParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var dir: String
    public var ignored: Bool
    public var query: String
    public var limit: Int
    public var turn: Int
    public var session: String

    public init(workspace: String = "", repo: String = "", dir: String = "", ignored: Bool = false, query: String = "", limit: Int = 0, turn: Int = 0, session: String = "") {
        self.workspace = workspace
        self.repo = repo
        self.dir = dir
        self.ignored = ignored
        self.query = query
        self.limit = limit
        self.turn = turn
        self.session = session
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case dir
        case ignored
        case query
        case limit
        case turn
        case session
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        ignored = try c.decodeIfPresent(Bool.self, forKey: .ignored) ?? false
        query = try c.decodeIfPresent(String.self, forKey: .query) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
        turn = try c.decodeIfPresent(Int.self, forKey: .turn) ?? 0
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
    }
}

public struct WorkspaceGrepParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var query: String
    public var regex: Bool
    public var matchCase: Bool
    public var changedOnly: Bool
    public var limit: Int

    public init(workspace: String = "", repo: String = "", query: String = "", regex: Bool = false, matchCase: Bool = false, changedOnly: Bool = false, limit: Int = 0) {
        self.workspace = workspace
        self.repo = repo
        self.query = query
        self.regex = regex
        self.matchCase = matchCase
        self.changedOnly = changedOnly
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case query
        case regex
        case matchCase = "match_case"
        case changedOnly = "changed_only"
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        query = try c.decodeIfPresent(String.self, forKey: .query) ?? ""
        regex = try c.decodeIfPresent(Bool.self, forKey: .regex) ?? false
        matchCase = try c.decodeIfPresent(Bool.self, forKey: .matchCase) ?? false
        changedOnly = try c.decodeIfPresent(Bool.self, forKey: .changedOnly) ?? false
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct WorkspaceGrepResult: Codable, Sendable, Equatable {
    public var hits: [GrepHit]
    public var truncated: Bool

    public init(hits: [GrepHit] = [], truncated: Bool = false) {
        self.hits = hits
        self.truncated = truncated
    }

    enum CodingKeys: String, CodingKey {
        case hits
        case truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hits = try c.decodeIfPresent([GrepHit].self, forKey: .hits) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
}

public struct WorkspaceHistoryParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var scope: String
    public var cursor: String
    public var limit: Int

    public init(workspace: String = "", repo: String = "", scope: String = "", cursor: String = "", limit: Int = 0) {
        self.workspace = workspace
        self.repo = repo
        self.scope = scope
        self.cursor = cursor
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case scope
        case cursor
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        scope = try c.decodeIfPresent(String.self, forKey: .scope) ?? ""
        cursor = try c.decodeIfPresent(String.self, forKey: .cursor) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct WorkspaceListParams: Codable, Sendable, Equatable {
    public var project: String
    public var landed: Bool
    public var archived: Bool
    public var before: Int
    public var limit: Int

    public init(project: String = "", landed: Bool = false, archived: Bool = false, before: Int = 0, limit: Int = 0) {
        self.project = project
        self.landed = landed
        self.archived = archived
        self.before = before
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case project
        case landed
        case archived
        case before
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        landed = try c.decodeIfPresent(Bool.self, forKey: .landed) ?? false
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
        before = try c.decodeIfPresent(Int.self, forKey: .before) ?? 0
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct WorkspaceOpenParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var repo: String
    public var path: String
    public var line: Int
    public var editor: String
    public var remote: Bool

    public init(workspace: String = "", repo: String = "", path: String = "", line: Int = 0, editor: String = "", remote: Bool = false) {
        self.workspace = workspace
        self.repo = repo
        self.path = path
        self.line = line
        self.editor = editor
        self.remote = remote
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repo
        case path
        case line
        case editor
        case remote
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        editor = try c.decodeIfPresent(String.self, forKey: .editor) ?? ""
        remote = try c.decodeIfPresent(Bool.self, forKey: .remote) ?? false
    }
}

public struct WorkspaceOpenResult: Codable, Sendable, Equatable {
    public var target: String
    public var folders: [String]
    public var codeWorkspace: String
    public var file: String
    public var line: Int
    public var argv: [String]
    public var editor: String
    public var note: String
    public var msg: Message?

    public init(target: String = "", folders: [String] = [], codeWorkspace: String = "", file: String = "", line: Int = 0, argv: [String] = [], editor: String = "", note: String = "", msg: Message? = nil) {
        self.target = target
        self.folders = folders
        self.codeWorkspace = codeWorkspace
        self.file = file
        self.line = line
        self.argv = argv
        self.editor = editor
        self.note = note
        self.msg = msg
    }

    enum CodingKeys: String, CodingKey {
        case target
        case folders
        case codeWorkspace = "code_workspace"
        case file
        case line
        case argv
        case editor
        case note
        case msg
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        folders = try c.decodeIfPresent([String].self, forKey: .folders) ?? []
        codeWorkspace = try c.decodeIfPresent(String.self, forKey: .codeWorkspace) ?? ""
        file = try c.decodeIfPresent(String.self, forKey: .file) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        argv = try c.decodeIfPresent([String].self, forKey: .argv) ?? []
        editor = try c.decodeIfPresent(String.self, forKey: .editor) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        msg = try c.decodeIfPresent(Message.self, forKey: .msg)
    }
}

public struct WorkspacePRParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var title: String
    public var body: String
    public var draft: Bool

    public init(workspace: String = "", title: String = "", body: String = "", draft: Bool = false) {
        self.workspace = workspace
        self.title = title
        self.body = body
        self.draft = draft
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case title
        case body
        case draft
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        draft = try c.decodeIfPresent(Bool.self, forKey: .draft) ?? false
    }
}

public struct WorkspacePRResult: Codable, Sendable, Equatable {
    public var prs: [RepoPR]

    public init(prs: [RepoPR] = []) {
        self.prs = prs
    }

    enum CodingKeys: String, CodingKey {
        case prs
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        prs = try c.decodeIfPresent([RepoPR].self, forKey: .prs) ?? []
    }
}

public struct WorkspaceProposalInfo: Codable, Sendable, Equatable {
    public var id: String
    public var sourceSession: String
    public var name: String
    public var harness: String
    public var model: String
    public var effort: String
    public var prompt: String
    public var base: String
    public var stop: String
    public var createdAt: Int
    public var plannerArchived: Bool

    public init(id: String = "", sourceSession: String = "", name: String = "", harness: String = "", model: String = "", effort: String = "", prompt: String = "", base: String = "", stop: String = "", createdAt: Int = 0, plannerArchived: Bool = false) {
        self.id = id
        self.sourceSession = sourceSession
        self.name = name
        self.harness = harness
        self.model = model
        self.effort = effort
        self.prompt = prompt
        self.base = base
        self.stop = stop
        self.createdAt = createdAt
        self.plannerArchived = plannerArchived
    }

    enum CodingKeys: String, CodingKey {
        case id
        case sourceSession = "source_session"
        case name
        case harness
        case model
        case effort
        case prompt
        case base
        case stop
        case createdAt = "created_at"
        case plannerArchived = "planner_archived"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        sourceSession = try c.decodeIfPresent(String.self, forKey: .sourceSession) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
        createdAt = try c.decodeIfPresent(Int.self, forKey: .createdAt) ?? 0
        plannerArchived = try c.decodeIfPresent(Bool.self, forKey: .plannerArchived) ?? false
    }
}

public struct WorkspaceProposePRParams: Codable, Sendable, Equatable {
    public var session: String
    public var title: String
    public var body: String
    public var draft: Bool

    public init(session: String = "", title: String = "", body: String = "", draft: Bool = false) {
        self.session = session
        self.title = title
        self.body = body
        self.draft = draft
    }

    enum CodingKeys: String, CodingKey {
        case session
        case title
        case body
        case draft
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        draft = try c.decodeIfPresent(Bool.self, forKey: .draft) ?? false
    }
}

public struct WorkspaceProposePRResult: Codable, Sendable, Equatable {
    public var workspace: String
    public var opened: Bool
    public var prs: [RepoPR]

    public init(workspace: String = "", opened: Bool = false, prs: [RepoPR] = []) {
        self.workspace = workspace
        self.opened = opened
        self.prs = prs
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case opened
        case prs
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        opened = try c.decodeIfPresent(Bool.self, forKey: .opened) ?? false
        prs = try c.decodeIfPresent([RepoPR].self, forKey: .prs) ?? []
    }
}

public struct WorkspacePruneParams: Codable, Sendable, Equatable {
    public var olderThan: String
    public var apply: Bool
    public var project: String
    public var stop: Bool
    public var only: [String]

    public init(olderThan: String = "", apply: Bool = false, project: String = "", stop: Bool = false, only: [String] = []) {
        self.olderThan = olderThan
        self.apply = apply
        self.project = project
        self.stop = stop
        self.only = only
    }

    enum CodingKeys: String, CodingKey {
        case olderThan = "older_than"
        case apply
        case project
        case stop
        case only
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        olderThan = try c.decodeIfPresent(String.self, forKey: .olderThan) ?? ""
        apply = try c.decodeIfPresent(Bool.self, forKey: .apply) ?? false
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        stop = try c.decodeIfPresent(Bool.self, forKey: .stop) ?? false
        only = try c.decodeIfPresent([String].self, forKey: .only) ?? []
    }
}

public struct WorkspacePruneResult: Codable, Sendable, Equatable {
    public var items: [PruneItem]
    public var orphans: [String]
    public var applied: Bool

    public init(items: [PruneItem] = [], orphans: [String] = [], applied: Bool = false) {
        self.items = items
        self.orphans = orphans
        self.applied = applied
    }

    enum CodingKeys: String, CodingKey {
        case items
        case orphans
        case applied
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        items = try c.decodeIfPresent([PruneItem].self, forKey: .items) ?? []
        orphans = try c.decodeIfPresent([String].self, forKey: .orphans) ?? []
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
    }
}

public struct WorkspacePurgeParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var confirm: Bool
    public var all: Bool
    public var archivedBefore: Int
    public var project: String

    public init(workspace: String = "", confirm: Bool = false, all: Bool = false, archivedBefore: Int = 0, project: String = "") {
        self.workspace = workspace
        self.confirm = confirm
        self.all = all
        self.archivedBefore = archivedBefore
        self.project = project
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case confirm
        case all
        case archivedBefore = "archived_before"
        case project
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? false
        all = try c.decodeIfPresent(Bool.self, forKey: .all) ?? false
        archivedBefore = try c.decodeIfPresent(Int.self, forKey: .archivedBefore) ?? 0
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
    }
}

public struct WorkspacePurgeResult: Codable, Sendable, Equatable {
    public var id: String
    public var workspace: String
    public var repos: [String]
    public var items: [PurgeItem]
    public var applied: Bool

    public init(id: String = "", workspace: String = "", repos: [String] = [], items: [PurgeItem] = [], applied: Bool = false) {
        self.id = id
        self.workspace = workspace
        self.repos = repos
        self.items = items
        self.applied = applied
    }

    enum CodingKeys: String, CodingKey {
        case id
        case workspace
        case repos
        case items
        case applied
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        repos = try c.decodeIfPresent([String].self, forKey: .repos) ?? []
        items = try c.decodeIfPresent([PurgeItem].self, forKey: .items) ?? []
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
    }
}

public struct WorkspacePushResult: Codable, Sendable, Equatable {
    public var pushed: [String]
    public var skipped: [String]
    public var skippedMessages: [Message]

    public init(pushed: [String] = [], skipped: [String] = [], skippedMessages: [Message] = []) {
        self.pushed = pushed
        self.skipped = skipped
        self.skippedMessages = skippedMessages
    }

    enum CodingKeys: String, CodingKey {
        case pushed
        case skipped
        case skippedMessages = "skipped_messages"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        pushed = try c.decodeIfPresent([String].self, forKey: .pushed) ?? []
        skipped = try c.decodeIfPresent([String].self, forKey: .skipped) ?? []
        skippedMessages = try c.decodeIfPresent([Message].self, forKey: .skippedMessages) ?? []
    }
}

public struct WorkspaceRef: Codable, Sendable, Equatable {
    public var workspace: String

    public init(workspace: String = "") {
        self.workspace = workspace
    }

    enum CodingKeys: String, CodingKey {
        case workspace
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
    }
}

public struct WorkspaceRenameParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var title: String

    public init(workspace: String = "", title: String = "") {
        self.workspace = workspace
        self.title = title
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case title
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
    }
}

public struct WorkspaceRepo: Codable, Sendable, Equatable {
    public var repoId: String
    public var path: String
    public var branch: String
    public var base: String
    public var isWorktree: Bool
    public var isGit: Bool
    public var createdBranch: Bool
    public var reused: Bool
    public var restored: String
    public var checkedOut: BranchHolder?
    public var prNumber: Int
    public var prUrl: String
    public var prState: String
    public var prChecks: String
    public var prMergeable: Bool?
    public var prSince: Int
    public var prBranch: String
    public var ahead: Int
    public var behind: Int
    public var behindOrigin: Int
    public var originMoved: Bool
    public var branchMoved: Bool
    public var originNew: Int
    public var branchNew: Int
    public var hasOrigin: Bool
    public var added: Int
    public var deleted: Int
    public var changed: Int
    public var landed: Bool
    public var landedBy: String
    public var ownCommits: Bool
    public var forge: String
    public var forgeHost: String
    public var branchState: String

    public init(repoId: String = "", path: String = "", branch: String = "", base: String = "", isWorktree: Bool = false, isGit: Bool = false, createdBranch: Bool = false, reused: Bool = false, restored: String = "", checkedOut: BranchHolder? = nil, prNumber: Int = 0, prUrl: String = "", prState: String = "", prChecks: String = "", prMergeable: Bool? = nil, prSince: Int = 0, prBranch: String = "", ahead: Int = 0, behind: Int = 0, behindOrigin: Int = 0, originMoved: Bool = false, branchMoved: Bool = false, originNew: Int = 0, branchNew: Int = 0, hasOrigin: Bool = false, added: Int = 0, deleted: Int = 0, changed: Int = 0, landed: Bool = false, landedBy: String = "", ownCommits: Bool = false, forge: String = "", forgeHost: String = "", branchState: String = "") {
        self.repoId = repoId
        self.path = path
        self.branch = branch
        self.base = base
        self.isWorktree = isWorktree
        self.isGit = isGit
        self.createdBranch = createdBranch
        self.reused = reused
        self.restored = restored
        self.checkedOut = checkedOut
        self.prNumber = prNumber
        self.prUrl = prUrl
        self.prState = prState
        self.prChecks = prChecks
        self.prMergeable = prMergeable
        self.prSince = prSince
        self.prBranch = prBranch
        self.ahead = ahead
        self.behind = behind
        self.behindOrigin = behindOrigin
        self.originMoved = originMoved
        self.branchMoved = branchMoved
        self.originNew = originNew
        self.branchNew = branchNew
        self.hasOrigin = hasOrigin
        self.added = added
        self.deleted = deleted
        self.changed = changed
        self.landed = landed
        self.landedBy = landedBy
        self.ownCommits = ownCommits
        self.forge = forge
        self.forgeHost = forgeHost
        self.branchState = branchState
    }

    enum CodingKeys: String, CodingKey {
        case repoId = "repo_id"
        case path
        case branch
        case base
        case isWorktree = "is_worktree"
        case isGit = "is_git"
        case createdBranch = "created_branch"
        case reused
        case restored
        case checkedOut = "checked_out"
        case prNumber = "pr_number"
        case prUrl = "pr_url"
        case prState = "pr_state"
        case prChecks = "pr_checks"
        case prMergeable = "pr_mergeable"
        case prSince = "pr_since"
        case prBranch = "pr_branch"
        case ahead
        case behind
        case behindOrigin = "behind_origin"
        case originMoved = "origin_moved"
        case branchMoved = "branch_moved"
        case originNew = "origin_new"
        case branchNew = "branch_new"
        case hasOrigin = "has_origin"
        case added
        case deleted
        case changed
        case landed
        case landedBy = "landed_by"
        case ownCommits = "own_commits"
        case forge
        case forgeHost = "forge_host"
        case branchState = "branch_state"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repoId = try c.decodeIfPresent(String.self, forKey: .repoId) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        isWorktree = try c.decodeIfPresent(Bool.self, forKey: .isWorktree) ?? false
        isGit = try c.decodeIfPresent(Bool.self, forKey: .isGit) ?? false
        createdBranch = try c.decodeIfPresent(Bool.self, forKey: .createdBranch) ?? false
        reused = try c.decodeIfPresent(Bool.self, forKey: .reused) ?? false
        restored = try c.decodeIfPresent(String.self, forKey: .restored) ?? ""
        checkedOut = try c.decodeIfPresent(BranchHolder.self, forKey: .checkedOut)
        prNumber = try c.decodeIfPresent(Int.self, forKey: .prNumber) ?? 0
        prUrl = try c.decodeIfPresent(String.self, forKey: .prUrl) ?? ""
        prState = try c.decodeIfPresent(String.self, forKey: .prState) ?? ""
        prChecks = try c.decodeIfPresent(String.self, forKey: .prChecks) ?? ""
        prMergeable = try c.decodeIfPresent(Bool.self, forKey: .prMergeable)
        prSince = try c.decodeIfPresent(Int.self, forKey: .prSince) ?? 0
        prBranch = try c.decodeIfPresent(String.self, forKey: .prBranch) ?? ""
        ahead = try c.decodeIfPresent(Int.self, forKey: .ahead) ?? 0
        behind = try c.decodeIfPresent(Int.self, forKey: .behind) ?? 0
        behindOrigin = try c.decodeIfPresent(Int.self, forKey: .behindOrigin) ?? 0
        originMoved = try c.decodeIfPresent(Bool.self, forKey: .originMoved) ?? false
        branchMoved = try c.decodeIfPresent(Bool.self, forKey: .branchMoved) ?? false
        originNew = try c.decodeIfPresent(Int.self, forKey: .originNew) ?? 0
        branchNew = try c.decodeIfPresent(Int.self, forKey: .branchNew) ?? 0
        hasOrigin = try c.decodeIfPresent(Bool.self, forKey: .hasOrigin) ?? false
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        deleted = try c.decodeIfPresent(Int.self, forKey: .deleted) ?? 0
        changed = try c.decodeIfPresent(Int.self, forKey: .changed) ?? 0
        landed = try c.decodeIfPresent(Bool.self, forKey: .landed) ?? false
        landedBy = try c.decodeIfPresent(String.self, forKey: .landedBy) ?? ""
        ownCommits = try c.decodeIfPresent(Bool.self, forKey: .ownCommits) ?? false
        forge = try c.decodeIfPresent(String.self, forKey: .forge) ?? ""
        forgeHost = try c.decodeIfPresent(String.self, forKey: .forgeHost) ?? ""
        branchState = try c.decodeIfPresent(String.self, forKey: .branchState) ?? ""
    }
}

public struct WorkspaceRestoreParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var name: String
    public var prompt: String
    public var dryRun: Bool
    public var place: String
    public var branch: String

    public init(workspace: String = "", name: String = "", prompt: String = "", dryRun: Bool = false, place: String = "", branch: String = "") {
        self.workspace = workspace
        self.name = name
        self.prompt = prompt
        self.dryRun = dryRun
        self.place = place
        self.branch = branch
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case name
        case prompt
        case dryRun = "dry_run"
        case place
        case branch
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
        place = try c.decodeIfPresent(String.self, forKey: .place) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
    }
}

public struct WorkspaceRestoreResult: Codable, Sendable, Equatable {
    public var workspace: Workspace
    public var repos: [RestoredRepo]
    public var place: String
    public var suggestedName: String
    public var suggestedBranch: String

    public init(workspace: Workspace = Workspace(), repos: [RestoredRepo] = [], place: String = "", suggestedName: String = "", suggestedBranch: String = "") {
        self.workspace = workspace
        self.repos = repos
        self.place = place
        self.suggestedName = suggestedName
        self.suggestedBranch = suggestedBranch
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case repos
        case place
        case suggestedName = "suggested_name"
        case suggestedBranch = "suggested_branch"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(Workspace.self, forKey: .workspace) ?? Workspace()
        repos = try c.decodeIfPresent([RestoredRepo].self, forKey: .repos) ?? []
        place = try c.decodeIfPresent(String.self, forKey: .place) ?? ""
        suggestedName = try c.decodeIfPresent(String.self, forKey: .suggestedName) ?? ""
        suggestedBranch = try c.decodeIfPresent(String.self, forKey: .suggestedBranch) ?? ""
    }
}

public struct WorkspaceRunParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var stop: Bool
    public var restart: Bool

    public init(workspace: String = "", stop: Bool = false, restart: Bool = false) {
        self.workspace = workspace
        self.stop = stop
        self.restart = restart
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case stop
        case restart
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        stop = try c.decodeIfPresent(Bool.self, forKey: .stop) ?? false
        restart = try c.decodeIfPresent(Bool.self, forKey: .restart) ?? false
    }
}

public struct WorkspaceSessionsParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var before: Int
    public var limit: Int

    public init(workspace: String = "", before: Int = 0, limit: Int = 0) {
        self.workspace = workspace
        self.before = before
        self.limit = limit
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case before
        case limit
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        before = try c.decodeIfPresent(Int.self, forKey: .before) ?? 0
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
    }
}

public struct WorkspaceSessionsResult: Codable, Sendable, Equatable {
    public var workspace: String
    public var sessions: [Session]
    public var more: Bool
    public var restoredFrom: [Workspace]

    public init(workspace: String = "", sessions: [Session] = [], more: Bool = false, restoredFrom: [Workspace] = []) {
        self.workspace = workspace
        self.sessions = sessions
        self.more = more
        self.restoredFrom = restoredFrom
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case sessions
        case more
        case restoredFrom = "restored_from"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        sessions = try c.decodeIfPresent([Session].self, forKey: .sessions) ?? []
        more = try c.decodeIfPresent(Bool.self, forKey: .more) ?? false
        restoredFrom = try c.decodeIfPresent([Workspace].self, forKey: .restoredFrom) ?? []
    }
}

public struct WorkspaceSpawnParams: Codable, Sendable, Equatable {
    public var session: String
    public var name: String
    public var harness: String
    public var model: String
    public var effort: String
    public var prompt: String
    public var base: String
    public var stop: String

    public init(session: String = "", name: String = "", harness: String = "", model: String = "", effort: String = "", prompt: String = "", base: String = "", stop: String = "") {
        self.session = session
        self.name = name
        self.harness = harness
        self.model = model
        self.effort = effort
        self.prompt = prompt
        self.base = base
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case session
        case name
        case harness
        case model
        case effort
        case prompt
        case base
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct WorkspaceSpawnResult: Codable, Sendable, Equatable {
    public var proposal: String
    public var workspace: String
    public var started: Bool
    public var note: String
    public var limit: Int
    public var stop: String

    public init(proposal: String = "", workspace: String = "", started: Bool = false, note: String = "", limit: Int = 0, stop: String = "") {
        self.proposal = proposal
        self.workspace = workspace
        self.started = started
        self.note = note
        self.limit = limit
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case proposal
        case workspace
        case started
        case note
        case limit
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        proposal = try c.decodeIfPresent(String.self, forKey: .proposal) ?? ""
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        started = try c.decodeIfPresent(Bool.self, forKey: .started) ?? false
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        limit = try c.decodeIfPresent(Int.self, forKey: .limit) ?? 0
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct WorkspaceStart: Codable, Sendable, Equatable {
    public var harness: String
    public var model: String
    public var effort: String
    public var stop: String

    public init(harness: String = "", model: String = "", effort: String = "", stop: String = "") {
        self.harness = harness
        self.model = model
        self.effort = effort
        self.stop = stop
    }

    enum CodingKeys: String, CodingKey {
        case harness
        case model
        case effort
        case stop
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? ""
        stop = try c.decodeIfPresent(String.self, forKey: .stop) ?? ""
    }
}

public struct WorkspaceWatchParams: Codable, Sendable, Equatable {
    public var workspace: String
    public var on: Bool

    public init(workspace: String = "", on: Bool = false) {
        self.workspace = workspace
        self.on = on
    }

    enum CodingKeys: String, CodingKey {
        case workspace
        case on
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        workspace = try c.decodeIfPresent(String.self, forKey: .workspace) ?? ""
        on = try c.decodeIfPresent(Bool.self, forKey: .on) ?? false
    }
}

/// A method with its parameter and result types: `try await client.call(SulkyMethods.status)`.
public struct SulkyMethod<Params: Encodable & Sendable, Result: Decodable & Sendable>: Sendable {
    public let name: String
    public init(_ name: String) { self.name = name }
}

public enum SulkyMethods {
    public static let apiVersion = SulkyMethod<Empty, VersionResult>("api.version")
    public static let status = SulkyMethod<Empty, StatusResult>("status")
    public static let inboxList = SulkyMethod<InboxListParams, InboxResult>("inbox.list")
    public static let inboxSnooze = SulkyMethod<InboxSnoozeParams, InboxResult>("inbox.snooze")
    public static let inboxAcknowledge = SulkyMethod<InboxEntryParams, InboxResult>("inbox.acknowledge")
    public static let inboxSendBack = SulkyMethod<InboxSendBackParams, InboxResult>("inbox.send_back")
    public static let digest = SulkyMethod<DigestParams, DigestResult>("digest")
    public static let accountUsage = SulkyMethod<Empty, AccountUsageResult>("account.usage")
    public static let systemCheck = SulkyMethod<SystemCheckParams, SystemCheckResult>("system.check")
    public static let systemLog = SulkyMethod<SystemLogParams, SystemLogResult>("system.log")
    public static let systemLogStop = SulkyMethod<SystemLogStopParams, Empty>("system.log.stop")
    public static let configPath = SulkyMethod<Empty, ConfigPathResult>("config.path")
    public static let configSetPath = SulkyMethod<ConfigSetPathParams, ConfigPathResult>("config.set_path")
    public static let configReload = SulkyMethod<Empty, Empty>("config.reload")
    public static let notifyClaim = SulkyMethod<Empty, NotifyClaimResult>("notify.claim")
    public static let subscribe = SulkyMethod<SubscribeParams, SubscribeResult>("subscribe")
    public static let unsubscribe = SulkyMethod<SubscribeParams, Empty>("unsubscribe")
    public static let projectList = SulkyMethod<Empty, [Project]>("project.list")
    public static let projectAdd = SulkyMethod<ProjectAddParams, Project>("project.add")
    public static let projectConfig = SulkyMethod<ProjectRef, ProjectConfig>("project.config")
    public static let projectUpdate = SulkyMethod<ProjectUpdateParams, ProjectConfig>("project.update")
    public static let projectAddRepo = SulkyMethod<ProjectAddRepoParams, ProjectConfig>("project.add_repo")
    public static let projectRemoveRepo = SulkyMethod<ProjectRemoveRepoParams, ProjectConfig>("project.remove_repo")
    public static let projectRemove = SulkyMethod<ProjectRemoveParams, ProjectRemoveResult>("project.remove")
    public static let projectLayout = SulkyMethod<Empty, ProjectLayout>("project.layout")
    public static let projectArrange = SulkyMethod<ProjectArrangeParams, ProjectLayout>("project.arrange")
    public static let projectCheck = SulkyMethod<WorkspaceRef, [InstructionFinding]>("project.check")
    public static let projectUsage = SulkyMethod<ProjectUsageParams, ProjectUsageResult>("project.usage")
    public static let projectActivity = SulkyMethod<ProjectActivityParams, ProjectActivityResult>("project.activity")
    public static let fsDirs = SulkyMethod<FSDirsParams, FSDirsResult>("fs.dirs")
    public static let projectInspectPath = SulkyMethod<ProjectInspectParams, ProjectInspectResult>("project.inspect_path")
    public static let projectClone = SulkyMethod<ProjectCloneParams, ProjectCloneResult>("project.clone")
    public static let projectCloneCancel = SulkyMethod<ProjectCloneRef, Empty>("project.clone_cancel")
    public static let workspaceList = SulkyMethod<WorkspaceListParams, [Workspace]>("workspace.list")
    public static let workspaceCreate = SulkyMethod<WorkspaceCreateParams, Workspace>("workspace.create")
    public static let workspaceCreateMany = SulkyMethod<WorkspaceCreateManyParams, WorkspaceCreateManyResult>("workspace.create_many")
    public static let workspaceSetup = SulkyMethod<WorkspaceRef, Workspace>("workspace.setup")
    public static let workspaceRun = SulkyMethod<WorkspaceRunParams, TerminalInfo>("workspace.run")
    public static let workspaceOpen = SulkyMethod<WorkspaceOpenParams, WorkspaceOpenResult>("workspace.open")
    public static let workspaceDiff = SulkyMethod<WorkspaceDiffParams, [RepoDiff]>("workspace.diff")
    public static let workspaceCommits = SulkyMethod<WorkspaceCommitsParams, [RepoCommits]>("workspace.commits")
    public static let workspaceFiles = SulkyMethod<WorkspaceFilesParams, FileList>("workspace.files")
    public static let workspaceFile = SulkyMethod<WorkspaceFileParams, FileContent>("workspace.file")
    public static let workspaceBlob = SulkyMethod<WorkspaceBlobParams, WorkspaceBlobResult>("workspace.blob")
    public static let workspaceArchive = SulkyMethod<WorkspaceArchiveParams, WorkspaceArchiveResult>("workspace.archive")
    public static let workspacePurge = SulkyMethod<WorkspacePurgeParams, WorkspacePurgeResult>("workspace.purge")
    public static let workspaceArchiveCheck = SulkyMethod<WorkspaceArchiveParams, WorkspaceArchiveCheckResult>("workspace.archive_check")
    public static let workspaceCommit = SulkyMethod<WorkspaceCommitParams, WorkspaceCommitResult>("workspace.commit")
    public static let workspaceCommitCheck = SulkyMethod<WorkspaceCommitParams, WorkspaceCommitResult>("workspace.commit_check")
    public static let workspacePush = SulkyMethod<WorkspaceRef, WorkspacePushResult>("workspace.push")
    public static let projectFetch = SulkyMethod<ProjectFetchParams, ProjectFetchResult>("project.fetch")
    public static let workspacePr = SulkyMethod<WorkspacePRParams, WorkspacePRResult>("workspace.pr")
    public static let workspaceConflicts = SulkyMethod<Empty, ConflictsResult>("workspace.conflicts")
    public static let workspacePrune = SulkyMethod<WorkspacePruneParams, WorkspacePruneResult>("workspace.prune")
    public static let sessionStart = SulkyMethod<SessionStartParams, Session>("session.start")
    public static let sessionGet = SulkyMethod<Target, Session>("session.get")
    public static let sessionPrompt = SulkyMethod<SessionPromptParams, Session>("session.prompt")
    public static let sessionCancel = SulkyMethod<Target, Session>("session.cancel")
    public static let sessionCancelSubagent = SulkyMethod<SessionCancelSubagentParams, Session>("session.cancel_subagent")
    public static let sessionStop = SulkyMethod<Target, Session>("session.stop")
    public static let sessionEvents = SulkyMethod<SessionEventsParams, SessionEventsResult>("session.events")
    public static let sessionTranscript = SulkyMethod<SessionTranscriptParams, SessionTranscriptResult>("session.transcript")
    public static let sessionToolOutput = SulkyMethod<SessionToolOutputParams, SessionToolOutputResult>("session.tool_output")
    public static let sessionImage = SulkyMethod<SessionImageParams, SessionImageResult>("session.image")
    public static let sessionOutline = SulkyMethod<SessionOutlineParams, SessionOutlineResult>("session.outline")
    public static let sessionHandoff = SulkyMethod<Target, HandoffResult>("session.handoff")
    public static let sessionReclaim = SulkyMethod<Target, ReclaimResult>("session.reclaim")
    public static let sessionOptions = SulkyMethod<Target, SessionOptions>("session.options")
    public static let sessionConfigure = SulkyMethod<SessionConfigureParams, SessionConfigureResult>("session.configure")
    public static let sessionCommands = SulkyMethod<Target, SessionCommands>("session.commands")
    public static let sessionSearch = SulkyMethod<SessionSearchParams, SessionSearchResult>("session.search")
    public static let sessionUnqueue = SulkyMethod<SessionUnqueueParams, Session>("session.unqueue")
    public static let sessionContextHistory = SulkyMethod<Target, SessionContextHistoryResult>("session.context_history")
    public static let approvalList = SulkyMethod<ApprovalListParams, [Approval]>("approval.list")
    public static let approvalDecide = SulkyMethod<ApprovalDecideParams, Approval>("approval.decide")
    public static let approvalAnswer = SulkyMethod<ApprovalAnswerParams, Approval>("approval.answer")
    public static let terminalOpen = SulkyMethod<TerminalOpenParams, TerminalInfo>("terminal.open")
    public static let terminalList = SulkyMethod<WorkspaceRef, [TerminalInfo]>("terminal.list")
    public static let terminalAttach = SulkyMethod<TerminalAttachParams, TerminalAttachResult>("terminal.attach")
    public static let terminalDetach = SulkyMethod<TerminalID, Empty>("terminal.detach")
    public static let terminalWrite = SulkyMethod<TerminalWriteParams, Empty>("terminal.write")
    public static let terminalResize = SulkyMethod<TerminalResizeParams, TerminalResizeResult>("terminal.resize")
    public static let terminalRead = SulkyMethod<TerminalID, TerminalReadResult>("terminal.read")
    public static let sessionReadTerminal = SulkyMethod<SessionReadTerminalParams, SessionReadTerminalResult>("session.read_terminal")
    public static let terminalKill = SulkyMethod<TerminalID, TerminalInfo>("terminal.kill")
    public static let harnessList = SulkyMethod<Empty, [HarnessInfo]>("harness.list")
    public static let harnessUpdate = SulkyMethod<HarnessUpdateParams, HarnessUpdateResult>("harness.update")
    public static let workspaceProposePr = SulkyMethod<WorkspaceProposePRParams, WorkspaceProposePRResult>("workspace.propose_pr")
    public static let workspaceSpawn = SulkyMethod<WorkspaceSpawnParams, WorkspaceSpawnResult>("workspace.spawn")
    public static let workspaceAcceptProposal = SulkyMethod<WorkspaceAcceptProposalParams, Workspace>("workspace.accept_proposal")
    public static let workspaceAcceptProposals = SulkyMethod<WorkspaceAcceptProposalsParams, WorkspaceAcceptProposalsResult>("workspace.accept_proposals")
    public static let workspaceChildren = SulkyMethod<WorkspaceChildrenParams, WorkspaceChildrenResult>("workspace.children")
    public static let forgeStatus = SulkyMethod<ForgeStatusParams, ForgeStatusResult>("forge.status")
    public static let harnessSetKey = SulkyMethod<HarnessKeyParams, HarnessInfo>("harness.set_key")
    public static let harnessDeleteKey = SulkyMethod<HarnessKeyParams, HarnessInfo>("harness.delete_key")
    public static let forgeSetToken = SulkyMethod<ForgeTokenParams, ForgeStatusResult>("forge.set_token")
    public static let forgeLogout = SulkyMethod<ForgeTokenParams, ForgeStatusResult>("forge.logout")
    public static let policyList = SulkyMethod<ProjectRef, PolicyListResult>("policy.list")
    public static let policyAdd = SulkyMethod<PolicyAddParams, PolicyListResult>("policy.add")
    public static let policyUpdate = SulkyMethod<PolicyUpdateParams, PolicyListResult>("policy.update")
    public static let policyRemove = SulkyMethod<PolicyRemoveParams, PolicyListResult>("policy.remove")
    public static let policyMove = SulkyMethod<PolicyMoveParams, PolicyListResult>("policy.move")
    public static let policyTest = SulkyMethod<PolicyTestParams, PolicyTestResult>("policy.test")
    public static let configNotify = SulkyMethod<Empty, NotifyConfig>("config.notify")
    public static let configSetNotify = SulkyMethod<NotifyPatch, NotifyConfig>("config.set_notify")
    public static let notifyTest = SulkyMethod<NotifyTestParams, NotifyTestResult>("notify.test")
    public static let configDaemon = SulkyMethod<Empty, DaemonConfig>("config.daemon")
    public static let configSetDaemon = SulkyMethod<DaemonPatch, DaemonConfig>("config.set_daemon")
    public static let configEditor = SulkyMethod<Empty, EditorConfig>("config.editor")
    public static let configSetEditor = SulkyMethod<EditorPatch, EditorConfig>("config.set_editor")
    public static let sessionRequeue = SulkyMethod<SessionRequeueParams, Session>("session.requeue")
    public static let workspaceGrep = SulkyMethod<WorkspaceGrepParams, WorkspaceGrepResult>("workspace.grep")
    public static let sessionFilesRead = SulkyMethod<Target, SessionFilesReadResult>("session.files_read")
    public static let sessionSubagents = SulkyMethod<Target, SessionSubagentsResult>("session.subagents")
    public static let sessionFork = SulkyMethod<SessionForkParams, SessionForkResult>("session.fork")
    public static let projectBranches = SulkyMethod<ProjectBranchesParams, ProjectBranchesResult>("project.branches")
    public static let workspaceRename = SulkyMethod<WorkspaceRenameParams, Workspace>("workspace.rename")
    public static let workspaceSessions = SulkyMethod<WorkspaceSessionsParams, WorkspaceSessionsResult>("workspace.sessions")
    public static let workspaceRestore = SulkyMethod<WorkspaceRestoreParams, WorkspaceRestoreResult>("workspace.restore")
    public static let terminalRename = SulkyMethod<TerminalRenameParams, TerminalInfo>("terminal.rename")
    public static let workspaceHistory = SulkyMethod<WorkspaceHistoryParams, [RepoHistory]>("workspace.history")
    public static let workspaceWatch = SulkyMethod<WorkspaceWatchParams, Empty>("workspace.watch")
    public static let workspaceFileHistory = SulkyMethod<WorkspaceFileHistoryParams, FileHistory>("workspace.file_history")
    public static let cancel = SulkyMethod<CancelParams, Empty>("cancel")
    public static let uploadBegin = SulkyMethod<UploadBeginParams, UploadBeginResult>("upload.begin")
    public static let uploadPut = SulkyMethod<UploadPutParams, UploadPutResult>("upload.put")
    public static let uploadCommit = SulkyMethod<UploadCommitParams, UploadCommitResult>("upload.commit")
    public static let uploadAbort = SulkyMethod<UploadAbortParams, Empty>("upload.abort")
    public static let uploadDelete = SulkyMethod<UploadDeleteParams, Empty>("upload.delete")
}

/// Messages the daemon sends without being asked, with their params type.
public enum SulkyNotification {
    public static let event = "event" // Event
    public static let terminalOutput = "terminal.output" // TerminalOutput
    public static let terminalExit = "terminal.exit" // TerminalExit
    public static let systemLogLines = "system.log.lines" // SystemLogLines
}

/// Event.type values. Decode Event.data with `decodeData(as:)` into the type named here.
public enum EventType {
    /// a session's state; topics all, project, session – data: StateSnapshot
    public static let sessionStateChanged = "session.state_changed"
    /// the session's last line; topics all, project, session – data: String
    public static let sessionSummary = "session.summary"
    /// one log entry, for live transcripts; topic session only – data: SessionEventData
    public static let sessionEvent = "session.event"
    /// a session was started or reclaimed – data: no data
    public static let sessionStarted = "session.started"
    /// model, mode, effort or another option changed, by sulky or by the agent – data: SessionOptions
    public static let sessionOptionsChanged = "session.options_changed"
    /// the agent's slash commands and skills changed – data: SessionCommands
    public static let sessionCommandsChanged = "session.commands_changed"
    /// the agent reported new context fill, cost or title for the session – data: SessionReport
    public static let sessionReport = "session.report"
    /// the held prompts changed (prompts, in order): one was held back, edited, moved, sent or dropped; queued_for, after_turn and text describe the first (all empty: none held) – data: SessionQueued
    public static let sessionQueued = "session.queued"
    /// a turn started or ended without a state change (turn_started_at); topics all, project, session – data: StateSnapshot
    public static let sessionTurn = "session.turn"
    /// new rows in session.context_history – refetch – data: no data
    public static let sessionHistory = "session.history"
    /// an inbox entry was snoozed or acknowledged, or came back – refetch inbox.list – data: no data
    public static let inboxChanged = "inbox.changed"
    /// a permission request waits – data: Approval
    public static let approvalOpened = "approval.opened"
    /// {"id", "decision"}: a request was answered or cancelled – data: [String: String]
    public static let approvalDecided = "approval.decided"
    /// a workspace was created – data: Workspace
    public static let workspaceCreated = "workspace.created"
    /// the workspace (state, setup, archive), {"terminal": TerminalInfo}, {"git": ref} (new git facts: ahead, behind, change size) or {"refs": ref} (a ref of the workspace's repos moved – a commit, checkout, fetch or push; sent only while a client holds a workspace.watch lease on it) – refetch – data: JSONValue
    public static let workspaceChanged = "workspace.changed"
    /// overlapping changes by workspace ref – data: [String: [Conflict]]
    public static let workspaceConflicts = "workspace.conflicts"
    /// Git check completed without changing board facts; refetch status for the workspace check revisions – data: no data
    public static let workspaceGitChecked = "workspace.git_checked"
    /// config.toml was reloaded – refetch – data: no data
    public static let projectChanged = "project.changed"
    /// a project.clone is at this phase and percentage; topic all – data: CloneProgress
    public static let projectCloneProgress = "project.clone_progress"
    /// a project.clone ended: the project was added, it failed or it was cancelled (the partial folder is removed); topic all – data: CloneDone
    public static let projectCloneDone = "project.clone_done"
    /// a harness reported new plan windows – refetch account.usage – data: no data
    public static let accountUsage = "account.usage"
    /// a warning for a session (e.g. a model the agent does not offer) – data: String
    public static let warning = "warning"
    /// a notification the daemon decided to send; topic notify only – data: Notification
    public static let notification = "notification"
    /// this client lost events – take a fresh snapshot – data: no data
    public static let resync = "resync"
    /// the agent sent a new plan (store.Session.plan); topics all, project, session – data: SessionPlan
    public static let sessionPlan = "session.plan"
    /// a subagent started, changed or ended (without prompt and report: session.subagents has them); topics all, project, session – data: Subagent
    public static let sessionSubagent = "session.subagent"
    /// {"seq"}: new rows in session.files_read (a read or edit tool call completed, or a shell call's writes were recorded after it ended) – refetch; topics all, session – data: [String: Int]
    public static let sessionFiles = "session.files"
}

/// Every JSON-RPC error code of the daemon, its own and the standard ones.
public enum ErrorCode {
    /// a method failed; error.data may hold what it got done (the result type), only when it got something done
    public static let app = -32000
    /// the project, workspace, session, approval, terminal, repo or other thing the call named does not exist
    public static let notFound = -32004
    /// the change needs the person's say (it would stop approval requests in a project with approvals = "ask", remove a project with work in it, rewind files, purge an archive): ask the person, then send it again with confirm; a refusal confirm cannot lift never has this code
    public static let confirm = -32010
    /// a request line that is no JSON
    public static let parseError = -32700
    /// a request over the size a daemon reads; the connection ends
    public static let invalidRequest = -32600
    /// the daemon does not know the method: it is older than the client
    public static let methodNotFound = -32601
    /// params that do not decode, or a call the daemon refuses as wrong; error.data may carry error_message
    public static let invalidParams = -32602
    /// a result that does not encode, or a handler that failed unexpectedly
    public static let internalError = -32603
}

/// states of a session (InboxEntry.state may also be setupFailed)
public enum SessionState {
    public static let starting = "starting"
    public static let running = "running"
    public static let needsApproval = "needs_approval"
    public static let awaitingInput = "awaiting_input"
    public static let rateLimited = "rate_limited"
    public static let stalled = "stalled"
    public static let error = "error"
    public static let external = "external"
    public static let stopped = "stopped"
    public static let setupFailed = "setup_failed"
}

/// states of a workspace
public enum WorkspaceState {
    public static let ready = "ready"
    public static let settingUp = "setting_up"
    public static let error = "error"
    public static let archived = "archived"
}

/// approval.decide decisions and notification actions
public enum Decision {
    public static let allowOnce = "allow_once"
    public static let allowAlways = "allow_always"
    public static let rejectOnce = "reject_once"
    public static let rejectAlways = "reject_always"
    public static let reply = "reply"
}

/// SessionOption.kind
public enum OptionKind {
    public static let model = "model"
    public static let mode = "mode"
    public static let effort = "effort"
    public static let other = "other"
}

/// Policy.action and PolicyTestResult.action
public enum PolicyAction {
    public static let allow = "allow"
    public static let deny = "deny"
    public static let ask = "ask"
}

/// RuleCheck.outcome: how a rule fared in policy.test; outside and asks only for the stop's entry
public enum RuleOutcome {
    public static let kind = "kind"
    public static let command = "command"
    public static let path = "path"
    public static let tool = "tool"
    public static let chained = "chained"
    public static let match = "match"
    public static let outside = "outside"
    public static let asks = "asks"
}

/// ForgeAccount.forge, WorkspaceRepo.forge and RepoPR.forge
public enum ForgeType {
    public static let github = "github"
    public static let gitlab = "gitlab"
    public static let forgejo = "forgejo"
}

/// NotifySend.status
public enum NotifySendStatus {
    public static let sent = "sent"
    public static let skipped = "skipped"
    public static let failed = "failed"
}

/// system.check item statuses, in increasing severity
public enum CheckStatus {
    public static let ok = "ok"
    public static let info = "info"
    public static let warn = "warn"
    public static let error = "error"
}

/// subscribe topics; project and session take an id: project:<id>, session:<id>
public enum Topic {
    public static let all = "all"
    public static let notify = "notify"
    public static let projectPrefix = "project:"
    public static let sessionPrefix = "session:"
}

/// QueuedPrompt.after: what a held prompt waits for
public enum QueueAfter {
    public static let turn = "turn"
    public static let reset = "reset"
}

/// Stop.id, session.configure stop, ProjectConfig.default_stop: the ring's stops in order
public enum StopID {
    public static let plan = "plan"
    public static let ask = "ask"
    public static let edits = "edits"
    public static let auto = "auto"
}

/// SessionForkResult.method: how the fork got the conversation
public enum ForkMethod {
    public static let turn = "fork"
    public static let whole = "whole"
    public static let transcript = "transcript"
    public static let new = "new"
}

/// workspace.create place: where a new workspace works
public enum Place {
    public static let new = "new"
    public static let branch = "branch"
    public static let direct = "direct"
}

/// workspace.diff scope: what is compared
public enum DiffScope {
    public static let base = "base"
    public static let uncommitted = "uncommitted"
    public static let turn = "turn"
    public static let session = "session"
    public static let commit = "commit"
    public static let commits = "commits"
}

/// Workspace.kind
public enum WorkspaceKind {
    public static let main = "main"
    public static let worktree = "worktree"
    public static let direct = "direct"
}

/// ProjectConfig.branching: where a project's new workspaces work by default
public enum Branching {
    public static let new = "new"
    public static let pick = "pick"
    public static let direct = "direct"
}

/// ProjectConfig.agent_workspaces: what an agent's start_workspace does
public enum AgentWorkspaces {
    public static let propose = "propose"
    public static let start = "start"
    public static let off = "off"
}

/// Subagent.status and Entry.agent_status; unknown: the harness does not say (no child-session protocol, or its process is gone)
public enum SubagentStatus {
    public static let running = "running"
    public static let waits = "waits"
    public static let done = "done"
    public static let failed = "failed"
    public static let cancelled = "cancelled"
    public static let unknown = "unknown"
}
