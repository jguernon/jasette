// Jasette iOS — the minimal settings: the server, its services, Conversations,
// « Quoi de neuf », the phone's contacts
// (ClassementReglages.swift), the language,
// « À propos » (About) and « Déconnecter » (Disconnect). « Autres serveurs »:
// extra servers, each paired on its own, that can serve some services.

import SwiftUI

struct ReglagesView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    @State private var confirmer = false
    @State private var ajouter = false
    @State private var aRetirer: MetaServeur?

    var body: some View {
        @Bindable var langue = Langue.partagee
        NavigationStack {
            ScrollViewReader { defile in
            Form {
                Section(t("Votre serveur")) {
                    ligne(t("Adresse"), depot.config?.adresse ?? "")
                    ligne(t("Cet appareil"), depot.config?.nom ?? "")
                    HStack {
                        Text(t("État"))
                        Spacer()
                        Circle().fill(depot.etatLien == .branche ? Theme.succes : Theme.averti).frame(width: 8, height: 8)
                        Text(etatLien).foregroundStyle(Theme.textePale)
                    }
                    if let e = depot.erreurLien, depot.etatLien != .branche {
                        Text(e).font(.footnote).foregroundStyle(Theme.danger)
                    }
                }

                if !depot.services.isEmpty {
                    Section {
                        ForEach(depot.servicesMontres) { s in
                            if s.aUnePageCompte {
                                NavigationLink {
                                    CompteServiceView(service: s)
                                } label: {
                                    ligneService(s)
                                }
                            } else {
                                ligneService(s)
                            }
                        }
                    } header: {
                        Text(t("Services"))
                    } footer: {
                        Text(t("Les services se connectent et se déconnectent sur le serveur. IRC, Matrix, Mastodon, XMPP, Zulip et GroupMe peuvent aussi se connecter d'ici."))
                    }
                }

                SectionClassement().id("conversations")
                SectionQuoiDeNeuf()
                SectionContactsTel()

                SectionPrive {
                    fermer()
                    // Once Réglages is closed: the view opens over the list.
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) { Prive.partage.vueOuverte = true }
                }

                Section {
                    ForEach(depot.supps) { m in
                        carte(m)
                    }
                    Button {
                        ajouter = true
                    } label: {
                        Label(t("Ajouter un serveur"), systemImage: "plus.circle")
                    }
                } header: {
                    Text(t("Autres serveurs"))
                } footer: {
                    Text(t("Chaque service passe par un seul serveur. Les marques (épinglées, archives…) restent sur le serveur principal."))
                }

                SectionNotifications()

                Section(t("Langue")) {
                    Picker(t("Langue"), selection: $langue.choix) {
                        Text(t("Automatique")).tag("auto")
                        Text("Français").tag("fr")
                        Text("English").tag("en")
                    }
                    .pickerStyle(.segmented)
                }

                Section(t("À propos")) {
                    BandeauLimite()
                        .listRowInsets(EdgeInsets(top: 8, leading: 12, bottom: 8, trailing: 12))
                    ligne(t("Version"), versionAffichee)
                    Text(t("Les notifications push et la connexion des services viendront dans une prochaine version. Jasette se met à jour quand l'app est ouverte."))
                        .font(.footnote).foregroundStyle(Theme.textePale)
                }

                Section {
                    Button(t("Déconnecter"), role: .destructive) { confirmer = true }
                }
            }
            .scrollContentBackground(.hidden)
            #if DEBUG
            .task {
                // `-essaiReglages conversations`: scrolled to that section (display only).
                guard let id = Essai.valeur("essaiReglages") else { return }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                defile.scrollTo(id, anchor: .top)
            }
            #endif
            }
            .background(Theme.fond.ignoresSafeArea())
            .navigationTitle(t("Réglages"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(t("Fermer")) { fermer() }
                }
            }
            .confirmationDialog(t("Ne plus utiliser ce serveur ?"), isPresented: $confirmer, titleVisibility: .visible) {
                Button(t("Déconnecter"), role: .destructive) {
                    fermer()
                    depot.oublierServeur()
                }
                Button(t("Annuler"), role: .cancel) {}
            } message: {
                Text(t("Cet appareil se débranchera du serveur Jasette. Tes services restent connectés sur le serveur ; pour revenir, il faudra jumeler de nouveau avec un nouveau code."))
            }
            .confirmationDialog(t("Retirer ce serveur ?"), isPresented: Binding(get: { aRetirer != nil }, set: { if !$0 { aRetirer = nil } }),
                                titleVisibility: .visible, presenting: aRetirer) { m in
                Button(t("Retirer ce serveur"), role: .destructive) { depot.retirerServeur(m.id) }
                Button(t("Annuler"), role: .cancel) {}
            } message: { m in
                Text("\(m.nom) : \(t("cet appareil l'oubliera ; ses services reviendront au serveur principal s'il les offre."))")
            }
            .sheet(isPresented: $ajouter) {
                NavigationStack {
                    JumelageView(surAjout: { ajouter = false })
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) {
                                Button(t("Annuler")) { ajouter = false }
                            }
                        }
                }
                .preferredColorScheme(.dark)
            }
            #if DEBUG
            .task {
                guard Essai.valeur("essaiSuppAdresse") != nil, depot.supps.isEmpty else { return }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
                ajouter = true
            }
            #endif
        }
        .preferredColorScheme(.dark)
    }

    /// An extra server: name, address, state, the services it offers (each with its toggle), « Retirer ».
    private func carte(_ m: MetaServeur) -> some View {
        let etat = depot.etatsSupp[m.id] ?? .aucun
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(m.nom).font(.body.weight(.semibold)).foregroundStyle(Theme.texteFort)
                    Text(depot.configsSupp[m.id]?.adresse ?? "").font(.caption).foregroundStyle(Theme.textePale)
                        .lineLimit(1).truncationMode(.middle)
                }
                Spacer()
                Circle().fill(etat == .branche ? Theme.succes : Theme.averti).frame(width: 8, height: 8)
                Text(texteEtat(etat, court: true)).font(.footnote).foregroundStyle(Theme.textePale)
            }
            if let e = depot.erreursSupp[m.id], etat != .branche {
                Text(e).font(.footnote).foregroundStyle(Theme.danger)
            }
            let offerts = Service.allCases.filter { (m.offerts ?? []).contains($0.cle) }
            if m.offerts == nil {
                Text(t("En attente de la première connexion…")).font(.footnote).foregroundStyle(Theme.textePale)
            } else if offerts.isEmpty {
                Text(t("Ce serveur n'offre aucun service.")).font(.footnote).foregroundStyle(Theme.textePale)
            } else {
                Text(t("Utiliser ce serveur pour :")).font(.footnote.weight(.semibold)).foregroundStyle(Theme.textePale)
                ForEach(offerts) { s in
                    Toggle(isOn: Binding(get: { m.routes.contains(s.cle) },
                                         set: { depot.router(s, vers: m.id, $0) })) {
                        HStack(spacing: 8) {
                            Image(s.logo).resizable().frame(width: 22, height: 22)
                                .clipShape(RoundedRectangle(cornerRadius: 6))
                            Text(s.titre)
                        }
                    }
                }
            }
            Button(t("Retirer ce serveur"), role: .destructive) { aRetirer = m }
                .buttonStyle(.borderless)
                .padding(.top, 2)
        }
        .padding(.vertical, 4)
    }

    private func ligne(_ titre: String, _ valeur: String) -> some View {
        HStack {
            Text(titre)
            Spacer()
            Text(valeur).foregroundStyle(Theme.textePale).lineLimit(1).truncationMode(.middle)
        }
    }

    private var etatLien: String { texteEtat(depot.etatLien, court: false) }

    private func texteEtat(_ e: EtatLien, court: Bool) -> String {
        switch e {
        case .branche: return court ? t("Connecté") : t("Connecté à ton serveur Jasette")
        case .connexion: return t("Connexion…")
        case .reconnexion: return t("Reconnexion…")
        case .aucun: return t("Hors ligne")
        }
    }

    /// A service row: logo, name, account, server, state (and Matrix's missing key).
    private func ligneService(_ s: Service) -> some View {
        HStack(spacing: 10) {
            Image(s.logo).resizable().frame(width: 26, height: 26)
                .clipShape(RoundedRectangle(cornerRadius: 7))
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 6) {
                    Text(s.titre)
                    if s.experimental { BadgeExperimental() }
                }
                if s == .snapchat {
                    // Server-only: it logs in from Jasette on the computer.
                    if let b = depot.blocageSnap {
                        Text(b.ligne).font(.caption).foregroundStyle(Theme.danger)
                    }
                    Text(t("Se connecte dans Jasette sur l'ordinateur (avertissement, puis web.snapchat.com) ; ce téléphone passe par le serveur."))
                        .font(.caption).foregroundStyle(Theme.textePale)
                }
                if let c = depot.comptes[s.cle] {
                    Text(c).font(.caption).foregroundStyle(Theme.textePale)
                }
                if case .supp(let id) = depot.source(s), let m = depot.supps.first(where: { $0.id == id }) {
                    Text("\(t("via")) \(m.nom)").font(.caption).foregroundStyle(Theme.textePale)
                }
                if s == .matrix && depot.cleManquante {
                    Text(t("Saisir la clé de récupération")).font(.caption).foregroundStyle(Theme.averti)
                }
            }
            Spacer()
            Text(texteEtatService(depot.etats[s.cle])).font(.footnote).foregroundStyle(Theme.textePale)
        }
    }
}


/// « Notifications »: local only, while Jasette is open or just left (Notifs.swift).
private struct SectionNotifications: View {
    @State private var actives = Notifs.partage.actives
    @State private var refus = false

    var body: some View {
        Section {
            Toggle(t("Notifications"), isOn: Binding(get: { actives }, set: { oui in
                Task {
                    let ok = await Notifs.partage.activer(oui)
                    actives = Notifs.partage.actives
                    refus = oui && !ok
                }
            }))
            if refus {
                Text(t("iOS les refuse : autorise-les dans Réglages > Jasette > Notifications.")).font(.footnote).foregroundStyle(Theme.danger)
            }
        } footer: {
            Text(t("Seulement quand Jasette est ouvert ou vient d'être quitté (environ 25 secondes) : iOS ne garde pas la connexion au serveur en arrière-plan. Les conversations en sourdine, privées ou marquées comme spam ne notifient pas."))
        }
    }
}
