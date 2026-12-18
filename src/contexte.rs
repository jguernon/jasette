//! « Continuité de conversation »: when someone writes, the Jasette server
//! asks Claude or Grok what was already said elsewhere (the same person on
//! other networks, the same subject with someone else), and a band at the
//! top of the conversation shows it, for the user only. « Répondre avec le
//! contexte » puts a draft in the send field; nothing is sent by itself.
//!
//! The work is on the server (serveur/contexte.go). Settings choose the
//! service, then the API key (next to the MCP connection). Only with a
//! Jasette server (Server or Client mode).

use super::*;
use crate::ia::Ia;
use chrono::{Datelike, NaiveDate, NaiveTime, Timelike};
use gpui::{Animation, AnimationExt, Transformation, radians};
use std::time::Duration;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// One thing worth remembering, and the conversation where it was said.
#[derive(Clone, Debug)]
pub(super) struct Point {
    /// attend_ma_reponse, attend_sa_reponse, repondu, contexte, provenance.
    pub genre: String,
    pub texte: String,
    pub conv: String,
    /// Provenance only: the organisation offered as the conversation's
    /// custom contact, and its icon (a server path, may be empty).
    pub contact_nom: String,
    pub contact_photo: String,
    /// When it is due (§10 bis): « 2026-12-15 » or « 2026-12-15T17:00 »; empty if no date.
    pub echeance: String,
}

/// A near or past deadline (§10 bis), from the server's `echeances` list.
#[derive(Clone, Debug)]
pub(super) struct Echeance {
    pub texte: String,
    pub echeance: String,
    pub retard: bool,
}

/// The analysis of a conversation at one of its messages.
#[derive(Clone, Debug)]
pub(super) struct Analyse {
    pub msg: String,
    pub points: Vec<Point>,
}

#[derive(Default)]
pub(super) struct Contexte {
    /// The server's answer to `etat`: None until known.
    pub actif: Option<bool>,
    /// The key, masked (sk-ant-…abcd, xai-…abcd…).
    pub cle: Option<String>,
    /// "claude", "grok", "chatgpt" or "gemini", when a key is stored.
    pub service: Option<String>,
    pub occupe: bool,
    pub erreur: Option<String>,
    /// By conversation: the last analysis received (pertinent or not).
    pub analyses: HashMap<String, Analyse>,
    /// Requests in flight (conversation + message).
    pub demandes: HashSet<String>,
    /// Failed requests (conversation + message): how many times, to ask
    /// again a little later each time (a connection cut while asked).
    pub echecs: HashMap<String, u32>,
    /// The conversation whose list is open (from the ✨ button).
    pub ouvert: Option<String>,
    /// Analyses already looked at (conversation + message): the button stops shining.
    pub vus: HashSet<String>,
    /// Points dealt with (conversation + text): done (None) or later (until).
    pub masques: HashMap<String, Option<std::time::Instant>>,
    /// The conversation whose draft is being written.
    pub redaction: Option<String>,
    pub erreur_fil: Option<(String, String)>,
    /// The draft as Claude writes it (« Rédaction en cours… »), then whole
    /// while it flies into the send field.
    pub en_cours: String,
    /// The finished draft flying into the send field: its conversation and
    /// the flight's number (for its animation).
    pub atterrissage: Option<(String, u64)>,
    pub vols: u64,
    /// « Résumé du sujet en cours », in groups (src/sujet.rs).
    pub sujet: super::sujet::Sujets,
    /// By conversation: its near or past deadlines (§10 bis), soonest first.
    pub echeances: HashMap<String, Vec<Echeance>>,
}

/// The finished draft: a pause on it, then its flight into the send field.
const PAUSE_VOL: Duration = Duration::from_millis(350);
const DUREE_VOL: Duration = Duration::from_millis(560);

/// The flight's progress (0 → 1, ease out) at `t` of the whole animation (pause included).
fn phase_vol(t: f32) -> f32 {
    let pause = PAUSE_VOL.as_secs_f32() / (PAUSE_VOL + DUREE_VOL).as_secs_f32();
    if t <= pause {
        return 0.;
    }
    let x = ((t - pause) / (1. - pause)).min(1.);
    1. - (1. - x).powi(3)
}

/// A small turning circle, for what Claude is writing.
pub(super) fn roue(taille: f32) -> impl IntoElement {
    icone("loader-circle", taille, th().accent).with_animation("contexte-roue", Animation::new(Duration::from_millis(900)).repeat(), |s, t| {
        s.with_transformation(Transformation::rotate(radians(t * std::f32::consts::TAU)))
    })
}

fn lire_etat(v: &Value) -> (bool, Option<String>, Option<String>, Option<String>) {
    (
        v.get("actif").and_then(Value::as_bool).unwrap_or(false),
        v.get("cle").and_then(Value::as_str).map(str::to_string),
        v.get("service").and_then(Value::as_str).map(str::to_string),
        v.get("erreur").and_then(Value::as_str).map(str::to_string),
    )
}

/// The point's kind, as a short label before its text.
fn genre_libelle(genre: &str) -> &'static str {
    match genre {
        "attend_ma_reponse" => tr("❓ À répondre :", "❓ To answer:"),
        "attend_sa_reponse" => tr("⏳ En attente :", "⏳ Waiting:"),
        "repondu" => tr("✅ Répondu :", "✅ Answered:"),
        "provenance" => tr("🔎 Provenance :", "🔎 Source:"),
        _ => "💬",
    }
}

/// A point's `echeance` (« 2026-12-15 » or « 2026-12-15T17:00 »): its day, and its time if given.
pub(super) fn lire_echeance(e: &str) -> Option<(NaiveDate, Option<NaiveTime>)> {
    let e = e.trim();
    let (jour, heure) = match e.split_once('T') {
        Some((j, h)) => (j, Some(h)),
        None => (e, None),
    };
    let jour = NaiveDate::parse_from_str(jour, "%Y-%m-%d").ok()?;
    let heure = match heure {
        Some(h) => Some(NaiveTime::parse_from_str(h, "%H:%M").or_else(|_| NaiveTime::parse_from_str(h, "%H:%M:%S")).ok()?),
        None => None,
    };
    Some((jour, heure))
}

/// A deadline, short, as shown on its point: « 📅 15 déc. », « 📅 demain 17 h »,
/// « 📅 aujourd'hui » (« 📅 Dec 15 », « 📅 tomorrow 5 PM », « 📅 today »).
/// `aujourdhui`: the local date. None if it can't be read.
pub(super) fn echeance_courte(e: &str, aujourdhui: NaiveDate, en: bool) -> Option<String> {
    let (jour, heure) = lire_echeance(e)?;
    let ecart = (jour - aujourdhui).num_days();
    let autre_annee = jour.year() != aujourdhui.year();
    let date = match (ecart, en) {
        (0, false) => "aujourd'hui".to_string(),
        (0, true) => "today".to_string(),
        (1, false) => "demain".to_string(),
        (1, true) => "tomorrow".to_string(),
        (-1, false) => "hier".to_string(),
        (-1, true) => "yesterday".to_string(),
        (_, false) => {
            let n = if jour.day() == 1 { "1er".to_string() } else { jour.day().to_string() };
            let d = format!("{n} {}", MOIS[jour.month0() as usize]);
            if autre_annee { format!("{d} {}", jour.year()) } else { d }
        }
        (_, true) => {
            let d = format!("{} {}", super::sourdine::MOIS_EN[jour.month0() as usize], jour.day());
            if autre_annee { format!("{d}, {}", jour.year()) } else { d }
        }
    };
    let Some(h) = heure else { return Some(format!("📅 {date}")) };
    let (hh, mm) = (h.hour(), h.minute());
    let heure = if en {
        let h12 = if hh % 12 == 0 { 12 } else { hh % 12 };
        let ap = if hh < 12 { "AM" } else { "PM" };
        if mm == 0 { format!("{h12} {ap}") } else { format!("{h12}:{mm:02} {ap}") }
    } else if mm == 0 {
        format!("{hh} h")
    } else {
        format!("{hh} h {mm:02}")
    };
    Some(format!("📅 {date} {heure}"))
}

