//! « Résumé du sujet en cours »: in a group (or a large space), the ✨ button
//! of the conversation continuity (src/contexte.rs) asks the Jasette server
//! what is being discussed right now (serveur/resume.go, action `resumer`).
//! Claude is called only when the button is touched: opening a group only
//! asks the server for a summary already made (`garde`, free), by any device.
//! The button shines when such a summary, at the last message, is not yet
//! looked at; otherwise it stays still. The summary is written live in the
//! box itself; new messages since: « Mettre à jour ».

use super::*;
use std::time::Duration;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// A group's summary.
pub(super) struct Resume {
    /// The last message the server summarized.
    pub msg: String,
    /// The conversation's last message here when it was received ("" when
    /// that one wasn't summarized): newer messages make it out of date.
    pub a: String,
    pub texte: String,
}

#[derive(Default)]
pub(super) struct Sujets {
    pub resumes: HashMap<String, Resume>,
    /// Summaries being written: conversation → the text so far.
    pub en_cours: HashMap<String, String>,
    /// `garde` already asked (conversation + last message).
    pub gardes: HashSet<String>,
    /// Summaries looked at (conversation + message summarized).
    pub vus: HashSet<String>,
}

fn langue() -> &'static str {
    if anglais() { "en" } else { "fr" }
}

impl Jasette {
    /// A group or a large space, with the continuity on; never a private
    /// conversation nor Claude's own.
    pub(super) fn sujet_possible(&self, id: &str) -> bool {
        self.serveur_contexte().is_some()
            && self.contexte.actif == Some(true)
            && self.conv(id).is_some_and(|c| c.group || c.large)
            && !self.privee(id)
            && !id.starts_with("y:")
    }

    fn dernier_id(&self, id: &str) -> Option<String> {
        self.messages.get(id).and_then(|l| l.iter().rev().find(|m| !m.id.is_empty())).map(|m| m.id.clone())
    }

