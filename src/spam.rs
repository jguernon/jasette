//! Per-conversation spam: « Marquer comme spam » (the open conversation's « … »
//! menu and right-click in the list, just under « Classer… »)
//! files the conversation in the Spam folder and mutes it with no end.
//! It leaves the inbox, automatic groups, the Head,
//! favorites, pinned, archives and search; its new
//! messages don't bring it back, never notify and don't count toward
//! unread (inbox, icon).
//!
//! Kept in the settings (`spam`: id → time of marking in ms) and shared
//! by the Jasette server if there is one (mark `spam`, serveur/PROTOCOLE.md
//! §5.5). « Ce n'est pas du spam » removes the mark and the endless mute
//! set along with it.
//!
//! The Spam folder is in Settings > Spam: the list of marked
//! conversations (« Ce n'est pas du spam », « Supprimer » where the service can
//! delete a conversation, « Tout vider »); clicking one opens it
//! in the list's Spam view. A deleted conversation keeps its mark:
//! if the sender writes again, the conversation goes straight back to Spam.
//!
//! For a one-on-one Google Messages conversation (SMS/RCS), the
//! confirmation dialog also offers « Marquer comme spam et envoyer STOP »: the exact
//! text `STOP` goes out via the ordinary `send` command, only on that click.

use super::*;
use std::collections::BTreeMap;

/// The text sent to unsubscribe from bulk SMS.
pub(crate) const TEXTE_STOP: &str = "STOP";

/// « Envoyer STOP » is only offered for a one-on-one Google Messages
/// (SMS/RCS) conversation.
pub(crate) fn stop_offert(id: &str, groupe: bool, grand: bool) -> bool {
    service_de(id) == Service::GoogleMessages && !groupe && !grand
}

/// Is conversation `id` marked as spam?
pub(crate) fn marquee(spam: &BTreeMap<String, i64>, id: &str) -> bool {
    spam.contains_key(id)
}

/// Is a system notification allowed for a new message from
/// `id`? Never for spam (even if its mute was lifted), nor for a
/// muted conversation (src/sourdine.rs).
pub(crate) fn notification_permise(spam: &BTreeMap<String, i64>, sourdine: &BTreeMap<String, i64>, id: &str, maintenant: i64) -> bool {
    !marquee(spam, id) && !sourdine::active(sourdine, id, maintenant)
}

/// The Spam folder's conversations that can be deleted (the service can
/// do it) and those that remain.
pub(crate) fn a_vider(ids: &[String]) -> (Vec<String>, Vec<String>) {
    ids.iter().cloned().partition(|id| service_de(id).supprimable())
}

/// The « Marquer comme spam » dialog: the conversation, its name, and whether
/// « envoyer STOP » is offered.
#[derive(Clone)]
pub(crate) struct ModaleSpam {
    pub id: String,
    pub nom: String,
    pub stop: bool,
}

/// The on-screen spam state: the confirmation dialog and the
/// Spam folder's confirmations (a deletion, « Tout vider »).
#[derive(Default)]
pub(crate) struct EtatSpam {
    pub modale: Option<ModaleSpam>,
    /// « Supprimer » clicked once on this folder conversation.
    pub confirmer: Option<String>,
    /// « Tout vider » clicked once.
    pub vider: bool,
}

impl Jasette {
    /// Conversation `id` is marked as spam.
    pub(crate) fn en_spam(&self, id: &str) -> bool {
        marquee(&self.reglages.spam, id)
    }

    /// The Spam folder: loaded, archived or cached (not private ones),
    /// most recently marked first.
    pub(crate) fn liste_spam(&self) -> Vec<&Conv> {
        let mut vues = HashSet::new();
        let mut l: Vec<&Conv> = self
            .convs
            .iter()
            .chain(self.archives.iter())
            .chain(self.fantomes.iter())
            .filter(|c| self.en_spam(&c.id) && !self.privee(&c.id) && !self.en_poubelle(&c.id) && vues.insert(c.id.as_str()))
            .collect();
        let quand = |c: &Conv| self.reglages.spam.get(&c.id).copied().unwrap_or(0);
        l.sort_by(|a, b| quand(b).cmp(&quand(a)).then(b.time.cmp(&a.time)));
        l
    }

