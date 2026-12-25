package app.automan.companion

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SteeringTest {

    private val picture = Steering.Picture("image/jpeg", byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte()))
    private val none = Steering.Extra()

    @Test
    fun oneBoxForANewTaskAMessageOrContinue() {
        fun m(running: Boolean, continuable: Boolean, ready: Boolean, setUp: Boolean, need: String = "") =
            Steering.mode(running, continuable, ready, setUp, need)
        // A running task takes messages, even while Automan is not ready.
        assertEquals(Steering.Mode.STEER, m(true, false, false, false))
        // While it waits for the person, the box answers: an approval, a handoff; other requests leave it for messages.
        assertEquals(Steering.Mode.DENY, m(true, false, true, true, "approval"))
        assertEquals(Steering.Mode.DONE, m(true, false, true, true, "handoff"))
        assertEquals(Steering.Mode.STEER, m(true, false, true, true, "unlock"))
        assertEquals(Steering.Mode.CONTINUE, m(false, true, true, true))
        assertEquals(Steering.Mode.NEW, m(false, false, true, true))
        // Going on or starting needs Automan ready and set up.
        assertEquals(Steering.Mode.NONE, m(false, true, false, true))
        assertEquals(Steering.Mode.NONE, m(false, false, true, false))
    }

    @Test
    fun theBoxTakesOnlyTheTasksOwnRequest() {
        fun ids(l: List<JSONObject>) = l.map { it.getString("id") }
        fun state(running: Boolean) = JSONObject(
            """{"agent":{"running":$running},"needs":[{"id":"stay","kind":"approval"},{"id":"pay","kind":"approval","own":true}]}""",
        )
        assertEquals("pay", Steering.boxNeed(state(true))?.optString("id"))
        assertEquals(listOf("stay"), ids(Steering.otherNeeds(state(true))))
        // No task runs: every request shows, and the box answers none.
        assertEquals(null, Steering.boxNeed(state(false)))
        assertEquals(listOf("stay", "pay"), ids(Steering.otherNeeds(state(false))))
        assertEquals(emptyList<String>(), ids(Steering.otherNeeds(null)))
    }

    @Test
    fun sendsWordsOrWhatGoesWithThemOneAtATime() {
        for (mode in listOf(Steering.Mode.NEW, Steering.Mode.STEER, Steering.Mode.CONTINUE)) {
            assertTrue(Steering.canSend(mode, "tap OK instead", none, busy = false, others = false))
            // Continue needs words too.
            assertFalse(Steering.canSend(mode, "  \n", none, busy = false, others = false))
            assertFalse(Steering.canSend(mode, "tap OK instead", none, busy = true, others = false))
            // Pictures or the screen without words: the default words go.
            assertTrue(Steering.canSend(mode, "", Steering.Extra(screen = true), busy = false, others = false))
            assertTrue(Steering.canSend(mode, " ", Steering.Extra(listOf(picture)), busy = false, others = false))
        }
        assertFalse(Steering.canSend(Steering.Mode.NONE, "tap OK", none, busy = false, others = false))
        // An answer goes with words only, also while others hold the phone.
        for (mode in listOf(Steering.Mode.DENY, Steering.Mode.DONE)) {
            assertTrue(Steering.canSend(mode, "use the other chat", none, busy = false, others = true))
            assertFalse(Steering.canSend(mode, " ", Steering.Extra(screen = true), busy = false, others = false))
            assertFalse(Steering.canSend(mode, "use the other chat", none, busy = true, others = false))
        }
    }

    @Test
    fun stopsInSendsPlaceWhileTheTaskRuns() {
        // Stop alone while the box is empty, Send beside it once it holds something.
        assertFalse(Steering.showsSend(Steering.Mode.STEER, " ", none, voice = false))
        assertTrue(Steering.showsSend(Steering.Mode.STEER, "", Steering.Extra(screen = true), voice = true))
        // Else Send shows unless the mic takes its place.
        assertTrue(Steering.showsSend(Steering.Mode.NEW, "", none, voice = false))
        assertFalse(Steering.showsSend(Steering.Mode.CONTINUE, "", none, voice = true))
        // An answer: Stop alone, Send once there are words; never the mic.
        assertFalse(Steering.showsSend(Steering.Mode.DENY, "", none, voice = false))
        assertTrue(Steering.showsSend(Steering.Mode.DONE, "done, it's sent", none, voice = true))
        assertFalse(Steering.showsMic(Steering.Mode.DENY, "", none, voice = true))
    }

    @Test
    fun waitsForOthersToStartOrGoOn() {
        // An agent on the phone or Automan on a computer holds it: no start, no Continue; a running task still takes messages.
        assertFalse(Steering.canSend(Steering.Mode.CONTINUE, "go on", none, busy = false, others = true))
        assertFalse(Steering.canSend(Steering.Mode.NEW, "open Clock", none, busy = false, others = true))
        assertTrue(Steering.canSend(Steering.Mode.STEER, "go back", none, busy = false, others = true))
    }

    @Test
    fun fillsTheWordsOfABareQuestion() {
        val screen = "Explain what the phone shows."
        val pictures = "Explain what the pictures show."
        assertEquals("Which is it?", Steering.words(" Which is it? ", Steering.Extra(listOf(picture), true), screen, pictures))
        // The screen comes first, as on desktop (apps/desktop/ui/drafts.go).
        assertEquals(screen, Steering.words("", Steering.Extra(listOf(picture), true), screen, pictures))
        assertEquals(pictures, Steering.words(" ", Steering.Extra(listOf(picture)), screen, pictures))
        assertEquals("", Steering.words("", none, screen, pictures))
    }

    @Test
    fun attachesTheScreenAndThePicturesAsStartDoes() {
        val req = Steering.attach(JSONObject().put("cmd", "steer").put("text", "Which is it?"), Steering.Extra(listOf(picture, picture), true))
        assertTrue(req.getBoolean("screen"))
        val images = req.getJSONArray("images")
        assertEquals(2, images.length())
        assertEquals("image/jpeg", images.getJSONObject(0).getString("mime"))
        // Standard base64, unwrapped, as Go's []byte takes it.
        assertEquals("/9j/", images.getJSONObject(1).getString("data"))

        // Nothing goes with it: neither field.
        val bare = Steering.attach(JSONObject().put("cmd", "continue"), none)
        assertFalse(bare.has("screen"))
        assertFalse(bare.has("images"))
    }

    @Test
    fun readsBothQueuesSteeringFirst() {
        val agent = JSONObject(
            """{"follow_up":[{"id":"m5","text":"Then sum up","ms":1764900000200}],
            "steering":[
            {"id":"m3","text":"Which of these is it?","ms":1764900000000,"images":2,"screen":true},
            {"id":"m4","text":"And quickly","ms":1764900000100},
            {"text":"no id"}]}""",
        )
        assertEquals(
            listOf(
                Steering.Message("m3", "Which of these is it?", 1764900000000, Steering.Tags(2, true)),
                Steering.Message("m4", "And quickly", 1764900000100),
                Steering.Message("m5", "Then sum up", 1764900000200, whenDone = true),
            ),
            Steering.queued(agent),
        )

        // A step of a message the model read; other steps never carry them.
        assertEquals(
            Steering.Tags(1, false),
            Steering.tags(JSONObject("""{"text":"You said: “And this one?”","status":"user","images":1}""")),
        )
        assertTrue(Steering.tags(JSONObject("""{"text":"Opened Settings","status":"settled"}""")).none)
    }

    @Test
    fun takesMessagesBackBeforeWhatTheBoxHolds() {
        val back = Steering.taken(
            JSONObject(
                """{"ok":true,"messages":[
                {"text":"Also check page two","images":[{"mime":"image/jpeg","data":"/9j/"},{"mime":"image/jpeg","data":"/9j/"}]},
                {"text":" ","screen":true}]}""",
            ),
        )
        val into = Steering.into(" and copy it ", Steering.Extra(listOf(picture, picture, picture)), back)
        assertEquals("Also check page two\n\nand copy it", into.text)
        // Four pictures at most: one of the two fits.
        assertEquals(1, into.added.size)
        assertEquals(1, into.dropped)
        assertTrue(into.screen)
        assertEquals("/9j/", java.util.Base64.getEncoder().encodeToString(into.added[0].data))
    }

    @Test
    fun answersTheCoresCodes() {
        assertEquals(Steering.Refusal.ENDED, Steering.refusal("not_running"))
        assertEquals(Steering.Refusal.EMPTY, Steering.refusal("empty"))
        assertEquals(Steering.Refusal.SHARED, Steering.refusal("shared"))
        for (code in listOf("", "no_device", "busy", "cannot_continue", "read", "something_new")) {
            assertEquals(code, Steering.Refusal.FAILED, Steering.refusal(code))
        }
    }

    @Test
    fun movesTextAfterWhatTheDraftHolds() {
        assertEquals("tap OK", Steering.joined("", " tap OK "))
        assertEquals("go back", Steering.joined("go back ", ""))
        assertEquals("go back\ntap OK", Steering.joined("go back", "tap OK"))
        assertEquals("", Steering.joined(" ", " "))
    }
}
