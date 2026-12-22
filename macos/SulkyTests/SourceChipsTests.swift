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

    /// The memo, keyed by the entry's seq: the same seq and text return the
    /// cached parse; a changed text or streaming flag re-parses and replaces
    /// the seq's entry. The split itself is SourcesTests' (SulkyCoreTests).
    @Test func theMemoKeepsTheParseUntilTheTextOrFlagChanges() throws {
        // Same seq and text: the cached parse comes back.
        let first = try #require(CitedText.split(Self.cited, seq: 1))
        #expect(Self.text(first.body) == "Antonelli is the 2026 champion.")
        #expect(first.sources.map(\.displayHost) == ["de.wikipedia.org", "de.motorsport.com"])
        let again = try #require(CitedText.split(Self.cited, seq: 1))
        #expect(again.body == first.body && again.sources == first.sources)
        // A changed text re-parses: the seq's entry is replaced, not kept.
        let grown = try #require(CitedText.split("Done.\n\nSources:\n- [A](https://a.example.com)\n- [B](https://b.example.com)", seq: 1))
        #expect(grown.sources.map(\.displayHost) == ["a.example.com", "b.example.com"])
        // The same text without the streaming flag parses to nil (a half item).
        let half = "Done.\n\nSources:\n- [A](https://a.example.com)\n- [B](https://b.exa"
        #expect(CitedText.split(half, seq: 1) == nil)
        // The streaming flag re-parses: the half-written list is cut while it streams.
        let streaming = try #require(CitedText.split(half, streaming: true, seq: 1))
        #expect(streaming.sources.map(\.displayHost) == ["a.example.com"])
        // A message that ends in no sources caches nil too.
        #expect(CitedText.split("Just words, and [a link](https://example.com) inside.", seq: 2) == nil)
        #expect(CitedText.split("Just words, and [a link](https://example.com) inside.", seq: 2) == nil)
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
