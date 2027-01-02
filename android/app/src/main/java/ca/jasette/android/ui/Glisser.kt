package ca.jasette.android.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxState
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ActionGeste
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.Gestes
import ca.jasette.android.peutArchiver
import ca.jasette.android.refusArchiverSupprimer
import ca.jasette.android.t
import kotlinx.coroutines.launch
import kotlin.math.abs

/** The reply arrow ("reply" from Material Symbols; missing from material-icons-core). */
private val iconeRepondre: ImageVector by lazy {
    ImageVector.Builder("reply", 24.dp, 24.dp, 24f, 24f, autoMirror = true)
        .addPath(addPathNodes("M10,9V5l-7,7 7,7v-4.1c5,0 8.5,1.6 11,5.1 -1,-5 -4,-10 -11,-11z"), fill = SolidColor(Color.Black))
        .build()
}

/** What an action allows for this conversation (otherwise: grayed, message in the bar). */
private fun possible(a: ActionGeste, c: Conv) = when (a) {
    ActionGeste.ARCHIVER -> c.peutArchiver
    else -> true
}

/**
 * A list row that can be swiped right or left, like Gmail:
 * the revealed background takes the color and icon of the action set in
 * Settings → Gestures. A side set to « Rien » doesn't swipe; [actif] false
 * (favorites Reorder mode) disables everything.
 *
 * [annoncer] shows a message in the bottom bar, with « Annuler » if
 * given something to undo.
 */
