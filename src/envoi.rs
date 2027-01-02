//! Outgoing messages, reactions, pasted attachments and voice recording.

use super::*;

impl Jasette {
    // ---- Reactions ----

    /// Sets (or removes, if it's already mine) my reaction on a message of
    /// the open conversation. Shown right away; the bridge re-emits the message.
    pub(super) fn reagir(&mut self, msg: &str, emoji: &str) {
        self.barre_reactions = None;
        self.reaction_cible = None;
        let Some(conv) = self.choisie.clone() else { return };
        if !service_de(&conv).reactions_envoyables() {
            return;
        }
        let Some(m) = self.messages.get(&conv).and_then(|l| l.iter().find(|m| m.id == msg)) else { return };
        if m.id == m.tmp_id {
            return;
        }
        let deja = m.reactions.iter().any(|r| r.from_me && r.emoji == emoji);
        self.poser_reaction(&conv, msg, if deja { "" } else { emoji });
    }

    /// My reaction on a message becomes this one (empty: none).
    pub(super) fn poser_reaction(&mut self, conv: &str, msg: &str, emoji: &str) {
        if let Some(m) = self.messages.get_mut(conv).and_then(|l| l.iter_mut().find(|m| m.id == msg)) {
            m.reactions.retain(|r| !r.from_me);
            if !emoji.is_empty() {
                m.reactions.push(Reaction { emoji: emoji.into(), sender: t("Moi").into(), from_me: true });
            }
        }
        self.commande(json!({"cmd": "react", "conv": conv, "id": msg, "emoji": emoji}));
    }

    /// Resends a failed text message (local send never confirmed).
    pub(super) fn reessayer(&mut self, id: &str) {
        let Some(conv) = self.choisie.clone() else { return };
        let Some(liste) = self.messages.get_mut(&conv) else { return };
        let Some(i) = liste.iter().position(|m| m.id == id && m.id == m.tmp_id && !m.text.is_empty()) else { return };
        let m = liste.remove(i);
        let tmp = self.en_attente(&conv, m.text.clone(), String::new(), Vec::new());
        self.commande(json!({"cmd": "send", "conv": conv, "text": m.text, "tmp_id": tmp}));
    }

    /// A local message awaiting the phone's confirmation.
    pub(super) fn en_attente(&mut self, conv: &str, texte: String, media: String, pieces: Vec<Piece>) -> String {
        self.envoi_seq += 1;
        let tmp = format!("jasette_{}_{}", chrono::Utc::now().timestamp_millis(), self.envoi_seq);
        if self.choisie.as_deref() == Some(conv) {
            pop::arrive(&tmp, &texte);
        }
        self.messages.entry(conv.to_string()).or_default().push(Msg {
            source_ia: String::new(),
            id: tmp.clone(),
            conv: conv.to_string(),
            text: texte,
            media,
            from_me: true,
            sender: String::new(),
            time: chrono::Utc::now().timestamp_millis(),
            status: "ENVOI".into(),
            kind: String::new(),
            tmp_id: tmp.clone(),
            attachments: pieces,
            reactions: Vec::new(),
            read_by: Vec::new(),
            link_preview: None,
            mentions_me: false,
            reply_to_me: false,
            sender_id: String::new(),
            system: String::new(),
            edited: false,
        });
        self.descendre = true;
        tmp
    }

    pub(super) fn envoyer(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.vocal.is_some() {
            self.arreter_vocal(true);
            cx.notify();
            return;
        }
        let texte = self.saisie.read(cx).value().trim().to_string();
        let Some(conv) = self.choisie.clone() else { return };
        // The conversation's own service must be ready (not Google's: a
        // server without Google Messages still sends on Messenger…).
        if texte.is_empty() || self.etat_de(service_de(&conv)) != Etat::Pret {
            return;
        }
        // Editing one of my messages (src/ouverts.rs): `edit`, not `send`.
        if self.envoyer_edition(&texte) {
            self.saisie.update(cx, |s, cx| s.set_value("", window, cx));
            cx.notify();
            return;
        }
        let tmp = self.en_attente(&conv, texte.clone(), String::new(), Vec::new());
        let mut cmd = json!({"cmd": "send", "conv": conv, "text": texte, "tmp_id": tmp});
        // Replying (src/options.rs): the message replied to.
        if let Some(r) = self.prendre_reponse(&conv) {
            cmd["reply_to"] = json!(r);
        }
        self.commande(cmd);
        self.son_envoi(&conv, false);
        self.saisie.update(cx, |s, cx| s.set_value("", window, cx));
        self.emojis_ouverts = false;
        cx.notify();
    }

    fn envoyer_fichier(&mut self, chemin: PathBuf, mime: Option<&str>) {
        let Some(conv) = self.choisie.clone() else { return };
        let reponse = self.prendre_reponse(&conv);
        self.envoyer_fichier_vers(&conv, chemin, mime, reponse);
    }

