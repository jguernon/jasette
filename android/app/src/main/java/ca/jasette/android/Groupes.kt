package ca.jasette.android

/*
 * The Groups tab (serveur/PROTOCOLE.md §5.13): the inbox rule
 * for large spaces (`large`), and the layout of the Groups
 * screen. Nothing here touches the app state: pure functions,
 * tested by GroupesTest (JVM).
 */

/**
 * The inbox rule (§5.13): "the inbox is
 * chat". A conversation without `large` always goes there (and never into
 * Groups); a `large` one never goes there, even with a mention, a reply to
 * me or a pin: its mentions are seen in the Groups tab.
 */
fun dansBoiteDeReception(c: Conv): Boolean = !c.large

/** A received message that needs my attention: it mentions me or replies to me. */
fun demandeAttention(m: Msg): Boolean = !m.fromMe && (m.mentionsMe || m.replyToMe)

/**
 * Should [m] be notified? (§5.13, point 4) A `large` conversation (Channels
 * tab) never notifies, even on a mention: the tab's "@" badge
 * is enough. The others, as before.
 */
fun notifierMessage(c: Conv?, @Suppress("UNUSED_PARAMETER") m: Msg): Boolean =
    c == null || !c.large

/** The known kinds of large spaces (`kind`, §5.13). Any other value: generic icon. */
object Sorte {
    const val SERVEUR = "server"
    const val CANAL = "channel"
    const val SUPERGROUPE = "supergroup"
    const val COMMUNAUTE = "community"
    const val GROUPE_COMMUNAUTE = "community_group"
    const val CHAINE = "newsletter"
    const val DISCUSSION_COMMUNAUTE = "community_chat"
    const val DIFFUSION = "broadcast"
    /** The open-protocol channels (pont-irc/SALONS.md §1): IRC channel, Matrix room, XMPP MUC, Zulip topic. */
    const val SALON_IRC = "irc_channel"
    const val SALON_MATRIX = "room"
    const val SALON_XMPP = "muc"
    const val SUJET = "topic"

    /** A chat channel shown with « # » (Discord room, IRC channel, Matrix room, XMPP room, Zulip topic). */
    fun diese(kind: String) = kind == SALON_IRC || kind == SALON_MATRIX || kind == SALON_XMPP || kind == SUJET
}

/**
 * A parent space (§5.13, rule 3): a Discord server, a WhatsApp
 * community, a Facebook Group… from any service, and its rooms.
 */
data class EspaceParent(
    val service: Service,
    /** The parent's id, unprefixed (`g<guild>`, `4101@g.us`). */
    val parent: String,
    /** Its name: the first non-empty `parent_name`, otherwise the parent conversation's; "" if unknown (see [generique]). */
    val nom: String,
    /** The rooms (`large` conversations whose `parent` it is), without the parent conversation. */
    val salons: List<Conv>,
    /** The parent conversation, if it is itself a large space in the list (WhatsApp community): at the top. */
    val tete: Conv? = null,
) {
    /** The parent's prefixed id, like a conversation's (its icon: `avatars[id]`). */
    val id get() = service.prefixe + parent
    /** The parent and its rooms, each once. */
    val tous: List<Conv> get() = listOfNotNull(tete) + salons
    /** The name to show when [nom] is empty (French text, translated at display time). */
    val generique get() = when {
        tous.any { it.kind == Sorte.SERVEUR } -> "Serveur"
        tous.any { Sorte.diese(it.kind) } -> "Salons"
        else -> "Communauté"
    }
    /** The unread rooms. */
    val nonLus get() = tous.count { it.unread }
    /** Unread mentions, counted once per room. */
    val mentions get() = tous.sumOf { it.mentions }
    val temps get() = tous.maxOfOrNull { it.time } ?: 0L
}

/** A line in a service's section of the Groups screen. */
sealed interface LigneGroupes {
    val temps: Long
    /** A space without a parent (channel, supergroup, broadcast channel…). */
    data class Espace(val c: Conv) : LigneGroupes {
        override val temps get() = c.time
    }
    /** A parent (server, community): tapping it opens its rooms. */
    data class Parent(val e: EspaceParent) : LigneGroupes {
        override val temps get() = e.temps
    }
}

private fun parNom(a: String, b: String) = plier(a).compareTo(plier(b))

/**
 * The parents of [service]'s large spaces (§5.13, rule 3): the
 * `large` conversations of the same `parent` gathered; the parent conversation,
 * if it is in the list and has no parent itself, in [EspaceParent.tete].
 */
