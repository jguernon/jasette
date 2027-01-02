// Jasette iOS — the app state: the server connections, the conversations,
// the messages and the marks (like Android's Depot.kt, much smaller).
// The main server, plus the extra servers (« Autres serveurs »): each
// service is served by one connection only (Routage.swift).

import Foundation
import Observation
import UIKit

enum EtatLien: Equatable {
    case aucun, connexion, reconnexion, branche
}

@MainActor
@Observable
final class Depot {
    var appel: AppelIntegre?
    // MARK: The server

    private(set) var config: ConfigServeur?
    private(set) var etatLien: EtatLien = .aucun
    /// The last connection error (refused, certificate changed, unreachable).
    private(set) var erreurLien: String?
    /// An error from a service to show for a moment (send refused…).
    var erreur: String?
    /// The services offered by the main server (`auth ok`).
    private(set) var servicesPrincipal: [String] = []
    /// The services shown: the main server's, plus those routed to an extra server.
    var services: [String] { Routage.services(principal: servicesPrincipal, supps: supps) }
    /// Each service's state (`state`: ready, connecting, unpaired…).
    private(set) var etats: [String: String] = [:]
    /// Each service's account (`account`).
    private(set) var comptes: [String: String] = [:]
    /// Who is signed in, and on which server (« @moi:matrix.org »), where a service has several.
    private(set) var adressesComptes: [String: String] = [:]
    /// The known accounts of the services that may have several. Absent: a server from before.
    private(set) var comptesServices: [String: [CompteServ]] = [:]
    /// Goes up at each `paired`: the form that adds an account closes.
    private(set) var liaisonsReussies: [String: Int] = [:]
    var cibleConnexion: [String: String] = [:]

    func profils(_ s: Service) -> [String?] {
        guard let l = comptesServices[s.cle], l.count > 1 else { return [nil] }
        return l.map { $0.id }
    }

    func rang(_ s: Service, _ id: String?) -> Int? {
        guard let id, let l = comptesServices[s.cle], l.count > 1,
              let i = l.firstIndex(where: { $0.id == id }) else { return nil }
        return i + 1
    }

    func titreProfil(_ s: Service, _ id: String?, _ titre: String) -> String {
        rang(s, id).map { "\(titre) (\($0))" } ?? titre
    }

    func titreFil(_ c: Conv) -> String {
        titreProfil(c.service, profilFil(c.id), c.titreService)
    }

    /// The accounts that can write: nil alone when there is nothing to choose.
    func comptesPour(_ s: Service) -> [CompteServ?] {
        let l = (comptesServices[s.cle] ?? []).filter { $0.etat != "unpaired" }
        return l.isEmpty ? [nil] : l.map { Optional($0) }
    }

    func deconnecterCompte(_ s: Service, _ id: String) { commande(s, ["cmd": "unpair", "compte": id]) }

    /// The account for the settings: « Nom · adresse », or the address alone
    /// when it already says the name; nil when unknown.
    func compteAffiche(_ svc: String) -> String? {
        if let l = comptesServices[svc], l.count > 1 { return "\(l.count) \(t("comptes"))" }
        guard let a = adressesComptes[svc] else {
            let nom = comptes[svc]
            if svc == Service.claude.cle && nom == "Claude" { return nil }
            return nom
        }
        guard let nom = comptes[svc], a.range(of: nom, options: .caseInsensitive) == nil else { return a }
        return "\(nom) · \(a)"
    }
    @ObservationIgnored private var connexion: ConnexionServeur?

    // MARK: The extra servers

    /// Their metadata (name, advertised services, routes), in display order.
    private(set) var supps: [MetaServeur] = []
    /// Their credentials (Keychain), by id.
    private(set) var configsSupp: [String: ConfigServeur] = [:]
    private(set) var etatsSupp: [String: EtatLien] = [:]
    private(set) var erreursSupp: [String: String] = [:]
    @ObservationIgnored private var connexionsSupp: [String: ConnexionServeur] = [:]

    // MARK: The data

    private(set) var convs: [Service: [Conv]] = [:]
    private(set) var avatars: [String: String] = [:]
    /// The mosaic of a group without its own image (`avatars_groupe`, §5.13): its first members (2 to 4).
    private(set) var mosaiques: [String: [MembreMosaique]] = [:]
    var requeteMessages = ""
    var trouvesMessages: [ResultatMessage] = []
    var cibleRecherche: (id: ResultatMessage.Cle, texte: String)?
    private(set) var messages: [String: [Msg]] = [:]
    private(set) var autoClean: [String: AutoCleanState] = [:]
    var autoCleanErrors: [String: String] = [:]
    var suppressionService: Conv?
    var autoCleanPending: [String: UUID] = [:]
    private(set) var plusAnciens: [String: Bool] = [:]
    /// The conversation whose messages we are waiting for (loading indicator).
    private(set) var chargement: String?
    /// The received attachments: media_id → server path; and the failed ones.
    private(set) var medias: [String: String] = [:]
    private(set) var echecsMedias: Set<String> = []
    @ObservationIgnored private var demandesMedias: Set<String> = []
    /// The thumbnails of the files being sent from here (`local:` media ids, Envoi.swift).
    var vignettesLocales: [String: UIImage] = [:]
    /// The files being sent from here (a voice message played before it is confirmed): local media_id → file.
    @ObservationIgnored var fichiersLocaux: [String: URL] = [:]
    /// The sends not yet confirmed, to try again after a failure (Android's `envois`): tmp_id → command.
    @ObservationIgnored private var envois: [String: [String: Any]] = [:]
    /// The same for files: uploaded again, then sent.
    @ObservationIgnored var envoisFichiers: [String: EnvoiFichier] = [:]

    // MARK: The marks (§5.5, Marques.swift)

    /// What is shown: the server's marks plus the changes made here not yet confirmed.
    var marques = Marques()
    var marquesRecues = false
    @ObservationIgnored var marquesServeur = Marques()
    @ObservationIgnored var versionMarques: Int64 = 0
    @ObservationIgnored var enVolMarques: (id: Int, ops: [OpMarque])?
    @ObservationIgnored var attenteMarques: [OpMarque] = []
    @ObservationIgnored var idMarques = 0

    // MARK: Me: my photo on each service (`avatar_moi`), my « Quoi de neuf ? » notes (§5.12, Notes.swift)

    var avatarsMoi: [Service: String] = [:]
    /// My avatar's choice on this device (Android's `avatar_source`): a service key, « fichier » or « initiale »; empty: not chosen yet.
    var avatarSource: String = UserDefaults.standard.string(forKey: "avatarSource") ?? "" {
        didSet { UserDefaults.standard.set(avatarSource, forKey: "avatarSource") }
    }
    /// « Choisir une image… »: its copy in the app's files (name only).
    var avatarFichier: String? = UserDefaults.standard.string(forKey: "avatarFichier") {
        didSet { UserDefaults.standard.set(avatarFichier, forKey: "avatarFichier") }
    }
    /// The Instagram audience of my notes (0 mutual followers, 1 close friends), kept on this device.
    var audienceNotes: Int = UserDefaults.standard.integer(forKey: "notesAudience") {
        didSet { UserDefaults.standard.set(audienceNotes, forKey: "notesAudience") }
    }
    var notesMoi: [Service: NoteMoi] = [:]
    /// The contacts' Instagram notes (`notes`), by conversation, when `notes_contacts` is on.
    var notesContacts: [String: NoteContact] = [:]
    /// The last publication's result per service (in progress, ✓ or the error).
    var resultatsNotes: [Service: ResultatNote] = [:]
    @ObservationIgnored var attentesNotes: [Service: String] = [:]
    @ObservationIgnored var seqNotes = 0
    @ObservationIgnored var derniereListeNotes: Int64 = 0

    // MARK: Contacts' stories (§5.15, Stories.swift); presence and « typing » (§5.10, §5.11, Presence.swift)

    /// The stories received, by service then by conversation (prefixed id).
    var storiesParService: [Service: [String: Story]] = [:]
    /// Why a service gives none (`indispo`), under the setting.
    var storiesIndispo: [Service: String] = [:]
    var presences: [String: Presence] = [:]
    var ecrits: [String: Ecrit] = [:]

    /// The marked conversations' cards (CacheMarques.swift), for those not loaded.
    @ObservationIgnored var cartesMarquees: [String: Conv] = [:]
    @ObservationIgnored var avatarsMarques: [String: String] = [:]
    @ObservationIgnored var cartesPrevues = false

    /// A conversation to open in place of the current one (a card's line).
    var aOuvrir: String?
    /// « Rechercher » / « Médias » chosen in a list's menu: done by the thread once open (id, action).
    var actionFil: (id: String, action: String)?

