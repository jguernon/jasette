package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import android.content.Intent
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import kotlin.math.roundToInt
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.alpha
import androidx.compose.foundation.border
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Etat
import ca.jasette.android.PontService
import ca.jasette.android.Service
import ca.jasette.android.Langue
import ca.jasette.android.t
import androidx.compose.foundation.layout.imePadding
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.filled.Phone
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Edit
import androidx.compose.runtime.key

/**
 * The Settings sections, in the desktop's order (`enum Section` in
 * src/main.rs), plus « Conversations », Android-specific: the tile's
 * color (and its EGA equivalent, like the desktop's `ega_fond`).
 */
enum class SectionReglages(val nom: String, val couleur: Long, val couleurEga: Long) {
    COMPTES("Comptes", 0x8b5cf6, 0xaa00aa),
    NOTIFICATIONS("Notifications", 0x16a34a, 0x00aa00),
    SONS("Sons", 0xf59e0b, 0xaa5500),
    QUOI_DE_NEUF("Quoi de neuf", 0x06b6d4, 0x00aaaa),
    APPARENCE("Apparence", 0xec4899, 0xaa00aa),
    CONVERSATIONS("Conversations", 0x14b8a6, 0x00aaaa),
    SERVEUR("Serveur Jasette", 0x8b5cf6, 0xaa00aa),
    PRIVE("Liste privée", 0xf59e0b, 0xaa5500),
    SPAM("Spam", 0xef4444, 0xaa0000),
    POUBELLE("Poubelle", 0x64748b, 0x555555),
    LANGUE("Langue", 0x0ea5e9, 0x00aaaa),
    APROPOS("À propos", 0x64748b, 0x555555),
}

private fun iconeSection(s: SectionReglages): androidx.compose.ui.graphics.vector.ImageVector = when (s) {
    SectionReglages.COMPTES -> Icones.arobase
    SectionReglages.NOTIFICATIONS -> Icons.Filled.Notifications
    SectionReglages.SONS -> Icones.volume
    SectionReglages.QUOI_DE_NEUF -> Icons.Filled.Edit
    SectionReglages.APPARENCE -> Icones.palette
    SectionReglages.CONVERSATIONS -> Icones.forum
    SectionReglages.SERVEUR -> Icones.serveur
    SectionReglages.PRIVE -> Icons.Filled.Lock
    SectionReglages.SPAM -> Icones.spam
    SectionReglages.POUBELLE -> Icones.poubelle
    SectionReglages.LANGUE -> Icones.langue
    SectionReglages.APROPOS -> Icons.Filled.Info
}

/** The small summary to the right of a section (« 8 connectés », the version…), or null. */
private fun resumeSection(s: SectionReglages): String? = when (s) {
    SectionReglages.COMPTES -> Depot.services.count { Depot.etat(it).associe }.let { n ->
        if (n == 1) t("1 connecté") else "$n ${t("connectés")}"
    }
    SectionReglages.SONS -> ca.jasette.android.Sons.JEUX.firstOrNull { it.first == ca.jasette.android.Marques.sonsConversation }
        ?.let { t(it.second) }
    SectionReglages.QUOI_DE_NEUF -> if (ca.jasette.android.Musique.actifIci()) t("Spotify") else null
    SectionReglages.CONVERSATIONS -> ca.jasette.android.Marques.cacherApresJours.takeIf { it > 0 }?.let { nomCacherApres(it) }
    SectionReglages.SERVEUR -> Depot.serveur?.adresse ?: if (Depot.autonomePossible) t("Sur cet appareil") else t("Aucun serveur jumelé")
    SectionReglages.LANGUE -> when (Langue.choix) {
        "fr" -> "Français"
        "en" -> "English"
        else -> t("Automatique")
    }
    SectionReglages.APROPOS -> ca.jasette.android.MiseAJour.nomInstalle.takeIf { it.isNotEmpty() }
    SectionReglages.SPAM -> ca.jasette.android.Spam.liste.size.takeIf { it > 0 }?.toString()
    SectionReglages.POUBELLE -> ca.jasette.android.dansLaPoubelle(ca.jasette.android.Marques.poubelle) { ca.jasette.android.Marques.derniereDe(it) }.size.takeIf { it > 0 }?.toString()
    else -> null
}

/**
 * The settings, in sections as on desktop: first the list of sections
 * (icon and color, a summary on the right), a tap opens the section's
 * page (arrow or back gesture: the list). On a large screen with two
 * panes ([Marques.deuxVolets]): the list on the left, the section on the right.
 * [section]: the open section (null: the list), kept by [App] to
 * survive a login screen; a banner or an offline thread put
 * Accounts there directly. [choisir] changes it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Reglages(
    retour: () -> Unit,
    connecter: (Service, String) -> Unit,
    serveur: () -> Unit,
    section: SectionReglages? = null,
    choisir: (SectionReglages?) -> Unit = {},
    /** Opens a conversation (the Spam folder). */
    ouvrirConv: (String) -> Unit = {},
) {
    val largeur = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp
    val volets = largeur >= LARGEUR_RAIL && ca.jasette.android.Marques.deuxVolets
    // « Serveur Jasette » has its own screen (also opened from the welcome screen).
    fun ouvrir(s: SectionReglages) {
        if (s == SectionReglages.SERVEUR) serveur() else choisir(s)
    }
    // Phone: back from a section returns to the section list.
    BackHandler(enabled = !volets && section != null) { choisir(null) }
    val dansSection = !volets && section != null
    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = {
                    IconButton(onClick = { if (dansSection) choisir(null) else retour() }) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, t("Retour"))
                    }
                },
                title = { Text(if (dansSection) t(section.nom) else t("Réglages"), fontWeight = FontWeight.Bold) },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        if (volets) {
            // Two panes: the chosen section (Accounts by default) on the right.
            val montree = section ?: SectionReglages.COMPTES
            Row(Modifier.fillMaxSize().padding(marges)) {
                Column(
                    Modifier.width(320.dp).fillMaxHeight().defilementAvecOmbre().navigationBarsPadding()
                        .padding(16.dp),
                ) {
                    ListeSections(choisie = montree, chevrons = false, ouvrir = ::ouvrir)
                }
                androidx.compose.material3.VerticalDivider(color = P.traitFin)
                key(montree) {
                    PageSection(montree, Modifier.weight(1f).fillMaxHeight(), connecter, serveur, ouvrirConv)
                }
            }
        } else if (section != null) {
            key(section) { PageSection(section, Modifier.fillMaxSize().padding(marges), connecter, serveur, ouvrirConv) }
        } else {
            Column(
                Modifier.fillMaxSize().padding(marges).defilementAvecOmbre().navigationBarsPadding()
                    .padding(16.dp),
            ) {
                ListeSections(choisie = null, chevrons = true, ouvrir = ::ouvrir)
            }
        }
    }
}

/** The section list: a colored tile with its icon, the name, the summary. */
@Composable
private fun ListeSections(choisie: SectionReglages?, chevrons: Boolean, ouvrir: (SectionReglages) -> Unit) {
    Groupe {
        SectionReglages.entries.forEachIndexed { i, s ->
            if (i > 0) androidx.compose.material3.HorizontalDivider(Modifier.padding(start = 60.dp), color = P.traitFin)
            Row(
                Modifier.fillMaxWidth()
                    .let { if (s == choisie) it.background(P.choisi) else it }
                    .clickable { ouvrir(s) }
                    .padding(horizontal = 14.dp, vertical = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier.size(32.dp).clip(forme(9.dp)).background(couleur(if (P.ega) s.couleurEga else s.couleur)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(iconeSection(s), null, tint = androidx.compose.ui.graphics.Color.White, modifier = Modifier.size(19.dp))
                }
                Spacer(Modifier.width(14.dp))
                // The title always keeps a single line; the summary takes the
                // remaining space and is cut (…) if needed.
                Text(
                    t(s.nom), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                    maxLines = 1, softWrap = false,
                )
                Spacer(Modifier.width(10.dp))
                Text(
                    resumeSection(s) ?: "", color = P.textePale, fontSize = 13.sp, maxLines = 1,
                    overflow = TextOverflow.Ellipsis, textAlign = androidx.compose.ui.text.style.TextAlign.End,
                    modifier = Modifier.weight(1f),
                )
                if (chevrons || s == SectionReglages.SERVEUR) {
                    Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = P.textePale)
                }
            }
        }
    }
}

/** A section's page: its settings, on their own scroll. */
@Composable
private fun PageSection(
    s: SectionReglages,
    modifier: Modifier,
    connecter: (Service, String) -> Unit,
    serveur: () -> Unit,
    ouvrirConv: (String) -> Unit,
) {
    Column(
        modifier.defilementAvecOmbre().navigationBarsPadding().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        when (s) {
            SectionReglages.COMPTES -> SectionComptes(connecter)
            SectionReglages.NOTIFICATIONS -> SectionNotifications()
            SectionReglages.SONS -> {
                ChoixSons()
                CurseurVolume()
            }
            SectionReglages.QUOI_DE_NEUF -> SectionQuoiDeNeuf()
            SectionReglages.APPARENCE -> {
                ChoixTheme()
                ChoixTeinte()
                ChoixGrilleHead()
                ChoixBordureWidget()
                ChoixTailleMessages()
                ChoixHeures()
                ChoixPastilles()
                ChoixApercus()
                ChoixContacts()
                ChoixVolets()
                Spacer(Modifier.height(4.dp))
                Titre(t("Icône de l'app"))
                ChoixIcone()
            }
            SectionReglages.CONVERSATIONS -> {
                ChoixGarderArchives()
                ChoixCacherApres()
                ChoixPresence()
                Spacer(Modifier.height(4.dp))
                Titre(t("Gestes"))
                ChoixGestes()
                GestesPointsIA()
            }
            SectionReglages.SERVEUR -> {
                val cfg = Depot.serveur
                Groupe {
                    ChoixRangee(
                        icone = Icons.Filled.Home,
                        titre = if (cfg != null || !Depot.autonomePossible) t("Utiliser mon serveur Jasette") else t("Sur cet appareil"),
                        detail = when {
                            cfg != null -> cfg.adresse
                            Depot.autonomePossible -> t("Jasette se connecte à chaque service.")
                            else -> t("Aucun serveur jumelé")
                        },
                        actif = false,
                        chevron = true,
                        onClick = serveur,
                    )
                }
            }
            SectionReglages.PRIVE -> ReglagesPrive()
            SectionReglages.SPAM -> SectionSpam(ouvrirConv)
            SectionReglages.POUBELLE -> SectionPoubelle()
            SectionReglages.LANGUE -> ChoixLangue()
            SectionReglages.APROPOS -> AProposMiseAJour()
        }
    }
}

