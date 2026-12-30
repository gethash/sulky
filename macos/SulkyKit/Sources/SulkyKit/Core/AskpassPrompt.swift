import Foundation

/// What one of ssh's askpass prompts asks, as `sulky ssh-askpass` hands it
/// to the app on the app's own ssh connection to a remote daemon.
///
/// The connection runs with password and keyboard-interactive login off, so
/// the only question the app may ever answer yes is an unknown host key the
/// person accepted. Every other prompt is shown or declined: the helper
/// prints nothing but "yes" anyway, and never a secret. A prompt is a host
/// key question only when all of OpenSSH's markers are there; a yes/no
/// question without them (a CheckHostIP mismatch) is `otherConfirm`, which
/// the app answers no.
public enum AskpassPrompt: Equatable, Sendable {
    /// "The authenticity of host … can't be established": a key not in
    /// known_hosts. `otherTypesKnown` when the host is known by a key of
    /// another type.
    case newHostKey(host: String, keyType: String, fingerprint: String, otherTypesKnown: Bool, text: String)
    /// A FIDO key waits for a touch (ssh's hint "none"); nothing to answer.
    case presence(text: String)
    case passphrase(text: String)
    case pin(text: String)
    case password(text: String)
    /// A yes/no question that is not a new host key.
    case otherConfirm(text: String)
    case unknown(text: String)

    /// Sorts a prompt; `hint` is ssh's `SSH_ASKPASS_PROMPT`.
    public static func classify(prompt: String, hint: String?) -> AskpassPrompt {
        if hint == "none" {
            return .presence(text: prompt)
        }
        if let key = newHostKey(prompt) {
            return key
        }
        if prompt.contains("(yes/no") {
            return .otherConfirm(text: prompt)
        }
        if prompt.contains("Enter passphrase for") {
            return .passphrase(text: prompt)
        }
        if prompt.contains("Enter PIN for") {
            return .pin(text: prompt)
        }
        if prompt.range(of: "password:", options: .caseInsensitive) != nil {
            return .password(text: prompt)
        }
        return .unknown(text: prompt)
    }

    /// True only for a new host key: the one prompt the app may answer yes.
    public var mayAnswerYes: Bool {
        if case .newHostKey = self { return true }
        return false
    }

    /// The prompt as ssh wrote it.
    public var text: String {
        switch self {
        case let .newHostKey(_, _, _, _, text), let .presence(text), let .passphrase(text),
             let .pin(text), let .password(text), let .otherConfirm(text), let .unknown(text):
            text
        }
    }

    /// The host key question, or nil unless every marker is there: "can't
    /// be established", the host, the key's type and SHA256 fingerprint, and
    /// the "(yes/no/[fingerprint])" question.
    private static func newHostKey(_ prompt: String) -> AskpassPrompt? {
        guard prompt.contains("can't be established"),
              prompt.contains("(yes/no/[fingerprint])"),
              let host = prompt.firstMatch(of: #/authenticity of host '([^']+)'/#)?.1,
              let key = prompt.firstMatch(of: #/(\S+) key fingerprint is:? (SHA256:[A-Za-z0-9+\/]+=*)/#)
        else { return nil }
        // The fingerprint's character class leaves the sentence's period out.
        return .newHostKey(
            host: String(host),
            keyType: String(key.1),
            fingerprint: String(key.2),
            otherTypesKnown: prompt.contains("but keys of different type are already known"),
            text: prompt
        )
    }
}
