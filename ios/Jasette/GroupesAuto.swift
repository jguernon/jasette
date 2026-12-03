// Jasette iOS — automatic grouping of the inbox (Réglages > « Regrouper
// automatiquement », off by default, per device): senders of
// verification codes, promotions, appointments, money and notices each
// become a single row of the inbox, which opens onto its conversations.
//
// A step-by-step port of Android's Codes.kt, GroupesAuto.kt and
// RegroupementAuto.kt (themselves the same as the desktop's src/codes.rs
// and src/groupes_auto.rs; test cases: assets/essais/groupes-auto.txt).
// Everything is decided locally, without AI or external service. The
// manual correction (`groupes_auto` mark, Marques.swift) always wins.

import Foundation
import Observation

// MARK: - Verification codes (Codes.kt)

/// Beyond this, it's no longer a code text (a newsletter talking about "code").
private let LONGUEUR_MAX = 400

private let FAUX_CODES = [
    "code postal", "postal code", "zip code", "code promo", "promo code", "code de réduction",
    "discount code", "coupon code", "code coupon",
]

/// The keywords: (root, whole word?).
private let MOTS_CLES: [(String, Bool)] = [
    ("code", false), ("passcode", false), ("verif", false), ("vérif", false), ("otp", true),
    ("pin", true), ("nip", true), ("2fa", true), ("confirm", false), ("authenti", false),
    ("one-time", false), ("one time", false), ("usage unique", false), ("mot de passe temporaire", false),
    ("validation", false),
]

private let MOTS_APRES: Set<String> = [
    "$", "€", "£", "%", "dollar", "dollars", "usd", "cad", "eur", "euros", "km", "kg", "lb", "lbs", "points", "pts",
    "min", "minutes", "sec", "secondes", "seconds", "heures", "hours", "jours", "days", "rue", "avenue", "av", "ave",
    "boul", "boulevard", "chemin", "ch", "st", "street", "road", "blvd",
]

private let MOTS_AVANT: Set<String> = [
    "ending", "ends", "terminant", "finissant", "commande", "order", "compte", "account", "carte", "card", "facture",
    "invoice", "suivi", "tracking", "colis", "vol", "flight", "chambre",
]

private struct CandidatCode {
    let valeur: String
    let debut: Int
    let fin: Int
}

private func lettreOuChiffre(_ c: Character) -> Bool { c.isLetter || c.isNumber }
private func chiffreAscii(_ c: Character) -> Bool { ("0"..."9").contains(c) }
private func majusculeAscii(_ c: Character) -> Bool { ("A"..."Z").contains(c) }
private func alnumAscii(_ c: Character) -> Bool { chiffreAscii(c) || ("a"..."z").contains(c) || majusculeAscii(c) }

/// Lowercased character by character (positions stay the same).
private func minuscules(_ t: [Character]) -> [Character] {
    t.map { c in
        let l = c.lowercased()
        return l.count == 1 ? Character(l) : c
    }
}

/// [r] at [i] in [t].
private func egal(_ t: [Character], _ i: Int, _ r: [Character]) -> Bool {
    guard i >= 0, i + r.count <= t.count else { return false }
    for k in 0..<r.count where t[i + k] != r[k] { return false }
    return true
}

private func motsCles(_ t: [Character]) -> [(Int, Int)] {
    var v: [(Int, Int)] = []
    for (racine, entier) in MOTS_CLES {
        let r = Array(racine)
        if r.count > t.count { continue }
        for i in 0...(t.count - r.count) {
            if !egal(t, i, r) { continue }
            if i > 0 && lettreOuChiffre(t[i - 1]) { continue }
            let fin = i + r.count
            if entier && fin < t.count && lettreOuChiffre(t[fin]) { continue }
            v.append((i, fin))
        }
    }
    return v
}

private func motApres(_ t: [Character], _ depart: Int) -> String {
    var i = depart
    while i < t.count && t[i] == " " { i += 1 }
    if i < t.count && !lettreOuChiffre(t[i]) { return String(t[i]) }
    var s = ""
    while i < t.count && t[i].isLetter { s.append(t[i]); i += 1 }
    return s
}

private func motsAvant(_ t: [Character], _ i: Int) -> [String] {
    var mots: [String] = []
    var j = i
    for _ in 0..<2 {
        while j > 0 && !t[j - 1].isLetter { j -= 1 }
        let fin = j
        while j > 0 && t[j - 1].isLetter { j -= 1 }
        if j == fin { return mots }
        mots.append(String(t[j..<fin]))
    }
    return mots
}

