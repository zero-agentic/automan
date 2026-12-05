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
    fun sendsWordsOrWhatGoesWithThemOneAtATime() {
        assertTrue(Steering.canSend("tap OK instead", none, sending = false))
        assertFalse(Steering.canSend("", none, sending = false))
        assertFalse(Steering.canSend("  \n", none, sending = false))
        assertFalse(Steering.canSend("tap OK instead", none, sending = true))
        // Pictures or the screen without words: the default words go.
        assertTrue(Steering.canSend("", Steering.Extra(screen = true), sending = false))
        assertTrue(Steering.canSend(" ", Steering.Extra(listOf(picture)), sending = false))
        assertFalse(Steering.canSend("", Steering.Extra(screen = true), sending = true))
    }

    @Test
    fun continuesWithTextOrWaitingMessages() {
        assertTrue(Steering.canContinue("now set an alarm", none, pending = 0, sending = false, computer = false))
        // Empty text sends the messages the task did not read.
        assertTrue(Steering.canContinue("", none, pending = 2, sending = false, computer = false))
        assertTrue(Steering.canContinue("", Steering.Extra(listOf(picture)), pending = 0, sending = false, computer = false))
        assertFalse(Steering.canContinue(" ", none, pending = 0, sending = false, computer = false))
        assertFalse(Steering.canContinue("go on", none, pending = 1, sending = true, computer = false))
        // Automan on a computer holds the phone.
        assertFalse(Steering.canContinue("go on", none, pending = 1, sending = false, computer = true))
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
    fun movesTextAfterWhatTheFieldHolds() {
        assertEquals("tap OK", Steering.joined("", " tap OK "))
        assertEquals("go back", Steering.joined("go back ", ""))
        assertEquals("go back tap OK", Steering.joined("go back", "tap OK"))
        assertEquals("", Steering.joined(" ", " "))
    }
}
