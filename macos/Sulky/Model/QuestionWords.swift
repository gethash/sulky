import SulkyKit
import SwiftUI

/// A question's asker and kind in the app's words (board 319). Who asks and
/// what kind it is come from `QuestionAsker` in SulkyKit; the words are here.
extension QuestionAsker {
    /// Who asks in words, "" for the agent. Claude Code is the only harness
    /// that puts up dialogs of its own; a session whose harness is not known
    /// yet says so.
    func who(harness: String = "") -> String {
        name(harness: harnessName(harness.isEmpty ? "claude" : harness),
             unnamedServer: String(localized: "an MCP server", comment: "Question card, row, transcript: an MCP server whose name sulky does not know; “… asks” follows"))
    }

    /// The card's label, the row's ask label and the transcript's first word.
    var label: LocalizedStringResource {
        switch kind {
        case .choose: LocalizedStringResource("Choose", comment: "Question card label: the agent asks a question with choices")
        case .confirm: LocalizedStringResource("Confirm", comment: "Question card label: an MCP server or the harness asks for a yes")
        case .link: LocalizedStringResource("Open a Page", comment: "Question card label: an MCP server asks you to open a page")
        }
    }

    var labelWords: String { String(localized: label) }

    /// “**linear** asks · MCP server” at the card's trailing end: the name
    /// in medium ink, the rest dim. Nil for the agent's own question.
    func head(harness: String = "") -> TextRuns? {
        guard !isAgent else { return nil }
        var runs = TextRuns()
        let parts = String(localized: "%@ asks", comment: "Question card head: who asks; %@ is an MCP server's name or the harness's").components(separatedBy: "%@")
        runs.add(parts.first ?? "", Palette.dim)
        runs.add(who(harness: harness), Palette.ink, font: .style(.section))
        runs.add(parts.count > 1 ? parts[1...].joined(separator: "%@") : "", Palette.dim)
        if namesServer { runs.add(" · " + String(localized: "MCP server", comment: "Question card head: the asker is an MCP server"), Palette.dim) }
        return runs
    }

    /// “linear asks, MCP server” for VoiceOver; "" for the agent.
    func spokenAsker(harness: String = "") -> String {
        guard !isAgent else { return "" }
        let said = String(localized: "\(who(harness: harness)) asks", comment: "VoiceOver: who asks")
        return namesServer ? said + ", " + String(localized: "MCP server", comment: "Question card head: the asker is an MCP server") : said
    }

    /// The transcript's and the row's “<who>: ” before what is asked.
    func attributing(_ text: String, harness: String = "") -> String {
        Self.attributed(text, to: who(harness: harness))
    }
}
