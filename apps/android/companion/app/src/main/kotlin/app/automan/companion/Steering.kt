package app.automan.companion

import org.json.JSONArray
import org.json.JSONObject
import java.util.Base64

/**
 * The person's messages to Automan's own agent (internal/standalone,
 * control.go), as pi's two queues: steer sends one to the running task
 * now, which the model reads with its next request, or when done
 * (deliver_as follow_up), which waits until the agent would stop. Until
 * read they wait in the state's agent.steering and agent.follow_up;
 * clear_queue (Edit queued) takes them back into the box, and so does
 * take_returned with those Stop gave back (agent.returned). Once a task
 * ended and agent.continuable says so, continue goes on with it with a
 * new message. Every message, a new task's too, may carry pictures and ask
 * about the screen (standalone-phone.md, "Queued messages" and "Pictures
 * and the screen on every message"). The task screen (TaskActivity) shows
 * both.
 */
object Steering {

    /** A picture as the model takes it (StartImage): its type and its bytes. */
    class Picture(val mime: String, val data: ByteArray)

    /** What goes with a message besides its words (operator.Extra). */
    data class Extra(val pictures: List<Picture> = emptyList(), val screen: Boolean = false) {
        val empty: Boolean get() = pictures.isEmpty() && !screen
    }

    /** How many pictures went with a message, and whether it asks about the screen. */
    data class Tags(val images: Int, val screen: Boolean) {
        val none: Boolean get() = images == 0 && !screen
    }

    /** The tags of a queued message (standalone.Message), or of the step of one the model read. */
    fun tags(o: JSONObject?): Tags = Tags(maxOf(0, o?.optInt("images") ?: 0), o?.optBoolean("screen") == true)

    /** A message the model has not read yet (standalone.Message); whenDone: a follow-up, else steering. */
    data class Message(val id: String, val text: String, val ms: Long, val tags: Tags = Tags(0, false), val whenDone: Boolean = false)

    /** The messages queued in an agent's state: steering, then follow-ups, each oldest first. */
    fun queued(agent: JSONObject?): List<Message> {
        val out = ArrayList<Message>()
        for ((key, whenDone) in listOf("steering" to false, "follow_up" to true)) {
            val a = agent?.optJSONArray(key) ?: continue
            for (i in 0 until a.length()) {
                val m = a.optJSONObject(i) ?: continue
                val id = m.optString("id")
                if (id.isEmpty()) continue
                out += Message(id, m.optString("text"), m.optLong("ms"), tags(m), whenDone)
            }
        }
        return out
    }

    /** Whether a stopped task gave the person's queued messages back (agent.returned), for take_returned. */
    fun returned(agent: JSONObject?): Boolean = (agent?.optJSONArray("returned")?.length() ?: 0) > 0

    /** A message given back for the box (standalone.Taken), by clear_queue or take_returned. */
    class Taken(val text: String, val screen: Boolean = false, val pictures: List<Picture> = emptyList())

    /** The messages of clear_queue's or take_returned's reply. */
    fun taken(reply: JSONObject): List<Taken> {
        val a = reply.optJSONArray("messages") ?: return emptyList()
        val out = ArrayList<Taken>(a.length())
        for (i in 0 until a.length()) {
            val m = a.optJSONObject(i) ?: continue
            val pics = ArrayList<Picture>()
            val ims = m.optJSONArray("images")
            for (j in 0 until (ims?.length() ?: 0)) {
                val im = ims!!.optJSONObject(j) ?: continue
                pics += Picture(im.optString("mime"), Base64.getDecoder().decode(im.optString("data")))
            }
            out += Taken(m.optString("text"), m.optBoolean("screen"), pics)
        }
        return out
    }

    /**
     * The box once messages given back went into it, as pi's editor takes
     * them (desktop: intoBox): their words, a blank line apart, before what
     * the box holds; added, their pictures that fit after the box's
     * (dropped: those that did not); the screen when any asks about it.
     */
    class Into(val text: String, val added: List<Picture>, val dropped: Int, val screen: Boolean)

    fun into(text: String, x: Extra, back: List<Taken>): Into {
        val words = back.map { it.text.trim() }.filter { it.isNotEmpty() } + listOfNotNull(text.trim().ifEmpty { null })
        val pics = back.flatMap { it.pictures }
        val room = maxOf(0, Pictures.MAX - x.pictures.size)
        return Into(words.joinToString("\n\n"), pics.take(room), maxOf(0, pics.size - room), x.screen || back.any { it.screen })
    }

    /**
     * The words a message goes with: those typed, or without any what it
     * asks of the screen (screen) or of the pictures (pictures), as
     * desktop Automan's draft words it (apps/desktop/ui/drafts.go).
     */
    fun words(typed: String, x: Extra, screen: String, pictures: String): String = when {
        typed.isNotBlank() -> typed.trim()
        x.screen -> screen
        x.pictures.isNotEmpty() -> pictures
        else -> ""
    }