    /// Opening a group (and at each new message): a summary already made, if
    /// the server has one (never a call to Claude).
    pub(super) fn sujet_au_besoin(&mut self, cx: &mut Context<Self>) {
        let Some(id) = self.choisie.clone() else { return };
        if !self.sujet_possible(&id) {
            return;
        }
        let Some(dernier) = self.dernier_id(&id) else { return };
        if self.contexte.sujet.resumes.get(&id).is_some_and(|r| r.a == dernier) || !self.contexte.sujet.gardes.insert(format!("{id}\u{0}{dernier}")) {
            return;
        }
        let Some(cfg) = self.serveur_contexte() else { return };
        let m = json!({"action": "resumer", "conv": id, "langue": langue(), "garde": true});
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_contexte(&cfg, m, Duration::from_secs(15)) }).await;
            let _ = this.update(cx, |this, cx| {
                let Ok(v) = r else { return };
                let texte = v.get("resume").and_then(Value::as_str).unwrap_or_default().trim();
                let msg = v.get("msg").and_then(Value::as_str).unwrap_or_default();
                if texte.is_empty() || this.contexte.sujet.en_cours.contains_key(&id) || this.contexte.sujet.resumes.get(&id).is_some_and(|r| r.msg == msg) {
                    return;
                }
                let a = if msg == dernier { dernier } else { String::new() };
                this.contexte.sujet.resumes.insert(id.clone(), Resume { msg: msg.to_string(), a, texte: texte.to_string() });
                cx.notify();
            });
        })
        .detach();
    }

    /// The summary at the last message, written live in the box (streamed).
    fn resumer_sujet(&mut self, id: String, cx: &mut Context<Self>) {
        if self.contexte.sujet.en_cours.contains_key(&id) {
            return;
        }
        let a = self.dernier_id(&id).unwrap_or_default();
        self.contexte.sujet.en_cours.insert(id.clone(), String::new());
        self.contexte.erreur_fil = None;
        let m = json!({"action": "resumer", "conv": id, "langue": langue()});
        let id_p = id.clone();
        self.contexte_flux(
            m,
            move |this, x| {
                if let Some(e) = this.contexte.sujet.en_cours.get_mut(&id_p) {
                    *e = x;
                    this.son_redaction(&id_p);
                }
            },
            move |this, r, _| {
                this.contexte.sujet.en_cours.remove(&id);
                let v = match r {
                    Ok(v) => v,
                    Err(e) => {
                        this.contexte.erreur_fil = Some((id, t(e).to_string()));
                        return;
                    }
                };
                if let Some(e) = v.get("erreur").and_then(Value::as_str) {
                    this.contexte.erreur_fil = Some((id.clone(), e.to_string()));
                }
                let texte = v.get("resume").and_then(Value::as_str).unwrap_or_default().trim();
                if texte.is_empty() {
                    return;
                }
                let msg = v.get("msg").and_then(Value::as_str).unwrap_or_default().to_string();
                // Written under the user's eyes: already looked at.
                if this.contexte.ouvert.as_deref() == Some(id.as_str()) {
                    this.contexte.sujet.vus.insert(format!("{id}\u{0}{msg}"));
                }
                this.contexte.sujet.resumes.insert(id, Resume { msg, a, texte: texte.to_string() });
            },
            cx,
        );
    }

    /// The ✨ button in a group: always there (no call to Claude until it is
    /// touched); it shines only when a summary at the last message waits, unread.
    pub(super) fn bouton_sujet(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        let dernier = self.dernier_id(&id)?;
        let r = self.contexte.sujet.resumes.get(&id);
        let neuf = r.is_some_and(|r| r.a == dernier && !self.contexte.sujet.vus.contains(&format!("{id}\u{0}{}", r.msg)));
        let ouvert = self.contexte.ouvert.as_deref() == Some(id.as_str());
        let pop = SharedString::from(format!("sujet-pop-{id}"));
        Some(self.bouton_brillant(pop, neuf, ouvert, move |this, cx| {
            if this.contexte.ouvert.as_deref() == Some(id.as_str()) {
                this.contexte.ouvert = None;
                return;
            }
            this.contexte.ouvert = Some(id.clone());
            let dernier = this.dernier_id(&id).unwrap_or_default();
            match this.contexte.sujet.resumes.get(&id) {
                Some(r) if r.a == dernier => {
                    this.contexte.sujet.vus.insert(format!("{id}\u{0}{}", r.msg));
                }
                // None yet, or out of date: asked now (the server gives one already made for free).
                _ => this.resumer_sujet(id.clone(), cx),
            }
        }, cx))
    }

    /// The box in a group: the current topic, written live, then kept.
    pub(super) fn bande_sujet(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let id = self.choisie.clone()?;
        if self.contexte.ouvert.as_deref() != Some(id.as_str()) {
            return None;
        }
        let dernier = self.dernier_id(&id).unwrap_or_default();
        let en_cours = self.contexte.sujet.en_cours.get(&id);
        let resume = self.contexte.sujet.resumes.get(&id);
        let erreur = self.contexte.erreur_fil.as_ref().filter(|(c, _)| *c == id).map(|(_, e)| e.clone());
        let mut boite = div().flex().flex_col().gap(px(8.)).child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.))
                .child(if en_cours.is_some() { super::contexte::roue(14.).into_any_element() } else { icone("jasette-etincelles", 14., th().accent).into_any_element() })
                .child(div().flex_1().text_size(px(12.)).font_weight(FontWeight::SEMIBOLD).text_color(th().accent).child(if en_cours.is_some() {
                    tr("Résumé en cours…", "Summarizing…")
                } else {
                    tr("Sujet en cours (vous seul le voyez)", "Current topic (only you see this)")
                }))
                .child(
                    div()
                        .id("sujet-fermer")
                        .cursor_pointer()
                        .rounded(rayon(6.))
                        .hover(|s| s.bg(th().survol))
                        .size(px(28.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone("x", 18., th().texte_pale))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.contexte.ouvert = None;
                            cx.notify();
                        })),
                ),
        );
        // Names as chips (src/noms.rs).
        let texte = |s: String| noms::texte_noms(&s, 14., 22., th().texte_fort);
        match (en_cours, resume) {
            (Some(x), _) => {
                if !x.is_empty() {
                    // The end in sight: the text sits at the bottom.
                    boite = boite.child(div().max_h(px(340.)).overflow_hidden().flex().flex_col().justify_end().child(texte(format!("{x}▍"))));
                }
            }
            (None, Some(r)) => {
                boite = boite.child(texte(r.texte.clone()));
                if r.a != dernier {
                    let conv = id.clone();
                    boite = boite.child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(10.))
                            .pt(px(2.))
                            .child(div().flex_1().text_size(px(12.)).text_color(th().texte_pale).child(tr("Nouveaux messages depuis ce résumé.", "New messages since this summary.")))
                            .child(bouton_texte("sujet-maj", tr("Mettre à jour", "Update"), ACCENT).on_click(cx.listener(move |this, _, _, cx| {
                                this.resumer_sujet(conv.clone(), cx);
                                cx.notify();
                            }))),
                    );
                }
            }
            (None, None) => {
                if erreur.is_none() {
                    boite = boite.child(div().text_size(px(13.)).text_color(th().texte_pale).child(tr("Rien à résumer pour l'instant.", "Nothing to summarize yet.")));
                } else {
                    let conv = id.clone();
                    boite = boite.child(bouton_texte("sujet-reessayer", tr("Réessayer", "Try again"), ACCENT).on_click(cx.listener(move |this, _, _, cx| {
                        this.resumer_sujet(conv.clone(), cx);
                        cx.notify();
                    })));
                }
            }
        }
        if let Some(e) = erreur {
            boite = boite.child(div().text_size(px(12.)).text_color(c(DANGER)).child(e));
        }
        Some(self.boite_volante(boite, None))
    }
}
