package app.automan.companion

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.LayerDrawable
import android.graphics.drawable.StateListDrawable
import android.os.Bundle
import android.text.Editable
import android.text.InputType
import android.text.SpannableString
import android.text.Spanned
import android.text.TextUtils
import android.text.TextWatcher
import android.text.style.ForegroundColorSpan
import android.util.TypedValue
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

/**
 * The task screen's message box, pinned to its bottom above the keyboard
 * (phone-apps-ux.md, "The message box"), drawn to desktop Automan's sizes
 * and colors (apps/desktop/ui/composer.go, apps/desktop/ui/composermenus.go, apps/desktop/ui/composerreason.go,
 * apps/desktop/ui/composermode.go, apps/desktop/ui/contextmeter.go): one box to start a task, to
 * message the running task and to go on with the one that ended
 * (Steering.Mode). Above it the messages queued for the running task,
 * with Edit queued, and, while an ended task can go on, a strip that says
 * so, with New task; in it what goes with the message (Attachments), the
 * field, its error, and the toolbar: Attach, Reasoning, the permission
 * mode, the model chip, the context meter, and the mic or Send. While the
 * task runs, as in pi's composer, Stop holds Send's place, with Send (Send
 * now) beside it once the box holds something; a long press on Send offers
 * Send now and Send when done.
 *
 * While the running task waits for the person, the box answers the
 * request shown above it (NeedCard), as desktop's box does: its words deny
 * an approval as the reason (Steering.Mode.DENY), or answer a handoff with
 * Done as the note (DONE); the toolbar then holds only Stop, and Send once
 * there are words.
 *
 * It keeps two drafts, a new task's and the task's (its messages and
 * Continue share one, so that a message the task ended under stays for
 * Continue), and shows the one its mode is for. Once the box is a new
 * task's again, what was left for the task moves to the new task's draft.
 * A new task's permission mode belongs to its draft. An answer has a draft
 * of its own, emptied for each request.
 */
class Composer(private val activity: Activity, private val look: Look, request: Int, private val host: Host) {

    /** What the box's buttons ask of the screen. */
    interface Host {
        fun send()
        fun listen()
        fun openModels(onClose: () -> Unit)
        fun setLevel(level: String)
        fun setMode(mode: String) // the task's permission mode; "" follows the default
        fun newTask()
        fun sendWhenDone()
        fun stop()
        fun editQueued()
    }

    /** What the box shows besides its drafts. */
    data class State(
        val mode: Steering.Mode = Steering.Mode.NONE,
        val task: String = "", // the task that ended, for the strip
        val queued: List<Steering.Message> = emptyList(), // the running task's
        val model: String = "", // the model's name
        val levels: List<String> = emptyList(), // its thinking levels, none when it does not reason
        val level: String = "", // the level its requests go at
        val permission: PermissionMode.Choice? = null, // the task's mode; null for a new task, whose draft has it
        val defaultMode: String = PermissionMode.DEFAULT,
        val askRules: Int = 0, // the person's ask rules, which Rules asks about
        val ring: AgentState.Ring? = null,
        val busy: Boolean = false, // a send on its way
        val stopping: Boolean = false, // a stop on its way
        val others: Boolean = false, // an agent on the phone or Automan on a computer uses the phone
        val modelEnabled: Boolean = true,
        val need: String = "", // the request the box answers (DENY, DONE)
    )

    /** A draft: the words and what goes with them. */
    class Draft {
        var text = ""
        var extra = Attachments.Saved()
        var mode = "" // a new task's permission mode; "" follows the default
        val empty: Boolean get() = text.isBlank() && extra.empty
    }

    private val res = activity.resources
    private var state = State()
    private val newDraft = Draft()
    private val taskDraft = Draft()
    private val answerDraft = Draft()
    private var answering = "" // the request answerDraft is for
    private var shown: Draft? = null
    private val voice = QuickAccess.voiceAvailable(activity)

    // The ink of what sits on the toolbar: ink2 at rest, ink while pressed
    // or while its menu is open (activated).
    private val toolInk = ColorStateList(
        arrayOf(intArrayOf(android.R.attr.state_pressed), intArrayOf(android.R.attr.state_activated), intArrayOf()),
        intArrayOf(look.ink, look.ink, look.ink2),
    )

    val attach = Attachments(activity, look, request, ::update) { error(it) }

