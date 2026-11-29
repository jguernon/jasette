package ca.jasette.android

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject

/**
 * « Quoi de neuf ? » (What's new?, serveur/PROTOCOLE.md §5.12): my note (or my status)
 * on each service, my contacts' Instagram notes, and the result of
 * the last publication. Everything happens on the main thread ([Depot] posts
 * the bridges' news back to it).
 */
object Notes {
    /** The services that have a note or a status, and their limit (code points). */
    val LIMITES = mapOf(
        "instagram" to 60, "messenger" to 60, "whatsapp" to 139, "telegram" to 70, "bluesky" to 256, "discord" to 128,
    )

    /** Those where the note replaces a bio (the bridge restores the old one on clear). */
    val BIOS = setOf("whatsapp", "telegram", "bluesky", "discord")

    /** My note on a service (`note_moi`); [mainText]: the hand-written note set aside by music. */
    data class NoteMoi(
        val text: String,
        val time: Long,
        val expires: Long,
        val source: String,
        val audience: Int,
        val mainText: String = "",
        val mainTime: Long = 0,
    ) {
        fun active(maintenant: Long) = text.isNotEmpty() && (expires == 0L || expires > maintenant)
    }

    /** An Instagram contact's note (`notes` event). */
    data class NoteContact(val conv: String, val user: String, val username: String, val text: String, val time: Long)

    /** The result of a publication, per service: in progress, ✓, or the error. */
    data class Resultat(val enCours: Boolean, val erreur: String? = null)

    val miennes = mutableStateMapOf<Service, NoteMoi>()
    /** Contacts' notes, per conversation (prefixed id, "i:…"). */
    val contacts = mutableStateMapOf<String, NoteContact>()
    val resultats = mutableStateMapOf<Service, Resultat>()

    /** The Instagram audience: 0 followers I follow back, 1 close friends. Kept on the device. */
    var audience by mutableStateOf(0)
        private set

