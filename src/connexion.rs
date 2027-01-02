//! Adding a service and displaying login forms.

use super::*;

impl Jasette {
    pub(super) fn bouton_principal(id: &'static str, texte: &'static str) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .flex()
            .items_center()
            .justify_center()
            .px(px(26.))
            .py(px(11.))
            .rounded(rayon(999.))
            .bg(degrade_accent())
            .text_color(blanc(1.))
            .font_weight(FontWeight::SEMIBOLD)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .hover(|s| s.opacity(0.92))
            .child(texte)
    }

    /// The card of the add screens (same look as the welcome screen), scrolling if
    /// the window is short.
    fn carte_ajout(id: &'static str, carte: Div) -> AnyElement {
        div()
            .id(id)
            .size_full()
            .overflow_y_scroll()
            .child(div().flex().flex_col().items_center().py(px(24.)).child(carte))
            .into_any_element()
    }

    fn carte_ajout_vide() -> Div {
        verre(0.62, 28.)
            .when(th().sombre, |d| d.bg(th().liste).rounded(rayon(16.)))
            .shadow(ombre_verre())
            .w(px(460.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(14.))
            .px(px(40.))
            .py(px(34.))
    }

    /// « Ajouter un compte » when Google is already connected: the other
    /// services not connected yet.
    pub(super) fn ecran_choix_service(&self, cx: &mut Context<Self>) -> AnyElement {
        let mut carte = Self::carte_ajout_vide()
            .child(div().text_size(px(22.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(t("Ajouter un compte")));
        let libres: Vec<Service> = self.services_presents().into_iter().filter(|s| !self.meta(*s).deja_connu(*s)).collect();
        if libres.is_empty() {
            carte = carte.child(div().text_center().text_color(th().texte).child(t("Tous vos services sont déjà connectés.")));
        }
        for svc in libres {
            let id = match svc {
                Service::Messenger => "choix-messenger",
                Service::Instagram => "choix-instagram",
                Service::Threads => "choix-threads",
                Service::WhatsApp => "choix-whatsapp",
                Service::Signal => "choix-signal",
                Service::Telegram => "choix-telegram",
                Service::Bluesky => "choix-bluesky",
                Service::Discord => "choix-discord",
                Service::Reddit => "choix-reddit",
                Service::TikTok => "choix-tiktok",
                Service::LinkedIn => "choix-linkedin",
                Service::Snapchat => "choix-snapchat",
                Service::Sms => "choix-sms",
                Service::IMessage => "choix-imessage",
                Service::Slack => "choix-slack",
                Service::GroupMe => "choix-groupme",
                Service::Irc => "choix-irc",
                Service::Matrix => "choix-matrix",
                Service::Mastodon => "choix-mastodon",
                Service::Xmpp => "choix-xmpp",
                Service::Zulip => "choix-zulip",
                _ => "choix-x",
            };
            carte = carte.child(
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(10.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(logo(svc, 34.))
                    .child(div().flex_1().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(svc.nom()))
                    .child(icone("chevron-right", 18., th().texte_pale))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ajout_compte = false;
                        this.connecter_meta(svc);
                        cx.notify();
                    })),
            );
        }
        carte = carte.child(lien_retour("choix-retour").on_click(cx.listener(|this, _, _, cx| {
            this.ajout_compte = false;
            this.erreur = None;
            cx.notify();
        })));
        if let Some(e) = &self.erreur {
            carte = carte.child(boite_erreur(e.clone()));
        }
        Self::carte_ajout("choix-defile", carte)
    }

    /// Pairing WhatsApp (QR, or code by phone number), Signal (QR) or
    /// X (x.com window, then X Chat code).
    pub(super) fn ecran_ajout_service(&self, cx: &mut Context<Self>) -> AnyElement {
        let svc = self.ajout_service.unwrap_or(Service::WhatsApp);
        let compte = self.meta(svc);
        let texte = |s: String| div().text_center().text_size(px(13.)).text_color(th().texte).child(s);
        let attente = |s: &'static str| div().mt(px(10.)).text_color(th().texte).child(t(s));
        let mut carte = Self::carte_ajout_vide()
            .child(logo(svc, 52.))
            .child(
                div()
                    .text_size(px(22.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .child(format!("{} {}", t("Connecter"), svc.court())),
            );
        let qr = |q: &qrcode::QrCode| div().mt(px(4.)).p(px(14.)).rounded(rayon(20.)).bg(blanc(1.)).child(dessiner_qr(q));
        match svc {
            Service::WhatsApp => {
                carte = carte.child(texte(t("Sur votre téléphone : WhatsApp → Appareils connectés → Connecter un appareil, puis scannez ce code.").into()));
                if let Some(code) = &compte.code {
                    // The 8-character code, large, with a Copy button.
                    let fait = self.copie.as_deref() == Some(code.as_str());
                    let v = code.clone();
                    carte = carte
                        .child(
                            div()
                                .mt(px(6.))
                                .px(px(22.))
                                .py(px(12.))
                                .rounded(rayon(16.))
                                .bg(ton(blanc(0.85), th().surface))
                                .text_size(px(36.))
                                .font_weight(FontWeight::BOLD)
                                .text_color(th().texte_fort)
                                .child(code.clone()),
                        )
                        .child(
                            div()
                                .id("copier-code-wa")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(4.))
                                .px(px(10.))
                                .py(px(4.))
                                .rounded(rayon(8.))
                                .cursor_pointer()
                                .hover(|s| s.bg(th().survol))
                                .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                                .child(div().text_size(px(13.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                                    this.copie = Some(v.clone());
                                    cx.notify();
                                })),
                        )
                        .child(texte(
                            t("Sur le téléphone, dans « Connecter un appareil », touchez « Associer avec un numéro de téléphone à la place » et tapez ce code.").into(),
                        ));
                } else if let Some(q) = &compte.qr {
                    carte = carte.child(qr(q));
                } else if compte.etat == Etat::Connexion {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte.child(attente("Préparation du code QR…"));
                }
                // « Associer avec un numéro de téléphone »: the number, then a code.
                carte = carte
                    .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                    .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Associer avec un numéro de téléphone")))
                    .child(
                        div()
                            .w_full()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(
                                champ_surface()
                                    .flex_1()
                                    .pl(px(14.))
                                    .pr(px(6.))
                                    .py(px(1.))
                                    .child(Input::new(&self.telephone_wa).appearance(false)),
                            )
                            .child(bouton_texte("wa-code", t("Recevoir un code"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                                this.associer_par_numero(cx);
                                cx.notify();
                            }))),
                    );
            }
            Service::Signal => {
                carte = carte.child(texte(t("Sur votre téléphone : Signal → Paramètres → Appareils liés → +, puis scannez ce code.").into()));
                if let Some(q) = &compte.qr {
                    carte = carte.child(qr(q));
                } else if compte.etat == Etat::Connexion {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte.child(attente("Préparation du code QR…"));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Les anciens messages ne sont pas récupérés : seuls ceux reçus après la liaison s'affichent.")),
                );
            }
            Service::Bluesky => {
                let champ = |e: &Entity<InputState>| champ_surface().w_full().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages privés Bluesky. Il lui faut un mot de passe d'app qui a accès aux messages : dans Bluesky, Réglages → Confidentialité et sécurité → Mots de passe d'app → Ajouter, en cochant « Autoriser l'accès à vos messages privés ». Votre vrai mot de passe n'est jamais demandé.").into()))
                        .child(
                            div()
                                .id("bs-motsdepasse")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(4.))
                                .text_size(px(13.))
                                .text_color(th().accent)
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.7))
                                .child(icone("external-link", 14., th().accent))
                                .child(t("Ouvrir les mots de passe d'app"))
                                .on_click(|_, _, _| ouvrir_adresse("https://bsky.app/settings/app-passwords")),
                        )
                        .child(champ(&self.ident_bs))
                        .child(champ(&self.mdp_bs))
                        .child(Self::bouton_principal("bs-connecter", t("Se connecter")).on_click(cx.listener(|this, _, window, cx| {
                            this.bs_connecter(window, cx);
                            cx.notify();
                        })));
                }
            }
            Service::Discord => {
                let champ = |e: &Entity<InputState>| champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                if let Some(nom) = &self.qr_lu_dc {
                    // Read by the phone: Discord asks to confirm there.
                    let qui = if nom.is_empty() { String::new() } else { format!(" ({nom})") };
                    carte = carte.child(texte(format!("{}{qui}", t("Code lu. Confirmez la connexion sur votre téléphone, dans Discord."))));
                } else if let Some(q) = &compte.qr {
                    carte = carte
                        .child(texte(t("Sur votre téléphone : Discord → Paramètres → Scanner le code QR, puis scannez ce code.").into()))
                        .child(qr(q));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Un instant…"));
                } else {
                    carte = carte
                        .child(texte(t("Scannez le code QR avec Discord sur votre téléphone, puis confirmez. Aucune adresse de serveur à saisir. Retrouvez vos messages privés dans Conversations et les salons accessibles dans Groupes.").into()))
                        .child(Self::bouton_principal("dc-qr", t("Se connecter avec un code QR")).on_click(cx.listener(|this, _, _, cx| {
                            this.dc_qr();
                            cx.notify();
                        })))
                        .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                        .child(texte(t("Option avancée pour un jeton de session déjà disponible. Discord ne fournit pas de jeton personnel dans ses réglages. Ce secret donne accès au compte. Ne le partagez jamais. Les jetons de bot ne sont pas compatibles.").into()))
                        .child(
                            div().w_full().flex().flex_row().items_center().gap(px(8.)).child(champ(&self.jeton_dc)).child(
                                bouton_texte("dc-jeton", t("Se connecter"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                    this.dc_connecter_jeton(window, cx);
                                    cx.notify();
                                })),
                            ),
                        );
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Discord n'autorise pas officiellement les clients tiers : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions.")),
                );
                if compte.qr.is_some() || self.qr_lu_dc.is_some() {
                    carte = carte.child(
                        div()
                            .id("dc-recommencer")
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                // A new « pair » replaces the previous one.
                                this.dc_qr();
                                cx.notify();
                            }))
                            .child(t("Recommencer")),
                    );
                }
            }
            Service::Telegram => {
                let champ = |e: &Entity<InputState>| champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                let rangee = || div().w_full().flex().flex_row().items_center().gap(px(8.));
                if self.api_tg != Some(true) {
                    carte = carte.child(self.bloc_api_telegram(cx).px(px(0.)));
                } else if self.etape_tg.as_deref() == Some("code") {
                    carte = carte.child(texte(t("Entrez le code que Telegram vient d'envoyer dans l'app Telegram (sur votre téléphone ou un autre appareil connecté), ou par SMS.").into())).child(
                        rangee().child(champ(&self.code_tg)).child(bouton_texte("tg-code", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                            this.tg_envoyer_code(window, cx);
                            cx.notify();
                        }))),
                    );
                } else if self.etape_tg.as_deref() == Some("password") {
                    carte = carte.child(texte(t("Ce compte est protégé par un mot de passe (vérification en deux étapes). Entrez-le pour continuer.").into()));
                    if let Some(h) = &self.indice_tg {
                        carte = carte.child(texte(format!("{} {h}", t("Indice :"))));
                    }
                    carte = carte.child(rangee().child(champ(&self.mdp_tg)).child(bouton_texte("tg-mdp", t("Continuer"), ACCENT).on_click(cx.listener(
                        |this, _, window, cx| {
                            this.tg_envoyer_mdp(window, cx);
                            cx.notify();
                        },
                    ))));
                } else if let Some(q) = &compte.qr {
                    carte = carte
                        .child(texte(t("Sur votre téléphone : Telegram → Paramètres → Appareils → Connecter un appareil, puis scannez ce code.").into()))
                        .child(qr(q));
                } else if self.etape_tg.is_some() || matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Un instant…"));
                } else {
                    carte = carte
                        .child(texte(t("Entrez votre numéro Telegram, avec l'indicatif du pays : Telegram vous enverra un code.").into()))
                        .child(rangee().child(champ(&self.telephone_tg)).child(bouton_texte("tg-numero", t("Recevoir un code"), ACCENT).on_click(
                            cx.listener(|this, _, _, cx| {
                                this.tg_envoyer_numero(cx);
                                cx.notify();
                            }),
                        )))
                        .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                        .child(texte(t("Plus simple : connectez-vous avec un code QR, à scanner sur le téléphone (Paramètres → Appareils → Connecter un appareil).").into()))
                        .child(Self::bouton_principal("tg-qr", t("Se connecter avec un code QR")).on_click(cx.listener(|this, _, _, cx| {
                            this.tg_qr();
                            cx.notify();
                        })));
                }
                // Back to the choice (number or QR), or a new QR code.
                if self.api_tg == Some(true) && (self.etape_tg.is_some() || compte.qr.is_some()) {
                    carte = carte.child(
                        div()
                            .id("tg-recommencer")
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.connecter_meta(Service::Telegram);
                                cx.notify();
                            }))
                            .child(t("Recommencer")),
                    );
                }
            }
            Service::Reddit => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre reddit.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion au chat de Reddit…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages du chat de Reddit (conversations, groupes, chats de subreddit). Connectez-vous à reddit.com dans la fenêtre qui s'ouvre : captcha et double authentification s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("rd-fenetre", t("Se connecter à reddit.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::Reddit);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Reddit n'a pas d'API officielle pour le chat : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions.")),
                );
            }
            Service::Sms => {
                carte = carte.child(texte(t("Sur Android, choisissez Jasette comme appli SMS par défaut, puis activez le relais SMS dans les comptes du même serveur.").into()));
            }
            Service::IMessage => {
                carte = carte.child(texte(t("iMessage passe par le serveur Jasette de votre Mac : ouvrez Messages sur ce Mac et connectez-vous avec votre identifiant Apple. Rien à faire ici.").into()));
            }
            Service::Threads => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre threads.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie Threads…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages privés Threads (conversations, groupes, demandes de message). Connectez-vous à threads.com dans la fenêtre qui s'ouvre, avec votre compte Instagram : codes et vérifications s'y font comme d'habitude. Le service Instagram de Jasette reste à part.").into()))
                        .child(Self::bouton_principal("th-fenetre", t("Se connecter à threads.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::Threads);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Threads n'a pas d'API officielle pour les messages : Meta peut limiter ou bloquer le compte, et le compte Instagram lié. Jasette va lentement et n'agit que sur vos actions. À vos risques.")),
                );
            }
            Service::TikTok => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre tiktok.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie TikTok…"));
                } else {
                    carte = carte
                        .child(texte(t("Expérimental : Jasette lit et envoie vos messages privés TikTok (texte, réponses, photos, réactions). Connectez-vous à tiktok.com dans la fenêtre qui s'ouvre : code QR, captcha et vérifications s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("tt-fenetre", t("Se connecter à tiktok.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::TikTok);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À vos risques.")),
                );
            }
            Service::LinkedIn => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre linkedin.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie LinkedIn…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages LinkedIn (conversations, groupes, demandes de message). Connectez-vous à linkedin.com dans la fenêtre qui s'ouvre : captcha et vérifications s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("li-fenetre", t("Se connecter à linkedin.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::LinkedIn);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("LinkedIn surveille l'automatisation : Jasette va lentement et n'agit que sur vos actions. À vos risques.")),
                );
            }
            s if s.ouvert() => {
                carte = self.ouverts_ecran(s, carte, cx);
            }
            Service::Snapchat => {
                carte = self.snap_ecran(carte, cx);
            }
            _ => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre x.com…"));
                } else if self.cookies_x.is_some() {
                    // Logged in to x.com: the X Chat passcode, a single try.
                    carte = carte
                        .child(texte(t("Entrez le code d'accès X Chat (4 chiffres), celui choisi dans X Chat. Il sert une seule fois à récupérer vos clés.").into()))
                        .child(
                            div()
                                .w_full()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(8.))
                                .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.code_x).appearance(false)))
                                .child(bouton_texte("x-continuer", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                    this.envoyer_code_x(window, cx);
                                    cx.notify();
                                }))),
                        )
                        .child(
                            div()
                                .px(px(14.))
                                .py(px(8.))
                                .rounded(rayon(14.))
                                .bg(alpha(c(AVERTI), 0.12))
                                .text_size(px(13.))
                                .text_color(th().texte_fort)
                                .child(t("X verrouille X Chat après quelques codes faux.")),
                        );
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à X…"));
                } else {
                    carte = carte
                        .child(texte(t("Connectez-vous à x.com dans la fenêtre qui s'ouvre. Jasette vous demandera ensuite votre code X Chat.").into()))
                        .child(Self::bouton_principal("x-fenetre", t("Se connecter à x.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::X);
                            cx.notify();
                        })));
                }
            }
        }
        // WhatsApp and Signal: a new code if the previous one expired.
        if matches!(svc, Service::WhatsApp | Service::Signal) && compte.etat != Etat::Connexion {
            carte = carte.child(
                div()
                    .id("ajout-recommencer")
                    .text_size(px(13.))
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.connecter_meta(svc);
                        cx.notify();
                    }))
                    .child(t("Nouveau code QR")),
            );
        }
        carte = carte.child(lien_retour("ajout-retour").on_click(cx.listener(|this, _, _, cx| {
            if let Some(svc) = this.ajout_service { this.cibles_connexion.remove(&svc); }
            this.ajout_service = None;
            this.cookies_x = None;
            this.erreur = None;
            this.etape_tg = None;
            cx.notify();
        })));
        if let Some(e) = &self.erreur {
            carte = carte.child(boite_erreur(e.clone()));
        }
        Self::carte_ajout("ajout-defile", carte)
    }

    pub(super) fn ecran_connexion(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let mut carte = verre(0.62, 28.)
            .when(th().sombre, |d| d.bg(th().liste).rounded(rayon(16.)))
            .shadow(ombre_verre())
            .w(px(460.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(14.))
            .px(px(40.))
            .py(px(38.))
            .child(
                img(icone_app_grande())
                .size(px(84.)),
            )
            .child(div().text_size(px(26.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child("Jasette"))
            .child(
                div()
                    .text_center()
                    .text_color(th().texte)
                    .child(t("Google Messages, Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok et LinkedIn au même endroit.")),
            );

        if let Some(emoji) = &self.emoji {
            carte = carte
                .child(
                    div()
                        .mt(px(10.))
                        .size(px(150.))
                        .rounded(rayon(36.))
                        .bg(ton(blanc(0.85), th().surface))
                        .border_1()
                        .border_color(ton(blanc(1.), th().surface_bord))
                        .shadow(ombre_flottante())
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_size(px(84.))
                        .font_family(POLICE_EMOJI)
                        .child(emoji.clone()),
                )
                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Touchez cet emoji sur votre téléphone")))
                .child(
                    div()
                        .text_center()
                        .text_size(px(13.))
                        .text_color(th().texte)
                        .child(t("Google Messages vous montre quelques emojis : choisissez le même.")),
                );
        } else if matches!(self.etat, Etat::Association) || self.connexion_ouverte {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(if self.connexion_ouverte {
                t("Connectez-vous dans la fenêtre Google…")
            } else {
                t("Demande envoyée au téléphone…")
            }));
        } else if let Some(qr) = &self.qr {
            carte = carte
                .child(div().mt(px(6.)).p(px(14.)).rounded(rayon(20.)).bg(blanc(1.)).child(dessiner_qr(qr)))
                .child(
                    div()
                        .text_center()
                        .text_size(px(13.))
                        .text_color(th().texte)
                        .child("Google Messages > Association d'appareils > Scanner le code QR"),
                );
        } else if let Some(svc) = SERVICES_META.into_iter().find(|s| self.meta(*s).connexion_ouverte) {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(match svc {
                Service::Instagram => t("Connectez-vous dans la fenêtre Instagram…"),
                Service::X => t("Connectez-vous dans la fenêtre x.com…"),
                Service::Reddit => t("Connectez-vous dans la fenêtre reddit.com…"),
                Service::TikTok => t("Connectez-vous dans la fenêtre tiktok.com…"),
                Service::LinkedIn => t("Connectez-vous dans la fenêtre linkedin.com…"),
                Service::Threads => t("Connectez-vous dans la fenêtre threads.com…"),
                Service::Snapchat => ouverts::tr("Connectez-vous dans la fenêtre web.snapchat.com…", "Sign in in the web.snapchat.com window…"),
                s if s.ouvert() => ouverts::tr("Connectez-vous dans la fenêtre de connexion…", "Sign in in the login window…"),
                _ => t("Connectez-vous dans la fenêtre Facebook…"),
            }));
        } else if self.serveur_occupe {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(t("Un instant…")));
        } else if self.reglages.mode_serveur.is_empty() && !self.accueil_autonome {
            // First: how this device uses Jasette.
            let mode = |id: &'static str, ic: &'static str, titre: &'static str, detail: &'static str| {
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(11.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(icone(ic, 24., th().accent))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t(titre)))
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(detail))),
                    )
                    .child(icone("chevron-right", 18., th().texte_pale))
            };
            carte = carte
                .child(div().mt(px(6.)).text_size(px(13.)).text_color(th().texte_pale).child(t("Comment utiliser Jasette ici ?")))
                .child(
                    mode("mode-autonome", "laptop", "Autonome", "Cet appareil se connecte lui-même à vos services.").on_click(
                        cx.listener(|this, _, _, cx| {
                            this.accueil_autonome = true;
                            cx.notify();
                        }),
                    ),
                )
                .child(
                    mode(
                        "mode-serveur",
                        "server",
                        "Serveur",
                        "Cette machine garde les sessions, même Jasette fermée. Vos autres appareils s'y branchent.",
                    )
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.devenir_serveur(cx);
                        cx.notify();
                    })),
                )
                .child(
                    mode("mode-client", "monitor", "Client", "Se brancher à votre serveur Jasette : rien à connecter ici.").on_click(
                        cx.listener(|this, _, _, cx| {
                            this.choix_client = true;
                            this.section = Some(Section::Serveur);
                            cx.notify();
                        }),
                    ),
                );
        } else if !self.accueil_google {
            // The choice of the first service: none is required.
            let service = |id: &'static str, svc: Service| {
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(10.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(logo(svc, 34.))
                    .child(div().flex_1().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(svc.nom()))
                    .child(icone("chevron-right", 18., th().texte_pale))
            };
            carte = carte
                .child(div().mt(px(6.)).text_size(px(13.)).text_color(th().texte_pale).child(t("Connectez un premier service :")))
                .child(service("accueil-google", Service::GoogleMessages).on_click(cx.listener(|this, _, _, cx| {
                    this.accueil_google = true;
                    cx.notify();
                })))
                .child(service("accueil-messenger", Service::Messenger).on_click(cx.listener(|this, _, _, cx| {
                    this.connecter_meta(Service::Messenger);
                    cx.notify();
                })))
                .child(service("accueil-instagram", Service::Instagram).on_click(cx.listener(|this, _, _, cx| {
                    this.connecter_meta(Service::Instagram);
                    cx.notify();
                })))
                // WhatsApp, Signal and X: only if their bridge is there.
                .children(self.services_presents().into_iter().filter(|s| s.facultatif()).map(|svc| {
                    let id = match svc {
                        Service::Threads => "accueil-threads",
                        Service::WhatsApp => "accueil-whatsapp",
                        Service::Signal => "accueil-signal",
                        Service::Telegram => "accueil-telegram",
                        Service::Bluesky => "accueil-bluesky",
                        Service::Discord => "accueil-discord",
                        Service::Reddit => "accueil-reddit",
                        Service::TikTok => "accueil-tiktok",
                        Service::LinkedIn => "accueil-linkedin",
                        Service::Snapchat => "accueil-snapchat",
                        Service::Sms => "accueil-sms",
                        Service::IMessage => "accueil-imessage",
                        Service::Slack => "accueil-slack",
                        Service::GroupMe => "accueil-groupme",
                        Service::Irc => "accueil-irc",
                        Service::Matrix => "accueil-matrix",
                        Service::Mastodon => "accueil-mastodon",
                        Service::Xmpp => "accueil-xmpp",
                        Service::Zulip => "accueil-zulip",
                        _ => "accueil-x",
                    };
                    service(id, svc).on_click(cx.listener(move |this, _, _, cx| {
                        this.connecter_meta(svc);
                        cx.notify();
                    }))
                }))
                .when(self.reglages.mode_serveur.is_empty(), |d| {
                    d.child(
                        div()
                            .id("accueil-mode")
                            .mt(px(4.))
                            .text_size(px(13.))
                            .text_color(th().texte_pale)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.accueil_autonome = false;
                                cx.notify();
                            }))
                            .child(t("← Changer de mode")),
                    )
                })
                .when(self.reglages.mode_serveur == "serveur", |d| {
                    d.child(div().mt(px(4.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                        "Cette machine est le serveur Jasette : les services connectés ici servent à tous vos appareils.",
                    )))
                });
        } else {
            carte = carte
                .child(
                    Self::bouton_principal("google", t("Se connecter avec Google"))
                        .mt(px(10.))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_google();
                            cx.notify();
                        })),
                )
                .child(
                    div()
                        .id("qr")
                        .text_size(px(13.))
                        .text_color(th().accent)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.erreur = None;
                            this.commande(json!({"cmd": "pair"}));
                            cx.notify();
                        }))
                        .child(t("Utiliser plutôt un code QR")),
                )
                .child(
                    div()
                        .id("autres-services")
                        .text_size(px(13.))
                        .text_color(th().texte_pale)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.accueil_google = false;
                            cx.notify();
                        }))
                        .child(t("← Autres services")),
                );
        }
        if let Some(e) = &self.erreur {
            carte = carte.child(
                div()
                    .px(px(14.))
                    .py(px(8.))
                    .rounded(rayon(14.))
                    .bg(alpha(th().danger, 0.08))
                    .text_size(px(13.))
                    .text_color(th().danger)
                    .child(e.clone()),
            );
        }
        div().flex().size_full().items_center().justify_center().child(carte)
    }
}
