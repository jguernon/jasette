package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CitationTest {
    @Test fun formes() {
        val (a, r) = citation("↪ « T'iras voir »\nC'est stressant")!!
        assertEquals(Citation(null, false, "T'iras voir"), a)
        assertEquals("C'est stressant", r)
        assertEquals(Citation("Alice", false, "on se voit ?"), citation("↪ Alice : on se voit ?\noui")!!.first)
        assertEquals(Citation(null, true, "📷 Photo"), citation("↪ Vous : 📷 Photo\nbelle")!!.first)
        assertNull(citation("↪ Alice : seule ligne"))
        assertNull(citation("bonjour\n↪ x"))
    }

    @Test fun auteurRetrouve() {
        fun msg(id: String, t: String, moi: Boolean) = Msg(id = id, conv = "m:1", text = t, media = "", fromMe = moi, sender = if (moi) "" else "Alex", time = id.toLong(), status = "", kind = "", tmpId = "", attachments = emptyList(), reactions = emptyList())
        val avant = listOf(msg("1", "T'iras voir sur jasette.net la section", true), msg("2", "Salut", false))
        assertEquals("1", auteurCite(Citation(null, false, "T'iras voir sur jasette.net…"), avant)?.id)
        assertNull(auteurCite(Citation(null, false, "rien de tel"), avant))
    }
}
