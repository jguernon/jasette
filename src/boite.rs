//! Inbox, unread counts, archives and conversation removal.

use super::*;

impl Jasette {
    pub(super) fn conv(&self, id: &str) -> Option<&Conv> {
        self.convs.iter().chain(self.archives.iter()).chain(self.fantomes.iter()).find(|c| c.id == id)
    }

    /// A marked conversation that isn't loaded: shown from the cache.
    pub(super) fn est_fantome(&self, id: &str) -> bool {
        self.fantomes.iter().any(|c| c.id == id)
    }

    /// The service is ready or connecting: its conversations
    /// are coming ("loading…" rather than "disconnected").
    pub(super) fn service_en_route(&self, svc: Service) -> bool {
        if svc == Service::GoogleMessages {
            return matches!(self.etat, Etat::Pret | Etat::Connexion | Etat::Reconnexion | Etat::Demarrage);
        }
        let m = self.meta(svc);
        !m.absent
            && (matches!(m.etat, Etat::Pret | Etat::Connexion | Etat::Reconnexion)
                || (m.etat == Etat::Demarrage && m.pont.is_some() && m.deja_connu(svc)))
    }

    /// Marked ids: Head, favorites, pinned, Jasette archives.
    fn ids_marques(&self) -> Vec<String> {
        let r = &self.reglages;
        let mut ids: Vec<String> = Vec::new();
        for id in r.head.iter().chain(&r.etoiles).chain(&r.epingles).chain(&r.archives).chain(&r.privees) {
            if !ids.contains(id) {
                ids.push(id.clone());
            }
        }
        ids
    }

    /// Keeps the cache of marked conversations up to date (name, service, copied
    /// avatar, date, preview) and rebuilds ghosts for the missing ones.
    /// Only writes settings if the cache changes; never removes a mark.
    pub(super) fn maj_cache_marques(&mut self) {
        let ids = self.ids_marques();
        let mut change = false;
        let dossier = dossier_donnees().join("marques-avatars");
        for id in &ids {
            let Some(c) = self.convs.iter().chain(self.archives.iter()).find(|c| &c.id == id) else { continue };
            let ancien = self.reglages.marques_cache.get(id).cloned().unwrap_or_default();
            let mut e = ConvMarquee {
                nom: c.name.clone(),
                service: service_de(id).cle().to_string(),
                time: c.time,
                apercu: c.preview.clone(),
                groupe: c.group,
                color: c.color.clone(),
                avatar: ancien.avatar.clone(),
                avatar_source: ancien.avatar_source.clone(),
            };
            // The avatar: copied into the data folder, only if it changed.
            if let Some(source) = self.photo_propre(c).cloned()
                && !source.starts_with(&dossier)
                && e.avatar_source.as_ref() != Some(&source)
            {
                let nom: String = id.chars().map(|x| if x.is_ascii_alphanumeric() { x } else { '_' }).collect();
                let ext = source.extension().and_then(|x| x.to_str()).unwrap_or("img");
                let cible = dossier.join(format!("{nom}.{ext}"));
                if std::fs::create_dir_all(&dossier).is_ok() && std::fs::copy(&source, &cible).is_ok() {
                    e.avatar = Some(cible);
                    e.avatar_source = Some(source);
                }
            }
            if e != ancien {
                self.reglages.marques_cache.insert(id.clone(), e);
                change = true;
            }
        }
        // A conversation no longer marked anywhere: its entry and its copy go.
        let orphelins: Vec<String> = self.reglages.marques_cache.keys().filter(|k| !ids.contains(k)).cloned().collect();
        for k in orphelins {
            if let Some(e) = self.reglages.marques_cache.remove(&k)
                && let Some(a) = e.avatar
            {
                let _ = std::fs::remove_file(a);
            }
            change = true;
        }
        if change {
            self.reglages.garder();
        }
        // Ghosts: the marked ones that aren't loaded.
        let mut fantomes = Vec::new();
        for id in &ids {
            if self.convs.iter().chain(self.archives.iter()).any(|c| &c.id == id) {
                continue;
            }
            let svc = service_de(id);
            let e = self.reglages.marques_cache.get(id).cloned().unwrap_or_default();
            let etat = t(if self.service_en_route(svc) { "chargement…" } else { "déconnecté" });
            let apercu = if e.apercu.is_empty() { etat.to_string() } else { format!("{etat} · {}", e.apercu) };
            let v = json!({"id": id, "name": e.nom, "preview": apercu, "time": e.time, "group": e.groupe, "color": e.color});
            if let Ok(c) = serde_json::from_value::<Conv>(v) {
                fantomes.push(c);
            }
            if let Some(a) = e.avatar
                && !self.avatars.contains_key(id)
                && a.is_file()
            {
                self.avatars.insert(id.clone(), a);
            }
        }
        self.fantomes = fantomes;
    }

