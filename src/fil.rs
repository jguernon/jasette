//! Thread scrolling, attachment rendering and the message list.

use super::*;

impl Jasette {
    /// Is the thread at the bottom (within 80 px)?
    pub(super) fn fil_pres_du_bas(&self) -> bool {
        -self.defile.offset().y >= self.defile.max_offset().y - px(80.)
    }

    /// Scrolls smoothly to the bottom of the thread (about 180 ms), giving
    /// the new bubble time to take its place.
    fn descendre_doucement(&self, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        cx.spawn(async move |_, cx| {
            // One frame: the bubble enters the layout.
            cx.background_executor().timer(Duration::from_millis(16)).await;
            cx.update(|cx| cx.refresh_windows());
            cx.background_executor().timer(Duration::from_millis(16)).await;
            for k in 1..=8 {
                let o = h.offset();
                let but = -h.max_offset().y;
                let y = o.y + (but - o.y) * (k as f32 / 8.);
                h.set_offset(point(o.x, y));
                cx.update(|cx| cx.refresh_windows());
                cx.background_executor().timer(Duration::from_millis(22)).await;
            }
            h.scroll_to_bottom();
            cx.update(|cx| cx.refresh_windows());
        })
        .detach();
    }

    fn descendre_bientot(&self, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        cx.spawn(async move |_, cx| {
            // Several times: large bubbles finish their layout one frame later.
            for attente in [16, 60, 180, 450] {
                cx.background_executor().timer(Duration::from_millis(attente)).await;
                h.scroll_to_bottom();
                cx.update(|cx| cx.refresh_windows());
            }
        })
        .detach();
    }

    // ---- Drawing: the thread ----

