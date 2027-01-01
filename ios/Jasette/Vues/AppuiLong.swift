// Jasette iOS — a long press on a message, like Android's (ui/Fil.kt): the
// message stays in front, the thread behind is veiled; the quick reactions
// float just above the bubble (❤️ 😂 😮 😢 😡 👍, then « + » for every emoji;
// GroupMe and Mastodon: ❤️ only), and the input gives way to the actions
// bar (round icons with a label, Android's `actionsMessage` order: Répondre,
// Transférer, Copier, Modifier, Effacer, Enregistrer, Se rappeler), only
// what the service's bridge takes. A tap elsewhere closes; nothing is done
// without a tap on a choice.

import SwiftUI
import UIKit

/// The quick reactions (Android's RAPIDES).
let REACTIONS_RAPIDES = ["❤️", "😂", "😮", "😢", "😡", "👍"]

/// The long-pressed message and where its row is in the thread (coordinate space « fil »).
struct AppuiMsg: Identifiable {
    let m: Msg
    let cadre: CGRect
    var id: String { m.id }
}

/// One of a message's actions: its icon, label and what it does.
struct ActionMsg: Identifiable {
    let icone: String
    let libelle: String
    var danger = false
    let agir: () -> Void
    var id: String { libelle }
}

extension Service {
    /// The quick reactions offered (GroupMe and Mastodon: ❤️ only), and whether « + » offers every emoji.
    var emojisReaction: [String] { reactions.isEmpty ? REACTIONS_RAPIDES : reactions }
    var tousEmojisReaction: Bool { reactions.isEmpty }
}

/// « Effacer » (unsend): the shared table's « Effacer » is a field's « Clear » in English.
func libelleEffacer() -> String { Langue.partagee.anglais ? "Unsend" : "Effacer" }

/// The floating reactions bar, above the bubble (Android's BarreReactions).
struct BarreReactions: View {
    @Environment(Depot.self) private var depot
    let m: Msg
    let choisir: (String) -> Void
    let plus: () -> Void
    let flag: () -> Void

    var body: some View {
        let sv = Service.de(m.conv)
        let mienne = m.reactions.first(where: \.fromMe)?.emoji
        HStack(spacing: 0) {
            ForEach(sv.accepte("react") ? sv.emojisReaction : [], id: \.self) { e in
                Button { choisir(e) } label: {
                    Text(e).font(.system(size: 26))
                        .frame(minWidth: 24, maxWidth: 44).frame(height: 44)
                        .background(Circle().fill(e == mienne ? Theme.accent.opacity(0.35) : Color.clear))
                }
                .buttonStyle(.plain)
                .accessibilityLabel("\(t("Réagir")) \(e)")
            }
            if sv.accepte("react") && sv.tousEmojisReaction {
                Button(action: plus) {
                    Image(systemName: "plus").font(.system(size: 18, weight: .semibold)).foregroundStyle(Theme.texteFort)
                        .frame(width: 38, height: 38)
                        .background(Circle().fill(Theme.choisi))
                }
                .buttonStyle(.plain)
                .padding(.leading, 2)
                .accessibilityLabel(t("Plus de réactions"))
            }
            if let state = depot.autoClean[m.conv], state.supported {
                let marked = state.flags.contains(m.id)
                let label = Langue.partagee.anglais
                    ? (marked ? "Remove flag" : "Flag message")
                    : (marked ? "Retirer le drapeau" : "Marquer le message")
                Button(action: flag) {
                    Image(systemName: marked ? "flag.fill" : "flag")
                        .foregroundStyle(marked ? Theme.accent : Theme.texteFort)
                        .frame(width: 38, height: 38)
                }
                .buttonStyle(.plain)
                .disabled(state.busy || depot.autoCleanPending[m.conv] != nil)
                .accessibilityLabel(label)
            }
        }
        .padding(.horizontal, 6).padding(.vertical, 4)
        .background(Capsule().fill(Theme.surface))
        .overlay(Capsule().stroke(Theme.traitFin, lineWidth: 1))
        .shadow(color: .black.opacity(0.35), radius: 10, y: 4)
    }
}

