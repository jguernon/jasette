package ca.jasette.android.ui

import ca.jasette.android.Ouverts

import ca.jasette.android.ligneApercu
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.TextButton
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import ca.jasette.android.CibleContact
import ca.jasette.android.ContactsGoogle
import ca.jasette.android.ContactsPerso
import ca.jasette.android.recadrerPhotoPerso
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Candidat
import ca.jasette.android.Contacts
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Groupe
import ca.jasette.android.Langue
import ca.jasette.android.LienFiche
import ca.jasette.android.Marques
import ca.jasette.android.Notes
import ca.jasette.android.Personnes
import ca.jasette.android.Raison
import ca.jasette.android.Service
import ca.jasette.android.choisirPrincipal
import ca.jasette.android.delier
import ca.jasette.android.e164
import ca.jasette.android.lier
import ca.jasette.android.mots
import ca.jasette.android.numeroDe
import ca.jasette.android.plier
import ca.jasette.android.refuser
import ca.jasette.android.regrouper
import ca.jasette.android.t
import ca.jasette.android.texteActivite

/*
 * The person's card (like the desktop's src/personne.rs): tapping the name
 * or avatar in a one-to-one conversation's header opens it. Large avatar,
 * their thought (« Quoi de neuf ? » note), the other services they're on;
 * tapping a line opens that conversation ("switch service").
 * Local matching: Personnes.kt.
 */

/** Known one-to-one conversations (not large spaces); private ones only with a private one. */
private fun candidats(ancre: String): List<Candidat> {
    val prive = Marques.estPrivee(ancre)
    return (Depot.convs + Depot.archives).asSequence()
        .filter { !it.group && !it.large && Marques.estPrivee(it.id) == prive }
        .distinctBy { it.id }
        .map { Candidat(it.id, Depot.nomService(it), numeroDe(it.id, it.number, it.members.firstOrNull(), it.name)) }
        .toList()
}

/** (name, E.164 number) of the phone's contacts. */
private fun contactsTel(): List<Pair<String, String>> =
    Contacts.liste.flatMap { c -> c.numeros.mapNotNull { n -> (n.e164?.let { e164(it) } ?: e164(n.brut))?.let { c.nom to it } } }

fun groupePersonne(ancre: String): Groupe =
    regrouper(ancre, candidats(ancre), Marques.personnesAffichees, Marques.refusAffiches, contactsTel())

/** The card's `contacts_perso` entry (one of its conversations), and its key. */
private fun persoFiche(ids: List<String>) = ids.firstNotNullOfOrNull { ContactsPerso.de(Marques.contactsAffiches, Marques.personnesAffichees, it) }

/** The person's name: the one chosen by hand, otherwise the main conversation's, otherwise the anchor's. */
private fun nomPersonne(g: Groupe): String =
    persoFiche(g.ids)?.second?.nom?.takeIf { it.isNotEmpty() } ?: nomServicePersonne(g)

/** The person's name according to the services (without the hand-chosen name). */
private fun nomServicePersonne(g: Groupe): String {
    val ids = g.ids
    val principal = Marques.personnesAffichees.firstOrNull { it.principal.isNotEmpty() && it.convs.any { c -> c in ids } }
        ?.principal?.takeIf { it in ids }
    return Depot.conv(principal ?: ids.firstOrNull() ?: "")?.let(Depot::nomService)?.takeIf { it.isNotEmpty() } ?: t("Sans nom")
}

/** The conversation with the best photo: a phone contact (large photo), otherwise a service avatar. */
private fun meilleurePhoto(g: Groupe): Conv? {
    val convs = g.ids.mapNotNull { Depot.conv(it) }
    return convs.firstOrNull { Contacts.photoPour(it, grande = true) != null }
        ?: convs.firstOrNull { Depot.avatarDe(it) != null }
        ?: convs.firstOrNull()
}

