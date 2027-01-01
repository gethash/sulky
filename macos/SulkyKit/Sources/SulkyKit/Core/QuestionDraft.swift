import Foundation

/// The answers being given to an agent's question with choices (board 317):
/// one question shown at a time, the options picked per question, the free
/// text of its Other field, and the answers as `approval.answer` takes them.
/// The card draws it; the keys (`QuestionKeys`) and clicks change it.
public struct QuestionDraft: Equatable, Sendable {
    /// The field kinds the daemon reads from a form (`acp.Field*`).
    public enum Kind {
        public static let choice = "choice"
        public static let multi = "multi"
        public static let text = "text"
        public static let bool = "bool"
        public static let number = "number"
    }

    /// One row the card lists for the shown question.
    public struct Row: Equatable, Sendable {
        public let value: String
        public let label: String
        public let description: String
        public let preview: String
    }

    public let question: Question
    /// The question shown, 0-based.
    public private(set) var step = 0
    /// The values picked per question id.
    public private(set) var picks: [String: [String]] = [:]
    /// Text and number answers, and the Other field's text, by field id.
    public var texts: [String: String] = [:]
    /// The keyboard row (board 317): the row ↑/↓ move and Space toggles,
    /// drawn with a fill; none until a key or a click set it.
    public private(set) var cursor: Int?

    public init(_ question: Question) {
        self.question = question
    }

    public var count: Int { question.fields.count }
    public var field: QuestionField { question.fields[step] }
    public var isLast: Bool { step >= count - 1 }
    public var isMulti: Bool { field.kind == Kind.multi }
    /// The shown question takes typed text instead of options.
    public var isTyped: Bool { field.kind == Kind.text || field.kind == Kind.number }

    /// The rows of a question: its options; yes and no (labels left to
    /// the app, which words them) for a yes-no question.
    public static func rows(_ f: QuestionField) -> [Row] {
        if f.kind == Kind.bool {
            return [Row(value: "yes", label: "", description: "", preview: ""), Row(value: "no", label: "", description: "", preview: "")]
        }
        return f.options.map { Row(value: $0.value, label: $0.label, description: $0.description, preview: $0.preview) }
    }

    /// A confirmation or a link: its one field only stands in for an answer
    /// the card gives with a button (board 319), so it has no rows, no pick
    /// and nothing required.
    public var isSynthetic: Bool { question.confirm || question.link != nil }

    public var rows: [Row] { isSynthetic ? [] : Self.rows(field) }

    /// Picks row `index` (0-based) of the shown question; in a multiple
    /// choice it toggles it. False when there is no such row.
    @discardableResult
    public mutating func pick(_ index: Int) -> Bool {
        let rows = self.rows
        guard rows.indices.contains(index) else { return false }
        cursor = index
        let v = rows[index].value
        if isMulti {
            var p = picks[field.id] ?? []
            if let i = p.firstIndex(of: v) { p.remove(at: i) } else { p.append(v) }
            picks[field.id] = p
        } else {
            picks[field.id] = [v]
        }
        return true
    }

    /// ↑/↓: the keyboard row one up or down, from the first row when none.
    public mutating func move(_ delta: Int) {
        let n = rows.count
        guard n > 0 else { return }
        cursor = cursor.map { min(max($0 + delta, 0), n - 1) } ?? (delta < 0 ? n - 1 : 0)
    }

    /// Space: picks (toggles) the keyboard row; the first row when none.
    @discardableResult
    public mutating func toggleCursor() -> Bool {
        pick(cursor ?? 0)
    }

    public func isPicked(_ index: Int) -> Bool {
        let rows = self.rows
        return rows.indices.contains(index) && (picks[field.id] ?? []).contains(rows[index].value)
    }

    /// The row whose preview the card shows: the first picked one with a
    /// preview, else none.
    public var preview: Row? {
        rows.enumerated().first { isPicked($0.offset) && !$0.element.preview.isEmpty }?.element
    }

    /// Whether any option of the shown question has a preview (the card's
    /// preview column).
    public var hasPreviews: Bool { rows.contains { !$0.preview.isEmpty } }