private func nombreIsole(_ t: [Character], _ debut: Int, _ fin: Int) -> Bool {
    func chiffre(_ i: Int) -> Bool { i < t.count && chiffreAscii(t[i]) }
    if debut > 0 {
        let a = t[debut - 1]
        if lettreOuChiffre(a) || "+($€£¥".contains(a) { return false }
        if ".,:/".contains(a) && debut >= 2 && chiffre(debut - 2) { return false }
    }
    if fin < t.count {
        let p = t[fin]
        if lettreOuChiffre(p) || "$€£¥%)".contains(p) { return false }
        if ".,:/".contains(p) && chiffre(fin + 1) { return false }
    }
    if MOTS_APRES.contains(motApres(t, fin)) { return false }
    if motsAvant(t, debut).contains(where: { MOTS_AVANT.contains($0) }) { return false }
    var j = debut
    while j > 0 && t[j - 1] == " " { j -= 1 }
    if j > 0 && "$€£".contains(t[j - 1]) { return false }
    return true
}

private func candidatsChiffres(_ t: [Character], _ original: [Character]) -> [CandidatCode] {
    var v: [CandidatCode] = []
    var i = 0
    while i < t.count {
        if !chiffreAscii(t[i]) || (i > 0 && chiffreAscii(t[i - 1])) { i += 1; continue }
        let debut = i
        var groupes: [(Int, Int)] = []
        var j = i
        while true {
            let g = j
            while j < t.count && chiffreAscii(t[j]) { j += 1 }
            groupes.append((g, j))
            if j + 1 < t.count && (t[j] == "-" || t[j] == " ") && chiffreAscii(t[j + 1]) { j += 1 } else { break }
        }
        let fin = j
        i = fin
        // "G-123456", "FB-12345": one or two capitals, a dash, the digits.
        if groupes.count == 1 && debut >= 2 && t[debut - 1] == "-" {
            var k = debut - 1
            while k > 0 && majusculeAscii(original[k - 1]) { k -= 1 }
            let n = debut - 1 - k
            if (1...2).contains(n) && (k == 0 || !lettreOuChiffre(t[k - 1])) {
                if (4...8).contains(fin - debut) && (fin >= t.count || !lettreOuChiffre(t[fin])) {
                    v.append(CandidatCode(valeur: String(t[debut..<fin]), debut: k, fin: fin))
                }
                continue
            }
        }
        let chiffres = groupes.map { String(t[$0.0..<$0.1]) }.joined()
        let n = chiffres.count
        if groupes.count > 1 {
            let l0 = groupes[0].1 - groupes[0].0
            let egaux = groupes.allSatisfy { $0.1 - $0.0 == l0 }
            if egaux && (2...4).contains(l0) && groupes.count <= 4 && (4...8).contains(n) && nombreIsole(t, debut, fin) {
                v.append(CandidatCode(valeur: chiffres, debut: debut, fin: fin))
            }
            continue
        }
        if !(4...8).contains(n) || !nombreIsole(t, debut, fin) { continue }
        // A year.
        if n == 4, let an = Int(chiffres), (1900...2099).contains(an) { continue }
        v.append(CandidatCode(valeur: chiffres, debut: debut, fin: fin))
    }
    return v
}

private func candidatsAlphanumeriques(_ original: [Character]) -> [CandidatCode] {
    var v: [CandidatCode] = []
    var i = 0
    while i < original.count {
        if !alnumAscii(original[i]) || (i > 0 && lettreOuChiffre(original[i - 1])) { i += 1; continue }
        let debut = i
        while i < original.count && alnumAscii(original[i]) { i += 1 }
        // Stuck to another (accented) letter: a word, not a code.
        if i < original.count && lettreOuChiffre(original[i]) { continue }
        let mot = original[debut..<i]
        let chiffres = mot.filter(chiffreAscii).count
        let lettres = mot.count - chiffres
        if (4...8).contains(mot.count) && chiffres > 0 && lettres > 0 && !mot.contains(where: { ("a"..."z").contains($0) }) {
            v.append(CandidatCode(valeur: String(mot), debut: debut, fin: i))
        }
    }
    return v
}

