package app.automan.companion

import app.automan.companion.AgentState.Line
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentStateTest {

    // An agent as the control socket sends it (standalone-phone.md, the screens' contract).
    private val running = JSONObject(
        """{"task":"Open Settings","service":"openai-compatible","base_url":"http://10.0.0.2:8080/v1","model":"kimi-k3",
        "running":true,"priced":true,
        "thinking":"max","thinking_used":"max","levels":["low","medium","high","xhigh","max"],
        "context":{"tokens":850000,"window":1000000,"estimated":true},
        "compacting":{"reason":"threshold","started_ms":1764900000000},
        "compactions":[{"ms":1764900000100,"step":3,"reason":"threshold","tokens_before":182000,"cost":0.02,"tokens":1244}],
        "compact_failed":{"ms":1764900000200,"step":4},
        "live":{"text":"Settings is open.","thinking":"Looking for Settings."}}""",
    )

    @Test
    fun readsTheModelAndItsThinking() {
        assertEquals(
            AgentState.Model("openai-compatible", "kimi-k3", "http://10.0.0.2:8080/v1", "max", listOf("low", "medium", "high", "xhigh", "max")),
            AgentState.model(running),
        )
        // A model that does not reason, at its service's own address.
        val plain = AgentState.model(JSONObject("""{"thinking":"medium","thinking_used":"off"}"""))
        assertEquals(emptyList<String>(), plain.levels)
        assertEquals("", plain.baseUrl)
    }

    @Test
    fun ringsWhenTheWindowIsKnown() {
        val r = AgentState.ring(running)!!
        assertEquals(85, r.percent)
        assertTrue(r.warn && r.about)
        assertFalse(AgentState.Ring(79, 0, 0, false).warn)
        assertTrue(AgentState.Ring(80, 0, 0, false).warn)
        assertEquals(100, AgentState.ring(JSONObject("""{"context":{"tokens":300,"window":200}}"""))!!.percent)
        // Before the first answer: 0%, and not an estimate.
        assertEquals(
            AgentState.Ring(0, 0, 1000000, false),
            AgentState.ring(JSONObject("""{"context":{"tokens":0,"window":1000000,"estimated":true}}""")),
        )
        // The model's window until the state has one, and a new task's.
        assertEquals(50, AgentState.ring(JSONObject("""{"context":{"tokens":5000,"window":0}}"""), 10000)!!.percent)
        assertEquals(AgentState.Ring(0, 0, 200000, false), AgentState.ring(null, 200000))
        // A window nobody knows.
        assertNull(AgentState.ring(JSONObject("""{"context":{"tokens":5000,"window":0}}""")))
        assertNull(AgentState.ring(null))
    }

    @Test
    fun readsTheSummariesAndTheAnswerBeingWritten() {
        assertEquals(listOf(AgentState.Compaction(1764900000100, 3, 182000, 0.02, 1244)), AgentState.compactions(running))
        assertTrue(AgentState.compacting(running))
        assertEquals(AgentState.Failed(1764900000200, 4), AgentState.compactFailed(running))
        assertEquals(AgentState.Live("Settings is open.", "Looking for Settings."), AgentState.live(running))

        val ended = JSONObject("""{"running":false,"context":{"tokens":1,"window":2}}""")
        assertEquals(emptyList<AgentState.Compaction>(), AgentState.compactions(ended))
        assertFalse(AgentState.compacting(ended))
        assertNull(AgentState.compactFailed(ended))
        assertNull(AgentState.live(ended))
        assertNull(AgentState.live(JSONObject("""{"live":{}}""")))
    }

    @Test
    fun placesEachSummaryBeforeTheStepItNames() {
        fun c(step: Int, ms: Long) = AgentState.Compaction(ms, step, 0, 0.0, 0)
        val s = (0..2).map { Line.Step(it) }
        // Before the first step, between two, and after them all.
        assertEquals(
            listOf(Line.Summary(0), s[0], s[1], Line.Summary(1), s[2], Line.Summary(2)),
            AgentState.lines(3, listOf(c(0, 10), c(2, 20), c(3, 30)), null),
        )
        // The failed one at its own step; at the same step, oldest first.
        assertEquals(
            listOf(s[0], Line.Summary(0), Line.Failed, s[1], s[2]),
            AgentState.lines(3, listOf(c(1, 10)), AgentState.Failed(20, 1)),
        )
        assertEquals(
            listOf(s[0], Line.Failed, Line.Summary(0), s[1], s[2]),
            AgentState.lines(3, listOf(c(1, 30)), AgentState.Failed(20, 1)),
        )
        // A step past the steps shown goes after them; no steps yet.
        assertEquals(listOf(s[0], Line.Summary(0)), AgentState.lines(1, listOf(c(5, 10)), null))
        assertEquals(listOf(Line.Failed), AgentState.lines(0, emptyList(), AgentState.Failed(10, 0)))
        assertEquals(s, AgentState.lines(3, emptyList(), null))
    }

    @Test
    fun countsTokensInShort() {
        assertEquals("950", Words.tokenCount(950))
        assertEquals("182K", Words.tokenCount(182_400))
        assertEquals("1M", Words.tokenCount(1_000_000))
        assertEquals("1M", Words.tokenCount(1_048_576))
        assertEquals("1.2M", Words.tokenCount(1_234_567))
    }
}
