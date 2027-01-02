package ca.jasette.android.ui

import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import ca.jasette.android.Contacts
import ca.jasette.android.Depot
import ca.jasette.android.PontSms
import ca.jasette.android.t

/**
 * « Utiliser les SMS du téléphone » (Settings, Google Messages card, standalone
 * mode): a short explanation, then the system dialog for SMS,
 * MMS and contacts (the names). Read and send granted: Google
 * Messages switches to the phone's SMS (Depot.utiliserSms, PontSms).
 */
@Composable
fun rememberDemandeSms(): () -> Unit {
    if (!ca.jasette.android.BuildConfig.PONTS) return {}
    val ctx = LocalContext.current
    var expliquer by remember { mutableStateOf(false) }
    // Refused without a system dialog: Android blocks SMS ("restricted
    // settings") for an app installed outside a store. We explain
    // how to allow them, with a button to the app's page.
    var bloque by remember { mutableStateOf(false) }
    val lanceur = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r ->
        val accorde = { p: String -> r[p] ?: (ctx.checkSelfPermission(p) == android.content.pm.PackageManager.PERMISSION_GRANTED) }
        if (r.containsKey(Manifest.permission.READ_CONTACTS)) {
            Contacts.demarrer(ctx)
            Contacts.apresDemande(accorde(Manifest.permission.READ_CONTACTS))
        }
        if (accorde(Manifest.permission.READ_SMS) && accorde(Manifest.permission.SEND_SMS)) {
            Depot.utiliserSms(ctx, true)
        } else {
            bloque = true
        }
    }
    if (expliquer) {
        AlertDialog(
            onDismissRequest = { expliquer = false },
            containerColor = P.menu,
            shape = forme(20.dp),
            title = { Text(t("SMS du téléphone"), color = P.texteFort) },
            text = {
                Text(
                    t("Jasette va lire les SMS et MMS de ce téléphone pour les afficher, et envoyer tes réponses par SMS. Android va demander l'accès aux SMS et aux contacts (pour les noms). Rien ne quitte le téléphone."),
                    color = P.texte,
                )
            },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    expliquer = false
                    lanceur.launch(PontSms.PERMISSIONS)
                }) { Text(t("Continuer"), color = P.accent) }
            },
            dismissButton = {
                TextButton(shape = formeBouton, onClick = { expliquer = false }) { Text(t("Plus tard"), color = P.texteFort) }
            },
        )
    }
    if (bloque) {
        AlertDialog(
            onDismissRequest = { bloque = false },
            containerColor = P.menu,
            shape = forme(20.dp),
            title = { Text(t("Autoriser les SMS"), color = P.texteFort) },
            text = {
                Text(
                    t("Android bloque l'accès aux SMS pour les apps installées hors du Play Store. Dans la page de Jasette qui va s'ouvrir : touche ⋮ (en haut à droite) › « Autoriser les paramètres restreints », puis Autorisations › SMS › Autoriser. Reviens ensuite ici et touche de nouveau « Utiliser les SMS du téléphone »."),
                    color = P.texte,
                )
            },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    bloque = false
                    ctx.startActivity(
                        android.content.Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                            .setData(android.net.Uri.fromParts("package", ctx.packageName, null))
                            .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK),
                    )
                }) { Text(t("Ouvrir les paramètres"), color = P.accent) }
            },
            dismissButton = {
                TextButton(shape = formeBouton, onClick = { bloque = false }) { Text(t("Plus tard"), color = P.texteFort) }
            },
        )
    }
    return { expliquer = true }
}

/** The system picker owns the choice. An activity result alone is never proof. */
@Composable
internal fun ChoixAppliSms() {
    val ctx = LocalContext.current
    val demande = remember(ctx) { ca.jasette.android.RoleSms.demande(ctx) }
    if (demande == null && !Depot.roleSms) return
    var expliquer by remember { mutableStateOf(false) }
    val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        Depot.actualiserRoleSms()
        if (Depot.roleSms && it.values.all { accord -> accord }) Depot.relancerSms()
    }
    fun verifier() {
        Depot.actualiserRoleSms()
        if (!Depot.roleSms) return
        val manquantes = PontSms.PERMISSIONS.filter {
            it != Manifest.permission.READ_CONTACTS &&
                ctx.checkSelfPermission(it) != android.content.pm.PackageManager.PERMISSION_GRANTED
        }
        if (manquantes.isNotEmpty()) permissions.launch(manquantes.toTypedArray())
    }
    val lanceur = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { verifier() }
    fun ouvrir(intent: android.content.Intent) {
        runCatching { lanceur.launch(intent) }.onFailure {
            android.widget.Toast.makeText(ctx, t("Ouvre les applications par défaut dans les paramètres Android."), android.widget.Toast.LENGTH_LONG).show()
        }
    }
    if (Depot.roleSms) {
        Text(t("Jasette est ton appli SMS par défaut."), color = P.texteFort)
        Text(t("Pour utiliser le RCS, choisis Google Messages par défaut et connecte-le à Jasette."), color = P.texte)
        androidx.compose.material3.OutlinedButton(shape = formeBouton, onClick = {
            ouvrir(android.content.Intent(android.provider.Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS))
        }) { Text(t("Changer d’appli SMS")) }
        if (ctx.checkSelfPermission(Manifest.permission.READ_SMS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            TextButton(onClick = { verifier() }) { Text(t("Autoriser les SMS")) }
        }
        Depot.serveur?.let { ChoixRelaisSms(it.adresse) }
        MmsEnAttente()
    } else {
        Button(
            onClick = { expliquer = true },
            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp),
            shape = formeBouton,
            colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
        ) {
            Icon(Icones.forum, contentDescription = null, modifier = Modifier.size(24.dp))
            Spacer(Modifier.width(12.dp))
            Text(
                t("Définir Jasette comme appli SMS par défaut"),
                fontWeight = FontWeight.Bold, textAlign = TextAlign.Center,
            )
        }
    }
    if (expliquer) AvertissementRcs({ expliquer = false }) {
        expliquer = false
        if (demande != null) ouvrir(demande)
    }
}

