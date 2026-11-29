package ca.jasette.android

// Automatic grouping of the inbox (Settings >
// « Regrouper automatiquement », off by default): senders of
// verification codes (🔐 Codes), ads (🏷️ Promotions),
// appointments (📅 Rendez-vous: confirmations and reminders), money
// (💵 Argent: transfers, deposits, withdrawals, purchases, balance, pay) and notices
// (📦 Avis: deliveries, invoices, alerts) each become a single
// collapsible row of the inbox.
//
// The same logic, step by step, as src/groupes_auto.rs (desktop); both
// sides read the same test cases: assets/essais/groupes-auto.txt
// (GroupesAutoTest.kt). Any change is made on both sides.
//
// Everything is decided locally, without AI or external service, per SENDER:
// 1. each received message gets a kind ([sorteMessage]): a
//    verification code (Codes.kt), a promo, an appointment, money, a
//    notice, or nothing;
// 2. the sender is a short code, an alphanumeric name or an ordinary
//    sender ([sorteExpediteur]);
// 3. [classer] decides from the last received messages: at least two that
//    agree (three outside SMS for an ordinary sender), at least
//    half; a single code is enough from a short code or a name. Appointments,
//    Money and Notices count together against promos, then the most frequent
//    of the three wins (on a tie: Money, then Appointments, then Notices).
// Never classified (the caller says so through `exclue`): contact, favorite, Head,
// pinned, group, large space, private; nor a conversation where I wrote.
// The manual correction (`groupes_auto` mark) always wins ([groupeFinal]).

/** An inbox group. */
/** `fond` and `fondEga`: its circle's color, like the Settings tiles. */
enum class GroupeAuto(val cle: String, val fond: Long, val fondEga: Long) {
    CODES("codes", 0x8b5cf6, 0xaa00aa),
    PROMOS("promos", 0xec4899, 0xaa00aa),
    RDV("rdv", 0x0ea5e9, 0x00aaaa),
    ARGENT("argent", 0x16a34a, 0x00aa00),
    AVIS("avis", 0xf59e0b, 0xaa5500);

    /** Its row's title (to translate with t()). */
    val titre: String get() = when (this) {
        CODES -> "Codes"
        PROMOS -> "Promotions"
        RDV -> "Rendez-vous"
        ARGENT -> "Argent"
        AVIS -> "Avis"
    }

    /** Its name in Settings and the « Classer » window (to translate with t()). */
    val nomLong: String get() = if (this == CODES) "Codes de vérification" else titre

    /** Its detail, in small print (to translate with t()), or null. */
    val precision: String? get() = when (this) {
        CODES, PROMOS -> null
        RDV -> "confirmations, rappels"
        ARGENT -> "virements, dépôts, achats, solde, paie"
        AVIS -> "livraisons, factures, alertes"
    }

    /** « Ce n'est pas un code »: take it out of its group (to translate with t()). */
    val pasUn: String get() = when (this) {
        CODES -> "Ce n'est pas un code"
        PROMOS -> "Ce n'est pas une promo"
        RDV -> "Ce n'est pas un rendez-vous"
        ARGENT -> "Ce n'est pas de l'argent"
        AVIS -> "Ce n'est pas un avis"
    }
}

/**
 * A value of the `groupes_auto` mark: [Correction] "put in g" (g
 * null: "aucun", never grouped); null: unknown value.
 */
data class Correction(val groupe: GroupeAuto?)

fun lireCorrection(v: String?): Correction? = when (v) {
    "codes" -> Correction(GroupeAuto.CODES)
    "promos" -> Correction(GroupeAuto.PROMOS)
    "rdv" -> Correction(GroupeAuto.RDV)
    "argent" -> Correction(GroupeAuto.ARGENT)
    "avis" -> Correction(GroupeAuto.AVIS)
    "aucun" -> Correction(null)
    else -> null
}

/** A conversation's group: the manual correction first (unknown: ignored), otherwise detection. */
fun groupeFinal(correction: String?, detecte: GroupeAuto?): GroupeAuto? {
    val c = lireCorrection(correction)
    return if (c != null) c.groupe else detecte
}

/** The kind of a received message. */
enum class SorteMessage { CODE, PROMO, RDV, ARGENT, AVIS, AUTRE }

