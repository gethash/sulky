import AppKit
import SulkyKit
import SwiftUI

/// The peek over the content (PeekPanel README): the head, your
/// last prompt and what the turn did in one line, the ask in full, up to
/// three suggested replies the agent offered, and a way to answer in place.
/// It never changes the selected session.
struct PeekPanel: View {
    @Environment(AppModel.self) private var model
    @FocusState private var focus: Field?
    /// ⇧⌘D dictates into the reply field (PeekPanel README), the words at
    /// its end as you speak.
    @State private var dictation = Dictation()
    @State private var spoken = SpokenSpan()

    enum Field: Hashable { case panel, reply }

    var body: some View {
        let peek = model.peek
        if let e = peek.entry(in: model) {
            content(e, peek)
                .padding(.horizontal, Space.s5)
                .padding(.top, 18)
                .padding(.bottom, 14)
                .frame(width: 640, alignment: .leading)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
                .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
                .shadow(color: .black.opacity(0.12), radius: 18, y: 6)
                .focusable()
                .focusEffectDisabled()
                .focused($focus, equals: .panel)
                .onAppear { focus = .panel }
                .onChange(of: peek.focusField) { focus = .reply }
                .onKeyPress(phases: .down) { press in key(press, e) }
                .accessibilityElement(children: .contain)
                .accessibilityAddTraits(.isModal)
                .accessibilityLabel(Text(verbatim: PeekModel.label(e)))
                .onReceive(NotificationCenter.default.publisher(for: .toggleDictation)) { _ in toggleDictation(e) }
                .onChange(of: "\(dictation.final)\u{0}\(dictation.volatile)") { writeSpoken() }
                .onChange(of: dictation.silentStops) { finishDictation() }
                .onDisappear { Task { await dictation.discard() } }
        }
    }

    private func toggleDictation(_ e: InboxEntry) {
        guard model.peek.canReply(e) else { return }
        Task {
            if dictation.listening {
                await dictation.stop()
                finishDictation()
            } else {
                spoken.begin(at: model.peek.draft.count, in: model.peek.draft)
                do { try await dictation.start() } catch {
                    spoken.end()
                    model.show(ok: false, error.localizedDescription)
                }
            }
        }
    }

    private func writeSpoken() {
        var draft = model.peek.draft
        spoken.apply(final: dictation.final, volatile: dictation.volatile, to: &draft)
        if draft != model.peek.draft { model.peek.draft = draft }
    }

    private func finishDictation() {
        writeSpoken()
        spoken.end()
        _ = dictation.take()
        focus = .reply
    }

    /// An approval, a failed setup and a rate limit take a compact head
    /// that is already the ask (“checkout-v2 · run a command”), with no
    /// context line and no separate question line.
    /// A question takes the full head and the context line (board 318).
    private func compact(_ e: InboxEntry) -> Bool {
        if openQuestion(e) != nil { return false }
        return e.approvals.contains(where: \.isOpen) || e.state == SessionState.setupFailed
            || (e.state == SessionState.rateLimited && e.rateLimitResetsAt > 0)
    }

