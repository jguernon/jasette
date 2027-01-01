// Jasette iOS — Réglages, like Android's (ui/Reglages.kt): the list of
// sections, each with its colored tile, its icon and a summary on the right,
// in Android's order (Comptes, Notifications, Sons, Quoi de neuf, Apparence,
// Conversations, Serveur Jasette, Liste privée, Spam, Poubelle, Langue,
// À propos); a tap opens the section's page.

import SwiftUI
import UIKit

/// The sections, in Android's order: name, tile color (and its EGA one), SF Symbol.
enum SectionReglages: String, CaseIterable, Identifiable {
    case comptes, notifications, sons, quoiDeNeuf, apparence, conversations, serveur, prive, spam, poubelle, langue, apropos
    var id: String { rawValue }

    var nom: String {
        switch self {
        case .comptes: return "Comptes"
        case .notifications: return "Notifications"
        case .sons: return "Sons"
        case .quoiDeNeuf: return "Quoi de neuf"
        case .apparence: return "Apparence"
        case .conversations: return "Conversations"
        case .serveur: return "Serveur Jasette"
        case .prive: return "Liste privée"
        case .spam: return "Spam"
        case .poubelle: return "Poubelle"
        case .langue: return "Langue"
        case .apropos: return "À propos"
        }
    }

    var couleur: (UInt32, UInt32) {
        switch self {
        case .comptes: return (0x8b5cf6, 0xaa00aa)
        case .notifications: return (0x16a34a, 0x00aa00)
        case .sons: return (0xf59e0b, 0xaa5500)
        case .quoiDeNeuf: return (0x06b6d4, 0x00aaaa)
        case .apparence: return (0xec4899, 0xaa00aa)
        case .conversations: return (0x14b8a6, 0x00aaaa)
        case .serveur: return (0x8b5cf6, 0xaa00aa)
        case .prive: return (0xf59e0b, 0xaa5500)
        case .spam: return (0xef4444, 0xaa0000)
        case .poubelle: return (0x64748b, 0x555555)
        case .langue: return (0x0ea5e9, 0x00aaaa)
        case .apropos: return (0x64748b, 0x555555)
        }
    }

    var icone: String {
        switch self {
        case .comptes: return "at"
        case .notifications: return "bell.fill"
        case .sons: return "speaker.wave.2.fill"
        case .quoiDeNeuf: return "pencil"
        case .apparence: return "paintpalette.fill"
        case .conversations: return "bubble.left.and.bubble.right.fill"
        case .serveur: return "server.rack"
        case .prive: return "lock.fill"
        case .spam: return "exclamationmark.octagon.fill"
        case .poubelle: return "trash.fill"
        case .langue: return "globe"
        case .apropos: return "info.circle.fill"
        }
    }
}

struct ReglagesView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    @State private var section: SectionReglages?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    ForEach(SectionReglages.allCases) { s in
                        NavigationLink(value: s) { ligne(s) }
                    }
                }
                .listRowBackground(Theme.surface)
            }
            .scrollContentBackground(.hidden)
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(t("Réglages"))
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: SectionReglages.self) { s in
                PageReglages(section: s, ouvrirPrive: ouvrirPrive)
            }
            .navigationDestination(item: $section) { s in
                PageReglages(section: s, ouvrirPrive: ouvrirPrive)
            }
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(t("Fermer")) { fermer() }
                }
            }
            #if DEBUG
            .task {
                // `-essaiReglages <section>` (comptes, sons, apparence, conversations…): that page (display only).
                guard let v = Essai.valeur("essaiReglages") else { return }
                let s = SectionReglages.allCases.first { $0.rawValue.lowercased() == v.lowercased() }
                try? await Task.sleep(nanoseconds: 600_000_000)
                section = s
            }
            #endif
        }
        .preferredColorScheme(Theme.schema)
    }

    /// « Ouvrir les conversations privées »: once Réglages is closed, the Private view opens over the list.
    private func ouvrirPrive() {
        fermer()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) { Prive.partage.vueOuverte = true }
    }

    /// A section's row: the colored tile and its icon, the name, the summary.
    private func ligne(_ s: SectionReglages) -> some View {
        HStack(spacing: 14) {
            Image(systemName: s.icone)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 32, height: 32)
                .background(Color(hex: Theme.ega ? s.couleur.1 : s.couleur.0), in: RoundedRectangle(cornerRadius: Theme.ega ? 0 : 9))
            Text(t(s.nom)).font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.texteFort)
                .lineLimit(1).fixedSize()
            Spacer(minLength: 10)
            Text(resume(s) ?? "").font(Theme.police(15)).foregroundStyle(Theme.textePale).lineLimit(1)
        }
    }

    /// The small summary on the right (« 8 connectés », the version…), or nil.
    private func resume(_ s: SectionReglages) -> String? {
        switch s {
        case .comptes:
            let n = depot.servicesMontres.filter { depot.associe($0) }.count
            return n == 1 ? t("1 connecté") : "\(n) \(t("connectés"))"
        case .sons:
            return Sons.JEUX.first { $0.0 == depot.marques.sonsConversation }.map { t($0.1) }
        case .conversations:
            return depot.cacherApresJours > 0 ? nomCacherApres(depot.cacherApresJours) : nil
        case .serveur:
            return depot.config?.adresse
        case .langue:
            switch Langue.partagee.choix {
            case "fr": return "Français"
            case "en": return "English"
            default: return t("Automatique")
            }
        case .apropos:
            return versionAffichee
        case .spam:
            let n = depot.listeSpam.count
            return n > 0 ? "\(n)" : nil
        case .poubelle:
            let n = depot.dansLaPoubelle.count
            return n > 0 ? "\(n)" : nil
        default:
            return nil
        }
    }
}

/// A section's page: its settings.
struct PageReglages: View {
    let section: SectionReglages
    /// « Ouvrir les conversations privées »: Réglages closes, then the view opens.
    let ouvrirPrive: () -> Void

