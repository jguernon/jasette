//! Attachment downloads, gallery and audio playback.

use super::*;

// PROJETS.md — channel photo cache controls are on hold.
const CORBEILLE_CANAUX: bool = false;

#[derive(Clone, Copy, PartialEq, Eq)]
pub(super) enum SourcePhotos {
    Conversations,
    Canaux,
    Tous,
}

impl SourcePhotos {
    fn accepte(self, canal: bool) -> bool {
        self == Self::Tous || (self == Self::Canaux) == canal
    }
}

#[test]
fn sources_photos() {
    use SourcePhotos::*;
    for canal in [false, true] {
        assert_eq!(Conversations.accepte(canal), !canal);
        assert_eq!(Canaux.accepte(canal), canal);
        assert!(Tous.accepte(canal));
    }
}

// Only regular files inside an application download directory. A local send
// can reference a file anywhere on disk, including through a symbolic link.
fn retirer_copie(p: &std::path::Path, racines: &[PathBuf]) -> bool {
    if p.is_symlink() || !racines.iter().any(|r| p.starts_with(r)) {
        return false;
    }
    if !p.exists() {
        return true;
    }
    let Ok(reel) = p.canonicalize() else { return false };
    if !racines.iter().any(|r| r.canonicalize().is_ok_and(|dir| reel.starts_with(dir))) {
        return false;
    }
    std::fs::remove_file(p).is_ok()
}

#[test]
fn seules_les_copies_sont_effacees() {
    let base = std::env::temp_dir().join(format!("jasette-photos-{}", std::process::id()));
    let cache = base.join("pieces");
    std::fs::create_dir(&base).unwrap();
    std::fs::create_dir(&cache).unwrap();
    let original = base.join("photo.jpg");
    let copie = cache.join("photo.jpg");
    for p in [&original, &copie] { std::fs::write(p, b"image").unwrap(); }
    let racines = std::slice::from_ref(&cache);
    assert!(!retirer_copie(&original, racines));
    assert!(!retirer_copie(&cache.join("../photo.jpg"), racines));
    assert!(retirer_copie(&copie, racines));
    assert!(original.exists() && !copie.exists());
    std::fs::remove_file(original).unwrap();
    std::fs::remove_dir(cache).unwrap();
    std::fs::remove_dir(base).unwrap();
}

impl Jasette {
    /// Asks the bridge to download an attachment (only once), on
    /// a user gesture: a failure is retried.
    pub(super) fn telecharger(&mut self, p: &Piece) {
        self.demander_media(p, true);
    }

    /// The same for an attachment being displayed (thread, gallery): a failure
    /// isn't re-requested on its own (no loop), only on click.
    pub(super) fn telecharger_auto(&mut self, p: &Piece) {
        self.demander_media(p, false);
    }

    fn demander_media(&mut self, p: &Piece, explicite: bool) {
        let id = &p.media_id;
        if !a_demander(id, self.medias.contains_key(id), self.demandes.contains(id), self.echecs.contains(id), explicite) {
            return;
        }
        self.demandes.insert(id.clone());
        self.echecs.remove(id);
        self.commande(json!({"cmd": "download", "media_id": p.media_id, "key": p.key, "mime": p.mime}));
    }

    /// An attachment's original (`full`: Discord otherwise only gives a
    /// thumbnail; the other bridges always give the original).
    fn telecharger_original(&mut self, p: &Piece) {
        let cle = cle_original(&p.media_id);
        if p.media_id.is_empty() || !self.demandes.insert(cle) {
            return;
        }
        self.echecs.remove(&p.media_id);
        self.commande(json!({"cmd": "download", "media_id": p.media_id, "key": p.key, "mime": p.mime, "full": true}));
    }