@Composable
internal fun AvertissementRcs(annuler: () -> Unit, continuer: () -> Unit) {
    AlertDialog(
        onDismissRequest = annuler,
        containerColor = P.menu,
        title = { Text(t("Le RCS ne fonctionnera pas dans ce mode"), color = P.texteFort) },
        text = {
            Text(t("Si tu choisis Jasette par défaut, elle pourra lire, recevoir et supprimer tes SMS et MMS, et en envoyer à une personne à la fois. Des frais peuvent s’appliquer.") +
                "\n\n" + t("Pour garder le RCS dans Jasette, laisse Google Messages comme appli SMS par défaut et connecte-le à Jasette."), color = P.texte)
        },
        confirmButton = { Button(shape = formeBouton, onClick = continuer) { Text(t("Continuer")) } },
        dismissButton = { TextButton(onClick = annuler) { Text(t("Annuler"), color = P.texteFort) } },
    )
}

@Composable
private fun MmsEnAttente() {
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences("mms_attente", android.content.Context.MODE_PRIVATE) }
    fun ids() = prefs.all.filterValues { it is String }.keys.sorted()
    var attente by remember { mutableStateOf(ids()) }
    androidx.compose.runtime.DisposableEffect(prefs) {
        val ecoute = android.content.SharedPreferences.OnSharedPreferenceChangeListener { _, _ -> attente = ids() }
        prefs.registerOnSharedPreferenceChangeListener(ecoute)
        onDispose { prefs.unregisterOnSharedPreferenceChangeListener(ecoute) }
    }
    if (attente.isNotEmpty()) TextButton(onClick = {
        for (id in attente) ctx.sendBroadcast(android.content.Intent(ctx, ca.jasette.android.ResultatMms::class.java)
            .setData(android.net.Uri.parse("jasette-mms://charger/$id")))
    }) { Text(t("Télécharger les MMS en attente (%d)").format(attente.size)) }
}

@Composable
private fun ChoixRelaisSms(adresse: String) {
    var confirmer by remember(adresse) { mutableStateOf(false) }
    val actif = Depot.relaisChoisi
    val statut = when (Depot.etatRelais) {
        "actif" -> t("Relais SMS connecté")
        "indisponible" -> t("Relais SMS indisponible sur ce serveur")
        "occupe" -> t("Un autre téléphone partage déjà ses SMS")
        else -> t("En attente de connexion au relais SMS")
    }
    if (actif) Text("$statut · $adresse", color = P.texte)
    Button(
        modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp), shape = formeBouton,
        colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
        onClick = { if (actif) Depot.reglerRelais(false) else confirmer = true },
    ) {
        Text(if (actif) t("Désactiver le relais SMS") else t("Activer le relais SMS"), fontWeight = FontWeight.Bold)
    }
    if (confirmer) AlertDialog(
        onDismissRequest = { confirmer = false }, containerColor = P.menu,
        title = { Text(t("Activer le relais SMS"), color = P.texteFort) },
        text = {
            Text(adresse + "\n\n" + t("Les appareils jumelés à ce serveur pourront lire et envoyer des SMS et MMS avec ta carte SIM, y compris les codes de vérification, les photos et les vidéos. Des frais peuvent s’appliquer. Le téléphone doit rester connecté."), color = P.texte)
        },
        confirmButton = {
            TextButton(onClick = { confirmer = false; Depot.reglerRelais(true) }) { Text(t("Activer le relais SMS"), color = P.accent) }
        },
        dismissButton = {
            TextButton(onClick = { confirmer = false }) { Text(t("Annuler"), color = P.texte) }
        },
    )
}
