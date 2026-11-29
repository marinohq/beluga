package io.github.marinohq.beluga.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import io.github.marinohq.beluga.BelugaApp
import io.github.marinohq.beluga.core.BackgroundRules

/** Starts Beluga with the phone. Disabled in the manifest; the user's choice enables it (Background.set). */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED) return
        val background = (context.applicationContext as BelugaApp).beluga.background
        if (BackgroundRules.startsAtBoot(background.prefs.value, background.onboarded)) NodeService.sync(context, wanted = true)
    }
}
