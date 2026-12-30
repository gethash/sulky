import AppKit
import SulkyKit
import SwiftUI

/// An agent's question with choices (board 317): the approval card's place
/// and shape, “Choose” for its label, one row per option with its key, a
/// radio or a checkbox and the option's description; the Other field; Skip
/// x and Send Answer ↩. Several questions show one at a time under a step
/// row. The draft lives in the model (`AppModel.questionDrafts`), so the
/// keys 1–9 and ↩ change the same answers a click does.
struct QuestionCard: View {
    @Environment(AppModel.self) private var model
    let approval: Approval
    var harness = ""
    var showKeys = true

    var body: some View {
        let d = model.draft(for: approval)
        AskCardFrame(state: SessionState.needsApproval, label: Text("Choose", comment: "Question card label: the agent asks a question with choices"),
                     meta: meta(d), approval: true, accessory: accessory) {
            if d.count > 1 { steps(d) }
            QuestionHeader(field: d.field, isMulti: d.isMulti)
            QuestionForm(approval: approval, showKeys: showKeys, followsFocusKey: true)
            CardActions(actions: actions(d), showKeys: showKeys)
            if let hint = hint { hintLine(hint) }
        }
        .accessibilityLabel(Text("Choose: \(approval.question?.text ?? ""), asked \(age(since: approval.requestedAt)) ago", comment: "Question card for VoiceOver"))
        .accessibilityIdentifier("question.card")
    }

    private func meta(_ d: QuestionDraft) -> [String] {
        var m = [String(localized: "asked \(age(since: approval.requestedAt)) ago", comment: "Approval card")]
        if d.count > 1 { m.append(String(localized: "\(d.step + 1) of \(d.count)", comment: "Question card: the question shown of several")) }
        if approval.question?.afterTurn == true { m.append(String(localized: "the turn has ended", comment: "Question card: Codex asked without holding its turn")) }
        if !approval.subagent.isEmpty { m.append(String(localized: "asked by the subagent “\(approval.subagent)”", comment: "Approval card")) }
        return m
    }

    /// The harness beside the label when it is not Claude Code, whose
    /// questions the card was drawn after.
    private var accessory: AnyView? {
        guard !harness.isEmpty, harness != "claude" else { return nil }
        return AnyView(Text(verbatim: harnessName(harness)).font(.style(.meta)).foregroundStyle(Palette.dim))
    }

    // MARK: Steps

    private func steps(_ d: QuestionDraft) -> some View {
        HStack(spacing: 6) {
            ForEach(Array(d.question.fields.enumerated()), id: \.offset) { i, f in
                Button { model.editDraft(approval) { $0.show(i) } } label: {
                    HStack(spacing: 5) {
                        if d.isAnswered(i), i != d.step { Image(systemName: "checkmark").font(.style(.meta)) }
                        Text(verbatim: f.title.isEmpty ? String(localized: "Question \(i + 1)", comment: "Question card: a step without a title") : f.title)
                    }
                    .font(.style(i == d.step ? .bodyMedium : .body))
                    .foregroundStyle(i == d.step ? Palette.ink : Palette.dim)
                    .padding(.horizontal, 9)
                    .frame(height: 22)
                    .background(i == d.step ? Palette.fill2 : Palette.fill1, in: Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("question \(i + 1) of \(d.count), \(f.title)", comment: "Question card step for VoiceOver"))
                .accessibilityIdentifier("question.step.\(i + 1)")
            }
        }
    }

    // MARK: Actions

    private func actions(_ d: QuestionDraft) -> [CardAction] {
        var a = [CardAction(title: LocalizedStringResource("Skip", comment: "Card reply, question card: skip the agent's question"), key: "x",
                            identifier: "question.skip", leads: true) { Task { await model.skip(approval) } }]
        if d.step > 0 {
            a.append(CardAction(title: LocalizedStringResource("Back", comment: "Question card: the previous question"), identifier: "question.back") {
                model.editDraft(approval) { $0.back() }
            })
        }
        a.append(QuestionForm.sendAction(d, identifier: "question.send") { model.sendOrNext(approval) })
        return a
    }

    /// What differs per harness: OpenCode ends its turn on Skip; a
    /// question that outlived the turn starts the agent again.
    private var hint: Text? {
        if approval.question?.afterTurn == true {
            return Text("\(harnessName(harness)) goes on when you answer. Its turn has ended; it also wrote the question in the transcript.",
                        comment: "Question card: a question that outlived the turn (Codex)")
        }
        if model.skipEndsTurn(harness) {
            return Text("**Skip ends the turn:** \(harnessName(harness)) stops when a question goes unanswered.",
                        comment: "Question card: OpenCode ends its turn on Skip; the bold part leads")
        }
        return nil
    }

    private func hintLine(_ t: Text) -> some View {
        t.font(.style(.meta)).foregroundStyle(Palette.dim)
            .accessibilityIdentifier("question.hint")
    }
}

/// The question in 600, “pick any” or “answer needed” under it.
struct QuestionHeader: View {
    let field: QuestionField
    var isMulti = false

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: QuestionForm.text(of: field)).font(.style(.bodyMedium)).fontWeight(.semibold).foregroundStyle(Palette.ink)
                .accessibilityAddTraits(.isHeader)
            if isMulti {
                Text("pick any", comment: "Question card: a multiple choice").font(.style(.meta)).foregroundStyle(Palette.dim)
            } else if field.required {
                Text("answer needed", comment: "Question card: a required question").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }
}

