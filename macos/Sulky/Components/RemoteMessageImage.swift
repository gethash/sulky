import AppKit
import SulkyKit
import SwiftUI

/// An image of a message on a daemon's other machine (board 611): fetched
/// through the daemon, `workspace.blob` inside the workspace's repos and
/// `session.image` anywhere else the message names, then shown from the copy
/// kept for this connection like a local one – a thumbnail up to 320 × 150,
/// its path and “from devbox” under it, Quick Look on click. While it comes
/// and when it fails it is a chip with the path.
struct RemoteMessageImage: View {
    let request: RemoteFileRequest
    let source: String
    let alt: String
    let scope: RemoteFilesScope

    @State private var phase: Phase

    enum Phase: Equatable {
        case loading
        case loaded(URL)
        case failed(String)
    }

    init(request: RemoteFileRequest, source: String, alt: String, scope: RemoteFilesScope) {
        self.request = request
        self.source = source
        self.alt = alt
        self.scope = scope
        // A copy fetched before (a row scrolled back into view) shows at once.
        _phase = State(initialValue: scope.service.memoized(request).map(Phase.loaded) ?? .loading)
    }

    var body: some View {
        Group {
            switch phase {
            case .loaded(let url):
                if let image = NSImage(contentsOf: url) {
                    thumbnail(image, url)
                } else {
                    chip(trailing: String(localized: "not an image this Mac can show", comment: "Transcript: a fetched image that does not open"))
                }
            case .loading:
                chip(trailing: nil, working: true)
            case .failed(let why):
                Button { retry() } label: { chip(trailing: why) }
                    .buttonStyle(.plain)
                    .help(Text("Try again", comment: "Transcript: tooltip of an image that did not load"))
            }
        }
        .task(id: request.memoKey) { await load() }
    }

    private func load() async {
        if case .loaded = phase { return }
        phase = .loading
        do {
            phase = .loaded(try await scope.service.image(request))
        } catch is CancellationError {
            // Scrolled away: the fetch goes on and the next look finds it.
        } catch {
            phase = .failed(RemoteFileError.of(error).description)
        }
    }

    private func retry() {
        phase = .loading
        Task { await load() }
    }

    private func thumbnail(_ image: NSImage, _ url: URL) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Button {
                RemotePresenter.shared.showCopy(url, name: request.name, host: scope.service.host)
            } label: {
                Image(nsImage: image)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(maxWidth: 320, maxHeight: 150, alignment: .leading)
                    .clipShape(RoundedRectangle(cornerRadius: Radius.row))
            }
            .buttonStyle(.plain)
            HStack(spacing: 4) {
                Text(verbatim: source).font(.style(.code)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.middle)
                Text("· from \(scope.service.host)", comment: "Transcript: where a fetched image came from").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: alt.isEmpty ? source : alt))
    }

    /// The photo symbol, the path, and what is going on.
    private func chip(trailing: String?, working: Bool = false) -> some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "photo").foregroundStyle(Palette.dim)
            Text(verbatim: alt.isEmpty ? source : "\(alt) · \(source)").foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.middle)
            if working { ProgressView().controlSize(.mini) }
            if let trailing { Text(verbatim: trailing).foregroundStyle(Palette.dim).lineLimit(1).fixedSize() }
        }
        .font(.style(.meta))
        .padding(.horizontal, Space.s2)
        .frame(height: 24)
        .background(Capsule().fill(Palette.fill1))
        .accessibilityElement(children: .combine)
    }
}
