//! Automatic grouping in the inbox, on the desktop UI
//! side: which conversations go in which group (detection lives
//! in src/groupes_auto.rs), the Codes, Promotions, Appointments,
//! Money and Notices rows, the view of an open group, the right-click menu (« Ce
//! n'est pas une promo », « Classer… »), the « Classer » modal and the
//! « Regrouper automatiquement » settings section.

use super::*;
use crate::groupes_auto::{self as ga, Groupe};

/// The right-click menu on a conversation: its id, and where it opens.
#[derive(Clone)]
pub(crate) struct MenuGroupe {
    pub id: String,
    pub pos: gpui::Point<Pixels>,
}

/// An inbox row: a conversation, or a collapsed group.
pub(crate) enum Rangee<'a> {
    Conv(&'a Conv),
    Groupe(Groupe),
}

/// What a group shows in its row.
pub(crate) struct Resume {
    pub non_lus: usize,
    /// The time of the group's most recent message.
    pub time: i64,
    /// The most recent one: its name and its preview.
    pub dernier_nom: String,
    pub dernier_apercu: String,
    /// Codes: the last code received, its sender and its time.
    pub code: Option<(String, String, i64)>,
    /// Promotions: the senders' names, newest to oldest.
    pub noms: Vec<String>,
}

/// The detection cached per conversation, and what it saw (time, number
/// of messages, preview length): redone only if that changes.
pub(crate) type CacheDetection = RefCell<HashMap<String, ((i64, usize, usize), Option<Groupe>)>>;

fn titre(g: Groupe) -> &'static str {
    match g {
        Groupe::Codes => t("Codes"),
        Groupe::Promos => t("Promotions"),
        Groupe::Rdv => t("Rendez-vous"),
        Groupe::Argent => t("Argent"),
        Groupe::Avis => t("Avis"),
    }
}

/// A group's name in the settings and the « Classer » modal, and its
/// detail (in parentheses, smaller).
pub(crate) fn libelle(g: Groupe) -> (&'static str, Option<&'static str>) {
    match g {
        Groupe::Codes => (t("Codes de vérification"), None),
        Groupe::Promos => (t("Promotions"), None),
        Groupe::Rdv => (t("Rendez-vous"), Some(t("confirmations, rappels"))),
        Groupe::Argent => (t("Argent"), Some(t("virements, dépôts, achats, solde, paie"))),
        Groupe::Avis => (t("Avis"), Some(t("livraisons, factures, alertes"))),
    }
}

/// « Ce n'est pas un code » (not a code): take the conversation out of its group.
fn pas_un(g: Groupe) -> &'static str {
    match g {
        Groupe::Codes => t("Ce n'est pas un code"),
        Groupe::Promos => t("Ce n'est pas une promo"),
        Groupe::Rdv => t("Ce n'est pas un rendez-vous"),
        Groupe::Argent => t("Ce n'est pas de l'argent"),
        Groupe::Avis => t("Ce n'est pas un avis"),
    }
}

/// The bare name (« Codes », « Promotions »): unread counts are in the
/// avatar badge, as in the left column.
pub(crate) fn titre_rangee(g: Groupe, _r: &Resume) -> String {
    titre(g).to_string()
}

/// A group's circle color (RGB), like `avatar_groupe`: in EGA, the
/// nearest EGA color.
pub(crate) fn fond_rvb(g: Groupe, ega: bool) -> u32 {
    if !ega {
        return g.fond();
    }
    let r = gpui::Rgba::from(ega_fond(c(g.fond())));
    let o = |x: f32| (x.clamp(0., 1.) * 255.).round() as u32;
    (o(r.r) << 16) | (o(r.g) << 8) | o(r.b)
}

/// A group's avatar as a PNG image, for desktop notifications: the
/// circle in its color with its white Lucide icon, rendered once then
/// kept in the data folder (icones/groupe-<key>-<couleur>.png).
pub(crate) fn image_groupe(g: Groupe, fond: u32) -> Option<PathBuf> {
    image_groupe_dans(&dossier_donnees().join("icones"), g, fond)
}

