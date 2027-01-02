package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import ca.jasette.android.t
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.R
import ca.jasette.android.Service
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * The service icon: the same PNGs as desktop (assets/services) for
 * Google, Messenger and Instagram; our own vector drawings for
 * WhatsApp, Signal and X (res/drawable/service_*.xml).
 */
private fun iconeSms() = if (iconeAppBlanche) R.drawable.service_sms_blanc else R.drawable.service_sms

// The original 512 px launcher artwork has 40 transparent pixels on every side.
internal const val ZOOM_SMS = 512f / 432f
internal fun logoSms(icone: Int) = icone == R.drawable.service_sms || icone == R.drawable.service_sms_blanc
internal fun Modifier.remplirLogo(icone: Int) = if (logoSms(icone)) scale(ZOOM_SMS) else this

fun iconeService(s: Service) = when (s) {
    Service.GOOGLE -> if (s.smsLocal) iconeSms() else R.drawable.service_google
    Service.MESSENGER -> R.drawable.service_messenger
    Service.INSTAGRAM -> R.drawable.service_instagram
    Service.THREADS -> R.drawable.service_threads
    Service.SNAPCHAT -> R.drawable.service_snapchat
    Service.CLAUDE -> R.drawable.service_claude
    Service.WHATSAPP -> R.drawable.service_whatsapp
    Service.SIGNAL -> R.drawable.service_signal
    Service.X -> R.drawable.service_x
    Service.TELEGRAM -> R.drawable.service_telegram
    Service.BLUESKY -> R.drawable.service_bluesky
    Service.DISCORD -> R.drawable.service_discord
    Service.REDDIT -> R.drawable.service_reddit
    Service.TIKTOK -> R.drawable.service_tiktok
    Service.LINKEDIN -> R.drawable.service_linkedin
    Service.IMESSAGE -> R.drawable.service_imessage
    Service.SLACK -> R.drawable.service_slack
    Service.GROUPME -> R.drawable.service_groupme
    Service.IRC -> R.drawable.service_irc
    Service.MATRIX -> R.drawable.service_matrix
    Service.MASTODON -> R.drawable.service_mastodon
    Service.XMPP -> R.drawable.service_xmpp
    Service.ZULIP -> R.drawable.service_zulip
}

/** The shape of service logos: a rounded square (30% of the size, like the desktop's `logo()`). */
fun formeLogo(taille: Dp) = forme(taille * 0.3f)

/**
 * The assistants. They all write through the Claude bridge (`y:`), each in
 * its own conversation (`y:claude`, `y:grok`, `y:chatgpt`, `y:gemini`), which
 * wears its mark. The shared tile always represents AI.
 */
enum class Ia(val cle: String, val nom: String, val prefixe: String, val console: String) {
    CLAUDE("claude", "Claude", "sk-ant-", "console.anthropic.com"),
    GROK("grok", "Grok", "xai-", "console.x.ai"),
    CHATGPT("chatgpt", "ChatGPT", "sk-", "platform.openai.com"),
    GEMINI("gemini", "Gemini", "AIza", "aistudio.google.com");

    /** Its mark (Claude: its service logo). */
    val icone: Int get() = when (this) {
        CLAUDE -> iconeService(Service.CLAUDE)
        GROK -> R.drawable.service_grok
        CHATGPT -> R.drawable.service_chatgpt
        GEMINI -> R.drawable.service_gemini
    }

    /** Does this key look like one of this assistant's? */
    fun accepte(k: String) = dePrefixe(k) == this

    companion object {
        fun deConv(id: String): Ia? {
            if (!id.startsWith("y:")) return null
            return deCle(id.removePrefix("y:"))
        }
        fun deCle(s: String?) = entries.firstOrNull { it.cle == s }
        fun dePrefixe(k: String?): Ia? = when {
            k == null -> null
            k.startsWith("sk-ant-") -> CLAUDE
            k.startsWith("xai-") -> GROK
            k.startsWith("AIza") -> GEMINI
            k.startsWith("sk-") -> CHATGPT
            else -> null
        }
    }
}

/** Another assistant than Claude, on its own conversation. */
fun iaAutre(id: String) = Ia.deConv(id)?.takeIf { it != Ia.CLAUDE }

/** The thread name and avatar stay independent of the reported provider. */
fun sourceIa(id: String): Ia? {
    if (!id.startsWith("y:")) return null
    val source = Depot.conv(id)?.sourceIa.orEmpty()
    return if (source.isEmpty()) Ia.deConv(id) else Ia.deCle(source)
}

fun iconeConv(id: String, s: Service) =
    if (ca.jasette.android.SmsJson.threadDe(id) != null) iconeSms()
    else if (s == Service.CLAUDE) Assistant.profil(id)?.logo ?: sourceIa(id)?.icone ?: R.drawable.service_ia else iconeService(s)

fun nomServiceConv(id: String, s: Service) =
    if (ca.jasette.android.SmsJson.threadDe(id) != null) t("SMS du téléphone")
    else if (s == Service.CLAUDE) sourceIa(id)?.nom ?: t("IA") else Ouverts.nomFil(id, s.court)

fun nomTuile(s: Service) = if (s == Service.CLAUDE) t("IA") else s.court
fun nomCompte(s: Service) = if (s == Service.CLAUDE) t("IA") else s.titre

fun compteVisible(s: Service, nom: String?) =
    nom?.takeIf { it.isNotEmpty() && !(s == Service.CLAUDE && it == s.titre) }

fun couleurEtat(e: Etat) = when (e) {
    Etat.PRET -> P.succes
    Etat.TELEPHONE_HORS_LIGNE, Etat.NON_ASSOCIE, Etat.ARRETE -> P.danger
    else -> P.averti
}

/** A "#rrggbb" color from the bridges. */
fun couleurHex(s: String): Color? {
    val h = s.removePrefix("#")
    if (h.length != 6) return null
    return h.toLongOrNull(16)?.let { Color(0xFF000000 or it) }
}

