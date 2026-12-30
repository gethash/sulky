import Foundation
import SulkyKit
import Testing

/// Paths an agent names with the daemon on another machine (board 301):
/// a file link inside a repo opens the file tab, every other path is
/// inert, web links and a local daemon stay as they were.
struct DaemonFilesTests {
    let remote = DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop", "/home/berk/w/shop/vendor/lib", "/home/berk/w/api"])

    @Test func aLocalDaemonChangesNothing() {
        let local = DaemonFiles()
        #expect(local.link(URL(string: "file:///home/berk/w/shop/a.ts")!) == .asBefore)
        #expect(local.link(URL(string: "/tmp/x.md")!) == .asBefore)
        #expect(!local.imageIsElsewhere("/tmp/cart-after.png"))
    }

    @Test func webLinksOpenAsBefore() {
        #expect(remote.link(URL(string: "https://example.com/a")!) == .asBefore)
        #expect(remote.link(URL(string: "mailto:a@b.c")!) == .asBefore)
    }

    @Test func aFileInsideARepoOpensItsTab() {
        #expect(remote.link(URL(string: "/home/berk/w/shop/src/cart/tax.ts")!) == .open(root: "/home/berk/w/shop", path: "src/cart/tax.ts"))
        #expect(remote.link(URL(string: "file:///home/berk/w/api/main.go#L10")!) == .open(root: "/home/berk/w/api", path: "main.go"))
        // Percent-encoding is the URL's, not the path's.
        #expect(remote.link(URL(string: "/home/berk/w/shop/a%20b.md")!) == .open(root: "/home/berk/w/shop", path: "a b.md"))
        // The deepest repo holds a file of a nested one.
        #expect(remote.link(URL(string: "/home/berk/w/shop/vendor/lib/x.c")!) == .open(root: "/home/berk/w/shop/vendor/lib", path: "x.c"))
    }

    @Test func everyOtherPathIsInert() {
        #expect(remote.link(URL(string: "/home/berk/notes/rounding.md")!) == .inert)
        #expect(remote.link(URL(string: "file:///tmp/cart-after.png")!) == .inert)
        // A root itself, a sibling named like a root, a climb out of one.
        #expect(remote.link(URL(string: "/home/berk/w/shop")!) == .inert)
        #expect(remote.link(URL(string: "/home/berk/w/shop-old/a.ts")!) == .inert)
        #expect(remote.link(URL(string: "/home/berk/w/shop/../secret/a")!) == .inert)
        // Relative and home paths: no root to resolve them against.
        #expect(remote.link(URL(string: "src/cart/tax.ts")!) == .inert)
        #expect(remote.link(URL(string: "~/notes.md")!) == .inert)
    }

    @Test func imagesOnTheDaemonsMachineAreNeverRead() {
        #expect(remote.imageIsElsewhere("/tmp/cart-after.png"))
        #expect(remote.imageIsElsewhere("file:///tmp/cart-after.png"))
        #expect(!remote.imageIsElsewhere("https://example.com/a.png"))
        #expect(!remote.imageIsElsewhere("docs/cart-totals.png"))
    }

    @Test func locateResolvesDotsAndSlashes() {
        #expect(DaemonFiles.locate("/w//a/./b/../c.ts", in: ["/w/a/"])?.path == "c.ts")
        #expect(DaemonFiles.locate("relative", in: ["/w"]) == nil)
        #expect(DaemonFiles.locate("/a", in: ["/"]) == nil)
    }
}
