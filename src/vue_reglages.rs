//! Settings navigation and appearance controls.

use super::*;

impl Jasette {
    // ---- Drawing: the settings ----

    /// Appearance: the choice of the Head grid, one tile per grid, with
    /// its preview (one dot per avatar, at the list's scale).
    /// The points added to the conversation list's text (« plus grosse », larger).
    pub(super) fn plus_liste(&self) -> f32 {
        if self.reglages.liste_grosse { 1.5 } else { 0. }
    }

    /// A notched track (the text size dimmer, the older
    /// conversations slider): a line, one dot per notch, a knob
    /// on the `choisi` notch. A click, or dragging the knob: each notch
    /// hovered with the left button down becomes the value (`poser`: true if
    /// it changed).
    fn piste_crans(
        id: &'static str,
        n: usize,
        choisi: usize,
        poser: fn(&mut Self, usize) -> bool,
        cx: &mut Context<Self>,
    ) -> Div {
        let mut piste = div().flex_1().flex().flex_row().h(px(32.));
        for i in 0..n {
            let rempli = i <= choisi;
            let couleur = if rempli { th().accent } else { th().trait_fin };
            // Each notch: half a line on each side (nothing past the ends).
            let gauche = if i == 0 { hsla(0., 0., 0., 0.) } else { couleur };
            let droite = if i + 1 == n { hsla(0., 0., 0., 0.) } else if i < choisi { th().accent } else { th().trait_fin };
            piste = piste.child(
                div()
                    .id((id, i))
                    .flex_1()
                    .h_full()
                    .relative()
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        if poser(this, i) {
                            cx.notify();
                        }
                    }))
                    .on_mouse_move(cx.listener(move |this, ev: &gpui::MouseMoveEvent, _, cx| {
                        if ev.pressed_button == Some(MouseButton::Left) && poser(this, i) {
                            cx.notify();
                        }
                    }))
                    .child(div().absolute().left_0().w(gpui::relative(0.5)).top(px(14.)).h(px(4.)).bg(gauche))
                    .child(div().absolute().right_0().w(gpui::relative(0.5)).top(px(14.)).h(px(4.)).bg(droite))
                    .child(if i == choisi {
                        div()
                            .size(px(20.))
                            .rounded(rayon(999.))
                            .bg(th().accent)
                            .border_2()
                            .border_color(blanc(1.))
                            .shadow(ombre_flottante())
                    } else {
                        div().size(px(8.)).rounded(rayon(999.)).bg(couleur)
                    }),
            );
        }
        piste
    }

    /// The « Cacher les conversations plus anciennes de la boîte de
    /// réception » slider: the value right of the title, the notched track below.
    fn choix_cacher_apres(&self, cx: &mut Context<Self>) -> Div {
        let jours = self.reglages.cacher_apres_jours;
        // A value off the notches (coming from elsewhere): the closest notch.
        let choisi = CACHER_APRES_JOURS
            .iter()
            .enumerate()
            .min_by_key(|(_, j)| j.abs_diff(jours))
            .map(|(i, _)| i)
            .unwrap_or(0);
        let piste = Self::piste_crans("cacher-apres", CACHER_APRES_JOURS.len(), choisi, |this, i| {
            let j = CACHER_APRES_JOURS[i];
            if this.reglages.cacher_apres_jours == j {
                return false;
            }
            this.reglages.cacher_apres_jours = j;
            // A mark: kept, and shared by the Jasette server if there is one.
            this.marques_changees();
            true
        }, cx);
        div()
            .flex()
            .flex_col()
            .gap(px(6.))
            .px(px(16.))
            .pt(px(13.))
            .pb(px(8.))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_start()
                    .gap(px(14.))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(
                                div()
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(th().texte_fort)
                                    .child(t("Cacher les conversations plus anciennes de la boîte de réception")),
                            )
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(
                                "Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours.",
                            ))),
                    )
                    .child(
                        div()
                            .flex_none()
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(if jours > 0 { th().accent } else { th().texte_pale })
                            .child(nom_cacher_apres(CACHER_APRES_JOURS[choisi])),
                    ),
            )
            .child(piste)
    }

    /// The dimmer for message text size, with a live preview.
    fn choix_taille_messages(&self, cx: &mut Context<Self>) -> Div {
        let actuelle = self.reglages.taille_messages;
        let choisi = TAILLES_MESSAGES
            .iter()
            .enumerate()
            .min_by(|a, b| (a.1 - actuelle).abs().total_cmp(&(b.1 - actuelle).abs()))
            .map(|(i, _)| i)
            .unwrap_or(2);
        let piste = Self::piste_crans("taille-msg", TAILLES_MESSAGES.len(), choisi, |this, i| {
            let e = TAILLES_MESSAGES[i];
            if this.reglages.taille_messages == e {
                return false;
            }
            this.reglages.taille_messages = e;
            this.reglages.garder();
            true
        }, cx);
        let curseur = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .child(div().text_size(px(12.)).text_color(th().texte_pale).child("A"))
            .child(piste)
            .child(div().text_size(px(20.)).text_color(th().texte_pale).child("A"));
        // The preview: one received bubble, one sent, at the chosen size.
        let bulle = |texte: &'static str, moi: bool| {
            let d = div()
                .max_w(px(360.))
                .px(px(mesure(14., 12.)))
                .py(px(mesure(8., 7.)))
                .rounded(rayon(mesure(20., 18.)))
                .border_1()
                .text_size(gpui::rems(actuelle))
                .child(t(texte));
            if moi {
                d.border_color(hsla(0., 0., 0., 0.)).bg(degrade_accent()).text_color(blanc(1.))
            } else {
                d.bg(th().surface).border_color(th().surface_bord).text_color(th().texte_fort)
            }
        };
        let apercu = div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .p(px(14.))
            .rounded(rayon(14.))
            .bg(th().fil)
            .child(div().flex().flex_row().child(bulle("On se voit au chalet vendredi ?", false)))
            .child(div().flex().flex_row().justify_end().child(bulle("Oui ! J'apporte les guimauves.", true)));
        // The « Liste des conversations plus grosse » checkbox, just under the dimmer.
        let coche = self.reglages.liste_grosse;
        let case = div()
            .id("liste-grosse")
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .cursor_pointer()
            .on_click(cx.listener(|this, _, _, cx| {
                this.reglages.liste_grosse = !this.reglages.liste_grosse;
                this.reglages.garder();
                cx.notify();
            }))
            .child(
                div()
                    .size(px(20.))
                    .flex_none()
                    .rounded(rayon(5.))
                    .border_2()
                    .border_color(if coche { th().accent } else { th().texte_pale })
                    .when(coche, |d| d.bg(th().accent))
                    .flex()
                    .items_center()
                    .justify_center()
                    .when(coche, |d| d.child(icone("check", 14., blanc(1.)))),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .child(div().text_color(th().texte_fort).child(t("Liste des conversations plus grosse")))
                    .child(
                        div()
                            .text_size(px(12.))
                            .text_color(th().texte_pale)
                            .child(t("Noms, aperçus, heures et titres des Head un peu plus gros.")),
                    ),
            );
        div()
            .flex()
            .flex_col()
            .gap(px(14.))
            .p(px(14.))
            .child(curseur)
            .child(case)
            .child(apercu)
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte_pale)
                    .child(format!("{} {} %", t("Texte des messages :"), (actuelle * 100.).round())),
            )
    }

    fn choix_grille_head(&self, cx: &mut Context<Self>) -> Div {
        let mut tuiles = div().flex().flex_row().flex_wrap().gap(px(8.));
        for (i, cols) in COLONNES_HEAD.into_iter().enumerate() {
            let choisie = self.reglages.colonnes_head() == cols;
            // The preview: three rows of dots, at the list's scale (brought down to 76 px).
            let rangees = 3;
            let m = MesuresHead::pour(cols);
            let echelle = 76. / HEAD_LARGEUR;
            let cellule = (m.cellule_w * echelle).max(4.);
            let point = (m.avatar * echelle).max(3.).round();
            let mut apercu = div().flex().flex_col().gap(px(3.));
            for _ in 0..rangees {
                let mut rangee = div().flex().flex_row();
                for _ in 0..cols {
                    rangee = rangee.child(
                        div()
                            .w(px(cellule))
                            .flex()
                            .justify_center()
                            .child(div().size(px(point)).rounded(rayon(999.)).bg(alpha(th().accent, 0.85))),
                    );
                }
                apercu = apercu.child(rangee);
            }
            let titre = format!("{cols} {}", t("colonnes"));
            let detail = format!("{} px", m.avatar.round());
            let v = cols.to_string();
            tuiles = tuiles.child(
                div()
                    .id(("grille-head", i))
                    .w(px(104.))
                    .flex()
                    .flex_col()
                    .items_center()
                    .gap(px(6.))
                    .p(px(8.))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .border_2()
                    .border_color(if choisie { th().accent } else { hsla(0., 0., 0., 0.) })
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.reglages.head_grille = v.clone();
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(
                        div()
                            .w(px(84.))
                            .h(px(52.))
                            .rounded(rayon(8.))
                            .border_1()
                            .border_color(th().trait_fin)
                            .bg(th().liste)
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(apercu),
                    )
                    .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).whitespace_nowrap().child(titre))
                    .child(div().text_size(px(11.)).text_color(th().texte_pale).whitespace_nowrap().child(detail)),
            );
        }
        div()
            .flex()
            .flex_col()
            .gap(px(10.))
            .p(px(14.))
            .child(tuiles)
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte_pale)
                    .child(t("Tous les Head sont montrés : la grille prend autant de rangées qu'il faut.")),
            )
    }

    pub(super) fn reglages_vue(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let section = self.section.unwrap_or(Section::Comptes);
        let item = |id: &'static str, s: Section, nom: &'static str, ic: &'static str, couleur: u32, compte: Option<usize>| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(10.))
                .py(px(9.))
                .rounded(rayon(14.))
                .cursor_pointer()
                .when(section == s, |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
                .when(section != s, |d| d.hover(|st| st.bg(ton(blanc(0.5), th().survol))))
                .child(
                    div()
                        .size(px(30.))
                        .rounded(rayon(9.))
                        .bg(if th().ega { ega_fond(c(couleur)) } else { c(couleur) })
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone(ic, 17., blanc(1.))),
                )
                .child(div().flex_1().text_color(th().texte_fort).child(nom))
                .when_some(compte, |d, n| {
                    d.child(
                        div()
                            .px(px(8.))
                            .rounded(rayon(999.))
                            .bg(ton(blanc(0.7), c(0x48484a)))
                            .text_size(px(12.))
                            .text_color(th().texte)
                            .child(n.to_string()),
                    )
                })
        };
        let comptes_actifs = usize::from(self.etat.associe())
            + SERVICES_META.into_iter().filter(|s| self.meta(*s).connecte()).map(|s| self.comptes_de(s).len().max(1)).sum::<usize>();
        let gauche = panneau(th().liste, th().rayon_liste)
            .w(px(300.))
            .flex_none()
            .h_full()
            .flex()
            .flex_col()
            .gap(px(4.))
            .p(px(14.))
            .child(
                div()
                    .px(px(8.))
                    .pt(px(4.))
                    .pb(px(10.))
                    .text_size(px(mesure(22., 18.)))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .child(t("Réglages")),
            )
            .child(
                div()
                    .id("moi-entete")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .mb(px(6.))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .when(section == Section::Moi, |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
                    .when(section != Section::Moi, |d| d.hover(|st| st.bg(ton(blanc(0.5), th().survol))))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = Some(Section::Moi);
                        cx.notify();
                    }))
                    .child(
                        div()
                            .id("moi-avatar")
                            .relative()
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.85))
                            .on_click(cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.section = Some(Section::Moi);
                                this.menu_avatar = true;
                                cx.notify();
                            }))
                            .child(self.mon_avatar("J", 40.))
                            .child(
                                div()
                                    .absolute()
                                    .right(px(-3.))
                                    .bottom(px(-3.))
                                    .size(px(18.))
                                    .rounded(rayon(18.))
                                    .bg(ton(blanc(1.), c(0x3a3a3c)))
                                    .border_1()
                                    .border_color(ton(rgba(0x0000001a).into(), th().liste))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .child(icone("pencil", 10., th().texte)),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .min_w(px(0.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Moi")))
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(
                                        // My current note (« Quoi de neuf ? »), otherwise the account.
                                        self.note_actuelle()
                                            .map(|n| n.text.clone())
                                            .or_else(|| self.reglages.email.clone())
                                            .unwrap_or_else(|| t("Compte local").into()),
                                    ),
                            ),
                    ),
            )
            .child(
                item("s-comptes", Section::Comptes, t("Comptes"), "at-sign", ACCENT_2, Some(comptes_actifs)).on_click(
                    cx.listener(|this, _, _, cx| {
                        // « Comptes » always shows the list of connected accounts,
                        // even if the add screen was left open.
                        this.section = Some(Section::Comptes);
                        this.ajout_compte = false;
                        this.ajout_service = None;
                        cx.notify();
                    }),
                ),
            )
            .child(item("s-notifs", Section::Notifications, t("Notifications"), "bell", SUCCES, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::Notifications);
                    cx.notify();
                }),
            ))
            .child(item("s-sons", Section::Sons, t("Sons"), "volume-2", 0xf59e0b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Sons);
                    cx.notify();
                },
            )))
            .child(item("s-qdn", Section::QuoiDeNeuf, notes::tr("Quoi de neuf", "What's up"), "message-circle", 0x14b8a6, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::QuoiDeNeuf);
                    cx.notify();
                }),
            ))
            .child(item("s-apparence", Section::Apparence, t("Apparence"), "palette", ROSE, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::Apparence);
                    cx.notify();
                }),
            ))
            .child(item("s-serveur", Section::Serveur, t("Serveur Jasette"), "server", 0x8b5cf6, None).on_click(cx.listener(
                |this, _, window, cx| {
                    this.section = Some(Section::Serveur);
                    if this.reglages.mode_serveur == "serveur" {
                        this.lister_appareils(cx);
                        this.lire_funnel(cx);
                    }
                    if !this.reglages.mode_serveur.is_empty() {
                        this.action_mcp("etat", None, cx);
                        this.action_contexte("etat", window, cx);
                    }
                    cx.notify();
                },
            )))
            .child(item("s-prive", Section::Prive, t("Liste privée"), "lock", 0xf59e0b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Prive);
                    cx.notify();
                },
            )))
            .child(item("s-spam", Section::Spam, t("Spam"), "shield-alert", 0xef4444, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Spam);
                    this.spam.confirmer = None;
                    this.spam.vider = false;
                    cx.notify();
                },
            )))
            .child(item("s-poubelle", Section::Poubelle, ouverts::tr("Poubelle", "Trash"), "trash", 0x64748b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Poubelle);
                    this.poubelle_vider = false;
                    cx.notify();
                },
            )))
            .child(item("s-langue", Section::Langue, t("Langue"), "languages", 0x0ea5e9, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Langue);
                    cx.notify();
                },
            )))
            .child(item("s-apropos", Section::APropos, t("À propos"), "info", 0x64748b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::APropos);
                    cx.notify();
                },
            )));

        let contenu: AnyElement = match section {
            // The Google login screen only if Google is not connected;
            // otherwise « Ajouter un compte » shows the list of other services.
            // WhatsApp, Signal and X: their pairing screen, first.
            Section::Comptes if self.ajout_service.is_some() => self.ecran_ajout_service(cx),
            // Only when adding was requested: a Google login left
            // open in the background must not replace the account list.
            Section::Comptes if self.ajout_compte && !self.etat.associe() => {
                self.ecran_connexion(cx).into_any_element()
            }
            Section::Comptes if self.ajout_compte => self.ecran_choix_service(cx),
            Section::Comptes => self.comptes(cx).into_any_element(),
            Section::Serveur => self.serveur_vue(cx),
            Section::Prive => self.reglages_prive(cx),
            Section::Spam => self.reglages_spam(cx),
            Section::Poubelle => self.reglages_poubelle(cx),
            Section::Sons => self.reglages_sons(cx),
            Section::Moi => self.moi_vue(cx),
            Section::QuoiDeNeuf => self.reglages_quoi_de_neuf(cx),
            Section::Notifications => carte_section("Notifications")
                .child(
                    groupe()
                        .child(ligne_interrupteur(
                            "n-bureau",
                            t("Notifications de bureau"),
                            t("Une bulle quand un message arrive et que Jasette n'est pas au premier plan."),
                            self.reglages.notifications,
                            cx.listener(|this, _, _, cx| {
                                this.reglages.notifications = !this.reglages.notifications;
                                this.reglages.garder();
                                cx.notify();
                            }),
                        ))
                        .child(separateur())
                        .child(ligne_interrupteur(
                            "n-apercu",
                            t("Aperçu du message"),
                            t("Montrer le texte du message dans la notification."),
                            self.reglages.apercu,
                            cx.listener(|this, _, _, cx| {
                                this.reglages.apercu = !this.reglages.apercu;
                                this.reglages.garder();
                                cx.notify();
                            }),
                        )),
                )
                .child(div().h(px(14.)))
                .child(
                    groupe().child(ligne_interrupteur(
                        "n-demarrage",
                        t("Ouvrir avec l'ordinateur"),
                        t("Jasette s'ouvre toute seule à l'ouverture de session : les messages arrivent dès le départ."),
                        demarrage_auto(),
                        cx.listener(|this, _, _, cx| {
                            if let Err(e) = regler_demarrage_auto(!demarrage_auto()) {
                                this.erreur = Some(e);
                            }
                            cx.notify();
                        }),
                    )),
                )
                .into_any_element(),
            Section::Apparence => {
                // The rows of a rounded group: GPUI does not clip children
                // to corners, so the hover background itself takes the group's corners
                // (minus its border) at the top for the first, at the bottom for the last.
                let r = mesure(17., 12.);
                let choix = |id: &'static str, choix: Theme, titre: &'static str, detail: &'static str, apercu: Div| {
                    let teinte_id = teinte().id;
                    div()
                        .id(id)
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(14.))
                        .p(px(14.))
                        .cursor_pointer()
                        .when(choix == Theme::Sombre, |d| d.rounded_t(rayon(r)))
                        .when(choix == Theme::Sirene, |d| d.rounded_b(rayon(r)))
                        .hover(|s| s.bg(if th().ega { th().survol } else { ton(blanc(0.5), c(0x2a2a2c)) }))
                        .child(apercu.flex_none().size(px(54.)).rounded(rayon(14.)).border_1())
                        .child(
                            div()
                                .flex_1()
                                .flex()
                                .flex_col()
                                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre))
                                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                        )
                        .when(theme() == choix, |d| d.child(icone("check", 20., th().accent)))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.reglages.theme = choix.id().into();
                            this.reglages.garder();
                            appliquer_theme(choix, teinte_id, cx);
                            cx.refresh_windows();
                            cx.notify();
                        }))
                };
                // The EGA preview: a small DOS window, blue bar, lines of text.
                let ligne_ega = |w: f32, couleur: u32| div().h(px(3.)).w(px(w)).bg(c(couleur));
                let apercu_ega = div()
                    .bg(c(EGA_NOIR))
                    .border_color(c(EGA_GRIS_CLAIR))
                    .flex()
                    .flex_col()
                    .gap(px(4.))
                    // The blue title bar inset from the corners: GPUI does not clip
                    // children, a full-width bar would spill past the rounding.
                    .child(div().mt(px(7.)).mx(px(7.)).h(px(6.)).rounded(px(1.)).bg(c(EGA_BLEU)))
                    .child(div().flex().flex_col().gap(px(4.)).px(px(7.))
                        .child(ligne_ega(28., EGA_JAUNE))
                        .child(ligne_ega(38., EGA_GRIS_CLAIR))
                        .child(ligne_ega(22., EGA_CYAN_VIF))
                        .child(ligne_ega(32., EGA_MAGENTA_VIF)));
                // The glass tints: one round swatch per tint, the chosen one circled.
                let verre_actif = theme() == Theme::Verre;
                let mut pastilles = div().flex().flex_row().flex_wrap().gap(px(10.));
                for (i, t) in TEINTES.iter().enumerate() {
                    let choisie = verre_actif && teinte().id == t.id;
                    let id = t.id;
                    pastilles = pastilles.child(
                        div()
                            .id(("teinte", i))
                            .size(px(38.))
                            .rounded(rayon(999.))
                            .border_2()
                            .border_color(if choisie { c(t.accent) } else { hsla(0., 0., 0., 0.) })
                            .flex()
                            .items_center()
                            .justify_center()
                            .when(verre_actif, |d| {
                                d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                    this.reglages.teinte = id.into();
                                    this.reglages.garder();
                                    appliquer_theme(Theme::Verre, id, cx);
                                    cx.refresh_windows();
                                    cx.notify();
                                }))
                            })
                            .child(
                                div()
                                    .size(px(28.))
                                    .rounded(rayon(999.))
                                    .border_1()
                                    .border_color(ton(blanc(0.9), c(0x48484a)))
                                    .bg(linear_gradient(
                                        135.,
                                        linear_color_stop(hsla(t.angle / 360., 0.75, 0.86, 1.), 0.),
                                        linear_color_stop(c(t.accent), 1.),
                                    )),
                            ),
                    );
                }
                carte_section(t("Apparence"))
                    .child(
                        groupe()
                            .child(choix(
                                "t-sombre",
                                Theme::Sombre,
                                t("Sombre"),
                                t("Aplats gris et fil noir, bulles plates."),
                                div()
                                    .bg(linear_gradient(
                                        90.,
                                        linear_color_stop(c(0x252527), 0.5),
                                        linear_color_stop(c(0x000000), 0.5),
                                    ))
                                    .border_color(ton(blanc(0.9), c(0x48484a))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-expressive",
                                Theme::Expressive,
                                "Material 3 Expressive",
                                t("Violet éclatant, sélection menthe et formes arrondies."),
                                div()
                                    .bg(c(0xf1eafa))
                                    .border_color(c(0xdad1e6))
                                    .flex().flex_col().items_center().justify_center().gap(px(5.))
                                    .child(div().w(px(38.)).h(px(14.)).rounded(px(7.)).bg(c(0x6638cb)))
                                    .child(div().flex().flex_row().gap(px(4.))
                                        .child(div().size(px(19.)).rounded(px(10.)).bg(c(0xffb599)))
                                        .child(div().w(px(15.)).h(px(19.)).rounded(px(5.)).bg(c(0xafeedd)))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-expressive-dark",
                                Theme::ExpressiveDark,
                                if anglais() { "Expressive Black" } else { "Expressif noir" },
                                if anglais() { "Black background, lavender accents and rounded shapes." } else { "Fond noir, accents lavande et formes arrondies." },
                                div()
                                    .bg(c(0x000000))
                                    .border_color(c(0x473e56))
                                    .flex().flex_col().items_center().justify_center().gap(px(5.))
                                    .child(div().w(px(38.)).h(px(14.)).rounded(px(7.)).bg(c(0x7041cc)))
                                    .child(div().flex().flex_row().gap(px(4.))
                                        .child(div().size(px(19.)).rounded(px(10.)).bg(c(0xffb599)))
                                        .child(div().w(px(15.)).h(px(19.)).rounded(px(5.)).bg(c(0x12483f)))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-verre",
                                Theme::Verre,
                                t("Verre"),
                                t("Verre clair sur halos pastel."),
                                div()
                                    .bg(linear_gradient(
                                        135.,
                                        linear_color_stop(ca(teinte().accent, 0.5), 0.),
                                        linear_color_stop(ca(teinte().halo, 0.6), 1.),
                                    ))
                                    .border_color(ton(blanc(0.9), c(0x48484a))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-ega",
                                Theme::Ega,
                                t("EGA"),
                                t("Seize couleurs et police IBM, comme un PC de 1984."),
                                apercu_ega,
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-live",
                                Theme::Live,
                                "Live",
                                t("Bleu ciel brillant, photos au cadre vert, style messagerie rétro."),
                                retro::apercu_live(),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-sirene",
                                Theme::Sirene,
                                "Sirène",
                                t("Gris rétro, reliefs biseautés, barre de titre verte, coins carrés."),
                                retro::apercu_sirene(),
                            )),
                    )
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Grille du Head")),
                    )
                    .child(groupe().child(self.choix_grille_head(cx)))
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Grosseur du texte des messages")),
                    )
                    .child(groupe().child(self.choix_taille_messages(cx)))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-heures",
                        t("Afficher l'heure de chaque message"),
                        t("Le jour et l'heure sous chaque message. Le bouton (i) d'une conversation les bascule."),
                        self.reglages.heures_messages,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.heures_messages = !this.reglages.heures_messages;
                            this.reglages.garder();
                            this.details_heures = this.reglages.heures_messages;
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(
                        groupe()
                            .child(ligne_interrupteur(
                                "a-pastille-canaux",
                                t("Pastille sur l'onglet Canaux"),
                                t("Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux."),
                                self.reglages.pastille_canaux,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.pastille_canaux = !this.reglages.pastille_canaux;
                                    this.reglages.garder();
                                    cx.notify();
                                }),
                            ))
                            .child(separateur())
                            .child(ligne_interrupteur(
                                "a-pastille-archives",
                                t("Pastille sur l'onglet Archives"),
                                t("Le nombre de conversations archivées non lues sur l'onglet Archives."),
                                self.reglages.pastille_archives,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.pastille_archives = !this.reglages.pastille_archives;
                                    this.reglages.garder();
                                    cx.notify();
                                }),
                            )),
                    )
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-garder-archives",
                        t("Garder les conversations archivées hors de la boîte de réception"),
                        t("Un nouveau message ne les ramène plus dans la boîte de réception."),
                        self.reglages.garder_archives,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.garder_archives = !this.reglages.garder_archives;
                            // A mark: kept, and shared by the Jasette server if there is one.
                            this.marques_changees();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(groupe().child(self.choix_cacher_apres(cx)))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-presence",
                        t("Afficher qui est en ligne et qui écrit"),
                        t("Point vert sur les contacts actifs et « … » quand on vous écrit."),
                        self.reglages.presence_en_ligne,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.presence_en_ligne = !this.reglages.presence_en_ligne;
                            // A mark: kept, and shared by the Jasette server if there is one.
                            this.marques_changees();
                            this.presence_reglee();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-apercus-liens",
                        t("Aperçus des liens"),
                        t("Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés."),
                        self.reglages.apercus_liens,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.apercus_liens = !this.reglages.apercus_liens;
                            this.reglages.garder();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(
                        groupe()
                            .child(ligne_interrupteur(
                                "a-photos-contacts",
                                t("Utiliser les photos de mes contacts"),
                                t("La photo d'un contact du téléphone remplace celle de Google Messages, par le numéro."),
                                self.reglages.photos_contacts,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.photos_contacts = !this.reglages.photos_contacts;
                                    this.reglages.garder();
                                    // Re-enabled: requested again right away.
                                    this.contacts_demandes = None;
                                    cx.notify();
                                }),
                            ))
                            .child(separateur())
                            .child(
                                div().when(!self.reglages.photos_contacts, |d| d.opacity(0.45)).child(ligne_interrupteur(
                                    "a-photos-meta",
                                    t("Aussi pour les autres services (par le nom)"),
                                    t("Seulement quand un seul contact porte exactement le nom de la conversation."),
                                    self.reglages.photos_contacts && self.reglages.photos_contacts_meta,
                                    cx.listener(|this, _, _, cx| {
                                        if this.reglages.photos_contacts {
                                            this.reglages.photos_contacts_meta = !this.reglages.photos_contacts_meta;
                                            this.reglages.garder();
                                            cx.notify();
                                        }
                                    }),
                                )),
                            ),
                    )
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(if verre_actif {
                                format!("Teinte du verre · {}", teinte().nom)
                            } else {
                                t("Teinte du verre").to_string()
                            }),
                    )
                    .child(
                        groupe().child(
                            div()
                                .flex()
                                .flex_col()
                                .gap(px(10.))
                                .p(px(14.))
                                .child(pastilles.when(!verre_actif, |d| d.opacity(0.35)))
                                .when(!verre_actif, |d| {
                                    d.child(
                                        div()
                                            .text_size(px(12.))
                                            .text_color(th().texte_pale)
                                            .child(t("Choisissez le thème Verre pour changer de teinte.")),
                                    )
                                }),
                        ),
                    )
                    // Flatpak, snap: the icon comes from the package (no switch).
                    .when(!paquet_confine(), |d| d.child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Icône de l'app")),
                    )
                    .child(groupe().child({
                        let blanche = self.reglages.icone == "blanche";
                        let tuile = |id: &'static str, nom: &'static str, choisie: bool, image: Arc<gpui::Image>, valeur: &'static str| {
                            div()
                                .id(id)
                                .flex()
                                .flex_col()
                                .items_center()
                                .gap(px(8.))
                                .p(px(10.))
                                .rounded(rayon(14.))
                                .cursor_pointer()
                                .border_2()
                                .border_color(if choisie { th().accent } else { hsla(0., 0., 0., 0.) })
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.reglages.icone = valeur.into();
                                    this.reglages.garder();
                                    if let Err(e) = installer_icone(valeur == "blanche") {
                                        this.erreur = Some(e);
                                    }
                                    cx.notify();
                                }))
                                .child(img(image).size(px(64.)))
                                .child(div().text_size(px(13.)).text_color(th().texte).child(t(nom)))
                        };
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(12.))
                            .p(px(14.))
                            .child(tuile("icone-sombre", "Sombre", !blanche, icone_variante(false, 128), "sombre"))
                            .child(tuile("icone-blanche", "Blanche", blanche, icone_variante(true, 128), "blanche"))
                    })))
                    .into_any_element()
            }
            Section::Langue => {
                let mut g = groupe();
                for (i, (code, nom)) in [("fr", "Français"), ("en", "English")].into_iter().enumerate() {
                    let actif = if code == "en" { anglais() } else { !anglais() };
                    if i > 0 {
                        g = g.child(separateur());
                    }
                    g = g.child(
                        div()
                            .id(code)
                            .flex()
                            .flex_row()
                            .items_center()
                            .px(px(16.))
                            .py(px(12.))
                            .cursor_pointer()
                            .when(i == 0, |d| d.rounded_t(rayon(15.)))
                            .when(i == 1, |d| d.rounded_b(rayon(15.)))
                            .hover(|s| s.bg(th().survol))
                            .on_click(cx.listener(move |this, _, _, cx| {
                                this.reglages.langue = code.to_string();
                                this.reglages.garder();
                                ANGLAIS.store(code == "en", std::sync::atomic::Ordering::Relaxed);
                                cx.refresh_windows();
                            }))
                            .child(div().flex_1().text_color(th().texte_fort).child(nom))
                            .when(actif, |d| d.child(icone("check", 16., th().accent))),
                    );
                }
                carte_section("Langue").child(g).into_any_element()
            }
            Section::APropos => carte_section("À propos")
                .child(self.apropos_maj(cx))
                .child(
                    groupe()
                        .child(ligne_info("Créé par", "Jonathan Guernon".into()))
                        .child(separateur())
                                                .child(ligne_info("Google Messages", "libgm (mautrix-gmessages)".into()))
                        .child(separateur())
                        .child(ligne_info("Messenger", "messagix (mautrix-meta)".into()))
                        .child(separateur())
                        .children(self.services_presents().into_iter().filter(|s| s.facultatif()).flat_map(|svc| {
                            let (nom, bibli) = match svc {
                                Service::Threads => ("Threads", t("Requêtes web de threads.com, dgw (mautrix-meta)")),
                                Service::WhatsApp => ("WhatsApp", "whatsmeow (mautrix-whatsapp)"),
                                Service::Signal => ("Signal", "signalmeow (mautrix-signal)"),
                                Service::Telegram => ("Telegram", "gotd/td"),
                                Service::Bluesky => ("Bluesky", "XRPC (AT Protocol)"),
                                Service::Discord => ("Discord", "mautrix-discord"),
                                Service::Reddit => ("Reddit", "mautrix-go (Matrix)"),
                                Service::TikTok => ("TikTok", t("messagerie du site de TikTok (expérimental)")),
                                Service::LinkedIn => ("LinkedIn", "linkedingo (mautrix-linkedin)"),
                                Service::Snapchat => ("Snapchat", "snapcap-native (MIT), Node.js"),
                                Service::Sms => (t("SMS du téléphone"), "Android"),
                                Service::IMessage => ("iMessage", "Messages (macOS)"),
                                Service::Slack => ("Slack", t("API web de Slack (comme app.slack.com)")),
                                Service::GroupMe => ("GroupMe", t("API publique GroupMe v3, Faye")),
                                Service::Irc => ("IRC", "ergochat/irc-go"),
                                Service::Matrix => ("Matrix", "mautrix-go (goolm)"),
                                Service::Mastodon => ("Mastodon", t("API REST de Mastodon")),
                                Service::Xmpp => ("XMPP", "mellium.im/xmpp"),
                                Service::Zulip => ("Zulip", t("API REST de Zulip")),
                                _ => ("X", "twittermeow (mautrix-twitter)"),
                            };
                            [ligne_info(nom, bibli.into()).into_any_element(), separateur().into_any_element()]
                        }))
                        .child(ligne_info("Interface", "GPUI · gpui-component".into()))
                        .child(separateur())
                        .child(ligne_info(t("Données"), dossier_donnees().display().to_string()))
                        .child(separateur())
                        .child(ligne_info(t("Médias"), dossier_medias().display().to_string())),
                )
                .into_any_element(),
        };

        div()
            .flex()
            .flex_row()
            .flex_1()
            .min_w(px(0.))
            .h_full()
            .gap(px(th().ecart))
            .when(th().sombre, |d| d.bg(th().liste))
            .child(gauche)
            .child(
                panneau(th().fil, th().rayon_fil)
                    .flex_1()
                    .min_w(px(0.))
                    .h_full()
                    .when(th().marge_fil > 0., |d| d.h_auto().m(px(th().marge_fil)))
                    .overflow_hidden()
                    // Long sections (Appearance…) scroll.
                    .child(div().id("reglages-defil").size_full().overflow_y_scroll().child(contenu)),
            )
    }
}
