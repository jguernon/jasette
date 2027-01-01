package ca.jasette.android.ui

import androidx.compose.foundation.layout.heightIn
import android.os.Build
import android.content.Context
import android.content.SharedPreferences
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.TextFieldColors
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import ca.jasette.android.R
import kotlin.math.sqrt

// ---- Themes: Dark, Material 3 Expressive, Glass and EGA (the desktop's, `enum Theme` in src/main.rs), Live and Sirène ----

/** The themes, kept in the "theme" setting by their id. */
enum class Theme(val id: String) {
    SOMBRE("sombre"),
    EXPRESSIVE("expressive"),
    EXPRESSIVE_DARK("expressive_dark"),
    VERRE("verre"),
    /** The 16-color screen of an 80s PC: EGA palette, IBM VGA 8x16 font, square corners. */
    EGA("ega"),
    /** The blue messenger of the 2000s: gradient sky, shiny blue header, green frames (Retro.kt). */
    LIVE("live"),
    /** The green messenger of the 2000s, Windows 2000 look: gray, bevels, green title bar (Retro.kt). */
    SIRENE("sirene");

    companion object {
        /** The theme for a settings id; dark by default. */
        fun depuis(id: String?) = entries.firstOrNull { it.id == id } ?: SOMBRE
    }
}

/** An opaque 0xRRGGBB color. */
fun couleur(hex: Long) = Color(0xFF000000 or hex)
private fun c(hex: Long) = couleur(hex)
/** A 0xRRGGBB color at the given opacity. */
private fun ca(hex: Long, a: Float) = c(hex).copy(alpha = a)
/** White at the given opacity. */
private fun blanc(a: Float) = Color.White.copy(alpha = a)
private val TRANSPARENT = Color.Transparent

// The glass colors (constants at the top of src/main.rs).
private const val ACCENT = 0x3b82f6L
private const val ACCENT_2 = 0x8b5cf6L
private const val PECHE = 0xffa878L
private const val FOND_VERRE = 0xebe9f5L // --ss-well
private const val TEXTE_FORT = 0x262628L
private const val TEXTE = 0x6a6a72L
private const val TEXTE_PALE = 0x9a9a9dL
private const val SUCCES = 0x16a34aL
private const val DANGER = 0xdc2626L

// The exact EGA palette (IBM EGA adapter, like ega-theme.css).
const val EGA_NOIR = 0x000000L
const val EGA_BLEU = 0x0000aaL
const val EGA_GRIS_CLAIR = 0xaaaaaaL
const val EGA_GRIS = 0x555555L
const val EGA_CYAN_VIF = 0x55ffffL
const val EGA_VERT_VIF = 0x55ff55L
const val EGA_ROUGE_VIF = 0xff5555L
const val EGA_MAGENTA_VIF = 0xff55ffL
const val EGA_JAUNE = 0xffff55L
const val EGA_BLANC = 0xffffffL

/** The gray of Windows 2000 windows (Sirène). */
const val GRIS_2000 = 0xd4d0c8L

/**
 * A pastel tint of the glass theme (the desktop's `TEINTES`): its id kept in
 * the settings, its displayed name, its background angle, then the three colors
 * of the halos (the first is the accent, the second ends the sent bubbles' gradient).
 */
class Teinte(val id: String, val nom: String, val angle: Float, val accent: Long, val accent2: Long, val halo: Long)

val TEINTES = listOf(
    Teinte("lavande", "Lavande", 250f, ACCENT, ACCENT_2, PECHE),
    Teinte("rose", "Rose", 335f, 0xdb2f74L, 0xb03fd0L, 0xffb38aL),
    Teinte("peche", "Pêche", 20f, 0xe0552bL, 0xd93a6aL, 0xffd166L),
    Teinte("citron", "Citron", 52f, 0xb07a00L, 0xd08a00L, 0x9be27aL),
    Teinte("menthe", "Menthe", 155f, 0x0b8f6aL, 0x14a3a0L, 0xb8e86aL),
    Teinte("ciel", "Ciel", 200f, 0x0a7fc4L, 0x1aa6c9L, 0x7be0c4L),
    Teinte("lilas", "Lilas", 285f, 0x9333eaL, 0xc026d3L, 0xf9a8d4L),
    Teinte("corail", "Corail", 5f, 0xd93b3bL, 0xe0613aL, 0xffc078L),
)

/** An HSL color like gpui's `hsla()` (hue in degrees). */
fun hsl(angle: Float, s: Float, l: Float) = Color.hsl(((angle % 360f) + 360f) % 360f, s, l)

/** The glass background of a tint (lavender keeps its original background, --ss-well). */
private fun fondVerre(t: Teinte) = if (t.id == "lavande") c(FOND_VERRE) else hsl(t.angle, 0.4f, 0.935f)

/**
 * A theme's colors (the desktop's `struct Palette`), plus what Android
 * adds: the screens' background and their top bar, the accent
 * fills (sent bubbles, buttons), the text on top of them, etc.
 */
