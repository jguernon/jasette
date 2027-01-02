//! Message bubbles, quotes, link previews and reactions.

use super::*;

// Preserve the inline source before the preview code can strip its URL.
fn sans_apercu_dot(m: &Msg) -> bool {
    matches!(m.kind.as_str(), "dots_photo" | "dots_activity")
        || (m.conv == "y:assistant:dots" && m.text.contains("](")
            && liens_dot(&m.text, &mut apercu::liens(&m.text)) != m.text)
}

fn liens_dot(texte: &str, liens: &mut [(Range<usize>, String)]) -> String {
    let mut sortie = String::new();
    let mut fin = 0;
    for (r, _) in liens {
        let avant = &texte[fin..r.start];
        if let Some((prefixe, titre)) = avant.strip_suffix("](").and_then(|s| s.rsplit_once('['))
            && !titre.is_empty() && !titre.contains(['\n', ']']) && texte[r.end..].starts_with(')') {
            sortie.push_str(prefixe);
            fin = r.end + 1;
            *r = sortie.len()..sortie.len() + titre.len();
            sortie.push_str(titre);
        } else {
            sortie.push_str(avant);
            let libelle = &texte[r.clone()];
            fin = r.end;
            *r = sortie.len()..sortie.len() + libelle.len();
            sortie.push_str(libelle);
        }
    }
    sortie.push_str(&texte[fin..]);
    sortie
}

#[test]
fn source_photo_dot() {
    let texte = "🐇 [Wikipédia](https://fr.wikipedia.org/wiki/Lapin).";
    let mut liens = apercu::liens(texte);
    let rendu = liens_dot(texte, &mut liens);
    assert_eq!(rendu, "🐇 Wikipédia.");
    assert_eq!(&rendu[liens[0].0.clone()], "Wikipédia");
}

#[test]
fn sources_dot_dans_la_phrase() {
    let url = "https://www.amazon.ca/PEPITO-VENEZOLANO-80GRS-X-2pk/dp/B0CZYZ4PSV";
    let texte = format!("« pepito »! Elle vient d’[Amazon.ca]({url}). Voir [aussi](https://example.org).");
    let mut liens = apercu::liens(&texte);
    let rendu = liens_dot(&texte, &mut liens);
    assert_eq!(rendu, "« pepito »! Elle vient d’Amazon.ca. Voir aussi.");
    assert_eq!(&rendu[liens[0].0.clone()], "Amazon.ca");
    assert_eq!(liens[0].1, url);
    assert_eq!(&rendu[liens[1].0.clone()], "aussi");
}

