import SulkyKit
import Testing

/// Rewind's turns: newest first, from the second turn on, and
/// the first too when the daemon has a snapshot from before it.
struct RewindTurnsTests {
    let history = [Turn(seq: 10, files: 1), Turn(seq: 20, files: 2), Turn(seq: 30, files: 3)]
    let entries = [Entry(seq: 1, kind: "prompt", text: "one"), Entry(seq: 11, kind: "prompt", text: "two"),
                   Entry(seq: 21, kind: "prompt", text: "three"), Entry(seq: 31, kind: "prompt", text: "four")]

    @Test func fromTheSecondTurnWithoutASnapshotBeforeTheFirst() {
        let idle = RewindTurn.list(history: history, entries: entries, numbers: [:], running: false, runningFiles: 3)
        #expect(idle.map(\.number) == [3, 2])
        #expect(idle.allSatisfy { !$0.first })
        #expect(idle[0] == RewindTurn(number: 3, prompt: "three", afterTurn: 20, before: 2, files: 3, restores: 3, running: false))
    }

    @Test func promptsOlderThanTheLoadedEntriesComeFromTheOutline() {
        // Only the last turn's prompt is loaded; the outline knows them all.
        let tail = [Entry(seq: 21, kind: "prompt", text: "three"), Entry(seq: 31, kind: "prompt", text: "four")]
        let outline = [OutlineTurn(number: 1, promptSeq: 1, endSeq: 10, prompt: "one"), OutlineTurn(number: 2, promptSeq: 11, endSeq: 20, prompt: "two (first line)"),
                       OutlineTurn(number: 3, promptSeq: 21, endSeq: 30, prompt: "three")]
        let without = RewindTurn.list(history: history, entries: tail, numbers: [:], running: false, beforeFirst: true)
        #expect(without.map(\.prompt) == ["three", "", ""], "the gap Rewind had")
        let with = RewindTurn.list(history: history, entries: tail, numbers: [:], running: false, beforeFirst: true, outline: outline)
        #expect(with.map(\.prompt) == ["three", "two (first line)", "one"])
    }

    @Test func beforeTheFirstTurnIsANewRun() {
        let idle = RewindTurn.list(history: history, entries: entries, numbers: [:], running: false, beforeFirst: true)
        #expect(idle.map(\.number) == [3, 2, 1])
        // Every file since goes back; no turn before it to fork after.
        #expect(idle[2] == RewindTurn(number: 1, prompt: "one", afterTurn: 0, before: 0, files: 1, restores: 6, running: false, first: true))
        #expect(idle[0].first == false && idle[1].first == false)
        // The transcript's own numbers count, as for the other turns.
        let numbered = RewindTurn.list(history: history, entries: entries, numbers: [10: 4, 20: 5, 30: 6], running: false, beforeFirst: true)
        #expect(numbered.last?.number == 4 && numbered.last?.first == true)
    }

    @Test func theFirstTurnRunning() {
        let first = [Entry(seq: 1, kind: "prompt", text: "one")]
        #expect(RewindTurn.list(history: [], entries: first, numbers: [:], running: true, runningFiles: 2).isEmpty)
        let running = RewindTurn.list(history: [], entries: first, numbers: [:], running: true, runningFiles: 2, beforeFirst: true)
        #expect(running == [RewindTurn(number: 1, prompt: "one", afterTurn: 0, before: 0, files: 2, restores: 2, running: true, first: true)])
        // A later turn running: it leads, the first still last.
        let later = RewindTurn.list(history: history, entries: entries, numbers: [:], running: true, runningFiles: 1, beforeFirst: true)
        #expect(later.map(\.number) == [4, 3, 2, 1])
        #expect(later[0].first == false && later[3].restores == 7)
    }
}
