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

    companion object {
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
