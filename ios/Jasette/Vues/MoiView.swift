// Jasette iOS — the « Moi » screen (Android's MonAvatar.kt and
// QuoiDeNeuf.kt): the « Quoi de neuf ? » bubble (my note, Publier,
// Effacer, a result per service), « Publier sur : » (`notes_services`
// mark) and « Changer d'avatar » (Google, Facebook, Instagram, an image
// from the phone, or the initial; kept on this device, like Android).

import PhotosUI
import SwiftUI

/// My avatar with, if I have an active note, a small badge at the top right: the note's first emoji, or « ! ».
struct AvatarMoiAvecNote: View {
    @Environment(Depot.self) private var depot
    var taille: CGFloat = 28

    var body: some View {
        AvatarMoi(taille: taille)
            .overlay(alignment: .topTrailing) {
                if let note = depot.noteActuelle {
                    Text(premierEmoji(note.text) ?? "!")
                        .font(.system(size: 10, weight: .bold))
                        .foregroundStyle(.black)
                        .frame(width: 18, height: 18)
                        .background(Circle().fill(.white))
                        .overlay(Circle().stroke(Color.black.opacity(0.28), lineWidth: 1))
                        .offset(x: 7, y: -7)
                }
            }
    }
}

/// The first emoji of [texte] (a whole grapheme: ZWJ, skin, flag), or nil.
func premierEmoji(_ texte: String) -> String? {
    texte.first { c in
        guard let u = c.unicodeScalars.first else { return false }
        return u.properties.isEmojiPresentation || (u.properties.isEmoji && c.unicodeScalars.count > 1)
    }.map(String.init)
}

