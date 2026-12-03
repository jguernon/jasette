package ca.jasette.android.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.AccountCircle
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import ca.jasette.android.Notes
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.Service
import ca.jasette.android.t
import java.io.File
import androidx.compose.foundation.layout.offset
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.toArgb
import ca.jasette.android.premierEmoji
import kotlinx.coroutines.delay

/** My avatar's photo according to the choice (like the desktop's `menu_avatar_vue`), or null. */
private fun photoMoi(): String? = when (Marques.avatarSource) {
    "google" -> Depot.avatarsMoi[Service.GOOGLE]
    "messenger" -> Depot.avatarsMoi[Service.MESSENGER]
    "instagram" -> Depot.avatarsMoi[Service.INSTAGRAM]
    "fichier" -> Marques.avatarFichier?.takeIf { File(it).isFile }
    // WhatsApp, Signal, X (chosen by default when their photo arrives first).
    else -> Service.deCle(Marques.avatarSource)?.let { Depot.avatarsMoi[it] }
}

/** My initial: from a connected account's name. */
private fun initialeMoi(): String? =
    (listOf(Service.MESSENGER, Service.INSTAGRAM, Service.GOOGLE) + Service.entries.filter { it.serveurSeulement })
        .firstNotNullOfOrNull { Depot.noms[it] }
        ?.firstOrNull { it.isLetter() }?.uppercase()

@Composable
fun AvatarMoi(taille: Dp, source: String = Marques.avatarSource) {
    val photo = when (source) {
        Marques.avatarSource -> photoMoi()
        "google" -> Depot.avatarsMoi[Service.GOOGLE]
        "messenger" -> Depot.avatarsMoi[Service.MESSENGER]
        "instagram" -> Depot.avatarsMoi[Service.INSTAGRAM]
        "fichier" -> Marques.avatarFichier?.takeIf { File(it).isFile }
        else -> Service.deCle(source)?.let { Depot.avatarsMoi[it] }
    }
    val rond = Modifier.cadreAvatar(taille)
    if (photo != null) {
        ImageFichier(photo, rond.background(P.surface), cote = 256, pixels = if (P.retro) PIXELS_RETRO else 0)
    } else {
        Box(rond.background(fondAvatar(P.avatarDefaut)), contentAlignment = Alignment.Center) {
            val i = initialeMoi()
            if (i != null) {
                Text(i, color = Color.White, fontSize = (taille.value * 0.42f).sp, fontWeight = FontWeight.SemiBold)
            } else {
                Icon(Icons.Filled.Person, null, tint = Color.White, modifier = Modifier.size(taille * 0.55f))
            }
        }
    }
}

/**
 * My avatar with, if I have an active « Quoi de neuf ? » note, a small
 * thought bubble at the top right, like Instagram Notes: the first
 * emoji of the note, or "!". Round, square in EGA, Live and Sirène.
 */
@Composable
fun AvatarMoiAvecNote(taille: Dp) {
    // Time moves on its own: the expired note goes away without a new event.
    var maintenant by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val note = Notes.actuelle(maintenant)
    LaunchedEffect(note?.text, note?.expires) {
        while (true) {
            val reste = note?.expires?.takeIf { it > 0 }?.minus(System.currentTimeMillis())
            delay((reste?.plus(500) ?: 30_000L).coerceIn(1_000L, 30_000L))
            maintenant = System.currentTimeMillis()
        }
    }
    Box {
        AvatarMoi(taille)
        if (note != null) {
            val forme = if (P.carre || P.retro) RectangleShape else CircleShape
            Box(
                Modifier.align(Alignment.TopEnd).offset(x = 7.dp, y = (-7).dp).size(20.dp)
                    // The border in the background color; in EGA, a solid light gray line.
                    .background(if (P.ega) P.textePale else P.fond, forme)
                    .padding(1.5.dp)
                    // A flat background in the accent color: pale emojis as well as
                    // dark ones stay readable there. Black accent → dark gray, white →
                    // pale gray; in EGA, the palette's dark gray.
                    .background(fondPastilleNote(), forme),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    premierEmoji(note.text) ?: "!",
                    fontSize = 11.sp, lineHeight = 12.sp, maxLines = 1, fontWeight = FontWeight.Bold,
                    color = if (P.ega) P.accent else if (fondPastilleNote().luminance() > 0.5f) Color(0xFF1C1C1E) else Color.White,
                )
            }
        }
    }
}

/** The background of my note's emoji badge: the theme's accent, except an accent
 *  nearly black (dark gray) or nearly white (pale gray). */
private fun fondPastilleNote(): Color {
    if (P.ega) return Color(0xFF555555)
    val hsl = FloatArray(3)
    androidx.core.graphics.ColorUtils.colorToHSL(P.accent.toArgb(), hsl)
    return when {
        hsl[2] < 0.18f -> Color(0xFF48484A)
        hsl[2] > 0.88f -> Color(0xFFC7C7CC)
        else -> P.accent.copy(alpha = 1f)
    }
}

