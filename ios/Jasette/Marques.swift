// Jasette iOS — the user's marks (PROTOCOLE.md §5.5): Head, favorites,
// pinned, Jasette's archives, private, automatic grouping corrections,
// mute, spam, trash, cacher_apres_jours, ordre_services; and how this
// device changes them (Android's Marques.kt, much smaller).
//
// The server is the source: iOS keeps no copy of its own. A change is an
// idempotent operation (« put X in favorites », never « toggle »): it
// shows at once (the server's marks plus the operations not yet
// confirmed), then goes out in a `marques` frame carrying only the fields
// it touched, with the last version received (an absent field does not
// change). One frame in flight at a time; what changes meanwhile goes
// with the next one. A refused frame (stale version) or a lost connection:
// its operations are replayed on the server's new marks and sent again.

import Foundation

/// The marks as the server sends them (what iOS reads of them).
struct Marques: Equatable {
    var head: [String] = []
    var favoris: [String] = []
    var epingles: [String] = []
    var archives: [String] = []
    var privees: [String] = []
    /// `groupes_auto`: id → codes, promos, rdv, argent, avis or aucun.
    var groupesAuto: [String: String] = [:]
    /// `sourdine`: id → expiry (ms), 0 = until turned back on.
    var sourdine: [String: Int64] = [:]
    /// `spam`: id → time of marking (ms).
    var spam: [String: Int64] = [:]
    /// `poubelle`: id → time (ms), negative once emptied.
    var poubelle: [String: Int64] = [:]
    var cacherApresJours = 0
    var ordreServices: [String] = []
    /// `personnes`: conversations linked by hand into a person (the card, Personnes.swift).
    var personnes: [Personne] = []
    /// `personnes_refus`: the « Pas la même personne » pairs, sorted.
    var personnesRefus: [Refus] = []
    /// `contacts_perso`: the name and photo chosen by hand (the card's pencil); a group: its photo only.
    var contactsPerso: [String: ContactPerso] = [:]
    /// `notes_services`: where « Quoi de neuf ? » publishes (["tout"]: every compatible service).
    var notesServices: [String] = ["tout"]
    /// `moods`: id → Mood name; `emojis`: id → quick emoji (Mood.swift).
    var moods: [String: String] = [:]
    var emojis: [String: String] = [:]
    /// `notes_contacts`: « Afficher les notes de mes contacts » (the contacts' Instagram notes are relayed; absent = true).
    var notesContacts = true
    /// `garder_archives`: « Garder les conversations archivées hors de la boîte de réception » (false by default).
    var garderArchives = false
    /// `presence_en_ligne`: « Afficher qui est en ligne et qui écrit » (absent = true).
    var presenceEnLigne = true
    /// `sons_conversation`: the open conversation's sound set, « bulle », « bois », « verre » or « aucun » (Sons.swift).
    var sonsConversation = "bulle"
    /// `notes_musique`: the device that shares what Spotify plays (Android only; read here, never changed).
    var notesMusique = ""
    /// `stories`: « Afficher les stories Facebook et Instagram » (false by default; the server passes it to the bridges).
    var stories = false
    /// `stories_ouvertes`: id → time (ms) of the most recent story opened from Jasette (§5.15, Stories.swift).
    var storiesOuvertes: [String: Int64] = [:]

    /// The conversations linked in a person card.
    var lieesAUnePersonne: Set<String> { Set(personnes.flatMap(\.convs)) }

    init() {}

