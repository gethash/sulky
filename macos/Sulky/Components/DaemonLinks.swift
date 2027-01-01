import AppKit
import SulkyKit

/// What a click on a link in an agent's message does. One function, for
/// the SwiftUI links (`LinkClicks`) and the prose text view
/// (`ProseText.Coordinator`): with the daemon's files on this Mac, links
/// open as they always did; with them elsewhere (boards 301 and 611) a
/// link inside a repo opens sulky's file tab, an image the message names
/// outside the repos offers Download…, `http://localhost:<port>` goes
/// through the app's ssh forward (board 523), and every other path does
/// nothing – never the file with that path on this Mac.
enum DaemonLinks {
    /// Where a card for Download… points.
    enum Anchor {
        /// At the pointer, in the key window.
        case pointer
        /// At a character of a text view.
        case text(NSTextView, Int)
    }

    /// Handles a click on `url`. False: not ours, the system opens it (web
    /// links, mail, everything with a local daemon).
    @MainActor
    static func route(_ url: URL, files: DaemonFiles, open: EnvironmentAction<(root: String, path: String)>?,
                      remote: RemoteFilesScope?, seq: Int?, anchor: Anchor) -> Bool {
        switch files.link(url) {
        case .asBefore:
            return false
        case .open(let root, let path):
            open?((root: root, path: path))
            return true
        case .inert:
            return true
        case .forward(let port):
            LinkForward.perform?(files.workspace, url, port)
            return true
        case .download(let src):
            // A message of the transcript, in a workspace: the daemon serves
            // the image only against that message.
            guard let remote, let seq else { return true }
            let request = remote.download(src: src, seq: seq)
            switch anchor {
            case .pointer:
                RemotePresenter.shared.offerDownloadAtPointer(request, service: remote.service)
            case .text(let view, let index):
                guard let rect = rect(of: index, in: view) else { return true }
                RemotePresenter.shared.offerDownload(request, service: remote.service, relativeTo: rect, of: view)
            }
            return true
        }
    }

    /// The glyph's box in the text view's own coordinates.
    @MainActor
    static func rect(of index: Int, in view: NSTextView) -> NSRect? {
        guard let layout = view.layoutManager, let container = view.textContainer, index < (view.textStorage?.length ?? 0) else { return nil }
        let glyph = layout.glyphIndexForCharacter(at: index)
        let box = layout.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: container)
        return box.offsetBy(dx: view.textContainerOrigin.x, dy: view.textContainerOrigin.y)
    }
}
