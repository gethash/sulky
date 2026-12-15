import Foundation

/// An approval for an MCP tool call in words. The daemon says which tool
/// (`Approval.mcp`, “server.tool”) and gives its arguments as compact JSON
/// (`Approval.detail`, cut at 500 bytes, so possibly not valid JSON). This
/// reads both: the subject (“github: create_issue”, for sulky's own tools a
/// phrase of its own), and the arguments as `key: value` lines, never the
/// JSON. Only the choice and the text: the app turns a `Phrase` into its
/// localized words.
public struct MCPCallWords: Equatable, Sendable {
    /// One argument as the call named it; the key is the tool's own.
    public struct Argument: Equatable, Sendable {
        public var key: String
        /// The whole value: a string without its quotes, anything else as
        /// compact JSON.
        public var value: String
        /// The daemon cut the detail inside this value.
        public var cut: Bool

        public init(key: String, value: String, cut: Bool = false) {
            self.key = key
            self.value = value
            self.cut = cut
        }
    }

    /// What one of sulky's own tools asks, as an imperative: the app words
    /// it (“propose pull request “…””). A name or title is "" when the call
    /// named none.
    public enum Phrase: Equatable, Sendable {
        case startWorkspace(String)
        case prompt(String)
        case wait(SulkyWords.Wait)
        case readAnswer(String)
        case listHarnesses
        case listWorkspaces
        /// The message's subject (its first line).
        case commit(String)
        case pullRequest(String)
        case prStatus
        /// "": it lists the workspace's terminals.
        case readTerminal(String)
    }

    public var server: String
    public var tool: String
    public var arguments: [Argument]

    public init(server: String, tool: String, arguments: [Argument] = []) {
        self.server = server
        self.tool = tool
        self.arguments = arguments
    }

    /// nil: the approval is no MCP call (`mcp` is empty).
    public init?(mcp: String, detail: String) {
        guard !mcp.isEmpty else { return nil }
        if let dot = mcp.firstIndex(of: ".") {
            server = String(mcp[..<dot])
            tool = String(mcp[mcp.index(after: dot)...])
        } else {
            server = ""
            tool = mcp
        }
        arguments = Self.arguments(of: detail)
    }

