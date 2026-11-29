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
import androidx.core.content.ContextCompat
import io.github.marinohq.beluga.MainActivity
import io.github.marinohq.beluga.R
import io.github.marinohq.beluga.core.Notice

/** Shows what NoticeRules decided. One notification per contact; tapping it opens the conversation. */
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
            .build()
        manager.notify(n.contact, MESSAGE, built)
    }

    fun clear(contact: String) = manager.cancel(contact, MESSAGE)

    private fun base(n: Notice) = NotificationCompat.Builder(context, MESSAGES)
        .setSmallIcon(R.drawable.ic_notification)
        .setCategory(NotificationCompat.CATEGORY_MESSAGE)
        .setAutoCancel(true)
        .setContentIntent(open(n.contact))

    private fun open(contact: String): PendingIntent {
        // The data makes the intents of two contacts different, so one doesn't replace the other's.
        val intent = Intent(context, MainActivity::class.java)
            .setData(Uri.fromParts("beluga-chat", contact, null))
            .putExtra(EXTRA_CONTACT, contact)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    companion object {
        const val RUNNING = "running"
        const val MESSAGES = "messages"
        const val EXTRA_CONTACT = "contact"
        private const val MESSAGE = 2
    }
}