class Palette(
    val theme: Theme,
    /** The window background (under the glass halos). */
    val fond: Color,
    /** The background of a screen laid on the window (the list, the settings). */
    val ecran: Color,
    /** The screens' top bar. */
    val barre: Color,
    /** The rail and the bottom bar. */
    val liste: Color,
    val fil: Color,
    /** Received bubble, attachment, send bar field, settings groups. */
    val surface: Color,
    /** A received bubble's border (transparent in dark). */
    val bordBulle: Color,
    /** The border of cards and groups (transparent in dark). */
    val bordCarte: Color,
    /** The line between two rows of a group. */
    val filet: Color,
    val champ: Color,
    val choisi: Color,
    val survol: Color,
    val traitFin: Color,
    /** Menus, bottom sheets and dialogs: opaque. */
    val menu: Color,
    val carte: Color,
    val texteFort: Color,
    val texte: Color,
    val textePale: Color,
    val apercu: Color,
    val icone: Color,
    /** The accent of icons, check marks and links. */
    val accent: Color,
    /** The flat accent under white text (buttons, badges, floating button). */
    val accentPlein: Color,
    /** The background of a sent bubble or a filled button (the glass gradient). */
    val degrade: Brush,
    /** The text on the filled accent. */
    val surAccent: Color,
    /** The bars' titles (yellow in EGA). */
    val titre: Color,
    val expediteur: Color,
    val jourFond: Color,
    val jourTexte: Color,
    val heureRecue: Color,
    val heureEnvoyee: Color,
    /** The "read" and "failed" check marks on my bubble. */
    val luSurBulle: Color,
    val echecSurBulle: Color,
    /** The switch when off: its track. */
    val interrupteurEteint: Color,
    /** The highlight of found messages. */
    val trouve: Color,
    val danger: Color,
    val succes: Color,
    val averti: Color,
    val avatarDefaut: Color,
    /** The glass's color halos, like the desktop's `halo()`. */
    val halos: List<Halo> = emptyList(),
    /** Behind the status bar, above the title bars of Live and Sirène. */
    val bandeau: Color = barre,
    /** The title, subtitle and icons on the top bar. */
    val texteBarre: Color = titre,
    val sousTitreBarre: Color = textePale,
    val iconeBarre: Color = icone,
    /** An "active" icon on the top bar (open magnifier, Done). */
    val accentBarre: Color = accent,
    /** The selected list row (two panes), the selected Head, the rail indicator; and its text. */
    val selection: Color = choisi,
    val surSelection: Color = texteFort,
) {
    val expressive get() = theme == Theme.EXPRESSIVE || theme == Theme.EXPRESSIVE_DARK
    val ega get() = theme == Theme.EGA
    val live get() = theme == Theme.LIVE
    val sirene get() = theme == Theme.SIRENE
    /** Light theme (Expressive, Glass, Live, Sirène): dark icons in the system bars. */
    val clair get() = theme == Theme.VERRE || theme == Theme.EXPRESSIVE || live || sirene
    /** Live or Sirène: drawn bars, thread without bubbles (« X dit (19:24) : »). */
    val retro get() = live || sirene
    /** Square corners: EGA and Sirène. */
    val carre get() = ega || sirene
    /** No smooth animation, everything changes at once: EGA and Sirène. */
    val sec get() = ega || sirene
    /** No blur and no liquid glass: opaque bars (Expressive, EGA, Live, Sirène). */
    val plein get() = ega || live || sirene || expressive
}

/** A glass halo, with the desktop's measurements (color, opacity, x, y, size, in a 1280 × 820 window). */
class Halo(val couleur: Color, val opacite: Float, val x: Float, val y: Float, val taille: Float)

private fun sombre() = Palette(
    theme = Theme.SOMBRE,
    fond = c(0x1c1c1e), ecran = c(0x1c1c1e), barre = c(0x1c1c1e), liste = c(0x252527), fil = c(0x000000),
    surface = c(0x2c2c2e), bordBulle = TRANSPARENT, bordCarte = TRANSPARENT, filet = c(0x1c1c1e),
    champ = c(0x333336), choisi = c(0x3a3a3c), survol = c(0x2e2e30), traitFin = c(0x333335),
    menu = c(0x2c2c2e), carte = c(0x1c1c1e),
    texteFort = c(0xffffff), texte = c(0xc7c7cc), textePale = c(0x8e8e93), apercu = c(0xa0a0a5), icone = c(0xa0a0a5),
    accent = c(0x2f6bff), accentPlein = c(0x2f6bff), degrade = SolidColor(c(0x2f6bff)),
    surAccent = Color.White, titre = c(0xffffff),
    expediteur = c(0xf08a6c), jourFond = c(0x2c2c2e), jourTexte = c(0xffffff),
    heureRecue = c(0x8e8e93), heureEnvoyee = blanc(0.7f),
    luSurBulle = c(0xa8dcff), echecSurBulle = c(0xffb4ae),
    interrupteurEteint = c(0x48484a), trouve = c(0xffd60a),
    danger = c(0xff453a), succes = c(0x30d158), averti = c(0xd97706), avatarDefaut = c(ACCENT),
)

/** Both variants use the user's Android palette, independent of the system's day/night setting.
 * The bundled colors also serve as a fallback before Android 12. */
