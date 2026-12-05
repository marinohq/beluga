package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class UpdateRulesTest {
    private val u = UpdateInfo(
        current = "0.1.0-alpha.6", latest = "0.1.0-alpha.7", newer = true,
        url = "https://github.com/marinohq/beluga/releases/tag/v0.1.0-alpha.7",
        download = "https://github.com/marinohq/beluga/releases/download/v0.1.0-alpha.7/",
    )

    @Test fun showsANewerRelease() {
        assertTrue(UpdateRules.show(u, UpdatePrefs()))
        assertFalse("off", UpdateRules.show(u, UpdatePrefs(off = true)))
        assertFalse("answered Not now", UpdateRules.show(u, UpdatePrefs(dismissed = "0.1.0-alpha.7")))
        assertTrue("a later one shows again", UpdateRules.show(u, UpdatePrefs(dismissed = "0.1.0-alpha.6")))
        assertFalse(UpdateRules.show(u.copy(newer = false), UpdatePrefs()))
        assertFalse(UpdateRules.show(null, UpdatePrefs()))
    }

    @Test fun picksTheApkForThePhone() {
        assertEquals(u.download + "beluga-android-0.1.0-alpha.7-arm64.apk", UpdateRules.apkUrl(u, listOf("arm64-v8a", "armeabi-v7a")))
        assertEquals(u.download + "beluga-android-0.1.0-alpha.7-arm.apk", UpdateRules.apkUrl(u, listOf("armeabi-v7a")))
        assertEquals("no APK for x86: the page", u.url, UpdateRules.apkUrl(u, listOf("x86_64")))
        assertEquals("never another site", u.url, UpdateRules.apkUrl(u.copy(download = "https://evil.example/"), listOf("arm64-v8a")))
    }

    @Test fun notesAsPlainLines() {
        assertEquals(
            listOf("Fixed", "• Tor works on LTE, see the PR"),
            UpdateRules.noteLines("### Fixed\n\n- **Tor works** on `LTE`, see [the PR](https://x)\n"),
        )
    }
}
