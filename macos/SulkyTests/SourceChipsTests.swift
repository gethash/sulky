import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The sources an agent cites at the end of its answer, as chips in the
/// transcript; the tests run in English and never reach the network.
struct SourceChipsTests {
    static let cited = """
    Antonelli is the 2026 champion.

    **Sources:**
    - [Formel-1-Weltmeisterschaft 2026](https://de.wikipedia.org/wiki/Formel-1-Weltmeisterschaft_2026)
    - [Kimi Antonelli ist Weltmeister](https://de.motorsport.com/f1/news/antonelli/3456307/)
    """

    /// The body's words, when it is one paragraph.
    static func text(_ blocks: [MessageBlock]) -> String? {
        guard blocks.count == 1, case .text(let a) = blocks[0] else { return nil }
        return String(a.characters)
    }

    @Test func messageSplitsOnce() throws {
        let p = try #require(CitedText.split(Self.cited))
        #expect(Self.text(p.body) == "Antonelli is the 2026 champion.")
        #expect(p.sources.map(\.displayHost) == ["de.wikipedia.org", "de.motorsport.com"])
        #expect(Sources.tileLetter(host: p.sources[1].host) == "M")
        #expect(CitedText.split("Just words, and [a link](https://example.com) inside.") == nil)
        // the body keeps its Markdown
        let bold = try #require(CitedText.split("**Done.**\n\nSources:\n- [A](https://a.example.com)"))
        #expect(Self.text(bold.body) == "Done.")
    }

    /// While tests run the store neither fetches nor reads its cache: the
    /// chips show their letter tiles.
    @Test func noFetchInTests() {
        #expect(FaviconStore.shared.icon(for: "de.wikipedia.org") == nil)
        #expect(FaviconStore.shared.icons.isEmpty)
    }

    /// An icon fresh in the disk cache shows on the chip's first frame, not
    /// after a load (no letter tile flashing first). A fresh hit means no
    /// fetch: nothing reaches the network.
    @Test func cachedIconAtOnce() throws {
        let folder = URL(filePath: NSTemporaryDirectory()).appending(path: "favicons-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let image = NSImage(size: NSSize(width: 16, height: 16), flipped: false) { r in
            NSColor.red.setFill()
            r.fill()
            return true
        }
        let tiff = try #require(image.tiffRepresentation)
        let png = try #require(NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]))
        try png.write(to: folder.appending(path: "cached.example.com.icon"))
        let store = FaviconStore(enabled: true, folder: folder)
        #expect(store.icon(for: "cached.example.com") != nil)
        // again from memory
        #expect(store.icon(for: "cached.example.com") != nil)
        // a store that is off reads no cache
        let off = FaviconStore(enabled: false, folder: folder)
        #expect(off.icon(for: "cached.example.com") == nil)
    }

    /// While a turn runs the agent's last message streams: its sources
    /// list is cut before it completes; a finished message keeps raw text.
    @Test func streamingMessage() throws {
        let half = "Done.\n\nSources:\n- [A](https://a.example.com)\n- [B](https://b.exa"
        let p = try #require(CitedText.split(half, streaming: true))
        #expect(Self.text(p.body) == "Done.")
        #expect(p.sources.map(\.displayHost) == ["a.example.com"])
        #expect(CitedText.split(half) == nil)
        let heading = try #require(CitedText.split("Done.\n\nSources:", streaming: true))
        #expect(heading.sources.isEmpty)
        #expect(CitedText.split("Done.\n\nSources:") == nil)

        let msg = Entry(seq: 5, kind: "message", text: half)
        let usage = Entry(seq: 6, kind: "usage", text: "tokens")
        let tool = Entry(seq: 7, kind: "tool_call", text: "Read x")
        #expect(TranscriptBlock.streaming([.message(msg)], running: true) == 5)
        #expect(TranscriptBlock.streaming([.message(msg), .other(usage)], running: true) == 5)
        #expect(TranscriptBlock.streaming([.message(msg)], running: false) == nil)
        #expect(TranscriptBlock.streaming([.message(msg), .tools([tool], trail: .none)], running: true) == nil)
        #expect(TranscriptBlock.streaming([], running: true) == nil)
    }

    /// A name that resolves into this machine is refused by its address
    /// (no network needed: localhost resolves locally).
    @Test func privateAddressesRefused() {
        #expect(!FaviconStore.resolvesPublic("localhost"))
        #expect(!FaviconStore.resolvesPublic("127.0.0.1"))
    }

    /// Every source shows, as chips that wrap; a long domain stops the
    /// chip at 240 pt.
    @Test func chipsRender() {
        let sources = (1...7).map { SourceLink(title: "Source \($0)", url: URL(string: "https://s\($0).example.com/page")!) }
        let wide = NSHostingView(rootView: SourceChips(sources: sources).frame(width: 600))
        wide.layout()
        // the head and two lines of 24 pt chips
        #expect(wide.fittingSize.height > 60)
        #expect(wide.fittingSize.height < 100)
        let narrow = NSHostingView(rootView: SourceChips(sources: sources).frame(width: 150))
        narrow.layout()
        // one chip per line: seven lines
        #expect(narrow.fittingSize.height > 7 * 24 + 6 * 6)
        let long = SourceLink(title: "Long", url: URL(string: "https://a-very-long-subdomain.of-a-very-long-domain-name.example.com/x")!)
        let one = NSHostingView(rootView: SourceChips(sources: [long]))
        one.layout()
        #expect(one.fittingSize.width <= SourceChip.maxWidth + 0.5)
        #expect(one.fittingSize.width > 200)
        #expect(String(localized: "Sources · \(7)") == "Sources · 7")
    }
}
