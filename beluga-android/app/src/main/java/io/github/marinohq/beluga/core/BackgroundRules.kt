package io.github.marinohq.beluga.core

/** The user's choices about running in the background (Settings). */
data class BackgroundPrefs(
    /** Keep Beluga running when its window is closed, so messages arrive. */
    val keepRunning: Boolean = true,
    /** Start with the phone. Off: nothing of Beluga runs after a restart until the user opens it. */
    val startAtBoot: Boolean = false,
    /** Notifications about messages and files. */
    val notify: Boolean = true,
)

object BackgroundRules {
    fun wantsService(p: BackgroundPrefs, onboarded: Boolean): Boolean = p.keepRunning && onboarded

    fun startsAtBoot(p: BackgroundPrefs, onboarded: Boolean): Boolean = p.startAtBoot && wantsService(p, onboarded)

    /** Whether the system may wake the app at boot at all. Only then: "off" of either switch means off. */
    fun bootReceiver(p: BackgroundPrefs): Boolean = p.startAtBoot && p.keepRunning

    /** Notifications are on in Beluga, and the phone doesn't let it show any: Settings says so. */
    fun notificationsBlocked(p: BackgroundPrefs, allowed: Boolean): Boolean = p.notify && !allowed

    /** Android 13 asks the user. Once, and only when someone can write to them. */
    fun askForNotifications(sdk: Int, granted: Boolean, asked: Boolean, contacts: Int, p: BackgroundPrefs): Boolean =
        sdk >= 33 && !granted && !asked && contacts > 0 && p.notify

    fun totalUnread(contacts: List<Contact>): Int = contacts.sumOf { it.unread }
}
