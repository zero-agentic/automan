package app.automan.companion

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentStateTest {

    // An agent as the control socket sends it (standalone-phone.md, the screens' contract).
    private val running = JSONObject(
        """{"task":"Open Settings","service":"anthropic","model":"claude-opus-5-5","running":true,"priced":true,
        "thinking":"max","thinking_used":"max","levels":["low","medium","high","xhigh","max"],
        "context":{"tokens":850000,"window":1000000,"estimated":true},
        "compacting":{"reason":"threshold","started_ms":1764900000000},
        "compactions":[{"ms":1764900000100,"reason":"threshold","tokens_before":182000,"cost":0.02,"tokens":1244}],
        "compact_failed":true,
        "live":{"text":"Settings is open.","thinking":"Looking for Settings."}}""",
    )

    @Test
    fun readsTheModelAndItsThinking() {
        assertEquals(
            AgentState.Model("anthropic", "claude-opus-5-5", "max", listOf("low", "medium", "high", "xhigh", "max")),
            AgentState.model(running),
        )
        // A model that does not reason: no levels.
        assertEquals(emptyList<String>(), AgentState.model(JSONObject("""{"thinking":"medium","thinking_used":"off"}""")).levels)
    }

    @Test
    fun ringsFromTheFirstAnswerWhenTheWindowIsKnown() {
        val r = AgentState.ring(running)!!
        assertEquals(85, r.percent)
        assertTrue(r.warn && r.about)
        assertFalse(AgentState.Ring(79, 0, 0, false).warn)
        assertTrue(AgentState.Ring(80, 0, 0, false).warn)
        assertEquals(100, AgentState.ring(JSONObject("""{"context":{"tokens":300,"window":200}}"""))!!.percent)
        // Before the first answer, and with a window nobody knows.
        assertNull(AgentState.ring(JSONObject("""{"context":{"tokens":0,"window":1000000}}""")))
        assertNull(AgentState.ring(JSONObject("""{"context":{"tokens":5000,"window":0}}""")))
        assertNull(AgentState.ring(null))
    }

    @Test
    fun readsTheSummariesAndTheAnswerBeingWritten() {
        assertEquals(listOf(AgentState.Compaction(1764900000100, 182000, 0.02, 1244)), AgentState.compactions(running))
        assertTrue(AgentState.compacting(running) && AgentState.compactFailed(running))
        assertEquals(AgentState.Live("Settings is open.", "Looking for Settings."), AgentState.live(running))

        val ended = JSONObject("""{"running":false,"context":{"tokens":1,"window":2}}""")
        assertEquals(emptyList<AgentState.Compaction>(), AgentState.compactions(ended))
        assertFalse(AgentState.compacting(ended) || AgentState.compactFailed(ended))
        assertNull(AgentState.live(ended))
        assertNull(AgentState.live(JSONObject("""{"live":{}}""")))
    }

    @Test
    fun putsEachSummaryBeforeTheFirstStepAfterIt() {
        fun c(ms: Long) = AgentState.Compaction(ms, 0, 0.0, 0)
        assertEquals(listOf(0, -1, 1, 2, -2), AgentState.order(listOf(10, 30, 40), listOf(c(20), c(50))))
        assertEquals(listOf(-1, 0), AgentState.order(listOf(10), listOf(c(5))))
        assertEquals(listOf(-1), AgentState.order(emptyList(), listOf(c(5))))
        assertEquals(listOf(0, 1), AgentState.order(listOf(10, 20), emptyList()))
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
