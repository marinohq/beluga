package io.github.marinohq.beluga

import android.app.Activity
import android.app.Application
import android.os.Bundle
import io.github.marinohq.beluga.core.Beluga

class BelugaApp : Application() {
    lateinit var beluga: Beluga
        private set

    override fun onCreate() {
        super.onCreate()
        beluga = Beluga(this)
        registerActivityLifecycleCallbacks(OnScreen(beluga))
        beluga.start()
    }

    /** Tells the core whether a window of the app is on screen. */
    private class OnScreen(private val beluga: Beluga) : ActivityLifecycleCallbacks {
        private var started = 0

        override fun onActivityStarted(a: Activity) {
            if (started++ == 0) beluga.setVisible(true)
        }

        override fun onActivityStopped(a: Activity) {
            if (--started == 0) beluga.setVisible(false)
        }

        override fun onActivityCreated(a: Activity, b: Bundle?) = Unit
        override fun onActivityResumed(a: Activity) = Unit
        override fun onActivityPaused(a: Activity) = Unit
        override fun onActivitySaveInstanceState(a: Activity, b: Bundle) = Unit
        override fun onActivityDestroyed(a: Activity) = Unit
    }
}