/** A name's initials (like the desktop's `avatar()`); null for a number. */
private fun initiales(nom: String): String? {
    val l = nom.split(Regex("\\s+")).mapNotNull { m -> m.firstOrNull { it.isLetterOrDigit() } }.take(2)
        .joinToString("").uppercase()
    return if (l.isEmpty() || l.all { it.isDigit() }) null else l
}

/**
 * A conversation's avatar, with the small badge of its service. The photo
 * of a phone contact comes before the service's when the setting is
 * on (see [ca.jasette.android.Contacts.photoPour]); the large photo for big avatars.
 * Without a service photo, the one kept by [ca.jasette.android.CacheMarques] (marked conversation).
 * [grise]: the conversation isn't loaded (service absent); the service logo stays in color.
 * [groupeAuto]: an automatic sender (RegroupementAuto.groupe) shows its
 * group's icon instead of its photo; the service logo and the "online" dot remain.
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
fun Avatar(
    conv: Conv, taille: Dp, badge: Boolean = true, grise: Boolean = false, presence: Boolean = false, fondPoint: Color = P.fond,
    propre: Boolean = false, groupeAuto: ca.jasette.android.GroupeAuto? = null,
    /** The "active story" ring (§5.15) around a contact's avatar. */
    story: Boolean = false,
    /** Tapping the ring opens the story (otherwise the ring only shows). */
    ouvrirStory: Boolean = false,
    /** The row's long press, kept on the avatar when it opens the story. */
    appuiLong: (() -> Unit)? = null,
    /** The person's conversations where to look for the story (card); null: those of [conv]. */
    storyIds: List<String>? = null,
    /** Stacked row (Empiler.kt): how many fake cards behind the service badge (4 at most). */
    pile: Int = 0,
) {
    // The story to ring: never for an automatic group's icon nor for a group.
    val laStory = when {
        !story || groupeAuto != null || conv.group -> null
        storyIds != null -> ca.jasette.android.Stories.premiere(storyIds)
        else -> ca.jasette.android.Stories.pour(conv, propre)
    }
    val ctx = androidx.compose.ui.platform.LocalContext.current
    // With a ring: the photo shrinks inside (ring, then a small gap), the outer size doesn't change.
    val anneau = (taille * 0.05f).coerceIn(1.5.dp, 3.5.dp)
    val espace = (taille * 0.04f).coerceIn(1.5.dp, 3.dp)
    val dedans = if (laStory != null) taille - (anneau + espace) * 2 else taille
    // The photo of its person's main conversation (card), otherwise its own; [propre]: its own only.
    // A group without its own image: the mosaic of its members (`avatars_groupe`), before
    // the photo kept for a marked conversation (an earlier version put a member there).
    fun mosaiqueDe(c: Conv) = if (c.group) Depot.mosaiques[c.id]?.takeIf { it.isNotEmpty() } else null
    fun photoDe(c: Conv) = ca.jasette.android.Contacts.photoPour(c, grande = taille >= 48.dp) ?: Depot.avatarDe(c)
        ?: (if (mosaiqueDe(c) == null) ca.jasette.android.CacheMarques.avatar(c.id) else null)
    val principale = if (propre) null else ca.jasette.android.principaleDe(conv)
    // The photo chosen by hand (the card's pencil) comes first.
    val photo = (if (propre) null else ca.jasette.android.photoPerso(conv)) ?: principale?.let { photoDe(it) } ?: photoDe(conv)
    val mosaique = if (photo == null) mosaiqueDe(conv) else null
    Box(
        Modifier.size(taille).let { m ->
            // No ripple: it would be square (the badge and the dot overflow the circle).
            if (laStory == null || !ouvrirStory) m else m.combinedClickable(
                interactionSource = null,
                indication = null,
                onClick = { ca.jasette.android.Stories.ouvrir(ctx, laStory) },
                onLongClick = appuiLong,
                onClickLabel = t("Voir la story"),
            )
        },
    ) {
        if (laStory != null) CercleStory(laStory.service == "instagram", taille, anneau)
        // Round, square (EGA), shiny green frame (Live) or sunken square (Sirène).
        val rond = Modifier.cadreAvatar(dedans)
        val assistant = Assistant.profil(conv.id)
        if (groupeAuto != null) {
            AvatarGroupe(groupeAuto, taille)
        } else if (mosaique != null) {
            Mosaique(mosaique, taille, grise)
        } else if (photo != null) Box(Modifier.align(Alignment.Center)) {
            ImageFichier(
                photo, rond.background(P.surface).then(if (grise) Modifier.alpha(0.7f) else Modifier), cote = 256,
                filtre = if (grise) filtreGris else null,
                pixels = if (P.retro) PIXELS_RETRO else 0,
            )
        } else if (assistant != null) {
            Image(painterResource(assistant.visage), null,
                rond.align(Alignment.Center).background(assistant.fond),
                colorFilter = if (grise) filtreGris else null)
        } else if (iaAutre(conv.id) != null) {
            Image(
                painterResource(iaAutre(conv.id)!!.icone), null,
                rond.align(Alignment.Center),
                contentScale = androidx.compose.ui.layout.ContentScale.Fit,
            )
        } else {
            val base = if (grise) GRIS_ABSENT else couleurHex(conv.color) ?: P.avatarDefaut
            Box(rond.align(Alignment.Center).background(fondAvatar(base)), contentAlignment = Alignment.Center) {
                val i = if (conv.group) null else initiales(if (propre) conv.name else ca.jasette.android.nomAffiche(conv))
                if (i != null) {
                    Text(i, color = Color.White, fontSize = (dedans.value * 0.38f).sp, fontWeight = FontWeight.SemiBold)
                } else {
                    Icon(Icons.Filled.Person, null, tint = Color.White, modifier = Modifier.size(dedans * 0.5f))
                }
            }
        }
        // The green "online" dot (PROTOCOLE.md §5.10), opposite the service badge.
        if (presence && Depot.presenceDe(conv)?.online == true) {
            PointPresence(taille, fondPoint, Modifier.align(Alignment.BottomStart))
        }
        if (badge) {
            val b = taille * 0.36f
            // The fake stack: plain cards behind the badge towards the left,
            // their ring dark and their face light, the oldest drawn first.
            val decalage = (b * 0.22f).value.let { kotlin.math.round(it) }.dp
            for (i in pile downTo 1) {
                Box(
                    Modifier.align(Alignment.BottomEnd).offset(x = -decalage * i).size(b)
                        .clip(formeLogo(b))
                        .background(if (P.clair) Color(0xFFD1D1D6) else Color(0xFF8E8E93))
                        .border(2.dp, P.fond, formeLogo(b)),
                )
            }
            BadgeAvatar(iconeConv(conv.id, conv.service), b, Modifier.align(Alignment.BottomEnd))
        }
    }
}

