import SulkyKit
import SwiftUI

/// A pull request an agent proposed through sulky's tools (`agent_prs =
/// "propose"`): no board draws it, so it follows Ready to merge
/// in the inbox and the ask cards above the composer.
extension AppModel {
    /// The proposal that waits in a workspace, if any.
    func proposal(for ref: String) -> InboxEntry? {
        inbox.first { $0.workspace == ref && $0.isProposal }
    }

    /// Whether a pull request is being opened in the workspace, from any
    /// entry point.
    func isOpeningPR(_ ref: String) -> Bool { openingPR.contains(ref) }

    /// What the proposal's buttons do now (card, Peek, rows).
    func proposalActions(for ref: String) -> ProposalActions.State {
        ProposalActions.state(opening: isOpeningPR(ref), online: isOnline, phase: proposal(for: ref)?.proposalPhase ?? .proposed)
    }

    /// Open: `workspace.pr` without a title, so the daemon takes the
    /// proposal's title, body and draft flag, pushes, opens the pull
    /// request and drops the proposal. The result line says it is under
    /// way until the answer; a second open of the workspace, from
    /// anywhere, sends nothing and answers false.
    @discardableResult
    func openProposal(_ e: InboxEntry) async -> Bool {
        guard openingPR.begin(e.workspace) else { return false }
        defer { openingPR.end(e.workspace) }
        markAnswered(e.workspace)
        showBusy(String(localized: "opening the pull request in \(title(of: e.workspace))…", comment: "Result line: a proposed pull request is being pushed and opened; the workspace's title"))
        do {
            let r = try await client.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: e.workspace))
            show(ok: true, PushSheet.headline(r, ref: e.workspace))
            await refreshInbox()
            return true
        } catch {
            let e = SulkyError(error)
            if case .rpc(let rpc) = e, let m = rpc.errorMessage, m.id == "push_rejected" {
                // The reason lives in the card (the daemon stored it); the
                // line only says that it happened.
                show(ok: false, String(localized: "push rejected in \(repoShortName(m.args["repo"] ?? ""))", comment: "Result line: origin refused the push of a proposed pull request; the repo (the card says why)"))
            } else {
                show(ok: false, PushSheet.reason(e))
            }
            await refreshInbox()
            return false
        }
    }

    /// Send to Agent: `inbox.send_back` queues a prepared prompt (pull,
    /// then propose again) to the proposing agent. The proposal stays, marked
    /// as sent, until the agent proposes again. Nothing is forced.
    @discardableResult
    func sendBackProposal(_ e: InboxEntry) async -> Bool {
        guard proposalActions(for: e.workspace).canSendBack else { return false }
        do {
            let r = try await client.call(SulkyMethods.inboxSendBack, InboxSendBackParams(entry: e.id))
            applyInbox(r.entries)
            show(ok: true, String(localized: "sent to the agent in \(title(of: e.workspace))", comment: "Result line: the rejected push of a proposal was sent to the agent that proposed it; the workspace's title"))
            return true
        } catch {
            let err = SulkyError(error)
            if case .rpc(let rpc) = err, rpc.errorMessage?.id == "proposer_ended" {
                show(ok: false, String(localized: "the agent has ended – pull in the terminal, then open it again", comment: "Result line: Send to Agent refused, the proposing agent's run has ended"))
            } else {
                report(error)
            }
            await refreshInbox()
            return false
        }
    }

    /// Decline: drops the proposal; a reason reaches the agent after its
    /// turn (the daemon refuses one when the session has ended).
    @discardableResult
    func declineProposal(_ e: InboxEntry, reason: String = "") async -> Bool {
        // Declining what is being opened would race the request.
        guard !isOpeningPR(e.workspace) else { return false }
        let why = reason.trimmingCharacters(in: .whitespacesAndNewlines)
        markAnswered(e.workspace)
        guard let r = await perform(SulkyMethods.inboxAcknowledge, InboxEntryParams(entry: e.id, reason: why)) else { return false }
        applyInbox(r.entries)
        show(ok: true, why.isEmpty
            ? String(localized: "declined the pull request proposed in \(title(of: e.workspace))", comment: "Result line: an agent's proposal dropped")
            : String(localized: "declined the pull request proposed in \(title(of: e.workspace)), the agent hears why", comment: "Result line: an agent's proposal dropped with a reason sent to the agent"))
        return true
    }
}

