import SulkyKit
import SwiftUI

/// A call of sulky's own tools on the step trail in the app's language
/// (`SulkyWords` in SulkyKit picks the phrase, as the TUI does): “Started
/// workspace shop/tax-tests · OpenCode · sonnet-5.5”, “Waited for 3
/// workspaces”, “failed prompt b”. The words in `dim`, the workspace in SF
/// Mono `ink`; a failure's words in `ink` beside its red dot.
extension SulkyWords {
    /// The phrase as a template with at most one `%@` (the subject, a
    /// workspace or a title) and that subject; the activity line and the
    /// tool line both draw the subject apart.
    var template: (text: String, subject: String) {
        // A workspace the call does not name yet (OpenCode passes a
        // variable): an ellipsis stands for it.
        func ws(_ s: String) -> String { s.isEmpty ? "…" : s }
        switch kind {
        case .startWorkspace(let name):
            return (state == .failed ? String(localized: "failed start workspace %@", comment: "Tool line: sulky's start_workspace failed; %@ is the workspace's name")
                    : String(localized: "Starting workspace %@", comment: "Tool line: sulky's start_workspace runs; %@ is the workspace's name"), ws(name))
        case .proposedWorkspace(let name):
            return (String(localized: "Proposed workspace %@", comment: "Tool line: sulky's start_workspace stored a proposal for you; %@ is the workspace's name"), ws(name))
        case .startedWorkspace(let ref):
            return (String(localized: "Started workspace %@", comment: "Tool line: sulky's start_workspace started one; %@ is the workspace"), ws(ref))
        case .prompt(let name):
            switch state {
            case .running: return (String(localized: "Prompting %@", comment: "Tool line: sulky's send_prompt runs; %@ is the workspace"), ws(name))
            case .done: return (String(localized: "Prompted %@", comment: "Tool line: sulky's send_prompt sent a prompt; %@ is the workspace"), ws(name))
            case .failed: return (String(localized: "failed prompt %@", comment: "Tool line: sulky's send_prompt failed; %@ is the workspace"), ws(name))
            }
        case .queuedPrompt(let name):
            return (String(localized: "Queued a prompt for %@", comment: "Tool line: sulky's send_prompt queued a prompt behind the running turn; %@ is the workspace"), ws(name))
        case .wait(let what):
            switch (what, state) {
            case (.one(let name), .running): return (String(localized: "Waiting for %@", comment: "Tool line: sulky's wait runs; %@ is the workspace"), name)
            case (.one(let name), .done): return (String(localized: "Waited for %@", comment: "Tool line: sulky's wait returned; %@ is the workspace"), name)
            case (.one(let name), .failed): return (String(localized: "failed wait for %@", comment: "Tool line: sulky's wait failed; %@ is the workspace"), name)
            case (.count(let n), .running): return (String(localized: "Waiting for \(n) workspaces", comment: "Tool line: sulky's wait runs"), "")
            case (.count(let n), .done): return (String(localized: "Waited for \(n) workspaces", comment: "Tool line: sulky's wait returned"), "")
            case (.count(let n), .failed): return (String(localized: "failed wait for \(n) workspaces", comment: "Tool line: sulky's wait failed"), "")
            case (.every, .running): return (String(localized: "Waiting for every started workspace", comment: "Tool line: sulky's wait runs for every workspace the agent started"), "")
            case (.every, .done): return (String(localized: "Waited for every started workspace", comment: "Tool line: sulky's wait returned"), "")
            case (.every, .failed): return (String(localized: "failed wait for every started workspace", comment: "Tool line: sulky's wait failed"), "")
            }
        case .readAnswer(let name):
            switch state {
            case .running: return (String(localized: "Reading the answer of %@", comment: "Tool line: sulky's read_answer runs; %@ is the workspace"), ws(name))
            case .done: return (String(localized: "Read the answer of %@", comment: "Tool line: sulky's read_answer returned; %@ is the workspace"), ws(name))
            case .failed: return (String(localized: "failed read the answer of %@", comment: "Tool line: sulky's read_answer failed; %@ is the workspace"), ws(name))
            }
        case .listHarnesses:
            switch state {
            case .running: return (String(localized: "Listing the harnesses", comment: "Tool line: sulky's harnesses tool runs"), "")
            case .done: return (String(localized: "Listed the harnesses", comment: "Tool line: sulky's harnesses tool returned"), "")
            case .failed: return (String(localized: "failed list the harnesses", comment: "Tool line: sulky's harnesses tool failed"), "")
            }
        case .listWorkspaces:
            switch state {
            case .running: return (String(localized: "Listing the started workspaces", comment: "Tool line: sulky's workspaces tool runs"), "")
            case .done: return (String(localized: "Listed the started workspaces", comment: "Tool line: sulky's workspaces tool returned"), "")
            case .failed: return (String(localized: "failed list the started workspaces", comment: "Tool line: sulky's workspaces tool failed"), "")
            }
        case .commit(let subject) where subject.isEmpty:
            switch state {
            case .running: return (String(localized: "Committing", comment: "Tool line: sulky's commit runs"), "")
            case .done: return (String(localized: "Committed", comment: "Tool line: sulky's commit made a commit"), "")
            case .failed: return (String(localized: "failed commit", comment: "Tool line: sulky's commit failed"), "")
            }
        case .commit(let subject):
            switch state {
            case .running: return (String(localized: "Committing “%@”", comment: "Tool line: sulky's commit runs; %@ is the message's subject"), subject)
            case .done: return (String(localized: "Committed “%@”", comment: "Tool line: sulky's commit made a commit; %@ is its subject"), subject)
            case .failed: return (String(localized: "failed commit “%@”", comment: "Tool line: sulky's commit failed; %@ is the message's subject"), subject)
            }
        case .openPullRequest(let title) where title.isEmpty:
            switch state {
            case .running: return (String(localized: "Opening a pull request", comment: "Tool line: sulky's pull_request runs"), "")
            case .done: return (String(localized: "Opened a pull request", comment: "Tool line: sulky's pull_request opened one"), "")
            case .failed: return (String(localized: "failed open a pull request", comment: "Tool line: sulky's pull_request failed"), "")
            }
        case .openPullRequest(let title):
            switch state {
            case .running: return (String(localized: "Opening a pull request “%@”", comment: "Tool line: sulky's pull_request runs; %@ is its title"), title)
            case .done: return (String(localized: "Opened a pull request “%@”", comment: "Tool line: sulky's pull_request opened one; %@ is its title"), title)
            case .failed: return (String(localized: "failed open a pull request “%@”", comment: "Tool line: sulky's pull_request failed; %@ is its title"), title)
            }
        case .proposedPullRequest(let title):
            return title.isEmpty ? (String(localized: "Proposed a pull request", comment: "Tool line: sulky's pull_request stored a proposal for you"), "")
                : (String(localized: "Proposed a pull request “%@”", comment: "Tool line: sulky's pull_request stored a proposal for you; %@ is its title"), title)
        case .prStatus:
            switch state {
            case .running: return (String(localized: "Checking the pull requests", comment: "Tool line: sulky's pr_status runs"), "")
            case .done: return (String(localized: "Checked the pull requests", comment: "Tool line: sulky's pr_status returned"), "")
            case .failed: return (String(localized: "failed check the pull requests", comment: "Tool line: sulky's pr_status failed"), "")
            }
        case .readTerminal(let name) where name.isEmpty:
            switch state {
            case .running: return (String(localized: "Listing the terminals", comment: "Tool line: sulky's read_terminal lists the workspace's terminals"), "")
            case .done: return (String(localized: "Listed the terminals", comment: "Tool line: sulky's read_terminal listed the workspace's terminals"), "")
            case .failed: return (String(localized: "failed list the terminals", comment: "Tool line: sulky's read_terminal failed to list the terminals"), "")
            }
        case .readTerminal(let name):
            switch state {
            case .running: return (String(localized: "Reading terminal %@", comment: "Tool line: sulky's read_terminal runs; %@ is the terminal's name"), name)
            case .done: return (String(localized: "Read terminal %@", comment: "Tool line: sulky's read_terminal returned; %@ is the terminal's name"), name)
            case .failed: return (String(localized: "failed read terminal %@", comment: "Tool line: sulky's read_terminal failed; %@ is the terminal's name"), name)
            }
        case .other(let tool):
            return ("sulky: %@", tool)
        }
    }

