// A conversation's « Mood » (desktop): the color of my bubbles, a
// light tint on received bubbles and the thread background, a soft gradient with three
// blurred blobs, in a dark (deep) or glass (pastel) variant.
//
// - Picked from the thread's ⋮ menu (« Mood » item), in a sheet with a
//   live preview and a grid of cards; « Par défaut » removes it.
// - Kept in reglages.json (`moods`, id → name), and shared by the Jasette
//   server if there is one (`moods` mark, PROTOCOLE.md §5.5). Android has the
//   same table (ui/Mood.kt): same names, same colors.
// - EGA has none: neither the item nor the colors (a set mood is ignored).
// - The same sheet picks the conversation's « emoji rapide » (quick emoji, none by
//   default): a round button right of the input, in place of send
//   when the field is empty, which sends it in one click. It also exists in EGA:
//   the ⋮ menu has the « Emoji rapide » item there, and the sheet has only that row.
//   `emojis` mark (id → emoji, 32 bytes at most), like `moods`.
use super::*;
mod custom;
pub(crate) use custom::WallpaperCache;
use custom::{Custom,Editor};

/// A separate, reserved key in the existing synced emoji map.
pub(crate) fn cle_reaction(id: &str) -> String {
    format!("@double:{id}")
}

#[derive(Clone, Copy, PartialEq, Eq)]
pub(crate) enum UsageEmoji {
    Envoi,
    Reaction,
}

/// The open sheet's state: the conversation, the mood being tried, the quick
/// emoji being tried (None: none) and whether the « Autre… » picker is expanded.
#[derive(Clone)]
pub(crate) struct FeuilleMood {
    pub id: String,
    pub essai: Option<&'static str>,
    pub emoji: Option<String>,
    pub reaction: Option<String>,
    pub autre: Option<UsageEmoji>,
    editor: Editor,
    session: String,
}

impl FeuilleMood {
    pub(crate) fn choisir_emoji(&mut self, usage: UsageEmoji, emoji: Option<String>) {
        match usage {
            UsageEmoji::Envoi => self.emoji = emoji,
            UsageEmoji::Reaction => self.reaction = emoji,
        }
        self.autre = None;
    }

    /// Keep an untouched preview in sync without replacing a local edit or pending upload.
    pub(crate) fn suivre_marques(&mut self, before: &pont::Marques, after: &pont::Marques) {
        let old = before.moods.get(&self.id);
        let new = after.moods.get(&self.id);
        let original = old.and_then(|s| Custom::parse(s)).unwrap_or_default();
        if old != new && !self.editor.busy && self.editor.path.is_none()
            && self.essai == old.and_then(|s| mood(s)).map(|m| m.id)
            && self.editor.value == original
        {
            self.essai = new.and_then(|s| mood(s)).map(|m| m.id);
            self.editor.value = new.and_then(|s| Custom::parse(s)).unwrap_or_default();
            self.editor.error = None;
        }
        let key = cle_reaction(&self.id);
        if self.reaction.as_ref() == before.emojis.get(&key) {
            self.reaction = after.emojis.get(&key).cloned();
        }
        if self.emoji.as_ref() == before.emojis.get(&self.id) {
            self.emoji = after.emojis.get(&self.id).cloned();
        }
    }
}

/// The offered quick emojis (« Aucun » comes before, « Autre… » after).
pub(crate) const EMOJIS_RAPIDES: [&str; 16] =
    ["👍", "❤️", "😂", "😍", "🥰", "🔥", "🎉", "😘", "🤗", "👋", "🌹", "✨", "🙏", "😎", "💯", "😊"];

/// A mood: my bubbles (start → end gradient, and their text), then three
/// color blobs, from which the thread background and received bubble come.
#[derive(Clone, Copy)]
pub(crate) struct Mood {
    pub id: &'static str,
    fr: &'static str,
    en: &'static str,
    envoye: (u32, u32),
    texte: u32,
    taches: [u32; 3],
}

