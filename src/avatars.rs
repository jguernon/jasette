//! Contact photos, initials and the profile menu.

use super::*;

macro_rules! image_assistant {
    ($nom:literal) => {{
        static IMAGE: LazyLock<Arc<gpui::Image>> = LazyLock::new(|| Arc::new(gpui::Image::from_bytes(
            gpui::ImageFormat::Png, include_bytes!(concat!("../assets/assistants/drawable-nodpi/", $nom, ".png")).to_vec()
        )));
        IMAGE.clone()
    }};
}

pub(super) fn logo_assistant(id: &str, taille: f32) -> Option<Div> {
    let image = match id {
        "y:assistant:muse" => image_assistant!("service_muse"),
        "y:assistant:grok-bot" => return Some(logo_ia(ia::Ia::Grok, taille)),
        "y:assistant:dots" => ia::Ia::ChatGpt.image(taille),
        _ => return None,
    };
    Some(logo_image(image, taille, false))
}

pub(super) fn visage_assistant(id: &str, taille: f32) -> Option<AnyElement> {
    let (image, fond) = match id {
        "y:assistant:muse" => (image_assistant!("visage_muse"), 0xf9f7f2),
        "y:assistant:grok-bot" => (image_assistant!("visage_grok"), 0xf1f2f5),
        "y:assistant:dots" => (image_assistant!("visage_dots"), 0x91b8f3),
        _ => return None,
    };
    let r = if retro::retro() { taille * 0.11 } else { taille };
    Some(div().flex_none().size(px(taille)).rounded(rayon(r)).overflow_hidden().bg(c(fond))
        .child(img(image).size_full().rounded(rayon(r)).object_fit(ObjectFit::Contain)).into_any_element())
}

impl Jasette {
    /// A conversation's avatar: its photo, otherwise (group) the mosaic of
    /// its members, otherwise the initials.
    pub(super) fn avatar_conv(&self, conv: &Conv, nom: &str, taille: f32) -> AnyElement {
        // Another assistant has no photo: its mark is the profile. The badge stays beside it.
        if let Some(i) = ia::Ia::de_conv(&conv.id).filter(|i| *i != ia::Ia::Claude) {
            return avatar_ia(i, taille);
        }
        // A channel without its own image takes its parent's icon (server…).
        let photo = self.photo_conv(conv).or_else(|| self.icone_parent(conv));
        if photo.is_none() && let Some(visage) = visage_assistant(&conv.id, taille) {
            return visage;
        }
        if conv.group
            && photo.is_none()
            && let Some(membres) = self.mosaiques.get(&conv.id)
        {
            return mosaique(membres, taille);
        }
        avatar(nom, &conv.color, conv.group, photo, taille)
    }

    /// The icon of a large space's parent (the parent's `avatar` event).
    fn icone_parent(&self, conv: &Conv) -> Option<&PathBuf> {
        if conv.parent.is_empty() {
            return None;
        }
        self.avatars.get(&format!("{}{}", service_de(&conv.id).prefixe(), conv.parent))
    }

    /// The photo shown for a conversation: the one picked by hand
    /// (card's pencil), otherwise that of its person's main
    /// conversation, otherwise its own.
    pub(super) fn photo_conv(&self, conv: &Conv) -> Option<&PathBuf> {
        self.photo_perso(conv)
            .or_else(|| self.principale_de(conv).and_then(|p| self.photo_propre(p)))
            .or_else(|| self.photo_propre(conv))
    }

    /// A conversation's own photo. Setting on: the phone contact's
    /// (Google one-to-one: same number; Messenger and Instagram, if chosen: same exact
    /// folded name), otherwise the service's. Groups keep theirs.
    pub(super) fn photo_propre(&self, conv: &Conv) -> Option<&PathBuf> {
        let service = self.avatars.get(&conv.id).or_else(|| {
            let autre = self.liens_sms.autre(&conv.id)?;
            self.avatars.get(autre).or_else(|| self.reglages.marques_cache.get(autre)?.avatar.as_ref().filter(|p| p.is_file()))
        });
        if conv.group || !self.reglages.photos_contacts {
            return service;
        }
        let contact = match service_de(&conv.id) {
            Service::GoogleMessages | Service::Sms => {
                let numero = if conv.number.is_empty() { conv.members.first().map(String::as_str).unwrap_or("") } else { &conv.number };
                cle_numero(numero).and_then(|k| self.photos_numeros.get(&k))
            }
            _ if self.reglages.photos_contacts_meta => {
                let nom = plier(conv.name.trim());
                if nom.is_empty() { None } else { self.photos_noms.get(&nom) }
            }
            _ => None,
        };
        contact.or(service)
    }

