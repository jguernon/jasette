package ca.jasette.android

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * Automatic grouping of the inbox, app side: the
 * settings (Settings > « Regrouper automatiquement », five boxes unchecked
 * by default, PER DEVICE like « Dans la boîte de réception »), what the
 * detection (GroupesAuto.kt) knows about each conversation, and the inbox
 * rearranged into rows ([repartir]).
 *
 * Promotions (box checked): no notification, not in unread counts nor
 * in Android Auto. Codes, Appointments, Money and Notices keep their
 * notifications.
 */
object RegroupementAuto {
    private const val PREFS = "affichage"

    var codes by mutableStateOf(false)
        private set
    var promos by mutableStateOf(false)
        private set
    var rdv by mutableStateOf(false)
        private set
    var argent by mutableStateOf(false)
        private set
    var avis by mutableStateOf(false)
        private set

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        codes = p.getBoolean("groupe_codes", false)
        promos = p.getBoolean("groupe_promos", false)
        avis = p.getBoolean("groupe_avis", false)
        // Appointments and Money were split out of Notices (2026-11): never chosen
        // on this device, they follow the Notices box.
        rdv = p.getBoolean("groupe_rdv", avis)
        argent = p.getBoolean("groupe_argent", avis)
    }

    fun actif(g: GroupeAuto): Boolean = when (g) {
        GroupeAuto.CODES -> codes
        GroupeAuto.PROMOS -> promos
        GroupeAuto.RDV -> rdv
        GroupeAuto.ARGENT -> argent
        GroupeAuto.AVIS -> avis
    }

    /** At least one box checked. */
    val unActif: Boolean get() = codes || promos || rdv || argent || avis

    fun choisir(ctx: Context, g: GroupeAuto, oui: Boolean) {
        when (g) {
            GroupeAuto.CODES -> codes = oui
            GroupeAuto.PROMOS -> promos = oui
            GroupeAuto.RDV -> rdv = oui
            GroupeAuto.ARGENT -> argent = oui
            GroupeAuto.AVIS -> avis = oui
        }
        ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putBoolean("groupe_${g.cle}", oui).apply()
    }

    /** The kind of each text already seen (code detection isn't free). */
    private val sortesVues = object : LinkedHashMap<String, SorteMessage>(256, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, SorteMessage>?) = size > 4000
    }

    fun sorte(texte: String): SorteMessage = synchronized(sortesVues) {
        sortesVues.getOrPut(texte) { sorteMessage(texte) }
    }

    /**
     * A contact: linked to a card, named by hand, in the phone's
     * contacts, or (Google) a lettered name on a real number — Google
     * Messages only shows a name for a phone contact.
     */
    fun contact(c: Conv): Boolean {
        if (contactPerso(c) != null || Marques.personnesAffichees.any { c.id in it.convs }) return true
        if (c.service != Service.GOOGLE) return false
        if (c.number.isNotEmpty() && Contacts.connu(c.number)) return true
        return Contacts.cleDe(c.number).isNotEmpty() && c.name.any { it.isLetter() }
    }

    /** Never classified: contact, favorite, Head, pinned, group, large space, private, spam. */
    fun exclue(c: Conv): Boolean =
        c.group || c.large || Marques.estFavori(c.id) || Marques.estDansHead(c.id) || Marques.estEpinglee(c.id) ||
            Marques.estPrivee(c.id) || Marques.estEcartee(c.id) || contact(c)

    /** What detection knows about [c]: its known received messages, otherwise its preview. */
    fun entree(c: Conv, msgs: List<Msg>? = Depot.messages[c.id]): EntreeGroupe {
        val recus = msgs.orEmpty().filter { !it.fromMe && it.text.isNotBlank() }.takeLast(MESSAGES_GROUPE_MAX)
        val sortes = if (recus.isNotEmpty()) recus.map { sorte(it.text) }
        else if (!c.fromMe && c.preview.isNotBlank()) listOf(sorte(c.preview)) else emptyList()
        return EntreeGroupe(
            sms = c.service == Service.GOOGLE,
            expediteur = sorteExpediteur(c.name, c.number),
            exclue = exclue(c),
            jAiEcrit = c.fromMe || msgs.orEmpty().any { it.fromMe },
            sortes = sortes,
        )
    }

    /** Never classified, even corrected by hand: group, large space, favorite, Head, pinned, private, spam. */
    fun horsClassement(c: Conv): Boolean =
        c.group || c.large || Marques.estFavori(c.id) || Marques.estDansHead(c.id) || Marques.estEpinglee(c.id) ||
            Marques.estPrivee(c.id) || Marques.estEcartee(c.id)

    /**
     * Its group, box checked or not: the manual correction, otherwise
     * detection (which also leaves aside contacts and conversations where
     * I wrote). Also used for the avatar (list, notifications, Android
     * Auto): an automatic sender shows its group's icon even without
     * grouping.
     */
    fun groupe(c: Conv): GroupeAuto? =
        if (horsClassement(c)) null else groupeFinal(Marques.groupeAuto(c.id), classer(entree(c)))

    /**
     * Before conversations become a contact (which detection leaves out):
     * their detected group, if any, kept as a manual correction, so naming
     * a sender (« TELUS ») doesn't take it out of its group.
     */
    fun garderGroupes(ids: Collection<String>) {
        for (id in ids) {
            if (Marques.groupeAuto(id) != null) continue
            val c = Depot.conv(id) ?: continue
            groupe(c)?.let { Marques.corrigerGroupe(id, it.cle) }
        }
    }

    /** Its group if its box is checked (otherwise null: it stays in the inbox). */
    fun groupeActif(c: Conv): GroupeAuto? {
        if (!unActif) return null
        return groupe(c)?.takeIf { actif(it) }
    }

    /** A grouped promotion: no notification, no unread, no Android Auto. */
    fun promo(c: Conv?): Boolean = c != null && promos && groupeActif(c) == GroupeAuto.PROMOS
}

