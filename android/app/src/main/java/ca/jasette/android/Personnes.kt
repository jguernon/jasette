package ca.jasette.android

import org.json.JSONArray
import org.json.JSONObject

/*
 * The person's card (ui/FichePersonne.kt), like the desktop's src/personne.rs:
 * the same matching rules, done here, locally, without
 * any request to the services (serveur/PROTOCOLE.md §5.5, "Règle des
 * personnes"):
 * - certain: the same phone number (Google, WhatsApp, Signal, Telegram);
 * - suggested: a very close name, or the exact name of a phone contact
 *   that carries the number of one of the person's conversations.
 * Links made by hand (`personnes` mark) and refusals (`personnes_refus`
 * mark) are shared by the Jasette server (Marques.kt).
 */

/** One-to-one conversations, linked by hand, that are the same person. */
data class Personne(val id: String, val convs: List<String>, val principal: String = "")

/** A « Pas la même personne » pair, ordered (the smallest id first). */
typealias Refus = Pair<String, String>

object Personnes {
    /**
     * Like the server: unique person ids (64 bytes at most), each
     * conversation in a single person, 32 conversations at most, at least
     * two, `principal` among them; 2000 people at most.
     */
    fun nettoyer(l: List<Personne>): List<Personne> {
        val r = ArrayList<Personne>()
        val vues = HashSet<String>()
        for (p in l) {
            if (p.id.isEmpty() || p.id.toByteArray().size > 64 || r.any { it.id == p.id }) continue
            val convs = ArrayList<String>()
            for (c in p.convs) {
                if (c.isEmpty() || c.toByteArray().size > 512 || c in vues || c in convs) continue
                if (convs.size >= 32) break
                convs.add(c)
            }
            if (convs.size < 2) continue
            vues.addAll(convs)
            r.add(Personne(p.id, convs, if (p.principal in convs) p.principal else ""))
            if (r.size >= 2000) break
        }
        return r
    }

    /** Like the server: pairs of two different ids, ordered, no duplicates, 5000 at most. */
    fun nettoyerRefus(l: List<Refus>): List<Refus> {
        val r = ArrayList<Refus>()
        for ((a, b) in l) {
            if (a.isEmpty() || b.isEmpty() || a == b) continue
            val p = ranger(a, b)
            if (p !in r) r.add(p)
            if (r.size >= 5000) break
        }
        return r
    }

    fun ranger(a: String, b: String): Refus = if (b < a) b to a else a to b

    /**
     * Union: the people of [dabord] (same id: its own, whole), then
     * those of [ensuite] it doesn't have, minus the conversations already linked.
     */
    fun unir(dabord: List<Personne>, ensuite: List<Personne>): List<Personne> {
        val prises = dabord.flatMap { it.convs }.toSet()
        val r = dabord.toMutableList()
        for (p in ensuite) {
            if (dabord.any { it.id == p.id }) continue
            r.add(p.copy(convs = p.convs.filter { it !in prises }))
        }
        return nettoyer(r)
    }

    /** `personnes` from a frame, leniently (a malformed element is skipped). */
    fun lire(a: JSONArray?): List<Personne> {
        if (a == null) return emptyList()
        val r = ArrayList<Personne>()
        for (i in 0 until a.length()) {
            val o = a.opt(i) as? JSONObject ?: continue
            val id = o.opt("id") as? String ?: continue
            val convs = o.optJSONArray("convs") ?: continue
            r.add(Personne(id, (0 until convs.length()).mapNotNull { convs.opt(it) as? String }, o.opt("principal") as? String ?: ""))
        }
        return nettoyer(r)
    }

    /** `personnes_refus` from a frame: `[a, b]` pairs. */
    fun lireRefus(a: JSONArray?): List<Refus> {
        if (a == null) return emptyList()
        val r = ArrayList<Refus>()
        for (i in 0 until a.length()) {
            val p = a.opt(i) as? JSONArray ?: continue
            if (p.length() != 2) continue
            val x = p.opt(0) as? String ?: continue
            val y = p.opt(1) as? String ?: continue
            r.add(x to y)
        }
        return nettoyerRefus(r)
    }

