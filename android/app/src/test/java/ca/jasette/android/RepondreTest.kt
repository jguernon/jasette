package ca.jasette.android

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** « Répondre »: which services take `reply_to`, and its id goes unprefixed like the conversation. */
class RepondreTest {
    @Test
    fun servicesRepondables() {
        val oui = setOf(
            Service.GOOGLE, Service.MESSENGER, Service.INSTAGRAM, Service.THREADS, Service.WHATSAPP, Service.SIGNAL, Service.X,
            Service.TELEGRAM, Service.DISCORD, Service.MATRIX, Service.REDDIT, Service.TIKTOK, Service.LINKEDIN, Service.SLACK,
            Service.GROUPME, Service.MASTODON, Service.XMPP, Service.ZULIP,
        )
        for (s in Service.entries) assertEquals(s.name, s in oui, s.repondable)
        assertFalse(Service.BLUESKY.repondable)
        assertFalse(Service.CLAUDE.repondable)
    }

    @Test
    fun replyToDeprefixe() {
        val v = JSONObject().put("cmd", "send").put("conv", "w:123@s.whatsapp.net").put("text", "oui").put("reply_to", "w:ABCDEF")
        assertEquals(Service.WHATSAPP, deprefixerMeta(v))
        assertEquals("123@s.whatsapp.net", v.getString("conv"))
        assertEquals("ABCDEF", v.getString("reply_to"))
        // Google: no prefix, nothing touched.
        val g = JSONObject().put("cmd", "send").put("conv", "42").put("reply_to", "99")
        assertEquals(null, deprefixerMeta(g))
        assertTrue(g.getString("reply_to") == "99")
    }
}