    @ViewBuilder private func content(_ e: InboxEntry, _ peek: PeekModel) -> some View {
        let suggestions = e.state == SessionState.awaitingInput ? PeekModel.suggestions(in: peek.lastMessage ?? e.summary) : []
        let short = compact(e)
        VStack(alignment: .leading, spacing: Space.s3) {
            if short {
                compactHead(e)
            } else {
                head(e)
                if let line = contextLine(peek) {
                    line.font(.style(.body)).foregroundStyle(Palette.dim).lineLimit(2).truncationMode(.tail)
                }
            }
            ask(e, peek)
            if !suggestions.isEmpty {
                HStack(spacing: Space.s2) {
                    ForEach(Array(suggestions.enumerated()), id: \.offset) { i, s in
                        Button { peek.pick(i, suggestions) } label: {
                            HStack(spacing: 6) {
                                Text(verbatim: "\(i + 1)").foregroundStyle(Palette.dim)
                                Text(verbatim: s).foregroundStyle(Palette.ink).lineLimit(1)
                            }
                            .padding(.horizontal, 10)
                            .frame(height: 24)
                            .background(peek.suggestion == i ? Palette.fill2 : Palette.fill1, in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(Text("Suggestion \(i + 1): \(s)", comment: "Peek for VoiceOver"))
                    }
                }
            }
            answer(e, peek, suggestions: suggestions)
            hints(e, peek, suggestions: suggestions)
        }
        .font(.style(.body))
    }

    /// The dot, the workspace in `title`, then project · state and age ·
    /// harness · model in `meta`.
    private func head(_ e: InboxEntry) -> some View {
        let session = model.row(for: e.workspace)?.session
        var meta = [e.projectName, "\(String(localized: StateStyle(e.state).word)) \(age(since: e.since))"]
        if let q = openQuestion(e) {
            meta[1] = String(localized: "asked \(age(since: q.requestedAt)) ago", comment: "Approval card")
            // Who asks, as the card's head says it (board 319).
            if let asks = q.question.flatMap({ QuestionAsker($0).head(harness: e.harness) }) { meta.insert(asks.plain, at: 2) }
        }
        if let s = session {
            meta.append(harnessName(s.harness))
            if !s.modelName.isEmpty { meta.append(s.modelName) }
        }
        return HStack(spacing: Space.s2) {
            StateDot(state: e.state)
            Text(verbatim: model.title(of: e.workspace)).font(.style(.title)).foregroundStyle(Palette.ink)
            Text(verbatim: "· " + meta.filter { !$0.isEmpty }.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
        }
    }

    /// The dot, the workspace in medium, then the ask in `dim`: “run a
    /// command”, “npm ci exited 1”, “resets 14:20, in 23m”.
    private func compactHead(_ e: InboxEntry) -> some View {
        HStack(spacing: Space.s2) {
            StateDot(state: e.state)
            Text(verbatim: model.title(of: e.workspace)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1)
            Text(verbatim: "· " + compactAsk(e)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
        }
        .font(.style(.body))
    }

    private func compactAsk(_ e: InboxEntry) -> String {
        if let a = e.approvals.first(where: \.isOpen) {
            if let call = a.mcpCall { return call.bareWords }
            switch a.toolKind {
            case "execute": return String(localized: "run a command", comment: "Peek: the compact head's ask")
            case "edit": return String(localized: "edit a file", comment: "Peek: the compact head's ask")
            case "switch_mode": return String(localized: "approve plan", comment: "Peek: the compact head's ask")
            case "question": return a.question.map { Ask.questionAsk($0, harness: e.harness) } ?? stripGlyph(a.title)
            default: return stripGlyph(a.title.isEmpty ? a.toolKind : a.title)
            }
        }
        if e.state == SessionState.setupFailed {
            // The daemon's “npm ci exited 1”, else the error's last line.
            let detail = model.row(for: e.workspace)?.workspace.stateDetail ?? ""
            let line = Ask.lastLine(detail.isEmpty ? Ask.of(e).detail.plain : detail)
            return line.isEmpty ? String(localized: StateStyle(e.state).word) : line
        }
        return Ask.resetPhrase(e.rateLimitResetsAt)
    }

    /// “You asked: “…” · edited `facets.tsx` +41 −17 · ran `npm test
    /// search`”: file names and the command in SF Mono, the counts in the
    /// diff colors.
    private func contextLine(_ peek: PeekModel) -> Text? {
        var runs = TextRuns()
        var any = false
        func separate() {
            if any { runs.add(" · ", Palette.dim) }
            any = true
        }
        if let p = peek.lastPrompt {
            separate()
            let one = p.split(whereSeparator: \.isNewline).first.map(String.init) ?? p
            runs.add(String(localized: "You asked: “\(one)”", comment: "Peek: your last prompt"), Palette.dim)
        }
        // The localized sentence around a marker, so word order follows
        // the language.
        let marker = "\u{FFFC}"
        let parts = peek.turnParts
        if !parts.edits.isEmpty {
            separate()
            let template = parts.more > 0
                ? String(localized: "edited \(marker) and \(parts.more) more", comment: "Peek: what the turn did")
                : String(localized: "edited \(marker)", comment: "Peek: what the turn did")
            let around = template.components(separatedBy: marker)
            runs.add(around.first ?? "", Palette.dim)
            for (i, e) in parts.edits.enumerated() {
                if i > 0 { runs.add(", ", Palette.dim) }
                runs.add(e.name, Palette.dim, font: .style(.code))
                for c in e.counts.split(separator: " ") {
                    runs.add(" ", Palette.dim)
                    runs.add(String(c), c.hasPrefix("+") ? Palette.add : Palette.del)
                }
            }
            runs.add(around.dropFirst().joined(separator: marker), Palette.dim)
        }
        if let command = parts.command {
            separate()
            let around = String(localized: "ran \(marker)", comment: "Peek: the last command the turn ran").components(separatedBy: marker)
            runs.add(around.first ?? "", Palette.dim)
            runs.add(command, Palette.dim, font: .style(.code))
            runs.add(around.dropFirst().joined(separator: marker), Palette.dim)
        }
        return any ? runs.text : nil
    }

    /// The ask in full: the agent's words as it wrote them, the approval's
    /// command, the error.
    @ViewBuilder private func ask(_ e: InboxEntry, _ peek: PeekModel) -> some View {
        if let a = e.approvals.first(where: \.isOpen) {
            // The head already says what it asks.
            if a.toolKind == "switch_mode", let plan = model.plan(for: e.workspace) {
                planAsk(plan)
            } else if a.isQuestion, let q = a.question {
                let asker = QuestionAsker(q)
                switch asker.kind {
                case .confirm:
                    QuestionMessage(text: asker.subject(question: a.title), medium: false)
                case .link:
                    // The page itself opens only from the card in the
                    // workspace, where the URL can be read (board 319).
                    if !asker.message.isEmpty { QuestionMessage(text: asker.message) }
                    Label { Text(verbatim: asker.host).foregroundStyle(Palette.ink) } icon: { Image(systemName: "globe").foregroundStyle(Palette.dim) }
                        .accessibilityIdentifier("peek.host")
                case .choose:
                    if !asker.message.isEmpty, asker.message != q.fields.first.map(QuestionForm.text(of:)) { QuestionMessage(text: asker.message) }
                    if AppModel.peekCarriesCard(a), let f = q.fields.first {
                        QuestionHeader(field: f, isMulti: f.kind == QuestionDraft.Kind.multi)
                    } else {
                        questionAsk(q)
                    }
                }
            } else {
                ApprovalSubject(approval: a, maxValue: 120)
            }
        } else if e.state == SessionState.setupFailed {
            // Head and buttons say it; the output is behind
            // Open Setup Terminal.
            EmptyView()
        } else if e.state == SessionState.error, !e.lastError.isEmpty {
            CodeBlock(text: e.lastError)
        } else if let r = e.review, r.kind == ReviewKind.workspaceProposed {
            // The name, the agent and the prompt it would start with.
            let a = Ask.of(e, agent: { model.proposedAgent($0) })
            AskLine(label: a.label, detail: a.detail)
            Text(verbatim: r.body).foregroundStyle(Palette.ink).lineLimit(6).textSelection(.enabled)
        } else if let r = e.review, r.kind == ReviewKind.prReady || r.kind == ReviewKind.prProposed {
            let a = Ask.of(e)
            AskLine(label: a.label, detail: a.detail)
            if e.hasProposalFailure {
                // Why opening failed, and where it stands.
                Text(verbatim: e.rejectionReason).foregroundStyle(Palette.dim)
            }
        } else if e.state == SessionState.rateLimited, e.rateLimitResetsAt > 0 {
            // The reset is in the head; the field below takes the reply.
            EmptyView()
        } else if e.state == SessionState.stalled {
            Text(verbatim: Ask.of(e).detail.plain).foregroundStyle(Palette.ink)
        } else {
            let text = peek.lastMessage ?? stripGlyph(e.summary)
            if peek.loading, peek.lastMessage == nil {
                ProgressView().controlSize(.small)
            } else {
                Text(markdown(text))
                    .foregroundStyle(Palette.ink)
                    .lineLimit(12)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
        }
    }

    /// Approve Plan: the plan's first heading in bold, its first lines in
    /// `dim`, on `fill-1`.
    private func planAsk(_ plan: LastPlan) -> some View {
        let o = PlanReader.outline(plan.markdown)
        let lines = o.rest.filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty && PlanReader.heading($0) == nil }.prefix(3).joined(separator: " ")
        return VStack(alignment: .leading, spacing: Space.s1) {
            Text(verbatim: o.title).fontWeight(.semibold).foregroundStyle(Palette.ink).lineLimit(2)
            if !lines.isEmpty {
                Text(markdown(lines)).foregroundStyle(Palette.dim).lineLimit(3)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, Space.s2)
        .padding(.horizontal, 10)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .accessibilityElement(children: .combine)
    }

    /// Questions the peek does not carry (several, or a preview column):
    /// “3 questions” in medium and the headers in dim, then the questions
    /// in dim (board 318).
    private func questionAsk(_ q: Question) -> some View {
        let titles = q.fields.map(\.title).filter { !$0.isEmpty }
        var head = TextRuns()
        head.add(q.fields.count > 1 ? String(localized: "\(q.fields.count) questions", comment: "Peek: a request with several questions") : QuestionForm.text(of: q.fields.first ?? QuestionField()),
                 Palette.ink, font: .style(.bodyMedium))
        if q.fields.count > 1, !titles.isEmpty {
            head.add(" · " + titles.joined(separator: " · "), Palette.dim)
        }
        return VStack(alignment: .leading, spacing: Space.s1) {
            head.text.lineLimit(2)
            if q.fields.count > 1 {
                Text(verbatim: q.fields.map { QuestionForm.text(of: $0) }.joined(separator: " · ")).foregroundStyle(Palette.dim).lineLimit(3)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("peek.question")
    }

    /// The field with Send for a reply; the card's buttons for the rest.
    @ViewBuilder private func answer(_ e: InboxEntry, _ peek: PeekModel, suggestions: [String]) -> some View {
        @Bindable var peek = peek
        let keys = model.settings.singleKeyShortcuts
        if let a = e.approvals.first(where: \.isOpen) {
            if AppModel.peekCarriesCard(a), a.question?.confirm == true {
                // A confirmation answers in place (board 319).
                CardActions(actions: [
                    CardAction(title: LocalizedStringResource("Decline", comment: "Question card: turn down a confirmation or a page to open"), key: "x", identifier: "peek.decline", leads: true) {
                        Task { await peek.skip(model) }
                    },
                    CardAction(title: LocalizedStringResource("Continue", comment: "Question card: go on with what the MCP server or the harness asked"), key: "↩", role: .primary,
                               identifier: "peek.continue") { Task { await peek.answer(model, open: false) } },
                ], showKeys: keys)
            } else if AppModel.peekCarriesCard(a) {
                // One question: the peek carries the card (board 318).
                let d = model.draft(for: a)
                QuestionForm(approval: a, showKeys: keys) { Task { await peek.answer(model, open: false) } }
                CardActions(actions: [
                    CardAction(title: LocalizedStringResource("Skip", comment: "Card reply, question card: skip the agent's question"), key: "x", identifier: "peek.skip", leads: true) {
                        Task { await peek.skip(model) }
                    },
                    QuestionForm.sendAction(d, identifier: "peek.send") { Task { await peek.answer(model, open: false) } },
                ], showKeys: keys)
            } else if a.isQuestion {
                // Several questions or a preview column: Answer… opens the
                // workspace on the card; so does Open… for a page, which
                // never opens the link itself (board 319).
                let page = a.question?.link != nil
                CardActions(actions: [
                    CardAction(title: page ? LocalizedStringResource("Decline", comment: "Question card: turn down a confirmation or a page to open")
                                           : LocalizedStringResource("Skip", comment: "Card reply, question card: skip the agent's question"),
                               key: "x", identifier: "peek.skip", leads: true) {
                        Task { await peek.skip(model) }
                    },
                    CardAction(title: page ? LocalizedStringResource("Open…", comment: "Board card and peek: open the workspace on the page an MCP server asks you to open")
                                           : LocalizedStringResource("Answer…", comment: "Row menu, Peek, Board card: open the workspace on the agent's question"),
                               key: "↩", role: .primary, identifier: page ? "peek.openPage" : "peek.answer") { openSession(e) },
                ], showKeys: keys)
            } else if model.canQuickDecide(a, Decision.allowOnce) {
                CardActions(actions: [
                    CardAction(title: LocalizedStringResource("Deny", comment: "Approval card"), key: "x") { Task { await peek.decide(Decision.rejectOnce, model) } },
                    CardAction(title: LocalizedStringResource("Always Allow", comment: "Approval card"), key: "A") { Task { await peek.decide(Decision.allowAlways, model) } },
                    CardAction(title: LocalizedStringResource("Allow Once", comment: "Approval card"), key: "a", role: .primary) { Task { await peek.decide(Decision.allowOnce, model) } },
                ], showKeys: keys)
            } else if let o = PlanReader.peekOptions(a.choices) {
                // Approve Plan: Read Plan, then the agent's default and Keep
                // Planning; the options that turn approvals off stay with
                // the card and the window.
                CardActions(actions: planActions(e, o, peek), showKeys: keys)
            } else {
                CardActions(actions: [CardAction(title: LocalizedStringResource("Open", comment: "Peek: open the session"), key: "↩", role: .primary) { openSession(e) }],
                            showKeys: keys)
            }
        } else if peek.canReply(e) {
            let wait = e.state == SessionState.rateLimited
            ComposerFrame(hints: dictation.listening
                            ? String(localized: "Listening · \(dictation.language) · ⇧⌘D stops · ↩ stops and sends · Esc discards", comment: "Composer hints while dictating")
                            : suggestions.isEmpty ? "" : String(localized: "⇥ use a suggestion", comment: "Peek field hint"),
                          sendTitle: wait ? LocalizedStringResource("Send at Reset", comment: "Ask card: hold what you wrote until the limit resets")
                                          : LocalizedStringResource("Send", comment: "Composer button"),
                          canSend: !peek.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                          listening: dictation.listening, levels: dictation.levels,
                          send: { Task { await peek.send(model) } }) {
                EmptyView()
            } field: {
                // The composer's placeholder.
                TextField(String(localized: "Message the agent…", comment: "Composer placeholder"), text: $peek.draft, axis: .vertical)
                    .textFieldStyle(.plain)
                    .lineLimit(1...4)
                    .focused($focus, equals: .reply)
                    .onKeyPress(.return, phases: .down) { press in
                        if press.modifiers.contains(.option) || press.modifiers.contains(.shift) { peek.draft += "\n"; return .handled }
                        Task {
                            // ↩ while dictating stops it and sends what was said, as in the composer.
                            if dictation.listening {
                                await dictation.stop()
                                finishDictation()
                            }
                            await peek.send(model, open: press.modifiers.contains(.command))
                        }
                        return .handled
                    }
                    .onKeyPress(.tab) {
                        guard !suggestions.isEmpty else { return .ignored }
                        peek.cycleSuggestion(suggestions)
                        return .handled
                    }
                    .onKeyPress(.downArrow) { peek.move(1, model); return .handled }
                    .onKeyPress(.upArrow) { peek.move(-1, model); return .handled }
                    .onKeyPress(.escape) { close(); return .handled }
                    .accessibilityLabel(Text("Message to \(model.title(of: e.workspace))"))
            }
        } else {
            CardActions(actions: remedies(e), showKeys: keys)
        }
    }

    /// Approve Plan: Read Plan, Keep Planning and the agent's default.
    private func planActions(_ e: InboxEntry, _ o: (accept: ApprovalOption, reject: ApprovalOption?), _ peek: PeekModel) -> [CardAction] {
        let read = LocalizedStringResource("Read Plan", comment: "Approve plan card, row menu and plan line: open the plan in its own window")
        var actions: [CardAction] = []
        actions.append(CardAction(title: read, key: AppCommand.command(.readPlan).shortcut?.display, role: .plain, identifier: "peek.readPlan",
                                  disabled: !model.canReadPlan(e.workspace)) { model.readPlanOfSelection() })
        if let reject = o.reject {
            actions.append(CardAction(title: LocalizedStringResource(stringLiteral: reject.name), key: "x", identifier: "peek.planReject") {
                Task { await peek.decidePlan(reject, model) }
            })
        }
        actions.append(CardAction(title: LocalizedStringResource(stringLiteral: o.accept.name), key: "a", role: .primary, identifier: "peek.planAccept") {
            Task { await peek.decidePlan(o.accept, model) }
        })
        return actions
    }

    private func remedies(_ e: InboxEntry) -> [CardAction] {
        let peek = model.peek
        switch e.state {
        case SessionState.setupFailed:
            return [CardAction(title: LocalizedStringResource("Open Setup Terminal", comment: "Ask card")) { model.openTerminal(ref: e.workspace, name: "setup") },
                    CardAction(title: LocalizedStringResource("Rerun Setup", comment: "Ask card"), key: "u", role: .primary) { Task { await peek.remedy(model) } }]
        case SessionState.stalled:
            return [CardAction(title: LocalizedStringResource("Cancel Turn", comment: "Ask card"), key: "c", role: .primary) { Task { await peek.remedy(model) } }]
        case SessionState.error:
            return [CardAction(title: LocalizedStringResource("Reclaim", comment: "Ask card"), key: "R", role: .primary) { Task { await peek.remedy(model) } }]
        default:
            if e.isWorkspaceProposal {
                return [CardAction(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal")) {
                            Task { await model.declineWorkspaceProposal(e); model.peek.advance(model) }
                        },
                        CardAction(title: LocalizedStringResource("Start", comment: "Row quick action: start the workspace an agent proposed"), role: .primary,
                                   disabled: e.declineOnly, help: e.declineOnly ? DeclineOnly.help : "") {
                            Task { await peek.remedy(model) }
                        }]
            }
            if e.isProposal {
                let buttons = model.proposalActions(for: e.workspace)
                var actions = [CardAction(title: LocalizedStringResource("Decline", comment: "Row quick action: drop an agent's pull request proposal"),
                                          disabled: !buttons.canDecline) {
                                   Task { if await model.declineProposal(e) { model.peek.advance(model) } }
                               },
                               CardAction(title: ProposalCard.openTitle(buttons), role: buttons.primary == .open ? .primary : .normal, disabled: !buttons.canOpen) {
                                   Task { await peek.remedy(model) }
                               }]
                if buttons.offersSendBack {
                    // The proposal stays, so the panel does too.
                    actions.append(CardAction(title: LocalizedStringResource("Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again"),
                                              role: .primary, disabled: !buttons.canSendBack) {
                        Task { await model.sendBackProposal(e) }
                    })
                }
                return actions
            }
            if let r = e.review, r.kind == ReviewKind.prReady {
                let title = ForgeKind(url: r.prUrl)?.mergeRequests == true
                    ? LocalizedStringResource("Open Merge Request", comment: "Peek: a GitLab merge request ready to merge")
                    : LocalizedStringResource("Open Pull Request", comment: "Peek: a pull request ready to merge")
                return [CardAction(title: title, role: .primary) {
                    Task { await peek.remedy(model) }
                }]
            }
            return [CardAction(title: LocalizedStringResource("Open", comment: "Peek: open the session"), key: "↩", role: .primary) { openSession(e) }]
        }
    }

    /// The key hints along the bottom, in `meta`.
    private func hints(_ e: InboxEntry, _ peek: PeekModel, suggestions: [String]) -> some View {
        var parts = [String(localized: "↑ ↓ next ask", comment: "Peek hint")]
        if !suggestions.isEmpty {
            parts.append(suggestions.count == 2 ? String(localized: "1–2 pick", comment: "Peek hint") : String(localized: "1–3 pick", comment: "Peek hint"))
        }
        if peek.canReply(e) { parts.append(String(localized: "⌘↩ send and open", comment: "Peek hint")) }
        if let a = openQuestion(e), AppModel.peekCarriesCard(a) {
            let n = min(model.draft(for: a).rows.count, 9)
            if n > 1 { parts.append(String(localized: "1–\(n) pick", comment: "Peek hint: the question's options and their keys")) }
            parts.append(String(localized: "⌘↩ send and open", comment: "Peek hint"))
        }
        if let a = e.approvals.first(where: \.isOpen), a.toolKind == "switch_mode", let o = PlanReader.peekOptions(a.choices) {
            parts = [String(localized: "a \(o.accept.name.lowercased())", comment: "Peek hint: the plan's default option and its key")]
            if let reject = o.reject { parts.append(String(localized: "x \(reject.name.lowercased())", comment: "Peek hint: the plan's reject option and its key")) }
            parts.append(String(localized: "\(AppCommand.command(.readPlan).shortcut?.display ?? "") read the plan", comment: "Peek hint: Read Plan and its shortcut"))
        }
        return HStack {
            Text(verbatim: parts.joined(separator: " · "))
            Spacer()
            Text("esc close", comment: "Peek hint")
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
    }

    /// The panel's keys while the field does not have focus.
    private func key(_ press: KeyPress, _ e: InboxEntry) -> KeyPress.Result {
        let peek = model.peek
        let suggestions = e.state == SessionState.awaitingInput ? PeekModel.suggestions(in: peek.lastMessage ?? e.summary) : []
        // A question the peek carries: the Other field types its own keys
        // (↩ there sends); otherwise digits pick, ↩ sends, ⌘↩ sends and
        // opens.
        if let a = openQuestion(e), AppModel.peekCarriesCard(a) {
            if (NSApp.keyWindow?.firstResponder as? NSTextView)?.isEditable == true, press.key != .escape { return .ignored }
            if press.key == .return {
                Task { await peek.answer(model, open: press.modifiers.contains(.command)) }
                return .handled
            }
            if model.settings.singleKeyShortcuts, press.modifiers.subtracting(.shift).isEmpty, let n = Int(press.characters), (1...9).contains(n) {
                model.editDraft(a) { _ = $0.pick(n - 1) }
                return .handled
            }
        }
        switch press.key {
        case .escape: close(); return .handled
        case .downArrow: peek.move(1, model); return .handled
        case .upArrow: peek.move(-1, model); return .handled
        case .tab where !suggestions.isEmpty && focus != .reply:
            peek.cycleSuggestion(suggestions)
            return .handled
        case .return where focus != .reply:
            if press.modifiers.contains(.command) || !peek.canReply(e) { openSession(e) } else { peek.takeFocus() }
            return .handled
        default: break
        }
        guard focus != .reply, model.settings.singleKeyShortcuts, press.modifiers.subtracting(.shift).isEmpty else { return .ignored }
        switch press.characters {
        case "1", "2", "3":
            guard let n = Int(press.characters), n <= suggestions.count else { return .ignored }
            peek.pick(n - 1, suggestions)
        case "x" where e.approvals.first(where: \.isOpen)?.isQuestion == true:
            Task { await peek.skip(model) }
        case "a" where planOptions(e) != nil: Task { await peek.decidePlan(planOptions(e)!.accept, model) }
        case "x" where planOptions(e)?.reject != nil: Task { await peek.decidePlan(planOptions(e)!.reject!, model) }
        case "a": Task { await peek.decide(Decision.allowOnce, model) }
        case "A": Task { await peek.decide(Decision.allowAlways, model) }
        case "x": Task { await peek.decide(Decision.rejectOnce, model) }
        case "u" where e.state == SessionState.setupFailed: Task { await peek.remedy(model) }
        case "c" where e.state == SessionState.stalled: Task { await peek.remedy(model) }
        case "R" where e.state == SessionState.error: Task { await peek.remedy(model) }
        case "b" where e.isProposal && model.proposalActions(for: e.workspace).offersSendBack:
            Task { await model.sendBackProposal(e) }
        case "p" where peek.canReply(e): peek.takeFocus()
        default: return .ignored
        }
        return .handled
    }

    /// The entry's open question, if its first open approval is one.
    private func openQuestion(_ e: InboxEntry) -> Approval? {
        e.approvals.first(where: \.isOpen).flatMap { $0.isQuestion ? $0 : nil }
    }

    /// The options an Approve Plan ask answers in the peek.
    private func planOptions(_ e: InboxEntry) -> (accept: ApprovalOption, reject: ApprovalOption?)? {
        guard let a = e.approvals.first(where: \.isOpen), a.toolKind == "switch_mode" else { return nil }
        return PlanReader.peekOptions(a.choices)
    }

    private func openSession(_ e: InboxEntry) {
        model.peek.close()
        model.open(e)
    }

    private func close() {
        model.peek.close()
    }
}
