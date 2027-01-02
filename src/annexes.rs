//! « Autres serveurs » (Other servers): a Jasette server per service.
//!
//! Besides the main server (or this machine's bridges), the user can pair
//! extra Jasette servers, each with the usual flow (address, 6-digit code,
//! verification code, pinned certificate). Each one offers some services
//! (its `auth` reply); the user picks, in its card, those it should serve
//! (e.g. iMessage, from a server running on a Mac). Each service is served
//! by exactly one connection: the extra server that has it in `routes` and
//! still offers it, otherwise the main server (or the local bridge).
//!
//! Everything merges by itself: each service has its own bridge
//! ([`Pont`]), whatever its server. The marks stay on the main server
//! (an extra connection neither reads nor sends any, see `distant.rs`),
//! for `a:` ids too. Works in every mode, standalone included.
//!
//! The credentials are kept with the settings, like the main server's
//! (`reglages.json`, 0600).

use super::*;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// An extra server, in the settings.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub(super) struct ServeurAnnexe {
    /// Address, pinned fingerprint, token (secret), device name.
    pub config: pont::ConfigServeur,
    /// The name shown; empty: the host of the address.
    #[serde(default)]
    pub nom: String,
    /// The services it offered the last time it answered.
    #[serde(default)]
    pub offerts: Vec<String>,
    /// The services the user routes to it (keys: « imessage »…).
    #[serde(default)]
    pub routes: Vec<String>,
}

impl ServeurAnnexe {
    pub fn titre(&self) -> String {
        if self.nom.trim().is_empty() { pont::hote_de(&self.config.adresse) } else { self.nom.clone() }
    }

    /// Does it serve this service now (chosen, and still offered)?
    pub fn sert(&self, cle: &str) -> bool {
        self.routes.iter().any(|s| s == cle) && self.offerts.iter().any(|s| s == cle)
    }

    /// Takes a new list of offered services; true if it changed.
    pub fn maj_offerts(&mut self, services: &[String]) -> bool {
        if self.offerts == services {
            return false;
        }
        self.offerts = services.to_vec();
        true
    }
}

/// The extra server that serves the service `cle`, if any (the first one).
pub(super) fn annexe_de<'a>(l: &'a [ServeurAnnexe], cle: &str) -> Option<&'a ServeurAnnexe> {
    l.iter().find(|a| a.sert(cle))
}

/// The extra server that serves a conversation, by its id's prefix
/// (None: the main server, or this machine's bridge).
#[allow(dead_code)] // used by the tests; the interface routes by service
pub(super) fn annexe_de_conv<'a>(l: &'a [ServeurAnnexe], id: &str) -> Option<&'a ServeurAnnexe> {
    annexe_de(l, service_de(id).cle())
}

/// Where each service goes: (service, fingerprint of its extra server, or
/// "" for the main one). Compared before and after a change.
pub(super) fn routage(l: &[ServeurAnnexe]) -> Vec<(&'static str, String)> {
    std::iter::once(Service::GoogleMessages)
        .chain(SERVICES_META)
        .map(|s| (s.cle(), annexe_de(l, s.cle()).map(|a| a.config.empreinte.clone()).unwrap_or_default()))
        .collect()
}

/// The routes of a newly paired server: what it offers that the main
/// server (`presents`) doesn't, and that no other extra server serves.
pub(super) fn routes_par_defaut(offerts: &[String], presents: &[String], autres: &[ServeurAnnexe]) -> Vec<String> {
    offerts
        .iter()
        .filter(|s| service_de_cle(s).is_some() && !presents.contains(s) && annexe_de(autres, s).is_none())
        .cloned()
        .collect()
}

/// Checks (or unchecks) the service `cle` on server `i`: a service goes to
/// one extra server at most, so checking it unchecks it everywhere else.
pub(super) fn basculer_route(l: &mut [ServeurAnnexe], i: usize, cle: &str) {
    let actif = l.get(i).is_some_and(|a| a.routes.iter().any(|s| s == cle));
    for (j, a) in l.iter_mut().enumerate() {
        a.routes.retain(|s| s != cle);
        if j == i && !actif {
            a.routes.push(cle.to_string());
        }
    }
}

/// The service with this key (« google », « imessage »…).
pub(super) fn service_de_cle(cle: &str) -> Option<Service> {
    std::iter::once(Service::GoogleMessages).chain(SERVICES_META).find(|s| s.cle() == cle)
}

