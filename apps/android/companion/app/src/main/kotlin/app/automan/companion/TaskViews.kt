package app.automan.companion

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Typeface
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.text.TextUtils
import android.text.method.LinkMovementMethod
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
 * streaming in, its thinking folded above its words (apps/desktop/ui/threadstream.go):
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
        // agent is on, bold (apps/desktop/ui/extras.go).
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
            Kind.STEP -> person = look.icon(R.drawable.ic_said, look.accent, 16)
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
        // (apps/desktop/ui/extras.go, stepDisplay).
        private val NOT_DONE = setOf(
            "approval_denied", "stopped", "stale", "expired", "user_took_over", "paused",
            "device_locked", "device_offline", "device_needs_setup", "device_paused",
        )
    }
}

/**
 * How much of the model's window the task fills (AgentState.Ring): a ring
 * filled clockwise from the top, as desktop Automan draws it
 * (apps/desktop/ui/contextmeter.go, meterRing).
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
 * How a task ended, on a card: its mark and title, why, and what it used.
 * The task screen's has Dismiss (onDismiss); a task of the history's
 * (PastTaskActivity) has none. The caller adds view to its screen and shows
 * or hides it.
 */
class EndCard(private val activity: Activity, private val look: Look, private val onDismiss: (() -> Unit)? = null) {

    val view: LinearLayout = look.card()

    private val mark = look.text("", Look.BODY, look.green, 600).apply { setPadding(0, 0, look.dp(8), 0) }
    private val title = look.text("", Look.BODY, look.ink, 600)
    private val reason = look.text("", Look.BODY, look.ink2).apply {
        setPadding(0, look.dp(6), 0, 0)
        setTextIsSelectable(true)
        movementMethod = LinkMovementMethod.getInstance()
        setLinkTextColor(look.accent)
    }
    // The task, on the task screen's card (a past task's page has it as its title).
    private val task = look.text("", 14f, look.ink2).apply {
        setPadding(0, look.dp(4), 0, 0)
        maxLines = 3
        ellipsize = TextUtils.TruncateAt.END
        say("")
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
        view.addView(task, look.matchWrap())
        view.addView(usage, look.matchWrap())
    }

    /** Shows how the agent ended its task (AgentState), as the task screen says it. */
    fun show(agent: JSONObject) {
        val res = activity.resources
        val e = Words.end(res, agent)
        show(agent.optString("end"), e.title, if (e.reply) Markdown.spans(look, e.why) else e.why, Words.usage(res, agent))
        task.say(if (onDismiss != null) agent.optString("task") else "")
    }

    /** Shows an end (a harness.End, or a past task's outcome) with its title, why it ended and what the task used. */
    fun show(end: String, title: String, why: CharSequence, used: String) {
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

/**
 * The request the running task waits for, on the task screen right above
 * the box, as desktop's needCard (apps/desktop/ui/rightpanel.go) and the
 * card over other apps (Overlays), which hides while this screen is in
 * front: what kind of request it is and the time it has left, its title and
 * one line of context; an approval's Deny and Allow, with a caret beside
 * Allow, where the task can be allowed, for Allow this time only and Allow
 * for this task; a handoff's Done. The box below answers it with words
 * (Steering.Mode.DENY and DONE). decide sends the answer.
 */
class NeedCard(private val activity: Activity, private val look: Look, private val decide: (JSONObject, String) -> Unit) {

    private val res = activity.resources

    val view = GuardedLayout(activity).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(look.dp(14), look.dp(12), look.dp(14), look.dp(12))
    }

    private val dot = View(activity)
    private val kind = look.text("", 12f, look.amber, 600).apply {
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
    }
    private val timeLeft = look.text("", 12f, look.ink3).apply {
        fontFeatureSettings = "tnum"
        maxLines = 1
        setPadding(look.dp(8), 0, 0, 0)
    }
    private val title = look.text("", Look.HEADLINE, look.ink, 600).apply { setPadding(0, look.dp(6), 0, 0) }
    private val context = look.text("", Look.SMALL, look.ink2).apply { setPadding(0, look.dp(2), 0, 0) }
    private val problem = look.text("", Look.SMALL, look.red).apply { setPadding(0, look.dp(6), 0, 0) }
    private val buttons = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        setPadding(0, look.dp(12), 0, 0)
    }
    private var need: JSONObject? = null
    private var shownId: String? = null
    private val ticker = Runnable { tick() }

    init {
        view.addView(
            LinearLayout(activity).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                addView(dot, LinearLayout.LayoutParams(look.dp(7), look.dp(7)).apply { marginEnd = look.dp(7) })
                addView(kind, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                addView(timeLeft)
            },
            look.matchWrap(),
        )
        for (v in listOf(title, context, problem, buttons)) view.addView(v, look.matchWrap())
        view.shown(false)
    }

