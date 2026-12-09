package app.automan.companion

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout

/**
 * The sheet the message box's model chip opens (Composer): the models of
 * any service whose key is saved (or that needs none), as desktop
 * Automan's model menu offers them (apps/desktop/ui/composermenus.go), and at its end
 * what the box used to say beside the model: the context the task fills,
 * a task's limit and today's use. A pick closes it; the screen makes it
 * the next task's or the task's.
 */
class ModelSheet(
    private val activity: Activity,
    private val look: Look,
    private val settings: TaskSettings,
    private val secrets: Secrets,
) {

    /** A model the sheet offers: its service's ID, its ID, and how the person reads it. */
    data class Offer(val service: String, val model: String, val label: String)

    /** A line at the sheet's end: what it says and, when it has one, its number. */
    data class Line(val title: String, val value: String = "")

    /** Opens the sheet with service's model chosen, and lines at its end; onClose runs once it closed. */
    fun open(service: String, model: String, lines: List<Line>, onClose: () -> Unit, onModel: (Offer) -> Unit) {
        val res = activity.resources
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(16), look.dp(10), look.dp(16), look.dp(20))
        }
        col.addView(
            View(activity).apply { background = look.rounded(look.line, 2) },
            LinearLayout.LayoutParams(look.dp(36), look.dp(4)).apply { gravity = Gravity.CENTER_HORIZONTAL },
        )
        for ((svc, offers) in offers(ModelServices.all(activity), ::usable, settings::model, service, model)) {
            col.addView(look.section(settings.serviceLabel(res, svc)), look.matchWrap())
            val g = look.group()
            for (o in offers) look.addRow(g, pick(o.label, o.service == service && o.model == model) { onModel(o) })
            col.addView(g, look.matchWrap())
        }
        if (lines.isNotEmpty()) {
            val g = look.group()
            for (l in lines) look.addRow(g, line(l))
            col.addView(g, look.below(20))
        }
        look.sheet(col, onClose)
    }

    // A line of the numbers: small, its number at its end.
    private fun line(l: Line): View = LinearLayout(activity).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        setPadding(look.dp(16), look.dp(10), look.dp(16), look.dp(10))
        addView(look.text(l.title, Look.SMALL, look.ink2), LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        if (l.value.isNotEmpty()) {
            addView(
                look.text(l.value, Look.SMALL, look.ink2).apply { fontFeatureSettings = "tnum" },
                LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT)
                    .apply { marginStart = look.dp(12) },
            )
        }
    }

    // A row of the sheet, ticked when chosen; a pick closes the sheet.
    private fun pick(title: String, chosen: Boolean, onPick: () -> Unit): View {
        val r = look.row(title, if (chosen) "✓" else "") {
            look.dismissDialog()
            if (!chosen) onPick()
        }
        r.value.setTextColor(look.accent)
        if (chosen) r.title.setTextColor(look.accent)
        return r.view
    }

    // A service a task may switch to: one whose key is saved; a server the
    // person runs once Settings names its model; an API at an address of
    // the person's once Settings has the address.
    private fun usable(s: ModelServices.Service): Boolean {
        val key = s.keyOptional || secrets.has(s.keyName)
        return when {
            s.custom -> key && settings.baseUrl(s.id).isNotEmpty()
            s.local -> settings.modelSet(s.id).isNotEmpty()
            else -> key
        }
    }

    companion object {
        /**
         * The models the sheet offers, by service in Settings' order: those
         * a usable service suggests and the one Settings chose there
         * (model), and the task's own (service, current) even when its
         * service is no longer usable.
         */
        fun offers(
            services: List<ModelServices.Service>,
            usable: (ModelServices.Service) -> Boolean,
            model: (String) -> String,
            service: String,
            current: String,
        ): List<Pair<ModelServices.Service, List<Offer>>> = services.mapNotNull { s ->
            val ids = LinkedHashSet<String>()
            if (usable(s)) {
                s.models.forEach { ids += it.id }
                model(s.id).takeIf { it.isNotEmpty() }?.let { ids += it }
            }
            if (s.id == service && current.isNotEmpty()) ids += current
            if (ids.isEmpty()) null else s to ids.map { Offer(s.id, it, s.modelLabel(it)) }
        }
    }
}