private fun expressiveColors(ctx: Context?, dark: Boolean): ColorScheme {
    if (ctx != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
        val system = if (dark) dynamicDarkColorScheme(ctx) else dynamicLightColorScheme(ctx)
        return if (dark) system.copy(background = Color.Black, surface = Color.Black) else system
    }
    return if (dark) darkColorScheme(
        primary = c(0xd0bcff), onPrimary = c(0x33136b), primaryContainer = c(0x50299d),
        secondary = c(0x89d5c3), secondaryContainer = c(0x14483f), onSecondaryContainer = c(0xafeedd),
        tertiary = c(0xffb599), tertiaryContainer = c(0x702b12), onTertiaryContainer = c(0xffdccc),
        background = Color.Black, surface = Color.Black, onSurface = c(0xf4ecff), onSurfaceVariant = c(0xd2c6e1),
        surfaceContainer = c(0x1c1923), surfaceContainerHigh = c(0x292331), surfaceContainerLowest = Color.Black,
        outline = c(0xb8abc9), outlineVariant = c(0x494252),
    ) else lightColorScheme(
        primary = c(0x6638cb), onPrimary = Color.White, primaryContainer = c(0xe9dffd),
        secondary = c(0x00664e), secondaryContainer = c(0xafeedd), onSecondaryContainer = c(0x00382d),
        tertiary = c(0x904100), tertiaryContainer = c(0xffdccc), onTertiaryContainer = c(0x702b12),
        background = c(0xf1eafa), surface = c(0xfffaff), onSurface = c(0x241837), onSurfaceVariant = c(0x453955),
        surfaceContainerLow = c(0xf7f2ff), surfaceContainer = c(0xf1eafa), surfaceContainerHigh = c(0xe9dffd),
        outline = c(0x60556f), outlineVariant = c(0xdad1e6), error = c(0xb3261e),
    )
}

// Jasette uses the same text and link colors on cards, selected rows and bubbles.
// Adapt only tones that lack contrast on the least favorable of those surfaces.
private fun Color.legibleOn(base: Color): Color {
    val bg = base.luminance()
    val toward = if (bg > 0.179f) Color.Black else Color.White
    for (step in 0..19) {
        val tone = if (step == 0) this else lerp(this, toward, step / 20f)
        val fg = tone.luminance()
        if ((maxOf(fg, bg) + 0.05f) >= 4.5f * (minOf(fg, bg) + 0.05f)) return tone
    }
    return toward
}

private fun expressivePalette(theme: Theme, s: ColorScheme): Palette {
    val dark = theme == Theme.EXPRESSIVE_DARK
    val background = if (dark) Color.Black else s.surfaceContainer
    val card = if (dark) s.surfaceContainer else s.surface
    val surface = s.surfaceContainerHigh
    // With Android's higher contrast setting a container can invert polarity.
    // These rows share ordinary labels and links, so tint the card in that case.
    val selected = if (s.onSurface.legibleOn(s.secondaryContainer) == s.onSurface) s.secondaryContainer
        else lerp(card, s.secondaryContainer, 0.35f)
    val bases = listOf(background, card, surface, selected)
    val base = if (dark) bases.maxBy { it.luminance() } else bases.minBy { it.luminance() }
    val text = s.onSurfaceVariant.legibleOn(base)
    val muted = s.outline.legibleOn(base)
    val onPrimary = s.onPrimary.legibleOn(s.primary)
    return Palette(
        theme = theme, fond = background, ecran = background, barre = s.surface, liste = s.surface,
        fil = if (dark) Color.Black else s.surfaceContainerLow,
        surface = surface, bordBulle = TRANSPARENT, bordCarte = TRANSPARENT, filet = s.outlineVariant,
        champ = surface, choisi = selected, survol = selected, traitFin = s.outlineVariant,
        menu = card, carte = card, texteFort = s.onSurface, texte = text, textePale = muted,
        apercu = text, icone = text, accent = s.primary.legibleOn(base), accentPlein = s.primary,
        degrade = SolidColor(s.primary), surAccent = onPrimary, titre = s.onSurface, expediteur = s.tertiary.legibleOn(base),
        jourFond = s.tertiaryContainer, jourTexte = s.onTertiaryContainer.legibleOn(s.tertiaryContainer),
        heureRecue = muted, heureEnvoyee = onPrimary, luSurBulle = s.secondaryContainer.legibleOn(s.primary),
        echecSurBulle = s.errorContainer.legibleOn(s.primary), interrupteurEteint = s.outline,
        trouve = if (dark) s.tertiary else s.tertiaryContainer, danger = s.error, succes = s.secondary,
        averti = s.tertiary, avatarDefaut = (if (dark) s.primaryContainer else s.primary).legibleOn(Color.White),
        surSelection = s.onSecondaryContainer.legibleOn(selected),
    )
}

private class ExpressiveStyle(ctx: Context?, theme: Theme) {
    val colors = expressiveColors(ctx, theme == Theme.EXPRESSIVE_DARK)
    val palette = expressivePalette(theme, colors)
}

