//! Message composer and emoji picker.

use super::*;

impl Jasette {
    pub(super) fn bouton_rond(id: &'static str, nom: &'static str, plein: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .size(px(42.))
            .flex_none()
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(plein, |d| d.bg(degrade_accent()).shadow(ombre_flottante()))
            .when(!plein, |d| {
                d.bg(th().surface).border_1().border_color(th().surface_bord).shadow(ombre_flottante())
            })
            .hover(|s| s.opacity(0.88))
            .child(icone(nom, 20., if plein { blanc(1.) } else { ton(th().texte_fort, c(0xd1d1d6)) }))
    }

    pub(super) fn composeur(&self, conv: Option<&Conv>, cx: &mut Context<Self>) -> AnyElement {
        let Some(c) = conv.filter(|c| c.request) else {
            return self.composeur_simple(conv, cx);
        };
        // A message request: accept it (the sender sees it) or
        // ignore it (hidden on Reddit, without telling them anything).
        let (id_a, id_i) = (c.id.clone(), c.id.clone());
        let bouton = |id: &'static str, texte: &'static str| {
            div()
                .id(id)
                .px(px(14.))
                .py(px(6.))
                .rounded(rayon(999.))
                .bg(th().surface)
                .border_1()
                .border_color(th().surface_bord)
                .cursor_pointer()
                .hover(|s| s.opacity(0.8))
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte_fort)
                .child(t(texte))
        };
        div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_center()
                    .gap(px(10.))
                    .child(div().text_size(px(13.)).text_color(th().texte_pale).child(t("Demande de message")))
                    .child(bouton("demande-accepter", "Accepter").on_click(cx.listener(move |this, _, _, cx| {
                        this.commande(json!({"cmd": "accept", "conv": id_a}));
                        cx.notify();
                    })))
                    .child(bouton("demande-ignorer", "Ignorer").on_click(cx.listener(move |this, _, _, cx| {
                        // Snapchat: a friend request goes to Jasette's archives
                        // (still there to accept); nothing is sent to Snap.
                        if service_de(&id_i) == Service::Snapchat {
                            this.archiver(id_i.clone(), true);
                        } else {
                            this.commande(json!({"cmd": "ignore", "conv": id_i}));
                        }
                        cx.notify();
                    }))),
            )
            .child(self.composeur_simple(conv, cx))
            .into_any_element()
    }

    fn composeur_simple(&self, conv: Option<&Conv>, cx: &mut Context<Self>) -> AnyElement {
        if let Some(c) = conv.filter(|c| c.read_only && c.id.starts_with("y:assistant:")) {
            let id = c.id.clone();
            let label = if self.gere_assistants() { t("Connecter") } else if id == "y:assistant:dots" && cfg!(target_os="linux") { t("Connecter mon Dot") } else { nouveau::action_externe(&id).unwrap_or(t("Application externe")) };
            return div().id("ouvrir-assistant").text_center().py(px(12.)).cursor_pointer().text_color(th().accent)
                .child(label).on_click(cx.listener(move |this, _, _, cx| { this.lien_assistant(&id, cx); cx.notify(); })).into_any_element();
        }
        if conv.is_some_and(|c| c.read_only) {
            return div()
                .text_center()
                .text_size(px(13.))
                .text_color(th().texte_pale)
                .child(t("Conversation en lecture seule"))
                .into_any_element();
        }
        let centre: AnyElement = match &self.vocal {
            Some(v) => {
                let s = v.debut.elapsed().as_secs();
                div()
                    .flex_1()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(div().size(px(10.)).rounded(rayon(10.)).bg(th().danger))
                    .child(
                        div()
                            .text_color(th().texte_fort)
                            .child(format!("Enregistrement {}:{:02} · ↑ pour envoyer", s / 60, s % 60)),
                    )
                    .child(div().flex_1())
                    .child(
                        div()
                            .id("vocal-annuler")
                            .cursor_pointer()
                            .text_size(px(13.))
                            .text_color(th().danger)
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.arreter_vocal(false);
                                cx.notify();
                            }))
                            .child(t("Annuler")),
                    )
                    .into_any_element()
            }
            None => {
                // Paste an image (screenshot, image copied from a browser) or
                // copied files: they go out as attachments; text
                // pastes into the input as before.
                let vue = cx.entity().downgrade();
                let saisie = Input::new(&self.saisie).appearance(false).on_paste(move |item, _, cx| {
                    vue.update(cx, |this, cx| this.coller_pieces(item, cx)).unwrap_or(false)
                });
                self.capter_collage(div().flex_1().min_w(px(0.)), cx).child(saisie).into_any_element()
            }
        };
        let bandeau = self.bandeau_edition(cx).or_else(|| self.bandeau_reponse(cx));
        let bandeau_snap = self.snap_bandeau(cx);
        // Snapchat and TikTok take photos only: no voice notes.
        let sms = self.choisie.as_deref().map(service_de) == Some(Service::Sms);
        let snap = matches!(self.choisie.as_deref().map(service_de), Some(Service::Snapchat | Service::TikTok));
        let rangee = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .child(Self::bouton_rond("joindre", "plus", false).on_click(cx.listener(|this, _, _, cx| this.joindre(cx))))
            .child(
                verre(0.88, 999.)
                    .shadow(ombre_flottante())
                    .when(th().sombre, |d| d.bg(th().surface))
                    .flex_1()
                    .min_w(px(0.))
                    .h(px(44.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .pl(px(12.))
                    .pr(px(10.))
                    .child(self.logo_de(self.choisie.as_deref().unwrap_or(""), 20.))
                    .child(centre)
                    .child(
                        div()
                            .id("emojis")
                            .cursor_pointer()
                            .rounded(rayon(8.))
                            .p(px(3.))
                            .hover(|s| s.bg(ton(blanc(0.8), c(0x3a3a3c))))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.emojis_ouverts = !this.emojis_ouverts;
                                // Opened from here: for writing, not for reacting.
                                this.reaction_cible = None;
                                cx.notify();
                            }))
                            .child(icone("face-slightly-smiling", 21., if self.emojis_ouverts { th().accent } else { th().icone })),
                    )
                    .when(!snap && !sms, |d| d.child(
                        div()
                            .id("micro")
                            .cursor_pointer()
                            .rounded(rayon(8.))
                            .p(px(3.))
                            .hover(|s| s.bg(ton(blanc(0.8), c(0x3a3a3c))))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.basculer_vocal();
                                cx.notify();
                            }))
                            .child(icone("audio-lines", 21., if self.vocal.is_some() { th().danger } else { th().icone })),
                    )),
            )
            .child({
                let vide = self.saisie.read(cx).value().trim().is_empty();
                let rapide = self.emoji_rapide_fil();
                // A short fade when the quick emoji and the send button swap.
                use gpui::{Animation, AnimationExt};
                let fondu = |d: AnyElement, cle: &'static str| {
                    div()
                        .flex_none()
                        .child(d)
                        .with_animation(cle, Animation::new(Duration::from_millis(160)), |d, t| d.opacity(t))
                        .into_any_element()
                };
                match rapide.filter(|_| vide && self.vocal.is_none()) {
                    // Empty field and a quick emoji chosen: its button takes the
                    // place of the send button (like Messenger's thumb).
                    Some(e) => fondu(self.bouton_emoji_rapide(e, cx), "fondu-emoji-rapide"),
                    // In dark mode, the send button only lights up if there is something to send.
                    None => {
                        let envoi = Self::bouton_rond("envoyer", "arrow-up", !th().sombre || self.vocal.is_some() || !vide)
                            .on_click(cx.listener(|this, _, window, cx| this.envoyer(window, cx)))
                            .into_any_element();
                        if rapide.is_some() { fondu(envoi, "fondu-envoyer") } else { envoi }
                    }
                }
            });
        if conv.is_some_and(|c| c.id == "y:assistant:dots") {
            return div().flex().flex_col().children(bandeau_snap).children(bandeau)
                .child(div().flex().items_center().justify_center().gap(px(18.))
                    .when(cfg!(target_os="linux"), |d| d.child(
                        div().id("ordinateur-dot").cursor_pointer().py(px(7.))
                            .text_size(px(13.)).text_color(th().accent)
                            .child(if anglais() { "Dot’s computer" } else { "Ordinateur du Dot" })
                            .on_click(|_, _, _| nouveau::action_dot("browser", ""))))
                    .child(div().id("web-dot").cursor_pointer().text_center().py(px(5.))
                    .text_size(px(13.)).text_color(th().accent).child(t("Ouvrir ChatGPT Dots"))
                    .on_click(|_, _, _| nouveau::ouvrir_dot())))
                .child(rangee).into_any_element();
        }
        match (bandeau, bandeau_snap) {
            (None, None) => rangee.into_any_element(),
            // Editing a message (src/ouverts.rs): its bar above the field;
            // Snapchat stopped (src/snapchat.rs): its banner.
            (b, s) => div().flex().flex_col().children(s).children(b).child(rangee).into_any_element(),
        }
    }

    pub(super) fn panneau_emojis(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let choix: Vec<&'static str> = if !self.emoji_filtre.is_empty() {
            catalogue().iter().filter(|(_, _, nom)| nom.contains(&self.emoji_filtre)).map(|(_, e, _)| *e).take(400).collect()
        } else if self.emoji_groupe == "Récents" {
            // The recents live in the settings: we find their &'static again in the catalog.
            self.reglages
                .emojis_recents
                .iter()
                .filter_map(|r| catalogue().iter().find(|(_, e, _)| e == r).map(|(_, e, _)| *e))
                .collect()
        } else {
            catalogue().iter().filter(|(g, _, _)| *g == self.emoji_groupe).map(|(_, e, _)| *e).collect()
        };
        let mut onglets = div().flex().flex_row().gap(px(2.)).px(px(6.)).pb(px(6.));
        for (i, (groupe, emoji)) in GROUPES_EMOJI.iter().enumerate() {
            let actif = self.emoji_filtre.is_empty() && self.emoji_groupe == *groupe;
            let groupe = *groupe;
            onglets = onglets.child(
                div()
                    .id(("onglet-emoji", i))
                    .size(px(34.))
                    .rounded(rayon(10.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .font_family(POLICE_EMOJI)
                    .text_size(px(19.))
                    .cursor_pointer()
                    .when(actif, |d| d.bg(ton(blanc(0.95), th().menu_champ)).shadow(ombre_flottante()))
                    .when(!actif, |d| d.opacity(0.75).hover(|s| s.bg(ton(blanc(0.7), th().menu_champ)).opacity(1.)))
                    .on_click(cx.listener(move |this, _, window, cx| {
                        this.emoji_groupe = groupe;
                        this.emoji_filtre.clear();
                        this.emoji_recherche.update(cx, |s, cx| s.set_value("", window, cx));
                        cx.notify();
                    }))
                    .child(*emoji),
            );
        }
        let mut grille = div().flex().flex_row().flex_wrap().gap(px(2.)).px(px(6.)).pb(px(8.));
        if choix.is_empty() {
            grille = grille.child(div().p(px(14.)).text_size(px(13.)).text_color(th().texte_pale).child(
                if self.emoji_groupe == "Récents" && self.emoji_filtre.is_empty() {
                    t("Les emojis que vous utilisez apparaîtront ici.")
                } else {
                    t("Aucun emoji")
                },
            ));
        }
        for (i, e) in choix.into_iter().enumerate() {
            grille = grille.child(
                div()
                    .id(("emoji", i))
                    .size(px(40.))
                    .rounded(rayon(10.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .font_family(POLICE_EMOJI)
                    .text_size(px(24.))
                    .cursor_pointer()
                    .hover(|s| s.bg(ton(blanc(0.95), th().menu_champ)))
                    .on_click(cx.listener(move |this, _, window, cx| {
                        // Opened by « Autre… » of the Mood sheet: update only the requested row.
                        if let Some(f) = this.mood_feuille.as_mut()
                            && let Some(usage) = f.autre
                        {
                            f.choisir_emoji(usage, Some(e.to_string()));
                            cx.notify();
                            return;
                        }
                        // Opened by the reactions' « + »: it's a reaction.
                        if let Some(msg) = this.reaction_cible.take() {
                            this.emojis_ouverts = false;
                            this.reagir(&msg, e);
                            let r = &mut this.reglages.emojis_recents;
                            r.retain(|x| x != e);
                            r.insert(0, e.to_string());
                            r.truncate(32);
                            this.reglages.garder();
                            cx.notify();
                            return;
                        }
                        this.saisie.update(cx, |s, cx| {
                            let v = format!("{}{e}", s.value());
                            s.set_value(v, window, cx);
                            s.focus(window, cx);
                        });
                        let r = &mut this.reglages.emojis_recents;
                        r.retain(|x| x != e);
                        r.insert(0, e.to_string());
                        r.truncate(32);
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(e),
            );
        }
        verre(0.94, 22.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin).rounded(rayon(14.)))
            .shadow(ombre_verre())
            .w(px(392.))
            .h(px(380.))
            .flex()
            .flex_col()
            .pt(px(10.))
            .child(
                div().px(px(10.)).pb(px(8.)).child(
                    verre(0.8, 999.)
                        .when(th().sombre, |d| d.bg(th().menu_champ))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.))
                        .pl(px(12.))

                        .pr(px(6.))
                        .py(px(1.))
                        .child(icone("search", 14., th().texte_pale))
                        .child(div().flex_1().child(Input::new(&self.emoji_recherche).appearance(false).cleanable(true))),
                ),
            )
            .child(onglets)
            .child(div().id("grille-emojis").flex_1().min_h(px(0.)).overflow_y_scroll().child(grille))
    }
}
