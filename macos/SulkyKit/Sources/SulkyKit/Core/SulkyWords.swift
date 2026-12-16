import Foundation

/// A call of sulky's own tools (`Entry.sulky`) worded for the step trail,
/// as the TUI words it (internal/tui/sulkycall.go): what it did to the
/// workspaces instead of the harness's title (“sulky: wait”, “execute”),
/// with a short line of its answer under it. A running call says what it
/// does (“Waiting for tax-tests”), a failed one is “failed” and its base
/// form (“failed start workspace tax-tests”), its error under it.
///
/// Only the choice: which phrase, with which arguments. The app turns a
/// `kind` and `state` into its localized words.
public struct SulkyWords: Equatable, Sendable {
    public enum State: Equatable, Sendable { case running, done, failed }

    /// What a wait waits for.
    public enum Wait: Equatable, Sendable {
        /// No workspaces named: every one the agent started.
        case every
        case one(String)
        case count(Int)
    }

    /// The phrase. A name or title is "" when the call named none (the
    /// app says “a workspace”, or leaves the subject out).
    public enum Kind: Equatable, Sendable {
        /// Running or failed: the name the agent asked for.
        case startWorkspace(String)
        case proposedWorkspace(String)
        /// The ref the daemon answered with (`shop/tax-tests`), else the name.
        case startedWorkspace(String)
        /// Running, done or failed.
        case prompt(String)
        case queuedPrompt(String)
        case wait(Wait)
        case readAnswer(String)
        case listHarnesses
        case listWorkspaces
        /// The message's subject (its first line).
        case commit(String)
        /// Running, done or failed: the title.
        case openPullRequest(String)
        case proposedPullRequest(String)
        case prStatus
        /// read_terminal with a terminal's name; "": it listed the
        /// workspace's terminals.
        case readTerminal(String)
        /// A tool this build does not know, by its name.
        case other(String)
    }

    public var kind: Kind
    public var state: State
    /// A started or proposed workspace's agent as the call named it ("" none).
    public var harness = ""
    public var model = ""
    /// The stop it starts in, when the call names one other than ask
    /// (`ProposalStart.namesStop`); "" otherwise.
    public var stop = ""
    /// The line under the call: the answer, the prompt it sends, the error.
    public var detail = ""
    /// The further calls of the same tool call, in order (OpenCode's code
    /// runs several): the line goes on with them, “… → Waited for docs”.
    public var more: [SulkyWords] = []

    public init(kind: Kind, state: State, harness: String = "", model: String = "", detail: String = "") {
        self.kind = kind
        self.state = state
        self.harness = harness
        self.model = model
        self.detail = detail
    }
}

extension SulkyCall {
    /// A model for display: the harness's name for it, else the value
    /// without a provider (“anthropic/sonnet-5.5” → “sonnet-5.5”).
    static func modelLabel(harness: String, value: String, resolve: ((String, String) -> String?)?) -> String {
        if value.isEmpty { return "" }
        if let name = resolve?(harness, value), !name.isEmpty { return name }
        if let slash = value.lastIndex(of: "/") { return String(value[value.index(after: slash)...]) }
        return value
    }

    /// The call's words in its state: `status` is the entry's tool status;
    /// `failed` also when a `tool_failed` entry followed the call.
    ///
    /// `modelName` names a model as its harness lists it (“Sonnet 5.5”) for
    /// `(harness, value)`; nil from it (or no resolver) falls back to the
    /// value without its provider prefix.
    public func words(status: String, failed: Bool = false, modelName: ((String, String) -> String?)? = nil) -> SulkyWords {
        var w = one(status: status, failed: failed, modelName: modelName)
        w.more = more.map { $0.one(status: status, failed: failed, modelName: modelName) }
        return w
    }

