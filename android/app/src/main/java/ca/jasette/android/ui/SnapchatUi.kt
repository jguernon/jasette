package ca.jasette.android.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Service
import ca.jasette.android.Snapchat
import ca.jasette.android.t

/** Snapchat's yellow and the dark ink that stays readable on it (every theme, EGA included). */
private val JAUNE = Color(0xFFFFFC00)
private val ENCRE = Color(0xFF1A1A1A)

/** « Expérimental », next to Snapchat's name: dark on yellow. */
@Composable
fun BadgeExperimental() {
    val f = if (P.retro) forme(0.dp) else forme(6.dp)
    Text(
        t("Expérimental"),
        color = ENCRE,
        fontSize = 10.sp,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.clip(f).background(JAUNE).border(1.dp, ENCRE, f).padding(horizontal = 6.dp, vertical = 1.dp),
    )
}

/**
 * Settings → Accounts (client mode): Snapchat's card. Its login (warning,
 * web.snapchat.com window) happens in Jasette on the computer; here, its
 * state, the stop text if any, and the note.
 */
@Composable
fun CarteSnapchat() {
    val etat = Depot.etat(Service.SNAPCHAT)
    val blocage = Snapchat.blocage
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Image(
                painterResource(iconeService(Service.SNAPCHAT)), null,
                modifier = Modifier.size(32.dp).clip(formeLogo(32.dp)),
            )
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Snapchat", color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                    BadgeExperimental()
                }
                Text(
                    blocage?.ligne ?: etat.texte,
                    color = if (blocage != null) P.danger else P.texte,
                    fontSize = 13.sp,
                )
            }
        }
        Text(
            if (blocage != null) t("Pour vous reconnecter : Jasette sur l'ordinateur, Comptes → Snapchat → Se reconnecter.")
            else t("Se connecte dans Jasette sur l'ordinateur (avertissement, puis web.snapchat.com) ; ce téléphone passe par le serveur."),
            color = P.textePale, fontSize = 13.sp,
        )
    }
}

/** Above an open Snapchat conversation, when stopped: its text (in the UI language). */
@Composable
fun BandeauSnapchat() {
    val b = Snapchat.blocage ?: return
    val f = if (P.retro) forme(0.dp) else forme(12.dp)
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp).clip(f).background(JAUNE).border(1.dp, ENCRE, f)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(b.ligne, color = ENCRE, fontSize = 13.sp)
        Text(t("Reconnectez-vous dans Jasette sur l'ordinateur."), color = ENCRE, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
    }
}