    fun json(l: List<Personne>): JSONArray = JSONArray().also { a ->
        for (p in l) {
            val o = JSONObject().put("id", p.id).put("convs", JSONArray(p.convs))
            if (p.principal.isNotEmpty()) o.put("principal", p.principal)
            a.put(o)
        }
    }

    fun jsonRefus(l: List<Refus>): JSONArray = JSONArray().also { a -> for ((x, y) in l) a.put(JSONArray().put(x).put(y)) }

    /** A fresh person id: "p", the time in ms, and a bit of randomness. */
    fun nouvelId(): String = "p${System.currentTimeMillis()}${"%04x".format((Math.random() * 0xffff).toInt())}"
}

// ---- Matching ----

/**
 * A number in E.164, North American style for numbers without a country code:
 * `(418) 555-1234`, `418-555-1234`, `1-418-555-1234`, `+1 418 555 1234` →
 * `+14185551234`. Null under 7 digits or beyond 15, or if there are letters.
 */
fun e164(s: String): String? {
    val t = s.trim()
    if (t.any { it.isLetter() }) return null
    var chiffres = t.filter { it in '0'..'9' }
    val plus = t.startsWith("+") || t.startsWith("00")
    if (t.startsWith("00")) chiffres = chiffres.drop(2)
    if (chiffres.length < 7 || chiffres.length > 15) return null
    return when {
        plus -> "+$chiffres"
        chiffres.length == 10 -> "+1$chiffres"
        else -> "+$chiffres"
    }
}

/**
 * The number (E.164) of a one-to-one conversation, if known without asking
 * anything: Google (`number`, otherwise the member or the name if they are a
 * number), WhatsApp (the id `<number>@s.whatsapp.net`), Signal and Telegram
 * (the bridge's `number`; Signal: a `+…` id). The other services don't have one.
 */
fun numeroDe(id: String, numero: String, membre: String?, nom: String): String? {
    val svc = Service.de(id)
    val brut = id.removePrefix(svc.prefixe)
    return when (svc) {
        Service.GOOGLE -> e164(numero) ?: membre?.takeIf { estNumero(it) }?.let { e164(it) } ?: nom.takeIf { estNumero(it) }?.let { e164(it) }
        Service.WHATSAPP -> if (brut.endsWith("@s.whatsapp.net")) e164("+" + brut.removeSuffix("@s.whatsapp.net")) else null
        Service.SIGNAL -> e164(numero) ?: brut.takeIf { it.startsWith("+") }?.let { e164(it) }
        Service.TELEGRAM -> e164(numero)
        else -> null
    }
}

/** The words of a name, folded (no accents or case), without punctuation, sorted. */
fun mots(nom: String): List<String> =
    plier(nom).map { if (it.isLetterOrDigit()) it else ' ' }.joinToString("").split(' ').filter { it.isNotEmpty() }.sorted()

private fun distance(a: String, b: String): Int {
    var ligne = IntArray(b.length + 1) { it }
    for (i in a.indices) {
        val n = IntArray(b.length + 1)
        n[0] = i + 1
        for (j in b.indices) n[j + 1] = if (a[i] == b[j]) ligne[j] else 1 + minOf(ligne[j], ligne[j + 1], n[j])
        ligne = n
    }
    return ligne[b.length]
}

/**
 * Two very close names? Same words (accents, case, punctuation and order
 * ignored); or, for two names of at least two words, an abbreviated word (4 letters
 * at least) or a typo (one letter per 8). A name of
 * fewer than 4 letters or a number isn't compared.
 */
