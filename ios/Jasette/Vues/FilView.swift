// Jasette iOS — a conversation: the message thread (images included) and
// sending text. Nothing is sent without a user action; opening the
// conversation marks it read (`read`), like the other clients.
// A reply's quote line (§5.1 bis, Citation.swift) shows above its bubble,
// like Messenger; the message menu offers « Répondre » where the service
// takes `reply_to`, « Copier », and « Enregistrer » for an image.

import PhotosUI
import SafariServices
import SwiftUI
import UIKit
import UniformTypeIdentifiers

private struct NavigateurAssistant: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> SFSafariViewController {
        SFSafariViewController(url: url)
    }
    func updateUIViewController(_ controller: SFSafariViewController, context: Context) {}
}

struct FilView: View {
    @State private var navigateur = false
    private var assistant: NouveauView.Assistant? {
        NouveauView.Assistant.allCases.first { $0.fil == convId }
    }
    private var libelleDot: String {
        let dernier = messages.last { !$0.fromMe }
        if dernier?.kind == "dots_request" || dernier?.text.hasSuffix("[À consulter dans ChatGPT]") == true {
            return t("Ouvrir dans ChatGPT")
        }
        return t("Ouvrir ChatGPT Dots")
    }
    @Environment(Depot.self) private var depot
    let convId: String
    @State private var texte = ""
    @FocusState private var focus: Bool
    /// « Modifier »: the message being edited and its new text.
    @State private var aModifier: Msg?
    @State private var texteModif = ""
    /// « Retirer »: the message to remove (after confirmation).
    @State private var aRetirer: Msg?
    /// « Répondre »: the message replied to (the bar above the input).
    @State private var reponse: Msg?
    /// « Image enregistrée dans Photos » for a moment.
    @State private var annonce: String?
    /// The person's card or the group card (tapping the header).
    @State private var fiche = false
    /// The header's ⋮ menu: « Marquer comme spam » and « Mettre en sourdine… » ask first.
    @State private var spam: Conv?
    @State private var sourdine: DemandeSourdine?
    /// « Transférer »: the message whose destination is being chosen.
    @State private var aTransferer: Msg?
    /// The files chosen for sending (Envoi.swift), shown above the input.
    @State private var pieces: [PieceAEnvoyer] = []
    @State private var choixPhotos: [PhotosPickerItem] = []
    @State private var galeriePhotos = false
    @State private var fichiers = false
    @State private var camera = false
    @State private var lecture = false
    /// « Mood »: its sheet; the thread's colors come from the conversation's mood.
    @State private var demandeMood: DemandeMood?
    /// « Rechercher » in the loaded messages: the query, the current result, more history awaited.
    @State private var recherche = false
    @State private var requete = ""
    @State private var cible: String?
    @State private var premierCherche: String?
    @State private var pagesRestantes = 0
    @State private var courant: String?
    @State private var attendPlus = false
    @FocusState private var focusRecherche: Bool
    /// « Médias »: the gallery of the loaded messages' attachments.
    @State private var cleanSheet = false
    @State private var galerie = false
    /// A long press on a message (AppuiLong.swift), and the « + » emoji grid it may open.
    @State private var appui: AppuiMsg?
    @State private var grilleMsg: Msg?
    /// `-essaiFil appui`: the message whose long press opens by itself.
    @State private var essaiAppui: String?
    /// A voice message being recorded (Vocal.swift): since when, nil = not recording.
    @State private var debutVocal: Date?
    @State private var secondesVocal = 0
    @Environment(\.dismiss) private var quitter

    private var conv: Conv? { depot.conv(convId) }
    /// The header's conversation: the loaded one, otherwise a marked one's card (CacheMarques.swift).
    private var entete: Conv? { conv ?? (depot.absence(convId) != nil ? depot.convMarquee(convId) : nil) }
    private var messages: [Msg] { depot.messages[convId] ?? [] }

    /// Under the name: the activity, the service, the topic, the account (if several), the absence.
    private func sousTitre(_ c: Conv, _ activite: String?) -> String {
        var l: [String] = []
        if let activite { l.append(activite) }
        l.append(depot.titreFil(c))
        if !c.topic.isEmpty { l.append(c.topic) }
        if c.service != .claude, !c.account.isEmpty { l.append(c.account) }
        if let a = depot.absence(convId)?.indication { l.append(a) }
        return l.joined(separator: " · ")
    }

    var body: some View {
        avecFenetres
        .onAppear {
            depot.ouvrir(convId)
            // « Rechercher » / « Médias » chosen in a list's menu.
            if let a = depot.actionFil, a.id == convId {
                depot.actionFil = nil
                faire(a.action)
            }
            // « Répondre » swipe (Gestes.swift): the cursor in the input, the keyboard up.
            if Gestes.partage.clavierPour == convId {
                Gestes.partage.clavierPour = nil
                Task {
                    try? await Task.sleep(nanoseconds: 450_000_000)
                    focus = true
                }
            }
        }
        .onDisappear {
            depot.fermer(convId)
            if depot.continuite.ouvert == convId { depot.continuite.ouvert = nil }
        }
        // The AI's analysis of this conversation (or a group's summary already made), at each new message.
        .task(id: depot.continuite.cleTache(convId)) { depot.continuite.ouverture(convId) }
        // « Répondre avec le contexte »: the draft lands in the send field.
        .onChange(of: depot.continuite.brouillon?.texte) { _, _ in prendreBrouillon() }
        .onAppear { prendreBrouillon() }
        #if DEBUG
        .task {
            // `-essaiFiche 1`: the card opens by itself (display check only).
            guard Essai.valeur("essaiFiche") != nil else { return }
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            fiche = true
        }
        .task {
            // `-essaiIA ouvrir`: the AI's list (or a group's summary already made) opens by itself once there (display only).
            guard Essai.valeur("essaiIA") != nil else { return }
            for _ in 0..<120 {
                try? await Task.sleep(nanoseconds: 500_000_000)
                let ct = depot.continuite
                if !ct.visibles(convId).isEmpty || ct.resumes[convId] != nil {
                    ct.ouvert = convId
                    return
                }
            }
        }
        .task {
            // `-essaiFil mood|medias|recherche` (with `-essaiRecherche <texte>`): the sheet or the search bar (display only).
            guard let e = Essai.valeur("essaiFil") else { return }
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            switch e {
            case "mood": demandeMood = DemandeMood(id: convId, nom: conv.map { depot.nomAffiche($0) } ?? "")
            case "medias": faire("medias")
            case "appui":
                // The long press on the last message received (display only: nothing is chosen).
                essaiAppui = (messages.last(where: { !$0.local && !$0.fromMe }) ?? messages.last(where: { !$0.local }))?.id
            case "vocal":
                // A made-up voice message (a tone, local only, never sent) and the recording bar, without the microphone.
                // `-essaiSon <path>`: another sound file instead (an Ogg/Opus one, say), read from the Mac's disk.
                var u = Envoi.dossier.appendingPathComponent("essai-vocal.wav")
                if let f = Essai.valeur("essaiSon") { u = URL(fileURLWithPath: f) } else { try? sonEssai().write(to: u) }
                let idLocal = "local:essai-vocal"
                depot.fichiersLocaux[idLocal] = u
                var m = Msg(id: "essai-vocal", conv: convId, text: "", fromMe: true, time: maintenantMs(), status: "OUTGOING_COMPLETE", tmpId: "essai-vocal")
                m.attachments = [Piece(mediaId: idLocal, mime: "audio/wav", name: "essai.wav", w: 0, h: 0)]
                depot.ajouterLocal(m)
                debutVocal = Date().addingTimeInterval(-7)
            default:
                faire("recherche")
                requete = Essai.valeur("essaiRecherche") ?? ""
            }
        }
        .task {
            // `-essaiEnvoi 1`: a made-up photo and file in the preview above the input (display only, never sent).
            guard Essai.valeur("essaiEnvoi") != nil else { return }
            let ui = UIGraphicsImageRenderer(size: CGSize(width: 300, height: 200)).image { c in
                UIColor.systemTeal.setFill()
                c.fill(CGRect(x: 0, y: 0, width: 300, height: 200))
            }
            if let p = Envoi.image(ui.pngData() ?? Data(), nom: "essai.png", mime: "image/png") { pieces.append(p) }
            pieces.append(PieceAEnvoyer(donnees: Data(), nom: "document.pdf", mime: "application/pdf", vignette: nil))
        }
        .task {
            guard let t = Essai.valeur("essaiTexte") else { return }
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            texte = t
            try? await Task.sleep(nanoseconds: 700_000_000)
            envoyer()
        }
        #endif
    }

