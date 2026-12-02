//! The group card: clicking a group's name (or avatar) in the thread header.
//! Its big avatar with « Changer la photo », its name and service, and its
//! members. The photo goes to the service when its bridge can set it
//! (`set_group_photo`, PROTOCOLE.md §5.6 bis, src/nouveau.rs PHOTO_GROUPE);
//! otherwise it is a photo seen only in Jasette: a `contacts_perso` mark keyed
//! by the group's own id, photo only (its name never changes), uploaded to the
//! server like a contact's custom photo. Same as Android's.

use super::*;
use nouveau::PHOTO_GROUPE;

/// The open group card: its conversation, and the last error.
#[derive(Clone, Default)]
pub(crate) struct FicheGroupe {
    pub conv: String,
    pub erreur: Option<String>,
}

impl Jasette {
    /// Opens the card of a group (never a one-on-one conversation nor a large space).
    pub(crate) fn ouvrir_fiche_groupe(&mut self, id: &str) {
        if self.conv(id).is_some_and(|c| c.group && !c.large) {
            self.menu_conv = false;
            self.fiche_groupe = Some(FicheGroupe { conv: id.to_string(), erreur: None });
        }
    }

    /// The group's photo seen only in Jasette, if there is one (its local copy).
    pub(crate) fn photo_locale_groupe(&self, id: &str) -> Option<&PathBuf> {
        self.photos_perso.get(id)
    }

    /// A photo seen only in Jasette for group `id`: the `contacts_perso` mark
    /// (photo only), right away in local mode, otherwise once uploaded to the
    /// server (photo_perso_televersee); shown here in the meantime.
    pub(crate) fn poser_photo_locale_groupe(&mut self, id: &str, local: PathBuf) {
        let sortie = self.photos_televersees.clone();
        let cle = id.to_string();
        let distant = self.pont_distant().is_some_and(|p| {
            p.televerser_photo(local.clone(), move |r| {
                if let Ok(mut v) = sortie.lock() {
                    v.push((cle, false, r));
                }
            })
        });
        let photo = (!distant).then(|| local.to_string_lossy().into_owned());
        self.photos_perso.insert(id.to_string(), local);
        if photo.is_some() {
            personne::poser_contact_perso(&mut self.reglages.contacts_perso, id, "", photo, false);
            self.marques_changees();
        }
        // The photo on its way stays shown until the server answers.
        self.photos_perso_a_faire = false;
    }

    /// « Retirer la photo locale ».
    fn retirer_photo_locale_groupe(&mut self, id: &str) {
        self.reglages.contacts_perso.remove(id);
        self.photos_perso.remove(id);
        self.marques_changees();
    }