/// The verification code of a received message (without dashes); nil if there is none, or when in doubt.
func codeVerification(_ texte: String) -> String? {
    let original = Array(texte)
    if original.isEmpty || texte.unicodeScalars.count > LONGUEUR_MAX { return nil }
    var t = minuscules(original)
    for f in FAUX_CODES.map(Array.init) {
        var i = 0
        while i + f.count <= t.count {
            if egal(t, i, f) {
                for k in i..<(i + f.count) { t[k] = "_" }
                i += f.count
            } else {
                i += 1
            }
        }
    }
    let cles = motsCles(t)
    if cles.isEmpty { return nil }
    var candidats = candidatsChiffres(t, original)
    if candidats.isEmpty {
        // The keyword itself ("2FA") is not a code.
        candidats = candidatsAlphanumeriques(original).filter { c in !cles.contains { $0.0 < c.fin && c.debut < $0.1 } }
    }
    guard let premier = candidats.first else { return nil }
    if candidats.allSatisfy({ $0.valeur == premier.valeur }) { return premier.valeur }
    func distance(_ c: CandidatCode) -> Int {
        cles.map { (a, b) in c.debut >= b ? c.debut - b : (a >= c.fin ? a - c.fin : 0) }.min() ?? 0
    }
    let min = candidats.map(distance).min() ?? 0
    let proches = candidats.filter { distance($0) == min }
    return proches.allSatisfy({ $0.valeur == proches[0].valeur }) ? proches[0].valeur : nil
}

// MARK: - Detection (GroupesAuto.kt)

/// An inbox group.
enum GroupeAuto: String, CaseIterable, Identifiable {
    case codes, promos, rdv, argent, avis

    var id: String { rawValue }
    var cle: String { rawValue }

    /// Its circle's color (like Android's Settings tiles).
    var couleur: UInt32 {
        switch self {
        case .codes: return 0x8b5cf6
        case .promos: return 0xec4899
        case .rdv: return 0x0ea5e9
        case .argent: return 0x16a34a
        case .avis: return 0xf59e0b
        }
    }

    var icone: String {
        switch self {
        case .codes: return "key.fill"
        case .promos: return "tag.fill"
        case .rdv: return "calendar"
        case .argent: return "banknote.fill"
        case .avis: return "shippingbox.fill"
        }
    }

    /// Its row's title (to translate with t()).
    var titre: String {
        switch self {
        case .codes: return "Codes"
        case .promos: return "Promotions"
        case .rdv: return "Rendez-vous"
        case .argent: return "Argent"
        case .avis: return "Avis"
        }
    }

    /// Its name in Settings and « Classer » (to translate with t()).
    var nomLong: String { self == .codes ? "Codes de vérification" : titre }

    /// Its detail, in small print (to translate with t()).
    var precision: String? {
        switch self {
        case .codes, .promos: return nil
        case .rdv: return "confirmations, rappels"
        case .argent: return "virements, dépôts, achats, solde, paie"
        case .avis: return "livraisons, factures, alertes"
        }
    }

    /// « Ce n'est pas un code » (to translate with t()).
    var pasUn: String {
        switch self {
        case .codes: return "Ce n'est pas un code"
        case .promos: return "Ce n'est pas une promo"
        case .rdv: return "Ce n'est pas un rendez-vous"
        case .argent: return "Ce n'est pas de l'argent"
        case .avis: return "Ce n'est pas un avis"
        }
    }

    /// A value the `groupes_auto` mark keeps.
    static func correctionValide(_ v: String) -> Bool { v == "aucun" || GroupeAuto(rawValue: v) != nil }

    /// The group a correction gives: .some(nil) = « aucun », nil = no (known) correction.
    static func correction(_ v: String?) -> GroupeAuto?? {
        guard let v else { return nil }
        if v == "aucun" { return .some(nil) }
        if let g = GroupeAuto(rawValue: v) { return .some(g) }
        return nil
    }
}

enum SorteMessage { case code, promo, rdv, argent, avis, autre }

enum SorteExpediteur { case court, alphanumerique, ordinaire }

private let PROMO_FORTS = [
    "rabais", "discount", "code promo", "promo code", "coupon", "en solde", "soldes", "économisez", "economisez",
    "% off", "% de rabais", "black friday", "cyber monday", "liquidation", "clearance", "save up to",
]

