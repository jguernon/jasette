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
    private(set) var messages: [String: [Msg]] = [:]
    private(set) var plusAnciens: [String: Bool] = [:]
    /// The conversation whose messages we are waiting for (loading indicator).
    private(set) var chargement: String?
    /// The received attachments: media_id → server path; and the failed ones.
    private(set) var medias: [String: String] = [:]
    private(set) var echecsMedias: Set<String> = []
    @ObservationIgnored private var demandesMedias: Set<String> = []

    // MARK: The marks (§5.5), read-only

    private(set) var epingles: [String] = []
    private(set) var archivesJasette: Set<String> = []
    private(set) var privees: Set<String> = []
    private(set) var cacherApresJours = 0
    private(set) var ordreServices: [String] = []
    /// Mute (`sourdine` mark): id → expiry (ms), 0 = forever.
    /// iOS has no notifications: only the crossed-out bell shows.
    private(set) var sourdine: [String: Int64] = [:]
    /// Spam (`spam` mark): these conversations do not appear in the
    /// list (the Spam folder is on desktop and Android).
    private(set) var spam: Set<String> = []
    /// The trash (`poubelle` mark: id → time in ms, negative once emptied):
    /// put there by « Effacer » on desktop or Android. Such a conversation
    /// does not appear in the list while its last message is not newer than
    /// that moment; a new message brings it back, unlike spam (Réglages >
    /// Poubelle is on desktop and Android).
    private(set) var poubelle: [String: Int64] = [:]
    private(set) var marquesRecues = false

    // MARK: Deadlines (§10 bis), from the main server

    /// The near or past deadlines, by conversation (soonest first); empty
    /// when the continuity is off. A ✨ on the conversation's avatar.
    private(set) var echeances: [String: [Echeance]] = [:]

    /// The open conversation and the app in the foreground.
    var ouverte: String?
    private(set) var premierPlan = false
    @ObservationIgnored private var envoiSeq = 0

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
        convs = [:]
        avatars = [:]
        messages = [:]
        medias = [:]
        echecsMedias = []
        demandesMedias = []
        epingles = []
        archivesJasette = []
        privees = []
        sourdine = [:]
        spam = []
        poubelle = [:]
        marquesRecues = false
        echeances = [:]
        ouverte = nil
        erreursConnexion = [:]
        connexionsEnCours = []
        urlsOAuth = [:]
        reseauxIRC = []
        cleManquante = false
        resultatCle = nil
        decouverte = nil
    }

    /// The app comes to the foreground (connect) or leaves it (disconnect).
    func passerPremierPlan(_ oui: Bool) {
        premierPlan = oui
        if oui { brancher() } else { debrancher() }
    }

    /// One connection per server, each reconnecting on its own.
    private func brancher() {
        guard let c = config, premierPlan else { return }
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
                if let o = ouverte, Service.de(o) == s { demanderFil(o) }
            }
        }
    }

    /// Forgets what a service's former connection gave (its ids and paths are no longer valid).
    private func oublierService(_ s: Service) {
        let cle = s.cle
        convs[s] = nil
        etats[cle] = nil
        comptes[cle] = nil
        let du = { (id: String) in Service.de(id) == s }
        messages = messages.filter { !du($0.key) }
        plusAnciens = plusAnciens.filter { !du($0.key) }
        avatars = avatars.filter { !du($0.key) }
        medias = medias.filter { !du($0.key) }
        echecsMedias = echecsMedias.filter { !du($0) }
        demandesMedias = demandesMedias.filter { !du($0) }
        if let c = chargement, du(c) { chargement = nil }
        erreursConnexion[cle] = nil
        connexionsEnCours.remove(cle)
        urlsOAuth[cle] = nil
        if s == .irc { reseauxIRC = [] }
        if s == .matrix { cleManquante = false; resultatCle = nil }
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
            if let o = ouverte, source(Service.de(o)) == .principal { demanderFil(o) }
            // The deadlines are asked once per connection; then broadcast when they change.
            connexion?.contexte(["action": "echeances"])
        case .erreur(let texte):
            erreurLien = texte
        case .coupe:
            etatLien = .reconnexion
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
            if let o = ouverte, source(Service.de(o)) == .supp(id) { demanderFil(o) }
        case .erreur(let texte):
            erreursSupp[id] = texte
        case .coupe:
            etatsSupp[id] = .reconnexion
        case .marques, .contexte:
            break
        case .evenement(let svc, let ev):
            guard let s = Service(rawValue: svc), source(s) == .supp(id) else { return }
            recevoirEvenement(s.prefixer(ev), service: s, depuis: .supp(id))
        }
    }

    private func recevoirMarques(_ m: [String: Any]) {
        epingles = m.chaines("epingles")
        archivesJasette = Set(m.chaines("archives"))
        privees = Set(m.chaines("privees"))
        cacherApresJours = Int(m.entier("cacher_apres_jours"))
        ordreServices = m.chaines("ordre_services")
        var s: [String: Int64] = [:]
        for (id, v) in m.objet("sourdine") ?? [:] {
            if let n = v as? NSNumber { s[id] = n.int64Value }
        }
        sourdine = s
        spam = Set((m.objet("spam") ?? [:]).keys)
        var p: [String: Int64] = [:]
        for (id, v) in m.objet("poubelle") ?? [:] {
            if let n = v as? NSNumber, n.int64Value != 0 { p[id] = abs(n.int64Value) }
        }
        poubelle = p
        marquesRecues = true
    }

    /// A `contexte` frame: only the deadlines list is used here (iOS has no continuity band).
    private func recevoirContexte(_ c: [String: Any]) {
        guard c.chaine("action") == "echeances", c.chaine("erreur").isEmpty else { return }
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
            if apres == "ready" && avant != "ready" {
                // The server replays its kept list; we request it again anyway (read-only).
                commande(service, ["cmd": "conversations", "count": 50])
                if let o = ouverte, Service.de(o) == service { demanderFil(o) }
            }
            if apres == "unpaired" {
                convs[service] = nil
                comptes[svc] = nil
                if service == .matrix { cleManquante = false }
            }
            if apres == "ready" || apres == "unpaired" {
                connexionsEnCours.remove(svc)
                urlsOAuth[svc] = nil
            }
        case "paired":
            connexionsEnCours.remove(svc)
            erreursConnexion[svc] = nil
            urlsOAuth[svc] = nil
        case "login_step":
            connexionsEnCours.remove(svc)
            if v.chaine("step") == "oauth" {
                let url = v.chaine("url")
                if !url.isEmpty { urlsOAuth[svc] = url }
            }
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
        case "conversations":
            // The services' archives (`folder: archive`) are not shown in this version.
            if v.chaine("folder") == "archive" || v.booleen("archive") { return }
            var vus = Set<String>()
            convs[service] = v.objets("items").map(Conv.init).filter { !$0.id.isEmpty && vus.insert($0.id).inserted }
        case "conversation":
            guard let item = v.objet("item") else { return }
            let c = Conv(item)
            var l = convs[service] ?? []
            l.removeAll { $0.id == c.id }
            if !c.archived { l.append(c) }
            convs[service] = l
        case "avatar":
            let conv = v.chaine("conv")
            let path = v.chaine("path")
            if !conv.isEmpty && !path.isEmpty { avatars[conv] = Routage.etiqueter(path, src) }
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
        case "messages":
            recevoirFil(v)
        case "message":
            guard let item = v.objet("item") else { return }
            recevoirMessage(Msg(item))
        case "deleted":
            let id = v.chaine("conv")
            convs[service]?.removeAll { $0.id == id }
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
            case "login", "login_code", "pair", "reseau", "ajouter_reseau", "retirer_reseau":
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

    private func recevoirFil(_ v: [String: Any]) {
        let conv = v.chaine("conv")
        guard !conv.isEmpty else { return }
        let items = v.objets("items").map(Msg.init)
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

    /// Merging a page (like Android's `fusionner` and the desktop's `fusionner_page`).
    private func fusionner(_ liste: [Msg], _ items: [Msg], autorite: Bool) -> [Msg] {
        var vus = Set<String>()
        let recus = items.filter { !$0.local && vus.insert($0.id).inserted }
        let ids = Set(recus.map(\.id))
        let tmps = Set(recus.compactMap { $0.tmpId.isEmpty ? nil : $0.tmpId })
        let debut = recus.map(\.time).min() ?? Int64.max
        let fin = recus.map(\.time).max() ?? Int64.min
        var locaux: [Msg] = []
        var autres: [Msg] = []
        for m in liste {
            if ids.contains(m.id) { continue }
            if !m.tmpId.isEmpty && tmps.contains(m.tmpId) { continue }
            if recus.contains(where: { m.localPour($0) }) { continue }
            if m.local {
                locaux.append(m)
            } else if autorite && m.time >= debut && m.time <= fin {
                continue
            } else {
                autres.append(m)
            }
        }
        return (recus + autres).sorted { $0.time < $1.time } + locaux
    }

    private func recevoirMessage(_ m: Msg) {
        if var liste = messages[m.conv] {
            if let i = liste.firstIndex(where: { $0.id == m.id || (!m.tmpId.isEmpty && $0.tmpId == m.tmpId) || $0.localPour(m) }) {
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
            convs[s] = l
            // Not a gesture: Snapchat must not show « Opened » for it.
            if !m.fromMe && ouverteIci { marquerLu(m.conv, auto: s == .snapchat) }
        }
    }

    // MARK: - The list

    /// The services shown: the server's, in the chosen order (`ordre_services`).
    var servicesMontres: [Service] {
        Service.ordonnes(ordreServices, parmi: Service.allCases.filter { services.contains($0.cle) })
    }

    enum Filtre: Hashable {
        case tout, groupes, service(Service)
    }

    /// Hidden by the trash: nothing newer than the moment it was put there.
    func enPoubelle(_ c: Conv) -> Bool {
        guard let t = poubelle[c.id] else { return false }
        return c.time <= t
    }

    /// A view's conversations (never the private ones, §5.5 « Règle des privées »).
    func liste(_ f: Filtre) -> [Conv] {
        let offerts = Set(services)
        var l = convs.filter { offerts.contains($0.key.cle) }.values.flatMap { $0 }
            .filter { !privees.contains($0.id) && !spam.contains($0.id) && !enPoubelle($0) && !$0.archived && !archivesJasette.contains($0.id) }
        switch f {
        case .tout:
            l = l.filter { !$0.large }
            if cacherApresJours > 0 {
                let limite = Int64(Date().timeIntervalSince1970 * 1000) - Int64(cacherApresJours) * 86_400_000
                let ep = Set(epingles)
                l = l.filter { $0.time >= limite || $0.unread || ep.contains($0.id) }
            }
        case .groupes:
            l = l.filter(\.large)
        case .service(let s):
            l = l.filter { $0.service == s && !$0.large }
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

    func estEpinglee(_ id: String) -> Bool { epingles.contains(id) }

    /// Muted right now (a past expiry no longer counts).
    func estEnSourdine(_ id: String) -> Bool {
        guard let t = sourdine[id] else { return false }
        return t == 0 || t > Int64(Date().timeIntervalSince1970 * 1000)
    }

    func conv(_ id: String) -> Conv? { convs[Service.de(id)]?.first { $0.id == id } }

    var aDesGroupes: Bool { convs.values.contains { $0.contains { $0.large && !privees.contains($0.id) } } }

    // MARK: - Commands

    /// To the connection serving [s]; never a command its bridge does not take.
    private func commande(_ s: Service, _ cmd: [String: Any]) {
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
        if messages[id] == nil { chargement = id }
        demanderFil(id)
        if messages[id] != nil { marquerLu(id) }
    }

    func fermer(_ id: String) {
        if ouverte == id { ouverte = nil }
        if chargement == id { chargement = nil }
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
        }
    }

    /// Sends a text (only on a user action): a local bubble shows it right away.
    /// [reponseA]: the id of the message replied to (`reply_to`, only where Service.repondable).
    func envoyer(_ conv: String, _ texte: String, reponseA: String? = nil) {
        let t = texte.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        envoiSeq += 1
        let maintenant = Int64(Date().timeIntervalSince1970 * 1000)
        let tmp = "jasette_\(maintenant)_\(envoiSeq)"
        let local = Msg(id: tmp, conv: conv, text: t, fromMe: true, time: maintenant, status: "ENVOI", tmpId: tmp)
        messages[conv, default: []].append(local)
        var cmd: [String: Any] = ["cmd": "send", "conv": conv, "text": t, "tmp_id": tmp]
        if let reponseA, Service.de(conv).repondable { cmd["reply_to"] = reponseA }
        commande(cmd)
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
        commande(s, cmd)
    }

    func oublierErreurConnexion(_ s: Service) { erreursConnexion[s.cle] = nil }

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

    /// Requests an image from the bridge, when it appears on screen (§6).
    func demanderMedia(_ p: Piece) {
        let id = p.mediaId
        guard !id.isEmpty, medias[id] == nil, !echecsMedias.contains(id), !demandesMedias.contains(id) else { return }
        demandesMedias.insert(id)
        commande(["cmd": "download", "media_id": id, "key": p.key, "mime": p.mime])
    }

    /// A new attempt on a user action.
    func reessayerMedia(_ p: Piece) {
        echecsMedias.remove(p.mediaId)
        demandesMedias.remove(p.mediaId)
        demanderMedia(p)
    }
}

/// The preview stored for a message, French like the bridges' (« 📷 Photo »): shown through Resume.swift.
func apercuPieces(_ m: Msg) -> String {
    Resume.canonique(m.text, pieces: m.attachments.map { ($0.mime, $0.name) }, snapchat: Service.de(m.conv) == .snapchat)
}
