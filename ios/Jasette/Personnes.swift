// Jasette iOS — the person card's matching and the names and photos
// chosen by hand (Android's Personnes.kt and ContactsPerso.kt, same rules,
// PROTOCOLE.md §5.5 « Règle des personnes » and « Règle des contacts perso »):
// - certain: the same phone number (Google, WhatsApp, Signal, Telegram);
// - suggested: a very close name (iOS reads no phone contacts);
// - links made by hand (`personnes`), refusals (`personnes_refus`) and the
//   name and photo chosen by hand (`contacts_perso`) are shared marks.

import Foundation

/// One-to-one conversations, linked by hand, that are the same person.
struct Personne: Equatable {
    var id: String
    var convs: [String]
    var principal: String = ""
}

/// A « Pas la même personne » pair, ordered (the smallest id first).
struct Refus: Equatable {
    let a: String
    let b: String

    init(_ x: String, _ y: String) {
        if y < x { a = y; b = x } else { a = x; b = y }
    }
}

/// A person's name (empty: the service's) and photo (a server path, empty: the service's);
/// [google]: also saved to Google Contacts (by an Android phone).
struct ContactPerso: Equatable {
    var nom = ""
    var photo = ""
    var google = false
}

private func octets(_ s: String) -> Int { s.utf8.count }

enum Personnes {
    /// Like the server: unique ids (64 bytes), each conversation in one person, 2 to 32 conversations, 2000 people.
    static func nettoyer(_ l: [Personne]) -> [Personne] {
        var r: [Personne] = []
        var vues = Set<String>()
        for p in l {
            if p.id.isEmpty || octets(p.id) > 64 || r.contains(where: { $0.id == p.id }) { continue }
            var convs: [String] = []
            for c in p.convs {
                if c.isEmpty || octets(c) > 512 || vues.contains(c) || convs.contains(c) { continue }
                if convs.count >= 32 { break }
                convs.append(c)
            }
            if convs.count < 2 { continue }
            vues.formUnion(convs)
            r.append(Personne(id: p.id, convs: convs, principal: convs.contains(p.principal) ? p.principal : ""))
            if r.count >= 2000 { break }
        }
        return r
    }

    /// Like the server: pairs of two different ids, ordered, no duplicates, 5000 at most.
    static func nettoyerRefus(_ l: [Refus]) -> [Refus] {
        var r: [Refus] = []
        for p in l where !p.a.isEmpty && !p.b.isEmpty && p.a != p.b {
            if !r.contains(p) { r.append(p) }
            if r.count >= 5000 { break }
        }
        return r
    }

    /// A fresh person id: "p", the time in ms, and a bit of randomness.
    static func nouvelId() -> String {
        "p\(maintenantMs())\(String(format: "%04x", Int.random(in: 0...0xffff)))"
    }
}

/// `notes_services` as the server keeps it: ["tout"] when empty or containing « tout ».
func servicesNotes(_ l: [String]) -> [String] {
    var vus = Set<String>()
    let n = l.filter { !$0.isEmpty && octets($0) <= 32 && vus.insert($0).inserted }.prefix(32)
    return n.isEmpty || n.contains("tout") ? ["tout"] : Array(n)
}

// MARK: - Matching

/// Lowercase and without accents (Android's `plier`).
func plier(_ s: String) -> String {
    s.lowercased().decomposedStringWithCanonicalMapping.unicodeScalars
        .filter { $0.properties.generalCategory != .nonspacingMark }
        .reduce(into: "") { $0.unicodeScalars.append($1) }
}

/// A phone number written as such (3 digits at least, only digits and « +-(). »).
func estNumero(_ s: String) -> Bool {
    s.filter(\.isNumber).count >= 3 && s.allSatisfy { $0.isNumber || " +-().".contains($0) }
}

/// A number in E.164, North American style without a country code; nil under 7 digits or beyond 15.
func e164(_ s: String) -> String? {
    let t = s.trimmingCharacters(in: .whitespaces)
    if t.contains(where: \.isLetter) { return nil }
    var chiffres = t.filter { $0 >= "0" && $0 <= "9" }
    let plus = t.hasPrefix("+") || t.hasPrefix("00")
    if t.hasPrefix("00") { chiffres = String(chiffres.dropFirst(2)) }
    guard chiffres.count >= 7, chiffres.count <= 15 else { return nil }
    if plus { return "+" + chiffres }
    return chiffres.count == 10 ? "+1" + chiffres : "+" + chiffres
}