private let PROMO_FAIBLES = [
    "promo", "promotion", "promotions", "offre", "offres", "offer", "offers", "deal", "deals", "sale", "gratuit",
    "gratuite", "free", "exclusif", "exclusive", "limited time", "durée limitée", "aujourd'hui seulement", "today only",
    "magasinez", "obtenez", "remise", "cashback", "cash back", "remise en argent", "prime", "bonus",
]

private let DESABONNER = ["désabonner", "désabonnement", "désinscrire", "unsubscribe", "opt out", "opt-out", "se retirer", "unsub"]

private let STOP = ["STOP", "ARRET", "ARRÊT"]

private let LIENS_COURTS = [
    "bit.ly/", "tinyurl.com/", "t.co/", "goo.gl/", "ow.ly/", "amzn.to/", "rb.gy/", "cutt.ly/", "is.gd/", "buff.ly/",
    "shorturl.at/", "tiny.cc/", "lnkd.in/", "qrco.de/", "bit.do/", "s.id/",
]

private let RDV = [
    "rendez-vous", "rdv", "appointment", "appointments", "appt", "réservation", "reservation", "booking", "booked",
    "réservé", "réservée", "consultation", "clinique", "clinic", "dentiste", "dentist", "hygiéniste", "médecin",
    "docteur", "doctor", "dr", "dre", "vétérinaire", "veterinary", "coiffeur", "coiffeuse", "physiothérapie",
]

private let ARGENT = [
    "virement", "virements", "interac", "e-transfer", "etransfer", "e-transfert", "dépôt", "dépôts", "deposit",
    "deposited", "retrait", "withdrawal", "prélèvement", "transaction", "transactions", "achat", "achats", "purchase",
    "solde", "balance", "paiement", "payment", "paie", "payroll", "paycheque", "paycheck", "salaire", "remboursement",
    "remboursé", "refund", "refunded", "crédité", "créditée", "credited", "débité", "débitée", "debited", "fonds",
    "funds", "paypal", "argent", "money", "carte de crédit", "credit card", "carte de débit", "debit card",
    "se terminant par", "ending in",
]

private let AVIS = [
    "colis", "package", "parcel", "livraison", "livré", "livrée", "delivered", "delivery", "expédié", "expédiée",
    "shipped", "suivi", "tracking", "rappel", "reminder", "facture", "invoice", "bill", "alerte", "alert", "commande",
    "order", "ramassage", "pickup", "échéance", "relevé", "statement",
]

/// A whole word (or phrase) in [t]; an end that is a symbol needs no boundary on that side.
private func mot(_ t: [Character], _ m: String) -> Bool {
    let m = Array(m)
    guard let premier = m.first, let dernier = m.last, m.count <= t.count else { return false }
    let avant = lettreOuChiffre(premier)
    let apres = lettreOuChiffre(dernier)
    for i in 0...(t.count - m.count) {
        if !egal(t, i, m) { continue }
        if avant && i > 0 && lettreOuChiffre(t[i - 1]) { continue }
        if apres && i + m.count < t.count && lettreOuChiffre(t[i + m.count]) { continue }
        return true
    }
    return false
}

/// A percentage: a digit, at most one space, then "%".
private func pourcentage(_ t: [Character]) -> Bool {
    t.indices.contains { i in
        t[i] == "%" && i >= 1 && (chiffreAscii(t[i - 1]) || (i >= 2 && t[i - 1].isWhitespace && chiffreAscii(t[i - 2])))
    }
}

/// The kind of a received message.
func sorteMessage(_ texte: String) -> SorteMessage {
    if codeVerification(texte) != nil { return .code }
    let original = Array(texte).map { $0 == "’" ? "'" : $0 }
    let t = minuscules(original)
    var promo = 0
    promo += 2 * PROMO_FORTS.filter { mot(t, $0) }.count
    promo += PROMO_FAIBLES.filter { mot(t, $0) }.count
    promo += min(DESABONNER.filter { mot(t, $0) }.count, 1)
    if STOP.contains(where: { mot(original, $0) }) { promo += 1 }
    if pourcentage(t) { promo += 1 }
    if LIENS_COURTS.contains(where: { mot(t, $0) }) { promo += 1 }
    let rdv = RDV.filter { mot(t, $0) }.count
    let argent = ARGENT.filter { mot(t, $0) }.count
    let avis = AVIS.filter { mot(t, $0) }.count
    if promo >= 2 && promo > rdv + argent + avis { return .promo }
    if rdv + argent + avis == 0 { return .autre }
    if argent >= rdv && argent >= avis { return .argent }
    return rdv >= avis ? .rdv : .avis
}

