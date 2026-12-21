import Foundation
import SulkyKit
import Testing

/// The tree's markers and listings: the build computes the diff's files
/// by path, the changed files under each directory and each folder's
/// listing once, so a row costs one lookup. These check the caches answer
/// what a scan of the repo's numstat would – in both scopes, with deleted
/// files, copy_files, untracked files and the Changed lens.
struct FileTreeTests {
    static let repo = WorkspaceRepo(repoId: "web", path: "/w/web")

    static let diffs = [RepoDiff(repo: "web", path: "/w/web", branch: "sulky/x", base: "main",
                                 untracked: ["src/new.ts"],
                                 numstat: [
                                     FileStat(path: "src/cart/tax.ts", added: 6, deleted: 4, status: "M"),
                                     FileStat(path: "src/cart/total.ts", added: 1, deleted: 0, status: "A"),
                                     FileStat(path: "src/gone.ts", added: 0, deleted: 3, status: "D"),
                                     FileStat(path: "src/new.ts", added: 2, deleted: 0, status: "?", uncommitted: true),
                                     FileStat(path: "README.md", added: 1, deleted: 1, status: "M"),
                                     FileStat(path: "a", added: 1, deleted: 0, status: "M"),
                                     FileStat(path: "a/b", added: 1, deleted: 0, status: "M"),
                                 ],
                                 copyFiles: ["src/cart/tax.ts"])]

    static let children: [String: [FileEntry]] = [
        FileTree.key("/w/web", ""): [
            FileEntry(name: "src", path: "src", dir: true),
            FileEntry(name: "README.md", path: "README.md"),
        ],
        FileTree.key("/w/web", "src"): [
            FileEntry(name: "cart", path: "src/cart", dir: true),
            FileEntry(name: "keep.ts", path: "src/keep.ts"),
            FileEntry(name: "new.ts", path: "src/new.ts", status: "?"),
        ],
        FileTree.key("/w/web", "src/cart"): [
            FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M"),
            FileEntry(name: "total.ts", path: "src/cart/total.ts", status: "A"),
        ],
    ]

    /// The counts per directory, as a scan of the numstat would give: a
    /// file named like a directory does not count under it.
    @Test func changedCountPerDirectory() {
        let tree = FileTree(repos: [Self.repo], diffs: Self.diffs)
        #expect(tree.changedCount(Self.repo, under: "") == 7)
        #expect(tree.changedCount(Self.repo, under: "src") == 4)
        #expect(tree.changedCount(Self.repo, under: "src/cart") == 2)
        #expect(tree.changedCount(Self.repo, under: "src/cart/tax.ts") == 0, "a file is not a directory")
        #expect(tree.changedCount(Self.repo, under: "a") == 1, "the file “a” is not under “a/”")
        #expect(tree.changedCount(Self.repo, under: "nowhere") == 0)
    }

    /// The letters and the stats of the rows, from the build's facts; the
    /// deleted file joins its folder's listing, the listing sorts.
    @Test func lettersAndStats() throws {
        let tree = FileTree(repos: [Self.repo], diffs: Self.diffs, children: Self.children,
                            expanded: [FileTree.key("/w/web", ""), FileTree.key("/w/web", "src"), FileTree.key("/w/web", "src/cart")])
        let rows = tree.visibleRows
        func node(_ p: String) throws -> FileTree.Node { try #require(rows.first { $0.path == p }, "\(p) in the tree") }
        #expect(tree.letter(try node("src/cart/tax.ts")) == "copy", "copy_files win over the stat")
        #expect(tree.letter(try node("src/cart/total.ts")) == "A")
        #expect(tree.letter(try node("src/gone.ts")) == "D", "a committed deletion is listed")
        #expect(tree.letter(try node("src/new.ts")) == "U")
        #expect(tree.letter(try node("README.md")) == "M")
        #expect(tree.stat(try node("src/cart/tax.ts"))?.added == 6)
        #expect(tree.stat(try node("src/gone.ts"))?.deleted == 3)
        #expect(tree.stat(try node("src/keep.ts")) == nil, "an unchanged file has no stat")
        #expect(rows.map(\.path) == ["", "src", "src/cart", "src/cart/tax.ts", "src/cart/total.ts",
                                      "src/gone.ts", "src/keep.ts", "src/new.ts", "README.md"])
    }

    /// The scope is a build input: changing it rebuilds the facts, as the
    /// Uncommitted scope's letters and counts say.
    @Test func scopeChangeRebuilds() throws {
        var tree = FileTree(repos: [Self.repo], diffs: Self.diffs, children: Self.children,
                            expanded: [FileTree.key("/w/web", ""), FileTree.key("/w/web", "src"), FileTree.key("/w/web", "src/cart")])
        tree.scope = .uncommitted
        #expect(tree.changedCount(Self.repo, under: "") == 1)
        #expect(tree.changedCount(Self.repo, under: "src") == 1)
        #expect(tree.changedCount(Self.repo, under: "src/cart") == 0)
        let rows = tree.visibleRows
        let new = try #require(rows.first { $0.path == "src/new.ts" })
        #expect(tree.letter(new) == "U", "the listing's status says it")
        #expect(tree.stat(new)?.uncommitted == true)
        let keep = try #require(rows.first { $0.path == "src/keep.ts" })
        #expect(tree.letter(keep).isEmpty, "a listing without a status has no letter")
        // The listings go back to the daemon's order, without the deleted
        // file the base scope appends.
        #expect(tree.entries(Self.repo, dir: "src").map(\.path) == ["src/cart", "src/keep.ts", "src/new.ts"])
    }

    /// The Changed lens shows only what holds or is a change; the build's
    /// per-directory counts and letters decide.
    @Test func changedLensShowsOnlyChanges() {
        var tree = FileTree(repos: [Self.repo], diffs: Self.diffs, changedOnly: true, children: Self.children,
                            expanded: [FileTree.key("/w/web", ""), FileTree.key("/w/web", "src"), FileTree.key("/w/web", "src/cart")])
        #expect(tree.visibleRows.map(\.path) == ["", "src", "src/cart", "src/cart/tax.ts", "src/cart/total.ts",
                                                "src/gone.ts", "src/new.ts", "README.md"])
        tree.changedOnly = false
        #expect(tree.visibleRows.contains { $0.path == "src/keep.ts" }, "the unchanged file comes back")
    }

    /// A folder holding nothing but one folder shows as one row with it;
    /// the build's listings answer `soleFolder` and the compaction.
    @Test func soleFolderAndCompaction() {
        let children: [String: [FileEntry]] = [
            FileTree.key("/w/web", ""): [FileEntry(name: "src", path: "src", dir: true)],
            FileTree.key("/w/web", "src"): [FileEntry(name: "cart", path: "src/cart", dir: true)],
            FileTree.key("/w/web", "src/cart"): [FileEntry(name: "tax.ts", path: "src/cart/tax.ts")],
        ]
        let tree = FileTree(repos: [Self.repo], diffs: [], children: children, expanded: [FileTree.key("/w/web", ""), FileTree.key("/w/web", "src/cart")])
        #expect(tree.soleFolder(Self.repo, dir: "src")?.path == "src/cart")
        #expect(tree.soleFolder(Self.repo, dir: "") == nil, "the root is not a folder's child")
        #expect(tree.visibleRows.map(\.name) == ["web", "src/cart", "tax.ts"])
        #expect(tree.visibleRows[1].merged == [FileTree.key("/w/web", "src")])
    }
}