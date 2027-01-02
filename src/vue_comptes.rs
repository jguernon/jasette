//! Account rows and service visibility settings.

use super::*;

impl Jasette {
    /// Refresh only while the account list is visible. A disconnected
    /// bridge or a server change must not retain the previous session names.
    pub(super) fn suivre_assistants(&mut self, cx: &mut Context<Self>) {
        if self.section != Some(Section::Comptes) || self.claude.etat != Etat::Pret || self.reglages.mode_serveur.is_empty() {
            self.assistants = Default::default();
            return;
        }
        if self.assistants.verification.is_some_and(|t| t.elapsed() < Duration::from_secs(15)) {
            return;
        }
        let Some(cfg) = self.reglages.serveur.clone() else { return };
        let debut = Instant::now();
        self.assistants.verification = Some(debut);
        cx.spawn(async move |this, cx| {
            let sessions = cx.background_executor().spawn(async move { pont::distant::assistants_mcp(&cfg) }).await;
            let _ = this.update(cx, |this, cx| {
                if this.assistants.verification == Some(debut) && this.assistants.sessions != sessions {
                    this.assistants.sessions = sessions;
                    cx.notify();
                }
            });
        }).detach();
    }

    fn pastille_connexions_ia(&self, svc: Service) -> Option<Div> {
        if svc != Service::Claude || self.claude.etat != Etat::Pret {
            return None;
        }
        ia::connexions(self.assistants.sessions.as_deref()).map(|n| pastille_en_ligne(n, th().accent))
    }

