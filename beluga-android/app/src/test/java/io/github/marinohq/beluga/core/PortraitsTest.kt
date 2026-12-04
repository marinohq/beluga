package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class PortraitsTest {
    private val dir = generateSequence(File("").absoluteFile) { it.parentFile }.map { it.resolve("assets/brand/portraits") }.first { it.isDirectory }
    private val json = dir.resolve("portraits.json").readText()
    private val portraits = Portraits.parse(json)

    @Test
    fun matchesTheSharedVectors() {
        val vectors = Regex("\"id\": \"(.*?)\", \"pose\": \"(.*?)\", \"tint\": \"(.*?)\"").findAll(json).map { it.destructured }.toList()
        assertTrue(vectors.size > 5)
        for ((id, pose, tint) in vectors) assertEquals(id, Portraits.Pick(pose, tint), portraits.of(id))
    }

    @Test
    fun everyPoseIsADrawingThisAppCanRead() {
        assertEquals(8, portraits.poses.size)
        for (pose in portraits.poses) {
            val svg = dir.resolve("$pose.svg").readText()
            assertTrue(pose, Portraits.shapes(svg).isNotEmpty())
            assertEquals(pose, Regex("<path ").findAll(svg).count(), Portraits.shapes(svg).size)
        }
    }

    @Test
    fun chosenPortraitsAreOnlyOnesThisAppDraws() {
        assertEquals(Portraits.Pick("swim", portraits.tints[2]), portraits.chosen("swim-2"))
        for (bad in listOf("dragon-1", "swim-9", "swim", "../x-1", "Swim-1", "", "swim-22")) assertEquals(bad, null, portraits.chosen(bad))
        assertEquals(portraits.of("aaaa0000aaaa0000"), portraits.face("aaaa0000aaaa0000", "dragon-1"))
        assertEquals(Portraits.Pick("party", portraits.tints[4]), portraits.face("aaaa0000aaaa0000", "party-4"))
    }

    @Test
    fun pictureHashesAreHexOnly() {
        val ok = "ab".repeat(32)
        assertEquals(ok, Portraits.pictureHash(ok))
        for (bad in listOf("AB".repeat(32), "ab".repeat(31), "../../etc/passwd", "zz".repeat(32), "")) assertEquals(bad, "", Portraits.pictureHash(bad))
    }
}