private fun verre(t: Teinte) = Palette(
    theme = Theme.VERRE,
    fond = fondVerre(t),
    ecran = blanc(0.5f), barre = TRANSPARENT, liste = blanc(0.5f), fil = blanc(0.42f),
    surface = blanc(0.85f), bordBulle = blanc(0.95f), bordCarte = blanc(0.75f), filet = fondVerre(t),
    champ = blanc(0.7f), choisi = blanc(0.82f), survol = blanc(0.45f), traitFin = blanc(0.55f),
    // The desktop's menu (white at 94%) laid on the background: opaque, for sheets and dialogs.
    menu = lerp(fondVerre(t), Color.White, 0.94f),
    carte = blanc(0.72f),
    texteFort = c(TEXTE_FORT), texte = c(TEXTE), textePale = c(TEXTE_PALE), apercu = c(TEXTE), icone = c(TEXTE),
    accent = c(t.accent), accentPlein = c(t.accent),
    degrade = Brush.linearGradient(listOf(c(t.accent), c(t.accent2)), Offset.Zero, Offset.Infinite),
    surAccent = Color.White, titre = c(TEXTE_FORT),
    expediteur = c(t.accent2), jourFond = blanc(0.5f), jourTexte = c(TEXTE),
    heureRecue = c(TEXTE_PALE), heureEnvoyee = blanc(0.8f),
    luSurBulle = c(0x5eead4), echecSurBulle = c(0xfca5a5),
    interrupteurEteint = ca(TEXTE_PALE, 0.35f), trouve = c(0xfbbf24),
    danger = c(DANGER), succes = c(SUCCES), averti = c(0xd97706), avatarDefaut = c(ACCENT),
    halos = listOf(
        Halo(c(t.accent), 0.42f, -180f, -220f, 760f),
        Halo(c(t.accent2), 0.36f, 760f, -160f, 720f),
        Halo(c(t.halo), 0.40f, 300f, 520f, 760f),
    ),
)

/**
 * Claude Desktop's EGA (ega-theme.css): everything on black, light gray
 * text, titles and names in yellow, selection white on blue, gray lines
 * (#555555) or light gray (#AAAAAA), bright cyan accent, blue fills.
 */
private fun egaPalette() = Palette(
    theme = Theme.EGA,
    fond = c(EGA_NOIR), ecran = c(EGA_NOIR), barre = c(EGA_NOIR), liste = c(EGA_NOIR), fil = c(EGA_NOIR),
    surface = c(EGA_NOIR), bordBulle = c(EGA_GRIS_CLAIR), bordCarte = c(EGA_GRIS), filet = c(EGA_GRIS),
    champ = c(EGA_NOIR), choisi = c(EGA_BLEU), survol = c(EGA_GRIS), traitFin = c(EGA_GRIS),
    menu = c(EGA_NOIR), carte = c(EGA_NOIR),
    texteFort = c(EGA_BLANC), texte = c(EGA_GRIS_CLAIR), textePale = c(EGA_GRIS_CLAIR),
    apercu = c(EGA_GRIS_CLAIR), icone = c(EGA_GRIS_CLAIR),
    accent = c(EGA_CYAN_VIF), accentPlein = c(EGA_BLEU), degrade = SolidColor(c(EGA_BLEU)),
    surAccent = c(EGA_BLANC), titre = c(EGA_JAUNE),
    expediteur = c(EGA_JAUNE), jourFond = c(EGA_NOIR), jourTexte = c(EGA_JAUNE),
    heureRecue = c(EGA_GRIS), heureEnvoyee = c(EGA_GRIS_CLAIR),
    luSurBulle = c(EGA_CYAN_VIF), echecSurBulle = c(EGA_ROUGE_VIF),
    // The dark theme's dark gray (#48484a), snapped to EGA gray (`ega_snap`).
    interrupteurEteint = c(EGA_GRIS), trouve = c(EGA_JAUNE),
    danger = c(EGA_ROUGE_VIF), succes = c(EGA_VERT_VIF), averti = c(0xaa5500), avatarDefaut = c(EGA_BLEU),
)

/**
 * Live: the blue messenger of the 2000s (mockup Main.dc.html). A gradient
 * sky behind, very pale blue screens, white for fields and
 * cards, blue borders (#94bbe8), text #1d2f4a, names #12335e. The top
 * bar is blue and shiny, and so is the Send button (Retro.kt).
 */
private fun livePalette() = Palette(
    theme = Theme.LIVE,
    fond = c(0xd7e9fb), ecran = ca(0xeaf3fd, 0.86f), barre = c(0xcfe3fa), liste = c(0xd6e8fb), fil = c(0xf7fbff),
    surface = c(0xffffff), bordBulle = c(0x94bbe8), bordCarte = c(0x94bbe8), filet = c(0xc3dbf5),
    champ = c(0xf6faff), choisi = c(0xd4e6fa), survol = c(0xe3f0fd), traitFin = c(0xb9d3f1),
    menu = c(0xf7fbff), carte = c(0xffffff),
    texteFort = c(0x12335e), texte = c(0x1d2f4a), textePale = c(0x4d6584), apercu = c(0x3f5d85), icone = c(0x1f5fb8),
    accent = c(0x0b5bc4), accentPlein = c(0x2f7ee0), degrade = BRILLANT_LIVE,
    surAccent = Color.White, titre = c(0x12335e),
    expediteur = c(0x0b5bc4), jourFond = c(0xe3f0fd), jourTexte = c(0x3f5d85),
    heureRecue = c(0x5d7088), heureEnvoyee = blanc(0.85f),
    luSurBulle = c(0xbff0a8), echecSurBulle = c(0xffc2b8),
    interrupteurEteint = c(0xa9c0dc), trouve = c(0xf2c230),
    danger = c(0xc0281a), succes = c(0x2f8a22), averti = c(0xc07a12), avatarDefaut = c(0x2f7ee0),
    bandeau = c(0xdcebfc), texteBarre = Color.White, sousTitreBarre = blanc(0.88f), iconeBarre = Color.White,
    accentBarre = c(0xfff3a0), selection = c(0xbcd9fb),
)

