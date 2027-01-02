package ca.jasette.android

import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

/**
 * Jasette's state, shared by the service and the UI: the two bridges,
 * the conversations of both accounts merged, the messages, the avatars.
 *
 * All state lives in Compose "snapshots" and is only changed on the
 * main thread: bridge news is posted back to it through [principal].
 * It is the equivalent of `nouvelle()` / `nouvelle_meta()` in src/main.rs.
 */
object Depot {
    private val principal = Handler(Looper.getMainLooper())
    private lateinit var appli: Context

    /** One bridge per service: Google, then the Meta bridge started once per Meta service. */
    private val ponts = HashMap<Service, Pont>()
    private var enMarche = false
    /** Is the store running? (reply from a notification, NotifAuto.kt) */
    val demarre get() = enMarche
    /** Changes at every stop: news from an earlier bridge is ignored. */
    private var generation = 0
    /** In client mode: the connection to the Jasette server, shared by the three services. */
    private var connexion: ConnexionServeur? = null

    /** The connection to the Jasette server (client mode), for link previews. */
    fun connexionServeur(): ConnexionServeur? = connexion

    /** The paired Jasette server ("client" mode), or null: « Sur cet appareil » (On this device). */
    var serveur by mutableStateOf<ConfigServeur?>(null)
        private set

    /**
     * The other Jasette servers (ServeursAutres.kt): each serves the services
     * routed to it, in client mode as on this device. Never the marks.
     */
    var autres by mutableStateOf<List<AutreServeur>>(emptyList())
        private set
    /** One connection per other server, by its id. */
    private val connexionsAutres = HashMap<String, ConnexionServeur>()
    /** Each other server's link (its card's badge), by its id. */
    val liensAutres = mutableStateMapOf<String, EtatLien>()
    /** Client mode: the services the main server offered at its last `auth ok` (null: not answered yet). */
    private var offertsPrincipal: List<String>? = null
    /** The other server (its id) each running bridge goes through; absent: the main server or this device. */
    private val sources = HashMap<Service, String>()

    // ---- What the UI displays ----

    /** Online presence of one-to-one conversations (Presence.kt, PROTOCOLE.md §5.10). */
    val presences = mutableStateMapOf<String, Presence>()

    /** Who is typing, per conversation (Presence.kt). */
    val ecrits = mutableStateMapOf<String, Ecrit>()

    /** Is someone typing in this conversation (and does the setting show it)? */
    fun ecritDe(id: String): Ecrit? = if (!Marques.presenceEnLigne) null else ecrits[id]

    /** A `typing` line from a bridge (ids already prefixed). Jasette never sends its own. */
    private fun recevoirEcrit(v: JSONObject) {
        if (!Marques.presenceEnLigne) return
        val conv = v.chaine("conv")
        if (conv.isEmpty()) return
        if (!v.optBoolean("on")) {
            if (ecrits.remove(conv) != null) Sons.ecritParti(conv)
            return
        }
        val e = Ecrit(v.chaine("name"), System.currentTimeMillis())
        if (ecrits.put(conv, e) == null) Sons.ecrit(conv)
        // No news for 6 s: the "…" goes away.
        principal.postDelayed({
            if (ecrits[conv] === e) {
                ecrits.remove(conv)
                Sons.ecritParti(conv)
            }
        }, ECRIT_DUREE_MS)
    }

    /** The presence of a conversation to show (setting on, not a group), or null. */
    fun presenceDe(c: Conv): Presence? = if (!Marques.presenceEnLigne || c.group) null else presences[c.id]

    /** The conversations (inbox) of both accounts, most recent first. */
    val convs = mutableStateListOf<Conv>()
    /**
     * The large spaces (`large`, PROTOCOLE.md §5.13) that need my
     * attention: a mention or a reply to me received since the last
     * read. In memory only; forgotten when the conversation is read.
     */
    val attention = mutableStateMapOf<String, Boolean>()
    /** Archived conversations, kept apart (like the desktop's `archives`), most recent first. */
    val archives = mutableStateListOf<Conv>()
    /** The services asked for their archives, and those that answered. */
    private val archivesDemandees = mutableStateMapOf<Service, Boolean>()
    val archivesRecues = mutableStateMapOf<Service, Boolean>()
    /** The Archives view was opened: a bridge that becomes ready (again) resends its archives. */
    private var archivesVoulues = false
    val messages = mutableStateMapOf<String, List<Msg>>()
    /** Are there older messages to load? */
    val plusAnciens = mutableStateMapOf<String, Boolean>()
    /** conv → photo (local file). Also a parent space's icon ("d:g81", §5.13). */
    val avatars = mutableStateMapOf<String, String>()
    /**
     * Authors' photos in groups and spaces (`sender_avatar`,
     * §5.13): service prefix + `sender_id` → local file.
     */
    val avatarsAuteurs = mutableStateMapOf<String, String>()

    /**
     * The mosaic of a group without its own image (`avatars_groupe`, §5.13):
     * conv → its first members (2 to 4), drawn by [ui.Avatar] as on desktop.
     */
    val mosaiques = mutableStateMapOf<String, List<MembreMosaique>>()

    /**
     * A conversation's photo: its own, otherwise the icon of its parent
     * space (`avatars[prefix + parent]`, §5.13); null: the initials.
     */
    fun avatarDe(c: Conv): String? = avatars[c.id]
        ?: (if (estSms(c.id)) liensSms.googleDe(c.id)?.let { avatars[it] ?: CacheMarques.avatar(it) } else null)
        ?: c.parent.takeIf { it.isNotEmpty() }?.let { avatars[c.service.prefixe + it] }

    /** The photo of [m]'s author (group or space), or null. */
    fun avatarAuteur(m: Msg): String? =
        m.senderId.takeIf { it.isNotEmpty() }?.let { avatarsAuteurs[Service.de(m.conv).prefixe + it] }
    /** media_id → downloaded file. */
    val medias = mutableStateMapOf<String, String>()
    // Local gallery cutoff, never synced to the server or applied inside a thread.
    var photosCanauxVideesLe by mutableStateOf(0L)
        private set
    val echecs = mutableStateMapOf<String, Boolean>()
    /** A video's thumbnail (jpg), sent or received: media_id → file ([assurerVignette]). */
    val vignettes = mutableStateMapOf<String, String>()
    /** Sends not yet confirmed: tmp_id → `send` or `send_media` command (for Retry). */
    private val envois = HashMap<String, String>()
    /** Reactions before an optimistic reaction: message id → (conv, reactions). */
    private val reactionsAvant = HashMap<String, Pair<String, List<Reaction>>>()
    private val demandes = HashSet<String>()
    /** Attachments being downloaded (the UI shows « Téléchargement… »). */
    val telechargements = mutableStateMapOf<String, Boolean>()
    /** Attachments to open as soon as they arrive (a click on a file not there yet). */
    private val ouvrirApres = HashSet<String>()
    /** Conversations whose service already answered `messages` since it became ready (not the cache). */
    private val fraiches = HashSet<String>()
    /** Conversations awaiting a `messages` reply (one request at a time). */
    private val demandesFil = HashSet<String>()

    /** The state of each account. */
    val etats = mutableStateMapOf<Service, Etat>().apply { Service.entries.forEach { put(it, Etat.DEMARRAGE) } }
    /**
     * The services to show, in order: on this device, Google, Messenger
     * and Instagram; in client mode, those the server announces in `auth ok`
     * (the first three until it has answered). A service missing from here
     * appears nowhere (settings, filters, new message). Rendered in the
     * user's order ([ServicesCaches.ordre], the `ordre_services` mark): the bar,
     * search, New, settings and channels show them that way.
     */
    var services: List<Service>
        get() = Service.ordonnes(ca.jasette.android.ui.ServicesCaches.ordre, servicesBruts)
        private set(v) { servicesBruts = if (smsActif && Service.GOOGLE !in v) listOf(Service.GOOGLE) + v else v }
    private var servicesBruts by mutableStateOf(Service.LOCAUX)

    /**
     * « Utiliser les SMS du téléphone » (Use the phone's SMS): in standalone mode, Google Messages is
     * served by [PontSms] (the device's SMS and MMS) instead of the Go bridge.
     * Kept in the "reglages" preferences; no effect in client mode.
     */
    var modeSms by mutableStateOf(false)
        private set

    /** Android owns this choice. It overrides only the Google Messages route. */
    var roleSms by mutableStateOf(false)
        private set
    val smsActif: Boolean get() = roleSms || (modeSms && serveur == null && Routage.serveurDe(Service.GOOGLE, autres) == null)

    /** A phone SMS conversation? (no photo sending, no reactions) */
    fun estSms(id: String) = smsActif && SmsJson.threadDe(id) != null

    // The directory is kept separate from the inbox and has no message data.
    internal val fichesGoogle = mutableStateMapOf<String, Conv>()

    private fun noterGoogle(c: Conv) {
        if (c.id.toLongOrNull() == null) return
        fichesGoogle[c.id] = c.copy(preview = "", unread = false, time = 0, fromMe = false)
    }

    private fun contactGoogle(v: JSONObject) {
        when (v.chaine("ev")) {
            "avatar" -> {
                val id = v.chaine("conv")
                val path = v.chaine("path")
                if (id.toLongOrNull() == null || path.isEmpty()) return
                avatars[id] = path
                CacheMarques.noterAvatar(id)
            }
            "conversations" -> {
                val items = v.optJSONArray("items") ?: return
                val archive = v.chaine("folder") == "archive" || v.optBoolean("archive")
                for (i in 0 until items.length()) {
                    val c = Conv.de(items.getJSONObject(i))
                    noterGoogle(if (archive) c.copy(archived = true) else c)
                }
                CacheMarques.noter(fichesGoogle.values)
            }
            "conversation" -> {
                val c = Conv.de(v.optJSONObject("item") ?: return)
                noterGoogle(c)
                fichesGoogle[c.id]?.let { CacheMarques.noter(listOf(it)) }
            }
        }
        WidgetHead.noter()
        Raccourcis.noter()
    }

    internal val liensSms by androidx.compose.runtime.derivedStateOf {
        val fiches = if (smsActif) CacheMarques.fiches.values
            .filter { it.id.toLongOrNull() != null && it.id !in fichesGoogle }.map { it.conv() } + fichesGoogle.values
            else emptyList()
        LiensSms.calculer(
            smsActif, convs, fiches, if (smsActif && relaisChoisi) RelaisSms.cle(appli) else null,
            CacheMarques.retours, Marques.personnes, Marques.personnesRefus, Marques.contactsPerso.keys,
        ) { Marques.estPrivee(it) || Marques.estEcartee(it) || Marques.estArchivee(it) }
    }

    fun filLocal(id: String) = liensSms.fil(id)
    fun identite(id: String) = liensSms.identite(id)

    fun nomService(c: Conv): String {
        val id = if (estSms(c.id)) liensSms.googleDe(c.id) else null
        val nom = id?.let { fichesGoogle[it]?.name ?: CacheMarques.fiches[it]?.nom }
        return nom?.trim()?.takeIf { it.isNotEmpty() && !estNumero(it) } ?: c.name
    }

    fun filIncompatible(id: String) = Service.de(id) == Service.GOOGLE &&
        (id.startsWith("sms:") || smsActif != (SmsJson.threadDe(id) != null))

    /** The account name: Google email, Messenger or Instagram name. */
    val noms = mutableStateMapOf<Service, String>()
    /** Who is signed in, and on which server (« @moi:matrix.org »), where a service has several. */
    val adresses = mutableStateMapOf<Service, String>()

    /** The account for the settings: « Nom · adresse »; null when unknown. */
    fun compte(s: Service): String? {
        val n = Ouverts.comptes[s]?.size ?: 0
        return if (n > 1) t("%d comptes").format(n) else ligneCompte(noms[s], adresses[s])
    }
    /** My photo in each service (`avatar_moi`). */
    val avatarsMoi = mutableStateMapOf<Service, String>()

    private fun monAvatar(service: Service, chemin: String) {
        if (chemin.isEmpty()) return
        avatarsMoi[service] = chemin
        // As on desktop: as soon as a photo exists, it is used by default.
        if (Marques.avatarSource.isEmpty()) Marques.choisirAvatar(service.cle)
    }
    /** WhatsApp and Signal, during pairing: the QR code text to display (`ev qr`). */
    val qr = mutableStateMapOf<Service, String>()
    /**
     * Telegram: the login step (`ev login_step`: "code",
     * "password"), the password hint, and the configured application
     * (`ev api`: api_id and api_hash from my.telegram.org).
     */
    var etapeTelegram by mutableStateOf<String?>(null)

    /** Discord: the QR code was scanned (the account name); still to confirm on the phone. */
    var qrLuDiscord by mutableStateOf<String?>(null)
    var indiceTelegram by mutableStateOf<String?>(null)
    var apiTelegram by mutableStateOf<Boolean?>(null)
    /** WhatsApp, « Associer avec un numéro de téléphone »: the code to type (`ev pair_code`). */
    val codeAssociation = mutableStateMapOf<Service, String>()
    /** The emoji to tap on the phone during Google pairing. */
    var emoji by mutableStateOf<String?>(null)
    /** Messenger has an encrypted history to restore with the PIN. */
    val compteNip get() = Ouverts.comptes[Service.MESSENGER]?.firstOrNull { it.besoinCle }
    var besoinNip by mutableStateOf(false)
    var erreurNip by mutableStateOf<String?>(null)
    var erreur by mutableStateOf<String?>(null)
    /** The conversation whose messages are awaited. */
    var chargement by mutableStateOf<String?>(null)

    /** Is the UI on screen, and which conversation is open? (notifications) */
    var visible = false
        set(value) {
            val reprise = value && !field
            field = value
            // SMS may have been removed in the default app while we were away.
            if (reprise && smsActif && pret(Service.GOOGLE)) {
                commande(Service.GOOGLE, JSONObject().put("cmd", "conversations").put("count", 50))
                ouverte?.takeIf { estSms(it) }?.let { rechargerFil(it) }
            }
        }
    var ouverte: String? = null
    /** A conversation to open (notification tapped). */
    var aOuvrir by mutableStateOf<String?>(null)

