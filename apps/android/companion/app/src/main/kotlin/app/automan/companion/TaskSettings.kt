package app.automan.companion

import android.content.Context
import android.content.res.Resources
import org.json.JSONObject

/**
 * How Automan on the phone runs a task: the model's service, model and
 * address, each kept per service, and a task's limits. The keys are in
 * Secrets. Desktop Automan's Settings › Ask Automan has the same choices
 * (apps/desktop/ui/ask.go), and the core fills in the same defaults (harness.Normalize).
 */
class TaskSettings(private val context: Context) {

    private val prefs = context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    /** The service's ID (ModelServices). */
    var service: String
        get() = serviceIn(prefs.getString("service", null)) { ModelServices.byId(context, it) != null }
        set(v) = prefs.edit().putString("service", v).apply()

    /** The service of id, or the one chosen. */
    fun svc(id: String = service): ModelServices.Service =
        ModelServices.byId(context, id) ?: ModelServices.byId(context, ANTHROPIC)!!

    fun svcOrNull(id: String): ModelServices.Service? = ModelServices.byId(context, id)

    /** A service as Settings lists it: "Qwen (China)"; the custom entries by their API. */
    fun serviceLabel(res: Resources, s: ModelServices.Service = svc()): String = when {
        s.id == ModelServices.CUSTOM_ANTHROPIC -> res.getString(R.string.phone_service_anthropic)
        s.id == ModelServices.CUSTOM_OPENAI -> res.getString(R.string.phone_service_openai)
        s.region == ModelServices.REGION_CHINA -> res.getString(R.string.phone_service_region, s.name, res.getString(R.string.phone_region_china))
        s.region == ModelServices.REGION_GLOBAL -> res.getString(R.string.phone_service_region, s.name, res.getString(R.string.phone_region_global))
        else -> s.name
    }

    /** The name the service's key is saved under in Secrets (llm.KeyName). */
    fun keyName(id: String = service): String = svc(id).keyName

    /** Whether the service may run with no key: a server the person runs. */
    fun keyOptional(id: String = service): Boolean = svc(id).keyOptional

    /** The model the person set for a service, or "". */
    fun modelSet(id: String = service): String = prefs.getString("svc_model_$id", null).orEmpty()

    /** The model a task uses: the one set, else the service's default; "" when it has none. */
    fun model(id: String = service): String = modelSet(id).ifEmpty { svc(id).defaultModel }

    fun setModel(id: String, v: String) {
        prefs.edit().putString("svc_model_$id", v.trim()).apply()
    }

    /** The address the person set for a service, or "" for the service's own. */
    fun baseUrl(id: String = service): String = prefs.getString("svc_url_$id", null).orEmpty()

    /** The address a task uses: the one set, else the service's own; "" for Anthropic's own API. */
    fun address(id: String = service): String = baseUrl(id).ifEmpty { svc(id).baseUrl }

    /** Sets the address; the service's own is kept as "", to follow it. */
    fun setBaseUrl(id: String, v: String) {
        val u = cleanUrl(v)
        prefs.edit().putString("svc_url_$id", if (u == svc(id).baseUrl) "" else u).apply()
    }

    /** Whether Settings offers models to choose from rather than a name to type. */
    fun modelList(id: String = service): Boolean = svc(id).models.isNotEmpty()

    var maxSteps: Int
        get() = prefs.getInt("max_steps", DEFAULT_STEPS).takeIf { it > 0 } ?: DEFAULT_STEPS
        set(v) = prefs.edit().putInt("max_steps", v).apply()

    var maxMinutes: Int
        get() = prefs.getInt("max_minutes", DEFAULT_MINUTES).takeIf { it > 0 } ?: DEFAULT_MINUTES
        set(v) = prefs.edit().putInt("max_minutes", v).apply()

    var maxCost: Double
        get() = prefs.getFloat("max_cost", DEFAULT_COST.toFloat()).toDouble().takeIf { it > 0 } ?: DEFAULT_COST
        set(v) = prefs.edit().putFloat("max_cost", v.toFloat()).apply()

