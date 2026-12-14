import Foundation
import SulkyKit
import Testing

/// The composer's pure rules: the first character, `@`
/// anywhere, paste folding, a `!` run's end and its failed tests,
/// references back from the editor.
struct ComposerTests {
    @Test func testPrefixModes() {
        #expect(ComposerPrefix.mode(of: "/compact") == .command)
        #expect(ComposerPrefix.mode(of: "!npm test") == .shell)
        #expect(ComposerPrefix.mode(of: "#note") == .memory)
        #expect(ComposerPrefix.mode(of: "look at /tmp") == .plain)
        #expect(ComposerPrefix.mode(of: " !not first") == .plain)
        #expect(ComposerPrefix.command(in: "/comp") == "comp")
        #expect(ComposerPrefix.command(in: "/compact now") == nil)
        #expect(ComposerPrefix.body(of: "!  npm test -- cart ") == "npm test -- cart")
    }

    @Test func testReferenceAnywhere() {
        let t = "Look at @tot"
        let r = ComposerPrefix.reference(in: t, caret: (t as NSString).length)
        #expect(r?.query == "tot" && r?.range == NSRange(location: 8, length: 4))
        #expect(ComposerPrefix.reference(in: "@", caret: 1)?.query == "")
        // Inside a word it is no reference, and a space ends one.
        #expect(ComposerPrefix.reference(in: "me@example", caret: 10) == nil)
        #expect(ComposerPrefix.reference(in: "@tot and", caret: 8) == nil)
        // The caret before the end: the query up to the caret.
        #expect(ComposerPrefix.reference(in: "@total.ts", caret: 4)?.query == "tot")
        // A token before it does not count as text.
        #expect(ComposerPrefix.reference(in: "\u{FFFC}@a", caret: 3) == nil)
        #expect(ComposerPrefix.reference(in: "\u{FFFC} @a", caret: 4)?.query == "a")
    }

    @Test func testPasteFolding() {
        #expect(!PasteFold.folds(Array(repeating: "x", count: 12).joined(separator: "\n")))
        #expect(PasteFold.folds(Array(repeating: "x", count: 13).joined(separator: "\n")))
        #expect(!PasteFold.folds(Array(repeating: "x", count: 12).joined(separator: "\n") + "\n"), "a trailing newline adds no line")
        #expect(!PasteFold.folds(String(repeating: "a", count: 1000)))
        #expect(PasteFold.folds(String(repeating: "a", count: 1001)))
        #expect(PasteFold.lines("one\ntwo\n") == 2)
        #expect(PasteFold.lines("") == 0)
    }

    @Test func testShellRunScan() {
        let out = """
        ✓ 41 passed
        ✗ mixed cart
        ✗ discount


        """
        let s = ShellRun.scan(out)
        #expect(s.lines == 3 && s.tail == ["✓ 41 passed", "✗ mixed cart", "✗ discount"])
        #expect(ShellRun.scan("").lines == 0)
        #expect(ShellRun.plain("a\u{1B}[31mred\u{1B}[0m\r\nb\rc") == "ared\nc")
        var r = ShellRun(command: "npm test")
        #expect(r.attachment == nil, "no terminal yet")
        r.terminal = "w1:npm-2"
        #expect(r.terminalName == "npm-2")
        #expect(r.attachment?.terminal?.lines == 200)
        r.running = false
        r.lines = 84
        #expect(r.attachment?.terminal?.lines == 87)
    }

