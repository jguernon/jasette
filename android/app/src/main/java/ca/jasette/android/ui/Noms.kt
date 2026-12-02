package ca.jasette.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * People's names in Claude's texts (continuity points, group summary): the
 * server asks Claude to write them between ⟦ and ⟧ (serveur/contexte.go,
 * serveur/resume.go); here each one becomes a small framed chip: a round with
 * its first letter, the name in the accent color.
 */
sealed interface Morceau {
    data class Texte(val t: String) : Morceau
    data class Nom(val n: String) : Morceau
}

/** Splits a line on ⟦…⟧. An unclosed ⟦ (text still being written) is dropped. */
fun morceaux(ligne: String): List<Morceau> {
    val l = ArrayList<Morceau>()
    var reste = ligne
    while (true) {
        val i = reste.indexOf('⟦')
        if (i < 0) break
        if (i > 0) l.add(Morceau.Texte(reste.substring(0, i)))
        val apres = reste.substring(i + 1)
        val j = apres.indexOf('⟧')
        if (j < 0) {
            reste = apres
            break
        }
        apres.substring(0, j).trim().takeIf { it.isNotEmpty() }?.let { l.add(Morceau.Nom(it)) }
        reste = apres.substring(j + 1)
    }
    if (reste.isNotEmpty()) l.add(Morceau.Texte(reste))
    return l
}

@Composable
private fun PuceNom(nom: String, taille: TextUnit) {
    val initiale = nom.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?"
    // The round sets the chip's height: the name's line is no taller, so the
    // round has the same margin on its left as above and below.
    val rond = taille.value * 1.15f
    val marge = 2.dp
    Row(
        Modifier
            .padding(horizontal = 1.dp, vertical = 1.dp)
            .background(P.accent.copy(alpha = 0.12f), RoundedCornerShape(50))
            .border(1.dp, P.accent.copy(alpha = 0.35f), RoundedCornerShape(50))
            .padding(start = marge, end = 8.dp, top = marge, bottom = marge),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Box(Modifier.size(rond.dp).background(P.accent, CircleShape), contentAlignment = Alignment.Center) {
            Text(initiale, color = Color.White, fontSize = (taille.value * 0.62f).sp, fontWeight = FontWeight.Bold, lineHeight = (taille.value * 0.7f).sp)
        }
        Text(
            nom, color = P.accent, fontSize = (taille.value * 0.95f).sp, fontWeight = FontWeight.SemiBold,
            lineHeight = rond.sp, maxLines = 1,
            style = androidx.compose.ui.text.TextStyle(
                platformStyle = androidx.compose.ui.text.PlatformTextStyle(includeFontPadding = false),
                lineHeightStyle = androidx.compose.ui.text.style.LineHeightStyle(
                    androidx.compose.ui.text.style.LineHeightStyle.Alignment.Center,
                    androidx.compose.ui.text.style.LineHeightStyle.Trim.Both,
                ),
            ),
        )
    }
}

/** Claude's text with its names as chips: one row per line, words wrapping. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun TexteNoms(texte: String, couleur: Color, taille: TextUnit, interligne: TextUnit, modifier: Modifier = Modifier) {
    Column(modifier) {
        for (ligne in texte.split('\n')) {
            FlowRow(verticalArrangement = Arrangement.Center, itemVerticalAlignment = Alignment.CenterVertically) {
                for (m in morceaux(ligne)) {
                    when (m) {
                        // Word by word, each keeping its space, so the line wraps naturally.
                        is Morceau.Texte -> Regex("[^ ]* ?|[^ ]+").findAll(m.t).map { it.value }.filter { it.isNotEmpty() }.forEach {
                            Text(it.replace(' ', ' '), color = couleur, fontSize = taille, lineHeight = interligne)
                        }
                        is Morceau.Nom -> PuceNom(m.n, taille)
                    }
                }
            }
        }
    }
}
