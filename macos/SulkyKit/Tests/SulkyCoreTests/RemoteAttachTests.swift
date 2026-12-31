import Foundation
import SulkyKit
import Testing

/// How a file from this Mac goes to a daemon on another machine (board
/// 404): content, upload or refusal. What is decided from the stat alone,
/// images and text with their MIME type, TIFF and HEIC through the
/// converter, what falls to an upload, and the prompt's total.
struct RemoteAttachTests {
    private let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01])
    private let tiff = Data([0x49, 0x49, 0x2A, 0x00, 0x01])

    /// Folders and unreadable things are told from the stat alone; a file
    /// over the image limit is uploaded unread, one at it is read.
    @Test func decidedBeforeReading() {
        #expect(RemoteAttach.route(before: .folder) == .folder)
        #expect(RemoteAttach.route(before: .other) == .refused(.unreadable))
        #expect(RemoteAttach.route(before: .file(bytes: RemoteAttach.readCap)) == .read)
        #expect(RemoteAttach.route(before: .file(bytes: RemoteAttach.readCap + 1)) == .upload)
        #expect(RemoteAttach.route(before: .file(bytes: 4 << 30)) == .upload)
    }

    /// An image keeps its type, text goes as text/plain, the name stays.
    @Test func imagesAndText() {
        let never: (Data) -> Data? = { _ in Issue.record("no conversion"); return nil }
        #expect(RemoteAttach.decide(name: "a.png", data: png, convert: never)
            == .accepted(SulkyKit.Attachment(data: png, mimeType: "image/png", name: "a.png")))
        let text = Data("19.99 + 3.80".utf8)
        #expect(RemoteAttach.decide(name: "rounding.txt", data: text, convert: never)
            == .accepted(SulkyKit.Attachment(data: text, mimeType: "text/plain", name: "rounding.txt")))
    }

    /// TIFF becomes PNG with a .png name; one that cannot be converted, or
    /// whose PNG is over the image limit, is uploaded as it is.
    @Test func tiffAndHeicGoAsPNG() {
        #expect(RemoteAttach.decide(name: "shot.tiff", data: tiff) { _ in png }
            == .accepted(SulkyKit.Attachment(data: png, mimeType: "image/png", name: "shot.png")))
        #expect(RemoteAttach.decide(name: "shot.heic", data: tiff) { _ in nil } == .upload)
        let huge = png + Data(repeating: 0, count: AttachmentRule.maxImage)
        #expect(RemoteAttach.decide(name: "shot.heic", data: tiff) { _ in huge } == .upload)
    }

    /// What is no picture and no text the prompt can carry is uploaded:
    /// a PDF, text over 1 MB, an image over the limit as sent.
    @Test func everythingElseIsUploaded() {
        let never: (Data) -> Data? = { _ in nil }
        #expect(RemoteAttach.decide(name: "invoice.pdf", data: Data([0x25, 0x50, 0x00]), convert: never) == .upload)
        #expect(RemoteAttach.decide(name: "build.log", data: Data(repeating: 0x61, count: AttachmentRule.maxText + 1), convert: never) == .upload)
        #expect(RemoteAttach.decide(name: "photo.png", data: png + Data(repeating: 0, count: 4 << 20), convert: never) == .upload)
        #expect(RemoteAttach.decide(name: "bad.txt", data: Data([0xFF, 0xFE, 0x41]), convert: never) == .upload)
    }

    /// The cost follows the JSON as sent; a path costs nothing here.
    @Test func cost() {
        let image = SulkyKit.Attachment(data: png, mimeType: "image/png", name: "a.png")
        #expect(RemoteAttach.cost(image) == AttachmentRule.jsonCost(png, kind: .image(mimeType: "image/png"), name: "a.png"))
        let text = SulkyKit.Attachment(data: Data("<a>".utf8), mimeType: "text/plain", name: "x")
        #expect(RemoteAttach.cost(text) == AttachmentRule.jsonCost(text.data, kind: .text, name: "x"))
        #expect(RemoteAttach.cost(SulkyKit.Attachment(path: "/home/berk/a.png")) == 0)
    }

    /// The content that tips the prompt over 20 MB is uploaded; the ones
    /// before it still go as content, and other outcomes pass through.
    @Test func theOneThatTipsOverIsUploaded() {
        let image = png + Data(repeating: 0, count: 3_500_000)
        let one = SulkyKit.Attachment(data: image, mimeType: "image/png", name: "a.png")
        var accepted: [SulkyKit.Attachment] = []
        var uploads = 0
        for _ in 0..<5 {
            switch RemoteAttach.admit(.accepted(one), after: accepted) {
            case .accepted(let a): accepted.append(a)
            case .upload: uploads += 1
            case .refused: Issue.record("never refused")
            }
        }
        #expect(accepted.count == 4 && uploads == 1)
        #expect(RemoteAttach.admit(.refused(.unreadable), after: accepted) == .refused(.unreadable))
        #expect(RemoteAttach.admit(.upload, after: accepted) == .upload)
    }
}
