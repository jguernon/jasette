package ca.jasette.android.ui

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.ui.res.painterResource
import androidx.compose.foundation.Image
import android.os.Handler
import android.os.Looper
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.material3.ripple
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxState
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.runtime.key
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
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
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ContactsPerso
import ca.jasette.android.Depot
import ca.jasette.android.Langue
import ca.jasette.android.Marques
import ca.jasette.android.Personnes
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
 * The work is on the server (serveur/contexte.go). Settings choose Claude or
 * Grok, then the API key. Only with a Jasette server.
 */
object Continuite {
    /**
     * [contactNom], [contactPhoto]: provenance only, the organisation offered as
     * the conversation's custom contact and its icon (server path, may be
     * empty); [iconeLocale]: that icon's copy here, to show it.
     */
    data class Point(
        val genre: String,
        val texte: String,
        val conv: String,
        val contactNom: String = "",
        val contactPhoto: String = "",
        val iconeLocale: String? = null,
        /** When it is due (§10 bis): `2026-12-15` or `2026-12-15T17:00`; empty without a date. */
        val echeance: String = "",
    )
    data class Analyse(val msg: String, val points: List<Point>)

    /** A near or past deadline (§10 bis): [quand] in ms, [retard] already past. */
    data class Echeance(val conv: String, val texte: String, val genre: String, val echeance: String, val quand: Long, val retard: Boolean)

    private val principal = Handler(Looper.getMainLooper())

    /** The server's answer to `etat`: null until known. */
    var actif by mutableStateOf<Boolean?>(null)
        private set
    var cle by mutableStateOf<String?>(null)
        private set
    /** "claude", "grok", "chatgpt" or "gemini", when a key is stored. */
    var service by mutableStateOf<String?>(null)
        private set
    var occupe by mutableStateOf(false)
        private set
    var erreur by mutableStateOf<String?>(null)
        private set
    val analyses = mutableStateMapOf<String, Analyse>()
    private val demandes = HashSet<String>()
    /** Failed analyses (conversation + message): how many times, for the delay before the next try. */
    private val echecs = HashMap<String, Int>()
    /**
     * Bumped to ask again an analysis that failed (connection cut while it
     * was asked, server error): the open conversation's effect runs again.
     */
    var reprise by mutableStateOf(0)
        private set

    /** An analysis failed: it may be asked again, a little later each time (5 s, 10 s… up to 6 tries). */
    private fun echec(demande: String) {
        demandes.remove(demande)
        val n = echecs[demande] ?: 0
        if (n >= 6) return
        echecs[demande] = n + 1
        principal.postDelayed({ reprise++ }, 5_000L * (n + 1))
    }
    /** The conversation whose list is open (from the ✨ button). */
    var ouvert by mutableStateOf<String?>(null)
    /** Analyses already looked at (conversation + message): the button stops shining. */
    val vus = mutableStateMapOf<String, Boolean>()
    /** Points dealt with (conversation + text): 0 = done, otherwise hidden until (ms). */
    val masques = mutableStateMapOf<String, Long>()
    var redaction by mutableStateOf<String?>(null)
        private set
    var erreurFil by mutableStateOf<Pair<String, String>?>(null)
        private set
    /** The draft as Claude writes it (« Rédaction en cours… »). */
    var enCours by mutableStateOf("")
        private set
    /** The finished draft flying into the send field (Depose.kt). */
    var atterrissage by mutableStateOf<String?>(null)
    /** A draft for this conversation, taken by its send field. */
    var brouillon by mutableStateOf<Pair<String, String>?>(null)
    /** The near or past deadlines (§10 bis), by conversation, soonest first: the ✨ on the avatars. */
    var echeances by mutableStateOf<Map<String, List<Echeance>>>(emptyMap())
        private set

    /**
     * A `contexte` frame of action `echeances` (on the main thread): the
     * server's broadcast or its reply after connecting; null forgets them
     * (another server, or none). Empty when continuity is off.
     */
    fun echeancesRecues(v: JSONObject?) {
        if (v == null) {
            echeances = emptyMap()
            ca.jasette.android.WidgetRappels.noter()
            return
        }
        if (v.has("actif")) actif = v.optBoolean("actif", false)
        val l = v.optJSONArray("echeances")
        if (actif == false || l == null) {
            // An error (an older server) leaves the list as it was, unless off.
            if (actif == false) echeances = emptyMap()
            return
        }
        val r = LinkedHashMap<String, MutableList<Echeance>>()
        for (i in 0 until l.length()) {
            val e = l.optJSONObject(i) ?: continue
            val conv = e.optString("conv")
            if (conv.isEmpty()) continue
            r.getOrPut(conv) { ArrayList() }.add(
                Echeance(
                    conv, e.optString("texte"), e.optString("genre"), e.optString("echeance"),
                    e.optLong("quand"), e.optBoolean("retard", false),
                ),
            )
        }
        echeances = r
        ca.jasette.android.WidgetRappels.noter()
    }

