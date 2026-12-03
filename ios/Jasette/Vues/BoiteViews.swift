// Jasette iOS — the pieces of the inbox taken from Android: the Head grid
// (Vues.kt `Head`), an automatic group's row (GroupesAutoUi.kt) and the
// unread badge.

import SwiftUI
import UIKit

/// An unread count, like the navigation bar's badges.
struct Pastille: View {
    let n: Int

    var body: some View {
        Text(n > 99 ? "99+" : "\(n)")
            .font(.system(size: 11, weight: .bold))
            .foregroundStyle(.white)
            .padding(.horizontal, 5)
            .frame(minWidth: 18, minHeight: 18)
            .background(Capsule().fill(Theme.danger))
            .fixedSize()
    }
}

/**
 * The Head: the grid of chosen conversations at the top of the inbox
 * (`head` mark), 4 columns as on Android by default, as many rows as
 * needed. A tap opens; a long press, the conversation's menu.
 */
struct GrilleHead: View {
    @Environment(Depot.self) private var depot
    let convs: [Conv]
    let ouvrir: (String) -> Void
    let demanderSpam: (Conv) -> Void
    var demanderSourdine: (Conv) -> Void = { _ in }
    /// « Mood », « Rechercher » and « Médias », as in the list's menu.
    var demanderMood: ((Conv) -> Void)?
    var actionFil: ((Conv, String) -> Void)?

    var body: some View {
        // Réglages > Apparence > « Grille du Head »: 3 to 6 wide, the avatars sized to fit.
        let ap = Apparence.partagee
        let n = ap.headGrille
        let colonnes = Array(repeating: GridItem(.flexible(), spacing: 0), count: n)
        let avatar: CGFloat = [3: 68, 4: 54, 5: 46, 6: 40][n] ?? 54
        let police = ap.liste(n >= 6 ? 10 : n == 5 ? 11 : 12)
        // A contact's Instagram note (§5.12) in the Head: every cell keeps room for its bubble (aligned rows).
        let espaceNote = convs.contains { depot.noteDe($0.id) != nil }
        LazyVGrid(columns: colonnes, spacing: 4) {
            ForEach(convs) { c in
                let note = depot.noteDe(c.id)
                // Not loaded: its card (CacheMarques.swift), grayed with « déconnecté » when its service is gone.
                let absente = depot.absence(c.id)
                Button {
                    ouvrir(c.id)
                } label: {
                    VStack(spacing: 5) {
                        // A near or past deadline (§10 bis): its ✨ top right, as in the list; the unread dot then moves top left.
                        // Tapping a story's ring opens it (§5.15); the rest of the cell opens the conversation.
                        AvatarConv(conv: c, taille: avatar, etincelle: true, story: true, ouvrirStory: true, presence: true,
                                   grise: absente?.grise == true)
                            .overlay(alignment: depot.etincelle(c.id) != nil ? .topLeading : .topTrailing) {
                                if c.unread {
                                    Circle().fill(Theme.accent).frame(width: 13, height: 13)
                                        .overlay(Circle().stroke(Theme.liste, lineWidth: 2))
                                }
                            }
                        Text(prenom(c))
                            .font(.system(size: police))
                            .foregroundStyle(c.unread ? Theme.texteFort : absente?.grise == true ? Theme.textePale : Theme.texte)
                            .fontWeight(c.unread ? .semibold : .regular)
                            .lineLimit(1)
                            .padding(.horizontal, 4)
                        if let ind = absente?.indication {
                            Text(ind).font(.system(size: police * 0.85)).italic().foregroundStyle(Theme.textePale).lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.top, espaceNote ? 8 + police * 1.6 : 8)
                    .padding(.bottom, 8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                // The contact's Instagram note, in a small bubble above the avatar, as in Instagram.
                .overlay(alignment: .top) {
                    if let note { BulleNoteHead(texte: note.text, police: police * 0.85).padding(.top, 2).padding(.horizontal, 3) }
                }
                .contextMenu {
                    MenuConversation(conv: c, demanderSpam: demanderSpam, demanderSourdine: demanderSourdine,
                                     demanderMood: demanderMood, actionFil: actionFil.map { f in { f(c, $0) } })
                }
            }
        }
        #if DEBUG
        // `-essaiNote <texte>`: a made-up note on the first Head cell (display only, kept in memory).
        .task(id: convs.first?.id) {
            try? await Task.sleep(nanoseconds: 3_000_000_000)
            if let n = Essai.valeur("essaiNote"), let c = convs.first { depot.notesContacts[c.id] = NoteContact(conv: c.id, text: n, time: maintenantMs()) }
        }
        #endif
        // Contacts' notes: reread at most every 15 minutes (Notes.swift).
        .task {
            while !Task.isCancelled {
                depot.demanderNotesContacts()
                try? await Task.sleep(nanoseconds: 60_000_000_000)
            }
        }
    }

    /// A person's first name; a group's whole name.
    private func prenom(_ c: Conv) -> String {
        // Never seen (neither loaded nor kept): no name, only the generic avatar and the logo.
        if c.name.isEmpty && depot.conv(c.id) == nil { return "" }
        let n = depot.nomAffiche(c)
        let nom = n.isEmpty ? t("Sans nom") : n
        if c.group { return nom }
        return nom.split(whereSeparator: \.isWhitespace).first.map(String.init) ?? nom
    }
}

/// A contact's note above their Head avatar (Android's BulleNoteHead): a small card, two lines at most.
struct BulleNoteHead: View {
    let texte: String
    let police: CGFloat

    var body: some View {
        Text(texte)
            .font(Theme.police(police))
            .foregroundStyle(Theme.texteFort)
            .multilineTextAlignment(.center)
            .lineLimit(2)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 10))
            .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 10).stroke(Theme.traitFin, lineWidth: 1))
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// An automatic group's row in the inbox; a tap opens it.
struct RangeeGroupe: View {
    @Environment(Depot.self) private var depot
    let groupe: GroupeAuto
    let membres: [Conv]
    let ouvrir: () -> Void

