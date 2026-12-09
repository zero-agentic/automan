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

    /**
     * The task's model, the address its requests go to ("" for the service's
     * own), and the thinking level they go at among those it offers (none:
     * it does not reason).
     */
    data class Model(val service: String, val model: String, val baseUrl: String, val used: String, val levels: List<String>)

    fun model(agent: JSONObject): Model = Model(
        agent.optString("service"),
        agent.optString("model"),
        agent.optString("base_url"),
        agent.optString("thinking_used"),
        strings(agent.optJSONArray("levels")),
    )

    /**
     * The context meter: how full the window is, in percent, of how many
     * tokens; about says the count is an estimate (after a summary), and
     * neither is said before the first answer (no tokens).
     */
    data class Ring(val percent: Int, val tokens: Long, val window: Long, val about: Boolean) {
        /** From this share the ring is amber (apps/desktop/ui/contextmeter.go, meterWarn). */
        val warn: Boolean get() = percent >= WARN
    }

    /**
     * The meter of agent's task, or of a new task (agent null), as desktop
     * Automan's (contextMeter): the window is the state's, else the
     * model's (window); 0% before the first answer; null while nobody knows
     * the window.
     */
    fun ring(agent: JSONObject?, window: Long = 0): Ring? {
        val c = agent?.optJSONObject("context")
        val tokens = maxOf(0L, c?.optLong("tokens") ?: 0)
        val w = c?.optLong("window")?.takeIf { it > 0 } ?: window
        if (w <= 0) return null
        return Ring((minOf(100L, tokens * 100 / w)).toInt(), tokens, w, tokens > 0 && c?.optBoolean("estimated") == true)
    }

    /** A summary of the task's earlier steps (CompactionState): it goes before the step at index step. */
    data class Compaction(val ms: Long, val step: Int, val tokensBefore: Long, val cost: Double, val tokens: Long)

    fun compactions(agent: JSONObject?): List<Compaction> {
        val a = agent?.optJSONArray("compactions") ?: return emptyList()
        return (0 until a.length()).mapNotNull { i ->
            a.optJSONObject(i)?.let {
                Compaction(it.optLong("ms"), it.optInt("step"), it.optLong("tokens_before"), it.optDouble("cost", 0.0), it.optLong("tokens"))
            }
        }
    }

    /** Whether a summary of the earlier steps is being written. */
    fun compacting(agent: JSONObject?): Boolean = agent?.optJSONObject("compacting") != null

    /** The last summary when it failed and the task went on without it (CompactFailedState). */
    data class Failed(val ms: Long, val step: Int)

    fun compactFailed(agent: JSONObject?): Failed? =
        agent?.optJSONObject("compact_failed")?.let { Failed(it.optLong("ms"), it.optInt("step")) }

    /** The answer being written, as far as it came. */
    data class Live(val text: String, val thinking: String)

    fun live(agent: JSONObject?): Live? {
        val l = agent?.optJSONObject("live") ?: return null
        val live = Live(l.optString("text"), l.optString("thinking"))
        return live.takeIf { it.text.isNotEmpty() || it.thinking.isNotEmpty() }
    }

    /** A line among a task's steps: a step, a summary, or the summary that failed. */
    sealed interface Line {
        data class Step(val index: Int) : Line
        data class Summary(val index: Int) : Line
        data object Failed : Line
    }

    /**
     * steps steps with the summaries and the failed one before the step
     * their step names, oldest first; past the last step, after them all.
     */
    fun lines(steps: Int, summaries: List<Compaction>, failed: Failed?): List<Line> {
        val extra = (summaries.mapIndexed { i, c -> Placed(c.step, c.ms, Line.Summary(i)) } +
            listOfNotNull(failed?.let { Placed(it.step, it.ms, Line.Failed) }))
            .map { it.copy(step = it.step.coerceIn(0, steps)) }
            .sortedWith(compareBy({ it.step }, { it.ms }))
        val out = ArrayList<Line>(steps + extra.size)
        var j = 0
        for (i in 0..steps) {
            while (j < extra.size && extra[j].step == i) out += extra[j++].line
            if (i < steps) out += Line.Step(i)
        }
        return out
    }

    private data class Placed(val step: Int, val ms: Long, val line: Line)

    private fun strings(a: JSONArray?): List<String> =
        if (a == null) emptyList() else (0 until a.length()).map { a.optString(it) }.filter { it.isNotEmpty() }

    private const val WARN = 80
}
