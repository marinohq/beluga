package io.github.marinohq.beluga.ui

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** The accessibility rules of the screens (README "Accessibility") that can be checked without a phone. */
class AccessibilityTest {
    private val brand = File("../../assets/brand")

    private fun roles(json: String): Roles {
        fun c(role: String) = Color(0xFF000000 or Regex(""""$role": "#([0-9a-fA-F]{6})"""").find(json)!!.groupValues[1].toLong(16))
        return Roles(
            bg = c("bg"), panel = c("panel"), line = c("line"), text = c("text"), muted = c("muted"), accent = c("accent"), onAccent = c("onAccent"),
            inBubble = c("inBubble"), outBubble = c("outBubble"), onOutBubble = c("onOutBubble"), ok = c("ok"), warn = c("warn"), warnBg = c("warnBg"),
            danger = c("danger"), focus = c("focus"), hover = c("hover"),
        )
    }

    /** A theme that isn't readable is silently replaced by Beluga's own (Themes.find): none of ours may be. */
    @Test fun everyThemeIsReadable() {
        val files = brand.resolve("themes").listFiles { f -> f.extension == "json" }!!
        assertTrue(files.size > 20)
        for (f in files) {
            val r = roles(f.readText())
            assertTrue(f.name, readable(r))
            // Not in the shared gate, but on Android's screens: a field's edge, a notice, and plain text on a wallpaper.
            assertTrue("${f.name}: field edge", contrast(r.muted, r.bg) >= 3f && contrast(r.muted, r.panel) >= 3f)
            assertTrue("${f.name}: notice", contrast(r.bg, r.text) >= 4.5f)
            assertTrue("${f.name}: text on a wallpaper", contrast(r.text, wallpaperTint(r)) >= 4.5f)
        }
        for (t in listOf(BelugaLight, BelugaDark)) assertTrue(t.id, readable(t.roles))
    }

    @Test fun everyColourHasAName() {
        val tints = Regex(""""tints": \[([^]]*)]""").find(brand.resolve("portraits/portraits.json").readText())!!.groupValues[1]
        val names = Regex("#[0-9a-f]{6}").findAll(tints).map { tintName(it.value) }.toList()
        assertEquals(7, names.size)
        assertEquals(names.size, names.toSet().size)
        for (n in names) assertTrue(n, '#' !in n)
    }

    /** Images and icons say what they are, or say (null) that they are decoration. */
    @Test fun everyImageIsDescribed() {
        for (f in File("src/main/java/io/github/marinohq/beluga/ui").listFiles()!!) {
            val kt = f.readText()
            for (m in Regex("""\b(?:Image|Icon)\((?!\s*$)""").findAll(kt)) {
                assertTrue("${f.name}: ${kt.substring(m.range.first).lineSequence().first()}", "contentDescription" in kt.substring(m.range.first).take(300))
            }
        }
    }
}
