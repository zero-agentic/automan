package app.automan.companion

import android.app.Activity
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.text.TextUtils
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import org.json.JSONArray
import org.json.JSONObject
import java.io.Closeable
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * Automan's own screen on the phone, in a process of its own (":ui"): the
 * person asks Automan for a task, follows it and stops it, as in desktop
 * Automan's Ask Automan (apps/desktop/ui/ask.go), and finds the tasks that ended under
 * Activity (PastTasks), and schedules tasks (SchedulesActivity). Approvals and handoffs are answered on the card
 * over other apps (Overlays), and here on the same card: the running task's
 * own above the box (NeedCard), whose words answer it too, the others at the
 * top (NeedList); the model, its key and a task's
 * limits are in SettingsActivity.
 *
 * The agent cannot use this screen: the gateway refuses every action
 * while it is in front and hides what it shows (policy.IsAutomanScreen),
 * OwnUI refuses gestures on it, and its content is sensitive (Look). Only
 * the window's root stays visible to the service, which needs it to see
 * that Automan is in front.
 */
class TaskActivity : Activity() {

    private val main = Handler(Looper.getMainLooper())
    private lateinit var look: Look
    private lateinit var settings: TaskSettings
    private lateinit var secrets: Secrets
    private var sub: Closeable? = null

    private var state: JSONObject? = null // the core's latest; null while it cannot be reached
    private var down = "" // why the core cannot be reached, as logged
    private var notReadySince = 0L // uptime since when Automan is on but not ready, or 0
    private var serviceOn = false
    private var hasKey = false
    private var unrestricted = true // Android lets Automan use the battery without limits (Battery)
    private var checkingUpdate = false
    private var update: UpdateCheck.Update? = null

    private lateinit var oldHomeCard: View
    private lateinit var updateCard: View
    private lateinit var updateTitle: TextView
    private lateinit var updateNotes: TextView
    private lateinit var noCoreCard: View
    private var hasCore = true
    private lateinit var coreCard: View
    private lateinit var coreTitle: TextView
    private lateinit var coreDetail: TextView
    private lateinit var setupCard: View
    private lateinit var serviceStep: Look.SetupStep
    private lateinit var modelStep: Look.SetupStep
    private lateinit var setupButton: TextView
    private lateinit var batteryCard: View
    private lateinit var batteryBody: TextView
    private lateinit var batteryAllow: TextView
    private lateinit var computerCard: View
    private lateinit var computerTitle: TextView
    private lateinit var computerTask: TextView
    private lateinit var computerStop: TextView
    private lateinit var runCard: View
    private lateinit var runTask: TextView
    private lateinit var runUsage: TextView
    private lateinit var needCard: NeedCard // the request the task waits for, above the box
    private lateinit var needList: NeedList // the other requests, at the top
    private lateinit var endCard: EndCard
    // The message box pinned to the bottom: a new task, a message to the
    // running task (steer), or going on with the one that ended (continue).
    private lateinit var composer: Composer
    private var mode = Steering.Mode.NONE // what the box is for, as last shown
    private var boxNeed = "" // the request the box answers, by id
    private val hold = BoxHold()
    private lateinit var modelSheet: ModelSheet
    private var sending = false // a start, steer or continue on its way
    private var stopping = false // a stop on its way
    private var taking = false // a clear_queue or take_returned on its way
    private var visible = false // between onStart and onStop
    private var hidden: CountDownLatch? = null // counted down once the screen went to the back (leaveFirst)
    private lateinit var suggestions: Suggestions
    private var usedToday: String? = null // what the model used today (ModelUsage.today), as last read
    private lateinit var stepsHeading: TextView
    private lateinit var steps: StepList
    private lateinit var historyHeading: TextView
    private lateinit var historyGroup: LinearLayout
    private var historyShown = 0 // the tasks listed under Activity
    private var historyFor: String? = null // the task above the list when it was read ("" for none); null reads it again
    private var historyReads = 0 // counts reads, so that only the latest is shown

