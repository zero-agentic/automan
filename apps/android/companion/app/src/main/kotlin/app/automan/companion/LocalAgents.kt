package app.automan.companion

import org.json.JSONObject

/**
 * Agents on this phone (internal/standalone/agents.go): while the person
 * has them on, the core serves its MCP tools over HTTP on the phone's
 * loopback with a bearer token.
 */
object LocalAgents {

    /** The command that adds Automan to Claude Code, for the person to paste in Termux. */
    fun command(url: String, token: String): String =
        "claude mcp add --transport http automan $url --header \"Authorization: Bearer $token\""

    /**
     * Whether another than Automan's own agent has the phone, in the core's
     * state (standalone.State): an agent on the phone, or Automan on a
     * computer. No task starts here meanwhile.
     */
    fun othersWork(st: JSONObject?): Boolean =
        st?.optJSONObject("remote") != null || st?.optJSONObject("computer") != null
}
