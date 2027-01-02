// Jasette iOS — connecting the other services from the phone, through the
// server (PROTOCOLE.md §5.4), like Android's Association.kt, Telegram.kt,
// Discord.kt, Bluesky.kt and Connexion.kt:
// - by QR code or code: WhatsApp (number → code to type, or QR), Signal (QR),
//   Telegram (application, number, code, password, or QR), Discord (QR or token),
//   Bluesky (handle + app password);
// - by a login window (WKWebView, like Android's WebView): Google Messages,
//   Messenger (or Facebook), Instagram, X (+ the X Chat code), Reddit, LinkedIn,
//   Slack, GroupMe and Snapchat (after its risk warning). The cookies the
//   bridge needs are read from the window, then sent in one `login`
//   (`google` for Google), and nothing of them is kept by the app itself
//   (the window's own cookies stay in its web storage, so the service
//   remembers the account, as on Android).
// Nothing starts without a tap.

import CoreImage.CIFilterBuiltins
import SwiftUI
import WebKit

/// Telegram's step (`login_step`): « code » or « password ».
struct EtapeTelegram: Equatable {
    let etape: String
    let via: String
    let indice: String
    let encore: Bool
}

extension Depot {
    /// The QR, the code, Telegram's step and Discord's scan are over (paired, ready, unpaired).
    func finLiaison(_ s: Service) {
        qrs[s.cle] = nil
        codesAssociation[s.cle] = nil
        if s == .telegram { etapeTelegram = nil }
        if s == .discord { qrLuDiscord = nil }
    }

    /// `pair` (QR code: WhatsApp, Signal, Telegram, Discord), on a tap.
    func associerQr(_ s: Service) {
        codesAssociation[s.cle] = nil
        qrs[s.cle] = nil
        if s == .discord { qrLuDiscord = nil }
        connecterService(s, ["cmd": "pair"])
    }

    /// WhatsApp: « Associer avec un numéro de téléphone » (`pair_phone`, then `pair_code`).
    func associerTelephone(_ numero: String) {
        codesAssociation[Service.whatsapp.cle] = nil
        qrs[Service.whatsapp.cle] = nil
        connecterService(.whatsapp, ["cmd": "pair_phone", "number": numero])
    }

    /// The cookies of a login window (`login` with `platform`; Google: `google`).
    func connecterCookies(_ s: Service, _ cookies: [String: String], plateforme: String) {
        if s == .google {
            var c = cookies
            let jeton = c.removeValue(forKey: ModeleFenetre.JETON) ?? ""
            connecterService(s, ["cmd": "google", "cookies": c, "botguard": jeton])
        } else {
            connecterService(s, ["cmd": "login", "cookies": cookies, "platform": plateforme])
        }
    }

    /// Snapchat: only after « J'accepte le risque » was ticked (`accepte_risque`, never added otherwise).
    func connecterSnapchat(_ cookies: [String: String]) {
        connecterService(.snapchat, ["cmd": "login", "accepte_risque": true, "cookies": cookies, "platform": "snapchat"])
    }

    /// « Déconnecter »: `unpair` (the server's bridges), as Android in client mode.
    func deconnecterService(_ s: Service) {
        finLiaison(s)
        commande(s, ["cmd": "unpair"])
        // Messenger and Instagram: the window's session too, or it would close at once on the old account.
        if s == .messenger || s == .instagram {
            FenetreConnexion.oublierSession(s == .instagram ? ["instagram.com"] : ["messenger.com", "facebook.com"])
        }
        // Threads: its own cookies, never Instagram's.
        if s == .threads { FenetreConnexion.oublierSession(["threads.com"]) }
        if s == .tiktok { FenetreConnexion.oublierSession(["tiktok.com"]) }
    }
}

// MARK: - The QR code

/// [texte] as a QR code, black on white (QR readers require it), without smoothing.
struct CodeQR: View {
    let texte: String

    var body: some View {
        Group {
            if let i = CodeQR.image(texte) {
                Image(uiImage: i).interpolation(.none).resizable().scaledToFit()
            } else {
                Color.white
            }
        }
    }

    static func image(_ texte: String) -> UIImage? {
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(texte.utf8)
        f.correctionLevel = "M"
        guard let sortie = f.outputImage,
              let cg = CIContext().createCGImage(sortie, from: sortie.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}

/// The QR step (Android's EtapeQr): what to scan with, the code, renewed by itself.
struct EtapeQR: View {
    @Environment(Depot.self) private var depot
    let service: Service

    var body: some View {
        VStack(spacing: 12) {
            Text(consigne).font(Theme.police(14)).foregroundStyle(Theme.texte).frame(maxWidth: .infinity, alignment: .leading)
            ZStack {
                Color.white
                if let code = depot.qrs[service.cle] {
                    CodeQR(texte: code).padding(14)
                } else {
                    ProgressView().tint(.black)
                }
            }
            .frame(width: 260, height: 260)
            .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 12))
            Text(t("Le code se renouvelle tout seul.")).font(Theme.police(12)).foregroundStyle(Theme.textePale)
        }
        .frame(maxWidth: .infinity)
    }

    private var consigne: String {
        switch service {
        case .signal: return t("Scanne-le avec un autre téléphone qui a Signal (Paramètres → Appareils liés). Les anciens messages ne sont pas récupérés.")
        case .telegram: return t("Scanne-le avec un autre appareil qui a Telegram : Paramètres → Appareils → Connecter un appareil.")
        case .discord: return t("Scanne-le avec un autre appareil qui a Discord : Paramètres → Scanner le code QR.")
        default: return t("Scanne-le avec le téléphone qui a WhatsApp : Appareils connectés → Connecter un appareil.")
        }
    }
}

// MARK: - The sections of CompteServiceView, per service

/// What CompteServiceView shows to connect [service] when it is not connected (and « Déconnecter » when it is).
struct ConnexionService: View {
    @Environment(Depot.self) private var depot
    @Environment(\.openURL) private var ouvrirURL
    let service: Service
    var ajout = false

    /// The chosen way: « qr », « telephone », « jeton », or a login window's platform.
    @State private var mode: String?
    @State private var fenetre: String?
    @State private var numero = "+1"
    @State private var code = ""
    @State private var motDePasse = ""
    @State private var identifiant = ""
    @State private var apiId = ""
    @State private var apiHash = ""
    @State private var deconnecter = false
    @State private var avertissementSnap = false

