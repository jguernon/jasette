package ca.jasette.android

import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class SynchronisationTest {
    private fun JSONArray.messages() = List(length()) { Msg.de(getJSONObject(it)) }

    @Test fun scenariosCommuns() {
        val fichier = checkNotNull(javaClass.getResourceAsStream("/synchronisation.json"))
        val scenarios = JSONArray(fichier.bufferedReader().use { it.readText() })
        assertTrue(scenarios.length() > 0)
        for (i in 0 until scenarios.length()) {
            val s = scenarios.getJSONObject(i)
            val avant = s.getJSONArray("avant").messages()
            val recus = s.getJSONArray("recus").messages()
            for (mode in listOf("page", "copie")) {
                val attendu = (s.optJSONObject("mobile") ?: s).getJSONArray(mode)
                val ids = fusionner(avant, recus, autorite = mode == "page").map { it.id }
                assertEquals("${s.getString("nom")} ($mode)", List(attendu.length()) { attendu.getString(it) }, ids)
            }
        }
    }
}
