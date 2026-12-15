// Jasette iOS — the channel directory (« Découvrir », pont-irc/SALONS.md:
// serveurs_salons, chercher_salons, rejoindre_salon, quitter_salon) and the
// account pieces of the open-protocol services (IRC networks, Matrix
// encryption, Mastodon's OAuth step). Everything goes through the server
// connection serving the service, like any command.

import Foundation
import Observation

/// A place one can search (`serveurs_salons`): IRC network, Matrix server, XMPP MUC service, Zulip realm.
struct ServeurSalons: Identifiable, Equatable {
    /// Without the service prefix (sent back as `server`).
    let id: String
    let nom: String
    let parDefaut: Bool
    let connecte: Bool

    init(_ o: [String: Any], _ s: Service) {
        id = s.sansPrefixe(o.chaine("id"))
        let n = o.chaine("name")
        nom = n.isEmpty ? id : n
        parDefaut = o.booleen("default")
        connecte = o["connected"] == nil || o.booleen("connected")
    }
}

/// A search result (`salons`).
struct SalonTrouve: Identifiable, Equatable {
    /// With the service prefix (as the events give it): the future conversation id.
    let id: String
    let nom: String
    let alias: String
    let sujet: String
    /// -1: unknown.
    let membres: Int64
    var rejoint: Bool
    let cle: Bool
    let invitation: Bool
    let parentNom: String

    init(_ o: [String: Any]) {
        id = o.chaine("id")
        let n = o.chaine("name")
        alias = o.chaine("alias")
        nom = n.isEmpty ? (alias.isEmpty ? id : alias) : n
        sujet = o.chaine("topic")
        membres = o["members"] == nil ? -1 : o.entier("members")
        rejoint = o.booleen("joined")
        cle = o.booleen("needs_key")
        invitation = o.booleen("invite_only")
        parentNom = o.chaine("parent_name")
    }
}

/// One account of a service that can have several (Matrix, Mastodon, XMPP, Zulip): the `comptes` event.
struct CompteServ: Identifiable, Equatable {
    /// Without the service prefix: « 1 », « 2 »…, what commands say in `compte`.
    let id: String
    let nom: String
    let adresse: String
    let etat: String
    let besoinCle: Bool

    init(_ o: [String: Any], _ s: Service) {
        id = s.sansPrefixe(o.chaine("id"))
        nom = o.chaine("name")
        adresse = o.chaine("address")
        etat = o.chaine("state")
        besoinCle = o.booleen("needs_key")
    }

    var titre: String { nom.isEmpty ? adresse : nom }
    var etiquette: String { adresse.isEmpty ? nom : adresse }
}

/// An IRC network of the account (`reseaux`); never a password.
struct ReseauIRC: Identifiable, Equatable {
    /// Without the service prefix.
    let id: String
    let nom: String
    let hote: String
    let port: Int64
    let tls: Bool
    let pseudo: String
    let pseudoActuel: String
    let etat: String
    let erreur: String

    init(_ o: [String: Any]) {
        id = Service.irc.sansPrefixe(o.chaine("id"))
        let n = o.chaine("name")
        nom = n.isEmpty ? id : n
        hote = o.chaine("host")
        port = o.entier("port")
        tls = o.booleen("tls")
        pseudo = o.chaine("nick")
        pseudoActuel = o.chaine("current_nick")
        etat = o.chaine("state")
        erreur = o.chaine("error")
    }
}

/// The « Découvrir » sheet's state, for one service. Answers carrying a
/// `req` it did not send are ignored (every event goes to every client).
@MainActor
@Observable
final class Decouverte {
    let service: Service
    var serveurs: [ServeurSalons] = []
    /// The chosen server (no prefix); empty: the service's default.
    var serveur = ""
    var requete = ""
    private(set) var resultats: [SalonTrouve] = []
    /// The next page's cursor (empty: no more).
    private(set) var suivant = ""
    private(set) var total: Int64 = -1
    private(set) var partiel = false
    private(set) var recherche = false
    /// The last error (bilingual text from its code).
    var erreur: String?
    /// The channels being joined or left (ids with prefix).
    private(set) var enCours: Set<String> = []
    /// A join refused with `cle_requise`: asks for the key, then tries again.
    var cleDemandee: DemandeCle?

    struct DemandeCle: Identifiable, Equatable {
        let id: String
        /// An item id (with prefix), or empty when joining by name.
        let salon: String
        let nom: String
    }

    @ObservationIgnored var reqServeurs = ""
    @ObservationIgnored var reqRecherche = ""
    /// The running search asks for the next page (« Plus »).
    @ObservationIgnored private var rechercheSuite = false
    /// req → what was asked: the item id (with prefix), or « nom:<typed name> ».
    @ObservationIgnored var reqRejoindre: [String: String] = [:]
    /// req → conversation id (with prefix).
    @ObservationIgnored var reqQuitter: [String: String] = [:]

    init(_ s: Service) { service = s }

