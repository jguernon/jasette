package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import ca.jasette.android.ligneApercu
import ca.jasette.android.nomAffiche
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.List
import androidx.compose.material.icons.automirrored.filled.ExitToApp
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material.icons.filled.Clear
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.Service
import ca.jasette.android.t
import ca.jasette.android.peutArchiver
import ca.jasette.android.peutSupprimer
import ca.jasette.android.refusArchiverSupprimer

/**
 * An action to do in the thread being opened, requested by the menu of a
 * conversation in the list: (id, "medias" or "recherche").
 */
object DemandeFil {
    var action by mutableStateOf<Pair<String, String>?>(null)
}

/** The list menu: Media and Search open the thread first. */
@Composable
fun MenuDeListe(c: Conv, ouvert: Boolean, fermer: () -> Unit, retiree: (String) -> Unit, ouvrir: () -> Unit) {
    MenuConversation(
        c, ouvert, fermer, retiree,
        medias = {
            DemandeFil.action = c.id to "medias"
            ouvrir()
        },
        rechercher = {
            DemandeFil.action = c.id to "recherche"
            ouvrir()
        },
    )
}

/** The number of unread conversations in a view (the rail badge). */
fun nonLus(v: Vue): Int = when (v) {
    // Hidden services (Settings > Accounts) don't count, except on their own icon.
    // The Inbox only counts what it shows (not the large spaces kept in Groups).
    // Grouped promotions (RegroupementAuto.kt) don't count.
    Vue.Tout -> Depot.inbox.count { it.unread && !ServicesCaches.cache(it.service) && !ca.jasette.android.RegroupementAuto.promo(it) }
    Vue.Favoris -> Marques.favorisAffiches.count { id ->
        !Marques.estPrivee(id) && !Marques.estEcartee(id) && !ServicesCaches.cache(Service.de(id)) && Depot.conv(id)?.unread == true
    }
    // « Pastille sur l'onglet Archives » / « … Canaux » unchecked (Settings → Appearance): none.
    Vue.Archives -> if (!Pastilles.archives) 0 else Depot.toutesArchives.count { it.unread && !ServicesCaches.cache(it.service) }
    is Vue.DuService -> Depot.inbox.count { v.contient(it.id) && it.unread }
    // Groups: unread large spaces (PROTOCOLE.md §5.13).
    Vue.Groupes -> if (!Pastilles.canaux) 0 else Depot.groupes.count { it.unread }
    Vue.Privees -> Depot.privees.count { it.unread }
}

/** The connected services, in the desktop rail's order. */
fun servicesConnectes(): List<Service> = Depot.services.filter { Depot.etat(it).associe }

internal fun vuesServices() = servicesConnectes().flatMap { s ->
    Ouverts.numeros(s).map { Vue.DuService(s, it) }
}

@Composable
private fun LogoProfil(v: Vue.DuService, taille: androidx.compose.ui.unit.Dp) {
    Box {
        LogoTuile(v.service, taille, gris = ServicesCaches.cache(v.service))
        Ouverts.rang(v.service, v.compte)?.let { n ->
            Box(Modifier.align(Alignment.TopStart).offset((-5).dp, (-5).dp)) { Pastille(n) }
        }
    }
}

/** An icon with the unread count badge. */
@Composable
private fun AvecPastille(n: Int, contenu: @Composable () -> Unit) {
    BadgedBox(badge = {
        if (n > 0) Pastille(if (n > 99) "99+" else "$n")
    }) { contenu() }
}

/** A count badge (unread): filled accent, white text; square in EGA. */
@Composable
fun Pastille(texte: String) {
    Box(
        Modifier.heightIn(min = 16.dp).widthIn(min = 16.dp).clip(formePilule).background(P.accentPlein)
            .padding(horizontal = 4.dp),
        contentAlignment = Alignment.Center,
    ) { Text(texte, color = P.surAccent, fontSize = 11.sp, lineHeight = 16.sp) }
}

/**
 * The icon of a rail or bottom bar item. In EGA, Material's
 * indicator (a pill) is replaced by a blue rectangle, square like the rest.
 */
@Composable
private fun IconeNav(choisi: Boolean, contenu: @Composable () -> Unit) {
    if (!P.ega) return contenu()
    Box(
        Modifier.background(if (choisi) P.choisi else androidx.compose.ui.graphics.Color.Transparent)
            .padding(horizontal = 20.dp, vertical = 4.dp),
        contentAlignment = Alignment.Center,
    ) { contenu() }
}

