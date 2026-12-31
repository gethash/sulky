import CoreImage
import CoreImage.CIFilterBuiltins
import Foundation

/// A QR code as its modules, made with CoreImage's `CIQRCodeGenerator`, so a
/// view can draw each module as a rectangle on a pixel boundary (a scaled
/// bitmap blurs and a phone's camera reads it worse). Board 804: the topic's
/// URL for the ntfy app.
public enum QRMatrix {
    /// Error correction; medium survives a smudge and keeps the code small.
    public enum Level: String, Sendable {
        case low = "L", medium = "M", quartile = "Q", high = "H"
    }

    /// The modules of `text`, `true` for a dark one: a square without the
    /// quiet zone (the caller draws it). nil for an empty text or a failure.
    public static func modules(for text: String, level: Level = .medium) -> [[Bool]]? {
        guard !text.isEmpty else { return nil }
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = level.rawValue
        guard let image = filter.outputImage else { return nil }
        let extent = image.extent.integral
        let w = Int(extent.width), h = Int(extent.height)
        guard w > 0, w == h else { return nil }
        let context = CIContext(options: [.useSoftwareRenderer: true])
        guard let cg = context.createCGImage(image, from: extent) else { return nil }
        var pixels = [UInt8](repeating: 255, count: w * h)
        let drawn = pixels.withUnsafeMutableBytes { buffer -> Bool in
            guard let space = CGColorSpace(name: CGColorSpace.linearGray),
                  let ctx = CGContext(data: buffer.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w, space: space,
                                      bitmapInfo: CGImageAlphaInfo.none.rawValue) else { return false }
            ctx.interpolationQuality = .none
            ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
            return true
        }
        guard drawn else { return nil }
        // A bitmap context's first row in memory is the image's top row.
        let dark = pixels.map { $0 < 128 }
        // The generator may or may not add a quiet zone: cut to the dark
        // pixels' bounding box, which a code always fills edge to edge.
        var minX = w, maxX = -1, minY = h, maxY = -1
        for y in 0..<h {
            for x in 0..<w where dark[y * w + x] {
                minX = min(minX, x); maxX = max(maxX, x)
                minY = min(minY, y); maxY = max(maxY, y)
            }
        }
        guard maxX >= minX, maxX - minX == maxY - minY else { return nil }
        let n = maxX - minX + 1
        return (0..<n).map { y in (0..<n).map { x in dark[(minY + y) * w + minX + x] } }
    }
}