/** The kind of a sender. */
enum class SorteExpediteur {
    /** A short code (3 to 6 digits). */
    COURT,
    /** A name instead of a number ("Google", "Desjardins"). */
    ALPHANUMERIQUE,
    /** An ordinary number, or a person from another service. */
    ORDINAIRE,
}

private val PROMO_FORTS = listOf(
    "rabais", "discount", "code promo", "promo code", "coupon", "en solde", "soldes", "économisez", "economisez",
    "% off", "% de rabais", "black friday", "cyber monday", "liquidation", "clearance", "save up to",
)

private val PROMO_FAIBLES = listOf(
    "promo", "promotion", "promotions", "offre", "offres", "offer", "offers", "deal", "deals", "sale", "gratuit",
    "gratuite", "free", "exclusif", "exclusive", "limited time", "durée limitée", "aujourd'hui seulement", "today only",
    "magasinez", "obtenez", "remise", "cashback", "cash back", "remise en argent", "prime", "bonus",
)

private val DESABONNER =
    listOf("désabonner", "désabonnement", "désinscrire", "unsubscribe", "opt out", "opt-out", "se retirer", "unsub")

private val STOP = listOf("STOP", "ARRET", "ARRÊT")

private val LIENS_COURTS = listOf(
    "bit.ly/", "tinyurl.com/", "t.co/", "goo.gl/", "ow.ly/", "amzn.to/", "rb.gy/", "cutt.ly/", "is.gd/", "buff.ly/",
    "shorturl.at/", "tiny.cc/", "lnkd.in/", "qrco.de/", "bit.do/", "s.id/",
)

private val RDV = listOf(
    "rendez-vous", "rdv", "appointment", "appointments", "appt", "réservation", "reservation", "booking", "booked",
    "réservé", "réservée", "consultation", "clinique", "clinic", "dentiste", "dentist", "hygiéniste", "médecin",
    "docteur", "doctor", "dr", "dre", "vétérinaire", "veterinary", "coiffeur", "coiffeuse", "physiothérapie",
)

private val ARGENT = listOf(
    "virement", "virements", "interac", "e-transfer", "etransfer", "e-transfert", "dépôt", "dépôts", "deposit",
    "deposited", "retrait", "withdrawal", "prélèvement", "transaction", "transactions", "achat", "achats", "purchase",
    "solde", "balance", "paiement", "payment", "paie", "payroll", "paycheque", "paycheck", "salaire", "remboursement",
    "remboursé", "refund", "refunded", "crédité", "créditée", "credited", "débité", "débitée", "debited", "fonds",
    "funds", "paypal", "argent", "money", "carte de crédit", "credit card", "carte de débit", "debit card",
    "se terminant par", "ending in",
)

private val AVIS = listOf(
    "colis", "package", "parcel", "livraison", "livré", "livrée", "delivered", "delivery", "expédié", "expédiée",
    "shipped", "suivi", "tracking", "rappel", "reminder", "facture", "invoice", "bill", "alerte", "alert", "commande",
    "order", "ramassage", "pickup", "échéance", "relevé", "statement",
)

/** A whole word (or phrase) in [t]; an end that is a symbol needs no boundary on that side. */
private fun mot(t: CharArray, m: String): Boolean {
    if (m.isEmpty() || m.length > t.size) return false
    val avant = m.first().isLetterOrDigit()
    val apres = m.last().isLetterOrDigit()
    for (i in 0..t.size - m.length) {
        if (!m.indices.all { t[i + it] == m[it] }) continue
        if (avant && i > 0 && t[i - 1].isLetterOrDigit()) continue
        if (apres && i + m.length < t.size && t[i + m.length].isLetterOrDigit()) continue
        return true
    }
    return false
}

private fun chiffre(c: Char) = c in '0'..'9'

/** A percentage: a digit, at most one space, then "%". */
private fun pourcentage(t: CharArray): Boolean = t.indices.any { i ->
    t[i] == '%' && i >= 1 && (chiffre(t[i - 1]) || (i >= 2 && t[i - 1].isWhitespace() && chiffre(t[i - 2])))
}