private fun restant(ms: Long): String {
    val min = (ms.coerceAtLeast(0) + 59_999) / 60_000
    return if (min >= 60) "${min / 60} h" else "${min.coerceAtLeast(1)} min"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FichePersonne(ancre: String, fermer: () -> Unit) {
    val etat = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var lierOuvert by remember { mutableStateOf(false) }
    var edition by remember { mutableStateOf(false) }
    var sourdine by remember { mutableStateOf(false) }
    val g = groupePersonne(ancre)
    val nom = nomPersonne(g)
    fun groupeIds() = groupePersonne(ancre).ids
    fun identites() = groupeIds().map(Depot::identite).distinct()
    ModalBottomSheet(onDismissRequest = fermer, sheetState = etat, containerColor = P.menu) {
        Column(
            Modifier.fillMaxWidth().navigationBarsPadding().verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp).padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            // The thought, in a bubble above the head.
            val note = if (lierOuvert) null else g.ids.firstNotNullOfOrNull { id -> Notes.deContact(id)?.let { id to it } }
            if (note != null) Pensee(Service.de(note.first), note.second.text, note.second.time)
            val photo = meilleurePhoto(g)
            val enLigne = g.ids.any { id -> Depot.conv(id)?.let { Depot.presenceDe(it)?.online } == true }
            val taille: Dp = if (lierOuvert) 72.dp else 140.dp
            if (photo != null) {
                Box(Modifier.size(taille)) {
                    // The ring of the person's story (§5.15); tapping opens it (the pencil keeps its own).
                    Avatar(photo.copy(name = nom), taille, badge = false, story = true, ouvrirStory = !lierOuvert, storyIds = g.ids)
                    if (!lierOuvert) Crayon(taille, Modifier.align(Alignment.BottomEnd)) { edition = true }
                    if (enLigne) {
                        val d = taille * 0.19f
                        val carre = P.ega || P.retro
                        Box(
                            Modifier.align(Alignment.BottomStart).padding(start = if (carre) 0.dp else taille * 0.06f, bottom = if (carre) 0.dp else taille * 0.06f)
                                .size(d).clip(if (carre) androidx.compose.ui.graphics.RectangleShape else androidx.compose.foundation.shape.CircleShape)
                                .background(P.menu).padding(3.dp)
                                .clip(if (carre) androidx.compose.ui.graphics.RectangleShape else androidx.compose.foundation.shape.CircleShape)
                                .background(if (P.ega) Color(0xff55ff55) else if (P.retro) Color(0xff2fb52a) else Color(0xff31c45a)),
                        )
                    }
                }
            }
            Text(nom, color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 24.sp, textAlign = TextAlign.Center, modifier = Modifier.padding(top = 6.dp))
            // Muted (Sourdine.kt): the crossed-out bell and until when.
            val fin = if (lierOuvert) null else ca.jasette.android.echeanceSourdine(Marques.sourdine, g.ids)
            if (fin != null) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icones.sourdine, null, tint = P.textePale, modifier = Modifier.size(15.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(ca.jasette.android.libelleSourdine(fin), color = P.textePale, fontSize = 13.sp)
                }
            }
            // « Voir la story » (§5.15): opens the story outside Jasette; its ring disappears everywhere.
            val story = if (lierOuvert) null else ca.jasette.android.Stories.premiere(g.ids)
            if (story != null) {
                val ctx = androidx.compose.ui.platform.LocalContext.current
                PetitBouton(
                    if (story.service == "instagram") t("Voir la story Instagram") else t("Voir la story Facebook"), true,
                ) { ca.jasette.android.Stories.ouvrir(ctx, story) }
            }
            // The names on the other services, if they differ.
            val vus = mutableListOf(mots(nom))
            for (id in g.ids) {
                val c = Depot.conv(id) ?: continue
                val m = mots(c.name)
                if (c.name.isEmpty() || m in vus) continue
                vus.add(m)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    LogoConv(c.id, c.service, 14.dp)
                    Spacer(Modifier.width(6.dp))
                    Text(
                        if (Langue.anglais) "“${c.name}” on ${Ouverts.nomFil(c.id, c.service.titre)}" else "« ${c.name} » sur ${Ouverts.nomFil(c.id, c.service.titre)}",
                        color = P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(Modifier.height(6.dp))
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (lierOuvert) {
                    ChoixLier(g.ids, retour = { lierOuvert = false }) { x ->
                        val (p, r) = lier(Marques.personnes, Marques.personnesRefus, identites(), Depot.identite(x), Personnes.nouvelId())
                        Marques.changerPersonnes(p, r)
                        lierOuvert = false
                    }
                } else {
                    Titre(t("Même personne sur"))
                    val seule = g.membres.size == 1
                    for ((id, lien) in g.membres) {
                        val c = Depot.conv(id) ?: continue
                        val detail = when (lien) {
                            LienFiche.ANCRE -> null
                            LienFiche.MAIN -> t("Lié à la main")
                            LienFiche.NUMERO -> t("Même numéro")
                        }
                        LigneConv(c, active = id == ancre, detail = detail, toucher = {
                            fermer()
                            if (id != ancre) Depot.aOuvrir = id
                        }, story = true) {
                            // Any line that isn't already the main one: even with the same
                            // name, the photo may differ.
                            val estPrincipale = Marques.personnesAffichees.any { it.principal == id && id in it.convs }
                            if (!seule && !estPrincipale) {
                                PetitBouton(t("Utiliser ce nom et cette photo"), false) {
                                    Marques.changerPersonnes(choisirPrincipal(Marques.personnes, identites(), Depot.identite(id), Personnes.nouvelId()), Marques.personnesRefus)
                                }
                            }
                            if (lien != LienFiche.ANCRE) {
                                PetitBouton(t("Délier"), false) {
                                    val (p, r) = delier(Marques.personnes, Marques.personnesRefus, identites(), Depot.identite(id))
                                    Marques.changerPersonnes(p, r)
                                }
                            }
                        }
                    }
                    if (seule) {
                        Text(t("Aucune autre conversation trouvée pour cette personne."), color = P.textePale, fontSize = 13.sp, modifier = Modifier.padding(horizontal = 8.dp))
                    }
                    if (g.suggestions.isNotEmpty()) {
                        Spacer(Modifier.height(8.dp))
                        Titre(t("Est-ce la même personne ?"))
                        for ((id, raison) in g.suggestions) {
                            val c = Depot.conv(id) ?: continue
                            val pourquoi = when (raison) {
                                Raison.CONTACT -> t("Nom d'un contact du téléphone qui a ce numéro")
                                Raison.NOM -> t("Nom très proche")
                            }
                            Box(Modifier.fillMaxWidth().border(1.dp, P.traitFin, forme(14.dp))) {
                                LigneConv(c, active = false, detail = pourquoi, toucher = null) {
                                    PetitBouton(t("Oui"), true) {
                                        val (p, r) = lier(Marques.personnes, Marques.personnesRefus, identites(), Depot.identite(id), Personnes.nouvelId())
                                        Marques.changerPersonnes(p, r)
                                    }
                                    PetitBouton(t("Pas la même personne"), false) {
                                        Marques.changerPersonnes(Marques.personnes, refuser(Marques.personnesRefus, identites(), Depot.identite(id)))
                                    }
                                }
                            }
                        }
                    }
                    Spacer(Modifier.height(6.dp))
                    Row(
                        Modifier.fillMaxWidth().clip(forme(14.dp)).clickable { lierOuvert = true }.padding(horizontal = 10.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Icons.Filled.Add, null, tint = P.accent, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(10.dp))
                        Text(t("Lier une autre conversation…"), color = P.accent, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                    }
                    // The person's mute: all their linked conversations (Sourdine.kt).
                    val enSourdine = g.ids.any { Marques.enSourdine(it) }
                    Row(
                        Modifier.fillMaxWidth().clip(forme(14.dp))
                            .clickable { basculerSourdine(groupeIds()) { sourdine = true } }
                            .padding(horizontal = 10.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(if (enSourdine) Icons.Filled.Notifications else Icones.sourdine, null, tint = P.accent, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(10.dp))
                        Text(texteSourdine(g.ids), color = P.accent, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                    }
                }
            }
        }
    }
    if (edition) EditionPersonne(ancre) { edition = false }
    if (sourdine) FenetreSourdine(groupeIds(), nom) { sourdine = false }
}

/** The pencil: a small round badge (square in EGA and retro) at the bottom of the large avatar. */
@Composable
private fun Crayon(taille: Dp, modifier: Modifier, toucher: () -> Unit) {
    val d = taille * 0.25f
    Box(
        modifier.size(d).clip(formeRonde).background(P.menu).padding(3.dp).clip(formeRonde).background(P.accentPlein)
            .clickable(onClick = toucher),
        contentAlignment = Alignment.Center,
    ) {
        Icon(Icons.Filled.Edit, t("Changer le nom et la photo"), tint = P.surAccent, modifier = Modifier.size(d * 0.5f))
    }
}

/**
 * The pencil window: the preview, « Changer la photo » (the system photo
 * picker), the Name field and, for a person with a number, the
 * « Enregistrer aussi dans les Contacts Google » box (checked if the permission is
 * already granted). Save: the `contacts_perso` mark (photo uploaded to the
 * server in client mode), then, after confirmation, the phone's address book.
 */
@Composable
private fun EditionPersonne(ancre: String, fermer: () -> Unit) {
    val ctx = LocalContext.current
    val portee = rememberCoroutineScope()
    val g = groupePersonne(ancre)
    val ids = g.ids.map(Depot::identite).distinct()
    val existante = persoFiche(g.ids)
    var nom by remember { mutableStateOf(existante?.second?.nom ?: "") }
    var photo by remember { mutableStateOf<String?>(null) }
    var occupe by remember { mutableStateOf(false) }
    val numeros = remember(g.ids) { ContactsGoogle.numeros(g.ids) { Depot.conv(it) } }
    var google by remember { mutableStateOf(numeros.isNotEmpty() && ContactsGoogle.permis(ctx)) }
    var explication by remember { mutableStateOf(false) }
    var confirmer by remember { mutableStateOf<CibleContact?>(null) }
    val nomService = nomServicePersonne(g)
    fun dire(texte: String) = Toast.makeText(ctx, texte, Toast.LENGTH_LONG).show()

    val choisirPhoto = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) portee.launch {
            val f = withContext(Dispatchers.IO) { runCatching { recadrerPhotoPerso(ctx, uri) }.getOrNull() }
            if (f != null) photo = f.path else dire(t("Image illisible"))
        }
    }

    /** The mark, then (if [cible]) the phone's address book. */
    fun enregistrer(cible: CibleContact?) {
        occupe = true
        ca.jasette.android.RegroupementAuto.garderGroupes(g.ids)
        val personnes = ContactsPerso.relierFiche(Marques.personnes, ids, Personnes.nouvelId())
        val cle = ContactsPerso.cle(Marques.contactsPerso, personnes, ids)
        val n = nom.trim()
        val choisie = photo
        portee.launch {
            var finale: String? = null
            if (choisie != null) {
                finale = if (Depot.avecServeur) {
                    withContext(Dispatchers.IO) { runCatching { Depot.televerserPhotoPerso(java.io.File(choisie)) }.getOrNull() }
                        .also { if (it == null) dire(t("La photo n'a pas pu être envoyée au serveur Jasette")) }
                } else choisie
            }
            val m = ContactsPerso.poser(Marques.contactsPerso, cle, n, finale, cible != null)
            Marques.changerContactsPerso(m, personnes)
            if (cible != null) {
                val e = m[cle]
                val fichier = choisie ?: e?.photo?.let { ContactsPerso.photoLocale(it) }
                val ok = withContext(Dispatchers.IO) { ContactsGoogle.ecrire(ctx, cible, n, nomService, fichier) }
                if (ok) {
                    if (e != null) ContactsGoogle.noterAppliquee(ctx, cle, e)
                    dire(t("Enregistré dans Jasette et dans les Contacts Google."))
                } else {
                    dire(t("Les Contacts Google n'ont pas pu être changés : enregistré dans Jasette seulement."))
                }
            }
            occupe = false
            fermer()
        }
    }

    /** The permission is there: the target contact, then the confirmation. */
    fun preparerGoogle() {
        occupe = true
        portee.launch {
            val c = withContext(Dispatchers.IO) { ContactsGoogle.cibleDe(ctx, ids, nom.trim().ifEmpty { nomService }) }
            occupe = false
            when {
                c is CibleContact.SansNumero -> {
                    dire(t("Cette personne n'a pas de numéro de téléphone : enregistré dans Jasette seulement."))
                    enregistrer(null)
                }
                c is CibleContact.Nouveau && c.compte == null -> {
                    dire(t("Aucun compte Google sur ce téléphone : enregistré dans Jasette seulement."))
                    enregistrer(null)
                }
                else -> confirmer = c
            }
        }
    }

    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r ->
        if (r.values.all { it }) {
            preparerGoogle()
        } else {
            dire(t("Permission refusée : enregistré dans Jasette seulement."))
            enregistrer(null)
        }
    }

    AlertDialog(
        onDismissRequest = { if (!occupe) fermer() },
        containerColor = P.menu,
        shape = forme(24.dp),
        title = { Text(t("Changer le nom et la photo"), color = P.texteFort) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    val apercu = photo
                    if (apercu != null) {
                        ImageFichier(apercu, Modifier.cadreAvatar(84.dp).background(P.surface), cote = 256, pixels = if (P.retro) PIXELS_RETRO else 0)
                    } else {
                        val c = meilleurePhoto(g)
                        if (c != null) Avatar(c.copy(name = nom.trim().ifEmpty { nomService }), 84.dp, badge = false)
                    }
                    Spacer(Modifier.width(16.dp))
                    PetitBouton(t("Changer la photo"), false) {
                        choisirPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    }
                }
                Text(t("Nom"), color = P.textePale, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                Box(Modifier.fillMaxWidth().champRond().padding(horizontal = 12.dp, vertical = 10.dp), contentAlignment = Alignment.CenterStart) {
                    if (nom.isEmpty()) Text(nomService, color = P.textePale, fontSize = 15.sp, maxLines = 1)
                    BasicTextField(
                        nom, { nom = it }, singleLine = true,
                        textStyle = TextStyle(color = P.texteFort, fontSize = 15.sp, fontFamily = P.police),
                        cursorBrush = SolidColor(P.accent), modifier = Modifier.fillMaxWidth(),
                    )
                }
                if (numeros.isNotEmpty()) {
                    Row(Modifier.fillMaxWidth().clip(forme(12.dp)).clickable { google = !google }, verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(
                            google, { google = it },
                            colors = CheckboxDefaults.colors(checkedColor = P.accentPlein, checkmarkColor = P.surAccent, uncheckedColor = P.textePale),
                        )
                        Text(t("Enregistrer aussi dans les Contacts Google"), color = P.texte, fontSize = 14.sp)
                    }
                } else {
                    Text(t("Sans numéro de téléphone, le nom et la photo restent dans Jasette."), color = P.textePale, fontSize = 12.sp)
                }
            }
        },
        confirmButton = {
            TextButton(shape = formeBouton, enabled = !occupe, onClick = {
                when {
                    !google || numeros.isEmpty() -> enregistrer(null)
                    ContactsGoogle.permis(ctx) -> preparerGoogle()
                    else -> explication = true
                }
            }) { Text(t("Enregistrer"), color = P.accent) }
        },
        dismissButton = {
            Row {
                if (existante != null) {
                    TextButton(shape = formeBouton, enabled = !occupe, onClick = {
                        Marques.changerContactsPerso(ContactsPerso.retablir(Marques.contactsPerso, Marques.personnes, ids))
                        fermer()
                    }) { Text(t("Rétablir"), color = P.texte) }
                }
                TextButton(shape = formeBouton, enabled = !occupe, onClick = fermer) { Text(t("Annuler"), color = P.texte) }
            }
        },
    )

    if (explication) {
        AlertDialog(
            onDismissRequest = { explication = false },
            containerColor = P.menu,
            title = { Text(t("Accès aux contacts"), color = P.texteFort) },
            text = {
                Text(
                    t("Pour enregistrer ce nom et cette photo dans vos Contacts Google, Jasette doit pouvoir lire et modifier les contacts du téléphone. Il ne change que ce contact-là, et le carnet se synchronise lui-même avec Google."),
                    color = P.texte,
                )
            },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    explication = false
                    permission.launch(ContactsGoogle.PERMISSIONS)
                }) { Text(t("Continuer"), color = P.accent) }
            },
            dismissButton = {
                TextButton(shape = formeBouton, onClick = {
                    explication = false
                    enregistrer(null)
                }) { Text(t("Jasette seulement"), color = P.texte) }
            },
        )
    }

    val cible = confirmer
    if (cible != null) {
        val n = nom.trim().ifEmpty { nomService }
        val texte = when (cible) {
            is CibleContact.Existant -> t("Mettre à jour le contact « %s » (nom et photo) dans vos Contacts Google ?").replace("%s", cible.nom)
            is CibleContact.Nouveau -> t("Créer le contact « %s » (%n) dans le compte Google %c ?").replace("%s", n).replace("%n", cible.numero)
                .replace("%c", cible.compte ?: "")
            CibleContact.SansNumero -> ""
        }
        AlertDialog(
            onDismissRequest = { confirmer = null },
            containerColor = P.menu,
            title = { Text(t("Contacts Google"), color = P.texteFort) },
            text = { Text(texte, color = P.texte) },
            confirmButton = {
                TextButton(shape = formeBouton, onClick = {
                    confirmer = null
                    enregistrer(cible)
                }) { Text(t("Enregistrer"), color = P.accent) }
            },
            dismissButton = {
                TextButton(shape = formeBouton, onClick = {
                    confirmer = null
                    enregistrer(null)
                }) { Text(t("Jasette seulement"), color = P.texte) }
            },
        )
    }
}

