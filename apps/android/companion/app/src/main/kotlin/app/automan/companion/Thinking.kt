package app.automan.companion

import android.content.res.Resources

/**
 * How much the model thinks before it answers (ai.ThinkingLevel): the
 * person's choice, and the level a model takes of it, as desktop Automan's
 * reasoning menu has them (apps/desktop/ui/composerreason.go).
 */
object Thinking {

    /** ai.ThinkingLevels, from none to the most. */
    val LEVELS = listOf("off", "minimal", "low", "medium", "high", "xhigh", "max")

    /** The levels the menu offers where the model has them (operator.ThinkingLevels). */
    private val MENU = listOf("off", "low", "medium", "high", "xhigh", "max")

    /** operator.DefaultThinking. */
    const val DEFAULT = "medium"

    /** The menu's levels of a model that offers levels; none for one that does not reason. */
    fun choices(levels: List<String>): List<String> = MENU.filter { it in levels }

    /**
     * The level a model that offers levels goes at when the person chose
     * level (ai.ClampThinkingLevel): the next above it the model offers,
     * else the next below; off for a model that does not reason.
     */
    fun clamp(levels: List<String>, level: String): String {
        if (level in levels) return level
        val i = LEVELS.indexOf(level)
        if (i < 0) return levels.firstOrNull() ?: "off"
        LEVELS.drop(i).firstOrNull { it in levels }?.let { return it }
        LEVELS.take(i).lastOrNull { it in levels }?.let { return it }
        return levels.firstOrNull() ?: "off"
    }

    fun name(res: Resources, level: String): String = when (level) {
        "off" -> res.getString(R.string.phone_reason_off)
        "minimal" -> res.getString(R.string.phone_reason_minimal)
        "low" -> res.getString(R.string.phone_reason_low)
        "medium" -> res.getString(R.string.phone_reason_medium)
        "high" -> res.getString(R.string.phone_reason_high)
        "xhigh" -> res.getString(R.string.phone_reason_xhigh)
        "max" -> res.getString(R.string.phone_reason_max)
        else -> level
    }

    /** What a level of the menu does (desktop: levelAbout); "" for one the menu does not offer. */
    fun about(res: Resources, level: String): String = when (level) {
        "off" -> res.getString(R.string.phone_reason_off_about)
        "low" -> res.getString(R.string.phone_reason_low_about)
        "medium" -> res.getString(R.string.phone_reason_medium_about)
        "high" -> res.getString(R.string.phone_reason_high_about)
        "xhigh" -> res.getString(R.string.phone_reason_xhigh_about)
        "max" -> res.getString(R.string.phone_reason_max_about)
        else -> ""
    }

    /** A level on the corner of the Reasoning button, the same in every language (desktop: levelTag); "" for off. */
    fun tag(level: String): String = when (level) {
        "minimal" -> "MN"
        "low" -> "L"
        "medium" -> "M"
        "high" -> "H"
        "xhigh" -> "XH"
        "max" -> "MX"
        else -> ""
    }
}
