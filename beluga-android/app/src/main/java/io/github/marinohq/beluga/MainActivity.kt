package io.github.marinohq.beluga

import android.Manifest
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import io.github.marinohq.beluga.service.Notifications
import io.github.marinohq.beluga.ui.BelugaApp
import io.github.marinohq.beluga.ui.BelugaTheme
import io.github.marinohq.beluga.ui.PrivateTyping
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    private val beluga get() = (application as BelugaApp).beluga

    /** The answer needs nothing: a "no" means that notifications stay off, and everything else works. */
    private val askNotifications = registerForActivityResult(ActivityResultContracts.RequestPermission()) { }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val prefs = getSharedPreferences("beluga-ui", Context.MODE_PRIVATE)
        // Only the first time: the same intent comes again when the screen turns.
        val link = intent?.data?.toString()?.takeIf { savedInstanceState == null && it.startsWith("beluga://invite/") }
        if (savedInstanceState == null) beluga.requestOpen(intent?.getStringExtra(Notifications.EXTRA_CONTACT))
        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.RESUMED) {
                beluga.state.map { it.contacts.size }.distinctUntilChanged().collect { askOnce() }
            }
        }
        setContent {
            BelugaTheme {
                PrivateTyping {
                    BelugaApp(
                        beluga = beluga,
                        onboarded = prefs.getBoolean("onboarded", false),
                        setOnboarded = {
                            prefs.edit().putBoolean("onboarded", true).apply()
                            beluga.syncService()
                        },
                        deepLink = link,
                    )
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        beluga.requestOpen(intent.getStringExtra(Notifications.EXTRA_CONTACT))
    }

    override fun onStart() {
        super.onStart()
        beluga.start() // again, if it failed before
        beluga.syncService() // a service may start now that the app is on screen
    }

    private fun askOnce() {
        if (Build.VERSION.SDK_INT < 33 || !beluga.askForNotifications()) return
        beluga.background.asked = true
        askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
    }
}