    private var etat: String? { depot.etats[service.cle] }
    private var associe: Bool { ["ready", "reconnecting", "phone_offline", "connecting"].contains(etat ?? "") }
    private var enCours: Bool { depot.connexionsEnCours.contains(service.cle) }
    /// `-essaiMode`: the login screens shown even if connected (display only).
    private var essaiAffichage: Bool {
        #if DEBUG
        return Essai.valeur("essaiMode") != nil
        #else
        return false
        #endif
    }

    var body: some View {
        Group {
            if !ajout && (associe || etat == "pairing" && mode == nil) && !essaiAffichage {
                Section {
                    Button(t("Déconnecter"), role: .destructive) { deconnecter = true }
                }
            } else {
                switch service {
                case .whatsapp: whatsapp
                case .signal: signal
                case .telegram: telegram
                case .discord: discord
                case .bluesky: bluesky
                case .google: boutonsFenetre([(t("Se connecter"), "google")])
                case .messenger: boutonsFenetre([(t("Avec Messenger"), "messenger"), (t("Avec Facebook"), "facebook")])
                case .instagram: boutonsFenetre([(t("Se connecter"), "instagram")])
                case .threads: avecAvis("Meta peut limiter ou bloquer le compte Threads, et le compte Instagram lié. À vos risques.", "threads")
                case .x: boutonsFenetre([(t("Se connecter"), "x")])
                case .reddit: boutonsFenetre([(t("Se connecter"), "reddit")])
                // TikTok (experimental): the risk said first.
                case .tiktok: avecAvis("TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À tes risques.", "tiktok")
                case .linkedin: boutonsFenetre([(t("Se connecter"), "linkedin")])
                case .slack: boutonsFenetre([(t("Se connecter"), "slack")])
                case .groupme: boutonsFenetre([(t("Se connecter"), "groupme")])
                case .snapchat: snapchat
                default: EmptyView()
                }
            }
        }
        .confirmationDialog(t("Déconnecter %s ?").replacingOccurrences(of: "%s", with: service.titre), isPresented: $deconnecter,
                            titleVisibility: .visible) {
            Button(t("Déconnecter"), role: .destructive) { depot.deconnecterService(service) }
            Button(t("Annuler"), role: .cancel) {}
        }
        .fullScreenCover(item: Binding(get: { fenetre.map { FenetreChoisie(plateforme: $0) } }, set: { fenetre = $0?.plateforme })) { f in
            FenetreConnexion(service: service, plateforme: f.plateforme, autreCompte: ajout, cible: depot.cibleConnexion[service.cle]) { fenetre = nil }
                .environment(depot)
        }
        .sheet(isPresented: $avertissementSnap) {
            AvertissementSnapchat {
                avertissementSnap = false
                fenetre = "snapchat"
            }
        }
        .onChange(of: etat) { _, e in if e == "ready" { mode = nil } }
        #if DEBUG
        // `-essaiMode qr|telephone|code|avertissement`: the screen only, with a local example code (nothing sent).
        .task {
            switch Essai.valeur("essaiMode") {
            case "qr"?: mode = "qr"; depot.qrs[service.cle] = "https://jasette.net/essai-affichage-seulement"
            case "telephone"?: mode = "telephone"
            case "code"?: mode = "telephone"; depot.codesAssociation[service.cle] = "ABCD-1234"
            case "avertissement"?: avertissementSnap = true
            default: break
            }
        }
        #endif
    }