    /** The conversation's deadline to show (the soonest), or null. */
    fun echeanceDe(conv: String): Echeance? = echeances[conv]?.firstOrNull()

    /** Is one of the conversation's deadlines already past? */
    fun enRetard(conv: String): Boolean = echeances[conv]?.any { it.retard } == true

    private fun langue() = if (Langue.anglais) "en" else "fr"

    private fun lireEtat(v: JSONObject) {
        actif = v.optBoolean("actif", false)
        cle = v.optString("cle").ifEmpty { null }
        service = v.optString("service").ifEmpty { null }
    }

    /** Settings: `etat`, `cle` (with [valeur] and [serviceCle]), `retirer`. */
    fun action(action: String, valeur: String? = null, serviceCle: String? = null) {
        val cx = Depot.connexionServeur() ?: return
        if (occupe) return
        occupe = true
        erreur = null
        Thread({
            try {
                val m = JSONObject().put("action", action).put("langue", langue())
                if (valeur != null) m.put("cle", valeur.trim())
                if (serviceCle != null) m.put("service", serviceCle)
                val v = cx.commandeContexte(m, 30)
                principal.post {
                    lireEtat(v)
                    erreur = v.optString("erreur").ifEmpty { null }
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { erreur = texte }
                // No answer to `etat` (server restarting, not connected yet): asked
                // again in 15 s, instead of staying « off » until the app restarts.
                if (action == "etat" && actif == null) {
                    principal.postDelayed({
                        occupe = false
                        if (actif == null) action("etat")
                    }, 15_000)
                    return@Thread
                }
            } finally {
                if (!(action == "etat" && actif == null)) principal.post { occupe = false }
            }
        }, "serveur-contexte").start()
    }

    /** The open conversation, at its last message received: its analysis, once per message. */
    fun auBesoin(id: String) {
        val cx = Depot.connexionServeur() ?: run {
            // Paired but not connected yet: looked at again in a while.
            if (Depot.serveur != null) principal.postDelayed({ reprise++ }, 10_000)
            return
        }
        if (actif == null && !occupe) {
            action("etat")
            return
        }
        if (actif != true) return
        val c = Depot.conv(id) ?: return
        if (c.group || c.large || Marques.estPrivee(id) || id.startsWith("y:")) return
        val dernier = Depot.messages[id]?.lastOrNull { it.id.isNotEmpty() && !it.local } ?: return
        if (analyses[id]?.msg == dernier.id) return
        val demande = "$id\u0000${dernier.id}"
        if (!demandes.add(demande)) return
        val personne = JSONArray()
        runCatching { groupePersonne(id).ids }.getOrDefault(emptyList()).filter { it != id }.forEach { personne.put(it) }
        Thread({
            try {
                val v = cx.commandeContexte(
                    JSONObject().put("action", "analyser").put("conv", id).put("personne", personne).put("langue", langue()), 120,
                )
                val points = lirePoints(cx, v)
                val msg = v.optString("msg").ifEmpty { dernier.id }
                val e = v.optString("erreur").ifEmpty { null }
                principal.post {
                    if (e != null) {
                        // Not kept as « nothing to say »: asked again.
                        erreurFil = id to e
                        echec(demande)
                    } else {
                        echecs.remove(demande)
                        analyses[id] = Analyse(msg, points)
                    }
                }
            } catch (_: Exception) {
                // Connection cut while asked, or no answer: asked again.
                principal.post { echec(demande) }
            }
        }, "serveur-contexte").start()
    }

    /** The points of an `analyser` (or `retenir`) answer, their offered icons fetched. */
    private fun lirePoints(cx: ca.jasette.android.ConnexionServeur, v: JSONObject): List<Point> {
        val points = ArrayList<Point>()
        if (!v.optBoolean("pertinent")) return points
        val l = v.optJSONArray("points") ?: JSONArray()
        for (i in 0 until l.length()) {
            val p = l.optJSONObject(i) ?: continue
            val texte = p.optString("texte")
            if (texte.isBlank()) continue
            val photo = p.optString("contact_photo")
            val icone = if (photo.isEmpty()) null else runCatching { cx.prendrePhoto(photo) }.getOrNull()
            points.add(
                Point(
                    p.optString("genre", "contexte"), texte, p.optString("conversation"),
                    p.optString("contact_nom").trim(), photo, icone,
                    p.optString("echeance").trim(),
                ),
            )
        }
        return points
    }

    /** « Se rappeler » can be offered on [id]'s messages: AI on, a one-to-one conversation like the ✨'s. */
    fun peutRetenir(id: String): Boolean {
        val c = Depot.conv(id) ?: return false
        return actif == true && Depot.connexionServeur() != null &&
            !c.group && !c.large && !Marques.estPrivee(id) && !id.startsWith("y:")
    }

    /**
     * « Se rappeler » (long press on a message): the server keeps it and has
     * the conversation analysed again, told to make a point of it
     * (PROTOCOLE.md §10, `retenir`). The new points replace the analysis;
     * the ✨ shines (not looked at yet).
     */
    fun retenir(id: String, texte: String) {
        val cx = Depot.connexionServeur() ?: return
        val personne = JSONArray()
        runCatching { groupePersonne(id).ids }.getOrDefault(emptyList()).filter { it != id }.forEach { personne.put(it) }
        Thread({
            try {
                val v = cx.commandeContexte(
                    JSONObject().put("action", "retenir").put("conv", id).put("texte", texte.trim().take(600))
                        .put("personne", personne).put("langue", langue()),
                    120,
                )
                val points = lirePoints(cx, v)
                val e = v.optString("erreur").ifEmpty { null }
                val msg = v.optString("msg")
                principal.post {
                    if (e != null) erreurFil = id to e
                    else if (msg.isNotEmpty()) analyses[id] = Analyse(msg, points)
                }
            } catch (e: Exception) {
                val texteErreur = e.message ?: e.toString()
                principal.post { erreurFil = id to texteErreur }
            }
        }, "serveur-contexte").start()
    }

    /**
     * « Ajouter « nom » à mes contacts » on a provenance point: the
     * conversation's custom contact, like the card's pencil, with the
     * organisation's name and its icon (already on the server: no upload).
     */
    fun ajouterContact(id: String, nom: String, photo: String) {
        val ids = groupePersonne(id).ids
        ca.jasette.android.RegroupementAuto.garderGroupes(ids)
        val personnes = ContactsPerso.relierFiche(Marques.personnes, ids, Personnes.nouvelId())
        val cle = ContactsPerso.cle(Marques.contactsPerso, personnes, ids)
        if (cle.isEmpty()) return
        Marques.changerContactsPerso(ContactsPerso.poser(Marques.contactsPerso, cle, nom, photo.ifEmpty { null }, false), personnes)
    }

    /** The offered name is already the conversation's custom contact. */
    fun contactPose(id: String, nom: String): Boolean =
        ContactsPerso.de(Marques.contactsPerso, Marques.personnes, id)?.second?.nom == nom

    /** The analysis' points not done, nor put off and not yet due. */
    fun visibles(id: String): List<Point> {
        val a = analyses[id] ?: return emptyList()
        val maintenant = System.currentTimeMillis()
        return a.points.filter { p ->
            val m = masques["$id\u0000${p.texte}"]
            m == null || (m != 0L && maintenant >= m)
        }
    }

    /**
     * A point swiped: « fait » (done) or « plus_tard » (later, 3 h). Hidden here
     * at once, and kept by the server (every device, and Claude won't bring it
     * back reworded); « annuler » brings it back.
     */
    fun marquer(id: String, texte: String, etat: String) {
        val cle = "$id\u0000$texte"
        when (etat) {
            "fait" -> masques[cle] = 0L
            "plus_tard" -> masques[cle] = System.currentTimeMillis() + 3 * 3600_000L
            else -> masques.remove(cle)
        }
        // Its ✨ goes at once (the server broadcasts the new list to every device).
        if (etat != "annuler" && echeances[id]?.any { it.texte == texte } == true) {
            echeances = echeances.mapNotNull { (k, l) ->
                val reste = if (k == id) l.filter { it.texte != texte } else l
                if (reste.isEmpty()) null else k to reste
            }.toMap()
        }
        // The list dealt with: back to the conversation.
        if (etat != "annuler" && ouvert == id && visibles(id).isEmpty()) ouvert = null
        val cx = Depot.connexionServeur() ?: return
        Thread({
            runCatching {
                cx.commandeContexte(JSONObject().put("action", "marquer").put("conv", id).put("texte", texte).put("etat", etat), 15)
            }
        }, "serveur-contexte").start()
    }

    /** « Répondre avec le contexte »: the draft goes into the send field. */
    fun rediger(id: String) {
        val cx = Depot.connexionServeur() ?: return
        if (redaction != null) return
        redaction = id
        enCours = ""
        erreurFil = null
        Thread({
            try {
                val v = cx.commandeContexte(JSONObject().put("action", "repondre").put("conv", id).put("langue", langue()), 120) { x ->
                    principal.post {
                        if (redaction == id) {
                            if (x.length > enCours.length) ca.jasette.android.Sons.redaction(id)
                            enCours = x
                        }
                    }
                }
                val b = v.optString("brouillon").trim()
                val e = v.optString("erreur").ifEmpty { null }
                principal.post {
                    if (b.isNotEmpty()) {
                        // Shown whole, then it lands in the field (Depose.kt).
                        enCours = b
                        atterrissage = id
                    } else if (e != null) {
                        // The list again, with the error.
                        erreurFil = id to e
                        ouvert = id
                    }
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post {
                    erreurFil = id to texte
                    ouvert = id
                }
            } finally {
                principal.post { redaction = null }
            }
        }, "serveur-contexte").start()
    }
}

/**
 * Over what is behind the open list: neither scroll nor touch reaches it; a
 * touch (not a swipe) closes the list.
 */
fun Modifier.bloqueContinuite(): Modifier = pointerInput(Unit) {
    awaitEachGesture {
        awaitFirstDown(requireUnconsumed = false).consume()
        var glisse = false
        while (true) {
            val e = awaitPointerEvent()
            e.changes.forEach {
                if (it.positionChanged()) glisse = true
                it.consume()
            }
            if (e.changes.all { !it.pressed }) break
        }
        if (!glisse) Continuite.ouvert = null
    }
}

/** The point's kind, as a short label before its text. */
private fun genreLibelle(genre: String): String = when (genre) {
    "attend_ma_reponse" -> t("❓ À répondre :")
    "attend_sa_reponse" -> t("⏳ En attente :")
    "repondu" -> t("✅ Répondu :")
    "provenance" -> t("🔎 Provenance :")
    else -> "💬"
}

/** Short month names, for [libelleEcheance] (translated by [t]). */
private val MOIS = listOf("janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc.")

/**
 * A point's due date (§10 bis), compact: « 📅 15 déc. », « 📅 demain 17 h »,
 * « 📅 aujourd'hui » (« 📅 Dec 15 », « 📅 tomorrow 5 PM », « 📅 today »);
 * the year only when it isn't this one. Null without a (readable) date.
 */
internal fun libelleEcheance(echeance: String, aujourdhui: java.time.LocalDate = java.time.LocalDate.now()): String? {
    if (echeance.length < 10) return null
    val jour = runCatching { java.time.LocalDate.parse(echeance.substring(0, 10)) }.getOrNull() ?: return null
    val heure = if (echeance.length > 11 && echeance[10] == 'T') {
        runCatching { java.time.LocalTime.parse(echeance.substring(11).take(5)) }.getOrNull()
    } else null
    val date = when (jour) {
        aujourdhui -> t("aujourd'hui")
        aujourdhui.plusDays(1) -> t("demain")
        aujourdhui.minusDays(1) -> t("hier")
        else -> {
            // « %1$d %2$s » in French, « %2$s %1$d » in English (Dec 15).
            val d = t("%1\$d %2\$s").format(jour.dayOfMonth, t(MOIS[jour.monthValue - 1]))
            if (jour.year == aujourdhui.year) d else t("%1\$s %2\$d").format(d, jour.year)
        }
    }
    val h = heure?.let {
        if (Langue.anglais) {
            val h12 = if (it.hour % 12 == 0) 12 else it.hour % 12
            val suffixe = if (it.hour < 12) "AM" else "PM"
            if (it.minute == 0) "$h12 $suffixe" else "$h12:%02d $suffixe".format(it.minute)
        } else {
            if (it.minute == 0) "${it.hour} h" else "${it.hour} h %02d".format(it.minute)
        }
    }
    // Capitalized: « Aujourd'hui 21 h 30 », « Today 5 PM ».
    return "📅 " + (if (h == null) date else "$date $h").replaceFirstChar { it.uppercase() }
}

/** Is the due date already past (a date alone: at the end of that day)? */
internal fun echeancePassee(echeance: String, maintenant: java.time.LocalDateTime = java.time.LocalDateTime.now()): Boolean {
    if (echeance.length < 10) return false
    val jour = runCatching { java.time.LocalDate.parse(echeance.substring(0, 10)) }.getOrNull() ?: return false
    val heure = if (echeance.length > 11 && echeance[10] == 'T') {
        runCatching { java.time.LocalTime.parse(echeance.substring(11).take(5)) }.getOrNull()
    } else null
    return maintenant.isAfter(jour.atTime(heure ?: java.time.LocalTime.of(23, 59)))
}

/** The due date in a chip like the names' (Noms.kt): accent, a softer red once past. */
@Composable
private fun PuceEcheance(texte: String, passee: Boolean, taille: androidx.compose.ui.unit.TextUnit = 16.sp) {
    val couleur = if (passee) Color(0xFFF87171) else P.accent
    // The names' chip measures (Noms.kt: PuceNom, for the same text size): the
    // height of its round (× 1.15) plus 2 dp above and below, 1 dp outside,
    // 8 dp at the end (and at the start too, having no round), the text at 95 %.
    val rond = taille.value * 1.15f
    Text(
        texte, color = couleur, fontSize = (taille.value * 0.95f).sp, fontWeight = FontWeight.SemiBold,
        lineHeight = rond.sp, maxLines = 1,
        style = androidx.compose.ui.text.TextStyle(
            platformStyle = androidx.compose.ui.text.PlatformTextStyle(includeFontPadding = false),
            lineHeightStyle = androidx.compose.ui.text.style.LineHeightStyle(
                androidx.compose.ui.text.style.LineHeightStyle.Alignment.Center,
                androidx.compose.ui.text.style.LineHeightStyle.Trim.Both,
            ),
        ),
        modifier = Modifier
            .padding(1.dp)
            .background(couleur.copy(alpha = 0.12f), RoundedCornerShape(50))
            .border(1.dp, couleur.copy(alpha = 0.35f), RoundedCornerShape(50))
            .padding(horizontal = 8.dp, vertical = 2.dp),
    )
}

/**
 * The small ✨ on an avatar of size [taille] whose conversation has a near
 * or past deadline (§10 bis): on the accent color, on red once past.
 * Nothing otherwise. Placed by the caller (top right in the list, top left
 * in the Head grid).
 */
@Composable
fun EtincelleEcheance(conv: String, taille: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier) {
    if (Continuite.echeanceDe(conv) == null) return
    val retard = Continuite.enRetard(conv)
    // Exactly the service badge's size (Avatar: taille × 0.36, same 2 dp rim).
    val d = taille * 0.36f
    Box(
        modifier.size(d).clip(formeRonde).background(P.fond).padding(2.dp).clip(formeRonde)
            .background(if (retard) P.danger else P.accentPlein),
        contentAlignment = Alignment.Center,
    ) {
        // White sparkles on a blue disc (red when late).
        Icon(
            iconeEtincelles, if (retard) t("Échéance passée") else t("Échéance proche"), tint = Color.White,
            // The drawing sits a little low in its box: up a pixel, centered in the disc.
            modifier = Modifier.size(d * 0.62f).offset(y = (-1).dp),
        )
    }
}

/**
 * The ✨ button floating at the top right of the thread (like the home
 * screen's +, but see-through), then, once touched, the list under it.
 * It pops in and shines while there's something not yet looked at; nothing
 * at all when the conversation has nothing.
 */
@Composable
fun BandeContinuite(id: String, cible: Float, ouvrir: (String) -> Unit) {
    // A group or a large space: its current topic, on demand (Sujet.kt).
    if (Depot.conv(id)?.let { it.group || it.large } == true) {
        BandeSujet(id)
        return
    }
    val dernier = Depot.messages[id]?.lastOrNull()?.id
    LaunchedEffect(id, dernier, Continuite.actif, Continuite.reprise) { Continuite.auBesoin(id) }
    val a = Continuite.analyses[id] ?: return
    // « Plus tard » points come back when due: a look every minute.
    var horloge by remember { mutableStateOf(0) }
    LaunchedEffect(id) { while (true) { kotlinx.coroutines.delay(60_000); horloge++ } }
    val points = remember(a, Continuite.masques.toMap(), horloge) { Continuite.visibles(id) }
    if (points.isEmpty()) return
    val cle = "$id\u0000${a.msg}"
    val neuf = Continuite.vus[cle] != true
    val ouvert = Continuite.ouvert == id
    val clavier = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    val focus = androidx.compose.ui.platform.LocalFocusManager.current
    // The same margins as the home screen's + (16 dp: the Scaffold's FAB spacing), right and under the header.
    Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 8.dp), horizontalAlignment = Alignment.End) {
        BoutonBrillant(cle, neuf, ouvert) {
            // The keyboard closes (the list needs the room).
            clavier?.hide()
            focus.clearFocus()
            Continuite.vus[cle] = true
            Continuite.ouvert = if (ouvert) null else id
        }
        if (ouvert) {
            Spacer(Modifier.height(8.dp))
            // The same box writes the draft, then flies into the field (Depose.kt).
            if (Continuite.redaction == id || Continuite.atterrissage == id) CarteRedaction(id, cible)
            else ListeContinuite(id, points, ouvrir)
        }
    }
}

