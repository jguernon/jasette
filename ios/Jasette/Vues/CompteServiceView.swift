// Jasette iOS — connecting a service from the phone, through the server
// (Settings › Services › a service): IRC (networks), Matrix (password,
// recovery key), XMPP, Zulip, Mastodon (OAuth page + code), GroupMe (pasted
// token) here; WhatsApp, Signal, Telegram, Discord, Bluesky and the login
// windows (Google, Messenger, Instagram, X, Reddit, LinkedIn, Slack, GroupMe,
// Snapchat) in ConnexionServices.swift, with « Déconnecter ». Passwords, keys
// and tokens only travel in the command: nothing is kept on the device.

import SwiftUI

extension Service {
    /// The services with a settings page on iOS.
    var aUnePageCompte: Bool { ![.claude, .imessage].contains(self) }
}

struct CompteServiceView: View {
    @Environment(Depot.self) private var depot
    @Environment(\.openURL) private var ouvrirURL
    let service: Service

    // Common fields (cleared after sending).
    @State private var serveur = ""
    @State private var utilisateur = ""
    @State private var motDePasse = ""
    @State private var code = ""
    @State private var cleZulipApi = true
    // IRC.
    @State private var prereglage = "libera"
    @State private var hote = ""
    @State private var port = "6697"
    @State private var tls = true
    @State private var pseudo = ""
    @State private var pseudoAlt = ""
    @State private var saslUtilisateur = ""
    @State private var saslMotDePasse = ""
    @State private var motDePasseServeur = ""
    @State private var aRetirer: ReseauIRC?
    // Several accounts: the form is for one more (« nouveau ») or for one to sign in to again (its id).
    @State private var versCompte: String?
    @State private var aDeconnecter: CompteServ?

    private var comptes: [CompteServ] { depot.comptesServices[service.cle] ?? [] }
    /// The login form shows: not signed in yet, or one more account.
    private var formulaire: Bool { !pret || versCompte != nil }

