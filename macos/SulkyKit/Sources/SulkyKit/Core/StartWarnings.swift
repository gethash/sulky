import Foundation

/// The warnings a run began with (the agent's default model is not
/// available to this account, an instruction file was too long) and where
/// they show. A shim that writes `start_warnings` puts them into the
/// transcript as a `system` entry at the run's start, one warning per
/// line, flagged `warning`; `Session.warnings` holds the same text. A shim
/// below protocol 3 writes no such entry: only then does the result slot
/// still carry the warning.
public enum StartWarnings {
    /// The warnings an entry is: its lines, when it is a `system` entry the
    /// daemon flagged `warning`; for an older daemon, when every line is one
    /// of `known`. Empty for every other entry.
    public static func lines(of entry: Entry, known: [String]) -> [String] {
        guard entry.kind == "system" else { return [] }
        let lines = entry.text.split(whereSeparator: \.isNewline).map { String($0).trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        if entry.warning { return lines }
        guard !known.isEmpty, !lines.isEmpty, lines.allSatisfy(known.contains) else { return [] }
        return lines
    }

    /// The warnings of `known` that no entry carries (a flagged one carries
    /// its lines): what the result slot shows. While older entries are not loaded (`complete` false) the one
    /// at the run's start may be among them, so nothing is claimed
    /// missing.
    public static func uncarried(known: [String], entries: [Entry], complete: Bool) -> [String] {
        guard complete else { return [] }
        let carried = Set(entries.flatMap { lines(of: $0, known: known) })
        return known.filter { !carried.contains($0) }
    }
}