@Composable
private fun Titre(texte: String) {
    Text(texte, color = P.textePale, fontWeight = FontWeight.Bold, fontSize = 12.sp, modifier = Modifier.padding(start = 4.dp, top = 4.dp))
}

/** The thought bubble: the text large, the service and the time left, two small circles toward the head. */
@Composable
private fun Pensee(svc: Service, texte: String, temps: Long) {
    val reste = if (temps > 0) temps + 24 * 3600_000L - System.currentTimeMillis() else 0L
    val legende = if (reste > 0) "${svc.court} · ${restant(reste)}" else svc.court
    val fond = if (P.ega) Color.Black else P.surface
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Column(
            Modifier.widthIn(max = 300.dp).clip(forme(22.dp)).background(fond).border(1.dp, P.traitFin, forme(22.dp))
                .padding(horizontal = 18.dp, vertical = 10.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(texte, color = P.texteFort, fontSize = 19.sp, lineHeight = 25.sp, textAlign = TextAlign.Center)
            Text(legende, color = P.textePale, fontSize = 11.sp)
        }
        Box(Modifier.padding(start = 34.dp, top = 3.dp).size(11.dp).clip(formeRonde).background(fond).border(1.dp, P.traitFin, formeRonde))
        Box(Modifier.padding(start = 56.dp, top = 1.dp).size(6.dp).clip(formeRonde).background(fond).border(1.dp, P.traitFin, formeRonde))
    }
}

