package ca.jasette.android.ui

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.t

/** Where the full version (with standalone mode) is downloaded. */
const val ADRESSE_TELECHARGEMENTS = "https://jasette.net/downloads/"

/**
 * Standalone mode in the « play » variant (no embedded bridge,
 * BuildConfig.PONTS false): the option stays visible on the welcome screen
 * and in Settings, but only says where to get the full version, with the
 * link as a tappable capsule (opens the browser, nothing is downloaded here).
 */
@Composable
fun AutonomeIndisponible(modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(
            t("Pour utiliser le mode autonome, sans serveur, vous devez télécharger la version disponible sur jasette.net/downloads"),
            color = P.texte, fontSize = 14.sp,
        )
        CapsuleLien("jasette.net/downloads", ADRESSE_TELECHARGEMENTS)
    }
}

/** A rounded chip with an external-link icon: opens [adresse] in the browser. */
@Composable
fun CapsuleLien(texte: String, adresse: String) {
    val ctx = LocalContext.current
    val forme = RoundedCornerShape(50)
    Row(
        Modifier.clip(forme)
            .background(P.accent.copy(alpha = 0.12f))
            .border(1.dp, P.accent.copy(alpha = 0.45f), forme)
            .clickable(role = Role.Button, onClickLabel = t("Ouvrir")) {
                runCatching {
                    ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(adresse)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                }
            }
            .padding(horizontal = 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(texte, color = P.accent, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
        Spacer(Modifier.width(6.dp))
        Icon(lienExterne, null, tint = P.accent, modifier = Modifier.size(16.dp))
    }
}

/** « open_in_new » (Material Symbols), missing from material-icons-core. */
private val lienExterne: ImageVector by lazy {
    ImageVector.Builder("open_in_new", 24.dp, 24.dp, 24f, 24f)
        .addPath(
            addPathNodes("M19,19H5V5h7V3H5c-1.11,0 -2,0.9 -2,2v14c0,1.1 0.89,2 2,2h14c1.1,0 2,-0.9 2,-2v-7h-2v7zM14,3v2h3.59l-9.83,9.83 1.41,1.41L19,6.41V10h2V3h-7z"),
            fill = SolidColor(Color.Black),
        )
        .build()
}
