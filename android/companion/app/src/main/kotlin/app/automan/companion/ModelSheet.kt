package app.automan.companion

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import org.json.JSONObject

/**
 * The sheet the task's model chip opens (ModelBar): how much the model
 * thinks, among the levels the task's model offers, and the model, from
 * any service whose key is saved (or that needs none), as desktop
 * Automan's reasoning and model menus offer them (ui/composerreason.go,
 * ui/composermenus.go). A pick closes it; the screen sends it.
 */
class ModelSheet(
    private val activity: Activity,
    private val look: Look,
    private val settings: TaskSettings,
    private val secrets: Secrets,
) {

    /** A model the sheet offers: its service's ID, its ID, and how the person reads it. */
    data class Offer(val service: String, val model: String, val label: String)

    fun open(agent: JSONObject, onLevel: (String) -> Unit, onModel: (Offer) -> Unit) {
        val res = activity.resources
        val m = AgentState.model(agent)
        val col = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(look.dp(16), look.dp(10), look.dp(16), look.dp(20))
        }
        col.addView(
            View(activity).apply { background = look.rounded(look.line, 2) },
            LinearLayout.LayoutParams(look.dp(36), look.dp(4)).apply { gravity = Gravity.CENTER_HORIZONTAL },
        )
        val choices = Thinking.choices(m.levels)
        if (choices.isNotEmpty()) {
            col.addView(look.section(res.getString(R.string.phone_reasoning)), look.matchWrap())
            val g = look.group()
            for (l in choices) {
                look.addRow(g, pick(Thinking.name(res, l), l == m.used) { onLevel(l) })
            }
            col.addView(g, look.matchWrap())
        }
        for ((svc, offers) in offers(ModelServices.all(activity), ::usable, settings::model, m.service, m.model)) {
            col.addView(look.section(settings.serviceLabel(res, svc)), look.matchWrap())
            val g = look.group()
            for (o in offers) look.addRow(g, pick(o.label, o.service == m.service && o.model == m.model) { onModel(o) })
            col.addView(g, look.matchWrap())
        }
        look.sheet(col)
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
