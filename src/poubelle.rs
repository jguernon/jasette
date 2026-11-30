//! The trash: « Effacer » (the open conversation's « … » menu and the
//! right-click in the list) hides a conversation without deleting anything
//! at the service. Like a spam conversation (src/spam.rs), it leaves the
//! inbox, automatic groups, the Head, favorites, pinned and search; its
//! new messages don't bring it back, never notify and don't count toward
//! unread.
//!
//! Kept in the settings (`poubelle`: id → time in ms) and shared by the
//! Jasette server if there is one (mark `poubelle`, serveur/PROTOCOLE.md
//! §5.5). A positive time: in the trash, listed in Réglages > Poubelle,
//! where « Remettre » takes it out. « Vider » turns those times negative:
//! hidden for good on every device, listed nowhere; the server keeps the
//! entries so that the conversations never come back.

use super::*;
use std::collections::BTreeMap;

use crate::ouverts::tr;

/// Is conversation `id` hidden by the trash (in it, or emptied)?
pub(crate) fn cachee(poubelle: &BTreeMap<String, i64>, id: &str) -> bool {
    poubelle.contains_key(id)
}

/// The ids still in the trash (not emptied), most recently put there first.
pub(crate) fn dedans(poubelle: &BTreeMap<String, i64>) -> Vec<String> {
    let mut l: Vec<(&String, i64)> = poubelle.iter().filter(|(_, t)| **t > 0).map(|(k, t)| (k, *t)).collect();
    l.sort_by(|a, b| b.1.cmp(&a.1).then(a.0.cmp(b.0)));
    l.into_iter().map(|(k, _)| k.clone()).collect()
}

/// « Vider »: what was in the trash becomes hidden for good (the opposite of
/// `maintenant`); what was already emptied does not move. True if anything changed.
pub(crate) fn vider(poubelle: &mut BTreeMap<String, i64>, maintenant: i64) -> bool {
    let mut change = false;
    for t in poubelle.values_mut().filter(|t| **t > 0) {
        *t = -maintenant.max(1);
        change = true;
    }
    change
}

impl Jasette {
    /// Conversation `id` is hidden by the trash.
    pub(crate) fn en_poubelle(&self, id: &str) -> bool {
        cachee(&self.reglages.poubelle, id)
    }

    /// Out of the inbox and silent: spam or trash.
    pub(crate) fn ecartee(&self, id: &str) -> bool {
        self.en_spam(id) || self.en_poubelle(id)
    }

    /// « Effacer »: into the trash, out of the Head, favorites and pinned.
    pub(crate) fn effacer_conv(&mut self, id: &str) {
        let r = &mut self.reglages;
        r.poubelle.insert(id.to_string(), maintenant_ms().max(1));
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

    /// « Vider »: everything in the trash is hidden for good.
    pub(crate) fn vider_poubelle(&mut self) {
        if vider(&mut self.reglages.poubelle, maintenant_ms()) {
            self.marques_changees();
        }
    }

    /// Réglages > Poubelle.
    pub(crate) fn reglages_poubelle(&self, cx: &mut Context<Self>) -> AnyElement {
        let ids = dedans(&self.reglages.poubelle);
        let caches = self.reglages.poubelle.len() - ids.len();
        let mut carte = carte_section("Poubelle");
        let note_caches = (caches > 0).then(|| {
            div().pt(px(10.)).text_size(px(12.)).text_color(th().texte_pale).child(if anglais() {
                format!("{caches} conversation(s) already emptied: hidden for good, on every device.")
            } else {
                format!("{caches} conversation(s) déjà vidée(s) : cachées pour de bon, sur tous les appareils.")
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
            if anglais() { format!("Hide {} conversation(s) for good?", ids.len()) } else { format!("Cacher {} conversation(s) pour de bon ?", ids.len()) }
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
                "Rien n'est supprimé chez le service : « Vider » cache ces conversations pour de bon.",
                "Nothing is deleted at the service: « Empty » hides these conversations for good.",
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
        // In it or emptied: hidden either way; only those in it are listed, newest first.
        assert!(cachee(&p, "a") && cachee(&p, "c") && !cachee(&p, "z"));
        assert_eq!(dedans(&p), ["b", "a"]);
        // « Vider »: hidden for good, still kept; what was already emptied does not move.
        assert!(vider(&mut p, 100));
        assert_eq!(p, BTreeMap::from([("a".to_string(), -100), ("b".to_string(), -100), ("c".to_string(), -5)]));
        assert!(dedans(&p).is_empty());
        assert!(cachee(&p, "a"));
        assert!(!vider(&mut p, 200));
    }
}