@Composable
private fun PetitBouton(texte: String, plein: Boolean, toucher: () -> Unit) {
    Box(
        Modifier.clip(formePilule).let { if (plein) it.background(P.accentPlein) else it.background(P.champ).border(1.dp, P.traitFin, formePilule) }
            .clickable(onClick = toucher).padding(horizontal = 12.dp, vertical = 6.dp),
    ) { Text(texte, color = if (plein) P.surAccent else P.texteFort, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 1) }
}

/**
 * A card conversation: avatar and service badge, name, last
 * message or presence, date, unread; [boutons] under the detail.
 */
@Composable
private fun LigneConv(c: Conv, active: Boolean, detail: String?, toucher: (() -> Unit)?, story: Boolean = false, boutons: @Composable () -> Unit = {}) {
    Row(
        Modifier.fillMaxWidth().clip(forme(14.dp))
            .let { if (active) it.background(P.choisi).border(1.dp, P.accent, forme(14.dp)) else it }
            .let { if (toucher != null) it.clickable(onClick = toucher) else it }
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // The ring of this conversation's story (§5.15): tapping opens it; the rest of the line keeps its gesture.
        Avatar(c, 44.dp, presence = true, fondPoint = if (active) P.choisi else P.menu, propre = true, story = story, ouvrirStory = story)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    Depot.nomService(c).ifEmpty { t("Sans nom") }, color = P.texteFort, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    fontWeight = if (c.unread) FontWeight.Bold else FontWeight.SemiBold, modifier = Modifier.weight(1f, fill = false),
                )
                Spacer(Modifier.width(6.dp))
                Text(Ouverts.nomFil(c.id, c.service.court), color = P.textePale, fontSize = 12.sp, maxLines = 1)
                if (active) {
                    Spacer(Modifier.width(6.dp))
                    Text(
                        t("Ici"), color = P.accent, fontSize = 11.sp, fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.clip(formePilule).background(P.accent.copy(alpha = 0.15f)).padding(horizontal = 6.dp),
                    )
                }
            }
            val activite = Depot.presenceDe(c)?.let { texteActivite(it, System.currentTimeMillis()) }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    activite ?: (if (c.preview.isBlank()) c.service.court else c.ligneApercu(vousAvant = false)),
                    color = if (c.unread) P.texteFort else P.textePale, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                IconeSourdine(c.id, 13.dp, modifier = Modifier.padding(end = 4.dp))
                if (c.time > 0) Text(heureListe(c.time), color = P.textePale, fontSize = 12.sp)
            }
            if (detail != null) Text(detail, color = P.textePale, fontSize = 11.sp, maxLines = 1)
            Row(Modifier.horizontalScroll(rememberScrollState()).padding(top = 2.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) { boutons() }
        }
        if (c.unread) {
            Spacer(Modifier.width(8.dp))
            Box(Modifier.size(10.dp).clip(formeRonde).background(P.accent))
        }
    }
}