    /// Marks `id` as spam: endless mute, out of the Head, favorites
    /// and pinned; `stop`: also sends « STOP » (one-on-one Google
    /// only, on explicit click).
    pub(crate) fn marquer_spam(&mut self, id: &str, stop: bool) {
        let conv = self.conv(id).map(|c| (c.group, c.large));
        if stop
            && let Some((groupe, grand)) = conv
            && stop_offert(id, groupe, grand)
            && self.etat_de(Service::GoogleMessages) == Etat::Pret
        {
            let tmp = self.en_attente(id, TEXTE_STOP.to_string(), String::new(), Vec::new());
            self.commande(json!({"cmd": "send", "conv": id, "text": TEXTE_STOP, "tmp_id": tmp}));
        }
        let r = &mut self.reglages;
        r.spam.insert(id.to_string(), maintenant_ms());
        r.sourdine.insert(id.to_string(), 0);
        r.head.retain(|x| x != id);
        r.etoiles.retain(|x| x != id);
        r.epingles.retain(|x| x != id);
        if self.choisie.as_deref() == Some(id) && self.vue != Vue::Spam {
            self.choisie = None;
            self.menu_conv = false;
            self.fil_cherche_ouvert = false;
        }
        self.resultats_msgs.retain(|m| m.conv != id);
        self.marques_changees();
    }

    /// « Ce n'est pas du spam »: the mark goes away, and the endless mute
    /// set along with it.
    pub(crate) fn pas_spam(&mut self, id: &str) {
        let r = &mut self.reglages;
        if r.spam.remove(id).is_none() {
            return;
        }
        if r.sourdine.get(id) == Some(&0) {
            r.sourdine.remove(id);
        }
        self.marques_changees();
    }

    /// The menu entry: « Ce n'est pas du spam » for a marked
    /// conversation, otherwise « Marquer comme spam » (which opens the confirmation).
    pub(crate) fn entree_spam(&self, id: &str) -> (&'static str, &'static str) {
        if self.en_spam(id) {
            ("shield-check", t("Ce n'est pas du spam"))
        } else {
            ("shield-alert", t("Marquer comme spam"))
        }
    }

    /// The menu entry's action (see `entree_spam`).
    pub(crate) fn basculer_spam(&mut self, id: String) {
        if self.en_spam(&id) {
            self.pas_spam(&id);
            return;
        }
        let Some(c) = self.conv(&id) else { return };
        let nom = self.nom_affiche(c);
        let stop = stop_offert(&id, c.group, c.large);
        self.spam.modale = Some(ModaleSpam { id, nom, stop });
    }

    /// Opens a Spam folder conversation in the list's Spam view.
    pub(crate) fn ouvrir_spam(&mut self, id: String) {
        self.section = None;
        self.galerie = None;
        self.vue = Vue::Spam;
        self.spam.confirmer = None;
        self.spam.vider = false;
        self.choisir(id);
    }

    /// « Tout vider »: deletes the folder's conversations whose service
    /// can do it (the same command as « Supprimer la conversation »);
    /// the others remain. Marks remain: if the sender writes again,
    /// the conversation goes straight back to Spam.
    pub(crate) fn vider_spam(&mut self) {
        let ids: Vec<String> = self.liste_spam().iter().map(|c| c.id.clone()).collect();
        let (oui, _) = a_vider(&ids);
        for id in oui {
            self.supprimer_conversation(&id);
        }
        self.spam.vider = false;
        self.spam.confirmer = None;
    }

