package ca.jasette.android.ui

import android.os.Build
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import ca.jasette.android.t
import dev.chrisbanes.haze.HazeInput
import dev.chrisbanes.haze.HazeSourceSelection
import dev.chrisbanes.haze.HazeState
import dev.chrisbanes.haze.blur.HazeBlurStyle
import dev.chrisbanes.haze.blur.HazeColorEffect
import dev.chrisbanes.haze.blur.hazeBlur
import dev.chrisbanes.haze.glass.GlassStyle
import dev.chrisbanes.haze.glass.hazeGlass
import dev.chrisbanes.haze.hazeSource
import kotlinx.coroutines.flow.collectLatest

// ---- Blur and glass (Haze): floating bars, edge fades, liquid glass + button ----
//
// A single HazeState for the whole app ([LocalFlou]). Sources are identified by their key:
//  - FOND: the window background (flat fill and glass halos), under everything else;
//  - LISTE: the rows of the conversation list;
//  - FIL: the messages of the open conversation.
// Each effect only takes the sources of its area (the background plus its own): with two panes,
// the list's bar never samples the thread, and vice versa.
// Sources only draw their content (transparent background); the screens' veils (P.ecran,
// P.fil) are still drawn separately, and the bars' tint replaces them in the blur.
// In EGA: no blur, no fade, no glass (opaque bars, sharp cuts, square button).

/** The app's blur state, provided by [App]. */
val LocalFlou = staticCompositionLocalOf<HazeState?> { null }

const val FLOU_FOND = "fond"
const val FLOU_LISTE = "liste"
const val FLOU_FIL = "fil"
/** The background of a conversation's Mood (Mood.kt), under its messages. */
const val FLOU_MOOD = "mood"

/** What the list's effects see: the background (with, in two panes, the open thread's Mood) and the rows (kept as objects: compared by identity). */
val SELECTION_LISTE: HazeSourceSelection = HazeSourceSelection.Behind.where { it.key == FLOU_FOND || it.key == FLOU_MOOD || it.key == FLOU_LISTE }
/** What the thread's effects see: the background and the messages. */
val SELECTION_FIL: HazeSourceSelection = HazeSourceSelection.Behind.where { it.key == FLOU_FOND || it.key == FLOU_MOOD || it.key == FLOU_FIL }

/** A blur source (background, list or thread); without a provided state, nothing. */
fun Modifier.sourceFlou(etat: HazeState?, cle: String, z: Float = 1f): Modifier =
    if (etat == null) this else hazeSource(etat, zIndex = z, key = cle)

/**
 * A floating bar's veil: the theme's menu color, barely tinted
 * with accent. [opacite]: the one laid over the blur; the no-blur fallback is more opaque.
 */
private fun voileBarre(opacite: Float): Color =
    lerp(P.menu, P.accent, if (P.clair) 0.07f else 0.05f).copy(alpha = opacite)

/**
 * The bars' style: 24 dp blur, little grain, the theme's veil on top.
 * Below Android 12 (API 31), Haze doesn't blur: a semi-opaque background instead
 * (fallbackColorEffect). Read at draw time: changing theme recomposes nothing.
 */
private val STYLE_BARRE = HazeBlurStyle {
    blurRadius(24.dp)
    noiseFactor(0.05f)
    colorEffects(listOf(HazeColorEffect.tint(voileBarre(if (P.clair) 0.55f else 0.68f))))
    fallbackColorEffect(HazeColorEffect.tint(voileBarre(0.94f)))
}

/**
 * A blurred floating bar (bottom bar, thread header and input): the blur of the
 * [selection] sources behind it. In EGA, Live, Sirène or without state: [opaque] (the theme's flat fill).
 */
@Composable
fun Modifier.barreFloutee(selection: HazeSourceSelection, opaque: Color, voile: Color? = null): Modifier {
    val etat = LocalFlou.current
    if (P.plein || etat == null) return if (voile != null) background(voile.copy(alpha = 0.94f)) else if (opaque.alpha > 0f) background(opaque) else this
    if (voile == null) return hazeBlur(HazeInput.Sources(etat, selection), STYLE_BARRE)
    // A Mood's veil: the top color of its background, so the header blends into it.
    val style = remember(voile) {
        HazeBlurStyle {
            blurRadius(24.dp)
            noiseFactor(0.05f)
            colorEffects(listOf(HazeColorEffect.tint(voile.copy(alpha = if (P.clair) 0.5f else 0.6f))))
            fallbackColorEffect(HazeColorEffect.tint(voile.copy(alpha = 0.94f)))
        }
    }
    return hazeBlur(HazeInput.Sources(etat, selection), style)
}