/// A sender's kind, from its number (Google) or, without a number, its name.
func sorteExpediteur(nom: String, numero: String) -> SorteExpediteur {
    let source = numero.trimmingCharacters(in: .whitespaces).isEmpty ? nom : numero
    let utiles = source.filter { !$0.isWhitespace && !"-+().".contains($0) }
    if utiles.isEmpty { return .ordinaire }
    if utiles.allSatisfy(chiffreAscii) { return (3...6).contains(utiles.count) ? .court : .ordinaire }
    if !numero.trimmingCharacters(in: .whitespaces).isEmpty && utiles.contains(where: \.isLetter) { return .alphanumerique }
    return .ordinaire
}

/// The received messages that count: the last 10.
let MESSAGES_GROUPE_MAX = 10

struct EntreeGroupe {
    let sms: Bool
    let expediteur: SorteExpediteur
    /// Contact, favorite, Head, pinned, group, large space, private: never classified.
    let exclue: Bool
    /// I already wrote there: never classified.
    let jAiEcrit: Bool
    /// The kinds of the received messages, oldest to newest.
    let sortes: [SorteMessage]
}

/// A conversation's detected group (nil: it stays in the inbox).
func classer(_ e: EntreeGroupe) -> GroupeAuto? {
    if e.exclue || e.jAiEcrit || e.sortes.isEmpty { return nil }
    let s = Array(e.sortes.suffix(MESSAGES_GROUPE_MAX))
    let n = s.count
    func compte(_ x: SorteMessage) -> Int { s.filter { $0 == x }.count }
    let commercial = e.expediteur != .ordinaire
    // An obvious code from a short code or a name: right away.
    if commercial && s[n - 1] == .code { return .codes }
    let codes = compte(.code)
    if codes >= 2 && codes * 2 >= n { return .codes }
    let seuil = commercial || e.sms ? 2 : 3
    let rdv = compte(.rdv), argent = compte(.argent), avis = compte(.avis), promos = compte(.promo)
    let tous = rdv + argent + avis
    let (g, c): (GroupeAuto, Int)
    if promos > tous {
        (g, c) = (.promos, promos)
    } else if argent >= rdv && argent >= avis {
        (g, c) = (.argent, tous)
    } else if rdv >= avis {
        (g, c) = (.rdv, tous)
    } else {
        (g, c) = (.avis, tous)
    }
    return c >= seuil && c * 2 >= n ? g : nil
}

/// The Codes row moves to the top for 15 minutes after a code arrives.
let CODES_EN_HAUT_MS: Int64 = 15 * 60 * 1000

// MARK: - The app side (RegroupementAuto.kt)

/// The five boxes of Réglages > « Regrouper automatiquement », unchecked by default, on this device only.
@Observable
final class Regroupement {
    static let partage = Regroupement()

    private(set) var actifs: Set<GroupeAuto> = []
    @ObservationIgnored private var sortesVues: [String: SorteMessage] = [:]

    private init() {
        let d = UserDefaults.standard
        actifs = Set(GroupeAuto.allCases.filter { d.bool(forKey: "groupe_\($0.cle)") })
    }

    func actif(_ g: GroupeAuto) -> Bool { actifs.contains(g) }
    var unActif: Bool { !actifs.isEmpty }

    func choisir(_ g: GroupeAuto, _ oui: Bool) {
        if oui { actifs.insert(g) } else { actifs.remove(g) }
        UserDefaults.standard.set(oui, forKey: "groupe_\(g.cle)")
    }

    /// The kind of each text already seen (code detection isn't free).
    func sorte(_ texte: String) -> SorteMessage {
        if let s = sortesVues[texte] { return s }
        let s = sorteMessage(texte)
        if sortesVues.count > 4000 { sortesVues.removeAll() }
        sortesVues[texte] = s
        return s
    }
}

/// An inbox line: a conversation, or a group's row.
enum LigneBoite: Identifiable {
    case conversation(Conv)
    case rangee(GroupeAuto, [Conv])

    var id: String {
        switch self {
        case .conversation(let c): return c.id
        case .rangee(let g, _): return "groupe-auto-" + g.cle
        }
    }
}

