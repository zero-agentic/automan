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
        val m = Steering::mode
        // A running task takes messages, even while Automan is not ready.
        assertEquals(Steering.Mode.STEER, m(true, false, false, false))
        assertEquals(Steering.Mode.CONTINUE, m(false, true, true, true))
        assertEquals(Steering.Mode.NEW, m(false, false, true, true))
        // Going on or starting needs Automan ready and set up.
        assertEquals(Steering.Mode.NONE, m(false, true, false, true))
        assertEquals(Steering.Mode.NONE, m(false, false, true, false))
    }

    @Test
    fun sendsWordsOrWhatGoesWithThemOneAtATime() {
        for (mode in listOf(Steering.Mode.NEW, Steering.Mode.STEER, Steering.Mode.CONTINUE)) {
            assertTrue(Steering.canSend(mode, "tap OK instead", none, 0, busy = false, computer = false))
            assertFalse(Steering.canSend(mode, "  \n", none, 0, busy = false, computer = false))
            assertFalse(Steering.canSend(mode, "tap OK instead", none, 0, busy = true, computer = false))
            // Pictures or the screen without words: the default words go.
            assertTrue(Steering.canSend(mode, "", Steering.Extra(screen = true), 0, busy = false, computer = false))
            assertTrue(Steering.canSend(mode, " ", Steering.Extra(listOf(picture)), 0, busy = false, computer = false))
        }
        assertFalse(Steering.canSend(Steering.Mode.NONE, "tap OK", none, 0, busy = false, computer = false))
    }

    @Test
    fun continuesWithWaitingMessagesAloneAndWaitsForTheComputer() {
        assertTrue(Steering.canSend(Steering.Mode.CONTINUE, "", none, 2, busy = false, computer = false))
        assertFalse(Steering.canSend(Steering.Mode.STEER, "", none, 2, busy = false, computer = false))
        // Automan on a computer holds the phone: no start, no Continue; a running task still takes messages.
        assertFalse(Steering.canSend(Steering.Mode.CONTINUE, "go on", none, 1, busy = false, computer = true))
        assertFalse(Steering.canSend(Steering.Mode.NEW, "open Clock", none, 0, busy = false, computer = true))
        assertTrue(Steering.canSend(Steering.Mode.STEER, "go back", none, 0, busy = false, computer = true))
    }

    @Test
    fun endsWithTheMicOnlyWhenThereIsNothingToSend() {
        assertTrue(Steering.showsMic(Steering.Mode.NEW, " ", none, 0, voice = true))
        assertFalse(Steering.showsMic(Steering.Mode.NEW, " ", none, 0, voice = false))
        assertFalse(Steering.showsMic(Steering.Mode.STEER, "go", none, 0, voice = true))
        assertFalse(Steering.showsMic(Steering.Mode.STEER, "", Steering.Extra(screen = true), 0, voice = true))
        // Continue with messages waiting can send as it is.
        assertFalse(Steering.showsMic(Steering.Mode.CONTINUE, "", none, 1, voice = true))
        assertTrue(Steering.showsMic(Steering.Mode.STEER, "", none, 1, voice = true))
    }

    @Test
    fun fillsTheWordsOfABareQuestion() {
        val screen = "Explain what the phone shows."
        val pictures = "Explain what the pictures show."
        assertEquals("Which is it?", Steering.words(" Which is it? ", Steering.Extra(listOf(picture), true), screen, pictures))
        // The screen comes first, as on desktop (ui/drafts.go).
        assertEquals(screen, Steering.words("", Steering.Extra(listOf(picture), true), screen, pictures))
        assertEquals(pictures, Steering.words(" ", Steering.Extra(listOf(picture)), screen, pictures))
        // Continue with nothing sends the messages that wait.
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
    fun readsWhatWentWithEachMessage() {
        val agent = JSONObject(
            """{"pending":[
            {"id":"m3","text":"Which of these is it?","ms":1764900000000,"images":2,"screen":true},
            {"id":"m4","text":"And quickly","ms":1764900000100},
            {"text":"no id"}]}""",
        )
        assertEquals(
            listOf(
                Steering.Message("m3", "Which of these is it?", 1764900000000, Steering.Tags(2, true)),
                Steering.Message("m4", "And quickly", 1764900000100),
            ),
            Steering.pending(agent),
        )
        assertTrue(Steering.pending(agent)[1].tags.none)

        // A step of a message the model read; other steps never carry them.
        assertEquals(
            Steering.Tags(1, false),
            Steering.tags(JSONObject("""{"text":"You said: “And this one?”","status":"user","images":1}""")),
        )
        assertTrue(Steering.tags(JSONObject("""{"text":"Opened Settings","status":"settled"}""")).none)
    }

    @Test
    fun answersTheCoresCodes() {
        assertEquals(Steering.Refusal.READ, Steering.refusal("read"))
        assertEquals(Steering.Refusal.GONE, Steering.refusal("no_message"))
        assertEquals(Steering.Refusal.ENDED, Steering.refusal("not_running"))
        assertEquals(Steering.Refusal.EMPTY, Steering.refusal("empty"))
        assertEquals(Steering.Refusal.SHARED, Steering.refusal("shared"))
        for (code in listOf("", "no_device", "busy", "cannot_continue", "something_new")) {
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
