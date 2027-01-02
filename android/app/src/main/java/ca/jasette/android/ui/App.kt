package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import android.app.Activity
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Search
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.layout.imePadding
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.focus.focusRequester
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.key
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ContactTrouve
import ca.jasette.android.Contacts
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.espaceDe
import ca.jasette.android.Marques
import ca.jasette.android.Service
import ca.jasette.android.RechercheMessages
import ca.jasette.android.t
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Phone
import kotlinx.coroutines.launch

/** The app's screens (no navigation library: a very simple stack). */
sealed interface Ecran {
    /** The list, with the open conversation (`ouverte` in [App]) full screen or on the right. */
    data object Liste : Ecran
    data object Reglages : Ecran
    /** Settings → Jasette server (also opened by « Client » on the welcome screen). */
    data object Serveur : Ecran
    /** A service's login window; [plateforme]: messenger, facebook or instagram. */
    data class Connexion(val service: Service, val plateforme: String) : Ecran
}

/** What the list shows (the desktop's `enum Vue`). */
sealed interface Vue {
    data object Tout : Vue
    data object Favoris : Vue
    data object Archives : Vue
    /** The Groups tab: servers, channels and communities (PROTOCOLE.md §5.13; Groupes.kt). */
    data object Groupes : Vue
    data class DuService(val service: Service, val compte: String? = null) : Vue {
        fun contient(id: String) = Service.de(id) == service && (compte == null || compte == ca.jasette.android.numeroCompte(id))
        val libelle get() = nomTuile(service) + (Ouverts.rang(service, compte)?.let { " ($it)" } ?: "")
    }
    /** The Private list: only in [ca.jasette.android.PriveActivity], unlocked. */
    data object Privees : Vue
}

/** Wide screen (unfolded Fold, tablet): the rail on the left rather than the bottom bar. */
const val LARGEUR_RAIL = 600

@Composable
fun App(activite: Activity, prive: Boolean = false) {
    Taille.charger(activite)
    Pastilles.charger(activite)
    ServicesCaches.charger(activite)
    var pile by remember { mutableStateOf(listOf<Ecran>(Ecran.Liste)) }
    var vue by remember { mutableStateOf<Vue>(if (prive) Vue.Privees else Vue.Tout) }
    val active = vue as? Vue.DuService
    val profils = active?.let { Ouverts.profils(it.service) }.orEmpty()
    LaunchedEffect(profils, active) {
        if (active != null && profils.none { it.id == active.compte }) {
            vue = Vue.DuService(active.service, profils.firstOrNull()?.id)
        }
    }
    // The open conversation: on the right with two panes, otherwise full screen.
    // It survives folding or unfolding (the activity is not recreated).
    var ouverte by remember { mutableStateOf<String?>(null) }
    // Private list: a conversation that became private (here or by sync) leaves
    // the normal app; in the Private view, one that no longer is leaves it.
    val horsVue = ouverte?.let { Marques.estPrivee(it) != prive } == true
    LaunchedEffect(horsVue) { if (horsVue) ouverte = null }
    val ecran = pile.last()
    val largeur = LocalConfiguration.current.screenWidthDp
    val large = largeur >= LARGEUR_RAIL
    val volets = large && Marques.deuxVolets
    fun aller(e: Ecran) {
        if (e is Ecran.Connexion) Depot.ciblerConnexion(e.service, e.plateforme)
        pile = pile + e
    }
    // The Settings section to open directly (null: the section list).
    var sectionReglages by remember { mutableStateOf<SectionReglages?>(null) }
    fun ouvrirReglages(s: SectionReglages?) {
        sectionReglages = s
        aller(Ecran.Reglages)
    }
    fun retour() {
        if (ecran is Ecran.Connexion) Depot.ciblerConnexion(ecran.service, "")
        if (pile.size > 1) pile = pile.dropLast(1) else if (ouverte != null && !volets) ouverte = null
    }
    BackHandler(enabled = pile.size > 1 || (ouverte != null && !volets)) { retour() }

    // The phone's contacts: reread at each return to the foreground (without
    // ever asking for the permission here; only if it is already granted).
    androidx.lifecycle.compose.LifecycleEventEffect(androidx.lifecycle.Lifecycle.Event.ON_START) {
        Contacts.auPremierPlan(activite)
    }

    // « Afficher » under the inbox: conversations older
    // than Marques.cacherApresJours are shown until the view is left
    // (kept here: opening a conversation on a phone doesn't hide them again).
    var anciennesMontrees by remember { mutableStateOf(false) }
    LaunchedEffect(vue) { if (vue != Vue.Tout) anciennesMontrees = false }

    // Groups: the open parent space (its prefixed id, unique across services:
    // "d:g123", "w:4101@g.us"), or null: the list of services. Kept here: it survives opening a room on a phone.
    var espaceGroupes by remember { mutableStateOf<String?>(null) }

    fun choisirVue(v: Vue) {
        vue = v
        espaceGroupes = null
        pile = listOf(Ecran.Liste)
        if (!volets) ouverte = null
    }

    // A notification tapped (or a new conversation): open the thread.
    val aOuvrir = Depot.aOuvrir
    LaunchedEffect(aOuvrir) {
        if (prive) return@LaunchedEffect
        if (aOuvrir != null && Marques.estPrivee(aOuvrir)) {
            Depot.aOuvrir = null
        } else if (aOuvrir != null) {
            pile = listOf(Ecran.Liste)
            // A large space (§5.13) opens from the Groups tab, in its
            // parent space if it has one: it is never in the inbox.
            val espace = Depot.convs.firstOrNull { it.id == aOuvrir && it.large }
            vue = if (espace != null) Vue.Groupes else Vue.Tout
            espaceGroupes = espace?.let { espaceDe(it, Depot.groupes) }
            ouverte = aOuvrir
            Depot.aOuvrir = null
        }
    }

    val liste: @Composable () -> Unit = {
        if (vue == Vue.Groupes) Groupes(
            choisie = if (volets) ouverte else null,
            large = large,
            espace = espaceGroupes,
            ouvrirEspace = { espaceGroupes = it },
            ouvrir = { ouverte = it },
            retiree = { if (ouverte == it) ouverte = null },
            choisirVue = ::choisirVue,
            reglages = ::ouvrirReglages,
        ) else Liste(
            vue = vue,
            choisie = if (volets) ouverte else null,
            large = large,
            ouvrir = { id ->
                val externe = Assistant.externe(id)
                if (externe != null && Depot.conv(id)?.readOnly == true) externe.ouvrir(activite)
                else ouverte = id
            },
            retiree = { if (ouverte == it) ouverte = null },
            choisirVue = ::choisirVue,
            reglages = ::ouvrirReglages,
            verrouiller = if (prive) ({ ca.jasette.android.Prive.verrouiller() }) else null,
            serveur = { aller(Ecran.Serveur) },
            connecter = { s, p -> aller(Ecran.Connexion(s, p)) },
            anciennesMontrees = anciennesMontrees,
            montrerAnciennes = { anciennesMontrees = true },
        )
    }

    // The blur (Haze) state shared by the whole app; the window background is its
    // first source (flat fill and glass halos, under the blurred bars).
    val flou = dev.chrisbanes.haze.rememberHazeState()
    Box(Modifier.fillMaxSize()) {
    Box(Modifier.fillMaxSize().sourceFlou(flou, FLOU_FOND, z = 0f).fondFenetre())
    androidx.compose.runtime.CompositionLocalProvider(LocalFlou provides flou) {
    Row(Modifier.fillMaxSize()) {
        if (large && ecran !is Ecran.Connexion && !prive) {
            Rail(
                vue = vue,
                enReglages = ecran == Ecran.Reglages || ecran == Ecran.Serveur,
                choisir = ::choisirVue,
                reglages = {
                    if (ecran != Ecran.Reglages) {
                        sectionReglages = null
                        pile = listOf(Ecran.Liste, Ecran.Reglages)
                    }
                },
            )
        }
        Box(Modifier.weight(1f).fillMaxHeight()) {
            when (ecran) {
                Ecran.Liste -> {
                    val id = ouverte?.let(Depot::filLocal)
                    when {
                        volets -> Box(Modifier.fillMaxSize()) {
                          // The list in the middle (320 to 380 dp), the thread takes the rest.
                          val l = (largeur * 0.4f).coerceIn(320f, 380f).dp
                          // The ambient background of the open conversation's Mood (Mood.kt): under
                          // both panes, drawn BEFORE them. Its blobs spill under the list
                          // (transparent), which stays sharp on top; the thread doesn't redraw it.
                          val mood = id?.let { moodDeConv(it) }
                          if (mood != null) {
                              Box(Modifier.matchParentSize().fondMood(mood, P.clair, gauche = l + 1.dp).sourceFlou(flou, FLOU_MOOD, z = 0.5f)) { MoodWallpaper(mood.custom, Modifier.matchParentSize().padding(start = l + 1.dp)) }
                          }
                          Row(Modifier.fillMaxSize()) {
                            Box(Modifier.width(l).fillMaxHeight()) { liste() }
                            VerticalDivider(color = P.traitFin)
                            // With a Mood, the pane lets the ambient background underneath show.
                            Box(Modifier.weight(1f).fillMaxHeight().clipToBounds().background(if (mood != null) androidx.compose.ui.graphics.Color.Transparent else P.fil)) {
                                if (id != null) {
                                    key(id) {
                                        Fil(
                                            activite, id, retour = { ouverte = null }, volet = true, retiree = { ouverte = null },
                                            reglages = { ouvrirReglages(SectionReglages.COMPTES) },
                                        )
                                    }
                                } else {
                                    VoletVide()
                                }
                            }
                          }
                        }
                        id != null -> key(id) {
                            Fil(activite, id, retour = { ouverte = null }, retiree = { ouverte = null }, reglages = { ouvrirReglages(SectionReglages.COMPTES) })
                        }
                        else -> liste()
                    }
                }
                Ecran.Reglages -> Reglages(
                    retour = ::retour,
                    connecter = { s, p -> aller(Ecran.Connexion(s, p)) },
                    serveur = { aller(Ecran.Serveur) },
                    section = sectionReglages,
                    choisir = { sectionReglages = it },
                    // The Spam folder (SpamUi.kt): the conversation opens as usual.
                    ouvrirConv = { id ->
                        pile = listOf(Ecran.Liste)
                        ouverte = id
                    },
                )
                Ecran.Serveur -> ServeurJasette(retour = ::retour)
                // WhatsApp and Signal: QR code or code to type; the others: the web window (X: then its code).
                // Telegram: number and code, or QR code (Telegram.kt).
                is Ecran.Connexion -> if (ecran.service == Service.TELEGRAM) {
                    AssociationTelegram(fini = ::retour)
                } else if (ecran.service == Service.BLUESKY) {
                    // Bluesky: handle and app password (Bluesky.kt).
                    AssociationBluesky(fini = ::retour)
                } else if (ecran.service == Service.DISCORD) {
                    // Discord: QR code or token (Discord.kt).
                    AssociationDiscord(fini = ::retour)
                } else if (ecran.service == Service.WHATSAPP || ecran.service == Service.SIGNAL) {
                    Association(ecran.service, ecran.plateforme, fini = ::retour)
                } else if (formulaireOuvert(ecran.service, ecran.plateforme)) {
                    // IRC, Matrix, Mastodon, XMPP, Zulip and GroupMe's token: forms (ui/Ouverts.kt).
                    ConnexionOuverte(ecran.service, ecran.plateforme, fini = ::retour)
                } else {
                    Connexion(ecran.service, ecran.plateforme, fini = ::retour)
                }
            }
        }
    }
    }
    }
}

