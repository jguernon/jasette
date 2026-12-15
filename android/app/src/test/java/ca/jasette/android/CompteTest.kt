package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CompteTest {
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
}
