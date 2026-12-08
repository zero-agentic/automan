package app.automan.companion

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MarkdownTest {
    @Test
    fun opensTheWebAndMailOnly() {
        for (url in listOf("https://example.com/a", "HTTP://example.com", "mailto:li@example.com")) {
            assertTrue(url, Markdown.opens(url))
        }
        // Nothing that starts an app, reads a file or runs a script, and no address without a scheme.
        for (url in listOf("intent://scan/#Intent;scheme=zxing;end", "file:///sdcard/a.txt", "content://sms", "tel:10086", "javascript:alert(1)", "/a", "example.com", "")) {
            assertFalse(url, Markdown.opens(url))
        }
    }

    @Test
    fun aReplyOnOneLineHasNoMarks() {
        val md = "## Done\n\n**128 × 46 = 5,888.** See `Calculator`:\n\n- typed ~~it~~\n- tapped [=](https://example.com)\n\n| Key | Shows |\n| --- | --- |\n| = | 5,888 |\n"
        assertEquals("Done 128 × 46 = 5,888. See Calculator: typed it tapped = Key Shows = 5,888", Markdown.line(md))
    }
}
