//! A message's options: the « ⋮ » button beside a bubble (after the 🙂 and the ↩),
//! or a right click on it, opens a small menu, like Messenger's:
//!
//! - « Répondre » (its own ↩ button, not in the menu): a bar above the composer; the next send carries
//!   `reply_to` (only where the bridge can make a real reply, `repondable`);
//! - « Transférer »: a conversation picker; the text (and the attachments
//!   already downloaded) goes there, without leaving the open conversation;
//! - « Copier »: the bubble's full text;
//! - « Modifier » / « Retirer » (my messages, src/ouverts.rs).

use super::*;
use crate::ouverts::tr;

impl Service {
    /// Can the bridge send a real reply to a message (`reply_to` on `send`)?
    /// The one list to update when a bridge learns it.
    pub(super) fn repondable(self) -> bool {
        // Google: quoted in RCS only (an SMS goes out without the quote, no error).
        matches!(
            self,
            Service::GoogleMessages
                | Service::Messenger
                | Service::Instagram
                | Service::Threads
                | Service::WhatsApp
                | Service::Signal
                | Service::X
                | Service::Telegram
                | Service::Discord
                | Service::Matrix
                | Service::Reddit
                | Service::TikTok
                | Service::LinkedIn
                | Service::Slack
                | Service::GroupMe
                | Service::Mastodon
                | Service::Xmpp
                | Service::Zulip
        )
    }
}

/// The message being replied to (the bar above the composer).
#[derive(Clone)]
pub(crate) struct Reponse {
    pub conv: String,
    pub id: String,
    /// Who wrote it (« vous-même » for mine).
    pub nom: String,
    /// Its text, without its own quote.
    pub texte: String,
}

/// What « Transférer » sends: the text and the local files of the attachments.
#[derive(Clone)]
pub(crate) struct Transfert {
    pub texte: String,
    pub fichiers: Vec<(PathBuf, String)>,
}

pub(crate) struct EtatOptions {
    /// The message whose menu is open.
    pub menu: Option<String>,
    /// The menu opens under the button (message in the top of the window).
    pub en_bas: bool,
    /// The menu just closed by a click outside (the ⋮ then doesn't reopen it).
    pub ferme: Option<(String, Instant)>,
    pub reponse: Option<Reponse>,
    pub transfert: Option<Transfert>,
    pub cherche: Entity<InputState>,
    pub requete: String,
    /// « Transféré à … », for a moment.
    pub confirme: Option<(String, u64)>,
    pub seq: u64,
}

impl EtatOptions {
    pub fn new(window: &mut Window, cx: &mut Context<Jasette>) -> Self {
        let cherche = cx.new(|cx| InputState::new(window, cx).placeholder(tr("Rechercher", "Search")));
        cx.subscribe_in(&cherche, window, |this: &mut Jasette, state, ev: &InputEvent, _, cx| {
            if let InputEvent::Change = ev {
                this.options.requete = plier(state.read(cx).value().trim());
                cx.notify();
            }
        })
        .detach();
        EtatOptions { menu: None, en_bas: false, ferme: None, reponse: None, transfert: None, cherche, requete: String::new(), confirme: None, seq: 0 }
    }
}

/// A row of the options menu (also « Modifier » / « Retirer », src/ouverts.rs).
pub(crate) fn ligne_menu(cle: String, ic: &'static str, texte: &'static str, couleur: Hsla) -> gpui::Stateful<Div> {
    div()
        .id(SharedString::from(cle))
        .h(px(34.))
        .px(px(10.))
        .rounded(rayon(8.))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(10.))
        .cursor_pointer()
        .hover(|s| s.bg(th().survol))
        .text_size(px(13.5))
        .text_color(couleur)
        .child(icone(ic, 16., couleur))
        .child(texte)
}

