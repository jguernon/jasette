//! Conversation list, favorites and search results.

use super::*;

impl Jasette {
    // ---- Drawing: the list ----

    pub(super) fn correspond(&self, conv: &Conv) -> bool {
        // Private ones only in the Private view (unlocked), and nowhere else.
        if self.privee(&conv.id) != (self.vue == Vue::Privees) || (self.vue == Vue::Privees && !self.prive.deverrouille) {
            return false;
        }
        // The trash: in no list at all (Réglages > Poubelle shows it).
        if self.en_poubelle(&conv.id) {
            return false;
        }
        // Spam only in the Spam folder (not inbox, Head or search).
        if self.vue != Vue::Privees && self.en_spam(&conv.id) != (self.vue == Vue::Spam) {
            return false;
        }
        if self.non_lus_seulement && !conv.unread {
            return false;
        }
        // A hidden service: absent from the inbox (and its Head), favorites and
        // archives, no search; its own view always shows it.
        if matches!(self.vue, Vue::Tout | Vue::Favoris | Vue::Archives)
            && self.filtre.is_empty()
            && self.reglages.service_cache(service_de(&conv.id))
        {
            return false;
        }
        if let Vue::Service(s, numero) = self.vue
            && !comptes::appartient(&conv.id, s, numero)
        {
            return false;
        }
        // Large spaces live in the Groups tab (§5.13).
        if matches!(self.vue, Vue::Tout | Vue::Service(..)) && self.hors_boite(conv) {
            return false;
        }
        if self.vue == Vue::Favoris && self.liens_sms.position(&self.reglages.etoiles, &conv.id).is_none() {
            return false;
        }
        if self.filtre.is_empty() {
            return true;
        }
        plier(&conv.name).contains(&self.filtre)
            || plier(&self.nom_affiche(conv)).contains(&self.filtre)
            || plier(&conv.preview).contains(&self.filtre)
            || conv.members.iter().any(|m| plier(m).contains(&self.filtre))
            || self.messages.get(&conv.id).is_some_and(|l| l.iter().any(|m| plier(&m.text).contains(&self.filtre)))
    }