fn image_groupe_dans(dossier: &std::path::Path, g: Groupe, fond: u32) -> Option<PathBuf> {
    use gpui::AssetSource;
    use resvg::tiny_skia::{FillRule, Paint, PathBuilder, Pixmap, Transform};
    let chemin = dossier.join(format!("groupe-{}-{fond:06x}.png", g.cle()));
    if chemin.is_file() {
        return Some(chemin);
    }
    const COTE: u32 = 256;
    let svg = gpui_kit_assets::AllAssets.load(&format!("icons/{}.svg", g.icone())).ok()??;
    let svg = String::from_utf8_lossy(&svg).replace("currentColor", "#ffffff");
    let arbre = resvg::usvg::Tree::from_str(&svg, &resvg::usvg::Options::default()).ok()?;
    let mut pix = Pixmap::new(COTE, COTE)?;
    let mut p = Paint::default();
    p.set_color_rgba8((fond >> 16) as u8, (fond >> 8) as u8, fond as u8, 255);
    p.anti_alias = true;
    let demi = COTE as f32 / 2.;
    pix.fill_path(&PathBuilder::from_circle(demi, demi, demi)?, &p, FillRule::Winding, Transform::identity(), None);
    // The icon is half the circle, centered (like `avatar_groupe`).
    let icone = COTE as f32 * 0.5;
    let echelle = icone / arbre.size().width().max(1.);
    let decalage = (COTE as f32 - icone) / 2.;
    resvg::render(&arbre, Transform::from_row(echelle, 0., 0., echelle, decalage, decalage), &mut pix.as_mut());
    let rgba: Vec<u8> = pix
        .pixels()
        .iter()
        .flat_map(|x| {
            let x = x.demultiply();
            [x.red(), x.green(), x.blue(), x.alpha()]
        })
        .collect();
    let img = image::RgbaImage::from_raw(COTE, COTE, rgba)?;
    std::fs::create_dir_all(dossier).ok()?;
    // Written alongside then renamed: never a half-written image.
    let provisoire = dossier.join(format!(".groupe-{}-{fond:06x}.png.{}", g.cle(), std::process::id()));
    img.save_with_format(&provisoire, image::ImageFormat::Png).ok()?;
    std::fs::rename(&provisoire, &chemin).ok()?;
    Some(chemin)
}

impl Jasette {
    pub(crate) fn groupe_actif(&self, g: Groupe) -> bool {
        self.reglages.groupes_actifs.iter().any(|k| k == g.cle())
    }

    pub(crate) fn regroupement_actif(&self) -> bool {
        Groupe::TOUS.iter().any(|g| self.groupe_actif(*g))
    }

    /// A contact: name or photo picked by hand, person card, or
    /// (Google) a real number the phone names from its contacts.
    fn est_contact(&self, c: &Conv) -> bool {
        if self.contact_perso(c).is_some() || personne::principal_de(&self.reglages.personnes, self.liens_sms.identite(&c.id)).is_some() {
            return true;
        }
        if service_de(&c.id) == Service::GoogleMessages
            && let Some(k) = cle_numero(&c.number)
        {
            return self.photos_numeros.contains_key(&k) || c.name.chars().any(char::is_alphabetic);
        }
        false
    }

    /// The detection alone (without exclusions), kept as long as the
    /// conversation doesn't change.
    fn detection(&self, c: &Conv) -> Option<Groupe> {
        let msgs = self.messages.get(&c.id);
        let cle = (c.time, msgs.map_or(0, Vec::len), c.preview.len());
        if let Some((k, g)) = self.cache_groupes.borrow().get(&c.id)
            && *k == cle
        {
            return *g;
        }
        let mut j_ai_ecrit = c.from_me;
        let mut textes: Vec<&str> = Vec::new();
        let mut dernier = 0;
        for m in msgs.into_iter().flatten() {
            dernier = dernier.max(m.time);
            if m.from_me {
                j_ai_ecrit = true;
            } else if !m.texte_fr().trim().is_empty() {
                textes.push(m.texte_fr());
            }
        }
        // The preview: the last message, if it is newer than the ones we have.
        if !c.from_me && !c.preview.trim().is_empty() && (textes.is_empty() || c.time > dernier) {
            textes.push(&c.preview);
        }
        let debut = textes.len().saturating_sub(ga::MESSAGES_MAX);
        let sms = service_de(&c.id) == Service::GoogleMessages;
        let e = ga::Entree {
            sms,
            expediteur: ga::sorte_expediteur(&c.name, if sms { &c.number } else { "" }),
            exclue: false,
            j_ai_ecrit,
            sortes: textes[debut..].iter().map(|t| ga::sorte_message(t)).collect(),
        };
        let g = ga::classer(&e);
        self.cache_groupes.borrow_mut().insert(c.id.clone(), (cle, g));
        g
    }

