//! Navigation rail, service tiles and their menus.

use super::*;

impl Reglages {
    /// Filter before measuring overflow so hidden accounts take no slot
    /// and contribute no unread count to the “•••” button.
    fn services_visibles_rail(&self, connu: impl Fn(Service) -> bool) -> Vec<Service> {
        self.services_ordonnes().into_iter().filter(|&s| !self.service_cache(s) && connu(s)).collect()
    }
}

impl Jasette {
    // ---- Drawing: the rail ----

    fn bouton_rail(id: impl Into<gpui::ElementId>, actif: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .relative()
            .size(px(44.))
            .rounded(rayon(14.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            // th().choisi is the dark theme's 0x3a3a3c; in EGA, the selection blue.
            .when(actif && !retro::retro(), |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
            .when(actif && expressive(), |d| d.bg(th().choisi).rounded(px(22.)))
            .when(!actif && !retro::retro(), |d| d.hover(|s| s.bg(ton(blanc(0.5), c(0x2c2c2e)))))
            // Live: the chosen key white with a blue edge; Sirène: pressed in.
            .when(actif && th().live, |d| {
                d.rounded(px(10.))
                    .border_1()
                    .border_color(c(0x6fa0de))
                    .bg(linear_gradient(180., linear_color_stop(c(0xffffff), 0.), linear_color_stop(c(0xd4e6fa), 1.)))
            })
            .when(!actif && th().live, |d| d.rounded(px(10.)).hover(|s| s.bg(blanc(0.6))))
            .when(actif && th().sirene, |d| d.bg(c(0xe8e6e0)).shadow(retro::relief(true)))
            .when(!actif && th().sirene, |d| d.hover(|s| s.shadow(retro::relief(false))))
    }

    pub(super) fn rail(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let en_reglages = self.section.is_some();
        // Connected services, and how many fit in the height measured
        // at the last draw: the fixed buttons above the line, the gear
        // and my avatar below always stay visible.
        let services = self.services_rail();
        let fixes = if self.prive.deverrouille { 6. } else { 5. };
        // py 14 × 2, the fixed buttons and the two at the bottom (44 px), the line
        // (1 + 2 × 4), the 8 px gaps between all these children and the flexible space.
        let occupe = 28. + (fixes + 2.) * 44. + 9. + 8. * (fixes + 3.);
        let (n_montres, plus) = if self.haut_rail.get() > 0. {
            tuiles_rail(services.len(), self.haut_rail.get() - occupe, 52., 12.)
        } else {
            (services.len(), false)
        };
        let montres = &services[..n_montres];
        let haut_rail = self.haut_rail.clone();
        let non_lus = self.non_lus();
        let non_lus_groupes = self.non_lus_groupes();
        let non_lus_archives = self.non_lus_archives();
        let initiale = self
            .reglages
            .email
            .as_deref()
            .and_then(|e| e.chars().next())
            .or_else(|| std::env::var("USER").ok().and_then(|u| u.chars().next()))
            .unwrap_or('J')
            .to_uppercase()
            .to_string();
        panneau(th().rail, th().rayon_rail)
            .when(th().live, |d| {
                d.bg(linear_gradient(180., linear_color_stop(c(0xd6e8fb), 0.), linear_color_stop(c(0xb9d6f6), 1.)))
            })
            .when(th().sirene, |d| d.p(px(0.)).shadow(retro::relief(false)))
            .w(px(68.))
            .flex_none()
            .h_full()
            .flex()
            .flex_col()
            .items_center()
            .gap(px(8.))
            .py(px(14.))
            .child(
                Self::bouton_rail("r-tout", !en_reglages && self.vue == Vue::Tout)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Tout;
                        // An open group (automatic grouping) closes.
                        this.groupe_ouvert = None;
                        cx.notify();
                    }))
                    .child(icone("inbox", 22., th().texte_fort))
                    .when(non_lus > 0, |d| d.child(pastille_nombre(non_lus, th().accent))),
            )
            .child(
                Self::bouton_rail("r-favoris", !en_reglages && self.galerie.is_none() && self.vue == Vue::Favoris)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Favoris;
                        cx.notify();
                    }))
                    .child(icone("star", 22., ton(th().texte_fort, th().icone))),
            )
            // The Groups tab: Discord servers, Telegram channels, WhatsApp
            // communities… (PROTOCOLE.md §5.13).
            .child(
                Self::bouton_rail("r-groupes", !en_reglages && self.galerie.is_none() && self.vue == Vue::Groupes)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        if this.vue == Vue::Groupes {
                            // A second click goes back to the services list.
                            this.serveur_ouvert = None;
                        }
                        this.vue = Vue::Groupes;
                        cx.notify();
                    }))
                    .child(icone("users", 22., ton(th().texte_fort, th().icone)))
                    // Red when I'm mentioned there (badge only: nothing
                    // comes back into the inbox).
                    .when(non_lus_groupes > 0, |d| {
                        d.child(pastille_nombre(
                            non_lus_groupes,
                            if self.mentions_groupes() { c(DANGER) } else { ton(th().texte_pale, th().accent) },
                        ))
                    }),
            )
            .child(
                Self::bouton_rail("r-archives", !en_reglages && self.vue == Vue::Archives)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Archives;
                        if !this.archives_chargees {
                            this.archives_chargees = true;
                            this.commande(json!({"cmd": "conversations", "folder": "archive", "count": 100}));
                        }
                        cx.notify();
                    }))
                    .child(icone("archive", 22., ton(th().texte_fort, th().icone)))
                    .when(non_lus_archives > 0, |d| d.child(pastille_nombre(non_lus_archives, ton(th().texte_pale, th().accent)))),
            )
            // The Private view: only while it is unlocked.
            .when(self.prive.deverrouille, |d| {
                d.child(
                    Self::bouton_rail("r-privees", !en_reglages && self.galerie.is_none() && self.vue == Vue::Privees)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.ouvrir_privees();
                            cx.notify();
                        }))
                        .child(icone("lock-keyhole", 22., ton(th().texte_fort, th().icone))),
                )
            })
            .child(
                Self::bouton_rail("r-medias", !en_reglages && self.galerie == Some(None))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.ouvrir_galerie(None);
                        cx.notify();
                    }))
                    .child(icone("images", 22., ton(th().texte_fort, th().icone))),
            )
            .child(div().w(px(32.)).h(px(1.)).my(px(4.)).bg(ton(blanc(0.8), c(0x38383a))))
            .children(montres.iter().map(|&(s, n)| self.tuile_rail(s, n, en_reglages, cx)))
            // Overflow: services that don't fit move into a
            // modal; "•••" takes the last spot (never otherwise).
            .when(plus, |d| {
                let caches = &services[montres.len()..];
                let actif = !en_reglages && caches.iter().any(|&(s, n)| self.vue == Vue::Service(s, n));
                let n: usize = caches.iter().map(|&(s, n)| self.non_lus_service(s, n)).sum();
                d.child(
                    Self::bouton_rail("r-plus-services", actif || self.modale_services)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.modale_services = true;
                            cx.notify();
                        }))
                        .child(icone("ellipsis", 22., ton(th().texte_fort, th().icone)))
                        .when(n > 0, |d| d.child(pastille_nombre(n, ton(c(DANGER), th().accent)))),
                )
            })
            .child(div().flex_1())
            // The gear: Settings; my avatar, below: my profile
            // (« Quoi de neuf ? », the avatar), like « Moi » (Me) on Android.
            .child(
                Self::bouton_rail("r-reglages", en_reglages && self.section != Some(Section::Moi))
                    .on_click(cx.listener(|this, _, _, cx| {
                        // On entering Settings: the accounts list, not
                        // an add screen left open from a previous visit.
                        if this.section.is_none() || this.section == Some(Section::Moi) {
                            this.ajout_compte = false;
                            this.ajout_service = None;
                            this.section = Some(Section::Comptes);
                        }
                        cx.notify();
                    }))
                    .child(icone("settings", 22., ton(th().texte_fort, th().icone))),
            )
            .child(
                Self::bouton_rail("r-moi", self.section == Some(Section::Moi))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = Some(Section::Moi);
                        cx.notify();
                    }))
                    .child(self.mon_avatar(&initiale, 36.))
                    // My « Quoi de neuf ? » note: a thought bubble on the avatar.
                    .children(self.bulle_note_avatar()),
            )
            // The rail's real height (resized window, Sirène's menu
            // bar…): measured at every draw, a redraw if it changes.
            .relative()
            .child(
                gpui::canvas(
                    move |bornes, fenetre, _| {
                        let h = f32::from(bornes.size.height);
                        if (haut_rail.get() - h).abs() > 0.5 {
                            haut_rail.set(h);
                            fenetre.refresh();
                        }
                    },
                    |_, _, _, _| {},
                )
                .absolute()
                .top_0()
                .left_0()
                .size_full(),
            )
    }

    /// The rail and its overflow menu share the same visible services.
    fn services_rail(&self) -> Vec<(Service, Option<u32>)> {
        self.par_compte(self.reglages.services_visibles_rail(|s| match s {
            Service::GoogleMessages => self.etat != Etat::NonAssocie && !self.google_absent,
            _ => self.meta(s).deja_connu(s),
        }))
    }

    /// A service's tile in the left column.
    fn tuile_rail(&self, svc: Service, numero: Option<u32>, en_reglages: bool, cx: &mut Context<Self>) -> gpui::Stateful<Div> {
        let etat = self.compte_numero(svc, numero).map_or_else(|| self.etat_de(svc), |c| c.etat);
        let charge = matches!(etat, Etat::Association | Etat::Connexion | Etat::Reconnexion);
        // Google shows its own unread count. Other services signal an offline phone.
        let (alerte, non_lus) = if svc == Service::GoogleMessages {
            let probleme = !matches!(etat, Etat::Pret | Etat::Demarrage);
            (probleme && !charge, if probleme { 0 } else { self.non_lus_service(svc, numero) })
        } else {
            (etat == Etat::TelephoneHorsLigne, 0)
        };
        Self::bouton_rail(SharedString::from(format!("{}-{}", svc.id_rail(), numero.unwrap_or(0))), !en_reglages && self.vue == Vue::Service(svc, numero))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.section = None;
                this.galerie = None;
                this.vue = Vue::Service(svc, numero);
                cx.notify();
            }))
            .on_mouse_down(MouseButton::Right, cx.listener(move |this, _, _, cx| {
                this.menu_rail = Some((svc, numero));
                cx.stop_propagation();
                cx.notify();
            }))
            .child(logo_tuile(svc, 32., false))
            .children(self.rang_compte(svc, numero).map(|n| pastille_en_ligne(n as usize, th().accent).absolute().top(px(-2.)).left(px(-2.))))
            .when_some(self.compte_numero(svc, numero), |d, compte| {
                let etiquette = compte.libelle();
                d.tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(etiquette.clone()).build(w, cx))
            })
            .when(charge, |d| d.child(pastille_chargement(svc.id_chargement())))
            .when(alerte, |d| d.child(pastille_alerte()))
            .when(non_lus > 0, |d| d.child(pastille_nombre(non_lus, ton(c(DANGER), th().accent))))
            .children(self.menu_rail_vue(svc, numero, cx))
    }

    /// The rail's "•••" modal: visible connected services, like
    /// Settings > Accounts (logo, name, account, state, unread). A click opens the
    /// service's view, like its tile.
    pub(super) fn modale_services(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.modale_services {
            return None;
        }
        // Scrollable, never taller than the window (measured by the rail).
        let haut = self.haut_rail.get();
        let haut_liste = if haut > 0. { (haut - 90.).clamp(120., 420.) } else { 420. };
        let mut liste = div().id("modale-services-liste").flex().flex_col().gap(px(2.)).max_h(px(haut_liste)).overflow_y_scroll();
        for (svc, numero) in self.services_rail() {
            let etat = self.compte_numero(svc, numero).map_or_else(|| self.etat_de(svc), |c| c.etat);
            let n = self.non_lus_service(svc, numero);
            let actif = self.section.is_none() && self.vue == Vue::Service(svc, numero);
            let compte = if let Some(c) = self.compte_numero(svc, numero) {
                Some(c.libelle())
            } else if matches!(svc, Service::GoogleMessages | Service::Claude) {
                None
            } else {
                self.meta(svc).nom.clone()
            };
            liste = liste.child(
                div()
                    .id(SharedString::from(format!("modale-service-{}-{}", svc.id_rail(), numero.unwrap_or(0))))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .rounded(rayon(12.))
                    .cursor_pointer()
                    .when(actif, |d| d.bg(th().choisi))
                    .when(!actif, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.modale_services = false;
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Service(svc, numero);
                        cx.notify();
                    }))
                    .child(logo_tuile(svc, 36., false))
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .child(div().text_size(px(14.5)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(comptes::nom_numero(nom_tuile(svc), self.rang_compte(svc, numero))))
                            .children(compte.map(|c| div().truncate().text_size(px(12.5)).text_color(th().texte).child(c)))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(6.))
                                    .child(div().size(px(8.)).rounded(rayon(4.)).bg(c(etat.couleur())))
                                    .child(div().text_size(px(12.5)).text_color(th().texte_pale).child(t(etat.texte()))),
                            ),
                    )
                    .when(n > 0, |d| {
                        d.child(
                            div()
                                .flex_none()
                                .px(px(7.))
                                .py(px(1.))
                                .rounded(rayon(999.))
                                .bg(th().accent)
                                .text_size(px(12.))
                                .text_color(blanc(1.))
                                .child(if n > 99 { "99+".to_string() } else { n.to_string() }),
                        )
                    }),
            );
        }
        Some(
            div()
                .id("modale-services")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.modale_services = false;
                    cx.notify();
                }))
                .child(
                    groupe()
                        .id("modale-services-carte")
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .w(px(380.))
                        .px(px(14.))
                        .py(px(14.))
                        .gap(px(8.))
                        .on_click(|_, _, cx| cx.stop_propagation())
                        .child(
                            div()
                                .px(px(10.))
                                .text_size(px(16.))
                                .font_weight(FontWeight::BOLD)
                                .text_color(th().texte_fort)
                                .child(t("Services")),
                        )
                        .child(liste),
                )
                .into_any_element(),
        )
    }

    /// Right-click to hide a service. Settings > Accounts can restore it.
    fn menu_rail_vue(&self, svc: Service, numero: Option<u32>, cx: &mut Context<Self>) -> Option<gpui::Deferred> {
        if self.menu_rail != Some((svc, numero)) {
            return None;
        }
        let menu = verre(0.96, 14.)
            .id("menu-rail")
            .absolute()
            .left(px(50.))
            .top(px(4.))
            .w(px(290.))
            .p(px(6.))
            .shadow(ombre_verre())
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .on_mouse_down_out(cx.listener(|this, _, _, cx| {
                this.menu_rail = None;
                cx.notify();
            }))
            .child(
                div()
                    .id("menu-rail-basculer")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .px(px(12.))
                    .py(px(9.))
                    .rounded(rayon(10.))
                    .text_size(px(14.))
                    .text_color(th().texte_fort)
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.montrer_service(svc, false);
                        this.menu_rail = None;
                        cx.notify();
                    }))
                    .child(icone("eye-off", 16., th().texte_fort))
                    .child(t("Masquer ce service")),
            );
        Some(gpui::deferred(menu).with_priority(1))
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn masquer_libere_la_place_et_conserve_l_ordre_des_comptes() {
        let mut r = Reglages::default();
        r.ordre_services = ["sms", "google", "messenger", "instagram"].map(String::from).to_vec();
        let connus = |s| matches!(s, Service::GoogleMessages | Service::Sms | Service::Messenger | Service::Instagram);
        let cles = |r: &Reglages| r.services_visibles_rail(connus).into_iter().map(|s| s.cle()).collect::<Vec<_>>();
        let avant = cles(&r);
        assert_eq!(tuiles_rail(avant.len(), 168., 52., 12.), (2, true));
        r.montrer_service(Service::GoogleMessages, false);
        assert_eq!(cles(&r), ["sms", "messenger", "instagram"]);
        assert_eq!(tuiles_rail(cles(&r).len(), 168., 52., 12.), (3, false));
        assert!(r.services_ordonnes()[1] == Service::GoogleMessages);
        r.montrer_service(Service::GoogleMessages, true);
        assert_eq!(cles(&r), avant);
        for s in r.services_visibles_rail(connus) {
            r.montrer_service(s, false);
        }
        assert!(cles(&r).is_empty());
    }
}