    /// « Changer la photo »: the file picker, the square crop, then the
    /// service (set_group_photo) or, if it can't, the photo seen only here.
    fn changer_photo_groupe(&mut self, cx: &mut Context<Self>) {
        let Some(id) = self.fiche_groupe.as_ref().map(|f| f.conv.clone()) else { return };
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            let Ok(Ok(Some(chemins))) = choix.await else { return };
            let Some(src) = chemins.into_iter().next() else { return };
            let dossier = dossier_medias().join("groupes");
            let r = cx.background_executor().spawn(async move { personne::photo_carree(&src, &dossier) }).await;
            let _ = this.update(cx, |this, cx| {
                match r {
                    Ok(p) => {
                        if let Some(f) = this.fiche_groupe.as_mut() {
                            f.erreur = None;
                        }
                        if PHOTO_GROUPE.contains(&service_de(&id)) {
                            // The bridge answers with the usual `avatar` event.
                            this.commande(json!({"cmd": "set_group_photo", "conv": id, "photo": p.to_string_lossy()}));
                        } else {
                            this.poser_photo_locale_groupe(&id, p);
                        }
                    }
                    Err(e) => {
                        if let Some(f) = this.fiche_groupe.as_mut() {
                            f.erreur = Some(format!("{} : {e}", t("Image illisible")));
                        }
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// The group card, over the window (like the person's profile).
    pub(crate) fn fiche_groupe_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let f = self.fiche_groupe.clone()?;
        let conv = self.conv(&f.conv)?.clone();
        let svc = service_de(&conv.id);
        let nom = self.nom_affiche(&conv);
        let photo_service = PHOTO_GROUPE.contains(&svc);
        let locale = self.photo_locale_groupe(&conv.id).is_some();
        let fond_feuille = if th().sombre || retro::retro() || th().ega { th().menu } else { blanc(0.97) };
        const GRAND: f32 = 112.;

        let fermer = div()
            .id("fg-fermer")
            .absolute()
            .top(px(12.))
            .right(px(12.))
            .size(px(30.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.fiche_groupe = None;
                cx.notify();
            }))
            .child(icone("x", 16., th().texte_pale));

        // The big avatar, its pencil (« Changer la photo »).
        let carre = th().ega || retro::retro();
        let d = (GRAND * 0.25).max(26.);
        let crayon = div()
            .id("fg-crayon")
            .absolute()
            .right(px(if carre { -4. } else { GRAND * 0.02 }))
            .bottom(px(if carre { -4. } else { GRAND * 0.02 }))
            .size(px(d))
            .when(!carre, |b| b.rounded(px(d)))
            .bg(th().accent)
            .border_3()
            .border_color(fond_feuille)
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.opacity(0.85))
            .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Changer la photo")).build(w, cx))
            .on_click(cx.listener(|this, _, _, cx| {
                cx.stop_propagation();
                this.changer_photo_groupe(cx);
            }))
            .child(icone("pencil", d * 0.46, if th().ega { c(EGA_NOIR) } else { blanc(1.) }));
        let grand = div().relative().child(self.avatar_conv(&conv, &nom, GRAND)).child(crayon);
        let mut haut = div()
            .flex()
            .flex_col()
            .items_center()
            .gap(px(4.))
            .pt(px(8.))
            .child(grand)
            .child(
                div()
                    .pt(px(10.))
                    .text_size(px(22.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .text_center()
                    .child(texte_emoji(nom.clone(), th().texte_fort, Some(FontWeight::BOLD))),
            )
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(logo(svc, 16.))
                    .child(svc.nom()),
            )
            .child(
                bouton_texte("fg-photo", t("Changer la photo"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                    this.changer_photo_groupe(cx);
                    cx.notify();
                })),
            );
        if !photo_service {
            haut = haut.child(
                div()
                    .max_w(px(360.))
                    .text_center()
                    .text_size(px(12.))
                    .text_color(th().texte_pale)
                    .child(t("Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)")),
            );
        }
        if locale {
            let id = conv.id.clone();
            haut = haut.child(bouton_texte("fg-retirer", t("Retirer la photo locale"), DANGER).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.retirer_photo_locale_groupe(&id);
                    cx.notify();
                },
            )));
        }
        if let Some(e) = f.erreur.clone() {
            haut = haut.child(div().text_size(px(12.)).text_color(c(DANGER)).child(e));
        }

        // The members: me first, then the others (names from the service).
        let mut noms: Vec<String> = conv.members.iter().map(|m| m.trim().to_string()).filter(|m| !m.is_empty()).collect();
        noms.dedup();
        let mut liste = div().flex().flex_col().gap(px(2.)).child(
            div()
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte_fort)
                .pb(px(4.))
                .child(format!("{} · {}", t("Membres"), noms.len() + 1)),
        );
        let ligne = |nom: String| {
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .h(px(44.))
                .px(px(6.))
                .child(avatar(&nom, "", false, None, 32.))
                .child(div().flex_1().min_w(px(0.)).truncate().text_color(th().texte_fort).child(texte_emoji(nom, th().texte_fort, None)))
        };
        liste = liste.child(ligne(t("Moi").to_string()));
        for n in noms {
            liste = liste.child(ligne(n));
        }

        let feuille = verre(0.97, 26.)
            .when(th().sombre || th().ega, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .when(!th().ega && !retro::retro(), |d| d.shadow(ombre_verre()))
            .when(th().ega, |d| d.shadow(ombre_dure(6.)))
            .id("fg-feuille")
            .relative()
            .w(px(440.))
            .max_h_full()
            .overflow_y_scroll()
            .p(px(22.))
            .flex()
            .flex_col()
            .gap(px(16.))
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(haut.flex_none())
            .child(liste.flex_none())
            .child(fermer);
        Some(
            div()
                .id("fg-voile")
                .occlude()
                .absolute()
                .top_0()
                .left_0()
                .right_0()
                .bottom_0()
                .bg(hsla(0., 0., 0., if th().sombre || th().ega { 0.55 } else { 0.25 }))
                .p(px(24.))
                .flex()
                .items_center()
                .justify_center()
                .on_click(cx.listener(|this, _, _, cx| {
                    this.fiche_groupe = None;
                    cx.notify();
                }))
                .child(feuille)
                .into_any_element(),
        )
    }
}