    private func vide(_ s: String) -> Bool { s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private func net(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// The risk first, then the window's button (Threads, TikTok).
    @ViewBuilder private func avecAvis(_ avis: String, _ plateforme: String) -> some View {
        Section { Text(t(avis)).font(Theme.police(13)).foregroundStyle(Theme.textePale) }
        boutonsFenetre([(t("Se connecter"), plateforme)])
    }

    private func boutonsFenetre(_ l: [(String, String)]) -> some View {
        Section {
            ForEach(l, id: \.1) { titre, plateforme in
                Button(titre) { fenetre = plateforme }.disabled(enCours)
            }
            if enCours { HStack { ProgressView().controlSize(.small); Text(t("Connexion…")).foregroundStyle(Theme.textePale) } }
        } footer: {
            Text(t("Une page de connexion s'ouvre : connecte-toi au service toi-même. Jasette ne voit pas ton mot de passe ; il ne garde que la session, sur ton serveur."))
        }
    }

    // MARK: WhatsApp and Signal

    @ViewBuilder private var whatsapp: some View {
        if mode == "qr" {
            Section {
                EtapeQR(service: .whatsapp)
                Button(t("Associer plutôt avec un numéro de téléphone")) { mode = "telephone" }
            }
        } else if mode == "telephone" {
            Section(t("Associer avec un numéro de téléphone")) {
                if let c = depot.codesAssociation[service.cle] {
                    Text(t("Dans WhatsApp : Appareils connectés → Connecter un appareil → Associer avec un numéro de téléphone"))
                        .font(Theme.police(14)).foregroundStyle(Theme.texte)
                    HStack {
                        Text(c).font(.system(size: 30, weight: .bold, design: .monospaced)).foregroundStyle(Theme.texteFort)
                            .textSelection(.enabled)
                        Spacer()
                        Button(t("Copier")) { UIPasteboard.general.string = c.replacingOccurrences(of: "-", with: "") }
                    }
                    Text(t("Puis tape ce code. Le code expire après quelques minutes.")).font(Theme.police(13)).foregroundStyle(Theme.textePale)
                    Button(t("Changer de numéro")) { depot.finLiaison(.whatsapp) }
                } else {
                    Text(t("Entre le numéro du compte WhatsApp, avec l'indicatif du pays. WhatsApp te donnera un code à taper sur ce téléphone-là."))
                        .font(Theme.police(14)).foregroundStyle(Theme.texte)
                    TextField(t("+1 514 555 1234"), text: $numero).keyboardType(.phonePad)
                    let chiffres = numero.filter(\.isNumber).count
                    bouton(t("Obtenir le code"), actif: net(numero).hasPrefix("+") && (8...15).contains(chiffres)) {
                        depot.associerTelephone("+" + numero.filter(\.isNumber))
                    }
                }
            }
            Section { Button(t("Afficher plutôt un code QR (pour un autre appareil)")) { mode = "qr"; depot.associerQr(.whatsapp) } }
        } else {
            Section {
                Button(t("Avec un numéro de téléphone")) { mode = "telephone" }
                Button(t("Code QR")) { mode = "qr"; depot.associerQr(.whatsapp) }
            }
        }
    }

    @ViewBuilder private var signal: some View {
        Section {
            if mode == "qr" {
                EtapeQR(service: .signal)
            } else {
                Button(t("Lier avec un code QR")) { mode = "qr"; depot.associerQr(.signal) }
            }
        }
    }

    // MARK: Telegram

    @ViewBuilder private var telegram: some View {
        if depot.apiTelegram != true {
            Section(t("Application Telegram")) {
                Text(t("Telegram demande à chaque application son propre identifiant. Crée le tien, gratuitement : connecte-toi sur my.telegram.org avec ton numéro, ouvre « API development tools », remplis le formulaire (nom et nom court au choix), puis copie ici l'api_id et l'api_hash. Ils restent sur ce téléphone."))
                    .font(Theme.police(13)).foregroundStyle(Theme.texte)
                Button(t("Ouvrir my.telegram.org")) { if let u = URL(string: "https://my.telegram.org") { ouvrirURL(u) } }
                TextField(t("api_id"), text: $apiId).keyboardType(.numberPad)
                TextField(t("api_hash"), text: $apiHash).textInputAutocapitalization(.never).autocorrectionDisabled()
                let idOk = !apiId.isEmpty && apiId.count <= 12 && apiId.allSatisfy(\.isNumber)
                let hashOk = apiHash.count == 32 && apiHash.lowercased().allSatisfy { $0.isNumber || ("a"..."f").contains($0) }
                bouton(t("Enregistrer"), actif: idOk && hashOk) {
                    depot.connecterService(.telegram, ["cmd": "api", "api_id": net(apiId), "api_hash": net(apiHash).lowercased()])
                    apiHash = ""
                }
            }
        } else if let e = depot.etapeTelegram, e.etape == "code" {
            Section {
                Text(t("Entre le code que Telegram vient d'envoyer dans l'app Telegram (sur un autre appareil connecté), ou par SMS."))
                    .font(Theme.police(14)).foregroundStyle(Theme.texte)
                TextField(t("Code"), text: $code).keyboardType(.numberPad).textContentType(.oneTimeCode)
                bouton(t("Continuer"), actif: !vide(code)) {
                    depot.connecterService(.telegram, ["cmd": "login_code", "code": net(code)])
                    code = ""
                }
                Button(t("Recommencer")) { depot.finLiaison(.telegram) }.foregroundStyle(Theme.textePale)
            }
        } else if let e = depot.etapeTelegram, e.etape == "password" {
            Section {
                Text(t("Ce compte est protégé par un mot de passe (vérification en deux étapes).")).font(Theme.police(14)).foregroundStyle(Theme.texte)
                if !e.indice.isEmpty { Text("\(t("Indice :")) \(e.indice)").font(Theme.police(13)).foregroundStyle(Theme.textePale) }
                SecureField(t("Mot de passe"), text: $motDePasse)
                bouton(t("Continuer"), actif: !motDePasse.isEmpty) {
                    depot.connecterService(.telegram, ["cmd": "login_password", "password": motDePasse])
                    motDePasse = ""
                }
                Button(t("Recommencer")) { depot.finLiaison(.telegram) }.foregroundStyle(Theme.textePale)
            }
        } else if mode == "qr" {
            Section {
                EtapeQR(service: .telegram)
                Button(t("Se connecter plutôt avec mon numéro")) {
                    mode = nil
                    depot.finLiaison(.telegram)
                }
            }
        } else {
            Section {
                Text(t("Entre ton numéro Telegram, avec l'indicatif du pays : Telegram t'enverra un code."))
                    .font(Theme.police(14)).foregroundStyle(Theme.texte)
                TextField(t("+1 514 555 1234"), text: $numero).keyboardType(.phonePad)
                bouton(t("Recevoir un code"), actif: net(numero).hasPrefix("+") && numero.filter(\.isNumber).count >= 8) {
                    depot.connecterService(.telegram, ["cmd": "login", "number": "+" + numero.filter(\.isNumber)])
                }
                Button(t("Se connecter plutôt avec un code QR")) { mode = "qr"; depot.associerQr(.telegram) }
            }
        }
    }

    // MARK: Discord and Bluesky

    @ViewBuilder private var discord: some View {
        Section {
            Text(t("Scanne le code QR avec Discord sur un autre appareil, puis confirme. Aucune adresse de serveur à saisir. Retrouve tes messages privés dans Conversations et les salons accessibles dans Groupes."))
                .font(Theme.police(14)).foregroundStyle(Theme.texte)
            Text(t("Discord n'autorise pas officiellement les clients tiers : utilise Jasette à tes risques. Jasette n'agit que sur tes actions."))
                .font(Theme.police(13)).foregroundStyle(Theme.averti)
            if mode == "qr" {
                if depot.qrLuDiscord != nil {
                    Text(t("Code lu. Confirme la connexion sur l'autre appareil, dans Discord.")).font(Theme.police(14)).foregroundStyle(Theme.succes)
                } else {
                    EtapeQR(service: .discord)
                }
                Button(t("Recommencer")) { depot.associerQr(.discord) }
            } else {
                Button(t("Se connecter avec un code QR")) { mode = "qr"; depot.associerQr(.discord) }
            }
        }
        Section {
            SecureField(t("Jeton Discord"), text: $code).textInputAutocapitalization(.never).autocorrectionDisabled()
            bouton(t("Se connecter"), actif: !vide(code) && !net(code).hasPrefix("Bot ")) {
                depot.connecterService(.discord, ["cmd": "login", "token": net(code)])
                code = ""
            }
        } footer: {
            Text(t("Option avancée pour un jeton de session déjà disponible. Discord ne fournit pas de jeton personnel dans ses réglages. Ce secret donne accès au compte. Ne le partagez jamais. Les jetons de bot ne sont pas compatibles."))
        }
    }

    @ViewBuilder private var bluesky: some View {
        Section {
            Text(t("Jasette lit et envoie tes messages privés Bluesky. Il lui faut un mot de passe d'app qui a accès aux messages : dans Bluesky, Réglages → Confidentialité et sécurité → Mots de passe d'app → Ajouter, en cochant « Autoriser l'accès à vos messages privés ». Ton vrai mot de passe n'est jamais demandé."))
                .font(Theme.police(13)).foregroundStyle(Theme.texte)
            Button(t("Ouvrir les mots de passe d'app")) {
                if let u = URL(string: "https://bsky.app/settings/app-passwords") { ouvrirURL(u) }
            }
            TextField(t("Nom d'utilisateur ou courriel"), text: $identifiant, prompt: Text(t("nom.bsky.social")))
                .textInputAutocapitalization(.never).autocorrectionDisabled().keyboardType(.emailAddress)
            SecureField(t("Mot de passe d'app"), text: $motDePasse, prompt: Text(t("xxxx-xxxx-xxxx-xxxx")))
            bouton(t("Se connecter"), actif: !vide(identifiant) && !motDePasse.isEmpty) {
                depot.connecterService(.bluesky, ["cmd": "login", "number": net(identifiant), "password": net(motDePasse)])
                motDePasse = ""
            }
        }
    }

    // MARK: Snapchat

    @ViewBuilder private var snapchat: some View {
        Section {
            if let b = depot.blocageSnap { Text(b.ligne).font(Theme.police(13)).foregroundStyle(Theme.danger) }
            Button(depot.blocageSnap != nil ? t("Se reconnecter") : t("Se connecter")) { avertissementSnap = true }.disabled(enCours)
        } footer: {
            Text(t("Connexion sur web.snapchat.com, après un avertissement : Snapchat est expérimental dans Jasette."))
        }
    }

    private func bouton(_ titre: String, actif: Bool, _ action: @escaping () -> Void) -> some View {
        Button {
            action()
        } label: {
            HStack {
                Text(titre)
                if enCours {
                    Spacer()
                    ProgressView().controlSize(.small)
                }
            }
        }
        .disabled(!actif || enCours)
    }
}

private struct FenetreChoisie: Identifiable {
    let plateforme: String
    var id: String { plateforme }
}

/// Snapchat's warning (the desktop's): unticked box, « Continuer » only once ticked.
struct AvertissementSnapchat: View {
    @Environment(\.dismiss) private var fermer
    let continuer: () -> Void
    @State private var coche = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    HStack(spacing: 10) {
                        Image(Service.snapchat.logo).resizable().frame(width: 36, height: 36)
                            .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 9))
                        Text(t("Snapchat (expérimental)")).font(Theme.police(18, .bold)).foregroundStyle(Theme.texteFort)
                        BadgeExperimental()
                    }
                    Text(t("Jasette n'est pas une application officielle de Snapchat. Les conditions d'utilisation de Snap interdisent les clients tiers : votre compte peut être limité, verrouillé temporairement ou banni. Utilisez de préférence un compte de test. Jasette ne voit jamais votre mot de passe : vous vous connectez vous-même sur web.snapchat.com. Les médias reçus, les snaps et les stories ne sont pas pris en charge. Si Snapchat refuse l'accès, Jasette s'arrête et ne réessaie jamais tout seul."))
                        .font(Theme.police(14)).foregroundStyle(Theme.texte)
                    Button { coche.toggle() } label: {
                        HStack(spacing: 10) {
                            Image(systemName: coche ? "checkmark.square.fill" : "square").font(.system(size: 22))
                                .foregroundStyle(coche ? Theme.accent : Theme.textePale)
                            Text(t("J'accepte le risque")).font(Theme.police(15, .semibold)).foregroundStyle(Theme.texteFort)
                        }
                    }
                    .buttonStyle(.plain)
                    Button(t("Continuer")) { continuer() }
                        .buttonStyle(.borderedProminent)
                        .disabled(!coche)
                }
                .padding(20)
            }
            .background(FondTheme().ignoresSafeArea())
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(t("Annuler")) { fermer() } }
            }
        }
        .preferredColorScheme(Theme.schema)
    }
}

