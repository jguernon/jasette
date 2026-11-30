//! Snapchat (EXPERIMENTAL, pont-snapchat/INTEGRATION.md §4).
//!
//! - what the bridge refuses (no reactions, edits, removals, deletions,
//!   bridge archives, groups, notes, stories): never sent, never offered;
//! - the mandatory warning before each login (unticked « J'accepte le
//!   risque »), then the web.snapchat.com window; the `login` carries
//!   `"accepte_risque": true` and the window's cookies as they are;
//! - the three stop states (`locked`, `relogin_required`, `unavailable`):
//!   their bilingual text in Comptes and above the open conversation, and
//!   only « Se reconnecter » (which shows the warning again). Never retried
//!   by Jasette.

use super::*;

use crate::ouverts::tr;

/// Snapchat's yellow (EGA yellow in EGA) and the dark ink readable on it.
fn jaune() -> Hsla {
    if th().ega { c(EGA_JAUNE) } else { c(0xfffc00) }
}

fn encre() -> Hsla {
    if th().ega { c(EGA_NOIR) } else { c(0x1a1a1a) }
}

/// The bridge's text for received photos and videos (pont-snapchat/commandes.go).
const TEXTE_MEDIA: &str = "📷 Média Snapchat — ouvrez Snapchat pour le voir / Snapchat media — open Snapchat to see it";

/// Snapchat is server-only, on every system: without a Jasette server
/// (standalone), no local bridge is ever started (src/pont.rs) and Snapchat
/// is not offered; Settings → Accounts says why.
pub(crate) const SERVEUR_SEULEMENT: &str =
    "Snapchat fonctionne seulement avec un serveur Jasette (toujours allumé, pour garder la session en vie).";
pub(crate) const SERVEUR_SEULEMENT_EN: &str =
    "Snapchat only works with a Jasette server (always on, to keep the session alive).";

/// The commands the Snapchat bridge carries out (the others are refused
/// anyway: not sent).
pub(crate) fn accepte(cmd: &str) -> bool {
    !matches!(
        cmd,
        "react"
            | "edit"
            | "retirer"
            | "unsend"
            | "delete"
            | "archive"
            | "unarchive"
            | "create_group"
            // « Ignorer » a friend request: Jasette's archives, never Snap.
            | "ignore"
            | "note_set"
            | "note_clear"
            | "notes_list"
            | "stories"
            | "send_snap"
            | "pair"
            | "pair_phone"
            | "login_code"
            | "password"
    )
}

/// A photo Snapchat takes from Jasette: JPEG or PNG only (experimental).
pub(crate) fn image_permise(mime: &str, chemin: &std::path::Path) -> bool {
    let ext = chemin.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
    match mime {
        "image/jpeg" | "image/png" => true,
        "" | "application/octet-stream" => matches!(ext.as_str(), "jpg" | "jpeg" | "png"),
        _ => false,
    }
}

/// A light colour (Snapchat's yellow): dark ink on it.
pub(crate) fn couleur_claire(rgb: u32) -> bool {
    let (r, g, b) = (((rgb >> 16) & 0xff) as f32, ((rgb >> 8) & 0xff) as f32, (rgb & 0xff) as f32);
    0.299 * r + 0.587 * g + 0.114 * b > 186.
}

/// The bridge's texts are « français / English »: the interface's half.
pub(crate) fn moitie_langue(texte: &str) -> String {
    moitie(texte, anglais())
}

fn moitie(texte: &str, en: bool) -> String {
    match texte.split_once(" / ") {
        Some((fr, en_)) if !fr.trim().is_empty() && !en_.trim().is_empty() => (if en { en_ } else { fr }).trim().to_string(),
        _ => texte.to_string(),
    }
}

/// Replaces the media placeholder by its half, anywhere in an event.
fn traduire_media(v: &mut Value) {
    match v {
        Value::String(s) if s == TEXTE_MEDIA => *s = moitie_langue(TEXTE_MEDIA),
        Value::Array(a) => a.iter_mut().for_each(traduire_media),
        Value::Object(o) => o.values_mut().for_each(traduire_media),
        _ => {}
    }
}

