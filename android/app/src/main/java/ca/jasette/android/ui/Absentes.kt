package ca.jasette.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.CacheMarques
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.Marques
import ca.jasette.android.Service
import ca.jasette.android.t

/**
 * Marked conversations (Head, favorites, pins) whose conversation
 * isn't loaded in [Depot]: we show them anyway, from
 * [CacheMarques], so a mark never disappears from the screen because
 * its service is off or not ready yet.
 */
enum class Absence {
    /** The service is ready: the conversation is simply outside the loaded list (older). */
    PRETE,
    /** The service is connecting. */
    CHARGEMENT,
    /** The service is disconnected, stopped, or no longer offered by the server. */
    DECONNECTE,
}

/** Why conversation [id] isn't loaded, or null if it is. */
fun absence(id: String): Absence? {
    if (Depot.conv(id) != null) return null
    val s = Service.de(id)
    if (s !in Depot.services) return Absence.DECONNECTE
    return when (Depot.etat(s)) {
        Etat.PRET -> Absence.PRETE
        Etat.DEMARRAGE, Etat.CONNEXION, Etat.RECONNEXION -> Absence.CHARGEMENT
        else -> Absence.DECONNECTE
    }
}

/**
 * Grayed: the service is really disconnected. A connecting service
 * (startup, reconnection) grays nothing: its conversations come from the cache
 * ([ca.jasette.android.CacheConvs] or [CacheMarques]) and are shown normally.
 */
fun Absence?.grise() = this == Absence.DECONNECTE

/** The service isn't there (disconnected or connecting): no thread to request. */
fun Absence?.horsLigne() = this == Absence.CHARGEMENT || this == Absence.DECONNECTE

/** The small hint under an absent conversation, or null (only « déconnecté »). */
fun Absence?.indication(): String? = when (this) {
    Absence.DECONNECTE -> t("déconnecté")
    else -> null
}

/** Is a marked id in the Head, favorites or pins? */
fun estMarquee(id: String) = Marques.estDansHead(id) || Marques.estFavori(id) || Marques.estEpinglee(id)

/**
 * The conversation to show for a marked id: the real one if loaded,
 * otherwise its cached card, otherwise (never seen) a nameless conversation, which
 * the generic avatar and the service logo (deduced from the id's prefix) show.
 */
fun convMarquee(id: String): Conv = Depot.conv(id) ?: CacheMarques.conv(id) ?: Conv(
    id = id, name = "", preview = "", fromMe = false, time = 0, unread = false, group = false, rcs = false,
    color = "", members = emptyList(), readOnly = false, archived = false, e2ee = false, number = "",
)

/** Pinned ones absent from the loaded list (added at the top of the inbox). */
fun epinglesAbsentes(): List<Conv> = Marques.epingles.filter { Depot.conv(it) == null }.map { convMarquee(it) }

/** The filter that grays a photo (zero saturation, slightly faded). */
val filtreGris: ColorFilter by lazy {
    ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })
}

/**
 * The thread of an absent conversation, with no cached message: « <Service>
 * n'est pas connecté » (or is connecting), and a button to Settings → Accounts.
 */
@Composable
fun FilHorsLigne(service: Service, absence: Absence?, reglages: () -> Unit) {
    Column(
        Modifier.fillMaxSize().padding(32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        LogoService(service, 56.dp)
        Spacer(Modifier.size(16.dp))
        Text(
            if (absence == Absence.CHARGEMENT) "${service.court} ${t("se connecte…")}"
            else "${service.court} ${t("n'est pas connecté")}",
            color = P.texteFort, fontSize = 17.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center,
        )
        Spacer(Modifier.size(6.dp))
        Text(
            t("Les messages de cette conversation s'afficheront dès que le service sera connecté."),
            color = P.textePale, fontSize = 14.sp, textAlign = TextAlign.Center,
        )
        Spacer(Modifier.size(20.dp))
        BoutonAccent(t("Réglages → Comptes"), reglages)
    }
}