    /** Shows need, or no card for null. */
    fun show(need: JSONObject?) {
        this.need = need
        view.removeCallbacks(ticker)
        view.shown(need != null)
        if (need == null) {
            shownId = null
            return
        }
        val approval = Words.isApproval(need)
        view.background = GradientDrawable().apply {
            cornerRadius = look.dp(14).toFloat()
            setColor(if (approval) look.amberTint else look.accentTint)
            setStroke(look.dp(1), if (approval) look.amberLine else look.accentLine)
        }
        dot.background = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(if (approval) look.amberDot else look.accent)
        }
        kind.setTextColor(if (approval) look.amber else look.accent)
        kind.say(Words.needKind(res, need))
        title.say(Words.shown(need, "title"))
        context.say(Words.needContext(need))
        tick()
        val id = need.optString("id")
        if (id == shownId) return
        shownId = id
        view.cameUp()
        problem.say("")
        showButtons(need, approval)
    }

    /** The card came to the screen, or moved on it. */
    fun cameUp() = view.cameUp()

    /** Says why the answer did not go, and lets the person answer again. */
    fun error(why: String) {
        problem.say(why)
        enable(true)
    }

    private fun tick() {
        val n = need ?: return
        val s = Words.needLeft(res, n, System.currentTimeMillis())
        timeLeft.say(s)
        if (s.isNotEmpty()) view.postDelayed(ticker, 1000)
    }

    private fun showButtons(need: JSONObject, approval: Boolean) {
        buttons.removeAllViews()
        fun half(v: View, start: Int) =
            buttons.addView(v, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply { marginStart = start })
        if (!approval) {
            half(look.button(res.getString(R.string.phone_done), Look.Kind.PRIMARY) { answer(need, "allow_once") }, 0)
            return
        }
        half(look.button(res.getString(R.string.phone_deny)) { answer(need, "deny") }, 0)
        val allow = look.button(res.getString(R.string.phone_allow), Look.Kind.PRIMARY) { answer(need, "allow_once") }
        if (!need.optBoolean("allow_task")) {
            half(allow, look.dp(8))
            return
        }
        allow.minWidth = 0
        allow.background = split(12f, 0f)
        val caret = ImageView(activity).apply {
            setImageDrawable(look.icon(R.drawable.ic_expand, Color.WHITE, 14))
            scaleType = ImageView.ScaleType.CENTER
            background = split(0f, 12f)
            contentDescription = res.getString(R.string.phone_allow_more)
            tooltipText = contentDescription
        }
        val row = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(allow, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(caret, LinearLayout.LayoutParams(look.dp(40), ViewGroup.LayoutParams.MATCH_PARENT).apply { marginStart = look.dp(1) })
        }
        caret.setOnClickListener { allowMenu(row, need) }
        half(row, look.dp(8))
    }

    // Allow this time only and Allow for this task, from the caret.
    private fun allowMenu(anchor: View, need: JSONObject) {
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(6), look.dp(6), look.dp(6), look.dp(6))
        }
        for ((words, decision) in listOf(R.string.phone_allow_once to "allow_once", R.string.phone_allow_task to "allow_task")) {
            col.addView(
                look.text(res.getString(words), Look.BODY, look.ink).apply {
                    gravity = Gravity.CENTER_VERTICAL
                    minHeight = look.dp(44)
                    setPadding(look.dp(10), 0, look.dp(10), 0)
                    look.tappable(this, Color.TRANSPARENT, 8) {
                        look.dismissDialog()
                        answer(need, decision)
                    }
                },
                look.matchWrap(),
            )
        }
        look.popup(anchor, col, widthDp = MENU_W)
    }

    private fun answer(need: JSONObject, decision: String) {
        problem.say("")
        enable(false)
        decide(need, decision)
    }

    private fun enable(on: Boolean) {
        for (i in 0 until buttons.childCount) look.enable(buttons.getChildAt(i), on)
    }

    // The accent's button with its start (left) and end (right) corners
    // rounded by the radii in dp: Allow and its caret, joined.
    private fun split(start: Float, end: Float): Drawable {
        val s = look.dp(1) * start
        val e = look.dp(1) * end
        val shape = GradientDrawable().apply {
            setColor(look.accentButton)
            cornerRadii = floatArrayOf(s, s, e, e, e, e, s, s)
        }
        return RippleDrawable(ColorStateList.valueOf(0x33FFFFFF), shape, null)
    }

    companion object {
        private const val MENU_W = 240
    }
}

/**
 * The cards of the requests besides the one the box answers
 * (Steering.otherNeeds), one below another. One that comes or goes may move
 * the others: they all take no touch for a moment then.
 */
class NeedList(
    private val activity: Activity,
    private val look: Look,
    private val decide: (NeedCard, JSONObject, String) -> Unit,
) {
    val view = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val cards = LinkedHashMap<String, NeedCard>()

    fun show(needs: List<JSONObject>) {
        val ids = needs.map { it.optString("id") }
        val moved = ids != cards.keys.toList()
        if (moved) {
            val before = HashMap(cards)
            cards.clear()
            view.removeAllViews()
            for (id in ids) {
                val card = before.remove(id) ?: newCard()
                cards[id] = card
                view.addView(card.view, look.below(12))
            }
            for (gone in before.values) gone.show(null)
        }
        needs.forEachIndexed { i, need -> cards.getValue(ids[i]).show(need) }
        if (moved) cameUp()
        view.shown(needs.isNotEmpty())
    }

    /** The cards came to the screen, or moved on it. */
    fun cameUp() = cards.values.forEach { it.cameUp() }

    private fun newCard(): NeedCard {
        lateinit var card: NeedCard
        card = NeedCard(activity, look) { need, decision -> decide(card, need, decision) }
        return card
    }
}
