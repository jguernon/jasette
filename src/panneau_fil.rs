//! Conversation header, search bar and context menu.

use super::*;

impl Jasette {
    pub(super) fn panneau_fil(&mut self, cx: &mut Context<Self>) -> AnyElement {
        if retro::retro() {
            return self.panneau_fil_retro(cx);
        }
        let choisie = self.choisie.as_ref().and_then(|id| self.conv(id)).cloned();
        // (i): the exact time of each message, or not.
        let details = self.details_heures;
        let bouton_info = div()
            .id("details-heures")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(details, |d| d.bg(alpha(th().accent, 0.15)))
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.details_heures = !this.details_heures;
                cx.notify();
            }))
            .child(icone("info", 17., if details { th().accent } else { th().texte_pale }));
        let service = self.choisie.as_deref().map(service_de).unwrap_or(Service::GoogleMessages);
        // Call and video: through the service's « normal » app.
        // (Not for a large space: server room, channel…)
        let appel = self.choisie.as_deref().and_then(|id| self.conv(id)).filter(|c| !c.large).and_then(adresse_appel);
        let bouton_appel = |cle: &'static str, ic: &'static str, adresse: String| {
            div()
                .id(cle)
                .size(px(28.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .on_click(move |_, _, _| ouvrir_adresse(&adresse))
                .child(icone(ic, 17., th().texte_pale))
        };
        // Video: Messenger and Instagram, through their conversation on the website
        // (camera button there). Google Messages only does video on the
        // phone: no camera for it.
        let video = if service == Service::GoogleMessages { None } else { appel.clone() };
        let appel_integre = appels::supported(service) && self.appel.is_none() && choisie.as_ref().is_some_and(|c| !c.group && !c.large);
        let boutons_appel = div()
            .flex()
            .flex_row()
            .gap(px(2.))
            .when(appel_integre, |mut d| {
                for (icon, video) in [("video", true), ("phone", false)] {
                    d = d.child(div().id(icon).size(px(28.)).rounded(rayon(999.)).flex().items_center().justify_center()
                        .cursor_pointer().hover(|s| s.bg(th().survol))
                        .on_click(cx.listener(move |this, _, _, cx| { this.appeler(video); cx.notify(); }))
                        .child(icone(icon, 17., th().texte_pale)));
                }
                d
            })
            .when_some(video, |d, adresse| d.child(bouton_appel("video", "video", adresse)))
            .when_some(appel, |d, adresse| d.child(bouton_appel("appel", "phone", adresse)));
        let menu_ouvert = self.menu_conv;
        let bouton_options = div()
            .id("options-conv")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(menu_ouvert, |d| d.bg(th().survol))
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.menu_conv = !this.menu_conv;
                this.confirmer_suppression = false;
                cx.notify();
            }))
            .child(icone("ellipsis", 17., th().texte_pale));
        let conv_medias = self.choisie.clone();
        let bouton_medias = div()
            .id("medias-conv")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_galerie(conv_medias.clone());
                cx.notify();
            }))
            .child(icone("images", 17., th().texte_pale));
        // The header floats over the thread: a gradient veil fades out the messages passing under it.
        // Inset by one pixel and rounded like the panel: GPUI does not clip
        // children to rounded corners, the veil would keep square corners.
        // With a mood, the frost takes the color of the top of its background (and the
        // bottom one under the send bar).
        let mood = self.mood_fil();
        // A wallpaper's black/white backing can be opposite to the active theme.
        // Keep the title, navigation icons and composer on their matching surface.
        let tint = mood.filter(|m| m.id != "custom");
        let givre_haut = tint.map(|m| m.haut()).unwrap_or(th().givre_fil);
        let givre_bas = tint.map(|m| m.bas()).unwrap_or(th().givre_fil);
        let givre = |a: f32| alpha(givre_haut, a);
        let r = (th().rayon_fil - 1.).max(0.);
        let haut_voile = HAUT_ENTETE + 26.;
        // Frosted glass, in three layers under the header row:
        // 1. an opaque frosted background that hides the real thread, then fades over 26 px;
        // 2. the blurred copy of the thread (color blobs), synced with scrolling,
        //    kept away from the rounded corners (GPUI only clips to rectangles);
        // 3. a frosted wash that softens the blobs and melts them into the bottom.
        const BORD: f32 = 16.;
        let decalage = self.defile.offset().y + px(MARGE_FIL - 1. - 6.);
        // EGA has neither blur nor glass: a solid black header, a rule below.
        let ega = th().ega;
        let copie_floue = (!ega).then(|| self.fil_contenu(true, cx)).flatten().map(|contenu| {
            div()
                .absolute()
                .top(px(6.))
                .left(px(BORD))
                .right(px(BORD))
                .h(px(HAUT_ENTETE - 6.))
                .overflow_hidden()
                .child(div().absolute().top(decalage).left(px(-1. - BORD)).right(px(-1. - BORD)).child(contenu))
                // The edges of the cutout melt into the opaque frost beneath:
                // no sharp edge, neither at the top nor on the sides.
                .child(div().absolute().top_0().left_0().right_0().h(px(18.)).bg(linear_gradient(
                    180.,
                    linear_color_stop(givre(1.), 0.),
                    linear_color_stop(givre(0.), 1.),
                )))
                .child(div().absolute().top_0().bottom_0().left_0().w(px(48.)).bg(linear_gradient(
                    90.,
                    linear_color_stop(givre(1.), 0.),
                    linear_color_stop(givre(0.), 1.),
                )))
                .child(div().absolute().top_0().bottom_0().right_0().w(px(48.)).bg(linear_gradient(
                    90.,
                    linear_color_stop(givre(0.), 0.),
                    linear_color_stop(givre(1.), 1.),
                )))
        });
        let entete = div()
            .absolute()
            .top(px(1.))
            .left(px(1.))
            .right(px(1.))
            .rounded_t(rayon(r))
            .when(!ega, |d| {
                d.h(px(haut_voile)).bg(linear_gradient(
                    180.,
                    linear_color_stop(givre(1.), HAUT_ENTETE / haut_voile),
                    linear_color_stop(givre(0.), 1.),
                ))
            })
            .when(ega, |d| d.h(px(HAUT_ENTETE)).bg(givre(1.)).border_b_1().border_color(th().trait_fin))
            .children(copie_floue)
            .child(
                div()
                    .absolute()
                    .top_0()
                    .left_0()
                    .right_0()
                    .bottom_0()
                    .rounded_t(rayon(r))
                    .bg(linear_gradient(
                        180.,
                        linear_color_stop(givre(0.55), 0.),
                        linear_color_stop(givre(0.), 1.),
                    )),
            )
            // The bottom of the copy melts into the opaque frost, before the gradient.
            .child(
                div()
                    .absolute()
                    .top(px(HAUT_ENTETE - 22.))
                    .left_0()
                    .right_0()
                    .h(px(22.))
                    .bg(linear_gradient(180., linear_color_stop(givre(0.), 0.), linear_color_stop(givre(1.), 1.))),
            )
            .child(
                // `occlude`: the top bar floats over the thread; a click on it must
                // not also hit the message (link, image) scrolling underneath.
                div().h(px(HAUT_ENTETE)).occlude().flex().flex_row().items_center().gap(px(12.)).px(px(20.)).when_some(
                    choisie.clone(),
                    |d, conv| {
                        let nom = self.nom_affiche(&conv);
                        let detail = if conv.large {
                            // A large space: where it lives (server, community) rather
                            // than an unknown number of participants.
                            groupes::detail_espace(&conv, service)
                        } else if conv.group {
                            format!("{} participants · {}", conv.members.len() + 1, self.nom_numero(&conv.id, service.nom()))
                        } else {
                            let qui = conv.members.first().filter(|m| **m != nom).cloned();
                            let ecrit = self.ecrit(&conv.id).map(|_| t("Écrit…").to_string());
                            let nom_svc = self.nom_numero(&conv.id, self.nom_service_id(&conv.id));
                            match (ecrit.or_else(|| self.activite(&conv)), qui) {
                                // « Actif il y a 12 min » (active 12 min ago) first (src/presence.rs).
                                (Some(a), _) => format!("{a} · {nom_svc}"),
                                (None, Some(q)) => format!("{q} · {nom_svc}"),
                                (None, None) => nom_svc.into(),
                            }
                        };
                        // Several accounts on this service: whose conversation it is.
                        // Never append the shared bridge account to an assistant’s name.
                        let detail = if conv.id.starts_with("y:") || conv.account.is_empty() || self.plusieurs_comptes(service) { detail } else { format!("{detail} · {}", conv.account) };
                        let en_ligne = self.en_ligne(&conv);
                        // Touching the name or avatar opens the person's profile
                        // (src/personne.rs), or the group's card (src/fiche_groupe.rs).
                        let a_fiche = !conv.large;
                        let est_groupe = conv.group;
                        let id_fiche = conv.id.clone();
                        d.child(
                            div()
                                .id("entete-personne")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(12.))
                                .flex_1()
                                .min_w(px(0.))
                                .when(a_fiche, |d| {
                                    d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                        if est_groupe {
                                            this.ouvrir_fiche_groupe(&id_fiche);
                                        } else {
                                            this.ouvrir_fiche(&id_fiche);
                                        }
                                        cx.notify();
                                    }))
                                })
                                .child(
                                    div()
                                        .relative()
                                        .child(self.avatar_affiche(&conv, 38.))
                                        .when(en_ligne, |d| d.child(presence::point_presence(38., givre_haut)))
                                        .child(div().absolute().right(px(-3.)).bottom(px(-2.)).child(self.badge_avatar(&conv.id, 16.))),
                                )
                                .child(
                                    div()
                                        .flex()
                                        .flex_col()
                                        .flex_1()
                                        .min_w(px(0.))
                                        .child(
                                            div()
                                                .flex()
                                                .flex_row()
                                                .items_center()
                                                .gap(px(6.))
                                                .min_w(px(0.))
                                                .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte_emoji(nom, th().texte_fort, Some(FontWeight::SEMIBOLD))))
                                                // Muted (src/sourdine.rs): the crossed-out bell.
                                                .when(self.en_sourdine(&conv.id), |d| d.child(Self::icone_sourdine(14., th().texte_pale))),
                                        )
                                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail))
                                        .children(self.clean_header(&conv.id, cx)),
                                ),
                        )
                        .child(boutons_appel)
                        .child(bouton_medias)
                        .child(bouton_info)
                        .child(bouton_options)
                        // Only Google Messages can advertise RCS.
                        .when(matches!(service_de(&conv.id), Service::GoogleMessages | Service::Sms), |d| {
                            d.child(
                                div()
                                    .px(px(10.))
                                    .py(px(2.))
                                    .rounded(rayon(999.))
                                    .text_size(px(11.))
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .when(conv.rcs, |d| d.bg(alpha(th().accent, 0.12)).text_color(th().accent).child("RCS"))
                                    .when(!conv.rcs, |d| d.bg(alpha(th().succes, 0.12)).text_color(th().succes).child("SMS / MMS")),
                            )
                        })
                    },
                ),
            );

        // The send bar floats too, over a fade toward the bottom.
        let composeur = div()
            .absolute()
            .bottom(px(1.))
            .left(px(1.))
            .right(px(1.))
            .rounded_b(rayon(r))
            .px(px(16.))
            .pb(px(14.))
            .when(!ega, |d| {
                d.pt(px(26.)).bg(linear_gradient(
                    0.,
                    linear_color_stop(alpha(givre_bas, mesure(0.9, 1.)), 0.35),
                    linear_color_stop(alpha(givre_bas, 0.), 1.),
                ))
            })
            .when(ega, |d| d.pt(px(14.)).bg(th().givre_fil).border_t_1().border_color(th().trait_fin));
        // The continuity's box open (src/contexte.rs): the send bar's content fades
        // out, then back in; its background stays (the panel's bottom keeps its color).
        let cachee = self.saisie_cachee();
        let composeur = composeur.child(gpui::AnimationExt::with_animation(
            div().child(self.composeur(choisie.as_ref(), cx)),
            if cachee { "saisie-cachee" } else { "saisie-visible" },
            gpui::Animation::new(Duration::from_millis(260)),
            move |d, t| d.opacity(if cachee { 1. - t } else { t }),
        ));

        let fil = self.fil(cx);
        // Files dragged from the file manager: dropped on the conversation, sent.
        let depot = choisie.is_some();
        panneau(th().fil, th().rayon_fil)
            .relative()
            .when(depot, |d| {
                d.group("depot-fil").on_drop(cx.listener(|this, chemins: &gpui::ExternalPaths, _, cx| this.deposer_fichiers(chemins, cx)))
            })
            .flex_1()
            .h_full()
            // In dark mode, the thread is a black panel set with a small margin.
            .when(th().marge_fil > 0., |d| d.h_auto().m(px(th().marge_fil)))
            .overflow_hidden()
            // The mood background: its gradient, and its blurred blobs kept out
            // of the rounded corners (under the header and the send bar, opaque).
            .when_some(mood, |d, m| {
                d.bg(m.fond()).child(
                    div().absolute().top(px(th().rayon_fil)).bottom(px(th().rayon_fil)).left_0().right_0().child(m.taches(460.)).children(self.wallpaper(false,cx)),
                )
            })
            // The thread does not draw over the panel's rounded corners: it starts
            // and ends under the veils of the header and the send bar.
            .child(div().absolute().top(px(MARGE_FIL)).left_0().right_0().bottom(px(MARGE_FIL)).child(fil))
            .child(entete)
            .child(composeur)
            // In EGA, the thread is a double-line DOS dialog box (╔═╗):
            // a second inset frame on top of the content, not clickable.
            .when(ega, |d| {
                d.child(div().absolute().top(px(3.)).left(px(3.)).right(px(3.)).bottom(px(3.)).border_1().border_color(c(EGA_GRIS_CLAIR)))
            })
            .when(self.emojis_ouverts, |d| {
                d.child(div().absolute().right(px(70.)).bottom(px(HAUT_COMPOSEUR + 4.)).child(self.panneau_emojis(cx)))
            })
            .when(self.fil_cherche_ouvert && choisie.is_some(), |d| {
                d.child(div().absolute().right(px(16.)).left(px(16.)).top(px(HAUT_ENTETE - 2.)).flex().flex_row().justify_end().child(self.barre_recherche_fil(cx)))
            })
            // Toward a message opened from global search: the history is loading.
            .when(!self.fil_cherche_ouvert && self.cible.is_some() && self.fil_plus_loin, |d| {
                d.child(
                    div().absolute().left_0().right_0().top(px(HAUT_ENTETE + 4.)).flex().flex_row().justify_center().child(
                        verre(0.94, 999.)
                            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
                            .shadow(ombre_verre())
                            .px(px(14.))
                            .py(px(5.))
                            .text_size(px(13.))
                            .text_color(th().texte)
                            .child(t("Recherche plus loin…")),
                    ),
                )
            })
            // « Continuité de conversation » (src/contexte.rs, src/sujet.rs): under the
            // header; its box open, the thread veiled and the send bar faded out.
            .when_some(self.voile_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, v| d.child(v))
            .when_some(self.bouton_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, b| {
                d.child(div().absolute().right(px(16.)).top(px(HAUT_ENTETE + 8.)).child(b))
            })
            // Down to the send field: where a finished draft flies.
            .when_some(self.bande_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, b| {
                d.child(div().absolute().right(px(16.)).left(px(16.)).top(px(HAUT_ENTETE + 60.)).bottom(px(16.)).child(b))
            })
            .when(self.menu_conv && choisie.is_some(), |d| {
                d.child(div().absolute().right(px(16.)).top(px(HAUT_ENTETE - 4.)).child(self.menu_conversation(cx)))
            })
            .when(depot, |d| d.child(Self::voile_depot("depot-fil", th().rayon_fil)))
            .into_any_element()
    }

    /// The thread's search bar: field, counter, previous/next, close.
    pub(super) fn barre_recherche_fil(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let n = self.fil_trouves.len();
        let pos = self.fil_courant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c));
        // Counted from the most recent: 1 is the last message found.
        let compteur = if self.fil_plus_loin {
            t("Recherche plus loin…").to_string()
        } else if self.fil_requete.is_empty() {
            String::new()
        } else {
            format!("{} / {n}", pos.map_or(0, |i| n - i))
        };
        let plus_vieux_possible = pos.is_some_and(|i| i > 0)
            || (pos.is_none() && n > 0)
            || self.choisie.as_ref().is_some_and(|id| self.plus_anciens.get(id).copied().unwrap_or(false));
        let plus_recent_possible = pos.is_some_and(|i| i + 1 < n);
        let bouton = |id: &'static str, ic: &'static str, actif: bool| {
            div()
                .id(id)
                .flex_none()
                .size(px(28.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .when(actif, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
                .when(!actif, |d| d.opacity(0.35))
                .child(icone(ic, 16., th().texte))
        };
        verre(0.96, 999.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .w(px(440.))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(4.))
            .pl(px(14.))
            .pr(px(6.))
            .py(px(3.))
            .child(icone("search", 15., th().texte_pale))
            .child(div().flex_1().min_w(px(0.)).child(Input::new(&self.fil_cherche).appearance(false)))
            .child(div().flex_none().text_size(px(12.)).text_color(if n == 0 && !self.fil_requete.is_empty() && !self.fil_plus_loin { th().danger } else { th().texte_pale }).child(compteur))
            .child(
                bouton("fil-precedent", "chevron-up", plus_vieux_possible)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Précédent (Entrée)")).build(w, cx))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.fil_aller(-1);
                        cx.notify();
                    })),
            )
            .child(
                bouton("fil-suivant", "chevron-down", plus_recent_possible)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Suivant (Maj+Entrée)")).build(w, cx))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.fil_aller(1);
                        cx.notify();
                    })),
            )
            .child(
                bouton("fil-fermer", "x", true)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Fermer (Échap)")).build(w, cx))
                    .on_click(cx.listener(|this, _, window, cx| {
                        this.fermer_recherche_fil(window, cx);
                        cx.notify();
                    })),
            )
    }

    /// The « … » menu: media, archive, delete.
    pub(super) fn menu_conversation(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let Some(id) = self.choisie.clone() else { return div() };
        let svc = service_de(&id);
        // Archive: everywhere. Google and WhatsApp through their bridge; the others through
        // Jasette's archives. Only exception: a conversation that
        // Messenger or Instagram archived themselves (coming from their archive
        // folder) can only be unarchived in their app.
        // Delete: Google, Messenger and Instagram (« delete » command).
        let archivee_service = self.archives.iter().any(|c| c.id == id);
        let archivable = svc.archive_native() || !archivee_service;
        let archivee = if svc.archive_native() { archivee_service } else { self.reglages.archivee_jasette(&id) };
        let item = |cle: &'static str, ic: &'static str, texte: String, couleur: Hsla, actif: bool| {
            div()
                .id(cle)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(12.))
                .py(px(9.))
                .rounded(rayon(10.))
                .text_size(px(14.))
                .text_color(couleur)
                .when(actif, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
                .when(!actif, |d| d.opacity(0.45))
                .child(icone(ic, 16., couleur))
                .child(texte)
        };
        let id_m = id.clone();
        let id_a = id.clone();
        let id_f = id.clone();
        let favori = self.liens_sms.position(&self.reglages.head, &id).is_some();
        let etoile = self.liens_sms.position(&self.reglages.etoiles, &id).is_some();
        let id_t = id.clone();
        let epinglee = self.reglages.epingles.contains(&id);
        let id_e = id.clone();
        // « Mettre en sourdine… » / « Réactiver les notifications » (mute / unmute; src/sourdine.rs).
        let (ic_sourdine, texte_sourdine) = self.entree_sourdine(std::slice::from_ref(&id));
        let id_sd = id.clone();
        let nom_sd = self.conv(&id).map(|c| self.nom_affiche(c)).unwrap_or_default();
        let mut menu = verre(0.96, 16.)
            .shadow(ombre_verre())
            .w(px(240.))
            .p(px(6.))
            .flex()
            .flex_col()
            .child(
                item(
                    "menu-head",
                    "layout-grid",
                    if favori { t("Retirer du Head") } else { t("Ajouter au Head") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let f = &mut this.reglages.head;
                    if favori {
                        this.liens_sms.retirer(f, &id_f);
                    } else {
                        f.push(id_f.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(
                item(
                    "menu-etoile",
                    "star",
                    if etoile { t("Retirer des favoris") } else { t("Ajouter aux favoris") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let f = &mut this.reglages.etoiles;
                    if etoile {
                        this.liens_sms.retirer(f, &id_t);
                    } else {
                        f.push(id_t.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(
                item(
                    "menu-epingle",
                    if epinglee { "pin-off" } else { "pin" },
                    if epinglee { t("Désépingler") } else { t("Épingler en haut") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let e = &mut this.reglages.epingles;
                    if epinglee {
                        e.retain(|x| x != &id_e);
                    } else {
                        e.push(id_e.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(item("menu-sourdine", ic_sourdine, texte_sourdine.into(), th().texte_fort, true).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.basculer_sourdine(vec![id_sd.clone()], nom_sd.clone());
                    cx.notify();
                },
            )))
            // « Classer… » / « Reclasser… » (the modal of src/boite_groupes.rs),
            // as with the list's right click; not for what can't be filed.
            .children(self.conv(&id).filter(|c| !self.hors_classement(c)).map(|c| {
                let texte = if self.groupe_detecte(c).is_some() { t("Reclasser…") } else { t("Classer…") };
                let id_cl = id.clone();
                item("menu-classer", "folder-input", texte.into(), th().texte_fort, true).on_click(cx.listener(
                    move |this, _, _, cx| {
                        this.menu_conv = false;
                        this.modale_classer = Some(id_cl.clone());
                        cx.notify();
                    },
                ))
            }))
            // « Marquer comme spam » / « Ce n'est pas du spam » (src/spam.rs), just under « Classer… ».
            .child({
                let (ic, texte) = self.entree_spam(&id);
                let id_sp = id.clone();
                item("menu-spam", ic, texte.into(), th().texte_fort, true).on_click(cx.listener(move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.basculer_spam(id_sp.clone());
                    cx.notify();
                }))
            })
            .children(self.item_menu_prive(&id, cx))
            .children(self.item_menu_mood(&id, cx))
            .child({
                let conv = id.clone();
                item("menu-auto-clean", "clock", "Auto-clean".into(), th().texte_fort, true).on_click(cx.listener(move |this, _, _, cx| {
                    this.open_clean(&conv);
                    cx.notify();
                }))
            })
            .children(self.item_menu_quitter(&id, cx))
            .child(item("menu-rechercher", "search", t("Rechercher").into(), th().texte_fort, true).on_click(cx.listener(
                |this, _, window, cx| {
                    this.ouvrir_recherche_fil(window, cx);
                    cx.notify();
                },
            )))
            .child(item("menu-medias", "images", t("Médias").into(), th().texte_fort, true).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.ouvrir_galerie(Some(id_m.clone()));
                    cx.notify();
                },
            )))
            .child(
                item(
                    "menu-archiver",
                    "archive",
                    if archivee { t("Désarchiver") } else { t("Archiver") }.into(),
                    th().texte_fort,
                    archivable,
                )
                .when(archivable, |d| {
                    d.on_click(cx.listener(move |this, _, _, cx| {
                        this.menu_conv = false;
                        // Right away on screen; the phone (or the server) will confirm.
                        this.archiver(id_a.clone(), !archivee);
                        cx.notify();
                    }))
                }),
            );
        let note = (!archivable).then(|| t("Archivée par le service : désarchive-la dans son app."));
        if let Some(note) = note {
            menu = menu.child(div().px(px(12.)).py(px(6.)).text_size(px(12.)).text_color(th().texte_pale).child(note));
        }
        // A separate, explicit confirmation. The trash action remains reversible.
        if matches!(svc, Service::GoogleMessages | Service::Messenger | Service::Instagram)
            && self.convs.iter().chain(self.archives.iter()).any(|c| c.id == id)
        {
            let id_remote = id.clone();
            let confirm = self.confirmer_suppression;
            let label = if confirm {
                crate::ouverts::tr("Confirmer la suppression sur", "Confirm deletion from")
            } else {
                crate::ouverts::tr("Supprimer sur", "Delete from")
            };
            let title = format!("{} {}{}", label, svc.nom(), if confirm { "" } else { "…" });
            menu = menu.child(item("menu-delete-service", "trash", title, th().danger, true)
                .on_click(cx.listener(move |this, _, _, cx| {
                    if this.choisie.as_deref() != Some(&id_remote) { return; }
                    if confirm && this.confirmer_suppression {
                        this.confirmer_suppression = false;
                        this.menu_conv = false;
                        this.supprimer_conversation(&id_remote);
                    } else {
                        this.confirmer_suppression = true;
                    }
                    cx.notify();
                })));
        }
        let id_s = id.clone();
        menu.child(div().h(px(1.)).mx(px(8.)).my(px(4.)).bg(th().survol)).child(
            item("menu-supprimer", "trash", crate::ouverts::tr("Masquer dans Jasette", "Hide in Jasette").into(), th().danger, true).on_click(cx.listener(move |this, _, _, cx| {
                this.menu_conv = false;
                this.effacer_conv(&id_s);
                cx.notify();
            })),
        )
    }
}