impl Service {
    /// Can the bridge carry out this command? iMessage (Messages on a
    /// Mac): no reactions, archives (Jasette keeps its own), deletion,
    /// group creation, edits, typing, notes, nor login from here.
    pub(super) fn accepte(self, cmd: &str) -> bool {
        // Snapchat (experimental): its own list (src/snapchat.rs).
        if self == Service::Snapchat {
            return crate::snapchat::accepte(cmd);
        }
        // TikTok (experimental): no archives, deletion, groups or edits, and
        // message requests stay in TikTok.
        if self == Service::TikTok {
            return !matches!(
                cmd,
                "archive" | "unarchive" | "delete" | "create_group" | "edit" | "retirer" | "unsend" | "typing" | "accept" | "ignore" | "note_set" | "note_clear"
            );
        }
        if self == Service::Sms {
            return matches!(cmd, "conversations" | "messages" | "send" | "read" | "new" | "send_media" | "download");
        }
        // Claude (serveur/claude.go): only reading and replying.
        if self == Service::Claude {
            return matches!(cmd, "conversations" | "messages" | "send" | "read" | "download" | "assistant_add" | "dots_login" | "dots_logout");
        }
        !(self == Service::IMessage
            && matches!(
                cmd,
                "react"
                    | "archive"
                    | "unarchive"
                    | "delete"
                    | "create_group"
                    | "edit"
                    | "unsend"
                    | "typing"
                    | "note_set"
                    | "note_clear"
                    | "login"
                    | "pair"
                    | "pair_phone"
                    | "unpair"
                    | "logout"
            ))
    }

    /// Can a reaction be sent from Jasette? (iMessage: shown only.)
    pub(super) fn reactions_envoyables(self) -> bool {
        !matches!(self, Service::Sms | Service::IMessage | Service::Snapchat | Service::Claude)
    }
}

impl Jasette {
    /// The services offered right now by the main server (or this
    /// machine's bridges), not counting those an extra server serves.
    fn services_principaux(&self) -> Vec<String> {
        if let Some(cfg) = serveur_actif(&self.reglages)
            && let Some(l) = pont::etat_lien(cfg, true).and_then(|e| e.services)
        {
            return l;
        }
        let mut l = vec![Service::GoogleMessages.cle().to_string()];
        l.extend(
            self.services_presents()
                .into_iter()
                .filter(|s| annexe_de(&self.reglages.serveurs_annexes, s.cle()).is_none())
                .map(|s| s.cle().to_string()),
        );
        l
    }

    /// Called by the periodic loop: follows the extra connections (state
    /// badge, offered services). True if something changed on screen.
    pub(super) fn suivre_annexes(&mut self) -> bool {
        let etats: Vec<Option<pont::EtatLien>> =
            self.reglages.serveurs_annexes.iter().map(|a| pont::etat_lien(&a.config, false)).collect();
        let avant = routage(&self.reglages.serveurs_annexes);
        let mut garder = false;
        for (a, e) in self.reglages.serveurs_annexes.iter_mut().zip(&etats) {
            if let Some(l) = e.as_ref().and_then(|e| e.services.as_ref()) {
                garder |= a.maj_offerts(l);
            }
        }
        if garder {
            self.reglages.garder();
            self.rerouter(avant);
        }
        let change = etats != self.etats_annexes;
        self.etats_annexes = etats;
        change || garder
    }

