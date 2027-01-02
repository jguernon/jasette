// Jasette iOS — « Nouveau message »: the people search in the bridges
// (`search`), opening or starting a conversation (`new`) and creating a
// group (`create_group`, PROTOCOLE.md §5.6 bis). Like Android's
// NouveauGroupe.kt (ChoixNouveau) and Depot.chercherContacts /
// nouvelleConversation / creerGroupe. iOS doesn't read the phone's
// contacts: Google Messages' own contact search (its bridge) stands in.

import Foundation
import Observation

/// A person found by a bridge (`search`): prefixed id, name.
struct Trouve: Identifiable, Equatable {
    let id: String
    let nom: String
}

extension Service {
    /// « Nouveau message » can start a conversation here (`new`). Slack and GroupMe only reopen a known one.
    var nouvelles: Bool { accepte("new") && self != .slack && self != .groupme && self != .claude }

    /// The bridge can create a group (§5.6 bis). X, Bluesky, Reddit, LinkedIn: no; nor the ones Android refuses.
    var creeGroupes: Bool {
        accepte("create_group") && ![.x, .bluesky, .reddit, .linkedin, .irc, .matrix, .xmpp].contains(self)
    }

    /// « Nouveau message » queries this bridge (`search`).
    var cherchePersonnes: Bool {
        [.google, .messenger, .instagram, .threads, .whatsapp, .signal, .telegram, .bluesky, .discord, .reddit, .tiktok, .linkedin,
         .irc, .matrix, .mastodon, .xmpp, .zulip, .snapchat].contains(self)
    }

    /// A typed number is also searched in this bridge (not at Meta).
    var chercheNumeros: Bool { [.google, .whatsapp, .signal].contains(self) }

    /// The group's name is taken at creation (Instagram: no).
    var nommeGroupes: Bool { self != .instagram }

    /// The detail under a person found: the new conversation in its service.
    var nouvelleConversation: String {
        switch self {
        case .google: return t("Nouveau message par Google Messages")
        case .claude: return "Claude"
        default: return t("Nouvelle conversation \(titre)")
        }
    }
}

/**
 * The screen's choices: the service chip (nil: « Tout »), group mode and the
 * chosen people (prefixed id, name). A group stays on one service, that of
 * the first person chosen. Android's ChoixNouveau.
 */
func profilFil(_ id: String) -> String {
    let brut = Service.de(id).sansPrefixe(id)
    guard let fin = brut.firstIndex(of: "~"), let n = Int(brut[..<fin]), n > 1 else { return "1" }
    return String(n)
}

private func idSansProfil(_ id: String) -> String {
    let brut = Service.de(id).sansPrefixe(id)
    let profil = profilFil(id)
    return profil == "1" ? brut : String(brut.dropFirst(profil.count + 1))
}

struct ChoixNouveau: Equatable {
    var compte: String?

    func montreId(_ id: String) -> Bool {
        montre(Service.de(id)) && (compte == nil || compte == profilFil(id))
            && (choisis.first.map { profilFil($0.id) == profilFil(id) } ?? true)
    }
    var filtre: Service?
    var groupe = false
    var choisis: [Trouve] = []

    /// The group's service: that of the first person chosen.
    var verrou: Service? { choisis.first.map { Service.de($0.id) } }

    func pucePermise(_ s: Service?, _ n: String? = nil) -> Bool {
        verrou == nil || (s == verrou && (n == nil || n == choisis.first.map { profilFil($0.id) }))
    }

    /// A chip; « Tout » or a service without groups leaves group mode.
    func avecFiltre(_ s: Service?, _ n: String? = nil) -> ChoixNouveau {
        guard pucePermise(s, n) else { return self }
        var c = self
        c.filtre = s
        c.compte = n
        if c.groupe && !c.groupeOffert {
            c.groupe = false
            c.choisis = []
        }
        return c
    }

    /// « Créer un groupe »: only on a service chip whose bridge creates groups.
    var groupeOffert: Bool { filtre?.creeGroupes ?? false }

    func basculerGroupe() -> ChoixNouveau {
        var c = self
        if groupe {
            c.groupe = false
            c.choisis = []
        } else if groupeOffert {
            c.groupe = true
        }
        return c
    }

    func estChoisi(_ id: String) -> Bool { choisis.contains { $0.id == id } }

    /// Adds a person, or removes them; refused (unchanged) for another service, a group, a service without groups.
    func basculer(_ id: String, _ nom: String) -> ChoixNouveau {
        var c = self
        if estChoisi(id) {
            c.choisis.removeAll { $0.id == id }
            return c
        }
        let s = Service.de(id)
        if !montreId(id) || ChoixNouveau.idGroupe(id) || !s.creeGroupes || (verrou != nil && verrou != s) || choisis.count >= 50 { return self }
        c.choisis.append(Trouve(id: id, nom: nom))
        c.filtre = s
        return c
    }

