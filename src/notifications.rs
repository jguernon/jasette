//! Read receipts, message notifications and quick replies.

use super::*;

impl Jasette {
    /// The notifications (Linux) of the conversations now read, here or
    /// elsewhere, are closed (and the dock's number with them).
    pub(super) fn fermer_notifs_lues(&self) {
        #[cfg(target_os = "linux")]
        notifs::fermer_si(|id| self.convs.iter().chain(self.archives.iter()).find(|c| c.id == id).is_some_and(|c| !c.unread));
    }

    pub(super) fn marquer_lu(&mut self, id: &str) {
        // Read: a large space no longer needs my attention.
        self.attention.remove(id);
        let mut lu = false;
        if let Some(conv) = self.convs.iter_mut().find(|c| c.id == id) {
            lu = conv.unread;
            conv.unread = false;
        }
        if lu && let Some(last) = self.messages.get(id).and_then(|l| l.iter().rev().find(|m| !m.from_me)) {
            self.commande(json!({"cmd": "read", "conv": id, "msg": last.id}));
        }
        self.fermer_notifs_lues();
    }

    /// A desktop notification; a click opens the conversation.
    /// A conversation's preview line (src/resume.rs): a photo without text,
    /// a bare address or a bridge placeholder become a friendly line. An
    /// empty preview: the last message in memory says what it was, if any.
    pub(crate) fn apercu_conv(&self, conv: &Conv) -> String {
        if conv.read_only && let Some(label) = nouveau::action_externe(&conv.id) {
            return if self.gere_assistants() { t("Connecter") } else { label }.to_owned();
        }
        let snap = service_de(&conv.id) == Service::Snapchat;
        if conv.preview.trim().is_empty()
            && let Some(m) = self.messages.get(&conv.id).and_then(|l| l.last()).filter(|m| m.time >= conv.time)
        {
            let c = m.apercu_canonique();
            if !c.is_empty() {
                return resume::texte(&c, m.from_me, m.kind == "admin", anglais());
            }
        }
        resume::conversation(&conv.preview, conv.from_me, snap, anglais())
    }