/// The message actions, like Messenger's: round buttons, a small label under each (Android's BarreActions).
struct BarreActions: View {
    let actions: [ActionMsg]

    var body: some View {
        HStack(spacing: 0) {
            ForEach(actions) { a in
                Button(action: a.agir) {
                    VStack(spacing: 3) {
                        Image(systemName: a.icone)
                            .font(.system(size: 17, weight: .medium))
                            .foregroundStyle(a.danger ? Theme.danger : Theme.texteFort)
                            .frame(width: 38, height: 38)
                            .background(Circle().fill(Theme.champ))
                        Text(a.libelle)
                            .font(.system(size: 11))
                            .foregroundStyle(a.danger ? Theme.danger : Theme.texte)
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 6).padding(.vertical, 6)
    }
}

/// The emoji catalogue (the desktop's, Android's assets/emojis.tsv): group, emoji, English name.
enum Emojis {
    struct Emoji {
        let groupe: String
        let emoji: String
        let nom: String
    }

    static let groupes: [(String, String)] = [
        ("Smileys", "😀"), ("Personnes", "👋"), ("Nature", "🐶"), ("Nourriture", "🍕"), ("Voyages", "✈️"),
        ("Activités", "⚽"), ("Objets", "💡"), ("Symboles", "❤️"), ("Drapeaux", "🏁"),
    ]

    static let catalogue: [Emoji] = {
        guard let u = Bundle.main.url(forResource: "emojis", withExtension: "tsv"),
              let texte = try? String(contentsOf: u, encoding: .utf8) else { return [] }
        return texte.split(separator: "\n").compactMap { l in
            let p = l.split(separator: "\t", omittingEmptySubsequences: false)
            return p.count >= 3 && !p[1].isEmpty ? Emoji(groupe: String(p[0]), emoji: String(p[1]), nom: String(p[2])) : nil
        }
    }()

    /// [filtre] (names, in English) or else group [groupe].
    static func choix(_ groupe: String, _ filtre: String) -> [String] {
        let f = filtre.trimmingCharacters(in: .whitespaces).lowercased()
        return f.isEmpty ? catalogue.filter { $0.groupe == groupe }.map(\.emoji)
            : catalogue.filter { $0.nom.contains(f) }.map(\.emoji)
    }
}

/// The reactions « + »: every emoji, by group, with a search by (English) name (Android's GrilleEmojis).
struct GrilleEmojis: View {
    let choisir: (String) -> Void
    @State private var groupe = Emojis.groupes[0].0
    @State private var filtre = ""

    var body: some View {
        let choix = Emojis.choix(groupe, filtre)
        VStack(spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(Theme.textePale)
                TextField("", text: $filtre, prompt: Text(t("Rechercher")).foregroundStyle(Theme.textePale))
                    .foregroundStyle(Theme.texteFort)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
            }
            .padding(.horizontal, 12).frame(height: 40)
            .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            .padding(.horizontal, 12).padding(.top, 14)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 4) {
                    ForEach(Emojis.groupes, id: \.0) { g, icone in
                        let actif = filtre.isEmpty && g == groupe
                        Button {
                            groupe = g
                            filtre = ""
                        } label: {
                            Text(icone).font(.system(size: 22)).opacity(actif ? 1 : 0.7)
                                .frame(width: 42, height: 42)
                                .background(Circle().fill(actif ? Theme.champ : Color.clear))
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(t(g))
                    }
                }
                .padding(.horizontal, 8)
            }
            if choix.isEmpty {
                Text(t("Aucun emoji")).foregroundStyle(Theme.textePale).padding(16)
            }
            ScrollView {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 48), spacing: 0)], spacing: 0) {
                    ForEach(choix, id: \.self) { e in
                        Button { choisir(e) } label: {
                            Text(e).font(.system(size: 28)).frame(width: 48, height: 48)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 8)
            }
        }
        .background(FondTheme().ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationBackground(Theme.fond)
    }
}
