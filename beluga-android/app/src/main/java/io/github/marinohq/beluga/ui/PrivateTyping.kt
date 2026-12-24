package io.github.marinohq.beluga.ui

import android.view.inputmethod.EditorInfo
import androidx.compose.runtime.Composable
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.platform.InterceptPlatformTextInput
import androidx.compose.ui.platform.PlatformTextInputInterceptor
import androidx.compose.ui.platform.PlatformTextInputMethodRequest

/** Asks the keyboard not to learn from what is typed (its "incognito" mode). A request: the keyboard may ignore it. */
fun unlearned(imeOptions: Int): Int = imeOptions or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING

@OptIn(ExperimentalComposeUiApi::class)
private val asksToForget = PlatformTextInputInterceptor { request, next ->
    next.startInputMethod(PlatformTextInputMethodRequest { info -> request.createInputConnection(info).also { info.imeOptions = unlearned(info.imeOptions) } })
}

/**
 * Every text field in [content], also in dialogs, asks the keyboard to forget what is typed: messages, names and invites
 * stay out of its suggestions, and out of what some keyboards send to their maker.
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
fun PrivateTyping(content: @Composable () -> Unit) = InterceptPlatformTextInput(asksToForget, content)