/** Only overlays on an avatar get the service rim. Crop the artwork inside it. */
@Composable
internal fun BadgeAvatar(marque: Int, taille: Dp, modifier: Modifier) {
    val cadre = modifier.size(taille)
    val forme = formeLogo(taille)
    Image(painterResource(marque), null,
        if (marque == R.drawable.service_grok) cadre.clip(forme).background(Color.Black)
        else cadre.border(2.dp, P.fond, forme).padding(1.dp).clip(forme).remplirLogo(marque),
    )
}

/** The "story" ring's shape: that of the theme's avatar frame (round, EGA square, Live, Sirène). */
fun formeCercleStory(taille: Dp): androidx.compose.ui.graphics.Shape = when {
    P.live -> androidx.compose.foundation.shape.RoundedCornerShape(taille * 0.16f)
    P.sirene -> androidx.compose.ui.graphics.RectangleShape
    else -> formeRonde
}

/** The Instagram gradient (yellow, orange, pink, purple, blue), from the bottom-left corner to the top-right corner. */
private val DEGRADE_INSTAGRAM = listOf(Color(0xfffeda75), Color(0xfffa7e1e), Color(0xffd62976), Color(0xff962fbf), Color(0xff4f5bd5))
/** Facebook's blue gradient. */
private val DEGRADE_FACEBOOK = listOf(Color(0xff1877f2), Color(0xff00c6ff))

/**
 * The "active story" ring (§5.15), of thickness [anneau], all around
 * [taille]. Instagram gradient or Facebook blue; EGA: solid (bright magenta
 * or EGA light blue); Live and Sirène: solid, simple.
 */
@Composable
fun CercleStory(instagram: Boolean, taille: Dp, anneau: Dp) {
    val brosse: androidx.compose.ui.graphics.Brush = when {
        P.ega -> SolidColor(if (instagram) Color(0xffff55ff) else Color(0xff5555ff))
        P.retro -> SolidColor(if (instagram) Color(0xffd62976) else Color(0xff1877f2))
        else -> androidx.compose.ui.graphics.Brush.linearGradient(
            if (instagram) DEGRADE_INSTAGRAM else DEGRADE_FACEBOOK,
            start = androidx.compose.ui.geometry.Offset(0f, Float.POSITIVE_INFINITY),
            end = androidx.compose.ui.geometry.Offset(Float.POSITIVE_INFINITY, 0f),
        )
    }
    Box(Modifier.size(taille).border(anneau, brosse, formeCercleStory(taille)))
}

/**
 * The mosaic of a group without an image (`avatars_groupe`, §5.13), as on desktop:
 * two photos diagonally, three in a triangle, four in a grid ([placesMosaique]).
 * Each member has its small avatar in the theme's frame (round, EGA square,
 * Live or Sirène frame); without a photo, their initials on their color.
 */
@Composable
fun Mosaique(membres: List<ca.jasette.android.MembreMosaique>, taille: Dp, grise: Boolean = false) {
    val p = placesMosaique(membres.size)
    val d = taille * p.cote
    Box(Modifier.size(taille)) {
        for ((m, place) in membres.zip(p.places)) {
            Box(Modifier.offset(x = taille * place.first, y = taille * place.second)) {
                MembreAvatar(m, d, grise)
            }
        }
    }
}