/** The see-through glass button: pops in (once per analysis), then shines while [neuf]. */
@Composable
internal fun BoutonBrillant(cle: String, neuf: Boolean, ouvert: Boolean, onClick: () -> Unit) {
    val pop = remember(cle) { Animatable(if (P.sec) 1f else 0f) }
    LaunchedEffect(cle) {
        pop.animateTo(1f, spring(dampingRatio = Spring.DampingRatioMediumBouncy, stiffness = Spring.StiffnessLow))
    }
    val infini = rememberInfiniteTransition(label = "brille")
    val vague by infini.animateFloat(
        0f, 1f, infiniteRepeatable(tween(800, easing = FastOutSlowInEasing), RepeatMode.Reverse), label = "vague",
    )
    val v = if (neuf && !P.sec) vague else 0f
    // A touch: shrinks with a bounce, like the home screen's + (Flou.kt).
    val interactions = remember { MutableInteractionSource() }
    val presse by interactions.collectIsPressedAsState()
    val appui by animateFloatAsState(
        if (presse) 0.9f else 1f,
        spring(dampingRatio = Spring.DampingRatioMediumBouncy, stiffness = Spring.StiffnessMedium),
        label = "appui",
    )
    // EGA, Live, Sirène (no liquid glass, nor on their +): a plain bordered
    // button in the theme's shape and colors; elsewhere the clear liquid glass.
    val plein = P.plein
    val forme = if (plein) forme(16.dp) else RoundedCornerShape(16.dp)
    val teinte = if (plein) P.accent else Color.White
    Box(
        Modifier
            // The pop and the touch; the shine never moves anything.
            .graphicsLayer {
                scaleX = pop.value * appui
                scaleY = pop.value * appui
            }
            // The size of the home screen's + (Flou.kt: BoutonNouveau).
            .size(56.dp)
            // A white halo whose intensity breathes while new.
            .then(
                if (plein) {
                    Modifier.background(P.surface, forme).border(if (P.ega) 2.dp else 1.dp, P.accent.copy(alpha = 0.55f + 0.45f * v), forme)
                } else {
                    Modifier
                        .shadow((2f + 12f * v).dp, forme, ambientColor = Color.White, spotColor = Color.White.copy(alpha = 0.2f + 0.6f * v))
                        .verreClair(LocalFlou.current, forme)
                },
            )
            .then(if (ouvert) Modifier.background(P.accent.copy(alpha = 0.35f)) else Modifier)
            .clickable(interactionSource = interactions, indication = ripple(color = teinte), onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            iconeEtincelles, t("À retenir (vous seul le voyez)"), tint = teinte,
            modifier = Modifier.size(26.dp).graphicsLayer { alpha = if (neuf) 0.45f + 0.55f * v else 0.95f },
        )
    }
}

