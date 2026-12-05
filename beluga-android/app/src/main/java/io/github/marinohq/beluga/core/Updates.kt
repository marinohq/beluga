package io.github.marinohq.beluga.core

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.json.JSONObject

/** What update.check found: a newer Beluga, with what changed in it. */
data class UpdateInfo(
    val current: String = "",
    val latest: String = "",
    val newer: Boolean = false,
    val url: String = "",
    val download: String = "",
    val notes: String = "",
) {
    companion object {
        fun from(o: JSONObject) = UpdateInfo(
            current = o.optString("current"), latest = o.optString("latest"), newer = o.optBoolean("newer"),
            url = o.optString("url"), download = o.optString("download"), notes = o.optString("notes"),
        )
    }
}

/** The user's choices about update notices. */
data class UpdatePrefs(val off: Boolean = false, val dismissed: String = "")

/** Keeps [UpdatePrefs] across starts. */
class Updates(context: Context) {
    private val store = context.getSharedPreferences("beluga-update", Context.MODE_PRIVATE)
    private val _prefs = MutableStateFlow(UpdatePrefs(store.getBoolean("off", false), store.getString("dismissed", "") ?: ""))
    val prefs: StateFlow<UpdatePrefs> = _prefs.asStateFlow()

    fun set(p: UpdatePrefs) {
        store.edit().putBoolean("off", p.off).putString("dismissed", p.dismissed).apply()
        _prefs.value = p
    }
}

/** Pure rules for the update notice, tested on the JVM. */
object UpdateRules {
    const val DAY_MS = 24L * 60 * 60 * 1000

    /** A newer release shows, unless notices are off or this version was answered "Not now". */
    fun show(u: UpdateInfo?, p: UpdatePrefs): Boolean = u != null && u.newer && !p.off && u.latest != p.dismissed

    /**
     * The APK for this phone in the release (the release workflow names them so): 64-bit ARM for nearly every phone,
     * 32-bit for older ones; the release page when neither fits. Android installs it only if it is signed with the
     * key of the installed app.
     */
    fun apkUrl(u: UpdateInfo, abis: List<String>): String {
        if (!u.download.startsWith("https://github.com/marinohq/beluga/releases/download/")) return u.url
        val arch = when {
            "arm64-v8a" in abis -> "arm64"
            "armeabi-v7a" in abis -> "arm"
            else -> return u.url
        }
        return "${u.download}beluga-android-${u.latest}-$arch.apk"
    }

    /** The notes as plain lines: headings and bullets kept as words, Markdown emphasis and links reduced to text. */
    fun noteLines(notes: String): List<String> = notes.lines()
        .map {
            it.replace(Regex("^#{1,6}\\s+"), "")
                .replace(Regex("\\*\\*([^*]+)\\*\\*"), "$1")
                .replace(Regex("`([^`]+)`"), "$1")
                .replace(Regex("\\[([^\\]]+)\\]\\([^)]*\\)"), "$1")
                .replace(Regex("^\\s*[-*]\\s+"), "• ")
                .trimEnd()
        }
        .filter { it.isNotBlank() }
}
