package io.github.marinohq.beluga

import android.content.Context
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import io.github.marinohq.beluga.ui.BelugaApp
import io.github.marinohq.beluga.ui.BelugaTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val beluga = (application as BelugaApp).beluga
        val prefs = getSharedPreferences("beluga-ui", Context.MODE_PRIVATE)
        // Only the first time: the same intent comes again when the screen turns.
        val link = intent?.data?.toString()?.takeIf { savedInstanceState == null && it.startsWith("beluga://invite/") }
        setContent {
            BelugaTheme {
                BelugaApp(
                    beluga = beluga,
                    onboarded = prefs.getBoolean("onboarded", false),
                    setOnboarded = { prefs.edit().putBoolean("onboarded", true).apply() },
                    deepLink = link,
                )
            }
        }
    }
}
