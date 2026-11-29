package ca.jasette.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Service
import ca.jasette.android.t

private val JAUNE_SNAP = Color(0xFFFFFC00)
private val ENCRE_SNAP = Color(0xFF111111)

/**
 * « Trouver de nouveaux amis » (Snapchat), at the bottom of « Nouveau
 * message »: a button that asks Snap's own user search for what is typed
 * (on a tap only, never while typing: the bridge rations it, 3 characters
 * at least), then each user found with « Ajouter », a friend request sent
 * on that tap only (pont-snapchat/amis.go).
 */
fun LazyListScope.nouveauxAmisSnapchat(texte: String) {
    val q = texte.trim()
    item(key = "amis-titre") {
        Text(
            t("Trouver de nouveaux amis"), color = P.texteFort, fontSize = 15.sp, fontWeight = FontWeight.Bold,
            modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 18.dp, bottom = 4.dp),
        )
    }
    item(key = "amis-bouton") {
        val pret = q.length >= 3 && Depot.pret(Service.SNAPCHAT)
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(
                Modifier.clip(CircleShape).background(if (pret) JAUNE_SNAP else P.surface)
                    .clickable(enabled = pret) { Depot.chercherUtilisateurs(q) }
                    .padding(horizontal = 16.dp, vertical = 9.dp),
            ) {
                Text(
                    if (q.length >= 3) t("Chercher « %s » sur Snapchat").replace("%s", q) else t("Écrivez un nom ou un pseudo (3 lettres ou plus)"),
                    color = if (pret) ENCRE_SNAP else P.textePale, fontSize = 14.sp, fontWeight = FontWeight.Bold,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
    if (Depot.rechercheAmis.isEmpty() || Depot.rechercheAmis != q) return
    if (!Depot.rechercheAmisFinie) {
        item(key = "amis-attente") { Text(t("Recherche…"), color = P.textePale, modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp)) }
        return
    }
    if (Depot.utilisateurs.isEmpty()) {
        item(key = "amis-rien") { Text(t("Personne trouvée sur Snapchat."), color = P.textePale, modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp)) }
        return
    }
    items(Depot.utilisateurs, key = { "ami-" + it.id }) { u ->
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(u.nom.ifEmpty { u.pseudo }, color = P.texteFort, fontSize = 16.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (u.pseudo.isNotEmpty()) Text("@" + u.pseudo, color = P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            val enCours = u.id in Depot.ajoutsEnCours
            when {
                u.ami -> Text(t("Déjà ami"), color = P.textePale, fontSize = 13.sp)
                u.demande -> Text(t("Demande envoyée"), color = P.textePale, fontSize = 13.sp)
                else -> Box(
                    Modifier.clip(CircleShape).background(JAUNE_SNAP).clickable(enabled = !enCours) { Depot.ajouterAmi(u.id) }
                        .padding(horizontal = 16.dp, vertical = 7.dp),
                ) {
                    Text(if (enCours) t("Envoi…") else t("Ajouter"), color = ENCRE_SNAP, fontSize = 14.sp, fontWeight = FontWeight.Bold)
                }
            }
        }
    }
}