    /// The call a transcript's permission entry names: `mcp` is set on the
    /// entry of an MCP tool call, its `text` is the harness's title, and
    /// on the lines after it the arguments as compact JSON. nil: no such
    /// entry.
    public init?(permission entry: Entry) {
        guard entry.kind == "permission" else { return nil }
        let lines = entry.text.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false)
        self.init(mcp: entry.mcp, detail: lines.count > 1 ? String(lines[1]) : "")
    }

    /// The call a decision entry answers: `mcp` is set on the decision of
    /// an MCP tool call too; its text is only the decision and the harness's
    /// title (“allow_once: sulky: pull_request”), so no arguments: the
    /// phrase reads without its subject. nil: no such entry.
    public init?(decision entry: Entry) {
        guard entry.kind == "decision" else { return nil }
        self.init(mcp: entry.mcp, detail: "")
    }

    /// The call an entry of a transcript names, a permission or its decision.
    public init?(call entry: Entry) {
        if let c = Self(permission: entry) ?? Self(decision: entry) { self = c } else { return nil }
    }

    /// “server.tool”: what a tool rule names.
    public var qualified: String { server.isEmpty ? tool : server + "." + tool }

    /// “github: create_issue”: any server's tool, the names as they are.
    public var label: String { server.isEmpty ? tool : server + ": " + tool }

    public var isSulky: Bool { server == "sulky" }

    public func value(_ key: String) -> String {
        arguments.first { $0.key == key }?.value ?? ""
    }

    /// sulky's own tool as a phrase; nil for any other tool and for a
    /// sulky tool this build does not know (it reads as `label`).
    public var phrase: Phrase? {
        guard isSulky else { return nil }
        switch tool {
        case "start_workspace": return .startWorkspace(value("name"))
        case "send_prompt": return .prompt(value("workspace"))
        case "wait": return .wait(waitTarget)
        case "read_answer": return .readAnswer(value("workspace"))
        case "harnesses": return .listHarnesses
        case "workspaces": return .listWorkspaces
        case "commit": return .commit(Self.firstLine(value("message")))
        case "pull_request": return .pullRequest(Self.firstLine(value("title")))
        case "pr_status": return .prStatus
        case "read_terminal": return .readTerminal(value("name"))
        default: return nil
        }
    }

    private var waitTarget: SulkyWords.Wait {
        let raw = arguments.first { $0.key == "workspaces" }
        guard let raw, !raw.cut, let data = raw.value.data(using: .utf8),
              let list = try? JSONSerialization.jsonObject(with: data) as? [String] else { return .every }
        switch list.count {
        case 0: return .every
        case 1: return .one(list[0])
        default: return .count(list.count)
        }
    }

    /// The arguments as `key: value` lines. `maxValue`: values cut to that
    /// many characters with “…”, on one line each (a row, the peek);
    /// nil: whole (the card).
    public func lines(maxValue: Int? = nil) -> [String] {
        rows(maxValue: maxValue).map { $0.key.isEmpty ? $0.value : $0.key + ": " + $0.value }
    }

    /// The same as key and value apart (the app draws keys `dim`).
    public func rows(maxValue: Int? = nil) -> [(key: String, value: String)] {
        arguments.map { a in
            var v = a.value
            if let maxValue {
                v = Self.oneLine(v)
                if v.count > maxValue { v = String(v.prefix(maxValue)).trimmingCharacters(in: .whitespaces) + "…" }
            }
            if a.cut && !v.hasSuffix("…") { v += "…" }
            return (a.key, v)
        }
    }

    static func firstLine(_ s: String) -> String {
        s.split(whereSeparator: \.isNewline).first.map { String($0).trimmingCharacters(in: .whitespaces) } ?? ""
    }

    static func oneLine(_ s: String) -> String {
        s.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.joined(separator: " ")
    }

    // MARK: Reading the detail

    /// The top-level members of a JSON object, in the detail's order. The
    /// daemon cuts long details, so an unfinished last member is read as far
    /// as it goes and marked `cut`; text that is no object is one argument
    /// without a key.
    static func arguments(of detail: String) -> [Argument] {
        let text = detail.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return [] }
        guard text.hasPrefix("{") else { return [Argument(key: "", value: text)] }
        let chars = Array(text.unicodeScalars)
        var i = 1
        var out: [Argument] = []
        func skip() { while i < chars.count, CharacterSet.whitespacesAndNewlines.contains(chars[i]) { i += 1 } }
        /// The extent of a JSON string starting at the quote `i`: (content
        /// without quotes, closed).
        func string() -> (String, Bool) {
            var j = i + 1
            var escaped = false
            while j < chars.count {
                if escaped { escaped = false } else if chars[j] == "\\" { escaped = true } else if chars[j] == "\"" { break }
                j += 1
            }
            let closed = j < chars.count
            var raw = String(String.UnicodeScalarView(chars[(i + 1)..<min(j, chars.count)]))
            if let data = "\"\(raw)\"".data(using: .utf8),
               let s = try? JSONSerialization.jsonObject(with: data, options: .fragmentsAllowed) as? String {
                raw = s
            }
            i = closed ? j + 1 : chars.count
            return (raw, closed)
        }
        while i < chars.count {
            skip()
            guard i < chars.count, chars[i] == "\"" else { break }
            let (key, keyClosed) = string()
            skip()
            guard keyClosed, i < chars.count, chars[i] == ":" else { break }
            i += 1
            skip()
            guard i < chars.count else { break }
            if chars[i] == "\"" {
                let (value, closed) = string()
                out.append(Argument(key: key, value: value, cut: !closed))
            } else {
                // A number, literal, array or object: up to the comma that
                // ends it, brackets and strings counted.
                let start = i
                var depth = 0
                var inString = false
                var escaped = false
                var closedAll = true
                while i < chars.count {
                    let c = chars[i]
                    if inString {
                        if escaped { escaped = false } else if c == "\\" { escaped = true } else if c == "\"" { inString = false }
                    } else if c == "\"" {
                        inString = true
                    } else if c == "{" || c == "[" {
                        depth += 1
                    } else if c == "}" || c == "]" {
                        if depth == 0 { break }
                        depth -= 1
                    } else if c == ",", depth == 0 {
                        break
                    }
                    i += 1
                }
                if i >= chars.count { closedAll = depth == 0 && !inString }
                let raw = String(String.UnicodeScalarView(chars[start..<i])).trimmingCharacters(in: .whitespacesAndNewlines)
                out.append(Argument(key: key, value: raw, cut: !closedAll))
            }
            skip()
            if i < chars.count, chars[i] == "," { i += 1 } else { break }
        }
        return out
    }
}
