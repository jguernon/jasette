package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The trash: in it (positive time, listed), emptied (negative time, not listed); a newer message brings it back. */
class PoubelleTest {
    @Test
    fun nettoyage() {
        assertEquals(mapOf("a" to 5L, "b" to -7L), nettoyerPoubelle(mapOf("a" to 5L, "b" to -7L, "c" to 0L, "" to 3L)))
    }

    @Test
    fun listeEtVidage() {
        val p = mapOf("a" to 10L, "b" to 30L, "c" to -5L)
        assertEquals(listOf("b", "a"), dansLaPoubelle(p))
        val v = viderPoubelle(p)
        // Same moment kept, negative: listed nowhere, still hidden.
        assertEquals(mapOf("a" to -10L, "b" to -30L, "c" to -5L), v)
        assertTrue(dansLaPoubelle(v).isEmpty())
        assertTrue(cacheeParPoubelle(v, "a", 10L))
        // Nothing left in it: emptying again changes nothing.
        assertEquals(v, viderPoubelle(v))
    }

    @Test
    fun laPersonneReecrit() {
        // Unlike spam: a newer message brings it back, in the trash or emptied.
        val p = mapOf("a" to 10L, "b" to -30L)
        assertFalse(cacheeParPoubelle(p, "a", 11L))
        assertFalse(cacheeParPoubelle(p, "b", 31L))
        assertTrue(cacheeParPoubelle(p, "b", 30L))
        assertFalse(cacheeParPoubelle(p, "z", 0L))
        // Come back: not listed, and « Vider » drops it from the mark.
        val derniere = { k: String -> if (k == "a") 11L else 1L }
        assertTrue(dansLaPoubelle(p, derniere).isEmpty())
        assertEquals(mapOf("b" to -30L), viderPoubelle(p, derniere))
    }
}
