// Jasette iOS — « Empiler les profils », like the desktop's `empiler` and
// Android's Empiler.kt: the inbox header's button stacks the conversations
// of a person linked by hand (the person's card, « Lier ») into one row of
// the Inbox, their newest (an unread one first); its service logo stays
// whole, with a fake stack of cards behind it, one per other service
// (4 at most). Kept on this device.

import SwiftUI

@MainActor
@Observable
final class Empiler {
    static let partage = Empiler()

    @ObservationIgnored private let cle = "empiler.actif"
    private(set) var actif: Bool

    private init() {
        actif = UserDefaults.standard.bool(forKey: cle)
    }

    func basculer() {
        actif.toggle()
        UserDefaults.standard.set(actif, forKey: cle)
    }

    /// At least one person linked by hand.
    static func liees(_ personnes: [Personne]) -> Bool {
        personnes.contains { $0.convs.count > 1 }
    }

    /**
     * One row per linked person: the head conversation stays at its place, the
     * others leave the list. The map gives, per head, how many other services
     * it hides (for the fake stack, 4 at most), from the person's links (not
     * from what this device's list holds): the same stack on every device.
     */
    static func empiler(_ l: [Conv], _ toutes: [Personne]) -> ([Conv], [String: Int]) {
        let personnes = toutes.filter { $0.convs.count > 1 }
        if personnes.isEmpty { return (l, [:]) }
        var parPersonne: [Int: [Conv]] = [:]
        for c in l {
            if let i = personnes.firstIndex(where: { $0.convs.contains(c.id) }) {
                parPersonne[i, default: []].append(c)
            }
        }
        var retirees: Set<String> = []
        var piles: [String: Int] = [:]
        for (i, groupe) in parPersonne where groupe.count >= 2 {
            let tri = groupe.sorted { a, b in
                a.unread != b.unread ? a.unread : a.time > b.time
            }
            let tete = tri[0]
            for c in tri.dropFirst() { retirees.insert(c.id) }
            let autres = Set(personnes[i].convs.map { Service.de($0) }).subtracting([tete.service])
            if !autres.isEmpty { piles[tete.id] = min(autres.count, 4) }
        }
        return (l.filter { !retirees.contains($0.id) }, piles)
    }
}
