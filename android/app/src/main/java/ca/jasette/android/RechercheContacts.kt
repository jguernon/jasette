package ca.jasette.android

/** Each bridge answers separately, including an empty list. */
internal data class RechercheContacts(
    val texte: String,
    val services: Set<Service>,
    val attente: Set<Service> = services,
    val compteFiltre: String? = null,
) {
    fun reponse(q: String, service: Service): RechercheContacts =
        if (q == texte && service in attente) copy(attente = attente - service) else this
}

/** Only the selected number goes to WhatsApp for verification. */
internal fun numeroWhatsApp(brut: String, pays: String): String? {
    val saisie = brut.trim()
    if (!estNumero(saisie) || '+' in saisie.drop(1)) return null
    val chiffres = saisie.filter { it in '0'..'9' }
    val international = when {
        saisie.startsWith("+") -> chiffres
        chiffres.startsWith("00") -> chiffres.drop(2)
        chiffres.length == 10 && pays in setOf("CA", "US") -> "1$chiffres"
        else -> chiffres
    }
    if (international.length !in 7..15 || international.startsWith("0")) return null
    return "+$international"
}
