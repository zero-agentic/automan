package app.automan.companion

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Typeface
import android.graphics.drawable.Drawable
import android.text.TextUtils
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextView
import org.json.JSONArray
import org.json.JSONObject

/**
 * A task's steps in a group, as the core's gateway writes them and desktop
 * Automan words them (Words.step), with the summaries of its earlier steps
 * among them; then, while it runs, the summary being written or the answer
 * streaming in, its thinking folded above its words (ui/threadstream.go):
 * the task on the task screen, and a task of the history
 * (PastTaskActivity). The caller adds group to its screen and shows or
 * hides it.
 */
class StepList(private val activity: Activity, private val look: Look) {

    val group: LinearLayout = look.group()

    /** Whether it shows nothing. */
    val empty: Boolean get() = rows.isEmpty()

    private val rows = ArrayList<Row>()
    private val semibold = Typeface.create(Typeface.DEFAULT, 600, false)
    private var thinkingOpen = false
    private var thinking = "" // the answer's thinking, folded unless thinkingOpen

    private enum class Kind { STEP, SUMMARY, SUMMARIZING, FAILED, THINKING, LIVE }

    private class Row(
        val kind: Kind,
        val view: View,
        val mark: TextView,
        val text: TextView,
        val sub: TextView,
        val person: Drawable?,
        val chevron: ImageView?,
        val tags: FrameLayout,
    ) {
        var tagged = Steering.Tags(0, false) // what tags shows
    }

    /**
     * Shows steps (TaskState.Steps) of a task in taskState (gateway.TaskState),
     * with what agent (AgentState) says of its summaries and of the answer
     * being written, keeping the rows it can.
     */
    fun show(steps: JSONArray, taskState: String, agent: JSONObject? = null) {
        val n = steps.length()
        val summaries = AgentState.compactions(agent)
        val lines = AgentState.lines(n, summaries, AgentState.compactFailed(agent))
        val live = AgentState.live(agent)
        thinking = live?.thinking.orEmpty()
        val kinds = lines.map {
            when (it) {
                is AgentState.Line.Step -> Kind.STEP
                is AgentState.Line.Summary -> Kind.SUMMARY
                AgentState.Line.Failed -> Kind.FAILED
            }
        }.toMutableList()
        if (AgentState.compacting(agent)) kinds += Kind.SUMMARIZING
        if (!live?.thinking.isNullOrEmpty()) kinds += Kind.THINKING
        if (!live?.text.isNullOrEmpty()) kinds += Kind.LIVE

        if (rows.size > kinds.size || rows.indices.any { rows[it].kind != kinds[it] }) {
            group.removeAllViews()
            rows.clear()
        }
        val priced = agent?.optBoolean("priced") == true
        for ((i, kind) in kinds.withIndex()) {
            val row = rows.getOrNull(i) ?: row(kind).also {
                rows += it
                look.addRow(group, it.view)
            }
            when (val line = lines.getOrNull(i)) {
                is AgentState.Line.Step -> {
                    val s = steps.optJSONObject(line.index) ?: JSONObject()
                    step(row, Words.step(activity.resources, s, line.index == n - 1, taskState), s.optString("status"))
                    tags(row, Steering.tags(s))
                }
                is AgentState.Line.Summary -> row.text.say(Words.compaction(activity.resources, summaries[line.index], priced))
                else -> when (kind) {
                    Kind.THINKING -> fold(row)
                    Kind.LIVE -> row.text.say(live?.text)
                    else -> {}
                }
            }
        }
    }

    private fun fold(row: Row) {
        row.sub.say(if (thinkingOpen) thinking else "")
        row.chevron?.rotation = if (thinkingOpen) 90f else 0f
    }

