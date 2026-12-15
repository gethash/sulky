import SulkyKit
import Testing

/// An MCP approval in words: the subject and the arguments as lines
/// (the daemon's `Approval.mcp` and compact-JSON `detail`).
struct MCPCallWordsTests {
    @Test func noMCPCallIsNoWords() {
        #expect(MCPCallWords(mcp: "", detail: #"{"a":1}"#) == nil)
    }

    @Test func aForeignToolReadsServerColonTool() throws {
        let w = try #require(MCPCallWords(mcp: "github.create_issue", detail: #"{"repo":"gethash/sulky","title":"Crash on start","draft":false,"labels":["bug","ui"],"n":7}"#))
        #expect(w.server == "github" && w.tool == "create_issue" && w.qualified == "github.create_issue")
        #expect(w.label == "github: create_issue" && w.phrase == nil && !w.isSulky)
        #expect(w.lines() == ["repo: gethash/sulky", "title: Crash on start", "draft: false", #"labels: ["bug","ui"]"#, "n: 7"])
    }

    @Test func noArgumentsNoLines() throws {
        #expect(try #require(MCPCallWords(mcp: "echo.whoami", detail: "")).lines().isEmpty)
    }

    @Test func theKeysKeepTheirOrderAndStringsAreDecoded() throws {
        let w = try #require(MCPCallWords(mcp: "x.y", detail: #"{"z":"a\"b\nc","a":"<ok>"}"#))
        #expect(w.arguments.map(\.key) == ["z", "a"])
        #expect(w.value("z") == "a\"b\nc" && w.value("a") == "<ok>")
    }

    @Test func aRowCutsLongValuesOnOneLine() throws {
        let w = try #require(MCPCallWords(mcp: "x.y", detail: #"{"body":"first line\nsecond line is long enough to be cut","k":"v"}"#))
        #expect(w.lines(maxValue: 20) == ["body: first line second li…", "k: v"])
        #expect(w.lines()[0] == "body: first line\nsecond line is long enough to be cut", "the card shows it whole")
    }

    @Test func aCutDetailIsReadAsFarAsItGoes() throws {
        // The daemon cuts at 500 characters and ends with an ellipsis.
        let w = try #require(MCPCallWords(mcp: "x.y", detail: #"{"title":"T","body":"Long text that ran out…"#))
        #expect(w.arguments.count == 2 && w.arguments[1].cut)
        #expect(w.lines() == ["title: T", "body: Long text that ran out…"])
        let n = try #require(MCPCallWords(mcp: "x.y", detail: #"{"a":{"b":[1,2"#))
        #expect(n.arguments == [MCPCallWords.Argument(key: "a", value: #"{"b":[1,2"#, cut: true)])
    }

    @Test func textThatIsNoObjectIsOneLineWithoutAKey() throws {
        let w = try #require(MCPCallWords(mcp: "x.y", detail: "just words"))
        #expect(w.lines() == ["just words"])
    }

    @Test func aToolNameWithoutAServerKeepsItAsTheTool() throws {
        let w = try #require(MCPCallWords(mcp: "lonely", detail: ""))
        #expect(w.server.isEmpty && w.label == "lonely" && w.qualified == "lonely")
    }

    @Test func sulkysOwnToolsGetPhrases() throws {
        func phrase(_ tool: String, _ args: String) throws -> MCPCallWords.Phrase? {
            try #require(MCPCallWords(mcp: "sulky." + tool, detail: args)).phrase
        }
        #expect(try phrase("pull_request", #"{"title":"Builder 2026.12.139\nmore","body":"b"}"#) == .pullRequest("Builder 2026.12.139"))
        #expect(try phrase("commit", #"{"message":"fix: tax\n\nbody"}"#) == .commit("fix: tax"))
        #expect(try phrase("start_workspace", #"{"name":"tax-tests","harness":"opencode"}"#) == .startWorkspace("tax-tests"))
        #expect(try phrase("send_prompt", #"{"workspace":"b","text":"go"}"#) == .prompt("b"))
        #expect(try phrase("wait", #"{}"#) == .wait(.every))
        #expect(try phrase("wait", #"{"workspaces":["a"]}"#) == .wait(.one("a")))
        #expect(try phrase("wait", #"{"workspaces":["a","b","c"],"timeout_s":5}"#) == .wait(.count(3)))
        #expect(try phrase("read_answer", #"{"workspace":"a"}"#) == .readAnswer("a"))
        #expect(try phrase("harnesses", "") == .listHarnesses)
        #expect(try phrase("workspaces", "") == .listWorkspaces)
        #expect(try phrase("pr_status", "") == .prStatus)
        #expect(try phrase("read_terminal", #"{"name":"run"}"#) == .readTerminal("run"))
        #expect(try phrase("read_terminal", "") == .readTerminal(""))
        #expect(try phrase("something_new", "") == nil, "an unknown tool reads as server: tool")
        #expect(try #require(MCPCallWords(mcp: "sulky.something_new", detail: "")).label == "sulky: something_new")
        #expect(try #require(MCPCallWords(mcp: "other.pull_request", detail: "")).phrase == nil, "only sulky's server")
    }

    @Test func aPermissionEntryNamesTheCallAndTheArgumentsAfterItsTitle() throws {
        let entry = Entry(seq: 7, kind: "permission", text: "sulky: pull_request\n" + #"{"title":"Builder 2026.12.139","draft":true}"#, mcp: "sulky.pull_request")
        let w = try #require(MCPCallWords(permission: entry))
        #expect(w.phrase == .pullRequest("Builder 2026.12.139"))
        #expect(w.lines() == ["title: Builder 2026.12.139", "draft: true"], "key: value lines, never the JSON")
    }

    @Test func aPermissionEntryWithoutArgumentsHasNone() throws {
        let w = try #require(MCPCallWords(permission: Entry(seq: 7, kind: "permission", text: "github: list_repos", mcp: "github.list_repos")))
        #expect(w.label == "github: list_repos" && w.arguments.isEmpty)
    }

    @Test func onlyAnMCPPermissionEntryIsACall() {
        #expect(MCPCallWords(permission: Entry(seq: 1, kind: "permission", text: "npm test")) == nil, "no mcp: a command")
        #expect(MCPCallWords(permission: Entry(seq: 1, kind: "tool_call", text: "sulky: wait", mcp: "sulky.wait")) == nil, "not a permission")
    }

    @Test func aDecisionEntryNamesTheCallWithoutArguments() throws {
        let entry = Entry(seq: 8, kind: "decision", text: "allow_once: sulky: pull_request", mcp: "sulky.pull_request")
        let w = try #require(MCPCallWords(decision: entry))
        #expect(w.phrase == .pullRequest("") && w.arguments.isEmpty)
        #expect(MCPCallWords(call: entry) == w)
        #expect(MCPCallWords(decision: Entry(seq: 8, kind: "decision", text: "allow_once: Run npm test")) == nil, "no mcp: a command")
        #expect(MCPCallWords(decision: Entry(seq: 8, kind: "permission", text: "x", mcp: "sulky.wait")) == nil, "not a decision")
        let ask = Entry(seq: 7, kind: "permission", text: "github: list_repos", mcp: "github.list_repos")
        #expect(MCPCallWords(call: ask)?.label == "github: list_repos")
        #expect(MCPCallWords(call: Entry(seq: 1, kind: "tool_call", text: "x", mcp: "sulky.wait")) == nil)
    }
}
