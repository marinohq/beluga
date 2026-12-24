package io.github.marinohq.beluga.ui

import androidx.compose.runtime.saveable.Saver

/** What the window shows. */
sealed interface Screen {
    data object Home : Screen
    data class Chat(val short: String) : Screen
    data object Invite : Screen
    data class Add(val link: String = "") : Screen
    data class Verify(val short: String) : Screen
    data object Settings : Screen
}

/** Turning the phone, or a new text size or theme, builds the window again: it comes back where it was. */
val ScreenSaver = Saver<Screen, ArrayList<String>>(save = { saveScreen(it) }, restore = { restoreScreen(it) })

fun saveScreen(s: Screen): ArrayList<String> = when (s) {
    Screen.Home -> arrayListOf("home")
    is Screen.Chat -> arrayListOf("chat", s.short)
    Screen.Invite -> arrayListOf("invite")
    is Screen.Add -> arrayListOf("add", s.link)
    is Screen.Verify -> arrayListOf("verify", s.short)
    Screen.Settings -> arrayListOf("settings")
}

fun restoreScreen(l: List<String>): Screen {
    val arg = l.getOrElse(1) { "" }
    return when (l.firstOrNull()) {
        "chat" -> Screen.Chat(arg)
        "invite" -> Screen.Invite
        "add" -> Screen.Add(arg)
        "verify" -> Screen.Verify(arg)
        "settings" -> Screen.Settings
        else -> Screen.Home
    }
}
