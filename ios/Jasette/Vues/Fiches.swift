// Jasette iOS — the person's card and the group card (Android's
// FichePersonne.kt and FicheGroupe.kt), opened by tapping the name or the
// avatar at the top of a thread.
// Person: large avatar with its pencil (name and photo chosen by hand,
// `contacts_perso`), the names on the other services, « Même personne sur »
// (a tap opens that conversation; « Utiliser ce nom et cette photo »,
// « Délier »), the suggestions (« Oui » / « Pas la même personne ») and
// « Lier une autre conversation… » (`personnes`, `personnes_refus`).
// Group: its photo (`set_group_photo` when the service can, otherwise one
// kept by Jasette), its name and service, its members.

import PhotosUI
import SwiftUI

// MARK: - The person's card

struct FichePersonneView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let ancre: String
    @State private var lierOuvert = false
    @State private var edition = false
    /// « Mettre en sourdine… » for all the person's linked conversations.
    @State private var sourdine: DemandeSourdine?

    var body: some View {
        let g = depot.groupePersonne(ancre)
        let nom = depot.nomPersonne(g)
        ScrollView {
            VStack(spacing: 6) {
                // A contact's « Quoi de neuf ? » note, in a bubble above the head.
                if !lierOuvert, let note = g.ids.lazy.compactMap({ depot.noteDe($0) }).first {
                    Pensee(service: Service.de(note.conv), texte: note.text, temps: note.time)
                }
                if let photo = depot.meilleurePhoto(g) {
                    let taille: CGFloat = lierOuvert ? 72 : 140
                    // The ring of the person's story (§5.15); tapping opens it (the pencil keeps its own).
                    let enLigne = g.ids.contains { id in depot.conv(id).flatMap { depot.presenceDe($0) }?.online == true }
                    AvatarConv(conv: photo, taille: taille, logo: false, story: true, ouvrirStory: !lierOuvert, storyIds: g.ids)
                        .overlay(alignment: .bottomLeading) {
                            if enLigne { PointPresence(taille: taille * 0.7, fond: Theme.fond).padding(taille * 0.06) }
                        }
                        .overlay(alignment: .bottomTrailing) {
                            if !lierOuvert {
                                Button { edition = true } label: { Crayon(taille: taille) }
                                    .buttonStyle(.plain)
                                    .accessibilityLabel(t("Changer le nom et la photo"))
                            }
                        }
                }
                Text(nom)
                    .font(.system(size: 24, weight: .bold))
                    .foregroundStyle(Theme.texteFort)
                    .multilineTextAlignment(.center)
                    .padding(.top, 6)
                // Muted (Sourdine.swift): the crossed-out bell and until when.
                if !lierOuvert, let fin = depot.echeanceSourdine(g.ids) {
                    HStack(spacing: 6) {
                        Image(systemName: "bell.slash.fill").font(.system(size: 13))
                        Text(libelleSourdine(fin)).font(.system(size: 13))
                    }
                    .foregroundStyle(Theme.textePale)
                }
                // « Voir la story » (§5.15): opens it outside Jasette; its ring disappears everywhere.
                if !lierOuvert, let s = depot.premiereStory(g.ids) {
                    PetitBouton(texte: s.instagram ? t("Voir la story Instagram") : t("Voir la story Facebook"), plein: true) {
                        depot.ouvrirStory(s)
                    }
                }
                autresNoms(g, nom)
                Spacer().frame(height: 6)
                if lierOuvert {
                    ChoixLier(groupe: g.ids, retour: { lierOuvert = false }) { x in
                        depot.lierPersonne(depot.groupePersonne(ancre).ids, x)
                        lierOuvert = false
                    }
                } else {
                    liens(g)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 20)
        }
        .background(FondTheme().ignoresSafeArea())
        .presentationDragIndicator(.visible)
        .sheet(isPresented: $edition) { EditionPersonneView(ancre: ancre) }
        .fenetreSourdine($sourdine)
    }

    /// The names on the other services, if they differ.
    @ViewBuilder private func autresNoms(_ g: GroupePersonne, _ nom: String) -> some View {
        let lignes: [Conv] = {
            var vus = [mots(nom)]
            var l: [Conv] = []
            for id in g.ids {
                guard let c = depot.conv(id), !c.name.isEmpty else { continue }
                let m = mots(c.name)
                if vus.contains(m) { continue }
                vus.append(m)
                l.append(c)
            }
            return l
        }()
        ForEach(lignes) { c in
            HStack(spacing: 6) {
                Image(c.logoMarque).resizable().frame(width: 14, height: 14).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 4))
                Text(Langue.partagee.anglais ? "“\(c.name)” on \(depot.titreFil(c))" : "« \(c.name) » sur \(depot.titreFil(c))")
                    .font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
            }
        }
    }

    @ViewBuilder private func liens(_ g: GroupePersonne) -> some View {
        let ids = g.ids
        VStack(alignment: .leading, spacing: 4) {
            Titre(t("Même personne sur"))
            let seule = g.membres.count == 1
            ForEach(g.membres, id: \.id) { m in
                if let c = depot.conv(m.id) {
                    let detail: String? = switch m.lien {
                    case .ancre: nil
                    case .main: t("Lié à la main")
                    case .numero: t("Même numéro")
                    }
                    LigneFiche(conv: c, active: m.id == ancre, detail: detail, toucher: {
                        fermer()
                        if m.id != ancre { depot.aOuvrir = m.id }
                    }) {
                        // Any line that isn't already the main one: even with the same name, the photo may differ.
                        let principale = depot.marques.personnes.contains { $0.principal == m.id && $0.convs.contains(m.id) }
                        if !seule && !principale {
                            PetitBouton(texte: t("Utiliser ce nom et cette photo"), plein: false) { depot.choisirPrincipale(ids, m.id) }
                        }
                        if m.lien != .ancre {
                            PetitBouton(texte: t("Délier"), plein: false) { depot.delierPersonne(ids, m.id) }
                        }
                    }
                }
            }
            if seule {
                Text(t("Aucune autre conversation trouvée pour cette personne."))
                    .font(Theme.police(13)).foregroundStyle(Theme.textePale).padding(.horizontal, 8)
            }
            if !g.suggestions.isEmpty {
                Spacer().frame(height: 8)
                Titre(t("Est-ce la même personne ?"))
                ForEach(g.suggestions, id: \.id) { s in
                    if let c = depot.conv(s.id) {
                        LigneFiche(conv: c, active: false,
                                   detail: s.raison == .contact ? t("Nom d'un contact du téléphone qui a ce numéro") : t("Nom très proche"),
                                   toucher: nil) {
                            PetitBouton(texte: t("Oui"), plein: true) { depot.lierPersonne(ids, s.id) }
                            PetitBouton(texte: t("Pas la même personne"), plein: false) { depot.refuserPersonne(ids, s.id) }
                        }
                        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14).stroke(Theme.traitFin, lineWidth: 1))
                    }
                }
            }
            Spacer().frame(height: 6)
            Button {
                lierOuvert = true
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "plus").font(.system(size: 18, weight: .semibold))
                    Text(t("Lier une autre conversation…")).font(.system(size: 15, weight: .semibold))
                    Spacer()
                }
                .foregroundStyle(Theme.accent)
                .padding(.horizontal, 10).padding(.vertical, 12)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            // The person's mute: all their linked conversations (Sourdine.swift).
            Button {
                let ids = depot.groupePersonne(ancre).ids
                depot.basculerSourdine(ids) { sourdine = DemandeSourdine(ids: ids, nom: depot.nomPersonne(g)) }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: ids.contains { depot.estEnSourdine($0) } ? "bell" : "bell.slash")
                        .font(.system(size: 18, weight: .semibold))
                    Text(depot.texteSourdine(ids)).font(.system(size: 15, weight: .semibold))
                    Spacer()
                }
                .foregroundStyle(Theme.accent)
                .padding(.horizontal, 10).padding(.vertical, 12)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }
}

