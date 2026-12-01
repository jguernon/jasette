package ca.jasette.android.ui

import android.os.Handler
import android.os.Looper
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Langue
import ca.jasette.android.Marques
import ca.jasette.android.Service
import ca.jasette.android.t
import org.json.JSONArray
import org.json.JSONObject

/**
 * « Continuité de conversation »: when someone writes, the Jasette server
 * asks Claude what was already said elsewhere (the same person on another
 * network, the same subject with someone else); a band at the top of the
 * conversation shows it, for the user only. « Répondre avec le contexte »
 * puts a draft in the send field; nothing is sent by itself.
 *
 * The work is on the server (serveur/contexte.go), with the Claude API key
 * given in Settings > Jasette Server. Only with a Jasette server.
 */
object Continuite {
    data class Point(val genre: String, val texte: String, val conv: String)
    data class Analyse(val msg: String, val points: List<Point>)

    private val principal = Handler(Looper.getMainLooper())

    /** The server's answer to `etat`: null until known. */
    var actif by mutableStateOf<Boolean?>(null)
        private set
    var cle by mutableStateOf<String?>(null)
        private set
    var occupe by mutableStateOf(false)
        private set
    var erreur by mutableStateOf<String?>(null)
        private set
    val analyses = mutableStateMapOf<String, Analyse>()
    private val demandes = HashSet<String>()
    val fermes = mutableStateMapOf<String, Boolean>()
    var redaction by mutableStateOf<String?>(null)
        private set
    var erreurFil by mutableStateOf<Pair<String, String>?>(null)
        private set
    /** A draft for this conversation, taken by its send field. */
    var brouillon by mutableStateOf<Pair<String, String>?>(null)

    private fun langue() = if (Langue.anglais) "en" else "fr"

    private fun lireEtat(v: JSONObject) {
        actif = v.optBoolean("actif", false)
        cle = v.optString("cle").ifEmpty { null }
    }

    /** Settings: `etat`, `cle` (with [valeur]), `retirer`. */
    fun action(action: String, valeur: String? = null) {
        val cx = Depot.connexionServeur() ?: return
        if (occupe) return
        occupe = true
        erreur = null
        Thread({
            try {
                val m = JSONObject().put("action", action).put("langue", langue())
                if (valeur != null) m.put("cle", valeur.trim())
                val v = cx.commandeContexte(m, 30)
                principal.post {
                    lireEtat(v)
                    erreur = v.optString("erreur").ifEmpty { null }
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post {
                    if (actif == null) actif = false
                    erreur = texte
                }
            } finally {
                principal.post { occupe = false }
            }
        }, "serveur-contexte").start()
    }

    /** The open conversation, at its last message received: its analysis, once per message. */
    fun auBesoin(id: String) {
        val cx = Depot.connexionServeur() ?: return
        if (actif == null && !occupe) {
            action("etat")
            return
        }
        if (actif != true) return
        val c = Depot.conv(id) ?: return
        if (c.group || c.large || Marques.estPrivee(id) || id.startsWith("y:")) return
        val dernier = Depot.messages[id]?.lastOrNull { it.id.isNotEmpty() && !it.local } ?: return
        if (analyses[id]?.msg == dernier.id) return
        if (!demandes.add("$id\u0000${dernier.id}")) return
        val personne = JSONArray()
        runCatching { groupePersonne(id).ids }.getOrDefault(emptyList()).filter { it != id }.forEach { personne.put(it) }
        Thread({
            try {
                val v = cx.commandeContexte(
                    JSONObject().put("action", "analyser").put("conv", id).put("personne", personne).put("langue", langue()), 120,
                )
                val points = ArrayList<Point>()
                if (v.optBoolean("pertinent")) {
                    val l = v.optJSONArray("points") ?: JSONArray()
                    for (i in 0 until l.length()) {
                        val p = l.optJSONObject(i) ?: continue
                        val texte = p.optString("texte")
                        if (texte.isNotBlank()) points.add(Point(p.optString("genre", "contexte"), texte, p.optString("conversation")))
                    }
                }
                val msg = v.optString("msg").ifEmpty { dernier.id }
                val e = v.optString("erreur").ifEmpty { null }
                principal.post {
                    analyses[id] = Analyse(msg, points)
                    if (e != null) erreurFil = id to e
                }
            } catch (_: Exception) {
            }
        }, "serveur-contexte").start()
    }

    /** « Répondre avec le contexte »: the draft goes into the send field. */
    fun rediger(id: String) {
        val cx = Depot.connexionServeur() ?: return
        if (redaction != null) return
        redaction = id
        erreurFil = null
        Thread({
            try {
                val v = cx.commandeContexte(JSONObject().put("action", "repondre").put("conv", id).put("langue", langue()), 120)
                val b = v.optString("brouillon").trim()
                val e = v.optString("erreur").ifEmpty { null }
                principal.post {
                    if (b.isNotEmpty()) brouillon = id to b else if (e != null) erreurFil = id to e
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { erreurFil = id to texte }
            } finally {
                principal.post { redaction = null }
            }
        }, "serveur-contexte").start()
    }
}

/** The point's kind, as a short label before its text. */
private fun genreLibelle(genre: String): String = when (genre) {
    "attend_ma_reponse" -> t("❓ À répondre :")
    "attend_sa_reponse" -> t("⏳ En attente :")
    "repondu" -> t("✅ Répondu :")
    else -> "💬"
}

/** The band at the top of the open conversation, when something relevant was found. */
@Composable
fun BandeContinuite(id: String, ouvrir: (String) -> Unit) {
    val dernier = Depot.messages[id]?.lastOrNull()?.id
    LaunchedEffect(id, dernier, Continuite.actif) { Continuite.auBesoin(id) }
    val a = Continuite.analyses[id] ?: return
    val cle = "$id\u0000${a.msg}"
    if (a.points.isEmpty() || Continuite.fermes[cle] == true) return
    val redige = Continuite.redaction == id
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp).carte(16.dp).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Filled.Star, null, tint = P.accent, modifier = Modifier.size(16.dp))
            Text(
                t("À retenir (vous seul le voyez)"),
                color = P.accent, fontSize = 12.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f).padding(start = 6.dp),
            )
            IconButton(onClick = { Continuite.fermes[cle] = true }, modifier = Modifier.size(28.dp)) {
                Icon(Icons.Filled.Close, t("Fermer"), tint = P.textePale, modifier = Modifier.size(16.dp))
            }
        }
        for (p in a.points) {
            val connue = p.conv.isNotEmpty() && p.conv != id && Depot.conv(p.conv) != null
            Row(
                Modifier.fillMaxWidth().then(if (connue) Modifier.clickable { ouvrir(p.conv) } else Modifier).padding(vertical = 3.dp),
                verticalAlignment = Alignment.Top,
            ) {
                LogoService(Service.de(p.conv.ifEmpty { id }), 16.dp, Modifier.padding(top = 2.dp))
                Text("${genreLibelle(p.genre)} ${p.texte}", color = P.texteFort, fontSize = 14.sp, modifier = Modifier.weight(1f).padding(start = 8.dp))
            }
        }
        OutlinedButton(onClick = { Continuite.rediger(id) }, enabled = !redige, shape = formeBouton) {
            Text(if (redige) t("Rédaction…") else t("Répondre avec le contexte"), color = P.accent)
        }
        Continuite.erreurFil?.takeIf { it.first == id }?.let { Text(it.second, color = P.danger, fontSize = 12.sp) }
    }
}