/// The moods, in grid order (« Par défaut » comes before).
/// Text contrast on my bubbles: at least 4.5 at both ends of the gradient.
pub(crate) const MOODS: [Mood; 12] = [
    Mood { id: "rose_bebe", fr: "Rose bébé", en: "Baby pink", envoye: (0xffb8d2, 0xf7a1c6), texte: 0x4a1130, taches: [0xff9ec4, 0xffc4dc, 0xe9a8ff] },
    Mood { id: "amour", fr: "Amour", en: "Love", envoye: (0xe11d48, 0xbe123c), texte: 0xffffff, taches: [0xff3b5c, 0xff7a8a, 0xb0174f] },
    Mood { id: "bleu_bebe", fr: "Bleu bébé", en: "Baby blue", envoye: (0xaedcff, 0x8ec5ff), texte: 0x0d2a4a, taches: [0x8ecbff, 0xbde3ff, 0xa9b6ff] },
    Mood { id: "vert_pomme", fr: "Vert pomme", en: "Apple green", envoye: (0x9be15d, 0x6fd14a), texte: 0x123508, taches: [0x9be15d, 0xc6f27a, 0x4fd18b] },
    Mood { id: "lavande", fr: "Lavande", en: "Lavender", envoye: (0x7c5cf0, 0x6544dc), texte: 0xffffff, taches: [0xb69cff, 0xd4c2ff, 0x8fa8ff] },
    Mood { id: "peche", fr: "Pêche", en: "Peach", envoye: (0xffbf98, 0xffa07e), texte: 0x4a1d08, taches: [0xffb38a, 0xffd3b0, 0xff9aa2] },
    Mood { id: "menthe", fr: "Menthe", en: "Mint", envoye: (0x0c8470, 0x0b7a76), texte: 0xffffff, taches: [0x6ee7c5, 0xa7f3d0, 0x5ccfe6] },
    Mood { id: "soleil", fr: "Soleil", en: "Sunshine", envoye: (0xffd84a, 0xffb92e), texte: 0x3d2a00, taches: [0xffd93d, 0xffe98a, 0xffa94d] },
    Mood { id: "ocean", fr: "Océan", en: "Ocean", envoye: (0x0a78b8, 0x0b5aa0), texte: 0xffffff, taches: [0x1fb6ff, 0x3ad1c6, 0x2a5bd7] },
    Mood { id: "aurore", fr: "Aurore", en: "Aurora", envoye: (0x7c3aed, 0xc0267a), texte: 0xffffff, taches: [0xa78bfa, 0xf472b6, 0x60a5fa] },
    Mood { id: "nuit", fr: "Nuit étoilée", en: "Starry night", envoye: (0x3346c8, 0x5233b8), texte: 0xffffff, taches: [0x3949ab, 0x5e35b1, 0x1e88e5] },
    Mood { id: "coucher", fr: "Coucher de soleil", en: "Sunset", envoye: (0xcc3f0c, 0xbe2a5a), texte: 0xffffff, taches: [0xff8a3d, 0xff5e7e, 0x8b5cf6] },
];

/// The blobs: (x, y) as a fraction of the frame, and opacity in dark and in glass.
const PLACES: [(f32, f32, f32, f32); 3] = [(0.15, 0.20, 0.55, 0.62), (0.85, 0.55, 0.45, 0.55), (0.35, 0.92, 0.42, 0.50)];

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// The mood with this name; never in EGA.
pub(crate) fn mood(nom: &str) -> Option<Mood> {
    if th().ega {
        return None;
    }
    MOODS.iter().find(|m| m.id == nom).copied().or_else(|| Custom::parse(nom).map(Custom::mood))
}

/// a → b, channel by channel (t = 0: a; t = 1: b).
fn mix(a: u32, b: u32, t: f32) -> u32 {
    let canal = |s: u32| {
        let (x, y) = (((a >> s) & 0xff) as f32, ((b >> s) & 0xff) as f32);
        ((x + (y - x) * t).round() as u32).min(255) << s
    };
    canal(16) | canal(8) | canal(0)
}

impl Mood {
    pub(crate) fn nom(&self) -> &'static str {
        if anglais() { self.en } else { self.fr }
    }

    /// The top and bottom of the background gradient (dark: deep; glass: pastel).
    pub(crate) fn haut(&self) -> Hsla {
        if self.id=="custom" {return c(self.taches[1])}
        c(if th().sombre { mix(self.taches[0], 0, 0.84) } else { mix(self.taches[0], 0xffffff, 0.80) })
    }
    pub(crate) fn bas(&self) -> Hsla {
        if self.id=="custom" {return c(self.taches[1])}
        c(if th().sombre { mix(self.taches[1], 0, 0.88) } else { mix(self.taches[1], 0xffffff, 0.84) })
    }

    pub(crate) fn fond(&self) -> gpui::Background {
        linear_gradient(180., linear_color_stop(self.haut(), 0.), linear_color_stop(self.bas(), 1.))
    }

    /// My bubbles: the diagonal gradient, and their text color.
    pub(crate) fn envoye(&self) -> gpui::Background {
        linear_gradient(135., linear_color_stop(c(self.envoye.0), 0.), linear_color_stop(c(self.envoye.1), 1.))
    }
    pub(crate) fn texte_envoye(&self) -> Hsla {
        c(self.texte)
    }
    /// My bubbles' blurred blob under the header.
    pub(crate) fn tache_envoyee(&self) -> Hsla {
        ca(mix(self.envoye.0, self.envoye.1, 0.5), 0.6)
    }

    /// Received bubbles: a light tint of the first blob.
    pub(crate) fn texte_recu(&self) -> Hsla {
        if self.id=="custom" { c(custom::ink(self.taches[0])) } else { th().texte_fort }
    }
    pub(crate) fn recue(&self) -> Hsla {
        if self.id=="custom" {return c(self.taches[0])}
        if th().sombre { c(mix(self.taches[0], 0x1c1c1e, 0.80)) } else { ca(mix(self.taches[0], 0xffffff, 0.86), 0.85) }
    }

    /// The background's blurred blobs, over the whole parent box; `l`: the size
    /// of a blob (px). No fill: only the very blurred shadow draws.
    pub(crate) fn taches(&self, l: f32) -> Div {
        let mut d = div().absolute().top_0().left_0().right_0().bottom_0().overflow_hidden();
        if self.id=="custom" {return d}
        for (i, (x, y, a_sombre, a_verre)) in PLACES.into_iter().enumerate() {
            let a = if th().sombre { a_sombre } else { a_verre };
            d = d.child(
                div().absolute().left(gpui::relative(x)).top(gpui::relative(y)).size(px(0.)).child(
                    div()
                        .absolute()
                        .left(px(-l / 2.))
                        .top(px(-l / 2.))
                        .size(px(l))
                        .rounded(coin(l))
                        .shadow(vec![BoxShadow {
                            color: ca(self.taches[i], a),
                            offset: point(px(0.), px(0.)),
                            blur_radius: px(l * 0.5),
                            spread_radius: px(0.),
                            inset: false,
                        }]),
                ),
            );
        }
        d
    }
}

