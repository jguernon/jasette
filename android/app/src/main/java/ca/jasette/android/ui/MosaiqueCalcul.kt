package ca.jasette.android.ui

/**
 * The mosaic of a group without an image (`avatars_groupe`, PROTOCOLE.md §5.13),
 * like the desktop's `mosaique()`: two photos diagonally, three in a triangle,
 * four in a grid. Pure logic (MosaiqueTest), without Compose: the side [cote]
 * of each small avatar and the position (x, y) of its top-left corner, as
 * fractions of the whole avatar's side.
 */
class PlacesMosaique(val cote: Float, val places: List<Pair<Float, Float>>)

fun placesMosaique(n: Int): PlacesMosaique = when (n.coerceAtMost(4)) {
    0 -> PlacesMosaique(1f, emptyList())
    1 -> PlacesMosaique(1f, listOf(0f to 0f))
    2 -> 0.66f.let { d -> PlacesMosaique(d, listOf(0f to 0f, (1 - d) to (1 - d))) }
    3 -> 0.54f.let { d -> PlacesMosaique(d, listOf((1 - d) / 2 to 0f, 0f to (1 - d), (1 - d) to (1 - d))) }
    else -> 0.5f.let { d -> PlacesMosaique(d, listOf(0f to 0f, (1 - d) to 0f, 0f to (1 - d), (1 - d) to (1 - d))) }
}

/** A member's initials (two letters at most, like desktop); null for a number or an empty name. */
fun initialesMembre(nom: String): String? {
    val l = nom.split(Regex("\\s+")).mapNotNull { m -> m.firstOrNull { it.isLetterOrDigit() } }.take(2)
        .joinToString("").uppercase()
    return if (l.isEmpty() || l.all { it.isDigit() }) null else l
}