    /// Opens an attachment with the system application, at full
    /// resolution: right away if the original is there, otherwise after its
    /// download (`ouvrir_apres`). A missing file (send copy
    /// deleted, cache cleared) is requested again.
    pub(super) fn ouvrir_piece(&mut self, p: &Piece) {
        let id = &p.media_id;
        let chemin = self.originaux.get(id).or(if vignette_possible(p) { None } else { self.medias.get(id) }).cloned();
        if let Some(chemin) = chemin {
            if chemin.is_file() {
                ouvrir_fichier(&chemin);
                return;
            }
            self.originaux.remove(id);
            if !vignette_possible(p) {
                self.medias.remove(id);
            }
        }
        self.ouvrir_apres.insert(id.clone());
        self.telecharger_original(p);
    }

    /// Images and voice notes of the open thread that are on screen, or nearly
    /// (one screen height above and below): only those are
    /// downloaded. Nothing for closed threads or off-screen history.
    pub(super) fn telecharger_visibles(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let pieces: Vec<Piece> = {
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
                .flat_map(|i| liste[i].attachments.iter())
                // Videos too, whatever their size (each service already caps it).
                .filter(|p| p.est_image() || p.est_audio() || p.est_video())
                .cloned()
                .collect()
        };
        for p in &pieces {
            self.telecharger_auto(p);
        }
    }

    /// Computes a voice note's waveform on a separate thread.
    pub(super) fn calculer_onde(&mut self, id: &str, chemin: &std::path::Path) {
        if self.ondes.contains_key(id) || !self.ondes_demandees.insert(id.to_string()) {
            return;
        }
        let (id, chemin, boite) = (id.to_string(), chemin.to_path_buf(), self.ondes_pretes.clone());
        std::thread::spawn(move || {
            if let Some((barres, duree)) = calculer_onde(&chemin)
                && let Ok(mut b) = boite.lock()
            {
                b.push((id, barres, duree));
            }
        });
    }

    fn arreter_lecture(&mut self) -> Option<(String, f32)> {
        let mut l = self.lecture.take()?;
        let pos = l.position();
        let _ = l.enfant.kill();
        let _ = l.enfant.wait();
        Some((l.media_id, pos))
    }

    /// Opens the gallery: all accounts (`None`) or one conversation.
    pub(super) fn ouvrir_galerie(&mut self, conv: Option<String>) {
        self.section = None;
        if conv.is_none() {
            self.galerie_onglet = 0;
            self.choisir_source(SourcePhotos::Conversations);
        }
        self.galerie = Some(conv);
    }

    fn choisir_source(&mut self, source: SourcePhotos) {
        self.confirmer_cache_canaux = false;
        self.galerie_source = source;
        // Request a bounded page per category, only on first access.
        for canal in [false, true] {
            if !source.accepte(canal) || self.galerie_chargee[canal as usize] {
                continue;
            }
            self.galerie_chargee[canal as usize] = true;
            let ids: Vec<String> = self
                .convs
                .iter()
                .filter(|c| c.large == canal)
                .map(|c| c.id.clone())
                .filter(|id| !self.messages.contains_key(id) && !self.privee(id))
                .take(GALERIE_CONVS)
                .collect();
            for id in ids {
                self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
            }
        }
    }

    fn vider_cache_canaux(&mut self) {
        let canaux = self.convs.iter().chain(&self.archives).chain(&self.fantomes)
            .filter(|c| c.large && !self.privee(&c.id))
            .map(|c| c.id.as_str()).collect::<HashSet<_>>();
        let mut ids = HashSet::new();
        let mut garder = HashSet::new();
        for (conv, messages) in &self.messages {
            for p in messages.iter().flat_map(|m| &m.attachments) {
                if canaux.contains(conv.as_str()) && p.est_image() && !p.media_id.starts_with("local:") {
                    ids.insert(p.media_id.clone());
                } else {
                    garder.insert(p.media_id.clone());
                }
            }
        }
        ids.retain(|id| !garder.contains(id));
        // A path can also be referenced by a different ID, e.g. a forwarded photo.
        let chemins = self.medias.iter().chain(&self.originaux);
        let partages: HashSet<_> = chemins.clone().filter(|(id, _)| !ids.contains(*id)).map(|(_, p)| p).collect();
        let racines = [dossier_medias().join("pieces"), dossier_medias().join("distant"), dossier_donnees().join("distant")];
        let effaces: HashSet<PathBuf> = chemins.filter(|(id, p)| ids.contains(*id) && !partages.contains(p))
            .filter_map(|(_, p)| retirer_copie(p, &racines).then(|| p.clone())).collect();
        self.medias.retain(|_, p| !effaces.contains(p));
        self.originaux.retain(|_, p| !effaces.contains(p));
        self.cache_sale |= !effaces.is_empty();
        self.choisir_source(SourcePhotos::Conversations);
    }

