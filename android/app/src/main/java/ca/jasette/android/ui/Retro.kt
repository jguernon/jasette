package ca.jasette.android.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarColors
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.Service
import ca.jasette.android.t

// ---- Live and Sirène: the two light "2000s" themes ----
//
// Live (mockup Main.dc.html): a gradient blue sky, a shiny blue title bar
// (a highlight at the top, a sharp cut in the middle), pill buttons
// white → pale blue, photos in a shiny green frame, status as a little man.
// Sirène (mockup Sirene.dc.html): Windows 2000. Gray #d4d0c8, bevels (light at the
// top left, dark at the bottom right), sunken fields and lists on white, green
// title bar, square corners, status as a drop, no smooth animation.
// In both, the thread has no bubbles: a header per run of messages
// (« Camille dit (19:24) : » in Live, the name in color and the time in Sirène),
// the text below, indented.

/** Live's shiny blue (Send button, filled buttons): highlight at the top, cut in the middle. */
val BRILLANT_LIVE: Brush = Brush.verticalGradient(
    0f to couleur(0x9fd0ff), 0.48f to couleur(0x4a96ec), 0.52f to couleur(0x2f7ee0), 1f to couleur(0x5aa6f2),
)

/** Live's title bar: the same shine, sharp cut in the middle. */
private val BARRE_LIVE: Brush = Brush.verticalGradient(
    0f to couleur(0x7db6f2), 0.5f to couleur(0x3a86e0), 0.5f to couleur(0x2a6fcf), 1f to couleur(0x4d97ea),
)

/** Sirène's title bar: dark green to light green, left to right. */
private val BARRE_SIRENE: Brush = Brush.horizontalGradient(listOf(couleur(0x0d5c1f), couleur(0x3aa64a)))

/** Live's shiny green photo frame. */
private val VERT_LIVE: Brush = Brush.verticalGradient(listOf(couleur(0xb7f08f), couleur(0x4bb52a)))

/** Live's pill buttons: white to pale blue. */
private val PILULE_LIVE: Brush = Brush.verticalGradient(listOf(Color.White, couleur(0xd6e7fb)))

/**
 * The Windows 2000 bevel (Sirène), drawn over the content: raised,
 * a light border at the top and left, dark at the bottom and right; sunken, the reverse.
 */
fun Modifier.relief(
    enfonce: Boolean,
    epaisseur: Dp = 2.dp,
    clair: Color = Color.White,
    sombre: Color = if (enfonce) couleur(0x808080) else couleur(0x404040),
): Modifier = drawWithContent {
    drawContent()
    val e = epaisseur.toPx()
    val (hautGauche, basDroit) = if (enfonce) sombre to clair else clair to sombre
    drawRect(hautGauche, Offset.Zero, Size(size.width, e))
    drawRect(hautGauche, Offset.Zero, Size(e, size.height))
    drawRect(basDroit, Offset(0f, size.height - e), Size(size.width, e))
    drawRect(basDroit, Offset(size.width - e, 0f), Size(e, size.height))
}

/** A line on one side (top, bottom or right), drawn over the content. */
private fun Modifier.trait(couleur: Color, cote: Char, decalage: Dp = 0.dp): Modifier = drawWithContent {
    drawContent()
    val e = 1.dp.toPx()
    val d = decalage.toPx()
    when (cote) {
        'h' -> drawRect(couleur, Offset(0f, d), Size(size.width, e))
        'b' -> drawRect(couleur, Offset(0f, size.height - e - d), Size(size.width, e))
        else -> drawRect(couleur, Offset(size.width - e - d, 0f), Size(e, size.height))
    }
}

/** The title bar background: shiny blue (Live), green (Sirène). */
private fun Modifier.fondBarreTitre(): Modifier = when {
    P.live -> background(BARRE_LIVE).trait(couleur(0x2a63b4), 'b')
    P.sirene -> background(BARRE_SIRENE)
    else -> this
}

/** The bottom panel (navigation bar, send bar): pale blue gradient (Live), raised gray (Sirène). */
fun Modifier.fondPanneauBas(): Modifier = when {
    P.live -> background(Brush.verticalGradient(listOf(couleur(0xe6f1fd), couleur(0xd4e6fa)))).trait(couleur(0x94bbe8), 'h')
    P.sirene -> background(couleur(GRIS_2000)).trait(couleur(0x808080), 'h').trait(Color.White, 'h', 1.dp)
    else -> background(P.liste)
}

/** The left rail (large screen): like the Live mockup's rail, gray in Sirène. */
fun Modifier.fondRail(): Modifier = when {
    P.live -> background(Brush.verticalGradient(listOf(couleur(0xd6e8fb), couleur(0xb9d6f6)))).trait(couleur(0x94bbe8), 'd')
    P.sirene -> background(couleur(GRIS_2000)).trait(couleur(0x808080), 'd')
    else -> this
}

/**
 * A secondary button (the +, the quick emoji, the code keys): pill
 * white → pale blue with a blue border (Live), raised gray (Sirène), otherwise a card.
 */
