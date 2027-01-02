package ca.jasette.android.ui

import androidx.compose.animation.core.tween

import androidx.compose.ui.layout.positionInRoot

import androidx.compose.ui.text.input.TextFieldValue

import androidx.compose.ui.text.TextRange

import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import ca.jasette.android.AutoClean

import androidx.compose.foundation.verticalScroll

import androidx.compose.ui.zIndex

import androidx.compose.ui.draw.blur

import androidx.compose.ui.input.pointer.positionChanged

import androidx.compose.ui.input.pointer.pointerInput

import androidx.compose.foundation.gestures.awaitFirstDown

import androidx.compose.foundation.gestures.awaitEachGesture

import ca.jasette.android.nomAffiche
import ca.jasette.android.t
import android.app.Activity
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.produceState
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import ca.jasette.android.Coche
import ca.jasette.android.coche
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.Phone
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.app.NotificationManagerCompat
import ca.jasette.android.Appels
import ca.jasette.android.Depot
import ca.jasette.android.RechercheMessages
import ca.jasette.android.texteActivite
import ca.jasette.android.Marques
import ca.jasette.android.plier
import androidx.compose.foundation.border
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Search
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.style.TextDecoration
import kotlinx.coroutines.launch
import ca.jasette.android.Msg
import ca.jasette.android.Piece
import ca.jasette.android.PontService
import ca.jasette.android.Service
import ca.jasette.android.statut

