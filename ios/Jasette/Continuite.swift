// Jasette iOS — « Continuité de conversation » (Android's ui/Continuite.kt
// and ui/Sujet.kt): when someone writes, the Jasette server asks Claude what
// was already said elsewhere; the ✨ button at the top right of the thread
// opens the points, for the user only. Each point swipes: → « ✓ Fait »,
// ← « Plus tard 🕒 » (hidden 3 h; Réglages > Conversations can swap the two).
// « Répondre avec le contexte » puts a draft in the send field; nothing is
// sent by itself. In a group, the same button gives the current topic
// (`resumer`). « Se rappeler » on a message asks the AI to make a point of it.
//
// The work is on the server (serveur/contexte.go, serveur/resume.go;
// PROTOCOLE.md §10 and §10 bis), with the Claude or Grok API key given there.

import SwiftUI
import UIKit

/// A point of the AI. [contactNom], [contactPhoto]: provenance only, the organisation offered as a contact.
struct PointIA: Equatable {
    let genre: String
    let texte: String
    let conv: String
    var contactNom = ""
    var contactPhoto = ""
    /// When it is due (§10 bis): `2026-12-15` or `2026-12-15T17:00`; empty without a date.
    var echeance = ""
}

struct AnalyseIA: Equatable {
    /// The last message analyzed.
    let msg: String
    let points: [PointIA]
}

/// A group's summary: [msg] the last message the server summarized; [a] the last one here when received ("" if not that one).
struct ResumeSujet: Equatable {
    let msg: String
    let a: String
    let texte: String
}

@MainActor
@Observable
final class Continuite {
    @ObservationIgnored weak var depot: Depot?

    /// The server's continuity: on, off, or nil until known.
    var actif: Bool?
    var analyses: [String: AnalyseIA] = [:]
    @ObservationIgnored private var demandes: Set<String> = []
    /// Failed analyses (conversation + message): how many times, for the delay before the next try.
    @ObservationIgnored private var echecs: [String: Int] = [:]
    @ObservationIgnored private var etatDemande = false
    /// Bumped to ask again an analysis that failed: the open conversation's effect runs again.
    private(set) var reprise = 0
    /// The conversation whose list (or summary) is open, from the ✨ button.
    var ouvert: String?
    /// Analyses already looked at (conversation + message): the button stops shining.
    var vus: Set<String> = []
    /// Points dealt with (conversation + text): 0 = done, otherwise hidden until (ms).
    var masques: [String: Int64] = [:]
    /// « Répondre avec le contexte »: the conversation being written for, and the text so far.
    private(set) var redaction: String?
    private(set) var enCours = ""
    /// A draft for this conversation, taken by its send field.
    var brouillon: (conv: String, texte: String)?
    /// The last error, by conversation.
    private(set) var erreurFil: (conv: String, texte: String)?

    // Groups: « Résumé du sujet en cours ».
    var resumes: [String: ResumeSujet] = [:]
    /// Summaries being written: conversation → the text so far.
    var resumesEnCours: [String: String] = [:]
    @ObservationIgnored private var gardes: Set<String> = []
    var vusSujet: Set<String> = []
    private(set) var erreurSujet: (conv: String, texte: String)?

    /// Réglages > Conversations: swap the two sides of a point's swipe (on this device).
    var iaInverse: Bool = UserDefaults.standard.bool(forKey: "iaInverse") {
        didSet { UserDefaults.standard.set(iaInverse, forKey: "iaInverse") }
    }

    /// Another server, or none: everything forgotten.
    func oublier() {
        actif = nil
        analyses = [:]
        demandes = []
        echecs = [:]
        ouvert = nil
        vus = []
        masques = [:]
        redaction = nil
        enCours = ""
        brouillon = nil
        erreurFil = nil
        resumes = [:]
        resumesEnCours = [:]
        gardes = []
        vusSujet = []
        erreurSujet = nil
    }

    private var langue: String { Langue.partagee.anglais ? "en" : "fr" }

    private static func cle(_ a: String, _ b: String) -> String { "\(a)\u{0}\(b)" }

    /// The person's other conversations (hand-made links, same number).
    private func personne(_ id: String) -> [String] {
        depot?.groupePersonne(id).ids.filter { $0 != id } ?? []
    }

    /// The last message received or sent (confirmed).
    func dernier(_ id: String) -> String? {
        depot?.messages[id]?.last { !$0.id.isEmpty && !$0.local }?.id
    }