/** « Lier une autre conversation… »: search, service chips, one-to-one conversations not already on the card. */
@Composable
private fun ChoixLier(groupe: List<String>, retour: () -> Unit, choisir: (String) -> Unit) {
    var texte by remember { mutableStateOf("") }
    var filtre by remember { mutableStateOf<Service?>(null) }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Icon(
            Icons.AutoMirrored.Filled.ArrowBack, t("Retour"), tint = P.texteFort,
            modifier = Modifier.size(36.dp).clip(formeRonde).clickable(onClick = retour).padding(8.dp),
        )
        Text(t("Lier une autre conversation…"), color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 16.sp)
    }
    ChampFiltre(texte, focaliser = false, surSurface = true) { texte = it }
    val cands = (Depot.convs + Depot.archives).filter { !it.group && !it.large && it.id !in groupe && !Marques.estPrivee(it.id) }.distinctBy { it.id }
    val services = ServicesCaches.ordonnes().filter { s -> cands.any { it.service == s } }
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Puce(filtre == null, true, { filtre = null }) { c -> Text(t("Tout"), color = c, fontSize = 14.sp) }
        for (s in services) {
            Puce(filtre == s, true, { filtre = s }) { c ->
                LogoService(s, 18.dp)
                if (filtre == s) Text(s.court, color = c, fontSize = 14.sp, maxLines = 1)
            }
        }
    }
    val q = plier(texte.trim())
    val chiffres = q.filter { it.isDigit() }
    val liste = cands.filter { filtre == null || it.service == filtre }
        .filter { q.isEmpty() || plier(it.name).contains(q) || (chiffres.length >= 3 && (it.number.filter { d -> d.isDigit() }.contains(chiffres) || it.id.contains(chiffres))) }
        .sortedByDescending { it.time }.take(40)
    if (liste.isEmpty()) Text(t("Aucune conversation"), color = P.textePale, fontSize = 13.sp, modifier = Modifier.padding(8.dp))
    for (c in liste) LigneConv(c, active = false, detail = null, toucher = { choisir(c.id) })
}