// MARK: - The login window (WKWebView)

/**
 * The same pages and the same cookies as Android's Connexion.kt (and the
 * desktop login windows): the window checks every 2 seconds (and at each
 * page) whether the session exists, then sends the cookies and closes.
 */
struct FenetreConnexion: View {
    @Environment(Depot.self) private var depot
    let service: Service
    let plateforme: String
    var autreCompte = false
    var cible: String? = nil
    let fini: () -> Void

    @State private var modele = ModeleFenetre()
    /// X: once the cookies are read, the window gives way to the X Chat code.
    @State private var cookiesX: [String: String]?
    @State private var codeX = ""

    var body: some View {
        NavigationStack {
            Group {
                if cookiesX != nil {
                    codeXChat
                } else {
                    VStack(spacing: 0) {
                        if !modele.manquants.isEmpty {
                            Text(t("Connecté, mais il manque encore : %s. Ouvre ta boîte de messages dans la page, ou réessaie.")
                                .replacingOccurrences(of: "%s", with: modele.manquants.joined(separator: ", ")))
                                .font(Theme.police(13)).foregroundStyle(Theme.danger)
                                .frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 16).padding(.vertical, 8)
                        }
                        if service == .slack {
                            Text(modele.avisSlack ?? (modele.equipes.isEmpty
                                ? t("Connecte-toi à Slack. Tu peux ouvrir plusieurs espaces de travail, puis touche « Terminer ».")
                                : modele.equipes.map { e in [e["name"], e["domain"], e["id"]].compactMap { $0 as? String }.first { !$0.isEmpty } ?? "" }
                                    .joined(separator: ", ")))
                                .font(Theme.police(13)).foregroundStyle(modele.avisSlack != nil ? Theme.danger : Theme.texte)
                                .frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 16).padding(.vertical, 8)
                        }
                        VueWeb(modele: modele, autreCompte: autreCompte, depart: Pages.depart(service, plateforme), agent: Pages.agent(service))
                    }
                }
            }
            .background(FondTheme().ignoresSafeArea())
            .navigationTitle(titre)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button { fini() } label: { Image(systemName: "xmark") }.accessibilityLabel(t("Fermer"))
                }
                if service == .slack && cookiesX == nil {
                    ToolbarItem(placement: .confirmationAction) {
                        Button(modele.equipes.count <= 1 ? t("Terminer") : t("Terminer (%d espaces)").replacingOccurrences(of: "%d", with: "\(modele.equipes.count)")) {
                            modele.terminerSlack()
                        }
                        .disabled(modele.equipes.isEmpty)
                    }
                }
            }
        }
        .preferredColorScheme(Theme.schema)
        .onAppear {
            depot.cibleConnexion[service.cle] = cible
            modele.service = service
            modele.plateforme = plateforme
            modele.envoyer = { c in
                if service == .x {
                    cookiesX = c
                    return
                }
                depot.cibleConnexion[service.cle] = cible
                if service == .snapchat {
                    depot.connecterSnapchat(c)
                } else {
                    depot.connecterCookies(service, c, plateforme: plateforme)
                }
                fini()
            }
        }
    }

    private var titre: String {
        if cookiesX != nil { return t("Code d'accès X Chat") }
        switch service {
        case .google: return t("Connexion à Google")
        case .messenger: return plateforme == "facebook" ? t("Connexion à Facebook") : t("Connexion à Messenger")
        case .instagram: return t("Connexion à Instagram")
        case .threads: return t("Connexion à Threads")
        case .x: return t("Connexion à X")
        case .reddit: return t("Connexion à Reddit")
        case .tiktok: return t("Connexion à TikTok")
        case .linkedin: return t("Connexion à LinkedIn")
        case .slack: return t("Connexion à Slack")
        case .groupme: return t("Connexion à GroupMe")
        case .snapchat: return t("Connexion à Snapchat")
        default: return service.titre
        }
    }

    /// X, second step: the X Chat code (4 digits) sent with the cookies in a single `login` (one try).
    private var codeXChat: some View {
        Form {
            Section {
                Text(t("X chiffre tes messages privés. Pour que Jasette puisse les lire, entre le code d'accès (4 chiffres) choisi dans X Chat. Jasette ne le garde pas."))
                    .font(Theme.police(14)).foregroundStyle(Theme.texte)
                Text(t("X verrouille X Chat après quelques codes faux.")).font(Theme.police(14, .semibold)).foregroundStyle(Theme.danger)
                SecureField(t("Code d'accès"), text: Binding(get: { codeX }, set: { codeX = String($0.filter(\.isNumber).prefix(4)) }))
                    .keyboardType(.numberPad)
                Button(t("Continuer")) {
                    if let c = cookiesX { depot.connecterService(.x, ["cmd": "login", "cookies": c, "pin": codeX]) }
                    fini()
                }
                .disabled(codeX.count != 4)
            } footer: {
                Text(t("Pas encore de code ? Active d'abord X Chat dans l'application X ou sur x.com/messages."))
            }
        }
        .scrollContentBackground(.hidden)
    }
}

