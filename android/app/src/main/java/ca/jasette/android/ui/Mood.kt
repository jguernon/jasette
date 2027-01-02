package ca.jasette.android.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import ca.jasette.android.Marques
import ca.jasette.android.Depot
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.launch
import ca.jasette.android.t

// ---- A conversation's "Mood": bubble colors and thread background ----
//
// Like the desktop's moods: same ids, same colors, same
// derivations. Chosen per conversation (⋮ menu > Mood), kept in [Marques.moods]
// and shared by the Jasette server if there is one (`moods` field, §5.5).
// Two background variants: Dark (deep, darkened) and Glass (light, pastel).
// EGA has none: a saved mood is ignored there. In Live and Sirène, whose
// thread has no bubbles, the mood only subtly tints the thread background
// (a very pale gradient of its first two colors, without blobs).

/**
 * A mood: [nomFr]/[nomEn], the gradient of my bubbles ([envoyeA] → [envoyeB])
 * and its text ([texte]), then three bright colors ([t1], [t2], [t3]) from which
 * come the background (gradient and blurred blobs) and the received bubbles' tint.
 */
class Mood(
    val id: String,
    val nomFr: String,
    val nomEn: String,
    val envoyeA: Long,
    val envoyeB: Long,
    val texte: Long,
    val t1: Long,
    val t2: Long,
    val t3: Long,
    val custom: CustomMood? = null,
) {
    val nom: String get() = if (ca.jasette.android.Langue.anglais) nomEn else nomFr

    /** My bubbles: 135° gradient. */
    val envoye: Brush get() = Brush.linearGradient(listOf(couleur(envoyeA), couleur(envoyeB)), Offset.Zero, Offset.Infinite)
    val texteEnvoye: Color get() = couleur(texte)
    /** The time and check marks on my bubble. */
    val heureEnvoyee: Color get() = couleur(texte).copy(alpha = 0.7f)

    /** The received bubble: a light tint of the mood. */
    fun recue(clair: Boolean): Color =
        if (custom != null) couleur(t1) else if (clair) mix(t1, 0xffffffL, 0.86f).copy(alpha = 0.85f) else mix(t1, 0x1c1c1eL, 0.80f)
    /** The text of a received bubble. */
    fun texteRecu(clair: Boolean): Color = if (custom != null) couleur(CustomMood.ink(t1)) else if (clair) P.texteFort else Color.White

    /** The top and bottom of the background gradient. */
    fun haut(clair: Boolean): Color = if (clair) mix(t1, 0xffffffL, 0.80f) else mix(t1, 0x000000L, 0.84f)
    fun bas(clair: Boolean): Color = if (clair) mix(t2, 0xffffffL, 0.84f) else mix(t2, 0x000000L, 0.88f)
}

val MOODS = listOf(
    Mood("rose_bebe", "Rose bébé", "Baby pink", 0xffb8d2, 0xf7a1c6, 0x4a1130, 0xff9ec4, 0xffc4dc, 0xe9a8ff),
    Mood("amour", "Amour", "Love", 0xe11d48, 0xbe123c, 0xffffff, 0xff3b5c, 0xff7a8a, 0xb0174f),
    Mood("bleu_bebe", "Bleu bébé", "Baby blue", 0xaedcff, 0x8ec5ff, 0x0d2a4a, 0x8ecbff, 0xbde3ff, 0xa9b6ff),
    Mood("vert_pomme", "Vert pomme", "Apple green", 0x9be15d, 0x6fd14a, 0x123508, 0x9be15d, 0xc6f27a, 0x4fd18b),
    Mood("lavande", "Lavande", "Lavender", 0x7c5cf0, 0x6544dc, 0xffffff, 0xb69cff, 0xd4c2ff, 0x8fa8ff),
    Mood("peche", "Pêche", "Peach", 0xffbf98, 0xffa07e, 0x4a1d08, 0xffb38a, 0xffd3b0, 0xff9aa2),
    Mood("menthe", "Menthe", "Mint", 0x0c8470, 0x0b7a76, 0xffffff, 0x6ee7c5, 0xa7f3d0, 0x5ccfe6),
    Mood("soleil", "Soleil", "Sunshine", 0xffd84a, 0xffb92e, 0x3d2a00, 0xffd93d, 0xffe98a, 0xffa94d),
    Mood("ocean", "Océan", "Ocean", 0x0a78b8, 0x0b5aa0, 0xffffff, 0x1fb6ff, 0x3ad1c6, 0x2a5bd7),
    Mood("aurore", "Aurore", "Aurora", 0x7c3aed, 0xc0267a, 0xffffff, 0xa78bfa, 0xf472b6, 0x60a5fa),
    Mood("nuit", "Nuit étoilée", "Starry night", 0x3346c8, 0x5233b8, 0xffffff, 0x3949ab, 0x5e35b1, 0x1e88e5),
    Mood("coucher", "Coucher de soleil", "Sunset", 0xcc3f0c, 0xbe2a5a, 0xffffff, 0xff8a3d, 0xff5e7e, 0x8b5cf6),
)

