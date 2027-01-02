package ca.jasette.android

import android.content.Context
import android.content.SharedPreferences
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.runtime.snapshots.SnapshotStateMap
import org.json.JSONArray
import org.json.JSONObject

/** A quick emoji is at most 32 bytes (one grapheme, PROTOCOLE.md §5.5). */
const val EMOJI_RAPIDE_MAX = 32

/** A `groupes_auto` value ("codes", "promos", "rdv", "argent", "avis", "aucun"): 16 bytes at most. */
const val GROUPE_AUTO_MAX = 16

/**
 * The steps of the « Cacher les conversations plus anciennes de la boîte de
 * réception » slider (hide older inbox conversations), in days: show all, 7, 15, 30, 60, 90 days, 6 months, 1 year
 * (like the desktop's `CACHER_APRES_JOURS`).
 */
val CACHER_APRES_JOURS = intArrayOf(0, 7, 15, 30, 60, 90, 182, 365)

/** Beyond ten years, might as well show everything (like the server); negative: 0. */
fun bornerJours(j: Int): Int = if (j < 0 || j > 3650) 0 else j

/**
 * True if a conversation is too old for the inbox: its
 * last message ([tempsMs]) is older than [jours] (0: show all). A
 * pinned or unread one always stays visible; so does an unknown time (0).
 */
fun tropAncienne(tempsMs: Long, nonLue: Boolean, epinglee: Boolean, jours: Int, maintenantMs: Long): Boolean =
    jours > 0 && !epinglee && !nonLue && tempsMs > 0 && maintenantMs - tempsMs > jours * 86_400_000L

/**
 * Favorites and pins (`etoiles`/`head` and `epingles` in the desktop
 * settings): lists of conversation ids, in their order, kept in
 * the app's private SharedPreferences.
 *
 * As on desktop, two separate lists: the favorites (the rail's star
 * view) and the "Head" (the avatar grid at the top of the inbox).
 *
 * Two appearance choices are kept here too: two panes on a large screen, and
 * each message's time.
 *
 * And Jasette's archives: conversations archived by Jasette itself,
 * for services that can't archive (Messenger, Instagram, Signal,
 * X; Google and WhatsApp archive for real). A new received message brings
 * them back to the inbox ([desarchiverSiRecu]), except with
 * [garderArchives].
 *
 * In Jasette server client mode, the server is the source: it keeps the
 * four lists and shares them between devices (serveur/PROTOCOLE.md,
 * §5.5, and `SuiviMarques` in src/distant.rs, of which this is the translation).
 * The local copy also keeps the last version received (0: never
 * synced with this server) and "changed here, not yet confirmed".
 * Everything happens on the main thread.
 */
object Marques {
    private const val PREFS = "marques"
    private var prefs: SharedPreferences? = null

    /** Favorites, in the chosen order (reorderable). */
    val favoris: SnapshotStateList<String> = mutableStateListOf()
    /** Pinned at the top of the list, in pinning order. */
    val epingles: SnapshotStateList<String> = mutableStateListOf()
    /** The Head: the grid at the top of the inbox, in order added. */
    val head: SnapshotStateList<String> = mutableStateListOf()
    /** Jasette's archives (prefixed ids), in archiving order. */
    val archives: SnapshotStateList<String> = mutableStateListOf()
    /**
     * The Private list (prefixed ids): hidden everywhere in the normal app, shown
     * only in the Private view ([Prive]). Shared by the server like the
     * other lists (`privees`); the code, however, stays on the device.
     */
    val privees: SnapshotStateList<String> = mutableStateListOf()
    /**
     * Each conversation's "Mood" (prefixed id → mood id, see
     * [ca.jasette.android.ui.MOODS]): bubble colors and thread background.
     * Kept here first; shared by the Jasette server if there is one
     * (`moods` field of the marks, §5.5). Ignored in EGA.
     */
    val moods: SnapshotStateMap<String, String> = mutableStateMapOf()
    /**
     * Each conversation's "quick emoji" (prefixed id → emoji): a round
     * button to the right of the input sends it in one tap. None by default. Shared
     * like the moods (`emojis` field of the marks, §5.5), in EGA too.
     */
    val emojis: SnapshotStateMap<String, String> = mutableStateMapOf()
    /**
     * Automatic grouping corrected by hand (GroupesAuto.kt): prefixed
     * id → "codes", "promos", "rdv", "argent", "avis" or "aucun". Always wins over
     * detection; shared like the quick emojis (`groupes_auto` field, §5.5).
     */
    val groupesAuto: SnapshotStateMap<String, String> = mutableStateMapOf()

    /**
     * Stories opened from Jasette (`stories_ouvertes`, PROTOCOLE.md
     * §5.15): {conversation id: time (ms) of the most recent story
     * opened}. The ring stays hidden until a more recent story.
     */
    val storiesOuvertes: SnapshotStateMap<String, Long> = mutableStateMapOf()
    /**
     * Per-conversation mute (Sourdine.kt, `sourdine` mark, §5.5):
     * id → deadline (ms), 0 = until turned back on. Only silences the
     * conversation's system notifications. A past deadline no longer counts.
     */
    val sourdine: SnapshotStateMap<String, Long> = mutableStateMapOf()
    /**
     * Conversations marked as spam (Spam.kt, `spam` mark, §5.5):
     * id → time (ms) of marking. Out of the inbox, never notified; the
     * Spam folder is in Settings.
     */
    val spam: SnapshotStateMap<String, Long> = mutableStateMapOf()

    /**
     * The trash (Poubelle.kt, `poubelle` mark, §5.5): id → time (ms).
     * Positive: in the trash (Settings > Poubelle); negative: emptied. Hidden
     * until a newer message comes (the person writes again).
     */
    val poubelle: SnapshotStateMap<String, Long> = mutableStateMapOf()
    /**
     * Since when (ms, phone clock) each id has been in [archives], here:
     * only a message received after that time unarchives it (not a reaction
     * nor an update of an old message). Device-specific, never sent.
     */
    private val archivesDepuis = HashMap<String, Long>()

    /**
     * « Garder les conversations archivées hors de la boîte de réception » (keep archived out of the inbox):
     * true, a received message no longer unarchives ([desarchiverSiRecu]). False by
     * default. A mark like the lists (`garder_archives`, §5.5): shared
     * by the Jasette server if there is one, kept here otherwise.
     */
    var garderArchives by mutableStateOf(false)
        private set

    fun choisirGarderArchives(oui: Boolean) {
        if (oui == garderArchives) return
        garderArchives = oui
        changement()
    }

    /**
     * « Cacher les conversations plus anciennes de la boîte de réception », in
     * days (0: show all; steps in [CACHER_APRES_JOURS]). Only the
     * display filters ([tropAncienne]). A mark (`cacher_apres_jours`,
     * §5.5): shared by the Jasette server if there is one, kept here otherwise.
     */
    var cacherApresJours by mutableStateOf(0)
        private set

    fun choisirCacherApresJours(jours: Int) {
        val j = bornerJours(jours)
        if (j == cacherApresJours) return
        cacherApresJours = j
        changement()
    }

