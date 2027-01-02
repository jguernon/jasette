//! Inbox, unread counts, archives and conversation removal.

use super::*;

/// One contact can have two distinct message histories. These maps are local
/// and reversible. Never change a server mark just because a service is hidden.
#[derive(Default)]
pub(super) struct LiensSms {
    autre: HashMap<String, String>,
    affichage: HashMap<String, String>,
    identites: HashMap<String, String>,
}

fn numero_google(c: &Conv) -> Option<String> {
    if c.group || c.large || service_de(&c.id) != Service::GoogleMessages {
        return None;
    }
    personne::numero_de(&c.id, &c.number, c.members.first().map(String::as_str), &c.name)
}

impl Reglages {
    // Older linked conversations may be beyond the default 100 threads.
    pub(super) fn chercher_liens_sms(&self) -> bool {
        self.service_cache(Service::GoogleMessages) && !self.service_cache(Service::Sms)
    }
}

impl LiensSms {
    pub(super) fn calculer<'a>(r: &Reglages, fils: impl Iterator<Item = &'a Conv>) -> Self {
        let mut numeros = HashMap::<String, [Option<&str>; 2]>::new();
        let mut ambigus = HashSet::new();
        for c in fils {
            if c.group || c.large || c.archived || r.archivee_jasette(&c.id) || r.privees.contains(&c.id) {
                continue;
            }
            let (index, numero) = match service_de(&c.id) {
                Service::GoogleMessages => (0, numero_google(c)),
                Service::Sms => (1, personne::cle_tel(&c.number)),
                _ => continue,
            };
            let Some(numero) = numero else { continue };
            let paire = numeros.entry(numero.clone()).or_default();
            if paire[index].replace(&c.id).is_some() {
                ambigus.insert(numero);
            }
        }
        let mut liens = Self::default();
        let google_cache = r.service_cache(Service::GoogleMessages);
        let sms_cache = r.service_cache(Service::Sms);
        let personne = |id: &str| r.personnes.iter().position(|p| p.convs.iter().any(|c| c == id));
        for (numero, paire) in numeros {
            let [Some(google), Some(sms)] = paire else { continue };
            if ambigus.contains(&numero) { continue; }
            let (pg, ps) = (personne(google), personne(sms));
            if pg.is_some() && ps.is_some() && pg != ps { continue; }
            let membre = |id: &str, fil: &str, p: Option<usize>| id == fil ||
                p.is_some_and(|i| r.personnes[i].convs.iter().any(|c| c == id));
            let conflit = |a: &str, b: &str| membre(a, google, pg) && membre(b, sms, ps);
            if r.personnes_refus.iter().any(|(a,b)| conflit(a,b) || conflit(b,a)) { continue; }

            liens.autre.insert(google.into(), sms.into());
            liens.autre.insert(sms.into(), google.into());
            if google_cache != sms_cache {
                let (ancien, visible) = if google_cache { (google, sms) } else { (sms, google) };
                liens.affichage.insert(ancien.into(), visible.into());
            }
            // Prefer the existing link. For new links, both services use the
            // same stable key even after a change of visibility.
            let sms_maitre = ps.is_some() && pg.is_none()
                || (pg.is_none() && ps.is_none() && r.contacts_perso.contains_key(sms) && !r.contacts_perso.contains_key(google));
            if pg.is_none() || ps.is_none() {
                let (alias, origine) = if sms_maitre { (google, sms) } else { (sms, google) };
                liens.identites.insert(alias.into(), origine.into());
            }
        }
        liens
    }

    pub(super) fn autre(&self, id: &str) -> Option<&str> {
        self.autre.get(id).map(String::as_str)
    }

    pub(super) fn identite<'a>(&'a self, id: &'a str) -> &'a str {
        self.identites.get(id).map_or(id, String::as_str)
    }

    pub(super) fn cible<'a>(&'a self, id: &'a str) -> &'a str {
        self.affichage.get(id).map_or(id, String::as_str)
    }

    pub(super) fn position(&self, liste: &[String], id: &str) -> Option<usize> {
        if self.affichage.is_empty() {
            return liste.iter().position(|x| x == id);
        }
        liste.iter().position(|x| self.cible(x) == id)
    }

    pub(super) fn retirer(&self, liste: &mut Vec<String>, id: &str) {
        liste.retain(|x| self.cible(x) != id);
    }

    pub(super) fn uniques<'a>(&'a self, liste: &'a [String]) -> impl Iterator<Item = (usize, &'a str)> {
        let mut vus = HashSet::new();
        liste.iter().enumerate().filter_map(move |(i, x)| {
            let id = self.cible(x);
            vus.insert(id).then_some((i, id))
        })
    }
}

impl Jasette {
    pub(super) fn montrer_service(&mut self, svc: Service, montre: bool) {
        let avant = self.reglages.chercher_liens_sms();
        self.reglages.montrer_service(svc, montre);
        if !montre && matches!(self.vue, Vue::Service(s, _) if s == svc) {
            self.vue = Vue::Tout;
            self.groupe_ouvert = None;
        }
        self.reglages.garder();
        if matches!(svc, Service::GoogleMessages | Service::Sms) {
            self.actualiser_liens_sms();
            if !avant && self.reglages.chercher_liens_sms() && self.etat_de(Service::Sms) == Etat::Pret {
                self.demander_conversations(Service::Sms);
            }
        }
    }