    var body: some View {
        Group {
            switch section {
            case .spam: SpamView()
            case .poubelle: PoubelleView()
            default:
                Form {
                    switch section {
                    case .comptes: PageComptes()
                    case .notifications: PageNotifications()
                    case .sons: PageSons()
                    case .quoiDeNeuf: PageQuoiDeNeuf()
                    case .apparence: PageApparence()
                    case .conversations: PageConversations()
                    case .serveur: PageServeur()
                    case .prive: SectionPrive(ouvrir: ouvrirPrive)
                    case .langue: PageLangue()
                    case .apropos: PageAPropos()
                    case .spam, .poubelle: EmptyView()
                    }
                }
                .scrollContentBackground(.hidden)
                .background(FondTheme().ignoresSafeArea())
                .navigationTitle(t(section.nom))
                .navigationBarTitleDisplayMode(.inline)
            }
        }
    }
}

// MARK: - Comptes

/// Réglages > Comptes: the server card (its services' summary, « Détails »), then
/// « Dans la boîte de réception », « Regrouper automatiquement » and the stories.
private struct PageComptes: View {
    @Environment(Depot.self) private var depot
    @State private var details = false

    var body: some View {
        Section {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 12) {
                    Image(systemName: "house.fill").font(.system(size: 26)).foregroundStyle(Theme.accent)
                    Text("\(t("Votre serveur"))\(t(" : "))\(depot.config?.adresse ?? "")")
                        .font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.texteFort)
                }
                ForEach(Array(resumeServices.enumerated()), id: \.offset) { _, r in
                    HStack(spacing: 6) {
                        if let ok = r.2 {
                            Image(systemName: ok ? "checkmark" : "exclamationmark.triangle.fill").font(.system(size: 13)).foregroundStyle(r.1)
                        }
                        Text(r.0).font(Theme.police(15)).foregroundStyle(r.1)
                    }
                }
                Button { details.toggle() } label: {
                    HStack(spacing: 4) {
                        Text(t("Détails")).font(Theme.police(13))
                        Image(systemName: details ? "chevron.down" : "chevron.right").font(.system(size: 11))
                    }
                    .foregroundStyle(Theme.textePale)
                }
                .buttonStyle(.plain)
            }
            .padding(.vertical, 4)
            if details {
                // Each service: its page connects it from here (QR, codes, forms, login windows).
                ForEach(depot.servicesMontres) { s in
                    if s.aUnePageCompte {
                        NavigationLink { CompteServiceView(service: s) } label: { LigneService(s: s) }
                    } else {
                        LigneService(s: s)
                    }
                }
            }
        } footer: {
            if details { Text(t("Les services se connectent et se déconnectent sur le serveur.")) }
        }

        let liste = depot.servicesMontres
        if !liste.isEmpty {
            Section {
                ForEach(Array(liste.enumerated()), id: \.element) { i, s in
                    let montre = !depot.servicesCaches.contains(s.cle)
                    HStack(spacing: 12) {
                        Image(s.logoTuile).resizable().frame(width: 30, height: 30).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 8))
                            .saturation(montre ? 1 : 0).opacity(montre ? 1 : 0.6)
                        HStack(spacing: 6) {
                            Text(s.titreTuile).font(Theme.police(17, .semibold)).foregroundStyle(montre ? Theme.texteFort : Theme.textePale)
                            if s == .claude { DetailIa() }
                        }
                        Spacer()
                        Button { deplacer(liste, i, -1) } label: { Image(systemName: "chevron.up") }
                            .buttonStyle(.borderless).disabled(i == 0 || !depot.marquesRecues)
                            .accessibilityLabel(t("Monter"))
                        Button { deplacer(liste, i, 1) } label: { Image(systemName: "chevron.down") }
                            .buttonStyle(.borderless).disabled(i == liste.count - 1 || !depot.marquesRecues)
                            .accessibilityLabel(t("Descendre"))
                        Button {
                            if montre { depot.servicesCaches.insert(s.cle) } else { depot.servicesCaches.remove(s.cle) }
                        } label: {
                            Image(systemName: montre ? "checkmark.square.fill" : "square")
                                .font(.system(size: 22)).foregroundStyle(montre ? Theme.accent : Theme.textePale)
                        }
                        .buttonStyle(.borderless)
                        .accessibilityLabel(s.titre)
                    }
                }
            } header: {
                Text(t("Dans la boîte de réception"))
            } footer: {
                Text(t("Les services décochés sont cachés de la boîte de réception, des Head et des favoris. Rien n'est oublié : recochez-les pour les retrouver."))
            }
        }

        let r = Regroupement.partage
        Section {
            ForEach(GroupeAuto.allCases) { g in
                Toggle(isOn: Binding(get: { r.actif(g) }, set: { r.choisir(g, $0) })) {
                    HStack(spacing: 12) {
                        AvatarGroupe(groupe: g, taille: 28)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(t(g.nomLong)).font(Theme.police(17, .semibold))
                            if let p = g.precision {
                                Text("(\(t(p)))").font(Theme.police(12)).foregroundStyle(Theme.textePale)
                            }
                        }
                    }
                }
            }
        } header: {
            Text(t("Regrouper automatiquement"))
        } footer: {
            Text(t("Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés."))
        }

        // Stories come from Messenger (Facebook) and Instagram: only when one of them is served.
        if depot.services.contains(Service.messenger.cle) || depot.services.contains(Service.instagram.cle) { Section {
            Toggle(isOn: Binding(get: { depot.marques.stories }, set: { depot.choisirStories($0) })) {
                LibelleReglage(titreStories,
                               t("Un cercle autour de l'avatar d'un contact qui a une story ; le toucher l'ouvre dans l'app ou le navigateur."))
            }
            .disabled(!depot.marquesRecues)
            // What a service is missing (`indispo`), under the box.
            if depot.marques.stories {
                ForEach(depot.storiesIndispo.sorted { $0.key.titre < $1.key.titre }, id: \.key) { s, raison in
                    Text("\(s.titre)\(t(" : "))\(t(raison))").font(Theme.police(13)).foregroundStyle(Theme.averti)
                }
            }
        } }
    }

    /// The stories setting names only the served services among Messenger (Facebook) and Instagram.
    private var titreStories: String {
        switch (depot.services.contains(Service.messenger.cle), depot.services.contains(Service.instagram.cle)) {
        case (true, false): return t("Afficher les stories Facebook")
        case (false, true): return t("Afficher les stories Instagram")
        default: return t("Afficher les stories Facebook et Instagram")
        }
    }

    private func deplacer(_ l: [Service], _ i: Int, _ sens: Int) {
        let j = i + sens
        guard l.indices.contains(i), l.indices.contains(j) else { return }
        var n = l
        n.swapAt(i, j)
        let autres = depot.ordreServices.compactMap(Service.init(rawValue:)).filter { !n.contains($0) }
        depot.choisirOrdreServices(n + autres)
    }

    /// The server's services in one line if all is well, otherwise one per service in trouble (Android's resumeServices).
    private var resumeServices: [(String, Color, Bool?)] {
        if depot.etatLien != .branche && depot.etatLien != .connexion {
            return [(t("Serveur Jasette injoignable"), Theme.danger, false)]
        }
        var soucis: [(String, Color, Bool?)] = []
        var enCours = depot.etatLien == .connexion
        for s in depot.servicesMontres where !depot.servicesCaches.contains(s.cle) {
            if s == .snapchat, let b = depot.blocageSnap {
                soucis.append(("Snapchat : \(b.ligne)", Theme.danger, false))
                continue
            }
            // Only the services seen connected (their conversations are known): a never-paired one is no trouble.
            guard !(depot.convs[s] ?? []).isEmpty else { continue }
            switch depot.etats[s.cle] {
            case "ready", "pairing": break
            case "unpaired", "phone_offline":
                soucis.append((t("Votre %s ne semble pas connecté.").replacingOccurrences(of: "%s", with: s.titre), Theme.danger, false))
            case nil: enCours = true
            default:
                soucis.append((t("%s se reconnecte…").replacingOccurrences(of: "%s", with: s.titre), Theme.averti, false))
            }
        }
        if !soucis.isEmpty { return soucis }
        if enCours { return [(t("Vérification de vos services…"), Theme.textePale, nil)] }
        return [(t("Tous vos services sont en ligne."), Theme.succes, true)]
    }
}

