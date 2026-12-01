//! « Continuité de conversation »: when someone writes, the Jasette server
//! asks Claude what was already said elsewhere (the same person on other
//! networks, the same subject with someone else), and a band at the top of
//! the conversation shows it, for the user only. « Répondre avec le
//! contexte » puts a draft in the send field; nothing is sent by itself.
//!
//! The work is on the server (serveur/contexte.go), with the Claude API key
//! given here, in Settings > Jasette Server (next to the MCP connection).
//! Only with a Jasette server (Server or Client mode).

use super::*;
use std::time::Duration;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// One thing worth remembering, and the conversation where it was said.
#[derive(Clone, Debug)]
pub(super) struct Point {
    /// attend_ma_reponse, attend_sa_reponse, repondu, contexte.
    pub genre: String,
    pub texte: String,
    pub conv: String,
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
    /// The key, masked (sk-ant-…abcd).
    pub cle: Option<String>,
    pub occupe: bool,
    pub erreur: Option<String>,
    /// By conversation: the last analysis received (pertinent or not).
    pub analyses: HashMap<String, Analyse>,
    /// Requests in flight (conversation + message).
    pub demandes: HashSet<String>,
    /// Bands closed by the user (conversation + message).
    pub fermes: HashSet<String>,
    /// The conversation whose draft is being written.
    pub redaction: Option<String>,
    pub erreur_fil: Option<(String, String)>,
}

fn lire_etat(v: &Value) -> (bool, Option<String>, Option<String>) {
    (
        v.get("actif").and_then(Value::as_bool).unwrap_or(false),
        v.get("cle").and_then(Value::as_str).map(str::to_string),
        v.get("erreur").and_then(Value::as_str).map(str::to_string),
    )
}

/// The point's kind, as a short label before its text.
fn genre_libelle(genre: &str) -> &'static str {
    match genre {
        "attend_ma_reponse" => tr("❓ À répondre :", "❓ To answer:"),
        "attend_sa_reponse" => tr("⏳ En attente :", "⏳ Waiting:"),
        "repondu" => tr("✅ Répondu :", "✅ Answered:"),
        _ => "💬",
    }
}

