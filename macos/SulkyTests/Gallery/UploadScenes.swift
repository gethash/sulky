import SulkyKit
import SwiftUI
@testable import Sulky

/// Board 404's upload states for a daemon on another machine: the chips of
/// the composer, the strip above it, and the message that waits. Sizes are
/// the board's (binary megabytes).
enum UploadScenes {
    private static let mb = 1 << 20

    private static func meg(_ n: Double) -> Int { Int(n * Double(1 << 20)) }

    static func item(_ name: String, _ phase: UploadFacts.Phase, _ total: Int, sent: Int = 0, kind: ComposerUploads.Item.Kind = .file, files: Int = 0,
                     failure: UploadFailure? = nil, refusal: RemoteRefusal? = nil) -> ComposerUploads.Item {
        ComposerUploads.Item(id: UUID(), name: name, kind: kind, phase: phase, sent: sent, total: total, files: files, failure: failure, refusal: refusal)
    }

    /// Three uploads under way: 2.1 of 8.4, 6.4 of 7.2 and 4.3 of 12 MB.
    static var uploading: [ComposerUploads.Item] {
        [item("invoice.pdf", .uploading, meg(8.4), sent: meg(2.1)),
         item("build.log", .uploading, meg(7.2), sent: meg(6.4)),
         item("assets/", .uploading, meg(12), sent: meg(4.3), kind: .folder, files: 38)]
    }

    /// Two ready, the last at 97 %.
    static var nearlyDone: [ComposerUploads.Item] {
        [item("invoice.pdf", .ready, meg(8.4), sent: meg(8.4)),
         item("build.log", .uploading, meg(7.2), sent: meg(7.0)),
         item("assets/", .ready, meg(12), sent: meg(12), kind: .folder, files: 38)]
    }

    /// One failed upload and three files the daemon or the workspace cannot take.
    static var failed: [ComposerUploads.Item] {
        [item("invoice.pdf", .failed, meg(8.4), sent: meg(5), failure: .lost),
         item("dump.sql", .refused, 0, refusal: .overLimit(bytes: meg(412), limit: 200 * mb)),
         item("export.zip", .refused, 0, refusal: .overQuota(bytes: meg(190), limit: 1 << 30, used: meg(940))),
         item("node_modules/", .refused, 0, kind: .folder, refusal: .overQuota(bytes: meg(1434), limit: 1 << 30, used: nil))]
    }

    /// The strip, the composer with its chips and a line of text.
    @MainActor static func frame(caption: String, strip: UploadStrip, items: [ComposerUploads.Item], queued: Double? = nil, canSend: Bool = true) -> some View {
        let text = items.contains { $0.phase == .failed } ? "Run the migration from dump.sql" : "Compare the invoice with the cart and run the build log through it"
        return VStack(alignment: .leading, spacing: 0) {
            Caption(caption).padding(.bottom, 8)
            UploadStripLine(strip: strip, host: "devbox")
            ComposerFrame(hints: "/ commands · @ files · ! shell · # memory · ↑ history", canSend: canSend) {
                ChipFlow(spacing: 6, itemWidth: 720) {
                    if !items.contains(where: { $0.phase == .failed }) {
                        AttachmentChip(name: "checkout-mobile.png", how: "image · 412 KB")
                    }
                    ForEach(items) { UploadChip(item: $0, host: "devbox") }
                }
            } field: {
                VStack(alignment: .leading, spacing: 6) {
                    Text(verbatim: text).foregroundStyle(queued == nil ? Palette.ink : Palette.dim)
                    if let queued {
                        HStack { Spacer(); UploadQueuedNote(fraction: queued).font(.style(.meta)) }
                    }
                }
            }
        }
        .padding(16)
    }
}
