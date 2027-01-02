//! Bridge commands, account state and service sign-in.

use super::*;

impl Jasette {
    /// A command for the bridge of the targeted conversation's (or attachment's) service.
    pub(super) fn commande(&self, mut v: Value) {
        if let Some(svc) = deprefixer_meta(&mut v) {
            self.commande_svc(svc, v);
        } else if let Some(p) = &self.pont {
            p.envoyer(&v);
        }
    }

    /// A command for a specific service's bridge (ids already unprefixed).
    pub(super) fn commande_svc(&self, svc: Service, mut v: Value) {
        let cmd = v.get("cmd").and_then(Value::as_str).unwrap_or_default();
        if !svc.accepte(cmd) || !svc.ouvert_accepte(cmd) {
            return;
        }
        if matches!(cmd, "login" | "login_code" | "login_password" | "pair" | "pair_phone")
            && let Some(cible) = self.cibles_connexion.get(&svc)
        {
            v["compte"] = json!(cible);
        }
        let pont = if svc == Service::GoogleMessages { self.pont.as_ref() } else { self.meta(svc).pont.as_ref() };
        if let Some(p) = pont {
            p.envoyer(&v);
        }
    }

    pub(super) fn demander_conversations(&self, svc: Service) {
        let count = if svc == Service::Sms && self.reglages.chercher_liens_sms() { 250 } else { 50 };
        self.commande_svc(svc, json!({"cmd": "conversations", "count": count}));
    }

    pub(super) fn commande_meta(&self, v: Value) {
        self.commande_svc(Service::Messenger, v);
    }

    /// The account of a service other than Google (Google: Messenger's, never asked).
    pub(super) fn meta(&self, svc: Service) -> &CompteMeta {
        match svc {
            Service::Instagram => &self.instagram,
            Service::Threads => &self.threads,
            Service::WhatsApp => &self.whatsapp,
            Service::Signal => &self.signal,
            Service::X => &self.x,
            Service::Telegram => &self.telegram,
            Service::Bluesky => &self.bluesky,
            Service::Discord => &self.discord,
            Service::Reddit => &self.reddit,
            Service::TikTok => &self.tiktok,
            Service::LinkedIn => &self.linkedin,
            Service::Snapchat => &self.snapchat,
            Service::IMessage => &self.imessage,
            Service::Sms => &self.sms,
            Service::Claude => &self.claude,
            Service::Slack => &self.slack,
            Service::GroupMe => &self.groupme,
            Service::Irc => &self.irc,
            Service::Matrix => &self.matrix,
            Service::Mastodon => &self.mastodon,
            Service::Xmpp => &self.xmpp,
            Service::Zulip => &self.zulip,
            Service::Messenger | Service::GoogleMessages => &self.messenger,
        }
    }

    pub(super) fn meta_mut(&mut self, svc: Service) -> &mut CompteMeta {
        match svc {
            Service::Instagram => &mut self.instagram,
            Service::Threads => &mut self.threads,
            Service::WhatsApp => &mut self.whatsapp,
            Service::Signal => &mut self.signal,
            Service::X => &mut self.x,
            Service::Telegram => &mut self.telegram,
            Service::Bluesky => &mut self.bluesky,
            Service::Discord => &mut self.discord,
            Service::Reddit => &mut self.reddit,
            Service::TikTok => &mut self.tiktok,
            Service::LinkedIn => &mut self.linkedin,
            Service::Snapchat => &mut self.snapchat,
            Service::IMessage => &mut self.imessage,
            Service::Sms => &mut self.sms,
            Service::Claude => &mut self.claude,
            Service::Slack => &mut self.slack,
            Service::GroupMe => &mut self.groupme,
            Service::Irc => &mut self.irc,
            Service::Matrix => &mut self.matrix,
            Service::Mastodon => &mut self.mastodon,
            Service::Xmpp => &mut self.xmpp,
            Service::Zulip => &mut self.zulip,
            Service::Messenger | Service::GoogleMessages => &mut self.messenger,
        }
    }

    /// The services other than Google that exist here (bridge present, or offered by the server).
    pub(super) fn services_presents(&self) -> Vec<Service> {
        self.reglages.services_ordonnes().into_iter().filter(|s| *s != Service::GoogleMessages && !self.meta(*s).absent).collect()
    }