/** Behind an open popup (Continuite.kt): the thread blurred and a little darkened. */
private val STYLE_VOILE = HazeBlurStyle {
    blurRadius(18.dp)
    noiseFactor(0.04f)
    colorEffects(listOf(HazeColorEffect.tint(Color.Black.copy(alpha = if (P.clair) 0.12f else 0.28f))))
    fallbackColorEffect(HazeColorEffect.tint(Color.Black.copy(alpha = 0.55f)))
}

@Composable
fun Modifier.voileFlou(): Modifier {
    val etat = LocalFlou.current
    if (P.plein || etat == null) return background(Color.Black.copy(alpha = 0.55f))
    return hazeBlur(HazeInput.Sources(etat, SELECTION_FIL), STYLE_VOILE)
}

/**
 * A value from 0 to 1 that follows [condition] with a short animation, without ever
 * recomposing the caller: [condition] is read in a snapshotFlow, and the value
 * must only be read at draw time.
 */
@Composable
fun rememberApparition(dureeMs: Int = 180, condition: () -> Boolean): State<Float> {
    val actuelle by rememberUpdatedState(condition)
    val a = remember { Animatable(if (condition()) 1f else 0f) }
    LaunchedEffect(Unit) {
        snapshotFlow { actuelle() }.collectLatest { a.animateTo(if (it) 1f else 0f, if (P.sec) snap() else tween(dureeMs)) }
    }
    return a.asState()
}

// ---- The shadow under the top bar of scrolling screens ----
//
// A single rule for all screens (inbox, Favorites, Archives, per-service
// views, Settings, New message, login forms): the shadow (the
// top fade of [fonduBords]) only appears once the list is scrolled, and
// disappears as soon as you return to the very top, at 0 px, in 150 ms. To be placed before the
// scroll (`verticalScroll`) or on the LazyColumn: it follows the visible window.
// In EGA and Sirène, like all fades: nothing (sharp cut).

private const val DUREE_OMBRE_HAUT = 150
private val HAUTEUR_OMBRE_HAUT = 28.dp

/** A LazyColumn's top shadow: only away from the top (first item, 0 px). */
@Composable
fun Modifier.ombreHaut(etat: LazyListState): Modifier {
    val visible = rememberApparition(DUREE_OMBRE_HAUT) {
        !(etat.firstVisibleItemIndex == 0 && etat.firstVisibleItemScrollOffset == 0)
    }
    return fonduBords(HAUTEUR_OMBRE_HAUT, hautVisible = visible)
}

/** `verticalScroll` with the top shadow: the vertical scroll of screens with a top bar. */
@Composable
fun Modifier.defilementAvecOmbre(etat: ScrollState = rememberScrollState()): Modifier =
    ombreHaut(etat).verticalScroll(etat)

/** The top shadow of a `verticalScroll(etat)` column: only away from the top (0 px). */
@Composable
fun Modifier.ombreHaut(etat: ScrollState): Modifier {
    val visible = rememberApparition(DUREE_OMBRE_HAUT) { etat.value != 0 }
    return fonduBords(HAUTEUR_OMBRE_HAUT, hautVisible = visible)
}

/**
 * The edge fade of a scrolling list: a transparency mask (DstIn) on
 * the content, rendered off-screen, so also correct over the gradient Glass background.
 *
 * At the top: transparent down to [hautDebut] (px, under a floating header), then the
 * content comes back over [hauteur]. At the bottom, the same from [basDebut] (px from the bottom).
 * [hautVisible] and [basVisible] (0 to 1) dose each fade; at 0 everywhere, the
 * off-screen layer is given back to the system. Everything is read at draw time: no recomposition.
 * In EGA and Sirène: nothing (sharp cut).
 */
