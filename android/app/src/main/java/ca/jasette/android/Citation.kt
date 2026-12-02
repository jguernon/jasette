package ca.jasette.android

/*
 * A reply's quote. Every bridge puts the message replied to in the text's
 * first line: « ↪ Alice : the quoted text » (or « ↪ Vous : … » for mine), or
 * « ↪ « the quoted text » » without its author (Messenger, LinkedIn); the
 * real text follows on the next line. The thread shows it above the bubble,
 * like Messenger (ui/Fil.kt).
 */

/** The quote: its author when known (« Vous »: [moi]), and its text. */
data class Citation(val auteur: String?, val moi: Boolean, val texte: String)

/** The quote and the rest of the text, or null when [texte] doesn't start with one. */
fun citation(texte: String): Pair<Citation, String>? {
    if (!texte.startsWith("↪ ")) return null
    val fin = texte.indexOf('\n')
    if (fin < 0) return null
    val reste = texte.substring(fin + 1)
    if (reste.isBlank()) return null
    val ligne = texte.substring(2, fin).trim()
    if (ligne.startsWith("«") && ligne.endsWith("»")) {
        return Citation(null, false, ligne.removePrefix("«").removeSuffix("»").trim()) to reste
    }
    val i = ligne.indexOf(" : ")
    if (i > 0 && i <= 60) {
        val auteur = ligne.substring(0, i).trim()
        val moi = auteur == "Vous" || auteur == "Moi"
        return Citation(if (moi) null else auteur, moi, ligne.substring(i + 3).trim()) to reste
    }
    return Citation(null, false, ligne) to reste
}

/** A message's text without its own quote line. */
fun sansCitation(texte: String): String = citation(texte)?.second ?: texte

/**
 * The author of a quote without one: the most recent earlier message whose
 * text (without its own quote) starts with the quoted text (shortened: « … »).
 * Null if none.
 */
fun auteurCite(c: Citation, avant: List<Msg>): Msg? {
    val cle = c.texte.removeSuffix("…").removeSuffix("...").trim()
    if (cle.length < 2) return null
    return avant.lastOrNull { val t = sansCitation(it.text).trim(); t == cle || t.startsWith(cle) }
}
