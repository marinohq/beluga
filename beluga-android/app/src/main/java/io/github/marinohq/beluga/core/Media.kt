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
 * Attachments on the phone.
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

    private fun head(f: File): ByteArray = ByteArray(12).also { b -> runCatching { f.inputStream().use { it.read(b) } } }

    /** Whether a file item can be played inline: a video type by name and by its first bytes. Background thread. */
    fun canPlay(f: FileItem): Boolean {
        if (f.mime !in MediaRules.playable || f.size <= 0 || f.path.isEmpty()) return false
        val file = File(f.path)
        if (!file.isFile) return false
        val head = ByteArray(12)
        val n = runCatching { file.inputStream().use { it.read(head) } }.getOrDefault(-1)
        return n == head.size && MediaRules.looksLikeVideo(head)
    }

    fun canPreview(f: FileItem): Boolean = f.mime in previewable && f.size in 1..MAX_PREVIEW_BYTES && f.path.isNotEmpty()

    fun safeName(raw: String?): String = MediaRules.safeName(raw)

    fun sentRoot(context: Context): File = File(context.filesDir, "outgoing")

    /** Deletes a copy made by [prepareOutgoing], with its own folder. */
    fun deleteSent(context: Context, path: String) {
        if (!MediaRules.isSentCopy(sentRoot(context), path)) return
        File(path).delete()
        File(path).parentFile?.delete() // only if empty
    }

    /** Deletes every copy of files sent to a contact who was removed. */
    fun deleteSentTo(context: Context, contact: String) {
        runCatching { MediaRules.sentDir(sentRoot(context), contact, "0").parentFile?.deleteRecursively() }
    }

    /** Deletes copies that were cut off when the app ended. */
    fun sweepHalfCopies(context: Context) {
        sentRoot(context).walkTopDown().maxDepth(3).filter { it.isFile && it.name == ".copy" }.forEach { it.delete() }
    }

    /** Kept free on the phone after copying a file to send. */
    private const val RESERVE = 64L shl 20

    /**
     * Copies what the user picked into its own folder under filesDir/outgoing/<contact> (so two picks with the same
     * name never overwrite each other, and removing the contact removes them) and returns the file to send. Photos are recognised by their bytes, not by what the
     * provider says they are, and re-encoded, which drops their metadata; a photo that can't be re-encoded here is
     * refused rather than sent with its location. Runs on a background thread.
     */
    fun prepareOutgoing(context: Context, contact: String, uri: Uri): File {
        val resolver = context.contentResolver
        var name: String? = null
        var size = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                name = c.getString(0)
                if (!c.isNull(1)) size = c.getLong(1)
            }
        }
        val dir = MediaRules.sentDir(sentRoot(context), contact, randomHex(8)).apply { mkdirs() }
        if (size >= 0 && dir.usableSpace < size + RESERVE) {
            dir.delete()
            throw BelugaError("There isn't enough free space on this phone to send that file.")
        }
        val raw = File(dir, ".copy")
        try {
            (resolver.openInputStream(uri) ?: throw BelugaError("That file could not be read.")).use { input ->
                raw.outputStream().use { out -> MediaRules.copy(input, out, RESERVE) { dir.usableSpace } }
            }
            if (sniff(raw) in photos) {
                val (bitmap, format) = reencode(raw)
                    ?: throw BelugaError("This photo can't be sent without its location data on this phone, so it wasn't sent.")
                val out = File(dir, MediaRules.photoName(format == Bitmap.CompressFormat.PNG, randomHex(4)))
                out.outputStream().use { bitmap.compress(format, JPEG_QUALITY, it) }
                bitmap.recycle()
                raw.delete()
                return out
            }
            // A video goes without the place and time it was recorded (MediaRules.scrubMp4): this is our own copy.
            if (head(raw).let { MediaRules.looksLikeVideo(it) }) java.io.RandomAccessFile(raw, "rw").use { MediaRules.scrubMp4(it) }
            val out = File(dir, safeName(name))
            if (!raw.renameTo(out)) throw BelugaError("That file could not be prepared.")
            return out
        } catch (e: Exception) {
            dir.deleteRecursively() // no half copies left behind
            throw e
        }
    }

    /** The longest side of a photo handed to the node for a profile picture, which makes it 256×256 itself. */
    private const val PROFILE_EDGE = 1024

    /**
     * Turns the photo the user picked into a JPEG the node can make a profile picture from (it reads JPEG, PNG and GIF;
     * phones often take HEIF). Decoded here with the same bounds as any picture, upright, at most [PROFILE_EDGE] on its
     * long side; the re-encode drops its metadata. Returns the temporary file; the caller deletes it. Background thread.
     */
    fun prepareProfilePhoto(context: Context, uri: Uri): File {
        val dir = File(context.cacheDir, "profile").apply { deleteRecursively(); mkdirs() }
        val raw = File(dir, ".copy")
        try {
            (context.contentResolver.openInputStream(uri) ?: throw BelugaError("That picture could not be read.")).use { input ->
                raw.outputStream().use { out -> MediaRules.copyAtMost(input, out, MAX_PREVIEW_BYTES) }
            }
            val bitmap = decodeUncached(raw.path, PROFILE_EDGE, photos) ?: throw BelugaError("Use a photo: JPEG, PNG, HEIF or WebP.")
            val out = File(dir, "picture.jpg")
            out.outputStream().use { bitmap.compress(Bitmap.CompressFormat.JPEG, 90, it) }
            bitmap.recycle()
            return out
        } finally {
            raw.delete()
        }
    }

    /** A received profile picture (at most 64 KiB, 512×512, already checked by the node) as a bitmap, or null. */
    fun profilePicture(data: ByteArray): Bitmap? {
        if (data.isEmpty() || data.size > 64 * 1024) return null
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, bounds)
        if (bounds.outWidth !in 1..512 || bounds.outHeight !in 1..512 || bounds.outMimeType !in previewable) return null
        return BitmapFactory.decodeByteArray(data, 0, data.size)
    }

    private fun decodeUncached(path: String, edge: Int, types: Set<String>): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0 || bounds.outWidth.toLong() * bounds.outHeight > MAX_PIXELS) return null
        if (bounds.outMimeType !in types) return null
        val rotation = runCatching { orientation(ExifInterface(path)) }.getOrDefault(0)
        val opts = BitmapFactory.Options().apply { inSampleSize = sample(bounds.outWidth, bounds.outHeight, edge) }
        return fit(BitmapFactory.decodeFile(path, opts) ?: return null, edge, rotation)
    }

    /** The picture type of a file from its bytes: what BitmapFactory recognises, plus HEIF by its brand. */
    fun sniff(f: File): String? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(f.path, bounds)
        bounds.outMimeType?.let { return it.lowercase() }
        val head = f.inputStream().use { input ->
            val buf = ByteArray(12)
            var n = 0
            while (n < buf.size) n += input.read(buf, n, buf.size - n).also { if (it < 0) return@use buf.copyOf(n) }
            buf
        }
        return if (MediaRules.isHeif(head)) "image/heif" else null
    }

    private fun reencode(f: File): Pair<Bitmap, Bitmap.CompressFormat>? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(f.path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0 || bounds.outWidth.toLong() * bounds.outHeight > 4 * MAX_PIXELS) return null
        val rotation = runCatching { orientation(ExifInterface(f.path)) }.getOrDefault(0)
        val opts = BitmapFactory.Options().apply { inSampleSize = MediaRules.sampleAtLeast(bounds.outWidth, bounds.outHeight, SEND_EDGE) }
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

    /** Between edge/2 and edge, so a decode never holds more than edge² pixels. */
    fun sample(w: Int, h: Int, edge: Int): Int = MediaRules.sample(w, h, edge)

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

    private fun randomHex(bytes: Int): String {
        val b = ByteArray(bytes).also { SecureRandom().nextBytes(it) }
        return b.joinToString("") { "%02x".format(it) }
    }
}
