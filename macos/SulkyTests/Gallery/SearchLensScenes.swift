import SulkyKit
import SwiftUI
@testable import Sulky

/// Search in Files as the files sidebar's fourth lens. “round(” in
/// checkout-v2: 7 hits in 3 files, hit 3 of 7 (total.ts:8) open in the
/// preview; beside it the sidebar alone in its other states.
extension Fixtures {
    /// The preview of web/src/cart/total.ts.
    static let totalFile = FileContent(repo: "web", path: "src/cart/total.ts", size: 690, text: """
    import { round } from '../lib/money'
    import { orderTax } from './tax'
    import type { Cart } from './types'

    /** The order's total: lines exact, discount and tax rounded once. */
    export function orderTotal(cart: Cart): number {
      const sub = cart.items.reduce((s, i) => s + i.price * i.qty, 0)
      const discount = round(cart.coupon?.amount ?? 0, 2)
      const tax = orderTax(cart.items)
      return round(sub - discount + tax, 2)
    }

    /** Per line for the invoice, each rounded for display only. */
    export function invoiceLines(cart: Cart) {
      const lines = cart.items.map((i) => ({
        sku: i.sku,
        net: i.price * i.qty,
      }))
      return lines.map((l) => round(l.net, 2))
    }

    export const CURRENCY = 'EUR'
    """, turns: [LineTurns(from: 7, to: 8, turn: 700, session: "s1"), LineTurns(from: 10, to: 10, turn: 700, session: "s1"),
                 LineTurns(from: 19, to: 19, turn: 400, session: "s1")])

    /// “round(”: 7 results in 3 files.
    static let grepRound7: [GrepHit] = [
        GrepHit(repo: "web", path: "src/cart/tax.ts", line: 12, column: 10, text: "  return round(exact, 2)"),
        GrepHit(repo: "web", path: "src/cart/tax.ts", line: 22, column: 13, text: "    amount: round(exact, 2),"),
        GrepHit(repo: "web", path: "src/cart/total.ts", line: 8, column: 20, text: "  const discount = round(cart.coupon?.amount ?? 0, 2)"),
        GrepHit(repo: "web", path: "src/cart/total.ts", line: 10, column: 10, text: "  return round(sub - discount + tax, 2)"),
        GrepHit(repo: "web", path: "src/cart/total.ts", line: 19, column: 23, text: "  return lines.map((l) => round(l.net, 2))"),
        GrepHit(repo: "web", path: "src/lib/money.ts", line: 4, column: 17, text: "export function round(n: number, d = 2) {"),
        GrepHit(repo: "web", path: "src/lib/money.ts", line: 11, column: 10, text: "  return round(n * 100, 0) / 100"),
    ]

    /// The searches run before in checkout-v2 (nothing typed).
    static let recentRound: [RecentSearch] = [
        RecentSearch(query: "round(", results: 7, files: 3),
        RecentSearch(query: "TAX_ROUNDING", changedOnly: true, results: 1, files: 1),
        RecentSearch(query: "lineTax\\(", regex: true, results: 4, files: 2),
    ]

    /// “tax”, cut off by the daemon at 200: tax.ts open, four files folded.
    static let grepTax200: [GrepHit] = {
        var out = [
            GrepHit(repo: "web", path: "src/cart/tax.ts", line: 4, column: 5, text: "/** tax for one line, exact. */"),
            GrepHit(repo: "web", path: "src/cart/tax.ts", line: 5, column: 20, text: "export function lineTax(item: LineItem): number {"),
            GrepHit(repo: "web", path: "src/cart/tax.ts", line: 10, column: 21, text: "export function orderTax(items: LineItem[]): number {"),
        ]
        out += (0..<28).map { GrepHit(repo: "web", path: "src/cart/tax.ts", line: 12 + $0, column: 9, text: "  const tax\($0) = lineTax(item)") }
        for (repo, path, n) in [("web", "src/cart/tax.test.ts", 46), ("web", "src/cart/total.ts", 12), ("web", "src/cart/rates.ts", 58),
                                ("api", "internal/order/taxes.go", 53)] {
            out += (0..<n).map { GrepHit(repo: repo, path: path, line: 3 + $0, column: 7, text: "  tax := rate * net") }
        }
        return out
    }()

    /// “tax” in file names, as ⌘P ranks them: changed and read first; nine match, the lens shows five.
    static let namesTax: [FileEntry] = [
        FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M", repo: "web", why: "changed", added: 12, deleted: 3, read: true, readTurn: 7),
        FileEntry(name: "tax.test.ts", path: "src/cart/tax.test.ts", status: "A", repo: "web", why: "changed", added: 18),
        FileEntry(name: "taxes.go", path: "internal/order/taxes.go", repo: "api", why: "read", read: true, readTurn: 3),
        FileEntry(name: "tax-rates.json", path: "src/data/tax-rates.json", repo: "web"),
        FileEntry(name: "tax.md", path: "billing/tax.md", repo: "docs"),
        FileEntry(name: "syntax.ts", path: "src/lib/syntax.ts", repo: "web"),
        FileEntry(name: "taxonomy.md", path: "taxonomy.md", repo: "docs"),
        FileEntry(name: "tax_test.go", path: "internal/order/tax_test.go", repo: "api"),
        FileEntry(name: "taxi.svg", path: "public/taxi.svg", repo: "web"),
    ]

