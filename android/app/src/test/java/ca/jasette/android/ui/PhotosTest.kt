package ca.jasette.android.ui

import ca.jasette.android.Piece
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
    fun typesEtCache() {
        fun piece(mime: String, nom: String = "") = Piece("id", "", mime, nom, 0, 0, 0)
        val cas = listOf(
            piece("image/jpeg") to TypeMedia.Visuels,
            piece("video/mp4") to TypeMedia.Visuels,
            piece("audio/aac") to TypeMedia.Vocaux,
            piece("application/ogg") to TypeMedia.Vocaux,
            piece("application/octet-stream", "son.opus") to TypeMedia.Vocaux,
            piece("application/pdf") to TypeMedia.Fichiers,
        )
        for ((p, type) in cas) {
            assertEquals(listOf(type), TypeMedia.entries.filter { it.accepte(p) })
            for (source in listOf(SourcePhotos.Canaux, SourcePhotos.Tous)) {
                assertEquals(!p.estImage, source.affiche(true, 99, 100, p.estImage))
                assertEquals(true, source.affiche(true, 101, 100, p.estImage))
            }
        }
    }

    @Test
    fun sources() {
        val fils = listOf(false, true, false)
        assertEquals(listOf(false, false), fils.filter(SourcePhotos.Conversations::accepte))
        assertEquals(listOf(true), fils.filter(SourcePhotos.Canaux::accepte))
        assertEquals(fils, fils.filter(SourcePhotos.Tous::accepte))
    }
}
