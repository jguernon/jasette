// Jasette iOS — the swipes on a list conversation (Android's Gestes.kt and
// ui/Glisser.kt): right « Répondre », left « Archiver » by default, each
// side set in Réglages > Conversations > Gestes (kept on this device).
// Archiving follows Conv.peutArchiver (the services' own archives for
// Google, WhatsApp and Telegram, Jasette's `archives` mark otherwise);
// « Supprimer » goes into Jasette's trash, never deleted at the service.

import Observation
import SwiftUI

/// What a swipe does on a list conversation.
enum ActionGeste: String, CaseIterable, Identifiable {
    case repondre, archiver, supprimer, rien
    var id: Self { self }

    /// « poubelle »: Android's older separate trash gesture, now « Supprimer ».
    static func de(_ cle: String?, _ defaut: ActionGeste) -> ActionGeste {
        cle == "poubelle" ? .supprimer : (cle.flatMap(ActionGeste.init(rawValue:)) ?? defaut)
    }

    var nom: String {
        switch self {
        case .repondre: return t("Répondre")
        case .archiver: return t("Archiver")
        case .supprimer: return Langue.partagee.anglais ? "Hide in Jasette" : "Masquer dans Jasette"
        case .rien: return t("Rien")
        }
    }

    /// The revealed background's icon ([archivee]: the Archives view, where it unarchives).
    func icone(archivee: Bool) -> String {
        switch self {
        case .repondre: return "arrowshape.turn.up.left.fill"
        case .archiver: return archivee ? "tray.and.arrow.up.fill" : "archivebox.fill"
        case .supprimer: return "trash.fill"
        case .rien: return "xmark"
        }
    }

    /// The revealed background's color; gray when the action is impossible here.
    func couleur(possible: Bool = true) -> Color {
        switch self {
        case .repondre: return Theme.accent
        case .archiver: return possible ? Theme.succes : Color(hex: 0x8E8E93)
        case .supprimer: return Theme.danger
        case .rien: return .clear
        }
    }
}

@Observable
final class Gestes {
    static let partage = Gestes()

    var droite: ActionGeste {
        didSet { UserDefaults.standard.set(droite.rawValue, forKey: "gestes.droite") }
    }
    var gauche: ActionGeste {
        didSet { UserDefaults.standard.set(gauche.rawValue, forKey: "gestes.gauche") }
    }
    /// The conversation to open with the keyboard up (« Répondre »); the thread resets it.
    var clavierPour: String?

    private init() {
        droite = ActionGeste.de(UserDefaults.standard.string(forKey: "gestes.droite"), .repondre)
        gauche = ActionGeste.de(UserDefaults.standard.string(forKey: "gestes.gauche"), .archiver)
    }
}

/// Réglages > Conversations > Gestes: each side's action, then the AI's points (Continuite.swift).
struct ReglagesGestes: View {
    var body: some View {
        @Bindable var g = Gestes.partage
        Form {
            Section(t("Glisser vers la droite")) { ChoixUnGeste(choisi: $g.droite) }
            Section(t("Glisser vers la gauche")) { ChoixUnGeste(choisi: $g.gauche) }
            SectionPointsIA()
        }
        .scrollContentBackground(.hidden)
        .background(FondTheme().ignoresSafeArea())
        .navigationTitle(t("Gestes"))
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Réglages > Conversations > « Gestes » (Android's ChoixGestes): the action of each side.
struct ReglagesGestesSections: View {
    var body: some View {
        @Bindable var g = Gestes.partage
        Section {
            Text(t("Glisser vers la droite")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            ChoixUnGeste(choisi: $g.droite)
            Text(t("Glisser vers la gauche")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            ChoixUnGeste(choisi: $g.gauche)
        } header: {
            Text(t("Gestes"))
        }
    }
}

/// The four choices of a side, in the revealed background's colors.
private struct ChoixUnGeste: View {
    @Binding var choisi: ActionGeste

    var body: some View {
        HStack(spacing: 6) {
            ForEach(ActionGeste.allCases) { a in
                let actif = a == choisi
                Button {
                    choisi = a
                } label: {
                    VStack(spacing: 6) {
                        Image(systemName: a.icone(archivee: false))
                            .font(.system(size: 16, weight: .semibold))
                            .foregroundStyle(a == .rien ? Theme.textePale : .white)
                            .frame(width: 34, height: 34)
                            .background(Circle().fill(a.couleur()))
                        Text(a.nom)
                            .font(.system(size: 13, weight: actif ? .bold : .regular))
                            .foregroundStyle(actif ? Theme.texteFort : Theme.texte)
                            .lineLimit(1).minimumScaleFactor(0.8)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 10)
                    .background(actif ? Theme.surface : .clear, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
                    .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12).stroke(actif ? Theme.accent : .clear, lineWidth: 1.5))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(actif ? .isSelected : [])
            }
        }
        .padding(.vertical, 2)
    }
}