/** The mood for an id; null for « Par défaut », an unknown id, or in EGA. */
fun moodDe(id: String?): Mood? = if (id == null || P.ega) null else MOODS.firstOrNull { it.id == id } ?: CustomMood.parse(id)?.mood()

/** The mood of conversation [conv] (null in EGA or without a mood). */
fun moodDeConv(conv: String): Mood? = moodDe(Marques.mood(conv))

/** The mood of the thread being drawn (null: the theme's colors). */
val LocalMood = staticCompositionLocalOf<Mood?> { null }

/** RGB interpolation, channel by channel: [t] = 0 gives [a], 1 gives [b]. */
fun mix(a: Long, b: Long, t: Float): Color {
    fun canal(x: Long, d: Int) = ((x shr d) and 0xff).toFloat()
    fun m(d: Int) = (canal(a, d) + (canal(b, d) - canal(a, d)) * t) / 255f
    return Color(m(16), m(8), m(0))
}

/**
 * A mood's background: a soft vertical gradient, then three blurred blobs
 * (stacked radial gradients, color → transparent). [clair]: the Glass
 * variant (pastel), otherwise Dark (deep).
 *
 * [gauche]: with two panes (unfolded Fold), the box covers the list and the thread, and
 * the thread starts at [gauche]. The gradient stays in the thread; the blobs, placed
 * relative to the thread, spill under the list. It must be drawn BEFORE the list
 * (underneath): drawn by the thread, after it, it veiled it. Clipped to its box.
 */
fun Modifier.fondMood(m: Mood, clair: Boolean, gauche: Dp = 0.dp): Modifier =
    if (m.custom != null) this else if (P.retro) fondMoodDiscret(m, gauche) else clipToBounds().drawBehind {
    val gx = gauche.toPx().coerceIn(0f, size.width)
    val w = size.width - gx
    drawRect(Brush.verticalGradient(listOf(m.haut(clair), m.bas(clair))), topLeft = Offset(gx, 0f), size = Size(w, size.height))
    val r = w * 0.75f
    for ((c, a, x, y) in listOf(
        // The desktop's opacities (src/mood.rs, PLACES): Dark, then Glass.
        Tache(m.t1, if (clair) 0.62f else 0.55f, 0.15f, 0.20f),
        Tache(m.t2, if (clair) 0.55f else 0.45f, 0.85f, 0.55f),
        Tache(m.t3, if (clair) 0.50f else 0.42f, 0.35f, 0.92f),
    )) {
        val alpha = a
        val centre = Offset(gx + w * x, size.height * y)
        drawCircle(
            Brush.radialGradient(
                0f to couleur(c).copy(alpha = alpha),
                0.55f to couleur(c).copy(alpha = alpha * 0.45f),
                1f to couleur(c).copy(alpha = 0f),
                center = centre, radius = r,
            ),
            radius = r, center = centre,
        )
    }
}

/**
 * Live and Sirène: the thread's white background barely tinted by the mood (dark text always
 * readable), stronger at the top than at the bottom, like Live's thread (#f4f9ff → white).
 * Only in the thread (from [gauche]): the list keeps its background.
 */
private fun Modifier.fondMoodDiscret(m: Mood, gauche: Dp): Modifier = drawBehind {
    val force = if (P.live) 0.76f else 0.82f
    val gx = gauche.toPx().coerceIn(0f, size.width)
    drawRect(
        Brush.verticalGradient(listOf(mix(m.t1, 0xffffffL, force), mix(m.t2, 0xffffffL, force + 0.07f))),
        topLeft = Offset(gx, 0f), size = Size(size.width - gx, size.height),
    )
}

