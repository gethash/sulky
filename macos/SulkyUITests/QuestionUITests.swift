import AppKit
import Foundation
import SulkyKit
import XCTest

/// An agent's question with choices as the real window decides it (boards
/// 317, 318): the card's single keys from the sidebar's list, ⇥ into the
/// Other field and ↩ there, the step to the next question giving the keys
/// back to the card, Space on the keyboard row, `x`, and the peek that
/// carries the card. The fake agent's QUESTION asks like Claude; what was
/// answered is read back over the API.
final class QuestionUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    override class func setUp() {
        try? FileManager.default.removeItem(atPath: dir)
    }

    /// Where a run leaves what it saw (in the VM): a screenshot and the
    /// card's state at each step, so a failure can be read afterwards.
    static let dir = "/tmp/sulky-question-uitest"

    /// The card's state in one line: step, options with their picks, the
    /// Other field's text and focus, the main window's frame.
    @MainActor
    private func state(_ t: UITestApp) -> String {
        let card = t.element("question.card")
        var parts = ["card \(card.exists)", "window \(t.app.windows.firstMatch.frame)", "screen \(XCUIScreen.main.screenshot().image.size)"]
        for i in 1...4 {
            let o = t.element("question.option.\(i)")
            if o.exists { parts.append("\(i) \(o.label)\(o.isSelected ? " [x]" : "")") }
        }
        for i in 1...3 where t.element("question.step.\(i)").exists { parts.append("step\(i)") }
        let other = t.element("question.other")
        if other.exists { parts.append("other '\((other.value as? String) ?? "")' focus \((other.value(forKey: "hasKeyboardFocus") as? Bool) ?? false)") }
        let peek = t.element("peek.send")
        if peek.exists { parts.append("peek") }
        return parts.joined(separator: " · ")
    }

    /// A screenshot and the state, named by the test and the step.
    @MainActor
    private func snap(_ t: UITestApp, _ name: String) {
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? png.write(to: URL(fileURLWithPath: Self.dir + "/\(name).png"))
        let line = name + ": " + state(t) + "\n"
        let log = Self.dir + "/state.txt"
        if let h = FileHandle(forWritingAtPath: log) {
            h.seekToEndOfFile()
            h.write(Data(line.utf8))
            try? h.close()
        } else {
            try? line.write(toFile: log, atomically: true, encoding: .utf8)
        }
    }

    /// Waits for a condition on the window; on a timeout the failure says
    /// the card's state and a screenshot is left.
    @MainActor
    private func until(_ t: UITestApp, _ name: String, _ what: String, _ cond: () -> Bool) async {
        if await t.holds(within: 10, cond) { return }
        snap(t, name)
        XCTFail("timed out waiting for: \(what) — \(state(t))")
    }

    /// The workspace's questions, oldest first.
    @MainActor
    private func questions(_ t: UITestApp, _ ref: String) async throws -> [Approval] {
        guard let sid = try await t.row(ref)?.session?.id else { return [] }
        return try await t.api.call(SulkyMethods.approvalList, ApprovalListParams(all: true, session: sid))
            .filter { $0.toolKind == "question" }.sorted { $0.requestedAt < $1.requestedAt }
    }

    /// `web/a` (Alpha) asking `prompt`, its window selected from the
    /// sidebar's list (which keeps the keys' focus) and the card on screen.
    @MainActor
    private func asking(_ prompt: String, _ name: String) async throws -> UITestApp {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: prompt))
        try await t.eventually("web/a asks", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.needsApproval }
        t.launch()
        snap(t, name + "-0-launched")
        let row = t.treeRow("web/a")
        XCTAssertTrue(row.waitForExistence(timeout: 15), "web/a in the sidebar's tree")
        if !(await t.holds(within: 10, { row.isHittable })) {
            snap(t, name + "-0b-not-hittable")
            XCTFail("web/a's row is not hittable — \(state(t)) · row \(row.frame)")
            return t
        }
        row.click()
        await until(t, name + "-1-selected", "web/a selected") { row.isSelected }
        XCTAssertTrue(t.element("question.card").waitForExistence(timeout: 10), "the question card above the composer — \(state(t))")
        snap(t, name + "-2-card")
        return t
    }

    /// Two questions by keys alone: 2 picks Green, ⇥ goes into Other and
    /// takes “teal”, ↩ there goes on to the multiple choice, where 1 and 3
    /// tick Small and Large and Space unticks the keyboard row (Large), ↑
    /// and Space tick Medium; ↩ sends both.
    @MainActor
    func testKeysAnswerTwoQuestions() async throws {
        let t = try await asking("QUESTION:multi", "keys")
        let two = t.element("question.option.2")
        XCTAssertTrue(two.waitForExistence(timeout: 5), "option 2")
        t.app.typeKey("2", modifierFlags: [])
        await until(t, "keys-3-two", "2 picks Green") { two.isSelected }
        snap(t, "keys-3-two-ok")

        t.app.typeKey("\t", modifierFlags: [])
        let other = t.element("question.other")
        await until(t, "keys-4-tab", "⇥ puts focus into Other") { (other.value(forKey: "hasKeyboardFocus") as? Bool) == true }
        snap(t, "keys-4-tab-ok")
        t.app.typeText("teal")
        await until(t, "keys-5-typed", "Other takes the text") { (other.value as? String) == "teal" }
        snap(t, "keys-5-typed-ok")
        t.app.typeKey("\r", modifierFlags: [])
        let small = t.element("question.option.1")
        await until(t, "keys-6-next", "↩ in Other goes on to the second question") { t.element("question.step.2").exists && small.label.contains("Small") }
        snap(t, "keys-6-next-ok")

        t.app.typeKey("1", modifierFlags: [])
        snap(t, "keys-6b-after-1")
        t.app.typeKey("3", modifierFlags: [])
        let large = t.element("question.option.3")
        await until(t, "keys-7-ticks", "1 and 3 tick, not type into the field") { small.isSelected && large.isSelected }
        snap(t, "keys-7-ticks-ok")
        XCTAssertNotEqual(t.element("question.other").value as? String, "13", "the digits did not go into the field")
        let composer = t.element("composer.field")
        XCTAssertFalse(((composer.textViews.firstMatch.value as? String) ?? "").contains("13"), "nor into the composer")
        t.app.typeKey(" ", modifierFlags: [])
        await until(t, "keys-8-space", "Space unticks the keyboard row") { !large.isSelected }
        snap(t, "keys-8-space-ok")
        // With the window focused after the field, ↑ moves the keyboard row.
        t.app.typeKey(.upArrow, modifierFlags: [])
        t.app.typeKey(" ", modifierFlags: [])
        let medium = t.element("question.option.2")
        await until(t, "keys-8b-up", "↑ and Space tick Medium") { medium.isSelected }
        t.app.typeKey("\r", modifierFlags: [])
        snap(t, "keys-9-sent")

        let arrived = await t.holds(within: 20) { t.element("question.card").exists == false }
        if !arrived {
            snap(t, "keys-9b-still-open")
            XCTFail("↩ did not send — \(state(t)) · send enabled \(t.element("question.send").isEnabled)")
        }
        try await t.eventually("the answers arrived", timeout: 20) {
            try await self.questions(t, "web/a").last?.answer.isEmpty == false
        }
        let answer = try await questions(t, "web/a").last?.answer ?? ""
        XCTAssertEqual(answer, "Green · “teal”; Small, Medium", "what was answered")
        await t.until("the card leaves") { !t.element("question.card").exists }
    }

    /// x skips: the agent hears “declined” and the card leaves.
    @MainActor
    func testXSkips() async throws {
        let t = try await asking("QUESTION", "skip")
        snap(t, "skip-3-before-x")
        t.app.typeKey("x", modifierFlags: [])
        try await t.eventually("the agent heard declined", timeout: 20) {
            try await t.row("web/a")?.session?.lastSummary.contains("declined") == true
        }
        await t.until("the card leaves") { !t.element("question.card").exists }
    }

    /// The peek carries the card of one question (board 318): ⌘Y, 3 picks
    /// Blue, ↩ sends.
    @MainActor
    func testPeekAnswers() async throws {
        let t = try await asking("QUESTION", "peek")
        t.app.typeKey("y", modifierFlags: .command)
        let send = t.element("peek.send")
        XCTAssertTrue(send.waitForExistence(timeout: 10), "the peek with Send Answer — \(state(t))")
        snap(t, "peek-3-open")
        t.app.typeKey("3", modifierFlags: [])
        t.app.typeKey("\r", modifierFlags: [])
        try await t.eventually("the answer arrived", timeout: 20) {
            try await self.questions(t, "web/a").last?.answer == "Blue"
        }
    }
}