/// Is the deadline past at `maintenant` (local)? A day alone is due at its end.
fn echeance_passee(e: &str, maintenant: chrono::NaiveDateTime) -> bool {
    lire_echeance(e).is_some_and(|(jour, heure)| {
        let fin = heure.unwrap_or_else(|| NaiveTime::from_hms_opt(23, 59, 59).unwrap_or_default());
        jour.and_time(fin) < maintenant
    })
}

/// « Plus tard »: the point comes back after this long.
const PLUS_TARD: Duration = Duration::from_secs(3 * 3600);

impl Contexte {
    /// The analysis' points not done, nor put off and not yet due.
    pub fn visibles(&self, id: &str) -> Vec<Point> {
        let Some(a) = self.analyses.get(id) else { return Vec::new() };
        a.points
            .iter()
            .filter(|p| match self.masques.get(&format!("{id}\u{0}{}", p.texte)) {
                None => true,
                Some(None) => false,
                Some(Some(jusqua)) => std::time::Instant::now() >= *jusqua,
            })
            .cloned()
            .collect()
    }

    /// The server's `echeances` frame (§10 bis): the whole list, replaced.
    /// Empty while the continuity is off.
    pub fn echeances_recues(&mut self, v: &Value) {
        self.echeances.clear();
        if v.get("actif").and_then(Value::as_bool) == Some(false) {
            return;
        }
        for e in v.get("echeances").and_then(Value::as_array).map(Vec::as_slice).unwrap_or_default() {
            let Some(conv) = e.get("conv").and_then(Value::as_str).filter(|c| !c.is_empty()) else { continue };
            self.echeances.entry(conv.to_string()).or_default().push(Echeance {
                texte: e.get("texte").and_then(Value::as_str).unwrap_or_default().to_string(),
                echeance: e.get("echeance").and_then(Value::as_str).unwrap_or_default().to_string(),
                retard: e.get("retard").and_then(Value::as_bool).unwrap_or(false),
            });
        }
    }

    /// A conversation with a near or past deadline: Some(late), for its ✨.
    pub fn echeance_de(&self, conv: &str) -> Option<bool> {
        let l = self.echeances.get(conv).filter(|l| !l.is_empty())?;
        Some(l.iter().any(|e| e.retard))
    }
}

