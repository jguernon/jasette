package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Test

/** Which ports a client tries: 47800, then Tailscale Funnel's for a `….ts.net` name without a port. */
class PortsServeurTest {
    @Test
    fun nomTailscaleSansPort() {
        assertEquals(listOf(47800, 443, 8443, 10000), portsAEssayer(" Maison.tail1234.ts.net. "))
    }

    @Test
    fun toutLeResteUnSeulPort() {
        assertEquals(listOf(8443), portsAEssayer("maison.tail1234.ts.net:8443"))
        assertEquals(listOf(47800), portsAEssayer("serveur.maison"))
        assertEquals(listOf(47800), portsAEssayer("100.64.0.1"))
        assertEquals(listOf(47900), portsAEssayer("100.64.0.1:47900"))
        assertEquals(listOf(47800), portsAEssayer("fd7a::1"))
        assertEquals(listOf(47900), portsAEssayer("[fd7a::1]:47900"))
    }

    @Test
    fun nomEnvoyeAuServeur() {
        assertEquals("maison.tail1234.ts.net", nomSni("Maison.tail1234.ts.net."))
        assertEquals("jasette-serveur", nomSni("100.64.0.1"))
        assertEquals("jasette-serveur", nomSni("fd7a::1"))
    }
}