    private fun step(row: Row, step: Words.Step, status: String) {
        row.text.say(step.text)
        row.sub.say(step.sub)
        // What waits for the person is amber, and with the step the
        // agent is on, bold (ui/extras.go).
        row.text.setTextColor(if (step.kind == Words.Kind.WAIT) look.amber else look.ink)
        row.text.typeface = if (step.kind == Words.Kind.WAIT || step.kind == Words.Kind.NOW) semibold else Typeface.DEFAULT
        mark(row, step.kind, status)
    }

    // What went with the person's message the step is, under its words.
    private fun tags(row: Row, t: Steering.Tags) {
        if (t == row.tagged) return
        row.tagged = t
        row.tags.removeAllViews()
        messageTags(activity, look, t)?.let { row.tags.addView(it) }
        row.tags.shown(!t.none)
    }

    // A step's mark: what waits, the step the agent is on, the person's own
    // steps (a figure, as in desktop Automan), and how the others ended.
    private fun mark(row: Row, kind: Words.Kind, status: String) {
        val mark = row.mark
        val figure = if (kind == Words.Kind.YOU) row.person else null
        if (mark.compoundDrawablesRelative[0] !== figure) mark.setCompoundDrawablesRelative(figure, null, null, null)
        val (glyph, color) = when {
            kind == Words.Kind.YOU -> "" to look.ink2
            kind == Words.Kind.WAIT -> "…" to look.amber
            kind == Words.Kind.NOW -> "•" to look.accent
            status == "uncertain" -> "✓" to look.amber
            status in NOT_DONE -> "–" to look.ink3
            status in RAN -> "✓" to look.green
            else -> "✕" to look.red
        }
        if (mark.text.toString() != glyph) mark.text = glyph
        mark.setTextColor(color)
    }

    private fun row(kind: Kind): Row {
        val mark = look.text("", Look.BODY, look.ink3, 600)
        val text = look.text("", Look.BODY, look.ink)
        val sub = look.text("", Look.SMALL, look.ink3).apply { setPadding(0, look.dp(2), 0, 0) }
        sub.say("")
        var person: Drawable? = null
        var chevron: ImageView? = null
        var markView: View = mark
        when (kind) {
            Kind.STEP -> person = look.icon(R.drawable.ic_person, look.ink2, 16)
            Kind.SUMMARY -> {
                mark.setCompoundDrawablesRelative(look.icon(R.drawable.ic_layers, look.ink3, 16), null, null, null)
                text.setTextSize(TypedValue.COMPLEX_UNIT_SP, Look.SMALL)
                text.setTextColor(look.ink3)
            }
            Kind.SUMMARIZING -> {
                markView = ProgressBar(activity, null, android.R.attr.progressBarStyleSmall).apply {
                    isIndeterminate = true
                    indeterminateTintList = ColorStateList.valueOf(look.accent)
                }
                text.say(activity.getString(R.string.phone_compacting))
            }
            Kind.FAILED -> {
                mark.setCompoundDrawablesRelative(look.icon(R.drawable.ic_warning, look.amber, 16), null, null, null)
                text.setTextColor(look.ink2)
                text.say(activity.getString(R.string.phone_compact_failed))
            }
            Kind.THINKING -> {
                mark.setCompoundDrawablesRelative(look.icon(R.drawable.ic_bulb, look.ink3, 16), null, null, null)
                text.setTextColor(look.ink3)
                text.say(activity.getString(R.string.phone_thinking))
                chevron = ImageView(activity).apply {
                    setImageDrawable(look.icon(R.drawable.ic_chevron, look.ink3, 16))
                    importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
                }
                sub.setTextIsSelectable(true)
            }
            Kind.LIVE -> {
                mark.text = "•"
                mark.setTextColor(look.accent)
                text.setTextIsSelectable(true)
            }
        }
        val line = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            if (chevron == null) {
                addView(text, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            } else {
                addView(text)
                addView(chevron, LinearLayout.LayoutParams(look.dp(16), look.dp(16)).apply { marginStart = look.dp(4) })
            }
        }
        val tags = FrameLayout(activity).apply {
            setPadding(0, look.dp(4), 0, look.dp(2))
            shown(false)
        }
        val texts = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            addView(line, look.matchWrap())
            addView(tags, look.matchWrap())
            addView(sub)
        }
        val v = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            setPadding(look.dp(14), look.dp(10), look.dp(16), look.dp(10))
            addView(
                markView,
                if (markView === mark) {
                    LinearLayout.LayoutParams(look.dp(22), ViewGroup.LayoutParams.WRAP_CONTENT)
                } else {
                    LinearLayout.LayoutParams(look.dp(14), look.dp(14)).apply {
                        marginEnd = look.dp(8)
                        gravity = Gravity.CENTER_VERTICAL
                    }
                },
            )
            addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        }
        val row = Row(kind, v, mark, text, sub, person, chevron, tags)
        if (kind == Kind.THINKING) {
            look.clickable(v) {
                thinkingOpen = !thinkingOpen
                fold(row)
            }
        }
        return row
    }

    companion object {
        // Steps that ran.
        private val RAN = setOf("settled", "user", "", "running")

        // Steps that did not happen, without anything having gone wrong
        // (ui/extras.go, stepDisplay).
        private val NOT_DONE = setOf(
            "approval_denied", "stopped", "stale", "expired", "user_took_over", "paused",
            "device_locked", "device_offline", "device_needs_setup", "device_paused",
        )
    }
}

