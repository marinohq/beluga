package io.github.marinohq.beluga.core

/** An API failure with a message that is safe to show (the node never puts keys or addresses in it). */
class BelugaError(message: String, val code: Int = 0) : Exception(message) {
    companion object {
        /** The file of a file item is no longer on this phone (spec/local-api.md, Errors). */
        const val FILE_GONE = 2

        /** contact.add: the friend's Beluga didn't answer; the node keeps trying until the invite expires. */
        const val WAITING = 4

        private val coded = Regex("""(-?\d{1,6}) (.+)""", RegexOption.DOT_MATCHES_ALL)

        /** The error the in-app node gave: "<code> <message>" (mobile.Call; gomobile carries only an error's text). */
        fun parse(text: String?): BelugaError {
            val m = coded.matchEntire(text.orEmpty())
                ?: return BelugaError(text.orEmpty().ifBlank { "something went wrong" })
            return BelugaError(m.groupValues[2], m.groupValues[1].toInt())
        }
    }
}

/** What to tell the user when a file could not be sent. Decided by error code, never by the words of the message. */
object SendRules {
    /** After file.send failed. A file that became an item shows the failure itself. */
    fun sendNotice(e: Throwable, hasItem: Boolean): String? = when {
        hasItem -> null
        e is BelugaError -> e.message
        else -> "That file could not be sent."
    }

    /** After file.retry failed: the user just asked for it, so always an answer. */
    fun retryNotice(e: Throwable): String = when {
        e is BelugaError && e.code == BelugaError.FILE_GONE -> "That file is no longer on this phone."
        e is BelugaError -> e.message ?: "That file could not be sent."
        else -> "That file could not be sent."
    }
}