private data class Tache(val c: Long, val a: Float, val x: Float, val y: Float)

/** The suggested quick emojis (« Aucun » comes before, « Autre… » after). */
val EMOJIS_RAPIDES = listOf("👍", "❤️", "😂", "😍", "🥰", "🔥", "🎉", "😘", "🤗", "👋", "🌹", "✨", "🙏", "😎", "💯", "😊")

/**
 * A conversation's "Mood" sheet: live preview, then the grid of
 * moods and the « Emoji rapide » row (none by default). In EGA, which has no
 * mood, it only has the quick emoji (« Emoji rapide » item in the ⋮ menu).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FeuilleMood(conv: String, nom: String, fermer: () -> Unit) {
    val actuel = Marques.mood(conv)
    val scope = rememberCoroutineScope()
    var value by remember(conv) { mutableStateOf(CustomMood.parse(actuel) ?: CustomMood()) }
    var photo by remember(conv) { mutableStateOf<java.io.File?>(null) }
    var busy by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var choix by remember(conv) { mutableStateOf(if (CustomMood.parse(actuel) == null) actuel else "custom") }
    var editing by remember(conv) { mutableStateOf(false) }
    var emoji by remember(conv) { mutableStateOf(Marques.emojiRapide(conv)) }
    var reaction by remember(conv) { mutableStateOf(Marques.reactionParDefaut(conv)) }
    val sms = Depot.estSms(conv)
    val contexte = androidx.compose.ui.platform.LocalContext.current
    val prefsSms = remember(sms, contexte) { if (sms) contexte.preferencesReactionsSms() else null }
    var autoSms by remember(conv, prefsSms) { mutableStateOf(prefsSms?.getBoolean("auto", false) == true) }
    var autreReaction by remember(conv) { mutableStateOf(false) }
    var autre by remember { mutableStateOf(false) }
    val ega = P.ega
    val etat = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    fun enregistrerEmojis() {
        Marques.choisirEmojiRapide(conv, emoji)
        Marques.choisirReaction(conv, reaction)
        if (!autoSms) prefsSms?.edit()?.remove("auto")?.apply()
    }
    fun appliquer(id: String?) {
        if (busy) return
        if (!ega && id == "custom") {
            val local = photo
            val target = value.id
            if (local != null && Depot.avecServeur) {
                busy = true
                failed = false
                scope.launch {
                    val remote = withContext(Dispatchers.IO) { runCatching { Depot.televerserPhotoPerso(local) }.getOrNull() }
                    busy = false
                    if (remote == null) { failed = true; return@launch }
                    Marques.choisirMood(conv, target, remote)
                    enregistrerEmojis()
                    fermer()
                }
                return
            }
            Marques.choisirMood(conv, target, local?.path)
        } else if (!ega) Marques.choisirMood(conv, id)
        enregistrerEmojis()
        fermer()
    }
    if (autreReaction) GrilleEmojis(fermer = { autreReaction = false }) { e ->
        reaction = e
        autreReaction = false
    }
    if (autre) GrilleEmojis(fermer = { autre = false }) { e ->
        emoji = e
        autre = false
    }
    if (editing && !ega) {
        // A separate dialog keeps Android's Back gesture and the header available at any scroll position.
        androidx.compose.ui.window.Dialog(
            onDismissRequest = { if (!busy) editing = false },
            properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Column(
                Modifier.widthIn(max = 600.dp).fillMaxWidth().padding(8.dp)
                    .clip(forme(24.dp)).background(P.menu).padding(horizontal = 14.dp, vertical = 10.dp)
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.material3.TextButton(enabled = !busy, onClick = { editing = false }) {
                        Text(t("Retour"), color = P.texteFort)
                    }
                    Text(moodText("Sur mesure", "Custom"), Modifier.weight(1f), color = P.texteFort, textAlign = TextAlign.Center,
                        fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Box(Modifier.boutonEnvoi().clickable(enabled = !busy) { appliquer("custom") }
                        .padding(horizontal = 12.dp, vertical = 9.dp)) {
                        Text(t("Appliquer"), color = P.surAccent, fontSize = 14.sp)
                    }
                }
                Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Apercu(value.mood(), emoji, photo, compact = true)
                    if (failed) Text(moodText("Lecture ou envoi impossible. Réessaie.", "Could not read or upload image. Try again."), color=P.texteFort)
                    if (busy) androidx.compose.material3.LinearProgressIndicator(Modifier.fillMaxWidth())
                    else CustomMoodControls(value, { value = it }, scope, { photo = it }, { busy = it }, { failed = it })
                }
            }
        }
        return
    }
    ModalBottomSheet(onDismissRequest = fermer, sheetState = etat, containerColor = P.menu) {
        Column(
            Modifier.fillMaxWidth().navigationBarsPadding()
                .padding(horizontal = 18.dp).padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(if (ega) t("Emoji rapide") else t("Ambiance"), color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 22.sp)
                    if (nom.isNotEmpty()) {
                        Text(nom, color = P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                Box(
                    Modifier.boutonEnvoi().clickable { appliquer(choix) }
                        .padding(horizontal = 18.dp, vertical = 9.dp),
                ) { Text(t("Appliquer"), color = P.surAccent, fontWeight = FontWeight.SemiBold, fontSize = 14.sp) }
            }
            Column(
                Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                val custom = value.mood()
                Apercu(if (choix == "custom") custom else moodDe(choix), emoji, if (choix == "custom") photo else null)
                val cases: List<Mood?> = if (ega) emptyList() else listOf(null, custom) + MOODS
                for (rangee in cases.chunked(3)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        for (m in rangee) {
                            val tile = if (m?.custom != null) "custom" else m?.id
                            CarteMood(m, choisi = tile == choix, Modifier.weight(1f), preview = photo) {
                                // Tapping the already chosen card: apply and close.
                                if (tile == "custom") {
                                    choix = tile
                                    editing = true
                                } else if (tile == choix) appliquer(choix) else choix = tile
                            }
                        }
                        repeat(3 - rangee.size) { Spacer(Modifier.weight(1f)) }
                    }
                }
                RangeeEmojiRapide(emoji, choisir = { emoji = it }, autre = { autre = true })
                if (Marques.reactionPossible(conv) && (!sms || ca.jasette.android.ReactionsSms.destinataire(Depot.conv(conv)) != null)) {
                    RangeeEmojiRapide(reaction, choisir = { reaction = it }, autre = { autreReaction = true },
                        reaction = true, limites = ca.jasette.android.Service.de(conv).emojisReaction)
                    if (sms) {
                        Text(t("Chaque ajout ou retrait envoie un SMS qui cite le message. Des frais peuvent s’appliquer."),
                            color = P.texte, fontSize = 13.sp)
                        if (prefsSms?.getBoolean("auto", false) == true) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                androidx.compose.material3.Checkbox(!autoSms, onCheckedChange = { autoSms = !it })
                                Text(t("Redemander confirmation pour chaque réaction SMS sur ce téléphone"), color = P.texte)
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The « Emoji rapide » row: None, the common emojis (and the one chosen elsewhere), Other…. */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
internal fun RangeeEmojiRapide(
    emoji: String?, choisir: (String?) -> Unit, autre: () -> Unit,
    reaction: Boolean = false, limites: List<String>? = null,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(if (reaction) t("Réaction par défaut") else t("Emoji rapide"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
        Text(
            if (reaction) t("Touche deux fois un message pour ajouter ou retirer cette réaction.")
            else t("Un bouton à droite de la zone d'écriture l'envoie d'un appui quand le champ est vide."),
            color = P.textePale, fontSize = 13.sp,
        )
        @Composable
        fun Pastille(choisi: Boolean, toucher: () -> Unit, contenu: @Composable () -> Unit) {
            val bord by animateColorAsState(
                if (choisi) P.accent else Color.Transparent, if (P.sec) snap() else spring(), label = "bord-emoji",
            )
            Box(
                Modifier.height(44.dp).widthIn(min = 44.dp).clip(formeRonde)
                    .let { if (choisi) it.background(P.surface) else it }
                    .border(2.dp, bord, formeRonde)
                    .clickable(onClick = toucher).padding(horizontal = 6.dp),
                contentAlignment = Alignment.Center,
            ) { contenu() }
        }
        val liste = limites ?: if (emoji != null && emoji !in EMOJIS_RAPIDES) EMOJIS_RAPIDES + emoji else EMOJIS_RAPIDES
        androidx.compose.foundation.layout.FlowRow(
            horizontalArrangement = Arrangement.spacedBy(4.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Pastille(emoji == null, { choisir(null) }) {
                Text(t("Aucun"), color = P.texteFort, fontSize = 14.sp, modifier = Modifier.padding(horizontal = 8.dp))
            }
            for (e in liste) Pastille(emoji == e, { choisir(e) }) { EmojiCentre(e, 24f) }
            if (limites == null) Pastille(false, autre) {
                Text(t("Autre…"), color = P.texteFort, fontSize = 14.sp, modifier = Modifier.padding(horizontal = 8.dp))
            }
        }
    }
}

/** The input in miniature: the quick emoji button on the right (empty field), otherwise the send button. */
@Composable
private fun MiniSaisie(emoji: String?) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(36.dp).boutonTheme(18.dp), contentAlignment = Alignment.Center) {
            Icon(Icons.Filled.Add, null, tint = P.texteFort, modifier = Modifier.size(18.dp))
        }
        Spacer(Modifier.width(6.dp))
        Box(
            Modifier.weight(1f).height(36.dp).carte(18.dp).padding(horizontal = 12.dp),
            contentAlignment = Alignment.CenterStart,
        ) { Text("Message", color = P.textePale, fontSize = 14.sp) }
        Spacer(Modifier.width(6.dp))
        if (emoji != null) {
            Box(Modifier.size(36.dp).let { if (P.retro) it.boutonTheme(18.dp) else it.carte(18.dp, bord = P.accent) }, contentAlignment = Alignment.Center) {
                EmojiCentre(emoji, 19f)
            }
        } else {
            Box(Modifier.size(36.dp).boutonEnvoi(), contentAlignment = Alignment.Center) {
                Icon(Icons.AutoMirrored.Filled.Send, null, tint = P.surAccent, modifier = Modifier.size(17.dp))
            }
        }
    }
}

