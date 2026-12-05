//! « Serveur hébergé » (hosted server): for people without an always-on
//! computer, a jasette-serveur of their own on Jasette's host
//! (hote/, https://hote.jasette.net), at `<prénom>1234-srv.jasette.net`.
//!
//! In Settings > Jasette server: first name and e-mail, the 6-digit code
//! received by e-mail, then the host creates the server and gives a first
//! pairing code with its verification code. The app checks that the server
//! it reaches shows that same verification code (the host vouches for it
//! over HTTPS), pairs, and goes through it as with a home server: the
//! services are then connected from here, as usual.
//!
//! The server's key (`cle_hebergee`, kept in the settings like the device
//! token) gives other pairing codes later: « Jumeler un autre appareil ».

use super::*;
use serde_json::json;

const HOTE: &str = "https://hote.jasette.net";

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// One call to the host: the answer, or its « erreur » (already translated by the host).
fn appel(chemin: &str, corps: Value) -> Result<Value, String> {
    let agent = ureq::AgentBuilder::new().timeout(std::time::Duration::from_secs(60)).build();
    let r = agent
        .post(&format!("{HOTE}{chemin}"))
        .set("X-Jasette", "1")
        .set("User-Agent", concat!("Jasette/", env!("CARGO_PKG_VERSION")))
        .set("Content-Type", "application/json")
        .send_string(&corps.to_string());
    let lire = |r: ureq::Response| {
        r.into_string().map_err(|e| e.to_string()).and_then(|t| serde_json::from_str::<Value>(&t).map_err(|e| e.to_string()))
    };
    match r {
        Ok(r) => lire(r),
        Err(ureq::Error::Status(_, r)) => {
            let v = lire(r).unwrap_or_default();
            Err(v.get("erreur").and_then(Value::as_str).unwrap_or(tr("Le serveur hébergé a refusé la demande.", "The host refused the request.")).to_string())
        }
        Err(_) => Err(tr("Impossible de joindre hote.jasette.net : vérifiez votre connexion.", "Can't reach hote.jasette.net: check your connection.").to_string()),
    }
}

fn champ(v: &Value, k: &str) -> String {
    v.get(k).and_then(Value::as_str).unwrap_or_default().to_string()
}

/// Pairs with the hosted server: only if it shows the verification code the host gave.
fn jumeler_heberge(adresse: &str, code: &str, verification: &str) -> Result<pont::ConfigServeur, String> {
    let v = pont::verifier_serveur(adresse, code)?;
    if v.code_verification != verification {
        return Err(tr(
            "Le serveur joint n'est pas celui que l'hôte a créé : jumelage annulé.",
            "The server reached is not the one the host created: pairing cancelled.",
        )
        .to_string());
    }
    pont::jumeler(adresse, code, &nom_machine(), &v.empreinte)
}

impl Jasette {
    /// Step 1: first name and e-mail → a code by e-mail.
    pub(crate) fn heberge_inscrire(&mut self, cx: &mut Context<Self>) {
        let prenom = self.heberge_prenom.read(cx).value().trim().to_string();
        let courriel = self.heberge_courriel.read(cx).value().trim().to_string();
        if prenom.is_empty() || !courriel.contains('@') {
            self.erreur = Some(tr("Entrez votre prénom et votre courriel.", "Enter your first name and e-mail.").into());
            return;
        }
        let langue = if anglais() { "en" } else { "fr" };
        self.tache_serveur(
            cx,
            move || appel("/api/inscrire", json!({"prenom": prenom, "courriel": courriel, "langue": langue})).map(|v| champ(&v, "demande")),
            |this, demande, _| this.heberge_demande = Some(demande).filter(|d| !d.is_empty()),
        );
    }

    /// Step 2: the e-mailed code → the server, then pairing with it.
    pub(crate) fn heberge_confirmer(&mut self, cx: &mut Context<Self>) {
        let Some(demande) = self.heberge_demande.clone() else { return };
        let code: String = self.heberge_code.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if code.len() != 6 {
            self.erreur = Some(tr("Entrez le code à 6 chiffres reçu par courriel.", "Enter the 6-digit code you received by e-mail.").into());
            return;
        }
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.tache_serveur(
            cx,
            move || {
                let v = appel("/api/verifier", json!({"demande": demande, "code": code}))?;
                let (adresse, cle) = (champ(&v, "adresse"), champ(&v, "cle"));
                let (jumelage, verification) = (champ(&v, "jumelage"), champ(&v, "verification"));
                if adresse.is_empty() || cle.is_empty() || jumelage.len() != 6 {
                    return Err(tr("Réponse inattendue de l'hôte.", "Unexpected answer from the host.").to_string());
                }
                // The new server starts: a few tries while it opens.
                let mut essai = 0;
                let cfg = loop {
                    match jumeler_heberge(&adresse, &jumelage, &verification) {
                        Ok(cfg) => break cfg,
                        Err(e) if essai >= 10 || e.contains("annulé") || e.contains("cancelled") => return Err(e),
                        Err(_) => {
                            essai += 1;
                            std::thread::sleep(std::time::Duration::from_secs(2));
                        }
                    }
                };
                if etait_serveur {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                }
                Ok((cfg, cle, adresse))
            },
            |this, r, _| this.heberge_brancher(r),
        );
    }

