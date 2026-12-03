package ca.jasette.android.ui

import android.os.Handler
import android.os.Looper
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Langue
import ca.jasette.android.Marques
import ca.jasette.android.Sons
import ca.jasette.android.t
import org.json.JSONObject

/**
 * « Résumé du sujet en cours »: in a group (or a large space), the ✨ button
 * of the conversation continuity (Continuite.kt) asks the Jasette server what
 * is being discussed right now (serveur/resume.go, action `resumer`).
 *
 * Claude is called only when the button is touched. Opening a group only asks
 * the server for a summary already made by any device (`garde`, free): the
 * button shines when one, at the last message, is not yet looked at; otherwise
 * it stays still. The summary is written live in the box itself; new messages
 * since: « Mettre à jour ».
 */
object Sujet {
    /** [msg]: the last message the server summarized; [a]: the last one here when received ("" if not that one). */
    data class Resume(val msg: String, val a: String, val texte: String)

    private val principal = Handler(Looper.getMainLooper())

    val resumes = mutableStateMapOf<String, Resume>()
    /** Summaries being written: conversation → the text so far. */
    val enCours = mutableStateMapOf<String, String>()
    /** `garde` already asked (conversation + last message). */
    private val gardes = HashSet<String>()
    /** Summaries looked at (conversation + message summarized). */
    val vus = mutableStateMapOf<String, Boolean>()
    var erreur by mutableStateOf<Pair<String, String>?>(null)
        private set

    private fun langue() = if (Langue.anglais) "en" else "fr"

    /** A group or a large space, with the continuity on; never a private conversation nor Claude's own. */
    fun possible(id: String): Boolean {
        if (Depot.connexionServeur() == null || Continuite.actif != true) return false
        val c = Depot.conv(id) ?: return false
        return (c.group || c.large) && !Marques.estPrivee(id) && !id.startsWith("y:")
    }

    fun dernier(id: String): String? = Depot.messages[id]?.lastOrNull { it.id.isNotEmpty() && !it.local }?.id

    /** Opening a group (and at each new message): a summary already made, if the server has one. */
    fun auBesoin(id: String) {
        if (!possible(id)) return
        val cx = Depot.connexionServeur() ?: return
        val dernier = dernier(id) ?: return
        if (resumes[id]?.a == dernier || !gardes.add("$id\u0000$dernier")) return
        Thread({
            runCatching {
                val v = cx.commandeContexte(
                    JSONObject().put("action", "resumer").put("conv", id).put("langue", langue()).put("garde", true), 15,
                )
                val texte = v.optString("resume").trim()
                val msg = v.optString("msg")
                principal.post {
                    if (texte.isNotEmpty() && !enCours.containsKey(id) && resumes[id]?.msg != msg) {
                        resumes[id] = Resume(msg, if (msg == dernier) dernier else "", texte)
                    }
                }
            }
        }, "serveur-sujet").start()
    }