@Composable
private fun Titre(texte: String) {
    Text(texte, color = P.texte, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
}

/** Settings → Accounts: the services (or the server card), then those shown in the inbox. */
@Composable
private fun SectionComptes(connecter: (Service, String) -> Unit) {
    val ctx = LocalContext.current
    val demanderSms = rememberDemandeSms()
    ChoixAppliSms()
    val cfg = Depot.serveur
    // A login that failed: said first, above the accounts (there can be twenty cards).
    Depot.erreur?.let { e ->
        Row(
            Modifier.fillMaxWidth().carte(14.dp, fond = P.danger.copy(alpha = 0.12f), bord = P.danger.copy(alpha = 0.5f)).padding(start = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(e, color = P.danger, fontSize = 14.sp, modifier = Modifier.weight(1f).padding(vertical = 10.dp))
            IconButton(onClick = { Depot.erreur = null }) { Icon(androidx.compose.material.icons.Icons.Filled.Close, t("Fermer"), tint = P.danger) }
        }
    }
    if (cfg != null) {
        // Client mode: services connect on the server, not here.
        CarteServeur(cfg.adresse)
        Depot.emoji?.let { e -> BandeauEmoji(e) }
        if (Depot.besoinNip) Nip()
        // Matrix and IRC on the server: the recovery key and the networks go through it.
        if (Service.MATRIX in Depot.services && Depot.etat(Service.MATRIX).associe && ca.jasette.android.Ouverts.matrixBesoinCle) CleMatrix()
        for (s in Depot.services) if (Depot.etat(s).associe && !(s == Service.GOOGLE && Depot.smsActif)) ComptesService(s, connecter)
        if (Service.IRC in Depot.services && ca.jasette.android.Ouverts.reseaux.isNotEmpty()) {
            ReseauxIrc(ajouter = { connecter(Service.IRC, "reseau") }, modifier = { connecter(Service.IRC, "reseau:$it") })
        }
        // Snapchat (experimental): its state and stop text; it logs in on the computer.
        if (Service.SNAPCHAT in Depot.services) CarteSnapchat()
    } else {
        // The « play » variant without a server: nothing runs on this device.
        if (!Depot.autonomePossible && !Depot.smsActif) AutonomeIndisponible(Modifier.carte(16.dp).padding(16.dp))
        // On this device: the bridges embedded in the APK (WhatsApp, Signal
        // and X only if their bridge was compiled, see Depot.services).
        for (s in Depot.services) {
            // Google Messages, standalone mode: or else the phone's SMS (PontSms).
            val noteSms = if (s == Service.GOOGLE && (Depot.smsActif || !Depot.etat(s).associe)) {
                t("SMS et MMS de cet appareil, sans compte Google. Les messages RCS (chat) restent dans l'app Messages.")
            } else {
                null
            }
            Carte(s, noteSms) {
                if (s == Service.GOOGLE && Depot.roleSms) return@Carte
                val etat = Depot.etat(s)
                if (etat.associe || etat == Etat.ASSOCIATION) {
                    if (Ouverts.profils(s).isEmpty()) OutlinedButton(shape = formeBouton, onClick = { Depot.deconnecter(s) }) { Text(t("Déconnecter"), color = P.danger) }
                } else {
                    when (s) {
                        Service.GOOGLE -> {
                            BoutonAccent(t("Se connecter")) {
                                // SMS was chosen (access since revoked): back to the Google bridge.
                                if (Depot.modeSms) Depot.utiliserSms(ctx, false)
                                connecter(s, "google")
                            }
                            OutlinedButton(shape = formeBouton, onClick = demanderSms) { Text(t("Utiliser les SMS du téléphone")) }
                        }
                        Service.MESSENGER -> {
                            BoutonAccent(t("Avec Messenger")) { connecter(s, "messenger") }
                            OutlinedButton(shape = formeBouton, onClick = { connecter(s, "facebook") }) { Text(t("Avec Facebook")) }
                        }
                        Service.INSTAGRAM -> BoutonAccent(t("Se connecter")) { connecter(s, "instagram") }
                        // Threads: the threads.com web window (Connexion.kt).
                        Service.THREADS -> {
                            Text(t("Meta peut limiter ou bloquer le compte Threads, et le compte Instagram lié. À vos risques."), color = P.textePale, fontSize = 13.sp)
                            BoutonAccent(t("Se connecter")) { connecter(s, "threads") }
                        }
                        // WhatsApp: by phone number (default) or QR code (Association.kt).
                        Service.WHATSAPP -> {
                            BoutonAccent(t("Avec un numéro de téléphone")) { connecter(s, "telephone") }
                            OutlinedButton(shape = formeBouton, onClick = { connecter(s, "qr") }) { Text(t("Code QR")) }
                        }
                        Service.SIGNAL -> BoutonAccent(t("Lier avec un code QR")) { connecter(s, "qr") }
                        // X: the x.com web window, then the X Chat code (Connexion.kt).
                        Service.X -> BoutonAccent(t("Se connecter")) { connecter(s, "x") }
                        // Telegram: number and code, or QR code (Telegram.kt).
                        Service.TELEGRAM -> BoutonAccent(t("Se connecter")) { connecter(s, "") }
                        // Bluesky: handle and app password (Bluesky.kt).
                        Service.BLUESKY -> BoutonAccent(t("Se connecter")) { connecter(s, "") }
                        // Discord: QR code or token (Discord.kt).
                        Service.DISCORD -> BoutonAccent(t("Connecter Discord")) { connecter(s, "") }
                        // Reddit: the reddit.com web window (Connexion.kt).
                        Service.REDDIT -> BoutonAccent(t("Se connecter")) { connecter(s, "reddit") }
                        // TikTok (experimental): the tiktok.com web window, the risk said first.
                        Service.TIKTOK -> Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Text(
                                t("TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À tes risques."),
                                color = P.textePale, fontSize = 13.sp,
                            )
                            BoutonAccent(t("Se connecter")) { connecter(s, "tiktok") }
                        }
                        // LinkedIn: the linkedin.com web window (Connexion.kt).
                        Service.LINKEDIN -> BoutonAccent(t("Se connecter")) { connecter(s, "linkedin") }
                        // iMessage: signed in on the Mac running its Jasette server, nothing to do here.
                        Service.IMESSAGE -> Text(t("Se connecte sur le serveur Jasette qui l'offre."), color = P.textePale, fontSize = 13.sp)
                        // Snapchat (experimental): server-only, its login happens on the computer.
                        Service.SNAPCHAT -> Text(t("Nécessite un serveur Jasette"), color = P.textePale, fontSize = 13.sp)
                        // Claude: written by the MCP connection of a Jasette server, no login.
                        Service.CLAUDE -> Text(t("Nécessite un serveur Jasette"), color = P.textePale, fontSize = 13.sp)
                        // Slack: the app.slack.com web window, several workspaces (Connexion.kt).
                        Service.SLACK -> BoutonAccent(t("Se connecter")) { connecter(s, "slack") }
                        // GroupMe: the web.groupme.com window, or a token from dev.groupme.com (Ouverts.kt).
                        Service.GROUPME -> {
                            BoutonAccent(t("Se connecter")) { connecter(s, "groupme") }
                            OutlinedButton(shape = formeBouton, onClick = { connecter(s, "jeton") }) { Text(t("Coller un jeton")) }
                        }
                        // IRC, Matrix, Mastodon, XMPP, Zulip: their forms (ui/Ouverts.kt).
                        Service.IRC, Service.MATRIX, Service.MASTODON, Service.XMPP, Service.ZULIP ->
                            BoutonAccent(t("Se connecter")) { connecter(s, "") }
                    }
                }
            }
            if (Depot.etat(s).associe) ComptesService(s, connecter)
            if (s == Service.GOOGLE) Depot.emoji?.let { e -> BandeauEmoji(e) }
            if (s == Service.MESSENGER && Depot.besoinNip) Nip()
            // Telegram not connected yet: its application (api_id, api_hash).
            if (s == Service.TELEGRAM && !Depot.etat(s).associe) ApiTelegram()
            if (s == Service.IRC && (Depot.etat(s).associe || ca.jasette.android.Ouverts.reseaux.isNotEmpty())) {
                ReseauxIrc(ajouter = { connecter(s, "reseau") }, modifier = { connecter(s, "reseau:$it") })
            }
            if (s == Service.MATRIX && Depot.etat(s).associe && ca.jasette.android.Ouverts.matrixBesoinCle) CleMatrix()
        }
    }
    ServicesDansLaBoite()
    RegrouperAutomatiquement()
    // Stories come from Messenger (Facebook) and Instagram: only when one of them is served.
    if (Service.MESSENGER in Depot.services || Service.INSTAGRAM in Depot.services) ChoixStories()
}

/**
 * Settings → Accounts: « Afficher les stories Facebook et Instagram » (unchecked
 * by default; `stories` mark, shared by the Jasette server if there is
 * one, PROTOCOLE.md §5.15). Unchecked, no story requests. Below, what a
 * service is missing (`indispo`), if relevant.
 */
@Composable
private fun ChoixStories() {
    val oui = ca.jasette.android.Marques.stories
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ca.jasette.android.Marques.choisirStories(!oui) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(t("Afficher les stories Facebook et Instagram"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                Text(
                    t("Un cercle autour de l'avatar d'un contact qui a une story ; le toucher l'ouvre dans l'app ou le navigateur."),
                    color = P.textePale, fontSize = 13.sp,
                )
                if (oui) for ((s, raison) in ca.jasette.android.Stories.indispo) {
                    Text("${s.titre} : ${t(raison)}", color = P.averti, fontSize = 13.sp)
                }
            }
            Spacer(Modifier.width(12.dp))
            Interrupteur(oui) { ca.jasette.android.Marques.choisirStories(it) }
        }
    }
}

@Composable
private fun PastilleConnexionsIa() {
    val etat = Depot.etat(Service.CLAUDE)
    var sessions by remember(Depot.serveur, etat) { mutableStateOf<List<String>?>(null) }
    LaunchedEffect(Depot.serveur, etat) {
        if (etat != Etat.PRET) return@LaunchedEffect
        while (true) {
            val connexion = Depot.connexionServeur()
            sessions = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                runCatching { connexion?.assistantsMcp() }.getOrNull()
            }
            kotlinx.coroutines.delay(15_000)
        }
    }
    val nombre = sessions?.count { it.isNotBlank() } ?: return
    if (nombre > 0) Pastille(nombre.toString())
}

/**
 * Settings → Accounts → « Dans la boîte de réception »: the hidden services
 * and their order ([ServicesCaches]; the only place on Android since
 * the Groups tab, and the same section as desktop). Hidden services are
 * device-specific; the order is shared (`ordre_services` mark).
 */
@Composable
private fun ServicesDansLaBoite() {
    val liste = servicesConnectes()
    if (liste.isEmpty()) return
    val ctx = LocalContext.current
    Spacer(Modifier.height(4.dp))
    Titre(t("Dans la boîte de réception"))
    Groupe {
        for ((i, s) in liste.withIndex()) {
            val montre = !ServicesCaches.cache(s)
            Row(
                Modifier.fillMaxWidth().clickable { ServicesCaches.montrer(ctx, s, !montre) }
                    .padding(start = 16.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        LogoTuile(s, 30.dp, gris = !montre)
                        Spacer(Modifier.width(14.dp))
                        Text(if (Ouverts.profils(s).isEmpty()) nomCompte(s) else s.court,
                            color = if (montre) P.texteFort else P.textePale, fontWeight = FontWeight.SemiBold)
                        if (s == Service.CLAUDE) {
                            Spacer(Modifier.width(6.dp))
                            PastilleConnexionsIa()
                        }
                    }
                    for (profil in Ouverts.profils(s)) {
                        Text(profil.libelle, modifier = Modifier.padding(start = 44.dp), fontSize = 13.sp,
                            color = if (montre) P.texte else P.textePale, maxLines = 2, overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis)
                    }
                }
                // Move up or down one step (like favorites in Reorder
                // mode): the order applies everywhere services are listed.
                val haut = i > 0
                val bas = i < liste.size - 1
                IconButton(onClick = { ServicesCaches.echanger(s, liste[i - 1]) }, enabled = haut) {
                    Icon(Icons.Filled.KeyboardArrowUp, t("Monter"), tint = if (haut) P.texteFort else P.choisi)
                }
                IconButton(onClick = { ServicesCaches.echanger(s, liste[i + 1]) }, enabled = bas) {
                    Icon(Icons.Filled.KeyboardArrowDown, t("Descendre"), tint = if (bas) P.texteFort else P.choisi)
                }
                androidx.compose.material3.Checkbox(
                    checked = montre,
                    onCheckedChange = { ServicesCaches.montrer(ctx, s, it) },
                    colors = androidx.compose.material3.CheckboxDefaults.colors(
                        checkedColor = P.accent, uncheckedColor = P.textePale, checkmarkColor = P.surAccent,
                    ),
                )
            }
        }
    }
    Text(
        t("Les services décochés sont cachés de la boîte de réception, des Head et des favoris. Rien n'est oublié : recochez-les pour les retrouver."),
        color = P.textePale, fontSize = 12.sp,
    )
}

