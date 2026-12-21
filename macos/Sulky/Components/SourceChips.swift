import AppKit
import SulkyKit
import SwiftUI

/// The sources at the end of an agent's answer (`Sources.split`) as chips
/// with the site's icon instead of inline links (replaces that morning's
/// rows): a dim head "Sources · 4", then one capsule per link, wrapping,
/// every one of them shown.
struct SourceChips: View {
    let sources: [SourceLink]

    var body: some View {
        VStack(alignment: .leading, spacing: SourceChip.gap) {
            Text("Sources · \(sources.count)", comment: "Transcript: the head over the sources an agent cited; the number of them")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .accessibilityAddTraits(.isHeader)
            ChipFlow(spacing: SourceChip.gap, itemWidth: SourceChip.maxWidth) {
                ForEach(Array(sources.enumerated()), id: \.offset) { _, s in
                    SourceChip(source: s)
                }
            }
        }
        .padding(.top, 2)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("transcript.sources")
    }
}

/// Chips left to right, wrapping where the width ends (`Sources.flow`).
/// Each chip is offered at most `itemWidth` and takes what it needs.
/// `SwiftUI.Layout`: the tokens' `Layout` enum shadows the protocol here.
struct ChipFlow: SwiftUI.Layout {
    var spacing: CGFloat
    var itemWidth: CGFloat

    private func sizes(_ subviews: Subviews, width: CGFloat) -> [CGSize] {
        let offer = ProposedViewSize(width: min(itemWidth, width), height: nil)
        return subviews.map { $0.sizeThatFits(offer) }
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        return Sources.flow(sizes(subviews, width: width), width: width, spacing: spacing).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let all = sizes(subviews, width: bounds.width)
        let flow = Sources.flow(all, width: bounds.width, spacing: spacing)
        for (i, v) in subviews.enumerated() {
            let o = flow.origins[i]
            v.place(at: CGPoint(x: bounds.minX + o.x, y: bounds.minY + o.y), proposal: ProposedViewSize(all[i]))
        }
    }
}

/// An agent's message split into its body, as Markdown, and the sources it
/// ends in; nil when it ends in none. Parsed once per text, not in every
/// body pass: most messages leave at their last character (`Sources.split`).
/// `streaming`: the message is still being written (`streamingMessage`),
/// so its sources list is cut from the body before it completes; the
/// sources may then be empty (only the heading has arrived).
enum CitedText {
    struct Parsed {
        let body: [MessageBlock]
        let sources: [SourceLink]
    }

    /// One message's parse: its text and streaming flag say whether the
    /// parse still fits, the parse (nil: the message ends in no sources)
    /// is kept for the next pass.
    private struct Memo {
        var text: String
        var streaming: Bool
        var parsed: Parsed?
    }

    /// By entry seq, as `MarkdownMemo` keys its parses: a message's parse
    /// is replaced when its text grows (streaming) instead of piling up,
    /// and the bound drops one entry at a time.
    private static var memo: [Int: Memo] = [:]
    /// The seqs in insertion order, for the bound's eviction.
    private static var order: [Int] = []
    static let limit = 200

    static func split(_ text: String, streaming: Bool = false, seq: Int) -> Parsed? {
        if let m = memo[seq], m.text == text, m.streaming == streaming { return m.parsed }
        let parsed = Sources.split(text, streaming: streaming).map { Parsed(body: messageBlocks($0.body), sources: $0.sources) }
        if memo[seq] == nil { order.append(seq) }
        memo[seq] = Memo(text: text, streaming: streaming, parsed: parsed)
        // Over the bound: the oldest message's parse goes, one at a time.
        while memo.count > limit, let old = order.first {
            order.removeFirst()
            memo.removeValue(forKey: old)
        }
        return parsed
    }
}

/// One source: a 24 pt capsule on `fill-1` with the site's icon and its
/// domain in `ink`, at most 240 pt wide (the domain gives way in the
/// middle). Hover: `fill-2`, the title and the whole URL as tooltip; a
/// click opens the link, the menu has Open Link and Copy Link. VoiceOver
/// reads a link, "title, domain".
struct SourceChip: View {
    let source: SourceLink
    /// Drawn hovered (the gallery).
    var hovered = false
    @State private var hovering = false

    static let height: CGFloat = 24
    static let maxWidth: CGFloat = 240
    /// Between chips, across and down, and between icon and domain.
    static let gap: CGFloat = 6

    var body: some View {
        Button {
            NSWorkspace.shared.open(source.url)
        } label: {
            HStack(spacing: Self.gap) {
                FaviconTile(host: source.host)
                Text(verbatim: source.displayHost)
                    .font(.system(size: 12)).foregroundStyle(Palette.ink)
                    .lineLimit(1).truncationMode(.middle)
            }
            .padding(.leading, 6)
            .padding(.trailing, 9)
            .frame(height: Self.height)
            .background(hovering || hovered ? Palette.fill2 : Palette.fill1, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(Text(verbatim: "\(source.title)\n\(source.url.absoluteString)"))
        .contextMenu {
            Button(String(localized: "Open Link", comment: "Transcript sources: a source's context menu")) { NSWorkspace.shared.open(source.url) }
            Button(String(localized: "Copy Link", comment: "Transcript sources: a source's context menu")) {
                AppRuntime.pasteboard.clearContents()
                AppRuntime.pasteboard.setString(source.url.absoluteString, forType: .string)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(source.title), \(source.displayHost)"))
        .accessibilityAddTraits(.isLink)
        .accessibilityRemoveTraits(.isButton)
        .accessibilityIdentifier("transcript.source")
    }
}

/// The site's icon at 14 pt; until it loads, or when the site has none, a
/// `fill-2` tile with the domain's first letter in `dim`.
struct FaviconTile: View {
    let host: String
    var store = FaviconStore.shared

    var body: some View {
        Group {
            if let icon = store.icon(for: host) {
                Image(nsImage: icon).resizable().interpolation(.high).aspectRatio(contentMode: .fit)
            } else {
                Text(verbatim: Sources.tileLetter(host: host))
                    .font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
                    .frame(width: 14, height: 14)
                    .background(Palette.fill2)
            }
        }
        .frame(width: 14, height: 14)
        .clipShape(RoundedRectangle(cornerRadius: 3))
        .accessibilityHidden(true)
    }
}
