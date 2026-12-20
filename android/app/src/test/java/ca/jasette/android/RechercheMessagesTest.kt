package ca.jasette.android

import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class RechercheMessagesTest {
    @Test
    fun plusieursServices() = runBlocking {
        val q = "ecole"
        val s = Service.MESSENGER
        val id = s.prefixe + "a"
        fun recevoir(mot: String) {
            val ev = JSONObject("""{"query":"$mot","items":[
                {"conv":"a","id":"1","text":"École","time":30},
                {"conv":"a","id":"1","text":"École","time":30},
                {"conv":"b","id":"1","text":"École","time":10}
            ]}""")
            prefixerMeta(ev, s)
            RechercheMessages.recevoir(ev, s)
        }
        fun liste() = RechercheMessages.visibles(q, null).map { it.date }
        Depot.messages["sms"] = listOf(Msg.de(JSONObject("""{"conv":"sms","id":"1","text":"ÉCOLE","time":20}""")))
        try {
            RechercheMessages.chercher(q)
            recevoir("ancienne")
            assertEquals(listOf(20L), liste())
            recevoir(q)
            assertEquals(listOf(30L, 20L, 10L), liste())
            assertEquals(listOf(30L, 10L), RechercheMessages.visibles(q, s).map { it.date })
            Marques.privees.add(id)
            assertEquals(listOf(20L, 10L), liste())
            RechercheMessages.chercher("x")
            recevoir(q)
            assertTrue(liste().isEmpty())
        } finally {
            Marques.privees.remove(id)
            Depot.messages.remove("sms")
            RechercheMessages.effacer()
        }
    }
}