    /// The thread, its input and header.
    private var ecran: some View {
            // The thread runs under the header and the input (Android's Scaffold with its
            // blurred bars): the safe-area insets keep the first and last messages clear of them.
            ZStack(alignment: .topTrailing) {
            ScrollViewReader { defile in
                ScrollView {
                    // Not lazy: a LazyVStack's estimated heights stopped the bottom anchor and scrollTo("fin")
                    // short of the last message (a page is 60 messages, « Messages plus anciens » adds more).
                    VStack(spacing: 4) {
                        if depot.plusAnciens[convId] == true {
                            Button(t("Messages plus anciens")) { depot.plusVieux(convId) }
                                .font(Theme.police(13))
                                .padding(.vertical, 8)
                        }
                        if depot.chargement == convId && depot.absence(convId) != .deconnecte {
                            ProgressView().padding()
                        }
                        // A marked conversation whose service is not there: nothing to ask yet (Android's FilHorsLigne).
                        if conv == nil, messages.isEmpty, let a = depot.absence(convId), a != .prete {
                            filHorsLigne(a)
                        }
                        ForEach(Array(messages.enumerated()), id: \.element.id) { i, m in
                            if i == 0 || !memeJour(messages[i - 1].time, m.time) {
                                Text(jourFil(m.time))
                                    .font(Theme.police(12, .semibold))
                                    .foregroundStyle(Theme.texteFort)
                                    .padding(.horizontal, 10).padding(.vertical, 4)
                                    .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                                    .padding(.vertical, 8)
                            }
                            // (A reply's line already names its author: « Martin a répondu à Christ ».)
                            Bulle(m: m,
                                  nom: (conv?.group ?? false) && !m.fromMe && (i == 0 || messages[i - 1].sender != m.sender)
                                      && !m.text.hasPrefix("↪ ") ? m.sender : nil,
                                  nomConv: conv.map { depot.nomAffiche($0) } ?? "",
                                  groupe: conv?.group ?? false,
                                  avant: Array(messages[..<i]),
                                  courant: recherche && m.id == courant,
                                  dernier: i + 1 >= messages.count || messages[i + 1].fromMe != m.fromMe || messages[i + 1].sender != m.sender,
                                  premier: i == 0 || messages[i - 1].fromMe != m.fromMe || messages[i - 1].sender != m.sender,
                                  declencher: essaiAppui == m.id,
                                  appuiLong: { m, cadre in
                                      focus = false
                                      withAnimation(.easeOut(duration: 0.15)) { appui = AppuiMsg(m: m, cadre: cadre) }
                                  })
                                .opacity(appui?.m.id == m.id ? 0 : 1)
                                .id(m.id)
                        }
                        // Someone is typing (§5.11): a received bubble with three bouncing dots.
                        if let e = depot.ecritDe(convId) {
                            BulleEcrit(e: e, groupe: conv?.group ?? false).id("ecrit")
                        }
                        Color.clear.frame(height: 4).id("fin")
                    }
                    .padding(.horizontal, 10)
                    .padding(.top, 6)
                }
                .defaultScrollAnchor(.bottom)
                .scrollDismissesKeyboard(.interactively)
                // Under the blurred header and input (Android's Scaffold): the scroll view keeps to the space
                // between them, so a short thread sits just above the input and a long one opens on its last
                // message, but its content still shows under them. (Ignoring the safe area and padding the
                // content by the bars' height instead left a short thread's last messages under the input.)
                .scrollClipDisabled()
                .onChange(of: messages.last?.id) { _, _ in
                    if !recherche { withAnimation { defile.scrollTo("fin", anchor: .bottom) } }
                }
                .onChange(of: depot.ecritDe(convId) != nil) { _, oui in
                    if oui && !recherche { withAnimation { defile.scrollTo("fin", anchor: .bottom) } }
                }
                .onChange(of: courant) { _, id in
                    if let id { withAnimation { defile.scrollTo(id, anchor: .center) } }
                }
                .task(id: convId) {
                    // Opening: on the last message once the thread has its final width. On an iPad the
                    // split view's detail is laid out more than once and the anchor alone left it at the top.
                    for attente: UInt64 in [100, 400] {
                        try? await Task.sleep(nanoseconds: attente * 1_000_000)
                        if !recherche { defile.scrollTo("fin", anchor: .bottom) }
                    }
                }
            }
            // The AI's list open: the thread blurred and darkened behind, out of reach; a touch closes it.
            if continuiteOuverte {
                Rectangle().fill(.ultraThinMaterial)
                    .overlay(Color.black.opacity(0.3))
                    .ignoresSafeArea(edges: .bottom)
                    .onTapGesture { withAnimation { depot.continuite.ouvert = nil } }
                    .transition(.opacity)
            }
            // « Continuité de conversation » (Continuite.swift): the ✨ button at the top right, for me only.
            BandeContinuite(id: convId) { cible in
                depot.continuite.ouvert = nil
                depot.aOuvrir = cible
            }
            // A long press on a message (AppuiLong.swift): it stays in front, the reactions above it.
            if let a = appui { calqueAppui(a) }
        }
        .coordinateSpace(name: "fil")
        .enteteFloute(depot.mood(convId)?.haut) {
            if recherche { barreRecherche }
            else { AutoCleanBanner(id: convId) { cleanSheet = true } }
            // Snapchat stopped (locked, log in again, unavailable): its text.
            if Service.de(convId) == .snapchat, let b = depot.blocageSnap {
                VStack(alignment: .leading, spacing: 2) {
                    Text(b.ligne).font(Theme.police(13))
                    Text(t("Reconnectez-vous dans Réglages → Comptes → Snapchat.")).font(Theme.police(12, .semibold))
                }
                .foregroundStyle(Color(red: 0.1, green: 0.1, blue: 0.1))
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12).padding(.vertical, 8)
                .background(Color(red: 1, green: 0.988, blue: 0), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
                .overlay(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12).stroke(Color(red: 0.1, green: 0.1, blue: 0.1), lineWidth: 1))
                .padding(.horizontal, 10).padding(.vertical, 6)
            }
        }
        .sheet(isPresented: $navigateur) {
            if let a = assistant, let url = URL(string: a.infos.url) {
                NavigateurAssistant(url: url).ignoresSafeArea()
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 0) {
                if assistant == .dot && conv?.readOnly == false {
                    Link(libelleDot, destination: URL(string: "https://chatgpt.com/dots")!).padding(6)
                }
                if conv?.readOnly == true, let a = assistant {
                    Button(a == .dot ? t("Connecte ton Dot sur Jasette pour Linux") : a.infos.0) { navigateur = true }
                        .padding(10).frame(maxWidth: .infinity)
                } else if conv?.readOnly == true {
                    Text(t("Lecture seule")).font(Theme.police(13)).foregroundStyle(Theme.textePale).padding(10)
                        .frame(maxWidth: .infinity)
                } else {
                    // The AI's list open: the input bar fades out, out of reach. A long press:
                    // the message's actions take the input's exact place (the draft stays).
                    saisie
                        .opacity(appui != nil ? 0 : continuiteOuverte ? 0.25 : 1)
                        .allowsHitTesting(!continuiteOuverte && appui == nil)
                        .overlay {
                            if let a = appui { BarreActions(actions: actionsMessage(a.m)) }
                        }
                }
            }
            .fondBarre(depot.mood(convId)?.bas, bords: .bottom)
        }
        .background {
            if let m = depot.mood(convId) { FondMood(m: m).ignoresSafeArea() } else { FondTheme(couche: Theme.fil).overlay(Theme.verre ? Theme.fil : .clear).ignoresSafeArea() }
        }
        .environment(\.moodFil, depot.mood(convId))
        .overlay(alignment: .bottom) {
            if let annonce {
                Text(annonce)
                    .font(Theme.police(13))
                    .foregroundStyle(Theme.texteFort)
                    .padding(.horizontal, 14).padding(.vertical, 8)
                    .background(Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
                    .padding(.bottom, 70)
                    .transition(.opacity)
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .principal) {
                // Tapping the name or avatar opens the person's card, or the group card (not a large space).
                Button {
                    fiche = true
                } label: {
                    HStack(spacing: 8) {
                        // A story's ring shows; tapping keeps the card (its « Voir la story » button is there).
                        if let c = entete {
                            AvatarConv(conv: c, taille: 30, logo: false, etincelle: true, story: true, presence: true, fondPoint: Theme.fond,
                                       grise: depot.absence(convId)?.grise == true)
                        }
                        VStack(alignment: .leading, spacing: 0) {
                            HStack(spacing: 5) {
                                Text(entete.map { depot.nomAffiche($0) } ?? "").font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                                // Muted (Sourdine.swift): the crossed-out bell.
                                if depot.estEnSourdine(convId) {
                                    Image(systemName: "bell.slash.fill").font(Theme.police(11)).foregroundStyle(Theme.textePale)
                                }
                            }
                            if let c = entete {
                                // « Écrit… » or « Actif il y a 12 min » first (Presence.swift); « déconnecté » for an absent one.
                                let activite = depot.ecritDe(convId) != nil ? t("Écrit…") : depot.presenceDe(c).flatMap { texteActivite($0) }
                                Text(sousTitre(c, activite))
                                    .font(Theme.police(11)).foregroundStyle(Theme.textePale).lineLimit(1)
                            }
                        }
                    }
                }
                .buttonStyle(.plain)
                .disabled(conv == nil || conv?.large == true)
            }
            if let c = entete, c.service == .matrix || c.service == .xmpp, !c.large, !c.group, depot.appel == nil {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    ForEach([true, false], id: \.self) { video in
                        Button {
                            depot.appel = AppelIntegre(depot, conv: c.id, nom: depot.nomAffiche(c), video: video)
                        } label: {
                            Image(systemName: video ? "video" : "phone")
                        }.accessibilityLabel(video ? (Langue.partagee.anglais ? "Video call" : "Appel vidéo") :
                                                     (Langue.partagee.anglais ? "Voice call" : "Appel vocal"))
                    }
                }
            }
            // The conversation's menu, the same as a long press in the list (Android's ⋮).
            ToolbarItem(placement: .topBarTrailing) {
                if let c = entete {
                    Menu {
                        MenuConversation(conv: c, demanderSpam: { spam = $0 },
                                         demanderSourdine: { sourdine = DemandeSourdine(ids: [$0.id], nom: depot.nomAffiche($0)) },
                                         retiree: { _ in quitter() },
                                         demanderMood: { demandeMood = DemandeMood(id: $0.id, nom: depot.nomAffiche($0)) },
                                         actionFil: faire)
                    } label: {
                        Image(systemName: "ellipsis")
                    }
                    .accessibilityLabel(t("Plus"))
                }
            }
        }
    }

    /// « Messenger n'est pas connecté » (or connecting), for an absent marked conversation.
    private func filHorsLigne(_ a: Absence) -> some View {
        let s = Service.de(convId)
        return VStack(spacing: 8) {
            Image(s.logo).resizable().frame(width: 56, height: 56).clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 14))
            Text(a == .chargement ? "\(s.titre) \(t("se connecte…"))" : "\(s.titre) \(t("n'est pas connecté"))")
                .font(Theme.police(17, .semibold)).foregroundStyle(Theme.texteFort).multilineTextAlignment(.center)
            Text(t("Les messages de cette conversation s'afficheront dès que le service sera connecté."))
                .font(Theme.police(14)).foregroundStyle(Theme.textePale).multilineTextAlignment(.center)
        }
        .padding(32)
        .padding(.top, 60)
    }

    /// The sheets and alerts over the thread.
    private var avecFenetres: some View {
        ecran
        .confirmationSpam($spam)
        .fenetreSourdine($sourdine)
        .feuilleMood($demandeMood)
        .sheet(isPresented: $cleanSheet) {
            AutoCleanSheet(id: convId, name: conv.map { depot.nomAffiche($0) } ?? "")
        }
        .sheet(isPresented: $galerie) { GalerieMedias(messages: messages) }
        .sheet(item: $grilleMsg) { m in
            GrilleEmojis { e in
                grilleMsg = nil
                depot.reagir(m, e)
            }
        }
        // Leaving the thread or a new conversation: the long press is gone.
        .onChange(of: convId) { _, _ in appui = nil }
        // More history arrived while looking for an older result.
        .onChange(of: depot.cibleRecherche?.id, initial: true) { _, id in
            guard id?.conv == convId, let demande = depot.cibleRecherche else { return }
            depot.cibleRecherche = nil
            recherche = true
            requete = demande.texte
            courant = nil
            attendPlus = false
            cible = demande.id.message
            premierCherche = nil
            pagesRestantes = 10
            suivreCible()
        }
        .task(id: cible) {
            guard let id = cible else { return }
            do { try await Task.sleep(for: .seconds(20)) } catch { return }
            if cible == id { cibleAbsente() }
        }
        .onChange(of: depot.chargement) { _, _ in suivreCible() }
        .onChange(of: messages.count) { _, _ in suivreCible(); suiteRecherche() }
        .onChange(of: requete) { _, _ in
            attendPlus = false
            if cible == nil && !resultats.contains(courant ?? "") { courant = resultats.first }
        }
        .sheet(item: $aTransferer) { m in
            ChoixTransfert(m: m) { dest, nom in
                aTransferer = nil
                depot.transferer(m, vers: dest)
                montrer(t("Transféré à %s").replacingOccurrences(of: "%s", with: nom))
            }
        }
        .sheet(isPresented: $fiche) {
            if conv?.group == true {
                FicheGroupeView(convId: convId)
            } else {
                FichePersonneView(ancre: convId)
            }
        }
        .alert(t("Modifier le message"), isPresented: Binding(get: { aModifier != nil }, set: { if !$0 { aModifier = nil } }),
               presenting: aModifier) { m in
            TextField(t("Message"), text: $texteModif, axis: .vertical)
            Button(t("Enregistrer")) { depot.modifier(m, texteModif) }
            Button(t("Annuler"), role: .cancel) {}
        }
        .alert(t("Retirer le message ?"), isPresented: Binding(get: { aRetirer != nil }, set: { if !$0 { aRetirer = nil } }),
               presenting: aRetirer) { m in
            Button(t("Retirer"), role: .destructive) { depot.retirer(m) }
            Button(t("Annuler"), role: .cancel) {}
        } message: { _ in
            Text(t("Il sera retiré pour tout le monde."))
        }
    }

    private var saisie: some View {
        VStack(spacing: 0) {
            if let r = reponse { barreReponse(r) }
            if !pieces.isEmpty || lecture { apercuPieces }
            champ
        }
        .photosPicker(isPresented: $galeriePhotos, selection: $choixPhotos, maxSelectionCount: 10,
                      matching: Service.de(convId).photosSeulement ? .images : .any(of: [.images, .videos]))
        .onChange(of: choixPhotos) { _, l in
            guard !l.isEmpty else { return }
            choixPhotos = []
            lire(l)
        }
        .fileImporter(isPresented: $fichiers, allowedContentTypes: Service.de(convId).photosSeulement ? [.jpeg, .png] : [.item],
                      allowsMultipleSelection: true) { r in
            guard case .success(let urls) = r else { return }
            lecture = true
            Task.detached {
                var l: [PieceAEnvoyer] = []
                for u in urls {
                    let ok = u.startAccessingSecurityScopedResource()
                    defer { if ok { u.stopAccessingSecurityScopedResource() } }
                    if let p = Envoi.fichier(u) { l.append(p) }
                }
                await MainActor.run {
                    pieces += l
                    lecture = false
                    if l.count < urls.count { montrer(t("lecture impossible")) }
                }
            }
        }
        .fullScreenCover(isPresented: $camera) {
            Camera { p in
                camera = false
                if let p { pieces.append(p) }
            }
            .ignoresSafeArea()
        }
    }

    /// The chosen files, each with its ✕ (Android's VignetteAEnvoyer).
    private var apercuPieces: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(pieces) { p in
                    ZStack(alignment: .topTrailing) {
                        Group {
                            if let v = p.vignette {
                                Image(uiImage: v).resizable().scaledToFill()
                            } else {
                                VStack(spacing: 4) {
                                    Image(systemName: "doc").font(.system(size: 22))
                                    Text(p.nom).font(Theme.police(11)).lineLimit(2).multilineTextAlignment(.center)
                                }
                                .foregroundStyle(Theme.texte).padding(6)
                            }
                        }
                        .frame(width: 72, height: 72)
                        .background(Theme.surface)
                        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
                        .overlay(alignment: .bottomLeading) {
                            if p.mime.hasPrefix("video/") {
                                Image(systemName: "video.fill").font(Theme.police(11)).foregroundStyle(.white).padding(5)
                            }
                        }
                        Button { pieces.removeAll { $0.id == p.id } } label: {
                            Image(systemName: "xmark").font(.system(size: 10, weight: .bold)).foregroundStyle(.white)
                                .frame(width: 22, height: 22).background(Circle().fill(Color.black.opacity(0.7)))
                        }
                        .padding(3)
                        .accessibilityLabel(t("Retirer"))
                    }
                }
                if lecture { ProgressView().frame(width: 72, height: 72) }
            }
            .padding(.horizontal, 10).padding(.top, 8)
        }
    }

    /// The photo picker's items: images read as data, videos copied as files.
    private func lire(_ l: [PhotosPickerItem]) {
        lecture = true
        Task {
            var lues: [PieceAEnvoyer] = []
            for item in l {
                let video = item.supportedContentTypes.contains { $0.conforms(to: .movie) }
                if video, let f = try? await item.loadTransferable(type: FichierPhotos.self) {
                    // The copy stays in Envoi.dossier: the upload reads it chunk by chunk (erased two days later).
                    if let p = await Task.detached(operation: { Envoi.fichier(f.url) }).value { lues.append(p) }
                } else if let d = try? await item.loadTransferable(type: Data.self) {
                    let type = item.supportedContentTypes.first
                    let ext = type?.preferredFilenameExtension ?? "jpg"
                    let nom = "photo_\(maintenantMs())_\(lues.count + 1).\(ext)"
                    if let p = await Task.detached(operation: { Envoi.image(d, nom: nom, mime: Envoi.mime(nom, type)) }).value {
                        lues.append(p)
                    }
                }
            }
            pieces += lues
            lecture = false
            if lues.count < l.count { montrer(t("lecture impossible")) }
        }
    }

    /// The + (Android's « Joindre »): Photos et vidéos, Appareil photo, Fichier.
    @ViewBuilder private var joindre: some View {
        let s = Service.de(convId)
        if s.fichiers {
            Menu {
                Button { galeriePhotos = true } label: { Label(t("Photos et vidéos"), systemImage: "photo.on.rectangle") }
                if Camera.disponible {
                    Button { camera = true } label: { Label(t("Appareil photo"), systemImage: "camera") }
                }
                Button { fichiers = true } label: { Label(t("Fichier"), systemImage: "doc") }
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(Theme.texteFort)
                    .frame(width: 36, height: 36)
                    .background(Circle().fill(Theme.champ))
            }
            .accessibilityLabel(t("Joindre"))
            .padding(.bottom, 2)
        }
    }

    /// « Répondre à Alice » and the quoted text on one line, above the input; ✕ cancels.
    private func barreReponse(_ m: Msg) -> some View {
        let nom = m.fromMe ? t("vous-même") : (m.sender.isEmpty ? (conv.map { depot.nomAffiche($0) } ?? "") : m.sender)
        var texte = sansCitation(m.text).replacingOccurrences(of: "\n", with: " ").trimmingCharacters(in: .whitespaces)
        if texte.isEmpty, let p = m.attachments.first {
            texte = p.estImage ? "📷 Photo" : (p.name.isEmpty ? t("📎 Pièce jointe") : "📎 \(p.name)")
        }
        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text(t("Répondre à %s").replacingOccurrences(of: "%s", with: nom))
                    .font(Theme.police(13, .semibold)).foregroundStyle(Theme.texteFort).lineLimit(1)
                if !texte.isEmpty {
                    Text(texte).font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1)
                }
            }
            Spacer(minLength: 0)
            Button { reponse = nil } label: {
                Image(systemName: "xmark").font(.system(size: 15, weight: .semibold)).foregroundStyle(Theme.textePale)
                    .frame(width: 34, height: 34)
            }
            .accessibilityLabel(t("Annuler la réponse"))
        }
        .padding(.leading, 24).padding(.trailing, 10).padding(.top, 8)
    }

    private var champ: some View {
        HStack(alignment: .bottom, spacing: 8) {
            if debutVocal != nil {
                // Recording: the + gives way to « throw away », the field to the time, « Envoyer » to the voice message's.
                Button {
                    debutVocal = nil
                    Enregistrement.annuler()
                } label: {
                    Image(systemName: "trash")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(Theme.danger)
                        .frame(width: 36, height: 36)
                        .background(Circle().fill(Theme.champ))
                }
                .accessibilityLabel(t("Annuler le message vocal"))
                .padding(.bottom, 2)
                HStack(spacing: 10) {
                    Circle().fill(Theme.danger).frame(width: 10, height: 10)
                    Text("\(t("Enregistrement…")) \(dureeVocale(Double(secondesVocal)))")
                        .foregroundStyle(Theme.texteFort).lineLimit(1)
                        .monospacedDigit()
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 20))
                Button(action: envoyerVocal) {
                    Image(systemName: "arrow.up.circle.fill")
                        .font(.system(size: 34))
                        .foregroundStyle(Theme.accent)
                }
                .accessibilityLabel(t("Envoyer le message vocal"))
            } else {
                champTexte
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .task(id: debutVocal) {
            while let d = debutVocal {
                secondesVocal = Int(Date().timeIntervalSince(d))
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
        }
        // Leaving the thread while recording: thrown away, never sent by surprise.
        .onDisappear {
            if debutVocal != nil {
                debutVocal = nil
                Enregistrement.annuler()
            }
            Vocal.partage.arreter()
        }
    }

    /// The microphone (Android's): there while the field is empty; not for Snapchat or TikTok (photos only).
    private var vocalPermis: Bool {
        let s = Service.de(convId)
        return s.fichiers && !s.photosSeulement
    }

    private var micro: some View {
        Button(action: commencerVocal) {
            Image(systemName: "mic.fill")
                .font(.system(size: 17))
                .foregroundStyle(Theme.texteFort)
                .frame(width: 36, height: 36)
                .background(Circle().fill(Theme.champ))
        }
        .accessibilityLabel(t("Message vocal"))
        .padding(.bottom, 2)
    }

    /// The microphone's permission is asked only here, on this tap.
    private func commencerVocal() {
        Task {
            guard await Enregistrement.permission() else {
                montrer(t("Autorise le micro pour envoyer un message vocal."))
                return
            }
            if Enregistrement.commencer() {
                secondesVocal = 0
                debutVocal = Date()
            } else {
                montrer(t("Micro indisponible"))
            }
        }
    }

    /// The recording goes through the usual file path (Envoi.swift), with « Répondre » if any.
    private func envoyerVocal() {
        debutVocal = nil
        guard let u = Enregistrement.terminer(), let p = Envoi.fichier(u, mime: "audio/mp4") else {
            montrer(t("Message vocal trop court"))
            return
        }
        let refus = depot.envoyerPieces(convId, [p], texte: "", reponseA: reponse?.id)
        if !refus.isEmpty { depot.erreur = refus.joined(separator: "\n") }
        reponse = nil
    }

    private var champTexte: some View {
        HStack(alignment: .bottom, spacing: 8) {
            joindre
            TextField(t("Message"), text: $texte, axis: .vertical)
                .lineLimit(1...6)
                .focused($focus)
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .champTheme(20)
                .foregroundStyle(Theme.texteFort)
            if vide && vocalPermis { micro }
            if vide, let e = depot.emojiRapide(convId) {
                // The quick emoji (Mood sheet): one tap sends it alone, like a text.
                Button { depot.envoyer(convId, e, reponseA: reponse?.id, emojiRapide: true); reponse = nil } label: {
                    Text(e).font(.system(size: 20))
                        .frame(width: 36, height: 36)
                        .background(Circle().fill(Theme.surface))
                        .overlay(Circle().stroke(Theme.accent, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(e)
            } else if !(vide && vocalPermis) {
                Button(action: envoyer) {
                    if Theme.retro {
                        BoutonEnvoiRetro(actif: !vide)
                    } else {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.system(size: 34))
                            .foregroundStyle(vide ? Theme.textePale : Theme.accent)
                    }
                }
                .disabled(vide)
                .accessibilityLabel(t("Envoyer"))
            }
        }
    }

    private var vide: Bool { texte.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && pieces.isEmpty }

    private func envoyer() {
        guard !vide else { return }
        if pieces.isEmpty {
            depot.envoyer(convId, texte, reponseA: reponse?.id)
        } else {
            let refus = depot.envoyerPieces(convId, pieces, texte: texte, reponseA: reponse?.id)
            if !refus.isEmpty { depot.erreur = refus.joined(separator: "\n") }
            pieces = []
        }
        texte = ""
        reponse = nil
    }

    private var continuiteOuverte: Bool { depot.continuite.ouvert == convId }

    // MARK: - The long press (Android's reaction bar and `actionsMessage`)

    /// The veil (a tap closes), the message in front at its place, the reactions just above it (below if no room).
    private func calqueAppui(_ a: AppuiMsg) -> some View {
        let m = a.m
        let sv = Service.de(m.conv)
        return GeometryReader { g in
            ZStack(alignment: .topLeading) {
                Rectangle().fill(.ultraThinMaterial)
                    .overlay(Color.black.opacity(0.35))
                    .contentShape(Rectangle())
                    .onTapGesture { withAnimation(.easeOut(duration: 0.15)) { appui = nil } }
                Bulle(m: m, nom: nil, nomConv: conv.map { depot.nomAffiche($0) } ?? "", groupe: conv?.group ?? false,
                      avant: messages.filter { $0.time <= m.time && $0.id != m.id }, apercu: true)
                    .padding(.horizontal, 10)
                    .frame(width: g.size.width)
                    .offset(y: a.cadre.minY - g.frame(in: .named("fil")).minY)
                    .allowsHitTesting(false)
                if (sv.accepte("react") || depot.autoClean[m.conv]?.supported == true) && !m.local && m.systeme != "deleted" {
                    let haut: CGFloat = 52
                    let y0 = a.cadre.minY - g.frame(in: .named("fil")).minY
                    let y = y0 - haut - 6 >= 0 ? y0 - haut - 6 : min(y0 + a.cadre.height + 6, g.size.height - haut)
                    HStack {
                        if m.fromMe { Spacer(minLength: 0) }
                        BarreReactions(m: m) { e in
                            appui = nil
                            depot.reagir(m, e)
                        } plus: {
                            appui = nil
                            grilleMsg = m
                        } flag: {
                            appui = nil
                            depot.toggleAutoCleanFlag(m)
                        }
                        if !m.fromMe { Spacer(minLength: 0) }
                    }
                    .padding(.horizontal, 10)
                    .frame(width: g.size.width)
                    .offset(y: y)
                }
            }
        }
        .transition(.opacity)
    }

    /// The actions under a long-pressed message, in Android's order; only what this service's bridge takes.
    private func actionsMessage(_ m: Msg) -> [ActionMsg] {
        let sv = Service.de(m.conv)
        let vivant = !m.local && m.systeme != "deleted"
        let aMoi = m.fromMe && vivant
        let texte = citation(m.text)?.1 ?? m.text
        func action(_ icone: String, _ libelle: String, danger: Bool = false, _ f: @escaping () -> Void) -> ActionMsg {
            ActionMsg(icone: icone, libelle: libelle, danger: danger) {
                appui = nil
                f()
            }
        }
        var l: [ActionMsg] = []
        // Google Messages: no reply to an SMS or MMS (RCS only, like its own app).
        let smsGoogle = sv == .google && (m.kind == "sms" || m.kind == "mms")
        if sv.repondable && vivant && !smsGoogle {
            l.append(action("arrowshape.turn.up.left", t("Répondre")) { reponse = m; focus = true })
        }
        if m.systeme != "deleted" && Transfert.possible(m, depot) {
            l.append(action("arrowshape.turn.up.right", t("Transférer")) { aTransferer = m })
        }
        if !texte.isEmpty {
            l.append(action("doc.on.doc", t("Copier")) {
                UIPasteboard.general.string = texte
                montrer(t("Copié"))
            })
        }
        if aMoi && sv.accepte("edit") && !m.text.isEmpty && m.attachments.isEmpty {
            l.append(action("pencil", t("Modifier")) { aModifier = m; texteModif = m.text })
        }
        if aMoi && sv.accepte("retirer") {
            l.append(action("trash", libelleEffacer(), danger: true) { aRetirer = m })
        }
        // An image: « Enregistrer », last (on the right).
        if !Enregistrer.images(m, depot).isEmpty {
            l.append(action("square.and.arrow.down", t("Enregistrer")) { enregistrer(m) })
        }
        // « Se rappeler », the very last: the AI makes a point of this message.
        if depot.continuite.peutRetenir(convId) && !m.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !m.local {
            l.append(action("sparkles", t("Se rappeler")) { retenir(m) })
        }
        return l
    }

    /// The menu's « Rechercher » / « Médias ».
    private func faire(_ action: String) {
        if action == "auto_clean" {
            cleanSheet = true
        } else if action == "medias" {
            galerie = true
        } else {
            recherche = true
            focusRecherche = true
        }
    }

    // MARK: - « Rechercher » in the thread (the loaded messages, then older history)

    private func cibleAbsente() {
        cible = nil
        montrer(t("Message introuvable dans l’historique chargé."))
    }

    private func suivreCible() {
        guard let id = cible, recherche else { return }
        if messages.contains(where: { $0.id == id }) {
            courant = id
            cible = nil
        } else if depot.chargement != convId, let premier = messages.first(where: { !$0.local }) {
            guard depot.plusAnciens[convId] == true, pagesRestantes > 0, premier.id != premierCherche else {
                cibleAbsente()
                return
            }
            premierCherche = premier.id
            pagesRestantes -= 1
            depot.plusVieux(convId)
        }
    }

    /// The matching messages, most recent first.
    private var resultats: [String] {
        let q = plier(requete.trimmingCharacters(in: .whitespaces))
        guard recherche, !q.isEmpty else { return [] }
        return messages.filter { !$0.local && plier($0.text).contains(q) }.map(\.id).reversed()
    }

    private var peutAncien: Bool {
        let r = resultats
        let k = courant.flatMap { r.firstIndex(of: $0) } ?? -1
        return k + 1 < r.count || (depot.plusAnciens[convId] == true && !requete.trimmingCharacters(in: .whitespaces).isEmpty)
    }

    private func plusAncien() {
        cible = nil
        let r = resultats
        let k = courant.flatMap { r.firstIndex(of: $0) } ?? -1
        if k + 1 < r.count {
            courant = r[k + 1]
        } else if depot.plusAnciens[convId] == true && !requete.trimmingCharacters(in: .whitespaces).isEmpty {
            // Beyond the loaded messages: more history.
            attendPlus = true
            depot.plusVieux(convId)
        }
    }

    private func plusRecent() {
        cible = nil
        let r = resultats
        if let c = courant, let k = r.firstIndex(of: c), k > 0 { courant = r[k - 1] }
    }

    /// More history came in: the next older result, or more history again.
    private func suiteRecherche() {
        guard attendPlus, depot.chargement != convId else { return }
        let r = resultats
        let k = courant.flatMap { r.firstIndex(of: $0) } ?? -1
        if k + 1 < r.count {
            attendPlus = false
            courant = r[k + 1]
        } else if depot.plusAnciens[convId] == true {
            depot.plusVieux(convId)
        } else {
            attendPlus = false
        }
    }

    /// The search field under the header: « 2 / 7 », older and newer, ✕.
    private var barreRecherche: some View {
        let r = resultats
        let q = requete.trimmingCharacters(in: .whitespaces)
        let k = courant.flatMap { r.firstIndex(of: $0) }
        let compteur = q.isEmpty ? "" : (attendPlus || cible != nil) ? t("Recherche…") : r.isEmpty ? t("Aucun résultat") : "\((k ?? -1) + 1) / \(r.count)"
        return HStack(spacing: 4) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(Theme.textePale)
                TextField("", text: Binding(get: { requete }, set: { cible = nil; courant = nil; requete = $0 }), prompt: Text(t("Rechercher")).foregroundStyle(Theme.textePale))
                    .focused($focusRecherche)
                    .foregroundStyle(Theme.texteFort)
                    .submitLabel(.search)
                    .onSubmit(plusAncien)
                    .autocorrectionDisabled()
                if !compteur.isEmpty { Text(compteur).font(Theme.police(13)).foregroundStyle(Theme.textePale).lineLimit(1).fixedSize() }
            }
            .padding(.horizontal, 12).frame(height: 38)
            .background(Theme.champ, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
            Button(action: plusAncien) { Image(systemName: "chevron.up").frame(width: 36, height: 36) }
                .disabled(!peutAncien)
                .accessibilityLabel(t("Résultat précédent"))
            Button(action: plusRecent) { Image(systemName: "chevron.down").frame(width: 36, height: 36) }
                .disabled((k ?? 0) <= 0)
                .accessibilityLabel(t("Résultat suivant"))
            Button {
                cible = nil
                recherche = false
                requete = ""
                courant = nil
                attendPlus = false
            } label: { Image(systemName: "xmark").frame(width: 36, height: 36) }
                .accessibilityLabel(t("Fermer"))
        }
        .foregroundStyle(Theme.texteFort)
        .padding(.leading, 12).padding(.trailing, 4).padding(.vertical, 6)
    }

    private func prendreBrouillon() {
        guard let b = depot.continuite.brouillon, b.conv == convId else { return }
        depot.continuite.brouillon = nil
        texte = b.texte
        focus = true
    }

    /// « Se rappeler »: the AI makes a point of this message; a short « Je vais m'en rappeler ! ».
    private func retenir(_ m: Msg) {
        depot.continuite.retenir(convId, sansCitation(m.text))
        montrer(t("Je vais m'en rappeler !"))
    }

    /// A short notice above the input.
    private func montrer(_ texte: String) {
        Task {
            withAnimation { annonce = texte }
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            if annonce == texte { withAnimation { annonce = nil } }
        }
    }

    /// « Enregistrer »: the message's images into Photos, then a short notice.
    private func enregistrer(_ m: Msg) {
        Task {
            let n = await Enregistrer.enregistrer(m, depot)
            withAnimation { annonce = n > 0 ? t("Image enregistrée dans Photos") : t("Impossible d'enregistrer l'image") }
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            withAnimation { annonce = nil }
        }
    }

    private func memeJour(_ a: Int64, _ b: Int64) -> Bool {
        Calendar.current.isDate(Date(timeIntervalSince1970: Double(a) / 1000),
                                inSameDayAs: Date(timeIntervalSince1970: Double(b) / 1000))
    }
}

private struct CarteNavigateurDot: View {
    let nom: String
    let domaine: String
    private let dots = URL(string: "https://chatgpt.com/dots")!

    var body: some View {
        VStack(spacing: 5) {
            Link(destination: dots) {
                HStack(spacing: 12) {
                    Image(systemName: "globe").font(.title)
                    VStack(alignment: .leading) {
                        Text(t("Fureteur de") + " " + nom).fontWeight(.semibold)
                        Text("ChatGPT Dots").font(.footnote).foregroundStyle(Theme.textePale)
                    }
                    Spacer()
                }.padding(14).background(Theme.surface, in: RoundedRectangle(cornerRadius: 20))
            }
            VStack(spacing: 14) {
                HStack(spacing: 12) {
                    Image(systemName: "key.fill").font(.title2)
                    VStack(alignment: .leading) {
                        Text(domaine == "accounts.google.com" ? t("Se connecter à Google") : t("Connexion au site")).fontWeight(.semibold)
                        Text(domaine).font(.footnote).foregroundStyle(Theme.textePale)
                    }
                    Spacer()
                }
                Link(destination: dots) {
                    Text(t("Saisir les identifiants")).fontWeight(.medium).frame(maxWidth: .infinity).padding(10)
                        .background(Theme.texteFort.opacity(0.12), in: Capsule())
                }
            }.padding(14).background(Theme.surface, in: RoundedRectangle(cornerRadius: 20))
        }.frame(maxWidth: 310).foregroundStyle(Theme.texteFort)
    }
}

struct Bulle: View {
    @Environment(Depot.self) private var depot
    let m: Msg
    let nom: String?
    var nomConv = ""
    var groupe = false
    /// The earlier messages of the thread (a quote's message, a quoted photo).
    var avant: [Msg] = []
    /// The current « Rechercher » result: outlined.
    var courant = false
    /// The last of a run (the next one is from someone else): its time, even without « l'heure de chaque message ».
    var dernier = true
    /// The first of a run: in Live and Sirène, its header (« Camille dit (19:24) : »).
    var premier = true
    /// The copy shown in front of a long press (no gesture of its own).
    var apercu = false
    /// `-essaiFil appui`: its long press opens by itself (display check).
    var declencher = false
    /// A long press (AppuiLong.swift): the message and its row's frame in the thread.
    var appuiLong: (Msg, CGRect) -> Void = { _, _ in }
    /// Where the row is (kept outside SwiftUI's state: scrolling redraws nothing).
    @State private var cadre = CadreBulle()
    @Environment(\.moodFil) private var mood

    private var service: Service { Service.de(m.conv) }
    /// My send that failed (« Échec »).
    private var echec: Bool { m.local && m.status == "ÉCHEC" }
    /// My own message, confirmed and not already removed.
    private var aMoi: Bool { m.fromMe && !m.local && m.systeme != "deleted" }
    /// A reply: its quote, and the text without it.
    private var cit: (Citation, String)? { citation(m.text) }
    private var texte: String { cit?.1 ?? m.text }
    private var texteAffiche: Text {
        if m.conv == "y:assistant:dots", !texte.isEmpty,
           let contenu = try? AttributedString(markdown: texte, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)),
           contenu.runs.allSatisfy({ $0.link == nil || $0.link?.scheme == "https" }) {
            return Text(contenu)
        }
        return Text(texte.isEmpty ? "…" : texte)
    }

    /// Live and Sirène: no bubbles, a header per run and the text indented below (Android's Retro.kt), without a Mood.
    private var sansBulle: Bool { Theme.retro && mood == nil }

    var body: some View {
        let sans = sansBulle
        HStack {
            if m.fromMe && !sans { Spacer(minLength: 50) }
            VStack(alignment: m.fromMe && !sans ? .trailing : .leading, spacing: 3) {
                if sans {
                    if premier || apercu { EnteteLigne(qui: m.fromMe ? monNom : (m.sender.isEmpty ? nomConv : m.sender), moi: m.fromMe, quand: heureBulle(m.time)) }
                } else if let nom, !nom.isEmpty {
                    Text(nom).font(Theme.police(12, .semibold)).foregroundStyle(Theme.expediteur).padding(.leading, 12)
                }
                if let c = cit?.0 {
                    Citee(m: m, c: c, nomConv: nomConv, groupe: groupe, avant: avant)
                }
                if depot.autoClean[m.conv]?.flags.contains(m.id) == true {
                    Image(systemName: "flag.fill").font(.caption).foregroundStyle(Theme.accent)
                        .padding(4).background(Theme.surface, in: Circle())
                        .accessibilityLabel(Langue.partagee.anglais ? "Flagged message" : "Message marqué")
                }
                // The body (attachments and bubble), with the reactions chip straddling its bottom edge (Android's Reactions).
                VStack(alignment: m.fromMe ? .trailing : .leading, spacing: 3) {
                    ForEach(Array(m.attachments.enumerated()), id: \.offset) { _, p in
                        if p.estAudio {
                            PieceVocale(deMoi: m.fromMe, p: p)
                        } else if p.estImage || depot.vignettesLocales[p.mediaId] != nil {
                            ImagePiece(p: p)
                        } else if p.estVideo {
                            PieceVideo(deMoi: m.fromMe, p: p)
                        } else {
                            Text("📎 " + (p.name.isEmpty ? t("📎 Pièce jointe") : p.name))
                                .font(Theme.police(15))
                                .padding(10)
                                .foregroundStyle(m.fromMe ? .white : Theme.texteFort)
                                .background(m.fromMe ? Theme.accent : Theme.surface, in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
                        }
                    }
                    if m.conv == "y:assistant:dots" && !m.fromMe && m.kind == "dots_activity" {
                        Link(destination: URL(string: "https://chatgpt.com/dots")!) {
                            HStack {
                                Image(systemName: "globe").font(.title2)
                                VStack(alignment: .leading) {
                                    Text(m.text).fontWeight(.semibold)
                                    Text(t("Fureteur de") + " " + nomConv).font(.footnote).foregroundStyle(Theme.textePale)
                                }
                            }.padding(12).foregroundStyle(Theme.texteFort).background(Theme.surface, in: RoundedRectangle(cornerRadius: 18))
                        }
                    } else if m.conv == "y:assistant:dots" && !m.fromMe && m.kind == "dots_browser" {
                        CarteNavigateurDot(nom: nomConv, domaine: m.text)
                        pied
                    } else if !m.text.isEmpty || m.attachments.isEmpty {
                        VStack(alignment: .trailing, spacing: 2) {
                            texteAffiche
                                .font(Theme.police(17 * Apparence.partagee.tailleMessages))
                                .foregroundStyle(sans ? couleurTexteLigne(m.fromMe)
                                    : m.fromMe ? (mood?.texteEnvoye ?? Color.white) : (mood?.texteRecu ?? Theme.texteFort))
                                .frame(maxWidth: sans ? .infinity : nil, alignment: .leading)
                            if let a = apercuLien { CarteLien(a: a, deMoi: m.fromMe && !sans) }
                            if !sans || m.edited || m.local || m.status == "ÉCHEC" { pied }
                        }
                        .padding(.leading, sans ? retraitLigne : 12)
                        .padding(.trailing, sans ? 0 : 12)
                        .padding(.vertical, sans ? 1 : 7)
                        .background { if !sans { fondBulle } }
                        .overlay {
                            if courant { RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18).stroke(Color.yellow, lineWidth: 2.5) }
                        }
                        .onTapGesture { if echec { depot.reessayer(m) } }
                    }
                }
                .overlay(alignment: m.fromMe ? .bottomTrailing : .bottomLeading) {
                    // Flush with the bubble's edge (its right for mine, its left for the others), half over its bottom.
                    if !m.reactions.isEmpty {
                        PastilleReactions(reactions: m.reactions).offset(y: 12)
                    }
                }
                if !(!m.text.isEmpty || m.attachments.isEmpty) {
                    pied.padding(.horizontal, 6).padding(.top, m.reactions.isEmpty ? 0 : 16)
                }
                // A send that failed (Android's bubble in « Échec »): a tap tries again.
                if depot.peutReessayer(m) {
                    Button { depot.reessayer(m) } label: {
                        Text(t("Échec de l'envoi · Réessayer")).font(Theme.police(12)).foregroundStyle(Theme.danger)
                            .padding(.horizontal, 6).padding(.vertical, 2)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.bottom, !m.reactions.isEmpty && (!m.text.isEmpty || m.attachments.isEmpty) ? 20 : 0)
            .contentShape(Rectangle())
            .modifier(MenuEchec(actif: echec && !apercu) { menuEchec })
            .onLongPressGesture(minimumDuration: 0.4) { appuyer() }
            .simultaneousGesture(TapGesture(count: 2).onEnded {
                guard !apercu, !m.local, m.kind != "admin", m.systeme.isEmpty,
                      let emoji = depot.reactionParDefaut(m.conv) else { return }
                depot.reagir(m, emoji)
            })
            if !m.fromMe || sans { Spacer(minLength: sans ? 0 : 50) }
        }
        .onGeometryChange(for: CGRect.self, of: { $0.frame(in: .named("fil")) }) { if !apercu { cadre.r = $0 } }
        .task(id: declencher) {
            guard declencher else { return }
            try? await Task.sleep(nanoseconds: 400_000_000)
            appuiLong(m, cadre.r)
        }
    }

    /// Long press: Android's reactions bar and actions (not on a send not yet confirmed, nor a service notice).
    private func appuyer() {
        guard !apercu, !m.local, m.kind != "admin" else { return }
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        appuiLong(m, cadre.r)
    }

    /// A send that failed (long press): try again, or throw it away (nothing is sent).
    @ViewBuilder private var menuEchec: some View {
        if depot.peutReessayer(m) {
            Button { depot.reessayer(m) } label: { Label(t("Réessayer"), systemImage: "arrow.clockwise") }
        }
        Button(role: .destructive) { depot.oublierEnvoi(m) } label: { Label(t("Supprimer"), systemImage: "trash") }
    }

    /// The link's card: the service's preview, otherwise (« Aperçus des liens ») the one the server reads.
    private var apercuLien: ApercuLien? {
        guard m.systeme != "deleted", m.kind != "dots_photo", m.kind != "dots_activity" else { return nil }
        if let a = m.apercu, !a.titre.isEmpty || !a.description.isEmpty { return a }
        guard Apparence.partagee.apercus, !m.local, let u = premierLien(texte) else { return nil }
        return depot.apercuLien(u)
    }

    /// My name for the bubble-less thread: the service account's (a first name), otherwise nil (« Moi »).
    private var monNom: String? {
        let n = (depot.comptes[service.cle] ?? "").trimmingCharacters(in: .whitespaces)
        return !n.isEmpty && !n.contains("@") && n.filter(\.isLetter).count >= 2 ? n : nil
    }

    /// The bubble's fill: the mood's gradient for mine, its tint for the others', otherwise the theme's.
    @ViewBuilder private var fondBulle: some View {
        let forme = RoundedRectangle(cornerRadius: Theme.carre ? 0 : 18)
        if m.fromMe {
            if let mood { forme.fill(mood.envoye) } else { forme.fill(Theme.degrade) }
        } else {
            forme.fill(mood?.recue ?? Theme.surface)
                .overlay { if mood == nil { forme.stroke(Theme.bordBulle, lineWidth: 1) } }
        }
    }

    private var pied: some View {
        HStack(spacing: 4) {
            if m.edited && m.systeme != "deleted" {
                Text(t("(modifié)"))
            }
            if m.status == "ÉCHEC" {
                Text(t("Échec")).foregroundStyle(Theme.echecSurBulle)
            } else if m.local {
                Text(t("Envoi…"))
            }
            // « Afficher l'heure de chaque message » (Réglages > Apparence): on each bubble, with its date when
            // not today; otherwise only on a run's last one (and a failed or pending send).
            let details = Apparence.partagee.heureChaqueMessage
            if details || dernier || m.local || m.status == "ÉCHEC" {
                let jour = details && !Calendar.current.isDateInToday(Date(timeIntervalSince1970: Double(m.time) / 1000))
                Text(jour ? "\(jourFil(m.time)) · \(heureBulle(m.time))" : heureBulle(m.time))
            }
        }
        .font(Theme.police(11))
        .foregroundStyle(m.fromMe ? (mood?.heureEnvoyee ?? Theme.heureEnvoyee) : Theme.textePale)
    }
}

/**
 * The reactions chip, riding on the bottom of the bubble (Android's `Reactions`): emojis
 * grouped with their count. Dark gray, a hairline black border, nothing behind the
 * emoji (mine is told by a bold count, not a tint).
 */
struct PastilleReactions: View {
    let reactions: [Reaction]

    var body: some View {
        var ordre: [String] = []
        var groupes: [String: [Reaction]] = [:]
        for r in reactions {
            if groupes[r.emoji] == nil { ordre.append(r.emoji) }
            groupes[r.emoji, default: []].append(r)
        }
        return HStack(spacing: 4) {
            ForEach(ordre, id: \.self) { e in
                let l = groupes[e] ?? []
                HStack(spacing: 2) {
                    Text(e).font(.system(size: 14))
                    if l.count > 1 {
                        Text("\(l.count)")
                            .font(.system(size: 12, weight: l.contains(where: \.fromMe) ? .semibold : .regular))
                            .foregroundStyle(Color(hex: 0xEBEBEB))
                    }
                }
                .padding(.horizontal, 3)
            }
        }
        .padding(.horizontal, 7).padding(.vertical, 2)
        .background(Color(hex: 0x2c2c2e), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 999))
        .overlay(Capsule().strokeBorder(Color.black, lineWidth: 1 / UIScreen.main.scale))
    }
}

/**
 * The message replied to: « ↩ Alexandre t'a répondu », then the quoted text in a
 * smaller, dimmer bubble, tucked under the top of the real one (Messenger's look,
 * Android's `Citee`). A quoted link: a small card; a quoted photo: a thumbnail.
 */
struct Citee: View {
    @Environment(Depot.self) private var depot
    let m: Msg
    let c: Citation
    let nomConv: String
    let groupe: Bool
    let avant: [Msg]

    /// The quoted message, when the line has no author or for its link or photo.
    private var cite: Msg? { messageCite(c, avant: avant) }

    /// A group: first names; one-to-one: the whole name (a nickname like « Mon Amour ❤️ »).
    private func prenom(_ n: String) -> String {
        let n = n.trimmingCharacters(in: .whitespaces)
        guard groupe, let i = n.firstIndex(of: " ") else { return n }
        return String(n[..<i])
    }

    private var libelle: String {
        let trouve = c.auteur == nil && !c.moi ? cite : nil
        let citeMoi = c.moi || trouve?.fromMe == true
        let auteur = c.auteur ?? trouve.flatMap { $0.fromMe ? nil : ($0.sender.isEmpty ? nomConv : $0.sender) }
        let expediteur = prenom(m.sender.isEmpty ? nomConv : m.sender)
        if m.fromMe && citeMoi { return t("Tu t'es répondu") }
        if m.fromMe, let auteur { return t("Tu as répondu à") + " " + prenom(auteur) }
        if !m.fromMe && citeMoi && !expediteur.isEmpty { return expediteur + " " + t("t'a répondu") }
        if !m.fromMe, let auteur, !expediteur.isEmpty {
            return prenom(auteur) == expediteur ? expediteur + " " + t("s'est répondu")
                : expediteur + " " + t("a répondu à") + " " + prenom(auteur)
        }
        if m.fromMe { return t("Tu as répondu") }
        return expediteur.isEmpty ? t("Réponse") : expediteur + " " + t("a répondu")
    }

    /// A quoted photo (« 📷 Photo »): the last earlier image from that side.
    private var photo: Piece? {
        guard c.texte.hasPrefix("📷") else { return nil }
        if let x = cite, let p = x.attachments.first(where: \.estImage) { return p }
        return avant.last { x in
            x.attachments.contains(where: \.estImage) && (c.moi ? x.fromMe : (c.auteur != nil ? !x.fromMe : true))
        }?.attachments.first(where: \.estImage)
    }

    var body: some View {
        VStack(alignment: m.fromMe ? .trailing : .leading, spacing: 3) {
            Text("↩ " + libelle)
                .font(Theme.police(12)).foregroundStyle(Theme.textePale).lineLimit(1)
                .padding(.horizontal, 6)
            if !c.texte.isEmpty {
                Group {
                    if let p = photo {
                        ImageDistante(chemin: depot.medias[p.mediaId], cote: 120, remplir: true) { Theme.surface }
                            .frame(width: 64, height: 64)
                            .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 10))
                            .onAppear { depot.demanderMedia(p) }
                    } else if c.texte.hasPrefix("http") {
                        lien
                    } else {
                        Text(c.texte).font(Theme.police(15)).foregroundStyle(Theme.textePale).lineLimit(3)
                    }
                }
                .padding(.horizontal, 12).padding(.top, 6).padding(.bottom, 12)
                .frame(maxWidth: 280, alignment: .leading)
                .background(Theme.surface.opacity(0.55), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
                .fixedSize(horizontal: false, vertical: true)
                .offset(y: 6)
                .padding(.top, -6)
            }
        }
        .padding(.top, 2)
    }

    /// A quoted link: the service's preview (title, site) when the quoted message had one, otherwise its address.
    private var lien: some View {
        let a = cite?.apercu
        let adresse = a?.url ?? c.texte
        let hote = URL(string: adresse)?.host.map { $0.hasPrefix("www.") ? String($0.dropFirst(4)) : $0 } ?? ""
        let titre = (a?.titre ?? "").split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return HStack(spacing: 8) {
            Image(systemName: "link")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(Theme.textePale)
                .frame(width: 36, height: 36)
                .background(Theme.fil.opacity(0.6), in: RoundedRectangle(cornerRadius: Theme.carre ? 0 : 8))
            VStack(alignment: .leading, spacing: 1) {
                Text(titre.isEmpty ? (hote.isEmpty ? c.texte : hote) : titre)
                    .font(Theme.police(13, .semibold)).foregroundStyle(Theme.texte).lineLimit(1)
                Text(a.map { $0.site.isEmpty ? hote : $0.site } ?? c.texte)
                    .font(Theme.police(11)).foregroundStyle(Theme.textePale).lineLimit(1)
            }
        }
    }
}

/// A message's image: requested from the bridge when it appears (`download`), then copied from the server.
struct ImagePiece: View {
    @Environment(Depot.self) private var depot
    let p: Piece

    private var ratio: CGFloat {
        p.w > 0 && p.h > 0 ? max(0.4, min(2.5, CGFloat(p.w) / CGFloat(p.h))) : 4.0 / 3.0
    }

    var body: some View {
        let chemin = depot.medias[p.mediaId]
        let echec = depot.echecsMedias.contains(p.mediaId)
        if let v = depot.vignettesLocales[p.mediaId] {
            // A file being sent from here: its own thumbnail.
            Image(uiImage: v).resizable().scaledToFill()
                .frame(width: 240, height: 240 / ratio)
                .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
                .overlay {
                    if p.mime.hasPrefix("video/") {
                        Image(systemName: "play.circle.fill").font(.system(size: 40)).foregroundStyle(.white.opacity(0.9))
                    }
                }
        } else {
        ImageDistante(chemin: chemin, cote: 600, remplir: true) {
            ZStack {
                Theme.surface
                if echec {
                    Button(t("Image non reçue · Réessayer")) { depot.reessayerMedia(p) }
                        .font(Theme.police(12))
                } else {
                    ProgressView()
                }
            }
        }
        .frame(width: 240, height: 240 / ratio)
        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 16))
        .onAppear { depot.demanderMedia(p) }
        }
    }
}

