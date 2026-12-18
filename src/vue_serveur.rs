//! Server settings, device pairing and MCP controls.

use super::*;

impl Jasette {
    // ------------------------------------------------------------------
    // Jasette server
    // ------------------------------------------------------------------

    /// Rebuilds all bridges according to the chosen mode (here, or through the server).
    /// The old ones stop first: two bridges on the same session would steal it from each other.
    pub(super) fn rebrancher(&mut self) {
        self.suivi_marques.reinitialiser();
        self.assistants = Default::default();
        self.pont = None;
        self.arreter_ponts_meta();
        self.convs.clear();
        self.archives.clear();
        self.messages.clear();
        self.frais.clear();
        // The local cache of another source is no longer used (it will be rewritten for this one).
        self.cache_sale = true;
        self.choisie = None;
        self.etat = Etat::Demarrage;
        self.google_absent = false;
        match lancer_pont(&self.reglages, Service::GoogleMessages) {
            Ok(p) => self.pont = Some(p),
            Err(e) => self.erreur = Some(format!("Pont introuvable : {e}")),
        }
        self.ajout_service = None;
        self.cookies_x = None;
        let reglages = self.reglages.clone();
        for svc in SERVICES_META {
            self.meta_mut(svc).relancer(svc, &reglages);
        }
    }

    /// Stops the bridges of services other than Google.
    fn arreter_ponts_meta(&mut self) {
        for svc in SERVICES_META {
            self.meta_mut(svc).pont = None;
        }
    }

