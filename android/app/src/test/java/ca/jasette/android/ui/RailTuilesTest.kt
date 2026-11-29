package ca.jasette.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/** The rail: how many service tiles fit, and the "•••" only on overflow. */
class RailTuilesTest {
    private val tuile = 60f
    private val marge = 12f

    @Test
    fun toutTient() {
        // 8 services × 60 dp + 12 margin = 492 dp.
        assertEquals(TuilesRail(8, false), tuilesRail(8, 492f, tuile, marge))
        assertEquals(TuilesRail(8, false), tuilesRail(8, 900f, tuile, marge))
        assertEquals(TuilesRail(0, false), tuilesRail(0, 10f, tuile, marge))
    }

    @Test
    fun debordement() {
        // One dp less: 7 slots, so 6 services and the "•••" (the last two go).
        assertEquals(TuilesRail(6, true), tuilesRail(8, 491f, tuile, marge))
        // Unfolded Fold, rail with about 440 dp free: 7 slots for 9 services.
        assertEquals(TuilesRail(6, true), tuilesRail(9, 440f, tuile, marge))
        // Very short (rotation): a single slot, the "•••" alone.
        assertEquals(TuilesRail(0, true), tuilesRail(5, 80f, tuile, marge))
        assertEquals(TuilesRail(0, true), tuilesRail(5, 0f, tuile, marge))
    }

    @Test
    fun pastilleDesCaches() {
        assertEquals(7, nonLusCaches(listOf(1, 0, 2, 3, 4), 3))
        assertEquals(0, nonLusCaches(listOf(1, 2), 2))
    }
}
