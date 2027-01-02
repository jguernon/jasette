package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ChoixNouveau
import ca.jasette.android.recadrerPhotoPerso
import ca.jasette.android.t
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/*
 * « Nouveau groupe »: the second step of « Nouveau message » once the people
 * are chosen (NouveauGroupe.kt). The group's photo (sent to the service when
 * its bridge can, ChoixNouveau.PHOTO_GROUPE), its name (if the service takes
 * one), then Jasette's own Mood and quick emoji, put on the group as soon as
 * it opens (Depot.creerGroupe). Like the desktop's (src/nouveau.rs).
 */

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EcranNouveauGroupe(
    choix: ChoixNouveau,
    nomDepart: String,
    retour: (String) -> Unit,
    creer: (nom: String, photo: String?, mood: String?, emoji: String?) -> Unit,
) {
    val s = choix.verrou ?: return
    var nom by remember { mutableStateOf(nomDepart) }
    var photo by remember { mutableStateOf<String?>(null) }
    var mood by remember { mutableStateOf<String?>(null) }
    var emoji by remember { mutableStateOf<String?>(null) }
    var autreEmoji by remember { mutableStateOf(false) }
    var erreur by remember { mutableStateOf<String?>(null) }
    val ctx = LocalContext.current
    val portee = rememberCoroutineScope()
    // Every service: the service's own photo when it can, otherwise one Jasette keeps.
    val photoOfferte = true
    val reelle = s in ChoixNouveau.PHOTO_GROUPE
    val choisirPhoto = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) portee.launch {
            val f = withContext(Dispatchers.IO) { runCatching { recadrerPhotoPerso(ctx, uri) }.getOrNull() }
            if (f != null) {
                photo = f.path
                erreur = null
            } else {
                erreur = t("Image illisible")
            }
        }
    }
    if (autreEmoji) GrilleEmojis(fermer = { autreEmoji = false }) { e ->
        emoji = e
        autreEmoji = false
    }
    androidx.activity.compose.BackHandler { retour(nom) }
    Scaffold(
        modifier = Modifier.fondFenetre(),
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = { retour(nom) }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, t("Retour")) } },
                title = {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(t("Nouveau groupe") + (Ouverts.rang(s, choix.compte)?.let { " · ${s.court} ($it)" } ?: ""), fontWeight = FontWeight.Bold)
                        Spacer(Modifier.width(10.dp))
                        LogoService(s, 22.dp)
                    }
                },
                colors = barreCouleurs(),
            )
        },
        bottomBar = {
            Box(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(horizontal = 16.dp, vertical = 10.dp)) {
                Box(
                    Modifier.fillMaxWidth().height(50.dp).boutonEnvoi()
                        .clickable { creer(nom, photo, mood, emoji) },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        "${t("Créer le groupe")} · ${choix.choisis.size + 1}",
                        color = P.surAccent, fontWeight = FontWeight.SemiBold, fontSize = 16.sp,
                    )
                }
            }
        },
    ) { marges ->
        Column(
            Modifier.fillMaxSize().padding(marges).verticalScroll(rememberScrollState()).padding(vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            // The photo (big round) and the name.
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                val p = photo
                Box(
                    Modifier.size(112.dp).clip(formeRonde)
                        .let { if (photoOfferte) it.clickable { choisirPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) } else it },
                    contentAlignment = Alignment.Center,
                ) {
                    if (p != null) {
                        ImageFichier(p, Modifier.cadreAvatar(112.dp).background(P.surface), cote = 320, pixels = if (P.retro) PIXELS_RETRO else 0)
                    } else {
                        Box(
                            Modifier.size(112.dp).clip(formeRonde).background(P.champ).border(1.dp, P.traitFin, formeRonde),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(painterResource(ca.jasette.android.R.drawable.ic_groupe), null, tint = P.accent, modifier = Modifier.size(48.dp))
                        }
                    }
                    if (photoOfferte) {
                        Box(
                            Modifier.align(Alignment.BottomEnd).size(34.dp).clip(formeRonde).background(P.accentPlein)
                                .border(3.dp, P.ecran, formeRonde),
                            contentAlignment = Alignment.Center,
                        ) { Icon(Icons.Filled.Add, null, tint = P.surAccent, modifier = Modifier.size(20.dp)) }
                    }
                }
                Spacer(Modifier.height(8.dp))
                Text(
                    when {
                        p == null -> t("Ajouter une photo")
                        else -> t("Changer la photo")
                    },
                    color = if (photoOfferte) P.accent else P.textePale, fontSize = 13.sp,
                    modifier = if (photoOfferte) Modifier.clickable { choisirPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) } else Modifier,
                )
                if (!reelle) {
                    Text(
                        t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)"),
                        color = P.textePale, fontSize = 12.sp, textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                        modifier = Modifier.padding(horizontal = 24.dp, vertical = 2.dp),
                    )
                }
                erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
            }
            if (ChoixNouveau.nommeGroupes(s)) {
                Box(
                    Modifier.fillMaxWidth().padding(horizontal = 16.dp).champRond().padding(horizontal = 14.dp, vertical = 12.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (nom.isEmpty()) Text(t("Nom du groupe (facultatif)"), color = P.textePale, fontSize = 16.sp, maxLines = 1)
                    BasicTextField(
                        nom, { nom = it }, singleLine = true,
                        textStyle = TextStyle(color = P.texteFort, fontSize = 16.sp, fontFamily = P.police),
                        cursorBrush = SolidColor(P.accent),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
            // The members (me, then the chosen people).
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Titre(t("Membres") + " · " + (choix.choisis.size + 1))
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Puce(actif = false, permise = true, onClick = {}) { c -> Text(t("Moi"), color = c, fontSize = 14.sp) }
                    for ((_, n) in choix.choisis) {
                        Puce(actif = true, permise = true, onClick = {}) { c ->
                            Text(n, color = c, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
            }
            // The Mood (not in EGA): a row of cards.
            if (!P.ega) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Titre(t("Ambiance"))
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        for (m in listOf<Mood?>(null) + MOODS) {
                            CarteMood(m, choisi = m?.id == mood, Modifier.width(92.dp)) { mood = m?.id }
                        }
                    }
                }
            }
            Box(Modifier.padding(horizontal = 16.dp)) {
                RangeeEmojiRapide(emoji, choisir = { emoji = it }, autre = { autreEmoji = true })
            }
            Text(
                t("L’ambiance et l’emoji rapide sont visibles seulement pour toi dans Jasette. Tout le groupe voit le nom."),
                color = P.textePale, fontSize = 12.sp, modifier = Modifier.padding(horizontal = 16.dp),
            )
        }
    }
}

@Composable
private fun Titre(texte: String) {
    Text(texte, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp, modifier = Modifier.padding(horizontal = 16.dp))
}
