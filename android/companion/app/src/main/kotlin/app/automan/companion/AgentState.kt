package app.automan.companion

import org.json.JSONArray
import org.json.JSONObject

/**
 * What the core's agent state (internal/standalone, AgentState) says of the
 * task's model and of the answer it writes: the model and its thinking, how
 * much of the model's window the task fills, the summaries of its earlier
 * steps, and the words and thinking as they stream in
 * (docs/notes/standalone-phone.md, the screens' contract).
 */
object AgentState {

    /** The task's model, and the thinking level its requests go at among those it offers (none: it does not reason). */
    data class Model(val service: String, val model: String, val used: String, val levels: List<String>)

    fun model(agent: JSONObject): Model = Model(
        agent.optString("service"),
        agent.optString("model"),
        agent.optString("thinking_used"),
        strings(agent.optJSONArray("levels")),
    )

    /** The context ring: how full the window is, in percent; about says it is an estimate. */
    data class Ring(val percent: Int, val tokens: Long, val window: Long, val about: Boolean) {
        /** From this share the ring is amber (ui/contextmeter.go, meterWarn). */
        val warn: Boolean get() = percent >= WARN
    }

    /** The ring, or null before an answer told the size, or when the window is unknown. */
    fun ring(agent: JSONObject?): Ring? {
        val c = agent?.optJSONObject("context") ?: return null
        val tokens = c.optLong("tokens")
        val window = c.optLong("window")
        if (tokens <= 0 || window <= 0) return null
        return Ring((minOf(100L, tokens * 100 / window)).toInt(), tokens, window, c.optBoolean("estimated"))
    }

    /** A summary of the task's earlier steps (CompactionState). */
    data class Compaction(val ms: Long, val tokensBefore: Long, val cost: Double, val tokens: Long)

    fun compactions(agent: JSONObject?): List<Compaction> {
        val a = agent?.optJSONArray("compactions") ?: return emptyList()
        return (0 until a.length()).mapNotNull { i ->
            a.optJSONObject(i)?.let { Compaction(it.optLong("ms"), it.optLong("tokens_before"), it.optDouble("cost", 0.0), it.optLong("tokens")) }
        }
    }

    /** Whether a summary of the earlier steps is being written. */
    fun compacting(agent: JSONObject?): Boolean = agent?.optJSONObject("compacting") != null

    /** Whether the last summary failed, the task going on without it. */
    fun compactFailed(agent: JSONObject?): Boolean = agent?.optBoolean("compact_failed") == true

    /** The answer being written, as far as it came. */
    data class Live(val text: String, val thinking: String)

    fun live(agent: JSONObject?): Live? {
        val l = agent?.optJSONObject("live") ?: return null
        val live = Live(l.optString("text"), l.optString("thinking"))
        return live.takeIf { it.text.isNotEmpty() || it.thinking.isNotEmpty() }
    }

    /**
     * Where the summaries go among steps written at stepMs: each before the
     * first step written after it, the rest at the end. Each entry is a
     * step's index, or -1 - i for the i-th summary.
     */
    fun order(stepMs: List<Long>, summaries: List<Compaction>): List<Int> {
        val out = ArrayList<Int>(stepMs.size + summaries.size)
        var j = 0
        for ((i, ms) in stepMs.withIndex()) {
            while (j < summaries.size && summaries[j].ms < ms) out += -1 - j++
            out += i
        }
        while (j < summaries.size) out += -1 - j++
        return out
    }

    private fun strings(a: JSONArray?): List<String> =
        if (a == null) emptyList() else (0 until a.length()).map { a.optString(it) }.filter { it.isNotEmpty() }

    private const val WARN = 80
}