/// The number (E.164) of a one-to-one conversation, if known without asking anything.
func numeroDe(_ c: Conv) -> String? {
    let brut = c.service.sansPrefixe(c.id)
    switch c.service {
    case .google:
        if let n = e164(c.number) { return n }
        if let m = c.members.first, estNumero(m), let n = e164(m) { return n }
        return estNumero(c.name) ? e164(c.name) : nil
    case .whatsapp:
        return brut.hasSuffix("@s.whatsapp.net") ? e164("+" + brut.dropLast("@s.whatsapp.net".count)) : nil
    case .signal:
        return e164(c.number) ?? (brut.hasPrefix("+") ? e164(brut) : nil)
    case .telegram:
        return e164(c.number)
    default:
        return nil
    }
}

/// The words of a name, folded, without punctuation, sorted.
func mots(_ nom: String) -> [String] {
    String(plier(nom).map { $0.isLetter || $0.isNumber ? $0 : " " })
        .split(separator: " ").map(String.init).sorted()
}

private func distance(_ a: String, _ b: String) -> Int {
    let a = Array(a), b = Array(b)
    var ligne = Array(0...b.count)
    for i in a.indices {
        var n = [Int](repeating: 0, count: b.count + 1)
        n[0] = i + 1
        for j in b.indices { n[j + 1] = a[i] == b[j] ? ligne[j] : 1 + min(ligne[j], ligne[j + 1], n[j]) }
        ligne = n
    }
    return ligne[b.count]
}

/// Two very close names (same words; or an abbreviated word, or a typo, for two names of two words or more).
func nomsProches(_ a: String, _ b: String) -> Bool {
    if estNumero(a) || estNumero(b) { return false }
    let ma = mots(a), mb = mots(b)
    if ma.isEmpty || mb.isEmpty || ma.reduce(0, { $0 + $1.count }) < 4 || mb.reduce(0, { $0 + $1.count }) < 4 { return false }
    if ma == mb { return true }
    if ma.count < 2 || ma.count != mb.count { return false }
    var restants = mb
    var egaux = 0
    var abrege = true
    for m in ma {
        if let i = restants.firstIndex(of: m) {
            restants.remove(at: i)
            egaux += 1
            continue
        }
        if let k = restants.firstIndex(where: { r in min(r.count, m.count) >= 4 && (r.hasPrefix(m) || m.hasPrefix(r)) }) {
            restants.remove(at: k)
        } else {
            abrege = false
            break
        }
    }
    if abrege && egaux >= 1 { return true }
    let ja = ma.joined(separator: " "), jb = mb.joined(separator: " ")
    let tolere = min(ja.count, jb.count) / 8
    return tolere >= 1 && distance(ja, jb) <= tolere
}

/// A candidate conversation: one-to-one, not a large space.
struct Candidat {
    let id: String
    let nom: String
    let numero: String?
}

/// Why a conversation is on the card.
enum LienFiche { case ancre, main, numero }

/// Why a conversation is suggested.
enum Raison { case contact, nom }

/// The person around a conversation: their conversations (the anchor first) and the suggestions.
struct GroupePersonne {
    let membres: [(id: String, lien: LienFiche)]
    let suggestions: [(id: String, raison: Raison)]
    var ids: [String] { membres.map(\.id) }
}

private func refuse(_ refus: [Refus], _ a: String, _ b: String) -> Bool { refus.contains(Refus(a, b)) }

