package ca.jasette.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class PhotosTest {
    @Test
    fun vidageCanaux() {
        for (source in listOf(SourcePhotos.Canaux, SourcePhotos.Tous)) {
            assertEquals(true, source.affiche(true, 0, 0))
            assertEquals(false, source.affiche(true, 0, 100))
            assertEquals(false, source.affiche(true, 99, 100))
            assertEquals(false, source.affiche(true, 100, 100))
            assertEquals(true, source.affiche(true, 101, 100))
        }
        assertEquals(true, SourcePhotos.Tous.affiche(false, 50, 100))
        assertEquals(true, SourcePhotos.Conversations.affiche(false, 50, 100))
        assertEquals(false, SourcePhotos.Conversations.affiche(true, 101, 100))
    }

    @Test
    fun sources() {
        val fils = listOf(false, true, false)
        assertEquals(listOf(false, false), fils.filter(SourcePhotos.Conversations::accepte))
        assertEquals(listOf(true), fils.filter(SourcePhotos.Canaux::accepte))
        assertEquals(fils, fils.filter(SourcePhotos.Tous::accepte))
    }
}
