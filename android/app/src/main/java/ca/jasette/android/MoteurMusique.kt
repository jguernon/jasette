package ca.jasette.android

import org.json.JSONObject

/**
 * « Partager ce que j'écoute » (share what I'm listening to, serveur/PROTOCOLE.md §5.12): the part without
 * Android, testable on the JVM. The player (EcouteMusique.kt) calls
 * [MoteurMusique.pas] regularly; the engine decides whether to publish or
 * clear, with anti-burst:
 *
 * - at most one publication every 15 minutes, and only if the text has
 *   changed since the last music publication (or if the current note
 *   isn't a music one: music goes over the hand-written note);
 * - a pause clears nothing: `note_clear` (source "musique") only after
 *   20 minutes without playback, only once;
 * - for a 15-minute period, we keep what **played the
 *   longest** (cumulative durations), not just the last track.
 */

/** What is playing: a track, or a podcast episode ([balado], [emission]). */
data class Ecoute(val titre: String, val artiste: String, val emission: String = "", val balado: Boolean = false) {
    /** What we accumulate: the artist (or the show), or the track for the "titre" format. */
    fun cle(format: String): String = when {
        format == "titre" -> "$titre\u0000$artiste"
        balado -> "🎙\u0000" + emission.ifEmpty { artiste }
        else -> artiste
    }
}

class MoteurMusique {
    sealed class Action {
        data class Publier(val texte: String) : Action()
        object Effacer : Action()
    }

    /** The time of the last playback seen (ms), 0: never. */
    var derniereLecture = 0L
    /** The time of the last music publication (ms), 0: never. */
    var dernierePublication = 0L
    /** The text of the last published music note, or null (none, or cleared). */
    var texteMusical: String? = null

    /** Listens of the last 15 minutes: (time, key, duration ms), and the last listen of each key. */
    private val echantillons = ArrayDeque<Triple<Long, String, Long>>()
    private val ecoutes = HashMap<String, Ecoute>()
    private var dernierPas = 0L

    /** What played the longest during the last 15 minutes. */
    private fun retenue(maintenant: Long): Ecoute? {
        while (echantillons.isNotEmpty() && maintenant - echantillons.first().first >= QUINZE_MIN) echantillons.removeFirst()
        val total = HashMap<String, Long>()
        for ((_, cle, d) in echantillons) total[cle] = (total[cle] ?: 0L) + d
        ecoutes.keys.retainAll(total.keys)
        return total.maxByOrNull { it.value }?.key?.let { ecoutes[it] }
    }

    /**
     * A step, to call about every minute (and at each player change).
     * [lecture]: what is playing now, null when paused or stopped.
     * [actuelleMusicale]: the current note (on at least one service) comes from music.
     * [peutPublier]: sharing enabled here, at least one service ready.
     * [texte]: a listen's text, or null if not ready yet (genre lookup in progress).
     */
    fun pas(
        maintenant: Long,
        lecture: Ecoute?,
        format: String,
        actuelleMusicale: Boolean,
        peutPublier: Boolean,
        texte: (Ecoute) -> String?,
    ): Action? {
        val ecart = if (dernierPas == 0L) 0L else (maintenant - dernierPas).coerceIn(0L, MAX_PAS)
        dernierPas = maintenant
        if (lecture != null) {
            derniereLecture = maintenant
            val cle = lecture.cle(format)
            // The first step of a listen counts at least one second: it exists.
            echantillons.addLast(Triple(maintenant, cle, maxOf(ecart, 1_000L)))
            ecoutes[cle] = lecture
            val choisie = retenue(maintenant) ?: lecture
            if (!peutPublier) return null
            if (dernierePublication != 0L && maintenant - dernierePublication < QUINZE_MIN) return null
            val t = texte(choisie) ?: return null
            if (t == texteMusical && actuelleMusicale) return null
            texteMusical = t
            dernierePublication = maintenant
            return Action.Publier(t)
        }
        // Nothing is playing: clear only once, after 20 minutes.
        if (texteMusical != null && derniereLecture != 0L && maintenant - derniereLecture >= VINGT_MIN) {
            texteMusical = null
            echantillons.clear()
            ecoutes.clear()
            return Action.Effacer
        }
        return null
    }

    companion object {
        const val QUINZE_MIN = 15 * 60_000L
        const val VINGT_MIN = 20 * 60_000L
        /** A step never counts more than 2 minutes (device asleep between two steps). */
        const val MAX_PAS = 2 * 60_000L
    }
}

/** [s] cut to [max] characters (code points), with "…" if cut. */
fun tronquerNote(s: String, max: Int): String {
    val n = s.codePointCount(0, s.length)
    if (n <= max) return s
    if (max <= 1) return "…"
    val fin = s.offsetByCodePoints(0, max - 1)
    return s.substring(0, fin).trimEnd() + "…"
}

/** The number of characters of a note, in code points (like the bridges). */
fun longueurNote(s: String): Int = s.codePointCount(0, s.length)

/**
 * The music note's text (§5.12), truncated to [limite]:
 * « 🎵 Écoute Daft Punk », « 🎙️ Écoute Joe Rogan », « 🎵 Écoute du rock ! »,
 * « 🎙️ Écoute un podcast », « 🎵 Titre — Artiste ». [genre]: the genre
 * found ("genre" format), or null (unknown: like "artiste").
 */
