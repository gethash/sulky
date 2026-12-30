import Foundation
import SulkyKit
import Testing

/// A file from this Mac as content (board 404): what is refused before
/// reading, images and text with their MIME type, TIFF and HEIC through
/// the converter, the reasons a chip shows, and the prompt's total.
struct RemoteAttachTests {
    private let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01])
    private let tiff = Data([0x49, 0x49, 0x2A, 0x00, 0x01])

    /// Folders, unreadable things and files over the read cap are refused
    /// from the stat alone; a file at the cap is read.
    @Test func refusedBeforeReading() {
        #expect(RemoteAttach.refusal(before: .folder) == .folder)
        #expect(RemoteAttach.refusal(before: .other) == .unreadable)
        #expect(RemoteAttach.refusal(before: .file(bytes: RemoteAttach.readCap)) == nil)
        let big = 4 << 30
        #expect(RemoteAttach.refusal(before: .file(bytes: big)) == .tooLarge(bytes: big))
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

    /// TIFF becomes PNG with a .png name; a failed conversion is not a
    /// picture; a converted PNG over the image limit is too large.
    @Test func tiffAndHeicGoAsPNG() {
        #expect(RemoteAttach.decide(name: "shot.tiff", data: tiff) { _ in png }
            == .accepted(SulkyKit.Attachment(data: png, mimeType: "image/png", name: "shot.png")))
        #expect(RemoteAttach.decide(name: "shot.heic", data: tiff) { _ in nil } == .refused(.notPictureOrText))
        let huge = png + Data(repeating: 0, count: AttachmentRule.maxImage)
        #expect(RemoteAttach.decide(name: "shot.heic", data: tiff) { _ in huge } == .refused(.tooLarge(bytes: huge.count)))
    }

    /// Binary is not a picture or text; over a limit it is too large with
    /// the file's own size.
    @Test func reasons() {
        #expect(RemoteAttach.decide(name: "invoice.pdf", data: Data([0x25, 0x50, 0x00]), convert: { _ in nil }) == .refused(.notPictureOrText))
        let log = Data(repeating: 0x61, count: AttachmentRule.maxText + 1)
        #expect(RemoteAttach.decide(name: "build.log", data: log, convert: { _ in nil }) == .refused(.tooLarge(bytes: log.count)))
        let photo = png + Data(repeating: 0, count: 4 << 20)
        #expect(RemoteAttach.decide(name: "photo.png", data: photo, convert: { _ in nil }) == .refused(.tooLarge(bytes: photo.count)))
    }

    /// The cost follows the JSON as sent; a path costs nothing here.
    @Test func cost() {
        let image = SulkyKit.Attachment(data: png, mimeType: "image/png", name: "a.png")
        #expect(RemoteAttach.cost(image) == AttachmentRule.jsonCost(png, kind: .image(mimeType: "image/png"), name: "a.png"))
        let text = SulkyKit.Attachment(data: Data("<a>".utf8), mimeType: "text/plain", name: "x")
        #expect(RemoteAttach.cost(text) == AttachmentRule.jsonCost(text.data, kind: .text, name: "x"))
        #expect(RemoteAttach.cost(SulkyKit.Attachment(path: "/home/berk/a.png")) == 0)
    }

    /// The chip that tips the prompt over 20 MB is refused; the ones before
    /// it still go, and refusals pass through unchanged.
    @Test func theOneThatTipsOverIsRefused() {
        let image = png + Data(repeating: 0, count: 3_500_000)
        let one = SulkyKit.Attachment(data: image, mimeType: "image/png", name: "a.png")
        var accepted: [SulkyKit.Attachment] = []
        var refused: [RemoteRefusal] = []
        for _ in 0..<5 {
            switch RemoteAttach.admit(.accepted(one), after: accepted) {
            case .accepted(let a): accepted.append(a)
            case .refused(let r): refused.append(r)
            }
        }
        #expect(accepted.count == 4)
        #expect(refused == [.overTotal(bytes: image.count)])
        #expect(RemoteAttach.admit(.refused(.folder), after: accepted) == .refused(.folder))
    }
}
