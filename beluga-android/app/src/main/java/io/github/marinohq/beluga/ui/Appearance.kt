package io.github.marinohq.beluga.ui

import androidx.compose.foundation.layout.heightIn
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** How the app looks (desktop.toml's twin). Local to this phone, in the "beluga-ui" preferences. */
@Immutable
data class Appearance(
    val mode: String = "system", // "system", "light", "dark"
    val lightTheme: String = "beluga-light",
    val darkTheme: String = "beluga-dark",
    val compact: Boolean = false,
    val reduceMotion: Boolean = false,
    val wallpaper: String = "bubbles", // a name in Wallpapers; a saved "none" stays none
    val bubbles: String = "round", // "round", "soft", "square"
)

/** The current appearance as Compose state; [update] applies and saves it. */
object Look {
    private const val PREFS = "beluga-ui"
    private var loaded = false
    var current by mutableStateOf(Appearance())
        private set

    fun load(context: Context) {
        if (loaded) return
        loaded = true
        val p = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val d = Appearance()
        current = Appearance(
            mode = p.getString("mode", d.mode).takeIf { it == "light" || it == "dark" } ?: "system",
            lightTheme = p.getString("light_theme", null) ?: d.lightTheme,
            darkTheme = p.getString("dark_theme", null) ?: d.darkTheme,
            compact = p.getBoolean("compact", d.compact),
            reduceMotion = p.getBoolean("reduce_motion", d.reduceMotion),
            wallpaper = p.getString("wallpaper", null)?.takeIf { w -> Wallpapers.any { it.first == w } } ?: d.wallpaper,
            bubbles = p.getString("bubbles", null)?.takeIf { it == "soft" || it == "square" } ?: d.bubbles,
        )
    }

    fun update(context: Context, a: Appearance) {
        current = a
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString("mode", a.mode).putString("light_theme", a.lightTheme).putString("dark_theme", a.darkTheme)
            .putBoolean("compact", a.compact).putBoolean("reduce_motion", a.reduceMotion)
            .putString("wallpaper", a.wallpaper).putString("bubbles", a.bubbles)
            .apply()
    }
}

/** Settings > Appearance: every change applies at once, and the preview shows it. */
@Composable
fun AppearanceSettings() {
    val r = LocalRoles.current
    val context = LocalContext.current
    val a = Look.current
    fun set(next: Appearance) = Look.update(context, next)
    val themes by produceState(emptyList<AppTheme>()) { value = withContext(Dispatchers.IO) { Themes.all(context) } }

    Text("Appearance", style = Type.heading, color = r.text, modifier = Modifier.semantics { heading() })
    LookPreview()
    Choices("Light or dark", listOf("system" to "Same as my phone", "light" to "Light", "dark" to "Dark"), a.mode) { set(a.copy(mode = it)) }
    if (a.mode != "dark") {
        ThemeGrid("Light theme", themes.filter { !it.dark }, a.lightTheme) { set(a.copy(lightTheme = it)) }
    }
    if (a.mode != "light") {
        ThemeGrid("Dark theme", themes.filter { it.dark }, a.darkTheme) { set(a.copy(darkTheme = it)) }
    }
    partner(a, themes)?.let { (t, next) ->
        TextButton(onClick = { set(next) }) { Text("${if (t.dark) "For the night" else "For the day"}: use ${t.name} too", style = Type.label, color = r.accent) }
    }
    WallpaperGrid(a.wallpaper) { set(a.copy(wallpaper = it)) }
    Choices("Message bubbles", listOf("round" to "Round", "soft" to "Very round", "square" to "Square"), a.bubbles) { set(a.copy(bubbles = it)) }
    Toggle("Compact layout", a.compact) { set(a.copy(compact = it)) }
    Toggle("Reduce motion", a.reduceMotion) { set(a.copy(reduceMotion = it)) }
}

/** In system mode: a theme whose partner isn't chosen for the other side yet (as the desktop's partnerHint). */
private fun partner(a: Appearance, themes: List<AppTheme>): Pair<AppTheme, Appearance>? {
    if (a.mode != "system") return null
    val light = themes.find { it.id == a.lightTheme } ?: return null
    val dark = themes.find { it.id == a.darkTheme } ?: return null
    if (light.pair == dark.id || dark.pair == light.id) return null
    val forDark = themes.find { it.id == light.pair }
    val forLight = themes.find { it.id == dark.pair }
    return when {
        forDark != null && light.id != BelugaLight.id -> forDark to a.copy(darkTheme = forDark.id)
        forLight != null && dark.id != BelugaDark.id -> forLight to a.copy(lightTheme = forLight.id)
        else -> null
    }
}

@Composable
fun Choices(title: String, options: List<Pair<String, String>>, current: String, pick: (String) -> Unit) {
    val r = LocalRoles.current
    Column(Modifier.selectableGroup()) {
        Text(title, style = Type.label, color = r.text)
        options.forEach { (v, label) ->
            Row(
                Modifier.fillMaxWidth().selectable(selected = v == current, role = Role.RadioButton) { pick(v) }.heightIn(min = 48.dp).padding(vertical = Space.s2),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.s2),
            ) {
                RadioButton(selected = v == current, onClick = null, colors = RadioButtonDefaults.colors(selectedColor = r.accent, unselectedColor = r.muted))
                Text(label, style = Type.body, color = r.text)
            }
        }
    }
}