@Composable
private fun MembreAvatar(m: ca.jasette.android.MembreMosaique, taille: Dp, grise: Boolean) {
    // A border in the background color separates overlapping members (round themes).
    val cadre = Modifier.cadreAvatar(taille).let {
        if (P.ega || P.retro) it else it.border(maxOf(1.dp, taille * 0.04f), P.fond, formeRonde)
    }
    if (m.photo != null) {
        ImageFichier(
            m.photo, cadre.background(P.surface).then(if (grise) Modifier.alpha(0.7f) else Modifier), cote = 128,
            filtre = if (grise) filtreGris else null,
            pixels = if (P.retro) PIXELS_RETRO else 0,
        )
        return
    }
    val base = if (grise) GRIS_ABSENT else couleurHex(m.couleur) ?: P.avatarDefaut
    Box(cadre.background(fondAvatar(base)), contentAlignment = Alignment.Center) {
        val i = initialesMembre(m.nom)
        if (i != null) {
            Text(i, color = Color.White, fontSize = (taille.value * 0.38f).sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
        } else {
            Icon(Icons.Filled.Person, null, tint = Color.White, modifier = Modifier.size(taille * 0.5f))
        }
    }
}

/**
 * The small photo of a message's author in a group or space
 * (`sender_avatar`, §5.13); without a photo, the initial of [nom].
 */
@Composable
fun AvatarAuteur(nom: String, photo: String?, taille: Dp) {
    val cadre = Modifier.cadreAvatar(taille)
    if (photo != null) {
        ImageFichier(photo, cadre.background(P.surface), cote = 128, pixels = if (P.retro) PIXELS_RETRO else 0)
        return
    }
    Box(cadre.background(fondAvatar(P.avatarDefaut)), contentAlignment = Alignment.Center) {
        val i = nom.firstOrNull { it.isLetterOrDigit() }?.uppercase()
        if (i != null) {
            Text(i, color = Color.White, fontSize = (taille.value * 0.42f).sp, fontWeight = FontWeight.SemiBold)
        } else {
            Icon(Icons.Filled.Person, null, tint = Color.White, modifier = Modifier.size(taille * 0.6f))
        }
    }
}

/**
 * The green dot of an online contact, circled in the background color [fond].
 * Square in themes with pixelated or square avatars (EGA, Live, Sirène).
 */
@Composable
fun PointPresence(taille: Dp, fond: Color, modifier: Modifier = Modifier) {
    val d = (taille * 0.26f).coerceIn(10.dp, 16.dp)
    val carre = P.ega || P.retro
    val forme = if (carre) androidx.compose.ui.graphics.RectangleShape else CircleShape
    val vert = when {
        P.ega -> Color(0xff55ff55)
        P.retro -> Color(0xff2fb52a)
        else -> Color(0xff31c45a)
    }
    Box(modifier.size(d).clip(forme).background(fond).padding(2.dp).clip(forme).background(vert))
}

/** The background of a photo-less avatar of an absent conversation (a neutral gray; EGA: dark gray). */
private val GRIS_ABSENT = Color(0xff6e6e73)

private val heureFmt = DateTimeFormatter.ofPattern("HH:mm")
private val jourFmtFr = DateTimeFormatter.ofPattern("d MMM", Locale.CANADA_FRENCH)
private val jourLongFmtFr = DateTimeFormatter.ofPattern("EEEE d MMMM", Locale.CANADA_FRENCH)
private val jourFmtEn = DateTimeFormatter.ofPattern("MMM d", Locale.ENGLISH)
private val jourLongFmtEn = DateTimeFormatter.ofPattern("EEEE, MMMM d", Locale.ENGLISH)
// A year other than the current one: the date also carries the year.
private val jourAnFmtFr = DateTimeFormatter.ofPattern("d MMM yyyy", Locale.CANADA_FRENCH)
private val jourLongAnFmtFr = DateTimeFormatter.ofPattern("EEEE d MMMM yyyy", Locale.CANADA_FRENCH)
private val jourAnFmtEn = DateTimeFormatter.ofPattern("MMM d, yyyy", Locale.ENGLISH)
private val jourLongAnFmtEn = DateTimeFormatter.ofPattern("EEEE, MMMM d, yyyy", Locale.ENGLISH)
private fun jourFmt(d: LocalDate) = when {
    d.year != LocalDate.now().year -> if (ca.jasette.android.Langue.anglais) jourAnFmtEn else jourAnFmtFr
    else -> if (ca.jasette.android.Langue.anglais) jourFmtEn else jourFmtFr
}
private fun jourLongFmt(d: LocalDate) = when {
    d.year != LocalDate.now().year -> if (ca.jasette.android.Langue.anglais) jourLongAnFmtEn else jourLongAnFmtFr
    else -> if (ca.jasette.android.Langue.anglais) jourLongFmtEn else jourLongFmtFr
}

/** The time in the list: the time today, otherwise the date. */
fun heureListe(ms: Long): String {
    if (ms <= 0) return ""
    val t = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault())
    return if (t.toLocalDate() == LocalDate.now()) t.format(heureFmt) else t.format(jourFmt(t.toLocalDate()))
}

fun heure(ms: Long): String = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault()).format(heureFmt)

fun jour(ms: Long): String {
    val d = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault()).toLocalDate()
    val auj = LocalDate.now()
    return when (d) {
        auj -> t("Aujourd'hui")
        auj.minusDays(1) -> t("Hier")
        else -> d.format(jourLongFmt(d)).replaceFirstChar { it.uppercase() }
    }
}

fun jourDe(ms: Long): LocalDate = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault()).toLocalDate()

/** Icons missing from material-icons-core, traced from Material Symbols. */
object Icones {
    private fun icone(nom: String, chemin: String): ImageVector =
        ImageVector.Builder(nom, 24.dp, 24.dp, 24f, 24f)
            .addPath(addPathNodes(chemin), fill = SolidColor(Color.Black)).build()

