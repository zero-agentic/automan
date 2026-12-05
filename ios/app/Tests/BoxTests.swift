import XCTest

final class BoxTests: XCTestCase {
    private func state(_ agent: String?, ready: Bool = true, computer: Bool = false) throws -> CoreState {
        let json = """
        {"device":{"ready":\(ready)},"mode":"auto","needs":[]\(computer ? #","computer":{"stoppable":false}"# : "")\(agent.map { ",\"agent\":" + $0 } ?? "")}
        """
        return try JSONDecoder().decode(CoreState.self, from: Data(json.utf8))
    }

    private let running = #"{"task":"t","model":"m","running":true,"steps":1,"cost":0,"tokens":0,"seconds":1}"#
    private let continuable = #"{"task":"t","model":"m","running":false,"end":"steps","steps":1,"cost":0,"tokens":0,"seconds":1,"continuable":true}"#
    private let done = #"{"task":"t","model":"m","running":false,"end":"done","steps":1,"cost":0,"tokens":0,"seconds":1}"#

    // One box, in the mode the state calls for, or none.
    func testModeFollowsTheState() throws {
        func mode(_ st: CoreState?, paired: Bool = true, vpn: Bool = true, setUp: Bool = true) -> BoxMode? {
            BoxMode.of(st, paired: paired, vpnOn: vpn, setUp: setUp)
        }
        XCTAssertEqual(mode(try state(nil)), .start)
        XCTAssertEqual(mode(try state(done)), .start)
        XCTAssertEqual(mode(try state(running)), .send)
        XCTAssertEqual(mode(try state(running), setUp: false), .send)
        XCTAssertEqual(mode(try state(continuable)), .continue)
        XCTAssertEqual(mode(try state(continuable, computer: true)), .start)
        XCTAssertEqual(mode(try state(continuable), setUp: false), nil)
        XCTAssertEqual(mode(try state(nil), setUp: false), nil)
        XCTAssertEqual(mode(try state(running, ready: false)), nil)
        XCTAssertEqual(mode(try state(nil), vpn: false), nil)
        XCTAssertEqual(mode(try state(nil), paired: false), nil)
        XCTAssertEqual(mode(nil), nil)
    }

    func testWhatCanBeSent() {
        let none = Attachments()
        var pic = Attachments()
        pic.loading = 1
        XCTAssertFalse(BoxMode.start.canSend(text: "  \n", none, pending: 0, computer: false))
        XCTAssertTrue(BoxMode.start.canSend(text: "Open Clock", none, pending: 0, computer: false))
        XCTAssertFalse(BoxMode.start.canSend(text: "Open Clock", none, pending: 0, computer: true))
        XCTAssertFalse(BoxMode.send.canSend(text: "and copy it", pic, pending: 0, computer: false))
        XCTAssertFalse(BoxMode.send.canSend(text: "", none, pending: 2, computer: false))
        XCTAssertTrue(BoxMode.continue.canSend(text: "", none, pending: 1, computer: false))
        XCTAssertFalse(BoxMode.continue.canSend(text: "", none, pending: 0, computer: false))
    }
}