    pub(super) fn bouton_icone(id: impl Into<gpui::ElementId>, nom: &'static str, actif: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .size(px(32.))
            .rounded(rayon(10.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(actif, |d| d.bg(alpha(th().accent, mesure(0.14, 0.25))))
            .hover(|s| s.bg(ton(blanc(0.6), c(0x3a3a3c))))
            .child(icone(nom, 18., if actif { th().accent } else { ton(th().texte_fort, th().icone) }))
    }

    pub(super) fn colonne_liste(&self, cx: &mut Context<Self>) -> AnyElement {
        let titre = t(match self.vue {
            Vue::Tout => "Boîte de réception",
            Vue::Favoris => "Favoris",
            Vue::Groupes => "Canaux",
            Vue::Archives => "Archives",
            Vue::Privees => "Privées",
            Vue::Spam => "Spam",
            Vue::Service(s, _) => nom_tuile(s),
        });
        let titre = match self.vue {
            Vue::Service(s, n) => comptes::nom_numero(titre, self.rang_compte(s, n)),
            _ => titre.to_string(),
        };
        // The floating header's height: title row, fields, banner.
        let mut haut = 58.;
        let mut col = div()
            .flex()
            .flex_col()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(2.))
                    .pl(px(20.))
                    .pr(px(12.))
                    .pt(px(16.))
                    .pb(px(10.))
                    .child(
                        div()
                            .flex_1()
                            .truncate()
                            .text_size(px(mesure(18., 16.)))
                            .font_weight(FontWeight::BOLD)
                            .text_color(th().texte_fort)
                            .child(titre),
                    )
                    .when(self.vue == Vue::Privees, |d| d.child(self.bouton_verrouiller(cx)))
                    .when(self.vue == Vue::Favoris && self.reglages.etoiles.len() > 1, |d| {
                        d.child(
                            Self::bouton_icone("f-ordre", if self.reorganiser { "check" } else { "arrow-up-down" }, self.reorganiser)
                                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Réorganiser")).build(w, cx))
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.reorganiser = !this.reorganiser;
                                    cx.notify();
                                })),
                        )
                    })
                    // The profile drawing (an avatar without a photo), as a button.
                    .child(
                        Self::bouton_icone("f-profil", if self.empile_actif() { "jasette-stacked_on" } else { "jasette-stacked_off" }, false)
                            // On or off, the same color: only the drawing changes.
                            .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Empiler les profils")).build(w, cx))
                            // No person linked by hand yet: grayed, does nothing.
                            .when(!self.personnes_liees(), |d| d.opacity(0.35).cursor_default())
                            .when(self.personnes_liees(), |d| {
                                d.on_click(cx.listener(|this, _, _, cx| {
                                    this.reglages.empiler = !this.reglages.empiler;
                                    this.reglages.garder();
                                    cx.notify();
                                }))
                            }),
                    )
                    .child(Self::bouton_icone("f-nonlus", "list-filter", self.non_lus_seulement)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Non lus seulement")).build(w, cx))
                        .on_click(
                        cx.listener(|this, _, _, cx| {
                            this.non_lus_seulement = !this.non_lus_seulement;
                            cx.notify();
                        }),
                    ))
                    .child(Self::bouton_icone("f-cherche", "search", self.recherche_ouverte)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Rechercher")).build(w, cx))
                        .on_click(cx.listener(
                        |this, _, window, cx| {
                            this.recherche_ouverte = !this.recherche_ouverte;
                            if this.recherche_ouverte {
                                this.recherche.update(cx, |s, cx| s.focus(window, cx));
                            } else {
                                this.filtre.clear();
                                this.recherche.update(cx, |s, cx| s.set_value("", window, cx));
                            }
                            cx.notify();
                        },
                    )))
                    .child(Self::bouton_icone("f-nouveau", "square-pen", self.nouveau_ouvert)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Nouveau message")).build(w, cx))
                        .on_click(cx.listener(
                        |this, _, window, cx| {
                            this.basculer_nouveau(window, cx);
                            cx.notify();
                        },
                    ))),
            );
        let champ = |etat: &Entity<InputState>, nom: &'static str| {
            div().px(px(14.)).pb(px(10.)).child(
                champ_rond()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .pl(px(14.))
                    .pr(px(6.))
                    .py(px(2.))
                    .child(icone(nom, 15., th().texte_pale))
                    .child(div().flex_1().child(Input::new(etat).appearance(false).cleanable(true))),
            )
        };
        if self.nouveau_ouvert && self.groupe_neuf.details && self.choix_nouveau.pret() {
            // « Nouveau groupe »: the second step (src/nouveau.rs).
            let (vue, h) = self.vue_groupe_neuf(cx);
            col = col.child(vue);
            haut += h;
        } else if self.nouveau_ouvert {
            col = col.child(champ(&self.numero, "pen-line"));
            haut += 46.;
            let (entete, h) = self.entete_nouveau(cx);
            col = col.child(entete);
            haut += h;
            let (suggestions, n) = self.suggestions(cx);
            if n > 0 {
                col = col.child(suggestions);
                haut += 10. + n as f32 * 50.;
            }
        }
        if self.recherche_ouverte {
            col = col.child(champ(&self.recherche, "search"));
            haut += 46.;
        }
        // The service's status banner.
        if self.etat != Etat::Pret && self.etat != Etat::Demarrage && !self.banniere_fermee && !self.google_absent {
            let texte = match self.etat {
                Etat::NonAssocie => "Google Messages déconnecté".to_string(),
                e => format!("Google Messages · {}", e.texte()),
            };
            haut += 54.;
            col = col.child(
                div().px(px(12.)).pb(px(10.)).child(
                    verre(0.75, 16.)
                        .when(th().sombre, |d| d.bg(th().champ).rounded(rayon(12.)))
                        .id("banniere")
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(10.))
                        .px(px(12.))
                        .py(px(9.))
                        .cursor_pointer()
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.section = Some(Section::Comptes);
                            cx.notify();
                        }))
                        .child(logo(Service::GoogleMessages, 26.))
                        .child(div().flex_1().text_size(px(13.)).text_color(th().texte_fort).child(texte))
                        .child(
                            div()
                                .id("banniere-x")
                                .cursor_pointer()
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.banniere_fermee = true;
                                    cx.stop_propagation();
                                    cx.notify();
                                }))
                                .child(icone("x", 16., th().texte)),
                        ),
                ),
            );
        }
        // The Head, in the fixed header: the gradient starts below it.
        if let Some((head, h)) = self.head_entete(cx) {
            col = col.child(head);
            haut += h;
        }
        // Live and Sirène: no veils; the "me" strip, the header, then the list.
        if retro::retro() {
            let (moi, _) = self.moi_retro();
            let liste = div().relative().flex_1().min_h(px(0.)).child(self.liste(0., cx));
            let colonne = if th().live {
                panneau(th().liste, 0.).child(moi).child(col).child(liste)
            } else {
                div().child(moi).child(panneau(th().liste, 0.).flex_1().min_h(px(0.)).flex().flex_col().child(col).child(liste))
            };
            return colonne
                .relative()
                .flex()
                .flex_col()
                .w(px(370.))
                .h_full()
                .overflow_hidden()
                .children(self.carte_maj(cx))
                .into_any_element();
        }
        // Like the thread: the list goes under a frosted header that fades
        // out in a gradient, and never draws in the rounded corners.
        let givre = |a: f32| alpha(th().givre_liste, a);
        // The fade under the header only appears once the list is scrolled: at
        // rest, the first conversation isn't shaded.
        let defilee = self.defil_liste.offset().y < px(-1.);
        let haut_voile = if defilee { haut + 24. } else { haut };
        // The veils inset by one pixel (the glass edge), rounded like the panel.
        let r = (th().rayon_liste - 1.).max(0.);
        panneau(th().liste, th().rayon_liste)
            .relative()
            .w(px(370.))
            .h_full()
            .overflow_hidden()
            .child(
                div()
                    .absolute()
                    .top(px(MARGE_FIL))
                    .left_0()
                    .right_0()
                    .bottom(px(MARGE_FIL))
                    .child(self.liste(haut - MARGE_FIL + 4., cx)),
            )
            .child(
                div()
                    .absolute()
                    .top(px(1.))
                    .left(px(1.))
                    .right(px(1.))
                    .rounded_t(rayon(r))
                    .when(!th().ega, |d| {
                        d.h(px(haut_voile)).bg(if defilee {
                            linear_gradient(
                                180.,
                                linear_color_stop(givre(mesure(0.97, 1.)), haut / haut_voile),
                                linear_color_stop(givre(0.), 1.),
                            )
                        } else {
                            givre(mesure(0.97, 1.)).into()
                        })
                    })
                    // In EGA, a solid black header, cut clean by a rule.
                    .when(th().ega, |d| d.h(px(haut)).bg(givre(1.)).border_b_1().border_color(th().trait_fin))
                    .child(col),
            )
            .child(
                div()
                    .absolute()
                    .bottom(px(1.))
                    .left(px(1.))
                    .right(px(1.))
                    .h(px(if th().ega { MARGE_FIL } else { MARGE_FIL + 18. }))
                    .rounded_b(rayon(r))
                    .when(!th().ega, |d| {
                        d.bg(linear_gradient(
                            180.,
                            linear_color_stop(givre(0.), 0.),
                            linear_color_stop(givre(mesure(0.9, 1.)), 0.6),
                        ))
                    })
                    .when(th().ega, |d| d.bg(givre(1.))),
            )
            .children(self.carte_maj(cx))
            .into_any_element()
    }

    /// Marks changed here (Head, favorites, pins, order): we
    /// keep them, and send them to the Jasette server if there is one.
    pub(super) fn marques_changees(&mut self) {
        let mut b = self.reglages.bloc();
        let trame = self.suivi_marques.changement(&mut b.copie);
        self.reglages.poser_bloc(b);
        self.reglages.garder();
        if let Some(t) = trame {
            self.envoyer_marques(t);
        }
        self.maj_cache_marques();
        self.photos_perso_a_faire = true;
    }

    /// An event from the server about marks: the local copy follows.
    pub(super) fn marques_recues(&mut self, n: pont::NouvelleMarques) {
        let avant = self.reglages.bloc();
        let mut b = avant.clone();
        // A server other than the local marks' one: never synced with it.
        if let Some(cfg) = serveur_actif(&self.reglages)
            && b.serveur != cfg.empreinte
        {
            b.serveur = cfg.empreinte.clone();
            b.copie.version = 0;
        }
        let trame = self.suivi_marques.recu(n, &mut b.copie);
        if b != avant {
            if let Some(sheet) = &mut self.mood_feuille {
                sheet.suivre_marques(&avant.copie.listes, &b.copie.listes);
            }
            let presence = b.copie.listes.presence_cachee != avant.copie.listes.presence_cachee;
            let notes = b.copie.listes.notes_contacts_cachees != avant.copie.listes.notes_contacts_cachees;
            let stories = b.copie.listes.stories != avant.copie.listes.stories;
            self.reglages.poser_bloc(b);
            self.reglages.garder();
            self.photos_perso_a_faire = true;
            if presence {
                // Set on another device.
                self.presence_reglee();
            }
            if notes {
                self.notes_reglees();
            }
            if stories {
                self.stories_reglees();
            }
            // Made private on another device: it leaves the screen here too.
            self.cacher_privees_ouvertes();
        }
        if let Some(t) = trame {
            self.envoyer_marques(t);
        }
    }

    /// The three services share the server connection: the first remote bridge is enough.
    pub(super) fn envoyer_marques(&mut self, trame: Value) {
        let envoye = self.pont.as_ref().is_some_and(|p| p.envoyer_marques(&trame))
            || SERVICES_META.iter().any(|s| self.meta(*s).pont.as_ref().is_some_and(|p| p.envoyer_marques(&trame)));
        if !envoye {
            self.suivi_marques.envoi_rate();
        }
    }

    /// Moves a favorite up (-1) or down (+1) one step, and keeps the order.
    fn deplacer_favori(&mut self, id: &str, sens: i32) {
        let visibles: Vec<_> = self.liens_sms.uniques(&self.reglages.etoiles)
            .filter(|(_, x)| self.conv(x).is_some_and(|c| self.correspond(c)))
            .map(|(i, x)| (i, x == id)).collect();
        if let Some(i) = visibles.iter().position(|(_, choisi)| *choisi)
            && let Some(&(j, _)) = visibles.get((i as i32 + sens) as usize)
        {
            self.reglages.etoiles.swap(visibles[i].0, j);
            self.marques_changees();
        }
    }

    /// The Head: the avatar grid at the top of the list (Inbox, no search
    /// or filter), placed in the fixed header, outside the scrolling area: the
    /// header's fade starts below it and never covers it. Returns the
    /// grid and its height. 3 to 6 columns (88 px at most; avatars
    /// shrink to fit), as many rows as needed: all the Heads.
    fn head_entete(&self, cx: &mut Context<Self>) -> Option<(gpui::Stateful<Div>, f32)> {
        if !self.filtre.is_empty() || self.non_lus_seulement || self.vue != Vue::Tout {
            return None;
        }
        let tous: Vec<&Conv> = self.liens_sms.uniques(&self.reglages.head).filter_map(|(_, id)| self.conv(id)).filter(|c| self.correspond(c)).collect();
        if tous.is_empty() {
            return None;
        }
        // All the rows needed: no hidden Head.
        let cols = self.reglages.colonnes_head();
        let montres = tous;
        let rangees = montres.len().div_ceil(cols);
        let mesures = MesuresHead::pour(cols);
        let h_grille = rangees as f32 * mesures.cellule_h;
        // One more pixel: rounding must never wrap the last column.
        let mut grille = div().flex_none().flex().flex_row().flex_wrap().w(px(mesures.cellule_w * cols as f32 + 1.));
        for conv in &montres {
            let id = conv.id.clone();
            let choisie = self.choisie.as_deref() == Some(conv.id.as_str());
            let nom = self.nom_affiche(&conv);
            let prenom = if conv.group { nom.clone() } else { nom.split_whitespace().next().unwrap_or(&nom).to_string() };
            let pastille = (mesures.avatar * 0.22).round().max(9.);
            grille = grille.child(
                div()
                    .id(SharedString::from(format!("fav-{}", conv.id)))
                    .when(self.est_fantome(&conv.id), |d| d.opacity(0.45))
                    .w(px(mesures.cellule_w))
                    .h(px(mesures.cellule_h))
                    .flex()
                    .flex_col()
                    .items_center()
                    .justify_center()
                    .gap(px(mesures.ecart))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .when(choisie, |d| d.bg(th().choisi))
                    .when(!choisie, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouvrir_depuis_liste(id.clone());
                        cx.notify();
                    }))
                    .child(
                        div()
                            .relative()
                            // Ringed if the contact has a story: clicking the ring opens it
                            // (the name, below, opens the conversation).
                            .child(self.avatar_story_cliquable(format!("story-head-{}", conv.id), conv, self.avatar_affiche(conv, mesures.avatar), cx))
                            .when(self.en_ligne(conv), |d| {
                                d.child(presence::point_presence(mesures.avatar, if choisie { th().choisi } else { th().liste }))
                            })
                            // The contact's Instagram note, in a small bubble above (src/notes.rs).
                            .children(self.bulle_note_head(conv, mesures.avatar, mesures.cellule_w + 10.))
                            .child(
                                div()
                                    .absolute()
                                    .right(px(0.))
                                    .bottom(px(0.))
                                    .child(self.badge_avatar(&conv.id, (mesures.avatar * 0.36).round().max(12.))),
                            )
                            // A near or past deadline (§10 bis): ✨ top right, as in the list
                            // (the unread dot then moves top left).
                            .children(
                                self.badge_echeance(&conv.id, (mesures.avatar * 0.36).round().max(12.))
                                    .map(|b| div().absolute().right(px(0.)).top(px(0.)).child(b)),
                            )
                            .when(conv.unread, |d| {
                                let echeance = self.contexte.echeance_de(&conv.id).is_some();
                                d.child(
                                    div()
                                        .absolute()
                                        .top(px(0.))
                                        .when(echeance, |d| d.left(px(0.)))
                                        .when(!echeance, |d| d.right(px(0.)))
                                        .size(px(pastille))
                                        .rounded(rayon(999.))
                                        .bg(th().accent)
                                        .border_2()
                                        .border_color(th().liste),
                                )
                            }),
                    )
                    .child(
                        div()
                            .w_full()
                            .h(px(mesures.texte_h + self.plus_liste()))
                            .px(px(3.))
                            .text_center()
                            .truncate()
                            .text_size(px(mesures.texte + self.plus_liste()))
                            .text_color(if conv.unread { th().texte_fort } else { th().texte })
                            .child(texte_emoji(prenom, if conv.unread { th().texte_fort } else { th().texte }, None)),
                    ),
            );
        }
        let zone = div().flex().flex_row().justify_center().h(px(h_grille)).child(grille);
        let bloc = div()
            .id("head")
            .flex()
            .flex_col()
            .px(px(8.))
            .pt(px(HEAD_AIR_HAUT))
            .child(zone)
            .child(div().h(px(1.)).mx(px(10.)).mt(px(HEAD_AIR)).bg(th().survol));
        Some((bloc, HEAD_AIR_HAUT + h_grille + HEAD_AIR + 1.))
    }

    /// At least one person linked by hand (the profile's « Lier »).
    fn personnes_liees(&self) -> bool {
        self.reglages.personnes.iter().any(|p| p.convs.len() > 1)
    }

    /// Stacking applies: turned on, a linked person, and the Inbox list.
    fn empile_actif(&self) -> bool {
        self.reglages.empiler && self.vue == Vue::Tout && self.personnes_liees()
    }

    /// One row per person linked by hand: their newest conversation stays
    /// (at its place), the others leave the list; `piles` gets, for that row,
    /// the services of the others, newest first (one logo per service).
    fn empiler<'a>(&self, visibles: Vec<&'a Conv>, piles: &mut HashMap<String, Vec<Service>>) -> Vec<&'a Conv> {
        let personne = |id: &str| self.reglages.personnes.iter().position(|p| p.convs.len() > 1 && p.convs.iter().any(|c| c == self.liens_sms.identite(id)));
        let mut par_personne: HashMap<usize, Vec<&Conv>> = HashMap::new();
        for c in &visibles {
            if let Some(i) = personne(&c.id) {
                par_personne.entry(i).or_default().push(c);
            }
        }
        let mut retirees: HashSet<&str> = HashSet::new();
        for (i, l) in par_personne.iter_mut() {
            if l.len() < 2 {
                continue;
            }
            // An unread one first (its service comes whole on the right, and the
            // row shows its unread dot), then the newest.
            l.sort_by_key(|c| (!c.unread, std::cmp::Reverse(c.time)));
            let tete = l[0];
            for c in &l[1..] {
                retirees.insert(c.id.as_str());
            }
            // The person's services, from their links (not from what this
            // device's list holds): the same stack on every device.
            let mut services = vec![service_de(&tete.id)];
            for id in &self.reglages.personnes[*i].convs {
                let s = service_de(self.liens_sms.cible(id));
                if !self.reglages.service_cache(s) && !services.contains(&s) {
                    services.push(s);
                }
            }
            services.remove(0);
            if !services.is_empty() {
                piles.insert(tete.id.clone(), services);
            }
        }
        visibles.into_iter().filter(|c| !retirees.contains(c.id.as_str())).collect()
    }

    pub(super) fn liste(&self, haut: f32, cx: &mut Context<Self>) -> impl IntoElement {
        if self.vue == Vue::Groupes {
            return self.liste_groupes(haut, cx);
        }
        // Jasette archives leave the inbox and join the services' ones.
        let source = match self.vue {
            Vue::Archives => self.toutes_archives(),
            Vue::Privees => self.liste_privees(),
            Vue::Spam => self.liste_spam(),
            _ => self.boite(),
        };
        let badge = matches!(self.vue, Vue::Tout | Vue::Favoris | Vue::Archives | Vue::Privees | Vue::Spam);
        let mut col =
            div().id("convs").flex().flex_col().size_full().overflow_y_scroll().track_scroll(&self.defil_liste).px(px(8.)).pt(px(haut)).pb(px(18.));
        let mut visibles: Vec<&Conv> = source.iter().copied().filter(|c| self.correspond(c)).collect();
        // Stacked (the header's stacked_on button, Inbox only): a person's
        // conversations become one row, the newest one, with the logos of the others.
        let mut piles: HashMap<String, Vec<Service>> = HashMap::new();
        if self.empile_actif() {
            visibles = self.empiler(visibles, &mut piles);
        }
        // « Cacher les conversations plus anciennes de la boîte de réception » (Hide older conversations from the inbox):
        // only the Inbox, without search (Favorites, Archives, services,
        // Private and the Head always show them).
        let mut cachees = 0;
        if self.vue == Vue::Tout && self.filtre.is_empty() && !self.anciennes_montrees && self.reglages.cacher_apres_jours > 0 {
            let maintenant = chrono::Utc::now().timestamp_millis();
            let jours = self.reglages.cacher_apres_jours;
            let avant = visibles.len();
            visibles.retain(|c| !trop_ancienne(c, jours, self.reglages.epingles.contains(&c.id), maintenant));
            cachees = avant - visibles.len();
        }
        // Pinned first, in the order they were pinned.
        let rang = |c: &Conv| self.reglages.epingles.iter().position(|x| x == &c.id).unwrap_or(usize::MAX);
        visibles.sort_by_key(|c| rang(c));
        if self.vue == Vue::Favoris {
            let ordre = |c: &Conv| self.liens_sms.position(&self.reglages.etoiles, &c.id).unwrap_or(usize::MAX);
            visibles.sort_by_key(|c| ordre(c));
        }
        let reorganiser = self.vue == Vue::Favoris && self.reorganiser;
        let mut nb_epingles = visibles.iter().filter(|c| rang(c) != usize::MAX).count();
        // Automatic grouping (src/boite_groupes.rs): an open group
        // only shows its conversations; otherwise each is a row.
        let aucune = visibles.is_empty();
        let regroupe = self.regroupe_ici();
        let ouvert = self.groupe_ouvert.filter(|_| regroupe);
        let (rangees, membres) = if let Some(g) = ouvert {
            let l: Vec<&Conv> = visibles.into_iter().filter(|c| self.groupe_de(c) == Some(g)).collect();
            nb_epingles = 0;
            let non_lus = l.iter().filter(|c| c.unread).count();
            col = col.child(self.entete_groupe(g, non_lus, cx));
            if l.is_empty() {
                col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucune conversation dans ce groupe")));
            }
            (l.into_iter().map(boite_groupes::Rangee::Conv).collect(), Vec::new())
        } else if regroupe {
            self.rangees(visibles, nb_epingles)
        } else {
            (visibles.into_iter().map(boite_groupes::Rangee::Conv).collect::<Vec<_>>(), Vec::new())
        };
        if source.is_empty() {
            let t = if self.vue == Vue::Archives && !self.archives_chargees {
                t("Chargement des archives…")
            } else if self.vue == Vue::Archives {
                t("Aucune conversation archivée")
            } else if self.vue == Vue::Privees {
                t("Aucune conversation privée : « Rendre privée » est dans le menu ⋮ d'une conversation.")
            } else if self.vue == Vue::Spam {
                t("Aucune conversation marquée comme spam.")
            } else {
                t("Chargement des conversations…")
            };
            col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t));
        } else if aucune && self.vue == Vue::Favoris && self.filtre.is_empty() {
            col = col.child(
                div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun favori : ajoutez-en par le menu « … » d'une conversation.")),
            );
        } else if aucune && self.resultats_msgs.is_empty() && cachees == 0 {
            col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun résultat")));
        }
        if retro::retro() && !reorganiser {
            let visibles: Vec<&Conv> = rangees
                .into_iter()
                .filter_map(|r| match r {
                    boite_groupes::Rangee::Conv(c) => Some(c),
                    boite_groupes::Rangee::Groupe(_) => None,
                })
                .collect();
            col = self.lignes_retro(col.pt(px(4.)).px(px(6.)), visibles, badge, cx);
            if cachees > 0 {
                col = col.child(Self::ligne_anciennes(cachees, cx));
            }
            if !self.filtre.is_empty() {
                col = self.resultats_messages(col, cx);
            }
            return col;
        }
        let n = rangees.len();
        for (i, rangee) in rangees.into_iter().enumerate() {
            // A little air under the pinned ones.
            if nb_epingles > 0 && i == nb_epingles {
                col = col.child(div().h(px(1.)).mx(px(10.)).my(px(8.)).bg(th().survol));
            }
            let conv = match rangee {
                boite_groupes::Rangee::Conv(c) => c,
                boite_groupes::Rangee::Groupe(g) => {
                    let l = membres.iter().find(|(x, _)| *x == g).map(|(_, l)| l.as_slice()).unwrap_or(&[]);
                    col = col.child(self.rangee_groupe(g, l, i + 1 == n, cx));
                    continue;
                }
            };
            let epinglee = i < nb_epingles;
            let choisie = self.choisie.as_deref() == Some(conv.id.as_str());
            let id = conv.id.clone();
            let nom = self.nom_affiche(&conv);
            let lu_par_eux = conv.from_me
                && self
                    .messages
                    .get(&conv.id)
                    .and_then(|l| l.last())
                    .is_some_and(|m| m.from_me && m.status.contains("READ"));
            col = col.child(
                div()
                    .id(SharedString::from(format!("c-{}", conv.id)))
                    .when(self.est_fantome(&conv.id), |d| d.opacity(0.5))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .pl(px(10.))
                    .rounded(rayon(mesure(16., 10.)))
                    .when(expressive(), |d| {
                        d.bg(th().carte).my(px(2.)).rounded(px(if choisie { 30. } else { 16. }))
                    })
                    .cursor_pointer()
                    .when(choisie, |d| d.bg(th().choisi).shadow(ombre_flottante()))
                    .when(!choisie, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouvrir_depuis_liste(id.clone());
                        cx.notify();
                    }))
                    // Right click: mute, and correct the automatic grouping.
                    .on_mouse_down(MouseButton::Right, {
                        let id = conv.id.clone();
                        cx.listener(move |this, ev: &gpui::MouseDownEvent, _, cx| {
                            cx.stop_propagation();
                            this.menu_groupe = Some(boite_groupes::MenuGroupe { id: id.clone(), pos: ev.position });
                            cx.notify();
                        })
                    })
                    .child(
                        div()
                            .relative()
                            .flex_none()
                            .py(px(10.))
                            .child(div().relative().child(self.avatar_liste_story(format!("story-rangee-{}", conv.id), conv, 50., cx)).when(self.en_ligne(conv), |d| {
                                d.child(presence::point_presence(50., if choisie { th().choisi } else { th().liste }))
                            }))
                            // As on Android: the service logo bottom right and the ✨ top
                            // right, both 36 % of the avatar (18 px), flush with its edges.
                            .when(badge, |d| {
                                let autres = piles.get(&conv.id).map(Vec::as_slice).unwrap_or(&[]);
                                let marque: AnyElement = if conv.id.starts_with("y:") {
                                    self.logo_de(&conv.id, 18.).into_any_element()
                                } else {
                                    logos_empiles(service_de(&conv.id), autres, 18.)
                                };
                                d.child(div().absolute().right(px(0.)).bottom(px(10.)).child(marque))
                            })
                            // A near or past deadline (§10 bis): ✨ top right.
                            .children(
                                self.badge_echeance(&conv.id, 18.)
                                    .map(|b| div().absolute().right(px(0.)).top(px(10.)).child(b)),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .gap(px(2.))
                            .py(px(10.))
                            .pr(px(10.))
                            // The line stays on a chosen row, invisible, so it keeps its height (no 1 px jump).
                            .when(i + 1 < n && !expressive(), |d| d.border_b_1().border_color(if choisie { gpui::transparent_black() } else { th().trait_fin }))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .justify_between()
                                    .gap(px(8.))
                                    .child(
                                        div()
                                            .truncate()
                                            .text_size(px(15. + self.plus_liste()))
                                            .text_color(th().texte_fort)
                                            .font_weight(if conv.unread { FontWeight::BOLD } else { FontWeight::SEMIBOLD })
                                            .child(texte_emoji(nom, th().texte_fort, Some(if conv.unread { FontWeight::BOLD } else { FontWeight::SEMIBOLD }))),
                                    )
                                    .child(
                                        div()
                                            .flex_none()
                                            .flex()
                                            .flex_row()
                                            .items_center()
                                            .gap(px(4.))
                                            .text_size(px(12. + self.plus_liste()))
                                            .text_color(if conv.unread { th().accent } else { th().texte_pale })
                                            .when(self.en_sourdine(&conv.id), |d| d.child(Self::icone_sourdine(12. + self.plus_liste(), th().texte_pale)))
                                            .when(epinglee && !reorganiser, |d| d.child(icone("pin", 12., th().texte_pale)))
                                            .when(!reorganiser, |d| d.child(heure(conv.time, true)))
                                            .when(reorganiser, |d| {
                                                let (h, b) = (conv.id.clone(), conv.id.clone());
                                                d.child(
                                                    Self::bouton_icone(SharedString::from(format!("monte-{}", conv.id)), "chevron-up", false)
                                                        .on_click(cx.listener(move |this, _, _, cx| {
                                                            cx.stop_propagation();
                                                            this.deplacer_favori(&h, -1);
                                                            cx.notify();
                                                        })),
                                                )
                                                .child(
                                                    Self::bouton_icone(SharedString::from(format!("descend-{}", conv.id)), "chevron-down", false)
                                                        .on_click(cx.listener(move |this, _, _, cx| {
                                                            cx.stop_propagation();
                                                            this.deplacer_favori(&b, 1);
                                                            cx.notify();
                                                        })),
                                                )
                                            }),
                                    ),
                            )
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(5.))
                                    .when(conv.from_me, |d| {
                                        d.child(icone(
                                            if lu_par_eux { "check-check" } else { "check" },
                                            14.,
                                            if lu_par_eux { th().accent } else { th().texte_pale },
                                        ))
                                    })
                                    .when(self.ecrit(&conv.id).is_some(), |d| {
                                        d.child(div().flex_1().child(ecrit::apercu_ecrit(13. + self.plus_liste())))
                                    })
                                    .when(self.ecrit(&conv.id).is_none(), |d| d.child(
                                        div()
                                            .flex_1()
                                            .truncate()
                                            .text_size(px(13. + self.plus_liste()))
                                            .child(texte_emoji(
                                                une_ligne(&self.apercu_conv(&conv)),
                                                if conv.unread { th().texte_fort } else { th().apercu },

                                                None,
                                            )),
                                    ))
                                    .when(conv.id.starts_with("y:") || !conv.account.is_empty(), |d| {
                                        let compte = if conv.id.starts_with("y:") {
                                            self.nom_service_id(&conv.id).to_string()
                                        } else {
                                            conv.account.clone()
                                        };
                                        d.child(
                                            div()
                                                .flex_none()
                                                .max_w(px(130.))
                                                .truncate()
                                                .text_size(px(11. + self.plus_liste()))
                                                .text_color(th().texte_pale)
                                                .child(compte),
                                        )
                                    })
                                    .when(conv.unread, |d| {
                                        d.child(div().flex_none().size(px(9.)).rounded(rayon(999.)).bg(degrade_accent()))
                                    }),
                            ),
                    ),
            );
        }
        if cachees > 0 {
            col = col.child(Self::ligne_anciennes(cachees, cx));
        }
        if !self.filtre.is_empty() {
            col = self.resultats_messages(col, cx);
        }
        col.children(self.menu_groupe_vue(cx))
    }

    /// Below the inbox: « N conversations plus anciennes cachées ·
    /// Afficher ». « Afficher » (Show) shows them until you leave the view.
    fn ligne_anciennes(n: usize, cx: &mut Context<Self>) -> impl IntoElement {
        let texte = if n == 1 {
            t("1 conversation plus ancienne cachée").to_string()
        } else {
            format!("{n} {}", t("conversations plus anciennes cachées"))
        };
        div()
            .flex()
            .flex_row()
            .flex_wrap()
            .justify_center()
            .gap(px(4.))
            .px(px(12.))
            .pt(px(14.))
            .pb(px(6.))
            .text_size(px(12.))
            .text_color(th().texte_pale)
            .child(format!("{texte} ·"))
            .child(
                div()
                    .id("afficher-anciennes")
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.anciennes_montrees = true;
                        cx.notify();
                    }))
                    .child(t("Afficher")),
            )
    }

    /// The search's « Messages » section: the messages containing
    /// the text, in all conversations, newest first.
    fn resultats_messages(&self, mut col: gpui::Stateful<Div>, cx: &mut Context<Self>) -> gpui::Stateful<Div> {
        let q = plier(&self.requete_globale);
        let resultats: Vec<&Trouve> = self
            .resultats_msgs
            .iter()
            .filter(|r| match self.vue {
                Vue::Service(s, numero) => comptes::appartient(&r.conv, s, numero) && !self.privee(&r.conv) && !self.ecartee(&r.conv),
                _ => !self.privee(&r.conv) && !self.ecartee(&r.conv),
            })
            .take(100)
            .collect();
        if q.is_empty() || resultats.is_empty() {
            return col;
        }
        col = col.child(
            div()
                .px(px(12.))
                .pt(px(14.))
                .pb(px(6.))
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte)
                .child(t("Messages")),
        );
        for (i, r) in resultats.into_iter().enumerate() {
            let conv = self.conv(&r.conv);
            let nom = conv.map(|c| self.nom_affiche(c)).unwrap_or_else(|| t("Sans nom").to_string());
            let photo = match conv {
                Some(c) => self.avatar_liste_story(format!("story-trouve-{i}"), c, 40., cx),
                None => avatar(&nom, "", false, None, 40.),
            };
            // Who wrote it, before the excerpt (in a group, or me).
            let qui = if r.from_me {
                format!("{} : ", t("Moi"))
            } else if conv.is_some_and(|c| c.group) && !r.sender.is_empty() {
                format!("{} : ", r.sender)
            } else {
                String::new()
            };
            let (texte, plage) = extrait(&ponts_langue::affiche(&r.text, false), &q);
            let plage = plage.map(|p| (p.start + qui.len()..p.end + qui.len(), alpha(couleur_trouve(), if th().ega { 1. } else { 0.45 })));
            let (cid, mid) = (r.conv.clone(), r.id.clone());
            col = col.child(
                div()
                    .id(("trouve", i))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .rounded(rayon(mesure(14., 10.)))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouvrir_resultat(cid.clone(), mid.clone());
                        cx.notify();
                    }))
                    .child(
                        div()
                            .relative()
                            .flex_none()
                            .child(photo)
                            .child(div().absolute().right(px(-3.)).bottom(px(-2.)).child(self.badge_avatar(&r.conv, 16.))),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .gap(px(2.))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .justify_between()
                                    .gap(px(8.))
                                    .child(div().truncate().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte_emoji(nom, th().texte_fort, Some(FontWeight::SEMIBOLD))))
                                    .child(div().flex_none().text_size(px(12.)).text_color(th().texte_pale).child(heure(r.time, true))),
                            )
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(13.))
                                    .child(texte_surligne(format!("{qui}{texte}"), th().apercu, None, plage)),
                            ),
                    ),
            );
        }
        col
    }
}