    /// Never classified, even when corrected by hand: the Head, favorites,
    /// pinned, groups, big spaces, private and spam.
    pub(crate) fn hors_classement(&self, c: &Conv) -> bool {
        let r = &self.reglages;
        c.group || c.large || self.privee(&c.id) || self.ecartee(&c.id) || r.epingles.contains(&c.id)
            || self.liens_sms.position(&r.head, &c.id).is_some()
            || self.liens_sms.position(&r.etoiles, &c.id).is_some()
    }

    /// A conversation's group, its box checked or not: the manual correction
    /// wins over detection (which also leaves out
    /// contacts). Used for the avatar (`avatar_liste`) and notifications;
    /// `groupe_de` keeps only the active groups.
    pub(crate) fn groupe_detecte(&self, c: &Conv) -> Option<Groupe> {
        if self.hors_classement(c) {
            return None;
        }
        let correction = self.reglages.groupes_auto.get(&c.id).map(String::as_str);
        let detecte = if correction.and_then(ga::lire_correction).is_some() || self.est_contact(c) { None } else { self.detection(c) };
        ga::groupe_final(correction, detecte)
    }

    /// The (active) group of an inbox conversation, if any.
    pub(crate) fn groupe_de(&self, c: &Conv) -> Option<Groupe> {
        if !self.regroupement_actif() {
            return None;
        }
        self.groupe_detecte(c).filter(|g| self.groupe_actif(*g))
    }

    /// A conversation's avatar in lists (inbox, open group,
    /// archives, search, retro): its group's icon if it is an
    /// automated sender (even with grouping off, even with a
    /// photo), otherwise its own.
    pub(crate) fn avatar_liste(&self, c: &Conv, taille: f32) -> AnyElement {
        match self.groupe_detecte(c) {
            Some(g) => Self::avatar_groupe(g, taille).into_any_element(),
            None => self.avatar_affiche(c, taille),
        }
    }

    /// A promotion (active group): no notification, no unread counted.
    pub(crate) fn en_promotions(&self, c: &Conv) -> bool {
        self.groupe_de(c) == Some(Groupe::Promos)
    }

    /// The All view, without search or retro theme: only there do we group.
    pub(crate) fn regroupe_ici(&self) -> bool {
        self.vue == Vue::Tout && self.filtre.is_empty() && !retro::retro() && self.regroupement_actif()
    }

    /// A group's summary (`membres`: its conversations).
    pub(crate) fn resume_groupe(&self, g: Groupe, membres: &[&Conv]) -> Resume {
        let mut tries: Vec<&Conv> = membres.to_vec();
        tries.sort_by(|a, b| b.time.cmp(&a.time));
        let dernier = tries.first();
        let code = if g == Groupe::Codes {
            tries.iter().find_map(|c| {
                let texte = if c.from_me {
                    self.messages.get(&c.id)?.iter().rev().find(|m| !m.from_me)?.texte_fr().to_string()
                } else {
                    c.preview.clone()
                };
                Some((codes::code_verification(&texte)?, self.nom_affiche(c), c.time))
            })
        } else {
            None
        };
        Resume {
            non_lus: membres.iter().filter(|c| c.unread).count(),
            time: dernier.map_or(0, |c| c.time),
            dernier_nom: dernier.map(|c| self.nom_affiche(c)).unwrap_or_default(),
            dernier_apercu: dernier.map(|c| une_ligne(&self.apercu_conv(c))).unwrap_or_default(),
            code,
            noms: tries.iter().map(|c| self.nom_affiche(c)).collect(),
        }
    }