/// An emoji well centered in a circle: a square box at its size, with a
/// line height equal to the size (the default line height, taller,
/// and the emoji font's metrics pushed it down).
pub(crate) fn emoji_centre(e: &str, taille: f32) -> Div {
    div()
        .size(px(taille * 1.25))
        .flex()
        .items_center()
        .justify_center()
        .font_family(POLICE_EMOJI)
        .text_size(px(taille))
        .line_height(px(taille * 1.25))
        .child(e.to_string())
}

impl Jasette {
    /// The open conversation's mood (none in EGA).
    pub(crate) fn mood_fil(&self) -> Option<Mood> {
        let id = self.choisie.as_deref()?;
        mood(self.reglages.moods.get(id)?)
    }

    /// The open conversation's quick emoji (none by default).
    pub(crate) fn emoji_rapide_fil(&self) -> Option<&str> {
        let id = self.choisie.as_deref()?;
        self.reglages.emojis.get(id).map(String::as_str).filter(|e| !e.is_empty())
    }

    /// The quick emoji's round button, right of the input: a click
    /// sends it alone, like a text message.
    pub(crate) fn bouton_emoji_rapide(&self, e: &str, cx: &mut Context<Self>) -> AnyElement {
        div()
            .id("emoji-rapide")
            .size(px(42.))
            .flex_none()
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .bg(th().surface)
            .border_1()
            .border_color(th().surface_bord)
            .shadow(ombre_flottante())
            .hover(|s| s.bg(th().survol))
            // Press feedback: the button fades under the click.
            .active(|s| s.opacity(0.6))
            .on_click(cx.listener(|this, _, _, cx| this.envoyer_emoji_rapide(cx)))
            .child(emoji_centre(e, 22.))
            .into_any_element()
    }

    /// Sends the open conversation's quick emoji, through the same path
    /// as a text message (pending message, tmp_id, check marks).
    pub(crate) fn envoyer_emoji_rapide(&mut self, cx: &mut Context<Self>) {
        let Some(e) = self.emoji_rapide_fil().map(str::to_string) else { return };
        let Some(conv) = self.choisie.clone() else { return };
        if self.etat_de(service_de(&conv)) != Etat::Pret {
            return;
        }
        let tmp = self.en_attente(&conv, e.clone(), String::new(), Vec::new());
        self.commande(json!({"cmd": "send", "conv": conv, "text": e, "tmp_id": tmp}));
        // Its own sound, in place of the send one (src/sons.rs).
        self.son_envoi(&conv, true);
        self.emojis_ouverts = false;
        cx.notify();
    }

    /// Sets (or removes, with None) a conversation's quick emoji.
    pub(crate) fn poser_emoji_rapide(&mut self, id: &str, e: Option<String>) {
        let e = e.filter(|e| !e.is_empty() && e.len() <= pont::distant::EMOJI_RAPIDE_MAX);
        if self.reglages.emojis.get(id) == e.as_ref() {
            return;
        }
        match e {
            Some(e) => {
                self.reglages.emojis.insert(id.to_string(), e);
            }
            None => {
                self.reglages.emojis.remove(id);
            }
        }
        self.marques_changees();
    }

    /// Opens the sheet for a conversation, with its current choices.
    pub(crate) fn ouvrir_feuille_mood(&mut self, id: &str) {
        self.menu_conv = false;
        self.emojis_ouverts = false;
        self.reaction_cible = None;
        let essai = self.reglages.moods.get(id).and_then(|n| mood(n)).map(|m| m.id);
        let emoji = self.reglages.emojis.get(id).cloned();
        let value = self.reglages.moods.get(id).and_then(|s|Custom::parse(s)).unwrap_or_default();
        let reaction = self.reglages.emojis.get(&cle_reaction(id)).cloned();
        self.mood_feuille = Some(FeuilleMood { id: id.to_string(), essai, emoji, reaction, autre: None, editor:Editor {value,..Default::default()},session:personne::nouvel_id() });
    }