/**
 * A conversation's thread: bubbles, images, reactions, and the send bar.
 * [volet]: shown to the right of the list (two panes); no back arrow then.
 * [retiree]: the conversation was just archived or deleted from the menu.
 * [reglages]: opens Settings → Accounts (conversation of a service not connected).
 *
 * A conversation that is marked but not loaded (its service is off or
 * connecting) opens too: its header comes from the marks cache, and the thread
 * shows the messages already received if any, otherwise [FilHorsLigne].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Fil(
    activite: Activity,
    id: String,
    retour: () -> Unit,
    volet: Boolean = false,
    retiree: (String) -> Unit = {},
    reglages: () -> Unit = {},
) {
    // Never present a composer or an endless spinner for a mark from the other provider.
    if (Depot.filIncompatible(id)) {
        Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally) {
            Text(t("Aucun fil correspondant sur ce téléphone."), color = P.texte)
            TextButton(onClick = retour) { Text(t("Retour"), color = P.accent) }
        }
        return
    }
    val conv = Depot.conv(id)
    var autoClean by remember(id) { mutableStateOf(false) }
    if (autoClean && conv != null) AutoCleanSheet(id, nomAffiche(conv)) { autoClean = false }
    // What the header shows: the conversation, or its kept card if it is marked.
    val entete = conv ?: if (estMarquee(id)) convMarquee(id) else null
    val absente = absence(id)
    val bruts = Depot.messages[id].orEmpty()
    val sms = Depot.estSms(id)
    val filSms = remember(bruts, sms, conv?.group) {
        if (sms && conv?.group == false) ca.jasette.android.ReactionsSms.regrouper(bruts) else null
    }
    val liste = filSms?.messages ?: bruts
    val numero = if (sms) ca.jasette.android.ReactionsSms.destinataire(conv) else null
    val envoyerReaction = if (sms) envoiReactionSms(id, numero) else { m: Msg, emoji: String -> Depot.reagir(m.conv, m.id, emoji) }
    fun peutReagir(m: Msg) = m.conv == id && (!sms || (numero != null && filSms?.cibles?.contains(m.id) == true))
    var plein by remember { mutableStateOf<String?>(null) }
    var menu by remember { mutableStateOf(false) }
    // The reactions bar: the message and its bubble, drawn on top of the thread
    // (no Popup: its position drifted on the Fold).
    var reaction by remember { mutableStateOf<Pair<ca.jasette.android.Msg, androidx.compose.ui.layout.LayoutCoordinates>?>(null) }
    var grilleMsg by remember { mutableStateOf<ca.jasette.android.Msg?>(null) }
    // « Modifier » and « Retirer » one of my messages (pont-irc/SALONS.md §7).
    var aModifier by remember { mutableStateOf<ca.jasette.android.Msg?>(null) }
    var aRetirer by remember { mutableStateOf<ca.jasette.android.Msg?>(null) }
    // « Répondre »: the message replied to (the bar above the input; the next send
    // carries `reply_to`). Forgotten when leaving the conversation.
    var reponse by remember(id) { mutableStateOf<ca.jasette.android.Msg?>(null) }
    // « Transférer »: the message to forward (the conversation picker).
    var aTransferer by remember { mutableStateOf<ca.jasette.android.Msg?>(null) }
    var conteneur by remember { mutableStateOf<androidx.compose.ui.layout.LayoutCoordinates?>(null) }
    val pressePapiers = LocalClipboardManager.current
    var galerie by remember { mutableStateOf(false) }
    // The person's card (FichePersonne.kt): one-to-one conversations only.
    var fiche by remember { mutableStateOf(false) }
    // A person's card, or the group card (photo and members); never a large space.
    val aFiche = conv != null && !conv.large
    // Search in the loaded messages: the query and the current message.
    var recherche by remember { mutableStateOf(false) }
    var requete by remember { mutableStateOf("") }
    var courant by remember { mutableStateOf<String?>(null) }
    var attendPlus by remember { mutableStateOf(false) }
    val etat = rememberLazyListState()
    val scope = rememberCoroutineScope()

    // Media or Search chosen from the list menu.
    val demande = DemandeFil.action
    LaunchedEffect(demande) {
        if (demande != null && demande.first == id) {
            if (demande.second == "medias") galerie = true else recherche = true
            DemandeFil.action = null
        }
    }

    // The results, from most recent to oldest.
    val q = plier(requete.trim())
    val resultats = if (!recherche || q.isEmpty()) emptyList()
        else liste.filter {
            plier(it.text).contains(q) || plier(ca.jasette.android.traduirePont(it.text, it.kind == "admin")).contains(q)
        }.map { it.id }.asReversed()
    fun allerA(mid: String) {
        courant = mid
        val i = liste.indexOfFirst { it.id == mid }
        if (i >= 0) scope.launch { etat.animateScrollToItem(liste.size - 1 - i) }
    }
    // More history arrived: move on to the next older result.
    LaunchedEffect(resultats.size, liste.size) {
        if (attendPlus && Depot.chargement != id) {
            val k = resultats.indexOf(courant)
            if (k + 1 < resultats.size) {
                attendPlus = false
                allerA(resultats[k + 1])
            } else if (Depot.plusAnciens[id] == true) {
                Depot.plusVieux(id)
            } else {
                attendPlus = false
            }
        }
    }
    // A global hit may be several pages behind the newest message.
    var cible by remember(id) { mutableStateOf<String?>(null) }
    var premierCherche by remember(id) { mutableStateOf<String?>(null) }
    var pagesRestantes by remember(id) { mutableStateOf(0) }
    val demandeMessage = RechercheMessages.cible
    LaunchedEffect(id, demandeMessage) {
        if (demandeMessage != null && demandeMessage.first.conv == id) {
            RechercheMessages.cible = null
            recherche = true
            requete = demandeMessage.second
            courant = null
            attendPlus = false
            cible = demandeMessage.first.id
            premierCherche = null
            pagesRestantes = 10
        }
    }
    val contexte = LocalContext.current
    fun cibleAbsente() {
        cible = null
        android.widget.Toast.makeText(contexte, t("Message introuvable dans l’historique chargé."), android.widget.Toast.LENGTH_SHORT).show()
    }
    LaunchedEffect(cible) {
        if (cible != null) {
            kotlinx.coroutines.delay(20000)
            if (cible != null) cibleAbsente()
        }
    }
    LaunchedEffect(cible, liste, filSms, Depot.chargement) {
        val demandeId = cible ?: return@LaunchedEffect
        val mid = filSms?.originaux?.get(demandeId) ?: demandeId
        if (liste.any { it.id == mid }) {
            allerA(mid)
            cible = null
        } else if (Depot.chargement != id) {
            val premier = liste.firstOrNull { !it.local } ?: return@LaunchedEffect
            if (Depot.plusAnciens[id] == true && pagesRestantes > 0 && premier.id != premierCherche) {
                premierCherche = premier.id
                pagesRestantes--
                Depot.plusVieux(id)
            } else {
                cibleAbsente()
            }
        }
    }
    // A new query: the most recent result.
    LaunchedEffect(q) {
        attendPlus = false
        if (cible == null && courant !in resultats) {
            courant = null
            resultats.firstOrNull()?.let { allerA(it) }
        }
    }
    fun plusAncien() {
        cible = null
        val k = resultats.indexOf(courant)
        if (k + 1 < resultats.size) {
            allerA(resultats[k + 1])
        } else if (Depot.plusAnciens[id] == true && q.isNotEmpty()) {
            // Beyond the loaded messages: load more history.
            attendPlus = true
            Depot.plusVieux(id)
        }
    }
    fun plusRecent() {
        cible = null
        val k = resultats.indexOf(courant)
        if (k > 0) allerA(resultats[k - 1])
    }

    androidx.activity.compose.BackHandler(enabled = reponse != null && reaction == null) { reponse = null }
    androidx.activity.compose.BackHandler(enabled = reaction != null) { reaction = null }
    // Another conversation (two panes): no action bar left open.
    LaunchedEffect(id) { reaction = null }

    // Open: load the messages, mark read, remove the notification.
    DisposableEffect(id) {
        Depot.ouvrir(id)
        NotificationManagerCompat.from(activite).cancel(PontService.idNotification(id))
        onDispose { if (Depot.ouverte == id) Depot.ouverte = null }
    }
    // Opened before its service was ready: messages are requested as soon as it is.
    val pret = Depot.pret(Service.de(id))
    var etaitPret by remember { mutableStateOf(pret) }
    LaunchedEffect(pret) {
        if (pret && !etaitPret && !Depot.messages.containsKey(id)) Depot.ouvrir(id)
        etaitPret = pret
    }

    // The conversation's Mood (Mood.kt): its background under the whole thread, source of
    // the header blur; its bubble colors via LocalMood. Never in EGA.
    val mood = moodDeConv(id)
    val flou = LocalFlou.current
    Box(Modifier.fillMaxSize()) {
    // With two panes, App sets it under both the list and the thread (not here).
    if (mood != null && !volet) Box(Modifier.matchParentSize().fondMood(mood, P.clair).sourceFlou(flou, FLOU_MOOD, z = 0.5f)) { MoodWallpaper(mood.custom, Modifier.matchParentSize()) }
    CompositionLocalProvider(LocalMood provides mood) {
    // Where the draft lands (Depose.kt): the middle of the input bar, in the root.
    var ciblePose by remember { mutableStateOf(0f) }
    // The list of « Continuité » open or writing: the input bar fades out, then back in
    // (the landing draft finds it there).
    val voileBas = (Continuite.ouvert == id || Continuite.redaction == id) && Continuite.atterrissage != id
    val fonduBas = animateFloatAsState(if (voileBas) 0f else 1f, tween(if (P.sec) 0 else 260), label = "fonduBas")
    Scaffold(
        // With two panes, the pane background is already set (no double glass veil).
        // With a Mood, its background is drawn underneath.
        containerColor = if (volet || mood != null) Color.Transparent else P.fil,
        // The header floats over the messages, blurring what passes behind it
        // (opaque in EGA); the messages scroll underneath (top contentPadding).
        topBar = { Column(Modifier.barreFloutee(SELECTION_FIL, opaque = P.barre, voile = if (P.retro) null else mood?.haut(P.clair))) {
            BarreHaut(
                navigationIcon = {
                    if (!volet) IconButton(onClick = retour) { Icon(Icons.AutoMirrored.Filled.ArrowBack, t("Retour")) }
                },
                title = {
                    // Tapping the name or avatar opens the person's card, or the group card.
                    Row(
                        Modifier.let { if (aFiche) it.clickable { fiche = true } else it },
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        // A story's ring shows; tapping keeps the card (the « Voir la story » button is there).
                        if (entete != null) Avatar(entete, 36.dp, grise = absente.grise(), presence = true, fondPoint = if (P.ega) P.barre else P.fil, story = true)
                        Spacer(Modifier.width(10.dp))
                        // The name and service, tight and centered on the avatar: the bar gives
                        // the title titleLarge's line height (28 sp), which pushed them up.
                        Column(verticalArrangement = Arrangement.Center) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(
                                    entete?.let { nomAffiche(it) } ?: "", fontSize = 17.sp, lineHeight = 21.sp, fontWeight = FontWeight.SemiBold,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis, style = androidx.compose.material3.LocalTextStyle.current.merge(TITRE_SERRE),
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                                // Muted (Sourdine.kt): the crossed-out bell.
                                IconeSourdine(id, 15.dp, P.sousTitreBarre, Modifier.padding(start = 6.dp))
                            }
                            // « Actif il y a 12 min » first (Presence.kt).
                            val activite = if (Depot.ecritDe(id) != null) t("Écrit…")
                                else conv?.let { Depot.presenceDe(it) }?.let { texteActivite(it, System.currentTimeMillis()) }
                            Text(
                                (activite?.let { "$it · " } ?: "") +
                                nomServiceConv(id, Service.de(id)) + (if (conv?.rcs == true) " · RCS" else if (sms && Depot.roleSms) " · MMS" else "") +
                                    // Several accounts: whose conversation it is. Grok's name is already the service.
                                    (if (id.startsWith("y:") || ca.jasette.android.Ouverts.profils(Service.de(id)).isNotEmpty()) "" else conv?.account?.takeIf { it.isNotEmpty() }?.let { " · $it" } ?: "") +
                                    (absente.indication()?.let { " · $it" } ?: ""),
                                fontSize = 12.sp, lineHeight = 15.sp, color = P.sousTitreBarre, style = androidx.compose.material3.LocalTextStyle.current.merge(TITRE_SERRE),
                            )
                            // An IRC channel's topic, under its name.
                            conv?.topic?.takeIf { it.isNotBlank() }?.let { sujet ->
                                Text(
                                    sujet.replace('\n', ' '), fontSize = 12.sp, lineHeight = 15.sp, color = P.sousTitreBarre,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                                    style = androidx.compose.material3.LocalTextStyle.current.merge(TITRE_SERRE),
                                )
                            }
                        }
                    }
                },
                actions = {
                    if (conv != null) BoutonsAppel(activite, conv)
                    // The menu also on an absent conversation: remove from the Head or favorites.
                    if (entete != null) {
                        Box {
                            IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, t("Plus")) }
                            MenuConversation(
                                entete, menu, fermer = { menu = false }, retiree = retiree,
                                medias = { galerie = true },
                                rechercher = { recherche = true },
                            )
                        }
                    }
                },
                colors = barreCouleurs(if (P.ega) P.barre else Color.Transparent),
            )
            if (recherche) {
                val k = resultats.indexOf(courant)
                BarreRecherche(
                    requete, { cible = null; courant = null; requete = it },
                    compteur = when {
                        q.isEmpty() -> ""
                        attendPlus || cible != null -> t("Recherche…")
                        resultats.isEmpty() -> t("Aucun résultat")
                        else -> "${if (k >= 0) k + 1 else 0} / ${resultats.size}"
                    },
                    plusAncien = ::plusAncien,
                    plusRecent = ::plusRecent,
                    peutAncien = k + 1 < resultats.size || (Depot.plusAnciens[id] == true && q.isNotEmpty()),
                    peutRecent = k > 0,
                    fermer = {
                        cible = null
                        recherche = false
                        requete = ""
                    },
                )
            }
            if (!recherche) AutoCleanBanner(id) { autoClean = true }
        } },
        // The input floats over the messages, as on desktop: no band, only
        // a gradient to the thread background under the chips (the bubbles fade
        // above through the thread mask). In EGA, the thread's flat fill; in Live and Sirène,
        // their bottom panel (pale blue gradient, embossed gray).
        bottomBar = {
            Box(
                Modifier.onGloballyPositioned { ciblePose = it.positionInRoot().y + it.size.height * 0.45f }
                    .graphicsLayer { alpha = fonduBas.value }.then(
                if (P.ega) Modifier.background(P.fil)
                else if (P.retro) Modifier.fondPanneauBas()
                else Modifier.background(
                    androidx.compose.ui.graphics.Brush.verticalGradient(
                        0f to Color.Transparent, 0.5f to (mood?.bas(P.clair) ?: P.fil).copy(alpha = 0.85f),
                        1f to (mood?.bas(P.clair) ?: P.fil),
                    ),
                ),
                ),
            ) {
                // The list of « Continuité » open: the bottom fades out (and back in), out of reach.
                if (voileBas) Box(Modifier.matchParentSize().zIndex(1f).bloqueContinuite())
                Column {
                    // A message request (Reddit, LinkedIn): accept it (the sender sees it)
                    // or ignore it. Replying also accepts it.
                    if (conv?.request == true) DemandeMessage(id)
                    // Snapchat stopped (locked, log in again, unavailable): its text.
                    if (Service.de(id) == Service.SNAPCHAT) BandeauSnapchat()
                    // A long press on a bubble: its actions take the input's place
                    // (Répondre, Transférer, Copier, Modifier, Effacer), until a choice or a tap outside.
                    val choisi = reaction?.first
                    val navigateur = LocalContext.current
                    val contexteApp = navigateur.applicationContext
                    val bot = Assistant.entries.firstOrNull { it.fil == id }
                    if (bot == Assistant.DOT && conv?.readOnly == false) {
                        androidx.compose.material3.TextButton(onClick = { bot.ouvrir(navigateur) },
                            modifier = Modifier.fillMaxWidth()) {
                            Text(bot.bouton, color = P.accent)
                        }
                    }
                    val actions = choisi?.let { cm ->
                        actionsMessage(
                            cm,
                            fermer = { reaction = null },
                            repondre = { reponse = it; ca.jasette.android.Gestes.clavierPour = id },
                            transferer = { aTransferer = it },
                            copier = { pressePapiers.setText(AnnotatedString(it)) },
                            modifier = { aModifier = it },
                            retirer = { aRetirer = it },
                            retenir = if (Continuite.peutRetenir(id)) { mm ->
                                Continuite.retenir(id, ca.jasette.android.sansCitation(mm.text))
                                // The same system notice as « Copié ».
                                android.widget.Toast.makeText(contexteApp, t("Je vais m'en rappeler !"), android.widget.Toast.LENGTH_SHORT).show()
                            } else null,
                            enregistrer = { mm ->
                                val ctx = contexteApp
                                Thread({
                                    val n = ca.jasette.android.Enregistrer.images(ctx, mm)
                                    android.os.Handler(android.os.Looper.getMainLooper()).post {
                                        android.widget.Toast.makeText(
                                            ctx, if (n > 0) t("Image enregistrée dans Photos") else t("L'image n'a pas pu être enregistrée"),
                                            android.widget.Toast.LENGTH_SHORT,
                                        ).show()
                                    }
                                }, "enregistrer").start()
                            },
                        )
                    }.orEmpty()
                    // The actions take the input's exact place, over it (the draft and attachments
                    // stay): the bar keeps its height, the thread doesn't move.
                    androidx.compose.ui.layout.Layout(content = {
                        if (conv?.readOnly == true && id.startsWith("y:assistant:")) {
                            androidx.compose.material3.TextButton(onClick = {
                                bot?.ouvrir(navigateur)
                            }, modifier = Modifier.fillMaxWidth()) {
                                Text(bot?.bouton.orEmpty(), color = P.accent)
                            }
                        } else Saisie(
                            id, actif = Depot.pret(Service.de(id)) && conv?.readOnly != true,
                            reponse = reponse, nomConv = entete?.let { nomAffiche(it) } ?: "",
                            annulerReponse = { reponse = null },
                            cache = actions.isNotEmpty(),
                        )
                        if (actions.isNotEmpty()) BarreActions(actions)
                    }) { mesurables, contraintes ->
                        val saisie = mesurables[0].measure(contraintes)
                        val barre = mesurables.getOrNull(1)?.measure(androidx.compose.ui.unit.Constraints.fixed(saisie.width, saisie.height))
                        layout(saisie.width, saisie.height) {
                            saisie.place(0, 0)
                            barre?.place(0, 0)
                        }
                    }
                }
            }
        },
    ) { marges ->
        // Most recent at the bottom: the list is reversed.
        val inverse = liste.asReversed()
        // Emoji-only messages arriving live pop (EmojiSeul.kt); not those already there.
        val pops = remember(id) { PopsEmoji() }
        pops.observer(liste)
        LaunchedEffect(liste.lastOrNull()?.id) { if (!recherche && demandeMessage == null && liste.isNotEmpty()) etat.animateScrollToItem(0) }
        // The "…" bubble is inserted below the last message: the list keeps its place on it
        // and the bubble would stay hidden under the input. If we were at the bottom (within 80 dp),
        // scroll gently down to it; scrolled up in history, don't move.
        val ecritIci = Depot.ecritDe(id) != null
        val seuilBas = with(LocalDensity.current) { 80.dp.roundToPx() }
        LaunchedEffect(ecritIci) {
            if (ecritIci && etat.firstVisibleItemIndex <= 1 &&
                (etat.firstVisibleItemIndex == 0 || etat.firstVisibleItemScrollOffset <= seuilBas)
            ) {
                etat.animateScrollToItem(0)
            }
        }
        // The messages take the whole screen and scroll under the header and the input: their
        // heights become a contentPadding, read at measure time (the keyboard opening doesn't
        // recompose the thread).
        val margesFil = remember(marges) {
            MargesPartielles(marges, haut = true, bas = true, plusHaut = 8.dp, plusBas = 8.dp, plusCotes = 10.dp)
        }
        // The fades under the header and above the input: only if there are messages
        // on that side (reversed list: "forward" means the oldest, at the top).
        val fonduHaut = rememberApparition { etat.canScrollForward }
        val fonduBas = rememberApparition { etat.canScrollBackward }
        val densite = LocalDensity.current
        Box(Modifier.fillMaxSize()) {
        if (conv == null && liste.isEmpty() && absente.horsLigne()) {
            // Not loaded, no message received: the service isn't there.
            Box(Modifier.fillMaxSize().padding(marges)) { FilHorsLigne(Service.de(id), absente, reglages) }
        } else
        LazyColumn(
            Modifier.fillMaxSize()
                // The mask before the source: the bars' blur sees the bubbles intact, the screen
                // sees them fade at the edge of the header and input. A single source for the thread.
                .fonduBords(
                    28.dp, hautVisible = fonduHaut, basVisible = fonduBas,
                    hautDebut = { with(densite) { marges.calculateTopPadding().toPx() } },
                    basDebut = { with(densite) { marges.calculateBottomPadding().toPx() } },
                )
                .sourceFlou(LocalFlou.current, FLOU_FIL),
            state = etat,
            reverseLayout = true,
            contentPadding = margesFil,
        ) {
            // Someone is typing: the three-dot bubble, at the very bottom (Ecrit.kt).
            Depot.ecritDe(id)?.let { e -> item(key = "ecrit") { BulleEcrit(e, groupe = conv?.group == true) } }
            items(inverse.size, key = { inverse[it].id }) { i ->
                val m = inverse[i]
                val avant = inverse.getOrNull(i + 1) // the previous message in time
                val apres = inverse.getOrNull(i - 1)
                Column {
                    if (avant == null || jourDe(avant.time) != jourDe(m.time)) Jour(m.time)
                    val premier = avant == null || avant.fromMe != m.fromMe || avant.sender != m.sender
                    val dernier = apres == null || apres.fromMe != m.fromMe || apres.sender != m.sender
                    Message(
                        m, groupe = conv?.group == true || conv?.large == true, nomConv = entete?.let { nomAffiche(it) } ?: "", premier = premier, dernier = dernier,
                        surligne = if (recherche) q else "", courant = m.id == courant,
                        // The reactions bar (if the service reacts) and the actions in place of the input.
                        choisirReaction = envoyerReaction.takeIf { peutReagir(m) },
                        reagir = { coords ->
                            if (m.kind != "admin") reaction = m to coords
                        },
                        pop = pops.debut(m),
                    ) { plein = it }
                }
            }
            item {
                Box(Modifier.fillMaxWidth().padding(8.dp), contentAlignment = Alignment.Center) {
                    when {
                        Depot.chargement == id -> CircularProgressIndicator(Modifier.size(24.dp), color = P.accent)
                        Depot.plusAnciens[id] == true ->
                            TextButton(shape = formeBouton, onClick = { Depot.plusVieux(id) }) { Text(t("Messages plus anciens"), color = P.accent) }
                    }
                }
            }
        }
        // « Continuité de conversation » (Continuite.kt): under the header, for me only.
        if (!recherche) {
            // Its list open: the thread behind blurred, and neither scroll nor touch
            // reaches it (a touch there closes the list).
            if (Continuite.ouvert == id || Continuite.redaction == id || Continuite.atterrissage == id) {
                Box(Modifier.fillMaxSize().voileFlou().bloqueContinuite(), contentAlignment = Alignment.Center) {
                }
            }
            Box(Modifier.fillMaxWidth().padding(top = marges.calculateTopPadding())) {
                BandeContinuite(id, ciblePose) { cible -> Depot.aOuvrir = cible }
            }
        }
        // The reactions bar is placed in the visible area, between the header and the input.
        Box(Modifier.fillMaxSize().padding(marges).onGloballyPositioned { conteneur = it }) {
        reaction?.let { (m, bulle) ->
            val base = conteneur
            if (base == null || !bulle.isAttached || !base.isAttached) {
                reaction = null
                return@let
            }
            // A transparent veil: tapping elsewhere closes the bar.
            Box(
                Modifier.fillMaxSize().clickable(
                    interactionSource = remember { androidx.compose.foundation.interaction.MutableInteractionSource() },
                    indication = null,
                ) { reaction = null },
            )
            val sv = Service.de(m.conv)
            // Only the reactions float over the thread; the other actions are at the bottom.
            if (peutReagir(m) && (sv.reactions || AutoClean.states[m.conv]?.flagAvailable == true)) {
                val ecart = with(LocalDensity.current) { 6.dp.roundToPx() }
                Box(
                    Modifier.fillMaxSize().layout { mesurable, contraintes ->
                        val p = mesurable.measure(contraintes.copy(minWidth = 0, minHeight = 0))
                        // Read at measure time: the bubble may move when the input gives way to the actions
                        // (its move bumps PositionBulle.tic, read here, so this layout runs again).
                        PositionBulle.tic
                        val haut = if (bulle.isAttached && base.isAttached) base.localPositionOf(bulle, androidx.compose.ui.geometry.Offset.Zero)
                            else androidx.compose.ui.geometry.Offset.Zero
                        val gauche = haut.x.toInt()
                        val droite = gauche + bulle.size.width
                        val x = if (m.fromMe) droite - p.width else gauche
                        var y = haut.y.toInt() - p.height - ecart
                        if (y < 0) y = haut.y.toInt() + bulle.size.height + ecart
                        layout(contraintes.maxWidth, contraintes.maxHeight) {
                            p.place(
                                x.coerceIn(0, maxOf(0, contraintes.maxWidth - p.width)),
                                y.coerceIn(0, maxOf(0, contraintes.maxHeight - p.height)),
                            )
                        }
                    },
                ) {
                    BarreReactions(
                        m,
                        emojis = if (sv.reactions) sv.emojisReaction ?: RAPIDES else emptyList(),
                        tousEmojis = sv.reactions && sv.emojisReaction == null,
                        dismiss = { reaction = null },
                        choisir = { e ->
                            reaction = null
                            if (peutReagir(m)) envoyerReaction(m, e)
                        },
                        plus = {
                            reaction = null
                            grilleMsg = m
                        },
                    )
                }
            }
        }
        }
        }
    }
    }
    }
    grilleMsg?.let { m ->
        GrilleEmojis(fermer = { grilleMsg = null }) { e ->
            grilleMsg = null
            if (peutReagir(m)) envoyerReaction(m, e)
        }
    }

    aModifier?.let { m ->
        var texte by remember(m.id) { mutableStateOf(m.text) }
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { aModifier = null },
            containerColor = P.menu,
            title = { Text(t("Modifier le message"), color = P.texteFort) },
            text = {
                androidx.compose.material3.OutlinedTextField(
                    texte, { texte = it }, shape = formeChamp, colors = couleursChamp(), modifier = Modifier.fillMaxWidth(),
                )
            },
            confirmButton = {
                TextButton(shape = formeBouton, enabled = texte.isNotBlank() && texte.trim() != m.text, onClick = {
                    aModifier = null
                    Depot.modifierMessage(m.conv, m.id, texte)
                }) { Text(t("Enregistrer"), color = P.accent) }
            },
            dismissButton = { TextButton(shape = formeBouton, onClick = { aModifier = null }) { Text(t("Annuler"), color = P.texte) } },
        )
    }
    aRetirer?.let { m ->
        if (ca.jasette.android.SmsJson.threadDe(m.conv) != null) {
            ConfirmerEffacementSms(m.conv, m) { aRetirer = null }
        } else androidx.compose.material3.AlertDialog(
            onDismissRequest = { aRetirer = null },
            containerColor = P.menu,
            title = { Text(t("Retirer le message ?"), color = P.texteFort) },
            text = { Text(t("Il sera retiré pour tout le monde."), color = P.texte) },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    aRetirer = null
                    Depot.retirerMessage(m.conv, m.id)
                }) { Text(t("Retirer"), color = P.danger) }
            },
            dismissButton = { TextButton(shape = formeBouton, onClick = { aRetirer = null }) { Text(t("Annuler"), color = P.texte) } },
        )
    }

    aTransferer?.let { m ->
        val ctx = LocalContext.current
        ChoixTransfert(m, fermer = { aTransferer = null }) { dest, nom ->
            aTransferer = null
            Transfert.envoyer(ctx, m, dest)
            android.widget.Toast.makeText(ctx, t("Transféré à %s").format(nom), android.widget.Toast.LENGTH_SHORT).show()
        }
    }

    if (galerie) Galerie(liste, fermer = { galerie = false }) { plein = it }
    if (fiche) {
        if (conv?.group == true) FicheGroupe(id, fermer = { fiche = false }) else FichePersonne(id, fermer = { fiche = false })
    }

    plein?.let { chemin -> PhotoPleinEcran(chemin) { plein = null } }
}

@Composable
private fun PhotoPleinEcran(chemin: String, fermer: () -> Unit) {
    Dialog(onDismissRequest = fermer, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black).clickable(onClick = fermer), contentAlignment = Alignment.Center) {
            ImageFichier(chemin, Modifier.fillMaxSize(), cote = 2048, contentScale = ContentScale.Fit)
        }
    }
}

/** Phone and camera: direct call (Google) or the conversation in the official app (Meta). */
@Composable
private fun BoutonsAppel(activite: Activity, conv: ca.jasette.android.Conv) {
    when (conv.service) {
        Service.MATRIX, Service.XMPP -> if (!conv.group && !conv.large) {
            IconButton(onClick = { ca.jasette.android.AppelIntegre.lancer(conv, true) }) { Icon(Icones.camera, t("Appel vidéo")) }
            IconButton(onClick = { ca.jasette.android.AppelIntegre.lancer(conv, false) }) { Icon(Icons.Filled.Phone, t("Appeler")) }
        }
        Service.GOOGLE -> if (!conv.group && conv.number.isNotEmpty()) {
            IconButton(onClick = { Appels.video(activite, conv.number) }) { Icon(Icones.camera, t("Appel vidéo")) }
            IconButton(onClick = { Appels.telephone(activite, conv.number) }) { Icon(Icons.Filled.Phone, t("Appeler")) }
        }
        Service.MESSENGER, Service.INSTAGRAM -> {
            val nom = conv.service.court
            IconButton(onClick = { Appels.ouvrirMeta(activite, conv) }) { Icon(Icones.camera, "${t("Appel vidéo dans")} $nom") }
            IconButton(onClick = { Appels.ouvrirMeta(activite, conv) }) { Icon(Icons.Filled.Phone, "${t("Appel dans")} $nom") }
        }
        // WhatsApp, Signal and X: no calls from Jasette.
        else -> {}
    }
}

