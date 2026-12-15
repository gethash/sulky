import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// An MCP approval in words wherever the app says what it asks: the inbox
/// row, the card's label and block, the result line; and the compact
/// proposal card's first line.
@MainActor struct MCPApprovalTests {
    private func call(_ mcp: String, _ detail: String, subagent: String = "") -> Approval {
        Approval(id: "a1", sessionId: "s1", requestSeq: 4, toolKind: "execute", title: "echo: whoami", detail: detail, mcp: mcp, subagent: subagent)
    }

    @Test func aForeignToolReadsServerColonTool() {
        let a = call("github.create_issue", #"{"repo":"gethash/sulky","title":"Crash"}"#)
        #expect(Ask.approvalDetail(a).plain == "github: create_issue", "no “run”, no JSON")
        #expect(String(localized: ApprovalCard.what(a)) == "github: create_issue")
        #expect(a.subject() == "repo: gethash/sulky\ntitle: Crash")
        #expect(Ask.approvalDetail(call("github.create_issue", "", subagent: "Find callers")).plain == "subagent: github: create_issue")
    }

    @Test func sulkysOwnToolsUseSulkysWords() {
        let a = call("sulky.pull_request", #"{"title":"Builder 2026.12.139","body":"Adds a thing\nand more"}"#)
        #expect(Ask.approvalDetail(a).plain == "propose pull request “Builder 2026.12.139”")
        #expect(String(localized: ApprovalCard.what(a)) == "Propose pull request", "the card's label has no subject: the arguments say it")
        #expect(a.mcpCall?.bareWords == "propose pull request")
        #expect(Ask.approvalDetail(call("sulky.wait", #"{"workspaces":["a","b"]}"#)).plain == "wait for 2 workspaces")
        #expect(Ask.approvalDetail(call("sulky.commit", #"{"message":"fix: tax\n\nbody"}"#)).plain == "commit “fix: tax”")
        #expect(Ask.approvalDetail(call("sulky.something_new", "")).plain == "sulky: something_new")
    }

    @Test func aDecisionOfAnMCPCallReadsInWordsToo() throws {
        let sulky = Entry(seq: 8, kind: "decision", text: "allow_once: sulky: pull_request", mcp: "sulky.pull_request")
        #expect(try #require(MCPCallWords(call: sulky)).lineWords == "Propose pull request", "no subject: the decision names no arguments")
        let github = Entry(seq: 9, kind: "decision", text: "reject_once: github: create_issue", mcp: "github.create_issue")
        #expect(try #require(MCPCallWords(call: github)).lineWords == "github: create_issue")
        // The decision's own outcome word stays what the decision row says.
        #expect(ToolLine.decision(sulky.text)?.words == String(localized: "allowed once", comment: "Tool line: a decision"))
        #expect(ToolLine.decision(github.text)?.allowed == false)
    }

    @Test func aRowCutsTheArgumentsOnOneLineButTheCardShowsThemWhole() {
        let long = String(repeating: "x", count: 200)
        let a = call("github.create_issue", #"{"body":"\#(long)"}"#)
        #expect(a.subject(maxValue: 20) == "body: " + String(repeating: "x", count: 20) + "…")
        #expect(a.subject() == "body: " + long)
        #expect(call("echo.whoami", "").subject().isEmpty, "no arguments: no block")
    }

    @Test func otherApprovalsReadAsBefore() {
        let run = Approval(toolKind: "execute", title: "Run npm test", detail: "npm test -- --watch=false")
        #expect(Ask.approvalDetail(run).plain == "run npm test -- --watch=false")
        #expect(run.subject() == "npm test -- --watch=false")
        #expect(String(localized: ApprovalCard.what(run)) == "Run a command")
    }

    @Test func theProposalCardShowsTheBodysFirstLine() {
        #expect(ProposalCard.firstLine("\n  First line.\n\nSecond.") == "First line.")
        #expect(ProposalCard.firstLine("") == nil)
        #expect(ProposalCard.firstLine(" \n \n") == nil)
    }
}