    @Test func testRetokenizeFromEditor() {
        let a = ComposerToken(kind: .file, label: "@web/a.ts", attachment: Attachment(path: "/w/web/a.ts"))
        let b = ComposerToken(kind: .lines, label: "@b.ts:1-2", attachment: Attachment(path: "/w/web/b.ts"))
        let (t, kept) = ComposerToken.retokenize("see @web/a.ts and not b", tokens: [a, b])
        #expect(t == "see \u{FFFC} and not b" && kept == [a])
        let (t2, kept2) = ComposerToken.retokenize("@b.ts:1-2 then @web/a.ts", tokens: [a, b])
        #expect(t2 == "\u{FFFC} then \u{FFFC}" && kept2.map(\.label) == ["@b.ts:1-2", "@web/a.ts"])
        let c = ComposerToken(kind: .lines, label: "@web/a.ts:3-4", attachment: Attachment(path: "/w/web/a.ts"))
        let (t3, kept3) = ComposerToken.retokenize("@web/a.ts:3-4 and @web/a.ts", tokens: [a, c])
        #expect(t3 == "\u{FFFC} and \u{FFFC}" && kept3.map(\.label) == ["@web/a.ts:3-4", "@web/a.ts"])
    }

    /// A `!` run's failed tests from the summary its runner ends with.
    @Test func testFailedTestsFromSummaries() {
        let go = """
        === RUN   TestA
        --- FAIL: TestA (0.00s)
            --- FAIL: TestA/sub (0.00s)
        --- FAIL: TestB (0.01s)
        FAIL
        FAIL\texample.com/cart\t0.012s
        """
        #expect(TestSummary.failures(go) == 2, "top-level tests, not subtests")
        #expect(TestSummary.failures("Test Suites: 1 failed, 3 passed, 4 total\nTests:       2 failed, 1 skipped, 10 passed, 13 total\nTime: 1.2 s") == 2)
        #expect(TestSummary.failures(" Test Files  1 failed | 3 passed (4)\n      Tests  3 failed | 9 passed (12)\n   Start at  14:02:11") == 3)
        #expect(TestSummary.failures("FAILED tests/test_tax.py::test_round\n======== 2 failed, 5 passed in 0.31s ========") == 2)
        #expect(TestSummary.failures("..F\n3 passed, 1 failed in 0.05s") == 1)
        #expect(TestSummary.failures("test result: FAILED. 3 passed; 2 failed; 0 ignored; 0 measured; 0 filtered out\n\ntest result: FAILED. 1 passed; 1 failed; 0 ignored") == 3)
        #expect(TestSummary.failures("\t Executed 4 tests, with 1 failure (0 unexpected) in 0.1 (0.1) seconds\n\t Executed 12 tests, with 2 failures (0 unexpected) in 0.3 (0.3) seconds") == 2, "the last summary: the whole run")
        #expect(TestSummary.failures("✘ Test run with 5 tests in 2 suites failed after 0.012 seconds with 2 issues.") == 2)
        // Passing runs and other output name no failures.
        #expect(TestSummary.failures("Tests:       10 passed, 10 total") == nil)
        #expect(TestSummary.failures("test result: ok. 4 passed; 0 failed; 0 ignored") == nil)
        #expect(TestSummary.failures("======== 5 passed in 0.31s ========") == nil)
        #expect(TestSummary.failures("Executed 3 tests, with 0 failures (0 unexpected)") == nil)
        #expect(TestSummary.failures("build failed: 2 errors") == nil)
    }
}

/// ⇧⇥ before the agent starts: the stop it will start in.
struct StartStopsTests {
    @Test func cyclesTheWholeRing() {
        #expect(StartStops.next(from: "", guarded: false, forward: true) == "plan", "the agent's own mode: ⇧⇥ goes to Plan")
        #expect(StartStops.next(from: "", guarded: false, forward: false) == "auto")
        #expect(StartStops.next(from: "plan", guarded: false, forward: true) == "ask")
        #expect(StartStops.next(from: "auto", guarded: false, forward: true) == "plan", "wraps from Auto to Plan")
        #expect(StartStops.next(from: "plan", guarded: false, forward: false) == "auto")
    }

    @Test func aGuardedProjectSkipsTheStopsThatAskLess() {
        #expect(StartStops.ring(guarded: true) == ["plan", "ask"])
        #expect(StartStops.next(from: "ask", guarded: true, forward: true) == "plan")
        #expect(StartStops.next(from: "edits", guarded: true, forward: true) == "plan", "a stop the ring skips starts over")
        #expect(StartStops.next(from: "", guarded: true, forward: false) == "ask")
    }
}