/** The rail's colors: Material's indicator, except in EGA (see [IconeNav]). */
private fun indicateur() = if (P.ega) androidx.compose.ui.graphics.Color.Transparent else P.selection

/** A conversation's service mark: its assistant's own on `y:…`. */
@Composable
fun LogoConv(id: String, s: Service, taille: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier) {
    if (s == Service.CLAUDE) {
        Image(
            painterResource(iconeConv(id, s)), nomServiceConv(id, s),
            modifier.size(taille).clip(formeLogo(taille)),
        )
    } else {
        LogoService(s, taille, modifier)
    }
}

/** The generic service tile, independent of the latest sender. */
@Composable
fun LogoTuile(s: Service, taille: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier, gris: Boolean = false) {
    if (s != Service.CLAUDE) {
        LogoService(s, taille, modifier, gris)
        return
    }
    Column(
        modifier.size(taille).clip(formeLogo(taille)).let { if (gris && !P.ega) it.alpha(0.4f) else it }
            .background(if (gris) Color.Gray else Color(0xFF1766D7)),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Icon(iconeEtincelles, null, Modifier.size(taille * 0.50f), tint = Color.White)
        val police = with(androidx.compose.ui.platform.LocalDensity.current) { (taille * 0.35f).toSp() }
        Text(t("IA"), color = Color.White, fontWeight = FontWeight.Bold, fontSize = police, lineHeight = police, maxLines = 1)
    }
}

/**
 * A service's logo. [gris]: a service hidden from the inbox,
 * desaturated at 40% opacity; in EGA, gray and opaque (no transparency).
 */
@Composable
fun LogoService(s: Service, taille: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier, gris: Boolean = false) {
    val filtre = if (gris) {
        androidx.compose.ui.graphics.ColorFilter.colorMatrix(androidx.compose.ui.graphics.ColorMatrix().apply { setToSaturation(0f) })
    } else {
        null
    }
    val icone = iconeService(s)
    Image(
        painterResource(icone), s.court,
        modifier.size(taille).clip(formeLogo(taille)).remplirLogo(icone).let { if (gris && !P.ega) it.alpha(0.4f) else it },
        colorFilter = filtre,
    )
}

/**
 * The left rail on a large screen (the desktop's `fn rail`): Inbox, Favorites,
 * Archives, a line, a tile per connected service, and Settings at the bottom.
 */
@Composable
fun Rail(vue: Vue, enReglages: Boolean, choisir: (Vue) -> Unit, reglages: () -> Unit) {
    val couleurs = NavigationRailItemDefaults.colors(
        selectedIconColor = P.surSelection, unselectedIconColor = P.icone,
        selectedTextColor = P.texteFort, unselectedTextColor = P.textePale, indicatorColor = indicateur(),
    )
    NavigationRail(
        containerColor = if (P.retro) androidx.compose.ui.graphics.Color.Transparent else P.liste,
        modifier = Modifier.width(76.dp).fondRail(),
    ) {
        Spacer(Modifier.height(8.dp))
        val fixes = listOf(
            Triple(Vue.Tout, Icones.inbox, t("Boîte de réception")),
            Triple(Vue.Favoris, Icons.Filled.Star, t("Favoris")),
            Triple(Vue.Groupes, Icones.groupes, t("Canaux")),
            Triple(Vue.Archives, Icones.archive, t("Archives")),
        )
        for ((v, ic, nom) in fixes) {
            NavigationRailItem(
                selected = !enReglages && vue == v,
                onClick = { choisir(v) },
                icon = { IconeNav(!enReglages && vue == v) { AvecPastille(nonLus(v)) { Icon(ic, nom) } } },
                colors = couleurs,
            )
        }
        HorizontalDivider(Modifier.width(32.dp).padding(vertical = 8.dp), color = P.choisi)
        // The services: as many as fit in the real height (rotation, Fold
        // folded or unfolded), the gear and my avatar always visible at the bottom, no
        // scrolling. When not everything fits, the last ones give their place to
        // "•••", which opens the list of all services (RailTuiles.kt).
        val services = vuesServices()
        var feuilleServices by remember { mutableStateOf(false) }
        androidx.compose.foundation.layout.BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
            val calcul = tuilesRail(services.size, maxHeight.value, TUILE_RAIL, MARGE_RAIL)
            Column(
                Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                for (v in services.take(calcul.montres)) {
                    NavigationRailItem(
                        selected = !enReglages && vue == v,
                        onClick = { choisir(v) },
                        icon = {
                            IconeNav(!enReglages && vue == v) {
                                AvecPastille(nonLus(v)) { LogoProfil(v, 30.dp) }
                            }
                        },
                        colors = couleurs,
                    )
                }
                if (calcul.plus) {
                    val caches = services.drop(calcul.montres)
                    // A hidden service's view is open: the "•••" is selected.
                    val choisi = !enReglages && caches.any { vue == it }
                    NavigationRailItem(
                        selected = choisi,
                        onClick = { feuilleServices = true },
                        icon = {
                            IconeNav(choisi) {
                                AvecPastille(nonLusCaches(services.map { nonLus(it) }, calcul.montres)) {
                                    TuilePlus(30.dp)
                                }
                            }
                        },
                        colors = couleurs,
                    )
                }
            }
        }
        if (feuilleServices) {
            FeuilleServices(vue = if (enReglages) null else vue, choisir = { choisir(it); feuilleServices = false }) {
                feuilleServices = false
            }
        }
        NavigationRailItem(
            selected = enReglages,
            onClick = reglages,
            icon = { IconeNav(enReglages) { Icon(Icons.Filled.Settings, t("Réglages")) } },
            colors = couleurs,
        )
        // My avatar, at the bottom left as on desktop.
        BoutonAvatarMoi(36.dp)
        Spacer(Modifier.height(8.dp))
    }
}

