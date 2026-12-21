import Foundation

/// A tool call's title as its parts: “Edit src/cart/tax.ts +12 −3” →
/// verb, argument, counts. A decision (“Allowed by policy “lint” · npm
/// run lint”) keeps its words; the part after the last “ · ” is the
/// command. The counts come from `ToolCounts` (TurnSummary.swift).
public enum ToolLineParts {
    public static func split(_ s: String) -> (verb: String, arg: String, added: String, deleted: String) {
        if let r = s.range(of: " · ", options: .backwards) {
            return (String(s[..<r.upperBound]).trimmingCharacters(in: .whitespaces), String(s[r.upperBound...]), "", "")
        }
        let counts = ToolCounts.split(s)
        let words = counts.rest.split(separator: " ", omittingEmptySubsequences: false).map(String.init)
        let added = counts.added.map { "+\($0)" } ?? "", deleted = counts.deleted.map { "−\($0)" } ?? ""
        guard let verb = words.first else { return (s, "", added, deleted) }
        return (verb, words.dropFirst().joined(separator: " "), added, deleted)
    }
}