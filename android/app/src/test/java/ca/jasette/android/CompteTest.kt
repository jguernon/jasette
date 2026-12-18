package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CompteTest {
    @Test
    fun sourceIaEtNomIndependants() {
        val eero = Conv.de(org.json.JSONObject("""{"id":"y:eero","name":"Eero","source_ia":"chatgpt"}"""))
        assertEquals("Eero", eero.name)
        assertEquals("chatgpt", Conv.de(eero.json()).sourceIa)
        assertNull(ca.jasette.android.ui.Ia.deConv("y:wait-for-me"))
        assertEquals(ca.jasette.android.ui.Ia.CLAUDE, ca.jasette.android.ui.Ia.deConv("y:claude"))
    }

    @Test
    fun adresse() {
        assertEquals("@zoe:matrix.org", adresseCompte("", "@zoe:matrix.org"))
        assertEquals("zoe@x.ca · x.zulipchat.com", adresseCompte("zoe@x.ca · x.zulipchat.com", "8"))
        assertNull(adresseCompte("", "123456"))
    }

    @Test
    fun ligne() {
        assertEquals("Zoé · @zoe:matrix.org", ligneCompte("Zoé", "@zoe:matrix.org"))
        assertEquals("zoe@jabber.org", ligneCompte("zoe", "zoe@jabber.org"))
        assertEquals("Zoé", ligneCompte("Zoé", null))
        assertNull(ligneCompte(null, null))
    }

    /** The `comptes` event, its ids prefixed by the service or not; and whose a typed address is. */
    @Test
    fun plusieursComptes() {
        val v = org.json.JSONObject(
            """{"ev":"comptes","items":[{"id":"e:1","name":"Zoé","address":"@zoe:un","state":"ready"},
               {"id":"2","name":"zed","address":"@zed:deux","state":"unpaired","needs_key":true}]}""",
        )
        val l = CompteServ.lire(v, "e:")
        assertEquals(listOf("1", "2"), l.map { it.id })
        assertEquals(listOf(Etat.PRET, Etat.NON_ASSOCIE), l.map { it.etat })
        assertEquals(listOf(false, true), l.map { it.besoinCle })
        assertEquals("@jo:matrix.org", Ouverts.adressePour(l[0], "@jo:matrix.org"))
        assertEquals("2~@jo:matrix.org", Ouverts.adressePour(l[1], "@jo:matrix.org"))
    }
}