    /// An analysis failed: asked again a little later each time (5 s, 10 s… up to 6 tries).
    private func echec(_ demande: String) {
        demandes.remove(demande)
        let n = echecs[demande] ?? 0
        if n >= 6 { return }
        echecs[demande] = n + 1
        Task {
            try? await Task.sleep(nanoseconds: UInt64(5_000_000_000 * (n + 1)))
            reprise += 1
        }
    }

    /// The continuity's state (`etat`), when not known yet; asked again in 15 s without an answer.
    private func demanderEtat() {
        guard let depot, !etatDemande else { return }
        etatDemande = true
        Task {
            do {
                let v = try await depot.commandeContexte(["action": "etat", "langue": langue], secondes: 30)
                if v["actif"] != nil { actif = v.booleen("actif") }
                // The assistant chosen for continuity: the bridge's tile wears its mark.
                IaEnUsage.partagee.continuite = actif == true ? (Ia(rawValue: v["service"] as? String ?? "") ?? Ia.dePrefixe(v["cle"] as? String ?? "")) : nil
                etatDemande = false
            } catch {
                try? await Task.sleep(nanoseconds: 15_000_000_000)
                etatDemande = false
                if actif == nil { reprise += 1 }
            }
        }
    }

    /// A one-to-one conversation the AI may look at: never a group, a private conversation nor Claude's own.
    private func analysable(_ id: String) -> Bool {
        guard let depot, let c = depot.conv(id) else { return false }
        return !c.group && !c.large && !depot.estPrivee(id) && !id.hasPrefix("y:")
    }

    /// The open conversation, at its last message: its analysis, once per message.
    func auBesoin(_ id: String) {
        guard let depot else { return }
        guard depot.brancheServeur else {
            // Paired but not connected yet: looked at again in a while.
            if depot.estJumele {
                Task {
                    try? await Task.sleep(nanoseconds: 10_000_000_000)
                    reprise += 1
                }
            }
            return
        }
        if actif == nil {
            demanderEtat()
            return
        }
        guard actif == true, analysable(id), let dernier = dernier(id) else { return }
        if analyses[id]?.msg == dernier { return }
        let demande = Self.cle(id, dernier)
        guard demandes.insert(demande).inserted else { return }
        let requete: [String: Any] = ["action": "analyser", "conv": id, "personne": personne(id), "langue": langue]
        Task {
            do {
                let v = try await depot.commandeContexte(requete, secondes: 120)
                let e = v.chaine("erreur")
                if !e.isEmpty {
                    // Not kept as « nothing to say »: asked again.
                    erreurFil = (id, e)
                    echec(demande)
                } else {
                    echecs[demande] = nil
                    let msg = v.chaine("msg")
                    analyses[id] = AnalyseIA(msg: msg.isEmpty ? dernier : msg, points: Self.lirePoints(v))
                }
            } catch {
                // Connection cut while asked, or no answer: asked again.
                echec(demande)
            }
        }
    }

    /// The points of an `analyser` (or `retenir`) answer.
    private static func lirePoints(_ v: [String: Any]) -> [PointIA] {
        guard v.booleen("pertinent") else { return [] }
        return v.objets("points").compactMap { p in
            let texte = p.chaine("texte")
            guard !texte.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            let genre = p.chaine("genre")
            return PointIA(genre: genre.isEmpty ? "contexte" : genre, texte: texte, conv: p.chaine("conversation"),
                           contactNom: p.chaine("contact_nom").trimmingCharacters(in: .whitespaces),
                           contactPhoto: p.chaine("contact_photo"),
                           echeance: p.chaine("echeance").trimmingCharacters(in: .whitespaces))
        }
    }

    /// « Se rappeler » can be offered on [id]'s messages: AI on, a one-to-one conversation like the ✨'s.
    func peutRetenir(_ id: String) -> Bool {
        actif == true && (depot?.brancheServeur ?? false) && analysable(id)
    }

    /**
     * « Se rappeler » (a message's menu): the server keeps it and has the
     * conversation analysed again, told to make a point of it (§10, `retenir`).
     * The new points replace the analysis; the ✨ shines (not looked at yet).
     */
    func retenir(_ id: String, _ texte: String) {
        guard let depot else { return }
        let requete: [String: Any] = ["action": "retenir", "conv": id, "texte": String(texte.trimmingCharacters(in: .whitespacesAndNewlines).prefix(600)),
                                      "personne": personne(id), "langue": langue]
        Task {
            do {
                let v = try await depot.commandeContexte(requete, secondes: 120)
                let e = v.chaine("erreur")
                let msg = v.chaine("msg")
                if !e.isEmpty { erreurFil = (id, e) }
                else if !msg.isEmpty { analyses[id] = AnalyseIA(msg: msg, points: Self.lirePoints(v)) }
            } catch {
                erreurFil = (id, error.localizedDescription)
            }
        }
    }