@Composable
private fun Jour(ms: Long) {
    Box(Modifier.fillMaxWidth().padding(vertical = 10.dp), contentAlignment = Alignment.Center) {
        Text(
            jour(ms), color = P.jourTexte, fontSize = 12.sp,
            // Sirène: a yellow Windows 2000 help bubble, gray border.
            modifier = (if (P.sirene) Modifier.background(P.jourFond).border(1.dp, P.bordCarte) else Modifier.carte(50.dp, P.jourFond, if (P.ega) Color.Transparent else P.bordCarte))
                .padding(horizontal = 12.dp, vertical = 3.dp),
        )
    }
}

/** The style of the thread title's two lines: no font padding, centered in its line. */
private val TITRE_SERRE = TextStyle(
    platformStyle = androidx.compose.ui.text.PlatformTextStyle(includeFontPadding = false),
    lineHeightStyle = androidx.compose.ui.text.style.LineHeightStyle(
        alignment = androidx.compose.ui.text.style.LineHeightStyle.Alignment.Center,
        trim = androidx.compose.ui.text.style.LineHeightStyle.Trim.Both,
    ),
)

/** The quick reactions of the bar (long press on a bubble). */
private val RAPIDES = listOf("❤️", "😂", "😮", "😢", "😡", "👍")

