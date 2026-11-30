//! The trash: « Effacer » (the open conversation's « … » menu and the
//! right-click in the list) hides a conversation without deleting anything
//! at the service. Like a spam conversation (src/spam.rs), it leaves the
//! inbox, automatic groups, the Head, favorites, pinned and search, and
//! doesn't notify. Unlike spam, which blocks for good, it only removes the
//! conversation as it is: a message newer than the moment it was put in
//! the trash brings it back (the person writes again: it comes back, and
//! notifies).
//!
//! Kept in the settings (`poubelle`: id → time in ms) and shared by the
//! Jasette server if there is one (mark `poubelle`, serveur/PROTOCOLE.md
//! §5.5). A positive time: in the trash, listed in Réglages > Poubelle,
//! where « Remettre » takes it out. « Vider » turns that time negative (same
//! moment): listed nowhere any more, still hidden on every device until a
//! newer message comes. Hidden or not is decided from the conversation's
//! last message time, the same way on every device.

use super::*;
use std::collections::BTreeMap;

use crate::ouverts::tr;

/// Is conversation `id`, whose last message is from `derniere` (ms; 0:
/// unknown), hidden by the trash (in it, or emptied, and nothing newer since)?
pub(crate) fn cachee(poubelle: &BTreeMap<String, i64>, id: &str, derniere: i64) -> bool {
    poubelle.get(id).is_some_and(|t| derniere <= t.abs())
}

/// The ids still in the trash (not emptied, not come back), most recently put there first.
pub(crate) fn dedans(poubelle: &BTreeMap<String, i64>, derniere: impl Fn(&str) -> i64) -> Vec<String> {
    let mut l: Vec<(&String, i64)> = poubelle.iter().filter(|(k, t)| **t > 0 && cachee(poubelle, k, derniere(k))).map(|(k, t)| (k, *t)).collect();
    l.sort_by(|a, b| b.1.cmp(&a.1).then(a.0.cmp(b.0)));
    l.into_iter().map(|(k, _)| k.clone()).collect()
}

/// « Vider »: what is in the trash is listed nowhere any more (its time
/// turns negative, same moment: still hidden until a newer message); what
/// came back meanwhile leaves the mark. True if anything changed.
pub(crate) fn vider(poubelle: &mut BTreeMap<String, i64>, derniere: impl Fn(&str) -> i64) -> bool {
    let avant = poubelle.clone();
    poubelle.retain(|k, t| *t < 0 || derniere(k) <= *t);
    for t in poubelle.values_mut().filter(|t| **t > 0) {
        *t = -*t;
    }
    *poubelle != avant
}

impl Jasette {
    /// The time of conversation `id`'s last message, as known here (0: unknown).
    fn derniere_de(&self, id: &str) -> i64 {
        self.convs.iter().chain(self.archives.iter()).chain(self.fantomes.iter()).filter(|c| c.id == id).map(|c| c.time).max().unwrap_or(0)
    }

    /// Conversation `id` is hidden by the trash (nothing newer since « Effacer »).
    pub(crate) fn en_poubelle(&self, id: &str) -> bool {
        // Looked up only for a conversation in the mark (few of them).
        self.reglages.poubelle.contains_key(id) && cachee(&self.reglages.poubelle, id, self.derniere_de(id))
    }

    /// The same for an incoming message of `time` (the list may not have it yet).
    pub(crate) fn en_poubelle_a(&self, id: &str, time: i64) -> bool {
        self.reglages.poubelle.contains_key(id) && cachee(&self.reglages.poubelle, id, self.derniere_de(id).max(time))
    }

    /// Out of the inbox and silent: spam or trash.
    pub(crate) fn ecartee(&self, id: &str) -> bool {
        self.en_spam(id) || self.en_poubelle(id)
    }

    /// « Effacer »: into the trash, out of the Head, favorites and pinned.
    pub(crate) fn effacer_conv(&mut self, id: &str) {
        // Never before its last message (a clock behind the service's would
        // let it come right back).
        let quand = maintenant_ms().max(self.derniere_de(id)).max(1);
        let r = &mut self.reglages;
        r.poubelle.insert(id.to_string(), quand);
        r.head.retain(|x| x != id);
        r.etoiles.retain(|x| x != id);
        r.epingles.retain(|x| x != id);
        if self.choisie.as_deref() == Some(id) {
            self.choisie = None;
            self.menu_conv = false;
            self.fil_cherche_ouvert = false;
        }
        self.resultats_msgs.retain(|m| m.conv != id);
        self.marques_changees();
    }

    /// « Remettre »: back where it was.
    pub(crate) fn remettre_conv(&mut self, id: &str) {
        if self.reglages.poubelle.remove(id).is_some() {
            self.marques_changees();
        }
    }

    /// « Vider »: everything in the trash is listed nowhere any more (it comes back if the person writes again).
    pub(crate) fn vider_poubelle(&mut self) {
        let dernieres: HashMap<String, i64> = self.reglages.poubelle.keys().map(|k| (k.clone(), self.derniere_de(k))).collect();
        if vider(&mut self.reglages.poubelle, |k| dernieres.get(k).copied().unwrap_or(0)) {
            self.marques_changees();
        }
    }

