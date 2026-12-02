package ca.jasette.android

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip: ids, capabilities, logins (Ouverts.kt). */
class OuvertsTest {
    @Test
    fun prefixesEtIdsOpaques() {
        assertEquals(Service.SLACK, Service.de("k:T0123:C0789"))
        assertEquals(Service.GROUPME, Service.de("g:u456"))
        assertEquals(Service.IRC, Service.de("c:libera/#go-nuts"))
        assertEquals(Service.MATRIX, Service.de("e:!abc:matrix.org"))
        assertEquals(Service.MASTODON, Service.de("f:nouveau:12,34"))
        assertEquals(Service.XMPP, Service.de("j:go@conference.example.org/nick"))
        assertEquals(Service.ZULIP, Service.de("z:t12:bonjour: le monde"))
        for (s in listOf(Service.SLACK, Service.GROUPME, Service.IRC, Service.MATRIX, Service.MASTODON, Service.XMPP, Service.ZULIP)) {
            assertEquals(s, Service.deCle(s.cle))
            assertTrue(s.serveurSeulement)
        }
        // Prefixes are all distinct, and none is the start of another.
        val p = Service.entries.map { it.prefixe }.filter { it.isNotEmpty() }
        assertEquals(p.size, p.toSet().size)
    }

    @Test
    fun deprefixerSeulementLePremier() {
        // The part after the prefix keeps its own ':' and '/'.
        val v = JSONObject().put("cmd", "edit").put("conv", "z:t12:a:b").put("id", "z:9876")
        assertEquals(Service.ZULIP, deprefixerMeta(v))
        assertEquals("t12:a:b", v.getString("conv"))
        assertEquals("9876", v.getString("id"))
        val m = JSONObject().put("cmd", "quitter_salon").put("conv", "e:!r:matrix.org")
        assertEquals(Service.MATRIX, deprefixerMeta(m))
        assertEquals("!r:matrix.org", m.getString("conv"))
        // An IRC channel whose name starts like a prefix: only the service's prefix goes.
        val i = JSONObject().put("conv", "c:c:net/#k:x")
        assertEquals(Service.IRC, deprefixerMeta(i))
        assertEquals("c:net/#k:x", i.getString("conv"))
    }

    @Test
    fun prefixerLesResultatsDeRecherche() {
        val v = JSONObject().put("ev", "salons").put("req", "r1").put(
            "items",
            JSONArray().put(JSONObject().put("id", "libera/#go").put("parent", "n:libera")),
        )
        prefixerMeta(v, Service.IRC)
        val o = v.getJSONArray("items").getJSONObject(0)
        assertEquals("c:libera/#go", o.getString("id"))
        // The parent stays unprefixed (like Conv.parent); `req` untouched.
        assertEquals("n:libera", o.getString("parent"))
        assertEquals("r1", v.getString("req"))
        assertEquals("libera/#go", Salon.de(o, Service.IRC.prefixe).id)
    }

    @Test
    fun capacites() {
        // Edit / remove one's own messages (SALONS.md §7).
        assertTrue(Service.SLACK.modifieMessages && Service.SLACK.retireMessages)
        assertFalse(Service.GROUPME.modifieMessages)
        assertTrue(Service.GROUPME.retireMessages)
        assertFalse(Service.IRC.modifieMessages)
        assertTrue(Service.IRC.retireMessages)
        for (s in listOf(Service.MATRIX, Service.MASTODON, Service.XMPP, Service.ZULIP)) {
            assertTrue(s.cle, s.modifieMessages && s.retireMessages)
        }
        assertFalse(Service.WHATSAPP.modifieMessages || Service.WHATSAPP.retireMessages)
        // No conversation started from Slack or GroupMe; groups only on Mastodon and Zulip.
        assertFalse(Service.SLACK.nouvelles)
        assertFalse(Service.GROUPME.nouvelles)
        assertTrue(Service.IRC.nouvelles && Service.MATRIX.nouvelles)
        assertEquals(
            listOf(Service.MASTODON, Service.ZULIP),
            listOf(Service.SLACK, Service.GROUPME, Service.IRC, Service.MATRIX, Service.MASTODON, Service.XMPP, Service.ZULIP).filter { it.creeGroupes },
        )
        // GroupMe and Mastodon: ❤️ only.
        assertEquals(listOf("❤️"), Service.GROUPME.emojisReaction)
        assertNull(Service.SLACK.emojisReaction)
        // The directory: IRC, Matrix, XMPP, Zulip, Telegram; WhatsApp by invite link only
        // (not Slack, not Mastodon, not Discord).
        assertEquals(
            setOf(Service.IRC, Service.MATRIX, Service.XMPP, Service.ZULIP, Service.TELEGRAM, Service.WHATSAPP),
            Service.entries.filter { it.annuaire }.toSet(),
        )
        assertEquals(
            setOf(Service.IRC, Service.MATRIX, Service.XMPP, Service.ZULIP, Service.TELEGRAM),
            Service.entries.filter { it.rechercheSalons }.toSet(),
        )
        assertFalse(Service.WHATSAPP.salonsQuittables)
        assertTrue(Service.TELEGRAM.salonsQuittables)
        assertFalse(Service.IRC.accepte("send_media"))
        assertFalse(Service.ZULIP.accepte("archive"))
    }