/**
 * Sirène: the green messenger of the 2000s, Windows 2000 look (mockup
 * Sirene.dc.html). Gray #d4d0c8, light bevels top-left and dark ones
 * bottom-right, sunken fields and lists on white, green title bar,
 * navy #0a246a selection with white text, green Send button (Retro.kt).
 */
private fun sirenePalette() = Palette(
    theme = Theme.SIRENE,
    fond = c(GRIS_2000), ecran = c(GRIS_2000), barre = c(GRIS_2000), liste = c(GRIS_2000), fil = c(0xffffff),
    surface = c(0xffffff), bordBulle = c(0x808080), bordCarte = c(0x808080), filet = c(0xc0c0c0),
    champ = c(0xffffff), choisi = c(0xc9d3ea), survol = c(0xe4f3e0), traitFin = c(0x808080),
    menu = c(GRIS_2000), carte = c(0xffffff),
    texteFort = c(0x000000), texte = c(0x202020), textePale = c(0x505050), apercu = c(0x404040), icone = c(0x202020),
    accent = c(0x1f6f2a), accentPlein = c(0x2e9a3f), degrade = SolidColor(c(0x2e9a3f)),
    surAccent = Color.White, titre = c(0x000000),
    expediteur = c(0xc01818), jourFond = c(0xffffe1), jourTexte = c(0x000000),
    heureRecue = c(0x6a6a6a), heureEnvoyee = blanc(0.85f),
    luSurBulle = c(0xb8f5a8), echecSurBulle = c(0xffb4ae),
    interrupteurEteint = c(0xa0a0a0), trouve = c(0xffe26a),
    danger = c(0xc01818), succes = c(0x1f8a2f), averti = c(0x8a6200), avatarDefaut = c(0x2e9a3f),
    bandeau = c(GRIS_2000), texteBarre = Color.White, sousTitreBarre = blanc(0.88f), iconeBarre = Color.White,
    accentBarre = c(0xffff99), selection = c(0x0a246a), surSelection = Color.White,
)

/** The chosen theme and tint: Compose state, kept in SharedPreferences. */
object Apparence {
    private const val PREFS = "reglages"
    private var prefs: SharedPreferences? = null

    var theme by mutableStateOf(Theme.SOMBRE)
        private set
    var teinte by mutableStateOf(TEINTES[0])
        private set

    private val SOMBRE = sombre()
    private var light by mutableStateOf(ExpressiveStyle(null, Theme.EXPRESSIVE))
    private var black by mutableStateOf(ExpressiveStyle(null, Theme.EXPRESSIVE_DARK))
    val expressiveScheme get() = if (theme == Theme.EXPRESSIVE_DARK) black.colors else light.colors
    val expressivePreviews get() = listOf(light.palette, black.palette)

    fun refreshColors(ctx: Context) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            light = ExpressiveStyle(ctx, Theme.EXPRESSIVE)
            black = ExpressiveStyle(ctx, Theme.EXPRESSIVE_DARK)
        }
    }

    private val EGA = egaPalette()
    private val LIVE = livePalette()
    private val SIRENE = sirenePalette()
    private val VERRES = TEINTES.associate { it.id to verre(it) }

    /** The current theme's palette (reading [theme] and [teinte] subscribes the caller). */
    val palette: Palette get() = when (theme) {
        Theme.SOMBRE -> SOMBRE
        Theme.EXPRESSIVE -> light.palette
        Theme.EXPRESSIVE_DARK -> black.palette
        Theme.EGA -> EGA
        Theme.LIVE -> LIVE
        Theme.SIRENE -> SIRENE
        Theme.VERRE -> VERRES.getValue(teinte.id)
    }

    fun charger(ctx: Context) {
        refreshColors(ctx)
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        theme = Theme.depuis(p.getString("theme", null))
        teinte = TEINTES.firstOrNull { it.id == p.getString("teinte", null) } ?: TEINTES[0]
    }

    fun choisirTheme(t: Theme) {
        theme = t
        prefs?.edit()?.putString("theme", t.id)?.apply()
    }

    fun choisirTeinte(t: Teinte) {
        teinte = t
        prefs?.edit()?.putString("teinte", t.id)?.apply()
    }
}

/**
 * The current theme's palette, under the usual names (`P.fond`, `P.accent`…):
 * each read goes through [Apparence]'s state, so changing theme redraws everything.
 */
