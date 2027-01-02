//! The newer bridges: Slack, GroupMe (pont-slack/INTEGRATION.md) and the
//! open protocols IRC, Matrix, Mastodon, XMPP, Zulip (pont-irc/INTEGRATION.md).
//!
//! - what each service can do (edit, retirer, channel directory, reactions);
//! - their login: windows (Slack, GroupMe, Mastodon's OAuth, Matrix SSO) and
//!   forms (IRC networks, Matrix, XMPP, Zulip), the IRC network list
//!   (`reseaux`) and Matrix's recovery key (`chiffrement`);
//! - the « Découvrir » sheet of the Groups tab: the channel directory of
//!   pont-irc/SALONS.md (`serveurs_salons`, `chercher_salons`,
//!   `rejoindre_salon`, `quitter_salon`);
//! - editing and removing my own messages (`edit`, `retirer`).

use super::*;

pub(crate) fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

impl Service {
    /// One of the bridges of this module.
    pub(super) fn ouvert(self) -> bool {
        matches!(
            self,
            Service::Slack | Service::GroupMe | Service::Irc | Service::Matrix | Service::Mastodon | Service::Xmpp | Service::Zulip
        )
    }

    /// Has a channel directory (pont-irc/SALONS.md): « Découvrir ».
    /// WhatsApp: only joining by invite link (no search).
    pub(super) fn annuaire(self) -> bool {
        matches!(self, Service::Irc | Service::Matrix | Service::Xmpp | Service::Zulip | Service::Telegram | Service::WhatsApp)
    }

    /// The directory can be searched (`chercher_salons`, `serveurs_salons`).
    pub(super) fn recherche_salons(self) -> bool {
        self.annuaire() && self != Service::WhatsApp
    }

    /// A joined channel can be left from Jasette (`quitter_salon`).
    pub(super) fn salons_quittables(self) -> bool {
        self.annuaire() && self != Service::WhatsApp
    }

    /// Can I edit my messages (`edit`)?
    pub(super) fn modifiable(self) -> bool {
        matches!(self, Service::Slack | Service::Matrix | Service::Mastodon | Service::Xmpp | Service::Zulip | Service::Threads)
    }

    /// Can I remove my messages (`retirer`)? IRC: when the server has
    /// draft/message-redaction (otherwise the bridge answers an error).
    pub(super) fn retirable(self) -> bool {
        self.ouvert() || self == Service::Threads
    }

    /// The only reactions the service takes, if limited (GroupMe: a like, ❤️).
    pub(super) fn reactions_permises(self) -> Option<&'static [&'static str]> {
        match self {
            Service::GroupMe | Service::Mastodon => Some(&["❤️"]),
            _ => None,
        }
    }

    /// The commands these bridges refuse anyway: not sent.
    pub(super) fn ouvert_accepte(self, cmd: &str) -> bool {
        match cmd {
            "chercher_salons" | "serveurs_salons" => return self.recherche_salons(),
            "rejoindre_salon" => return self.annuaire(),
            "quitter_salon" => return self.salons_quittables(),
            _ => {}
        }
        if !self.ouvert() {
            return match cmd {
                "edit" => self.modifiable(),
                "retirer" => self.retirable(),
                _ => true,
            };
        }
        match cmd {
            "edit" => self.modifiable(),
            "retirer" => self.retirable(),
            "note_set" | "note_clear" | "archive" | "unarchive" => false,
            "delete" => self == Service::Mastodon,
            _ => true,
        }
    }
}

/// An IRC network, from the `reseaux` event (never a password).
#[derive(Clone, Debug, Default)]
pub(crate) struct Reseau {
    pub id: String,
    pub nom: String,
    pub hote: String,
    pub port: i64,
    pub tls: bool,
    pub pseudo: String,
    pub pseudo_actuel: String,
    pub pseudo2: String,
    pub sasl: String,
    pub etat: String,
    pub erreur: String,
}

/// A directory result (`salons` event).
#[derive(Clone, Debug, Default)]
pub(crate) struct Salon {
    pub id: String,
    pub nom: String,
    pub alias: String,
    pub sujet: String,
    pub membres: i64,
    pub rejoint: bool,
    pub cle: bool,
    pub invitation: bool,
    pub lieu: String,
}

/// The open « Découvrir » sheet.
#[derive(Default)]
pub(crate) struct Decouvrir {
    pub svc: Option<Service>,
    /// (id, name, connected) from `serveurs_salons`.
    pub serveurs: Vec<(String, String, bool)>,
    pub serveur: Option<String>,
    pub req: String,
    pub req_serveurs: String,
    pub resultats: Vec<Salon>,
    pub suite: String,
    pub total: i64,
    pub partiel: bool,
    pub cherche: bool,
    pub erreur: Option<String>,
    /// A join waiting for its key: (id or "", name, server).
    pub attente_cle: Option<(String, String, Option<String>)>,
    /// Joins in progress: req → asked id or name.
    pub rejoindre: HashMap<String, String>,
}

pub(crate) struct EtatOuverts {
    // IRC
    pub irc_preset: &'static str,
    pub irc_tls: bool,
    pub irc_hote: Entity<InputState>,
    pub irc_port: Entity<InputState>,
    pub irc_pseudo: Entity<InputState>,
    pub irc_pseudo2: Entity<InputState>,
    pub irc_sasl_user: Entity<InputState>,
    pub irc_sasl_mdp: Entity<InputState>,
    pub irc_mdp_serveur: Entity<InputState>,
    /// The network being edited (« Modifier »), or None for a new one.
    pub irc_modifie: Option<String>,
    pub irc_formulaire: bool,
    /// The bridge refused the network just sent (bad address…): shown in the form, reopened.
    pub irc_erreur: Option<String>,
    pub reseaux: Vec<Reseau>,
    // Matrix
    pub mx_serveur: Entity<InputState>,
    pub mx_user: Entity<InputState>,
    pub mx_mdp: Entity<InputState>,
    pub mx_cle: Entity<InputState>,
    pub mx_besoin_cle: bool,
    pub mx_cle_envoyee: bool,
    pub mx_cle_erreur: Option<String>,
    // Mastodon
    pub md_instance: Entity<InputState>,
    pub md_code: Entity<InputState>,
    pub md_url: Option<String>,
    // XMPP
    pub xm_jid: Entity<InputState>,
    pub xm_mdp: Entity<InputState>,
    pub xm_serveur: Entity<InputState>,
    // Zulip
    pub zu_serveur: Entity<InputState>,
    pub zu_email: Entity<InputState>,
    pub zu_cle: Entity<InputState>,
    pub zu_par_mdp: bool,
    // GroupMe: a token pasted from dev.groupme.com.
    pub gm_jeton: Entity<InputState>,
    // « Découvrir »
    pub dec: Option<Decouvrir>,
    pub dec_texte: Entity<InputState>,
    pub dec_nom: Entity<InputState>,
    pub dec_cle: Entity<InputState>,
    pub seq: u64,
    /// The known accounts of the services that may have several (src/comptes.rs).
    pub comptes: HashMap<Service, Vec<crate::comptes::CompteServ>>,
    /// The open form adds an account (« nouveau ») or signs in again to one (its
    /// id); None: the service's first login. And: is it waiting for an answer?
    pub ajout_vers: Option<String>,
    pub ajout_occupe: bool,
    /// The message being edited: (conversation, message id).
    pub edition: Option<(String, String)>,
    /// A conversation waiting for « Quitter le salon » confirmation.
    pub quitter: Option<String>,
}

/// Instance suggestions for Mastodon.
const INSTANCES: [&str; 4] = ["mastodon.social", "mstdn.ca", "piaille.fr", "mastodon.online"];

impl EtatOuverts {
    pub(crate) fn new(window: &mut Window, cx: &mut Context<Jasette>) -> Self {
        let mut champ = |ph: &'static str, masque: bool| {
            let e = cx.new(|cx| InputState::new(window, cx).placeholder(ph).masked(masque));
            e
        };
        let s = Self {
            irc_preset: "libera",
            irc_tls: true,
            irc_hote: champ(tr("Serveur (ex. : irc.example.org)", "Server (e.g. irc.example.org)"), false),
            irc_port: champ(tr("Port (6697)", "Port (6697)"), false),
            irc_pseudo: champ(tr("Pseudo", "Nickname"), false),
            irc_pseudo2: champ(tr("Pseudo de rechange (facultatif)", "Alternate nickname (optional)"), false),
            irc_sasl_user: champ(tr("Compte NickServ / SASL (facultatif)", "NickServ / SASL account (optional)"), false),
            irc_sasl_mdp: champ(tr("Mot de passe SASL (facultatif)", "SASL password (optional)"), true),
            irc_mdp_serveur: champ(tr("Mot de passe du serveur (facultatif)", "Server password (optional)"), true),
            irc_modifie: None,
            irc_formulaire: false,
            irc_erreur: None,
            reseaux: Vec::new(),
            mx_serveur: champ(tr("Serveur d'accueil (matrix.org)", "Homeserver (matrix.org)"), false),
            mx_user: champ(tr("Identifiant (@vous:matrix.org)", "User (@you:matrix.org)"), false),
            mx_mdp: champ(tr("Mot de passe", "Password"), true),
            mx_cle: champ(tr("Clé de récupération (EsT…)", "Recovery key (EsT…)"), true),
            mx_besoin_cle: false,
            mx_cle_envoyee: false,
            mx_cle_erreur: None,
            md_instance: champ(tr("Instance (ex. : mastodon.social)", "Instance (e.g. mastodon.social)"), false),
            md_code: champ(tr("Code d'autorisation", "Authorization code"), false),
            md_url: None,
            xm_jid: champ(tr("Adresse XMPP (vous@example.org)", "XMPP address (you@example.org)"), false),
            xm_mdp: champ(tr("Mot de passe", "Password"), true),
            xm_serveur: champ(tr("serveur:port (facultatif, avancé)", "server:port (optional, advanced)"), false),
            zu_serveur: champ(tr("Adresse (https://chat.example.org)", "Address (https://chat.example.org)"), false),
            zu_email: champ(tr("Courriel", "Email"), false),
            zu_cle: champ(tr("Clé API", "API key"), true),
            zu_par_mdp: false,
            gm_jeton: champ(tr("Jeton d'accès (dev.groupme.com)", "Access token (dev.groupme.com)"), true),
            dec: None,
            dec_texte: champ(tr("Rechercher des salons", "Search channels"), false),
            dec_nom: champ(tr("Nom exact (#salon, #alias:serveur…)", "Exact name (#channel, #alias:server…)"), false),
            dec_cle: champ(tr("Mot de passe du salon", "Channel password"), true),
            seq: 0,
            comptes: HashMap::new(),
            ajout_vers: None,
            ajout_occupe: false,
            edition: None,
            quitter: None,
        };
        // The search: 400 ms after the last key; Enter right away.
        cx.subscribe_in(&s.dec_texte, window, |this, _state, ev: &InputEvent, _window, cx| match ev {
            InputEvent::Change => {
                this.ouverts.seq += 1;
                let n = this.ouverts.seq;
                cx.spawn(async move |this, cx| {
                    cx.background_executor().timer(Duration::from_millis(400)).await;
                    let _ = this.update(cx, |this, cx| {
                        if this.ouverts.seq == n {
                            this.chercher_salons(true, cx);
                            cx.notify();
                        }
                    });
                })
                .detach();
            }
            InputEvent::PressEnter { .. } => {
                this.ouverts.seq += 1;
                this.chercher_salons(true, cx);
                cx.notify();
            }
            _ => {}
        })
        .detach();
        cx.subscribe_in(&s.dec_nom, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.rejoindre_par_nom(window, cx);
                cx.notify();
            }
        })
        .detach();
        cx.subscribe_in(&s.dec_cle, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.rejoindre_avec_cle(window, cx);
                cx.notify();
            }
        })
        .detach();
        cx.subscribe_in(&s.mx_cle, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.mx_envoyer_cle(window, cx);
                cx.notify();
            }
        })
        .detach();
        cx.subscribe_in(&s.md_code, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.md_envoyer_code(window, cx);
                cx.notify();
            }
        })
        .detach();
        s
    }
}

