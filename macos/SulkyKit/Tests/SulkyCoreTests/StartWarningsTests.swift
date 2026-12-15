import SulkyKit
import Testing

/// Start warnings in the transcript and the fallback for shims that write
/// none.
struct StartWarningsTests {
    static let model = "the agent's default model “gpt-5.5” is not available to this account – using gpt-6.3-astra"
    static let file = "AGENTS.md is longer than 32 KiB"

    @Test func aSystemEntryOfKnownLinesIsAWarning() {
        let known = [Self.model, Self.file]
        let one = Entry(seq: 2, kind: "system", text: Self.model)
        #expect(StartWarnings.lines(of: one, known: known) == [Self.model])
        let two = Entry(seq: 3, kind: "system", text: Self.model + "\n" + Self.file)
        #expect(StartWarnings.lines(of: two, known: known) == [Self.model, Self.file])
    }

    @Test func otherEntriesAreNone() {
        let known = [Self.model]
        #expect(StartWarnings.lines(of: Entry(seq: 1, kind: "system", text: "harness started (pid 4)"), known: known).isEmpty)
        #expect(StartWarnings.lines(of: Entry(seq: 1, kind: "system", text: Self.model + "\nharness started"), known: known).isEmpty, "every line must be a known warning")
        #expect(StartWarnings.lines(of: Entry(seq: 1, kind: "message", text: Self.model), known: known).isEmpty)
        #expect(StartWarnings.lines(of: Entry(seq: 1, kind: "system", text: Self.model), known: []).isEmpty)
    }

    @Test func theSlotKeepsOnlyWhatNoEntryCarries() {
        let entries = [Entry(seq: 1, kind: "system", text: "harness started (pid 4)"), Entry(seq: 2, kind: "system", text: Self.model)]
        #expect(StartWarnings.uncarried(known: [Self.model, Self.file], entries: entries, complete: true) == [Self.file])
        #expect(StartWarnings.uncarried(known: [Self.model], entries: entries, complete: true).isEmpty)
        #expect(StartWarnings.uncarried(known: [Self.model], entries: [], complete: true) == [Self.model], "an old shim wrote none")
        #expect(StartWarnings.uncarried(known: [Self.model], entries: [], complete: false).isEmpty, "the run's start may be above what is loaded")
    }

    @Test func theFlagMakesAWarningBeforeTheSessionKnowsIt() {
        let flagged = Entry(seq: 2, kind: "system", text: Self.model + "\n" + Self.file, warning: true)
        #expect(StartWarnings.lines(of: flagged, known: []) == [Self.model, Self.file], "Session.warnings has not arrived yet")
        #expect(StartWarnings.lines(of: flagged, known: ["something else"]) == [Self.model, Self.file], "the flag decides, not the text match")
        #expect(StartWarnings.lines(of: Entry(seq: 2, kind: "message", text: Self.model, warning: true), known: []).isEmpty, "only a system entry")
        #expect(StartWarnings.lines(of: Entry(seq: 2, kind: "system", text: Self.model, warning: false), known: []).isEmpty)
    }

    @Test func aFlaggedEntryCarriesItsLinesInTheSlot() {
        let flagged = [Entry(seq: 2, kind: "system", text: Self.model, warning: true)]
        #expect(StartWarnings.uncarried(known: [Self.model], entries: flagged, complete: true).isEmpty)
        #expect(StartWarnings.uncarried(known: [Self.model, Self.file], entries: flagged, complete: true) == [Self.file])
        #expect(StartWarnings.uncarried(known: [], entries: flagged, complete: true).isEmpty)
    }
}
