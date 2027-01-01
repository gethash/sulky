import SulkyKit
import SwiftUI

/// A session state as the app shows it: a 7 pt dot in the state's hue (a
/// hollow ring for starting and stopped), the foundation's word in `ink`, and
/// the ask label that leads a row's second line. The symbol is only for menus
/// and the session header's menu (Glyphs and SF Symbols). Unknown values show
/// as they come, so a newer daemon never breaks the view.
struct StateStyle {
    let word: LocalizedStringResource
    let color: Color
    /// Starting and stopped: a hollow ring instead of a filled dot.
    let hollow: Bool
    /// The ask label in rows (“Approve · run npm test”); nil for the states
    /// that show one line (running, starting, handed off, stopped).
    let ask: LocalizedStringResource?
    let symbol: String

    init(_ state: String) {
        switch state {
        case SessionState.needsApproval:
            self.init(LocalizedStringResource("approval", comment: "State word: an approval waits"), Palette.stateApproval,
                      ask: LocalizedStringResource("Approve", comment: "Ask label: an approval waits"), "hand.raised.fill")
        case SessionState.error:
            self.init(LocalizedStringResource("error", comment: "State word"), Palette.stateError,
                      ask: LocalizedStringResource("Error", comment: "Ask label"), "exclamationmark.circle.fill")
        case SessionState.setupFailed:
            self.init(LocalizedStringResource("setup failed", comment: "State word"), Palette.stateSetupFailed,
                      ask: LocalizedStringResource("Setup failed", comment: "Ask label"), "wrench.and.screwdriver")
        case SessionState.rateLimited:
            self.init(LocalizedStringResource("rate limit", comment: "State word"), Palette.stateRateLimit,
                      ask: LocalizedStringResource("Rate limit", comment: "Ask label"), "hourglass")
        case SessionState.stalled:
            self.init(LocalizedStringResource("stalled", comment: "State word"), Palette.stateStalled,
                      ask: LocalizedStringResource("Stalled", comment: "Ask label"), "clock.badge.exclamationmark")
        case SessionState.awaitingInput:
            self.init(LocalizedStringResource("waiting", comment: "State word: the agent waits for your answer"), Palette.stateWaiting,
                      ask: LocalizedStringResource("Question", comment: "Ask label: the agent asks you something"), "bubble.left")
        case SessionState.running:
            self.init(LocalizedStringResource("running", comment: "State word"), Palette.stateRunning, ask: nil, "play.circle")
        case SessionState.starting:
            self.init(LocalizedStringResource("starting", comment: "State word"), Palette.stateStarting, hollow: true, ask: nil, "circle.dashed")
        case SessionState.external:
            self.init(LocalizedStringResource("handed off", comment: "State word: the session runs in your terminal"), Palette.stateHandedOff,
                      ask: nil, "arrow.up.forward.app")
        case SessionState.stopped:
            // Display the API's stopped state as idle:
            // no agent runs, and the next prompt starts one. API: stopped.
            self.init(LocalizedStringResource("idle", comment: "State word: a workspace without a running agent (API stopped)"), Palette.stateStopped, hollow: true, ask: nil, "stop.circle")
        default:
            self.init(LocalizedStringResource(stringLiteral: state), Palette.gray, hollow: true, ask: nil, "circle")
        }
    }

    private init(_ word: LocalizedStringResource, _ color: Color, hollow: Bool = false, ask: LocalizedStringResource?, _ symbol: String) {
        self.word = word
        self.color = color
        self.hollow = hollow
        self.ask = ask
        self.symbol = symbol
    }

    /// The ask label of an approval: Approve plan for Claude's plan exit.
    static func askLabel(state: String, toolKind: String = "", question: Question? = nil) -> LocalizedStringResource? {
        if state == SessionState.needsApproval, toolKind == "switch_mode" {
            return LocalizedStringResource("Approve plan", comment: "Ask label: the agent asks to leave plan mode")
        }
        // “Question” is the cyan waiting state's word (board 318); a
        // confirmation and a page to open have words of their own (board 319).
        if state == SessionState.needsApproval, toolKind == "question" {
            if let question { return QuestionAsker(question).label }
            return LocalizedStringResource("Choose", comment: "Ask label: the agent asks a question with choices")
        }
        return StateStyle(state).ask
    }

