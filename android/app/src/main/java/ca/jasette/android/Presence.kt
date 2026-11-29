package ca.jasette.android

/**
 * A one-to-one conversation's online presence (serveur/PROTOCOLE.md,
 * §5.10): the `presence` event of the Messenger, Instagram, WhatsApp and
 * Telegram bridges. Kept by [Depot.presences]; displayed only if
 * [Marques.presenceEnLigne].
 */
data class Presence(val online: Boolean, val lastActive: Long)

/**
 * Someone is typing in a conversation (the `typing` event, PROTOCOLE.md
 * §5.11): their name (groups, if known) and the time of the last news.
 */
data class Ecrit(val nom: String, val depuis: Long)

/** No news for 6 s, the "…" go away (in case `on:false` never comes). */
const val ECRIT_DUREE_MS = 6_000L

/** Beyond this, « Actif il y a… » no longer says anything. */
private const val ACTIVITE_MAX_MS = 24L * 3600 * 1000

/** « Actif maintenant », « Actif il y a 12 min », « Actif il y a 3 h », or null (unknown, over 24 h). */
fun texteActivite(p: Presence, maintenant: Long, anglais: Boolean = Langue.anglais): String? {
    if (p.online) return if (anglais) "Active now" else "Actif maintenant"
    if (p.lastActive <= 0) return null
    val ecart = (maintenant - p.lastActive).coerceAtLeast(0)
    if (ecart >= ACTIVITE_MAX_MS) return null
    val minutes = (ecart / 60_000).coerceAtLeast(1)
    return if (minutes < 60) {
        if (anglais) "Active $minutes min ago" else "Actif il y a $minutes min"
    } else {
        val heures = minutes / 60
        if (anglais) "Active $heures h ago" else "Actif il y a $heures h"
    }
}
