import Foundation
import SulkyKit
import Testing

/// Who asks and what kind of question it is (board 319).
struct QuestionAskerTests {
    private static let team = QuestionField(id: "team", kind: "choice", question: "Which team gets the issue?",
                                            options: [QuestionOption(value: "eng", label: "Engineering")])
    private static let cont = QuestionField(id: "continue", kind: "choice", options: [QuestionOption(value: "continue", label: "Continue")])
    private static let opened = QuestionField(id: "opened", kind: "choice", options: [QuestionOption(value: "opened", label: "Opened")])

    private static func link(server: String = "linear") -> Question {
        Question(fields: [opened], from: "mcp", server: server,
                 link: QuestionLink(url: "https://mcp.linear.app/authorize?state=1", host: "mcp.linear.app", elicitationId: "e1"),
                 message: "Authenticate with MCP server linear.")
    }

    @Test func theAgentNamesNobody() {
        let a = QuestionAsker(Question(fields: [Self.team]))
        #expect(a.isAgent && a.kind == .choose)
        #expect(a.name(harness: "Claude Code", unnamedServer: "an MCP server") == "")
        #expect(QuestionAsker(Question(fields: [Self.team], from: "agent")).isAgent)
    }

    @Test func aServerIsNamedOrUnnamed() {
        let named = QuestionAsker(Question(fields: [Self.team], from: "mcp", server: "linear", message: "Which team gets the issue?"))
        #expect(named.who == .server("linear") && named.namesServer)
        #expect(named.name(harness: "Claude Code", unnamedServer: "an MCP server") == "linear")
        let unnamed = QuestionAsker(Question(fields: [Self.team], from: "mcp"))
        #expect(unnamed.who == .unnamedServer && !unnamed.namesServer)
        #expect(unnamed.name(harness: "Claude Code", unnamedServer: "an MCP server") == "an MCP server")
    }

    @Test func theHarnessIsNamedByTheApp() {
        let a = QuestionAsker(Question(fields: [Self.team], from: "harness"))
        #expect(a.who == .harness)
        #expect(a.name(harness: "Claude Code", unnamedServer: "an MCP server") == "Claude Code")
    }

    @Test func theKindComesFromTheQuestion() {
        #expect(QuestionAsker(Question(fields: [Self.team])).kind == .choose)
        let confirm = QuestionAsker(Question(fields: [Self.cont], from: "harness", confirm: true, message: "Enable the plugin?"))
        #expect(confirm.kind == .confirm)
        let link = QuestionAsker(Self.link())
        #expect(link.kind == .link && link.host == "mcp.linear.app" && link.url.hasPrefix("https://"))
    }

    /// What the row and the lines are about, and who is put in front.
    @Test func theSubjectPerKind() {
        #expect(QuestionAsker(Question(fields: [Self.team])).subject(question: "Which team?") == "Which team?")
        #expect(QuestionAsker(Question(fields: [Self.cont], confirm: true, message: "Enable it?")).subject(question: "x") == "Enable it?")
        #expect(QuestionAsker(Self.link()).subject(question: "x") == "mcp.linear.app")
        #expect(QuestionAsker.attributed("Which team?", to: "linear") == "linear: Which team?")
        #expect(QuestionAsker.attributed("Which team?", to: "") == "Which team?")
    }

    @Test func questionTextPrefersTheMessage() {
        #expect(Question(fields: [Self.team]).text == "Which team gets the issue?")
        #expect(Question(fields: [Self.team], from: "mcp", message: "Pick one").text == "Pick one")
    }

    @Test func aDecisionLineSaysHowItClosed() {
        let link = QuestionAsker(Self.link())
        #expect(link.outcome(of: "answered: opened mcp.linear.app, waiting for the page").outcome == .opened(host: "mcp.linear.app", waiting: true))
        #expect(link.outcome(of: "answered: opened mcp.linear.app").outcome == .opened(host: "mcp.linear.app", waiting: false))
        #expect(link.outcome(of: "declined: Authenticate with MCP server linear.").outcome == .declined)
        let confirm = QuestionAsker(Question(fields: [Self.cont], confirm: true, message: "Enable it?"))
        #expect(confirm.outcome(of: "answered: continue").outcome == .continued)
        let choose = QuestionAsker(Question(fields: [Self.team]))
        #expect(choose.outcome(of: "answered: Engineering · “today”").outcome == .chose("Engineering · “today”"))
        #expect(choose.outcome(of: "withdrawn: Which team?").outcome == .withdrawn)
        #expect(choose.outcome(of: "cancelled: Which team?").outcome == .unanswered)
    }

    @Test func aDoneLineNamesWho() {
        #expect(QuestionAsker.pageDoneWho("linear: the page is done") == "linear")
        #expect(QuestionAsker.pageDoneWho("the page is done") == nil)
        #expect(QuestionAsker.pageDoneWho("linear: something else") == nil)
    }

    private func decision(_ seq: Int, request: Int, _ text: String) -> Entry {
        Entry(seq: seq, kind: "decision", text: text, toolKind: "question", approval: "s1:\(request)")
    }

