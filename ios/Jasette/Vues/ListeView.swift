// Jasette iOS — the inbox: all the conversations from all the server's
// services (pinned ones on top), filters by service, connection
// status, access to settings.

import SwiftUI

struct ListeView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(Depot.self) private var depot
    @State private var chemin: [String] = []
    @State private var filtre: Depot.Filtre = .tout
    @State private var reglages = false
    /// The service whose « Découvrir » sheet is open.
    @State private var decouvrir: Service?
    /// The open automatic group (its conversations, in the Inbox).
    @State private var groupeOuvert: GroupeAuto?
    /// « Afficher » under the Inbox: the conversations hidden by `cacher_apres_jours`, until the view is left.
    @State private var anciennesMontrees = false
    /// « Marquer comme spam »: the conversation waiting for its confirmation.
    @State private var spam: Conv?
    /// The « Moi » screen (my avatar, « Quoi de neuf ? »).
    @State private var moi = false
    /// A short notice at the bottom (Android's snackbar), with « Annuler » when there is something to undo.
    @State private var annonce: Annonce?
    /// « Mettre en sourdine… »: the conversation waiting for its duration.
    @State private var sourdine: DemandeSourdine?
    /// « Mood »: the conversation waiting for its sheet.
    @State private var mood: DemandeMood?
    /// « Nouveau message » (the floating +).
    @State private var nouveau = false
    /// « Rechercher » (pull the list down): filters the view by name, members and preview, like Android.
    @State private var recherche = ""
    @State private var photos = false
    /// The Canaux tab's open accordions (closed by default), on this device only.
    @State private var canauxOuverts = Set(UserDefaults.standard.stringArray(forKey: "canaux_ouverts") ?? [])
    /// The height of the blurred header and bottom bar over the list.
    @State private var bordsListe = EdgeInsets()
    /// Favoris > « Réorganiser »: the rows are dragged by their handle (the `favoris` mark's order).
    @State private var reorganiser = false
    @Environment(\.horizontalSizeClass) private var classeLargeur
    #if DEBUG
    @State private var essaiEcran: String?
    #endif

    var body: some View {
        pile {
            contenu
                // Under the blurred header and bottom bar (the safe area it ignores pads it instead),
                // with room under the last row so it scrolls above the floating + (56 + 16 pt), like Android.
                .contentMargins(.top, bordsListe.top, for: .scrollContent)
                .contentMargins(.bottom, bordsListe.bottom + 80, for: .scrollContent)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .ignoresSafeArea(.container, edges: .vertical)
                .onGeometryChange(for: EdgeInsets.self, of: { $0.safeAreaInsets }) { bordsListe = $0 }
            .overlay(alignment: .bottomTrailing) {
                // The liquid glass +, like Android's BoutonNouveau (the ✨ button pressed).
                if !reorganiser {
                    BoutonNouveau { nouveau = true }
                    .padding(16)
                }
            }
            .overlay(alignment: .bottom) {
                if let a = annonce {
                    BandeAnnonce(annonce: a) { annonce = nil }
                        .padding(.horizontal, 12).padding(.bottom, 84)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                }
            }
            // The list runs under the header (with its chips) and the bottom bar, blurred, like Android's.
            .enteteFloute {
                bandeauEtat
                if montrePuces { filtres }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) { barreBas }
            .background(FondTheme(couche: Theme.liste).ignoresSafeArea())
            .navigationTitle(titre)
            .navigationBarTitleDisplayMode(.inline)
            // Hidden at rest: pulling the list down slides it in (Android's tirerPourChercher).
            .searchable(text: $recherche, placement: .navigationBarDrawer(displayMode: .automatic), prompt: Text(t("Rechercher")))
            .task(id: recherche) { await depot.chercherMessages(recherche) }
            .onChange(of: recherche) { _, q in depot.chercherContacts(q.trimmingCharacters(in: .whitespaces).count >= 2 ? q : "") }
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { moi = true } label: { AvatarMoiAvecNote(taille: 28) }
                        .accessibilityLabel(t("Moi"))
                }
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
                    if filtre == .tout {
                        Button { photos = true } label: { Image(systemName: "photo.on.rectangle") }
                            .accessibilityLabel(t("Médias"))
                    }
                    // Favoris: « Réorganiser » (drag the rows), then « Terminé ».
                    if filtre == .favoris && depot.favoris.count > 1 {
                        Button { withAnimation { reorganiser.toggle() } } label: {
                            Image(systemName: reorganiser ? "checkmark" : "arrow.up.arrow.down")
                        }
                        .accessibilityLabel(reorganiser ? t("Terminé") : t("Réorganiser"))
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    // « Empiler les profils » (Empiler.swift): grayed while no one is linked.
                    let liees = Empiler.liees(depot.marques.personnes)
                    Button { withAnimation { Empiler.partage.basculer() } } label: {
                        Image(systemName: Empiler.partage.actif && liees ? "person.2" : "person")
                    }
                    .disabled(!liees)
                    .accessibilityLabel(t("Empiler les profils"))
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button { reglages = true } label: { Image(systemName: "gearshape") }
                        .accessibilityLabel(t("Réglages"))
                }
            }
        }
        .sheet(isPresented: $photos) { GalerieMedias(messages: nil) }
        .sheet(isPresented: $reglages) {
            ReglagesView()
        }
        // The Private list's view (Prive.swift): from Réglages or the icon's quick action.
        .fullScreenCover(isPresented: Binding(get: { Prive.partage.vueOuverte }, set: { Prive.partage.vueOuverte = $0 })) {
            VuePrivee().environment(depot)
        }
        // A conversation that became private (here or on another device) leaves the normal app.
        .onChange(of: depot.marques.privees) { _, l in chemin.removeAll { l.contains($0) } }
        .sheet(isPresented: $nouveau) {
            NouveauView()
        }
        .sheet(isPresented: $moi, onDismiss: { depot.oublierResultatsNotes() }) {
            MoiView()
        }
        // A person card's line: that conversation replaces the open one.
        .onChange(of: depot.aOuvrir) { _, id in
            guard let id else { return }
            depot.aOuvrir = nil
            if depot.estPrivee(id) { return }
            chemin = [id]
        }
        .sheet(item: $decouvrir) { s in
            DecouvrirView(service: s) { id in
                filtre = .groupes
                chemin = [id]
            }
        }
        .confirmationSpam($spam)
        .fenetreSourdine($sourdine)
        .feuilleMood($mood)
        .onChange(of: depot.comptesServices) {
            if case let .service(s, n) = filtre, !depot.profils(s).contains(n) {
                filtre = .service(s, depot.profils(s).first ?? nil)
            }
        }
        .onChange(of: filtre) {
            groupeOuvert = nil
            reorganiser = false
            anciennesMontrees = false
            if filtre == .archives { depot.chargerArchives() }
        }
        .alert(depot.erreur ?? "", isPresented: Binding(get: { depot.erreur != nil }, set: { if !$0 { depot.erreur = nil } })) {
            Button(t("OK"), role: .cancel) {}
        }
        #if DEBUG
        .sheet(isPresented: Binding(get: { essaiEcran != nil }, set: { if !$0 { essaiEcran = nil } })) {
            if essaiEcran == "gestes" {
                NavigationStack { ReglagesGestes() }.preferredColorScheme(Theme.schema)
            } else if essaiEcran == "avatars" {
                EssaiAvatars()
            } else if let e = essaiEcran, e.hasPrefix("compte:"), let s = Service(rawValue: String(e.dropFirst(7))) {
                NavigationStack { CompteServiceView(service: s) }.preferredColorScheme(Theme.schema)
            } else {
                PaveCode(titre: t("Conversations privées"), sousTitre: t("Entre ton code"), verifie: false, annuler: { essaiEcran = nil }) { _ in nil }
                    .preferredColorScheme(Theme.schema)
            }
        }
        .task { await essai() }
        #endif
        // A tap on a notification (Notifs.swift): that conversation.
        .onAppear { Notifs.partage.ouvrir = { depot.aOuvrir = $0 } }
    }

    /// Shows [texte] for 4 s; [annuler]: the « Annuler » button.
    private func annoncer(_ texte: String, annuler: (() -> Void)? = nil) {
        let a = Annonce(texte: texte, annuler: annuler)
        withAnimation { annonce = a }
        Task {
            try? await Task.sleep(nanoseconds: 4_000_000_000)
            if annonce?.id == a.id { withAnimation { annonce = nil } }
        }
    }

    /// The service chips: in the Inbox and a service's view only.
    private var montrePuces: Bool {
        switch filtre {
        case .tout, .service: return groupeOuvert == nil
        default: return false
        }
    }

    private var titre: String {
        switch filtre {
        case .tout: return t("Boîte de réception")
        case .favoris: return t("Favoris")
        case .groupes: return t("Canaux")
        case .archives: return t("Archives")
        case .service(let s, let n): return depot.titreProfil(s, n, s.titreTuile)
        }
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
                    Text(texte).font(Theme.police(13)).foregroundStyle(Theme.texte)
                }
                if let e = depot.erreurLien {
                    Text(e).font(Theme.police(12)).foregroundStyle(Theme.danger).multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 6)
            .background(Theme.surface)
        }
    }

    /// The service chips (Inbox and a service's view), like Android's PucesInbox.
    @ViewBuilder private var filtres: some View {
        let services = depot.servicesMontres.filter { s in depot.convs[s]?.isEmpty == false }
        if services.count > 1 || services.contains(where: { depot.profils($0).count > 1 }) || filtre != .tout {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    puce(t("Tout"), image: nil, .tout, nonLus: 0)
                    ForEach(services) { s in
                        ForEach(depot.profils(s), id: \.self) { n in
                            let f = Depot.Filtre.service(s, n)
                            puce(depot.titreProfil(s, n, s.titreTuile), image: s.logoTuile, f, nonLus: depot.nonLus(f))
                        }
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
            }
        }
    }

    private func puce(_ titre: String, image: String?, _ f: Depot.Filtre, nonLus: Int) -> some View {
        let choisi = filtre == f
        return Button {
            filtre = choisi && f != .tout ? .tout : f
        } label: {
            HStack(spacing: 6) {
                if let image {
                    Image(image).resizable().frame(width: 18, height: 18).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                }
                Text(titre).font(.subheadline.weight(choisi ? .semibold : .regular))
                if nonLus > 0 { Pastille(n: nonLus) }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .foregroundStyle(choisi ? Color.white : Theme.texte)
            .background(choisi ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
        }
        .buttonStyle(.plain)
    }

    /// The bottom bar (Android's BarreBas): Inbox, Favorites, Channels, Archives.
    private var barreBas: some View {
        HStack(spacing: 0) {
            onglet(.tout, "tray.fill", t("Réception"))
            onglet(.favoris, "star.fill", t("Favoris"))
            onglet(.groupes, "number", t("Canaux"))
            onglet(.archives, "archivebox.fill", t("Archives"))
        }
        // Room above the icons and their unread badges (Android's BarreBas).
        .padding(.top, 14)
        .padding(.bottom, 2)
        .fondBarre(bords: .bottom)
        .overlay(alignment: .top) { Rectangle().fill(Theme.traitFin).frame(height: 0.5) }
    }

    private func onglet(_ f: Depot.Filtre, _ icone: String, _ nom: String) -> some View {
        // A service's view is part of the Inbox (its chips).
        let choisi: Bool = {
            if case .service = filtre, f == .tout { return true }
            return filtre == f
        }()
        // Réglages > Apparence: the Canaux and Archives tabs' badges can be turned off.
        let ap = Apparence.partagee
        let sans = (f == .groupes && !ap.pastilleCanaux) || (f == .archives && !ap.pastilleArchives)
        let n = sans ? 0 : depot.nonLus(f)
        return Button {
            if f == .tout && filtre == .tout { groupeOuvert = nil }
            filtre = f
        } label: {
            VStack(spacing: 3) {
                Image(systemName: icone)
                    .font(.system(size: 19))
                    .frame(height: 24)
                    .overlay(alignment: .topTrailing) {
                        if n > 0 { Pastille(n: n).offset(x: 14, y: -6) }
                    }
                Text(nom).font(.caption2.weight(choisi ? .semibold : .regular)).lineLimit(1)
            }
            .foregroundStyle(choisi ? Theme.accent : Theme.textePale)
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(nom)
    }

    /**
     * Réglages > Apparence > « Affichage en deux volets sur grand écran » (Android's
     * ChoixVolets): on a wide screen (iPad), the list on the left and the open
     * conversation on the right; otherwise the list, then the conversation full screen.
     */
    private var volets: Bool { classeLargeur == .regular && Apparence.partagee.deuxVolets }

    @ViewBuilder private func pile<C: View>(@ViewBuilder _ liste: () -> C) -> some View {
        if volets {
            NavigationSplitView {
                liste()
                    .navigationSplitViewColumnWidth(min: 320, ideal: 380, max: 460)
            } detail: {
                NavigationStack(path: $chemin) {
                    Theme.fil.ignoresSafeArea()
                        .overlay {
                            Image("Logo").resizable().scaledToFit().frame(width: 72, height: 72).opacity(0.25)
                        }
                        .navigationDestination(for: String.self) { id in
                            FilView(convId: id)
                        }
                }
            }
            .navigationSplitViewStyle(.balanced)
        } else {
            NavigationStack(path: $chemin) {
                liste()
                    .navigationDestination(for: String.self) { id in
                        FilView(convId: id)
                    }
            }
        }
    }

    @ViewBuilder private var contenu: some View {
        if !recherche.trimmingCharacters(in: .whitespaces).isEmpty {
            resultatsRecherche
        } else {
            contenuVue
        }
    }

    /// The search's results: the view's matching conversations, then (2 letters or more) the
    /// people: the phone's contacts, then those the bridges found (Android's « Personnes »).
    private var resultatsRecherche: some View {
        let q = recherche.trimmingCharacters(in: .whitespaces)
        let l = depot.chercher(filtre, q)
        let messages = depot.resultatsMessages(filtre, q)
        let tel = q.count >= 2 && filtre.montre("+1") ? contactsTelephone(q) : []
        let clesTel = Set(tel.map(\.cle))
        let trouves = q.count >= 2 ? depot.recherche.resultats.filter { p in
            let s = Service.de(p.id)
            return filtre.montre(p.id) && s != .claude && depot.conv(p.id) == nil && !depot.estPrivee(p.id)
                && !(s == .google && clesTel.contains(ContactsTel.cleDe(depot.recherche.numeros[p.id] ?? s.sansPrefixe(p.id))))
        } : []
        return List {
            if l.isEmpty && messages.isEmpty && tel.isEmpty && trouves.isEmpty {
                Text(t("Aucun résultat")).foregroundStyle(Theme.textePale)
                    .padding(.vertical, 18).listRowBackground(Theme.liste).listRowSeparator(.hidden)
            }
            ForEach(l) { c in ligne(c) }
            if !messages.isEmpty {
                Text(t("Messages")).font(Theme.police(13, .semibold)).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.liste).listRowSeparator(.hidden)
                ForEach(messages) { r in
                    let service = Service.de(r.id.conv)
                    let c = depot.conv(r.id.conv)
                    let nom = c.map { depot.nomAffiche($0) } ?? t("Sans nom")
                    Suggestion(nom: depot.titreProfil(service, profilFil(r.id.conv), service.titreTuile) + " · " + nom, detail: r.extrait(q),
                               service: service, conv: c, coche: nil) {
                        depot.cibleRecherche = (r.id, q)
                        chemin = [r.id.conv]
                    } appuiLong: {}
                    .listRowBackground(Theme.liste).listRowInsets(EdgeInsets()).listRowSeparator(.hidden)
                }
            }
            if !tel.isEmpty || !trouves.isEmpty {
                Text(t("Personnes"))
                    .font(Theme.police(13, .semibold)).foregroundStyle(Theme.textePale)
                    .listRowBackground(Theme.liste)
                    .listRowInsets(EdgeInsets(top: 14, leading: 16, bottom: 4, trailing: 16))
                    .listRowSeparator(.hidden)
                ForEach(tel) { c in
                    Suggestion(nom: c.nom, detail: "\(t("Contact")) · \(c.numero)", service: .google, conv: nil,
                               coche: nil, photoTel: .some(c.photo)) {
                        recherche = ""
                        depot.nouvelleConversation(.google, c.envoi)
                    } appuiLong: {}
                    .listRowBackground(Theme.liste).listRowInsets(EdgeInsets()).listRowSeparator(.hidden)
                }
                ForEach(trouves) { p in
                    let s = Service.de(p.id)
                    let detail = s == .google ? "\(t("Contact")) · \(depot.recherche.numeros[p.id] ?? s.sansPrefixe(p.id))" : depot.recherche.comptes[p.id].map { "\(s.titre) · \($0)" } ?? s.nouvelleConversation
                    Suggestion(nom: p.nom, detail: depot.titreProfil(s, profilFil(p.id), detail), service: s, conv: nil, coche: nil) {
                        recherche = ""
                        depot.nouvelleConversation(s, p.id)
                    } appuiLong: {}
                    .listRowBackground(Theme.liste).listRowInsets(EdgeInsets()).listRowSeparator(.hidden)
                }
            } else if q.count >= 2 && l.isEmpty && messages.isEmpty && depot.servicesMontres.contains(where: { depot.pret($0) && $0.cherchePersonnes }) {
                Text(t("Recherche…")).foregroundStyle(Theme.textePale).listRowBackground(Theme.liste)
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .scrollDismissesKeyboard(.immediately)
    }

    /// The phone's contacts matching [texte] (read on the device), without those that already have a Google conversation.
    private func contactsTelephone(_ texte: String) -> [ContactTrouve] {
        let ct = ContactsTel.partage
        guard ct.permis, depot.associe(.google) else { return [] }
        let existants = Set(((depot.convs[.google] ?? []) + (depot.archivesServices[.google] ?? []))
            .filter { !$0.group && !depot.estPrivee($0.id) }
            .map { ContactsTel.cleDe($0.number) }.filter { !$0.isEmpty })
        return ct.chercher(texte).filter { !existants.contains($0.cle) }
    }

    @ViewBuilder private var contenuVue: some View {
        let l = depot.liste(filtre, anciennes: anciennesMontrees)
        let head = filtre == .tout && groupeOuvert == nil ? depot.convsHead : []
        let cachees = filtre == .tout && !anciennesMontrees ? depot.anciennesCachees : 0
        if l.isEmpty && head.isEmpty && cachees == 0 {
            vide
        } else if filtre == .favoris && reorganiser {
            // « Réorganiser »: each row's handle drags it; the order goes to the shared `favoris` mark.
            List {
                ForEach(l) { c in
                    LigneConv(conv: c, epinglee: false, sourdine: depot.estEnSourdine(c.id))
                        .listRowBackground(Theme.liste)
                        .listRowInsets(EdgeInsets(top: 8, leading: 14, bottom: 8, trailing: 14))
                        .listRowSeparatorTint(Theme.traitFin)
                }
                .onMove { de, vers in depot.deplacerFavoris(l.map(\.id), de: de, vers: vers) }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .environment(\.editMode, .constant(.active))
        } else if filtre == .groupes {
            // Grouped by parent (workspace, server, network, space, stream…), each an accordion, closed by
            // default; a tap opens or closes it, remembered on this device only (like Android's « groupes_replies »).
            List {
                ForEach(groupesParParent(l)) { g in
                    let ouvert = canauxOuverts.contains(g.id)
                    enteteCanaux(g, ouvert: ouvert)
                    if ouvert {
                        ForEach(g.convs) { c in ligne(c) }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .animation(.easeInOut(duration: 0.2), value: canauxOuverts)
        } else if filtre == .tout && Empiler.partage.actif {
            // Stacked (Empiler.swift): the Inbox only, a person's linked conversations as one row.
            let (empilees, piles) = Empiler.empiler(l, depot.marques.personnes)
            boite(empilees, head: head, cachees: cachees, piles: piles)
        } else {
            boite(l, head: head, cachees: cachees)
        }
    }

    /// The Inbox (Head, pinned, automatic groups), Favorites, Archives or a service's view.
    private func boite(_ l: [Conv], head: [Conv], cachees: Int, piles: [String: Int] = [:]) -> some View {
        let nbEpingles = filtre == .favoris || filtre == .archives ? 0 : l.prefix { depot.estEpinglee($0.id) }.count
        let regrouper = filtre == .tout && Regroupement.partage.unActif
        let lignes: [LigneBoite]
        let nbTete: Int
        if let g = groupeOuvert, regrouper {
            lignes = l.dropFirst(nbEpingles).filter { depot.groupeActif($0) == g }.map { .conversation($0) }
            nbTete = 0
        } else if regrouper {
            lignes = repartir(l, nbEpingles: nbEpingles, maintenant: maintenantMs()) { depot.groupeActif($0) }
            nbTete = nbEpingles
        } else {
            lignes = l.map { .conversation($0) }
            nbTete = nbEpingles
        }
        return List {
            if let g = groupeOuvert, regrouper {
                enteteGroupe(g, lignes.compactMap { if case .conversation(let c) = $0 { return c } else { return nil } })
                if lignes.isEmpty {
                    Text(t("Aucune conversation dans ce groupe"))
                        .font(Theme.police(16)).foregroundStyle(Theme.textePale)
                        .listRowBackground(Theme.liste)
                }
            }
            if !head.isEmpty {
                GrilleHead(convs: head, ouvrir: { if volets { chemin = [$0] } else { chemin.append($0) } }, demanderSpam: { spam = $0 }, demanderSourdine: demanderSourdine,
                           demanderMood: { mood = DemandeMood(id: $0.id, nom: depot.nomAffiche($0)) },
                           actionFil: { c, a in
                               depot.actionFil = (c.id, a)
                               chemin = [c.id]
                           })
                    .listRowBackground(Theme.liste)
                    .listRowInsets(EdgeInsets(top: 4, leading: 6, bottom: 4, trailing: 6))
                    .listRowSeparatorTint(Theme.traitFin)
            }
            ForEach(Array(lignes.enumerated()), id: \.element.id) { i, ligne in
                switch ligne {
                case .conversation(let c):
                    self.ligne(c, epinglee: i < nbTete, pile: piles[c.id] ?? 0)
                case .rangee(let g, let membres):
                    RangeeGroupe(groupe: g, membres: membres) { groupeOuvert = g }
                        .listRowBackground(Theme.liste)
                        .listRowInsets(EdgeInsets(top: 8, leading: 14, bottom: 8, trailing: 14))
                        .listRowSeparatorTint(Theme.traitFin)
                }
            }
            if cachees > 0 && groupeOuvert == nil {
                Button {
                    anciennesMontrees = true
                } label: {
                    HStack {
                        Text(cachees == 1 ? t("1 conversation plus ancienne cachée") : "\(cachees) \(t("conversations plus anciennes cachées"))")
                            .foregroundStyle(Theme.textePale)
                        Spacer()
                        Text(t("Afficher")).foregroundStyle(Theme.accent)
                    }
                    .font(Theme.police(15))
                }
                .listRowBackground(Theme.liste)
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
    }

    /// An open group's header: back, its name, and « Tout marquer comme lu ».
    private func enteteGroupe(_ g: GroupeAuto, _ membres: [Conv]) -> some View {
        let nonLues = membres.filter(\.unread).map(\.id)
        return HStack(spacing: 10) {
            Button { groupeOuvert = nil } label: {
                Image(systemName: "chevron.left").font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(t("Retour"))
            AvatarGroupe(groupe: g, taille: 30)
            Text(t(g.titre)).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
            Spacer()
            Button(t("Tout marquer comme lu")) { depot.marquerTousLus(nonLues) }
                .buttonStyle(.plain)
                .font(Theme.police(15))
                .foregroundStyle(nonLues.isEmpty ? Theme.textePale : Theme.accent)
                .disabled(nonLues.isEmpty)
        }
        .listRowBackground(Theme.liste)
    }

    @ViewBuilder private var vide: some View {
        VStack(spacing: 10) {
            Spacer()
            if depot.etatLien == .branche && depot.services.isEmpty {
                Text(t("Aucun service n'est connecté sur ton serveur Jasette. Connecte-les sur le serveur."))
            } else if depot.etatLien != .branche || !depot.marquesRecues {
                ProgressView()
                Text(t("Chargement des conversations…"))
            } else if filtre == .archives && depot.archivesEnAttente {
                ProgressView()
                Text(t("Chargement des archives…"))
            } else if filtre == .archives {
                Text(t("Aucune conversation archivée"))
            } else if filtre == .favoris && depot.favoris.isEmpty {
                Text(t("Aucun favori : ajoutez-en par un appui long sur une conversation."))
            } else {
                Text(t("Aucune conversation"))
            }
            Spacer()
        }
        .font(Theme.police(16))
        .foregroundStyle(Theme.textePale)
        .multilineTextAlignment(.center)
        .padding(30)
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder private func rowBackground(selected: Bool) -> some View {
        if Theme.expressive {
            RoundedRectangle(cornerRadius: selected ? 30 : 16, style: .continuous)
                .fill(selected ? Theme.choisi : Theme.liste)
                .padding(.horizontal, 5).padding(.vertical, 2)
                .background(Theme.fond)
                .animation(reduceMotion ? nil : .spring(duration: 0.32, bounce: 0.25), value: selected)
        } else {
            selected ? Theme.choisi : Theme.liste
        }
    }

    private func ligne(_ c: Conv, epinglee: Bool? = nil, pile: Int = 0) -> some View {
        Group {
            if volets {
                // Two panes: the conversation opens on the right, the row stays chosen.
                Button { chemin = [c.id] } label: {
                    LigneConv(conv: c, epinglee: epinglee ?? depot.estEpinglee(c.id), sourdine: depot.estEnSourdine(c.id), pile: pile)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            } else {
                NavigationLink(value: c.id) {
                    LigneConv(conv: c, epinglee: epinglee ?? depot.estEpinglee(c.id), sourdine: depot.estEnSourdine(c.id), pile: pile)
                }
            }
        }
        .listRowBackground(rowBackground(selected: volets && chemin.first == c.id))
        .listRowInsets(EdgeInsets(top: 8, leading: 14, bottom: 8, trailing: 14))
        .listRowSeparatorTint(Theme.traitFin)
        .contextMenu {
            MenuConversation(conv: c, demanderSpam: { spam = $0 }, demanderSourdine: demanderSourdine,
                             demanderMood: { mood = DemandeMood(id: $0.id, nom: depot.nomAffiche($0)) },
                             actionFil: { a in
                                 depot.actionFil = (c.id, a)
                                 chemin = [c.id]
                             })
        }
        // The swipes (Gestes.swift): right and left, as set in Réglages > Conversations > Gestes.
        .swipeActions(edge: .leading, allowsFullSwipe: true) { boutonGeste(Gestes.partage.droite, c) }
        .swipeActions(edge: .trailing, allowsFullSwipe: true) { boutonGeste(Gestes.partage.gauche, c) }
    }

    private func demanderSourdine(_ c: Conv) {
        sourdine = DemandeSourdine(ids: [c.id], nom: depot.nomAffiche(c))
    }

    /// A swipe's revealed button: the action's color and icon (gray when it can't be done here).
    @ViewBuilder private func boutonGeste(_ a: ActionGeste, _ c: Conv) -> some View {
        if a != .rien {
            let archivee = depot.estArchivee(c)
            Button(role: a == .supprimer || (a == .archiver && c.peutArchiver) ? .destructive : nil) {
                agir(a, c, archivee: archivee)
            } label: {
                Label(a == .archiver && archivee ? t("Désarchiver") : a.nom, systemImage: a.icone(archivee: archivee))
            }
            .tint(a.couleur(possible: a != .archiver || c.peutArchiver))
        }
    }

    /// Android's RangeeGlissable `agir`: the action, and a notice with « Annuler » when it can be undone.
    private func agir(_ a: ActionGeste, _ c: Conv, archivee: Bool) {
        let id = c.id
        switch a {
        case .rien:
            break
        case .repondre:
            Gestes.partage.clavierPour = id
            if volets { chemin = [id] } else { chemin.append(id) }
        case .archiver:
            guard c.peutArchiver else {
                annoncer(t("Archivée par le service : désarchive-la dans son app."))
                return
            }
            depot.archiver(id, !archivee)
            annoncer(archivee ? t("Conversation désarchivée") : t("Conversation archivée")) {
                depot.archiver(id, archivee)
            }
        case .supprimer:
            // Into Jasette's trash (Réglages > Poubelle), never deleted at the service.
            depot.effacer(id)
            annoncer(Langue.partagee.anglais ? "Conversation hidden in Jasette" : "Conversation masquée dans Jasette") { depot.remettre(id) }
        }
    }

    /// An accordion's header: the service's logo (or the parent's icon), the name, the unread spaces, the chevron.
    private func enteteCanaux(_ g: GroupeParent, ouvert: Bool) -> some View {
        let nonLus = g.convs.filter(\.unread).count
        let icone = g.parent.isEmpty ? nil : depot.avatars[g.parent.hasPrefix(g.service.prefixe) ? g.parent : g.service.prefixe + g.parent]
        return Button {
            var o = canauxOuverts
            if o.contains(g.id) { o.remove(g.id) } else { o.insert(g.id) }
            canauxOuverts = o
            UserDefaults.standard.set(Array(o), forKey: "canaux_ouverts")
        } label: {
            HStack(spacing: 12) {
                let forme = RoundedRectangle(cornerRadius: Theme.carre ? 0 : 7)
                ImageDistante(chemin: icone, cote: 30) {
                    Image(g.service.logo).resizable()
                }
                .frame(width: 30, height: 30)
                .clipped()
                .clipShape(forme)
                VStack(alignment: .leading, spacing: 1) {
                    Text(g.titre).font(Theme.police(16, .bold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                    Text(g.convs.count == 1 ? t("1 salon") : "\(g.convs.count) \(t("salons"))")
                        .font(Theme.police(12)).foregroundStyle(Theme.textePale).lineLimit(1)
                }
                Spacer(minLength: 4)
                if nonLus > 0 { Pastille(n: nonLus) }
                Image(systemName: "chevron.down")
                    .font(.system(size: 14, weight: .semibold)).foregroundStyle(Theme.textePale)
                    .rotationEffect(.degrees(ouvert ? 0 : -90))
            }
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(ouvert ? t("Replier") : t("Déplier"))
        .listRowBackground(Theme.liste)
        .listRowSeparatorTint(Theme.traitFin)
    }

    /// A Groupes section: a service's parent (or the service itself for spaces without a parent).
    struct GroupeParent: Identifiable {
        let id: String
        let service: Service
        let titre: String
        var parent = ""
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
                groupes.append(GroupeParent(id: cle, service: c.service, titre: titre, parent: c.parent, convs: [c]))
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
        switch Essai.valeur("essaiVue") {
        case "favoris":
            filtre = .favoris
            // `-essaiReorg 1`: « Réorganiser » open (display only: nothing is moved).
            if Essai.valeur("essaiReorg") != nil {
                try? await Task.sleep(nanoseconds: 500_000_000)
                reorganiser = true
            }
        case "canaux": filtre = .groupes
        case "archives": filtre = .archives
        default: break
        }
        if Essai.valeur("essaiEcran") == "reglages" {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            reglages = true
        }
        // `-essaiEcran gestes` / `pave`: Réglages > Gestes, the Private keypad (display only, nothing set).
        // `-essaiEcran compte:<service>` (with `-essaiMode qr|telephone|avertissement`): a service's page, display only.
        if let e = Essai.valeur("essaiEcran"), e == "gestes" || e == "pave" || e == "avatars" || e.hasPrefix("compte:") {
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            essaiEcran = e
        }
        // `-essaiEcran nouveau` (with `-essaiNouveau <texte>`: a search, read only) / `nouveaugroupe` (display only).
        if let e = Essai.valeur("essaiEcran"), e == "nouveau" || e == "nouveaugroupe" {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            nouveau = true
        }
        // `-essaiRecherche <texte>`: the list's search filled in (read only).
        if let q = Essai.valeur("essaiRecherche") {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            recherche = q
        }
        if Essai.valeur("essaiEcran") == "moi" {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            moi = true
        }
        guard var id = Essai.valeur("essaiOuvrir") else { return }
        // `-essaiOuvrir echeance`: the first conversation with a deadline's ✨.
        if id == "echeance" {
            for _ in 0..<40 where depot.echeances.isEmpty {
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
            guard let e = depot.echeances.keys.sorted().first else { return }
            id = e
        }
        // `-essaiOuvrir fichiers`: the first Inbox conversation whose service takes files.
        if id == "fichiers" {
            for _ in 0..<40 where !depot.liste(.tout).contains(where: { $0.service.fichiers }) {
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
            guard let c = depot.liste(.tout).first(where: { $0.service.fichiers }) else { return }
            id = c.id
        }
        for _ in 0..<40 where depot.conv(id) == nil {
            try? await Task.sleep(nanoseconds: 250_000_000)
        }
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        chemin = [id]
    }
    #endif
}

struct LigneConv: View {
    @Environment(Depot.self) private var depot
    let conv: Conv
    let epinglee: Bool
    var sourdine = false
    /// Stacked row (Empiler.swift): the fake cards behind the service logo.
    var pile = 0

    var body: some View {
        // Not loaded (a favorite or Head of an absent service): its card, grayed when the service is gone.
        let absente = depot.absence(conv.id)
        HStack(spacing: 12) {
            // A story's ring (§5.15): tapping it opens it; the rest of the row opens the conversation.
            AvatarConv(conv: conv, etincelle: true, story: true, ouvrirStory: true, presence: true, grise: absente?.grise == true, pile: pile)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(depot.nomAffiche(conv).isEmpty ? "…" : depot.nomAffiche(conv))
                        .font(Theme.police(Apparence.partagee.liste(17), conv.unread ? .bold : .semibold))
                        .foregroundStyle(absente?.grise == true ? Theme.texte : Theme.texteFort)
                        .lineLimit(1)
                    Spacer(minLength: 6)
                    if sourdine {
                        Image(systemName: "bell.slash.fill").font(Theme.police(11)).foregroundStyle(Theme.textePale)
                    }
                    if epinglee {
                        Image(systemName: "pin.fill").font(Theme.police(11)).foregroundStyle(Theme.textePale)
                    }
                    if let ind = absente?.indication {
                        Text(ind).font(Theme.police(Apparence.partagee.liste(12))).italic().foregroundStyle(Theme.textePale)
                    } else {
                        Text(heureListe(conv.time))
                            .font(Theme.police(Apparence.partagee.liste(12)))
                            .foregroundStyle(conv.unread ? Theme.accent : Theme.textePale)
                    }
                }
                HStack(alignment: .center) {
                    // Someone is typing: « Écrit… » in the accent color (Presence.swift).
                    if depot.ecritDe(conv.id) != nil {
                        ApercuEcrit(taille: Apparence.partagee.liste(15), couleur: Theme.accent)
                    } else {
                        Text(ligneApercu(conv))
                            .font(Theme.police(Apparence.partagee.liste(15), conv.unread ? .semibold : .regular))
                            .foregroundStyle(conv.unread ? Theme.texte : Theme.apercu)
                            .lineLimit(2)
                    }
                    Spacer(minLength: 6)
                    // Several accounts on this service: whose conversation it is.
                    if conv.service == .claude || !conv.account.isEmpty {
                        Text(conv.service == .claude ? conv.titreService : depot.titreProfil(conv.service, profilFil(conv.id), conv.account)).font(Theme.police(Apparence.partagee.liste(12))).foregroundStyle(Theme.textePale)
                            .lineLimit(1).frame(maxWidth: 130, alignment: .trailing).fixedSize(horizontal: false, vertical: true)
                    }
                    if conv.unread || conv.mentions > 0 {
                        Circle().fill(Theme.accent).frame(width: 10, height: 10)
                    }
                }
            }
        }
        .padding(.vertical, 2)
    }
}

/// A notice at the bottom of the list.
struct Annonce: Identifiable {
    let id = UUID()
    let texte: String
    let annuler: (() -> Void)?
}

/// The notice's bar: its text, and « Annuler » when it can be undone.
struct BandeAnnonce: View {
    let annonce: Annonce
    let fermer: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            Text(annonce.texte).font(Theme.police(15)).foregroundStyle(Theme.texteFort)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let annuler = annonce.annuler {
                Button(t("Annuler")) {
                    annuler()
                    fermer()
                }
                .font(Theme.police(15, .semibold))
                .foregroundStyle(Theme.accent)
            }
        }
        .padding(.horizontal, 16).padding(.vertical, 12)
        .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14).stroke(Theme.traitFin, lineWidth: 1))
        .shadow(color: .black.opacity(0.4), radius: 10, y: 4)
    }
}

/// Floating + with the primary fill in Expressive and tinted glass in the other themes.
struct BoutonNouveau: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            let plus = Image(systemName: "plus")
                .font(.system(size: 26, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 56, height: 56)
            if Theme.expressive {
                plus.background(Theme.accentPlein, in: RoundedRectangle(cornerRadius: 20))
                    .shadow(color: .black.opacity(0.18), radius: 3, y: 2)
            } else {
                plus.verre(teinte: Theme.accent.opacity(0.35))
                    .shadow(color: .white.opacity(0.2), radius: 2)
            }
        }
        .buttonStyle(StyleAppui())
        // Its touch is its own (the glass alone lets it through to the row below).
        .contentShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
        .accessibilityLabel(t("Nouveau message"))
    }
}