/** The height of a rail tile (NavigationRailItem without label, 56 dp) and its gap. */
private const val TUILE_RAIL = 60f
/** The space kept between the last tile and the gear. */
private const val MARGE_RAIL = 12f

/** The rail's "•••": a tile the size of the logos, in the theme's style. */
@Composable
private fun TuilePlus(taille: androidx.compose.ui.unit.Dp) {
    Box(
        Modifier.size(taille).clip(formeLogo(taille)).background(P.choisi)
            .let { if (P.sirene) it.relief(enfonce = false, epaisseur = 1.dp) else it },
        contentAlignment = Alignment.Center,
    ) {
        Text("•••", color = P.texteFort, fontSize = 13.sp, fontWeight = FontWeight.Bold, letterSpacing = 1.sp)
    }
}

/**
 * All connected services, in a bottom sheet (the rail's "•••"):
 * like Settings > Accounts, logo, name, account, state and unread. Tapping a
 * service opens its view, like its rail tile.
 */
@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
private fun FeuilleServices(vue: Vue?, choisir: (Vue) -> Unit, fermer: () -> Unit) {
    ModalBottomSheet(onDismissRequest = fermer, containerColor = P.menu) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding()
                .padding(bottom = 12.dp),
        ) {
            Text(
                t("Services"), color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 18.sp,
                modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
            )
            for (v in vuesServices()) {
                val s = v.service
                val profil = Ouverts.profils(s).firstOrNull { it.id == v.compte }
                val etat = profil?.etat ?: Depot.etat(s)
                Row(
                    Modifier.fillMaxWidth().background(if (vue == v) P.choisi else androidx.compose.ui.graphics.Color.Transparent)
                        .clickable { choisir(v) }.padding(horizontal = 20.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    LogoProfil(v, 40.dp)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(v.libelle, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                        (profil?.libelle ?: Depot.noms[s])?.let { Text(it, color = P.texte, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            PastilleEtat(etat)
                            Spacer(Modifier.width(6.dp))
                            Text(
                                if (s == Service.GOOGLE && Depot.smsActif) t("SMS du téléphone") else etat.texte,
                                color = P.textePale, fontSize = 13.sp,
                            )
                        }
                    }
                    val n = nonLus(v)
                    if (n > 0) Pastille(if (n > 99) "99+" else "$n")
                }
            }
        }
    }
}

/**
 * The bottom bar on a narrow screen (folded Fold): Inbox, Favorites, Groups,
 * Archives and Me. Per-service views are chosen by the chips at the top
 * of the inbox ([PucesInbox]); hiding a service from the inbox is
 * done in Settings > Accounts (« Dans la boîte de réception »).
 */
