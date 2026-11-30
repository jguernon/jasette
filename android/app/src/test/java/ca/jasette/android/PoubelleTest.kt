package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The trash: in it (positive time, listed), emptied (negative time, hidden for good, kept). */
class PoubelleTest {
    @Test
    fun nettoyage() {
        assertEquals(mapOf("a" to 5L, "b" to -7L), nettoyerPoubelle(mapOf("a" to 5L, "b" to -7L, "c" to 0L, "" to 3L)))
    }

    @Test
    fun listeEtVidage() {
        val p = mapOf("a" to 10L, "b" to 30L, "c" to -5L)
        assertEquals(listOf("b", "a"), dansLaPoubelle(p))
        val v = viderPoubelle(p, 100)
        assertEquals(mapOf("a" to -100L, "b" to -100L, "c" to -5L), v)
        assertTrue(dansLaPoubelle(v).isEmpty())
        // Nothing left in it: emptying again changes nothing.
        assertEquals(v, viderPoubelle(v, 200))
    }
}
