package app.automan.companion

import org.junit.Assert.assertEquals
import org.junit.Test

class FrontTest {

    @Test
    fun onlyTheTaskScreenTakesTheCardsPlace() {
        assertEquals(Front.OTHER, Front.of(own = false, title = "Automan", appName = "Automan"))
        assertEquals(Front.TASKS, Front.of(own = true, title = "Automan", appName = "Automan"))
        assertEquals(Front.OWN, Front.of(own = true, title = "Settings", appName = "Automan"))
        // Unknown: as the task screen, so that no request shows twice.
        assertEquals(Front.TASKS, Front.of(own = true, title = null, appName = "Automan"))
    }
}
