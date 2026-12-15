import Foundation

/// One tool call's output as its block in the transcript shows it
/// (Transcript README, “Tool output, per call”): the last `tail` lines
/// until the person asks for all of them, how many kept lines stand above
/// the shown ones, and how many the daemon cut before it kept any (it keeps
/// the last 200 lines / 16 KB, `Entry.output_cut`). The last lines, because
/// a command's verdict (a test summary, an exit message) is at its end.
public struct ToolOutputSlice: Equatable, Sendable {
    /// The lines a closed-up block shows.
    public static let tail = 10

    /// The lines shown, oldest first.
    public var lines: [String]
    /// Every line the daemon kept.
    public var total: Int
    /// Kept lines above the shown ones: “Show all n lines” opens them.
    public var hidden: Int
    /// Lines the daemon cut before the kept ones: “… n lines cut”.
    public var cut: Int

    /// `all`: every kept line, as after Show all.
    public init(_ output: String, cut: Int = 0, all: Bool = false, tail: Int = Self.tail) {
        let kept = Self.lines(output)
        let shown = all ? kept[...] : kept.suffix(max(0, tail))
        lines = Array(shown)
        total = kept.count
        hidden = kept.count - shown.count
        self.cut = max(0, cut)
    }

    /// The shown lines as one text, for the block's selectable text.
    public var text: String { lines.joined(separator: "\n") }

    /// The block has a line on top: something is hidden or was cut.
    public var hasHead: Bool { hidden > 0 || cut > 0 }

    /// Nothing to show: the call put out no text.
    public var isEmpty: Bool { total == 0 }

    /// The output's lines: a CR before a line break goes, trailing blank
    /// lines go (a command's final newline is no line of its own).
    public static func lines(_ output: String) -> [String] {
        guard !output.isEmpty else { return [] }
        // Foundation's split, not Character's: "\r\n" is one Character.
        var out = output.components(separatedBy: "\n").map { line -> String in
            line.utf16.last == 13 ? String(line.utf16.dropLast()) ?? line : line
        }
        while let last = out.last, last.trimmingCharacters(in: .whitespaces).isEmpty { out.removeLast() }
        return out
    }
}

/// A thought's text as the transcript shows it: without the blank lines a
/// harness starts or ends it with (Codex sends a thought's first chunk as
/// "\n\n"); a thought of only whitespace has no node.
public enum ThoughtText {
    public static func trimmed(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