/**
 * Settings → Accounts → « Regrouper automatiquement »: five boxes (Codes,
 * Promotions, Appointments, Money, Reviews), unchecked by default, device-specific
 * ([ca.jasette.android.RegroupementAuto]).
 */
@Composable
private fun RegrouperAutomatiquement() {
    val ctx = LocalContext.current
    Spacer(Modifier.height(4.dp))
    Titre(t("Regrouper automatiquement"))
    Groupe {
        for (g in ca.jasette.android.GroupeAuto.entries) {
            val texte = t(g.nomLong)
            val precision = g.precision?.let { t(it) }
            val coche = ca.jasette.android.RegroupementAuto.actif(g)
            Row(
                Modifier.fillMaxWidth().clickable { ca.jasette.android.RegroupementAuto.choisir(ctx, g, !coche) }
                    .padding(start = 16.dp, end = 8.dp, top = 4.dp, bottom = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                AvatarGroupe(g, 28.dp)
                Spacer(Modifier.width(12.dp))
                // The detail in parentheses goes on a second, smaller line.
                Column(Modifier.weight(1f)) {
                    Text(texte, color = P.texteFort, fontWeight = FontWeight.SemiBold)
                    if (precision != null) Text("($precision)", color = P.textePale, fontSize = 12.sp)
                }
                androidx.compose.material3.Checkbox(
                    checked = coche,
                    onCheckedChange = { ca.jasette.android.RegroupementAuto.choisir(ctx, g, it) },
                    colors = androidx.compose.material3.CheckboxDefaults.colors(
                        checkedColor = P.accent, uncheckedColor = P.textePale, checkmarkColor = P.surAccent,
                    ),
                )
            }
        }
    }
    Text(
        t("Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés."),
        color = P.textePale, fontSize = 12.sp,
    )
}

/**
 * Settings → Notifications: Android handles them itself (channels, sounds,
 * bubbles); a button opens Jasette's page in the system settings.
 */
@Composable
private fun SectionNotifications() {
    val ctx = LocalContext.current
    Groupe {
        ChoixRangee(
            icone = Icons.Filled.Notifications,
            titre = t("Notifications d'Android"),
            detail = t("Sons, vibrations, bulles et notifications sur l'écran verrouillé se règlent dans Android."),
            actif = false,
            chevron = true,
        ) {
            val intent = Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, ctx.packageName)
            try {
                ctx.startActivity(intent)
            } catch (_: Exception) {
            }
        }
    }
}

@Composable
private fun BandeauEmoji(e: String) {
    Bandeau(P.accent) {
        Text(e, fontSize = 40.sp)
        Spacer(Modifier.width(12.dp))
        Text(t("Touche cet emoji dans Google Messages sur ton téléphone"), color = P.texteFort)
    }
}

/** Client mode: instead of the services, the server card. */
@Composable
private fun CarteServeur(adresse: String) {
    var details by rememberSaveable { mutableStateOf(false) }
    // The summary's clock: the 30 s of a reconnection, the 10 s of a server outage.
    var maintenant by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            kotlinx.coroutines.delay(1000)
            maintenant = System.currentTimeMillis()
        }
    }
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Filled.Home, null, tint = P.accent, modifier = Modifier.size(32.dp))
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    "${t("Votre serveur")}${t(" : ")}$adresse",
                    color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp,
                )
            }
        }
        // Instead of each service's state: one line if all is well,
        // otherwise one per service in trouble (see resumeServices).
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            for ((texte, couleur, ok) in resumeServices(maintenant)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (ok != null) {
                        Icon(if (ok) Icons.Filled.Check else Icons.Filled.Warning, null, tint = couleur, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                    }
                    Text(texte, color = couleur, fontSize = 14.sp)
                }
            }
        }
        // « Détails »: the old full list, collapsed by default.
        Row(
            Modifier.clip(RoundedCornerShape(6.dp)).clickable { details = !details }.padding(vertical = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(t("Détails"), color = P.textePale, fontSize = 13.sp)
            Icon(
                if (details) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                null, tint = P.textePale, modifier = Modifier.size(16.dp),
            )
        }
        if (details) {
            // Narrow screen (folded Fold): the service on one line, the state and account on the next.
            val etroit = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp < 600
            for (s in Depot.services) {
                val etat = Depot.etat(s)
                // WhatsApp, Signal and X pair from Jasette on the computer (QR, code, cookies).
                val aConnecter = s.serveurSeulement && (etat == Etat.NON_ASSOCIE || etat == Etat.ASSOCIATION)
                Row(verticalAlignment = if (etroit) Alignment.Top else Alignment.CenterVertically) {
                    PastilleEtat(etat, Modifier.padding(top = if (etroit) (6.dp - (taillePastilleEtat - 8.dp) / 2).coerceAtLeast(1.dp) else 0.dp))
                    Spacer(Modifier.width(8.dp))
                    val nom = compteVisible(s, Depot.compte(s)?.takeIf { etat.associe })
                    if (etroit) {
                        Column {
                            Text(nomCompte(s), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                            Text(listOfNotNull(etat.texte, nom).joinToString(" · "), color = P.texte, fontSize = 13.sp)
                            if (aConnecter) Text(t("Connecte-le depuis Jasette sur ton ordinateur"), color = P.textePale, fontSize = 12.sp)
                        }
                    } else {
                        Column {
                            Text("${nomCompte(s)}${t(" : ")}${etat.texte}${nom?.let { " · $it" } ?: ""}", color = P.texte, fontSize = 13.sp)
                            if (aConnecter) Text(t("Connecte-le depuis Jasette sur ton ordinateur"), color = P.textePale, fontSize = 12.sp)
                        }
                    }
                }
            }
            Text(t("Les services se connectent et se déconnectent sur le serveur."), color = P.textePale, fontSize = 12.sp)
        }
    }
}

/**
 * The summary of the server's services: (text, color, success); success
 * null for a neutral line. Only services seen connected count
 * (Depot.connus: in this session, or whose conversations are kept
 * in cache), offered by the server and not hidden: a never-paired service
 * is not a problem. A (re)connection only is one after 30 s.
 */
@Composable
private fun resumeServices(maintenant: Long): List<Triple<String, androidx.compose.ui.graphics.Color, Boolean?>> {
    val coupe = Depot.serveurCoupeDepuis
    if (coupe > 0 && maintenant - coupe >= 10_000) return listOf(Triple(t("Serveur Jasette injoignable"), P.danger, false))
    val soucis = ArrayList<Triple<String, androidx.compose.ui.graphics.Color, Boolean?>>()
    var enCours = false
    for (s in Depot.services) {
        // Snapchat stopped (locked, log in again, unavailable): its own text.
        if (s == Service.SNAPCHAT && !ServicesCaches.cache(s)) ca.jasette.android.Snapchat.blocage?.let {
            soucis += Triple("Snapchat : ${it.ligne}", P.danger, false)
            continue
        }
        if (Depot.connus[s] != true || ServicesCaches.cache(s)) continue
        val etat = Depot.etat(s)
        val long = maintenant - (Depot.etatDepuis[s] ?: maintenant) >= 30_000
        when {
            etat == Etat.PRET || etat == Etat.ASSOCIATION -> {}
            etat == Etat.ARRETE -> soucis += Triple(t("%s : pont arrêté.").replace("%s", s.court), P.danger, false)
            etat == Etat.NON_ASSOCIE -> soucis += Triple(t("Votre %s ne semble pas connecté.").replace("%s", s.court), P.danger, false)
            !long -> enCours = true
            etat == Etat.TELEPHONE_HORS_LIGNE -> soucis += Triple(t("Votre %s ne semble pas connecté.").replace("%s", s.court), P.danger, false)
            else -> soucis += Triple(t("%s se reconnecte…").replace("%s", s.court), P.averti, false)
        }
    }
    return when {
        soucis.isNotEmpty() -> soucis
        enCours -> listOf(Triple(t("Vérification de vos services…"), P.textePale, null))
        else -> listOf(Triple(t("Tous vos services sont en ligne."), P.succes, true))
    }
}

/** « Ne plus l'utiliser », with confirmation: you don't leave your server by accident. */
@Composable
private fun BoutonQuitterServeur() {
    var confirmer by remember { mutableStateOf(false) }
    TextButton(shape = formeBouton, onClick = { confirmer = true }) { Text(t("Ne plus l'utiliser"), color = P.danger, fontSize = 13.sp) }
    if (confirmer) ConfirmerQuitterServeur { confirmer = false }
}

@Composable
private fun ConfirmerQuitterServeur(fermer: () -> Unit) {
    androidx.compose.material3.AlertDialog(
        onDismissRequest = fermer,
        containerColor = P.menu,
        title = { Text(t("Ne plus utiliser ce serveur ?"), color = P.texteFort) },
        text = {
            Text(
                t("Cet appareil se débranchera du serveur Jasette. Tes services restent connectés sur le serveur ; pour revenir, il faudra jumeler de nouveau avec un nouveau code."),
                color = P.texte,
            )
        },
        confirmButton = {
            androidx.compose.material3.TextButton(shape = formeBouton, onClick = {
                fermer()
                Depot.utiliserCetAppareil()
            }) { Text(t("Ne plus l'utiliser"), color = P.danger) }
        },
        dismissButton = { androidx.compose.material3.TextButton(shape = formeBouton, onClick = fermer) { Text(t("Annuler"), color = P.texteFort) } },
    )
}

/** A group of rows on a card background. */
@Composable
fun Groupe(contenu: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxWidth().carte(16.dp), content = contenu)
}

/** A selectable row: icon, title, detail, check mark if [actif]. */
@Composable
fun ChoixRangee(
    icone: androidx.compose.ui.graphics.vector.ImageVector,
    titre: String,
    detail: String,
    actif: Boolean,
    chevron: Boolean = false,
    badge: String? = null,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().clickable(enabled = enabled, onClick = onClick).padding(horizontal = 16.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icone, null, tint = if (actif || chevron) P.accent else P.textePale, modifier = Modifier.size(24.dp))
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(titre, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                if (badge != null) {
                    Spacer(Modifier.width(8.dp))
                    Text(
                        badge, color = P.surAccent, fontSize = 11.sp, fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.clip(forme(8.dp)).background(P.accentPlein)
                            .padding(horizontal = 7.dp, vertical = 2.dp),
                    )
                }
            }
            Text(detail, color = P.textePale, fontSize = 13.sp)
        }
        if (actif) Icon(Icons.Filled.Check, null, tint = P.accent, modifier = Modifier.size(20.dp))
        if (chevron) Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = P.textePale)
    }
}