    fn actualiser_liens_sms(&mut self) {
        let fils = self.convs.iter().chain(&self.fantomes).filter(|c| !self.ecartee(&c.id));
        self.liens_sms = LiensSms::calculer(&self.reglages, fils);
    }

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
        // Keep both phone identities across reconnects, including linked profiles.
        for id in r.personnes.iter().flat_map(|p| &p.convs).chain(r.contacts_perso.keys()) {
            if matches!(service_de(id), Service::GoogleMessages | Service::Sms) && !ids.contains(id)
                && (self.conv(id).is_some() || r.marques_cache.contains_key(id)) && !self.ecartee(id) {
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
                numero_google: if !self.privee(id) {
                    if service_de(&c.id) == Service::Sms && !c.group {
                        personne::cle_tel(&c.number).unwrap_or_default()
                    } else {
                        numero_google(c).unwrap_or_default()
                    }
                } else {
                    String::new()
                },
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
            let v = json!({"id": id, "number": e.numero_google, "name": e.nom, "preview": apercu, "time": e.time, "group": e.groupe, "color": e.color});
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
        self.actualiser_liens_sms();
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
    pub(super) fn non_lus_service(&self, s: Service, numero: Option<u32>) -> usize {
        self.convs
            .iter()
            .filter(|c| {
                c.unread
                    && comptes::appartient(&c.id, s, numero)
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
                && (r.epingles.contains(&c.id) || (self.vue == Vue::Favoris && self.liens_sms.position(&r.etoiles, &c.id).is_some()))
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

    /// Wait for the bridge's deleted event before removing the conversation and its marks.
    pub(super) fn supprimer_conversation(&mut self, id: &str) {
        if !service_de(id).supprimable() {
            return;
        }
        self.commande(json!({"cmd": "delete", "conv": id}));
    }

    /// A deleted conversation (here, elsewhere or in the service's app):
    /// removed from the lists, messages and marks.
    pub(super) fn retirer_conversation(&mut self, id: &str) {
        self.cache_sale = true;
        self.resultats_msgs.retain(|r| r.conv != id);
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
        let mood = r.moods.remove(id).is_some() | r.emojis.remove(id).is_some()
            | r.emojis.remove(&mood::cle_reaction(id)).is_some();
        if mood || r.head.len() + r.etoiles.len() + r.epingles.len() + r.archives.len() + r.privees.len() != avant {
            self.marques_changees();
        }
    }
}

#[cfg(test)]
mod essais_liens_sms {
    use super::*;

    fn fil(id: &str, numero: &str) -> Conv {
        serde_json::from_value(json!({"id":id, "number":numero, "name":"Alex"})).unwrap()
    }

    #[test]
    fn favoris_et_head_suivent_la_visibilite_sans_modifier_la_synchro() {
        let mut r = Reglages::default();
        r.head = vec!["12".into(), "w:3".into(), "sms:1".into()];
        r.etoiles = vec!["m:9".into(), "12".into()];
        let original = r.bloc();
        let fils = [fil("12", "(418) 555-0123"), fil("sms:1", "+14185550123")];
        let calcul = |r: &Reglages| LiensSms::calculer(r, fils.iter());
        assert_eq!(calcul(&r).cible("12"), "12");
        assert!(!r.chercher_liens_sms());
        r.montrer_service(Service::GoogleMessages, false);
        assert!(r.chercher_liens_sms());
        assert_eq!(LiensSms::calculer(&r, fils[..1].iter()).cible("12"), "12");
        let liens = calcul(&r);
        assert_eq!(liens.uniques(&r.head).collect::<Vec<_>>(), [(0, "sms:1"), (1, "w:3")]);
        assert_eq!(liens.position(&r.etoiles, "sms:1"), Some(1));
        assert_eq!(liens.position(&r.etoiles, "12"), None);
        assert_eq!(r.bloc(), original);
        r.montrer_service(Service::Sms, false);
        assert_eq!(calcul(&r).cible("12"), "12");
        r.montrer_service(Service::Sms, true);
        r.montrer_service(Service::GoogleMessages, true);
        assert_eq!(calcul(&r).cible("12"), "12");
        liens.retirer(&mut r.head, "sms:1");
        assert_eq!(r.head, ["w:3"]);
    }

    #[test]
    fn aucun_raccourci_ambigu_prive_ou_de_groupe() {
        let mut r = Reglages::default();
        r.montrer_service(Service::GoogleMessages, false);
        r.etoiles = vec!["12".into()];
        let n = "+14185550123";
        let mut fils = vec![fil("12", n), fil("sms:a", n), fil("sms:b", n)];
        let aucun = |r: &Reglages, fils: &[Conv]| assert_eq!(LiensSms::calculer(r, fils.iter()).cible("12"), "12");
        aucun(&r, &fils);
        fils.pop();
        fils[0].group = true;
        aucun(&r, &fils);
        fils[0].group = false;
        for numero in ["", "12345", "+334185550123", "+14185550124"] {
            fils[1].number = numero.to_string();
            aucun(&r, &fils);
        }
        fils[1].number = n.into();
        r.privees.push("sms:a".into());
        aucun(&r, &fils);
        r.privees.clear();
        r.personnes_refus.push(("sms:a".into(), "12".into()));
        aucun(&r, &fils);
    }
}