    /**
     * « Afficher qui est en ligne » (show who's online): green dot on active contacts and
     * « Actif il y a 12 min » (serveur/PROTOCOLE.md §5.10). True by default.
     * A mark (`presence_en_ligne`, §5.5): shared by the Jasette server
     * if there is one, kept here otherwise. [surPresence] notifies the local bridges.
     */
    var presenceEnLigne by mutableStateOf(true)
        private set

    /** Called at every change of [presenceEnLigne] (here or by the server). Set by [Depot]. */
    var surPresence: ((Boolean) -> Unit)? = null

    fun choisirPresenceEnLigne(oui: Boolean) {
        if (oui == presenceEnLigne) return
        presenceEnLigne = oui
        changement()
        surPresence?.invoke(oui)
    }

    /**
     * The conversation sound set (Sons.kt): "bulle" (default), "bois",
     * "verre" or "aucun". A mark (`sons_conversation`, §5.5): shared
     * by the Jasette server if there is one, kept here otherwise.
     */
    var sonsConversation by mutableStateOf("bulle")
        private set

    fun choisirSons(jeu: String) {
        val j = jeuSons(jeu)
        if (j == sonsConversation) return
        sonsConversation = j
        changement()
    }

    /**
     * « Afficher les notes de mes contacts » (Head bubbles, PROTOCOLE.md §5.12).
     * True by default. A mark (`notes_contacts`); [surNotesContacts]
     * notifies the local Instagram bridge.
     */
    var notesContacts by mutableStateOf(true)
        private set

    /** Called at every change of [notesContacts] (here or by the server). Set by [Depot]. */
    var surNotesContacts: ((Boolean) -> Unit)? = null

    fun choisirNotesContacts(oui: Boolean) {
        if (oui == notesContacts) return
        notesContacts = oui
        changement()
        surNotesContacts?.invoke(oui)
    }

    /**
     * « Afficher les stories Facebook et Instagram » (ring around avatars,
     * PROTOCOLE.md §5.15). False by default. A mark (`stories`); [surStories]
     * notifies the local Instagram and Messenger bridges.
     */
    var stories by mutableStateOf(false)
        private set

    /** Called at every change of [stories] (here or by the server). Set by [Depot]. */
    var surStories: ((Boolean) -> Unit)? = null

    fun choisirStories(oui: Boolean) {
        if (oui == stories) return
        stories = oui
        changement()
        surStories?.invoke(oui)
    }

    /** The story of [id], the most recent at [latest], was just opened: its ring disappears everywhere. */
    fun storyOuverte(id: String, latest: Long) {
        val t = maxOf(latest, 1L)
        if ((storiesOuvertes[id] ?: 0L) >= t) return
        storiesOuvertes[id] = t
        nettoyerStoriesOuvertes(storiesOuvertes.toMap()).let {
            if (it != storiesOuvertes.toMap()) { storiesOuvertes.clear(); storiesOuvertes.putAll(it) }
        }
        changement()
    }

    /**
     * « Partager ce que j'écoute sur Spotify » (share what I listen to): the name of the device that publishes
     * the music (`notes_musique`, §5.5), "" = off. Only one device at a time.
     */
    var notesMusique by mutableStateOf("")
        private set

    fun choisirNotesMusique(appareil: String) {
        val a = bornerOctets(appareil, 128)
        if (a == notesMusique) return
        notesMusique = a
        changement()
    }

    /** What the music note says (`notes_musique_format`): "artiste" (default), "genre" or "titre". */
    var notesMusiqueFormat by mutableStateOf("artiste")
        private set

    fun choisirNotesMusiqueFormat(f: String) {
        val n = formatMusique(f)
        if (n == notesMusiqueFormat) return
        notesMusiqueFormat = n
        changement()
    }

    /** The services where « Quoi de neuf ? » posts (`notes_services`): ["tout"] or a specific list. */
    var notesServices by mutableStateOf(listOf("tout"))
        private set

    fun choisirNotesServices(l: List<String>) {
        val n = servicesNotes(l)
        if (n == notesServices) return
        notesServices = n
        changement()
    }

    /**
     * The service order chosen in Settings → Accounts → « Dans la boîte de
     * réception » (their keys; empty: default order), applied everywhere by
     * `Depot.services` (see [Service.ordonnes]). A mark (`ordre_services`,
     * §5.5) shared by the Jasette server like the favorites order, kept
     * here otherwise (standalone mode, server older than the mark). The order chosen before
     * sharing ("affichage" preferences) is picked up by [charger] and sent
     * once to a server that has none ([recu]).
     */
    var ordreServices by mutableStateOf<List<String>>(emptyList())
        private set

    fun choisirOrdreServices(l: List<String>) {
        val n = nettoyerOrdreServices(l)
        if (n == ordreServices) return
        ordreServices = n
        changement()
    }

    /**
     * The person's card (Personnes.kt): conversations linked by
     * hand (`personnes` mark) and the « Pas la même personne » refusals (`personnes_refus`
     * mark), shared by the Jasette server.
     */
    var personnes by mutableStateOf<List<Personne>>(emptyList())
        private set
    var personnesRefus by mutableStateOf<List<Refus>>(emptyList())
        private set

    /**
     * The name and photo chosen by hand (the card's pencil, `contacts_perso`
     * mark), {id: ContactPerso}; see ContactsPerso.kt.
     */
    var contactsPerso by mutableStateOf<Map<String, ContactPerso>>(emptyMap())
        private set

    /** Called after each receipt of marks (Google Contacts from another device). */
    var surContactsPerso: ((Map<String, ContactPerso>) -> Unit)? = null

    /** A person's name and photo just changed here (and their links, if needed). */
    fun changerContactsPerso(c: Map<String, ContactPerso>, p: List<Personne> = personnes) {
        val nc = ContactsPerso.nettoyer(c)
        val np = Personnes.nettoyer(p)
        if (nc == contactsPerso && np == personnes) return
        contactsPerso = nc
        personnes = np
        changement()
    }

    /** Links or refusals just changed here (person's card). */
    fun changerPersonnes(p: List<Personne>, r: List<Refus>) {
        val np = Personnes.nettoyer(p)
        val nr = Personnes.nettoyerRefus(r)
        if (np == personnes && nr == personnesRefus) return
        personnes = np
        personnesRefus = nr
        changement()
    }

    /** Each bubble shows its time (and its date if not today), like `details_heures`. */
    var heureChaqueMessage by mutableStateOf(true)
        private set

    fun choisirHeureChaqueMessage(oui: Boolean) {
        heureChaqueMessage = oui
        prefs?.edit()?.putBoolean("heure_chaque_message", oui)?.apply()
    }

    /** Two panes (list + thread) on a large screen: « Automatique » (true, the default) or « Désactivé ». */
    var deuxVolets by mutableStateOf(true)
        private set

    fun choisirDeuxVolets(oui: Boolean) {
        deuxVolets = oui
        prefs?.edit()?.putBoolean("deux_volets", oui)?.apply()
    }

    /**
     * The Head grid: number of columns (3 to 6, 4 by default); as many
     * rows as needed for all Heads. Device-specific: never
     * sent to the server (not in [listes]).
     */
    var headGrille by mutableStateOf("4")
        private set

