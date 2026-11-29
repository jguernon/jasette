package ca.jasette.android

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
) {
    /** Can the service create a group here? X and Bluesky, no. */
    fun creeGroupes(s: Service) = creeGroupes(s, sms)

    /** The service of the group in progress: that of the first person chosen. */
    val verrou: Service? get() = choisis.firstOrNull()?.let { Service.de(it.first) }

    /**
     * Can a chip (null: « Tout ») be tapped? Once a person is
     * chosen, only that of their service.
     */
    fun pucePermise(s: Service?): Boolean {
        val v = verrou
        return v == null || s == v
    }

    /** Chooses a chip; « Tout » or a service without groups exits group mode. */
    fun avecFiltre(s: Service?): ChoixNouveau {
        if (!pucePermise(s)) return this
        val c = copy(filtre = s)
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
        if (idGroupe(id) || !creeGroupes(s) || (verrou != null && verrou != s) || choisis.size >= 50) return this
        return copy(choisis = choisis + (id to nom), filtre = s)
    }

    /** Are this service's results (and the search in the bridges) shown? */
    fun montre(s: Service) = (filtre == null || filtre == s) && (!groupe || creeGroupes(s))

    /** The members for `create_group`: ids without the service prefix. */
    val membres: List<String> get() = choisis.map { (id, _) -> id.removePrefix(Service.de(id).prefixe) }

    /** The « Créer » button: at least two people. */
    val pret: Boolean get() = groupe && choisis.size >= 2

    companion object {
        /** The bridges that can create a group (`create_group` command, §5.6 bis of the protocol). */
        fun creeGroupes(s: Service, sms: Boolean): Boolean =
            s != Service.X && s != Service.BLUESKY && s != Service.REDDIT && s != Service.LINKEDIN && s.creeGroupes && !(s == Service.GOOGLE && sms)

        /** Does the service take a group name at creation? Instagram, no. */
        fun nommeGroupes(s: Service): Boolean = s != Service.INSTAGRAM

        /**
         * A `search` result (prefixed id) that designates a group, not a
         * person: it can't be a member of a new group.
         */
        fun idGroupe(id: String): Boolean {
            val s = Service.de(id)
            val brut = id.removePrefix(s.prefixe)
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
