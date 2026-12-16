package ca.jasette.android.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ChoixNouveau
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.recadrerPhotoPerso
import ca.jasette.android.t
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/*
 * The group card (tapping a group's name at the top of its thread): its
 * photo, with « Changer la photo » (the service's own, `set_group_photo`, when
 * its bridge can; otherwise one Jasette keeps, `contacts_perso` under the
 * group's id), its name and service, then its members.
 */

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FicheGroupe(id: String, fermer: () -> Unit) {
    val conv = Depot.conv(id) ?: return
    val etat = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val ctx = LocalContext.current
    val portee = rememberCoroutineScope()
    var occupe by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<String?>(null) }
    val reelle = conv.service in ChoixNouveau.PHOTO_GROUPE
    val locale = Marques.contactsPerso[id]?.photo?.isNotEmpty() == true
    val choisirPhoto = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) portee.launch {
            occupe = true
            val ok = withContext(Dispatchers.IO) {
                runCatching { Depot.changerPhotoGroupe(conv, recadrerPhotoPerso(ctx, uri).path) }.getOrDefault(false)
            }
            occupe = false
            message = when {
                !ok -> t("La photo du groupe n'a pas pu être envoyée")
                reelle -> t("Photo du groupe envoyée")
                else -> t("Photo gardée dans Jasette")
            }
        }
    }
    fun changer() = choisirPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
    ModalBottomSheet(onDismissRequest = fermer, sheetState = etat, containerColor = P.menu) {
        Column(
            Modifier.fillMaxWidth().navigationBarsPadding().verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp).padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(Modifier.size(140.dp).clip(formeRonde).clickable(enabled = !occupe) { changer() }) {
                Avatar(conv, 140.dp, badge = false)
                Box(
                    Modifier.align(Alignment.BottomEnd).size(40.dp).clip(formeRonde).background(P.accentPlein)
                        .border(3.dp, P.menu, formeRonde),
                    contentAlignment = Alignment.Center,
                ) { Icon(Icons.Filled.Edit, t("Changer la photo"), tint = P.surAccent, modifier = Modifier.size(20.dp)) }
            }
            Text(
                if (occupe) t("Envoi…") else t("Changer la photo"), color = P.accent, fontSize = 14.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.clip(formePilule).clickable(enabled = !occupe) { changer() }.padding(horizontal = 12.dp, vertical = 4.dp),
            )
            if (!reelle) {
                Text(
                    t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)"),
                    color = P.textePale, fontSize = 12.sp, textAlign = TextAlign.Center,
                )
            }
            if (locale) {
                Text(
                    t("Retirer la photo locale"), color = P.textePale, fontSize = 13.sp,
                    modifier = Modifier.clip(formePilule).clickable { Depot.retirerPhotoLocaleGroupe(id); message = null }
                        .padding(horizontal = 12.dp, vertical = 4.dp),
                )
            }
            message?.let { Text(it, color = P.texte, fontSize = 13.sp) }
            Spacer(Modifier.height(6.dp))
            Text(
                ca.jasette.android.nomAffiche(conv).ifEmpty { t("Sans nom") }, color = P.texteFort, fontWeight = FontWeight.Bold,
                fontSize = 22.sp, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis,
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Image(painterResource(iconeConv(conv.id, conv.service)), null, Modifier.size(18.dp).clip(formeLogo(18.dp)))
                Spacer(Modifier.width(6.dp))
                Text(nomServiceConv(conv.id, conv.service), color = P.textePale, fontSize = 14.sp)
            }
            Spacer(Modifier.height(10.dp))
            // The members: me first, then the others.
            val membres = listOf(t("Moi")) + conv.members.filter { it.isNotBlank() }
            Text(
                "${t("Membres du groupe")} · ${membres.size}", color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp,
                modifier = Modifier.fillMaxWidth(),
            )
            for (n in membres) {
                Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(
                        Modifier.size(40.dp).clip(formeRonde).background(P.avatarDefaut),
                        contentAlignment = Alignment.Center,
                    ) { Text(initiales(n), color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.SemiBold) }
                    Spacer(Modifier.width(12.dp))
                    Text(n, color = P.texteFort, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

private fun initiales(nom: String): String =
    nom.split(Regex("\\s+")).mapNotNull { m -> m.firstOrNull { it.isLetterOrDigit() } }.take(2).joinToString("").uppercase().ifEmpty { "?" }