    /** Puts x on a start, steer or continue command. */
    fun attach(req: JSONObject, x: Extra): JSONObject {
        if (x.screen) req.put("screen", true)
        if (x.pictures.isNotEmpty()) {
            val a = JSONArray()
            for (p in x.pictures) {
                a.put(JSONObject().put("mime", p.mime).put("data", Base64.getEncoder().encodeToString(p.data)))
            }
            req.put("images", a)
        }
        return req
    }

    /** Whether the agent's task ended and may go on (AgentState.Continuable). */
    fun continuable(agent: JSONObject?): Boolean =
        agent != null && !agent.optBoolean("running") && agent.optBoolean("continuable")

    /**
     * The request the running task waits for, which the box answers and
     * whose card is above it; null while none runs or waits. Another
     * agent's never takes the box.
     */
    fun boxNeed(state: JSONObject?): JSONObject? {
        if (state?.optJSONObject("agent")?.optBoolean("running") != true) return null
        return needs(state).firstOrNull { it.optBoolean("own") }
    }

    /** The other requests that wait for the person. */
    fun otherNeeds(state: JSONObject?): List<JSONObject> {
        val box = boxNeed(state)
        return needs(state).filter { it !== box }
    }

    private fun needs(state: JSONObject?): List<JSONObject> {
        val a = state?.optJSONArray("needs") ?: return emptyList()
        return (0 until a.length()).mapNotNull { a.optJSONObject(it) }
    }

    /** What the task screen's message box is for (Composer). */
    enum class Mode {
        /** No box: Automan is not ready or not set up, and no task runs. */
        NONE,

        /** Starts a task. */
        NEW,

        /** A message to the running task (steer): now, or when done. */
        STEER,

        /** Goes on with the task that ended (continue). */
        CONTINUE,

        /** Denies the approval the task waits for, with the words as the reason (decide). */
        DENY,

        /** Answers the handoff the task waits for with Done, with the words as the note (decide). */
        DONE,
        ;

        /** Whether the box answers a request, as desktop's box does while one waits (apps/desktop/ui/composer.go, modeAnswer and modeDone). */
        val answers: Boolean get() = this == DENY || this == DONE
    }

    /**
     * The box's mode: a running task takes messages whatever else holds,
     * or, while it waits for the person (need, the kind of the request:
     * approval or handoff), answers them; else Automan must be ready and
     * set up, to go on with a task that ended and can (continuable) or to
     * start one.
     */
    fun mode(running: Boolean, continuable: Boolean, ready: Boolean, setUp: Boolean, need: String = ""): Mode = when {
        running && need == "approval" -> Mode.DENY
        running && need == "handoff" -> Mode.DONE
        running -> Mode.STEER
        !ready || !setUp -> Mode.NONE
        continuable -> Mode.CONTINUE
        else -> Mode.NEW
    }

    /**
     * Whether the box may send: words or something with them; not while a
     * send is on its way (busy), nor, to start or go on, while others use
     * the phone (LocalAgents.othersWork).
     */
    fun canSend(mode: Mode, text: CharSequence, x: Extra, busy: Boolean, others: Boolean): Boolean {
        val something = text.isNotBlank() || !x.empty
        return when (mode) {
            Mode.NONE -> false
            Mode.STEER -> something && !busy
            // An answer takes words only.
            Mode.DENY, Mode.DONE -> text.isNotBlank() && !busy
            Mode.NEW, Mode.CONTINUE -> something && !busy && !others
        }
    }

    /** Whether the box ends with the mic rather than Send: voice input is there and the box has nothing to send. */
    fun showsMic(mode: Mode, text: CharSequence, x: Extra, voice: Boolean): Boolean =
        voice && !mode.answers && text.isBlank() && x.empty

    /**
     * Whether the box shows Send. While the task runs Stop holds Send's
     * place, and Send comes beside it once the box holds something (pi's
     * composer); else Send shows where the mic does not.
     */
    fun showsSend(mode: Mode, text: CharSequence, x: Extra, voice: Boolean): Boolean = when {
        mode == Mode.STEER -> text.isNotBlank() || !x.empty
        mode.answers -> text.isNotBlank()
        else -> !showsMic(mode, text, x, voice)
    }

    /** What the screen does with the core's refusal of steer. */
    enum class Refusal {
        /** The task ended meanwhile: the message stays in the box, which now continues the task. */
        ENDED,

        /** No words: say so. */
        EMPTY,

        /** A picture the core does not take: say so; nothing was sent. */
        SHARED,

        /** Anything else: Couldn't send, with why. */
        FAILED,
    }

    /** The screen's answer to a refusal's code (control.go's Code constants). */
    fun refusal(code: String): Refusal = when (code) {
        "not_running" -> Refusal.ENDED
        "empty" -> Refusal.EMPTY
        "shared" -> Refusal.SHARED
        else -> Refusal.FAILED
    }

    /**
     * Text moved into a draft that may already hold some (a message for
     * the task that ended, to a new task's box): the draft's own words
     * come first, then the moved ones, a line apart.
     */
    fun joined(field: String, moved: String): String {
        val a = field.trim()
        val b = moved.trim()
        return when {
            a.isEmpty() -> b
            b.isEmpty() -> a
            else -> "$a\n$b"
        }
    }
}