/// The menu's small pointer: a triangle of 1 px rows, toward the button.
fn pointe(couleur: Hsla, vers_le_haut: bool) -> Div {
    let mut d = div().flex().flex_col().items_center();
    let largeurs: Vec<f32> = (1..=7).map(|i| (i * 2) as f32).collect();
    let rangs: Vec<f32> = if vers_le_haut { largeurs } else { largeurs.into_iter().rev().collect() };
    for l in rangs {
        d = d.child(div().w(px(l)).h(px(1.)).bg(couleur));
    }
    d
}

impl Jasette {
    /// Opens (or closes) the options menu of a message.
    pub(crate) fn ouvrir_options(&mut self, id: &str, y: f32, window: &Window) {
        if self.options.ferme.take().is_some_and(|(f, t)| f == id && t.elapsed() < Duration::from_millis(300)) {
            return;
        }
        self.barre_reactions = None;
        self.options.en_bas = y < f32::from(window.viewport_size().height) * 0.45;
        self.options.menu = Some(id.to_string());
    }

    /// The text of a message, without its quote, for a reply or a forward.
    fn texte_sans_citation(&self, m: &Msg) -> String {
        let brut = self.texte_original(m);
        match citation::separer(&brut) {
            Some((_, reste)) => reste.trim().to_string(),
            None => brut,
        }
    }

    /// The ↩ (reply) button, between the 🙂 and the ⋮ (only where `repondable`).
    pub(crate) fn bouton_repondre(&self, m: &Msg, decalage: f32, cx: &mut Context<Self>) -> AnyElement {
        let id = m.id.clone();
        rond_survol(format!("repondre-{}", m.id), m, decalage)
            .on_click(cx.listener(move |this, _, window, cx| {
                cx.stop_propagation();
                this.commencer_reponse(&id, window, cx);
                cx.notify();
            }))
            .child(icone("reply", 16., th().texte_pale))
            .into_any_element()
    }

    /// The ⋮ button, the furthest out from the bubble.
    pub(crate) fn bouton_options(&self, m: &Msg, decalage: f32, cx: &mut Context<Self>) -> AnyElement {
        let id = m.id.clone();
        rond_survol(format!("options-{}", m.id), m, decalage)
            .on_click(cx.listener(move |this, e: &gpui::ClickEvent, window, cx| {
                cx.stop_propagation();
                this.ouvrir_options(&id, f32::from(e.position().y), window);
                cx.notify();
            }))
            .child(icone("ellipsis-vertical", 16., th().texte_pale))
            .into_any_element()
    }
}

/// A 28 px round button beside the bubble, on hover (`decalage`: from the bubble's edge).
fn rond_survol(cle: String, m: &Msg, decalage: f32) -> gpui::Stateful<Div> {
    div()
        .id(SharedString::from(cle))
        .absolute()
        .top(px(2.))
        .size(px(28.))
        .rounded(rayon(999.))
        .flex()
        .items_center()
        .justify_center()
        .cursor_pointer()
        .bg(ton(blanc(0.75), th().surface))
        .border_1()
        .border_color(th().trait_fin)
        .hover(|s| s.bg(th().survol))
        .when(m.from_me && !retro::retro(), |d| d.left(px(-decalage)))
        .when(!m.from_me || retro::retro(), |d| d.right(px(-decalage)))
}