    /// The analysis' points not done, nor put off and not yet due.
    func visibles(_ id: String) -> [PointIA] {
        guard let a = analyses[id] else { return [] }
        let maintenant = maintenantMs()
        return a.points.filter { p in
            guard let m = masques[Self.cle(id, p.texte)] else { return true }
            return m != 0 && maintenant >= m
        }
    }

    /**
     * A point swiped: « fait » (done) or « plus_tard » (later, 3 h). Hidden here
     * at once, and kept by the server (every device, and Claude won't bring it
     * back reworded); « annuler » brings it back.
     */
    func marquer(_ id: String, _ texte: String, _ etat: String) {
        let k = Self.cle(id, texte)
        switch etat {
        case "fait": masques[k] = 0
        case "plus_tard": masques[k] = maintenantMs() + 3 * 3_600_000
        default: masques[k] = nil
        }
        if etat != "annuler" { depot?.retirerEcheance(id, texte) }
        // The list dealt with: back to the conversation.
        if etat != "annuler" && ouvert == id && visibles(id).isEmpty { ouvert = nil }
        guard let depot else { return }
        Task { _ = try? await depot.commandeContexte(["action": "marquer", "conv": id, "texte": texte, "etat": etat], secondes: 15) }
    }

    /// « Ajouter « nom » à mes contacts » on a provenance point: the conversation's custom contact (no upload).
    func ajouterContact(_ id: String, nom: String, photo: String) {
        guard let depot else { return }
        depot.enregistrerContactPerso(depot.groupePersonne(id).ids, nom: nom, photo: photo.isEmpty ? nil : photo)
    }

    /// The offered name is already the conversation's custom contact.
    func contactPose(_ id: String, nom: String) -> Bool {
        guard let depot, let c = depot.conv(id) else { return false }
        return depot.contactPerso(c)?.nom == nom
    }

    /// « Répondre avec le contexte »: the draft, written live, then into the send field.
    func rediger(_ id: String) {
        guard let depot, redaction == nil else { return }
        redaction = id
        enCours = ""
        erreurFil = nil
        Task {
            do {
                let v = try await depot.commandeContexte(["action": "repondre", "conv": id, "langue": langue], secondes: 120) { x in
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            if self.redaction == id {
                                if x.count > self.enCours.count, let d = self.depot { Sons.partage.redaction(id, d) }
                                self.enCours = x
                            }
                        }
                    }
                }
                let b = v.chaine("brouillon").trimmingCharacters(in: .whitespacesAndNewlines)
                let e = v.chaine("erreur")
                if !b.isEmpty {
                    brouillon = (id, b)
                    if ouvert == id { ouvert = nil }
                } else if !e.isEmpty {
                    erreurFil = (id, e)
                }
            } catch {
                erreurFil = (id, error.localizedDescription)
            }
            redaction = nil
            enCours = ""
        }
    }

    // MARK: Groups: « Résumé du sujet en cours » (Android's Sujet.kt)

    /// A group or a large space, with the continuity on; never a private conversation nor Claude's own.
    func sujetPossible(_ id: String) -> Bool {
        guard let depot, depot.brancheServeur, actif == true, let c = depot.conv(id) else { return false }
        return (c.group || c.large) && !depot.estPrivee(id) && !id.hasPrefix("y:")
    }

    /// Opening a group (and at each new message): a summary already made, if the server has one (free).
    func sujetAuBesoin(_ id: String) {
        guard sujetPossible(id), let depot, let dernier = dernier(id) else { return }
        if resumes[id]?.a == dernier || !gardes.insert(Self.cle(id, dernier)).inserted { return }
        Task {
            guard let v = try? await depot.commandeContexte(["action": "resumer", "conv": id, "langue": langue, "garde": true], secondes: 15) else { return }
            let texte = v.chaine("resume").trimmingCharacters(in: .whitespacesAndNewlines)
            let msg = v.chaine("msg")
            if !texte.isEmpty && resumesEnCours[id] == nil && resumes[id]?.msg != msg {
                resumes[id] = ResumeSujet(msg: msg, a: msg == dernier ? dernier : "", texte: texte)
            }
        }
    }

    /// The summary at the last message, written live in the box.
    func resumer(_ id: String) {
        guard let depot, resumesEnCours[id] == nil else { return }
        let a = dernier(id) ?? ""
        resumesEnCours[id] = ""
        erreurSujet = nil
        Task {
            do {
                let v = try await depot.commandeContexte(["action": "resumer", "conv": id, "langue": langue], secondes: 120) { x in
                    DispatchQueue.main.async {
                        MainActor.assumeIsolated {
                            if let avant = self.resumesEnCours[id] {
                                if x.count > avant.count, let d = self.depot { Sons.partage.redaction(id, d) }
                                self.resumesEnCours[id] = x
                            }
                        }
                    }
                }
                let texte = v.chaine("resume").trimmingCharacters(in: .whitespacesAndNewlines)
                let msg = v.chaine("msg")
                if !texte.isEmpty {
                    // Written under the user's eyes: already looked at.
                    if ouvert == id { vusSujet.insert(Self.cle(id, msg)) }
                    resumes[id] = ResumeSujet(msg: msg, a: a, texte: texte)
                }
                let e = v.chaine("erreur")
                if !e.isEmpty { erreurSujet = (id, e) }
            } catch {
                erreurSujet = (id, error.localizedDescription)
            }
            resumesEnCours[id] = nil
        }
    }

    static func cleVu(_ id: String, _ msg: String) -> String { cle(id, msg) }

    /// What makes the open conversation's analysis (or summary) worth asking again.
    func cleTache(_ id: String) -> String {
        "\(id)\u{0}\(dernier(id) ?? "")\u{0}\(String(describing: actif))\u{0}\(reprise)\u{0}\(depot?.brancheServeur ?? false)"
    }

    /// The open conversation: its analysis (one-to-one) or a summary already made (group).
    func ouverture(_ id: String) {
        auBesoin(id)
        sujetAuBesoin(id)
    }
}

