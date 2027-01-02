//! « Nouveau message » (new message): people search, the service chips
//! (All, then each connected service) and « Créer un groupe » (people
//! picked as chips, one service per group, the bridges' `create_group`
//! command). Same behavior as Android's `NouveauMessage` (ui/App.kt).

use super::*;

// Assistant contacts are a closed catalogue. A personal chat must never
// become an assistant based on its name, network or a legacy binding.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Assistant {
    Dot,
    Grok,
    Muse,
    Claude,
}

fn action_compte_ia(pret: bool, occupe: bool, lecture_seule: Option<bool>) -> Option<&'static str> {
    if !pret || occupe { return None; }
    Some(match lecture_seule {
        None => "Ajouter",
        Some(true) => "Connecter",
        Some(false) => "Déconnecter",
    })
}

impl Assistant {
    const TOUS: [Self; 4] = [Self::Dot, Self::Grok, Self::Muse, Self::Claude];

    fn infos(self) -> (&'static str, &'static str, &'static str) {
        match self {
            Self::Dot => ("dots", "ChatGPT Dots", "https://chatgpt.com/dots/home"),
            Self::Grok => ("grok-bot", "Grok Bot", "https://grok.com/product/bot"),
            Self::Muse => ("muse", "Muse · Meta", "https://muse.ai/"),
            Self::Claude => ("claude", "Claude", "https://claude.ai/new"),
        }
    }

    fn statut_connecte(self, titre: &str, etat: &str) -> String {
        let titre = titre.trim();
        let nom = if titre.is_empty() || titre == self.infos().1 {
            match self {
                Self::Dot => "Blip",
                Self::Grok => "Nova",
                Self::Muse => "Milo",
                Self::Claude => "Claude",
            }
        } else {
            titre
        };
        format!("{nom} · {etat}")
    }

    fn fil(self) -> &'static str {
        match self {
            Self::Dot => "y:assistant:dots",
            Self::Grok => "y:assistant:grok-bot",
            Self::Muse => "y:assistant:muse",
            Self::Claude => "y:claude",
        }
    }

    fn externe(id: &str) -> Option<Self> {
        [Self::Grok, Self::Muse].into_iter().find(|a| a.fil() == id)
    }

    fn avatar(self) -> AnyElement {
        avatars::visage_assistant(self.fil(), 32.).unwrap_or_else(|| avatar_ia(ia::Ia::Claude, 32.))
    }

    fn ouvrir(self) {
        #[cfg(target_os = "linux")]
        if self == Self::Grok && std::path::Path::new("/opt/Grok Bot/sand").is_file()
            && std::process::Command::new("/opt/Grok Bot/sand").spawn().is_ok()
        {
            return;
        }
        #[cfg(target_os = "linux")]
        if let Some(script) = script_connexion_nomme("jasette-assistant.py")
            && let Ok(mut fenetre) = commande_fenetre_connexion().arg(script).arg(self.infos().0).spawn()
        {
            std::thread::spawn(move || { let _ = fenetre.wait(); });
            return;
        }
        ouvrir_adresse(self.infos().2);
    }

    fn basculer(self, liste: &mut std::collections::BTreeSet<String>) {
        let cle = self.infos().0;
        if !liste.remove(cle) {
            liste.insert(cle.into());
        }
    }
}

pub(super) fn action_externe(id: &str) -> Option<&'static str> {
    match Assistant::externe(id)? {
        Assistant::Grok => Some(if anglais() { "Open Grok Bot" } else { "Ouvrir Grok Bot" }),
        Assistant::Muse => Some(if anglais() { "Open Muse" } else { "Ouvrir Muse" }),
        _ => None,
    }
}

pub(super) fn action_dot(action: &str, site: &str) {
    #[cfg(target_os = "linux")]
    if let Some(script) = script_connexion_nomme("jasette-assistant.py")
        && let Ok(mut fenetre) = commande_fenetre_connexion().arg(script)
            .args(["dots", action, site]).spawn()
    {
        std::thread::spawn(move || { let _ = fenetre.wait(); });
        return;
    }
    ouvrir_dot();
}

pub(super) fn ouvrir_dot() {
    Assistant::Dot.ouvrir();
}

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
enum Avis { Deconnecter, Remplacer, Autoriser, Relier, Enregistre, Connecte, Retire, Echec, MuseFil, MuseEditeur, MuseVide }

impl Avis {
    fn demande(cle: &str, ligne: &str, retirer: bool) -> Option<Self> {
        match (cle, ligne, retirer) {
            (_, "deconnecter", true) => Some(Self::Deconnecter),
            ("grok-bot" | "muse", "remplacer", false) => Some(Self::Remplacer),
            ("grok-bot", "autoriser", false) => Some(Self::Autoriser),
            ("muse", "relier", false) => Some(Self::Relier),
            _ => None,
        }
    }

    fn resultat(code: Option<i32>, retirer: bool, actif: bool) -> Option<Self> {
        match code {
            Some(3) => None,
            Some(41) => Some(Self::MuseFil),
            Some(42) => Some(Self::MuseEditeur),
            Some(43) => Some(Self::MuseVide),
            Some(0) if retirer => Some(Self::Retire),
            Some(0) if actif => Some(Self::Connecte),
            Some(0) => Some(Self::Enregistre),
            _ => Some(Self::Echec),
        }
    }

    fn contenu(self) -> (&'static str, &'static str, &'static str) {
        use ouverts::tr;
        match self {
            Self::Deconnecter => (tr("Déconnecter cet assistant ?", "Disconnect this assistant?"),
                tr("La déconnexion s’appliquera à tous tes appareils jumelés. Tes messages resteront dans Jasette.", "All paired devices will disconnect. Your messages will stay in Jasette."), t("Déconnecter")),
            Self::Remplacer => (tr("Remplacer la session ?", "Replace this session?"),
                tr("Jasette retirera la session actuelle du serveur. Reconnecte le même assistant pour retrouver ton fil.", "Jasette will remove the current session from the server. Reconnect the same assistant to keep using this chat."), tr("Reconnecter", "Reconnect")),
            Self::Autoriser => (tr("Connecter Grok Bot", "Connect Grok Bot"),
                tr("Ce connecteur non officiel ouvre cursor.com. Continue si tu reconnais ton compte et souhaites partager ton unique bot personnel avec tes appareils Jasette.", "This unofficial connector opens cursor.com. Continue if you recognize your account and want to share your single personal bot with your Jasette devices."), t("Continuer")),
            Self::Relier => (tr("Relier ton fil Muse", "Link your Muse chat"),
                tr("Dans la fenêtre Muse, ouvre un fil personnel où tu as déjà écrit. Reviens ici pour partager les prochaines réponses sur tes appareils jumelés.", "In Muse, open a personal chat where you have already sent a message. Return here to share future replies with your paired devices."), tr("Relier ce fil", "Link chat")),
            Self::Enregistre => (tr("Session enregistrée", "Session saved"),
                tr("Jasette vérifie la connexion. Tu pourras écrire dès que le fil sera accessible.", "Jasette is checking the connection. You can send messages once the chat is ready."), "OK"),
            Self::Connecte => (tr("Assistant connecté", "Assistant connected"),
                tr("Tu peux maintenant lui écrire depuis tes appareils jumelés.", "You can now send messages from your paired devices."), "OK"),
            Self::Retire => (tr("Assistant déconnecté", "Assistant disconnected"),
                tr("Tes messages restent disponibles dans Jasette.", "Your messages are still available in Jasette."), "OK"),
            Self::MuseFil => (tr("Fil Muse non reconnu", "Muse chat not recognized"),
                tr("Termine la connexion sur muse.ai et ouvre le fil principal ou une conversation personnelle avant de confirmer.", "Finish signing in on muse.ai and open the main chat or a personal thread before confirming."), "OK"),
            Self::MuseEditeur => (tr("Zone de message introuvable", "Message field not found"),
                tr("Vérifie que la fenêtre Muse est ouverte et que tu peux y écrire, puis réessaie.", "Check that the Muse window is open and you can type in it, then try again."), "OK"),
            Self::MuseVide => (tr("Fil Muse à vérifier", "Check your Muse chat"),
                tr("Jasette ne reconnaît aucun message de toi dans ce fil. Ouvre une conversation où tu as déjà écrit, puis confirme.", "Jasette could not find a message from you. Open a conversation where you have already written, then confirm."), "OK"),
            Self::Echec => (tr("Opération non confirmée", "Operation not confirmed"),
                tr("Vérifie la connexion au serveur et le compte de ton assistant, puis réessaie.", "Check the server connection and your assistant account, then try again."), "OK"),
        }
    }
}

pub(super) struct DialogueAssistant {
    assistant: Assistant,
    avis: Avis,
    reponse: Option<std::sync::mpsc::Sender<bool>>,
}

impl Jasette {
    pub(super) fn fermer_dialogue_assistant(&mut self, accepter: bool, cx: &mut Context<Self>) {
        if let Some(mut dialogue) = self.dialogue_assistant.take()
            && let Some(entree) = dialogue.reponse.take() {
            let oui = accepter && self.gere_assistants() && self.claude.etat == Etat::Pret;
            let _ = entree.send(oui);
        }
        cx.notify();
    }