    /// A video in the thread: its first frame (once downloaded, see
    /// `vignette_video`) or a dark frame, with ▶; a click opens it in the system
    /// player (downloaded first if needed).
    fn piece_video(&self, p: &Piece, chemin: Option<PathBuf>, id: SharedString, cx: &mut Context<Self>) -> AnyElement {
        let vignette = chemin.as_deref().and_then(vignette_video);
        // The video's own shape (portrait from a phone…): the bridge's w/h,
        // otherwise its first frame's; 16:9 until then.
        let (w, h) = if p.w > 0 && p.h > 0 {
            p.cadre()
        } else if let Some((vw, vh)) = vignette.as_deref().and_then(dimensions_image) {
            Piece { w: vw as i64, h: vh as i64, ..p.clone() }.cadre()
        } else {
            (300., 169.)
        };
        let piece = p.clone();
        div()
            .id(id)
            .relative()
            .w(px(w))
            .h(px(h))
            .rounded(rayon(18.))
            .overflow_hidden()
            .bg(c(0x101012))
            .border_1()
            .border_color(th().surface_bord)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_piece(&piece);
                cx.notify();
            }))
            .children(vignette.map(|v| img(v).size_full().rounded(rayon(18.)).object_fit(ObjectFit::Cover)))
            .child(
                div().absolute().inset_0().flex().items_center().justify_center().child(
                    div()
                        .size(px(54.))
                        .rounded(rayon(999.))
                        .bg(hsla(0., 0., 0., 0.55))
                        .border_1()
                        .border_color(blanc(0.6))
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone("play", 24., blanc(1.))),
                ),
            )
            .when(p.size > 0, |d| {
                d.child(
                    div()
                        .absolute()
                        .right(px(8.))
                        .bottom(px(8.))
                        .px(px(6.))
                        .py(px(1.))
                        .rounded(rayon(8.))
                        .bg(hsla(0., 0., 0., 0.55))
                        .text_size(px(11.))
                        .text_color(blanc(0.95))
                        .child(taille(p.size)),
                )
            })
            .into_any_element()
    }

    /// An attachment: the image itself, or a chip to open.
    fn piece(&self, m: &Msg, p: &Piece, cx: &mut Context<Self>) -> AnyElement {
        if p.est_audio() {
            return self.lecteur_vocal(m, p, cx);
        }
        let chemin = self.medias.get(&p.media_id).cloned();
        let id = SharedString::from(format!("p-{}-{}", m.id, p.media_id));
        if p.est_image() {
            let (w, h) = p.cadre();
            // Live: the photo in a white frame with a bluish shadow; Sirène: a dark line.
            let r_image = if th().live { 6. } else { 18. };
            let cadre = div()
                .id(id)
                .w(px(w))
                .h(px(h))
                .rounded(rayon(r_image))
                .overflow_hidden()
                .bg(ton(blanc(0.55), th().surface))
                .border_1()
                .border_color(ton(blanc(0.9), th().surface_bord))
                .shadow(ombre_flottante())
                .when(th().live, |d| {
                    d.border_2().border_color(c(0xffffff)).bg(c(0xeaf3fd)).shadow(vec![BoxShadow {
                        color: ca(0x143c78, 0.3),
                        offset: point(px(0.), px(2.)),
                        blur_radius: px(8.),
                        spread_radius: px(0.),
                        inset: false,
                    }])
                })
                .when(th().sirene, |d| d.border_color(c(0x404040)))
                .flex()
                .items_center()
                .justify_center();
            return match chemin {
                Some(chemin) => {
                    let piece = p.clone();
                    cadre
                        .cursor_pointer()
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.ouvrir_piece(&piece);
                            cx.notify();
                        }))
                        .child(img(chemin).size_full().rounded(rayon(if th().live { 4. } else { 18. })).object_fit(ObjectFit::Cover))
                        .into_any_element()
                }
                None => {
                    let echec = self.echecs.contains(&p.media_id);
                    let piece = p.clone();
                    cadre
                        .text_size(px(12.))
                        .text_color(c(if echec { DANGER } else { TEXTE_PALE }))
                        .when(echec, |d| {
                            d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                this.telecharger(&piece);
                                cx.notify();
                            }))
                        })
                        .child(if echec { t("Image indisponible · réessayer") } else { t("Chargement de l'image…") })
                        .into_any_element()
                }
            };
        }
        if p.est_video() {
            return self.piece_video(p, chemin, id, cx);
        }
        let nom_icone = if p.mime.starts_with("video/") {
            "film"
        } else if p.mime.starts_with("audio/") {
            "audio-lines"
        } else {
            "paperclip"
        };
        let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
        let attente = self.demandes.contains(&p.media_id);
        let echec = !attente && self.echecs.contains(&p.media_id);
        let piece = p.clone();
        div()
            .id(id)
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .max_w(px(320.))
            .px(px(14.))
            .py(px(10.))
            .rounded(rayon(18.))
            .bg(th().surface)
            .border_1()
            .border_color(th().surface_bord)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .hover(|s| s.bg(ton(blanc(0.95), c(0x3a3a3c))))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_piece(&piece);
                cx.notify();
            }))
            .child(
                div()
                    .size(px(36.))
                    .flex_none()
                    .rounded(rayon(12.))
                    .bg(alpha(th().accent, 0.12))
                    .flex()
                    .items_center()
                    .justify_center()
                    .child(icone(nom_icone, 18., th().accent)),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .min_w(px(0.))
                    .child(div().truncate().text_size(px(13.)).text_color(th().texte_fort).child(nom))
                    .child(div().text_size(px(11.)).text_color(if echec { c(DANGER) } else { th().texte_pale }).child(
                        if attente {
                            t("Téléchargement…").to_string()
                        } else if echec {
                            t("Indisponible · réessayer").to_string()
                        } else {
                            taille(p.size)
                        },
                    )),
            )
            .into_any_element()
    }

    /// The scrolling thread, and below it the blurred copy that serves as frosted glass
    /// under the header (see `panneau_fil`).
    pub(super) fn fil(&mut self, cx: &mut Context<Self>) -> AnyElement {
        // A marked conversation whose service isn't connected, with no cached messages.
        if let Some(id) = self.choisie.clone()
            && self.est_fantome(&id)
            && self.messages.get(&id).is_none_or(|l| l.is_empty())
        {
            let svc = service_de(&id);
            let pret = self.service_en_route(svc);
            let texte = if pret {
                t("Chargement…").to_string()
            } else {
                format!("{} {}", svc.court(), t("n'est pas connecté."))
            };
            return div()
                .flex()
                .flex_col()
                .gap(px(12.))
                .size_full()
                .items_center()
                .justify_center()
                .text_color(th().texte_pale)
                .child(logo(svc, 40.))
                .child(texte)
                .when(!pret, |d| {
                    d.child(
                        div()
                            .id("fantome-comptes")
                            .px(px(14.))
                            .py(px(7.))
                            .rounded(rayon(999.))
                            .bg(alpha(th().accent, 0.15))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.bg(alpha(th().accent, 0.25)))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.section = Some(Section::Comptes);
                                cx.notify();
                            }))
                            .child(t("Comptes")),
                    )
                })
                .into_any_element();
        }
        self.telecharger_visibles();
        self.demander_apercus();
        self.contexte_au_besoin(cx);
        let Some(contenu) = self.fil_contenu(false, cx) else {
            return div()
                .flex()
                .size_full()
                .items_center()
                .justify_center()
                .text_color(th().texte_pale)
                .child(t("Choisissez une conversation"))
                .into_any_element();
        };
        // A message to show (search) takes precedence over scrolling to the bottom of the thread.
        if let Some(id) = self.a_defiler.take() {
            self.descendre = false;
            self.defiler_vers(id, cx);
        }
        if self.descendre {
            self.descendre = false;
            self.descendre_doux = false;
            self.descendre_bientot(cx);
        }
        if self.descendre_doux {
            self.descendre_doux = false;
            self.descendre_doucement(cx);
        }
        div()
            .id("fil")
            .size_full()
            .overflow_y_scroll()
            .track_scroll(&self.defile)
            // A click anywhere but on a bubble closes the reactions bar.
            .on_click(cx.listener(|this, _, _, cx| {
                if this.barre_reactions.take().is_some() | this.options.menu.take().is_some() {
                    cx.notify();
                }
            }))
            // The blurred copy follows the scroll: we redraw at every step.
            .on_scroll(cx.listener(|_, _, _, cx| cx.notify()))
            .child(contenu)
            .into_any_element()
    }

    /// The open conversation's messages. With `flou`, the same
    /// layout, but each bubble is only a very blurred shadow of its
    /// color, without text or click: GPUI has no backdrop blur,
    /// this copy placed under the header stands in for it.
    pub(super) fn fil_contenu(&self, flou: bool, cx: &mut Context<Self>) -> Option<Div> {
        let id = self.choisie.clone()?;
        let invisible = hsla(0., 0., 0., 0.);
        let tache = |couleur: Hsla, rayon: f32| {
            vec![BoxShadow {
                color: couleur,
                offset: point(px(0.), px(0.)),
                blur_radius: px(rayon),
                spread_radius: px(-2.),
                inset: false,
            }]
        };
        let groupe = self.conv(&id).is_some_and(|c| c.group || c.large);
        // Live and Sirène: no bubbles, one header per run, the text indented.
        let ligne_retro = retro::retro();
        let retrait = if th().live { 14. } else { 10. };
        let nom_conv = self.conv(&id).map(|c| self.nom_affiche(c)).unwrap_or_default();
        // The conversation's mood: my bubbles, the received ones (none in EGA).
        let mood = self.mood_fil();
        let tache_moi = mood.map(|m| m.tache_envoyee()).unwrap_or_else(tache_envoyee);
        let fond_recu = mood.map(|m| m.recue()).unwrap_or(th().surface);
        // The thread goes under the header and the send bar: the margin leaves room for them.
        let mut col = div()
            .flex()
            .flex_col()
            .gap(px(4.))
            .px(px(22.))
            .pt(px(HAUT_ENTETE + 14. - MARGE_FIL))
            .pb(px(HAUT_COMPOSEUR + 10. - MARGE_FIL + if id == "y:assistant:dots" { 36. } else { 0. }))
            // Live and Sirène: the history is a frame of its own, nothing floats over it.
            .when(ligne_retro, |d| d.px(px(14.)).pt(px(8.)).pb(px(12.)).gap(px(2.)))
            .when(flou, |d| d.text_color(invisible));
        if self.chargement.as_deref() == Some(id.as_str()) {
            col = col.child(
                div()
                    .self_center()
                    .text_size(px(13.))
                    .text_color(if flou { invisible } else { th().texte_pale })
                    .child(t("Chargement…")),
            );
        } else if self.plus_anciens.get(&id).copied().unwrap_or(false) {
            let bouton = div()
                .self_center()
                .mb(px(8.))
                .px(px(14.))
                .py(px(5.))
                .rounded(rayon(999.))
                .border_1()
                .text_size(px(13.))
                .child(t("Messages plus anciens"));
            col = col.child(if flou {
                bouton.border_color(invisible).text_color(invisible).shadow(tache(ton(blanc(0.8), th().surface), 10.)).into_any_element()
            } else {
                bouton
                    .id("plus-vieux")
                    .bg(ton(blanc(0.6), th().surface))
                    .border_color(ton(blanc(0.85), th().surface_bord))
                    .text_color(ton(th().accent, c(0x6b9bff)))
                    .cursor_pointer()
                    .hover(|s| s.bg(ton(blanc(0.85), c(0x3a3a3c))))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.plus_vieux();
                        cx.notify();
                    }))
                    .into_any_element()
            });
        }
        let liste = self.messages.get(&id).cloned().unwrap_or_default();
        // What each child of the column shows (a message or something else),
        // to record each message's place on screen (scrolling to a result).
        let mut ordre: Vec<Option<String>> = vec![None; if self.chargement.as_deref() == Some(id.as_str()) || self.plus_anciens.get(&id).copied().unwrap_or(false) { 1 } else { 0 }];
        // Thread search: the messages found, and the current one (or the one opened from global search).
        let trouves: HashSet<&str> = if flou { HashSet::new() } else { self.fil_trouves.iter().map(String::as_str).collect() };
        let courant = if flou { None } else { self.fil_courant.as_deref().or(self.surligne.as_deref()) };
        let dernier_dot = if cfg!(target_os = "linux") && id == "y:assistant:dots" {
            liste.iter().rposition(|m| !m.from_me)
        } else { None };
        let mut jour_prec = String::new();
        for (i, m) in liste.iter().enumerate() {
            let j = jour(m.time);
            if j != jour_prec {
                col = col.child(
                    div()
                        .self_center()
                        .my(px(10.))
                        .px(px(12.))
                        .py(px(3.))
                        .rounded(rayon(999.))
                        .text_size(px(12.))
                        .when(flou, |d| d.shadow(tache(ton(blanc(0.7), th().jour_fond), 10.)))
                        .when(!flou, |d| d.bg(th().jour_fond).text_color(th().jour_texte))
                        .child(j.clone()),
                );
                ordre.push(None);
                jour_prec = j;
            }
            // The last of a run on the same side carries the time (and the sharp corner).
            let dernier = liste.get(i + 1).is_none_or(|n| n.from_me != m.from_me || n.sender != m.sender);
            let premier = i == 0 || liste[i - 1].from_me != m.from_me || liste[i - 1].sender != m.sender;
            let mid = m.id.clone();
            let mut ligne = div()
                .id(SharedString::from(format!("m-{}", m.id)))
                .flex()
                .flex_col()
                .gap(px(4.))
                .when(m.from_me && !ligne_retro, |d| d.items_end())
                .when(!m.from_me || ligne_retro, |d| d.items_start())
                // Room for the hover buttons (🙂 ↩ ⋮, up to 100 px beside the bubble):
                // a wide bubble stops short of them, so they stay in the thread
                // instead of going under the conversation list or off the panel.
                .when(!flou && !ligne_retro && m.from_me, |d| d.pl(px(MARGE_ACTIONS)))
                .when(!flou && !ligne_retro && !m.from_me, |d| d.pr(px(MARGE_ACTIONS)))
                // Without bubbles: everything indented under the header (which sticks out of the indent).
                .when(ligne_retro, |d| d.pl(px(retrait)).gap(px(2.)));
            // Groups and spaces: the author's photo (or initial) to the left
            // of a run's first bubble; the following ones align.
            // A reply in a group: its « a répondu à » line replaces the author's name.
            let reponse = !flou && !ligne_retro && citation::separer(&m.text).is_some();
            if groupe && !ligne_retro && !m.from_me {
                ligne = ligne.relative().pl(px(PHOTO_AUTEUR + 6.));
                if premier && !flou {
                    let photo = (!m.sender_id.is_empty())
                        .then(|| self.auteurs.get(&format!("{}{}", service_de(&id).prefixe(), m.sender_id)))
                        .flatten();
                    let haut = if m.sender.is_empty() || reponse { 0. } else { 18. };
                    ligne = ligne.child(
                        div().absolute().left(px(0.)).top(px(haut)).child(avatar(&m.sender, "", false, photo, PHOTO_AUTEUR)),
                    );
                }
            }
            if !flou {
                // Hovering a message shows the 🙂 (react) button.
                let survole = mid.clone();
                ligne = ligne.on_hover(cx.listener(move |this, dessus: &bool, _, cx| {
                    if *dessus {
                        this.survol_bulle = Some(survole.clone());
                    } else if this.survol_bulle.as_deref() == Some(survole.as_str()) {
                        this.survol_bulle = None;
                    }
                    cx.notify();
                }));
            }
            if ligne_retro {
                if premier || self.details_heures {
                    ligne = ligne.child(div().ml(px(-retrait)).child(self.entete_retro(m, &nom_conv, flou)));
                }
            } else if groupe && !m.from_me && premier && !m.sender.is_empty() && !reponse {
                ligne = ligne.child(
                    div()
                        .ml(px(12.))
                        .text_size(px(12.))
                        .text_color(if flou { invisible } else { th().expediteur })
                        .when(th().sombre, |d| d.font_weight(FontWeight::SEMIBOLD))
                        .child(m.sender.clone()),
                );
            }
            // A text from a bridge (« 🚫 Message retiré »…), in the UI language.
            let traduit = m.traduit();
            let m = traduit.as_ref().unwrap_or(m);
            // A reply: its quote above the bubble (src/citation.rs); the rest is the text.
            let separe = if flou { None } else { citation::separer(&m.text) };
            let sans_citation = separe.as_ref().map(|(_, reste)| Msg { text: reste.to_string(), ..m.clone() });
            if let Some((cite, _)) = &separe {
                ligne = ligne.child(self.citation_vue(m, cite, &liste[..i], groupe, &nom_conv, fond_recu, ligne_retro, cx));
            }
            let m = sans_citation.as_ref().unwrap_or(m);
            // Without text, the last attachment carries the 🙂 button and the
            // reactions chip (beside the photo, not under it).
            let reactions_sur_piece = !flou && m.text.is_empty();
            let activite_dot = !flou && id == "y:assistant:dots" && !m.from_me && m.kind == "dots_activity";
            for (k, p) in m.attachments.iter().enumerate() {
                if activite_dot { break; }
                ligne = ligne.child(if flou {
                    self.piece_floue(p)
                } else if reactions_sur_piece && k + 1 == m.attachments.len() {
                    let piece = self.piece(m, p, cx);
                    self.bulle_reactive(m, piece, flou, cx)
                } else {
                    self.piece(m, p, cx)
                });
            }
            if m.attachments.is_empty() && !m.media.is_empty() {
                ligne = ligne.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.))
                        .px(px(12.))
                        .py(px(8.))
                        .rounded(rayon(16.))
                        .text_size(px(13.))
                        .when(flou, |d| d.shadow(tache(ton(blanc(0.85), th().surface), 16.)))
                        .when(!flou, |d| d.bg(ton(blanc(0.7), th().surface)).text_color(th().texte))
                        .child(icone("paperclip", 14., if flou { invisible } else { th().texte }))
                        .child(ponts_langue::affiche(&m.media, false).into_owned()),
                );
            }
            // The original message (the preview card looks for its link in
            // the full text); `m`: the text shown, without the address if the
            // card has a title and an image.
            let orig = m;
            let sans_lien = if flou { None } else { self.texte_sans_lien(m).map(|text| Msg { text, ..m.clone() }) };
            let m = sans_lien.as_ref().unwrap_or(m);
            let echec = statut(&m.status) == "Échec";
            // My messages: the checkmarks, right of the time.
            let coches = if m.from_me && !flou { coche(&m.status) } else { None };
            // A lone emoji (src/pop.rs): large, without a bubble.
            // The time and checkmarks are always under the bubble, never in it
            // (like Android): the bubble is sized on its text alone.
            let seul = notes::emoji_seul(&m.text);
            // Without bubbles: the time is in the header; my checkmarks follow the end of a run.
            if activite_dot {
                let image = m.attachments.first().and_then(|p| self.medias.get(&p.media_id));
                let vignette = match image {
                    Some(path) => img(path.clone()).w(px(66.)).h(px(46.)).rounded(rayon(9.)).object_fit(ObjectFit::Cover).into_any_element(),
                    None => icone("monitor", 26., th().texte_pale).into_any_element(),
                };
                ligne = ligne.child(div().id(SharedString::from(format!("activite-{}", m.id)))
                    .flex().gap(px(12.)).items_center().bg(fond_recu).rounded(rayon(19.)).p(px(12.)).max_w(px(370.))
                    .cursor_pointer().child(vignette)
                    .child(div().flex().flex_col().flex_1().min_w(px(0.)).gap(px(3.))
                        .child(div().text_color(th().texte_fort).font_weight(gpui::FontWeight::MEDIUM).child(m.text.clone()))
                        .child(div().text_color(th().texte_pale).text_size(px(13.)).child(format!("{} · {}",nom_conv,if anglais() {"Browser"} else {"Fureteur"}))))
                    .on_click(|_,_,_| nouveau::action_dot("browser","")));
            } else if !flou && id == "y:assistant:dots" && !m.from_me && m.kind == "dots_browser" {
                let site = m.text.clone();
                let tr = |fr: &'static str, en: &'static str| if anglais() { en } else { fr };
                let cible = site.clone();
                let titre = if site == "accounts.google.com" { tr("Se connecter à Google", "Sign in to Google") }
                    else { tr("Connexion au site", "Sign in to website") };
                let entete = |icone_nom: &str, titre: String, detail: String| {
                    div().flex().items_center().gap(px(12.))
                        .child(div().size(px(42.)).rounded(rayon(11.)).bg(th().champ).flex().items_center().justify_center()
                            .child(icone(icone_nom, 23., th().texte_fort)))
                        .child(div().flex_1().min_w(px(0.)).flex().flex_col().gap(px(3.))
                            .child(div().font_weight(gpui::FontWeight::MEDIUM).text_color(th().texte_fort).child(titre))
                            .child(div().text_size(px(13.)).text_color(th().texte_pale).child(detail)))
                };
                let navigateur = div().id(SharedString::from(format!("navigateur-{}", m.id)))
                    .rounded(rayon(20.)).bg(fond_recu).p(px(13.)).cursor_pointer()
                    .child(entete("monitor", format!("{} {}", tr("Fureteur de", "Browser ·"), nom_conv),
                        tr("Ouvrir le fureteur", "Open browser").to_string()))
                    .on_click(move |_, _, _| nouveau::action_dot("browser", &cible));
                let connexion = div().rounded(rayon(20.)).bg(fond_recu).p(px(13.)).flex().flex_col().gap(px(14.))
                    .child(entete("key-round", titre.to_string(), site.clone()))
                    .child(div().id(SharedString::from(format!("connexion-{}", m.id)))
                        .rounded(rayon(16.)).bg(th().champ).py(px(11.)).text_center().text_color(th().texte_fort)
                        .font_weight(gpui::FontWeight::MEDIUM).cursor_pointer()
                        .child(tr("Saisir les identifiants", "Enter login"))
                        .on_click(move |_, _, _| nouveau::action_dot("login", &site)));
                ligne = ligne.child(div().w(px(318.)).max_w_full().flex().flex_col().gap(px(5.)).child(navigateur).child(connexion));
            } else if ligne_retro && !flou && !m.text.is_empty() && !seul {
                let plage = (trouves.contains(m.id.as_str()) || courant == Some(m.id.as_str()))
                    .then(|| {
                        let q = if self.fil_requete.is_empty() { plier(&self.requete_globale) } else { self.fil_requete.clone() };
                        trouver_plie(&m.text, &q).map(|r| (r, alpha(couleur_trouve(), 0.55)))
                    })
                    .flatten();
                let est_courant = courant == Some(m.id.as_str());
                let texte = div()
                    .flex()
                    .flex_row()
                    .flex_wrap()
                    .items_end()
                    .gap_x(px(6.))
                    .max_w(px(620.))
                    .border_1()
                    .border_color(if est_courant { couleur_trouve() } else { hsla(0., 0., 0., 0.) })
                    .child(div().min_w(px(0.)).text_size(gpui::rems(self.reglages.taille_messages)).child(self.texte_bulle(m, plage)))
                    .when(echec && m.from_me, |d| {
                        d.child(div().text_size(px(11.)).text_color(th().danger).child(t("Échec")))
                    })
                    .when(m.edited, |d| d.child(div().text_size(px(11.)).text_color(th().texte_pale).child(ouverts::tr("(modifié)", "(edited)"))))
                    .when_some(coches.filter(|_| dernier || self.details_heures || echec), |d, k| {
                        d.child(div().pb(px(2.)).child(self.coches(m, k, th().texte_pale, cx)))
                    });
                ligne = ligne.child(self.bulle_reactive(m, texte.into_any_element(), flou, cx));
                if let Some(b) = self.bouton_code(orig, cx) {
                    ligne = ligne.child(b);
                }
                if let Some(carte) = self.carte_apercu(orig) {
                    ligne = ligne.child(carte);
                }
                col = col.child(ligne);
                ordre.push(Some(m.id.clone()));
                continue;
            }
            let trouve = trouves.contains(m.id.as_str());
            let est_courant = courant == Some(m.id.as_str());
            if seul {
                let vue = self.emoji_seul_vue(m, flou);
                ligne = ligne.child(if flou { vue } else { self.bulle_reactive(m, vue, flou, cx) });
            } else if !m.text.is_empty() {
                // The sender-side corner tightens on a run's last bubble.
                let r_bulle = mesure(20., 18.);
                let pointu = 5.;
                let bulle = div()
                    .max_w(px(520.))
                    .px(px(mesure(14., 12.)))
                    .py(px(mesure(8., 7.)))
                    .rounded(rayon(r_bulle))
                    .when(dernier && m.from_me, |d| d.rounded_br(rayon(pointu)))
                    .when(dernier && !m.from_me, |d| d.rounded_bl(rayon(pointu)))
                    .border_1();
                // The found passage, highlighted in the text.
                let plage = (trouve || est_courant)
                    .then(|| {
                        // The thread search text, otherwise the global search one.
                        let q = if self.fil_requete.is_empty() { plier(&self.requete_globale) } else { self.fil_requete.clone() };
                        trouver_plie(&m.text, &q).map(|r| (r, alpha(couleur_trouve(), if th().ega { 1. } else { 0.55 })))
                    })
                    .flatten();
                let bulle = match (flou, m.from_me) {
                    (true, true) => bulle.border_color(invisible).shadow(tache(tache_moi, 24.)),
                    (true, false) => bulle.border_color(invisible).shadow(tache(if mood.is_some() { fond_recu } else { ton(blanc(0.9), th().surface) }, 24.)),
                    (false, true) => bulle
                        .border_color(invisible)
                        .bg(mood.map(|m| m.envoye()).unwrap_or_else(degrade_accent))
                        .text_color(mood.map(|m| m.texte_envoye()).unwrap_or(blanc(1.)))
                        .shadow(ombre_flottante()),
                    (false, false) => bulle.bg(fond_recu).border_color(th().surface_bord).text_color(mood.map(|m|m.texte_recu()).unwrap_or(th().texte_fort)),
                }
                // Found by search: an outline; the current one: thicker, with a halo.
                .when(trouve && !est_courant, |d| d.border_color(alpha(couleur_trouve(), 0.8)))
                .when(est_courant, |d| {
                    d.border_2().border_color(couleur_trouve()).when(!th().ega, |d| {
                        d.shadow(vec![BoxShadow {
                            color: alpha(couleur_trouve(), 0.55),
                            offset: point(px(0.), px(0.)),
                            blur_radius: px(12.),
                            spread_radius: px(1.),
                            inset: false,
                        }])
                    })
                })
                .child(div().min_w(px(0.)).text_size(gpui::rems(self.reglages.taille_messages)).child(if flou {
                    m.text.clone().into_any_element()
                } else {
                    self.texte_bulle(m, plage)
                }))
                .when(m.edited && !flou, |d| {
                    d.child(div().text_size(px(11.)).opacity(0.7).child(ouverts::tr("(modifié)", "(edited)")))
                });
                ligne = ligne.child(self.bulle_reactive(m, bulle.into_any_element(), flou, cx));
                // A received verification code: « 📋 482913 », under the bubble.
                if !flou && let Some(b) = self.bouton_code(orig, cx) {
                    ligne = ligne.child(b);
                }
                // The link preview, under the bubble, as soon as it's there.
                if !flou && let Some(carte) = self.carte_apercu(orig) {
                    ligne = ligne.child(carte);
                }
            } else if !flou && !orig.text.is_empty() && let Some(carte) = self.carte_apercu(orig) {
                // Only the address was left: the card alone, with the reactions.
                ligne = ligne.child(self.bulle_reactive(orig, carte, flou, cx));
            } else if !flou
                && (!m.reactions.is_empty()
                    || self.barre_reactions.as_deref() == Some(m.id.as_str())
                    || self.options.menu.as_deref() == Some(m.id.as_str()))
            {
                // A message with no text or attachment (voice note, file): the chip under it.
                if !m.attachments.is_empty() {
                    // Already carried by the last attachment, higher up.
                } else {
                ligne = ligne.child(self.bulle_reactive(m, div().h(px(2.)).w(px(60.)).into_any_element(), flou, cx));
                }
            }
            if dernier_dot == Some(i) && m.kind != "dots_browser" {
                let titre = if anglais() { format!("Open {nom_conv}’s browser") }
                    else { format!("Ouvrir le fureteur de {nom_conv}") };
                ligne = ligne.child(div().id("ouvrir-fureteur-dot").flex().items_center()
                    .gap(px(7.)).py(px(8.)).px(px(10.)).rounded(rayon(12.))
                    .text_size(px(14.)).text_color(if flou { invisible } else { th().accent })
                    .child(icone("monitor", 17., if flou { invisible } else { th().accent }))
                    .child(titre)
                    .when(!flou, |d| d.cursor_pointer().hover(|h| h.bg(th().champ))
                        .on_click(|_, _, _| nouveau::action_dot("browser", ""))));
            }
            if !flou && id == "y:assistant:dots" && !m.from_me
                && (m.kind == "dots_request" || m.text.ends_with("[À consulter dans ChatGPT]"))
            {
                ligne = ligne.child(div().id(SharedString::from(format!("dot-{}", m.id)))
                    .px(px(12.)).py(px(8.)).rounded(rayon(12.)).bg(th().accent)
                    .text_color(c(0xffffff)).cursor_pointer().child(t("Ouvrir dans ChatGPT"))
                    .on_click(|_, _, _| nouveau::ouvrir_dot()));
            }
            if ligne_retro && !flou {
                // A lone attachment: its checkmarks below, nothing else (the time is in the header).
                if m.from_me && (dernier || echec) {
                    ligne = ligne.when_some(coches, |d, k| d.child(self.coches(m, k, th().texte_pale, cx)));
                }
            } else if self.details_heures || dernier || echec || (m.from_me && m.text.is_empty()) {
                let mut pied =
                    if self.details_heures { format!("{} · {}", jour(m.time), heure(m.time, false)) } else { heure(m.time, false) };
                // Checkmarks replace the written status; only failure stays spelled out.
                if m.from_me && echec {
                    pied = format!("{pied} · {}", t("Échec"));
                }
                // The kind (SMS, RCS, MMS); « e2ee » (encrypted Messenger) is internal.
                if !id.starts_with("y:") && !m.kind.is_empty() && !m.kind.eq_ignore_ascii_case("e2ee") {
                    pied = format!("{pied} · {}", m.kind.to_uppercase());
                }
                let couleur = if flou {
                    invisible
                } else if echec {
                    th().danger
                } else {
                    th().texte_pale
                };
                ligne = ligne.child(
                    div()
                        .mx(px(6.))
                        .mb(px(6.))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(3.))
                        .text_size(px(11.))
                        .text_color(couleur)
                        .child(pied)
                        // The checkmarks follow the time, under the bubble (like Android).
                        .when_some(coches, |d, k| d.child(self.coches(m, k, couleur, cx))),
                );
            }
            col = col.child(ligne);
            ordre.push(Some(m.id.clone()));
        }
        // Someone is typing: the three-dot bubble, at the bottom (src/ecrit.rs).
        if !flou
            && let Some(b) = self.conv(&id).and_then(|c| self.bulle_ecrit(c, fond_recu))
        {
            col = col.child(b);
            ordre.push(None);
        }
        if !flou {
            let positions = self.positions.clone();
            col = col.on_children_prepainted(move |boites, _, _| {
                let mut p = positions.borrow_mut();
                p.clear();
                for (b, id) in boites.iter().zip(ordre.iter()) {
                    if let Some(id) = id {
                        p.insert(id.clone(), *b);
                    }
                }
            });
        }
        Some(col)
    }
}