fun Modifier.boutonTheme(r: Dp): Modifier = when {
    P.live -> {
        val f = RoundedCornerShape(r)
        clip(f).background(PILULE_LIVE).border(1.dp, couleur(0x7aa6dc), f)
    }
    P.sirene -> background(couleur(GRIS_2000)).relief(enfonce = false)
    else -> carte(r)
}

/** The Send button: shiny blue (Live), raised green (Sirène), otherwise the accent gradient. */
fun Modifier.boutonEnvoi(): Modifier = when {
    P.live -> clip(CircleShape).background(BRILLANT_LIVE).border(1.dp, couleur(0x2f6fc4), CircleShape)
    P.sirene -> background(couleur(0x2e9a3f)).relief(enfonce = false, clair = couleur(0x8fe39a), sombre = couleur(0x0b4a15))
    else -> clip(formeRonde).background(P.degrade)
}

/** The dropdown menus' border: light gray in EGA, blue in Live, gray in Sirène. */
val bordMenu: BorderStroke?
    get() = when {
        P.ega -> BorderStroke(1.dp, P.bordBulle)
        P.live -> BorderStroke(1.dp, couleur(0x7aa6dc))
        P.sirene -> BorderStroke(1.dp, couleur(0x808080))
        else -> null
    }

/**
 * The frame of an avatar of [taille]: shiny green frame with rounded corners
 * (Live), sunken square (Sirène), round elsewhere (square in EGA). The content
 * (photo or initials) is drawn inside, already clipped.
 */
fun Modifier.cadreAvatar(taille: Dp): Modifier = when {
    P.live -> {
        val dehors = RoundedCornerShape(taille * 0.16f)
        val marge = (taille * 0.055f).coerceAtLeast(2.dp)
        size(taille).shadow(2.dp, dehors, ambientColor = couleur(0x1e5a14), spotColor = couleur(0x1e5a14))
            .clip(dehors).background(VERT_LIVE).padding(marge).clip(RoundedCornerShape(taille * 0.11f))
    }
    P.sirene -> size(taille).relief(enfonce = true, epaisseur = if (taille >= 40.dp) 2.dp else 1.dp)
    else -> size(taille).clip(formeRonde)
}

/**
 * The screens' top bar. In Live and Sirène: the status bar on a light
 * band (its icons stay dark), then the drawn title bar (shiny
 * blue or green) with the title and icons in white. Elsewhere, Material's
 * TopAppBar as is.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BarreHaut(
    title: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    colors: TopAppBarColors = barreCouleurs(),
) {
    if (!P.retro) {
        TopAppBar(title = title, modifier = modifier, navigationIcon = navigationIcon, actions = actions, colors = colors)
        return
    }
    Column(modifier.background(P.bandeau)) {
        Spacer(Modifier.fillMaxWidth().windowInsetsTopHeight(WindowInsets.statusBars))
        // Live's title has the mockup's small shadow (text-shadow).
        val typo = MaterialTheme.typography
        val titre = if (P.live) typo.titleLarge.copy(shadow = Shadow(couleur(0x001e50).copy(alpha = 0.5f), Offset(0f, 2f), 2f)) else typo.titleLarge
        MaterialTheme(typography = typo.copy(titleLarge = titre)) {
            TopAppBar(
                title = title,
                modifier = Modifier.fondBarreTitre(),
                navigationIcon = navigationIcon,
                actions = actions,
                windowInsets = TopAppBarDefaults.windowInsets.only(WindowInsetsSides.Horizontal),
                colors = barreCouleurs(Color.Transparent),
            )
        }
    }
}

/**
 * The « Nouveau message » button of Live (shiny blue circle) and Sirène
 * (raised green square).
 */
@Composable
fun BoutonNouveauRetro(onClick: () -> Unit) {
    val m = if (P.live) {
        Modifier.size(56.dp).shadow(6.dp, CircleShape, ambientColor = couleur(0x0a285a), spotColor = couleur(0x0a285a)).boutonEnvoi()
    } else {
        Modifier.size(52.dp).boutonEnvoi()
    }
    Box(m.clickable(onClickLabel = t("Nouveau message"), onClick = onClick), contentAlignment = Alignment.Center) {
        Icon(Icons.Filled.Add, t("Nouveau message"), tint = Color.White, modifier = Modifier.size(28.dp))
    }
}

// ---- A service's status: little man (Live), drop (Sirène), dot elsewhere ----

private val CHEMIN_CORPS: Path = PathParser().parsePathString("M3.5 21c0-4.6 3.8-7.3 8.5-7.3s8.5 2.7 8.5 7.3z").toPath()
private val CHEMIN_GOUTTE: Path = PathParser().parsePathString("M12 3c3 3 5 6 5 9a5 5 0 0 1-10 0c0-3 2-6 5-9z").toPath()

