package app.automan.companion

import android.content.Context
import android.os.SystemClock
import android.view.MotionEvent
import android.widget.LinearLayout

/**
 * Keeps a finger off the buttons of a request's card that has just come up,
 * or has taken the place of another: that touch was meant for what was there
 * before. Desktop Automan (clickGuard in apps/desktop/ui/clickguard.go) and
 * the web console (GUARD in needs.js) wait as long.
 */
object TouchGuard {
    const val MS = 500L

    /** Whether a finger put down at now comes too soon after the card came up. Both are uptimes. */
    fun tooSoon(shownAt: Long, now: Long): Boolean = now - shownAt < MS
}

/**
 * Keeps words sent just as the message box turns to or from the answer of a
 * request in the box: they were meant for what it did before. As long as
 * TouchGuard, and as desktop's box (heldAfter in clickguard.go). Uptimes.
 */
class BoxHold {
    private var mode = Steering.Mode.NONE
    private var need = ""
    private var turnedAt = -TouchGuard.MS

    /** What the box does as of now: its mode, and the request it answers. */
    fun turned(mode: Steering.Mode, need: String, now: Long) {
        if (mode == this.mode && need == this.need) return
        if (mode.answers || this.mode.answers) turnedAt = now
        this.mode = mode
        this.need = need
    }

    fun holds(now: Long): Boolean = TouchGuard.tooSoon(turnedAt, now)
}

/**
 * A request's card, which drops a touch that begins too soon after cameUp
 * (TouchGuard). A screen reader's click is no touch, and answers at once.
 */
class GuardedLayout(context: Context) : LinearLayout(context) {
    private var shownAt = 0L

    fun cameUp() {
        shownAt = SystemClock.uptimeMillis()
    }

    override fun onInterceptTouchEvent(e: MotionEvent): Boolean =
        e.actionMasked == MotionEvent.ACTION_DOWN && TouchGuard.tooSoon(shownAt, e.eventTime)
}
