import ImageIO
import UIKit
import UniformTypeIdentifiers

/// A picture for a message to Automan (standalone.StartImage): its bytes,
/// JPEG or PNG, and a thumbnail for the field.
struct Picture: Identifiable, Equatable {
    let id = UUID()
    let mime: String
    let data: Data
    let thumb: UIImage

    /// operator.MaxImages and operator.MaxImageBytes.
    static let most = 4
    static let maxBytes = 5 << 20
    /// The longest side a picture keeps: what the models read at most
    /// without scaling it down themselves, and small enough for the
    /// tunnel extension's memory.
    static let maxSide = 1568
    static let quality = 0.8

    static func == (a: Picture, b: Picture) -> Bool { a.id == b.id }

    /// The picture in data (any type ImageIO reads, such as HEIC from the
    /// photo library), no longer than maxSide, as PNG when it has
    /// transparency and fits, else as JPEG; nil when it is not a picture.
    init?(_ data: Data) {
        guard let src = CGImageSourceCreateWithData(data as CFData, nil),
              let img = Self.scaled(src, side: Self.maxSide),
              let thumb = Self.scaled(src, side: 240)
        else { return nil }
        var out: (mime: String, data: Data)?
        if Self.transparent(img), let png = Self.encode(img, as: .png), png.count <= Self.maxBytes {
            out = ("image/png", png)
        } else if let jpeg = Self.encode(Self.opaque(img) ?? img, as: .jpeg), jpeg.count <= Self.maxBytes {
            out = ("image/jpeg", jpeg)
        }
        guard let out else { return nil }
        mime = out.mime
        self.data = out.data
        self.thumb = UIImage(cgImage: thumb)
    }

    /// A picture the core gave back (Taken), its bytes kept as they were
    /// sent; nil when they are not a picture.
    init?(mime: String, data: Data) {
        guard let src = CGImageSourceCreateWithData(data as CFData, nil),
              let thumb = Self.scaled(src, side: 240)
        else { return nil }
        self.mime = mime
        self.data = data
        self.thumb = UIImage(cgImage: thumb)
    }

    private static func scaled(_ src: CGImageSource, side: Int) -> CGImage? {
        CGImageSourceCreateThumbnailAtIndex(src, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: side,
        ] as CFDictionary)
    }

    private static func transparent(_ img: CGImage) -> Bool {
        switch img.alphaInfo {
        case .none, .noneSkipFirst, .noneSkipLast: false
        default: true
        }
    }

    /// img on white, for JPEG, which has no transparency.
    private static func opaque(_ img: CGImage) -> CGImage? {
        guard transparent(img),
              let ctx = CGContext(data: nil, width: img.width, height: img.height, bitsPerComponent: 8, bytesPerRow: 0,
                                  space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                  bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { return nil }
        let r = CGRect(x: 0, y: 0, width: img.width, height: img.height)
        ctx.setFillColor(CGColor(gray: 1, alpha: 1))
        ctx.fill(r)
        ctx.draw(img, in: r)
        return ctx.makeImage()
    }

    private static func encode(_ img: CGImage, as type: UTType) -> Data? {
        let out = NSMutableData()
        guard let dst = CGImageDestinationCreateWithData(out, type.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dst, img, type == .jpeg ? [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary : nil)
        return CGImageDestinationFinalize(dst) ? out as Data : nil
    }
}

/// What goes with a message besides its words: pictures, and whether it
/// asks about the screen.
struct Attachments: Equatable {
    var pictures: [Picture] = []
    /// Pictures still being read from the library.
    var loading = 0

    var isEmpty: Bool { pictures.isEmpty }
    var room: Int { max(0, Picture.most - pictures.count - loading) }

    /// The words to send: the person's, or with none what the pictures ask
    /// (apps/desktop/ui/drafts.go, words).
    func words(_ text: String) -> String {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty { return t }
        if !pictures.isEmpty { return L.picturesDefault }
        return t
    }

    /// The box with messages given back (Edit queued, Stop) in it, as
    /// desktop's intoBox (apps/desktop/ui/composer.go): their words, a blank line apart,
    /// before the box's, and their pictures after its own, up to
    /// Picture.most; problem says when pictures were left out.
    static func taking(_ ms: [Taken], into text: String, _ x: Attachments) -> (text: String, x: Attachments, problem: String?) {
        var texts = ms.map { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { texts.append(text) }
        var out = x
        var problem: String?
        for im in ms.flatMap({ $0.images ?? [] }) {
            guard let data = Data(base64Encoded: im.data), let pic = Picture(mime: im.mime, data: data) else {
                problem = L.pictureUnreadable
                continue
            }
            guard out.room > 0 else {
                problem = L.badPictures
                break
            }
            out.pictures.append(pic)
        }
        return (texts.joined(separator: "\n\n"), out, problem)
    }

    /// The request's fields: start's, steer's and continue's.
    var fields: [String: Any] {
        var f: [String: Any] = [:]
        if !pictures.isEmpty {
            f["images"] = pictures.map { ["mime": $0.mime, "data": $0.data.base64EncodedString()] }
        }
        return f
    }
}
