import SulkyKit
import SwiftUI

/// A button of a card: the word, its single key at 60 % beside it (“Allow
/// Once a”). The shortcut itself lives in the menu; the button only shows it.
struct CardAction: Identifiable {
    enum Role { case normal, primary, plain }

    let id = UUID()
    let title: LocalizedStringResource
    var key: String? = nil
    var role: Role = .normal
    /// The button's accessibility identifier (the UI tests).
    var identifier = ""
    /// Shown but not usable; `help` says why.
    var disabled = false
    var help = ""
    /// Stands at the leading edge in its own style (the question card's
    /// Skip, board 317); plain ones always do.
    var leads = false
    var perform: () -> Void = {}
}

/// The row of a card's buttons: plain and leading ones lead, the rest trail.
struct CardActions: View {
    let actions: [CardAction]
    var showKeys = true

    var body: some View {
        HStack(spacing: Space.s2) {
            ForEach(actions.filter { $0.role == .plain || $0.leads }) { a in button(a) }
            Spacer(minLength: Space.s2)
            ForEach(actions.filter { $0.role != .plain && !$0.leads }) { a in button(a) }
        }
    }

    @ViewBuilder private func button(_ a: CardAction) -> some View {
        let label = HStack(spacing: Space.s2) {
            Text(a.title)
            if showKeys, let k = a.key { Text(verbatim: k).font(.style(.meta)).opacity(0.6) }
        }
        Group {
            switch a.role {
            case .primary where a.key == "↩":
                Button(action: a.perform) { label }.buttonStyle(.borderedProminent).controlSize(.large).keyboardShortcut(.defaultAction)
            case .primary:
                Button(action: a.perform) { label }.buttonStyle(.borderedProminent).controlSize(.large)
            case .normal:
                Button(action: a.perform) { label }.buttonStyle(.bordered).controlSize(.large)
            case .plain:
                Button(action: a.perform) { label }.buttonStyle(.borderless).foregroundStyle(Palette.dim).controlSize(.large)
            }
        }
        .disabled(a.disabled)
        .help(a.help)
        .accessibilityIdentifier(a.identifier)
    }
}

/// A command, path or error in a quiet code block: `fill-1`, SF Mono 12,
/// wraps.
struct CodeBlock: View {
    let text: String

    var body: some View {
        Text(verbatim: text)
            .font(.style(.code))
            .lineSpacing(TypeStyle.code.lineSpacing)
            .foregroundStyle(Palette.ink)
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, Space.s2)
            .padding(.horizontal, 10)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
    }
}

/// The shape every card above the composer shares: `raised`, radius 14, a
/// 1 pt edge (`signal-line` for an approval, `line-strong` for the rest);
/// the dot, the label in medium, the meta after “ · ”.
struct AskCardFrame<Body: View>: View {
    let state: String
    let label: Text
    var meta: [String] = []
    var approval = false
    /// At the trailing end of the label row (Approve Plan's Read Plan).
    var accessory: AnyView? = nil
    @ViewBuilder let content: () -> Body

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: Space.s2) {
                StateDot(state: state)
                label.fontWeight(.medium).foregroundStyle(Palette.ink).lineLimit(1)
                if !meta.isEmpty {
                    // A failed setup's command is here: copyable.
                    Text(verbatim: "· " + meta.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                        .textSelection(.enabled)
                }
                Spacer(minLength: 0)
                if let accessory { accessory }
            }
            content()
        }
        .font(.style(.body))
        .padding(.vertical, 14)
        .padding(.horizontal, Space.s4)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(approval ? Palette.signalLine : Palette.lineStrong, lineWidth: 1))
        .accessibilityElement(children: .contain)
    }
}

/// The approval card: what it asks, the command in a code block, Deny with
/// Reason… · Deny x · Always Allow A · Allow Once a. Options are chosen by
/// kind, never by id; Approve Plan shows the agent's options by name.
struct ApprovalCard: View {
    let approval: Approval
    var index = 1
    var count = 1
    var showKeys = true
    var decide: (_ kind: String, _ optionID: String) -> Void = { _, _ in }
    var denyWithReason: (() -> Void)? = nil
    /// Approve Plan: what an option means for approvals (“approvals off –
    /// asks to confirm”), from the session's modes.
    var consequence: (_ kind: String, _ optionID: String) -> String? = { _, _ in nil }
    /// Approve Plan: opens the plan in its own window (Read Plan, Space).
    var readPlan: (() -> Void)? = nil

