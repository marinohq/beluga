package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class PassphraseTest {
    @Test fun aKeyThatIsStoredIsUsed() {
        var stored: String? = null
        Passphrase.keep("sealed") { stored = it; true }
        assertEquals("sealed", stored)
    }

    /** SharedPreferences keeps a value in memory even when writing it to disk failed. */
    @Test fun aKeyThatCannotBeStoredIsNotUsed() {
        var inMemory: String? = null
        assertThrows(BelugaError::class.java) { Passphrase.keep("sealed") { inMemory = it; false } }
        assertNull("the next try must not take it for a stored one", inMemory)
    }
}
