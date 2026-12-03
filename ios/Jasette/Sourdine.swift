// Jasette iOS — per-conversation mute (Android's Sourdine.kt and
// ui/SourdineUi.kt): « Mettre en sourdine » for 1 h, 8 h, 24 h, 1 week or
// until turned back on; shared `sourdine` mark (PROTOCOLE.md §5.5): id →
// expiry (ms), 0 = endless. It only silences notifications, and iOS has
// none yet (no push in this version): here it shows as the crossed-out bell
// in the list, the thread's header and the person's card.

import SwiftUI

/// The durations offered by the « Mettre en sourdine » window.
enum DureeSourdine: CaseIterable {
    case heure, huitHeures, jour, semaine, toujours

    var libelle: String {
        switch self {
        case .heure: return "Pendant 1 heure"
        case .huitHeures: return "Pendant 8 heures"
        case .jour: return "Pendant 24 heures"
        case .semaine: return "Pendant 1 semaine"
        case .toujours: return "Jusqu'à ce que je la réactive"
        }
    }

    private var ms: Int64 {
        switch self {
        case .heure: return 3_600_000
        case .huitHeures: return 8 * 3_600_000
        case .jour: return 24 * 3_600_000
        case .semaine: return 7 * 24 * 3_600_000
        case .toujours: return 0
        }
    }

    /// The expiry of a mute set at [maintenant]; 0: endless.
    func echeance(_ maintenant: Int64) -> Int64 { ms == 0 ? 0 : maintenant + ms }
}

/// « En sourdine jusqu'à demain 14 h 00 » (local time); [echeance] 0: « En sourdine ». Android's libelleSourdineA.
func libelleSourdine(_ echeance: Int64, maintenant: Date = Date()) -> String {
    let en = Langue.partagee.anglais
    guard echeance > 0 else { return en ? "Muted" : "En sourdine" }
    let cal = Calendar.current
    let fin = Date(timeIntervalSince1970: Double(echeance) / 1000)
    let c = cal.dateComponents([.hour, .minute, .day, .month, .weekday], from: fin)
    let h = c.hour ?? 0
    let m = String(format: "%02d", c.minute ?? 0)
    let jours = cal.dateComponents([.day], from: cal.startOfDay(for: maintenant), to: cal.startOfDay(for: fin)).day ?? 0
    // Monday first, like Android's DayOfWeek.
    let jour = ((c.weekday ?? 1) + 5) % 7
    let mois = (c.month ?? 1) - 1
    let joursFr = ["lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi", "dimanche"]
    let joursEn = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"]
    let moisFr = ["janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."]
    let moisEn = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
    if en {
        let heure = "\(h % 12 == 0 ? 12 : h % 12):\(m) \(h < 12 ? "AM" : "PM")"
        switch jours {
        case ...0: return "Muted until \(heure)"
        case 1: return "Muted until tomorrow \(heure)"
        case 2...6: return "Muted until \(joursEn[jour]) \(heure)"
        default: return "Muted until \(moisEn[mois]) \(c.day ?? 1), \(heure)"
        }
    }
    let heure = "\(h) h \(m)"
    switch jours {
    case ...0: return "En sourdine jusqu'à \(heure)"
    case 1: return "En sourdine jusqu'à demain \(heure)"
    case 2...6: return "En sourdine jusqu'à \(joursFr[jour]) \(heure)"
    default:
        let d = c.day ?? 1
        return "En sourdine jusqu'au \(d == 1 ? "1er" : "\(d)") \(moisFr[mois]) \(heure)"
    }
}

/// What the « Mettre en sourdine » window applies to: one conversation, or a person's linked ones.
struct DemandeSourdine: Identifiable {
    let ids: [String]
    let nom: String
    var id: String { ids.joined(separator: "\u{1}") }
}

extension Depot {
    /// The menu entry's text: « Réactiver les notifications » if one is muted, otherwise « Mettre en sourdine… ».
    func texteSourdine(_ ids: [String]) -> String {
        ids.contains { estEnSourdine($0) } ? t("Réactiver les notifications") : t("Mettre en sourdine…")
    }

    /// The entry's action: turns back on at once, or asks for the durations window ([ouvrir]).
    func basculerSourdine(_ ids: [String], ouvrir: () -> Void) {
        if ids.contains(where: { estEnSourdine($0) }) { poserSourdine(ids, nil) } else { ouvrir() }
    }
}

/// The durations window (Android's FenetreSourdine): a tap mutes and closes.
struct FenetreSourdine: ViewModifier {
    @Environment(Depot.self) private var depot
    @Binding var demande: DemandeSourdine?

    func body(content: Content) -> some View {
        content.confirmationDialog(
            t("Mettre en sourdine"),
            isPresented: Binding(get: { demande != nil }, set: { if !$0 { demande = nil } }),
            titleVisibility: .visible, presenting: demande
        ) { d in
            ForEach(DureeSourdine.allCases, id: \.self) { duree in
                Button(t(duree.libelle)) { depot.poserSourdine(d.ids, duree.echeance(maintenantMs())) }
            }
            Button(t("Annuler"), role: .cancel) {}
        } message: { d in
            Text("\(d.nom)\n\(t("Les messages arrivent comme d'habitude, sans notification."))")
        }
    }
}

extension View {
    func fenetreSourdine(_ demande: Binding<DemandeSourdine?>) -> some View { modifier(FenetreSourdine(demande: demande)) }
}
