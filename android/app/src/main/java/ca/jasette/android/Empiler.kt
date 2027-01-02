package ca.jasette.android

import android.content.Context
import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/*
 * The inbox header's stacked_on / stacked_off button (like the desktop's
 * `empiler`): the conversations of a person linked by hand (the person's
 * card, « Lier ») become one row in the Inbox list, their newest (an unread
 * one first); its service badge stays whole, with a fake stack of cards
 * behind it, one per other service (4 at most). Kept on this device.
 */
object Empiler {
    private const val PREFS = "empiler"
    private const val ACTIF = "actif"
    private var prefs: SharedPreferences? = null

    var actif by mutableStateOf(false)
        private set

    fun charger(ctx: Context) {
        if (prefs != null) return
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        actif = p.getBoolean(ACTIF, false)
    }

    fun basculer() {
        actif = !actif
        prefs?.edit()?.putBoolean(ACTIF, actif)?.commit()
    }

    /** At least one person linked by hand. */
    fun liees(): Boolean = Marques.personnesAffichees.any { it.convs.size > 1 }

    /**
     * One row per linked person: the head conversation stays at its place, the
     * others leave the list. The map gives, per head, how many other services
     * it hides (for the fake stack, 4 at most).
     */
    fun empiler(l: List<Conv>): Pair<List<Conv>, Map<String, Int>> {
        val personnes = Marques.personnesAffichees.filter { it.convs.size > 1 }
        if (personnes.isEmpty()) return l to emptyMap()
        val parPersonne = HashMap<Int, MutableList<Conv>>()
        for (c in l) {
            val i = personnes.indexOfFirst { c.id in it.convs }
            if (i >= 0) parPersonne.getOrPut(i) { ArrayList() }.add(c)
        }
        val retirees = HashSet<String>()
        val piles = HashMap<String, Int>()
        for ((i, groupe) in parPersonne) {
            if (groupe.size < 2) continue
            val tri = groupe.sortedWith(compareBy<Conv>({ !it.unread }, { -it.time }))
            val tete = tri[0]
            for (c in tri.drop(1)) retirees.add(c.id)
            // The person's services, from their links (not from what this device's
            // list holds): the same stack on every device.
            val autres = personnes[i].convs.map { Service.de(it) }.filter { it != tete.service }.toSet()
            if (autres.isNotEmpty()) piles[tete.id] = minOf(autres.size, 4)
        }
        return l.filter { it.id !in retirees } to piles
    }
}
