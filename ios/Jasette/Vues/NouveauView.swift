// Jasette iOS — « Nouveau message » (the list's floating +), like Android's
// NouveauMessage (App.kt), Nouveau.kt and GroupeNeuf.kt: « À : », the
// service chips, « Créer un groupe », the known conversations, the people
// the bridges find (`search`), a number for Google Messages, an address
// for the open-protocol services. A tap opens or starts the conversation
// (`new`); in group mode it checks the person, and « Suivant » leads to the
// group's photo and name (`create_group`). Nothing is sent without a tap.

import PhotosUI
import SwiftUI

struct NouveauView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    @State private var texte = ""
    @State private var choix = ChoixNouveau()
    @State private var nomGroupe = ""
    @State private var details = false
    @State private var avis: String?
    @FocusState private var focus: Bool

    private var connectes: [Service] { depot.servicesMontres.filter { depot.associe($0) && $0.nouvelles } }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    champ
                    puces
                    // The phone's contacts for Google Messages: offered here, asked only on a tap.
                    if depot.associe(.google) && choix.montre(.google) && (ContactsTel.partage.aDemander || ContactsTel.partage.refusee) {
                        LigneAccesContacts().padding(.horizontal, 16).padding(.vertical, 8)
                    }
                    if choix.groupeOffert || choix.groupe { ligneGroupe }
                    if choix.groupe && !choix.choisis.isEmpty {
                        choisis
                        barreSuivant
                    }
                    if !choix.groupe && choix.filtre == nil && texte.isEmpty { contactsIA }
                    resultats
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(t("Nouveau message"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Theme.fond, for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button { finir() } label: { Image(systemName: "xmark") }
                        .accessibilityLabel(t("Fermer"))
                }
            }
            .navigationDestination(isPresented: $details) {
                NouveauGroupeView(choix: choix, nom: $nomGroupe) { finir() }
            }
            .overlay(alignment: .bottom) {
                if let avis {
                    Text(avis).font(Theme.police(13)).foregroundStyle(Theme.texteFort)
                        .padding(.horizontal, 14).padding(.vertical, 8)
                        .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                        .padding(.bottom, 24)
                        .transition(.opacity)
                }
            }
        }
        .preferredColorScheme(Theme.schema)
        .onAppear {
            focus = true
            #if DEBUG
            if let e = Essai.valeur("essaiNouveau") { texte = e }
            // `-essaiEcran nouveaugroupe`: the second step with two made-up people (display only).
            if Essai.valeur("essaiEcran") == "nouveaugroupe", let s = depot.servicesMontres.first(where: { $0.creeGroupes && depot.associe($0) }) {
                choix = ChoixNouveau(filtre: s, groupe: true,
                                     choisis: [Trouve(id: s.prefixe + "essai1", nom: "Alice Tremblay"),
                                               Trouve(id: s.prefixe + "essai2", nom: "Bruno Gagnon")])
                Task {
                    try? await Task.sleep(nanoseconds: 600_000_000)
                    details = true
                }
            }
            #endif
        }
        // The bridges are searched a moment after typing stops, only those of the chip.
        .task(id: "\(texte)|\(choix.filtre?.cle ?? "")|\(choix.groupe)") {
            try? await Task.sleep(nanoseconds: 300_000_000)
            if Task.isCancelled { return }
            let interroges = Set(depot.servicesMontres.filter { choix.montre($0) })
            depot.chercherContacts(texte, montre: interroges.count < depot.servicesMontres.count ? interroges : nil)
        }
        .onDisappear { depot.chercherContacts("") }
    }

    private func finir() {
        depot.chercherContacts("")
        AmisSnapchat.partage.oublier()
        fermer()
    }

    // MARK: - The top

    private var champ: some View {
        HStack(spacing: 10) {
            Text(t("À :")).foregroundStyle(Theme.textePale)
            TextField("", text: $texte, prompt: Text(t("Nom ou numéro de téléphone")).foregroundStyle(Theme.textePale))
                .focused($focus)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .foregroundStyle(Theme.texteFort)
                .submitLabel(.search)
            if !texte.isEmpty {
                Button { texte = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Theme.textePale) }
                    .accessibilityLabel(t("Effacer"))
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 11)
        .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
        .padding(.horizontal, 12).padding(.top, 8).padding(.bottom, 4)
    }

    /// « Tout », then each connected service; once a person is chosen, only theirs.
    private var puces: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                puce(actif: choix.filtre == nil, permise: choix.pucePermise(nil), action: { choix = choix.avecFiltre(nil) }) {
                    Text(t("Tout"))
                }
                ForEach(connectes) { s in
                    ForEach(depot.profils(s), id: \.self) { n in
                    puce(actif: choix.filtre == s && (n == nil || choix.compte == n), permise: choix.pucePermise(s, n), action: { choix = choix.avecFiltre(s, n) }) {
                        HStack(spacing: 6) {
                            Image(s.logo).resizable().frame(width: 18, height: 18).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                            Text(depot.titreProfil(s, n, s.titre)).lineLimit(1)
                        }
                    }
                    }
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 6)
        }
    }

    private func puce<C: View>(actif: Bool, permise: Bool, action: @escaping () -> Void, @ViewBuilder contenu: () -> C) -> some View {
        Button(action: action) {
            contenu()
                .font(.subheadline.weight(actif ? .semibold : .regular))
                .foregroundStyle(actif ? Color.white : (permise ? Theme.texte : Theme.textePale))
                .padding(.horizontal, 12).frame(height: 34)
                .background(actif ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                .opacity(permise ? 1 : 0.45)
        }
        .buttonStyle(.plain)
        .disabled(!permise)
    }

    /// « Créer un groupe »: group mode on (the accent circle) or off; only on a chip whose bridge creates groups.
    private var ligneGroupe: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                choix = choix.basculerGroupe()
                if !choix.groupe { nomGroupe = "" }
            } label: {
                HStack(spacing: 14) {
                    Image(systemName: "person.3.fill")
                        .font(.system(size: 17))
                        .foregroundStyle(choix.groupe ? Color.white : Theme.accent)
                        .frame(width: 42, height: 42)
                        .background(Circle().fill(choix.groupe ? Theme.accent : Theme.champ))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(t("Créer un groupe")).font(Theme.police(17, .semibold))
                            .foregroundStyle(choix.groupeOffert ? Theme.texteFort : Theme.textePale)
                        if choix.groupe && choix.choisis.isEmpty {
                            Text(t("Choisis les personnes du groupe")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
                        }
                    }
                    Spacer()
                    if choix.groupe { Image(systemName: "xmark").foregroundStyle(Theme.textePale) }
                }
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(choix.groupe ? Theme.choisi : Color.clear)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if choix.verrou != nil {
                Text(t("Un groupe reste sur un seul service"))
                    .font(Theme.police(12)).foregroundStyle(Theme.textePale)
                    .padding(.horizontal, 16).padding(.vertical, 4)
            }
        }
    }

    /// The chosen people, as chips; a tap removes one.
    private var choisis: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(choix.choisis) { p in
                    Button { choix = choix.basculer(p.id, p.nom) } label: {
                        HStack(spacing: 6) {
                            Text(initiales(p.nom)).font(.system(size: 10, weight: .semibold)).foregroundStyle(.white)
                                .frame(width: 24, height: 24).background(Circle().fill(Theme.avatarDefaut))
                            Text(p.nom).lineLimit(1).frame(maxWidth: 150)
                            Image(systemName: "xmark").font(.system(size: 11, weight: .semibold))
                        }
                        .font(Theme.police(15))
                        .foregroundStyle(.white)
                        .padding(.leading, 5).padding(.trailing, 12).frame(height: 34)
                        .background(Theme.accent, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("\(t("Retirer")) \(p.nom)")
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 6)
        }
    }

    /// « Suivant · n » (two people at least): the group's photo and name.
    private var barreSuivant: some View {
        HStack {
            Text(choix.pret ? "" : t("Choisis au moins deux personnes")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            Spacer()
            Button { details = true } label: {
                Text("\(t("Suivant")) · \(choix.choisis.count)")
                    .font(Theme.police(15, .semibold))
                    .foregroundStyle(choix.pret ? Color.white : Theme.textePale)
                    .padding(.horizontal, 18).frame(height: 42)
                    .background(choix.pret ? Theme.accent : Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            }
            .buttonStyle(.plain)
            .disabled(!choix.pret)
        }
        .padding(.horizontal, 12).padding(.vertical, 6)
    }

    // Saved keys refer only to entries in this catalogue, never to a person's chat.
    enum Assistant: String, CaseIterable {
        var cle: String { self == .dot ? "dots" : self == .grok ? "grok-bot" : rawValue }
        var fil: String { self == .claude ? "y:claude" : "y:assistant:" + cle }

        case dot, grok, muse, claude

        var infos: (nom: String, logo: String, url: String) {
            switch self {
            case .dot: return ("ChatGPT Dots", "service-chatgpt", "https://chatgpt.com/dots/home")
            case .grok: return ("Grok Bot", "service-grok", "https://grok.com/product/bot")
            case .muse: return ("Muse · Meta", "service-messenger", "https://muse.ai/")
            case .claude: return ("Claude", "service-claude", "https://claude.ai/new")
            }
        }
    }

    @State private var catalogue = false

    private func ligneAssistant(_ a: Assistant) -> some View {
        let dot = a == .dot ? depot.conv(a.fil) : nil
        return HStack {
            if let dot, depot.avatars[dot.id] != nil {
                AvatarConv(conv: dot, taille: 32, logo: false)
            } else {
                Image(a.infos.logo).resizable().frame(width: 32, height: 32)
            }
            VStack(alignment: .leading) {
                Text(dot.map { depot.nomAffiche($0) } ?? a.infos.nom).foregroundStyle(Theme.texteFort)
                Text(URL(string: a.infos.url)?.host ?? "").font(.caption).foregroundStyle(Theme.textePale)
            }
            Spacer()
        }
    }

    private var assistantsVisibles: [Assistant] {
        Assistant.allCases.filter { a in
            !depot.estPrivee(a.fil) && !(depot.conv(a.fil).map { depot.estEcartee($0) } ?? false)
        }
    }

    private func choisirAssistant(_ a: Assistant) {
        guard depot.pret(.claude) else { avis = t("Pas de connexion au serveur Jasette."); catalogue = false; return }
        let existe = depot.conv(a.fil) != nil
        if !existe { depot.commande(.claude, ["cmd":"assistant_add", "conv":a.cle]) }
        catalogue = false
        finir()
        if existe { depot.aOuvrir = a.fil }
    }

    private var contactsIA: some View {
        VStack(alignment: .leading) {
            Button { focus = false; catalogue = true } label: {
                Label(t("Ajouter un assistant"), systemImage: "plus.circle")
                    .foregroundStyle(Theme.accent).padding(.vertical, 10)
            }
            ForEach(assistantsVisibles, id: \.self) { a in
                if depot.conv(a.fil) != nil {
                    Button { choisirAssistant(a) } label: { ligneAssistant(a).padding(.vertical, 6) }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .sheet(isPresented: $catalogue) {
            NavigationStack {
                List(assistantsVisibles, id: \.self) { a in
                    Button { choisirAssistant(a) } label: {
                        HStack {
                            ligneAssistant(a)
                            Text(depot.conv(a.fil) == nil ? t("Ajouter") : t("Ouvrir"))
                        }
                    }
                }
                .navigationTitle(t("Ajouter un assistant"))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { Button(t("Fermer")) { catalogue = false } }
            }
        }
    }

    // MARK: - The suggestions

    @ViewBuilder private var resultats: some View {
        let q = plier(texte.trimmingCharacters(in: .whitespaces))
        if !q.isEmpty {
            let groupe = choix.groupe
            // The known one-to-one conversations (in group mode, those whose id gives the person).
            let existantes = convsConnues(q, groupe: groupe)
            let membresExistants = Set(existantes.compactMap { ChoixNouveau.membreDeConv($0) })
            // The phone's contacts (« Contact · numéro », with their photo), for Google Messages.
            let tel = choix.montre(.google) ? contactsTelephone(texte) : []
            let clesTel = Set(tel.map(\.cle))
            // The people the bridges found: with no conversation here, except in group mode (never a group, then);
            // no duplicate (by number) of a phone contact.
            let trouves = depot.recherche.resultats.filter { p in
                let s = Service.de(p.id)
                return s != .claude && choix.montreId(p.id) && (groupe || depot.conv(p.id) == nil)
                    && !(groupe && (ChoixNouveau.idGroupe(p.id) || membresExistants.contains(p.id)))
                    && !(s == .google && clesTel.contains(ContactsTel.cleDe(depot.recherche.numeros[p.id] ?? s.sansPrefixe(p.id))))
            }.prefix(groupe ? 12 : 8)
            let n = texte.trimmingCharacters(in: .whitespaces)
            let sms = estNumero(n) && depot.associe(.google) && Service.google.nouvelles && choix.montre(.google)
            let adresses = groupe ? [] : ChoixNouveau.adressesDirectes(n).filter { depot.associe($0) && $0.nouvelles && choix.montre($0) }

            ForEach(Array(existantes)) { c in
                let membre = ChoixNouveau.membreDeConv(c)
                let nom = depot.nomAffiche(c).isEmpty ? t("Sans nom") : depot.nomAffiche(c)
                Suggestion(nom: nom, detail: depot.titreFil(c), service: c.service, conv: c, coche: coche(membre)) {
                    if groupe {
                        if let membre { basculer(membre, nom) }
                    } else {
                        finir()
                        depot.aOuvrir = c.id
                    }
                } appuiLong: { commencer(membre, nom) }
            }
            ForEach(tel) { c in
                Suggestion(nom: c.nom, detail: "\(t("Contact")) · \(c.numero)", service: .google, conv: nil,
                           coche: coche(c.envoi), photoTel: .some(c.photo)) {
                    if groupe {
                        basculer(c.envoi, c.nom)
                    } else {
                        depot.nouvelleConversation(.google, c.envoi)
                        finir()
                    }
                } appuiLong: { commencer(c.envoi, c.nom) }
            }
            ForEach(Array(trouves)) { p in
                let s = Service.de(p.id)
                let detail = groupe ? s.titre
                    : (s == .google ? "\(t("Contact")) · \(depot.recherche.numeros[p.id] ?? s.sansPrefixe(p.id))" : depot.recherche.comptes[p.id].map { "\(s.titre) · \($0)" } ?? s.nouvelleConversation)
                Suggestion(nom: p.nom, detail: depot.titreProfil(s, profilFil(p.id), detail), service: s, conv: nil, coche: coche(p.id)) {
                    if groupe {
                        basculer(p.id, p.nom)
                    } else {
                        depot.nouvelleConversation(s, p.id)
                        finir()
                    }
                } appuiLong: { commencer(p.id, p.nom) }
            }
            if sms {
                Suggestion(nom: n, detail: groupe ? Service.google.titre : t("Nouveau message par Google Messages"),
                           service: .google, conv: nil, coche: coche(n)) {
                    if groupe {
                        basculer(n, n)
                    } else {
                        depot.nouvelleConversation(.google, n)
                        finir()
                    }
                } appuiLong: { commencer(n, n) }
            }
            ForEach(adresses) { s in
                // Several accounts: one row each, to choose which one writes (« 2~… »; the first has no mark).
                ForEach(depot.comptesPour(s).filter { choix.compte == nil || $0?.id == choix.compte }, id: \.?.id) { c in
                    Suggestion(nom: n, detail: c.map { "\(s.titre) · \($0.etiquette)" } ?? s.nouvelleConversation, service: s, conv: nil, coche: nil) {
                        depot.nouvelleConversation(s, c.map { $0.id == "1" ? n : "\($0.id)~\(n)" } ?? n)
                        finir()
                    } appuiLong: {}
                }
            }
            if existantes.isEmpty && tel.isEmpty && trouves.isEmpty && !sms && adresses.isEmpty {
                let cherche = q.count >= 2 && depot.servicesMontres.contains { choix.montre($0) && depot.pret($0) && $0.cherchePersonnes }
                Text(cherche ? t("Recherche…") : t("Aucun résultat"))
                    .foregroundStyle(Theme.textePale).padding(24)
            }
            if !groupe && depot.pret(.snapchat) && choix.montre(.snapchat) {
                NouveauxAmisSnapchat(texte: texte)
            }
        }
    }

    /**
     * The phone's contacts matching [texte] (read on the device, never sent): only
     * if Google Messages is connected, without those that already have a
     * one-to-one Google conversation (Android's contactsTelephone).
     */
    private func contactsTelephone(_ texte: String) -> [ContactTrouve] {
        let ct = ContactsTel.partage
        guard ct.permis, depot.associe(.google) else { return [] }
        let existants = Set(((depot.convs[.google] ?? []) + (depot.archivesServices[.google] ?? []))
            .filter { !$0.group && !depot.estPrivee($0.id) }
            .map { ContactsTel.cleDe($0.number) }.filter { !$0.isEmpty })
        return ct.chercher(texte).filter { !existants.contains($0.cle) }
    }

    /// The known one-to-one conversations matching [q] (in group mode, those whose id gives the person).
    private func convsConnues(_ q: String, groupe: Bool) -> [Conv] {
        var vus = Set<String>()
        var l: [Conv] = []
        for s in depot.servicesMontres where choix.montre(s) && s != .claude {
            for c in (depot.convs[s] ?? []) + (depot.archivesServices[s] ?? []) {
                if !choix.montreId(c.id) || c.group || c.large || depot.estPrivee(c.id) { continue }
                if groupe && ChoixNouveau.membreDeConv(c) == nil { continue }
                let nom = plier(depot.nomAffiche(c))
                let trouve = plier(c.name).contains(q) || nom.contains(q) || c.members.contains { plier($0).contains(q) }
                if trouve && vus.insert(c.id).inserted { l.append(c) }
            }
        }
        l.sort { $0.time > $1.time }
        return Array(l.prefix(groupe ? 12 : 6))
    }

    /// The check mark of a person who can be in a group; nil otherwise.
    private func coche(_ id: String?) -> Bool? {
        guard let id, !ChoixNouveau.idGroupe(id), Service.de(id).creeGroupes else { return nil }
        return choix.groupe ? choix.estChoisi(id) : nil
    }

    /// Group mode: adds or removes a person; the field clears for the next one.
    private func basculer(_ id: String, _ nom: String) {
        let apres = choix.basculer(id, nom)
        if apres.choisis.count > choix.choisis.count { texte = "" }
        choix = apres
    }

    /// Long press: a group starts with this person (their service), or they are added.
    private func commencer(_ id: String?, _ nom: String) {
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        guard let id, let apres = choix.commencer(id, nom) else {
            montrer(t("Pas encore offert pour ce service"))
            return
        }
        if apres.choisis.count > choix.choisis.count { texte = "" }
        choix = apres
    }

    private func montrer(_ s: String) {
        Task {
            withAnimation { avis = s }
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            if avis == s { withAnimation { avis = nil } }
        }
    }
}

/// A suggestion: the conversation's avatar (or the service's logo), the name, the detail; ✓ in group mode.
struct Suggestion: View {
    let nom: String
    let detail: String
    let service: Service
    let conv: Conv?
    let coche: Bool?
    /// A phone contact: its photo (nil: the Google Messages logo).
    var photoTel: Data?? = nil
    let action: () -> Void
    let appuiLong: () -> Void

    var body: some View {
        HStack(spacing: 14) {
            if let photoTel {
                PhotoContact(photo: photoTel, taille: 42)
            } else if let conv {
                AvatarConv(conv: conv, taille: 42)
            } else {
                Image(service.logo).resizable().frame(width: 42, height: 42).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 11))
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(nom).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                Text(detail).font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
            }
            Spacer(minLength: 0)
            if let coche {
                Image(systemName: coche ? "checkmark.circle.fill" : "circle")
                    .font(.system(size: 22))
                    .foregroundStyle(coche ? Theme.accent : Theme.textePale)
            }
        }
        .padding(.horizontal, 16).padding(.vertical, 10)
        .background(coche == true ? Theme.choisi : Color.clear)
        .contentShape(Rectangle())
        .onTapGesture(perform: action)
        .onLongPressGesture(minimumDuration: 0.45, perform: appuiLong)
        .accessibilityAddTraits(.isButton)
    }
}

/**
 * « Nouveau groupe »: the second step, once the people are chosen. The photo
 * (the service's own when its bridge sets it, otherwise kept by Jasette), the
 * name (when the service takes one), the members; « Créer le groupe · n ».
 */
struct NouveauGroupeView: View {
    @Environment(Depot.self) private var depot
    let choix: ChoixNouveau
    @Binding var nom: String
    let fini: () -> Void
    @State private var item: PhotosPickerItem?
    @State private var photo: Data?
    @State private var erreur: String?
    @State private var envoi = false
    @State private var mood: String?
    @State private var emoji: String?

    var body: some View {
        let s = choix.verrou ?? .whatsapp
        let reelle = ChoixNouveau.photoGroupe.contains(s)
        ScrollView {
            VStack(spacing: 18) {
                VStack(spacing: 8) {
                    PhotosPicker(selection: $item, matching: .images) {
                        ZStack(alignment: .bottomTrailing) {
                            Group {
                                if let photo, let ui = UIImage(data: photo) {
                                    Image(uiImage: ui).resizable().scaledToFill()
                                } else {
                                    Image(systemName: "person.3.fill").font(.system(size: 40)).foregroundStyle(Theme.accent)
                                        .frame(maxWidth: .infinity, maxHeight: .infinity).background(Theme.champ)
                                }
                            }
                            .frame(width: 112, height: 112).clipShape(Circle())
                            .overlay(Circle().stroke(Theme.traitFin, lineWidth: 1))
                            Image(systemName: "plus").font(.system(size: 16, weight: .bold)).foregroundStyle(.white)
                                .frame(width: 34, height: 34).background(Circle().fill(Theme.accent))
                                .overlay(Circle().stroke(Theme.fond, lineWidth: 3))
                        }
                    }
                    .buttonStyle(.plain)
                    PhotosPicker(selection: $item, matching: .images) {
                        Text(photo == nil ? t("Ajouter une photo") : t("Changer la photo")).font(Theme.police(13)).foregroundStyle(Theme.accent)
                    }
                    if !reelle {
                        Text(t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)"))
                            .font(Theme.police(12)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center).padding(.horizontal, 24)
                    }
                    if let erreur { Text(erreur).font(Theme.police(13)).foregroundStyle(Theme.danger) }
                }
                if s.nommeGroupes {
                    TextField("", text: $nom, prompt: Text(t("Nom du groupe (facultatif)")).foregroundStyle(Theme.textePale))
                        .foregroundStyle(Theme.texteFort)
                        .padding(.horizontal, 14).padding(.vertical, 12)
                        .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
                        .padding(.horizontal, 16)
                }
                VStack(alignment: .leading, spacing: 6) {
                    Text("\(t("Membres")) · \(choix.choisis.count + 1)").font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
                        .padding(.horizontal, 16)
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            membre(t("Moi"), actif: false)
                            ForEach(choix.choisis) { membre($0.nom, actif: true) }
                        }
                        .padding(.horizontal, 16)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                // Jasette's own Mood and quick emoji, put on the group as soon as it opens.
                VStack(alignment: .leading, spacing: 6) {
                    Text(t("Ambiance")).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).padding(.horizontal, 16)
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 4) {
                            ForEach([nil] + Mood.tous.map { Optional($0) }, id: \.?.id) { m in
                                CarteMood(m: m, choisi: m?.id == mood) { mood = m?.id }.frame(width: 92)
                            }
                        }
                        .padding(.horizontal, 12)
                    }
                }
                RangeeEmojiRapide(emoji: $emoji).padding(.horizontal, 16)
                Text(t("L’ambiance et l’emoji rapide sont visibles seulement pour toi dans Jasette. Tout le groupe voit le nom."))
                    .font(Theme.police(12)).foregroundStyle(Theme.textePale).padding(.horizontal, 16)
            }
            .padding(.vertical, 12)
        }
        .background(FondTheme().ignoresSafeArea())
        .safeAreaInset(edge: .bottom) {
            Button { creer(s) } label: {
                HStack {
                    if envoi { ProgressView().tint(.white) }
                    Text("\(t("Créer le groupe")) · \(choix.choisis.count + 1)").font(Theme.police(17, .semibold))
                }
                .foregroundStyle(.white)
                .frame(maxWidth: .infinity).frame(height: 50)
                .background(Theme.accent, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            }
            .buttonStyle(.plain)
            .disabled(envoi)
            .padding(.horizontal, 16).padding(.vertical, 10)
            .background(Theme.fond)
        }
        .navigationTitle(t("Nouveau groupe"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Image(s.logo).resizable().frame(width: 22, height: 22).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6))
            }
        }
        .onChange(of: item) { _, i in
            guard let i else { return }
            Task {
                let d = try? await i.loadTransferable(type: Data.self)
                if let j = d.flatMap(PhotoCarree.jpeg) {
                    photo = j
                    erreur = nil
                } else {
                    erreur = t("Image illisible")
                }
            }
        }
    }

    private func membre(_ n: String, actif: Bool) -> some View {
        Text(n).font(Theme.police(15)).lineLimit(1)
            .foregroundStyle(actif ? Color.white : Theme.texte)
            .padding(.horizontal, 12).frame(height: 34)
            .background(actif ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
    }

    /// Only on this tap: the photo goes up first, then `create_group`; the bridge opens the group.
    private func creer(_ s: Service) {
        guard choix.pret, !envoi else { return }
        envoi = true
        Task {
            let e = await depot.creerGroupe(s, membres: choix.membres, nom: s.nommeGroupes ? nom : "", jpeg: photo, mood: mood, emoji: emoji)
            envoi = false
            if let e { erreur = e } else { fini() }
        }
    }
}