    /// Long press: group mode starts with this person, on their service; nil if they can't be in a group.
    func commencer(_ id: String, _ nom: String) -> ChoixNouveau? {
        let s = Service.de(id)
        if ChoixNouveau.idGroupe(id) || !s.creeGroupes { return nil }
        if groupe && verrou == s { return basculer(id, nom) }
        var c = self
        c.groupe = true
        c.filtre = s
        c.compte = profilFil(id)
        c.choisis = [Trouve(id: id, nom: nom)]
        return c
    }

    /// Are this service's results shown (and its bridge searched)?
    func montre(_ s: Service) -> Bool { (filtre == nil || filtre == s) && (!groupe || s.creeGroupes) }

    /// The members for `create_group`: ids without the service prefix.
    var membres: [String] { choisis.map { Service.de($0.id).sansPrefixe($0.id) } }

    /// « Suivant »: at least two people.
    var pret: Bool { groupe && choisis.count >= 2 }

    /// The services whose bridge sets the group's photo at creation (`photo`).
    static var photoGroupe: Set<Service> { PhotoCarree.servicesGroupe }

    /**
     * The member id (prefixed) of an existing one-to-one conversation; nil when
     * the conversation's id isn't the person's (Instagram, Discord) or a group.
     */
    static func membreDeConv(_ c: Conv) -> String? {
        if c.group || c.large { return nil }
        let brut = idSansProfil(c.id)
        switch c.service {
        case .google:
            let n = c.number.trimmingCharacters(in: .whitespaces)
            return n.isEmpty ? nil : n
        case .messenger: return !brut.isEmpty && brut.allSatisfy(\.isNumber) ? c.id : nil
        case .whatsapp: return brut.hasSuffix("@s.whatsapp.net") || brut.hasSuffix("@lid") ? c.id : nil
        case .signal: return idGroupe(c.id) ? nil : c.id
        case .telegram: return brut.hasPrefix("u") ? c.id : nil
        default: return nil
        }
    }

    /// A result that is a group, not a person (it can't be a member).
    static func idGroupe(_ id: String) -> Bool {
        let s = Service.de(id)
        let brut = idSansProfil(id)
        switch s {
        case .whatsapp: return brut.hasSuffix("@g.us") || brut.hasSuffix("@newsletter") || brut.hasSuffix("@broadcast")
        case .signal: return brut.count == 44 && !brut.contains("-") && !brut.hasPrefix("+")
        case .telegram: return brut.hasPrefix("g") || brut.hasPrefix("c")
        default: return false
        }
    }