    /** The service shows a notification for a new message. */
    var notifier: ((Msg, Conv?) -> Unit)? = null

    private var envoiSeq = 0

    // ---- The bridges ----

    /** The foreground service updates its notification when the mode changes. */
    var surChangementMode: (() -> Unit)? = null

    /**
     * Starts the bridges (only once): local ones, or, in client mode, the three
     * services of the Jasette server (no local bridge runs then).
     */
    fun demarrer(ctx: Context) {
        if (enMarche) return
        appli = ctx.applicationContext
        photosCanauxVideesLe = appli.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE)
            .getLong(CLE_VIDAGE_PHOTOS, 0L)
        enMarche = true
        Marques.surPresence = { oui -> principal.post { presenceReglee(oui) } }
        Marques.surNotesContacts = { oui -> principal.post { notesContactsReglees(oui) } }
        Marques.surStories = { oui -> principal.post { storiesReglees(oui) } }
        Stories.demarrer()
        // A « Contacts Google » entry coming from desktop: applied here if the permission is already granted.
        Marques.surContactsPerso = { m -> ContactsGoogle.appliquerRecues(appli, m) }
        Sons.init(ctx)
        generation++
        val cfg = ConfigServeur.lire(appli)
        serveur = cfg
        roleSms = RoleSms.actif(appli)
        if (!roleSms && RelaisSms.cle(appli) != null) RelaisSms.activer(appli, false)
        relaisChoisi = roleSms && cfg != null && RelaisSms.cle(appli) != null
        etatRelais = ""
        modeSms = BuildConfig.PONTS && appli.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE).getBoolean(CLE_SMS, false)
        if (roleSms && modeSms) {
            // Losing the role must not silently restore a previous read-only session.
            modeSms = false
            appli.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE).edit().remove(CLE_SMS).apply()
        }
        if (cfg != null) {
            // The marks: the server is the source (Marques.recu, on the main thread).
            val g = generation
            val cx = ConnexionServeur(
                cfg, ConnexionServeur.dossierCache(appli, cfg.adresse),
                surServices = { cles -> principal.post { if (g == generation) servicesOfferts(cles) } },
                surTelephone = { v -> principal.post { if (g == generation) receptionRelais(v) } },
                surLien = { ok, _ -> if (!ok) principal.post {
                    if (g == generation) {
                        (ponts[Service.GOOGLE] as? PontSms)?.couperRelais()
                        etatRelais = ""
                    }
                } },
                surMarques = { m -> principal.post { if (g == generation) Marques.recu(m) } },
                surEcheances = { v -> principal.post { if (g == generation) ca.jasette.android.ui.Continuite.echeancesRecues(v) } },
            )
            connexion = cx
            ca.jasette.android.ui.Continuite.echeancesRecues(null)
            Marques.brancher(cfg.empreinte) { cx.envoyerMarques(it) }
            ContactsPerso.resoudre = { cx.photoLocale(it) }
        } else {
            Marques.brancher(null, null)
            ContactsPerso.resoudre = null
            ca.jasette.android.ui.Continuite.echeancesRecues(null)
        }
        CacheMarques.chargerRetours(appli)
        CacheConvs.initialiser(appli)
        // The provider is authoritative. Never reload a former SMS inbox after a
        // role change, even when Android killed the process on revocation.
        if (CacheConvs.lireListes(Service.GOOGLE)?.let { l ->
                (l.convs + l.archives).any { SmsJson.threadDe(it.id) != null }
            } == true) CacheConvs.effacer(Service.GOOGLE)
        CacheConvs.servicesGardes().forEach { connus[it] = true }
        // The other servers connect each on their own (marks: never theirs).
        offertsPrincipal = null
        autres = AutreServeur.lire(appli)
        liensAutres.clear()
        autres.forEach { brancherAutre(it) }
        services = Routage.servicesVisibles(servicesPrincipaux() ?: servicesAvantReponse(), autres)
        chargerCache()
        // Client mode: Google, Messenger and Instagram right away; WhatsApp, Signal, X…
        // wait for the server to announce them (servicesOfferts), those it offered
        // last time (kept in cache) show up already. On this device: the embedded
        // bridges (WhatsApp, Signal, X… only if compiled into the APK). Plus, in
        // both modes, the services routed to other servers.
        appliquerRoutes()
    }

    /**
     * The bridges embedded in the APK (« Sur cet appareil » mode). The « play »
     * variant embeds none: standalone mode doesn't exist there, nothing runs
     * without a server (the welcome screen leads to Client pairing).
     */
    private fun servicesLocaux(): List<Service> =
        if (!autonomePossible) emptyList()
        else Service.LOCAUX + Service.entries.filter { it.serveurSeulement && embarque(it) }

    /**
     * What the main server (client mode) or this device serves; null: the
     * main server hasn't answered yet.
     */
    private fun servicesPrincipaux(): List<Service>? =
        if (connexion == null) servicesLocaux() else offertsPrincipal?.let { o -> Service.entries.filter { it.cle in o } }

    /**
     * Client mode, before the main server answers: those it offered last time
     * (their kept lists), or the first three on a first connection.
     */
    private fun servicesAvantReponse(): List<Service> =
        CacheConvs.servicesGardes().ifEmpty { Service.LOCAUX }

    /**
     * Starts, stops or moves each service's bridge according to who serves it
     * (Routage.serveurDe): another server, otherwise the main server (or
     * this device). A service that changes source forgets what came from the old one.
     */
    private fun appliquerRoutes() {
        if (!enMarche) return
        val client = connexion != null
        val principaux = servicesPrincipaux()
        val avant = if (principaux == null) servicesAvantReponse() else emptyList()
        for (s in Service.entries) {
            val telephone = s == Service.GOOGLE && smsActif
            val autre = if (telephone) null else Routage.serveurDe(s, autres)?.id
            val voulu = when {
                telephone -> true
                autre != null -> true
                // The main server hasn't answered: those it offered last time, and those already started on it.
                principaux == null -> s in avant || (ponts.containsKey(s) && sources[s] == null)
                // Only what the server announces (an old server that announces nothing: the first three).
                client -> s in principaux.ifEmpty { Service.LOCAUX }
                else -> s in principaux
            }
            val p = ponts[s]
            if (p != null && (!voulu || sources[s] != autre)) {
                ponts.remove(s)
                sources.remove(s)
                p.arreter()
                oublier(s)
                poserEtat(s, Etat.DEMARRAGE)
                noms.remove(s)
                adresses.remove(s)
                avatarsMoi.remove(s)
            }
            if (voulu && !ponts.containsKey(s)) lancer(s)
        }
        val base = principaux?.let { if (client && it.isEmpty()) Service.LOCAUX else it } ?: avant
        services = Routage.servicesVisibles(base, autres)
    }

    /** Connects to another server: its services and link state come back here (never its marks). */
    private fun brancherAutre(a: AutreServeur) {
        val g = generation
        val id = a.id
        var cx: ConnexionServeur? = null
        cx = ConnexionServeur(
            a.config, ConnexionServeur.dossierCache(appli, a.config.adresse),
            surServices = { cles -> principal.post { if (g == generation && connexionsAutres[id] === cx) servicesAutre(id, cles) } },
            surLien = { ok, err -> principal.post { if (g == generation && connexionsAutres[id] === cx) liensAutres[id] = EtatLien(ok, err) } },
        )
        connexionsAutres[id] = cx
        liensAutres[id] = EtatLien(false, null)
    }

    /** Another server just announced its services (`auth ok`). */
    private fun servicesAutre(id: String, cles: List<String>) {
        val a = autres.firstOrNull { it.id == id } ?: return
        var b = a.copy(offerts = cles)
        if (a.nouveau) {
            val principaux = (servicesPrincipaux() ?: Service.LOCAUX).map { it.cle }
            b = b.copy(nouveau = false, routes = Routage.routesInitiales(cles, principaux, autres))
        }
        if (b != a) changerAutres(autres.map { if (it.id == id) b else it })
    }

    /** The other servers changed: kept, then each service goes to its server. */
    private fun changerAutres(l: List<AutreServeur>) {
        autres = l
        AutreServeur.garder(appli, l)
        appliquerRoutes()
    }

    /**
     * Before any connection: the lists kept by [CacheConvs] show
     * right away (read here, they are small), then the kept messages
     * arrive from a separate thread. What a service has already sent is not overwritten.
     */
    private fun chargerCache() {
        for (s in services) {
            if (smsActif && s == Service.GOOGLE) {
                CacheConvs.lireListes(s)?.let { l ->
                    l.convs.forEach(::noterGoogle)
                    for ((k, v) in l.avatars) if (k.toLongOrNull() != null) avatars[k] = v
                }
                continue
            }
            if (convs.any { it.service == s } || archives.any { it.service == s }) continue
            val l = CacheConvs.lireListes(s) ?: continue
            if (s == Service.GOOGLE && (l.convs + l.archives).any { SmsJson.threadDe(it.id) != null }) continue
            for ((k, v) in l.avatars) if (!avatars.containsKey(k)) avatars[k] = v
            for ((k, v) in l.mosaiques) if (!mosaiques.containsKey(k)) mosaiques[k] = v
            if (l.convs.isNotEmpty()) remplacerConvs(convs + l.convs.filter { c -> archives.none { it.id == c.id } })
            if (l.archives.isNotEmpty()) remplacerArchives(archives + l.archives.filter { c -> convs.none { it.id == c.id } })
        }
        val g = generation
        CacheConvs.lireFils(services) { fils ->
            if (g != generation) return@lireFils
            for (f in fils) {
                if (SmsJson.threadDe(f.conv) != null || (smsActif && Service.de(f.conv) == Service.GOOGLE)) continue
                for ((k, v) in f.medias) if (!medias.containsKey(k)) medias[k] = v
                val deja = messages[f.conv]
                val policy = AutoClean.states[f.conv]
                val saved = if (policy == null) f.messages else f.messages.filter(policy::keep)
                messages[f.conv] = if (deja == null) saved else ajouterAnciens(deja, saved)
                if (saved.size != f.messages.size) CacheConvs.noterFil(f.conv)
                if (!plusAnciens.containsKey(f.conv)) plusAnciens[f.conv] = f.plus
                if (chargement == f.conv && messages[f.conv].orEmpty().isNotEmpty()) chargement = null
            }
        }
    }

    /** [deja] (from the service) first; kept messages not in it are added, in order. */
    private fun ajouterAnciens(deja: List<Msg>, gardes: List<Msg>): List<Msg> {
        val ids = deja.mapTo(HashSet()) { it.id }
        val (locaux, confirmes) = deja.partition { it.local }
        return (confirmes + gardes.filter { it.id !in ids }).sortedBy { it.time } + locaux
    }

    /**
     * The server just announced its services (`auth ok`, at every connection):
     * WhatsApp, Signal and X subscribe if they are offered, and disappear
     * (conversations included) if they no longer are.
     */
    private fun servicesOfferts(cles: List<String>) {
        if (!enMarche || connexion == null) return
        offertsPrincipal = cles
        offrirRelais()
        // A service routed to another server stays there (appliquerRoutes).
        appliquerRoutes()
    }

    fun etat(service: Service): Etat = etats[service] ?: Etat.DEMARRAGE

    /**
     * Changes a service's state, noting since when (the summary in
     * Settings → Accounts waits 30 s before mentioning a reconnection), and
     * remembers the services seen connected: only they count in that summary.
     */
    private fun poserEtat(service: Service, etat: Etat) {
        if (etats[service] != etat) etatDepuis[service] = System.currentTimeMillis()
        etats[service] = etat
        if (etat == Etat.PRET) connus[service] = true
    }

    /** Since when (ms) each service has been in its state. */
    val etatDepuis = mutableStateMapOf<Service, Long>()

    /**
     * Services seen connected: in this session, or whose
     * conversations are kept in cache. A never-paired service is not
     * in it; a service disconnected on purpose leaves it.
     */
    val connus = mutableStateMapOf<Service, Boolean>()

    /** Client mode: since when (ms) the server has not been answering; 0 if it answers (or no server). */
    val serveurCoupeDepuis: Long get() = connexion?.coupeDepuis ?: 0

    /** In client mode: the Jasette server keeps the photos of personal contacts. */
    val avecServeur: Boolean get() = connexion != null

    /**
     * Client mode: uploads a personal contact's photo and returns its path on
     * the server (throws on failure); null without a server.
     * Blocking: off the main thread.
     */
    fun televerserPhotoPerso(local: java.io.File): String? = connexion?.televerserPhoto(local)

    fun arreter() {
        AutoClean.clear()
        CacheConvs.ecrireMaintenant()
        enMarche = false
        generation++
        ponts.values.forEach { it.arreter() }
        ponts.clear()
        sources.clear()
        connexion?.fermer()
        connexion = null
        connexionsAutres.values.forEach { it.fermer() }
        connexionsAutres.clear()
        Marques.brancher(null, null)
    }

    /** Switches to client mode ([config]) or back to « Sur cet appareil » (null). */
    private fun changerMode(config: ConfigServeur?) {
        val relancer = enMarche
        ConfigServeur.garder(appli, config)
        arreter()
        vider()
        // Another server, or no server anymore: the conversation cache is no longer valid.
        CacheConvs.toutEffacer()
        // Copies of files from an abandoned server are no longer useful.
        if (config == null) File(appli.filesDir, "distant").deleteRecursively()
        serveur = config
        if (relancer) demarrer(appli)
        surChangementMode?.invoke()
    }

    /** Forgets everything that came from earlier bridges. */
    private fun vider() {
        fichesGoogle.clear()
        convs.clear()
        archives.clear()
        archivesDemandees.clear()
        archivesRecues.clear()
        archivesVoulues = false
        messages.clear()
        RechercheMessages.effacer()
        RechercheMessages.cible = null
        plusAnciens.clear()
        avatars.clear()
        avatarsAuteurs.clear()
        mosaiques.clear()
        medias.clear()
        echecs.clear()
        vignettes.clear()
        envois.clear()
        reactionsAvant.clear()
        demandes.clear()
        telechargements.clear()
        ouvrirApres.clear()
        fraiches.clear()
        demandesFil.clear()
        Service.entries.forEach { poserEtat(it, Etat.DEMARRAGE) }
        connus.clear()
        services = Service.LOCAUX
        noms.clear()
        adresses.clear()
        avatarsMoi.clear()
        qr.clear()
        codeAssociation.clear()
        presences.clear()
        ecrits.clear()
        attention.clear()
        ajoutCompte = null
        Ouverts.comptes.clear()
        Notes.vider()
        Stories.vider()
        emoji = null
        besoinNip = false
        erreurNip = null
        erreur = null
        chargement = null
    }

    /** The environment variables the bridges already read. */
    private fun environnement(): Map<String, String> {
        val donnees = File(appli.filesDir, "jasette").apply { mkdirs() }
        val media = File(appli.filesDir, "media").apply { mkdirs() }
        val tmp = File(appli.cacheDir, "pont").apply { mkdirs() }
        return mapOf(
            "JASETTE_DATA" to donnees.path,
            "JASETTE_MEDIA" to media.path,
            "HOME" to appli.filesDir.path,
            "TMPDIR" to tmp.path,
            "SSL_CERT_DIR" to "/system/etc/security/cacerts",
            // « Afficher qui est en ligne » (Show who's online, PROTOCOLE.md §5.10); then, the `presence` command.
            "JASETTE_PRESENCE" to if (Marques.presenceEnLigne) "1" else "0",
            // « Afficher les notes de mes contacts » (§5.12); then, the `notes_contacts` command.
            "JASETTE_NOTES" to if (Marques.notesContacts) "1" else "0",
            // « Afficher les stories Facebook et Instagram » (§5.15); then, the `stories` command.
            "JASETTE_STORIES" to if (Marques.stories) "1" else "0",
        )
    }

    /**
     * The « Afficher les notes de mes contacts » setting just changed: the
     * local Instagram bridge receives `notes_contacts` (in client mode, the
     * server notifies its own); when off, notes are forgotten.
     */
    private fun notesContactsReglees(oui: Boolean) {
        Notes.contactsRegles(oui)
        if (connexion != null) return
        (ponts[Service.INSTAGRAM] as? PontLocal)?.envoyer(JSONObject().put("cmd", "notes_contacts").put("on", oui))
    }

    /**
     * The « Afficher les stories Facebook et Instagram » setting just
     * changed: the local Instagram and Messenger bridges receive `stories` (in
     * client mode, the server notifies its own); when off, everything is forgotten.
     */
    private fun storiesReglees(oui: Boolean) {
        Stories.regle(oui)
        if (connexion != null) return
        for (s in listOf(Service.INSTAGRAM, Service.MESSENGER)) {
            (ponts[s] as? PontLocal)?.envoyer(JSONObject().put("cmd", "stories").put("on", oui))
        }
    }

    /** The services whose bridge tracks presence. */
    private val SERVICES_PRESENCE = listOf(Service.MESSENGER, Service.INSTAGRAM, Service.WHATSAPP, Service.TELEGRAM, Service.DISCORD)

    /**
     * The « Afficher qui est en ligne » setting just changed: the local
     * bridges receive the `presence` command (in client mode, the server
     * notifies its own); when off, everything is forgotten.
     */
    private fun presenceReglee(oui: Boolean) {
        if (!oui) {
            presences.clear()
            ecrits.clear()
        }
        if (connexion != null) return
        for (s in SERVICES_PRESENCE) (ponts[s] as? PontLocal)?.envoyer(JSONObject().put("cmd", "presence").put("on", oui))
    }

    /** A `presence` line from a bridge (ids already prefixed). */
    private fun recevoirPresence(v: JSONObject) {
        if (!Marques.presenceEnLigne) return
        val item = v.optJSONObject("item") ?: return
        val conv = item.chaine("conv")
        if (conv.isEmpty() || (presences.size > 2000 && conv !in presences)) return
        presences[conv] = Presence(item.optBoolean("online"), item.optLong("last_active", 0))
        if (Marques.estDansHead(conv)) WidgetHead.noter()
    }

    private fun executable(nom: String) = File(appli.applicationInfo.nativeLibraryDir, nom)

    /** The WhatsApp, Signal or X bridge embedded in the APK (lib*.so from build-ponts.sh). */
    private fun executableDe(service: Service): File? = when (service) {
        Service.GOOGLE -> executable("libjasette-pont.so")
        Service.MESSENGER -> executable("libjasette-meta.so")
        Service.INSTAGRAM -> executable("libjasette-ig.so").takeIf { it.isFile } ?: executable("libjasette-meta.so")
        Service.THREADS -> executable("libjasette-threads.so")
        Service.WHATSAPP -> executable("libjasette-wa.so")
        Service.SIGNAL -> executable("libjasette-signal.so")
        Service.X -> executable("libjasette-x.so")
        Service.TELEGRAM -> executable("libjasette-telegram.so")
        Service.BLUESKY -> executable("libjasette-bluesky.so")
        Service.DISCORD -> executable("libjasette-discord.so")
        Service.REDDIT -> executable("libjasette-reddit.so")
        Service.TIKTOK -> executable("libjasette-tiktok.so")
        Service.LINKEDIN -> executable("libjasette-linkedin.so")
        Service.SLACK -> executable("libjasette-slack.so")
        Service.GROUPME -> executable("libjasette-groupme.so")
        Service.IRC -> executable("libjasette-irc.so")
        Service.MATRIX -> executable("libjasette-matrix.so")
        Service.MASTODON -> executable("libjasette-mastodon.so")
        Service.XMPP -> executable("libjasette-xmpp.so")
        Service.ZULIP -> executable("libjasette-zulip.so")
        else -> null
    }

    /**
     * Was this bridge compiled into the APK? (the Signal bridge needs libsignal,
     * sometimes missing; the « play » variant embeds none). Every local bridge
     * goes through here, Google and Meta included.
     */
    private fun embarque(service: Service): Boolean = executableDe(service)?.isFile == true

    /**
     * Starts a service's bridge. The Meta bridge serves Messenger or Instagram depending on
     * JASETTE_META_SERVICE, each with its own folder (<data>/messenger or /instagram).
     * WhatsApp, Signal and X: on the server, or as a local bridge if embedded.
     * Each bridge keeps its data in <data>/<service> (whatsapp, signal, x).
     */
    private fun lancer(service: Service) {
        // Another server serves it (ServeursAutres.kt), otherwise the main server, otherwise this device.
        val telephone = service == Service.GOOGLE && smsActif
        val autre = if (telephone) null else Routage.serveurDe(service, autres)?.let { a -> connexionsAutres[a.id]?.let { a.id to it } }
        val cx = if (telephone) null else autre?.second ?: connexion
        if (!telephone && cx == null && (!autonomePossible || !embarque(service))) return
        val g = generation
        // The bridge started here: news from a replaced bridge (Google ↔ SMS) is ignored.
        var lui: Pont? = null
        // From the reader thread: service prefix, then the main thread.
        val recu: (JSONObject) -> Unit = { v ->
            if (service.meta) prefixerMeta(v, service)
            principal.post {
                // A service the server no longer offers: its last news is ignored.
                if (g == generation && ponts[service] === lui && (!service.serveurSeulement || service in services)) {
                    if (v.chaine("ev") == "call" && service in AppelIntegre.services && Service.de(v.chaine("conv")) == service) {
                        AppelIntegre.evenement(v)
                    } else if (v.chaine("ev") == "auto_clean") {
                        if (cx != null) AutoClean.receive(v, service)
                    } else if (service.meta) nouvelleMeta(v, service) else nouvelle(v, Service.GOOGLE)
                }
            }
        }
        try {
            val p = when {
                cx != null -> PontDistant(service.cle, cx, recu)
                // The phone's SMS instead of Google Messages (PontSms).
                telephone -> PontSms(appli, recu, roleSms)
                service == Service.GOOGLE || service.serveurSeulement -> PontLocal(service.cle, executableDe(service)!!, environnement(), recu)
                else -> {
                    val env = environnement() + ("JASETTE_META_SERVICE" to service.cle)
                    // Instagram changed protocol: its own bridge (instameow),
                    // as on desktop; the old Meta bridge crashes on it ("base_url not found").
                    val ig = executable("libjasette-ig.so")
                    val bin = if (service == Service.INSTAGRAM && ig.isFile) ig else executable("libjasette-meta.so")
                    PontLocal(service.cle, bin, env, recu)
                }
            }
            lui = p
            ponts[service] = p
            if (telephone && Routage.serveurDe(service, autres) == null) {
                connexion?.suivreContactsGoogle { ev ->
                    principal.post { if (g == generation && ponts[service] === p && smsActif) contactGoogle(ev) }
                }
            }
            if (autre != null) sources[service] = autre.first else sources.remove(service)
        } catch (e: Exception) {
            Log.e("jasette", "pont ${service.court}", e)
            erreur = "${t("Le pont ne démarre pas")} (${service.court}) : ${e.message}"
            poserEtat(service, Etat.ARRETE)
        }
    }

    /** A command, sent to the right bridge according to its ids' prefix. */
    fun commande(v: JSONObject) {
        commande(deprefixerMeta(v) ?: Service.GOOGLE, v)
    }

    private var ajoutCompte by mutableStateOf<Pair<Service, String>?>(null)
    fun cibleCompte(s: Service) = ajoutCompte?.takeIf { it.first == s }?.second
    fun etatConnexion(s: Service) = if (cibleCompte(s) != null) Etat.NON_ASSOCIE else etat(s)
    fun ciblerConnexion(s: Service, mode: String) {
        ajoutCompte = if (mode.startsWith("compte:")) s to mode.substringAfter(':') else null
        if (ajoutCompte != null) {
            erreur = null
            qr.remove(s)
            codeAssociation.remove(s)
            if (s == Service.TELEGRAM) etapeTelegram = null
        }
    }

    fun commande(service: Service, v: JSONObject) {
        when (v.optString("cmd")) {
            "login", "pair", "pair_phone", "login_code", "login_password" ->
                cibleCompte(service)?.let { v.put("compte", it) }
        }
        if (!service.accepte(v.optString("cmd"))) return
        val pont = ponts[service] ?: return
        if (service == Service.GOOGLE && v.optString("conv").isNotBlank() &&
            (SmsJson.threadDe(v.optString("conv")) != null) != (pont is PontSms)) return
        pont.envoyer(v)
    }

    // Always use the server currently serving this account. Like marks, never replay a
    // destructive preference change queued while disconnected.
    internal fun sendAutoClean(service: Service, frame: JSONObject): Boolean {
        if (ponts[service] !is PontDistant) return false
        val other = sources[service]
        val server = if (other != null) connexionsAutres[other] else connexion
        return server?.envoyerMarques(frame) == true
    }

    // ---- The Jasette server (settings and welcome) ----

    /** « Utiliser mon serveur Jasette » chosen: the form is shown. */
    var choixClient by mutableStateOf(false)
    /** Step 1 done: the verification code to have confirmed. */
    var verifClient by mutableStateOf<Verification?>(null)
    var serveurOccupe by mutableStateOf(false)
        private set
    var erreurServeur by mutableStateOf<String?>(null)
    /** A pairing just succeeded (the server screen can close). */
    var jumelageReussi by mutableStateOf(false)
    /** Welcome: « Autonome » (Standalone) chosen, on to choosing the first service. */
    var accueilAutonome by mutableStateOf(false)

    /**
     * Does standalone mode (« Sur cet appareil », the embedded bridges) exist in
     * this APK? False in the « play » variant: the option stays visible but
     * only points to jasette.net/downloads (ui/Autonome.kt).
     */
    val autonomePossible: Boolean get() = BuildConfig.PONTS

    /** The server's MCP connection (Claude): last state received, request in progress, error. */
    var mcp by mutableStateOf<EtatMcp?>(null)
        private set
    var mcpOccupe by mutableStateOf(false)
        private set
    var mcpErreur by mutableStateOf<String?>(null)
        private set

    /** An `mcp` frame to the server (`etat`, `ouvrir`, `fermer`, `regenerer`, `envoi`). */
    fun actionMcp(action: String, envoi: Boolean? = null) {
        val cx = connexion ?: return
        if (mcpOccupe) return
        mcpOccupe = true
        mcpErreur = null
        Thread({
            try {
                val e = cx.commandeMcp(action, envoi)
                principal.post {
                    mcp = e
                    mcpErreur = e.erreur
                }
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { mcpErreur = texte }
            } finally {
                principal.post { mcpOccupe = false }
            }
        }, "serveur-mcp").start()
    }

    private fun tacheServeur(travail: () -> Unit) {
        serveurOccupe = true
        erreurServeur = null
        Thread({
            try {
                travail()
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { erreurServeur = texte }
            } finally {
                principal.post { serveurOccupe = false }
            }
        }, "serveur-jumelage").start()
    }

    /** Client, step 1: connect and compute the verification code (nothing secret is sent). */
    fun verifierClient(adresse: String, code: String) {
        val a = adresse.trim()
        val c = code.filter { it.isDigit() }
        if (a.isEmpty() || c.length != 6) {
            erreurServeur = t("Entre l'adresse du serveur et le code à 6 chiffres qu'il affiche.")
            return
        }
        tacheServeur {
            val v = Jumelage.verifier(a, c)
            principal.post { verifClient = v }
        }
    }

    /** Client, step 2: the codes match, we pair; the mode becomes "client". */
    fun jumelerClient() {
        val v = verifClient ?: return
        val nom = Jumelage.nomAppareil(appli)
        tacheServeur {
            val cfg = Jumelage.jumeler(v, nom)
            principal.post {
                verifClient = null
                choixClient = false
                jumelageReussi = true
                changerMode(cfg)
            }
        }
    }

    fun refuserVerification() {
        verifClient = null
        erreurServeur = t("Jumelage annulé : les codes ne correspondaient pas.")
    }

    // ---- The other servers (settings) ----

    /** « Ajouter un serveur » chosen: the pairing form is shown. */
    var ajoutAutre by mutableStateOf(false)
    /** Step 1 done for another server: the verification code to have confirmed. */
    var verifAutre by mutableStateOf<Verification?>(null)
    var autreOccupe by mutableStateOf(false)
        private set
    var erreurAutre by mutableStateOf<String?>(null)

    private fun tacheAutre(travail: () -> Unit) {
        autreOccupe = true
        erreurAutre = null
        Thread({
            try {
                travail()
            } catch (e: Exception) {
                val texte = e.message ?: e.toString()
                principal.post { erreurAutre = texte }
            } finally {
                principal.post { autreOccupe = false }
            }
        }, "serveur-jumelage-autre").start()
    }

    /** Another server, step 1: its verification code (nothing secret is sent). */
    fun verifierAutre(adresse: String, code: String) {
        val a = adresse.trim()
        val c = code.filter { it.isDigit() }
        if (a.isEmpty() || c.length != 6) {
            erreurAutre = t("Entre l'adresse du serveur et le code à 6 chiffres qu'il affiche.")
            return
        }
        val deja = (listOfNotNull(serveur?.empreinte) + autres.map { it.id }).toSet()
        tacheAutre {
            val v = Jumelage.verifier(a, c)
            principal.post {
                if (v.empreinte in deja) erreurAutre = t("Ce serveur est déjà jumelé.") else verifAutre = v
            }
        }
    }

    /** Another server, step 2: the codes match, we pair; it joins the list and connects. */
    fun jumelerAutre() {
        val v = verifAutre ?: return
        val nom = Jumelage.nomAppareil(appli)
        tacheAutre {
            val cfg = Jumelage.jumeler(v, nom)
            principal.post {
                verifAutre = null
                ajoutAutre = false
                if (serveur?.empreinte == cfg.empreinte || autres.any { it.id == cfg.empreinte }) return@post
                // Its routes get pre-checked at its first `auth ok` (servicesAutre).
                val a = AutreServeur(cfg, Routage.nomParDefaut(cfg.adresse), emptyList(), emptyList(), nouveau = true)
                autres = autres + a
                AutreServeur.garder(appli, autres)
                if (enMarche) brancherAutre(a)
            }
        }
    }

    fun refuserVerificationAutre() {
        verifAutre = null
        erreurAutre = t("Jumelage annulé : les codes ne correspondaient pas.")
    }

    /** « Utiliser ce serveur pour : [s] », checked or not (unchecked on the other servers). */
    fun routerAutre(id: String, s: Service, oui: Boolean) {
        changerAutres(Routage.router(autres, id, s.cle, oui))
    }

    /** « Retirer ce serveur »: its credentials and copies are forgotten; its services go back to the main server. */
    fun retirerAutre(id: String) {
        val a = autres.firstOrNull { it.id == id } ?: return
        connexionsAutres.remove(id)?.fermer()
        liensAutres.remove(id)
        changerAutres(autres.filter { it.id != id })
        if (serveur?.adresse != a.config.adresse) ConnexionServeur.dossierCache(appli, a.config.adresse).deleteRecursively()
    }

    /** « Sur cet appareil »: no more server, the local bridges resume. */
    fun utiliserCetAppareil() {
        choixClient = false
        verifClient = null
        erreurServeur = null
        if (serveur != null) changerMode(null)
    }

    // ---- The accounts ----

    /** The cookies from the Google login window: the phone will show emojis. */
    fun connecterGoogle(cookies: Map<String, String>, botguard: String) {
        erreur = null
        // botguard: the token made by the page, if Google asks for it (pont/botguard.go).
        commande(Service.GOOGLE, JSONObject().put("cmd", "google").put("cookies", JSONObject(cookies)).put("botguard", botguard))
    }

    /** The cookies of messenger.com, facebook.com or instagram.com. */
    fun connecterMeta(service: Service, cookies: Map<String, String>, plateforme: String, compte: String? = null) {
        erreur = null
        // No bridge to take the cookies (stopped, or killed by Android): said at once,
        // instead of a login window that closes on nothing.
        val pont = ponts[service]
        if (pont == null || !pont.vivant()) {
            Log.w("jasette", "connexion ${service.court} : pas de pont")
            erreur = "${service.court} : ${t("le pont ne répond pas. Réessaie dans quelques secondes.")}"
            return
        }
        // As on desktop: « Association » right away, the bridge's own state follows.
        if (compte == null && cibleCompte(service) == null) poserEtat(service, Etat.ASSOCIATION)
        commande(
            service,
            JSONObject().put("cmd", "login").put("cookies", JSONObject(cookies)).put("platform", plateforme).put("compte", compte),
        )
    }

    fun deconnecter(service: Service) {
        // Phone SMS: « Déconnecter » (Disconnect) goes back to the choice (Google or SMS), nothing is erased from the phone.
        if (service == Service.GOOGLE && smsActif) {
            utiliserSms(appli, false)
            return
        }
        // Disconnected on purpose: its absence is no longer a problem.
        connus.remove(service)
        qr.remove(service)
        codeAssociation.remove(service)
        // The service is disconnected: its cache (lists and messages) is erased, and the
        // login window's session with it (the next sign-in starts from the login page).
        oublier(service)
        ca.jasette.android.ui.oublierSessionFenetre(service)
        Ouverts.oublier(service)
        for (k in messages.keys.filter { Service.de(it) == service }) {
            messages.remove(k)
            plusAnciens.remove(k)
        }
        fraiches.removeAll { Service.de(it) == service }
        demandesFil.removeAll { Service.de(it) == service }
        CacheConvs.effacer(service)
        // The WhatsApp, Signal and X bridges only know "unpair".
        val cmd = if (service == Service.GOOGLE || service.serveurSeulement) "unpair" else "logout"
        commande(service, JSONObject().put("cmd", cmd))
    }

    /**
     * Switches Google Messages to the phone's SMS ([oui]) or back to the
     * Google bridge (not connected yet: the « Se connecter » button). The choice is
     * kept; the conversations and cache of the other source are forgotten.
     */
    fun utiliserSms(ctx: Context, oui: Boolean) {
        if (roleSms || (oui && !BuildConfig.PONTS)) return
        ctx.applicationContext.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE).edit().putBoolean(CLE_SMS, oui).apply()
        // Same choice as before: the bridge restarts anyway (e.g. SMS access granted again).
        modeSms = oui
        changerSourceSms()
    }

    fun actualiserRoleSms() {
        if (!enMarche) return
        val actif = RoleSms.actif(appli)
        if (actif == roleSms) return
        if (!actif) reglerRelais(false)
        roleSms = actif
        modeSms = false
        appli.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE).edit().remove(CLE_SMS).apply()
        changerSourceSms()
    }

    var relaisChoisi by mutableStateOf(false)
        private set
    var etatRelais by mutableStateOf("")
        private set

    fun reglerRelais(oui: Boolean) {
        if (oui && (serveur == null || !roleSms || !RoleSms.actif(appli))) return
        RelaisSms.activer(appli, oui)
        relaisChoisi = oui
        if (oui) offrirRelais() else {
            (ponts[Service.GOOGLE] as? PontSms)?.couperRelais()
            connexion?.envoyerMarques(JSONObject().put("sms_phone", JSONObject().put("ev", "stop")))
            etatRelais = ""
        }
    }

    private fun offrirRelais() {
        if (!relaisChoisi || !roleSms || !pret(Service.GOOGLE) || ponts[Service.GOOGLE] !is PontSms) return
        val cx = connexion ?: return
        etatRelais = when {
            "sms" !in cx.services -> "indisponible"
            cx.envoyerMarques(JSONObject().put("sms_phone", JSONObject().put("ev", "start").put("mms", true))) -> "connexion"
            else -> ""
        }
    }

    private fun receptionRelais(cmd: JSONObject) {
        val pont = ponts[Service.GOOGLE] as? PontSms ?: return
        val cx = connexion ?: return
        if (!relaisChoisi || !roleSms || "sms" !in cx.services || !RoleSms.actif(appli)) return
        when (cmd.chaine("cmd")) {
            "busy" -> {
                pont.couperRelais()
                etatRelais = "occupe"
            }
            "active" -> {
                val cle = RelaisSms.cle(appli) ?: return
                pont.ouvrirRelais(cle, cx) { ev -> cx.envoyerMarques(JSONObject().put("sms_phone", ev)) }
                etatRelais = "actif"
            }
            else -> if (etatRelais == "actif") pont.commandeRelais(cmd)
        }
    }

    fun relancerSms() {
        if (roleSms && RoleSms.actif(appli)) changerSourceSms()
    }

    private fun changerSourceSms() {
        if (!enMarche) return
        connexion?.suivreContactsGoogle(null)
        if (smsActif) convs.filter { it.service == Service.GOOGLE }.forEach(::noterGoogle)
        else fichesGoogle.clear()
        sources.remove(Service.GOOGLE)
        RechercheMessages.effacer()
        ponts.remove(Service.GOOGLE)?.arreter()
        emoji = null
        erreur = null
        noms.remove(Service.GOOGLE)
        avatarsMoi.remove(Service.GOOGLE)
        oublier(Service.GOOGLE)
        for (k in messages.keys.filter { Service.de(it) == Service.GOOGLE }) {
            messages.remove(k)
            plusAnciens.remove(k)
        }
        fraiches.removeAll { Service.de(it) == Service.GOOGLE }
        demandesFil.removeAll { Service.de(it) == Service.GOOGLE }
        CacheConvs.effacer(Service.GOOGLE)
        poserEtat(Service.GOOGLE, Etat.DEMARRAGE)
        appliquerRoutes()
    }

    /** WhatsApp or Signal: pairing by QR code (`pair`, then `ev qr` events). */
    fun associerQr(service: Service) {
        erreur = null
        codeAssociation.remove(service)
        commande(service, JSONObject().put("cmd", "pair"))
    }

    /** WhatsApp: « Associer avec un numéro de téléphone » (`pair_phone`, then `ev pair_code`). */
    fun associerTelephone(numero: String) {
        erreur = null
        codeAssociation.remove(Service.WHATSAPP)
        qr.remove(Service.WHATSAPP)
        commande(Service.WHATSAPP, JSONObject().put("cmd", "pair_phone").put("number", numero))
    }

    /** Telegram: the api_id and api_hash of the user's application (kept by the bridge, 0600). */
    fun telegramApi(id: String, hash: String) {
        erreur = null
        commande(Service.TELEGRAM, JSONObject().put("cmd", "api").put("api_id", id).put("api_hash", hash))
    }

    /** Telegram: the number → Telegram sends a code in the app (`ev login_step`). */
    fun telegramNumero(numero: String) {
        erreur = null
        qr.remove(Service.TELEGRAM)
        etapeTelegram = "attente"
        commande(Service.TELEGRAM, JSONObject().put("cmd", "login").put("number", numero))
    }

    /** Telegram: the code received. */
    fun telegramCode(code: String) {
        erreur = null
        etapeTelegram = "attente"
        commande(Service.TELEGRAM, JSONObject().put("cmd", "login_code").put("code", code))
    }

    /** Telegram: the password (two-step verification). */
    fun telegramMotDePasse(mdp: String) {
        erreur = null
        etapeTelegram = "attente"
        commande(Service.TELEGRAM, JSONObject().put("cmd", "login_password").put("password", mdp))
    }

    /**
     * Bluesky: the handle and an app password (with access to
     * direct messages). The bridge only keeps the session tokens.
     */
    fun blueskyConnexion(identifiant: String, motDePasse: String) {
        erreur = null
        if (cibleCompte(Service.BLUESKY) == null) poserEtat(Service.BLUESKY, Etat.ASSOCIATION)
        commande(Service.BLUESKY, JSONObject().put("cmd", "login").put("number", identifiant).put("password", motDePasse))
    }

    /** Discord: login by QR code (`pair`, then `ev qr` events). */
    fun discordQr() {
        erreur = null
        qrLuDiscord = null
        qr.remove(Service.DISCORD)
        commande(Service.DISCORD, JSONObject().put("cmd", "pair"))
    }

    /** Discord: the account token, pasted by hand (kept by the bridge alone, 0600). */
    fun discordJeton(jeton: String) {
        erreur = null
        qrLuDiscord = null
        qr.remove(Service.DISCORD)
        if (cibleCompte(Service.DISCORD) == null) etats[Service.DISCORD] = Etat.ASSOCIATION
        commande(Service.DISCORD, JSONObject().put("cmd", "login").put("token", jeton))
    }

    /** X: the x.com cookies and the X Chat code, in a single try (X locks after a few wrong codes). */
    fun connecterX(cookies: Map<String, String>, pin: String) {
        erreur = null
        commande(Service.X, JSONObject().put("cmd", "login").put("cookies", JSONObject(cookies)).put("pin", pin))
    }

    /** The Messenger PIN (6 digits); an empty string declines the restore. */
    fun envoyerNip(nip: String) {
        erreurNip = null
        commande(Service.MESSENGER, JSONObject().put("cmd", "history_pin").put("pin", nip).put("compte", compteNip?.id))
    }

    // ---- The news ----

    private fun nouvelleMeta(v: JSONObject, service: Service) {
        // Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip: their own events (Ouverts.kt, Annuaire.kt).
        // Snapchat (experimental): a stop state keeps its conversations, never retried (Snapchat.kt).
        if (service == Service.SNAPCHAT) {
            if (Snapchat.recevoir(v)) {
                poserEtat(service, Etat.NON_ASSOCIE)
                presences.keys.filter { Service.de(it) == service }.forEach { presences.remove(it) }
                return
            }
        } else if (v.chaine("ev") == "compte_connecte") {
            if (cibleCompte(service) != null) ajoutCompte = null
            qr.remove(service)
            codeAssociation.remove(service)
            commande(service, JSONObject().put("cmd", "conversations"))
            return
        } else if (v.chaine("ev") == "comptes") {
            Ouverts.recevoir(v, service)
            if (service == Service.MESSENGER) besoinNip = compteNip != null
            return
        } else if (service >= Service.SLACK && Ouverts.recevoir(v, service)) return
        // Telegram, WhatsApp: only their directory's answers (Annuaire.kt).
        else if (service < Service.SLACK && service.annuaire && Annuaire.recevoir(v, service)) return
        when (v.chaine("ev")) {
            "state" -> {
                val avant = etat(service)
                val apres = Etat.de(v.chaine("state"), avant)
                poserEtat(service, apres)
                if (apres == Etat.PRET && avant != Etat.PRET) {
                    commande(service, JSONObject().put("cmd", "conversations").put("count", 50))
                    if (service == Service.CLAUDE) {
                        val anciens = appli.getSharedPreferences("contacts_ia", 0).getStringSet("catalogue", emptySet()).orEmpty()
                        for (a in ca.jasette.android.ui.Assistant.entries) if (a.name in anciens) a.ajouter()
                    }
                    pretPourArchives(service)
                    filsAuPret(service)
                }
                if (apres == Etat.NON_ASSOCIE) {
                    oublier(service)
                    Notes.oublier(service)
                    Stories.oublier(service)
                }
                if (apres == Etat.PRET && avant != Etat.PRET && service == Service.INSTAGRAM) Notes.demanderListe(force = true)
                // IRC: its networks (each one's state) for Settings.
                if (apres == Etat.PRET && avant != Etat.PRET && service == Service.IRC) Ouverts.demanderReseaux()
                // The bridge no longer listens: its presence is worthless.
                if (apres != Etat.PRET) presences.keys.filter { Service.de(it) == service }.forEach { presences.remove(it) }
                // Outside pairing, the QR and the code no longer make sense.
                if (apres != Etat.ASSOCIATION) {
                    qr.remove(service)
                    codeAssociation.remove(service)
                    if (service == Service.TELEGRAM) {
                        etapeTelegram = null
                        indiceTelegram = null
                    }
                    if (service == Service.DISCORD) qrLuDiscord = null
                }
            }
            "paired" -> {
                qr.remove(service)
                codeAssociation.remove(service)
                poserEtat(service, Etat.CONNEXION)
            }
            // WhatsApp and Signal: a (renewed) QR code to scan.
            "qr" -> v.chaine("code").ifEmpty { v.chaine("data") }.let {
                if (it.isNotEmpty()) qr[service] = it
                if (service == Service.DISCORD) qrLuDiscord = null
            }
            // Discord: the QR code was scanned; the phone asks to confirm.
            "qr_scanned" -> if (service == Service.DISCORD) qrLuDiscord = v.chaine("name")
            // WhatsApp: the code to type on the phone; the QRs stop.
            "pair_code" -> v.chaine("code").let {
                if (it.isNotEmpty()) {
                    codeAssociation[service] = it
                    qr.remove(service)
                }
            }
            "account" -> {
                v.chaine("name").let { if (it.isNotEmpty()) noms[service] = it else noms.remove(service) }
                val a = adresseCompte(v.chaine("address"), v.chaine("id"))
                if (a != null) adresses[service] = a else adresses.remove(service)
            }
            // Telegram: the next login step, and the configured application.
            "login_step" -> {
                val etape = v.chaine("step")
                if (etape == "password") {
                    v.chaine("hint").let { if (it.isNotEmpty()) indiceTelegram = it }
                } else {
                    indiceTelegram = null
                }
                etapeTelegram = etape.ifEmpty { null }
                qr.remove(service)
            }
            "api" -> apiTelegram = v.optBoolean("set")
            "avatar_moi" -> monAvatar(service, v.chaine("path"))
            "history_pin" -> when {
                v.optBoolean("needed") -> besoinNip = true
                v.optBoolean("ok") -> {
                    besoinNip = false
                    erreurNip = null
                }
                v.optBoolean("declined") -> besoinNip = false
                v.chaine("text").isNotEmpty() -> erreurNip = v.chaine("text")
            }
            "search_messages" -> RechercheMessages.recevoir(v, service)
            "search" -> recevoirRecherche(v, service)
            // Snapchat: Snap's own user search and the friend requests sent from it.
            "users" -> recevoirUtilisateurs(v)
            "friend_added" -> recevoirAmiAjoute(v)
            "presence" -> recevoirPresence(v)
            // « Quoi de neuf ? » (§5.12): my note, a post's result, the contacts' notes.
            "note_moi", "note_result", "notes" -> Notes.recevoir(v, service)
            // Contacts' stories (§5.15): the ring around the avatars.
            "stories" -> Stories.recevoir(v, service)
            "hello", "e2ee" -> {}
            "error" -> {
                val texte = v.chaine("text")
                if (v.chaine("where") == "search") {
                    rechercheContacts = rechercheContacts.reponse(v.optString("query", rechercheContacts.texte), service)
                    Log.d("jasette", "search ${service.court} : erreur (${texte.length} car.)")
                }
                if (v.chaine("where") == "react") annulerReactions()
                if (v.chaine("where") == "messages") {
                    chargement = null
                    demandesFil.removeAll { Service.de(it) == service }
                }
                // An edit refused: the thread is reloaded (the optimistic text goes back).
                if (v.chaine("where") == "edit" && v.chaine("conv").isNotEmpty()) demanderFil(v.chaine("conv"))
                if (texte.isNotEmpty()) erreur = "${service.court} : ${t(texte)}"
                // A login the service refused: the window's session is dead too. Forgotten,
                // so that « Se connecter » shows the login page instead of closing on it again.
                if (v.chaine("where") == "login") ca.jasette.android.ui.oublierSessionFenetre(service)
                // Telegram: code or password refused, can try again.
                if (service == Service.TELEGRAM && etapeTelegram == "attente") etapeTelegram = null
            }
            "pont_ferme" -> pontFerme(service)
            else -> nouvelle(v, service)
        }
    }

    private fun nouvelle(v: JSONObject, service: Service) {
        when (v.chaine("ev")) {
            "state" -> {
                val avant = etat(Service.GOOGLE)
                poserEtat(Service.GOOGLE, Etat.de(v.chaine("state"), avant))
                when (etat(Service.GOOGLE)) {
                    Etat.NON_ASSOCIE -> {
                        emoji = null
                        oublier(Service.GOOGLE)
                    }
                    Etat.PRET -> {
                        if (roleSms) offrirRelais()
                        emoji = null
                        // Ready: we ask for the list. The bridge sends it on its own at
                        // startup, but a client of a Jasette server connected
                        // later would never get it (not replayed).
                        if (avant != Etat.PRET) {
                            commande(Service.GOOGLE, JSONObject().put("cmd", "conversations").put("count", 50))
                            filsAuPret(Service.GOOGLE)
                        }
                        pretPourArchives(Service.GOOGLE)
                    }
                    else -> {}
                }
            }
            "account" -> v.chaine("email").let { if (it.isNotEmpty()) noms[Service.GOOGLE] = it }
            "emoji" -> emoji = v.chaine("emoji").ifEmpty { null }
            "paired" -> {
                emoji = null
                poserEtat(Service.GOOGLE, Etat.CONNEXION)
            }
            "conversations" -> {
                val items = v.optJSONArray("items") ?: return
                // A list that arrives clears this service's error, never another's: a login
                // refused by Instagram must not vanish because Messenger sent its list.
                if (Service.entries.none { it != service && erreur?.startsWith("${it.court} : ") == true }) erreur = null
                val vues = HashSet<String>()
                val nouvelles = (0 until items.length())
                    .map { Conv.de(items.getJSONObject(it)) }
                    .filter { vues.add(it.id) }
                // Each bridge only replaces its own conversations (archives kept apart).
                if (v.chaine("folder") == "archive" || v.optBoolean("archive")) {
                    remplacerArchives(archives.filter { it.service != service } + nouvelles)
                    archivesRecues[service] = true
                } else {
                    remplacerConvs(convs.filter { it.service != service } + nouvelles)
                }
            }
            "conversation" -> {
                val c = Conv.de(v.optJSONObject("item") ?: return)
                val autres = convs.filter { it.id != c.id }
                val autresArchives = archives.filter { it.id != c.id }
                if (c.archived) {
                    remplacerConvs(autres)
                    remplacerArchives(autresArchives + c)
                } else {
                    remplacerConvs(autres + c)
                    if (autresArchives.size != archives.size) remplacerArchives(autresArchives)
                }
                if (service == Service.CLAUDE) {
                    ca.jasette.android.ui.Assistant.entries.firstOrNull { it.fil == c.id }?.let { a ->
                        val p = appli.getSharedPreferences("contacts_ia", 0)
                        val anciens = p.getStringSet("catalogue", emptySet()).orEmpty()
                        if (a.name in anciens) p.edit().putStringSet("catalogue", anciens - a.name).apply()
                    }
                }
                if (v.optBoolean("open") && !Marques.estPrivee(c.id)) aOuvrir = c.id
                // The group just created here: its mood and quick emoji.
                groupeAttendu?.let { g ->
                    if (v.optBoolean("open") && c.group && g.service == service && (g.compte == null || numeroCompte(c.id) == g.compte) && System.currentTimeMillis() - g.depuis < 120_000) {
                        if (g.mood != null) Marques.choisirMood(c.id, g.mood)
                        if (g.emoji != null) Marques.choisirEmojiRapide(c.id, g.emoji)
                        g.photoLocale?.let { p -> Thread({ poserPhotoLocaleGroupe(c.id, p) }, "photo-groupe").start() }
                        groupeAttendu = null
                    }
                }
            }
            "avatar" -> {
                val conv = v.chaine("conv")
                val path = v.chaine("path")
                if (conv.isNotEmpty() && path.isNotEmpty()) {
                    avatars[conv] = path
                    CacheMarques.noterAvatar(conv)
                    CacheConvs.noterListes()
                }
            }
            // An author's photo (§5.13): "service" says which one; failing that, the bridge sending it.
            "sender_avatar" -> {
                val id = v.chaine("id")
                val path = v.chaine("path")
                val s = Service.deCle(v.chaine("service")) ?: service
                if (id.isNotEmpty() && path.isNotEmpty()) avatarsAuteurs[s.prefixe + id] = path
            }
            "avatars_groupe" -> {
                // The mosaic of a group's members without an image (drawn by ui.Avatar).
                val conv = v.chaine("conv")
                val membres = MembreMosaique.liste(v.optJSONArray("members"))
                if (conv.isEmpty() || membres.isEmpty()) return
                mosaiques[conv] = membres
                // An earlier version kept the first member's photo as the group's
                // image: forget it so the mosaic shows.
                if (avatars[conv]?.let { p -> membres.any { it.photo == p } } == true) avatars.remove(conv)
                CacheConvs.noterListes()
            }
            "avatar_moi" -> monAvatar(Service.GOOGLE, v.chaine("path"))
            "media" -> {
                val id = v.chaine("media_id")
                demandes.remove(id)
                telechargements.remove(id)
                val path = v.chaine("path")
                if (path.isNotEmpty()) {
                    medias[id] = path
                    echecs.remove(id)
                    if (ouvrirApres.remove(id)) ouvrirFichier(id, path)
                    // The file is kept with its conversation's messages.
                    for ((conv, liste) in messages) {
                        if (liste.any { m -> m.attachments.any { it.mediaId == id } }) CacheConvs.noterFil(conv)
                    }
                } else {
                    // The bridge's reason only (no content), to diagnose a failed attachment.
                    android.util.Log.w("jasette-media", "pièce non reçue (${id.substringBefore(':', "google").take(12)}) : ${v.optString("error").ifEmpty { "sans raison" }.take(200)}")
                    echecs[id] = true
                    ouvrirApres.remove(id)
                }
            }
            "messages" -> {
                val conv = v.chaine("conv")
                val arr = v.optJSONArray("items")
                val policy = AutoClean.states[conv]
                val removed = mutableSetOf<String>()
                val items = (0 until (arr?.length() ?: 0)).mapNotNull { index ->
                    val raw = arr!!.getJSONObject(index)
                    if (raw.chaine("system") == "deleted") {
                        if (raw.chaine("conv") == conv && raw.chaine("id").isNotEmpty()) removed.add(raw.chaine("id"))
                        null
                    } else Msg.de(raw).takeIf { policy?.keep(it) != false }
                }.filterNot { it.id in removed }
                retirerCopies(conv, removed)
                val older = v.optBoolean("older")
                // The Jasette server first answers from its own cache (`cache:true`),
                // then the service answers for real: both are merged the same way.
                val duCache = v.optBoolean("cache")
                val liste = messages[conv].orEmpty()
                if (older) {
                    messages[conv] = items.filter { m -> liste.none { it.id == m.id } } + liste
                    plusAnciens[conv] = v.optBoolean("more")
                } else {
                    val fusion = if (estSms(conv) && !duCache) {
                        SmsJson.fusionnerPage(liste, items, v.optBoolean("sms_snapshot"), v.optBoolean("more"))
                    } else fusionner(liste, items, autorite = !duCache, reporterPieces = ::reporterPieces)
                    messages[conv] = fusion
                    // Kept messages older than the reply: more can be requested.
                    val plusVieux = items.minOfOrNull { it.time }?.let { d -> fusion.any { !it.local && it.time < d } } ?: false
                    plusAnciens[conv] = v.optBoolean("more") || plusVieux
                    if (!duCache) {
                        fraiches.add(conv)
                        demandesFil.remove(conv)
                    }
                }
                if (chargement == conv && (older || !duCache || messages[conv].orEmpty().isNotEmpty())) chargement = null
                if (!older && visible && ouverte == conv) marquerLu(conv)
                CacheConvs.noterFil(conv)
            }
            "message" -> {
                val raw = v.optJSONObject("item") ?: return
                val m = Msg.de(raw)
                if (raw.chaine("system") == "deleted") {
                    if (m.id.isNotEmpty() && Service.de(m.conv) == service) retirerCopies(m.conv, setOf(m.id))
                } else recevoirMessage(m)
            }
            "typing" -> recevoirEcrit(v)
            // Meta bridges: a conversation deleted (here, on another device or in the app).
            "deleted" -> {
                val id = v.chaine("conv")
                if (id.isEmpty()) return
                if (convs.any { it.id == id }) remplacerConvs(convs.filter { it.id != id })
                if (archives.any { it.id == id }) remplacerArchives(archives.filter { it.id != id })
                RechercheMessages.oublierFil(id)
                messages.remove(id)
                CacheConvs.noterFil(id)
                // An explicit deletion (here or elsewhere): its marks go too.
                // This is the only automatic removal of marks:
                // a conversation merely absent (service off, list reloaded) keeps them.
                Marques.oublier(id)
            }
            "sent" -> {
                val tmp = v.chaine("tmp_id")
                if (!v.optBoolean("ok")) {
                    for ((conv, liste) in messages.toMap()) {
                        if (liste.any { it.tmpId == tmp }) {
                            messages[conv] = liste.map { if (it.tmpId == tmp) it.copy(status = "ÉCHEC") else it }
                        }
                    }
                } else if (tmp.isNotEmpty()) {
                    // Snapchat: Snap gives our own message back (the echo that
                    // replaces the local bubble) only with its next sync, sometimes
                    // not before the next message: « Envoi… » stayed until then.
                    for ((conv, liste) in messages.toMap()) {
                        if (Service.de(conv) == Service.SNAPCHAT && liste.any { it.tmpId == tmp && it.id == tmp }) {
                            messages[conv] = liste.map { if (it.tmpId == tmp && it.id == tmp) it.copy(status = "OUTGOING_COMPLETE") else it }
                        }
                    }
                }
            }
            // The phone's contacts found by the Google bridge (ids: the numbers, unprefixed).
            "search" -> recevoirRecherche(v, Service.GOOGLE)
            "error" -> {
                val texte = v.chaine("text")
                if (v.chaine("where") == "search") {
                    rechercheContacts = rechercheContacts.reponse(v.optString("query", rechercheContacts.texte), service)
                    Log.d("jasette", "search ${service.court} : erreur (${texte.length} car.)")
                }
                if (v.chaine("where") == "react") annulerReactions()
                if (texte.isNotEmpty()) erreur = t(texte)
                if (v.chaine("where") == "messages") {
                    chargement = null
                    demandesFil.clear()
                }
            }
            "pont_ferme" -> pontFerme(service)
            else -> {}
        }
    }

    private fun recevoirMessage(m: Msg) {
        if (AutoClean.states[m.conv]?.keep(m) == false) return
        if (m.tmpId.isNotEmpty()) envois.remove(m.tmpId)
        reactionsAvant.remove(m.id)
        val ouverteIci = ouverte == m.conv && visible
        val liste = messages[m.conv].orEmpty().toMutableList()
        val i = liste.indexOfFirst { it.id == m.id || (m.tmpId.isNotEmpty() && it.tmpId == m.tmpId) }
            .let { if (it >= 0) it else liste.indexOfFirst { x -> x.localPour(m) } }
        val nouveau: Boolean
        if (i >= 0) {
            if (liste[i].local) reporterPieces(liste[i], m)
            nouveau = liste[i].local && !m.fromMe
            liste[i] = m
        } else {
            nouveau = true
            liste.add(m)
            liste.sortBy { it.time }
        }
        messages[m.conv] = liste
        CacheConvs.noterFil(m.conv)
        // The message is here: no more "…".
        if (nouveau && !m.fromMe) {
            if (ecrits.remove(m.conv) != null) Sons.ecritParti(m.conv)
            Sons.recu(m.conv, m.time)
        }

        val conv = conv(m.conv)
        // A large space (§5.13): a mention or a reply to me needs my
        // attention: an "@" badge on the Groups tab, never a return
        // to the inbox (§5.13).
        if (nouveau && !ouverteIci && conv?.large == true && demandeAttention(m)) attention[m.conv] = true
        if (conv != null) {
            var c = conv
            if (nouveau || c.time <= m.time) c = c.copy(preview = m.apercu(), fromMe = m.fromMe)
            c = c.copy(time = maxOf(c.time, m.time))
            if (nouveau && !m.fromMe && !ouverteIci) c = c.copy(unread = true)
            if (convs.any { it.id == c.id }) {
                remplacerConvs(convs.map { if (it.id == c.id) c else it })
            } else {
                remplacerArchives(archives.map { if (it.id == c.id) c else it })
            }
        }
        // Jasette archives: a received message brings the conversation back to the inbox.
        if (nouveau && !m.fromMe) Marques.desarchiverSiRecu(m.conv, m.time)
        if (nouveau && !m.fromMe) {
            if (ouverteIci) {
                val lu = JSONObject().put("cmd", "read").put("conv", m.conv).put("msg", m.id)
                // Not a gesture: Snapchat must not show « Opened » for it.
                if (Service.de(m.conv) == Service.SNAPCHAT) lu.put("auto", true)
                commande(lu)
            } else if (!Marques.estPrivee(m.conv) && notifierMessage(conv, m) && !RegroupementAuto.promo(conv) && notificationPermise(m.conv, recu = m.time)) {
                // Private list: no notification at all, not even neutral (nothing gives the conversation away).
                // Muted (Sourdine.kt) or spam (Spam.kt): no notification, no sound, no vibration, no car.
                // A grouped promotion (RegroupementAuto.kt): none either.
                // A large space outside the inbox: only on mention or reply (§5.13).
                notifier?.invoke(m, conv)
            }
        }
    }

    /**
     * Notifications left by an earlier process may remain: checked on each
     * list update ([NotifAuto.balayer]) until none is left (each service's
     * list arrives on its own).
     */
    private var orphelines = true

    /** The conversations unread (or with a mention), inbox and archives. */
    private fun nonLues(): Set<String> =
        (convs.asSequence() + archives.asSequence()).filter { it.unread || it.mentions > 0 }.map { it.id }.toSet()

    /**
     * Read elsewhere (desktop, another phone, the service's own app) or
     * here: a conversation that was unread and no longer is loses its
     * notification. Otherwise it stayed in the drawer, and the launcher's
     * badge (Samsung counts the notifications) kept a number.
     */
    private fun effacerNotifsLues(avant: Set<String>) {
        if (!::appli.isInitialized) return
        if (orphelines) {
            orphelines = NotifAuto.balayer(appli, (convs + archives).filter { !it.unread && it.mentions == 0 }.map { it.id })
        }
        if (avant.isEmpty()) return
        val apres = nonLues()
        for (id in avant) if (id !in apres && conv(id) != null) NotifAuto.retirer(appli, id)
    }

    private fun remplacerConvs(liste: List<Conv>) {
        val avant = nonLues()
        val triee = liste.sortedByDescending { it.time }
        convs.clear()
        convs.addAll(triee)
        effacerNotifsLues(avant)
        // Marked conversations (Head, favorites, pins): kept for when their service is absent.
        CacheMarques.noter(triee)
        CacheConvs.noterListes()
        // Direct share: the recent conversations, republished (batched).
        Raccourcis.noter()
        // The Head widget: names, photos and unread dots (batched); the reminders' names too.
        WidgetHead.noter()
        WidgetRappels.noter()
    }

    private fun remplacerArchives(liste: List<Conv>) {
        val avant = nonLues()
        val triee = liste.sortedByDescending { it.time }
        archives.clear()
        archives.addAll(triee)
        effacerNotifsLues(avant)
        WidgetHead.noter()
        CacheMarques.noter(triee)
        CacheConvs.noterListes()
    }

    /** A conversation, in the inbox or the archives. */
    fun conv(id: String): Conv? = convs.firstOrNull { it.id == id } ?: archives.firstOrNull { it.id == id }

    /** Archived by Jasette (`Marques.archives`): only for services that don't archive themselves. */
    fun archiveeJasette(id: String) = !Service.de(id).archiveNatif && Marques.estArchivee(id)

    /** Archived, by its service or by Jasette. */
    fun estArchivee(c: Conv) = c.archived || archives.any { it.id == c.id } || archiveeJasette(c.id)

    /** The inbox (and the Favorites and per-service views): without Jasette's archives or spam (Spam.kt). */
    val boite: List<Conv> get() = convs.filter { !archiveeJasette(it.id) && !Marques.estPrivee(it.id) && !Marques.estEcartee(it.id) }

    /**
     * Does the conversation go in the inbox (All view and per-service
     * views)? Always without `large`; a large space, never (§5.13).
     */
    fun dansBoite(c: Conv): Boolean =
        dansBoiteDeReception(c)

    /** What the inbox shows (All view and per-service views): [boite] filtered by [dansBoite]. */
    val inbox: List<Conv> get() = boite.filter { dansBoite(it) }

    /** The Groups tab: the large spaces (`large`), without Jasette's archives or private ones. */
    val groupes: List<Conv> get() = boite.filter { it.large }

    /** The Archives view: the services' and Jasette's, together, most recent first. */
    val toutesArchives: List<Conv>
        get() = (archives + convs.filter { archiveeJasette(it.id) }).distinctBy { it.id }
            .filter { !Marques.estPrivee(it.id) && !Marques.estEcartee(it.id) }.sortedByDescending { it.time }

    /** The Private view: the conversations of the Private list (inbox and archives), most recent first. */
    val privees: List<Conv>
        get() = (convs + archives).filter { Marques.estPrivee(it.id) }.distinctBy { it.id }.sortedByDescending { it.time }

    /**
     * A disconnected account: its conversations disappear from the list (and the
     * archives). Its marks (Head, favorites, pins) remain: they are displayed
     * from [CacheMarques].
     */
    private fun oublier(service: Service) {
        AutoClean.clear(service)
        if (convs.any { it.service == service }) remplacerConvs(convs.filter { it.service != service })
        if (archives.any { it.service == service }) remplacerArchives(archives.filter { it.service != service })
        archivesDemandees.remove(service)
        archivesRecues.remove(service)
    }

    // ---- The archives ----

    /**
     * The Archives view opens: each ready bridge receives
     * `{"cmd":"conversations","folder":"archive"}` (once; the desktop does
     * the same on the first click on the archives icon).
     */
    fun chargerArchives() {
        archivesVoulues = true
        for (s in Service.entries) if (pret(s)) demanderArchives(s)
    }

    /** A bridge becomes ready (again): if needed, it resends its archives. */
    private fun pretPourArchives(service: Service) {
        if (!archivesVoulues) return
        archivesDemandees.remove(service)
        demanderArchives(service)
    }

    private fun demanderArchives(service: Service) {
        if (archivesDemandees.put(service, true) == true) return
        commande(service, JSONObject().put("cmd", "conversations").put("folder", "archive").put("count", 100))
    }

    /** Are archives still awaited from a bridge? */
    val archivesEnAttente get() = archivesDemandees.keys.any { archivesRecues[it] != true }


    /** A bridge stopped on its own: restart it after a few seconds. */
    private fun pontFerme(service: Service) {
        if (!enMarche) return
        poserEtat(service, Etat.ARRETE)
        principal.postDelayed({
            if (enMarche && ponts[service]?.vivant() != true && service in services) lancer(service)
        }, 5000)
    }

    // ---- UI actions ----

    /**
     * Opens a conversation: its kept messages show right away,
     * and the service is queried once (since it became ready); its reply
     * is merged on screen. The loading indicator only appears if there
     * is no message to show yet.
     */
    fun ouvrir(id: String) {
        ouverte = id
        if (estSms(id)) fraiches.remove(id) else AutoClean.request(id)
        val vide = messages[id].isNullOrEmpty()
        if (id !in fraiches) {
            if (vide) chargement = id
            demanderFil(id)
        }
        // Kept messages, service not ready yet: "read" will go out when it is (filsAuPret).
        if (!vide && pret(Service.de(id))) marquerLu(id)
    }

    /** Loads the latest messages without opening or marking read (car screen, Voiture.kt). */
    fun prechargerFil(id: String) {
        if (id !in fraiches) demanderFil(id)
    }

    /** Asks the conversation again (a received photo whose file wasn't there yet). */
    fun rechargerFil(id: String) {
        fraiches.remove(id)
        demandesFil.remove(id)
        demanderFil(id)
    }

    /** Only cached downloads of channel photos. Preserve shared and outgoing files. */
    suspend fun viderPhotosCanaux() {
        // Record the boundary before yielding to file I/O. History and late
        // download replies must not repopulate the gallery after a clear.
        photosCanauxVideesLe = System.currentTimeMillis()
        appli.getSharedPreferences(PREFS_REGLAGES, Context.MODE_PRIVATE).edit()
            .putLong(CLE_VIDAGE_PHOTOS, photosCanauxVideesLe).apply()
        val canaux = groupes.mapTo(hashSetOf()) { it.id }
        val ids = hashSetOf<String>()
        val garder = hashSetOf<String>()
        for ((conv, fil) in messages) for (m in fil) for (p in m.attachments) {
            if (conv in canaux && p.estImage && !p.mediaId.startsWith("local:")) ids.add(p.mediaId)
            else garder.add(p.mediaId)
        }
        ids.removeAll(garder)
        val candidats = medias.filterKeys { it in ids }
        val partages = medias.filterKeys { it !in ids }.values.toSet()
        val effaces = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
            val racines = listOf("distant", "media/pieces").map { File(appli.filesDir, it).absolutePath + File.separator }
            (candidats.values.toSet() - partages).filterTo(hashSetOf()) { chemin ->
                runCatching {
                    val f = File(chemin)
                    racines.any { chemin.startsWith(it) && f.canonicalPath.startsWith(it) } &&
                        (!f.exists() || (f.isFile && f.delete()))
                }.getOrDefault(false)
            }
        }
        for ((id, chemin) in candidats) if (chemin in effaces && medias[id] == chemin) {
            medias.remove(id)
            ca.jasette.android.ui.oublierImage(chemin)
        }
        for (conv in canaux) if (messages[conv]?.any { m -> m.attachments.any { it.mediaId in ids } } == true) {
            CacheConvs.noterFil(conv)
        }
    }

    private fun demanderFil(id: String) {
        if (filIncompatible(id)) {
            if (chargement == id) chargement = null
            return
        }
        if (!demandesFil.add(id)) return
        commande(JSONObject().put("cmd", "messages").put("conv", id).put("count", 60))
    }

    /**
     * A service becomes ready (again): its earlier replies are no longer reliable
     * (messages may have arrived during the outage). The open conversation
     * is requested again; the others will be when opened.
     */
    private fun filsAuPret(service: Service) {
        fraiches.removeAll { Service.de(it) == service }
        demandesFil.removeAll { Service.de(it) == service }
        val o = ouverte ?: return
        if (Service.de(o) == service) ouvrir(o)
    }

    fun plusVieux(id: String) {
        val premier = messages[id]?.firstOrNull { !it.local } ?: return
        if (chargement == id) return
        chargement = id
        commande(
            JSONObject().put("cmd", "messages").put("conv", id).put("count", 60)
                .put("before", premier.id).put("before_time", premier.time),
        )
    }

    fun marquerLu(id: String) {
        val dernier = messages[id]?.lastOrNull { !it.local }
        if (dernier != null) commande(JSONObject().put("cmd", "read").put("conv", id).put("msg", dernier.id))
        // Read: a large space no longer needs my attention (§5.13).
        attention.remove(id)
        if (convs.any { it.id == id && (it.unread || it.mentions > 0) }) {
            remplacerConvs(convs.map { if (it.id == id) it.copy(unread = false, mentions = 0) else it })
        }
    }

    /**
     * « Tout marquer comme lu » (Mark all as read, §5.13): each space in [ids] is marked read
     * here right away, and receives an ordinary `read` (with `msg` if its
     * last message is known; otherwise the bridge takes the last one it knows).
     */
    fun marquerTousLus(ids: Collection<String>) {
        val lus = ids.toSet()
        if (lus.isEmpty()) return
        for (id in lus) {
            val cmd = JSONObject().put("cmd", "read").put("conv", id)
            messages[id]?.lastOrNull { !it.local }?.let { cmd.put("msg", it.id) }
            commande(cmd)
            attention.remove(id)
        }
        if (convs.any { it.id in lus && (it.unread || it.mentions > 0) }) {
            remplacerConvs(convs.map { if (it.id in lus) it.copy(unread = false, mentions = 0) else it })
        }
    }

    fun pret(service: Service) = etat(service) == Etat.PRET

    /**
     * Archives or unarchives, and shows it right away. Google and WhatsApp: through
     * their bridge (the phone will confirm with a new "conversation"); the
     * others: through Jasette's archives (`Marques.archives`, shared by the
     * server). « Annuler » (Undo) simply calls the reverse.
     */
    fun archiver(id: String, archiver: Boolean) {
        if (!Service.de(id).archiveNatif) {
            Marques.archiver(id, archiver)
            return
        }
        commande(JSONObject().put("cmd", "archive").put("conv", id).put("archived", archiver))
        // A conversation can be in both lists (a service list
        // that arrived before the archiving was taken into account): it is
        // removed from both before being put on one side only, otherwise a later
        // gesture still thought it « archivée » in the inbox (and vice versa).
        val c = (if (archiver) convs.firstOrNull { it.id == id } else archives.firstOrNull { it.id == id })
            ?: convs.firstOrNull { it.id == id } ?: archives.firstOrNull { it.id == id } ?: return
        val autres = convs.filter { it.id != id }
        val autresArch = archives.filter { it.id != id }
        if (archiver) {
            remplacerConvs(autres)
            remplacerArchives(autresArch + c.copy(archived = true))
        } else {
            remplacerArchives(autresArch)
            remplacerConvs(autres + c.copy(archived = false))
        }
    }

    // ---- New message ----

    /**
     * The people found for « À : » (To:): (id, name). Meta ids are prefixed;
     * Google's are numbers (unprefixed, so `Service.de` gives GOOGLE).
     */
    val resultatsMeta = mutableStateListOf<Pair<String, String>>()
    /** Whose result it is (id → account), where a service has several accounts. */
    val comptesTrouves = HashMap<String, String>()
    /** The displayed number of a contact found by Google, by id. */
    val numerosContacts = mutableStateMapOf<String, String>()
    private var rechercheContacts by mutableStateOf(RechercheContacts("", emptySet()))
    val rechercheContactsEnCours get() = rechercheContacts.attente.isNotEmpty()
    private var serieContacts = 0L

    /**
     * « À : » changed: Messenger and Instagram search among friends and
     * contacts, Google among the phone's contacts (also by number),
     * WhatsApp and Signal among their contacts and groups (also by number).
     */
    fun chercherContacts(texte: String, montre: Set<Service>? = null, compteFiltre: String? = null) {
        val q = texte.trim()
        val numero = estNumero(q)
        val cibles = if (q.length < 2) emptySet() else services.filterTo(mutableSetOf()) { s ->
            pret(s) && (s.cherchePersonnes || s == Service.GOOGLE) &&
                (montre == null || s in montre) && (!numero || s.chercheNumeros)
        }
        if (q == rechercheContacts.texte && cibles == rechercheContacts.services && compteFiltre == rechercheContacts.compteFiltre) return
        val serie = ++serieContacts
        rechercheContacts = RechercheContacts(q, cibles, compteFiltre = compteFiltre)
        resultatsMeta.clear()
        numerosContacts.clear()
        if (cibles.isEmpty()) return
        principal.postDelayed({
            if (serie == serieContacts) rechercheContacts = rechercheContacts.copy(attente = emptySet())
        }, 8000)
        for (s in cibles) {
            val cmd = JSONObject().put("cmd", "search").put("text", q)
            if (compteFiltre != null && Ouverts.profils(s).isNotEmpty()) cmd.put("compte", compteFiltre)
            commande(s, cmd)
        }
    }

    /**
     * The results of a people search: each service's results
     * replace its own (like `resultats_meta`), if the query is still current.
     */
    private fun recevoirRecherche(v: JSONObject, service: Service) {
        val items = v.optJSONArray("items")
        val q = v.chaine("query")
        // For diagnosing via logcat, without names: service, length, count.
        Log.d(
            "jasette",
            "search ${service.court} : requête ${q.length} car., ${items?.length() ?: 0} résultat(s)" +
                if (q == rechercheContacts.texte) "" else " (périmée)",
        )
        if (q != rechercheContacts.texte || service !in rechercheContacts.services) return
        rechercheContacts = rechercheContacts.reponse(q, service)
        val trouves = (0 until (items?.length() ?: 0)).mapNotNull { i ->
            val o = items!!.optJSONObject(i) ?: return@mapNotNull null
            val id = o.chaine("id")
            val nom = o.chaine("name")
            if (id.isEmpty() || nom.isEmpty()) return@mapNotNull null
            if (service == Service.GOOGLE) numerosContacts[id] = o.chaine("number").ifEmpty { id }
            o.chaine("account").let { if (it.isNotEmpty()) comptesTrouves[id] = it else comptesTrouves.remove(id) }
            id to nom
        }
        val autres = resultatsMeta.filter { Service.de(it.first) != service }
        resultatsMeta.clear()
        resultatsMeta.addAll(autres + trouves.distinctBy { it.first })
    }

    // ---- Snapchat: find new friends (Snap's own user search) ----

    /** A Snapchat user found by « Trouver de nouveaux amis ». */
    data class Trouve(val id: String, val nom: String, val pseudo: String, val ami: Boolean, val demande: Boolean)

    /** The users Snap's own search gave back for [rechercheAmis]. */
    val utilisateurs = mutableStateListOf<Trouve>()

    /** The query asked to Snapchat (« » : none), and whether it was answered. */
    var rechercheAmis by mutableStateOf("")
        private set
    var rechercheAmisFinie by mutableStateOf(false)
        private set

    /** The friend requests being sent (user ids). */
    val ajoutsEnCours = mutableStateListOf<String>()

    /**
     * Searches Snapchat's users (`search_users`): only on a tap, never while
     * typing; the bridge rations it (3 to 40 characters, one every 3 s).
     */
    fun chercherUtilisateurs(texte: String) {
        val q = texte.trim()
        if (q.length < 3 || !pret(Service.SNAPCHAT)) return
        utilisateurs.clear()
        rechercheAmis = q
        rechercheAmisFinie = false
        commande(Service.SNAPCHAT, JSONObject().put("cmd", "search_users").put("text", q))
        // Never « Recherche… » forever: no answer after 25 s ends it with a word.
        android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({
            if (rechercheAmis == q && !rechercheAmisFinie) {
                rechercheAmisFinie = true
                erreur = t("Snapchat n'a pas répondu. Réessayez dans un instant.")
            }
        }, 25_000)
    }

    fun oublierUtilisateurs() {
        utilisateurs.clear()
        rechercheAmis = ""
        rechercheAmisFinie = false
    }

    private fun recevoirUtilisateurs(v: JSONObject) {
        if (v.chaine("query") != rechercheAmis) return
        val items = v.optJSONArray("items")
        utilisateurs.clear()
        for (i in 0 until (items?.length() ?: 0)) {
            val o = items!!.optJSONObject(i) ?: continue
            val id = o.chaine("id")
            if (id.isEmpty()) continue
            utilisateurs.add(Trouve(id, o.chaine("name"), o.chaine("username"), o.optBoolean("friend"), o.optBoolean("requested")))
        }
        rechercheAmisFinie = true
    }

    /** Sends a friend request to a user of the last search (`add_friend`), on a tap. */
    fun ajouterAmi(id: String) {
        if (id in ajoutsEnCours) return
        ajoutsEnCours.add(id)
        commande(Service.SNAPCHAT, JSONObject().put("cmd", "add_friend").put("number", id))
    }

    private fun recevoirAmiAjoute(v: JSONObject) {
        val id = v.chaine("user")
        ajoutsEnCours.remove(id)
        if (!v.optBoolean("ok")) return
        val i = utilisateurs.indexOfFirst { it.id == id }
        if (i >= 0) utilisateurs[i] = utilisateurs[i].copy(demande = true)
    }

    /**
     * Creates (or finds) a conversation with the `new` command: a number through
     * Google Messages, or the id of a person found on Messenger or Instagram.
     * The bridge answers with a new "conversation" with open, which opens it.
     */
    fun nouvelleConversation(service: Service, numero: String) {
        commande(service, JSONObject().put("cmd", "new").put("number", numero.removePrefix(service.prefixe)))
    }

    /**
     * Creates a group (`create_group` command, §5.6 bis of the protocol) with
     * people from a single service ([membres]: unprefixed ids). The bridge
     * answers with the conversation with open, which opens it, or with an error.
     */
    /**
     * `create_group` (§5.6 bis). [photo]: a local square JPEG; client mode
     * uploads it first (Serveur.envoyer). [mood] and [emoji] are Jasette's
     * own: put on the group as soon as the bridge opens it ([groupeAttendu]).
     */
    fun creerGroupe(service: Service, membres: List<String>, nom: String, photo: String? = null, mood: String? = null, emoji: String? = null) {
        val m = JSONArray()
        membres.forEach { m.put(it) }
        val cmd = JSONObject().put("cmd", "create_group").put("members", m).put("name", nom.trim())
        // The service sets the photo itself, or Jasette keeps it (the group card's local photo).
        val reelle = service in ChoixNouveau.PHOTO_GROUPE
        if (photo != null && reelle) cmd.put("photo", photo)
        val locale = photo.takeIf { !reelle }
        groupeAttendu = if (mood != null || emoji != null || locale != null) GroupeAttendu(service, mood, emoji, locale, System.currentTimeMillis(), membres.firstOrNull()?.let(::numeroCompte)) else null
        commande(service, cmd)
    }

    /** The mood, quick emoji and local photo chosen for a group being created (applied when it opens, within 2 minutes). */
    data class GroupeAttendu(val service: Service, val mood: String?, val emoji: String?, val photoLocale: String?, val depuis: Long, val compte: String?)

    /**
     * The group card's « Changer la photo »: the service's own (`set_group_photo`,
     * for everyone) when its bridge can, otherwise a photo Jasette keeps (`contacts_perso`
     * under the group's id, photo only). [local]: a square JPEG here. Blocking upload: call off the main thread.
     */
    fun changerPhotoGroupe(conv: Conv, local: String): Boolean {
        if (conv.service in ChoixNouveau.PHOTO_GROUPE) {
            // commande(v): the conv id loses its service prefix, like every command.
            commande(JSONObject().put("cmd", "set_group_photo").put("conv", conv.id).put("photo", local))
            return true
        }
        return poserPhotoLocaleGroupe(conv.id, local)
    }

    /** A group's photo kept by Jasette alone (uploaded to the server first, in client mode). Blocking. */
    fun poserPhotoLocaleGroupe(id: String, local: String): Boolean {
        val chemin = if (avecServeur) runCatching { televerserPhotoPerso(java.io.File(local)) }.getOrNull() ?: return false else local
        val m = ContactsPerso.poser(Marques.contactsPerso, id, "", chemin, false)
        android.os.Handler(android.os.Looper.getMainLooper()).post { Marques.changerContactsPerso(m) }
        return true
    }

    /** « Retirer la photo locale »: the service's group image again. */
    fun retirerPhotoLocaleGroupe(id: String) {
        Marques.changerContactsPerso(Marques.contactsPerso - id)
    }
    private var groupeAttendu: GroupeAttendu? = null

    // Keep the conversation until the bridge confirms deletion with "deleted".
    fun supprimer(id: String) {
        if (conv(id)?.peutSupprimer != true) return
        commande(JSONObject().put("cmd", "delete").put("conv", id))
    }

    internal fun apresEffacementSms(conv: String, ids: Set<String>, vide: Boolean) {
        if (!estSms(conv) || ponts[Service.GOOGLE] !is PontSms) return
        retirerCopies(conv, ids)
        if (vide) {
            nouvelle(JSONObject().put("ev", "deleted").put("conv", conv), Service.GOOGLE)
            appli.getSystemService(android.app.NotificationManager::class.java).cancel(PontService.idNotification(conv))
        } else rechargerFil(conv)
        commande(Service.GOOGLE, JSONObject().put("cmd", "conversations").put("count", 50))
    }

    internal fun retirerCopies(conv: String, ids: Set<String>) {
        if (ids.isEmpty() || conv.isEmpty()) return
        messages[conv]?.let { before ->
            val after = before.filter { it.local || it.id !in ids }
            if (before.size != after.size) {
                messages[conv] = after
                val dates = before.filter { !it.local && it.id in ids }.mapTo(HashSet()) { it.time }
                for (list in listOf(convs, archives)) {
                    val i = list.indexOfFirst { it.id == conv && it.time in dates }
                    if (i >= 0) {
                        list[i] = list[i].copy(preview = "")
                        CacheConvs.noterListes()
                    }
                }
                CacheConvs.noterFil(conv)
            }
        }
        RechercheMessages.forgetRemoved(conv, ids)
    }

    /**
     * Sends a text; returns the tmp_id of the local bubble (to track the send), or null if there is nothing to send.
     * [reponseA]: the id of the message replied to (`reply_to`, only where [Service.repondable]).
     */
    fun envoyer(
        conv: String, texte: String, emojiRapide: Boolean = false, reponseA: String? = null,
        destinataireReactionSms: String? = null,
    ): String? {
        if (destinataireReactionSms != null && !estSms(conv)) return null
        val t = texte.trim()
        if (t.isEmpty()) return null
        envoiSeq++
        val maintenant = System.currentTimeMillis()
        val tmp = "jasette_${maintenant}_$envoiSeq"
        val local = Msg(
            id = tmp, conv = conv, text = t, media = "", fromMe = true, sender = "", time = maintenant,
            status = "ENVOI", kind = "", tmpId = tmp, attachments = emptyList(), reactions = emptyList(),
        )
        messages[conv] = messages[conv].orEmpty() + local
        Sons.envoi(conv, emojiRapide)
        val cmd = JSONObject().put("cmd", "send").put("conv", conv).put("text", t).put("tmp_id", tmp)
        if (destinataireReactionSms != null) cmd.put("reaction_to", destinataireReactionSms)
        if (reponseA != null && Service.de(conv).repondable) cmd.put("reply_to", reponseA)
        envois[tmp] = cmd.toString()
        commande(cmd)
        return tmp
    }

    // ---- Sending files ----

    /**
     * Sends a file already copied into the app cache (`send_media`, like the
     * desktop's `envoyer_fichier`): a local « Envoi… » bubble shows it right
     * away. In client mode, the server first receives the file (`put`).
     * [texte] goes with the file (Meta bridges only; Google sends it separately).
     */
    fun envoyerFichier(
        conv: String, fichier: File, mime: String, nom: String, texte: String, vignette: String?,
        reponseA: String? = null,
    ): String {
        envoiSeq++
        val maintenant = System.currentTimeMillis()
        val tmp = "jasette_${maintenant}_$envoiSeq"
        val idLocal = "local:${fichier.path}"
        medias[idLocal] = fichier.path
        if (vignette != null) vignettes[idLocal] = vignette
        var w = 0L
        var h = 0L
        if (mime.startsWith("image/")) {
            val o = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
            android.graphics.BitmapFactory.decodeFile(fichier.path, o)
            w = o.outWidth.toLong().coerceAtLeast(0)
            h = o.outHeight.toLong().coerceAtLeast(0)
        }
        val piece = Piece(idLocal, "", mime, nom, fichier.length(), w, h)
        val local = Msg(
            id = tmp, conv = conv, text = texte, media = "", fromMe = true, sender = "", time = maintenant,
            status = "ENVOI", kind = "", tmpId = tmp, attachments = listOf(piece), reactions = emptyList(),
        )
        messages[conv] = messages[conv].orEmpty() + local
        Sons.envoi(conv, false)
        val cmd = JSONObject().put("cmd", "send_media").put("conv", conv).put("path", fichier.path)
            .put("tmp_id", tmp).put("mime", mime)
        if (texte.isNotEmpty()) cmd.put("text", texte)
        if (reponseA != null && Service.de(conv).repondable) cmd.put("reply_to", reponseA)
        // commande() strips the prefixes in place: keep an intact copy.
        envois[tmp] = cmd.toString()
        commande(cmd)
        return tmp
    }

    fun peutReessayer(tmp: String) = envois.containsKey(tmp)

    /** Resends a message or file whose send failed (same tmp_id). */
    fun reessayer(conv: String, tmp: String) {
        val cmd = envois[tmp] ?: return
        messages[conv] = messages[conv].orEmpty().map { if (it.tmpId == tmp) it.copy(status = "ENVOI") else it }
        commande(JSONObject(cmd))
    }

    // ---- Reactions ----

    /**
     * Reacts to a message (`react`), right away on screen. Picking my
     * reaction again removes it (empty emoji). A `react` error rolls back.
     */
    fun reagir(conv: String, msg: String, emoji: String) {
        if (SmsJson.threadDe(conv) != null) return // Local reactions are quoted SMS, never native reactions.
        val liste = messages[conv] ?: return
        val m = liste.firstOrNull { it.id == msg } ?: return
        if (m.local) return
        val mienne = m.reactions.firstOrNull { it.fromMe }?.emoji
        val choix = if (mienne == emoji) "" else emoji
        if (!reactionsAvant.containsKey(msg)) reactionsAvant[msg] = conv to m.reactions
        val apres = m.reactions.filter { !it.fromMe } + if (choix.isEmpty()) emptyList() else listOf(Reaction(choix, "", true))
        messages[conv] = liste.map { if (it.id == msg) it.copy(reactions = apres) else it }
        commande(JSONObject().put("cmd", "react").put("conv", conv).put("id", msg).put("emoji", choix))
    }

    /** « Modifier » one of my messages (`edit`, pont-irc/SALONS.md §7): the bridge answers with the edited `message`. */
    fun modifierMessage(conv: String, msg: String, texte: String) {
        val t = texte.trim()
        if (t.isEmpty()) return
        val m = messages[conv]?.firstOrNull { it.id == msg } ?: return
        if (!m.fromMe || m.local || m.text == t) return
        messages[conv] = messages[conv].orEmpty().map { if (it.id == msg) it.copy(text = t, edited = true) else it }
        commande(JSONObject().put("cmd", "edit").put("conv", conv).put("id", msg).put("text", t))
    }

    /** « Retirer » one of my messages (`retirer`): the bridge answers with « 🚫 Message retiré » (system "deleted"). */
    fun retirerMessage(conv: String, msg: String) {
        val m = messages[conv]?.firstOrNull { it.id == msg } ?: return
        if (!m.fromMe || m.local) return
        commande(JSONObject().put("cmd", "retirer").put("conv", conv).put("id", msg))
    }

    /** A bridge refused a reaction: the optimistic reactions roll back. */
    private fun annulerReactions() {
        for ((msg, avant) in reactionsAvant) {
            val (conv, reactions) = avant
            messages[conv]?.let { l -> messages[conv] = l.map { if (it.id == msg) it.copy(reactions = reactions) else it } }
            CacheConvs.noterFil(conv)
        }
        reactionsAvant.clear()
    }

    /**
     * Requests an attachment from the bridge. Images are only requested when they
     * appear on screen (PieceImage, Galerie): nothing for closed threads or
     * off-screen history. A failure is not re-requested on its own
     * ([aDemanderMedia]); [ouvrirPiece] retries it. [original]: full
     * resolution (otherwise Discord only gives a thumbnail).
     */
    fun telecharger(p: Piece, original: Boolean = false) {
        val id = p.mediaId
        if (!aDemanderMedia(id, medias.containsKey(id), id in demandes, echecs.containsKey(id))) return
        demandes.add(id)
        telechargements[id] = true
        val cmd = JSONObject().put("cmd", "download").put("media_id", id).put("key", p.key).put("mime", p.mime)
        if (original) cmd.put("full", true)
        commande(cmd)
    }

    /**
     * A click on an attachment that is not an image (PDF, document…), sent
     * or received: opened right away if the file is there, otherwise downloaded
     * then opened when it arrives (`media`). A failure is retried this way; a
     * vanished file (erased send copy) is requested again.
     */
    fun ouvrirPiece(p: Piece) {
        val id = p.mediaId
        if (id.isEmpty()) return
        val chemin = medias[id]
        if (chemin != null && File(chemin).isFile) {
            Fichiers.ouvrir(appli, chemin, p.mime, p.name)
            return
        }
        if (chemin != null) medias.remove(id)
        // A lost local send copy ("local:…"): nothing to ask the bridges.
        if (id.startsWith("local:")) {
            echecs[id] = true
            return
        }
        echecs.remove(id)
        ouvrirApres.add(id)
        piecesOuvertes[id] = p
        telecharger(p, original = true)
    }

    /**
     * The bridge's echo replaces a local send bubble: its videos keep the
     * thumbnail made at send time (copied under the new media_id so it
     * survives restarts) and the local file (no download of one's own video).
     */
    private fun reporterPieces(ancien: Msg, nouveau: Msg) {
        for ((n, a) in ancien.attachments.withIndex()) {
            val b = nouveau.attachments.getOrNull(n) ?: continue
            if (!a.mediaId.startsWith("local:") || b.mediaId.isEmpty() || b.mediaId.startsWith("local:")) continue
            if (!b.estVideo && !a.estVideo) continue
            val v = vignettes[a.mediaId]
            if (v != null && !vignettes.containsKey(b.mediaId)) {
                val dest = fichierVignette(b.mediaId)
                try {
                    dest.parentFile?.mkdirs()
                    File(v).copyTo(dest, overwrite = true)
                    vignettes[b.mediaId] = dest.path
                } catch (e: Exception) {
                    vignettes[b.mediaId] = v
                }
            }
            val local = medias[a.mediaId]
            if (local != null && !medias.containsKey(b.mediaId) && File(local).isFile) medias[b.mediaId] = local
        }
    }

    /** Where a video's thumbnail is kept: cache/vignettes/<sha1 of the media_id>.jpg. */
    private fun fichierVignette(id: String): File {
        val h = java.security.MessageDigest.getInstance("SHA-1").digest(id.toByteArray())
            .joinToString("") { "%02x".format(it) }
        return File(File(appli.cacheDir, "vignettes"), "$h.jpg")
    }

    /**
     * Gives a video piece its thumbnail ([vignettes]): the one kept on disk,
     * or else the first frame of the downloaded file, scaled down to 480 px
     * and saved as a jpg (off the main thread). Nothing while the file isn't here.
     */
    suspend fun assurerVignette(p: Piece) {
        val id = p.mediaId
        if (id.isEmpty() || vignettes.containsKey(id)) return
        val chemin = medias[id]
        val fait = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
            val f = fichierVignette(id)
            if (f.isFile) return@withContext f.path
            if (chemin == null || !File(chemin).isFile) return@withContext null
            if (premiereImage(chemin, f)) f.path else null
        }
        if (fait != null) vignettes[id] = fait
    }

    /** A video's first frame, at most 480 px, written to [dest] as a jpg. */
    private fun premiereImage(video: String, dest: File): Boolean {
        val r = android.media.MediaMetadataRetriever()
        return try {
            r.setDataSource(video)
            val bmp = r.getFrameAtTime(0, android.media.MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: return false
            val cote = maxOf(bmp.width, bmp.height)
            val petit = if (cote > 480) {
                val k = 480f / cote
                android.graphics.Bitmap.createScaledBitmap(bmp, (bmp.width * k).toInt().coerceAtLeast(1), (bmp.height * k).toInt().coerceAtLeast(1), true)
            } else bmp
            dest.parentFile?.mkdirs()
            val tmp = File(dest.path + ".part")
            tmp.outputStream().use { petit.compress(android.graphics.Bitmap.CompressFormat.JPEG, 80, it) }
            tmp.renameTo(dest)
        } catch (e: Exception) {
            false
        } finally {
            try { r.release() } catch (e: Exception) {}
        }
    }

    /** The attachments requested by [ouvrirPiece] (their type and name, for the Intent). */
    private val piecesOuvertes = HashMap<String, Piece>()

    private fun ouvrirFichier(id: String, chemin: String) {
        val p = piecesOuvertes.remove(id)
        Fichiers.ouvrir(appli, chemin, p?.mime.orEmpty(), p?.name.orEmpty())
    }

    val versionAndroid get() = Build.VERSION.SDK_INT

    private const val PREFS_REGLAGES = "reglages"
    private const val CLE_SMS = "google_sms"
    private const val CLE_VIDAGE_PHOTOS = "photos_canaux_videes_le"
}

