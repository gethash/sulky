import CoreGraphics
import Foundation

/// The commit card (CommitCard README): the whole commit beside the files
/// sidebar while the pointer rests on a commit in History or the Timeline.
/// Pure: the app loads the files and lays the card out from these values.
public enum CommitCard {
    /// How long the pointer rests on a commit row before the card opens.
    public static let delay: Duration = .milliseconds(500)
    /// How long the card stays while the pointer crosses from the row to
    /// the card or back.
    public static let grace: Duration = .milliseconds(250)
    /// The card's width; its text sits 16 pt in from both edges.
    public static let width: CGFloat = 340
    /// How far the arrow reaches out of the card's trailing edge.
    public static let tip: CGFloat = 6
    /// The node's distance below the card's top when nothing pushes it.
    public static let nodeFromTop: CGFloat = 28
    /// Lines of body before it ends in “…”.
    public static let bodyLines = 12
    /// Files listed before “and N more files”.
    public static let fileLimit = 8

    /// The body as paragraphs to draw. A blank line ends a paragraph; the
    /// lines git wrapped inside one join with a space, so the text wraps at
    /// the card's width, while a list item or an indented line keeps its
    /// own line.
    public static func paragraphs(_ body: String) -> [String] {
        var out: [String] = []
        var current: String?
        for raw in body.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(raw)
            if line.allSatisfy(\.isWhitespace) {
                if let c = current { out.append(c) }
                current = nil
            } else if let c = current {
                current = keepsBreak(line) ? c + "\n" + line : c + " " + line.trimmingCharacters(in: .whitespaces)
            } else {
                current = line
            }
        }
        if let c = current { out.append(c) }
        return out
    }

    /// A line that starts a list item (“- ”, “* ”, “• ”, “1. ”, “2) ”) or is
    /// indented: its break is part of the text.
    static func keepsBreak(_ line: String) -> Bool {
        guard let first = line.first else { return false }
        if first == " " || first == "\t" { return true }
        for m in ["- ", "* ", "• ", "+ "] where line.hasPrefix(m) { return true }
        let digits = line.prefix { $0.isASCII && $0.isNumber }
        guard !digits.isEmpty, digits.count <= 3 else { return false }
        let rest = line.dropFirst(digits.count)
        return rest.hasPrefix(". ") || rest.hasPrefix(") ")
    }

    /// The card's file block: “3 files changed +48 −7”, up to `fileLimit`
    /// files, and how many more the commit holds.
    public struct Files: Equatable, Sendable {
        public var shown: [FileStat]
        public var more: Int
        public var count: Int
        public var added: Int
        public var deleted: Int
    }

    /// The files in the commit's order, `first` (the Timeline's own file)
    /// moved to the top when the commit holds it.
    public static func files(_ all: [FileStat], first: String? = nil) -> Files {
        var list = all
        if let first, let i = list.firstIndex(where: { $0.path == first }), i > 0 {
            list.insert(list.remove(at: i), at: 0)
        }
        let shown = Array(list.prefix(fileLimit))
        return Files(shown: shown, more: list.count - shown.count, count: list.count,
                     added: all.reduce(0) { $0 + $1.added }, deleted: all.reduce(0) { $0 + $1.deleted })
    }

    /// Where the card goes, in AppKit's screen coordinates (y grows up):
    /// its trailing edge `tip` before the row's leading edge, its arrow on
    /// the node, 28 pt below the card's top, pushed up or down to stay 8 pt
    /// inside `bounds` (the window). `arrow` is the arrow's distance from the
    /// card's top, kept off the rounded corners.
    public static func place(card size: CGSize, rowLeading x: CGFloat, nodeY: CGFloat, in bounds: CGRect) -> (frame: CGRect, arrow: CGFloat) {
        let inset: CGFloat = 8
        var top = nodeY + nodeFromTop
        top = min(top, bounds.maxY - inset)
        top = max(top, bounds.minY + inset + size.height)
        let frame = CGRect(x: x - tip - size.width, y: top - size.height, width: size.width, height: size.height)
        let corner: CGFloat = 16
        let arrow = min(max(top - nodeY, corner), max(corner, size.height - corner))
        return (frame, arrow)
    }
}