    pub(super) fn modale_assistant(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let dialogue = self.dialogue_assistant.as_ref()?;
        let a = dialogue.assistant;
        let avis = if dialogue.avis == Avis::Enregistre && self.claude.etat == Etat::Pret
            && self.conv(a.fil()).is_some_and(|c| !c.read_only) { Avis::Connecte } else { dialogue.avis };
        let (titre, texte, action) = avis.contenu();
        let danger = matches!(avis, Avis::Deconnecter | Avis::Remplacer);
        let boutons = div().mt(px(6.)).flex().justify_end().gap(px(8.))
            .when(dialogue.reponse.is_some(), |d| d.child(
                bouton_texte("ia-annuler", t("Annuler"), 0x8e8e93)
                    .on_click(cx.listener(|this, _, _, cx| this.fermer_dialogue_assistant(false, cx)))))
            .child(bouton_texte("ia-confirmer", action, if danger { DANGER } else { ACCENT })
                .on_click(cx.listener(|this, _, _, cx| {
                    cx.stop_propagation();
                    this.fermer_dialogue_assistant(true, cx);
                })));
        Some(div().id("modale-ia").absolute().inset_0().occlude().flex().items_center().justify_center()
            .p(px(16.)).bg(hsla(0.,0.,0.,0.4))
            .on_click(cx.listener(|this, _, _, cx| this.fermer_dialogue_assistant(false, cx)))
            .child(groupe().id("carte-ia").w_full().max_w(px(390.)).p(px(20.)).gap(px(14.))
                .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                .on_click(|_, _, cx| cx.stop_propagation())
                .child(div().flex().items_center().gap(px(12.)).child(a.avatar())
                    .child(div().flex().flex_col().gap(px(2.))
                        .child(div().text_color(th().texte_pale).text_size(px(12.)).child(a.infos().1))
                        .child(div().text_size(px(16.)).font_weight(FontWeight::BOLD)
                            .text_color(if matches!(avis, Avis::Echec | Avis::MuseFil | Avis::MuseEditeur | Avis::MuseVide) { th().danger } else { th().texte_fort }).child(titre))))
                .child(div().text_size(px(14.)).line_height(px(21.)).text_color(th().texte).child(texte))
                .child(boutons)).into_any_element())
    }
}

impl Jasette {
    pub(super) fn gere_assistants(&self) -> bool {
        cfg!(target_os = "linux") && self.reglages.mode_serveur == "serveur"
    }

    fn gerer_assistant(&mut self, a: Assistant, retirer: bool, cx: &mut Context<Self>) {
        if !self.gere_assistants() || a == Assistant::Claude || self.assistant_en_cours.is_some() {
            return;
        }
        if self.claude.etat != Etat::Pret {
            self.erreur = Some(t("Pas de connexion au serveur Jasette.").into());
            return;
        }
        let Some(script) = script_connexion_nomme("pont-assistants/assistants.sh") else {
            self.erreur = Some(ouverts::tr("Connecteur absent sur ce serveur.", "Connector missing on this server.").into());
            return;
        };
        let cle = a.infos().0;
        if !retirer && self.conv(a.fil()).is_none() {
            self.commande_svc(Service::Claude, json!({"cmd":"assistant_add","conv":cle}));
        }
        self.assistant_en_cours = Some(cle);
        self.erreur = None;
        cx.notify();
        cx.spawn(async move |this, cx| {
            use std::io::{BufRead, BufReader};
            use std::process::{Command, Stdio};
            let mut code = None;
            if let Ok(mut enfant) = Command::new("/bin/sh").arg(script).arg(cle)
                .arg(if retirer { "deconnecter" } else { "connecter" })
                .stdin(Stdio::piped()).stdout(Stdio::piped()).spawn() {
                let mut lignes = BufReader::new(enfant.stdout.take().unwrap()).lines();
                loop {
                    let (suite, ligne) = cx.background_executor().spawn(async move {
                        let ligne = lignes.next();
                        (lignes, ligne)
                    }).await;
                    lignes = suite;
                    let Some(Ok(ligne)) = ligne else { break };
                    let Some(avis) = Avis::demande(cle, &ligne, retirer) else { continue };
                    // Only fixed prompt keys cross the private pipe.
                    let (tx, rx) = std::sync::mpsc::channel();
                    if this.update(cx, |this, cx| {
                        if this.gere_assistants() {
                            this.dialogue_assistant = Some(DialogueAssistant { assistant: a, avis, reponse: Some(tx) });
                            cx.notify();
                        }
                    }).is_err() { break; }
                    let oui = cx.background_executor().spawn(async move { rx.recv().unwrap_or(false) }).await;
                    use std::io::Write;
                    if writeln!(enfant.stdin.as_mut().unwrap(), "{}", if oui { "oui" } else { "non" }).is_err() { break; }
                }
                code = cx.background_executor().spawn(async move { enfant.wait().ok().and_then(|s| s.code()) }).await;
            }
            let _ = this.update(cx, |this, cx| {
                this.assistant_en_cours = None;
                let actif = this.claude.etat == Etat::Pret && this.conv(a.fil()).is_some_and(|c| !c.read_only);
                if this.gere_assistants() {
                    this.dialogue_assistant = Avis::resultat(code, retirer, actif)
                        .map(|avis| DialogueAssistant { assistant: a, avis, reponse: None });
                }
                cx.notify();
            });
        }).detach();
    }

    pub(super) fn comptes_assistants(&self, cx: &mut Context<Self>) -> Div {
        let mut lignes = groupe();
        for a in [Assistant::Dot, Assistant::Grok, Assistant::Muse] {
            let (cle, nom, _) = a.infos();
            let conv = self.conv(a.fil());
            let actif = self.claude.etat == Etat::Pret && conv.is_some_and(|c| !c.read_only);
            let attente = self.assistant_en_cours == Some(cle);
            let detail = if attente { ouverts::tr("Opération en cours…", "Working…").to_owned() }
                else if self.claude.etat != Etat::Pret { t("Pas de connexion au serveur Jasette.").to_owned() }
                else if actif {
                    let titre = conv.filter(|_| !self.privee(a.fil()) && !self.ecartee(a.fil())).map(|c| self.nom_affiche(c)).unwrap_or_default();
                    a.statut_connecte(&titre, t("Connecté"))
                } else { ouverts::tr("Non connecté", "Not connected").to_owned() };
            if a != Assistant::Dot { lignes = lignes.child(separateur()); }
            let action = action_compte_ia(self.claude.etat == Etat::Pret, self.assistant_en_cours.is_some(), conv.map(|c| c.read_only));
            let mut ligne = div().flex().items_center().gap(px(10.)).px(px(16.)).py(px(11.))
                .child(a.avatar())
                .child(div().flex_1().min_w_0().flex().flex_col().gap(px(2.))
                    .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(nom))
                    .child(div().truncate().text_size(px(12.)).text_color(if actif { th().accent } else { th().texte_pale }).child(detail)));
            if let Some(action) = action {
                ligne = ligne.child(bouton_texte(SharedString::from(format!("compte-ia-{cle}")), t(action), if actif { DANGER } else { ACCENT })
                    .on_click(cx.listener(move |this, _, _, cx| this.gerer_assistant(a, actif, cx))));
            }
            lignes = lignes.child(ligne);
        }
        div().flex().flex_col().gap(px(10.)).pb(px(20.))
            .child(div().font_weight(FontWeight::SEMIBOLD).child(ouverts::tr("Assistants", "Assistants")))
            .child(lignes)
            .child(div().text_size(px(12.)).text_color(th().texte_pale)
                .child(ouverts::tr("Les assistants connectés ici sont disponibles sur tous tes appareils jumelés.", "Connected assistants are available on all paired devices.")))
    }

    pub(super) fn migrer_assistants(&self) {
        for a in Assistant::TOUS {
            let cle = a.infos().0;
            if self.reglages.contacts_ia.contains(cle) {
                self.commande_svc(Service::Claude, json!({"cmd":"assistant_add","conv":cle}));
            }
        }
    }

    pub(super) fn assistant_recu(&mut self, id: &str) {
        if let Some(a) = Assistant::TOUS.into_iter().find(|a| a.fil() == id)
            && self.reglages.contacts_ia.remove(a.infos().0) {
            self.reglages.garder();
        }
    }

    // Only explicit clicks can launch another app, never an incoming event.
    pub(super) fn ouvrir_depuis_liste(&mut self, id: String) {
        if !self.gere_assistants() && let Some(a) = Assistant::externe(&id) && self.conv(&id).is_some_and(|c| c.read_only) {
            a.ouvrir();
        } else {
            self.choisir(id);
        }
    }

    pub(super) fn lien_assistant(&mut self, id: &str, cx: &mut Context<Self>) {
        if let Some(a) = Assistant::TOUS.into_iter().find(|a| a.fil() == id) {
            if self.gere_assistants() {
                self.gerer_assistant(a, false, cx);
            } else if cfg!(target_os="linux") && a == Assistant::Dot {
                self.connecter_meta(Service::Claude);
            } else {
                a.ouvrir();
            }
        }
    }

    fn liste_assistants(&self, q: &str, cx: &mut Context<Self>) -> (Div, usize) {
        let catalogue = self.choix_nouveau.catalogue;
        let mut col = div().flex().flex_col().px(px(8.)).pb(px(10.));
        let mut n = 0;
        if q.is_empty() || catalogue {
            col = col.child(
                div().id("ia-catalogue").flex().items_center().px(px(10.)).h(px(50.))
                    .rounded(rayon(12.)).cursor_pointer().hover(|d| d.bg(th().champ))
                    .text_color(th().accent)
                    .child(if catalogue { t("Retour") } else { t("＋ Ajouter un assistant") })
                    .on_click(cx.listener(|this, _, window, cx| {
                        this.choix_nouveau.catalogue = !this.choix_nouveau.catalogue;
                        this.numero.update(cx, |s, cx| s.set_value("", window, cx));
                        cx.notify();
                    })),
            );
            n += 1;
        }
        for a in Assistant::TOUS {
            let (cle, nom, url) = a.infos();
            let id = a.fil();
            let serveur = self.meta(Service::Claude).pont.is_some();
            let ajoute = if serveur { self.conv(id).is_some() } else { self.reglages.contacts_ia.contains(cle) };
            if self.privee(id) || self.ecartee(id) { continue; }
            let dot = self.conv(id).filter(|_| serveur && a != Assistant::Claude);
            let titre = dot.map(|c| self.nom_affiche(c)).unwrap_or_else(|| nom.to_owned());
            if (!catalogue && !ajoute) || !(plier(nom).contains(q) || plier(&titre).contains(q)) { continue; }
            let mut detail = url.trim_start_matches("https://").trim_end_matches('/');
            #[cfg(target_os = "linux")]
            if a == Assistant::Grok && std::path::Path::new("/opt/Grok Bot/sand").is_file() {
                detail = t("Application Grok Bot");
            }
            if serveur {
                detail = if a == Assistant::Claude { "Jasette · MCP" }
                    else if a == Assistant::Dot { "ChatGPT Dots · Jasette" }
                    else { action_externe(id).unwrap_or(nom) };
            }
            let local = self.gere_assistants() && a != Assistant::Claude;
            let connecter = local && dot.is_none_or(|c| c.read_only);
            if local && connecter { detail = ouverts::tr("Sur ce serveur", "On this server"); }
            let detail = if dot.is_some_and(|c| !c.read_only) && self.claude.etat == Etat::Pret {
                format!("{} · {}", nom, t("Connecté"))
            } else { detail.to_owned() };
            let action = if connecter { if ajoute { t("Connecter") } else { t("Ajouter") } } else if serveur && ajoute { t("Ouvrir") } else if !catalogue { "↗" } else if ajoute { t("Retirer") } else { t("Ajouter") };
            col = col.child(
                div().id(SharedString::from(format!("ia-{cle}"))).flex().items_center().gap(px(10.)).px(px(10.)).h(px(50.))
                    .rounded(rayon(12.)).cursor_pointer().hover(|d| d.bg(th().champ))
                    .child(dot.filter(|c| self.photo_conv(c).is_some()).map(|c| self.avatar_conv(c, &titre, 32.)).unwrap_or_else(|| a.avatar()))
                    .child(div().flex_1().min_w(px(0.)).flex().flex_col()
                        .child(div().truncate().text_color(th().texte_fort).child(titre))
                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)))
                    .child(div().text_color(th().accent).child(action))
                    .on_click(cx.listener(move |this, _, window, cx| {
                        if connecter {
                            this.gerer_assistant(a, false, cx);
                        } else if serveur {
                            if ajoute && Assistant::externe(id).is_some() && !this.privee(id) && !this.ecartee(id) {
                                this.fermer_nouveau(window, cx);
                                this.ouvrir_depuis_liste(id.to_owned());
                            } else if this.meta(Service::Claude).etat != Etat::Pret {
                                this.erreur = Some(t("Pas de connexion au serveur Jasette.").into());
                            } else {
                                this.fermer_nouveau(window, cx);
                                this.vue = Vue::Tout;
                                if ajoute {
                                    if !this.privee(id) && !this.ecartee(id) { this.choisir(id.into()); }
                                } else {
                                    this.commande_svc(Service::Claude, json!({"cmd":"assistant_add","conv":cle}));
                                }
                            }
                        } else if catalogue {
                            a.basculer(&mut this.reglages.contacts_ia);
                            this.reglages.garder();
                            this.choix_nouveau.catalogue = false;
                            this.numero.update(cx, |s, cx| s.set_value("", window, cx));
                        } else {
                            a.ouvrir();
                        }
                        cx.notify();
                    })),
            );
            n += 1;
        }
        (col, n)
    }
}