/** The "+" grid: common emojis. */
/** The size of a message author's photo (groups and spaces). */
private val PHOTO_AUTEUR = 28.dp

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Message(
    m: Msg,
    groupe: Boolean,
    nomConv: String,
    premier: Boolean,
    dernier: Boolean,
    surligne: String,
    courant: Boolean,
    choisirReaction: ((Msg, String) -> Unit)?,
    reagir: (androidx.compose.ui.layout.LayoutCoordinates) -> Unit,
    pop: Long? = null,
    agrandir: (String) -> Unit,
) {
    // « Afficher l'heure de chaque message »: the time (and date) on each bubble.
    val details = Marques.heureChaqueMessage
    val quand = if (details && jourDe(m.time) != java.time.LocalDate.now()) "${jour(m.time)} · ${heure(m.time)}" else heure(m.time)
    // Live and Sirène: no bubbles, all to the left under the run's header (Retro.kt).
    val ligne = P.retro
    val alignement = if (m.fromMe && !ligne) Alignment.End else Alignment.Start
    val c = coche(m)
    val echec = c == Coche.ECHEC
    val haptique = LocalHapticFeedback.current
    var qui by remember { mutableStateOf(false) }
    var bulle by remember { mutableStateOf<androidx.compose.ui.layout.LayoutCoordinates?>(null) }
    // Long press: the reactions bar (not on a send not yet confirmed).
    val appuiLong = {
        if (!m.local) {
            haptique.performHapticFeedback(HapticFeedbackType.LongPress)
            bulle?.let(reagir)
        }
    }
    val doubleToucher: (() -> Unit)? = if (choisirReaction == null || m.local || m.kind == "admin" || echec || m.id.isBlank()) null
        else Marques.reactionParDefaut(m.conv)?.let { emoji ->
            { choisirReaction(m, emoji) }
        }
    val reessayer = { Depot.reessayer(m.conv, m.tmpId) }
    val aReactions = m.reactions.isNotEmpty()
    // In a group or a space, in bubbles: the author's photo (§5.13) to the left
    // of a run's first bubble, an aligned empty slot for the following ones.
    val photoAuteur = groupe && !m.fromMe && !ligne
    Row(Modifier.fillMaxWidth().padding(top = if (premier) 8.dp else 2.dp, bottom = if (aReactions) 20.dp else 0.dp)) {
    if (photoAuteur) {
        if (premier) {
            AvatarAuteur(m.sender.ifEmpty { nomConv }, Depot.avatarAuteur(m), PHOTO_AUTEUR)
        } else {
            Spacer(Modifier.width(PHOTO_AUTEUR))
        }
        Spacer(Modifier.width(6.dp))
    }
    Column(
        Modifier.weight(1f),
        horizontalAlignment = alignement,
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        if (AutoClean.states[m.conv]?.flags?.contains(m.id) == true) {
            Icon(Icones.flag, if (ca.jasette.android.Langue.anglais) "Flagged" else "Message marqué",
                tint = P.accent, modifier = Modifier.clip(formeRonde).background(P.menu).padding(3.dp).size(16.dp))
        }
        if (ligne) {
            if (premier || details) {
                val qui = when {
                    m.fromMe -> monNom(ca.jasette.android.Service.de(m.conv))
                    m.sender.isNotEmpty() -> m.sender
                    else -> nomConv.ifEmpty { null }
                }
                EnteteLigne(qui, m.fromMe, quand, (12f * ca.jasette.android.Marques.tailleMessages).sp)
            }
        } else if (groupe && !m.fromMe && premier && m.sender.isNotEmpty() && !m.text.startsWith("↪ ")) {
            // (A reply's line already names its author: « Martin a répondu à Christ ».)
            Text(
                m.sender, color = P.expediteur, fontSize = 12.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(start = 12.dp),
            )
        }
        // A reply: the message replied to, above the bubble (Citation.kt), like Messenger.
        val cit = remember(m.text) { ca.jasette.android.citation(m.text) }
        if (cit != null) Citee(m, cit.first, nomConv, ligne, groupe)
        // The body (attachments and bubble), with the reactions chip straddling its bottom edge.
        Box(if (ligne) Modifier.padding(start = retraitLigne) else Modifier) {
            Column(
                Modifier.onGloballyPositioned { bulle = it; PositionBulle.bouge() },
                horizontalAlignment = alignement,
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                val activiteDot = m.conv == Assistant.DOT.fil && !m.fromMe && m.kind == "dots_activity"
                if (!activiteDot) for (p in m.attachments) {
                    if (p.estAudio) {
                        PieceVocale(m.fromMe, p, LocalMood.current, appuiLong, doubleToucher)
                    } else if (p.estVideo) {
                        PieceVideo(p, envoi = c == Coche.ENVOI && m.local, appuiLong = appuiLong, doubleToucher = doubleToucher)
                    } else if (p.estImage || Depot.vignettes.containsKey(p.mediaId)) {
                        PieceImage(p, envoi = c == Coche.ENVOI && m.local, appuiLong = appuiLong, doubleToucher = doubleToucher, agrandir = agrandir)
                    } else {
                        PieceAutre(p.name.ifEmpty { p.mime }, p, appuiLong, doubleToucher)
                    }
                }
                if (m.attachments.isEmpty() && m.media.isNotEmpty()) PieceAutre(ca.jasette.android.traduirePont(m.media), null, appuiLong, doubleToucher, sansFichier = m)
                // A card with a title and image already says where the link goes: the address
                // leaves the text (and the bubble disappears if only it remained).
                // Link previews (PROTOCOLE.md, §5.9) are asked when the message comes on screen,
                // as the thread scrolls, and arrive when they are ready.
                LaunchedEffect(m.id, m.text, m.apercu, ca.jasette.android.Apercus.actifs) {
                    ca.jasette.android.Apercus.voir(m, Depot.connexionServeur())
                }
                val apercuLien = ca.jasette.android.Apercus.de(m)
                // A text from a bridge (« 🚫 Message retiré »…), in the UI language.
                val texteMontre = ca.jasette.android.traduirePont(cit?.second ?: m.text, m.kind == "admin") +
                    if (m.edited && m.text.isNotEmpty()) " " + t("(modifié)") else ""
                val texteSansLien = apercuLien
                    ?.takeIf { (a, img) -> a.title.isNotEmpty() && img != null && java.io.File(img).isFile }
                    ?.let { (a, _) -> ca.jasette.android.Liens.sansLien(texteMontre, a.url) }
                    ?: texteMontre
                // A single emoji: twice as big, no bubble (and a pop if it just arrived).
                val seul = apercuLien == null && ca.jasette.android.emojiSeul(texteSansLien)
                if (activiteDot) {
                    val ctx = LocalContext.current
                    val p = m.attachments.firstOrNull()
                    val photo = p?.let { Depot.medias[it.mediaId] }
                    if (p != null && photo == null) LaunchedEffect(p.mediaId) { Depot.telecharger(p) }
                    Row(Modifier.widthIn(max = 310.dp).clip(RoundedCornerShape(20.dp))
                        .background(P.surface).clickable { Assistant.DOT.ouvrir(ctx) }.padding(13.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        if (photo != null) ImageFichier(photo, Modifier.size(66.dp, 46.dp).clip(RoundedCornerShape(9.dp)))
                        else Text("🌐", fontSize = 25.sp)
                        Column(Modifier.weight(1f, fill = false)) {
                            Text(m.text, fontWeight = FontWeight.SemiBold, color = P.texteFort)
                            Text(t("Fureteur de") + " " + nomConv, fontSize = 13.sp, color = P.textePale)
                        }
                    }
                } else if (m.conv == Assistant.DOT.fil && !m.fromMe && m.kind == "dots_browser") {
                    CarteNavigateurDot(nomConv, m.text)
                } else if (seul) {
                    val taille = 15f * ca.jasette.android.Marques.tailleMessages * ECHELLE_EMOJI_SEUL
                    Box(
                        Modifier.let { if (courant) it.border(2.dp, P.trouve) else it }
                            .combinedClickable(onClick = { if (echec) reessayer() }, onDoubleClick = doubleToucher, onLongClick = appuiLong)
                            .padding(horizontal = 2.dp)
                            .popElastique(pop),
                    ) {
                        Text(texteSansLien.trim(), fontSize = taille.sp, lineHeight = (taille * 1.2f).sp)
                    }
                } else if (texteSansLien.isNotEmpty() && ligne) {
                    // No bubble: the text alone, the check mark at the end of my last line.
                    val contexte = LocalContext.current
                    Row(
                        Modifier.let { if (courant) it.border(2.dp, P.trouve) else it }
                            .combinedClickable(onClick = { if (echec) reessayer() }, onDoubleClick = doubleToucher, onLongClick = appuiLong)
                            .padding(vertical = 1.dp),
                        verticalAlignment = Alignment.Bottom,
                    ) {
                        Text(
                            avecLiens(surligner(texteSansLien, surligne, courant), false, dot = m.conv == Assistant.DOT.fil) { ouvrirLien(contexte, it) },
                            color = couleurTexteLigne(m.fromMe),
                            fontSize = (15f * ca.jasette.android.Marques.tailleMessages).sp,
                            lineHeight = (20f * ca.jasette.android.Marques.tailleMessages).sp,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (m.fromMe && (dernier || details || echec)) {
                            Spacer(Modifier.width(4.dp))
                            Box(Modifier.padding(bottom = 3.dp)) { IconeCoche(c, surBulle = false) }
                        }
                    }
                    apercuLien?.let { (a, image) -> CarteApercu(a, image, appuiLong, doubleToucher) }
                } else if (texteSansLien.isNotEmpty()) {
                    val rayon = 18.dp
                    val forme = if (m.fromMe) {
                        formeBulle(rayon, rayon, if (dernier) 4.dp else rayon, rayon)
                    } else {
                        formeBulle(rayon, rayon, rayon, if (dernier) 4.dp else rayon)
                    }
                    // Sent: the accent gradient (EGA blue); received: the surface and its border.
                    // With a Mood: its own colors.
                    val mood = LocalMood.current
                    Column(
                        Modifier.widthIn(max = 300.dp).clip(forme)
                            .let {
                                when {
                                    mood != null && m.fromMe -> it.background(mood.envoye)
                                    mood != null -> it.background(mood.recue(P.clair))
                                    m.fromMe -> it.background(P.degrade)
                                    else -> it.background(P.surface)
                                }
                            }
                            .let {
                                when {
                                    courant -> it.border(2.dp, P.trouve, forme)
                                    !m.fromMe && P.bordBulle.alpha > 0f -> it.border(1.dp, P.bordBulle, forme)
                                    else -> it
                                }
                            }
                            .combinedClickable(onClick = { if (echec) reessayer() }, onDoubleClick = doubleToucher, onLongClick = appuiLong)
                            .padding(horizontal = 13.dp, vertical = 8.dp),
                    ) {
                        val contexte = LocalContext.current
                        Text(
                            avecLiens(surligner(texteSansLien, surligne, courant), m.fromMe, mood?.texteEnvoye, dot = m.conv == Assistant.DOT.fil) { ouvrirLien(contexte, it) },
                            color = when {
                                mood != null && m.fromMe -> mood.texteEnvoye
                                mood != null -> mood.texteRecu(P.clair)
                                m.fromMe -> P.surAccent
                                else -> P.texteFort
                            },
                            fontSize = (15f * ca.jasette.android.Marques.tailleMessages).sp,
                            lineHeight = (20f * ca.jasette.android.Marques.tailleMessages).sp,
                        )
                    }
                    apercuLien?.let { (a, image) -> CarteApercu(a, image, appuiLong, doubleToucher) }
                } else {
                    // Only the address remained (an Instagram share, for example):
                    // the card alone, no empty bubble.
                    apercuLien?.let { (a, image) -> CarteApercu(a, image, appuiLong, doubleToucher) }
                }
            }
            if (aReactions) {
                Reactions(
                    m,
                    // Flush with the bubble's edge: its right for mine, its left for the others.
                    Modifier.align(if (m.fromMe && !ligne) Alignment.BottomEnd else Alignment.BottomStart)
                        .offset(y = 19.dp),
                ) { qui = true }
            }
        }
        // A received verification code (Codes.kt): "📋 482913", under the bubble,
        // before the time (as on desktop).
        val aCode = !m.fromMe && remember(m.text) { ca.jasette.android.codeVerification(m.text) } != null
        if (aCode) {
            BoutonCode(
                m,
                Modifier.padding(start = if (ligne) retraitLigne else 4.dp, top = if (aReactions) 16.dp else 0.dp),
            )
        }
        // Under the bubble, as on desktop: the time and check mark at the end of a
        // run of messages, or everywhere with « Afficher l'heure de chaque message »
        // (always under my messages' standalone attachments).
        if (ligne) {
            // No bubble, the time is in the header: the check mark alone under an attachment sent without text.
            if (m.fromMe && (m.text.isEmpty() || ca.jasette.android.emojiSeul(m.text)) && (dernier || details || echec)) {
                Row(Modifier.padding(start = retraitLigne, top = if (aReactions) 16.dp else 0.dp)) { IconeCoche(c, surBulle = false) }
            }
        } else if (dernier || details || echec || (m.text.isEmpty() && m.fromMe)) {
            Row(
                Modifier.padding(horizontal = 6.dp)
                    .padding(top = if (aReactions && !aCode) 16.dp else 0.dp)
                    .let { if (echec) it.clickable(onClick = reessayer) else it },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(quand, color = P.textePale, fontSize = 11.sp)
                IconeCoche(c, surBulle = false)
            }
        }
        if (echec && Depot.peutReessayer(m.tmpId)) {
            Text(
                t("Échec de l'envoi · Réessayer"), color = P.danger, fontSize = 12.sp,
                modifier = Modifier.clip(forme(8.dp)).clickable(onClick = reessayer)
                    .padding(horizontal = 6.dp, vertical = 2.dp),
            )
        }
    }
    }
    if (qui) QuiAReagi(m, choisirReaction) { qui = false }
}

/**
 * The button of a received verification code (Codes.kt, like src/codes.rs on
 * desktop): the copy icon and the code; a tap copies the code alone (without
 * dashes) and says « Copié » for a moment.
 */
/**
 * The message replied to: « ↩ Alexandre t'a répondu », then the quoted text in a
 * smaller, dimmer bubble, tucked under the top of the real one (Messenger's look).
 */
@Composable
private fun Citee(m: Msg, c: ca.jasette.android.Citation, nomConv: String, ligne: Boolean, groupe: Boolean) {
    val trouve = remember(m.id, c) {
        if (c.auteur != null || c.moi) null
        else ca.jasette.android.auteurCite(c, Depot.messages[m.conv].orEmpty().filter { it.id != m.id && it.time <= m.time })
    }
    val citeMoi = c.moi || trouve?.fromMe == true
    val auteur = c.auteur ?: trouve?.takeIf { !it.fromMe }?.let { it.sender.ifEmpty { nomConv } }
    // A group: first names; one-to-one: the whole name (a nickname like « Mon Amour ❤️ »).
    fun prenom(n: String) = if (groupe) n.trim().substringBefore(' ').ifEmpty { n } else n.trim()
    val expediteur = prenom(m.sender.ifEmpty { nomConv })
    val libelle = when {
        m.fromMe && citeMoi -> t("Tu t'es répondu")
        m.fromMe && auteur != null -> t("Tu as répondu à") + " " + prenom(auteur)
        !m.fromMe && citeMoi && expediteur.isNotEmpty() -> expediteur + " " + t("t'a répondu")
        !m.fromMe && auteur != null && expediteur.isNotEmpty() && prenom(auteur) == expediteur -> expediteur + " " + t("s'est répondu")
        !m.fromMe && auteur != null && expediteur.isNotEmpty() -> expediteur + " " + t("a répondu à") + " " + prenom(auteur)
        // The quote's author unknown: at least who replied.
        m.fromMe -> t("Tu as répondu")
        expediteur.isNotEmpty() -> expediteur + " " + t("a répondu")
        else -> t("Réponse")
    }
    val texte = ca.jasette.android.traduirePont(c.texte)
    // A quoted link: its preview, small (thumbnail and title), like the desktop.
    val cite = trouve ?: remember(m.id, c) {
        ca.jasette.android.auteurCite(c, Depot.messages[m.conv].orEmpty().filter { it.id != m.id && it.time <= m.time })
    }
    // A quoted photo (« 📷 Photo »): the last earlier image from that side, shown small.
    val photo = remember(m.id, c, cite) {
        if (!c.texte.trim().startsWith("📷")) null
        else (cite?.takeIf { x -> x.attachments.any { it.estImage } } ?: Depot.messages[m.conv].orEmpty()
            .filter { x -> x.id != m.id && x.time <= m.time && x.attachments.any { it.estImage } }
            .filter { x -> when { c.moi -> x.fromMe; c.auteur != null -> !x.fromMe; else -> true } }
            .maxByOrNull { it.time })
            ?.attachments?.firstOrNull { it.estImage }
    }?.let { p -> Depot.medias[p.mediaId] ?: Depot.vignettes[p.mediaId] }
    val apercu = cite?.takeIf { c.texte.trim().startsWith("http") }
        ?.let { ca.jasette.android.Apercus.de(it) }
        ?.takeIf { it.first.title.isNotBlank() }
    Column(
        Modifier.let { if (ligne) it.padding(start = retraitLigne) else it }.padding(top = 2.dp),
        horizontalAlignment = if (m.fromMe && !ligne) Alignment.End else Alignment.Start,
    ) {
        Text(
            "↩ $libelle", color = P.textePale, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 6.dp),
        )
        if (texte.isNotEmpty()) {
            Box(
                Modifier.padding(top = 3.dp).widthIn(max = 280.dp).offset(y = 6.dp).clip(RoundedCornerShape(16.dp))
                    .background(P.surface.copy(alpha = 0.55f))
                    .let { if (P.bordBulle.alpha > 0f) it.border(1.dp, P.bordBulle.copy(alpha = 0.5f), RoundedCornerShape(16.dp)) else it }
                    .padding(start = 12.dp, end = 12.dp, top = 6.dp, bottom = 12.dp),
            ) {
                if (photo != null) {
                    ImageFichier(photo, Modifier.size(64.dp).clip(RoundedCornerShape(10.dp)), cote = 240)
                } else if (apercu != null) {
                    val (a, image) = apercu
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        if (image != null) {
                            ImageFichier(image, Modifier.size(44.dp).clip(RoundedCornerShape(8.dp)), cote = 160)
                            Spacer(Modifier.width(8.dp))
                        }
                        Column(Modifier.weight(1f, fill = false)) {
                            // One line: a title can carry line breaks.
                            Text(
                                a.title.split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" "),
                                color = P.texte, fontSize = (13f * ca.jasette.android.Marques.tailleMessages).sp,
                                fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                a.site.ifEmpty { android.net.Uri.parse(a.url).host?.removePrefix("www.") ?: "" },
                                color = P.textePale, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                } else {
                    Text(
                        texte, color = P.textePale, fontSize = (13f * ca.jasette.android.Marques.tailleMessages).sp,
                        lineHeight = (17f * ca.jasette.android.Marques.tailleMessages).sp, maxLines = 3, overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun BoutonCode(m: Msg, modifier: Modifier = Modifier) {
    val code = remember(m.text) { ca.jasette.android.codeVerification(m.text) } ?: return
    val pressePapiers = LocalClipboardManager.current
    var copie by remember(m.id) { mutableStateOf(false) }
    LaunchedEffect(copie) {
        if (copie) {
            kotlinx.coroutines.delay(1600)
            copie = false
        }
    }
    val teinte = if (copie) P.succes else P.texte
    Row(
        modifier.clip(forme(999.dp))
            .background(P.surface)
            .border(1.dp, P.traitFin, forme(999.dp))
            .clickable {
                pressePapiers.setText(AnnotatedString(code))
                copie = true
            }
            .padding(horizontal = 10.dp, vertical = 4.dp)
            .semantics { contentDescription = "${t("Copier le code")} $code" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(if (copie) Icons.Filled.Check else Icones.copier, null, tint = teinte, modifier = Modifier.size(14.dp))
        Text(if (copie) "${t("Copié")} $code" else code, color = teinte, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
    }
}

/**
 * The check mark of one of my messages: ⏱ sending, ✓ sent, gray ✓✓ delivered,
 * accent ✓✓ read, red ⚠ failed (tap the bubble to retry).
 */
@Composable
private fun IconeCoche(c: Coche, surBulle: Boolean) {
    val pale = if (surBulle) P.heureEnvoyee else P.textePale
    val lu = if (surBulle) P.luSurBulle else P.accent
    val (icone, couleur, nom) = when (c) {
        Coche.AUCUNE -> return
        Coche.ENVOI -> Triple(Icones.horloge, pale, t("Envoi…"))
        Coche.ENVOYE -> Triple(Icons.Filled.Check, pale, t("Envoyé"))
        Coche.DISTRIBUE -> Triple(Icones.doubleCoche, pale, t("Distribué"))
        Coche.LU -> Triple(Icones.doubleCoche, lu, t("Lu"))
        Coche.ECHEC -> Triple(Icons.Filled.Warning, if (surBulle) P.echecSurBulle else P.danger, t("Échec"))
    }
    Icon(icone, nom, tint = couleur, modifier = Modifier.size(14.dp))
}

/** The floating reactions bar, above the bubble. */
@Composable
private fun BarreReactions(
    m: Msg,
    choisir: (String) -> Unit,
    plus: () -> Unit,
    /** The quick reactions; GroupMe and Mastodon: ❤️ only, and no « + » ([tousEmojis] false). */
    emojis: List<String> = RAPIDES,
    tousEmojis: Boolean = true,
    dismiss: () -> Unit,
) {
    val mienne = m.reactions.firstOrNull { it.fromMe }?.emoji
    Row(
        Modifier.flottant(26.dp)
            .padding(horizontal = 6.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(Modifier.weight(1f, fill = false).horizontalScroll(rememberScrollState())) {
            for (e in emojis) {
                Box(
                    Modifier.size(42.dp).clip(formeRonde)
                        .background(if (e == mienne) (if (P.ega) P.choisi else P.accent.copy(alpha = 0.35f)) else Color.Transparent)
                        .clickable { choisir(e) },
                    contentAlignment = Alignment.Center,
                ) { Text(e, fontSize = 24.sp) }
            }
        }
        if (tousEmojis) Box(
            Modifier.size(38.dp).clip(formeRonde).background(P.choisi).clickable(onClick = plus),
            contentAlignment = Alignment.Center,
        ) { Icon(Icons.Filled.Add, t("Plus de réactions"), tint = P.texteFort, modifier = Modifier.size(20.dp)) }
        AutoCleanFlag(m, dismiss)
    }
}

/**
 * The reactions "+" (and the quick emoji's « Autre… »): every emoji (Emojis.kt,
 * the desktop's catalogue), by group, with a search by (English) name.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun GrilleEmojis(fermer: () -> Unit, choisir: (String) -> Unit) {
    val ctx = LocalContext.current
    val tous = remember { ca.jasette.android.Emojis.catalogue(ctx) }
    var groupe by remember { mutableStateOf(ca.jasette.android.Emojis.GROUPES.first().first) }
    var filtre by remember { mutableStateOf("") }
    val choix = remember(groupe, filtre) { ca.jasette.android.Emojis.choix(tous, groupe, filtre) }
    ModalBottomSheet(onDismissRequest = fermer, containerColor = P.menu) {
        ChampFiltre(filtre, focaliser = false, surSurface = true) { filtre = it }
        LazyRow(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp)) {
            items(ca.jasette.android.Emojis.GROUPES) { (g, icone) ->
                val actif = filtre.isEmpty() && g == groupe
                Box(
                    Modifier.size(42.dp).clip(formeRonde)
                        .background(if (actif) P.champ else Color.Transparent)
                        .clickable { groupe = g; filtre = "" },
                    contentAlignment = Alignment.Center,
                ) { Text(icone, fontSize = 22.sp, modifier = Modifier.graphicsLayer { alpha = if (actif) 1f else 0.7f }) }
            }
        }
        if (choix.isEmpty()) {
            Text(t("Aucun emoji"), color = P.textePale, fontSize = 14.sp, modifier = Modifier.padding(16.dp))
        }
        LazyVerticalGrid(
            GridCells.Adaptive(48.dp),
            Modifier.fillMaxWidth().heightIn(max = 420.dp).padding(horizontal = 8.dp),
        ) {
            items(choix) { e ->
                Box(
                    Modifier.size(48.dp).clip(formeRonde).clickable { choisir(e) },
                    contentAlignment = Alignment.Center,
                ) { Text(e, fontSize = 26.sp) }
            }
        }
        Spacer(Modifier.size(24.dp))
    }
}

/** Tapping the chip: who reacted with what. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun QuiAReagi(m: Msg, choisirReaction: ((Msg, String) -> Unit)?, fermer: () -> Unit) {
    ModalBottomSheet(onDismissRequest = fermer, containerColor = P.menu) {
        Column(Modifier.fillMaxWidth().padding(bottom = 24.dp)) {
            Text(
                t("Réactions"), color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 17.sp,
                modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
            )
            for (r in m.reactions.sortedByDescending { it.fromMe }) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(r.emoji, fontSize = 24.sp)
                    Spacer(Modifier.width(14.dp))
                    Text(
                        if (r.fromMe) t("Vous") else r.sender.ifEmpty { t("Quelqu'un") },
                        color = P.texteFort, modifier = Modifier.weight(1f),
                    )
                    if (r.fromMe && choisirReaction != null && Service.de(m.conv).reactions) {
                        TextButton(shape = formeBouton, onClick = {
                            fermer()
                            choisirReaction(m, r.emoji)
                        }) { Text(t("Retirer"), color = P.accent) }
                    }
                }
            }
        }
    }
}

/**
 * The reactions chip, riding on the bottom of the bubble: emojis grouped
 * with their count. The same in every theme: dark gray, a hairline black
 * border, nothing behind the emoji (mine is told by a bold count, not a tint).
 */
@Composable
private fun Reactions(m: Msg, modifier: Modifier, toucher: () -> Unit) {
    val groupes = m.reactions.groupBy { it.emoji }
    val forme = formePilule
    Row(
        modifier.clip(forme).background(Color(if (P.ega) 0xFF555555 else 0xFF2C2C2E))
            .border(androidx.compose.ui.unit.Dp.Hairline, Color.Black, forme).clickable(onClick = toucher)
            .padding(horizontal = 7.dp, vertical = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for ((emoji, quiLaMis) in groupes) {
            val mienne = quiLaMis.any { it.fromMe }
            Row(Modifier.padding(horizontal = 3.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(emoji, fontSize = 14.sp)
                if (quiLaMis.size > 1) {
                    Spacer(Modifier.width(2.dp))
                    Text(
                        quiLaMis.size.toString(), color = Color(0xFFEBEBEB), fontSize = 12.sp,
                        fontWeight = if (mienne) FontWeight.SemiBold else FontWeight.Normal,
                    )
                }
            }
        }
    }
}

/** An image (or the thumbnail of a video being sent, with ▶). */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PieceImage(p: Piece, envoi: Boolean, appuiLong: () -> Unit, doubleToucher: (() -> Unit)?, agrandir: (String) -> Unit) {
    val vignette = Depot.vignettes[p.mediaId]
    val chemin = if (p.estImage) Depot.medias[p.mediaId] else vignette
    // On screen (the list only composes what is visible, or nearly): request it.
    if (p.estImage && chemin == null) LaunchedEffect(p.mediaId) { Depot.telecharger(p) }
    val ratio = if (p.w > 0 && p.h > 0) (p.w.toFloat() / p.h).coerceIn(0.5f, 2.5f) else 1.3f
    val cadre = cadrePiece(ratio)
    Box(contentAlignment = Alignment.Center) {
        if (chemin != null) {
            ImageFichier(
                chemin,
                cadre.combinedClickable(onClick = { if (p.estImage) agrandir(chemin) }, onDoubleClick = doubleToucher, onLongClick = appuiLong),
            )
        } else {
            Box(cadre.combinedClickable(onClick = {}, onDoubleClick = doubleToucher, onLongClick = appuiLong), contentAlignment = Alignment.Center) {
                if (Depot.echecs.containsKey(p.mediaId)) {
                    Text(t("Image indisponible"), color = P.textePale, fontSize = 12.sp)
                } else {
                    CircularProgressIndicator(Modifier.size(22.dp), color = P.textePale, strokeWidth = 2.dp)
                }
            }
        }
        if (vignette != null && !p.estImage) {
            Icon(
                Icons.Filled.PlayArrow, null, tint = Color.White,
                modifier = Modifier.size(44.dp).clip(formeRonde).background(Color(0x88000000)).padding(6.dp),
            )
        }
        // Sending: a veil and a spinner (progress is not known).
        if (envoi && chemin != null) {
            Box(Modifier.matchParentSize().clip(forme(16.dp)).background(Color(0x66000000)), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(Modifier.size(30.dp), color = Color.White, strokeWidth = 3.dp)
            }
        }
    }
}

/** The frame of an image or video in the thread, by theme. */
@Composable
private fun cadrePiece(ratio: Float): Modifier = Modifier.widthIn(max = 260.dp).fillMaxWidth(0.7f).aspectRatio(ratio)
    .let {
        when {
            // Live: the photo in a 3 dp white frame, with a bluish shadow.
            P.live -> it.shadow(4.dp, forme(6.dp), ambientColor = couleur(0x143c78), spotColor = couleur(0x143c78))
                .clip(forme(6.dp)).background(Color.White).padding(3.dp).clip(forme(4.dp)).background(P.surface)
            // Sirène: a simple dark line.
            P.sirene -> it.background(P.surface).border(1.dp, couleur(0x404040))
            else -> it.carte(16.dp)
        }
    }

/**
 * A video, sent or received: its first frame with ▶ (a dark frame until the
 * thumbnail exists). Fetched when it comes on screen, like an image; the
 * thumbnail is then made from the file ([Depot.assurerVignette]). A tap opens
 * it in the system player, downloading it first if needed ([Depot.ouvrirPiece]).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PieceVideo(p: Piece, envoi: Boolean, appuiLong: () -> Unit, doubleToucher: (() -> Unit)?) {
    val id = p.mediaId
    val fichier = Depot.medias[id]
    val vignette = Depot.vignettes[id]
    val attente = Depot.telechargements.containsKey(id)
    val echec = !attente && Depot.echecs.containsKey(id)
    val present = remember(fichier) { fichier != null && java.io.File(fichier).isFile }
    // On screen: request the video itself (full: not a service's preview image).
    if (!present && !id.startsWith("local:") && id.isNotEmpty()) LaunchedEffect(id) { Depot.telecharger(p, original = true) }
    if (vignette == null) LaunchedEffect(id, fichier) { Depot.assurerVignette(p) }
    // The video's own shape (portrait from a phone…): the bridge's w/h,
    // otherwise its first frame's; 16:9 until then.
    val ratioVignette = remember(vignette) {
        vignette?.let {
            val o = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
            android.graphics.BitmapFactory.decodeFile(it.toString(), o)
            if (o.outWidth > 0 && o.outHeight > 0) o.outWidth.toFloat() / o.outHeight else null
        }
    }
    val ratio = when {
        p.w > 0 && p.h > 0 -> p.w.toFloat() / p.h
        ratioVignette != null -> ratioVignette
        else -> 16f / 9f
    }.coerceIn(0.5f, 2.5f)
    val cadre = cadrePiece(ratio).background(Color(0xFF1C1C1E))
        .combinedClickable(onClick = { Depot.ouvrirPiece(p) }, onDoubleClick = doubleToucher, onLongClick = appuiLong)
    Box(contentAlignment = Alignment.Center) {
        if (vignette != null) ImageFichier(vignette, cadre, cote = 480) else Box(cadre)
        when {
            envoi -> {}
            echec -> Text(
                t("Indisponible · réessayer"), color = Color.White, fontSize = 12.sp,
                modifier = Modifier.clip(formePilule).background(Color(0x88000000)).padding(horizontal = 10.dp, vertical = 4.dp),
            )
            else -> Box(contentAlignment = Alignment.Center) {
                Icon(
                    Icons.Filled.PlayArrow, null, tint = Color.White,
                    modifier = Modifier.size(44.dp).clip(formeRonde).background(Color(0x88000000)).padding(6.dp),
                )
                if (attente) CircularProgressIndicator(Modifier.size(44.dp), color = Color.White, strokeWidth = 2.dp)
            }
        }
        // Sending: a veil and a spinner (progress is not known).
        if (envoi) {
            Box(Modifier.matchParentSize().clip(forme(16.dp)).background(Color(0x66000000)), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(Modifier.size(30.dp), color = Color.White, strokeWidth = 3.dp)
            }
        }
    }
}

/**
 * An attachment that is not an image (PDF, document…), sent or received: a
 * tap downloads it if needed then opens it with the system app
 * ([Depot.ouvrirPiece]). While downloading, a small spinner; after a
 * failure, « Indisponible · réessayer ». Without [piece] (the service only gave
 * the name), nothing to open.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PieceAutre(nom: String, piece: Piece?, appuiLong: () -> Unit = {}, doubleToucher: (() -> Unit)? = null, sansFichier: Msg? = null) {
    val attente = piece != null && Depot.telechargements.containsKey(piece.mediaId)
    val echec = piece != null && !attente && Depot.echecs.containsKey(piece.mediaId)
    Row(
        Modifier.carte(16.dp)
            .combinedClickable(
                onClick = { if (piece != null) Depot.ouvrirPiece(piece) else if (sansFichier != null) Depot.rechargerFil(sansFichier.conv) },
                onDoubleClick = doubleToucher, onLongClick = appuiLong,
            )
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (attente) {
            CircularProgressIndicator(Modifier.size(14.dp), color = P.textePale, strokeWidth = 2.dp)
        } else if (piece?.estVideo == true) {
            Icon(Icones.video, null, tint = P.textePale, modifier = Modifier.size(16.dp))
        } else if (piece?.estAudio == true) {
            Icon(Icones.audio, null, tint = P.textePale, modifier = Modifier.size(16.dp))
        } else {
            Text("📎", fontSize = 13.sp)
        }
        Column(Modifier.weight(1f, fill = false)) {
            Text(nom, color = P.texte, fontSize = 13.sp)
            when {
                attente -> Text(t("Téléchargement…"), color = P.textePale, fontSize = 11.sp)
                echec -> Text(t("Indisponible · réessayer"), color = P.danger, fontSize = 11.sp)
                // Google gave only the name: the phone's Messages hasn't got the file yet (pont/attente.go).
                sansFichier != null && !sansFichier.fromMe -> Text(
                    t(
                        when {
                            sansFichier.status == "INCOMING_YET_TO_MANUAL_DOWNLOAD" -> "Téléchargement auto désactivé dans Messages"
                            "FAILED" in sansFichier.status || "CANCELED" in sansFichier.status -> "Échec du téléchargement dans Messages · réessayer"
                            else -> "Pas encore reçue · toucher pour réessayer"
                        },
                    ),
                    color = P.textePale, fontSize = 11.sp,
                )
            }
        }
    }
}

/**
 * The send bar: the (+) attachments button, the rounded field and the
 * send button. Chosen attachments show as thumbnails above, with
 * a ✕ to remove each, until sent.
 */
/** « Demande de message · Accepter · Ignorer » above the field (`accept` and `ignore` commands). */
@Composable
private fun DemandeMessage(conv: String) {
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(t("Demande de message"), color = P.textePale, fontSize = 13.sp)
        TextButton(onClick = { Depot.commande(org.json.JSONObject().put("cmd", "accept").put("conv", conv)) }) { Text(t("Accepter")) }
        TextButton(onClick = {
            // Snapchat: a friend request goes to Jasette's archives (still there to accept); nothing to Snap.
            if (Service.de(conv) == Service.SNAPCHAT) Depot.archiver(conv, true)
            else Depot.commande(org.json.JSONObject().put("cmd", "ignore").put("conv", conv))
        }) { Text(t("Ignorer")) }
    }
}

@Composable
private fun Saisie(
    conv: String,
    actif: Boolean,
    /** « Répondre »: the message replied to (the bar above the field), or null. */
    reponse: Msg? = null,
    nomConv: String = "",
    annulerReponse: () -> Unit = {},
    /** The message actions are shown instead: not drawn, its state kept. */
    cache: Boolean = false,
) {
    val ctx = LocalContext.current
    val focus = androidx.compose.ui.platform.LocalFocusManager.current
    LaunchedEffect(cache) { if (cache) focus.clearFocus() }
    var texte by remember(conv) { mutableStateOf("") }
    var champ by remember(conv) { mutableStateOf(TextFieldValue("")) }
    // A draft from « Répondre avec le contexte » (Continuite.kt).
    val brouillon = Continuite.brouillon
    LaunchedEffect(brouillon) {
        if (brouillon != null && brouillon.first == conv) {
            texte = brouillon.second
            Continuite.brouillon = null
            // The keyboard opens, the cursor at the end of the text.
            ca.jasette.android.Gestes.clavierPour = conv
        }
    }
    val pieces = remember(conv) { mutableStateListOf<Uri>() }
    var choix by remember { mutableStateOf(false) }
    var erreurEnvoi by remember(conv) { mutableStateOf<String?>(null) }
    var capture by remember { mutableStateOf<Uri?>(null) }
    // A voice message being recorded (Vocal.kt): since when (elapsedRealtime), 0 = not recording.
    var debutVocal by remember(conv) { mutableStateOf(0L) }
    var secondesVocal by remember(conv) { mutableStateOf(0) }
    fun commencerVocal() {
        erreurEnvoi = null
        Vocal.arreter()
        if (Enregistrement.commencer(ctx)) {
            secondesVocal = 0
            debutVocal = android.os.SystemClock.elapsedRealtime()
        } else {
            erreurEnvoi = t("Micro indisponible")
        }
    }
    val permissionMicro = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        if (ok) commencerVocal() else erreurEnvoi = t("Autorise le micro pour envoyer un message vocal.")
    }
    LaunchedEffect(debutVocal) {
        while (debutVocal != 0L) {
            secondesVocal = ((android.os.SystemClock.elapsedRealtime() - debutVocal) / 1000).toInt()
            kotlinx.coroutines.delay(250)
        }
    }
    // Leaving the thread while recording: thrown away, never sent by surprise.
    androidx.compose.runtime.DisposableEffect(conv) {
        onDispose { Enregistrement.annuler() }
    }
    fun ajouter(l: List<Uri>) {
        erreurEnvoi = null
        for (u in l) if (u !in pieces) pieces.add(u)
    }
    val galerie = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(10)) { ajouter(it) }
    val fichiers = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { ajouter(it) }
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok ->
        capture?.let { if (ok) ajouter(listOf(it)) }
    }
    val video = rememberLauncherForActivityResult(ActivityResultContracts.CaptureVideo()) { ok ->
        capture?.let { if (ok) ajouter(listOf(it)) }
    }
    // Opened by the « Répondre » swipe: cursor in the field, keyboard open.
    val focusSaisie = remember { androidx.compose.ui.focus.FocusRequester() }
    val clavier = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    val clavierPour = ca.jasette.android.Gestes.clavierPour
    LaunchedEffect(clavierPour, actif) {
        if (clavierPour == conv && actif) {
            kotlinx.coroutines.delay(150)
            runCatching { focusSaisie.requestFocus() }
            clavier?.show()
            ca.jasette.android.Gestes.clavierPour = null
        }
    }
    Column(
        Modifier.fillMaxWidth()
            .let {
                // Hidden under the actions: still laid out (it gives them their height), not drawn.
                if (cache) it.alpha(0f) else it
            }
            .navigationBarsPadding().imePadding(),
    ) {
        erreurEnvoi?.let {
            Text(it, color = P.danger, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 14.dp, vertical = 4.dp))
        }
        reponse?.let { BarreReponse(it, nomConv, annulerReponse) }
        if (pieces.isNotEmpty()) {
            LazyRow(
                Modifier.fillMaxWidth().padding(top = 8.dp),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 10.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(pieces.toList(), key = { it.toString() }) { u ->
                    VignetteAEnvoyer(u) { pieces.remove(u) }
                }
            }
        }
        // Material IconButtons inflate to 48 dp (minimum touch target):
        // here, the +, the chip and the right button are all HAUT_SAISIE
        // (44 dp, already a good target), aligned on the same line.
        androidx.compose.runtime.CompositionLocalProvider(
            androidx.compose.material3.LocalMinimumInteractiveComponentSize provides androidx.compose.ui.unit.Dp.Unspecified,
        ) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 8.dp),
            verticalAlignment = Alignment.Bottom,
        ) {
            if (debutVocal != 0L) {
                // Recording: the + gives way to « throw away ».
                IconButton(
                    onClick = {
                        debutVocal = 0L
                        Enregistrement.annuler()
                    },
                    modifier = Modifier.size(HAUT_SAISIE).boutonTheme(HAUT_SAISIE / 2),
                ) {
                    Icon(Icons.Filled.Delete, t("Annuler le message vocal"), tint = P.danger)
                }
            } else Box {
                // As on desktop: the + in a filled circle.
                IconButton(
                    onClick = {
                        if (Depot.estSms(conv) && !Depot.roleSms) {
                            erreurEnvoi = t("Envoi du MMS impossible. Vérifie la carte SIM et l’appli SMS par défaut.")
                        } else choix = true
                    },
                    enabled = actif,
                    modifier = Modifier.size(HAUT_SAISIE).boutonTheme(HAUT_SAISIE / 2),
                ) {
                    Icon(Icons.Filled.Add, t("Joindre"), tint = if (actif) P.texteFort else P.textePale)
                }
                DropdownMenu(
                    expanded = choix, onDismissRequest = { choix = false }, containerColor = P.menu,
                    shape = forme(16.dp), border = bordMenu,
                ) {
                    DropdownMenuItem(
                        text = { Text(t("Photos et vidéos")) },
                        leadingIcon = { Icon(Icones.images, null) },
                        onClick = {
                            choix = false
                            // Snapchat and TikTok (experimental): photos only.
                            galerie.launch(PickVisualMediaRequest(
                                if (Service.de(conv).photosSeulement) ActivityResultContracts.PickVisualMedia.ImageOnly
                                else ActivityResultContracts.PickVisualMedia.ImageAndVideo,
                            ))
                        },
                    )
                    DropdownMenuItem(
                        text = { Text(t("Appareil photo")) },
                        leadingIcon = { Icon(Icones.photo, null) },
                        onClick = {
                            choix = false
                            Envoi.uriCapture(ctx, "jpg").let {
                                capture = it
                                photo.launch(it)
                            }
                        },
                    )
                    if (!Service.de(conv).photosSeulement) DropdownMenuItem(
                        text = { Text(t("Vidéo")) },
                        leadingIcon = { Icon(Icones.video, null) },
                        onClick = {
                            choix = false
                            Envoi.uriCapture(ctx, "mp4").let {
                                capture = it
                                video.launch(it)
                            }
                        },
                    )
                    if (!Depot.estSms(conv)) DropdownMenuItem(
                        text = { Text(t("Fichier")) },
                        leadingIcon = { Icon(Icones.fichier, null) },
                        onClick = {
                            choix = false
                            fichiers.launch(if (Service.de(conv).photosSeulement) arrayOf("image/jpeg", "image/png") else arrayOf("*/*"))
                        },
                    )
                }
            }
            Spacer(Modifier.width(8.dp))
            // As on desktop: a chip with the service logo and
            // « Message à <nom> sur <service> ».
            val service = ca.jasette.android.Service.de(conv)
            val nomConv = Depot.conv(conv)?.let { nomAffiche(it) }?.ifEmpty { null } ?: t("ce contact")
            // Minimum height: exactly that of the + (and the right button), text
            // centered; on several lines, the chip grows as before.
            Row(
                Modifier.weight(1f).champRond()
                    .padding(start = 12.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (debutVocal != 0L) {
                    Box(Modifier.size(10.dp).clip(formeRonde).background(P.danger))
                    Spacer(Modifier.width(10.dp))
                    Text(
                        "${t("Enregistrement…")} ${dureeVocale(secondesVocal.toFloat())}",
                        color = P.texteFort, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
                    )
                } else {
                LogoConv(conv, service, 20.dp)
                Spacer(Modifier.width(10.dp))
                Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                    if (texte.isEmpty()) {
                        Text(
                            if (actif) t("Message à %s sur %s").format(nomConv, nomServiceConv(conv, service)) else t("Envoi impossible pour l'instant"),
                            color = P.textePale, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        )
                    }
                    // Text set from outside (a draft, cleared after sending): the cursor at its end.
                    if (champ.text != texte) champ = TextFieldValue(texte, TextRange(texte.length))
                    BasicTextField(
                        champ, { champ = it; texte = it.text },
                        // A capital letter at the start of sentences, like other messaging apps.
                        keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(capitalization = androidx.compose.ui.text.input.KeyboardCapitalization.Sentences),
                        enabled = actif,
                        textStyle = TextStyle(color = P.texteFort, fontSize = 16.sp, fontFamily = P.police),
                        cursorBrush = SolidColor(P.accent),
                        maxLines = 6,
                        modifier = Modifier.fillMaxWidth().focusRequester(focusSaisie),
                    )
                }
                }
            }
            val peut = actif && (texte.isNotBlank() || pieces.isNotEmpty())
            // The microphone: there while the field is empty, replaced by « Envoyer » as
            // soon as there is something to send, back when the text is erased. Not for
            // Snapchat (photos only) nor phone SMS (no MMS yet).
            val vocalPermis = actif && !service.photosSeulement && !ca.jasette.android.Depot.estSms(conv)
            if (debutVocal != 0L) {
                Spacer(Modifier.width(8.dp))
                IconButton(
                    onClick = {
                        debutVocal = 0L
                        val f = Enregistrement.terminer()
                        if (f == null) {
                            erreurEnvoi = t("Message vocal trop court")
                        } else {
                            erreurEnvoi = null
                            val u = androidx.core.content.FileProvider.getUriForFile(ctx, ctx.packageName + ".fichiers", f)
                            val r = reponse?.id
                            annulerReponse()
                            Envoi.envoyer(ctx, conv, listOf(u), "", reponseA = r) { erreurEnvoi = it }
                        }
                    },
                    modifier = Modifier.size(HAUT_SAISIE).boutonEnvoi(),
                ) {
                    Icon(Icons.AutoMirrored.Filled.Send, t("Envoyer le message vocal"), tint = P.surAccent)
                }
                return@Row
            }
            val micro: @Composable () -> Unit = {
                IconButton(
                    onClick = {
                        if (androidx.core.content.ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.RECORD_AUDIO) ==
                            android.content.pm.PackageManager.PERMISSION_GRANTED
                        ) commencerVocal() else permissionMicro.launch(android.Manifest.permission.RECORD_AUDIO)
                    },
                    modifier = Modifier.size(HAUT_SAISIE).boutonTheme(HAUT_SAISIE / 2),
                ) {
                    Icon(Icones.micro, t("Message vocal"), tint = P.texteFort)
                }
            }
            // The conversation's quick emoji (Mood.kt), if any: its
            // button takes the send button's place while the field is empty.
            val rapide = Marques.emojiRapide(conv)
            val envoi: @Composable () -> Unit = { IconButton(
                onClick = {
                    val l = pieces.toList()
                    val tx = texte.trim()
                    pieces.clear()
                    texte = ""
                    erreurEnvoi = null
                    // « Répondre »: the send carries `reply_to`, then the bar is gone.
                    val r = reponse?.id
                    annulerReponse()
                    if (l.isEmpty()) {
                        Depot.envoyer(conv, tx, reponseA = r)
                    } else {
                        Envoi.envoyer(ctx, conv, l, tx, reponseA = r) { erreurEnvoi = it }
                    }
                },
                enabled = peut,
                modifier = Modifier.size(HAUT_SAISIE)
                    .let { if (peut) it.boutonEnvoi() else it.clip(formeRonde).carte(HAUT_SAISIE / 2) },
            ) {
                Icon(Icons.AutoMirrored.Filled.Send, t("Envoyer"), tint = if (peut) P.surAccent else P.textePale)
            } }
            if (rapide == null) {
                // « Envoyer » when there is something to send, otherwise the microphone.
                if (peut || vocalPermis) Spacer(Modifier.width(8.dp))
                if (peut) envoi() else if (vocalPermis) micro()
            } else {
                // The quick emoji keeps its place; the microphone sits before it while the field is empty.
                if (!peut && vocalPermis) {
                    Spacer(Modifier.width(8.dp))
                    micro()
                }
                Spacer(Modifier.width(8.dp))
                // A short fade when the emoji and send buttons swap.
                androidx.compose.animation.Crossfade(
                    peut, label = "emoji-rapide",
                    animationSpec = if (P.sec) androidx.compose.animation.core.snap() else androidx.compose.animation.core.tween(160),
                ) {
                    if (it) envoi() else BoutonEmojiRapide(rapide, actif) { Depot.envoyer(conv, rapide, emojiRapide = true) }
                }
            }
        }
        }
    }
}

/** The send bar's height: the +, the chip (at least) and the right button. */
private val HAUT_SAISIE = 44.dp

/**
 * « Répondre à Alice » and the quoted text on one line, above the input, its
 * text aligned with the field's (after the +, the chip's padding and the logo); ✕ cancels.
 */
@Composable
private fun BarreReponse(m: Msg, nomConv: String, annuler: () -> Unit) {
    val nom = when {
        m.fromMe -> t("vous-même")
        m.sender.isNotEmpty() -> m.sender
        else -> nomConv
    }
    var texte = ca.jasette.android.sansCitation(m.text).replace('\n', ' ').trim()
    if (texte.isEmpty()) m.attachments.firstOrNull()?.let { p ->
        texte = if (p.name.isEmpty()) t("Pièce jointe") else "📎 ${p.name}"
    }
    Row(
        Modifier.fillMaxWidth().padding(start = 6.dp + HAUT_SAISIE + 8.dp + 12.dp + 20.dp + 10.dp, end = 6.dp, top = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                t("Répondre à %s").format(nom), color = P.texteFort, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
            if (texte.isNotEmpty()) Text(texte, color = P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        IconButton(onClick = annuler, modifier = Modifier.size(HAUT_SAISIE)) {
            Icon(Icons.Filled.Close, t("Annuler la réponse"), tint = P.textePale, modifier = Modifier.size(20.dp))
        }
    }
}

/**
 * The long-pressed bubble's moves (the input giving way to the actions row
 * shifts the thread): the floating reactions bar re-reads its position.
 */
private object PositionBulle {
    var tic by mutableIntStateOf(0)
    fun bouge() { tic++ }
}

/** One of a message's actions (long press): its round button and label. */
private class ActionMsg(
    val icone: androidx.compose.ui.graphics.vector.ImageVector,
    val libelle: String,
    val danger: Boolean = false,
    val agir: () -> Unit,
)

/**
 * The actions of message [m], in the input's place: « Répondre » (where a real
 * reply exists, [Service.repondable]), « Transférer », « Copier » (text),
 * « Modifier » and « Effacer » (mine, where the service allows it).
 * Each one closes the bar first ([fermer]).
 */
private fun actionsMessage(
    m: Msg,
    fermer: () -> Unit,
    repondre: (Msg) -> Unit,
    transferer: (Msg) -> Unit,
    copier: (String) -> Unit,
    modifier: (Msg) -> Unit,
    retirer: (Msg) -> Unit,
    enregistrer: (Msg) -> Unit,
    // « Se rappeler »: null where the AI isn't on (Continuite.peutRetenir).
    retenir: ((Msg) -> Unit)? = null,
): List<ActionMsg> {
    val sv = Service.de(m.conv)
    // My own messages, confirmed, on a service that takes `edit` / `retirer`.
    val mien = m.fromMe && !m.local
    fun action(icone: androidx.compose.ui.graphics.vector.ImageVector, libelle: String, danger: Boolean = false, f: () -> Unit) =
        ActionMsg(icone, libelle, danger) { fermer(); f() }
    return buildList {
        // Google Messages: no reply to an SMS or MMS (RCS only, like its own app).
        val smsGoogle = Depot.estSms(m.conv) || sv == Service.GOOGLE && (m.kind == "sms" || m.kind == "mms")
        if (sv.repondable && !m.local && !smsGoogle) add(action(Icones.repondre, t("Répondre")) { repondre(m) })
        if (Transfert.possible(m)) add(action(Icones.transferer, t("Transférer")) { transferer(m) })
        if (m.text.isNotEmpty()) add(action(Icones.copier, t("Copier")) { copier(m.text) })
        if (mien && sv.modifieMessages && m.text.isNotEmpty() && m.attachments.isEmpty()) {
            add(action(Icons.Filled.Edit, t("Modifier")) { modifier(m) })
        }
        if (Depot.roleSms && Depot.estSms(m.conv) && !m.local && m.status != "OUTGOING_SENDING" &&
            (m.id.startsWith("sms.") || m.id.startsWith("mms."))) {
            add(action(Icons.Filled.Delete, t("Effacer du téléphone"), danger = true) { retirer(m) })
        } else if (mien && sv.retireMessages) add(action(Icons.Filled.Delete, libelleEffacer(), danger = true) { retirer(m) })
        // An image: « Enregistrer », last (on the right).
        if (ca.jasette.android.Enregistrer.images(m).isNotEmpty()) add(action(Icones.enregistrer, t("Enregistrer")) { enregistrer(m) })
        // « Se rappeler », the very last: the AI makes a point of this message.
        if (retenir != null && m.text.isNotBlank() && !m.local) add(action(iconeEtincelles, t("Se rappeler")) { retenir(m) })
    }
}

/** « Effacer » (unsend): the table's « Effacer » is a field's « Clear » in English. */
private fun libelleEffacer() = if (ca.jasette.android.Langue.anglais) "Unsend" else "Effacer"

/** The message actions, like Messenger's: round buttons, a small label under each. */
@Composable
private fun BarreActions(actions: List<ActionMsg>) {
    // Exactly the input's height (set by the caller), on the window's own background
    // (the input under it is invisible); it takes the touches.
    Row(
        Modifier.fillMaxSize()
            .clickable(interactionSource = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }, indication = null) {}
            .navigationBarsPadding().padding(horizontal = 6.dp, vertical = 2.dp),
        horizontalArrangement = Arrangement.SpaceEvenly,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (a in actions) {
            Column(
                Modifier.weight(1f).clip(forme(12.dp)).clickable(onClick = a.agir).padding(vertical = 2.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Box(Modifier.size(36.dp).boutonTheme(18.dp), contentAlignment = Alignment.Center) {
                    Icon(a.icone, null, tint = if (a.danger) P.danger else P.texteFort, modifier = Modifier.size(20.dp))
                }
                Spacer(Modifier.size(2.dp))
                Text(
                    a.libelle, color = if (a.danger) P.danger else P.texte, fontSize = 11.sp, lineHeight = 13.sp,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/**
 * The round quick-emoji button: a tap sends it alone, like a text
 * message (same path, same check marks). It sinks a little under the finger.
 */
@Composable
private fun BoutonEmojiRapide(emoji: String, actif: Boolean, envoyer: () -> Unit) {
    val source = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }
    val presse by source.collectIsPressedAsState()
    val echelle by animateFloatAsState(if (presse) 0.82f else 1f, label = "emoji-rapide-presse")
    val haptique = LocalHapticFeedback.current
    Box(
        Modifier.size(HAUT_SAISIE).boutonTheme(HAUT_SAISIE / 2)
            .clickable(source, indication = null, enabled = actif, onClickLabel = t("Envoyer")) {
                haptique.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                envoyer()
            },
        contentAlignment = Alignment.Center,
    ) {
        EmojiCentre(
            emoji, 24f,
            Modifier.graphicsLayer {
                scaleX = echelle
                scaleY = echelle
                alpha = if (actif) 1f else 0.45f
            },
        )
    }
}

/**
 * An emoji truly centered in its circle: without the font padding
 * and with a line height equal to the size, trimmed top and bottom
 * (otherwise it sits a little low).
 */
@Composable
internal fun EmojiCentre(emoji: String, taille: Float, modifier: Modifier = Modifier) {
    Text(
        emoji,
        modifier = modifier,
        style = androidx.compose.ui.text.TextStyle(
            fontSize = taille.sp,
            lineHeight = taille.sp,
            platformStyle = androidx.compose.ui.text.PlatformTextStyle(includeFontPadding = false),
            lineHeightStyle = androidx.compose.ui.text.style.LineHeightStyle(
                alignment = androidx.compose.ui.text.style.LineHeightStyle.Alignment.Center,
                trim = androidx.compose.ui.text.style.LineHeightStyle.Trim.Both,
            ),
        ),
    )
}

/** The thumbnail of a chosen attachment, before sending, with its ✕. */
@Composable
private fun VignetteAEnvoyer(u: Uri, retirer: () -> Unit) {
    val ctx = LocalContext.current
    val image by produceState<ImageBitmap?>(null, u) { value = Envoi.vignette(ctx, u) }
    val nom = remember(u) { Envoi.nom(ctx, u) }
    val video = remember(u) { ctx.contentResolver.getType(u)?.startsWith("video/") == true }
    Box(Modifier.size(72.dp)) {
        val cadre = Modifier.fillMaxSize().carte(12.dp)
        val img = image
        if (img != null) {
            androidx.compose.foundation.Image(img, nom, cadre, contentScale = ContentScale.Crop)
        } else {
            Box(cadre.padding(6.dp), contentAlignment = Alignment.Center) {
                Text("📎 $nom", color = P.texte, fontSize = 10.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
            }
        }
        if (video) {
            Icon(
                Icons.Filled.PlayArrow, null, tint = Color.White,
                modifier = Modifier.align(Alignment.Center).size(26.dp).clip(formeRonde).background(Color(0x88000000)),
            )
        }
        Icon(
            Icons.Filled.Close, t("Retirer"), tint = Color.White,
            modifier = Modifier.align(Alignment.TopEnd).padding(3.dp).size(20.dp).clip(formeRonde)
                .background(Color(0xAA000000)).clickable(onClick = retirer).padding(2.dp),
        )
    }
}


/**
 * The text with the passages matching [q] (already "folded") highlighted,
 * stronger in the [courant] message.
 */
private fun surligner(texte: String, q: String, courant: Boolean): AnnotatedString {
    if (q.isEmpty()) return AnnotatedString(texte)
    // The folded text, character by character, with each one's original index.
    val plie = StringBuilder()
    val origine = ArrayList<Int>()
    texte.forEachIndexed { i, ch ->
        for (x in plier(ch.toString())) {
            plie.append(x)
            origine.add(i)
        }
    }
    val jaune = P.trouve
    val style = if (courant || P.ega) SpanStyle(background = jaune, color = Color.Black) else SpanStyle(background = jaune.copy(alpha = 0.35f))
    return buildAnnotatedString {
        append(texte)
        var d = plie.indexOf(q)
        while (d >= 0) {
            val f = d + q.length - 1
            addStyle(style, origine[d], origine[f] + 1)
            d = plie.indexOf(q, d + q.length)
        }
    }
}

/** The text's addresses, underlined and clickable (the search highlight stays). */
private fun avecLiens(texte: AnnotatedString, surAccent: Boolean, surMood: Color? = null, dot: Boolean = false, ouvrir: (String) -> Unit): AnnotatedString {
    val liens = ca.jasette.android.Liens.trouver(texte.text)
    if (liens.isEmpty()) return texte
    val couleur = when {
        surAccent && surMood != null -> surMood
        surAccent -> P.surAccent
        P.ega -> couleur(EGA_CYAN_VIF)
        P.clair -> P.accent
        else -> couleur(0x6b9bff)
    }
    val style = TextLinkStyles(SpanStyle(color = couleur, textDecoration = TextDecoration.Underline))
    return annoterLiens(texte, liens, style, dot, ouvrir)
}

internal fun annoterLiens(texte: AnnotatedString, liens: List<Pair<IntRange, String>>,
    style: TextLinkStyles, dot: Boolean, ouvrir: (String) -> Unit) = buildAnnotatedString {
    var debut = 0
    for ((r, u) in liens) {
        val avant = texte.text.substring(debut, r.first)
        val crochet = avant.lastIndexOf('[')
        val libelle = dot && avant.endsWith("](") && crochet >= 0 && crochet + 3 < avant.length &&
            texte.text.getOrNull(r.last + 1) == ')' &&
            avant.substring(crochet + 1, avant.length - 2).none { it == ']' || it == '\n' }
        val fin = if (libelle) debut + crochet else r.first
        append(texte.subSequence(debut, fin))
        val lien = length
        if (libelle) append(texte.subSequence(fin + 1, r.first - 2))
        else append(texte.subSequence(r.first, r.last + 1))
        addLink(LinkAnnotation.Clickable(u, style) { ouvrir(u) }, lien, length)
        debut = r.last + if (libelle) 2 else 1
    }
    append(texte.subSequence(debut, texte.length))
}

/** Opens an address in the default browser. */
private fun ouvrirLien(ctx: android.content.Context, u: String) {
    try {
        ctx.startActivity(
            android.content.Intent(android.content.Intent.ACTION_VIEW, Uri.parse(u))
                .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    } catch (_: Exception) {
    }
}

/**
 * A link's preview card, under the bubble: the image (16:9), the title in
 * bold (2 lines), the description (2 lines) and the domain. A tap opens
 * the link; a long press keeps the message menu.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CarteApercu(a: ca.jasette.android.LienApercu, image: String?, appuiLong: () -> Unit, doubleToucher: (() -> Unit)?) {
    val contexte = LocalContext.current
    Column(
        Modifier.widthIn(max = 280.dp).fillMaxWidth(0.78f).carte(16.dp)
            .combinedClickable(onClick = { ouvrirLien(contexte, a.url) }, onDoubleClick = doubleToucher, onLongClick = appuiLong),
    ) {
        if (image != null && java.io.File(image).isFile) {
            // Clipped to the card's top corners (otherwise the image overflows the rounded corners).
            ImageFichier(
                image,
                Modifier.fillMaxWidth().aspectRatio(16f / 9f)
                    .clip(formeBulle(16.dp, 16.dp, 0.dp, 0.dp)),
                cote = 720,
            )
        }
        Column(Modifier.padding(horizontal = 12.dp, vertical = 9.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            if (a.title.isNotEmpty()) {
                Text(a.title, color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 14.sp, lineHeight = 18.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            if (a.description.isNotEmpty()) {
                Text(a.description, color = P.texte, fontSize = 12.5.sp, lineHeight = 16.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            val domaine = a.domaine
            val pied = if (a.site.isEmpty() || a.site.equals(domaine, ignoreCase = true)) domaine else "${a.site} · $domaine"
            Text("🔗 $pied", color = P.textePale, fontSize = 11.5.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

/** The search field at the top of the thread: « 2 / 7 » counter, previous and next. */
@Composable
private fun BarreRecherche(
    texte: String,
    changer: (String) -> Unit,
    compteur: String,
    plusAncien: () -> Unit,
    plusRecent: () -> Unit,
    peutAncien: Boolean,
    peutRecent: Boolean,
    fermer: () -> Unit,
) {
    val focus = remember { androidx.compose.ui.focus.FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    Row(
        // No background: it is in the floating, blurred header (opaque in EGA).
        Modifier.fillMaxWidth().padding(start = 12.dp, end = 4.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.weight(1f).champRond()
                .padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Filled.Search, null, tint = P.textePale, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (texte.isEmpty()) Text(t("Rechercher"), color = P.textePale, fontSize = 15.sp, maxLines = 1, softWrap = false, overflow = TextOverflow.Ellipsis)
                BasicTextField(
                    texte, changer, singleLine = true,
                    textStyle = TextStyle(color = P.texteFort, fontSize = 15.sp, fontFamily = P.police),
                    cursorBrush = SolidColor(P.accent),
                    keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(imeAction = androidx.compose.ui.text.input.ImeAction.Search),
                    keyboardActions = androidx.compose.foundation.text.KeyboardActions(onSearch = { plusAncien() }),
                    modifier = Modifier.fillMaxWidth().focusRequester(focus),
                )
            }
            if (compteur.isNotEmpty()) Text(compteur, color = P.textePale, fontSize = 13.sp)
        }
        IconButton(onClick = plusAncien, enabled = peutAncien) {
            Icon(Icons.Filled.KeyboardArrowUp, t("Résultat précédent"), tint = if (peutAncien) P.texteFort else P.choisi)
        }
        IconButton(onClick = plusRecent, enabled = peutRecent) {
            Icon(Icons.Filled.KeyboardArrowDown, t("Résultat suivant"), tint = if (peutRecent) P.texteFort else P.choisi)
        }
        IconButton(onClick = fermer) { Icon(Icons.Filled.Close, t("Fermer"), tint = P.icone) }
    }
}

private const val CORBEILLE_CANAUX = false // PROJETS.md

internal enum class TypeMedia(val titre: String) {
    Visuels("Photos et vidéos"), Vocaux("Vocaux"), Fichiers("Fichiers");

    fun accepte(p: Piece): Boolean = this == when {
        p.estImage || p.estVideo -> Visuels
        p.estAudio -> Vocaux
        else -> Fichiers
    }
}

internal enum class SourcePhotos(val titre: String) {
    Conversations("Conversations"), Canaux("Canaux"), Tous("Tous");

    fun accepte(canal: Boolean) = this == Tous || (this == Canaux) == canal

    fun affiche(canal: Boolean, date: Long, vidage: Long, photo: Boolean = true): Boolean =
        accepte(canal) && (!photo || !canal || vidage == 0L || date > vidage)
}

@Composable
fun Photos(fermer: () -> Unit) {
    var source by remember { mutableStateOf(SourcePhotos.Conversations) }
    var type by remember { mutableStateOf(TypeMedia.Visuels) }
    val scope = rememberCoroutineScope()
    var plein by remember { mutableStateOf<String?>(null) }
    // Depot.boite already excludes private, archived and discarded threads.
    val fils = Depot.boite.filter { source.accepte(it.large) }
    LaunchedEffect(source, fils.isEmpty()) {
        for (canal in listOf(false, true)) {
            fils.asSequence().filter { it.large == canal && it.id !in Depot.messages }
                .take(40).forEach { Depot.prechargerFil(it.id) }
        }
    }
    val vidage = Depot.photosCanauxVideesLe
    // Filter individual attachments: a cleared photo can share its message
    // with a video, voice note or file that must remain available.
    val pieces = fils.asSequence().flatMap { fil ->
        Depot.messages[fil.id].orEmpty().asSequence().flatMap { m ->
            m.attachments.asSequence()
                .filter { p -> p.mediaId.isNotEmpty() && type.accepte(p) && source.affiche(fil.large, m.time, vidage, p.estImage) }
                .map { m to it }
        }
    }.sortedByDescending { it.first.time }.distinctBy { it.second.mediaId }.toList()
    if (type == TypeMedia.Vocaux) {
        val audios = androidx.compose.runtime.rememberUpdatedState(pieces)
        DisposableEffect(Unit) {
            onDispose {
                if (audios.value.any { it.second.mediaId == Vocal.enCours }) Vocal.arreter()
                if (audios.value.any { it.second.mediaId == Vocal.attente }) Vocal.attente = null
            }
        }
    }
    GaleriePieces(pieces, fermer, { plein = it }, source, type, changerType = { type = it }, vider = {
        source = SourcePhotos.Conversations
        scope.launch(start = kotlinx.coroutines.CoroutineStart.UNDISPATCHED) {
            kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable) { Depot.viderPhotosCanaux() }
        }
    }) { source = it }
    plein?.let { chemin -> PhotoPleinEcran(chemin) { plein = null } }
}

/** The current thread keeps its own gallery, including non-image attachments. */
@Composable
private fun Galerie(liste: List<Msg>, fermer: () -> Unit, agrandir: (String) -> Unit) {
    val pieces = liste.asReversed().flatMap { m -> m.attachments.map { m to it } }.distinctBy { it.second.mediaId }
    GaleriePieces(pieces, fermer, agrandir)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun GaleriePieces(
    pieces: List<Pair<Msg, Piece>>, fermer: () -> Unit, agrandir: (String) -> Unit,
    source: SourcePhotos? = null, type: TypeMedia? = null, changerType: (TypeMedia) -> Unit = {},
    vider: () -> Unit = {}, choisir: (SourcePhotos) -> Unit = {},
) {
    val (visuels, autres) = pieces.partition { (_, p) -> p.estImage || (type != null && p.estVideo) }
    Dialog(onDismissRequest = fermer, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Scaffold(
            modifier = Modifier.fondFenetre(),
            containerColor = P.ecran,
            topBar = {
                Column {
                    BarreHaut(
                        navigationIcon = { IconButton(onClick = fermer) { Icon(Icons.Filled.Close, t("Fermer")) } },
                        title = { Text(t("Médias"), fontWeight = FontWeight.Bold) },
                        actions = {
                            if (CORBEILLE_CANAUX && source == SourcePhotos.Canaux && type == TypeMedia.Visuels) {
                                var confirmer by remember { mutableStateOf(false) }
                                IconButton(onClick = { confirmer = true }) {
                                    Icon(Icons.Filled.Delete, t("Vider le cache"), tint = P.iconeBarre)
                                }
                                if (confirmer) androidx.compose.material3.AlertDialog(
                                    onDismissRequest = { confirmer = false },
                                    containerColor = P.menu,
                                    title = { Text(t("Vider le cache photo des canaux sur cet appareil ?"), color = P.texteFort) },
                                    text = { Text(t("Les messages sont conservés. Les photos seront téléchargées à nouveau au besoin."), color = P.texte) },
                                    confirmButton = {
                                        TextButton(onClick = { confirmer = false; vider() }) { Text(t("Vider le cache"), color = P.danger) }
                                    },
                                    dismissButton = { TextButton(onClick = { confirmer = false }) { Text(t("Annuler"), color = P.texte) } },
                                )
                            }
                        },
                        colors = barreCouleurs(),
                    )
                    if (type != null) {
                        androidx.compose.material3.PrimaryTabRow(
                            selectedTabIndex = type.ordinal, containerColor = P.ecran, contentColor = P.accent,
                        ) {
                            for (option in TypeMedia.entries) {
                                androidx.compose.material3.Tab(
                                    selected = type == option, onClick = { changerType(option) },
                                    selectedContentColor = P.accent, unselectedContentColor = P.textePale,
                                ) {
                                    Text(t(option.titre), modifier = Modifier.padding(vertical = 12.dp),
                                        fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                                        textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                                }
                            }
                        }
                    }
                    if (source != null) {
                        LazyRow(
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            items(SourcePhotos.entries.size) { i ->
                                val option = SourcePhotos.entries[i]
                                Puce(source == option, true, { choisir(option) }) { couleur ->
                                    Text(t(option.titre), color = couleur, fontSize = 13.sp)
                                }
                            }
                        }
                    }
                }
            },
        ) { marges ->
            if (pieces.isEmpty()) {
                Text(
                    t("Aucun média dans les messages chargés."), color = P.textePale,
                    modifier = Modifier.padding(marges).padding(24.dp),
                )
            }
            val grille = androidx.compose.runtime.key(source, type) { androidx.compose.foundation.lazy.grid.rememberLazyGridState() }
            LazyVerticalGrid(
                GridCells.Adaptive(110.dp),
                Modifier.fillMaxSize().padding(marges).padding(horizontal = 4.dp),
                state = grille,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(visuels, key = { it.second.mediaId }) { (_, p) ->
                    if (p.estVideo) {
                        VideoGalerie(p)
                        return@items
                    }
                    val chemin = Depot.medias[p.mediaId]
                    // Only on-screen thumbnails (the grid is lazy).
                    if (chemin == null) LaunchedEffect(p.mediaId) { Depot.telecharger(p) }
                    val cadre = Modifier.aspectRatio(1f).carte(6.dp)
                    if (chemin != null) {
                        ImageFichier(chemin, cadre.clickable { agrandir(chemin) }, cote = 384)
                    } else {
                        Box(cadre, contentAlignment = Alignment.Center) {
                            if (Depot.echecs.containsKey(p.mediaId)) {
                                Text("✕", color = P.textePale)
                            } else {
                                CircularProgressIndicator(Modifier.size(20.dp), color = P.textePale, strokeWidth = 2.dp)
                            }
                        }
                    }
                }
                items(autres.size, key = { autres[it].second.mediaId },
                    span = { androidx.compose.foundation.lazy.grid.GridItemSpan(maxLineSpan) }) { i ->
                    val (m, p) = autres[i]
                    Column(Modifier.padding(horizontal = 8.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                        if (type != null) {
                            val nom = Depot.conv(m.conv)?.let { nomAffiche(it) }.orEmpty()
                            Text("$nom · ${jour(m.time)} · ${heure(m.time)}", fontSize = 12.sp, color = P.textePale,
                                maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        if (type == TypeMedia.Vocaux) PieceVocale(m.fromMe, p, null, appuiLong = {}, doubleToucher = null)
                        else PieceAutre(p.name.ifEmpty { p.mime }, p)
                    }
                }
            }
        }
    }
}

/** Use an existing preview. Opening the gallery must not download every full video. */
@Composable
private fun VideoGalerie(p: Piece) {
    val id = p.mediaId
    val vignette = Depot.vignettes[id]
    val chemin = Depot.medias[id]
    val attente = Depot.telechargements.containsKey(id)
    if (vignette == null) LaunchedEffect(id, chemin) { Depot.assurerVignette(p) }
    Box(Modifier.aspectRatio(1f).carte(6.dp).clickable(enabled = !attente) { Depot.ouvrirPiece(p) },
        contentAlignment = Alignment.Center) {
        if (vignette != null) ImageFichier(vignette, Modifier.fillMaxSize(), cote = 384)
        if (attente) CircularProgressIndicator(Modifier.size(28.dp), color = P.accent)
        else if (Depot.echecs.containsKey(id)) Text(t("Indisponible · réessayer"), color = P.texte, fontSize = 12.sp)
        else Icon(Icons.Filled.PlayArrow, p.name.ifEmpty { p.mime }, tint = Color.White,
            modifier = Modifier.size(36.dp).clip(formeRonde).background(Color(0x99000000)).padding(5.dp))
    }
}