/** Settings → Language: Automatic (the phone's), Français or English. */
/** Settings > Sounds: one radio button per set; choosing it plays it (Sons.kt). */
@Composable
private fun ChoixSons() {
    val choix = ca.jasette.android.Marques.sonsConversation
    Text(
        t("Dans la conversation ouverte : à l'envoi, à la réception et quand on vous écrit."),
        color = P.textePale, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 4.dp),
    )
    Groupe {
        for ((valeur, nom) in ca.jasette.android.Sons.JEUX) {
            val actif = choix == valeur
            Row(
                Modifier.fillMaxWidth().clickable {
                    ca.jasette.android.Marques.choisirSons(valeur)
                    ca.jasette.android.Sons.apercu(valeur)
                }.padding(horizontal = 16.dp, vertical = 13.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val forme = if (P.carre) androidx.compose.ui.graphics.RectangleShape else formeRonde
                Box(
                    Modifier.size(20.dp).clip(forme).border(2.dp, if (actif) P.accent else P.textePale, forme),
                    contentAlignment = Alignment.Center,
                ) {
                    if (actif) Box(Modifier.size(10.dp).clip(forme).background(P.accent))
                }
                Spacer(Modifier.width(14.dp))
                Text(t(nom), color = P.texteFort, fontSize = 15.sp, modifier = Modifier.weight(1f))
            }
        }
    }
}

/**
 * Settings > Sounds: this device's volume, a track snapping to the steps
 * of `Sons.CRANS_VOLUME`, its notches below (pixel blocks in EGA),
 * a speaker and the value. Each released step plays the received sound.
 */
@Composable
private fun CurseurVolume() {
    val crans = ca.jasette.android.Sons.CRANS_VOLUME
    val volume = ca.jasette.android.Sons.volume
    val choisi = ca.jasette.android.Sons.cran(volume)
    val n = crans.size
    val carre = P.carre || P.retro
    val accent = P.accent
    val vide = P.filet
    val pale = P.textePale
    val bordBouton = if (carre) P.texteFort else androidx.compose.ui.graphics.Color.White
    Text(
        t("Volume sur cet appareil. Chaque cran relâché fait entendre le son reçu."),
        color = P.textePale, fontSize = 13.sp, modifier = Modifier.padding(start = 4.dp, end = 4.dp, top = 10.dp),
    )
    Groupe {
        Row(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 6.dp),
            verticalAlignment = Alignment.Top,
        ) {
            Icon(
                when {
                    volume == 0 -> Icones.volumeMuet
                    volume <= 75 -> Icones.volumeBas
                    else -> Icones.volume
                },
                null, tint = if (volume > 0) P.texteFort else P.textePale,
                modifier = Modifier.padding(top = 4.dp).size(20.dp),
            )
            Spacer(Modifier.width(8.dp))
            Column(Modifier.weight(1f)) {
                androidx.compose.foundation.Canvas(
                    Modifier.fillMaxWidth().height(38.dp).pointerInput(n) {
                        fun indice(x: Float) = (x / (size.width.toFloat() / n)).toInt().coerceIn(0, n - 1)
                        awaitEachGesture {
                            val bas = awaitFirstDown()
                            ca.jasette.android.Sons.choisirVolume(crans[indice(bas.position.x)])
                            bas.consume()
                            while (true) {
                                val ev = awaitPointerEvent()
                                val c = ev.changes.firstOrNull { it.id == bas.id } ?: break
                                if (!c.pressed) break
                                ca.jasette.android.Sons.choisirVolume(crans[indice(c.position.x)])
                                c.consume()
                            }
                            // Released: the preview, the received sound of the chosen set.
                            ca.jasette.android.Sons.jouer(
                                ca.jasette.android.Marques.sonsConversation, ca.jasette.android.Sons.Son.RECU,
                            )
                        }
                    },
                ) {
                    val pas = size.width / n
                    fun cx(i: Int) = pas * (i + 0.5f)
                    val y = 14.dp.toPx()
                    val epaisseur = 4.dp.toPx()
                    val coin = if (carre) androidx.compose.ui.geometry.CornerRadius.Zero
                    else androidx.compose.ui.geometry.CornerRadius(epaisseur / 2)
                    drawRoundRect(vide, androidx.compose.ui.geometry.Offset(cx(0), y - epaisseur / 2),
                        androidx.compose.ui.geometry.Size(cx(n - 1) - cx(0), epaisseur), coin)
                    drawRoundRect(accent, androidx.compose.ui.geometry.Offset(cx(0), y - epaisseur / 2),
                        androidx.compose.ui.geometry.Size(cx(choisi) - cx(0), epaisseur), coin)
                    // The notches, under the track; longer at the hundreds.
                    val haut = 28.dp.toPx()
                    for (i in 0 until n) {
                        val l = (if (carre) 4 else 2).dp.toPx()
                        val h = (if (crans[i] % 100 == 0) 8 else 4).dp.toPx()
                        drawRoundRect(
                            if (i <= choisi) accent else pale,
                            androidx.compose.ui.geometry.Offset(cx(i) - l / 2, haut),
                            androidx.compose.ui.geometry.Size(l, h),
                            if (carre) androidx.compose.ui.geometry.CornerRadius.Zero else androidx.compose.ui.geometry.CornerRadius(l / 2),
                        )
                    }
                    // The thumb, on the chosen step: round, or square (EGA, retro).
                    val r = 10.dp.toPx()
                    val trait = 2.dp.toPx()
                    val centre = androidx.compose.ui.geometry.Offset(cx(choisi), y)
                    if (carre) {
                        drawRect(bordBouton, androidx.compose.ui.geometry.Offset(centre.x - r, y - r), androidx.compose.ui.geometry.Size(2 * r, 2 * r))
                        drawRect(accent, androidx.compose.ui.geometry.Offset(centre.x - r + trait, y - r + trait),
                            androidx.compose.ui.geometry.Size(2 * (r - trait), 2 * (r - trait)))
                    } else {
                        drawCircle(androidx.compose.ui.graphics.Color.Black.copy(alpha = 0.18f), r + 1.dp.toPx(), centre.copy(y = y + 1.dp.toPx()))
                        drawCircle(bordBouton, r, centre)
                        drawCircle(accent, r - trait, centre)
                    }
                }
                Row(Modifier.fillMaxWidth()) {
                    for (v in crans) {
                        Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                            if (v % 100 == 0) Text("$v", color = P.textePale, fontSize = 10.sp)
                        }
                    }
                }
            }
            Spacer(Modifier.width(8.dp))
            Text(
                if (volume > 0) "$volume %" else t("Muet"),
                color = if (volume > 0) P.accent else P.textePale,
                fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                textAlign = androidx.compose.ui.text.style.TextAlign.End,
                modifier = Modifier.width(56.dp).padding(top = 2.dp),
            )
        }
    }
}

@Composable
private fun ChoixLangue() {
    val choix = Langue.choix
    Groupe {
        for ((valeur, titre) in listOf(
            "auto" to t("Automatique"),
            "fr" to "Français",
            "en" to "English",
        )) {
            Row(
                Modifier.fillMaxWidth().clickable { Langue.choisir(valeur) }.padding(horizontal = 16.dp, vertical = 13.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(titre, color = P.texteFort, fontSize = 15.sp)
                    if (valeur == "auto") {
                        Text(
                            "${t("Celle du téléphone")} (${if (Langue.telephoneFrancais()) "Français" else "English"})",
                            color = P.textePale, fontSize = 13.sp,
                        )
                    }
                }
                if (choix == valeur) Icon(Icons.Filled.Check, null, tint = P.accent, modifier = Modifier.size(20.dp))
            }
        }
    }
}

/** The welcome screen's small selector: « Français / English ». */
@Composable
fun SelecteurLangue() {
    val anglais = Langue.anglais
    Row(
        Modifier.carte(999.dp, if (P.clair) P.champ else P.fond).padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        for ((en, nom) in listOf(false to "Français", true to "English")) {
            val actif = anglais == en
            Text(
                nom,
                color = if (actif) P.surAccent else P.texte,
                fontWeight = if (actif) FontWeight.SemiBold else FontWeight.Normal,
                fontSize = 14.sp,
                modifier = Modifier.clip(formePilule)
                    .background(if (actif) P.accentPlein else androidx.compose.ui.graphics.Color.Transparent)
                    .clickable {
                        // The phone's language stays "automatic".
                        Langue.choisir(if (en != Langue.telephoneFrancais()) "auto" else if (en) "en" else "fr")
                    }
                    .padding(horizontal = 14.dp, vertical = 7.dp),
            )
        }
    }
}

/** Settings → Jasette server: « Sur cet appareil » or « Utiliser mon serveur Jasette ». */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ServeurJasette(retour: () -> Unit) {
    // A successful pairing: back to the previous screen.
    LaunchedEffect(Depot.jumelageReussi) {
        if (Depot.jumelageReussi) {
            Depot.jumelageReussi = false
            retour()
        }
    }
    val cfg = Depot.serveur
    val occupe = Depot.serveurOccupe
    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                navigationIcon = { IconButton(onClick = retour) { Icon(Icons.AutoMirrored.Filled.ArrowBack, t("Retour")) } },
                title = { Text(t("Serveur Jasette"), fontWeight = FontWeight.Bold) },
                colors = barreCouleurs(),
            )
        },
    ) { marges ->
        var confirmerQuitter by remember { mutableStateOf(false) }
        // « Sur cet appareil » tapped in the « play » variant: where to get standalone mode.
        var voirAutonome by remember { mutableStateOf(false) }
        Column(
            Modifier.fillMaxSize().padding(marges).defilementAvecOmbre().navigationBarsPadding()
                .imePadding().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Groupe {
                ChoixRangee(
                    icone = Icons.Filled.Phone,
                    titre = t("Sur cet appareil"),
                    detail = t("Jasette se connecte à chaque service."),
                    actif = Depot.autonomePossible && cfg == null && !Depot.choixClient,
                    enabled = !occupe,
                ) {
                    when {
                        !Depot.autonomePossible -> voirAutonome = !voirAutonome
                        cfg != null -> confirmerQuitter = true
                        else -> Depot.utiliserCetAppareil()
                    }
                }
                if (voirAutonome) AutonomeIndisponible(Modifier.padding(start = 54.dp, end = 16.dp, bottom = 14.dp))
                if (confirmerQuitter) ConfirmerQuitterServeur { confirmerQuitter = false }
                androidx.compose.material3.HorizontalDivider(color = P.filet)
                ChoixRangee(
                    icone = Icons.Filled.Home,
                    titre = t("Utiliser mon serveur Jasette"),
                    detail = t("Tous les services passent par ton serveur."),
                    actif = cfg != null || Depot.choixClient,
                    enabled = !occupe && cfg == null,
                ) {
                    voirAutonome = false
                    Depot.choixClient = true
                    Depot.erreurServeur = null
                }
            }
            when {
                cfg != null -> {
                    // Compact: the address on one line (ellipsis), this device under it,
                    // « Ne plus l'utiliser » beside them.
                    Groupe {
                        Row(
                            Modifier.fillMaxWidth().padding(start = 16.dp, end = 6.dp, top = 12.dp, bottom = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                TexteUneLigne(cfg.adresse, P.texteFort, 15f, FontWeight.SemiBold)
                                Text(
                                    "${t("Cet appareil")}${t(" : ")}${cfg.nomAppareil}", color = P.textePale, fontSize = 12.sp,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                                )
                            }
                            BoutonQuitterServeur()
                        }
                    }
                    ConnexionMcp(cfg.adresse)
                    SectionRepliable(
                        t("Continuité de conversation"),
                        when (Continuite.actif) { true -> t("Activée"); false -> t("Désactivée"); else -> "" },
                    ) { ReglageContinuite(cfg.adresse, avecTitre = false) }
                }
                Depot.choixClient -> FormulaireClient(occupe)
            }
            if (occupe) UnInstant()
            Depot.erreurServeur?.let { Text(it, color = P.danger, fontSize = 14.sp) }
            // Not while the main server is being paired.
            if (cfg != null || !Depot.choixClient) AutresServeurs()
        }
    }
}