impl Jasette {
    fn serveur_contexte(&self) -> Option<pont::ConfigServeur> {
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
            m["cle"] = json!(cle);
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
                        let (actif, cle, erreur) = lire_etat(&v);
                        this.contexte.actif = Some(actif);
                        this.contexte.cle = cle;
                        this.contexte.erreur = erreur;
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
            let _ = this.update(cx, |this, cx| {
                this.contexte.occupe = false;
                let (actif, cle, _) = r.as_ref().map(lire_etat).unwrap_or((false, None, None));
                this.contexte.actif = Some(actif);
                this.contexte.cle = cle;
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
        // Not in a group, a large space, a private conversation or Claude's own.
        if self.conv(&id).is_none_or(|c| c.group || c.large) || self.privee(&id) || id.starts_with("y:") {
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
            let _ = this.update(cx, |this, cx| {
                let Ok(v) = r else { return };
                if let Some(e) = v.get("erreur").and_then(Value::as_str) {
                    eprintln!("jasette : continuité : {e}");
                    this.contexte.erreur_fil = Some((id.clone(), e.to_string()));
                }
                let points = if v.get("pertinent").and_then(Value::as_bool) == Some(true) {
                    v.get("points")
                        .and_then(Value::as_array)
                        .map(|l| {
                            l.iter()
                                .filter_map(|p| {
                                    Some(Point {
                                        genre: p.get("genre").and_then(Value::as_str).unwrap_or("contexte").to_string(),
                                        texte: p.get("texte")?.as_str()?.to_string(),
                                        conv: p.get("conversation").and_then(Value::as_str).unwrap_or_default().to_string(),
                                    })
                                })
                                .collect()
                        })
                        .unwrap_or_default()
                } else {
                    Vec::new()
                };
                let recu = v.get("msg").and_then(Value::as_str).unwrap_or(&msg).to_string();
                this.contexte.analyses.insert(id.clone(), Analyse { msg: recu, points });
                cx.notify();
            });
        })
        .detach();
    }

    /// « Répondre avec le contexte »: the draft goes into the send field.
    fn rediger_contexte(&mut self, id: String, cx: &mut Context<Self>) {
        let Some(cfg) = self.serveur_contexte() else { return };
        if self.contexte.redaction.is_some() {
            return;
        }
        self.contexte.redaction = Some(id.clone());
        self.contexte.erreur_fil = None;
        let m = json!({"action": "repondre", "conv": id, "langue": if anglais() { "en" } else { "fr" }});
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_contexte(&cfg, m, Duration::from_secs(120)) }).await;
            let _ = this.update(cx, |this, cx| {
                this.contexte.redaction = None;
                match r {
                    Ok(v) => match (v.get("brouillon").and_then(Value::as_str).filter(|b| !b.trim().is_empty()), v.get("erreur").and_then(Value::as_str)) {
                        (Some(b), _) if this.choisie.as_deref() == Some(id.as_str()) => this.brouillon_contexte = Some(b.to_string()),
                        (_, Some(e)) => this.contexte.erreur_fil = Some((id.clone(), e.to_string())),
                        _ => {}
                    },
                    Err(e) => this.contexte.erreur_fil = Some((id.clone(), t(e).to_string())),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// The band at the top of the open conversation, when something relevant was found.
    pub(super) fn bande_contexte(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        let a = self.contexte.analyses.get(&id)?;
        let erreur = self.contexte.erreur_fil.as_ref().filter(|(c, _)| *c == id).map(|(_, e)| e.clone());
        if a.points.is_empty() || self.contexte.fermes.contains(&format!("{id}\u{0}{}", a.msg)) {
            return None;
        }
        let ferme = format!("{id}\u{0}{}", a.msg);
        let redige = self.contexte.redaction.as_deref() == Some(id.as_str());
        let mut boite = div().flex().flex_col().gap(px(6.)).child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .child(icone("sparkles", 14., th().accent))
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
                        .p(px(2.))
                        .child(icone("x", 13., th().texte_pale))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.contexte.fermes.insert(ferme.clone());
                            cx.notify();
                        })),
                ),
        );
        for (i, p) in a.points.iter().enumerate() {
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
                .child(div().pt(px(2.)).child(logo(service_de(if cible.is_empty() { &id } else { &cible }), 14.)))
                .child(div().flex_1().min_w(px(0.)).text_size(px(13.)).text_color(th().texte_fort).child(format!("{} {}", genre_libelle(&p.genre), p.texte)));
            if connue {
                ligne = ligne.cursor_pointer().hover(|s| s.bg(th().survol)).on_click(cx.listener(move |this, _, _, cx| {
                    this.choisir(cible.clone());
                    cx.notify();
                }));
            }
            boite = boite.child(ligne);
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
        Some(
            verre(0.96, 14.)
                .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
                .shadow(ombre_verre())
                .max_w(px(560.))
                .w_full()
                .px(px(12.))
                .py(px(10.))
                .occlude()
                .child(boite)
                .into_any_element(),
        )
    }

    /// « Continuité de conversation (Claude) », in the Jasette Server section.
    pub(super) fn contexte_vue(&self, cx: &mut Context<Self>) -> Div {
        let titre = div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte);
        let texte = |s: &'static str| div().text_size(px(13.)).text_color(th().texte).child(s);
        let pale = |s: &'static str| div().text_size(px(12.)).text_color(th().texte_pale).child(s);
        let occupe = self.contexte.occupe;
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.)).child(texte(tr(
            "Quand quelqu'un vous écrit, Claude retrouve ce qui s'est déjà dit ailleurs (la même personne sur un autre réseau, le même sujet avec quelqu'un d'autre) et l'affiche en haut de la conversation, pour vous seul. « Répondre avec le contexte » prépare un brouillon ; rien n'est envoyé sans vous.",
            "When someone writes to you, Claude finds what was already said elsewhere (the same person on another network, the same subject with someone else) and shows it at the top of the conversation, for you only. « Reply with context » prepares a draft; nothing is sent without you.",
        )));
        match (self.contexte.actif, &self.contexte.cle) {
            (Some(true), cle) => {
                boite = boite
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(icone("check", 14., c(SUCCES)))
                            .child(div().flex_1().text_size(px(13.)).text_color(th().texte_fort).child(format!(
                                "{} {}",
                                tr("Activée. Clé :", "On. Key:"),
                                cle.clone().unwrap_or_default()
                            )))
                            .child(
                                bouton_texte("contexte-retirer", tr("Retirer la clé", "Remove the key"), DANGER)
                                    .when(!occupe, |d| d.on_click(cx.listener(|this, _, window, cx| this.action_contexte("retirer", window, cx)))),
                            ),
                    )
                    .child(pale(tr(
                        "Les messages utiles à l'analyse partent chez Anthropic (API Claude, sans entraînement), avec votre clé et à vos frais : quelques sous par conversation analysée.",
                        "The messages needed for the analysis go to Anthropic (Claude API, no training), with your key and at your cost: a few cents per conversation analyzed.",
                    )));
            }
            (Some(false), _) => {
                boite = boite
                    .child(pale(tr(
                        "Désactivée. Collez une clé de l'API Claude (console.anthropic.com > API Keys) : le serveur la vérifie, puis la garde pour lui seul.",
                        "Off. Paste a Claude API key (console.anthropic.com > API Keys): the server checks it, then keeps it to itself.",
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
        div().flex().flex_col().child(titre.child(tr("Continuité de conversation (Claude)", "Conversation continuity (Claude)"))).child(groupe().child(boite))
    }
}