    /**
     * The services that can open a conversation with [texte] typed as an
     * address (`new` resolves it): Matrix `@jo:matrix.org`, Mastodon
     * `@jo@mastodon.social`, XMPP or Zulip `jo@example.org`, IRC `libera/nick`.
     */
    static func adressesDirectes(_ texte: String) -> [Service] {
        let q = texte.trimmingCharacters(in: .whitespaces)
        guard q.count >= 3 else { return [] }
        func ok(_ motif: String) -> Bool { q.range(of: motif, options: .regularExpression) != nil }
        var l: [Service] = []
        if ok(#"^[^/\s]+/[^/\s]+$"#) { l.append(.irc) }
        if ok(#"^@[^:\s]+:[^\s]+$"#) { l.append(.matrix) }
        if ok(#"^@[^@\s]+@[^@\s]+\.[^@\s]+$"#) { l.append(.mastodon) }
        if ok(#"^[^@\s/]+@[^@\s/]+\.[^@\s/]+$"#) { l.append(contentsOf: [.xmpp, .zulip]) }
        return l
    }
}

/// The people search's state (results per service, the last query) and what waits for the bridge.
@MainActor
@Observable
final class RechercheContacts {
    /// The people found, each service's results replacing its own.
    private(set) var resultats: [Trouve] = []
    /// Google: the number of a contact found (« Contact · numéro »).
    private(set) var numeros: [String: String] = [:]
    /// Whose result it is (id → account), where a service has several accounts.
    private(set) var comptes: [String: String] = [:]
    @ObservationIgnored private(set) var requete = ""
    @ObservationIgnored private var services: Set<Service>?
    /// A `new` or `create_group` sent from here: the `conversation` with `open` that answers it opens.
    @ObservationIgnored var ouverture: (service: Service, quand: Date)?
    /// The Mood, quick emoji and local photo of a group being created, put on it when it opens (2 min).
    @ObservationIgnored var groupeAttendu: GroupeAttendu?

    struct GroupeAttendu {
        let service: Service
        let mood: String?
        let emoji: String?
        let photoLocale: String?
        let depuis: Date
    }

    /// Starts a query; false when nothing changes.
    func commencer(_ q: String, _ montre: Set<Service>?) -> Bool {
        if q == requete && montre == services { return false }
        requete = q
        services = montre
        resultats = []
        numeros = [:]
        comptes = [:]
        return true
    }

    func recevoir(_ v: [String: Any], _ service: Service) {
        guard v.chaine("query") == requete else { return }
        var vus = Set<String>()
        var trouves: [Trouve] = []
        for o in v.objets("items") {
            let id = o.chaine("id"), nom = o.chaine("name")
            guard !id.isEmpty, !nom.isEmpty, vus.insert(id).inserted else { continue }
            if service == .google { numeros[id] = o.chaine("number").isEmpty ? id : o.chaine("number") }
            comptes[id] = o.chaine("account").isEmpty ? nil : o.chaine("account")
            trouves.append(Trouve(id: id, nom: nom))
        }
        resultats = resultats.filter { Service.de($0.id) != service } + trouves
    }
}

extension Depot {
    /// The service is linked (whatever its current state).
    func associe(_ s: Service) -> Bool {
        // Only a service the servers offer (a state kept from before is not enough).
        guard services.contains(s.cle), let e = etats[s.cle] else { return false }
        return e != "unpaired"
    }

    func pret(_ s: Service) -> Bool { etats[s.cle] == "ready" }

    /**
     * « À : » changed: each ready bridge that searches people (only the chip's)
     * receives `search`; a number only where numbers are searched.
     */
    func chercherContacts(_ texte: String, montre: Set<Service>? = nil) {
        let q = texte.trimmingCharacters(in: .whitespaces)
        guard recherche.commencer(q, montre), q.count >= 2 else { return }
        let numero = estNumero(q)
        for s in servicesMontres where pret(s) && s.cherchePersonnes && s.accepte("search") {
            if let montre, !montre.contains(s) { continue }
            if numero && !s.chercheNumeros { continue }
            commande(s, ["cmd": "search", "text": q])
        }
    }

    /// Opens (or starts) the conversation with a number, an address or a person found (`new`); the bridge opens it.
    func nouvelleConversation(_ s: Service, _ numero: String) {
        recherche.ouverture = (s, Date())
        commande(s, ["cmd": "new", "number": s.sansPrefixe(numero)])
    }

    /**
     * `create_group` (§5.6 bis): [membres] without prefix. [jpeg]: the chosen photo,
     * uploaded first and given to the bridge when it sets it, otherwise kept by
     * Jasette for the group (`contacts_perso`) once it opens. Returns an error text, or nil.
     */
    func creerGroupe(_ s: Service, membres: [String], nom: String, jpeg: Data?, mood: String? = nil, emoji: String? = nil) async -> String? {
        var cmd: [String: Any] = ["cmd": "create_group", "members": membres, "name": nom.trimmingCharacters(in: .whitespaces)]
        var locale: String?
        if let jpeg {
            let reelle = ChoixNouveau.photoGroupe.contains(s)
            guard let chemin = try? await televerser(jpeg, nom: PhotoCarree.nom(jpeg), garder: reelle ? nil : "contact", vers: reelle ? s : nil) else {
                return t("La photo du groupe n'a pas pu être envoyée")
            }
            if reelle { cmd["photo"] = chemin } else { locale = chemin }
        }
        recherche.groupeAttendu = mood != nil || emoji != nil || locale != nil
            ? RechercheContacts.GroupeAttendu(service: s, mood: mood, emoji: emoji, photoLocale: locale, depuis: Date()) : nil
        recherche.ouverture = (s, Date())
        commande(s, cmd)
        return nil
    }

    /**
     * A `conversation` with `open: true`: the answer to `new` or `create_group`
     * sent from this device (within 2 minutes) opens it; a group being created
     * gets its Mood, quick emoji and local photo.
     */
    func conversationOuverte(_ c: Conv, _ service: Service) {
        guard let o = recherche.ouverture, o.service == service, Date().timeIntervalSince(o.quand) < 120 else { return }
        recherche.ouverture = nil
        if let g = recherche.groupeAttendu, g.service == service, c.group, Date().timeIntervalSince(g.depuis) < 120 {
            recherche.groupeAttendu = nil
            if let p = g.photoLocale { poserPhotoLocaleGroupe(c.id, p) }
            if g.mood != nil || g.emoji != nil { poserMoodEtEmoji(c.id, mood: g.mood, emoji: g.emoji, reaction: reactionParDefaut(c.id)) }
        }
        if !estPrivee(c.id) { aOuvrir = c.id }
    }
}
