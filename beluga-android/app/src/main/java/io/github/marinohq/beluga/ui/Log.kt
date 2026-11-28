package io.github.marinohq.beluga.ui

import io.github.marinohq.beluga.core.Message
import java.text.DateFormat
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import kotlin.math.roundToInt

// How a conversation is laid out: day separators and runs by one sender. The same rules as the desktop's lib/log.ts.

sealed interface LogRow {
    val key: String

    data class Day(override val key: String, val label: String) : LogRow

    /** [cont]: continues the run above; [last]: carries the tail corner; [meta]: shows the time and state. */
    data class Item(val m: Message, val cont: Boolean, val last: Boolean, val meta: Boolean) : LogRow {
        override val key get() = m.id
    }
}

private const val RUN_MS = 3 * 60_000L

private fun startOfDay(ms: Long): Long = Calendar.getInstance().apply {
    timeInMillis = ms
    set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0)
}.timeInMillis

/** "Today", "Yesterday", a weekday within the last six days, else the date. */
fun dayLabel(ms: Long, now: Long, locale: Locale = Locale.getDefault()): String {
    // Rounded, so a 23- or 25-hour day counts as one.
    val days = ((startOfDay(now) - startOfDay(ms)) / 86_400_000.0).roundToInt()
    return when {
        days == 0 -> "Today"
        days == 1 -> "Yesterday"
        days in 2..6 -> SimpleDateFormat("EEEE", locale).format(Date(ms))
        else -> DateFormat.getDateInstance(DateFormat.LONG, locale).format(Date(ms))
    }
}

private fun sameRun(a: Message?, b: Message?): Boolean =
    a != null && b != null && a.outgoing == b.outgoing && b.sentAtMs - a.sentAtMs < RUN_MS && startOfDay(a.sentAtMs) == startOfDay(b.sentAtMs)

fun logRows(messages: List<Message>, now: Long): List<LogRow> = buildList {
    messages.forEachIndexed { i, m ->
        val prev = messages.getOrNull(i - 1)
        if (prev == null || startOfDay(prev.sentAtMs) != startOfDay(m.sentAtMs)) add(LogRow.Day("day-${m.id}", dayLabel(m.sentAtMs, now)))
        val last = !sameRun(m, messages.getOrNull(i + 1))
        val settled = !m.outgoing || m.state == "delivered"
        add(LogRow.Item(m, cont = sameRun(prev, m), last = last, meta = last || !settled || m.file != null))
    }
}

/** Human file sizes in binary units, the same strings as the desktop. */
fun size(bytes: Long): String {
    if (bytes < 1024) return "$bytes B"
    val units = listOf("KiB", "MiB", "GiB", "TiB")
    var v = bytes / 1024.0
    var i = 0
    while (v >= 1024 && i < units.size - 1) {
        v /= 1024
        i++
    }
    return if (v < 10) "%.1f %s".format(Locale.ROOT, v, units[i]) else "${v.roundToInt()} ${units[i]}"
}
