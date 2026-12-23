package ca.jasette.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class PhotosTest {
    @Test
    fun sources() {
        val fils = listOf(false, true, false)
        assertEquals(listOf(false, false), fils.filter(SourcePhotos.Conversations::accepte))
        assertEquals(listOf(true), fils.filter(SourcePhotos.Canaux::accepte))
        assertEquals(fils, fils.filter(SourcePhotos.Tous::accepte))
    }
}
