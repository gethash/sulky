import SulkyKit
import Testing

/// A tool call's output block: the last ten lines, what is hidden above
/// them, what the daemon cut; bare URLs in text; trimmed thoughts.
struct ToolOutputSliceTests {
    static func output(_ n: Int) -> String {
        (1...n).map { "line \($0)" }.joined(separator: "\n") + "\n"
    }

    @Test func showsTheLastTenLines() {
        let s = ToolOutputSlice(Self.output(42))
        #expect(s.lines.count == 10)
        #expect(s.lines.first == "line 33" && s.lines.last == "line 42")
        #expect(s.total == 42 && s.hidden == 32 && s.cut == 0)
        #expect(s.hasHead)
        #expect(s.text == (33...42).map { "line \($0)" }.joined(separator: "\n"))
    }

    @Test func showAllShowsEveryKeptLine() {
        let s = ToolOutputSlice(Self.output(42), all: true)
        #expect(s.lines.count == 42 && s.hidden == 0)
        #expect(!s.hasHead, "nothing hidden, nothing cut: no line on top")
    }

    @Test func shortOutputHasNoHead() {
        let s = ToolOutputSlice("ok\n")
        #expect(s.lines == ["ok"] && s.total == 1 && s.hidden == 0 && !s.hasHead)
        let ten = ToolOutputSlice(Self.output(10))
        #expect(ten.hidden == 0 && !ten.hasHead, "exactly ten lines: all of them")
    }

    @Test func theDaemonsCutStaysOnTop() {
        let s = ToolOutputSlice(Self.output(200), cut: 160)
        #expect(s.cut == 160 && s.hidden == 190 && s.total == 200)
        let all = ToolOutputSlice(Self.output(200), cut: 160, all: true)
        #expect(all.cut == 160 && all.hidden == 0 && all.hasHead, "“… 160 lines cut” stays after Show all")
    }

    @Test func linesDropCarriageReturnsAndTrailingBlanks() {
        #expect(ToolOutputSlice.lines("a\r\nb\r\n\n  \n") == ["a", "b"])
        #expect(ToolOutputSlice.lines("\nfirst") == ["", "first"], "a blank first line stays: it is output")
        #expect(ToolOutputSlice.lines("") == [])
        #expect(ToolOutputSlice("\n\n").isEmpty)
    }

    // MARK: Bare URLs

    @Test func findsBareURLs() {
        let m = BareURLs.find(in: "See https://sulky.io/docs and http://a.io.")
        #expect(m.map(\.url) == ["https://sulky.io/docs", "http://a.io"])
        #expect(m.first?.start == 4 && m.first?.count == 21)
    }

    @Test func sentencePunctuationIsNotPartOfTheURL() {
        #expect(BareURLs.find(in: "Done: https://a.io/x, then https://b.io/y; ok?").map(\.url) == ["https://a.io/x", "https://b.io/y"])
        #expect(BareURLs.find(in: "Really https://a.io/x!").map(\.url) == ["https://a.io/x"])
        #expect(BareURLs.find(in: "“https://a.io/q”").map(\.url) == ["https://a.io/q"])
    }

    @Test func bracketsStayOnlyWhenBalanced() {
        #expect(BareURLs.find(in: "(see https://a.io/x).").map(\.url) == ["https://a.io/x"])
        #expect(BareURLs.find(in: "https://en.wikipedia.org/wiki/Swift_(language)").map(\.url) == ["https://en.wikipedia.org/wiki/Swift_(language)"])
        #expect(BareURLs.find(in: "[https://a.io/x]").map(\.url) == ["https://a.io/x"])
    }

    @Test func noURLWithoutAHostOrInsideAWord() {
        #expect(BareURLs.find(in: "https:// and http://.").isEmpty)
        #expect(BareURLs.find(in: "xhttps://a.io").isEmpty)
        #expect(BareURLs.find(in: "no links here").isEmpty)
        #expect(BareURLs.find(in: "HTTPS://A.IO/Path").map(\.url) == ["HTTPS://A.IO/Path"])
    }

    @Test func countsCharactersNotBytes() {
        let m = BareURLs.find(in: "Grüße 👋🏽 https://a.io")
        #expect(m.first?.start == 8 && m.first?.count == 12)
    }

    @Test func thoughtsLoseTheirBlankLines() {
        #expect(ThoughtText.trimmed("\n\n**Starting check**\n\nI look.\n") == "**Starting check**\n\nI look.")
        #expect(ThoughtText.trimmed("\n\n  ").isEmpty)
    }
}
