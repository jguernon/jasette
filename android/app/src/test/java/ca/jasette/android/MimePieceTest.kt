package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MimePieceTest {
    @Test
    fun normaliserMime() {
        assertEquals("image/jpeg", Piece.normaliserMime("image/JPG", "IMG_0001.JPG"))
        assertEquals("image/jpeg", Piece.normaliserMime("image/jpg", ""))
        assertEquals("image/jpeg", Piece.normaliserMime("Image/JPEG; name=IMG_0001.JPG", ""))
        assertEquals("image/jpeg", Piece.normaliserMime("application/octet-stream", "IMG_0001.JPG"))
        assertEquals("image/heic", Piece.normaliserMime("", "IMG_0002.HEIC"))
        assertEquals("video/quicktime", Piece.normaliserMime("", "clip.MOV"))
        assertEquals("application/octet-stream", Piece.normaliserMime("application/octet-stream", "notes.pdf"))
        assertEquals("image/png", Piece.normaliserMime("image/png", "x.jpg"))
    }

    @Test
    fun photoIphoneEstUneImage() {
        val o = org.json.JSONObject().put("media_id", "m").put("key", "").put("mime", "image/JPG").put("name", "IMG_0001.JPG")
        assertTrue(Piece.de(o).estImage)
    }
}
