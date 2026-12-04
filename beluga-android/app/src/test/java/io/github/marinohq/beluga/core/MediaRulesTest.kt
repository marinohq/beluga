package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import kotlin.math.max

class MediaRulesTest {
    private fun valid(s: String) = s == String(s.toByteArray(), Charsets.UTF_8) // no lone surrogates

    @Test fun safeNameIsOnePathElement() {
        assertEquals("file", MediaRules.safeName(null))
        assertEquals("file", MediaRules.safeName("  "))
        assertEquals("file", MediaRules.safeName(".."))
        assertEquals("_.._etc_passwd", MediaRules.safeName("../../etc/passwd"))
        assertEquals("a_b_c.txt", MediaRules.safeName("a/b\\c.txt"))
        assertEquals("evil.txt", MediaRules.safeName("e\u202Evil.txt\u0000"))
        assertEquals("notes.txt", MediaRules.safeName("notes.txt"))
    }

    @Test fun safeNameIsCappedInBytesOnACodePoint() {
        for (unit in listOf("a", "é", "語", "🐋", "é")) {
            for (n in 1..250) {
                val s = MediaRules.safeName(unit.repeat(n) + ".pdf")
                assertTrue(s.toByteArray().size <= 200)
                assertTrue("broken code point in $s", valid(s))
                assertTrue("extension kept: $s", s.endsWith(".pdf"))
            }
        }
        // A "name" that is all extension is cut too.
        val s = MediaRules.safeName("a." + "🐋".repeat(200))
        assertTrue(s.toByteArray().size <= 200 && valid(s))
    }

    @Test fun safeNameDropsLoneSurrogates() {
        assertTrue(valid(MediaRules.safeName("a\uD83Db.txt")))
        assertTrue(valid(MediaRules.safeName("a\uDC0B")))
    }

    @Test fun photoNameSaysNothingAboutThePhoto() {
        assertEquals("photo-1a2b3c4d.jpg", MediaRules.photoName(false, "1a2b3c4d"))
        assertEquals("photo-1a2b3c4d.png", MediaRules.photoName(true, "1a2b3c4d"))
    }

    @Test fun sampleBoundsTheDecode() {
        for ((w, h) in listOf(1 to 1, 6324 to 6324, 12000 to 3000, 3073 to 10, 960 to 960, 40000 to 1000)) {
            for (edge in listOf(960, 3072)) {
                val s = MediaRules.sample(w, h, edge)
                assertTrue(s > 0 && s and (s - 1) == 0)
                assertTrue(max(w, h) / s <= edge)
                assertTrue("not smaller than needed", s == 1 || max(w, h) / (s / 2) > edge)
            }
        }
        assertEquals(1, MediaRules.sample(960, 960, 960))
        assertEquals(2, MediaRules.sample(961 * 2, 10, 1920))
    }

    @Test fun sampleAtLeastKeepsQuality() {
        assertEquals(1, MediaRules.sampleAtLeast(4000, 3000, 2048))
        assertEquals(2, MediaRules.sampleAtLeast(4096, 3000, 2048))
        assertEquals(4, MediaRules.sampleAtLeast(9000, 9000, 2048))
    }

    @Test fun heifBrands() {
        fun head(brand: String) = byteArrayOf(0, 0, 0, 24) + "ftyp$brand".toByteArray()
        assertTrue(MediaRules.isHeif(head("heic")))
        assertTrue(MediaRules.isHeif(head("avif")))
        assertFalse(MediaRules.isHeif(head("isom"))) // MP4
        assertFalse(MediaRules.isHeif(byteArrayOf(1, 2)))
    }

    @Test fun copyKeepsTheReserveFree() {
        val data = ByteArray(300_000) { it.toByte() }
        val out = ByteArrayOutputStream()
        MediaRules.copy(ByteArrayInputStream(data), out, reserve = 100, usable = { 1_000_000 })
        assertTrue(out.toByteArray().contentEquals(data))
        // A provider that doesn't say its size must not fill the phone.
        val endless = object : InputStream() {
            override fun read() = 0
            override fun read(b: ByteArray, off: Int, len: Int) = len
        }
        val sink = ByteArrayOutputStream()
        try {
            MediaRules.copy(endless, sink, reserve = 1000, usable = { 500_000L - sink.size() })
            fail("copied past the reserve")
        } catch (e: BelugaError) {
            assertTrue(sink.size() < 500_000)
        }
    }