/** « Connexion MCP »: the server's MCP connection. One address and one token, for Claude and Grok. */
@Composable
private fun ConnexionMcp(adresse: String) {
    LaunchedEffect(adresse) { Depot.actionMcp("etat") }
    val e = Depot.mcp
    val occupe = Depot.mcpOccupe
    val ctx = LocalContext.current
    var copie by remember { mutableStateOf<String?>(null) }
    fun copier(v: String) {
        val cm = ctx.getSystemService(android.content.ClipboardManager::class.java) ?: return
        cm.setPrimaryClip(android.content.ClipData.newPlainText("Jasette", v))
        copie = v
    }
    @Composable
    fun Copiable(v: String) {
        // One line: the whole value is copied anyway.
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(v, color = P.texteFort, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            TextButton(onClick = { copier(v) }) { Text(if (copie == v) t("Copié") else t("Copier"), color = P.accent) }
        }
    }
    SectionRepliable(t("Connexion MCP"), if (e?.ouvert == true) t("Ouverte") else t("Fermée")) {
            if (e == null || !e.ouvert) {
                Text(
                    t("Branchez Claude (claude.ai, Claude Code), Grok (grok.com, Grok en ligne de commande), ChatGPT (chatgpt.com, Codex) ou Gemini (Gemini CLI) sur les messageries de ce serveur : ils pourront lister vos conversations, les lire et y chercher. Lire ne marque rien comme lu."),
                    color = P.texte, fontSize = 13.sp,
                )
                Text(t("Fermée par défaut. Un jeton secret protège l'accès ; Fermer le révoque."), color = P.textePale, fontSize = 12.sp)
                Button(
                    onClick = { Depot.actionMcp("ouvrir") }, enabled = !occupe && (e != null || Depot.mcpErreur != null),
                    shape = formeBouton,
                ) { Text(t("Ouvrir ma connexion MCP")) }
            } else {
                val hote = runCatching { ca.jasette.android.hotePort(adresse).first }.getOrDefault("")
                val urls = e.urls(hote)
                Text(t("Adresse du point MCP :"), color = P.texte, fontSize = 13.sp)
                urls.forEach { Copiable(it) }
                Text(t("Jeton (secret, comme un mot de passe) :"), color = P.texte, fontSize = 13.sp)
                Copiable(e.jeton)
                if (!e.ecoute) {
                    Text("${t("Le serveur n'a pas pu ouvrir le port MCP :")} ${e.erreur ?: ""}", color = P.danger, fontSize = 13.sp)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedButton(onClick = { Depot.actionMcp("regenerer") }, enabled = !occupe, shape = formeBouton) {
                        Text(t("Régénérer le jeton"))
                    }
                    OutlinedButton(onClick = { Depot.actionMcp("fermer") }, enabled = !occupe, shape = formeBouton) {
                        Text(t("Fermer"), color = P.danger)
                    }
                }
                Text(t("Claude Code"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(t("Sur une machine qui joint le serveur, dans un terminal :"), color = P.textePale, fontSize = 12.sp)
                Copiable("claude mcp add --transport http jasette ${urls.firstOrNull() ?: ""} --header \"Authorization: Bearer ${e.jeton}\"")
                Text(t("claude.ai"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(
                    t("claude.ai joint le serveur depuis Internet : il lui faut une adresse HTTPS publique qui mène au port MCP. Au choix (à installer vous-même) : Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), ou un mandataire inverse (Caddy, nginx) avec un certificat.")
                        .replace("PORT", e.port.toString()),
                    color = P.textePale, fontSize = 12.sp,
                )
                Text(
                    t("claude.ai n'envoie pas d'en-tête choisi : donnez-lui l'URL secrète ci-dessous (Réglages > Connecteurs > Ajouter un connecteur personnalisé), en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous."),
                    color = P.textePale, fontSize = 12.sp,
                )
                Copiable("https://${t("VOTRE-NOM-PUBLIC")}/mcp/${e.jeton}")
                Text(t("Grok"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(t("Sur une machine qui joint le serveur, dans un terminal :"), color = P.textePale, fontSize = 12.sp)
                Copiable("grok mcp add --transport http jasette ${urls.firstOrNull() ?: ""} --header \"Authorization: Bearer ${e.jeton}\"")
                Text(t("grok.com"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(
                    t("grok.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Connecteurs > Nouveau connecteur > Personnalisé, puis l'URL secrète ci-dessous, en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous."),
                    color = P.textePale, fontSize = 12.sp,
                )
                Copiable("https://${t("VOTRE-NOM-PUBLIC")}/mcp/${e.jeton}")
                Text(t("ChatGPT"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(
                    t("chatgpt.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Plugins > + > Add custom MCP server, puis l'URL secrète ci-dessous, en remplaçant le nom public, sans authentification. Elle contient le jeton : gardez-la pour vous."),
                    color = P.textePale, fontSize = 12.sp,
                )
                Copiable("https://${t("VOTRE-NOM-PUBLIC")}/mcp/${e.jeton}")
                Text(t("Codex (ChatGPT en ligne de commande)"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(t("Sur une machine qui joint le serveur, dans ~/.codex/config.toml :"), color = P.textePale, fontSize = 12.sp)
                Copiable("[mcp_servers.jasette]\nurl = \"${urls.firstOrNull() ?: ""}\"\nhttp_headers = { Authorization = \"Bearer ${e.jeton}\" }")
                Text(t("Gemini CLI"), color = P.texteFort, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                Text(t("Sur une machine qui joint le serveur, dans un terminal :"), color = P.textePale, fontSize = 12.sp)
                Copiable("gemini mcp add --scope user --transport http --header \"Authorization: Bearer ${e.jeton}\" jasette ${urls.firstOrNull() ?: ""}")
            }
            Depot.mcpErreur?.let { Text(it, color = P.danger, fontSize = 13.sp) }
        if (e != null && e.ouvert) {
            androidx.compose.material3.HorizontalDivider(color = P.filet)
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(t("Permettre d'envoyer des messages"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                    Text(
                        t("Désactivé par défaut. Seulement dans une conversation existante, au plus 5 envois par minute et 30 par heure."),
                        color = P.textePale, fontSize = 13.sp,
                    )
                }
                Spacer(Modifier.width(12.dp))
                Interrupteur(e.envoi) { if (!occupe) Depot.actionMcp("envoi", it) }
            }
        }
    }
}

/**
 * A server name or address: always one line, the font shrinking until it fits
 * (down to 9 sp, then an ellipsis).
 */
@Composable
internal fun TexteUneLigne(
    texte: String,
    couleur: androidx.compose.ui.graphics.Color,
    taille: Float,
    poids: FontWeight = FontWeight.Normal,
) {
    var t by remember(texte, taille) { mutableStateOf(taille) }
    Text(
        texte, color = couleur, fontSize = t.sp, fontWeight = poids, maxLines = 1, softWrap = false,
        overflow = TextOverflow.Ellipsis,
        onTextLayout = { r -> if (r.hasVisualOverflow && t > 9f) t = (t - 0.5f).coerceAtLeast(9f) },
    )
}

/**
 * A settings section folded by default: its title and a short state
 * (« Ouverte », « Activée »…) on one line, the content under it once opened.
 */
@Composable
internal fun SectionRepliable(
    titre: String,
    etat: String,
    contenu: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit,
) {
    var ouvert by rememberSaveable(titre) { mutableStateOf(false) }
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ouvert = !ouvert }.padding(horizontal = 16.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                titre, color = P.texteFort, fontSize = 15.sp, fontWeight = FontWeight.SemiBold,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
            )
            if (etat.isNotEmpty()) {
                Spacer(Modifier.width(8.dp))
                Text(etat, color = P.textePale, fontSize = 13.sp)
            }
            Icon(
                if (ouvert) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                null, tint = P.textePale, modifier = Modifier.size(20.dp),
            )
        }
        if (ouvert) {
            androidx.compose.material3.HorizontalDivider(color = P.filet)
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), content = contenu)
        }
    }
}

@Composable
private fun UnInstant() {
    Row(verticalAlignment = Alignment.CenterVertically) {
        androidx.compose.material3.CircularProgressIndicator(Modifier.size(18.dp), color = P.accent, strokeWidth = 2.dp)
        Spacer(Modifier.width(10.dp))
        Text(t("Un instant…"), color = P.texte)
    }
}

/**
 * « Autres serveurs »: extra Jasette servers, each paired like the main one,
 * each serving the services checked on its card (ServeursAutres.kt). The
 * marks stay on the main server (or this device).
 */
@Composable
private fun AutresServeurs() {
    val occupe = Depot.autreOccupe
    Spacer(Modifier.height(4.dp))
    Titre(t("Autres serveurs"))
    Text(t("Pour certains services seulement, par exemple iMessage depuis un Mac."), color = P.textePale, fontSize = 12.sp)
    for (a in Depot.autres) CarteAutreServeur(a)
    if (Depot.ajoutAutre) {
        FormulaireJumelage(Depot.verifAutre, occupe, Depot::verifierAutre, Depot::jumelerAutre, Depot::refuserVerificationAutre)
        TextButton(shape = formeBouton, enabled = !occupe, onClick = {
            Depot.ajoutAutre = false
            Depot.verifAutre = null
            Depot.erreurAutre = null
        }) { Text(t("Annuler"), color = P.texte) }
    } else {
        OutlinedButton(shape = formeBouton, onClick = {
            Depot.ajoutAutre = true
            Depot.erreurAutre = null
        }) { Text(t("Ajouter un serveur")) }
    }
    if (occupe) UnInstant()
    Depot.erreurAutre?.let { Text(it, color = P.danger, fontSize = 14.sp) }
}

/** An extra server's card: name, address, link, its services to check, « Retirer ». */
@Composable
private fun CarteAutreServeur(a: ca.jasette.android.AutreServeur) {
    var confirmer by remember { mutableStateOf(false) }
    val lien = Depot.liensAutres[a.id]
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Filled.Home, null, tint = P.accent, modifier = Modifier.size(28.dp))
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                TexteUneLigne(a.nom, P.texteFort, 16f, FontWeight.SemiBold)
                // The address only when it says more than the name (another port, an IP…).
                if (a.config.adresse.substringBeforeLast(':') != a.nom) TexteUneLigne(a.config.adresse, P.texte, 13f)
            }
        }
        val erreur = lien?.erreur
        val (texte, couleur) = when {
            lien?.connecte == true -> t("Connecté") to P.succes
            erreur != null -> "${t("Injoignable")}${t(" : ")}$erreur" to P.danger
            else -> t("Connexion…") to P.averti
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(couleur))
            Spacer(Modifier.width(6.dp))
            Text(texte, color = couleur, fontSize = 13.sp)
        }
        val routables = ca.jasette.android.Routage.routables(a)
        if (routables.isEmpty()) {
            // Not known yet (never connected) or really nothing.
            if (lien?.connecte == true || a.offerts.isNotEmpty() || !a.nouveau) {
                Text(t("Ce serveur n'offre aucun service."), color = P.textePale, fontSize = 13.sp)
            }
        } else {
            Text(t("Utiliser ce serveur pour :"), color = P.texte, fontSize = 13.sp)
            for (s in routables) {
                val oui = s.cle in a.routes
                Row(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { Depot.routerAutre(a.id, s, !oui) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    androidx.compose.material3.Checkbox(
                        checked = oui,
                        onCheckedChange = { Depot.routerAutre(a.id, s, it) },
                        colors = androidx.compose.material3.CheckboxDefaults.colors(
                            checkedColor = P.accent, uncheckedColor = P.textePale, checkmarkColor = P.surAccent,
                        ),
                    )
                    LogoTuile(s, 24.dp)
                    Spacer(Modifier.width(10.dp))
                    Text(nomCompte(s), color = P.texteFort, fontSize = 14.sp)
                }
            }
        }
        OutlinedButton(shape = formeBouton, onClick = { confirmer = true }) { Text(t("Retirer ce serveur"), color = P.danger) }
    }
    if (confirmer) {
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { confirmer = false },
            containerColor = P.menu,
            title = { Text(t("Retirer ce serveur ?"), color = P.texteFort) },
            text = {
                Text(
                    t("Cet appareil oubliera ce serveur et ses accès. Ses services reviendront au serveur principal ; pour le réutiliser, il faudra jumeler de nouveau."),
                    color = P.texte,
                )
            },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    confirmer = false
                    Depot.retirerAutre(a.id)
                }) { Text(t("Retirer"), color = P.danger) }
            },
            dismissButton = { TextButton(shape = formeBouton, onClick = { confirmer = false }) { Text(t("Annuler"), color = P.texteFort) } },
        )
    }
}

