import Foundation

/// Settings › Notifications with a daemon on another machine (board 804):
/// the server and the generated topic that make up `ntfy_url`, the token's
/// field, and what Send Test answered. Pure: the randomness is given.
public struct NtfySetup: Equatable, Sendable {
    public static let defaultServer = "https://ntfy.sh"

    /// The server as typed.
    public var server: String
    /// The topic: the last path segment of `ntfy_url`; empty before one is
    /// generated.
    public var topic: String

    public init(server: String = NtfySetup.defaultServer, topic: String = "") {
        self.server = server
        self.topic = topic
    }

    /// Reads the daemon's `ntfy_url` (shown without user info and query
    /// values): everything before the last path segment is the server, the
    /// segment the topic. An empty URL is the default server and no topic.
    public init(url: String) {
        let trimmed = url.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, var c = URLComponents(string: trimmed), c.host != nil else {
            self.init()
            return
        }
        var segments = c.path.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        let topic = segments.popLast() ?? ""
        c.path = segments.isEmpty ? "" : "/" + segments.joined(separator: "/")
        c.user = nil
        c.password = nil
        c.query = nil
        c.fragment = nil
        self.init(server: c.string ?? Self.defaultServer, topic: topic)
    }

    /// The server as the URL it is: trimmed, `https://` when no scheme was
    /// typed, no trailing slash. nil for text that is no http(s) server.
    public var serverURL: String? {
        var s = server.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return nil }
        if !s.contains("://") { s = "https://" + s }
        while s.hasSuffix("/") { s.removeLast() }
        guard let c = URLComponents(string: s), c.scheme == "https" || c.scheme == "http",
              let host = c.host, !host.isEmpty,
              c.user == nil, c.query == nil, c.fragment == nil else { return nil }
        return s
    }

    /// `ntfy_url`: the server and the topic; nil until both are right.
    public var url: String? {
        guard !topic.isEmpty, let s = serverURL else { return nil }
        return s + "/" + topic
    }

    /// The server's host name, for the lines that name it (“ntfy.sh”).
    public var host: String {
        serverURL.flatMap { URLComponents(string: $0)?.host } ?? server.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The host whose Notifications tab is the phone's (board 804): the
    /// daemon runs on another machine and has no Notification Center, which
    /// only macOS has. nil for a daemon on this Mac and for another Mac,
    /// which keep the tab as it is.
    public static func phoneHost(remoteHost: String?, os: String?) -> String? {
        guard let remoteHost, !remoteHost.isEmpty, os != "darwin" else { return nil }
        return remoteHost
    }

    /// Whether the server is ntfy.sh, which the field marks as the default.
    public var usesDefaultServer: Bool {
        guard let s = serverURL else { return false }
        return s == Self.defaultServer
    }
}

/// A topic is the only secret a public ntfy server relies on, so it is made
/// to be unguessable: 128 bits of randomness, base32 in lower case, after
/// “sulky-”.
public enum NtfyTopic {
    public static let prefix = "sulky-"
    /// RFC 4648's base32 alphabet in lower case.
    static let alphabet = Array("abcdefghijklmnopqrstuvwxyz234567")

    /// Fills a buffer with random bytes; tests give a fixed one.
    public typealias RandomBytes = @Sendable (Int) -> [UInt8]

    /// The system's random numbers.
    public static let systemRandom: RandomBytes = { count in
        var g = SystemRandomNumberGenerator()
        return (0..<count).map { _ in UInt8.random(in: .min ... .max, using: &g) }
    }

    /// 16 random bytes as 26 base32 characters (the last one carries 3 bits),
    /// after the prefix.
    public static func generate(random: RandomBytes = systemRandom) -> String {
        let bytes = random(16)
        precondition(bytes.count == 16, "128 bits are 16 bytes")
        return prefix + base32(bytes)
    }

    /// RFC 4648 base32 in lower case, without padding.
    public static func base32(_ bytes: [UInt8]) -> String {
        var out = ""
        var buffer = 0
        var bits = 0
        for b in bytes {
            buffer = (buffer << 8) | Int(b)
            bits += 8
            while bits >= 5 {
                out.append(alphabet[(buffer >> (bits - 5)) & 31])
                bits -= 5
            }
            buffer &= (1 << bits) - 1
        }
        if bits > 0 { out.append(alphabet[(buffer << (5 - bits)) & 31]) }
        return out
    }
}

/// The token field of a private server: dots once a token is set (the token
/// never comes back), an empty field means none. Editing it sets a new one;
/// removing needs ↩ on an empty field, so focusing and leaving the field
/// never deletes a token.
public enum NtfyToken {
    /// What a set token shows.
    public static let dots = String(repeating: "•", count: 22)

    public enum Action: Equatable, Sendable {
        case none
        case set(String)
        case remove
    }

    /// What leaving the field (`submitted` false) or ↩ (`submitted` true)
    /// does with `text`, given whether the daemon holds a token.
    public static func commit(text: String, isSet: Bool, submitted: Bool) -> Action {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if t == dots || (t.isEmpty && !isSet) { return .none }
        if t.isEmpty { return submitted ? .remove : .none }
        return .set(t)
    }

    /// The field's text after a commit or a load.
    public static func shown(isSet: Bool) -> String { isSet ? dots : "" }
}

/// What Send Test answered, ready to be put in words by the view (the line
/// beside the button, board 804).
public enum NtfyTestOutcome: Equatable, Sendable {
    /// The topic took it.
    case sent
    /// Nothing was sent: no topic yet.
    case notSet
    /// The server answered with a status; 401 and 403 are a token's matter.
    case answered(status: Int, token: TokenHint)
    /// The daemon could not reach the server.
    case unreachable
    /// Anything else the daemon said.
    case failed(String)

    public enum TokenHint: Equatable, Sendable {
        /// The status has nothing to do with a token.
        case none
        /// 401 or 403 without a token set: add one.
        case add
        /// 401 or 403 with a token set: it is refused.
        case check
    }

    /// The ntfy sender's entry in `notify.test`'s answer. nil when the daemon
    /// answered without one.
    public static func of(_ result: NotifyTestResult, tokenSet: Bool) -> NtfyTestOutcome? {
        result.sent.first { $0.sender == "ntfy" }.map { of($0, tokenSet: tokenSet) }
    }

    public static func of(_ s: NotifySend, tokenSet: Bool) -> NtfyTestOutcome {
        switch s.status {
        case "sent": return .sent
        case "skipped": return .notSet
        default: break
        }
        if let status = httpStatus(s.detail) {
            let auth = status == 401 || status == 403
            return .answered(status: status, token: auth ? (tokenSet ? .check : .add) : .none)
        }
        let d = s.detail.lowercased()
        let unreachable = ["dial tcp", "no such host", "connection refused", "i/o timeout", "context deadline", "network is unreachable",
                           "no route to host", "tls:", "eof", "timeout", "unreachable"]
        if unreachable.contains(where: d.contains) { return .unreachable }
        return .failed(s.detail)
    }

    /// The status in the daemon's “ntfy: HTTP 401”.
    static func httpStatus(_ detail: String) -> Int? {
        guard let r = detail.range(of: "HTTP ") else { return nil }
        let digits = detail[r.upperBound...].prefix { $0.isNumber }
        return Int(digits)
    }
}
