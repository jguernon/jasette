package ca.jasette.android.ui

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Telephony
import android.widget.Toast
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import ca.jasette.android.Depot
import ca.jasette.android.EffacementSms
import ca.jasette.android.Msg
import ca.jasette.android.SmsJson
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import ca.jasette.android.Conv
import ca.jasette.android.nomAffiche
import ca.jasette.android.t

// No body, no automatic send. A group or non-phone sender must never open a
// different one-to-one conversation in an app that only reads the first address.
internal fun intentionSms(c: Conv, paquet: String): Intent? {
    val numero = c.number.trim()
    if (c.group || c.large || !numero.matches(Regex("""\+?[0-9][0-9 ().-]*"""))) return null
    return Intent(Intent.ACTION_SENDTO, Uri.fromParts("smsto", numero, null)).setPackage(paquet)
}

private fun ouvrirAppliSms(ctx: Context, c: Conv): Boolean {
    val paquet = runCatching { Telephony.Sms.getDefaultSmsPackage(ctx) }.getOrNull() ?: return false
    if (paquet == ctx.packageName) return false
    val fil = intentionSms(c, paquet)
    if (fil != null && runCatching { ctx.startActivity(fil) }.isSuccess) return true
    return runCatching {
        val accueil = ctx.packageManager.getLaunchIntentForPackage(paquet) ?: return false
        ctx.startActivity(accueil)
    }.isSuccess
}

@Composable
internal fun SuppressionSms(c: Conv, fermer: () -> Unit, masquer: () -> Unit) {
    val ctx = LocalContext.current
    var confirmer by remember(c.id) { mutableStateOf(false) }
    if (confirmer) {
        ConfirmerEffacementSms(c.id, null, fermer)
        return
    }
    AlertDialog(
        onDismissRequest = fermer,
        containerColor = P.menu,
        title = { Text(nomAffiche(c), color = P.texteFort, maxLines = 2) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                if (Depot.roleSms && Depot.estSms(c.id)) {
                    TextButton(shape = formeBouton, onClick = { confirmer = true }) {
                        Text(t("Effacer du téléphone"), color = P.danger)
                    }
                } else {
                    Text(t("Pour effacer les SMS et MMS du téléphone, supprime-les dans ton appli SMS par défaut. La poubelle de Jasette masque seulement la conversation."), color = P.texte)
                    TextButton(shape = formeBouton, onClick = {
                        if (ouvrirAppliSms(ctx, c)) fermer()
                        else Toast.makeText(ctx, t("Impossible d’ouvrir l’appli SMS par défaut. Ouvre-la manuellement."), Toast.LENGTH_LONG).show()
                    }) { Text(t("Ouvrir l’appli SMS"), color = P.accent) }
                    ChoixAppliSms()
                }
                TextButton(shape = formeBouton, onClick = {
                    fermer()
                    masquer()
                }) { Text(t("Masquer dans Jasette"), color = P.danger) }
            }
        },
        confirmButton = { TextButton(shape = formeBouton, onClick = fermer) { Text(t("Annuler"), color = P.texte) } },
    )
}

@Composable
internal fun ConfirmerEffacementSms(conv: String, message: Msg?, fermer: () -> Unit) {
    val ctx = LocalContext.current
    val fil = SmsJson.threadDe(conv) ?: return
    val scope = rememberCoroutineScope()
    var lignes by remember(conv, message) { mutableStateOf<List<EffacementSms.Ligne>?>(null) }
    var attente by remember { mutableStateOf(false) }
    LaunchedEffect(conv, message) {
        lignes = withContext(Dispatchers.IO) {
            runCatching { EffacementSms.selection(ctx, fil, message) }.getOrDefault(emptyList())
        }
    }
    val choix = lignes.orEmpty()
    AlertDialog(
        onDismissRequest = { if (!attente) fermer() },
        containerColor = P.menu,
        title = { Text(t("Effacer du téléphone"), color = P.texteFort) },
        text = {
            val texte = when {
                lignes == null -> t("Chargement…")
                choix.isEmpty() -> t("Aucun message à effacer. Vérifie l’appli SMS par défaut.")
                else -> t("Messages à effacer définitivement de ce téléphone (%d). Les copies des destinataires resteront intactes. Les brouillons et les messages verrouillés ou en cours d’envoi sont conservés.").format(choix.size)
            }
            Text(texte, color = P.texte)
        },
        confirmButton = {
            TextButton(enabled = !attente && Depot.roleSms && choix.isNotEmpty(), onClick = {
                attente = true
                scope.launch {
                    val resultat = withContext(Dispatchers.IO) { runCatching { EffacementSms.supprimer(ctx, fil, choix) } }
                    Depot.apresEffacementSms(conv, if (resultat.isSuccess) choix.map { it.cle }.toSet() else emptySet(),
                        resultat.getOrDefault(false))
                    if (resultat.isFailure) Toast.makeText(ctx, t("Suppression incomplète. Vérifie les messages restants."), Toast.LENGTH_LONG).show()
                    fermer()
                }
            }) { Text(t("Effacer du téléphone"), color = P.danger) }
        },
        dismissButton = { TextButton(enabled = !attente, onClick = fermer) { Text(t("Annuler"), color = P.texte) } },
    )
}