// MARK: - Dates

/// Short month names, for [libelleEcheance] (translated by [t]).
private let MOIS = ["janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."]

/// `2026-12-15` or `2026-12-15T17:00`: the day, and the time if any.
private func lireEcheance(_ e: String) -> (DateComponents, (Int, Int)?)? {
    let c = Array(e)
    guard c.count >= 10 else { return nil }
    let j = String(c[0..<10]).split(separator: "-")
    guard j.count == 3, let a = Int(j[0]), let m = Int(j[1]), let d = Int(j[2]), (1...12).contains(m), (1...31).contains(d) else { return nil }
    var heure: (Int, Int)?
    if c.count > 11 && c[10] == "T" {
        let h = String(c[11...].prefix(5)).split(separator: ":")
        if h.count == 2, let hh = Int(h[0]), let mm = Int(h[1]), (0...23).contains(hh), (0...59).contains(mm) { heure = (hh, mm) }
    }
    return (DateComponents(year: a, month: m, day: d), heure)
}

/**
 * A point's due date (§10 bis), compact and capitalized: « 📅 15 déc. »,
 * « 📅 Demain 17 h », « 📅 Aujourd'hui 21 h 30 » (« 📅 Dec 15 », « 📅 Tomorrow 5 PM »);
 * the year only when it isn't this one. Nil without a (readable) date.
 */
func libelleEcheance(_ echeance: String, aujourdhui: Date = Date()) -> String? {
    guard let (jour, heure) = lireEcheance(echeance) else { return nil }
    let cal = Calendar.current
    guard let dateJour = cal.date(from: jour) else { return nil }
    let ecart = cal.dateComponents([.day], from: cal.startOfDay(for: aujourdhui), to: cal.startOfDay(for: dateJour)).day ?? 99
    let anglais = Langue.partagee.anglais
    let date: String
    switch ecart {
    case 0: date = t("aujourd'hui")
    case 1: date = t("demain")
    case -1: date = t("hier")
    default:
        let mois = t(MOIS[(jour.month ?? 1) - 1])
        let d = anglais ? "\(mois) \(jour.day ?? 1)" : "\(jour.day ?? 1) \(mois)"
        let annee = jour.year ?? 0
        date = annee == cal.component(.year, from: aujourdhui) ? d : (anglais ? "\(d), \(annee)" : "\(d) \(annee)")
    }
    var h: String?
    if let (hh, mm) = heure {
        if anglais {
            let h12 = hh % 12 == 0 ? 12 : hh % 12
            let suffixe = hh < 12 ? "AM" : "PM"
            h = mm == 0 ? "\(h12) \(suffixe)" : String(format: "%d:%02d %@", h12, mm, suffixe)
        } else {
            h = mm == 0 ? "\(hh) h" : String(format: "%d h %02d", hh, mm)
        }
    }
    let texte = h.map { "\(date) \($0)" } ?? date
    return "📅 " + texte.prefix(1).uppercased() + texte.dropFirst()
}