    var body: some View {
        let plan = approval.toolKind == "switch_mode"
        AskCardFrame(state: SessionState.needsApproval, label: Text(what), meta: meta, approval: true,
                     accessory: plan ? readPlan.map { read in AnyView(ReadPlanButton(showKey: showKeys, action: read)) } : nil) {
            if subject != nil { ApprovalSubject(approval: approval) }
            if plan {
                PlanOptionsList(rows: PlanReader.rows(approval.choices), showKeys: showKeys, consequence: consequence, decide: decide)
            } else {
                CardActions(actions: actions, showKeys: showKeys)
            }
        }
        .accessibilityLabel(Text("Approval: \(Text(what)), \(subject ?? ""), asked \(age(since: approval.requestedAt)) ago"))
    }

    private var what: LocalizedStringResource { Self.what(approval) }

    /// “Run a command”, “Edit a file”, “Approve plan”, an MCP call in words
    /// (“github: create_issue”); else the agent's title.
    static func what(_ approval: Approval) -> LocalizedStringResource {
        if let call = approval.mcpCall { return LocalizedStringResource(stringLiteral: call.cardLabel) }
        switch approval.toolKind {
        case "execute": return LocalizedStringResource("Run a command", comment: "Approval card label")
        case "edit": return LocalizedStringResource("Edit a file", comment: "Approval card label")
        case "switch_mode": return LocalizedStringResource("Approve plan", comment: "Approval card label")
        default: return LocalizedStringResource(stringLiteral: stripGlyph(approval.title.isEmpty ? approval.toolKind : approval.title))
        }
    }

    private var meta: [String] {
        var m: [String] = []
        if approval.toolKind == "switch_mode" { m.append(String(localized: "exit plan mode", comment: "Approval card: Approve plan")) }
        m.append(String(localized: "asked \(age(since: approval.requestedAt)) ago", comment: "Approval card"))
        if count > 1 { m.append(String(localized: "\(index) of \(count)", comment: "Approval card: several wait")) }
        if !approval.subagent.isEmpty {
            m.append(String(localized: "asked by the subagent “\(approval.subagent)”", comment: "Approval card"))
        }
        return m
    }

    /// What the card shows under its label. Approve plan has none (board
    /// 33): Read Plan, the Plan chip and the plan's row name the plan.
    private var subject: String? {
        if approval.toolKind == "switch_mode" { return nil }
        let s = approval.subject()
        return s.isEmpty ? nil : s
    }

    private var actions: [CardAction] {
        let kinds = Set(approval.choices.map(\.kind))
        let offers = { (k: String) in kinds.isEmpty || kinds.contains(k) }
        var a: [CardAction] = []
        if let denyWithReason {
            a.append(CardAction(title: LocalizedStringResource("Deny with Reason…", comment: "Approval card"), role: .plain, identifier: "approval.denyWithReason", perform: denyWithReason))
        }
        if kinds.contains(Decision.rejectAlways) {
            a.append(CardAction(title: LocalizedStringResource("Always Deny", comment: "Approval card"), identifier: "approval.denyAlways") { decide(Decision.rejectAlways, "") })
        }
        a.append(CardAction(title: LocalizedStringResource("Deny", comment: "Approval card"), key: "x", identifier: "approval.deny") { decide(Decision.rejectOnce, "") })
        if offers(Decision.allowAlways) {
            a.append(CardAction(title: LocalizedStringResource("Always Allow", comment: "Approval card"), key: "A", identifier: "approval.allowAlways") { decide(Decision.allowAlways, "") })
        }
        a.append(CardAction(title: LocalizedStringResource("Allow Once", comment: "Approval card"), key: "a", role: .primary, identifier: "approval.allowOnce") { decide(Decision.allowOnce, "") })
        return a
    }

    /// The plan's options in the card's order: the allows (the agent's
    /// first is the default), then the rejects.
    static func planOrder(_ choices: [ApprovalOption]) -> [ApprovalOption] { PlanReader.order(choices) }
}