fun Modifier.fonduBords(
    hauteur: Dp,
    hautVisible: State<Float>?,
    basVisible: State<Float>? = null,
    hautDebut: () -> Float = { 0f },
    basDebut: () -> Float = { 0f },
): Modifier {
    if (P.sec) return this
    return graphicsLayer {
        val actif = (hautVisible?.value ?: 0f) > 0f || (basVisible?.value ?: 0f) > 0f
        compositingStrategy = if (actif) CompositingStrategy.Offscreen else CompositingStrategy.Auto
    }.drawWithCache {
        val f = hauteur.toPx()
        onDrawWithContent {
            drawContent()
            val h = hautVisible?.value ?: 0f
            if (h > 0f) {
                val y0 = hautDebut()
                drawRect(
                    Brush.verticalGradient(
                        listOf(Color.Black.copy(alpha = 1f - h), Color.Black),
                        startY = y0, endY = y0 + f,
                    ),
                    topLeft = Offset.Zero, size = Size(size.width, y0 + f), blendMode = BlendMode.DstIn,
                )
            }
            val b = basVisible?.value ?: 0f
            if (b > 0f) {
                val y1 = size.height - basDebut()
                drawRect(
                    Brush.verticalGradient(
                        listOf(Color.Black, Color.Black.copy(alpha = 1f - b)),
                        startY = y1 - f, endY = y1,
                    ),
                    topLeft = Offset(0f, y1 - f), size = Size(size.width, size.height - (y1 - f)),
                    blendMode = BlendMode.DstIn,
                )
            }
        }
    }
}

/**
 * Part of a Scaffold's padding, read only at measure time: the bar that
 * changes height (keyboard, search) doesn't recompose the screen.
 */
class MargesPartielles(
    private val m: PaddingValues,
    private val haut: Boolean,
    private val bas: Boolean,
    private val plusHaut: Dp = 0.dp,
    private val plusBas: Dp = 0.dp,
    private val plusCotes: Dp = 0.dp,
    /** The Scaffold's side padding (cutouts): only once, on the modifier or the content. */
    private val cotes: Boolean = true,
) : PaddingValues {
    override fun calculateTopPadding() = (if (haut) m.calculateTopPadding() else 0.dp) + plusHaut
    override fun calculateBottomPadding() = (if (bas) m.calculateBottomPadding() else 0.dp) + plusBas
    override fun calculateLeftPadding(layoutDirection: LayoutDirection) =
        (if (cotes) m.calculateLeftPadding(layoutDirection) else 0.dp) + plusCotes
    override fun calculateRightPadding(layoutDirection: LayoutDirection) =
        (if (cotes) m.calculateRightPadding(layoutDirection) else 0.dp) + plusCotes
}

/**
 * The + button's liquid glass: blur and refraction of what is behind
 * (RuntimeShader, API 33+), specular highlight and edge shadow from haze-glass, a
 * touch of accent. Read at draw time (theme included).
 */
private val STYLE_PASTILLE = GlassStyle.regular.then {
    // The previous shape and color (rounded square filled with accent), with just
    // a bit of glass: the accent stays nearly opaque.
    shape(RoundedCornerShape(16.dp))
    tint(P.accentPlein.copy(alpha = 0.84f))
    specularIntensity(0.28f)
    edgeShadow(Color.Black.copy(alpha = 0.18f))
}

/** The ✨ button's clear liquid glass (Continuite.kt): no tint, just the glass. */
private val STYLE_CLAIR = GlassStyle.regular.then {
    shape(RoundedCornerShape(16.dp))
    tint(Color.White.copy(alpha = 0.10f))
    specularIntensity(0.45f)
    edgeShadow(Color.Black.copy(alpha = 0.22f))
}

/**
 * A clear liquid glass chip over the thread, like the + but see-through:
 * haze-glass where available (API 31+), otherwise a light veil; on top, the
 * top edge highlight and a light rim (as on the +).
 */
fun Modifier.verreClair(etat: dev.chrisbanes.haze.HazeState?, forme: androidx.compose.ui.graphics.Shape = RoundedCornerShape(16.dp)): Modifier =
    this
        .shadow(8.dp, forme, ambientColor = Color.Black.copy(alpha = 0.3f), spotColor = Color.Black.copy(alpha = 0.4f))
        .then(
            if (etat != null && Build.VERSION.SDK_INT >= 31) {
                Modifier.hazeGlass(HazeInput.Sources(etat, SELECTION_FIL), STYLE_CLAIR)
            } else {
                Modifier.background(Color.White.copy(alpha = 0.16f), forme)
            },
        )
        .clip(forme)
        .drawWithCache {
            val trait = 1.dp.toPx()
            val lisere = Brush.verticalGradient(
                0f to Color.White.copy(alpha = 0.45f),
                0.5f to Color.White.copy(alpha = 0.08f),
                1f to Color.White.copy(alpha = 0.18f),
            )
            val reflet = Brush.verticalGradient(listOf(Color.White.copy(alpha = 0.25f), Color.Transparent), startY = 0f, endY = size.height * 0.45f)
            onDrawWithContent {
                drawRect(reflet, size = Size(size.width, size.height * 0.45f))
                val r = 16.dp.toPx() - trait / 2f
                drawRoundRect(
                    lisere, topLeft = Offset(trait / 2f, trait / 2f),
                    size = Size(size.width - trait, size.height - trait),
                    cornerRadius = androidx.compose.ui.geometry.CornerRadius(r, r), style = Stroke(trait),
                )
                drawContent()
            }
        }