impl Jasette {
    /// A point « Fait » (done) or « Plus tard » (later): hidden here at once, and
    /// kept by the server (every device, and Claude won't bring it back reworded).
    fn marquer_point(&mut self, id: String, texte: String, etat: &'static str, cx: &mut Context<Self>) {
        let jusqua = (etat == "plus_tard").then(|| std::time::Instant::now() + PLUS_TARD);
        self.contexte.masques.insert(format!("{id}\u{0}{texte}"), jusqua);
        // Its deadline's ✨ goes at once (the server broadcasts the new list too).
        if let Some(l) = self.contexte.echeances.get_mut(&id) {
            l.retain(|e| e.texte != texte);
            if l.is_empty() {
                self.contexte.echeances.remove(&id);
            }
        }
        // The list dealt with: back to the conversation (the box and its curtain close).
        if self.contexte.visibles(&id).is_empty() && self.contexte.ouvert.as_deref() == Some(id.as_str()) {
            self.contexte.ouvert = None;
        }
        if jusqua.is_some() {
            // Shown again when due.
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(PLUS_TARD + Duration::from_secs(1)).await;
                let _ = this.update(cx, |_, cx| cx.notify());
            })
            .detach();
        }
        let Some(cfg) = self.serveur_contexte() else { return };
        let m = json!({"action": "marquer", "conv": id, "texte": texte, "etat": etat});
        cx.background_executor()
            .spawn(async move {
                if let Err(e) = pont::commande_contexte(&cfg, m, Duration::from_secs(10)) {
                    eprintln!("jasette : continuité : {e}");
                }
            })
            .detach();
    }

    /// « Ajouter « nom » à mes contacts » on a provenance point: the
    /// conversation's custom contact, like the card's pencil, with the
    /// organisation's name and its icon (already on the server: no upload).
    fn ajouter_contact_propose(&mut self, conv: &str, nom: &str, photo: &str) {
        let groupe = self.groupe_personne(conv).ids();
        self.garder_groupes(&groupe);
        personne::relier_fiche(&mut self.reglages.personnes, &groupe, personne::nouvel_id());
        let cle = personne::cle_contact_perso(&self.reglages.contacts_perso, &self.reglages.personnes, &groupe);
        if cle.is_empty() {
            return;
        }
        let photo = (!photo.is_empty()).then(|| photo.to_string());
        personne::poser_contact_perso(&mut self.reglages.contacts_perso, &cle, nom, photo, false);
        self.marques_changees();
    }

    /// The offered contact's name is already the conversation's.
    fn contact_propose_pose(&self, conv: &str, nom: &str) -> bool {
        personne::contact_perso_de(&self.reglages.contacts_perso, &self.reglages.personnes, conv).is_some_and(|(_, c)| c.nom == nom)
    }

    /// The local copy of an offered contact's icon (server path), if here.
    fn icone_proposee(&self, chemin: &str) -> Option<PathBuf> {
        if chemin.is_empty() {
            return None;
        }
        let p = PathBuf::from(chemin);
        if p.is_file() { Some(p) } else { self.pont_distant().and_then(|x| x.photo_locale(chemin)) }
    }

    pub(super) fn serveur_contexte(&self) -> Option<pont::ConfigServeur> {
        self.reglages.serveur.clone().filter(|_| !self.reglages.mode_serveur.is_empty())
    }

    /// Settings: `etat`, `cle` (with the key typed), `retirer`.
    pub(super) fn action_contexte(&mut self, action: &'static str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(cfg) = self.serveur_contexte() else { return };
        if self.contexte.occupe {
            return;
        }
        let mut m = json!({"action": action, "langue": if anglais() { "en" } else { "fr" }});
        if action == "cle" {
            let cle = self.contexte_cle.read(cx).value().trim().to_string();
            if cle.is_empty() {
                return;
            }
            let ia = Ia::de_cle(&self.contexte_ia).unwrap_or(Ia::Claude);
            if !ia.accepte(&cle) {
                self.contexte.erreur = Some(if anglais() {
                    format!("This isn't a {} key: it starts with {}.", ia.nom(), ia.prefixe())
                } else {
                    format!("Ce n'est pas une clé {} : elle commence par {}.", ia.nom(), ia.prefixe())
                });
                cx.notify();
                return;
            }
            m["cle"] = json!(cle);
            m["service"] = json!(Ia::de_cle(&self.contexte_ia).unwrap_or(Ia::Claude).cle());
            self.contexte_cle.update(cx, |s, cx| s.set_value("", window, cx));
        }
        self.contexte.occupe = true;
        self.contexte.erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_contexte(&cfg, m, Duration::from_secs(30)) }).await;
            let _ = this.update(cx, |this, cx| {
                this.contexte.occupe = false;
                match r {
                    Ok(v) => {
                        let (actif, cle, service, erreur) = lire_etat(&v);
                        this.contexte.actif = Some(actif);
                        this.contexte.cle = cle;
                        this.contexte.service = service;
                        this.contexte.erreur = erreur;
                        if !actif {
                            this.contexte.echeances.clear();
                        }
                    }
                    Err(e) => {
                        this.contexte.actif.get_or_insert(false);
                        this.contexte.erreur = Some(t(e).to_string());
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// The state, once, in the background (for the band).
    fn etat_contexte_au_besoin(&mut self, cx: &mut Context<Self>) {
        if self.contexte.actif.is_some() || self.contexte.occupe {
            return;
        }
        let Some(cfg) = self.serveur_contexte() else { return };
        self.contexte.occupe = true;
        cx.spawn(async move |this, cx| {
            let r = cx
                .background_executor()
                .spawn(async move { pont::commande_contexte(&cfg, json!({"action": "etat"}), Duration::from_secs(10)) })
                .await;
            // No answer (server restarting, not connected yet): asked again in 15 s,
            // instead of staying « off » until the app restarts.
            if r.is_err() {
                cx.background_executor().timer(Duration::from_secs(15)).await;
                let _ = this.update(cx, |this, cx| {
                    this.contexte.occupe = false;
                    cx.notify();
                });
                return;
            }
            let _ = this.update(cx, |this, cx| {
                this.contexte.occupe = false;
                let (actif, cle, service, _) = r.as_ref().map(lire_etat).unwrap_or((false, None, None, None));
                this.contexte.actif = Some(actif);
                this.contexte.cle = cle;
                this.contexte.service = service;
                if actif {
                    cx.notify();
                }
            });
        })
        .detach();
    }

    /// The open conversation, at its last message received: asks the server
    /// for its analysis (once per message).
    pub(super) fn contexte_au_besoin(&mut self, cx: &mut Context<Self>) {
        if self.serveur_contexte().is_none() {
            return;
        }
        self.etat_contexte_au_besoin(cx);
        if self.contexte.actif != Some(true) {
            return;
        }
        let Some(id) = self.choisie.clone() else { return };
        // A group or a large space: its current topic, only on demand (src/sujet.rs).
        if self.conv(&id).is_some_and(|c| c.group || c.large) {
            self.sujet_au_besoin(cx);
            return;
        }
        // Not in a private conversation or Claude's own.
        if self.conv(&id).is_none() || self.privee(&id) || id.starts_with("y:") {
            return;
        }
        let Some(dernier) = self.messages.get(&id).and_then(|l| l.iter().rev().find(|m| !m.id.is_empty())) else { return };
        let msg = dernier.id.clone();
        if self.contexte.analyses.get(&id).is_some_and(|a| a.msg == msg) {
            return;
        }
        let cle = format!("{id}\u{0}{msg}");
        if !self.contexte.demandes.insert(cle.clone()) {
            return;
        }
        let Some(cfg) = self.serveur_contexte() else { return };
        let personne: Vec<String> = self.groupe_personne(&id).ids().into_iter().filter(|c| *c != id).collect();
        let m = json!({"action": "analyser", "conv": id, "personne": personne, "langue": if anglais() { "en" } else { "fr" }});
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_contexte(&cfg, m, Duration::from_secs(120)) }).await;
            let echoue = this.update(cx, |this, cx| {
                let v = match r {
                    Ok(v) => v,
                    Err(_) => return true,
                };
                if let Some(e) = v.get("erreur").and_then(Value::as_str) {
                    eprintln!("jasette : continuité : {e}");
                    this.contexte.erreur_fil = Some((id.clone(), e.to_string()));
                    return true;
                }
                let points = lire_points(&v);
                let recu = v.get("msg").and_then(Value::as_str).unwrap_or(&msg).to_string();
                // An offered contact's icon: copied here to be shown.
                if let Some(p) = this.pont_distant() {
                    for pt in points.iter().filter(|pt| !pt.contact_photo.is_empty()) {
                        p.prendre_photo(&pt.contact_photo);
                    }
                }
                this.contexte.echecs.remove(&cle);
                this.contexte.analyses.insert(id.clone(), Analyse { msg: recu, points });
                cx.notify();
                false
            });
            // Failed (no answer, connection cut, server error): not kept as
            // « nothing to say », asked again in 5 s, 10 s… (6 tries at most).
            if echoue.unwrap_or(false) {
                let n = this
                    .update(cx, |this, _| {
                        this.contexte.demandes.remove(&cle);
                        let n = this.contexte.echecs.entry(cle.clone()).or_insert(0);
                        *n += 1;
                        *n
                    })
                    .unwrap_or(99);
                if n <= 6 {
                    cx.background_executor().timer(Duration::from_secs(5 * n as u64)).await;
                    let _ = this.update(cx, |this, cx| this.contexte_au_besoin(cx));
                }
            }
        })
        .detach();
    }

    /// « Se rappeler » can be offered on `conv`'s messages: AI on, a
    /// one-to-one conversation like the ✨'s (not private, not Claude's).
    pub(super) fn peut_retenir(&self, conv: &str) -> bool {
        self.serveur_contexte().is_some()
            && self.contexte.actif == Some(true)
            && self.conv(conv).is_some_and(|c| !c.group && !c.large)
            && !self.privee(conv)
            && !conv.starts_with("y:")
    }

    /// « Se rappeler » (a message's ⋮ menu): the server keeps the message and
    /// analyses the conversation again, told to make a point of it
    /// (PROTOCOLE.md §10, `retenir`). The new points replace the analysis.
    pub(super) fn retenir(&mut self, conv: &str, texte: &str, cx: &mut Context<Self>) {
        let Some(cfg) = self.serveur_contexte() else { return };
        let id = conv.to_string();
        let personne: Vec<String> = self.groupe_personne(&id).ids().into_iter().filter(|c| *c != id).collect();
        let texte: String = texte.trim().chars().take(600).collect();
        let m = json!({"action": "retenir", "conv": id, "texte": texte, "personne": personne, "langue": if anglais() { "en" } else { "fr" }});
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_contexte(&cfg, m, Duration::from_secs(120)) }).await;
            let _ = this.update(cx, |this, cx| {
                let Ok(v) = r else { return };
                if let Some(e) = v.get("erreur").and_then(Value::as_str) {
                    eprintln!("jasette : continuité : {e}");
                    this.contexte.erreur_fil = Some((id.clone(), e.to_string()));
                    cx.notify();
                    return;
                }
                let Some(msg) = v.get("msg").and_then(Value::as_str).filter(|s| !s.is_empty()) else { return };
                let points = lire_points(&v);
                this.contexte.analyses.insert(id.clone(), Analyse { msg: msg.to_string(), points });
                cx.notify();
            });
        })
        .detach();
    }

    /// A streamed `contexte` command, off the interface thread: `partiel`
    /// gets the text so far (at most every 100 ms), `fin` the reply.
    pub(super) fn contexte_flux(
        &mut self,
        m: Value,
        partiel: impl Fn(&mut Self, String) + 'static,
        fin: impl FnOnce(&mut Self, Result<Value, &'static str>, &mut Context<Self>) + 'static,
        cx: &mut Context<Self>,
    ) {
        let Some(cfg) = self.serveur_contexte() else { return };
        let recu: Arc<Mutex<Option<String>>> = Arc::default();
        let fini = Arc::new(AtomicBool::new(false));
        let (recu_l, fini_l) = (recu.clone(), fini.clone());
        cx.spawn(async move |this, cx| {
            while !fini_l.load(Ordering::SeqCst) {
                cx.background_executor().timer(Duration::from_millis(100)).await;
                let x = recu_l.lock().unwrap_or_else(|e| e.into_inner()).take();
                if let Some(x) = x
                    && this.update(cx, |this, cx| {
                        partiel(this, x);
                        cx.notify();
                    })
                    .is_err()
                {
                    break;
                }
            }
        })
        .detach();
        cx.spawn(async move |this, cx| {
            let recu_f = recu.clone();
            let r = cx
                .background_executor()
                .spawn(async move {
                    let mut f = |x: &str| *recu_f.lock().unwrap_or_else(|e| e.into_inner()) = Some(x.to_string());
                    pont::commande_contexte_flux(&cfg, m, Duration::from_secs(120), Some(&mut f))
                })
                .await;
            // No partial text after the reply.
            recu.lock().unwrap_or_else(|e| e.into_inner()).take();
            fini.store(true, Ordering::SeqCst);
            let _ = this.update(cx, |this, cx| {
                fin(this, r, cx);
                cx.notify();
            });
        })
        .detach();
    }

    /// « Répondre avec le contexte »: the open box itself becomes the draft,
    /// written live; once finished it closes up and flies into the send
    /// field, where the text is put (cursor at its end), and the box closes.
    /// On error, the list again with it.
    fn rediger_contexte(&mut self, id: String, cx: &mut Context<Self>) {
        if self.serveur_contexte().is_none() || self.contexte.redaction.is_some() || self.contexte.atterrissage.is_some() {
            return;
        }
        self.contexte.redaction = Some(id.clone());
        self.contexte.en_cours.clear();
        self.contexte.erreur_fil = None;
        let m = json!({"action": "repondre", "conv": id, "langue": if anglais() { "en" } else { "fr" }});
        let id_p = id.clone();
        self.contexte_flux(
            m,
            move |this, x| {
                if this.contexte.redaction.as_deref() == Some(id_p.as_str()) {
                    this.contexte.en_cours = x;
                    this.son_redaction(&id_p);
                }
            },
            move |this, r, cx| {
                this.contexte.redaction = None;
                let brouillon = r.as_ref().ok().and_then(|v| v.get("brouillon")?.as_str()).map(str::trim).filter(|b| !b.is_empty()).map(str::to_string);
                let erreur = match &r {
                    Ok(v) => v.get("erreur").and_then(Value::as_str).map(str::to_string),
                    Err(e) => Some(t(e).to_string()),
                };
                match (brouillon, erreur) {
                    (Some(b), _) => {
                        this.contexte.en_cours = b;
                        this.poser_brouillon(id, cx);
                    }
                    (None, Some(e)) => {
                        this.contexte.erreur_fil = Some((id.clone(), e));
                        this.contexte.ouvert = Some(id);
                    }
                    _ => {}
                }
            },
            cx,
        );
    }

    /// The finished draft: shown whole a moment, then it lands in the send field.
    fn poser_brouillon(&mut self, id: String, cx: &mut Context<Self>) {
        self.contexte.vols += 1;
        let n = self.contexte.vols;
        self.contexte.atterrissage = Some((id.clone(), n));
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(PAUSE_VOL + DUREE_VOL).await;
            let _ = this.update(cx, |this, cx| {
                if this.contexte.atterrissage.as_ref().is_some_and(|(_, k)| *k == n) {
                    this.contexte.atterrissage = None;
                    if this.contexte.ouvert.as_deref() == Some(id.as_str()) {
                        this.contexte.ouvert = None;
                    }
                    let b = std::mem::take(&mut this.contexte.en_cours);
                    this.brouillon_contexte = Some((id, b));
                    cx.notify();
                }
            });
        })
        .detach();
    }

    /// The ✨ button, floating at the top right of the thread (like the home
    /// screen's +, in glass): it shines while there's something not yet looked at;
    /// a click opens the list. In a group, the current topic's (src/sujet.rs).
    pub(super) fn bouton_contexte(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        if self.sujet_possible(&id) {
            return self.bouton_sujet(cx);
        }
        let a = self.contexte.analyses.get(&id)?;
        if self.contexte.visibles(&id).is_empty() {
            return None;
        }
        let cle = format!("{id}\u{0}{}", a.msg);
        let neuf = !self.contexte.vus.contains(&cle);
        let ouvert = self.contexte.ouvert.as_deref() == Some(id.as_str());
        let pop = SharedString::from(format!("contexte-pop-{cle}"));
        Some(self.bouton_brillant(pop, neuf, ouvert, move |this, _| {
            this.contexte.vus.insert(cle.clone());
            this.contexte.ouvert = if this.contexte.ouvert.as_deref() == Some(id.as_str()) { None } else { Some(id.clone()) };
        }, cx))
    }

    /// The glass ✨ button: pops in (once per `pop`), shines while `neuf`.
    pub(super) fn bouton_brillant(
        &self,
        pop: SharedString,
        neuf: bool,
        ouvert: bool,
        clic: impl Fn(&mut Self, &mut Context<Self>) + 'static,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        // Themes without liquid glass (EGA, Live, Sirène): a plain button in the
        // theme's surface color, an accent border (2 px in EGA), its corners,
        // the star in accent; it shines through the border and the star only.
        let plat = th().ega || retro::retro();
        // Liquid glass (like the home screen's +): a see-through tinted veil,
        // a shiny crescent on the top edge, a light rim, a soft shadow.
        let r = 16.;
        let bouton = div()
            .id("contexte-bouton")
            .relative()
            .size(px(46.))
            .flex()
            .items_center()
            .justify_center()
            .rounded(rayon(r))
            .cursor_pointer()
            // It floats over the thread: a click on it never reaches the bubble
            // or the link under it.
            .occlude()
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_click(cx.listener(move |this, _, window, cx| {
                cx.stop_propagation();
                // The message field lets go (like the keyboard closing on Android).
                window.blur(cx);
                clic(this, cx);
                cx.notify();
            }));
        let bouton = if plat {
            bouton
                .bg(if ouvert { alpha(th().accent, 0.25) } else { th().surface })
                .when(th().ega, |d| d.border_2())
                .when(!th().ega, |d| d.border_1())
                // Shining, the border's intensity is the halo's (below).
                .border_color(if neuf { alpha(th().accent, 0.25) } else { th().accent })
                .hover(|s| s.bg(th().survol))
        } else {
            bouton
                // No backdrop blur in GPUI: a darker, more opaque veil so the
                // thread under it doesn't show through (glass without the blur).
                .bg(if ouvert { alpha(th().accent, 0.6) } else { hsla(0., 0., 0.16, 0.72) })
                .border_1()
                .border_color(hsla(0., 0., 1., 0.35))
                .shadow(vec![BoxShadow {
                    color: hsla(0., 0., 0., 0.35),
                    offset: point(px(0.), px(4.)),
                    blur_radius: px(14.),
                    spread_radius: px(0.),
                    inset: false,
                }])
                .hover(|s| s.bg(hsla(0., 0., 0.24, 0.78)))
                // The highlight: a band at the top, fading toward the middle.
                .child(
                    div()
                        .absolute()
                        .top_0()
                        .left_0()
                        .right_0()
                        .h(px(20.))
                        .rounded_t(rayon(r))
                        .bg(linear_gradient(180., linear_color_stop(hsla(0., 0., 1., 0.28), 0.), linear_color_stop(hsla(0., 0., 1., 0.), 1.))),
                )
        };
        let teinte = if plat { th().accent } else { hsla(0., 0., 1., 1.) };
        let etoile = move |o: f32| div().flex().items_center().justify_center().opacity(o).child(icone("jasette-etincelles", 22., teinte));
        let bouton = if neuf {
            // Shines while not looked at: only the intensity changes, nothing
            // moves (glass: the star and a white halo; plain: the border and the star).
            let rythme = || Animation::new(Duration::from_millis(1600)).repeat();
            let vague = |t: f32| (t * std::f32::consts::TAU).sin() * 0.5 + 0.5;
            let ega = th().ega;
            bouton
                .child(div().absolute().top_0().left_0().size_full().rounded(rayon(r)).with_animation("contexte-halo", rythme(), move |d, t| {
                    let v = vague(t);
                    if plat {
                        let d = if ega { d.border_2() } else { d.border_1() };
                        d.border_color(alpha(th().accent, 0.25 + 0.75 * v))
                    } else {
                        d.shadow(vec![BoxShadow {
                            color: hsla(0., 0., 1., 0.10 + 0.35 * v),
                            offset: point(px(0.), px(0.)),
                            blur_radius: px(6. + 12. * v),
                            spread_radius: px(0.),
                            inset: false,
                        }])
                    }
                }))
                .child(etoile(1.).with_animation("contexte-brille", rythme(), move |d, t| d.opacity(0.45 + 0.55 * vague(t))))
        } else {
            bouton.child(etoile(0.95))
        };
        // It pops in, like a lone emoji (src/pop.rs); the space is reserved.
        div()
            .size(px(46.))
            .flex()
            .items_center()
            .justify_center()
            .child(bouton.with_animation(pop, Animation::new(Duration::from_millis(420)), |d, t| {
                let s = pop::echelle_pop(t);
                d.size(px(46. * s))
            }))
            .into_any_element()
    }

    /// While the box is open or a draft is written: the send bar fades out
    /// (back in during the draft's flight, so it lands in a visible field).
    pub(super) fn saisie_cachee(&self) -> bool {
        let Some(id) = self.choisie.as_deref() else { return false };
        let vol = self.contexte.atterrissage.as_ref().is_some_and(|(c, _)| c == id);
        !vol && !self.fil_cherche_ouvert && !self.menu_conv
            && (self.contexte.redaction.as_deref() == Some(id) || (self.contexte.ouvert.as_deref() == Some(id) && self.bande_ouverte(id)))
    }

    /// Is the box really drawn for `id` (the list has points, or it's a group)?
    fn bande_ouverte(&self, id: &str) -> bool {
        self.sujet_possible(id) || !self.contexte.visibles(id).is_empty()
    }

    /// Over the thread and the send bar while the box is open: a frosted veil
    /// that neither clicks nor scroll go through (a click closes the box,
    /// except while Claude writes). GPUI has no backdrop blur: a veil.
    pub(super) fn voile_contexte(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        let ouvert = self.contexte.ouvert.as_deref() == Some(id.as_str());
        let occupe = self.contexte.redaction.as_deref() == Some(id.as_str())
            || self.contexte.atterrissage.as_ref().is_some_and(|(c, _)| *c == id);
        if !ouvert && !occupe {
            return None;
        }
        Some(
            div()
                .id("contexte-voile")
                .absolute()
                .top(px(HAUT_ENTETE))
                .left_0()
                .right_0()
                .bottom_0()
                // The whole thread veiled, down to the bottom: the send bar fades
                // out under it (src/main.rs), so nothing shows a seam there.
                // The panel's rounded bottom corners (GPUI doesn't clip children to them).
                .rounded_b(rayon(th().rayon_fil))
                .bg(alpha(th().fond, if th().sombre { 0.62 } else { 0.55 }))
                .occlude()
                .on_scroll(|_, _, cx| cx.stop_propagation())
                .when(!occupe, |d| {
                    d.on_click(cx.listener(|this, _, _, cx| {
                        this.contexte.ouvert = None;
                        cx.notify();
                    }))
                })
                .into_any_element(),
        )
    }

    /// The open box, under the ✨ button, in its glass; `vol`: it flies down
    /// into the send field (the space below it shrinks, it closes up and fades).
    /// Fills the height down to the send bar.
    pub(super) fn boite_volante(&self, contenu: Div, vol: Option<u64>) -> AnyElement {
        let boite = verre(0.96, 14.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .max_w(px(560.))
            .max_h(px(420.))
            .overflow_hidden()
            .w_full()
            .px(px(12.))
            .py(px(10.))
            .occlude()
            .child(contenu);
        let colonne = div().size_full().flex().flex_col().items_end();
        let Some(n) = vol else {
            return colonne.child(boite).into_any_element();
        };
        let anim = || Animation::new(PAUSE_VOL + DUREE_VOL);
        colonne
            .child(div().w_full().with_animation(SharedString::from(format!("contexte-vol-haut-{n}")), anim(), |d, t| {
                let p = phase_vol(t);
                d.map(|mut d| {
                    d.style().flex_grow = Some(p);
                    d
                })
            }))
            .child(boite.with_animation(SharedString::from(format!("contexte-vol-{n}")), anim(), |d, t| {
                let p = phase_vol(t);
                d.max_w(px(560. * (1. - 0.45 * p))).max_h(px(420. * (1. - p) + 48. * p)).opacity(1. - 0.85 * p * p)
            }))
            .child(div().w_full().with_animation(SharedString::from(format!("contexte-vol-bas-{n}")), anim(), |d, t| {
                let p = phase_vol(t);
                d.map(|mut d| {
                    d.style().flex_grow = Some(1. - p);
                    d
                })
            }))
            .into_any_element()
    }

    /// The draft being written, in the box: a small header and the text live.
    fn boite_redaction(&self, pret: bool) -> Div {
        let ecrit = &self.contexte.en_cours;
        let mut boite = div().flex().flex_col().gap(px(8.)).child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .when(!pret, |d| d.child(roue(14.)))
                .when(pret, |d| d.child(icone("check", 14., th().accent)))
                .child(div().text_size(px(12.)).font_weight(FontWeight::SEMIBOLD).text_color(th().accent).child(if pret {
                    tr("Brouillon prêt", "Draft ready")
                } else {
                    tr("Rédaction en cours…", "Writing…")
                })),
        );
        if !ecrit.is_empty() {
            // The end in sight: the text sits at the bottom, its start goes out at the top.
            boite = boite.child(
                div().max_h(px(340.)).overflow_hidden().flex().flex_col().justify_end().child(
                    div().text_size(px(14.)).line_height(px(21.)).text_color(th().texte_fort).child(if pret { ecrit.clone() } else { format!("{ecrit}▍") }),
                ),
            );
        }
        boite
    }

    /// The list, under the ✨ button, once opened.
    pub(super) fn bande_contexte(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        if self.sujet_possible(&id) {
            return self.bande_sujet(cx);
        }
        // « Répondre avec le contexte »: the box itself becomes the draft.
        let vol = self.contexte.atterrissage.as_ref().filter(|(c, _)| *c == id).map(|(_, n)| *n);
        if vol.is_some() || self.contexte.redaction.as_deref() == Some(id.as_str()) {
            return Some(self.boite_volante(self.boite_redaction(vol.is_some()), vol));
        }
        self.contexte.analyses.get(&id)?;
        let erreur = self.contexte.erreur_fil.as_ref().filter(|(c, _)| *c == id).map(|(_, e)| e.clone());
        let points = self.contexte.visibles(&id);
        if points.is_empty() || self.contexte.ouvert.as_deref() != Some(id.as_str()) {
            return None;
        }
        let redige = self.contexte.redaction.as_deref() == Some(id.as_str());
        let mut boite = div().flex().flex_col().gap(px(6.)).child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .child(icone("jasette-etincelles", 14., th().accent))
                .child(div().flex_1().text_size(px(12.)).font_weight(FontWeight::SEMIBOLD).text_color(th().accent).child(tr(
                    "À retenir (vous seul le voyez)",
                    "Worth remembering (only you see this)",
                )))
                .child(
                    div()
                        .id("contexte-fermer")
                        .cursor_pointer()
                        .rounded(rayon(6.))
                        .hover(|s| s.bg(th().survol))
                        .size(px(28.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone("x", 18., th().texte_pale))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.contexte.ouvert = None;
                            cx.notify();
                        })),
                ),
        );
        // A small round action on each point: ✓ done, 🕒 later.
        let action = |id_el: String, ic: &'static str, aide: &'static str| {
            div()
                .id(gpui::ElementId::Name(id_el.into()))
                .flex_none()
                .flex()
                .items_center()
                .gap(px(4.))
                .px(px(8.))
                .py(px(3.))
                .rounded(rayon(999.))
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(icone(ic, 15., th().texte_pale))
                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(aide))
        };
        for (i, p) in points.iter().enumerate() {
            let cible = p.conv.clone();
            let connue = !cible.is_empty() && cible != id && self.conv(&cible).is_some();
            let mut ligne = div()
                .id(gpui::ElementId::Name(format!("contexte-point-{i}").into()))
                .flex()
                .flex_row()
                .items_start()
                .gap(px(8.))
                .px(px(6.))
                .py(px(3.))
                .rounded(rayon(8.))
                .child(div().pt(px(2.)).child(self.logo_de(if cible.is_empty() { &id } else { &cible }, 14.)))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .gap(px(6.))
                        .child(noms::texte_noms(&format!("{} {}", genre_libelle(&p.genre), p.texte), 13., 20., th().texte_fort))
                        .children(self.ligne_echeance(&p.echeance))
                        .when(p.genre == "provenance" && !p.contact_nom.is_empty(), |d| d.child(self.ligne_contact_propose(i, &id, p, cx))),
                );
            if connue {
                ligne = ligne.cursor_pointer().hover(|s| s.bg(th().survol)).on_click(cx.listener(move |this, _, _, cx| {
                    this.choisir(cible.clone());
                    cx.notify();
                }));
            }
            let (conv_f, texte_f) = (id.clone(), p.texte.clone());
            let (conv_t, texte_t) = (id.clone(), p.texte.clone());
            let actions = div()
                .flex()
                .flex_row()
                .flex_none()
                .gap(px(2.))
                .child(action(format!("contexte-fait-{i}"), "check", tr("Fait", "Done")).on_click(cx.listener(move |this, _, _, cx| {
                    this.marquer_point(conv_f.clone(), texte_f.clone(), "fait", cx);
                    cx.notify();
                })))
                .child(action(format!("contexte-tard-{i}"), "clock", tr("Plus tard", "Later")).on_click(cx.listener(move |this, _, _, cx| {
                    this.marquer_point(conv_t.clone(), texte_t.clone(), "plus_tard", cx);
                    cx.notify();
                })));
            boite = boite.child(div().flex().flex_row().items_start().gap(px(4.)).child(ligne.flex_1().min_w(px(0.))).child(actions));
        }
        let conv = id.clone();
        boite = boite.child(
            div().flex().flex_row().items_center().gap(px(10.)).pt(px(2.)).child(
                bouton_texte("contexte-repondre", if redige { tr("Rédaction…", "Writing…") } else { tr("Répondre avec le contexte", "Reply with context") }, ACCENT)
                    .when(!redige, |d| {
                        d.on_click(cx.listener(move |this, _, _, cx| {
                            this.rediger_contexte(conv.clone(), cx);
                            cx.notify();
                        }))
                    }),
            ),
        );
        if let Some(e) = erreur {
            boite = boite.child(div().text_size(px(12.)).text_color(c(DANGER)).child(e));
        }
        Some(self.boite_volante(boite, None))
    }

    /// Under a point with a date (§10 bis): « 📅 demain 17 h » in a chip like
    /// the names' (src/noms.rs), accent; a softer red once past.
    fn ligne_echeance(&self, echeance: &str) -> Option<AnyElement> {
        let maintenant = chrono::Local::now().naive_local();
        let texte = echeance_courte(echeance, maintenant.date(), anglais())?;
        let couleur = if echeance_passee(echeance, maintenant) { c(0xf87171) } else { th().accent };
        Some(
            div()
                .flex()
                .flex_row()
                .child(
                    div()
                        .px(px(8.))
                        .py(px(1.))
                        .rounded(rayon(999.))
                        .bg(alpha(couleur, 0.12))
                        .border_1()
                        .border_color(alpha(couleur, 0.35))
                        .text_size(px(12.))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(couleur)
                        .child(texte_emoji(texte, couleur, None)),
                )
                .into_any_element(),
        )
    }

    /// The ✨ on the avatar of a conversation with a near or past deadline
    /// (§10 bis): a small disc in `fond` (the row's background), on red when
    /// late; its tooltip says which. The caller places it (list: top right;
    /// Head: top left, the unread dot being top right there).
    pub(super) fn badge_echeance(&self, conv: &str, taille: f32) -> Option<AnyElement> {
        let retard = self.contexte.echeance_de(conv)?;
        let premiere = self.contexte.echeances.get(conv).and_then(|l| l.iter().find(|e| e.retard == retard).or(l.first()));
        let quand = premiere.and_then(|e| echeance_courte(&e.echeance, chrono::Local::now().date_naive(), anglais()));
        let titre = if retard { tr("En retard", "Overdue") } else { tr("Échéance proche", "Deadline soon") };
        let aide = SharedString::from(match quand {
            Some(q) => format!("{titre} · {q}"),
            None => titre.to_string(),
        });
        let carre = th().ega || retro::retro();
        let taille = taille.round();
        let mut etincelles = (taille * 0.62).round();
        if (taille - etincelles) % 2. != 0. {
            etincelles += 1.;
        }
        // White sparkles on a blue disc (red when late): an accent-tinted icon alone didn't show on a dark list.
        let disque = if retard { c(DANGER) } else { c(ACCENT) };
        Some(
            div()
                .id(SharedString::from(format!("echeance-{conv}")))
                .size(px(taille))
                .flex()
                .items_center()
                .justify_center()
                .when(!carre, |d| d.rounded(px(taille)))
                // The same size and ring as the service logo below it (main.rs: logo_gris).
                .bg(disque)
                .when(th().sombre && taille <= 20., |d| d.border_2().border_color(th().liste))
                .when(!th().sombre, |d| d.border_1().border_color(ton(rgba(0x0000001a).into(), hsla(0., 0., 0., 0.))))
                // As on Android: the sparkles 62 % of the badge, a touch high. The
                // margin around them an even number of pixels, so they land on
                // whole pixels (crisp, not smeared over two).
                .child(div().mt(px(-1.)).child(icone("jasette-etincelles", etincelles, c(0xffffff))))
                .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(aide.clone()).build(w, cx))
                .into_any_element(),
        )
    }

    /// Under a provenance point: the organisation's icon and « Ajouter « nom »
    /// à mes contacts », then « ✓ Ajouté ».
    fn ligne_contact_propose(&self, i: usize, id: &str, p: &Point, cx: &mut Context<Self>) -> AnyElement {
        let pose = self.contact_propose_pose(id, &p.contact_nom);
        let mut ligne = div().flex().flex_row().items_center().gap(px(8.));
        if let Some(icone) = self.icone_proposee(&p.contact_photo) {
            ligne = ligne.child(avatar(&p.contact_nom, "", false, Some(&icone), 28.));
        }
        if pose {
            return ligne.child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(c(SUCCES)).child(tr("✓ Ajouté", "✓ Added"))).into_any_element();
        }
        let texte = if anglais() { format!("Add “{}” to my contacts", p.contact_nom) } else { format!("Ajouter « {} » à mes contacts", p.contact_nom) };
        let (conv, nom, photo) = (id.to_string(), p.contact_nom.clone(), p.contact_photo.clone());
        ligne
            .child(bouton_texte(gpui::ElementId::Name(format!("contexte-contact-{i}").into()), texte, ACCENT).on_click(cx.listener(move |this, _, _, cx| {
                cx.stop_propagation();
                this.ajouter_contact_propose(&conv, &nom, &photo);
                cx.notify();
            })))
            .into_any_element()
    }

    /// « Continuité de conversation », in the Jasette Server section.
    /// The service is chosen first, then its key.
    pub(super) fn contexte_vue(&self, cx: &mut Context<Self>) -> Div {
        let titre = div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte);
        let texte = |s: &'static str| div().text_size(px(13.)).text_color(th().texte).child(s);
        let pale = |s: &'static str| div().text_size(px(12.)).text_color(th().texte_pale).child(s);
        let occupe = self.contexte.occupe;
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.)).child(texte(tr(
            "Quand quelqu'un vous écrit, l'assistant retrouve ce qui s'est déjà dit ailleurs (la même personne sur un autre réseau, le même sujet avec quelqu'un d'autre) et l'affiche en haut de la conversation, pour vous seul. « Répondre avec le contexte » prépare un brouillon ; rien n'est envoyé sans vous.",
            "When someone writes to you, the assistant finds what was already said elsewhere (the same person on another network, the same subject with someone else) and shows it at the top of the conversation, for you only. « Reply with context » prepares a draft; nothing is sent without you.",
        )));
        match (self.contexte.actif, &self.contexte.cle) {
            (Some(true), cle) => {
                let choisie = self.contexte.service.as_deref().and_then(Ia::de_cle)
                    .or_else(|| cle.as_deref().and_then(Ia::de_prefixe))
                    .unwrap_or(Ia::Claude);
                boite = boite
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(icone("check", 14., c(SUCCES)))
                            .child(logo_image(choisie.image(16.), 16., false))
                            .child(div().flex_1().text_size(px(13.)).text_color(th().texte_fort).child(format!(
                                "{}. {}. {} {}",
                                tr("Activée", "On"),
                                choisie.nom(),
                                tr("Clé :", "Key:"),
                                cle.clone().unwrap_or_default()
                            )))
                            .child(
                                bouton_texte("contexte-retirer", tr("Retirer la clé", "Remove the key"), DANGER)
                                    .when(!occupe, |d| d.on_click(cx.listener(|this, _, window, cx| this.action_contexte("retirer", window, cx)))),
                            ),
                    )
                    .child(pale(texte_ia(choisie)));
            }
            (Some(false), _) => {
                let choisie = Ia::de_cle(&self.contexte_ia).unwrap_or(Ia::Claude);
                let mut rangee = div().flex().flex_row().flex_wrap().items_center().gap(px(8.));
                for i in Ia::TOUTES {
                    let actif = i == choisie;
                    rangee = rangee.child(
                        div()
                            .id(SharedString::from(format!("contexte-choix-{}", i.cle())))
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .pl(px(6.))
                            .pr(px(12.))
                            .py(px(4.))
                            .rounded(rayon(999.))
                            .cursor_pointer()
                            .border_1()
                            .border_color(if actif { c(ACCENT) } else { th().trait_fin })
                            .when(actif, |d| d.bg(ca(ACCENT, 0.1)))
                            .child(logo_image(i.image(18.), 18., false))
                            .child(
                                div()
                                    .text_size(px(13.))
                                    .when(actif, |d| d.font_weight(FontWeight::SEMIBOLD))
                                    .text_color(if actif { c(ACCENT) } else { th().texte })
                                    .child(i.nom()),
                            )
                            .when(!occupe, |d| {
                                d.on_click(cx.listener(move |this, _, _, cx| {
                                    this.contexte_ia = i.cle().into();
                                    cx.notify();
                                }))
                            }),
                    );
                }
                boite = boite
                    .child(pale(tr(
                        "Désactivée. Choisissez l'assistant, puis collez sa clé : le serveur la vérifie, puis la garde pour lui seul.",
                        "Off. Choose the assistant, then paste its key: the server checks it, then keeps it to itself.",
                    )))
                    .child(rangee)
                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!(
                        "{} {} ({}).",
                        if anglais() { format!("A {} key starts with", choisie.nom()) } else { format!("La clé {} commence par", choisie.nom()) },
                        choisie.prefixe(),
                        choisie.console()
                    )))
                    .child(
                        div().w_full().flex().flex_row().items_center().gap(px(8.)).child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.contexte_cle).appearance(false))).child(
                            bouton_texte("contexte-activer", if occupe { tr("Vérification…", "Checking…") } else { tr("Activer", "Turn on") }, ACCENT)
                                .when(!occupe, |d| d.on_click(cx.listener(|this, _, window, cx| this.action_contexte("cle", window, cx)))),
                        ),
                    );
            }
            (None, _) => boite = boite.child(pale(tr("Un instant…", "One moment…"))),
        }
        if let Some(e) = &self.contexte.erreur {
            boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(e.clone()));
        }
        div().flex().flex_col().child(titre.child(tr("Continuité de conversation", "Conversation continuity"))).child(groupe().child(boite))
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    fn jour(m: u32, j: u32) -> NaiveDate {
        NaiveDate::from_ymd_opt(2026, m, j).unwrap()
    }

    #[test]
    fn lit_les_echeances() {
        assert_eq!(lire_echeance("2026-12-15"), Some((jour(12, 15), None)));
        assert_eq!(lire_echeance("2026-12-15T17:00"), Some((jour(12, 15), NaiveTime::from_hms_opt(17, 0, 0))));
        assert_eq!(lire_echeance(""), None);
        assert_eq!(lire_echeance("demain"), None);
        assert_eq!(lire_echeance("2026-12-15T5pm"), None);
    }

    #[test]
    fn echeances_courtes() {
        let auj = jour(12, 2);
        assert_eq!(echeance_courte("2026-12-02", auj, false).as_deref(), Some("📅 aujourd'hui"));
        assert_eq!(echeance_courte("2026-12-02", auj, true).as_deref(), Some("📅 today"));
        assert_eq!(echeance_courte("2026-12-03T17:00", auj, false).as_deref(), Some("📅 demain 17 h"));
        assert_eq!(echeance_courte("2026-12-03T17:00", auj, true).as_deref(), Some("📅 tomorrow 5 PM"));
        assert_eq!(echeance_courte("2026-12-03T09:30", auj, false).as_deref(), Some("📅 demain 9 h 30"));
        assert_eq!(echeance_courte("2026-12-03T00:05", auj, true).as_deref(), Some("📅 tomorrow 12:05 AM"));
        assert_eq!(echeance_courte("2026-12-01", auj, false).as_deref(), Some("📅 hier"));
        assert_eq!(echeance_courte("2026-12-15", auj, false).as_deref(), Some("📅 15 déc."));
        assert_eq!(echeance_courte("2026-12-15", auj, true).as_deref(), Some("📅 Dec 15"));
        assert_eq!(echeance_courte("2027-01-01", auj, false).as_deref(), Some("📅 1er janv. 2027"));
        assert_eq!(echeance_courte("2027-01-01", auj, true).as_deref(), Some("📅 Jan 1, 2027"));
        assert_eq!(echeance_courte("", auj, false), None);
    }

    #[test]
    fn echeance_passee_en_fin_de_journee() {
        let midi = jour(12, 2).and_hms_opt(12, 0, 0).unwrap();
        assert!(!echeance_passee("2026-12-02", midi));
        assert!(echeance_passee("2026-12-02T11:00", midi));
        assert!(echeance_passee("2026-12-01", midi));
        assert!(!echeance_passee("", midi));
    }

    #[test]
    fn liste_des_echeances() {
        let mut c = Contexte::default();
        c.echeances_recues(&json!({"id": 0, "action": "echeances", "actif": true, "echeances": [
            {"conv": "m:1", "texte": "A", "echeance": "2026-12-01", "retard": true},
            {"conv": "m:1", "texte": "B", "echeance": "2026-12-03", "retard": false},
            {"conv": "w:2", "texte": "C", "echeance": "2026-12-03T17:00", "retard": false}
        ]}));
        assert_eq!(c.echeance_de("m:1"), Some(true));
        assert_eq!(c.echeance_de("w:2"), Some(false));
        assert_eq!(c.echeance_de("x:3"), None);
        // Off: nothing, whatever the list says.
        c.echeances_recues(&json!({"action": "echeances", "actif": false, "echeances": [{"conv": "m:1", "texte": "A", "retard": true}]}));
        assert!(c.echeances.is_empty());
    }
}