    val flag by lazy {
        icone("flag", "M4,3H14L15,5H21V16H13L12,14H6V22H4Z")
    }
    val inbox by lazy {
        icone("inbox", "M19,3H4.99c-1.11,0 -1.98,0.89 -1.98,2L3,19c0,1.1 0.88,2 1.99,2H19c1.1,0 2,-0.9 2,-2V5C21,3.89 20.1,3 19,3zM19,15h-4c0,1.66 -1.35,3 -3,3s-3,-1.34 -3,-3H4.99V5H19V15z")
    }
    val archive by lazy {
        icone("archive", "M20.54,5.23l-1.39,-1.68C18.88,3.21 18.47,3 18,3H6c-0.47,0 -0.88,0.21 -1.16,0.55L3.46,5.23C3.17,5.57 3,6.02 3,6.5V19c0,1.1 0.9,2 2,2h14c1.1,0 2,-0.9 2,-2V6.5c0,-0.48 -0.17,-0.93 -0.46,-1.27zM12,17.5L6.5,12H10v-2h4v2h3.5L12,17.5zM5.12,5l0.81,-1h12l0.94,1H5.12z")
    }
    val desarchiver by lazy {
        icone("unarchive", "M20.55,5.22l-1.39,-1.68C18.88,3.21 18.47,3 18,3H6c-0.47,0 -0.88,0.21 -1.15,0.55L3.46,5.22C3.17,5.57 3,6.01 3,6.5V19c0,1.1 0.89,2 2,2h14c1.1,0 2,-0.9 2,-2V6.5c0,-0.49 -0.17,-0.93 -0.45,-1.28zM12,9.5l5.5,5.5H14v2h-4v-2H6.5L12,9.5zM5.12,5l0.82,-1h12l0.93,1H5.12z")
    }
    val epingle by lazy {
        icone("pin", "M16,9V4l1,0c0.55,0 1,-0.45 1,-1v0c0,-0.55 -0.45,-1 -1,-1H7C6.45,2 6,2.45 6,3v0c0,0.55 0.45,1 1,1l1,0v5c0,1.66 -1.34,3 -3,3v2h5.97v7l1,1l1,-1v-7H19v-2C17.34,12 16,10.66 16,9z")
    }
    /** Mute (Material "notifications_off"): the crossed-out bell of a muted conversation. */
    val sourdine by lazy {
        icone("notifications_off", "M20,18.69L7.84,6.14 5.27,3.49 4,4.76l2.8,2.8v0.01c-0.52,0.99 -0.8,2.16 -0.8,3.42v5l-2,2v1h13.73l2,2L21,19.72l-1,-1.03zM12,22c1.11,0 2,-0.89 2,-2h-4c0,1.11 0.89,2 2,2zM18,14.68L18,11c0,-3.08 -1.64,-5.64 -4.5,-6.32L13.5,4c0,-0.83 -0.67,-1.5 -1.5,-1.5s-1.5,0.67 -1.5,1.5v0.68c-0.15,0.03 -0.29,0.08 -0.42,0.12 -0.1,0.03 -0.2,0.07 -0.3,0.11h-0.01c-0.01,0 -0.01,0 -0.02,0.01 -0.23,0.09 -0.46,0.2 -0.68,0.31 0,0 -0.01,0 -0.01,0.01L18,14.68z")
    }
    /** Discover (Material "explore"): the « Découvrir » button of the Groups tab. */
    val boussole by lazy {
        icone("explore", "M12,10.9c-0.61,0 -1.1,0.49 -1.1,1.1s0.49,1.1 1.1,1.1c0.61,0 1.1,-0.49 1.1,-1.1s-0.49,-1.1 -1.1,-1.1zM12,2C6.48,2 2,6.48 2,12s4.48,10 10,10 10,-4.48 10,-10S17.52,2 12,2zM14.19,14.19L6,18l3.81,-8.19L18,6l-3.81,8.19z")
    }
    /** Spam (Material "report"): « Marquer comme spam » (Spam.kt). */
    val spam by lazy {
        icone("report", "M15.73,3H8.27L3,8.27v7.46L8.27,21h7.46L21,15.73V8.27L15.73,3zM12,17.3c-0.72,0 -1.3,-0.58 -1.3,-1.3 0,-0.72 0.58,-1.3 1.3,-1.3 0.72,0 1.3,0.58 1.3,1.3 0,0.72 -0.58,1.3 -1.3,1.3zM13,13h-2V7h2v6z")
    }
    /** Block (Material "block"): « Marquer comme spam et envoyer STOP ». */
    val bloquer by lazy {
        icone("block", "M12,2C6.48,2 2,6.48 2,12s4.48,10 10,10 10,-4.48 10,-10S17.52,2 12,2zM4,12c0,-4.42 3.58,-8 8,-8 1.85,0 3.55,0.63 4.9,1.69L5.69,16.9C4.63,15.55 4,13.85 4,12zM12,20c-1.85,0 -3.55,-0.63 -4.9,-1.69L18.31,7.1C19.37,8.45 20,10.15 20,12c0,4.42 -3.58,8 -8,8z")
    }
    // The automatic groups (Material "key", "local_offer", "event",
    // "payments", "inventory_2").
    val cle by lazy { icone("key", CHEMIN_CLE) }
    val etiquette by lazy { icone("local_offer", CHEMIN_ETIQUETTE) }
    val calendrier by lazy { icone("event", CHEMIN_CALENDRIER) }
    val billets by lazy { icone("payments", CHEMIN_BILLETS) }
    val colis by lazy { icone("inventory_2", CHEMIN_COLIS) }

    /** The group icons' paths (24 × 24), also drawn as images (Raccourcis.kt, [ca.jasette.android.imageGroupe]). */
    const val CHEMIN_CLE = "M21,10h-8.35C11.83,7.67 9.61,6 7,6c-3.31,0 -6,2.69 -6,6s2.69,6 6,6c2.61,0 4.83,-1.67 5.65,-4H13l2,2l2,-2l2,2l4,-4.04L21,10zM7,15c-1.65,0 -3,-1.35 -3,-3c0,-1.65 1.35,-3 3,-3s3,1.35 3,3C10,13.65 8.65,15 7,15z"
    const val CHEMIN_ETIQUETTE = "M21.41,11.58l-9,-9C12.05,2.22 11.55,2 11,2H4c-1.1,0 -2,0.9 -2,2v7c0,0.55 0.22,1.05 0.59,1.42l9,9c0.36,0.36 0.86,0.58 1.41,0.58 0.55,0 1.05,-0.22 1.41,-0.59l7,-7c0.37,-0.36 0.59,-0.86 0.59,-1.41 0,-0.55 -0.23,-1.06 -0.59,-1.42zM5.5,7C4.67,7 4,6.33 4,5.5S4.67,4 5.5,4 7,4.67 7,5.5 6.33,7 5.5,7z"
    const val CHEMIN_CALENDRIER = "M17,12h-5v5h5v-5zM16,1v2L8,3L8,1L6,1v2L5,3c-1.11,0 -1.99,0.9 -1.99,2L3,19c0,1.1 0.89,2 2,2h14c1.1,0 2,-0.9 2,-2L21,5c0,-1.1 -0.9,-2 -2,-2h-1L18,1h-2zM19,19L5,19L5,8h14v11z"
    const val CHEMIN_BILLETS = "M19,14V6c0,-1.1 -0.9,-2 -2,-2H3c-1.1,0 -2,0.9 -2,2v8c0,1.1 0.9,2 2,2h14c1.1,0 2,-0.9 2,-2zM10,13c-1.66,0 -3,-1.34 -3,-3s1.34,-3 3,-3 3,1.34 3,3 -1.34,3 -3,3zM23,7v11c0,1.1 -0.9,2 -2,2H4v-2h17V7h2z"
    const val CHEMIN_COLIS = "M20,2H4C3,2 2,2.9 2,4v3.01C2,7.73 2.43,8.35 3,8.7V20c0,1.1 1.1,2 2,2h14c0.9,0 2,-0.9 2,-2V8.7c0.57,-0.35 1,-0.97 1,-1.69V4C22,2.9 21,2 20,2zM15,14H9v-2h6V14zM20,7H4V4l16,0V7z"