    /// A diff of 128 files: pop-up shows “Changes 128”.
    static let manyChanges: [RepoDiff] = [
        RepoDiff(repo: "web", path: "/w/web", numstat: (0..<128).map { FileStat(path: "src/gen/file\($0).ts", added: 1, status: "M") }),
        RepoDiff(repo: "api", path: "/w/api"),
    ]
}

extension Scenes {
    /// A running workspace with the Search lens and an optional file
    /// preview.
    static func searchApp(preview: FileContent? = nil, selection: ClosedRange<Int>? = nil, diff: [RepoDiff] = Fixtures.sidebarDiff,
                          seen: [FileReadInfo] = Fixtures.sidebarSeen) -> AppModel {
        let m = sidebarApp(running: true, lens: .all, diff: diff)
        guard let row = m.selectedRow else { return m }
        let web = row.workspace.repos[0]
        m.files.stage(ref: row.ref, children: Fixtures.browserFiles, seen: SeenFile.list(seen, repos: row.workspace.repos), lens: .all,
                      preview: preview.map { BrowserFile(repo: web, path: $0.path, content: $0) }, selection: selection)
        if let f = m.files.staleFile { m.files.dismiss(f) }
        return m
    }

    /// The Search lens in each sidebar state.
    static func searchSidebar(_ m: AppModel, width: CGFloat = 300, height: CGFloat = 300) -> AnyView {
        AnyView(FilesSidebar()
            .environment(m)
            .frame(width: width, height: height)
            .environment(\.galleryFlat, true))
    }

    static let searchLensScenes: [GalleryScene] = [
        GalleryScene(id: "48e-search", source: .board, title: "⇧⌘F typed “round(”: hit 3 of 7 open in the preview, the hit stays selected",
                     width: 1520, height: 900, window: true) {
            let m = searchApp(preview: Fixtures.totalFile, selection: 8...8)
            m.files.stageGrep("round(", Fixtures.grepRound7, selected: 2, opened: true)
            return mainWindow(m)
        },
        GalleryScene(id: "48e-search-names", source: .board, title: "Typing “tax”: file names first, then contents", width: 300, height: 420) {
            let m = searchApp()
            let folded = Set(Fixtures.grepTax200.map(GrepCursor.file)).subtracting([GrepCursor.file(Fixtures.grepTax200[0])])
            m.files.stageGrep("tax", Fixtures.grepTax200, truncated: true, folded: folded, names: Fixtures.namesTax, selectedName: 0)
            return searchSidebar(m, height: 420)
        },
        GalleryScene(id: "48e-search-recent", source: .board, title: "Nothing typed: recent searches, Clear, × on hover", width: 300, height: 300) {
            let m = searchApp()
            m.files.stageGrep("", [])
            m.files.stageRecent(Fixtures.recentRound, ref: m.files.ref ?? "")
            m.files.recentHover = 1
            return searchSidebar(m)
        },
        GalleryScene(id: "48e-search-none", source: .board, title: "No hits with changed only on: Search All Files", width: 300, height: 300) {
            let m = searchApp()
            m.files.stageGrep("roundTo(", [], changedOnly: true)
            return searchSidebar(m)
        },
        GalleryScene(id: "48e-search-error", source: .board, title: "An error: .* is on and the pattern does not compile", width: 300, height: 300) {
            let m = searchApp()
            m.files.stageGrep("round(", [], error: "git grep: exit status 128: fatal: Unmatched ( or \\(", regex: true)
            return searchSidebar(m)
        },
        GalleryScene(id: "48e-search-narrow", source: .board, title: "Narrow, 260 pt: the options under the field", width: 260, height: 380) {
            let m = searchApp()
            m.files.stageGrep("round(", Fixtures.grepRound7, selected: 2, folded: [GrepCursor.file(Fixtures.grepRound7[5])])
            return searchSidebar(m, width: 260, height: 380)
        },
        GalleryScene(id: "48e-search-popup", source: .board, title: "Too narrow for four segments: the lens is a pop-up button", width: 220, height: 220) {
            // Large counts, 128 changed files and 46 the agent saw: German
            // falls back at 260 pt as the board draws it, English only below.
            let seen = (0..<46).map { FileReadInfo(path: "/w/web/src/f\($0).ts", repo: "web", rel: "src/f\($0).ts", kind: "read", seq: 100 + $0, turn: 300) }
            let m = searchApp(diff: Fixtures.manyChanges, seen: seen)
            m.files.stageGrep("TAX_ROUNDING", [GrepHit(repo: "web", path: "src/cart/rates.ts", line: 3, column: 7, text: "const TAX_ROUNDING = 'per-order'")],
                              changedOnly: true, selected: 0)
            return searchSidebar(m, width: 220, height: 220)
        },
    ]
}
