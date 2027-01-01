import SulkyKit
import SwiftUI

/// The 7 pt state dot: filled in the state's hue, a hollow 1.5 pt ring in
/// `gray` for starting and stopped. Never read by VoiceOver (the word is),
/// never a target, never alone.
struct StateDot: View {
    let state: String
    var size: CGFloat = Layout.dot

    var body: some View {
        let style = StateStyle(state)
        Group {
            if style.hollow {
                Circle().strokeBorder(style.color, lineWidth: 1.5)
            } else {
                Circle().fill(style.color)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// A plain dot in a color: results, terminals, the daemon line (6 pt).
struct Dot: View {
    let color: Color
    var size: CGFloat = Layout.smallDot
    var hollow = false

    var body: some View {
        Group {
            if hollow { Circle().strokeBorder(color, lineWidth: 1.5) } else { Circle().fill(color) }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// A state as a dot and its word in `ink`; the age after “ · ” in `dim`.
/// `header` is the session header's sub-line: the word in 11 pt medium.
struct StateBadge: View {
    enum Variant { case standard, header }

    let state: String
    var age: String = ""
    var variant: Variant = .standard

    var body: some View {
        let style = StateStyle(state)
        HStack(spacing: 6) {
            StateDot(state: state)
            Text(style.word)
                .font(.style(variant == .header ? .section : .body))
                .foregroundStyle(Palette.ink)
            if !age.isEmpty {
                Text(verbatim: "·").foregroundStyle(Palette.dim)
                Text(verbatim: age).foregroundStyle(Palette.dim).monospacedDigit()
            }
        }
        .font(.style(variant == .header ? .meta : .body))
        .lineLimit(1)
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(age.isEmpty ? Text(style.word) : Text("\(Text(style.word)), \(age)"))
    }
}

/// A row's second line: the ask label in `ink`, then “ · ” and the detail in
/// `dim`, one line, truncated at the tail. Code in the detail is SF Mono 12.
struct AskLine: View {
    let label: LocalizedStringResource?
    let detail: AskDetail
    var style: TypeStyle = .body
    /// The menu bar shows the whole ask in dim.
    var labelColor: Color = Palette.ink

    var body: some View {
        if detail.code.isEmpty || detail.suffix.isEmpty {
            whole
                .font(.style(style))
                .lineLimit(1)
                .truncationMode(.tail)
        } else {
            // Words after the code (German “%@ ausführen”): only the code
            // truncates, so the verb stays visible.
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                lead.layoutPriority(1)
                Text(verbatim: detail.code).font(.style(.code)).foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                Text(verbatim: detail.suffix).foregroundStyle(Palette.dim).lineLimit(1).fixedSize().layoutPriority(1)
            }
            .font(.style(style))
            .accessibilityElement(children: .combine)
        }
    }

    /// The label and the whole detail as one text.
    private var whole: Text {
        var runs = TextRuns()
        if let label {
            runs.add(String(localized: label), labelColor)
            runs.add(" · ", Palette.dim)
        }
        detail.add(to: &runs)
        return runs.text
    }

    /// The label and the words before the code.
    private var lead: some View {
        var runs = TextRuns()
        if let label {
            runs.add(String(localized: label), labelColor)
            runs.add(" · ", Palette.dim)
        }
        if !detail.prefix.isEmpty { runs.add(detail.prefix, Palette.dim) }
        return runs.text.lineLimit(1).truncationMode(.tail)
    }
}

/// The detail of an ask: plain words, or words with a code part (“run
/// `npm test`”).
struct AskDetail: Equatable {
    var prefix: String = ""
    var code: String = ""
    var suffix: String = ""

    init(_ words: String) { prefix = words }

    /// A localized template with one %@ for the code part (“run %@”, German
    /// “%@ ausführen”), so word order follows the language.
    init(template: String, code: String, before: String = "") {
        let parts = template.components(separatedBy: "%@")
        self.prefix = before + (parts.first ?? "")
        self.code = code
        self.suffix = parts.count > 1 ? parts[1...].joined(separator: "%@") : ""
    }
    init(prefix: String = "", code: String, suffix: String = "") {
        self.prefix = prefix
        self.code = code
        self.suffix = suffix
    }

    var plain: String { prefix + code + suffix }

    func add(to runs: inout TextRuns, codeColor: Color = Palette.dim) {
        if !prefix.isEmpty { runs.add(prefix, Palette.dim) }
        if !code.isEmpty { runs.add(code, codeColor, font: .style(.code)) }
        if !suffix.isEmpty { runs.add(suffix, Palette.dim) }
    }
}

/// The ask of a waiting session in words, from what the API says: the
/// approval's subject, the question, the reset time, the error.
enum Ask {
    /// Label and detail of an inbox entry.
    /// `agent` names a proposed workspace's harness and model (the app
    /// model knows the names the harness gives its models).
    static func of(_ entry: InboxEntry, now: Date = AppClock.now, sessionName: (String) -> String? = { _ in nil },
                   agent: @MainActor (InboxEntry) -> String = Ask.agent)
        -> (label: LocalizedStringResource?, detail: AskDetail) {
        if let h = entry.snoozed {
            return (LocalizedStringResource("Snoozed", comment: "Ask label: put aside until an event or a time"),
                    AskDetail(until(h.untilKind, at: h.untilAt, session: sessionName(h.untilRef))))
        }
        if let r = entry.review {
            if r.kind == ReviewKind.prReady {
                let checks = r.checks == "success" ? String(localized: "checks passing", comment: "Ready to merge: the pull request's checks")
                    : String(localized: "no checks", comment: "Ready to merge: the pull request has no checks")
                return (LocalizedStringResource("Ready to merge", comment: "Ask label: a pull request ready to merge"), AskDetail(checks))
            }
            if r.kind == ReviewKind.prProposed {
                // No board draws it: Ready to merge's pattern, the title as
                // the detail.
                // Rejected by origin, then sent to the agent: the row says
                // where the proposal stands.
                let label: LocalizedStringResource = switch entry.proposalPhase {
                case .proposed: LocalizedStringResource("Pull request proposed", comment: "Ask label: an agent proposed a pull request")
                case .rejected: LocalizedStringResource("Push rejected", comment: "Ask label: origin refused the push of a proposed pull request")
                case .sentBack: LocalizedStringResource("Sent to the agent", comment: "Ask label: the rejection of a proposal's push was sent to the agent")
                }
                return (label,
                        AskDetail(r.draft ? String(localized: "draft: \(r.title)", comment: "Proposed pull request: a draft and its title") : r.title))
            }
            if r.kind == ReviewKind.workspaceProposed {
                // “Workspace proposed · tax-tests · OpenCode · Sonnet 5.5 · Plan”;
                // its planner's workspace archived, what is left to do.
                return (LocalizedStringResource("Workspace proposed", comment: "Ask label: an agent proposed a workspace"),
                        AskDetail([r.title, r.plannerArchived ? DeclineOnly.words : agent(entry)].filter { !$0.isEmpty }.joined(separator: " · ")))
            }
            let detail = r.files > 0 ? String(localized: "\(r.files) files changed", comment: "Turn ended: files the turn edited")
                : stripGlyph(entry.summary)
            return (StateStyle.turnEnded, AskDetail(detail))
        }
        let open = entry.approvals.filter(\.isOpen)
        if let a = open.first {
            return (StateStyle.askLabel(state: SessionState.needsApproval, toolKind: a.toolKind, question: a.question), approvalDetail(a, harness: entry.harness))
        }
        let label = StateStyle(entry.state).ask
        if entry.state == SessionState.setupFailed, entry.lastErrorMessage?.id == "start_failed" {
            // A held start the daemon could not start: setup was fine.
            return (LocalizedStringResource("Agent did not start", comment: "Ask label: a held start failed"),
                    AskDetail(said(entry.lastErrorMessage, else: lastLine(entry.lastError))))
        }
        switch entry.state {
        case SessionState.rateLimited where entry.rateLimitResetsAt > 0:
            return (label, AskDetail(resetPhrase(entry.rateLimitResetsAt, now: now)))
        case SessionState.error where !entry.lastError.isEmpty, SessionState.setupFailed where !entry.lastError.isEmpty:
            return (label, AskDetail(said(entry.lastErrorMessage, else: lastLine(entry.lastError))))
        case SessionState.stalled:
            return (label, AskDetail(String(localized: "no output for \(age(since: entry.since, now: now)) during a turn", comment: "Stalled ask")))
        default:
            return (label, AskDetail(stripGlyph(entry.summary)))
        }
    }

    /// A proposed workspace's harness, model and stop (when not Ask) as the
    /// review names them.
    static func agent(_ entry: InboxEntry) -> String {
        guard let r = entry.review else { return "" }
        return [harnessName(r.harness), r.model, ProposalStart.namesStop(r.stop) ? StopRing.word(r.stop) : ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// “run `npm test -- --watch=false`”; a subagent's: “subagent: run …”.
    static func approvalDetail(_ a: Approval, harness: String = "") -> AskDetail {
        let subject = stripGlyph(a.detail.isEmpty ? a.title : a.detail)
        let sub = a.subagent.isEmpty ? "" : String(localized: "subagent: ", comment: "Before a subagent's approval in a row")
        // An MCP call is words, never a command or its JSON.
        if let call = a.mcpCall { return AskDetail(sub + call.words) }
        // A question: what it asks; several say how many (board 318). One
        // an MCP server or the harness puts up names who asks first, and a
        // confirmation or a page says its message or its host (board 319).
        if a.isQuestion, let q = a.question { return AskDetail(sub + Self.questionAsk(q, harness: harness)) }
        // Approve plan says what approving does (board 408); the plan's
        // name is the daemon's English detail, and Read Plan shows it.
        if a.toolKind == "switch_mode" {
            return AskDetail(sub + String(localized: "exit plan mode", comment: "Approval card: Approve plan"))
        }
        if a.toolKind == "execute" {
            return AskDetail(template: String(localized: "run %@", comment: "An approval's ask: the command in SF Mono"), code: subject, before: sub)
        }
        if a.toolKind == "edit" || a.toolKind == "delete" || a.toolKind == "move" || a.toolKind == "read" {
            let verb = a.title.isEmpty ? "" : stripGlyph(a.title) + " "
            return AskDetail(prefix: sub + (a.detail.isEmpty ? "" : verb), code: a.detail.isEmpty ? stripGlyph(a.title) : a.detail)
        }
        return AskDetail(sub + subject)
    }

    /// What a question says in a row: its summary, “linear: …” when an MCP
    /// server or the harness asks, the message of a confirmation, the host of
    /// a page to open (board 319).
    static func questionAsk(_ q: Question, harness: String = "") -> String {
        let asker = QuestionAsker(q)
        let text = asker.kind == .choose ? questionSummary(q) : asker.subject(question: q.text)
        return asker.attributing(text, harness: harness)
    }

    /// “3 questions · Which regions first?”, or the question alone.
    static func questionSummary(_ q: Question) -> String {
        q.fields.count > 1 ? String(localized: "\(q.fields.count) questions · \(q.text)", comment: "Several questions in one request: how many and the first") : q.text
    }

    /// What a snoozed entry waits for: “until the limit resets”, “until
    /// checks finish”, “until cart-tax is done”, “until 14:57”.
    static func until(_ kind: String, at: Int, session: String?) -> String {
        switch kind {
        case SnoozeUntil.reset: return String(localized: "until the limit resets", comment: "Snoozed: condition")
        case SnoozeUntil.checks: return String(localized: "until checks finish", comment: "Snoozed: condition")
        case SnoozeUntil.session:
            guard let session else { return String(localized: "until another agent is done", comment: "Snoozed: condition") }
            return String(localized: "until \(session) is done", comment: "Snoozed: condition, another session's turn")
        default:
            return at > 0 ? String(localized: "until \(clockTime(unixSeconds: at))", comment: "Snoozed: condition, a time") : ""
        }
    }

    /// “resets 14:20, in 23m”.
    static func resetPhrase(_ unix: Int, now: Date = AppClock.now) -> String {
        let left = unix - Int(now.timeIntervalSince1970)
        let at = clockTime(unixSeconds: unix)
        return left > 0
            ? String(localized: "resets \(at), in \(compactDuration(left))", comment: "Rate limit ask: reset time and how long until then")
            : String(localized: "resets \(at)", comment: "Rate limit ask: reset time")
    }

    /// The command a failed setup ran (“npm ci exited 1” → “npm ci”), for
    /// the card's head; "" when the detail says no more.
    static func failedCommand(_ detail: String) -> String {
        guard let m = detail.firstMatch(of: /^(.+?) exited \d+/) else { return "" }
        return String(m.1)
    }

    static func lastLine(_ s: String) -> String {
        s.split(whereSeparator: \.isNewline).last.map(String.init) ?? s
    }
}

/// “on devbox” beside a window's title while an external daemon runs on
/// another machine: paths and terminals are remote then.
struct RemoteHostLabel: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if let host = model.remoteHost {
            Text("on \(host)", comment: "Window title: the daemon runs on another machine")
                .font(.style(.body))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .fixedSize()
        }
    }
}