/**
 * A member of a group's mosaic (`avatars_groupe`): name, color
 * "#rrggbb" (empty: the default one) and photo (null: initials).
 */
data class MembreMosaique(val nom: String, val couleur: String, val photo: String?) {
    fun json(): org.json.JSONObject = org.json.JSONObject().put("name", nom).put("color", couleur).put("path", photo.orEmpty())

    companion object {
        /** The members of a `members` array (four at most). */
        fun liste(a: org.json.JSONArray?): List<MembreMosaique> {
            if (a == null) return emptyList()
            return (0 until a.length()).mapNotNull { a.optJSONObject(it) }.map { m ->
                MembreMosaique(m.optString("name"), m.optString("color"), m.optString("path").ifEmpty { null })
            }.take(4)
        }
    }
}

/**
 * The signed-in account with its server: the `account` event's `address`,
 * otherwise (older server) an `id` that is itself an address: « @moi:matrix.org »,
 * « @moi@mastodon.social », « moi@jabber.org ». Other ids are only numbers.
 */
fun adresseCompte(address: String, id: String): String? =
    address.trim().ifEmpty { id.trim().takeIf { '@' in it } ?: "" }.ifEmpty { null }

/** « Nom · adresse », or the address alone when it already says the name. */
fun ligneCompte(nom: String?, adresse: String?): String? = when {
    adresse == null -> nom
    nom == null || adresse.contains(nom, ignoreCase = true) -> adresse
    else -> "$nom · $adresse"
}
