package ca.jasette.android

import org.json.JSONObject

/*
 * The name and photo chosen by hand for a person (the card's pencil,
 * ui/FichePersonne.kt): the `contacts_perso` mark (serveur/PROTOCOLE.md
 * §5.5, "Règle des contacts perso"), like the desktop's src/personne.rs.
 * Without a server, it stays on this phone, like the other marks.
 */

/**
 * A person's name (empty: the service's) and photo (empty: the service's; a
 * server path in client mode, otherwise a file on this phone);
 * [google]: also saved to Google Contacts.
 */
data class ContactPerso(val nom: String = "", val photo: String = "", val google: Boolean = false)

object ContactsPerso {
    /** Like the server: ids ≤ 512 bytes; name ≤ 256 bytes without a line break; path ≤ 1024; 5000 at most. */
    fun nettoyer(m: Map<String, ContactPerso>): Map<String, ContactPerso> {
        val r = LinkedHashMap<String, ContactPerso>()
        for ((id, c) in m.toSortedMap()) {
            if (id.isEmpty() || id.toByteArray().size > 512) continue
            var nom = c.nom.trim()
            if (nom.toByteArray().size > 256 || nom.any { it == '\u0000' || it == '\n' || it == '\r' }) nom = ""
            val photo = if (c.photo.toByteArray().size > 1024 || '\u0000' in c.photo) "" else c.photo
            if (nom.isEmpty() && photo.isEmpty()) continue
            if (r.size >= 5000) break
            r[id] = ContactPerso(nom, photo, c.google)
        }
        return r
    }

    /** `contacts_perso` from a frame, leniently (a malformed entry is skipped). */
    fun lire(o: JSONObject?): Map<String, ContactPerso> {
        if (o == null) return emptyMap()
        val r = HashMap<String, ContactPerso>()
        for (k in o.keys()) {
            val e = o.opt(k) as? JSONObject ?: continue
            r[k] = ContactPerso(e.opt("nom") as? String ?: "", e.opt("photo") as? String ?: "", e.opt("google") as? Boolean ?: false)
        }
        return nettoyer(r)
    }

    fun json(m: Map<String, ContactPerso>): JSONObject = JSONObject().also { o ->
        for ((id, c) in m) {
            val e = JSONObject()
            if (c.nom.isNotEmpty()) e.put("nom", c.nom)
            if (c.photo.isNotEmpty()) e.put("photo", c.photo)
            if (c.google) e.put("google", true)
            o.put(id, e)
        }
    }

    /**
     * The entry that applies to [id]: its own, otherwise that of its person's
     * main conversation, otherwise that of another of its conversations. Returns its key.
     */
    fun de(perso: Map<String, ContactPerso>, personnes: List<Personne>, id: String): Pair<String, ContactPerso>? {
        perso[id]?.let { return id to it }
        val p = personnes.firstOrNull { id in it.convs } ?: return null
        for (x in listOf(p.principal).filter { it.isNotEmpty() } + p.convs) perso[x]?.let { return x to it }
        return null
    }

    /**
     * The key to save under for [groupe]'s card (the anchor first):
     * that of the entry that already applies, otherwise the main one, otherwise the anchor.
     */
    fun cle(perso: Map<String, ContactPerso>, personnes: List<Personne>, groupe: List<String>): String {
        val ancre = groupe.firstOrNull() ?: return ""
        groupe.firstNotNullOfOrNull { de(perso, personnes, it) }?.let { return it.first }
        return personnes.firstOrNull { ancre in it.convs }?.principal?.takeIf { it.isNotEmpty() } ?: ancre
    }

    /**
     * The card's conversations (same number included) linked by hand
     * into a person, created if needed, without touching its main one. A
     * conversation already in another person stays there.
     */
    fun relierFiche(personnes: List<Personne>, groupe: List<String>, idNeuf: String): List<Personne> {
        val ancre = groupe.firstOrNull() ?: return personnes
        if (groupe.size < 2) return personnes
        val libres = groupe.filter { g -> personnes.none { g in it.convs } }
        val p = personnes.toMutableList()
        val i = p.indexOfFirst { ancre in it.convs }.takeIf { it >= 0 } ?: p.indexOfFirst { it.convs.any { c -> c in groupe } }
        if (i >= 0) p[i] = p[i].copy(convs = p[i].convs + libres) else p.add(Personne(idNeuf, libres))
        return Personnes.nettoyer(p)
    }

    /**
     * Saves [nom] (empty: the service's) under [cle]; the photo stays
     * the entry's, unless [photo] is given. With no name or photo, the entry goes.
     */
    fun poser(perso: Map<String, ContactPerso>, cle: String, nom: String, photo: String?, google: Boolean): Map<String, ContactPerso> {
        val e = perso[cle] ?: ContactPerso()
        val m = perso.toMutableMap()
        m[cle] = ContactPerso(nom.trim(), photo ?: e.photo, google)
        return nettoyer(m)
    }

    /** « Rétablir » (Restore): no more entry for any conversation of [groupe]. */
    fun retablir(perso: Map<String, ContactPerso>, personnes: List<Personne>, groupe: List<String>): Map<String, ContactPerso> {
        val m = perso.toMutableMap()
        while (true) {
            val k = groupe.firstNotNullOfOrNull { de(m, personnes, it) }?.first ?: break
            m.remove(k)
        }
        return m
    }

    /** The centered square of an [l]×[h] image: (x, y, side). */
    fun carreCentre(l: Int, h: Int): Triple<Int, Int, Int> {
        val c = minOf(l, h)
        return Triple((l - c) / 2, (h - c) / 2, c)
    }

    /** The subsampling factor (power of 2) that keeps at least [cible] px on [cote]. */
    fun echantillon(cote: Int, cible: Int = 512): Int {
        var e = 1
        while (cote / (e * 2) >= cible) e *= 2
        return e
    }

    /**
     * The local copy of a server photo (set by [Depot] in client
     * mode); null: not there yet. In local mode, the photo is a file.
     */
    @Volatile var resoudre: ((String) -> String?)? = null

    /** The file to show for photo [chemin] (null if it isn't readable here). */
    fun photoLocale(chemin: String): String? {
        if (chemin.isEmpty()) return null
        if (java.io.File(chemin).isFile) return chemin
        return resoudre?.invoke(chemin)
    }
}
