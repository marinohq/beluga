package io.github.marinohq.beluga.core

/**
 * One Balu per contact (assets/brand/portraits, rules in its README; the desktop's lib/portrait.ts): a pose and a colour
 * from the short ID. To tell contacts apart at a glance, never proof of who someone is.
 */
class Portraits(val poses: List<String>, val tints: List<String>) {
    /** One flat path of a drawing; colours as #rrggbb, or null for none. */
    data class Shape(val d: String, val fill: String?, val evenOdd: Boolean, val stroke: String?, val width: Float)

    data class Pick(val pose: String, val tint: String)

    fun of(short: String): Pick {
        var h = 0x811c9dc5u
        for (b in short.toByteArray()) h = (h xor b.toUByte().toUInt()) * 0x01000193u
        h = (h xor (h shr 15)) * 0x2c1b3c6du
        h = h xor (h shr 13)
        return Pick(poses[((h and 0xffffu) % poses.size.toUInt()).toInt()], tints[((h shr 16) % tints.size.toUInt()).toInt()])
    }

    /** A drawn Balu by its protocol id, "<pose>-<tint index>" (app-protocol §5.5), or null for one this app doesn't draw. */
    fun chosen(id: String): Pick? {
        val m = chosenId.matchEntire(id) ?: return null
        val pose = m.groupValues[1].takeIf { it in poses } ?: return null
        return tints.getOrNull(m.groupValues[2].toInt())?.let { Pick(pose, it) }
    }

    /** The Balu someone shows: the one they chose, else the one from their ID. */
    fun face(short: String, portrait: String): Pick = chosen(portrait) ?: of(short)

    companion object {
        private val chosenId = Regex("([a-z]{1,16})-([0-9])")

        /** A picture hash as the node gives it (hex BLAKE3-256), or "" for anything else. */
        fun pictureHash(s: String): String = s.takeIf { it.length == 64 && it.all { c -> c in '0'..'9' || c in 'a'..'f' } } ?: ""

        private val path = Regex("<path ([^>]*)/>")
        private val attr = Regex("([a-z-]+)=\"([^\"]*)\"")

        fun shapes(svg: String): List<Shape> = path.findAll(svg).mapNotNull { m ->
            val a = attr.findAll(m.groupValues[1]).associate { it.groupValues[1] to it.groupValues[2] }
            Shape(a["d"] ?: return@mapNotNull null, a["fill"]?.takeIf { it != "none" }, a["fill-rule"] == "evenodd", a["stroke"], a["stroke-width"]?.toFloatOrNull() ?: 0f)
        }.toList()

        /** Our own file: lists of plain words. (org.json isn't there in JVM tests.) */
        fun parse(json: String): Portraits {
            fun list(key: String) = Regex("\"$key\": \\[([^\\]]*)]").find(json)!!.groupValues[1].split(',').map { it.trim().trim('"') }
            return Portraits(list("poses"), list("tints"))
        }
    }
}
