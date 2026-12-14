import Foundation

/// The character a reference token stands on in the composer's text: the
/// text view's attachment character, so the model's text and the text
/// view's string are the same.
nonisolated public let tokenMark: Character = "\u{FFFC}"

/// What the line is, by its first character: `/` a command,
/// `!` a shell command, `#` a note for the agent's memory file.
nonisolated public enum ComposerMode: Equatable, Sendable {
    case plain, command, shell, memory
}

/// The composer's prefix rules, without a view (4-keyboard.md ›
/// Composer: “only at the start of the field, except @”).
nonisolated public enum ComposerPrefix {
    public static func mode(of text: String) -> ComposerMode {
        switch text.first {
        case "/": .command
        case "!": .shell
        case "#": .memory
        default: .plain
        }
    }

    /// The `@` reference typed before the caret (UTF-16 offset): its query
    /// and the range from the `@` to the caret. An `@` counts at the start
    /// or after whitespace (not inside “me@example.com”); whitespace or a
    /// token between it and the caret ends it.
    public static func reference(in text: String, caret: Int) -> (query: String, range: NSRange)? {
        let ns = text as NSString
        guard caret >= 0, caret <= ns.length else { return nil }
        var i = caret
        while i > 0 {
            let c = ns.character(at: i - 1)
            if c == 0x40 {
                guard i - 1 == 0 || isSpace(ns.character(at: i - 2)) else { return nil }
                return (ns.substring(with: NSRange(location: i, length: caret - i)), NSRange(location: i - 1, length: caret - i + 1))
            }
            if isSpace(c) || c == 0xFFFC { return nil }
            i -= 1
        }
        return nil
    }

    /// The command word after `/` while no space follows it yet.
    public static func command(in text: String) -> String? {
        guard text.hasPrefix("/"), !text.contains(where: \.isWhitespace) else { return nil }
        return String(text.dropFirst())
    }

    /// A `!` line's command, a `#` line's note.
    public static func body(of text: String) -> String {
        String(text.dropFirst()).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private static func isSpace(_ c: unichar) -> Bool {
        c == 0x20 || c == 0x0A || c == 0x09 || c == 0x0D || c == 0xA0
    }
}

/// Paste folding (Composer README): a paste of more than 12 lines or more
/// than 1,000 characters becomes a chip and is sent in full.
nonisolated public enum PasteFold {
    public static let maxLines = 12
    public static let maxCharacters = 1000

    public static func folds(_ s: String) -> Bool { lines(s) > maxLines || s.count > maxCharacters }

    /// Lines as a person counts them: a trailing newline adds none.
    public static func lines(_ s: String) -> Int {
        guard !s.isEmpty else { return 0 }
        var n = s.reduce(1) { $1 == "\n" ? $0 + 1 : $0 }
        if s.hasSuffix("\n") { n -= 1 }
        return max(1, n)
    }
}

/// A reference in the text: atomic in the text view (⌫ removes it whole),
/// written as its label when the prompt goes out, sent as an attachment –
/// a file or its lines as a link, a terminal as its last lines.
nonisolated public struct ComposerToken: Identifiable, Hashable, Sendable {
    public enum Kind: Hashable, Sendable { case file, folder, terminal, lines }

    public let id: UUID
    public let kind: Kind
    /// “@web/src/cart/total.ts”, “@tax.ts:15-24”, “@dev”.
    public let label: String
    public let attachment: Attachment

    public init(kind: Kind, label: String, attachment: Attachment, id: UUID = UUID()) {
        self.id = id
        self.kind = kind
        self.label = label
        self.attachment = attachment
    }

    public static func == (a: ComposerToken, b: ComposerToken) -> Bool { a.id == b.id }
    public func hash(into h: inout Hasher) { h.combine(id) }

    /// Text from the editor: each earlier token whose label is still there
    /// becomes a token again, in order.
    public static func retokenize(_ text: String, tokens: [ComposerToken]) -> (String, [ComposerToken]) {
        // The editor may have moved labels around: each found label first
        // becomes a placeholder of its own (private use), then the
        // placeholders, in text order, give the tokens' order.
        var out = text
        var placed: [Character: ComposerToken] = [:]
        // Longer labels first: `@a.ts` must not match inside `@a.ts:1-2`.
        for (i, t) in tokens.enumerated().sorted(by: { $0.element.label.count > $1.element.label.count }) {
            guard let r = out.range(of: t.label), let u = Unicode.Scalar(0xF0000 + i) else { continue }
            let mark = Character(u)
            out.replaceSubrange(r, with: String(mark))
            placed[mark] = t
        }
        var kept: [ComposerToken] = []
        var result = ""
        for ch in out {
            if let t = placed[ch] {
                kept.append(t)
                result.append(tokenMark)
            } else {
                result.append(ch)
            }
        }
        return (result, kept)
    }
}

/// A paste folded into a chip.
nonisolated public struct FoldedPaste: Identifiable, Equatable, Sendable {
    public let id = UUID()
    public var text: String
    public var lines: Int { PasteFold.lines(text) }

    public init(text: String) {
        self.text = text
    }
}

/// A `!` command sulky ran in a daemon terminal of its own (named after
/// its first word); its output goes with the next prompt
/// (`Attachment.terminal`).
nonisolated public struct ShellRun: Identifiable, Equatable, Sendable {
    public let id = UUID()
    public let command: String
    /// The daemon terminal it runs in; "" until the drawer opened it.
    public var terminal = ""
    /// The terminal process's start: a terminal of the same name started
    /// later is another run.
    public var startedAt = 0
    public var running = true
    public var exitCode: Int?
    /// Lines of output.
    public var lines = 0
    /// Its last lines, shown under the chip.
    public var tail: [String] = []
    /// The failed tests a test runner's summary names (`TestSummary`).
    public var failures: Int?
    public var failed: String?

    public init(command: String) {
        self.command = command
    }

    /// The terminal's name (its id is `<workspace id>:<name>`).
    public var terminalName: String { terminal.split(separator: ":").last.map(String.init) ?? "" }

    /// What the terminal is sent: the whole output with a line or two to
    /// spare, or the last 200 lines while it runs.
    public var attachment: Attachment? {
        guard !terminal.isEmpty else { return nil }
        return Attachment(terminal: AttachmentTerminal(id: terminal, lines: running ? 200 : min(2000, lines + 3)))
    }

    /// The output's line count and last lines (trailing blank lines out).
    public static func scan(_ output: String) -> (lines: Int, tail: [String]) {
        var body = output.components(separatedBy: "\n")
        while let last = body.last, last.trimmingCharacters(in: .whitespaces).isEmpty { body.removeLast() }
        return (body.count, Array(body.suffix(3)))
    }

    /// Terminal output as text: escape sequences out, CRLF to LF, a line
    /// rewritten after a lone CR keeps its last state.
    public static func plain(_ s: String) -> String {
        let noEsc = s.replacingOccurrences(of: "\u{1B}\\][^\u{07}\u{1B}]*(\u{07}|\u{1B}\\\\)", with: "", options: .regularExpression)
            .replacingOccurrences(of: "\u{1B}\\[[0-9;?]*[ -/]*[@-~]", with: "", options: .regularExpression)
            .replacingOccurrences(of: "\u{1B}[()][A-Za-z0-9]", with: "", options: .regularExpression)
            .replacingOccurrences(of: "\r\n", with: "\n")
        return noEsc.components(separatedBy: "\n").map { line in
            guard line.contains("\r") else { return line }
            return line.components(separatedBy: "\r").last(where: { !$0.isEmpty }) ?? ""
        }.joined(separator: "\n")
    }
}

/// The failed tests in a test runner's output, from the summary it ends
/// with: go test's `--- FAIL:` lines, jest's and vitest's `Tests: 2
/// failed`, pytest's `2 failed`, cargo's `test result: FAILED. … 2
/// failed` (summed over test binaries), XCTest's `with 2 failures` and
/// Swift Testing's `with 2 issues`. Only the last 200 lines count; nil
/// when none of them names a failure.
nonisolated public enum TestSummary {
    public static func failures(_ output: String) -> Int? {
        let lines = output.components(separatedBy: "\n").suffix(200).map { $0.trimmingCharacters(in: .whitespaces) }
        let raw = output.components(separatedBy: "\n").suffix(200)
        // go test: top-level tests only (subtests are indented).
        let go = raw.filter { $0.hasPrefix("--- FAIL: ") }.count
        if go > 0 { return go }
        // cargo: one result line per test binary.
        let cargo = lines.compactMap { number(in: $0, #"^test result: FAILED\. \d+ passed; (\d+) failed"#) }.reduce(0, +)
        if cargo > 0 { return cargo }
        for line in lines.reversed() {
            for pattern in [#"^Tests:?\s+(\d+) failed"#,                    // jest, vitest
                            #"^(?:=+ )?(?:\d+ \w+, )*(\d+) failed\b.* in [\d.]+s"#, // pytest
                            #"^Executed \d+ tests?, with (\d+) failures?"#,     // XCTest
                            #"^✘ Test run with \d+ tests?.* with (\d+) issues?"#] { // Swift Testing
                if let n = number(in: line, pattern) { return n > 0 ? n : nil }
            }
        }
        return nil
    }

    /// The first group of `pattern` in `line` as a number.
    private static func number(in line: String, _ pattern: String) -> Int? {
        guard let re = try? NSRegularExpression(pattern: pattern),
              let m = re.firstMatch(in: line, range: NSRange(line.startIndex..., in: line)), m.numberOfRanges > 1,
              let r = Range(m.range(at: 1), in: line) else { return nil }
        return Int(line[r])
    }
}

/// A row of the `@` list (ReferencePopover).
nonisolated public struct ReferenceRow: Identifiable, Equatable, Sendable {
    public enum Section: Sendable { case files, terminals }

    public let id: String
    public let section: Section
    public let symbol: String
    public let name: String
    public let folder: String
    /// What only sulky knows, on the trailing side: “image”, “folder”,
    /// “last 200 lines”, “lines”, git's letter.
    public let detail: String
    public let read: Bool
    public let token: ComposerToken
    /// ⌥↩: the folder the file is in.
    public var folderToken: ComposerToken?
    /// ⇥: the path to complete the typed query to.
    public var completion: String?
    /// “+6 −4”: the lines a changed file adds and deletes in the
    /// workspace's diff (FileEntry.added, .deleted).
    public var added = 0
    public var deleted = 0

    public init(id: String, section: Section, symbol: String, name: String, folder: String, detail: String, read: Bool, token: ComposerToken,
                folderToken: ComposerToken? = nil, completion: String? = nil, added: Int = 0, deleted: Int = 0) {
        self.id = id
        self.section = section
        self.symbol = symbol
        self.name = name
        self.folder = folder
        self.detail = detail
        self.read = read
        self.token = token
        self.folderToken = folderToken
        self.completion = completion
        self.added = added
        self.deleted = deleted
    }
}

/// Where a `#` note goes (ReferencePopover › # target).
nonisolated public struct MemoryTarget: Identifiable, Equatable, Sendable {
    public let id: String
    public let title: String
    public let file: String
    public let detail: String

    public init(id: String, title: String, file: String, detail: String) {
        self.id = id
        self.title = title
        self.file = file
        self.detail = detail
    }

    /// The instruction the agent gets: the change goes through it, so it
    /// shows in Changes and is reviewed like any other.
    public func prompt(note: String) -> String {
        "Add this note to \(file) (create the file if it does not exist), as one short line in the file's style, and change nothing else:\n\n\(note)"
    }
}

/// The composer's lists at the caret.
nonisolated public enum ComposerPopover: Equatable, Sendable {
    case commands, references, history, memory
}

/// The stop an agent starts in, set before it runs: ⇧⇥ in the New
/// Workspace sheet and in the composer of a workspace whose agent has not
/// started (Composer README › Before the agent starts). The ids are the
/// daemon's stops; no harness is asked yet, so the ring is the whole one,
/// less the stops a project that asks for approvals (`guarded`) does not
/// start in.
nonisolated public enum StartStops {
    public static let order = ["plan", "ask", "edits", "auto"]

    /// The stops ⇧⇥ moves through: a guarded project skips Edits and Auto,
    /// which answer requests themselves.
    public static func ring(guarded: Bool) -> [String] {
        guarded ? order.filter { $0 != "edits" && $0 != "auto" } : order
    }

    /// ⇧⇥ (forward) or ⌥⇧⇥ from `current`, wrapping. From no stop (the
    /// agent's own mode) or one the ring skips, forward is Plan and back is
    /// the ring's last stop.
    public static func next(from current: String, guarded: Bool, forward: Bool) -> String {
        let ring = ring(guarded: guarded)
        guard let i = ring.firstIndex(of: current) else { return forward ? ring[0] : ring[ring.count - 1] }
        let n = ring.count
        return ring[((i + (forward ? 1 : -1)) % n + n) % n]
    }
}
