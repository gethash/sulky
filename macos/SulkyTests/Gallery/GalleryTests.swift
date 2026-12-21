import Foundation
import SwiftUI
import Testing
@testable import Sulky

/// make app-gallery: every scene in the four themes, as PNGs beside the
/// boards and the component previews (macos/Support/gallery.py builds the
/// page). Runs only when SULKY_GALLERY names the output directory
/// (xcodebuild passes TEST_RUNNER_SULKY_GALLERY through).
struct GalleryTests {
    @Test func renderGallery() throws {
        guard let out = ProcessInfo.processInfo.environment["SULKY_GALLERY"], !out.isEmpty else { return }
        AppClock.fixed = Fixtures.now
        defer { AppClock.fixed = nil }
        let lang = Bundle.main.preferredLocalizations.first ?? "en"
        let only = Set((ProcessInfo.processInfo.environment["SULKY_GALLERY_ONLY"] ?? "").split(separator: ",").map(String.init))
        let root = URL(fileURLWithPath: out).appending(path: lang)
        var index: [[String: Any]] = []
        for scene in Scenes.all where only.isEmpty || only.contains(scene.id) {
            for theme in Renderer.Theme.allCases {
                let dir = root.appending(path: theme.rawValue)
                try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
                // The pool drops each render's views before the next one.
                let rendered = autoreleasepool {
                    scene.window
                        ? Renderer.windowPNG(scene.view(), width: scene.width, height: scene.height ?? 700, theme: theme)
                        : Renderer.png(scene.view(), width: scene.width, height: scene.height, theme: theme, ground: scene.ground)
                }
                let data = try #require(rendered, "\(scene.id) did not render")
                try data.write(to: dir.appending(path: scene.id + ".png"))
            }
            index.append(["id": scene.id, "source": scene.source == .board ? "board" : "component", "title": scene.title])
        }
        let json = try JSONSerialization.data(withJSONObject: index, options: [.prettyPrinted, .sortedKeys])
        try json.write(to: root.appending(path: "scenes.json"))
    }
}