fun nomsProches(a: String, b: String): Boolean {
    if (estNumero(a) || estNumero(b)) return false
    val ma = mots(a)
    val mb = mots(b)
    if (ma.isEmpty() || mb.isEmpty() || ma.sumOf { it.length } < 4 || mb.sumOf { it.length } < 4) return false
    if (ma == mb) return true
    if (ma.size < 2 || ma.size != mb.size) return false
    val restants = mb.toMutableList()
    var egaux = 0
    var abrege = true
    for (m in ma) {
        val i = restants.indexOf(m)
        if (i >= 0) {
            restants.removeAt(i)
            egaux++
            continue
        }
        val k = restants.indexOfFirst { r -> minOf(r.length, m.length) >= 4 && (r.startsWith(m) || m.startsWith(r)) }
        if (k >= 0) restants.removeAt(k) else { abrege = false; break }
    }
    if (abrege && egaux >= 1) return true
    val ja = ma.joinToString(" ")
    val jb = mb.joinToString(" ")
    val tolere = minOf(ja.length, jb.length) / 8
    return tolere >= 1 && distance(ja, jb) <= tolere
}

/** A candidate conversation: one-to-one, not a large space. */
data class Candidat(val id: String, val nom: String, val numero: String?)

/** Why a conversation is on the card. */
enum class LienFiche { ANCRE, MAIN, NUMERO }

/** Why a conversation is suggested. */
enum class Raison { CONTACT, NOM }

/** The person around a conversation: their conversations (the anchor first) and the suggestions. */
data class Groupe(val membres: List<Pair<String, LienFiche>>, val suggestions: List<Pair<String, Raison>>) {
    val ids get() = membres.map { it.first }
}

private fun refuse(refus: List<Refus>, a: String, b: String) = refus.any { (x, y) -> (x == a && y == b) || (x == b && y == a) }

/**
 * The person of [ancre], among [cands]: hand-made links first, then
 * the same number, step by step; a conversation refused with one of the
 * conversations already taken doesn't get in. Then the suggestions (6 at most).
 * [contacts]: (name, E.164 number) of the phone's contacts.
 */
fun regrouper(ancre: String, cands: List<Candidat>, personnes: List<Personne>, refus: List<Refus>, contacts: List<Pair<String, String>>): Groupe {
    val parId = cands.associateBy { it.id }
    if (ancre !in parId) return Groupe(emptyList(), emptyList())
    val membres = mutableListOf(ancre to LienFiche.ANCRE)
    var i = 0
    while (i < membres.size) {
        val x = membres[i].first
        i++
        val voisins = ArrayList<Pair<String, LienFiche>>()
        for (p in personnes) if (x in p.convs) voisins.addAll(p.convs.filter { it != x }.map { it to LienFiche.MAIN })
        val n = parId[x]?.numero
        if (n != null) voisins.addAll(cands.filter { it.id != x && it.numero == n }.map { it.id to LienFiche.NUMERO })
        for ((y, lien) in voisins) {
            if (y !in parId || membres.any { it.first == y } || membres.any { refuse(refus, it.first, y) }) continue
            membres.add(y to lien)
        }
    }
    val numeros = membres.mapNotNull { parId[it.first]?.numero }.toSet()
    val noms = membres.mapNotNull { parId[it.first]?.nom }
    val nomsContacts = contacts.filter { it.second in numeros }.map { mots(it.first) }.filter { it.isNotEmpty() }
    val sugg = ArrayList<Pair<String, Raison>>()
    for (c in cands) {
        if (membres.any { it.first == c.id } || membres.any { refuse(refus, it.first, c.id) } || personnes.any { c.id in it.convs }) continue
        val m = mots(c.nom)
        if (!estNumero(c.nom) && m.isNotEmpty() && m in nomsContacts) sugg.add(c.id to Raison.CONTACT)
        else if (noms.any { nomsProches(it, c.nom) }) sugg.add(c.id to Raison.NOM)
    }
    return Groupe(membres, sugg.sortedBy { it.second == Raison.NOM }.take(6))
}

/**
 * « Lier » (or « Oui » on a suggestion): [x] joins the card's person
 * ([groupe]: its conversations, the anchor first). Removed from any
 * other person; the person is created if needed; refusals between [x] and
 * the card are erased.
 */