    private var etat: String? { depot.etats[service.cle] }
    private var pret: Bool { etat == "ready" }
    private var enCours: Bool { depot.connexionsEnCours.contains(service.cle) }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 10) {
                    Image(service.logoTuile).resizable().frame(width: 32, height: 32)
                        .clipShape(RoundedRectangle(cornerRadius: Theme.carre ? 0 : 8))
                    VStack(alignment: .leading, spacing: 1) {
                        Text(service.titreTuile).font(Theme.police(17, .semibold))
                        if let c = depot.compteAffiche(service.cle) {
                            Text(c).font(Theme.police(12)).foregroundStyle(Theme.textePale)
                        }
                    }
                    Spacer()
                    Circle().fill(pret ? Theme.succes : Theme.averti).frame(width: 8, height: 8)
                    Text(texteEtatService(etat)).font(Theme.police(13)).foregroundStyle(Theme.textePale)
                }
                if let e = depot.erreursConnexion[service.cle] {
                    Text(e).font(Theme.police(13)).foregroundStyle(Theme.danger)
                }
            }

            if pret && !comptes.isEmpty { comptesDuService }
            switch service {
            case .irc: irc
            case .matrix: matrix
            case .mastodon: mastodon
            case .xmpp: xmpp
            case .zulip: zulip
            case .groupme: groupme
            default: EmptyView()
            }
            // The other ways in (QR, codes, login windows), or « Déconnecter » once connected.
            // Several accounts: each has its own « Déconnecter », above.
            if (comptes.count < 2 && versCompte == nil) ||
                (versCompte != nil && ![Service.matrix, .mastodon, .xmpp, .zulip].contains(service)) {
                ConnexionService(service: service, ajout: versCompte != nil).id(versCompte)
            }

            Section {
                EmptyView()
            } footer: {
                Text(t("Le mot de passe ne fait que passer : il est envoyé à ton serveur Jasette, qui le transmet au service. Rien n'est gardé sur cet appareil."))
            }
        }
        .scrollContentBackground(.hidden)
        .background(FondTheme().ignoresSafeArea())
        .navigationTitle(service.titreTuile)
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            depot.oublierErreurConnexion(service)
            if service == .irc { depot.demanderReseaux() }
        }
        .onChange(of: depot.liaisonsReussies[service.cle]) { ouvrirFormulaire(nil) }
        .onDisappear { depot.cibleConnexion[service.cle] = nil }
        .onAppear { depot.cibleConnexion[service.cle] = versCompte }
        .confirmationDialog(t("Déconnecter ce compte ?"), isPresented: Binding(get: { aDeconnecter != nil }, set: { if !$0 { aDeconnecter = nil } }),
                            titleVisibility: .visible, presenting: aDeconnecter) { c in
            Button(t("Déconnecter"), role: .destructive) { depot.deconnecterCompte(service, c.id) }
            Button(t("Annuler"), role: .cancel) {}
        } message: { c in
            Text(c.etiquette)
        }
        .confirmationDialog(t("Retirer ce réseau ?"), isPresented: Binding(get: { aRetirer != nil }, set: { if !$0 { aRetirer = nil } }),
                            titleVisibility: .visible, presenting: aRetirer) { r in
            Button(t("Retirer"), role: .destructive) { depot.retirerReseau(r.id) }
            Button(t("Annuler"), role: .cancel) {}
        } message: { r in
            Text("\(r.nom) : \(t("Jasette quittera ce réseau et oubliera ses conversations."))")
        }
    }

    // MARK: - Several accounts (PROTOCOLE.md « Several accounts »)

    private func connecter(_ s: Service, _ cmd: [String: Any]) {
        var cmd = cmd
        if let v = versCompte { cmd["compte"] = v }
        depot.connecterService(s, cmd)
    }

    private func ouvrirFormulaire(_ vers: String?) {
        depot.oublierErreurConnexion(service)
        serveur = ""
        utilisateur = ""
        motDePasse = ""
        code = ""
        depot.preparerCompte(service, vers)
        versCompte = vers
    }

    @ViewBuilder private var comptesDuService: some View {
        Section(t("Comptes")) {
            ForEach(comptes) { c in
                HStack(spacing: 10) {
                    Circle().fill(c.etat == "ready" ? Theme.succes : c.etat == "unpaired" ? Theme.danger : Theme.averti).frame(width: 8, height: 8)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(depot.rang(service, c.id).map { "\($0) - \(c.etiquette)" } ?? c.titre).font(Theme.police(17, .semibold)).lineLimit(1)
                        Text([comptes.count > 1 ? "" : c.adresse, texteEtatService(c.etat)].filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(Theme.police(12)).foregroundStyle(Theme.textePale).lineLimit(1)
                    }
                    Spacer()
                    if c.etat == "unpaired" {
                        Button(t("Reconnecter")) { ouvrirFormulaire(c.id) }.buttonStyle(.borderless).font(Theme.police(13))
                    }
                    if comptes.count > 1 {
                        Button(t("Déconnecter"), role: .destructive) { aDeconnecter = c }.buttonStyle(.borderless).font(Theme.police(13))
                    }
                }
            }
            if versCompte == nil {
                Button(t("Ajouter un autre compte")) { ouvrirFormulaire("nouveau") }
            } else {
                HStack {
                    Text(versCompte == "nouveau" ? t("Nouveau compte") : t("Se reconnecter à ce compte")).font(Theme.police(17, .semibold))
                    Spacer()
                    Button(t("Annuler")) { ouvrirFormulaire(nil) }.buttonStyle(.borderless)
                }
            }
        }
    }

    // MARK: - The pieces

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

    private func vide(_ s: String) -> Bool { s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private func net(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func champ(_ titre: String, _ texte: Binding<String>, clavier: UIKeyboardType = .default) -> some View {
        TextField(titre, text: texte)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .keyboardType(clavier)
    }

    // MARK: IRC

    @ViewBuilder private var irc: some View {
        Section(t("Réseaux")) {
            if depot.reseauxIRC.isEmpty {
                Text(t("Aucun réseau.")).foregroundStyle(Theme.textePale)
            }
            ForEach(depot.reseauxIRC) { r in
                HStack(alignment: .top, spacing: 10) {
                    Circle().fill(couleurReseau(r.etat)).frame(width: 8, height: 8).padding(.top, 6)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(r.nom).font(Theme.police(17, .semibold))
                        Text("\(r.hote):\(r.port)\(r.tls ? " · TLS" : "") · \(r.pseudoActuel.isEmpty ? r.pseudo : r.pseudoActuel)")
                            .font(Theme.police(12)).foregroundStyle(Theme.textePale).lineLimit(1)
                        Text(texteEtatReseau(r.etat)).font(Theme.police(12)).foregroundStyle(Theme.textePale)
                        if !r.erreur.isEmpty {
                            Text(r.erreur).font(Theme.police(12)).foregroundStyle(Theme.danger)
                        }
                    }
                    Spacer()
                    Button(t("Retirer"), role: .destructive) { aRetirer = r }
                        .buttonStyle(.borderless)
                        .font(Theme.police(13))
                }
            }
        }
        Section(t("Ajouter un réseau")) {
            Picker(t("Réseau"), selection: $prereglage) {
                Text("Libera.Chat").tag("libera")
                Text("OFTC").tag("oftc")
                Text(t("Autre")).tag("autre")
            }
            if prereglage == "autre" {
                champ(t("Serveur (irc.example.org)"), $hote, clavier: .URL)
                champ(t("Port"), $port, clavier: .numberPad)
                Toggle("TLS", isOn: $tls)
                SecureField(t("Mot de passe du serveur (facultatif)"), text: $motDePasseServeur)
            }
            champ(t("Pseudo"), $pseudo)
            champ(t("Pseudo de rechange (facultatif)"), $pseudoAlt)
            champ(t("Compte SASL / NickServ (facultatif)"), $saslUtilisateur)
            SecureField(t("Mot de passe SASL (facultatif)"), text: $saslMotDePasse)
            bouton(depot.reseauxIRC.isEmpty && !pret ? t("Se connecter") : t("Ajouter ce réseau"),
                   actif: !vide(pseudo) && (prereglage != "autre" || !vide(hote))) {
                ajouterReseau()
            }
        }
    }

    private func ajouterReseau() {
        var r: [String: Any] = ["nick": net(pseudo)]
        if prereglage == "autre" {
            let h = net(hote)
            let id = String(h.lowercased().split(separator: ".").filter { !["irc", "chat", "www"].contains($0) }.first ?? Substring(h))
                .filter { $0.isLetter || $0.isNumber || $0 == "-" }
            r["id"] = id.isEmpty ? "reseau" : id
            r["name"] = h
            r["host"] = h
            r["port"] = Int(net(port)) ?? (tls ? 6697 : 6667)
            r["tls"] = tls
            if !vide(motDePasseServeur) { r["server_password"] = motDePasseServeur }
        } else {
            r["id"] = prereglage
            r["preset"] = prereglage
        }
        if !vide(pseudoAlt) { r["alt_nick"] = net(pseudoAlt) }
        if !vide(saslUtilisateur) {
            r["sasl_user"] = net(saslUtilisateur)
            r["sasl_password"] = saslMotDePasse
        }
        let cmd = depot.reseauxIRC.isEmpty && !pret ? "login" : "ajouter_reseau"
        depot.connecterService(.irc, ["cmd": cmd, "reseau": r])
        saslMotDePasse = ""
        motDePasseServeur = ""
    }

    private func couleurReseau(_ e: String) -> Color {
        switch e {
        case "connecte": return Theme.succes
        case "erreur": return Theme.danger
        case "deconnecte": return Theme.textePale
        default: return Theme.averti
        }
    }

    private func texteEtatReseau(_ e: String) -> String {
        switch e {
        case "connecte": return t("connecté")
        case "connexion": return t("connexion")
        case "deconnecte": return t("déconnecté")
        case "erreur": return t("erreur")
        default: return e
        }
    }

    // MARK: Matrix

    @ViewBuilder private var matrix: some View {
        if !formulaire {
            if depot.cleManquante {
                Section {
                    Label(t("Saisir la clé de récupération"), systemImage: "key.fill")
                        .foregroundStyle(Theme.averti)
                    Text(t("Sans elle, les anciens messages chiffrés restent illisibles. Elle se trouve dans Element : Paramètres › Sécurité (« clé de sécurité »)."))
                        .font(Theme.police(13)).foregroundStyle(Theme.texte)
                    // Several accounts: the one the key is for.
                    if comptes.count > 1, let c = comptes.first(where: \.besoinCle) {
                        Text(c.etiquette).font(Theme.police(13, .semibold)).foregroundStyle(Theme.texteFort)
                    }
                    SecureField(t("Clé de récupération"), text: $code)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    bouton(t("Valider la clé"), actif: !vide(code)) {
                        depot.connecterService(.matrix, ["cmd": "cle_recuperation", "key": net(code)])
                        code = ""
                    }
                    if let r = depot.resultatCle, !r.isEmpty {
                        Text(r).font(Theme.police(13)).foregroundStyle(Theme.danger)
                    }
                }
            } else if depot.resultatCle == "" {
                Section {
                    Label(t("Clé acceptée : les messages chiffrés se déchiffrent."), systemImage: "checkmark.seal.fill")
                        .foregroundStyle(Theme.succes)
                }
            }
        } else {
            Section {
                champ(t("Serveur d'accueil (matrix.org)"), $serveur, clavier: .URL)
                champ(t("Utilisateur (@moi:matrix.org)"), $utilisateur)
                SecureField(t("Mot de passe"), text: $motDePasse)
                bouton(t("Se connecter"), actif: !vide(utilisateur) && !vide(motDePasse)) {
                    var cmd: [String: Any] = ["cmd": "login", "user": net(utilisateur), "password": motDePasse]
                    cmd["server"] = vide(serveur) ? "matrix.org" : net(serveur)
                    connecter(.matrix, cmd)
                    motDePasse = ""
                }
            } footer: {
                Text(t("La connexion unique (SSO) se fait depuis Jasette sur ordinateur."))
            }
        }
    }

    // MARK: Mastodon

    @ViewBuilder private var mastodon: some View {
        if formulaire {
            if let url = depot.urlsOAuth[service.cle] {
                Section {
                    Text(t("Connecte-toi sur ton instance et autorise Jasette, puis copie le code affiché et colle-le ici."))
                        .font(Theme.police(13)).foregroundStyle(Theme.texte)
                    Button {
                        if let u = URL(string: url) { ouvrirURL(u) }
                    } label: {
                        Label(t("Ouvrir la page d'autorisation"), systemImage: "safari")
                    }
                    champ(t("Code d'autorisation"), $code)
                    bouton(t("Valider le code"), actif: !vide(code)) {
                        connecter(.mastodon, ["cmd": "login_code", "code": net(code)])
                        code = ""
                    }
                }
            }
            Section {
                champ(t("Instance (mastodon.social)"), $serveur, clavier: .URL)
                HStack {
                    ForEach(["mastodon.social", "mstdn.ca", "piaille.fr"], id: \.self) { s in
                        Button(s) { serveur = s }.buttonStyle(.bordered).font(Theme.police(12))
                    }
                }
                bouton(t("Se connecter"), actif: !vide(serveur)) {
                    connecter(.mastodon, ["cmd": "login", "server": net(serveur)])
                }
            }
        }
    }

    // MARK: XMPP

    @ViewBuilder private var xmpp: some View {
        if formulaire {
            Section {
                champ(t("Adresse XMPP (moi@example.org)"), $utilisateur, clavier: .emailAddress)
                SecureField(t("Mot de passe"), text: $motDePasse)
                champ(t("Serveur:port (facultatif)"), $serveur, clavier: .URL)
                bouton(t("Se connecter"), actif: !vide(utilisateur) && !vide(motDePasse)) {
                    var cmd: [String: Any] = ["cmd": "login", "jid": net(utilisateur), "password": motDePasse]
                    if !vide(serveur) { cmd["server"] = net(serveur) }
                    connecter(.xmpp, cmd)
                    motDePasse = ""
                }
            }
        }
    }

    // MARK: Zulip

    @ViewBuilder private var zulip: some View {
        if formulaire {
            Section {
                champ(t("Adresse du serveur (https://chat.example.org)"), $serveur, clavier: .URL)
                champ(t("Courriel"), $utilisateur, clavier: .emailAddress)
                Picker(t("Avec"), selection: $cleZulipApi) {
                    Text(t("Clé API")).tag(true)
                    Text(t("Mot de passe")).tag(false)
                }
                .pickerStyle(.segmented)
                SecureField(cleZulipApi ? t("Clé API") : t("Mot de passe"), text: $motDePasse)
                bouton(t("Se connecter"), actif: !vide(serveur) && !vide(utilisateur) && !vide(motDePasse)) {
                    var s = net(serveur)
                    if !s.contains("://") { s = "https://" + s }
                    var cmd: [String: Any] = ["cmd": "login", "server": s, "email": net(utilisateur)]
                    cmd[cleZulipApi ? "api_key" : "password"] = cleZulipApi ? net(motDePasse) : motDePasse
                    connecter(.zulip, cmd)
                    motDePasse = ""
                }
            } footer: {
                Text(t("La clé API : dans Zulip, Paramètres personnels › Compte et confidentialité › Clé API."))
            }
        }
    }

    // MARK: GroupMe

    @ViewBuilder private var groupme: some View {
        if formulaire {
            Section {
                SecureField(t("Jeton d'accès (dev.groupme.com)"), text: $code)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                bouton(t("Se connecter avec ce jeton"), actif: !vide(code)) {
                    depot.connecterService(.groupme, ["cmd": "login", "token": net(code)])
                    code = ""
                }
            } footer: {
                Text(t("Ou colle le jeton d'accès affiché sur dev.groupme.com (« Access Token »)."))
            }
        }
    }
}

/// A service's state, in words.
func texteEtatService(_ e: String?) -> String {
    switch e {
    case "ready": return t("prêt")
    case "unpaired": return t("non connecté")
    case "pairing": return t("association")
    case "reconnecting": return t("reconnexion")
    case "phone_offline": return t("téléphone hors ligne")
    // Snapchat (experimental): stopped, never retried.
    case "locked": return t("bloqué")
    case "relogin_required": return t("à reconnecter")
    case "unavailable": return t("indisponible")
    case nil: return "…"
    default: return t("connexion")
    }
}
