package app.automan.companion

import org.junit.Assert.assertEquals
import org.junit.Test

class ThinkingTest {

    @Test
    fun clampsToTheModelsLevels() {
        // ai.TestClampThinkingLevel's model, which offers low and high.
        val levels = listOf("low", "high")
        assertEquals("low", Thinking.clamp(levels, "off"))
        assertEquals("low", Thinking.clamp(levels, "low"))
        assertEquals("high", Thinking.clamp(levels, "medium"))
        assertEquals("high", Thinking.clamp(levels, "max"))
        assertEquals("low", Thinking.clamp(levels, "bogus"))
        assertEquals("xhigh", Thinking.clamp(listOf("off", "low", "xhigh"), "max"))
        // A model that does not reason.
        assertEquals("off", Thinking.clamp(emptyList(), "high"))
    }

    @Test
    fun offersTheMenusLevelsTheModelHas() {
        // Qwen offers minimal, which desktop Automan's menu leaves out.
        assertEquals(listOf("off", "low", "medium", "high"), Thinking.choices(listOf("off", "minimal", "low", "medium", "high")))
        assertEquals(listOf("low", "high", "max"), Thinking.choices(listOf("low", "high", "max")))
        assertEquals(emptyList<String>(), Thinking.choices(emptyList()))
    }

    @Test
    fun theModelsInTheServicesFileClampMediumToThemselves() {
        val list = ModelServices.parse(java.io.File("src/main/assets/model_services.json").readText())
        val opus = list.first { it.id == TaskSettings.ANTHROPIC }
        assertEquals(listOf("low", "medium", "high", "xhigh", "max"), opus.levels("claude-opus-5-5"))
        assertEquals(Thinking.DEFAULT, Thinking.clamp(opus.levels("claude-opus-5-5"), Thinking.DEFAULT))
        // DeepSeek has no medium: the next above.
        assertEquals("high", Thinking.clamp(list.first { it.id == "deepseek" }.levels("deepseek-flash"), Thinking.DEFAULT))
        // A model the service does not list, or one that does not reason, has none.
        assertEquals(emptyList<String>(), opus.levels("my-model"))
        assertEquals(emptyList<String>(), list.first { it.id == "volcengine-ark" }.levels("doubao-seed-2-1-pro-260915"))
    }
}