/** The live preview: the mood's (or theme's) background, three sample bubbles and the input. */
@Composable
private fun Apercu(m: Mood?, emoji: String?, preview: java.io.File?, compact: Boolean = false) {
    val clair = P.clair
    val forme = forme(22.dp)
    if (P.ega) {
        Box(Modifier.fillMaxWidth().border(1.dp, P.traitFin, forme).padding(12.dp)) { MiniSaisie(emoji) }
        return
    }
    Box(
        Modifier.fillMaxWidth().height(if (compact) 148.dp else 246.dp).clip(forme)
            .let { if (m != null) it.fondMood(m, clair) else it.background(if (clair && !P.retro) P.fond else P.fil) }
            .let {
                when {
                    P.sirene -> it.relief(enfonce = true)
                    P.live -> it.border(1.dp, P.bordCarte, forme)
                    else -> it.border(1.dp, if (clair) Color.White.copy(alpha = 0.7f) else P.traitFin, forme)
                }
            }

    ) {
        MoodWallpaper(m?.custom, Modifier.matchParentSize(), preview)
        if (compact) {
            Column(Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                BulleExemple(moodText("Salut !","Hi!"), false, m, 15.sp)
                BulleExemple(moodText("Ça va ?","How are you?"), true, m, 15.sp)
            }
            return@Box
        }
        if (P.retro) {
            // No bubbles, like the Live and Sirène thread.
            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                LigneExemple("Camille", moi = false, t("Tu viens au chalet vendredi ?"), 15.sp, "19:24")
                LigneExemple(null, moi = true, t("Oui ! J'apporte les guimauves 🔥"), 15.sp, "19:25")
                LigneExemple("Camille", moi = false, t("Parfait, on t'attend !"), 15.sp, "19:26")
                Spacer(Modifier.weight(1f))
                MiniSaisie(emoji)
            }
            return@Box
        }
        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            BulleExemple(t("Tu viens au chalet vendredi ?"), moi = false, m, 15.sp)
            BulleExemple(t("Oui ! J'apporte les guimauves 🔥"), moi = true, m, 15.sp)
            BulleExemple(t("Parfait, on t'attend !"), moi = false, m, 15.sp)
            Spacer(Modifier.height(4.dp))
            MiniSaisie(emoji)
        }
    }
}

