import Foundation
import SulkyKit
import Testing

/// A generator with a seed, so picks repeat from run to run.
private struct SplitMix: RandomNumberGenerator {
    var state: UInt64
    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }
}

/// The joke words of the activity line: the picker's rules
/// and the motion's numbers.
struct SpinnerWordsTests {
    @Test func decodesTheBundleShape() throws {
        let json = #"{"standard": ["Faking expertise", "Herding matrices"], "easterEggs": ["We had regex before this"]}"#
        let w = try SpinnerWords.decode(Data(json.utf8))
        #expect(w.standard == ["Faking expertise", "Herding matrices"])
        #expect(w.easterEggs == ["We had regex before this"])
        #expect(w.settled == "Faking expertise")
        #expect(SpinnerWords(standard: [], easterEggs: ["egg"]).settled == "egg")
        #expect(throws: (any Error).self) { try SpinnerWords.decode(Data(#"{"standard": "x"}"#.utf8)) }
    }

    @Test func noneOfTheLastSixtyAgain() {
        let words = SpinnerWords(standard: (0..<100).map { "w\($0)" })
        var picker = SpinnerPicker(words: words)
        var rng = SplitMix(state: 7)
        var picks: [String] = []
        for _ in 0..<1000 { picks.append(picker.next(using: &rng)) }
        for (i, p) in picks.enumerated() {
            #expect(!picks[max(0, i - 60)..<i].contains(p), "pick \(i) repeats within 60")
        }
        #expect(picker.recent.count == 60)
    }

    @Test func oneInTwentyFiveIsAnEasterEgg() {
        let words = SpinnerWords(standard: (0..<300).map { "s\($0)" }, easterEggs: (0..<50).map { "e\($0)" })
        var picker = SpinnerPicker(words: words)
        var rng = SplitMix(state: 42)
        let n = 25_000
        let eggs = (0..<n).filter { _ in picker.next(using: &rng).hasPrefix("e") }.count
        // 1000 expected; the bound is far outside chance.
        #expect((800...1200).contains(eggs), "\(eggs) eggs in \(n)")
    }

    @Test func tinyListsFallBackGracefully() {
        var rng = SplitMix(state: 1)
        // Two words: they alternate, never one twice in a row.
        var two = SpinnerPicker(words: SpinnerWords(standard: ["a", "b"]))
        var last = two.next(using: &rng)
        for _ in 0..<20 {
            let w = two.next(using: &rng)
            #expect(w != last)
            last = w
        }
        // One word: always it.
        var one = SpinnerPicker(words: SpinnerWords(standard: ["only"]))
        #expect((0..<5).map { _ in one.next(using: &rng) } == Array(repeating: "only", count: 5))
        // Only eggs, or nothing at all.
        var eggs = SpinnerPicker(words: SpinnerWords(standard: [], easterEggs: ["egg"]))
        #expect(eggs.next(using: &rng) == "egg")
        var none = SpinnerPicker(words: SpinnerWords(standard: []))
        #expect(none.next(using: &rng) == "")
        // The eggs run out before the standard words do: still no repeat
        // of the latest pick.
        var few = SpinnerPicker(words: SpinnerWords(standard: (0..<100).map { "s\($0)" }, easterEggs: ["e1", "e2"]), eggOdds: 1)
        var prev = ""
        for _ in 0..<10 {
            let w = few.next(using: &rng)
            #expect(w != prev)
            prev = w
        }
    }

    @Test func holdsLongerWhenQuiet() {
        for (quiet, f, want) in [(false, 0.0, 5.2), (false, 1, 7.2), (true, 0, 10), (true, 0.5, 11), (true, 3, 12)] {
            #expect(abs(SpinnerMotion.hold(quiet: quiet, fraction: f) - want) < 1e-9)
        }
    }

    @Test func oneWordFadesIntoTheNext() {
        // Out: up 3, blurred 2.5, gone after 0.28 s.
        #expect(SpinnerMotion.outgoing(at: 0) == .settled)
        #expect(SpinnerMotion.outgoing(at: 0.28) == .init(opacity: 0, blur: 2.5, y: -3))
        let half = SpinnerMotion.outgoing(at: 0.14)
        #expect(abs(half.opacity - 0.5) < 1e-9 && abs(half.y + 1.5) < 1e-9)
        // In: waits 0.1 s, then from 3 below and blurred, in place at 0.48 s.
        #expect(SpinnerMotion.incoming(at: 0) == .init(opacity: 0, blur: 2.5, y: 3))
        #expect(SpinnerMotion.incoming(at: 0.1) == .init(opacity: 0, blur: 2.5, y: 3))
        #expect(SpinnerMotion.incoming(at: 0.48) == .settled)
        #expect(SpinnerMotion.incoming(at: 9) == .settled)
        // Smoothstep: slow at both ends.
        #expect(SpinnerMotion.ease(0.5) == 0.5 && SpinnerMotion.ease(-1) == 0 && SpinnerMotion.ease(2) == 1)
        #expect(SpinnerMotion.ease(0.1) < 0.1 && SpinnerMotion.ease(0.9) > 0.9)
        // The width follows in 0.42 s.
        #expect(SpinnerMotion.widthProgress(at: 0) == 0)
        #expect(abs(SpinnerMotion.widthProgress(at: 0.21) - 0.5) < 1e-9)
        #expect(SpinnerMotion.widthProgress(at: 0.42) == 1)
        #expect(abs(SpinnerMotion.transition - 0.48) < 1e-12)
    }

