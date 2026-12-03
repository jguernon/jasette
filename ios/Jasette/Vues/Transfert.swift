// Jasette iOS — « Transférer » a message (long press in the thread), like
// Android's ui/Transfert.kt: its text without its quote, and its attachments
// already downloaded here (the others are left out), sent to another
// conversation (uploaded again, `send_media`); the open conversation doesn't move.

import SwiftUI
import UniformTypeIdentifiers

@MainActor
enum Transfert {
    /// The text forwarded: without the quote.
    static func texte(_ m: Msg) -> String { sansCitation(m.text).trimmingCharacters(in: .whitespacesAndNewlines) }

    /// The attachments already here (their server copy known).
    static func pieces(_ m: Msg, _ depot: Depot) -> [Piece] { m.attachments.filter { depot.medias[$0.mediaId] != nil } }

    /// Is there something to forward (a text or a downloaded attachment)?
    static func possible(_ m: Msg, _ depot: Depot) -> Bool { !m.local && (!texte(m).isEmpty || !pieces(m, depot).isEmpty) }

    /// Can [c] receive a forward? Not read-only, Claude, private, or a service that doesn't send.
    static func destination(_ c: Conv, _ depot: Depot) -> Bool {
        !c.readOnly && c.service != .claude && c.service.accepte("send") && !depot.estPrivee(c.id)
    }
}

extension Depot {
    /// Sends [m] into [dest]: its attachments (read from the local copy, uploaded again) and its text.
    func transferer(_ m: Msg, vers dest: String) {
        let sv = Service.de(dest)
        let tx = Transfert.texte(m)
        let ps = sv.fichiers ? Transfert.pieces(m, self) : []
        guard !ps.isEmpty else {
            envoyer(dest, tx)
            return
        }
        Task {
            var l: [PieceAEnvoyer] = []
            for p in ps {
                guard let distant = medias[p.mediaId], let u = await fichierLocal(distant) else { continue }
                let ext = UTType(mimeType: p.mime)?.preferredFilenameExtension.map { "." + $0 } ?? ""
                let nom = (p.name.isEmpty ? "fichier" + ext : p.name).replacingOccurrences(of: "/", with: "_")
                if let x = await Task.detached(operation: { Envoi.fichier(u, nom: nom, mime: p.mime) }).value { l.append(x) }
            }
            let refus = envoyerPieces(dest, l, texte: tx)
            if !refus.isEmpty { erreur = refus.joined(separator: "\n") }
        }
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
                                        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 4))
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
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(t("Transférer"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(t("Annuler")) { fermer() } }
            }
        }
        .preferredColorScheme(Theme.schema)
    }
}