impl Service {
    /// The bridges that can create a group (`create_group` command, protocol §5.6 bis),
    /// Discord included. X (mautrix-twitter) and Bluesky can't,
    /// nor can Threads, Reddit, TikTok, LinkedIn and Snapchat (Jasette creates no room
    /// or group there).
    pub(super) fn cree_groupes(self) -> bool {
        !matches!(
            self,
            Service::Threads
                | Service::X
                | Service::Bluesky
                | Service::Reddit
                | Service::TikTok
                | Service::LinkedIn
                | Service::Snapchat
                | Service::Sms
                | Service::IMessage
                | Service::Claude
                | Service::Slack
                | Service::GroupMe
                | Service::Irc
                | Service::Matrix
                | Service::Xmpp
        )
    }

    /// Does the service take a group name at creation? Instagram doesn't,
    /// nor Mastodon and Zulip (a group DM has no name).
    pub(super) fn nomme_groupes(self) -> bool {
        self.cree_groupes() && !matches!(self, Service::Instagram | Service::Mastodon | Service::Zulip)
    }
}

/// A `search` result (prefixed id) that designates a group, not a
/// person: it can't be a member of a new group.
pub(super) fn id_groupe(id: &str) -> bool {
    let svc = service_de(id);
    let (_, brut) = comptes::separer(&id[svc.prefixe().len()..]);
    match svc {
        Service::WhatsApp => brut.ends_with("@g.us") || brut.ends_with("@newsletter") || brut.ends_with("@broadcast"),
        // A Signal group: its base64 identifier (44 characters), never a UUID.
        Service::Signal => brut.len() == 44 && !brut.contains('-') && !brut.starts_with('+'),
        // Telegram: g<n> (basic group) or c<n> (channel, supergroup).
        Service::Telegram => brut.starts_with('g') || brut.starts_with('c'),
        _ => false,
    }
}

/// Can this person (prefixed id) be a member of a new group: a service
/// that creates groups, and not a group itself.
pub(super) fn groupable(id: &str) -> bool {
    !id_groupe(id) && service_de(id).cree_groupes()
}

/// Which results to show when there are more than `max`: one per service in
/// turn, so that a slower bridge's people aren't pushed out by the first ones'.
/// Their order stays the same.
fn part_egale(services: &[Service], max: usize) -> Vec<usize> {
    let mut rangs: Vec<(usize, usize)> =
        services.iter().enumerate().map(|(i, s)| (services[..i].iter().filter(|x| *x == s).count(), i)).collect();
    rangs.sort_unstable();
    let mut l: Vec<usize> = rangs.into_iter().take(max).map(|(_, i)| i).collect();
    l.sort_unstable();
    l
}

/// The services whose bridge puts the group's photo at creation (`photo`,
/// PROTOCOLE.md §5.6 bis).
pub(super) const PHOTO_GROUPE: [Service; 5] = [Service::WhatsApp, Service::Telegram, Service::Signal, Service::Discord, Service::Messenger];

/// The member id (prefixed) of an existing one-to-one conversation, for
/// `create_group`; None when the conversation's id isn't the person's
/// (Instagram, Discord: a thread id) or it's a group.
pub(super) fn membre_de_conv(c: &Conv) -> Option<String> {
    if c.group || c.large {
        return None;
    }
    let svc = service_de(&c.id);
    let (_, brut) = comptes::separer(&c.id[svc.prefixe().len()..]);
    match svc {
        Service::GoogleMessages => Some(c.number.trim().to_string()).filter(|n| !n.is_empty()),
        Service::Messenger => (!brut.is_empty() && brut.bytes().all(|b| b.is_ascii_digit())).then(|| c.id.clone()),
        Service::WhatsApp => (brut.ends_with("@s.whatsapp.net") || brut.ends_with("@lid")).then(|| c.id.clone()),
        Service::Signal => (!id_groupe(&c.id)).then(|| c.id.clone()),
        Service::Telegram => brut.starts_with('u').then(|| c.id.clone()),
        _ => None,
    }
}

/// What the « Nouveau message » screen remembers while it is open: the chosen
/// service chip, group mode and the chosen people (prefixed id,
/// name). Reset (« Tout ») at each opening.
#[derive(Default)]
pub(super) struct ChoixNouveau {
    pub filtre: Option<Service>,
    pub compte: Option<u32>,
    pub groupe: bool,
    pub catalogue: bool,
    pub choisis: Vec<(String, String)>,
}

impl ChoixNouveau {
    /// The current group's service: that of the first chosen person.
    pub fn verrou(&self) -> Option<Service> {
        self.choisis.first().map(|(id, _)| service_de(id))
    }

    /// Can a chip (None: « Tout ») be tapped? Once a
    /// person is chosen, only their service's chip.
    pub fn puce_permise(&self, s: Option<Service>) -> bool {
        self.verrou().is_none_or(|v| s == Some(v))
    }

    /// Picks a chip; true if the filter changed. A chip without groups
    /// (or « Tout ») leaves group mode.
    pub fn choisir_filtre(&mut self, s: Option<Service>) -> bool {
        self.choisir_compte(s, None)
    }

    fn compte_permis(&self, s: Option<Service>, n: Option<u32>) -> bool {
        self.puce_permise(s) && self.choisis.first().is_none_or(|(id, _)| n.is_none_or(|n| n == comptes::numero_id(id)))
    }

    fn choisir_compte(&mut self, s: Option<Service>, n: Option<u32>) -> bool {
        if !self.compte_permis(s, n) || (self.filtre, self.compte) == (s, n) {
            return false;
        }
        self.catalogue = false;
        self.filtre = s;
        self.compte = n;
        if self.groupe && !self.groupe_offert() {
            self.groupe = false;
            self.choisis.clear();
        }
        true
    }

    /// « Créer un groupe » is only offered on the chip of a single service
    /// that can create groups (never on « Tout »).
    pub fn groupe_offert(&self) -> bool {
        self.filtre.is_some_and(Service::cree_groupes)
    }

    /// Enters or leaves group mode (chosen people are forgotten).
    pub fn basculer_groupe(&mut self) {
        if self.groupe {
            self.groupe = false;
            self.choisis.clear();
        } else if self.groupe_offert() {
            self.groupe = true;
        }
    }

    pub fn est_choisi(&self, id: &str) -> bool {
        self.choisis.iter().any(|(i, _)| i == id)
    }

    /// Adds a person, or removes them if already chosen. The first
    /// one chosen sets the group's service (its chip is selected). False if
    /// refused (other service, group, service without groups).
    pub fn basculer(&mut self, id: &str, nom: &str) -> bool {
        if let Some(i) = self.choisis.iter().position(|(x, _)| x == id) {
            self.choisis.remove(i);
            return true;
        }
        let svc = service_de(id);
        if !self.montre_id(id) || !groupable(id) || self.choisis.len() >= 50 {
            return false;
        }
        self.choisis.push((id.to_string(), nom.to_string()));
        self.filtre = Some(svc);
        true
    }

    /// The check circle (or a right-click) on someone: group mode starts
    /// with them, on their service (its chip chosen), from any chip,
    /// « Tout » included; already in a group of that service, they're added
    /// or removed. False if the person can't be in a new group.
    pub fn commencer(&mut self, id: &str, nom: &str) -> bool {
        if !groupable(id) {
            return false;
        }
        let svc = service_de(id);
        if self.groupe && self.verrou().is_none_or(|v| v == svc) {
            return self.basculer(id, nom);
        }
        self.groupe = true;
        self.filtre = Some(svc);
        self.compte = None;
        self.choisis = vec![(id.to_string(), nom.to_string())];
        true
    }