/** Pairing the main server: address and code, then comparing the verification code. */
@Composable
private fun FormulaireClient(occupe: Boolean) =
    FormulaireJumelage(Depot.verifClient, occupe, Depot::verifierClient, Depot::jumelerClient, Depot::refuserVerification)

/** Pairing (main or other server): address and code, then comparing the verification code. */
@Composable
private fun FormulaireJumelage(
    v: ca.jasette.android.Verification?,
    occupe: Boolean,
    verifier: (String, String) -> Unit,
    jumeler: () -> Unit,
    refuser: () -> Unit,
) {
    Groupe {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (v != null) {
                Text(
                    "${t("Le serveur")} ${v.adresse} ${t("affiche-t-il ce code de vérification ?")}",
                    color = P.texte, fontSize = 15.sp,
                )
                Text(
                    "${v.codeVerification.take(3)} ${v.codeVerification.drop(3)}",
                    color = P.texteFort, fontSize = 34.sp, fontWeight = FontWeight.Bold,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Button(
                        onClick = jumeler, enabled = !occupe,
                        colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                        shape = formeBouton,
                    ) { Text(t("Oui, jumeler")) }
                    OutlinedButton(shape = formeBouton, onClick = refuser, enabled = !occupe) {
                        Text(t("Non"), color = P.danger)
                    }
                }
            } else {
                var adresse by rememberSaveable { mutableStateOf("") }
                var code by rememberSaveable { mutableStateOf("") }
                Text(
                    t("Sur le serveur : jasette-serveur --jumeler (ou, au bureau, Réglages > Serveur Jasette > Jumeler un appareil). Entre ici son adresse et le code affiché."),
                    color = P.texte, fontSize = 14.sp,
                )
                OutlinedTextField(
                    adresse, { v -> adresse = v.filterNot { it.isWhitespace() }.take(200) },
                    label = { Text(t("Adresse du serveur")) },
                    placeholder = { Text(t("nom ou IP (port 47800 par défaut)")) },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                    shape = formeChamp,
                    colors = couleursChamp(),
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    code, { c -> code = c.filter { it.isDigit() }.take(6) },
                    label = { Text(t("Code à 6 chiffres")) },
                    singleLine = true,
                    // Not "password": a one-time code, which password managers don't need to remember.
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, autoCorrectEnabled = false),
                    shape = formeChamp,
                    colors = couleursChamp(),
                    modifier = Modifier.fillMaxWidth(),
                )
                Button(
                    onClick = { verifier(adresse, code) },
                    enabled = !occupe && adresse.isNotBlank() && code.length == 6,
                    colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                        shape = formeBouton,
                ) { Text(t("Continuer")) }
            }
        }
    }
}

@Composable
internal fun BoutonAccent(texte: String, onClick: () -> Unit) {
    Button(
        onClick = onClick, shape = formeBouton,
        colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
    ) { Text(texte) }
}

@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
private fun Carte(s: Service, note: String? = null, boutons: @Composable () -> Unit) {
    val etat = Depot.etat(s)
    // The phone's SMS uses its own label while the local provider is active.
    val texteEtat = if (s == Service.GOOGLE && Depot.smsActif && etat.associe) t("SMS du téléphone") else etat.texte
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            LogoTuile(s, 40.dp)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(nomCompte(s), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                    if (s.experimental) BadgeExperimental()
                }
                compteVisible(s, Depot.compte(s))?.let { if (etat.associe) Text(it, color = P.texte, fontSize = 13.sp) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    PastilleEtat(etat)
                    Spacer(Modifier.width(6.dp))
                    Text(texteEtat, color = P.textePale, fontSize = 13.sp)
                }
            }
        }
        note?.let { Text(it, color = P.texte, fontSize = 13.sp) }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) { boutons() }
    }
}

/** The Messenger PIN (6 digits) to restore the encrypted history. */
@Composable
private fun Nip() {
    val profil = Depot.compteNip
    var nip by remember(profil?.id) { mutableStateOf("") }
    Column(
        Modifier.fillMaxWidth().carte(16.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(t("Historique chiffré de Messenger") + (Ouverts.rang(Service.MESSENGER, profil?.id)?.let { " ($it)" } ?: ""), color = P.texteFort, fontWeight = FontWeight.SemiBold)
        Text(
            t("Entre le NIP de 6 chiffres choisi dans Messenger pour restaurer tes anciennes conversations chiffrées."),
            color = P.texte, fontSize = 14.sp,
        )
        OutlinedTextField(
            nip, { v -> nip = v.filter { it.isDigit() }.take(6) },
            label = { Text(t("NIP")) },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
            shape = formeChamp,
            colors = couleursChamp(),
        )
        Depot.erreurNip?.let { Text(it, color = P.danger, fontSize = 13.sp) }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = { Depot.envoyerNip(nip) }, enabled = nip.length == 6,
                colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent),
                        shape = formeBouton,
            ) { Text(t("Restaurer")) }
            TextButton(shape = formeBouton, onClick = { Depot.envoyerNip("") }) { Text(t("Pas maintenant"), color = P.textePale) }
        }
    }
}

/** The manifest's two launchers: only one is active at a time. */
private const val LANCEUR_SOMBRE = "ca.jasette.android.LanceurSombre"
private const val LANCEUR_BLANC = "ca.jasette.android.LanceurBlanc"

internal var iconeAppBlanche by mutableStateOf(false)
    private set

internal fun chargerIconeApp(ctx: android.content.Context) {
    iconeAppBlanche = ctx.packageManager.getComponentEnabledSetting(android.content.ComponentName(ctx, LANCEUR_BLANC)) ==
        android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_ENABLED
}

/** Changes the launcher icon: enables one alias, disables the other (without closing the app). */
private fun choisirIcone(ctx: android.content.Context, blanche: Boolean) {
    val pm = ctx.packageManager
    val activer = android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_ENABLED
    val desactiver = android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_DISABLED
    val garder = android.content.pm.PackageManager.DONT_KILL_APP
    // Enable the new one first: there is always at least one launcher.
    pm.setComponentEnabledSetting(
        android.content.ComponentName(ctx, if (blanche) LANCEUR_BLANC else LANCEUR_SOMBRE), activer, garder,
    )
    pm.setComponentEnabledSetting(
        android.content.ComponentName(ctx, if (blanche) LANCEUR_SOMBRE else LANCEUR_BLANC), desactiver, garder,
    )
    chargerIconeApp(ctx)
    ca.jasette.android.WidgetHead.redessiner()
}

@Composable
private fun ChoixIcone() {
    val ctx = LocalContext.current
    Row(horizontalArrangement = Arrangement.spacedBy(16.dp), modifier = Modifier.padding(vertical = 8.dp)) {
        for ((valeur, nom, res) in listOf(
            Triple(false, t("Sombre"), ca.jasette.android.R.mipmap.ic_launcher),
            Triple(true, t("Blanche"), ca.jasette.android.R.mipmap.ic_launcher_blanc),
        )) {
            val choisie = iconeAppBlanche == valeur
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier
                    .clip(forme(16.dp))
                    .background(if (choisie) P.accent.copy(alpha = 0.18f) else androidx.compose.ui.graphics.Color.Transparent)
                    .clickable { choisirIcone(ctx, valeur) }
                    .padding(12.dp),
            ) {
                // The adaptive rendering doesn't go through painterResource: the image comes from the launcher.
                val dessin = remember(res) { androidx.core.content.ContextCompat.getDrawable(ctx, res) }
                androidx.compose.foundation.Canvas(Modifier.size(64.dp)) {
                    dessin?.let {
                        it.setBounds(0, 0, size.width.toInt(), size.height.toInt())
                        drawContext.canvas.nativeCanvas.let { c -> it.draw(c) }
                    }
                }
                Spacer(Modifier.height(6.dp))
                Text(nom, color = if (choisie) P.texteFort else P.texte, fontSize = 13.sp)
            }
        }
    }
    Text(
        t("Le lanceur peut prendre quelques secondes à montrer la nouvelle icône."),
        color = P.textePale,
        fontSize = 12.sp,
    )
}

/** Settings → Display: two panes (list + thread) on a large screen, Automatic or Off. */
@Composable
private fun ChoixVolets() {
    val oui = ca.jasette.android.Marques.deuxVolets
    Text(t("Affichage en deux volets sur grand écran"), color = P.textePale, fontSize = 13.sp)
    Groupe {
        ChoixRangee(
            icone = Icones.volets,
            titre = t("Automatique"),
            detail = t("La liste et la conversation côte à côte quand l'écran est large (téléphone déplié, tablette)."),
            actif = oui,
        ) { ca.jasette.android.Marques.choisirDeuxVolets(true) }
        androidx.compose.material3.HorizontalDivider(color = P.filet)
        ChoixRangee(
            icone = Icones.pleinEcran,
            titre = t("Désactivé"),
            detail = t("La liste, puis la conversation en plein écran, comme sur un téléphone plié."),
            actif = !oui,
        ) { ca.jasette.android.Marques.choisirDeuxVolets(false) }
    }
}