@Composable
fun BarreBas(vue: Vue, choisir: (Vue) -> Unit) {
    val couleurs = NavigationBarItemDefaults.colors(
        selectedIconColor = P.surSelection, unselectedIconColor = P.icone,
        selectedTextColor = P.texteFort, unselectedTextColor = P.textePale, indicatorColor = indicateur(),
    )
    // It floats over the list, which scrolls underneath: a blur of what passes behind,
    // tinted with the theme (semi-opaque background below API 31). In EGA: the flat black, opaque.
    NavigationBar(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        tonalElevation = 0.dp,
        // Live and Sirène: their bottom panel, opaque (pale blue gradient, embossed gray).
        modifier = if (P.retro) Modifier.fondPanneauBas() else Modifier.barreFloutee(SELECTION_LISTE, opaque = P.liste),
    ) {
        val fixes = listOf(
            Triple(Vue.Tout, Icones.inbox, t("Réception")),
            Triple(Vue.Favoris, Icons.Filled.Star, t("Favoris")),
            Triple(Vue.Groupes, Icones.groupes, t("Canaux")),
            Triple(Vue.Archives, Icones.archive, t("Archives")),
        )
        for ((v, ic, nom) in fixes) {
            // A service's view is part of the Inbox (its chips).
            val choisi = vue == v || (v == Vue.Tout && vue is Vue.DuService)
            NavigationBarItem(
                selected = choisi,
                onClick = { choisir(v) },
                icon = { IconeNav(choisi) { AvecPastille(nonLus(v)) { Icon(ic, null) } } },
                label = { Text(nom, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                colors = couleurs,
            )
        }
        // My avatar, at the bottom right.
        var menuAvatar by remember { mutableStateOf(false) }
        NavigationBarItem(
            selected = false,
            onClick = { menuAvatar = true },
            icon = { AvatarMoiAvecNote(26.dp) },
            label = { Text(t("Moi"), maxLines = 1) },
            colors = couleurs,
        )
        if (menuAvatar) MenuAvatar { menuAvatar = false }
    }
}

/**
 * The chips at the top of the inbox (narrow screen, more than one service
 * connected): All, then each connected service with its unread. They
 * replace the old Services sheet of the bottom bar; they scroll
 * with the list. A service hidden from the inbox (Settings > Accounts) has its logo grayed.
 */
@Composable
fun PucesInbox(vue: Vue, choisir: (Vue) -> Unit) {
    val liste = vuesServices()
    Row(
        Modifier.fillMaxWidth().horizontalScroll(androidx.compose.foundation.rememberScrollState())
            .padding(horizontal = 12.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Puce(vue == Vue.Tout, true, { choisir(Vue.Tout) }) { c ->
            Text(t("Tout"), color = c, fontSize = 14.sp, fontWeight = if (vue == Vue.Tout) FontWeight.SemiBold else null)
        }
        for (v in liste) {
            val s = v.service
            val actif = vue == v
            Puce(actif, true, { choisir(if (actif) Vue.Tout else v) }) { c ->
                LogoTuile(s, 18.dp, gris = ServicesCaches.cache(s))
                Text(v.libelle, color = c, fontSize = 14.sp, fontWeight = if (actif) FontWeight.SemiBold else null, maxLines = 1)
                val n = nonLus(v)
                if (n > 0) Pastille(if (n > 99) "99+" else "$n")
            }
        }
    }
}

/**
 * The "Head": the grid of favorites at the top of the inbox.
 *
 * The grid (Settings → Appearance, `Marques.headGrille`): 3 to 6 columns,
 * as many rows as needed. Cells share the width and the
 * avatars shrink if needed down to a readable minimum.
 *
 * All the Head's ids are there, loaded or not: an absent conversation
 * (service off or not ready yet) comes from [ca.jasette.android.CacheMarques],
 * grayed, with « déconnecté » or « chargement… » (see [absence]).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun Head(favoris: List<Conv>, choisie: String?, ouvrir: (String) -> Unit, retiree: (String) -> Unit) {
    val colonnes = ca.jasette.android.Marques.colonnes(ca.jasette.android.Marques.headGrille)
    // Contacts' Instagram notes (§5.12): reread at most every 15 minutes (Notes.demanderListe).
    androidx.compose.runtime.LaunchedEffect(Unit) {
        while (true) {
            ca.jasette.android.Notes.demanderListe()
            kotlinx.coroutines.delay(60_000L)
        }
    }
    // A note in the Head: all cells keep room for its bubble (aligned rows).
    val espaceNote = favoris.any { ca.jasette.android.Notes.deContact(it.id) != null }
    Column {
        androidx.compose.foundation.layout.BoxWithConstraints(
            Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 4.dp),
        ) {
            // The cell: the shared width, never less than the readable minimum.
            val case = maxOf(maxWidth / colonnes, CASE_HEAD_MIN)
            // The avatar follows the cell (54 dp for 80 dp), between 30 and 54 dp.
            val avatar = (case * (54f / 80f)).coerceIn(30.dp, 54.dp)
            val police = Taille.liste(if (case < 64.dp) 10f else if (case < 76.dp) 11f else 12f)
            // As many rows as needed: all Heads are shown.
            Column {
                for (rangee in favoris.chunked(colonnes)) {
                    Row {
                        for (c in rangee) key(c.id) { CaseHead(c, choisie, case, avatar, police, ouvrir, retiree, espaceNote) }
                    }
                }
            }
        }
        HorizontalDivider(Modifier.padding(horizontal = 16.dp, vertical = 4.dp), color = P.traitFin)
    }
}

/** The smallest Head cell (30 dp avatar and 10 sp first name still readable). */
private val CASE_HEAD_MIN = 46.dp

/** A Head cell: the avatar (dot if unread) and the first name; long press, the menu. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CaseHead(
    c: Conv,
    choisie: String?,
    largeur: androidx.compose.ui.unit.Dp,
    avatar: androidx.compose.ui.unit.Dp,
    police: androidx.compose.ui.unit.TextUnit,
    ouvrir: (String) -> Unit,
    retiree: (String) -> Unit,
    espaceNote: Boolean = false,
) {
    var menu by remember { mutableStateOf(false) }
    val absente = absence(c.id)
    val note = ca.jasette.android.Notes.deContact(c.id)
    // Never seen (neither loaded nor cached): no name, only the generic avatar and the logo.
    val nom = if (c.name.isEmpty() && absente != null) "" else nomAffiche(c).ifEmpty { t("Sans nom") }
    val prenom = if (c.group) nom else nom.split(Regex("\\s+")).firstOrNull() ?: nom
    // The unread dot follows the avatar's size (13 dp for 54 dp).
    val point = (avatar * (13f / 54f)).coerceAtLeast(9.dp)
    Box {
        Column(
            Modifier.width(largeur).clip(forme(14.dp))
                .background(if (c.id == choisie) P.selection else androidx.compose.ui.graphics.Color.Transparent)
                .combinedClickable(onClick = { ouvrir(c.id) }, onLongClick = { menu = true })
                .padding(top = if (espaceNote) 8.dp + police.value.dp * 1.6f else 8.dp, bottom = 8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box {
                // Tapping a story's ring opens it (§5.15); the rest of the cell opens the conversation,
                // and long press keeps its menu, even on the avatar.
                Avatar(c, avatar, grise = absente.grise(), presence = true, story = true, ouvrirStory = true, appuiLong = { menu = true })
                // A near or past deadline (§10 bis): top right, as in the list; the
                // unread dot then moves top left.
                val echeance = Continuite.echeanceDe(c.id) != null
                EtincelleEcheance(c.id, avatar, Modifier.align(Alignment.TopEnd))
                if (c.unread) {
                    Box(
                        Modifier.align(if (echeance) Alignment.TopStart else Alignment.TopEnd).size(point).clip(formeRonde).background(P.fond)
                            .padding(2.dp).clip(formeRonde).background(P.accent),
                    )
                }
            }
            Spacer(Modifier.height(5.dp))
            Text(
                prenom, fontSize = police, maxLines = 1, overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
                color = if (c.id == choisie) P.surSelection else if (c.unread) P.texteFort else if (absente.grise()) P.textePale else P.texte,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
            absente.indication()?.let {
                Text(
                    it, fontSize = police * 0.85f, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center, color = P.textePale, fontStyle = FontStyle.Italic,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
            }
        }
        // The contact's Instagram note, in a small bubble above the avatar, as in Instagram.
        if (note != null) {
            BulleNoteHead(
                note.text, largeur - 6.dp, police * 0.85f,
                Modifier.align(Alignment.TopCenter).padding(top = 2.dp),
            )
        }
        MenuDeListe(c, menu, fermer = { menu = false }, retiree = retiree, ouvrir = { ouvrir(c.id) })
    }
}

/** A conversation in the list; a long press opens its menu. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun Rangee(
    c: Conv,
    choisie: Boolean,
    epinglee: Boolean,
    badge: Boolean,
    reorganiser: Boolean,
    retiree: (String) -> Unit,
    /** Stacked row (Empiler.kt): the fake cards behind the badge. */
    pile: Int = 0,
    onClick: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    // Not loaded (favorite or pinned of an absent service): the cached card, grayed.
    val absente = absence(c.id)
    val indication = absente.indication()
    // Sirène: the selected row in navy blue, all its text in white.
    val blanc = choisie && P.sirene
    Box {
        Row(
            Modifier.fillMaxWidth()
                .let {
                    if (P.expressive) {
                        val radius by animateDpAsState(
                            if (choisie) 30.dp else 16.dp, spring(dampingRatio = 0.7f), label = "conversation corners",
                        )
                        it.padding(horizontal = 6.dp, vertical = 2.dp)
                            .clip(RoundedCornerShape(radius)).background(if (choisie) P.selection else P.carte)
                    } else it.background(if (choisie) P.selection else androidx.compose.ui.graphics.Color.Transparent)
                }
                .combinedClickable(onClick = onClick, onLongClick = { menu = true })
                .padding(horizontal = if (P.expressive) 10.dp else 16.dp, vertical = if (P.expressive) 8.dp else 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // The service logo always as a badge on an absent conversation.
            // An automatic sender (Codes, Promotions, Reviews): its group's icon,
            // grouping enabled or not (RegroupementAuto.groupe).
            Box {
                Avatar(
                    c, 52.dp, badge = badge || absente != null, grise = absente.grise(), presence = true,
                    groupeAuto = ca.jasette.android.RegroupementAuto.groupe(c),
                    // A story's ring (§5.15): tapping opens it (not in Reorder mode);
                    // the rest of the row opens the conversation, long press keeps its menu.
                    story = true, ouvrirStory = !reorganiser, appuiLong = { menu = true },
                    pile = pile,
                )
                // A near or past deadline (§10 bis): the ✨ top right.
                EtincelleEcheance(c.id, 52.dp, Modifier.align(Alignment.TopEnd))
            }
            Spacer(Modifier.width(14.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        nomAffiche(c).ifEmpty { c.members.joinToString(", ") },
                        color = if (choisie) P.surSelection else if (absente.grise()) P.texte else P.texteFort,
                        fontWeight = if (c.unread) FontWeight.Bold else FontWeight.SemiBold,
                        maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f), fontSize = Taille.liste(16f),
                    )
                    if (c.e2ee) Icon(Icons.Filled.Lock, t("Chiffré"), tint = P.textePale, modifier = Modifier.size(14.dp))
                    // Muted (Sourdine.kt): the crossed-out bell.
                    if (Marques.enSourdine(c.id)) {
                        Spacer(Modifier.width(4.dp))
                        IconeSourdine(c.id, 14.dp, if (choisie) P.surSelection else P.textePale)
                    }
                    if (epinglee && !reorganiser) {
                        Spacer(Modifier.width(4.dp))
                        Icon(Icones.epingle, t("Épinglée"), tint = P.textePale, modifier = Modifier.size(14.dp))
                    }
                    if (!reorganiser) {
                        Spacer(Modifier.width(6.dp))
                        if (indication != null) {
                            Text(indication, color = P.textePale, fontSize = Taille.liste(12f), fontStyle = FontStyle.Italic)
                        } else {
                            Text(heureListe(c.time), color = if (blanc) P.surSelection else if (c.unread) P.accent else P.textePale, fontSize = Taille.liste(12f))
                        }
                    }
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    // Someone is typing: « écrit… » in the accent color (Ecrit.kt).
                    if (Depot.ecritDe(c.id) != null) {
                        ApercuEcrit(Taille.liste(14f), if (blanc) P.surSelection else P.accent, Modifier.weight(1f))
                    } else Text(
                        c.ligneApercu(),
                        color = if (blanc) P.surSelection else if (c.unread) P.texteFort else P.apercu, fontSize = Taille.liste(14f),
                        maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
                    )
                    // Several accounts on this service: whose conversation it is.
                    if (c.service == Service.CLAUDE || c.account.isNotEmpty()) {
                        Spacer(Modifier.width(6.dp))
                        Text(
                            if (c.service == Service.CLAUDE) nomServiceConv(c.id, c.service) else c.account, color = if (blanc) P.surSelection else P.textePale, fontSize = Taille.liste(12f),
                            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 130.dp),
                        )
                    }
                    if (c.unread) {
                        Spacer(Modifier.width(8.dp))
                        Box(Modifier.size(10.dp).clip(formeRonde).background(if (blanc) P.surSelection else P.accent))
                    }
                }
            }
            if (reorganiser) {
                // Reorder favorites: move up or down one step.
                val i = Marques.favorisAffiches.indexOf(c.id)
                IconButton(onClick = { Marques.deplacerFavori(c.id, -1) }, enabled = i > 0) {
                    Icon(Icons.Filled.KeyboardArrowUp, t("Monter"), tint = if (i > 0) P.texteFort else P.choisi)
                }
                IconButton(onClick = { Marques.deplacerFavori(c.id, 1) }, enabled = i < Marques.favorisAffiches.size - 1) {
                    Icon(
                        Icons.Filled.KeyboardArrowDown, t("Descendre"),
                        tint = if (i < Marques.favorisAffiches.size - 1) P.texteFort else P.choisi,
                    )
                }
            }
        }
        MenuDeListe(c, menu, fermer = { menu = false }, retiree = retiree, ouvrir = onClick)
    }
}

