package ca.jasette.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.Service
import ca.jasette.android.t

/**
 * Discord login (PROTOCOLE.md §5.4): a QR code to scan with
 * the Discord app on another device (`pair`), or, as a second choice, the account
 * token pasted by hand (`login`). The screen closes on its own once
 * connected.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AssociationDiscord(fini: () -> Unit) {
    var parQr by rememberSaveable { mutableStateOf(false) }
    var jeton by rememberSaveable { mutableStateOf("") }
    val etat = Depot.etatConnexion(Service.DISCORD)
    LaunchedEffect(etat) { if (etat.associe) fini() }

    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = fini) { Icon(Icons.Filled.Close, t("Fermer")) } },
                title = { Text(t("Connecter Discord"), fontWeight = FontWeight.Bold) },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        Column(
            Modifier.fillMaxSize().padding(marges).verticalScroll(rememberScrollState())
                .navigationBarsPadding().imePadding().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Column(Modifier.widthIn(max = 520.dp).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                val lu = Depot.qrLuDiscord
                when {
                    lu != null -> Column(
                        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        CircularProgressIndicator(color = P.accent)
                        Text(
                            t("Code lu. Confirme la connexion sur l'autre appareil, dans Discord.") + if (lu.isNotEmpty()) " ($lu)" else "",
                            color = P.texte, fontSize = 14.sp,
                        )
                    }
                    parQr -> {
                        // EtapeQr sends "pair"; a new "pair" replaces the previous one.
                        EtapeQr(Service.DISCORD)
                        TextButton(shape = formeBouton, onClick = { parQr = false; Depot.deconnecter(Service.DISCORD) }) {
                            Text(t("Recommencer"), color = P.accent)
                        }
                    }
                    etat == Etat.ASSOCIATION || etat == Etat.CONNEXION -> Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) {
                        CircularProgressIndicator(color = P.accent)
                    }
                    else -> Column(
                        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Text(
                            t("Scanne le code QR avec Discord sur un autre appareil, puis confirme. Aucune adresse de serveur à saisir. Retrouve tes messages privés dans Conversations et les salons accessibles dans Groupes."),
                            color = P.texte, fontSize = 14.sp,
                        )
                        Button(
                            onClick = { parQr = true },
                            shape = formeBouton,
                            colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                        ) { Text(t("Se connecter avec un code QR")) }
                        Text(
                            t("Option avancée pour un jeton de session déjà disponible. Discord ne fournit pas de jeton personnel dans ses réglages. Ce secret donne accès au compte. Ne le partagez jamais. Les jetons de bot ne sont pas compatibles."),
                            color = P.texte, fontSize = 14.sp,
                        )
                        OutlinedTextField(
                            jeton, { jeton = it.trim().trim('"').take(200) },
                            label = { Text(t("Jeton Discord")) },
                            singleLine = true,
                            visualTransformation = PasswordVisualTransformation(),
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                            shape = formeChamp,
                            colors = couleursChamp(),
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Button(
                            onClick = {
                                Depot.discordJeton(jeton)
                                jeton = ""
                            },
                            enabled = jeton.length >= 50 && jeton.none { it.isWhitespace() },
                            shape = formeBouton,
                            colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                        ) { Text(t("Se connecter")) }
                    }
                }
                Text(
                    t("Discord n'autorise pas officiellement les clients tiers : utilise Jasette à tes risques. Jasette n'agit que sur tes actions."),
                    color = P.textePale, fontSize = 12.sp,
                )
                Depot.erreur?.let { Text(it, color = P.danger, fontSize = 14.sp) }
            }
        }
    }
}