    /// The Google bridge's `contacts` list: both photo tables, rebuilt from scratch.
    pub(super) fn contacts_recus(&mut self, v: &Value) {
        let mut numeros = HashMap::new();
        // Folded name → the photo, or None if two different contacts share that name.
        let mut noms: HashMap<String, Option<Option<String>>> = HashMap::new();
        for x in v["items"].as_array().map(Vec::as_slice).unwrap_or_default() {
            let chemin = x.get("path").and_then(Value::as_str).filter(|p| !p.is_empty()).map(str::to_string);
            if let (Some(cle), Some(c)) = (x.get("id").and_then(Value::as_str).and_then(cle_numero), &chemin) {
                numeros.entry(cle).or_insert_with(|| c.clone());
            }
            let nom = plier(x.get("name").and_then(Value::as_str).unwrap_or_default().trim());
            if nom.is_empty() {
                continue;
            }
            // The same contact comes back once per number, with the same photo:
            // a different (or missing) photo means another contact.
            noms.entry(nom)
                .and_modify(|e| {
                    if e.as_ref().is_some_and(|p| *p != chemin) {
                        *e = None;
                    }
                })
                .or_insert(Some(chemin));
        }
        // Photos are squared only once per path.
        let mut carres: HashMap<String, PathBuf> = HashMap::new();
        let mut au_carre = |c: String| carres.entry(c.clone()).or_insert_with(|| carre(PathBuf::from(c))).clone();
        self.photos_numeros = numeros.into_iter().map(|(k, c)| (k, au_carre(c))).collect();
        // Each contact's name and number: the bridge for the person card.
        self.contacts_tel = v["items"]
            .as_array()
            .map(Vec::as_slice)
            .unwrap_or_default()
            .iter()
            .filter_map(|x| {
                let nom = x.get("name")?.as_str()?.trim();
                let num = personne::cle_tel(x.get("id")?.as_str()?)?;
                (!nom.is_empty()).then(|| (nom.to_string(), num))
            })
            .take(20_000)
            .collect();
        self.photos_noms = noms.into_iter().filter_map(|(k, e)| Some((k, au_carre(e??)))).collect();
    }

    fn photo_moi(&self) -> Option<PathBuf> {
        match self.reglages.avatar_source.as_str() {
            "google" => self.avatar_google.clone(),
            "fichier" => self.reglages.avatar_fichier.clone().filter(|p| p.is_file()),
            cle => SERVICES_META.into_iter().find(|s| s.cle() == cle).and_then(|s| self.meta(s).avatar.clone()),
        }
    }

    /// My avatar: the chosen photo, otherwise the initial on green.
    pub(super) fn mon_avatar(&self, initiale: &str, taille: f32) -> AnyElement {
        if let Some(photo) = self.photo_moi() {
            return avatar("", "", false, Some(&photo), taille);
        }
        if retro::retro() {
            return retro::cadre_avatar(taille, |t| {
                div()
                    .flex_none()
                    .size(px(t))
                    .rounded(rayon(t * 0.11))
                    .bg(fond_avatar(c(0x34d399), c(0x059669)))
                    .flex()
                    .items_center()
                    .justify_center()
                    .text_size(px(t * 0.42))
                    .text_color(blanc(1.))
                    .font_weight(FontWeight::BOLD)
                    .child(initiale.to_string())
                    .into_any_element()
            });
        }
        div()
            .flex_none()
            .size(px(taille))
            .rounded(rayon(taille))
            .bg(fond_avatar(c(0x34d399), c(0x059669)))
            .border_1()
            .border_color(ton(blanc(0.85), th().bord_avatar))
            .flex()
            .items_center()
            .justify_center()
            .text_color(blanc(1.))
            .font_weight(FontWeight::BOLD)
            .child(initiale.to_string())
            .into_any_element()
    }

