package app.automan.companion

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TouchGuardTest {

    @Test
    fun aCardTakesNoTouchForHalfASecond() {
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 10_000))
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 10_499))
        assertFalse(TouchGuard.tooSoon(shownAt = 10_000, now = 10_500))
    }

    @Test
    fun theBoxHoldsItsWordsAsItTurnsToAnAnswer() {
        val hold = BoxHold()
        hold.turned(Steering.Mode.STEER, "", now = 100)
        assertFalse(hold.holds(100))
        hold.turned(Steering.Mode.DENY, "a", now = 10_000)
        assertTrue(hold.holds(10_499))
        hold.turned(Steering.Mode.DENY, "a", now = 10_400) // drawn again
        assertFalse(hold.holds(10_500))
        hold.turned(Steering.Mode.DENY, "b", now = 20_000) // another request takes its place
        assertTrue(hold.holds(20_100))
        hold.turned(Steering.Mode.STEER, "", now = 30_000) // it ran out: words for a denial are no message
        assertTrue(hold.holds(30_100))
        assertFalse(hold.holds(30_500))
    }

    @Test
    fun aFingerDownBeforeTheCardIsTooSoon() {
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 9_900))
    }
}