/// The pages, cookies and user agents (Android's `Pages`).
enum Pages {
    static let AGENT_GOOGLE = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
    static let AGENT_META = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
    /// Snapchat: a desktop Safari (the window is WebKit, like the desktop's « safari » choice).
    static let AGENT_SAFARI = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15"

    static func agent(_ s: Service) -> String {
        switch s {
        case .google, .slack, .groupme: return AGENT_GOOGLE
        case .snapchat: return AGENT_SAFARI
        default: return AGENT_META
        }
    }

    static func depart(_ s: Service, _ plateforme: String) -> URL {
        let u: String
        switch s {
        case .google: u = "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config"
        case .x: u = "https://x.com/i/flow/login"
        case .reddit: u = "https://www.reddit.com/login/"
        case .tiktok: u = "https://www.tiktok.com/login"
        case .threads: u = "https://www.threads.com/login"
        case .linkedin: u = "https://www.linkedin.com/login"
        case .slack: u = "https://app.slack.com/"
        case .groupme: u = "https://web.groupme.com/"
        case .snapchat: u = "https://web.snapchat.com/"
        case .instagram: u = "https://www.instagram.com/direct/inbox/"
        default: u = plateforme == "facebook" ? "https://www.facebook.com/messages/" : "https://www.messenger.com/?no_redirect=true"
        }
        return URL(string: u)!
    }

    static let GOOGLE_VOULUS: Set<String> = ["SID", "HSID", "SSID", "APISID", "SAPISID", "OSID", "__Secure-1PSIDTS"]
    static let GOOGLE_REQUIS: Set<String> = ["SID", "HSID", "SSID", "APISID", "SAPISID", "OSID"]
    static let GOOGLE_DOMAINES = ["messages.google.com", "www.google.com", "accounts.google.com"]

    static let META_DOMAINES: [String: [String]] = [
        "messenger": ["www.messenger.com", "messenger.com", "www.facebook.com"],
        "facebook": ["www.facebook.com", "facebook.com", "www.messenger.com"],
        "instagram": ["www.instagram.com", "instagram.com"],
    ]
    static let META_VOULUS: Set<String> = ["c_user", "xs", "datr", "fr", "sb", "wd", "dpr", "presence",
                                           "sessionid", "csrftoken", "ds_user_id", "mid", "ig_did", "rur", "shbid", "shbts"]
    static let META_REQUIS: [String: Set<String>] = [
        "messenger": ["c_user", "xs", "datr"], "facebook": ["c_user", "xs", "datr"], "instagram": ["sessionid", "csrftoken", "ds_user_id"],
    ]

    static let X_DOMAINES = ["x.com", "twitter.com", "api.x.com"]
    static let X_REQUIS: Set<String> = ["auth_token", "ct0"]
    static let X_VOULUS: Set<String> = X_REQUIS.union(["twid", "kdt", "att", "guest_id", "guest_id_ads", "guest_id_marketing",
                                                       "personalization_id", "lang", "dnt", "d_prefs", "__cf_bm", "gt"])

    static let REDDIT_CHAT = "https://www.reddit.com/chat/"
    static let REDDIT_DOMAINES = ["www.reddit.com", "reddit.com", "chat.reddit.com"]
    static let REDDIT_VOULUS: Set<String> = ["reddit_session", "csrf_token", "token_v2", "loid", "session_tracker", "edgebucket", "rdt", "csv"]

    static let LINKEDIN_DOMAINES = ["www.linkedin.com", "linkedin.com"]
    static let LINKEDIN_REQUIS: Set<String> = ["li_at", "JSESSIONID"]
    static let LINKEDIN_VOULUS: Set<String> = LINKEDIN_REQUIS.union([
        "bcookie", "bscookie", "lidc", "li_mc", "liap", "li_rm", "lang", "li_theme", "li_theme_set",
        "timezone", "li_sugr", "UserMatchHistory", "AnalyticsSyncHistory", "lms_ads", "lms_analytics", "fptctx2", "__cf_bm"])
    static func linkedinConnecte(_ url: String) -> Bool {
        var chemin: String
        if url.hasPrefix("https://www.linkedin.com/") { chemin = String(url.dropFirst("https://www.linkedin.com".count)) }
        else if url.hasPrefix("https://linkedin.com/") { chemin = String(url.dropFirst("https://linkedin.com".count)) }
        else { return false }
        if chemin.isEmpty { chemin = "/" }
        return !["/login", "/checkpoint", "/uas/", "/authwall", "/signup"].contains { chemin.hasPrefix($0) }
    }