/** Sparkles: a big four-pointed star and two small ones, filled. */
internal val iconeEtincelles: ImageVector by lazy {
    ImageVector.Builder("etincelles", 24.dp, 24.dp, 24f, 24f)
        .addPath(
            addPathNodes(
                "M11,2C11.6,7.6 13.4,9.4 19,10C13.4,10.6 11.6,12.4 11,18C10.4,12.4 8.6,10.6 3,10C8.6,9.4 10.4,7.6 11,2Z" +
                    "M19,14C19.3,16 20,16.7 22,17C20,17.3 19.3,18 19,20C18.7,18 18,17.3 16,17C18,16.7 18.7,16 19,14Z" +
                    "M5,17C5.2,18.3 5.7,18.8 7,19C5.7,19.2 5.2,19.7 5,21C4.8,19.7 4.3,19.2 3,19C4.3,18.8 4.8,18.3 5,17Z",
            ),
            fill = SolidColor(Color.Black),
        )
        .build()
}

/** The list: each point swipes, right « Fait », left « Plus tard ». */
@Composable
private fun ListeContinuite(id: String, points: List<Continuite.Point>, ouvrir: (String) -> Unit) {
    val redige = Continuite.redaction == id
    Column(
        Modifier.fillMaxWidth().carte(18.dp).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                t("À retenir (vous seul le voyez)"),
                color = P.accent, fontSize = 14.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = { Continuite.ouvert = null }, modifier = Modifier.size(44.dp)) {
                Icon(Icons.Filled.Close, t("Fermer"), tint = P.textePale, modifier = Modifier.size(26.dp))
            }
        }
        for (p in points) {
            key("$id\u0000${p.texte}") { PointGlissable(id, p, ouvrir) }
        }
        OutlinedButton(onClick = { Continuite.rediger(id) }, enabled = !redige, shape = formeBouton, modifier = Modifier.fillMaxWidth()) {
            Text(if (redige) t("Rédaction…") else t("Répondre avec le contexte"), color = P.accent, fontSize = 15.sp)
        }
        Continuite.erreurFil?.takeIf { it.first == id }?.let { Text(it.second, color = P.danger, fontSize = 13.sp) }
    }
}