    /// Are this service's results (and bridge search) shown?
    pub fn montre(&self, svc: Service) -> bool {
        self.filtre.is_none_or(|f| f == svc) && (!self.groupe || svc.cree_groupes())
    }

    fn montre_id(&self, id: &str) -> bool {
        let svc = service_de(id);
        self.montre(svc) && self.compte_permis(Some(svc), Some(comptes::numero_id(id)))
            && self.compte.is_none_or(|n| n == comptes::numero_id(id))
    }

    /// The members for `create_group`: ids without the service prefix.
    pub fn membres(&self) -> Vec<String> {
        self.choisis.iter().map(|(id, _)| id[service_de(id).prefixe().len()..].to_string()).collect()
    }

    /// The « Créer » button: at least two people.
    pub fn pret(&self) -> bool {
        self.groupe && self.choisis.len() >= 2
    }
}

/// The second step of a new group: its photo (a local square JPEG), the
/// mood and quick emoji (Jasette's own), and the last photo error.
#[derive(Default)]
pub(super) struct GroupeNeuf {
    pub details: bool,
    pub photo: Option<PathBuf>,
    pub mood: Option<&'static str>,
    pub emoji: Option<String>,
    pub erreur: Option<String>,
}

/// The mood and quick emoji for the group a bridge is creating: put on it
/// when the bridge opens it (`conversation`, `open`), within 2 minutes.
pub(super) struct GroupeAttendu {
    pub service: Service,
    pub compte: Option<u32>,
    pub mood: Option<&'static str>,
    pub emoji: Option<String>,
    /// A photo the service can't take: seen only in Jasette (src/fiche_groupe.rs).
    pub photo_locale: Option<PathBuf>,
    pub depuis: Instant,
}

/// A chip's height (and the side of an unselected service chip).
const HAUT_PUCE: f32 = 28.;
const ECART_PUCES: f32 = 4.;
const LOGO_PUCE: f32 = 18.;
/// The room for chips: the list (370 px) minus its margins (2 × 14 px).
const LARGEUR_PUCES: f32 = 342.;

/// The estimated width of a chip's text (13 px; the EGA font is wider).
fn largeur_texte(texte: &str) -> f32 {
    texte.chars().count() as f32 * if th().ega { 8. } else { 7. }
}

/// The number of lines of service chips (they wrap):
/// « Tout » with its text, services as round icons, the chosen
/// service with its name. Used for the header height.
fn lignes_puces(filtre: Option<Service>, services: &[(Service, Option<u32>)], largeur: f32) -> usize {
    let tout = 20. + largeur_texte(t("Tout"));
    let mut lignes = 1;
    let mut x = tout;
    for &(s, n) in services {
        let l = if n.is_some() || filtre == Some(s) {
            20. + LOGO_PUCE + 6. + largeur_texte(&comptes::nom_numero(s.court(), n))
        } else { HAUT_PUCE };
        if x + ECART_PUCES + l > largeur {
            lignes += 1;
            x = l;
        } else {
            x += ECART_PUCES + l;
        }
    }
    lignes
}

/// A chip: service (with its logo), « Tout » or a chosen person.
pub(super) fn puce(id: impl Into<gpui::ElementId>, actif: bool, permise: bool) -> gpui::Stateful<Div> {
    div()
        .id(id)
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(6.))
        .h(px(HAUT_PUCE))
        .px(px(10.))
        .rounded(rayon(999.))
        .border_1()
        .border_color(if actif { th().accent } else { th().trait_fin })
        .bg(if actif { th().choisi } else { th().champ })
        .text_size(px(13.))
        .text_color(if actif {
            th().accent
        } else if permise {
            th().texte_fort
        } else {
            th().texte_pale
        })
        .when(actif, |d| d.font_weight(FontWeight::SEMIBOLD))
        // EGA: no transparency, the pale text is enough.
        .when(!permise && !th().ega, |d| d.opacity(0.45))
        .when(permise, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
}

impl Jasette {
    /// Opens « Nouveau message » on the current account, otherwise « Tout ».
    pub(super) fn basculer_nouveau(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.nouveau_ouvert = !self.nouveau_ouvert;
        self.choix_nouveau = ChoixNouveau::default();
        self.groupe_neuf = GroupeNeuf::default();
        self.nom_groupe.update(cx, |s, cx| s.set_value("", window, cx));
        if self.nouveau_ouvert {
            if let Vue::Service(s, Some(n)) = self.vue {
                self.choix_nouveau.choisir_compte(Some(s), Some(n));
            }
            self.numero.update(cx, |s, cx| s.focus(window, cx));
        }
        self.chercher_nouveau();
    }

    /// Closes « Nouveau message » (after a choice).
    pub(super) fn fermer_nouveau(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.nouveau_ouvert = false;
        self.choix_nouveau = ChoixNouveau::default();
        self.groupe_neuf = GroupeNeuf::default();
        self.numero.update(cx, |s, cx| s.set_value("", window, cx));
        self.nom_groupe.update(cx, |s, cx| s.set_value("", window, cx));
    }

    /// Is the service connected (does it have its chip)?
    pub(super) fn service_connecte(&self, s: Service) -> bool {
        if s == Service::GoogleMessages { self.etat.associe() } else { self.meta(s).etat.associe() }
    }

    fn service_cherche(&self, s: Service) -> bool {
        if s == Service::GoogleMessages { self.etat == Etat::Pret } else { self.meta(s).etat == Etat::Pret }
    }

    /// Restarts people search in the bridges: only those of
    /// the chosen chip (and, in group mode, those that can create a group).
    pub(super) fn chercher_nouveau(&mut self) {
        self.resultats_meta.clear();
        self.resultats_compte.clear();
        let texte = self.nouveau_texte.clone();
        if self.choix_nouveau.catalogue || !self.nouveau_ouvert || texte.chars().count() < 2 || est_numero(&texte) {
            return;
        }
        for svc in self.reglages.services_ordonnes() {
            if self.choix_nouveau.montre(svc) && self.service_cherche(svc) {
                let mut cmd = json!({"cmd": "search", "text": texte});
                if let Some(n) = self.choix_nouveau.compte {
                    cmd["compte"] = json!(n.to_string());
                }
                self.commande_svc(svc, cmd);
            }
        }
    }

    /// Sends `create_group` to the chosen service's bridge, then closes the screen:
    /// the bridge answers with the conversation (open), which opens.
    fn creer_groupe(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(svc) = self.choix_nouveau.verrou().filter(|_| self.choix_nouveau.pret()) else {
            return;
        };
        let nom = if svc.nomme_groupes() { self.nom_groupe.read(cx).value().trim().to_string() } else { String::new() };
        let mut cmd = json!({"cmd": "create_group", "members": self.choix_nouveau.membres(), "name": nom});
        // The photo (client mode: uploaded first, src/distant.rs).
        if let Some(p) = self.groupe_neuf.photo.as_ref().filter(|_| PHOTO_GROUPE.contains(&svc)) {
            cmd["photo"] = Value::String(p.to_string_lossy().into_owned());
        }
        let (mood, emoji) = (self.groupe_neuf.mood, self.groupe_neuf.emoji.clone());
        let photo_locale = self.groupe_neuf.photo.clone().filter(|_| !PHOTO_GROUPE.contains(&svc));
        self.groupe_attendu = (mood.is_some() || emoji.is_some() || photo_locale.is_some())
            .then(|| GroupeAttendu { service: svc, compte: self.choix_nouveau.compte, mood, emoji, photo_locale, depuis: Instant::now() });
        self.commande_svc(svc, cmd);
        self.fermer_nouveau(window, cx);
    }

    /// A group the bridge just opened: the mood, quick emoji (and local photo) chosen when
    /// creating it, if it's the one (same service, within 2 minutes).
    pub(super) fn appliquer_groupe_attendu(&mut self, id: &str) {
        let Some(g) = self.groupe_attendu.as_ref() else { return };
        if g.depuis.elapsed() > Duration::from_secs(120) {
            self.groupe_attendu = None;
            return;
        }
        if !comptes::appartient(id, g.service, g.compte) || !self.conv(id).is_some_and(|c| c.group) {
            return;
        }
        let Some(g) = self.groupe_attendu.take() else { return };
        if g.mood.is_some() {
            self.poser_mood(id, g.mood);
        }
        if g.emoji.is_some() {
            self.poser_emoji_rapide(id, g.emoji);
        }
        if let Some(p) = g.photo_locale {
            self.poser_photo_locale_groupe(id, p);
        }
    }