    init(_ m: [String: Any]) {
        func uniques(_ l: [String]) -> [String] {
            var vus = Set<String>()
            return l.filter { !$0.isEmpty && vus.insert($0).inserted }
        }
        func nombres(_ k: String) -> [String: Int64] {
            var r: [String: Int64] = [:]
            for (id, v) in m.objet(k) ?? [:] where !id.isEmpty {
                if let n = v as? NSNumber { r[id] = n.int64Value }
            }
            return r
        }
        head = uniques(m.chaines("head"))
        favoris = uniques(m.chaines("favoris"))
        epingles = uniques(m.chaines("epingles"))
        archives = uniques(m.chaines("archives"))
        privees = uniques(m.chaines("privees"))
        var g: [String: String] = [:]
        for (id, v) in m.objet("groupes_auto") ?? [:] {
            if let s = v as? String, GroupeAuto.correctionValide(s) { g[id] = s }
        }
        groupesAuto = g
        sourdine = nombres("sourdine")
        spam = nombres("spam").filter { $0.value >= 0 }
        poubelle = nombres("poubelle").filter { $0.value != 0 }
        let j = Int(m.entier("cacher_apres_jours"))
        cacherApresJours = j < 0 || j > 3650 ? 0 : j
        ordreServices = uniques(m.chaines("ordre_services"))
        personnes = Personnes.nettoyer(m.objets("personnes").map {
            Personne(id: $0.chaine("id"), convs: $0.chaines("convs"), principal: $0.chaine("principal"))
        })
        personnesRefus = Personnes.nettoyerRefus(((m["personnes_refus"] as? [Any]) ?? []).compactMap { p in
            guard let l = p as? [Any], l.count == 2, let a = l[0] as? String, let b = l[1] as? String else { return nil }
            return Refus(a, b)
        })
        var c: [String: ContactPerso] = [:]
        for (id, v) in m.objet("contacts_perso") ?? [:] {
            guard let e = v as? [String: Any] else { continue }
            c[id] = ContactPerso(nom: e.chaine("nom"), photo: e.chaine("photo"), google: e.booleen("google"))
        }
        contactsPerso = ContactsPerso.nettoyer(c)
        if m["notes_services"] is [Any] { notesServices = servicesNotes(m.chaines("notes_services")) }
        notesContacts = m["notes_contacts"] == nil ? true : m.booleen("notes_contacts")
        garderArchives = m.booleen("garder_archives")
        presenceEnLigne = m["presence_en_ligne"] == nil ? true : m.booleen("presence_en_ligne")
        // A boolean from the first clients: true « bulle », false « aucun »; an unknown name: « bulle ».
        if let b = m["sons_conversation"] as? Bool {
            sonsConversation = b ? "bulle" : "aucun"
        } else if let j = m["sons_conversation"] as? String {
            sonsConversation = Sons.JEUX.contains { $0.0 == j } ? j : "bulle"
        }
        stories = m.booleen("stories")
        storiesOuvertes = nombres("stories_ouvertes").filter { !$0.key.isEmpty && $0.value > 0 }
        notesMusique = m.chaine("notes_musique")
        moods = Marques.moodsDe(m, "moods", max: 64)
        emojis = Marques.moodsDe(m, "emojis", max: 32)
    }

    /// A field of the frame, as the protocol names it.
    enum Champ: String {
        case head, favoris, epingles, archives, privees
        case groupesAuto = "groupes_auto"
        case sourdine, spam, poubelle
        case cacherApresJours = "cacher_apres_jours"
        case ordreServices = "ordre_services"
        case personnes
        case personnesRefus = "personnes_refus"
        case contactsPerso = "contacts_perso"
        case notesServices = "notes_services"
        case moods, emojis
        case notesContacts = "notes_contacts"
        case garderArchives = "garder_archives"
        case presenceEnLigne = "presence_en_ligne"
        case sonsConversation = "sons_conversation"
        case stories
        case storiesOuvertes = "stories_ouvertes"
    }

    /// The value of [c] for the frame.
    func valeur(_ c: Champ) -> Any {
        switch c {
        case .head: return head
        case .favoris: return favoris
        case .epingles: return epingles
        case .archives: return archives
        case .privees: return privees
        case .groupesAuto: return groupesAuto
        case .sourdine: return sourdine.mapValues { NSNumber(value: $0) }
        case .spam: return spam.mapValues { NSNumber(value: $0) }
        case .poubelle: return poubelle.mapValues { NSNumber(value: $0) }
        case .cacherApresJours: return cacherApresJours
        case .ordreServices: return ordreServices
        case .personnes:
            return personnes.map { p -> [String: Any] in
                var o: [String: Any] = ["id": p.id, "convs": p.convs]
                if !p.principal.isEmpty { o["principal"] = p.principal }
                return o
            }
        case .personnesRefus: return personnesRefus.map { [$0.a, $0.b] }
        case .contactsPerso:
            return contactsPerso.mapValues { c -> [String: Any] in
                var e: [String: Any] = [:]
                if !c.nom.isEmpty { e["nom"] = c.nom }
                if !c.photo.isEmpty { e["photo"] = c.photo }
                if c.google { e["google"] = true }
                return e
            }
        case .notesServices: return notesServices
        case .moods: return moods
        case .emojis: return emojis
        case .notesContacts: return notesContacts
        case .garderArchives: return garderArchives
        case .presenceEnLigne: return presenceEnLigne
        case .sonsConversation: return sonsConversation
        case .stories: return stories
        case .storiesOuvertes: return storiesOuvertes.mapValues { NSNumber(value: $0) }
        }
    }