/** Under the inbox: « N conversations plus anciennes cachées · Afficher ». */
@Composable
private fun LigneAnciennes(n: Int, afficher: () -> Unit) {
    val texte = if (n == 1) t("1 conversation plus ancienne cachée") else "$n ${t("conversations plus anciennes cachées")}"
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text("$texte · ", color = P.textePale, fontSize = 13.sp)
        Text(
            t("Afficher"), color = P.accent, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
            modifier = Modifier.clickable(onClick = afficher).padding(vertical = 4.dp),
        )
    }
}

/** The right pane with no conversation open. */
@Composable
private fun VoletVide() {
    Column(
        Modifier.fillMaxSize(),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(
            androidx.compose.ui.res.painterResource(ca.jasette.android.R.drawable.ic_notif), null,
            tint = P.choisi, modifier = Modifier.size(72.dp),
        )
        Spacer(Modifier.size(14.dp))
        Text(t("Choisissez une conversation"), color = P.textePale, fontSize = 15.sp)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Liste(
    vue: Vue,
    choisie: String?,
    large: Boolean,
    ouvrir: (String) -> Unit,
    retiree: (String) -> Unit,
    choisirVue: (Vue) -> Unit,
    reglages: (SectionReglages?) -> Unit,
    verrouiller: (() -> Unit)?,
    serveur: () -> Unit,
    connecter: (Service, String) -> Unit,
    anciennesMontrees: Boolean,
    montrerAnciennes: () -> Unit,
) {
    var reorganiser by remember { mutableStateOf(false) }
    var filtre by remember { mutableStateOf("") }
    // The open automatic group (Codes, Promotions, Reviews), in the inbox.
    var groupeOuvert by remember { mutableStateOf<ca.jasette.android.GroupeAuto?>(null) }
    // Search, hidden at rest: pull the list down (from the top) to
    // slide it into place, or tap the magnifier. See [tirerPourChercher].
    var rechercheOuverte by remember { mutableStateOf(false) }
    // The field takes focus (keyboard) only if opened by the magnifier.
    var focaliser by remember { mutableStateOf(false) }
    val focus = androidx.compose.ui.platform.LocalFocusManager.current
    fun fermerRecherche() {
        if (rechercheOuverte) focus.clearFocus()
        rechercheOuverte = false
        focaliser = false
        filtre = ""
    }
    // A service's view: back returns to « Tout » (declared before the search's
    // back handler: an open search closes first).
    BackHandler(enabled = vue is Vue.DuService) { choisirVue(Vue.Tout) }
    // Back to the inbox (back): the search closes, emptied.
    BackHandler(enabled = rechercheOuverte || filtre.isNotEmpty()) { fermerRecherche() }
    // Two panes: closing the right conversation also closes the search. (On a
    // phone, the list leaves the screen during the conversation and comes back closed.)
    val choisieAvant = remember { arrayOfNulls<String>(1) }
    LaunchedEffect(choisie) {
        if (choisie == null && choisieAvant[0] != null) fermerRecherche()
        choisieAvant[0] = choisie
    }
    var photos by remember { mutableStateOf(false) }
    var nouveau by remember { mutableStateOf(false) }
    // The swipes' bottom bar: « Conversation archivée · Annuler », etc.
    val barreMessages = remember { androidx.compose.material3.SnackbarHostState() }
    val portee = androidx.compose.runtime.rememberCoroutineScope()
    fun annoncer(message: String, annuler: (() -> Unit)?) {
        portee.launch {
            barreMessages.currentSnackbarData?.dismiss()
            val r = barreMessages.showSnackbar(
                message, actionLabel = if (annuler != null) t("Annuler") else null,
                duration = androidx.compose.material3.SnackbarDuration.Short,
            )
            if (r == androidx.compose.material3.SnackbarResult.ActionPerformed) annuler?.invoke()
        }
    }
    // Back closes the open group first.
    BackHandler(enabled = groupeOuvert != null) { groupeOuvert = null }
    LaunchedEffect(vue) {
        reorganiser = false
        groupeOuvert = null
        fermerRecherche()
        if (vue == Vue.Archives) Depot.chargerArchives()
    }
    val titre = when (vue) {
        Vue.Tout -> t("Boîte de réception")
        Vue.Favoris -> t("Favoris")
        Vue.Archives -> t("Archives")
        Vue.Groupes -> t("Canaux")
        is Vue.DuService -> vue.libelle
        Vue.Privees -> t("Privées")
    }
    Scaffold(
        containerColor = P.ecran,
        topBar = {
            BarreHaut(
                title = {
                    Text(titre, fontWeight = FontWeight.Bold, fontSize = 22.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                },
                actions = {
                    // Stacking (Empiler.kt): stacked_off by default, stacked_on stacks a
                    // person's linked conversations; grayed while no one is linked.
                    // Same color on or off: only the drawing changes.
                    val ctxEmpiler = androidx.compose.ui.platform.LocalContext.current
                    remember { ca.jasette.android.Empiler.charger(ctxEmpiler) }
                    val liees = ca.jasette.android.Empiler.liees()
                    IconButton(onClick = { ca.jasette.android.Empiler.basculer() }, enabled = liees) {
                        Icon(
                            androidx.compose.ui.res.painterResource(
                                if (ca.jasette.android.Empiler.actif && liees) ca.jasette.android.R.drawable.stacked_on
                                else ca.jasette.android.R.drawable.stacked_off,
                            ),
                            t("Empiler les profils"),
                            tint = if (liees) P.iconeBarre else P.iconeBarre.copy(alpha = 0.35f),
                        )
                    }
                    if (vue == Vue.Tout) {
                        IconButton(onClick = { photos = true }) {
                            Icon(Icones.images, t("Médias"), tint = P.iconeBarre)
                        }
                    }
                    // The magnifier: the other access to search (and to close it).
                    IconButton(onClick = {
                        if (rechercheOuverte) {
                            fermerRecherche()
                        } else {
                            focaliser = true
                            rechercheOuverte = true
                        }
                    }) {
                        Icon(Icons.Filled.Search, t("Rechercher"), tint = if (rechercheOuverte) P.accentBarre else P.iconeBarre)
                    }
                    if (vue == Vue.Favoris && Marques.favorisAffiches.size > 1) {
                        IconButton(onClick = { reorganiser = !reorganiser }) {
                            if (reorganiser) {
                                Icon(Icons.Filled.Check, t("Terminé"), tint = P.accentBarre)
                            } else {
                                Icon(Icones.reorganiser, t("Réorganiser"), tint = P.iconeBarre)
                            }
                        }
                    }
                    // The Private view: a padlock to close it right away.
                    if (verrouiller != null) {
                        IconButton(onClick = verrouiller) { Icon(Icons.Filled.Lock, t("Verrouiller"), tint = P.iconeBarre) }
                    } else if (!large) {
                        // On a large screen, settings are at the bottom of the rail.
                        IconButton(onClick = { reglages(null) }) { Icon(Icons.Filled.Settings, t("Réglages"), tint = P.iconeBarre) }
                    }
                },
                colors = barreCouleurs(),
            )
        },
        // The bottom bar floats over the list, blurred (see BarreBas).
        bottomBar = { if (!large && vue != Vue.Privees) BarreBas(vue, choisirVue) },
        snackbarHost = {
            androidx.compose.material3.SnackbarHost(barreMessages) { d ->
                androidx.compose.material3.Snackbar(
                    d, shape = forme(12.dp), containerColor = P.menu, contentColor = P.texteFort,
                    actionColor = P.accent,
                )
            }
        },
        floatingActionButton = {
            // The liquid glass + (EGA square in EGA), see Flou.kt.
            if (!reorganiser && vue != Vue.Privees) BoutonNouveau { nouveau = true }
        },
    ) { marges ->
        // The services' archives and Jasette's, together; elsewhere, without them.
        // Favorites and pinned are all shown, loaded or not: those whose
        // conversation is absent (service off, not ready yet) come from the marks cache.
        // The search bar filters by name, members and preview (like `correspond`).
        val f = ca.jasette.android.plier(filtre.trim())
        val source = when (vue) {
            Vue.Archives -> Depot.toutesArchives
            Vue.Privees -> Depot.privees
            Vue.Favoris -> Marques.favorisAffiches.map { convMarquee(it) }
            // The inbox: without the large spaces kept in Groups (§5.13);
            // search, however, finds them too.
            else -> (if (f.isEmpty()) Depot.inbox else Depot.boite) + epinglesAbsentes()
        }
        val rang = { c: Conv -> Marques.epingles.indexOf(c.id).let { if (it < 0) Int.MAX_VALUE else it } }
        val filtrees = source.filter { c ->
            val dansVue = when (vue) {
                Vue.Favoris -> Marques.estFavori(c.id)
                is Vue.DuService -> vue.contient(c.id)
                else -> true
            }
            // A hidden service (Settings > Accounts): absent from the inbox, favorites and
            // archives, except in its own view and in search. Its marks remain.
            val cache = f.isEmpty() && vue !is Vue.DuService && vue != Vue.Privees && ServicesCaches.cache(c.service)
            // Private list: nowhere but in its view. Spam (Spam.kt): nowhere
            // in the list (no favorites, pinned, or search); Settings > Spam.
            !cache && dansVue && Marques.estPrivee(c.id) == (vue == Vue.Privees) && !Marques.estEcartee(c.id) && (f.isEmpty() || ca.jasette.android.plier(c.name).contains(f) || ca.jasette.android.plier(ca.jasette.android.nomAffiche(c)).contains(f) ||
                ca.jasette.android.plier(c.preview).contains(f) ||
                c.members.any { ca.jasette.android.plier(it).contains(f) })
        }
        // « Cacher les conversations plus anciennes de la boîte de réception »:
        // only the Inbox, without search (Favorites, Archives, services, Private and
        // the Head always show them). Pinned and unread stay.
        val jours = Marques.cacherApresJours
        val recentes = if (vue == Vue.Tout && f.isEmpty() && !anciennesMontrees && jours > 0) {
            val maintenant = System.currentTimeMillis()
            filtrees.filter { !ca.jasette.android.tropAncienne(it.time, it.unread, Marques.estEpinglee(it.id), jours, maintenant) }
        } else {
            filtrees
        }
        val cachees = filtrees.size - recentes.size
        // Stacked (Empiler.kt): the Inbox only, a person's linked conversations as one row.
        val (empilees, piles) = if (vue == Vue.Tout && ca.jasette.android.Empiler.actif) {
            ca.jasette.android.Empiler.empiler(recentes)
        } else {
            recentes to emptyMap()
        }
        // Pinned first, in pinning order; favorites in their order.
        val visibles = if (vue == Vue.Favoris) {
            filtrees.sortedBy { Marques.favorisAffiches.indexOf(it.id) }
        } else {
            empilees.sortedBy(rang)
        }
        val nbEpingles = if (vue == Vue.Favoris) 0 else visibles.count { rang(it) != Int.MAX_VALUE }
        // Automatic grouping (RegroupementAuto.kt): only the
        // inbox, without search, and if at least one group is checked (Settings).
        val regrouper = vue == Vue.Tout && f.isEmpty() && ca.jasette.android.RegroupementAuto.unActif
        val ouvert = groupeOuvert.takeIf { regrouper }
        val lignes: List<ca.jasette.android.LigneBoite> = when {
            ouvert != null -> visibles.drop(nbEpingles)
                .filter { ca.jasette.android.RegroupementAuto.groupeActif(it) == ouvert }
                .map { ca.jasette.android.LigneBoite.Conversation(it) }
            regrouper -> ca.jasette.android.repartir(visibles, nbEpingles, System.currentTimeMillis()) {
                ca.jasette.android.RegroupementAuto.groupeActif(it)
            }
            else -> visibles.map { ca.jasette.android.LigneBoite.Conversation(it) }
        }
        val nbTete = if (ouvert != null) 0 else nbEpingles
        // The Head: the grid at the top of the inbox, all its ids (loaded or from the cache).
        val head = if (vue == Vue.Tout && f.isEmpty() && ouvert == null) {
            Marques.headAffiche.filter { !Marques.estPrivee(it) && !Marques.estEcartee(it) && !ServicesCaches.cache(Service.de(it)) }.map { convMarquee(it) }
        } else {
            emptyList()
        }
        val reorg = reorganiser && vue == Vue.Favoris
        val mot = if (vue == Vue.Privees) "" else filtre.trim()
        LaunchedEffect(mot) { RechercheMessages.chercher(mot) }
        androidx.compose.runtime.DisposableEffect(Unit) {
            onDispose { RechercheMessages.effacer() }
        }
        val cible = vue as? Vue.DuService
        val messagesTrouves = RechercheMessages.visibles(mot, cible?.service, cible?.compte)
        LaunchedEffect(f, cible) {
            Depot.chercherContacts(if (f.length >= 2) filtre.trim() else "", cible?.let { setOf(it.service) }, cible?.compte)
        }
        // The list scrolls under the (blurred) bottom bar: the bottom margin becomes a
        // contentPadding, the last item stays reachable. Margins are read at measure time.
        val margesHaut = remember(marges) { MargesPartielles(marges, haut = true, bas = false) }
        val margesBas = remember(marges) { MargesPartielles(marges, haut = false, bas = true, cotes = false) }
        // Kept off-screen (one per view): when returning from a conversation, the
        // list resumes where it was instead of going back to the top.
        val etatListe = remember(vue) { PositionsListes.de(vue) }
        val tirage = tirerPourChercher(
            ouverte = rechercheOuverte,
            vide = filtre.isEmpty(),
            ouvrir = { focaliser = false; rechercheOuverte = true },
            fermer = ::fermerRecherche,
        )
        Column(Modifier.fillMaxSize().padding(margesHaut)) {
        // The field slides under the header (180 ms); in EGA and Sirène, it appears at once like the rest.
        androidx.compose.animation.AnimatedVisibility(
            rechercheOuverte,
            enter = if (P.sec) androidx.compose.animation.EnterTransition.None else
                androidx.compose.animation.expandVertically(androidx.compose.animation.core.tween(180)) +
                    androidx.compose.animation.fadeIn(androidx.compose.animation.core.tween(180)),
            exit = if (P.sec) androidx.compose.animation.ExitTransition.None else
                androidx.compose.animation.shrinkVertically(androidx.compose.animation.core.tween(160)) +
                    androidx.compose.animation.fadeOut(androidx.compose.animation.core.tween(160)),
        ) {
            ChampFiltre(filtre, focaliser) { filtre = it }
        }
        LazyColumn(
            Modifier.weight(1f).fillMaxWidth()
                .nestedScroll(tirage)
                // The top shadow, only once the list is scrolled (Flou.kt). The mask
                // first, the source next: the bar's blur sees the rows intact.
                .ombreHaut(etatListe)
                .sourceFlou(LocalFlou.current, FLOU_LISTE),
            state = etatListe,
            contentPadding = margesBas,
        ) {
            // The service chips (All, then each one): the per-service view on a narrow screen
            // (on a large screen, the rail has a tile per service). Hidden at rest: they
            // appear with search (pull the list down, or the magnifier), and
            // stay while a service is chosen, to be able to return to « Tout ».
            if ((rechercheOuverte || (!large && vue is Vue.DuService)) &&
                (vue == Vue.Tout || vue is Vue.DuService) &&
                (vuesServices().size > 1 || (Depot.smsActif && Depot.etat(Service.GOOGLE).associe))
            ) {
                item(key = "puces") { PucesInbox(vue, choisirVue) }
            }
            // Banners (Messenger PIN, no service on the server) lead to Accounts.
            // Only if there are any: a 0 px first item is skipped by the
            // LazyColumn (firstVisibleItemIndex = 1 at the very top), and the top shadow
            // stayed visible. Favorites escaped it: its list, shorter than the screen,
            // is snapped back to item 0.
            if (bannieresVisibles()) item(key = "bannieres") { Bannieres { reglages(SectionReglages.COMPTES) } }
            if (vue == Vue.Tout && ouvert == null && accueilVisible()) item { Accueil(serveur, connecter) }
            if (ouvert != null) {
                item(key = "entete-groupe") {
                    EnteteGroupe(ouvert, lignes.mapNotNull { (it as? ca.jasette.android.LigneBoite.Conversation)?.conv }) {
                        groupeOuvert = null
                    }
                }
            }
            val vide = when {
                ouvert != null && lignes.isEmpty() -> t("Aucune conversation dans ce groupe")
                ouvert != null -> null
                visibles.isNotEmpty() || messagesTrouves.isNotEmpty() || cachees > 0 -> null
                f.isNotEmpty() -> t("Aucun résultat")
                vue == Vue.Archives && Depot.archivesEnAttente -> t("Chargement des archives…")
                vue == Vue.Archives -> t("Aucune conversation archivée")
                vue == Vue.Privees -> t("Aucune conversation privée : ajoutez-en par le menu d'une conversation.")
                vue == Vue.Favoris && Marques.favoris.isEmpty() ->
                    t("Aucun favori : ajoutez-en par un appui long sur une conversation.")
                accueilVisible() -> null
                source.isEmpty() -> {
                    val connecte = Depot.services.any { Depot.etat(it).associe }
                    if (connecte) t("Chargement des conversations…") else t("Aucun compte connecté.")
                }
                else -> t("Aucune conversation")
            }
            if (vide != null) {
                item { Text(vide, color = P.textePale, modifier = Modifier.fillMaxWidth().padding(32.dp)) }
            }
            if (head.isNotEmpty()) item(key = "head") { Head(head, choisie, ouvrir, retiree) }
            itemsIndexed(lignes, key = { _, l ->
                when (l) {
                    is ca.jasette.android.LigneBoite.Conversation -> l.conv.id
                    is ca.jasette.android.LigneBoite.Rangee -> "groupe-auto-" + l.groupe.cle
                }
            }) { i, l ->
                Column {
                    // A bit of air below the pinned.
                    if (nbTete > 0 && i == nbTete) {
                        HorizontalDivider(Modifier.padding(horizontal = 16.dp, vertical = 6.dp), color = P.traitFin)
                    }
                    // An automatic group's row: tapping it opens it.
                    if (l is ca.jasette.android.LigneBoite.Rangee) {
                        RangeeGroupe(l.groupe, l.membres) { groupeOuvert = l.groupe }
                        return@Column
                    }
                    val c = (l as ca.jasette.android.LigneBoite.Conversation).conv
                    // Swipe right or left (Settings → Gestures); not in Reorder mode.
                    RangeeGlissable(
                        c,
                        // No swipe (archive, delete) on an absent conversation.
                        actif = !reorg && Depot.conv(c.id) != null,
                        ouvrir = { ouvrir(c.id) },
                        retiree = retiree,
                        annoncer = ::annoncer,
                        dansArchives = vue == Vue.Archives,
                    ) {
                        Rangee(
                            c,
                            choisie = c.id == choisie,
                            epinglee = i < nbTete,
                            badge = vue !is Vue.DuService,
                            reorganiser = reorg,
                            retiree = retiree,
                            pile = piles[c.id] ?: 0,
                        ) { ouvrir(c.id) }
                    }
                }
            }
            // « N conversations plus anciennes cachées · Afficher » (until the view is left).
            if (cachees > 0) item(key = "anciennes") { LigneAnciennes(cachees, montrerAnciennes) }
            if (messagesTrouves.isNotEmpty()) {
                item(key = "messages-trouves") {
                    Text(t("Messages"), color = P.textePale, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(start = 16.dp, top = 14.dp, bottom = 4.dp))
                }
                items(messagesTrouves, key = { "msg:${it.conv.length}:${it.conv}:${it.id}" }) { r ->
                    val c = Depot.conv(r.conv)
                    val service = Service.de(r.conv)
                    val nom = c?.let { ca.jasette.android.nomAffiche(it) } ?: t("Sans nom")
                    Suggestion("${Ouverts.nomFil(r.conv, nomTuile(service))} · $nom", r.extrait(mot), service, c) {
                        RechercheMessages.cible = r to mot
                        ouvrir(r.conv)
                    }
                }
            }
            // Search: also people found by Messenger, Instagram, WhatsApp and Signal
            // (the list only contains recent conversations).
            if (f.length >= 2 && vue != Vue.Privees) {
                // The phone's contacts first (with their photo), then the bridges' ones with no duplicate number.
                val tel = if (cible == null || cible.service == Service.GOOGLE) contactsTelephone(filtre) else emptyList()
                val trouvees = personnesPonts(tel, cible = cible)
                if (trouvees.isNotEmpty() || tel.isNotEmpty()) {
                    item(key = "personnes") {
                        Text(
                            t("Personnes"), color = P.textePale, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.padding(start = 16.dp, top = 14.dp, bottom = 4.dp),
                        )
                    }
                    items(tel, key = { "t-" + it.cle }) { c ->
                        Suggestion(c.nom, "${t("Contact")} · ${c.numero}", Service.GOOGLE, null, image = { PhotoContact(c.photo, 42.dp) }) {
                            filtre = ""
                            Depot.nouvelleConversation(Service.GOOGLE, c.envoi)
                        }
                    }
                    items(trouvees, key = { "p-" + it.first }) { (id, nom) ->
                        val s = Service.de(id)
                        val detail = detailPersonne(s, id)
                        Suggestion(nom, detail, s, null) {
                            filtre = ""
                            Depot.nouvelleConversation(s, id)
                        }
                    }
                } else if (Depot.rechercheContactsEnCours && visibles.isEmpty() && messagesTrouves.isEmpty()) {
                    item { Text(t("Recherche…"), color = P.textePale, modifier = Modifier.padding(start = 16.dp, top = 8.dp)) }
                }
            }
            // Room for the floating button.
            item { Spacer(Modifier.size(80.dp)) }
        }
        }
    }
    if (photos) Photos { photos = false }
    if (nouveau) NouveauMessage(vue as? Vue.DuService, fermer = { nouveau = false }, ouvrir = ouvrir)
}

/**
 * The detail of a person found: « Contact · numéro » for a phone
 * contact (Google Messages), otherwise the new conversation in its service.
 */
private fun detailPersonne(s: Service, id: String): String =
    // Several accounts: the one that would write.
    if (Ouverts.profils(s).isNotEmpty()) Ouverts.nomFil(id, s.court) else Depot.comptesTrouves[id]?.let { "${s.court} · $it" } ?: detailNouvelle(s, id)

private fun detailNouvelle(s: Service, id: String): String = when (s) {
    Service.GOOGLE -> "${t("Contact")} · ${Depot.numerosContacts[id] ?: id}"
    Service.INSTAGRAM -> t("Nouvelle conversation Instagram")
    Service.THREADS -> t("Nouvelle conversation Threads")
    Service.MESSENGER -> t("Nouvelle conversation Messenger")
    Service.WHATSAPP -> t("Nouvelle conversation WhatsApp")
    Service.SIGNAL -> t("Nouvelle conversation Signal")
    Service.X -> t("Nouvelle conversation X")
    Service.TELEGRAM -> t("Nouvelle conversation Telegram")
    Service.BLUESKY -> t("Nouvelle conversation Bluesky")
    Service.DISCORD -> t("Nouvelle conversation Discord")
    Service.REDDIT -> t("Nouvelle conversation Reddit")
    Service.TIKTOK -> t("Nouvelle conversation TikTok")
    Service.LINKEDIN -> t("Nouvelle conversation LinkedIn")
    Service.SNAPCHAT -> t("Nouvelle conversation Snapchat")
    Service.CLAUDE -> "Claude"
    Service.IMESSAGE -> t("Nouvelle conversation iMessage")
    Service.SLACK -> t("Nouvelle conversation Slack")
    Service.GROUPME -> t("Nouvelle conversation GroupMe")
    Service.IRC -> t("Nouvelle conversation IRC")
    Service.MATRIX -> t("Nouvelle conversation Matrix")
    Service.MASTODON -> t("Nouvelle conversation Mastodon")
    Service.XMPP -> t("Nouvelle conversation XMPP")
    Service.ZULIP -> t("Nouvelle conversation Zulip")
}

/**
 * The phone's contacts matching [texte] (read on the spot, never
 * sent): only if Google Messages is connected, and without those that
 * already have a one-to-one Google conversation.
 */
private fun contactsTelephone(texte: String): List<ContactTrouve> {
    if (!Contacts.permis || !Depot.etat(Service.GOOGLE).associe) return emptyList()
    val existants = (Depot.convs + Depot.archives)
        .filter { !it.group && it.service == Service.GOOGLE && !Marques.estPrivee(it.id) }
        .map { Contacts.cleDe(it.number) }.filter { it.isNotEmpty() }.toSet()
    return Contacts.chercher(texte).filter { it.cle !in existants }
}

/** People found by the bridges, with no conversation here nor duplicate (by number) of a phone contact. */
private fun personnesPonts(tel: List<ContactTrouve>, avecConvs: Boolean = false, cible: Vue.DuService? = null): List<Pair<String, String>> {
    val cles = tel.map { it.cle }.toSet()
    return Depot.resultatsMeta.filter { (id, _) ->
        (cible == null || cible.contient(id)) && (avecConvs || Depot.conv(id) == null) &&
            !(Service.de(id) == Service.GOOGLE && Contacts.cleDe(Depot.numerosContacts[id] ?: id) in cles)
    }.let { if (avecConvs) it else ca.jasette.android.partEgale(it, 8) }
}

/**
 * Pull to search (like iOS messaging apps): the list already at the very top,
 * pulled down beyond 56 dp, opens search (small vibration at the threshold).
 * Only overscroll counts: a gesture that first scrolled the list opens
 * nothing, and nothing is consumed (scrolling, edge stretch and the rows'
 * horizontal swipes stay intact). Scrolling down (24 dp) with the field
 * empty closes it; with text, it stays.
 */
@Composable
private fun tirerPourChercher(
    ouverte: Boolean,
    vide: Boolean,
    ouvrir: () -> Unit,
    fermer: () -> Unit,
): androidx.compose.ui.input.nestedscroll.NestedScrollConnection {
    val densite = androidx.compose.ui.platform.LocalDensity.current
    val seuilOuvrir = with(densite) { 56.dp.toPx() }
    val seuilFermer = with(densite) { 24.dp.toPx() }
    val haptique = androidx.compose.ui.platform.LocalHapticFeedback.current
    val estOuverte by androidx.compose.runtime.rememberUpdatedState(ouverte)
    val estVide by androidx.compose.runtime.rememberUpdatedState(vide)
    val surOuvrir by androidx.compose.runtime.rememberUpdatedState(ouvrir)
    val surFermer by androidx.compose.runtime.rememberUpdatedState(fermer)
    return remember(seuilOuvrir, seuilFermer, haptique) {
        object : androidx.compose.ui.input.nestedscroll.NestedScrollConnection {
            var tire = 0f
            var descendu = 0f
            // The current gesture scrolled the list: no opening before the next one.
            var bloque = false

            override fun onPreScroll(
                available: androidx.compose.ui.geometry.Offset,
                source: androidx.compose.ui.input.nestedscroll.NestedScrollSource,
            ): androidx.compose.ui.geometry.Offset {
                if (source != androidx.compose.ui.input.nestedscroll.NestedScrollSource.UserInput) {
                    return androidx.compose.ui.geometry.Offset.Zero
                }
                if (available.y < 0f) {
                    tire = 0f
                    if (estOuverte && estVide) {
                        descendu -= available.y
                        if (descendu > seuilFermer) {
                            descendu = 0f
                            surFermer()
                        }
                    }
                } else {
                    descendu = 0f
                }
                return androidx.compose.ui.geometry.Offset.Zero
            }

            override fun onPostScroll(
                consumed: androidx.compose.ui.geometry.Offset,
                available: androidx.compose.ui.geometry.Offset,
                source: androidx.compose.ui.input.nestedscroll.NestedScrollSource,
            ): androidx.compose.ui.geometry.Offset {
                if (source != androidx.compose.ui.input.nestedscroll.NestedScrollSource.UserInput) {
                    return androidx.compose.ui.geometry.Offset.Zero
                }
                if (consumed.y != 0f) {
                    bloque = true
                    tire = 0f
                } else if (available.y > 0f && !bloque && !estOuverte) {
                    tire += available.y
                    if (tire > seuilOuvrir) {
                        tire = 0f
                        bloque = true
                        haptique.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.GestureThresholdActivate)
                        surOuvrir()
                    }
                }
                return androidx.compose.ui.geometry.Offset.Zero
            }

            // Finger lifted (with or without fling): the next gesture starts from zero.
            override suspend fun onPreFling(available: androidx.compose.ui.unit.Velocity): androidx.compose.ui.unit.Velocity {
                tire = 0f
                descendu = 0f
                bloque = false
                return androidx.compose.ui.unit.Velocity.Zero
            }
        }
    }
}

/** The search bar, under the header when open; [focaliser]: the keyboard right away. */
@Composable
internal fun ChampFiltre(texte: String, focaliser: Boolean, surSurface: Boolean = false, changer: (String) -> Unit) {
    val demande = remember { androidx.compose.ui.focus.FocusRequester() }
    LaunchedEffect(Unit) { if (focaliser) runCatching { demande.requestFocus() } }
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)
            .let { if (surSurface) it.champSurface() else it.champRond() }
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Filled.Search, null, tint = P.textePale, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(8.dp))
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (texte.isEmpty()) Text(t("Rechercher"), color = P.textePale, fontSize = 15.sp)
            BasicTextField(
                texte, changer, singleLine = true,
                textStyle = TextStyle(color = P.texteFort, fontSize = 15.sp, fontFamily = P.police),
                cursorBrush = SolidColor(P.accent),
                modifier = Modifier.fillMaxWidth().focusRequester(demande),
            )
        }
        if (texte.isNotEmpty()) {
            Icon(
                Icons.Filled.Close, t("Effacer"), tint = P.textePale,
                modifier = Modifier.size(18.dp).clickable { changer("") },
            )
        }
    }
}

