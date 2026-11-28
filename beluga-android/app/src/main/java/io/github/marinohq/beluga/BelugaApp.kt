package io.github.marinohq.beluga

import android.app.Application
import io.github.marinohq.beluga.core.Beluga

class BelugaApp : Application() {
    lateinit var beluga: Beluga
        private set

    override fun onCreate() {
        super.onCreate()
        beluga = Beluga(this).also { it.start() }
    }
}