impl Jasette {
    /// The options menu, anchored on the ⋮ button, painted on top of everything.
    pub(crate) fn menu_options(&self, m: &Msg, decalage: f32, cx: &mut Context<Self>) -> Option<AnyElement> {
        if self.options.menu.as_deref() != Some(m.id.as_str()) || self.superposition_ouverte() {
            return None;
        }
        let fond = ton(blanc(0.97), th().menu);
        let mut carte = div()
            .id(SharedString::from(format!("menu-options-{}", m.id)))
            .occlude()
            .w(px(200.))
            .p(px(6.))
            .flex()
            .flex_col()
            .rounded(rayon(12.))
            .bg(fond)
            .border_1()
            .border_color(th().trait_fin)
            .shadow(ombre_verre())
            .on_mouse_down_out(cx.listener(|this, _, _, cx| {
                if let Some(id) = this.options.menu.take() {
                    this.options.ferme = Some((id, Instant::now()));
                    cx.notify();
                }
            }));
        // « Transférer »: any service.
        if !m.text.is_empty() || !m.attachments.is_empty() {
            let id = m.id.clone();
            carte = carte.child(
                ligne_menu(format!("transferer-{}", m.id), "forward", tr("Transférer", "Forward"), th().texte).on_click(cx.listener(
                    move |this, _, window, cx| {
                        cx.stop_propagation();
                        this.ouvrir_transfert(&id, window, cx);
                        cx.notify();
                    },
                )),
            );
        }
        // « Copier »: the full text (address included); « Copié » for a moment.
        if !m.text.is_empty() {
            let texte = self.texte_original(m);
            let id_c = m.id.clone();
            let fait = self.texte_copie.as_deref() == Some(m.id.as_str());
            let couleur = if fait { th().succes } else { th().texte };
            carte = carte.child(
                ligne_menu(
                    format!("copier-texte-{}", m.id),
                    if fait { "check" } else { "copy" },
                    if fait { t("Copié") } else { tr("Copier", "Copy") },
                    couleur,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(texte.clone()));
                    this.texte_copie = Some(id_c.clone());
                    cx.notify();
                    // « Copié » for a moment, then the menu closes.
                    let id_c = id_c.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(700)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.texte_copie.as_deref() == Some(id_c.as_str()) {
                                this.texte_copie = None;
                                if this.options.menu.as_deref() == Some(id_c.as_str()) {
                                    this.options.menu = None;
                                }
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                })),
            );
        }
        // « Enregistrer l'image »: the downloaded images, into the Pictures folder.
        let images: Vec<(PathBuf, String)> = m
            .attachments
            .iter()
            .filter(|p| p.mime.starts_with("image/"))
            .filter_map(|p| self.medias.get(&p.media_id).filter(|f| f.is_file()).map(|f| (f.clone(), p.name.clone())))
            .collect();
        if !images.is_empty() {
            carte = carte.child(
                ligne_menu(format!("enregistrer-{}", m.id), "image-down", tr("Enregistrer l'image", "Save image"), th().texte).on_click(cx.listener(
                    move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.options.menu = None;
                        let n = enregistrer_images(&images);
                        let texte = if n > 0 {
                            tr("Image enregistrée dans Images/Jasette", "Image saved to Pictures/Jasette")
                        } else {
                            tr("L'image n'a pas pu être enregistrée", "The image couldn't be saved")
                        };
                        this.confirmer(texte.to_string(), cx);
                        cx.notify();
                    },
                )),
            );
        }
        // « Se rappeler »: the AI makes a point of this message (src/contexte.rs).
        if !m.text.trim().is_empty() && self.peut_retenir(&m.conv) {
            let conv = m.conv.clone();
            let texte = self.texte_original(m);
            carte = carte.child(
                ligne_menu(format!("retenir-{}", m.id), "jasette-etincelles", tr("Se rappeler", "Remember"), th().texte).on_click(cx.listener(
                    move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.options.menu = None;
                        this.retenir(&conv, &texte, cx);
                        this.confirmer(tr("Je vais m'en rappeler !", "I'll remember that!").to_string(), cx);
                        cx.notify();
                    },
                )),
            );
        }
        // « Modifier » and « Retirer » (my messages, src/ouverts.rs).
        let actions = self.actions_message(m, cx);
        if !actions.is_empty() {
            carte = carte.child(div().h(px(1.)).mx(px(6.)).my(px(4.)).bg(th().trait_fin)).children(actions);
        }
        let en_bas = self.options.en_bas;
        let menu = div()
            .absolute()
            .left(px(14. - 100.))
            .when(en_bas, |d| d.top(px(28. + 2.)))
            .when(!en_bas, |d| d.bottom(px(28. + 2.)))
            .flex()
            .flex_col()
            .items_center();
        let menu = if en_bas { menu.child(pointe(fond, true)).child(carte) } else { menu.child(carte).child(pointe(fond, false)) };
        // An anchor the size of the ⋮ button, where it is.
        Some(
            gpui::deferred(
                div()
                    .absolute()
                    .top(px(2.))
                    .size(px(28.))
                    .when(m.from_me && !retro::retro(), |d| d.left(px(-decalage)))
                    .when(!m.from_me || retro::retro(), |d| d.right(px(-decalage)))
                    .child(menu),
            )
            .with_priority(1)
            .into_any_element(),
        )
    }

    // ---- Reply ----

    fn commencer_reponse(&mut self, msg: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.options.menu = None;
        let Some(conv) = self.choisie.clone() else { return };
        let Some(m) = self.messages.get(&conv).and_then(|l| l.iter().find(|m| m.id == msg)).cloned() else { return };
        let mut texte = self.texte_sans_citation(&m);
        if texte.is_empty()
            && let Some(p) = m.attachments.first()
        {
            texte = if p.name.is_empty() { tr("Pièce jointe", "Attachment").to_string() } else { format!("📎 {}", p.name) };
        }
        let nom = if m.from_me {
            tr("vous-même", "yourself").to_string()
        } else if !m.sender.is_empty() {
            m.sender.clone()
        } else {
            self.conv(&conv).map(|c| self.nom_affiche(c)).unwrap_or_default()
        };
        // A reply replaces an edit in progress.
        if self.ouverts.edition.take().is_some() {
            self.saisie.update(cx, |s, cx| s.set_value("", window, cx));
        }
        self.options.reponse = Some(Reponse { conv, id: m.id.clone(), nom, texte });
        self.saisie.update(cx, |s, cx| s.focus(window, cx));
    }

    /// The `reply_to` for the next send to this conversation (and the bar is gone).
    pub(crate) fn prendre_reponse(&mut self, conv: &str) -> Option<String> {
        let r = self.options.reponse.take()?;
        (r.conv == conv && service_de(conv).repondable()).then_some(r.id)
    }

    /// The bar above the composer while replying.
    pub(crate) fn bandeau_reponse(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let r = self.options.reponse.as_ref()?;
        if self.choisie.as_deref() != Some(r.conv.as_str()) {
            return None;
        }
        let texte = r.texte.lines().next().unwrap_or_default().to_string();
        // Built like the composer's row (src/main.rs): the « + » round button's
        // room (42 px) and its 10 px gap, then the field's insets: 12 px, the
        // 20 px service logo (here the arrow, right above it), 8 px, and the
        // input's own 10 px padding before its text.
        Some(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .pb(px(6.))
                .child(div().w(px(42.)).flex_none())
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .flex_1()
                        .min_w(px(0.))
                        .gap(px(8.))
                        .pl(px(12.))
                        .pr(px(10.))
                        .child(div().w(px(20.)).flex_none().flex().justify_center().child(icone("reply", 16., th().accent)))
                        .child(
                            div()
                                .flex()
                                .flex_col()
                                .flex_1()
                                .min_w(px(0.))
                                .pl(px(10.))
                                .child(
                                    div()
                                        .truncate()
                                        .text_size(px(13.))
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .text_color(th().texte)
                                        .child(format!("{} {}", tr("Répondre à", "Replying to"), r.nom)),
                                )
                                .child(div().truncate().text_size(px(12.5)).text_color(th().texte_pale).child(texte)),
                        )
                .child(
                    div()
                        .id("reponse-annuler")
                        .size(px(24.))
                        .flex_none()
                        .rounded(rayon(999.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(icone("x", 14., th().texte_pale))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.options.reponse = None;
                            cx.notify();
                        })),
                )
                )
                .into_any_element(),
        )
    }

    // ---- Forward ----

    fn ouvrir_transfert(&mut self, msg: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.options.menu = None;
        let Some(conv) = self.choisie.clone() else { return };
        let Some(m) = self.messages.get(&conv).and_then(|l| l.iter().find(|m| m.id == msg)).cloned() else { return };
        let texte = self.texte_sans_citation(&m);
        // The attachments already downloaded (a local file); the others are left out.
        let fichiers: Vec<(PathBuf, String)> = m
            .attachments
            .iter()
            .filter_map(|p| self.medias.get(&p.media_id).filter(|f| f.is_file()).map(|f| (f.clone(), p.mime.clone())))
            .collect();
        if texte.is_empty() && fichiers.is_empty() {
            return;
        }
        self.options.transfert = Some(Transfert { texte, fichiers });
        self.options.requete.clear();
        self.options.cherche.update(cx, |s, cx| {
            s.set_value("", window, cx);
            s.focus(window, cx);
        });
    }

    /// Sends the forwarded message to `dest`, stays in the open conversation.
    fn transferer(&mut self, dest: &str, nom: String, cx: &mut Context<Self>) {
        let Some(tr_) = self.options.transfert.take() else { return };
        let svc = service_de(dest);
        let descendre = self.descendre;
        if !tr_.texte.is_empty() && svc.accepte("send") {
            let tmp = self.en_attente(dest, tr_.texte.clone(), String::new(), Vec::new());
            self.commande(json!({"cmd": "send", "conv": dest, "text": tr_.texte, "tmp_id": tmp}));
        }
        if svc.accepte("send_media") {
            for (chemin, mime) in tr_.fichiers {
                if matches!(svc, Service::Snapchat | Service::TikTok) && !snapchat::image_permise(&mime, &chemin) {
                    continue;
                }
                self.envoyer_fichier_vers(dest, chemin, Some(&mime), None);
            }
        }
        // The open conversation doesn't move.
        self.descendre = descendre;
        self.confirmer(format!("{} {nom}", tr("Transféré à", "Forwarded to")), cx);
    }

    /// A short confirmation over the bottom of the window, for a moment.
    fn confirmer(&mut self, texte: String, cx: &mut Context<Self>) {
        self.options.seq += 1;
        let seq = self.options.seq;
        self.options.confirme = Some((texte, seq));
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(Duration::from_millis(2500)).await;
            let _ = this.update(cx, |this, cx| {
                if this.options.confirme.as_ref().is_some_and(|(_, s)| *s == seq) {
                    this.options.confirme = None;
                    cx.notify();
                }
            });
        })
        .detach();
    }

    /// The « Transférer » modal: a search field and the recent conversations.
    pub(crate) fn modale_transfert_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        self.options.transfert.as_ref()?;
        let q = &self.options.requete;
        let mut convs: Vec<&Conv> = self
            .convs
            .iter()
            .filter(|c| {
                let s = service_de(&c.id);
                !c.read_only
                    && !c.request
                    && s != Service::Claude
                    && s.accepte("send")
                    && !self.privee(&c.id)
                    && (q.is_empty() || plier(&c.name).contains(q.as_str()) || plier(&self.nom_affiche(c)).contains(q.as_str()))
            })
            .collect();
        convs.sort_by(|a, b| b.time.cmp(&a.time));
        let mut liste = div().id("transfert-liste").flex().flex_col().gap(px(2.)).max_h(px(380.)).overflow_y_scroll();
        for c in convs.into_iter().take(40) {
            let s = service_de(&c.id);
            let nom = self.nom_affiche(c);
            let (id, nom_c) = (c.id.clone(), nom.clone());
            liste = liste.child(
                div()
                    .id(SharedString::from(format!("transfert-{}", c.id)))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .px(px(8.))
                    .h(px(50.))
                    .rounded(rayon(12.))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.transferer(&id, nom_c.clone(), cx);
                        cx.notify();
                    }))
                    .child(
                        div()
                            .relative()
                            .flex_none()
                            .child(avatar(&nom, &c.color, c.group, self.photo_conv(c), 36.))
                            .child(div().absolute().right(px(-3.)).bottom(px(-3.)).child(badge_service(s, 15.))),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .child(div().truncate().text_color(th().texte_fort).child(nom))
                            .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(s.nom())),
                    ),
            );
        }
        Some(
            div()
                .id("modale-transfert")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.options.transfert = None;
                    cx.notify();
                }))
                .child(
                    groupe()
                        .id("modale-transfert-carte")
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .w(px(400.))
                        .px(px(14.))
                        .py(px(14.))
                        .gap(px(10.))
                        .on_click(|_, _, cx| cx.stop_propagation())
                        .child(
                            div()
                                .px(px(10.))
                                .text_size(px(16.))
                                .font_weight(FontWeight::BOLD)
                                .text_color(th().texte_fort)
                                .child(tr("Transférer", "Forward")),
                        )
                        .child(
                            champ_rond()
                                .h(px(38.))
                                .px(px(12.))
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(8.))
                                .child(icone("search", 16., th().texte_pale))
                                .child(div().flex_1().min_w(px(0.)).child(Input::new(&self.options.cherche).appearance(false))),
                        )
                        .child(liste),
                )
                .into_any_element(),
        )
    }

    /// « Transféré à … », over the bottom of the window, for a moment.
    pub(crate) fn confirmation_transfert(&self) -> Option<AnyElement> {
        let (texte, _) = self.options.confirme.as_ref()?;
        Some(
            div()
                .absolute()
                .left_0()
                .right_0()
                .bottom(px(96.))
                .flex()
                .justify_center()
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .px(px(14.))
                        .py(px(8.))
                        .rounded(rayon(999.))
                        .bg(ton(blanc(0.97), th().menu))
                        .border_1()
                        .border_color(th().trait_fin)
                        .shadow(ombre_verre())
                        .text_size(px(13.5))
                        .text_color(th().texte_fort)
                        .child(icone("check", 15., th().succes))
                        .child(texte.clone()),
                )
                .into_any_element(),
        )
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn services_repondables() {
        assert!(Service::WhatsApp.repondable() && Service::Telegram.repondable() && Service::GoogleMessages.repondable());
        assert!(!Service::IMessage.repondable() && !Service::Snapchat.repondable() && !Service::Claude.repondable());
        assert!(!Service::Irc.repondable() && !Service::Bluesky.repondable());
    }
}