/// The pencil: a small round badge at the bottom of the large avatar.
private struct Crayon: View {
    let taille: CGFloat

    var body: some View {
        let d = taille * 0.25
        Image(systemName: "pencil")
            .font(.system(size: d * 0.45, weight: .bold))
            .foregroundStyle(.white)
            .frame(width: d, height: d)
            .background(Circle().fill(Theme.accent))
            .overlay(Circle().stroke(Theme.fond, lineWidth: 3))
    }
}

private struct Titre: View {
    let texte: String

    init(_ texte: String) { self.texte = texte }

    var body: some View {
        Text(texte).font(.system(size: 12, weight: .bold)).foregroundStyle(Theme.textePale)
            .padding(.leading, 4).padding(.top, 4)
    }
}

/// The thought bubble: the text large, the service and the time left, two small circles toward the head.
private struct Pensee: View {
    let service: Service
    let texte: String
    let temps: Int64

    var body: some View {
        let reste = temps > 0 ? temps + 24 * 3_600_000 - maintenantMs() : 0
        let legende = reste > 0 ? "\(service.titre) · \(restant(reste))" : service.titre
        VStack(spacing: 0) {
            VStack(spacing: 2) {
                Text(texte).font(.system(size: 19)).foregroundStyle(Theme.texteFort).multilineTextAlignment(.center)
                Text(legende).font(.system(size: 11)).foregroundStyle(Theme.textePale)
            }
            .padding(.horizontal, 18).padding(.vertical, 10)
            .frame(maxWidth: 300)
            .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 22))
            .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 22).stroke(Theme.traitFin, lineWidth: 1))
            Circle().fill(Theme.surface).frame(width: 11, height: 11).padding(.leading, 34).padding(.top, 3)
            Circle().fill(Theme.surface).frame(width: 6, height: 6).padding(.leading, 56).padding(.top, 1)
        }
    }

    private func restant(_ ms: Int64) -> String {
        let min = (max(ms, 0) + 59_999) / 60_000
        return min >= 60 ? "\(min / 60) h" : "\(max(min, 1)) min"
    }
}

