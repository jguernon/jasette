// Jasette iOS — online presence (PROTOCOLE.md §5.10) and « typing »
// (§5.11), like Android's Presence.kt, Depot.recevoirEcrit and ui/Ecrit.kt:
// the green dot on a one-to-one conversation's avatar, « Actif il y a
// 12 min » under the name in the header, and the « … » (a bubble at the
// bottom of the thread, « Écrit… » in the list and the header) with its
// sound. Shown only with the `presence_en_ligne` mark. Jasette never sends
// its own « typing » (§5.11: the interface does not use the command).

import SwiftUI

/// A one-to-one conversation's presence (`presence` event).
struct Presence: Equatable {
    let online: Bool
    /// Last known activity (ms); 0: unknown.
    let lastActive: Int64
}

/// Someone is typing: their name (groups, if known) and when the last news came.
struct Ecrit: Equatable {
    let nom: String
    let depuis: Int64
}

/// No news for 6 s: the « … » go away (in case `on:false` never comes).
let ECRIT_DUREE_MS: Int64 = 6_000

/// « Actif maintenant », « Actif il y a 12 min », « Actif il y a 3 h », or nil (unknown, over 24 h).
func texteActivite(_ p: Presence, maintenant: Int64 = maintenantMs()) -> String? {
    let anglais = Langue.partagee.anglais
    if p.online { return anglais ? "Active now" : "Actif maintenant" }
    guard p.lastActive > 0 else { return nil }
    let ecart = max(maintenant - p.lastActive, 0)
    guard ecart < 24 * 3_600_000 else { return nil }
    let minutes = max(ecart / 60_000, 1)
    if minutes < 60 { return anglais ? "Active \(minutes) min ago" : "Actif il y a \(minutes) min" }
    let heures = minutes / 60
    return anglais ? "Active \(heures) h ago" : "Actif il y a \(heures) h"
}

extension Depot {
    /// A `presence` line from a bridge (ids already prefixed).
    func recevoirPresence(_ v: [String: Any]) {
        guard marques.presenceEnLigne, let item = v.objet("item") else { return }
        let conv = item.chaine("conv")
        guard !conv.isEmpty, presences.count < 2000 || presences[conv] != nil else { return }
        presences[conv] = Presence(online: item.booleen("online"), lastActive: item.entier("last_active"))
    }

    /// The presence to show for [c] (setting on, not a group), or nil.
    func presenceDe(_ c: Conv) -> Presence? {
        guard marques.presenceEnLigne, !c.group, !c.large else { return nil }
        return presences[c.id]
    }

    /// Is someone typing in [id] (and does the setting show it)?
    func ecritDe(_ id: String) -> Ecrit? { marques.presenceEnLigne ? ecrits[id] : nil }

    /// A `typing` line from a bridge (ids already prefixed).
    func recevoirEcrit(_ v: [String: Any]) {
        guard marques.presenceEnLigne else { return }
        let conv = v.chaine("conv")
        guard !conv.isEmpty else { return }
        guard v.booleen("on") else {
            if ecrits.removeValue(forKey: conv) != nil { Sons.partage.ecritParti(conv) }
            return
        }
        let e = Ecrit(nom: v.chaine("name"), depuis: maintenantMs())
        if ecrits.updateValue(e, forKey: conv) == nil { Sons.partage.ecrit(conv, self) }
        // No news for 6 s: the « … » go away.
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(ECRIT_DUREE_MS) * 1_000_000)
            guard let self, self.ecrits[conv] == e else { return }
            self.ecrits[conv] = nil
            Sons.partage.ecritParti(conv)
        }
    }

    /// A message from that conversation arrived: its « … » go.
    func finEcrit(_ conv: String) {
        if ecrits.removeValue(forKey: conv) != nil { Sons.partage.ecritParti(conv) }
    }

    /// [s]'s bridge no longer listens (not ready, unpaired, moved): its presence and « … » are worthless.
    func oublierPresences(_ s: Service) {
        presences = presences.filter { Service.de($0.key) != s }
        ecrits = ecrits.filter { Service.de($0.key) != s }
    }
}

