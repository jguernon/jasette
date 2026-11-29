package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Snapchat (experimental): what is offered, the bilingual texts, the order. */
class SnapchatTest {
    @Test
    fun service() {
        assertEquals(Service.SNAPCHAT, Service.de("p:0f8e-uuid"))
        assertEquals(Service.SNAPCHAT, Service.deCle("snapchat"))
        assertTrue(Service.SNAPCHAT.serveurSeulement && Service.SNAPCHAT.experimental)
        // Right after Instagram in the default order (as on desktop and the server).
        val l = Service.entries.toList()
        assertEquals(Service.SNAPCHAT, l[l.indexOf(Service.INSTAGRAM) + 1])
    }

    @Test
    fun commandes() {
        val s = Service.SNAPCHAT
        for (c in listOf("react", "edit", "retirer", "delete", "archive", "create_group", "new", "typing", "note_set", "stories")) {
            assertFalse(c, s.accepte(c))
        }
        for (c in listOf("send", "send_media", "read", "conversations", "messages")) assertTrue(c, s.accepte(c))
        assertFalse(s.reactions || s.creeGroupes || s.nouvelles || s.modifieMessages || s.retireMessages || s.archiveNatif)
        assertTrue(Snapchat.photoPermise("image/jpeg") && Snapchat.photoPermise("image/png"))
        assertFalse(Snapchat.photoPermise("image/webp") || Snapchat.photoPermise("video/mp4"))
    }

    @Test
    fun moities() {
        val t = "Snapchat est déjà ouvert. / Snapchat is already open."
        assertEquals("Snapchat est déjà ouvert.", Snapchat.moitie(t, false))
        assertEquals("Snapchat is already open.", Snapchat.moitie(t, true))
        assertEquals("sans barre", Snapchat.moitie("sans barre", true))
    }
}
