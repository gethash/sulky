import Foundation
import SulkyKit
import Testing

/// The sources list at the end of an agent's answer, and what the app may
/// fetch for their icons.
struct SourcesTests {
    static let answer = """
    **Kimi Antonelli** ist Formel-1-Weltmeister 2026.

    Sources:
    - [Formel-1-Weltmeisterschaft 2026](https://de.wikipedia.org/wiki/Formel-1-Weltmeisterschaft_2026)
    - [Antonelli krönt sich](https://www.sportschau.de/motorsport/formel1/antonelli-100.html)
    """

    @Test func headedList() throws {
        let s = try #require(Sources.split(Self.answer))
        #expect(s.body == "**Kimi Antonelli** ist Formel-1-Weltmeister 2026.")
        #expect(s.sources.map(\.title) == ["Formel-1-Weltmeisterschaft 2026", "Antonelli krönt sich"])
        #expect(s.sources.map(\.host) == ["de.wikipedia.org", "www.sportschau.de"])
        #expect(s.sources.map(\.displayHost) == ["de.wikipedia.org", "sportschau.de"])
        #expect(s.sources[0].url.absoluteString == "https://de.wikipedia.org/wiki/Formel-1-Weltmeisterschaft_2026")
    }

    @Test func headingVariants() {
        for heading in ["Sources:", "Sources", "**Sources:**", "**Sources**:", "## Sources", "### Quellen:", "Quellen:", "References:", "__References__", "*Quellen*:"] {
            let s = Sources.split("Text.\n\n\(heading)\n- [A](https://a.example.com/x)")
            #expect(s?.body == "Text.", "heading \(heading)")
            #expect(s?.sources.count == 1, "heading \(heading)")
        }
        // not a sources heading: one item alone stays inline
        #expect(Sources.split("Text.\n\nSee also:\n- [A](https://a.example.com/x)") == nil)
        #expect(Sources.split("Text.\n\n####### Sources\n- [A](https://a.example.com/x)") == nil)
    }

    @Test func markersAndUnheaded() throws {
        let text = "Here is what I found.\n\n1. [One](https://one.example.org)\n2) [Two](https://two.example.org/)\n\n* [Three](http://three.example.org/a)\n+ [Four](<https://four.example.org/b>)\n\n"
        let s = try #require(Sources.split(text))
        #expect(s.body == "Here is what I found.")
        #expect(s.sources.map(\.title) == ["One", "Two", "Three", "Four"])
        #expect(s.sources[3].url.absoluteString == "https://four.example.org/b")
        // two items without a heading are enough, one is not
        #expect(Sources.split("Look:\n- [A](https://a.example.com)")?.sources == nil)
        // a message that is only sources: an empty body
        #expect(Sources.split("Sources:\n- [A](https://a.example.com)")?.body == "")
        // CRLF line ends
        #expect(Sources.split("Body\r\n\r\nSources:\r\n- [A](https://a.example.com)\r\n")?.body == "Body")
    }

    @Test func whatStaysInline() {
        // a list in the middle
        #expect(Sources.split("Sources:\n- [A](https://a.example.com)\n- [B](https://b.example.com)\n\nThat is all.") == nil)
        // words beside a link
        #expect(Sources.split("Sources:\n- [A](https://a.example.com) – the official site\n- [B](https://b.example.com)") == nil)
        #expect(Sources.split("x\n- see [A](https://a.example.com)\n- [B](https://b.example.com)") == nil)
        // two links on a line
        #expect(Sources.split("Sources:\n- [A](https://a.example.com) [B](https://b.example.com)") == nil)
        // a mixed list: earlier items are not links
        #expect(Sources.split("Steps:\n- run the tests\n- [A](https://a.example.com)\n- [B](https://b.example.com)") == nil)
        #expect(Sources.split("- Step\n  - [A](https://a.example.com)\n  - [B](https://b.example.com)") == nil)
        // not http(s)
        #expect(Sources.split("Changed:\n- [main.go](internal/main.go)\n- [x.go](x.go)") == nil)
        #expect(Sources.split("Sources:\n- [A](file:///etc/hosts)") == nil)
        #expect(Sources.split("Sources:\n- [A](https://a.example.com)\n- [B](mailto:b@example.com)") == nil)
        // inside an open code fence
        #expect(Sources.split("```\n- [A](https://a.example.com)\n- [B](https://b.example.com)") == nil)
        // a link title in the target
        #expect(Sources.split("Sources:\n- [A](https://a.example.com \"Title\")") == nil)
        // plain text, an inline link
        #expect(Sources.split("See [A](https://a.example.com).") == nil)
        #expect(Sources.split("") == nil)
    }