/**
 * How much of the model's window the task fills (AgentState.Ring): a ring
 * filled clockwise from the top, as desktop Automan draws it
 * (ui/contextmeter.go, meterRing).
 */
class ContextRing(context: Context, private val strokePx: Float) : View(context) {

    private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeWidth = strokePx
        strokeCap = Paint.Cap.ROUND
    }
    private val oval = RectF()
    private var frac = 0f
    private var color = 0

    fun set(frac: Float, color: Int) {
        if (frac == this.frac && color == this.color) return
        this.frac = frac
        this.color = color
        invalidate()
    }

    override fun onDraw(canvas: Canvas) {
        val inset = strokePx / 2 + paddingLeft
        oval.set(inset, inset, width - inset, height - inset)
        paint.color = color
        paint.alpha = 64
        canvas.drawArc(oval, 0f, 360f, false, paint)
        if (frac <= 0f) return
        paint.alpha = 255
        canvas.drawArc(oval, -90f, 360f * frac, false, paint)
    }
}

/**
 * Under the box of a running task or of one that may go on: the task's
 * model and how much it thinks, a chip that opens the sheet to change them
 * (onChip), and the context ring with its share.
 */
class ModelBar(private val activity: Activity, private val look: Look, onChip: () -> Unit) {

    val view: LinearLayout = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        setPadding(look.dp(2), look.dp(8), look.dp(4), 0)
    }

    private val chip = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        minimumHeight = look.dp(36)
        setPadding(look.dp(12), 0, look.dp(8), 0)
    }
    private val model = look.text("", Look.SMALL, look.ink2, 500).apply {
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
        maxWidth = activity.resources.displayMetrics.widthPixels * 11 / 20
    }
    private val level = look.text("", Look.SMALL, look.ink2, 500).apply {
        setCompoundDrawablesRelative(look.icon(R.drawable.ic_bulb, look.ink2, 14), null, null, null)
        compoundDrawablePadding = look.dp(2)
        maxLines = 1
    }
    private val ring = ContextRing(activity, look.dp(2).toFloat())
    private val share = look.text("", Look.SMALL, look.ink2).apply {
        fontFeatureSettings = "tnum"
        setPadding(look.dp(6), 0, 0, 0)
    }
    private val meter = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        addView(ring, LinearLayout.LayoutParams(look.dp(16), look.dp(16)))
        addView(share)
    }

    init {
        chip.addView(model)
        chip.addView(
            level,
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
                marginStart = look.dp(8)
            },
        )
        chip.addView(
            ImageView(activity).apply {
                setImageDrawable(look.icon(R.drawable.ic_expand, look.ink3, 16))
                importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            },
            LinearLayout.LayoutParams(look.dp(16), look.dp(16)).apply { marginStart = look.dp(2) },
        )
        look.tappable(chip, look.groupBg, 18) { onChip() }
        view.addView(chip)
        view.addView(View(activity), LinearLayout.LayoutParams(0, 0, 1f))
        view.addView(meter)
    }

    /** Shows agent's model, its thinking and its context; enabled says the chip may change them. */
    fun show(agent: JSONObject, enabled: Boolean) {
        val res = activity.resources
        val m = AgentState.model(agent)
        val label = ModelServices.byId(activity, m.service)?.modelLabel(m.model) ?: m.model
        model.say(label)
        val reasons = m.levels.isNotEmpty()
        level.say(if (reasons) Thinking.short(res, m.used) else "")
        chip.contentDescription = if (reasons) {
            label + ", " + res.getString(R.string.phone_reasoning_level, Thinking.name(res, m.used))
        } else {
            label
        }
        look.enable(chip, enabled)

        val r = AgentState.ring(agent)
        meter.shown(r != null)
        if (r != null) {
            val color = if (r.warn) look.amber else look.ink2
            ring.set(r.percent / 100f, color)
            share.setTextColor(color)
            share.say(res.getString(if (r.about) R.string.phone_context_percent_about else R.string.phone_context_percent, r.percent))
            meter.contentDescription = res.getString(
                if (r.about) R.string.phone_context_about else R.string.phone_context,
                r.percent,
                Words.tokenCount(r.tokens),
                Words.tokenCount(r.window),
            )
        }
    }
}


