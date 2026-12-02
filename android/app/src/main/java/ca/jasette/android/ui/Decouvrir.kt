package ca.jasette.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Annuaire
import ca.jasette.android.Depot
import ca.jasette.android.Salon
import ca.jasette.android.Service
import ca.jasette.android.t
import kotlinx.coroutines.delay

/**
 * « Découvrir » (pont-irc/SALONS.md): a service's channel directory. A
 * place picker (`serveurs_salons`: IRC network, Matrix server, XMPP MUC
 * service, Zulip organisation), a search field (`chercher_salons`, 400 ms
 * after the last key, 50 per page, « Plus » for the next), the results
 * with « Rejoindre » / « Ouvrir » / « Quitter », and « Rejoindre par nom ».
 * A channel with a password (`cle_requise`) asks for it and tries again.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun Decouvrir(fermer: () -> Unit, ouvrir: (String) -> Unit, ouvrirEspace: (String) -> Unit) {
    val s = Annuaire.service ?: return
    var texte by rememberSaveable { mutableStateOf("") }
    var parNom by rememberSaveable { mutableStateOf("") }
    var aQuitter by remember { mutableStateOf<Salon?>(null) }
    // Debounced search: the empty query lists the most populated channels.
    LaunchedEffect(texte, Annuaire.lieu) {
        delay(400)
        Annuaire.chercher(texte)
    }
    // Joined: the sheet gives way to the conversation (opened by its `conversation` event).
    LaunchedEffect(Annuaire.aOuvrir) {
        val id = Annuaire.aOuvrir ?: return@LaunchedEffect
        Annuaire.aOuvrir = null
        fermer()
        ouvrir(id)
    }
    ModalBottomSheet(
        onDismissRequest = fermer, containerColor = P.menu,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Column(
            Modifier.fillMaxWidth().imePadding().padding(horizontal = 16.dp).padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                LogoService(s, 28.dp)
                Spacer(Modifier.width(10.dp))
                Text(
                    if (s.rechercheSalons) t("Découvrir des salons") else t("Rejoindre un groupe"),
                    color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 18.sp,
                )
            }
            val lieux = Annuaire.lieux
            if (lieux.size > 1) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (l in lieux) {
                        val choisi = l.id == Annuaire.lieu
                        Text(
                            l.nom.ifEmpty { l.id },
                            color = when {
                                choisi -> P.surAccent
                                l.connecte -> P.texteFort
                                else -> P.textePale
                            },
                            fontSize = 14.sp,
                            modifier = Modifier
                                .let { if (choisi) it.carte(18.dp, fond = P.accentPlein, bord = P.accentPlein) else it.carte(18.dp) }
                                .clickable { Annuaire.lieu = l.id }
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                        )
                    }
                }
            } else if (lieux.size == 1) {
                Text(lieux[0].nom.ifEmpty { lieux[0].id }, color = P.textePale, fontSize = 13.sp)
            }
            if (!s.rechercheSalons) {
                // WhatsApp: no directory, only an invite link.
                Text(
                    t("WhatsApp n'a pas d'annuaire : colle le lien d'invitation d'un groupe ou d'une communauté."),
                    color = P.texte, fontSize = 14.sp,
                )
                Annuaire.erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
            }
            if (s.rechercheSalons) OutlinedTextField(
                texte, { texte = it.take(100) },
                label = { Text(t("Chercher un salon")) },
                singleLine = true,
                shape = formeChamp,
                colors = couleursChamp(),
                modifier = Modifier.fillMaxWidth(),
            )
            if (s.rechercheSalons) Annuaire.erreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
            if (s.rechercheSalons) LazyColumn(Modifier.fillMaxWidth().heightIn(max = 420.dp)) {
                items(Annuaire.resultats, key = { it.id }) { salon ->
                    LigneSalon(
                        s, salon,
                        rejoindre = { Annuaire.rejoindre(id = salon.id) },
                        ouvrirSalon = {
                            val conv = s.prefixe + salon.id
                            fermer()
                            if (Depot.conv(conv) != null) ouvrir(conv) else ouvrirEspace(conv)
                        },
                        quitter = { aQuitter = salon },
                    )
                }
                item {
                    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), horizontalArrangement = Arrangement.Center) {
                        when {
                            Annuaire.cherche -> CircularProgressIndicator(Modifier.size(24.dp), color = P.accent)
                            Annuaire.suivant.isNotEmpty() -> TextButton(onClick = { Annuaire.chercher(texte, plus = true) }) {
                                Text(t("Plus"), color = P.accent)
                            }
                            Annuaire.resultats.isEmpty() && Annuaire.erreur == null && s == Service.TELEGRAM && texte.trim().length < 2 ->
                                Text(t("Tape un nom pour chercher des canaux et groupes publics."), color = P.textePale, fontSize = 14.sp)
                            Annuaire.resultats.isEmpty() && Annuaire.erreur == null ->
                                Text(t("Aucun salon trouvé"), color = P.textePale, fontSize = 14.sp)
                        }
                    }
                    if (Annuaire.partiel) {
                        Text(t("Liste partielle : le serveur n'a pas tout envoyé."), color = P.textePale, fontSize = 12.sp)
                    }
                }
            }
            // A channel known by name (#go-nuts, #salon:matrix.org, salon@conference…, stream),
            // a Telegram @name or t.me link, a WhatsApp invite link.
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    parNom, { parNom = it.trim().take(200) },
                    label = {
                        Text(
                            when (s) {
                                Service.TELEGRAM -> t("Rejoindre par nom ou lien")
                                Service.WHATSAPP -> t("Lien d'invitation")
                                else -> t("Rejoindre par nom")
                            },
                        )
                    },
                    placeholder = { Text(exempleNom(s), color = P.textePale) },
                    singleLine = true,
                    shape = formeChamp,
                    colors = couleursChamp(),
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(8.dp))
                val enCours = "nom:$parNom" in Annuaire.enCours
                if (enCours) {
                    CircularProgressIndicator(Modifier.size(24.dp), color = P.accent)
                } else {
                    TextButton(onClick = { Annuaire.rejoindre(nom = parNom) }, enabled = parNom.isNotEmpty()) {
                        Text(t("Rejoindre"), color = if (parNom.isNotEmpty()) P.accent else P.textePale)
                    }
                }
            }
        }
    }
    // `cle_requise`: the password, then the same join again with it.
    Annuaire.demandeCle?.let { d ->
        var mdp by remember(d) { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { Annuaire.annulerCle() },
            containerColor = P.menu,
            title = { Text(t("Mot de passe du salon"), color = P.texteFort) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(t("%s demande un mot de passe.").replace("%s", d.titre), color = P.texte)
                    OutlinedTextField(
                        mdp, { mdp = it.take(200) },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        shape = formeChamp,
                        colors = couleursChamp(),
                    )
                }
            },
            confirmButton = {
                TextButton(enabled = mdp.isNotEmpty(), onClick = { Annuaire.rejoindre(id = d.id, nom = d.nom, motDePasse = mdp) }) {
                    Text(t("Rejoindre"), color = P.accent)
                }
            },
            dismissButton = { TextButton(onClick = { Annuaire.annulerCle() }) { Text(t("Annuler"), color = P.texte) } },
        )
    }
    aQuitter?.let { salon ->
        ConfirmerQuitter(salon.nom.ifEmpty { salon.id }, flux = s == Service.ZULIP, fermer = { aQuitter = null }) {
            aQuitter = null
            Annuaire.quitter(s.prefixe + salon.id)
        }
    }
}

/** What a channel name looks like in each service. */
private fun exempleNom(s: Service): String = when (s) {
    Service.IRC -> "#salon"
    Service.MATRIX -> "#salon:matrix.org"
    Service.XMPP -> "salon@conference.exemple.org"
    Service.TELEGRAM -> t("@nom ou lien t.me/…")
    Service.WHATSAPP -> t("Lien d'invitation (chat.whatsapp.com/…)")
    else -> t("nom du canal")
}

