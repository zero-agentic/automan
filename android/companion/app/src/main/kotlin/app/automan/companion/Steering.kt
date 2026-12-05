package app.automan.companion

import org.json.JSONArray
import org.json.JSONObject
import java.util.Base64

/**
 * The person's messages to Automan's own agent (internal/standalone,
 * control.go): steer sends one to the running task, which the model reads
 * at its next step; until then it waits in the state's agent.pending and
 * can be edited or withdrawn. Once a task ended and agent.continuable says
 * so, continue goes on with it, sending a new message and those left
 * unread. Every message, a new task's too, may carry pictures and ask
 * about the screen (standalone-phone.md, "Pictures and the screen on every
 * message"). The task screen (TaskActivity) shows both.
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

    /** The tags of a waiting message (AgentState.Pending), or of the step of one the model read. */
    fun tags(o: JSONObject?): Tags = Tags(maxOf(0, o?.optInt("images") ?: 0), o?.optBoolean("screen") == true)

    /** A message the model has not read yet (standalone.Message). */
    data class Message(val id: String, val text: String, val ms: Long, val tags: Tags = Tags(0, false))

    /** The messages waiting in an agent's state (AgentState.Pending), oldest first. */
    fun pending(agent: JSONObject?): List<Message> {
        val a = agent?.optJSONArray("pending") ?: return emptyList()
        val out = ArrayList<Message>(a.length())
        for (i in 0 until a.length()) {
            val m = a.optJSONObject(i) ?: continue
            val id = m.optString("id")
            if (id.isEmpty()) continue
            out += Message(id, m.optString("text"), m.optLong("ms"), tags(m))
        }
        return out
    }

    /**
     * The words a message goes with: those typed, or without any what it
     * asks of the screen (screen) or of the pictures (pictures), as
     * desktop Automan's draft words it (ui/drafts.go).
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

    /** What the task screen's message box is for (Composer). */
    enum class Mode {
        /** No box: Automan is not ready or not set up, and no task runs. */
        NONE,

        /** Starts a task. */
        NEW,

        /** A message the running task reads at its next step (steer). */
        STEER,

        /** Goes on with the task that ended (continue). */
        CONTINUE,
    }

    /**
     * The box's mode: a running task takes messages whatever else holds;
     * else Automan must be ready and set up, to go on with a task that
     * ended and can (continuable) or to start one.
     */
    fun mode(running: Boolean, continuable: Boolean, ready: Boolean, setUp: Boolean): Mode = when {
        running -> Mode.STEER
        !ready || !setUp -> Mode.NONE
        continuable -> Mode.CONTINUE
        else -> Mode.NEW
    }

    /**
     * Whether the box may send: words or something with them, or for
     * Continue the messages waiting alone; not while a send is on its way
     * (busy), nor, to start or go on, while Automan on a computer uses the
     * phone.
     */
    fun canSend(mode: Mode, text: CharSequence, x: Extra, pending: Int, busy: Boolean, computer: Boolean): Boolean {
        val something = text.isNotBlank() || !x.empty || mode == Mode.CONTINUE && pending > 0
        return when (mode) {
            Mode.NONE -> false
            Mode.STEER -> something && !busy
            Mode.NEW, Mode.CONTINUE -> something && !busy && !computer
        }
    }

    /** Whether the box ends with the mic rather than Send: voice input is there and the box has nothing to send. */
    fun showsMic(mode: Mode, text: CharSequence, x: Extra, pending: Int, voice: Boolean): Boolean =
        voice && text.isBlank() && x.empty && !(mode == Mode.CONTINUE && pending > 0)

    /** What the screen does with the core's refusal of steer or withdraw. */
    enum class Refusal {
        /** The model read the message already: say so. */
        READ,

        /** The message was withdrawn already: nothing to say. */
        GONE,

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
        "read" -> Refusal.READ
        "no_message" -> Refusal.GONE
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
