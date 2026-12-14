import SulkyKit
import SwiftUI

/// Counts in the foundation's order (what waits first), formatted per
/// locale with plural variations: “1 approval · 1 waiting · 3 running”.
enum Counts {
    static let order = [
        SessionState.setupFailed, SessionState.needsApproval, SessionState.error, SessionState.rateLimited,
        SessionState.stalled, SessionState.awaitingInput, SessionState.running, SessionState.starting,
        SessionState.external, SessionState.stopped,
    ]
}

/// How a harness is named in the interface.
func harnessName(_ name: String) -> String {
    switch name {
    case "claude": "Claude Code"
    case "opencode": "OpenCode"
    case "codex": "Codex"
    case "antigravity": "Antigravity CLI"
    default: name
    }
}

/// A version worth showing: “2.1.240”, not an npm package spec.
func plainVersion(_ v: String) -> String? {
    guard let first = v.first, first.isNumber else { return nil }
    return v
}

extension Session {
    var billedPerKey: Bool { authMode == "api_key" }
    var modelLabel: String { modelName.isEmpty ? model : modelName }
}

/// “Claude Code · subscription”, “OpenCode · API key”.
func account(_ harness: String, _ auth: String) -> String {
    harnessName(harness) + " · " + authWord(auth)
}

/// A billing mode in words, never the API's value (“Abo” in German).
func authWord(_ auth: String) -> String {
    switch auth {
    case "subscription": String(localized: "subscription", comment: "Usage: billing mode")
    case "api_key": String(localized: "API key", comment: "Usage: billing mode")
    case "provider": String(localized: "provider", comment: "Usage: billing mode (a cloud provider's account)")
    default: auth
    }
}

func money(_ value: Double, _ currency: String) -> String {
    value.formatted(.currency(code: currency.isEmpty ? "USD" : currency))
}

/// Text with `code` spans in SF Mono, for sentences that name a key or a
/// command.
func codeRuns(_ s: String, color: Color = Palette.ink) -> Text {
    var runs = TextRuns()
    for (i, part) in s.split(separator: "`", omittingEmptySubsequences: false).enumerated() {
        runs = runs.adding(String(part), color, font: i % 2 == 1 ? .style(.code) : nil)
    }
    return runs.text
}

/// Seconds of a Go duration as the daemon writes them ("10m0s", "30s",
/// "1h"); nil when it is not one.
func goDurationSeconds(_ s: String) -> Int? {
    var total = 0.0
    var number = ""
    var seen = false
    let units: [String: Double] = ["h": 3600, "m": 60, "s": 1, "ms": 0.001]
    var i = s.startIndex
    while i < s.endIndex {
        let c = s[i]
        if c.isNumber || c == "." {
            number.append(c)
            i = s.index(after: i)
            continue
        }
        var unit = String(c)
        let next = s.index(after: i)
        if c == "m", next < s.endIndex, s[next] == "s" { unit = "ms" }
        guard let f = units[unit], let n = Double(number) else { return nil }
        total += n * f
        number = ""
        seen = true
        i = s.index(i, offsetBy: unit.count)
    }
    guard number.isEmpty, seen || s == "0" else { return nil }
    return Int(total.rounded())
}

/// A pull request's state in words (the forge's open, draft, merged, closed).
func prStateWord(_ state: String) -> String {
    switch state {
    case "open": String(localized: "open", comment: "A pull request's state")
    case "draft": String(localized: "draft", comment: "A pull request's state")
    case "merged": String(localized: "merged", comment: "A pull request's state")
    case "closed": String(localized: "closed", comment: "A pull request's state")
    default: state
    }
}

/// The workspace part of a ref (“shop/checkout-v2” → “checkout-v2”).
func shortName(_ ref: String) -> String {
    ref.split(separator: "/", maxSplits: 1).last.map(String.init) ?? ref
}