#if DEBUG
/// `-essaiFil vocal`: 4 s of a varying tone (WAV, 16 bits, 16 kHz).
private func sonEssai() -> Data {
    let taux = 16_000, n = taux * 4
    var d = Data()
    func ajouter<T: FixedWidthInteger>(_ v: T) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
    d.append(contentsOf: Array("RIFF".utf8)); ajouter(UInt32(36 + n * 2))
    d.append(contentsOf: Array("WAVEfmt ".utf8)); ajouter(UInt32(16)); ajouter(UInt16(1)); ajouter(UInt16(1))
    ajouter(UInt32(taux)); ajouter(UInt32(taux * 2)); ajouter(UInt16(2)); ajouter(UInt16(16))
    d.append(contentsOf: Array("data".utf8)); ajouter(UInt32(n * 2))
    for i in 0..<n {
        let x = Double(i) / Double(taux)
        let a = 0.2 + 0.8 * abs(sin(x * 2.3))
        ajouter(Int16(a * 12_000 * sin(2 * .pi * 330 * x)))
    }
    return d
}
#endif

/// The system menu, only on a failed send (Réessayer / Supprimer).
private struct MenuEchec<M: View>: ViewModifier {
    let actif: Bool
    @ViewBuilder let menu: () -> M

    func body(content: Content) -> some View {
        if actif { content.contextMenu { menu() } } else { content }
    }
}