object P {
    private val p get() = Apparence.palette
    val expressive get() = p.expressive
    val ega get() = p.ega
    val live get() = p.live
    val sirene get() = p.sirene
    val clair get() = p.clair
    val retro get() = p.retro
    val carre get() = p.carre
    val sec get() = p.sec
    val plein get() = p.plein
    val fond get() = p.fond
    val ecran get() = p.ecran
    val barre get() = p.barre
    val liste get() = p.liste
    val fil get() = p.fil
    /** Received bubble, attachment, send bar field. */
    val surface get() = p.surface
    val bordBulle get() = p.bordBulle
    val bordCarte get() = p.bordCarte
    val filet get() = p.filet
    val champ get() = p.champ
    val choisi get() = p.choisi
    val survol get() = p.survol
    val traitFin get() = p.traitFin
    val menu get() = p.menu
    val carte get() = p.carte
    val texteFort get() = p.texteFort
    val texte get() = p.texte
    val textePale get() = p.textePale
    val apercu get() = p.apercu
    val icone get() = p.icone
    val accent get() = p.accent
    val accentPlein get() = p.accentPlein
    val degrade get() = p.degrade
    val surAccent get() = p.surAccent
    val titre get() = p.titre
    /** The sender's name in a group. */
    val expediteur get() = p.expediteur
    val jourFond get() = p.jourFond
    val jourTexte get() = p.jourTexte
    val heureRecue get() = p.heureRecue
    val heureEnvoyee get() = p.heureEnvoyee
    val luSurBulle get() = p.luSurBulle
    val echecSurBulle get() = p.echecSurBulle
    val interrupteurEteint get() = p.interrupteurEteint
    val trouve get() = p.trouve
    val danger get() = p.danger
    val succes get() = p.succes
    val averti get() = p.averti
    /** The default accent for avatars without a color (the desktop's ACCENT). */
    val avatarDefaut get() = p.avatarDefaut
    val bandeau get() = p.bandeau
    val texteBarre get() = p.texteBarre
    val sousTitreBarre get() = p.sousTitreBarre
    val iconeBarre get() = p.iconeBarre
    val accentBarre get() = p.accentBarre
    val selection get() = p.selection
    val surSelection get() = p.surSelection
    /** The text font: the system's, or IBM VGA 8x16 in EGA. */
    val police: FontFamily get() = if (p.ega) POLICE_IBM else FontFamily.Default
}

/** The IBM VGA 8x16 font (PxPlus, from "The Ultimate Oldschool PC Font Pack", CC BY-SA 4.0). */
private val POLICE_IBM = FontFamily(Font(R.font.pxplus_ibm_vga_8x16))

// ---- Shapes: the desktop's `rayon()`, square corners in EGA ----

/** A corner's radius: the one requested, or a square corner in EGA. */
fun rayon(r: Dp): Dp = when {
    P.carre -> 0.dp
    P.expressive && r >= 12.dp && r < 24.dp -> r + 5.dp
    else -> r
}

/** A rounded rectangle of radius [r] (square in EGA). */
fun forme(r: Dp): Shape = if (P.carre) RectangleShape else RoundedCornerShape(rayon(r))

/** A circle (avatar, badge): square in EGA. */
val formeRonde: Shape get() = if (P.carre) RectangleShape else CircleShape
/** A pill (day, reactions, buttons): square in EGA. */
val formePilule: Shape get() = if (P.carre) RectangleShape else RoundedCornerShape(50)

/** A bubble's four corners (square in EGA and Sirène). */
fun formeBulle(hautGauche: Dp, hautDroit: Dp, basDroit: Dp, basGauche: Dp): Shape =
    if (P.carre) RectangleShape else RoundedCornerShape(rayon(hautGauche), rayon(hautDroit), rayon(basDroit), rayon(basGauche))

/**
 * A card (the desktop's `verre()`): a flat fill, its border (translucent white on
 * glass, gray in EGA, none in dark), corners of radius [r] (square in EGA).
 */
fun Modifier.carte(r: Dp, fond: Color = P.surface, bord: Color = P.bordCarte): Modifier {
    // Sirène: a sunken field (dark border top-left, light bottom-right).
    if (P.sirene) return background(fond).relief(enfonce = true)
    val f = forme(r)
    return clip(f).background(fond).let { if (bord.alpha > 0f) it.border(1.dp, bord, f) else it }
}

/**
 * The common radius of input fields (writing bar, search, new
 * message, « Quoi de neuf ? », settings…): a pill of [HAUT_CHAMP]; on
 * several lines, the same radius, like the growing writing bar.
 * Square in EGA and Sirène (via [forme]).
 */
val HAUT_CHAMP = 44.dp
val RAYON_CHAMP = HAUT_CHAMP / 2

/** The fields' shape (also for OutlinedTextField). */
val formeChamp: Shape get() = forme(RAYON_CHAMP)

/** The common background, outline, height and radius of rounded fields. */
fun Modifier.champRond(): Modifier = heightIn(min = HAUT_CHAMP).carte(RAYON_CHAMP)

/**
 * A field on a raised surface (sheet, dialog, card): the
 * surface already has [champRond]'s tone there, so it got lost. Dark: a lighter
 * tone and a border; Glass: the tinted background and a border. Live, Sirène and EGA
 * already set their fields apart (bordered white, sunken, gray border).
 */
private val sombreSeul get() = Apparence.theme == Theme.SOMBRE
private val verreSeul get() = Apparence.theme == Theme.VERRE
private val champAPart get() = sombreSeul || verreSeul || P.expressive
val fondChampSurface: Color get() = when {
    sombreSeul -> c(0x3a3a3c)
    verreSeul -> P.fond
    else -> P.surface
}
val bordChampSurface: Color get() = when {
    sombreSeul -> c(0x4a4a4e)
    verreSeul -> Color.Black.copy(alpha = 0.12f)
    else -> P.bordCarte
}
fun Modifier.champSurface(): Modifier = heightIn(min = HAUT_CHAMP).carte(RAYON_CHAMP, fondChampSurface, bordChampSurface)