/** The kind of a received message (see src/groupes_auto.rs, `sorte_message`). */
fun sorteMessage(texte: String): SorteMessage {
    if (codeVerification(texte) != null) return SorteMessage.CODE
    val original = CharArray(texte.length) { if (texte[it] == '’') '\'' else texte[it] }
    val t = CharArray(original.size) { original[it].lowercaseChar() }
    var promo = 0
    promo += 2 * PROMO_FORTS.count { mot(t, it) }
    promo += PROMO_FAIBLES.count { mot(t, it) }
    promo += minOf(DESABONNER.count { mot(t, it) }, 1)
    if (STOP.any { mot(original, it) }) promo += 1
    if (pourcentage(t)) promo += 1
    if (LIENS_COURTS.any { mot(t, it) }) promo += 1
    val rdv = RDV.count { mot(t, it) }
    val argent = ARGENT.count { mot(t, it) }
    val avis = AVIS.count { mot(t, it) }
    return when {
        promo >= 2 && promo > rdv + argent + avis -> SorteMessage.PROMO
        rdv + argent + avis == 0 -> SorteMessage.AUTRE
        argent >= rdv && argent >= avis -> SorteMessage.ARGENT
        rdv >= avis -> SorteMessage.RDV
        else -> SorteMessage.AVIS
    }
}

/** A sender's kind, from its number (Google) or, without a number, its name (see `sorte_expediteur`). */
fun sorteExpediteur(nom: String, numero: String): SorteExpediteur {
    val source = if (numero.isBlank()) nom else numero
    val utiles = source.filter { !it.isWhitespace() && it !in "-+()." }
    if (utiles.isEmpty()) return SorteExpediteur.ORDINAIRE
    if (utiles.all { chiffre(it) }) return if (utiles.length in 3..6) SorteExpediteur.COURT else SorteExpediteur.ORDINAIRE
    if (numero.isNotBlank() && utiles.any { it.isLetter() }) return SorteExpediteur.ALPHANUMERIQUE
    return SorteExpediteur.ORDINAIRE
}

/** The received messages that count: the last 10. */
const val MESSAGES_GROUPE_MAX = 10

/** What [classer] knows about a conversation. */
data class EntreeGroupe(
    val sms: Boolean,
    val expediteur: SorteExpediteur,
    /** Contact, favorite, Head, pinned, group, large space, private: never classified. */
    val exclue: Boolean,
    /** I already wrote there: never classified. */
    val jAiEcrit: Boolean,
    /** The kinds of the received messages, oldest to newest. */
    val sortes: List<SorteMessage>,
)

/** A conversation's detected group (null: it stays in the inbox). */
fun classer(e: EntreeGroupe): GroupeAuto? {
    if (e.exclue || e.jAiEcrit || e.sortes.isEmpty()) return null
    val s = e.sortes.takeLast(MESSAGES_GROUPE_MAX)
    val n = s.size
    val compte = { x: SorteMessage -> s.count { it == x } }
    val commercial = e.expediteur != SorteExpediteur.ORDINAIRE
    // An obvious code from a short code or a name: right away.
    if (commercial && s[n - 1] == SorteMessage.CODE) return GroupeAuto.CODES
    val codes = compte(SorteMessage.CODE)
    if (codes >= 2 && codes * 2 >= n) return GroupeAuto.CODES
    val seuil = if (commercial || e.sms) 2 else 3
    val rdv = compte(SorteMessage.RDV)
    val argent = compte(SorteMessage.ARGENT)
    val avis = compte(SorteMessage.AVIS)
    val promos = compte(SorteMessage.PROMO)
    // Appointments, Money and Notices together against promos; on a tie, them.
    // Then the most frequent of the three: Money, then Appointments, then Notices.
    val tous = rdv + argent + avis
    val (g, c) = when {
        promos > tous -> GroupeAuto.PROMOS to promos
        argent >= rdv && argent >= avis -> GroupeAuto.ARGENT to tous
        rdv >= avis -> GroupeAuto.RDV to tous
        else -> GroupeAuto.AVIS to tous
    }
    return if (c >= seuil && c * 2 >= n) g else null
}

/** The Codes row moves to the top for 15 minutes after a code arrives. */
const val CODES_EN_HAUT_MS = 15L * 60 * 1000

/** Is the Codes row at the top? (last code received at [codeMs]) */
fun codesEnHaut(codeMs: Long, maintenantMs: Long): Boolean =
    codeMs > 0 && maintenantMs >= codeMs && maintenantMs - codeMs < CODES_EN_HAUT_MS
