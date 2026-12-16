import SulkyKit
import Testing

/// sulky's own tools on the step trail, worded by what they did to the
/// workspaces in each state, with a short line of the answer under them
/// (the TUI's TestSulkyWords, case for case).
struct SulkyWordsTests {
    static let start = SulkyInput(prompt: "Write the tax tests\nall of them", harness: "opencode", model: "Sonnet 5.5", name: "tax-tests")

    struct Case: CustomTestStringConvertible {
        let name: String
        let call: SulkyCall
        var status = ""
        var failed = false
        let want: SulkyWords
        var testDescription: String { name }
    }

    static let cases: [Case] = [
        Case(name: "start running", call: SulkyCall(tool: "start_workspace", input: start), status: "in_progress",
             want: SulkyWords(kind: .startWorkspace("tax-tests"), state: .running, harness: "opencode", model: "Sonnet 5.5", detail: "Write the tax tests")),
        Case(name: "proposed", call: SulkyCall(tool: "start_workspace", input: start, result: "Proposed (proposal p1). The person decides…"), status: "completed",
             want: SulkyWords(kind: .proposedWorkspace("tax-tests"), state: .done, harness: "opencode", model: "Sonnet 5.5", detail: "Write the tax tests")),
        Case(name: "started", call: SulkyCall(tool: "start_workspace", input: start, result: "Started workspace shop/tax-tests. Its agent begins…"), status: "completed",
             want: SulkyWords(kind: .startedWorkspace("shop/tax-tests"), state: .done, harness: "opencode", model: "Sonnet 5.5", detail: "Write the tax tests")),
        Case(name: "start failed", call: SulkyCall(tool: "start_workspace", input: start, result: "harness \"x\" is not installed"), status: "failed",
             want: SulkyWords(kind: .startWorkspace("tax-tests"), state: .failed, harness: "opencode", model: "Sonnet 5.5", detail: "harness \"x\" is not installed")),
        Case(name: "start unread", call: SulkyCall(tool: "start_workspace"),
             want: SulkyWords(kind: .startWorkspace(""), state: .running)),
        Case(name: "prompted", call: SulkyCall(tool: "send_prompt", input: SulkyInput(workspace: "tax-tests", text: "Also cover refunds"), result: "Sent to shop/tax-tests."), status: "completed",
             want: SulkyWords(kind: .prompt("tax-tests"), state: .done, detail: "Also cover refunds")),
        Case(name: "queued", call: SulkyCall(tool: "send_prompt", input: SulkyInput(workspace: "tax-tests", text: "x"), result: "Queued for shop/tax-tests: …"), status: "completed",
             want: SulkyWords(kind: .queuedPrompt("tax-tests"), state: .done, detail: "x")),
        Case(name: "prompt failed", call: SulkyCall(tool: "send_prompt", input: SulkyInput(workspace: "b", text: "Do b"), result: "no workspace b"), status: "failed",
             want: SulkyWords(kind: .prompt("b"), state: .failed, detail: "no workspace b")),
        Case(name: "waiting", call: SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["a", "b", "c"])), status: "in_progress",
             want: SulkyWords(kind: .wait(.count(3)), state: .running)),
        Case(name: "waited", call: SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["a", "b", "c"]), result: "Changed:\nshop/a: waits for input\nshop/b: ended"), status: "completed",
             want: SulkyWords(kind: .wait(.count(3)), state: .done, detail: "shop/a: waits for input · shop/b: ended")),
        Case(name: "waited one", call: SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["docs"]), result: "Nothing changed within 4s. Call wait again to keep waiting."), status: "completed",
             want: SulkyWords(kind: .wait(.one("docs")), state: .done, detail: "Nothing changed within 4s")),
        Case(name: "waited all", call: SulkyCall(tool: "wait", input: SulkyInput(), result: "Nothing to wait for: no agent you started is working."), status: "completed",
             want: SulkyWords(kind: .wait(.every), state: .done, detail: "Nothing to wait for")),
        Case(name: "wait failed by entry", call: SulkyCall(tool: "wait", input: SulkyInput(), result: "daemon not reachable"), status: "in_progress", failed: true,
             want: SulkyWords(kind: .wait(.every), state: .failed, detail: "daemon not reachable")),
        Case(name: "read", call: SulkyCall(tool: "read_answer", input: SulkyInput(workspace: "docs"), result: "shop/docs (waits for input):\nThe docs are done.\nMore."), status: "completed",
             want: SulkyWords(kind: .readAnswer("docs"), state: .done, detail: "The docs are done.")),
        Case(name: "harnesses", call: SulkyCall(tool: "harnesses", result: "claude: …"), status: "completed",
             want: SulkyWords(kind: .listHarnesses, state: .done)),
        Case(name: "commit", call: SulkyCall(tool: "commit", input: SulkyInput(message: "Round per line\n\nbody"), result: "shop: committed abc123 (2 files)"), status: "completed",
             want: SulkyWords(kind: .commit("Round per line"), state: .done, detail: "shop: committed abc123 (2 files)")),
        Case(name: "pr proposed", call: SulkyCall(tool: "pull_request", input: SulkyInput(title: "Tax"), result: "Proposed the pull request \"Tax\" for shop/tax."), status: "completed",
             want: SulkyWords(kind: .proposedPullRequest("Tax"), state: .done)),
        Case(name: "pr opened", call: SulkyCall(tool: "pull_request", input: SulkyInput(title: "Tax"), result: "Opened #4"), status: "completed",
             want: SulkyWords(kind: .openPullRequest("Tax"), state: .done)),
        Case(name: "pr status", call: SulkyCall(tool: "pr_status", result: "#4 open, checks passing\nmore"), status: "completed",
             want: SulkyWords(kind: .prStatus, state: .done, detail: "#4 open, checks passing")),
        Case(name: "terminal read", call: SulkyCall(tool: "read_terminal", input: SulkyInput(name: "run"), result: "run · running · last 40 lines\nlisten :3000"),
             status: "completed", want: SulkyWords(kind: .readTerminal("run"), state: .done, detail: "run · running · last 40 lines")),
        Case(name: "terminals listed", call: SulkyCall(tool: "read_terminal", input: SulkyInput(), result: "run · running\nshell · ended"), status: "completed",
             want: SulkyWords(kind: .readTerminal(""), state: .done)),
        Case(name: "terminal failed", call: SulkyCall(tool: "read_terminal", input: SulkyInput(name: "dev"), result: "no terminal dev"), status: "failed",
             want: SulkyWords(kind: .readTerminal("dev"), state: .failed, detail: "no terminal dev")),
        Case(name: "unknown tool", call: SulkyCall(tool: "brew_coffee"), status: "completed",
             want: SulkyWords(kind: .other("brew_coffee"), state: .done)),
    ]

    @Test(arguments: cases) func words(_ c: Case) {
        #expect(c.call.words(status: c.status, failed: c.failed) == c.want)
    }

    /// OpenCode's code runs several of sulky's tools in one call: each is
    /// worded in the call's state, in order.
    @Test func severalCallsInOne() {
        let call = SulkyCall(tool: "send_prompt", input: SulkyInput(workspace: "docs", text: "go"), result: "Sent to shop/docs.",
                             more: [SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["docs"]))])
        var want = SulkyWords(kind: .prompt("docs"), state: .done, detail: "go")
        want.more = [SulkyWords(kind: .wait(.one("docs")), state: .done)]
        #expect(call.words(status: "completed") == want)
    }

    /// A start names the stop it asks for unless it is ask (issue #7).
    @Test func startNamesItsStop() {
        func stop(_ value: String) -> String {
            SulkyCall(tool: "start_workspace", input: SulkyInput(harness: "opencode", name: "a", stop: value), result: "Proposed (proposal p1).")
                .words(status: "completed").stop
        }
        #expect(stop("plan") == "plan")
        #expect(stop("auto") == "auto")
        #expect(stop("ask") == "")
        #expect(stop("") == "")
        let prompt = SulkyCall(tool: "send_prompt", input: SulkyInput(stop: "plan", workspace: "a", text: "go")).words(status: "completed")
        #expect(prompt.stop == "")
    }

    /// The model is named as its harness lists it; an unlisted one loses
    /// its provider (the TUI's TestSulkyModelLabel).
    @Test func modelDisplayName() {
        let names: (String, String) -> String? = { h, v in h == "opencode" && v == "sonnet-5.5" ? "Sonnet 5.5" : nil }
        func model(_ value: String, _ resolve: ((String, String) -> String?)?) -> String {
            let input = SulkyInput(harness: "opencode", model: value, name: "a")
            return SulkyCall(tool: "start_workspace", input: input).words(status: "in_progress", modelName: resolve).model
        }
        #expect(model("sonnet-5.5", names) == "Sonnet 5.5")
        #expect(model("anthropic/other-1", names) == "other-1")
        #expect(model("sonnet-5.5", nil) == "sonnet-5.5")
        #expect(model("", names) == "")
    }
}