    /// Applies what the sheet has tried, and closes it.
    fn appliquer_feuille_mood(&mut self, cx:&mut Context<Self>) {
        if let Some(f)=self.mood_feuille.as_ref() {
            if f.editor.busy{return}
            if !th().ega && f.essai==Some("custom"){self.save_custom(f.clone(),cx);return}
        }
        if let Some(f) = self.mood_feuille.take() {
            if !th().ega {
                self.poser_mood(&f.id, f.essai);
            }
            self.poser_emoji_rapide(&f.id, f.emoji);
            self.poser_emoji_rapide(&cle_reaction(&f.id), f.reaction);
        }
    }

    /// The ⋮ menu's « Mood » item; in EGA, « Emoji rapide » (no mood).
    pub(crate) fn item_menu_mood(&self, id: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        let emoji = self.reglages.emojis.get(id).cloned();
        if th().ega {
            let id = id.to_string();
            return Some(
                div()
                    .id("menu-emoji-rapide")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .px(px(12.))
                    .py(px(9.))
                    .rounded(rayon(10.))
                    .text_size(px(14.))
                    .text_color(th().texte_fort)
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(icone("face-slightly-smiling", 16., th().texte_fort))
                    .child(div().flex_1().child(tr("Emoji rapide", "Quick emoji")))
                    .when_some(emoji, |d, e| d.child(div().font_family(POLICE_EMOJI).child(e)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouvrir_feuille_mood(&id);
                        cx.notify();
                    }))
                    .into_any_element(),
            );
        }
        let id = id.to_string();
        let actuel = self.reglages.moods.get(&id).and_then(|n| mood(n));
        Some(
            div()
                .id("menu-mood")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(12.))
                .py(px(9.))
                .rounded(rayon(10.))
                .text_size(px(14.))
                .text_color(th().texte_fort)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(icone("palette", 16., th().texte_fort))
                .child(div().flex_1().child(t("Ambiance")))
                .when_some(emoji, |d, e| d.child(div().font_family(POLICE_EMOJI).text_size(px(13.)).child(e)))
                .when_some(actuel, |d, m| {
                    d.child(div().size(px(14.)).rounded(coin(999.)).bg(m.envoye()).border_1().border_color(blanc(0.6)))
                })
                .on_click(cx.listener(move |this, _, _, cx| {
                    this.ouvrir_feuille_mood(&id);
                    cx.notify();
                }))
                .into_any_element(),
        )
    }

    /// Sets (or removes, with None) a conversation's mood: saved, then
    /// sent to the server with the other marks.
    pub(crate) fn poser_mood(&mut self, id: &str, nom: Option<&str>) {
        let avant = self.reglages.moods.get(id).cloned();
        if avant.as_deref() == nom {
            return;
        }
        if let Some(k)=avant.as_deref().and_then(Custom::parse).and_then(Custom::key)
            && nom.and_then(Custom::parse).and_then(Custom::key).as_ref()!=Some(&k) {
            self.reglages.contacts_perso.remove(&k);
        }
        match nom {
            Some(n) => {
                self.reglages.moods.insert(id.to_string(), n.to_string());
            }
            None => {
                self.reglages.moods.remove(id);
            }
        }
        self.marques_changees();
    }

    /// Sample bubbles on a mood's background (or the theme's, without a mood).
    fn exemple_bulle(m: Option<&Mood>, texte: &'static str, moi: bool, taille: f32, dernier: bool) -> Div {
        // Live and Sirène: no bubbles, the header then indented text (like their thread).
        if retro::retro() {
            let quand = if moi { "19:25" } else { "19:24" };
            let entete = if th().live {
                let qui = if moi { tr("Moi", "Me") } else { "Camille" };
                div().text_size(px(taille * 0.85)).text_color(c(0x5d7088)).child(if anglais() {
                    format!("{qui} says ({quand}):")
                } else {
                    format!("{qui} dit ({quand}) :")
                })
            } else {
                div()
                    .flex()
                    .flex_row()
                    .gap(px(5.))
                    .text_size(px(taille * 0.9))
                    .child(
                        div()
                            .font_weight(FontWeight::BOLD)
                            .text_color(if moi { c(0x1838c0) } else { c(0xc01818) })
                            .child(if moi { tr("Moi", "Me") } else { "Camille Tremblay" }),
                    )
                    .child(div().text_color(c(0x6a6a6a)).child(format!("({quand})")))
            };
            return div()
                .flex()
                .flex_col()
                .gap(px(1.))
                .child(entete)
                .child(div().pl(px(12.)).text_size(px(taille)).text_color(retro::texte_ligne(moi)).child(texte))
                .when(!dernier, |d| d.mb(px(-2.)));
        }
        let d = div()
            .max_w(px(300.))
            .px(px(taille * 0.9))
            .py(px(taille * 0.5))
            .rounded(rayon(taille * 1.3))
            .when(dernier && moi, |d| d.rounded_br(rayon(5.)))
            .when(dernier && !moi, |d| d.rounded_bl(rayon(5.)))
            .text_size(px(taille))
            .child(texte);
        match (m, moi) {
            (Some(m), true) => d.bg(m.envoye()).text_color(m.texte_envoye()).shadow(ombre_flottante()),
            (Some(m), false) => d.bg(m.recue()).border_1().border_color(th().surface_bord).text_color(m.texte_recu()),
            (None, true) => d.bg(degrade_accent()).text_color(blanc(1.)).shadow(ombre_flottante()),
            (None, false) => d.bg(th().surface).border_1().border_color(th().surface_bord).text_color(th().texte_fort),
        }
    }

    /// A preview's background: the mood's (gradient and blobs), or the thread's.
    /// `r`: its corner radius. GPUI only clips to rectangles: a frame
    /// in the sheet's color, rounded on the inside, covers what
    /// the blobs spill into the corners (needs 8 px ≥ 0.42 r).
    fn fond_apercu(m: Option<&Mood>, d: Div, l: f32, r: f32) -> Div {
        let d = d.rounded(coin(r)).overflow_hidden();
        match m {
            // Live and Sirène: the background only tinted, no blobs.
            Some(m) if retro::retro() => d.bg(m.fond()),
            Some(m) => d.bg(m.fond()).child(m.taches(l)).child(
                div()
                    .absolute()
                    .top(px(-8.))
                    .left(px(-8.))
                    .right(px(-8.))
                    .bottom(px(-8.))
                    .rounded(coin(r + 8.))
                    .border_8()
                    .border_color(Self::fond_feuille()),
            ),
            None => d.bg(if th().sombre { c(0x000000) } else if retro::retro() { th().fil } else { blanc(0.55) }),
        }
    }

    /// The color of the « Mood » sheet.
    fn fond_feuille() -> Hsla {
        if th().sombre || retro::retro() { th().menu } else { blanc(0.97) }
    }

    /// A grid card: the mood in miniature (background, one received bubble,
    /// one sent), its name below.
    fn carte_mood(&self, m: Option<&Mood>, choisi: bool, cx: &mut Context<Self>) -> AnyElement {
        let nom = m.map(|m| m.nom()).unwrap_or_else(|| tr("Par défaut", "Default"));
        let nouveau = m.map(|m| m.id);
        let cle = nouveau.unwrap_or("defaut");
        let pastille = |moi: bool, w: f32| {
            if retro::retro() {
                // In miniature: a line for the header (red or blue in Sirène), one for the text.
                let nom = if th().live { c(0x8a9bb0) } else if moi { c(0x1838c0) } else { c(0xc01818) };
                return div()
                    .flex()
                    .flex_col()
                    .gap(px(3.))
                    .child(div().h(px(3.)).w(px(w * 0.5)).bg(nom))
                    .child(div().ml(px(5.)).h(px(4.)).w(px(w * 0.85)).bg(alpha(retro::texte_ligne(moi), 0.7)));
            }
            let d = div().h(px(9.)).w(px(w)).rounded(coin(999.));
            match (m, moi) {
                (Some(m), true) => d.bg(m.envoye()),
                (Some(m), false) => d.bg(m.recue()),
                (None, true) => d.bg(degrade_accent()),
                (None, false) => d.bg(th().surface),
            }
        };
        let mini = Self::fond_apercu(
            m,
            div()
                .relative()
                .w_full()
                .h(px(64.))
                .border_1()
                .border_color(if th().sombre { blanc(0.08) } else { hsla(0., 0., 0., 0.07) }),
            46.,
            14.,
        )
        .child(
            div()
                .absolute()
                .top_0()
                .left_0()
                .right_0()
                .bottom_0()
                .flex()
                .flex_col()
                .justify_center()
                .gap(px(6.))
                .px(px(10.))
                .child(div().flex().flex_row().child(pastille(false, 38.)))
                .child(div().flex().flex_row().when(!retro::retro(), |d| d.justify_end()).child(pastille(true, 30.))),
        )
        .when(cle == "custom", |d| {
            d.child(div().absolute().inset_0().flex().items_center().justify_center().child(
                div().size(px(36.)).rounded(px(18.)).border_2().border_color(th().menu)
                    .bg(degrade_accent()).flex().items_center().justify_center()
                    .child(icone("pencil", 19., blanc(1.))),
            ))
        })
        .when(m.is_none(), |d| {
            d.child(
                div()
                    .absolute()
                    .top(px(5.))
                    .right(px(6.))
                    .child(icone("x", 12., th().texte_pale)),
            )
        });
        let anneau = if choisi { th().accent } else { hsla(0., 0., 0., 0.) };
        div()
            .id(SharedString::from(format!("mood-{cle}")))
            .w(px(94.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(6.))
            .cursor_pointer()
            .child(
                div()
                    .relative()
                    .w_full()
                    .p(px(3.))
                    .rounded(coin(18.))
                    .border_2()
                    .border_color(anneau)
                    .hover(|s| s.bg(th().survol))
                    .child(mini)
                    .when(choisi, |d| {
                        d.child(
                            div()
                                .absolute()
                                .bottom(px(-6.))
                                .right(px(-6.))
                                .size(px(22.))
                                .rounded(coin(999.))
                                .bg(th().accent)
                                .border_2()
                                .border_color(th().menu)
                                .flex()
                                .items_center()
                                .justify_center()
                                .child(icone("check", 12., blanc(1.))),
                        )
                    }),
            )
            .child(
                div()
                    .text_size(px(12.))
                    .line_height(px(15.))
                    .text_center()
                    .text_color(if choisi { th().texte_fort } else { th().texte })
                    .when(choisi, |d| d.font_weight(FontWeight::SEMIBOLD))
                    .max_w_full()
                    .child(nom),
            )
            .on_click(cx.listener(move |this, ev: &gpui::ClickEvent, _, cx| {
                if let Some(f) = this.mood_feuille.as_mut() {
                    // A double click (or a click on the already chosen card) applies.
                    let appliquer = ev.click_count() >= 2 || f.essai == nouveau;
                    f.essai = nouveau;
                    if appliquer {
                        this.appliquer_feuille_mood(cx);
                    }
                }
                cx.notify();
            }))
            .into_any_element()
    }

    fn rangee_emoji(&self, f: &FeuilleMood, usage: UsageEmoji, cx: &mut Context<Self>) -> AnyElement {
        let reaction = usage == UsageEmoji::Reaction;
        let emoji = if reaction { &f.reaction } else { &f.emoji };
        let prefixe = if reaction { "reaction-double" } else { "emoji-rapide" };
        let limites = if reaction { service_de(&f.id).reactions_permises() } else { None };
        let pastille = |cle: SharedString, choisi: bool| {
            div()
                .id(cle)
                .h(px(40.))
                .min_w(px(40.))
                .px(px(6.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .border_2()
                .border_color(if choisi { th().accent } else { hsla(0., 0., 0., 0.) })
                .when(choisi, |d| d.bg(th().menu_champ))
                .hover(|s| s.bg(th().survol))
        };
        let choisir = |e: Option<String>| {
            cx.listener(move |this: &mut Self, _: &gpui::ClickEvent, _: &mut Window, cx: &mut Context<Self>| {
                if let Some(f) = this.mood_feuille.as_mut() {
                    f.choisir_emoji(usage, e.clone());
                }
                cx.notify();
            })
        };
        let mut rangee = div().flex().flex_row().flex_wrap().items_center().gap(px(4.));
        rangee = rangee.child(
            pastille(format!("{prefixe}-aucun").into(), emoji.is_none())
                .px(px(12.))
                .text_size(px(13.))
                .text_color(th().texte_fort)
                .on_click(choisir(None))
                .child(tr("Aucun", "None")),
        );
        let mut liste: Vec<String> = limites.unwrap_or(&EMOJIS_RAPIDES).iter().map(|e| e.to_string()).collect();
        if let Some(e) = emoji
            && limites.is_none()
            && !liste.contains(e)
        {
            liste.push(e.clone());
        }
        for (i, e) in liste.into_iter().enumerate() {
            let choisi = emoji.as_deref() == Some(e.as_str());
            rangee = rangee.child(
                pastille(format!("{prefixe}-{i}").into(), choisi)
                    .on_click(choisir(Some(e.clone())))
                    .child(emoji_centre(&e, 21.)),
            );
        }
        if limites.is_none() {
            rangee = rangee.child(
                pastille(format!("{prefixe}-autre").into(), f.autre == Some(usage))
                    .px(px(12.))
                    .text_size(px(13.))
                    .text_color(th().texte_fort)
                    .on_click(cx.listener(move |this, _, _, cx| {
                        if let Some(f) = this.mood_feuille.as_mut() {
                            f.autre = (f.autre != Some(usage)).then_some(usage);
                        }
                        cx.notify();
                    }))
                    .child(tr("Autre…", "Other…")),
            );
        }
        let (titre, detail) = if reaction {
            (tr("Réaction par défaut", "Default reaction"),
             tr("Double-clique sur un message pour ajouter ou retirer cette réaction.",
                "Double-click a message to add or remove this reaction."))
        } else {
            (tr("Emoji rapide", "Quick emoji"),
             tr("Un bouton à droite de la zone d'écriture l'envoie d'un clic quand le champ est vide.",
                "A button next to an empty message box sends it in one click."))
        };
        div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(
                div()
                    .flex()
                    .flex_col()
                    .child(div().text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre))
                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
            )
            .child(rangee)
            .into_any_element()
    }

    /// The « Mood » sheet: live preview, grid, quick emoji, Cancel /
    /// Apply. In EGA: the quick emoji alone.
    pub(crate) fn feuille_mood(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let f = self.mood_feuille.clone()?;
        let (id, essai) = (f.id.clone(), f.essai);
        let ega = th().ega;
        let custom = essai==Some("custom");
        let preview=if custom{Some(f.editor.value.mood())}else{essai.and_then(mood)};
        let m = preview.as_ref();
        let nom_conv = self.conv(&id).map(|c| self.nom_affiche(c)).unwrap_or_default();
        let titre = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .child(
                div()
                    .size(px(36.))
                    .rounded(coin(12.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .bg(m.map(|m| m.envoye()).unwrap_or_else(degrade_accent))
                    .child(icone(if ega { "face-slightly-smiling" } else { "palette" }, 18., m.map(|m| m.texte_envoye()).unwrap_or(blanc(1.)))),
            )
            .child(
                div()
                    .flex_1()
                    .flex()
                    .flex_col()
                    .child(
                        div()
                            .text_size(px(18.))
                            .font_weight(FontWeight::BOLD)
                            .text_color(th().texte_fort)
                            .child(if ega { tr("Emoji rapide", "Quick emoji") } else { t("Ambiance") }),
                    )
                    .child(
                        div().text_size(px(12.)).text_color(th().texte_pale).truncate().child(if ega {
                            nom_conv.clone()
                        } else if nom_conv.is_empty() {
                            tr("Les couleurs de cette conversation", "This conversation's colours").to_string()
                        } else {
                            format!("{} · {}", nom_conv, m.map(|m| m.nom()).unwrap_or_else(|| tr("Par défaut", "Default")))
                        }),
                    ),
            )
            .child(
                div()
                    .id("mood-fermer")
                    .size(px(30.))
                    .rounded(coin(999.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.mood_feuille = None;
                        cx.notify();
                    }))
                    .child(icone("x", 16., th().texte_pale)),
            );
        // The input in miniature: the tried quick emoji's button on the right
        // (empty field), otherwise the send one.
        let rond = |d: Div| d.size(px(34.)).flex_none().rounded(rayon(999.)).flex().items_center().justify_center();
        let mini_saisie = || {
            div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(8.))
            .child(rond(div()).bg(th().surface).border_1().border_color(th().surface_bord).child(icone("plus", 16., th().texte_fort)))
            .child(
                div()
                    .flex_1()
                    .h(px(36.))
                    .rounded(rayon(999.))
                    .bg(th().surface)
                    .border_1()
                    .border_color(th().surface_bord)
                    .flex()
                    .flex_row()
                    .items_center()
                    .px(px(14.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(div().flex_1().child("Message"))
                    .child(icone("face-slightly-smiling", 17., th().icone)),
            )
            .child(match f.emoji.as_deref() {
                Some(e) => rond(div())
                    .bg(th().surface)
                    .border_1()
                    .border_color(th().accent)
                    .shadow(ombre_flottante())
                    .child(emoji_centre(e, 17.)),
                None => rond(div()).bg(degrade_accent()).shadow(ombre_flottante()).child(icone("arrow-up", 16., blanc(1.))),
            })
        };
        // The live preview: the chosen background, three bubbles and the input, in the current theme.
        let apercu = Self::fond_apercu(
            m,
            div().relative().w_full().h(px(if ega { 64. } else { 220. })).border_1().border_color(if th().sombre { blanc(0.06) } else { blanc(0.85) }),
            260.,
            18.,
        )
        .children(self.wallpaper(true,cx))
        .child(
            div()
                .absolute()
                .top_0()
                .left_0()
                .right_0()
                .bottom_0()
                .flex()
                .flex_col()
                .justify_center()
                .gap(px(6.))
                .px(px(18.))
                .child(div().flex().flex_row().child(Self::exemple_bulle(
                    m,
                    tr("T'as vu le ciel ce soir ?", "Did you see the sky tonight?"),
                    false,
                    14.,
                    true,
                )))
                .child(div().flex().flex_row().when(!retro::retro(), |d| d.justify_end()).child(Self::exemple_bulle(
                    m,
                    tr("Oui ! Il était magnifique 😍", "Yes! It was gorgeous 😍"),
                    true,
                    14.,
                    false,
                )))
                .child(div().flex().flex_row().when(!retro::retro(), |d| d.justify_end()).child(Self::exemple_bulle(
                    m,
                    tr("On y retourne demain ?", "Back there tomorrow?"),
                    true,
                    14.,
                    true,
                )))
                .child(div().pt(px(8.)).child(mini_saisie())),
        );
        let apercu = if ega {
            div().w_full().p(px(14.)).border_1().border_color(th().trait_fin).child(mini_saisie())
        } else {
            apercu
        };
        let mut grille = div().flex().flex_row().flex_wrap().gap_x(px(9.)).gap_y(px(14.)).justify_center();
        grille = grille.child(self.carte_mood(None, essai.is_none(), cx));
        grille = grille.child(self.carte_mood(Some(&f.editor.value.mood()), custom, cx));
        for mo in MOODS.iter() {
            grille = grille.child(self.carte_mood(Some(mo), essai == Some(mo.id), cx));
        }
        let bouton = |cle: &'static str, texte: &'static str, plein: bool| {
            div()
                .id(cle)
                .px(px(18.))
                .py(px(8.))
                .rounded(coin(999.))
                .text_size(px(14.))
                .font_weight(FontWeight::SEMIBOLD)
                .cursor_pointer()
                .when(plein, |d| d.bg(degrade_accent()).text_color(blanc(1.)).shadow(ombre_flottante()))
                .when(!plein, |d| d.bg(th().menu_champ).text_color(th().texte_fort))
                .hover(|s| s.opacity(0.88))
                .child(texte)
        };
        let boutons = div()
            .flex()
            .flex_row()
            .justify_end()
            .gap(px(10.))
            .child(bouton("mood-annuler", t("Annuler"), false).on_click(cx.listener(|this, _, _, cx| {
                this.mood_feuille = None;
                cx.notify();
            })))
            .child(bouton("mood-ok", tr("Appliquer", "Apply"), true).on_click(cx.listener(move |this, _, _, cx| {
                this.appliquer_feuille_mood(cx);
                cx.notify();
            })));
        let emojis = self.rangee_emoji(&f, UsageEmoji::Envoi, cx);
        let feuille = verre(0.97, 26.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .id("mood-feuille")
            .w(px(760.))
            .max_h_full()
            .overflow_y_scroll()
            .p(px(22.))
            .flex()
            .flex_col()
            .gap(px(18.))
            // A click inside the sheet doesn't close it.
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(titre)
            // The sheet scrolls if the window is short: its parts keep their size.
            .child(apercu.flex_none())
            .when(custom && !ega,|d|d.child(self.editor_controls(&f,cx).flex_none()))
            .when(!ega, |d| d.child(grille.flex_none()))
            .child(div().flex_none().child(emojis))
            .when(f.autre == Some(UsageEmoji::Envoi), |d| d.child(div().flex().flex_row().justify_center().child(self.panneau_emojis(cx))))
            .when(service_de(&f.id).reactions_envoyables(), |d| {
                d.child(div().flex_none().child(self.rangee_emoji(&f, UsageEmoji::Reaction, cx)))
            })
            .when(f.autre == Some(UsageEmoji::Reaction), |d| d.child(div().flex().flex_row().justify_center().child(self.panneau_emojis(cx))))
            .child(boutons)
            .when(f.editor.busy,|d|d.relative().child(div().id("wall-busy").absolute().inset_0().occlude().bg(blanc(0.15)).flex().items_center().justify_center().child("…")));
        Some(
            div()
                .id("mood-voile")
                .occlude()
                .absolute()
                .top_0()
                .left_0()
                .right_0()
                .bottom_0()
                .bg(hsla(0., 0., 0., if th().sombre { 0.55 } else { 0.25 }))
                .p(px(24.))
                .flex()
                .items_center()
                .justify_center()
                .on_click(cx.listener(|this, _, _, cx| {
                    this.mood_feuille = None;
                    cx.notify();
                }))
                .child(feuille)
                .into_any_element(),
        )
    }
}

/// A corner of the Mood sheet: rounded, except in Sirène (square corners).
fn coin(r: f32) -> gpui::Pixels {
    if th().sirene { px(0.) } else { px(r) }
}

#[cfg(test)]
mod sync_tests {
    use super::*;

    #[test]
    fn double_click_and_send_are_separate() {
        let mut sheet = FeuilleMood {
            id: "m:1".into(), essai: None, emoji: Some("👍".into()), reaction: None,
            autre: None, editor: Editor::default(), session: "test".into(),
        };
        let before = pont::Marques::default();
        let mut phone = before.clone();
        phone.emojis.insert("@double:m:1".into(), "💜".into());
        sheet.suivre_marques(&before, &phone);
        assert_eq!(sheet.reaction.as_deref(), Some("💜"));
        sheet.choisir_emoji(UsageEmoji::Reaction, Some("🔥".into()));
        sheet.suivre_marques(&phone, &before);
        assert_eq!(sheet.reaction.as_deref(), Some("🔥"));
        sheet.choisir_emoji(UsageEmoji::Reaction, None);
        assert!(sheet.reaction.is_none());
        assert_eq!(sheet.emoji.as_deref(), Some("👍"));
    }

    #[test]
    fn open_sheet_follows_phone_until_edited() {
        let mut sheet = FeuilleMood {
            id: "100".into(), essai: None, emoji: None, reaction: None, autre: None,
            editor: Editor::default(), session: "test".into(),
        };
        let before = pont::Marques::default();
        let mut after = before.clone();
        let phone = Custom { photo: Some(42), blur: 5, ..Default::default() };
        after.moods.insert("100".into(), phone.encode());
        sheet.suivre_marques(&before, &after);
        assert_eq!(sheet.essai, Some("custom"));
        assert_eq!(sheet.editor.value, phone);
        sheet.editor.value.opacity = 28;
        sheet.suivre_marques(&after, &before);
        assert_eq!(sheet.editor.value.opacity, 28);
        assert_eq!(sheet.editor.value.photo, Some(42));
    }
}
