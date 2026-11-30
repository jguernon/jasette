package ca.jasette.android

import android.content.Context

/**
 * The emoji catalogue, the desktop's (assets/emojis.tsv, Unicode 17, without
 * skin tones): « group \t emoji \t English name » per line, in Unicode order.
 * The Android copy is app/src/main/assets/emojis.tsv (EmojisTest checks that
 * it matches the desktop's).
 */
object Emojis {
    data class Emoji(val groupe: String, val emoji: String, val nom: String)

    /** The groups, in tab order, with their tab emoji (as on desktop). */
    val GROUPES = listOf(
        "Smileys" to "😀", "Personnes" to "👋", "Nature" to "🐶", "Nourriture" to "🍕", "Voyages" to "✈️",
        "Activités" to "⚽", "Objets" to "💡", "Symboles" to "❤️", "Drapeaux" to "🏁",
    )

    @Volatile
    private var cache: List<Emoji>? = null

    fun lire(texte: String): List<Emoji> = texte.lineSequence().mapNotNull { l ->
        val p = l.split('\t')
        if (p.size >= 3 && p[1].isNotEmpty()) Emoji(p[0], p[1], p[2]) else null
    }.toList()

    fun catalogue(ctx: Context): List<Emoji> = cache ?: runCatching {
        lire(ctx.assets.open("emojis.tsv").bufferedReader().use { it.readText() })
    }.getOrDefault(emptyList()).also { cache = it }

    /** [filtre] (names, in English) or else group [groupe]. */
    fun choix(tous: List<Emoji>, groupe: String, filtre: String): List<String> {
        val f = filtre.trim().lowercase()
        return if (f.isNotEmpty()) tous.filter { f in it.nom }.map { it.emoji }
        else tous.filter { it.groupe == groupe }.map { it.emoji }
    }
}
