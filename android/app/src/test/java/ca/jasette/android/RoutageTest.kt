package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Other servers (ServeursAutres.kt): who serves which service, routes, storage. */
class RoutageTest {
    private fun serveur(n: Int, offerts: List<String>, routes: List<String>, nouveau: Boolean = false) = AutreServeur(
        ConfigServeur("mac$n.local:4780$n", n.toString().repeat(64), "jeton$n", "Pixel"),
        "mac$n", offerts, routes, nouveau,
    )

    private val mac = serveur(1, listOf("imessage", "whatsapp"), listOf("imessage"))
    private val pc = serveur(2, listOf("whatsapp", "signal"), listOf("whatsapp"))

    @Test
    fun prefixeImessage() {
        assertEquals(Service.IMESSAGE, Service.de("a:+15145551234"))
        assertEquals(Service.IMESSAGE, Service.deCle("imessage"))
        assertEquals(Service.GOOGLE, Service.de("123"))
        assertEquals(Service.WHATSAPP, Service.de("w:1514@s.whatsapp.net"))
    }

    @Test
    fun idVersServeur() {
        val autres = listOf(mac, pc)
        assertEquals(mac.id, Routage.serveurDeConv("a:chat42", autres)?.id)
        assertEquals(pc.id, Routage.serveurDeConv("w:1514@s.whatsapp.net", autres)?.id)
        // Not routed: the main server.
        assertNull(Routage.serveurDeConv("s:abc", autres))
        assertNull(Routage.serveurDeConv("m:123", autres))
        assertNull(Routage.serveurDeConv("123", autres))
        assertNull(Routage.serveurDeConv("a:chat42", emptyList()))
    }

    @Test
    fun routeSansOffreRevientAuPrincipal() {
        // Routed but no longer advertised: back to the main server.
        val parti = mac.copy(offerts = listOf("whatsapp"))
        assertNull(Routage.serveurDe(Service.IMESSAGE, listOf(parti)))
    }

    @Test
    fun unSeulServeurParService() {
        // Checking WhatsApp on the Mac unchecks it on the PC.
        val l = Routage.router(listOf(mac, pc), mac.id, "whatsapp", true)
        assertEquals(listOf("imessage", "whatsapp"), l[0].routes)
        assertEquals(emptyList<String>(), l[1].routes)
        assertEquals(mac.id, Routage.serveurDe(Service.WHATSAPP, l)?.id)
        // Unchecking: only on that server, the others don't change.
        val l2 = Routage.router(l, mac.id, "imessage", false)
        assertEquals(listOf("whatsapp"), l2[0].routes)
        assertEquals(emptyList<String>(), l2[1].routes)
        // Unchecking a service routed elsewhere changes nothing there.
        val l3 = Routage.router(listOf(mac, pc), mac.id, "whatsapp", false)
        assertEquals(listOf("whatsapp"), l3[1].routes)
        // Checking twice: no duplicate.
        assertEquals(listOf("imessage"), Routage.router(listOf(mac), mac.id, "imessage", true)[0].routes)
    }

    @Test
    fun routesPrecochees() {
        val principal = listOf("google", "messenger", "instagram", "whatsapp")
        // The Mac offers iMessage (not on the main server) and WhatsApp (already there).
        assertEquals(listOf("imessage"), Routage.routesInitiales(listOf("imessage", "whatsapp", "inconnu"), principal, emptyList()))
        // Already served by another extra server: not pre-checked.
        assertEquals(listOf("signal"), Routage.routesInitiales(listOf("imessage", "signal"), principal, listOf(mac)))
    }

    @Test
    fun servicesVisiblesFusionnes() {
        val base = Service.LOCAUX + Service.WHATSAPP
        val v = Routage.servicesVisibles(base, listOf(mac))
        assertEquals(listOf(Service.GOOGLE, Service.MESSENGER, Service.INSTAGRAM, Service.WHATSAPP, Service.IMESSAGE), v)
        // Without other servers, iMessage is never there.
        assertFalse(Service.IMESSAGE in Routage.servicesVisibles(base, emptyList()))
        assertEquals(listOf(Service.WHATSAPP, Service.IMESSAGE), Routage.routables(mac))
    }

    @Test
    fun capacitesImessage() {
        for (c in listOf("typing", "read", "react", "edit", "unsend", "delete", "create_group", "archive")) {
            assertFalse(c, Service.IMESSAGE.accepte(c))
            assertTrue(c, Service.WHATSAPP.accepte(c))
        }
        for (c in listOf("send", "send_media", "messages", "download", "search_messages", "conversations", "new", "search")) {
            assertTrue(c, Service.IMESSAGE.accepte(c))
        }
        assertFalse(Service.IMESSAGE.reactions)
        assertTrue(Service.IMESSAGE.serveurSeulement)
    }

    @Test
    fun stockageAllerRetour() {
        val l = listOf(mac, pc.copy(nouveau = true))
        val relu = AutreServeur.lireJson(AutreServeur.ecrireJson(l))
        assertEquals(l, relu)
        // An unreadable or incomplete entry is skipped; duplicates by fingerprint too.
        val abime = """[{"adresse":"x","empreinte":"court","jeton":"j"},${mac.json()},${mac.json()}]"""
        assertEquals(listOf(mac), AutreServeur.lireJson(abime))
        assertEquals(emptyList<AutreServeur>(), AutreServeur.lireJson("pas du json"))
        // Never the token in toString.
        assertFalse(mac.toString().contains("jeton1"))
    }

    @Test
    fun nomParDefaut() {
        assertEquals("mac.local", Routage.nomParDefaut("mac.local:47801"))
        assertEquals("192.168.1.5", Routage.nomParDefaut("192.168.1.5"))
        assertEquals("fe80::1", Routage.nomParDefaut("[fe80::1]:47800"))
    }
}