    pub(super) fn comptes(&self, cx: &mut Context<Self>) -> AnyElement {
        // Through a Jasette server: services are managed on the server.
        if self.reglages.mode_serveur == "client" {
            let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
            // Each service's state, one line each (under « Détails »).
            let etats = std::iter::once(Service::GoogleMessages).chain(self.services_presents()).map(|s| {
                let e = self.etat_de(s);
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .child(div().size(px(7.)).rounded(rayon(7.)).bg(c(e.couleur())))
                    .child(format!("{}{} {}", s.court(), if anglais() { ":" } else { " :" }, t(e.texte())))
            });
            // Services other than Google connect from here, through the server:
            // commands go through it, QR codes come back through its replay, and
            // login windows (Messenger, Instagram, X) open here.
            let mut lignes = groupe();
            for (i, svc) in self.services_presents().into_iter().enumerate() {
                if i > 0 {
                    lignes = lignes.child(separateur());
                }
                lignes = lignes.child(self.ligne_compte_meta(svc, cx));
            }
            // Instead of each service's state: one line if all is
            // well, otherwise one per service in trouble (see `resume`).
            let ligne = |id: SharedString, nom_icone: &str, texte: String, couleur: Hsla| {
                div()
                    .id(id)
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(couleur)
                    .child(icone(nom_icone, 14., couleur))
                    .child(texte)
            };
            // A hosted server (src/heberge.rs): no screen of its own, so its
            // services always connect from here, their rows shown.
            let heberge = self.sur_heberge();
            let aucun_service = !self.services_presents().into_iter().any(|s| s != Service::Claude && self.meta(s).deja_connu(s));
            let mut resume = div().flex().flex_col().gap(px(3.)).pt(px(2.));
            match self.resume() {
                Resume::Injoignable => {
                    resume = resume.child(ligne("res-injoignable".into(), "triangle-alert", t("Serveur Jasette injoignable").into(), th().danger));
                }
                // A new hosted server: nothing connected yet, not « all is well ».
                Resume::ToutVaBien if heberge && aucun_service => {
                    resume = resume.child(ligne(
                        "res-aucun".into(),
                        "arrow-down",
                        if anglais() { "No service connected yet: connect them below." } else { "Aucun service connecté pour l'instant : connectez-les ci-dessous." }.into(),
                        th().accent,
                    ));
                }
                Resume::ToutVaBien => {
                    resume = resume.child(ligne("res-ok".into(), "check", t("Tous vos services sont en ligne.").into(), th().succes));
                }
                Resume::Verification => {
                    resume = resume.child(ligne("res-verif".into(), "ellipsis", t("Vérification de vos services…").into(), th().texte_pale));
                }
                Resume::Soucis(soucis) => {
                    for (svc, souci) in soucis {
                        let mut l = ligne(
                            SharedString::from(format!("res-{}", svc.cle())),
                            "triangle-alert",
                            souci.texte(svc),
                            souci.couleur(),
                        );
                        // A service to reconnect: a click opens its login
                        // (Google connects on the server, not from here).
                        if souci == Souci::NonConnecte && svc != Service::GoogleMessages && self.meta(svc).pont.is_some() {
                            l = l
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.75))
                                .child(icone("chevron-right", 13., souci.couleur()))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.connecter_meta(svc);
                                    cx.notify();
                                }));
                        }
                        resume = resume.child(l);
                    }
                }
            }
            // « Détails »: the old full list, collapsed by default.
            let ouvert = self.details_serveur;
            let details = div()
                .id("srv-details")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(2.))
                .pt(px(4.))
                .text_size(px(12.))
                .text_color(th().texte_pale)
                .cursor_pointer()
                .hover(|s| s.opacity(0.7))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.details_serveur = !this.details_serveur;
                    cx.notify();
                }))
                .child(t("Détails"))
                .child(icone(if ouvert { "chevron-down" } else { "chevron-right" }, 12., th().texte_pale));
            return carte_section(t("Comptes"))
                .child(
                    groupe().child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(14.))
                            .px(px(16.))
                            .py(px(13.))
                            .child(icone("server", 26., th().accent))
                            .child(
                                div()
                                    .flex_1()
                                    .flex()
                                    .flex_col()
                                    .gap(px(2.))
                                    .child(
                                        div()
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(th().texte_fort)
                                            .child(format!("{} · {adresse}", t("Serveur Jasette"))),
                                    )
                                    .child(resume)
                                    .child(div().flex().child(details))
                                    .when(ouvert, |d| {
                                        d.child(div().flex().flex_col().gap(px(2.)).pt(px(2.)).text_size(px(12.)).text_color(th().texte_pale).children(etats))
                                    }),
                            )
                            .child(bouton_texte("srv-quitter", t("Ne plus l'utiliser"), DANGER).on_click(cx.listener(
                                |this, _, _, cx| {
                                    this.utiliser_cet_appareil(cx);
                                    cx.notify();
                                },
                            ))),
                    ),
                )
                .when(ouvert || heberge, |d| {
                    d.child(div().pt(px(12.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                        "Les services se connectent et se déconnectent sur le serveur.",
                    )))
                    .child(div().mt(px(14.)).child(lignes))
                })
                .child(self.boite_services(cx))
                .child(self.regrouper_reglages(cx))
                .child(self.stories_reglages(cx))
                .into_any_element();
        }
        let associe = self.etat.associe();
        let gm = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(14.))
            .px(px(16.))
            .py(px(13.))
            .child(logo(Service::GoogleMessages, 40.))
            .child(
                div()
                    .flex_1()
                    .flex()
                    .flex_col()
                    .gap(px(2.))
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(div().size(px(8.)).rounded(rayon(8.)).bg(c(self.etat.couleur())))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child("Google Messages")),
                    )
                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!(
                        "{} · {}",
                        self.reglages.email.clone().unwrap_or_else(|| t("SMS et RCS").into()),
                        self.etat.texte()
                    ))),
            )
            .when(!matches!(self.etat, Etat::Pret | Etat::Demarrage), |d| {
                d.child(
                    div()
                        .size(px(20.))
                        .rounded(rayon(20.))
                        .bg(th().danger)
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_size(px(12.))
                        .font_weight(FontWeight::BOLD)
                        .text_color(blanc(1.))
                        .child("!"),
                )
            })
            .child(if associe {
                bouton_texte("gm-deco", t("Déconnecter"), DANGER)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.commande(json!({"cmd": "unpair"}));
                        this.services_connus.remove(&Service::GoogleMessages);
                        this.convs.clear();
                        this.archives.clear();
                        this.messages.clear();
                        this.choisie = None;
                        this.reglages.email = None;
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .into_any_element()
            } else {
                bouton_texte("gm-co", t("Connecter"), ACCENT)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.ajout_compte = true;
                        cx.notify();
                    }))
                    .into_any_element()
            });
        // Messenger, Instagram, then WhatsApp, Signal and X if they are there.
        let mut lignes = groupe().child(gm);
        for svc in self.services_presents() {
            lignes = lignes.child(separateur()).child(self.ligne_compte_meta(svc, cx));
        }

        carte_section(t("Comptes"))
            .when(self.gere_assistants(), |d| d.child(self.comptes_assistants(cx)))
            .child(lignes)
            .child(
                div()
                    .id("ajouter-compte")
                    .self_center()
                    .mt(px(14.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .cursor_pointer()
                    .text_color(th().accent)
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(|this, _, _, cx| {
                        // Google not connected yet: the welcome screen; otherwise, the choice of other services.
                        this.erreur = None;
                        this.ajout_compte = true;
                        cx.notify();
                    }))
                    .child(icone("circle-plus", 17., th().accent))
                    .child(t("Ajouter un compte")),
            )
            // Without a Jasette server: Snapchat is not offered (src/snapchat.rs).
            .when(self.reglages.mode_serveur.is_empty(), |d| {
                d.child(
                    div()
                        .mt(px(10.))
                        .px(px(12.))
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t(snapchat::SERVEUR_SEULEMENT)),
                )
            })
            .child(self.boite_services(cx))
            .child(self.regrouper_reglages(cx))
                .child(self.stories_reglages(cx))
            .into_any_element()
    }

    /// « Dans la boîte de réception » (Settings → Accounts): one checkbox per
    /// service; unchecked, the service is hidden (like its right click in the rail).
    fn boite_services(&self, cx: &mut Context<Self>) -> Div {
        const ICONE: f32 = 28.;
        const ESPACE: f32 = 12.;
        let google = (self.etat != Etat::NonAssocie || self.reglages.mode_serveur == "client") && !self.google_absent;
        let services: Vec<Service> = self
            .reglages
            .services_ordonnes()
            .into_iter()
            .filter(|s| if *s == Service::GoogleMessages { google } else { self.meta(*s).deja_connu(*s) })
            .collect();
        let mut lignes = groupe();
        for (i, svc) in services.iter().copied().enumerate() {
            // The displayed neighbors: moving up or down one step swaps with them
            // (like favorites in Reorganize mode).
            let avant = i.checked_sub(1).map(|j| services[j]);
            let apres = services.get(i + 1).copied();
            if i > 0 {
                lignes = lignes.child(separateur());
            }
            let montre = !self.reglages.service_cache(svc);
            lignes = lignes.child(
                div()
                    .id(SharedString::from(format!("boite-{}", svc.cle())))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(16.))
                    .py(px(10.))
                    .cursor_pointer()
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.montrer_service(svc, !montre);
                        cx.notify();
                    }))
                    .child(
                        div()
                            .flex_1()
                            .text_color(if montre { th().texte_fort } else { th().texte_pale })
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .gap(px(3.))
                            .child(
                                div()
                                    .flex()
                                    .items_center()
                                    .gap(px(ESPACE))
                                    .child(logo_tuile(svc, ICONE, !montre))
                                    .child(div().flex().items_center().gap(px(6.)).child(svc.court()).children(self.pastille_connexions_ia(svc))),
                            )
                            .when(self.plusieurs_comptes(svc), |d| {
                                d.children(self.comptes_de(svc).iter().map(|compte| {
                                    div()
                                        .ml(px(ICONE + ESPACE))
                                        .truncate()
                                        .text_size(px(13.))
                                        .text_color(if montre { th().texte } else { th().texte_pale })
                                        .child(compte.libelle())
                                }))
                            }),
                    )
                    .child(
                        Self::bouton_icone(SharedString::from(format!("boite-monte-{}", svc.cle())), "chevron-up", false).on_click(cx.listener(
                            move |this, _, _, cx| {
                                cx.stop_propagation();
                                if let Some(v) = avant {
                                    this.reglages.echanger_services(svc, v);
                                    this.marques_changees();
                                }
                                cx.notify();
                            },
                        )),
                    )
                    .child(
                        Self::bouton_icone(SharedString::from(format!("boite-descend-{}", svc.cle())), "chevron-down", false).on_click(cx.listener(
                            move |this, _, _, cx| {
                                cx.stop_propagation();
                                if let Some(v) = apres {
                                    this.reglages.echanger_services(svc, v);
                                    this.marques_changees();
                                }
                                cx.notify();
                            },
                        )),
                    )
                    .child(
                        div()
                            .size(px(20.))
                            .flex_none()
                            .rounded(rayon(5.))
                            .border_2()
                            .border_color(if montre { th().accent } else { th().texte_pale })
                            .when(montre, |d| d.bg(th().accent))
                            .flex()
                            .items_center()
                            .justify_center()
                            .when(montre, |d| d.child(icone("check", 14., blanc(1.)))),
                    ),
            );
        }
        div()
            .mt(px(22.))
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(div().px(px(4.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Dans la boîte de réception")))
            .child(lignes)
            .child(div().px(px(4.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                "Décochez un service pour le masquer dans la barre latérale, la boîte de réception, le Head, les favoris et les archives. Recochez-le ici pour le réafficher.",
            )))
    }

    /// The row of a Meta account (Messenger or Instagram) in « Comptes ».
    fn ligne_compte_meta(&self, svc: Service, cx: &mut Context<Self>) -> Div {
        let compte = self.meta(svc);
        // WhatsApp, Signal and X being paired are not « connectés » yet.
        let meta_associe = compte.deja_connu(svc);
        // Telegram not connected yet: its application (api_id, api_hash).
        let api_tg = (svc == Service::Telegram && compte.pont.is_some() && !meta_associe).then(|| self.bloc_api_telegram(cx));
        let ia_prete = svc == Service::Claude && compte.pont.is_some() && compte.etat == Etat::Pret;
        let detail_meta = if compte.pont.is_none() {
            format!("{} ({})", t("Pont introuvable"), svc.court())
        } else if svc == Service::Claude {
            t(compte.etat.texte()).to_string()
        } else if let Some(d) = (svc == Service::Snapchat && !compte.connexion_ouverte).then(|| self.snap_detail()).flatten() {
            d
        } else if compte.connexion_ouverte {
            match svc {
                Service::Instagram => t("Connectez-vous dans la fenêtre Instagram…").to_string(),
                Service::X => t("Connectez-vous dans la fenêtre x.com…").to_string(),
                Service::Reddit => t("Connectez-vous dans la fenêtre reddit.com…").to_string(),
                Service::TikTok => t("Connectez-vous dans la fenêtre tiktok.com…").to_string(),
                Service::LinkedIn => t("Connectez-vous dans la fenêtre linkedin.com…").to_string(),
                Service::Threads => t("Connectez-vous dans la fenêtre threads.com…").to_string(),
                Service::Snapchat => ouverts::tr("Connectez-vous dans la fenêtre web.snapchat.com…", "Sign in in the web.snapchat.com window…").to_string(),
                s if s.ouvert() => ouverts::tr("Connectez-vous dans la fenêtre de connexion…", "Sign in in the login window…").to_string(),
                _ => t("Connectez-vous dans la fenêtre Facebook…").to_string(),
            }
        } else if svc.facultatif() && compte.etat == Etat::Association {
            t("Association en cours…").to_string()
        } else if meta_associe && self.plusieurs_comptes(svc) {
            format!("{} {} · {}", self.comptes_de(svc).len(), ouverts::tr("comptes", "accounts"), t(compte.etat.texte()))
        } else if meta_associe {
            let nom = compte.nom.clone().unwrap_or_else(|| svc.court().into());
            format!("{} · {}", ligne_compte(&nom, compte.adresse.as_deref()), compte.etat.texte())
        } else {
            t("Non connecté").to_string()
        };
        div()
            .flex()
            .flex_col()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(16.))
                    .py(px(13.))
                    .child(logo_tuile(svc, 40., false))
                    .child(
                        div()
                            .flex_1()
                            // min_w_0: a long status (Snapchat's stop text) wraps
                            // instead of pushing the button off the row.
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(8.))
                                    .when(meta_associe, |d| {
                                        d.child(div().size(px(8.)).rounded(px(8.)).bg(c(compte.etat.couleur())))
                                    })
                                    .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(nom_tuile(svc)))
                                    .children(self.pastille_connexions_ia(svc))
                                    .when(matches!(svc, Service::Snapchat | Service::TikTok), |d| d.child(snapchat::badge_experimental())),
                            )
                            .when(!ia_prete, |d| d.child(
                                div()
                                    .text_size(px(12.))
                                    .text_color(if svc == Service::Snapchat && self.snap.blocage.is_some() { c(DANGER) } else { th().texte_pale })
                                    .child(detail_meta),
                            )),
                    )
                    // Several accounts: each has its own button, below.
                    .when(compte.pont.is_some() && !(meta_associe && self.plusieurs_comptes(svc)), |d| {
                        d.child(if meta_associe {
                            bouton_texte(SharedString::from(format!("deco-{}", svc.cle())), t("Déconnecter"), DANGER)
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.commande_svc(svc, json!({"cmd": "unpair"}));
                                    this.oublier_service(svc);
                                    // The login window's own session (Linux): otherwise the next
                                    // login gives back the same account at once.
                                    if matches!(svc, Service::Messenger | Service::Instagram) {
                                        oublier_fenetre("connexion-meta");
                                    }
                                    // Threads: its own window data, never Instagram's.
                                    if svc == Service::Threads {
                                        oublier_fenetre("connexion-threads");
                                    }
                                    if svc == Service::TikTok {
                                        oublier_fenetre("connexion-tiktok");
                                    }
                                    cx.notify();
                                }))
                                .into_any_element()
                        } else if svc == Service::Messenger {
                            // Messenger: through messenger.com, or through facebook.com (needed
                            // for Facebook stories).
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(6.))
                                .child(bouton_texte("co-messenger", t("Avec Messenger"), ACCENT).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        this.connecter_meta(Service::Messenger);
                                        cx.notify();
                                    },
                                )))
                                .child(bouton_texte("co-messenger-fb", t("Avec Facebook"), ACCENT).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        if !this.meta(Service::Messenger).connexion_ouverte {
                                            this.messenger_par_facebook = true;
                                        }
                                        this.connecter_meta(Service::Messenger);
                                        cx.notify();
                                    },
                                )))
                                .into_any_element()
                        } else {
                            let libelle = if svc == Service::Snapchat && self.snap.blocage.is_some() {
                                ouverts::tr("Se reconnecter", "Log in again")
                            } else {
                                t("Connecter")
                            };
                            bouton_texte(SharedString::from(format!("co-{}", svc.cle())), libelle, ACCENT)
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.connecter_meta(svc);
                                    cx.notify();
                                }))
                                .into_any_element()
                        })
                    }),
            )
            .children(api_tg)
            // IRC's networks, Matrix's recovery key (src/ouverts.rs).
            .children(self.ouverts_compte_extra(svc, cx))
            // Matrix, Mastodon, XMPP, Zulip: several accounts (src/comptes.rs).
            .children(meta_associe.then(|| self.lignes_comptes(svc, cx)).flatten())
            // Messenger's encrypted history asks for the PIN chosen in the Messenger app.
            .when(svc == Service::Messenger && self.besoin_nip, |d| {
                d.child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(6.))
                        .px(px(16.))
                        .pb(px(13.))
                        .when_some(self.rang_compte(svc, self.nip_messenger.as_ref().and_then(|id| id.parse().ok())), |d, n| {
                            d.child(div().text_color(th().texte_fort).child(format!("Messenger ({n})")))
                        })
                        .child(div().text_size(px(12.)).text_color(th().texte).child(t(
                            "Pour voir l'historique chiffré, entrez le NIP de Messenger (celui choisi dans l'app).",
                        )))
                        .child(champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.nip).appearance(false))),
                )
            })
    }
}