/// The texts of the directory's error codes (pont-irc/SALONS.md §4).
pub(crate) fn texte_code(code: &str) -> Option<&'static str> {
    Some(match code {
        "introuvable" => tr("Ce salon n'existe pas.", "This channel doesn't exist."),
        "sur_invitation" => tr("Ce salon est sur invitation seulement.", "This channel is invite-only."),
        "banni" => tr("Vous êtes banni de ce salon.", "You are banned from this channel."),
        "inscription_requise" => tr(
            "Ce réseau exige un pseudo enregistré (NickServ) pour ce salon.",
            "This network requires a registered nickname (NickServ) for this channel.",
        ),
        "cle_requise" => tr("Ce salon demande un mot de passe.", "This channel needs a password."),
        "complet" => tr("Ce salon est complet.", "This channel is full."),
        "limite" => tr("Trop de salons ou trop de demandes : réessayez plus tard.", "Too many channels or requests: try again later."),
        "non_connecte" => tr("Ce réseau n'est pas connecté.", "This network isn't connected."),
        "refuse" => tr("Le serveur a refusé.", "The server refused."),
        "non_pris_en_charge" => tr("Ce service n'a pas de salons publics.", "This service has no public channels."),
        "demande_envoyee" => tr(
            "Demande envoyée : un administrateur doit l'accepter.",
            "Request sent: an administrator has to accept it.",
        ),
        "lien_invalide" => tr("Ce lien d'invitation est expiré ou invalide.", "This invite link has expired or is invalid."),
        _ => return None,
    })
}

/// A Matrix homeserver as typed: « matrix.org » (default when empty).
fn serveur_matrix(s: &str) -> String {
    let s = s.trim();
    if s.is_empty() { "matrix.org".into() } else { s.to_string() }
}

/// A network id from a host: « irc.example.org » → « example ».
pub(crate) fn id_reseau(hote: &str) -> String {
    let h = hote.trim().to_lowercase();
    let parts: Vec<&str> = h.split('.').filter(|p| !p.is_empty() && *p != "irc").collect();
    let base = if parts.len() >= 2 { parts[parts.len() - 2] } else { parts.first().copied().unwrap_or("reseau") };
    base.chars().filter(|c| c.is_ascii_alphanumeric() || *c == '-').collect::<String>().chars().take(24).collect::<String>().if_empty("reseau")
}

trait SiVide {
    fn if_empty(self, d: &str) -> String;
}
impl SiVide for String {
    fn if_empty(self, d: &str) -> String {
        if self.is_empty() { d.to_string() } else { self }
    }
}

/// Removes this service's prefix from an id put there by `prefixer_meta`.
fn sans_prefixe(svc: Service, id: &str) -> String {
    id.strip_prefix(svc.prefixe()).unwrap_or(id).to_string()
}

impl Jasette {
    fn champ_val(&self, e: &Entity<InputState>, cx: &App) -> String {
        e.read(cx).value().trim().to_string()
    }

    fn vider(e: &Entity<InputState>, window: &mut Window, cx: &mut Context<Self>) {
        e.update(cx, |s, cx| s.set_value("", window, cx));
    }

    fn nouvelle_req(&mut self) -> String {
        self.ouverts.seq += 1;
        format!("j{}", self.ouverts.seq)
    }

    // ---- Events ----

    /// An event of these bridges that this module handles (ids prefixed).
    /// True: handled, nothing else to do.
    pub(crate) fn ouverts_evenement(&mut self, svc: Service, v: &Value) -> bool {
        let ev = v.get("ev").and_then(Value::as_str).unwrap_or_default();
        let s = |k: &str| v.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
        // Telegram, WhatsApp: only their directory (`salons`, its errors…).
        if !svc.ouvert() {
            let annuaire = matches!(ev, "serveurs_salons" | "salons" | "salon_rejoint" | "salon_quitte")
                || (ev == "error" && matches!(s("where").as_str(), "chercher_salons" | "serveurs_salons" | "rejoindre_salon" | "quitter_salon"));
            if !svc.annuaire() || !annuaire {
                return false;
            }
        }
        match ev {
            "reseaux" if svc == Service::Irc => {
                self.ouverts.reseaux = v["items"]
                    .as_array()
                    .map(|a| {
                        a.iter()
                            .map(|x| {
                                let c = |k: &str| x.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                                Reseau {
                                    id: sans_prefixe(svc, &c("id")),
                                    nom: c("name"),
                                    hote: c("host"),
                                    port: x.get("port").and_then(Value::as_i64).unwrap_or(0),
                                    tls: x.get("tls").and_then(Value::as_bool).unwrap_or(true),
                                    pseudo: c("nick"),
                                    pseudo_actuel: c("current_nick"),
                                    pseudo2: c("alt_nick"),
                                    sasl: x.get("sasl").map(|s| s.as_str().map(str::to_string).unwrap_or_else(|| if s.as_bool() == Some(true) { "1".into() } else { String::new() })).unwrap_or_default(),
                                    etat: c("state"),
                                    erreur: c("error"),
                                }
                            })
                            .collect()
                    })
                    .unwrap_or_default();
                true
            }
            "comptes" => {
                self.comptes_recus(svc, v);
                true
            }
            "paired" if self.ajout_reussi(svc) => true,
            "chiffrement" if svc == Service::Matrix => {
                self.ouverts.mx_besoin_cle = v.get("needs_key").and_then(Value::as_bool).unwrap_or(false);
                true
            }
            "cle_recuperation" if svc == Service::Matrix => {
                self.ouverts.mx_cle_envoyee = false;
                if v.get("ok").and_then(Value::as_bool) == Some(true) {
                    self.ouverts.mx_besoin_cle = false;
                    self.ouverts.mx_cle_erreur = None;
                } else {
                    self.ouverts.mx_cle_erreur =
                        Some(v.get("error").and_then(Value::as_str).unwrap_or(tr("Clé refusée.", "Key refused.")).to_string());
                }
                true
            }
            "login_step" if svc == Service::Mastodon => {
                // Also replayed by the server: the window only opens while
                // the user is on the Mastodon screen, and once per address.
                if s("step") == "oauth" && !s("url").is_empty() {
                    let url = s("url");
                    let neuve = self.ouverts.md_url.as_deref() != Some(url.as_str());
                    self.ouverts.md_url = Some(url.clone());
                    if v.get("compte").is_none() || self.comptes_de(svc).is_empty() {
                        self.mastodon.etat = Etat::Association;
                    }
                    self.ouverts.ajout_occupe = false;
                    if neuve && self.ajout_service == Some(Service::Mastodon) {
                        self.lancer_fenetre(svc, "jasette-connexion-mastodon.py", vec![url]);
                    }
                }
                true
            }
            "serveurs_salons" => {
                let Some(d) = self.ouverts.dec.as_mut().filter(|d| d.svc == Some(svc) && s("req") == d.req_serveurs) else { return true };
                d.serveurs = v["items"]
                    .as_array()
                    .map(|a| {
                        a.iter()
                            .map(|x| {
                                let c = |k: &str| x.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                                (sans_prefixe(svc, &c("id")), c("name"), x.get("connected").and_then(Value::as_bool).unwrap_or(true))
                            })
                            .collect()
                    })
                    .unwrap_or_default();
                if d.serveur.is_none()
                    && let Some(a) = v["items"].as_array()
                {
                    d.serveur = a
                        .iter()
                        .find(|x| x.get("default").and_then(Value::as_bool) == Some(true))
                        .or(a.first())
                        .and_then(|x| x.get("id")?.as_str())
                        .map(|id| sans_prefixe(svc, id));
                }
                true
            }
            "salons" => {
                let Some(d) = self.ouverts.dec.as_mut().filter(|d| d.svc == Some(svc) && s("req") == d.req) else { return true };
                d.cherche = false;
                d.erreur = None;
                if let Some(a) = v["items"].as_array() {
                    d.resultats.extend(a.iter().map(|x| {
                        let c = |k: &str| x.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                        let b = |k: &str| x.get(k).and_then(Value::as_bool).unwrap_or(false);
                        Salon {
                            id: sans_prefixe(svc, &c("id")),
                            nom: c("name"),
                            alias: c("alias"),
                            sujet: c("topic"),
                            membres: x.get("members").and_then(Value::as_i64).unwrap_or(-1),
                            rejoint: b("joined"),
                            cle: b("needs_key"),
                            invitation: b("invite_only"),
                            lieu: c("parent_name"),
                        }
                    }));
                }
                d.suite = s("next");
                d.total = v.get("total").and_then(Value::as_i64).unwrap_or(-1);
                d.partiel = v.get("partial").and_then(Value::as_bool).unwrap_or(false);
                true
            }
            "salon_rejoint" => {
                if let Some(d) = self.ouverts.dec.as_mut() {
                    if let Some(demande) = d.rejoindre.remove(&s("req")) {
                        for r in d.resultats.iter_mut().filter(|r| r.id == demande || r.id == s("id")) {
                            r.rejoint = true;
                        }
                        d.attente_cle = None;
                    }
                }
                true
            }
            "salon_quitte" => {
                if let Some(d) = self.ouverts.dec.as_mut() {
                    let conv = sans_prefixe(svc, &s("conv"));
                    for r in d.resultats.iter_mut().filter(|r| r.id == conv) {
                        r.rejoint = false;
                    }
                }
                true
            }
            "membres" => true,
            "error" => {
                let ou = s("where");
                let code = s("code");
                let attente = v.get("wait").and_then(Value::as_i64).unwrap_or(0);
                let texte = if code == "limite" && attente > 0 {
                    if anglais() {
                        format!("{} asks to wait {attente} s.", svc.court())
                    } else {
                        format!("{} demande d'attendre {attente} s.", svc.court())
                    }
                } else {
                    texte_code(&code).map(str::to_string).unwrap_or_else(|| s("text"))
                };
                match ou.as_str() {
                    "chercher_salons" | "serveurs_salons" | "rejoindre_salon" => {
                        if let Some(d) = self.ouverts.dec.as_mut().filter(|d| d.svc == Some(svc)) {
                            let mine = s("req").is_empty() || s("req") == d.req || s("req") == d.req_serveurs || d.rejoindre.contains_key(&s("req"));
                            if !mine {
                                return true;
                            }
                            d.cherche = false;
                            let demande = d.rejoindre.remove(&s("req"));
                            if ou == "rejoindre_salon" && code == "cle_requise" {
                                let id = demande.clone().unwrap_or_else(|| s("id"));
                                let nom = d.resultats.iter().find(|r| r.id == id).map(|r| r.nom.clone()).unwrap_or_else(|| id.clone());
                                let serveur = d.serveur.clone();
                                d.attente_cle = Some((id, nom, serveur));
                            }
                            d.erreur = Some(texte);
                        } else if !texte.is_empty() {
                            self.erreur = Some(format!("{} : {texte}", svc.court()));
                        }
                        true
                    }
                    "quitter_salon" | "edit" | "retirer" => {
                        if !texte.is_empty() {
                            self.erreur = Some(format!("{} : {texte}", svc.court()));
                        }
                        true
                    }
                    // A network refused (bad address, connection failed): the form
                    // comes back with its fields and the reason, instead of the list.
                    "login" if svc == Service::Irc && !texte.is_empty() => {
                        self.ouverts.irc_erreur = Some(texte);
                        self.ouverts.irc_formulaire = true;
                        self.ajout_service = Some(Service::Irc);
                        true
                    }
                    "cle_recuperation" => {
                        self.ouverts.mx_cle_envoyee = false;
                        self.ouverts.mx_cle_erreur = Some(texte);
                        true
                    }
                    "login" | "login_code" => {
                        // The form comes back, with the reason.
                        self.ouverts.ajout_occupe = false;
                        if svc == Service::Mastodon {
                            self.ouverts.md_url = None;
                        }
                        false
                    }
                    _ => false,
                }
            }
            "state" if svc == Service::Mastodon && s("state") == "ready" && self.ouverts.ajout_vers.is_none() => {
                self.ouverts.md_url = None;
                false
            }
            _ => false,
        }
    }

