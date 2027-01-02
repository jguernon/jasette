package ca.jasette.android

/** Each service's original account has no prefix. The bridge keeps all other numbers stable. */
internal fun numeroCompte(id: String): String =
    id.removePrefix(Service.de(id).prefixe).substringBefore('~', "").takeIf { (it.toIntOrNull() ?: 0) > 1 } ?: "1"

/**
 * « Nouveau message »: the chosen service chip, group mode and the
 * chosen people (prefixed id, name). Like the desktop's `ChoixNouveau`
 * (src/nouveau.rs): always « Tout » on opening, a single service per
 * group (that of the first person chosen), `create_group` command.
 *
 * [sms]: Google goes through the phone's SMS (PontSms), which doesn't create
 * groups.
 */
data class ChoixNouveau(
    val filtre: Service? = null,
    val groupe: Boolean = false,
    val choisis: List<Pair<String, String>> = emptyList(),
    val sms: Boolean = false,
    val compte: String? = null,
) {
    /** Can the service create a group here? X and Bluesky, no. */
    fun creeGroupes(s: Service) = creeGroupes(s, sms)

    /** The service of the group in progress: that of the first person chosen. */
    val verrou: Service? get() = choisis.firstOrNull()?.let { Service.de(it.first) }

    /**
     * Can a chip (null: « Tout ») be tapped? Once a person is
     * chosen, only that of their service.
     */
    fun pucePermise(s: Service?, numero: String? = null): Boolean {
        val v = verrou
        return v == null || (s == v && (numero == null || numero == numeroCompte(choisis.first().first)))
    }

    /** Chooses a chip; « Tout » or a service without groups exits group mode. */
    fun avecFiltre(s: Service?, numero: String? = null): ChoixNouveau {
        if (!pucePermise(s, numero)) return this
        val c = copy(filtre = s, compte = numero)
        return if (c.groupe && !c.groupeOffert) c.copy(groupe = false, choisis = emptyList()) else c
    }

    /** « Créer un groupe »: only on the chip of a service that can create groups (never « Tout »). */
    val groupeOffert: Boolean get() = filtre?.let { creeGroupes(it) } ?: false

    /** Enters group mode, or leaves it (the chosen people are forgotten). */
    fun basculerGroupe(): ChoixNouveau = when {
        groupe -> copy(groupe = false, choisis = emptyList())
        groupeOffert -> copy(groupe = true)
        else -> this
    }

    fun estChoisi(id: String) = choisis.any { it.first == id }

    /**
     * Adds a person, or removes them if already chosen. The first one sets
     * the group's service (its chip is chosen). Returns `this` if the person is
     * refused (other service, group, service without groups).
     */
    fun basculer(id: String, nom: String): ChoixNouveau {
        if (estChoisi(id)) return copy(choisis = choisis.filter { it.first != id })
        val s = Service.de(id)
        if (filtre == s && !montreId(id)) return this
        if (idGroupe(id) || !creeGroupes(s) || (verrou != null && verrou != s) || choisis.size >= 50) return this
        return copy(choisis = choisis + (id to nom), filtre = s)
    }

    /**
     * Long press on a person: group mode starts with them, on their service
     * (its chip chosen), from any chip, « Tout » included. Null if the
     * person can't be in a new group (service without groups, a group).
     */
    fun commencer(id: String, nom: String): ChoixNouveau? {
        val s = Service.de(id)
        if (idGroupe(id) || !creeGroupes(s)) return null
        if (groupe && verrou == s) return basculer(id, nom)
        return copy(groupe = true, filtre = s, compte = numeroCompte(id), choisis = listOf(id to nom))
    }

    /** Are this service's results (and the search in the bridges) shown? */
    fun montre(s: Service) = (filtre == null || filtre == s) && (!groupe || creeGroupes(s))

    fun montreId(id: String): Boolean {
        val s = Service.de(id)
        if (!montre(s)) return false
        val n = numeroCompte(id)
        return (compte == null || compte == n) && pucePermise(s, n)
    }

    /** The members for `create_group`: ids without the service prefix. */
    val membres: List<String> get() = choisis.map { (id, _) -> id.removePrefix(Service.de(id).prefixe) }

    /** The « Créer » button: at least two people. */
    val pret: Boolean get() = groupe && choisis.size >= 2

    companion object {
        /** The bridges that can create a group (`create_group` command, §5.6 bis of the protocol). */
        fun creeGroupes(s: Service, sms: Boolean): Boolean =
            s != Service.X && s != Service.BLUESKY && s != Service.REDDIT && s != Service.TIKTOK && s != Service.LINKEDIN && s.creeGroupes && !(s == Service.GOOGLE && sms)

        /**
         * The member id (prefixed) of an existing one-to-one conversation, for
         * `create_group`; null when the conversation's id isn't the person's
         * (Instagram and Discord: a thread id) or it's a group.
         */
        fun membreDeConv(c: Conv): String? {
            if (c.group || c.large) return null
            val s = c.service
            val brut = c.id.removePrefix(s.prefixe).removePrefix(numeroCompte(c.id) + "~")
            return when (s) {
                Service.GOOGLE -> c.number.trim().takeIf { it.isNotEmpty() }
                Service.MESSENGER -> brut.takeIf { b -> b.isNotEmpty() && b.all { it.isDigit() } }?.let { c.id }
                Service.WHATSAPP -> c.id.takeIf { brut.endsWith("@s.whatsapp.net") || brut.endsWith("@lid") }
                Service.SIGNAL -> c.id.takeIf { !idGroupe(c.id) }
                Service.TELEGRAM -> c.id.takeIf { brut.startsWith("u") }
                else -> null
            }
        }

        /** Services whose bridge puts the group's photo at creation (`photo`, §5.6 bis). */
        val PHOTO_GROUPE = setOf(Service.WHATSAPP, Service.TELEGRAM, Service.SIGNAL, Service.DISCORD, Service.MESSENGER)

        /** Does the service take a group name at creation? Instagram, no. */
        fun nommeGroupes(s: Service): Boolean = s != Service.INSTAGRAM

        /**
         * A `search` result (prefixed id) that designates a group, not a
         * person: it can't be a member of a new group.
         */
        fun idGroupe(id: String): Boolean {
            val s = Service.de(id)
            val brut = id.removePrefix(s.prefixe).removePrefix(numeroCompte(id) + "~")
            return when (s) {
                Service.WHATSAPP -> brut.endsWith("@g.us") || brut.endsWith("@newsletter") || brut.endsWith("@broadcast")
                // A Signal group: its base64 identifier (44 characters), never a UUID.
                Service.SIGNAL -> brut.length == 44 && '-' !in brut && !brut.startsWith("+")
                // Telegram: g<n> (basic group) or c<n> (channel, supergroup).
                Service.TELEGRAM -> brut.startsWith("g") || brut.startsWith("c")
                else -> false
            }
        }
    }
}

/**
 * The people to show when the bridges found more than [max]: one per service
 * in turn, so that a slower bridge's aren't pushed out by the first ones'
 * (the desktop's `part_egale`). Their order stays the same.
 */
fun partEgale(trouvees: List<Pair<String, String>>, max: Int): List<Pair<String, String>> {
    val rangs = HashMap<Service, Int>()
    return trouvees.withIndex()
        .map { (i, p) -> Triple(rangs.merge(Service.de(p.first), 1, Int::plus)!!, i, p) }
        .sortedBy { it.first }.take(max)
        .sortedBy { it.second }.map { it.third }
}