/// The shown question's options, its preview and its Other field: the
/// card's body above the composer and in the peek (board 318), on the same
/// draft. One row per option with its key, a radio or a checkbox and the
/// option's description; the keyboard row has the fill, a hovered one a
/// stronger one.
struct QuestionForm: View {
    @Environment(AppModel.self) private var model
    let approval: Approval
    var showKeys = true
    /// The card above the composer: ⇥ (`AppModel.questionOtherFocus`)
    /// puts focus into its field.
    var followsFocusKey = false
    /// What ↩ in the field does; the card's Next or Send Answer.
    var submit: (() -> Void)?

    @State private var hovered: Int?
    @State private var width: CGFloat = 0
    @FocusState private var fieldFocused: Bool

    /// Under 560 pt of card width the preview moves under the list.
    private var narrow: Bool { width > 0 && width < 560 - 2 * Space.s4 }

    var body: some View {
        let d = model.draft(for: approval)
        VStack(alignment: .leading, spacing: 10) {
            if d.isTyped {
                typed(d)
            } else if d.hasPreviews, !narrow {
                HStack(alignment: .top, spacing: 14) {
                    options(d)
                    preview(d).frame(width: 250)
                }
            } else {
                options(d)
                if d.hasPreviews { preview(d) }
            }
            if let o = d.field.other, !d.isTyped { other(o) }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .onChange(of: model.questionOtherFocus) {
            if followsFocusKey { fieldFocused = true }
        }
        // Another question gives the keys back to the card: 1–9 pick
        // again instead of typing into the field. SwiftUI's focus alone
        // left the field editor in charge (the digits went nowhere, seen in
        // the VM), so the window takes the keys itself; the card hears
        // them at once there (`PlanCardKeys.route`). Handing them back to
        // the sidebar's list through AppKit would leave SwiftUI thinking
        // it unfocused, and its own ↩ would win over Send Answer.
        .onChange(of: d.step) {
            fieldFocused = false
            if let w = NSApp.keyWindow, let editor = w.firstResponder as? NSTextView, editor.isFieldEditor {
                w.makeFirstResponder(nil)
            }
        }
    }

    static func text(of f: QuestionField) -> String {
        f.question.isEmpty ? (f.title.isEmpty ? f.id : f.title) : f.question
    }

    /// Send Answer, Send Answers after several, Next before the last.
    static func sendAction(_ d: QuestionDraft, identifier: String, perform: @escaping () -> Void) -> CardAction {
        let title: LocalizedStringResource = !d.isLast ? LocalizedStringResource("question.next", defaultValue: "Next", comment: "Question card: the next question")
            : d.count > 1 ? LocalizedStringResource("Send Answers", comment: "Question card: send the answers to several questions")
            : LocalizedStringResource("Send Answer", comment: "Question card: send the answer")
        return CardAction(title: title, key: "↩", role: .primary, identifier: identifier, disabled: !d.canGoOn,
                          help: d.canGoOn ? "" : String(localized: "The agent needs an answer to this question", comment: "Question card: Send Answer waits for a pick"),
                          perform: perform)
    }

    private func send() {
        if let submit { submit() } else { model.sendOrNext(approval) }
    }

    // MARK: Options

    private func options(_ d: QuestionDraft) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(Array(d.rows.enumerated()), id: \.offset) { i, row in
                optionRow(d, i, row)
            }
        }
        .padding(.horizontal, -Space.s2)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: Self.text(of: d.field)))
    }

    private func optionRow(_ d: QuestionDraft, _ i: Int, _ row: QuestionDraft.Row) -> some View {
        let on = d.isPicked(i)
        let label = row.label.isEmpty ? boolLabel(row.value) : row.label
        let fill: Color = hovered == i ? Palette.fill2 : d.cursor == i ? Palette.fill1 : .clear
        return Button { model.editDraft(approval) { $0.pick(i) } } label: {
            HStack(alignment: .firstTextBaseline, spacing: 9) {
                Text(verbatim: i < 9 && showKeys ? "\(i + 1)" : "").font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().frame(width: 14)
                Image(systemName: d.isMulti ? (on ? "checkmark.square.fill" : "square") : (on ? "largecircle.fill.circle" : "circle"))
                    .foregroundStyle(on ? Palette.ink : Palette.dim)
                    .frame(width: 14)
                // No fixedSize on these texts: the window's minimum size is
                // measured at a tiny width, where a text that must keep its
                // full height stacks word by word and pushes the window past
                // the screen (seen in the VM; the plan card's note too).
                VStack(alignment: .leading, spacing: 0) {
                    Text(verbatim: label).foregroundStyle(Palette.ink)
                    if !row.description.isEmpty {
                        codeRuns(row.description, color: Palette.dim).font(.style(.meta))
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 5)
            .padding(.horizontal, Space.s2)
            .background(fill, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { inside in
            if inside { hovered = i } else if hovered == i { hovered = nil }
        }
        .accessibilityLabel(Text(verbatim: [label, row.description].filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityValue(Text(verbatim: "\(i + 1) / \(d.rows.count)"))
        .accessibilityAddTraits(on ? [.isSelected, .isButton] : .isButton)
        .accessibilityIdentifier("question.option.\(i + 1)")
    }

    private func boolLabel(_ value: String) -> String {
        value == "yes" ? String(localized: "Yes", comment: "Question card: a yes-no question") : String(localized: "No", comment: "Question card: a yes-no question")
    }

    /// The hovered or picked option's preview, as the agent wrote it:
    /// monospace, never Markdown.
    @ViewBuilder private func preview(_ d: QuestionDraft) -> some View {
        let shown = hovered.flatMap { d.rows.indices.contains($0) && !d.rows[$0].preview.isEmpty ? d.rows[$0] : nil } ?? d.preview
        if let p = shown {
            VStack(alignment: .leading, spacing: Space.s1) {
                Text("Preview · \(p.label)", comment: "Question card: the picked option's preview").font(.style(.meta)).foregroundStyle(Palette.dim)
                Text(verbatim: p.preview).font(.style(.code)).foregroundStyle(Palette.ink).textSelection(.enabled)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, Space.s2)
            .padding(.horizontal, 10)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .accessibilityIdentifier("question.preview")
        }
    }

    // MARK: Text

    private func text(_ id: String) -> Binding<String> {
        Binding(get: { model.draft(for: approval).texts[id] ?? "" },
                set: { v in model.editDraft(approval) { $0.texts[id] = v } })
    }

    /// The label over the field, ⇥ in the key column beside it.
    private func other(_ o: QuestionOther) -> some View {
        VStack(alignment: .leading, spacing: Space.s1) {
            Text(verbatim: o.label.isEmpty ? String(localized: "Other", comment: "Question card: the free-text field") : o.label)
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.leading, 23)
            HStack(spacing: 9) {
                Text(verbatim: showKeys ? "⇥" : "").font(.style(.meta)).foregroundStyle(Palette.dim).frame(width: 14)
                    .accessibilityHidden(true)
                TextField(text: text(o.id)) {
                    Text("Your own answer, or a note to your choice (optional)", comment: "Question card: the Other field's placeholder")
                }
                .textFieldStyle(.roundedBorder)
                .focused($fieldFocused)
                .onSubmit { send() }
                .accessibilityIdentifier("question.other")
            }
        }
    }

    private func typed(_ d: QuestionDraft) -> some View {
        TextField(text: text(d.field.id)) {
            Text("Your answer", comment: "Question card: a question answered in words")
        }
        .textFieldStyle(.roundedBorder)
        .focused($fieldFocused)
        .onSubmit { send() }
        .accessibilityIdentifier("question.text")
    }
}
