package io.github.marinohq.beluga.core

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import io.github.marinohq.beluga.service.BootReceiver
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** Keeps [BackgroundPrefs] across starts. The screens read [prefs] and call the setters of [Beluga]. */
class Background(private val context: Context) {
    private val store = context.getSharedPreferences("beluga-background", Context.MODE_PRIVATE)
    private val ui = context.getSharedPreferences("beluga-ui", Context.MODE_PRIVATE)
    private val _prefs = MutableStateFlow(read())
    val prefs: StateFlow<BackgroundPrefs> = _prefs.asStateFlow()

    val onboarded: Boolean get() = ui.getBoolean("onboarded", false)

    /** The notification permission was asked for (Android 13). */
    var asked: Boolean
        get() = store.getBoolean("asked", false)
        set(v) = store.edit().putBoolean("asked", v).apply()

    private fun read(): BackgroundPrefs {
        val d = BackgroundPrefs()
        return BackgroundPrefs(
            keepRunning = store.getBoolean("keep_running", d.keepRunning),
            startAtBoot = store.getBoolean("start_at_boot", d.startAtBoot),
            notify = store.getBoolean("notify", d.notify),
        )
    }

    fun set(p: BackgroundPrefs) {
        store.edit().putBoolean("keep_running", p.keepRunning).putBoolean("start_at_boot", p.startAtBoot).putBoolean("notify", p.notify).apply()
        _prefs.value = p
        // Off means off: the system doesn't even wake the app at boot.
        val state = if (BackgroundRules.bootReceiver(p)) PackageManager.COMPONENT_ENABLED_STATE_ENABLED else PackageManager.COMPONENT_ENABLED_STATE_DEFAULT
        context.packageManager.setComponentEnabledSetting(ComponentName(context, BootReceiver::class.java), state, PackageManager.DONT_KILL_APP)
    }
}