    /// A service's state, Google included.
    pub(super) fn etat_de(&self, svc: Service) -> Etat {
        if svc == Service::GoogleMessages { self.etat } else { self.meta(svc).etat }
    }

    /// Tracks service states for the Accounts summary: since when
    /// each is in its state, those seen connected, the server reachable or
    /// not. True if the summary changes (it also changes with time: 30 s).
    pub(super) fn suivre_services(&mut self) -> bool {
        let maintenant = Instant::now();
        for svc in std::iter::once(Service::GoogleMessages).chain(SERVICES_META) {
            let etat = self.etat_de(svc);
            if self.etats_depuis.get(&svc).is_none_or(|(e, _)| *e != etat) {
                self.etats_depuis.insert(svc, (etat, maintenant));
            }
            if etat == Etat::Pret {
                self.services_connus.insert(svc);
            }
        }
        if self.pont.as_ref().and_then(|p| p.serveur_joignable()) == Some(false) {
            self.serveur_perdu.get_or_insert(maintenant);
        } else {
            self.serveur_perdu = None;
        }
        let resume = Some(self.resume());
        let change = resume != self.resume_vu;
        self.resume_vu = resume;
        change
    }

    /// The services summary. Only counts services seen connected
    /// (in this session, or with conversations kept in
    /// cache), offered by the server and not hidden: a service never
    /// linked (Bluesky never set up) isn't a problem. A
    /// (re)connection is only one after 30 s, so it doesn't flicker.
    pub(super) fn resume(&self) -> Resume {
        if self.serveur_perdu.is_some_and(|t| t.elapsed() >= Duration::from_secs(10)) {
            return Resume::Injoignable;
        }
        let mut soucis = Vec::new();
        let mut en_cours = false;
        for svc in std::iter::once(Service::GoogleMessages).chain(self.services_presents()) {
            if !self.services_connus.contains(&svc) || self.reglages.service_cache(svc) {
                continue;
            }
            let pont = if svc == Service::GoogleMessages { self.pont.as_ref() } else { self.meta(svc).pont.as_ref() };
            if pont.is_none() {
                soucis.push((svc, Souci::PontArrete));
                continue;
            }
            let etat = self.etat_de(svc);
            let long = self
                .etats_depuis
                .get(&svc)
                .is_some_and(|(e, depuis)| *e == etat && depuis.elapsed() >= Duration::from_secs(30));
            match etat {
                Etat::Pret | Etat::Association => {}
                Etat::NonAssocie => soucis.push((svc, Souci::NonConnecte)),
                _ if !long => en_cours = true,
                Etat::TelephoneHorsLigne => soucis.push((svc, Souci::NonConnecte)),
                Etat::Demarrage | Etat::Connexion | Etat::Reconnexion => soucis.push((svc, Souci::Reconnexion)),
            }
        }
        if !soucis.is_empty() {
            Resume::Soucis(soucis)
        } else if en_cours {
            Resume::Verification
        } else {
            Resume::ToutVaBien
        }
    }

    /// Removes from the screen everything that comes from a service (logout).
    pub(super) fn oublier_service(&mut self, svc: Service) {
        // Disconnected on purpose: its absence is no longer a problem.
        self.services_connus.remove(&svc);
        self.convs.retain(|c| service_de(&c.id) != svc);
        self.archives.retain(|c| service_de(&c.id) != svc);
        if self.choisie.as_deref().is_some_and(|c| service_de(c) == svc) {
            self.choisie = None;
        }
    }