    /// The « Marquer comme spam » dialog: « Marquer comme spam », for an
    /// SMS « Marquer comme spam et envoyer STOP », and « Annuler ». Esc or
    /// a click outside: closed without changing anything.
    pub(crate) fn modale_spam_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let m = self.spam.modale.clone()?;
        let rangee = |cle: &'static str, ic: &'static str, titre: &'static str, detail: Option<&'static str>, couleur: Hsla| {
            div()
                .id(cle)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(10.))
                .py(px(9.))
                .rounded(rayon(12.))
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(
                    div()
                        .size(px(34.))
                        .flex_none()
                        .rounded(rayon(999.))
                        .border_1()
                        .border_color(th().trait_fin)
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone(ic, 17., couleur)),
                )
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .gap(px(1.))
                        .child(div().text_size(px(14.5)).font_weight(FontWeight::SEMIBOLD).text_color(couleur).child(titre))
                        .children(detail.map(|d| div().text_size(px(12.)).text_color(th().texte_pale).child(d))),
                )
        };
        let id = m.id.clone();
        let mut liste = div().flex().flex_col().gap(px(2.)).child(
            rangee("spam-marquer", "shield-alert", t("Marquer comme spam"), None, th().texte_fort).on_click(cx.listener(
                move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.spam.modale = None;
                    this.marquer_spam(&id, false);
                    cx.notify();
                },
            )),
        );
        if m.stop {
            let id = m.id.clone();
            liste = liste.child(
                rangee(
                    "spam-stop",
                    "message-square-x",
                    t("Marquer comme spam et envoyer STOP"),
                    Some(t("Envoie le message STOP à ce numéro pour te désinscrire.")),
                    th().texte_fort,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.spam.modale = None;
                    this.marquer_spam(&id, true);
                    cx.notify();
                })),
            );
        }
        liste = liste.child(rangee("spam-annuler", "x", t("Annuler"), None, th().texte_pale).on_click(cx.listener(|this, _, _, cx| {
            cx.stop_propagation();
            this.spam.modale = None;
            cx.notify();
        })));
        Some(
            div()
                .id("modale-spam")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.spam.modale = None;
                    cx.notify();
                }))
                .child(
                    groupe()
                        .id("modale-spam-carte")
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .w(px(400.))
                        .px(px(14.))
                        .py(px(14.))
                        .gap(px(8.))
                        .on_click(|_, _, cx| cx.stop_propagation())
                        .child(
                            div()
                                .px(px(10.))
                                .flex()
                                .flex_col()
                                .gap(px(2.))
                                .child(div().text_size(px(16.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(t("Marquer comme spam")))
                                .child(div().truncate().text_size(px(12.5)).text_color(th().texte_pale).child(m.nom))
                                .child(div().pt(px(4.)).text_size(px(12.5)).text_color(th().texte_pale).child(t(
                                    "Elle quitte la boîte de réception, ne notifie plus et va dans Réglages > Spam.",
                                ))),
                        )
                        .child(liste),
                )
                .into_any_element(),
        )
    }

    /// Settings > Spam: the folder. Each conversation (avatar, name, preview,
    /// marking date) opens with a click; « Ce n'est pas du spam »,
    /// « Supprimer » (two clicks, where the service allows it); « Tout vider ».
    pub(crate) fn reglages_spam(&self, cx: &mut Context<Self>) -> AnyElement {
        let l = self.liste_spam();
        let ids: Vec<String> = l.iter().map(|c| c.id.clone()).collect();
        let (oui, non) = a_vider(&ids);
        let mut carte = carte_section("Spam");
        if l.is_empty() {
            return carte
                .child(groupe().child(div().px(px(16.)).py(px(16.)).text_color(th().texte_pale).child(t(
                    "Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… ».",
                ))))
                .into_any_element();
        }
        // « Tout vider »: two clicks, with the count.
        let texte_vider = if self.spam.vider {
            if anglais() {
                format!("Delete {} conversation(s)?", oui.len())
            } else {
                format!("Supprimer {} conversation(s) ?", oui.len())
            }
        } else {
            t("Tout vider").to_string()
        };
        let mut haut = div().flex().flex_row().items_center().gap(px(8.)).pb(px(10.)).child(
            // Two lines, like Android: the count, then what it means.
            div()
                .flex_1()
                .flex()
                .flex_col()
                .text_size(px(12.5))
                .text_color(th().texte_pale)
                .child(format!("{} conversation(s)", l.len()))
                .child(if anglais() { "No notifications, out of the inbox" } else { "Sans notification, hors de la boîte" }),
        );
        if !oui.is_empty() {
            haut = haut.child(
                div()
                    .id("spam-vider")
                    .px(px(14.))
                    .py(px(6.))
                    .rounded(rayon(999.))
                    .text_size(px(13.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .cursor_pointer()
                    .bg(alpha(th().danger, if self.spam.vider { 0.18 } else { 0.1 }))
                    .text_color(th().danger)
                    .hover(|s| s.bg(alpha(th().danger, 0.22)))
                    .child(texte_vider)
                    .on_click(cx.listener(|this, _, _, cx| {
                        if this.spam.vider {
                            this.vider_spam();
                        } else {
                            this.spam.vider = true;
                            this.spam.confirmer = None;
                        }
                        cx.notify();
                    })),
            );
            if self.spam.vider {
                haut = haut.child(bouton_texte("spam-vider-annuler", t("Annuler"), 0x64748b).on_click(cx.listener(|this, _, _, cx| {
                    this.spam.vider = false;
                    cx.notify();
                })));
            }
        }
        carte = carte.child(haut);
        let mut g = groupe();
        let n = l.len();
        for (i, c) in l.into_iter().enumerate() {
            let nom = self.nom_affiche(c);
            let quand = self.reglages.spam.get(&c.id).copied().unwrap_or(0);
            let detail = if quand > 0 {
                format!("{} · {}", if anglais() { format!("Marked {}", heure(quand, true)) } else { format!("Marquée {}", heure(quand, true)) }, c.preview)
            } else {
                c.preview.clone()
            };
            let supprimable = service_de(&c.id).supprimable();
            let confirmer = self.spam.confirmer.as_deref() == Some(c.id.as_str());
            let (id_o, id_p, id_s) = (c.id.clone(), c.id.clone(), c.id.clone());
            let mut rang = div()
                .id(SharedString::from(format!("spam-{}", c.id)))
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(14.))
                .py(px(10.))
                .child(
                    div()
                        .id(SharedString::from(format!("spam-ouvrir-{}", c.id)))
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(12.))
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.8))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.ouvrir_spam(id_o.clone());
                            cx.notify();
                        }))
                        .child(self.avatar_conv(c, &nom, 40.))
                        .child(
                            div()
                                .flex_1()
                                .min_w(px(0.))
                                .flex()
                                .flex_col()
                                .gap(px(2.))
                                .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte_emoji(
                                    nom.clone(),
                                    th().texte_fort,
                                    Some(FontWeight::SEMIBOLD),
                                )))
                                .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                        ),
                )
                .child(bouton_icone(SharedString::from(format!("spam-pas-{}", c.id)), "circle-check", t("Pas du spam"), super::c(ACCENT_2), false).on_click(
                    cx.listener(move |this, _, _, cx| {
                        this.pas_spam(&id_p);
                        cx.notify();
                    }),
                ));
            if supprimable {
                rang = rang.child(
                    bouton_icone(
                        SharedString::from(format!("spam-suppr-{}", c.id)),
                        "trash",
                        if confirmer { t("Confirmer la suppression") } else { t("Supprimer") },
                        th().danger,
                        confirmer,
                    )
                    .on_click(cx.listener(move |this, _, _, cx| {
                            if this.spam.confirmer.as_deref() == Some(id_s.as_str()) {
                                this.supprimer_conversation(&id_s);
                                this.spam.confirmer = None;
                            } else {
                                this.spam.confirmer = Some(id_s.clone());
                                this.spam.vider = false;
                            }
                            cx.notify();
                        })),
                );
            }
            g = g.child(rang);
            if i + 1 < n {
                g = g.child(separateur());
            }
        }
        carte = carte.child(g);
        if !non.is_empty() {
            let note = if anglais() {
                format!(
                    "{} conversation(s) can't be deleted from Jasette for their service: they stay here, silent. Delete them in the service's app if needed.",
                    non.len()
                )
            } else {
                format!(
                    "{} conversation(s) ne peuvent pas être supprimée(s) depuis Jasette pour leur service : elles restent ici, sans bruit. Supprime-les dans l'app du service au besoin.",
                    non.len()
                )
            };
            carte = carte.child(div().px(px(6.)).pt(px(12.)).text_size(px(12.)).text_color(th().texte_pale).child(note));
        }
        carte.into_any_element()
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    /// « Envoyer STOP »: only a one-on-one Google conversation.
    #[test]
    fn stop_seulement_google_a_deux() {
        assert!(stop_offert("15145551234", false, false));
        assert!(!stop_offert("15145551234", true, false));
        assert!(!stop_offert("m:42", false, false));
        assert!(!stop_offert("w:5551@s.whatsapp.net", false, false));
        assert!(!stop_offert("s:+15145551234", false, false));
        assert!(!stop_offert("d:9", false, true));
    }

    /// « Tout vider »: only services that can delete.
    #[test]
    fn vider_selon_service() {
        let ids: Vec<String> = ["123", "m:1", "i:2", "w:3", "t:4"].iter().map(|s| s.to_string()).collect();
        let (oui, non) = a_vider(&ids);
        assert_eq!(oui, vec!["123", "m:1", "i:2"]);
        assert_eq!(non, vec!["w:3", "t:4"]);
    }

    #[test]
    fn marque() {
        let s = BTreeMap::from([("m:1".to_string(), 5)]);
        assert!(marquee(&s, "m:1"));
        assert!(!marquee(&s, "m:2"));
    }

    /// The notification filter: spam never notifies, even for a
    /// new message and even without mute; the rest follows the mute.
    #[test]
    fn spam_jamais_notifie() {
        let maint = 1_000_000;
        let spam = BTreeMap::from([("15145550000".to_string(), 10)]);
        let avec_sourdine = BTreeMap::from([("15145550000".to_string(), 0)]);
        let vide = BTreeMap::new();
        assert!(!notification_permise(&spam, &avec_sourdine, "15145550000", maint));
        // Mute lifted elsewhere (or expired): still nothing.
        assert!(!notification_permise(&spam, &vide, "15145550000", maint));
        assert!(!notification_permise(&spam, &vide, "15145550000", i64::MAX));
        // Other conversations notify as before.
        assert!(notification_permise(&spam, &vide, "m:1", maint));
        let sourdine = BTreeMap::from([("m:1".to_string(), maint + 1)]);
        assert!(!notification_permise(&vide, &sourdine, "m:1", maint));
        assert!(notification_permise(&vide, &sourdine, "m:1", maint + 1));
    }
}

/// A row's action, like Android's: its icon, then its text, in its color,
/// without a fill (a light one on hover, or while it waits for a confirmation).
fn bouton_icone(id: SharedString, nom: &str, texte: impl Into<SharedString>, couleur: Hsla, marque: bool) -> gpui::Stateful<Div> {
    div()
        .id(id)
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(6.))
        .px(px(10.))
        .py(px(6.))
        .rounded(rayon(999.))
        .text_size(px(13.))
        .font_weight(FontWeight::SEMIBOLD)
        .cursor_pointer()
        .text_color(couleur)
        .when(marque, |d| d.bg(alpha(couleur, 0.16)))
        .hover(|s| s.bg(alpha(couleur, 0.12)))
        .child(icone(nom, 16., couleur))
        .child(texte.into())
}