    /** The choices offered in Settings → Appearance. */
    val GRILLES = listOf("3", "4", "5", "6")

    /** The column count of a choice; an old value ("auto", "6x2"…) becomes 3 to 6. */
    fun colonnes(grille: String): Int =
        grille.substringBefore('x').toIntOrNull()?.coerceIn(3, 6) ?: 4

    /** commit(): writes immediately, like the lists (see [garder]). */
    fun choisirHeadGrille(grille: String) {
        headGrille = colonnes(grille).toString()
        prefs?.edit()?.putString("head_grille", headGrille)?.commit()
    }

    /**
     * The Head widget's indicator rims (WidgetHead.kt): "transparent" (cut out,
     * the wallpaper shows through), "blanc" or "noir". Device-specific.
     */
    var widgetBordure by mutableStateOf("transparent")
        private set

    val BORDURES_WIDGET = listOf("transparent", "blanc", "noir")

    fun choisirWidgetBordure(b: String) {
        widgetBordure = b.takeIf { it in BORDURES_WIDGET } ?: "transparent"
        prefs?.edit()?.putString("widget_bordure", widgetBordure)?.commit()
        WidgetHead.redessiner()
    }

    /** Message text size (1 = normal, 0.85 to 1.6). Device-specific. */
    var tailleMessages by mutableStateOf(1f)
        private set

    fun choisirTailleMessages(e: Float) {
        tailleMessages = e.coerceIn(0.85f, 1.6f)
        prefs?.edit()?.putFloat("taille_messages", tailleMessages)?.apply()
    }

    /** My avatar: "google", "messenger", "instagram", "fichier", "initiale" or empty (not chosen yet). */
    var avatarSource by mutableStateOf("")
        private set
    /** The image chosen on the phone (copied into the app's private files). */
    var avatarFichier by mutableStateOf<String?>(null)
        private set

    fun choisirAvatar(source: String, fichier: String? = null) {
        avatarSource = source
        if (fichier != null) avatarFichier = fichier
        prefs?.edit()?.putString("avatar_source", source)?.putString("avatar_fichier", avatarFichier)?.apply()
    }

