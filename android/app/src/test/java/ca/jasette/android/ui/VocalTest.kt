package ca.jasette.android.ui

import ca.jasette.android.Piece
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Voice messages played in the thread: what counts as one, the waveform's bars, the time shown. */
class VocalTest {
    private fun piece(mime: String, nom: String = "") = Piece("id", "", mime, nom, 0, 0, 0)

    @Test
    fun reconnaitLesFichiersSonores() {
        assertTrue(piece("audio/ogg; codecs=opus").estAudio)
        assertTrue(piece("audio/mp4").estAudio)
        // An Ogg file sent as a document, or without a type: its type or its name says it.
        assertTrue(piece("application/ogg", "note.ogg").estAudio)
        assertTrue(piece("", "vocal-20261130.OGG").estAudio)
        assertTrue(piece("application/octet-stream", "memo.opus").estAudio)
        assertFalse(piece("video/ogg", "film.ogg").estAudio)
        assertFalse(piece("image/jpeg", "photo.jpg").estAudio)
        assertFalse(piece("application/pdf", "facture.pdf").estAudio)
        assertFalse(piece("", "").estAudio)
    }

    @Test
    fun barresNormalisees() {
        // Loud in the middle, silent at both ends: 34 bars, the loudest at 1, never under 0.08.
        val energies = List(340) { i -> if (i in 100..239) 0.5f else 0f }
        val b = barresDe(energies)
        assertEquals(34, b.size)
        assertEquals(1f, b.max(), 0.001f)
        assertEquals(0.08f, b.first(), 0.001f)
        assertEquals(0.08f, b.last(), 0.001f)
        // A very short one: the missing bars stay at the floor.
        val court = barresDe(listOf(0.2f, 0.4f))
        assertEquals(34, court.size)
        assertEquals(1f, court[1], 0.001f)
        assertEquals(0.08f, court[5], 0.001f)
    }

    @Test
    fun dureeAffichee() {
        assertEquals("0:00", dureeVocale(0f))
        assertEquals("0:15", dureeVocale(15.9f))
        assertEquals("1:05", dureeVocale(65f))
        assertEquals("12:00", dureeVocale(720f))
    }
}