fun texteMusique(e: Ecoute, format: String, genre: String?, anglais: Boolean, limite: Int): String {
    val emoji = if (e.balado) "🎙️" else "🎵"
    val qui = if (e.balado) e.emission.ifEmpty { e.artiste } else e.artiste
    val brut = when {
        format == "titre" -> "$emoji ${e.titre}" + if (qui.isNotEmpty()) " — $qui" else ""
        format == "genre" && e.balado -> if (anglais) "🎙️ Listening to a podcast" else "🎙️ Écoute un podcast"
        format == "genre" && !genre.isNullOrEmpty() ->
            if (anglais) "🎵 Listening to ${genreAnglais(genre)}!" else "🎵 Écoute ${genreFrancais(genre)} !"
        else -> if (anglais) "$emoji Listening to ${qui.ifEmpty { e.titre }}" else "$emoji Écoute ${qui.ifEmpty { e.titre }}"
    }
    return tronquerNote(brut, limite)
}

/** Common genres, with their French article (« du rock », « de la pop »). */
private val GENRES_FR = mapOf(
    "rock" to "du rock", "pop" to "de la pop", "hip hop" to "du hip-hop", "hip-hop" to "du hip-hop",
    "rap" to "du rap", "jazz" to "du jazz", "electronic" to "de l'électro", "electronica" to "de l'électro",
    "electro" to "de l'électro", "edm" to "de l'électro", "dance" to "de la dance", "classical" to "du classique",
    "metal" to "du metal", "heavy metal" to "du metal", "country" to "du country", "r&b" to "du R&B",
    "rnb" to "du R&B", "rhythm and blues" to "du R&B", "contemporary r&b" to "du R&B", "folk" to "du folk",
    "punk" to "du punk", "punk rock" to "du punk", "blues" to "du blues", "reggae" to "du reggae",
    "soul" to "de la soul", "funk" to "du funk", "indie" to "de l'indie", "indie rock" to "du rock indé",
    "indie pop" to "de la pop indé", "alternative rock" to "du rock alternatif", "alternative" to "du rock alternatif",
    "house" to "de la house", "techno" to "de la techno", "disco" to "du disco", "latin" to "de la musique latine",
    "k-pop" to "de la K-pop", "soundtrack" to "une trame sonore", "ambient" to "de l'ambient",
    "gospel" to "du gospel", "chanson" to "de la chanson", "french pop" to "de la pop française",
    "synth-pop" to "de la synthpop", "synthpop" to "de la synthpop", "grunge" to "du grunge", "emo" to "de l'emo",
    "trap" to "de la trap", "drum and bass" to "du drum and bass", "dubstep" to "du dubstep", "lo-fi" to "du lo-fi",
)

private fun genreFrancais(g: String): String {
    val k = g.trim().lowercase()
    GENRES_FR[k]?.let { return it }
    // As is, with an article: « de l' » before a vowel.
    return if (k.firstOrNull()?.let { it in "aeiouyéèêàh" } == true) "de l'$g" else "du $g"
}

private fun genreAnglais(g: String): String = when (g.trim().lowercase()) {
    "r&b", "rnb", "rhythm and blues", "contemporary r&b" -> "R&B"
    "hip hop" -> "hip-hop"
    "k-pop" -> "K-pop"
    else -> g.trim().lowercase()
}

/**
 * The genre from a MusicBrainz response (`/ws/2/artist/?query=…&fmt=json`):
 * the most voted tag (`count`) of the first artist, or null.
 */
fun genreMusicBrainz(json: String): String? = try {
    val artistes = JSONObject(json).optJSONArray("artists")
    val premier = artistes?.optJSONObject(0)
    val tags = premier?.optJSONArray("tags")
    var meilleur: String? = null
    var votes = Int.MIN_VALUE
    if (tags != null) for (i in 0 until tags.length()) {
        val t = tags.optJSONObject(i) ?: continue
        val nom = t.optString("name", "").trim()
        val n = t.optInt("count", 0)
        if (nom.isNotEmpty() && n > votes) {
            meilleur = nom
            votes = n
        }
    }
    meilleur
} catch (_: Exception) {
    null
}

/**
 * The « Publier sur » selection after a click on a service's box
 * ([cle]): from « Tout », all [compatibles] except it; otherwise it is
 * added or removed. Never empty (the last one can't be unchecked).
 * Only the « Tout » box brings back ["tout"].
 */
fun basculerNotesService(actuel: List<String>, cle: String, compatibles: List<String>): List<String> {
    val base = if (actuel == listOf("tout")) compatibles else actuel
    val n = if (cle in base) base - cle else base + cle
    return if (n.isEmpty()) actuel else n
}

/**
 * What Spotify is playing, from its session metadata (MediaMetadata),
 * or null without title or artist. A podcast is recognized by the media id
 * (`METADATA_KEY_MEDIA_ID`) containing "episode" (spotify:episode:…);
 * the show is in the album, otherwise in the artist. Assumed from
 * Spotify sessions observed elsewhere (MPRIS): to verify on first try.
 */
fun ecouteSpotify(titre: String?, artiste: String?, album: String?, idMedia: String?): Ecoute? {
    val t = titre.orEmpty().trim()
    val a = artiste.orEmpty().trim()
    if (t.isEmpty() && a.isEmpty()) return null
    val balado = idMedia.orEmpty().contains("episode", ignoreCase = true)
    return Ecoute(t, a, if (balado) album.orEmpty().trim().ifEmpty { a } else "", balado)
}
