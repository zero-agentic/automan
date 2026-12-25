import XCTest

final class BoxTests: XCTestCase {
    private func state(_ agent: String?, ready: Bool = true, computer: Bool = false, need: String? = nil) throws -> CoreState {
        let needs = need.map { #"[{"id":"n","kind":"\#($0)","title":"t"}]"# } ?? "[]"
        let json = """
        {"device":{"ready":\(ready)},"mode":"auto","needs":\(needs)\(computer ? #","computer":{"stoppable":false}"# : "")\(agent.map { ",\"agent\":" + $0 } ?? "")}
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
        // While a request waits, the box answers it.
        XCTAssertEqual(mode(try state(running, need: "approval")), .deny)
        XCTAssertEqual(mode(try state(running, need: "handoff")), .done)
        XCTAssertEqual(mode(try state(continuable)), .continue)
        XCTAssertEqual(mode(try state(continuable, computer: true)), .start)
        XCTAssertEqual(mode(try state(continuable), setUp: false), nil)
        XCTAssertEqual(mode(try state(nil), setUp: false), nil)
        XCTAssertEqual(mode(try state(running, ready: false)), nil)
        XCTAssertEqual(mode(try state(nil), vpn: false), nil)
        XCTAssertEqual(mode(try state(nil), paired: false), nil)
        XCTAssertEqual(mode(nil), nil)
    }

    // Words sent as the box turns to an answer were not meant for it.
    func testHoldsAsItTurnsToAnAnswer() {
        let t = Date(timeIntervalSince1970: 1000)
        let send = BoxRole(mode: .send), a = BoxRole(mode: .deny, need: "a"), b = BoxRole(mode: .deny, need: "b")
        var hold = BoxHold()
        hold.turned(from: BoxRole(mode: .start), to: send, at: t)
        XCTAssertFalse(hold.holds(at: t))
        for (from, to) in [(send, a), (a, b), (b, send)] {
            var hold = BoxHold()
            hold.turned(from: from, to: to, at: t)
            XCTAssertTrue(hold.holds(at: t + 0.4))
            XCTAssertFalse(hold.holds(at: t + 0.5))
        }
    }

    func testWhatCanBeSent() {
        let none = Attachments()
        var pic = Attachments()
        pic.loading = 1
        XCTAssertFalse(BoxMode.start.canSend(text: "  \n", none, computer: false))
        XCTAssertTrue(BoxMode.start.canSend(text: "Open Clock", none, computer: false))
        XCTAssertFalse(BoxMode.start.canSend(text: "Open Clock", none, computer: true))
        XCTAssertTrue(BoxMode.send.canSend(text: "go back", none, computer: true))
        XCTAssertFalse(BoxMode.send.canSend(text: "and copy it", pic, computer: false))
        // Continue needs words or pictures.
        XCTAssertFalse(BoxMode.continue.canSend(text: "", none, computer: false))
        // An answer takes words; the task's pictures stay with the task.
        XCTAssertFalse(BoxMode.deny.canSend(text: " ", none, computer: false))
        XCTAssertTrue(BoxMode.done.canSend(text: "signed in", pic, computer: false))
    }
}