    /** The last version of the marks received from the server (0: never synced with it). */
    private var version = 0L
    /** Changed here, not yet confirmed by the server. */
    private var aEnvoyer = false
    /** The fingerprint of the server [version] comes from. */
    private var serveurMarques = ""

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        version = p.getLong("version", 0L)
        aEnvoyer = p.getBoolean("a_envoyer", false)
        serveurMarques = p.getString("serveur", "") ?: ""
        avatarSource = p.getString("avatar_source", "") ?: ""
        avatarFichier = p.getString("avatar_fichier", null)
        deuxVolets = p.getBoolean("deux_volets", true)
        heureChaqueMessage = p.getBoolean("heure_chaque_message", true)
        headGrille = colonnes(p.getString("head_grille", "4") ?: "4").toString()
        widgetBordure = p.getString("widget_bordure", "transparent")?.takeIf { it in BORDURES_WIDGET } ?: "transparent"
        tailleMessages = p.getFloat("taille_messages", 1f).coerceIn(0.85f, 1.6f)
        head.clear()
        head.addAll(lire(p, "head"))
        favoris.clear()
        favoris.addAll(lire(p, "favoris"))
        epingles.clear()
        epingles.addAll(lire(p, "epingles"))
        archives.clear()
        archives.addAll(lire(p, "archives"))
        privees.clear()
        privees.addAll(lire(p, "privees"))
        moods.clear()
        moods.putAll(lireMoods(p.getString("moods", "{}") ?: "{}"))
        emojis.clear()
        emojis.putAll(lireObjet("emojis", p.getString("emojis", "{}") ?: "{}", EMOJI_RAPIDE_MAX))
        groupesAuto.clear()
        groupesAuto.putAll(lireObjet("groupes_auto", p.getString("groupes_auto", "{}") ?: "{}", GROUPE_AUTO_MAX))
        garderArchives = p.getBoolean("garder_archives", false)
        cacherApresJours = bornerJours(p.getInt("cacher_apres_jours", 0))
        presenceEnLigne = p.getBoolean("presence_en_ligne", true)
        sonsConversation = jeuSons(p.getString("sons_conversation", "bulle"))
        notesContacts = p.getBoolean("notes_contacts", true)
        stories = p.getBoolean("stories", false)
        storiesOuvertes.clear()
        try {
            storiesOuvertes.putAll(lireStoriesOuvertes(JSONObject(p.getString("stories_ouvertes", "{}") ?: "{}")))
        } catch (_: Exception) {}
        sourdine.clear()
        try {
            sourdine.putAll(lireSourdine(JSONObject(p.getString("sourdine", "{}") ?: "{}")))
        } catch (_: Exception) {}
        spam.clear()
        try {
            spam.putAll(lireSpam(JSONObject(p.getString("spam", "{}") ?: "{}")))
        } catch (_: Exception) {}
        poubelle.clear()
        try {
            poubelle.putAll(lirePoubelle(JSONObject(p.getString("poubelle", "{}") ?: "{}")))
        } catch (_: Exception) {}
        notesMusique = p.getString("notes_musique", "") ?: ""
        notesMusiqueFormat = formatMusique(p.getString("notes_musique_format", "artiste"))
        notesServices = try {
            servicesNotes(JSONArray(p.getString("notes_services", "[\"tout\"]") ?: "[]").chaines())
        } catch (_: Exception) { listOf("tout") }
        ordreServices = if (p.contains("ordre_services")) {
            try {
                nettoyerOrdreServices(JSONArray(p.getString("ordre_services", "[]") ?: "[]").chaines())
            } catch (_: Exception) { emptyList() }
        } else {
            // The order from before sharing (ServicesCaches, "affichage" preferences,
            // comma-separated keys): taken as is, sent to the server
            // if it has none (see [recu]).
            nettoyerOrdreServices(
                ctx.applicationContext.getSharedPreferences("affichage", Context.MODE_PRIVATE)
                    .getString("ordre_services", "").orEmpty().split(','),
            )
        }
        personnes = try {
            Personnes.lire(JSONArray(p.getString("personnes", "[]") ?: "[]"))
        } catch (_: Exception) { emptyList() }
        personnesRefus = try {
            Personnes.lireRefus(JSONArray(p.getString("personnes_refus", "[]") ?: "[]"))
        } catch (_: Exception) { emptyList() }
        contactsPerso = try {
            ContactsPerso.lire(JSONObject(p.getString("contacts_perso", "{}") ?: "{}"))
        } catch (_: Exception) { emptyMap() }
        archivesDepuis.clear()
        try {
            val o = JSONObject(p.getString("archives_depuis", "{}") ?: "{}")
            for (k in o.keys()) archivesDepuis[k] = o.optLong(k)
        } catch (_: Exception) {}
        majDepuis()
    }

    /** An archiving time for each archive (now, if missing), none for the others. */
    private fun majDepuis() {
        val maintenant = System.currentTimeMillis()
        archivesDepuis.keys.retainAll(archives.toSet())
        for (id in archives) if ((archivesDepuis[id] ?: 0L) <= 0L) archivesDepuis[id] = maintenant
    }

    /** A {id: mood} object; empty or non-text values are ignored. */
    private fun lireMoods(brut: String): Map<String, String> = lireObjet("moods", brut, 64)

    private fun lireObjet(cle: String, brut: String, max: Int): Map<String, String> = try {
        objetMoods(JSONObject(brut), max)
    } catch (_: Exception) {
        Log.w("jasette", "marques « $cle » illisibles : mises de côté")
        prefs?.edit()?.putString("${cle}_illisible", brut)?.commit()
        emptyMap()
    }

    /** {id: text}; empty, non-text or longer than [max] bytes: ignored. */
    private fun objetMoods(o: JSONObject?, max: Int = 64): Map<String, String> {
        val r = LinkedHashMap<String, String>()
        if (o == null) return r
        for (k in o.keys()) {
            val v = o.opt(k) as? String ?: continue
            if (k.isNotEmpty() && v.isNotEmpty() && v.toByteArray().size <= max) r[k] = v
        }
        return r
    }

    private fun lire(p: SharedPreferences, cle: String): List<String> {
        val brut = p.getString(cle, "[]") ?: "[]"
        return try {
            JSONArray(brut).chaines().distinct()
        } catch (_: Exception) {
            // Never lost: the damaged text is set aside before any rewrite.
            Log.w("jasette", "marques « $cle » illisibles : mises de côté")
            p.edit().putString("${cle}_illisible", brut).commit()
            emptyList()
        }
    }

    /**
     * commit(), not apply(): writes to disk immediately, so that an
     * app update right after a change does not lose it.
     */
    private fun garder() {
        // The Head widget follows the Head (and the private list, spam, trash).
        WidgetHead.noter()
        prefs?.edit()
            ?.putString("favoris", JSONArray(favoris.toList()).toString())
            ?.putString("epingles", JSONArray(epingles.toList()).toString())
            ?.putString("head", JSONArray(head.toList()).toString())
            ?.putString("archives", JSONArray(archives.toList()).toString())
            ?.putString("privees", JSONArray(privees.toList()).toString())
            ?.putString("moods", JSONObject(moods.toMap()).toString())
            ?.putString("emojis", JSONObject(emojis.toMap()).toString())
            ?.putString("groupes_auto", JSONObject(groupesAuto.toMap()).toString())
            ?.putBoolean("garder_archives", garderArchives)
            ?.putInt("cacher_apres_jours", cacherApresJours)
            ?.putBoolean("presence_en_ligne", presenceEnLigne)
            ?.putString("sons_conversation", sonsConversation)
            ?.putBoolean("notes_contacts", notesContacts)
            ?.putBoolean("stories", stories)
            ?.putString("stories_ouvertes", JSONObject(storiesOuvertes.toMap() as Map<*, *>).toString())
            ?.putString("sourdine", JSONObject(sourdine.toMap() as Map<*, *>).toString())
            ?.putString("spam", JSONObject(spam.toMap() as Map<*, *>).toString())
            ?.putString("poubelle", JSONObject(poubelle.toMap() as Map<*, *>).toString())
            ?.putString("notes_musique", notesMusique)
            ?.putString("notes_musique_format", notesMusiqueFormat)
            ?.putString("notes_services", JSONArray(notesServices).toString())
            ?.putString("ordre_services", JSONArray(ordreServices).toString())
            ?.putString("personnes", Personnes.json(personnes).toString())
            ?.putString("personnes_refus", Personnes.jsonRefus(personnesRefus).toString())
            ?.putString("contacts_perso", ContactsPerso.json(contactsPerso).toString())
            ?.putString("archives_depuis", JSONObject(archivesDepuis.toMap()).toString())
            ?.putLong("version", version)
            ?.putBoolean("a_envoyer", aEnvoyer)
            ?.putString("serveur", serveurMarques)
            ?.commit()
    }

    val personnesAffichees by androidx.compose.runtime.derivedStateOf { Depot.liensSms.personnes(personnes) }
    val refusAffiches by androidx.compose.runtime.derivedStateOf {
        personnesRefus.map { (a, b) -> Personnes.ranger(Depot.filLocal(a), Depot.filLocal(b)) }
    }
    val contactsAffiches by androidx.compose.runtime.derivedStateOf { Depot.liensSms.contacts(contactsPerso) }
    val favorisAffiches by androidx.compose.runtime.derivedStateOf { favoris.map(Depot::filLocal).distinct() }
    val headAffiche by androidx.compose.runtime.derivedStateOf { head.map(Depot::filLocal).distinct() }

    fun estFavori(id: String) = id in favorisAffiches
    fun estEpinglee(id: String) = id in epingles
    fun estDansHead(id: String) = id in headAffiche
    fun estArchivee(id: String) = id in archives
    fun estPrivee(id: String) = id in privees

    /** The mood chosen for [id] (mood id), or null: « Par défaut » (Default). */
    fun mood(id: String): String? = moods[id]

    /** Chooses the mood of [id]; null or empty removes it (« Par défaut »). */
    fun choisirMood(id: String, mood: String?, wallpaper: String? = null) {
        if ((moods[id] ?: "") == (mood ?: "")) return
        val old = ca.jasette.android.ui.CustomMood.parse(moods[id])?.key
        val new = ca.jasette.android.ui.CustomMood.parse(mood)?.key
        if (old != null && old != new) contactsPerso = contactsPerso - old
        if (new != null && wallpaper != null) contactsPerso = ContactsPerso.poser(contactsPerso, new, "", wallpaper, false)
        if (mood.isNullOrEmpty()) moods.remove(id) else moods[id] = mood
        changement()
    }

    /** The quick emoji of [id], or null: none (default). */
    fun emojiRapide(id: String): String? = emojis[id]?.takeIf { it.isNotEmpty() }

    // Reserved key in the existing synced emoji map. Older clients carry it
    // through without changing the composer's quick emoji.
    private fun cleReaction(id: String) = "@double:$id"

    fun reactionPossible(id: String) = Service.de(id).reactions

    fun reactionParDefaut(id: String): String? {
        if (!reactionPossible(id)) return null
        val choix = Service.de(id).emojisReaction
        return emojis[cleReaction(id)]?.takeIf { choix == null || it in choix }
    }

    fun choisirReaction(id: String, emoji: String?) {
        if (!reactionPossible(id)) return
        val choix = Service.de(id).emojisReaction
        if (emoji != null && choix != null && emoji !in choix) return
        choisirEmojiRapide(cleReaction(id), emoji)
    }

    /** Chooses the quick emoji of [id]; null or empty removes it (« Aucun »). */
    fun choisirEmojiRapide(id: String, emoji: String?) {
        val e = emoji?.takeIf { it.isNotEmpty() && it.toByteArray().size <= EMOJI_RAPIDE_MAX }
        if (emojis[id] == e) return
        if (e == null) emojis.remove(id) else emojis[id] = e
        changement()
    }

    /** The manual correction of [id]'s automatic grouping ("codes", "promos", "rdv", "argent", "avis", "aucun"), or null. */
    fun groupeAuto(id: String): String? = groupesAuto[id]

    /** Corrects [id]'s group by hand: « Classer… » or "aucun" (« Ce n'est pas … »). */
    fun corrigerGroupe(id: String, valeur: String) {
        if (lireCorrection(valeur) == null || groupesAuto[id] == valeur) return
        groupesAuto[id] = valeur
        changement()
    }

    /** Is [id] muted right now? (Sourdine.kt) */
    fun enSourdine(id: String, maintenant: Long = System.currentTimeMillis()): Boolean = sourdineActive(sourdine, id, maintenant)

    /**
     * Sets ([echeance] in ms, 0 = until turned back on) or lifts (null) the
     * mute of [ids]; expired ones go along the way. Kept and shared.
     */
    fun poserSourdine(ids: Collection<String>, echeance: Long?) {
        val avant = sourdine.toMap()
        val n = HashMap(nettoyerSourdine(avant))
        for (id in ids) if (echeance == null) n.remove(id) else n[id] = echeance
        val r = nettoyerSourdine(n)
        if (r == avant) return
        sourdine.clear()
        sourdine.putAll(r)
        changement()
    }

    /** Expired mutes go away from here (the server prunes them on its side); true if one went. */
    fun elaguerSourdine(maintenant: Long = System.currentTimeMillis()): Boolean {
        val r = nettoyerSourdine(sourdine.toMap(), maintenant)
        if (r.size == sourdine.size) return false
        sourdine.clear()
        sourdine.putAll(r)
        return true
    }

    /** Is [id] marked as spam? (Spam.kt) */
    fun estSpam(id: String): Boolean = id in spam

    /** The time of [id]'s last message, as known here (0: unknown). */
    fun derniereDe(id: String): Long = Depot.conv(id)?.time ?: 0L

    /**
     * Is [id] hidden by the trash (in it, or emptied, and nothing newer than
     * [plusRecent] or its last message)? (Poubelle.kt)
     */
    fun estEnPoubelle(id: String, plusRecent: Long = 0L): Boolean =
        id in poubelle && cacheeParPoubelle(poubelle, id, maxOf(derniereDe(id), plusRecent))

    /** Out of the inbox and silent: spam or trash. */
    fun estEcartee(id: String): Boolean = id in spam || estEnPoubelle(id)

    /** « Effacer »: into the trash, out of the Head, favorites and pinned. */
    fun effacer(id: String, maintenant: Long = System.currentTimeMillis()) {
        // Never before its last message (a clock behind the service's would let it come right back).
        poubelle[id] = maxOf(maintenant, derniereDe(id), 1L)
        head.remove(id)
        favoris.remove(id)
        epingles.remove(id)
        changement()
    }

    /** « Remettre »: back where it was. */
    fun remettre(id: String) {
        if (poubelle.remove(id) == null) return
        changement()
    }

    /** « Vider »: everything in the trash is listed nowhere any more (it comes back if the person writes again). */
    fun viderLaPoubelle() {
        val videe = viderPoubelle(poubelle.toMap()) { derniereDe(it) }
        if (videe == poubelle.toMap()) return
        poubelle.clear()
        poubelle.putAll(videe)
        changement()
    }

    /**
     * « Marquer comme spam »: the mark (time of marking), an endless
     * mute, and the conversation leaves the Head, favorites and pinned.
     * Kept and shared (any STOP goes through Depot, see Spam.kt).
     */
    fun marquerSpam(id: String, maintenant: Long = System.currentTimeMillis()) {
        spam[id] = maintenant
        sourdine[id] = 0L
        head.remove(id)
        favoris.remove(id)
        epingles.remove(id)
        changement()
    }

    /** « Ce n'est pas du spam »: the mark goes away, and the endless mute set with it. */
    fun pasSpam(id: String) {
        if (spam.remove(id) == null) return
        if (sourdine[id] == 0L) sourdine.remove(id)
        changement()
    }

    /** Makes private (at the end of the list) or not anymore; nothing if already done. */
    fun rendrePrivee(id: String, oui: Boolean) {
        if (oui == (id in privees)) return
        if (oui) privees.add(id) else privees.remove(id)
        changement()
        // Direct share: a private one never appears there.
        Raccourcis.privees()
    }

    /** All private ones become normal again (Private list turned off). */
    fun remettrePrivees() {
        if (privees.isEmpty()) return
        privees.clear()
        changement()
        Raccourcis.privees()
    }

    /** Archives through Jasette (at the end of the list) or unarchives; nothing if already done. */
    fun archiver(id: String, oui: Boolean) {
        if (oui == (id in archives)) return
        if (oui) archives.add(id) else archives.remove(id)
        majDepuis()
        changement()
    }

    /**
     * A message received (not sent by me) in [id], dated [temps] (ms):
     * if it is newer than the archiving, the conversation returns to the
     * inbox. Idempotent. In client mode, the server does the same
     * and its broadcast usually arrives before the message: nothing to do then.
     */
    fun desarchiverSiRecu(id: String, temps: Long) {
        // Kept out of the inbox: it stays in Archives
        // (unread and notified as usual, see Depot.recevoirMessage).
        if (garderArchives) return
        val depuis = archivesDepuis[id] ?: return
        if (id !in archives || temps <= depuis) return
        archives.remove(id)
        majDepuis()
        changement()
    }

    /** Adds to the Head (at the end) or removes from it. */
    fun basculerHead(id: String) {
        if (!head.removeAll { Depot.filLocal(it) == id }) head.add(Depot.identite(id))
        changement()
    }

    /** Adds to favorites (at the end) or removes from them. */
    fun basculerFavori(id: String) {
        if (!favoris.removeAll { Depot.filLocal(it) == id }) favoris.add(Depot.identite(id))
        changement()
    }

    /** Pins (at the end of the pinned) or unpins. */
    fun basculerEpingle(id: String) {
        if (!epingles.remove(id)) epingles.add(id)
        changement()
    }

    /** Moves a favorite up (-1) or down (+1) one step (like `deplacer_favori`). */
    fun deplacerFavori(id: String, sens: Int) {
        val visibles = favorisAffiches
        val rang = visibles.indexOf(id)
        if (rang < 0) return
        val voisin = visibles.getOrNull(rang + sens) ?: return
        val i = favoris.indexOfFirst { Depot.filLocal(it) == id }
        val j = favoris.indexOfFirst { Depot.filLocal(it) == voisin }
        val source = favoris[i]
        favoris[i] = favoris[j]
        favoris[j] = source
        changement()
    }

    /** A deleted conversation is no longer favorite, pinned, or archived. */
    fun oublier(id: String) {
        val a = favoris.remove(id)
        val b = epingles.remove(id)
        val c = head.remove(id)
        val d = archives.remove(id)
        val e = privees.remove(id)
        val f = moods.remove(id) != null
        val reaction = emojis.remove(cleReaction(id)) != null
        val g = emojis.remove(id) != null
        val h = groupesAuto.remove(id) != null
        val i = sourdine.remove(id) != null
        if (d) majDepuis()
        if (a || b || c || d || e || f || g || h || i || reaction) changement()
    }

    // ---- Syncing with the Jasette server (§5.5) ----

    /** The four lists, frozen (head, favorites, pinned, archives). */
    private data class Listes(
        val head: List<String>,
        val favoris: List<String>,
        val epingles: List<String>,
        val archives: List<String>,
        val privees: List<String>,
        val moods: Map<String, String>,
        val emojis: Map<String, String>,
        val garderArchives: Boolean,
        val cacherApresJours: Int,
        val presenceEnLigne: Boolean,
        val sons: String,
        val notesContacts: Boolean = true,
        val notesMusique: String = "",
        val notesMusiqueFormat: String = "artiste",
        val notesServices: List<String> = listOf("tout"),
        val personnes: List<Personne> = emptyList(),
        val personnesRefus: List<Refus> = emptyList(),
        val contactsPerso: Map<String, ContactPerso> = emptyMap(),
        val ordreServices: List<String> = emptyList(),
        val groupesAuto: Map<String, String> = emptyMap(),
        val stories: Boolean = false,
        val storiesOuvertes: Map<String, Long> = emptyMap(),
        val sourdine: Map<String, Long> = emptyMap(),
        val spam: Map<String, Long> = emptyMap(),
        val poubelle: Map<String, Long> = emptyMap(),
    ) {
        // Android thread ids are local to one phone. Do not send those marks
        // to the server or apply another phone's marks to an unrelated thread.
        fun avecSmsDe(local: Listes? = null): Listes {
            fun sms(id: String) = SmsJson.threadDe(id.removePrefix("@double:")) != null
            fun garder(l: List<String>, ici: List<String>?) = l.filterNot(::sms) + ici.orEmpty().filter(::sms)
            fun <T> garder(m: Map<String, T>, ici: Map<String, T>?) =
                m.filterKeys { !sms(it) } + ici.orEmpty().filterKeys(::sms)
            fun concerneSms(r: Refus) = sms(r.first) || sms(r.second)
            val liees = local?.personnes.orEmpty().filter { it.convs.any(::sms) }
            return copy(
                head = garder(head, local?.head), favoris = garder(favoris, local?.favoris),
                epingles = garder(epingles, local?.epingles), archives = garder(archives, local?.archives),
                privees = garder(privees, local?.privees), moods = garder(moods, local?.moods),
                emojis = garder(emojis, local?.emojis), contactsPerso = garder(contactsPerso, local?.contactsPerso),
                sourdine = garder(sourdine, local?.sourdine), spam = garder(spam, local?.spam),
                poubelle = garder(poubelle, local?.poubelle),
                personnes = Personnes.nettoyer(liees + personnes.map { it.copy(convs = it.convs.filterNot(::sms)) }),
                personnesRefus = personnesRefus.filterNot(::concerneSms) + local?.personnesRefus.orEmpty().filter(::concerneSms),
            )
        }

        fun vide() = head.isEmpty() && favoris.isEmpty() && epingles.isEmpty() && archives.isEmpty() && privees.isEmpty() &&
            moods.isEmpty() && emojis.isEmpty() && !garderArchives && cacherApresJours == 0 && presenceEnLigne &&
            sons == "bulle" && notesContacts && notesMusique.isEmpty() && notesMusiqueFormat == "artiste" && notesServices == listOf("tout") &&
            personnes.isEmpty() && personnesRefus.isEmpty() && contactsPerso.isEmpty() && ordreServices.isEmpty() && groupesAuto.isEmpty() &&
            !stories && storiesOuvertes.isEmpty() && sourdine.isEmpty() && spam.isEmpty() && poubelle.isEmpty()

        /** Each list of this, in its order, then the ids of [b] not in it. */
        fun union(b: Listes) = Listes(
            (head + b.head).filter { it.isNotEmpty() }.distinct(),
            (favoris + b.favoris).filter { it.isNotEmpty() }.distinct(),
            (epingles + b.epingles).filter { it.isNotEmpty() }.distinct(),
            (archives + b.archives).filter { it.isNotEmpty() }.distinct(),
            (privees + b.privees).filter { it.isNotEmpty() }.distinct(),
            // Moods: this's win, then the conversations only [b] has.
            b.moods + moods,
            // Same for quick emojis.
            b.emojis + emojis,
            // A yes/no: this one's.
            garderArchives,
            // Same for the duration.
            cacherApresJours,
            presenceEnLigne,
            sons,
            notesContacts,
            notesMusique,
            notesMusiqueFormat,
            notesServices,
            // People by id (ours win), a conversation to only one; the union of refusals.
            Personnes.unir(personnes, b.personnes),
            Personnes.nettoyerRefus(personnesRefus + b.personnesRefus),
            // Like the moods: this's entries win.
            ContactsPerso.nettoyer(b.contactsPerso + contactsPerso),
            // Service order: this one's; empty (never chosen), [b]'s.
            ordreServices.ifEmpty { b.ordreServices },
            // Grouping corrections: like emojis, ours win.
            b.groupesAuto + groupesAuto,
            // A yes/no: this one's.
            stories,
            // Opened stories: the most recent time from each side (like the server).
            unirStoriesOuvertes(storiesOuvertes, b.storiesOuvertes),
            // Mute: like moods, ours win; expired ones drop.
            nettoyerSourdine(b.sourdine + sourdine),
            // Spam: likewise, ours win.
            nettoyerSpam(b.spam + spam),
            // The trash: likewise, ours win.
            nettoyerPoubelle(b.poubelle + poubelle),
        )

        /** This's ids absent from [b], list by list. */
        fun moins(b: Listes) = Listes(
            head - b.head.toSet(), favoris - b.favoris.toSet(), epingles - b.epingles.toSet(),
            archives - b.archives.toSet(), privees - b.privees.toSet(),
            moods.filter { (k, v) -> b.moods[k] != v },
            emojis.filter { (k, v) -> b.emojis[k] != v },
            garderArchives,
            cacherApresJours,
            presenceEnLigne,
            sons,
            notesContacts,
            notesMusique,
            notesMusiqueFormat,
            notesServices,
            personnes.filter { it !in b.personnes },
            personnesRefus.filter { it !in b.personnesRefus },
            contactsPerso.filter { (k, v) -> b.contactsPerso[k] != v },
            ordreServices,
            groupesAuto.filter { (k, v) -> b.groupesAuto[k] != v },
            stories,
            storiesOuvertes.filter { (k, v) -> (b.storiesOuvertes[k] ?: 0L) < v },
            sourdine.filter { (k, v) -> b.sourdine[k] != v },
            spam.filter { (k, v) -> b.spam[k] != v },
            poubelle.filter { (k, v) -> b.poubelle[k] != v },
        )
    }

    private fun listes() =
        Listes(
            head.toList(), favoris.toList(), epingles.toList(), archives.toList(), privees.toList(), moods.toMap(), emojis.toMap(),
            garderArchives, cacherApresJours, presenceEnLigne, sonsConversation,
            notesContacts, notesMusique, notesMusiqueFormat, notesServices,
            personnes, personnesRefus, contactsPerso, ordreServices, groupesAuto.toMap(),
            stories, storiesOuvertes.toMap(), sourdine.toMap(), spam.toMap(), poubelle.toMap(),
        )

    private fun poser(l: Listes) {
        if (head.toList() != l.head) { head.clear(); head.addAll(l.head) }
        if (favoris.toList() != l.favoris) { favoris.clear(); favoris.addAll(l.favoris) }
        if (epingles.toList() != l.epingles) { epingles.clear(); epingles.addAll(l.epingles) }
        if (archives.toList() != l.archives) { archives.clear(); archives.addAll(l.archives); majDepuis() }
        if (privees.toList() != l.privees) {
            privees.clear()
            privees.addAll(l.privees)
            Raccourcis.privees()
        }
        if (moods.toMap() != l.moods) { moods.clear(); moods.putAll(l.moods) }
        if (emojis.toMap() != l.emojis) { emojis.clear(); emojis.putAll(l.emojis) }
        if (groupesAuto.toMap() != l.groupesAuto) { groupesAuto.clear(); groupesAuto.putAll(l.groupesAuto) }
        garderArchives = l.garderArchives
        cacherApresJours = l.cacherApresJours
        if (presenceEnLigne != l.presenceEnLigne) {
            presenceEnLigne = l.presenceEnLigne
            surPresence?.invoke(l.presenceEnLigne)
        }
        sonsConversation = l.sons
        if (notesContacts != l.notesContacts) {
            notesContacts = l.notesContacts
            surNotesContacts?.invoke(l.notesContacts)
        }
        if (stories != l.stories) {
            stories = l.stories
            surStories?.invoke(l.stories)
        }
        if (storiesOuvertes.toMap() != l.storiesOuvertes) { storiesOuvertes.clear(); storiesOuvertes.putAll(l.storiesOuvertes) }
        if (sourdine.toMap() != l.sourdine) { sourdine.clear(); sourdine.putAll(l.sourdine) }
        if (spam.toMap() != l.spam) { spam.clear(); spam.putAll(l.spam) }
        if (poubelle.toMap() != l.poubelle) { poubelle.clear(); poubelle.putAll(l.poubelle) }
        notesMusique = l.notesMusique
        notesMusiqueFormat = l.notesMusiqueFormat
        notesServices = l.notesServices
        personnes = l.personnes
        personnesRefus = l.personnesRefus
        contactsPerso = l.contactsPerso
        ordreServices = l.ordreServices
    }

    /** Sends a frame to the server; false if the connection is down. Set by [Depot] in client mode. */
    private var envoyeur: ((JSONObject) -> Boolean)? = null
    /** The fingerprint of the connected server (client mode), or empty. */
    private var serveurBranche = ""
    /** The server gave its state on this connection (replay received). */
    private var synchro = false
    /** Our frame awaiting a reply: its id and what it carried. */
    private var enVol: Pair<Long, Listes>? = null
    private var prochain = 0L

    /** Client mode (or no more server if [envoi] is null): everything starts over, we wait for the replay. */
    fun brancher(empreinte: String?, envoi: ((JSONObject) -> Boolean)?) {
        serveurBranche = empreinte ?: ""
        envoyeur = envoi
        synchro = false
        enVol = null
    }

    private fun changement() {
        aEnvoyer = true
        garder()
        CacheMarques.synchroniser()
        pousser()
    }

    private fun pousser() {
        val envoi = envoyeur ?: return
        if (!synchro || enVol != null || !aEnvoyer) return
        val l = listes().avecSmsDe()
        prochain++
        enVol = prochain to l
        val corps = JSONObject().put("head", JSONArray(l.head)).put("favoris", JSONArray(l.favoris))
            .put("epingles", JSONArray(l.epingles)).put("archives", JSONArray(l.archives))
            .put("privees", JSONArray(l.privees))
            .put("moods", JSONObject(l.moods))
            .put("emojis", JSONObject(l.emojis))
            .put("garder_archives", l.garderArchives)
            .put("cacher_apres_jours", l.cacherApresJours)
            .put("presence_en_ligne", l.presenceEnLigne)
            .put("sons_conversation", l.sons)
            .put("notes_contacts", l.notesContacts)
            .put("notes_musique", l.notesMusique)
            .put("notes_musique_format", l.notesMusiqueFormat)
            .put("notes_services", JSONArray(l.notesServices))
            .put("personnes", Personnes.json(l.personnes))
            .put("personnes_refus", Personnes.jsonRefus(l.personnesRefus))
            .put("contacts_perso", ContactsPerso.json(l.contactsPerso))
            .put("ordre_services", JSONArray(l.ordreServices))
            .put("groupes_auto", JSONObject(l.groupesAuto))
            .put("stories", l.stories)
            .put("stories_ouvertes", JSONObject(l.storiesOuvertes as Map<*, *>))
            .put("sourdine", JSONObject(l.sourdine as Map<*, *>))
            .put("spam", JSONObject(l.spam as Map<*, *>))
            .put("poubelle", JSONObject(l.poubelle as Map<*, *>))
            .put("version", version).put("id", prochain)
        if (!envoi(JSONObject().put("marques", corps))) {
            // The connection drops: the next replay will decide.
            synchro = false
            enVol = null
        }
    }

    /** A `marques` frame from the server, or null: the connection dropped. On the main thread. */
    fun recu(m: JSONObject?) {
        if (m == null) {
            synchro = false
            enVol = null
            return
        }
        val s = Listes(
            m.optJSONArray("head").chaines().distinct(),
            m.optJSONArray("favoris").chaines().distinct(),
            m.optJSONArray("epingles").chaines().distinct(),
            // A server older than archives doesn't send them: they stay
            // device-specific then (the server is assumed to have ours).
            if (m.has("archives")) m.optJSONArray("archives").chaines().distinct() else archives.toList(),
            // Same for private ones (server older than `privees`).
            if (m.has("privees")) m.optJSONArray("privees").chaines().distinct() else privees.toList(),
            // And for moods (server older than `moods`): ours stay, never emptied.
            if (m.optJSONObject("moods") != null) objetMoods(m.optJSONObject("moods")) else moods.toMap(),
            // And for quick emojis (server older than `emojis`).
            if (m.optJSONObject("emojis") != null) objetMoods(m.optJSONObject("emojis"), EMOJI_RAPIDE_MAX) else emojis.toMap(),
            // And for `garder_archives` (server older than this setting): ours stays.
            if (m.opt("garder_archives") is Boolean) m.optBoolean("garder_archives") else garderArchives,
            // And for `cacher_apres_jours` (server older than this setting): ours stays.
            if (m.opt("cacher_apres_jours") is Number) bornerJours(m.optInt("cacher_apres_jours")) else cacherApresJours,
            // And for `presence_en_ligne` (absent: ours stays; true by default).
            if (m.opt("presence_en_ligne") is Boolean) m.optBoolean("presence_en_ligne") else presenceEnLigne,
            // And for `sons_conversation` (absent: ours stays); a boolean: true "bulle", false "aucun".
            when (val j = m.opt("sons_conversation")) {
                is Boolean -> if (j) "bulle" else "aucun"
                is String -> jeuSons(j)
                else -> sonsConversation
            },
            // The « Quoi de neuf ? » settings (absent: ours stay).
            if (m.opt("notes_contacts") is Boolean) m.optBoolean("notes_contacts") else notesContacts,
            (m.opt("notes_musique") as? String)?.let { bornerOctets(it, 128) } ?: notesMusique,
            (m.opt("notes_musique_format") as? String)?.let { formatMusique(it) } ?: notesMusiqueFormat,
            m.optJSONArray("notes_services")?.let { servicesNotes(it.chaines()) } ?: notesServices,
            // And for people (server older than the person card): ours stay.
            m.optJSONArray("personnes")?.let { Personnes.lire(it) } ?: personnes,
            m.optJSONArray("personnes_refus")?.let { Personnes.lireRefus(it) } ?: personnesRefus,
            // And for personal contacts (server older than the card's pencil): ours stay.
            m.optJSONObject("contacts_perso")?.let { ContactsPerso.lire(it) } ?: contactsPerso,
            // And for the service order (server older than `ordre_services`): ours stays.
            m.optJSONArray("ordre_services")?.let { nettoyerOrdreServices(it.chaines()) } ?: ordreServices,
            // And for automatic grouping (server older than `groupes_auto`): ours stay.
            m.optJSONObject("groupes_auto")?.let { objetMoods(it, GROUPE_AUTO_MAX) } ?: groupesAuto.toMap(),
            // And for stories (server older than §5.15): ours stay.
            if (m.opt("stories") is Boolean) m.optBoolean("stories") else stories,
            m.optJSONObject("stories_ouvertes")?.let { lireStoriesOuvertes(it) } ?: storiesOuvertes.toMap(),
            // And for mute (server older than it): ours stays.
            m.optJSONObject("sourdine")?.let { lireSourdine(it) } ?: nettoyerSourdine(sourdine.toMap()),
            // And for spam (server older than it): ours stays.
            m.optJSONObject("spam")?.let { lireSpam(it) } ?: spam.toMap(),
            // And for the trash (server older than it): ours stays.
            m.optJSONObject("poubelle")?.let { lirePoubelle(it) } ?: poubelle.toMap(),
        ).avecSmsDe(listes())
        val v = m.optLong("version", -1)
        if (v < 0) return
        val id = if (m.has("id")) m.optLong("id", -1) else -1
        val refus = m.optString("refus", "")
        val avant = Triple(listes(), version, aEnvoyer)
        val serveurAvant = serveurMarques
        // A server other than the local marks' one: never synced with it.
        if (serveurBranche.isNotEmpty() && serveurMarques != serveurBranche) {
            serveurMarques = serveurBranche
            version = 0
        }
        synchro = true
        val vol = enVol
        when {
            vol != null && id == vol.first -> {
                enVol = null
                version = v
                val l = if (refus.isNotEmpty()) {
                    // Refused (stale version that would have emptied a list): the server's order, then ours.
                    Log.w("jasette", "marques refusées par le serveur : union avec les siennes")
                    s.union(listes())
                } else {
                    // Accepted: our changes made since, plus what the server added.
                    listes().union(s.moins(vol.second))
                }
                poser(l)
                aEnvoyer = l != s
            }
            // Another device's broadcast crossed our frame: its reply will decide.
            vol != null -> return
            // The server has nothing yet: it takes our marks.
            v == 0L -> {
                version = 0
                aEnvoyer = !listes().vide()
            }
            // Nothing changed here: the server is the source. Except the service
            // order chosen here before it was shared, when the server doesn't
            // have one yet: the union (below) keeps it and sends it, once.
            !aEnvoyer && version in 1L..v && !(s.ordreServices.isEmpty() && ordreServices.isNotEmpty()) -> {
                poser(s)
                version = v
            }
            // Changed here during an outage, and nobody else: the local copy goes out.
            aEnvoyer && version == v -> {}
            // First sync with this server, or changed on both sides: union.
            else -> {
                val l = s.union(listes())
                poser(l)
                version = v
                aEnvoyer = l != s
            }
        }
        if (Triple(listes(), version, aEnvoyer) != avant || serveurMarques != serveurAvant) garder()
        if (listes() != avant.first) CacheMarques.synchroniser()
        surContactsPerso?.invoke(contactsPerso)
        pousser()
    }
}