    @Test func theDotsFollowTheOutput() {
        #expect(abs(SpinnerMotion.energy(sinceOutput: 0) - 1) < 1e-9)
        #expect(abs(SpinnerMotion.energy(sinceOutput: 60) - 0.08) < 1e-6)
        #expect(abs(SpinnerMotion.phaseRate(energy: 1) - 1) < 1e-9)
        #expect(abs(SpinnerMotion.phaseRate(energy: 0) - 0.35) < 1e-9)
        // Phase 0: every dot at rest, faint.
        for i in 0..<3 { #expect(SpinnerMotion.dot(i, phase: 0) == (0, 0.28)) }
        // The top of the first dot's wave: 1.5 up, full.
        let top = SpinnerMotion.dot(0, phase: 0.25 / 0.9)
        #expect(abs(top.lift - 1.5) < 1e-9 && abs(top.opacity - 1) < 1e-9)
        // The wave runs on: the second dot peaks later.
        let later = SpinnerMotion.dot(1, phase: (0.25 + 0.9 / (2 * .pi)) / 0.9)
        #expect(abs(later.lift - 1.5) < 1e-9)
    }

    @Test func aLineChangesWordsAndLines() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var line = SpinnerLine()
        var n = 0
        let pick = { () -> String in n += 1; return "w\(n)" }
        func at(_ s: Double, thinking: Bool = true, what: String = "Thinking", arg: String = "", output: Double = -1) {
            let now = t0.addingTimeInterval(s)
            line.advance(to: now, thinking: thinking, what: what, argument: arg, lastOutput: now.addingTimeInterval(output == -1 ? 0 : -output),
                         animated: true, pick: pick, fraction: { 0 })
        }
        // The first word stands from the start.
        at(0)
        #expect(line.current == .word("w1") && line.previous == nil && line.changedAt == .distantPast)
        // It holds 5.2 s while output flows.
        at(5.1)
        #expect(line.current == .word("w1"))
        at(5.3)
        #expect(line.current == .word("w2") && line.previous == .word("w1"))
        #expect(abs(line.elapsed(at: t0.addingTimeInterval(5.4)) - 0.1) < 1e-6)
        // The change has run: the old word is gone.
        at(5.7)
        #expect(line.previous == .word("w1"))
        at(5.8)
        #expect(line.previous == nil)
        // Quiet: 10 s.
        at(14, output: 5)
        #expect(line.current == .word("w2"))
        at(15.4, output: 5)
        #expect(line.current == .word("w3"))
        // Real work replaces the word with the same transition, and keeps
        // its words however long it runs.
        at(16, thinking: false, what: "Editing %@", arg: "tax.ts")
        #expect(line.current == .line("Editing %@", argument: "tax.ts") && line.previous == .word("w3"))
        at(40, thinking: false, what: "Editing %@", arg: "tax.ts")
        #expect(line.current == .line("Editing %@", argument: "tax.ts") && line.previous == nil)
        at(41, thinking: false, what: "Editing %@", arg: "cart.ts")
        #expect(line.current == .line("Editing %@", argument: "cart.ts"))
        // Thinking again: a new word.
        at(42)
        #expect(line.current == .word("w4"))
    }

    @Test func withoutMotionTheLineChangesInPlace() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var line = SpinnerLine()
        line.advance(to: t0, thinking: true, what: "", argument: "", lastOutput: t0, animated: false, pick: { "a" }, fraction: { 0 })
        line.advance(to: t0.addingTimeInterval(1), thinking: false, what: "Reading %@", argument: "a", lastOutput: t0, animated: false, pick: { "b" }, fraction: { 0 })
        #expect(line.current == .line("Reading %@", argument: "a") && line.previous == nil && line.changedAt == .distantPast)
    }

    @Test func thePhaseRunsFasterWithOutput() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        func phase(outputEvery: Double?) -> Double {
            var line = SpinnerLine()
            var out = t0
            for f in 0...60 {
                let now = t0.addingTimeInterval(Double(f) / 60)
                if let every = outputEvery, now.timeIntervalSince(out) >= every { out = now }
                line.advance(to: now, thinking: true, what: "", argument: "", lastOutput: outputEvery == nil ? t0.addingTimeInterval(-30) : out,
                             animated: true, pick: { "w" }, fraction: { 0 })
            }
            return line.phase
        }
        let busy = phase(outputEvery: 0.1), quiet = phase(outputEvery: nil)
        #expect(busy > 0.9 && busy <= 1 + 1e-9)
        #expect(abs(quiet - (0.35 + 0.65 * 0.08)) < 0.01)
    }
}
