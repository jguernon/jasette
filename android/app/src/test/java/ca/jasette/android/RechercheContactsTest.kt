package ca.jasette.android

import org.junit.Assert.*
import org.junit.Test

class RechercheContactsTest {
    @Test fun finMemeSansResultat() {
        val recherche = RechercheContacts("test", setOf(Service.WHATSAPP, Service.GOOGLE))
        assertSame(recherche, recherche.reponse("te", Service.WHATSAPP))
        val suite = recherche.reponse("test", Service.GOOGLE)
        assertEquals(setOf(Service.WHATSAPP), suite.attente)
        assertTrue(suite.reponse("test", Service.WHATSAPP).attente.isEmpty())
    }
    @Test fun numeroDirect() {
        for (n in listOf("514 555 0123", "(514) 555-0123", "+1 514 555 0123", "15145550123"))
            assertEquals("+15145550123", numeroWhatsApp(n, "CA"))
        assertEquals("+33612345678", numeroWhatsApp("0033 6 12 34 56 78", "CA"))
        assertEquals("+3312345678", numeroWhatsApp("+3312345678", "CA"))
        for (n in listOf("123", "514+5550123", "abc", "1234567890123456", "123456789@lid"))
            assertNull(numeroWhatsApp(n, "CA"))
    }
}