/// The bounce of one of the three dots (0 at rest, 1 at the top): each jumps in turn, then rests (1.2 s loop).
private func sautPoint(_ i: Int, _ t: Double) -> Double {
    let x = (t.truncatingRemainder(dividingBy: 1.2)) / 1.2
    let phase = ((x - Double(i) * 0.16).truncatingRemainder(dividingBy: 1) + 1).truncatingRemainder(dividingBy: 1)
    return phase < 0.4 ? sin(phase / 0.4 * .pi) : 0
}

/**
 * « Typing » at the bottom of the thread (Android's BulleEcrit): a received
 * bubble (the theme's or the Mood's received color) with three bouncing dots;
 * square in EGA, Live and Sirène. In a group, the initials of who is typing.
 */
struct BulleEcrit: View {
    let e: Ecrit
    let groupe: Bool
    @Environment(\.moodFil) private var mood

    var body: some View {
        let carre = Theme.carre
        HStack(alignment: .bottom, spacing: 6) {
            if groupe && !e.nom.isEmpty {
                Text(initiales(e.nom))
                    .font(.system(size: 10, weight: .semibold)).foregroundStyle(.white)
                    .frame(width: 24, height: 24)
                    .background(FormeAvatar(taille: 24).fill(Theme.avatarDefaut))
            }
            TimelineView(.animation) { ctx in
                let temps = ctx.date.timeIntervalSinceReferenceDate
                HStack(spacing: 5) {
                    ForEach(0..<3, id: \.self) { i in
                        let s = sautPoint(i, temps)
                        Group {
                            if carre { Rectangle().fill(Theme.textePale) } else { Circle().fill(Theme.textePale) }
                        }
                        .frame(width: 7, height: 7)
                        .opacity(0.45 + 0.55 * s)
                        .offset(y: -5 * s)
                    }
                }
            }
            .padding(.horizontal, 14).padding(.vertical, 12)
            .background(FormeBulle(carre: carre).fill(mood?.recue ?? Theme.surface))
            .overlay(FormeBulle(carre: carre).stroke(Theme.bordBulle, lineWidth: 1))
            Spacer(minLength: 0)
        }
        .padding(.top, 4).padding(.bottom, 2)
        .accessibilityLabel(t("Écrit…"))
    }
}

/// A received bubble's shape for the « … »: 18 pt corners, 4 at the bottom left; square in EGA, Live and Sirène.
private struct FormeBulle: Shape {
    let carre: Bool
    func path(in r: CGRect) -> Path {
        if carre { return Path(r) }
        return Path(UIBezierPath(roundedRect: r, byRoundingCorners: [.topLeft, .topRight, .bottomRight],
                                 cornerRadii: CGSize(width: 18, height: 18)).cgPath)
            .union(Path(roundedRect: CGRect(x: r.minX, y: r.midY, width: r.width / 2, height: r.height / 2), cornerRadius: 4))
    }
}

/// « Écrit » with three small animated dots, in place of the preview in the list (Android's ApercuEcrit).
struct ApercuEcrit: View {
    let taille: CGFloat
    let couleur: Color

    var body: some View {
        TimelineView(.animation) { ctx in
            let temps = ctx.date.timeIntervalSinceReferenceDate
            HStack(alignment: .lastTextBaseline, spacing: 2) {
                Text(t("Écrit")).font(Theme.police(taille, .semibold)).foregroundStyle(couleur).lineLimit(1)
                    .padding(.trailing, 2)
                ForEach(0..<3, id: \.self) { i in
                    Group {
                        if Theme.carre { Rectangle().fill(couleur) } else { Circle().fill(couleur) }
                    }
                    .frame(width: 3, height: 3)
                    .opacity(0.35 + 0.65 * sautPoint(i, temps))
                }
            }
        }
    }
}

/// The green « online » dot (§5.10), at the bottom left of an avatar, on a ring of [fond].
struct PointPresence: View {
    let taille: CGFloat
    var fond: Color = Theme.liste

    var body: some View {
        let d = min(max(taille * 0.26, 10), 16)
        let vert = Theme.ega ? Color(hex: 0x55ff55) : Theme.retro ? Color(hex: 0x2fb52a) : Color(hex: 0x31c45a)
        Group {
            if Theme.carre {
                Rectangle().fill(fond).overlay(Rectangle().fill(vert).padding(2))
            } else {
                Circle().fill(fond).overlay(Circle().fill(vert).padding(2))
            }
        }
        .frame(width: d, height: d)
        .accessibilityLabel(t("En ligne"))
    }
}
