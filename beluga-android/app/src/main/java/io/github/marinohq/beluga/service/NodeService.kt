package io.github.marinohq.beluga.service

import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import io.github.marinohq.beluga.BelugaApp
import io.github.marinohq.beluga.MainActivity
import io.github.marinohq.beluga.R
import io.github.marinohq.beluga.core.BackgroundRules

/**
 * Keeps the process, and with it the one node that lives in [BelugaApp], running while the window is closed. There is no
 * server that could wake the phone, so a message arrives only while Beluga runs.
 *
 * Type specialUse: dataSync ends after six hours a day on Android 15, and remoteMessaging is for a user's own devices.
 * Beluga does not ask to be exempt from battery saving: in deep Doze messages wait at their sender until the phone wakes.
 */
class NodeService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val app = application as BelugaApp
        if (intent?.action == STOP) {
            app.beluga.setBackground(app.beluga.background.prefs.value.copy(keepRunning = false))
            return START_NOT_STICKY
        }
        try { // first of all: a service that was started for the foreground and doesn't get there ends the app
            val type = if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE else 0
            ServiceCompat.startForeground(this, ID, notification(), type)
        } catch (e: Exception) { // a restart that the system doesn't allow from the background
            Log.w("Beluga", "can't run in the background now: ${e.javaClass.simpleName}")
            stopSelf()
            return START_NOT_STICKY
        }
        if (!BackgroundRules.wantsService(app.beluga.background.prefs.value, app.beluga.background.onboarded)) {
            stopSelf()
            return START_NOT_STICKY
        }
        app.beluga.start()
        return START_STICKY
    }

    private fun notification() = NotificationCompat.Builder(this, Notifications.RUNNING)
        .setSmallIcon(R.drawable.ic_notification)
        .setContentTitle(getString(R.string.service_running))
        .setContentText(getString(R.string.service_running_text))
        .setOngoing(true)
        .setSilent(true)
        .setShowWhen(false)
        .setVisibility(NotificationCompat.VISIBILITY_SECRET)
        .setCategory(NotificationCompat.CATEGORY_SERVICE)
        .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_DEFERRED)
        .setContentIntent(
            PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT),
        )
        .addAction(
            0,
            getString(R.string.service_stop),
            PendingIntent.getService(this, 1, Intent(this, NodeService::class.java).setAction(STOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT),
        )
        .build()

    companion object {
        private const val ID = 1
        private const val STOP = "io.github.marinohq.beluga.STOP"

        /** Starts or stops the service to match what the user wants. Called while the app is on screen, and at boot. */
        fun sync(context: Context, wanted: Boolean) {
            val intent = Intent(context, NodeService::class.java)
            if (!wanted) {
                context.stopService(intent)
                return
            }
            try {
                ContextCompat.startForegroundService(context, intent)
            } catch (e: Exception) { // not from the background (Android 12): the next time the app is opened
                Log.w("Beluga", "can't start in the background now: ${e.javaClass.simpleName}")
            }
        }
    }
}
