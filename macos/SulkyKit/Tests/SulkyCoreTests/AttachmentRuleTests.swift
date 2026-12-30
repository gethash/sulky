import Foundation
import SulkyKit
import Testing

/// The attachment decision: every magic type, the image and text size
/// limits at their edges, the convert-to-PNG formats, the JSON cost and the
/// total budget.
struct AttachmentRuleTests {
    /// A small PNG-headed blob is an image.
    @Test func pngIsImage() {
        let data = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01])
        #expect(AttachmentRule.decide(data) == .image(mimeType: "image/png"))
    }

    /// JPEG, GIF, WEBP, TIFF and HEIC are each recognised.
    @Test func magicTypes() {
        #expect(AttachmentRule.decide(Data([0xFF, 0xD8, 0xFF, 0xE0])) == .image(mimeType: "image/jpeg"))
        #expect(AttachmentRule.decide(Data("GIF89a".utf8) + Data([0, 0])) == .image(mimeType: "image/gif"))

        var webp = Data("RIFF".utf8)
        webp.append(Data([0, 0, 0, 0]))
        webp.append(Data("WEBP".utf8))
        #expect(AttachmentRule.decide(webp) == .image(mimeType: "image/webp"))

        #expect(AttachmentRule.decide(Data([0x49, 0x49, 0x2A, 0x00, 0x01])) == .convertToPNG)

        var heic = Data([0, 0, 0, 0])
        heic.append(Data("ftypheic".utf8))
        #expect(AttachmentRule.decide(heic) == .convertToPNG)
    }

    /// The image size edge: 3,932,160 bytes is exactly 5 MiB as base64 and
    /// stays an image; one byte more crosses the limit.
    @Test func imageSizeEdge() {
        let header = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])

        let exact = header + Data(repeating: 0, count: 3_932_160 - 8)
        #expect(AttachmentRule.decide(exact) == .image(mimeType: "image/png"))

        let over = header + Data(repeating: 0, count: 3_932_161 - 8)
        #expect(AttachmentRule.decide(over) == .refused(.imageTooLarge(base64Bytes: 5_242_884)))
    }

    /// Valid UTF-8 without a zero byte is text; one byte over the limit is
    /// textTooLarge.
    @Test func textAndSize() {
        #expect(AttachmentRule.decide(Data("héllo".utf8)) == .text)

        let tooBig = Data(repeating: 0x61, count: (1 << 20) + 1)
        #expect(AttachmentRule.decide(tooBig) == .refused(.textTooLarge(bytes: (1 << 20) + 1)))
    }

    /// A zero byte or invalid UTF-8 is binary.
    @Test func binary() {
        #expect(AttachmentRule.decide(Data([0x41, 0x00, 0x42])) == .refused(.binary))
        #expect(AttachmentRule.decide(Data([0xFF, 0xFF])) == .refused(.binary))
    }

    /// The JSON cost of the escaped text "<a>&"\n" with name "x".
    @Test func jsonCostOfText() {
        let data = Data("<a>&\"\n".utf8)
        let cost = AttachmentRule.jsonCost(data, kind: .text, name: "x")
        #expect(cost == 6 + 1 + 6 + 6 + 2 + 2 + 128 + 1)
    }

    /// The total budget: the sum must stay at or under maxTotal − totalMargin.
    @Test func fitsTotalBoundaries() {
        let budget = AttachmentRule.maxTotal - AttachmentRule.totalMargin
        #expect(AttachmentRule.fitsTotal([budget]))
        #expect(AttachmentRule.fitsTotal([budget + 1]) == false)
        #expect(AttachmentRule.fitsTotal([]))
    }
}
