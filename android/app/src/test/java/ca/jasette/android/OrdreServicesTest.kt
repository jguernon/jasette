package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Test

/** The same test cases as `ordre_des_services` in src/main.rs (desktop). */
class OrdreServicesTest {
    private fun cles(l: List<Service>) = l.map { it.cle }

    @Test
    fun ordreParDefaut() {
        assertEquals(Service.entries.toList(), Service.ordonnes(emptyList()))
        // Among the present services, with no chosen order: their own order.
        assertEquals(Service.LOCAUX, Service.ordonnes(emptyList(), Service.LOCAUX))
    }

    @Test
    fun ordreChoisiNomInconnuEtRepete() {
        val l = Service.ordonnes(listOf("signal", "inconnu", "google", "signal", "x"))
        assertEquals(12, l.size)
        assertEquals(listOf("signal", "google", "x", "messenger"), cles(l.take(4)))
        assertEquals(Service.IMESSAGE, l.last())
    }

    @Test
    fun nouveauServiceALaFin() {
        // A full order saved before LinkedIn and iMessage: they go to the end.
        val sans = Service.entries.reversed().filter { it != Service.LINKEDIN && it != Service.IMESSAGE }.map { it.cle }
        val l = Service.ordonnes(sans)
        assertEquals(Service.REDDIT, l.first())
        assertEquals(listOf(Service.LINKEDIN, Service.IMESSAGE), l.takeLast(2))
    }

    @Test
    fun seulementParmiLesPresents() {
        val l = Service.ordonnes(listOf("whatsapp", "instagram", "google"), Service.LOCAUX)
        assertEquals(listOf(Service.INSTAGRAM, Service.GOOGLE, Service.MESSENGER), l)
    }
}