/// Is the due date already past (a date alone: at the end of that day)?
func echeancePassee(_ echeance: String, maintenant: Date = Date()) -> Bool {
    guard let (jour, heure) = lireEcheance(echeance) else { return false }
    var c = jour
    c.hour = heure?.0 ?? 23
    c.minute = heure?.1 ?? 59
    guard let d = Calendar.current.date(from: c) else { return false }
    return maintenant > d
}

// MARK: - Views

/// People's names in Claude's texts, written between ⟦ and ⟧: in the accent color, on a light chip. An unclosed ⟦ is dropped.
func texteNoms(_ ligne: String, couleur: Color) -> AttributedString {
    var r = AttributedString()
    var reste = Substring(ligne)
    func texte(_ s: Substring) {
        var a = AttributedString(String(s))
        a.swiftUI.foregroundColor = couleur
        r += a
    }
    while let i = reste.firstIndex(of: "⟦") {
        texte(reste[..<i])
        let apres = reste[reste.index(after: i)...]
        guard let j = apres.firstIndex(of: "⟧") else {
            reste = apres
            break
        }
        let nom = apres[..<j].trimmingCharacters(in: .whitespaces)
        if !nom.isEmpty {
            var a = AttributedString("\u{2009}\(nom)\u{2009}")
            a.swiftUI.foregroundColor = Theme.accent
            a.swiftUI.backgroundColor = Theme.accent.opacity(0.16)
            a.swiftUI.font = .body.weight(.semibold)
            r += a
        }
        reste = apres[apres.index(after: j)...]
    }
    texte(reste)
    return r
}

/// The point's kind, as a short label before its text.
private func genreLibelle(_ genre: String) -> String {
    switch genre {
    case "attend_ma_reponse": return t("❓ À répondre :")
    case "attend_sa_reponse": return t("⏳ En attente :")
    case "repondu": return t("✅ Répondu :")
    case "provenance": return t("🔎 Provenance :")
    default: return "💬"
    }
}

/// The due date in a chip like the names': accent, a softer red once past.
struct PuceEcheance: View {
    let texte: String
    let passee: Bool

    var body: some View {
        let couleur = passee ? Color(hex: 0xf87171) : Theme.accent
        Text(texte)
            .font(Theme.police(15, .semibold))
            .foregroundStyle(couleur)
            .lineLimit(1)
            .padding(.horizontal, 8).padding(.vertical, 2)
            .background(couleur.opacity(0.12), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            .overlay(Capsule().stroke(couleur.opacity(0.35), lineWidth: 1))
    }
}

/// A touch: shrinks with a bounce, like the home screen's +.
struct StyleAppui: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.9 : 1)
            .animation(.spring(response: 0.3, dampingFraction: 0.5), value: configuration.isPressed)
    }
}

extension View {
    /**
     * The see-through glass of the ✨ and + buttons (rounded 16 pt): Apple's real
     * Liquid Glass from iOS 26 (`glassEffect`, tinted, reacting to the touch);
     * before, a blur with the tint under it and a thin white rim ([bord]: its opacity).
     */
    @ViewBuilder func verre(teinte: Color?, bord: Double = 0.18) -> some View {
        let forme = RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16)
        if #available(iOS 26, *) {
            // A barely-there fill under the glass: the whole shape takes the touch, never the row below.
            self.background(Color.black.opacity(0.001), in: forme)
                .glassEffect(.regular.tint(teinte).interactive(), in: forme)
                .contentShape(forme)
        } else {
            self
                .background(.ultraThinMaterial, in: forme)
                .background(teinte ?? .clear, in: forme)
                .overlay(forme.stroke(.white.opacity(bord), lineWidth: 1))
                .contentShape(forme)
        }
    }
}

/// The see-through glass ✨ button (56 pt): pops in (once per analysis), then shines while [neuf].
struct BoutonBrillant: View {
    let cle: String
    let neuf: Bool
    let ouvert: Bool
    let action: () -> Void
    @State private var pop: CGFloat = 0
    @State private var vague = false