/// One of the three stop states.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Blocage {
    /// `locked`, `relogin_required` or `unavailable`.
    pub etat: String,
    pub raison: String,
    /// The bridge's bilingual text, as is.
    pub texte: String,
}

impl Blocage {
    /// The text in the interface's language.
    pub(crate) fn texte_affiche(&self) -> String {
        let t = moitie_langue(&self.texte);
        if !t.is_empty() {
            return t;
        }
        match self.etat.as_str() {
            "locked" => tr("Snapchat a bloqué l'accès : Jasette s'est arrêté.", "Snapchat blocked access: Jasette stopped."),
            "relogin_required" => tr("Snapchat demande de vous reconnecter.", "Snapchat asks you to log in again."),
            _ => tr("Snapchat est indisponible.", "Snapchat is unavailable."),
        }
        .to_string()
    }

    /// `unavailable`: why, in a few words.
    pub(crate) fn raison_affichee(&self) -> Option<&'static str> {
        if self.etat != "unavailable" {
            return None;
        }
        Some(match self.raison.as_str() {
            "node_missing" => tr("Node.js manquant", "Node.js missing"),
            "helper" => tr("module Snapchat introuvable", "Snapchat helper missing"),
            "bundle_download" => tr("téléchargement de Snapchat Web impossible", "Snapchat Web download failed"),
            "bundle_incompatible" => tr("Snapchat Web a changé (mise à jour de Jasette requise)", "Snapchat Web changed (Jasette update needed)"),
            "bundle_missing" => tr("Snapchat Web incomplet", "Snapchat Web incomplete"),
            "instance" => tr("déjà ouvert ailleurs", "already open elsewhere"),
            _ => return None,
        })
    }
}

/// The Snapchat screen's state.
#[derive(Default)]
pub(crate) struct EtatSnap {
    /// The warning sheet is shown (each new login).
    pub avertissement: bool,
    /// « J'accepte le risque » ticked on that sheet.
    pub coche: bool,
    /// The risk was accepted for the window now open: its cookies may go out.
    pub risque_accepte: bool,
    /// A stop state from the bridge (kept until a new login or `ready`).
    pub blocage: Option<Blocage>,
}

/// What a `state` event means for the stop states.
fn blocage_de(v: &Value) -> Option<Option<Blocage>> {
    let s = |k: &str| v.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
    match s("state").as_str() {
        e @ ("locked" | "relogin_required" | "unavailable") => Some(Some(Blocage { etat: e.to_string(), raison: s("reason"), texte: s("text") })),
        "ready" | "connecting" | "pairing" => Some(None),
        _ => None,
    }
}

impl Jasette {
    /// A Snapchat event, before the common handling. None: handled here.
    pub(crate) fn snap_evenement(&mut self, mut v: Value) -> Option<Value> {
        let ev = v.get("ev").and_then(Value::as_str).unwrap_or_default().to_string();
        match ev.as_str() {
            "state" => match blocage_de(&v) {
                Some(Some(b)) => {
                    // Stopped: no presence, nothing retried; the cached
                    // conversations stay on screen with the banner.
                    self.presences.retain(|id, _| service_de(id) != Service::Snapchat);
                    self.snapchat.etat = Etat::NonAssocie;
                    self.snapchat.qr = None;
                    self.snap.blocage = Some(b);
                    None
                }
                Some(None) => {
                    self.snap.blocage = None;
                    Some(v)
                }
                None => Some(v),
            },
            "error" => {
                if let Some(t) = v.get("text").and_then(Value::as_str).map(moitie_langue) {
                    v["text"] = json!(t);
                }
                Some(v)
            }
            "message" | "messages" | "conversation" | "conversations" => {
                traduire_media(&mut v);
                Some(v)
            }
            _ => Some(v),
        }
    }

    /// « Connecter » / « Se reconnecter »: the warning first, always.
    pub(crate) fn snap_connecter(&mut self) {
        self.erreur = None;
        self.ajout_service = Some(Service::Snapchat);
        self.section = Some(Section::Comptes);
        if self.snapchat.connexion_ouverte {
            return;
        }
        self.snap.avertissement = true;
        self.snap.coche = false;
    }