/// A bubble row's frame in the thread, read on a long press.
final class CadreBulle {
    var r: CGRect = .zero
}

/// A link preview's card in the bubble (Android's CarteLien): the image, the title, the description, the domain; a tap opens it.
struct CarteLien: View {
    let a: ApercuLien
    let deMoi: Bool
    @Environment(\.openURL) private var ouvrir

    var body: some View {
        let encre: Color = deMoi ? .white : Theme.texteFort
        let pale: Color = deMoi ? .white.opacity(0.75) : Theme.textePale
        VStack(alignment: .leading, spacing: 0) {
            if a.image.hasPrefix("/") || a.image.contains(":/") {
                ImageDistante(chemin: a.image, cote: 520) { Color.clear }
                    .frame(maxWidth: .infinity).frame(height: 140).clipped()
            } else if a.imageUrl.hasPrefix("https://"), let u = URL(string: a.imageUrl) {
                AsyncImage(url: u) { i in i.resizable().scaledToFill() } placeholder: { Color.clear }
                    .frame(maxWidth: .infinity).frame(height: 140).clipped()
            }
            VStack(alignment: .leading, spacing: 2) {
                if !a.titre.isEmpty {
                    Text(a.titre).font(Theme.police(15, .semibold)).foregroundStyle(encre).lineLimit(2)
                }
                if !a.description.isEmpty {
                    Text(a.description).font(Theme.police(13)).foregroundStyle(pale).lineLimit(3)
                }
                Text(a.site.isEmpty ? a.domaine : a.site).font(Theme.police(12)).foregroundStyle(pale).lineLimit(1)
            }
            .padding(.horizontal, 10).padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(maxWidth: 260)
        .background(deMoi ? Color.white.opacity(0.14) : Theme.champ)
        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
        .padding(.top, 4)
        .contentShape(Rectangle())
        .onTapGesture {
            if let u = URL(string: a.url.contains("://") ? a.url : "https://" + a.url) { ouvrir(u) }
        }
    }
}