private struct DetailIa: View {
    @Environment(Depot.self) private var depot
    @State private var sessions: [String]?

    var body: some View {
        let nombre = Set((sessions ?? []).filter { !$0.isEmpty }).count
        HStack(spacing: 0) {
            if nombre > 0 && depot.brancheServeur {
                Text(String(nombre))
                    .font(Theme.police(11, .semibold)).foregroundStyle(.white)
                    .padding(.horizontal, 5).frame(minWidth: 17, minHeight: 17)
                    .background(Theme.accent, in: Capsule())
            }
        }
        .task(id: depot.brancheServeur) {
            sessions = nil
            while depot.brancheServeur && !Task.isCancelled {
                let resultat = await depot.assistantsMcp()
                if Task.isCancelled { return }
                sessions = resultat
                try? await Task.sleep(nanoseconds: 15_000_000_000)
            }
        }
    }
}

/// A service row: logo, name, account, server, state (and Matrix's missing key).
private struct LigneService: View {
    @Environment(Depot.self) private var depot
    let s: Service

    var body: some View {
        HStack(spacing: 10) {
            Image(s.logoTuile).resizable().frame(width: 26, height: 26)
                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 7))
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 6) {
                    Text(s.titreTuile)
                    if s.experimental { BadgeExperimental() }
                    if s == .claude { DetailIa() }
                }
                if s == .snapchat {
                    // Server-only: its login (warning, then web.snapchat.com) is in its page.
                    if let b = depot.blocageSnap {
                        Text(b.ligne).font(Theme.police(12)).foregroundStyle(Theme.danger)
                    }
                }
                if s != .claude, let c = depot.compteAffiche(s.cle) {
                    Text(c).font(Theme.police(12)).foregroundStyle(Theme.textePale)
                }
                if case .supp(let id) = depot.source(s), let m = depot.supps.first(where: { $0.id == id }) {
                    Text("\(t("via")) \(m.nom)").font(Theme.police(12)).foregroundStyle(Theme.textePale)
                }
                if s == .matrix && depot.cleManquante {
                    Text(t("Saisir la clé de récupération")).font(Theme.police(12)).foregroundStyle(Theme.averti)
                }
            }
            Spacer()
            Text(texteEtatService(depot.etats[s.cle])).font(Theme.police(13)).foregroundStyle(Theme.textePale)
        }
    }
}

// MARK: - Notifications

