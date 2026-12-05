import XCTest

final class StateTests: XCTestCase {
    private func agent(_ json: String) throws -> AgentState {
        try JSONDecoder().decode(AgentState.self, from: Data(json.utf8))
    }

    // An agent as the core sends it (docs/notes/standalone-phone.md, the screens' contract).
    func testDecodesTheScreensContract() throws {
        let a = try agent("""
        {"task":"Open Settings","model":"kimi-k3","service":"openai-compatible","base_url":"http://10.0.0.2:8080/v1",
         "running":true,"steps":4,"cost":0.1,"tokens":900000,"seconds":40,"priced":true,
         "thinking":"max","thinking_used":"high","levels":["off","low","medium","high"],
         "context":{"tokens":850000,"window":1000000,"estimated":true},
         "compacting":{"reason":"threshold","started_ms":1764900000000},
         "compactions":[{"ms":1764900000100,"step":3,"reason":"threshold","tokens_before":182000,"cost":0.02,"tokens":1244}],
         "compact_failed":{"ms":1764900000200,"step":4},
         "live":{"text":"Settings is open."}}
        """)
        XCTAssertEqual(a.base_url, "http://10.0.0.2:8080/v1")
        XCTAssertEqual(a.thinking_used, "high")
        XCTAssertEqual(a.levels, ["off", "low", "medium", "high"])
        XCTAssertEqual(a.context, ContextState(tokens: 850_000, window: 1_000_000, estimated: true))
        XCTAssertEqual(a.compactions, [CompactionState(ms: 1_764_900_000_100, step: 3, reason: "threshold",
                                                       tokens_before: 182_000, cost: 0.02, tokens: 1244)])
        XCTAssertEqual(a.compact_failed, CompactFailedState(ms: 1_764_900_000_200, step: 4))
        XCTAssertEqual(a.live, LiveState(text: "Settings is open.", thinking: nil))

        let past = try agent("""
        {"task":"Look","model":"m","running":false,"end":"done","steps":1,"cost":0,"tokens":10,"seconds":3,
         "thinking":"medium","thinking_used":"off","context":{"tokens":0,"window":0,"estimated":false}}
        """)
        XCTAssertNil(past.base_url)
        XCTAssertNil(past.levels)
        XCTAssertNil(past.compactions)
        XCTAssertNil(past.compact_failed)
        XCTAssertNil(past.live)
    }

    func testPlacesSummariesWhereTheyHappened() throws {
        func c(_ step: Int, _ ms: Int64) -> CompactionState {
            CompactionState(ms: ms, step: step, reason: "threshold", tokens_before: 0, cost: 0, tokens: 0)
        }
        var a = try agent(#"{"task":"t","model":"m","running":true,"steps":3,"cost":0,"tokens":0,"seconds":0}"#)
        XCTAssertEqual(a.lines(steps: 3), [.step(0), .step(1), .step(2)])

        a.compactions = [c(0, 10), c(2, 20), c(3, 30)]
        XCTAssertEqual(a.lines(steps: 3), [.summary(c(0, 10)), .step(0), .step(1), .summary(c(2, 20)), .step(2), .summary(c(3, 30))])

        a.compactions = [c(1, 10)]
        a.compact_failed = CompactFailedState(ms: 20, step: 1)
        XCTAssertEqual(a.lines(steps: 3), [.step(0), .summary(c(1, 10)), .failed, .step(1), .step(2)])
        a.compactions = [c(1, 30)]
        XCTAssertEqual(a.lines(steps: 3), [.step(0), .failed, .summary(c(1, 30)), .step(1), .step(2)])

        // A step past those shown goes after them; no steps yet.
        a.compactions = [c(5, 10)]
        a.compact_failed = nil
        XCTAssertEqual(a.lines(steps: 1), [.step(0), .summary(c(5, 10))])
        XCTAssertEqual(a.lines(steps: 0), [.summary(c(5, 10))])
    }

    // The default mode in the state, the task's in its agent; a new task's in its draft.
    func testReadsThePermissionModes() throws {
        let st = try JSONDecoder().decode(CoreState.self, from: Data("""
        {"device":{"ready":true},"mode":"full","ask_rules":3,"needs":[],
         "agent":{"task":"t","model":"m","running":true,"steps":1,"cost":0,"tokens":0,"seconds":1,"mode":"read_only","mode_set":true}}
        """.utf8))
        XCTAssertEqual(PermissionMode.standard(of: st), "full")
        XCTAssertEqual(st.ask_rules, 3)
        XCTAssertEqual(PermissionMode.choice(st.agent, draft: "", standard: "full"), PermissionMode.Choice(mode: "read_only", chosen: true))

        let following = try agent(#"{"task":"t","model":"m","running":true,"steps":1,"cost":0,"tokens":0,"seconds":1,"mode":"rules","mode_set":false}"#)
        XCTAssertEqual(PermissionMode.choice(following, draft: "full", standard: "rules"), PermissionMode.Choice(mode: "rules", chosen: false))
        // A past task's record without a mode follows the default.
        let past = try agent(#"{"task":"t","model":"m","running":false,"steps":1,"cost":0,"tokens":0,"seconds":1}"#)
        XCTAssertEqual(PermissionMode.choice(past, draft: "", standard: "auto"), PermissionMode.Choice(mode: "auto", chosen: false))

        XCTAssertEqual(PermissionMode.choice(nil, draft: "", standard: "auto"), PermissionMode.Choice(mode: "auto", chosen: false))
        XCTAssertEqual(PermissionMode.choice(nil, draft: "full", standard: "auto"), PermissionMode.Choice(mode: "full", chosen: true))
        XCTAssertNil(PermissionMode.standard(of: nil))
    }

    // As ai.ClampThinkingLevel: the level, else the next above, else the next below.
    func testClampsLikeTheCore() {
        let opus = ["low", "medium", "high", "xhigh", "max"]
        XCTAssertEqual(Reasoning.clamp("medium", to: opus), "medium")
        XCTAssertEqual(Reasoning.clamp("off", to: opus), "low")
        XCTAssertEqual(Reasoning.clamp("max", to: ["off", "low", "medium", "high"]), "high")
        XCTAssertEqual(Reasoning.clamp("minimal", to: ["off", "high"]), "high")
        XCTAssertEqual(Reasoning.clamp("medium", to: []), "off")
        XCTAssertEqual(Reasoning.clamp("most", to: opus), "low")
        XCTAssertEqual(Reasoning.choices(["off", "minimal", "low", "medium", "high"]), ["off", "low", "medium", "high"])
    }
}