/** An inbox line: a conversation, or a group's row. */
sealed interface LigneBoite {
    data class Conversation(val conv: Conv) : LigneBoite
    data class Rangee(val groupe: GroupeAuto, val membres: List<Conv>) : LigneBoite
}

/** A group's last received code: (conversation, code), the most recent that has one. */
fun dernierCode(membres: List<Conv>): Pair<Conv, String>? =
    membres.sortedByDescending { it.time }.firstNotNullOfOrNull { c ->
        if (c.fromMe) null else codeVerification(c.preview)?.let { c to it }
    }

/**
 * The rearranged inbox: the first [nbEpingles] (pinned) stay at the
 * top; a group's conversations ([groupeDe] not null) become a
 * single row, placed at the time of its most recent member; the Codes
 * row moves right under the pinned for 15 minutes after a code.
 */
fun repartir(visibles: List<Conv>, nbEpingles: Int, maintenant: Long, groupeDe: (Conv) -> GroupeAuto?): List<LigneBoite> {
    val tete = visibles.take(nbEpingles).map { LigneBoite.Conversation(it) }
    val reste = visibles.drop(nbEpingles)
    val membres = LinkedHashMap<GroupeAuto, MutableList<Conv>>()
    val seules = ArrayList<Pair<Long, LigneBoite>>()
    for (c in reste) {
        val g = groupeDe(c)
        if (g == null) seules += c.time to LigneBoite.Conversation(c) else membres.getOrPut(g) { ArrayList() } += c
    }
    for ((g, l) in membres) {
        val code = if (g == GroupeAuto.CODES) dernierCode(l)?.first?.time ?: 0L else 0L
        val cle = if (g == GroupeAuto.CODES && codesEnHaut(code, maintenant)) Long.MAX_VALUE else l.maxOf { it.time }
        seules += cle to LigneBoite.Rangee(g, l.sortedByDescending { it.time })
    }
    return tete + seules.sortedByDescending { it.first }.map { it.second }
}