/// Réglages > Notifications: Jasette's own (Notifs.swift), and iOS's page for Jasette.
private struct PageNotifications: View {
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
                Text(t("iOS les refuse : autorise-les dans Réglages > Jasette > Notifications.")).font(Theme.police(13)).foregroundStyle(Theme.danger)
            }
            // Push (Push.swift): the server's notifications while Jasette is closed.
            if actives, let e = Push.partage.texteEtat {
                Text(e).font(Theme.police(13)).foregroundStyle(Push.partage.etatBon ? Theme.accent : Theme.textePale)
            }
        } footer: {
            Text(t("Quand Jasette est ouvert ou vient d'être quitté (environ 25 secondes), l'app annonce elle-même les messages ; ensuite, ton serveur Jasette envoie des notifications push par Apple, si cette copie de l'app y a droit et que le serveur a une clé APNs. Les conversations en sourdine, privées ou marquées comme spam ne notifient pas."))
        }
        Section {
            Button {
                if let u = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(u) }
            } label: {
                HStack(spacing: 14) {
                    Image(systemName: "bell.fill").font(.system(size: 20)).foregroundStyle(Theme.accent)
                    LibelleReglage(t("Notifications d'iOS"), t("Sons, bannières, pastilles et notifications sur l'écran verrouillé se règlent dans iOS."))
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right").font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }
}

// MARK: - Sons

/// Réglages > Sons: one radio button per set (choosing it plays it), then this device's volume.
private struct PageSons: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let choix = depot.marques.sonsConversation
        Section {
            ForEach(Sons.JEUX, id: \.0) { valeur, nom in
                Button {
                    depot.choisirSons(valeur)
                    Sons.partage.apercu(valeur)
                } label: {
                    HStack(spacing: 14) {
                        BoutonRadio(actif: choix == valeur)
                        Text(t(nom)).foregroundStyle(Theme.texteFort)
                        Spacer()
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!depot.marquesRecues)
            }
        } header: {
            Text(t("Dans la conversation ouverte : à l'envoi, à la réception et quand on vous écrit."))
                .textCase(nil)
        }
        Section {
            CurseurVolume()
        } header: {
            Text(t("Volume sur cet appareil. Chaque cran relâché fait entendre le son reçu."))
                .textCase(nil)
        }
    }
}

/// A radio button (square in EGA).
struct BoutonRadio: View {
    let actif: Bool

    var body: some View {
        let forme = RoundedRectangle(cornerRadius: Theme.ega ? 0 : 10)
        forme.stroke(actif ? Theme.accent : Theme.textePale, lineWidth: 2)
            .frame(width: 20, height: 20)
            .overlay { if actif { RoundedRectangle(cornerRadius: Theme.ega ? 0 : 5).fill(Theme.accent).frame(width: 10, height: 10) } }
    }
}

/**
 * The volume: a track snapping to `Sons.CRANS_VOLUME`, its notches below
 * (longer at the hundreds), a speaker and the value; the released step plays
 * the received sound (Android's CurseurVolume).
 */
private struct CurseurVolume: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let sons = Sons.partage
        let crans = Sons.CRANS_VOLUME
        let n = crans.count
        let volume = sons.volume
        let choisi = Sons.cran(volume)
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: volume == 0 ? "speaker.slash.fill" : volume <= 75 ? "speaker.wave.1.fill" : "speaker.wave.2.fill")
                .font(.system(size: 17)).foregroundStyle(volume > 0 ? Theme.texteFort : Theme.textePale)
                .frame(width: 24).padding(.top, 6)
            VStack(spacing: 2) {
                GeometryReader { g in
                    let pas = g.size.width / CGFloat(n)
                    let cx = { (i: Int) in pas * (CGFloat(i) + 0.5) }
                    ZStack(alignment: .topLeading) {
                        Capsule().fill(Theme.traitFin).frame(width: cx(n - 1) - cx(0), height: 4).offset(x: cx(0), y: 12)
                        Capsule().fill(Theme.accent).frame(width: cx(choisi) - cx(0), height: 4).offset(x: cx(0), y: 12)
                        ForEach(0..<n, id: \.self) { i in
                            Capsule().fill(i <= choisi ? Theme.accent : Theme.textePale)
                                .frame(width: 2, height: crans[i] % 100 == 0 ? 8 : 4)
                                .offset(x: cx(i) - 1, y: 26)
                        }
                        Circle().fill(Theme.accent).frame(width: 16, height: 16)
                            .overlay(Circle().stroke(Color.white, lineWidth: 2))
                            .shadow(color: .black.opacity(0.18), radius: 1, y: 1)
                            .offset(x: cx(choisi) - 8, y: 6)
                    }
                    .contentShape(Rectangle())
                    .gesture(DragGesture(minimumDistance: 0)
                        .onChanged { v in
                            let i = min(max(Int(v.location.x / pas), 0), n - 1)
                            sons.choisirVolume(crans[i])
                        }
                        .onEnded { _ in sons.jouer(depot.marques.sonsConversation, .recu) })
                }
                .frame(height: 36)
                HStack(spacing: 0) {
                    ForEach(crans, id: \.self) { v in
                        Text(v % 100 == 0 ? "\(v)" : "").font(.system(size: 10)).foregroundStyle(Theme.textePale)
                            .frame(maxWidth: .infinity)
                    }
                }
            }
            Text(volume > 0 ? "\(volume) %" : t("Muet"))
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(volume > 0 ? Theme.accent : Theme.textePale)
                .frame(width: 56, alignment: .trailing).padding(.top, 4)
        }
        .padding(.vertical, 4)
    }
}

// MARK: - Quoi de neuf

/// Réglages > Quoi de neuf: contacts' notes, the Spotify sharing (Android only), « Publier sur ».
private struct PageQuoiDeNeuf: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        Section {
            Toggle(isOn: Binding(get: { depot.marques.notesContacts }, set: { depot.choisirNotesContacts($0) })) {
                LibelleReglage(t("Afficher les notes de mes contacts"),
                               depot.services.contains(Service.instagram.cle) ? t("Les notes Instagram, en petite bulle au-dessus des avatars du Head.")
                                   : t("Les notes de tes contacts, en petite bulle au-dessus des avatars du Head."))
            }
            .disabled(!depot.marquesRecues)
        }
        // iOS lets no app read what is playing: the music sharing is chosen on another device;
        // here only its state, when it is on somewhere.
        let ailleurs = depot.marques.notesMusique
        if !ailleurs.isEmpty {
            Section {
                LibelleReglage(t("Partager ce que j'écoute"), "\(t("Activé sur")) \(ailleurs).")
            }
        }
        let compatibles = depot.servicesNotesCompatibles
        let sel = depot.marques.notesServices
        let tout = sel == ["tout"]
        Section {
            Toggle(isOn: Binding(get: { tout }, set: { if $0 { depot.choisirNotesServices(["tout"]) } })) {
                LibelleReglage(t("Tout"), t("Tous les services compatibles connectés, et ceux à venir"))
            }
            ForEach(compatibles) { s in
                Toggle(isOn: Binding(get: { tout || sel.contains(s.cle) },
                                     set: { _ in depot.choisirNotesServices(Notes.basculer(sel, s.cle, compatibles.map(\.cle))) })) {
                    HStack(spacing: 10) {
                        Image(s.logo).resizable().frame(width: 24, height: 24).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6))
                        Text(s.titre)
                    }
                }
            }
            if compatibles.isEmpty {
                Text(t("Aucun service compatible connecté."))
                    .font(Theme.police(13)).foregroundStyle(Theme.textePale)
            }
        } header: {
            Text(t("Publier sur :"))
        }
        .disabled(!depot.marquesRecues)
    }
}