struct PetitBouton: View {
    let texte: String
    let plein: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(texte)
                .font(.system(size: 13, weight: .semibold))
                .lineLimit(1)
                .foregroundStyle(plein ? Color.white : Theme.texteFort)
                .padding(.horizontal, 12).padding(.vertical, 6)
                .background(plein ? Theme.accent : Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                .overlay(Capsule().stroke(plein ? Color.clear : Theme.traitFin, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

/// A card's conversation: its own avatar and name, service, last message, date; [boutons] under the detail.
private struct LigneFiche<Boutons: View>: View {
    @Environment(Depot.self) private var depot
    let conv: Conv
    let active: Bool
    let detail: String?
    let toucher: (() -> Void)?
    @ViewBuilder var boutons: () -> Boutons

    var body: some View {
        let c = conv
        HStack(spacing: 12) {
            AvatarConv(conv: c, taille: 44, propre: true, story: true, ouvrirStory: true, presence: true, fondPoint: Theme.fond)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(c.name.isEmpty ? t("Sans nom") : c.name)
                        .font(.system(size: 15, weight: c.unread ? .bold : .semibold))
                        .foregroundStyle(Theme.texteFort).lineLimit(1)
                    Text(depot.titreFil(c)).font(.system(size: 12)).foregroundStyle(Theme.textePale).lineLimit(1)
                    if active {
                        Text(t("Ici")).font(.system(size: 11, weight: .semibold)).foregroundStyle(Theme.accent)
                            .padding(.horizontal, 6)
                            .background(Theme.accent.opacity(0.15), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                    }
                }
                HStack {
                    Text(c.preview.isEmpty ? c.service.titre : ligneApercu(c))
                        .font(.system(size: 13)).foregroundStyle(c.unread ? Theme.texteFort : Theme.textePale).lineLimit(1)
                    Spacer(minLength: 4)
                    if depot.estEnSourdine(c.id) {
                        Image(systemName: "bell.slash.fill").font(.system(size: 11)).foregroundStyle(Theme.textePale)
                    }
                    if c.time > 0 { Text(heureListe(c.time)).font(.system(size: 12)).foregroundStyle(Theme.textePale) }
                }
                if let detail { Text(detail).font(.system(size: 11)).foregroundStyle(Theme.textePale).lineLimit(1) }
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) { boutons() }
                }
                .padding(.top, 2)
            }
            if c.unread { Circle().fill(Theme.accent).frame(width: 10, height: 10) }
        }
        .padding(.horizontal, 10).padding(.vertical, 8)
        .background(active ? Theme.choisi : Color.clear, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14).stroke(active ? Theme.accent : Color.clear, lineWidth: 1))
        .contentShape(Rectangle())
        .onTapGesture { toucher?() }
    }
}