    // The Settings section tiles (like the desktop's Lucide icons).
    val arobase by lazy {
        icone("alternate_email", "M12,1.95c-5.52,0 -10,4.48 -10,10s4.48,10 10,10h5v-2h-5c-4.34,0 -8,-3.66 -8,-8s3.66,-8 8,-8 8,3.66 8,8v1.43c0,0.79 -0.71,1.57 -1.5,1.57s-1.5,-0.78 -1.5,-1.57v-1.43c0,-2.76 -2.24,-5 -5,-5s-5,2.24 -5,5 2.24,5 5,5c1.38,0 2.64,-0.56 3.54,-1.47 0.65,0.89 1.77,1.47 2.96,1.47 1.97,0 3.5,-1.6 3.5,-3.57v-1.43c0,-5.52 -4.48,-10 -10,-10zM12,14.95c-1.66,0 -3,-1.34 -3,-3s1.34,-3 3,-3 3,1.34 3,3 -1.34,3 -3,3z")
    }
    val forum by lazy {
        icone("forum", "M21,6h-2v9H6v2c0,0.55 0.45,1 1,1h11l4,4V7c0,-0.55 -0.45,-1 -1,-1zM17,12V3c0,-0.55 -0.45,-1 -1,-1H3c-0.55,0 -1,0.45 -1,1v14l4,-4h10c0.55,0 1,-0.45 1,-1z")
    }
    val serveur by lazy {
        icone("dns", "M20,13H4c-0.55,0 -1,0.45 -1,1v6c0,0.55 0.45,1 1,1h16c0.55,0 1,-0.45 1,-1v-6c0,-0.55 -0.45,-1 -1,-1zM7,19c-1.1,0 -2,-0.9 -2,-2s0.9,-2 2,-2 2,0.9 2,2 -0.9,2 -2,2zM20,3H4c-0.55,0 -1,0.45 -1,1v6c0,0.55 0.45,1 1,1h16c0.55,0 1,-0.45 1,-1V4c0,-0.55 -0.45,-1 -1,-1zM7,9c-1.1,0 -2,-0.9 -2,-2s0.9,-2 2,-2 2,0.9 2,2 -0.9,2 -2,2z")
    }
    val langue by lazy {
        icone("translate", "M12.87,15.07l-2.54,-2.51 0.03,-0.03c1.74,-1.94 2.98,-4.17 3.71,-6.53L17,6L17,4h-7L10,2L8,2v2L1,4v1.99h11.17C11.5,7.92 10.44,9.75 9,11.35 8.07,10.32 7.3,9.19 6.69,8h-2c0.73,1.63 1.73,3.17 2.98,4.56l-5.09,5.02L4,19l5,-5 3.11,3.11 0.76,-2.04zM18.5,10h-2L12,22h2l1.12,-3h4.75L21,22h2l-4.5,-12zM15.88,17l1.62,-4.33L19.12,17h-3.24z")
    }
    val services by lazy {
        icone("apps", "M4,8h4V4H4V8zM10,20h4v-4h-4V20zM4,20h4v-4H4V20zM4,14h4v-4H4V14zM10,14h4v-4h-4V14zM16,4v4h4V4H16zM10,8h4V4h-4V8zM16,14h4v-4h-4V14zM16,20h4v-4h-4V20z")
    }
    val reorganiser by lazy {
        icone("swap_vert", "M16,17.01V10h-2v7.01h-3L15,21l4,-3.99h-3zM9,3L5,6.99h3V14h2V6.99h3L9,3z")
    }
    val grille by lazy {
        icone("grid_view", "M3,3v8h8V3H3zM9,9H5V5h4V9zM3,13v8h8v-8H3zM9,19H5v-4h4V19zM13,3v8h8V3H13zM19,9h-4V5h4V9zM13,13v8h8v-8H13zM19,19h-4v-4h4V19z")
    }
    /** The trash (Material "delete_sweep"): « Effacer », Settings > Poubelle (Poubelle.kt). */
    val poubelle by lazy {
        icone("delete_sweep", "M15,16h4v2h-4zM15,8h7v2h-7zM15,12h6v2h-6zM3,18c0,1.1 0.9,2 2,2h6c1.1,0 2,-0.9 2,-2V8H3v10zM14,5h-3l-1,-1H6L5,5H2v2h12z")
    }
    val micro by lazy {
        icone("mic", "M12,14c1.66,0 2.99,-1.34 2.99,-3L15,5c0,-1.66 -1.34,-3 -3,-3S9,3.34 9,5v6c0,1.66 1.34,3 3,3zM17.3,11c0,3 -2.54,5.1 -5.3,5.1S6.7,14 6.7,11H5c0,3.41 2.72,6.23 6,6.72V21h2v-3.28c3.28,-0.48 6,-3.3 6,-6.72h-1.7z")
    }
    val images by lazy {
        icone("photo_library", "M22,16V4c0,-1.1 -0.9,-2 -2,-2H8c-1.1,0 -2,0.9 -2,2v12c0,1.1 0.9,2 2,2h12c1.1,0 2,-0.9 2,-2zM11,12l2.03,2.71L16,11l4,5H8l3,-4zM2,6v14c0,1.1 0.9,2 2,2h14v-2H4V6H2z")
    }
    val photo by lazy {
        icone("photo_camera", "M8.8,12a3.2,3.2 0,1 1,6.4 0a3.2,3.2 0,1 1,-6.4 0M9,2L7.17,4H4c-1.1,0 -2,0.9 -2,2v12c0,1.1 0.9,2 2,2h16c1.1,0 2,-0.9 2,-2V6c0,-1.1 -0.9,-2 -2,-2h-3.17L15,2H9zM12,17c-2.76,0 -5,-2.24 -5,-5s2.24,-5 5,-5 5,2.24 5,5 -2.24,5 -5,5z")
    }
    val horloge by lazy {
        icone("schedule", "M11.99,2C6.47,2 2,6.48 2,12s4.47,10 9.99,10C17.52,22 22,17.52 22,12S17.52,2 11.99,2zM12,20c-4.42,0 -8,-3.58 -8,-8s3.58,-8 8,-8 8,3.58 8,8 -3.58,8 -8,8zM12.5,7H11v6l5.25,3.15 0.75,-1.23 -4.5,-2.67z")
    }
    val doubleCoche by lazy {
        icone("done_all", "M18,7l-1.41,-1.41 -6.34,6.34 1.41,1.41L18,7zM22.24,5.59L11.66,16.17 7.48,12l-1.41,1.41L11.66,19l12,-12 -1.42,-1.41zM0.41,13.41L6,19l1.41,-1.41L1.83,12 0.41,13.41z")
    }
    /** « Répondre » ("reply"; auto-mirrored like Glisser.kt's arrow). */
    val repondre by lazy {
        ImageVector.Builder("reply", 24.dp, 24.dp, 24f, 24f, autoMirror = true)
            .addPath(addPathNodes("M10,9V5l-7,7 7,7v-4.1c5,0 8.5,1.6 11,5.1 -1,-5 -4,-10 -11,-11z"), fill = SolidColor(Color.Black))
            .build()
    }
    /** « Transférer » ("forward"). */
    val enregistrer by lazy {
        ImageVector.Builder("download", 24.dp, 24.dp, 24f, 24f)
            .addPath(addPathNodes("M19,9h-4V3H9v6H5l7,7 7,-7zM5,18v2h14v-2H5z"), fill = SolidColor(Color.Black))
            .build()
    }
    val transferer by lazy {
        ImageVector.Builder("forward", 24.dp, 24.dp, 24f, 24f, autoMirror = true)
            .addPath(addPathNodes("M14,9V5l7,7 -7,7v-4.1c-5,0 -8.5,1.6 -11,5.1 1,-5 4,-10 11,-11z"), fill = SolidColor(Color.Black))
            .build()
    }
    val copier by lazy {
        icone("content_copy", "M16,1H4c-1.1,0 -2,0.9 -2,2v14h2V3h12V1zM19,5H8c-1.1,0 -2,0.9 -2,2v14c0,1.1 0.9,2 2,2h11c1.1,0 2,-0.9 2,-2V7c0,-1.1 -0.9,-2 -2,-2zM19,21H8V7h11v14z")
    }
    val video by lazy {
        icone("videocam", "M17,10.5V7c0,-0.55 -0.45,-1 -1,-1H4c-0.55,0 -1,0.45 -1,1v10c0,0.55 0.45,1 1,1h12c0.55,0 1,-0.45 1,-1v-3.5l4,4v-11l-4,4z")
    }
    val audio by lazy {
        icone("music_note", "M12,3v10.55c-0.59,-0.34 -1.27,-0.55 -2,-0.55 -2.21,0 -4,1.79 -4,4s1.79,4 4,4 4,-1.79 4,-4V7h4V3h-6z")
    }
    val fichier by lazy {
        icone("attach_file", "M16.5,6v11.5c0,2.21 -1.79,4 -4,4s-4,-1.79 -4,-4V5c0,-1.38 1.12,-2.5 2.5,-2.5s2.5,1.12 2.5,2.5v10.5c0,0.55 -0.45,1 -1,1s-1,-0.45 -1,-1V6H10v9.5c0,1.38 1.12,2.5 2.5,2.5s2.5,-1.12 2.5,-2.5V5c0,-2.21 -1.79,-4 -4,-4S7,2.79 7,5v12.5c0,3.04 2.46,5.5 5.5,5.5s5.5,-2.46 5.5,-5.5V6h-1.5z")
    }
    val volets by lazy {
        icone("vertical_split", "M3,15h8v-2H3v2zM3,19h8v-2H3v2zM3,11h8V9H3v2zM3,5v2h8V5H3zM13,5h8v14h-8V5z")
    }
    val palette by lazy {
        icone("palette", "M12,2C6.49,2 2,6.49 2,12s4.49,10 10,10c1.38,0 2.5,-1.12 2.5,-2.5c0,-0.61 -0.23,-1.2 -0.64,-1.67c-0.08,-0.1 -0.13,-0.21 -0.13,-0.33c0,-0.28 0.22,-0.5 0.5,-0.5H16c3.31,0 6,-2.69 6,-6C22,6.04 17.51,2 12,2zM17.5,13c-0.83,0 -1.5,-0.67 -1.5,-1.5c0,-0.83 0.67,-1.5 1.5,-1.5s1.5,0.67 1.5,1.5C19,12.33 18.33,13 17.5,13zM14.5,9C13.67,9 13,8.33 13,7.5C13,6.67 13.67,6 14.5,6S16,6.67 16,7.5C16,8.33 15.33,9 14.5,9zM5,11.5C5,10.67 5.67,10 6.5,10S8,10.67 8,11.5C8,12.33 7.33,13 6.5,13S5,12.33 5,11.5zM11,7.5C11,8.33 10.33,9 9.5,9S8,8.33 8,7.5C8,6.67 8.67,6 9.5,6S11,6.67 11,7.5z")
    }
    val sourire by lazy {
        icone("mood", "M11.99,2C6.47,2 2,6.48 2,12s4.47,10 9.99,10C17.52,22 22,17.52 22,12S17.52,2 11.99,2zM12,20c-4.42,0 -8,-3.58 -8,-8s3.58,-8 8,-8 8,3.58 8,8 -3.58,8 -8,8zM15.5,11c0.83,0 1.5,-0.67 1.5,-1.5S16.33,8 15.5,8 14,8.67 14,9.5s0.67,1.5 1.5,1.5zM8.5,11c0.83,0 1.5,-0.67 1.5,-1.5S9.33,8 8.5,8 7,8.67 7,9.5 7.67,11 8.5,11zM12,17.5c2.33,0 4.31,-1.46 5.11,-3.5L6.89,14c0.8,2.04 2.78,3.5 5.11,3.5z")
    }
    /** Speaker (Material "volume_up"): Settings > Sounds. */
    val volume by lazy {
        icone("volume_up", "M3,9v6h4l5,5V4L7,9H3zM16.5,12c0,-1.77 -1.02,-3.29 -2.5,-4.03v8.05c1.48,-0.73 2.5,-2.25 2.5,-4.02zM14,3.23v2.06c2.89,0.86 5,3.54 5,6.71s-2.11,5.85 -5,6.71v2.06c4.01,-0.91 7,-4.49 7,-8.77s-2.99,-7.86 -7,-8.77z")
    }
    /** Material "volume_down" and "volume_off": the volume slider (Settings > Sounds). */
    val volumeBas by lazy {
        icone("volume_down", "M18.5,12c0,-1.77 -1.02,-3.29 -2.5,-4.03v8.05c1.48,-0.73 2.5,-2.25 2.5,-4.02zM5,9v6h4l5,5V4L9,9H5z")
    }
    val volumeMuet by lazy {
        icone("volume_off", "M16.5,12c0,-1.77 -1.02,-3.29 -2.5,-4.03v2.21l2.45,2.45c0.03,-0.2 0.05,-0.41 0.05,-0.63zM19,12c0,0.94 -0.2,1.82 -0.54,2.64l1.51,1.51C20.63,14.91 21,13.5 21,12c0,-4.28 -2.99,-7.86 -7,-8.77v2.06c2.89,0.86 5,3.54 5,6.71zM4.27,3L3,4.27 7.73,9H3v6h4l5,5v-6.73l4.25,4.25c-0.67,0.52 -1.42,0.93 -2.25,1.18v2.06c1.38,-0.31 2.63,-0.95 3.69,-1.81L19.73,21 21,19.73l-9,-9L4.27,3zM12,4L9.91,6.09 12,8.18V4z")
    }
    /** Material "groups": the Groups tab, supergroups and communities (§5.13). */
    val groupes by lazy {
        icone("groups", "M12,12.75c1.63,0 3.07,0.39 4.24,0.9c1.08,0.48 1.76,1.56 1.76,2.73L18,18H6l0,-1.61c0,-1.18 0.68,-2.26 1.76,-2.73C8.93,13.14 10.37,12.75 12,12.75zM4,13c1.1,0 2,-0.9 2,-2c0,-1.1 -0.9,-2 -2,-2s-2,0.9 -2,2C2,12.1 2.9,13 4,13zM5.13,14.1C4.76,14.04 4.39,14 4,14c-0.99,0 -1.93,0.21 -2.78,0.58C0.48,14.9 0,15.62 0,16.43V18l4.5,0v-1.61C4.5,15.56 4.73,14.78 5.13,14.1zM20,13c1.1,0 2,-0.9 2,-2c0,-1.1 -0.9,-2 -2,-2s-2,0.9 -2,2C18,12.1 18.9,13 20,13zM24,16.43c0,-0.81 -0.48,-1.53 -1.22,-1.85C21.93,14.21 20.99,14 20,14c-0.39,0 -0.76,0.04 -1.13,0.1c0.4,0.68 0.63,1.46 0.63,2.29V18l4.5,0V16.43zM12,6c1.66,0 3,1.34 3,3c0,1.66 -1.34,3 -3,3s-3,-1.34 -3,-3C9,7.34 10.34,6 12,6z")
    }
    /** Material "campaign" (speaker): broadcast channels. */
    val diffusion by lazy {
        icone("campaign", "M18,11v2h4v-2h-4zM16,17.61c0.96,0.71 2.21,1.65 3.2,2.39 0.4,-0.53 0.8,-1.07 1.2,-1.6 -0.99,-0.74 -2.24,-1.68 -3.2,-2.4 -0.4,0.54 -0.8,1.08 -1.2,1.61zM20.4,5.6c-0.4,-0.53 -0.8,-1.07 -1.2,-1.6 -0.99,0.74 -2.24,1.68 -3.2,2.4 0.4,0.53 0.8,1.07 1.2,1.6 0.96,-0.72 2.21,-1.65 3.2,-2.4zM4,9c-1.1,0 -2,0.9 -2,2v2c0,1.1 0.9,2 2,2h1v4h2v-4h1l5,3V6L8,9H4zM15.5,12c0,-1.33 -0.58,-2.53 -1.5,-3.35v6.69c0.92,-0.81 1.5,-2.01 1.5,-3.34z")
    }
    /** Material "tag" (#): a Discord server room. */
    val diese by lazy {
        icone("tag", "M20,10V8h-4V4h-2v4h-4V4H8v4H4v2h4v4H4v2h4v4h2v-4h4v4h2v-4h4v-2h-4v-4H20zM14,14h-4v-4h4V14z")
    }
    /** Material "drafts" (open envelope): « Tout marquer comme lu » (§5.13). */
    val toutLu by lazy {
        icone("drafts", "M21.99,8c0,-0.72 -0.37,-1.35 -0.94,-1.7L12,1 2.95,6.3C2.38,6.65 2,7.28 2,8v10c0,1.1 0.9,2 2,2h16c1.1,0 2,-0.9 2,-2l-0.01,-10zM12,13L3.74,7.84 12,3l8.26,4.84L12,13z")
    }
    val pleinEcran by lazy {
        icone("view_agenda", "M3,13h18v8H3V13zM3,3h18v8H3V3z")
    }

    val camera: ImageVector by lazy {
        ImageVector.Builder("camera", 24.dp, 24.dp, 24f, 24f).addPath(
            addPathNodes(
                "M17,10.5V7c0,-0.55 -0.45,-1 -1,-1H4c-0.55,0 -1,0.45 -1,1v10c0,0.55 0.45,1 1,1h12c0.55,0 1,-0.45 1,-1v-3.5l4,4v-11l-4,4z",
            ),
            fill = SolidColor(Color.Black),
        ).build()
    }
}