    /// The « D'où vient mon avatar ? » (Where does my avatar come from?) menu.
    pub(super) fn menu_avatar_vue(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let actuel = if self.reglages.avatar_source.is_empty() { "initiale" } else { self.reglages.avatar_source.as_str() };
        let ligne = |id: &'static str, source: &'static str, titre: &'static str, detail: String, vignette: AnyElement, dispo: bool| {
            let choisi = actuel == source;
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(10.))
                .py(px(7.))
                .rounded(rayon(12.))
                .when(choisi, |d| d.bg(ton(blanc(0.9), th().menu_champ)))
                .when(dispo, |d| d.cursor_pointer().hover(|s| s.bg(ton(blanc(0.75), th().menu_champ))))
                .when(!dispo, |d| d.opacity(0.5))
                .child(vignette)
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .flex_1()
                        .min_w(px(0.))
                        .child(div().text_size(px(14.)).text_color(th().texte_fort).child(titre))
                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                )
                .when(choisi, |d| d.child(icone("check", 16., th().accent)))
        };
        let avec_badge = |photo: AnyElement, s: Service| {
            div()
                .relative()
                .flex_none()
                .child(photo)
                .child(div().absolute().right(px(-3.)).bottom(px(-3.)).child(badge_service(s, 15.)))
                .into_any_element()
        };
        let google_dispo = self.avatar_google.is_some();
        let fichier = self.reglages.avatar_fichier.clone().filter(|p| p.is_file());
        verre(0.94, 18.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .mx(px(4.))
            .mb(px(8.))
            .p(px(6.))
            .flex()
            .flex_col()
            .gap(px(2.))
            .child(
                ligne(
                    "av-google",
                    "google",
                    t("Avatar de Google Messages"),
                    if google_dispo { t("Votre fiche sur le téléphone").into() } else { t("Aucune photo trouvée").into() },
                    avec_badge(avatar("G", "", false, self.avatar_google.as_ref(), 34.), Service::GoogleMessages),
                    google_dispo,
                )
                .when(google_dispo, |d| {
                    d.on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "google".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    }))
                }),
            )
            .child(
                ligne(
                    "av-fb",
                    "messenger",
                    t("Avatar de Facebook"),
                    if self.messenger.avatar.is_some() {
                        self.messenger.nom.clone().unwrap_or_else(|| "Messenger".into())
                    } else {
                        t("Quand Messenger sera connecté").into()
                    },
                    avec_badge(avatar("F", "#0084ff", false, self.messenger.avatar.as_ref(), 34.), Service::Messenger),
                    self.messenger.avatar.is_some(),
                )
                .when(self.messenger.avatar.is_some(), |d| {
                    d.on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "messenger".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    }))
                }),
            )
            .when(self.instagram.avatar.is_some(), |d| {
                d.child(
                    ligne(
                        "av-ig",
                        "instagram",
                        t("Avatar d'Instagram"),
                        self.instagram.nom.clone().unwrap_or_else(|| "Instagram".into()),
                        avec_badge(avatar("I", "#d62976", false, self.instagram.avatar.as_ref(), 34.), Service::Instagram),
                        true,
                    )
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "instagram".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    })),
                )
            })
            // WhatsApp, Signal and X: only if they gave a photo.
            .children([Service::Threads, Service::WhatsApp, Service::Signal, Service::X, Service::Telegram, Service::Bluesky, Service::Discord, Service::Reddit, Service::LinkedIn, Service::Snapchat, Service::IMessage, Service::Slack, Service::GroupMe, Service::Irc, Service::Matrix, Service::Mastodon, Service::Xmpp, Service::Zulip].into_iter().filter(|s| self.meta(*s).avatar.is_some()).map(|svc| {
                let (id, titre, initiale, couleur) = match svc {
                    Service::Threads => ("av-threads", t("Avatar de Threads"), "T", "#000000"),
                    Service::WhatsApp => ("av-wa", t("Avatar de WhatsApp"), "W", "#25d366"),
                    Service::Signal => ("av-signal", t("Avatar de Signal"), "S", "#3a76f0"),
                    Service::Telegram => ("av-telegram", t("Avatar de Telegram"), "T", "#2aabee"),
                    Service::Bluesky => ("av-bluesky", t("Avatar de Bluesky"), "B", "#1185fe"),
                    Service::Discord => ("av-discord", t("Avatar de Discord"), "D", "#5865f2"),
                    Service::Reddit => ("av-reddit", t("Avatar de Reddit"), "R", "#ff4500"),
                    Service::TikTok => ("av-tiktok", t("Avatar de TikTok"), "T", "#010101"),
                    Service::LinkedIn => ("av-linkedin", t("Avatar de LinkedIn"), "L", "#0a66c2"),
                    Service::Snapchat => ("av-snapchat", t("Avatar de Snapchat"), "S", "#fffc00"),
                    Service::IMessage => ("av-imessage", t("Avatar d'iMessage"), "A", "#34c759"),
                    Service::Slack => ("av-slack", t("Avatar de Slack"), "S", "#4a154b"),
                    Service::GroupMe => ("av-groupme", t("Avatar de GroupMe"), "G", "#00aff0"),
                    Service::Irc => ("av-irc", t("Avatar de IRC"), "#", "#4e6e58"),
                    Service::Matrix => ("av-matrix", t("Avatar de Matrix"), "M", "#0dbd8b"),
                    Service::Mastodon => ("av-mastodon", t("Avatar de Mastodon"), "M", "#6364ff"),
                    Service::Xmpp => ("av-xmpp", t("Avatar de XMPP"), "X", "#1d63ed"),
                    Service::Zulip => ("av-zulip", t("Avatar de Zulip"), "Z", "#6492fe"),
                    _ => ("av-x", t("Avatar de X"), "X", "#000000"),
                };
                let compte = self.meta(svc);
                ligne(
                    id,
                    svc.cle(),
                    titre,
                    compte.nom.clone().unwrap_or_else(|| svc.court().into()),
                    avec_badge(avatar(initiale, couleur, false, compte.avatar.as_ref(), 34.), svc),
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    this.reglages.avatar_source = svc.cle().into();
                    this.reglages.garder();
                    this.menu_avatar = false;
                    cx.notify();
                }))
            }))
            .child(
                ligne(
                    "av-fichier",
                    "fichier",
                    t("Choisir une image…"),
                    fichier
                        .as_ref()
                        .and_then(|p| p.file_name())
                        .map(|n| n.to_string_lossy().to_string())
                        .unwrap_or_else(|| t("Une photo de votre ordinateur").into()),
                    match &fichier {
                        Some(p) => avatar("", "", false, Some(p), 34.),
                        None => div()
                            .size(px(34.))
                            .flex_none()
                            .rounded(rayon(34.))
                            .bg(ton(blanc(0.8), th().menu_champ))
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(icone("image", 16., th().texte))
                            .into_any_element(),
                    },
                    true,
                )
                .on_click(cx.listener(|this, _, _, cx| this.choisir_photo(cx))),
            )
            .child(
                ligne("av-initiale", "initiale", t("Initiale"), t("Sans photo").into(), self.initiale_seule(34.), true)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "initiale".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    })),
            )
    }

    fn initiale_seule(&self, taille: f32) -> AnyElement {
        div()
            .flex_none()
            .size(px(taille))
            .rounded(rayon(taille))
            .bg(fond_avatar(c(0x34d399), c(0x059669)))
            .flex()
            .items_center()
            .justify_center()
            .text_color(blanc(1.))
            .font_weight(FontWeight::BOLD)
            .child("J")
            .into_any_element()
    }

    fn choisir_photo(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            if let Ok(Ok(Some(chemins))) = choix.await
                && let Some(ch) = chemins.into_iter().next()
            {
                let _ = this.update(cx, |this, cx| {
                    this.reglages.avatar_fichier = Some(ch);
                    this.reglages.avatar_source = "fichier".into();
                    this.reglages.garder();
                    this.menu_avatar = false;
                    cx.notify();
                });
            }
        })
        .detach();
    }
}