    /// Puts [id] at the end of [l] ([oui]) or takes it out.
    static func poser(_ l: inout [String], _ id: String, _ oui: Bool) {
        if oui { if !l.contains(id) { l.append(id) } } else { l.removeAll { $0 == id } }
    }
}

/// A change to the marks: the fields it touches and what it does (idempotent).
struct OpMarque {
    let champs: Set<Marques.Champ>
    let appliquer: (inout Marques) -> Void
}

/// The time now, in ms.
func maintenantMs() -> Int64 { Int64(Date().timeIntervalSince1970 * 1000) }

extension Depot {
    // MARK: - Reading

    var epingles: [String] { marques.epingles }
    var head: [String] { marques.head }
    var favoris: [String] { marques.favoris }
    var cacherApresJours: Int { marques.cacherApresJours }
    var ordreServices: [String] { marques.ordreServices }

    func estEpinglee(_ id: String) -> Bool { marques.epingles.contains(id) }
    func estFavori(_ id: String) -> Bool { marques.favoris.contains(id) }
    func estDansHead(_ id: String) -> Bool { marques.head.contains(id) }
    func estPrivee(_ id: String) -> Bool { marques.privees.contains(id) }
    func estSpam(_ id: String) -> Bool { marques.spam[id] != nil }

    /// Muted right now (a past expiry no longer counts).
    func estEnSourdine(_ id: String) -> Bool {
        guard let t = marques.sourdine[id] else { return false }
        return t == 0 || t > maintenantMs()
    }

    /// Hidden by the trash: nothing newer than the moment it was put there (or emptied).
    func enPoubelle(_ c: Conv) -> Bool {
        guard let t = marques.poubelle[c.id] else { return false }
        return c.time <= abs(t)
    }

    /// Archived by Jasette (`archives` mark): only for the services that cannot archive.
    func archiveeJasette(_ id: String) -> Bool {
        !Service.de(id).archiveNatif && marques.archives.contains(id)
    }

    /// Out of the inbox and silent: spam or trash.
    func estEcartee(_ c: Conv) -> Bool { estSpam(c.id) || enPoubelle(c) }

    // MARK: - Changing (the conversation's menu)

    func poserHead(_ id: String, _ oui: Bool) {
        changerMarques([.head]) { Marques.poser(&$0.head, id, oui) }
    }

    func poserFavori(_ id: String, _ oui: Bool) {
        changerMarques([.favoris]) { Marques.poser(&$0.favoris, id, oui) }
    }

    func poserEpingle(_ id: String, _ oui: Bool) {
        changerMarques([.epingles]) { Marques.poser(&$0.epingles, id, oui) }
    }

    /// Moves a favorite up (-1) or down (+1) one step (Android's `deplacerFavori`).
    func deplacerFavori(_ id: String, _ sens: Int) {
        changerMarques([.favoris]) { m in
            guard let i = m.favoris.firstIndex(of: id) else { return }
            let j = i + sens
            guard j >= 0, j < m.favoris.count else { return }
            m.favoris.swapAt(i, j)
        }
    }

    /**
     * Favoris > « Réorganiser »: [visibles] (the favorites shown, in their order)
     * after a drag from [de] to [vers]; the hidden ones keep their place. The
     * order is the shared `favoris` mark.
     */
    func deplacerFavoris(_ visibles: [String], de: IndexSet, vers: Int) {
        var v = visibles
        v.move(fromOffsets: de, toOffset: vers)
        guard v != visibles else { return }
        let ordre = v
        changerMarques([.favoris]) { m in
            let places = Set(ordre)
            let presents = ordre.filter { m.favoris.contains($0) }
            var i = 0
            m.favoris = m.favoris.map { id in
                guard places.contains(id), i < presents.count else { return id }
                defer { i += 1 }
                return presents[i]
            }
        }
    }