// MARK: - Apparence

/// Réglages > Apparence, in Android's order: theme, glass tint, Head grid, text size, times, tab badges,
/// link previews, contacts' photos, two panes, the app icon.
private struct PageApparence: View {
    var body: some View {
        let ap = Apparence.partagee
        Section { ChoixTheme() }
        ChoixTeinte()
        ChoixGrilleHead()
        ChoixTailleMessages()
        Section {
            Toggle(isOn: Binding(get: { ap.heureChaqueMessage }, set: { ap.choisirHeureChaqueMessage($0) })) {
                LibelleReglage(t("Afficher l'heure de chaque message"), t("Chaque bulle montre son heure, et sa date si ce n'est pas aujourd'hui."))
            }
        }
        Section {
            Toggle(isOn: Binding(get: { ap.pastilleCanaux }, set: { ap.choisirPastilleCanaux($0) })) {
                LibelleReglage(t("Pastille sur l'onglet Canaux"), t("Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux."))
            }
            Toggle(isOn: Binding(get: { ap.pastilleArchives }, set: { ap.choisirPastilleArchives($0) })) {
                LibelleReglage(t("Pastille sur l'onglet Archives"), t("Le nombre de conversations archivées non lues sur l'onglet Archives."))
            }
        }
        Section {
            Toggle(isOn: Binding(get: { ap.apercus }, set: { ap.choisirApercus($0) })) {
                LibelleReglage(t("Aperçus des liens"), t("Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés."))
            }
        }
        ChoixContacts()
        ChoixVolets()
        ChoixIcone()
    }
}

/// A setting's title and its detail under it.
struct LibelleReglage: View {
    let titre: String
    let detail: String

    init(_ titre: String, _ detail: String) {
        self.titre = titre
        self.detail = detail
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(titre).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
            Text(detail).font(Theme.police(13)).foregroundStyle(Theme.textePale)
        }
    }
}

