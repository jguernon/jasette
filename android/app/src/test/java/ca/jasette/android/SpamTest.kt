package ca.jasette.android

import android.app.Application
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** Per-conversation spam (Spam.kt, `spam` mark, PROTOCOLE.md §5.5). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class SpamTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    private fun conv(id: String, group: Boolean = false, large: Boolean = false, unread: Boolean = true) = Conv(
        id = id, name = id, preview = "Gagnez un iPhone", fromMe = false, time = 1_000L, unread = unread, group = group,
        rcs = false, color = "", members = emptyList(), readOnly = false, archived = false, e2ee = false, number = "",
        large = large,
    )

    @Test
    fun smsLocauxExclusDuVidage() {
        val local = conv("sms-42")
        val distant = conv("123")
        val (oui, non) = aViderSpam(listOf(local, distant))
        assertEquals(listOf(distant), oui)
        assertEquals(listOf(local), non)
    }

    @Test
    fun ouvrirSmsSansEnvoyer() {
        val c = conv("sms-42").copy(number = "+15145551234")
        val paquet = "com.seca.messages"
        val intent = checkNotNull(ca.jasette.android.ui.intentionSms(c, paquet))
        assertEquals(android.content.Intent.ACTION_SENDTO, intent.action)
        assertEquals(paquet, intent.getPackage())
        assertEquals("smsto", intent.data?.scheme)
        assertEquals(c.number, intent.data?.schemeSpecificPart)
        assertTrue(intent.extras == null)
        assertTrue(ca.jasette.android.ui.intentionSms(c.copy(group = true), paquet) == null)
        for (numero in listOf("", "BANQUE", "123;456", "123?body=test")) {
            assertTrue(ca.jasette.android.ui.intentionSms(c.copy(number = numero), paquet) == null)
        }
    }

    /** « Envoyer STOP »: only a one-to-one Google Messages conversation. */
    @Test
    fun stopSeulementGoogleADeux() {
        assertTrue(stopOffert(conv("15145551234")))
        assertFalse(stopOffert(conv("15145551234", group = true)))
        assertFalse(stopOffert(conv("m:42")))
        assertFalse(stopOffert(conv("w:5551@s.whatsapp.net")))
        assertFalse(stopOffert(conv("s:+15145551234")))
        assertFalse(stopOffert(conv("t:9", large = true)))
    }

    /** « Tout vider »: only Google, Messenger and Instagram. */
    @Test
    fun viderSelonService() {
        val (oui, non) = aViderSpam(listOf(conv("123"), conv("m:1"), conv("i:2"), conv("w:3"), conv("t:4")))
        assertEquals(listOf("123", "m:1", "i:2"), oui.map { it.id })
        assertEquals(listOf("w:3", "t:4"), non.map { it.id })
    }

    /** The filter: never a notification for spam, even without a mute and for a new message. */
    @Test
    fun filtreNotification() {
        val spam = mapOf("123" to 5L)
        assertFalse(notificationPermiseDans(spam, mapOf("123" to 0L), "123", 1_000L))
        assertFalse(notificationPermiseDans(spam, emptyMap(), "123", Long.MAX_VALUE))
        assertTrue(notificationPermiseDans(spam, emptyMap(), "m:1", 1_000L))
        assertEquals(mapOf("a" to 1L), nettoyerSpam(mapOf("a" to 1L, "" to 2L, "b" to -1L)))
        assertEquals(mapOf("a" to 3L), lireSpam(JSONObject("""{"a":3,"b":"x"}""")))
    }

    private fun trame(spam: String?, version: Int, id: Long? = null): JSONObject {
        val o = JSONObject("""{"head":[],"favoris":[],"epingles":[],"archives":[],"privees":[],"version":$version}""")
        if (spam != null) o.put("spam", JSONObject(spam))
        if (id != null) o.put("id", id)
        return o
    }

    /** Mark (endless mute, out of Head/favorites/pinned, out of the inbox), sync, « Ce n'est pas du spam ». */
    @Test
    fun marquerSynchroniserBoite() {
        Marques.charger(ctx)
        val envoyees = ArrayList<JSONObject>()
        var version = 3
        Marques.brancher("empreinte") { envoyees += it; true }
        Marques.recu(trame("{}", version))
        // The server accepts everything sent, and sends it back (like recevoirMarques).
        fun accepter(): JSONObject {
            var dernier = envoyees.last().getJSONObject("marques")
            var vus = -1
            while (vus != envoyees.size) {
                vus = envoyees.size
                dernier = envoyees.last().getJSONObject("marques")
                version++
                Marques.recu(JSONObject(dernier.toString()).put("version", version))
            }
            return dernier
        }
        Depot.convs.clear()
        Depot.convs.addAll(listOf(conv("15145550000"), conv("m:1")))
        Marques.basculerFavori("15145550000")
        Marques.basculerHead("15145550000")
        Marques.basculerEpingle("15145550000")
        accepter()
        assertTrue(Marques.estFavori("15145550000"))

        Marques.marquerSpam("15145550000", 42L)
        assertFalse(Marques.estFavori("15145550000"))
        assertFalse(Marques.estDansHead("15145550000"))
        assertFalse(Marques.estEpinglee("15145550000"))
        var m = accepter()
        assertEquals(42L, m.getJSONObject("spam").getLong("15145550000"))
        assertEquals(0L, m.getJSONObject("sourdine").getLong("15145550000"))
        assertEquals(0, m.getJSONArray("favoris").length())
        // Out of the inbox and its unread; in the Spam folder; no notification.
        assertEquals(listOf("m:1"), Depot.boite.map { it.id })
        assertEquals(listOf("15145550000"), Spam.liste.map { it.id })
        assertFalse(notificationPermise("15145550000"))
        assertTrue(notificationPermise("m:1"))
        // Kept on disk.
        Marques.charger(ctx)
        assertTrue(Marques.estSpam("15145550000"))
        Marques.brancher("empreinte") { envoyees += it; true }
        Marques.recu(JSONObject(m.toString()).put("version", version))
        // A server older than spam: ours stays.
        Marques.recu(JSONObject(m.toString()).put("version", version).apply { remove("spam") })
        assertTrue(Marques.estSpam("15145550000"))
        // Received from another device.
        version++
        Marques.recu(JSONObject(m.toString()).put("version", version).put("spam", JSONObject("""{"15145550000":42,"m:1":7}""")))
        assertTrue(Marques.estSpam("m:1"))
        assertTrue(Depot.boite.isEmpty())
        // « Ce n'est pas du spam »: the key goes, and so does the mute set with it.
        Marques.pasSpam("15145550000")
        m = accepter()
        assertFalse(m.getJSONObject("spam").has("15145550000"))
        assertTrue(m.getJSONObject("spam").has("m:1"))
        assertFalse(Marques.enSourdine("15145550000"))
        assertTrue(notificationPermise("15145550000"))
        assertEquals(listOf("15145550000"), Depot.boite.map { it.id })
        Marques.pasSpam("m:1")
        Depot.convs.clear()
        Marques.brancher(null, null)
    }
}
