import SulkyKit
import SwiftUI

/// The offer to turn an approval you keep giving into a rule (SuggestedRule
/// README): the approval card's shape with a `line-strong` edge – nothing
/// blocks –, what you did and the proposed rule, the `policy.test` preview
/// in `dim`, then Edit Pattern…, Not Now, Create Rule.
struct SuggestedRuleCard: View {
    let offer: RuleOffer
    var showKeys = true
    var create: () -> Void = {}
    var notNow: () -> Void = {}
    var edit: () -> Void = {}
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Make it a rule?", comment: "Suggested rule").fontWeight(.medium).foregroundStyle(Palette.ink)
            sentence.foregroundStyle(Palette.ink).frame(maxWidth: .infinity, alignment: .leading)
            if let p = preview { Text(verbatim: p).foregroundStyle(Palette.dim).frame(maxWidth: .infinity, alignment: .leading) }
            CardActions(actions: [
                CardAction(title: LocalizedStringResource("Edit Pattern…", comment: "Suggested rule"), role: .plain, perform: edit),
                CardAction(title: LocalizedStringResource("Not Now", comment: "Suggested rule"), key: "esc", perform: notNow),
                CardAction(title: LocalizedStringResource("Create Rule", comment: "Suggested rule"), key: "⌘↩", role: .primary, perform: create),
            ], showKeys: true)
        }
        .font(.style(.body))
        .padding(.vertical, 14)
        .padding(.horizontal, Space.s4)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.lineStrong, lineWidth: 1))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(.escape) { notNow(); return .handled }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: [String(localized: "Make it a rule?", comment: "Suggested rule"), spoken, preview ?? ""]
            .filter { !$0.isEmpty }.joined(separator: " ")))
    }

    /// The shown command: its first words and “…” where the rule widens it.
    private var asked: String {
        offer.guarded || offer.shown == offer.command ? offer.command : String(offer.shown.dropLast(2)) + " …"
    }

    private var sentence: Text {
        let code = { (s: String) in Text(verbatim: s).font(.style(.code)) }
        let did = Text("You allowed \(code(asked)) in \(offer.project) \(offer.count) times today.", comment: "Suggested rule: what you did")
        // A tool rule names one tool, however the project asks.
        if offer.guarded, offer.tool.isEmpty {
            return Text("\(did) Allow exactly \(code(offer.shown)) in \(offer.project) from now on? It asks for every tool call, so the rule names the whole command.",
                        comment: "Suggested rule in a project with approvals = ask")
        }
        return Text("\(did) Allow \(code(offer.shown)) in \(offer.project) from now on?", comment: "Suggested rule: the offer")
    }

    /// VoiceOver: “Allow npm test star in shop from now on?”
    private var spoken: String {
        let shown = offer.shown.replacingOccurrences(of: "*", with: String(localized: "star", comment: "VoiceOver: the * of a rule pattern"))
        return String(localized: "Allow \(shown) in \(offer.project) from now on?", comment: "Suggested rule for VoiceOver")
    }

    /// “Checked against your last 20 decisions: it would have answered 14
    /// the same way and none differently.”
    private var preview: String? {
        guard let p = offer.preview else { return nil }
        let times = p.different.prefix(3).map { clockTime(unixSeconds: $0 / 1000) }.formatted(.list(type: .and))
        if p.different.isEmpty {
            return String(localized: "Checked against your last \(p.checked) decisions: it would have answered \(p.same) the same way and none differently.",
                          comment: "Suggested rule preview")
        }
        return String(localized: "Checked against your last \(p.checked) decisions: it would have answered \(p.same) the same way and \(p.different.count) differently (\(times)).",
                      comment: "Suggested rule preview with decisions it would have changed")
    }
}