/** My avatar, which opens the avatar choices menu. */
@Composable
fun BoutonAvatarMoi(taille: Dp) {
    var menu by remember { mutableStateOf(false) }
    Box(Modifier.clickable { menu = true }.padding(4.dp)) { AvatarMoiAvecNote(taille) }
    if (menu) MenuAvatar { menu = false }
}

/**
 * The « Moi » screen (the avatar menu): in the foreground, the « Quoi de
 * neuf ? » bubble (QuoiDeNeuf.kt); below, « Publier sur : Tout ▸ » and « Changer
 * d'avatar ▸ », collapsed: Google, Facebook, Instagram, an image from the
 * phone, or the initial.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MenuAvatar(fermer: () -> Unit) {
    val ctx = LocalContext.current
    val actuel = Marques.avatarSource.ifEmpty { "initiale" }
    val choisirImage = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            // Copied into the private files: the image stays even if the original disappears.
            val dest = File(ctx.filesDir, "avatar-${System.currentTimeMillis()}.img")
            runCatching {
                ctx.contentResolver.openInputStream(uri)?.use { e -> dest.outputStream().use { e.copyTo(it) } }
            }.onSuccess {
                Marques.avatarFichier?.let { ancien -> if (ancien != dest.path) File(ancien).delete() }
                Marques.choisirAvatar("fichier", dest.path)
                fermer()
            }
        }
    }
    var avatarOuvert by remember { mutableStateOf(false) }
    val etatFeuille = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = {
            Notes.oublierResultats()
            fermer()
        },
        containerColor = P.menu, sheetState = etatFeuille,
    ) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).imePadding()
                .navigationBarsPadding().padding(bottom = 12.dp),
        ) {
            BulleQuoiDeNeuf()
            SelecteurServicesNotes(marge = 20.dp)
            LigneRepliable(t("Changer d'avatar"), avatarOuvert, 20.dp) { avatarOuvert = !avatarOuvert }
            @Composable
            fun Ligne(cle: String, titre: String, detail: String, dispo: Boolean, image: @Composable () -> Unit, action: () -> Unit) {
                Row(
                    Modifier.fillMaxWidth().let { if (dispo) it.clickable(onClick = action) else it }
                        .padding(horizontal = 20.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    Box(Modifier.size(40.dp), contentAlignment = Alignment.Center) { image() }
                    Column(Modifier.weight(1f)) {
                        Text(titre, color = if (dispo) P.texteFort else P.textePale, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                        Text(detail, color = P.textePale, fontSize = 13.sp)
                    }
                    if (cle == actuel) Icon(Icons.Filled.Check, null, tint = P.accent, modifier = Modifier.size(20.dp))
                }
            }
            fun choisir(cle: String) {
                Marques.choisirAvatar(cle)
                fermer()
            }
            if (!avatarOuvert) return@Column
            // A service's avatar: only for the services served (or the one already chosen).
            fun montre(s: Service) = s in Depot.services || actuel == s.cle
            val google = Depot.avatarsMoi[Service.GOOGLE] != null
            if (montre(Service.GOOGLE)) Ligne("google", t("Avatar de Google Messages"),
                if (google) t("Votre fiche sur le téléphone") else t("Aucune photo trouvée"), google,
                { AvatarAvecLogo("google", Service.GOOGLE) }) { choisir("google") }
            val fb = Depot.avatarsMoi[Service.MESSENGER] != null
            if (montre(Service.MESSENGER)) Ligne("messenger", t("Avatar de Facebook"),
                if (fb) (Depot.noms[Service.MESSENGER] ?: "Messenger") else t("Quand Messenger sera connecté"), fb,
                { AvatarAvecLogo("messenger", Service.MESSENGER) }) { choisir("messenger") }
            val ig = Depot.avatarsMoi[Service.INSTAGRAM] != null
            if (montre(Service.INSTAGRAM)) Ligne("instagram", t("Avatar d'Instagram"),
                if (ig) (Depot.noms[Service.INSTAGRAM] ?: "Instagram") else t("Quand Instagram sera connecté"), ig,
                { AvatarAvecLogo("instagram", Service.INSTAGRAM) }) { choisir("instagram") }
            Ligne("fichier", t("Choisir une image…"),
                Marques.avatarFichier?.let { t("Une image de votre téléphone") } ?: t("Une image de votre téléphone"), true,
                {
                    if (Marques.avatarFichier != null) AvatarMoi(36.dp, "fichier")
                    else Icon(Icons.Filled.AccountCircle, null, tint = P.icone, modifier = Modifier.size(26.dp))
                }) {
                choisirImage.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            }
            Ligne("initiale", t("Initiale"), t("Sans photo"), true, { AvatarMoi(36.dp, "initiale") }) { choisir("initiale") }
            Spacer(Modifier.width(1.dp))
        }
    }
}

@Composable
private fun AvatarAvecLogo(source: String, s: Service) {
    Box(Modifier.size(40.dp)) {
        AvatarMoi(36.dp, source)
        LogoService(s, 16.dp, Modifier.align(Alignment.BottomEnd))
    }
}