    /// A blocking job (network, systemctl) off the UI thread.
    pub(super) fn tache_serveur<T: Send + 'static>(
        &mut self,
        cx: &mut Context<Self>,
        travail: impl FnOnce() -> Result<T, String> + Send + 'static,
        fin: impl FnOnce(&mut Self, T, &mut Context<Self>) + 'static,
    ) {
        self.serveur_occupe = true;
        self.erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { travail() }).await;
            let _ = this.update(cx, |this, cx| {
                this.serveur_occupe = false;
                match r {
                    Ok(v) => fin(this, v, cx),
                    Err(e) => this.erreur = Some(e),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Je suis le serveur Jasette » (I am the Jasette server): installs and starts jasette-serveur
    /// (user systemd service), then pairs this interface with it.
    pub(super) fn devenir_serveur(&mut self, cx: &mut Context<Self>) {
        // Windows: no Jasette server; local bridges stay connected.
        #[cfg(target_os = "windows")]
        {
            if let Err(e) = installer_serveur() {
                self.erreur = Some(e);
            }
            cx.notify();
            return;
        }
        // Local bridges stop before the server launches its own.
        self.reglages.mode_serveur = String::new();
        self.pont = None;
        self.arreter_ponts_meta();
        self.tache_serveur(cx, installer_serveur, |this, cfg, _cx| {
            this.reglages.serveur = Some(cfg);
            this.reglages.mode_serveur = "serveur".into();
            this.reglages.garder();
            this.rebrancher();
        });
        self.lister_appareils(cx);
        self.lire_funnel(cx);
    }

    /// « Sur cet appareil » (on this device): no more server. If this machine was it, it stops.
    pub(super) fn utiliser_cet_appareil(&mut self, cx: &mut Context<Self>) {
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.reglages.mode_serveur = String::new();
        self.reglages.serveur = None;
        self.reglages.garder();
        self.code_jumelage = None;
        self.verif_client = None;
        self.pont = None;
        self.arreter_ponts_meta();
        if etait_serveur {
            self.tache_serveur(
                cx,
                || {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                    Ok(())
                },
                |this, _, _| {
                    this.funnel = None;
                    this.rebrancher();
                },
            );
        } else {
            self.rebrancher();
        }
    }

    /// A code to pair another device (and its verification code).
    fn nouveau_code(&mut self, cx: &mut Context<Self>) {
        self.tache_serveur(
            cx,
            || {
                let sortie = commande_serveur(&["--jumeler"])?;
                let valeur = |debut: &str| {
                    sortie.lines().find(|l| l.starts_with(debut)).and_then(|l| l.split_once(':')).map(|(_, v)| v.trim().to_string())
                };
                match (valeur("Code de jumelage"), valeur("Vérification")) {
                    (Some(c), Some(v)) => Ok((c, v)),
                    _ => Err(format!("Réponse inattendue du serveur : {sortie}")),
                }
            },
            |this, code, _| this.code_jumelage = Some(code),
        );
    }

    pub(super) fn lister_appareils(&mut self, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { commande_serveur(&["--appareils"]) }).await;
            let _ = this.update(cx, |this, cx| {
                this.appareils = r
                    .map(|s| {
                        s.lines()
                            .filter_map(|l| l.split_once(" jumelé le ").map(|(nom, reste)| format!("{}\t{}", nom.trim(), reste.trim())))
                            .collect()
                    })
                    .unwrap_or_default();
                cx.notify();
            });
        })
        .detach();
    }

    fn revoquer(&mut self, nom: String, cx: &mut Context<Self>) {
        self.tache_serveur(cx, move || commande_serveur(&["--revoquer", &nom]).map(|_| ()), |this, _, cx| this.lister_appareils(cx));
    }

    /// Client, step 1: connect to the server and compute the verification code.
    /// Nothing secret goes out until the user has compared the codes.
    fn verifier_client(&mut self, cx: &mut Context<Self>) {
        let adresse = self.adresse_serveur.read(cx).value().trim().to_string();
        let code: String = self.code_serveur.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if adresse.is_empty() || code.len() != 6 {
            self.erreur = Some(t("Entrez l'adresse du serveur et le code à 6 chiffres qu'il affiche.").into());
            return;
        }
        self.tache_serveur(
            cx,
            move || pont::verifier_serveur(&adresse, &code).map(|v| (adresse, code, v)),
            |this, v, _| this.verif_client = Some(v),
        );
    }

    /// Client, step 2: the codes match, we pair and go through the server.
    fn jumeler_client(&mut self, cx: &mut Context<Self>) {
        let Some((adresse, code, v)) = self.verif_client.take() else { return };
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.tache_serveur(
            cx,
            move || {
                let cfg = pont::jumeler(&adresse, &code, &nom_machine(), &v.empreinte)?;
                // This machine was the server: we stop its service (its
                // sessions stay on disk) so there is only one
                // server, hence a single Google Messages session.
                if etait_serveur {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                }
                Ok(cfg)
            },
            |this, cfg, _| {
                this.reglages.serveur = Some(cfg);
                this.reglages.mode_serveur = "client".into();
                this.choix_client = false;
                this.reglages.garder();
                this.rebrancher();
            },
        );
    }

    /// The server's MCP connection (for Claude): an `mcp` frame on the
    /// connection to the server, in Server mode as in Client mode.
    pub(super) fn action_mcp(&mut self, action: &'static str, envoi: Option<bool>, cx: &mut Context<Self>) {
        let Some(cfg) = self.reglages.serveur.clone().filter(|_| !self.reglages.mode_serveur.is_empty()) else { return };
        if action == "etat" && self.mcp_occupe {
            return;
        }
        self.mcp_occupe = true;
        self.mcp_erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_mcp(&cfg, action, envoi) }).await;
            let _ = this.update(cx, |this, cx| {
                this.mcp_occupe = false;
                match r {
                    Ok(e) => {
                        this.mcp_erreur = e.erreur.clone();
                        this.mcp = Some(e);
                    }
                    Err(e) => this.mcp_erreur = Some(t(e).to_string()),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Connexion MCP », in the Jasette Server section. One address and one
    /// token: Claude and Grok (and any other MCP client) use the same one.
    fn mcp_vue(&self, cx: &mut Context<Self>) -> Div {
        let titre = div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte);
        let mut bloc = div().flex().flex_col().child(titre.child(t("Connexion MCP")));
        let texte = |s: String| div().text_size(px(13.)).text_color(th().texte).child(s);
        let pale = |s: String| div().text_size(px(12.)).text_color(th().texte_pale).child(s);
        let copie = self.copie.clone();
        // A long value (URL, token, command) that folds, with Copy.
        let copiable = |id: String, valeur: String| {
            let fait = copie.as_deref() == Some(valeur.as_str());
            let v = valeur.clone();
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(8.))
                .child(div().flex_1().min_w(px(0.)).text_size(px(13.)).text_color(th().texte_fort).child(valeur))
                .child(
                    div()
                        .id(gpui::ElementId::Name(id.into()))
                        .flex_none()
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
                            cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                            this.copie = Some(v.clone());
                            cx.notify();
                        })),
                )
        };
        let ouvert = self.mcp.as_ref().is_some_and(|e| e.ouvert);
        let occupe = self.mcp_occupe;
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.));
        match self.mcp.as_ref().filter(|e| e.ouvert) {
            None => {
                boite = boite
                    .child(texte(t("Branchez Claude (claude.ai, Claude Code), Grok (grok.com, Grok en ligne de commande), ChatGPT (chatgpt.com, Codex) ou Gemini (Gemini CLI) sur les messageries de ce serveur : ils pourront lister vos conversations, les lire et y chercher. Lire ne marque rien comme lu.").into()))
                    .child(pale(t("Fermée par défaut. Un jeton secret protège l'accès ; Fermer le révoque.").into()));
                if self.mcp.is_some() || self.mcp_erreur.is_some() {
                    boite = boite.child(div().flex().flex_row().child(
                        bouton_texte("mcp-ouvrir", t("Ouvrir ma connexion MCP"), ACCENT)
                            .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("ouvrir", None, cx)))),
                    ));
                } else {
                    boite = boite.child(pale(t("Un instant…").into()));
                }
            }
            Some(e) => {
                let hote = self.reglages.serveur.as_ref().map(|c| pont::hote_de(&c.adresse)).unwrap_or_default();
                let urls = e.urls(&hote);
                let premiere = urls.first().cloned().unwrap_or_default();
                boite = boite.child(texte(t("Adresse du point MCP :").into()));
                for (i, u) in urls.iter().enumerate() {
                    boite = boite.child(copiable(format!("mcp-url-{i}"), u.clone()));
                }
                boite = boite.child(texte(t("Jeton (secret, comme un mot de passe) :").into())).child(copiable("mcp-jeton".into(), e.jeton.clone()));
                if !e.ecoute {
                    boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(format!(
                        "{} {}",
                        t("Le serveur n'a pas pu ouvrir le port MCP :"),
                        e.erreur.clone().unwrap_or_default()
                    )));
                }
                boite = boite.child(
                    div()
                        .flex()
                        .flex_row()
                        .gap(px(10.))
                        .child(
                            bouton_texte("mcp-regenerer", t("Régénérer le jeton"), ACCENT)
                                .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("regenerer", None, cx)))),
                        )
                        .child(
                            bouton_texte("mcp-fermer", t("Fermer"), DANGER)
                                .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("fermer", None, cx)))),
                        ),
                );
                boite = boite
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Claude Code")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd".into(),
                        format!("claude mcp add --transport http jasette {premiere} --header \"Authorization: Bearer {}\"", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("claude.ai")))
                    .child(pale(t("claude.ai joint le serveur depuis Internet : il lui faut une adresse HTTPS publique qui mène au port MCP. Au choix (à installer vous-même) : Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), ou un mandataire inverse (Caddy, nginx) avec un certificat.").replace("PORT", &e.port.to_string())))
                    .child(pale(t("claude.ai n'envoie pas d'en-tête choisi : donnez-lui l'URL secrète ci-dessous (Réglages > Connecteurs > Ajouter un connecteur personnalisé), en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-claude".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Grok")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd-grok".into(),
                        format!("grok mcp add --transport http jasette {premiere} --header \"Authorization: Bearer {}\"", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("grok.com")))
                    .child(pale(t("grok.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Connecteurs > Nouveau connecteur > Personnalisé, puis l'URL secrète ci-dessous, en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-grok".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("ChatGPT")))
                    .child(pale(t("chatgpt.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Plugins > + > Add custom MCP server, puis l'URL secrète ci-dessous, en remplaçant le nom public, sans authentification. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-chatgpt".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Codex (ChatGPT en ligne de commande)")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans ~/.codex/config.toml :").into()))
                    .child(copiable(
                        "mcp-cmd-codex".into(),
                        format!("[mcp_servers.jasette]\nurl = \"{premiere}\"\nhttp_headers = {{ Authorization = \"Bearer {}\" }}", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Gemini CLI")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd-gemini".into(),
                        format!("gemini mcp add --scope user --transport http --header \"Authorization: Bearer {}\" jasette {premiere}", e.jeton),
                    ));
            }
        }
        if let Some(err) = &self.mcp_erreur {
            boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(err.clone()));
        }
        bloc = bloc.child(groupe().child(boite));
        if ouvert {
            let envoi = self.mcp.as_ref().is_some_and(|e| e.envoi);
            bloc = bloc.child(div().h(px(12.))).child(groupe().child(ligne_interrupteur(
                "mcp-envoi",
                t("Permettre d'envoyer des messages"),
                t("Désactivé par défaut. Seulement dans une conversation existante, au plus 5 envois par minute et 30 par heure."),
                envoi,
                cx.listener(move |this, _, _, cx| {
                    if !this.mcp_occupe {
                        this.action_mcp("envoi", Some(!envoi), cx);
                    }
                }),
            )));
        }
        bloc
    }

    /// The « Serveur Jasette » section of the settings.
    pub(super) fn serveur_vue(&self, cx: &mut Context<Self>) -> AnyElement {
        let mode = self.reglages.mode_serveur.as_str();
        // Paired with a hosted server (src/heberge.rs).
        let heberge = self.sur_heberge();
        let occupe = self.serveur_occupe;
        let confine = paquet_confine();
        // GPUI does not clip children to corners: hovering the
        // first row takes the group's top corners, the last one the bottom ones.
        let r = mesure(17., 12.);
        let choix = |id: &'static str, ic: &'static str, titre: &'static str, detail: &'static str, actif: bool| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(14.))
                .px(px(16.))
                .py(px(13.))
                .cursor_pointer()
                .when(id == "srv-local", |d| d.rounded_t(rayon(r)))
                .when(id == "srv-heberge", |d| d.rounded_b(rayon(r)))
                .hover(|s| s.bg(th().survol))
                .child(icone(ic, 22., if actif { th().accent } else { th().texte_pale }))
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
                .when(actif, |d| d.child(icone("check", 18., th().accent)))
        };
        let mut carte = carte_section(t("Serveur Jasette")).child(
            groupe()
                .child(
                    choix(
                        "srv-local",
                        "laptop",
                        "Sur cet appareil",
                        "Jasette se connecte elle-même à chaque service.",
                        mode.is_empty() && !self.choix_client && !self.heberge_choisi,
                    )
                    .when(!occupe, |d| {
                        d.on_click(cx.listener(|this, _, _, cx| {
                            this.choix_client = false;
                            this.heberge_choisi = false;
                            this.verif_client = None;
                            if !this.reglages.mode_serveur.is_empty() {
                                this.utiliser_cet_appareil(cx);
                            }
                            cx.notify();
                        }))
                    }),
                )
                // Flatpak, snap: no server mode (a sandbox can't install the
                // systemd service); a note below points to the .deb.
                .when(!confine, |g| g.child(separateur()).child(
                    choix(
                        "srv-serveur",
                        "server",
                        "Je suis le serveur Jasette",
                        "Cette machine garde les sessions, même Jasette fermée. Vos autres appareils s'y branchent.",
                        mode == "serveur" && !self.choix_client,
                    )
                    .when(mode != "serveur" && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, _, cx| {
                            this.choix_client = false;
                            this.heberge_choisi = false;
                            this.devenir_serveur(cx);
                            cx.notify();
                        }))
                    }),
                ))
                .child(separateur())
                .child(
                    choix(
                        "srv-client",
                        "monitor",
                        "Utiliser mon serveur Jasette",
                        "Tous les services passent par votre serveur : rien à connecter ici.",
                        (mode == "client" && !heberge) || self.choix_client,
                    )
                    .when(mode != "client" && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, window, cx| {
                            this.choix_client = true;
                            this.heberge_choisi = false;
                            this.adresse_serveur.update(cx, |s, cx| s.focus(window, cx));
                            cx.notify();
                        }))
                    }),
                )
                .child(separateur())
                .child(
                    choix(
                        "srv-heberge",
                        "cloud",
                        "Serveur hébergé par Jasette",
                        "Pas d'ordinateur allumé en tout temps : Jasette vous prête un serveur.",
                        (mode == "client" && heberge) || self.heberge_choisi,
                    )
                    .when(!(mode == "client" && heberge) && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, window, cx| {
                            this.heberge_choisi = true;
                            this.choix_client = false;
                            this.verif_client = None;
                            this.heberge_prenom.update(cx, |s, cx| s.focus(window, cx));
                            cx.notify();
                        }))
                    }),
                ),
        );
        if confine {
            let note = if dans_snap() {
                "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un snap ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur."
            } else {
                "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un Flatpak ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur."
            };
            carte = carte.child(
                div()
                    .pt(px(12.))
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .child(div().text_size(px(13.)).text_color(th().texte_pale).child(t(note)))
                    .child(
                        div()
                            .id("srv-deb")
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(4.))
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .child(icone("external-link", 14., th().accent))
                            .child(t("Télécharger le .deb : jasette.net/#telecharger"))
                            .on_click(|_, _, _| ouvrir_adresse("https://jasette.net/#telecharger")),
                    ),
            );
        }
        if occupe {
            carte = carte.child(div().pt(px(12.)).text_color(th().texte_pale).child(t("Un instant…")));
        }
        let titre = |texte: &'static str| {
            div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(t(texte))
        };
        let champ_serveur = |e: &Entity<InputState>| champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        match mode {
            _ if self.heberge_choisi => {
                carte = carte.child(titre("Serveur hébergé par Jasette")).child(groupe().child(self.heberge_formulaire(cx)));
            }
            m if self.choix_client && m != "client" => {
                let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.));
                if let Some((adresse, _, v)) = &self.verif_client {
                    boite = boite
                        .child(div().text_size(px(13.)).text_color(th().texte).child(format!(
                            "{} {adresse} {}",
                            t("Le serveur"),
                            t("affiche-t-il ce code de vérification ?")
                        )))
                        .child(div().text_size(px(28.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(format!(
                            "{} {}",
                            &v.code_verification[..3.min(v.code_verification.len())],
                            &v.code_verification[3.min(v.code_verification.len())..]
                        )))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(10.))
                                .child(bouton_texte("srv-oui", t("Oui, jumeler"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                                    this.jumeler_client(cx);
                                    cx.notify();
                                })))
                                .child(bouton_texte("srv-non", t("Non, annuler"), DANGER).on_click(cx.listener(|this, _, _, cx| {
                                    this.verif_client = None;
                                    this.erreur = Some(t("Jumelage annulé : les codes ne correspondaient pas.").into());
                                    cx.notify();
                                }))),
                        );
                } else {
                    boite = boite
                        .child(div().text_size(px(13.)).text_color(th().texte).child(t(
                            "Sur le serveur : Réglages > Serveur Jasette > Jumeler un appareil. Entrez ici son adresse et le code affiché.",
                        )))
                        .child(champ_serveur(&self.adresse_serveur))
                        .child(champ_serveur(&self.code_serveur))
                        .child(bouton_texte("srv-continuer", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                            this.verifier_client(cx);
                            cx.notify();
                        })));
                }
                carte = carte.child(titre("Utiliser mon serveur Jasette")).child(groupe().child(boite));
            }
            "serveur" => {
                let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
                // Each address with a Copy button (GPUI's text is not selectable).
                let copie = self.copie.clone();
                let ligne_copiable = |id: String, valeur: String, taille: f32, gras: bool| {
                    let fait = copie.as_deref() == Some(valeur.as_str());
                    let v = valeur.clone();
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .child(
                            div()
                                .text_size(px(taille))
                                .when(gras, |d| d.font_weight(FontWeight::BOLD))
                                .text_color(th().texte_fort)
                                .child(valeur),
                        )
                        .child(
                            div()
                                .id(gpui::ElementId::Name(id.into()))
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
                                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                                    this.copie = Some(v.clone());
                                    cx.notify();
                                })),
                        )
                };
                let mut jumeler = div()
                    .flex()
                    .flex_col()
                    .gap(px(8.))
                    .p(px(16.))
                    .child(div().text_size(px(13.)).text_color(th().texte).child(t("Adresse pour les autres appareils :")));
                for (i, a) in adresses_serveur().into_iter().enumerate() {
                    jumeler = jumeler.child(ligne_copiable(format!("copier-adr-{i}"), a, 15., false));
                }
                jumeler = jumeler.child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!(
                    "{} {}",
                    t("Port (déjà rempli par défaut) :"),
                    pont::PORT_PAR_DEFAUT
                )));
                if let Some((code, verif)) = &self.code_jumelage {
                    jumeler = jumeler
                        .child(ligne_copiable("copier-code".into(), code.clone(), 28., true))
                        .child(div().text_size(px(13.)).text_color(th().texte).child(format!(
                            "{} {verif}",
                            t("L'autre appareil doit afficher ce code de vérification :")
                        )))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t("Valable 10 minutes, pour un seul appareil.")));
                }
                jumeler = jumeler.child(
                    bouton_texte("srv-code", if self.code_jumelage.is_some() { t("Nouveau code") } else { t("Jumeler un appareil") }, ACCENT)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.nouveau_code(cx);
                            this.lister_appareils(cx);
                            cx.notify();
                        })),
                );
                carte = carte.child(titre("Jumeler un appareil")).child(groupe().child(jumeler));
                // Linux and macOS: the option needs this machine's own Tailscale (src/funnel.rs).
                if cfg!(any(target_os = "linux", target_os = "macos")) {
                    carte = carte.child(self.funnel_vue(cx));
                }
                let mut liste = groupe();
                let autres: Vec<&String> = self.appareils.iter().filter(|a| !a.starts_with(&format!("{}\t", nom_machine()))).collect();
                if autres.is_empty() {
                    liste = liste.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun autre appareil jumelé.")));
                }
                for (i, a) in autres.into_iter().enumerate() {
                    let (nom, detail) = a.split_once('\t').unwrap_or((a.as_str(), ""));
                    let nom_r = nom.to_string();
                    if i > 0 {
                        liste = liste.child(separateur());
                    }
                    liste = liste.child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(12.))
                            .px(px(16.))
                            .py(px(11.))
                            .child(
                                div()
                                    .flex_1()
                                    .flex()
                                    .flex_col()
                                    .child(div().text_color(th().texte_fort).child(nom.to_string()))
                                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!("{} {detail}", t("jumelé le")))),
                            )
                            .child(bouton_texte(SharedString::from(format!("revoquer-{i}")), t("Révoquer"), DANGER).on_click(cx.listener(
                                move |this, _, _, cx| {
                                    this.revoquer(nom_r.clone(), cx);
                                    cx.notify();
                                },
                            ))),
                    );
                }
                carte = carte.child(titre("Appareils jumelés")).child(liste);
                if !adresse.is_empty() {
                    carte = carte.child(div().pt(px(10.)).text_size(px(12.)).text_color(th().texte_pale).child(format!(
                        "{} {adresse}. {}",
                        t("Cette interface passe par le serveur local"),
                        t("Connectez les services dans Comptes.")
                    )));
                }
            }
            "client" => {
                let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
                carte = carte.child(titre("Votre serveur")).child(
                    groupe().child(
                        div()
                            .flex()
                            .flex_col()
                            .gap(px(4.))
                            .p(px(16.))
                            .child(div().text_color(th().texte_fort).child(adresse))
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(
                                "Pour changer de serveur, choisissez « Sur cet appareil », puis jumelez de nouveau.",
                            )))
                            .children(self.heberge_appareils(cx)),
                    ),
                );
            }
            _ => {}
        }
        if (mode == "serveur" || mode == "client") && !self.choix_client && !self.heberge_choisi {
            carte = carte.child(self.mcp_vue(cx)).child(self.contexte_vue(cx));
        }
        if !self.choix_client && !self.heberge_choisi {
            carte = carte.child(self.annexes_vue(cx));
        }
        if let Some(e) = &self.erreur {
            carte = carte.child(div().pt(px(12.)).text_size(px(13.)).text_color(c(DANGER)).child(e.clone()));
        }
        carte.into_any_element()
    }
}