/// « Lier une autre conversation… »: search, service chips, one-to-one conversations not already on the card.
private struct ChoixLier: View {
    @Environment(Depot.self) private var depot
    let groupe: [String]
    let retour: () -> Void
    let choisir: (String) -> Void
    @State private var texte = ""
    @State private var filtre: Service?

    var body: some View {
        var vus = Set<String>()
        let cands = (depot.convs.values.flatMap { $0 } + depot.archivesServices.values.flatMap { $0 })
            .filter { !$0.group && !$0.large && !groupe.contains($0.id) && !depot.estPrivee($0.id) && vus.insert($0.id).inserted }
        let services = depot.servicesMontres.filter { s in cands.contains { $0.service == s } }
        let q = plier(texte.trimmingCharacters(in: .whitespaces))
        let chiffres = q.filter(\.isNumber)
        let liste = cands.filter { filtre == nil || $0.service == filtre }
            .filter { c in
                q.isEmpty || plier(c.name).contains(q)
                    || (chiffres.count >= 3 && (c.number.filter(\.isNumber).contains(chiffres) || c.id.contains(chiffres)))
            }
            .sorted { $0.time > $1.time }.prefix(40)
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Button(action: retour) {
                    Image(systemName: "chevron.left").font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
                        .frame(width: 36, height: 36)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(t("Retour"))
                Text(t("Lier une autre conversation…")).font(.system(size: 16, weight: .bold)).foregroundStyle(Theme.texteFort)
            }
            TextField(t("Rechercher"), text: $texte)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .padding(.horizontal, 14).padding(.vertical, 9)
                .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    puce(filtre == nil) {
                        Text(t("Tout")).font(Theme.police(15))
                    } action: { filtre = nil }
                    ForEach(services) { s in
                        puce(filtre == s) {
                            Image(s.logo).resizable().frame(width: 18, height: 18).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                            if filtre == s { Text(s.titre).font(Theme.police(15)).lineLimit(1) }
                        } action: { filtre = s }
                    }
                }
                .padding(.vertical, 4)
            }
            if liste.isEmpty {
                Text(t("Aucune conversation")).font(Theme.police(13)).foregroundStyle(Theme.textePale).padding(8)
            }
            ForEach(Array(liste)) { c in
                LigneFiche(conv: c, active: false, detail: nil, toucher: { choisir(c.id) }) { EmptyView() }
            }
        }
    }

    private func puce<L: View>(_ choisi: Bool, @ViewBuilder _ label: () -> L, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) { label() }
                .padding(.horizontal, 12).padding(.vertical, 7)
                .foregroundStyle(choisi ? Color.white : Theme.texte)
                .background(choisi ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
        }
        .buttonStyle(.plain)
    }
}

