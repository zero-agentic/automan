import UIKit
import XCTest

final class PicturesTests: XCTestCase {
    // Messages that wait, and the step of one read (docs/notes/standalone-phone.md, "Pictures and the screen on every message").
    func testDecodesWhatWentWithAMessage() throws {
        let a = try JSONDecoder().decode(AgentState.self, from: Data("""
        {"task":"t","model":"m","running":true,"steps":1,"cost":0,"tokens":0,"seconds":0,
         "steering":[{"id":"m3","text":"Which of these is it?","ms":1764900000000,"images":2,"screen":true}],
         "follow_up":[{"id":"m4","text":"Thanks","ms":1764900000001}]}
        """.utf8))
        XCTAssertEqual(a.steering?.map(\.images), [2])
        XCTAssertEqual(a.steering?.map(\.screen), [true])
        XCTAssertEqual(a.follow_up?.map(\.images), [nil])

        let t = try JSONDecoder().decode(TaskState.self, from: Data("""
        {"title":"t","state":"working","steps":[
         {"text":"You said: “Which of these is it?”","status":"settled","ms":0,"images":1,"screen":true},
         {"text":"Open Settings","status":"settled","ms":900}]}
        """.utf8))
        XCTAssertEqual(t.steps?.map(\.images), [1, nil])
        XCTAssertEqual(t.steps?.map(\.screen), [true, nil])
    }

    func testRequestCarriesPictures() throws {
        XCTAssertTrue(Attachments().fields.isEmpty)

        let png = try XCTUnwrap(Picture(image(CGSize(width: 40, height: 30), alpha: true).pngData()!))
        let jpeg = try XCTUnwrap(Picture(image(CGSize(width: 40, height: 30), alpha: false).pngData()!))
        let x = Attachments(pictures: [png, jpeg])
        var req = x.fields
        req["cmd"] = "steer"
        req["text"] = x.words("  ")
        let sent = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONSerialization.data(withJSONObject: req)) as? [String: Any])
        XCTAssertNil(sent["screen"])
        XCTAssertEqual(sent["text"] as? String, "Explain what the pictures show.")
        let images = try XCTUnwrap(sent["images"] as? [[String: String]])
        XCTAssertEqual(images.map { $0["mime"] }, ["image/png", "image/jpeg"])
        XCTAssertEqual(images.map { Data(base64Encoded: $0["data"]!) }, [png.data, jpeg.data])

        XCTAssertEqual(Attachments(pictures: [jpeg]).words(" Which? "), "Which?")
    }

    // Edit queued and Stop: the words before the box's, the pictures after its own, at most four.
    func testTakesMessagesBackIntoTheBox() throws {
        let jpeg = try XCTUnwrap(image(CGSize(width: 40, height: 30), alpha: false).jpegData(compressionQuality: 0.8))
        let sent = TakenImage(mime: "image/jpeg", data: jpeg.base64EncodedString())
        let ms = [Taken(text: " Also the second page ", images: [sent, sent]), Taken(text: "Then a summary", images: [sent])]
        var x = Attachments()
        x.pictures = [try XCTUnwrap(Picture(jpeg)), try XCTUnwrap(Picture(jpeg))]

        let out = Attachments.taking(ms, into: "and quickly", x)
        XCTAssertEqual(out.text, "Also the second page\n\nThen a summary\n\nand quickly")
        XCTAssertEqual(out.x.pictures.count, Picture.most)
        XCTAssertEqual(out.x.pictures.last?.data, jpeg)
        XCTAssertEqual(out.problem, L.badPictures)

        let bare = Attachments.taking([Taken(text: "Open Clock")], into: " ", Attachments())
        XCTAssertEqual(bare.text, "Open Clock")
        XCTAssertNil(bare.problem)
    }

    func testPicturesShrinkWithinTheCoresLimits() throws {
        let big = try XCTUnwrap(Picture(image(CGSize(width: 4000, height: 3000), alpha: false).jpegData(compressionQuality: 1)!))
        XCTAssertEqual(big.mime, "image/jpeg")
        XCTAssertLessThanOrEqual(big.data.count, Picture.maxBytes)
        let img = try XCTUnwrap(UIImage(data: big.data)?.cgImage)
        XCTAssertEqual(max(img.width, img.height), Picture.maxSide)
        XCTAssertNil(Picture(Data("not a picture".utf8)))
    }

    private func image(_ size: CGSize, alpha: Bool) -> UIImage {
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        f.opaque = !alpha
        return UIGraphicsImageRenderer(size: size, format: f).image { ctx in
            UIColor.systemTeal.withAlphaComponent(alpha ? 0.5 : 1).setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: size.width / 2, height: size.height))
            UIColor.systemOrange.setFill()
            ctx.fill(CGRect(x: size.width / 2, y: 0, width: size.width / 2, height: size.height))
        }
    }
}
