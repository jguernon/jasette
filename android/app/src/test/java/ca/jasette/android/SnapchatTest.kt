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
        // After Zulip in the default order, then only Claude (as on desktop and the server's ordreServices).
        assertEquals(listOf(Service.SNAPCHAT, Service.CLAUDE), Service.entries.takeLast(2))
        assertEquals(Service.CLAUDE, Service.de("y:claude"))
        assertTrue(Service.CLAUDE.serveurSeulement && !Service.CLAUDE.reactions && !Service.CLAUDE.fichiers)
    }

    @Test
    fun commandes() {
        val s = Service.SNAPCHAT
        for (c in listOf("react", "edit", "retirer", "delete", "archive", "create_group", "typing", "note_set", "stories", "ignore")) {
            assertFalse(c, s.accepte(c))
        }
        for (c in listOf("send", "send_media", "read", "conversations", "messages", "new", "search", "accept")) assertTrue(c, s.accepte(c))
        assertFalse(s.reactions || s.creeGroupes || s.modifieMessages || s.retireMessages || s.archiveNatif)
        // « Nouveau message »: friends only, through the bridge's `search`.
        assertTrue(s.nouvelles && s.cherchePersonnes)
        assertEquals("👋 Would like to chat with you · @zoe", Resume.texte("👋 Voudrait discuter avec vous · @zoe", false, anglais = true))
        assertEquals("👋 Voudrait discuter avec vous", Resume.texte("Demande de message", false, anglais = false))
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