fun lier(personnes: List<Personne>, refus: List<Refus>, groupe: List<String>, x: String, idNeuf: String): Pair<List<Personne>, List<Refus>> {
    val ancre = groupe.firstOrNull() ?: return personnes to refus
    if (x in groupe) return personnes to refus
    val p = personnes.map { it.copy(convs = it.convs - x) }.toMutableList()
    val i = p.indexOfFirst { ancre in it.convs }.takeIf { it >= 0 } ?: p.indexOfFirst { it.convs.any { c -> c in groupe } }
    if (i >= 0) p[i] = p[i].copy(convs = p[i].convs + x) else p.add(Personne(idNeuf, listOf(ancre, x)))
    val r = refus.filterNot { (a, b) -> (a == x && b in groupe) || (b == x && a in groupe) }
    return Personnes.nettoyer(p) to r
}

/** « Délier » [x]: removed from its person, and a refusal between it and each other conversation on the card. */
fun delier(personnes: List<Personne>, refus: List<Refus>, groupe: List<String>, x: String): Pair<List<Personne>, List<Refus>> =
    Personnes.nettoyer(personnes.map { it.copy(convs = it.convs - x) }) to refuser(refus, groupe, x)

/** « Pas la même personne »: a refusal between [x] and each conversation on the card. */
fun refuser(refus: List<Refus>, groupe: List<String>, x: String): List<Refus> =
    Personnes.nettoyerRefus(refus + groupe.filter { it != x }.map { Personnes.ranger(it, x) })

/**
 * The main conversation of [id]'s person, if a main one is chosen
 * (and still linked): its name and photo then apply to all.
 */
fun principalDe(personnes: List<Personne>, id: String): String? {
    val p = personnes.firstOrNull { id in it.convs } ?: return null
    return p.principal.takeIf { it.isNotEmpty() && it != id && it in p.convs }
}

/** The main conversation of [conv]'s person (never for a group). */
fun principaleDe(conv: Conv): Conv? {
    if (conv.group || conv.large) return null
    return principalDe(Marques.personnesAffichees, conv.id)?.let { Depot.conv(it) }?.takeIf { !it.group }
}

/**
 * The name and photo chosen by hand for [conv] (the card's pencil). A group:
 * its photo only, kept by Jasette when the service can't change it (the group card).
 */
fun contactPerso(conv: Conv): ContactPerso? = when {
    conv.large -> null
    conv.group -> Marques.contactsPerso[conv.id]?.takeIf { it.photo.isNotEmpty() }?.copy(nom = "")
    else -> ContactsPerso.de(Marques.contactsAffiches, Marques.personnesAffichees, conv.id)?.second
}

/** The photo chosen by hand for [conv] (a file readable here), if there is one. */
fun photoPerso(conv: Conv): String? = contactPerso(conv)?.photo?.let { ContactsPerso.photoLocale(it) }

/**
 * The name shown everywhere for [conv]: the one chosen by hand (the card's
 * pencil), otherwise that of its person's main conversation, otherwise its own (empty
 * if it has none). Search also finds the original name.
 */
fun nomAffiche(conv: Conv): String =
    contactPerso(conv)?.nom?.takeIf { it.isNotEmpty() } ?: principaleDe(conv)?.let(Depot::nomService)?.trim()?.takeIf { it.isNotEmpty() } ?: Depot.nomService(conv)

/** « Utiliser ce nom et cette photo »: [x] becomes the person's main name (created if needed). */
fun choisirPrincipal(personnes: List<Personne>, groupe: List<String>, x: String, idNeuf: String): List<Personne> {
    val ancre = groupe.firstOrNull() ?: return personnes
    val p = personnes.toMutableList()
    var i = p.indexOfFirst { ancre in it.convs }.takeIf { it >= 0 } ?: p.indexOfFirst { it.convs.any { c -> c in groupe } }
    if (i < 0) {
        p.add(Personne(idNeuf, groupe.filter { g -> personnes.none { g in it.convs } }))
        i = p.size - 1
    }
    val convs = if (x in p[i].convs) p[i].convs else p[i].convs + x
    p[i] = p[i].copy(convs = convs, principal = x)
    return Personnes.nettoyer(p)
}