/**
 * A conversation's menu (the desktop's `menu_conversation`), the same in the
 * list (long press) and in the thread header ("…"): Head, favorites,
 * pin, mute (SourdineUi.kt), classify, spam (SpamUi.kt), private, mood, search, media, archive
 * (depending on `peutArchiver`), then delete (into Jasette's trash, never at the service):
 * the desktop's order.
 */
@Composable
fun MenuConversation(
    c: Conv,
    ouvert: Boolean,
    fermer: () -> Unit,
    retiree: (String) -> Unit,
    medias: () -> Unit,
    rechercher: () -> Unit,
) {
    var feuilleMood by remember { mutableStateOf(false) }
    var suppressionService by remember(c.id) { mutableStateOf(false) }
    var suppressionSms by remember(c.id) { mutableStateOf(false) }
    var autoClean by remember(c.id) { mutableStateOf(false) }
    var classer by remember { mutableStateOf(false) }
    var sourdine by remember { mutableStateOf(false) }
    var spam by remember { mutableStateOf(false) }
    var quitter by remember { mutableStateOf(false) }
    // An absent conversation (shown from the marks cache): only its
    // marks change; archiving or deleting waits for its service to load it.
    val chargee = Depot.conv(c.id) != null
    val archivable = c.peutArchiver && chargee
    val archivee = Depot.estArchivee(c)
    val epinglee = Marques.estEpinglee(c.id)
    val favori = Marques.estFavori(c.id)
    val dansHead = Marques.estDansHead(c.id)

    @Composable
    fun Item(texte: String, icone: ImageVector, couleur: androidx.compose.ui.graphics.Color = P.texteFort, actif: Boolean = true, action: () -> Unit) {
        DropdownMenuItem(
            text = { Text(texte, color = if (actif) couleur else P.textePale) },
            leadingIcon = { Icon(icone, null, tint = if (actif) couleur else P.textePale) },
            enabled = actif,
            onClick = {
                fermer()
                action()
            },
        )
    }

    DropdownMenu(
        expanded = ouvert, onDismissRequest = fermer, containerColor = P.menu,
        shape = forme(16.dp), border = bordMenu,
    ) {
        Item(if (dansHead) t("Retirer du Head") else t("Ajouter au Head"), Icones.grille) { Marques.basculerHead(c.id) }
        Item(if (favori) t("Retirer des favoris") else t("Ajouter aux favoris"), Icons.Filled.Star) { Marques.basculerFavori(c.id) }
        Item(if (epinglee) t("Désépingler") else t("Épingler en haut"), Icones.epingle) { Marques.basculerEpingle(c.id) }
        // Mute (Sourdine.kt): only silences system notifications.
        val ids = listOf(c.id)
        Item(texteSourdine(ids), if (Marques.enSourdine(c.id)) Icons.Filled.Notifications else Icones.sourdine) {
            basculerSourdine(ids) { sourdine = true }
        }
        // The desktop's order (menu_conversation, src/main.rs).
        // Automatic grouping (RegroupementAuto.kt), corrected by hand: the
        // correction always wins and is shared (`groupes_auto` mark). Offered
        // even without grouping: the avatar shows the group in every case.
        if (!ca.jasette.android.RegroupementAuto.horsClassement(c)) {
            val actuel = ca.jasette.android.RegroupementAuto.groupe(c)
            HorizontalDivider(Modifier.padding(horizontal = 8.dp, vertical = 4.dp), color = P.traitFin)
            if (actuel != null) {
                DropdownMenuItem(
                    text = { Text(t(actuel.pasUn), color = P.texteFort) },
                    leadingIcon = { Icon(Icons.Filled.Clear, null, tint = P.textePale, modifier = Modifier.size(20.dp)) },
                    onClick = {
                        fermer()
                        Marques.corrigerGroupe(c.id, "aucun")
                    },
                )
            }
            // « Classer… »: the five-group window (FenetreClasser, GroupesAutoUi.kt).
            Item(if (actuel != null) t("Reclasser…") else t("Classer…"), Icons.AutoMirrored.Filled.List) { classer = true }
        }
        // « Marquer comme spam » / « Ce n'est pas du spam » (Spam.kt, SpamUi.kt), right under « Classer… ».
        Item(texteSpam(c.id), iconeSpam(c.id)) { basculerSpam(c.id) { spam = true } }
        // Private list: only if it is enabled on this device.
        if (ca.jasette.android.Prive.actif) {
            val privee = Marques.estPrivee(c.id)
            Item(if (privee) t("Retirer des privées") else t("Rendre privée"), Icons.Filled.Lock) {
                Marques.rendrePrivee(c.id, !privee)
                retiree(c.id)
            }
        }
        if (chargee && !Depot.estSms(c.id)) Item("Auto-clean", Icones.calendrier) { autoClean = true }
        // The Mood (bubble colors and thread background, and the quick emoji); EGA
        // has no mood: its item only chooses the quick emoji.
        if (P.ega) Item(t("Emoji rapide"), Icones.sourire) { feuilleMood = true }
        else Item(t("Ambiance"), Icones.palette) { feuilleMood = true }
        // A joined channel (IRC, Matrix, XMPP, Zulip topic, Telegram channel): « Quitter le salon » (`quitter_salon`).
        if (c.large && c.service.salonsQuittables && chargee) {
            Item(t("Quitter le salon"), Icons.AutoMirrored.Filled.ExitToApp, couleur = P.danger) { quitter = true }
        }
        Item(t("Rechercher"), Icons.Filled.Search, action = rechercher)
        Item(t("Médias"), Icones.images, action = medias)
        Item(
            if (archivee) t("Désarchiver") else t("Archiver"),
            if (archivee) Icones.desarchiver else Icones.archive,
            actif = archivable,
        ) {
            Depot.archiver(c.id, !archivee)
            retiree(c.id)
        }
        c.refusArchiverSupprimer?.let { refus ->
            Text(
                refus, color = P.textePale, fontSize = 12.sp,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp).width(220.dp),
            )
        }
        HorizontalDivider(Modifier.padding(horizontal = 8.dp, vertical = 4.dp), color = P.traitFin)
        if (chargee && c.peutSupprimer) {
            Item(t("Supprimer sur %s…").format(c.service.titre), Icons.Filled.Delete, couleur = P.danger) {
                suppressionService = true
            }
        }
        Item(if (Depot.estSms(c.id)) t("Supprimer") else t("Masquer dans Jasette"), Icons.Filled.Delete, couleur = P.danger) {
            if (Depot.estSms(c.id)) suppressionSms = true
            else {
                Marques.effacer(c.id)
                retiree(c.id)
            }
        }
    }

    if (suppressionService && chargee && c.peutSupprimer) {
        ConfirmerSuppressionService(c) { suppressionService = false }
    }
    if (suppressionSms) SuppressionSms(c, fermer = { suppressionSms = false }) {
        Marques.effacer(c.id)
        retiree(c.id)
    }
    if (autoClean) AutoCleanSheet(c.id, nomAffiche(c)) { autoClean = false }
    if (feuilleMood) FeuilleMood(c.id, nomAffiche(c)) { feuilleMood = false }
    if (classer) FenetreClasser(c) { classer = false }
    if (sourdine) FenetreSourdine(listOf(c.id), nomAffiche(c)) { sourdine = false }
    if (spam) FenetreSpam(c, fermer = { spam = false }, marquee = { retiree(c.id) })

    if (quitter) ConfirmerQuitter(c.name.ifEmpty { nomAffiche(c) }, fermer = { quitter = false }) {
        quitter = false
        ca.jasette.android.Annuaire.quitter(c.id)
        retiree(c.id)
    }

}

/** « Quitter le salon ? » (a channel, or a Zulip stream: its topics all go). */
@Composable
fun ConfirmerQuitter(nom: String, flux: Boolean = false, fermer: () -> Unit, confirmer: () -> Unit) {
    AlertDialog(
        onDismissRequest = fermer,
        containerColor = P.menu,
        title = { Text(t("Quitter le salon ?"), color = P.texteFort) },
        text = {
            Text(
                (if (flux) t("Tu te désabonnes de %s : tous ses sujets disparaissent de Jasette.") else t("Tu quittes %s. Tu pourras le rejoindre de nouveau avec « Découvrir »."))
                    .replace("%s", nom),
                color = P.texte,
            )
        },
        confirmButton = { TextButton(shape = formeBouton, onClick = confirmer) { Text(t("Quitter"), color = P.danger) } },
        dismissButton = { TextButton(shape = formeBouton, onClick = fermer) { Text(t("Annuler"), color = P.texte) } },
    )
}