@Composable
fun RangeeGlissable(
    c: Conv,
    actif: Boolean,
    ouvrir: () -> Unit,
    retiree: (String) -> Unit,
    annoncer: (String, (() -> Unit)?) -> Unit,
    /** True in the Archives view: the gesture always unarchives; elsewhere, it always archives. */
    dansArchives: Boolean = false,
    contenu: @Composable () -> Unit,
) {
    val ctx = LocalContext.current
    remember { Gestes.charger(ctx) }
    val droite = Gestes.droite
    val gauche = Gestes.gauche
    if (!actif || (droite == ActionGeste.RIEN && gauche == ActionGeste.RIEN)) {
        contenu()
        return
    }
    val scope = rememberCoroutineScope()
    val haptique = LocalHapticFeedback.current
    val densite = LocalDensity.current
    // The threshold: a good third of the width, so nothing triggers by accident.
    // No rememberSwipeToDismissBoxState: it is "saveable", and the list
    // restored it in the "swiped" position when the row came back (archived
    // then unarchived): the gesture retriggered on its own, in a loop.
    // A fresh state at each appearance, always at rest.
    val etat = remember(c.id, dansArchives) {
        SwipeToDismissBoxState(SwipeToDismissBoxValue.Settled, densite, positionalThreshold = { it * 0.38f })
    }
    // True only during a real finger gesture (not a restore).
    var aGlisse by remember(c.id, dansArchives) { mutableStateOf(false) }
    LaunchedEffect(etat) {
        snapshotFlow { etat.dismissDirection }.collect { if (it != SwipeToDismissBoxValue.Settled) aGlisse = true }
    }

    // A small buzz when the threshold is crossed (not when going back under it).
    LaunchedEffect(etat) {
        snapshotFlow { etat.targetValue }.collect {
            if (it != SwipeToDismissBoxValue.Settled) haptique.performHapticFeedback(HapticFeedbackType.GestureThresholdActivate)
        }
    }

    fun remettre() {
        scope.launch { etat.reset() }
    }

    var suppressionSms by remember(c.id) { mutableStateOf(false) }
    fun masquer(annonce: String) {
        Marques.effacer(c.id)
        retiree(c.id)
        annoncer(annonce) { Marques.remettre(c.id) }
    }
    if (suppressionSms) SuppressionSms(c, fermer = { suppressionSms = false }) {
        masquer(t("Conversation masquée dans Jasette"))
    }

    fun agir(a: ActionGeste) {
        when (a) {
            ActionGeste.RIEN -> remettre()
            ActionGeste.REPONDRE -> {
                Gestes.clavierPour = c.id
                ouvrir()
                remettre()
            }
            ActionGeste.ARCHIVER -> {
                if (!c.peutArchiver) {
                    annoncer(c.refusArchiverSupprimer ?: "", null)
                } else {
                    val deja = dansArchives
                    Depot.archiver(c.id, !deja)
                    retiree(c.id)
                    annoncer(if (deja) t("Conversation désarchivée") else t("Conversation archivée")) {
                        // Undo: the reverse command.
                        Depot.archiver(c.id, deja)
                    }
                }
                // The row leaves the list; if it stays (refused), it comes back in place.
                remettre()
            }
            // Into Jasette's trash (Réglages > Poubelle), never deleted at the service.
            ActionGeste.SUPPRIMER -> {
                if (Depot.estSms(c.id)) suppressionSms = true
                else masquer(t("Conversation masquée dans Jasette"))
                remettre()
            }
        }
    }

    SwipeToDismissBox(
        state = etat,
        enableDismissFromStartToEnd = droite != ActionGeste.RIEN,
        enableDismissFromEndToStart = gauche != ActionGeste.RIEN,
        onDismiss = { v ->
            if (!aGlisse) { remettre(); return@SwipeToDismissBox }
            aGlisse = false
            when (v) {
                SwipeToDismissBoxValue.StartToEnd -> agir(droite)
                SwipeToDismissBoxValue.EndToStart -> agir(gauche)
                SwipeToDismissBoxValue.Settled -> {}
            }
        },
        backgroundContent = {
            val sens = etat.dismissDirection
            val a = when (sens) {
                SwipeToDismissBoxValue.StartToEnd -> droite
                SwipeToDismissBoxValue.EndToStart -> gauche
                SwipeToDismissBoxValue.Settled -> null
            }
            val decalage = abs(runCatching { etat.requireOffset() }.getOrDefault(0f))
            // The icon grows a bit once the threshold is crossed.
            val echelle by animateFloatAsState(
                if (etat.targetValue != SwipeToDismissBoxValue.Settled) 1.2f else 1f,
                if (P.sec) androidx.compose.animation.core.snap() else androidx.compose.animation.core.spring(), label = "echelle",
            )
            if (a != null && a != ActionGeste.RIEN && decalage > 0f) {
                val debut = sens == SwipeToDismissBoxValue.StartToEnd
                val ok = possible(a, c)
                val (couleur, icone, teinte) = apparence(a, dansArchives, ok)
                val largeur = with(densite) { decalage.toDp() }
                Box(Modifier.fillMaxSize(), contentAlignment = if (debut) Alignment.CenterStart else Alignment.CenterEnd) {
                    // Only the uncovered part is painted (the glass lets things show through).
                    Box(
                        Modifier.fillMaxHeight().width(largeur).padding(vertical = 2.dp).clip(forme(12.dp)).background(couleur),
                        contentAlignment = if (debut) Alignment.CenterStart else Alignment.CenterEnd,
                    ) {
                        Box(
                            Modifier.wrapContentWidth(if (debut) Alignment.Start else Alignment.End, unbounded = true).width(72.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                icone, null, tint = teinte,
                                modifier = Modifier.size(26.dp).graphicsLayer { scaleX = echelle; scaleY = echelle },
                            )
                        }
                    }
                }
            }
        },
    ) {
        contenu()
    }

}

/** An action's background color, icon and its tint; gray if the action is impossible here. */
@Composable
private fun apparence(a: ActionGeste, archivee: Boolean, ok: Boolean): Triple<Color, ImageVector, Color> {
    val gris = if (P.ega) Color(0xFF555555) else Color(0xFF8E8E93)
    return when (a) {
        ActionGeste.REPONDRE -> Triple(P.accentPlein, iconeRepondre, P.surAccent)
        ActionGeste.ARCHIVER -> Triple(
            if (ok) P.succes else gris,
            if (archivee) Icones.desarchiver else Icones.archive,
            // EGA's bright green carries a black icon better.
            if (ok && P.ega) Color.Black else Color.White,
        )
        ActionGeste.SUPPRIMER -> Triple(P.danger, Icons.Filled.Delete, Color.White)
        ActionGeste.RIEN -> Triple(Color.Transparent, Icons.Filled.Close, Color.Transparent)
    }
}