    /// TikTok: the same page and cookies as connexion/jasette-connexion-tiktok.py.
    static let TIKTOK_DOMAINES = ["www.tiktok.com", "tiktok.com"]
    static let TIKTOK_VOULUS: Set<String> = [
        "sessionid", "sessionid_ss", "sid_tt", "sid_guard", "uid_tt", "uid_tt_ss", "sid_ucp_v1", "ssid_ucp_v1", "tt_session_tlb_tag",
        "ttwid", "msToken", "odin_tt", "tt_csrf_token", "tt_chain_token", "s_v_web_id", "cmpl_token", "multi_sids",
        "passport_csrf_token", "passport_csrf_token_default", "passport_auth_status", "passport_auth_status_ss",
        "store-idc", "store-country-code", "store-country-code-src", "tt-target-idc", "tt-target-idc-sign"]
    /// How long to wait, once logged in, for the page and its « web id » before doing without.
    static let TIKTOK_PATIENCE: TimeInterval = 12
    /// What the page knows about this browser (the website's own start-up data), as on desktop.
    static let TIKTOK_PORTRAIT = """
    (() => {
      const r = { langue: navigator.language || "" };
      try { r.fuseau = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) {}
      try {
        const d = JSON.parse(document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__").textContent);
        const c = d["__DEFAULT_SCOPE__"]["webapp.app-context"];
        r.wid = String(c.wid || ""); r.region = String(c.region || "");
      } catch (e) {}
      return JSON.stringify(r);
    })()
    """
    static func estTiktok(_ url: String) -> Bool { url.hasPrefix("https://www.tiktok.com/") || url.hasPrefix("https://tiktok.com/") }
    static func tiktokConnecte(_ url: String) -> Bool {
        guard estTiktok(url), let chemin = URL(string: url)?.path else { return false }
        return !["/login", "/signup"].contains { chemin.hasPrefix($0) }
    }

    /// Threads: the same page and cookies as connexion/jasette-connexion-threads.py: threads.com's
    /// only, never instagram.com's, even when the login goes through Instagram's page.
    static let THREADS_DOMAINES = ["www.threads.com"]
    static let THREADS_REQUIS: Set<String> = ["sessionid", "csrftoken", "ds_user_id"]
    static let THREADS_VOULUS: Set<String> = THREADS_REQUIS.union(["mid", "ig_did", "rur", "datr", "ig_nrcb", "ps_l", "ps_n", "wd", "dpr"])
    static func threadsConnecte(_ url: String) -> Bool {
        guard let u = URL(string: url), u.scheme == "https", ["www.threads.com", "threads.com"].contains(u.host?.lowercased() ?? "") else { return false }
        return !["/login", "/challenge", "/checkpoint", "/accounts", "/auth_platform", "/consent", "/oauth", "/signup", "/two_factor"]
            .contains { u.path == $0 || u.path.hasPrefix($0 + "/") }
    }

    static let SLACK_DOMAINES = ["app.slack.com", "slack.com"]
    static let SLACK_EQUIPES = """
    (() => {
      try {
        const c = JSON.parse(localStorage.getItem("localConfig_v2") || "{}");
        const l = [];
        for (const [id, t] of Object.entries(c.teams || {})) {
          if (!t || typeof t.token !== "string" || !t.token.startsWith("xoxc-")) continue;
          l.push({id: t.id || id, token: t.token, name: t.name || "", domain: t.domain || "", url: t.url || ""});
        }
        return JSON.stringify(l);
      } catch (e) {
        return "[]";
      }
    })()
    """
    static let GROUPME_JETON = """
    (() => {
      try {
        return localStorage.getItem("access_token") || sessionStorage.getItem("access_token") || "";
      } catch (e) {
        return "";
      }
    })()
    """

    static let SNAP_DOMAINES = ["accounts.snapchat.com", "web.snapchat.com", "www.snapchat.com", "snapchat.com"]
    static let SNAP_SESSION = "__Host-sc-a-auth-session"
    static func snapFini(_ url: String) -> Bool {
        guard let u = URL(string: url), u.scheme == "https", let h = u.host?.lowercased() else { return false }
        if h == "accounts.snapchat.com" { return false }
        if h == "web.snapchat.com" { return true }
        return (h == "www.snapchat.com" || h == "snapchat.com") && u.path.hasPrefix("/web")
    }

    /// Instagram's account id, at the start of its session cookie (« 123%3Aabc… »), or nil.
    static func idDeSessionInstagram(_ sessionid: String?) -> String? {
        guard let brut = sessionid?.trimmingCharacters(in: CharacterSet(charactersIn: "\" ")) else { return nil }
        let decode = brut.removingPercentEncoding ?? brut
        let id = decode.split(separator: ":", maxSplits: 1).first.map(String.init) ?? ""
        return !id.isEmpty && id.count <= 20 && id.allSatisfy(\.isNumber) ? id : nil
    }
}

/// Does [c] apply to [hote] (its domain, or a parent domain)?
private func pour(_ c: HTTPCookie, _ hote: String) -> Bool {
    let d = c.domain.lowercased()
    let nu = d.hasPrefix(".") ? String(d.dropFirst()) : d
    return hote == nu || hote.hasSuffix("." + nu)
}

/// The wanted cookies for these hosts (the first found wins, as on Android).
private func choisirCookies(_ tous: [HTTPCookie], _ hotes: [String], _ voulus: Set<String>?) -> [String: String] {
    var r: [String: String] = [:]
    for h in hotes {
        for c in tous where pour(c, h) && (voulus?.contains(c.name) ?? true) && r[c.name] == nil && !c.value.isEmpty {
            r[c.name] = c.value
        }
    }
    return r
}

extension FenetreConnexion {
    /// Forgets the window's session for these domains (a new sign-in starts from the login page).
    static func oublierSession(_ domaines: [String]) {
        let store = WKWebsiteDataStore.default().httpCookieStore
        store.getAllCookies { l in
            for c in l where domaines.contains(where: { pour(c, $0) || c.domain.lowercased().hasSuffix($0) }) {
                store.delete(c)
            }
        }
    }
}

/// The window's checks (Android's `verifier`), on the main actor.
@MainActor @Observable
final class ModeleFenetre {
    @ObservationIgnored var service: Service = .google
    @ObservationIgnored var plateforme = ""
    @ObservationIgnored var envoyer: ([String: String]) -> Void = { _ in }
    @ObservationIgnored weak var vue: WKWebView?
    @ObservationIgnored private var fini = false
    @ObservationIgnored private var chatOuvert = false
    @ObservationIgnored var chatCharge = false
    @ObservationIgnored private var arriveeSnap: Date?
    // TikTok: what the page said about this browser, the session there at opening, the login's time.
    @ObservationIgnored private var portrait: [String: String] = [:]
    @ObservationIgnored private var ancienneTiktok: String?
    @ObservationIgnored private var arriveeTiktok: Date?
    @ObservationIgnored private var arriveeGoogle: Date?
    @ObservationIgnored private var tic: Timer?
    var manquants: [String] = []
    var equipes: [[String: Any]] = []
    var avisSlack: String?