    /// Sends a file to a conversation (the open one, or a forward's), with
    /// the message it replies to, if any.
    pub(super) fn envoyer_fichier_vers(&mut self, conv: &str, chemin: PathBuf, mime: Option<&str>, reponse: Option<String>) {
        let conv = conv.to_string();
        let mms = service_de(&conv) == Service::Sms;
        // Snapchat (experimental): JPEG or PNG photos only.
        if service_de(&conv) == Service::Snapchat && !snapchat::image_permise(mime.unwrap_or_default(), &chemin) {
            self.erreur = Some(ouverts::tr("Snapchat : photos JPEG ou PNG seulement.", "Snapchat: JPEG or PNG photos only.").into());
            return;
        }
        // TikTok (experimental): the same limit, in its website's messaging.
        if service_de(&conv) == Service::TikTok && !snapchat::image_permise(mime.unwrap_or_default(), &chemin) {
            self.erreur = Some(ouverts::tr("TikTok : photos JPEG ou PNG seulement.", "TikTok: JPEG or PNG photos only.").into());
            return;
        }
        let nom = chemin.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default();
        let ext = chemin.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
        let mime_local = mime.map(str::to_string).unwrap_or_else(|| {
            match ext.as_str() {
                "jpg" | "jpeg" => "image/jpeg",
                "png" => "image/png",
                "gif" => "image/gif",
                "webp" => "image/webp",
                "ogg" | "oga" | "opus" => "audio/ogg",
                "m4a" | "aac" => "audio/mp4",
                "mp3" => "audio/mpeg",
                "wav" => "audio/wav",
                _ => "application/octet-stream",
            }
            .to_string()
        });
        // The local preview: the attachment points to the file until the phone confirms.
        let id_local = format!("local:{}", chemin.display());
        let taille_fichier = std::fs::metadata(&chemin).map(|m| m.len() as i64).unwrap_or(0);
        let mime_local = if mms { mime_regulier(&mime_local, &nom) } else { mime_local };
        if mms && (!(1..=32 * 1024 * 1024).contains(&taille_fichier)
            || !matches!(mime_local.as_str(), "image/jpeg" | "image/png" | "image/webp" | "image/gif" | "image/heic" | "video/mp4" | "video/3gpp"))
        {
            self.erreur = Some(ouverts::tr("Choisis une photo ou une courte vidéo MP4 ou 3GP de 32 Mo maximum. La limite MMS de ton opérateur s’applique.",
                "Choose a photo or short MP4 or 3GP video up to 32 MB. Your carrier’s MMS limit applies.").into());
            return;
        }
        let mime_envoi = if mms { mime_local.clone() } else { mime.unwrap_or_default().to_string() };
        let piece = Piece {
            media_id: id_local.clone(),
            key: String::new(),
            mime: mime_local,
            name: nom,
            size: taille_fichier,
            w: 0,
            h: 0,
        };
        self.medias.insert(id_local.clone(), chemin.clone());
        if piece.est_audio() {
            self.calculer_onde(&id_local, &chemin);
        }
        let tmp = self.en_attente(&conv, String::new(), String::new(), vec![piece]);
        self.son_envoi(&conv, false);
        let mut cmd = json!({
            "cmd": "send_media", "conv": conv, "path": chemin, "tmp_id": tmp, "mime": mime_envoi
        });
        if let Some(r) = reponse {
            cmd["reply_to"] = json!(r);
        }
        self.commande(cmd);
    }

    /// What « Coller » (Paste) found in the clipboard: copied images and
    /// files go out as attachments. False: nothing like that (just
    /// text), the input pastes it itself.
    pub(super) fn coller_pieces(&mut self, item: &gpui::ClipboardItem, cx: &mut Context<Self>) -> bool {
        if self.choisie.is_none() {
            return false;
        }
        let mut envoye = false;
        for entree in item.entries() {
            match entree {
                gpui::ClipboardEntry::Image(image) => {
                    envoye |= self.envoyer_image_collee(image.bytes(), image.format.extension(), image.format.mime_type());
                }
                gpui::ClipboardEntry::ExternalPaths(chemins) => {
                    for ch in chemins.paths().iter().filter(|p| p.is_file()) {
                        self.envoyer_fichier(ch.clone(), None);
                        envoye = true;
                    }
                }
                // Copied files that arrive as file:// addresses.
                gpui::ClipboardEntry::String(texte) => {
                    if let Some(fichiers) = collage::fichiers_du_texte(texte.text()) {
                        for ch in fichiers {
                            self.envoyer_fichier(ch, None);
                        }
                        envoye = true;
                    }
                }
            }
        }
        if envoye {
            cx.notify();
        }
        envoye
    }

    /// Linux: Ctrl+V read before the input (src/collage.rs), for the files
    /// copied in a file manager and the images gpui does not see.
    /// False: nothing for attachments, the paste goes on as before.
    #[cfg(target_os = "linux")]
    fn coller_linux(&mut self, cx: &mut Context<Self>) -> bool {
        if self.choisie.is_none() {
            return false;
        }
        let envoye = match collage::lire() {
            Some(collage::Collage::Fichiers(fichiers)) => {
                for ch in fichiers {
                    self.envoyer_fichier(ch, None);
                }
                true
            }
            Some(collage::Collage::Image(octets, ext, mime)) => self.envoyer_image_collee(&octets, ext, mime),
            None => false,
        };
        if envoye {
            cx.notify();
        }
        envoye
    }

