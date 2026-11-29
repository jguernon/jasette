package ca.jasette.android.ui

/**
 * Services overflowing the rail (wide screen): how many service tiles
 * to show, and whether the "•••" button is needed. Pure logic (tested in
 * RailTuilesTest), without Compose.
 *
 * [n]: the connected services; [hauteur]: the real space between the line
 * under Archives and the gear (dp); [tuile]: a tile's height, gap
 * included; [marge]: the space kept above the gear.
 *
 * Everything fits: all services, no "•••". Otherwise, as many tiles
 * as fit minus one, and the last slot goes to the "•••" (which opens the
 * list of all services).
 */
data class TuilesRail(val montres: Int, val plus: Boolean)

fun tuilesRail(n: Int, hauteur: Float, tuile: Float, marge: Float): TuilesRail {
    if (n <= 0) return TuilesRail(0, false)
    val places = if (tuile <= 0f) n else ((hauteur - marge) / tuile).toInt().coerceAtLeast(0)
    if (n <= places) return TuilesRail(n, false)
    return TuilesRail((places - 1).coerceAtLeast(0), true)
}

/** The unread counts of the services hidden by the overflow (the "•••" badge). */
fun nonLusCaches(nonLus: List<Int>, montres: Int): Int = nonLus.drop(montres).sum()
