import AppKit
import QuickLookUI
import SulkyKit
import SwiftUI

/// Shows a file of the daemon's other machine on this Mac (board 611):
/// Space on it fetches it behind a progress panel (Space or Esc closes the
/// panel and stops the transfer), then Quick Look shows the copy, titled
/// “tax-report.pdf · devbox · read-only”. Save a Copy… and a link's
/// Download… fetch the same way and write the copy where the person says.
/// A fetch that is done before `panelDelay` shows no panel at all.
@MainActor
final class RemotePresenter: NSObject, QLPreviewPanelDataSource {
    static let shared = RemotePresenter()

    /// How long a fetch runs before its panel shows.
    static let panelDelay: Duration = .milliseconds(250)

    private var item: CopyItem?
    private var panel: FetchPanel?

    // MARK: Quick Look

    /// Space on a file: fetch it, then Quick Look the copy.
    func preview(_ request: RemoteFileRequest, service: RemoteFileService) {
        fetch(request, service: service) { [weak self] url in
            self?.showCopy(url, name: request.name, host: service.host)
        }
    }

    /// Quick Look on a copy that is here already, read-only and named after
    /// its host.
    func showCopy(_ url: URL, name: String, host: String) {
        item = CopyItem(url: url, title: remoteCopyTitle(name: name, host: host))
        guard let ql = QLPreviewPanel.shared() else { return }
        ql.dataSource = self
        ql.reloadData()
        ql.makeKeyAndOrderFront(nil)
    }

    nonisolated func numberOfPreviewItems(in panel: QLPreviewPanel!) -> Int {
        MainActor.assumeIsolated { item == nil ? 0 : 1 }
    }

    nonisolated func previewPanel(_ panel: QLPreviewPanel!, previewItemAt index: Int) -> (any QLPreviewItem)! {
        MainActor.assumeIsolated { item }
    }

    /// The copy as Quick Look names it.
    private nonisolated final class CopyItem: NSObject, QLPreviewItem, @unchecked Sendable {
        let url: URL
        let title: String
        init(url: URL, title: String) {
            self.url = url
            self.title = title
        }
        var previewItemURL: URL! { url }
        var previewItemTitle: String! { title }
    }

    // MARK: Fetch

    /// Fetches `request` and hands the copy to `then`. The panel with the
    /// progress comes up after `panelDelay`, and again at once for a failure
    /// (it says why).
    func fetch(_ request: RemoteFileRequest, service: RemoteFileService, then: @escaping (URL) -> Void) {
        panel?.close()
        let transfer = service.start(request)
        let panel = FetchPanel(transfer: transfer)
        self.panel = panel
        let shower = Task {
            try? await Task.sleep(for: Self.panelDelay)
            if !Task.isCancelled, transfer.state == .running { panel.present() }
        }
        Task { [weak self] in
            defer { if self?.panel === panel { self?.panel = nil } }
            do {
                let url = try await transfer.wait()
                shower.cancel()
                panel.finish()
                then(url)
            } catch {
                shower.cancel()
                if case .failed = transfer.state { panel.present() } else { panel.finish() }
            }
        }
    }

    // MARK: Save a Copy…, Download…

    /// Save a Copy…: the Save panel first, then the fetch, then a normal,
    /// writable file where the person chose; nothing goes back to the host.
    func saveCopy(_ request: RemoteFileRequest, service: RemoteFileService) {
        let save = NSSavePanel()
        save.nameFieldStringValue = request.name
        save.canCreateDirectories = true
        guard save.runModal() == .OK, let destination = save.url else { return }
        fetch(request, service: service) { url in
            do {
                try RemoteFileService.write(copy: url, to: destination)
            } catch {
                service.report(String(localized: "could not save \(destination.lastPathComponent): \(error.localizedDescription)", comment: "Result line: Save a Copy failed"))
            }
        }
    }

    /// A link to an image the message names outside the repos: the card of
    /// board 611 at the link, Download… asks where to save it.
    func offerDownload(_ request: RemoteFileRequest, service: RemoteFileService, relativeTo rect: NSRect, of view: NSView) {
        let pop = NSPopover()
        pop.behavior = .transient
        let card = RemoteDownloadCard(name: request.name, host: service.host,
                                      cancel: { [weak pop] in pop?.close() },
                                      download: { [weak pop, weak self] in
                                          pop?.close()
                                          self?.saveCopy(request, service: service)
                                      })
        pop.contentViewController = NSHostingController(rootView: card)
        pop.show(relativeTo: rect, of: view, preferredEdge: .maxY)
    }

    /// The same card for a click with no text view to anchor it: at the
    /// pointer, in the key window.
    func offerDownloadAtPointer(_ request: RemoteFileRequest, service: RemoteFileService) {
        guard let window = NSApp.keyWindow, let content = window.contentView else { return }
        let p = content.convert(window.mouseLocationOutsideOfEventStream, from: nil)
        offerDownload(request, service: service, relativeTo: NSRect(x: p.x, y: p.y, width: 1, height: 1), of: content)
    }
}

/// The panel of a fetch under way: Space or Esc closes it and the transfer
/// stops.
final class FetchPanel: NSPanel, NSWindowDelegate {
    let transfer: RemoteTransfer
    private var finished = false

    init(transfer: RemoteTransfer) {
        self.transfer = transfer
        super.init(contentRect: NSRect(x: 0, y: 0, width: 460, height: 220),
                   styleMask: [.titled, .closable, .fullSizeContentView], backing: .buffered, defer: true)
        title = transfer.name
        titleVisibility = .hidden
        titlebarAppearsTransparent = true
        isFloatingPanel = true
        isReleasedWhenClosed = false
        hidesOnDeactivate = false
        standardWindowButton(.miniaturizeButton)?.isHidden = true
        standardWindowButton(.zoomButton)?.isHidden = true
        contentView = NSHostingView(rootView: RemoteFetchView(transfer: transfer))
        delegate = self
    }

    override var canBecomeKey: Bool { true }

    func present() {
        guard !finished else { return }
        if let key = NSApp.keyWindow {
            setFrameOrigin(NSPoint(x: key.frame.midX - frame.width / 2, y: key.frame.midY - frame.height / 2))
        } else {
            center()
        }
        makeKeyAndOrderFront(nil)
    }

    /// The transfer is over (done or already closed by the person): the
    /// panel goes without stopping anything.
    func finish() {
        finished = true
        close()
    }

    override func keyDown(with event: NSEvent) {
        // Space and Esc.
        if event.keyCode == 49 || event.keyCode == 53 { close() } else { super.keyDown(with: event) }
    }

    override func cancelOperation(_ sender: Any?) { close() }

    func windowWillClose(_ notification: Foundation.Notification) {
        if !finished { transfer.cancel() }
    }
}