    @Test
    fun adressesTapees() {
        assertEquals(listOf(Service.MATRIX), Ouverts.adressesDirectes("@jo:matrix.org"))
        assertEquals(listOf(Service.MASTODON), Ouverts.adressesDirectes("@jo@mastodon.social"))
        assertEquals(listOf(Service.XMPP, Service.ZULIP), Ouverts.adressesDirectes("jo@example.org"))
        assertEquals(listOf(Service.IRC), Ouverts.adressesDirectes("libera/jo"))
        assertEquals(emptyList<Service>(), Ouverts.adressesDirectes("Jo Tremblay"))
    }

    @Test
    fun mastodon() {
        val a = "https://mastodon.social/oauth/authorize?client_id=x"
        assertEquals("abc", Ouverts.codeMastodon("https://mastodon.social/oauth/authorize/native?code=abc", a))
        // Another host, http, or another page: no code.
        assertNull(Ouverts.codeMastodon("https://evil.example/oauth/authorize/native?code=abc", a))
        assertNull(Ouverts.codeMastodon("http://mastodon.social/oauth/authorize/native?code=abc", a))
        assertNull(Ouverts.codeMastodon("https://mastodon.social/oauth/authorize?code=abc", a))
        assertEquals("mastodon.social", Ouverts.instanceDe(" https://Mastodon.social/about "))
        assertEquals("piaille.fr", Ouverts.instanceDe("@jo@piaille.fr"))
    }

    @Test
    fun matrixSso() {
        assertEquals("tok en", Ouverts.jetonSso(Ouverts.RETOUR_SSO + "?loginToken=tok%20en"))
        assertNull(Ouverts.jetonSso("https://matrix.org/?loginToken=x"))
        assertNull(Ouverts.jetonSso(Ouverts.RETOUR_SSO))
    }

    @Test
    fun reseauIrc() {
        val preset = FormReseau("libera", "libera", "", "", 6697, true, "jo", "jo_", "jo", "secret", "").json()
        assertEquals("libera", preset.getString("preset"))
        assertEquals("jo_", preset.getString("alt_nick"))
        assertEquals("secret", preset.getString("sasl_password"))
        assertFalse(preset.has("host"))
        val autre = FormReseau("", "maison", "Maison", "irc.example.org", 6667, false, "jo", "", "", "", "pw").json()
        assertEquals("irc.example.org", autre.getString("host"))
        assertEquals(6667, autre.getInt("port"))
        assertFalse(autre.getBoolean("tls"))
        assertEquals("pw", autre.getString("server_password"))
        assertFalse(autre.has("sasl_user"))
        assertEquals("irc-example-org", FormReseau.idDe("irc.example.org"))
        val r = ReseauIrc.de(JSONObject().put("id", "c:oftc").put("name", "OFTC").put("state", "connecte"), "c:")
        assertEquals("oftc", r.id)
    }

    @Test
    fun messageModifie() {
        val m = Msg.de(JSONObject().put("id", "1").put("conv", "e:!r:x").put("text", "allo").put("edited", true))
        assertTrue(m.edited)
        assertTrue(Msg.de(m.json()).edited)
        val c = Conv.de(JSONObject().put("id", "c:libera/#go").put("topic", "Le Go"))
        assertEquals("Le Go", Conv.de(c.json()).topic)
    }

    @Test
    fun systemeEtTraductions() {
        assertEquals("🔒 Message chiffré illisible (clé manquante)", texteSysteme("undecryptable"))
        assertEquals("🔒 message chiffré (OMEMO non pris en charge)", texteSysteme("omemo_unsupported"))
        assertEquals("🔒 Encrypted message, unreadable (missing key)", traduirePontEn("🔒 Message chiffré illisible (clé manquante)"))
        assertEquals("Bob changed the topic: Go 1.25", traduirePontEn("Bob a changé le sujet : Go 1.25", service = true))
        assertEquals("op kicked you from #go (spam)", traduirePontEn("op vous a expulsé de #go (spam)", service = true))
    }
}