    var body: some View {
        let v: Double = neuf && vague ? 1 : 0
        Button(action: action) {
            Image(systemName: "sparkles")
                .font(.system(size: 24, weight: .semibold))
                .foregroundStyle(.white)
                .opacity(neuf ? 0.45 + 0.55 * v : 0.95)
                .frame(width: 56, height: 56)
                .verre(teinte: ouvert ? Theme.accent.opacity(0.35) : nil, bord: 0.18 + 0.3 * v)
                // A white halo whose intensity breathes while new.
                .shadow(color: .white.opacity(0.2 + 0.6 * v), radius: 2 + 12 * v)
        }
        .buttonStyle(StyleAppui())
        .contentShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
        .scaleEffect(pop)
        .accessibilityLabel(t("À retenir (vous seul le voyez)"))
        .onAppear { apparaitre() }
        .onChange(of: cle) { _, _ in apparaitre() }
    }

    private func apparaitre() {
        pop = 0
        vague = false
        withAnimation(.spring(response: 0.5, dampingFraction: 0.5)) { pop = 1 }
        withAnimation(.easeInOut(duration: 0.8).repeatForever(autoreverses: true)) { vague = true }
    }
}

/// A card's look (Android's `carte`): the surface, rounded, a hairline rim.
private extension View {
    func carte() -> some View {
        self
            .padding(.horizontal, 14).padding(.vertical, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.fond, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18))
            .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).stroke(Theme.traitFin, lineWidth: 1))
            .shadow(color: .black.opacity(0.4), radius: 12, y: 4)
    }
}

/**
 * The ✨ button floating at the top right of the thread, then, once touched,
 * the list under it. It pops in and shines while there's something not yet
 * looked at; nothing at all when the conversation has nothing.
 */
struct BandeContinuite: View {
    @Environment(Depot.self) private var depot
    let id: String
    let ouvrir: (String) -> Void

    var body: some View {
        let ct = depot.continuite
        let groupe = depot.conv(id).map { $0.group || $0.large } ?? false
        Group {
            if groupe {
                BandeSujet(id: id)
            } else {
                TimelineView(.periodic(from: .now, by: 60)) { _ in
                    // « Plus tard » points come back when due: a look every minute.
                    let points = ct.visibles(id)
                    if let a = ct.analyses[id], !points.isEmpty {
                        let cle = Continuite.cleVu(id, a.msg)
                        let ouvert = ct.ouvert == id
                        VStack(alignment: .trailing, spacing: 8) {
                            BoutonBrillant(cle: cle, neuf: !ct.vus.contains(cle), ouvert: ouvert) {
                                // The keyboard closes (the list needs the room).
                                UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
                                ct.vus.insert(cle)
                                withAnimation(.spring(response: 0.35, dampingFraction: 0.85)) { ct.ouvert = ouvert ? nil : id }
                            }
                            if ouvert {
                                ListeContinuite(id: id, points: points, ouvrir: ouvrir)
                                    .transition(.scale(scale: 0.9, anchor: .topTrailing).combined(with: .opacity))
                            }
                        }
                    }
                }
            }
        }
        .padding(.horizontal, 16).padding(.top, 16).padding(.bottom, 8)
    }
}

/// The list: each point swipes, right « Fait », left « Plus tard » (or the reverse).
private struct ListeContinuite: View {
    @Environment(Depot.self) private var depot
    let id: String
    let points: [PointIA]
    let ouvrir: (String) -> Void

    var body: some View {
        let ct = depot.continuite
        let redige = ct.redaction == id
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(redige ? t("Rédaction en cours…") : t("À retenir (vous seul le voyez)"))
                    .font(Theme.police(15, .semibold)).foregroundStyle(Theme.accent)
                Spacer()
                Button { withAnimation { ct.ouvert = nil } } label: {
                    Image(systemName: "xmark").font(.system(size: 17, weight: .semibold)).foregroundStyle(Theme.textePale)
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel(t("Fermer"))
            }
            if redige {
                Text(texteNoms(ct.enCours + "▍", couleur: Theme.texteFort))
                    .font(Theme.police(17))
                    .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                ForEach(points, id: \.texte) { p in
                    PointGlissable(id: id, p: p, ouvrir: ouvrir)
                }
                Button { ct.rediger(id) } label: {
                    Text(t("Répondre avec le contexte"))
                        .font(.system(size: 15)).foregroundStyle(Theme.accent)
                        .frame(maxWidth: .infinity).padding(.vertical, 10)
                        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20).stroke(Theme.textePale.opacity(0.5), lineWidth: 1))
                }
                .buttonStyle(.plain)
                .padding(.top, 4)
            }
            if let e = ct.erreurFil, e.conv == id {
                Text(e.texte).font(Theme.police(13)).foregroundStyle(Theme.danger)
            }
        }
        .carte()
    }
}