    private func done(_ seq: Int, _ who: String) -> Entry {
        Entry(seq: seq, kind: "system", text: who + ": the page is done")
    }

    /// A done line closes the earliest open page of its who; a page with no
    /// done line yet, or another server's, stays waiting.
    @Test func aDoneLineClosesItsPage() {
        let askers: [Int: QuestionAsker] = [10: QuestionAsker(Self.link(server: "linear")), 20: QuestionAsker(Self.link(server: "github")),
                                            30: QuestionAsker(Self.link(server: "linear"))]
        let entries = [
            decision(11, request: 10, "answered: opened mcp.linear.app, waiting for the page"),
            decision(21, request: 20, "answered: opened mcp.linear.app, waiting for the page"),
            done(22, "linear"),
            decision(31, request: 30, "answered: opened mcp.linear.app, waiting for the page"),
        ]
        #expect(QuestionAsker.finishedPages(entries: entries, askers: askers) == [11])
        #expect(QuestionAsker.finishedPages(entries: entries + [done(40, "github"), done(41, "linear")], askers: askers) == [11, 21, 31])
    }

    /// The askers come from the permission entries' `ask`, closed questions
    /// included; the agent's own plain choice has none and is left out.
    @Test func askersComeFromTheTranscriptEntries() {
        let entries = [
            Entry(seq: 10, kind: "permission", text: "Enable it?", toolKind: "question", ask: EntryAsk(from: "harness", kind: "confirm")),
            Entry(seq: 11, kind: "decision", text: "answered: continue", toolKind: "question", approval: "s1:10"),
            Entry(seq: 20, kind: "permission", text: "Authenticate", toolKind: "question", ask: EntryAsk(from: "mcp", server: "linear", kind: "link", host: "mcp.linear.app")),
            Entry(seq: 30, kind: "permission", text: "Which team?", toolKind: "question", ask: EntryAsk(from: "mcp")),
            Entry(seq: 40, kind: "permission", text: "Rounding?", toolKind: "question"),
            Entry(seq: 50, kind: "permission", text: "Run ls", toolKind: "execute", ask: EntryAsk(from: "mcp", server: "x")),
        ]
        let askers = QuestionAsker.askers(entries: entries)
        #expect(Set(askers.keys) == [10, 20, 30])
        #expect(askers[10]?.kind == .confirm && askers[10]?.who == .harness)
        #expect(askers[20]?.kind == .link && askers[20]?.who == .server("linear") && askers[20]?.host == "mcp.linear.app" && askers[20]?.pageWho == "linear")
        #expect(askers[30]?.kind == .choose && askers[30]?.who == .unnamedServer)
        #expect(QuestionAsker.requestSeq(of: entries[1]) == 10)
        #expect(QuestionAsker(nil).isAgent)
        // A link without a server is named by its host, and an opened page finishes.
        let page = [Entry(seq: 5, kind: "permission", toolKind: "question", ask: EntryAsk(from: "mcp", kind: "link", host: "mcp.linear.app")),
                    Entry(seq: 6, kind: "decision", text: "answered: opened mcp.linear.app, waiting for the page", toolKind: "question", approval: "s1:5"),
                    Entry(seq: 7, kind: "system", text: "mcp.linear.app: the page is done")]
        #expect(QuestionAsker.finishedPages(entries: page, askers: QuestionAsker.askers(entries: page)) == [6])
    }

    @Test func aPageWithoutAServerIsNamedByItsHost() {
        let askers = [10: QuestionAsker(Self.link(server: ""))]
        let entries = [decision(11, request: 10, "answered: opened mcp.linear.app, waiting for the page"), done(12, "mcp.linear.app")]
        #expect(QuestionAsker.finishedPages(entries: entries, askers: askers) == [11])
    }

    @Test func aDoneLineBeforeTheAnswerClosesNothing() {
        let askers = [10: QuestionAsker(Self.link())]
        let entries = [done(5, "linear"), decision(11, request: 10, "answered: opened mcp.linear.app, waiting for the page")]
        #expect(QuestionAsker.finishedPages(entries: entries, askers: askers).isEmpty)
    }

    /// A confirmation's or a link's one field only stands in for the
    /// answer: no rows to pick, nothing required, accepting takes no content.
    @Test func aSyntheticFieldIsNoPick() throws {
        let required = QuestionField(id: "continue", kind: "choice", required: true, options: [QuestionOption(value: "continue", label: "Continue")])
        var confirm = QuestionDraft(Question(fields: [required], confirm: true, message: "Enable it?"))
        #expect(confirm.isSynthetic && confirm.rows.isEmpty && confirm.canSend && confirm.canGoOn)
        let picked = confirm.pick(0)
        #expect(!picked)
        #expect(try confirm.answers().isEmpty)
        let link = QuestionDraft(Self.link())
        #expect(link.isSynthetic && link.canSend)
        #expect(try link.answers().isEmpty)
        #expect(!QuestionDraft(Question(fields: [Self.team])).isSynthetic)
    }
}