/** A known sound set, otherwise "bulle" (the default). */
fun jeuSons(j: String?): String = when (j) {
    "bulle", "bois", "verre", "aucun" -> j
    else -> "bulle"
}

/**
 * `notes_services` normalized (PROTOCOLE.md §5.5): no duplicates or empty names,
 * 32 names of 32 bytes at most; empty or containing "tout": ["tout"].
 */
fun servicesNotes(l: List<String>): List<String> {
    val n = l.filter { it.isNotEmpty() && it.toByteArray().size <= 32 }.distinct().take(32)
    return if (n.isEmpty() || "tout" in n) listOf("tout") else n
}

/**
 * `ordre_services` normalized as by the server (PROTOCOLE.md §5.5): the
 * keys, no duplicates or empty key, 32 of 32 bytes at most; empty: default order.
 */
fun nettoyerOrdreServices(l: List<String>): List<String> =
    l.map { it.trim() }.filter { it.isNotEmpty() && it.toByteArray().size <= 32 }.distinct().take(32)

/** [s] cut to [max] UTF-8 bytes, without splitting a character. */
fun bornerOctets(s: String, max: Int): String {
    if (s.toByteArray().size <= max) return s
    var i = 0
    var octets = 0
    while (i < s.length) {
        val cp = s.codePointAt(i)
        val n = String(Character.toChars(cp)).toByteArray().size
        if (octets + n > max) break
        octets += n
        i += Character.charCount(cp)
    }
    return s.substring(0, i)
}