/// The card above the composer while an agent's proposal waits: the title,
/// the body's first line in `dim`, a Description disclosure that opens the
/// whole body in place, Decline… and Open Pull Request. Nobody needs the
/// body to decide, so it does not stand open. When opening it failed
/// because origin refused the push, the card says why and Send to Agent
/// leads.
struct ProposalCard: View {
    @Environment(AppModel.self) private var model
    let entry: InboxEntry
    @State private var declining = false
    @State private var reason = ""
    @State private var described: Bool

    init(entry: InboxEntry, described: Bool = false) {
        self.entry = entry
        _described = State(initialValue: described)
    }

    /// The primary's word: Open Pull Request, “Opening…” while it runs.
    static func openTitle(_ s: ProposalActions.State) -> LocalizedStringResource {
        switch s.openTitle {
        case .open: LocalizedStringResource("Open Pull Request", comment: "Peek: a pull request ready to merge")
        case .opening: LocalizedStringResource("Opening…", comment: "Proposal card and Peek: the pull request is being pushed and opened")
        }
    }

    /// The opened description scrolls past this many lines.
    static let descriptionLines = 12

    var body: some View {
        let r = entry.review ?? InboxReview()
        let body = r.body.trimmingCharacters(in: .whitespacesAndNewlines)
        AskCardFrame(state: entry.state, label: Text("Pull request proposed", comment: "Ask label: an agent proposed a pull request"),
                     meta: [r.draft ? String(localized: "draft", comment: "Ask card: the proposed pull request is a draft") : "",
                            String(localized: "\(age(since: entry.since)) ago", comment: "Ask card: since when")].filter { !$0.isEmpty }) {
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: r.title).foregroundStyle(Palette.ink).textSelection(.enabled)
                if let first = Self.firstLine(body) {
                    Text(verbatim: first).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                        .accessibilityIdentifier("proposal.firstLine")
                }
            }
            if !body.isEmpty { description(body) }
            let buttons = model.proposalActions(for: entry.workspace)
            if buttons.phase != .proposed { rejection(buttons.phase) }
            CardActions(actions: actions(buttons), showKeys: false)
        }
        .accessibilityLabel(Text("\(Text("Pull request proposed", comment: "Ask label: an agent proposed a pull request")): \(r.title)"))
        .alert(Text("Decline the proposed pull request?", comment: "Alert: decline an agent's proposal"), isPresented: $declining) {
            TextField(String(localized: "Reason for the agent (optional)", comment: "Alert field: why the proposal is declined"), text: $reason)
            Button(role: .destructive) {
                let why = reason
                reason = ""
                Task { await model.declineProposal(entry, reason: why) }
            } label: { Text("Decline", comment: "Row quick action: drop an agent's pull request proposal") }
            Button(role: .cancel) { reason = "" } label: { Text("Cancel", comment: "Alert button") }
        } message: {
            Text(entry.ended
                ? String(localized: "The agent's run has ended, so a reason cannot reach it.", comment: "Alert: decline a proposal of an ended session")
                : String(localized: "A reason goes to the agent once its turn ends.", comment: "Alert: decline a proposal"))
        }
    }

    /// Decline… · Open Pull Request · Send to Agent (while the rejection has
    /// not gone to the agent); the one that leads is the primary.
    private func actions(_ buttons: ProposalActions.State) -> [CardAction] {
        var actions = [
            CardAction(title: LocalizedStringResource("Decline…", comment: "Ask card: drop an agent's pull request proposal"),
                       identifier: "proposal.decline", disabled: !buttons.canDecline) { declining = true },
            CardAction(title: Self.openTitle(buttons),
                       role: buttons.primary == .open ? .primary : .normal, identifier: "proposal.open", disabled: !buttons.canOpen) { Task { await model.openProposal(entry) } },
        ]
        if buttons.offersSendBack {
            actions.append(CardAction(title: LocalizedStringResource("Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again"),
                                      role: .primary, identifier: "proposal.sendBack", disabled: !buttons.canSendBack) { Task { await model.sendBackProposal(entry) } })
        }
        return actions
    }

    /// Why opening failed: a red dot and the daemon's words in `ink`, then
    /// one dim line, the remedy until the agent was told, then when.
    private func rejection(_ phase: ProposalActions.Phase) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Dot(color: Palette.red)
                Text(verbatim: entry.rejectionReason).foregroundStyle(Palette.ink).textSelection(.enabled)
                    .accessibilityIdentifier("proposal.rejection")
            }
            Text(verbatim: Self.remedy(phase, sentBackAt: entry.review?.sentBackAt ?? 0)).foregroundStyle(Palette.dim)
                .padding(.leading, Layout.smallDot + Space.s2)
                .accessibilityIdentifier("proposal.remedy")
        }
    }

    /// The dim line under the reason.
    static func remedy(_ phase: ProposalActions.Phase, sentBackAt: Int, now: Date = AppClock.now) -> String {
        if phase == .sentBack {
            let ago = String(localized: "\(age(since: sentBackAt * 1000, now: now)) ago", comment: "Ask card: since when")
            return String(localized: "sent to the agent \(ago) – it proposes again when it is done", comment: "Proposal card after Send to Agent: how long ago; the card stays until the agent proposes again")
        }
        return String(localized: "Send to Agent has it pull and propose again – nothing is forced", comment: "Proposal card, push rejected: what Send to Agent does")
    }

    /// The Description disclosure: a chevron and the word in `dim`; open,
    /// the whole body in the monospace block, scrolling past a dozen lines.
    private func description(_ body: String) -> some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            Button { withAnimation(.snappy(duration: 0.15)) { described.toggle() } } label: {
                HStack(spacing: Space.s2) {
                    Image(systemName: described ? "chevron.down" : "chevron.right")
                        .font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim).frame(width: 12)
                    Text("Description", comment: "Proposed pull request: the disclosure that opens the whole body").foregroundStyle(Palette.dim)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(described ? Text("expanded", comment: "Plan list: VoiceOver") : Text("collapsed", comment: "Plan list: VoiceOver"))
            .accessibilityIdentifier("proposal.description")
            if described {
                ScrollView {
                    Text(verbatim: body)
                        .font(.style(.code))
                        .lineSpacing(TypeStyle.code.lineSpacing)
                        .foregroundStyle(Palette.ink)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.vertical, Space.s2)
                        .padding(.horizontal, 10)
                }
                .frame(maxHeight: CGFloat(Self.descriptionLines) * TypeStyle.code.lineHeight + 2 * Space.s2)
                .fixedSize(horizontal: false, vertical: true)
                .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                .accessibilityIdentifier("proposal.body")
            }
        }
    }

    /// The body's first non-empty line; nil for none.
    static func firstLine(_ body: String) -> String? {
        body.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.first { !$0.isEmpty }
    }
}

extension InboxEntry {
    /// The proposal's open failed because origin refused the push (the
    /// daemon stores it on the entry): the card shows the reason and offers
    /// Send to Agent. Other failures (no token, no network) stay in the
    /// result line, as the person fixes those, not the agent.
    var hasProposalFailure: Bool { isProposal && lastErrorMessage?.id == "push_rejected" }

    /// Waiting as proposed, rejected by origin, or sent back to the agent.
    var proposalPhase: ProposalActions.Phase {
        .of(rejected: hasProposalFailure, sentBackAt: review?.sentBackAt ?? 0)
    }

    /// The daemon's words for the rejection, in the app's language.
    var rejectionReason: String { said(lastErrorMessage, else: lastError) }
}