    /// The manual correction of the automatic grouping (`aucun`: never grouped).
    func corrigerGroupe(_ id: String, _ valeur: String) {
        guard GroupeAuto.correctionValide(valeur) else { return }
        changerMarques([.groupesAuto]) { $0.groupesAuto[id] = valeur }
    }

    /// « Marquer comme spam »: the mark, an endless mute, out of the Head, favorites and pinned.
    func marquerSpam(_ id: String) {
        let t = maintenantMs()
        changerMarques([.spam, .sourdine, .head, .favoris, .epingles]) { m in
            if m.spam[id] == nil { m.spam[id] = t }
            m.sourdine[id] = 0
            Marques.poser(&m.head, id, false)
            Marques.poser(&m.favoris, id, false)
            Marques.poser(&m.epingles, id, false)
        }
    }

    /// « Ce n'est pas du spam »: the mark goes, and the endless mute set with it.
    func pasSpam(_ id: String) {
        changerMarques([.spam, .sourdine]) { m in
            guard m.spam.removeValue(forKey: id) != nil else { return }
            if m.sourdine[id] == 0 { m.sourdine[id] = nil }
        }
    }

    /// « Supprimer » (into Jasette's trash, never deleted at the service): out of the Head, favorites and pinned.
    func effacer(_ id: String) {
        let t = max(maintenantMs(), conv(id)?.time ?? 0, 1)
        changerMarques([.poubelle, .head, .favoris, .epingles]) { m in
            m.poubelle[id] = t
            Marques.poser(&m.head, id, false)
            Marques.poser(&m.favoris, id, false)
            Marques.poser(&m.epingles, id, false)
        }
    }

    /// « Remettre »: out of the trash.
    func remettre(_ id: String) {
        changerMarques([.poubelle]) { $0.poubelle[id] = nil }
    }

    /// « Vider »: what is in the trash is listed nowhere any more (negative time); what came back leaves the mark.
    func viderPoubelle() {
        var dernieres: [String: Int64] = [:]
        for id in marques.poubelle.keys { dernieres[id] = conv(id)?.time ?? 0 }
        changerMarques([.poubelle]) { m in
            var r: [String: Int64] = [:]
            for (k, v) in m.poubelle where v < 0 || (dernieres[k] ?? 0) <= v { r[k] = v > 0 ? -v : v }
            m.poubelle = r
        }
    }

    /// The trash's conversations still hidden and not emptied, most recently put there first.
    var dansLaPoubelle: [String] {
        marques.poubelle.filter { $0.value > 0 && (conv($0.key)?.time ?? 0) <= $0.value }
            .sorted { $0.value != $1.value ? $0.value > $1.value : $0.key < $1.key }.map(\.key)
    }

    /// Already emptied conversations still hidden (until the person writes again).
    var videesCachees: Int {
        marques.poubelle.filter { $0.value < 0 && (conv($0.key)?.time ?? 0) <= -$0.value }.count
    }

    /// « Cacher les conversations plus anciennes de la boîte de réception » (0: show everything).
    func choisirCacherApresJours(_ j: Int) {
        changerMarques([.cacherApresJours]) { $0.cacherApresJours = j < 0 || j > 3650 ? 0 : j }
    }

    /// « Garder les conversations archivées hors de la boîte de réception » (shared by the server).
    func choisirGarderArchives(_ oui: Bool) {
        changerMarques([.garderArchives]) { $0.garderArchives = oui }
    }

    /// « Afficher qui est en ligne et qui écrit » (the server passes it to the bridges).
    func choisirPresenceEnLigne(_ oui: Bool) {
        changerMarques([.presenceEnLigne]) { $0.presenceEnLigne = oui }
    }

    /// « Afficher les notes de mes contacts » (the server passes it to the Instagram bridge).
    func choisirNotesContacts(_ oui: Bool) {
        changerMarques([.notesContacts]) { $0.notesContacts = oui }
    }

    /// Réglages > Sons: the conversation sound set (shared by the server).
    func choisirSons(_ jeu: String) {
        changerMarques([.sonsConversation]) { $0.sonsConversation = jeu }
    }

