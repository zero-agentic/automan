package app.automan.companion

/** What is in front on the phone's screen, for what Automan draws over it (Overlays). */
enum class Front {
    OTHER,

    /** Another of Automan's own screens, which shows no request. */
    OWN,

    /** The task screen, which shows every request (TaskActivity). */
    TASKS,
    ;

    companion object {
        /** The top application window's place: own says it is Automan's; title is its title, which for the task screen is the app's name. */
        fun of(own: Boolean, title: CharSequence?, appName: String): Front = when {
            !own -> OTHER
            title == null || title.toString() == appName -> TASKS
            else -> OWN
        }
    }
}
