import SulkyKit
import SwiftUI

/// A part of a card's accessory line, joined with “ · ”: words in `dim`,
/// money in `money`, “approvals off” in `ink`, git counts in `add`/`del`.
enum Accessory: Hashable {
    case text(String)
    case ink(String)
    case money(String)
    /// “↑3 · +36 −7”.
    case git(ahead: Int, added: Int, deleted: Int)

    static func add(_ a: Accessory, to runs: inout TextRuns) {
        switch a {
        case .text(let s): runs.add(s, Palette.dim)
        case .ink(let s): runs.add(s, Palette.ink)
        case .money(let s): runs.add(s, Palette.money)
        case .git(let ahead, let added, let deleted):
            var first = true
            if ahead > 0 { runs.add("↑\(ahead)", Palette.dim); first = false }
            if added > 0 || deleted > 0 {
                if !first { runs.add(" · ", Palette.dim) }
                if added > 0 { runs.add("+\(added)", Palette.add) }
                if added > 0, deleted > 0 { runs.add(" ", Palette.dim) }
                if deleted > 0 { runs.add("−\(deleted)", Palette.del) }
            }
        }
    }
}

/// A workspace as a Board card: the dot, its name, the age; the ask; one
/// line of accessories; context at the foot from 60 %. Without a session
/// the card is a dashed outline and the name is `dim`.
struct WorkspaceRow: View {
    let name: String
    let state: String?
    var age: String = ""
    var askLabel: LocalizedStringResource? = nil
    var ask: AskDetail? = nil
    var accessories: [Accessory] = []
    var context: ContextFill? = nil
    var selected = false
    /// No session: dashed outline, hollow dot.
    var idle = false
    /// An open approval expanded in place (Space): the command and buttons.
    var approval: Approval? = nil
    var decide: (String) -> Void = { _ in }
    /// Under the accessories: a Board card's quick reply (CardReply).
    var footer: AnyView? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s1) {
            HStack(spacing: Space.s2) {
                if let state { StateDot(state: state) } else { Dot(color: Palette.gray, size: Layout.dot, hollow: true) }
                Text(verbatim: name).foregroundStyle(idle ? Palette.dim : Palette.ink).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                if !age.isEmpty { Text(verbatim: age).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit() }
            }
            if let ask {
                AskLine(label: askLabel, detail: ask)
            }
            if let approval, approval.toolKind != "switch_mode" {
                let kinds = Set(approval.choices.map(\.kind))
                CodeBlock(text: stripGlyph(approval.detail.isEmpty ? approval.title : approval.detail)).padding(.vertical, 2)
                HStack(spacing: 6) {
                    Spacer(minLength: 0)
                    Button { decide(Decision.rejectOnce) } label: { Text("Deny", comment: "Card") }
                    if kinds.isEmpty || kinds.contains(Decision.allowAlways) {
                        Button { decide(Decision.allowAlways) } label: { Text("Always", comment: "Card: always allow") }
                    }
                    Button { decide(Decision.allowOnce) } label: { Text("Allow Once", comment: "Card") }.buttonStyle(.borderedProminent)
                }
                .controlSize(.small)
            }
            if !accessories.isEmpty {
                accessoryLine.font(.style(.meta)).lineLimit(1).truncationMode(.tail)
            }
            if let footer { footer.padding(.top, 4) }
        }
        .font(.style(.body))
        .padding(.vertical, Space.s3)
        .padding(.horizontal, 14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(idle ? Color.clear : Palette.raised)
        .overlay(alignment: .bottom) {
            // Inside the 2 pt selection edge, so the chosen card keeps it.
            if let context, context.showsInLists, !idle { ContextHairline(fill: context).padding(selected ? 2 : 0) }
        }
        .clipShape(RoundedRectangle(cornerRadius: Radius.card))
        .overlay {
            RoundedRectangle(cornerRadius: Radius.card)
                .strokeBorder(selected ? Palette.accent : Palette.lineStrong,
                              style: StrokeStyle(lineWidth: selected ? 2 : 0.5, dash: idle && !selected ? [3, 2] : []))
        }
        .accessibilityElement(children: .combine)
    }

    private var accessoryLine: Text {
        var runs = TextRuns()
        for (i, a) in accessories.enumerated() {
            if i > 0 { runs.add(" · ", Palette.dim) }
            Accessory.add(a, to: &runs)
        }
        return runs.text
    }
}

/// A Board column's head: the project's name, then its counts in `meta`;
/// “N needs you” is the only part in `signal`.
struct ColumnHead: View {
    let name: String
    var needsYou = 0
    var counts: [String] = []

    var body: some View {
        // One line, as the Board draws it.
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Text(verbatim: name).foregroundStyle(Palette.ink)
            line.font(.style(.meta)).lineLimit(1).truncationMode(.tail)
        }
        .font(.style(.body))
        .accessibilityElement(children: .combine)
    }

    private var line: Text {
        var runs = TextRuns()
        var first = true
        if needsYou > 0 {
            runs.add(String(localized: "\(needsYou) needs you", comment: "Board column head"), Palette.attention)
            first = false
        }
        for c in counts {
            if !first { runs.add(" · ", Palette.dim) }
            runs.add(c, Palette.dim)
            first = false
        }
        return runs.text
    }
}