/**
 * New message (the desktop's `suggestions()`): « À : » suggests the
 * known conversations, people found by Messenger, Instagram,
 * WhatsApp and Signal (`search` command), and an SMS via Google Messages to the typed number. Each
 * suggestion carries its service's logo, to choose when it is ambiguous.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun NouveauMessage(cible: Vue.DuService?, fermer: () -> Unit, ouvrir: (String) -> Unit) {
    var texte by remember { mutableStateOf("") }
    // The service chip, group mode and the chosen people (NouveauGroupe.kt):
    // kept only while the screen is open (always « Tout » on opening).
    val numeros = cible?.let { Ouverts.numeros(it.service) }.orEmpty()
    var choix by remember(numeros) {
        val initial = ca.jasette.android.ChoixNouveau(sms = Depot.smsActif)
        mutableStateOf(if (cible?.compte != null && cible.compte in numeros) initial.avecFiltre(cible.service, cible.compte) else initial)
    }
    var nomGroupe by remember { mutableStateOf("") }
    // Second step: the group's photo, name, mood and emoji (GroupeNeuf.kt).
    var detailsGroupe by remember { mutableStateOf(false) }
    val haptique = androidx.compose.ui.platform.LocalHapticFeedback.current
    val focus = remember { androidx.compose.ui.focus.FocusRequester() }
    val ctx = androidx.compose.ui.platform.LocalContext.current
    // The first opening offers contacts access (with a short explanation).
    val demanderContacts = rememberDemandeContacts()
    LaunchedEffect(Unit) {
        focus.requestFocus()
        Contacts.demarrer(ctx)
        if (Contacts.proposerAuNouveau()) demanderContacts()
    }
    // Searching in the bridges: only those of the chosen chip.
    val interroges = Depot.services.filter { choix.montre(it) && Depot.pret(it) }.toSet()
    LaunchedEffect(texte, interroges, choix.compte) {
        Depot.chercherContacts(texte, interroges.takeIf { it.size < Depot.services.size }, choix.compte)
    }
    fun finir() {
        Depot.chercherContacts("")
        fermer()
    }
    /** Group mode: adds or removes a person; the field clears to search for the next one. */
    fun basculer(id: String, nom: String) {
        val apres = choix.basculer(id, nom)
        if (apres.choisis.size > choix.choisis.size) texte = ""
        choix = apres
    }
    /** Long press on a person: a group starts with them (their service), or they're added. */
    fun commencer(id: String?, nom: String) {
        val apres = id?.let { choix.commencer(it, nom) }
        haptique.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress)
        if (apres == null) {
            android.widget.Toast.makeText(ctx, t("Pas encore offert pour ce service"), android.widget.Toast.LENGTH_SHORT).show()
            return
        }
        if (apres.choisis.size > choix.choisis.size) texte = ""
        choix = apres
    }
    /** Can this person be checked for a group (their service creates groups, not a group)? */
    fun cochable(id: String?): Boolean =
        id != null && !ca.jasette.android.ChoixNouveau.idGroupe(id) && choix.creeGroupes(Service.de(id))
    val q = ca.jasette.android.plier(texte.trim())
    val numero = ca.jasette.android.estNumero(texte.trim())
    val pays = remember(ctx) {
        val tel = ctx.getSystemService(android.telephony.TelephonyManager::class.java)
        runCatching { tel?.simCountryIso.orEmpty() }.getOrDefault("")
            .ifBlank { java.util.Locale.getDefault().country }.uppercase(java.util.Locale.ROOT)
    }
    val groupe = choix.groupe
    androidx.compose.ui.window.Dialog(
        onDismissRequest = ::finir,
        properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false),
    ) {
        if (detailsGroupe && choix.pret) {
            EcranNouveauGroupe(choix, nomGroupe, retour = { nomGroupe = it; detailsGroupe = false }) { nom, photo, mood, emoji ->
                val s = choix.verrou ?: return@EcranNouveauGroupe
                Depot.creerGroupe(s, choix.membres, if (ca.jasette.android.ChoixNouveau.nommeGroupes(s)) nom else "", photo, mood, emoji)
                finir()
            }
            return@Dialog
        }
        Scaffold(
            modifier = Modifier.fondFenetre(),
            containerColor = P.ecran,
            topBar = {
                BarreHaut(
                    navigationIcon = { IconButton(onClick = ::finir) { Icon(Icons.Filled.Close, t("Fermer")) } },
                    title = { Text(t("Nouveau message"), fontWeight = FontWeight.Bold) },
                    colors = barreCouleurs(),
                )
            },
        ) { marges ->
            val etatContacts = androidx.compose.foundation.lazy.rememberLazyListState()
            LazyColumn(Modifier.fillMaxSize().padding(marges).imePadding().ombreHaut(etatContacts), state = etatContacts) {
                item {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp).champRond()
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(t("À :"), color = P.textePale, fontSize = 16.sp)
                        Spacer(Modifier.width(10.dp))
                        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                            if (texte.isEmpty()) Text(t("Nom ou numéro de téléphone"), color = P.textePale, fontSize = 16.sp)
                            BasicTextField(
                                texte, { texte = it }, singleLine = true,
                                textStyle = TextStyle(color = P.texteFort, fontSize = 16.sp, fontFamily = P.police),
                                cursorBrush = SolidColor(P.accent),
                                modifier = Modifier.fillMaxWidth().focusRequester(focus),
                            )
                        }
                    }
                }
                // The chips: All, then each connected service; « Créer un groupe »;
                // the chosen people and « Créer » (Nouveau.kt).
                item(key = "puces") {
                    // iMessage: no new conversation from here (Service.nouvelles).
                    PucesServices(choix, Depot.services.filter { Depot.etat(it).associe && it.nouvelles }) { s, n -> choix = choix.avecFiltre(s, n) }
                }
                if (choix.groupeOffert || choix.groupe) item(key = "groupe") {
                    LigneCreerGroupe(choix, Depot.services.filter { Depot.etat(it).associe && it.nouvelles && it.accepte("create_group") }) {
                        choix = choix.basculerGroupe()
                        if (!choix.groupe) nomGroupe = ""
                    }
                }
                if (groupe && choix.choisis.isNotEmpty()) {
                    item(key = "choisis") { PucesChoisis(choix) { basculer(it, "") } }
                    item(key = "creer") {
                        BarreCreer(choix) { detailsGroupe = true }
                    }
                }
                if (!groupe && choix.filtre == null) item(key = "assistants") {
                    ContactsIA(q, ::finir, ouvrir)
                }
                if (q.isEmpty()) return@LazyColumn
                // Conversations that already exist (not groups). In group mode, only
                // those whose id gives the person (ChoixNouveau.membreDeConv), checkable.
                val existantes = (Depot.convs + Depot.archives).filter { c ->
                    // Not Claude: never someone to write to (serveur/claude.go).
                    !c.group && !c.large && c.service != Service.CLAUDE && choix.montreId(c.id) && !Marques.estPrivee(c.id) && !Marques.estEcartee(c.id) &&
                        (!groupe || ca.jasette.android.ChoixNouveau.membreDeConv(c) != null) &&
                        (ca.jasette.android.plier(c.name).contains(q) || ca.jasette.android.plier(ca.jasette.android.nomAffiche(c)).contains(q) || c.members.any { ca.jasette.android.plier(it).contains(q) })
                }.distinctBy { it.id }.take(if (groupe) 12 else 6)
                val membresExistants = existantes.mapNotNull { ca.jasette.android.ChoixNouveau.membreDeConv(it) }.toSet()
                items(existantes, key = { "c-" + it.id }) { c ->
                    val membre = ca.jasette.android.ChoixNouveau.membreDeConv(c)
                    val nomC = ca.jasette.android.nomAffiche(c).ifEmpty { t("Sans nom") }
                    Suggestion(
                        nomC, Ouverts.nomFil(c.id, c.service.titre), c.service, c,
                        coche = if (cochable(membre)) choix.estChoisi(membre!!) else null,
                        appuiLong = { commencer(membre, nomC) },
                    ) {
                        if (groupe) {
                            if (membre != null) basculer(membre, nomC)
                        } else {
                            finir()
                            ouvrir(c.id)
                        }
                    }
                }
                // WhatsApp's directory only contains known conversations and saved
                // peers. Offer a direct address even when the search returned nothing.
                val wa = !groupe && choix.montre(Service.WHATSAPP) && Depot.pret(Service.WHATSAPP)
                val direct = if (wa && numero) ca.jasette.android.numeroWhatsApp(texte, pays) else null
                if (direct != null) for (profil in Ouverts.numeros(Service.WHATSAPP).filter { choix.compte == null || choix.compte == it }) item(key = "nouveau-wa-$profil") {
                    val suffixe = Ouverts.rang(Service.WHATSAPP, profil)?.let { " ($it)" }.orEmpty()
                    Suggestion(direct, t("Nouveau message par WhatsApp") + suffixe, Service.WHATSAPP, null) {
                        Depot.nouvelleConversation(Service.WHATSAPP, Ouverts.adresseDuService(Service.WHATSAPP, profil, direct))
                        finir()
                    }
                }
                val waTel = if (wa && choix.filtre == Service.WHATSAPP && direct == null) {
                    val connus = (Depot.convs + Depot.archives).asSequence().map { it.id } +
                        Depot.resultatsMeta.asSequence().map { it.first }
                    val numeros = connus.filter { choix.montreId(it) && it.startsWith(Service.WHATSAPP.prefixe) && it.endsWith("@s.whatsapp.net") }
                        .map { Contacts.cleDe(it.substringAfter("~").substringBefore("@")) }.toSet()
                    Contacts.chercher(texte).mapNotNull { c ->
                        val n = ca.jasette.android.numeroWhatsApp(c.envoi, pays)
                        if (n == null || c.cle in numeros) null else c to n
                    }
                } else emptyList()
                items(waTel, key = { "wa-t-" + it.first.cle }) { (c, n) ->
                    Suggestion(c.nom, "WhatsApp · $n", Service.WHATSAPP, null, image = { PhotoContact(c.photo, 42.dp) }) {
                        Depot.nouvelleConversation(Service.WHATSAPP, Ouverts.adresseDuService(Service.WHATSAPP, choix.compte, n))
                        finir()
                    }
                }
                // The phone's contacts (« Contact · numéro », with their photo).
                val tel = if (choix.montre(Service.GOOGLE)) contactsTelephone(texte) else emptyList()
                items(tel, key = { "t-" + it.cle }) { c ->
                    val coche = if (cochable(c.envoi)) choix.estChoisi(c.envoi) else null
                    Suggestion(c.nom, "${t("Contact")} · ${c.numero}", Service.GOOGLE, null, coche = coche, image = { PhotoContact(c.photo, 42.dp) }, appuiLong = { commencer(c.envoi, c.nom) }) {
                        if (groupe) {
                            basculer(c.envoi, c.nom)
                        } else {
                            Depot.nouvelleConversation(Service.GOOGLE, c.envoi)
                            finir()
                        }
                    }
                }
                // People found by the bridges, with no duplicate of a phone contact;
                // with no conversation here, except in group mode (never a group, then).
                val trouvees = personnesPonts(tel, avecConvs = groupe).filter { (id, _) ->
                    Service.de(id) != Service.CLAUDE && choix.montreId(id) && !(groupe && ca.jasette.android.ChoixNouveau.idGroupe(id)) &&
                        !(groupe && id in membresExistants)
                }.let { ca.jasette.android.partEgale(it, if (groupe) 12 else 8) }
                items(trouvees, key = { "m-" + it.first }) { (id, nom) ->
                    val s = Service.de(id)
                    val detail = if (groupe) Ouverts.nomFil(id, s.court) else detailPersonne(s, id)
                    Suggestion(nom, detail, s, null, coche = if (cochable(id)) choix.estChoisi(id) else null, appuiLong = { commencer(id, nom) }) {
                        if (groupe) {
                            basculer(id, nom)
                        } else {
                            Depot.nouvelleConversation(s, id)
                            finir()
                        }
                    }
                }
                // Snapchat: « Trouver de nouveaux amis », Snap's own user search, on a tap only.
                if (!groupe && Depot.pret(Service.SNAPCHAT) && choix.montre(Service.SNAPCHAT)) nouveauxAmisSnapchat(texte)
                // A number: an SMS via Google Messages (in group mode: a member).
                val sms = numero && Depot.etat(Service.GOOGLE).associe && choix.montre(Service.GOOGLE)
                if (sms) {
                    item(key = "sms") {
                        val n = texte.trim()
                        Suggestion(
                            n, if (Depot.smsActif) t("SMS du téléphone") else if (groupe) Service.GOOGLE.court else t("Nouveau message par Google Messages"), Service.GOOGLE, null,
                            coche = if (cochable(n)) choix.estChoisi(n) else null,
                            appuiLong = { commencer(n, n) },
                        ) {
                            if (groupe) {
                                basculer(n, n)
                            } else {
                                Depot.nouvelleConversation(Service.GOOGLE, n)
                                finir()
                            }
                        }
                    }
                }
                // An address typed as is (Matrix, Mastodon, XMPP, Zulip, IRC): `new` resolves it.
                val adresses = if (groupe) emptyList() else ca.jasette.android.Ouverts.adressesDirectes(texte)
                    .filter { Depot.etat(it).associe && it.nouvelles && choix.montre(it) }
                    // Several accounts: one row each, to choose which one writes.
                    .flatMap { s -> Ouverts.comptesPour(s).filter { choix.compte == null || it?.id == choix.compte }.map { s to it } }
                items(adresses, key = { "adr-" + it.first.cle + (it.second?.id ?: "") }) { (s, c) ->
                    val n = texte.trim()
                    Suggestion(n, if (c == null) detailNouvelle(s, n) else "${s.court} · ${c.adresse.ifEmpty { c.nom }}", s, null) {
                        Depot.nouvelleConversation(s, Ouverts.adresseDuService(s, c?.id, n))
                        finir()
                    }
                }
                if (existantes.isEmpty() && tel.isEmpty() && trouvees.isEmpty() && !sms && direct == null && waTel.isEmpty() && adresses.isEmpty()) {
                    item {
                        val cherche = q.length >= 2 && Depot.rechercheContactsEnCours
                        Text(
                            if (cherche) t("Recherche…") else t("Aucun résultat"),
                            color = P.textePale, modifier = Modifier.padding(24.dp),
                        )
                    }
                }
            }
        }
    }
}