    /// The words of this call alone, without `more`.
    private func one(status: String, failed: Bool, modelName: ((String, String) -> String?)?) -> SulkyWords {
        let input = self.input ?? SulkyInput()
        let res = result.trimmingCharacters(in: .whitespacesAndNewlines)
        let state: SulkyWords.State = failed || status == "failed" ? .failed : status == "completed" ? .done : .running
        let error = state == .failed ? Self.firstLine(res) : ""
        func or(_ a: String, _ b: String) -> String { a.isEmpty ? b : a }
        func w(_ kind: SulkyWords.Kind, _ detail: String, agent: Bool = false) -> SulkyWords {
            var words = SulkyWords(kind: kind, state: state, harness: agent ? input.harness : "", model: agent ? Self.modelLabel(harness: input.harness, value: input.model, resolve: modelName) : "", detail: detail)
            if agent, ProposalStart.namesStop(input.stop) { words.stop = input.stop }
            return words
        }
        switch tool {
        case "start_workspace":
            let prompt = Self.firstLine(input.prompt)
            if state != .done { return w(.startWorkspace(input.name), or(error, prompt), agent: true) }
            if res.hasPrefix("Proposed") { return w(.proposedWorkspace(input.name), prompt, agent: true) }
            return w(.startedWorkspace(or(Self.startedRef(res), input.name)), prompt, agent: true)
        case "send_prompt":
            let kind: SulkyWords.Kind = state == .done && res.hasPrefix("Queued") ? .queuedPrompt(input.workspace) : .prompt(input.workspace)
            return w(kind, or(error, Self.firstLine(input.text)))
        case "wait":
            let what: SulkyWords.Wait = switch input.workspaces.count {
            case 0: .every
            case 1: .one(input.workspaces[0])
            default: .count(input.workspaces.count)
            }
            return w(.wait(what), state == .done ? Self.waitAnswer(res) : error)
        case "read_answer":
            var detail = error
            if state == .done, let nl = res.firstIndex(of: "\n") { detail = Self.firstLine(String(res[res.index(after: nl)...])) }
            return w(.readAnswer(input.workspace), detail)
        case "harnesses":
            return w(.listHarnesses, error)
        case "workspaces":
            return w(.listWorkspaces, error)
        case "commit":
            return w(.commit(Self.firstLine(input.message)), state == .done ? Self.firstLine(res) : error)
        case "pull_request":
            let title = Self.firstLine(input.title)
            let kind: SulkyWords.Kind = state == .done && res.hasPrefix("Proposed") ? .proposedPullRequest(title) : .openPullRequest(title)
            return w(kind, error)
        case "pr_status":
            return w(.prStatus, state == .done ? Self.firstLine(res) : error)
        case "read_terminal":
            // Done: its answer's head ("run · running · last 40 lines").
            return w(.readTerminal(input.name), state == .done && !input.name.isEmpty ? Self.firstLine(res) : error)
        default:
            return w(.other(tool), error)
        }
    }

    static func firstLine(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        let line = t.firstIndex(of: "\n").map { String(t[..<$0]) } ?? t
        return line.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The workspace a start answered with: “Started workspace
    /// shop/tax-tests. Its agent …” → “shop/tax-tests”.
    static func startedRef(_ res: String) -> String {
        let prefix = "Started workspace "
        guard res.hasPrefix(prefix) else { return "" }
        let line = firstLine(String(res.dropFirst(prefix.count)))
        let ref = line.split(separator: " ", maxSplits: 1).first.map(String.init) ?? ""
        return ref.hasSuffix(".") ? String(ref.dropLast()) : ref
    }

    /// The line under a wait that returned: what changed (“go/done: waits
    /// for input · go/busy: ended”), else the answer's first sentence
    /// (“Nothing changed within 4s”).
    static func waitAnswer(_ res: String) -> String {
        if res.hasPrefix("Changed:") {
            return res.dropFirst("Changed:".count).split(separator: "\n", omittingEmptySubsequences: false)
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty && $0 != "…" }
                .joined(separator: " · ")
        }
        var line = firstLine(res)
        if let r = line.range(of: ". ") { line = String(line[..<r.lowerBound]) }
        if let r = line.range(of: ": ") { line = String(line[..<r.lowerBound]) }
        return line.hasSuffix(".") ? String(line.dropLast()) : line
    }
}