/** Common OutlinedTextField colors (Discord token, Bluesky, login…): same tone as [champSurface]. */
@Composable
fun couleursChamp(): TextFieldColors = if (champAPart) {
    OutlinedTextFieldDefaults.colors(
        focusedBorderColor = P.accent, cursorColor = P.accent, unfocusedBorderColor = bordChampSurface,
        focusedContainerColor = fondChampSurface, unfocusedContainerColor = fondChampSurface,
    )
} else {
    OutlinedTextFieldDefaults.colors(focusedBorderColor = P.accent, cursorColor = P.accent)
}

/** A floating bar: soft shadow, or a framed EGA window with a hard drop shadow. */
fun Modifier.flottant(r: Dp): Modifier {
    val f = forme(r)
    return if (P.ega) {
        drawBehind { drawRect(c(EGA_GRIS), topLeft = Offset(3.dp.toPx(), 3.dp.toPx()), size = size) }
            .background(c(EGA_NOIR)).border(1.dp, c(EGA_GRIS_CLAIR), f)
    } else if (P.sirene) {
        // A Windows 2000 window: gray, raised, crisp drop shadow.
        drawBehind { drawRect(c(0x404040).copy(alpha = 0.45f), topLeft = Offset(2.dp.toPx(), 2.dp.toPx()), size = size) }
            .background(P.menu).relief(enfonce = false)
    } else {
        shadow(8.dp, f).clip(f).background(P.menu).let { if (P.bordCarte.alpha > 0f) it.border(1.dp, P.bordCarte, f) else it }
    }
}

/**
 * The window background: the theme's flat fill and, in glass, its three blurred
 * color halos (the desktop's `halo()`: a disc of which only the very blurred shadow
 * shows). Their positions follow the screen, based on a 1280 × 820 desktop window.
 */
fun Modifier.fondFenetre(): Modifier {
    val pal = Apparence.palette
    // Live: the mockup's sky (160°, from strong blue at the top to very pale blue at the bottom).
    if (pal.live) return drawBehind {
        drawRect(
            Brush.linearGradient(
                0f to c(0x5f9fe8), 0.45f to c(0x9cc7f4), 1f to c(0xd7e9fb),
                start = Offset.Zero, end = Offset(size.width * 0.36f, size.height),
            ),
        )
    }
    val b = background(pal.fond)
    if (pal.halos.isEmpty()) return b
    return b.drawBehind {
        val echelle = sqrt(size.width * size.height) / sqrt(1280f * 820f)
        for (h in pal.halos) {
            val r = h.taille / 2f
            // The disc's center, scaled to the screen size.
            val centre = Offset((h.x + r) / 1280f * size.width, (h.y + r) / 820f * size.height)
            val a = (h.opacite * 1.9f).coerceAtMost(1f)
            val rayonPx = r * echelle
            // A disc of radius r blurred over r: full at the center, half
            // at its edge, faded out at two radii.
            val pinceau = Brush.radialGradient(
                0f to h.couleur.copy(alpha = a * 0.95f),
                0.25f to h.couleur.copy(alpha = a * 0.84f),
                0.5f to h.couleur.copy(alpha = a * 0.5f),
                0.75f to h.couleur.copy(alpha = a * 0.16f),
                1f to h.couleur.copy(alpha = 0f),
                center = centre,
                radius = rayonPx * 2f,
            )
            drawCircle(pinceau, radius = rayonPx * 2f, center = centre)
        }
    }
}

// ---- Controls ----

/**
 * The desktop's switch (`ligne_interrupteur`): 44 × 26, accent track
 * (gradient in glass, blue in EGA) when on, gray and clearly visible when off,
 * white thumb; square in EGA.
 */
@Composable
fun Interrupteur(actif: Boolean, changer: (Boolean) -> Unit) {
    val decalage by animateDpAsState(
        if (actif) 18.dp else 0.dp, if (P.sec) snap() else spring(), label = "interrupteur",
    )
    val thumbSize = if (P.expressive) {
        val size by animateDpAsState(if (actif) 20.dp else 14.dp, spring(dampingRatio = 0.7f), label = "switch thumb")
        size
    } else 20.dp
    Box(
        Modifier.size(44.dp, 26.dp).clip(formePilule)
            .let { if (actif) it.background(P.degrade) else it.background(P.interrupteurEteint) }
            .clickable { changer(!actif) }
            .padding(3.dp),
    ) {
        Box(
            Modifier.padding(start = decalage + (20.dp - thumbSize) / 2, top = (20.dp - thumbSize) / 2).size(thumbSize)
                .let { if (P.carre) it else it.shadow(2.dp, CircleShape) }
                .clip(formeRonde).background(if (P.sirene) c(GRIS_2000) else if (P.expressive && actif) P.surAccent else Color.White)
                .let { if (P.sirene) it.relief(enfonce = false, epaisseur = 1.5.dp) else it },
        )
    }
}

/** The shape of Material buttons (pill, or square in EGA). */
val formeBouton: Shape get() = if (P.carre) RectangleShape else CircleShape

