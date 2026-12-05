package app.automan.companion

import android.content.res.Resources
import org.json.JSONObject

/**
 * When Automan asks the person first (policy.Mode): the default in
 * Settings, and each task's own, as desktop Automan's mode menu has them
 * (docs/DESIGN.md, "Permission modes").
 */
object PermissionMode {

    /** policy.Mode's values, from the strictest. */
    val ALL = listOf("read_only", "rules", "auto", "full")

    /** The phone cores' default (P12). */
    const val DEFAULT = "auto"

    const val FULL = "full"

    /** A task's mode, and whether the person chose it; else it follows the default. */
    data class Choice(val mode: String, val chosen: Boolean)

    /** The default the core's state says (state.mode); "" until it says one. */
    fun default(st: JSONObject?): String = st?.optString("mode")?.takeIf { it in ALL }.orEmpty()

    /** How many ask rules the person has (state.ask_rules), which Rules asks about. */
    fun askRules(st: JSONObject?): Int = maxOf(0, st?.optInt("ask_rules") ?: 0)

    /** The mode of the core's agent (agent.mode, agent.mode_set); def when it names none. */
    fun of(agent: JSONObject, def: String): Choice {
        val m = agent.optString("mode").takeIf { it in ALL }
        return Choice(m ?: def, m != null && agent.optBoolean("mode_set"))
    }

    fun name(res: Resources, mode: String): String = when (mode) {
        "read_only" -> res.getString(R.string.phone_mode_read_only)
        "rules" -> res.getString(R.string.phone_mode_rules)
        "auto" -> res.getString(R.string.phone_mode_auto)
        "full" -> res.getString(R.string.phone_mode_full)
        else -> mode
    }

    /** What asks in mode, the person's rules counted in Rules (desktop: modeRulesDesc). */
    fun about(res: Resources, mode: String, rules: Int): String = when (mode) {
        "read_only" -> res.getString(R.string.phone_mode_read_only_about)
        "rules" -> if (rules == 0) {
            res.getString(R.string.phone_mode_rules_about_none)
        } else {
            res.getQuantityString(R.plurals.phone_mode_rules_about, rules, rules)
        }
        "auto" -> res.getString(R.string.phone_mode_auto_about)
        "full" -> res.getString(R.string.phone_mode_full_about)
        else -> ""
    }

    fun icon(mode: String): Int = when (mode) {
        "read_only" -> R.drawable.ic_mode_read_only
        "rules" -> R.drawable.ic_mode_rules
        "full" -> R.drawable.ic_mode_full
        else -> R.drawable.ic_mode_auto
    }
}