    val input: EditText = EditText(activity).apply {
        setTextColor(look.ink)
        setHintTextColor(look.hint)
        setTextSize(TypedValue.COMPLEX_UNIT_SP, FIELD_SP)
        setLineSpacing(0f, 1.5f)
        background = null
        minLines = 1
        maxLines = 6
        gravity = Gravity.TOP or Gravity.START
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
        // The drafts keep the words (save, restore).
        isSaveEnabled = false
        setPadding(look.dp(4), look.dp(4), look.dp(4), look.dp(4))
        addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: Editable?) {
                error("")
                update()
            }
        })
        // Ctrl+Enter on a keyboard sends, as Cmd+Enter does on a computer.
        setOnKeyListener { _, code, ev ->
            if (code != KeyEvent.KEYCODE_ENTER || !ev.isCtrlPressed) return@setOnKeyListener false
            if (ev.action == KeyEvent.ACTION_DOWN) host.send()
            true
        }
    }

    private val errorLine = look.text("", 12f, look.red).apply { setPadding(look.dp(4), look.dp(2), look.dp(4), look.dp(2)) }

    // The messages queued, above the box, as pi shows them above its
    // editor (desktop: queuedRows), and Edit queued.
    private val queuedRows = LinearLayout(activity).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(look.dp(16), look.dp(10), look.dp(12), 0)
    }
    private val queuedCard = LinearLayout(activity).apply {
        orientation = LinearLayout.VERTICAL
        background = GradientDrawable().apply {
            cornerRadius = look.dp(16).toFloat()
            setColor(look.card)
            setStroke(look.dp(1), look.line2)
        }
        addView(queuedRows, look.matchWrap())
        addView(
            look.text(res.getString(R.string.phone_edit_queued), Look.SMALL, look.accent, 600).apply {
                gravity = Gravity.CENTER_VERTICAL
                minHeight = look.dp(40)
                setPadding(look.dp(8), 0, look.dp(8), 0)
                look.tappable(this, Color.TRANSPARENT, 8) { host.editQueued() }
            },
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
                marginStart = look.dp(8)
                bottomMargin = look.dp(2)
            },
        )
    }
    private val queuedScroll = Capped(activity).apply {
        // Named as a pane, which keeps its rows readable one by one.
        accessibilityPaneTitle = res.getString(R.string.phone_queued)
        addView(queuedCard, look.matchWrap())
    }
    private var queuedShown: List<Steering.Message>? = null

    // The strip of a task that can go on, with New task.
    private val stripText = look.text("", Look.SMALL, look.ink2).apply {
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
    }
    private val strip = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        background = look.rounded(look.boxFill, 8)
        setPadding(look.dp(12), 0, look.dp(2), 0)
        minimumHeight = look.dp(40)
        addView(stripText, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        val newTask = look.text(res.getString(R.string.phone_new_task), Look.SMALL, look.accent, 600).apply {
            setCompoundDrawablesRelative(null, null, look.icon(R.drawable.ic_close, look.accent, 12), null)
            compoundDrawablePadding = look.dp(4)
            gravity = Gravity.CENTER_VERTICAL
            minHeight = look.dp(40)
            setPadding(look.dp(10), 0, look.dp(10), 0)
            maxLines = 1
        }
        look.tappable(newTask, Color.TRANSPARENT, 8) { host.newTask() }
        addView(newTask, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
            marginStart = look.dp(8)
        })
    }

    // The toolbar.
    private val clip = toolButton(R.drawable.ic_attach, res.getString(R.string.phone_attach)) { attach.open() }
    private val levelTag = look.text("", 7.5f, Color.WHITE, 600).apply {
        background = GradientDrawable().apply {
            setColor(look.accentButton)
            cornerRadius = look.dp(6).toFloat()
            setStroke(look.dp(1), look.card)
        }
        setPadding(look.dp(3), 0, look.dp(3), 0)
        includeFontPadding = false
        gravity = Gravity.CENTER
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }
    private val reason = toolButton(R.drawable.ic_bulb, res.getString(R.string.phone_reasoning)) { reasonMenu() }.apply {
        clipChildren = false
        // On the bulb's top right corner, as desktop puts it (top -1, right -5).
        addView(
            levelTag,
            FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(11), Gravity.TOP or Gravity.END).apply {
                topMargin = look.dp((TOUCH - 30) / 2 - 1)
                marginEnd = look.dp((TOOL_W - 28) / 2 - 5)
            },
        )
    }
    private val modeButton = toolButton(PermissionMode.icon(PermissionMode.DEFAULT), res.getString(R.string.phone_mode)) { modeMenu() }
    private val modeIcon = face(modeButton) as ImageView
    private val modelName = TextView(activity).apply {
        setTextSize(TypedValue.COMPLEX_UNIT_SP, Look.SMALL)
        setTextColor(toolInk)
        isDuplicateParentStateEnabled = true
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
    }
    private val chip = faced(
        LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(look.dp(6), 0, look.dp(6), 0)
            addView(modelName, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(
                ImageView(activity).apply {
                    setImageDrawable(look.icon(R.drawable.ic_expand, look.ink3, 12))
                    importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
                },
                LinearLayout.LayoutParams(look.dp(12), look.dp(12)).apply { marginStart = look.dp(6) },
            )
        },
        ViewGroup.LayoutParams.WRAP_CONTENT,
    ) { openModels() }
    private val ring = ContextRing(activity, look.dp(2).toFloat())
    private val share = look.text("", 12f, look.ink2).apply {
        fontFeatureSettings = "tnum"
        maxLines = 1
        includeFontPadding = false
        setPadding(look.dp(4), 0, 0, 0)
    }
    private val meter = faced(
        LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(look.dp(5), 0, look.dp(5), 0)
            addView(ring, LinearLayout.LayoutParams(look.dp(16), look.dp(16)))
            addView(share)
        },
        ViewGroup.LayoutParams.WRAP_CONTENT,
    ) { meterDetails() }
    private val mic = toolButton(R.drawable.ic_mic, res.getString(R.string.phone_voice)) { host.listen() }
    private val sendIcon = ImageView(activity).apply {
        scaleType = ImageView.ScaleType.FIT_CENTER
        setPadding(look.dp(8), look.dp(8), look.dp(8), look.dp(8))
    }
    private val sendFace = FrameLayout(activity).apply {
        addView(sendIcon, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
    }
    private val send = FrameLayout(activity).apply {
        addView(sendFace, FrameLayout.LayoutParams(look.dp(32), look.dp(32), Gravity.CENTER))
        setOnClickListener { host.send() }
        // Pressed only while enabled, that is while it can send (update).
        setOnLongClickListener {
            val ways = state.mode == Steering.Mode.STEER
            if (ways) waysMenu()
            ways
        }
    }
    // Stop while the task runs, in Send's place: a round face in the
    // box's ink with a square.
    private val stop = FrameLayout(activity).apply {
        addView(
            FrameLayout(activity).apply {
                background = GradientDrawable().apply {
                    shape = GradientDrawable.OVAL
                    setColor(look.ink)
                }
                addView(View(activity).apply { background = look.rounded(look.card, 2) }, FrameLayout.LayoutParams(look.dp(11), look.dp(11), Gravity.CENTER))
            },
            FrameLayout.LayoutParams(look.dp(32), look.dp(32), Gravity.CENTER),
        )
        contentDescription = res.getString(R.string.phone_stop)
        tooltipText = contentDescription
        setOnClickListener { host.stop() }
    }

    private val divider = View(activity).apply { setBackgroundColor(look.line) }
    private val middleFrame = FrameLayout(activity) // the model chip and the meter

    private val box = LinearLayout(activity).apply {
        orientation = LinearLayout.VERTICAL
        // The frame's focus ring takes RING on each side (frame).
        setPadding(look.dp(RING + 8), look.dp(RING + 8), look.dp(RING + 8), look.dp(RING))
        addView(attach.strip, look.matchWrap().apply {
            setMargins(look.dp(4), look.dp(4) - look.dp(9), look.dp(4), look.dp(8))
        })
        addView(input, look.matchWrap())
        addView(errorLine, look.matchWrap())
        val tools = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            clipChildren = false
            addView(clip, LinearLayout.LayoutParams(look.dp(TOOL_W), look.dp(TOUCH)).apply { marginStart = -look.dp((TOOL_W - 28) / 2) })
            addView(reason, LinearLayout.LayoutParams(look.dp(TOOL_W), look.dp(TOUCH)))
            addView(modeButton, LinearLayout.LayoutParams(look.dp(TOOL_W), look.dp(TOUCH)))
            addView(
                divider,
                LinearLayout.LayoutParams(look.dp(1), look.dp(16)).apply {
                    marginStart = look.dp(6 - (TOOL_W - 28) / 2)
                    marginEnd = look.dp(6)
                },
            )
            // The chip gives way to the meter: its name shrinks first.
            val middle = LinearLayout(activity).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                addView(chip, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(TOUCH), 1f))
                addView(meter, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(TOUCH)))
            }
            middleFrame.addView(middle, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER_VERTICAL))
            addView(middleFrame, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(mic, LinearLayout.LayoutParams(look.dp(TOOL_W), look.dp(TOUCH)).apply { marginEnd = -look.dp((TOOL_W - 28) / 2) })
            addView(stop, LinearLayout.LayoutParams(look.dp(40), look.dp(TOUCH)))
            addView(send, LinearLayout.LayoutParams(look.dp(40), look.dp(TOUCH)).apply { marginEnd = -look.dp(4) })
        }
        // Desktop's 6 above the toolbar and the box's 8 below it, less the
        // touch area's reach past the 30 dp of its buttons.
        addView(tools, look.matchWrap().apply {
            topMargin = look.dp(6 - (TOUCH - 30) / 2)
            bottomMargin = look.dp(8 - (TOUCH - 30) / 2)
        })
    }

    /** The dock: what waits, the strip and the box, for Look.setScreen. */
    val view: LinearLayout = LinearLayout(activity).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(look.dp(12 - RING), look.dp(6), look.dp(12 - RING), look.dp(8 - RING))
        addView(queuedScroll, look.matchWrap().apply {
            setMargins(look.dp(RING), 0, look.dp(RING), look.dp(6))
        })
        addView(strip, look.matchWrap().apply {
            setMargins(look.dp(RING), 0, look.dp(RING), look.dp(6 - RING))
        })
        addView(box, look.matchWrap())
    }

    init {
        errorLine.say("")
        frame(false)
        input.setOnFocusChangeListener { _, has -> frame(has) }
        view.shown(false)
    }

    /** Puts v at the top of the dock, above what waits and the box. */
    fun top(v: View) {
        view.addView(v, 0, look.matchWrap().apply { setMargins(look.dp(RING), 0, look.dp(RING), look.dp(6)) })
    }

    /** The draft the box shows, for the screen to clear once what it sent went. */
    val draft: Draft? get() = shown

    val text: String get() = input.text.toString()

    fun show(s: State) {
        if (s.mode != state.mode) error("")
        state = s
        view.shown(s.mode != Steering.Mode.NONE)
        if (s.mode == Steering.Mode.NONE) return
        val answers = s.mode.answers
        val forTask = s.mode != Steering.Mode.NEW
        if (answers && s.need != answering) {
            answering = s.need
            answerDraft.text = ""
            if (shown === answerDraft) shown = null
        }
        val d = when {
            answers -> answerDraft
            forTask -> taskDraft
            else -> newDraft
        }
        if (d !== shown) {
            keep()
            shown = d
            if (s.mode == Steering.Mode.NEW && !taskDraft.empty) {
                newDraft.text = Steering.joined(newDraft.text, taskDraft.text)
                newDraft.extra = newDraft.extra.and(taskDraft.extra)
                taskDraft.text = ""
                taskDraft.extra = Attachments.Saved()
            }
            input.setText(d.text)
            input.setSelection(input.text.length)
            attach.restore(d.extra)
            error("")
        }
        input.hint = res.getString(
            when (s.mode) {
                Steering.Mode.STEER -> R.string.phone_steer_hint
                Steering.Mode.CONTINUE -> R.string.phone_continue_hint
                Steering.Mode.DENY -> R.string.phone_deny_hint
                Steering.Mode.DONE -> R.string.phone_reply_hint
                else -> R.string.phone_task_hint
            },
        )
        send.contentDescription = res.getString(
            when (s.mode) {
                Steering.Mode.STEER -> R.string.phone_send_now
                Steering.Mode.CONTINUE -> R.string.phone_continue
                Steering.Mode.DENY -> R.string.phone_deny
                Steering.Mode.DONE -> R.string.phone_done
                else -> R.string.phone_start
            },
        )
        send.tooltipText = send.contentDescription
        // An answer goes with words alone.
        for (v in listOf(clip, reason, modeButton, divider)) v.shown(!answers)
        middleFrame.visibility = if (answers) View.INVISIBLE else View.VISIBLE

        showQueued(s)
        strip.shown(s.mode == Steering.Mode.CONTINUE)
        stripText.say(res.getString(R.string.phone_continue_task, s.task.replace('\n', ' ')))

        val reasons = s.levels.isNotEmpty()
        levelTag.say(if (reasons) Thinking.tag(s.level) else "")
        reason.contentDescription = if (reasons) {
            res.getString(R.string.phone_reasoning_level, Thinking.name(res, s.level))
        } else {
            res.getString(R.string.phone_reasoning)
        }
        reason.tooltipText = reason.contentDescription
        look.enable(reason, reasons && s.modelEnabled)
        showMode()
        modelName.text = s.model
        chip.contentDescription = res.getString(R.string.phone_model) + ", " + s.model
        look.enable(chip, s.modelEnabled)

        val r = s.ring
        meter.shown(r != null)
        if (r != null) {
            val color = if (r.warn) look.amber else look.ink2
            ring.set(r.percent / 100f, color)
            share.setTextColor(color)
            share.say(res.getString(R.string.phone_context_percent, r.percent))
            meter.contentDescription = res.getString(R.string.phone_context_title) + ", " + Words.contextUsed(res, r)
        }
        update()
    }

    /** Says why the box's message did not go (or nothing), under the field. */
    fun error(why: String) {
        errorLine.say(why)
    }

    /**
     * Puts messages given back (Edit queued, or what Stop returned) into
     * the box, before what it holds (Steering.into); focus puts the
     * keyboard up for them.
     */
    fun takeBack(back: List<Steering.Taken>, focus: Boolean) {
        if (back.isEmpty()) return
        val into = Steering.into(input.text.toString(), attach.extra, back)
        input.setText(into.text)
        input.setSelection(input.text.length)
        attach.back(into.added, into.screen)
        if (into.dropped > 0) error(res.getQuantityString(R.plurals.phone_pictures_max, Pictures.MAX, Pictures.MAX))
        if (focus && input.requestFocus()) {
            activity.getSystemService(InputMethodManager::class.java)?.showSoftInput(input, 0)
        }
    }

    /** Adds what the speech recognizer heard to the words. */
    fun hear(words: String) {
        val before = input.text.toString().trimEnd()
        input.setText(if (before.isEmpty()) words else "$before $words")
        input.setSelection(input.text.length)
    }

    /** Empties d once what it held went; the keyboard goes with the screen. */
    fun clear(d: Draft) {
        d.mode = ""
        if (d === shown) {
            input.setText("")
            attach.clear()
            input.clearFocus()
            activity.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(input.windowToken, 0)
            showMode()
        } else {
            d.text = ""
            d.extra = Attachments.Saved()
        }
    }

    // The drafts outlive the screen made anew (a turn, a change of theme or
    // language): their words in the saved state, what goes with them as
    // the activity's retained object.

    fun save(out: Bundle) {
        keep()
        out.putString(SAVED_NEW, newDraft.text)
        out.putString(SAVED_TASK, taskDraft.text)
        out.putString(SAVED_MODE, newDraft.mode)
    }

    fun retained(): Any {
        keep()
        return listOf(newDraft.extra, taskDraft.extra)
    }

    fun restore(saved: Bundle?, retained: Any?) {
        newDraft.text = saved?.getString(SAVED_NEW).orEmpty()
        taskDraft.text = saved?.getString(SAVED_TASK).orEmpty()
        newDraft.mode = saved?.getString(SAVED_MODE).orEmpty()
        val x = (retained as? List<*>)?.filterIsInstance<Attachments.Saved>()
        if (x != null && x.size == 2) {
            newDraft.extra = x[0]
            taskDraft.extra = x[1]
        }
    }

    // Into the draft the box shows: what it holds now.
    private fun keep() {
        val d = shown ?: return
        d.text = input.text.toString()
        d.extra = attach.saved()
    }

    // The mic while the box has nothing to send and voice input is there;
    // while the task runs Stop, and Send beside it once the box holds
    // something; else Send, gray while it cannot send (desktop: sendButton).
    private fun update() {
        val s = state
        val x = attach.extra
        mic.shown(Steering.showsMic(s.mode, input.text, x, voice))
        stop.shown(s.mode == Steering.Mode.STEER || s.mode.answers)
        look.enable(stop, !s.stopping)
        val sends = Steering.showsSend(s.mode, input.text, x, voice)
        send.shown(sends)
        // Alone, Stop takes Send's very place.
        (stop.layoutParams as LinearLayout.LayoutParams).marginEnd = if (sends) 0 else -look.dp(4)
        stop.requestLayout()
        val can = Steering.canSend(s.mode, input.text, x, s.busy || attach.reading, s.others)
        send.isEnabled = can
        sendFace.background = look.rounded(if (can) look.accentButton else look.boxFill, 8)
        sendIcon.setImageDrawable(look.icon(R.drawable.ic_arrow_up, if (can) Color.WHITE else look.ink3, 16))
    }

    // The box's frame (desktop: the composer's box): line2 at rest; while
    // the field has the focus, the accent with a ring of it around.
    private fun frame(focused: Boolean) {
        val r = look.dp(16).toFloat()
        val ringR = r + look.dp(RING)
        box.background = LayerDrawable(
            arrayOf(
                GradientDrawable().apply {
                    cornerRadius = ringR
                    setColor(if (focused) (look.accent and 0x00ffffff) or (0x26 shl 24) else Color.TRANSPARENT)
                },
                GradientDrawable().apply {
                    cornerRadius = r
                    setColor(look.card)
                    setStroke(look.dp(1), if (focused) look.accent else look.line2)
                },
            ),
        ).apply { setLayerInset(1, look.dp(RING), look.dp(RING), look.dp(RING), look.dp(RING)) }
    }

    private fun showQueued(s: State) {
        val list = if (s.mode == Steering.Mode.STEER) s.queued else emptyList()
        queuedScroll.shown(list.isNotEmpty())
        if (queuedShown == list) return
        queuedShown = list
        queuedRows.removeAllViews()
        for (m in list) queuedRows.addView(queuedRow(m), look.matchWrap())
    }

    // A queued message: which queue, its words dim, and what goes with it.
    private fun queuedRow(m: Steering.Message): View {
        val label = res.getString(if (m.whenDone) R.string.phone_send_when_done else R.string.phone_send_now)
        return LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(0, look.dp(2), 0, look.dp(4))
            addView(
                look.text(SpannableString("$label · ${m.text.trim().replace(Regex("\\s+"), " ")}").apply {
                    setSpan(ForegroundColorSpan(look.ink3), 0, label.length + 3, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                }, Look.SMALL, look.ink2).apply {
                    maxLines = 2
                    ellipsize = TextUtils.TruncateAt.END
                },
                look.matchWrap(),
            )
            messageTags(activity, look, m.tags)?.let {
                addView(it, look.matchWrap().apply { topMargin = look.dp(4) })
            }
        }
    }

    // The ways to send while the task runs, from a long press on Send (pi's
    // composer): Send now and Send when done.
    private fun waysMenu() {
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(6), look.dp(6), look.dp(6), look.dp(6))
        }
        col.addView(menuRow(R.drawable.ic_arrow_up, look.ink2, res.getString(R.string.phone_send_now), "", false) {
            look.dismissDialog()
            host.send()
        }, look.matchWrap())
        col.addView(menuRow(R.drawable.ic_alarm, look.ink2, res.getString(R.string.phone_send_when_done), "", false) {
            look.dismissDialog()
            host.sendWhenDone()
        }, look.matchWrap())
        look.popup(sendFace, col, widthDp = WAYS_W)
    }

    private fun openModels() {
        chip.isActivated = true
        host.openModels { chip.isActivated = false }
    }

    // The levels the model has, each with what it does, the one its
    // requests go at checked (desktop: reasonButton's menu, levelRow).
    private fun reasonMenu() {
        val s = state
        val col = menu(R.drawable.ic_bulb, R.string.phone_reasoning, R.string.phone_reasoning_about)
        for (l in Thinking.choices(s.levels)) {
            val symbol = if (l == "off") R.drawable.ic_block else R.drawable.ic_bulb
            col.addView(menuRow(symbol, look.ink2, Thinking.name(res, l), Thinking.about(res, l), l == s.level) {
                look.dismissDialog()
                if (l != s.level) host.setLevel(l)
            }, look.matchWrap())
        }
        reason.isActivated = true
        look.popup(face(reason), col, widthDp = MENU_W) { reason.isActivated = false }
    }

    // The mode a new task's draft has, else the task's.
    private fun modeNow(): PermissionMode.Choice =
        state.permission ?: PermissionMode.Choice(newDraft.mode.ifEmpty { state.defaultMode }, newDraft.mode.isNotEmpty())

    private fun showMode() {
        val c = modeNow()
        val full = c.mode == PermissionMode.FULL
        modeIcon.setImageDrawable(activity.getDrawable(PermissionMode.icon(c.mode))?.mutate())
        modeIcon.imageTintList = if (full) ColorStateList.valueOf(look.amber) else toolInk
        modeButton.contentDescription = res.getString(R.string.phone_mode_level, PermissionMode.name(res, c.mode))
        modeButton.tooltipText = modeButton.contentDescription
        look.enable(modeButton, state.modelEnabled)
    }

    // The four modes, each with what asks in it, the one the task goes at
    // checked and marked Following while nobody chose it; at the foot the
    // default, and Follow the default once one is chosen (desktop:
    // apps/desktop/ui/composermode.go).
    private fun modeMenu() {
        val c = modeNow()
        val col = menu(R.drawable.ic_mode_rules, R.string.phone_mode, R.string.phone_mode_about)
        for (m in PermissionMode.ALL) {
            val on = m == c.mode
            val color = if (m == PermissionMode.FULL) look.amber else look.ink2
            val mark = if (on && !c.chosen) res.getString(R.string.phone_mode_following) else ""
            col.addView(menuRow(PermissionMode.icon(m), color, PermissionMode.name(res, m), PermissionMode.about(res, m, state.askRules), on, mark) {
                look.dismissDialog()
                if (!(on && c.chosen)) chooseMode(m)
            }, look.matchWrap())
        }
        col.addView(rule(), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 1).apply {
            setMargins(-look.dp(6), look.dp(4), -look.dp(6), 0)
        })
        val foot = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            minimumHeight = look.dp(40)
            setPadding(look.dp(10), 0, 0, 0)
            addView(
                look.text(res.getString(R.string.phone_mode_default, PermissionMode.name(res, state.defaultMode)), 11f, look.ink3).apply {
                    maxLines = 1
                    ellipsize = TextUtils.TruncateAt.END
                },
                LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f),
            )
            if (c.chosen) {
                addView(look.text(res.getString(R.string.phone_mode_follow), Look.SMALL, look.accent, 600).apply {
                    gravity = Gravity.CENTER_VERTICAL
                    minHeight = look.dp(40)
                    setPadding(look.dp(10), 0, look.dp(10), 0)
                    look.tappable(this, Color.TRANSPARENT, 8) {
                        look.dismissDialog()
                        chooseMode("")
                    }
                })
            }
        }
        col.addView(foot, look.matchWrap())
        modeButton.isActivated = true
        look.popup(face(modeButton), col, widthDp = MENU_W) { modeButton.isActivated = false }
    }

    // A new task's mode goes with its draft; a task's to the core.
    private fun chooseMode(m: String) {
        if (state.permission != null) {
            host.setMode(m)
            return
        }
        newDraft.mode = m
        showMode()
    }

    // A menu of the toolbar: its icon, title and what it does, over a rule.
    private fun menu(symbol: Int, title: Int, about: Int): LinearLayout {
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(6), look.dp(6), look.dp(6), look.dp(6))
        }
        val head = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            setPadding(look.dp(10), look.dp(4), look.dp(10), look.dp(8))
            addView(icon(symbol, look.ink), LinearLayout.LayoutParams(look.dp(16), look.dp(16)).apply {
                topMargin = look.dp(1)
                marginEnd = look.dp(10)
            })
            addView(
                LinearLayout(activity).apply {
                    orientation = LinearLayout.VERTICAL
                    addView(look.text(res.getString(title), Look.SMALL, look.ink, 600))
                    addView(look.text(res.getString(about), 11f, look.ink3).apply {
                        setLineSpacing(0f, 1.4f)
                        setPadding(0, look.dp(2), 0, 0)
                    })
                },
                LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f),
            )
        }
        col.addView(head, look.matchWrap())
        col.addView(rule(), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 1).apply {
            setMargins(-look.dp(6), 0, -look.dp(6), look.dp(4))
        })
        return col
    }

    private fun rule(): View = View(activity).apply { setBackgroundColor(look.line) }

    // A row of a menu (desktop: levelRow): its icon, name and what it
    // does, and a check when chosen, after mark.
    private fun menuRow(symbol: Int, symbolColor: Int, title: String, about: String, chosen: Boolean, mark: String = "", onClick: () -> Unit): View {
        val row = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            minimumHeight = look.dp(44)
            setPadding(look.dp(10), look.dp(6), look.dp(10), look.dp(6))
            isSelected = chosen
        }
        row.addView(icon(symbol, symbolColor), LinearLayout.LayoutParams(look.dp(16), look.dp(16)).apply {
            marginEnd = look.dp(10)
        })
        row.addView(
            LinearLayout(activity).apply {
                orientation = LinearLayout.VERTICAL
                addView(look.text(title, Look.SMALL, look.ink, 600).apply { maxLines = 1 })
                if (about.isNotEmpty()) {
                    addView(look.text(about, 11f, look.ink3).apply {
                        maxLines = 1
                        ellipsize = TextUtils.TruncateAt.END
                        setPadding(0, look.dp(1), 0, 0)
                    })
                }
            },
            LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f),
        )
        if (mark.isNotEmpty()) {
            row.addView(look.text(mark, 11f, look.ink3).apply {
                maxLines = 1
                setPadding(look.dp(8), 0, 0, 0)
            })
        }
        if (chosen) {
            row.addView(look.text("✓", Look.SMALL, look.accent, 600).apply {
                importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
                setPadding(look.dp(8), 0, 0, 0)
            })
        }
        look.tappable(row, if (chosen) look.bg3 else Color.TRANSPARENT, 8, onClick)
        return row
    }

    // The meter's details (desktop: contextMeter's tooltip): what it is, the
    // tokens of the window, and what the count is based on.
    private fun meterDetails() {
        val r = state.ring ?: return
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(10), look.dp(6), look.dp(10), look.dp(6))
        }
        col.addView(look.text(res.getString(R.string.phone_context_title), 12f, look.bg, 600))
        col.addView(look.text(Words.contextUsed(res, r), 12f, look.bg).apply {
            fontFeatureSettings = "tnum"
            setPadding(0, look.dp(2), 0, 0)
        })
        val basis = when {
            r.tokens <= 0 -> ""
            r.about -> res.getString(R.string.phone_context_estimated)
            else -> res.getString(R.string.phone_context_last)
        }
        if (basis.isNotEmpty()) {
            col.addView(look.text(basis, 12f, (look.bg and 0x00ffffff) or (0xa6 shl 24)).apply { setPadding(0, look.dp(2), 0, 0) })
        }
        meter.isActivated = true
        look.popup(face(meter), col, fill = look.ink) { meter.isActivated = false }
    }

    private fun icon(id: Int, color: Int): ImageView = ImageView(activity).apply {
        setImageDrawable(look.icon(id, color, 16))
        scaleType = ImageView.ScaleType.FIT_CENTER
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    // A tool button (desktop: toolButton): a 16 dp icon on a 28 × 30 face
    // (faceW wide), in a touch area as tall as a finger needs.
    private fun toolButton(id: Int, desc: String, faceW: Int = 28, onClick: () -> Unit): FrameLayout {
        val img = ImageView(activity).apply {
            setImageDrawable(activity.getDrawable(id)?.mutate())
            imageTintList = toolInk
            scaleType = ImageView.ScaleType.FIT_CENTER
            setPadding(look.dp(6), look.dp(7), look.dp(6), look.dp(7))
            isDuplicateParentStateEnabled = true
        }
        if (faceW < 28) img.setPadding(look.dp(1), look.dp(7), look.dp(1), look.dp(7))
        return faced(img, look.dp(faceW), onClick).apply {
            contentDescription = desc
            tooltipText = desc
        }
    }

    // A face 30 dp tall and width wide (or as wide as it needs), bare at
    // rest and boxFill while pressed or its menu is open, centered in a
    // touch area TOUCH tall that presses it.
    private fun faced(face: View, width: Int, onClick: () -> Unit): FrameLayout {
        face.isDuplicateParentStateEnabled = true
        face.background = fill()
        return FrameLayout(activity).apply {
            addView(face, FrameLayout.LayoutParams(width, look.dp(30), Gravity.CENTER))
            isClickable = true
            isFocusable = true
            setOnClickListener { onClick() }
        }
    }

    private fun face(button: FrameLayout): View = button.getChildAt(0)

    private fun fill(): Drawable = StateListDrawable().apply {
        val on = look.rounded(look.boxFill, 8)
        addState(intArrayOf(android.R.attr.state_pressed), on)
        addState(intArrayOf(android.R.attr.state_activated), on)
        addState(intArrayOf(), ColorDrawable(Color.TRANSPARENT))
    }

    // A scroll that takes at most about a third of the screen.
    private class Capped(context: Context) : ScrollView(context) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            var most = resources.displayMetrics.heightPixels / 3
            if (MeasureSpec.getMode(heightMeasureSpec) != MeasureSpec.UNSPECIFIED) most = minOf(most, MeasureSpec.getSize(heightMeasureSpec))
            super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(most, MeasureSpec.AT_MOST))
        }
    }

    companion object {
        private const val SAVED_NEW = "composer_new"
        private const val SAVED_TASK = "composer_task"
        private const val SAVED_MODE = "composer_mode"
        private const val FIELD_SP = 14f
        private const val TOUCH = 48 // the height a button takes to touch, in dp
        private const val TOOL_W = 30 // and a tool button's width, its face 28, so faces sit side by side as on desktop
        private const val RING = 3 // the focus ring around the box
        private const val MENU_W = 300 // the width of the toolbar's menus
        private const val WAYS_W = 220 // and of Send's
    }
}
