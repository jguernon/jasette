package ca.jasette.android

import org.json.JSONObject

/*
 * The trash (like the desktop's src/poubelle.rs): « Effacer » (the
 * conversation's menu, or the « Poubelle » swipe) hides a conversation
 * without deleting anything at the service. Like a spam conversation
 * (Spam.kt), it leaves the inbox, automatic groups, the Head, favorites
 * and pinned; its new messages don't bring it back, never notify and
 * don't count as unread.
 *
 * Shared `poubelle` mark (Marques.poubelle, PROTOCOLE.md §5.5): id → time
 * (ms). Positive: in the trash, listed in Settings > Poubelle, where
 * « Remettre » takes it out. « Vider » turns those times negative: hidden
 * for good on every device, listed nowhere; the server keeps the entries
 * so that the conversations never come back.
 */

/** The mark normalized as by the server: clean ids, no zero time. */
fun nettoyerPoubelle(m: Map<String, Long>): Map<String, Long> =
    m.filter { (k, v) -> k.isNotEmpty() && k.toByteArray().size <= 512 && v != 0L && v != Long.MIN_VALUE }

/** {id: time} from a JSON object; non-numeric values are ignored. */
fun lirePoubelle(o: JSONObject): Map<String, Long> {
    val r = HashMap<String, Long>()
    for (k in o.keys()) {
        val v = o.opt(k) as? Number ?: continue
        r[k] = v.toLong()
    }
    return nettoyerPoubelle(r)
}

/** The ids still in the trash (not emptied), most recently put there first. */
fun dansLaPoubelle(m: Map<String, Long>): List<String> =
    m.filter { it.value > 0 }.entries.sortedWith(compareByDescending<Map.Entry<String, Long>> { it.value }.thenBy { it.key }).map { it.key }

/**
 * « Vider »: what was in the trash becomes hidden for good (the opposite of
 * [maintenant]); what was already emptied does not move.
 */
fun viderPoubelle(m: Map<String, Long>, maintenant: Long): Map<String, Long> =
    m.mapValues { (_, v) -> if (v > 0) -maxOf(maintenant, 1L) else v }