    func demarrer() {
        tic?.invalidate()
        tic = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.verifier() }
        }
    }

    func arreter() {
        tic?.invalidate()
        tic = nil
    }

    private func cookies(_ f: @escaping ([HTTPCookie]) -> Void) {
        vue?.configuration.websiteDataStore.httpCookieStore.getAllCookies { l in
            DispatchQueue.main.async { f(l) }
        }
    }

    private func terminer(_ c: [String: String]) {
        guard !fini else { return }
        fini = true
        arreter()
        envoyer(c)
    }

    /// The token Google may ask for at pairing (pont/botguard.go), among the cookies until `connecterCookies`.
    static let JETON = "jasette_botguard"
    private static let botguardJs: String = {
        guard let u = Bundle.main.url(forResource: "botguard", withExtension: "js") else { return "" }
        return (try? String(contentsOf: u, encoding: .utf8)) ?? ""
    }()

    /// Made by the page (botguard.js), awaited 15 seconds at most; the timer checks again.
    private func terminerGoogle(_ c: [String: String]) {
        if arriveeGoogle == nil { arriveeGoogle = Date() }
        let trop = Date().timeIntervalSince(arriveeGoogle!) >= 15
        guard let vue, !Self.botguardJs.isEmpty, !trop else { terminer(c); return }
        vue.evaluateJavaScript(Self.botguardJs + "\nwindow.__jasetteBotguard") { [weak self] r, _ in
            guard let self, let jeton = r as? String, !jeton.isEmpty else { return }
            var x = c
            x[Self.JETON] = jeton
            self.terminer(x)
        }
    }

    func terminerSlack() {
        guard !fini, !equipes.isEmpty else { return }
        cookies { [self] l in
            let c = choisirCookies(l, Pages.SLACK_DOMAINES, ["d", "d-s"])
            guard c["d"] != nil else {
                avisSlack = t("Session Slack pas encore prête : réessaie dans un instant.")
                return
            }
            var x = c
            if let d = try? JSONSerialization.data(withJSONObject: equipes), let s = String(data: d, encoding: .utf8) { x["jasette_equipes"] = s }
            x["jasette_user_agent"] = Pages.AGENT_GOOGLE
            terminer(x)
        }
    }

    private func verifierTiktok(_ c: [String: String]) {
        if ancienneTiktok == nil { ancienneTiktok = c["sessionid"] ?? "" }
        guard let session = c["sessionid"] else { return }
        // Still on the login page with an old session: TikTok wants a new login.
        let connecte = Pages.tiktokConnecte(vue?.url?.absoluteString ?? "")
        guard connecte || session != ancienneTiktok else { return }
        if arriveeTiktok == nil { arriveeTiktok = Date() }
        let pret = connecte && portrait["jasette_wid"] != nil
        guard pret || Date().timeIntervalSince(arriveeTiktok!) >= Pages.TIKTOK_PATIENCE else { return }
        terminer(c.merging(portrait) { a, _ in a }.merging(["jasette_user_agent": Pages.AGENT_META]) { _, b in b })
    }

    func verifier() {
        guard !fini, let vue, let url = vue.url?.absoluteString else { return }
        switch service {
        case .slack:
            guard url.hasPrefix("https://app.slack.com/") || url.range(of: "^https://[a-z0-9-]+\\.slack\\.com/", options: .regularExpression) != nil else { return }
            vue.evaluateJavaScript(Pages.SLACK_EQUIPES) { [weak self] r, _ in
                MainActor.assumeIsolated {
                    guard let self, let s = r as? String, let d = s.data(using: .utf8),
                          let lues = (try? JSONSerialization.jsonObject(with: d)) as? [[String: Any]] else { return }
                    var l = self.equipes
                    for e in lues {
                        guard let id = e["id"] as? String, id.range(of: "^[TE][A-Z0-9]{1,30}$", options: .regularExpression) != nil,
                              let jeton = e["token"] as? String, jeton.hasPrefix("xoxc-"),
                              !jeton.contains(where: { " \r\n&;".contains($0) }) else { continue }
                        var o: [String: Any] = ["id": id, "token": jeton, "name": String((e["name"] as? String ?? "").prefix(200)),
                                                "url": String((e["url"] as? String ?? "").prefix(300))]
                        let dom = (e["domain"] as? String ?? "").lowercased()
                        o["domain"] = dom.range(of: "^[a-z0-9][a-z0-9-]{0,62}$", options: .regularExpression) != nil ? dom : ""
                        if let i = l.firstIndex(where: { $0["id"] as? String == id }) { l[i] = o } else { l.append(o) }
                    }
                    if l.count != self.equipes.count || !l.elementsEqual(self.equipes, by: { ($0["token"] as? String) == ($1["token"] as? String) }) {
                        self.equipes = l
                    }
                }
            }
        case .groupme:
            guard url.range(of: "^https://([a-z0-9-]+\\.)?groupme\\.com/", options: .regularExpression) != nil else { return }
            vue.evaluateJavaScript(Pages.GROUPME_JETON) { [weak self] r, _ in
                MainActor.assumeIsolated {
                    guard let self, let j = r as? String, j.range(of: "^[A-Za-z0-9_-]{20,200}$", options: .regularExpression) != nil else { return }
                    self.terminer(["token": j])
                }
            }
        case .linkedin:
            guard Pages.linkedinConnecte(url) else { return }
            cookies { [self] l in
                var c = choisirCookies(l, Pages.LINKEDIN_DOMAINES, Pages.LINKEDIN_VOULUS)
                guard Pages.LINKEDIN_REQUIS.isSubset(of: Set(c.keys)) else { return }
                c["jasette_user_agent"] = Pages.AGENT_META
                terminer(c)
            }
        case .tiktok:
            guard Pages.estTiktok(url) else { return }
            // The « web id » is already there on the login page; the next one may not have it.
            vue.evaluateJavaScript(Pages.TIKTOK_PORTRAIT) { [weak self] r, _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    if let s = r as? String, let d = s.data(using: .utf8), let lu = (try? JSONSerialization.jsonObject(with: d)) as? [String: Any] {
                        for cle in ["wid", "region", "langue", "fuseau"] {
                            if let v = lu[cle] as? String, !v.isEmpty { self.portrait["jasette_" + cle] = String(v.prefix(100)) }
                        }
                    }
                    self.cookies { l in self.verifierTiktok(choisirCookies(l, Pages.TIKTOK_DOMAINES, Pages.TIKTOK_VOULUS)) }
                }
            }
        case .threads:
            guard Pages.threadsConnecte(url) else { return }
            cookies { [self] l in
                var c = choisirCookies(l, Pages.THREADS_DOMAINES, Pages.THREADS_VOULUS)
                // As for Instagram: the account id also starts the session cookie.
                if c["ds_user_id"] == nil, let id = Pages.idDeSessionInstagram(c["sessionid"]) { c["ds_user_id"] = id }
                guard Pages.THREADS_REQUIS.isSubset(of: Set(c.keys)) else { return }
                c["jasette_user_agent"] = Pages.AGENT_META
                terminer(c)
            }
        case .reddit:
            guard url.range(of: "^https://(www\\.|old\\.|new\\.|chat\\.|sh\\.)?reddit\\.com/", options: .regularExpression) != nil else { return }
            cookies { [self] l in
                let c = choisirCookies(l, Pages.REDDIT_DOMAINES, Pages.REDDIT_VOULUS)
                guard c["reddit_session"] != nil else { return }
                // Logged in: first the chat page (csrf_token and token_v2 up to date).
                if !chatOuvert {
                    chatOuvert = true
                    if !url.hasPrefix(Pages.REDDIT_CHAT) {
                        vue.load(URLRequest(url: URL(string: Pages.REDDIT_CHAT)!))
                        return
                    }
                    chatCharge = true
                }
                guard chatCharge, c["csrf_token"] != nil || c["token_v2"] != nil else { return }
                terminer(c)
            }
        case .x:
            guard url.range(of: "^https://(www\\.|mobile\\.)?(x|twitter)\\.com/", options: .regularExpression) != nil else { return }
            cookies { [self] l in
                let c = choisirCookies(l, Pages.X_DOMAINES, Pages.X_VOULUS)
                // Logged in (not just a visitor), and no longer on the login page.
                if Pages.X_REQUIS.isSubset(of: Set(c.keys)) && !url.contains("/i/flow/login") { terminer(c) }
            }
        case .google:
            guard url.hasPrefix("https://messages.google.com/") else { return }
            cookies { [self] l in
                let c = choisirCookies(l, Pages.GOOGLE_DOMAINES, Pages.GOOGLE_VOULUS)
                guard Pages.GOOGLE_REQUIS.isSubset(of: Set(c.keys)) else { return }
                terminerGoogle(c)
            }
        case .snapchat:
            cookies { [self] l in
                var trouves: [String: String] = [:]
                var hotes: [String: String] = [:]
                for c in l {
                    let h = c.domain.lowercased()
                    guard h.range(of: "^\\.?([a-z0-9-]+\\.)*snapchat\\.com$", options: .regularExpression) != nil,
                          c.name.range(of: "^[A-Za-z0-9_.\\-]{1,128}$", options: .regularExpression) != nil, !c.value.isEmpty else { continue }
                    // Two cookies with one name: keep the parent-domain one.
                    if trouves[c.name] == nil || (h.hasPrefix(".") && !(hotes[c.name] ?? "").hasPrefix(".")) {
                        trouves[c.name] = c.value
                        hotes[c.name] = h
                    }
                }
                guard trouves[Pages.SNAP_SESSION] != nil, Pages.snapFini(vue.url?.absoluteString ?? "") else { return }
                // A few seconds for the last cookies.
                if arriveeSnap == nil { arriveeSnap = Date() }
                guard Date().timeIntervalSince(arriveeSnap!) >= 3 else { return }
                trouves["jasette_user_agent"] = Pages.AGENT_SAFARI
                if let d = try? JSONSerialization.data(withJSONObject: hotes, options: [.sortedKeys]), let s = String(data: d, encoding: .utf8) {
                    trouves["jasette_cookie_hosts"] = s
                }
                terminer(trouves)
            }
        default:
            // Messenger, Facebook, Instagram: as soon as the required cookies exist.
            let plat: String
            if url.range(of: "^https://(www\\.)?instagram\\.com/", options: .regularExpression) != nil { plat = "instagram" }
            else if url.range(of: "^https://(www\\.)?facebook\\.com/", options: .regularExpression) != nil { plat = "facebook" }
            else if url.range(of: "^https://(www\\.)?messenger\\.com/", options: .regularExpression) != nil { plat = "messenger" }
            else { return }
            guard (service == .instagram) == (plat == "instagram") else { return }
            cookies { [self] l in
                var c = choisirCookies(l, Pages.META_DOMAINES[plat] ?? [], Pages.META_VOULUS)
                if plat == "instagram", c["ds_user_id"] == nil, let id = Pages.idDeSessionInstagram(c["sessionid"]) { c["ds_user_id"] = id }
                let requis = Pages.META_REQUIS[plat] ?? []
                let session = plat == "instagram" ? "sessionid" : "c_user"
                manquants = c[session] != nil ? requis.subtracting(c.keys).sorted() : []
                if requis.isSubset(of: Set(c.keys)) { terminer(c) }
            }
        }
    }
}

