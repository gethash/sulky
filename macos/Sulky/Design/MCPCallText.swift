import SulkyKit
import SwiftUI

/// An MCP approval in the app's words (`MCPCallWords` in SulkyKit picks the
/// phrase and reads the arguments): another server's tool reads
/// “github: create_issue”, sulky's own tools in sulky's words (“propose pull
/// request “Builder 2026.12.139””). Never JSON, never “run”.
extension MCPCallWords {
    /// The inbox row's ask, the menu bar's and the notifications': with
    /// the call's subject when it has one.
    var words: String { phraseWords(subject: true) ?? label }

    /// The peek's head: the phrase without its subject (the arguments
    /// below say it).
    var bareWords: String { phraseWords(subject: false) ?? label }

    /// The card's label: the bare words, sentence-cased.
    var cardLabel: String {
        guard phrase != nil else { return label }
        return bareWords.prefix(1).uppercased() + bareWords.dropFirst()
    }

    /// A transcript line's words: sulky's phrase sentence-cased (“Propose
    /// pull request “X””), another server's tool as it is.
    var lineWords: String {
        guard phrase != nil else { return label }
        return words.prefix(1).uppercased() + words.dropFirst()
    }

    private func phraseWords(subject: Bool) -> String? {
        guard let phrase else { return nil }
        switch phrase {
        case .startWorkspace(let name):
            return subject && !name.isEmpty ? String(localized: "start workspace \(name)", comment: "Approval ask: sulky's start_workspace; %@ is the workspace's name")
                : String(localized: "start workspace", comment: "Approval ask: sulky's start_workspace, without its subject")
        case .prompt(let workspace):
            return subject && !workspace.isEmpty ? String(localized: "prompt \(workspace)", comment: "Approval ask: sulky's send_prompt; %@ is the workspace")
                : String(localized: "send a prompt", comment: "Approval ask: sulky's send_prompt, without its subject")
        case .wait(let what):
            switch what {
            case .one(let name) where subject: return String(localized: "wait for \(name)", comment: "Approval ask: sulky's wait; %@ is the workspace")
            case .count(let n) where subject: return String(localized: "wait for \(n) workspaces", comment: "Approval ask: sulky's wait for several workspaces")
            default: return String(localized: "wait for workspaces", comment: "Approval ask: sulky's wait, without its subject")
            }
        case .readAnswer(let workspace):
            return subject && !workspace.isEmpty ? String(localized: "read the answer of \(workspace)", comment: "Approval ask: sulky's read_answer; %@ is the workspace")
                : String(localized: "read an answer", comment: "Approval ask: sulky's read_answer, without its subject")
        case .listHarnesses:
            return String(localized: "list the harnesses", comment: "Approval ask: sulky's harnesses tool")
        case .listWorkspaces:
            return String(localized: "list the started workspaces", comment: "Approval ask: sulky's workspaces tool")
        case .commit(let message):
            return subject && !message.isEmpty ? String(localized: "commit “\(message)”", comment: "Approval ask: sulky's commit; %@ is the message's subject")
                : String(localized: "commit", comment: "Approval ask: sulky's commit, without its subject")
        case .pullRequest(let title):
            return subject && !title.isEmpty ? String(localized: "propose pull request “\(title)”", comment: "Approval ask: sulky's pull_request; %@ is its title")
                : String(localized: "propose pull request", comment: "Approval ask: sulky's pull_request, without its subject")
        case .prStatus:
            return String(localized: "check the pull requests", comment: "Approval ask: sulky's pr_status")
        case .readTerminal(let name):
            return subject && !name.isEmpty ? String(localized: "read terminal \(name)", comment: "Approval ask: sulky's read_terminal; %@ is the terminal's name")
                : String(localized: "read a terminal", comment: "Approval ask: sulky's read_terminal, without its subject")
        }
    }
}

/// What an approval asks, in the block under its label: the command or path
/// in SF Mono, an MCP call's arguments as `key: value` lines (keys `dim`,
/// values `ink`). Nothing when there is nothing to show.
struct ApprovalSubject: View {
    let approval: Approval
    /// Values cut to one line each (the cards in the inbox, the peek); nil
    /// shows them whole (the approval card).
    var maxValue: Int? = nil

    var body: some View {
        if let call = approval.mcpCall {
            if !call.arguments.isEmpty {
                Self.arguments(call.rows(maxValue: maxValue))
                    .font(.style(.code))
                    .lineSpacing(TypeStyle.code.lineSpacing)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, Space.s2)
                    .padding(.horizontal, 10)
                    .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
                    .help(Text(verbatim: call.lines().joined(separator: "\n")))
                    .accessibilityIdentifier("approval.arguments")
            }
        } else {
            let s = approval.subject(maxValue: maxValue)
            if !s.isEmpty { CodeBlock(text: s) }
        }
    }

    /// One line per argument, its key in `dim`.
    static func arguments(_ rows: [(key: String, value: String)]) -> Text {
        var runs = TextRuns()
        for (i, row) in rows.enumerated() {
            if i > 0 { runs.add("\n", Palette.ink) }
            if !row.key.isEmpty { runs.add(row.key + ": ", Palette.dim) }
            runs.add(row.value, Palette.ink)
        }
        return runs.text
    }
}

extension Approval {
    /// The call as words; nil for an approval that is no MCP call.
    var mcpCall: MCPCallWords? { MCPCallWords(mcp: mcp, detail: detail) }

    /// What the approval asks in full, for its code block: an MCP call's
    /// arguments as `key: value` lines (`maxValue`: values cut to one line
    /// each; nil: whole), else the command or path, else the harness's title.
    /// Empty when there is nothing to show (an MCP call without arguments).
    func subject(maxValue: Int? = nil) -> String {
        if let call = mcpCall { return call.lines(maxValue: maxValue).joined(separator: "\n") }
        return stripGlyph(detail.isEmpty ? title : detail)
    }
}
