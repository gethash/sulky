import Foundation

/// The short name of a new workspace's branch (the folder's name too):
/// what the person types in New Workspace's Branch field, kept to what the
/// daemon accepts (`^[a-z0-9][a-z0-9._-]{0,62}$`), and which of the
/// field's states that makes.
public enum BranchName {
    /// What the daemon puts before every name.
    public static let prefix = "sulky/"
    public static let maxLength = 63

    /// Typing as you type: lower-case letters; a space or “/” becomes “-”;
    /// anything else outside [a-z0-9._-] is dropped; the name starts with a
    /// letter or digit and has at most 63 characters. Idempotent.
    public static func normalize(_ typed: String) -> String {
        var out = String.UnicodeScalarView()
        for scalar in typed.lowercased().unicodeScalars {
            let c: Unicode.Scalar
            switch scalar {
            case " ", "/": c = "-"
            case ".", "_", "-": c = scalar
            default:
                guard isLetterOrDigit(scalar) else { continue }
                c = scalar
            }
            // The first character is a letter or a digit.
            if out.isEmpty, !isLetterOrDigit(c) { continue }
            out.append(c)
            if out.count == maxLength { break }
        }
        return String(out)
    }

    private static func isLetterOrDigit(_ s: Unicode.Scalar) -> Bool {
        (s.value >= 0x61 && s.value <= 0x7A) || (s.value >= 0x30 && s.value <= 0x39)
    }

    /// The name that goes into the call: the field's text normalized, nil
    /// while it is empty (the prompt names the branch).
    public static func chosen(_ field: String) -> String? {
        let name = normalize(field)
        return name.isEmpty ? nil : name
    }

    /// “round-shipping” for “sulky/round-shipping”; a name without the
    /// prefix stays as it is.
    public static func short(_ branch: String) -> String {
        branch.hasPrefix(prefix) ? String(branch.dropFirst(prefix.count)) : branch
    }

    /// A name an active workspace holds, with the next free one.
    public struct Taken: Equatable, Sendable {
        public var name: String
        public var suggestion: String

        public init(name: String, suggestion: String) {
            self.name = name
            self.suggestion = suggestion
        }
    }

    /// The four states of the Branch field.
    public enum State: Equatable, Sendable {
        /// The prompt names the branch; `derived` is the dry run's short
        /// name (nil before the prompt has a letter).
        case follows(derived: String?)
        /// The person's own name, free.
        case own(name: String)
        /// The person's name, held by an active workspace.
        case taken(Taken)
        /// The person's name, whose branch exists already and is continued.
        case continues(name: String)
    }

    /// The state for the field's text. `taken` counts only for the name it
    /// was found for (the dry run lags the typing); `continuing` says the
    /// dry run reuses the branch of this very name.
    public static func state(field: String, derived: String?, taken: Taken?, continuing: Bool) -> State {
        guard let name = chosen(field) else { return .follows(derived: derived) }
        if let taken, taken.name == name { return .taken(taken) }
        return continuing ? .continues(name: name) : .own(name: name)
    }
}
