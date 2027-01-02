package ca.jasette.android

import android.app.Application
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ReactionDoubleTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    @Test fun choixIndependantEtSynchronise() {
        Marques.charger(ctx)
        Marques.choisirEmojiRapide("m:1", "👍")
        assertNull(Marques.reactionParDefaut("m:1"))
        Marques.choisirReaction("m:1", "🥰")
        Marques.charger(ctx)
        assertEquals("🥰", Marques.reactionParDefaut("m:1"))
        assertNull(Marques.reactionParDefaut("m:2"))
        assertEquals("👍", Marques.emojiRapide("m:1"))
        val trames = mutableListOf<JSONObject>()
        Marques.brancher("test") { trames.add(it) }
        Marques.recu(JSONObject("""{"version":0}"""))
        val choix = trames.last().getJSONObject("marques")
        assertEquals("🥰", choix.getJSONObject("emojis").getString("@double:m:1"))
        Marques.recu(choix.put("version", 1))
        Marques.recu(JSONObject("""{"version":2,"emojis":{"m:1":"👍","@double:m:1":"🔥"}}"""))
        assertEquals("🔥", Marques.reactionParDefaut("m:1"))
        Marques.choisirReaction("m:1", null)
        assertNull(Marques.reactionParDefaut("m:1"))
        assertEquals("👍", Marques.emojiRapide("m:1"))
        Marques.choisirReaction("m:1", "😂")
        Marques.oublier("m:1")
        assertNull(Marques.reactionParDefaut("m:1"))
    }

    @Test fun reactionSmsLocaleEtPrivee() {
        Marques.charger(ctx)
        Marques.choisirReaction("sms-12", "😂")
        Marques.choisirReaction("m:3", "🔥")
        Marques.charger(ctx)
        assertEquals("😂", Marques.reactionParDefaut("sms-12"))
        val trames = mutableListOf<JSONObject>()
        Marques.brancher("test") { trames.add(it) }
        Marques.recu(JSONObject("""{"version":0}"""))
        val choix = trames.last().getJSONObject("marques")
        assertFalse(choix.toString().contains("sms-12"))
        Marques.recu(choix.put("version", 1))
        Marques.recu(JSONObject("""{"version":2,"emojis":{"@double:sms-12":"🔥","@double:sms-13":"👍"}}"""))
        assertEquals("😂", Marques.reactionParDefaut("sms-12"))
        assertNull(Marques.reactionParDefaut("sms-13"))
        Marques.oublier("sms-12")
        assertNull(Marques.reactionParDefaut("sms-12"))
    }

    @Test fun respecterLePont() {
        Marques.charger(ctx)
        for (id in listOf("g:1", "f:2")) {
            Marques.choisirReaction(id, "🔥")
            assertNull(Marques.reactionParDefaut(id))
        }
        Marques.choisirReaction("g:1", "❤️")
        assertEquals("❤️", Marques.reactionParDefaut("g:1"))
    }
}