    /// A pasted image: written to medias/colles, then sent.
    fn envoyer_image_collee(&mut self, octets: &[u8], ext: &str, mime: &str) -> bool {
        let dir = dossier_medias().join("colles");
        let _ = std::fs::create_dir_all(&dir);
        let chemin = dir.join(format!("image-{}.{ext}", chrono::Local::now().format("%Y%m%d-%H%M%S%3f")));
        if std::fs::write(&chemin, octets).is_err() {
            return false;
        }
        self.envoyer_fichier(chemin, Some(mime));
        true
    }

    /// Files dropped on the conversation: sent as attachments (folders ignored).
    pub(super) fn deposer_fichiers(&mut self, chemins: &gpui::ExternalPaths, cx: &mut Context<Self>) {
        if self.choisie.is_none() {
            return;
        }
        for ch in chemins.paths().iter().filter(|p| p.is_file()) {
            self.envoyer_fichier(ch.clone(), None);
        }
        cx.notify();
    }

    /// The veil shown while files are dragged over the conversation (group
    /// `groupe`, the element that takes the drop): transparent otherwise, and
    /// it never catches the mouse.
    pub(super) fn voile_depot(groupe: &'static str, rayon_coins: f32) -> gpui::Div {
        div()
            .absolute()
            .top_0()
            .bottom_0()
            .left_0()
            .right_0()
            .rounded(rayon(rayon_coins))
            .flex()
            .items_center()
            .justify_center()
            .text_size(px(16.))
            .font_weight(FontWeight::SEMIBOLD)
            .text_color(hsla(0., 0., 0., 0.))
            .border_2()
            .border_color(hsla(0., 0., 0., 0.))
            .group_drag_over::<gpui::ExternalPaths>(groupe, |s| {
                s.bg(alpha(th().accent, 0.14)).border_color(th().accent).text_color(th().accent)
            })
            .child(ouverts::tr("Déposer pour envoyer", "Drop to send"))
    }

    /// The paste listener set before the input's own (Linux), on its parent.
    pub(super) fn capter_collage(&self, d: gpui::Div, cx: &mut Context<Self>) -> gpui::Div {
        #[cfg(target_os = "linux")]
        {
            let vue = cx.entity().downgrade();
            return d.capture_action(move |_: &gpui_base::input::Paste, _, cx| {
                if vue.update(cx, |this, cx| this.coller_linux(cx)).unwrap_or(false) {
                    cx.stop_propagation();
                }
            });
        }
        #[allow(unreachable_code)]
        {
            let _ = cx;
            d
        }
    }

    /// The "+": choose files to send.
    pub(super) fn joindre(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: true,
            prompt: Some(t("Envoyer").into()),
        });
        cx.spawn(async move |this, cx| {
            if let Ok(Ok(Some(chemins))) = choix.await {
                let _ = this.update(cx, |this, cx| {
                    for ch in chemins {
                        this.envoyer_fichier(ch, None);
                    }
                    cx.notify();
                });
            }
        })
        .detach();
    }

    /// The mic: one click records (PipeWire), another sends.
    pub(super) fn basculer_vocal(&mut self) {
        if self.vocal.is_some() {
            self.arreter_vocal(true);
            return;
        }
        let dir = dossier_medias().join("vocaux");
        let _ = std::fs::create_dir_all(&dir);
        let fichier = dir.join(format!("vocal-{}.ogg", chrono::Local::now().format("%Y%m%d-%H%M%S")));
        // macOS: ffmpeg (AVFoundation) instead of pw-record.
        #[cfg(target_os = "macos")]
        {
            match macos::enregistrer_vocal(&fichier) {
                Ok(enfant) => self.vocal = Some(Vocal { enfant, fichier, debut: Instant::now() }),
                Err(e) => self.erreur = Some(format!("Micro : {e}")),
            }
            return;
        }
        match std::process::Command::new("pw-record")
            .args(["--channels", "1", "--rate", "48000"])
            .arg(&fichier)
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .spawn()
        {
            Ok(enfant) => self.vocal = Some(Vocal { enfant, fichier, debut: Instant::now() }),
            Err(e) => self.erreur = Some(format!("Micro : {e}")),
        }
    }

    pub(super) fn arreter_vocal(&mut self, envoyer: bool) {
        let Some(mut v) = self.vocal.take() else { return };
        // SIGINT: pw-record cleanly finishes its file.
        let _ = std::process::Command::new("kill").args(["-INT", &v.enfant.id().to_string()]).status();
        let _ = v.enfant.wait();
        if envoyer && v.debut.elapsed() >= Duration::from_millis(600) && v.fichier.is_file() {
            self.envoyer_fichier(v.fichier, Some("audio/ogg"));
        } else {
            let _ = std::fs::remove_file(&v.fichier);
        }
    }
}
