import Foundation

/// A block's place on its turn's spine.
public struct TrailLink: Equatable, Sendable {
    /// The block before it is on the same spine: it stands `above` below
    /// it, not a block's gap.
    public var joined = false
    /// The spine goes on after it: its line reaches the next node's mark,
    /// `below` further down.
    public var goesOn = false
    public var above: CGFloat = 0
    public var below: CGFloat = 0

    public init(joined: Bool = false, goesOn: Bool = false, above: CGFloat = 0, below: CGFloat = 0) {
        self.joined = joined
        self.goesOn = goesOn
        self.above = above
        self.below = below
    }

    public static let none = TrailLink()
}

/// The spine's geometry (StepTrail README): a 1 px `line-strong` hairline
/// at the centre of the 13 pt symbol column, from 2 pt below a node's mark
/// to 2 pt above the next one's. Rows are 18 pt; calls stand `Space.s1`
/// apart, the agent's words and thoughts `Space.s3`; a subagent's calls
/// and the agent's words stand 21 pt in.
public enum StepTrail {
    public static let x: CGFloat = 6.5
    public static let row: CGFloat = 18
    /// The symbol column.
    public static let column: CGFloat = 13
    /// 2 pt below an 11 pt symbol centred in the row.
    public static let below: CGFloat = row / 2 + 5.5 + 2
    /// Between calls (`Space.s1`) and around prose (`Space.s3`).
    public static let tight: CGFloat = 4
    public static let prose: CGFloat = 12
    /// From a node's bottom to 2 pt above the next mark, `gap` on.
    public static func reach(after gap: CGFloat) -> CGFloat { gap + (row / 2 - 5.5) - 2 }
    /// The reach to the next call.
    public static let reach: CGFloat = reach(after: tight)
    /// 13 + `Space.s2` (8): a subagent's calls, tool output, the agent's words.
    public static let indent: CGFloat = 21
    /// The gap between blocks of the transcript's stack.
    public static let blockGap: CGFloat = 14
}