    /// Unread in the inbox (without Jasette archives or hidden services).
    pub(super) fn non_lus(&self) -> usize {
        self.convs
            .iter()
            .filter(|c| {
                c.unread
                    && !self.reglages.archivee_jasette(&c.id)
                    && !self.privee(&c.id)
                    && !self.ecartee(&c.id)
                    && !self.reglages.service_cache(service_de(&c.id))
                    && !self.hors_boite(c)
                    // Promotions (automatic grouping) don't count.
                    && !self.en_promotions(c)
            })
            .count()
    }

    pub(super) fn hors_boite(&self, c: &Conv) -> bool {
        hors_boite(c)
    }

    /// Opening a large space from elsewhere (notification): through the
    /// Groups tab, at the parent (server, community…) that contains it.
    pub(super) fn vers_espace(&mut self, id: &str) {
        if let Some(c) = self.conv(id).filter(|c| c.large) {
            let cle = groupes::cle_parent(c);
            self.serveur_ouvert = (!cle.is_empty()).then_some(cle);
            self.vue = Vue::Groupes;
        }
    }

    /// An unread mention or reply to me in a large space.
    pub(super) fn mentions_groupes(&self) -> bool {
        self.convs.iter().any(|c| c.large && c.unread && !self.privee(&c.id) && !self.ecartee(&c.id) && (c.mentions > 0 || self.attention.contains(&c.id)))
    }

    /// Unread large spaces (the Groups tab badge); 0 without
    /// « Pastille sur l'onglet Canaux » (Badge on the Channels tab) (neither number nor "@").
    pub(super) fn non_lus_groupes(&self) -> usize {
        if !self.reglages.pastille_canaux {
            return 0;
        }
        self.convs.iter().filter(|c| c.large && c.unread && !self.privee(&c.id) && !self.ecartee(&c.id)).count()
    }

    /// Unread archives (the Archives tab badge, as on
    /// Android: without hidden services); 0 without « Pastille sur l'onglet Archives ».
    pub(super) fn non_lus_archives(&self) -> usize {
        if !self.reglages.pastille_archives {
            return 0;
        }
        self.toutes_archives()
            .iter()
            .filter(|c| c.unread && !self.reglages.service_cache(service_de(&c.id)))
            .count()
    }

    /// A service's unread (its rail icon, when it is hidden from the inbox).
    pub(super) fn non_lus_service(&self, s: Service) -> usize {
        self.convs
            .iter()
            .filter(|c| {
                c.unread
                    && service_de(&c.id) == s
                    && !self.reglages.archivee_jasette(&c.id)
                    && !self.privee(&c.id)
                    && !self.ecartee(&c.id)
                    && !self.hors_boite(c)
                    && !self.en_promotions(c)
            })
            .count()
    }

    /// The inbox (and the Favorites and per-service views): without Jasette archives
    /// or spam (src/spam.rs).
    /// Ghosts are there too: pinned everywhere, favorites in the Favorites view.
    pub(super) fn boite(&self) -> Vec<&Conv> {
        let r = &self.reglages;
        let mut l: Vec<&Conv> =
            self.convs.iter().filter(|c| !r.archivee_jasette(&c.id) && !self.privee(&c.id) && !self.ecartee(&c.id)).collect();
        l.extend(self.fantomes.iter().filter(|c| {
            !r.archivee_jasette(&c.id)
                && !self.privee(&c.id)
                && !self.ecartee(&c.id)
                && (r.epingles.contains(&c.id) || (self.vue == Vue::Favoris && r.etoiles.contains(&c.id)))
        }));
        l
    }

    /// The conversation to open at startup: the newest one in the
    /// inbox, not a large space (Groups tab) nor a sender filed
    /// in an automatic group (Codes, Promotions…).
    pub(super) fn premiere_de_boite(&self) -> Option<String> {
        self.boite()
            .into_iter()
            .filter(|c| !hors_boite(c) && self.groupe_de(c).is_none())
            .max_by_key(|c| c.time)
            .map(|c| c.id.clone())
    }