    /// « Continuer » on the warning (ticked): the web.snapchat.com window.
    fn snap_continuer(&mut self) {
        if !self.snap.coche || !fenetre_disponible() {
            return;
        }
        self.snap.avertissement = false;
        self.snap.coche = false;
        self.snap.risque_accepte = true;
        self.lancer_fenetre(Service::Snapchat, "jasette-connexion-snapchat.py", vec!["--snapchat".into()]);
        if !self.snapchat.connexion_ouverte {
            self.snap.risque_accepte = false;
        }
    }

    /// The window's cookies: `login` with the accepted risk, cookies as they are.
    pub(crate) fn snap_retour_fenetre(&mut self, v: Value) {
        if !std::mem::take(&mut self.snap.risque_accepte) {
            return;
        }
        self.snap.blocage = None;
        self.snapchat.etat = Etat::Association;
        self.commande_svc(
            Service::Snapchat,
            json!({"cmd": "login", "accepte_risque": true, "cookies": v["cookies"], "platform": "snapchat"}),
        );
    }

    /// The detail line of the Comptes row, when stopped.
    pub(crate) fn snap_detail(&self) -> Option<String> {
        let b = self.snap.blocage.as_ref()?;
        Some(match b.raison_affichee() {
            Some(r) => format!("{} ({r})", b.texte_affiche()),
            None => b.texte_affiche(),
        })
    }