    /// The inbox rows: conversations of active groups leave
    /// `visibles` (already sorted: pinned first, then by time) and each
    /// non-empty group takes one slot, at its most recent one's time; Codes
    /// rises under the pinned ones for 15 minutes after a code. Also returns the
    /// members of each group.
    pub(crate) fn rangees<'a>(&self, visibles: Vec<&'a Conv>, nb_epingles: usize) -> (Vec<Rangee<'a>>, Vec<(Groupe, Vec<&'a Conv>)>) {
        let mut membres: Vec<(Groupe, Vec<&'a Conv>)> = Groupe::TOUS.iter().map(|g| (*g, Vec::new())).collect();
        let mut restes: Vec<&'a Conv> = Vec::with_capacity(visibles.len());
        for (i, c) in visibles.into_iter().enumerate() {
            match (i >= nb_epingles).then(|| self.groupe_de(c)).flatten() {
                Some(g) => membres.iter_mut().find(|(x, _)| *x == g).map(|(_, l)| l.push(c)).unwrap_or(()),
                None => restes.push(c),
            }
        }
        membres.retain(|(_, l)| !l.is_empty());
        let mut a_placer: Vec<(Groupe, i64)> = membres.iter().map(|(g, l)| (*g, l.iter().map(|c| c.time).max().unwrap_or(0))).collect();
        let maintenant = maintenant_ms();
        self.codes_en_haut.set(false);
        let mut r: Vec<Rangee<'a>> = Vec::with_capacity(restes.len() + a_placer.len());
        for (i, c) in restes.into_iter().enumerate() {
            if i == nb_epingles {
                // Codes on top: a code arrived less than 15 minutes ago.
                if let Some(k) = a_placer.iter().position(|(g, _)| *g == Groupe::Codes) {
                    let l = &membres.iter().find(|(g, _)| *g == Groupe::Codes).expect("membres").1;
                    if self.resume_groupe(Groupe::Codes, l).code.is_some_and(|(_, _, t)| ga::codes_en_haut(t, maintenant)) {
                        a_placer.remove(k);
                        r.push(Rangee::Groupe(Groupe::Codes));
                        self.codes_en_haut.set(true);
                    }
                }
            }
            if i >= nb_epingles {
                a_placer.sort_by(|a, b| b.1.cmp(&a.1));
                while a_placer.first().is_some_and(|(_, t)| *t >= c.time) {
                    r.push(Rangee::Groupe(a_placer.remove(0).0));
                }
            }
            r.push(Rangee::Conv(c));
        }
        // Only pinned ones (or nothing at all): the groups after them.
        a_placer.sort_by(|a, b| b.1.cmp(&a.1));
        r.extend(a_placer.into_iter().map(|(g, _)| Rangee::Groupe(g)));
        (r, membres)
    }

    /// Opens or closes a group (the list of its conversations).
    pub(crate) fn ouvrir_groupe(&mut self, g: Option<Groupe>) {
        self.groupe_ouvert = g;
        self.defil_liste.set_offset(gpui::Point::default());
    }

    /// « Tout marquer comme lu » (mark all read) on an open group (user action).
    pub(crate) fn groupe_tout_lu(&mut self, g: Groupe) {
        let ids: Vec<String> = self.boite().into_iter().filter(|c| c.unread && self.groupe_de(c) == Some(g)).map(|c| c.id.clone()).collect();
        for id in ids {
            self.marquer_lu(&id);
        }
    }

    /// Corrects a conversation's group by hand ("aucun": never
    /// grouped), shared by the Jasette server (`groupes_auto` mark).
    pub(crate) fn corriger_groupe(&mut self, id: &str, valeur: &str) {
        if self.reglages.groupes_auto.get(id).map(String::as_str) == Some(valeur) {
            return;
        }
        self.reglages.groupes_auto.insert(id.to_string(), valeur.to_string());
        self.marques_changees();
    }

    /// Before a conversation becomes a contact (which detection leaves
    /// out): its detected group, if any, kept as a manual correction, so
    /// naming a sender (« TELUS ») doesn't take it out of its group.
    pub(crate) fn garder_groupes(&mut self, ids: &[String]) {
        let gardes: Vec<(String, Groupe)> = ids
            .iter()
            .filter(|id| !self.reglages.groupes_auto.contains_key(*id))
            .filter_map(|id| self.conv(id).and_then(|c| self.groupe_detecte(c)).map(|g| (id.clone(), g)))
            .collect();
        for (id, g) in gardes {
            self.reglages.groupes_auto.insert(id, g.cle().to_string());
        }
    }

    /// A group's colored circle, with its white icon, in place of the avatar.
    pub(crate) fn avatar_groupe(g: Groupe, taille: f32) -> Div {
        div()
            .size(px(taille))
            .flex_none()
            .rounded(rayon(999.))
            .bg(if th().ega { ega_fond(c(g.fond())) } else { c(g.fond()) })
            .flex()
            .items_center()
            .justify_center()
            .child(icone(g.icone(), (taille * 0.5).round(), blanc(1.)))
    }

    /// A group's row in the inbox.
    pub(crate) fn rangee_groupe(&self, g: Groupe, membres: &[&Conv], derniere: bool, cx: &mut Context<Self>) -> AnyElement {
        let r = self.resume_groupe(g, membres);
        let non_lu = r.non_lus > 0 && g != Groupe::Promos;
        let poids = if non_lu { FontWeight::BOLD } else { FontWeight::SEMIBOLD };
        // « Google : 482913 » (in English, no space before the colon).
        let deux_points = if anglais() { ": " } else { " : " };
        let apercu = match g {
            Groupe::Codes => match &r.code {
                Some((code, nom, _)) => format!("{nom}{deux_points}{code}"),
                None => format!("{}{deux_points}{}", r.dernier_nom, r.dernier_apercu),
            },
            Groupe::Promos => r.noms.join(", "),
            Groupe::Rdv | Groupe::Argent | Groupe::Avis => format!("{}{deux_points}{}", r.dernier_nom, r.dernier_apercu),
        };
        let copie = (g == Groupe::Codes).then(|| r.code.clone()).flatten().map(|(code, _, _)| {
            let cle = format!("groupe-codes-{code}");
            let fait = self.code_copie.as_deref() == Some(cle.as_str());
            let teinte = if fait { th().succes } else { th().accent };
            div()
                .id("groupe-copier")
                .flex_none()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.))
                .px(px(10.))
                .py(px(3.))
                .rounded(rayon(999.))
                .border_1()
                .border_color(th().trait_fin)
                .bg(ton(blanc(0.8), th().surface))
                .text_size(px(12.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(teinte)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(icone(if fait { "check" } else { "copy" }, 13., teinte))
                .child(if fait { t("Copié") } else { t("Copier") })
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(code.clone()));
                    this.code_copie = Some(cle.clone());
                    cx.notify();
                    let cle = cle.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(1600)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.code_copie.as_deref() == Some(cle.as_str()) {
                                this.code_copie = None;
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }))
        });
        div()
            .id(SharedString::from(format!("groupe-{}", g.cle())))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .pl(px(10.))
            .rounded(rayon(mesure(16., 10.)))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_groupe(Some(g));
                cx.notify();
            }))
            .child(
                div()
                    .flex_none()
                    .py(px(10.))
                    .child(div().relative().child(Self::avatar_groupe(g, 50.)).when(r.non_lus > 0, |d| {
                        // The unread badge, like those in the left column
                        // (pale for Promotions, which doesn't count as « nouveau »).
                        let teinte = if g == Groupe::Promos { ton(th().texte_pale, th().accent) } else { th().accent };
                        d.child(pastille_nombre(r.non_lus, teinte))
                    })),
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
                    .when(!derniere, |d| d.border_b_1().border_color(th().trait_fin))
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
                                    .font_weight(poids)
                                    .child(titre_rangee(g, &r)),
                            )
                            .child(
                                div()
                                    .flex_none()
                                    .text_size(px(12. + self.plus_liste()))
                                    .text_color(if non_lu { th().accent } else { th().texte_pale })
                                    .child(heure(r.time, true)),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(div().flex_1().min_w(px(0.)).truncate().text_size(px(13. + self.plus_liste())).child(texte_emoji(
                                apercu,
                                if non_lu { th().texte_fort } else { th().apercu },
                                None,
                            )))
                            .children(copie)
                            .when(non_lu, |d| d.child(div().flex_none().size(px(9.)).rounded(rayon(999.)).bg(degrade_accent()))),
                    ),
            )
            .into_any_element()
    }

    /// An open group's header: back, its icon, its name, and « Tout
    /// marquer comme lu ».
    pub(crate) fn entete_groupe(&self, g: Groupe, non_lus: usize, cx: &mut Context<Self>) -> AnyElement {
        div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .px(px(6.))
            .pb(px(8.))
            .mb(px(4.))
            .border_b_1()
            .border_color(th().trait_fin)
            .child(Self::bouton_icone("groupe-retour", "arrow-left", false).on_click(cx.listener(|this, _, _, cx| {
                this.ouvrir_groupe(None);
                cx.notify();
            })))
            .child(Self::avatar_groupe(g, 34.))
            .child(div().flex_1().min_w(px(60.)).truncate().font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(titre(g)))
            .when(non_lus > 0, |d| {
                d.child(
                    div()
                        .id("groupe-tout-lu")
                        .flex_none()
                        .px(px(8.))
                        .py(px(4.))
                        .rounded(rayon(8.))
                        .text_size(px(12.))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(th().accent)
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(t("Tout marquer comme lu"))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.groupe_tout_lu(g);
                            cx.notify();
                        })),
                )
            })
            .into_any_element()
    }

    /// The right-click menu on a conversation: « Mettre en sourdine… »
    /// (or « Réactiver les notifications », src/sourdine.rs), then, for a
    /// conversation that can be classified, « Ce n'est pas … » and « Classer… »
    /// (« Reclasser… » if it is in a group), which opens the
    /// `modale_classer` modal. Grouping on or not (the avatar shows the
    /// group either way).
    pub(crate) fn menu_groupe_vue(&self, cx: &mut Context<Self>) -> Option<gpui::Deferred> {
        let m = self.menu_groupe.clone()?;
        let conv = self.conv(&m.id)?;
        let actuel = self.groupe_detecte(conv);
        let mut menu = verre(0.96, 14.)
            .id("menu-groupe")
            .w(px(260.))
            .p(px(6.))
            .shadow(ombre_verre())
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .on_mouse_down_out(cx.listener(|this, _, _, cx| {
                this.menu_groupe = None;
                cx.notify();
            }));
        let ligne = |id: &'static str, symbole: AnyElement, texte: &'static str| {
            div()
                .id(id)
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
                .child(div().size(px(22.)).flex_none().flex().items_center().justify_center().child(symbole))
                .child(texte)
        };
        let (ic, texte) = self.entree_sourdine(std::slice::from_ref(&m.id));
        let (id, nom) = (m.id.clone(), self.nom_affiche(conv));
        menu = menu.child(ligne("menu-groupe-sourdine", icone(ic, 16., th().texte).into_any_element(), texte).on_click(cx.listener(
            move |this, _, _, cx| {
                cx.stop_propagation();
                this.menu_groupe = None;
                this.basculer_sourdine(vec![id.clone()], nom.clone());
                cx.notify();
            },
        )));
        // « Marquer comme spam » / « Ce n'est pas du spam » (src/spam.rs), right under « Classer… ».
        let (ic, texte) = self.entree_spam(&m.id);
        let id_sp = m.id.clone();
        let spam = ligne("menu-groupe-spam", icone(ic, 16., th().texte).into_any_element(), texte).on_click(cx.listener(
            move |this, _, _, cx| {
                cx.stop_propagation();
                this.menu_groupe = None;
                this.basculer_spam(id_sp.clone());
                cx.notify();
            },
        ));
        // « Supprimer » (src/poubelle.rs), last: into Jasette's trash, never at the service.
        let id_p = m.id.clone();
        let effacer = ligne("menu-groupe-effacer", icone("trash", 16., th().danger).into_any_element(), crate::ouverts::tr("Masquer dans Jasette", "Hide in Jasette")).on_click(
            cx.listener(move |this, _, _, cx| {
                cx.stop_propagation();
                this.menu_groupe = None;
                this.effacer_conv(&id_p);
                cx.notify();
            }),
        );
        if self.hors_classement(conv) {
            menu = menu.child(spam).child(effacer);
            return Some(gpui::deferred(gpui::anchored().position(m.pos).snap_to_window_with_margin(px(8.)).child(menu)).with_priority(1));
        }
        if let Some(g) = actuel {
            let id = m.id.clone();
            menu = menu.child(ligne("menu-groupe-aucun", icone("undo-2", 16., th().texte_pale).into_any_element(), pas_un(g)).on_click(
                cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.corriger_groupe(&id, "aucun");
                    this.menu_groupe = None;
                    cx.notify();
                }),
            ));
        }
        let id = m.id.clone();
        let texte = if actuel.is_some() { t("Reclasser…") } else { t("Classer…") };
        menu = menu.child(ligne("menu-groupe-classer", icone("folder-input", 16., th().texte).into_any_element(), texte).on_click(
            cx.listener(move |this, _, _, cx| {
                cx.stop_propagation();
                this.menu_groupe = None;
                this.modale_classer = Some(id.clone());
                cx.notify();
            }),
        ));
        menu = menu.child(spam).child(effacer);
        Some(gpui::deferred(gpui::anchored().position(m.pos).snap_to_window_with_margin(px(8.)).child(menu)).with_priority(1))
    }

    /// The « Classer » modal: the five groups (current group checked) and
    /// « Aucun groupe »; a click corrects by hand (`groupes_auto` mark)
    /// and closes. Escape or a click outside: closed without changing anything.
    pub(crate) fn modale_classer_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.modale_classer.clone()?;
        let conv = self.conv(&id)?;
        let actuel = self.groupe_detecte(conv);
        let nom = self.nom_affiche(conv);
        let mut liste = div().flex().flex_col().gap(px(2.));
        let choix: Vec<Option<Groupe>> = Groupe::TOUS.into_iter().map(Some).chain([None]).collect();
        for g in choix {
            let (texte, precision) = match g {
                Some(g) => libelle(g),
                None => (t("Ne pas regrouper"), actuel.map(pas_un)),
            };
            let coche = g.is_some() && g == actuel;
            let valeur = g.map_or("aucun", Groupe::cle);
            let id = id.clone();
            liste = liste.child(
                div()
                    .id(SharedString::from(format!("classer-{valeur}")))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .rounded(rayon(12.))
                    .cursor_pointer()
                    .when(coche, |d| d.bg(th().choisi))
                    .when(!coche, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.corriger_groupe(&id, valeur);
                        this.modale_classer = None;
                        cx.notify();
                    }))
                    .child(match g {
                        Some(g) => Self::avatar_groupe(g, 34.),
                        None => div()
                            .size(px(34.))
                            .flex_none()
                            .rounded(rayon(999.))
                            .border_1()
                            .border_color(th().trait_fin)
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(icone("undo-2", 17., th().texte_pale)),
                    })
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .child(div().text_size(px(14.5)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte))
                            .children(precision.map(|p| div().truncate().text_size(px(12.5)).text_color(th().texte_pale).child(p))),
                    )
                    .when(coche, |d| d.child(icone("check", 18., th().accent))),
            );
        }
        Some(
            div()
                .id("modale-classer")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.modale_classer = None;
                    cx.notify();
                }))
                .child(
                    groupe()
                        .id("modale-classer-carte")
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .w(px(380.))
                        .px(px(14.))
                        .py(px(14.))
                        .gap(px(8.))
                        .on_click(|_, _, cx| cx.stop_propagation())
                        .child(
                            div()
                                .px(px(10.))
                                .flex()
                                .flex_col()
                                .child(
                                    div()
                                        .text_size(px(16.))
                                        .font_weight(FontWeight::BOLD)
                                        .text_color(th().texte_fort)
                                        .child(if actuel.is_some() { t("Reclasser") } else { t("Classer") }),
                                )
                                .child(div().truncate().text_size(px(12.5)).text_color(th().texte_pale).child(nom)),
                        )
                        .child(liste),
                )
                .into_any_element(),
        )
    }

    /// Settings: « Regrouper automatiquement », one checkbox per group, on this device.
    pub(crate) fn regrouper_reglages(&self, cx: &mut Context<Self>) -> Div {
        let mut lignes = groupe();
        for (i, g) in Groupe::TOUS.into_iter().enumerate() {
            if i > 0 {
                lignes = lignes.child(separateur());
            }
            let actif = self.groupe_actif(g);
            // The name, then the detail in parentheses, smaller.
            let (texte, precision) = libelle(g);
            lignes = lignes.child(
                div()
                    .id(SharedString::from(format!("regrouper-{}", g.cle())))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(16.))
                    .py(px(12.))
                    .cursor_pointer()
                    .on_click(cx.listener(move |this, _, _, cx| {
                        let l = &mut this.reglages.groupes_actifs;
                        l.retain(|k| k != g.cle());
                        if !actif {
                            l.push(g.cle().to_string());
                        }
                        if this.groupe_ouvert == Some(g) && actif {
                            this.groupe_ouvert = None;
                        }
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(Self::avatar_groupe(g, 26.))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_row()
                            .items_baseline()
                            .gap(px(6.))
                            .text_color(if actif { th().texte_fort } else { th().texte })
                            .child(div().flex_none().child(texte))
                            .when_some(precision, |d, p| {
                                d.child(div().min_w(px(0.)).truncate().text_size(px(12.)).text_color(th().texte_pale).child(format!("({p})")))
                            }),
                    )
                    .child(
                        div()
                            .size(px(20.))
                            .flex_none()
                            .rounded(rayon(5.))
                            .border_2()
                            .border_color(if actif { th().accent } else { th().texte_pale })
                            .when(actif, |d| d.bg(th().accent))
                            .flex()
                            .items_center()
                            .justify_center()
                            .when(actif, |d| d.child(icone("check", 14., blanc(1.)))),
                    ),
            );
        }
        div()
            .mt(px(22.))
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(div().px(px(4.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Regrouper automatiquement")))
            .child(lignes)
            .child(div().px(px(4.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                "Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés.",
            )))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The circle colors in the image: those of `avatar_groupe` (in EGA,
    /// `ega_fond`, a dark EGA color).
    #[test]
    fn fonds_des_images() {
        assert_eq!(fond_rvb(Groupe::Codes, false), 0x8b5cf6);
        assert_eq!(fond_rvb(Groupe::Codes, true), 0xaa00aa);
        assert_eq!(fond_rvb(Groupe::Avis, true), 0xaa5500);
        assert_eq!(fond_rvb(Groupe::Rdv, true), 0x00aaaa);
        assert_eq!(fond_rvb(Groupe::Argent, true), 0x00aa00);
        assert!([0xaa0000, 0xaa00aa].contains(&fond_rvb(Groupe::Promos, true)));
    }

    /// The notification image: a circle in the group's color (transparent
    /// corners), the white icon in the middle, kept for next time.
    #[test]
    fn image_des_notifications() {
        let dossier = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache/essais-icones-groupes");
        let _ = std::fs::remove_dir_all(&dossier);
        for g in Groupe::TOUS {
            let chemin = image_groupe_dans(&dossier, g, g.fond()).expect("image");
            let img = image::open(&chemin).expect("png").to_rgba8();
            assert_eq!(img.dimensions(), (256, 256));
            assert_eq!(img.get_pixel(0, 0)[3], 0, "coin transparent");
            let f = g.fond();
            assert_eq!(img.get_pixel(128, 12).0, [(f >> 16) as u8, (f >> 8) as u8, f as u8, 255], "{g:?} : bord du rond");
            let blancs = img.pixels().filter(|p| p.0 == [255, 255, 255, 255]).count();
            assert!(blancs > 500, "{g:?} : l'icône blanche ({blancs} px)");
            assert_eq!(image_groupe_dans(&dossier, g, g.fond()), Some(chemin));
        }
        let _ = std::fs::remove_dir_all(&dossier);
    }
}