/// Approve Plan's options one under another, the default (the agent's first
/// allow option, ↩) first, rejecting last; beside each what it means for
/// approvals. The single keys 1–4 pick them, shown at 60 % from the second
/// on. The card above the composer and the Plan window's foot draw the
/// same list, so the two cannot drift apart. `sendBack`: Send Back with
/// Reason… at the trailing end of the last row (the window only).
struct PlanOptionsList: View {
    let rows: [PlanReader.OptionRow]
    var showKeys = true
    var consequence: (_ kind: String, _ optionID: String) -> String? = { _, _ in nil }
    var decide: (_ kind: String, _ optionID: String) -> Void = { _, _ in }
    var sendBack: (() -> Void)? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(rows.enumerated()), id: \.offset) { i, row in
                let c = row.option
                HStack(spacing: Space.s3) {
                    if row.isDefault {
                        Button { decide(c.kind, c.optionId) } label: {
                            HStack(spacing: Space.s2) {
                                Text(verbatim: c.name)
                                if showKeys { Text(verbatim: "↩").font(.style(.meta)).opacity(0.6) }
                            }
                        }
                        .buttonStyle(.borderedProminent).controlSize(.large).keyboardShortcut(.defaultAction)
                        .accessibilityIdentifier("plan.option.\(i + 1)")
                    } else {
                        Button { decide(c.kind, c.optionId) } label: {
                            HStack(spacing: Space.s2) {
                                Text(verbatim: c.name)
                                if showKeys, let key = row.key { Text(verbatim: key).font(.style(.meta)).opacity(0.6) }
                            }
                        }
                        .buttonStyle(.bordered).controlSize(.large)
                        .accessibilityIdentifier("plan.option.\(i + 1)")
                    }
                    if let note = consequence(c.kind, c.optionId) {
                        // One line that gives way first: wrapped beside the
                        // button it stacked word by word and grew the card,
                        // and with it the window, past a small screen.
                        Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim)
                            .lineLimit(1).truncationMode(.tail).layoutPriority(-1)
                    }
                    if i == rows.count - 1, let sendBack {
                        Spacer(minLength: Space.s2)
                        Button(action: sendBack) {
                            HStack(spacing: Space.s2) {
                                Text("Send Back with Reason…", comment: "Plan window: reject the plan and say why")
                                if showKeys { Text(verbatim: "x").font(.style(.meta)).opacity(0.6) }
                            }
                        }
                        .buttonStyle(.borderless).foregroundStyle(Palette.dim).controlSize(.large)
                        .accessibilityIdentifier("plan.sendBack")
                    }
                }
                .accessibilityElement(children: .contain)
            }
        }
    }
}

/// Read Plan with Space beside it, small, at the trailing end of the
/// Approve Plan card's label row.
struct ReadPlanButton: View {
    var showKey = true
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Text("Read Plan", comment: "Approve plan card, row menu and plan line: open the plan in its own window")
                if showKey { Text("Space", comment: "Key cap").font(.style(.meta)).opacity(0.6) }
            }
        }
        .buttonStyle(.bordered).controlSize(.small)
        .accessibilityIdentifier("approval.readPlan")
    }
}

/// The approval card's siblings for every other state that needs you: the
/// same place and shape with a `line-strong` edge, the detail, one or two
/// actions. They replace the tinted notes under the header.
struct AskCard: View {
    let state: String
    let label: LocalizedStringResource
    var meta: [String] = []
    var text: String? = nil
    var code: String? = nil
    /// A small line under `code` (where the command runs).
    var codeNote: String? = nil
    var actions: [CardAction] = []
    var showKeys = true
    /// `code` spans in the text set in SF Mono (a command).
    var codeSpans = false

    var body: some View {
        AskCardFrame(state: state, label: Text(label), meta: meta) {
            if let text {
                (codeSpans ? codeRuns(text) : Text(verbatim: text)).foregroundStyle(Palette.ink).textSelection(.enabled)
            }
            if let code { CodeBlock(text: code) }
            if let codeNote { Text(verbatim: codeNote).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true) }
            if !actions.isEmpty { CardActions(actions: actions, showKeys: showKeys) }
        }
        .accessibilityLabel(Text("\(Text(label)): \((codeSpans ? text?.replacingOccurrences(of: "`", with: "") : text) ?? code ?? "")"))
    }
}