    // MARK: The services' archives (`folder: archive`), asked when the Archives view opens

    private(set) var archivesServices: [Service: [Conv]] = [:]
    @ObservationIgnored private var archivesVoulues = false
    @ObservationIgnored private var archivesDemandees: Set<Service> = []
    private(set) var archivesRecues: Set<Service> = []

    // MARK: Deadlines (§10 bis), from the main server

    /// The near or past deadlines, by conversation (soonest first); empty
    /// when the continuity is off. A ✨ on the conversation's avatar.
    private(set) var echeances: [String: [Echeance]] = [:]
    /// « Continuité de conversation »: the AI's points, the group summaries (Continuite.swift).
    @ObservationIgnored let continuite = Continuite()
    /// « Nouveau message »: the people search and what waits for the bridge (Nouveau.swift).
    @ObservationIgnored let recherche = RechercheContacts()

    /// The services unchecked in Réglages > Comptes > « Dans la boîte de réception » (on this device, like Android's ServicesCaches).
    var servicesCaches: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "services_caches") ?? []) {
        didSet { UserDefaults.standard.set(Array(servicesCaches).sorted(), forKey: "services_caches") }
    }
    /// Link previews read by the server (nil inside: none), and the addresses already asked.
    var apercusLiens: [String: ApercuLien?] = [:]
    @ObservationIgnored var apercusDemandes: Set<String> = []
    /// The open conversation and the app in the foreground.
    var ouverte: String?
    private(set) var premierPlan = false
    @ObservationIgnored private var envoiSeq = 0
    /// The background grace period's task (Notifs.swift).
    @ObservationIgnored private var sursis: UIBackgroundTaskIdentifier = .invalid
    /// The latest grace period (an older one's timer does nothing).
    @ObservationIgnored private var sursisNo = 0

    // MARK: Service accounts and channels (open-protocol services)

    /// A login error to show in the service's form (`error` where login, login_code…).
    private(set) var erreursConnexion: [String: String] = [:]
    /// A login sent, waiting for its answer.
    private(set) var connexionsEnCours: Set<String> = []
    /// Mastodon: the authorization page to open (`login_step` oauth).
    private(set) var urlsOAuth: [String: String] = [:]
    /// IRC: the account's networks (`reseaux`).
    private(set) var reseauxIRC: [ReseauIRC] = []
    /// Snapchat (experimental): its stop state, if any (Snapchat.swift).
    private(set) var blocageSnap: BlocageSnap?
    /// Linking by QR code (`qr`: WhatsApp, Signal, Telegram, Discord), the code to type in WhatsApp (`pair_code`),
    /// Telegram's application set (`api`) and step (`login_step`), Discord's scanned QR (`qr_scanned`): ConnexionServices.swift.
    var qrs: [String: String] = [:]
    var codesAssociation: [String: String] = [:]
    var apiTelegram: Bool?
    var etapeTelegram: EtapeTelegram?
    var qrLuDiscord: String?
    /// Matrix: the recovery key is needed (`chiffrement` needs_key).
    private(set) var cleManquante = false
    /// Matrix: the answer to `cle_recuperation` (nil: none yet; "" success).
    private(set) var resultatCle: String?
    /// The open « Découvrir » sheet.
    private(set) var decouverte: Decouverte?
    @ObservationIgnored private var reqSeq = 0
    /// `quitter_salon` sent from the list (not from the sheet): req → conv.
    @ObservationIgnored private var quittesListe: [String: String] = [:]

    init() {
        config = Trousseau.lire()
        continuite.depot = self
        if config != nil { (cartesMarquees, avatarsMarques) = CacheMarques.lire() }
        for m in CarnetServeurs.lire() {
            if let c = Trousseau.lire(compte: m.compte) {
                supps.append(m)
                configsSupp[m.id] = c
            }
        }
    }

    // MARK: - Pairing and connection

    func jumele(_ c: ConfigServeur) {
        Trousseau.garder(c)
        config = c
        brancher()
    }

    /// « Ne plus utiliser ce serveur » (Stop using this server): everything is forgotten here (the server keeps its services).
    /// The extra servers are forgotten too.
    func oublierServeur() {
        connexion?.arreter()
        connexion = nil
        if let c = config {
            try? FileManager.default.removeItem(at: ConnexionServeur(config: c, surNouvelle: { _ in }).cache)
        }
        Trousseau.garder(nil)
        for m in supps { oublierIdentifiants(m) }
        supps = []
        CarnetServeurs.garder([])
        configsSupp = [:]
        etatsSupp = [:]
        erreursSupp = [:]
        config = nil
        etatLien = .aucun
        erreurLien = nil
        servicesPrincipal = []
        etats = [:]
        comptes = [:]
        adressesComptes = [:]
        comptesServices = [:]
        cibleConnexion = [:]
        convs = [:]
        avatars = [:]
        mosaiques = [:]
        avatarsMoi = [:]
        notesMoi = [:]
        notesContacts = [:]
        resultatsNotes = [:]
        attentesNotes = [:]
        storiesParService = [:]
        storiesIndispo = [:]
        cartesMarquees = [:]
        avatarsMarques = [:]
        CacheMarques.effacer()
        presences = [:]
        ecrits = [:]
        requeteMessages = ""
        trouvesMessages = []
        cibleRecherche = nil
        messages = [:]
        medias = [:]
        echecsMedias = []
        demandesMedias = []
        autoClean.removeAll()
        autoCleanErrors.removeAll()
        suppressionService = nil
        autoCleanPending.removeAll()
        marques = Marques()
        marquesServeur = Marques()
        versionMarques = 0
        enVolMarques = nil
        attenteMarques = []
        marquesRecues = false
        archivesServices = [:]
        archivesVoulues = false
        archivesDemandees = []
        archivesRecues = []
        echeances = [:]
        continuite.oublier()
        ouverte = nil
        erreursConnexion = [:]
        connexionsEnCours = []
        urlsOAuth = [:]
        reseauxIRC = []
        cleManquante = false
        resultatCle = nil
        decouverte = nil
        qrs = [:]
        codesAssociation = [:]
        apiTelegram = nil
        etapeTelegram = nil
        qrLuDiscord = nil
    }

    /// The app comes to the foreground (connect) or leaves it: with notifications on (Notifs.swift),
    /// the connection stays about 25 s more (a background task) so a reply right after leaving is announced.
    /// Then it is closed properly: the server pushes (APNs, Push.swift) only to a device not connected,
    /// and sees a connection that just vanished only after 90 s.
    func passerPremierPlan(_ oui: Bool) {
        premierPlan = oui
        if oui {
            sursisNo += 1
            finSursis()
            brancher()
            if let o = ouverte { Notifs.partage.effacer(o) }
            Notifs.partage.remettreBadge()
        } else if connexion != nil || !connexionsSupp.isEmpty {
            guard sursis == .invalid else { return }
            sursisNo += 1
            let no = sursisNo
            sursis = UIApplication.shared.beginBackgroundTask(withName: "jasette-sursis") { [weak self] in
                // iOS ends the time given: close now, and give the task back at once.
                MainActor.assumeIsolated { self?.finSursis(debrancher: true, attendre: false) }
            }
            let secondes: UInt64 = Notifs.partage.actives ? 25 : 0
            Task {
                if secondes > 0 { try? await Task.sleep(nanoseconds: secondes * 1_000_000_000) }
                // Back in the foreground meanwhile (or left again: a newer grace period counts).
                guard no == sursisNo, !premierPlan else { return }
                finSursis(debrancher: true)
            }
        } else {
            debrancher()
        }
    }

    /**
     * Ends the background grace period ([debrancher]: and closes the
     * connections). NWConnection.cancel() closes gracefully (TLS
     * close_notify, then FIN) on its own queue: with [attendre], the
     * background task is kept one more second so that it is written before
     * iOS suspends the app, and the server knows at once this device is gone.
     */
    private func finSursis(debrancher fermer: Bool = false, attendre: Bool = true) {
        let tache = sursis
        sursis = .invalid
        if fermer && !premierPlan { debrancher() }
        guard tache != .invalid else { return }
        if fermer && attendre {
            Task {
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                UIApplication.shared.endBackgroundTask(tache)
            }
        } else {
            UIApplication.shared.endBackgroundTask(tache)
        }
    }

    /// One connection per server, each reconnecting on its own.
    private func brancher() {
        guard let c = config, premierPlan else { return }
        // A new APNs token, or notifications turned off: told to the connected servers at once.
        Push.partage.surChangement = { [weak self] in self?.envoyerPush() }
        if connexion == nil {
            connexion = ConnexionServeur(config: c) { [weak self] n in self?.recevoir(n) }
        }
        connexion?.demarrer()
        for m in supps {
            guard let cs = configsSupp[m.id] else { continue }
            let id = m.id
            if connexionsSupp[id] == nil {
                connexionsSupp[id] = ConnexionServeur(config: cs) { [weak self] n in self?.recevoirSupp(n, id) }
            }
            connexionsSupp[id]?.demarrer()
        }
    }

    /// The `apns` frame to every connected server (the others get it after `auth`).
    private func envoyerPush() {
        guard let f = Push.partage.trame() else { return }
        _ = connexion?.envoyerDirect(["apns": f])
        for cx in connexionsSupp.values { _ = cx.envoyerDirect(["apns": f]) }
    }

    private func debrancher() {
        connexion?.arreter()
        connexion = nil
        if config != nil { etatLien = .aucun }
        for cx in connexionsSupp.values { cx.arreter() }
        connexionsSupp = [:]
        for m in supps { etatsSupp[m.id] = .aucun }
    }

    private func connexion(_ src: Source) -> ConnexionServeur? {
        switch src {
        case .principal: return connexion
        case .supp(let id): return connexionsSupp[id]
        }
    }

    /// [distant]: a path tagged by Routage.etiqueter (avatars, media).
    func fichierLocal(_ distant: String) async -> URL? {
        let (src, chemin) = Routage.detacher(distant)
        guard let cx = connexion(src) else { return nil }
        return await cx.fichierLocal(chemin)
    }

    // MARK: - The extra servers

    /// The connection serving [s].
    func source(_ s: Service) -> Source { Routage.source(s.cle, supps: supps) }

    /// The extra server already paired with this fingerprint (or the main one).
    func dejaJumele(empreinte: String) -> Bool {
        config?.empreinte == empreinte || configsSupp.values.contains { $0.empreinte == empreinte }
    }

    /// A newly paired extra server; its routes are chosen at its first connection.
    func ajouterServeur(_ c: ConfigServeur) {
        let id = UUID().uuidString
        let m = MetaServeur(id: id, nom: (try? hotePort(c.adresse).0) ?? c.adresse, offerts: nil, routes: [], nouveau: true)
        guard Trousseau.garder(c, compte: m.compte) else {
            erreur = t("Impossible d'enregistrer ce serveur dans le trousseau.")
            return
        }
        configsSupp[id] = c
        changerSupps { $0.append(m) }
        brancher()
    }

    /// « Retirer ce serveur »: its services go back to the main server (if it offers them).
    func retirerServeur(_ id: String) {
        guard let m = supps.first(where: { $0.id == id }) else { return }
        oublierIdentifiants(m)
        configsSupp[id] = nil
        etatsSupp[id] = nil
        erreursSupp[id] = nil
        changerSupps { $0.removeAll { $0.id == id } }
    }

    /// « Utiliser ce serveur pour : » [s].
    func router(_ s: Service, vers id: String, _ actif: Bool) {
        changerSupps { $0 = Routage.basculer(s.cle, serveur: id, actif: actif, supps: $0) }
    }

    /// Stops an extra server's connection and forgets its credentials and file cache.
    private func oublierIdentifiants(_ m: MetaServeur) {
        connexionsSupp[m.id]?.arreter()
        connexionsSupp[m.id] = nil
        if let c = configsSupp[m.id] {
            try? FileManager.default.removeItem(at: ConnexionServeur(config: c, surNouvelle: { _ in }).cache)
        }
        Trousseau.garder(nil, compte: m.compte)
    }

    /**
     * Changes the extra servers' metadata and saves it. A service that
     * moves to another connection loses what the old one gave, and the
     * new one is asked to replay it (§5.2 `rejouer`).
     */
    private func changerSupps(_ f: (inout [MetaServeur]) -> Void) {
        let avant = supps
        var apres = supps
        f(&apres)
        if etatLien == .branche { apres = Routage.initialiser(apres, principal: servicesPrincipal) }
        guard apres != avant else { return }
        supps = apres
        CarnetServeurs.garder(apres)
        for cle in Routage.deplaces(avant: avant, apres: apres) {
            guard let s = Service(rawValue: cle) else { continue }
            oublierService(s)
            let src = source(s)
            if src != .principal || servicesPrincipal.contains(cle) {
                connexion(src)?.rejouer(cle)
                if let o = ouverte, Service.de(o) == s { demanderFil(o); requestAutoClean(o) }
            }
        }
    }

    /// Forgets what a service's former connection gave (its ids and paths are no longer valid).
    private func oublierService(_ s: Service) {
        let cle = s.cle
        convs[s] = nil
        archivesServices[s] = nil
        archivesDemandees.remove(s)
        archivesRecues.remove(s)
        etats[cle] = nil
        comptes[cle] = nil
        adressesComptes[cle] = nil
        let du = { (id: String) in Service.de(id) == s }
        autoClean = autoClean.filter { !du($0.key) }
        autoCleanErrors = autoCleanErrors.filter { !du($0.key) }
        autoCleanPending = autoCleanPending.filter { !du($0.key) }
        messages = messages.filter { !du($0.key) }
        plusAnciens = plusAnciens.filter { !du($0.key) }
        avatars = avatars.filter { !du($0.key) }
        mosaiques = mosaiques.filter { !du($0.key) }
        oublierMoi(s)
        oublierStories(s)
        oublierPresences(s)
        medias = medias.filter { !du($0.key) }
        echecsMedias = echecsMedias.filter { !du($0) }
        demandesMedias = demandesMedias.filter { !du($0) }
        if let c = chargement, du(c) { chargement = nil }
        erreursConnexion[cle] = nil
        connexionsEnCours.remove(cle)
        urlsOAuth[cle] = nil
        if s == .irc { reseauxIRC = [] }
        if s == .matrix { cleManquante = false; resultatCle = nil }
        if s == .telegram { apiTelegram = nil }
        finLiaison(s)
    }

    // MARK: - Events from the server

    private func recevoir(_ n: ConnexionServeur.Nouvelle) {
        switch n {
        case .cherche(let premiere):
            etatLien = premiere ? .connexion : .reconnexion
        case .branche(let s):
            etatLien = .branche
            erreurLien = nil
            servicesPrincipal = s
            // The new extra servers waited for the main server's services to choose their routes.
            changerSupps { _ in }
            // Threads already loaded may have missed messages: the open conversation is requested again.
            if let o = ouverte, source(Service.de(o)) == .principal { demanderFil(o); requestAutoClean(o) }
            // The deadlines are asked once per connection; then broadcast when they change.
            connexion?.contexte(["action": "echeances"])
            // The APNs token, at every connection (PROTOCOLE.md §11.1; nothing without a token).
            if let f = Push.partage.trame() { _ = connexion?.envoyerDirect(["apns": f]) }
        case .apns(let a):
            Push.partage.reponse(a)
        case .erreur(let texte):
            erreurLien = texte
        case .coupe:
            etatLien = .reconnexion
            marquesCoupees()
        case .marques(let m):
            recevoirMarques(m)
        case .contexte(let c):
            recevoirContexte(c)
        case .evenement(let svc, let ev):
            // A service routed to an extra server: the main server's events are ignored.
            guard let s = Service(rawValue: svc), source(s) == .principal else { return }
            recevoirEvenement(s.prefixer(ev), service: s, depuis: .principal)
        }
    }

    /// An extra server's news. Its marks are ignored: they live on the main server only.
    private func recevoirSupp(_ n: ConnexionServeur.Nouvelle, _ id: String) {
        guard supps.contains(where: { $0.id == id }) else { return }
        switch n {
        case .cherche(let premiere):
            etatsSupp[id] = premiere ? .connexion : .reconnexion
        case .branche(let s):
            etatsSupp[id] = .branche
            erreursSupp[id] = nil
            changerSupps { l in
                if let i = l.firstIndex(where: { $0.id == id }) { l[i].offerts = s }
            }
            if let o = ouverte, source(Service.de(o)) == .supp(id) { demanderFil(o); requestAutoClean(o) }
            // Its services' messages are pushed by it: it gets the token too (its answer is not shown).
            if let f = Push.partage.trame() { _ = connexionsSupp[id]?.envoyerDirect(["apns": f]) }
        case .erreur(let texte):
            erreursSupp[id] = texte
        case .coupe:
            etatsSupp[id] = .reconnexion
        case .marques, .contexte, .apns:
            break
        case .evenement(let svc, let ev):
            guard let s = Service(rawValue: svc), source(s) == .supp(id) else { return }
            recevoirEvenement(s.prefixer(ev), service: s, depuis: .supp(id))
        }
    }

    /// A `contexte` frame not waited for: the deadlines (the broadcast, or the reply after connecting).
    private func recevoirContexte(_ c: [String: Any]) {
        guard c.chaine("action") == "echeances" else { return }
        if c["actif"] != nil { continuite.actif = c.booleen("actif") }
        // An error (an older server) leaves the list as it was, unless off.
        guard c.chaine("erreur").isEmpty || continuite.actif == false else { return }
        var l: [String: [Echeance]] = [:]
        if c.booleen("actif") {
            for e in c.objets("echeances") {
                let conv = e.chaine("conv")
                guard !conv.isEmpty else { continue }
                l[conv, default: []].append(Echeance(
                    texte: e.chaine("texte"), genre: e.chaine("genre"), echeance: e.chaine("echeance"),
                    quand: e.entier("quand"), retard: e.booleen("retard")))
            }
        }
        echeances = l
    }

    /// A point marked (done, later): its ✨ goes at once (the server broadcasts the new list to every device).
    func retirerEcheance(_ conv: String, _ texte: String) {
        guard var l = echeances[conv], l.contains(where: { $0.texte == texte }) else { return }
        l.removeAll { $0.texte == texte }
        echeances[conv] = l.isEmpty ? nil : l
    }

    /// Connected to the main server right now (the continuity lives there).
    var brancheServeur: Bool { connexion != nil && etatLien == .branche }
    /// Paired with a main server (connected or not).
    var estJumele: Bool { config != nil }

    /**
     * Réglages > Apparence > « Aperçus des liens »: the preview the server read for
     * [url] (§5.9), asked once per address and run (nil: not yet, or none).
     */
    func apercuLien(_ url: String) -> ApercuLien? {
        if let r = apercusLiens[url] { return r }
        guard Apparence.partagee.apercus, !apercusDemandes.contains(url), let cx = connexion, etatLien == .branche else { return nil }
        apercusDemandes.insert(url)
        Task {
            if let o = await cx.demanderApercu(url), var a = ApercuLien(o) {
                if a.image.hasPrefix("/") { a.image = Routage.etiqueter(a.image, .principal) }
                apercusLiens[url] = a
            } else {
                apercusLiens[url] = .some(nil)
            }
        }
        return nil
    }

    func assistantsMcp() async -> [String]? {
        guard brancheServeur, let cx = connexion else { return nil }
        return try? await cx.assistantsMcp()
    }

    /// A `contexte` request to the main server (§10), its reply as is.
    func commandeContexte(_ requete: [String: Any], secondes: Double, partiel: ((String) -> Void)? = nil) async throws -> [String: Any] {
        guard let cx = connexion else { throw ErreurLien(texte: t("Pas de connexion au serveur Jasette.")) }
        return try await cx.commandeContexte(requete, secondes: secondes, partiel: partiel)
    }

    /// The ✨ of a conversation: nil without a near deadline, true when one is past.
    func etincelle(_ id: String) -> Bool? {
        guard let l = echeances[id], !l.isEmpty else { return nil }
        return l.contains { $0.retard }
    }

    private func recevoirEvenement(_ v: [String: Any], service: Service, depuis src: Source) {
        let svc = service.cle
        var v = v
        if service == .snapchat {
            // Its bilingual texts in the UI language; the media placeholder too.
            if v.chaine("ev") == "error", !v.chaine("text").isEmpty { v["text"] = Snapchat.moitie(v.chaine("text")) }
            if ["message", "messages", "conversation", "conversations"].contains(v.chaine("ev")) {
                v = Snapchat.traduire(v) as? [String: Any] ?? v
            }
        }
        switch v.chaine("ev") {
        case "state" where service == .snapchat && Snapchat.etatsArret.contains(v.chaine("state")):
            // Stopped (locked, log in again, unavailable): conversations kept, never retried.
            etats[svc] = v.chaine("state")
            blocageSnap = BlocageSnap(etat: v.chaine("state"), raison: v.chaine("reason"), texte: v.chaine("text"))
        case "state":
            if service == .snapchat { blocageSnap = nil }
            let avant = etats[svc]
            let apres = v.chaine("state")
            etats[svc] = apres
            // The bridge no longer listens: its presence is worthless.
            if apres != "ready" { oublierPresences(service) }
            if apres == "ready" && avant != "ready" {
                if service == .claude {
                    let anciens = UserDefaults.standard.stringArray(forKey: "contactsIA") ?? []
                    for a in NouveauView.Assistant.allCases where anciens.contains(a.rawValue) {
                        commande(.claude, ["cmd":"assistant_add", "conv":a.cle])
                    }
                }
                // The server replays its kept list; we request it again anyway (read-only).
                commande(service, ["cmd": "conversations", "count": 50])
                if archivesVoulues {
                    archivesDemandees.remove(service)
                    demanderArchives(service)
                }
                if let o = ouverte, Service.de(o) == service { demanderFil(o) }
            }
            if apres == "unpaired" {
                convs[service] = nil
                archivesServices[service] = nil
                comptes[svc] = nil
                adressesComptes[svc] = nil
                oublierMoi(service)
                oublierStories(service)
                if service == .matrix { cleManquante = false }
            }
            if apres == "ready" || apres == "unpaired" {
                connexionsEnCours.remove(svc)
                urlsOAuth[svc] = nil
                finLiaison(service)
            }
        case "comptes":
            let avant = comptesServices[svc] ?? []
            var vus = Set<String>()
            let nouveaux = v.objets("items").map { CompteServ($0, service) }
                .filter { (Int($0.id) ?? 0) > 0 && vus.insert($0.id).inserted }
            comptesServices[svc] = nouveaux
            if service == .messenger, let cible = cibleConnexion[svc],
               nouveaux.contains(where: { c in
                   c.etat == "ready" && (cible == "nouveau" || c.id == cible)
                     && !avant.contains(where: { $0.id == c.id && (cible == "nouveau" || $0.etat == "ready") })
               }) {
                liaisonsReussies[svc, default: 0] += 1
                connexionsEnCours.remove(svc)
                erreursConnexion[svc] = nil
                commande(service, ["cmd": "conversations", "count": 50])
            }
        case "paired", "compte_connecte":
            liaisonsReussies[svc, default: 0] += 1
            if v.chaine("ev") == "compte_connecte" { commande(service, ["cmd": "conversations", "count": 50]) }
            connexionsEnCours.remove(svc)
            erreursConnexion[svc] = nil
            urlsOAuth[svc] = nil
            finLiaison(service)
        case "login_step":
            connexionsEnCours.remove(svc)
            if v.chaine("step") == "oauth" {
                let url = v.chaine("url")
                if !url.isEmpty { urlsOAuth[svc] = url }
            } else if service == .telegram {
                etapeTelegram = EtapeTelegram(etape: v.chaine("step"), via: v.chaine("via"), indice: v.chaine("hint"), encore: v.booleen("retry"))
            }
        case "qr":
            let code = v.chaine("code").isEmpty ? v.chaine("data") : v.chaine("code")
            if !code.isEmpty { qrs[svc] = code }
        case "pair_code":
            if !v.chaine("code").isEmpty {
                codesAssociation[svc] = v.chaine("code")
                qrs[svc] = nil
            }
        case "qr_scanned":
            if service == .discord { qrLuDiscord = v.chaine("name") }
        case "api":
            if service == .telegram { apiTelegram = v.booleen("set") }
        case "reseaux":
            if service == .irc { reseauxIRC = v.objets("items").map(ReseauIRC.init) }
        case "chiffrement":
            if service == .matrix { cleManquante = v.booleen("needs_key") }
        case "cle_recuperation":
            if service == .matrix {
                connexionsEnCours.remove(svc)
                if v.booleen("ok") {
                    resultatCle = ""
                    cleManquante = false
                } else {
                    resultatCle = v.chaine("error").isEmpty ? t("Clé refusée.") : v.chaine("error")
                }
            }
        case "serveurs_salons":
            if let d = decouverte, d.service == service { d.recevoirServeurs(v) }
        case "salons":
            if let d = decouverte, d.service == service { d.recevoirSalons(v) }
        case "salon_rejoint":
            if let d = decouverte, d.service == service { d.rejoint(v.chaine("req"), conv: v.chaine("conv")) }
        case "salon_quitte":
            quittesListe[v.chaine("req")] = nil
            if let d = decouverte, d.service == service { d.quitte(v.chaine("req"), conv: v.chaine("conv")) }
        case "account":
            let nom = v.chaine("name").isEmpty ? v.chaine("email") : v.chaine("name")
            if !nom.isEmpty { comptes[svc] = nom }
            // `address`, otherwise (older server) an `id` that is itself an address.
            let adresse = v.chaine("address").isEmpty ? v.chaine("id") : v.chaine("address")
            adressesComptes[svc] = v.chaine("address").isEmpty && !adresse.contains("@") ? nil : adresse
        case "conversations":
            var vus = Set<String>()
            let items = v.objets("items").map(Conv.init).filter { !$0.id.isEmpty && vus.insert($0.id).inserted }
            // The services' archives (`folder: archive`): the Archives view, kept apart.
            if v.chaine("folder") == "archive" || v.booleen("archive") {
                archivesServices[service] = items.map { c in
                    var c = c
                    c.archived = true
                    return c
                }
                archivesRecues.insert(service)
            } else {
                convs[service] = items
            }
            noterCartes()
        case "conversation":
            guard let item = v.objet("item") else { return }
            let c = Conv(item)
            var l = convs[service] ?? []
            l.removeAll { $0.id == c.id }
            var a = archivesServices[service] ?? []
            a.removeAll { $0.id == c.id }
            if c.archived { a.append(c) } else { l.append(c) }
            convs[service] = l
            if archivesServices[service] != nil || c.archived { archivesServices[service] = a }
            if service == .claude, let a = NouveauView.Assistant.allCases.first(where: { $0.fil == c.id }),
               let anciens = UserDefaults.standard.stringArray(forKey: "contactsIA"), anciens.contains(a.rawValue) {
                UserDefaults.standard.set(anciens.filter { $0 != a.rawValue }, forKey: "contactsIA")
            }
            if v.booleen("open") { conversationOuverte(c, service) }
            noterCartes()
        case "avatar":
            let conv = v.chaine("conv")
            let path = v.chaine("path")
            if !conv.isEmpty && !path.isEmpty {
                avatars[conv] = Routage.etiqueter(path, src)
                noterCartes()
            }
        case "avatars_groupe":
            let conv = v.chaine("conv")
            let membres = v.objets("members").prefix(4).map { m in
                MembreMosaique(nom: m.chaine("name"), couleur: m.chaine("color"),
                               photo: m.chaine("path").isEmpty ? nil : Routage.etiqueter(m.chaine("path"), src))
            }
            guard !conv.isEmpty, !membres.isEmpty else { return }
            mosaiques[conv] = Array(membres)
            // An earlier version kept the first member's photo as the group's image: the mosaic instead.
            if let a = avatars[conv], membres.contains(where: { $0.photo == a }) { avatars[conv] = nil }
        case "avatar_moi":
            let path = v.chaine("path")
            if !path.isEmpty {
                avatarsMoi[service] = Routage.etiqueter(path, src)
                // As on Android: as soon as a photo exists, it is used by default.
                if avatarSource.isEmpty { avatarSource = service.cle }
            }
        case "search_messages":
            recevoirMessagesTrouves(v, service)
        case "search":
            recherche.recevoir(v, service)
        // Snapchat's « Trouver de nouveaux amis » (AmisSnapchat.swift).
        case "users":
            AmisSnapchat.partage.recevoirUtilisateurs(v)
        case "friend_added":
            AmisSnapchat.partage.recevoirAmiAjoute(v)
        case "note_moi", "note_result", "notes":
            recevoirNote(v, service)
        case "stories":
            recevoirStories(v, service)
        case "presence":
            recevoirPresence(v)
        case "typing":
            recevoirEcrit(v)
        case "media":
            let id = v.chaine("media_id")
            demandesMedias.remove(id)
            let path = v.chaine("path")
            if path.isEmpty {
                echecsMedias.insert(id)
            } else {
                medias[id] = Routage.etiqueter(path, src)
                echecsMedias.remove(id)
            }
        case "call" where [.matrix, .xmpp, .signal, .telegram].contains(service):
            if service == .signal || service == .telegram {
                guard v.booleen("notice"), ["ring", "end"].contains(v.chaine("action")) else { return }
            }
            let conv = v.chaine("conv"), id = v.chaine("call_id")
            guard !id.isEmpty, Service.de(conv) == service else { return }
            if v.chaine("action") == "ring", appel == nil, premierPlan {
                appel = AppelIntegre(self, conv: conv, nom: v.chaine("name"), video: v.booleen("video"), invitation: v)
            } else if appel?.conv == conv && appel?.id == id { appel?.recevoir(v) }
        case "auto_clean":
            let id = v.chaine("conv")
            guard !id.isEmpty, Service.de(id) == service else { return }
            let state = AutoCleanState(v, prefix: service.prefixe)
            autoClean[id] = state
            autoCleanErrors[id] = nil
            autoCleanPending[id] = nil
            retirerCopies(id, state.removed)
        case "messages":
            recevoirFil(v)
        case "message":
            guard let item = v.objet("item") else { return }
            recevoirMessage(Msg(item))
        case "deleted":
            let id = v.chaine("conv")
            convs[service]?.removeAll { $0.id == id }
            archivesServices[service]?.removeAll { $0.id == id }
            trouvesMessages.removeAll { $0.id.conv == id }
            if cibleRecherche?.id.conv == id { cibleRecherche = nil }
            messages[id] = nil
        case "sent":
            let tmp = v.chaine("tmp_id")
            if !v.booleen("ok") {
                for (conv, liste) in messages where liste.contains(where: { $0.tmpId == tmp }) {
                    messages[conv] = liste.map { m in
                        var m = m
                        if m.tmpId == tmp && m.local { m.status = "ÉCHEC" }
                        return m
                    }
                }
            } else if !tmp.isEmpty {
                // Snapchat: Snap gives our own message back (the echo that replaces
                // the local bubble) only with its next sync: « Envoi… » stayed.
                for (conv, liste) in messages where conv.hasPrefix("p:") && liste.contains(where: { $0.tmpId == tmp && $0.local }) {
                    messages[conv] = liste.map { m in
                        var m = m
                        if m.tmpId == tmp && m.local { m.status = "OUTGOING_COMPLETE" }
                        return m
                    }
                }
            }
        case "error":
            let texte = v.chaine("text")
            let ou = v.chaine("where")
            switch ou {
            case "login", "login_code", "login_password", "pair", "pair_phone", "api", "reseau", "ajouter_reseau", "retirer_reseau":
                connexionsEnCours.remove(svc)
                erreursConnexion[svc] = texte.isEmpty ? t("Connexion refusée.") : texte
                return
            case "cle_recuperation", "chiffrement":
                connexionsEnCours.remove(svc)
                if ou == "cle_recuperation" { resultatCle = texte.isEmpty ? t("Clé refusée.") : texte }
                return
            case "serveurs_salons", "chercher_salons", "rejoindre_salon", "quitter_salon":
                // Only the answers to our own requests (`req`).
                if let d = decouverte, d.service == service, d.echec(v) { return }
                if ou == "quitter_salon", quittesListe.removeValue(forKey: v.chaine("req")) != nil {
                    erreur = "\(service.titre) : \(texteErreurSalon(v.chaine("code"), texte, service: service, attente: v.entier("wait")))"
                }
                return
            default:
                break
            }
            if ou == "messages" { chargement = nil }
            if !texte.isEmpty && v.chaine("where") != "search" { erreur = "\(service.titre) : \(texte)" }
        default:
            break
        }
    }

    private func retirerCopies(_ id: String, _ removed: Set<String>) {
        guard !id.isEmpty, !removed.isEmpty else { return }
        let dates = Set((messages[id] ?? []).filter { !$0.local && removed.contains($0.id) }.map(\.time))
        let service = Service.de(id)
        if let i = convs[service]?.firstIndex(where: { $0.id == id && dates.contains($0.time) }) {
            convs[service]?[i].preview = ""
        }
        if let i = archivesServices[service]?.firstIndex(where: { $0.id == id && dates.contains($0.time) }) {
            archivesServices[service]?[i].preview = ""
        }
        messages[id]?.removeAll { !$0.local && removed.contains($0.id) }
        trouvesMessages.removeAll { $0.id.conv == id && removed.contains($0.id.message) }
        if let target = cibleRecherche?.id, target.conv == id && removed.contains(target.message) {
            cibleRecherche = nil
        }
    }

    private func recevoirFil(_ v: [String: Any]) {
        let conv = v.chaine("conv")
        guard !conv.isEmpty else { return }
        let page = v.objets("items").map(Msg.init)
        var removed = autoClean[conv]?.removed ?? []
        removed.formUnion(page.filter { $0.conv == conv && $0.systeme == "deleted" && !$0.id.isEmpty }.map(\.id))
        retirerCopies(conv, removed)
        let items = page.filter { $0.systeme != "deleted" && ($0.local || !removed.contains($0.id)) }
        let liste = messages[conv] ?? []
        if v.booleen("older") {
            let ids = Set(liste.map(\.id))
            messages[conv] = items.filter { !ids.contains($0.id) } + liste
            plusAnciens[conv] = v.booleen("more")
            if chargement == conv { chargement = nil }
            return
        }
        // The server answers first from its cache (`cache:true`), then the bridge is authoritative (§5.8).
        let duCache = v.booleen("cache")
        let fusion = fusionner(liste, items, autorite: !duCache)
        messages[conv] = fusion
        let plusVieux = items.map(\.time).min().map { d in fusion.contains { !$0.local && $0.time < d } } ?? false
        plusAnciens[conv] = v.booleen("more") || plusVieux
        if chargement == conv && (!duCache || !fusion.isEmpty) { chargement = nil }
        if !duCache && premierPlan && ouverte == conv { marquerLu(conv) }
    }

    private func recevoirMessage(_ m: Msg) {
        if m.systeme == "deleted" {
            if !m.id.isEmpty { retirerCopies(m.conv, [m.id]) }
            return
        }
        if !m.local && autoClean[m.conv]?.removed.contains(m.id) == true { return }
        if !m.tmpId.isEmpty {
            envois[m.tmpId] = nil
            envoisFichiers[m.tmpId] = nil
        }
        // A message from that conversation: its « … » go (§5.11).
        if !m.fromMe { finEcrit(m.conv) }
        // Réglages > Sons: in the open conversation, a new message from someone else.
        if !m.fromMe { Sons.partage.recu(m.conv, temps: m.time, self) }
        if var liste = messages[m.conv] {
            if let i = liste.firstIndex(where: { $0.id == m.id || (!m.tmpId.isEmpty && $0.tmpId == m.tmpId) })
                ?? liste.firstIndex(where: { $0.localPour(m) }) {
                liste[i] = m
            } else {
                liste.append(m)
            }
            let locaux = liste.filter(\.local)
            messages[m.conv] = liste.filter { !$0.local }.sorted { $0.time < $1.time } + locaux
        }
        // The list follows: preview, time, unread.
        let s = Service.de(m.conv)
        if var l = convs[s], let i = l.firstIndex(where: { $0.id == m.conv }), m.time >= l[i].time {
            if !m.text.isEmpty || !m.attachments.isEmpty { l[i].preview = apercuPieces(m) }
            l[i].time = m.time
            l[i].fromMe = m.fromMe
            let ouverteIci = premierPlan && ouverte == m.conv
            if !m.fromMe && !ouverteIci { l[i].unread = true }
            if !m.fromMe && !ouverteIci {
                Notifs.partage.annoncer(m, conv: l[i], nom: nomAffiche(l[i]), depot: self, ouverteIci: ouverteIci)
            }
            convs[s] = l
            // Not a gesture: Snapchat must not show « Opened » for it.
            if !m.fromMe && ouverteIci { marquerLu(m.conv, auto: s == .snapchat) }
        } else if var l = archivesServices[s], let i = l.firstIndex(where: { $0.id == m.conv }), m.time >= l[i].time {
            // An archived one stays in Archives until its service says otherwise (`conversation`).
            if !m.text.isEmpty || !m.attachments.isEmpty { l[i].preview = apercuPieces(m) }
            l[i].time = m.time
            l[i].fromMe = m.fromMe
            let ouverteIci = premierPlan && ouverte == m.conv
            if !m.fromMe && !ouverteIci { l[i].unread = true }
            archivesServices[s] = l
            if !m.fromMe && ouverteIci { marquerLu(m.conv, auto: s == .snapchat) }
        }
    }

    // MARK: - The list

    /// The services shown: the server's, in the chosen order (`ordre_services`).
    var servicesMontres: [Service] {
        Service.ordonnes(ordreServices, parmi: Service.allCases.filter { services.contains($0.cle) })
    }

    /// What the list shows (Android's `Vue`): Inbox, Favorites, Channels (large spaces), Archives, a service.
    enum Filtre: Hashable {
        case tout, favoris, groupes, archives, service(Service, String? = nil)

        func montre(_ id: String) -> Bool {
            guard case let .service(s, compte) = self else { return true }
            return Service.de(id) == s && (compte == nil || profilFil(id) == compte)
        }
    }

    /// The conversations of the inbox side: without Jasette's or the services' archives, private, spam or trash.
    private var boite: [Conv] {
        let offerts = Set(services)
        return convs.filter { offerts.contains($0.key.cle) }.values.flatMap { $0 }
            .filter { !$0.archived && !archiveeJasette($0.id) && !estPrivee($0.id) && !estEcartee($0) }
    }

    /// The Archives view: the services' and Jasette's, together, most recent first.
    var toutesArchives: [Conv] {
        let offerts = Set(services)
        var vus = Set<String>()
        let services = archivesServices.filter { offerts.contains($0.key.cle) }.values.flatMap { $0 }
        let jasette = convs.filter { offerts.contains($0.key.cle) }.values.flatMap { $0 }.filter { archiveeJasette($0.id) }
        return (services + jasette).filter { !estPrivee($0.id) && !estEcartee($0) && vus.insert($0.id).inserted }
            .sorted { $0.time > $1.time }
    }

    /// Archives still awaited from a bridge.
    var archivesEnAttente: Bool { !archivesDemandees.subtracting(archivesRecues).isEmpty }

    /// Too old for the inbox (`cacher_apres_jours`): pinned and unread stay.
    func tropAncienne(_ c: Conv) -> Bool {
        let j = cacherApresJours
        guard j > 0, c.time > 0, !c.unread, !estEpinglee(c.id) else { return false }
        return maintenantMs() - c.time > Int64(j) * 86_400_000
    }

    /// A view's conversations (never the private ones, §5.5 « Règle des privées »).
    /// [anciennes]: the Inbox also shows those hidden by `cacher_apres_jours`.
    func liste(_ f: Filtre, anciennes: Bool = false, caches: Bool = false) -> [Conv] {
        var l: [Conv]
        // Réglages > Comptes > « Dans la boîte de réception »: an unchecked service is absent from the
        // Inbox, Favorites and Archives (not from its own view nor from the search).
        let montre = { (c: Conv) in caches || !self.servicesCaches.contains(c.service.cle) }
        switch f {
        case .tout:
            l = boite.filter { !$0.large && (anciennes || !tropAncienne($0)) && montre($0) }
        case .groupes:
            l = boite.filter(\.large)
        case .service:
            l = boite.filter { f.montre($0.id) && !$0.large }
        case .favoris:
            // All of them, loaded or not: an absent one comes from its card (CacheMarques.swift), in the favorites' order.
            return marques.favoris.filter { !estPrivee($0) }.map { convMarquee($0) }
                .filter { montre($0) && !estEcartee($0) }
        case .archives:
            return toutesArchives.filter(montre)
        }
        let rang = Dictionary(epingles.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        return l.sorted { a, b in
            switch (rang[a.id], rang[b.id]) {
            case let (x?, y?): return x < y
            case (_?, nil): return true
            case (nil, _?): return false
            default: return a.time > b.time
            }
        }
    }

    /**
     * The list's search (Android's filter): in the view's conversations, those whose
     * name, displayed name, preview or a member contains [q] (folded). The Inbox and a
     * service's view also search the large spaces kept in Canaux, and the conversations
     * hidden by `cacher_apres_jours`; pinned first, then the most recent.
     */
    func chercher(_ f: Filtre, _ q: String) -> [Conv] {
        let pli = plier(q.trimmingCharacters(in: .whitespaces))
        let source: [Conv]
        switch f {
        case .tout, .groupes: source = liste(.tout, anciennes: true, caches: true) + boite.filter(\.large).sorted { $0.time > $1.time }
        case .service: source = boite.filter { f.montre($0.id) }.sorted { $0.time > $1.time }
        default: source = liste(f, caches: true)
        }
        guard !pli.isEmpty else { return source }
        return source.filter { c in
            plier(c.name).contains(pli) || plier(nomAffiche(c)).contains(pli)
                || plier(c.preview).contains(pli) || c.members.contains { plier($0).contains(pli) }
        }
    }

    /// How many Inbox conversations `cacher_apres_jours` hides.
    var anciennesCachees: Int {
        cacherApresJours > 0 ? boite.filter { !$0.large && tropAncienne($0) }.count : 0
    }

    /// The Head: its loaded conversations, in its order (never private, spam or trash).
    var convsHead: [Conv] {
        // All its ids, loaded or not: an absent one comes from its card, grayed if its service is gone.
        marques.head.filter { !estPrivee($0) }.map { convMarquee($0) }.filter {
            !estEcartee($0) && !servicesCaches.contains($0.service.cle)
        }
    }

    /// Unread conversations in a view (the tab badges). Grouped promotions don't count.
    func nonLus(_ f: Filtre) -> Int {
        switch f {
        case .tout: return liste(.tout, anciennes: true).filter { $0.unread && !promoGroupee($0) }.count
        default: return liste(f).filter(\.unread).count
        }
    }

    /// The Spam folder: inbox and archives (not private ones), most recently marked first.
    var listeSpam: [Conv] {
        var vus = Set<String>()
        let tout = convs.values.flatMap { $0 } + archivesServices.values.flatMap { $0 }
        return tout.filter { estSpam($0.id) && !estPrivee($0.id) && !enPoubelle($0) && vus.insert($0.id).inserted }
            .sorted { a, b in
                let ta = marques.spam[a.id] ?? 0, tb = marques.spam[b.id] ?? 0
                return ta != tb ? ta > tb : a.time > b.time
            }
    }

    /// A conversation, in the inbox or the services' archives.
    func conv(_ id: String) -> Conv? {
        let s = Service.de(id)
        return convs[s]?.first { $0.id == id } ?? archivesServices[s]?.first { $0.id == id }
    }

    var aDesGroupes: Bool { convs.values.contains { $0.contains { $0.large && !estPrivee($0.id) } } }

    /// Archived, by its service or by Jasette.
    func estArchivee(_ c: Conv) -> Bool {
        c.archived || archivesServices[c.service]?.contains { $0.id == c.id } == true || archiveeJasette(c.id)
    }

    /**
     * The Archives view opens: each ready bridge receives
     * `{"cmd":"conversations","folder":"archive"}` (once; again when it becomes ready).
     */
    func chargerArchives() {
        archivesVoulues = true
        for s in servicesMontres where etats[s.cle] == "ready" { demanderArchives(s) }
    }

    private func demanderArchives(_ s: Service) {
        guard !archivesDemandees.contains(s), s.accepte("conversations") else { return }
        archivesDemandees.insert(s)
        commande(s, ["cmd": "conversations", "folder": "archive", "count": 100])
    }

    /**
     * Archives or unarchives, shown at once. Google, WhatsApp and Telegram:
     * through their bridge (`archive`, it confirms with a new `conversation`);
     * the others: Jasette's archives (`archives` mark, shared by the server).
     */
    func archiver(_ id: String, _ oui: Bool) {
        let s = Service.de(id)
        guard s.archiveNatif else {
            archiverJasette(id, oui)
            return
        }
        commande(s, ["cmd": "archive", "conv": id, "archived": oui])
        guard var c = conv(id) else { return }
        c.archived = oui
        convs[s]?.removeAll { $0.id == id }
        archivesServices[s]?.removeAll { $0.id == id }
        if oui { archivesServices[s, default: []].append(c) } else { convs[s, default: []].append(c) }
    }

    /// « Tout marquer comme lu » (an automatic group): an ordinary `read` for each.
    func marquerTousLus(_ ids: [String]) {
        for id in ids {
            var cmd: [String: Any] = ["cmd": "read", "conv": id]
            if let dernier = messages[id]?.last(where: { !$0.local }) { cmd["msg"] = dernier.id }
            commande(cmd)
            let s = Service.de(id)
            if var l = convs[s], let i = l.firstIndex(where: { $0.id == id }) {
                l[i].unread = false
                l[i].mentions = 0
                convs[s] = l
            }
        }
    }

    /// A `marques` frame to the main server (§5.5); false if the connection is down (nothing is queued).
    func envoyerMarques(_ corps: [String: Any]) -> Bool {
        connexion?.envoyerDirect(["marques": corps]) ?? false
    }

    /**
     * Uploads a file to the main server (`put`, §6.2) and returns its path
     * there. [garder] « contact »: a custom contact's photo, kept (§5.5).
     */
    func televerser(_ donnees: Data, nom: String, garder: String? = nil, vers s: Service? = nil) async throws -> String {
        try await televerser(.donnees(donnees), nom: nom, garder: garder, vers: s)
    }

    /// The same from a file read chunk by chunk (a video, a voice message), or bytes.
    func televerser(_ src: SourceDepot, nom: String, garder: String? = nil, vers s: Service? = nil) async throws -> String {
        let cx: ConnexionServeur? = if let s { connexion(source(s)) } else { connexion }
        guard let cx else { throw ErreurLien(texte: t("serveur injoignable")) }
        return try await cx.televerser(src, nom: nom, garder: garder)
    }

    func supprimerSurService(_ c: Conv) {
        guard [.google, .messenger, .instagram].contains(c.service), conv(c.id) != nil else { return }
        commande(["cmd": "delete", "conv": c.id])
    }

    /// Sends a text alone (« Marquer comme spam et envoyer STOP »), only on an explicit tap.
    func envoyerStop(_ id: String) { envoyer(id, "STOP") }

    // MARK: - Commands

    // Direct writes avoid replaying a schedule change after a disconnect.
    func sendAutoClean(_ service: Service, command: [String: Any]) -> Bool {
        connexion(source(service))?.envoyerDirect(["svc": service.cle, "cmd": command]) ?? false
    }

    /// To the connection serving [s]; never a command its bridge does not take.
    func commande(_ s: Service, _ cmd: [String: Any]) {
        guard s.accepte(cmd["cmd"] as? String ?? "") else { return }
        connexion(source(s))?.envoyer(svc: s.cle, cmd: s.deprefixer(cmd))
    }

    private func commande(_ cmd: [String: Any]) {
        guard let conv = (cmd["conv"] as? String) ?? (cmd["media_id"] as? String) else { return }
        commande(Service.de(conv), cmd)
    }

    /// Opens a conversation: its messages are requested, it is marked read.
    func ouvrir(_ id: String) {
        ouverte = id
        requestAutoClean(id)
        Notifs.partage.effacer(id)
        if messages[id] == nil { chargement = id }
        demanderFil(id)
        if messages[id] != nil { marquerLu(id) }
    }

    func fermer(_ id: String) {
        if ouverte == id { ouverte = nil }
        if chargement == id { chargement = nil }
    }

    // Read-only prefetch for Photos. Never open the thread or mark it read.
    func prechargerPhotos(_ ids: [String]) {
        for id in ids where messages[id] == nil { demanderFil(id) }
    }

    func viderPhotosCanaux() {
        let canaux = Set(liste(.groupes).map(\.id))
        var ids = Set<String>()
        var garder = Set<String>()
        for (conv, fil) in messages {
            for m in fil {
                for p in m.attachments {
                    if canaux.contains(conv) && p.estImage && !p.mediaId.hasPrefix("local:") {
                        ids.insert(p.mediaId)
                    } else { garder.insert(p.mediaId) }
                }
            }
        }
        ids.subtract(garder)
        let partages = Set(medias.filter { !ids.contains($0.key) }.values)
        for id in ids {
            guard let distant = medias[id], !partages.contains(distant) else { continue }
            let (src, chemin) = Routage.detacher(distant)
            guard let url = connexion(src)?.urlLocale(chemin) else { continue }
            do {
                if FileManager.default.fileExists(atPath: url.path) {
                    try FileManager.default.removeItem(at: url)
                }
                CacheImages.partage.oublierPhoto(url)
                medias.removeValue(forKey: id)
            } catch { continue }
        }
    }

    private func demanderFil(_ id: String) {
        commande(["cmd": "messages", "conv": id, "count": 60])
    }

    func plusVieux(_ id: String) {
        guard chargement != id, let premier = messages[id]?.first(where: { !$0.local }) else { return }
        chargement = id
        commande(["cmd": "messages", "conv": id, "count": 60, "before": premier.id, "before_time": premier.time])
    }

    /// « Lu » (read): only for the open, visible conversation.
    func marquerLu(_ id: String, auto: Bool = false) {
        guard let c = conv(id), c.unread || c.mentions > 0 else { return }
        var cmd: [String: Any] = ["cmd": "read", "conv": id]
        if auto { cmd["auto"] = true }
        if let dernier = messages[id]?.last(where: { !$0.local }) { cmd["msg"] = dernier.id }
        commande(cmd)
        let s = Service.de(id)
        if var l = convs[s], let i = l.firstIndex(where: { $0.id == id }) {
            l[i].unread = false
            l[i].mentions = 0
            convs[s] = l
        } else if var l = archivesServices[s], let i = l.firstIndex(where: { $0.id == id }) {
            l[i].unread = false
            l[i].mentions = 0
            archivesServices[s] = l
        }
    }

    /// Sends a text (only on a user action): a local bubble shows it right away.
    /// [reponseA]: the id of the message replied to (`reply_to`, only where Service.repondable).
    func envoyer(_ conv: String, _ texte: String, reponseA: String? = nil, emojiRapide: Bool = false) {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        Sons.partage.envoi(conv, emoji: emojiRapide, self)
        envoiSeq += 1
        let maintenant = Int64(Date().timeIntervalSince1970 * 1000)
        let tmp = "jasette_\(maintenant)_\(envoiSeq)"
        let local = Msg(id: tmp, conv: conv, text: t, fromMe: true, time: maintenant, status: "ENVOI", tmpId: tmp)
        messages[conv, default: []].append(local)
        var cmd: [String: Any] = ["cmd": "send", "conv": conv, "text": t, "tmp_id": tmp]
        if let reponseA, Service.de(conv).repondable { cmd["reply_to"] = reponseA }
        envois[tmp] = cmd
        commande(cmd)
    }

    /// « Échec de l'envoi · Réessayer » is offered (this run still knows the send).
    func peutReessayer(_ m: Msg) -> Bool {
        m.local && m.status == "ÉCHEC" && (envois[m.tmpId] != nil || envoisFichiers[m.tmpId] != nil)
    }

    /// Sends again a message or file whose send failed (same tmp_id; a file is uploaded again).
    func reessayer(_ m: Msg) {
        guard peutReessayer(m) else { return }
        let tmp = m.tmpId
        messages[m.conv] = messages[m.conv]?.map { x in
            var x = x
            if x.tmpId == tmp && x.local { x.status = "ENVOI" }
            return x
        }
        if let e = envoisFichiers[tmp] {
            televerserEtEnvoyer(m.conv, tmp, e)
        } else if let cmd = envois[tmp] {
            commande(cmd)
        }
    }

    /// Throws away a send that failed: its bubble goes, nothing is sent.
    func oublierEnvoi(_ m: Msg) {
        guard m.local else { return }
        envois[m.tmpId] = nil
        envoisFichiers[m.tmpId] = nil
        messages[m.conv]?.removeAll { $0.local && $0.tmpId == m.tmpId }
    }

    /// A local bubble (a file being sent), at the end of the thread.
    func ajouterLocal(_ m: Msg) {
        messages[m.conv, default: []].append(m)
    }

    /// A local send that failed before reaching the bridge (the upload): « Échec ».
    func echecLocal(_ conv: String, _ tmp: String) {
        guard let l = messages[conv] else { return }
        messages[conv] = l.map { m in
            var m = m
            if m.tmpId == tmp && m.local { m.status = "ÉCHEC" }
            return m
        }
    }

    // MARK: - Editing and removing my messages, reactions

    /// « Modifier » (`edit`): the bridge answers with the message, `edited: true`.
    func modifier(_ m: Msg, _ texte: String) {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, t != m.text, !m.local else { return }
        commande(["cmd": "edit", "conv": m.conv, "id": m.id, "text": t])
    }

    /// « Retirer » (`retirer`): the bridge answers with the message, `system: deleted`.
    func retirer(_ m: Msg) {
        guard !m.local else { return }
        commande(["cmd": "retirer", "conv": m.conv, "id": m.id])
    }

    /// A reaction from the service's short list; again: removed (empty emoji).
    func reagir(_ m: Msg, _ emoji: String) {
        guard !m.local else { return }
        let deja = m.reactions.contains { $0.fromMe && $0.emoji == emoji }
        commande(["cmd": "react", "conv": m.conv, "id": m.id, "emoji": deja ? "" : emoji])
    }

    // MARK: - Connecting a service (only those whose login is plain protocol commands)

    private func prochainReq() -> String {
        reqSeq += 1
        return "ios\(reqSeq)"
    }

    /**
     * Sends a login command ([cmd]: `login`, `ajouter_reseau`, `login_code`,
     * `cle_recuperation`) to [s]'s bridge through its server. Passwords
     * and keys only travel in the command: nothing is kept on the device.
     */
    func connecterService(_ s: Service, _ cmd: [String: Any]) {
        erreursConnexion[s.cle] = nil
        if cmd["cmd"] as? String == "cle_recuperation" { resultatCle = nil }
        connexionsEnCours.insert(s.cle)
        var demande = cmd
        if let cible = cibleConnexion[s.cle], ["login", "login_code", "login_password", "pair", "pair_phone"].contains(cmd["cmd"] as? String ?? "") {
            demande["compte"] = cible
        }
        commande(s, demande)
    }

    func oublierErreurConnexion(_ s: Service) { erreursConnexion[s.cle] = nil }

    func preparerCompte(_ s: Service, _ cible: String?) {
        finLiaison(s)
        connexionsEnCours.remove(s.cle)
        cibleConnexion[s.cle] = cible
    }

    /// IRC: asks for the networks list (`reseaux`, also replayed by the server).
    func demanderReseaux() { commande(.irc, ["cmd": "reseaux"]) }

    /// IRC: « Retirer » a network (QUIT, its conversations are forgotten).
    func retirerReseau(_ id: String) { commande(.irc, ["cmd": "retirer_reseau", "id": id]) }

    // MARK: - Channel directory (« Découvrir »)

    func ouvrirDecouverte(_ s: Service) -> Decouverte {
        let d = Decouverte(s)
        decouverte = d
        d.reqServeurs = prochainReq()
        if s.chercheSalons { commande(s, ["cmd": "serveurs_salons", "req": d.reqServeurs]) }
        return d
    }

    func fermerDecouverte() { decouverte = nil }

    /// `chercher_salons` (limit 50); [suite]: the next page (« Plus »).
    func chercherSalons(suite: Bool = false) {
        guard let d = decouverte, d.service.chercheSalons else { return }
        if suite && d.suivant.isEmpty { return }
        // Telegram has no « most populated » list: nothing to ask without a query.
        if d.service == .telegram && d.requete.trimmingCharacters(in: .whitespaces).count < 2 {
            d.vider()
            return
        }
        let req = prochainReq()
        d.commencerRecherche(req, suite: suite)
        var cmd: [String: Any] = ["cmd": "chercher_salons", "text": d.requete.trimmingCharacters(in: .whitespaces),
                                  "limit": 50, "cursor": suite ? d.suivant : "", "req": req]
        if !d.serveur.isEmpty { cmd["server"] = d.serveur }
        commande(d.service, cmd)
    }

    /// `rejoindre_salon` with a result's id (with prefix), or a typed name (+ the chosen server).
    func rejoindreSalon(id: String? = nil, nom: String? = nil, cle: String = "") {
        guard let d = decouverte else { return }
        let req = prochainReq()
        var cmd: [String: Any] = ["cmd": "rejoindre_salon", "req": req]
        if let id {
            cmd["id"] = id
            d.reqRejoindre[req] = id
            d.commencer(id)
        } else if let nom = nom?.trimmingCharacters(in: .whitespaces), !nom.isEmpty {
            cmd["name"] = nom
            if !d.serveur.isEmpty { cmd["server"] = d.serveur }
            d.reqRejoindre[req] = "nom:" + nom
        } else {
            return
        }
        if !cle.isEmpty { cmd["password"] = cle }
        d.erreur = nil
        commande(d.service, cmd)
    }

    /// « Quitter le salon » (`quitter_salon`): the bridge answers `deleted`, then `salon_quitte`.
    func quitterSalon(_ conv: String) {
        let s = Service.de(conv)
        guard s.quitteSalons else { return }
        let req = prochainReq()
        if let d = decouverte, d.service == s {
            d.reqQuitter[req] = conv
            d.commencer(conv)
        } else {
            quittesListe[req] = conv
        }
        commande(s, ["cmd": "quitter_salon", "conv": conv, "req": req])
    }

    /// Requests an image or a video from the bridge, when it appears on screen (§6).
    /// `original`: full resolution (otherwise Discord only gives a thumbnail).
    func demanderMedia(_ p: Piece, original: Bool = false) {
        let id = p.mediaId
        guard !id.isEmpty, !id.hasPrefix("local:"), medias[id] == nil, !echecsMedias.contains(id), !demandesMedias.contains(id) else { return }
        demandesMedias.insert(id)
        var cmd: [String: Any] = ["cmd": "download", "media_id": id, "key": p.key, "mime": p.mime]
        if original { cmd["full"] = true }
        commande(cmd)
    }

    /// A new attempt on a user action.
    func reessayerMedia(_ p: Piece, original: Bool = false) {
        echecsMedias.remove(p.mediaId)
        demandesMedias.remove(p.mediaId)
        demanderMedia(p, original: original)
    }
}

/// The preview stored for a message, French like the bridges' (« 📷 Photo »): shown through Resume.swift.
func apercuPieces(_ m: Msg) -> String {
    Resume.canonique(m.text, pieces: m.attachments.map { ($0.mime, $0.name) }, snapchat: Service.de(m.conv) == .snapchat)
}
