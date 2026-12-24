package io.github.marinohq.beluga.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class ScreenTest {
    @Test fun everyScreenSurvivesARotation() {
        for (s in listOf(Screen.Home, Screen.Chat("3a7c0011aabbccdd"), Screen.Invite, Screen.Add(), Screen.Add("beluga://invite/x"), Screen.Verify("3a7c0011aabbccdd"), Screen.Settings)) {
            assertEquals(s, restoreScreen(saveScreen(s)))
        }
    }

    @Test fun whatIsUnknownIsHome() {
        assertEquals(Screen.Home, restoreScreen(emptyList()))
        assertEquals(Screen.Home, restoreScreen(listOf("other", "x")))
    }
}