    /// The group's photo: the file picker, then the square crop (512 px),
    /// off the UI thread (like a contact's photo, src/personne.rs).
    fn choisir_photo_groupe(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            let Ok(Ok(Some(chemins))) = choix.await else { return };
            let Some(src) = chemins.into_iter().next() else { return };
            let dossier = dossier_medias().join("groupes");
            let r = cx.background_executor().spawn(async move { personne::photo_carree(&src, &dossier) }).await;
            let _ = this.update(cx, |this, cx| {
                match r {
                    Ok(p) => {
                        this.groupe_neuf.photo = Some(p);
                        this.groupe_neuf.erreur = None;
                    }
                    Err(e) => this.groupe_neuf.erreur = Some(format!("{} : {e}", t("Image illisible"))),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// Under the « À : » field: the service chips, « Créer un groupe », the
    /// chosen people and the « Créer » button. Returns the element and its height.
    pub(super) fn entete_nouveau(&self, cx: &mut Context<Self>) -> (Div, f32) {
        let choix = &self.choix_nouveau;
        let mut col = div().flex().flex_col().px(px(14.));
        let mut haut = 0.;
        // The service chips: All, then each connected service, as
        // round icons; the chosen chip also shows its name. They wrap
        // rather than scroll (narrow panel, many services).
        // Not Claude: one never starts a conversation with it (serveur/claude.go).
        let services = self.par_compte(self.reglages.services_ordonnes().into_iter()
            .filter(|s| *s != Service::Claude && self.service_connecte(*s)));
        let libelles: Vec<_> = services.iter().map(|&(s, n)| (s, self.rang_compte(s, n))).collect();
        let lignes = lignes_puces(choix.filtre, &libelles, LARGEUR_PUCES);
        let mut rangee = div()
            .id("nv-services")
            .flex()
            .flex_row()
            .flex_wrap()
            .items_center()
            .gap(px(ECART_PUCES))
            .pb(px(8.))
            .child(
                puce("nv-tout", choix.filtre.is_none(), choix.puce_permise(None)).child(t("Tout")).on_click(cx.listener(
                    |this, _, _, cx| {
                        if this.choix_nouveau.choisir_filtre(None) {
                            this.chercher_nouveau();
                        }
                        cx.notify();
                    },
                )),
            );
        for (s, numero) in services {
            let choisie = choix.filtre == Some(s) && (numero.is_none() || choix.compte == numero);
            let nom = comptes::nom_numero(s.court(), self.rang_compte(s, numero));
            let etiquette = self.compte_numero(s, numero).map(|c| c.libelle()).unwrap_or_else(|| nom.clone());
            rangee = rangee.child(
                puce(SharedString::from(format!("nv-{}-{}", s.cle(), numero.unwrap_or(0))), choisie, choix.compte_permis(Some(s), numero))
                    .child(logo(s, LOGO_PUCE))
                    .when(choisie || numero.is_some(), |d| d.child(nom))
                    .when(!choisie && numero.is_none(), |d| d.w(px(HAUT_PUCE)).px(px(0.)).justify_center())
                    .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(etiquette.clone()).build(w, cx))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        if this.choix_nouveau.choisir_compte(Some(s), numero) {
                            this.chercher_nouveau();
                        }
                        cx.notify();
                    })),
            );
        }
        col = col.child(rangee);
        haut += 8. + lignes as f32 * HAUT_PUCE + (lignes - 1) as f32 * ECART_PUCES;
        // A short explanation when chips are disabled.
        let explication = choix.verrou().map(|s| if self.plusieurs_comptes(s) {
            ouverts::tr("Un groupe reste sur un seul compte", "A group stays on one account").to_owned()
        } else { t("Un groupe reste sur un seul service").to_owned() });
        // « Créer un groupe »: a row that toggles group mode.
        let offert = choix.groupe_offert();
        // Only on the chip of a service that can create groups.
        if offert || choix.groupe {
        col = col.child(
            div()
                .id("nv-groupe")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(8.))
                .h(px(44.))
                .rounded(rayon(12.))
                .when(choix.groupe, |d| d.bg(th().choisi))
                .when(offert, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
                .when(!offert && !th().ega, |d| d.opacity(0.5))
                .on_click(cx.listener(|this, _, window, cx| {
                    this.choix_nouveau.basculer_groupe();
                    if !this.choix_nouveau.groupe {
                        this.nom_groupe.update(cx, |s, cx| s.set_value("", window, cx));
                    }
                    this.chercher_nouveau();
                    cx.notify();
                }))
                .child(
                    div()
                        .size(px(30.))
                        .flex_none()
                        .rounded(rayon(999.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .bg(if choix.groupe { th().accent } else { th().champ })
                        .child(icone("users", 16., if choix.groupe { blanc(1.) } else { th().accent })),
                )
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .flex_1()
                        .min_w(px(0.))
                        .child(
                            div()
                                .truncate()
                                .text_color(if offert { th().texte_fort } else { th().texte_pale })
                                .font_weight(FontWeight::SEMIBOLD)
                                .child(t("Créer un groupe")),
                        )
                        .when(!offert, |d| {
                            d.child(
                                div()
                                    .truncate()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(t("Pas encore offert pour ce service")),
                            )
                        })
                        .when(offert && choix.groupe && choix.choisis.is_empty(), |d| {
                            d.child(
                                div()
                                    .truncate()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(t("Choisis les personnes du groupe")),
                            )
                        }),
                )
                .when(choix.groupe, |d| d.child(icone("x", 16., th().texte_pale))),
        );
        haut += 44.;
        }
        if let Some(e) = explication {
            col = col.child(div().px(px(8.)).pt(px(2.)).h(px(20.)).truncate().text_size(px(12.)).text_color(th().texte_pale).child(e));
            haut += 20.;
        }
        if !choix.groupe || choix.choisis.is_empty() {
            return (col, haut);
        }
        // The chosen people: one chip each, ✕ to remove.
        let mut gens = div().id("nv-choisis").flex().flex_row().items_center().gap(px(6.)).pt(px(6.)).pb(px(6.)).overflow_x_scroll();
        for (id, nom) in &choix.choisis {
            let svc = service_de(id);
            let photo = if svc == Service::GoogleMessages { cle_numero(&id[..]).and_then(|k| self.photos_numeros.get(&k)) } else { None };
            let cle = id.clone();
            gens = gens.child(
                puce(SharedString::from(format!("nv-choisi-{id}")), true, true)
                    .pl(px(3.))
                    .child(avatar(nom, "", false, photo, 22.))
                    .child(div().max_w(px(140.)).truncate().child(nom.clone()))
                    .child(icone("x", 14., th().accent))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.choix_nouveau.basculer(&cle, "");
                        cx.notify();
                    })),
            );
        }
        col = col.child(gens);
        haut += 42.;
        // « Suivant · n »: the group's photo, name, mood and emoji (second step).
        let pret = choix.pret();
        let mut bas = div().flex().flex_row().items_center().gap(px(8.)).pb(px(8.)).h(px(46.));
        bas = bas.child(div().flex_1().text_size(px(12.)).text_color(th().texte_pale).child(if pret {
            ""
        } else {
            t("Choisis au moins deux personnes")
        }));
        bas = bas.child(
            div()
                .id("nv-creer")
                .flex_none()
                .h(px(34.))
                .px(px(14.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .text_size(px(14.))
                .font_weight(FontWeight::SEMIBOLD)
                .bg(if pret { th().accent } else { th().champ })
                .text_color(if pret { blanc(1.) } else { th().texte_pale })
                .when(pret, |d| d.cursor_pointer())
                .child(format!("{} · {}", t("Suivant"), choix.choisis.len()))
                .on_click(cx.listener(|this, _, _, cx| {
                    if this.choix_nouveau.pret() {
                        this.groupe_neuf.details = true;
                    }
                    cx.notify();
                })),
        );
        col = col.child(bas);
        haut += 46.;
        (col, haut)
    }

    /// The choices under « Nouveau message »: existing conversations (all
    /// accounts), people found by the bridges, or a typed number;
    /// only those of the chosen chip. In group mode: people
    /// only, checked when chosen (tapping them adds
    /// or removes them).
    pub(super) fn suggestions(&self, cx: &mut Context<Self>) -> (Div, usize) {
        let q = plier(&self.nouveau_texte);
        let choix = &self.choix_nouveau;
        let groupe = choix.groupe;
        let mut boite = div().flex().flex_col().px(px(8.)).pb(px(10.));
        let mut n = 0;
        if !groupe && choix.filtre.is_none() {
            (boite, n) = self.liste_assistants(&q, cx);
            if choix.catalogue || q.is_empty() { return (boite, n); }
        }
        if q.is_empty() {
            return (boite, 0);
        }
        // `photo_el`: the avatar already built (ringed for a story, src/stories.rs), otherwise the photo.
        let ligne = |id: SharedString,
                     nom: String,
                     detail: String,
                     service: Service,
                     photo: Option<&PathBuf>,
                     choisi: bool,
                     rond: Option<AnyElement>,
                     photo_el: Option<AnyElement>| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(8.))
                .h(px(50.))
                .rounded(rayon(12.))
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .when(choisi, |d| d.bg(th().choisi))
                .child(
                    div()
                        .relative()
                        .child(photo_el.unwrap_or_else(|| avatar(&nom, "", false, photo, 36.)))
                        .child(div().absolute().right(px(-3.)).bottom(px(-3.)).child(badge_service(service, 15.))),
                )
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .flex_1()
                        .min_w(px(0.))
                        .child(div().truncate().text_color(th().texte_fort).child(nom))
                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                )
                .when_some(rond, |d, r| d.child(r))
        };
        // Conversations that already exist (not groups). The person can be
        // checked (a group starts) when the conversation's id gives them
        // (membre_de_conv); in group mode, only those, and a click checks them.
        let mut membres_vus: HashSet<String> = HashSet::new();
        {
            let existantes: Vec<&Conv> = self
                .convs
                .iter()
                .chain(self.archives.iter())
                .filter(|c| {
                    !c.group
                        && !c.large
                        && service_de(&c.id) != Service::Claude
                        && choix.montre_id(&c.id)
                        && !self.privee(&c.id)
                        && (!groupe || membre_de_conv(c).is_some_and(|m| groupable(&m) || service_de(&c.id) == Service::GoogleMessages))
                        && (plier(&c.name).contains(&q) || plier(&self.nom_affiche(c)).contains(&q) || c.members.iter().any(|m| plier(m).contains(&q)))
                })
                .take(if groupe { 12 } else { 4 })
                .collect();
            for c in existantes {
                let id = c.id.clone();
                let s = service_de(&c.id);
                let nom = self.nom_affiche(c);
                let membre = membre_de_conv(c).filter(|m| groupable(m));
                if let Some(m) = &membre {
                    membres_vus.insert(m.clone());
                }
                let choisi = membre.as_ref().is_some_and(|m| groupe && choix.est_choisi(m));
                let rond = membre.as_ref().map(|m| self.rond_coche(format!("coche-{id}"), m.clone(), nom.clone(), cx));
                // Ringed if the contact has a story: clicking the ring opens it.
                let photo_el = self.story_de(c).is_some().then(|| {
                    let a = self.avatar_story(c, 36., |t| avatar(&nom, "", false, self.photo_conv(c), t));
                    self.avatar_story_cliquable(format!("story-sugg-{}", c.id), c, a, cx)
                });
                let membre_d = membre.clone();
                let nom_d = nom.clone();
                boite = boite.child(
                    ligne(SharedString::from(format!("sugg-{}", c.id)), nom.clone(), self.nom_numero(&c.id, s.nom()), s, self.photo_conv(c), choisi, rond, photo_el)
                        .when_some(membre.clone(), |d, m| {
                            let nom_c = nom.clone();
                            d.on_mouse_down(MouseButton::Right, cx.listener(move |this, _, window, cx| {
                                Self::commencer_membre(this, &m, &nom_c, window, cx);
                                cx.notify();
                            }))
                        })
                        .on_click(cx.listener(move |this, _, window, cx| {
                            if this.choix_nouveau.groupe {
                                if let Some(m) = &membre_d {
                                    Self::choisir_membre(this, m, &nom_d, window, cx);
                                }
                            } else {
                                this.fermer_nouveau(window, cx);
                                this.vue = Vue::Tout;
                                this.galerie = None;
                                this.choisir(id.clone());
                            }
                            cx.notify();
                        })),
                );
                n += 1;
            }
        }
        // People found by the bridges (in group mode, even with a conversation here).
        let trouvees: Vec<&(String, String)> = self
            .resultats_meta
            .iter()
            .filter(|(id, _)| {
                choix.montre_id(id)
                    && !(groupe && id_groupe(id))
                    && (groupe || self.conv(id).is_none())
                    && !membres_vus.contains(id)
            })
            .collect();
        let services: Vec<Service> = trouvees.iter().map(|(id, _)| service_de(id)).collect();
        for i in part_egale(&services, if groupe { 12 } else { 8 }) {
            let (id, nom) = trouvees[i];
            let svc = services[i];
            let fbid = id[svc.prefixe().len()..].to_string();
            let detail = match svc {
                Service::Instagram => t("Nouvelle conversation Instagram").to_string(),
                Service::GoogleMessages => format!("{} · {id}", t("Contact")),
                Service::WhatsApp => t("Nouvelle conversation WhatsApp").to_string(),
                Service::Signal => t("Nouvelle conversation Signal").to_string(),
                Service::X => t("Nouvelle conversation X").to_string(),
                Service::Telegram => t("Nouvelle conversation Telegram").to_string(),
                Service::Bluesky => t("Nouvelle conversation Bluesky").to_string(),
                Service::Discord => t("Nouvelle conversation Discord").to_string(),
                Service::Reddit => t("Nouvelle conversation Reddit").to_string(),
                Service::Threads => t("Nouvelle conversation Threads").to_string(),
                Service::TikTok => t("Nouvelle conversation TikTok").to_string(),
                Service::LinkedIn => t("Nouvelle conversation LinkedIn").to_string(),
                Service::Sms => t("Nouveau SMS via le téléphone").to_string(),
                Service::IMessage => t("Nouvelle conversation iMessage").to_string(),
                Service::Messenger => t("Nouvelle conversation Messenger").to_string(),
                _ => format!("{} · {}", crate::ouverts::tr("Nouvelle conversation", "New conversation"), svc.court()),
            };
            let detail = if groupe { svc.court().to_string() } else { detail };
            // Several accounts: the one that would write.
            let detail = match self.resultats_compte.get(id) {
                _ if self.plusieurs_comptes(svc) => self.nom_numero(id, svc.court()),
                Some(a) => format!("{} · {a}", svc.court()),
                None => detail,
            };
            // A phone contact: their photo, if they have one.
            let photo = if svc == Service::GoogleMessages { cle_numero(id).and_then(|k| self.photos_numeros.get(&k)) } else { None };
            let peut = groupable(id);
            let choisi = groupe && choix.est_choisi(id);
            let rond = peut.then(|| self.rond_coche(format!("coche-{id}"), id.clone(), nom.clone(), cx));
            let (cle, nom_c) = (id.clone(), nom.clone());
            let (cle_d, nom_d) = (id.clone(), nom.clone());
            boite = boite.child(
                ligne(SharedString::from(format!("sugg-{id}")), nom.clone(), detail, svc, photo, choisi, rond, None)
                .when(peut, |d| {
                    d.on_mouse_down(MouseButton::Right, cx.listener(move |this, _, window, cx| {
                        Self::commencer_membre(this, &cle_d, &nom_d, window, cx);
                        cx.notify();
                    }))
                })
                .on_click(cx.listener(
                    move |this, _, window, cx| {
                        if this.choix_nouveau.groupe {
                            Self::choisir_membre(this, &cle, &nom_c, window, cx);
                        } else {
                            this.commande_svc(svc, json!({"cmd": "new", "number": fbid}));
                            this.fermer_nouveau(window, cx);
                        }
                        cx.notify();
                    },
                )),
            );
            n += 1;
        }
        // A number (with the country code for WhatsApp and Signal): Google, WhatsApp, Signal.
        if est_numero(&self.nouveau_texte) {
            for (svc, compte) in self.par_compte([Service::GoogleMessages, Service::Sms, Service::WhatsApp, Service::Signal]) {
                let dispo = if svc == Service::GoogleMessages { self.etat.associe() } else { self.meta(svc).etat == Etat::Pret };
                if !dispo || !choix.montre(svc) {
                    continue;
                }
                let numero = self.nouveau_texte.clone();
                let (id, texte) = match svc {
                    Service::Sms => ("sugg-phone-sms", t("Nouveau SMS via le téléphone")),
                    Service::GoogleMessages => ("sugg-sms", t("Nouveau message par Google Messages")),
                    Service::WhatsApp => ("sugg-wa", t("Nouveau message par WhatsApp")),
                    _ => ("sugg-signal", t("Nouveau message par Signal")),
                };
                let cible = compte.or_else(|| self.comptes_de(svc).first().map(comptes::CompteServ::numero));
                let adresse = match cible {
                    Some(n) if n > 1 => format!("{n}~{numero}"),
                    _ => numero.clone(),
                };
                let cle = format!("{}{adresse}", svc.prefixe());
                if !choix.montre_id(&cle) { continue; }
                let id = format!("{id}-{}", compte.unwrap_or_default());
                let choisi = groupe && choix.est_choisi(&cle);
                let detail = self.nom_numero(&cle, if groupe { svc.court() } else { texte });
                let rond = groupable(&cle).then(|| self.rond_coche(format!("coche-{id}"), cle.clone(), numero.clone(), cx));
                let (cle_d, nom_d) = (cle.clone(), numero.clone());
                boite = boite.child(ligne(id.into(), numero.clone(), detail, svc, None, choisi, rond, None)
                .when(groupable(&cle), |d| {
                    d.on_mouse_down(MouseButton::Right, cx.listener(move |this, _, window, cx| {
                        Self::commencer_membre(this, &cle_d, &nom_d, window, cx);
                        cx.notify();
                    }))
                })
                .on_click(cx.listener(
                    move |this, _, window, cx| {
                        if this.choix_nouveau.groupe {
                            Self::choisir_membre(this, &cle, &numero, window, cx);
                        } else {
                            this.commande_svc(svc, json!({"cmd": "new", "number": adresse}));
                            this.fermer_nouveau(window, cx);
                        }
                        cx.notify();
                    },
                )));
                n += 1;
            }
        }
        (boite, n)
    }

    /// Group mode: adds (or removes) a person; the first one sets the
    /// service, and search then happens only there. The field clears to
    /// search for the next one.
    fn choisir_membre(this: &mut Self, id: &str, nom: &str, window: &mut Window, cx: &mut Context<Self>) {
        let avant = this.choix_nouveau.filtre;
        let deja = this.choix_nouveau.est_choisi(id);
        if this.choix_nouveau.basculer(id, nom) && !deja {
            this.numero.update(cx, |s, cx| {
                s.set_value("", window, cx);
                s.focus(window, cx);
            });
        }
        if this.choix_nouveau.filtre != avant {
            this.chercher_nouveau();
        }
    }

    /// « Nouveau groupe », the second step, in place of the field, the chips
    /// and the suggestions: the photo (sent to the service when its bridge
    /// can, PHOTO_GROUPE), the name, the members, then Jasette's own Mood
    /// and quick emoji, and « Créer le groupe ». Returns it and its height.
    pub(super) fn vue_groupe_neuf(&self, cx: &mut Context<Self>) -> (Div, f32) {
        let choix = &self.choix_nouveau;
        let g = &self.groupe_neuf;
        let svc = choix.verrou().unwrap_or(Service::GoogleMessages);
        // The photo: sent to the service if it can take it, otherwise seen only in Jasette.
        let photo_service = PHOTO_GROUPE.contains(&svc);
        let mut col = div().flex().flex_col().gap(px(12.)).px(px(14.)).pb(px(12.));
        let mut haut = 12.;
        // Back, title, the service's logo.
        col = col.child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(8.))
                .h(px(32.))
                .child(
                    div()
                        .id("gn-retour")
                        .size(px(30.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .rounded(rayon(999.))
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(icone("arrow-left", 18., th().texte_fort))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.groupe_neuf.details = false;
                            cx.notify();
                        })),
                )
                .child(div().flex_1().text_size(px(16.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(match self.rang_compte(svc, choix.compte) {
                    Some(n) => format!("{} · {} ({n})", t("Nouveau groupe"), svc.court()),
                    None => t("Nouveau groupe").to_owned(),
                }))
                .child(logo(svc, 20.)),
        );
        haut += 32. + 12.;
        // The photo: a big round, « + » to choose it.
        let nom_groupe = self.nom_groupe.read(cx).value().trim().to_string();
        let rond = div()
            .id("gn-photo")
            .relative()
            .size(px(96.))
            .cursor_pointer()
            .on_click(cx.listener(|this, _, _, cx| {
                this.choisir_photo_groupe(cx);
                cx.notify();
            }))
            .child(match &g.photo {
                Some(p) => avatar(&nom_groupe, "", false, Some(p), 96.),
                None => div()
                    .size(px(96.))
                    .rounded(rayon(999.))
                    .bg(th().champ)
                    .border_1()
                    .border_color(th().trait_fin)
                    .flex()
                    .items_center()
                    .justify_center()
                    .child(icone("users", 40., th().accent))
                    .into_any_element(),
            })
            .child(
                div()
                    .absolute()
                    .right(px(0.))
                    .bottom(px(0.))
                    .size(px(30.))
                    .rounded(rayon(999.))
                    .bg(th().accent)
                    .border_2()
                    .border_color(th().liste)
                    .flex()
                    .items_center()
                    .justify_center()
                    .child(icone("plus", 16., blanc(1.))),
            );
        let legende = if g.photo.is_some() {
            t("Changer la photo").to_string()
        } else {
            t("Ajouter une photo").to_string()
        };
        col = col.child(
            div()
                .flex()
                .flex_col()
                .items_center()
                .gap(px(6.))
                .child(rond)
                .child(div().text_size(px(12.)).text_color(th().accent).child(legende))
                .when(!photo_service, |d| {
                    d.child(
                        div()
                            .text_center()
                            .text_size(px(11.))
                            .text_color(th().texte_pale)
                            .child(t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)")),
                    )
                })
                .when_some(g.erreur.clone(), |d, e| d.child(div().text_size(px(12.)).text_color(c(DANGER)).child(e))),
        );
        haut += 96. + 6. + 18. + if g.erreur.is_some() { 24. } else { 0. } + if photo_service { 0. } else { 36. } + 12.;
        // The name, if the service takes one.
        if svc.nomme_groupes() {
            col = col.child(
                champ_rond()
                    .pl(px(12.))
                    .pr(px(6.))
                    .py(px(2.))
                    .child(Input::new(&self.nom_groupe).appearance(false).cleanable(true)),
            );
            haut += 40. + 12.;
        }
        // The members: me, then the chosen people.
        let titre = |s: String| div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(s);
        let mut gens = div().id("gn-membres").flex().flex_row().flex_wrap().gap(px(6.));
        gens = gens.child(puce("gn-moi", false, true).child(t("Moi")));
        for (id, nom) in &choix.choisis {
            gens = gens.child(
                puce(SharedString::from(format!("gn-m-{id}")), true, true).child(div().max_w(px(140.)).truncate().child(nom.clone())),
            );
        }
        let lignes = 1 + (choix.choisis.len() + 1) / 3;
        col = col.child(div().flex().flex_col().gap(px(6.)).child(titre(format!("{} · {}", t("Membres"), choix.choisis.len() + 1))).child(gens));
        haut += 20. + lignes as f32 * (HAUT_PUCE + 6.) + 12.;
        // The Mood (not in EGA): small cards, « Par défaut » first.
        if !th().ega {
            let mut cartes = div().id("gn-moods").flex().flex_row().flex_wrap().gap(px(6.));
            let options: Vec<Option<&'static mood::Mood>> = std::iter::once(None).chain(mood::MOODS.iter().map(Some)).collect();
            for m in options {
                let choisi = m.map(|m| m.id) == g.mood;
                let id = m.map(|m| m.id);
                let fond = div()
                    .w(px(48.))
                    .h(px(34.))
                    .rounded(rayon(8.))
                    .border_2()
                    .border_color(if choisi { th().accent } else { th().trait_fin })
                    .flex()
                    .flex_col()
                    .justify_end()
                    .items_end()
                    .p(px(4.));
                let fond = match m {
                    Some(m) => fond.bg(m.fond()).child(div().w(px(18.)).h(px(7.)).rounded(rayon(4.)).bg(m.envoye())),
                    None => fond.bg(th().fil).child(div().w(px(18.)).h(px(7.)).rounded(rayon(4.)).bg(th().accent)),
                };
                cartes = cartes.child(
                    div()
                        .id(SharedString::from(format!("gn-mood-{}", id.unwrap_or("defaut"))))
                        .flex()
                        .flex_col()
                        .items_center()
                        .gap(px(2.))
                        .w(px(52.))
                        .cursor_pointer()
                        .child(fond)
                        .child(
                            div()
                                .w_full()
                                .truncate()
                                .text_center()
                                .text_size(px(10.))
                                .text_color(if choisi { th().texte_fort } else { th().texte_pale })
                                .child(m.map(|m| m.nom()).unwrap_or(t("Par défaut"))),
                        )
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.groupe_neuf.mood = id;
                            cx.notify();
                        })),
                );
            }
            col = col.child(div().flex().flex_col().gap(px(6.)).child(titre(t("Ambiance").into())).child(cartes));
            haut += 20. + 3. * 54. + 12.;
        }
        // The quick emoji: none, or one of the usual ones.
        let mut emojis = div().id("gn-emojis").flex().flex_row().flex_wrap().gap(px(4.));
        let pastille = |cle: String, choisi: bool| {
            div()
                .id(SharedString::from(cle))
                .h(px(32.))
                .min_w(px(32.))
                .px(px(4.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .border_2()
                .border_color(if choisi { th().accent } else { hsla(0., 0., 0., 0.) })
                .hover(|s| s.bg(th().survol))
        };
        emojis = emojis.child(
            pastille("gn-emoji-aucun".into(), g.emoji.is_none())
                .px(px(8.))
                .text_size(px(12.))
                .text_color(th().texte_fort)
                .child(t("Aucun"))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.groupe_neuf.emoji = None;
                    cx.notify();
                })),
        );
        for (i, e) in mood::EMOJIS_RAPIDES.iter().enumerate() {
            let e = e.to_string();
            let choisi = g.emoji.as_deref() == Some(e.as_str());
            emojis = emojis.child(pastille(format!("gn-emoji-{i}"), choisi).child(mood::emoji_centre(&e, 18.)).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.groupe_neuf.emoji = Some(e.clone());
                    cx.notify();
                },
            )));
        }
        col = col.child(div().flex().flex_col().gap(px(6.)).child(titre(t("Emoji rapide").into())).child(emojis));
        haut += 20. + 3. * 36. + 12.;
        col = col.child(
            div()
                .text_size(px(11.))
                .text_color(th().texte_pale)
                .child(t("L’ambiance et l’emoji rapide sont visibles seulement pour toi dans Jasette. Tout le groupe voit le nom et la photo.")),
        );
        haut += 44.;
        col = col.child(
            div()
                .id("gn-creer")
                .h(px(40.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .bg(th().accent)
                .text_color(blanc(1.))
                .font_weight(FontWeight::SEMIBOLD)
                .child(format!("{} · {}", t("Créer le groupe"), choix.choisis.len() + 1))
                .on_click(cx.listener(|this, _, window, cx| {
                    this.creer_groupe(window, cx);
                    cx.notify();
                })),
        );
        haut += 40. + 12.;
        (col, haut)
    }

    /// The check circle (or a right-click) on a person: a group starts with
    /// them on their service, or they're added to (removed from) it.
    fn commencer_membre(this: &mut Self, id: &str, nom: &str, window: &mut Window, cx: &mut Context<Self>) {
        let avant = this.choix_nouveau.filtre;
        let n = this.choix_nouveau.choisis.len();
        let neuf = !this.choix_nouveau.groupe || this.choix_nouveau.verrou().is_some_and(|v| v != service_de(id));
        let ajoute = this.choix_nouveau.commencer(id, nom);
        if ajoute && this.plusieurs_comptes(service_de(id)) {
            this.choix_nouveau.compte = Some(comptes::numero_id(id));
        }
        if ajoute && (neuf || this.choix_nouveau.choisis.len() > n) {
            this.numero.update(cx, |s, cx| {
                s.set_value("", window, cx);
                s.focus(window, cx);
            });
        }
        if this.choix_nouveau.filtre != avant || neuf {
            this.chercher_nouveau();
        }
    }

    /// The check circle at the right of a person who can be in a group:
    /// clicking it starts (or adds to) a group, without opening anything.
    fn rond_coche(&self, cle: String, membre: String, nom: String, cx: &mut Context<Self>) -> AnyElement {
        let oui = self.choix_nouveau.groupe && self.choix_nouveau.est_choisi(&membre);
        div()
            .id(SharedString::from(cle))
            .size(px(28.))
            .flex_none()
            .flex()
            .items_center()
            .justify_center()
            .rounded(rayon(999.))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Créer un groupe avec cette personne (ou clic droit)")).build(w, cx))
            .child(
                div()
                    .size(px(22.))
                    .rounded(rayon(999.))
                    .border_2()
                    .border_color(if oui { th().accent } else { th().trait_fin })
                    .when(oui, |d| d.bg(th().accent))
                    .flex()
                    .items_center()
                    .justify_center()
                    .when(oui, |d| d.child(icone("check", 14., blanc(1.)))),
            )
            .on_click(cx.listener(move |this, _, window, cx| {
                cx.stop_propagation();
                Self::commencer_membre(this, &membre, &nom, window, cx);
                cx.notify();
            }))
            .into_any_element()
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn statut_assistants_connectes() {
        for (a, titre, attendu) in [
            (Assistant::Dot, "Blip", "Blip · Connecté"),
            (Assistant::Grok, "Nova", "Nova · Connecté"),
            (Assistant::Muse, "Muse · Meta", "Milo · Connecté"),
            (Assistant::Muse, "", "Milo · Connecté"),
            (Assistant::Muse, "Luna", "Luna · Connecté"),
        ] {
            assert_eq!(a.statut_connecte(titre, "Connecté"), attendu);
        }
    }

    #[test]
    fn avis_assistants() {
        assert_eq!(Avis::demande("muse", "relier", false), Some(Avis::Relier));
        assert_eq!(Avis::demande("grok-bot", "relier", false), None);
        assert_eq!(Avis::demande("dots", "deconnecter", false), None);
        assert_eq!(Avis::resultat(Some(3), true, true), None);
        assert_eq!(Avis::resultat(Some(43), false, false), Some(Avis::MuseVide));
        assert_eq!(Avis::resultat(Some(0), false, false), Some(Avis::Enregistre));
        assert_eq!(Avis::resultat(Some(0), false, true), Some(Avis::Connecte));
        assert_eq!(Avis::resultat(Some(1), false, true), Some(Avis::Echec));
    }

    #[test]
    fn actions_assistants_serveur() {
        assert_eq!(action_compte_ia(true, false, None), Some("Ajouter"));
        assert_eq!(action_compte_ia(true, false, Some(true)), Some("Connecter"));
        assert_eq!(action_compte_ia(true, false, Some(false)), Some("Déconnecter"));
        assert_eq!(action_compte_ia(false, false, Some(false)), None);
        assert_eq!(action_compte_ia(true, true, None), None);
    }

    #[test]
    fn contacts_ia() {
        assert_eq!(Assistant::externe("y:assistant:grok-bot"), Some(Assistant::Grok));
        assert_eq!(Assistant::externe("y:assistant:muse"), Some(Assistant::Muse));
        for id in ["y:assistant:dots", "y:claude", "w:muse", "k:bot", "y:grok"] {
            assert_eq!(Assistant::externe(id), None);
        }
        let mut liste = std::collections::BTreeSet::new();
        for a in Assistant::TOUS {
            assert!(a.infos().2.starts_with("https://"));
            a.basculer(&mut liste);
        }
        assert_eq!(liste.len(), 4);
        for id in ["x:1:2", "k:team:user", "e:!room:server", "y:claude", "w:123"] {
            assert!(!liste.contains(id));
        }
        Assistant::Grok.basculer(&mut liste);
        assert!(!liste.contains("grok-bot"));
        assert_eq!(liste.len(), 3);
        let mut choix = ChoixNouveau { catalogue: true, ..Default::default() };
        assert!(choix.choisir_filtre(Some(Service::Slack)));
        assert!(!choix.catalogue);
    }

    #[test]
    fn puces_compactes() {
        // Nine services as icons, « Tout » chosen: a single line; all twenty
        // (up to Slack, GroupMe and the open protocols) wrap, without scrolling.
        let tous: Vec<_> = ordonner_services(&[]).into_iter().map(|s| (s, None)).collect();
        assert_eq!(tous.len(), 24);
        assert_eq!(lignes_puces(None, &tous[..9], LARGEUR_PUCES), 1);
        assert_eq!(lignes_puces(None, &tous[..12], LARGEUR_PUCES), 2);
        assert!((2..=3).contains(&lignes_puces(None, &tous, LARGEUR_PUCES)));
        // A chosen service shows its name: the row wraps, without scrolling.
        assert!((2..=3).contains(&lignes_puces(Some(Service::GoogleMessages), &tous, LARGEUR_PUCES)));
        // Seven services, Signal chosen: everything fits.
        assert_eq!(lignes_puces(Some(Service::Signal), &tous[..7], LARGEUR_PUCES), 1);
    }

    #[test]
    fn profils_numeros_et_groupes() {
        for (service, premier, autre, suivant) in [
            (Service::WhatsApp, "w:17@s.whatsapp.net", "w:3~17@s.whatsapp.net", "w:3~18@s.whatsapp.net"),
            (Service::Signal, "s:+15550101", "s:3~+15550101", "s:3~+15550102"),
            (Service::Telegram, "t:u17", "t:3~u17", "t:3~u18"),
        ] {
            let mut choix = ChoixNouveau::default();
            assert!(choix.choisir_compte(Some(service), Some(3)));
            assert!(choix.montre_id(autre));
            assert!(!choix.montre_id(premier));
            choix.basculer_groupe();
            assert!(choix.basculer(autre, "A"));
            assert!(!choix.basculer(premier, "B"));
            assert!(choix.basculer(suivant, "B"));
            assert!(choix.membres().iter().all(|id| id.starts_with("3~")));
        }
        assert!(id_groupe("t:3~g17"));
    }

    #[test]
    fn messenger_compte_distinct() {
        let mut choix = ChoixNouveau::default();
        let service = Some(Service::Messenger);
        assert!(choix.choisir_compte(service, Some(2)));
        assert!(!choix.montre_id("m:17"));
        assert!(choix.montre_id("m:2~17"));
        assert!(!choix.montre_id("i:2~17"));
        choix.basculer_groupe();
        assert!(choix.basculer("m:2~17", "A"));
        assert!(!choix.choisir_compte(service, Some(1)));
        assert!(!choix.basculer("m:18", "B"));
        assert!(choix.basculer("m:2~18", "B"));
        assert_eq!(choix.membres(), ["2~17", "2~18"]);
        assert!(choix.pret());
    }

    #[test]
    fn puces_et_groupe() {
        let mut c = ChoixNouveau::default();
        assert!(c.filtre.is_none() && !c.groupe_offert(), "pas de groupe sur « Tout »");
        assert!(c.choisir_filtre(Some(Service::X)));
        assert!(!c.groupe_offert(), "X ne crée pas de groupe");
        c.basculer_groupe();
        assert!(!c.groupe);
        assert!(c.choisir_filtre(Some(Service::WhatsApp)));
        c.basculer_groupe();
        assert!(c.groupe);
        assert!(!c.montre(Service::X) && c.montre(Service::WhatsApp));
        // The first person sets the service.
        assert!(c.basculer("w:15145550101@s.whatsapp.net", "Ana"));
        assert!(c.filtre == Some(Service::WhatsApp));
        assert!(!c.puce_permise(None) && !c.puce_permise(Some(Service::Signal)));
        assert!(!c.choisir_filtre(Some(Service::Signal)));
        assert!(!c.basculer("s:+15145550102", "Bob"), "un seul service par groupe");
        assert!(!c.basculer("w:1203630000@g.us", "Un groupe"), "un groupe n'est pas une personne");
        assert!(c.basculer("w:+15145550103", "+15145550103"));
        assert!(c.pret());
        assert_eq!(c.membres(), vec!["15145550101@s.whatsapp.net".to_string(), "+15145550103".to_string()]);
        // Tapping them again removes them; nobody left: the chips come back.
        assert!(c.basculer("w:15145550101@s.whatsapp.net", ""));
        assert!(!c.pret());
        assert!(c.basculer("w:+15145550103", ""));
        assert!(c.choisis.is_empty() && c.puce_permise(None) && c.puce_permise(Some(Service::Signal)));
        // « Tout » (or a service without groups) leaves group mode.
        assert!(c.choisir_filtre(None));
        assert!(!c.groupe);
        // Leaving group mode forgets everyone.
        c.choisir_filtre(Some(Service::Messenger));
        c.basculer_groupe();
        c.basculer("m:100", "Cy");
        c.basculer_groupe();
        assert!(!c.groupe && c.choisis.is_empty());
    }

    #[test]
    fn commencer_un_groupe() {
        // From « Tout »: the group starts on the person's service.
        let mut c = ChoixNouveau::default();
        assert!(c.commencer("w:15145550101@s.whatsapp.net", "Ana"));
        assert!(c.groupe && c.filtre == Some(Service::WhatsApp));
        // Another person of that service: added; again: removed.
        assert!(c.commencer("w:15145550102@s.whatsapp.net", "Bob"));
        assert!(c.pret());
        assert!(c.commencer("w:15145550102@s.whatsapp.net", ""));
        assert_eq!(c.choisis.len(), 1);
        // Another service during a group: starts over there.
        assert!(c.commencer("t:u42", "Cy"));
        assert!(c.verrou() == Some(Service::Telegram));
        assert_eq!(c.choisis.len(), 1);
        // Never a group, nor a service without groups.
        let mut d = ChoixNouveau::default();
        assert!(!d.commencer("w:1203630000@g.us", "G") && !d.commencer("x:99", "X"));
        assert!(!d.groupe);
    }

    #[test]
    fn membres_des_conversations() {
        let conv = |id: &str, numero: &str, groupe: bool| -> Conv {
            serde_json::from_value(json!({"id": id, "name": "N", "number": numero, "group": groupe})).unwrap()
        };
        assert_eq!(membre_de_conv(&conv("42", "5145550101", false)).as_deref(), Some("5145550101"));
        assert_eq!(membre_de_conv(&conv("42", "", false)), None);
        assert_eq!(membre_de_conv(&conv("m:100", "", false)).as_deref(), Some("m:100"));
        assert_eq!(membre_de_conv(&conv("m:100", "", true)), None);
        assert_eq!(membre_de_conv(&conv("w:1514@s.whatsapp.net", "", false)).as_deref(), Some("w:1514@s.whatsapp.net"));
        assert_eq!(membre_de_conv(&conv("w:1203@g.us", "", false)), None);
        assert_eq!(membre_de_conv(&conv("t:u42", "", false)).as_deref(), Some("t:u42"));
        assert_eq!(membre_de_conv(&conv("t:g42", "", false)), None);
        assert_eq!(membre_de_conv(&conv("i:340282366", "", false)), None);
        assert_eq!(membre_de_conv(&conv("s:6f1c2c43-6c1f-4d0b-9e0c-0a1b2c3d4e5f", "", false)).as_deref(), Some("s:6f1c2c43-6c1f-4d0b-9e0c-0a1b2c3d4e5f"));
    }

    #[test]
    fn ids_de_groupe() {
        assert!(id_groupe("w:1203630000@g.us"));
        assert!(!id_groupe("w:15145550101@s.whatsapp.net"));
        assert!(id_groupe("t:g123") && id_groupe("t:c123") && !id_groupe("t:u123"));
        assert!(id_groupe("s:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="));
        assert!(!id_groupe("s:6f1c2c43-6c1f-4d0b-9e0c-0a1b2c3d4e5f"));
        assert!(!id_groupe("m:100") && !id_groupe("5145550101"));
    }

    #[test]
    fn services_de_groupe() {
        let avec: Vec<Service> = ordonner_services(&[]).into_iter().filter(|s| s.cree_groupes()).collect();
        assert_eq!(avec.len(), 9);
        assert!(Service::Mastodon.cree_groupes() && !Service::Mastodon.nomme_groupes());
        assert!(!Service::Slack.cree_groupes() && !Service::Irc.cree_groupes());
        assert!(!Service::X.cree_groupes() && !Service::Bluesky.cree_groupes());
        assert!(Service::Discord.cree_groupes() && Service::Discord.nomme_groupes());
        assert!(!Service::Threads.cree_groupes() && !Service::Instagram.nomme_groupes() && Service::WhatsApp.nomme_groupes());
    }

    /// Threads answers after Instagram: its people still show, at the end.
    #[test]
    fn part_de_chaque_service() {
        let (i, h) = (Service::Instagram, Service::Threads);
        let l = [vec![i; 10], vec![h; 3]].concat();
        assert_eq!(part_egale(&l, 8), [0, 1, 2, 3, 4, 10, 11, 12]);
        assert_eq!(part_egale(&l[..4], 8), [0, 1, 2, 3]);
        assert!(part_egale(&[], 8).is_empty());
        // A person without a conversation: the id goes back as is in `new`.
        assert!(service_de("h:nouveau:63000000001") == h);
        assert_eq!(&"h:nouveau:63000000001"[h.prefixe().len()..], "nouveau:63000000001");
    }
}