/**
 * The « Nouveau message » floating button: a liquid glass chip.
 *  - API 33+: full haze-glass (blur, refraction, highlight);
 *  - API 31-32: haze-glass picks its own simplified rendering (blurred glass, no refraction);
 *  - below API 31: a drawn frosted glass (88% opaque veil), no blur.
 * On top, in every case: the top edge highlight and a light border.
 * A small scale on press (read at draw time). In EGA: the original square button.
 */
@Composable
fun BoutonNouveau(onClick: () -> Unit) {
    // Live and Sirène: their own button (shiny blue, embossed green), see Retro.kt.
    if (P.retro) return BoutonNouveauRetro(onClick)
    if (P.ega) {
        FloatingActionButton(onClick = onClick, containerColor = P.accentPlein, contentColor = P.surAccent, shape = RectangleShape) {
            Icon(Icons.Filled.Add, t("Nouveau message"))
        }
        return
    }
    val etat = LocalFlou.current
    val interactions = remember { MutableInteractionSource() }
    val presse by interactions.collectIsPressedAsState()
    val echelle = animateFloatAsState(
        if (presse) 0.9f else 1f,
        spring(dampingRatio = Spring.DampingRatioMediumBouncy, stiffness = Spring.StiffnessMedium),
        label = "echelle",
    )
    val verre = etat != null && Build.VERSION.SDK_INT >= 31
    val couleurIcone = P.surAccent
    val formeBouton = RoundedCornerShape(16.dp)
    Box(
        Modifier
            .graphicsLayer {
                scaleX = echelle.value
                scaleY = echelle.value
            }
            .size(56.dp)
            .shadow(
                8.dp, formeBouton,
                ambientColor = Color.Black.copy(alpha = 0.3f), spotColor = Color.Black.copy(alpha = 0.4f),
            )
            .then(
                if (verre) {
                    Modifier.hazeGlass(HazeInput.Sources(etat, SELECTION_LISTE), STYLE_PASTILLE)
                } else {
                    Modifier.background(P.accentPlein, formeBouton)
                },
            )
            .clip(formeBouton)
            .drawWithCache {
                val trait = 1.dp.toPx()
                // The border: light at the top, nearly off in the middle, a bit of return at the bottom.
                val lisere = Brush.verticalGradient(
                    0f to Color.White.copy(alpha = 0.35f),
                    0.5f to Color.White.copy(alpha = 0.05f),
                    1f to Color.White.copy(alpha = 0.12f),
                )
                // The highlight: a shiny crescent on the top edge.
                val reflet = Brush.verticalGradient(
                    listOf(Color.White.copy(alpha = 0.18f), Color.Transparent),
                    startY = 0f, endY = size.height * 0.45f,
                )
                onDrawWithContent {
                    // The highlight follows the button's shape: a band at the top, clipped
                    // by the rounded square (clip), fading toward the middle.
                    drawRect(reflet, size = Size(size.width, size.height * 0.45f))
                    val r = 16.dp.toPx() - trait / 2f
                    drawRoundRect(
                        lisere, topLeft = Offset(trait / 2f, trait / 2f),
                        size = Size(size.width - trait, size.height - trait),
                        cornerRadius = androidx.compose.ui.geometry.CornerRadius(r, r), style = Stroke(trait),
                    )
                    drawContent()
                }
            }
            .clickable(interactionSource = interactions, indication = ripple(color = couleurIcone), onClick = onClick)
            .semantics { role = Role.Button },
        contentAlignment = Alignment.Center,
    ) {
        Icon(Icons.Filled.Add, t("Nouveau message"), tint = couleurIcone, modifier = Modifier.size(28.dp))
    }
}