    @Test fun sentCopiesBelongToTheirContact() {
        val root = File("/data/files/outgoing")
        assertEquals(File("/data/files/outgoing/3a7c0011/ab"), MediaRules.sentDir(root, "3a7c0011", "ab"))
        try {
            MediaRules.sentDir(root, "../node", "ab")
            fail("a path as a contact")
        } catch (_: IllegalArgumentException) {
        }
        assertTrue(MediaRules.isSentCopy(root, "/data/files/outgoing/3a7c0011/ab/x.jpg"))
        assertFalse(MediaRules.isSentCopy(root, "/data/files/outgoing"))
        assertFalse(MediaRules.isSentCopy(root, "/data/files/outgoing/../node/identity.cbor"))
        assertFalse(MediaRules.isSentCopy(root, "/data/files/outgoing2/x"))
    }

    @Test
    fun videosAreKnownByTheirFirstBytes() {
        val mp4 = byteArrayOf(0, 0, 0, 0x18) + "ftypmp42".toByteArray()
        val webm = byteArrayOf(0x1a, 0x45, 0xdf.toByte(), 0xa3.toByte(), 0, 0, 0, 0, 0, 0, 0, 0)
        assertTrue(MediaRules.looksLikeVideo(mp4))
        assertTrue(MediaRules.looksLikeVideo(webm))
        assertFalse(MediaRules.looksLikeVideo("<html><body>".toByteArray()))
        assertFalse(MediaRules.looksLikeVideo(ByteArray(3)))
    }

    private fun box(type: String, vararg body: ByteArray): ByteArray {
        val content = body.fold(ByteArray(0)) { a, b -> a + b }
        val size = 8 + content.size
        return byteArrayOf((size shr 24).toByte(), (size shr 16).toByte(), (size shr 8).toByte(), size.toByte()) + type.toByteArray(Charsets.ISO_8859_1) + content
    }

    @Test
    fun videoMetadataIsBlankedAndTheRestKept() {
        val where = "+52.5200+013.4050/".toByteArray()
        val file = box("ftyp", "mp42isom".toByteArray()) +
            box("moov", box("mvhd", ByteArray(20) { 1 }), box("udta", box("\u00a9xyz", where)), box("trak", box("tkhd", ByteArray(8) { 2 }), box("meta", "Pixel 9".toByteArray()))) +
            box("mdat", ByteArray(64) { 3 })
        val f = File.createTempFile("video", ".mp4").apply { writeBytes(file) }
        try {
            assertEquals(2, java.io.RandomAccessFile(f, "rw").use { MediaRules.scrubMp4(it) })
            val out = f.readBytes()
            assertEquals(file.size, out.size)
            val text = String(out, Charsets.ISO_8859_1)
            assertFalse(text.contains("52.5200") || text.contains("Pixel") || text.contains("udta") || text.contains("meta"))
            assertTrue(text.contains("mvhd") && text.contains("tkhd") && text.contains("mdat"))
            assertTrue(out.takeLast(64).all { it == 3.toByte() }) // the video itself is untouched
            // Not an MP4, or a broken one: nothing changes.
            val html = "<html>not a video</html>".toByteArray()
            f.writeBytes(html)
            assertEquals(0, java.io.RandomAccessFile(f, "rw").use { MediaRules.scrubMp4(it) })
            f.writeBytes(box("ftyp", "mp42".toByteArray()) + byteArrayOf(0x7f, 0, 0, 0) + "moov".toByteArray())
            assertEquals(0, java.io.RandomAccessFile(f, "rw").use { MediaRules.scrubMp4(it) })
        } finally {
            f.delete()
        }
    }
}