    /** The summary at the last message, written live in the box (streamed). */
    fun resumer(id: String) {
        val cx = Depot.connexionServeur() ?: return
        if (enCours.containsKey(id)) return
        val a = dernier(id) ?: ""
        enCours[id] = ""
        erreur = null
        Thread({
            try {
                val v = cx.commandeContexte(JSONObject().put("action", "resumer").put("conv", id).put("langue", langue()), 120) { x ->
                    principal.post {
                        val avant = enCours[id] ?: return@post
                        if (x.length > avant.length) Sons.redaction(id)
                        enCours[id] = x
                    }
                }
                val texte = v.optString("resume").trim()
                val msg = v.optString("msg")
                val e = v.optString("erreur").ifEmpty { null }
                principal.post {
                    if (texte.isNotEmpty()) {
                        // Written under the user's eyes: already looked at.
                        if (Continuite.ouvert == id) vus["$id\u0000$msg"] = true
                        resumes[id] = Resume(msg, a, texte)
                    }
                    if (e != null) erreur = id to e
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { erreur = id to texte }
            } finally {
                principal.post { enCours.remove(id) }
            }
        }, "serveur-sujet").start()
    }
}

/**
 * The ✨ button in a group, then its box: always there (nothing is asked of
 * Claude until it is touched), shining only when a summary at the last message
 * waits unread. The box is the continuity's ([Continuite.ouvert]): the thread
 * behind is blurred and out of reach (Fil.kt).
 */
@Composable
fun BandeSujet(id: String) {
    val dernier = Sujet.dernier(id)
    LaunchedEffect(id, dernier, Continuite.actif) {
        // The continuity's state first (its key), then a summary already made.
        Continuite.auBesoin(id)
        Sujet.auBesoin(id)
    }
    if (!Sujet.possible(id) || dernier == null) return
    val r = Sujet.resumes[id]
    val neuf = r != null && r.a == dernier && Sujet.vus["$id\u0000${r.msg}"] != true
    val ouvert = Continuite.ouvert == id
    val clavier = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    val focus = androidx.compose.ui.platform.LocalFocusManager.current
    // The same margins as the home screen's + (16 dp: the Scaffold's FAB spacing), right and under the header.
    Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 8.dp), horizontalAlignment = Alignment.End) {
        BoutonBrillant("sujet\u0000$id", neuf, ouvert) {
            // The keyboard closes, the field lets go.
            clavier?.hide()
            focus.clearFocus()
            if (ouvert) {
                Continuite.ouvert = null
            } else {
                Continuite.ouvert = id
                // None yet, or out of date: asked now (the server gives one already made for free).
                if (r != null && r.a == dernier) Sujet.vus["$id\u0000${r.msg}"] = true else Sujet.resumer(id)
            }
        }
        if (ouvert) {
            Spacer(Modifier.height(8.dp))
            CarteSujet(id, dernier)
        }
    }
}

@Composable
private fun CarteSujet(id: String, dernier: String) {
    val ecrit = Sujet.enCours[id]
    val r = Sujet.resumes[id]
    val erreur = Sujet.erreur?.takeIf { it.first == id }?.second
    Column(
        Modifier.fillMaxWidth().carte(18.dp).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (ecrit != null) CircularProgressIndicator(Modifier.size(14.dp), color = P.accent, strokeWidth = 2.dp)
            Text(
                if (ecrit != null) t("Résumé en cours…") else t("Sujet en cours (vous seul le voyez)"),
                color = P.accent, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f),
            )
            IconButton(onClick = { Continuite.ouvert = null }, modifier = Modifier.size(40.dp)) {
                Icon(Icons.Filled.Close, t("Fermer"), tint = P.textePale, modifier = Modifier.size(24.dp))
            }
        }
        val texte = ecrit?.let { "$it▍" } ?: r?.texte
        if (texte != null && texte != "▍") {
            // Names as chips (Noms.kt).
            TexteNoms(
                texte, P.texteFort, 16.sp, 23.sp,
                modifier = Modifier.fillMaxWidth().heightIn(max = 360.dp).verticalScroll(rememberScrollState(), reverseScrolling = true),
            )
        }
        if (ecrit == null) {
            when {
                r != null && r.a != dernier -> {
                    Text(t("Nouveaux messages depuis ce résumé."), color = P.textePale, fontSize = 13.sp)
                    OutlinedButton(onClick = { Sujet.resumer(id) }, shape = formeBouton, modifier = Modifier.fillMaxWidth()) {
                        Text(t("Mettre à jour"), color = P.accent, fontSize = 15.sp)
                    }
                }
                r == null && erreur != null ->
                    OutlinedButton(onClick = { Sujet.resumer(id) }, shape = formeBouton, modifier = Modifier.fillMaxWidth()) {
                        Text(t("Réessayer"), color = P.accent, fontSize = 15.sp)
                    }
                r == null -> Text(t("Rien à résumer pour l'instant."), color = P.textePale, fontSize = 13.sp)
            }
        }
        erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
    }
}
