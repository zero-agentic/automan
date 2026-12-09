package app.automan.companion

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.InsetDrawable
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView

/**
 * What goes with a message of the task screen besides its words, as
 * desktop Automan's draft holds it (apps/desktop/ui/drafts.go): pictures from Android's
 * photo picker, Pictures.MAX at most, and the question about the current
 * screen. strip shows them in the message box, the pictures as
 * thumbnails and the screen as a chip, each with its remove button;
 * open shows the sheet that adds them. The picker answers the activity
 * with request, which hands the answer to picked. onChange runs after each
 * change, onError with what could not be added.
 */
class Attachments(
    private val activity: Activity,
    private val look: Look,
    private val request: Int,
    private val onChange: () -> Unit,
    private val onError: (String) -> Unit,
) {

    /** What a draft holds, and what a screen made anew takes over (Composer). */
    class Saved(val pictures: List<Pictures.Read> = emptyList(), val screen: Boolean = false) {
        val empty: Boolean get() = pictures.isEmpty() && !screen

        /** This and what other holds after it, as many pictures as fit. */
        fun and(other: Saved): Saved = Saved((pictures + other.pictures).take(Pictures.MAX), screen || other.screen)
    }

    private val pictures = ArrayList<Pictures.Read>()
    private var screen = false

    /** Whether pictures the picker returned are still being read. */
    var reading = false
        private set

    val extra: Steering.Extra get() = Steering.Extra(pictures.map { it.picture }, screen)

    private val row = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
    }

    val strip: HorizontalScrollView = HorizontalScrollView(activity).apply {
        isHorizontalScrollBarEnabled = false
        clipToPadding = false
        addView(row)
        shown(false)
    }

    fun saved(): Saved = Saved(pictures.toList(), screen)

    fun restore(s: Saved) {
        pictures.clear()
        pictures += s.pictures.take(Pictures.MAX)
        screen = s.screen
        changed()
    }

    fun clear() {
        if (pictures.isEmpty() && !screen) return
        pictures.clear()
        screen = false
        changed()
    }

    /** The sheet: pictures, while there is room for one, and the screen, which a second tap takes off again. */
    fun open() {
        val res = activity.resources
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(16), look.dp(10), look.dp(16), look.dp(20))
        }
        col.addView(
            View(activity).apply { background = look.rounded(look.line, 2) },
            LinearLayout.LayoutParams(look.dp(36), look.dp(4)).apply { gravity = Gravity.CENTER_HORIZONTAL },
        )
        col.addView(look.section(res.getString(R.string.phone_attach)), look.matchWrap())
        val g = look.group()
        val full = pictures.size >= Pictures.MAX
        val pics = look.row(res.getString(R.string.phone_pictures), desc = res.getString(R.string.phone_pictures_up_to, Pictures.MAX)) {
            look.dismissDialog()
            if (!full) pick()
        }
        withIcon(pics.title, R.drawable.ic_picture)
        pics.desc.setPaddingRelative(look.dp(32), pics.desc.paddingTop, 0, 0)
        look.enable(pics.view, !full)
        look.addRow(g, pics.view)
        val scr = look.row(res.getString(R.string.phone_screen_current), if (screen) "✓" else "") {
            look.dismissDialog()
            screen = !screen
            changed()
        }
        withIcon(scr.title, R.drawable.ic_phone)
        scr.value.setTextColor(look.accent)
        look.addRow(g, scr.view)
        col.addView(g, look.matchWrap())
        look.sheet(col)
    }

    private fun withIcon(t: TextView, icon: Int) {
        t.setCompoundDrawablesRelative(look.icon(icon, look.ink2, 20), null, null, null)
        t.compoundDrawablePadding = look.dp(12)
    }

    private fun pick() {
        try {
            @Suppress("DEPRECATION")
            activity.startActivityForResult(Pictures.pick(Pictures.MAX - pictures.size), request)
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "no picture picker", e)
        }
    }

    /** Adds the pictures the picker returned (data), read off the main thread. */
    fun picked(data: Intent?) {
        val uris = Pictures.picked(data)
        if (uris.isEmpty()) return
        val room = Pictures.MAX - pictures.size
        val res = activity.resources
        if (uris.size > room) onError(res.getQuantityString(R.plurals.phone_pictures_max, Pictures.MAX, Pictures.MAX))
        if (room <= 0) return
        val app: Context = activity.applicationContext
        val thumb = look.dp(THUMB)
        readOff(uris.take(room)) { Pictures.read(app, it, thumb) }
    }

    /** Adds what messages given back carried (Steering.into): their pictures, thumbnails made off the main thread, and the screen. */
    fun back(added: List<Steering.Picture>, asksScreen: Boolean) {
        screen = screen || asksScreen
        if (added.isEmpty()) {
            changed()
            return
        }
        val thumb = look.dp(THUMB)
        readOff(added) { Pictures.back(it, thumb) }
    }

    // Reads pictures off the main thread and adds those that fit.
    private fun <T> readOff(items: List<T>, read: (T) -> Pictures.Read) {
        reading = true
        changed()
        val res = activity.resources
        CoreClient.background {
            var failed = false
            val got = items.mapNotNull {
                try {
                    read(it)
                } catch (e: Exception) {
                    Log.w(TAG, "could not read a picture", e)
                    failed = true
                    null
                }
            }
            activity.runOnUiThread {
                if (activity.isDestroyed) return@runOnUiThread
                reading = false
                pictures += got.take(Pictures.MAX - pictures.size)
                if (failed) onError(res.getString(R.string.phone_ask_picture_failed))
                changed()
            }
        }
    }

    private fun changed() {
        row.removeAllViews()
        val res = activity.resources
        pictures.forEachIndexed { i, p ->
            val name = res.getString(R.string.phone_picture, i + 1)
            row.addView(thumbnail(p, name, res.getString(R.string.phone_remove, name)) {
                pictures.remove(p)
                changed()
            })
        }
        if (screen) row.addView(screenChip())
        strip.shown(pictures.isNotEmpty() || screen)
        onChange()
    }

    // A picture: its thumbnail, with the remove button over its corner
    // (desktop: thumbnail). The button's touch area is larger than its
    // circle, which sits 5 dp past the picture's corner.
    private fun thumbnail(p: Pictures.Read, name: String, remove: String, onRemove: () -> Unit): View {
        val side = look.dp(THUMB)
        val frame = FrameLayout(activity)
        frame.addView(
            ImageView(activity).apply {
                setImageBitmap(p.thumb)
                scaleType = ImageView.ScaleType.CENTER_CROP
                clipToOutline = true
                background = look.rounded(look.bg3, 8)
                foreground = GradientDrawable().apply {
                    cornerRadius = look.dp(8).toFloat()
                    setStroke(look.dp(1), look.line)
                }
                contentDescription = name
            },
            FrameLayout.LayoutParams(side, side, Gravity.BOTTOM or Gravity.START).apply {
                topMargin = look.dp(OVER)
                marginEnd = look.dp(OVER)
            },
        )
        frame.addView(
            ImageView(activity).apply {
                val circle = GradientDrawable().apply {
                    shape = GradientDrawable.OVAL
                    setColor(look.ink)
                    setStroke((1.5f * activity.resources.displayMetrics.density).toInt(), look.card)
                }
                background = InsetDrawable(circle, look.dp(X_PAD))
                setImageDrawable(look.icon(R.drawable.ic_close, look.card, 10))
                scaleType = ImageView.ScaleType.FIT_CENTER
                val pad = look.dp(X_PAD + (X_SIDE - 10) / 2)
                setPadding(pad, pad, pad, pad)
                contentDescription = remove
                setOnClickListener { onRemove() }
            },
            FrameLayout.LayoutParams(look.dp(X_SIDE + 2 * X_PAD), look.dp(X_SIDE + 2 * X_PAD), Gravity.TOP or Gravity.END),
        )
        frame.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            .apply { marginEnd = look.dp(6 - OVER) }
        return frame
    }

    // The screen: a chip with its remove button (desktop: draftChip).
    private fun screenChip(): View {
        val res = activity.resources
        val name = res.getString(R.string.phone_screen_current)
        val chip = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = look.rounded(look.boxFill, 6)
            setPadding(look.dp(8), 0, look.dp(2), 0)
        }
        chip.addView(look.text(name, 12f, look.ink2).apply {
            setCompoundDrawablesRelative(look.icon(R.drawable.ic_phone, look.ink2, 12), null, null, null)
            compoundDrawablePadding = look.dp(4)
            maxLines = 1
        })
        chip.addView(
            ImageView(activity).apply {
                setImageDrawable(look.icon(R.drawable.ic_close, look.ink3, 12))
                scaleType = ImageView.ScaleType.FIT_CENTER
                setPadding(look.dp(3), look.dp(3), look.dp(3), look.dp(3))
                contentDescription = res.getString(R.string.phone_remove, name)
                setOnClickListener {
                    screen = false
                    changed()
                }
            },
            LinearLayout.LayoutParams(look.dp(18), look.dp(18)).apply { marginStart = look.dp(4) },
        )
        // Level with a thumbnail's picture, below its remove button.
        return FrameLayout(activity).apply {
            setPadding(0, look.dp(OVER), 0, 0)
            addView(chip, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(24)).apply {
                topMargin = look.dp((THUMB - 24) / 2)
            })
        }
    }

    companion object {
        private const val TAG = "AutomanAttach"
        private const val THUMB = 44 // a thumbnail's side, in dp
        private const val X_SIDE = 16 // its remove button's circle
        private const val X_PAD = 4 // around the circle, to touch
        private const val OVER = 5 + X_PAD // how far the button reaches past the picture
    }
}

/**
 * What went with a message, as tags (desktop: messageChips): how many
 * pictures, and that it asks about the screen; null when nothing did.
 */
fun messageTags(context: Context, look: Look, t: Steering.Tags): View? {
    if (t.none) return null
    val res = context.resources
    val row = LinearLayout(context).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
    }
    fun tag(icon: Int, label: String) = look.text(label, Look.SMALL, look.accent, 500).apply {
        setCompoundDrawablesRelative(look.icon(icon, look.accent, 14), null, null, null)
        compoundDrawablePadding = look.dp(4)
        background = look.rounded(look.accentTint, 6)
        setPadding(look.dp(6), look.dp(2), look.dp(8), look.dp(2))
        maxLines = 1
    }
    val tags = buildList {
        if (t.images > 0) add(tag(R.drawable.ic_picture, res.getQuantityString(R.plurals.phone_pictures_count, t.images, t.images)))
        if (t.screen) add(tag(R.drawable.ic_eye, res.getString(R.string.phone_about_screen)))
    }
    tags.forEachIndexed { i, v ->
        row.addView(
            v,
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                .apply { if (i > 0) marginStart = look.dp(6) },
        )
    }
    return row
}
