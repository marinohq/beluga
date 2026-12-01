package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class BackgroundRulesTest {
    @Test fun defaults() {
        val p = BackgroundPrefs()
        assertTrue("runs in the background by default", p.keepRunning)
        assertTrue(p.notify)
        assertFalse("starting with the phone is opt-in", p.startAtBoot)
    }

    @Test fun serviceRunsWhenWantedAndAllowed() {
        val p = BackgroundPrefs()
        assertTrue(BackgroundRules.wantsService(p, onboarded = true))
        assertFalse("not before the welcome screens", BackgroundRules.wantsService(p, onboarded = false))
        assertFalse(BackgroundRules.wantsService(p.copy(keepRunning = false), onboarded = true))
    }

    @Test fun bootStartNeedsBothSwitches() {
        val p = BackgroundPrefs(startAtBoot = true)
        assertTrue(BackgroundRules.startsAtBoot(p, onboarded = true))
        assertFalse(BackgroundRules.startsAtBoot(p, onboarded = false))
        assertFalse(BackgroundRules.startsAtBoot(p.copy(keepRunning = false), onboarded = true))
        assertFalse(BackgroundRules.startsAtBoot(BackgroundPrefs(), onboarded = true))
    }

    @Test fun bootReceiverFollowsBothSwitches() {
        assertTrue(BackgroundRules.bootReceiver(BackgroundPrefs(startAtBoot = true)))
        assertFalse("off means off", BackgroundRules.bootReceiver(BackgroundPrefs(keepRunning = false, startAtBoot = true)))
        assertFalse(BackgroundRules.bootReceiver(BackgroundPrefs()))
    }

    @Test fun saysThatThePhoneBlocksNotifications() {
        assertTrue(BackgroundRules.notificationsBlocked(BackgroundPrefs(), allowed = false))
        assertFalse(BackgroundRules.notificationsBlocked(BackgroundPrefs(), allowed = true))
        assertFalse("turned off in Beluga", BackgroundRules.notificationsBlocked(BackgroundPrefs(notify = false), allowed = false))
    }

    @Test fun asksForNotificationsOnceAndWhenItMakesSense() {
        fun ask(sdk: Int = 35, granted: Boolean = false, asked: Boolean = false, contacts: Int = 1, prefs: BackgroundPrefs = BackgroundPrefs()) =
            BackgroundRules.askForNotifications(sdk, granted, asked, contacts, prefs)
        assertTrue(ask())
        assertFalse("no permission before Android 13", ask(sdk = 32))
        assertFalse(ask(granted = true))
        assertFalse("once", ask(asked = true))
        assertFalse("nobody can write yet", ask(contacts = 0))
        assertFalse(ask(prefs = BackgroundPrefs(notify = false)))
    }

    @Test fun badgeCountsAllContacts() {
        assertEquals(0, BackgroundRules.totalUnread(emptyList()))
        val c = Contact("3a7c0011aabbccdd", "Ana", verified = false, online = false, unread = 2)
        assertEquals(5, BackgroundRules.totalUnread(listOf(c, c.copy(short = "b", unread = 3))))
    }

    /**
     * What the manifest promises: a type without a time limit (dataSync ends after 6 hours on Android 15) and with its
     * reason, nothing exported but the launcher, and boot off unless the user turns it on.
     */
    @Test fun manifest() {
        val m = File("src/main/AndroidManifest.xml").readText()
        for (p in listOf("FOREGROUND_SERVICE", "FOREGROUND_SERVICE_SPECIAL_USE", "POST_NOTIFICATIONS", "RECEIVE_BOOT_COMPLETED")) {
            assertTrue(p, m.contains("\"android.permission.$p\""))
        }
        assertFalse(m.contains("dataSync"))
        assertFalse("never asks to be exempt from battery saving", m.contains("REQUEST_IGNORE_BATTERY"))
        val service = m.substringAfter("<service").substringBefore("</service>")
        assertTrue(service.contains("android:foregroundServiceType=\"specialUse\""))
        assertTrue(service.contains("android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE"))
        assertTrue(service.contains("android:exported=\"false\""))
        val receiver = m.substringAfter("<receiver").substringBefore("</receiver>")
        assertTrue(receiver.contains("android:enabled=\"false\""))
        assertTrue(receiver.contains("android.intent.action.BOOT_COMPLETED"))
        assertTrue(receiver.contains("android:exported=\"false\""))
        assertEquals("one exported component, the launcher", 1, Regex("android:exported=\"true\"").findAll(m).count())
    }
}
