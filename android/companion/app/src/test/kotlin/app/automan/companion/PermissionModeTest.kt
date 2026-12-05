package app.automan.companion

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test

class PermissionModeTest {

    @Test
    fun readsTheDefaultOfTheState() {
        assertEquals("full", PermissionMode.default(JSONObject("""{"device":{"ready":true},"mode":"full","needs":[]}""")))
        assertEquals("", PermissionMode.default(JSONObject("""{"device":{"ready":true},"needs":[]}""")))
        assertEquals("", PermissionMode.default(null))
        assertEquals(3, PermissionMode.askRules(JSONObject("""{"device":{"ready":true},"mode":"rules","ask_rules":3,"needs":[]}""")))
        assertEquals(0, PermissionMode.askRules(JSONObject("""{"device":{"ready":true},"mode":"rules","ask_rules":0,"needs":[]}""")))
    }

    @Test
    fun readsTheTasksModeAndWhetherItWasChosen() {
        assertEquals(
            PermissionMode.Choice("read_only", true),
            PermissionMode.of(JSONObject("""{"task":"t","running":true,"mode":"read_only","mode_set":true}"""), "auto"),
        )
        assertEquals(
            PermissionMode.Choice("rules", false),
            PermissionMode.of(JSONObject("""{"task":"t","running":true,"mode":"rules","mode_set":false}"""), "rules"),
        )
        // A past task's record without a mode follows the default.
        assertEquals(PermissionMode.Choice("auto", false), PermissionMode.of(JSONObject("""{"task":"t","running":false}"""), "auto"))
    }
}