/// The person of [ancre] among [cands]: hand-made links, then the same number, step by step; then the suggestions (6).
func regrouper(_ ancre: String, _ cands: [Candidat], _ personnes: [Personne], _ refus: [Refus], _ contacts: [(String, String)] = []) -> GroupePersonne {
    let parId = Dictionary(cands.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    guard parId[ancre] != nil else { return GroupePersonne(membres: [], suggestions: []) }
    var membres: [(id: String, lien: LienFiche)] = [(ancre, .ancre)]
    var i = 0
    while i < membres.count {
        let x = membres[i].id
        i += 1
        var voisins: [(String, LienFiche)] = []
        for p in personnes where p.convs.contains(x) { voisins += p.convs.filter { $0 != x }.map { ($0, .main) } }
        if let n = parId[x]?.numero { voisins += cands.filter { $0.id != x && $0.numero == n }.map { ($0.id, .numero) } }
        for (y, lien) in voisins {
            if parId[y] == nil || membres.contains(where: { $0.id == y }) || membres.contains(where: { refuse(refus, $0.id, y) }) { continue }
            membres.append((y, lien))
        }
    }
    let noms = membres.compactMap { parId[$0.id]?.nom }
    // The names the phone's contacts give the card's numbers (« Nom d'un contact du téléphone qui a ce numéro »).
    let numeros = Set(membres.compactMap { parId[$0.id]?.numero })
    let nomsContacts = contacts.filter { numeros.contains($0.1) }.map { mots($0.0) }.filter { !$0.isEmpty }
    var sugg: [(id: String, raison: Raison)] = []
    for c in cands {
        if membres.contains(where: { $0.id == c.id || refuse(refus, $0.id, c.id) }) || personnes.contains(where: { $0.convs.contains(c.id) }) { continue }
        let m = mots(c.nom)
        if !estNumero(c.nom) && !m.isEmpty && nomsContacts.contains(m) {
            sugg.append((c.id, .contact))
        } else if noms.contains(where: { nomsProches($0, c.nom) }) {
            sugg.append((c.id, .nom))
        }
    }
    let triees = sugg.filter { $0.raison == .contact } + sugg.filter { $0.raison == .nom }
    return GroupePersonne(membres: membres, suggestions: Array(triees.prefix(6)))
}

/// « Lier » (or « Oui »): [x] joins the card's person ([groupe], the anchor first); its refusals with the card go.
func lier(_ personnes: [Personne], _ refus: [Refus], _ groupe: [String], _ x: String, _ idNeuf: String) -> ([Personne], [Refus]) {
    guard let ancre = groupe.first, !groupe.contains(x) else { return (personnes, refus) }
    var p = personnes.map { Personne(id: $0.id, convs: $0.convs.filter { $0 != x }, principal: $0.principal) }
    if let i = p.firstIndex(where: { $0.convs.contains(ancre) }) ?? p.firstIndex(where: { $0.convs.contains(where: groupe.contains) }) {
        p[i].convs.append(x)
    } else {
        p.append(Personne(id: idNeuf, convs: [ancre, x]))
    }
    let r = refus.filter { !(($0.a == x && groupe.contains($0.b)) || ($0.b == x && groupe.contains($0.a))) }
    return (Personnes.nettoyer(p), r)
}

/// « Délier » [x]: out of its person, and refused with each other conversation of the card.
func delier(_ personnes: [Personne], _ refus: [Refus], _ groupe: [String], _ x: String) -> ([Personne], [Refus]) {
    (Personnes.nettoyer(personnes.map { Personne(id: $0.id, convs: $0.convs.filter { $0 != x }, principal: $0.principal) }),
     refuser(refus, groupe, x))
}

/// « Pas la même personne »: a refusal between [x] and each conversation of the card.
func refuser(_ refus: [Refus], _ groupe: [String], _ x: String) -> [Refus] {
    Personnes.nettoyerRefus(refus + groupe.filter { $0 != x }.map { Refus($0, x) })
}

/// « Utiliser ce nom et cette photo »: [x] becomes the person's main conversation (created if needed).
func choisirPrincipal(_ personnes: [Personne], _ groupe: [String], _ x: String, _ idNeuf: String) -> [Personne] {
    guard let ancre = groupe.first else { return personnes }
    var p = personnes
    var i = p.firstIndex(where: { $0.convs.contains(ancre) }) ?? p.firstIndex(where: { $0.convs.contains(where: groupe.contains) })
    if i == nil {
        p.append(Personne(id: idNeuf, convs: groupe.filter { g in !personnes.contains { $0.convs.contains(g) } }))
        i = p.count - 1
    }
    let k = i!
    if !p[k].convs.contains(x) { p[k].convs.append(x) }
    p[k].principal = x
    return Personnes.nettoyer(p)
}

enum ContactsPerso {
    /// Like the server: ids ≤ 512 bytes; name ≤ 256 bytes without a line break; path ≤ 1024; 5000 at most.
    static func nettoyer(_ m: [String: ContactPerso]) -> [String: ContactPerso] {
        var r: [String: ContactPerso] = [:]
        for id in m.keys.sorted() {
            guard let c = m[id], !id.isEmpty, octets(id) <= 512 else { continue }
            var nom = c.nom.trimmingCharacters(in: .whitespaces)
            if octets(nom) > 256 || nom.contains(where: { $0 == "\0" || $0.isNewline }) { nom = "" }
            let photo = octets(c.photo) > 1024 || c.photo.contains("\0") ? "" : c.photo
            if nom.isEmpty && photo.isEmpty { continue }
            if r.count >= 5000 { break }
            r[id] = ContactPerso(nom: nom, photo: photo, google: c.google)
        }
        return r
    }

    /// The entry that applies to [id]: its own, otherwise its person's main one's, otherwise another conversation's. With its key.
    static func de(_ perso: [String: ContactPerso], _ personnes: [Personne], _ id: String) -> (String, ContactPerso)? {
        if let c = perso[id] { return (id, c) }
        guard let p = personnes.first(where: { $0.convs.contains(id) }) else { return nil }
        for x in (p.principal.isEmpty ? [] : [p.principal]) + p.convs {
            if let c = perso[x] { return (x, c) }
        }
        return nil
    }

    /// The key to save [groupe]'s card under: the entry's that applies, otherwise the main one, otherwise the anchor.
    static func cle(_ perso: [String: ContactPerso], _ personnes: [Personne], _ groupe: [String]) -> String {
        guard let ancre = groupe.first else { return "" }
        for g in groupe { if let (k, _) = de(perso, personnes, g) { return k } }
        if let p = personnes.first(where: { $0.convs.contains(ancre) }), !p.principal.isEmpty { return p.principal }
        return ancre
    }

    /// The card's conversations linked by hand into a person (created if needed), without touching its main one.
    static func relierFiche(_ personnes: [Personne], _ groupe: [String], _ idNeuf: String) -> [Personne] {
        guard let ancre = groupe.first, groupe.count >= 2 else { return personnes }
        let libres = groupe.filter { g in !personnes.contains { $0.convs.contains(g) } }
        var p = personnes
        if let i = p.firstIndex(where: { $0.convs.contains(ancre) }) ?? p.firstIndex(where: { $0.convs.contains(where: groupe.contains) }) {
            p[i].convs += libres
        } else {
            p.append(Personne(id: idNeuf, convs: libres))
        }
        return Personnes.nettoyer(p)
    }

    /// Saves [nom] (empty: the service's) under [cle]; the photo stays the entry's unless [photo] is given.
    static func poser(_ perso: [String: ContactPerso], _ cle: String, _ nom: String, _ photo: String?, _ google: Bool) -> [String: ContactPerso] {
        var m = perso
        m[cle] = ContactPerso(nom: nom.trimmingCharacters(in: .whitespaces), photo: photo ?? (perso[cle]?.photo ?? ""), google: google)
        return nettoyer(m)
    }

    /// « Rétablir »: no more entry for any conversation of [groupe].
    static func retablir(_ perso: [String: ContactPerso], _ personnes: [Personne], _ groupe: [String]) -> [String: ContactPerso] {
        var m = perso
        while let k = groupe.lazy.compactMap({ de(m, personnes, $0)?.0 }).first { m[k] = nil }
        return m
    }
}

// MARK: - The app state

extension Depot {
    /// A conversation's photo: its own, otherwise its parent space's icon (§5.13).
    func avatarDe(_ c: Conv) -> String? {
        avatars[c.id] ?? (c.parent.isEmpty ? nil : avatars[c.service.prefixe + c.parent])
            ?? (conv(c.id) == nil ? avatarsMarques[c.id] : nil)
    }

    /// The main conversation of [c]'s person, if one is chosen (never for a group).
    func principaleDe(_ c: Conv) -> Conv? {
        guard !c.group, !c.large, let p = marques.personnes.first(where: { $0.convs.contains(c.id) }),
              !p.principal.isEmpty, p.principal != c.id, p.convs.contains(p.principal),
              let pc = conv(p.principal), !pc.group else { return nil }
        return pc
    }

    /// The name and photo chosen by hand for [c]; a group: its photo only.
    func contactPerso(_ c: Conv) -> ContactPerso? {
        if c.large { return nil }
        if c.group {
            guard let e = marques.contactsPerso[c.id], !e.photo.isEmpty else { return nil }
            return ContactPerso(nom: "", photo: e.photo, google: e.google)
        }
        return ContactsPerso.de(marques.contactsPerso, marques.personnes, c.id)?.1
    }

    /// The name shown everywhere: the one chosen by hand, otherwise its person's main one, otherwise its own.
    func nomAffiche(_ c: Conv) -> String {
        if let n = contactPerso(c)?.nom, !n.isEmpty { return n }
        if let p = principaleDe(c) {
            let n = p.name.trimmingCharacters(in: .whitespaces)
            if !n.isEmpty { return n }
        }
        return c.name
    }

    /// The photo shown (a server path): the one chosen by hand, the main conversation's, its own; nil: initials or mosaic.
    func photoAffichee(_ c: Conv, propre: Bool = false) -> String? {
        if propre { return avatarDe(c) }
        if let p = contactPerso(c)?.photo, !p.isEmpty { return p }
        if let pc = principaleDe(c), let a = avatarDe(pc) { return a }
        return avatarDe(c)
    }

    // MARK: The card

    /// Known one-to-one conversations (not large spaces, not private ones).
    func candidatsPersonne() -> [Candidat] {
        var vus = Set<String>()
        return (convs.values.flatMap { $0 } + archivesServices.values.flatMap { $0 })
            .filter { !$0.group && !$0.large && !estPrivee($0.id) && vus.insert($0.id).inserted }
            .map { Candidat(id: $0.id, nom: $0.name, numero: numeroDe($0)) }
    }

    func groupePersonne(_ ancre: String) -> GroupePersonne {
        regrouper(ancre, candidatsPersonne(), marques.personnes, marques.personnesRefus, ContactsTel.partage.nomsNumeros)
    }

    /// The card's `contacts_perso` entry (one of its conversations), and its key.
    func persoFiche(_ ids: [String]) -> (String, ContactPerso)? {
        ids.lazy.compactMap { ContactsPerso.de(self.marques.contactsPerso, self.marques.personnes, $0) }.first
    }

    /// The person's name according to the services (without the hand-chosen name).
    func nomServicePersonne(_ g: GroupePersonne) -> String {
        let ids = g.ids
        let principal = marques.personnes.first { !$0.principal.isEmpty && $0.convs.contains(where: ids.contains) }?.principal
        let id = principal.flatMap { ids.contains($0) ? $0 : nil } ?? ids.first ?? ""
        let n = conv(id)?.name ?? ""
        return n.isEmpty ? t("Sans nom") : n
    }

    func nomPersonne(_ g: GroupePersonne) -> String {
        if let n = persoFiche(g.ids)?.1.nom, !n.isEmpty { return n }
        return nomServicePersonne(g)
    }

    /// The conversation with the best photo (a service avatar), otherwise the first.
    func meilleurePhoto(_ g: GroupePersonne) -> Conv? {
        let l = g.ids.compactMap { conv($0) }
        return l.first { avatarDe($0) != nil } ?? l.first
    }

    /// Links or refusals change (the card): recomputed from the marks at the time they apply.
    func changerPersonnes(_ f: @escaping ([Personne], [Refus]) -> ([Personne], [Refus])) {
        changerMarques([.personnes, .personnesRefus]) { m in
            let (p, r) = f(m.personnes, m.personnesRefus)
            m.personnes = Personnes.nettoyer(p)
            m.personnesRefus = Personnes.nettoyerRefus(r)
        }
    }

    func lierPersonne(_ groupe: [String], _ x: String) {
        let id = Personnes.nouvelId()
        changerPersonnes { lier($0, $1, groupe, x, id) }
    }

    func delierPersonne(_ groupe: [String], _ x: String) {
        changerPersonnes { delier($0, $1, groupe, x) }
    }

    func refuserPersonne(_ groupe: [String], _ x: String) {
        changerPersonnes { p, r in (p, refuser(r, groupe, x)) }
    }

    func choisirPrincipale(_ groupe: [String], _ x: String) {
        let id = Personnes.nouvelId()
        changerPersonnes { p, r in (choisirPrincipal(p, groupe, x, id), r) }
    }

    /**
     * The pencil's « Enregistrer »: the card's conversations linked into a
     * person, then [nom] and [photo] (a server path, nil: unchanged) under the
     * card's key. The detected automatic groups are kept as corrections first
     * (a named sender stays in its group, like Android).
     */
    func enregistrerContactPerso(_ ids: [String], nom: String, photo: String?) {
        for id in ids where marques.groupesAuto[id] == nil {
            if let c = conv(id), let g = groupeAuto(c) { corrigerGroupe(id, g.cle) }
        }
        let idNeuf = Personnes.nouvelId()
        changerMarques([.personnes, .contactsPerso]) { m in
            m.personnes = ContactsPerso.relierFiche(m.personnes, ids, idNeuf)
            let cle = ContactsPerso.cle(m.contactsPerso, m.personnes, ids)
            m.contactsPerso = ContactsPerso.poser(m.contactsPerso, cle, nom, photo, m.contactsPerso[cle]?.google ?? false)
        }
    }

    /// « Rétablir »: the services' names and photos again.
    func retablirContactPerso(_ ids: [String]) {
        changerMarques([.contactsPerso]) { m in
            m.contactsPerso = ContactsPerso.retablir(m.contactsPerso, m.personnes, ids)
        }
    }

    /// A group's photo kept by Jasette alone (a server path), or removed (nil).
    func poserPhotoLocaleGroupe(_ id: String, _ chemin: String?) {
        changerMarques([.contactsPerso]) { m in
            if let chemin {
                m.contactsPerso = ContactsPerso.poser(m.contactsPerso, id, "", chemin, false)
            } else {
                m.contactsPerso[id] = nil
            }
        }
    }
}
