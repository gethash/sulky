import Foundation

/// Who asks and what kind of question it is (board 319): an agent's own
/// question with choices, one an MCP server's form or Claude Code itself
/// puts up, a yes/no confirmation (a message only), or a page an MCP server
/// wants opened (a url elicitation). The card, the rows, the transcript, the
/// peek and the notifications all word it from here; only the words
/// themselves (“an MCP server”, “Choose”) are the app's, localized.
public struct QuestionAsker: Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case choose, confirm, link
    }

    /// Who asks. The agent's own questions name nobody.
    public enum Who: Equatable, Sendable {
        case agent
        case server(String)
        /// An MCP server whose name the daemon could not tell.
        case unnamedServer
        case harness
    }

    public let kind: Kind
    public let who: Who
    /// The MCP server's name ("" for any other asker).
    public let server: String
    /// What an MCP server or the harness said with its request.
    public let message: String
    /// A link's host (punycode already) and whole URL; "" for the others.
    public let host: String
    public let url: String

    public init(_ q: Question) {
        kind = q.link != nil ? .link : q.confirm ? .confirm : .choose
        switch q.from {
        case "mcp": who = q.server.isEmpty ? .unnamedServer : .server(q.server)
        case "harness": who = .harness
        default: who = .agent
        }
        server = q.server
        message = q.message
        host = q.link?.host ?? ""
        url = q.link?.url ?? ""
    }

    /// From what a transcript's permission entry says (`Entry.ask`): who
    /// asked, a confirmation or a page, without the message (the entry's own
    /// text is that). A nil `ask` is the agent's own plain choice.
    public init(_ ask: EntryAsk?, message: String = "") {
        let ask = ask ?? EntryAsk()
        kind = ask.kind == "link" ? .link : ask.kind == "confirm" ? .confirm : .choose
        switch ask.from {
        case "mcp": who = ask.server.isEmpty ? .unnamedServer : .server(ask.server)
        case "harness": who = .harness
        default: who = .agent
        }
        server = ask.server
        self.message = message
        host = ask.host
        url = ""
    }

    /// The askers of a transcript's questions by request seq (the seq of
    /// the permission entry that opened each one, which the decision's
    /// `approval` id ends with), closed ones too. Entries without `ask`
    /// (the agent's own choices) are left out.
    public static func askers(entries: [Entry]) -> [Int: QuestionAsker] {
        var out: [Int: QuestionAsker] = [:]
        for e in entries where e.kind == "permission" && e.toolKind == "question" {
            if let ask = e.ask { out[e.seq] = QuestionAsker(ask) }
        }
        return out
    }

    public var isAgent: Bool { who == .agent }

    /// Who asks in words, "" for the agent. `harness` is the harness's
    /// display name (“Claude Code”), `unnamedServer` the app's words for a
    /// server without a name (“an MCP server”).
    public func name(harness: String, unnamedServer: String) -> String {
        switch who {
        case .agent: ""
        case .server(let s): s
        case .unnamedServer: unnamedServer
        case .harness: harness
        }
    }

    /// The server's name beside “asks” in the card's head (“linear asks ·
    /// MCP server”): the tail is there only for a named server.
    public var namesServer: Bool {
        if case .server = who { return true }
        return false
    }

    /// What the asker's request is about for a row or a line: the question
    /// of a choice, the message of a confirmation, the host of a link.
    public func subject(question: String) -> String {
        switch kind {
        case .choose: question
        case .confirm: message.isEmpty ? question : message
        case .link: host.isEmpty ? question : host
        }
    }

    /// “linear: Which team gets the issue?”, the text alone for the agent.
    public static func attributed(_ text: String, to name: String) -> String {
        name.isEmpty || text.isEmpty ? text : name + ": " + text
    }

    // MARK: The transcript's lines

    /// How a question's decision line closed, from the daemon's words
    /// (“answered: Per order”, “answered: continue”, “answered: opened
    /// mcp.linear.app, waiting for the page”, “declined: …”).
    public enum Outcome: Equatable, Sendable {
        /// The answer in the daemon's words (a note beside a pick keeps its
        /// ` · “…”`).
        case chose(String)
        case continued
        case opened(host: String, waiting: Bool)
        case declined
        case withdrawn
        /// Closed without an answer (a cancelled turn).
        case unanswered
    }

    static let waitingTail = ", waiting for the page"
    static let doneTail = ": the page is done"

    /// The outcome a decision's first line says. `rest` is what follows
    /// the decision word.
    public func outcome(of line: String) -> (outcome: Outcome, rest: String) {
        let kind = line.components(separatedBy: ": ").first ?? ""
        let rest = line.range(of: ": ").map { String(line[$0.upperBound...]) } ?? line
        switch kind {
        case "answered":
            switch self.kind {
            case .confirm: return (.continued, rest)
            case .link:
                var words = rest
                let waiting = words.hasSuffix(Self.waitingTail)
                if waiting { words.removeLast(Self.waitingTail.count) }
                if words.hasPrefix("opened ") { words.removeFirst("opened ".count) }
                return (.opened(host: words.isEmpty ? host : words, waiting: waiting), rest)
            case .choose: return (.chose(rest), rest)
            }
        case "declined": return (.declined, rest)
        case "withdrawn": return (.withdrawn, rest)
        default: return (.unanswered, rest)
        }
    }

    /// Who a “<who>: the page is done” line names; nil for any other text.
    /// The daemon writes it when an MCP server says the page it asked for
    /// is done (a sign-in finished).
    public static func pageDoneWho(_ text: String) -> String? {
        let line = text.components(separatedBy: "\n").first ?? text
        guard line.hasSuffix(doneTail) else { return nil }
        let who = String(line.dropLast(doneTail.count))
        return who.isEmpty ? nil : who
    }

    /// Who the server's completion names for this link: the server, else
    /// its host (`cmp.Or(server, host)` in the daemon).
    public var pageWho: String { server.isEmpty ? host : server }

    /// The seqs of the “Opened … waiting for the page” decision entries
    /// whose page has reported done: a later system entry of the same who
    /// (each done line closes one open page, the earliest first). `askers`
    /// are the session's questions by request seq (the approval's
    /// `request_seq`, which an entry's `approval` id ends with).
    public static func finishedPages(entries: [Entry], askers: [Int: QuestionAsker]) -> Set<Int> {
        var open: [(seq: Int, who: String)] = []
        var done: Set<Int> = []
        for e in entries.sorted(by: { $0.seq < $1.seq }) {
            if e.kind == "decision", e.toolKind == "question",
               let asker = askers[requestSeq(of: e)], asker.kind == .link,
               case .opened(_, true) = asker.outcome(of: firstLine(e.text)).outcome {
                open.append((e.seq, asker.pageWho))
            } else if e.kind == "system", let who = pageDoneWho(e.text),
                      let i = open.firstIndex(where: { $0.who == who }) {
                done.insert(open.remove(at: i).seq)
            }
        }
        return done
    }

    /// The request seq an entry's `approval` id (“s1:24”) ends with.
    public static func requestSeq(of e: Entry) -> Int {
        Int(e.approval.split(separator: ":").last ?? "") ?? 0
    }

    private static func firstLine(_ text: String) -> String {
        text.components(separatedBy: "\n").first ?? text
    }
}