@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
private fun Suggestion(
    nom: String,
    detail: String,
    s: Service,
    conv: Conv?,
    image: (@Composable () -> Unit)? = null,
    /** Is the person checked for a group (✓)? null when they can't be in one. */
    coche: Boolean? = null,
    /** Long press: starts a group with this person (or adds them). */
    appuiLong: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().let { if (coche == true) it.background(P.choisi) else it }
            .combinedClickable(onClick = onClick, onLongClick = appuiLong).padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (image != null) {
            image()
        } else if (conv != null) {
            // A story's ring (§5.15): tapping opens it, except in group mode (we check).
            Avatar(conv, 42.dp, groupeAuto = ca.jasette.android.RegroupementAuto.groupe(conv), story = true, ouvrirStory = coche != true)
        } else {
            LogoService(s, 42.dp)
        }
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(nom, color = P.texteFort, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(detail, color = P.textePale, fontSize = 13.sp, maxLines = 1)
        }
        // The circle: checks the person (a group starts with them), even outside group mode.
        if (coche != null) {
            Box(
                Modifier.clip(formeRonde).clickable { (appuiLong ?: onClick)() }.padding(6.dp),
                contentAlignment = Alignment.Center,
            ) { Coche(coche) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun barreCouleurs(fond: androidx.compose.ui.graphics.Color = P.barre) = TopAppBarDefaults.topAppBarColors(
    containerColor = fond, scrolledContainerColor = fond,
    titleContentColor = P.texteBarre, navigationIconContentColor = P.iconeBarre, actionIconContentColor = P.iconeBarre,
)

/**
 * Is there at least one banner to show? The same conditions as [Bannieres]
 * (a banner added there must be added here too).
 */
private fun bannieresVisibles(): Boolean =
    Depot.erreur != null || Depot.emoji != null || Depot.besoinNip ||
        (ca.jasette.android.MiseAJour.carteVisible && ca.jasette.android.MiseAJour.disponible != null) ||
        (Depot.serveur != null && aucunCompte())

/** The banners at the top of the list: errors, Google pairing, Messenger PIN, no account. */
@Composable
private fun Bannieres(reglages: () -> Unit) {
    Column(Modifier.padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Depot.erreur?.let { e ->
            Bandeau(couleur = P.danger) {
                Text(e, color = P.texteFort, fontSize = 14.sp, modifier = Modifier.weight(1f))
                IconButton(onClick = { Depot.erreur = null }) { Icon(Icons.Filled.Close, t("Fermer"), tint = P.icone) }
            }
        }
        Depot.emoji?.let { e ->
            Bandeau(couleur = P.accent) {
                Text(e, fontSize = 40.sp)
                Spacer(Modifier.width(12.dp))
                Text(
                    t("Touche cet emoji dans Google Messages sur ton téléphone"),
                    color = P.texteFort, modifier = Modifier.weight(1f),
                )
            }
        }
        if (Depot.besoinNip) {
            Bandeau(couleur = P.accent, onClick = reglages) {
                Icon(Icons.Filled.Lock, null, tint = P.accent)
                Spacer(Modifier.width(12.dp))
                Text(
                    t("Messenger : entre ton NIP pour restaurer l'historique chiffré"),
                    color = P.texteFort, modifier = Modifier.weight(1f),
                )
            }
        }
        // A new version of Jasette (MiseAJourUi.kt).
        CarteMiseAJour()
        // Client mode with no service connected on the server.
        if (Depot.serveur != null && aucunCompte()) {
            Bandeau(couleur = P.accent, onClick = reglages) {
                Text(
                    t("Aucun service n'est connecté sur ton serveur Jasette. Connecte-les sur le serveur."),
                    color = P.texteFort, modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
fun Bandeau(
    couleur: androidx.compose.ui.graphics.Color,
    onClick: (() -> Unit)? = null,
    contenu: @Composable androidx.compose.foundation.layout.RowScope.() -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(top = 4.dp).carte(14.dp)
            .let { if (onClick != null) it.clickable(onClick = onClick) else it }
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(8.dp).clip(formeRonde).background(couleur))
        Spacer(Modifier.width(12.dp))
        contenu()
    }
}

/** No account connected (and all bridges have reported their state). */
private fun aucunCompte() =
    Depot.services.none { Depot.etat(it).associe || Depot.etat(it) == ca.jasette.android.Etat.DEMARRAGE }

/** The welcome screen shows as long as no account is connected, outside client mode. */
private fun accueilVisible() = Depot.serveur == null && aucunCompte()

/**
 * The first-launch welcome, as on desktop: first the mode (Client,
 * recommended on Android, or Standalone), then, in Standalone, the first service.
 * A language selector at the top: changing it updates the whole welcome screen.
 */
@Composable
private fun Accueil(serveur: () -> Unit, connecter: (Service, String) -> Unit) {
    Column(
        Modifier.fillMaxWidth().padding(12.dp).carte(18.dp).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                t("Bienvenue dans Jasette"), color = P.texteFort, fontSize = 20.sp, fontWeight = FontWeight.Bold,
                modifier = Modifier.weight(1f),
            )
        }
        SelecteurLangue()
        ChoixAppliSms()
        if (!Depot.accueilAutonome) {
            Text(t("Comment utiliser Jasette ici ?"), color = P.texte, fontSize = 14.sp)
            Groupe {
                ChoixRangee(
                    icone = Icons.Filled.Home,
                    titre = t("Client"),
                    badge = t("Recommandé"),
                    detail = if (Depot.autonomePossible) {
                        t("Se brancher à ton serveur Jasette, qui garde les sessions. Sur Android, Google Messages ne peut se connecter que de cette façon.")
                    } else {
                        t("Se brancher à ton serveur Jasette, qui garde les sessions.")
                    },
                    actif = false,
                    chevron = true,
                ) {
                    Depot.choixClient = true
                    Depot.erreurServeur = null
                    serveur()
                }
                androidx.compose.material3.HorizontalDivider(color = P.filet)
                ChoixRangee(
                    icone = Icons.Filled.Phone,
                    titre = t("Autonome"),
                    detail = if (Depot.autonomePossible) t("Ce téléphone se connecte lui-même à tes services (Messenger, Instagram).") else t("Ce téléphone se connecte lui-même à tes services."),
                    actif = false,
                    chevron = true,
                ) { Depot.accueilAutonome = true }
            }
        } else if (!Depot.autonomePossible) {
            // The « play » variant: standalone mode only points to the full version.
            AutonomeIndisponible()
            TextButton(shape = formeBouton, onClick = { Depot.accueilAutonome = false }) { Text(t("Changer de mode"), color = P.textePale) }
        } else {
            Text(t("Connecte un premier service :"), color = P.texte, fontSize = 14.sp)
            Groupe {
                for ((i, s) in Depot.services.withIndex()) {
                    if (i > 0) androidx.compose.material3.HorizontalDivider(color = P.filet)
                    Row(
                        Modifier.fillMaxWidth().clickable { connecter(s, s.cle) }.padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        LogoService(s, 34.dp)
                        Spacer(Modifier.width(14.dp))
                        Text(s.titre, color = P.texteFort, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = P.textePale)
                    }
                }
            }
            TextButton(shape = formeBouton, onClick = { Depot.accueilAutonome = false }) { Text(t("Changer de mode"), color = P.textePale) }
        }
    }
}

/** The scroll position of each list view, kept while a conversation is open. */
internal object PositionsListes {
    private val parVue = mutableMapOf<Any, androidx.compose.foundation.lazy.LazyListState>()
    fun de(vue: Any) = parVue.getOrPut(vue) { androidx.compose.foundation.lazy.LazyListState() }
}
