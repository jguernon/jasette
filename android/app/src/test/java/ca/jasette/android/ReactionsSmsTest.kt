package ca.jasette.android

import org.junit.Assert.*
import org.junit.Test

class ReactionsSmsTest {
    private fun msg(i: Long, texte: String, moi: Boolean = false) = Msg(
        SmsJson.idSms(i), "sms-12", texte, "", moi, if (moi) "" else "Alex", i,
        if (moi) "OUTGOING_COMPLETE" else "INCOMING_COMPLETE", "", "", emptyList(), emptyList(),
    )

    @Test fun formatsEtRetraits() {
        val texte = "Salut “Zoé”\nÀ bientôt!"
        for (emoji in listOf("👍", "❤️", "👎", "😂", "‼️", "❓", "🎉", "👩🏽‍💻", "🇨🇦")) {
            val ajout = ReactionsSms.encoder(texte, emoji, false)!!
            val retrait = ReactionsSms.encoder(texte, emoji, true)!!
            assertEquals(ReactionsSms.Action(emoji, texte, false), ReactionsSms.decoder(ajout))
            val bruts = listOf(msg(1, texte), msg(2, ajout, true))
            val cible = ReactionsSms.regrouper(bruts).messages.single()
            assertEquals(Reaction(emoji, "", true), cible.reactions.single())
            assertEquals(bruts.first(), ReactionsSms.regrouper(bruts + msg(3, retrait, true)).messages.single())
            assertTrue(bruts.first().reactions.isEmpty())
        }
        assertEquals("Liked “OK”", ReactionsSms.encoder("OK", "👍", false))
        assertEquals("Removed a heart from “OK”", ReactionsSms.encoder("OK", "❤️", true))
        assertEquals("Reacted 🔥 to “OK”", ReactionsSms.encoder("OK", "🔥", false))
        assertNull(ReactionsSms.encoder("OK", "texte", false))
    }

    @Test fun formatsRecus() {
        for (s in listOf("Liked \"OK\"", "👍 to “OK”", "\u200a\u200b👍\u200b to “\u200a OK\u200a”\u200a",
            "A aimé « OK »", "A ajouté un « J’aime » à « OK »", "A attribué la mention « J'aime » à « OK »")) {
            assertEquals(s, ReactionsSms.Action("👍", "OK", false), ReactionsSms.decoder(s))
        }
        assertEquals("🐇", ReactionsSms.decoder("A réagi avec 🐇 à « OK »")?.emoji)
        for (s in listOf("Liked this", "Reacted yes to “OK”", "Liked “OK” et toi?", "👍 to “ ”", "Mon ami a aimé « OK »")) {
            assertNull(s, ReactionsSms.decoder(s))
        }
    }

    @Test fun doublonsParFilEtParAuteur() {
        val bruts = listOf(msg(1, "OK"), msg(2, "OK", true), msg(3, "Liked “OK”"),
            msg(4, "Loved “OK”"), msg(5, "Reacted 🔥 to “OK”", true))
        val fil = ReactionsSms.regrouper(bruts)
        assertEquals(setOf("sms.2"), fil.cibles)
        assertEquals("sms.2", fil.originaux["sms.5"])
        assertEquals("🔥 · OK", ReactionsSms.apercu(bruts.last().text))
        assertEquals(bruts.first(), fil.messages.first())
        assertEquals(listOf("❤️", "🔥"), fil.messages.last().reactions.map { it.emoji })
        val retrait = msg(6, "Removed a heart from “OK”")
        assertEquals("🔥", ReactionsSms.regrouper(bruts + retrait).messages.last().reactions.single().emoji)
        val autre = retrait.copy(conv = "sms-35")
        assertEquals(autre, ReactionsSms.regrouper(bruts + autre).messages.last())
    }

    @Test fun citationsOrphelinesEtEchecsRestentVisibles() {
        val original = msg(1, "OK")
        val ajout = msg(2, "Liked “OK”", true)
        val envoi = ajout.copy(id = "tmp", tmpId = "tmp", status = "ENVOI")
        assertEquals(1, ReactionsSms.regrouper(listOf(original, envoi)).messages.size)
        for (bruts in listOf(listOf(ajout), listOf(original, ajout.copy(status = "OUTGOING_FAILED")),
            listOf(original, envoi.copy(status = "ÉCHEC")), listOf(original.copy(id = "mms.1"), ajout),
            listOf(original, ajout.copy(id = "mms.2")), listOf(original.copy(text = "Ok"), ajout),
            listOf(original.copy(status = "OUTGOING_SENDING"), ajout))) {
            assertEquals(bruts, ReactionsSms.regrouper(bruts).messages)
        }
    }
}
