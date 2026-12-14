import SulkyKit
import Testing

/// The Diff window's remembered view options and More Context's steps.
struct DiffPrefsTests {
    @Test func defaults() {
        let p = DiffPrefs()
        #expect(p.layout == .unified)
        #expect(p.wrap)
        #expect(!p.ignoreWhitespace)
    }

    /// `@AppStorage` keeps the prefs as their raw JSON.
    @Test func rawValueRoundTrips() {
        let p = DiffPrefs(layout: .split, wrap: false, ignoreWhitespace: true)
        #expect(p.rawValue == #"{"ignoreWhitespace":true,"layout":"split","wrap":false}"#)
        #expect(DiffPrefs(rawValue: p.rawValue) == p)
        #expect(DiffPrefs(rawValue: DiffPrefs().rawValue) == DiffPrefs())
    }

    /// What is missing or unknown keeps its default; what is not JSON is
    /// no prefs (the store's default then applies).
    @Test func olderOrBrokenStore() {
        #expect(DiffPrefs(rawValue: "{}") == DiffPrefs())
        #expect(DiffPrefs(rawValue: #"{"layout":"diagonal","wrap":false}"#) == DiffPrefs(wrap: false))
        #expect(DiffPrefs(rawValue: "nonsense") == nil)
    }

    /// Split needs 900 pt; below it shows Unified, the choice kept.
    @Test func splitFallsBackWhenNarrow() {
        #expect(DiffPrefs.splitMinWidth == 900)
        #expect(DiffPrefs.effectiveLayout(.split, width: 899.5) == .unified)
        #expect(DiffPrefs.effectiveLayout(.split, width: 900) == .split)
        #expect(DiffPrefs.effectiveLayout(.unified, width: 1400) == .unified)
        let p = DiffPrefs(layout: .split)
        #expect(p.effectiveLayout(width: 600) == .unified)
        #expect(p.layout == .split)
    }

    @Test func contextSteps() {
        #expect(ContextSteps.default == 3)
        #expect(ContextSteps.maxContext == 10_000)
        var seen = [ContextSteps.default]
        while !ContextSteps.isWhole(seen.last!) { seen.append(ContextSteps.next(after: seen.last!)) }
        #expect(seen == [3, 23, 63, 10_000])
        // At the whole file More Context stays there.
        #expect(ContextSteps.next(after: 10_000) == 10_000)
        #expect(ContextSteps.next(after: 50_000) == 10_000)
        // Between steps, the next one up.
        #expect(ContextSteps.next(after: 10) == 23)
        #expect(ContextSteps.next(after: 0) == 3)
        #expect(!ContextSteps.isWhole(63))
        #expect(ContextSteps.isWhole(20_000))
    }
}
