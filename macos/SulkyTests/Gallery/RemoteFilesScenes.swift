import AppKit
import SulkyKit
import SwiftUI
@testable import Sulky

/// Files on a daemon's other machine (board 611): the fetch panel, the
/// preview named after its host, the tree's menu with Save a Copy…, a
/// transcript image that loaded, and a link to an image outside the repos
/// with its Download… card.
extension Scenes {
    /// A copy of the cart screenshot as the daemon sent it, in a folder of the
    /// gallery's own.
    @MainActor static func cartScreenshot() -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: "gallery-remote-files", directoryHint: .isDirectory)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appending(path: "cart-after.png")
        let size = NSSize(width: 300, height: 170)
        let image = NSImage(size: size)
        image.lockFocus()
        NSColor(red: 0.957, green: 0.945, blue: 0.918, alpha: 1).setFill()
        NSRect(origin: .zero, size: size).fill()
        NSColor(red: 0.85, green: 0.83, blue: 0.79, alpha: 1).setFill()
        for (x, y, w, h) in [(14.0, 140.0, 272.0, 16.0), (14.0, 112.0, 150.0, 10.0), (14.0, 94.0, 190.0, 10.0), (14.0, 76.0, 120.0, 10.0)] {
            NSBezierPath(roundedRect: NSRect(x: x, y: y, width: w, height: h), xRadius: 4, yRadius: 4).fill()
        }
        NSColor(red: 0.17, green: 0.16, blue: 0.15, alpha: 1).setFill()
        NSBezierPath(roundedRect: NSRect(x: 190, y: 14, width: 96, height: 50), xRadius: 8, yRadius: 8).fill()
        image.unlockFocus()
        if let tiff = image.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff), let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: url)
        }
        return url
    }

    /// The model of a daemon on devbox with the service that already holds
    /// the screenshot, and the transcript scope over them.
    @MainActor static func devboxFiles() -> (model: AppModel, scope: RemoteFilesScope) {
        let m = devboxModel()
        let cache = RemoteBlobCache(root: FileManager.default.temporaryDirectory.appending(path: "gallery-remote-cache"))
        let service = RemoteFileService(app: m, cache: cache)
        let scope = RemoteFilesScope(service: service, workspace: "shop/checkout-v2", session: "s1")
        let files = DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop"])
        if let request = scope.request(files.imageSource("/tmp/cart-after.png"), seq: 7) {
            service.stage(request, copy: cartScreenshot())
        }
        return (m, scope)
    }

    /// The Quick Look window of a copy, as the system draws it: the title
    /// of `remoteCopyTitle` over a page.
    struct CopyPreview: View {
        let name: String
        let host: String
        let size: String

        var body: some View {
            VStack(spacing: 0) {
                HStack(spacing: Space.s2) {
                    Image(systemName: "doc").foregroundStyle(Palette.dim)
                    Text(verbatim: remoteCopyTitle(name: name, host: host)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    Text(verbatim: size).font(.style(.meta)).foregroundStyle(Palette.dim)
                    Spacer()
                }
                .padding(.horizontal, Space.s4)
                .frame(height: 40)
                Divider()
                VStack(alignment: .leading, spacing: 8) {
                    RoundedRectangle(cornerRadius: 3).fill(Palette.lineStrong).frame(width: 90, height: 10)
                    ForEach([0.7, 0.92, 0.84, 0.9, 0.6, 0.88, 0.76], id: \.self) { w in
                        RoundedRectangle(cornerRadius: 4).fill(Palette.fill2).frame(width: 180 * w, height: 8)
                    }
                }
                .padding(14)
                .frame(width: 210, height: 170, alignment: .topLeading)
                .background(Color.white, in: RoundedRectangle(cornerRadius: 4))
                .shadow(color: .black.opacity(0.12), radius: 6, y: 2)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        }
    }

    /// The entries of a file menu as the menu lists them, `highlight` under
    /// the pointer.
    struct MenuMock: View {
        let entries: [FileOutline.MenuEntry]
        let highlight: String

        var body: some View {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(entries.enumerated()), id: \.offset) { _, e in
                    switch e {
                    case .separator:
                        Divider().padding(.vertical, 4)
                    case .item(let title, let shortcut, _, let enabled, _):
                        HStack {
                            Text(verbatim: title)
                            Spacer(minLength: Space.s6)
                            Text(verbatim: shortcut?.display ?? "").foregroundStyle(Palette.dim)
                        }
                        .font(.style(.body))
                        .foregroundStyle(enabled ? Palette.ink : Palette.faint)
                        .padding(.horizontal, Space.s2)
                        .frame(height: 24)
                        .background(title == highlight ? Palette.fill2 : Color.clear, in: RoundedRectangle(cornerRadius: Radius.key))
                    }
                }
            }
            .padding(6)
            .frame(width: 290)
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        }
    }

    static let remoteFilesScenes: [GalleryScene] = [
        GalleryScene(id: "611-remote-fetch", source: .board, title: "Space on a file of devbox: the fetch with its progress, then the read-only preview named after the host", width: 1240) {
            let t = RemoteTransfer(name: "tax-report.pdf", host: "devbox", received: 2_100_000, total: 8_000_000)
            return AnyView(HStack(alignment: .top, spacing: 28) {
                VStack(alignment: .leading, spacing: 8) {
                    Caption("Space on a file of devbox: the fetch first, with its progress")
                    RemoteFetchView(transfer: t)
                        .frame(width: 560, height: 280)
                        .clipShape(RoundedRectangle(cornerRadius: Radius.card))
                        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
                }
                VStack(alignment: .leading, spacing: 8) {
                    Caption("Then the preview, from a copy kept for this connection – read-only, named after the host")
                    CopyPreview(name: "tax-report.pdf", host: "devbox", size: "8 MB").frame(width: 560, height: 280)
                }
            }.padding(16))
        },
        GalleryScene(id: "611-remote-fetch-failed", source: .board, title: "A fetch that failed says why", width: 640) {
            let t = RemoteTransfer(name: "tax-report.pdf", host: "devbox", received: 0, total: 0,
                                   state: .failed("the file keeps changing on the daemon's machine – try again"))
            return AnyView(RemoteFetchView(transfer: t).frame(width: 560, height: 220)
                .clipShape(RoundedRectangle(cornerRadius: Radius.card))
                .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
                .padding(16))
        },
        GalleryScene(id: "611-remote-menu", source: .board, title: "Save a Copy… in the file tree's menu; Reveal in Finder is gone", width: 640) {
            let m = devboxModel()
            let row = Fixtures.row(Fixtures.shop, "checkout-v2", Fixtures.session("s1", state: SessionState.awaitingInput, since: Fixtures.ago(60)), repos: [Fixtures.webRepo])
            let repo = Fixtures.webRepo
            let node = FileTree.Node(id: "r\u{0}tax-report.pdf", repo: repo, path: "tax-report.pdf", name: "tax-report.pdf", dir: false, depth: 1, root: false, ancestors: [])
            let entries = FileTreeView.fileMenu(node, changed: false, row: row, model: m, open: { _, _ in })
            return AnyView(VStack(alignment: .leading, spacing: 8) {
                Caption("Save a Copy… in the file tree's context menu; Reveal in Finder is gone – nothing of it is on this Mac")
                MenuMock(entries: entries, highlight: "Save a Copy…")
            }.padding(16).environment(m))
        },
        GalleryScene(id: "611-remote-image", source: .board, title: "A transcript image from devbox loads, where the first round had a chip", width: 640) {
            let (m, scope) = devboxFiles()
            let text = "The cart page after the change:\n\n![](/tmp/cart-after.png)"
            return AnyView(TranscriptBlockView(block: .message(Fixtures.message(7, text), trail: .none))
                .environment(\.daemonFiles, DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop"]))
                .environment(\.remoteFiles, scope)
                .environment(m)
                .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "611-remote-download", source: .board, title: "A link to an image outside the repos: Download… on devbox's file; a path inside a root opens the tab", width: 640) {
            let text = "Fixed in [src/cart/tax.ts](/home/berk/w/shop/src/cart/tax.ts); the failing screenshot is [/tmp/cart-before.png](/tmp/cart-before.png), the log is /var/log/shop/build.log."
            let (m, scope) = devboxFiles()
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                TranscriptBlockView(block: .message(Fixtures.message(7, text), trail: .none))
                popover {
                    RemoteDownloadCard(name: "cart-before.png", host: "devbox", cancel: {}, download: {})
                }
                Caption("src/cart/tax.ts is inside a workspace root: it opens in sulky's file tab, as for a local daemon. The log is no image: it stays as it was, with its tooltip.")
            }
            .environment(\.daemonFiles, DaemonFiles(local: false, host: "devbox", roots: ["/home/berk/w/shop"]))
            .environment(\.remoteFiles, scope)
            .environment(m)
            .font(.style(.body)).padding(16))
        },
    ]
}