/** The same confirmation as the menu's « Supprimer la conversation ». */
// ---- Settings → Gestures ----

/** Settings → Gestures: the action for each side, four choices per side. */
@Composable
fun ChoixGestes() {
    val ctx = LocalContext.current
    remember { Gestes.charger(ctx) }
    Text(t("Glisser vers la droite"), color = P.textePale, fontSize = 13.sp)
    ChoixUnGeste(Gestes.droite) { Gestes.choisirDroite(it) }
    Text(t("Glisser vers la gauche"), color = P.textePale, fontSize = 13.sp)
    ChoixUnGeste(Gestes.gauche) { Gestes.choisirGauche(it) }
}

@Composable
private fun ChoixUnGeste(choisi: ActionGeste, choisir: (ActionGeste) -> Unit) {
    Groupe {
        Row(Modifier.fillMaxWidth().padding(6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (a in ActionGeste.entries) {
                val actif = a == choisi
                val (couleur, icone, teinte) = if (a == ActionGeste.RIEN) {
                    Triple(P.choisi, Icons.Filled.Close, P.texteFort)
                } else {
                    apparence(a, archivee = false, ok = true)
                }
                Column(
                    Modifier.weight(1f).clip(forme(12.dp))
                        .background(if (actif) P.choisi else Color.Transparent)
                        .clickable { choisir(a) }
                        .padding(vertical = 10.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    // A chip in the revealed background's colors, to recognize the action.
                    Box(
                        Modifier.size(34.dp).clip(formeRonde).background(if (a == ActionGeste.RIEN) Color.Transparent else couleur),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(icone, null, tint = if (a == ActionGeste.RIEN) P.textePale else teinte, modifier = Modifier.size(20.dp))
                    }
                    Text(
                        nomGeste(a), fontSize = 13.sp, textAlign = TextAlign.Center, maxLines = 1,
                        color = if (actif) P.texteFort else P.texte,
                        fontWeight = if (actif) FontWeight.Bold else FontWeight.Normal,
                    )
                }
            }
        }
    }
}

/**
 * Settings → Gestures: the AI's points in a conversation (the ✨ list),
 * explained here rather than in the list itself: right « Fait », left
 * « Plus tard », in the colors they show while swiped.
 */
@Composable
fun GestesPointsIA() {
    Spacer(Modifier.height(4.dp))
    Text(t("Points de l'IA dans une conversation"), color = P.textePale, fontSize = 13.sp)
    Groupe {
        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            val fait = Pair(P.succes, "✓ " + t("Fait"))
            val tard = Pair(P.averti, t("Plus tard") + " 🕒")
            val (droite, gauche) = if (Gestes.iaInverse) tard to fait else fait to tard
            for ((couleur, libelle, sens) in listOf(
                Triple(droite.first, droite.second, t("Glisser vers la droite")),
                Triple(gauche.first, gauche.second, t("Glisser vers la gauche")),
            )) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(
                        libelle, color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.clip(forme(10.dp)).background(couleur).padding(horizontal = 12.dp, vertical = 6.dp),
                    )
                    Text(sens, color = P.texte, fontSize = 14.sp)
                }
            }
            Row(
                Modifier.fillMaxWidth().clip(forme(10.dp)).clickable { Gestes.choisirIaInverse(!Gestes.iaInverse) },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(t("Inverser"), color = P.texteFort, fontSize = 15.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                Interrupteur(Gestes.iaInverse) { Gestes.choisirIaInverse(it) }
            }
            Text(
                t("Pour les points que l'IA retient dans une conversation (si l'IA est activée sur votre serveur). « Plus tard » les cache trois heures."),
                color = P.textePale, fontSize = 12.sp,
            )
        }
    }
}

private fun nomGeste(a: ActionGeste) = when (a) {
    ActionGeste.REPONDRE -> t("Répondre")
    ActionGeste.ARCHIVER -> t("Archiver")
    ActionGeste.SUPPRIMER -> t("Masquer dans Jasette")
    ActionGeste.RIEN -> t("Rien")
}