/** In EGA, the nearest dark EGA color (avatar without photo, like `ega_fond`). */
fun fondAvatar(couleur: Color): Color {
    if (!P.ega) return couleur
    val parmi = listOf(0x0000aaL, 0x00aa00L, 0x00aaaaL, 0xaa0000L, 0xaa00aaL, 0xaa5500L, 0x555555L)
    return c(parmi.minBy { x ->
        val r = ((x shr 16) and 0xff) / 255f - couleur.red
        val g = ((x shr 8) and 0xff) / 255f - couleur.green
        val b = (x and 0xff) / 255f - couleur.blue
        r * r + g * g + b * b
    })
}

/**
 * The system bars follow the theme: transparent (the app draws underneath,
 * in the screen's color), dark icons on light themes (Glass, Live,
 * Sirène), light otherwise.
 */
@Composable
private fun BarresSysteme() {
    val activite = LocalContext.current as? ComponentActivity ?: return
    val clair = P.clair
    DisposableEffect(clair) {
        val transparent = android.graphics.Color.TRANSPARENT
        val style = if (clair) SystemBarStyle.light(transparent, transparent) else SystemBarStyle.dark(transparent)
        activite.enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
        // No forced scrim under the three-button navigation bar.
        if (android.os.Build.VERSION.SDK_INT >= 29) activite.window.isNavigationBarContrastEnforced = false
        onDispose {}
    }
}

/** Material typography, all in the IBM font for EGA. */
private val TYPO_EGA: Typography by lazy {
    val base = Typography()
    fun TextStyle.ibm() = copy(fontFamily = POLICE_IBM)
    Typography(
        displayLarge = base.displayLarge.ibm(), displayMedium = base.displayMedium.ibm(), displaySmall = base.displaySmall.ibm(),
        headlineLarge = base.headlineLarge.ibm(), headlineMedium = base.headlineMedium.ibm(), headlineSmall = base.headlineSmall.ibm(),
        titleLarge = base.titleLarge.ibm(), titleMedium = base.titleMedium.ibm(), titleSmall = base.titleSmall.ibm(),
        bodyLarge = base.bodyLarge.ibm(), bodyMedium = base.bodyMedium.ibm(), bodySmall = base.bodySmall.ibm(),
        labelLarge = base.labelLarge.ibm(), labelMedium = base.labelMedium.ibm(), labelSmall = base.labelSmall.ibm(),
    )
}
private val TYPO = Typography()

/** All Material shapes square, for EGA. */
private val CARRE = RoundedCornerShape(0.dp)
private val FORMES_EGA = Shapes(extraSmall = CARRE, small = CARRE, medium = CARRE, large = CARRE, extraLarge = CARRE)
private val FORMES = Shapes()

// Jasette's expressive shapes and weights, built from the stable Material 3 primitives.
private val EXPRESSIVE_SHAPES = Shapes(
    extraSmall = RoundedCornerShape(6.dp), small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(18.dp), large = RoundedCornerShape(24.dp),
    extraLarge = RoundedCornerShape(32.dp),
)
private val EXPRESSIVE_TYPE = Typography(
    headlineLarge = TYPO.headlineLarge.copy(fontWeight = FontWeight.Bold),
    headlineMedium = TYPO.headlineMedium.copy(fontWeight = FontWeight.Bold),
    headlineSmall = TYPO.headlineSmall.copy(fontWeight = FontWeight.Bold),
    titleLarge = TYPO.titleLarge.copy(fontWeight = FontWeight.Bold),
    titleMedium = TYPO.titleMedium.copy(fontWeight = FontWeight.Bold),
    titleSmall = TYPO.titleSmall.copy(fontWeight = FontWeight.SemiBold),
    labelLarge = TYPO.labelLarge.copy(fontWeight = FontWeight.SemiBold),
    labelMedium = TYPO.labelMedium.copy(fontWeight = FontWeight.SemiBold),
)

@Composable
fun JasetteTheme(contenu: @Composable () -> Unit) {
    BarresSysteme()
    val couleurs = if (P.expressive) {
        Apparence.expressiveScheme
    } else if (P.clair) {
        lightColorScheme(
            primary = P.accent, onPrimary = Color.White, secondary = P.expediteur,
            background = P.fond, onBackground = P.texteFort, surface = P.menu, onSurface = P.texteFort,
            surfaceVariant = P.champ, onSurfaceVariant = P.texte,
            surfaceContainer = P.menu, surfaceContainerHigh = P.menu, surfaceContainerHighest = P.menu,
            surfaceContainerLow = P.menu, surfaceContainerLowest = P.menu,
            outline = P.textePale, outlineVariant = P.traitFin, error = P.danger,
        )
    } else {
        darkColorScheme(
            primary = P.accent, onPrimary = if (P.ega) Color.Black else Color.White, secondary = P.expediteur,
            background = P.fond, onBackground = P.texteFort, surface = P.fond, onSurface = P.texteFort,
            surfaceVariant = P.surface, onSurfaceVariant = P.texte,
            surfaceContainer = P.menu, surfaceContainerHigh = P.menu, surfaceContainerHighest = P.champ,
            outline = if (P.ega) P.texte else P.traitFin, outlineVariant = P.traitFin, error = P.danger,
        )
    }
    MaterialTheme(
        colorScheme = couleurs,
        typography = when {
            P.ega -> TYPO_EGA
            P.expressive -> EXPRESSIVE_TYPE
            else -> TYPO
        },
        shapes = when {
            P.carre -> FORMES_EGA
            P.expressive -> EXPRESSIVE_SHAPES
            else -> FORMES
        },
        content = contenu,
    )
}
