import SulkyKit
import SwiftUI

// What a person sees while a file of the daemon's other machine comes to
// this Mac (board 611): the fetch panel of Space, the card of a link's
// Download…, and the pieces they share.

/// The size line of a transfer: “2.1 of 8 MB”; just the total while
/// nothing arrived, nothing while the size is unknown.
func transferSizeText(received: Int, total: Int) -> String {
    guard total > 0 else { return "" }
    let p = TransferSize.pair(received: received, total: total)
    let number = FloatingPointFormatStyle<Double>.number.precision(.fractionLength(0...1))
    return String(localized: "\(p.received.formatted(number)) of \(p.total.formatted(number)) \(p.unit.rawValue)", comment: "File fetch: bytes received of the whole, in one unit (“2.1 of 8 MB”)")
}

/// The title of a preview of a fetched copy: “tax-report.pdf · devbox ·
/// read-only”.
func remoteCopyTitle(name: String, host: String) -> String {
    String(localized: "\(name) · \(host) · read-only", comment: "Title of a Quick Look of a file fetched from the daemon's machine")
}

/// A thin bar: `fill-2` track, `ink` fill.
struct TransferBar: View {
    let fraction: Double

    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(Palette.fill2)
                Capsule().fill(Palette.ink.opacity(0.75)).frame(width: max(4, g.size.width * fraction))
            }
        }
        .frame(height: 4)
        .accessibilityHidden(true)
    }
}

/// The fetch panel's face: the file, the bar, “Fetching from devbox” and
/// how to stop; a failed fetch says why instead.
struct RemoteFetchView: View {
    let transfer: RemoteTransfer

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: Space.s2) {
                Image(systemName: "doc").foregroundStyle(Palette.dim)
                Text(verbatim: transfer.name).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.middle)
                Text("on \(transfer.host)", comment: "File fetch: where the file is").font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.s4)
            .frame(height: 40)
            Divider()
            content(transfer.state)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(Palette.raised)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("remote.fetch")
    }

    @ViewBuilder private func content(_ state: RemoteTransfer.State) -> some View {
        VStack(spacing: Space.s2) {
            switch state {
            case .failed(let why):
                Text("Could not fetch \(transfer.name)", comment: "File fetch: it failed")
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                Text(verbatim: why)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, Space.s4)
                Text("Space or Esc closes it", comment: "File fetch: how to close the panel")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            default:
                HStack(spacing: Space.s2) {
                    ProgressView().controlSize(.small)
                    TransferBar(fraction: transfer.fraction).frame(width: 240)
                    Text(verbatim: transferSizeText(received: transfer.received, total: transfer.total))
                        .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                        .frame(minWidth: 70, alignment: .leading)
                }
                Text("Fetching from \(transfer.host)", comment: "File fetch panel: the transfer's title")
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                Text("Space or Esc closes it; the transfer stops", comment: "File fetch panel: how to stop")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        .padding(Space.s4)
    }
}

/// A link to an image outside the repos (board 611): the file is on the
/// daemon's machine, so it does not open in a tab; Download… fetches it.
struct RemoteDownloadCard: View {
    let name: String
    let host: String
    let cancel: () -> Void
    let download: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            Text("\(name) is on \(host)", comment: "Download card: the file's name and the daemon's host")
                .font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .lineLimit(2)
            Text("It is outside the workspace, so it does not open in a tab. Download it to read it here.", comment: "Download card: why the link does not open")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: Space.s2) {
                Spacer(minLength: 0)
                Button(action: cancel) { Text("Cancel") }
                    .keyboardShortcut(.cancelAction)
                Button(action: download) {
                    Label { Text("Download…", comment: "Download card: save the file on this Mac") } icon: { Image(systemName: "arrow.down.to.line") }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .accessibilityIdentifier("remote.download")
            }
            .controlSize(.small)
            .padding(.top, Space.s1)
        }
        .padding(Space.s3)
        .frame(width: 330, alignment: .leading)
    }
}