@Composable
private fun PointGlissable(id: String, p: Continuite.Point, ouvrir: (String) -> Unit) {
    val densite = LocalDensity.current
    val haptique = LocalHapticFeedback.current
    // A fresh state each time (see Glisser.kt: a saveable one swiped again on its own).
    val etat = remember(p.texte) {
        SwipeToDismissBoxState(SwipeToDismissBoxValue.Settled, densite, positionalThreshold = { it * 0.35f })
    }
    LaunchedEffect(etat) {
        snapshotFlow { etat.targetValue }.collect {
            if (it != SwipeToDismissBoxValue.Settled) haptique.performHapticFeedback(HapticFeedbackType.GestureThresholdActivate)
        }
    }
    val connue = p.conv.isNotEmpty() && p.conv != id && Depot.conv(p.conv) != null
    val forme = RoundedCornerShape(12.dp)
    // Settings → Gestures can swap the two sides (Gestes.iaInverse).
    val ctxGestes = androidx.compose.ui.platform.LocalContext.current
    remember { ca.jasette.android.Gestes.charger(ctxGestes) }
    val inverse = ca.jasette.android.Gestes.iaInverse
    val versDroite = if (inverse) "plus_tard" else "fait"
    val versGauche = if (inverse) "fait" else "plus_tard"
    fun fond(etatPoint: String, align: Alignment) =
        if (etatPoint == "fait") Triple(P.succes, "✓ " + t("Fait"), align) else Triple(P.averti, t("Plus tard") + " 🕒", align)
    SwipeToDismissBox(
        state = etat,
        onDismiss = { v ->
            when (v) {
                SwipeToDismissBoxValue.StartToEnd -> Continuite.marquer(id, p.texte, versDroite)
                SwipeToDismissBoxValue.EndToStart -> Continuite.marquer(id, p.texte, versGauche)
                SwipeToDismissBoxValue.Settled -> {}
            }
        },
        backgroundContent = {
            val sens = etat.dismissDirection
            val (couleur, libelle, align) = when (sens) {
                SwipeToDismissBoxValue.StartToEnd -> fond(versDroite, Alignment.CenterStart)
                SwipeToDismissBoxValue.EndToStart -> fond(versGauche, Alignment.CenterEnd)
                SwipeToDismissBoxValue.Settled -> Triple(Color.Transparent, "", Alignment.Center)
            }
            Box(Modifier.fillMaxSize().clip(forme).background(couleur).padding(horizontal = 16.dp), contentAlignment = align) {
                Text(libelle, color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
            }
        },
    ) {
        Row(
            Modifier.fillMaxWidth().clip(forme).background(P.surface)
                .then(if (connue) Modifier.clickable { ouvrir(p.conv) } else Modifier)
                .padding(horizontal = 4.dp, vertical = 8.dp),
            verticalAlignment = Alignment.Top,
        ) {
            LogoConv(p.conv.ifEmpty { id }, Service.de(p.conv.ifEmpty { id }), 18.dp, Modifier.padding(top = 2.dp))
            Column(Modifier.weight(1f).padding(start = 10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                TexteNoms("${genreLibelle(p.genre)} ${p.texte}", P.texteFort, 16.sp, 22.sp)
                libelleEcheance(p.echeance)?.let { PuceEcheance(it, echeancePassee(p.echeance)) }
                if (p.genre == "provenance" && p.contactNom.isNotEmpty()) ContactPropose(id, p)
            }
        }
    }
}

/** Under a provenance point: the organisation's icon and « Ajouter « nom » à mes contacts », then « ✓ Ajouté ». */
@Composable
private fun ContactPropose(id: String, p: Continuite.Point) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        if (p.iconeLocale != null) AvatarAuteur(p.contactNom, p.iconeLocale, 32.dp)
        if (Continuite.contactPose(id, p.contactNom)) {
            Text(t("✓ Ajouté"), color = P.succes, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
        } else {
            OutlinedButton(onClick = { Continuite.ajouterContact(id, p.contactNom, p.contactPhoto) }, shape = formeBouton) {
                Text(t("Ajouter « %s » à mes contacts").format(p.contactNom), color = P.accent, fontSize = 14.sp)
            }
        }
    }
}

/** « Continuité de conversation », in Settings > Jasette Server, after the MCP connection. */
@Composable
fun ReglageContinuite(adresse: String, avecTitre: Boolean = true) {
    LaunchedEffect(adresse) { Continuite.action("etat") }
    val occupe = Continuite.occupe
    var saisie by remember { mutableStateOf("") }
    var choix by remember { mutableStateOf("claude") }
    if (avecTitre) Text(t("Continuité de conversation"), color = P.texte, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
    // In a folded section (avecTitre = false): no card of its own.
    val cadre: @Composable (@Composable () -> Unit) -> Unit = { c -> if (avecTitre) Groupe { c() } else c() }
    cadre {
        Column(if (avecTitre) Modifier.padding(16.dp) else Modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                t("Quand quelqu'un vous écrit, l'assistant retrouve ce qui s'est déjà dit ailleurs (la même personne sur un autre réseau, le même sujet avec quelqu'un d'autre) et l'affiche en haut de la conversation, pour vous seul. « Répondre avec le contexte » prépare un brouillon ; rien n'est envoyé sans vous."),
                color = P.texte, fontSize = 13.sp,
            )
            when (Continuite.actif) {
                true -> {
                    val ia = Ia.deCle(Continuite.service) ?: Ia.dePrefixe(Continuite.cle) ?: Ia.CLAUDE
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Image(painterResource(ia.icone), null, Modifier.size(18.dp).clip(formeLogo(18.dp)))
                        Text("${t("Activée")}. ${ia.nom}. ${t("Clé :")} ${Continuite.cle ?: ""}", color = P.texteFort, fontSize = 13.sp)
                    }
                    Text(t(texteIa(ia)), color = P.textePale, fontSize = 12.sp)
                    OutlinedButton(onClick = { Continuite.action("retirer") }, enabled = !occupe, shape = formeBouton) {
                        Text(t("Retirer la clé"), color = P.danger)
                    }
                }
                false -> {
                    val ia = Ia.deCle(choix) ?: Ia.CLAUDE
                    Text(
                        t("Désactivée. Choisissez l'assistant, puis collez sa clé : le serveur la vérifie, puis la garde pour lui seul."),
                        color = P.textePale, fontSize = 12.sp,
                    )
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        for (i in Ia.entries) ChoixIa(i, i == ia) { choix = i.cle }
                    }
                    Text(
                        t("La clé %1\$s commence par %2\$s (%3\$s).").format(ia.nom, ia.prefixe, ia.console),
                        color = P.textePale, fontSize = 12.sp,
                    )
                    OutlinedTextField(
                        saisie, { saisie = it.trim().take(300) },
                        label = { Text(t("Clé de l'API %s").format(ia.nom)) },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        shape = formeChamp,
                        colors = couleursChamp(),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Button(
                        onClick = {
                            Continuite.action("cle", saisie, ia.cle)
                            saisie = ""
                        },
                        enabled = !occupe && ia.accepte(saisie), shape = formeBouton,
                    ) { Text(if (occupe) t("Vérification…") else t("Activer")) }
                }
                null -> Text(t("Un instant…"), color = P.textePale, fontSize = 12.sp)
            }
            Continuite.erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
        }
    }
}

