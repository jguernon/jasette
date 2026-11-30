package ca.jasette.android

import org.json.JSONObject

/*
 * Per-conversation spam (like the desktop's src/spam.rs): « Marquer comme
 * spam » (conversation menu, right under « Classer… ») files the
 * conversation in the Spam folder (Settings > Spam) and mutes it
 * forever. It leaves the inbox, automatic groups, the
 * Head, favorites, pinned and archives; its new messages don't
 * come back there, never notify (no sound, vibration or Android Auto)
 * and don't count as unread.
 *
 * Shared `spam` mark (Marques.spam, PROTOCOLE.md §5.5): id → time (ms)
 * of marking. « Ce n'est pas du spam » removes the mark and the endless
 * mute set with it. A deleted conversation keeps its mark: if
 * the sender writes again, it goes straight back to Spam.
 *
 * For a one-to-one Google Messages conversation (SMS/RCS), the confirmation
 * also offers « Marquer comme spam et envoyer STOP »: the exact text STOP goes out
 * through the ordinary send (Depot.envoyer), only on that tap.
 */

/** The text sent to unsubscribe from mass SMS sends. */
const val TEXTE_STOP = "STOP"

/** The mark normalized as by the server: clean ids, nothing negative. */
fun nettoyerSpam(m: Map<String, Long>): Map<String, Long> =
    m.filter { (k, v) -> k.isNotEmpty() && k.toByteArray().size <= 512 && v >= 0 }

/** {id: time of marking} from a JSON object; non-numeric values are ignored. */
fun lireSpam(o: JSONObject): Map<String, Long> {
    val r = HashMap<String, Long>()
    for (k in o.keys()) {
        val v = o.opt(k) as? Number ?: continue
        r[k] = v.toLong()
    }
    return nettoyerSpam(r)
}

/** « Envoyer STOP » is only offered for a one-to-one Google Messages (SMS/RCS) conversation. */
fun stopOffert(id: String, groupe: Boolean, grand: Boolean): Boolean =
    Service.de(id) == Service.GOOGLE && !groupe && !grand

fun stopOffert(c: Conv): Boolean = stopOffert(c.id, c.group, c.large)

/** The folder's conversations that can be deleted (the service can do it) and those that remain. */
fun aViderSpam(l: List<Conv>): Pair<List<Conv>, List<Conv>> = l.partition { it.peutSupprimer }

object Spam {
    /** The Spam folder: inbox and archives (not private ones), most recently marked first. */
    val liste: List<Conv>
        get() = (Depot.convs + Depot.archives).filter { Marques.estSpam(it.id) && !Marques.estPrivee(it.id) && !Marques.estEnPoubelle(it.id) }
            .distinctBy { it.id }
            .sortedWith(compareByDescending<Conv> { Marques.spam[it.id] ?: 0L }.thenByDescending { it.time })

    /**
     * Marks [c] as spam; [stop]: also sends STOP (Google one-to-one
     * only, on explicit tap), through the ordinary send.
     */
    fun marquer(c: Conv, stop: Boolean) {
        if (stop && stopOffert(c)) Depot.envoyer(c.id, TEXTE_STOP)
        Marques.marquerSpam(c.id)
    }

    /** « Tout vider »: deletes those whose service allows it (like « Supprimer »); returns their count. */
    fun vider(): Int {
        val (oui, _) = aViderSpam(liste)
        for (c in oui) Depot.supprimer(c.id)
        return oui.size
    }
}