    /// The media gallery: photos and videos, voice notes, files.
    pub(super) fn galerie_vue(&mut self, cx: &mut Context<Self>) -> impl IntoElement {
        let filtre = self.galerie.clone().flatten();
        let sources = filtre.is_none() && self.galerie_onglet == 0;
        let visibles = sources.then(|| {
            self.convs.iter().chain(&self.archives).chain(&self.fantomes)
                .filter(|c| self.galerie_source.accepte(c.large))
                .map(|c| c.id.as_str()).collect::<HashSet<_>>()
        });
        let mut pieces: Vec<(Msg, Piece)> = self
            .messages
            .iter()
            .filter(|(conv, _)| match &filtre {
                Some(f) => f == *conv && (!self.privee(f) || self.vue_privee()),
                // Media from all conversations: without the private ones.
                None => !self.privee(conv) && visibles.as_ref().is_none_or(|ids| ids.contains(conv.as_str())),
            })
            .flat_map(|(_, l)| l.iter())
            .flat_map(|m| m.attachments.iter().map(move |p| (m.clone(), p.clone())))
            .collect();
        pieces.sort_by(|a, b| b.0.time.cmp(&a.0.time));
        let est_visuel = |p: &Piece| p.est_image() || p.mime.starts_with("video/");
        let onglet = self.galerie_onglet;
        let choisies: Vec<(Msg, Piece)> = pieces
            .into_iter()
            .filter(|(_, p)| match onglet {
                0 => est_visuel(p),
                1 => p.est_audio(),
                _ => !est_visuel(p) && !p.est_audio(),
            })
            .collect();
        // The first images of the grid (what you see on opening)
        // are downloaded; the others on click.
        if onglet == 0 {
            for (_, p) in choisies.iter().filter(|(_, p)| p.est_image()).take(GALERIE_IMAGES) {
                self.telecharger_auto(p);
            }
        }
        let nom_conv = |id: &str| -> String {
            self.conv(id).map(|c| self.nom_affiche(c)).unwrap_or_else(|| t("Sans nom").into())
        };
        let titre = match &filtre {
            Some(id) => format!("{} · {}", t("Médias"), nom_conv(id)),
            None => t("Médias").to_string(),
        };

        let mut onglets = div().flex().flex_row().gap(px(6.));
        for (i, nom) in [t("Photos et vidéos"), t("Vocaux"), t("Fichiers")].into_iter().enumerate() {
            let actif = onglet as usize == i;
            onglets = onglets.child(
                div()
                    .id(("onglet-galerie", i))
                    .px(px(14.))
                    .py(px(6.))
                    .rounded(rayon(999.))
                    .cursor_pointer()
                    .text_size(px(13.))
                    .when(actif, |d| d.bg(th().accent).text_color(blanc(1.)))
                    .when(!actif, |d| d.bg(th().survol).text_color(th().texte).hover(|s| s.opacity(0.8)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.confirmer_cache_canaux = false;
                        this.galerie_onglet = i as u8;
                        cx.notify();
                    }))
                    .child(nom),
            );
        }