struct MoiView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    @State private var publierOuvert = false
    @State private var avatarOuvert = false
    @State private var image: PhotosPickerItem?

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 0) {
                    BulleQuoiDeNeuf()
                    selecteurServices
                    repliable(t("Changer d'avatar"), avatarOuvert) { avatarOuvert.toggle() }
                    if avatarOuvert { choixAvatar }
                }
                .padding(.bottom, 16)
            }
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(t("Moi"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Theme.fond, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(t("OK")) { fermer() }
                }
            }
            .onChange(of: image) { _, item in
                guard let item else { return }
                image = nil
                Task {
                    if let d = try? await item.loadTransferable(type: Data.self), let j = PhotoCarree.jpeg(d) {
                        depot.choisirAvatarFichier(j)
                        fermer()
                    }
                }
            }
        }
    }

    /// A collapsible line: « titre ▸ » (« ▾ » when open).
    private func repliable(_ titre: String, _ ouvert: Bool, _ basculer: @escaping () -> Void) -> some View {
        Button(action: basculer) {
            HStack(spacing: 6) {
                Text(titre).font(.system(size: 15, weight: .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                Text(ouvert ? "▾" : "▸").font(.system(size: 15)).foregroundStyle(Theme.textePale)
                Spacer()
            }
            .padding(.horizontal, 20).padding(.vertical, 12)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    /// The name of the `notes_services` selection: « Tout », or the chosen services.
    private var nomSelection: String {
        let sel = depot.marques.notesServices
        if sel == ["tout"] { return t("Tout") }
        let noms = sel.map { Service(rawValue: $0)?.titre ?? $0.capitalized }
        return noms.isEmpty ? t("Tout") : noms.joined(separator: ", ")
    }

    /// « Publier sur : Tout ▸ »: « Tout », one box per connected compatible service, the Instagram audience.
    @ViewBuilder private var selecteurServices: some View {
        let compatibles = depot.servicesNotesCompatibles
        let sel = depot.marques.notesServices
        let tout = sel == ["tout"]
        repliable("\(t("Publier sur :")) \(nomSelection)", publierOuvert) { publierOuvert.toggle() }
        if publierOuvert {
            caseCochee(t("Tout"), t("Tous les services compatibles connectés, et ceux à venir"), tout, logo: nil) {
                depot.choisirNotesServices(["tout"])
            }
            if compatibles.isEmpty {
                Text(t("Aucun service compatible connecté."))
                    .font(.system(size: 13)).foregroundStyle(Theme.textePale)
                    .padding(.horizontal, 54).padding(.vertical, 4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            ForEach(compatibles) { s in
                let detail = switch s {
                case .instagram, .messenger: t("Note, 60 caractères, 24 h")
                case .whatsapp: t("Remplace « Infos » pendant 24 h")
                case .telegram: t("Remplace la bio, 70 caractères")
                case .bluesky: t("Remplace la description du profil")
                case .discord: t("Statut personnalisé")
                default: ""
                }
                caseCochee(s.titre, detail, tout || sel.contains(s.cle), logo: s) {
                    depot.choisirNotesServices(Notes.basculer(sel, s.cle, compatibles.map(\.cle)))
                }
            }
            if compatibles.contains(.instagram) && (tout || sel.contains("instagram")) {
                VStack(alignment: .leading, spacing: 6) {
                    Text(t("Audience Instagram")).font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.texte)
                    HStack(spacing: 8) {
                        ForEach([(0, t("Abonnés mutuels")), (1, t("Amis proches"))], id: \.0) { v, nom in
                            let actif = depot.audienceNotes == v
                            Button { depot.audienceNotes = v } label: {
                                Text(nom).font(.system(size: 13))
                                    .foregroundStyle(actif ? Color.white : Theme.texte)
                                    .padding(.horizontal, 12).padding(.vertical, 6)
                                    .background(actif ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .padding(.horizontal, 20).padding(.top, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func caseCochee(_ titre: String, _ detail: String, _ coche: Bool, logo: Service?, _ basculer: @escaping () -> Void) -> some View {
        Button(action: basculer) {
            HStack(spacing: 14) {
                Image(systemName: coche ? "checkmark.square.fill" : "square")
                    .font(.system(size: 20)).foregroundStyle(coche ? Theme.accent : Theme.textePale)
                if let logo {
                    Image(logo.logo).resizable().frame(width: 20, height: 20).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 5))
                }
                VStack(alignment: .leading, spacing: 1) {
                    Text(titre).font(.system(size: 15)).foregroundStyle(Theme.texteFort)
                    if !detail.isEmpty { Text(detail).font(.system(size: 12)).foregroundStyle(Theme.textePale) }
                }
                Spacer()
            }
            .padding(.horizontal, 20).padding(.vertical, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private var choixAvatar: some View {
        let actuel = depot.avatarSource.isEmpty ? "initiale" : depot.avatarSource
        let google = depot.avatarsMoi[.google] != nil
        let fb = depot.avatarsMoi[.messenger] != nil
        let ig = depot.avatarsMoi[.instagram] != nil
        // A service's avatar: only for the services served (or the one already chosen).
        let montre = { (s: Service) in depot.services.contains(s.cle) || actuel == s.cle }
        if montre(.google) {
            ligne("google", actuel, t("Avatar de Google Messages"), google ? t("Votre fiche sur le téléphone") : t("Aucune photo trouvée"),
                  dispo: google, logo: .google)
        }
        if montre(.messenger) {
            ligne("messenger", actuel, t("Avatar de Facebook"), fb ? (depot.comptes["messenger"] ?? "Messenger") : t("Quand Messenger sera connecté"),
                  dispo: fb, logo: .messenger)
        }
        if montre(.instagram) {
            ligne("instagram", actuel, t("Avatar d'Instagram"), ig ? (depot.comptes["instagram"] ?? "Instagram") : t("Quand Instagram sera connecté"),
                  dispo: ig, logo: .instagram)
        }
        // My photo on another service (WhatsApp, Signal, X…), when it is the one chosen by default.
        if let s = Service(rawValue: actuel), ![.google, .messenger, .instagram].contains(s), depot.avatarsMoi[s] != nil {
            ligne(s.cle, actuel, s.titre, depot.comptes[s.cle] ?? s.titre, dispo: true, logo: s)
        }
        let aFichier = depot.avatarFichier != nil
        PhotosPicker(selection: $image, matching: .images) {
            contenuLigne("fichier", actuel, t("Choisir une image…"), t("Une image de votre téléphone"), dispo: true) {
                if aFichier {
                    AvatarMoi(taille: 36, source: "fichier")
                } else {
                    Image(systemName: "person.crop.circle").font(.system(size: 26)).foregroundStyle(Theme.texte)
                }
            }
        }
        .buttonStyle(.plain)
        ligne("initiale", actuel, t("Initiale"), t("Sans photo"), dispo: true, logo: nil)
    }

    private func ligne(_ cle: String, _ actuel: String, _ titre: String, _ detail: String, dispo: Bool, logo: Service?) -> some View {
        Button {
            depot.avatarSource = cle
            fermer()
        } label: {
            contenuLigne(cle, actuel, titre, detail, dispo: dispo) {
                AvatarMoi(taille: 36, source: cle)
                    .overlay(alignment: .bottomTrailing) {
                        if let logo {
                            Image(logo.logo).resizable().frame(width: 16, height: 16)
                                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 4)).offset(x: 3, y: 3)
                        }
                    }
            }
        }
        .buttonStyle(.plain)
        .disabled(!dispo)
    }

    private func contenuLigne<I: View>(_ cle: String, _ actuel: String, _ titre: String, _ detail: String, dispo: Bool,
                                       @ViewBuilder image: () -> I) -> some View {
        HStack(spacing: 14) {
            image().frame(width: 40, height: 40)
            VStack(alignment: .leading, spacing: 1) {
                Text(titre).font(.system(size: 15, weight: .semibold)).foregroundStyle(dispo ? Theme.texteFort : Theme.textePale)
                Text(detail).font(.system(size: 13)).foregroundStyle(Theme.textePale)
            }
            Spacer()
            if cle == actuel { Image(systemName: "checkmark").foregroundStyle(Theme.accent) }
        }
        .padding(.horizontal, 20).padding(.vertical, 10)
        .contentShape(Rectangle())
    }
}

/// The « Quoi de neuf ? » bubble: my current note, a field, Publier and Effacer, then a result per service.
struct BulleQuoiDeNeuf: View {
    @Environment(Depot.self) private var depot
    @State private var texte = ""

    var body: some View {
        let actuelle = depot.noteActuelle
        let choisis = depot.servicesNotesChoisis
        let limite = choisis.compactMap { Notes.limites[$0] }.min() ?? 60
        let reste = limite - Notes.longueur(texte.trimmingCharacters(in: .whitespacesAndNewlines))
        let enCours = depot.resultatsNotes.values.contains { $0.enCours }
        VStack(alignment: .leading, spacing: 8) {
            Text(t("Quoi de neuf ?")).font(.system(size: 18, weight: .bold)).foregroundStyle(Theme.texteFort)
            if let actuelle {
                Text(actuelle.text).font(.system(size: 15)).foregroundStyle(Theme.texteFort)
                    .padding(.horizontal, 12).padding(.vertical, 8)
                    .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
                    .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16).stroke(Theme.traitFin, lineWidth: 1))
                if actuelle.source == "musique" {
                    Text(t("🎵 La musique remplace ta note pendant que tu écoutes")).font(.system(size: 12)).foregroundStyle(Theme.textePale)
                }
            } else {
                Text(t("Aucune note pour l'instant.")).font(.system(size: 13)).foregroundStyle(Theme.textePale)
            }
            TextField(t("Partage une pensée…"), text: $texte, axis: .vertical)
                .lineLimit(1...3)
                .textInputAutocapitalization(.sentences)
                .padding(.horizontal, 16).padding(.vertical, 11)
                .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20).stroke(reste < 0 ? Theme.danger : Color.clear, lineWidth: 1))
            Text(choisis.isEmpty ? t("Aucun service compatible connecté.") : "\(reste) \(t("caractères restants"))")
                .font(.system(size: 12)).foregroundStyle(reste < 0 ? Theme.danger : Theme.textePale)
                .padding(.horizontal, 16)
            HStack(spacing: 8) {
                Button {
                    if depot.publierNote(texte) { texte = "" }
                } label: {
                    Text(t("Publier")).font(.system(size: 15, weight: .semibold))
                        .padding(.horizontal, 18).padding(.vertical, 9)
                }
                .buttonStyle(.borderedProminent)
                .tint(Theme.accent)
                .disabled(enCours || choisis.isEmpty || texte.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || reste < 0)
                Button(t("Effacer")) { depot.effacerNote() }
                    .foregroundStyle(actuelle != nil ? Theme.danger : Theme.textePale)
                    .disabled(enCours || actuelle == nil)
            }
            // After publishing: ✓ or the error, per service.
            ForEach(depot.servicesMontres.filter { depot.resultatsNotes[$0] != nil }) { s in
                if let r = depot.resultatsNotes[s] {
                    HStack(spacing: 8) {
                        Image(s.logo).resizable().frame(width: 16, height: 16).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 4))
                        if r.enCours {
                            Text("\(s.titre) : \(t("publication…"))").foregroundStyle(Theme.textePale)
                        } else if let e = r.erreur {
                            Text("\(s.titre) : \(e)").foregroundStyle(Theme.danger)
                        } else {
                            Text(s.titre).foregroundStyle(Theme.texte)
                            Image(systemName: "checkmark").foregroundStyle(Theme.succes)
                        }
                    }
                    .font(.system(size: 13))
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.liste, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20).stroke(Theme.traitFin, lineWidth: 1))
        .padding(.horizontal, 16).padding(.vertical, 6)
    }
}
