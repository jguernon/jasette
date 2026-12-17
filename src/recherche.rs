//! Search in a thread and across conversations.

use super::*;

impl Jasette {
    // ---- Search in the open conversation ----

    pub(super) fn ouvrir_recherche_fil(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.fil_cherche_ouvert = true;
        self.menu_conv = false;
        self.fil_cherche.update(cx, |s, cx| s.focus(window, cx));
        self.fil_requete = plier(self.fil_cherche.read(cx).value().trim());
        self.recalculer_fil();
    }

    pub(super) fn fermer_recherche_fil(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.fil_cherche_ouvert = false;
        self.fil_requete.clear();
        self.fil_trouves.clear();
        self.fil_courant = None;
        self.fil_plus_loin = false;
        self.fil_cherche.update(cx, |s, cx| s.set_value("", window, cx));
    }

    /// The loaded messages of the open conversation that contain the
    /// searched text (accent- and case-insensitive), oldest to newest.
    pub(super) fn recalculer_fil(&mut self) {
        self.fil_trouves.clear();
        if self.fil_cherche_ouvert
            && !self.fil_requete.is_empty()
            && let Some(liste) = self.choisie.as_ref().and_then(|id| self.messages.get(id))
        {
            self.fil_trouves =
                liste
                    .iter()
                    .filter(|m| {
                        plier(&m.text).contains(&self.fil_requete) || plier(&m.texte_affiche()).contains(&self.fil_requete)
                    })
                    .map(|m| m.id.clone())
                    .collect();
        }
        if self.fil_courant.as_ref().is_some_and(|c| !self.fil_trouves.contains(c)) {
            self.fil_courant = None;
        }
    }