/** Settings → Appearance: « Afficher l'heure de chaque message » (like the desktop's `details_heures`). */
@Composable
private fun ChoixHeures() {
    val oui = ca.jasette.android.Marques.heureChaqueMessage
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ca.jasette.android.Marques.choisirHeureChaqueMessage(!oui) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(t("Afficher l'heure de chaque message"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                Text(t("Chaque bulle montre son heure, et sa date si ce n'est pas aujourd'hui."), color = P.textePale, fontSize = 13.sp)
            }
            Spacer(Modifier.width(12.dp))
            // The desktop's switch: accent track when on, gray and visible when off.
            Interrupteur(oui) { ca.jasette.android.Marques.choisirHeureChaqueMessage(it) }
        }
    }
}

/** Settings → Appearance: the badges of the Channels and Archives tabs (as on desktop). */
@Composable
private fun ChoixPastilles() {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    Groupe {
        LignePastille(
            t("Pastille sur l'onglet Canaux"),
            t("Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux."),
            Pastilles.canaux,
        ) { Pastilles.choisirCanaux(ctx, it) }
        LignePastille(
            t("Pastille sur l'onglet Archives"),
            t("Le nombre de conversations archivées non lues sur l'onglet Archives."),
            Pastilles.archives,
        ) { Pastilles.choisirArchives(ctx, it) }
    }
}

@Composable
private fun LignePastille(titre: String, detail: String, oui: Boolean, changer: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable { changer(!oui) }.padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(titre, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            Text(detail, color = P.textePale, fontSize = 13.sp)
        }
        Spacer(Modifier.width(12.dp))
        Interrupteur(oui) { changer(it) }
    }
}

/**
 * Settings → Conversations: « Garder les conversations archivées hors de la
 * boîte de réception » (off by default; `garder_archives` mark,
 * shared by the Jasette server if there is one).
 */
@Composable
private fun ChoixGarderArchives() {
    val oui = ca.jasette.android.Marques.garderArchives
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ca.jasette.android.Marques.choisirGarderArchives(!oui) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(t("Garder les conversations archivées hors de la boîte de réception"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                Text(t("Un nouveau message ne les ramène plus dans la boîte de réception."), color = P.textePale, fontSize = 13.sp)
            }
            Spacer(Modifier.width(12.dp))
            Interrupteur(oui) { ca.jasette.android.Marques.choisirGarderArchives(it) }
        }
    }
}

/**
 * Settings → Conversations: « Afficher qui est en ligne » (on by default;
 * `presence_en_ligne` mark, shared by the Jasette server if there is one).
 */
@Composable
private fun ChoixPresence() {
    val oui = ca.jasette.android.Marques.presenceEnLigne
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ca.jasette.android.Marques.choisirPresenceEnLigne(!oui) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(t("Afficher qui est en ligne et qui écrit"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                Text(t("Point vert sur les contacts actifs et « … » quand on vous écrit."), color = P.textePale, fontSize = 13.sp)
            }
            Spacer(Modifier.width(12.dp))
            Interrupteur(oui) { ca.jasette.android.Marques.choisirPresenceEnLigne(it) }
        }
    }
}

/** The name of a [CACHER_APRES_JOURS] step: « Tout afficher », « 7 jours », « 6 mois »… */
private fun nomCacherApres(jours: Int): String = when (jours) {
    0 -> t("Tout afficher")
    182 -> t("6 mois")
    365 -> t("1 an")
    else -> "$jours ${t("jours")}"
}

/**
 * Settings → Conversations: « Cacher les conversations plus anciennes de la
 * boîte de réception », a stepped slider (show all by default; `cacher_apres_jours`
 * mark, shared by the Jasette server if there is one).
 */
@Composable
private fun ChoixCacherApres() {
    val crans = ca.jasette.android.CACHER_APRES_JOURS
    val jours = ca.jasette.android.Marques.cacherApresJours
    // A value off the steps (from elsewhere): the nearest step.
    val indice = crans.indices.minByOrNull { kotlin.math.abs(crans[it] - jours) } ?: 0
    Groupe {
        Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        t("Cacher les conversations plus anciennes de la boîte de réception"),
                        color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                    )
                    Text(
                        t("Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours."),
                        color = P.textePale, fontSize = 13.sp,
                    )
                }
                Spacer(Modifier.width(12.dp))
                Text(
                    nomCacherApres(crans[indice]), color = if (jours > 0) P.accent else P.textePale,
                    fontWeight = FontWeight.SemiBold, fontSize = 15.sp,
                )
            }
            androidx.compose.material3.Slider(
                value = indice.toFloat(),
                onValueChange = { ca.jasette.android.Marques.choisirCacherApresJours(crans[it.roundToInt().coerceIn(0, crans.lastIndex)]) },
                valueRange = 0f..crans.lastIndex.toFloat(),
                steps = crans.size - 2,
                colors = androidx.compose.material3.SliderDefaults.colors(
                    thumbColor = P.accent, activeTrackColor = P.accent, inactiveTrackColor = P.filet,
                    activeTickColor = P.surAccent.copy(alpha = 0.6f), inactiveTickColor = P.textePale.copy(alpha = 0.5f),
                ),
            )
        }
    }
}