    /// « Afficher les stories Facebook et Instagram » (the server passes it to the bridges).
    func choisirStories(_ oui: Bool) {
        changerMarques([.stories]) { $0.stories = oui }
    }

    /// The service order (Settings > « Dans la boîte de réception »).
    func choisirOrdreServices(_ l: [Service]) {
        let cles = l.map(\.cle)
        changerMarques([.ordreServices]) { $0.ordreServices = cles }
    }

    /// Mutes [ids] until [echeance] (ms, 0: until turned back on), or turns them back on (nil); `sourdine` mark.
    func poserSourdine(_ ids: [String], _ echeance: Int64?) {
        let maintenant = maintenantMs()
        changerMarques([.sourdine]) { m in
            for id in ids where !id.isEmpty { m.sourdine[id] = echeance }
            // Like the server: nothing expired is kept.
            m.sourdine = m.sourdine.filter { $0.value == 0 || $0.value > maintenant }
        }
    }

    /// The common expiry of several conversations (the card): 0 if one is endless, otherwise the furthest; nil: none muted.
    func echeanceSourdine(_ ids: [String]) -> Int64? {
        let l = ids.filter { estEnSourdine($0) }.compactMap { marques.sourdine[$0] }
        if l.isEmpty { return nil }
        return l.contains(0) ? 0 : l.max()
    }

    /// Makes private (at the end of the list) or not any more (`privees` mark, the Private list).
    func rendrePrivee(_ id: String, _ oui: Bool) {
        changerMarques([.privees]) { Marques.poser(&$0.privees, id, oui) }
    }

    /// All private ones become normal again (the Private list turned off).
    func remettrePrivees() {
        changerMarques([.privees]) { $0.privees = [] }
    }

    /// Jasette's archives (services that cannot archive): at the end of the list, or out of it.
    func archiverJasette(_ id: String, _ oui: Bool) {
        changerMarques([.archives]) { Marques.poser(&$0.archives, id, oui) }
    }

    // MARK: - Syncing (§5.5)

    /// A change made here: shown at once, sent when possible.
    func changerMarques(_ champs: Set<Marques.Champ>, _ f: @escaping (inout Marques) -> Void) {
        guard config != nil else { return }
        let op = OpMarque(champs: champs, appliquer: f)
        attenteMarques.append(op)
        var m = marques
        f(&m)
        marques = m
        pousserMarques()
    }

    /// The marks shown: the server's, plus our operations not yet confirmed.
    func recalculerMarques() {
        var m = marquesServeur
        for op in (enVolMarques?.ops ?? []) + attenteMarques { op.appliquer(&m) }
        if m != marques { marques = m }
    }

    /// A `marques` frame from the main server (replay, broadcast, or the answer to ours).
    func recevoirMarques(_ m: [String: Any]) {
        marquesServeur = Marques(m)
        versionMarques = m.entier("version")
        if let vol = enVolMarques, let id = m["id"] as? NSNumber, id.intValue == vol.id {
            enVolMarques = nil
            // Refused (stale version that would have emptied a list): replayed on the server's marks.
            if !m.chaine("refus").isEmpty { attenteMarques = vol.ops + attenteMarques }
        }
        marquesRecues = true
        recalculerMarques()
        pousserMarques()
    }

    /// The connection dropped: the frame in flight will be sent again after the replay.
    func marquesCoupees() {
        if let vol = enVolMarques {
            attenteMarques = vol.ops + attenteMarques
            enVolMarques = nil
        }
    }

    /// Sends the waiting operations (only the fields they touch), one frame at a time.
    func pousserMarques() {
        guard enVolMarques == nil, !attenteMarques.isEmpty, marquesRecues, etatLien == .branche else { return }
        var m = marquesServeur
        for op in attenteMarques { op.appliquer(&m) }
        var corps: [String: Any] = [:]
        for c in Set(attenteMarques.flatMap(\.champs)) { corps[c.rawValue] = m.valeur(c) }
        idMarques += 1
        corps["version"] = NSNumber(value: versionMarques)
        corps["id"] = idMarques
        guard envoyerMarques(corps) else { return }
        enVolMarques = (idMarques, attenteMarques)
        attenteMarques = []
    }
}