        let mut filtres = div().flex().flex_row().gap(px(6.)).px(px(20.));
        if sources {
            use SourcePhotos::*;
            for (i, (source, nom)) in [(Conversations, "Conversations"), (Canaux, t("Canaux")), (Tous, t("Tous"))].into_iter().enumerate() {
                let actif = self.galerie_source == source;
                filtres = filtres.child(
                    div().id(("source-photos", i)).px(px(12.)).py(px(5.)).rounded(rayon(999.))
                        .cursor_pointer().text_size(px(13.))
                        .when(actif, |d| d.bg(th().accent).text_color(blanc(1.)))
                        .when(!actif, |d| d.bg(th().survol).text_color(th().texte).hover(|s| s.opacity(0.8)))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.choisir_source(source);
                            cx.notify();
                        }))
                        .child(nom),
                );
            }
        }

        if CORBEILLE_CANAUX && sources && self.galerie_source == SourcePhotos::Canaux {
            filtres = filtres.items_center().child(
                div().id("vider-cache-canaux").cursor_pointer().p(px(6.)).rounded(rayon(8.))
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.confirmer_cache_canaux = true;
                        cx.notify();
                    }))
                    .child(icone("trash", 16., th().danger)),
            );
        }
        let mut confirmation = div().flex().flex_row().flex_wrap().items_center().gap(px(12.)).px(px(20.)).pt(px(10.)).text_size(px(13.));
        if self.confirmer_cache_canaux {
            confirmation = confirmation.child(div().text_color(th().texte).child(t("Vider le cache photo des canaux sur cet appareil ?")))
                .child(div().id("annuler-cache").cursor_pointer().p(px(6.)).text_color(th().texte).child(t("Annuler"))
                    .on_click(cx.listener(|this, _, _, cx| { this.confirmer_cache_canaux = false; cx.notify(); })))
                .child(div().id("confirmer-cache").cursor_pointer().p(px(6.)).text_color(th().danger).child(t("Vider le cache"))
                    .on_click(cx.listener(|this, _, _, cx| { this.vider_cache_canaux(); cx.notify(); })));
        }

        let mut contenu = div().flex().flex_col().gap(px(8.)).p(px(20.));
        if choisies.is_empty() {
            contenu = contenu.child(div().p(px(20.)).text_color(th().texte_pale).child(t("Rien ici pour l'instant.")));
        } else if onglet == 0 {
            let mut grille = div().flex().flex_row().flex_wrap().gap(px(8.));
            for (i, (m, p)) in choisies.iter().enumerate() {
                let chemin = self.medias.get(&p.media_id).cloned();
                let video = p.mime.starts_with("video/");
                let piece = p.clone();
                let ouvrir = chemin.clone();
                grille = grille.child(
                    div()
                        .id(("vignette", i))
                        .relative()
                        .size(px(150.))
                        .rounded(rayon(10.))
                        .overflow_hidden()
                        .bg(th().surface)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.85))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            match (&ouvrir, video) {
                                (Some(c), false) => {
                                    // Full size: the original (Discord only gave a thumbnail).
                                    this.apercu = Some(this.originaux.get(&piece.media_id).unwrap_or(c).clone());
                                    if vignette_possible(&piece) && !this.originaux.contains_key(&piece.media_id) {
                                        this.telecharger_original(&piece);
                                    }
                                }
                                (Some(c), true) => ouvrir_fichier(c),
                                (None, _) => {
                                    this.ouvrir_apres.insert(piece.media_id.clone());
                                    this.telecharger(&piece);
                                }
                            }
                            cx.notify();
                        }))
                        .child(match (&chemin, video) {
                            (Some(c), false) => img(c.clone()).size_full().rounded(rayon(10.)).object_fit(ObjectFit::Cover).into_any_element(),
                            _ => div()
                                .size_full()
                                .flex()
                                .items_center()
                                .justify_center()
                                .child(icone(if video { "play" } else { "image" }, 28., th().texte_pale))
                                .into_any_element(),
                        })
                        .child(div().absolute().right(px(6.)).bottom(px(6.)).child(self.logo_message(m, 18.))),
                );
            }
            contenu = contenu.child(grille);
        } else {
            for (m, p) in &choisies {
                let mut ligne = div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .p(px(10.))
                    .rounded(rayon(14.))
                    .bg(th().surface)
                    .child(self.logo_message(m, 22.))
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .w(px(200.))
                            .flex_none()
                            .child(div().truncate().text_color(th().texte_fort).child(nom_conv(&m.conv)))
                            .child(
                                div()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(format!("{} · {}", jour(m.time), heure(m.time, false))),
                            ),
                    );
                if onglet == 1 {
                    ligne = ligne.child(self.lecteur_vocal(m, p, cx));
                } else {
                    let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
                    let piece = p.clone();
                    ligne = ligne
                        .child(icone("file", 18., th().texte))
                        .child(div().flex_1().min_w(px(0.)).truncate().text_color(th().texte_fort).child(nom))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(taille(p.size)))
                        .child(
                            div()
                                .id(SharedString::from(format!("ouvrir-{}", p.media_id)))
                                .cursor_pointer()
                                .p(px(4.))
                                .rounded(rayon(8.))
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.ouvrir_piece(&piece);
                                    cx.notify();
                                }))
                                .child(icone("external-link", 16., th().accent)),
                        );
                }
                contenu = contenu.child(ligne);
            }
        }

        panneau(th().fil, th().rayon_fil)
            .flex_1()
            .h_full()
            .flex()
            .flex_col()
            .overflow_hidden()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(20.))
                    .pt(px(18.))
                    .pb(px(12.))
                    .child(icone("images", 22., th().texte_fort))
                    .child(div().flex_1().truncate().text_size(px(18.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(titre))
                    .child(onglets)
                    .when(filtre.is_some(), |d| {
                        d.child(
                            div()
                                .id("fermer-galerie")
                                .cursor_pointer()
                                .p(px(6.))
                                .rounded(rayon(999.))
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.galerie = None;
                                    cx.notify();
                                }))
                                .child(icone("x", 18., th().texte)),
                        )
                    }),
            )
            .when(sources, |d| d.child(filtres))
            .when(sources && self.confirmer_cache_canaux, |d| d.child(confirmation))
            .child(div().id(("galerie", self.galerie_source as usize)).flex_1().min_h(px(0.)).overflow_y_scroll().child(contenu))
    }

    /// Play / pause of a voice note, in the bubble.
    pub(super) fn basculer_lecture(&mut self, p: &Piece) {
        let Some(chemin) = self.medias.get(&p.media_id).cloned() else {
            self.telecharger(p);
            return;
        };
        let duree = self.ondes.get(&p.media_id).map(|o| o.1).unwrap_or(0.);
        // The same voice note: pause, and we remember where we were.
        if let Some((id, pos)) = self.arreter_lecture() {
            if id == p.media_id {
                self.pauses.insert(id, pos);
                return;
            }
        }
        let mut depuis = self.pauses.remove(&p.media_id).unwrap_or(0.);
        if duree > 0. && depuis >= duree - 0.05 {
            depuis = 0.;
        }
        // macOS: ffplay if installed, otherwise afplay.
        #[cfg(target_os = "macos")]
        {
            match macos::lecture_vocal(&chemin, depuis) {
                Ok(enfant) => {
                    self.lecture = Some(Lecture { media_id: p.media_id.clone(), enfant, debut: Instant::now(), depuis })
                }
                Err(e) => self.erreur = Some(format!("Lecture : {e}")),
            }
            return;
        }
        match std::process::Command::new("ffplay")
            .args(["-nodisp", "-autoexit", "-loglevel", "quiet", "-ss", &format!("{depuis:.2}")])
            .arg(&chemin)
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .spawn()
        {
            Ok(enfant) => {
                self.lecture = Some(Lecture { media_id: p.media_id.clone(), enfant, debut: Instant::now(), depuis })
            }
            Err(e) => self.erreur = Some(format!("Lecture : {e}")),
        }
    }
}