/// The Pictures folder (XDG on Linux), its « Jasette » subfolder.
fn dossier_images() -> Option<PathBuf> {
    #[cfg(target_os = "linux")]
    if let Ok(o) = std::process::Command::new("xdg-user-dir").arg("PICTURES").output() {
        let d = String::from_utf8_lossy(&o.stdout).trim().to_string();
        if !d.is_empty() && std::path::Path::new(&d).is_dir() {
            return Some(PathBuf::from(d).join("Jasette"));
        }
    }
    let maison = std::env::var_os("HOME").or_else(|| std::env::var_os("USERPROFILE"))?;
    Some(PathBuf::from(maison).join("Pictures").join("Jasette"))
}

/// Copies the images into Pictures/Jasette (never over an existing file); how many were saved.
fn enregistrer_images(images: &[(PathBuf, String)]) -> usize {
    let Some(dossier) = dossier_images() else { return 0 };
    if std::fs::create_dir_all(&dossier).is_err() {
        return 0;
    }
    images
        .iter()
        .filter(|(f, nom)| {
            let base = std::path::Path::new(nom).file_name().map(|n| n.to_string_lossy().to_string()).filter(|n| n.contains('.'));
            let base = base.unwrap_or_else(|| f.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_else(|| "image.jpg".into()));
            let mut cible = dossier.join(&base);
            let mut i = 1;
            while cible.exists() {
                let p = std::path::Path::new(&base);
                let tige = p.file_stem().map(|s| s.to_string_lossy().to_string()).unwrap_or_default();
                let ext = p.extension().map(|e| format!(".{}", e.to_string_lossy())).unwrap_or_default();
                cible = dossier.join(format!("{tige} ({i}){ext}"));
                i += 1;
            }
            std::fs::copy(f, &cible).is_ok()
        })
        .count()
}
