package ca.jasette.android

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import org.json.JSONObject

data class ResultatMessage(val conv: String, val id: String, val texte: String, val date: Long) {
    fun extrait(q: String): String {
        val debut = (plier(texte).indexOf(plier(q)) - 14).coerceIn(0, texte.length)
        return (if (debut > 0) "…" else "") + texte.drop(debut).take(120).replace('\n', ' ')
    }
}

object RechercheMessages {
    private var requete by mutableStateOf("")
    private var trouves by mutableStateOf<List<ResultatMessage>>(emptyList())
    var cible by mutableStateOf<Pair<ResultatMessage, String>?>(null)

    fun oublierFil(conv: String) {
        trouves = trouves.filterNot { it.conv == conv }
        if (cible?.first?.conv == conv) cible = null
    }

    fun forgetRemoved(conv: String, ids: Set<String>) {
        trouves = trouves.filterNot { it.conv == conv && it.id in ids }
        cible?.first?.let { if (it.conv == conv && it.id in ids) cible = null }
    }

    fun effacer() {
        requete = ""
        trouves = emptyList()
    }

    suspend fun chercher(q: String) {
        effacer()
        val pli = plier(q)
        if (q.codePointCount(0, q.length) < 2 || pli.isEmpty()) return
        delay(300)
        requete = q
        for (s in Depot.services) {
            if (s != Service.GOOGLE && s != Service.CLAUDE && Depot.pret(s)) {
                Depot.commande(s, JSONObject().put("cmd", "search_messages").put("text", q).put("limit", 50))
            }
        }
        // Snapshot on the UI thread, scan the loaded Google and IA messages off it.
        val locaux = Depot.messages.filterKeys {
            val s = Service.de(it)
            (s == Service.GOOGLE || s == Service.CLAUDE) && !Marques.estPrivee(it)
        }
        val resultats = withContext(Dispatchers.Default) {
            locaux.flatMap { (conv, liste) ->
                liste.mapNotNull { m ->
                    ensureActive()
                    if (m.local || !plier(m.text).contains(pli)) null
                    else ResultatMessage(conv, m.id, m.text, m.time)
                }
            }.sortedByDescending { it.date }.take(150)
        }
        if (requete == q) ajouter(resultats)
    }

    fun recevoir(v: JSONObject, service: Service) {
        if (requete.isEmpty() || v.chaine("query") != requete) return
        val items = v.optJSONArray("items") ?: return
        val nouveaux = (0 until minOf(50, items.length())).mapNotNull { i ->
            val m = items.optJSONObject(i) ?: return@mapNotNull null
            val conv = m.chaine("conv")
            val id = m.chaine("id")
            val texte = m.chaine("text")
            if (conv.isEmpty() || id.isEmpty() || texte.isEmpty() || Service.de(conv) != service) null
            else ResultatMessage(conv, id, texte, m.optLong("time"))
        }
        trouves = trouves.filterNot { Service.de(it.conv) == service }
        ajouter(nouveaux)
    }

    private fun ajouter(nouveaux: List<ResultatMessage>) {
        trouves = (trouves + nouveaux).filterNot { Marques.estPrivee(it.conv) }
            .sortedByDescending { it.date }.distinctBy { it.conv to it.id }.take(150)
    }

    fun visibles(q: String, service: Service?, compte: String? = null): List<ResultatMessage> {
        if (q.isEmpty() || requete != q) return emptyList()
        return trouves.filter {
            val s = Service.de(it.conv)
            (service == null || service == s) && (compte == null || numeroCompte(it.conv) == compte) && s in Depot.services &&
                !Marques.estPrivee(it.conv) && !Marques.estEcartee(it.conv)
        }.take(100)
    }
}