/// The themes, each with its thumbnail, name and detail, a check mark on the chosen one.
private struct ChoixTheme: View {
    var body: some View {
        let ap = Apparence.partagee
        let te = ap.teinte
        ForEach(ThemeApp.allCases) { th in
            Button { ap.choisirTheme(th) } label: {
                HStack(spacing: 14) {
                    vignette(th, te)
                        .frame(width: 54, height: 54)
                        .clipShape(RoundedRectangle(cornerRadius: th == .ega || th == .sirene ? 0 : 14))
                        .overlay(RoundedRectangle(cornerRadius: th == .ega || th == .sirene ? 0 : 14).stroke(Color.gray.opacity(0.5), lineWidth: 1))
                    LibelleReglage(nom(th), detail(th))
                    Spacer(minLength: 0)
                    if ap.theme == th { Image(systemName: "checkmark").foregroundStyle(Theme.accent).font(Theme.police(17, .semibold)) }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }

    private func nom(_ th: ThemeApp) -> String {
        switch th {
        case .sombre: return t("Sombre")
        case .expressiveDark: return Langue.partagee.anglais ? "Expressive Black" : "Expressif noir"
        case .expressive: return "Material 3 Expressive"
        case .verre: return t("Verre")
        case .ega: return t("EGA")
        case .live: return "Live"
        case .sirene: return "Sirène"
        }
    }

    private func detail(_ th: ThemeApp) -> String {
        switch th {
        case .sombre: return t("Aplats gris et fil noir, bulles plates.")
        case .expressiveDark: return Langue.partagee.anglais ? "Black background, lavender accents and rounded shapes." : "Fond noir, accents lavande et formes arrondies."
        case .expressive: return t("Violet éclatant, sélection menthe et formes arrondies.")
        case .verre: return t("Verre clair sur halos pastel.")
        case .ega: return t("Seize couleurs et police IBM, comme un PC de 1984.")
        case .live: return t("Bleu ciel brillant, photos au cadre vert, style messagerie rétro.")
        case .sirene: return t("Gris rétro, reliefs biseautés, barre de titre verte, coins carrés.")
        }
    }

    @ViewBuilder private func vignette(_ th: ThemeApp, _ te: Teinte) -> some View {
        switch th {
        case .sombre:
            HStack(spacing: 0) { Color(hex: 0x252527); Color(hex: 0x000000) }
        case .expressive:
            ZStack(alignment: .topLeading) {
                Color(hex: 0xf1eafa)
                Capsule().fill(Color(hex: 0x6638cb)).frame(width: 38, height: 14).offset(x: 8, y: 8)
                Circle().fill(Color(hex: 0xffb599)).frame(width: 19, height: 19).offset(x: 8, y: 27)
                RoundedRectangle(cornerRadius: 5).fill(Color(hex: 0xafeedd)).frame(width: 15, height: 19).offset(x: 31, y: 27)
            }
        case .expressiveDark:
            ZStack(alignment: .topLeading) {
                Color(hex: 0x000000)
                Capsule().fill(Color(hex: 0x7041cc)).frame(width: 38, height: 14).offset(x: 8, y: 8)
                Circle().fill(Color(hex: 0xffb599)).frame(width: 19, height: 19).offset(x: 8, y: 27)
                RoundedRectangle(cornerRadius: 5).fill(Color(hex: 0x12483f)).frame(width: 15, height: 19).offset(x: 31, y: 27)
            }
        case .verre:
            LinearGradient(colors: [Color(hex: te.accent).opacity(0.5), Color(hex: te.halo).opacity(0.6)],
                           startPoint: .topLeading, endPoint: .bottomTrailing)
                .background(Color.white)
        case .ega:
            // A small DOS window: blue bar, lines of text.
            ZStack(alignment: .topLeading) {
                Color.black
                VStack(alignment: .leading, spacing: 4) {
                    Rectangle().fill(Color(hex: 0x0000aa)).frame(height: 9)
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach([(28, 0xffff55), (38, 0xaaaaaa), (22, 0x55ffff), (32, 0xff55ff)] as [(CGFloat, UInt32)], id: \.0) { l, c in
                            Rectangle().fill(Color(hex: c)).frame(width: l, height: 3)
                        }
                    }
                    .padding(.leading, 5)
                }
            }
        case .live:
            ZStack(alignment: .topLeading) {
                LinearGradient(colors: [Color(hex: 0x5f9fe8), Color(hex: 0x9cc7f4), Color(hex: 0xd7e9fb)], startPoint: .top, endPoint: .bottom)
                VStack(alignment: .leading, spacing: 5) {
                    LinearGradient(colors: [Color(hex: 0x7db6f2), Color(hex: 0x2a6fcf)], startPoint: .top, endPoint: .bottom).frame(height: 13)
                    HStack(spacing: 4) {
                        RoundedRectangle(cornerRadius: Theme.carre ? 0 : 3).fill(Color(hex: 0xf08a5d)).frame(width: 12, height: 12)
                            .padding(2).background(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 3).fill(Color(hex: 0x4bb52a)))
                        VStack(alignment: .leading, spacing: 3) {
                            Rectangle().fill(Color(hex: 0x12335e)).frame(width: 18, height: 3)
                            Rectangle().fill(Color(hex: 0x4d6c92)).frame(width: 13, height: 3)
                        }
                    }
                    .padding(.leading, 5)
                }
            }
        case .sirene:
            VStack(spacing: 0) {
                LinearGradient(colors: [Color(hex: 0x0d5c1f), Color(hex: 0x3aa64a)], startPoint: .leading, endPoint: .trailing).frame(height: 10)
                VStack(alignment: .leading, spacing: 3) {
                    ForEach([(20, 0xc01818), (30, 0x404040), (16, 0x1838c0), (26, 0x404040)] as [(CGFloat, UInt32)], id: \.0) { l, c in
                        Rectangle().fill(Color(hex: c)).frame(width: l, height: 3)
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .padding(4)
                .background(Color.white)
                .padding(3)
            }
            .background(Color(hex: 0xd4d0c8))
        }
    }
}

/// The glass tints: a round chip each (only in the Verre theme).
private struct ChoixTeinte: View {
    var body: some View {
        let ap = Apparence.partagee
        let actif = ap.theme == .verre
        Section {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 40), spacing: 10)], spacing: 10) {
                ForEach(TEINTES) { te in
                    let elle = actif && te.id == ap.teinte.id
                    Button { ap.choisirTeinte(te) } label: {
                        Circle()
                            .fill(LinearGradient(colors: [hsl(te.angle, 0.75, 0.86), Color(hex: te.accent)], startPoint: .topLeading, endPoint: .bottomTrailing))
                            .frame(width: 28, height: 28)
                            .overlay(Circle().stroke(Color.gray.opacity(0.4), lineWidth: 1))
                            .padding(4)
                            .overlay(Circle().stroke(elle ? Color(hex: te.accent) : .clear, lineWidth: 2))
                    }
                    .buttonStyle(.plain)
                    .disabled(!actif)
                    .accessibilityLabel(t(te.nom))
                }
            }
            .opacity(actif ? 1 : 0.35)
            .padding(.vertical, 4)
            if !actif {
                Text(t("Choisissez le thème Verre pour changer de teinte.")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            }
        } header: {
            Text(actif ? "\(t("Teinte du verre")) · \(t(ap.teinte.nom))" : t("Teinte du verre"))
        }
    }
}

/// The Head grid: 3, 4, 5 or 6 wide, each with its small diagram.
private struct ChoixGrilleHead: View {
    var body: some View {
        let ap = Apparence.partagee
        Section {
            HStack(spacing: 6) {
                ForEach(Apparence.GRILLES, id: \.self) { g in
                    let actif = g == ap.headGrille
                    Button { ap.choisirHeadGrille(g) } label: {
                        VStack(spacing: 6) {
                            schema(g, actif ? Theme.accent : Theme.textePale)
                            Text(t("%d de large").replacingOccurrences(of: "%d", with: "\(g)"))
                                .font(.system(size: 11, weight: actif ? .semibold : .regular))
                                .foregroundStyle(actif ? Theme.texteFort : Theme.texte)
                                .lineLimit(1).minimumScaleFactor(0.8)
                        }
                        .frame(maxWidth: .infinity).padding(.vertical, 8)
                        .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12).stroke(actif ? Theme.accent : Theme.traitFin, lineWidth: actif ? 2 : 1))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.vertical, 4)
        } header: {
            Text(t("Grille du Head"))
        } footer: {
            Text(t("Le nombre d'avatars par rangée ; il y a autant de rangées qu'il faut pour tout le Head."))
        }
    }

    /// One circle per cell, on two rows.
    private func schema(_ n: Int, _ c: Color) -> some View {
        let cote = min(50 / CGFloat(n), 15)
        return VStack(spacing: 0) {
            ForEach(0..<2, id: \.self) { _ in
                HStack(spacing: 0) {
                    ForEach(0..<n, id: \.self) { _ in
                        Circle().fill(c).frame(width: cote * 0.72, height: cote * 0.72).frame(width: cote, height: cote)
                    }
                }
            }
        }
        .frame(width: 50, height: 30)
    }
}