    /// Paired with the hosted server: client mode, key and address kept.
    fn heberge_brancher(&mut self, (cfg, cle, adresse): (pont::ConfigServeur, String, String)) {
        self.reglages.serveur = Some(cfg);
        self.reglages.mode_serveur = "client".into();
        self.reglages.cle_hebergee = Some(cle);
        self.reglages.adresse_hebergee = Some(adresse);
        self.heberge_choisi = false;
        self.heberge_demande = None;
        self.heberge_deja = false;
        self.choix_client = false;
        self.reglages.garder();
        self.rebrancher();
    }

    /// Through the hosted server now (its key, and the paired address is its own).
    pub(crate) fn sur_heberge(&self) -> bool {
        let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.as_str());
        self.reglages.cle_hebergee.is_some() && adresse.is_some() && adresse == self.reglages.adresse_hebergee.as_deref()
    }

    /// « J'ai déjà un serveur hébergé »: its address and key → a pairing code
    /// from the host → pairing, as at creation.
    pub(crate) fn heberge_rebrancher(&mut self, cx: &mut Context<Self>) {
        let mut adresse = self.heberge_adresse.read(cx).value().trim().to_lowercase();
        let cle = self.heberge_cle.read(cx).value().trim().to_string();
        if !adresse.is_empty() && !adresse.contains('.') {
            adresse = format!("{adresse}.jasette.net");
        }
        if !adresse.ends_with("-srv.jasette.net") || cle.is_empty() {
            self.erreur = Some(tr(
                "Entrez l'adresse (ex. bob1234-srv.jasette.net) et la clé de votre serveur.",
                "Enter your server's address (e.g. bob1234-srv.jasette.net) and key.",
            )
            .into());
            return;
        }
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.tache_serveur(
            cx,
            move || {
                let v = appel("/api/jumelage", json!({"adresse": adresse, "cle": cle}))?;
                let cfg = jumeler_heberge(&adresse, &champ(&v, "jumelage"), &champ(&v, "verification"))?;
                if etait_serveur {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                }
                Ok((cfg, cle, adresse))
            },
            |this, r, _| this.heberge_brancher(r),
        );
    }

    /// « Jumeler un autre appareil »: a pairing code from the host, with the key.
    pub(crate) fn heberge_code_appareil(&mut self, cx: &mut Context<Self>) {
        let (Some(cfg), Some(cle)) = (self.reglages.serveur.clone(), self.reglages.cle_hebergee.clone()) else { return };
        self.tache_serveur(
            cx,
            move || {
                let v = appel("/api/jumelage", json!({"adresse": cfg.adresse, "cle": cle}))?;
                Ok((champ(&v, "jumelage"), champ(&v, "verification")))
            },
            |this, c, _| this.heberge_jumelage = Some(c),
        );
    }

    /// Settings: the hosted server form (sign-up, then the e-mailed code).
    pub(crate) fn heberge_formulaire(&self, cx: &mut Context<Self>) -> Div {
        let champ_rond_de = |e: &Entity<InputState>| champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        let texte = |s: &'static str| div().text_size(px(13.)).text_color(th().texte).child(s);
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.));
        if self.heberge_deja {
            return boite
                .child(texte(tr(
                    "L'adresse de votre serveur et sa clé (dans le courriel de bienvenue, ou dans Serveur Jasette sur un appareil déjà branché) :",
                    "Your server's address and its key (in the welcome e-mail, or in Jasette server on a device already connected):",
                )))
                .child(champ_rond_de(&self.heberge_adresse))
                .child(champ_rond_de(&self.heberge_cle))
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .gap(px(10.))
                        .child(
                            bouton_texte("heb-rebrancher", tr("Me brancher", "Connect"), ACCENT)
                                .when(!self.serveur_occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.heberge_rebrancher(cx)))),
                        )
                        .child(bouton_texte("heb-deja-retour", tr("Retour", "Back"), DANGER).on_click(cx.listener(|this, _, _, cx| {
                            this.heberge_deja = false;
                            cx.notify();
                        }))),
                );
        }
        if self.heberge_demande.is_none() {
            boite = boite
                .child(texte(tr(
                    "Pas d'ordinateur allumé en tout temps ? Jasette vous prête un serveur : vos services restent branchés même quand vos appareils sont fermés. Vous les connectez ensuite d'ici, comme d'habitude.",
                    "No computer that's always on? Jasette lends you a server: your services stay connected even when your devices are off. You then connect them from here, as usual.",
                )))
                .child(champ_rond_de(&self.heberge_prenom))
                .child(champ_rond_de(&self.heberge_courriel))
                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(tr(
                    "Votre adresse sera prénom + 4 chiffres, par exemple bob1234-srv.jasette.net.",
                    "Your address will be your first name + 4 digits, e.g. bob1234-srv.jasette.net.",
                )))
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(14.))
                        .child(
                            bouton_texte("heb-inscrire", tr("Recevoir mon code", "Get my code"), ACCENT)
                                .when(!self.serveur_occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.heberge_inscrire(cx)))),
                        )
                        .child(
                            div()
                                .id("heb-deja")
                                .text_size(px(13.))
                                .text_color(th().accent)
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.7))
                                .child(tr("J'ai déjà un serveur hébergé", "I already have a hosted server"))
                                .on_click(cx.listener(|this, _, window, cx| {
                                    this.heberge_deja = true;
                                    this.erreur = None;
                                    // Known here: filled in.
                                    let (a, k) = (this.reglages.adresse_hebergee.clone(), this.reglages.cle_hebergee.clone());
                                    if let (Some(a), Some(k)) = (a, k) {
                                        this.heberge_adresse.update(cx, |s, cx| s.set_value(a, window, cx));
                                        this.heberge_cle.update(cx, |s, cx| s.set_value(k, window, cx));
                                    }
                                    cx.notify();
                                })),
                        ),
                );
        } else {
            boite = boite
                .child(texte(tr(
                    "Un code à 6 chiffres vient de partir à votre courriel (valable 30 minutes).",
                    "A 6-digit code was just sent to your e-mail (valid for 30 minutes).",
                )))
                .child(champ_rond_de(&self.heberge_code))
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .gap(px(10.))
                        .child(
                            bouton_texte("heb-creer", tr("Créer mon serveur", "Create my server"), ACCENT)
                                .when(!self.serveur_occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.heberge_confirmer(cx)))),
                        )
                        .child(bouton_texte("heb-retour", tr("Recommencer", "Start over"), DANGER).on_click(cx.listener(|this, _, _, cx| {
                            this.heberge_demande = None;
                            cx.notify();
                        }))),
                );
        }
        boite
    }

    /// Client mode on a hosted server: its key, and another device's pairing code.
    pub(crate) fn heberge_appareils(&self, cx: &mut Context<Self>) -> Option<Div> {
        if !self.sur_heberge() {
            return None;
        }
        let cle = self.reglages.cle_hebergee.clone()?;
        let pale = |s: String| div().text_size(px(12.)).text_color(th().texte_pale).child(s);
        let fait = self.copie.as_deref() == Some(cle.as_str());
        let c2 = cle.clone();
        let mut d = div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .pt(px(10.))
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(8.))
                    .pb(px(6.))
                    .child(div().text_size(px(13.)).text_color(th().texte).child(tr(
                        "Connectez maintenant vos services (Messenger, WhatsApp, Signal…) dans Réglages → Comptes : ils resteront branchés sur ce serveur.",
                        "Now connect your services (Messenger, WhatsApp, Signal…) in Settings → Accounts: they'll stay connected on this server.",
                    )))
                    .child(div().flex().flex_row().child(bouton_texte("heb-comptes", tr("Connecter mes services", "Connect my services"), ACCENT).on_click(
                        cx.listener(|this, _, _, cx| {
                            this.section = Some(Section::Comptes);
                            this.ajout_compte = false;
                            this.ajout_service = None;
                            cx.notify();
                        }),
                    ))),
            )
            .child(pale(tr("Clé du serveur (gardez-la comme un mot de passe) :", "Server key (keep it like a password):").into()))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(div().text_size(px(13.)).text_color(th().texte_fort).child(cle))
                    .child(
                        div()
                            .id("heb-copier-cle")
                            .flex()
                            .items_center()
                            .gap(px(4.))
                            .px(px(8.))
                            .py(px(3.))
                            .rounded(rayon(8.))
                            .cursor_pointer()
                            .hover(|s| s.bg(th().survol))
                            .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                            .child(div().text_size(px(12.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                            .on_click(cx.listener(move |this, _, _, cx| {
                                cx.write_to_clipboard(gpui::ClipboardItem::new_string(c2.clone()));
                                this.copie = Some(c2.clone());
                                cx.notify();
                            })),
                    ),
            );
        if let Some((code, verif)) = &self.heberge_jumelage {
            d = d
                .child(pale(tr("Sur l'autre appareil : « Utiliser mon serveur Jasette », cette adresse et ce code :", "On the other device: « Use my Jasette server », this address and this code:").into()))
                .child(div().text_size(px(28.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(format!("{} {}", &code[..3.min(code.len())], &code[3.min(code.len())..])))
                .child(pale(format!("{} {} {}", tr("Il doit afficher la vérification", "It must show the verification"), verif, tr("(10 minutes, un seul appareil).", "(10 minutes, one device)."))));
        } else {
            d = d.child(div().flex().flex_row().child(
                bouton_texte("heb-appareil", tr("Jumeler un autre appareil", "Pair another device"), ACCENT)
                    .when(!self.serveur_occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.heberge_code_appareil(cx)))),
            ));
        }
        Some(d)
    }
}