    /// The previous (-1, older) or next (+1, newer) result.
    /// Before the oldest found, we load more history and keep going.
    pub(super) fn fil_aller(&mut self, sens: i32) {
        if self.fil_requete.is_empty() {
            return;
        }
        let n = self.fil_trouves.len();
        let pos = self.fil_courant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c));
        let suivant = match pos {
            None if n > 0 => Some(n - 1),
            Some(i) if sens < 0 && i > 0 => Some(i - 1),
            Some(i) if sens > 0 && i + 1 < n => Some(i + 1),
            _ => None,
        };
        if let Some(i) = suivant {
            let id = self.fil_trouves[i].clone();
            self.fil_courant = Some(id.clone());
            self.a_defiler = Some(id);
            self.fil_plus_loin = false;
        } else if sens < 0 {
            self.fil_tours = 0;
            self.chercher_plus_loin();
        }
    }

    /// Loads one more page of history for the search (bounded).
    fn chercher_plus_loin(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        if self.chargement.as_deref() == Some(id.as_str()) {
            // A page is already coming: we'll continue when it arrives.
            self.fil_plus_loin = true;
        } else if self.plus_anciens.get(&id).copied().unwrap_or(false) && self.fil_tours < 40 {
            self.fil_tours += 1;
            self.fil_plus_loin = true;
            self.plus_vieux();
        } else {
            self.fil_plus_loin = false;
            self.cible = None;
        }
    }

    /// Messages of the open conversation just arrived: we
    /// continue the search or the run towards a targeted message.
    pub(super) fn apres_chargement(&mut self) {
        if let Some(cible) = self.cible.clone() {
            let la = self.choisie.as_ref().and_then(|id| self.messages.get(id)).is_some_and(|l| l.iter().any(|m| m.id == cible));
            if la {
                self.cible = None;
                self.fil_plus_loin = false;
                self.a_defiler = Some(cible);
            } else {
                self.chercher_plus_loin();
            }
            return;
        }
        if !self.fil_cherche_ouvert {
            return;
        }
        let avant = self.fil_courant.clone();
        self.recalculer_fil();
        if self.fil_plus_loin {
            // The closest result older than the current one (or the newest if there was none).
            let pos = avant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c)).unwrap_or(self.fil_trouves.len());
            if pos > 0 {
                let id = self.fil_trouves[pos - 1].clone();
                self.fil_courant = Some(id.clone());
                self.a_defiler = Some(id);
                self.fil_plus_loin = false;
            } else {
                self.chercher_plus_loin();
            }
        }
    }

    /// Scrolls the thread to show message `id` (at a third of the height).
    pub(super) fn defiler_vers(&self, id: String, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        let positions = self.positions.clone();
        cx.spawn(async move |_, cx| {
            // Several times: the layout of freshly loaded history finishes later.
            for attente in [16, 60, 180, 420] {
                cx.background_executor().timer(Duration::from_millis(attente)).await;
                let boite = positions.borrow().get(&id).copied();
                if let Some(b) = boite {
                    let vue = h.bounds();
                    let o = h.offset();
                    // The message's place in the content, whatever the scroll.
                    let dans_contenu = b.top() - o.y;
                    let voulu = vue.top() + vue.size.height * 0.35;
                    let y = (voulu - dans_contenu).min(px(0.)).max(-h.max_offset().y);
                    h.set_offset(point(o.x, y));
                }
                cx.update(|cx| cx.refresh_windows());
            }
        })
        .detach();
    }

    // ---- Search in all messages ----

    /// Sends the search to each bridge (local message cache); for
    /// Google, whose bridge has no cache, we search what is loaded.
    pub(super) fn chercher_partout(&mut self, brut: String) {
        self.resultats_msgs.clear();
        if brut.chars().count() < 2 {
            self.requete_globale.clear();
            return;
        }
        self.requete_globale = brut.clone();
        for svc in SERVICES_META {
            if self.meta(svc).pont.is_some() && self.meta(svc).associe() {
                self.commande_svc(svc, json!({"cmd": "search_messages", "text": brut, "limit": 50}));
            }
        }
        let q = plier(&brut);
        let mut locaux = Vec::new();
        for (conv, liste) in &self.messages {
            if service_de(conv) != Service::GoogleMessages {
                continue;
            }
            for m in liste.iter().filter(|m| !m.text.is_empty() && m.id != m.tmp_id && plier(&m.text).contains(&q)) {
                locaux.push(Trouve {
                    conv: conv.clone(),
                    id: m.id.clone(),
                    text: m.text.clone(),
                    sender: m.sender.clone(),
                    time: m.time,
                    from_me: m.from_me,
                });
            }
        }
        self.ajouter_trouves(Service::GoogleMessages, locaux);
    }

    /// A service's results replace its previous ones; everything is sorted newest first.
    pub(super) fn ajouter_trouves(&mut self, svc: Service, items: Vec<Trouve>) {
        self.resultats_msgs.retain(|r| service_de(&r.conv) != svc);
        // Global search finds nothing in private conversations.
        let privees = &self.reglages.privees;
        self.resultats_msgs.extend(items.into_iter().filter(|r| !privees.contains(&r.conv)));
        self.resultats_msgs.sort_by(|a, b| b.time.cmp(&a.time));
        let mut vus = HashSet::new();
        self.resultats_msgs.retain(|r| vus.insert((r.conv.clone(), r.id.clone())));
        self.resultats_msgs.truncate(150);
    }

    /// A clicked result: the conversation opens, scrolls to the message and highlights it.
    pub(super) fn ouvrir_resultat(&mut self, conv: String, id: String) {
        if self.vue == Vue::Archives && !self.est_archivee(&conv) {
            self.vue = Vue::Tout;
        }
        self.choisir(conv.clone());
        self.surligne = Some(id.clone());
        self.fil_tours = 0;
        if self.messages.get(&conv).is_some_and(|l| l.iter().any(|m| m.id == id)) {
            self.a_defiler = Some(id);
        } else {
            // Not loaded yet: we look for it in the history, page by page.
            self.cible = Some(id);
            self.fil_plus_loin = true;
            if self.chargement.as_deref() != Some(conv.as_str()) {
                self.chercher_plus_loin();
            }
        }
    }
}