    private var prefs: android.content.SharedPreferences? = null
    private var seq = 0L
    /** The manual command in progress, per service (req), to show only its result. */
    private val attentes = HashMap<Service, String>()
    private var derniereListe = 0L

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences("reglages", Context.MODE_PRIVATE)
        prefs = p
        audience = p.getInt("notes_audience", 0).coerceIn(0, 1)
    }

    fun choisirAudience(a: Int) {
        audience = a.coerceIn(0, 1)
        prefs?.edit()?.putInt("notes_audience", audience)?.apply()
    }

    /** The compatible services, offered and ready, in the app's order. */
    fun compatibles(): List<Service> = Depot.services.filter { it.cle in LIMITES && Depot.etat(it) == Etat.PRET }

    /** The chosen services (`notes_services`) among the ready compatible ones. */
    fun choisis(): List<Service> {
        val sel = Marques.notesServices
        return compatibles().filter { sel == listOf("tout") || it.cle in sel }
    }

    /** The limit of the most limiting service among [services] (60 without a service). */
    fun limite(services: List<Service>): Int = services.mapNotNull { LIMITES[it.cle] }.minOrNull() ?: 60

    /** My current note: the most recent of the active notes, or null. */
    fun actuelle(maintenant: Long = System.currentTimeMillis()): NoteMoi? =
        miennes.values.filter { it.active(maintenant) }.maxByOrNull { it.time }

    /**
     * The expiry (ms) of my current note: the latest of the services carrying
     * it; null if one of them keeps it without expiry (a bio), or without a note.
     */
    fun echeance(maintenant: Long = System.currentTimeMillis()): Long? {
        val a = actuelle(maintenant) ?: return null
        val memes = miennes.values.filter { it.active(maintenant) && it.text == a.text }
        return if (memes.any { it.expires == 0L }) null else memes.maxOfOrNull { it.expires }
    }

    /** Does the current note of at least one service come from music? */
    fun musicale(maintenant: Long = System.currentTimeMillis()): Boolean =
        miennes.values.any { it.source == "musique" && it.active(maintenant) }

    /** A contact's note to show in the Head (setting on), or null. */
    fun deContact(conv: String): NoteContact? = if (!Marques.notesContacts) null else contacts[conv]

    /**
     * Publishes [texte]: a single `note_set` frame per service, once. [source]:
     * "main" (hand-written) or "musique". Returns the targeted services.
     */
    fun publier(texte: String, source: String = "main", services: List<Service> = choisis()): List<Service> {
        val t = texte.trim()
        if (t.isEmpty()) return emptyList()
        for (s in services) {
            val lim = LIMITES[s.cle] ?: continue
            val req = "n${System.currentTimeMillis()}-${++seq}"
            val cmd = JSONObject().put("cmd", "note_set").put("text", tronquerNote(t, lim)).put("source", source).put("req", req)
            if (s == Service.INSTAGRAM) cmd.put("audience", audience)
            if (source == "main") {
                attentes[s] = req
                resultats[s] = Resultat(true)
            }
            Depot.commande(s, cmd)
        }
        return services
    }

    /**
     * Clears my note: `note_clear` to the services that have one (otherwise to the
     * chosen ones). With [source] "musique", the bridge only clears the music note
     * (and restores the hand-written note set aside, if it is less than 24 h old).
     */
    fun effacer(source: String = "main") {
        val maintenant = System.currentTimeMillis()
        val avec = compatibles().filter { miennes[it]?.active(maintenant) == true }
        val cibles = if (source == "musique") {
            compatibles().filter { miennes[it]?.source == "musique" }.ifEmpty { choisis() }
        } else {
            avec.ifEmpty { choisis() }
        }
        for (s in cibles) {
            val req = "n${System.currentTimeMillis()}-${++seq}"
            val cmd = JSONObject().put("cmd", "note_clear").put("req", req)
            if (source == "musique") cmd.put("source", "musique")
            else {
                attentes[s] = req
                resultats[s] = Resultat(true)
            }
            Depot.commande(s, cmd)
        }
    }

    /** The last publication's results, cleared (the « Moi » screen closes). */
    fun oublierResultats() {
        resultats.keys.filter { resultats[it]?.enCours != true }.forEach { resultats.remove(it) }
    }

    /** `notes_list` to the Instagram bridge, at most every 15 minutes, if the setting is on. */
    fun demanderListe(force: Boolean = false) {
        if (!Marques.notesContacts || Depot.etat(Service.INSTAGRAM) != Etat.PRET) return
        val maintenant = System.currentTimeMillis()
        if (!force && maintenant - derniereListe < 15 * 60_000L) return
        derniereListe = maintenant
        Depot.commande(Service.INSTAGRAM, JSONObject().put("cmd", "notes_list"))
    }

    /** A `note_moi`, `note_result` or `notes` event from a bridge (ids already prefixed). */
    fun recevoir(v: JSONObject, service: Service) {
        when (v.chaine("ev")) {
            "note_moi" -> miennes[service] = NoteMoi(
                v.chaine("text"), v.optLong("time", 0), v.optLong("expires", 0),
                v.chaine("source").ifEmpty { "main" }, v.optInt("audience", 0),
                v.chaine("main_text"), v.optLong("main_time", 0),
            )
            "note_result" -> {
                val req = v.chaine("req")
                // The result of an automatic (music) publication isn't shown.
                if (req.isEmpty() || attentes[service] != req) return
                attentes.remove(service)
                resultats[service] = if (v.optBoolean("ok")) Resultat(false) else
                    Resultat(false, v.chaine("error").ifEmpty { t("La publication a échoué.") })
            }
            "notes" -> {
                if (!Marques.notesContacts || service != Service.INSTAGRAM) return
                val items = v.optJSONArray("items")
                val n = HashMap<String, NoteContact>()
                if (items != null) for (i in 0 until items.length()) {
                    val o = items.optJSONObject(i) ?: continue
                    val conv = o.chaine("conv")
                    val texte = o.chaine("text")
                    if (conv.isEmpty() || texte.isEmpty()) continue
                    n[conv] = NoteContact(conv, o.chaine("user"), o.chaine("username"), texte, o.optLong("time", 0))
                }
                // The list replaces the previous one.
                contacts.keys.filter { it !in n }.forEach { contacts.remove(it) }
                contacts.putAll(n)
            }
        }
    }

    /** The « Afficher les notes de mes contacts » setting changes: when off, everything is forgotten. */
    fun contactsRegles(oui: Boolean) {
        if (!oui) contacts.clear()
        derniereListe = 0
    }

    /** A service is no longer paired (or another mode): its notes are no longer valid. */
    fun oublier(service: Service) {
        miennes.remove(service)
        resultats.remove(service)
        attentes.remove(service)
        if (service == Service.INSTAGRAM) contacts.clear()
    }

    fun vider() {
        miennes.clear()
        contacts.clear()
        resultats.clear()
        attentes.clear()
        derniereListe = 0
    }
}

