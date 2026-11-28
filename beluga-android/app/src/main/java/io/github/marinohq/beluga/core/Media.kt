package io.github.marinohq.beluga.core

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.media.ExifInterface
import android.net.Uri
import android.provider.OpenableColumns
import android.util.LruCache
import java.io.File
import java.security.SecureRandom
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * Attachments on the phone (localspace/plans/ux-audit-2026-11-28.md §2).
 *
 * Outgoing: a picked file is copied into the app's own storage, where it stays for previews and Retry. Photos are
 * re-encoded on the way: at most [SEND_EDGE] pixels on the long edge, and without their metadata (EXIF location,
 * camera, time), which a re-encoded bitmap doesn't carry. GIFs and other files go as they are.
 *
 * Incoming and outgoing pictures are shown from a bounded decode: the size is read first, anything above [MAX_PIXELS]
 * or [MAX_PREVIEW_BYTES] gets a file bubble instead, and thumbnails are decoded at display size.
 */
object Media {
    const val SEND_EDGE = 2048
    const val THUMB_EDGE = 960
    const val VIEW_EDGE = 3072
    const val MAX_PIXELS = 40_000_000L
    const val MAX_PREVIEW_BYTES = 50L shl 20
    private const val JPEG_QUALITY = 85

    private val photos = setOf("image/jpeg", "image/png", "image/webp", "image/heic", "image/heif", "image/avif")
    private val previewable = setOf("image/jpeg", "image/png", "image/webp", "image/gif")

    /** 32 MiB of decoded pictures, by path and edge. */
    private val cache = object : LruCache<String, Bitmap>(32 shl 20) {
        override fun sizeOf(key: String, value: Bitmap) = value.byteCount
    }

    fun canPreview(f: FileItem): Boolean = f.mime in previewable && f.size in 1..MAX_PREVIEW_BYTES && f.path.isNotEmpty()

    /** A file name from a content provider, made safe to use as one path element here (at most 200 bytes). */
    fun safeName(raw: String?): String {
        var n = clean(raw ?: "").replace('/', '_').replace('\\', '_').trimStart('.').trim()
        while (n.toByteArray().size > 200) n = n.dropLast(1)
        return n.ifEmpty { "file" }
    }

    /** Kept free on the phone after copying a file to send. */
    private const val RESERVE = 64L shl 20