/** « Continuité de conversation (Claude) », in Settings > Jasette Server, after the MCP connection. */
@Composable
fun ReglageContinuite(adresse: String) {
    LaunchedEffect(adresse) { Continuite.action("etat") }
    val occupe = Continuite.occupe
    var saisie by remember { mutableStateOf("") }
    Text(t("Continuité de conversation (Claude)"), color = P.texte, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
    Groupe {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                t("Quand quelqu'un vous écrit, Claude retrouve ce qui s'est déjà dit ailleurs (la même personne sur un autre réseau, le même sujet avec quelqu'un d'autre) et l'affiche en haut de la conversation, pour vous seul. « Répondre avec le contexte » prépare un brouillon ; rien n'est envoyé sans vous."),
                color = P.texte, fontSize = 13.sp,
            )
            when (Continuite.actif) {
                true -> {
                    Text("${t("Activée. Clé :")} ${Continuite.cle ?: ""}", color = P.texteFort, fontSize = 13.sp)
                    Text(
                        t("Les messages utiles à l'analyse partent chez Anthropic (API Claude, sans entraînement), avec votre clé et à vos frais : quelques sous par conversation analysée."),
                        color = P.textePale, fontSize = 12.sp,
                    )
                    OutlinedButton(onClick = { Continuite.action("retirer") }, enabled = !occupe, shape = formeBouton) {
                        Text(t("Retirer la clé"), color = P.danger)
                    }
                }
                false -> {
                    Text(
                        t("Désactivée. Collez une clé de l'API Claude (console.anthropic.com > API Keys) : le serveur la vérifie, puis la garde pour lui seul."),
                        color = P.textePale, fontSize = 12.sp,
                    )
                    OutlinedTextField(
                        saisie, { saisie = it.trim().take(300) },
                        label = { Text(t("Clé de l'API Claude")) },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        shape = formeChamp,
                        colors = couleursChamp(),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Button(
                        onClick = {
                            Continuite.action("cle", saisie)
                            saisie = ""
                        },
                        enabled = !occupe && saisie.startsWith("sk-ant-"), shape = formeBouton,
                    ) { Text(if (occupe) t("Vérification…") else t("Activer")) }
                }
                null -> Text(t("Un instant…"), color = P.textePale, fontSize = 12.sp)
            }
            Continuite.erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
        }
    }
}