/** A result: name, topic, members, badges; « Rejoindre », or « Ouvrir » and « Quitter » once joined. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LigneSalon(s: Service, salon: Salon, rejoindre: () -> Unit, ouvrirSalon: () -> Unit, quitter: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                salon.nom.ifEmpty { salon.alias.ifEmpty { salon.id } }, color = P.texteFort, fontWeight = FontWeight.SemiBold,
                maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
            if (salon.alias.isNotEmpty() && salon.alias != salon.nom) {
                Text(salon.alias, color = P.textePale, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (salon.sujet.isNotEmpty()) {
                Text(salon.sujet, color = P.texte, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            val badges = listOfNotNull(
                if (salon.membres >= 0) (if (salon.membres == 1) t("1 membre") else "${salon.membres} ${t("membres")}") else null,
                if (salon.rejoint) t("Rejoint") else null,
                if (salon.besoinCle) "🔑 " + t("Mot de passe") else null,
                if (salon.surInvitation) "✉ " + t("Sur invitation") else null,
            )
            if (badges.isNotEmpty()) Text(badges.joinToString(" · "), color = P.textePale, fontSize = 12.sp)
        }
        Spacer(Modifier.width(8.dp))
        when {
            salon.id in Annuaire.enCours -> CircularProgressIndicator(Modifier.size(22.dp), color = P.accent)
            salon.rejoint -> Column(horizontalAlignment = Alignment.End) {
                TextButton(onClick = ouvrirSalon) { Text(t("Ouvrir"), color = P.accent) }
                TextButton(onClick = quitter) { Text(t("Quitter"), color = P.danger, fontSize = 13.sp) }
            }
            else -> TextButton(onClick = rejoindre) { Text(t("Rejoindre"), color = P.accent) }
        }
    }
}