    private val rerender = Runnable { render() }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        look = Look(this)
        settings = TaskSettings(this)
        secrets = Secrets(this)
        hasCore = Core.available(this)
        modelSheet = ModelSheet(this, look, settings, secrets)
        val col = look.column()
        val header = look.header(getString(R.string.app_name), mark = true)
        header.addView(
            look.iconButton(R.drawable.ic_activity, getString(R.string.phone_activity)) {
                startActivity(Intent(this, HistoryActivity::class.java))
            },
        )
        header.addView(
            look.iconButton(R.drawable.ic_alarm, getString(R.string.phone_schedules)) {
                startActivity(Intent(this, SchedulesActivity::class.java))
            },
        )
        header.addView(look.iconButton(R.drawable.ic_settings, getString(R.string.phone_settings)) { openSettings() })
        col.addView(header, look.matchWrap())
        needList = NeedList(this, look) { card, n, d -> decide(card, n, d) }
        col.addView(needList.view, look.matchWrap())
        col.addView(noCoreCard(), look.below(12))
        col.addView(oldHomeCard(), look.below(12))
        col.addView(updateCard(), look.below(12))
        col.addView(setupCard(), look.below(12))
        col.addView(coreCard(), look.below(12))
        col.addView(batteryCard(), look.below(12))
        col.addView(computerCard(), look.below(12))
        col.addView(runCard(), look.below(12))
        endCard = EndCard(this, look) { dismiss() }
        suggestions = Suggestions(this, look) { i, keep -> decideNote(i, keep) }
        endCard.view.addView(suggestions.view, look.matchWrap())
        col.addView(endCard.view, look.below(12))
        stepsHeading = look.section(getString(R.string.phone_task_steps))
        col.addView(stepsHeading, look.matchWrap())
        steps = StepList(this, look)
        col.addView(steps.group, look.matchWrap())
        historyHeading = look.section(getString(R.string.phone_activity))
        col.addView(historyHeading, look.matchWrap())
        historyGroup = look.group()
        col.addView(historyGroup, look.matchWrap())
        composer = Composer(this, look, REQ_PICTURES, object : Composer.Host {
            override fun send() = this@TaskActivity.send()
            override fun listen() = this@TaskActivity.listen()
            override fun openModels(onClose: () -> Unit) = this@TaskActivity.openModels(onClose)
            override fun setLevel(level: String) = this@TaskActivity.setLevel(level)
            override fun setMode(mode: String) = this@TaskActivity.setMode(mode)
            override fun newTask() = dismiss()
            override fun sendWhenDone() = this@TaskActivity.send(whenDone = true)
            override fun stop() = this@TaskActivity.stop()
            override fun editQueued() = takeBack("clear_queue")
        })
        composer.restore(savedInstanceState, lastNonConfigurationInstance)
        needCard = NeedCard(this, look) { n, d -> decide(needCard, n, d) }
        composer.top(needCard.view)
        look.setScreen(col, composer.view)
    }

    // What the box holds outlives the screen made anew (a turn, a change
    // of theme or language).
    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        composer.save(outState)
    }

    override fun onRetainNonConfigurationInstance(): Any = composer.retained()

    override fun onStart() {
        super.onStart()
        visible = true
        // Without the core there is nothing to reach, and on-phone mode stays off.
        if (!hasCore) return
        sub = CoreClient.subscribe(this, { st -> main.post { onState(st) } }, { why -> main.post { onDown(why) } })
    }

    override fun onResume() {
        super.onResume()
        serviceOn = look.serviceOn()
        hasKey = settings.keyOptional() || secrets.has(settings.keyName())
        // The person may come back from Android's battery settings.
        unrestricted = Battery.unrestricted(this)
        update = UpdateCheck.offered(this)
        if (UpdateCheck.due(this)) checkUpdate()
        historyFor = null // Activity is read again.
        render()
        needCard.cameUp()
        needList.cameUp()
    }

    override fun onStop() {
        sub?.close()
        sub = null
        visible = false
        hidden?.countDown()
        hidden = null
        super.onStop()
    }

    override fun onDestroy() {
        look.dismissDialog()
        main.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    // The core.

    private fun onState(st: JSONObject) {
        state = st
        down = ""
        // A service turned off leaves the core running, without its phone.
        if (st.optJSONObject("device")?.optBoolean("ready") != true) serviceOn = look.serviceOn()
        render()
    }

    private fun onDown(why: String) {
        // The core is tried again every second: each reason is logged once.
        if (why != down) Log.w(TAG, "the core cannot be reached: $why")
        state = null
        down = why
        serviceOn = look.serviceOn()
        render()
    }

    // The screen: at most one of what Automan needs first (the service, the
    // core, a key and a model), then Automan on a computer while it uses the
    // phone, the task that runs or the one that ended, then the box for a
    // new one.

    private fun render() {
        main.removeCallbacks(rerender)
        noCoreCard.shown(!hasCore)
        if (!hasCore) {
            // A phone the core does not run on: Automan works there with a
            // computer, and this screen says only that.
            for (v in listOf(
                oldHomeCard, updateCard, coreCard, setupCard, batteryCard, computerCard, runCard, endCard.view,
                stepsHeading, steps.group, historyHeading, historyGroup,
            )) v.shown(false)
            composer.show(Composer.State())
            return
        }
        val st = state
        val device = st?.optJSONObject("device")
        val ready = serviceOn && device?.optBoolean("ready") == true
        val now = SystemClock.uptimeMillis()
        if (ready || !serviceOn) {
            notReadySince = 0
        } else if (notReadySince == 0L) {
            notReadySince = now
        }
        // The core takes a moment to start: say it failed only after that.
        val startingCore = !ready && serviceOn && now - notReadySince < CORE_GRACE_MS
        if (startingCore) main.postDelayed(rerender, CORE_GRACE_MS - (now - notReadySince))
        val agent = st?.optJSONObject("agent")
        val running = agent?.optBoolean("running") == true
        val need = Steering.boxNeed(st)
        val setUp = hasKey && settings.model().isNotEmpty()

        // Once after the core's data moved: the old data was not carried over.
        oldHomeCard.shown(st?.optBoolean("old_home") == true)

        val u = update
        updateCard.shown(u != null)
        if (u != null) {
            updateTitle.say(getString(R.string.phone_update_available, u.version))
            updateNotes.say(u.notes)
        }

        // Setup, one step at a time: the service, then the model and its
        // key. The core's own start is not a step: it says so on its card.
        setupCard.shown(!serviceOn || (!setUp && !running))
        serviceStep.state(done = serviceOn, now = !serviceOn)
        modelStep.state(done = setUp, now = serviceOn && !setUp)
        setupButton.text = getString(if (hasKey) R.string.phone_setup_model else R.string.phone_setup_key)
        coreCard.shown(serviceOn && !ready)
        if (serviceOn && !ready) {
            coreTitle.say(getString(if (startingCore) R.string.phone_core_starting else R.string.phone_core_failed))
            coreDetail.say(if (startingCore) "" else whyNotReady(device))
        }
        // Once Automan is set up, what keeps it running through a long task,
        // until the person allows it or puts it off. Whether a vendor's
        // autostart is on cannot be read, so that card stays until put off.
        batteryCard.shown(
            ready && setUp && !running && !settings.batteryPutOff && (!unrestricted || Battery.hasAutostart()),
        )
        batteryBody.shown(!unrestricted)
        batteryAllow.shown(!unrestricted)

        // An agent on this phone, or Automan on a computer (its claim),
        // drives the phone: a task here waits until it is done.
        val remote = st?.optJSONObject("remote")?.takeIf { !running }
        val computer = st?.optJSONObject("computer")?.takeIf { !running }
        computerCard.shown(ready && (remote != null || computer != null))
        if (remote != null) {
            computerTitle.say(getString(R.string.phone_pill_agent, remote.optString("agent")))
            computerTask.say(remote.optString("task"))
            computerStop.shown(true)
        } else if (computer != null) {
            computerTitle.say(getString(R.string.phone_computer_title))
            computerTask.say(computer.optString("task"))
            computerStop.shown(computer.optBoolean("stoppable"))
        } else {
            look.enable(computerStop, true)
        }

        runCard.shown(running)
        if (agent != null && running) {
            runTask.say(agent.optString("task"))
            runUsage.say(Words.usage(resources, agent))
        }

        endCard.view.shown(agent != null && !running)
        if (agent != null && !running) {
            endCard.show(agent)
            suggestions.show(agent)
        }

        // The box: while a task runs, its messages; once it ended and can go
        // on, Continue; else, once Automan is set up, a new task.
        mode = Steering.mode(running, Steering.continuable(agent), ready, setUp, need?.optString("kind").orEmpty())
        boxNeed = need?.optString("id").orEmpty()
        hold.turned(mode, boxNeed, now)
        needCard.show(need)
        needList.show(Steering.otherNeeds(st))
        composer.show(boxState(agent))
        // What Stop gave back comes into the box.
        if (mode != Steering.Mode.NONE && Steering.returned(agent)) takeBack("take_returned")

        val task = st?.optJSONObject("task")
        val taskSteps = task?.optJSONArray("steps") ?: JSONArray()
        steps.show(taskSteps, task?.optString("state").orEmpty(), agent)
        stepsHeading.shown(!steps.empty)
        steps.group.shown(!steps.empty)
        renderHistory(st, running)
    }

    /** What the box shows in its mode: the task's model and context, or those of a new task. */
    private fun boxState(agent: JSONObject?): Composer.State {
        val others = LocalAgents.othersWork(state)
        if (mode == Steering.Mode.NONE) return Composer.State()
        val def = PermissionMode.default(state).ifEmpty { PermissionMode.DEFAULT }
        if (mode == Steering.Mode.NEW || agent == null) {
            val levels = settings.levels()
            return Composer.State(
                mode = mode,
                model = settings.modelLabel(),
                levels = levels,
                level = Thinking.clamp(levels, settings.thinking),
                defaultMode = def,
                askRules = PermissionMode.askRules(state),
                ring = AgentState.ring(null, settings.svc().window(settings.model())),
                busy = sending,
                others = others,
            )
        }
        val m = AgentState.model(agent)
        val svc = ModelServices.byId(this, m.service)
        return Composer.State(
            mode = mode,
            task = agent.optString("task"),
            queued = Steering.queued(agent),
            model = svc?.modelLabel(m.model) ?: m.model,
            levels = m.levels,
            level = m.used,
            permission = PermissionMode.of(agent, def),
            defaultMode = def,
            askRules = PermissionMode.askRules(state),
            ring = AgentState.ring(agent, svc?.window(m.model) ?: 0),
            busy = sending,
            stopping = stopping,
            others = others,
            modelEnabled = mode == Steering.Mode.STEER || !sending,
            need = boxNeed,
        )
    }

    private fun whyNotReady(device: JSONObject?): String {
        // Why the core cannot be reached is in the log (onDown), in a
        // developer's words; the person gets what to do.
        if (state == null) return getString(R.string.phone_core_failed_hint)
        return listOf(device?.let { Words.shown(it, "line") }.orEmpty(), device?.optString("detail").orEmpty())
            .filter { it.isNotEmpty() }.distinct().joinToString("\n")
    }

    // What the box sends.

    private fun send(whenDone: Boolean = false) {
        if (hold.holds(SystemClock.uptimeMillis())) return
        val x = composer.attach.extra
        if (!Steering.canSend(mode, composer.text, x, sending || composer.attach.reading, LocalAgents.othersWork(state))) return
        val d = composer.draft ?: return
        when (mode) {
            Steering.Mode.NEW -> startTask(d, x)
            Steering.Mode.STEER -> sendSteer(d, x, whenDone)
            Steering.Mode.CONTINUE -> continueTask(d, x)
            Steering.Mode.DENY -> answer(d, "deny")
            Steering.Mode.DONE -> answer(d, "allow_once")
            Steering.Mode.NONE -> {}
        }
    }

    // A request's answer.

    /** Answers the request the box answers with its words: the reason of a Deny, the note of Done. */
    private fun answer(d: Composer.Draft, decision: String) {
        if (boxNeed.isEmpty()) return
        sending = true
        composer.error("")
        render()
        decide(boxNeed, decision, composer.text.trim()) { why ->
            sending = false
            if (why == null) composer.clear(d) else composer.error(why)
            render()
        }
    }

    /** Answers a request from its card, which says why the answer did not go. */
    private fun decide(card: NeedCard, need: JSONObject, decision: String) =
        decide(need.optString("id"), decision, "") { why -> if (why != null) card.error(why) }

    /** Sends the core the person's answer to a request; done gets why it did not go, or null, on the main thread. */
    private fun decide(need: String, decision: String, note: String, done: (String?) -> Unit) {
        val req = CoreClient.cmd("decide", "need" to need, "decision" to decision)
        if (note.isNotEmpty()) req.put("note", note)
        CoreClient.send(req) { err ->
            if (err != null) Log.w(TAG, "could not answer", err)
            main.post { done(err?.let { getString(R.string.phone_err_answer) }) }
        }
    }

    /** The words a message goes with: those typed, or what it asks of the screen or the pictures. */
    private fun words(x: Steering.Extra): String =
        Steering.words(composer.text, x, getString(R.string.phone_screen_default), getString(R.string.phone_pictures_default))

    /** Starts a task with the box's message and what goes with it, on the model Settings has. */
    private fun startTask(d: Composer.Draft, x: Steering.Extra) {
        val task = words(x)
        sending = true
        composer.error("")
        render()
        val id = settings.service
        val name = settings.keyName(id)
        val optional = settings.keyOptional(id)
        CoreClient.background {
            val why = try {
                val key = secrets.load(name)
                when {
                    key != null || optional && !secrets.has(name) -> {
                        if (x.screen) leaveFirst()
                        CoreClient.call(Steering.attach(settings.startRequest(task, key.orEmpty(), id, d.mode), x))
                        null
                    }
                    secrets.has(name) -> getString(R.string.phone_err_key_lost)
                    else -> getString(R.string.phone_no_key)
                }
            } catch (e: CoreClient.Refused) {
                startError(e)
            } catch (e: Exception) {
                Log.w(TAG, "could not start the task", e)
                getString(R.string.phone_err_start)
            }
            main.post { started(d, why) }
        }
    }

    // After a start or a continue: the draft goes, and the agent works in
    // the app the person was in, where the Working pill follows it; or why
    // it did not go.
    private fun started(d: Composer.Draft, why: String?) {
        sending = false
        if (why == null) {
            composer.clear(d)
            moveTaskToBack(true)
        } else {
            showError(why)
        }
        render()
    }

    /**
     * Before a message about the screen, from a background thread: the
     * task screen goes to the back, and the message waits until the app
     * behind it shows (at most GONE_MS, then LEAVE_MS, as the ask panel
     * waits), so that the core reads that app's screen and not Automan's,
     * which the gateway refuses to read.
     */
    private fun leaveFirst() {
        val gone = CountDownLatch(1)
        main.post {
            if (!visible) {
                gone.countDown()
            } else {
                hidden = gone
                moveTaskToBack(true)
            }
        }
        gone.await(GONE_MS, TimeUnit.MILLISECONDS)
        Thread.sleep(LEAVE_MS)
    }

    /** Says why in the box; when the screen went to the back meanwhile (leaveFirst), in a toast too. */
    private fun showError(why: String) {
        composer.error(why)
        if (!visible && why.isNotEmpty()) Toast.makeText(applicationContext, why, Toast.LENGTH_LONG).show()
    }

    private fun listen() {
        try {
            @Suppress("DEPRECATION")
            startActivityForResult(QuickAccess.voiceIntent(), REQ_VOICE)
        } catch (e: Exception) {
            Log.w(TAG, "no speech recognizer", e)
            composer.error(getString(R.string.phone_voice_none))
        }
    }

    @Deprecated("Activity's own; Automan's screens need no AndroidX")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        if (resultCode != RESULT_OK) return
        when (requestCode) {
            REQ_PICTURES -> composer.attach.picked(data)
            REQ_VOICE -> QuickAccess.heard(data).takeIf { it.isNotEmpty() }?.let { composer.hear(it) }
        }
    }

    private fun startError(e: CoreClient.Refused): String = when (e.code) {
        "no_device" -> getString(R.string.phone_err_no_device)
        "no_key" -> getString(R.string.phone_no_key)
        "no_model" -> getString(R.string.phone_err_no_model)
        "busy" -> getString(R.string.phone_err_busy)
        "computer" -> getString(R.string.phone_err_computer)
        "shared" -> getString(R.string.phone_msg_shared)
        "no_task" -> "" // Start waits for a task; nothing to say.
        else -> {
            Log.w(TAG, "the core refused the task [${e.code}]: ${e.message}")
            getString(R.string.phone_err_start)
        }
    }

    // The person's messages to Automan (Steering).

    /**
     * Sends the box's message, with what goes with it, to the running
     * task: now, which the model reads with its next request, or when done
     * (a follow-up), which waits until the agent would stop. A question
     * about the screen leaves the task screen first, unless the task works
     * on the background screen, whose screen the core reads then.
     */
    private fun sendSteer(d: Composer.Draft, x: Steering.Extra, whenDone: Boolean) {
        val text = words(x)
        val leave = x.screen && state?.optBoolean("background") != true
        sending = true
        composer.error("")
        render()
        CoreClient.background {
            val failed = try {
                if (leave) leaveFirst()
                val req = CoreClient.cmd("steer", "text" to text)
                if (whenDone) req.put("deliver_as", "follow_up")
                CoreClient.call(Steering.attach(req, x))
                null
            } catch (e: Exception) {
                e
            }
            main.post { sent(d, failed) }
        }
    }

    private fun sent(d: Composer.Draft, failed: Exception?) {
        sending = false
        when {
            failed == null -> composer.clear(d)
            // The task ended meanwhile: the message stays, and the box goes on with the task.
            failed is CoreClient.Refused && Steering.refusal(failed.code) == Steering.Refusal.ENDED -> {}
            else -> showError(messageError(failed))
        }
        render()
    }

    /**
     * Takes the person's messages back into the box: those queued (cmd
     * clear_queue, Edit queued), or those Stop gave back (take_returned).
     * One at a time.
     */
    private fun takeBack(cmd: String) {
        if (taking) return
        taking = true
        composer.error("")
        CoreClient.background {
            var failed: Exception? = null
            val back = try {
                Steering.taken(CoreClient.call(CoreClient.cmd(cmd)))
            } catch (e: Exception) {
                failed = e
                emptyList()
            }
            val err = failed
            main.post {
                taking = false
                if (err != null) composer.error(messageError(err)) else composer.takeBack(back, focus = cmd == "clear_queue")
            }
        }
    }

    /** What the screen says when steer, clear_queue or take_returned failed; "" for nothing. */
    private fun messageError(e: Exception): String {
        if (e !is CoreClient.Refused) {
            Log.w(TAG, "could not send the message", e)
            return getString(R.string.phone_steer_failed, e.message ?: e.toString())
        }
        return when (Steering.refusal(e.code)) {
            Steering.Refusal.EMPTY -> getString(R.string.phone_msg_empty)
            Steering.Refusal.SHARED -> getString(R.string.phone_msg_shared)
            // The task ended: the state shows what became of it.
            Steering.Refusal.ENDED -> ""
            Steering.Refusal.FAILED -> {
                Log.w(TAG, "the core refused the message [${e.code}]: ${e.message}")
                getString(R.string.phone_steer_failed, e.message.orEmpty())
            }
        }
    }

    /**
     * Goes on with the task that ended, with the box's message and what
     * goes with it. Like Start, it hands the
     * core the key again. A question about the screen leaves the task
     * screen first: the task takes the phone's own screen as it connects.
     */
    private fun continueTask(d: Composer.Draft, x: Steering.Extra) {
        val text = words(x)
        sending = true
        composer.error("")
        render()
        // The key of the service the task runs on, which Settings may have
        // changed since: the name it is saved under. A local server needs
        // none.
        val agent = state?.optJSONObject("agent")
        val keyName = agent?.optString("key_name").orEmpty()
            .ifEmpty { settings.keyName() }
        val optional = agent?.optBoolean("key_optional") == true
        CoreClient.background {
            val why = try {
                val key = secrets.load(keyName)
                when {
                    key != null || optional && !secrets.has(keyName) -> {
                        if (x.screen) leaveFirst()
                        CoreClient.call(Steering.attach(CoreClient.cmd("continue", "text" to text, "key" to key.orEmpty()), x))
                        null
                    }
                    secrets.has(keyName) -> getString(R.string.phone_err_key_lost)
                    else -> getString(R.string.phone_no_key)
                }
            } catch (e: CoreClient.Refused) {
                continueRefused(e)
            } catch (e: Exception) {
                Log.w(TAG, "could not continue the task", e)
                getString(R.string.phone_steer_failed, e.message ?: e.toString())
            }
            main.post { started(d, why) }
        }
    }

    private fun continueRefused(e: CoreClient.Refused): String = when (e.code) {
        // As Start says them.
        "no_device", "no_key", "no_model", "busy", "computer", "shared" -> startError(e)
        "empty" -> getString(R.string.phone_msg_empty)
        "cannot_continue" -> getString(R.string.phone_cannot_continue)
        else -> {
            Log.w(TAG, "the core refused to continue [${e.code}]: ${e.message}")
            getString(R.string.phone_steer_failed, e.message.orEmpty())
        }
    }

    // The model and how much it thinks: before a task, the next task's, as
    // Settings › Model chooses them; while it runs from its next request,
    // and once it ended for Continue, the task's (ModelSheet).

    private fun openModels(onClose: () -> Unit) {
        val agent = state?.optJSONObject("agent")
        val lines = sheetLines(agent)
        if (mode == Steering.Mode.NEW || agent == null) {
            modelSheet.open(settings.service, settings.model(), lines, onClose, ::chooseModel)
        } else {
            val m = AgentState.model(agent)
            modelSheet.open(m.service, m.model, lines, onClose, ::switchModel)
        }
    }

    /**
     * The numbers at the model sheet's end, as desktop's model menu ends:
     * the context, before a task a task's limits, and today's use.
     */
    private fun sheetLines(agent: JSONObject?): List<ModelSheet.Line> {
        val limits = if (mode == Steering.Mode.NEW) {
            listOf(
                Words.steps(resources, settings.maxSteps),
                Words.minutes(resources, settings.maxMinutes),
                Words.limit(resources, settings.priced(), settings.maxCost, settings.tokenLimit),
            ).joinToString(" · ")
        } else {
            ""
        }
        return listOfNotNull(
            boxState(agent).ring?.let { ModelSheet.Line(getString(R.string.phone_context_title), Words.contextUsed(resources, it)) },
            limits.takeIf { it.isNotEmpty() }?.let { ModelSheet.Line(getString(R.string.phone_task_limit, it)) },
            usedToday?.let { ModelSheet.Line(it) },
        )
    }

    /** Makes o the next task's model, as Settings › Model does. */
    private fun chooseModel(o: ModelSheet.Offer) {
        settings.service = o.service
        settings.setModel(o.service, o.model)
        render()
    }

    private fun setLevel(level: String) {
        composer.error("")
        if (mode == Steering.Mode.NEW) {
            settings.thinking = level
            render()
            return
        }
        CoreClient.send(CoreClient.cmd("thinking", "level" to level)) { err ->
            if (err == null) return@send
            Log.w(TAG, "could not change the thinking", err)
            val why = if ((err as? CoreClient.Refused)?.code == "cannot_continue") {
                getString(R.string.phone_cannot_continue)
            } else {
                getString(R.string.phone_reason_failed, err.message.orEmpty())
            }
            main.post { composer.error(why) }
        }
    }

    /** Changes the task's permission mode from its next action; "" follows the default. */
    private fun setMode(m: String) {
        composer.error("")
        CoreClient.send(CoreClient.cmd("task_mode", "mode" to m)) { err ->
            if (err == null) return@send
            Log.w(TAG, "could not change the mode", err)
            val why = if ((err as? CoreClient.Refused)?.code == "cannot_continue") {
                getString(R.string.phone_cannot_continue)
            } else {
                getString(R.string.phone_mode_failed, err.message.orEmpty())
            }
            main.post { composer.error(why) }
        }
    }

    /**
     * Switches the task to o, with its service's key (which may be another
     * than the task's), at the task's address when o is of its service.
     */
    private fun switchModel(o: ModelSheet.Offer) {
        composer.error("")
        val name = settings.keyName(o.service)
        val optional = settings.keyOptional(o.service)
        val task = state?.optJSONObject("agent")?.let { AgentState.model(it) }
        val url = if (task?.service == o.service) task.baseUrl else settings.baseUrl(o.service)
        val req = CoreClient.cmd("model", "service" to o.service, "model" to o.model, "base_url" to url)
        CoreClient.background {
            val why = try {
                val key = secrets.load(name)
                when {
                    key != null || optional && !secrets.has(name) -> {
                        CoreClient.call(req.put("key", key.orEmpty()))
                        null
                    }
                    secrets.has(name) -> getString(R.string.phone_err_key_lost)
                    else -> getString(R.string.phone_no_key)
                }
            } catch (e: CoreClient.Refused) {
                when (e.code) {
                    "too_long" -> getString(R.string.phone_switch_failed, o.label, getString(R.string.phone_switch_too_long))
                    "no_key" -> getString(R.string.phone_no_key)
                    "no_model" -> getString(R.string.phone_err_no_model)
                    "cannot_continue" -> getString(R.string.phone_cannot_continue)
                    else -> {
                        Log.w(TAG, "the core refused the model [${e.code}]: ${e.message}")
                        getString(R.string.phone_switch_failed, o.label, e.message.orEmpty())
                    }
                }
            } catch (e: Exception) {
                Log.w(TAG, "could not switch the model", e)
                getString(R.string.phone_switch_failed, o.label, e.message ?: e.toString())
            }
            main.post { if (why != null) composer.error(why) }
        }
    }

    private fun stop() {
        stopping = true
        render()
        CoreClient.send(CoreClient.cmd("stop")) {
            main.post {
                stopping = false
                render()
            }
        }
    }

    // Stop on the card does what Stop on the pill does: it stops the agent
    // on this phone, or ends Automan on a computer's claim; desktop Automan
    // stops its agent when it hears.
    private fun stopComputer() {
        look.enable(computerStop, false)
        val agent = state?.optJSONObject("remote") != null
        CoreClient.send(if (agent) CoreClient.cmd("stop") else CoreClient.cmd("stop", "computer" to true)) { err ->
            if (err != null) main.post { look.enable(computerStop, true) }
        }
    }

    private fun dismiss() {
        composer.error("")
        CoreClient.send(CoreClient.cmd("dismiss"))
    }

    // Keep or Drop on a note the task suggested; the state shows the answer.
    private fun decideNote(i: Int, keep: Boolean) {
        CoreClient.send(CoreClient.cmd(if (keep) "keep" else "drop", "index" to i)) { err ->
            if (err != null) main.post { if (!isDestroyed) suggestions.failed((err as? CoreClient.Refused)?.code ?: "") }
        }
    }

    private fun openSettings() {
        startActivity(Intent(this, SettingsActivity::class.java))
    }

    // Updates, for builds that do not come with desktop Automan's.

    private fun checkUpdate() {
        if (checkingUpdate) return
        checkingUpdate = true
        val app = applicationContext
        CoreClient.background {
            try {
                UpdateCheck.check(app)
            } catch (_: Exception) {
                // Offline, or no feed: the next visit tries again.
            }
            main.post {
                checkingUpdate = false
                update = UpdateCheck.offered(app)
                render()
            }
        }
    }

    private fun putOffUpdate() {
        update?.let { UpdateCheck.putOff(this, it) }
        update = null
        render()
    }

    private fun downloadUpdate() {
        val u = update ?: return
        UpdateInstall.startFrom(this, u)
    }

    // Activity: the latest tasks that ended, without the one the screen
    // shows above. It is read again when the screen comes back and when
    // that task changes (one ended, or was dismissed), and hidden while a
    // task runs and while the core cannot be reached. Show all opens the
    // whole history.

    private fun renderHistory(st: JSONObject?, running: Boolean) {
        val shown = if (st == null || running) null else st.optJSONObject("task")?.optString("id").orEmpty()
        if (shown != null && shown != historyFor) readHistory(shown)
        val on = shown != null && historyShown > 0
        historyHeading.shown(on)
        historyGroup.shown(on)
    }

    private fun readHistory(shown: String) {
        historyFor = shown
        val n = ++historyReads
        CoreClient.background {
            // What the model used today changes as tasks end, as the list does.
            val today = try {
                ModelUsage.today(resources, ModelUsage.read())
            } catch (_: Exception) {
                usedToday
            }
            main.post {
                if (!isDestroyed && today != usedToday) {
                    usedToday = today
                    render()
                }
            }
            // A read that fails keeps the list as it was, until the next.
            val page = try {
                PastTasks.page(this, 0, RECENT + 1)
            } catch (_: Exception) {
                null
            }
            main.post { if (page != null && n == historyReads && !isDestroyed) showHistory(page, shown) }
        }
    }

    private fun showHistory(page: PastTasks.Page, shown: String) {
        val tasks = page.tasks.filter { it.optString("id") != shown }
        historyGroup.removeAllViews()
        for (t in tasks.take(RECENT)) {
            val id = t.optString("id")
            look.addRow(historyGroup, PastTasks.row(this, look, t, withDay = true) { PastTasks.open(this, id) }.view)
        }
        if (page.more || tasks.size > RECENT) {
            val all = look.row(getString(R.string.phone_history_all)) { startActivity(Intent(this, HistoryActivity::class.java)) }
            all.title.setTextColor(look.accent)
            look.addRow(historyGroup, all.view)
        }
        historyShown = minOf(tasks.size, RECENT)
        render()
    }

    // The cards.

    private fun oldHomeCard(): View {
        val c = look.card(look.accentTint)
        c.addView(look.text(getString(R.string.phone_old_home_title), Look.BODY, look.ink, 600))
        c.addView(look.text(getString(R.string.phone_old_home_body), Look.SMALL, look.ink2).apply { setPadding(0, look.dp(4), 0, 0) })
        c.addView(
            look.buttons(look.button(getString(R.string.phone_dismiss), Look.Kind.PLAIN) { CoreClient.send(CoreClient.cmd("old_home_told")) }),
            look.matchWrap(),
        )
        oldHomeCard = c
        return c
    }

    private fun updateCard(): View {
        updateTitle = look.text("", Look.BODY, look.ink, 600)
        updateNotes = look.text("", Look.SMALL, look.ink2).apply {
            maxLines = 4
            ellipsize = TextUtils.TruncateAt.END
            setPadding(0, look.dp(4), 0, 0)
        }
        val c = look.card(look.accentTint)
        c.addView(updateTitle)
        c.addView(updateNotes)
        c.addView(
            look.buttons(
                look.button(getString(R.string.phone_update_later), Look.Kind.PLAIN) { putOffUpdate() },
                look.button(getString(R.string.phone_update_download), Look.Kind.PRIMARY) { downloadUpdate() },
            ),
            look.matchWrap(),
        )
        updateCard = c
        return c
    }

    private fun noCoreCard(): View {
        val c = look.card()
        c.addView(look.text(getString(R.string.phone_no_core_title), Look.HEADLINE, look.ink, 600))
        c.addView(look.text(getString(R.string.phone_no_core_body), Look.BODY, look.ink2).apply { setPadding(0, look.dp(6), 0, 0) })
        noCoreCard = c
        return c
    }

    // Setting Automan up: the service, then the model and its key.
    private fun setupCard(): View {
        val c = look.card()
        c.addView(look.text(getString(R.string.phone_setup_title), Look.HEADLINE, look.ink, 600))
        c.addView(look.text(getString(R.string.phone_setup), Look.SMALL, look.ink2).apply { setPadding(0, look.dp(4), 0, look.dp(2)) })

        serviceStep = look.SetupStep(1, getString(R.string.phone_setup_service))
        serviceStep.body.addView(look.text(getString(R.string.phone_off_body), Look.SMALL, look.ink2), look.matchWrap())
        serviceStep.body.addView(
            look.buttons(look.button(getString(R.string.phone_open_accessibility), Look.Kind.PRIMARY) { look.openAccessibility() })
                .apply { gravity = Gravity.START },
            look.matchWrap(),
        )
        // From Android 13 the setting is restricted for apps installed
        // outside an app store until the person allows it in App info.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            serviceStep.body.addView(
                look.text(getString(R.string.phone_restricted), Look.SMALL, look.ink3).apply { setPadding(0, look.dp(12), 0, 0) },
                look.matchWrap(),
            )
            serviceStep.body.addView(
                look.buttons(look.button(getString(R.string.phone_app_info)) { look.openAppInfo() }).apply {
                    gravity = Gravity.START
                    setPadding(0, look.dp(8), 0, 0)
                },
                look.matchWrap(),
            )
        }
        c.addView(serviceStep.view, look.matchWrap())

        modelStep = look.SetupStep(2, getString(R.string.phone_setup_model_step))
        modelStep.body.addView(look.text(getString(R.string.phone_setup_model_body), Look.SMALL, look.ink2), look.matchWrap())
        setupButton = look.button("", Look.Kind.PRIMARY) { openSettings() }
        modelStep.body.addView(look.buttons(setupButton).apply { gravity = Gravity.START }, look.matchWrap())
        c.addView(modelStep.view, look.matchWrap())
        setupCard = c
        return c
    }

    private fun coreCard(): View {
        coreTitle = look.text("", Look.BODY, look.ink, 600)
        coreDetail = look.text("", Look.SMALL, look.ink3).apply { setPadding(0, look.dp(6), 0, 0) }
        coreDetail.say("")
        val c = look.card()
        c.addView(coreTitle)
        c.addView(coreDetail)
        coreCard = c
        return c
    }

    private fun batteryCard(): View {
        val c = look.card()
        c.addView(look.text(getString(R.string.phone_battery_title), Look.BODY, look.ink, 600))
        batteryBody = look.text(getString(R.string.phone_battery_body), Look.SMALL, look.ink2).apply {
            setPadding(0, look.dp(6), 0, 0)
        }
        c.addView(batteryBody, look.matchWrap())
        val buttons = mutableListOf<View>(
            look.button(getString(R.string.phone_update_later), Look.Kind.PLAIN) {
                settings.batteryPutOff = true
                render()
            },
        )
        if (Battery.hasAutostart()) {
            c.addView(
                look.text(getString(R.string.phone_autostart_body), Look.SMALL, look.ink2).apply { setPadding(0, look.dp(6), 0, 0) },
                look.matchWrap(),
            )
            buttons += look.button(getString(R.string.phone_autostart_open)) { Battery.openAutostart(this) }
        }
        batteryAllow = look.button(getString(R.string.phone_battery_allow), Look.Kind.PRIMARY) { Battery.askUnrestricted(this) }
        buttons += batteryAllow
        c.addView(look.buttons(*buttons.toTypedArray()), look.matchWrap())
        batteryCard = c
        return c
    }

    private fun computerCard(): View {
        val top = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        top.addView(look.text("●", Look.SMALL, look.accent).apply { setPadding(0, 0, look.dp(8), 0) })
        computerTitle = look.text("", Look.BODY, look.ink, 600)
        top.addView(
            computerTitle,
            LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f),
        )
        computerStop = look.button(getString(R.string.phone_stop), Look.Kind.DANGER) { stopComputer() }
        top.addView(computerStop)
        computerTask = look.text("", Look.BODY, look.ink2).apply { setPadding(0, look.dp(8), 0, 0) }
        computerTask.say("")
        val detail = look.text(getString(R.string.phone_computer_detail), Look.SMALL, look.ink3).apply {
            setPadding(0, look.dp(6), 0, 0)
        }
        val c = look.card(look.accentTint)
        c.addView(top, look.matchWrap())
        c.addView(computerTask, look.matchWrap())
        c.addView(detail, look.matchWrap())
        computerCard = c
        return c
    }

    private fun runCard(): View {
        val top = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        top.addView(look.text("●", Look.SMALL, look.green).apply { setPadding(0, 0, look.dp(8), 0) })
        top.addView(
            look.text(getString(R.string.phone_task_working), Look.BODY, look.ink, 600),
            LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f),
        )
        runTask = look.text("", Look.BODY, look.ink).apply { setPadding(0, look.dp(8), 0, 0) }
        runUsage = look.text("", Look.SMALL, look.ink2).apply { setPadding(0, look.dp(4), 0, 0) }
        val c = look.card(look.accentTint)
        c.addView(top, look.matchWrap())
        for (v in listOf(runTask, runUsage)) c.addView(v, look.matchWrap())
        runCard = c
        return c
    }

    companion object {
        private const val TAG = "AutomanScreens"
        private const val CORE_GRACE_MS = 3_000L
        private const val RECENT = 5 // the tasks Activity lists
        private const val REQ_VOICE = 1
        private const val REQ_PICTURES = 2
        private const val GONE_MS = 2_000L // at most this for the screen to go to the back
        private const val LEAVE_MS = 400L // after it, for the accessibility service to see the app's window
    }
}
