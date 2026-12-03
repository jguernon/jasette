// Jasette iOS — « Découvrir » (Discover): search a service's channel
// directory (IRC, Matrix, XMPP, Zulip; pont-irc/SALONS.md), join, open or
// leave a channel. The search is debounced (400 ms), 50 results per page,
// « Plus » asks for the next one.

import SwiftUI

struct DecouvrirView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let service: Service
    /// « Ouvrir »: closes the sheet and opens the conversation.
    var ouvrir: (String) -> Void
    @State private var d: Decouverte?
    @State private var nom = ""
    @State private var cle = ""

    var body: some View {
        NavigationStack {
            Group {
                if let d { contenu(d) } else { ProgressView() }
            }
            .scrollContentBackground(.hidden)
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle("\(service.chercheSalons ? t("Découvrir") : t("Rejoindre un groupe")) · \(service.titre)")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(t("Fermer")) { fermer() }
                }
            }
        }
        .preferredColorScheme(Theme.schema)
        .onAppear {
            if d == nil {
                // The first search comes from the debounced task below.
                d = depot.ouvrirDecouverte(service)
            }
        }
        .onDisappear { depot.fermerDecouverte() }
    }

    @ViewBuilder private func contenu(_ x: Decouverte) -> some View {
        @Bindable var d = x
        Form {
            if !service.chercheSalons {
                // WhatsApp: no directory, only an invite link.
                Section {
                    Text(t("WhatsApp n'a pas d'annuaire : colle le lien d'invitation d'un groupe ou d'une communauté."))
                        .font(Theme.police(13)).foregroundStyle(Theme.texte)
                }
            }
            if service.chercheSalons { Section {
                if d.serveurs.count > 1 {
                    Picker(t("Serveur"), selection: $d.serveur) {
                        ForEach(d.serveurs) { s in
                            Text(s.connecte ? s.nom : "\(s.nom) (\(t("non connecté")))").tag(s.id)
                        }
                    }
                } else if let s = d.serveurs.first {
                    HStack {
                        Text(t("Serveur"))
                        Spacer()
                        Text(s.nom).foregroundStyle(Theme.textePale)
                    }
                }
                HStack {
                    Image(systemName: "magnifyingglass").foregroundStyle(Theme.textePale)
                    TextField(t("Chercher un salon"), text: $d.requete)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.search)
                        .onSubmit { depot.chercherSalons() }
                    if d.recherche { ProgressView().controlSize(.small) }
                }
            } }

            if let e = d.erreur {
                Section {
                    Text(e).font(Theme.police(13)).foregroundStyle(Theme.danger)
                }
            }

            if service.chercheSalons { Section {
                if d.resultats.isEmpty && !d.recherche {
                    if service == .telegram && d.requete.trimmingCharacters(in: .whitespaces).count < 2 {
                        Text(t("Tape un nom pour chercher des canaux et groupes publics.")).foregroundStyle(Theme.textePale)
                    } else {
                        Text(t("Aucun salon trouvé.")).foregroundStyle(Theme.textePale)
                    }
                }
                ForEach(d.resultats) { r in
                    ligne(r, d)
                }
                if !d.suivant.isEmpty {
                    Button(t("Plus")) { depot.chercherSalons(suite: true) }
                        .disabled(d.recherche)
                }
            } header: {
                Text(t("Salons"))
            } footer: {
                if d.partiel {
                    Text(t("Liste partielle : le serveur n'a pas tout envoyé."))
                }
            } }

            Section {
                HStack {
                    TextField(exempleNom, text: $nom)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    Button(t("Rejoindre")) {
                        depot.rejoindreSalon(nom: nom)
                        nom = ""
                    }
                    .disabled(nom.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            } header: {
                switch service {
                case .telegram: Text(t("Rejoindre par nom ou lien"))
                case .whatsapp: Text(t("Lien d'invitation"))
                default: Text(t("Rejoindre par nom"))
                }
            }
        }
        // Debounced search: 400 ms after the last change of the query or the server.
        .task(id: "\(d.serveur)\u{1}\(d.requete)") {
            try? await Task.sleep(nanoseconds: 400_000_000)
            if Task.isCancelled { return }
            depot.chercherSalons()
        }
        .alert(t("Clé du salon"), isPresented: Binding(get: { d.cleDemandee != nil }, set: { if !$0 { d.cleDemandee = nil } }),
               presenting: d.cleDemandee) { demande in
            SecureField(t("Clé"), text: $cle)
            Button(t("Rejoindre")) {
                if demande.salon.isEmpty {
                    depot.rejoindreSalon(nom: demande.nom, cle: cle)
                } else {
                    depot.rejoindreSalon(id: demande.salon, cle: cle)
                }
                cle = ""
            }
            Button(t("Annuler"), role: .cancel) { cle = "" }
        } message: { demande in
            Text("\(demande.nom) : \(t("Ce salon demande une clé (mot de passe)."))")
        }
    }

    private var exempleNom: String {
        switch service {
        case .irc: return "#salon"
        case .matrix: return "#salon:matrix.org"
        case .xmpp: return "salon@conference.example.org"
        case .telegram: return t("@nom ou lien t.me/…")
        case .whatsapp: return t("Lien d'invitation (chat.whatsapp.com/…)")
        default: return t("Nom du salon")
        }
    }

    private func ligne(_ r: SalonTrouve, _ d: Decouverte) -> some View {
        let enCours = d.enCours.contains(r.id)
        return HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(r.nom).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                    if r.cle { Image(systemName: "key.fill").font(Theme.police(12)).foregroundStyle(Theme.averti) }
                    if r.invitation { Image(systemName: "envelope.fill").font(Theme.police(12)).foregroundStyle(Theme.averti) }
                }
                if !r.sujet.isEmpty {
                    Text(r.sujet).font(Theme.police(12)).foregroundStyle(Theme.texte).lineLimit(2)
                }
                HStack(spacing: 8) {
                    if r.membres >= 0 {
                        Label("\(r.membres)", systemImage: "person.2").labelStyle(.titleAndIcon)
                    }
                    if r.invitation { Text(t("sur invitation")) }
                    if r.cle { Text(t("clé requise")) }
                    if !r.alias.isEmpty && r.alias != r.nom { Text(r.alias).lineLimit(1) }
                }
                .font(Theme.police(11))
                .foregroundStyle(Theme.textePale)
            }
            Spacer(minLength: 6)
            if enCours {
                ProgressView().controlSize(.small)
            } else if r.rejoint {
                if depot.conv(r.id) != nil {
                    Button(t("Ouvrir")) {
                        fermer()
                        ouvrir(r.id)
                    }
                    .buttonStyle(.borderedProminent)
                } else {
                    Text(t("Rejoint")).font(Theme.police(13)).foregroundStyle(Theme.succes)
                }
            } else {
                Button(t("Rejoindre")) { depot.rejoindreSalon(id: r.id) }
                    .buttonStyle(.bordered)
            }
        }
        .padding(.vertical, 2)
        .contextMenu {
            if r.rejoint && service.quitteSalons {
                Button(t("Quitter le salon"), role: .destructive) { depot.quitterSalon(r.id) }
            }
        }
    }
}