/** Where the messages go, with which models (French; [t] translates). */
private fun texteIa(ia: Ia) = when (ia) {
    Ia.CLAUDE -> "Les messages utiles à l'analyse partent chez Anthropic (API Claude, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent Claude Sonnet 5.5, les brouillons Claude Opus 5.5 : environ 2 ¢ par conversation analysée. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)."
    Ia.GROK -> "Les messages utiles à l'analyse partent chez xAI (API Grok), avec votre clé et à vos frais. Les analyses, les résumés et les brouillons utilisent Grok 4.7. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)."
    Ia.CHATGPT -> "Les messages utiles à l'analyse partent chez OpenAI (API ChatGPT, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent GPT-6.2 Sol, les brouillons GPT-6.3 Astra. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)."
    Ia.GEMINI -> "Les messages utiles à l'analyse partent chez Google (API Gemini), avec votre clé et à vos frais. Les analyses et les résumés utilisent Gemini 4 Hydrogen, les brouillons Gemini 4 Carbon. Prenez la clé d'un projet facturé : sur le palier gratuit, Google peut se servir des messages pour améliorer ses produits. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)."
}

@Composable
private fun ChoixIa(ia: Ia, choisi: Boolean, onClick: () -> Unit) {
    val contenu: @Composable () -> Unit = {
        Image(painterResource(ia.icone), null, Modifier.size(18.dp).clip(formeLogo(18.dp)))
        Spacer(Modifier.width(6.dp))
        Text(ia.nom, color = if (choisi) androidx.compose.ui.graphics.Color.Unspecified else P.texte)
    }
    if (choisi) {
        Button(onClick, shape = formeBouton, contentPadding = PaddingValues(start = 10.dp, end = 14.dp)) { contenu() }
    } else {
        OutlinedButton(onClick, shape = formeBouton, contentPadding = PaddingValues(start = 10.dp, end = 14.dp)) { contenu() }
    }
}