@Composable
private fun BulleExemple(texte: String, moi: Boolean, m: Mood?, taille: androidx.compose.ui.unit.TextUnit, petite: Boolean = false) {
    val clair = P.clair
    if (P.retro && petite) {
        LigneMiniature(moi)
        return
    }
    val r = if (petite) 7.dp else 18.dp
    val pointe = if (petite) 2.dp else 4.dp
    val forme = if (moi) formeBulle(r, r, pointe, r) else formeBulle(r, r, r, pointe)
    Row(Modifier.fillMaxWidth(), horizontalArrangement = if (moi) Arrangement.End else Arrangement.Start) {
        Box(
            Modifier.widthIn(max = if (petite) 60.dp else 240.dp).clip(forme)
                .let {
                    when {
                        moi && m != null -> it.background(m.envoye)
                        moi -> it.background(P.degrade)
                        m != null -> it.background(m.recue(clair))
                        else -> it.background(P.surface)
                    }
                }
                .let { if (!moi && clair && P.bordBulle.alpha > 0f) it.border(1.dp, P.bordBulle, forme) else it }
                .padding(horizontal = if (petite) 0.dp else 12.dp, vertical = if (petite) 0.dp else 7.dp)
                .let { if (petite) it.width(if (moi) 34.dp else 42.dp).height(11.dp) else it },
        ) {
            if (!petite) {
                Text(
                    texte, fontSize = taille,
                    color = when {
                        moi && m != null -> m.texteEnvoye
                        moi -> P.surAccent
                        m != null -> m.texteRecu(clair)
                        else -> P.texteFort
                    },
                )
            }
        }
    }
}

