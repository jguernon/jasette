package ca.jasette.android

import ca.jasette.android.ui.portraitTiktok
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** TikTok (experimental): what is offered, and what the login window reads. */
class TikTokTest {
    @Test
    fun service() {
        val s = Service.TIKTOK
        assertEquals(s, Service.de("o:0:1:111:222"))
        assertEquals(s, Service.deCle("tiktok"))
        // A person found, and a conversation that waits for its first message.
        for (id in listOf("o:7000000000000000077", "o:nouveau:7000000000000000077")) assertEquals(s, Service.de(id))
        assertTrue(s.experimental && s.photosSeulement && s.fichiers && s.reactions && s.repondable && s.cherchePersonnes)
        assertFalse(s.archiveNatif || s.creeGroupes || s.modifieMessages || s.retireMessages || ChoixNouveau.creeGroupes(s, false))
        for (c in listOf("edit", "delete", "archive", "typing", "accept", "ignore")) assertFalse(c, s.accepte(c))
        for (c in listOf("send", "send_media", "react", "read", "messages", "new", "search")) assertTrue(c, s.accepte(c))
    }

    @Test
    fun portrait() {
        assertEquals(
            mapOf("jasette_wid" to "7300000000000000001", "jasette_region" to "CA", "jasette_langue" to "fr-CA"),
            portraitTiktok("""{"langue":"fr-CA","wid":"7300000000000000001","region":"CA","fuseau":"","autre":"x"}"""),
        )
        assertEquals(emptyMap<String, String>(), portraitTiktok(""))
        assertEquals(emptyMap<String, String>(), portraitTiktok("""{"wid":7}"""))
    }
}
