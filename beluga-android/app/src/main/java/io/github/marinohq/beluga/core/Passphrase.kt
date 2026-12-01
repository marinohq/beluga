package io.github.marinohq.beluga.core

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * The passphrase that encrypts the node's identity file (Argon2id in the Go node). It is 32 random bytes, sealed
 * with an AES-GCM key that never leaves the Android Keystore, so the user never types one (notes/mobile.md).
 * Nothing here is custom crypto: Keystore AES-GCM wraps a random value.
 */
object Passphrase {
    private const val ALIAS = "beluga-identity-wrap"
    private const val PREFS = "beluga-keys"

    fun get(context: Context): String {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val sealed = prefs.getString("sealed", null)
        if (sealed != null) {
            return try {
                unseal(sealed)
            } catch (e: java.security.GeneralSecurityException) { // the Keystore key is gone or was made unusable
                throw BelugaError(
                    "This phone no longer has the key that opens your messages. This can happen when the screen lock is " +
                        "reset or the phone is restored. Nothing was changed.",
                )
            }
        }
        val raw = ByteArray(32).also { SecureRandom().nextBytes(it) }
        val pass = Base64.encodeToString(raw, Base64.NO_WRAP)
        keep(seal(pass)) { prefs.edit().putString("sealed", it).commit() }
        return pass
    }

    /**
     * Stores the sealed passphrase before anything is encrypted with it. SharedPreferences keeps a value in memory even
     * when the disk is full, so one that could not be written is taken back: it would be gone at the next start.
     */
    internal fun keep(sealed: String, store: (String?) -> Boolean) {
        if (store(sealed)) return
        store(null)
        throw BelugaError("This phone couldn't save the key that protects your messages. Free some space, then open Beluga again.")
    }

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return gen.generateKey()
    }

    private fun seal(plain: String): String {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
        val out = c.iv + c.doFinal(plain.toByteArray())
        return Base64.encodeToString(out, Base64.NO_WRAP)
    }

    private fun unseal(sealed: String): String {
        val b = Base64.decode(sealed, Base64.NO_WRAP)
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, b, 0, 12))
        return String(c.doFinal(b, 12, b.size - 12))
    }
}