    var body: some View {
        let nonLus = membres.filter(\.unread).count
        let nonLue = groupe != .promos && nonLus > 0
        let temps = membres.map(\.time).max() ?? 0
        let code = groupe == .codes ? dernierCode(membres)?.1 : nil
        HStack(spacing: 12) {
            AvatarGroupe(groupe: groupe)
                .overlay(alignment: .topTrailing) {
                    if nonLus > 0 { Pastille(n: nonLus).offset(x: 4, y: -4) }
                }
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(t(groupe.titre))
                        .font(.system(size: Apparence.partagee.liste(17), weight: nonLue ? .bold : .semibold))
                        .foregroundStyle(Theme.texteFort)
                        .lineLimit(1)
                    Spacer(minLength: 6)
                    Text(heureListe(temps))
                        .font(.system(size: Apparence.partagee.liste(12)))
                        .foregroundStyle(nonLue ? Theme.accent : Theme.textePale)
                }
                HStack(alignment: .center) {
                    Text(apercu)
                        .font(.system(size: Apparence.partagee.liste(15), weight: nonLue ? .semibold : .regular))
                        .foregroundStyle(nonLue ? Theme.texte : Theme.apercu)
                        .lineLimit(1)
                    Spacer(minLength: 6)
                    if let code { BoutonCopierCode(code: code) }
                    if nonLue { Circle().fill(Theme.accent).frame(width: 10, height: 10) }
                }
            }
        }
        .padding(.vertical, 2)
        .contentShape(Rectangle())
        .onTapGesture(perform: ouvrir)
        .accessibilityAddTraits(.isButton)
    }

    /// Codes: « Google : 482913 »; Promotions: the names; the others: the most recent's line.
    private var apercu: String {
        guard let recent = membres.max(by: { $0.time < $1.time }) else { return "" }
        let sep = t(" : ")
        let texte: String
        switch groupe {
        case .codes:
            if let (c, code) = dernierCode(membres) { texte = "\(depot.nomAffiche(c))\(sep)\(code)" } else { texte = "\(depot.nomAffiche(recent))\(sep)\(recent.preview)" }
        case .promos:
            texte = membres.sorted { $0.time > $1.time }.map { depot.nomAffiche($0) }.joined(separator: ", ")
        case .rdv, .argent, .avis:
            texte = "\(depot.nomAffiche(recent))\(sep)\(ligneApercu(recent))"
        }
        return texte.replacingOccurrences(of: "\n", with: " ")
    }
}

/// « Copier » the last code, directly on the Codes row (« Copié » afterwards).
struct BoutonCopierCode: View {
    let code: String
    @State private var copie = false

    var body: some View {
        Button {
            UIPasteboard.general.string = code
            copie = true
            Task {
                try? await Task.sleep(nanoseconds: 1_600_000_000)
                copie = false
            }
        } label: {
            HStack(spacing: 5) {
                Image(systemName: copie ? "checkmark" : "doc.on.doc").font(Theme.police(12))
                Text(copie ? t("Copié") : t("Copier")).font(Theme.police(13, .semibold))
            }
            .foregroundStyle(copie ? Theme.succes : Theme.texte)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(Capsule().fill(Theme.surface))
            .overlay(Capsule().stroke(Theme.traitFin, lineWidth: 1))
        }
        .buttonStyle(.borderless)
    }
}