    /// “Turn ended”: the ask label of a finished turn under Review.
    static let turnEnded = LocalizedStringResource("Turn ended", comment: "Ask label: a turn finished and waits for review")

    /// States that wait for the person (the inbox's states).
    static func waits(_ state: String) -> Bool {
        [SessionState.needsApproval, SessionState.error, SessionState.setupFailed, SessionState.rateLimited,
         SessionState.stalled, SessionState.awaitingInput].contains(state)
    }
}

/// The SF Symbol of a tool call by its ACP kind.
func toolSymbol(_ kind: String) -> String {
    switch kind {
    case "read": "book"
    case "edit": "pencil"
    case "delete": "trash"
    case "move": "arrow.right.doc.on.clipboard"
    case "search": "magnifyingglass"
    case "execute": "terminal"
    case "think": "brain"
    case "fetch": "globe"
    case "switch_mode": "arrow.triangle.swap"
    case "question": "list.bullet.circle"
    case "policy": "checkmark.circle"
    default: "gearshape"
    }
}

/// Summaries start with a TUI glyph (⏸, ⚙, ✓, !); the app writes the ask
/// label instead, so the glyph goes.
func stripGlyph(_ s: String) -> String {
    let glyphs: Set<Character> = ["⏸", "⚙", "✓", "!", "»", "→", "●", "⚠"]
    guard let first = s.first, glyphs.contains(first) else { return s }
    return String(s.dropFirst()).trimmingCharacters(in: .whitespaces)
}

/// The app's clock. The gallery fixes it so ages and reset times match the
/// boards; everywhere else it is the real time.
enum AppClock {
    nonisolated(unsafe) static var fixed: Date?
    static var now: Date { fixed ?? Date() }
}

/// Compact age per locale: 40s, 12m, 2h, 3d.
func age(since millis: Int, now: Date = AppClock.now) -> String {
    guard millis > 0 else { return "" }
    let seconds = max(0, Int(now.timeIntervalSince1970) - millis / 1000)
    return compactDuration(seconds)
}

/// An age as VoiceOver should say it: “6 minutes”, not “6m”.
func spokenAge(since millis: Int, now: Date = AppClock.now) -> String {
    guard millis > 0 else { return "" }
    let seconds = max(0, Int(now.timeIntervalSince1970) - millis / 1000)
    return Duration.seconds(seconds).formatted(.units(allowed: [.days, .hours, .minutes, .seconds], width: .wide, maximumUnitCount: 1))
}

/// Seconds as a compact duration with one unit: 40s, 12m, 2h, 3d; German
/// “40 s”, “12 min”, “2 h” (Localization: narrow units, a narrow no-break
/// space where the language sets one, which the narrow style leaves out).
func compactDuration(_ seconds: Int) -> String {
    narrowDuration(seconds, units: [.days, .hours, .minutes, .seconds], maximumUnitCount: 1)
}

/// The narrow duration behind `compactDuration` and the two-unit durations
/// (timeline, strip, sidebar foot): which units may show and how many vary,
/// the narrow width and the German narrow no-break space do not.
func narrowDuration(_ seconds: Int, units: Set<Duration.UnitsFormatStyle.Unit>, maximumUnitCount: Int) -> String {
    let s = Duration.seconds(max(0, seconds)).formatted(
        .units(allowed: units, width: .narrow, maximumUnitCount: maximumUnitCount))
    guard Locale.current.language.languageCode == .german else { return s }
    return s.replacingOccurrences(of: #"(\d)(\p{L})"#, with: "$1\u{202F}$2", options: .regularExpression)
}

/// A unix-seconds time as a local clock time (14:20 / 2:20 PM).
func clockTime(unixSeconds: Int) -> String {
    Date(timeIntervalSince1970: TimeInterval(unixSeconds)).formatted(date: .omitted, time: .shortened)
}