/// A group's last received code: (conversation, code), the most recent that has one.
func dernierCode(_ membres: [Conv]) -> (Conv, String)? {
    for c in membres.sorted(by: { $0.time > $1.time }) where !c.fromMe {
        if let code = codeVerification(c.preview) { return (c, code) }
    }
    return nil
}

/**
 * The rearranged inbox: the first [nbEpingles] (pinned) stay at the top;
 * a group's conversations become a single row, placed at the time of its
 * most recent member; the Codes row moves right under the pinned for 15
 * minutes after a code.
 */
func repartir(_ visibles: [Conv], nbEpingles: Int, maintenant: Int64, groupeDe: (Conv) -> GroupeAuto?) -> [LigneBoite] {
    let tete = visibles.prefix(nbEpingles).map { LigneBoite.conversation($0) }
    var membres: [GroupeAuto: [Conv]] = [:]
    var ordre: [GroupeAuto] = []
    var seules: [(Int64, LigneBoite)] = []
    for c in visibles.dropFirst(nbEpingles) {
        if let g = groupeDe(c) {
            if membres[g] == nil { ordre.append(g) }
            membres[g, default: []].append(c)
        } else {
            seules.append((c.time, .conversation(c)))
        }
    }
    for g in ordre {
        let l = membres[g] ?? []
        let code = g == .codes ? (dernierCode(l)?.0.time ?? 0) : 0
        let enHaut = code > 0 && maintenant >= code && maintenant - code < CODES_EN_HAUT_MS
        let cle = enHaut ? Int64.max : (l.map(\.time).max() ?? 0)
        seules.append((cle, .rangee(g, l.sorted { $0.time > $1.time })))
    }
    return tete + seules.enumerated().sorted { a, b in
        a.element.0 != b.element.0 ? a.element.0 > b.element.0 : a.offset < b.offset
    }.map(\.element.1)
}

extension Depot {
    /// A contact: linked to a card, named by hand, in the phone's contacts, or (Google) a lettered name on a real number.
    func estContact(_ c: Conv) -> Bool {
        if marques.contactsPerso[c.id] != nil || marques.lieesAUnePersonne.contains(c.id) { return true }
        guard c.service == .google else { return false }
        if !c.number.isEmpty && ContactsTel.partage.connu(c.number) { return true }
        let chiffres = c.number.filter(\.isNumber)
        return chiffres.count >= 7 && c.name.contains(where: \.isLetter)
    }

    /// Never classified, even corrected by hand: group, large space, favorite, Head, pinned, private, spam, trash.
    func horsClassement(_ c: Conv) -> Bool {
        c.group || c.large || estFavori(c.id) || estDansHead(c.id) || estEpinglee(c.id) || estPrivee(c.id) || estEcartee(c)
    }

    /// What detection knows about [c]: its known received messages, otherwise its preview.
    private func entreeGroupe(_ c: Conv) -> EntreeGroupe {
        let msgs = messages[c.id] ?? []
        let recus = msgs.filter { !$0.fromMe && !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
            .suffix(MESSAGES_GROUPE_MAX)
        let r = Regroupement.partage
        let sortes: [SorteMessage] = !recus.isEmpty ? recus.map { r.sorte($0.text) }
            : (!c.fromMe && !c.preview.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? [r.sorte(c.preview)] : [])
        return EntreeGroupe(
            sms: c.service == .google,
            expediteur: sorteExpediteur(nom: c.name, numero: c.number),
            exclue: horsClassement(c) || estContact(c),
            jAiEcrit: c.fromMe || msgs.contains(where: \.fromMe),
            sortes: sortes)
    }

    /// Its group, box checked or not: the manual correction, otherwise detection.
    func groupeAuto(_ c: Conv) -> GroupeAuto? {
        if horsClassement(c) { return nil }
        if let corr = GroupeAuto.correction(marques.groupesAuto[c.id]) { return corr }
        return classer(entreeGroupe(c))
    }

    /// Its group if its box is checked (otherwise nil: it stays in the inbox).
    func groupeActif(_ c: Conv) -> GroupeAuto? {
        let r = Regroupement.partage
        guard r.unActif, let g = groupeAuto(c), r.actif(g) else { return nil }
        return g
    }

    /// A grouped promotion: does not count as unread.
    func promoGroupee(_ c: Conv) -> Bool { groupeActif(c) == .promos }
}