/** The tints (head, body, outline) of Live's little man, and (fill, outline) of Sirène's drop. */
private enum class Niveau(val tete: Long, val corps: Long, val trait: Long, val goutte: Long, val bordGoutte: Long) {
    VERT(0xbff0a8, 0x7fd45f, 0x2f8a22, 0x5fd06a, 0x0b4a15),
    ORANGE(0xffe2a8, 0xf7b844, 0xc07a12, 0xffd34d, 0x8a6200),
    ROUGE(0xffc2b8, 0xef6a52, 0xb32a17, 0xff7a6a, 0x8a1a0a),
    GRIS(0xe3e8ee, 0xc4ccd6, 0x8a97a8, 0xd84040, 0x6a0a0a),
}

private fun niveau(e: Etat) = when (e) {
    Etat.PRET -> Niveau.VERT
    Etat.TELEPHONE_HORS_LIGNE, Etat.NON_ASSOCIE -> Niveau.ROUGE
    Etat.ARRETE -> Niveau.GRIS
    else -> Niveau.ORANGE
}

/** The size of the status badge: an 8 dp dot, or a 14 dp little man or drop. */
val taillePastilleEtat: Dp get() = if (P.retro) 14.dp else 8.dp

/** A service's status badge: little man (Live), drop (Sirène), colored dot elsewhere. */
@Composable
fun PastilleEtat(etat: Etat, modifier: Modifier = Modifier) {
    if (!P.retro) {
        Box(modifier.size(8.dp).clip(formeRonde).background(couleurEtat(etat)))
        return
    }
    val n = niveau(etat)
    val live = P.live
    Canvas(modifier.size(14.dp)) {
        scale(size.width / 24f, size.height / 24f, pivot = Offset.Zero) {
            val trait = Stroke(1.4f)
            if (live) {
                drawPath(CHEMIN_CORPS, couleur(n.corps))
                drawPath(CHEMIN_CORPS, couleur(n.trait), style = trait)
                drawCircle(couleur(n.tete), 4.5f, Offset(12f, 8f))
                drawCircle(couleur(n.trait), 4.5f, Offset(12f, 8f), style = trait)
            } else {
                drawPath(CHEMIN_GOUTTE, couleur(n.goutte))
                drawPath(CHEMIN_GOUTTE, couleur(n.bordGoutte), style = trait)
            }
        }
    }
}

// ---- The bubble-less thread ----

/** The text indent under the header of a run of messages. */
val retraitLigne: Dp get() = if (P.live) 14.dp else 10.dp

/** A message's text: dark blue for me in Live, black in Sirène. */
fun couleurTexteLigne(moi: Boolean): Color = when {
    P.live -> if (moi) couleur(0x0b3c8a) else couleur(0x1d2f4a)
    else -> couleur(0x000000)
}

/** My name for the thread: the service account's (first name), otherwise null (not an address or a number). */
fun monNom(service: Service): String? =
    Depot.noms[service]?.trim()?.takeIf { it.isNotEmpty() && '@' !in it && it.count { c -> c.isLetter() } >= 2 }

/**
 * The header of a run of messages: « Camille dit (19:24) : » in gray (Live),
 * or the name in color, red for the other and blue for me, then the time in
 * gray (Sirène). [qui]: the name (null for me with no known name).
 */
@Composable
fun EnteteLigne(qui: String?, moi: Boolean, quand: String, taille: TextUnit = 12.sp) {
    if (P.live) {
        val prenom = qui?.split(Regex("\\s+"))?.firstOrNull { it.isNotEmpty() }
        Text(
            if (prenom != null) t("%s dit (%s) :").format(prenom, quand) else t("Moi (%s) :").format(quand),
            color = couleur(0x5d7088), fontSize = taille,
        )
    } else {
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(color = if (moi) couleur(0x1838c0) else couleur(0xc01818), fontWeight = FontWeight.Bold)) {
                    append(qui ?: t("Moi"))
                }
                withStyle(SpanStyle(color = couleur(0x6a6a6a))) { append(" ($quand)") }
            },
            fontSize = taille * 1.15f,
        )
    }
}

/** A sample message without a bubble (Settings, Mood): the header, then the indented text. */
@Composable
fun LigneExemple(qui: String?, moi: Boolean, texte: String, taille: TextUnit, quand: String = "19:24") {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        EnteteLigne(qui, moi, quand)
        Text(texte, color = couleurTexteLigne(moi), fontSize = taille, modifier = Modifier.padding(start = retraitLigne))
    }
}

/** The same thing in miniature (Mood cards): a line for the header, one for the text. */
@Composable
fun LigneMiniature(moi: Boolean) {
    val nom = when {
        P.live -> couleur(0x8a9bb0)
        moi -> couleur(0x1838c0)
        else -> couleur(0xc01818)
    }
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Box(Modifier.size(if (moi) 18.dp else 24.dp, 3.dp).background(nom))
        Box(Modifier.padding(start = 4.dp).size(if (moi) 30.dp else 40.dp, 4.dp).background(SolidColor(couleurTexteLigne(moi)), alpha = 0.7f))
    }
}
