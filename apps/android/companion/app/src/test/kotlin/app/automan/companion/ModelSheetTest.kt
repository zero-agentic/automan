package app.automan.companion

import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File

class ModelSheetTest {

    private val list = ModelServices.parse(File("src/main/assets/model_services.json").readText())

    @Test
    fun offersTheServicesThatHaveAKeyAndTheTasksOwn() {
        val keys = setOf("anthropic", "deepseek")
        val offered = ModelSheet.offers(
            list,
            { it.id in keys },
            { id -> if (id == "deepseek") "deepseek-pro-typed" else "" },
            "kimi-cn",
            "kimi-k3",
        ).map { (s, o) -> s.id to o.map { it.model } }
        assertEquals(
            listOf(
                "anthropic" to listOf("claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-6", "claude-sonnet-5-5", "claude-haiku-5-5"),
                "deepseek" to listOf("deepseek-flash", "deepseek-pro-typed"),
                // The task's own service, whose key is gone: only its model.
                "kimi-cn" to listOf("kimi-k3"),
            ),
            offered,
        )
    }
}
