// Jasette iOS — the inbox: all the conversations from all the server's
// services (pinned ones on top), filters by service, connection
// status, access to settings.

import SwiftUI

struct ListeView: View {
    @Environment(Depot.self) private var depot
    @State private var chemin: [String] = []
    @State private var filtre: Depot.Filtre = .tout
    @State private var reglages = false
    /// The service whose « Découvrir » sheet is open.
    @State private var decouvrir: Service?

    var body: some View {
        NavigationStack(path: $chemin) {
            VStack(spacing: 0) {
                bandeauEtat
                filtres
                contenu
            }
            .background(Theme.liste.ignoresSafeArea())
            .navigationTitle("Jasette")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Theme.fond, for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    let annuaires = depot.servicesMontres.filter { $0.aUnAnnuaire && depot.etats[$0.cle] == "ready" }
                    if !annuaires.isEmpty {
                        Menu {
                            ForEach(annuaires) { s in
                                Button { decouvrir = s } label: { Text(s.titre) }
                            }
                        } label: {
                            Image(systemName: "number.square")
                        }
                        .accessibilityLabel(t("Découvrir des salons"))
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button { reglages = true } label: { Image(systemName: "gearshape") }
                        .accessibilityLabel(t("Réglages"))
                }
            }
            .navigationDestination(for: String.self) { id in
                FilView(convId: id)
            }
        }
        .sheet(isPresented: $reglages) {
            ReglagesView()
        }
        .sheet(item: $decouvrir) { s in
            DecouvrirView(service: s) { id in
                filtre = .groupes
                chemin = [id]
            }
        }
        .alert(depot.erreur ?? "", isPresented: Binding(get: { depot.erreur != nil }, set: { if !$0 { depot.erreur = nil } })) {
            Button(t("OK"), role: .cancel) {}
        }
        #if DEBUG
        .task { await essai() }
        #endif
    }

    @ViewBuilder private var bandeauEtat: some View {
        let texte: String? = switch depot.etatLien {
        case .branche: nil
        case .connexion, .aucun: t("Connexion…")
        case .reconnexion: t("Reconnexion…")
        }
        if let texte {
            VStack(spacing: 2) {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(texte).font(.footnote).foregroundStyle(Theme.texte)
                }
                if let e = depot.erreurLien {
                    Text(e).font(.caption).foregroundStyle(Theme.danger).multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 6)
            .background(Theme.surface)
        }
    }

    private var filtres: some View {
        let services = depot.servicesMontres.filter { s in depot.convs[s]?.isEmpty == false }
        return ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                puce(t("Tout"), image: nil, .tout)
                ForEach(services) { s in puce(s.titre, image: s.logo, .service(s)) }
                if depot.aDesGroupes { puce(t("Groupes"), image: nil, .groupes) }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
        }
        .background(Theme.fond)
    }

    private func puce(_ titre: String, image: String?, _ f: Depot.Filtre) -> some View {
        let choisi = filtre == f
        return Button {
            filtre = f
        } label: {
            HStack(spacing: 6) {
                if let image {
                    Image(image).resizable().frame(width: 18, height: 18).clipShape(RoundedRectangle(cornerRadius: 5))
                }
                Text(titre).font(.subheadline.weight(choisi ? .semibold : .regular))
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .foregroundStyle(choisi ? Color.white : Theme.texte)
            .background(choisi ? Theme.accent : Theme.surface, in: Capsule())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private var contenu: some View {
        let l = depot.liste(filtre)
        if l.isEmpty {
            VStack(spacing: 10) {
                Spacer()
                if depot.etatLien == .branche && depot.services.isEmpty {
                    Text(t("Aucun service n'est connecté sur ton serveur Jasette. Connecte-les sur le serveur."))
                } else if depot.etatLien != .branche || !depot.marquesRecues {
                    ProgressView()
                    Text(t("Chargement des conversations…"))
                } else {
                    Text(t("Aucune conversation"))
                }
                Spacer()
            }
            .font(.callout)
            .foregroundStyle(Theme.textePale)
            .multilineTextAlignment(.center)
            .padding(30)
            .frame(maxWidth: .infinity)
        } else if filtre == .groupes {
            // Grouped by parent (workspace, network, space, stream…), like the other clients' Groupes tab.
            List {
                ForEach(groupesParParent(l)) { g in
                    Section {
                        ForEach(g.convs) { c in ligne(c) }
                    } header: {
                        HStack(spacing: 6) {
                            Image(g.service.logo).resizable().frame(width: 16, height: 16)
                                .clipShape(RoundedRectangle(cornerRadius: 4))
                            Text(g.titre).lineLimit(1)
                        }
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Theme.texte)
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
        } else {
            List(l) { c in ligne(c) }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
        }
    }

    private func ligne(_ c: Conv) -> some View {
        NavigationLink(value: c.id) {
            LigneConv(conv: c, epinglee: depot.estEpinglee(c.id), sourdine: depot.estEnSourdine(c.id))
        }
        .listRowBackground(Theme.liste)
        .listRowInsets(EdgeInsets(top: 8, leading: 14, bottom: 8, trailing: 14))
        .listRowSeparatorTint(Theme.traitFin)
        .contextMenu {
            if c.large && c.service.aUnAnnuaire {
                Button(role: .destructive) {
                    depot.quitterSalon(c.id)
                } label: {
                    Label(t("Quitter le salon"), systemImage: "rectangle.portrait.and.arrow.right")
                }
            }
        }
    }

    /// A Groupes section: a service's parent (or the service itself for spaces without a parent).
    struct GroupeParent: Identifiable {
        let id: String
        let service: Service
        let titre: String
        var convs: [Conv]
    }

    /// The large spaces grouped by service then parent, in the services' order; inside, the list's order.
    private func groupesParParent(_ l: [Conv]) -> [GroupeParent] {
        var groupes: [GroupeParent] = []
        var index: [String: Int] = [:]
        for c in l {
            let cle = c.service.cle + "\u{1}" + c.parent
            if let i = index[cle] {
                groupes[i].convs.append(c)
            } else {
                let titre = c.parent.isEmpty ? c.service.titre
                    : "\(c.service.titre) · \(c.parentName.isEmpty ? c.parent : c.parentName)"
                index[cle] = groupes.count
                groupes.append(GroupeParent(id: cle, service: c.service, titre: titre, convs: [c]))
            }
        }
        let ordre = depot.servicesMontres
        return groupes.enumerated().sorted { a, b in
            let ia = ordre.firstIndex(of: a.element.service) ?? Int.max
            let ib = ordre.firstIndex(of: b.element.service) ?? Int.max
            return ia != ib ? ia < ib : a.offset < b.offset
        }.map(\.element)
    }

    #if DEBUG
    private func essai() async {
        if Essai.valeur("essaiEcran") == "reglages" {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            reglages = true
        }
        guard let id = Essai.valeur("essaiOuvrir") else { return }
        for _ in 0..<40 where depot.conv(id) == nil {
            try? await Task.sleep(nanoseconds: 250_000_000)
        }
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        chemin = [id]
    }
    #endif
}

struct LigneConv: View {
    let conv: Conv
    let epinglee: Bool
    var sourdine = false

    var body: some View {
        HStack(spacing: 12) {
            AvatarConv(conv: conv)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(conv.name.isEmpty ? "…" : conv.name)
                        .font(.body.weight(conv.unread ? .bold : .semibold))
                        .foregroundStyle(Theme.texteFort)
                        .lineLimit(1)
                    Spacer(minLength: 6)
                    if sourdine {
                        Image(systemName: "bell.slash.fill").font(.caption2).foregroundStyle(Theme.textePale)
                    }
                    if epinglee {
                        Image(systemName: "pin.fill").font(.caption2).foregroundStyle(Theme.textePale)
                    }
                    Text(heureListe(conv.time))
                        .font(.caption)
                        .foregroundStyle(conv.unread ? Theme.accent : Theme.textePale)
                }
                HStack(alignment: .center) {
                    Text((conv.fromMe ? "\(t("Moi")) : " : "") + conv.preview)
                        .font(.subheadline.weight(conv.unread ? .semibold : .regular))
                        .foregroundStyle(conv.unread ? Theme.texte : Theme.apercu)
                        .lineLimit(2)
                    Spacer(minLength: 6)
                    if conv.unread || conv.mentions > 0 {
                        Circle().fill(Theme.accent).frame(width: 10, height: 10)
                    }
                }
            }
        }
        .padding(.vertical, 2)
    }
}
