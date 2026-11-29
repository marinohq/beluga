package io.github.marinohq.beluga.ui

import android.content.Context
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import org.json.JSONObject

// Colour themes: the shared data (assets/brand/themes/*.json, format in its README), copied into the APK's assets by
// the brandAssets Gradle task.

/** App colour roles (assets/brand/themes/README.md); every text pair meets WCAG AA in every theme. */
@Immutable
data class Roles(
    val bg: Color, val panel: Color, val line: Color, val text: Color, val muted: Color,
    val accent: Color, val onAccent: Color, val inBubble: Color, val outBubble: Color, val onOutBubble: Color,
    val ok: Color, val warn: Color, val warnBg: Color, val danger: Color, val focus: Color, val hover: Color,
)

@Immutable
data class AppTheme(val id: String, val name: String, val group: String, val dark: Boolean, val pair: String, val roles: Roles)

/** Used before a theme is read, and when one can't be. The same colours as beluga-light.json and beluga-dark.json. */
val BelugaLight = AppTheme(
    "beluga-light", "Beluga light", "beluga", false, "beluga-dark",
    Roles(
        bg = Color(0xFFF6F8FB), panel = Color(0xFFFFFFFF), line = Color(0xFFD9DFE8), text = Color(0xFF1F2A3C), muted = Color(0xFF5B6678),
        accent = Color(0xFF2B64BD), onAccent = Color(0xFFEFFFFF), inBubble = Color(0xFFD2E8F9), outBubble = Color(0xFF2B64BD),
        onOutBubble = Color(0xFFEFFFFF), ok = Color(0xFF1C7543), warn = Color(0xFFB45309), warnBg = Color(0xFFFFF4E5),
        danger = Color(0xFFB42318), focus = Color(0xFF3982F5), hover = Color(0xFFEEF3F9),
    ),
)
val BelugaDark = AppTheme(
    "beluga-dark", "Beluga dark", "beluga", true, "beluga-light",
    Roles(
        bg = Color(0xFF141B27), panel = Color(0xFF1F2A3C), line = Color(0xFF2F3B50), text = Color(0xFFE6EEF7), muted = Color(0xFFA3ADBD),
        accent = Color(0xFF7ED3FC), onAccent = Color(0xFF1F2A3C), inBubble = Color(0xFF2A3850), outBubble = Color(0xFF7ED3FC),
        onOutBubble = Color(0xFF1F2A3C), ok = Color(0xFF4ADE80), warn = Color(0xFFFBBF24), warnBg = Color(0xFF3A2A10),
        danger = Color(0xFFFF8A8A), focus = Color(0xFF7ED3FC), hover = Color(0xFF26324A),
    ),
)

/** WCAG 2 contrast ratio, 1 to 21. Compose's luminance() is the same relative luminance. */
fun contrast(a: Color, b: Color): Float {
    val x = a.luminance()
    val y = b.luminance()
    return (maxOf(x, y) + 0.05f) / (minOf(x, y) + 0.05f)
}

/** The contrast gate (README "Contrast gate"), the same pairs as internal/theme. */
fun readable(r: Roles): Boolean {
    val body = listOf(
        r.text to r.bg, r.text to r.panel, r.text to r.inBubble, r.text to r.hover,
        r.text to r.warnBg, r.muted to r.bg, r.muted to r.panel, r.muted to r.inBubble,
        r.muted to r.hover, r.accent to r.bg, r.accent to r.panel, r.accent to r.inBubble,
        r.onAccent to r.accent, r.onOutBubble to r.outBubble, r.ok to r.bg, r.ok to r.panel,
        r.ok to r.inBubble, r.ok to r.hover, r.danger to r.hover, r.danger to r.bg, r.danger to r.panel, r.warn to r.bg,
        r.warn to r.panel, r.warn to r.warnBg,
    )
    val graphics = listOf(r.focus to r.bg, r.focus to r.panel)
    val edges = listOf(r.inBubble to r.bg, r.inBubble to r.panel, r.outBubble to r.bg, r.line to r.bg) // must show
    return edges.all { (f, b) -> contrast(f, b) >= 1.15f } && body.all { (f, b) -> contrast(f, b) >= 4.5f } && graphics.all { (f, b) -> contrast(f, b) >= 3f }
}

object Themes {
    private val id = Regex("[a-z0-9][a-z0-9-]{0,39}")
    private val cache = HashMap<String, AppTheme>()

    private fun color(o: JSONObject, role: String) = Color(android.graphics.Color.parseColor(o.getString(role)))

    fun parse(json: String): AppTheme {
        val o = JSONObject(json)
        val r = o.getJSONObject("roles")
        return AppTheme(
            id = o.getString("id"), name = o.getString("name"), group = o.getString("group"), dark = o.getBoolean("dark"), pair = o.optString("pair"),
            roles = Roles(
                bg = color(r, "bg"), panel = color(r, "panel"), line = color(r, "line"), text = color(r, "text"), muted = color(r, "muted"),
                accent = color(r, "accent"), onAccent = color(r, "onAccent"), inBubble = color(r, "inBubble"), outBubble = color(r, "outBubble"),
                onOutBubble = color(r, "onOutBubble"), ok = color(r, "ok"), warn = color(r, "warn"), warnBg = color(r, "warnBg"),
                danger = color(r, "danger"), focus = color(r, "focus"), hover = color(r, "hover"),
            ),
        )
    }

    /** One theme of the wanted brightness, or Beluga's when it doesn't exist (one small asset: cheap at startup). */
    fun find(context: Context, name: String, dark: Boolean): AppTheme {
        val fallback = if (dark) BelugaDark else BelugaLight
        if (!id.matches(name)) return fallback
        val t = synchronized(cache) {
            cache[name] ?: runCatching { parse(context.assets.open("themes/$name.json").bufferedReader().use { it.readText() }) }.getOrNull()?.also { cache[name] = it }
        }
        return t?.takeIf { it.dark == dark && readable(it.roles) } ?: fallback
    }

    /** Every built-in: Beluga light and dark, then the other Beluga themes, then the community ones, each by name. */
    fun all(context: Context): List<AppTheme> = context.assets.list("themes").orEmpty()
        .filter { it.endsWith(".json") }.map { it.removeSuffix(".json") }
        .mapNotNull { n -> find(context, n, true).takeIf { it.id == n } ?: find(context, n, false).takeIf { it.id == n } }
        .sortedWith(compareBy({ rank(it) }, { it.name }))

    private fun rank(t: AppTheme) = when {
        t.id == "beluga-light" -> 0
        t.id == "beluga-dark" -> 1
        t.group == "beluga" -> 2
        else -> 3
    }
}