    /// The banner above an open Snapchat conversation, when stopped.
    pub(crate) fn snap_bandeau(&self, cx: &mut Context<Self>) -> Option<Div> {
        if self.choisie.as_deref().map(service_de) != Some(Service::Snapchat) {
            return None;
        }
        let detail = self.snap_detail()?;
        Some(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .mb(px(8.))
                .px(px(14.))
                .py(px(9.))
                .when(!(th().ega || retro::retro()), |d| d.rounded(rayon(12.)))
                .bg(jaune())
                .border_1()
                .border_color(encre())
                .child(div().flex_1().text_size(px(12.)).text_color(encre()).child(detail))
                .child(
                    div()
                        .id("snap-bandeau-reco")
                        .flex_none()
                        .px(px(10.))
                        .py(px(4.))
                        .when(!(th().ega || retro::retro()), |d| d.rounded(rayon(999.)))
                        .bg(encre())
                        .text_color(jaune())
                        .text_size(px(12.))
                        .font_weight(FontWeight::SEMIBOLD)
                        .cursor_pointer()
                        .child(tr("Se reconnecter", "Log in again"))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.snap_connecter();
                            cx.notify();
                        })),
                ),
        )
    }

    /// The Snapchat screen in « Comptes » (add or log in again).
    pub(crate) fn snap_ecran(&self, mut carte: Div, cx: &mut Context<Self>) -> Div {
        let compte = &self.snapchat;
        let texte = |s: String| div().text_center().text_size(px(13.)).text_color(th().texte).child(s);
        let attente = |s: &str| div().mt(px(10.)).text_color(th().texte).child(s.to_string());
        carte = carte.child(badge_experimental());
        if compte.connexion_ouverte {
            return carte.child(attente(tr("Connectez-vous dans la fenêtre web.snapchat.com…", "Sign in in the web.snapchat.com window…")));
        }
        if matches!(compte.etat, Etat::Association | Etat::Connexion) && self.snap.blocage.is_none() {
            return carte.child(attente(tr(
                "Connexion à Snapchat… (la première fois, Jasette télécharge Snapchat Web : quelques minutes)",
                "Connecting to Snapchat… (the first time, Jasette downloads Snapchat Web: a few minutes)",
            )));
        }
        // The login window (WebKitGTK) exists on Linux only: elsewhere, a note.
        if !fenetre_disponible() {
            if let Some(d) = self.snap_detail() {
                carte = carte.child(div().text_center().text_size(px(13.)).text_color(c(DANGER)).child(d));
            }
            return carte.child(texte(
                tr(
                    "Connectez Snapchat depuis le serveur Jasette (Linux) : la fenêtre de connexion n'existe que là.",
                    "Connect Snapchat from the Jasette server (Linux): the login window only exists there.",
                )
                .into(),
            ));
        }
        if self.snap.avertissement {
            return carte.child(self.snap_avertissement(cx));
        }
        if let Some(d) = self.snap_detail() {
            carte = carte.child(div().text_center().text_size(px(13.)).text_color(c(DANGER)).child(d));
        }
        carte
            .child(texte(
                tr(
                    "Jasette lit et envoie vos messages directs Snapchat (texte, et photos JPEG ou PNG à l'essai). Vous vous connectez vous-même sur web.snapchat.com, dans la fenêtre qui s'ouvre.",
                    "Jasette reads and sends your Snapchat direct messages (text, and JPEG or PNG photos on trial). You log in yourself on web.snapchat.com, in the window that opens.",
                )
                .into(),
            ))
            .child(
                Self::bouton_principal(
                    "snap-connecter",
                    if self.snap.blocage.is_some() { tr("Se reconnecter", "Log in again") } else { tr("Continuer", "Continue") },
                )
                .mt(px(6.))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.snap_connecter();
                    cx.notify();
                })),
            )
    }

    /// The mandatory warning (INTEGRATION.md §4), unticked each time.
    fn snap_avertissement(&self, cx: &mut Context<Self>) -> Div {
        let coche = self.snap.coche;
        let carre = th().ega || retro::retro();
        let case = div()
            .size(px(18.))
            .flex_none()
            .flex()
            .items_center()
            .justify_center()
            .when(!carre, |d| d.rounded(px(5.)))
            .border_2()
            .border_color(if coche { th().accent } else { th().texte_pale })
            .when(coche, |d| d.bg(th().accent).child(icone("check", 12., blanc(1.))));
        let continuer = div()
            .id("snap-continuer")
            .flex()
            .items_center()
            .justify_center()
            .px(px(26.))
            .py(px(11.))
            .when(!carre, |d| d.rounded(rayon(999.)))
            .font_weight(FontWeight::SEMIBOLD)
            .child(tr("Continuer", "Continue"));
        let continuer = if coche {
            continuer
                .bg(degrade_accent())
                .text_color(blanc(1.))
                .cursor_pointer()
                .hover(|s| s.opacity(0.92))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.snap_continuer();
                    cx.notify();
                }))
        } else {
            // Disabled until ticked.
            continuer.bg(th().survol).text_color(th().texte_pale)
        };
        div()
            .w_full()
            .flex()
            .flex_col()
            .gap(px(10.))
            .p(px(14.))
            .when(!carre, |d| d.rounded(rayon(14.)))
            .border_1()
            .border_color(c(AVERTI))
            .bg(ton(blanc(0.7), th().surface))
            .child(
                div()
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .child(tr("Snapchat (expérimental)", "Snapchat (experimental)")),
            )
            .child(div().text_size(px(13.)).text_color(th().texte).child(tr(
                "Jasette n'est pas une application officielle de Snapchat. Les conditions d'utilisation de Snap interdisent les clients tiers : votre compte peut être limité, verrouillé temporairement ou banni. Utilisez de préférence un compte de test. Jasette ne voit jamais votre mot de passe : vous vous connectez vous-même sur web.snapchat.com. Les médias reçus, les snaps et les stories ne sont pas pris en charge. Si Snapchat refuse l'accès, Jasette s'arrête et ne réessaie jamais tout seul.",
                "Jasette is not an official Snapchat app. Snap's terms of service forbid third-party clients: your account can be limited, temporarily locked or banned. Preferably use a test account. Jasette never sees your password: you log in yourself on web.snapchat.com. Received media, snaps and stories are not supported. If Snapchat refuses access, Jasette stops and never retries on its own.",
            )))
            .child(
                div()
                    .id("snap-accepte")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .cursor_pointer()
                    .child(case)
                    .child(div().text_size(px(13.)).text_color(th().texte_fort).child(tr("J'accepte le risque", "I accept the risk")))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.snap.coche = !this.snap.coche;
                        cx.notify();
                    })),
            )
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_center()
                    .gap(px(12.))
                    .child(continuer)
                    .child(bouton_texte("snap-annuler", t("Annuler"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                        this.snap.avertissement = false;
                        this.snap.coche = false;
                        this.ajout_service = None;
                        cx.notify();
                    }))),
            )
    }
}

