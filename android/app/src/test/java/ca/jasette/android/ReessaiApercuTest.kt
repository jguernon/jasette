package ca.jasette.android

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A failed link preview is tried again when seen again: later each time, then no more. */
class ReessaiApercuTest {
    @Test
    fun nouveauxEssaisEspaces() {
        assertTrue(reessaiPermis(0, 0))
        assertFalse(reessaiPermis(1, 29_999))
        assertTrue(reessaiPermis(1, 30_000))
        assertFalse(reessaiPermis(2, 119_999))
        assertTrue(reessaiPermis(2, 120_000))
        assertFalse(reessaiPermis(3, 479_999))
        assertTrue(reessaiPermis(3, 480_000))
        assertFalse(reessaiPermis(4, 86_400_000))
    }
}