    /// The subject is a workspace (SF Mono), not a quoted title.
    private var subjectIsWorkspace: Bool {
        switch kind {
        case .commit, .openPullRequest, .proposedPullRequest: false
        default: true
        }
    }

    /// “ · OpenCode · Sonnet 5.5”: the agent a start or proposal named,
    /// the model as its harness lists it.
    var agent: String {
        [harnessName(harness), model, stop.isEmpty ? "" : StopRing.word(stop)].filter { !$0.isEmpty }.map { " · " + $0 }.joined()
    }

    /// The tool line's words.
    var runs: TextRuns {
        var runs = TextRuns()
        let (template, subject) = self.template
        let words = state == .failed ? Palette.ink : Palette.dim
        let parts = template.components(separatedBy: "%@")
        runs.add(parts.first ?? "", words)
        if parts.count > 1 {
            runs.add(subject, Palette.ink, font: subjectIsWorkspace ? Font.style(.code) : nil)
            runs.add(parts[1...].joined(separator: "%@"), words)
        }
        if !agent.isEmpty { runs.add(agent, Palette.dim) }
        for m in more {
            runs.add(" → ", Palette.dim)
            runs.append(m.runs)
        }
        return runs
    }

    /// The words without styling (VoiceOver, tests).
    var plain: String { runs.plain }
}

extension Entry {
    /// A call of sulky's own tools in words, nil for any other entry.
    func sulkyWords(modelName: ((String, String) -> String?)? = nil) -> SulkyWords? {
        guard let sulky, kind == "tool_call" || kind == "tool_failed" else { return nil }
        return sulky.words(status: toolStatus, failed: kind == "tool_failed", modelName: modelName)
    }
}
