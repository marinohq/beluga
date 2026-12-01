package io.github.marinohq.beluga.core

import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.File

/**
 * Which files Open and Share may hand out: sent copies, received files, and the folder that received files went to
 * before they moved to internal storage (their items keep that path, so they must still open). Never the node's data.
 */
class FilePathsTest {
    @Test fun onlyTheAttachmentFolders() {
        val xml = File("src/main/res/xml/file_paths.xml").readText()
        val roots = Regex("""<([a-z-]+-path|root-path) name="[a-z]+" path="([^"]*)"""").findAll(xml)
            .map { it.groupValues[1] to it.groupValues[2] }.toSet()
        assertEquals(
            setOf("files-path" to "outgoing/", "files-path" to "received/", "external-files-path" to "Beluga/"),
            roots,
        )
        assertEquals("every path element is checked", roots.size, Regex("path=").findAll(xml).count())
    }
}