    /// Events from a Meta bridge (ids already prefixed).
    pub(super) fn nouvelle_meta(&mut self, svc: Service, v: Value) {
        // Snapchat: its stop states and bilingual texts (src/snapchat.rs).
        let v = if svc == Service::Snapchat {
            match self.snap_evenement(v) {
                Some(v) => v,
                None => return,
            }
        } else {
            v
        };
        if v["ev"] == "compte_connecte" {
            self.cibles_connexion.remove(&svc);
            if self.ajout_service == Some(svc) {
                self.ajout_service = None;
                self.ajout_compte = false;
                self.etape_tg = None;
                self.cookies_x = None;
                self.erreur = None;
            }
            self.meta_mut(svc).qr = None;
            self.meta_mut(svc).code = None;
            self.demander_conversations(svc);
            return;
        }
        if v["ev"] == "comptes" {
            self.comptes_recus(svc, &v);
            if svc != Service::Messenger { return; }
            self.nip_messenger = self.comptes_de(svc).iter().find(|c| c.besoin_cle).map(|c| c.id.clone());
            self.besoin_nip = self.nip_messenger.is_some();
            return;
        }
        // Networks, encryption, OAuth, the channel directory (src/ouverts.rs).
        if (svc.ouvert() || svc.annuaire()) && self.ouverts_evenement(svc, &v) {
            return;
        }
        match v.get("ev").and_then(Value::as_str).unwrap_or_default() {
            "state" => {
                let avant = self.meta(svc).etat;
                let etat = match v.get("state").and_then(Value::as_str).unwrap_or_default() {
                    "unpaired" => Etat::NonAssocie,
                    "pairing" => Etat::Association,
                    "connecting" => Etat::Connexion,
                    "ready" => {
                        if avant != Etat::Pret {
                            self.demander_conversations(svc);
                            self.service_pret(svc);
                        }
                        self.ajout_compte = false;
                        // Not the form of one more account: it closes by itself.
                        if self.ajout_service == Some(svc) && self.ouverts.ajout_vers.is_none() && !self.cibles_connexion.contains_key(&svc) {
                            self.ajout_service = None;
                        }
                        if svc == Service::X {
                            self.cookies_x = None;
                        }
                        Etat::Pret
                    }
                    "reconnecting" => Etat::Reconnexion,
                    "phone_offline" if svc == Service::Sms => {
                        if self.services_connus.contains(&svc) || self.convs.iter().any(|c| service_de(&c.id) == svc) {
                            Etat::TelephoneHorsLigne
                        } else {
                            Etat::NonAssocie
                        }
                    }
                    // iMessage: a macOS permission is missing on the Mac (Full Disk Access…).
                    "permission" => {
                        let cle = if anglais() { "text_en" } else { "text" };
                        if let Some(texte) = v.get(cle).or(v.get("text")).and_then(Value::as_str) {
                            self.erreur = Some(format!("{} : {texte}", svc.court()));
                        }
                        Etat::Connexion
                    }
                    _ => avant,
                };
                if etat != Etat::Pret {
                    // The bridge no longer listens: its presence is worthless now.
                    self.presences.retain(|id, _| service_de(id) != svc);
                }
                let m = self.meta_mut(svc);
                m.etat = etat;
                // The pairing code is no longer needed once connected or abandoned.
                if matches!(etat, Etat::Pret | Etat::NonAssocie) {
                    m.qr = None;
                    m.code = None;
                    if svc == Service::Telegram {
                        self.etape_tg = None;
                        self.indice_tg = None;
                    }
                    if svc == Service::Discord {
                        self.qr_lu_dc = None;
                    }
                }
                if etat == Etat::NonAssocie {
                    self.convs.retain(|c| service_de(&c.id) != svc);
                    self.archives.retain(|c| service_de(&c.id) != svc);
                    // The account is gone: its messages too (and from the local cache).
                    self.messages.retain(|id, _| service_de(id) != svc);
                }
            }
            "paired" => {
                let m = self.meta_mut(svc);
                m.etat = Etat::Connexion;
                m.qr = None;
                m.code = None;
            }
            // WhatsApp and Signal pairing: a renewed QR, or
            // (WhatsApp) the code to type on the phone, which replaces the QRs.
            // Discord: the QR code was scanned; it remains to confirm on the phone.
            "qr_scanned" => {
                self.qr_lu_dc = Some(v.get("name").and_then(Value::as_str).unwrap_or_default().to_string());
            }
            "qr" => {
                if svc == Service::Discord {
                    self.qr_lu_dc = None;
                }
                if let Some(data) = v.get("data").or(v.get("code")).and_then(Value::as_str) {
                    let m = self.meta_mut(svc);
                    m.qr = qrcode::QrCode::new(data.as_bytes()).ok();
                    m.code = None;
                }
            }
            "pair_code" => {
                if let Some(code) = v.get("code").and_then(Value::as_str) {
                    let m = self.meta_mut(svc);
                    m.code = Some(code.to_string());
                    m.qr = None;
                }
            }
            "account" => {
                let m = self.meta_mut(svc);
                m.nom = v.get("name").and_then(Value::as_str).map(str::to_string);
                m.adresse = adresse_compte(&v);
            }
            // Telegram: the next login step (received code, password).
            "login_step" => {
                let etape = v.get("step").and_then(Value::as_str).map(str::to_string);
                if etape.as_deref() == Some("password") {
                    if let Some(h) = v.get("hint").and_then(Value::as_str) {
                        self.indice_tg = Some(h.to_string());
                    }
                } else {
                    self.indice_tg = None;
                }
                self.etape_tg = etape;
                self.meta_mut(svc).qr = None;
            }
            // Telegram: is the application (api_id, api_hash) set?
            "api" => self.api_tg = v.get("set").and_then(Value::as_bool),
            "avatar_moi" => self.meta_mut(svc).avatar = v.get("path").and_then(Value::as_str).map(|p| carre(PathBuf::from(p))),
            "history_pin" => {
                if v.get("needed").and_then(Value::as_bool) == Some(true) {
                    self.nip_messenger = v["compte"].as_str().map(str::to_owned);
                    self.besoin_nip = true;
                } else if v.get("ok").and_then(Value::as_bool) == Some(true) {
                    self.besoin_nip = false;
                } else if let Some(texte) = v.get("text").and_then(Value::as_str) {
                    self.erreur = Some(format!("Messenger : {texte}"));
                }
            }
            "search" => {
                if v.get("query").and_then(Value::as_str) == Some(self.nouveau_texte.as_str()) {
                    // Each service's results add up (prefixed ids).
                    self.resultats_meta.retain(|(id, _)| service_de(id) != svc);
                    self.resultats_compte.retain(|id, _| service_de(id) != svc);
                    if let Some(a) = v["items"].as_array() {
                        self.resultats_compte.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("account")?.as_str()?.to_string()))
                        }));
                        self.resultats_meta.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("name")?.as_str()?.to_string()))
                        }));
                    }
                }
            }
            "search_messages" => {
                if !self.requete_globale.is_empty()
                    && v.get("query").and_then(Value::as_str) == Some(self.requete_globale.as_str())
                {
                    let items = v["items"]
                        .as_array()
                        .map(|a| {
                            a.iter()
                                .filter_map(|x| {
                                    let champ = |k: &str| x.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                                    Some(Trouve {
                                        conv: x.get("conv")?.as_str()?.to_string(),
                                        id: x.get("id")?.as_str()?.to_string(),
                                        text: champ("text"),
                                        sender: champ("sender"),
                                        time: x.get("time").and_then(Value::as_i64).unwrap_or(0),
                                        from_me: x.get("from_me").or(x.get("fromMe")).and_then(Value::as_bool).unwrap_or(false),
                                    })
                                })
                                .collect()
                        })
                        .unwrap_or_default();
                    self.ajouter_trouves(svc, items);
                }
            }
            "presence" => self.presence_recue(&v),
            // « Quoi de neuf ? » (src/notes.rs).
            "note_moi" => self.note_moi_recue(svc, &v),
            "note_result" => self.note_resultat_recu(svc, &v),
            "notes" if svc == Service::Instagram => self.notes_contacts_recues(&v),
            "stories" if matches!(svc, Service::Instagram | Service::Messenger) => self.stories_recues(svc, &v),
            "hello" | "e2ee" => {}
            // A bridge from before global search: it doesn't know it, that's not a failure.
            "error" if v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("search_messages")) => {}
            // The Jasette server doesn't offer this service: it is absent, without error
            // (Messenger and Instagram too: a server may serve iMessage only).
            "error"
                if v.get("where").and_then(Value::as_str) == Some("serveur")
                    && v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("n'offre pas") || t.contains("non offert")) =>
            {
                let m = self.meta_mut(svc);
                m.absent = true;
                m.etat = Etat::NonAssocie;
                if self.ajout_service == Some(svc) {
                    self.ajout_service = None;
                }
            }
            "error" => {
                if self.ajout_service != Some(svc) { self.cibles_connexion.remove(&svc); }
                if let Some(texte) = v.get("text").and_then(Value::as_str) {
                    // No red error for a service never connected, except
                    // while it's being linked (add screen or window open).
                    let m = self.meta(svc);
                    // A failed deletion always shows: the conversation reappears.
                    let suppression = v.get("where").and_then(Value::as_str) == Some("delete");
                    if suppression || m.deja_connu(svc) || m.connexion_ouverte || self.ajout_service == Some(svc) {
                        self.erreur = Some(format!("{} : {texte}", svc.court()));
                    } else {
                        eprintln!("jasette : {} : {texte}", svc.court());
                    }
                }
            }
            // This service's bridge stopped: don't stay "pairing".
            "pont_ferme" => {
                let m = self.meta_mut(svc);
                let connu = m.deja_connu(svc);
                m.pont = None;
                m.etat = Etat::NonAssocie;
                m.qr = None;
                m.code = None;
                if connu || self.ajout_service == Some(svc) {
                    self.erreur = Some(format!("{} : {}", svc.court(), t("le pont s'est arrêté. Relancez Jasette pour réessayer.")));
                } else {
                    eprintln!("jasette : {} : le pont s'est arrêté", svc.court());
                }
            }
            _ => self.nouvelle(v),
        }
    }

    /// Connects a service other than Google. Messenger, Instagram and X: the
    /// login window (on this machine, even through a Jasette server),
    /// whose cookies come back through `connexion`. WhatsApp and Signal:
    /// the pairing screen, with the bridge's QRs (or the server's replay).
    pub(super) fn connecter_meta(&mut self, svc: Service) {
        // Slack, GroupMe and the open protocols: their screen (src/ouverts.rs).
        if svc.ouvert() {
            self.ouverts_connecter(svc);
            return;
        }
        // Snapchat (experimental): the warning first (src/snapchat.rs).
        if svc == Service::Snapchat {
            self.snap_connecter();
            return;
        }
        // Telegram, Bluesky and Discord: their screen (number and code, QR code,
        // handle and app password, or token); nothing is sent yet.
        // iMessage: signed in on the Mac running its Jasette server; nothing to do here.
        if matches!(svc, Service::IMessage | Service::Sms) {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            return;
        }
        if matches!(svc, Service::Telegram | Service::Bluesky | Service::Discord) {
            self.erreur = None;
            self.qr_lu_dc = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            self.etape_tg = None;
            self.indice_tg = None;
            let m = self.meta_mut(svc);
            m.qr = None;
            m.code = None;
            return;
        }
        if matches!(svc, Service::WhatsApp | Service::Signal) {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            let m = self.meta_mut(svc);
            m.qr = None;
            m.code = None;
            self.commande_svc(svc, json!({"cmd": "pair"}));
            return;
        }
        if svc == Service::X {
            self.ajout_service = Some(Service::X);
            self.section = Some(Section::Comptes);
            self.cookies_x = None;
        }
        if self.meta(svc).connexion_ouverte {
            return;
        }
        // TikTok (experimental): the card first, with the risk; its button opens the window.
        if svc == Service::TikTok && !(self.ajout_service == Some(svc) && self.section == Some(Section::Comptes)) {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            return;
        }
        // Reddit, LinkedIn, TikTok and Threads: the site's window; its cookies go to the bridge through `login`.
        if matches!(svc, Service::Reddit | Service::TikTok | Service::LinkedIn | Service::Threads) {
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
        }
        let compte_separe = self.cibles_connexion.contains_key(&svc);
        let (nom, option) = match svc {
            Service::Claude => ("jasette-connexion-dots.py", "--dots"),
            Service::Instagram => ("jasette-connexion-meta.py", "--instagram"),
            Service::X => ("jasette-connexion-x.py", "--sans-code"),
            Service::Reddit => ("jasette-connexion-reddit.py", "--reddit"),
            Service::TikTok => ("jasette-connexion-tiktok.py", "--tiktok"),
            Service::LinkedIn => ("jasette-connexion-linkedin.py", "--linkedin"),
            Service::Threads => ("jasette-connexion-threads.py", "--threads"),
            _ if std::mem::take(&mut self.messenger_par_facebook) => ("jasette-connexion-meta.py", "--facebook"),
            _ => ("jasette-connexion-meta.py", "--messenger"),
        };
        let Some(script) = script_connexion_nomme(nom) else {
            self.erreur = Some(format!("{nom} introuvable"));
            return;
        };
        self.erreur = None;
        self.meta_mut(svc).connexion_ouverte = true;
        let retour = self.meta(svc).connexion.clone();
        #[cfg(target_os = "linux")]
        if svc == Service::Claude {
            let Some(cfg) = serveur_actif(&self.reglages).cloned() else { self.meta_mut(svc).connexion_ouverte = false; return };
            std::thread::spawn(move || {
                let resultat = session_dot(&cfg);
                if let Ok(mut slot) = retour.lock() { *slot = Some(resultat); }
            });
            return;
        }
        std::thread::spawn(move || {
            let mut fenetre = commande_fenetre_connexion();
            if compte_separe { fenetre.env("JASETTE_META_EPHEMERE", "1"); }
            let res = fenetre.arg(&script)
                .arg(option)
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::inherit())
                .output();
            let r = match res {
                Ok(out) => {
                    let texte = String::from_utf8_lossy(&out.stdout);
                    match texte.lines().rev().find_map(|l| serde_json::from_str::<Value>(l).ok()) {
                        Some(v) if v.get("cookies").is_some() => Ok(v),
                        _ => Err(t("Connexion annulée").to_string()),
                    }
                }
                Err(e) => Err(format!("Fenêtre de connexion : {e}")),
            };
            if let Ok(mut slot) = retour.lock() {
                *slot = Some(r);
            }
        });
    }

    /// WhatsApp: « Associer avec un numéro de téléphone » → a code to type on the phone.
    pub(super) fn associer_par_numero(&mut self, cx: &mut Context<Self>) {
        let brut = self.telephone_wa.read(cx).value().trim().to_string();
        let chiffres: String = brut.chars().filter(char::is_ascii_digit).collect();
        if chiffres.len() < 8 || !est_numero(&brut) {
            self.erreur = Some(t("Entrez le numéro complet, avec l'indicatif du pays (ex. : +1 514 555 1234).").into());
            return;
        }
        self.erreur = None;
        self.whatsapp.code = None;
        self.commande_svc(Service::WhatsApp, json!({"cmd": "pair_phone", "number": format!("+{chiffres}")}));
    }

    /// Bluesky: the handle and app password. The bridge only keeps
    /// the session tokens (session.json, 0600), never the password.
    pub(super) fn bs_connecter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let ident = self.ident_bs.read(cx).value().trim().to_string();
        let mdp = self.mdp_bs.read(cx).value().trim().to_string();
        if ident.is_empty() || mdp.is_empty() {
            self.erreur = Some(t("Entrez votre identifiant Bluesky et un mot de passe d'app.").into());
            return;
        }
        self.erreur = None;
        self.mdp_bs.update(cx, |s, cx| s.set_value("", window, cx));
        if !self.cibles_connexion.contains_key(&Service::Bluesky) { self.bluesky.etat = Etat::Association; }
        self.commande_svc(Service::Bluesky, json!({"cmd": "login", "number": ident, "password": mdp}));
    }

    /// Discord: QR code login, to scan in the phone's Discord app
    /// (Settings → Scan QR Code).
    pub(super) fn dc_qr(&mut self) {
        self.erreur = None;
        self.qr_lu_dc = None;
        self.discord.qr = None;
        if !self.cibles_connexion.contains_key(&Service::Discord) { self.discord.etat = Etat::Association; }
        self.commande_svc(Service::Discord, json!({"cmd": "pair"}));
    }

    /// Discord: the account token, pasted by hand. Only the bridge keeps it
    /// (session.json, 0600).
    pub(super) fn dc_connecter_jeton(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let jeton: String = self.jeton_dc.read(cx).value().trim().trim_matches('"').to_string();
        if jeton.len() < 50 || jeton.contains(char::is_whitespace) {
            self.erreur = Some(t("Collez le jeton de votre compte Discord (une longue suite de lettres et de chiffres, avec deux points).").into());
            return;
        }
        self.erreur = None;
        self.jeton_dc.update(cx, |s, cx| s.set_value("", window, cx));
        self.discord.qr = None;
        if !self.cibles_connexion.contains_key(&Service::Discord) { self.discord.etat = Etat::Association; }
        self.commande_svc(Service::Discord, json!({"cmd": "login", "token": jeton}));
    }

    /// Telegram: the number → Telegram sends a code in the app (or by SMS).
    pub(super) fn tg_envoyer_numero(&mut self, cx: &mut Context<Self>) {
        let brut = self.telephone_tg.read(cx).value().trim().to_string();
        let chiffres: String = brut.chars().filter(char::is_ascii_digit).collect();
        if chiffres.len() < 8 || !est_numero(&brut) {
            self.erreur = Some(t("Entrez le numéro complet, avec l'indicatif du pays (ex. : +1 514 555 1234).").into());
            return;
        }
        self.erreur = None;
        self.telegram.qr = None;
        if !self.cibles_connexion.contains_key(&Service::Telegram) { self.telegram.etat = Etat::Association; }
        self.commande_svc(Service::Telegram, json!({"cmd": "login", "number": format!("+{chiffres}")}));
    }

    /// Telegram: the received code.
    pub(super) fn tg_envoyer_code(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let code: String = self.code_tg.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if code.len() < 4 {
            self.erreur = Some(t("Entrez le code reçu dans Telegram.").into());
            return;
        }
        self.erreur = None;
        self.code_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.etape_tg = Some("attente".into());
        self.commande_svc(Service::Telegram, json!({"cmd": "login_code", "code": code}));
    }

    /// Telegram: the password (two-step verification).
    pub(super) fn tg_envoyer_mdp(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let mdp = self.mdp_tg.read(cx).value().to_string();
        if mdp.is_empty() {
            return;
        }
        self.erreur = None;
        self.mdp_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.etape_tg = Some("attente".into());
        self.commande_svc(Service::Telegram, json!({"cmd": "login_password", "password": mdp}));
    }

    /// Telegram: QR code login (Settings → Devices → Link Desktop Device).
    pub(super) fn tg_qr(&mut self) {
        self.erreur = None;
        self.etape_tg = None;
        if !self.cibles_connexion.contains_key(&Service::Telegram) { self.telegram.etat = Etat::Association; }
        self.commande_svc(Service::Telegram, json!({"cmd": "pair"}));
    }

    /// Telegram: the api_id and api_hash of the user's application
    /// (my.telegram.org). Kept by the bridge only (api.json, 0600).
    pub(super) fn tg_enregistrer_api(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let id = self.api_id_tg.read(cx).value().trim().to_string();
        let hash = self.api_hash_tg.read(cx).value().trim().to_lowercase();
        let id_ok = !id.is_empty() && id.len() <= 12 && id.chars().all(|c| c.is_ascii_digit());
        let hash_ok = hash.len() == 32 && hash.chars().all(|c| c.is_ascii_hexdigit());
        if !id_ok || !hash_ok {
            self.erreur = Some(t("L'api_id est un nombre et l'api_hash a 32 caractères (lettres a-f et chiffres).").into());
            return;
        }
        self.erreur = None;
        self.api_hash_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.commande_svc(Service::Telegram, json!({"cmd": "api", "api_id": id, "api_hash": hash}));
    }

    /// Telegram: the explanation and the application fields (api_id, api_hash).
    pub(super) fn bloc_api_telegram(&self, cx: &mut Context<Self>) -> Div {
        let regle = self.api_tg == Some(true);
        div()
            .w_full()
            .flex()
            .flex_col()
            .gap(px(8.))
            .px(px(16.))
            .pb(px(13.))
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte)
                    .child(t("Telegram demande à chaque application son propre identifiant. Créez le vôtre, gratuitement : connectez-vous sur my.telegram.org avec votre numéro, ouvrez « API development tools », remplissez le formulaire (nom et nom court au choix), puis copiez ici l'api_id et l'api_hash. Ils restent sur cet appareil (ou sur votre serveur Jasette).")),
            )
            .child(
                div()
                    .id("tg-mytelegram")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(4.))
                    .text_size(px(13.))
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .child(icone("external-link", 14., th().accent))
                    .child("my.telegram.org")
                    .on_click(|_, _, _| ouvrir_adresse("https://my.telegram.org/apps")),
            )
            .when(regle, |d| {
                d.child(div().text_size(px(12.)).text_color(th().texte_pale).child(t("Application réglée. Pour la changer, entrez un autre api_id et api_hash.")))
            })
            .child(
                div()
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(champ_surface().w(px(110.)).flex_none().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.api_id_tg).appearance(false)))
                    .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.api_hash_tg).appearance(false)))
                    .child(bouton_texte("tg-api", t("Enregistrer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                        this.tg_enregistrer_api(window, cx);
                        cx.notify();
                    }))),
            )
    }

    /// X: sends the x.com cookies and the X Chat code to the bridge (only one try).
    pub(super) fn envoyer_code_x(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let code = self.code_x.read(cx).value().trim().to_string();
        if code.len() != 4 || !code.chars().all(|c| c.is_ascii_digit()) {
            self.erreur = Some(t("Le code X Chat est fait de 4 chiffres.").into());
            return;
        }
        let Some(cookies) = self.cookies_x.take() else { return };
        self.erreur = None;
        self.code_x.update(cx, |s, cx| s.set_value("", window, cx));
        if !self.cibles_connexion.contains_key(&Service::X) { self.x.etat = Etat::Association; }
        self.commande_svc(Service::X, json!({"cmd": "login", "cookies": cookies, "pin": code}));
    }

    /// Opens the Google login window; its cookies come back through `self.connexion`.
    pub(super) fn connecter_google(&mut self) {
        if self.connexion_ouverte {
            return;
        }
        let Some(script) = script_connexion() else {
            self.erreur = Some("jasette-connexion.py introuvable".into());
            return;
        };
        self.erreur = None;
        self.emoji = None;
        self.connexion_ouverte = true;
        let retour = self.connexion.clone();
        std::thread::spawn(move || {
            let res = commande_fenetre_connexion()
                .arg(&script)
                // Run in the page once signed in: the token Google may ask for (pont/botguard.go).
                .env("JASETTE_BOTGUARD_JS", include_str!("../connexion/botguard.js"))
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::inherit())
                .output();
            let r = match res {
                Ok(out) => {
                    let texte = String::from_utf8_lossy(&out.stdout);
                    match texte.lines().rev().find_map(|l| serde_json::from_str::<Value>(l).ok()) {
                        Some(v) if v.get("cookies").is_some() => Ok(v),
                        _ => Err("Connexion annulée".to_string()),
                    }
                }
                Err(e) => Err(format!("Fenêtre de connexion : {e}")),
            };
            if let Ok(mut slot) = retour.lock() {
                *slot = Some(r);
            }
        });
    }
}

