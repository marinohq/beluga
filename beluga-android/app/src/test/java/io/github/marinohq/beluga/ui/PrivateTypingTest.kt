package io.github.marinohq.beluga.ui

import android.view.inputmethod.EditorInfo
import org.junit.Assert.assertEquals
import org.junit.Test

class PrivateTypingTest {
    @Test fun theKeyboardIsAskedToForgetAndNothingElseChanges() {
        val send = EditorInfo.IME_ACTION_SEND or EditorInfo.IME_FLAG_NO_FULLSCREEN
        assertEquals(send or 0x1000000, unlearned(send))
        assertEquals(unlearned(send), unlearned(unlearned(send)))
    }
}