    func commencerRecherche(_ req: String, suite: Bool) {
        reqRecherche = req
        rechercheSuite = suite
        recherche = true
        erreur = nil
        if !suite {
            resultats = []
            suivant = ""
            total = -1
            partiel = false
        }
    }

    func recevoirServeurs(_ v: [String: Any]) {
        guard v.chaine("req") == reqServeurs else { return }
        serveurs = v.objets("items").map { ServeurSalons($0, service) }
        if serveur.isEmpty || !serveurs.contains(where: { $0.id == serveur }) {
            serveur = (serveurs.first(where: \.parDefaut) ?? serveurs.first)?.id ?? ""
        }
    }

    func recevoirSalons(_ v: [String: Any]) {
        guard v.chaine("req") == reqRecherche else { return }
        recherche = false
        let items = v.objets("items").map(SalonTrouve.init)
        if rechercheSuite {
            let ids = Set(resultats.map(\.id))
            resultats += items.filter { !ids.contains($0.id) }
        } else {
            resultats = items
        }
        suivant = v.chaine("next")
        total = v["total"] == nil ? -1 : v.entier("total")
        partiel = v.booleen("partial")
    }

    func commencer(_ id: String) { enCours.insert(id) }

    /// No search to make (Telegram without a query): no results, nothing running.
    func vider() {
        reqRecherche = ""
        recherche = false
        erreur = nil
        resultats = []
        suivant = ""
        total = -1
        partiel = false
    }

    /// `salon_rejoint` for one of our requests.
    func rejoint(_ req: String, conv: String) {
        guard let demande = reqRejoindre.removeValue(forKey: req) else { return }
        enCours.remove(demande)
        for i in resultats.indices where resultats[i].id == demande || resultats[i].id == conv {
            resultats[i].rejoint = true
        }
    }

    /// `salon_quitte` for one of our requests.
    func quitte(_ req: String, conv: String) {
        guard let c = reqQuitter.removeValue(forKey: req) else { return }
        enCours.remove(c)
        for i in resultats.indices where resultats[i].id == c || resultats[i].id == conv {
            resultats[i].rejoint = false
        }
    }

    /// An `error` of the directory; false when it is not an answer to us.
    func echec(_ v: [String: Any]) -> Bool {
        let req = v.chaine("req")
        let texte = texteErreurSalon(v.chaine("code"), v.chaine("text"), service: service, attente: v.entier("wait"))
        switch v.chaine("where") {
        case "serveurs_salons":
            guard !req.isEmpty, req == reqServeurs else { return false }
        case "chercher_salons":
            guard !req.isEmpty, req == reqRecherche else { return false }
            recherche = false
        case "rejoindre_salon":
            guard let demande = reqRejoindre.removeValue(forKey: req) else { return false }
            enCours.remove(demande)
            if v.chaine("code") == "cle_requise" {
                let nom = demande.hasPrefix("nom:") ? String(demande.dropFirst(4))
                    : (resultats.first { $0.id == demande }?.nom ?? demande)
                cleDemandee = DemandeCle(id: req, salon: demande.hasPrefix("nom:") ? "" : demande, nom: nom)
                return true
            }
        case "quitter_salon":
            guard let c = reqQuitter.removeValue(forKey: req) else { return false }
            enCours.remove(c)
        default:
            return false
        }
        erreur = texte
        return true
    }
}

/// The text of a directory error code (pont-irc/SALONS.md §4), else the bridge's text.
/// [attente]: the seconds Telegram asks to wait (FLOOD_WAIT, `wait`).
func texteErreurSalon(_ code: String, _ texte: String, service: Service? = nil, attente: Int64 = 0) -> String {
    if code == "limite", attente > 0, let service {
        return t("%s demande d'attendre %d s.").replacingOccurrences(of: "%s", with: service.titre)
            .replacingOccurrences(of: "%d", with: "\(attente)")
    }
    switch code {
    case "introuvable": return t("Ce salon est introuvable.")
    case "sur_invitation": return t("Ce salon est sur invitation seulement.")
    case "banni": return t("Tu es banni de ce salon.")
    case "inscription_requise": return t("Ce réseau exige un pseudo enregistré (identifie-toi auprès de NickServ).")
    case "cle_requise": return t("Ce salon demande une clé (mot de passe).")
    case "complet": return t("Ce salon est complet.")
    case "limite": return t("Limite atteinte : trop de salons ou trop de demandes. Réessaie plus tard.")
    case "non_connecte": return t("Ce serveur n'est pas connecté.")
    case "refuse": return texte.isEmpty ? t("Refusé par le serveur.") : texte
    case "non_pris_en_charge": return t("Ce service n'a pas de salons publics.")
    case "demande_envoyee": return t("Demande envoyée : un administrateur doit l'accepter.")
    case "lien_invalide": return t("Ce lien d'invitation est expiré ou invalide.")
    default: return texte.isEmpty ? t("Erreur inconnue.") : texte
    }
}
