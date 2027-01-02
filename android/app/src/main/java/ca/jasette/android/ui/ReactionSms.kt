package ca.jasette.android.ui

import android.content.Context
import android.telephony.SmsManager
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import ca.jasette.android.Depot
import ca.jasette.android.Msg
import ca.jasette.android.ReactionsSms
import ca.jasette.android.Service
import ca.jasette.android.gestionnaireSms
import ca.jasette.android.t

internal fun Context.preferencesReactionsSms() = getSharedPreferences("reactions_sms", Context.MODE_PRIVATE)

private data class EnvoiReaction(val cible: Msg, val emoji: String, val texte: String, val parties: Int)

@Composable
internal fun envoiReactionSms(id: String, numero: String?): (Msg, String) -> Unit {
    val contexte = LocalContext.current
    val prefs = remember(contexte) { contexte.preferencesReactionsSms() }
    var demande by remember(id, numero) { mutableStateOf<EnvoiReaction?>(null) }

    fun erreur() {
        Toast.makeText(contexte, t("Impossible d’envoyer cette réaction. Vérifie la conversation et réessaie."), Toast.LENGTH_SHORT).show()
    }

    fun preparer(m: Msg, emoji: String): EnvoiReaction? {
        if (m.conv != id || numero == null || !Depot.estSms(id) || !Depot.pret(Service.GOOGLE) ||
            numero != ReactionsSms.destinataire(Depot.conv(id))) return null
        val fil = ReactionsSms.regrouper(Depot.messages[id].orEmpty())
        if (m.id !in fil.cibles) return null
        val cible = fil.messages.find { it.id == m.id } ?: return null
        if (cible.text != m.text || cible.time != m.time || cible.reactions != m.reactions) return null
        val retrait = cible.reactions.any { it.fromMe && it.emoji == emoji }
        val texte = ReactionsSms.encoder(cible.text, emoji, retrait) ?: return null
        val parties = runCatching {
            gestionnaireSms(contexte, SmsManager.getDefaultSmsSubscriptionId()).divideMessage(texte).size
        }.getOrNull() ?: return null
        return if (parties > 0) EnvoiReaction(cible, emoji, texte, parties) else null
    }

    demande?.let { envoi ->
        var auto by remember(envoi) { mutableStateOf(false) }
        AlertDialog(
            onDismissRequest = { demande = null },
            containerColor = P.menu,
            title = { Text(t("Réaction par SMS") + " · ${envoi.emoji}", color = P.texteFort) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text("$numero · ${envoi.parties} SMS", color = P.texteFort)
                    Text(t("Chaque ajout ou retrait envoie un SMS qui cite le message. Des frais peuvent s’appliquer."), color = P.texte)
                    Text(t("Selon l’application, le destinataire verra la réaction ou le texto ci-dessous."), color = P.texte)
                    Text(envoi.texte, color = P.texteFort)
                    if (envoi.parties == 1) Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(auto, onCheckedChange = { auto = it })
                        Text(t("Ne plus demander pour les réactions d’un seul SMS sur ce téléphone"), color = P.texte)
                    }
                }
            },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    demande = null
                    if (preparer(envoi.cible, envoi.emoji) == envoi) {
                        if (auto) prefs.edit().putBoolean("auto", true).apply()
                        Depot.envoyer(id, envoi.texte, destinataireReactionSms = numero)
                    } else erreur()
                }) { Text(t("Envoyer") + " · ${envoi.parties} SMS", color = P.accent) }
            },
            dismissButton = {
                TextButton(shape = formeBouton, onClick = { demande = null }) { Text(t("Annuler"), color = P.texte) }
            },
        )
    }
    return { m, emoji ->
        val envoi = preparer(m, emoji)
        when {
            envoi == null -> erreur()
            envoi.parties == 1 && prefs.getBoolean("auto", false) ->
                Depot.envoyer(id, envoi.texte, destinataireReactionSms = numero)
            else -> demande = envoi
        }
    }
}
