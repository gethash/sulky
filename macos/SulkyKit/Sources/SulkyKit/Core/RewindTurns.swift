import Foundation

/// A turn Rewind can go back to before (Esc Esc).
public struct RewindTurn: Identifiable, Equatable, Sendable {
    /// As the transcript counts it.
    public let number: Int
    /// Its prompt, which goes back into the composer.
    public let prompt: String
    /// The seq that ended the turn before (`session.fork after_turn`; 0
    /// for the first turn).
    public let afterTurn: Int
    /// The number of the turn before: what the files go back to.
    public let before: Int
    /// Files this turn changed.
    public let files: Int
    /// Files the turns from this one on changed: what Files Only and Both
    /// put back (“Files return to the snapshot after turn 6 (3 files)”).
    public let restores: Int
    public let running: Bool
    /// The first turn: there is no conversation before it to fork, so
    /// going back before it is a new run (`session.fork before_first`),
    /// the files go back to the snapshot from before its prompt.
    public let first: Bool
    public var id: Int { number }

    public init(number: Int, prompt: String, afterTurn: Int, before: Int, files: Int, restores: Int, running: Bool, first: Bool = false) {
        self.number = number
        self.prompt = prompt
        self.afterTurn = afterTurn
        self.before = before
        self.files = files
        self.restores = restores
        self.running = running
        self.first = first
    }

    /// Newest first: every turn after the first, the running one too, and
    /// the first with `beforeFirst` (`session.context_history`'s
    /// `before_first`: a snapshot from before it; without one, going back
    /// before it would keep the files).
    ///
    /// A turn older than the loaded entries has no prompt there: the outline
    /// (`session.outline`, complete past the tail) names it by the first line
    /// of its prompt, by the seq that ended the turn.
    public static func list(history: [Turn], entries: [Entry], numbers: [Int: Int], running: Bool, runningFiles: Int = 0,
                            beforeFirst: Bool = false, outline: [OutlineTurn] = []) -> [RewindTurn] {
        let turns = history.sorted { $0.seq < $1.seq }
        let prompts = entries.filter { $0.kind == "prompt" }
        let named = Dictionary(outline.filter { $0.endSeq != 0 && !$0.prompt.isEmpty }.map { (Int($0.endSeq), $0.prompt) }, uniquingKeysWith: { a, _ in a })
        func number(_ i: Int) -> Int { numbers[turns[i].seq] ?? i + 1 }
        func prompt(after: Int, before: Int) -> String {
            prompts.first { $0.seq > after && $0.seq < before }?.text ?? named[before] ?? ""
        }
        var out: [RewindTurn] = []
        // `Session.turn_files` keeps the last turn's count after it ended:
        // it counts only while a turn runs, or that turn would count twice.
        var later = running ? runningFiles : 0
        let lastEnd = turns.last?.seq ?? 0
        if running, !turns.isEmpty || beforeFirst, let p = prompts.last(where: { $0.seq > lastEnd }) {
            let before = turns.isEmpty ? 0 : number(turns.count - 1)
            out.append(RewindTurn(number: before + 1, prompt: p.text, afterTurn: lastEnd, before: before,
                                  files: runningFiles, restores: later, running: true, first: turns.isEmpty))
        }
        for i in stride(from: turns.count - 1, through: 1, by: -1) {
            later += turns[i].files
            out.append(RewindTurn(number: number(i), prompt: prompt(after: turns[i - 1].seq, before: turns[i].seq), afterTurn: turns[i - 1].seq,
                                  before: number(i - 1), files: turns[i].files, restores: later, running: false))
        }
        if beforeFirst, let one = turns.first {
            later += one.files
            out.append(RewindTurn(number: number(0), prompt: prompt(after: 0, before: one.seq), afterTurn: 0, before: 0,
                                  files: one.files, restores: later, running: false, first: true))
        }
        return out
    }
}
