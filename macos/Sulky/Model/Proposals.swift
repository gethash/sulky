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

    /// Open: `workspace.pr` without a title, so the daemon takes the
    /// proposal's title, body and draft flag, pushes, opens the pull
    /// request and drops the proposal.
    @discardableResult
    func openProposal(_ e: InboxEntry) async -> Bool {
        markAnswered(e.workspace)
        do {
            let r = try await client.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: e.workspace))
            show(ok: true, PushSheet.headline(r, ref: e.workspace))
            await refreshInbox()
            return true
        } catch {
            show(ok: false, PushSheet.reason(SulkyError(error)))
            await refreshInbox()
            return false
        }
    }

    /// Decline: drops the proposal; a reason reaches the agent after its
    /// turn (the daemon refuses one when the session has ended).
    @discardableResult
    func declineProposal(_ e: InboxEntry, reason: String = "") async -> Bool {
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

/// The card above the composer while an agent's proposal waits: the
/// title, the body's first lines, Decline… and Open Pull Request.
struct ProposalCard: View {
    @Environment(AppModel.self) private var model
    let entry: InboxEntry
    @State private var declining = false
    @State private var reason = ""

    var body: some View {
        let r = entry.review ?? InboxReview()
        let body = r.body.trimmingCharacters(in: .whitespacesAndNewlines)
        AskCard(state: entry.state, label: LocalizedStringResource("Pull request proposed", comment: "Ask label: an agent proposed a pull request"),
                meta: [r.draft ? String(localized: "draft", comment: "Ask card: the proposed pull request is a draft") : "",
                       String(localized: "\(age(since: entry.since)) ago", comment: "Ask card: since when")].filter { !$0.isEmpty },
                text: r.title,
                code: body.isEmpty ? nil : Self.excerpt(body),
                actions: [
                    CardAction(title: LocalizedStringResource("Decline…", comment: "Ask card: drop an agent's pull request proposal"),
                               identifier: "proposal.decline") { declining = true },
                    CardAction(title: LocalizedStringResource("Open Pull Request", comment: "Peek: a pull request ready to merge"),
                               role: .primary, identifier: "proposal.open") { Task { await model.openProposal(entry) } },
                ], showKeys: false)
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

    /// The body's first lines: the card stays small, the whole text is in
    /// the pull request.
    static func excerpt(_ body: String, lines: Int = 4) -> String {
        let all = body.components(separatedBy: "\n")
        return all.count > lines ? all.prefix(lines).joined(separator: "\n") + "\n…" : body
    }
}