/**
 * How a task ended, on a card: its mark and title, why, and what it used.
 * The task screen's has Dismiss (onDismiss); a task of the history's
 * (PastTaskActivity) has none. The caller adds view to its screen and shows
 * or hides it.
 */
class EndCard(private val activity: Activity, private val look: Look, onDismiss: (() -> Unit)? = null) {

    val view: LinearLayout = look.card()

    private val mark = look.text("", Look.BODY, look.green, 600).apply { setPadding(0, 0, look.dp(8), 0) }
    private val title = look.text("", Look.BODY, look.ink, 600)
    private val reason = look.text("", Look.BODY, look.ink2).apply {
        setPadding(0, look.dp(6), 0, 0)
        setTextIsSelectable(true)
    }
    private val usage = look.text("", Look.SMALL, look.ink3).apply { setPadding(0, look.dp(4), 0, 0) }

    init {
        val top = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            addView(mark)
            addView(title, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        }
        if (onDismiss != null) top.addView(look.button(activity.getString(R.string.phone_dismiss), Look.Kind.PLAIN) { onDismiss() })
        view.addView(top, look.matchWrap())
        view.addView(reason, look.matchWrap())
        view.addView(usage, look.matchWrap())
    }

    /** Shows how the agent ended its task (AgentState), as the task screen says it. */
    fun show(agent: JSONObject) {
        val res = activity.resources
        val (t, why) = Words.end(res, agent)
        show(agent.optString("end"), t, why, Words.usage(res, agent))
    }

    /** Shows an end (a harness.End, or a past task's outcome) with its title, why it ended and what the task used. */
    fun show(end: String, title: String, why: String, used: String) {
        mark.text = if (end == "done") "✓" else "●"
        mark.setTextColor(color(look, end))
        this.title.say(title)
        reason.say(why)
        usage.say(used)
    }

    companion object {
        /** The color of an end: done, stopped by the person, or neither (a limit, a failure). */
        fun color(look: Look, end: String): Int = when (end) {
            "done" -> look.green
            "stopped" -> look.ink3
            else -> look.amber
        }
    }
}
