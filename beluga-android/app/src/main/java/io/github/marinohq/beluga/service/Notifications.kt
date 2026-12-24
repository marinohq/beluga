package io.github.marinohq.beluga.service

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.RemoteInput
import androidx.core.content.ContextCompat
import io.github.marinohq.beluga.MainActivity
import io.github.marinohq.beluga.R
import io.github.marinohq.beluga.core.Notice

/**
 * Shows what NoticeRules decided. One notification per contact; tapping it opens the conversation, and a message can be
 * answered or marked as read from it (NoticeReceiver). A locked phone asks to be unlocked first.
 */
class Notifications(private val context: Context) {
    private val manager = NotificationManagerCompat.from(context)

    init {
        val system = context.getSystemService(NotificationManager::class.java)
        system.createNotificationChannel(
            NotificationChannel(RUNNING, context.getString(R.string.channel_running), NotificationManager.IMPORTANCE_LOW).apply {
                description = context.getString(R.string.channel_running_text)
                setShowBadge(false)
                lockscreenVisibility = Notification.VISIBILITY_SECRET
            },
        )
        system.createNotificationChannel(
            NotificationChannel(MESSAGES, context.getString(R.string.channel_messages), NotificationManager.IMPORTANCE_HIGH).apply {
                description = context.getString(R.string.channel_messages_text)
                lockscreenVisibility = Notification.VISIBILITY_PRIVATE
            },
        )
    }

    /** Android 13: the user allowed notifications. Before that they are allowed unless turned off in the system settings. */
    val granted: Boolean
        get() = Build.VERSION.SDK_INT < 33 ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    fun show(n: Notice) {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        val locked = base(n).setContentTitle(n.publicTitle).build()
        val built = base(n)
            .setContentTitle(n.title)
            .setContentText(n.text)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setPublicVersion(locked)
            .setSilent(n.brief)
            .apply {
                if (n.brief) setTimeoutAfter(BRIEF_MS)
                if (n.answerable) {
                    addAction(replyAction(n.contact))
                    addAction(readAction(n.contact))
                }
            }
            .build()
        manager.notify(n.contact, MESSAGE, built)
    }

    fun clear(contact: String) = manager.cancel(contact, MESSAGE)

    private fun base(n: Notice) = NotificationCompat.Builder(context, MESSAGES)
        .setSmallIcon(R.drawable.ic_notification)
        .setCategory(NotificationCompat.CATEGORY_MESSAGE)
        .setAutoCancel(true)
        .setContentIntent(open(n.contact))

    private fun replyAction(contact: String): NotificationCompat.Action {
        val label = context.getString(R.string.notice_reply)
        return NotificationCompat.Action.Builder(R.drawable.ic_notification, label, act(contact, NoticeReceiver.REPLY, NoticeIntents.replyFlags(Build.VERSION.SDK_INT)))
            .addRemoteInput(RemoteInput.Builder(NoticeReceiver.TEXT).setLabel(label).build())
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setShowsUserInterface(false)
            .setAllowGeneratedReplies(false) // nothing reads along to suggest an answer
            .setAuthenticationRequired(true) // whoever finds the phone locked can't write as its owner
            .build()
    }

    private fun readAction(contact: String): NotificationCompat.Action =
        NotificationCompat.Action.Builder(R.drawable.ic_notification, context.getString(R.string.notice_read), act(contact, NoticeReceiver.READ, NoticeIntents.FIXED))
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ)
            .setShowsUserInterface(false)
            .setAuthenticationRequired(true) // it may send a read receipt
            .build()

    /** Always to this app's own receiver, by class: the reply's intent is mutable, so nothing else may be left open. */
    private fun act(contact: String, action: String, flags: Int): PendingIntent {
        val intent = Intent(context, NoticeReceiver::class.java).setAction(action).setData(Uri.fromParts("beluga-chat", contact, null))
        return PendingIntent.getBroadcast(context, 0, intent, flags)
    }

    private fun open(contact: String): PendingIntent {
        // The data makes the intents of two contacts different, so one doesn't replace the other's.
        val intent = Intent(context, MainActivity::class.java)
            .setData(Uri.fromParts("beluga-chat", contact, null))
            .putExtra(EXTRA_CONTACT, contact)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(context, 0, intent, NoticeIntents.FIXED)
    }

    companion object {
        const val RUNNING = "running"
        const val MESSAGES = "messages"
        const val EXTRA_CONTACT = "contact"
        private const val MESSAGE = 2
        private const val BRIEF_MS = 4000L
    }
}
