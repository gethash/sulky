import Foundation
import SulkyKit
import Testing

/// The answers to an agent's question with choices (board 317).
struct QuestionDraftTests {
    static let where_ = QuestionField(id: "where", kind: "choice", title: "Rounding", question: "Where should tax be rounded?",
                                      options: [QuestionOption(value: "order", label: "Per order"),
                                                QuestionOption(value: "line", label: "Per line item"),
                                                QuestionOption(value: "group", label: "Per tax group", preview: "VAT 19 %  5.70")],
                                      other: QuestionOther(id: "where_other", label: "Other"))
    static let checks = QuestionField(id: "checks", kind: "multi", title: "Checks", question: "Which checks?",
                                      options: [QuestionOption(value: "unit", label: "Unit tests"), QuestionOption(value: "lint", label: "Lint"),
                                                QuestionOption(value: "tsc", label: "Type check")])
    static let shipping = QuestionField(id: "shipping", kind: "bool", title: "Shipping", question: "Round the shipping too?")
    static let codex = QuestionField(id: "mode", kind: "choice", question: "Which rounding mode?", required: true,
                                     options: [QuestionOption(value: "Half up", label: "Half up"), QuestionOption(value: "Half even", label: "Half even")],
                                     other: QuestionOther(id: "mode_note", label: "Note"))

    @Test func aPickIsTheOptionsValue() throws {
        var d = QuestionDraft(Question(fields: [Self.where_]))
        d.pick(1)
        #expect(d.isPicked(1) && !d.isPicked(0))
        d.pick(0)
        #expect(d.isPicked(0) && !d.isPicked(1))
        let fourth = d.pick(3)
        #expect(!fourth, "no fourth option")
        #expect(try d.answers() == ["where": .string("order")])
    }

    @Test func otherTextGoesUnderItsOwnID() throws {
        var d = QuestionDraft(Question(fields: [Self.where_]))
        d.texts["where_other"] = "  at checkout "
        #expect(d.isAnswered(0))
        #expect(try d.answers() == ["where_other": .string("at checkout")])
    }

    @Test func multipleChoiceToggles() throws {
        var d = QuestionDraft(Question(fields: [Self.checks]))
        d.pick(0)
        d.pick(2)
        d.pick(0)
        #expect(try d.answers() == ["checks": .array([.string("tsc")])])
        d.pick(2)
        #expect(try d.answers() == ["checks": .array([])], "nothing ticked is an answer, not a skip (board 317)")
    }

    @Test func severalQuestionsStepByStep() throws {
        var d = QuestionDraft(Question(fields: [Self.where_, Self.checks, Self.shipping]))
        #expect(d.count == 3 && !d.isLast)
        d.pick(0)
        let second = d.next()
        #expect(second && d.field.id == "checks" && d.isMulti)
        d.pick(1)
        let third = d.next()
        #expect(third && d.isLast)
        let fourth = d.next()
        #expect(!fourth, "nothing after the last")
        #expect(d.rows.count == 2)
        d.pick(0)
        d.back()
        #expect(d.step == 1)
        d.show(0)
        #expect(d.step == 0)
        #expect(try d.answers() == ["where": .string("order"), "checks": .array([.string("lint")]), "shipping": .bool(true)])
        #expect(d.isAnswered(0) && d.isAnswered(1) && d.isAnswered(2))
    }

    @Test func aRequiredQuestionWaitsForItsPick() throws {
        var d = QuestionDraft(Question(fields: [Self.codex]))
        #expect(!d.canGoOn && !d.canSend)
        d.texts["mode_note"] = "something else"
        #expect(!d.canSend, "a note does not replace the pick")
        d.pick(1)
        #expect(d.canSend)
        #expect(try d.answers() == ["mode": .string("Half even"), "mode_note": .string("something else")])
    }

    @Test func numbersAreChecked() {
        var d = QuestionDraft(Question(fields: [QuestionField(id: "n", kind: "number", question: "How many?")]))
        #expect(d.isTyped)
        d.texts["n"] = "three"
        #expect(throws: QuestionDraft.NotANumber.self) { try d.answers() }
        d.texts["n"] = "3"
        #expect((try? d.answers()) == ["n": .number(3)])
    }

    @Test func thePreviewIsThePickedOnes() {
        var d = QuestionDraft(Question(fields: [Self.where_]))
        #expect(d.hasPreviews && d.preview == nil)
        d.pick(2)
        #expect(d.preview?.preview == "VAT 19 %  5.70")
        d.pick(0)
        #expect(d.preview == nil)
    }

    @Test func textIsTheFirstQuestion() {
        #expect(Question(fields: [Self.where_, Self.checks]).text == "Where should tax be rounded?")
        #expect(Question(fields: [QuestionField(id: "x", title: "Colour")]).text == "Colour")
    }

    /// The keyboard row: none at first, ↓ from the first row, Space toggles
    /// it; a click moves it; another question starts without one.
    @Test func keyboardRow() throws {
        var d = QuestionDraft(Question(fields: [Self.checks, Self.where_]))
        #expect(d.cursor == nil)
        d.move(1)
        #expect(d.cursor == 0)
        d.move(1)
        d.toggleCursor()
        #expect(d.isPicked(1))
        d.move(5)
        #expect(d.cursor == 2, "it stops at the last row")
        d.pick(0)
        #expect(d.cursor == 0)
        d.move(-1)
        #expect(d.cursor == 0)
        _ = d.next()
        #expect(d.cursor == nil)
        d.move(-1)
        #expect(d.cursor == 2, "↑ with no row starts at the last")
    }

    @Test func keys() {
        #expect(QuestionKeys.action("1", command: false, option: false, control: false) == .pick(1))
        #expect(QuestionKeys.action("9", command: false, option: false, control: false) == .pick(9))
        #expect(QuestionKeys.action("0", command: false, option: false, control: false) == nil)
        #expect(QuestionKeys.action("\r", command: false, option: false, control: false) == .send)
        #expect(QuestionKeys.action("x", command: false, option: false, control: false) == .skip)
        #expect(QuestionKeys.action("a", command: false, option: false, control: false) == nil)
        #expect(QuestionKeys.action("1", command: true, option: false, control: false) == nil)
        #expect(QuestionKeys.action("\r", command: true, option: false, control: false) == nil, "⌘↩ stays the composer's and the menu's")
        #expect(QuestionKeys.action(" ", command: false, option: false, control: false) == .toggle)
        #expect(QuestionKeys.action("\t", command: false, option: false, control: false) == .other)
        #expect(QuestionKeys.action("\u{F700}", command: false, option: false, control: false) == .up)
        #expect(QuestionKeys.action("\u{F701}", command: false, option: false, control: false) == .down)
        #expect(QuestionKeys.onlyIfUnhandled(.up) && !QuestionKeys.onlyIfUnhandled(.toggle))
    }
}
