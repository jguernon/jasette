package ca.jasette.android

import org.json.JSONObject

/*
 * The trash (like the desktop's src/poubelle.rs): « Effacer » (the
 * conversation's menu, or the « Poubelle » swipe) hides a conversation
 * without deleting anything at the service. It leaves the inbox, automatic
 * groups, the Head, favorites and pinned, and doesn't notify. Unlike spam
 * (Spam.kt), which blocks for good, it only removes the conversation as it
 * is: a message newer than the moment it was put in the trash brings it
 * back (the person writes again: it comes back, and notifies).
 *
 * Shared `poubelle` mark (Marques.poubelle, PROTOCOLE.md §5.5): id → time
 * (ms). Positive: in the trash, listed in Settings > Poubelle, where
 * « Remettre » takes it out. « Vider » turns that time negative (same
 * moment): listed nowhere any more, still hidden on every device until a
 * newer message comes. Hidden or not is decided from the conversation's
 * last message time, the same way on every device.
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

/**
 * Is [id], whose last message is from [derniere] (ms; 0: unknown), hidden by
 * the trash (in it, or emptied, and nothing newer since)?
 */
fun cacheeParPoubelle(m: Map<String, Long>, id: String, derniere: Long): Boolean {
    val t = m[id] ?: return false
    return derniere <= kotlin.math.abs(t)
}

/** The ids still in the trash (not emptied, not come back), most recently put there first. */
fun dansLaPoubelle(m: Map<String, Long>, derniere: (String) -> Long = { 0L }): List<String> =
    m.filter { it.value > 0 && cacheeParPoubelle(m, it.key, derniere(it.key)) }.entries
        .sortedWith(compareByDescending<Map.Entry<String, Long>> { it.value }.thenBy { it.key }).map { it.key }

/**
 * « Vider »: what is in the trash is listed nowhere any more (its time turns
 * negative, same moment: still hidden until a newer message); what came back
 * meanwhile leaves the mark.
 */
fun viderPoubelle(m: Map<String, Long>, derniere: (String) -> Long = { 0L }): Map<String, Long> =
    m.filter { (k, v) -> v < 0 || derniere(k) <= v }.mapValues { (_, v) -> if (v > 0) -v else v }