    // ---- Login ----

    /// « Connecter » for one of these services: its screen; Slack and GroupMe
    /// also open their login window right away.
    pub(crate) fn ouverts_connecter(&mut self, svc: Service) {
        self.erreur = None;
        self.ouverts.ajout_vers = None;
        self.ouverts.ajout_occupe = false;
        self.ajout_service = Some(svc);
        self.section = Some(Section::Comptes);
        match svc {
            Service::Slack => self.lancer_fenetre(svc, "jasette-connexion-slack.py", vec!["--slack".into()]),
            Service::GroupMe => self.lancer_fenetre(svc, "jasette-connexion-groupme.py", vec!["--groupme".into()]),
            Service::Irc => {
                self.ouverts.irc_formulaire = true;
                self.ouverts.irc_modifie = None;
            }
            Service::Mastodon => self.ouverts.md_url = None,
            _ => {}
        }
    }

    /// A login window (connexion/jasette-connexion-*.py, or the Windows and
    /// macOS helpers) whose JSON line comes back through `connexion`.
    pub(crate) fn lancer_fenetre(&mut self, svc: Service, nom: &str, args: Vec<String>) {
        if self.meta(svc).connexion_ouverte {
            return;
        }
        let Some(script) = script_connexion_nomme(nom) else {
            self.erreur = Some(format!("{nom} introuvable"));
            return;
        };
        self.meta_mut(svc).connexion_ouverte = true;
        let retour = self.meta(svc).connexion.clone();
        let separe = self.cibles_connexion.contains_key(&svc);
        std::thread::spawn(move || {
            let mut fenetre = commande_fenetre_connexion();
            if separe { fenetre.env("JASETTE_META_EPHEMERE", "1"); }
            let res = fenetre.arg(&script)
                .args(&args)
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::inherit())
                .output();
            let r = match res {
                Ok(out) => {
                    let texte = String::from_utf8_lossy(&out.stdout);
                    match texte.lines().rev().find_map(|l| serde_json::from_str::<Value>(l).ok()) {
                        Some(v) if v.get("cookies").is_some() || v.get("code").is_some() || v.get("login_token").is_some() => Ok(v),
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

    /// What a login window printed, for these services.
    pub(crate) fn ouverts_retour_fenetre(&mut self, svc: Service, v: Value) {
        match svc {
            Service::Mastodon => {
                if let Some(code) = v.get("code").and_then(Value::as_str) {
                    self.envoyer_connexion(svc, json!({"cmd": "login_code", "code": code}));
                }
            }
            Service::Matrix => {
                if let Some(jeton) = v.get("login_token").and_then(Value::as_str) {
                    let serveur = v.get("server").and_then(Value::as_str).unwrap_or("matrix.org");
                    self.envoyer_connexion(svc, json!({"cmd": "login", "server": serveur, "login_token": jeton}));
                }
            }
            _ => {
                self.meta_mut(svc).etat = Etat::Association;
                self.commande_svc(svc, json!({"cmd": "login", "cookies": v["cookies"], "platform": v["platform"]}));
            }
        }
    }

    fn gm_coller_jeton(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let jeton = self.champ_val(&self.ouverts.gm_jeton.clone(), cx);
        if jeton.len() < 20 || jeton.contains(char::is_whitespace) {
            self.erreur = Some(tr("Collez le jeton d'accès affiché sur dev.groupme.com.", "Paste the access token shown on dev.groupme.com.").into());
            return;
        }
        self.erreur = None;
        Self::vider(&self.ouverts.gm_jeton.clone(), window, cx);
        if !self.cibles_connexion.contains_key(&Service::GroupMe) { self.groupme.etat = Etat::Association; }
        self.commande_svc(Service::GroupMe, json!({"cmd": "login", "token": jeton}));
    }

    /// IRC: the form → `login` (first network) or `ajouter_reseau`.
    fn irc_envoyer(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let o = &self.ouverts;
        let (pseudo, pseudo2, sasl_u, sasl_m, mdp_s, hote, port) = (
            self.champ_val(&o.irc_pseudo, cx),
            self.champ_val(&o.irc_pseudo2, cx),
            self.champ_val(&o.irc_sasl_user, cx),
            o.irc_sasl_mdp.read(cx).value().to_string(),
            o.irc_mdp_serveur.read(cx).value().to_string(),
            self.champ_val(&o.irc_hote, cx),
            self.champ_val(&o.irc_port, cx),
        );
        if pseudo.is_empty() || pseudo.contains(char::is_whitespace) {
            self.erreur = Some(tr("Choisissez un pseudo (sans espace).", "Choose a nickname (no spaces).").into());
            return;
        }
        let mut r = serde_json::Map::new();
        if self.ouverts.irc_preset == "autre" {
            if hote.is_empty() {
                self.erreur = Some(tr("Entrez l'adresse du serveur IRC.", "Enter the IRC server's address.").into());
                return;
            }
            let port: i64 = if port.is_empty() { if self.ouverts.irc_tls { 6697 } else { 6667 } } else {
                match port.parse() {
                    Ok(p) if (1..=65535).contains(&p) => p,
                    _ => {
                        self.erreur = Some(tr("Port invalide.", "Invalid port.").into());
                        return;
                    }
                }
            };
            let id = self.ouverts.irc_modifie.clone().unwrap_or_else(|| id_reseau(&hote));
            r.insert("id".into(), json!(id));
            r.insert("name".into(), json!(hote));
            r.insert("host".into(), json!(hote));
            r.insert("port".into(), json!(port));
            r.insert("tls".into(), json!(self.ouverts.irc_tls));
        } else {
            let p = self.ouverts.irc_preset;
            r.insert("id".into(), json!(self.ouverts.irc_modifie.clone().unwrap_or_else(|| p.to_string())));
            r.insert("preset".into(), json!(p));
        }
        r.insert("nick".into(), json!(pseudo));
        if !pseudo2.is_empty() {
            r.insert("alt_nick".into(), json!(pseudo2));
        }
        if !sasl_u.is_empty() {
            r.insert("sasl_user".into(), json!(sasl_u));
        }
        if !sasl_m.is_empty() {
            r.insert("sasl_password".into(), json!(sasl_m));
        }
        if !mdp_s.is_empty() {
            r.insert("server_password".into(), json!(mdp_s));
        }
        let cmd = if self.irc.connecte() { "ajouter_reseau" } else { "login" };
        self.erreur = None;
        self.ouverts.irc_erreur = None;
        for e in [self.ouverts.irc_sasl_mdp.clone(), self.ouverts.irc_mdp_serveur.clone()] {
            Self::vider(&e, window, cx);
        }
        if !self.irc.connecte() {
            self.irc.etat = Etat::Association;
        }
        self.ouverts.irc_formulaire = false;
        self.ouverts.irc_modifie = None;
        // Already connected: the network shows in Comptes with its state.
        if cmd == "ajouter_reseau" {
            self.ajout_service = None;
        }
        self.commande_svc(Service::Irc, json!({"cmd": cmd, "reseau": Value::Object(r)}));
    }

    /// IRC: « Modifier » a network: the form, filled (passwords stay blank:
    /// the bridge keeps the SASL one if the account doesn't change).
    fn irc_modifier(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(r) = self.ouverts.reseaux.iter().find(|r| r.id == id).cloned() else { return };
        let preset = match r.id.as_str() {
            "libera" if r.hote.is_empty() || r.hote.contains("libera") => "libera",
            "oftc" if r.hote.is_empty() || r.hote.contains("oftc") => "oftc",
            _ => "autre",
        };
        self.ouverts.irc_preset = preset;
        self.ouverts.irc_tls = r.tls;
        self.ouverts.irc_modifie = Some(r.id.clone());
        self.ouverts.irc_formulaire = true;
        let valeurs = [
            (self.ouverts.irc_hote.clone(), r.hote.clone()),
            (self.ouverts.irc_port.clone(), if r.port > 0 { r.port.to_string() } else { String::new() }),
            (self.ouverts.irc_pseudo.clone(), r.pseudo.clone()),
            (self.ouverts.irc_pseudo2.clone(), r.pseudo2.clone()),
            (self.ouverts.irc_sasl_user.clone(), if r.sasl == "1" { String::new() } else { r.sasl.clone() }),
        ];
        for (e, v) in valeurs {
            e.update(cx, |s, cx| s.set_value(v, window, cx));
        }
        self.ajout_service = Some(Service::Irc);
        self.section = Some(Section::Comptes);
    }

    fn mx_connecter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let serveur = serveur_matrix(&self.champ_val(&self.ouverts.mx_serveur.clone(), cx));
        let user = self.champ_val(&self.ouverts.mx_user.clone(), cx);
        let mdp = self.ouverts.mx_mdp.read(cx).value().to_string();
        if user.is_empty() || mdp.is_empty() {
            self.erreur = Some(tr("Entrez votre identifiant Matrix et votre mot de passe.", "Enter your Matrix user and password.").into());
            return;
        }
        self.erreur = None;
        Self::vider(&self.ouverts.mx_mdp.clone(), window, cx);
        self.envoyer_connexion(Service::Matrix, json!({"cmd": "login", "server": serveur, "user": user, "password": mdp}));
    }

    fn mx_sso(&mut self, cx: &mut Context<Self>) {
        let serveur = serveur_matrix(&self.champ_val(&self.ouverts.mx_serveur.clone(), cx));
        self.erreur = None;
        self.lancer_fenetre(Service::Matrix, "jasette-connexion-matrix.py", vec![serveur]);
    }

    fn mx_envoyer_cle(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let cle = self.ouverts.mx_cle.read(cx).value().trim().to_string();
        if cle.is_empty() {
            return;
        }
        Self::vider(&self.ouverts.mx_cle.clone(), window, cx);
        self.ouverts.mx_cle_envoyee = true;
        self.ouverts.mx_cle_erreur = None;
        self.commande_svc(Service::Matrix, json!({"cmd": "cle_recuperation", "key": cle}));
    }

    fn md_connecter(&mut self, instance: Option<&str>, cx: &mut Context<Self>) {
        let saisie = self.champ_val(&self.ouverts.md_instance.clone(), cx);
        let brut = instance.map(str::to_string).unwrap_or(saisie);
        let serveur = brut.trim().trim_start_matches("https://").trim_end_matches('/').trim_start_matches('@').to_string();
        // « @vous@instance »: the instance.
        let serveur = serveur.rsplit('@').next().unwrap_or_default().to_string();
        if serveur.is_empty() || !serveur.contains('.') {
            self.erreur = Some(tr("Entrez l'adresse de votre instance (ex. : mastodon.social).", "Enter your instance's address (e.g. mastodon.social).").into());
            return;
        }
        self.erreur = None;
        self.ouverts.md_url = None;
        self.envoyer_connexion(Service::Mastodon, json!({"cmd": "login", "server": serveur}));
    }

    fn md_envoyer_code(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let code = self.champ_val(&self.ouverts.md_code.clone(), cx);
        if code.is_empty() {
            return;
        }
        Self::vider(&self.ouverts.md_code.clone(), window, cx);
        self.erreur = None;
        self.envoyer_connexion(Service::Mastodon, json!({"cmd": "login_code", "code": code}));
    }

    fn xm_connecter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let jid = self.champ_val(&self.ouverts.xm_jid.clone(), cx);
        let mdp = self.ouverts.xm_mdp.read(cx).value().to_string();
        let serveur = self.champ_val(&self.ouverts.xm_serveur.clone(), cx);
        if !jid.contains('@') || mdp.is_empty() {
            self.erreur = Some(tr("Entrez votre adresse XMPP (vous@serveur) et votre mot de passe.", "Enter your XMPP address (you@server) and password.").into());
            return;
        }
        self.erreur = None;
        Self::vider(&self.ouverts.xm_mdp.clone(), window, cx);
        let mut cmd = json!({"cmd": "login", "jid": jid, "password": mdp});
        if !serveur.is_empty() {
            cmd["server"] = json!(serveur);
        }
        self.envoyer_connexion(Service::Xmpp, cmd);
    }

    fn zu_connecter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let mut serveur = self.champ_val(&self.ouverts.zu_serveur.clone(), cx);
        let email = self.champ_val(&self.ouverts.zu_email.clone(), cx);
        let cle = self.ouverts.zu_cle.read(cx).value().trim().to_string();
        if serveur.is_empty() || !email.contains('@') || cle.is_empty() {
            self.erreur = Some(tr("Entrez l'adresse de l'organisation, votre courriel et votre clé API (ou mot de passe).", "Enter the organization's address, your email and your API key (or password).").into());
            return;
        }
        if !serveur.starts_with("https://") {
            serveur = format!("https://{}", serveur.trim_start_matches("http://"));
        }
        self.erreur = None;
        Self::vider(&self.ouverts.zu_cle.clone(), window, cx);
        let champ = if self.ouverts.zu_par_mdp { "password" } else { "api_key" };
        self.envoyer_connexion(Service::Zulip, json!({"cmd": "login", "server": serveur, "email": email, champ: cle}));
    }

    // ---- Screens (Comptes) ----

    /// The add screen's content for these services.
    pub(crate) fn ouverts_ecran(&self, svc: Service, mut carte: Div, cx: &mut Context<Self>) -> Div {
        let compte = self.meta(svc);
        let texte = |s: &str| div().text_center().text_size(px(13.)).text_color(th().texte).child(s.to_string());
        let note = |s: &str| div().text_center().text_size(px(12.)).text_color(th().texte_pale).child(s.to_string());
        let attente = |s: &str| div().mt(px(10.)).text_color(th().texte).child(s.to_string());
        let champ = |e: &Entity<InputState>| champ_surface().w_full().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        let occupe = self.connexion_occupee(svc);
        match svc {
            Service::Slack => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente(tr("Connectez-vous dans la fenêtre Slack, puis « Terminer »…", "Sign in in the Slack window, then « Terminer »…")));
                } else if occupe {
                    carte = carte.child(attente(tr("Connexion à Slack…", "Connecting to Slack…")));
                } else {
                    carte = carte
                        .child(texte(tr(
                            "Jasette lit et envoie vos messages Slack (messages directs, groupes et salons). Connectez-vous à vos espaces de travail dans la fenêtre qui s'ouvre (vous pouvez en ouvrir plusieurs), puis cliquez « Terminer ».",
                            "Jasette reads and sends your Slack messages (direct messages, groups and channels). Sign in to your workspaces in the window that opens (you can open several), then click « Terminer ».",
                        )))
                        .child(Self::bouton_principal("sl-fenetre", tr("Se connecter à Slack", "Sign in to Slack")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.lancer_fenetre(Service::Slack, "jasette-connexion-slack.py", vec!["--slack".into()]);
                            cx.notify();
                        })));
                }
                carte = carte.child(note(tr(
                    "Une session comme dans le navigateur : l'administrateur de l'espace peut interdire les clients tiers. Jasette n'agit que sur vos actions.",
                    "A session like the browser's: the workspace admin may forbid third-party clients. Jasette only acts on your actions.",
                )));
            }
            Service::GroupMe => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente(tr("Connectez-vous dans la fenêtre GroupMe…", "Sign in in the GroupMe window…")));
                } else if occupe {
                    carte = carte.child(attente(tr("Connexion à GroupMe…", "Connecting to GroupMe…")));
                } else {
                    carte = carte
                        .child(texte(tr("Jasette lit et envoie vos groupes et messages directs GroupMe.", "Jasette reads and sends your GroupMe groups and direct messages.")))
                        .child(Self::bouton_principal("gm-fenetre", tr("Se connecter à GroupMe", "Sign in to GroupMe")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.lancer_fenetre(Service::GroupMe, "jasette-connexion-groupme.py", vec!["--groupme".into()]);
                            cx.notify();
                        })));
                }
                carte = carte
                    .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                    .child(texte(tr("Ou collez le jeton d'accès affiché sur dev.groupme.com (« Access Token »).", "Or paste the access token shown on dev.groupme.com (« Access Token »).")))
                    .child(
                        div()
                            .w_full()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.ouverts.gm_jeton).appearance(false)))
                            .child(bouton_texte("gm-jeton", tr("Se connecter", "Sign in"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                this.gm_coller_jeton(window, cx);
                                cx.notify();
                            }))),
                    );
            }
            Service::Irc => {
                if occupe && !self.irc.connecte() {
                    carte = carte.child(attente(tr("Connexion au réseau IRC…", "Connecting to the IRC network…")));
                } else {
                    carte = carte.child(texte(tr(
                        "Choisissez un réseau et un pseudo. Le compte NickServ (SASL) est facultatif, mais certains salons l'exigent.",
                        "Pick a network and a nickname. A NickServ account (SASL) is optional, but some channels require one.",
                    )));
                    carte = carte.child(self.formulaire_irc(cx));
                }
            }
            Service::Matrix => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente(tr("Connectez-vous dans la fenêtre de votre serveur…", "Sign in in your server's window…")));
                } else if occupe {
                    carte = carte.child(attente(tr("Connexion à Matrix…", "Connecting to Matrix…")));
                } else {
                    carte = carte
                        .child(texte(tr(
                            "Jasette est un appareil de plus de votre compte Matrix (chiffrement de bout en bout compris).",
                            "Jasette is one more device of your Matrix account (end-to-end encryption included).",
                        )))
                        .child(champ(&self.ouverts.mx_serveur))
                        .child(champ(&self.ouverts.mx_user))
                        .child(champ(&self.ouverts.mx_mdp))
                        .child(Self::bouton_principal("mx-connecter", tr("Se connecter", "Sign in")).on_click(cx.listener(|this, _, window, cx| {
                            this.mx_connecter(window, cx);
                            cx.notify();
                        })))
                        .child(bouton_texte("mx-sso", tr("Se connecter avec l'authentification unique (SSO)", "Sign in with single sign-on (SSO)"), ACCENT).on_click(
                            cx.listener(|this, _, _, cx| {
                                this.mx_sso(cx);
                                cx.notify();
                            }),
                        ));
                }
            }
            Service::Mastodon => {
                if let Some(url) = self.ouverts.md_url.clone() {
                    let u = url.clone();
                    carte = carte
                        .child(texte(if compte.connexion_ouverte {
                            tr("Autorisez Jasette dans la fenêtre de votre instance…", "Authorize Jasette in your instance's window…")
                        } else {
                            tr("Autorisez Jasette sur votre instance, puis collez le code affiché.", "Authorize Jasette on your instance, then paste the code shown.")
                        }))
                        .child(
                            div()
                                .id("md-ouvrir")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(4.))
                                .text_size(px(13.))
                                .text_color(th().accent)
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.7))
                                .child(icone("external-link", 14., th().accent))
                                .child(tr("Ouvrir dans le navigateur", "Open in the browser"))
                                .on_click(move |_, _, _| ouvrir_adresse(&u)),
                        )
                        .child(
                            div().w_full().flex().flex_row().items_center().gap(px(8.)).child(
                                champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.ouverts.md_code).appearance(false)),
                            ).child(bouton_texte("md-code", tr("Continuer", "Continue"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                this.md_envoyer_code(window, cx);
                                cx.notify();
                            }))),
                        );
                } else if occupe {
                    carte = carte.child(attente(tr("Connexion à l'instance…", "Connecting to the instance…")));
                } else {
                    let mut suggestions = div().flex().flex_row().flex_wrap().justify_center().gap(px(6.));
                    for i in INSTANCES {
                        suggestions = suggestions.child(bouton_texte(SharedString::from(format!("md-{i}")), i, ACCENT).on_click(cx.listener(move |this, _, _, cx| {
                            this.md_connecter(Some(i), cx);
                            cx.notify();
                        })));
                    }
                    carte = carte
                        .child(texte(tr(
                            "Jasette montre vos messages directs Mastodon (pas le fil public). Entrez votre instance : elle vous demandera d'autoriser Jasette.",
                            "Jasette shows your Mastodon direct messages (not the public timeline). Enter your instance: it will ask you to authorize Jasette.",
                        )))
                        .child(champ(&self.ouverts.md_instance))
                        .child(suggestions)
                        .child(Self::bouton_principal("md-connecter", tr("Continuer", "Continue")).on_click(cx.listener(|this, _, _, cx| {
                            this.md_connecter(None, cx);
                            cx.notify();
                        })));
                }
            }
            Service::Xmpp => {
                if occupe {
                    carte = carte.child(attente(tr("Connexion au serveur XMPP…", "Connecting to the XMPP server…")));
                } else {
                    carte = carte
                        .child(texte(tr("Votre adresse XMPP (Jabber) et son mot de passe.", "Your XMPP (Jabber) address and its password.")))
                        .child(champ(&self.ouverts.xm_jid))
                        .child(champ(&self.ouverts.xm_mdp))
                        .child(champ(&self.ouverts.xm_serveur))
                        .child(Self::bouton_principal("xm-connecter", tr("Se connecter", "Sign in")).on_click(cx.listener(|this, _, window, cx| {
                            this.xm_connecter(window, cx);
                            cx.notify();
                        })));
                }
                carte = carte.child(note(tr(
                    "Le chiffrement OMEMO n'est pas encore pris en charge : ces messages s'affichent comme chiffrés.",
                    "OMEMO encryption isn't supported yet: those messages show as encrypted.",
                )));
            }
            Service::Zulip => {
                if occupe {
                    carte = carte.child(attente(tr("Connexion à Zulip…", "Connecting to Zulip…")));
                } else {
                    let par_mdp = self.ouverts.zu_par_mdp;
                    carte = carte
                        .child(texte(if par_mdp {
                            tr("Votre mot de passe sert une fois à obtenir la clé API ; il n'est pas gardé.", "Your password is used once to get the API key; it isn't kept.")
                        } else {
                            tr("La clé API : dans Zulip, Paramètres personnels → Compte et confidentialité → Clé API.", "The API key: in Zulip, Personal settings → Account & privacy → API key.")
                        }))
                        .child(champ(&self.ouverts.zu_serveur))
                        .child(champ(&self.ouverts.zu_email))
                        .child(champ(&self.ouverts.zu_cle))
                        .child(
                            div()
                                .id("zu-mode")
                                .text_size(px(13.))
                                .text_color(th().accent)
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.7))
                                .child(if par_mdp { tr("Utiliser une clé API", "Use an API key") } else { tr("Utiliser mon mot de passe", "Use my password") })
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.ouverts.zu_par_mdp = !this.ouverts.zu_par_mdp;
                                    cx.notify();
                                })),
                        )
                        .child(Self::bouton_principal("zu-connecter", tr("Se connecter", "Sign in")).on_click(cx.listener(|this, _, window, cx| {
                            this.zu_connecter(window, cx);
                            cx.notify();
                        })));
                }
            }
            _ => {}
        }
        carte
    }

    /// The IRC network form (new network, or « Modifier »).
    fn formulaire_irc(&self, cx: &mut Context<Self>) -> Div {
        let o = &self.ouverts;
        let champ = |e: &Entity<InputState>| champ_surface().w_full().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        let mut presets = div().flex().flex_row().gap(px(6.)).justify_center();
        for (id, nom) in [("libera", "Libera.Chat"), ("oftc", "OFTC"), ("autre", tr("Autre serveur", "Other server"))] {
            let choisi = o.irc_preset == id;
            presets = presets.child(
                div()
                    .id(SharedString::from(format!("irc-preset-{id}")))
                    .px(px(12.))
                    .py(px(6.))
                    .rounded(rayon(999.))
                    .text_size(px(13.))
                    .cursor_pointer()
                    .border_1()
                    .border_color(if choisi { th().accent } else { th().trait_fin })
                    .when(choisi, |d| d.bg(alpha(th().accent, 0.15)).text_color(th().texte_fort))
                    .when(!choisi, |d| d.text_color(th().texte).hover(|s| s.bg(th().survol)))
                    .child(nom)
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouverts.irc_preset = id;
                        cx.notify();
                    })),
            );
        }
        let mut f = div().w_full().flex().flex_col().gap(px(8.)).items_center();
        if let Some(id) = &o.irc_modifie {
            f = f.child(div().text_size(px(13.)).text_color(th().texte_fort).child(format!("{} « {id} »", tr("Modifier le réseau", "Edit network"))));
        }
        f = f.child(presets);
        if let Some(e) = &o.irc_erreur {
            f = f.child(div().w_full().text_size(px(13.)).text_color(th().danger).child(e.clone()));
        }
        if o.irc_preset == "autre" {
            let tls = o.irc_tls;
            f = f.child(champ(&o.irc_hote)).child(
                div()
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&o.irc_port).appearance(false)))
                    .child(
                        div()
                            .id("irc-tls")
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .px(px(10.))
                            .py(px(6.))
                            .rounded(rayon(10.))
                            .cursor_pointer()
                            .hover(|s| s.bg(th().survol))
                            .child(icone(if tls { "lock" } else { "lock-open" }, 15., if tls { th().succes } else { th().texte_pale }))
                            .child(div().text_size(px(13.)).text_color(th().texte).child(if tls { "TLS" } else { tr("Sans TLS", "No TLS") }))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.ouverts.irc_tls = !this.ouverts.irc_tls;
                                cx.notify();
                            })),
                    ),
            );
        }
        f = f
            .child(champ(&o.irc_pseudo))
            .child(champ(&o.irc_pseudo2))
            .child(champ(&o.irc_sasl_user))
            .child(champ(&o.irc_sasl_mdp))
            .when(o.irc_preset == "autre", |d| d.child(champ(&o.irc_mdp_serveur)))
            .child(
                Self::bouton_principal(
                    "irc-envoyer",
                    if o.irc_modifie.is_some() { tr("Enregistrer", "Save") } else if self.irc.connecte() { tr("Ajouter le réseau", "Add network") } else { tr("Se connecter", "Connect") },
                )
                .on_click(cx.listener(|this, _, window, cx| {
                    this.irc_envoyer(window, cx);
                    cx.notify();
                })),
            );
        f
    }

    /// Under a service's row in Comptes: IRC's networks, Matrix's recovery key.
    pub(crate) fn ouverts_compte_extra(&self, svc: Service, cx: &mut Context<Self>) -> Option<AnyElement> {
        match svc {
            Service::Irc if self.irc.connecte() || !self.ouverts.reseaux.is_empty() => {
                let mut l = div().flex().flex_col().gap(px(4.)).px(px(16.)).pb(px(12.)).pl(px(70.));
                for r in &self.ouverts.reseaux {
                    let couleur = match r.etat.as_str() {
                        "connecte" => c(0x34c759),
                        "connexion" => c(AVERTI),
                        "erreur" => th().danger,
                        _ => th().texte_pale,
                    };
                    let pseudo = if r.pseudo_actuel.is_empty() { r.pseudo.clone() } else { r.pseudo_actuel.clone() };
                    let detail = if r.erreur.is_empty() { pseudo } else { format!("{pseudo} · {}", r.erreur) };
                    let (id_m, id_r) = (r.id.clone(), r.id.clone());
                    l = l.child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(div().flex_none().size(px(8.)).rounded(px(8.)).bg(couleur))
                            .child(
                                div()
                                    .flex_1()
                                    .min_w(px(0.))
                                    .flex()
                                    .flex_col()
                                    .child(div().text_size(px(13.)).text_color(th().texte_fort).child(if r.nom.is_empty() { r.id.clone() } else { r.nom.clone() }))
                                    .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                            )
                            .child(bouton_texte(SharedString::from(format!("irc-mod-{}", r.id)), tr("Modifier", "Edit"), ACCENT).on_click(cx.listener(
                                move |this, _, window, cx| {
                                    this.irc_modifier(&id_m, window, cx);
                                    cx.notify();
                                },
                            )))
                            .child(bouton_texte(SharedString::from(format!("irc-ret-{}", r.id)), tr("Retirer", "Remove"), DANGER).on_click(cx.listener(
                                move |this, _, _, cx| {
                                    this.commande_svc(Service::Irc, json!({"cmd": "retirer_reseau", "id": id_r}));
                                    cx.notify();
                                },
                            ))),
                    );
                }
                l = l.child(
                    div()
                        .id("irc-ajouter-reseau")
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.))
                        .pt(px(4.))
                        .text_size(px(13.))
                        .text_color(th().accent)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .child(icone("plus", 14., th().accent))
                        .child(tr("Ajouter un réseau", "Add a network"))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.ouverts_connecter(Service::Irc);
                            cx.notify();
                        })),
                );
                Some(l.into_any_element())
            }
            Service::Matrix if self.matrix.connecte() && self.ouverts.mx_besoin_cle => Some(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .px(px(16.))
                    .pb(px(13.))
                    .child(div().text_size(px(12.)).text_color(th().texte).child(tr(
                        "Saisir la clé de récupération : elle débloque vos anciens messages chiffrés et vérifie Jasette (Element : Paramètres → Sécurité).",
                        "Enter the recovery key: it unlocks your older encrypted messages and verifies Jasette (Element: Settings → Security).",
                    )))
                    .when_some(
                        // Several accounts: the one the key is for.
                        self.comptes_de(svc).iter().find(|c| c.besoin_cle && self.plusieurs_comptes(svc)).map(|c| c.etiquette().to_string()),
                        |d, a| d.child(div().text_size(px(12.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(a)),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(champ_rond().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.ouverts.mx_cle).appearance(false)))
                            .child(
                                bouton_texte("mx-cle", if self.ouverts.mx_cle_envoyee { tr("Vérification…", "Checking…") } else { tr("Valider", "Confirm") }, ACCENT)
                                    .on_click(cx.listener(|this, _, window, cx| {
                                        this.mx_envoyer_cle(window, cx);
                                        cx.notify();
                                    })),
                            ),
                    )
                    .when_some(self.ouverts.mx_cle_erreur.clone(), |d, e| d.child(div().text_size(px(12.)).text_color(th().danger).child(e)))
                    .into_any_element(),
            ),
            _ => None,
        }
    }

    // ---- « Découvrir » ----

    /// Opens the directory sheet of a service: its servers, then the most
    /// populated channels.
    pub(crate) fn ouvrir_decouvrir(&mut self, svc: Service, window: &mut Window, cx: &mut Context<Self>) {
        let req_serveurs = self.nouvelle_req();
        self.ouverts.dec = Some(Decouvrir { svc: Some(svc), req_serveurs: req_serveurs.clone(), ..Default::default() });
        for e in [self.ouverts.dec_texte.clone(), self.ouverts.dec_nom.clone(), self.ouverts.dec_cle.clone()] {
            Self::vider(&e, window, cx);
        }
        let indication = match svc {
            Service::Telegram => tr("@nom ou lien t.me/…", "@name or t.me/… link"),
            Service::WhatsApp => tr("Lien d'invitation (chat.whatsapp.com/…)", "Invite link (chat.whatsapp.com/…)"),
            _ => tr("Nom exact (#salon, #alias:serveur…)", "Exact name (#channel, #alias:server…)"),
        };
        self.ouverts.dec_nom.update(cx, |s, cx| s.set_placeholder(indication, window, cx));
        if !svc.recherche_salons() {
            return;
        }
        self.commande_svc(svc, json!({"cmd": "serveurs_salons", "req": req_serveurs}));
        self.chercher_salons(true, cx);
    }

    /// `chercher_salons`: a new search (`nouvelle`), or the next page.
    pub(crate) fn chercher_salons(&mut self, nouvelle: bool, cx: &mut Context<Self>) {
        let texte = self.champ_val(&self.ouverts.dec_texte.clone(), cx);
        let req = self.nouvelle_req();
        let Some(d) = self.ouverts.dec.as_mut() else { return };
        let Some(svc) = d.svc else { return };
        if !svc.recherche_salons() || (!nouvelle && d.suite.is_empty()) {
            return;
        }
        // Telegram has no « most populated » list: nothing to ask without a query.
        if svc == Service::Telegram && texte.chars().count() < 2 {
            d.resultats.clear();
            d.suite.clear();
            d.cherche = false;
            d.erreur = None;
            d.req = req;
            return;
        }
        let curseur = if nouvelle { String::new() } else { d.suite.clone() };
        if nouvelle {
            d.resultats.clear();
            d.suite.clear();
        }
        d.req = req.clone();
        d.cherche = true;
        d.erreur = None;
        let mut cmd = json!({"cmd": "chercher_salons", "text": texte, "limit": 50, "cursor": curseur, "req": req});
        if let Some(s) = &d.serveur {
            cmd["server"] = json!(s);
        }
        self.commande_svc(svc, cmd);
    }

    fn rejoindre_salon(&mut self, id: &str, nom: Option<&str>, serveur: Option<String>, cle: Option<String>) {
        let req = self.nouvelle_req();
        let Some(d) = self.ouverts.dec.as_mut() else { return };
        let Some(svc) = d.svc else { return };
        d.erreur = None;
        d.rejoindre.insert(req.clone(), if id.is_empty() { nom.unwrap_or_default().to_string() } else { id.to_string() });
        let mut cmd = json!({"cmd": "rejoindre_salon", "req": req});
        if id.is_empty() {
            cmd["name"] = json!(nom.unwrap_or_default());
            if let Some(s) = serveur.or_else(|| d.serveur.clone()) {
                cmd["server"] = json!(s);
            }
        } else {
            cmd["id"] = json!(id);
        }
        if let Some(c) = cle {
            cmd["password"] = json!(c);
        }
        self.commande_svc(svc, cmd);
    }

    fn rejoindre_par_nom(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let nom = self.champ_val(&self.ouverts.dec_nom.clone(), cx);
        if nom.is_empty() {
            return;
        }
        Self::vider(&self.ouverts.dec_nom.clone(), window, cx);
        self.rejoindre_salon("", Some(&nom), None, None);
    }

    fn rejoindre_avec_cle(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let cle = self.ouverts.dec_cle.read(cx).value().to_string();
        let Some((id, nom, serveur)) = self.ouverts.dec.as_mut().and_then(|d| d.attente_cle.take()) else { return };
        Self::vider(&self.ouverts.dec_cle.clone(), window, cx);
        let est_id = self.ouverts.dec.as_ref().is_some_and(|d| d.resultats.iter().any(|r| r.id == id));
        if est_id {
            self.rejoindre_salon(&id, None, None, Some(cle));
        } else {
            self.rejoindre_salon("", Some(&nom), serveur, Some(cle));
        }
    }

    /// « Quitter le salon » (prefixed conversation id, or a Zulip stream « z:s12 »).
    pub(crate) fn quitter_salon(&mut self, conv: &str) {
        let svc = service_de(conv);
        let req = self.nouvelle_req();
        self.commande_svc(svc, json!({"cmd": "quitter_salon", "conv": sans_prefixe(svc, conv), "req": req}));
    }

    /// A « Découvrir » chip (Groups tab), for a connected service with a directory.
    pub(crate) fn bouton_decouvrir(&self, svc: Service, avec_nom: bool, cx: &mut Context<Self>) -> AnyElement {
        div()
            .id(SharedString::from(format!("dec-{}", svc.cle())))
            .flex_none()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(5.))
            .px(px(if avec_nom { 10. } else { 7. }))
            .py(px(4.))
            .rounded(rayon(999.))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .child(icone("compass", 16., th().texte_pale))
            // Always labelled (no tooltip: it stayed over the sheet's field).
            .when(avec_nom, |d| {
                d.child(logo(svc, 16.)).child(div().text_size(px(13.)).text_color(th().texte).child(format!("{} · {}", tr("Découvrir", "Discover"), svc.court())))
            })
            .when(!avec_nom, |d| d.child(div().text_size(px(12.5)).text_color(th().texte_pale).child(tr("Découvrir", "Discover"))))
            .on_click(cx.listener(move |this, _, window, cx| {
                cx.stop_propagation();
                this.ouvrir_decouvrir(svc, window, cx);
                cx.notify();
            }))
            .into_any_element()
    }

    /// Connected services with a directory.
    pub(crate) fn services_annuaire(&self) -> Vec<Service> {
        self.services_presents().into_iter().filter(|s| s.annuaire() && self.meta(*s).connecte()).collect()
    }

    /// The « Découvrir » row of the empty Groups tab (one chip per service with a directory).
    pub(crate) fn rangee_decouvrir(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let l = self.services_annuaire();
        if l.is_empty() || self.serveur_ouvert.is_some() {
            return None;
        }
        let mut r = div().flex().flex_row().flex_wrap().gap(px(4.)).px(px(6.)).pt(px(10.));
        for svc in l {
            r = r.child(self.bouton_decouvrir(svc, true, cx));
        }
        Some(r.into_any_element())
    }

    /// The « Quitter le salon » item of the conversation menu.
    pub(crate) fn item_menu_quitter(&self, id: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        let svc = service_de(id);
        let conv = self.conv(id)?;
        if !svc.salons_quittables() || !conv.large {
            return None;
        }
        let confirmer = self.ouverts.quitter.as_deref() == Some(id);
        let id = id.to_string();
        Some(
            div()
                .id("menu-quitter-salon")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(12.))
                .py(px(9.))
                .rounded(rayon(10.))
                .text_size(px(14.))
                .text_color(th().danger)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .when(confirmer, |d| d.bg(alpha(th().danger, 0.12)))
                .child(icone("log-out", 16., th().danger))
                .child(if confirmer { tr("Confirmer : quitter le salon", "Confirm: leave the channel") } else { tr("Quitter le salon", "Leave the channel") })
                .on_click(cx.listener(move |this, _, _, cx| {
                    if this.ouverts.quitter.as_deref() == Some(id.as_str()) {
                        this.ouverts.quitter = None;
                        this.menu_conv = false;
                        this.quitter_salon(&id);
                    } else {
                        this.ouverts.quitter = Some(id.clone());
                    }
                    cx.notify();
                }))
                .into_any_element(),
        )
    }

    /// An opened parent's « Quitter » (Zulip stream: unsubscribe).
    pub(crate) fn bouton_quitter_parent(&self, cle: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        if service_de(cle) != Service::Zulip {
            return None;
        }
        let confirmer = self.ouverts.quitter.as_deref() == Some(cle);
        let cle = cle.to_string();
        Some(
            div()
                .id("srv-quitter")
                .flex_none()
                .px(px(8.))
                .py(px(4.))
                .rounded(rayon(8.))
                .text_size(px(12.))
                .text_color(th().danger)
                .cursor_pointer()
                .hover(|s| s.bg(alpha(th().danger, 0.1)))
                .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(tr("Se désabonner de ce canal", "Unsubscribe from this channel")).build(w, cx))
                .child(if confirmer { tr("Confirmer", "Confirm") } else { tr("Quitter", "Leave") })
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    if this.ouverts.quitter.as_deref() == Some(cle.as_str()) {
                        this.ouverts.quitter = None;
                        this.serveur_ouvert = None;
                        this.quitter_salon(&cle);
                    } else {
                        this.ouverts.quitter = Some(cle.clone());
                    }
                    cx.notify();
                }))
                .into_any_element(),
        )
    }

    /// The « Découvrir » sheet, over the window.
    pub(crate) fn modale_decouvrir(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let d = self.ouverts.dec.as_ref()?;
        let svc = d.svc?;
        let recherche = svc.recherche_salons();
        let titre = if recherche {
            format!("{} · {}", tr("Découvrir des salons", "Discover channels"), svc.court())
        } else {
            format!("{} · {}", tr("Rejoindre un groupe", "Join a group"), svc.court())
        };
        let mut carte = groupe()
            .id("dec-carte")
            .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
            .w(px(560.))
            .max_h(gpui::relative(0.85))
            .px(px(20.))
            .py(px(18.))
            .gap(px(10.))
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .child(logo(svc, 24.))
                    .child(div().flex_1().text_size(px(16.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(titre))
                    .child(
                        div()
                            .id("dec-fermer")
                            .p(px(4.))
                            .rounded(rayon(8.))
                            .cursor_pointer()
                            .hover(|s| s.bg(th().survol))
                            .child(icone("x", 18., th().texte_pale))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.ouverts.dec = None;
                                cx.notify();
                            })),
                    ),
            );
        // The server picker (IRC network, Matrix server, MUC service…).
        if d.serveurs.len() > 1 {
            let mut puces = div().flex().flex_row().flex_wrap().gap(px(6.));
            for (id, nom, connecte) in &d.serveurs {
                let choisi = d.serveur.as_deref() == Some(id.as_str());
                let id_c = id.clone();
                puces = puces.child(
                    div()
                        .id(SharedString::from(format!("dec-srv-{id}")))
                        .px(px(10.))
                        .py(px(4.))
                        .rounded(rayon(999.))
                        .text_size(px(12.5))
                        .cursor_pointer()
                        .border_1()
                        .border_color(if choisi { th().accent } else { th().trait_fin })
                        .when(choisi, |d| d.bg(alpha(th().accent, 0.15)))
                        .when(!*connecte, |d| d.opacity(0.55))
                        .text_color(th().texte_fort)
                        .child(if nom.is_empty() { id.clone() } else { nom.clone() })
                        .on_click(cx.listener(move |this, _, _, cx| {
                            if let Some(d) = this.ouverts.dec.as_mut() {
                                d.serveur = Some(id_c.clone());
                            }
                            this.chercher_salons(true, cx);
                            cx.notify();
                        })),
                );
            }
            carte = carte.child(puces);
        }
        carte = carte.when(recherche, |carte| carte.child(
            champ_surface()
                .w_full()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .pl(px(12.))
                .pr(px(6.))
                .py(px(1.))
                .child(icone("search", 15., th().texte_pale))
                .child(div().flex_1().child(Input::new(&self.ouverts.dec_texte).appearance(false))),
        ));
        // A key asked by the channel.
        if let Some((_, nom, _)) = &d.attente_cle {
            carte = carte.child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .p(px(10.))
                    .rounded(rayon(12.))
                    .bg(alpha(c(AVERTI), 0.12))
                    .child(div().text_size(px(13.)).text_color(th().texte_fort).child(format!("{} {nom}", tr("Mot de passe pour", "Password for"))))
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(champ_surface().flex_1().pl(px(12.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.ouverts.dec_cle).appearance(false)))
                            .child(bouton_texte("dec-cle", tr("Rejoindre", "Join"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                this.rejoindre_avec_cle(window, cx);
                                cx.notify();
                            }))),
                    ),
            );
        }
        if let Some(e) = &d.erreur {
            carte = carte.child(boite_erreur(e.clone()));
        }
        // The results.
        let mut liste = div().id("dec-liste").flex().flex_col().flex_1().min_h(px(120.)).max_h(px(420.)).overflow_y_scroll().gap(px(2.));
        if d.resultats.is_empty() {
            let vide = self.champ_val(&self.ouverts.dec_texte, cx).chars().count() < 2;
            liste = liste.child(div().p(px(12.)).text_size(px(13.)).text_color(th().texte_pale).child(if d.cherche {
                tr("Recherche…", "Searching…")
            } else if svc == Service::Telegram && vide {
                tr("Tapez un nom pour chercher des canaux et groupes publics.", "Type a name to search public channels and groups.")
            } else {
                tr("Aucun salon trouvé.", "No channels found.")
            }));
        }
        for (i, r) in d.resultats.iter().enumerate() {
            let mut infos = Vec::new();
            if r.membres >= 0 {
                infos.push(format!("{} {}", r.membres, if r.membres == 1 { tr("membre", "member") } else { tr("membres", "members") }));
            }
            if r.cle {
                infos.push(tr("🔑 mot de passe", "🔑 password").into());
            }
            if r.invitation {
                infos.push(tr("sur invitation", "invite-only").into());
            }
            if !r.alias.is_empty() && r.alias != r.nom {
                infos.push(r.alias.clone());
            }
            if !r.lieu.is_empty() && d.serveurs.len() <= 1 && svc == Service::Matrix {
                infos.push(r.lieu.clone());
            }
            let action: AnyElement = if r.rejoint {
                let conv = format!("{}{}", svc.prefixe(), r.id);
                let conv_q = conv.clone();
                div()
                    .flex()
                    .flex_row()
                    .gap(px(4.))
                    .child(bouton_texte(SharedString::from(format!("dec-ouvrir-{i}")), tr("Ouvrir", "Open"), ACCENT).on_click(cx.listener(move |this, _, _, cx| {
                        this.ouverts.dec = None;
                        if this.conv(&conv).is_some() {
                            this.choisir(conv.clone());
                        }
                        cx.notify();
                    })))
                    .child(bouton_texte(SharedString::from(format!("dec-quitter-{i}")), tr("Quitter", "Leave"), DANGER).on_click(cx.listener(move |this, _, _, cx| {
                        this.quitter_salon(&conv_q);
                        cx.notify();
                    })))
                    .into_any_element()
            } else {
                let id = r.id.clone();
                bouton_texte(SharedString::from(format!("dec-rejoindre-{i}")), tr("Rejoindre", "Join"), ACCENT)
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.rejoindre_salon(&id, None, None, None);
                        cx.notify();
                    }))
                    .into_any_element()
            };
            liste = liste.child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .px(px(8.))
                    .py(px(7.))
                    .rounded(rayon(10.))
                    .hover(|s| s.bg(th().survol))
                    .child(icone(if svc == Service::Xmpp { "users" } else { "hash" }, 16., th().texte_pale))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(6.))
                                    .child(div().truncate().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(r.nom.clone()))
                                    .when(r.cle, |d| d.child(icone("key", 12., th().texte_pale)))
                                    .when(r.invitation, |d| d.child(icone("lock", 12., th().texte_pale))),
                            )
                            .when(!r.sujet.is_empty(), |d| d.child(div().truncate().text_size(px(12.)).text_color(th().texte).child(r.sujet.clone())))
                            .when(!infos.is_empty(), |d| d.child(div().truncate().text_size(px(11.5)).text_color(th().texte_pale).child(infos.join(" · ")))),
                    )
                    .child(action),
            );
        }
        if !d.suite.is_empty() && !d.cherche {
            liste = liste.child(
                div().flex().justify_center().py(px(6.)).child(bouton_texte("dec-plus", tr("Plus", "More"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                    this.chercher_salons(false, cx);
                    cx.notify();
                }))),
            );
        }
        if recherche {
            carte = carte.child(liste);
        } else {
            carte = carte.child(div().text_size(px(13.)).text_color(th().texte).child(tr(
                "WhatsApp n'a pas d'annuaire : collez le lien d'invitation d'un groupe ou d'une communauté.",
                "WhatsApp has no directory: paste the invite link of a group or community.",
            )));
        }
        if d.partiel {
            carte = carte.child(div().text_size(px(11.5)).text_color(th().texte_pale).child(tr(
                "Liste partielle : le serveur n'a pas tout envoyé.",
                "Partial list: the server didn't send everything.",
            )));
        }
        // « Rejoindre par nom ».
        carte = carte.child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(8.))
                .child(champ_surface().flex_1().pl(px(12.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.ouverts.dec_nom).appearance(false)))
                .child(bouton_texte("dec-nom", if svc.ouvert() { tr("Rejoindre par nom", "Join by name") } else { tr("Rejoindre", "Join") }, ACCENT).on_click(cx.listener(|this, _, window, cx| {
                    this.rejoindre_par_nom(window, cx);
                    cx.notify();
                }))),
        );
        Some(
            div()
                .id("modale-decouvrir")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.ouverts.dec = None;
                    cx.notify();
                }))
                .child(carte)
                .into_any_element(),
        )
    }

    // ---- Edit and remove my messages ----

    /// « Modifier »: the text goes to the composer; sending sends `edit`.
    pub(crate) fn commencer_edition(&mut self, msg: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(conv) = self.choisie.clone() else { return };
        let Some(m) = self.messages.get(&conv).and_then(|l| l.iter().find(|m| m.id == msg)) else { return };
        let texte = m.text.clone();
        self.ouverts.edition = Some((conv, msg.to_string()));
        self.barre_reactions = None;
        self.options.menu = None;
        self.options.reponse = None;
        self.saisie.update(cx, |s, cx| s.set_value(texte, window, cx));
        self.saisie.update(cx, |s, cx| s.focus(window, cx));
    }

    /// Sending while editing: `edit` (shown right away, the bridge confirms).
    /// True if it was an edit.
    pub(crate) fn envoyer_edition(&mut self, texte: &str) -> bool {
        let Some((conv, id)) = self.ouverts.edition.take() else { return false };
        if self.choisie.as_deref() != Some(conv.as_str()) {
            return false;
        }
        if let Some(m) = self.messages.get_mut(&conv).and_then(|l| l.iter_mut().find(|m| m.id == id)) {
            if m.text == texte {
                return true;
            }
            m.text = texte.to_string();
            m.edited = true;
        }
        self.commande(json!({"cmd": "edit", "conv": conv, "id": id, "text": texte}));
        true
    }

    pub(crate) fn retirer_message(&mut self, msg: &str) {
        let Some(conv) = self.choisie.clone() else { return };
        self.barre_reactions = None;
        self.options.menu = None;
        self.commande(json!({"cmd": "retirer", "conv": conv, "id": msg}));
    }

    /// The bar above the composer while editing.
    pub(crate) fn bandeau_edition(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let (conv, _) = self.ouverts.edition.as_ref()?;
        if self.choisie.as_deref() != Some(conv.as_str()) {
            return None;
        }
        Some(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(8.))
                .px(px(14.))
                .pb(px(6.))
                .child(icone("pencil", 14., th().accent))
                .child(div().flex_1().text_size(px(13.)).text_color(th().texte).child(tr("Modification du message", "Editing message")))
                .child(
                    div()
                        .id("edition-annuler")
                        .text_size(px(13.))
                        .text_color(th().texte_pale)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .child(tr("Annuler", "Cancel"))
                        .on_click(cx.listener(|this, _, window, cx| {
                            this.ouverts.edition = None;
                            this.saisie.update(cx, |s, cx| s.set_value("", window, cx));
                            cx.notify();
                        })),
                )
                .into_any_element(),
        )
    }

    /// « Modifier » / « Retirer » in a message's options menu (my messages, where supported).
    pub(crate) fn actions_message(&self, m: &Msg, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let svc = service_de(&m.conv);
        if !m.from_me || m.id == m.tmp_id || !m.system.is_empty() || !(svc.modifiable() || svc.retirable()) {
            return Vec::new();
        }
        let bouton = crate::options::ligne_menu;
        let mut l = Vec::new();
        if svc.modifiable() && !m.text.is_empty() {
            let id = m.id.clone();
            l.push(
                bouton(format!("modifier-{}", m.id), "pencil", tr("Modifier", "Edit"), th().texte)
                    .on_click(cx.listener(move |this, _, window, cx| {
                        cx.stop_propagation();
                        this.commencer_edition(&id, window, cx);
                        cx.notify();
                    }))
                    .into_any_element(),
            );
        }
        if svc.retirable() {
            let id = m.id.clone();
            l.push(
                bouton(format!("retirer-{}", m.id), "undo-2", tr("Retirer", "Unsend"), th().danger)
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.retirer_message(&id);
                        cx.notify();
                    }))
                    .into_any_element(),
            );
        }
        l
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn capacites() {
        assert!(Service::Slack.modifiable() && Service::Slack.retirable() && !Service::Slack.annuaire());
        assert!(!Service::GroupMe.modifiable() && Service::GroupMe.retirable());
        assert!(Service::Threads.ouvert_accepte("edit") && Service::Threads.ouvert_accepte("retirer") && !Service::Threads.ouvert());
        assert!(!Service::Irc.modifiable() && Service::Irc.annuaire());
        assert!(Service::Matrix.annuaire() && Service::Zulip.annuaire() && Service::Xmpp.annuaire() && !Service::Mastodon.annuaire());
        // Telegram: search and join; WhatsApp: join by invite link only; Discord: never.
        assert!(Service::Telegram.ouvert_accepte("chercher_salons") && Service::Telegram.ouvert_accepte("quitter_salon"));
        assert!(Service::WhatsApp.ouvert_accepte("rejoindre_salon") && !Service::WhatsApp.ouvert_accepte("chercher_salons"));
        assert!(!Service::WhatsApp.ouvert_accepte("quitter_salon") && !Service::Discord.ouvert_accepte("rejoindre_salon"));
        assert!(!Service::Mastodon.ouvert_accepte("chercher_salons") && Service::Irc.ouvert_accepte("chercher_salons"));
        assert!(!Service::Discord.ouvert_accepte("edit") && !Service::IMessage.ouvert_accepte("retirer"));
        assert!(Service::Mastodon.ouvert_accepte("delete") && !Service::Zulip.ouvert_accepte("delete"));
        assert_eq!(Service::GroupMe.reactions_permises(), Some(&["❤️"][..]));
        assert!(Service::Telegram.reactions_permises().is_none());
    }

    #[test]
    fn prefixes_et_ids_opaques() {
        let prefixes: Vec<&str> = SERVICES_META.iter().map(|s| s.prefixe()).collect();
        let uniques: HashSet<&str> = prefixes.iter().copied().collect();
        assert_eq!(uniques.len(), prefixes.len());
        // The part after the prefix is opaque (« : », « / », « ! », « @ »).
        assert!(service_de("k:T0123:C0789") == Service::Slack);
        assert!(service_de("g:u456") == Service::GroupMe);
        assert!(service_de("c:libera/#go-nuts") == Service::Irc);
        assert!(service_de("e:!abc:matrix.org") == Service::Matrix);
        assert!(service_de("f:nouveau:1,2") == Service::Mastodon);
        // TikTok: a conversation that waits for its first message, a person found.
        assert!(service_de("o:nouveau:7000000000000000077") == Service::TikTok && service_de("o:7000000000000000077") == Service::TikTok);
        assert!(service_de("j:go@conference.example.org/jo") == Service::Xmpp);
        assert!(service_de("z:t12:hello: world") == Service::Zulip);
        assert_eq!(sans_prefixe(Service::Zulip, "z:t12:a:b"), "t12:a:b");
        let mut v = json!({"cmd": "read", "conv": "e:!abc:matrix.org", "id": "e:$ev"});
        assert!(deprefixer_meta(&mut v) == Some(Service::Matrix));
        assert_eq!(v["conv"], "!abc:matrix.org");
        assert_eq!(v["id"], "$ev");
    }

    #[test]
    fn ids_de_reseau() {
        assert_eq!(id_reseau("irc.example.org"), "example");
        assert_eq!(id_reseau("chat.freenode.net"), "freenode");
        assert_eq!(id_reseau("localhost"), "localhost");
        assert_eq!(id_reseau(""), "reseau");
        assert_eq!(serveur_matrix("  "), "matrix.org");
    }

    #[test]
    fn codes_d_erreur() {
        for c in ["introuvable", "sur_invitation", "banni", "inscription_requise", "cle_requise", "complet", "limite", "non_connecte", "refuse", "non_pris_en_charge"] {
            assert!(texte_code(c).is_some(), "{c}");
        }
        assert!(texte_code("autre").is_none());
    }
}
