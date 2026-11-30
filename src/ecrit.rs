// « En train d'écrire » (typing): the bridges' `typing` event (serveur/PROTOCOLE.md,
// §5.11). A received bubble with three bouncing dots at the bottom of the thread,
// « écrit… » in the list and in the header. Covered by the setting
// « Afficher qui est en ligne et qui écrit » (`presence_en_ligne` mark).
// Jasette never sends its own typing indicator.
use super::*;
use gpui::{Animation, AnimationExt};

/// With no news for 6 s, the bubble goes away (in case `on:false` never comes).
pub(crate) const ECRIT_DUREE: Duration = Duration::from_secs(6);

/// Someone is typing in a conversation.
#[derive(Clone, Debug)]
pub(crate) struct Ecrit {
    /// The person's name (groups), if known.
    pub nom: String,
    pub depuis: Instant,
}

impl Jasette {
    /// A `typing` line from a bridge (ids already prefixed).
    pub(crate) fn ecrit_recu(&mut self, v: &Value) {
        if !self.reglages.presence_en_ligne {
            return;
        }
        let Some(conv) = v.get("conv").and_then(Value::as_str).filter(|c| !c.is_empty()) else {
            return;
        };
        if v.get("on").and_then(Value::as_bool).unwrap_or(false) {
            let nom = v.get("name").and_then(Value::as_str).unwrap_or_default().to_string();
            let nouveau = !self.ecrits.contains_key(conv);
            self.ecrits.insert(conv.to_string(), Ecrit { nom, depuis: Instant::now() });
            if nouveau && self.choisie.as_deref() == Some(conv) && self.fil_pres_du_bas() {
                // The bubble appears at the bottom of the thread: we show it if we're
                // already there (within 80 px); scrolled up in history, we don't move.
                self.descendre_doux = true;
            }
            if nouveau {
                self.son_ecrit(conv);
            }
        } else {
            self.ecrit_fini(conv);
        }
    }

    /// A message received in this conversation: the bubble goes away.
    pub(crate) fn ecrit_fini(&mut self, conv: &str) {
        if self.ecrits.remove(conv).is_some() {
            self.ecrit_parti(conv);
        }
    }

    /// Bubbles with no news for 6 s go away; true if the screen changes.
    pub(crate) fn ecrits_perimes(&mut self) -> bool {
        let perimes: Vec<String> =
            self.ecrits.iter().filter(|(_, e)| e.depuis.elapsed() >= ECRIT_DUREE).map(|(k, _)| k.clone()).collect();
        for k in &perimes {
            self.ecrit_fini(k);
        }
        !perimes.is_empty()
    }

    /// Is someone typing in this conversation (and does the setting show it)?
    pub(crate) fn ecrit(&self, conv: &str) -> Option<&Ecrit> {
        if !self.reglages.presence_en_ligne {
            return None;
        }
        self.ecrits.get(conv)
    }

    /// The « … » bubble at the bottom of the thread: the received-bubble color (`fond`,
    /// Mood included); in a group, the small avatar of whoever is typing.
    pub(crate) fn bulle_ecrit(&self, conv: &Conv, fond: Hsla) -> Option<Div> {
        let e = self.ecrit(&conv.id)?;
        let carre = th().ega || retro::retro();
        let point = |i: usize| {
            div().size(px(7.)).when(!carre, |d| d.rounded(px(7.))).bg(th().texte_pale).with_animation(
                ("ecrit-point", i),
                Animation::new(Duration::from_millis(1200)).repeat(),
                move |d, t| {
                    // Each dot bounces in turn, then rests.
                    let phase = (t - i as f32 * 0.16).rem_euclid(1.);
                    let saut = if phase < 0.4 { (phase / 0.4 * std::f32::consts::PI).sin() } else { 0. };
                    d.mt(px(-5. * saut)).mb(px(5. * saut)).opacity(0.45 + 0.55 * saut)
                },
            )
        };
        let bulle = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(5.))
            .px(px(14.))
            .pt(px(13.))
            .pb(px(11.))
            .rounded(rayon(if retro::retro() && th().live { 0. } else { 18. }))
            .rounded_bl(rayon(5.))
            .bg(fond)
            .border_1()
            .border_color(th().surface_bord)
            .child(point(0))
            .child(point(1))
            .child(point(2));
        let avatar_qui = (conv.group && !e.nom.is_empty()).then(|| {
            // The member's photo if they're in the group's mosaic, otherwise their initials.
            let membre = self.mosaiques.get(&conv.id).and_then(|l| l.iter().find(|(n, _, _)| *n == e.nom));
            let (couleur, photo) = membre.map(|(_, c, p)| (c.as_str(), p.as_ref())).unwrap_or(("", None));
            avatar(&e.nom, couleur, false, photo, 24.)
        });
        Some(
            div()
                .mt(px(4.))
                .flex()
                .flex_row()
                .items_end()
                .gap(px(6.))
                .children(avatar_qui)
                .child(bulle),
        )
    }
}

/// « écrit… » in the list: in the accent color, with three small animated dots.
pub(crate) fn apercu_ecrit(taille: f32) -> Div {
    let carre = th().ega || retro::retro();
    // The dots on the text baseline, like a « … ».
    let mut points = div().flex().flex_row().items_end().gap(px(2.)).pb(px((taille * 0.3).round()));
    for i in 0..3usize {
        points = points.child(
            div().size(px(3.)).when(!carre, |d| d.rounded(px(3.))).bg(th().accent).with_animation(
                ("ecrit-liste", i),
                Animation::new(Duration::from_millis(1200)).repeat(),
                move |d, t| {
                    let phase = (t - i as f32 * 0.16).rem_euclid(1.);
                    let saut = if phase < 0.4 { (phase / 0.4 * std::f32::consts::PI).sin() } else { 0. };
                    d.opacity(0.35 + 0.65 * saut)
                },
            ),
        );
    }
    div()
        .flex()
        .flex_row()
        .items_end()
        .gap(px(3.))
        .text_size(px(taille))
        .text_color(th().accent)
        .font_weight(FontWeight::SEMIBOLD)
        // Without « … »: the animated dots replace it.
        // Alone in the preview's place: a capital, like a sentence (« Écrit… », « Typing… »).
        .child(t("Écrit"))
        .child(points)
}