@Composable
internal fun Toggle(label: String, on: Boolean, enabled: Boolean = true, set: (Boolean) -> Unit) {
    val r = LocalRoles.current
    Row(
        Modifier.fillMaxWidth().toggleable(value = on, enabled = enabled, role = Role.Switch, onValueChange = set).padding(vertical = Space.s2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, style = Type.body, color = if (enabled) r.text else r.muted, modifier = Modifier.weight(1f))
        Switch(
            checked = on, onCheckedChange = null, enabled = enabled,
            colors = SwitchDefaults.colors(
                checkedTrackColor = r.accent, checkedThumbColor = r.onAccent, uncheckedTrackColor = r.bg, uncheckedThumbColor = r.muted, uncheckedBorderColor = r.muted,
            ),
        )
    }
}

/** Three cards a row, not a lazy grid: the list is short and already inside a scrolling column. */
@Composable
private fun ThemeGrid(title: String, themes: List<AppTheme>, current: String, pick: (String) -> Unit) {
    val r = LocalRoles.current
    Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(Space.s2)) {
        Text(title, style = Type.label, color = r.text)
        for ((group, label) in listOf("beluga" to "Beluga", "community" to "Community")) {
            val of = themes.filter { it.group == group }
            if (of.isEmpty()) continue
            Text(label, style = Type.small, color = r.muted)
            of.chunked(3).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
                    row.forEach { t -> ThemeCard(t, t.id == current, Modifier.weight(1f)) { pick(t.id) } }
                    repeat(3 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
        }
    }
}

@Composable
private fun WallpaperGrid(current: String, pick: (String) -> Unit) {
    val r = LocalRoles.current
    Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(Space.s2)) {
        Text("Chat wallpaper", style = Type.label, color = r.text)
        Wallpapers.chunked(3).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(Space.s3)) {
                row.forEach { (id, label) ->
                    val on = id == current
                    val shape = RoundedCornerShape(Radius.md)
                    val brush = rememberWallpaper(id)
                    Column(
                        Modifier.weight(1f).selectable(selected = on, role = Role.RadioButton) { pick(id) }.padding(vertical = Space.s1),
                        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s1),
                    ) {
                        Box(
                            Modifier.fillMaxWidth().height(64.dp).border(if (on) 3.dp else 1.dp, if (on) r.accent else r.line, shape).clip(shape).background(r.bg)
                                .then(if (brush != null) Modifier.background(brush) else Modifier),
                        )
                        Text(label, style = if (on) Type.small.copy(fontWeight = FontWeight.SemiBold) else Type.small, color = r.text, textAlign = TextAlign.Center)
                    }
                }
                repeat(3 - row.size) { Spacer(Modifier.weight(1f)) }
            }
        }
    }
}

/** A tiny chat in the theme's own colours; the name is the label. */
@Composable
private fun ThemeCard(t: AppTheme, selected: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val r = LocalRoles.current
    val c = t.roles
    Column(
        modifier.selectable(selected = selected, role = Role.RadioButton, onClick = onClick).padding(vertical = Space.s1),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.s1),
    ) {
        val shape = RoundedCornerShape(Radius.md)
        Row(
            Modifier.fillMaxWidth().height(64.dp).border(if (selected) 3.dp else 1.dp, if (selected) r.accent else r.line, shape).clip(shape).background(c.bg),
        ) {
            Box(Modifier.fillMaxHeight().width(18.dp).background(c.panel).padding(Space.s1), contentAlignment = Alignment.TopCenter) {
                Bar(c.accent, 10)
            }
            Column(Modifier.weight(1f).fillMaxHeight().padding(Space.s2), verticalArrangement = Arrangement.spacedBy(Space.s1, Alignment.CenterVertically)) {
                Box(Modifier.background(c.inBubble, RoundedCornerShape(6.dp, 6.dp, 6.dp, 2.dp)).padding(Space.s1)) { Bar(c.text, 30) }
                Box(Modifier.align(Alignment.End).background(c.outBubble, RoundedCornerShape(6.dp, 6.dp, 2.dp, 6.dp)).padding(Space.s1)) { Bar(c.onOutBubble, 24) }
            }
        }
        Text(t.name, style = if (selected) Type.small.copy(fontWeight = FontWeight.SemiBold) else Type.small, color = r.text, textAlign = TextAlign.Center)
    }
}

@Composable
private fun Bar(color: androidx.compose.ui.graphics.Color, width: Int) =
    Box(Modifier.width(width.dp).height(3.dp).background(color, RoundedCornerShape(50)))

@Composable
private fun LookPreview() {
    val r = LocalRoles.current
    val wall = rememberWallpaper(Look.current.wallpaper)
    val shape = RoundedCornerShape(Radius.md)
    Column(
        Modifier.fillMaxWidth().border(1.dp, r.line, shape).clip(shape).background(r.bg)
            .then(if (wall != null) Modifier.background(wall) else Modifier).padding(Space.s3)
            .clearAndSetSemantics { contentDescription = "How a conversation looks" },
        verticalArrangement = Arrangement.spacedBy(Space.s2),
    ) {
        TextBubble("The water is lovely today.", out = false)
        Box(Modifier.align(Alignment.End)) { TextBubble("On my way!", out = true) }
    }
}