// MARK: - The pencil: name and photo chosen by hand

/**
 * The preview, « Changer la photo » (the system photo picker), the Name
 * field. Save: the photo is uploaded to the server (`put` « garder »
 * contact), then the `contacts_perso` mark. iOS does not write to the
 * phone's contacts (Android's « Contacts Google » box).
 */
struct EditionPersonneView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    let ancre: String
    @State private var nom = ""
    @State private var choix: PhotosPickerItem?
    @State private var photo: Data?
    @State private var occupe = false
    @State private var message: String?
    @State private var pret = false

    var body: some View {
        let g = depot.groupePersonne(ancre)
        let ids = g.ids
        let existante = depot.persoFiche(ids)
        let nomService = depot.nomServicePersonne(g)
        NavigationStack {
            Form {
                Section {
                    HStack(spacing: 16) {
                        if let photo, let i = UIImage(data: photo) {
                            Image(uiImage: i).resizable().aspectRatio(contentMode: .fill)
                                .frame(width: 84, height: 84).clipShape(Circle())
                        } else if let c = depot.meilleurePhoto(g) {
                            AvatarConv(conv: c, taille: 84, logo: false)
                        }
                        PhotosPicker(selection: $choix, matching: .images) {
                            Text(t("Changer la photo")).font(.system(size: 14, weight: .semibold))
                                .padding(.horizontal, 12).padding(.vertical, 6)
                                .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                                .overlay(Capsule().stroke(Theme.traitFin, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                        .disabled(occupe)
                    }
                    .padding(.vertical, 4)
                }
                Section(t("Nom")) {
                    TextField(nomService, text: $nom)
                        .textInputAutocapitalization(.words)
                }
                if let message {
                    Text(message).font(Theme.police(13)).foregroundStyle(Theme.danger)
                }
                if existante != nil {
                    Section {
                        Button(t("Rétablir")) {
                            depot.retablirContactPerso(ids)
                            fermer()
                        }
                        .disabled(occupe)
                    }
                }
            }
            .navigationTitle(t("Changer le nom et la photo"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(t("Annuler")) { fermer() }.disabled(occupe)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if occupe {
                        ProgressView()
                    } else {
                        Button(t("Enregistrer")) { enregistrer(ids) }
                    }
                }
            }
            .onAppear {
                if !pret {
                    nom = existante?.1.nom ?? ""
                    pret = true
                }
            }
            .onChange(of: choix) { _, item in
                guard let item else { return }
                Task {
                    let d = try? await item.loadTransferable(type: Data.self)
                    if let j = d.flatMap(PhotoCarree.jpeg) {
                        photo = j
                        message = nil
                    } else {
                        message = t("Image illisible")
                    }
                }
            }
        }
        .interactiveDismissDisabled(occupe)
    }

    /// The photo first (its path on the server), then the mark.
    private func enregistrer(_ ids: [String]) {
        let n = nom.trimmingCharacters(in: .whitespaces)
        guard let jpeg = photo else {
            depot.enregistrerContactPerso(ids, nom: n, photo: nil)
            fermer()
            return
        }
        occupe = true
        Task {
            let chemin = try? await depot.televerser(jpeg, nom: PhotoCarree.nom(jpeg), garder: "contact")
            depot.enregistrerContactPerso(ids, nom: n, photo: chemin)
            occupe = false
            if chemin == nil {
                // The name is saved all the same, as on Android.
                depot.erreur = t("La photo n'a pas pu être envoyée au serveur Jasette")
            }
            fermer()
        }
    }
}

// MARK: - The group card

struct FicheGroupeView: View {
    @Environment(Depot.self) private var depot
    let convId: String
    @State private var choix: PhotosPickerItem?
    @State private var occupe = false
    @State private var message: String?

    var body: some View {
        if let conv = depot.conv(convId) {
            contenu(conv)
        } else {
            Color.clear
        }
    }

    private func contenu(_ conv: Conv) -> some View {
        let reelle = PhotoCarree.servicesGroupe.contains(conv.service)
        let locale = !(depot.marques.contactsPerso[conv.id]?.photo.isEmpty ?? true)
        let membres = [t("Moi")] + conv.members.filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
        return ScrollView {
            VStack(spacing: 6) {
                PhotosPicker(selection: $choix, matching: .images) {
                    AvatarConv(conv: conv, taille: 140, logo: false)
                        .overlay(alignment: .bottomTrailing) {
                            Image(systemName: "pencil")
                                .font(.system(size: 18, weight: .bold))
                                .foregroundStyle(.white)
                                .frame(width: 40, height: 40)
                                .background(Circle().fill(Theme.accent))
                                .overlay(Circle().stroke(Theme.fond, lineWidth: 3))
                        }
                }
                .buttonStyle(.plain)
                .disabled(occupe)
                .accessibilityLabel(t("Changer la photo"))
                PhotosPicker(selection: $choix, matching: .images) {
                    Text(occupe ? t("Envoi…") : t("Changer la photo"))
                        .font(.system(size: 14, weight: .semibold)).foregroundStyle(Theme.accent)
                        .padding(.horizontal, 12).padding(.vertical, 4)
                }
                .buttonStyle(.plain)
                .disabled(occupe)
                if !reelle {
                    Text(t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)"))
                        .font(.system(size: 12)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center)
                }
                if locale {
                    Button(t("Retirer la photo locale")) {
                        depot.poserPhotoLocaleGroupe(conv.id, nil)
                        message = nil
                    }
                    .buttonStyle(.plain)
                    .font(.system(size: 13)).foregroundStyle(Theme.textePale)
                    .padding(.horizontal, 12).padding(.vertical, 4)
                }
                if let message { Text(message).font(.system(size: 13)).foregroundStyle(Theme.texte) }
                Spacer().frame(height: 6)
                let nom = depot.nomAffiche(conv)
                Text(nom.isEmpty ? t("Sans nom") : nom)
                    .font(.system(size: 22, weight: .bold)).foregroundStyle(Theme.texteFort)
                    .multilineTextAlignment(.center).lineLimit(2)
                HStack(spacing: 6) {
                    Image(conv.logoMarque).resizable().frame(width: 18, height: 18).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                    Text(depot.titreFil(conv)).font(.system(size: 14)).foregroundStyle(Theme.textePale)
                }
                Spacer().frame(height: 10)
                // The members: me first, then the others.
                Text("\(t("Membres du groupe")) · \(membres.count)")
                    .font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.texteFort)
                    .frame(maxWidth: .infinity, alignment: .leading)
                ForEach(Array(membres.enumerated()), id: \.offset) { _, n in
                    HStack(spacing: 12) {
                        let i = initiales(n)
                        ZStack {
                            Circle().fill(Theme.avatarDefaut)
                            if i.isEmpty {
                                Image(systemName: "person.fill").foregroundStyle(.white)
                            } else {
                                Text(i).font(.system(size: 15, weight: .semibold)).foregroundStyle(.white)
                            }
                        }
                        .frame(width: 40, height: 40)
                        Text(n).font(.system(size: 16)).foregroundStyle(Theme.texteFort).lineLimit(1)
                        Spacer()
                    }
                    .padding(.vertical, 6)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 20)
        }
        .background(FondTheme().ignoresSafeArea())
        .presentationDragIndicator(.visible)
        .onChange(of: choix) { _, item in
            guard let item else { return }
            choix = nil
            occupe = true
            Task {
                let d = try? await item.loadTransferable(type: Data.self)
                if let j = d.flatMap(PhotoCarree.jpeg) {
                    message = await depot.changerPhotoGroupe(conv, j)
                } else {
                    message = t("Image illisible")
                }
                occupe = false
            }
        }
    }
}