    /// The question at `i` has an answer: a pick, typed text, or Other text.
    public func isAnswered(_ i: Int) -> Bool {
        let f = question.fields[i]
        if !(picks[f.id] ?? []).isEmpty { return true }
        if !(texts[f.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
        if let o = f.other, !(texts[o.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
        return false
    }

    /// The question at `i` is required and has no answer yet. Text in the
    /// Other field counts only for a question that is not a choice the
    /// agent must have (Codex's note is in addition to the pick).
    public func lacks(_ i: Int) -> Bool {
        let f = question.fields[i]
        guard f.required, !isSynthetic else { return false }
        switch f.kind {
        case Kind.text, Kind.number:
            return (texts[f.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        default:
            return (picks[f.id] ?? []).isEmpty
        }
    }

    /// Send Answer (Next) can go: the shown question lacks nothing.
    public var canGoOn: Bool { !lacks(step) }

    /// Every question has what it needs: the answers can be sent.
    public var canSend: Bool { question.fields.indices.allSatisfy { !lacks($0) } }

    /// The next question; false on the last or while the shown one lacks
    /// its answer.
    @discardableResult
    public mutating func next() -> Bool {
        guard canGoOn, !isLast else { return false }
        step += 1
        cursor = nil
        return true
    }

    public mutating func back() {
        step = max(0, step - 1)
        cursor = nil
    }

    /// Shows question `i` (a click on its step).
    public mutating func show(_ i: Int) {
        if question.fields.indices.contains(i), i != step {
            step = i
            cursor = nil
        }
    }

    /// A number field's text that is no number.
    public struct NotANumber: Error, Equatable {
        public let field: String
        public let text: String
    }

    /// The answers as `approval.answer` takes them: an option's value for a
    /// single choice, the values for a multiple choice (an empty list when
    /// nothing is ticked: an answer, not a skip), a bool for a yes-no
    /// question, the text or number for a typed one, the Other text under
    /// its own id. Other questions without an answer are left out.
    public func answers() throws -> [String: JSONValue] {
        var out: [String: JSONValue] = [:]
        // Accepting a confirmation or a link takes no content.
        if isSynthetic { return out }
        for f in question.fields {
            let p = picks[f.id] ?? []
            let typed = (texts[f.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            switch f.kind {
            case Kind.choice:
                if let v = p.first { out[f.id] = .string(v) }
            case Kind.multi:
                out[f.id] = .array(p.map(JSONValue.string))
            case Kind.bool:
                if let v = p.first { out[f.id] = .bool(v == "yes") }
            case Kind.text:
                if !typed.isEmpty { out[f.id] = .string(typed) }
            case Kind.number:
                if !typed.isEmpty {
                    guard let n = Double(typed) else { throw NotANumber(field: f.id, text: typed) }
                    out[f.id] = .number(n)
                }
            default:
                break
            }
            if let o = f.other {
                let t = (texts[o.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                if !t.isEmpty { out[o.id] = .string(t) }
            }
        }
        return out
    }
}

extension Question {
    /// What it asks in one line: an MCP server's or the harness's message
    /// when it sent one, else the first question's text, else its title.
    public var text: String {
        if !message.isEmpty { return message }
        guard let f = fields.first else { return "" }
        return f.question.isEmpty ? (f.title.isEmpty ? f.id : f.title) : f.question
    }
}

/// The single keys of the question card in the main window: `1`–`9` pick
/// (toggle in a multiple choice), ↑/↓ move the keyboard row and Space
/// toggles it, ⇥ goes into the Other field, ↩ sends (or goes on), `x`
/// skips. They are heard where the Approve Plan card's are
/// (`PlanCardKeys.route`); ↑/↓ only when nothing else used them.
public enum QuestionKeys {
    public enum Action: Equatable, Sendable {
        /// The option at this 1-based position.
        case pick(Int)
        case send
        case skip
        /// ↑/↓: the keyboard row.
        case up, down
        /// Space: toggles the keyboard row.
        case toggle
        /// ⇥: into the Other field.
        case other
    }

    /// Keys a place that has them may use first: the card hears them only
    /// when nothing else did (a list's or the transcript's arrows).
    public static func onlyIfUnhandled(_ a: Action) -> Bool { a == .up || a == .down }

    public static func action(_ characters: String, command: Bool, option: Bool, control: Bool) -> Action? {
        guard !command, !option, !control else { return nil }
        switch characters {
        case "\r", "\u{3}": return .send
        case "x": return .skip
        case " ": return .toggle
        case "\t": return .other
        case "\u{F700}": return .up
        case "\u{F701}": return .down
        default:
            if characters.count == 1, let n = Int(characters), (1...9).contains(n) { return .pick(n) }
            return nil
        }
    }
}