/** A grid card: the background in miniature, a received and a sent bubble, the name below. */
@Composable
internal fun CarteMood(m: Mood?, choisi: Boolean, modifier: Modifier, preview: java.io.File? = null, toucher: () -> Unit) {
    val clair = P.clair
    val forme = forme(18.dp)
    val bord by animateColorAsState(
        if (choisi) P.accent else Color.Transparent, if (P.sec) snap() else spring(), label = "bord-mood",
    )
    Column(modifier.clip(forme(20.dp)).clickable(onClick = toucher).padding(4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(
            Modifier.fillMaxWidth().aspectRatio(0.82f).border(2.5.dp, bord, forme).padding(4.dp).clip(forme(14.dp))
                .let { if (m != null) it.fondMood(m, clair) else it.background(if (clair && !P.retro) P.fond else P.fil) }
                .let { if (m == null || P.retro) it.border(1.dp, P.traitFin, forme(14.dp)) else it },
        ) {
            MoodWallpaper(m?.custom, Modifier.matchParentSize(), preview)
            Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = 8.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                BulleExemple("", moi = false, m, 1.sp, petite = true)
                BulleExemple("", moi = true, m, 1.sp, petite = true)
            }
            if (m?.custom != null) {
                Box(Modifier.align(Alignment.Center).size(38.dp).clip(CircleShape)
                    .background(P.accentPlein).border(2.dp, P.menu, CircleShape),
                    contentAlignment = Alignment.Center) {
                    Icon(Icons.Filled.Edit, null, tint = P.surAccent, modifier = Modifier.size(21.dp))
                }
            }
            if (choisi) {
                Box(
                    Modifier.align(Alignment.TopEnd).padding(8.dp).size(20.dp).clip(CircleShape).background(P.accent),
                    contentAlignment = Alignment.Center,
                ) { Icon(Icons.Filled.Check, null, tint = Color.White, modifier = Modifier.size(13.dp)) }
            }
        }
        Text(
            m?.nom ?: t("Par défaut"), color = if (choisi) P.texteFort else P.texte, fontSize = 12.5.sp,
            fontWeight = if (choisi) FontWeight.SemiBold else FontWeight.Normal,
            maxLines = 1, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center,
            modifier = Modifier.padding(top = 6.dp, bottom = 2.dp),
        )
    }
}