/// The message text size: a stepped slider, a live preview, and « Liste des conversations plus grosse ».
private struct ChoixTailleMessages: View {
    var body: some View {
        let ap = Apparence.partagee
        let crans = Apparence.CRANS_TAILLE
        let indice = crans.indices.min { abs(crans[$0] - ap.tailleMessages) < abs(crans[$1] - ap.tailleMessages) } ?? 2
        let taille = 17 * ap.tailleMessages
        Section {
            HStack {
                Text("A").font(.system(size: 12)).foregroundStyle(Theme.textePale)
                Slider(value: Binding(get: { Double(indice) }, set: { ap.choisirTailleMessages(crans[Int($0.rounded())]) }),
                       in: 0...Double(crans.count - 1), step: 1)
                Text("A").font(.system(size: 20)).foregroundStyle(Theme.textePale)
            }
            VStack(spacing: 8) {
                Text(t("On se voit au chalet vendredi ?")).font(.system(size: taille)).foregroundStyle(Theme.texteFort)
                    .padding(.horizontal, 13).padding(.vertical, 8)
                    .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18))
                    .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).stroke(Theme.bordBulle, lineWidth: 1))
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(t("Oui ! J'apporte les guimauves.")).font(.system(size: taille)).foregroundStyle(Theme.surAccent)
                    .padding(.horizontal, 13).padding(.vertical, 8)
                    .background(Theme.degrade, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18))
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
            .padding(12)
            .background(Theme.fil, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
            .listRowInsets(EdgeInsets(top: 6, leading: 12, bottom: 6, trailing: 12))
            Text(t("Texte des messages : %d %%").replacingOccurrences(of: "%d %%", with: "\(Int((ap.tailleMessages * 100).rounded())) %"))
                .font(Theme.police(13)).foregroundStyle(Theme.textePale)
            Toggle(isOn: Binding(get: { ap.listeGrosse }, set: { ap.choisirListeGrosse($0) })) {
                LibelleReglage(t("Liste des conversations plus grosse"), t("Noms, aperçus et Head plus gros"))
            }
        } header: {
            Text(t("Grosseur du texte des messages"))
        }
    }
}

/// « Utiliser les photos de mes contacts » and « Aussi pour Messenger et Instagram (par le nom) ».
private struct ChoixContacts: View {
    @Environment(Depot.self) private var depot

    var body: some View {
        let ct = ContactsTel.partage
        Section {
            Toggle(isOn: Binding(get: { ct.photosActives }, set: { oui in
                if !oui { ct.choisirPhotos(false) } else if ct.permis { ct.choisirPhotos(true) } else {
                    Task { if await ct.demander() { ct.choisirPhotos(true) } }
                }
            })) {
                LibelleReglage(t("Utiliser les photos de mes contacts"),
                               servi(.google) ? t("La photo d'un contact du téléphone remplace celle de Google Messages, par le numéro.")
                                   : t("La photo d'un contact du téléphone remplace celle de la conversation, par le numéro."))
            }
            .disabled(ct.refusee)
            Toggle(isOn: Binding(get: { ct.metaActives }, set: { ct.choisirMeta($0) })) {
                LibelleReglage(titreMeta, t("Seulement quand un seul contact porte exactement le nom de la conversation."))
            }
            .disabled(!ct.photosActives)
            .opacity(ct.photosActives ? 1 : 0.45)
            if ct.refusee || ct.aDemander { LigneAccesContacts() }
        }
    }

    private func servi(_ s: Service) -> Bool { depot.services.contains(s.cle) }

    /// By name: names Messenger and Instagram only when they are served.
    private var titreMeta: String {
        switch (servi(.messenger), servi(.instagram)) {
        case (true, true): return t("Aussi pour Messenger et Instagram (par le nom)")
        case (true, false): return t("Aussi pour Messenger (par le nom)")
        case (false, true): return t("Aussi pour Instagram (par le nom)")
        default: return t("Aussi par le nom, sans numéro")
        }
    }
}