impl Jasette {
    /// The ticks of one of my messages (⏱, ✓, ✓✓, ✓✓ read, ⚠ failed).
    pub(super) fn coches(&self, m: &Msg, k: Coche, couleur: Hsla, cx: &mut Context<Self>) -> AnyElement {
        let (nom, teinte) = match k {
            Coche::Envoi => ("clock", couleur),
            Coche::Envoye => ("check", couleur),
            Coche::Distribue => ("check-check", couleur),
            // Read: the accent color (the checkmarks are under the bubble, like Android).
            Coche::Lu => ("check-check", if th().ega { c(EGA_CYAN_VIF) } else { th().accent }),
            Coche::Echec => ("triangle-alert", if th().ega { c(EGA_ROUGE_VIF) } else { th().danger }),
        };
        let mut boite = div().id(SharedString::from(format!("coche-{}", m.id))).flex_none().child(icone(nom, 14., teinte));
        // Who has read it (groups), if the bridge says so.
        if k == Coche::Lu && !m.read_by.is_empty() {
            let qui = format!("{} {}", t("Lu par"), m.read_by.join(", "));
            boite = boite.tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(qui.clone()).build(w, cx));
        }
        // A send from here failed: a click resends it.
        if k == Coche::Echec && m.id == m.tmp_id && !m.text.is_empty() {
            let id = m.id.clone();
            boite = boite
                .cursor_pointer()
                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Réessayer")).build(w, cx))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.reessayer(&id);
                    cx.notify();
                }));
        }
        boite.into_any_element()
    }

    /// A bubble you can react to: long press, right click or the 🙂 button
    /// on hover open the quick reactions bar; the badge of existing
    /// reactions overlaps the bottom of the bubble, on the sender's side.
    /// A bubble's text: emojis, highlighted search match, and underlined
    /// links that a click opens in the browser.
    pub(super) fn texte_bulle(&self, m: &Msg, plage: Option<(Range<usize>, Hsla)>) -> AnyElement {
        let texte_moi = if retro::retro() {
            retro::texte_ligne(true)
        } else {
            self.mood_fil().map(|m| m.texte_envoye()).unwrap_or(blanc(1.))
        };
        let couleur = if retro::retro() {
            retro::texte_ligne(m.from_me)
        } else if m.from_me {
            texte_moi
        } else {
            self.mood_fil().map(|m|m.texte_recu()).unwrap_or(th().texte_fort)
        };
        let mut liens = if m.text.contains("://") || m.text.to_ascii_lowercase().contains("www.") {
            apercu::liens(&m.text)
        } else {
            Vec::new()
        };
        // The selection background (src/selection.rs): on my bubble (accent), a
        // veiled white; on a received one, the accent; in EGA, the palette's solid cyan.
        let fond_selection = if th().ega {
            c(0x00aaaa)
        } else if m.from_me && !retro::retro() {
            blanc(0.38)
        } else {
            alpha(th().accent, 0.45)
        };
        let id_sel = SharedString::from(format!("sel-{}", m.id));
        if liens.is_empty() {
            let st = texte_surligne(m.text.clone(), couleur, None, plage);
            let d = st.layout().clone();
            return selection::texte_selectionnable(id_sel, m.text.clone(), d, st.into_any_element(), fond_selection)
                .into_any_element();
        }
        // On my bubble (accent), underlined white; on a received one, the theme's readable accent.
        let couleur_lien = if retro::retro() {
            th().accent
        } else if m.from_me {
            texte_moi
        } else if th().ega {
            c(EGA_CYAN_VIF)
        } else {
            ton(th().accent, c(0x6b9bff))
        };
        let texte = if m.conv == "y:assistant:dots" { liens_dot(&m.text, &mut liens) } else { m.text.clone() };
        let plages: Vec<Range<usize>> = liens.iter().map(|(r, _)| r.clone()).collect();
        let urls: Vec<String> = liens.into_iter().map(|(_, u)| u).collect();
        let st = texte_liens(texte.clone(), couleur, None, plage, &plages, couleur_lien);
        let d = st.layout().clone();
        let interactif = gpui::InteractiveText::new(SharedString::from(format!("t-{}", m.id)), st)
            .on_click(plages, move |i, window, cx| {
                // A drag that ends on the link selects, it does not open.
                if gpui_base::TextSelection::has_selection(window, cx) {
                    return;
                }
                if let Some(u) = urls.get(i) {
                    ouvrir_adresse(u);
                }
            })
            .into_any_element();
        selection::texte_selectionnable(id_sel, texte, d, interactif, fond_selection).into_any_element()
    }

    /// The previews to fetch for the open conversation, only for the messages
    /// on screen or nearly (as `telecharger_visibles`), so that scrolling
    /// fetches them as they come: the thumbnail of the service's previews
    /// (attachment to request from the bridge, or image_url), and, if the
    /// setting allows it, the preview of the first address in the other
    /// messages. One that failed is tried again when its message is seen
    /// again (`apercu::reessai_permis`).
    pub(super) fn demander_apercus(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let visibles: Vec<Msg> = {
            let Some(liste) = self.messages.get(&id) else { return };
            let vue = self.defile.bounds();
            let (haut, bas) = (f32::from(vue.top()), f32::from(vue.bottom()));
            let positions = self.positions.borrow();
            let places: Vec<Option<(f32, f32)>> = liste
                .iter()
                .map(|m| positions.get(&m.id).map(|b| (f32::from(b.top()), f32::from(b.bottom()))))
                .collect();
            messages_visibles(&places, haut, bas)
                .into_iter()
                .map(|i| &liste[i])
                .filter(|m| m.link_preview.is_some() || m.text.contains("://") || m.text.contains("www."))
                .cloned()
                .collect()
        };
        let (mut pieces, mut taches) = (Vec::new(), Vec::new());
        for m in &visibles {
            if sans_apercu_dot(m) { continue; }
            if let Some(lp) = &m.link_preview {
                if !lp.image.is_empty() {
                    continue;
                }
                // A service preview with no image at all (a Facebook reel shared
                // in Messenger): Jasette fetches the preview of its address, for the image.
                if lp.sans_image() {
                    if self.reglages.apercus_liens
                        && let Some(u) = Self::adresse_apercu(lp, &m.text)
                        && !matches!(self.apercus.get(&u), Some(Some(_)))
                        && self.apercu_a_essayer(format!("p{u}"))
                    {
                        taches.push(apercu::Tache::Page(u));
                    }
                    continue;
                }
                if let Some(p) = lp.image_media.as_ref().and_then(|v| serde_json::from_value::<Piece>(v.clone()).ok()) {
                    pieces.push(p);
                } else if !lp.image_url.is_empty()
                    && !matches!(self.images_apercu.get(&lp.image_url), Some(Some(_)))
                    && self.apercu_a_essayer(format!("i{}", lp.image_url))
                {
                    taches.push(apercu::Tache::Image(lp.image_url.clone()));
                }
            } else if self.reglages.apercus_liens
                && let Some(u) = apercu::premier_lien(&m.text)
                && !matches!(self.apercus.get(&u), Some(Some(_)))
                && self.apercu_a_essayer(format!("p{u}"))
            {
                taches.push(apercu::Tache::Page(u));
            }
        }
        for p in &pieces {
            self.telecharger_auto(p);
        }
        if taches.is_empty() {
            return;
        }
        let serveur = serveur_actif(&self.reglages).cloned();
        let dossier = dossier_medias().join("apercus");
        for t in taches {
            self.travaux_apercus.lancer(t, serveur.clone(), dossier.clone());
        }
    }

    /// May this preview be fetched now? Not while it is being fetched, nor
    /// too soon (or too often) after a failure. Yes: it is now being fetched.
    fn apercu_a_essayer(&mut self, cle: String) -> bool {
        if self.apercus_en_cours.contains(&cle) {
            return false;
        }
        if let Some((echecs, quand)) = self.apercus_echecs.get(&cle)
            && !apercu::reessai_permis(*echecs, quand.elapsed())
        {
            return false;
        }
        self.apercus_en_cours.insert(cle);
        true
    }

    /// A fetch came back: a failure is counted, for the next try.
    pub(super) fn apercu_recu(&mut self, cle: String, reussi: bool) {
        self.apercus_en_cours.remove(&cle);
        if reussi {
            self.apercus_echecs.remove(&cle);
        } else {
            let e = self.apercus_echecs.entry(cle).or_insert((0, Instant::now()));
            *e = (e.0.saturating_add(1), Instant::now());
        }
    }

    /// A link's preview card (PROTOCOLE.md, §5.9): the service's one,
    /// otherwise the one Jasette made (if the setting allows it). Image on
    /// top (about 16:9), bold title, description, domain; a click
    /// opens the link.
    /// A message's link preview (from the service, otherwise fetched) and its image.
    fn apercu_de(&self, m: &Msg) -> Option<(apercu::Apercu, Option<PathBuf>)> {
        if sans_apercu_dot(m) { return None; }
        Some(if let Some(lp) = &m.link_preview {
            // No image from the service: the one from Jasette's fetched preview, if there is one.
            if lp.sans_image() && self.reglages.apercus_liens {
                let cherche = Self::adresse_apercu(lp, &m.text).and_then(|u| self.apercus.get(&u).cloned().flatten());
                let a = lp.complete_par(cherche.as_ref());
                let image = (!a.image.is_empty()).then(|| PathBuf::from(&a.image));
                return Some((a, image));
            }
            let image = if !lp.image.is_empty() {
                Some(PathBuf::from(&lp.image))
            } else if let Some(mid) = lp.image_media.as_ref().and_then(|v| v.get("media_id")).and_then(Value::as_str) {
                self.medias.get(mid).cloned()
            } else if !lp.image_url.is_empty() {
                self.images_apercu.get(&lp.image_url).cloned().flatten()
            } else {
                None
            };
            (lp.clone(), image)
        } else {
            if !self.reglages.apercus_liens {
                return None;
            }
            let a = self.apercus.get(&apercu::premier_lien(&m.text)?)?.clone()?;
            let image = (!a.image.is_empty()).then(|| PathBuf::from(&a.image));
            (a, image)
        })
    }

    /// The address whose preview to fetch when the service's one has no image:
    /// its own, otherwise the first in the text.
    fn adresse_apercu(lp: &apercu::Apercu, texte: &str) -> Option<String> {
        if lp.url.trim().is_empty() { apercu::premier_lien(texte) } else { Some(lp.url.trim().to_string()) }
    }

    /// The text to show in the bubble: without the address when the card already has
    /// a title and an image (it says where the link leads). None: the text as is.
    pub(super) fn texte_sans_lien(&self, m: &Msg) -> Option<String> {
        let (a, image) = self.apercu_de(m)?;
        if a.title.is_empty() || !image.is_some_and(|p| p.is_file()) {
            return None;
        }
        let liens = apercu::liens(&m.text);
        let net = |u: &str| u.trim_end_matches('/').to_string();
        let (plage, _) = liens.iter().find(|(_, u)| net(u) == net(&a.url)).or_else(|| liens.first())?;
        let avant = m.text[..plage.start].trim_end();
        let apres = m.text[plage.end..].trim_start();
        // Punctuation that followed the lone address (« Lis ça : https://… . »)
        // no longer means anything; nor does a « : » that announced it.
        let ponct = |s: &str| s.chars().all(|c| ".,;:!?…".contains(c));
        let apres = if ponct(apres) { "" } else { apres };
        let avant = if apres.is_empty() { avant.trim_end_matches([':', ' ']) } else { avant };
        Some(format!("{avant} {apres}").trim().to_string())
    }

    pub(super) fn carte_apercu(&self, m: &Msg) -> Option<AnyElement> {
        let (a, image) = self.apercu_de(m)?;
        if a.title.is_empty() && a.description.is_empty() {
            return None;
        }
        const LARGEUR: f32 = 300.;
        let ega = th().ega;
        let url = a.url.clone();
        let domaine = a.domaine();
        let bord = if ega { c(EGA_GRIS_CLAIR) } else { ton(blanc(0.9), c(0x3a3a3c)) };
        let mut carte = div()
            .id(SharedString::from(format!("apercu-{}", m.id)))
            .w(px(LARGEUR))
            .flex()
            .flex_col()
            .overflow_hidden()
            .rounded(rayon(16.))
            .bg(th().surface)
            .border_1()
            .border_color(bord)
            .when(!ega, |d| d.shadow(ombre_flottante()))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(move |_, _, cx| {
                cx.stop_propagation();
                ouvrir_adresse(&url);
            });
        if let Some(image) = image.filter(|p| p.is_file()) {
            carte = carte.child(
                div()
                    .w_full()
                    .h(px((LARGEUR * 9. / 16.).round()))
                    .flex_none()
                    .overflow_hidden()
                    .when(ega, |d| d.border_b_1().border_color(bord))
                    .when(!ega, |d| d.rounded_t(rayon(15.)))
                    // GPUI does not clip an image to its parent's corners: we
                    // round the image itself, like the card.
                    .child(img(image).size_full().object_fit(ObjectFit::Cover).when(!ega, |d| d.rounded_t(rayon(15.)))),
            );
        }
        let mut texte = div().flex().flex_col().gap(px(3.)).px(px(12.)).py(px(9.));
        if !a.title.is_empty() {
            texte = texte.child(
                div()
                    .text_size(px(14.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .line_clamp(2)
                    .child(texte_emoji(a.title.clone(), th().texte_fort, Some(FontWeight::BOLD))),
            );
        }
        if !a.description.is_empty() {
            texte = texte.child(
                div()
                    .text_size(px(12.5))
                    .text_color(th().texte)
                    .line_clamp(2)
                    .child(texte_emoji(a.description.clone(), th().texte, None)),
            );
        }
        let pied = if a.site.is_empty() || a.site.eq_ignore_ascii_case(&domaine) { domaine } else { format!("{} · {domaine}", a.site) };
        texte = texte.child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.))
                .text_size(px(11.5))
                .text_color(th().texte_pale)
                .child(icone("external-link", 11., th().texte_pale))
                .child(div().min_w(px(0.)).truncate().child(pied)),
        );
        Some(carte.child(texte).into_any_element())
    }

    /// A message's full text (the bubble may have shown it without its address).
    /// A reply's quote, above its bubble like Messenger: a dim line
    /// (« ↩ Alexandre t'a répondu »), then the quoted text in a small muted
    /// bubble tucked under the real one. A click scrolls to the quoted message
    /// if it is loaded. `avant`: the thread's earlier messages.
    #[allow(clippy::too_many_arguments)]
    pub(super) fn citation_vue(
        &self,
        m: &Msg,
        cite: &citation::Citation,
        avant: &[Msg],
        groupe: bool,
        nom_conv: &str,
        fond_recu: Hsla,
        retro: bool,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let trouve = citation::trouver(&cite.texte, avant.iter().map(|x| x.text.as_str())).map(|k| &avant[k]);
        // In one-to-one conversations, the other person is the conversation.
        let nom = |x: &Msg| -> String {
            if x.from_me {
                String::new()
            } else if groupe {
                x.sender.clone()
            } else {
                nom_conv.to_string()
            }
        };
        let auteur = match &cite.auteur {
            Some(a) if citation::est_moi(a) => Some(String::new()),
            Some(a) => Some(a.clone()),
            None => trouve.map(nom).filter(|n| !n.is_empty() || trouve.is_some_and(|x| x.from_me)),
        };
        let libelle = citation::libelle(m.from_me, &nom(m), auteur.as_deref(), groupe, anglais());
        let texte = citation::sans_guillemets(&cite.texte).to_string();
        let cible = trouve.map(|x| x.id.clone());
        // A quoted photo (« 📷 Photo »): the last earlier image from that side, shown small.
        let photo_cite = citation::sans_guillemets(&cite.texte)
            .trim()
            .starts_with('📷')
            .then(|| {
                let moi = cite.auteur.as_deref().is_some_and(citation::est_moi);
                let autre = cite.auteur.is_some() && !moi;
                trouve
                    .filter(|x| x.attachments.iter().any(|p| p.mime.starts_with("image/")))
                    .or_else(|| {
                        avant
                            .iter()
                            .rev()
                            .filter(|x| x.attachments.iter().any(|p| p.mime.starts_with("image/")))
                            .find(|x| (!moi || x.from_me) && (!autre || !x.from_me))
                    })
                    .and_then(|x| x.attachments.iter().find(|p| p.mime.starts_with("image/")))
                    .and_then(|p| self.medias.get(&p.media_id).filter(|f| f.is_file()).cloned())
            })
            .flatten();
        let apercu_cite = trouve
            .filter(|_| citation::sans_guillemets(&cite.texte).trim().starts_with("http"))
            .and_then(|x| self.apercu_de(x))
            .filter(|(a, _)| !a.title.trim().is_empty());
        let bulle = div()
            .id(SharedString::from(format!("citation-{}", m.id)))
            .max_w(px(420.))
            .px(px(12.))
            .pt(px(6.))
            .pb(px(if retro { 6. } else { 14. }))
            .rounded(rayon(16.))
            .bg(alpha(fond_recu, 0.5))
            .text_size(px(13.))
            .text_color(th().texte_pale)
            // A link: its preview, small (image and title), instead of the address.
            .map(|d| match (photo_cite, apercu_cite) {
                (Some(chemin), _) => d.child(div().size(px(64.)).rounded(rayon(10.)).overflow_hidden().child(img(chemin).size_full().object_fit(ObjectFit::Cover))),
                (None, a) => match a {
                Some((a, image)) => d.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .max_w(px(300.))
                        .when_some(image, |d, chemin| {
                            d.child(div().size(px(44.)).flex_none().rounded(rayon(8.)).overflow_hidden().child(img(chemin).size_full().object_fit(ObjectFit::Cover)))
                        })
                        .child(
                            div()
                                .flex()
                                .flex_col()
                                .flex_1()
                                .min_w(px(0.))
                                // One line: a title can carry line breaks.
                                .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(a.title.split_whitespace().collect::<Vec<_>>().join(" ")))
                                .child(div().truncate().text_size(px(11.5)).child(a.domaine())),
                        ),
                ),
                None => d.line_clamp(3).child(texte),
                },
            })
            .when_some(cible, |d, id| {
                d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.a_defiler = Some(id.clone());
                    cx.notify();
                }))
            });
        div()
            .flex()
            .flex_col()
            .when(m.from_me && !retro, |d| d.items_end())
            .when(!m.from_me || retro, |d| d.items_start())
            .gap(px(2.))
            // Tucked just under the real bubble, which is drawn over it.
            .when(!retro, |d| d.mb(px(-12.)))
            .child(div().mx(px(8.)).text_size(px(11.5)).text_color(th().texte_pale).child(libelle))
            .child(bulle)
            .into_any_element()
    }

    pub(super) fn texte_original(&self, m: &Msg) -> String {
        self.choisie
            .as_ref()
            .and_then(|c| self.messages.get(c))
            .and_then(|l| l.iter().find(|x| x.id == m.id))
            .map(|x| x.text.clone())
            .unwrap_or_else(|| m.text.clone())
    }

    /// A received verification code (src/codes.rs): a small button under the
    /// bubble, « 📋 482913 », that copies just the code; « Copié » for a moment.
    pub(super) fn bouton_code(&self, m: &Msg, cx: &mut Context<Self>) -> Option<AnyElement> {
        if m.from_me || m.text.is_empty() {
            return None;
        }
        let code = codes::code_verification(&m.text)?;
        let fait = self.code_copie.as_deref() == Some(m.id.as_str());
        let id = m.id.clone();
        let ega = th().ega;
        let teinte = if fait { th().succes } else if ega { c(EGA_CYAN_VIF) } else { th().texte };
        let valeur = code.clone();
        Some(
            div()
                .id(SharedString::from(format!("code-{}", m.id)))
                .ml(px(4.))
                .flex_none()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.))
                .px(px(9.))
                .py(px(3.))
                .rounded(rayon(999.))
                .border_1()
                .border_color(if ega { c(EGA_GRIS) } else { th().trait_fin })
                .bg(if ega { c(EGA_NOIR) } else { ton(blanc(0.8), th().surface) })
                .text_size(px(12.))
                .text_color(teinte)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Copier le code")).build(w, cx))
                .child(icone(if fait { "check" } else { "copy" }, 13., teinte))
                .child(div().font_weight(FontWeight::SEMIBOLD).child(if fait { format!("{} {code}", t("Copié")) } else { code }))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(valeur.clone()));
                    this.code_copie = Some(id.clone());
                    cx.notify();
                    let id = id.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(1600)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.code_copie.as_deref() == Some(id.as_str()) {
                                this.code_copie = None;
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }))
                .into_any_element(),
        )
    }

    pub(super) fn bulle_reactive(&self, m: &Msg, bulle: AnyElement, flou: bool, cx: &mut Context<Self>) -> AnyElement {
        // Never wider than its row (which keeps MARGE_ACTIONS for the buttons).
        let mut boite = div().relative().flex_none().max_w(px(540.)).child(bulle);
        if flou {
            return boite.into_any_element();
        }
        let local = m.id == m.tmp_id;
        if !m.reactions.is_empty() {
            boite = boite.mb(px(if retro::retro() { 22. } else { 14. })).child(self.pastille_reactions(m));
        }
        if local {
            return boite.into_any_element();
        }
        let id = m.id.clone();
        let (id_bas, id_haut, id_dehors, id_droit, id_clic) = (id.clone(), id.clone(), id.clone(), id.clone(), id.clone());
        let id_glisse = id.clone();
        let conv_appui = m.conv.clone();
        let conv_clic = m.conv.clone();
        let reaction_possible = m.system.is_empty() && m.kind != "admin" && !id.is_empty()
            && service_de(&m.conv).reactions_envoyables();
        let mut boite = boite
            .id(SharedString::from(format!("bulle-{id}")))
            // Long press (450 ms): the reactions bar (the options menu where
            // reactions can't be sent).
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(move |this, e: &gpui::MouseDownEvent, window, cx| {
                    let en_bas = f32::from(e.position.y) < f32::from(window.viewport_size().height) * 0.45;
                    // A double or triple click selects a word, the bubble: no long press.
                    if e.click_count > 1 {
                        this.appui = None;
                        return;
                    }
                    this.appui_depart = Some(e.position);
                    this.appui_seq += 1;
                    let seq = this.appui_seq;
                    this.appui = Some((id_bas.clone(), seq));
                    let id = id_bas.clone();
                    let conv_appui = conv_appui.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(450)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.appui.as_ref().is_some_and(|(a, s)| *a == id && *s == seq) {
                                this.appui = None;
                                if service_de(&conv_appui).reactions_envoyables() {
                                    this.options.menu = None;
                                    this.barre_reactions = Some(id);
                                } else {
                                    this.options.en_bas = en_bas;
                                    this.options.menu = Some(id);
                                }
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }),
            )
            // The mouse drags with the button down: we're selecting text, no long press.
            .on_mouse_move(cx.listener(move |this, e: &gpui::MouseMoveEvent, _, _| {
                if this.appui.as_ref().is_some_and(|(a, _)| *a == id_glisse)
                    && e.pressed_button == Some(MouseButton::Left)
                    && this.appui_depart.is_some_and(|d| {
                        let (dx, dy) = (f32::from(e.position.x - d.x), f32::from(e.position.y - d.y));
                        dx * dx + dy * dy > 25.
                    })
                {
                    this.appui = None;
                }
            }))
            .on_mouse_up(
                MouseButton::Left,
                cx.listener(move |this, _, _, _| {
                    if this.appui.as_ref().is_some_and(|(a, _)| *a == id_haut) {
                        this.appui = None;
                    }
                }),
            )
            .on_mouse_up_out(
                MouseButton::Left,
                cx.listener(move |this, _, _, _| {
                    if this.appui.as_ref().is_some_and(|(a, _)| *a == id_dehors) {
                        this.appui = None;
                    }
                }),
            )
            // Right click: the options menu (src/options.rs).
            .on_mouse_down(
                MouseButton::Right,
                cx.listener(move |this, e: &gpui::MouseDownEvent, window, cx| {
                    this.options.ferme = None;
                    this.ouvrir_options(&id_droit, f32::from(e.position.y), window);
                    cx.stop_propagation();
                    cx.notify();
                }),
            )
            // A click on the bubble does not close its own bar (the long press ends with a click).
            .on_click(cx.listener(move |this, ev: &gpui::ClickEvent, window, cx| {
                if ev.click_count() == 2 && reaction_possible
                    && this.choisie.as_deref() == Some(conv_clic.as_str())
                    && let Some(emoji) = this.reglages.emojis.get(&mood::cle_reaction(&conv_clic)).cloned()
                    && !emoji.is_empty()
                    && service_de(&conv_clic).reactions_permises().is_none_or(|list| list.contains(&emoji.as_str()))
                {
                    gpui_base::TextSelection::clear(window, cx);
                    this.reagir(&id_clic, &emoji);
                    cx.notify();
                }
                // Released before the long press. (The click stops propagation: the
                // `on_mouse_up` above does not always see it, when an image
                // slipped between the press and the release, as after the
                // start of a text selection.)
                if this.appui.as_ref().is_some_and(|(a, _)| *a == id_clic) {
                    this.appui = None;
                }
                if this.barre_reactions.as_ref().is_some_and(|b| *b != id_clic) {
                    this.barre_reactions = None;
                    cx.notify();
                }
                if this.options.menu.as_ref().is_some_and(|b| *b != id_clic) {
                    this.options.menu = None;
                    cx.notify();
                }
                cx.stop_propagation();
            }));
        // The 🙂 button, next to the bubble, on hover.
        // iMessage: reactions are shown, but can only be sent from Messages.
        let reagit = service_de(&m.conv).reactions_envoyables();
        // From the bubble outward: 🙂, ↩ (reply, where possible), ⋮ (options),
        // 28 px rounds 4 px apart (src/options.rs).
        // Google Messages: no reply to an SMS or MMS (RCS only, like its own app).
        let repond = service_de(&m.conv).repondable() && m.system.is_empty() && !(service_de(&m.conv) == Service::GoogleMessages && matches!(m.kind.as_str(), "sms" | "mms"));
        let decalage_repondre = if reagit { 68. } else { 36. };
        let decalage_options = decalage_repondre + if repond { 32. } else { 0. };
        let survole = self.survol_bulle.as_deref() == Some(m.id.as_str()) && self.barre_reactions.is_none() && self.options.menu.is_none();
        if survole && repond {
            boite = boite.child(self.bouton_repondre(m, decalage_repondre, cx));
        }
        if survole {
            boite = boite.child(self.bouton_options(m, decalage_options, cx));
        }
        if let Some(menu) = self.menu_options(m, decalage_options, cx) {
            boite = boite.child(menu);
        }
        if reagit && survole {
            let id_b = id.clone();
            let bouton = div()
                .id(SharedString::from(format!("reagir-{id}")))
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
                .when(m.from_me && !retro::retro(), |d| d.left(px(-36.)))
                .when(!m.from_me || retro::retro(), |d| d.right(px(-36.)))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.options.menu = None;
                    this.barre_reactions = Some(id_b.clone());
                    cx.notify();
                }))
                .child(icone("face-slightly-smiling-plus", 16., th().texte_pale));
            boite = boite.child(bouton);
        }
        if self.auto_clean.flagged(m) {
            boite = boite.child(div().absolute().right(px(2.)).top(px(-7.)).font_family(POLICE_EMOJI).text_size(px(14.)).child("🚩"));
        }
        // The quick reactions bar, above the bubble, on top of everything else.
        // The bar is deferred (painted after everything else): hidden while
        // a sheet or a modal is open, otherwise it would draw over it.
        if self.barre_reactions.as_deref() == Some(m.id.as_str()) && !self.superposition_ouverte() && reagit {
            let mienne = m.reactions.iter().find(|r| r.from_me).map(|r| r.emoji.clone());
            let mut barre = div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(2.))
                .p(px(4.))
                .rounded(rayon(999.))
                .bg(ton(blanc(0.97), th().menu))
                .border_1()
                .border_color(th().trait_fin)
                .shadow(ombre_verre());
            // GroupMe: only a like (❤️).
            let permises = service_de(&m.conv).reactions_permises();
            for (i, e) in REACTIONS_RAPIDES.iter().enumerate().filter(|(_, e)| permises.is_none_or(|p| p.contains(e))) {
                let id_e = id.clone();
                let choisie = mienne.as_deref() == Some(*e);
                barre = barre.child(
                    div()
                        .id(SharedString::from(format!("rapide-{i}-{id}")))
                        .size(px(34.))
                        .rounded(rayon(999.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .font_family(POLICE_EMOJI)
                        .text_size(px(20.))
                        .cursor_pointer()
                        .when(choisie, |d| d.bg(alpha(th().accent, 0.22)))
                        .hover(|s| s.bg(th().survol))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.reagir(&id_e, e);
                            cx.notify();
                        }))
                        .child(*e),
                );
            }
            let id_plus = id.clone();
            barre = barre.when(permises.is_none(), |barre| barre.child(
                div()
                    .id(SharedString::from(format!("rapide-plus-{id}")))
                    .size(px(34.))
                    .rounded(rayon(999.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        // The composer's emoji picker, this time for reacting.
                        this.barre_reactions = None;
                        this.reaction_cible = Some(id_plus.clone());
                        this.emojis_ouverts = true;
                        cx.notify();
                    }))
                    .child(icone("plus", 18., th().texte)),
            ));
            boite = boite.child(gpui::deferred(
                div()
                    .absolute()
                    .top(px(-48.))
                    .when(m.from_me && !retro::retro(), |d| d.right(px(0.)))
                    .when(!m.from_me || retro::retro(), |d| d.left(px(0.)))
                    .child(barre.children(self.clean_flag(m, cx))),
            ));
        }
        boite.into_any_element()
    }

    /// Does a sheet or a modal window cover the thread?
    pub(super) fn superposition_ouverte(&self) -> bool {
        self.fiche.is_some()
            || self.fiche_groupe.is_some()
            || self.modale_services
            || self.modale_classer.is_some()
            || self.modale_sourdine.is_some()
            || self.spam.modale.is_some()
            || self.auto_clean.draft.is_some()
            || self.mood_feuille.is_some()
            || self.apercu.is_some()
            || self.ouverts.dec.is_some()
            || self.options.transfert.is_some()
    }

    /// The reactions badge: grouped emojis and their count, half
    /// over the bottom of the bubble; on hover, who reacted. The same in
    /// every theme: dark gray, a hairline black border, nothing behind the
    /// emoji (mine is told by a bold count, not by a tint).
    fn pastille_reactions(&self, m: &Msg) -> impl IntoElement {
        // Emojis in order of arrival, each with its people.
        let mut groupes: Vec<(String, Vec<String>)> = Vec::new();
        for r in &m.reactions {
            let qui = if r.from_me { t("Moi").to_string() } else if r.sender.is_empty() { "?".into() } else { r.sender.clone() };
            match groupes.iter_mut().find(|(e, _)| *e == r.emoji) {
                Some((_, g)) => g.push(qui),
                None => groupes.push((r.emoji.clone(), vec![qui])),
            }
        }
        let emojis: String = groupes.iter().map(|(e, _)| e.as_str()).collect();
        let n = m.reactions.len();
        let texte = if n > 1 { format!("{emojis} {n}") } else { emojis };
        let infobulle = groupes.iter().map(|(e, g)| format!("{e} {}", g.join(", "))).collect::<Vec<_>>().join("\n");
        let mienne = m.reactions.iter().any(|r| r.from_me);
        div()
            .id(SharedString::from(format!("reactions-{}", m.id)))
            .absolute()
            .bottom(px(-15.))
            // Flush with the bubble's edge: its right for mine, its left for the others.
            .when(m.from_me && !retro::retro(), |d| d.right(px(0.)))
            .when(!m.from_me && !retro::retro(), |d| d.left(px(0.)))
            // Without bubbles: under the start of the text, without overlapping it.
            .when(retro::retro(), |d| d.left(px(0.)).bottom(px(-20.)))
            .px(px(6.))
            .py(px(1.))
            .rounded(rayon(999.))
            .bg(c(if th().ega { EGA_GRIS } else { PASTILLE_FOND }))
            .border_1()
            .border_color(c(EGA_NOIR))
            .text_size(px(13.))
            .text_color(blanc(0.92))
            .child(texte_emoji(texte, blanc(0.92), mienne.then_some(FontWeight::SEMIBOLD)))
            .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(infobulle.clone()).build(w, cx))
    }

    /// A voice message: play/pause, waveform that fills up, duration.
    pub(super) fn lecteur_vocal(&self, m: &Msg, p: &Piece, cx: &mut Context<Self>) -> AnyElement {
        let onde = self.ondes.get(&p.media_id);
        let duree = onde.map(|o| o.1).unwrap_or(0.);
        let en_cours = self.lecture.as_ref().filter(|l| l.media_id == p.media_id);
        let pos = en_cours.map(|l| l.position()).or_else(|| self.pauses.get(&p.media_id).copied()).unwrap_or(0.);
        let fraction = if duree > 0. { (pos / duree).clamp(0., 1.) } else { 0. };
        let (fort, pale, fond_bouton, icone_bouton) = if th().ega {
            // Solid EGA colors: light gray button with a black triangle, played bars
            // in white, the others in bright cyan (on blue) or in gray.
            let pale = if m.from_me { c(EGA_CYAN_VIF) } else { c(EGA_GRIS) };
            (c(EGA_BLANC), pale, gpui::Background::from(c(EGA_GRIS_CLAIR)), c(EGA_NOIR))
        } else if m.from_me && let Some(mo) = self.mood_fil() {
            let t = mo.texte_envoye();
            (t, alpha(t, 0.45), gpui::Background::from(alpha(t, 0.95)), if t.l > 0.5 { alpha(mo.tache_envoyee(), 1.) } else { blanc(1.) })
        } else if m.from_me {
            (blanc(1.), blanc(0.45), gpui::Background::from(blanc(0.95)), th().accent)
        } else if th().sombre {
            (blanc(1.), blanc(0.3), gpui::Background::from(blanc(1.)), c(0x2c2c2e))
        } else {
            (th().accent, alpha(th().accent, 0.28), degrade_accent(), blanc(1.))
        };
        let pret = self.medias.contains_key(&p.media_id);
        let mut barres = div().flex().flex_row().items_center().gap(px(2.)).h(px(30.));
        for i in 0..BARRES {
            let h = onde.map(|o| o.0[i]).unwrap_or(0.15);
            let jouee = (i as f32 + 0.5) / BARRES as f32 <= fraction;
            barres = barres.child(div().w(px(3.)).h(px(4. + 26. * h)).rounded(rayon(2.)).bg(if jouee { fort } else { pale }));
        }
        let temps = if en_cours.is_some() || pos > 0. { pos } else { duree };
        let piece = p.clone();
        div()
            .id(SharedString::from(format!("v-{}-{}", m.id, p.media_id)))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .pl(px(6.))
            .pr(px(14.))
            .py(px(6.))
            .rounded(rayon(999.))
            .when(m.from_me, |d| d.bg(self.mood_fil().map(|m| m.envoye()).unwrap_or_else(degrade_accent)).shadow(ombre_flottante()))
            .when(!m.from_me, |d| {
                d.bg(self.mood_fil().map(|m| m.recue()).unwrap_or(th().surface)).border_1().border_color(th().surface_bord)
            })
            .child(
                div()
                    .id(SharedString::from(format!("vb-{}-{}", m.id, p.media_id)))
                    .size(px(36.))
                    .flex_none()
                    .rounded(rayon(999.))
                    .bg(fond_bouton)
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.85))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.basculer_lecture(&piece);
                        cx.notify();
                    }))
                    .child(icone(
                        if !pret { "loader" } else if en_cours.is_some() { "pause" } else { "play" },
                        16.,
                        icone_bouton,
                    )),
            )
            .child(barres)
            .child(
                div()
                    .w(px(34.))
                    .text_size(px(12.))
                    .text_color(match (th().ega, m.from_me) {
                        (true, true) => c(EGA_BLANC),
                        (true, false) => th().texte,
                        (false, true) => blanc(0.9),
                        (false, false) => ton(th().texte, th().heure_recue),
                    })
                    .child(if duree > 0. || pos > 0. {
                        format!("{}:{:02}", temps as u32 / 60, temps as u32 % 60)
                    } else {
                        "··".into()
                    }),
            )
            .into_any_element()
    }

    /// The blurred version of an attachment: same size, a blob of color.
    pub(super) fn piece_floue(&self, p: &Piece) -> AnyElement {
        let ombre = |couleur: Hsla| {
            vec![BoxShadow {
                color: couleur,
                offset: point(px(0.), px(0.)),
                blur_radius: px(20.),
                spread_radius: px(-2.),
                inset: false,
            }]
        };
        if p.est_image() {
            let (w, h) = p.cadre();
            return div().w(px(w)).h(px(h)).rounded(rayon(18.)).shadow(ombre(ton(ca(0x8a90b8, 0.7), c(0x3a3a3c)))).into_any_element();
        }
        if p.est_audio() {
            // 6 + 36 + 10 + bars + 10 + 34 + 14 wide, 48 high.
            let w = 6. + 36. + 10. + BARRES as f32 * 5. - 2. + 10. + 34. + 14.;
            return div()
                .w(px(w))
                .h(px(48.))
                .rounded(rayon(999.))
                .shadow(ombre(tache_envoyee()))
                .into_any_element();
        }
        let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
        let invisible = hsla(0., 0., 0., 0.);
        div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .max_w(px(320.))
            .px(px(14.))
            .py(px(10.))
            .rounded(rayon(18.))
            .border_1()
            .border_color(invisible)
            .shadow(ombre(ton(blanc(0.9), th().surface)))
            .child(div().size(px(36.)).flex_none())
            .child(
                div()
                    .flex()
                    .flex_col()
                    .min_w(px(0.))
                    .text_color(invisible)
                    .child(div().truncate().text_size(px(13.)).child(nom))
                    .child(div().text_size(px(11.)).child(taille(p.size))),
            )
            .into_any_element()
    }
}
