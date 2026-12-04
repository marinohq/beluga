package io.github.marinohq.beluga.core

import java.io.File
import java.io.InputStream
import java.io.OutputStream
import kotlin.math.max

/** The parts of [Media] that need no Android: names, sizes, types and where copies go (JVM tests). */
object MediaRules {
    private const val MAX_NAME_BYTES = 200
    private const val MAX_EXT_BYTES = 16

    /** A file name from a content provider, made safe to use as one path element (at most 200 bytes of UTF-8). */
    fun safeName(raw: String?): String {
        val whole = wellFormed(clean(raw ?: "")).replace('/', '_').replace('\\', '_').trimStart('.').trim()
        val dot = whole.lastIndexOf('.')
        val ext = if (dot > 0) whole.substring(dot) else ""
        val keep = if (ext.toByteArray().size <= MAX_EXT_BYTES) ext else ""
        val stem = whole.dropLast(keep.length)
        return (cut(stem, MAX_NAME_BYTES - keep.toByteArray().size) + keep).ifEmpty { "file" }
    }

    /** Half a surrogate pair is not a character: it would reach the node as invalid text. */
    private fun wellFormed(s: String): String = buildString {
        var i = 0
        while (i < s.length) {
            val cp = s.codePointAt(i)
            if (cp !in 0xD800..0xDFFF) appendCodePoint(cp)
            i += Character.charCount(cp)
        }
    }

    /** [s] up to [max] bytes of UTF-8, never half a character. */
    private fun cut(s: String, max: Int): String {
        var bytes = 0
        var i = 0
        while (i < s.length) {
            val cp = s.codePointAt(i)
            bytes += when {
                cp < 0x80 -> 1
                cp < 0x800 -> 2
                cp < 0x10000 -> 3
                else -> 4
            }
            if (bytes > max) break
            i += Character.charCount(cp)
        }
        return s.substring(0, i)
    }

    /**
     * The name a re-encoded photo is sent under. Camera names (IMG_20261128_143012) carry the capture time that the
     * re-encode just removed from inside the file.
     */
    fun photoName(png: Boolean, random: String): String = "photo-$random." + if (png) "png" else "jpg"

    /** The power-of-two step down that brings the long edge to at most [edge]. */
    fun sample(w: Int, h: Int, edge: Int): Int {
        var s = 1
        while (max(w, h) / s > edge) s *= 2
        return s
    }

    /** The largest power-of-two step down that keeps the long edge at or above [edge] (sending: full quality). */
    fun sampleAtLeast(w: Int, h: Int, edge: Int): Int {
        var s = 1
        while (max(w, h) / (s * 2) >= edge) s *= 2
        return s
    }

    private val heifBrands = setOf("heic", "heix", "hevc", "heim", "heis", "mif1", "msf1", "avif")

    /** HEIF or AVIF by the first bytes of a file. */
    fun isHeif(head: ByteArray): Boolean =
        head.size >= 12 && String(head, 4, 4, Charsets.US_ASCII) == "ftyp" && String(head, 8, 4, Charsets.US_ASCII) in heifBrands

    /** Copies [input] while at least [reserve] bytes stay [usable]: a provider may not say how big its file is. */
    fun copy(input: InputStream, out: OutputStream, reserve: Long, usable: () -> Long) {
        val buf = ByteArray(64 shl 10)
        while (true) {
            val n = input.read(buf)
            if (n < 0) return
            if (usable() < reserve + n) throw BelugaError("There isn't enough free space on this phone to send that file.")
            out.write(buf, 0, n)
        }
    }

    /** Copies at most [limit] bytes of [input]; a bigger one is refused, whatever its provider said. */
    fun copyAtMost(input: InputStream, out: OutputStream, limit: Long) {
        val buf = ByteArray(64 shl 10)
        var total = 0L
        while (true) {
            val n = input.read(buf)
            if (n < 0) return
            total += n
            if (total > limit) throw BelugaError("That picture is too big.")
            out.write(buf, 0, n)
        }
    }

    private val hex = Regex("[0-9a-f]+")

    /** Where a copy of a file sent to [contact] goes; removing the contact removes the folder above it. */
    fun sentDir(root: File, contact: String, random: String): File {
        require(hex.matches(contact) && hex.matches(random)) { "not an ID" }
        return File(File(root, contact), random)
    }

    /** Whether [path] is a copy below [root] (by its normalised path, so ".." can't leave it). */
    fun isSentCopy(root: File, path: String): Boolean {
        val p = File(path).toPath().normalize()
        val r = root.toPath().normalize()
        return p.startsWith(r) && p != r
    }
}
