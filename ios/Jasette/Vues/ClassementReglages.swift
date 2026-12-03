// Jasette iOS — Réglages > Conversations, as on Android: hiding older
// conversations (`cacher_apres_jours`), « Regrouper automatiquement » (per
// device), the services' order (`ordre_services`), the Spam folder and the
// trash (`spam` and `poubelle` marks). The marks are shared by the server.

import SwiftUI

/// The steps of `cacher_apres_jours` (Android's CACHER_APRES_JOURS).
let CRANS_CACHER = [0, 7, 15, 30, 60, 90, 182, 365]

/// « Tout afficher », « 7 jours », « 6 mois »…
func nomCacherApres(_ j: Int) -> String {
    switch j {
    case 0: return t("Tout afficher")
    case 182: return t("6 mois")
    case 365: return t("1 an")
    default: return "\(j) \(t("jours"))"
    }
}

/// The Réglages section.
struct SectionClassement: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        Section {
            // Shared marks (PROTOCOLE §5.5), in Android's order: garder_archives, cacher_apres_jours, presence_en_ligne.
            Toggle(isOn: Binding(get: { depot.marques.garderArchives }, set: { depot.choisirGarderArchives($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Garder les conversations archivées hors de la boîte de réception"))
                    Text(t("Un nouveau message ne les ramène plus dans la boîte de réception."))
                        .font(.footnote).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
            let jours = depot.cacherApresJours
            let proche = CRANS_CACHER.min { abs($0 - jours) < abs($1 - jours) } ?? 0
            Picker(selection: Binding(get: { proche }, set: { depot.choisirCacherApresJours($0) })) {
                ForEach(CRANS_CACHER, id: \.self) { j in Text(nomCacherApres(j)).tag(j) }
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Cacher les conversations plus anciennes de la boîte de réception"))
                    Text(t("Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours."))
                        .font(.footnote).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
            Toggle(isOn: Binding(get: { depot.marques.presenceEnLigne }, set: { depot.choisirPresenceEnLigne($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Afficher qui est en ligne et qui écrit"))
                    Text(t("Point vert sur les contacts actifs et « … » quand on vous écrit."))
                        .font(.footnote).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
            NavigationLink {
                RegrouperView()
            } label: {
                HStack {
                    Text(t("Regrouper automatiquement"))
                    Spacer()
                    let n = Regroupement.partage.actifs.count
                    if n > 0 { Text("\(n)").foregroundStyle(Theme.textePale) }
                }
            }
            if depot.servicesMontres.count > 1 {
                NavigationLink(t("Dans la boîte de réception")) { OrdreServicesView() }
                    .disabled(!depot.marquesRecues)
            }
            // The swipes on a list conversation (Gestes.swift) and an AI point's (Continuite.swift), on this device.
            NavigationLink(t("Gestes")) { ReglagesGestes() }
            NavigationLink {
                SpamView()
            } label: {
                HStack {
                    Text(t("Spam"))
                    Spacer()
                    let n = depot.listeSpam.count
                    if n > 0 { Text("\(n)").foregroundStyle(Theme.textePale) }
                }
            }
            NavigationLink {
                PoubelleView()
            } label: {
                HStack {
                    Text(t("Poubelle"))
                    Spacer()
                    let n = depot.dansLaPoubelle.count
                    if n > 0 { Text("\(n)").foregroundStyle(Theme.textePale) }
                }
            }
        } header: {
            Text(t("Conversations"))
        }
    }
}

/// « Regrouper automatiquement »: the five boxes, on this device only.
struct RegrouperView: View {
    var body: some View {
        let r = Regroupement.partage
        Form {
            Section {
                ForEach(GroupeAuto.allCases) { g in
                    Toggle(isOn: Binding(get: { r.actif(g) }, set: { r.choisir(g, $0) })) {
                        HStack(spacing: 12) {
                            AvatarGroupe(groupe: g, taille: 32)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(t(g.nomLong))
                                if let p = g.precision {
                                    Text(t(p)).font(.footnote).foregroundStyle(Theme.textePale)
                                }
                            }
                        }
                    }
                    .tint(Theme.accent)
                }
            } footer: {
                Text(t("Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés."))
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.fond.ignoresSafeArea())
        .navigationTitle(t("Regrouper automatiquement"))
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// The services' order (« Dans la boîte de réception »), shared by the server (`ordre_services`).
struct OrdreServicesView: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let l = depot.servicesMontres
        List {
            ForEach(l) { s in
                HStack(spacing: 12) {
                    Image(s.logo).resizable().frame(width: 26, height: 26).clipShape(RoundedRectangle(cornerRadius: 6))
                    Text(s.titre)
                    Spacer()
                    let i = l.firstIndex(of: s) ?? 0
                    Button { deplacer(l, i, -1) } label: { Image(systemName: "chevron.up") }
                        .buttonStyle(.borderless)
                        .disabled(i == 0)
                        .accessibilityLabel(t("Monter"))
                    Button { deplacer(l, i, 1) } label: { Image(systemName: "chevron.down") }
                        .buttonStyle(.borderless)
                        .disabled(i == l.count - 1)
                        .accessibilityLabel(t("Descendre"))
                }
                .listRowBackground(Theme.surface)
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.fond.ignoresSafeArea())
        .navigationTitle(t("Dans la boîte de réception"))
        .navigationBarTitleDisplayMode(.inline)
    }

    private func deplacer(_ l: [Service], _ i: Int, _ sens: Int) {
        let j = i + sens
        guard l.indices.contains(i), l.indices.contains(j) else { return }
        var n = l
        n.swapAt(i, j)
        // Services not offered right now keep their place after the shown ones.
        let caches = depot.ordreServices.compactMap(Service.init(rawValue:)).filter { !n.contains($0) }
        depot.choisirOrdreServices(n + caches)
    }
}

/// Réglages > Spam: the folder, each with « Pas du spam ».
struct SpamView: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let l = depot.listeSpam
        List {
            if l.isEmpty {
                Text(t("Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… »."))
                    .font(.callout).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.surface)
            } else {
                Section {
                    ForEach(l) { c in
                        HStack(spacing: 12) {
                            AvatarConv(conv: c, taille: 44)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(depot.nomAffiche(c).isEmpty ? "…" : depot.nomAffiche(c)).font(.body.weight(.semibold)).lineLimit(1)
                                let quand = depot.marques.spam[c.id] ?? 0
                                let marque = quand > 0 ? (Langue.partagee.anglais ? "Marked \(heureListe(quand))" : "Marquée \(heureListe(quand))") : ""
                                Text([marque, c.preview].filter { !$0.isEmpty }.joined(separator: " · "))
                                    .font(.footnote).foregroundStyle(Theme.textePale).lineLimit(1)
                            }
                            Spacer()
                            Button(t("Pas du spam")) { depot.pasSpam(c.id) }
                                .buttonStyle(.borderless)
                                .foregroundStyle(Theme.accent)
                        }
                        .listRowBackground(Theme.surface)
                    }
                } header: {
                    Text(Langue.partagee.anglais ? "\(l.count) conversation(s) · No notifications, out of the inbox"
                         : "\(l.count) conversation(s) · Sans notification, hors de la boîte")
                }
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.fond.ignoresSafeArea())
        .navigationTitle(t("Spam"))
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Réglages > Poubelle: the conversations put there by « Supprimer », each with « Remettre »; « Vider ».
struct PoubelleView: View {
    @Environment(Depot.self) private var depot
    @State private var vider = false

    var body: some View {
        let ids = depot.dansLaPoubelle
        let caches = depot.videesCachees
        List {
            if ids.isEmpty {
                Text(t("La poubelle est vide. « Effacer » est dans le menu d'une conversation, ou par un glissement (Réglages > Conversations)."))
                    .font(.callout).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.surface)
            } else {
                Section {
                    ForEach(ids, id: \.self) { id in
                        let c = depot.conv(id)
                        HStack(spacing: 12) {
                            if let c { AvatarConv(conv: c, taille: 44) }
                            VStack(alignment: .leading, spacing: 2) {
                                Text(c.map { depot.nomAffiche($0).isEmpty ? "…" : depot.nomAffiche($0) } ?? id).font(.body.weight(.semibold)).lineLimit(1)
                                let quand = depot.marques.poubelle[id] ?? 0
                                let le = Langue.partagee.anglais ? "Deleted \(heureListe(quand))" : "Effacée \(heureListe(quand))"
                                Text([le, c?.preview ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                                    .font(.footnote).foregroundStyle(Theme.textePale).lineLimit(1)
                            }
                            Spacer()
                            Button(t("Remettre")) { depot.remettre(id) }
                                .buttonStyle(.borderless)
                                .foregroundStyle(Theme.accent)
                        }
                        .listRowBackground(Theme.surface)
                    }
                } header: {
                    Text(t("Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam)."))
                        .textCase(nil)
                }
            }
            if caches > 0 {
                Text(Langue.partagee.anglais
                     ? "\(caches) conversation(s) already emptied: hidden on every device, until the person writes again."
                     : "\(caches) conversation(s) déjà vidée(s) : cachées sur tous les appareils, jusqu'à ce que la personne réécrive.")
                    .font(.footnote).foregroundStyle(Theme.textePale)
                    .listRowBackground(Color.clear)
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.fond.ignoresSafeArea())
        .navigationTitle(t("Poubelle"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if !ids.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(t("Vider"), role: .destructive) { vider = true }.foregroundStyle(Theme.danger)
                }
            }
        }
        .confirmationDialog(t("Vider la poubelle ?"), isPresented: $vider, titleVisibility: .visible) {
            Button(t("Vider"), role: .destructive) { depot.viderPoubelle() }
            Button(t("Annuler"), role: .cancel) {}
        } message: {
            Text(t("Ces conversations ne seront plus listées ici. Elles reviennent si la personne réécrit. Rien n'est supprimé chez le service."))
        }
    }
}

/// Réglages > « Quoi de neuf » (Android's SectionQuoiDeNeuf): « Afficher les notes de mes contacts » (`notes_contacts`).
struct SectionQuoiDeNeuf: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        Section(t("Quoi de neuf")) {
            Toggle(isOn: Binding(get: { depot.marques.notesContacts }, set: { depot.choisirNotesContacts($0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t("Afficher les notes de mes contacts"))
                    Text(t("Les notes Instagram, en petite bulle au-dessus des avatars du Head."))
                        .font(.footnote).foregroundStyle(Theme.textePale)
                }
            }
            .disabled(!depot.marquesRecues)
        }
    }
}

/// Réglages > « Contacts du téléphone »: the access (asked on a tap only), like Android's ChoixContacts.
struct SectionContactsTel: View {
    var body: some View {
        let ct = ContactsTel.partage
        if ct.aDemander || ct.refusee {
            Section {
                LigneAccesContacts()
            } footer: {
                Text(t("Jasette peut montrer les photos de tes contacts et les proposer dans « Nouveau message ». Tes contacts restent sur ce téléphone : ils ne sont jamais envoyés au serveur ni aux services."))
            }
        }
    }
}
