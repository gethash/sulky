import SulkyKit
import SwiftUI
@testable import Sulky

/// Command runs and the IN/OUT card (boards 15i and 15j): a stretch of
/// calls folded into one node of the spine, an opened command with its
/// facts.
extension Fixtures {
    static let testOutput = """
    ✓ src/cart/format.test.ts (6 tests) 4ms
    ✓ src/cart/round.test.ts (11 tests) 6ms
    ✓ src/cart/shipping.test.ts (9 tests) 11ms
    ✓ src/cart/tax.test.ts (22 tests) 14ms
    ✓ src/cart/total.test.ts (14 tests) 18ms

     Test Files  12 passed (12)
          Tests  43 passed (43)
    """

    static let failedOutput = """
     ✓ src/cart/total.test.ts (14 tests) 18ms
     ✗ src/cart/tax.test.ts > discount on taxed shipping
       AssertionError: expected 7.15 to be 7.14
         ❯ src/cart/tax.test.ts:88:31

     Test Files  1 failed | 11 passed (12)
          Tests  2 failed | 41 passed (43)
    """

    static func runCall(_ seq: Int, _ command: String, kind: String = "execute", status: String = "completed", output: String = "",
                        exit: Int? = nil, cwd: String = "", took: Int = 200, at: Int = 100) -> Entry {
        let verb = kind == "read" ? "Read" : kind == "search" ? "Grep" : "Run"
        let start = Int(now.timeIntervalSince1970 * 1000) - (at - seq) * 12_000
        return Entry(seq: seq, ts: start, kind: "tool_call", text: "\(verb) \(command)", toolCallId: "g\(seq)", toolKind: kind, toolStatus: status,
                     output: output, hasOutput: !output.isEmpty, command: kind == "execute" ? command : "", cwd: cwd, exitCode: exit,
                     startedTs: start, endedTs: start + took)
    }

    /// 15i panel 2: seven calls, a message, an edit.
    static var runTurn: [Entry] {
        [
            Entry(seq: 1, ts: ago(300), kind: "prompt", text: "Find where tax is rounded and make the cart round once per order. Run the cart tests."),
            Entry(seq: 2, ts: ago(290), kind: "message", text: "I'll look at the cart files first, then move the rounding into `orderTotal()`."),
            runCall(3, "git ls-files | head -100", output: "src/cart/tax.ts\nsrc/cart/round.ts", took: 300),
            runCall(4, "rg -n \"roundTax|Math.round\" src", output: "src/cart/round.ts:3:export function roundTax", took: 200),
            runCall(5, "src/cart/tax.ts", kind: "read", took: 100),
            runCall(6, "src/cart/round.ts", kind: "read", took: 100),
            runCall(7, "src/cart/total.ts", kind: "read", took: 100),
            runCall(8, "mkdir -p tmp/cache", took: 100),
            runCall(9, "git status --short", output: " M src/cart/tax.ts\n?? tmp/", took: 100),
            Entry(seq: 10, ts: ago(100), kind: "message", text: "Tax rounds per line in `round.ts`. I'll round once in `orderTotal()`, then run the tests."),
            Entry(seq: 11, ts: ago(90), kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "g11", toolKind: "edit", toolStatus: "completed"),
        ]
    }
}

extension GalleryScene {
    @MainActor static func runList(_ entries: [Entry], runs: [String: Bool] = [:], keepOpen: Bool = false, open: [String: Bool] = [:],
                                   opened: [String] = [], fold: Bool = true) -> some View {
        let store = ToolOutputs(session: "gallery") { _, _ in nil }
        for id in opened { store.setOpen(id, true) }
        let folds = TurnFolds()
        folds.runs = runs
        return VStack(alignment: .leading, spacing: StepTrail.blockGap) {
            ForEach(fold ? TranscriptBlock.folded(TranscriptBlock.blocks(entries), open: open, runs: runs, keepOpen: keepOpen) : TranscriptBlock.blocks(entries)) { TranscriptBlockView(block: $0) }
        }
        .environment(\.turnFolds, folds)
        .environment(\.toolOutputs, store)
        .environment(\.expandToolOutput, keepOpen)
    }
}

extension Scenes {
    static let commandRunScenes: [GalleryScene] = [
        GalleryScene(id: "15i-command-runs", source: .board, title: "Command runs: a run of calls folds into one node", width: 760) {
            let turn = Fixtures.runTurn
            // The running turn: no turn end, the first stretch (3, 4, 5, 6, 7, 8, 9) folds.
            let key = TurnFolds.runKey(call: "g3")
            let failedTurn: [Entry] = [
                Entry(seq: 1, ts: Fixtures.ago(300), kind: "prompt", text: "Run the cart tests."),
                Entry(seq: 2, ts: Fixtures.ago(290), kind: "message", text: "The tests fail on the discount case. Let me look at the test and the rounding again."),
                Fixtures.runCall(3, "src/cart/tax.test.ts", kind: "read"),
                Fixtures.runCall(4, "src/cart/tax.ts", kind: "read"),
                Fixtures.runCall(5, "git log -3 --oneline"),
                Fixtures.runCall(6, "npm test -- cart", status: "failed", output: Fixtures.failedOutput, exit: 2, took: 4200),
                Fixtures.runCall(7, "git status --short", took: 100),
            ]
            return AnyView(VStack(alignment: .leading, spacing: 18) {
                Caption("The turn so far: its seven calls are one head, closed; the message and the edit stay as they are")
                GalleryScene.runList(turn)
                Caption("Opened by a click: its calls are the rows they were, the edit stands alone")
                GalleryScene.runList(turn, runs: [key: true])
                Caption("A failed call stays a row under its head, its card open")
                GalleryScene.runList(failedTurn, opened: [])
                Caption("⌥⌘O: every fold open, every command a card")
                GalleryScene.runList(Array(turn.prefix(6)), keepOpen: true)
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "15j-command-card", source: .board, title: "An opened command: IN, OUT and its facts", width: 720) {
            let short = Fixtures.runCall(2, "npm test -- cart", output: Fixtures.testOutput, took: 4200)
            var long = Fixtures.runCall(3, "git diff --stat origin/main...HEAD && npm run lint -- --max-warnings=0 src/cart src/checkout src/invoice && docker compose -f compose.dev.yml run --rm web npm test -- cart checkout invoice --reporter=dot --coverage=false",
                                        output: " src/cart/tax.ts | 15 ++++++---\n 2 files changed, 18 insertions(+), 3 deletions(-)", took: 38_000)
            long.text = "Run git diff --stat origin/main...HEAD && npm run lint …"
            let failed = Fixtures.runCall(4, "npm test -- cart", status: "failed", output: Fixtures.failedOutput, exit: 2, took: 4200)
            let folder = Fixtures.runCall(5, "npm run build", output: "> vite build\n✓ built in 20.9s", cwd: "web", took: 21_000)
            let silent = Fixtures.runCall(6, "mkdir -p tmp/cache/invoices && touch tmp/cache/invoices/.keep && chmod -R u+rwX tmp", took: 100)
            let none = Fixtures.runCall(7, "mkdir -p tmp/cache", took: 100)
            let all = [short, long, failed, folder, silent, none]
            return AnyView(VStack(alignment: .leading, spacing: 14) {
                Caption("A short command; a long one: IN shows every line, the row one; a failed one opens by itself")
                GalleryScene.runList(all, opened: ["g2", "g3", "g5", "g6"], fold: false)
                    .environment(\.expandToolOutput, false)
            }
            .font(.style(.body)).padding(16))
        },
    ]
}