    /// Réglages > Poubelle.
    pub(crate) fn reglages_poubelle(&self, cx: &mut Context<Self>) -> AnyElement {
        let ids = dedans(&self.reglages.poubelle, |k| self.derniere_de(k));
        let caches = self.reglages.poubelle.iter().filter(|(k, t)| **t < 0 && cachee(&self.reglages.poubelle, k, self.derniere_de(k))).count();
        let mut carte = carte_section("Poubelle");
        let note_caches = (caches > 0).then(|| {
            div().pt(px(10.)).text_size(px(12.)).text_color(th().texte_pale).child(if anglais() {
                format!("{caches} conversation(s) already emptied: hidden on every device, until the person writes again.")
            } else {
                format!("{caches} conversation(s) déjà vidée(s) : cachées sur tous les appareils, jusqu'à ce que la personne réécrive.")
            })
        });
        if ids.is_empty() {
            return carte
                .child(groupe().child(div().px(px(16.)).py(px(16.)).text_color(th().texte_pale).child(tr(
                    "La poubelle est vide. « Effacer » est dans le menu d'une conversation.",
                    "The trash is empty. « Delete » is in a conversation's menu.",
                ))))
                .children(note_caches)
                .into_any_element();
        }
        // « Vider »: two clicks, with the count.
        let texte_vider = if self.poubelle_vider {
            if anglais() { format!("Empty {} conversation(s)?", ids.len()) } else { format!("Vider {} conversation(s) ?", ids.len()) }
        } else {
            tr("Vider", "Empty").to_string()
        };
        let mut haut = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(8.))
            .pb(px(10.))
            .child(div().flex_1().text_size(px(12.5)).text_color(th().texte_pale).child(tr(
                "Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam).",
                "Nothing is deleted at the service. A conversation comes back if the person writes again (to block for good: Spam).",
            )))
            .child(
                div()
                    .id("poubelle-vider")
                    .px(px(14.))
                    .py(px(6.))
                    .rounded(rayon(999.))
                    .text_size(px(13.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .cursor_pointer()
                    .bg(alpha(th().danger, if self.poubelle_vider { 0.18 } else { 0.1 }))
                    .text_color(th().danger)
                    .hover(|s| s.bg(alpha(th().danger, 0.22)))
                    .child(texte_vider)
                    .on_click(cx.listener(|this, _, _, cx| {
                        if this.poubelle_vider {
                            this.poubelle_vider = false;
                            this.vider_poubelle();
                        } else {
                            this.poubelle_vider = true;
                        }
                        cx.notify();
                    })),
            );
        if self.poubelle_vider {
            haut = haut.child(bouton_texte("poubelle-vider-annuler", t("Annuler"), 0x64748b).on_click(cx.listener(|this, _, _, cx| {
                this.poubelle_vider = false;
                cx.notify();
            })));
        }
        carte = carte.child(haut);
        let mut g = groupe();
        let n = ids.len();
        for (i, id) in ids.into_iter().enumerate() {
            // Known here (loaded, archived or cached), or only by its id.
            let conv = self.convs.iter().chain(self.archives.iter()).chain(self.fantomes.iter()).find(|c| c.id == id);
            let nom = conv.map(|c| self.nom_affiche(c)).unwrap_or_else(|| id.clone());
            let quand = self.reglages.poubelle.get(&id).copied().unwrap_or(0);
            let le = if anglais() { format!("Deleted {}", heure(quand, true)) } else { format!("Effacée {}", heure(quand, true)) };
            let detail = match conv.map(|c| c.preview.as_str()).filter(|p| !p.is_empty()) {
                Some(p) => format!("{le} · {p}"),
                None => le,
            };
            let id_r = id.clone();
            let rang = div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(14.))
                .py(px(10.))
                .children(conv.map(|c| self.avatar_conv(c, &nom, 36.)))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .child(div().text_color(th().texte_fort).truncate().child(nom.clone()))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).truncate().child(detail)),
                )
                .child(bouton_texte(SharedString::from(format!("poubelle-remettre-{id}")), tr("Remettre", "Put back"), ACCENT).on_click(cx.listener(
                    move |this, _, _, cx| {
                        this.remettre_conv(&id_r);
                        cx.notify();
                    },
                )));
            g = g.child(rang);
            if i + 1 < n {
                g = g.child(separateur());
            }
        }
        carte.child(g).children(note_caches).into_any_element()
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn poubelle_et_vidage() {
        let mut p = BTreeMap::from([("a".to_string(), 10), ("b".to_string(), 30), ("c".to_string(), -5)]);
        let vieux = |_: &str| 1;
        // In it or emptied, nothing newer: hidden; only those in it are listed, newest first.
        assert!(cachee(&p, "a", 1) && cachee(&p, "c", 5) && !cachee(&p, "z", 0));
        assert_eq!(dedans(&p, vieux), ["b", "a"]);
        // « Vider »: listed nowhere, still hidden, same moment kept.
        assert!(vider(&mut p, vieux));
        assert_eq!(p, BTreeMap::from([("a".to_string(), -10), ("b".to_string(), -30), ("c".to_string(), -5)]));
        assert!(dedans(&p, vieux).is_empty());
        assert!(cachee(&p, "a", 10));
        assert!(!vider(&mut p, vieux));
    }

    #[test]
    fn la_personne_reecrit() {
        // Unlike spam: a newer message brings it back, in the trash or emptied.
        let mut p = BTreeMap::from([("a".to_string(), 10), ("b".to_string(), -30)]);
        assert!(!cachee(&p, "a", 11) && !cachee(&p, "b", 31));
        assert!(cachee(&p, "b", 30));
        // Come back: not listed, and « Vider » drops it from the mark.
        let derniere = |k: &str| if k == "a" { 11 } else { 1 };
        assert!(dedans(&p, derniere).is_empty());
        assert!(vider(&mut p, derniere));
        assert_eq!(p, BTreeMap::from([("b".to_string(), -30)]));
    }
}