/// The WKWebView, with the default (persistent) web storage, like Android's WebView.
private struct VueWeb: UIViewRepresentable {
    let modele: ModeleFenetre
    let autreCompte: Bool
    let depart: URL
    let agent: String

    func makeCoordinator() -> Coord { Coord(modele) }

    func makeUIView(context: Context) -> WKWebView {
        let conf = WKWebViewConfiguration()
        conf.websiteDataStore = autreCompte ? .nonPersistent() : .default()
        let v = WKWebView(frame: .zero, configuration: conf)
        v.customUserAgent = agent
        v.navigationDelegate = context.coordinator
        v.allowsBackForwardNavigationGestures = true
        modele.vue = v
        v.load(URLRequest(url: depart))
        modele.demarrer()
        return v
    }

    func updateUIView(_ v: WKWebView, context: Context) {}

    static func dismantleUIView(_ v: WKWebView, coordinator: Coord) {
        coordinator.modele.arreter()
        v.stopLoading()
    }

    final class Coord: NSObject, WKNavigationDelegate {
        let modele: ModeleFenetre
        init(_ m: ModeleFenetre) { modele = m }

        func webView(_ w: WKWebView, didFinish navigation: WKNavigation!) {
            MainActor.assumeIsolated {
                if w.url?.absoluteString.hasPrefix(Pages.REDDIT_CHAT) == true { modele.chatCharge = true }
                modele.verifier()
            }
        }
    }
}