/** Settings → Appearance: « Aperçus des liens » (on by default; the service's own stay shown). */
@Composable
private fun ChoixApercus() {
    val oui = ca.jasette.android.Apercus.actifs
    Groupe {
        Row(
            Modifier.fillMaxWidth().clickable { ca.jasette.android.Apercus.choisir(!oui) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(t("Aperçus des liens"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                Text(
                    t("Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés."),
                    color = P.textePale, fontSize = 13.sp,
                )
            }
            Spacer(Modifier.width(12.dp))
            Interrupteur(oui) { ca.jasette.android.Apercus.choisir(it) }
        }
    }
}

/**
 * Settings → Appearance: the desktop's themes (`Section::Apparence`),
 * each with its thumbnail, name and detail, a check mark on the chosen theme.
 */
@Composable
private fun ChoixTheme() {
    val bordVignette = when {
        P.sirene -> couleur(0x808080)
        P.live -> couleur(0x94bbe8)
        P.clair -> androidx.compose.ui.graphics.Color.White.copy(alpha = 0.9f)
        P.ega -> couleur(EGA_GRIS)
        else -> couleur(0x48484a)
    }
    val teinte = Apparence.teinte
    Groupe {
        LigneTheme(
            Theme.SOMBRE, t("Sombre"), t("Aplats gris et fil noir, bulles plates."),
            Modifier.border(1.dp, bordVignette, forme(14.dp)).background(
                androidx.compose.ui.graphics.Brush.horizontalGradient(
                    0f to couleur(0x252527), 0.5f to couleur(0x252527), 0.5f to couleur(0x000000), 1f to couleur(0x000000),
                ),
            ),
        ) {}
        androidx.compose.material3.HorizontalDivider(color = P.filet)
        for (preview in Apparence.expressivePreviews) {
            LigneTheme(
                preview.theme, if (preview.clair) "Material 3 Expressive" else t("Expressif noir"),
                if (android.os.Build.VERSION.SDK_INT >= 31) t("Couleurs du système et formes arrondies.")
                else t("Violet, sélection menthe et formes arrondies."),
                Modifier.border(1.dp, bordVignette, forme(14.dp)).background(preview.fond),
            ) {
                Column(Modifier.padding(8.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                    Spacer(Modifier.size(38.dp, 14.dp).background(preview.accentPlein, CircleShape))
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Spacer(Modifier.size(19.dp).background(preview.jourFond, CircleShape))
                        Spacer(Modifier.size(15.dp, 19.dp).background(preview.selection, RoundedCornerShape(5.dp)))
                    }
                }
            }
            androidx.compose.material3.HorizontalDivider(color = P.filet)
        }
        LigneTheme(
            Theme.VERRE, t("Verre"), t("Verre clair sur halos pastel."),
            Modifier.border(1.dp, bordVignette, forme(14.dp)).background(
                androidx.compose.ui.graphics.Brush.linearGradient(
                    listOf(couleur(teinte.accent).copy(alpha = 0.5f), couleur(teinte.halo).copy(alpha = 0.6f)),
                    androidx.compose.ui.geometry.Offset.Zero, androidx.compose.ui.geometry.Offset.Infinite,
                ),
            ),
        ) {}
        androidx.compose.material3.HorizontalDivider(color = P.filet)
        // The EGA preview: a small DOS window, blue bar, lines of text.
        LigneTheme(
            Theme.EGA, t("EGA"), t("Seize couleurs et police IBM, comme un PC de 1984."),
            Modifier.background(couleur(EGA_NOIR)).border(1.dp, couleur(EGA_GRIS_CLAIR), forme(14.dp)),
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                androidx.compose.foundation.layout.Box(Modifier.fillMaxWidth().height(9.dp).background(couleur(EGA_BLEU)))
                Column(Modifier.padding(start = 5.dp, top = 1.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    for ((l, c) in listOf(28 to EGA_JAUNE, 38 to EGA_GRIS_CLAIR, 22 to EGA_CYAN_VIF, 32 to EGA_MAGENTA_VIF)) {
                        androidx.compose.foundation.layout.Box(Modifier.width(l.dp).height(3.dp).background(couleur(c)))
                    }
                }
            }
        }
        androidx.compose.material3.HorizontalDivider(color = P.filet)
        // The Live preview: the sky, the shiny blue bar, a photo with a green frame.
        LigneTheme(
            Theme.LIVE, "Live", t("Bleu ciel brillant, photos au cadre vert, style messagerie rétro."),
            Modifier.border(1.dp, bordVignette, forme(14.dp)).background(
                androidx.compose.ui.graphics.Brush.linearGradient(
                    listOf(couleur(0x5f9fe8), couleur(0x9cc7f4), couleur(0xd7e9fb)),
                    androidx.compose.ui.geometry.Offset.Zero, androidx.compose.ui.geometry.Offset(20f, 160f),
                ),
            ),
        ) {
            Column {
                androidx.compose.foundation.layout.Box(
                    Modifier.fillMaxWidth().height(13.dp).background(
                        androidx.compose.ui.graphics.Brush.verticalGradient(
                            0f to couleur(0x7db6f2), 0.5f to couleur(0x3a86e0), 0.5f to couleur(0x2a6fcf), 1f to couleur(0x4d97ea),
                        ),
                    ),
                )
                Row(Modifier.padding(5.dp), verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.foundation.layout.Box(
                        Modifier.size(16.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(3.dp))
                            .background(androidx.compose.ui.graphics.Brush.verticalGradient(listOf(couleur(0xb7f08f), couleur(0x4bb52a))))
                            .padding(2.dp).background(couleur(0xf08a5d)),
                    )
                    Spacer(Modifier.width(4.dp))
                    Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        androidx.compose.foundation.layout.Box(Modifier.width(18.dp).height(3.dp).background(couleur(0x12335e)))
                        androidx.compose.foundation.layout.Box(Modifier.width(13.dp).height(3.dp).background(couleur(0x4d6c92)))
                    }
                }
            }
        }
        androidx.compose.material3.HorizontalDivider(color = P.filet)
        // The Sirène preview: a gray Windows 2000 window, green title bar, sunken list.
        LigneTheme(
            Theme.SIRENE, "Sirène", t("Gris rétro, reliefs biseautés, barre de titre verte, coins carrés."),
            Modifier.background(couleur(GRIS_2000)).relief(enfonce = false),
        ) {
            Column(Modifier.padding(2.dp)) {
                androidx.compose.foundation.layout.Box(
                    Modifier.fillMaxWidth().height(10.dp).background(
                        androidx.compose.ui.graphics.Brush.horizontalGradient(listOf(couleur(0x0d5c1f), couleur(0x3aa64a))),
                    ),
                )
                Column(
                    Modifier.padding(3.dp).fillMaxWidth().background(androidx.compose.ui.graphics.Color.White)
                        .relief(enfonce = true, epaisseur = 1.dp).padding(start = 4.dp, top = 4.dp, bottom = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    for ((l, c) in listOf(20 to 0xc01818L, 30 to 0x404040L, 16 to 0x1838c0L, 26 to 0x404040L)) {
                        androidx.compose.foundation.layout.Box(Modifier.width(l.dp).height(3.dp).background(couleur(c)))
                    }
                }
            }
        }
    }
}

/** A theme choice row: 54 dp thumbnail, name, detail, check mark. */
@Composable
private fun LigneTheme(
    theme: Theme,
    titre: String,
    detail: String,
    vignette: Modifier,
    contenu: @Composable () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().clickable { Apparence.choisirTheme(theme) }.padding(14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // The thumbnail's corners: 14 dp, square in EGA (the desktop's `rayon(14.)`).
        androidx.compose.foundation.layout.Box(Modifier.size(54.dp).clip(forme(14.dp)).then(vignette)) { contenu() }
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(titre, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            Text(detail, color = P.textePale, fontSize = 13.sp)
        }
        if (Apparence.theme == theme) Icon(Icons.Filled.Check, null, tint = P.accent, modifier = Modifier.size(20.dp))
    }
}

/**
 * Settings → Appearance → Glass tint: a round chip per tint, the
 * chosen one circled in its accent. Outside the Glass theme, the chips are
 * faded and a word explains how to enable them.
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
private fun ChoixTeinte() {
    val actif = Apparence.theme == Theme.VERRE
    val choisie = Apparence.teinte
    Text(
        if (actif) "${t("Teinte du verre")} · ${t(choisie.nom)}" else t("Teinte du verre"),
        color = P.textePale, fontSize = 13.sp,
    )
    Groupe {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            FlowRow(
                Modifier.alpha(if (actif) 1f else 0.35f),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                for (te in TEINTES) {
                    val elle = actif && te.id == choisie.id
                    androidx.compose.foundation.layout.Box(
                        Modifier.size(38.dp).clip(formeRonde)
                            .border(2.dp, if (elle) couleur(te.accent) else androidx.compose.ui.graphics.Color.Transparent, formeRonde)
                            .clickable(enabled = actif) { Apparence.choisirTeinte(te) },
                        contentAlignment = Alignment.Center,
                    ) {
                        androidx.compose.foundation.layout.Box(
                            Modifier.size(28.dp).clip(formeRonde)
                                .background(
                                    androidx.compose.ui.graphics.Brush.linearGradient(
                                        listOf(hsl(te.angle, 0.75f, 0.86f), couleur(te.accent)),
                                        androidx.compose.ui.geometry.Offset.Zero, androidx.compose.ui.geometry.Offset.Infinite,
                                    ),
                                )
                                .border(
                                    1.dp,
                                    when {
                                        P.sirene -> couleur(0x808080)
                                        P.clair -> androidx.compose.ui.graphics.Color.White.copy(alpha = 0.9f)
                                        P.ega -> couleur(EGA_GRIS)
                                        else -> couleur(0x48484a)
                                    },
                                    formeRonde,
                                ),
                        )
                    }
                }
            }
            if (!actif) {
                Text(t("Choisissez le thème Verre pour changer de teinte."), color = P.textePale, fontSize = 12.sp)
            }
        }
    }
}

/**
 * Settings → Appearance → Message text size: a stepped slider
 * and a live preview (a received bubble, a sent one). Device-specific.
 */
@Composable
private fun ChoixTailleMessages() {
    val crans = listOf(0.85f, 0.92f, 1f, 1.1f, 1.2f, 1.32f, 1.45f, 1.6f)
    val actuelle = ca.jasette.android.Marques.tailleMessages
    val indice = crans.indices.minByOrNull { kotlin.math.abs(crans[it] - actuelle) } ?: 2
    Text(t("Grosseur du texte des messages"), color = P.textePale, fontSize = 13.sp)
    Groupe {
        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("A", color = P.textePale, fontSize = 12.sp)
                androidx.compose.material3.Slider(
                    value = indice.toFloat(),
                    onValueChange = { ca.jasette.android.Marques.choisirTailleMessages(crans[it.roundToInt().coerceIn(0, crans.lastIndex)]) },
                    valueRange = 0f..crans.lastIndex.toFloat(),
                    steps = crans.size - 2,
                    colors = androidx.compose.material3.SliderDefaults.colors(
                        thumbColor = P.accent, activeTrackColor = P.accent, inactiveTrackColor = P.filet,
                        activeTickColor = P.surAccent.copy(alpha = 0.6f), inactiveTickColor = P.textePale.copy(alpha = 0.5f),
                    ),
                    modifier = Modifier.weight(1f).padding(horizontal = 10.dp),
                )
                Text("A", color = P.textePale, fontSize = 20.sp)
            }
            Column(
                // The thread background; in Glass, the glass tint (the thread is a white veil,
                // the received bubble wouldn't show on the white card).
                Modifier.fillMaxWidth().clip(forme(14.dp)).background(if (P.clair && !P.retro) P.filet else P.fil)
                    .let { if (P.retro) it.border(1.dp, P.traitFin, forme(14.dp)) else it }.padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                val taille = (15f * actuelle).sp
                val ligne = (20f * actuelle).sp
                // Live and Sirène: the thread without bubbles.
                if (P.retro) {
                    LigneExemple("Camille", moi = false, t("On se voit au chalet vendredi ?"), taille, "19:24")
                    LigneExemple(null, moi = true, t("Oui ! J'apporte les guimauves."), taille, "19:25")
                    return@Column
                }
                Text(
                    t("On se voit au chalet vendredi ?"), color = P.texteFort, fontSize = taille, lineHeight = ligne,
                    // As in the thread: the received bubble's border (Glass, EGA).
                    modifier = Modifier.clip(forme(18.dp)).background(P.surface)
                        .let { if (P.bordBulle.alpha > 0f) it.border(1.dp, P.bordBulle, forme(18.dp)) else it }
                        .padding(horizontal = 13.dp, vertical = 8.dp),
                )
                Text(
                    t("Oui ! J'apporte les guimauves."), color = P.surAccent, fontSize = taille, lineHeight = ligne,
                    modifier = Modifier.align(Alignment.End).clip(forme(18.dp)).background(P.degrade)
                        .padding(horizontal = 13.dp, vertical = 8.dp),
                )
            }
            Text(t("Texte des messages : %d %%").format((actuelle * 100).roundToInt()), color = P.textePale, fontSize = 12.sp)
            // Right under the slider: the conversation list, bigger.
            val ctx = androidx.compose.ui.platform.LocalContext.current
            Row(
                Modifier.fillMaxWidth().clip(forme(10.dp)).clickable { Taille.choisir(ctx, !Taille.listeGrosse) }
                    .padding(vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                androidx.compose.material3.Checkbox(
                    modifier = Modifier.padding(end = 4.dp),
                    checked = Taille.listeGrosse, onCheckedChange = { Taille.choisir(ctx, it) },
                    colors = androidx.compose.material3.CheckboxDefaults.colors(
                        checkedColor = P.accent, uncheckedColor = P.textePale, checkmarkColor = P.surAccent,
                    ),
                )
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        t("Liste des conversations plus grosse"), color = P.texteFort, fontSize = 15.sp,
                        lineHeight = 18.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        t("Noms, aperçus et Head plus gros"), color = P.textePale, fontSize = 12.sp,
                        lineHeight = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
    Spacer(Modifier.height(4.dp))
}

/**
 * Settings → Appearance → Head grid: 3, 4, 5 or 6 wide,
 * each choice with its small diagram. Device-specific (Marques.headGrille).
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
private fun ChoixGrilleHead() {
    val choisie = ca.jasette.android.Marques.headGrille
    Text(t("Grille du Head"), color = P.textePale, fontSize = 13.sp)
    Groupe {
        // The four choices on a single line, sharing the width.
        Row(
            Modifier.fillMaxWidth().padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            for (g in ca.jasette.android.Marques.GRILLES) {
                val actif = g == choisie
                Column(
                    Modifier.weight(1f).clip(forme(12.dp))
                        .border(if (actif) 2.dp else 1.dp, if (actif) P.accent else P.filet, forme(12.dp))
                        .clickable { ca.jasette.android.Marques.choisirHeadGrille(g) }
                        .padding(vertical = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    SchemaGrille(g, if (actif) P.accent else P.textePale)
                    Spacer(Modifier.height(6.dp))
                    Text(
                        t("%d de large").format(ca.jasette.android.Marques.colonnes(g)),
                        color = if (actif) P.texteFort else P.texte, fontSize = 11.sp,
                        fontWeight = if (actif) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1, softWrap = false,
                    )
                }
            }
        }
        Text(
            t("Le nombre d'avatars par rangée ; il y a autant de rangées qu'il faut pour tout le Head."),
            color = P.textePale, fontSize = 12.sp,
            modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
        )
    }
}

/**
 * Settings → Appearance → Head widget: the indicators' rim on the home
 * screen (WidgetHead.kt), transparent (cut out), white or black.
 */
@Composable
private fun ChoixBordureWidget() {
    val choisie = ca.jasette.android.Marques.widgetBordure
    Spacer(Modifier.height(12.dp))
    Text(t("Widget Head : contour des indicateurs"), color = P.textePale, fontSize = 13.sp)
    Groupe {
        Row(
            Modifier.fillMaxWidth().padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            for (b in ca.jasette.android.Marques.BORDURES_WIDGET) {
                val actif = b == choisie
                Column(
                    Modifier.weight(1f).clip(forme(12.dp))
                        .border(if (actif) 2.dp else 1.dp, if (actif) P.accent else P.filet, forme(12.dp))
                        .clickable { ca.jasette.android.Marques.choisirWidgetBordure(b) }
                        .padding(vertical = 10.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text(
                        t(when (b) { "blanc" -> "Blanc"; "noir" -> "Noir"; else -> "Transparent" }),
                        color = if (actif) P.texteFort else P.texte, fontSize = 13.sp,
                        fontWeight = if (actif) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1, softWrap = false,
                    )
                }
            }
        }
        Text(
            t("Le contour des points, ✨ et logos du widget sur l'écran d'accueil. Transparent : il découpe l'avatar et laisse voir le fond d'écran."),
            color = P.textePale, fontSize = 12.sp,
            modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
        )
    }
}

/** A grid's diagram: one circle per cell, on two rows. */
@Composable
private fun SchemaGrille(grille: String, couleur: androidx.compose.ui.graphics.Color) {
    val colonnes = ca.jasette.android.Marques.colonnes(grille)
    androidx.compose.foundation.Canvas(Modifier.size(width = 50.dp, height = 30.dp)) {
        // The chosen columns, on two rows (the height follows the Head).
        val rangees = 2
        val cote = minOf(size.width / colonnes, size.height / rangees)
        val r = cote * 0.36f
        val x0 = (size.width - cote * colonnes) / 2
        val y0 = (size.height - cote * rangees) / 2
        for (y in 0 until rangees) for (x in 0 until colonnes) {
            drawCircle(
                couleur, r,
                androidx.compose.ui.geometry.Offset(x0 + cote * (x + 0.5f), y0 + cote * (y + 0.5f)),
            )
        }
    }
}