/// Two panes (list + conversation) on a large screen (iPad): Automatique or Désactivé.
private struct ChoixVolets: View {
    var body: some View {
        let ap = Apparence.partagee
        Section {
            ForEach([true, false], id: \.self) { oui in
                Button { ap.choisirDeuxVolets(oui) } label: {
                    HStack(spacing: 14) {
                        Image(systemName: oui ? "rectangle.split.2x1" : "rectangle")
                            .font(.system(size: 20)).foregroundStyle(ap.deuxVolets == oui ? Theme.accent : Theme.textePale)
                            .frame(width: 26)
                        LibelleReglage(oui ? t("Automatique") : t("Désactivé"),
                                       oui ? t("La liste et la conversation côte à côte quand l'écran est large (iPad).")
                                           : t("La liste, puis la conversation en plein écran, comme sur un téléphone."))
                        Spacer(minLength: 0)
                        if ap.deuxVolets == oui { Image(systemName: "checkmark").foregroundStyle(Theme.accent).font(Theme.police(17, .semibold)) }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        } header: {
            Text(t("Affichage en deux volets sur grand écran"))
        }
    }
}

/// « Icône de l'app »: Sombre or Blanche (iOS confirms the change itself).
private struct ChoixIcone: View {
    @State private var blanche = Apparence.partagee.iconeBlanche

    var body: some View {
        Section {
            HStack(spacing: 16) {
                ForEach([false, true], id: \.self) { b in
                    let choisie = blanche == b
                    Button {
                        Apparence.partagee.choisirIcone(blanche: b)
                        blanche = b
                    } label: {
                        VStack(spacing: 6) {
                            Image(b ? "ApercuIconeBlanche" : "ApercuIconeSombre").resizable()
                                .frame(width: 64, height: 64)
                                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
                                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14).stroke(Color.gray.opacity(0.3), lineWidth: 1))
                            Text(b ? t("Blanche") : t("Sombre")).font(Theme.police(13)).foregroundStyle(choisie ? Theme.texteFort : Theme.texte)
                        }
                        .padding(12)
                        .background(choisie ? Theme.accent.opacity(0.18) : .clear, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
                    }
                    .buttonStyle(.plain)
                }
                Spacer(minLength: 0)
            }
        } header: {
            Text(t("Icône de l'app"))
        } footer: {
            Text(t("iOS confirme le changement d'icône par un message."))
        }
    }
}

// MARK: - Conversations

/// Réglages > Conversations: archives, older ones, presence; then « Gestes » and the AI points' swipes.
private struct PageConversations: View {
    var body: some View {
        SectionClassement()
        ReglagesGestesSections()
        SectionPointsIA()
    }
}

// MARK: - Serveur Jasette

/// Réglages > Serveur Jasette: this device's server, the other servers, « Ne plus l'utiliser ».
private struct PageServeur: View {
    @Environment(Depot.self) private var depot
    @Environment(\.dismiss) private var fermer
    @State private var confirmer = false
    @State private var ajouter = false
    @State private var aRetirer: MetaServeur?

    var body: some View {
        Section(t("Votre serveur")) {
            ligne(t("Adresse"), depot.config?.adresse ?? "")
            ligne(t("Cet appareil"), depot.config?.nom ?? "")
            HStack {
                Text(t("État"))
                Spacer()
                Circle().fill(depot.etatLien == .branche ? Theme.succes : Theme.averti).frame(width: 8, height: 8)
                Text(texteEtat(depot.etatLien, court: false)).foregroundStyle(Theme.textePale)
            }
            if let e = depot.erreurLien, depot.etatLien != .branche {
                Text(e).font(Theme.police(13)).foregroundStyle(Theme.danger)
            }
        }
        Section {
            ForEach(depot.supps) { m in carte(m) }
            Button { ajouter = true } label: { Label(t("Ajouter un serveur"), systemImage: "plus.circle") }
        } header: {
            Text(t("Autres serveurs"))
        } footer: {
            Text(t("Chaque service passe par un seul serveur. Les marques (épinglées, archives…) restent sur le serveur principal."))
        }
        Section {
            Button(t("Ne plus l'utiliser"), role: .destructive) { confirmer = true }
        }
        .confirmationDialog(t("Ne plus utiliser ce serveur ?"), isPresented: $confirmer, titleVisibility: .visible) {
            Button(t("Ne plus l'utiliser"), role: .destructive) {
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
            .preferredColorScheme(Theme.schema)
        }
        #if DEBUG
        .task {
            guard Essai.valeur("essaiSuppAdresse") != nil, depot.supps.isEmpty else { return }
            try? await Task.sleep(nanoseconds: 1_000_000_000)
            ajouter = true
        }
        #endif
    }

    /// An extra server: name, address, state, the services it offers (each with its toggle), « Retirer ».
    private func carte(_ m: MetaServeur) -> some View {
        let etat = depot.etatsSupp[m.id] ?? .aucun
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(m.nom).font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort)
                    Text(depot.configsSupp[m.id]?.adresse ?? "").font(Theme.police(12)).foregroundStyle(Theme.textePale)
                        .lineLimit(1).truncationMode(.middle)
                }
                Spacer()
                Circle().fill(etat == .branche ? Theme.succes : Theme.averti).frame(width: 8, height: 8)
                Text(texteEtat(etat, court: true)).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            }
            if let e = depot.erreursSupp[m.id], etat != .branche {
                Text(e).font(Theme.police(13)).foregroundStyle(Theme.danger)
            }
            let offerts = Service.allCases.filter { (m.offerts ?? []).contains($0.cle) }
            if m.offerts == nil {
                Text(t("En attente de la première connexion…")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            } else if offerts.isEmpty {
                Text(t("Ce serveur n'offre aucun service.")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
            } else {
                Text(t("Utiliser ce serveur pour :")).font(Theme.police(13, .semibold)).foregroundStyle(Theme.textePale)
                ForEach(offerts) { s in
                    Toggle(isOn: Binding(get: { m.routes.contains(s.cle) },
                                         set: { depot.router(s, vers: m.id, $0) })) {
                        HStack(spacing: 8) {
                            Image(s.logoTuile).resizable().frame(width: 22, height: 22)
                                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 6))
                            Text(s.titreTuile)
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

    private func texteEtat(_ e: EtatLien, court: Bool) -> String {
        switch e {
        case .branche: return court ? t("Connecté") : t("Connecté à ton serveur Jasette")
        case .connexion: return t("Connexion…")
        case .reconnexion: return t("Reconnexion…")
        case .aucun: return t("Hors ligne")
        }
    }
}

// MARK: - Langue, À propos

/// Réglages > Langue: Automatique (the phone's), Français or English.
private struct PageLangue: View {
    var body: some View {
        let l = Langue.partagee
        Section {
            ForEach([("auto", t("Automatique")), ("fr", "Français"), ("en", "English")], id: \.0) { v, titre in
                Button { l.choix = v } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(titre).foregroundStyle(Theme.texteFort)
                            if v == "auto" {
                                Text("\(t("Celle du téléphone")) (\(Langue.telephoneFrancais ? "Français" : "English"))")
                                    .font(Theme.police(13)).foregroundStyle(Theme.textePale)
                            }
                        }
                        Spacer()
                        if l.choix == v { Image(systemName: "checkmark").foregroundStyle(Theme.accent).font(Theme.police(17, .semibold)) }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// Réglages > À propos: the version (iOS updates come from the App Store or the sideloading app).
private struct PageAPropos: View {
    var body: some View {
        Section {
            HStack {
                Text(t("Version"))
                Spacer()
                Text(versionAffichee).foregroundStyle(Theme.textePale)
            }
        }
    }
}