    /// After a route change: the bridges whose server changed are rebuilt.
    fn rerouter(&mut self, avant: Vec<(&'static str, String)>) {
        if routage(&self.reglages.serveurs_annexes) != avant {
            self.rebrancher();
        }
    }

    /// Step 1: connect to the server and show the verification code.
    fn verifier_annexe(&mut self, cx: &mut Context<Self>) {
        let adresse = self.adresse_annexe.read(cx).value().trim().to_string();
        let code: String = self.code_annexe.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if adresse.is_empty() || code.len() != 6 {
            self.erreur = Some(tr(
                "Entrez l'adresse du serveur et le code à 6 chiffres qu'il affiche.",
                "Enter the server's address and the 6-digit code it shows.",
            )
            .into());
            return;
        }
        self.tache_serveur(
            cx,
            move || pont::verifier_serveur(&adresse, &code).map(|v| (adresse, code, v)),
            |this, v, _| {
                let deja = this.reglages.serveur.as_ref().is_some_and(|c| c.empreinte == v.2.empreinte)
                    || this.reglages.serveurs_annexes.iter().any(|a| a.config.empreinte == v.2.empreinte);
                if deja {
                    this.erreur = Some(tr("Ce serveur est déjà jumelé.", "This server is already paired.").into());
                } else {
                    this.verif_annexe = Some(v);
                }
            },
        );
    }

    /// Step 2: the codes match: pair, ask for its services, route those
    /// the main server lacks.
    fn jumeler_annexe(&mut self, cx: &mut Context<Self>) {
        let Some((adresse, code, v)) = self.verif_annexe.take() else { return };
        self.tache_serveur(
            cx,
            move || {
                let cfg = pont::jumeler(&adresse, &code, &nom_machine(), &v.empreinte)?;
                let services = pont::services_offerts(&cfg).unwrap_or_default();
                Ok((cfg, services))
            },
            |this, (cfg, services), _| {
                let avant = routage(&this.reglages.serveurs_annexes);
                let routes = routes_par_defaut(&services, &this.services_principaux(), &this.reglages.serveurs_annexes);
                this.reglages.serveurs_annexes.push(ServeurAnnexe { config: cfg, nom: String::new(), offerts: services, routes });
                this.ajout_annexe = false;
                this.reglages.garder();
                this.rerouter(avant);
            },
        );
    }

    /// Asks the server again for the services it offers.
    fn actualiser_annexe(&mut self, i: usize, cx: &mut Context<Self>) {
        let Some(cfg) = self.reglages.serveurs_annexes.get(i).map(|a| a.config.clone()) else { return };
        let empreinte = cfg.empreinte.clone();
        self.tache_serveur(
            cx,
            move || pont::services_offerts(&cfg),
            move |this, services, _| {
                let avant = routage(&this.reglages.serveurs_annexes);
                if let Some(a) = this.reglages.serveurs_annexes.iter_mut().find(|a| a.config.empreinte == empreinte)
                    && a.maj_offerts(&services)
                {
                    this.reglages.garder();
                    this.rerouter(avant);
                }
            },
        );
    }

    fn basculer_annexe(&mut self, i: usize, cle: &str) {
        let avant = routage(&self.reglages.serveurs_annexes);
        basculer_route(&mut self.reglages.serveurs_annexes, i, cle);
        self.reglages.garder();
        self.rerouter(avant);
    }

    /// Forgets an extra server (its token included); its services go back
    /// to the main server.
    fn retirer_annexe(&mut self, i: usize) {
        if i >= self.reglages.serveurs_annexes.len() {
            return;
        }
        let avant = routage(&self.reglages.serveurs_annexes);
        self.reglages.serveurs_annexes.remove(i);
        self.etats_annexes.clear();
        self.reglages.garder();
        self.rerouter(avant);
    }

    /// The « Autres serveurs » block of the « Serveur Jasette » settings.
    pub(super) fn annexes_vue(&self, cx: &mut Context<Self>) -> Div {
        let occupe = self.serveur_occupe;
        let mut bloc = div().flex().flex_col().child(
            div()
                .pt(px(22.))
                .pb(px(4.))
                .text_size(px(15.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte)
                .child(tr("Autres serveurs", "Other servers")),
        );
        bloc = bloc.child(div().pb(px(12.)).text_size(px(12.)).text_color(th().texte_pale).child(tr(
            "Un service peut passer par un autre serveur Jasette, par exemple iMessage depuis un Mac. Les favoris, archives et autres marques restent sur le serveur principal.",
            "A service can go through another Jasette server, for example iMessage from a Mac. Favorites, archives and other marks stay on the main server.",
        )));
        for (i, a) in self.reglages.serveurs_annexes.iter().enumerate() {
            let etat = self.etats_annexes.get(i).cloned().flatten();
            let utilise = a.routes.iter().any(|s| a.offerts.contains(s));
            let (texte, couleur) = match &etat {
                Some(e) if e.joignable => (tr("Connecté", "Connected").to_string(), SUCCES),
                Some(e) if e.erreur.is_some() => (tr("Injoignable", "Unreachable").to_string(), DANGER),
                Some(_) => (tr("Connexion…", "Connecting…").to_string(), AVERTI),
                None if utilise => (tr("Connexion…", "Connecting…").to_string(), AVERTI),
                None => (tr("Inutilisé", "Unused").to_string(), TEXTE_PALE),
            };
            let mut carte = div().flex().flex_col().gap(px(10.)).p(px(16.)).child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .child(icone("server", 22., th().accent))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(a.titre()))
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(a.config.adresse.clone())),
                    )
                    .child(
                        div()
                            .flex_none()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(div().size(px(8.)).rounded(rayon(999.)).bg(c(couleur)))
                            .child(div().text_size(px(12.)).text_color(th().texte).child(texte)),
                    ),
            );
            if let Some(err) = etat.as_ref().and_then(|e| e.erreur.clone()).filter(|_| !etat.as_ref().is_some_and(|e| e.joignable)) {
                carte = carte.child(div().text_size(px(12.)).text_color(c(DANGER)).child(err));
            }
            let offerts: Vec<Service> = a.offerts.iter().filter_map(|s| service_de_cle(s)).collect();
            if offerts.is_empty() {
                carte = carte.child(div().text_size(px(13.)).text_color(th().texte_pale).child(tr(
                    "Ce serveur n'offre aucun service.",
                    "This server offers no service.",
                )));
            } else {
                carte = carte.child(div().text_size(px(13.)).text_color(th().texte).child(tr("Utiliser ce serveur pour :", "Use this server for:")));
                for svc in offerts {
                    let actif = a.routes.iter().any(|s| s == svc.cle());
                    carte = carte.child(
                        div()
                            .id(SharedString::from(format!("annexe-{i}-{}", svc.cle())))
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(10.))
                            .py(px(4.))
                            .cursor_pointer()
                            .child(logo(svc, 22.))
                            .child(div().flex_1().min_w(px(0.)).text_color(th().texte_fort).child(svc.nom()))
                            .child(
                                div()
                                    .w(px(44.))
                                    .h(px(26.))
                                    .rounded(rayon(999.))
                                    .p(px(3.))
                                    .flex()
                                    .flex_row()
                                    .when(actif, |d| d.bg(degrade_accent()).justify_end())
                                    .when(!actif, |d| d.bg(ton(ca(TEXTE_PALE, 0.35), c(0x48484a))).justify_start())
                                    .child(div().size(px(20.)).rounded(rayon(999.)).bg(blanc(1.)).shadow(ombre_flottante())),
                            )
                            .when(!occupe, |d| {
                                d.on_click(cx.listener(move |this, _, _, cx| {
                                    this.basculer_annexe(i, svc.cle());
                                    cx.notify();
                                }))
                            }),
                    );
                }
            }
            carte = carte.child(
                div()
                    .flex()
                    .flex_row()
                    .gap(px(10.))
                    .child(bouton_texte(SharedString::from(format!("annexe-maj-{i}")), tr("Actualiser", "Refresh"), ACCENT).when(
                        !occupe,
                        |d| {
                            d.on_click(cx.listener(move |this, _, _, cx| {
                                this.actualiser_annexe(i, cx);
                                cx.notify();
                            }))
                        },
                    ))
                    .child(
                        bouton_texte(SharedString::from(format!("annexe-retirer-{i}")), tr("Retirer ce serveur", "Remove this server"), DANGER)
                            .when(!occupe, |d| {
                                d.on_click(cx.listener(move |this, _, _, cx| {
                                    this.retirer_annexe(i);
                                    cx.notify();
                                }))
                            }),
                    ),
            );
            bloc = bloc.child(groupe().child(carte)).child(div().h(px(12.)));
        }
        let champ = |e: &Entity<InputState>| champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        if let Some((adresse, _, v)) = &self.verif_annexe {
            let code = &v.code_verification;
            let coupe = 3.min(code.len());
            bloc = bloc.child(
                groupe().child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(10.))
                        .p(px(16.))
                        .child(div().text_size(px(13.)).text_color(th().texte).child(format!(
                            "{} {adresse} {}",
                            tr("Le serveur", "Does the server"),
                            tr("affiche-t-il ce code de vérification ?", "show this verification code?")
                        )))
                        .child(div().text_size(px(28.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(format!(
                            "{} {}",
                            &code[..coupe],
                            &code[coupe..]
                        )))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(10.))
                                .child(bouton_texte("annexe-oui", tr("Oui, jumeler", "Yes, pair"), ACCENT).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        this.jumeler_annexe(cx);
                                        cx.notify();
                                    },
                                )))
                                .child(bouton_texte("annexe-non", tr("Non, annuler", "No, cancel"), DANGER).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        this.verif_annexe = None;
                                        this.erreur = Some(
                                            tr(
                                                "Jumelage annulé : les codes ne correspondaient pas.",
                                                "Pairing cancelled: the codes didn't match.",
                                            )
                                            .into(),
                                        );
                                        cx.notify();
                                    },
                                ))),
                        ),
                ),
            );
        } else if self.ajout_annexe {
            bloc = bloc.child(
                groupe().child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(10.))
                        .p(px(16.))
                        .child(div().text_size(px(13.)).text_color(th().texte).child(tr(
                            "Sur l'autre serveur : jasette-serveur --jumeler (ou Réglages > Serveur Jasette > Jumeler un appareil). Entrez ici son adresse et le code affiché.",
                            "On the other server: jasette-serveur --jumeler (or Settings > Jasette server > Pair a device). Enter its address and the code shown here.",
                        )))
                        .child(champ(&self.adresse_annexe))
                        .child(champ(&self.code_annexe))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(10.))
                                .child(bouton_texte("annexe-continuer", tr("Continuer", "Continue"), ACCENT).when(!occupe, |d| {
                                    d.on_click(cx.listener(|this, _, _, cx| {
                                        this.verifier_annexe(cx);
                                        cx.notify();
                                    }))
                                }))
                                .child(bouton_texte("annexe-annuler", tr("Annuler", "Cancel"), DANGER).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        this.ajout_annexe = false;
                                        cx.notify();
                                    },
                                ))),
                        ),
                ),
            );
        } else {
            bloc = bloc.child(div().flex().flex_row().child(
                bouton_texte("annexe-ajouter", tr("Ajouter un serveur", "Add a server"), ACCENT).when(!occupe, |d| {
                    d.on_click(cx.listener(|this, _, window, cx| {
                        this.ajout_annexe = true;
                        this.erreur = None;
                        this.adresse_annexe.update(cx, |s, cx| s.focus(window, cx));
                        cx.notify();
                    }))
                }),
            ));
        }
        bloc
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn routage_sms_du_telephone() {
        let mut ev = json!({"ev":"message","item":{"id":"sms.3","conv":"sms-1.abc","text":"test"}});
        prefixer_meta(&mut ev, Service::Sms);
        let msg: Msg = serde_json::from_value(ev["item"].clone()).unwrap();
        assert!(service_de(&msg.conv) == Service::Sms);
        assert_eq!(msg.id, "sms:sms.3");
        let mut cmd = json!({"cmd":"send","conv":msg.conv,"text":"test","tmp_id":"jasette_12_1"});
        assert!(deprefixer_meta(&mut cmd) == Some(Service::Sms));
        assert_eq!(cmd["conv"], "sms-1.abc");
        assert_eq!(cmd["tmp_id"], "jasette_12_1");
        assert!(Service::Sms.accepte("send") && Service::Sms.accepte("messages"));
        assert!(Service::Sms.accepte("send_media") && Service::Sms.accepte("download") && !Service::Sms.accepte("delete"));
        let mut mms = json!({"ev":"message","item":{"id":"mms.9","conv":"sms-1.abc",
            "attachments":[{"media_id":"sms-1.abc.9.12","mime":"video/mp4","name":"video.mp4"}]}});
        prefixer_meta(&mut mms, Service::Sms);
        let msg: Msg = serde_json::from_value(mms["item"].clone()).unwrap();
        assert!(msg.attachments[0].est_video());
        let mut cmd = json!({"cmd":"download","media_id":msg.attachments[0].media_id});
        assert!(deprefixer_meta(&mut cmd) == Some(Service::Sms));
        assert_eq!(cmd["media_id"], "sms-1.abc.9.12");
    }

    fn annexe(empreinte: &str, offerts: &[&str], routes: &[&str]) -> ServeurAnnexe {
        ServeurAnnexe {
            config: pont::ConfigServeur {
                adresse: format!("{empreinte}.local"),
                empreinte: empreinte.into(),
                jeton: "j".into(),
                nom_appareil: "PC".into(),
            },
            nom: String::new(),
            offerts: offerts.iter().map(|s| s.to_string()).collect(),
            routes: routes.iter().map(|s| s.to_string()).collect(),
        }
    }

    #[test]
    fn prefixe_vers_serveur() {
        let l = vec![annexe("mac", &["imessage", "whatsapp"], &["imessage"]), annexe("pi", &["signal"], &["signal"])];
        assert!(service_de("a:iMessage;-;+15145551234") == Service::IMessage);
        assert_eq!(annexe_de_conv(&l, "a:iMessage;-;+15145551234").map(|a| a.config.empreinte.as_str()), Some("mac"));
        assert_eq!(annexe_de_conv(&l, "s:+15145551234").map(|a| a.config.empreinte.as_str()), Some("pi"));
        // Offered but not chosen, or not prefixed (Google): the main server.
        assert!(annexe_de_conv(&l, "w:5551@s.whatsapp.net").is_none());
        assert!(annexe_de_conv(&l, "12345").is_none());
        assert!(annexe_de_conv(&l, "m:99").is_none());
    }

    #[test]
    fn route_seulement_si_offert() {
        // Chosen, but the server no longer offers it: back to the main server.
        let mut a = annexe("mac", &["imessage"], &["imessage"]);
        assert!(a.sert("imessage"));
        assert!(a.maj_offerts(&[]));
        assert!(!a.sert("imessage"));
        assert!(!a.maj_offerts(&[]));
        let l = vec![a];
        assert!(routage(&l).iter().all(|(_, e)| e.is_empty()));
    }

    #[test]
    fn un_seul_serveur_par_service() {
        let mut l = vec![annexe("a", &["imessage", "signal"], &["imessage"]), annexe("b", &["imessage"], &[])];
        basculer_route(&mut l, 1, "imessage");
        assert!(l[0].routes.is_empty());
        assert_eq!(l[1].routes, vec!["imessage".to_string()]);
        basculer_route(&mut l, 1, "imessage");
        assert!(l.iter().all(|a| a.routes.is_empty()));
        let r = routage(&l);
        assert_eq!(r.len(), SERVICES_META.len() + 1);
    }

    #[test]
    fn routes_proposees() {
        let presents: Vec<String> = ["google", "messenger", "signal"].iter().map(|s| s.to_string()).collect();
        let offerts: Vec<String> = ["signal", "imessage", "inconnu"].iter().map(|s| s.to_string()).collect();
        // Signal is already on the main server; an unknown service is never routed.
        assert_eq!(routes_par_defaut(&offerts, &presents, &[]), vec!["imessage".to_string()]);
        // Already served by another extra server: left to it.
        let autres = vec![annexe("mac", &["imessage"], &["imessage"])];
        assert!(routes_par_defaut(&offerts, &presents, &autres).is_empty());
    }

    #[test]
    fn capacites_imessage() {
        assert!(!Service::IMessage.accepte("react"));
        assert!(!Service::IMessage.accepte("delete"));
        assert!(Service::IMessage.accepte("send"));
        assert!(Service::TikTok.accepte("react") && Service::TikTok.accepte("read") && Service::TikTok.repondable());
        assert!(!Service::TikTok.accepte("delete") && !Service::TikTok.accepte("typing") && !Service::TikTok.cree_groupes());
        assert!(Service::IMessage.accepte("read"));
        assert!(Service::Claude.accepte("send") && Service::Claude.accepte("read"));
        assert!(!Service::Claude.accepte("react") && !Service::Claude.accepte("delete") && !Service::Claude.accepte("login"));
        assert!(service_de("y:claude") == Service::Claude && service_de_cle("claude") == Some(Service::Claude));
        assert!(Service::WhatsApp.accepte("react"));
        assert!(!Service::IMessage.reactions_envoyables());
        assert!(service_de_cle("imessage") == Some(Service::IMessage));
        assert_eq!(Service::IMessage.prefixe(), "a:");
    }

    #[test]
    fn reglages_sans_annexes() {
        // Settings saved before this feature: no extra servers.
        let a: ServeurAnnexe = serde_json::from_value(serde_json::json!({
            "config": {"adresse": "mac", "empreinte": "e", "jeton": "j", "nom_appareil": "PC"}
        }))
        .unwrap();
        assert!(a.routes.is_empty() && a.offerts.is_empty());
        assert_eq!(a.titre(), pont::hote_de("mac"));
    }
}
