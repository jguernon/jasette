package ca.jasette.android

/**
 * A projected id opens the active inbox. The identity key is used only for
 * shared marks. A local Android thread id must never leave this phone.
 */
internal class LiensSms {
    private val visibles = mutableMapOf<String, String>()
    private val origines = mutableMapOf<String, String>()
    private val google = mutableMapOf<String, String>()

    fun fil(id: String) = visibles[id] ?: id
    fun identite(id: String) = origines[id] ?: id
    fun googleDe(id: String) = google[id]

    fun personnes(liste: List<Personne>) = if (visibles.isEmpty()) liste else liste.map { p ->
        p.copy(convs = p.convs.map(::fil).distinct(), principal = fil(p.principal))
    }

    fun contacts(liste: Map<String, ContactPerso>) = if (visibles.isEmpty()) liste else buildMap {
        for ((id, contact) in liste) {
            val cible = fil(id)
            if (cible !in this || id == identite(cible)) put(cible, contact)
        }
    }

    companion object {
        fun numero(c: Conv): String? {
            if (c.group || c.large || c.archived || c.service != Service.GOOGLE) return null
            return numeroDe(c.id, c.number, c.members.firstOrNull(), c.name)
        }

        fun calculer(
            smsActif: Boolean, fils: List<Conv>, fichesGoogle: Collection<Conv>, cleRelais: String?,
            retours: Map<String, String>, personnes: List<Personne>, refus: List<Refus>,
            contacts: Set<String>, exclue: (String) -> Boolean,
        ): LiensSms {
            val liens = LiensSms()
            val groupes = personnes.flatMap { p -> p.convs.map { it to p } }.toMap()
            fun associer(cible: String, ids: List<String>, google: String?) {
                val membres = ids.mapNotNull { groupes[it] }.distinct()
                if (membres.size > 1 || ids.any(exclue)) return
                val famille = ids + membres.flatMap { it.convs }
                if (refus.any { (a, b) -> a in famille && b in famille }) return
                val cle = ids.firstOrNull { it in groupes } ?: ids.firstOrNull { it in contacts } ?: ids.first()
                for (id in ids) {
                    if (id != cible) liens.visibles[id] = cible
                    if (id != cle) liens.origines[id] = cle
                }
                if (google != null && cible != google) liens.google[cible] = google
            }
            val google = (if (smsActif) fichesGoogle else fils)
                .filter { it.id.toLongOrNull() != null && !exclue(it.id) }
                .groupBy(::numero)
            if (!smsActif) {
                // Only marks previously verified on this device can follow a
                // switch back. Never use this index to address a local SMS.
                if (retours.isEmpty()) return liens
                val parNumero = retours.entries.groupBy({ it.value }, { it.key })
                for ((n, candidats) in google) {
                    if (n == null) continue
                    val id = candidats.singleOrNull()?.id ?: continue
                    val anciens = parNumero[CacheMarques.empreinteNumero(n)] ?: continue
                    if (anciens.isNotEmpty()) associer(id, listOf(id) + anciens, id)
                }
                return liens
            }
            val locaux = fils.filter { SmsJson.threadDe(it.id) != null && !exclue(it.id) }.groupBy(::numero)
            for ((n, candidats) in locaux) {
                if (n == null) continue
                val local = candidats.singleOrNull() ?: continue
                val id = google[n]?.singleOrNull()?.id
                // The relay id binds this exact recipient and thread to this phone.
                val relais = cleRelais?.let {
                    "sms:" + RelaisSms.id(it, requireNotNull(SmsJson.threadDe(local.id)), local.number)
                }
                if (id != null || relais != null) associer(local.id, listOfNotNull(id, relais, local.id), id)
            }
            return liens
        }
    }
}