fun parents(service: Service, convs: List<Conv>): List<EspaceParent> {
    val grands = convs.filter { it.large && it.service == service }.distinctBy { it.id }
    val enfants = grands.filter { it.parent.isNotEmpty() }.groupBy { it.parent }
    return enfants.map { (p, salons) ->
        val tete = grands.firstOrNull { it.id == service.prefixe + p && it.parent.isEmpty() }
        val nom = salons.firstOrNull { it.parentName.isNotEmpty() }?.parentName
            ?: tete?.name?.takeIf { it.isNotEmpty() }
            ?: grands.firstOrNull { it.id == service.prefixe + p }?.name
            ?: ""
        EspaceParent(service, p, nom, salons.filter { it.id != tete?.id }, tete)
    }
}

/** The parents of all services. */
fun tousLesParents(convs: List<Conv>): List<EspaceParent> =
    convs.filter { it.large }.map { it.service }.distinct().flatMap { parents(it, convs) }

/** The parent space with prefixed id [id] ("d:g81", "w:4101@g.us"), or null. */
fun parentDe(id: String, convs: List<Conv>): EspaceParent? =
    parents(Service.de(id), convs).firstOrNull { it.id == id }

/**
 * The parent space (prefixed id) to open to show [c]: that of its
 * `parent`, or its own if it is itself the parent of other spaces; null otherwise.
 */
fun espaceDe(c: Conv, convs: List<Conv>): String? {
    if (!c.large) return null
    if (c.parent.isNotEmpty()) return c.service.prefixe + c.parent
    val sansPrefixe = c.id.removePrefix(c.service.prefixe)
    return if (convs.any { it.large && it.service == c.service && it.parent == sansPrefixe }) c.id else null
}

/**
 * A parent's rooms, by category (§5.13): rooms without a category
 * first, then the categories by `section_order` (then name); within each,
 * by `order`, then name. Returns (category, rooms); "" for "no category".
 */
fun rangerSalons(salons: List<Conv>): List<Pair<String, List<Conv>>> {
    val parSalon = Comparator<Conv> { a, b ->
        a.order.compareTo(b.order).let { if (it != 0) it else parNom(a.name, b.name) }
    }
    val groupes = salons.groupBy { it.section }
    val sections = groupes.keys.sortedWith { a, b ->
        when {
            a.isEmpty() && b.isEmpty() -> 0
            a.isEmpty() -> -1
            b.isEmpty() -> 1
            else -> {
                val oa = groupes[a]!!.minOf { it.sectionOrder }
                val ob = groupes[b]!!.minOf { it.sectionOrder }
                oa.compareTo(ob).let { if (it != 0) it else parNom(a, b) }
            }
        }
    }
    return sections.map { it to groupes[it]!!.sortedWith(parSalon) }
}

/**
 * The lines of a service's section (§5.13, generic rules, none
 * specific to a service): one line per parent (its rooms and the parent
 * conversation below), one line per parentless space, together, from most
 * recent to oldest. Only `large` conversations count.
 */
fun lignesService(service: Service, convs: List<Conv>): List<LigneGroupes> {
    val grands = convs.filter { it.large && it.service == service }.distinctBy { it.id }
    if (grands.isEmpty()) return emptyList()
    val ps = parents(service, grands)
    val pris = HashSet<String>()
    for (p in ps) p.tous.forEach { pris.add(it.id) }
    val lignes = ps.map { LigneGroupes.Parent(it) } + grands.filter { it.id !in pris }.map { LigneGroupes.Espace(it) }
    return lignes.sortedByDescending { it.temps }
}

/** The number of unread spaces of a service (the Groups section). */
fun espacesNonLus(service: Service, convs: List<Conv>): Int = convs.count { it.large && it.service == service && it.unread }

/**
 * « Tout marquer comme lu » (§5.13): the large spaces of [service]'s section
 * (or, with [parent], a prefixed id, those of that parent and the parent
 * conversation) that have unread messages or mentions, excluding private ones.
 */
fun aMarquerLus(
    service: Service,
    convs: List<Conv>,
    parent: String? = null,
    privee: (String) -> Boolean = { false },
): List<Conv> = convs.filter { c ->
    c.large && c.service == service && (c.unread || c.mentions > 0) && !privee(c.id) &&
        (parent == null || c.id == parent || (c.parent.isNotEmpty() && service.prefixe + c.parent == parent))
}.distinctBy { it.id }