/** A code point that starts an emoji (Extended_Pictographic, roughly, and flags). */
private fun debutEmoji(c: Int): Boolean =
    (c in 0x1F000..0x1FAFF || c in 0x2600..0x27BF || c in 0x2300..0x23FF || c in 0x2B05..0x2B55 ||
        c in 0x2190..0x21FF || c == 0x2934 || c == 0x2935 || c in 0x25AA..0x25FE || c == 0x203C || c == 0x2049 ||
        c == 0x2122 || c == 0x2139 || c == 0x3030 || c == 0x303D || c == 0x3297 || c == 0x3299 || c == 0xA9 || c == 0xAE) &&
        c !in 0x1F3FB..0x1F3FF

private fun regional(c: Int) = c in 0x1F1E6..0x1F1FF

/** What extends an emoji: variation, skin tone, keycap, tags. */
private fun modificateur(c: Int) = c == 0xFE0F || c == 0xFE0E || c in 0x1F3FB..0x1F3FF || c == 0x20E3 || c in 0xE0020..0xE007F

/**
 * The first emoji of [texte], with its sequences (ZWJ, variation, skin,
 * flags, keycaps "1️⃣"); null if there is none.
 */
fun premierEmoji(texte: String): String? {
    val v = texte.codePoints().toArray()
    var i = 0
    while (i < v.size) {
        val c = v[i]
        val touche = (c in '0'.code..'9'.code || c == '#'.code || c == '*'.code) &&
            (v.getOrNull(i + 1) == 0x20E3 || (v.getOrNull(i + 1) == 0xFE0F && v.getOrNull(i + 2) == 0x20E3))
        if (!touche && !debutEmoji(c)) { i++; continue }
        var fin = i + 1
        if (regional(c)) {
            if (v.getOrNull(fin)?.let(::regional) == true) fin++
        } else {
            while (true) {
                while (v.getOrNull(fin)?.let(::modificateur) == true) fin++
                // ZWJ followed by another emoji: the sequence continues.
                if (v.getOrNull(fin) == 0x200D && v.getOrNull(fin + 1)?.let(::debutEmoji) == true) { fin += 2; continue }
                break
            }
        }
        return String(v, i, fin - i)
    }
    return null
}

/**
 * Is the message only a single emoji (one grapheme: ZWJ, skin, flag,
 * keycap included), spaces removed? It then shows large, without a bubble.
 * Two or more emojis stay ordinary text.
 */
fun emojiSeul(texte: String): Boolean {
    val t = texte.trim()
    if (t.isEmpty()) return false
    val e = premierEmoji(t) ?: return false
    if (e != t) return false
    // A text symbol alone (©, ®, ™, ↔…) is not an emoji without its variation selector.
    val c = e.codePointAt(0)
    return e.codePointCount(0, e.length) > 1 || c >= 0x1F000 || c in 0x2600..0x27BF || c in 0x2B05..0x2B55 || c in 0x2300..0x23FF
}
