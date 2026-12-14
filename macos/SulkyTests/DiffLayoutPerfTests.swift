import AppKit
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// Wrap Lines off keeps the patch lazy: the Diff window's
/// sideways scroll moves only the code inside one scroll view, so a
/// 5,000-line patch lays out about as fast as a short one. A horizontal
/// ScrollView nested in the vertical one, as the README first drew it,
/// gives its LazyVStack no visible rect and builds every row.
@MainActor
struct DiffLayoutPerfTests {
    /// One file whose patch has `lines` changed lines, each wider than the
    /// card (so the code scrolls sideways).
    static func diffs(lines: Int) -> [RepoDiff] {
        let half = lines / 2
        var patch = "diff --git a/big.ts b/big.ts\n--- a/big.ts\n+++ b/big.ts\n@@ -1,\(half) +1,\(half) @@\n"
        for i in 0..<half {
            patch += "-  const value\(i) = compute(\(i), \"" + String(repeating: "a", count: 160) + "\");\n"
            patch += "+  const value\(i) = compute(\(i) + 1, \"" + String(repeating: "b", count: 160) + "\");\n"
        }
        return [RepoDiff(repo: "web", path: "/w/web", branch: "sulky/big", base: "main",
                         numstat: [FileStat(path: "big.ts", added: half, deleted: half, status: "M")], patch: patch)]
    }

    /// Seconds from hosting `view` in a 1180 × 720 window to its laid-out
    /// and drawn first screen.
    static func firstScreen<V: View>(_ view: V) -> Double {
        let start = Date()
        let host = NSHostingView(rootView: view.frame(width: 1180, height: 720))
        let rect = CGRect(x: 0, y: 0, width: 1180, height: 720)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        for _ in 0..<4 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        host.display()
        let took = Date().timeIntervalSince(start)
        window.close()
        return took
    }

    static func window(lines: Int, wrap: Bool) -> some View {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let d = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: diffs(lines: lines), selected: "big.ts",
                                 prefs: DiffPrefs(wrap: wrap))
        return DiffWindowContent(diff: d).environment(m)
    }

    @Test func wrapOffStaysLazy() {
        _ = Self.firstScreen(Self.window(lines: 50, wrap: false)) // warm up
        let short = Self.firstScreen(Self.window(lines: 50, wrap: false))
        let long = Self.firstScreen(Self.window(lines: 5000, wrap: false))
        let wrapped = Self.firstScreen(Self.window(lines: 5000, wrap: true))
        let hunks = PatchParser.files(Self.diffs(lines: 5000)).first?.hunks ?? []
        let nested = Self.firstScreen(ScrollView {
            ScrollView(.horizontal) { PatchLines(hunks: hunks, path: "big.ts", wrap: false) }
        })
        let says = String(format: "first screen: 50 lines wrap off %.2f s, 5000 lines wrap off %.2f s, 5000 wrapped %.2f s, 5000 in a nested horizontal ScrollView %.2f s",
                          short, long, wrapped, nested)
        #expect(long < max(1.0, short * 6), "\(says)")
        // Measured on an M-series host: 0.10 s, 0.11 s, 0.08 s and
        // 3.72 s for the nested ScrollView.
        #expect(long < nested, "\(says)")
    }
}
