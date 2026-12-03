// Jasette iOS — « Transférer » a message (long press in the thread), like
// Android's ui/Transfert.kt: its text without its quote, sent to another
// conversation; the open conversation doesn't move. iOS sends no files
// yet: a message's attachments are not forwarded (only its text).

import SwiftUI

@MainActor
enum Transfert {
    /// The text forwarded: without the quote.
    static func texte(_ m: Msg) -> String { sansCitation(m.text).trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Is there something to forward?
    static func possible(_ m: Msg) -> Bool { !m.local && !texte(m).isEmpty }

    /// Can [c] receive a forward? Not read-only, Claude, private, or a service that doesn't send.
    static func destination(_ c: Conv, _ depot: Depot) -> Bool {
        !c.readOnly && c.service != .claude && c.service.accepte("send") && !depot.estPrivee(c.id)
    }
}

extension Depot {
    /// Sends [m]'s text into [dest] (an ordinary `send`, shown at once there).
    func transferer(_ m: Msg, vers dest: String) {
        envoyer(dest, Transfert.texte(m))
    }
}

/// The « Transférer » picker: a search field and the recent conversations (avatar, name, service).
struct ChoixTransfert: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let m: Msg
    let choisir: (String, String) -> Void
    @State private var filtre = ""

    var body: some View {
        let q = plier(filtre.trimmingCharacters(in: .whitespaces))
        var vus = Set<String>()
        let liste = (depot.liste(.tout, anciennes: true) + depot.liste(.groupes))
            .filter { Transfert.destination($0, depot) && $0.id != m.conv && vus.insert($0.id).inserted }
            .filter { c in
                q.isEmpty || plier(c.name).contains(q) || plier(depot.nomAffiche(c)).contains(q)
                    || c.members.contains { plier($0).contains(q) } || plier(c.service.titre).contains(q)
            }
            .sorted { $0.time > $1.time }
            .prefix(60)
        NavigationStack {
            List {
                if liste.isEmpty {
                    Text(t("Aucun résultat")).foregroundStyle(Theme.textePale).listRowBackground(Theme.fond)
                }
                ForEach(Array(liste)) { c in
                    let nom = depot.nomAffiche(c).isEmpty ? (c.members.isEmpty ? c.service.titre : c.members.joined(separator: ", "))
                        : depot.nomAffiche(c)
                    Button {
                        choisir(c.id, nom)
                    } label: {
                        HStack(spacing: 12) {
                            AvatarConv(conv: c, taille: 44, logo: false)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(nom).font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                                HStack(spacing: 6) {
                                    Image(c.service.logo).resizable().frame(width: 14, height: 14)
                                        .clipShape(RoundedRectangle(cornerRadius: 4))
                                    Text(c.service.titre).font(.system(size: 13)).foregroundStyle(Theme.textePale).lineLimit(1)
                                }
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .listRowBackground(Theme.fond)
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .searchable(text: $filtre, placement: .navigationBarDrawer(displayMode: .always))
            .background(Theme.fond.ignoresSafeArea())
            .navigationTitle(t("Transférer"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(t("Annuler")) { fermer() } }
            }
        }
        .preferredColorScheme(.dark)
    }
}