// The dedicated window has its own ephemeral sign-in. Keep its response
// inside the pipe, and bind it to the pinned server selected at launch.
#[cfg(target_os = "linux")]
fn session_dot(cfg: &pont::ConfigServeur) -> Result<Value, String> {
    let script = script_connexion_nomme("jasette-connexion-dots.py").ok_or("Connexion Dots indisponible")?;
    let out = commande_fenetre_connexion()
        .arg(script).arg("--dots")
        .env("JASETTE_DOTS_SERVER", &cfg.adresse)
        .stdin(std::process::Stdio::null())
        .output().map_err(|_| "Impossible d’ouvrir la fenêtre de connexion")?;
    let v: Value = serde_json::from_slice(&out.stdout).map_err(|_| t("Connexion annulée"))?;
    if !out.status.success() || !v["session"].is_object() { return Err(t("Connexion annulée").into()); }
    Ok(json!({"session":v["session"],"cible":cfg.empreinte}))
}

#[cfg(target_os = "linux")]
pub(super) fn connecter_dot_seul(deconnecter: bool) -> Result<(), String> {
    let r = Reglages::charger();
    let cfg = serveur_actif(&r).ok_or("Serveur Jasette requis")?;
    if annexes::annexe_de(&r.serveurs_annexes, "claude").is_some() { return Err("Utilise le serveur principal pour Dots".into()); }
    let commande = if deconnecter { json!({"cmd":"dots_logout"}) } else {
        let v = session_dot(cfg)?;
        json!({"cmd":"dots_login","session":v["session"]})
    };
    let pont = Pont::distant(cfg, "claude");
    let debut = std::time::Instant::now();
    let mut envoye = false;
    while debut.elapsed().as_secs() < 90 {
        for event in pont.recevoir() {
            if !envoye && event["ev"] == "state" && event["state"] == "ready" {
                pont.envoyer(&commande);
                envoye = true;
            } else if envoye && event["ev"] == "conversation" && event["item"]["id"] == "assistant:dots"
                && event["item"]["read_only"] == deconnecter { return Ok(()); }
            else if event["ev"] == "error" { return Err("Connexion Dots refusée".into()); }
        }
        std::thread::sleep(std::time::Duration::from_millis(100));
    }
    Err("Le serveur Jasette ne répond pas".into())
}