/// The points of an `analyser` (or `retenir`) answer.
fn lire_points(v: &Value) -> Vec<Point> {
    if v.get("pertinent").and_then(Value::as_bool) != Some(true) {
        return Vec::new();
    }
    v.get("points")
        .and_then(Value::as_array)
        .map(|l| {
            l.iter()
                .filter_map(|p| {
                    Some(Point {
                        genre: p.get("genre").and_then(Value::as_str).unwrap_or("contexte").to_string(),
                        texte: p.get("texte")?.as_str()?.to_string(),
                        conv: p.get("conversation").and_then(Value::as_str).unwrap_or_default().to_string(),
                        contact_nom: p.get("contact_nom").and_then(Value::as_str).unwrap_or_default().trim().to_string(),
                        contact_photo: p.get("contact_photo").and_then(Value::as_str).unwrap_or_default().to_string(),
                        echeance: p.get("echeance").and_then(Value::as_str).unwrap_or_default().trim().to_string(),
                    })
                })
                .collect()
        })
        .unwrap_or_default()
}

/// Where the messages go, with which models, for the chosen assistant.
fn texte_ia(i: Ia) -> &'static str {
    match i {
        Ia::Claude => tr(
            "Les messages utiles à l'analyse partent chez Anthropic (API Claude, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent Claude Sonnet 5.5, les brouillons Claude Opus 5.5 : environ 2 ¢ par conversation analysée. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour).",
            "The messages needed for the analysis go to Anthropic (Claude API, no training), with your key and at your cost. Analyses and summaries use Claude Sonnet 5.5, drafts Claude Opus 5.5: about 2¢ per conversation analyzed. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
        ),
        Ia::Grok => tr(
            "Les messages utiles à l'analyse partent chez xAI (API Grok), avec votre clé et à vos frais. Les analyses, les résumés et les brouillons utilisent Grok 4.7. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour).",
            "The messages needed for the analysis go to xAI (Grok API), with your key and at your cost. Analyses, summaries and drafts use Grok 4.7. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
        ),
        Ia::ChatGpt => tr(
            "Les messages utiles à l'analyse partent chez OpenAI (API ChatGPT, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent GPT-6.2 Sol, les brouillons GPT-6.3 Astra. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour).",
            "The messages needed for the analysis go to OpenAI (ChatGPT API, no training), with your key and at your cost. Analyses and summaries use GPT-6.2 Sol, drafts GPT-6.3 Astra. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
        ),
        Ia::Gemini => tr(
            "Les messages utiles à l'analyse partent chez Google (API Gemini), avec votre clé et à vos frais. Les analyses et les résumés utilisent Gemini 4 Hydrogen, les brouillons Gemini 4 Carbon. Prenez la clé d'un projet facturé : sur le palier gratuit, Google peut se servir des messages pour améliorer ses produits. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour).",
            "The messages needed for the analysis go to Google (Gemini API), with your key and at your cost. Analyses and summaries use Gemini 4 Hydrogen, drafts Gemini 4 Carbon. Use a key from a billed project: on the free tier, Google may use the messages to improve its products. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
        ),
    }
}