/// Is there a Snapchat login window here? (connexion/jasette-connexion-snapchat.py,
/// WebKitGTK: Linux only; the Windows and macOS helpers have no Snapchat mode.)
pub(crate) fn fenetre_disponible() -> bool {
    cfg!(target_os = "linux")
}

/// « Expérimental », next to Snapchat's name: black on yellow, in every theme.
pub(crate) fn badge_experimental() -> Div {
    div()
        .flex_none()
        .px(px(6.))
        .py(px(1.))
        .when(!(th().ega || retro::retro()), |d| d.rounded(rayon(6.)))
        .bg(jaune())
        .border_1()
        .border_color(encre())
        .text_size(px(10.))
        .font_weight(FontWeight::BOLD)
        .text_color(encre())
        .child(tr("Expérimental", "Experimental"))
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn jamais_de_pont_local() {
        assert!(crate::pont::Pont::lancer_meta("snapchat").is_err());
    }

    #[test]
    fn commandes_refusees() {
        for cmd in ["react", "edit", "retirer", "delete", "archive", "create_group", "note_set", "stories", "ignore"] {
            assert!(!accepte(cmd), "{cmd}");
            assert!(!Service::Snapchat.accepte(cmd), "{cmd}");
        }
        for cmd in ["send", "send_media", "read", "login", "conversations", "messages", "unpair", "new", "search", "accept"] {
            assert!(Service::Snapchat.accepte(cmd), "{cmd}");
        }
        assert!(!Service::Snapchat.reactions_envoyables());
        assert!(!Service::Snapchat.cree_groupes());
        assert!(!Service::Snapchat.supprimable() && !Service::Snapchat.archive_native());
        assert!(!Service::Snapchat.ouvert_accepte("edit") && !Service::Snapchat.ouvert_accepte("retirer"));
    }

    #[test]
    fn service() {
        assert_eq!(Service::Snapchat.prefixe(), "p:");
        assert_eq!(Service::Snapchat.cle(), "snapchat");
        assert!(service_de("p:0f8e-uuid") == Service::Snapchat);
        assert!(Service::Snapchat.facultatif());
        // After Zulip in the default order, then only Claude (as the server's ordreServices).
        let o = ordonner_services(&[]);
        assert!(o[o.len() - 2] == Service::Snapchat && *o.last().unwrap() == Service::Claude);
    }

    #[test]
    fn photos() {
        let p = std::path::Path::new("a.JPG");
        assert!(image_permise("", p) && image_permise("image/png", p));
        assert!(!image_permise("image/webp", p) && !image_permise("image/gif", p) && !image_permise("audio/ogg", p));
        assert!(!image_permise("", std::path::Path::new("a.webp")));
    }

    #[test]
    fn langue() {
        let t = "Snapchat est déjà ouvert ailleurs. / Snapchat is already open elsewhere.";
        assert_eq!(moitie(t, false), "Snapchat est déjà ouvert ailleurs.");
        assert_eq!(moitie(t, true), "Snapchat is already open elsewhere.");
        assert_eq!(moitie("sans barre", true), "sans barre");
        assert!(couleur_claire(0xfffc00) && !couleur_claire(0x0a66c2));
    }

    #[test]
    fn etats() {
        let v = json!({"ev": "state", "state": "locked", "reason": "locked", "text": "Bloqué / Locked"});
        let b = blocage_de(&v).unwrap().unwrap();
        assert_eq!((b.etat.as_str(), b.raison.as_str()), ("locked", "locked"));
        assert_eq!(blocage_de(&json!({"state": "ready"})), Some(None));
        assert_eq!(blocage_de(&json!({"state": "unpaired"})), None);
        let u = Blocage { etat: "unavailable".into(), raison: "node_missing".into(), texte: String::new() };
        assert!(u.raison_affichee().is_some());
        let mut m = json!({"items": [{"text": TEXTE_MEDIA}]});
        traduire_media(&mut m);
        assert_ne!(m["items"][0]["text"], json!(TEXTE_MEDIA));
    }
}
