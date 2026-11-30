package ca.jasette.android

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The emoji catalogue: the same as the desktop's, every group present. */
class EmojisTest {
    private val android = File("src/main/assets/emojis.tsv")
    private val bureau = File("../../assets/emojis.tsv")

    @Test
    fun memeCatalogueQueLeBureau() {
        assertEquals("assets/emojis.tsv : recopier dans android/app/src/main/assets", bureau.readText(), android.readText())
    }

    @Test
    fun groupesEtRecherche() {
        val tous = Emojis.lire(android.readText())
        assertTrue(tous.size > 1900)
        for ((g, _) in Emojis.GROUPES) assertTrue(g, tous.any { it.groupe == g })
        assertTrue("🫩" in Emojis.choix(tous, "Smileys", ""))
        assertTrue("❤️" in Emojis.choix(tous, "Smileys", "red heart"))
        assertTrue(Emojis.choix(tous, "Smileys", "zzzz-rien").isEmpty())
    }
}
