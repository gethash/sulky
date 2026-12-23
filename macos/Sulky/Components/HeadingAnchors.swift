import AppKit
import SwiftUI

/// Where a message's headings stand. A message's prose is one text view
/// (`ProseText`), so its headings have no views of their own to scroll to;
/// each text view tells this registry which of the message's top-level
/// headings it holds, and the outline asks where one stands once its message
/// is laid out. The outline counts headings as the daemon does: every
/// top-level heading of the message, any level, from 0.
@MainActor final class HeadingAnchors {
    private struct Spot {
        weak var view: ProseTextView?
        var scope: Int
        var base: Int
    }

    private var spots: [ObjectIdentifier: Spot] = [:]

    /// The text view holds the top-level headings `base`, `base + 1`, … of
    /// the message `scope` (its entry's seq; 0 for a document of one message).
    func register(_ view: ProseTextView, scope: Int, base: Int) {
        spots[ObjectIdentifier(view)] = Spot(view: view, scope: scope, base: base)
        view.headingAnchors = self
    }

    func unregister(_ view: ProseTextView) {
        spots[ObjectIdentifier(view)] = nil
        if view.headingAnchors === self { view.headingAnchors = nil }
    }

    /// How far below the scroll view's top edge heading `index` of message
    /// `scope` begins; nil while that part of the message is not laid out.
    func top(scope: Int, index: Int) -> CGFloat? {
        for (id, spot) in spots {
            guard let view = spot.view else {
                spots[id] = nil
                continue
            }
            guard spot.scope == scope, index >= spot.base, let top = view.headingTop(ordinal: index - spot.base) else { continue }
            return top
        }
        return nil
    }
}

extension EnvironmentValues {
    /// Where the headings of the messages below stand, for the outline's
    /// jumps; nil where nothing jumps to a heading.
    @Entry var headingAnchors: HeadingAnchors? = nil
}

extension NSAttributedString.Key {
    /// The place of a top-level heading's paragraph among the headings of
    /// its text view (`Int`, from 0).
    nonisolated static let proseHeading = NSAttributedString.Key("io.sulky.proseHeading")
}

extension ProseTextView {
    /// The top of the `ordinal`-th top-level heading of this text, measured
    /// from the top edge of the enclosing scroll view; nil when there is none
    /// or no scroll view (not laid out yet).
    func headingTop(ordinal: Int) -> CGFloat? {
        guard let storage = textStorage, storage.length > 0, let lm = layoutManager, let container = textContainer,
              window != nil, let scroll = enclosingScrollView else { return nil }
        var found: NSRange?
        storage.enumerateAttribute(.proseHeading, in: NSRange(location: 0, length: storage.length)) { value, range, stop in
            if (value as? Int) == ordinal {
                found = range
                stop.pointee = true
            }
        }
        guard let range = found else { return nil }
        lm.ensureLayout(for: container)
        let glyphs = lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        guard glyphs.location != NSNotFound, glyphs.location < lm.numberOfGlyphs else { return nil }
        let line = lm.lineFragmentRect(forGlyphAt: glyphs.location, effectiveRange: nil)
        let inWindow = convert(NSRect(x: 0, y: textContainerOrigin.y + line.minY, width: 1, height: 1), to: nil)
        let scrollTop = scroll.convert(scroll.bounds, to: nil).maxY
        return scrollTop - inWindow.maxY
    }
}
