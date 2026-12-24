package io.github.marinohq.beluga.service

import android.app.PendingIntent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class NoticeIntentsTest {
    @Test fun onlyTheReplyCanBeFilledIn() {
        assertTrue(NoticeIntents.FIXED and PendingIntent.FLAG_IMMUTABLE != 0)
        assertEquals(0, NoticeIntents.FIXED and PendingIntent.FLAG_MUTABLE)
        assertTrue(NoticeIntents.replyFlags(31) and PendingIntent.FLAG_MUTABLE != 0)
        assertEquals("the flag is unknown before Android 12", 0, NoticeIntents.replyFlags(30) and PendingIntent.FLAG_MUTABLE)
        for (sdk in listOf(26, 30, 31, 36)) assertEquals("the typed text must get in", 0, NoticeIntents.replyFlags(sdk) and PendingIntent.FLAG_IMMUTABLE)
    }

    /** Only the window is open to other apps; what answers notifications, and the rest, isn't. */
    @Test fun nothingButTheWindowIsExported() {
        val xml = File("src/main/AndroidManifest.xml").readText()
        val parts = Regex("""<(activity|service|receiver|provider)\s[^>]*>""").findAll(xml).map { it.value }.toList()
        val exported = parts.associate { p ->
            Regex("""android:name="([^"]+)"""").find(p)!!.groupValues[1] to Regex("""android:exported="([a-z]+)"""").find(p)?.groupValues?.get(1)
        }
        assertEquals("false", exported[".service.NoticeReceiver"])
        assertEquals(setOf(".MainActivity"), exported.filterValues { it != "false" }.keys)
    }

    /** On a locked phone both buttons ask to be unlocked first, and the version for the lock screen has none. */
    @Test fun lockedPhonesAskFirst() {
        val kt = File("src/main/java/io/github/marinohq/beluga/service/Notifications.kt").readText()
        val actions = Regex("""NotificationCompat\.Action\.Builder\(.*?\.build\(\)\n""", RegexOption.DOT_MATCHES_ALL).findAll(kt).map { it.value }.toList()
        assertEquals(2, actions.size)
        for (a in actions) assertTrue(a, "setAuthenticationRequired(true)" in a)
        assertTrue("base() is what the lock screen gets", "addAction" !in kt.substringAfter("private fun base("))
    }
}