    pub(super) fn notifier(&self, m: &Msg) {
        // A private conversation never notifies (not even a neutral bubble).
        if !self.reglages.notifications || self.privee(&m.conv) {
            return;
        }
        // A message more than a day old given back by a bridge (a catch-up after a
        // reconnect: an X invite from 2024 notified as new): never notified.
        if m.time > 0 && m.time < maintenant_ms() - 24 * 3600 * 1000 {
            return;
        }
        // A muted conversation (src/sourdine.rs): neither bubble nor sound of
        // notification; everything else (unread, list) goes on as usual.
        // Spam (src/spam.rs) never notifies, even if its mute was lifted.
        if self.en_poubelle_a(&m.conv, m.time) || !spam::notification_permise(&self.reglages.spam, &self.reglages.sourdine, &m.conv, maintenant_ms()) {
            return;
        }
        let conv = self.conv(&m.conv);
        // A large space (Channels tab) never notifies, even a mention
        // or a reply to me: the tab's "@" badge is enough.
        if conv.is_some_and(|c| self.hors_boite(c)) {
            return;
        }
        // Promotions (automatic grouping) never notify.
        if conv.is_some_and(|c| self.en_promotions(c)) {
            return;
        }
        let nom = conv.map(|c| self.nom_affiche(c)).unwrap_or_else(|| "Jasette".into());
        let titre = match conv {
            Some(c) if c.group && !m.sender.is_empty() => format!("{} · {nom}", m.sender),
            _ => nom,
        };
        let corps = if !self.reglages.apercu {
            t("Nouveau message").into()
        } else {
            // A photo without text, a bare address…: a friendly line (src/resume.rs).
            let c = m.apercu_canonique();
            resume::texte(&c, m.from_me, m.kind == "admin", anglais())
        };
        // The person's avatar (contact photo if there is one), as the
        // notification image: GNOME and KDE show it through the image-path hint
        // (the -i icon is often replaced by the app's).
        // An automated sender (Codes, Promotions, Notices, src/groupes_auto.rs),
        // grouping on or off: its group's icon, as in the list.
        let groupe = conv.and_then(|c| self.groupe_detecte(c)).map(|g| (g, boite_groupes::fond_rvb(g, th().ega)));
        let photo = if groupe.is_some() {
            None
        } else {
            conv.and_then(|c| self.photo_conv(c))
                .or_else(|| self.avatars.get(&m.conv))
                .filter(|p| p.is_file())
                .map(|p| p.to_string_lossy().to_string())
        };
        // macOS: Notification Center, through osascript (no image or click).
        #[cfg(target_os = "macos")]
        {
            let _ = photo;
            std::thread::spawn(move || macos::notifier(&titre, &corps));
        }
        // Windows: a system notification (no click action).
        #[cfg(target_os = "windows")]
        std::thread::spawn(move || {
            let photo = image_notif(groupe, photo);
            windows::notifier(&titre, &corps, photo.as_deref());
        });
        // Linux (src/notifs.rs): a click opens, the buttons react or answer.
        #[cfg(target_os = "linux")]
        {
            let svc = service_de(&m.conv);
            // An automated sender (codes, promotions, notices) or a notice in
            // the thread: nothing to answer.
            let parle = groupe.is_none() && m.kind != "admin" && conv.is_some_and(|c| !c.read_only && !c.request);
            let reactions: Vec<&'static str> = match svc.reactions_permises() {
                _ if !parle || !svc.reactions_envoyables() => Vec::new(),
                Some(l) => l.to_vec(),
                None => vec!["❤️", "👍", "😂"],
            };
            let repondre = conv.filter(|_| parle).map(|c| reponse::Invite {
                nom: self.nom_affiche(c),
                texte: corps.clone(),
                service: svc.cle().into(),
                couleur: c.color.clone(),
                groupe: c.group,
                photo: photo.as_ref().map(PathBuf::from),
            });
            let (conv, msg) = (m.conv.clone(), m.id.clone());
            std::thread::spawn(move || {
                let image = image_notif(groupe, photo);
                // Snap: jasette_jasette; Flatpak: net.jasette.Jasette ([id_bureau]).
                notifs::montrer(notifs::Bulle { conv, msg, titre, corps, image, reactions, repondre }, &id_bureau(), anglais());
            });
        }
    }

    /// What was done on a notification (Linux). True: bring the window forward.
    #[cfg(target_os = "linux")]
    pub(super) fn geste_notif(&mut self, g: notifs::Geste) -> bool {
        match g {
            notifs::Geste::Ouvrir(id) => {
                self.section = None;
                self.galerie = None;
                self.vers_espace(&id);
                self.choisir(id);
                return true;
            }
            notifs::Geste::Reagir { conv, msg, emoji } => {
                self.poser_reaction(&conv, &msg, &emoji);
                self.marquer_lu(&conv);
            }
            notifs::Geste::Repondre { conv, texte } => {
                // The open thread keeps its place if the answer goes elsewhere.
                let descendre = self.descendre;
                let tmp = self.en_attente(&conv, texte.clone(), String::new(), Vec::new());
                if self.choisie.as_deref() != Some(conv.as_str()) {
                    self.descendre = descendre;
                }
                if self.etat_de(service_de(&conv)) == Etat::Pret {
                    self.reponses_notif.insert(tmp.clone(), conv.clone());
                    self.commande(json!({"cmd": "send", "conv": conv, "text": texte, "tmp_id": tmp}));
                    self.son_envoi(&conv, false);
                } else {
                    // Not connected: kept in the thread as failed (« Réessayer »).
                    if let Some(m) = self.messages.get_mut(&conv).and_then(|l| l.iter_mut().find(|m| m.tmp_id == tmp)) {
                        m.status = "ÉCHEC".into();
                    }
                    self.notifier_echec(&conv);
                }
                self.marquer_lu(&conv);
            }
        }
        false
    }

    /// An answer sent from a notification did not leave: nobody is looking at
    /// the thread, so another notification says it.
    #[cfg(target_os = "linux")]
    pub(super) fn notifier_echec(&self, conv: &str) {
        let nom = self.conv(conv).map(|c| self.nom_affiche(c)).unwrap_or_else(|| "Jasette".into());
        let corps = if anglais() { "Your reply was not sent. Open the conversation to try again." } else { "Ta réponse n'est pas partie. Ouvre la conversation pour réessayer." };
        let b = notifs::Bulle { conv: conv.into(), msg: String::new(), titre: nom, corps: corps.into(), image: None, reactions: Vec::new(), repondre: None };
        std::thread::spawn(move || notifs::montrer(b, &id_bureau(), anglais()));
    }
}
