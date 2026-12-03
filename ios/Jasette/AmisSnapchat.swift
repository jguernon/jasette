// Jasette iOS — « Trouver de nouveaux amis » (Snapchat, experimental), at the
// bottom of « Nouveau message », like Android's AmisSnapchat.kt: a button asks
// Snap's own user search for what is typed (`search_users`, on a tap only,
// never while typing: the bridge rations it, 3 characters at least), then each
// user found with « Ajouter »: a friend request (`add_friend`) sent on that
// tap only (pont-snapchat/INTEGRATION.md).

import SwiftUI

/// A Snapchat user found by « Trouver de nouveaux amis ».
struct UtilisateurSnap: Identifiable {
    let id: String
    let nom: String
    let pseudo: String
    let ami: Bool
    var demande: Bool
}

@MainActor
@Observable
final class AmisSnapchat {
    static let partage = AmisSnapchat()

    /// The users Snap's own search gave back for [requete].
    private(set) var utilisateurs: [UtilisateurSnap] = []
    /// The query asked to Snapchat (« » : none), and whether it was answered.
    private(set) var requete = ""
    private(set) var finie = false
    /// The friend requests being sent (user ids).
    private(set) var ajoutsEnCours: Set<String> = []

    /// `search_users`: only on a tap; no answer after 25 s ends it with a word.
    func chercher(_ texte: String, _ depot: Depot) {
        let q = texte.trimmingCharacters(in: .whitespaces)
        guard q.count >= 3, depot.pret(.snapchat) else { return }
        utilisateurs = []
        requete = q
        finie = false
        depot.commande(.snapchat, ["cmd": "search_users", "text": q])
        Task {
            try? await Task.sleep(nanoseconds: 25_000_000_000)
            if requete == q && !finie {
                finie = true
                depot.erreur = t("Snapchat n'a pas répondu. Réessayez dans un instant.")
            }
        }
    }

    func oublier() {
        utilisateurs = []
        requete = ""
        finie = false
    }

    /// `add_friend`: a friend request to a user of the last search, on a tap.
    func ajouter(_ id: String, _ depot: Depot) {
        guard ajoutsEnCours.insert(id).inserted else { return }
        depot.commande(.snapchat, ["cmd": "add_friend", "number": id])
    }

    /// The bridge's `users` event.
    func recevoirUtilisateurs(_ v: [String: Any]) {
        guard v.chaine("query") == requete else { return }
        utilisateurs = v.objets("items").compactMap { o in
            let id = o.chaine("id")
            return id.isEmpty ? nil : UtilisateurSnap(id: id, nom: o.chaine("name"), pseudo: o.chaine("username"),
                                                      ami: o.booleen("friend"), demande: o.booleen("requested"))
        }
        finie = true
    }

    /// The bridge's `friend_added` event.
    func recevoirAmiAjoute(_ v: [String: Any]) {
        let id = v.chaine("user")
        ajoutsEnCours.remove(id)
        guard v.booleen("ok"), let i = utilisateurs.firstIndex(where: { $0.id == id }) else { return }
        utilisateurs[i].demande = true
    }
}

private let JAUNE_SNAP = Color(hex: 0xFFFC00)
private let ENCRE_SNAP = Color(hex: 0x111111)

/// The section at the bottom of « Nouveau message ».
struct NouveauxAmisSnapchat: View {
    @Environment(Depot.self) private var depot
    let texte: String
    private var amis: AmisSnapchat { AmisSnapchat.partage }

    var body: some View {
        let q = texte.trimmingCharacters(in: .whitespaces)
        let pret = q.count >= 3 && depot.pret(.snapchat)
        VStack(alignment: .leading, spacing: 0) {
            Text(t("Trouver de nouveaux amis"))
                .font(.system(size: 15, weight: .bold)).foregroundStyle(Theme.texteFort)
                .padding(.horizontal, 16).padding(.top, 18).padding(.bottom, 4)
            Button { amis.chercher(q, depot) } label: {
                Text(q.count >= 3 ? t("Chercher « %s » sur Snapchat").replacingOccurrences(of: "%s", with: q)
                                  : t("Écrivez un nom ou un pseudo (3 lettres ou plus)"))
                    .font(.system(size: 14, weight: .bold))
                    .foregroundStyle(pret ? ENCRE_SNAP : Theme.textePale)
                    .lineLimit(1)
                    .padding(.horizontal, 16).padding(.vertical, 9)
                    .background(pret ? JAUNE_SNAP : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            }
            .buttonStyle(.plain)
            .disabled(!pret)
            .padding(.horizontal, 16).padding(.vertical, 4)
            if !amis.requete.isEmpty && amis.requete == q {
                if !amis.finie {
                    Text(t("Recherche…")).foregroundStyle(Theme.textePale).padding(.horizontal, 16).padding(.vertical, 10)
                } else if amis.utilisateurs.isEmpty {
                    Text(t("Personne trouvée sur Snapchat.")).foregroundStyle(Theme.textePale).padding(.horizontal, 16).padding(.vertical, 10)
                } else {
                    ForEach(amis.utilisateurs) { u in ligne(u) }
                }
            }
        }
    }

    private func ligne(_ u: UtilisateurSnap) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 1) {
                Text(u.nom.isEmpty ? u.pseudo : u.nom).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                if !u.pseudo.isEmpty { Text("@" + u.pseudo).font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1) }
            }
            Spacer(minLength: 8)
            if u.ami {
                Text(t("Déjà ami")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            } else if u.demande {
                Text(t("Demande envoyée")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            } else {
                let enCours = amis.ajoutsEnCours.contains(u.id)
                Button { amis.ajouter(u.id, depot) } label: {
                    Text(enCours ? t("Envoi…") : t("Ajouter"))
                        .font(.system(size: 14, weight: .bold)).foregroundStyle(ENCRE_SNAP)
                        .padding(.horizontal, 16).padding(.vertical, 7)
                        .background(JAUNE_SNAP, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                }
                .buttonStyle(.plain)
                .disabled(enCours)
            }
        }
        .padding(.horizontal, 16).padding(.vertical, 8)
    }
}