/// A point: drawn to the right or the left past a third of its width, it is marked.
private struct PointGlissable: View {
    @Environment(Depot.self) private var depot
    let id: String
    let p: PointIA
    let ouvrir: (String) -> Void
    @State private var dx: CGFloat = 0
    @State private var largeur: CGFloat = 300
    @State private var franchi = false

    private func fond(_ etat: String) -> (Color, String) {
        etat == "fait" ? (Theme.succes, "✓ " + t("Fait")) : (Theme.averti, t("Plus tard") + " 🕒")
    }

    var body: some View {
        let ct = depot.continuite
        let versDroite = ct.iaInverse ? "plus_tard" : "fait"
        let versGauche = ct.iaInverse ? "fait" : "plus_tard"
        let connue = !p.conv.isEmpty && p.conv != id && depot.conv(p.conv) != nil
        let seuil = largeur * 0.35
        ZStack {
            if dx != 0 {
                let (couleur, libelle) = fond(dx > 0 ? versDroite : versGauche)
                RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12).fill(couleur)
                    .overlay(alignment: dx > 0 ? .leading : .trailing) {
                        Text(libelle).font(.system(size: 15, weight: .semibold)).foregroundStyle(.white).padding(.horizontal, 16)
                    }
            }
            HStack(alignment: .top, spacing: 10) {
                Image(Service.de(p.conv.isEmpty ? id : p.conv).logo)
                    .resizable().frame(width: 18, height: 18)
                    .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                    .padding(.top, 2)
                VStack(alignment: .leading, spacing: 8) {
                    Text(texteNoms("\(genreLibelle(p.genre)) \(p.texte)", couleur: Theme.texteFort))
                        .font(Theme.police(17))
                        .fixedSize(horizontal: false, vertical: true)
                    if let e = libelleEcheance(p.echeance) {
                        PuceEcheance(texte: e, passee: echeancePassee(p.echeance))
                    }
                    if p.genre == "provenance" && !p.contactNom.isEmpty {
                        ContactPropose(id: id, p: p)
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 4).padding(.vertical, 8)
            .background(Theme.fond, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
            .contentShape(Rectangle())
            .onTapGesture { if connue { ouvrir(p.conv) } }
            .offset(x: dx)
        }
        .background(GeometryReader { g in Color.clear.onAppear { largeur = g.size.width } })
        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
        .highPriorityGesture(
            DragGesture(minimumDistance: 16)
                .onChanged { g in
                    guard abs(g.translation.width) > abs(g.translation.height) || dx != 0 else { return }
                    dx = g.translation.width
                    let au = abs(dx) > seuil
                    if au != franchi {
                        franchi = au
                        if au { UIImpactFeedbackGenerator(style: .medium).impactOccurred() }
                    }
                }
                .onEnded { g in
                    franchi = false
                    if abs(dx) > seuil {
                        let droite = dx > 0
                        withAnimation(.easeOut(duration: 0.2)) { dx = droite ? largeur * 1.2 : -largeur * 1.2 }
                        Task {
                            try? await Task.sleep(nanoseconds: 200_000_000)
                            withAnimation { ct.marquer(id, p.texte, droite ? versDroite : versGauche) }
                        }
                    } else {
                        withAnimation(.spring(response: 0.3, dampingFraction: 0.8)) { dx = 0 }
                    }
                }
        )
    }
}

/// Under a provenance point: the organisation's icon and « Ajouter « nom » à mes contacts », then « ✓ Ajouté ».
private struct ContactPropose: View {
    @Environment(Depot.self) private var depot
    let id: String
    let p: PointIA

    var body: some View {
        let ct = depot.continuite
        HStack(spacing: 10) {
            if !p.contactPhoto.isEmpty {
                ImageDistante(chemin: p.contactPhoto, cote: 32) { Circle().fill(Theme.surface) }
                    .frame(width: 32, height: 32)
                    .clipShape(Circle())
            }
            if ct.contactPose(id, nom: p.contactNom) {
                Text(t("✓ Ajouté")).font(.system(size: 15, weight: .semibold)).foregroundStyle(Theme.succes)
            } else {
                Button {
                    ct.ajouterContact(id, nom: p.contactNom, photo: p.contactPhoto)
                } label: {
                    Text(t("Ajouter « %s » à mes contacts").replacingOccurrences(of: "%s", with: p.contactNom))
                        .font(.system(size: 14)).foregroundStyle(Theme.accent)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .overlay(Capsule().stroke(Theme.textePale.opacity(0.5), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/**
 * The ✨ button in a group, then its box: always there (nothing is asked of
 * Claude until it is touched), shining only when a summary at the last
 * message waits unread.
 */
private struct BandeSujet: View {
    @Environment(Depot.self) private var depot
    let id: String

    var body: some View {
        let ct = depot.continuite
        if ct.sujetPossible(id), let dernier = ct.dernier(id) {
            let r = ct.resumes[id]
            let neuf = r != nil && r?.a == dernier && !ct.vusSujet.contains(Continuite.cleVu(id, r?.msg ?? ""))
            let ouvert = ct.ouvert == id
            VStack(alignment: .trailing, spacing: 8) {
                BoutonBrillant(cle: "sujet\u{0}\(id)", neuf: neuf, ouvert: ouvert) {
                    UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
                    if ouvert {
                        withAnimation { ct.ouvert = nil }
                    } else {
                        withAnimation(.spring(response: 0.35, dampingFraction: 0.85)) { ct.ouvert = id }
                        // None yet, or out of date: asked now (the server gives one already made for free).
                        if let r, r.a == dernier { ct.vusSujet.insert(Continuite.cleVu(id, r.msg)) } else { ct.resumer(id) }
                    }
                }
                if ouvert {
                    CarteSujet(id: id, dernier: dernier)
                        .transition(.scale(scale: 0.9, anchor: .topTrailing).combined(with: .opacity))
                }
            }
        }
    }
}

private struct CarteSujet: View {
    @Environment(Depot.self) private var depot
    let id: String
    let dernier: String

    var body: some View {
        let ct = depot.continuite
        let ecrit = ct.resumesEnCours[id]
        let r = ct.resumes[id]
        let erreur = ct.erreurSujet.flatMap { $0.conv == id ? $0.texte : nil }
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                if ecrit != nil { ProgressView().controlSize(.small).tint(Theme.accent) }
                Text(ecrit != nil ? t("Résumé en cours…") : t("Sujet en cours (vous seul le voyez)"))
                    .font(Theme.police(12, .semibold)).foregroundStyle(Theme.accent)
                Spacer()
                Button { withAnimation { ct.ouvert = nil } } label: {
                    Image(systemName: "xmark").font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.textePale)
                        .frame(width: 40, height: 40)
                }
                .accessibilityLabel(t("Fermer"))
            }
            let texte = ecrit.map { $0 + "▍" } ?? r?.texte
            if let texte, texte != "▍" {
                ScrollView {
                    Text(texteNoms(texte, couleur: Theme.texteFort))
                        .font(Theme.police(17))
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .defaultScrollAnchor(.bottom)
                .frame(maxHeight: 360)
                .fixedSize(horizontal: false, vertical: true)
            }
            if ecrit == nil {
                if let r, r.a != dernier {
                    Text(t("Nouveaux messages depuis ce résumé.")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
                    boutonContour(t("Mettre à jour")) { ct.resumer(id) }
                } else if r == nil && erreur != nil {
                    boutonContour(t("Réessayer")) { ct.resumer(id) }
                } else if r == nil {
                    Text(t("Rien à résumer pour l'instant.")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
            }
            if let erreur { Text(erreur).font(Theme.police(13)).foregroundStyle(Theme.danger) }
        }
        .carte()
    }

    private func boutonContour(_ titre: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(titre).font(.system(size: 15)).foregroundStyle(Theme.accent)
                .frame(maxWidth: .infinity).padding(.vertical, 10)
                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20).stroke(Theme.textePale.opacity(0.5), lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

/// Réglages > Conversations: « Points de l'IA dans une conversation », the two sides of a point's swipe and « Inverser ».
/// The AI points' swipe sides (also in Réglages > Conversations > Gestes, like Android's GestesPointsIA).
struct SectionPointsIA: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        @Bindable var ct = depot.continuite
        let fait = (Theme.succes, "✓ " + t("Fait"))
        let tard = (Theme.averti, t("Plus tard") + " 🕒")
        let (droite, gauche) = ct.iaInverse ? (tard, fait) : (fait, tard)
        Section {
            ForEach([(droite, t("Glisser vers la droite")), (gauche, t("Glisser vers la gauche"))], id: \.1) { e in
                let (c, sens) = e
                HStack(spacing: 12) {
                    Text(c.1).font(.system(size: 14, weight: .semibold)).foregroundStyle(.white)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .background(c.0, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 10))
                    Text(sens)
                }
            }
            Toggle(t("Inverser"), isOn: $ct.iaInverse)
        } header: {
            Text(t("Points de l'IA dans une conversation"))
        } footer: {
            Text(t("Pour les points que l'IA retient dans une conversation (si l'IA est activée sur votre serveur). « Plus tard » les cache trois heures."))
        }
    }
}
