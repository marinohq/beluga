package io.github.marinohq.beluga.service

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.RemoteInput
import io.github.marinohq.beluga.BelugaApp

/** What the buttons of a message's notification do. Not exported: only our own notifications reach it. */
class NoticeReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val beluga = (context.applicationContext as BelugaApp).beluga
        val contact = intent.data?.schemeSpecificPart ?: return
        val done = goAsync().let { r -> { r.finish() } }
        when (intent.action) {
            REPLY -> beluga.replyFromNotice(contact, RemoteInput.getResultsFromIntent(intent)?.getCharSequence(TEXT), done)
            READ -> beluga.readFromNotice(contact, done)
            else -> done()
        }
    }

    companion object {
        const val REPLY = "io.github.marinohq.beluga.REPLY"
        const val READ = "io.github.marinohq.beluga.READ"
        const val TEXT = "text"
    }
}

/** The flags of the notifications' intents. */
object NoticeIntents {
    /** Nobody can change it. */
    const val FIXED = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT

    /** The system puts the typed text into this one, so it can't be fixed; before Android 12 that is the default. */
    fun replyFlags(sdk: Int): Int = PendingIntent.FLAG_UPDATE_CURRENT or if (sdk >= 31) PendingIntent.FLAG_MUTABLE else 0
}