    @Test func titlesAndTargets() throws {
        let s = try #require(Sources.split("""
        Sources:
        - [Foo (band)](https://en.wikipedia.org/wiki/Foo_(band))
        - [\\[RFC\\] 9110](https://www.rfc-editor.org/rfc/rfc9110)
        - [**Bold title**](https://bold.example.com)
        - [](https://www.empty.example.com/page)
        """))
        #expect(s.sources.map(\.title) == ["Foo (band)", "[RFC] 9110", "Bold title", "empty.example.com"])
        #expect(s.sources[0].url.absoluteString == "https://en.wikipedia.org/wiki/Foo_(band)")
    }

    /// Every prefix of an answer as it streams: once the heading stands,
    /// no line of the sources list shows raw in the body, and the sources
    /// only grow.
    @Test func streamingNeverShowsTheListRaw() throws {
        let text = Self.answer
        let heading = try #require(text.range(of: "Sources:"))
        let from = text.distance(from: text.startIndex, to: heading.upperBound)
        var seen = 0
        for n in from...text.count {
            let s = try #require(Sources.split(String(text.prefix(n)), streaming: true), "prefix \(n)")
            #expect(s.body == "**Kimi Antonelli** ist Formel-1-Weltmeister 2026.", "prefix \(n)")
            #expect(s.sources.count >= seen, "prefix \(n)")
            seen = s.sources.count
        }
        #expect(seen == 2)
        // before the heading: the body streams as text
        #expect(Sources.split(String(text.prefix(20)), streaming: true) == nil)
        // a finished answer splits the same either way
        #expect(Sources.split(text, streaming: true) == Sources.split(text))
    }

    @Test func streamingCuts() throws {
        // only the heading so far, with or without its line end
        for t in ["Body.\n\nSources:", "Body.\n\nSources:\n", "Body.\n\n**Quellen:**\n\n", "Body.\n\n## References"] {
            let s = try #require(Sources.split(t, streaming: true), "\(t)")
            #expect(s.body == "Body.", "\(t)")
            #expect(s.sources.isEmpty, "\(t)")
        }
        // the first item half written under the heading
        for half in ["-", "- ", "1.", "2)", "- [", "- [Formel", "- [Title]", "- [Title](", "- [Title](h", "- [Title](https://exa",
                     "* [A \\] b](https://x.org/a", "- [Foo (band)](https://en.wikipedia.org/wiki/Foo_(band", "- [A](<https://a.example"] {
            let s = try #require(Sources.split("Body.\n\nSources:\n\(half)", streaming: true), "\(half)")
            #expect(s.body == "Body.", "\(half)")
            #expect(s.sources.isEmpty, "\(half)")
        }
        // a later item half written: the finished ones show
        let later = try #require(Sources.split("Body.\n\nSources:\n- [A](https://a.example.com)\n\n- [B](https://b.exa", streaming: true))
        #expect(later.body == "Body.")
        #expect(later.sources.map(\.title) == ["A"])
        // without a heading: two finished items, or one and a half that reached its URL
        #expect(Sources.split("Body.\n- [A](https://a.example.com)\n- [B](https://b.example.com)\n- [C", streaming: true)?.sources.count == 2)
        let one = try #require(Sources.split("Body.\n- [A](https://a.example.com)\n- [B](https://b.ex", streaming: true))
        #expect(one.body == "Body.")
        #expect(one.sources.count == 1)
        // CRLF
        #expect(Sources.split("Body.\r\n\r\nSources:\r\n- [A](https://a.exa", streaming: true)?.body == "Body.")
        // a finished message keeps a lone heading and a half item as text
        #expect(Sources.split("Body.\n\nSources:") == nil)
        #expect(Sources.split("Body.\n\nSources:\n- [A](https://a.exa") == nil)
    }

    /// While streaming, nothing is cut without a sources context, and
    /// what cannot become a link-only item stays text.
    @Test func streamingKeepsOrdinaryText() {
        for t in [
            "Body.\n- [",                                              // no heading, no items: a lone "- [" is text
            "Body.\n- [Title](https://a.exa",                          // one half item alone
            "Look:\n- [A](https://a.example.com)\n- [",                // one item and a half without its URL yet
            "Look:\n- [A](https://a.example.com)\n-",                  // one item and a bare marker
            "Steps:\n- run it\n- [A](https://a.exa",                   // a mixed list
            "Sources:\n- [ ] check the docs",                          // a task box
            "Sources:\n- [x] done",
            "Sources:\n- [A](https://a.example.com) the site",         // words after the link
            "Sources:\n- [A](https://a.example.com \"T",               // a title in the target
            "Sources:\n- [A](file:///etc",                             // another scheme
            "Sources:\n- [A](mailto:a@",
            "Sources:\n- [A](internal/main.go",
            "Sources:\n- [A](ftp",
            "Sources:\n- see [A](https://a.exa",                       // words before the link
            "```\nSources:\n- [A](https://a.exa",                      // inside an open fence
            "```\nSources:",
            "Sources:\nThey say",                                      // text after the heading
            "Just words.",
            "Ends with a link [A](https://a.exa",
            "",
            "   \n\n",
        ] {
            #expect(Sources.split(t, streaming: true) == nil, "\(t)")
        }
        // a fence closed before the list is fine
        #expect(Sources.split("```\ncode\n```\nSources:\n- [A](https://a.exa", streaming: true)?.body == "```\ncode\n```")
        // what finished messages leave inline stays inline while streaming
        for t in ["Sources:\n- [A](https://a.example.com)\n- [B](https://b.example.com)\n\nThat is all.",
                  "Sources:\n- [A](https://a.example.com) [B](https://b.example.com)",
                  "Steps:\n- run the tests\n- [A](https://a.example.com)\n- [B](https://b.example.com)",
                  "```\n- [A](https://a.example.com)\n- [B](https://b.example.com)",
                  "Look:\n- [A](https://a.example.com)"] {
            #expect(Sources.split(t, streaming: true) == nil, "\(t)")
        }
    }

    @Test func tileLetters() {
        #expect(Sources.tileLetter(host: "de.motorsport.com") == "M")
        #expect(Sources.tileLetter(host: "www.sportschau.de") == "S")
        #expect(Sources.tileLetter(host: "news.bbc.co.uk") == "B")
        #expect(Sources.tileLetter(host: "example.com.au") == "E")
        #expect(Sources.tileLetter(host: "localhost") == "L")
        #expect(Sources.tileLetter(host: "9gag.com") == "9")
        #expect(Sources.tileLetter(host: "") == "?")
        #expect(Sources.displayHost("WWW.Example.COM") == "example.com")
        #expect(Sources.displayHost("www.") == "www.")
    }

    @Test func whichHostsMayBeFetched() {
        for ok in ["de.wikipedia.org", "www.sportschau.de", "motorsport.com", "xn--bcher-kva.example"] {
            #expect(Favicons.mayFetch(host: ok), "\(ok)")
        }
        for no in ["", "localhost", "intranet", "printer.local", "app.localhost", "db.internal", "nas.home.arpa", "router.lan",
                   "127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.1.1", "8.8.8.8", "[::1]", "::1", "fe80::1", "a b.com", "evil.com:8080"] {
            #expect(!Favicons.mayFetch(host: no), "\(no)")
        }
        #expect(Favicons.iconURL(host: "Motorsport.com")?.absoluteString == "https://motorsport.com/favicon.ico")
        #expect(Favicons.pageURL(host: "motorsport.com")?.absoluteString == "https://motorsport.com/")
        #expect(Favicons.iconURL(host: "localhost") == nil)
        #expect(Favicons.mayRequest(URL(string: "https://cdn.example.com/i.png")!))
        #expect(!Favicons.mayRequest(URL(string: "http://cdn.example.com/i.png")!))
        #expect(!Favicons.mayRequest(URL(string: "https://cdn.example.com:8443/i.png")!))
        #expect(!Favicons.mayRequest(URL(string: "https://192.168.0.2/i.png")!))
        #expect(!Favicons.mayRequest(URL(string: "data:image/png;base64,AAAA")!))
    }

    /// A public name that resolves into the person's network is refused
    /// by its address.
    @Test func whichAddressesArePublic() {
        func v4(_ s: String) -> [UInt8] { s.split(separator: ".").map { UInt8($0)! } }
        func v6(_ groups: [UInt16]) -> [UInt8] { groups.flatMap { [UInt8($0 >> 8), UInt8($0 & 0xff)] } }
        for ok in ["8.8.8.8", "1.1.1.1", "185.15.59.224", "100.63.0.1", "172.15.0.1", "172.32.0.1", "192.169.0.1", "198.20.0.1"] {
            #expect(Favicons.isPublic(address: v4(ok)), "\(ok)")
        }
        for no in ["0.0.0.0", "10.1.2.3", "127.0.0.1", "100.64.0.1", "169.254.169.254", "172.16.0.1", "172.31.255.255",
                   "192.168.1.1", "192.0.2.1", "198.18.0.1", "198.51.100.7", "203.0.113.9", "224.0.0.1", "255.255.255.255"] {
            #expect(!Favicons.isPublic(address: v4(no)), "\(no)")
        }
        #expect(Favicons.isPublic(address: v6([0x2a00, 0x1450, 0x4001, 0x82a, 0, 0, 0, 0x200e])))
        #expect(Favicons.isPublic(address: v6([0, 0, 0, 0, 0, 0xffff, 0x0808, 0x0808])))        // ::ffff:8.8.8.8
        for no in [[0, 0, 0, 0, 0, 0, 0, 0], [0, 0, 0, 0, 0, 0, 0, 1], [0xfd12, 0x3456, 0, 0, 0, 0, 0, 1],
                   [0xfe80, 0, 0, 0, 0, 0, 0, 1], [0xff02, 0, 0, 0, 0, 0, 0, 1], [0x2001, 0xdb8, 0, 0, 0, 0, 0, 1],
                   [0, 0, 0, 0, 0, 0xffff, 0xc0a8, 0x0101],                                    // ::ffff:192.168.1.1
                   [0x64, 0xff9b, 0, 0, 0, 0, 0x0a00, 0x0001]] as [[UInt16]] {                   // NAT64 of 10.0.0.1
            #expect(!Favicons.isPublic(address: v6(no)), "\(no)")
        }
        #expect(!Favicons.isPublic(address: []))
    }

    @Test func freshness() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        #expect(Favicons.isFresh(savedAt: now.addingTimeInterval(-6 * 24 * 3600), found: true, now: now))
        #expect(!Favicons.isFresh(savedAt: now.addingTimeInterval(-8 * 24 * 3600), found: true, now: now))
        #expect(Favicons.isFresh(savedAt: now.addingTimeInterval(-23 * 3600), found: false, now: now))
        #expect(!Favicons.isFresh(savedAt: now.addingTimeInterval(-25 * 3600), found: false, now: now))
        #expect(!Favicons.isFresh(savedAt: now.addingTimeInterval(60), found: true, now: now))
        #expect(Favicons.cacheKey(host: "De.Motorsport.com") == "de.motorsport.com")
        #expect(Favicons.cacheKey(host: "a/../b") == "a_.._b")
    }

    @Test func iconLinksFromTheHead() {
        let base = URL(string: "https://de.motorsport.com/")!
        let html = """
        <!doctype html><html><head>
        <!-- <link rel="icon" href="/commented.png"> -->
        <meta charset=utf-8>
        <link rel="mask-icon" href="/mask.svg" color="#000">
        <link rel="apple-touch-icon" sizes="180x180" href="/apple.png">
        <link rel="icon" type="image/svg+xml" href="/icon.svg">
        <LINK REL='shortcut icon' HREF='//static.example.com/fav.ico?v=1&amp;x=2'>
        <link href="/icon-16.png" rel="icon" sizes="16x16" />
        <link rel=icon href=/icon-32.png sizes=32x32>
        <link rel="icon" href="http://insecure.example.com/i.png">
        <link rel="icon" href="https://10.0.0.1/i.png">
        <link rel="stylesheet" href="/x.css">
        </head><body><link rel="icon" href="/body.png"></body></html>
        """
        #expect(Favicons.iconLinks(html: html, base: base).map(\.absoluteString) == [
            "https://de.motorsport.com/icon-32.png",
            "https://static.example.com/fav.ico?v=1&x=2",
            "https://de.motorsport.com/icon-16.png",
            "https://de.motorsport.com/apple.png",
            "https://de.motorsport.com/icon.svg",
        ])
        // <base href> moves relative links
        let based = "<head><base href=\"https://cdn.example.net/site/\"><link rel=\"icon\" href=\"fav.png\"></head>"
        #expect(Favicons.iconLinks(html: based, base: base).map(\.absoluteString) == ["https://cdn.example.net/site/fav.png"])
        #expect(Favicons.iconLinks(html: "<html><body>no head</body>", base: base).isEmpty)
        #expect(Favicons.iconLinks(html: "<link rel=\"icon\" href=\"", base: base).isEmpty)
    }

    /// The chips wrap: left to right, 6 pt apart, a new line when the next
    /// would pass the width; one wider than the line stands alone.
    @Test func chipsFlow() {
        let chip = { (w: CGFloat) in CGSize(width: w, height: 24) }
        let f = Sources.flow([chip(100), chip(120), chip(200), chip(80)], width: 340, spacing: 6)
        #expect(f.origins == [CGPoint(x: 0, y: 0), CGPoint(x: 106, y: 0), CGPoint(x: 0, y: 30), CGPoint(x: 206, y: 30)])
        #expect(f.size == CGSize(width: 286, height: 54))
        // exactly the width still fits
        #expect(Sources.flow([chip(167), chip(167)], width: 340, spacing: 6).size == CGSize(width: 340, height: 24))
        let wide = Sources.flow([chip(400), chip(50)], width: 340, spacing: 6)
        #expect(wide.origins == [CGPoint(x: 0, y: 0), CGPoint(x: 0, y: 30)])
        #expect(Sources.flow([], width: 340, spacing: 6).size == .zero)
    }
}
