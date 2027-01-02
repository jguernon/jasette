//! Bridge events, cache updates and opening conversations.

use super::*;

impl Jasette {
    /// A line from the bridge.
    pub(super) fn nouvelle(&mut self, v: Value) {
        let ev = v.get("ev").and_then(Value::as_str).unwrap_or_default();
        match ev {
            "call" => self.evenement_appel(v),
            "auto_clean" => self.clean_receive(v),
            "state" => {
                let avant = self.etat;
                self.etat = match v.get("state").and_then(Value::as_str).unwrap_or_default() {
                    "unpaired" => {
                        self.emoji = None;
                        // No more phone: we forget its contacts.
                        self.photos_numeros.clear();
                        self.photos_noms.clear();
                        self.contacts_demandes = None;
                        Etat::NonAssocie
                    }
                    "pairing" => Etat::Association,
                    "connecting" => Etat::Connexion,
                    "ready" => {
                        self.qr = None;
                        self.emoji = None;
                        self.ajout_compte = false;
                        Etat::Pret
                    }
                    "phone_offline" => Etat::TelephoneHorsLigne,
                    "reconnecting" => Etat::Reconnexion,
                    _ => self.etat,
                };
                if avant != self.etat {
                    self.banniere_fermee = false;
                }
                // Ready: we ask for the list. The bridge sends it on its own at
                // startup, but a client of a Jasette server that connects
                // later would never get it (the server doesn't replay it).
                if avant != Etat::Pret && self.etat == Etat::Pret {
                    self.commande(json!({"cmd": "conversations", "count": 50}));
                    self.service_pret(Service::GoogleMessages);
                }
            }
            "account" => {
                // Replayed on every (re)connection: only write settings if it changes.
                if let Some(email) = v.get("email").and_then(Value::as_str)
                    && self.reglages.email.as_deref() != Some(email)
                {
                    self.reglages.email = Some(email.to_string());
                    self.reglages.garder();
                }
            }
            "emoji" => self.emoji = v.get("emoji").and_then(Value::as_str).map(str::to_string),
            "qr" => {
                if let Some(data) = v.get("data").and_then(Value::as_str) {
                    self.qr = qrcode::QrCode::new(data.as_bytes()).ok();
                }
            }
            "paired" => {
                self.qr = None;
                self.emoji = None;
                self.etat = Etat::Connexion;
            }
            "conversations" => {
                if let Ok(items) = serde_json::from_value::<Vec<Conv>>(v["items"].clone()) {
                    self.erreur = None;
                    // Google sometimes sends a conversation twice: only one per id.
                    let mut vues = HashSet::new();
                    let items: Vec<Conv> = items.into_iter().filter(|c| vues.insert(c.id.clone())).collect();
                    // Each bridge only replaces its own conversations.
                    let source = SERVICES_META
                        .into_iter()
                        .find(|s| v.get("_service").and_then(Value::as_str) == Some(s.cle()))
                        .unwrap_or(Service::GoogleMessages);
                    let garder = |c: &Conv| service_de(&c.id) != source;
                    let fusion = |anciennes: &mut Vec<Conv>, items: Vec<Conv>| {
                        anciennes.retain(garder);
                        anciennes.extend(items);
                        anciennes.sort_by(|a, b| b.time.cmp(&a.time));
                    };
                    if v.get("folder").and_then(Value::as_str) == Some("archive") || v.get("archive").and_then(Value::as_bool) == Some(true) {
                        fusion(&mut self.archives, items);
                    } else {
                        fusion(&mut self.convs, items);
                        if self.choisie.is_none()
                            && let Some(id) = self.premiere_de_boite()
                        {
                            self.choisir(id);
                        }
                    }
                }
            }
            "conversation" => {
                if let Ok(conv) = serde_json::from_value::<Conv>(v["item"].clone()) {
                    let id = conv.id.clone();
                    self.assistant_recu(&id);
                    self.convs.retain(|c| c.id != id);
                    self.archives.retain(|c| c.id != id);
                    if conv.archived {
                        self.archives.push(conv);
                        self.archives.sort_by(|a, b| b.time.cmp(&a.time));
                    } else {
                        self.convs.push(conv);
                        self.convs.sort_by(|a, b| b.time.cmp(&a.time));
                    }
                    if v.get("open").and_then(Value::as_bool) == Some(true) {
                        // The group just created here: its mood and quick emoji.
                        self.appliquer_groupe_attendu(&id);
                        self.vue = Vue::Tout;
                        self.choisir(id);
                    }
                }
            }
            "avatars_groupe" => {
                if let (Some(conv), Some(membres)) =
                    (v.get("conv").and_then(Value::as_str), v.get("members").and_then(Value::as_array))
                {
                    let liste = membres
                        .iter()
                        .map(|m| {
                            let champ = |k: &str| m.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                            let chemin = champ("path");
                            (champ("name"), champ("color"), (!chemin.is_empty()).then(|| carre(PathBuf::from(chemin))))
                        })
                        .collect::<Vec<_>>();
                    if !liste.is_empty() {
                        self.mosaiques.insert(conv.to_string(), liste);
                    }
                }
            }
            "contacts" => self.contacts_recus(&v),
            "search" => {
                // An already known photo of a found contact: kept for « Nouveau message » (New message).
                if let Some(a) = v["items"].as_array() {
                    for x in a {
                        if let (Some(cle), Some(chemin)) = (
                            x.get("id").and_then(Value::as_str).and_then(cle_numero),
                            x.get("path").and_then(Value::as_str).filter(|p| !p.is_empty()),
                        ) {
                            self.photos_numeros.entry(cle).or_insert_with(|| carre(PathBuf::from(chemin)));
                        }
                    }
                }
                // Phone contacts (Google bridge): ids = numbers, no prefix.
                if v.get("query").and_then(Value::as_str) == Some(self.nouveau_texte.as_str()) {
                    self.resultats_meta.retain(|(id, _)| service_de(id) != Service::GoogleMessages);
                    if let Some(a) = v["items"].as_array() {
                        self.resultats_meta.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("name")?.as_str()?.to_string()))
                        }));
                    }
                }
            }
            "avatar_moi" => {
                if let Some(path) = v.get("path").and_then(Value::as_str) {
                    self.avatar_google = Some(carre(PathBuf::from(path)));
                    // By default, as soon as a photo exists, we take it.
                    if self.reglages.avatar_source.is_empty() {
                        self.reglages.avatar_source = "google".into();
                        self.reglages.garder();
                    }
                }
            }
            "sender_avatar" => {
                let svc = v.get("service").and_then(Value::as_str).unwrap_or_default();
                let svc = std::iter::once(Service::GoogleMessages).chain(SERVICES_META).find(|s| s.cle() == svc);
                if let (Some(svc), Some(id), Some(path)) =
                    (svc, v.get("id").and_then(Value::as_str), v.get("path").and_then(Value::as_str))
                {
                    self.auteurs.insert(format!("{}{id}", svc.prefixe()), carre(PathBuf::from(path)));
                }
            }
            "avatar" => {
                if let (Some(conv), Some(path)) =
                    (v.get("conv").and_then(Value::as_str), v.get("path").and_then(Value::as_str))
                {
                    self.avatars.insert(conv.to_string(), carre(PathBuf::from(path)));
                }
            }
            "media" => {
                let id = v.get("media_id").and_then(Value::as_str).unwrap_or_default().to_string();
                // Discord says whether it's the original; the other bridges only
                // give originals.
                let full = v.get("full").and_then(Value::as_bool).unwrap_or(true);
                self.demandes.remove(&id);
                if full {
                    self.demandes.remove(&cle_original(&id));
                }
                if let Some(path) = v.get("path").and_then(Value::as_str) {
                    let path = PathBuf::from(path);
                    if full {
                        if self.ouvrir_apres.remove(&id) {
                            ouvrir_fichier(&path);
                        }
                        // The large preview showed the thumbnail: the original replaces it.
                        if self.apercu.is_some() && self.apercu.as_ref() == self.medias.get(&id) {
                            self.apercu = Some(path.clone());
                        }
                        self.originaux.insert(id.clone(), path.clone());
                    }
                    if !full || !self.medias.contains_key(&id) {
                        self.calculer_onde(&id, &path);
                        self.medias.insert(id, path);
                    }
                } else {
                    self.demandes.remove(&cle_original(&id));
                    self.ouvrir_apres.remove(&id);
                    self.echecs.insert(id);
                }
            }
            "messages" => {
                let conv = v.get("conv").and_then(Value::as_str).unwrap_or_default().to_string();
                let mut items = lire_messages(&v["items"]);
                let removed: HashSet<_> = items.iter()
                    .filter(|m| m.conv == conv && m.system == "deleted" && !m.id.is_empty())
                    .map(|m| m.id.clone()).collect();
                self.remove_copies(&conv, &removed);
                items.retain(|m| m.system != "deleted" && !removed.contains(&m.id) && !self.auto_clean.removed(m));
                let older = v.get("older").and_then(Value::as_bool).unwrap_or(false);
                let more = v.get("more").and_then(Value::as_bool).unwrap_or(false);
                // The Jasette server's copy (PROTOCOLE.md, §5.8), before the bridge's answer.
                let copie = v.get("cache").and_then(Value::as_bool).unwrap_or(false);
                let frais = self.frais.contains(&conv);
                let liste = self.messages.entry(conv.clone()).or_default();
                if older {
                    let mut nouveaux: Vec<Msg> =
                        items.into_iter().filter(|m| !liste.iter().any(|x| x.id == m.id)).collect();
                    nouveaux.append(liste);
                    *liste = nouveaux;
                } else if copie {
                    // Nothing is lost or doubled (by id); an already up-to-date thread ignores it.
                    if !frais {
                        *liste = cache::fusionner_copie(liste, items);
                        self.descendre = true;
                    }
                } else {
                    // The page is authoritative; local sends not yet confirmed stay.
                    *liste = cache::fusionner_page(liste, items);
                    self.descendre = true;
                    self.frais.insert(conv.clone());
                }
                if !(copie && frais) {
                    self.plus_anciens.insert(conv.clone(), more);
                }
                if self.chargement.as_deref() == Some(conv.as_str()) {
                    self.chargement = None;
                }
                if !older && !copie && self.choisie.as_deref() == Some(conv.as_str()) && self.active {
                    self.marquer_lu(&conv);
                }
                if self.choisie.as_deref() == Some(conv.as_str()) {
                    self.apres_chargement();
                }
            }
            "message" => {
                if let Ok(m) = serde_json::from_value::<Msg>(v["item"].clone()) {
                    if m.system == "deleted" {
                        if !m.id.is_empty() { self.remove_copies(&m.conv, &HashSet::from([m.id])); }
                        return;
                    }
                    if self.auto_clean.removed(&m) { return; }
                    let ouverte = self.choisie.as_deref() == Some(m.conv.as_str());
                    let liste = self.messages.entry(m.conv.clone()).or_default();
                    let nouveau;
                    if let Some(i) = liste
                        .iter()
                        .position(|x| x.id == m.id || (!m.tmp_id.is_empty() && x.tmp_id == m.tmp_id))
                        .or_else(|| cache::local_confirme(liste, &m))
                    {
                        let etait_local = liste[i].id == liste[i].tmp_id;
                        liste[i] = m.clone();
                        nouveau = etait_local && !m.from_me;
                    } else {
                        nouveau = true;
                        liste.push(m.clone());
                        liste.sort_by_key(|x| x.time);
                        if ouverte {
                            self.descendre = true;
                        }
                    }
                    if nouveau && ouverte {
                        // A lone emoji arriving live: its pop (src/pop.rs).
                        pop::arrive(&m.id, &m.text);
                    }
                    if nouveau && !m.from_me {
                        // The message is here: no more "…".
                        self.ecrit_fini(&m.conv);
                        self.son_recu(&m.conv, m.time);
                    }
                    let actif = self.active;
                    if let Some(conv) = self.convs.iter_mut().find(|c| c.id == m.conv) {
                        if nouveau || conv.time <= m.time {
                            // French, like the bridges' (« 📷 Photo »): shown through src/resume.rs.
                            conv.preview = m.apercu_canonique();
                            conv.from_me = m.from_me;
                        }
                        conv.time = conv.time.max(m.time);
                        if nouveau && !m.from_me && !(ouverte && actif) {
                            conv.unread = true;
                            // A mention or a reply to me: an
                            // "@" badge on the Groups tab (§5.13).
                            if conv.large && (m.mentions_me || m.reply_to_me) {
                                self.attention.insert(m.conv.clone());
                            }
                        }
                    }
                    self.convs.sort_by(|a, b| b.time.cmp(&a.time));
                    if ouverte && self.fil_cherche_ouvert {
                        self.recalculer_fil();
                    }
                    // Jasette archives: a received message brings the conversation back to the Inbox.
                    if nouveau && !m.from_me {
                        self.desarchiver_si_recu(&m.conv, m.time);
                    }
                    if nouveau && !m.from_me {
                        if ouverte && self.active {
                            let mut lu = json!({"cmd": "read", "conv": m.conv, "msg": m.id});
                            // Not a gesture: Snapchat must not show « Opened » for it.
                            if service_de(&m.conv) == Service::Snapchat {
                                lu["auto"] = json!(true);
                            }
                            self.commande(lu);
                        } else {
                            self.notifier(&m);
                        }
                    }
                }
            }
            "typing" => self.ecrit_recu(&v),
            "sent" => {
                let tmp = v.get("tmp_id").and_then(Value::as_str).unwrap_or_default();
                #[cfg(target_os = "linux")]
                if let Some(conv) = self.reponses_notif.remove(tmp)
                    && !v.get("ok").and_then(Value::as_bool).unwrap_or(false)
                {
                    self.notifier_echec(&conv);
                }
                if !v.get("ok").and_then(Value::as_bool).unwrap_or(false) {
                    for liste in self.messages.values_mut() {
                        if let Some(m) = liste.iter_mut().find(|m| m.tmp_id == tmp) {
                            m.status = "ÉCHEC".into();
                        }
                    }
                } else if !tmp.is_empty() {
                    // Snapchat: Snap gives our own message back (the echo that
                    // replaces the local bubble) only with its next sync,
                    // sometimes not before the next message: « Envoi… » stayed.
                    for (conv, liste) in self.messages.iter_mut() {
                        if service_de(conv) != Service::Snapchat {
                            continue;
                        }
                        if let Some(m) = liste.iter_mut().find(|m| m.tmp_id == tmp && m.id == tmp) {
                            m.status = "OUTGOING_COMPLETE".into();
                        }
                    }
                }
            }
            // The Jasette server doesn't offer Google Messages: absent, without error.
            "error"
                if v.get("where").and_then(Value::as_str) == Some("serveur")
                    && v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("n'offre pas") || t.contains("non offert")) =>
            {
                self.google_absent = true;
                self.etat = Etat::NonAssocie;
            }
            "error" => {
                let texte = v.get("text").and_then(Value::as_str).unwrap_or_default();
                self.erreur = Some(texte.to_string());
                if v.get("where").and_then(Value::as_str) == Some("messages") {
                    self.chargement = None;
                    self.fil_plus_loin = false;
                    self.cible = None;
                }
            }
            // Meta bridges: a deleted conversation (here, on another device or in the app).
            "deleted" => {
                if let Some(id) = v.get("conv").and_then(Value::as_str).filter(|id| !id.is_empty()) {
                    let id = id.to_string();
                    self.retirer_conversation(&id);
                }
            }
            "pont_ferme" => self.erreur = Some("Le pont s'est arrêté (voir le terminal).".into()),
            _ => {}
        }
    }

    /// Writes the local cache (on a separate thread).
    pub(super) fn garder_cache(&mut self) {
        self.cache_ecrit = Instant::now();
        let sauvegarde = match &mut self.sauvegarde_cache {
            Some(sauvegarde) => sauvegarde,
            place @ None => match cache::Sauvegarde::demarrer() {
                Ok(sauvegarde) => place.insert(sauvegarde),
                Err(e) => {
                    eprintln!("jasette : impossible de lancer la sauvegarde du cache : {e}");
                    return;
                }
            },
        };
        self.cache_sale = false;
        let cache = cache::CacheLocal::faire(
            &source_cache(&self.reglages),
            &self.convs,
            &self.archives,
            &self.messages,
            &self.plus_anciens,
            &self.medias,
            &self.avatars,
        );
        sauvegarde.garder(cache);
    }

    /// A service becomes ready (again): its threads may no longer be up to date
    /// (outage, cache); the open one (or loading: requested
    /// before the bridge was ready) is requested again.
    pub(super) fn service_pret(&mut self, svc: Service) {
        if svc == Service::Claude { self.migrer_assistants(); }
        self.frais.retain(|id| service_de(id) != svc);
        if let Some(id) = self.choisie.clone()
            && service_de(&id) == svc
            && (self.messages.contains_key(&id) || self.chargement.as_deref() == Some(id.as_str()))
        {
            self.clean_query(&id);
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        }
    }

    pub(super) fn choisir(&mut self, id: String) {
        // Switching conversation closes the gallery and the options menu.
        self.galerie = None;
        self.menu_conv = false;
        self.confirmer_suppression = false;
        self.emojis_ouverts = false;
        // Thread search, marks and reactions stay with the previous conversation.
        if self.choisie.as_deref() != Some(id.as_str()) {
            self.fil_cherche_ouvert = false;
            self.fil_requete.clear();
            self.fil_trouves.clear();
            self.fil_courant = None;
            self.fil_plus_loin = false;
            self.cible = None;
            self.surligne = None;
            self.details_heures = self.reglages.heures_messages;
            self.options.reponse = None;
        }
        self.barre_reactions = None;
        self.options.menu = None;
        self.reaction_cible = None;
        if !self.messages.contains_key(&id) {
            // Nothing cached: the loading indicator.
            self.chargement = Some(id.clone());
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        } else if !self.frais.contains(&id) {
            // The cache shows right away; the bridge's answer will merge in
            // (and it is what will mark the conversation as read).
            self.descendre = true;
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        } else {
            self.descendre = true;
            self.marquer_lu(&id);
        }
        self.clean_query(&id);
        self.choisie = Some(id);
    }

    pub(super) fn plus_vieux(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let Some(premier) = self.messages.get(&id).and_then(|l| l.first()).cloned() else { return };
        self.chargement = Some(id.clone());
        self.commande(json!({"cmd": "messages", "conv": id, "count": 60, "before": premier.id, "before_time": premier.time}));
    }
}