    /**
     * Copies what the user picked into its own folder under filesDir/outgoing (so two picks with the same name never
     * overwrite each other) and returns the file to send. Photos are recognised by their bytes, not by what the
     * provider says they are, and re-encoded, which drops their metadata; a photo that can't be re-encoded here is
     * refused rather than sent with its location (review H1). Runs on a background thread.
     */
    fun prepareOutgoing(context: Context, uri: Uri): File {
        val resolver = context.contentResolver
        var name: String? = null
        var size = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                name = c.getString(0)
                if (!c.isNull(1)) size = c.getLong(1)
            }
        }
        val dir = File(context.filesDir, "outgoing/" + randomHex()).apply { mkdirs() }
        if (size >= 0 && dir.usableSpace < size + RESERVE) {
            dir.delete()
            throw BelugaError("There isn't enough free space on this phone to send that file.")
        }
        val raw = File(dir, ".copy")
        try {
            (resolver.openInputStream(uri) ?: throw BelugaError("That file could not be read.")).use { input ->
                raw.outputStream().use { input.copyTo(it) }
            }
            var safe = safeName(name)
            if (sniff(raw) in photos) {
                val (bitmap, format) = reencode(raw)
                    ?: throw BelugaError("This photo can't be sent without its location data on this phone, so it wasn't sent.")
                val ext = if (format == Bitmap.CompressFormat.PNG) "png" else "jpg"
                safe = safe.substringBeforeLast('.').ifEmpty { "photo" } + "." + ext
                val out = File(dir, safe)
                out.outputStream().use { bitmap.compress(format, JPEG_QUALITY, it) }
                bitmap.recycle()
                raw.delete()
                return out
            }
            val out = File(dir, safe)
            if (!raw.renameTo(out)) throw BelugaError("That file could not be prepared.")
            return out
        } catch (e: Exception) {
            dir.deleteRecursively() // no half copies left behind (review M6)
            throw e
        }
    }

    /** The picture type of a file from its bytes: what BitmapFactory recognises, plus HEIF by its brand. */
    fun sniff(f: File): String? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(f.path, bounds)
        bounds.outMimeType?.let { return it.lowercase() }
        val head = ByteArray(12)
        val n = f.inputStream().use { it.read(head) }
        if (n == 12 && String(head, 4, 4, Charsets.US_ASCII) == "ftyp") {
            val brand = String(head, 8, 4, Charsets.US_ASCII)
            if (brand in setOf("heic", "heix", "hevc", "heim", "heis", "mif1", "msf1", "avif")) return "image/heif"
        }
        return null
    }

    private fun reencode(f: File): Pair<Bitmap, Bitmap.CompressFormat>? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(f.path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0 || bounds.outWidth.toLong() * bounds.outHeight > 4 * MAX_PIXELS) return null
        val rotation = runCatching { orientation(ExifInterface(f.path)) }.getOrDefault(0)
        val opts = BitmapFactory.Options().apply { inSampleSize = sampleAtLeast(bounds.outWidth, bounds.outHeight, SEND_EDGE) }
        val decoded = BitmapFactory.decodeFile(f.path, opts) ?: return null
        // Transparency survives as PNG (a transparent WebP must not turn black); everything else is JPEG.
        val format = if (decoded.hasAlpha()) Bitmap.CompressFormat.PNG else Bitmap.CompressFormat.JPEG
        return fit(decoded, SEND_EDGE, rotation) to format
    }

    /** A picture decoded to at most [edge] on its long side, upright; null if it can't or shouldn't be shown. */
    fun decode(path: String, edge: Int): Bitmap? {
        val key = "$edge:$path"
        cache.get(key)?.let { return it }
        val file = File(path)
        if (!file.isFile || file.length() > MAX_PREVIEW_BYTES) return null
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        if (bounds.outWidth.toLong() * bounds.outHeight > MAX_PIXELS) return null
        if (bounds.outMimeType !in previewable) return null // the bytes decide, not the name
        val rotation = runCatching { orientation(ExifInterface(path)) }.getOrDefault(0)
        val opts = BitmapFactory.Options().apply { inSampleSize = sample(bounds.outWidth, bounds.outHeight, edge) }
        val bitmap = BitmapFactory.decodeFile(path, opts) ?: return null
        return fit(bitmap, edge, rotation).also { cache.put(key, it) }
    }

    /**
     * The power-of-two step down that brings the long edge to at most [edge] (between edge/2 and edge), so a decode
     * never holds more than edge² pixels (review M5: a 40 MP square no longer decodes at full size in the viewer).
     */
    fun sample(w: Int, h: Int, edge: Int): Int {
        var s = 1
        while (max(w, h) / s > edge) s *= 2
        return s
    }

    /** The largest power-of-two step down that keeps the long edge at or above [edge] (sending: full quality). */
    private fun sampleAtLeast(w: Int, h: Int, edge: Int): Int {
        var s = 1
        while (max(w, h) / (s * 2) >= edge) s *= 2
        return s
    }

    private fun fit(b: Bitmap, edge: Int, rotation: Int): Bitmap {
        val long = max(b.width, b.height)
        val scale = if (long > edge) edge.toFloat() / long else 1f
        if (scale == 1f && rotation == 0) return b
        val m = Matrix().apply { postScale(scale, scale); postRotate(rotation.toFloat()) }
        val out = Bitmap.createBitmap(b, 0, 0, b.width, b.height, m, true)
        if (out !== b) b.recycle()
        return out
    }

    private fun orientation(e: ExifInterface): Int = when (e.getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)) {
        ExifInterface.ORIENTATION_ROTATE_90 -> 90
        ExifInterface.ORIENTATION_ROTATE_180 -> 180
        ExifInterface.ORIENTATION_ROTATE_270 -> 270
        else -> 0
    }

    /** Width over height of a decoded picture, kept between 1:2.5 and 2.5:1 for the bubble (spec §2.2). */
    fun aspect(b: Bitmap): Float = (b.width.toFloat() / b.height).coerceIn(0.4f, 2.5f).let { (it * 100).roundToInt() / 100f }

    private fun randomHex(): String {
        val b = ByteArray(8).also { SecureRandom().nextBytes(it) }
        return b.joinToString("") { "%02x".format(it) }
    }
}
