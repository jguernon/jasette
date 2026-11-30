package ca.jasette.android.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Langue
import ca.jasette.android.Marques
import ca.jasette.android.dansLaPoubelle
import ca.jasette.android.nomAffiche
import ca.jasette.android.t

/**
 * Settings > Poubelle (Poubelle.kt): the conversations put in the trash by
 * « Effacer », each with « Remettre »; « Vider » hides them for good (the
 * server keeps them hidden, nothing is deleted at the service).
 */
@Composable
fun SectionPoubelle() {
    val ids = dansLaPoubelle(Marques.poubelle) { Marques.derniereDe(it) }
    val caches = Marques.poubelle.count { (k, v) -> v < 0 && Marques.estEnPoubelle(k) }
    var vider by remember { mutableStateOf(false) }
    val noteCaches: @Composable () -> Unit = {
        if (caches > 0) {
            Text(
                if (Langue.anglais) "$caches conversation(s) already emptied: hidden on every device, until the person writes again."
                else "$caches conversation(s) déjà vidée(s) : cachées sur tous les appareils, jusqu'à ce que la personne réécrive.",
                color = P.textePale, fontSize = 12.sp, modifier = Modifier.padding(horizontal = 6.dp, vertical = 6.dp),
            )
        }
    }
    if (ids.isEmpty()) {
        Groupe {
            Text(
                t("La poubelle est vide. « Effacer » est dans le menu d'une conversation, ou par un glissement (Réglages > Conversations)."),
                color = P.textePale, fontSize = 14.sp, modifier = Modifier.padding(16.dp),
            )
        }
        noteCaches()
        return
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            t("Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam)."),
            color = P.textePale, fontSize = 13.sp, modifier = Modifier.weight(1f),
        )
        TextButton(shape = formeBouton, onClick = { vider = true }) { Text(t("Vider"), color = P.danger) }
    }
    Groupe {
        ids.forEachIndexed { i, id ->
            if (i > 0) HorizontalDivider(Modifier.padding(start = 70.dp), color = P.traitFin)
            // Known here (inbox or archives), or only by its id.
            val c = Depot.conv(id) ?: Depot.archives.firstOrNull { it.id == id }
            Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                if (c != null) {
                    Avatar(c, 44.dp, badge = true)
                    Spacer(Modifier.width(12.dp))
                }
                Column(Modifier.weight(1f)) {
                    Text(
                        c?.let { nomAffiche(it) } ?: id, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                        maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                    val quand = Marques.poubelle[id] ?: 0L
                    val le = if (Langue.anglais) "Deleted ${heureListe(quand)}" else "Effacée ${heureListe(quand)}"
                    Text(
                        listOf(le, c?.preview.orEmpty()).filter { it.isNotEmpty() }.joinToString(" · "),
                        color = P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                }
                TextButton(shape = formeBouton, onClick = { Marques.remettre(id) }) { Text(t("Remettre"), color = P.accent) }
            }
        }
    }
    noteCaches()
    if (vider) {
        AlertDialog(
            onDismissRequest = { vider = false },
            containerColor = P.menu,
            title = { Text(t("Vider la poubelle ?"), color = P.texteFort) },
            text = {
                Text(
                    t("Ces conversations ne seront plus listées ici. Elles reviennent si la personne réécrit. Rien n'est supprimé chez le service."),
                    color = P.texte,
                )
            },
            confirmButton = {
                TextButton(onClick = {
                    vider = false
                    Marques.viderLaPoubelle()
                }) { Text(t("Vider"), color = P.danger) }
            },
            dismissButton = { TextButton(onClick = { vider = false }) { Text(t("Annuler")) } },
        )
    }
}