    /// The Archives view: the services' and Jasette's, together, newest first.
    pub(super) fn toutes_archives(&self) -> Vec<&Conv> {
        let mut vues = HashSet::new();
        let mut l: Vec<&Conv> = self
            .archives
            .iter()
            .chain(self.convs.iter().chain(self.fantomes.iter()).filter(|c| self.reglages.archivee_jasette(&c.id)))
            .filter(|c| !self.privee(&c.id) && !self.ecartee(&c.id) && vues.insert(c.id.as_str()))
            .collect();
        l.sort_by(|a, b| b.time.cmp(&a.time));
        l
    }

    /// Archived by its service (came from its archive folder) or by Jasette.
    pub(super) fn est_archivee(&self, id: &str) -> bool {
        self.archives.iter().any(|c| c.id == id) || self.reglages.archivee_jasette(id)
    }

    /// Archives or unarchives, and shows it right away. Google and WhatsApp:
    /// through their bridge (the phone will confirm); the others: through Jasette's
    /// archives (the marks, shared by the server if there is one).
    pub(super) fn archiver(&mut self, id: String, oui: bool) {
        if !service_de(&id).archive_native() {
            if oui == self.reglages.archives.contains(&id) {
                return;
            }
            if oui {
                self.reglages.archives.push(id);
                self.choisie = None;
            } else {
                self.reglages.archives.retain(|x| x != &id);
            }
            self.marques_changees();
            return;
        }
        self.commande(json!({"cmd": "archive", "conv": id, "archived": oui}));
        if !oui {
            if let Some(i) = self.archives.iter().position(|c| c.id == id) {
                let mut c = self.archives.remove(i);
                c.archived = false;
                self.convs.push(c);
                self.convs.sort_by(|a, b| b.time.cmp(&a.time));
            }
        } else if let Some(i) = self.convs.iter().position(|c| c.id == id) {
            let mut c = self.convs.remove(i);
            c.archived = true;
            self.archives.insert(0, c);
            self.choisie = None;
        }
    }

    /// A message received (not sent by me) in `id`, dated `temps` (ms):
    /// newer than Jasette's archiving, it brings the conversation back to the
    /// Inbox. Idempotent; in client mode, the server has usually already done it.
    pub(super) fn desarchiver_si_recu(&mut self, id: &str, temps: i64) {
        // « Garder les conversations archivées hors de la boîte de réception » (Keep archived conversations out of the inbox):
        // it stays in Archives (unread and notified as usual).
        if self.reglages.garder_archives || !self.reglages.archivee_jasette(id) {
            return;
        }
        if self.reglages.archives_depuis.get(id).is_some_and(|depuis| temps > *depuis) {
            self.reglages.archives.retain(|x| x != id);
            self.marques_changees();
        }
    }

    /// « Supprimer la conversation » (Delete conversation) (Google, Messenger, Instagram: see
    /// `Service::supprimable`), after confirmation: removed right away;
    /// Messenger and Instagram confirm with "deleted", or report their
    /// error (it then reappears). Also the Spam folder (src/spam.rs).
    pub(super) fn supprimer_conversation(&mut self, id: &str) {
        if !service_de(id).supprimable() {
            return;
        }
        self.commande(json!({"cmd": "delete", "conv": id}));
        self.retirer_conversation(id);
    }

    /// A deleted conversation (here, elsewhere or in the service's app):
    /// removed from the lists, messages and marks.
    pub(super) fn retirer_conversation(&mut self, id: &str) {
        self.convs.retain(|c| c.id != id);
        self.archives.retain(|c| c.id != id);
        self.messages.remove(id);
        if self.choisie.as_deref() == Some(id) {
            self.choisie = None;
            self.menu_conv = false;
            self.confirmer_suppression = false;
        }
        let r = &mut self.reglages;
        let avant = r.head.len() + r.etoiles.len() + r.epingles.len() + r.archives.len() + r.privees.len();
        r.head.retain(|x| x != id);
        r.etoiles.retain(|x| x != id);
        r.epingles.retain(|x| x != id);
        r.archives.retain(|x| x != id);
        r.privees.retain(|x| x != id);
        let mood = r.moods.remove(id).is_some() | r.emojis.remove(id).is_some();
        if mood || r.head.len() + r.etoiles.len() + r.epingles.len() + r.archives.len() + r.privees.len() != avant {
            self.marques_changees();
        }
    }
}