    /** How much the model thinks, as the person chose it (Thinking); each model takes the nearest level it offers. */
    var thinking: String
        get() = prefs.getString("thinking", null)?.takeIf { it in Thinking.LEVELS } ?: Thinking.DEFAULT
        set(v) = prefs.edit().putString("thinking", v).apply()

    /** The thinking levels of the service's model; none when it does not reason, or Automan does not know the model. */
    fun levels(id: String = service): List<String> = svc(id).levels(model(id))

    /** Whether tasks read the person's notes and may suggest new ones (MemoryActivity); off leaves the notes as they are. */
    var useMemory: Boolean
        get() = prefs.getBoolean("use_memory", true)
        set(v) = prefs.edit().putBoolean("use_memory", v).apply()

    /** Whether Automan knows the model's prices, and so counts the cost limit in dollars (harness.Config.Priced). */
    fun priced(id: String = service): Boolean = svc(id).priced(model(id))

    /** The cost limit in tokens, for a model whose prices Automan does not know (harness.Config.TokenLimit). */
    val tokenLimit: Long get() = (maxCost * 1_000_000).toLong()

    /** Whether the person put off the task screen's card about battery limits (Battery); Settings still has them. */
    var batteryPutOff: Boolean
        get() = prefs.getBoolean("battery_put_off", false)
        set(v) = prefs.edit().putBoolean("battery_put_off", v).apply()

    /** The model as the person reads it: its name on the service, or its ID. */
    fun modelLabel(id: String = service): String = svc(id).modelLabel(model(id))

    /** The core's start command for a task on a service, with its key ("" for none) and its permission mode ("" follows the default). */
    fun startRequest(task: String, key: String, id: String = service, mode: String = ""): JSONObject =
        modelRequest("start", key, id).put("task", task).put("mode", mode)

    /** The core's check command for the model of a service, with its key ("" for none). */
    fun checkRequest(key: String, id: String = service): JSONObject = modelRequest("check", key, id)

    /**
     * A command of the core that runs a task with the model's settings and
     * key (StartRequest): start, check, and the schedules' schedule_due and
     * schedule_run, whose task is the schedule's.
     */
    fun modelRequest(cmd: String, key: String, id: String = service): JSONObject = CoreClient.cmd(
        cmd,
        "service" to id,
        "key" to key,
        "model" to model(id),
        "base_url" to baseUrl(id),
        "max_steps" to maxSteps,
        "max_minutes" to maxMinutes,
        "max_cost" to maxCost,
        "no_memory" to !useMemory,
        "thinking" to thinking,
    )

    companion object {
        const val ANTHROPIC = "anthropic"
        const val OPENAI = "openai"
        const val DEFAULT_MODEL = "claude-opus-5-5"
        private const val PREFS = "task"
        private const val DEFAULT_STEPS = 100
        private const val DEFAULT_MINUTES = 20
        private const val DEFAULT_COST = 2.0

        /** The limits Settings offers (apps/desktop/ui/ask.go). */
        val STEP_CHOICES = listOf(25, 50, 100, 200, 500)
        val MINUTE_CHOICES = listOf(5, 10, 20, 30, 60)
        val COST_CHOICES = listOf(0.5, 1.0, 2.0, 5.0, 10.0)

        /**
         * The service saved, or Anthropic when none is or this version does
         * not offer it (one a later version added, or one it dropped);
         * known says whether it offers a service. Pure, for the unit tests.
         */
        fun serviceIn(saved: String?, known: (String) -> Boolean): String = saved?.takeIf(known) ?: ANTHROPIC

        /** An address as it is kept: trimmed, without a trailing slash. */
        fun cleanUrl(v: String): String = v.trim().trimEnd('/')

        /** Whether an address may be saved: empty for the default, else http or https. */
        fun urlOK(v: String): Boolean {
            val u = cleanUrl(v)
            return u.isEmpty() || u.startsWith("https://") || u.startsWith("http://")
        }
    }
}