/** A known music note format, otherwise "artiste" (the default). */
fun formatMusique(f: String?): String = when (f) {
    "artiste", "genre", "titre" -> f
    else -> "artiste"
}

/** A story lasts 24 h: a `stories_ouvertes` entry older than 48 h is no longer useful (like the server). */
const val STORIES_OUVERTES_DUREE = 48 * 3_600_000L
const val STORIES_OUVERTES_MAX = 2000

/** `stories_ouvertes` normalized as by the server: clean ids, positive times, nothing expired, bounded. */
fun nettoyerStoriesOuvertes(m: Map<String, Long>, maintenant: Long = System.currentTimeMillis()): Map<String, Long> {
    val limite = maintenant - STORIES_OUVERTES_DUREE
    val r = m.filter { (k, v) -> k.isNotEmpty() && k.toByteArray().size <= 512 && v > limite }
    if (r.size <= STORIES_OUVERTES_MAX) return r
    return r.entries.sortedByDescending { it.value }.take(STORIES_OUVERTES_MAX).associate { it.key to it.value }
}

/** The union of two copies: for each id, the most recent time. */
fun unirStoriesOuvertes(a: Map<String, Long>, b: Map<String, Long>, maintenant: Long = System.currentTimeMillis()): Map<String, Long> {
    val r = HashMap(b)
    for ((k, v) in a) if (v > (r[k] ?: 0L)) r[k] = v
    return nettoyerStoriesOuvertes(r, maintenant)
}

/** {id: time} from a JSON object; non-numeric values are ignored. */
fun lireStoriesOuvertes(o: JSONObject): Map<String, Long> {
    val r = HashMap<String, Long>()
    for (k in o.keys()) {
        val v = o.opt(k) as? Number ?: continue
        r[k] = v.toLong()
    }
    return nettoyerStoriesOuvertes(r)
}
