//! Jasette — Google Messages (SMS + RCS) on the desktop, and soon Messenger.
//!
//! The interface (GPUI) talks to the Go bridge (`pont/`, libgm from mautrix-gmessages)
//! that it launches as a child process: JSON lines on its standard input and
//! output (see `pont.rs`). Login goes through the Google account
//! (`connexion/jasette-connexion.py`), then an emoji to tap on the
//! phone.
//!
//! Beeper-style layout: a services rail on the left (all, archives,
//! one button per service, settings at the bottom), the conversation list,
//! then the thread. Two themes (settings > Appearance, see `Palette`): « Sombre » (dark),
//! flat Beeper-style (gray fills, black thread), the default; and « Verre » (glass), the
//! liquid glass look from the stageshow skill (pastel background with halos, translucent glass).

// Windows: no console for the release build; the Linux-only code,
// short-circuited by the `cfg(target_os = "windows")` blocks, stays unreachable.
#![cfg_attr(all(target_os = "windows", not(debug_assertions)), windows_subsystem = "windows")]
#![cfg_attr(target_os = "windows", allow(unreachable_code, unused_variables, unused_mut, unused_assignments, dead_code, unused_imports))]

// macOS: the `#[cfg(target_os = "macos")] return …;` blocks leave the Linux code
// that follows unreachable on Mac (see src/macos.rs).
#![cfg_attr(target_os = "macos", allow(unreachable_code))]
mod apercu;
mod resume;
mod cache;
mod pont;
mod prive;
mod mood;
mod comptes;
mod nouveau;
mod fiche_groupe;
#[cfg_attr(target_os = "windows", path = "maj_windows.rs")]
mod maj;
mod retro;
mod presence;
mod ecrit;
mod sons;
mod notes;
mod stories;
mod pop;
mod musique;
mod groupes;
mod personne;
mod selection;
mod codes;
mod groupes_auto;
mod boite_groupes;
mod ponts_langue;
mod citation;
mod sourdine;
mod spam;
mod poubelle;
mod annexes;
mod contexte;
mod ia;
mod noms;
mod sujet;
mod ouverts;
mod options;
mod snapchat;
mod funnel;
mod collage;
mod heberge;
#[cfg(target_os = "linux")]
mod notifs;
#[cfg(target_os = "linux")]
mod reponse;
#[cfg(target_os = "linux")]
mod portail;
#[cfg(target_os = "windows")]
mod windows;
#[cfg(target_os = "macos")]
mod macos;

use std::borrow::Cow;
use std::cell::RefCell;
use std::collections::{HashMap, HashSet};
use std::ops::Range;
use std::rc::Rc;
use std::path::PathBuf;
use std::process::Child;
use std::sync::atomic::{AtomicBool, AtomicU8, AtomicUsize, Ordering};

use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};

use gpui::{
    AnyElement, App, AppContext, BoxShadow, Bounds, Context, Div, Entity, FontWeight, Hsla, InteractiveElement,
    IntoElement, KeyDownEvent, MouseButton, ObjectFit, Pixels, ParentElement, PathPromptOptions, Render, ScrollHandle, SharedString,
    StatefulInteractiveElement, Styled, StyledImage, Svg, Window, WindowBounds, WindowOptions, div,
    hsla, img, linear_color_stop, linear_gradient, point, prelude::FluentBuilder, px, rgb, rgba, size, svg,
};
use gpui_component::Root;
use gpui_component::input::{Input, InputEvent, InputState};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use pont::Pont;

// ---- The glass theme tokens (stageshow, kit/stage.css) ----
/// The room kept beside a bubble for its hover buttons (🙂 ↩ ⋮: three 28 px rounds,
/// the farthest 100 px from the bubble).
const MARGE_ACTIONS: f32 = 104.;
const ACCENT: u32 = 0x3b82f6;
const ACCENT_2: u32 = 0x8b5cf6;
const PECHE: u32 = 0xffa878;
const FOND: u32 = 0xebe9f5; // --ss-well
const TEXTE_FORT: u32 = 0x262628;
const TEXTE: u32 = 0x6a6a72;
const TEXTE_PALE: u32 = 0x9a9a9d;
const SUCCES: u32 = 0x16a34a;
const DANGER: u32 = 0xdc2626;
const AVERTI: u32 = 0xd97706;
const ROSE: u32 = 0xec4899;

const POLICE: &str = "Adwaita Sans";

/// Height of the header and the send bar, which float over the thread.
const HAUT_ENTETE: f32 = 64.;
const HAUT_COMPOSEUR: f32 = 74.;
/// The thread starts and ends at this distance from the panel edges.
const MARGE_FIL: f32 = 14.;

/// Below the Head grid: the space before the rule separating it from the list.
const HEAD_AIR: f32 = 6.;
/// Above the Head grid: a little space under the title.
const HEAD_AIR_HAUT: f32 = 4.;
/// The usable width of the list for the Head (370 px, minus the borders, the
/// margins and the thicker frame of the EGA theme).
const HEAD_LARGEUR: f32 = 340.;

/// The measurements of a Head cell for a given number of columns: 88 px
/// wide at most (the old grid), less if the columns don't fit;
/// the avatar (54 px at most, 28 at least) and the first name follow.
#[derive(Clone, Copy, Debug, PartialEq)]
struct MesuresHead {
    cellule_w: f32,
    cellule_h: f32,
    avatar: f32,
    texte: f32,
    texte_h: f32,
    ecart: f32,
}

impl MesuresHead {
    fn pour(colonnes: usize) -> Self {
        let cellule_w = (HEAD_LARGEUR / colonnes.max(1) as f32).min(88.).floor();
        let avatar = (cellule_w - 14.).clamp(28., 54.);
        let texte: f32 = if cellule_w >= 70. {
            12.
        } else if cellule_w >= 52. {
            11.
        } else {
            10.
        };
        let texte_h = (texte * 1.4_f32).ceil();
        let ecart = if avatar >= 48. { 5. } else { 3. };
        let marge = if avatar >= 48. { 8. } else { 6. };
        Self { cellule_w, cellule_h: marge * 2. + avatar + ecart + texte_h, avatar, texte, texte_h, ecart }
    }
}

/// The Head column counts offered in Appearance.
const COLONNES_HEAD: [usize; 4] = [3, 4, 5, 6];

/// The full Unicode catalog (emoji-test.txt, without the skin-tone
/// variants): group, emoji, English name.
fn catalogue() -> &'static [(&'static str, &'static str, &'static str)] {
    static C: std::sync::OnceLock<Vec<(&'static str, &'static str, &'static str)>> = std::sync::OnceLock::new();
    C.get_or_init(|| {
        include_str!("../assets/emojis.tsv")
            .lines()
            .filter_map(|l| {
                let mut it = l.split('\t');
                Some((it.next()?, it.next()?, it.next()?))
            })
            .collect()
    })
}

const GROUPES_EMOJI: [(&str, &str); 10] = [
    ("Récents", "🕘"),
    ("Smileys", "😀"),
    ("Personnes", "👋"),
    ("Nature", "🐶"),
    ("Nourriture", "🍕"),
    ("Voyages", "✈️"),
    ("Activités", "⚽"),
    ("Objets", "💡"),
    ("Symboles", "❤️"),
    ("Drapeaux", "🏁"),
];

/// Noto Color Emoji renamed, with a glyph for « m » (assets/polices):
/// GPUI rejects a font without « m » as the main font, and then fell back
/// to Adwaita Sans, which has black-and-white versions of many emojis.
const POLICE_EMOJI: &str = "Jasette Emoji";

/// Overflow of services in the left column: `n` services,
/// `hauteur` the free space for them (px), `tuile` the height of a tile
/// including the gap, `marge` the space kept above the gear. Returns the
/// number of tiles to show and whether « ••• » is needed: if everything fits, all and no
/// « ••• »; otherwise as many as fit minus one, the last slot
/// going to « ••• ». A height not yet measured (≤ 0 and nothing known)
/// shows everything.
fn tuiles_rail(n: usize, hauteur: f32, tuile: f32, marge: f32) -> (usize, bool) {
    if n == 0 || tuile <= 0. {
        return (n, false);
    }
    let places = ((hauteur - marge) / tuile).floor().max(0.) as usize;
    if n <= places { (n, false) } else { (places.saturating_sub(1), true) }
}

/// Fallback for glyphs missing from the text font: the embedded emoji
/// font. Set on the window root (inherited by all text) and
/// on the pieces of `texte_liens`: an emoji that `est_emoji` doesn't recognize,
/// or a name shown without `texte_emoji`, no longer turns into an empty box (or
/// a glyph from another font) when the theme font lacks it.
/// Symbols that the theme font has in black and white stay with
/// `texte_emoji`, which forces the color font.
fn repli_emoji() -> gpui::FontFallbacks {
    static R: std::sync::OnceLock<gpui::FontFallbacks> = std::sync::OnceLock::new();
    R.get_or_init(|| gpui::FontFallbacks::from_fonts(vec![POLICE_EMOJI.to_string()])).clone()
}

/// Sets `repli_emoji` on an element and all the text it contains.
fn avec_repli_emoji<E: Styled>(mut e: E) -> E {
    e.text_style().font_fallbacks = Some(repli_emoji());
    e
}

/// A character displayed as an emoji (Adwaita Sans has black-and-white
/// versions of several symbols: we force the color font for them).
fn est_emoji(c: char) -> bool {
    matches!(c as u32,
        0x1F000..=0x1FAFF | 0x2600..=0x27BF | 0x2300..=0x23FF | 0x2B00..=0x2BFF
        | 0x3030 | 0x303D | 0x3297 | 0x3299 | 0xFE0F | 0x200D | 0x20E3 | 0xE0020..=0xE007F)
}

/// Text whose emojis go through Noto Color Emoji.
fn texte_emoji(s: impl Into<SharedString>, couleur: Hsla, gras: Option<FontWeight>) -> gpui::StyledText {
    texte_surligne(s, couleur, gras, None)
}

/// Like `texte_emoji`, with a highlighted passage (bytes of `s`): background and bold.
fn texte_surligne(
    s: impl Into<SharedString>,
    couleur: Hsla,
    gras: Option<FontWeight>,
    plage: Option<(Range<usize>, Hsla)>,
) -> gpui::StyledText {
    texte_liens(s, couleur, gras, plage, &[], couleur)
}

/// Like `texte_surligne`, with links (byte ranges of `s`) underlined,
/// in the `couleur_lien` color.
fn texte_liens(
    s: impl Into<SharedString>,
    couleur: Hsla,
    gras: Option<FontWeight>,
    plage: Option<(Range<usize>, Hsla)>,
    liens: &[Range<usize>],
    couleur_lien: Hsla,
) -> gpui::StyledText {
    let s: SharedString = s.into();
    let mut runs = Vec::new();
    let mut debut = 0;
    // Each piece: (emoji?, highlighted?, link?).
    let mut courant: Option<(bool, bool, bool)> = None;
    let fond = plage.as_ref().map(|(_, f)| *f);
    let run = |len: usize, (emoji, marque, lien): (bool, bool, bool)| {
        let mut f = gpui::font(if emoji { POLICE_EMOJI } else { police() });
        if !emoji {
            f.fallbacks = Some(repli_emoji());
        }
        if let Some(g) = gras {
            f.weight = g;
        }
        if marque {
            f.weight = FontWeight::BOLD;
        }
        let base = if lien { couleur_lien } else { couleur };
        let (color, background_color) = match (marque, fond) {
            (true, Some(f)) => (if th().ega { c(EGA_NOIR) } else { base }, Some(f)),
            _ => (base, None),
        };
        let underline = lien.then(|| gpui::UnderlineStyle { thickness: px(1.), color: Some(color), wavy: false });
        gpui::TextRun { len, font: f, color, background_color, underline, strikethrough: None }
    };
    for (i, ch) in s.char_indices() {
        // A joiner or a selector keeps the font of what precedes it.
        let prec = courant.map(|c| c.0);
        let e = if ch == '\u{200D}' || ch == '\u{FE0F}' { prec.unwrap_or(true) } else { est_emoji(ch) };
        let m = plage.as_ref().is_some_and(|(r, _)| r.contains(&i));
        let l = liens.iter().any(|r| r.contains(&i));
        match courant {
            Some(p) if p != (e, m, l) => {
                runs.push(run(i - debut, p));
                debut = i;
            }
            _ => {}
        }
        courant = Some((e, m, l));
    }
    if let Some(p) = courant {
        runs.push(run(s.len() - debut, p));
    }
    gpui::StyledText::new(s).with_runs(runs)
}

/// Where `q` (already folded) is in `texte`, ignoring accents and case:
/// the byte range in the original text.
fn trouver_plie(texte: &str, q: &str) -> Option<Range<usize>> {
    if q.is_empty() {
        return None;
    }
    // The folded text, and for each of its bytes, the original byte.
    let mut plie = String::new();
    let mut origine = Vec::new();
    for (i, ch) in texte.char_indices() {
        let p = plier(ch.encode_utf8(&mut [0; 4]));
        for _ in 0..p.len() {
            origine.push(i);
        }
        plie.push_str(&p);
    }
    let debut = plie.find(q)?;
    let fin_plie = debut + q.len();
    let a = origine[debut];
    // The end: the start of the original character after the last byte found.
    let dernier = origine[fin_plie - 1];
    let b = dernier + texte[dernier..].chars().next().map_or(0, char::len_utf8);
    Some(a..b)
}

/// An excerpt of a line around the found passage, and its range in the excerpt.
fn extrait(texte: &str, q: &str) -> (String, Option<Range<usize>>) {
    let ligne = une_ligne(texte);
    let Some(r) = trouver_plie(&ligne, q) else { return (ligne, None) };
    // About thirty characters before the word, for context.
    let avant: Vec<(usize, char)> = ligne[..r.start].char_indices().collect();
    if avant.len() <= 30 {
        return (ligne, Some(r));
    }
    let coupe = avant[avant.len() - 28].0;
    let debut = format!("…{}", &ligne[coupe..]);
    let decal = "…".len() as isize - coupe as isize;
    let r2 = (r.start as isize + decal) as usize..(r.end as isize + decal) as usize;
    (debut, Some(r2))
}

/// The color of found messages.
fn couleur_trouve() -> Hsla {
    if th().ega { c(EGA_JAUNE) } else { c(0xfbbf24) }
}

/// The check marks of one of my messages, from its `status` (all the
/// bridges' values go through `statut`).
#[derive(Clone, Copy, PartialEq, Eq)]
enum Coche {
    Envoi,
    Envoye,
    Distribue,
    Lu,
    Echec,
}

fn coche(status: &str) -> Option<Coche> {
    match statut(status) {
        "Envoi…" => Some(Coche::Envoi),
        "Envoyé" => Some(Coche::Envoye),
        "Distribué" => Some(Coche::Distribue),
        "Lu" => Some(Coche::Lu),
        "Échec" => Some(Coche::Echec),
        _ => None,
    }
}

fn c(hex: u32) -> Hsla {
    rgb(hex).into()
}
/// White at the given opacity.
fn blanc(a: f32) -> Hsla {
    hsla(0., 0., 1., a)
}
/// A color at the given opacity.
fn ca(hex: u32, a: f32) -> Hsla {
    let mut h: Hsla = rgb(hex).into();
    h.a = a;
    h
}
fn hex(s: &str) -> Option<u32> {
    u32::from_str_radix(s.trim_start_matches('#').get(..6)?, 16).ok()
}
/// Jasette's own icons (assets/icones/), served before gpui-kit's Lucide ones:
/// Lucide only has outlined icons, and some badges want a filled one (the
/// same drawing as Android's).
struct Ressources;

const ICONES_JASETTE: &[(&str, &[u8])] = &[
    ("icons/jasette-etincelles.svg", include_bytes!("../assets/icones/etincelles.svg")),
    // The profile drawing with a second silhouette behind it, a line's width apart
    // (stacked_on_3.svg: the same with a third one, kept aside), and alone.
    ("icons/jasette-stacked_on.svg", include_bytes!("../assets/icones/stacked_on.svg")),
    ("icons/jasette-stacked_off.svg", include_bytes!("../assets/icones/stacked_off.svg")),
];

impl gpui::AssetSource for Ressources {
    fn load(&self, path: &str) -> gpui::Result<Option<std::borrow::Cow<'static, [u8]>>> {
        if let Some((_, b)) = ICONES_JASETTE.iter().find(|(p, _)| *p == path) {
            return Ok(Some(std::borrow::Cow::Borrowed(b)));
        }
        gpui_kit_assets::AllAssets.load(path)
    }

    fn list(&self, path: &str) -> gpui::Result<Vec<SharedString>> {
        gpui_kit_assets::AllAssets.list(path)
    }
}

/// A Lucide icon (gpui-kit-assets), or one of Jasette's (`jasette-…`, Ressources).
fn icone(nom: &str, taille: f32, couleur: Hsla) -> Svg {
    svg().path(format!("icons/{nom}.svg")).size(px(taille)).flex_none().text_color(couleur)
}

// ---- The three themes: « Sombre » (flat, Beeper-style), « Verre » and « EGA » ----

/// The themes, stored in the `theme` setting by their id.
#[derive(Clone, Copy, PartialEq, Eq)]
enum Theme {
    Sombre,
    Verre,
    /// The 16-color screen of an 80s PC, taken from the EGA theme of
    /// Claude Desktop (claude-ega-theme): black background, EGA palette, IBM
    /// VGA 8x16 font, square corners, solid lines, hard drop shadows.
    Ega,
    /// The blue messenger of the 2000s (src/retro.rs): blue sky, glossy bars
    /// sharply split in the middle, photos in a green frame, thread without bubbles.
    Live,
    /// The green messenger of the 2000s, Windows 2000 look (src/retro.rs):
    /// gray, bevels and insets, green title bar, square corners, thread without bubbles.
    Sirene,
}

impl Theme {
    fn id(self) -> &'static str {
        match self {
            Theme::Sombre => "sombre",
            Theme::Verre => "verre",
            Theme::Ega => "ega",
            Theme::Live => "live",
            Theme::Sirene => "sirene",
        }
    }
    /// The theme for a settings id; dark by default.
    fn depuis(id: &str) -> Self {
        match id {
            "verre" => Theme::Verre,
            "ega" => Theme::Ega,
            "live" => Theme::Live,
            "sirene" => Theme::Sirene,
            _ => Theme::Sombre,
        }
    }
}

/// The chosen theme (`Theme` as u8): dark by default.
static THEME: AtomicU8 = AtomicU8::new(Theme::Sombre as u8);

fn theme() -> Theme {
    match THEME.load(Ordering::Relaxed) {
        x if x == Theme::Verre as u8 => Theme::Verre,
        x if x == Theme::Ega as u8 => Theme::Ega,
        x if x == Theme::Live as u8 => Theme::Live,
        x if x == Theme::Sirene as u8 => Theme::Sirene,
        _ => Theme::Sombre,
    }
}

// The exact EGA palette (IBM EGA adapter, as in ega-theme.css).
/// The reactions badge's dark gray (`pastille_reactions`), in every theme but EGA.
const PASTILLE_FOND: u32 = 0x2c2c2e;
const EGA_NOIR: u32 = 0x000000;
const EGA_BLEU: u32 = 0x0000aa;
const EGA_GRIS_CLAIR: u32 = 0xaaaaaa;
const EGA_GRIS: u32 = 0x555555;
const EGA_CYAN_VIF: u32 = 0x55ffff;
const EGA_VERT_VIF: u32 = 0x55ff55;
const EGA_ROUGE_VIF: u32 = 0xff5555;
const EGA_MAGENTA_VIF: u32 = 0xff55ff;
const EGA_JAUNE: u32 = 0xffff55;
const EGA_BLANC: u32 = 0xffffff;

/// The EGA theme fonts, in order of preference (those of the Claude
/// Desktop theme), then common monospace fonts as fallback.
const POLICES_EGA: [&str; 8] = [
    "Px437 IBM VGA 8x16",
    "PxPlus IBM VGA 8x16",
    "Mx437 IBM VGA 8x16",
    "Px437 IBM EGA 8x14",
    "PxPlus IBM EGA 8x14",
    "DejaVu Sans Mono",
    "Noto Sans Mono",
    "JetBrains Mono",
];
/// The EGA font found on the system (chosen at the first `appliquer_theme`).
static POLICE_EGA: std::sync::OnceLock<&'static str> = std::sync::OnceLock::new();

/// The text font: Adwaita Sans, or the IBM font of the EGA theme.
fn police() -> &'static str {
    if th().ega { POLICE_EGA.get().copied().unwrap_or(POLICE) } else { POLICE }
}

/// A corner radius: the one requested, or a square corner in EGA and Sirène.
fn rayon(r: f32) -> gpui::Pixels {
    if th().ega || th().sirene { px(0.) } else { px(r) }
}
/// The glass theme tint (index in `TEINTES`, `teinte` setting).
static TEINTE: AtomicUsize = AtomicUsize::new(0);

/// A pastel tint of the glass theme: its name stored in the settings, its
/// display name, the angle of its background and frost, then the three halo
/// colors (the first is the accent, the second ends the gradient of
/// sent bubbles). Accents stay dark enough for white text.
struct Teinte {
    id: &'static str,
    nom: &'static str,
    angle: f32,
    accent: u32,
    accent_2: u32,
    halo: u32,
}

const TEINTES: [Teinte; 8] = [
    Teinte { id: "lavande", nom: "Lavande", angle: 250., accent: ACCENT, accent_2: ACCENT_2, halo: PECHE },
    Teinte { id: "rose", nom: "Rose", angle: 335., accent: 0xdb2f74, accent_2: 0xb03fd0, halo: 0xffb38a },
    Teinte { id: "peche", nom: "Pêche", angle: 20., accent: 0xe0552b, accent_2: 0xd93a6a, halo: 0xffd166 },
    Teinte { id: "citron", nom: "Citron", angle: 52., accent: 0xb07a00, accent_2: 0xd08a00, halo: 0x9be27a },
    Teinte { id: "menthe", nom: "Menthe", angle: 155., accent: 0x0b8f6a, accent_2: 0x14a3a0, halo: 0xb8e86a },
    Teinte { id: "ciel", nom: "Ciel", angle: 200., accent: 0x0a7fc4, accent_2: 0x1aa6c9, halo: 0x7be0c4 },
    Teinte { id: "lilas", nom: "Lilas", angle: 285., accent: 0x9333ea, accent_2: 0xc026d3, halo: 0xf9a8d4 },
    Teinte { id: "corail", nom: "Corail", angle: 5., accent: 0xd93b3b, accent_2: 0xe0613a, halo: 0xffc078 },
];

fn teinte() -> &'static Teinte {
    &TEINTES[TEINTE.load(Ordering::Relaxed).min(TEINTES.len() - 1)]
}

/// A theme's colors and measurements. The glass theme keeps the original
/// values (translucent white over halos); the dark one is flat and opaque.
/// EGA follows the dark one everywhere (`sombre` true: flat, opaque), then
/// adds its lines, square corners and font (`ega`).
struct Palette {
    sombre: bool,
    ega: bool,
    /// The two light « années 2000 » themes (src/retro.rs): `sombre` false
    /// (they follow glass for colors), without halos or blur.
    live: bool,
    sirene: bool,
    /// The window background.
    fond: Hsla,
    /// The background of the three panels: rail, list (and settings menu), thread.
    rail: Hsla,
    liste: Hsla,
    fil: Hsla,
    rayon_rail: f32,
    rayon_liste: f32,
    rayon_fil: f32,
    /// The inset around the page, the gap between columns, and the margin
    /// specific to the thread panel (dark glues everything except the thread).
    marge: f32,
    ecart: f32,
    marge_fil: f32,
    /// The color of the veils (« givre », frost): that of the panel they cover.
    givre_liste: Hsla,
    givre_fil: Hsla,
    /// Received bubble, attachment, send bar field.
    surface: Hsla,
    surface_bord: Hsla,
    /// The list fields (search, number) and the banner.
    champ: Hsla,
    /// Selected row, active rail or settings item.
    choisi: Hsla,
    survol: Hsla,
    /// Thin separators.
    trait_fin: Hsla,
    /// Menus and popovers (emojis, avatar).
    menu: Hsla,
    /// A field or button placed on a menu.
    menu_champ: Hsla,
    /// The settings cards.
    carte: Hsla,
    texte_fort: Hsla,
    texte: Hsla,
    texte_pale: Hsla,
    /// A message preview in the list.
    apercu: Hsla,
    /// The subtle icons (emoji, mic, rail).
    icone: Hsla,
    accent: Hsla,
    /// The sender's name in a group.
    expediteur: Hsla,
    jour_fond: Hsla,
    jour_texte: Hsla,
    /// A received voice note's duration, in dark.
    heure_recue: Hsla,
    bord_avatar: Hsla,
    danger: Hsla,
    succes: Hsla,
    /// A warning (less serious than `danger`).
    averti: Hsla,
}

impl Palette {
    fn verre(t: &Teinte) -> Self {
        let givre = hsla(t.angle / 360., 0.4, 0.95, 1.);
        Palette {
            sombre: false,
            ega: false,
            live: false,
            sirene: false,
            // Lavender keeps its original background (--ss-well).
            fond: if t.id == "lavande" { c(FOND) } else { hsla(t.angle / 360., 0.4, 0.935, 1.) },
            rail: blanc(0.5),
            liste: blanc(0.5),
            fil: blanc(0.42),
            rayon_rail: 26.,
            rayon_liste: 26.,
            rayon_fil: 26.,
            marge: 16.,
            ecart: 14.,
            marge_fil: 0.,
            givre_liste: givre,
            givre_fil: givre,
            surface: blanc(0.85),
            surface_bord: blanc(0.95),
            champ: blanc(0.7),
            choisi: blanc(0.82),
            survol: blanc(0.45),
            trait_fin: blanc(0.55),
            menu: blanc(0.94),
            menu_champ: blanc(0.8),
            carte: blanc(0.72),
            texte_fort: c(TEXTE_FORT),
            texte: c(TEXTE),
            texte_pale: c(TEXTE_PALE),
            apercu: c(TEXTE),
            icone: c(TEXTE),
            accent: c(t.accent),
            expediteur: c(t.accent_2),
            jour_fond: blanc(0.5),
            jour_texte: c(TEXTE),
            heure_recue: c(TEXTE_PALE),
            bord_avatar: blanc(0.8),
            danger: c(DANGER),
            succes: c(SUCCES),
            averti: c(AVERTI),
        }
    }
    fn sombre() -> Self {
        Palette {
            sombre: true,
            ega: false,
            live: false,
            sirene: false,
            fond: c(0x1c1c1e),
            rail: c(0x1c1c1e),
            liste: c(0x252527),
            fil: c(0x000000),
            rayon_rail: 0.,
            rayon_liste: 0.,
            rayon_fil: 12.,
            marge: 0.,
            ecart: 0.,
            marge_fil: 8.,
            givre_liste: c(0x252527),
            givre_fil: c(0x000000),
            surface: c(0x2c2c2e),
            surface_bord: hsla(0., 0., 0., 0.),
            champ: c(0x333336),
            choisi: c(0x3a3a3c),
            survol: c(0x2e2e30),
            trait_fin: c(0x333335),
            menu: c(0x2c2c2e),
            menu_champ: c(0x3a3a3c),
            carte: c(0x1c1c1e),
            texte_fort: c(0xffffff),
            texte: c(0xc7c7cc),
            texte_pale: c(0x8e8e93),
            apercu: c(0xa0a0a5),
            icone: c(0xa0a0a5),
            accent: c(0x2f6bff),
            expediteur: c(0xf08a6c),
            jour_fond: c(0x2c2c2e),
            jour_texte: c(0xffffff),
            heure_recue: c(0x8e8e93),
            bord_avatar: hsla(0., 0., 0., 0.),
            danger: c(0xff453a),
            succes: c(0x30d158),
            averti: c(0xff9f0a),
        }
    }
    /// Claude Desktop's EGA (ega-theme.css): everything on black, light gray
    /// text, titles and names in yellow, selection white on blue, lines
    /// gray (#555555) or light gray (#AAAAAA), bright cyan accent.
    fn ega() -> Self {
        Palette {
            sombre: true,
            ega: true,
            live: false,
            sirene: false,
            fond: c(EGA_NOIR),
            rail: c(EGA_NOIR),
            liste: c(EGA_NOIR),
            fil: c(EGA_NOIR),
            rayon_rail: 0.,
            rayon_liste: 0.,
            rayon_fil: 0.,
            // Three framed windows, separated by a black rule.
            marge: 4.,
            ecart: 4.,
            marge_fil: 0.,
            givre_liste: c(EGA_NOIR),
            givre_fil: c(EGA_NOIR),
            surface: c(EGA_NOIR),
            surface_bord: c(EGA_GRIS_CLAIR),
            champ: c(EGA_NOIR),
            choisi: c(EGA_BLEU),
            survol: c(EGA_GRIS),
            trait_fin: c(EGA_GRIS),
            menu: c(EGA_NOIR),
            menu_champ: c(EGA_BLEU),
            carte: c(EGA_NOIR),
            texte_fort: c(EGA_BLANC),
            texte: c(EGA_GRIS_CLAIR),
            texte_pale: c(EGA_GRIS_CLAIR),
            apercu: c(EGA_GRIS_CLAIR),
            icone: c(EGA_GRIS_CLAIR),
            accent: c(EGA_CYAN_VIF),
            expediteur: c(EGA_JAUNE),
            jour_fond: c(EGA_NOIR),
            jour_texte: c(EGA_JAUNE),
            heure_recue: c(EGA_GRIS),
            bord_avatar: hsla(0., 0., 0., 0.),
            danger: c(EGA_ROUGE_VIF),
            succes: c(EGA_VERT_VIF),
            averti: c(EGA_JAUNE),
        }
    }
}

/// The current theme's palette.
fn th() -> &'static Palette {
    static VERRES: LazyLock<Vec<Palette>> = LazyLock::new(|| TEINTES.iter().map(Palette::verre).collect());
    static SOMBRE: LazyLock<Palette> = LazyLock::new(Palette::sombre);
    static EGA: LazyLock<Palette> = LazyLock::new(Palette::ega);
    static LIVE: LazyLock<Palette> = LazyLock::new(Palette::live);
    static SIRENE: LazyLock<Palette> = LazyLock::new(Palette::sirene);
    match theme() {
        Theme::Sombre => &SOMBRE,
        Theme::Ega => &EGA,
        Theme::Live => &LIVE,
        Theme::Sirene => &SIRENE,
        Theme::Verre => &VERRES[TEINTE.load(Ordering::Relaxed).min(TEINTES.len() - 1)],
    }
}

/// Switches theme (and glass tint, by its id), including the
/// colors and font of the gpui-component fields.
fn appliquer_theme(choix: Theme, teinte_id: &str, cx: &mut App) {
    THEME.store(choix as u8, Ordering::Relaxed);
    TEINTE.store(TEINTES.iter().position(|t| t.id == teinte_id).unwrap_or(0), Ordering::Relaxed);
    if choix == Theme::Ega {
        POLICE_EGA.get_or_init(|| {
            let dispo = cx.text_system().all_font_names();
            POLICES_EGA.into_iter().find(|p| dispo.iter().any(|d| d == p)).unwrap_or(POLICE)
        });
    }
    let t = th();
    gpui_component::Theme::update(cx, |g| {
        g.font_family = police().into();
        g.foreground = t.texte_fort;
        // The rule around the window (client-side decorations): the rail color.
        g.window_border = t.rail;
        g.muted_foreground = t.texte_pale;
        if t.ega {
            // As in ega-theme.css: yellow cursor, selection white on blue,
            // placeholder text in dark gray.
            g.caret = c(EGA_JAUNE);
            g.selection = c(EGA_BLEU);
            g.muted_foreground = c(EGA_GRIS);
        } else if t.sirene {
            // Windows 2000: black cursor, faded navy selection.
            g.caret = c(0x000000);
            g.selection = ca(0x0a246a, 0.3);
        } else {
            g.caret = t.accent;
            g.selection = alpha(t.accent, if t.sombre { 0.4 } else { 0.25 });
        }
    });
}

/// The 16 colors of the EGA adapter.
const EGA_16: [u32; 16] = [
    0x000000, 0x0000aa, 0x00aa00, 0x00aaaa, 0xaa0000, 0xaa00aa, 0xaa5500, 0xaaaaaa,
    0x555555, 0x5555ff, 0x55ff55, 0x55ffff, 0xff5555, 0xff55ff, 0xffff55, 0xffffff,
];

/// The color in `parmi` closest to `h` (RGB distance), opacity kept.
fn plus_proche(h: Hsla, parmi: &[u32]) -> Hsla {
    let r: gpui::Rgba = h.into();
    let d = |x: u32| {
        let canal = |s: u32| ((x >> s) & 0xff) as f32 / 255.;
        (canal(16) - r.r).powi(2) + (canal(8) - r.g).powi(2) + (canal(0) - r.b).powi(2)
    };
    let x = parmi.iter().copied().min_by(|a, b| d(*a).total_cmp(&d(*b))).unwrap_or(0);
    ca(x, h.a)
}

/// In EGA, a color snapped to the 16-color palette (like Claude's
/// ega-snap filter). A dark gray that isn't black (a hover, a dark-theme
/// button) becomes EGA gray rather than vanishing.
/// Other themes keep the color as is.
fn ega_snap(h: Hsla) -> Hsla {
    if !th().ega {
        return h;
    }
    let s = plus_proche(h, &EGA_16);
    if s.l == 0. && h.l > 0.12 { plus_proche(h, &EGA_16[1..]) } else { s }
}

/// In EGA, a solid background carrying white text (avatar, badge): the
/// closest dark EGA color.
fn ega_fond(h: Hsla) -> Hsla {
    plus_proche(h, &[0x0000aa, 0x00aa00, 0x00aaaa, 0xaa0000, 0xaa00aa, 0xaa5500, 0x555555])
}

/// The diagonal gradient of an avatar; in EGA, a dark EGA fill (no gradients).
fn fond_avatar(de: Hsla, a: Hsla) -> gpui::Background {
    if th().ega {
        return ega_fond(a).into();
    }
    linear_gradient(150., linear_color_stop(de, 0.), linear_color_stop(a, 1.))
}

/// The EGA drop shadow: an offset gray block, no blur.
fn ombre_dure(decalage: f32) -> Vec<BoxShadow> {
    vec![BoxShadow {
        color: c(EGA_GRIS),
        offset: point(px(decalage), px(decalage)),
        blur_radius: px(0.),
        spread_radius: px(0.),
        inset: false,
    }]
}

/// The blurred spot of a sent bubble, under the header: the middle of its gradient.
fn tache_envoyee() -> Hsla {
    if th().sombre {
        return alpha(th().accent, 0.7);
    }
    let (a, b) = (teinte().accent, teinte().accent_2);
    let milieu = |d: u32| ((((a >> d) & 0xff) + ((b >> d) & 0xff)) / 2) << d;
    ca(milieu(16) | milieu(8) | milieu(0), 0.6)
}

/// The glass theme color, or the dark one (snapped to the EGA palette
/// in the EGA theme).
fn ton(verre: Hsla, sombre: Hsla) -> Hsla {
    if th().sombre { ega_snap(sombre) } else { verre }
}

/// A glass theme measurement (or opacity), or the dark one.
fn mesure(verre: f32, sombre: f32) -> f32 {
    if th().sombre { sombre } else { verre }
}

/// An Hsla color at another opacity.
fn alpha(mut h: Hsla, a: f32) -> Hsla {
    h.a = a;
    h
}

/// A large panel (rail, list, thread): floating glass with shadow, dark
/// fill, or black EGA window framed in light gray.
fn panneau(fond: Hsla, r: f32) -> Div {
    if th().live {
        // Live: adjoining panes, separated by a blue rule.
        return div().bg(fond).border_r_1().border_color(c(0x94bbe8));
    }
    if th().sirene {
        // Sirène: a white inset area on the window's gray.
        return div().bg(fond).p(px(2.)).shadow(retro::relief(true));
    }
    if th().ega {
        div().bg(fond).border_1().border_color(c(EGA_GRIS_CLAIR))
    } else if th().sombre {
        div().bg(fond).rounded(rayon(r))
    } else {
        div().bg(fond).border_1().border_color(blanc(0.75)).rounded(rayon(r)).shadow(ombre_verre())
    }
}

/// The shadow of glass windows: 0 20px 50px -14px rgba(40,40,90,.28).
/// The dark theme is flat: no shadow. EGA: the hard drop shadow of
/// its dialogs and menus (6 px, gray).
fn ombre_verre() -> Vec<BoxShadow> {
    if th().ega {
        return ombre_dure(6.);
    }
    if th().sirene {
        // A Windows 2000 window: raised, with a short crisp shadow.
        let mut o = retro::relief(false);
        o.push(BoxShadow {
            color: ca(0x000000, 0.35),
            offset: point(px(2.), px(2.)),
            blur_radius: px(0.),
            spread_radius: px(0.),
            inset: false,
        });
        return o;
    }
    if th().sombre {
        return Vec::new();
    }
    vec![BoxShadow {
        color: rgba(0x28285a47).into(),
        offset: point(px(0.), px(20.)),
        blur_radius: px(50.),
        spread_radius: px(-14.),
        inset: false,
    }]
}
/// The shadow of placed elements (bubbles, buttons, selected row); in EGA,
/// a small hard drop shadow.
fn ombre_flottante() -> Vec<BoxShadow> {
    if th().ega {
        return ombre_dure(3.);
    }
    if th().sombre || th().sirene {
        return Vec::new();
    }
    vec![BoxShadow {
        color: rgba(0x28285a38).into(),
        offset: point(px(0.), px(10.)),
        blur_radius: px(28.),
        spread_radius: px(-8.),
        inset: false,
    }]
}
/// A glass panel: translucent white, light border, wide corners.
/// In dark: a gray fill (`surface`), no border. In EGA: a black fill
/// with a solid gray line, square corners.
fn verre(opacite: f32, r: f32) -> Div {
    // Live and Sirène: a menu or a window (opacity ≥ 0.9), otherwise a field.
    if th().live {
        return div().bg(if opacite >= 0.9 { th().menu } else { c(0xffffff) }).border_1().border_color(c(0x8fb4e2)).rounded(rayon(r.min(10.)));
    }
    if th().sirene {
        return if opacite >= 0.9 {
            div().bg(th().menu).shadow(retro::relief(false))
        } else {
            div().bg(c(0xffffff)).shadow(retro::relief(true))
        };
    }
    if th().ega {
        return div().bg(th().surface).border_1().border_color(th().trait_fin);
    }
    if th().sombre {
        return div().bg(th().surface).rounded(rayon(r));
    }
    div().bg(blanc(opacite)).border_1().border_color(blanc(0.75)).rounded(rayon(r))
}
/// The shared background, outline and radius of rounded input fields
/// (search, new message, group name, « Quoi de neuf ? », settings,
/// service login): a pill, square in EGA and Sirène (`verre`).
fn champ_rond() -> Div {
    verre(0.7, 999.).when(th().sombre, |d| d.bg(th().champ))
}
/// A round field placed on a raised surface (profile, sheet, modal,
/// « Quoi de neuf ? » card, adding a service): the surface there is already lighter
/// than the list, so the `champ_rond` tone got lost. Dark: the menu field
/// tone and a border; Glass: the tinted background and a border. Live,
/// Sirène and EGA already set their fields apart (bordered white, inset, border).
fn champ_surface() -> Div {
    if th().live || th().sirene || th().ega {
        return champ_rond();
    }
    if th().sombre {
        return champ_rond().bg(th().menu_champ).border_1().border_color(c(0x4a4a4e));
    }
    champ_rond().bg(th().fond).border_color(hsla(0., 0., 0., 0.12))
}
/// The glass blue-violet gradient; in dark, flat blue; in EGA, Claude's
/// EGA blue (#0000AA) fills.
fn degrade_accent() -> gpui::Background {
    if th().ega {
        return c(EGA_BLEU).into();
    }
    if th().live {
        return linear_gradient(180., linear_color_stop(c(0x4a96ec), 0.), linear_color_stop(c(0x2f7ee0), 1.));
    }
    if th().sirene {
        return c(0x2e9a3f).into();
    }
    if th().sombre {
        return th().accent.into();
    }
    linear_gradient(135., linear_color_stop(c(teinte().accent), 0.), linear_color_stop(c(teinte().accent_2), 1.))
}

// ---- The services ----

#[derive(Clone, Copy, PartialEq, Eq, Hash)]
enum Service {
    GoogleMessages,
    Messenger,
    Instagram,
    /// Meta's Threads: direct messages (pont-threads), apart from Instagram.
    Threads,
    WhatsApp,
    Signal,
    X,
    Telegram,
    Bluesky,
    Discord,
    Reddit,
    /// EXPERIMENTAL: pont-tiktok (the website's own messaging).
    TikTok,
    LinkedIn,
    /// EXPERIMENTAL (pont-snapchat/INTEGRATION.md): src/snapchat.rs.
    Snapchat,
    /// Only through a Jasette server running on a Mac (no local bridge).
    IMessage,
    // The bridges of src/ouverts.rs (pont-slack, pont-groupme, pont-irc…).
    Slack,
    GroupMe,
    Irc,
    Matrix,
    Mastodon,
    Xmpp,
    Zulip,
    /// Only through a Jasette server (serveur/claude.go): what Claude, or
    /// another MCP client, writes to the user (`ecrire_dans_jasette`).
    Claude,
}

impl Service {
    fn nom(self) -> &'static str {
        match self {
            Service::GoogleMessages => "Google Messages",
            Service::Messenger => "Facebook Messenger",
            Service::Instagram => "Instagram",
            Service::Threads => "Threads",
            Service::WhatsApp => "WhatsApp",
            Service::Signal => "Signal",
            Service::X => "X",
            Service::Telegram => "Telegram",
            Service::Bluesky => "Bluesky",
            Service::Discord => "Discord",
            Service::Reddit => "Reddit",
            Service::TikTok => "TikTok",
            Service::LinkedIn => "LinkedIn",
            Service::Snapchat => "Snapchat",
            Service::IMessage => "iMessage",
            Service::Slack => "Slack",
            Service::GroupMe => "GroupMe",
            Service::Irc => "IRC",
            Service::Matrix => "Matrix",
            Service::Mastodon => "Mastodon",
            Service::Xmpp => "XMPP",
            Service::Zulip => "Zulip",
            Service::Claude => "Claude",
        }
    }

    /// The short name, for error messages.
    fn court(self) -> &'static str {
        match self {
            Service::GoogleMessages => "Google Messages",
            Service::Messenger => "Messenger",
            Service::Instagram => "Instagram",
            Service::Threads => "Threads",
            Service::WhatsApp => "WhatsApp",
            Service::Signal => "Signal",
            Service::X => "X",
            Service::Telegram => "Telegram",
            Service::Bluesky => "Bluesky",
            Service::Discord => "Discord",
            Service::Reddit => "Reddit",
            Service::TikTok => "TikTok",
            Service::LinkedIn => "LinkedIn",
            Service::Snapchat => "Snapchat",
            Service::IMessage => "iMessage",
            Service::Slack => "Slack",
            Service::GroupMe => "GroupMe",
            Service::Irc => "IRC",
            Service::Matrix => "Matrix",
            Service::Mastodon => "Mastodon",
            Service::Xmpp => "XMPP",
            Service::Zulip => "Zulip",
            Service::Claude => "Claude",
        }
    }

    /// The prefix of this service's ids in the interface (Google has none).
    fn prefixe(self) -> &'static str {
        match self {
            Service::GoogleMessages => "",
            Service::Messenger => "m:",
            Service::Instagram => "i:",
            Service::Threads => "h:",
            Service::WhatsApp => "w:",
            Service::Signal => "s:",
            Service::X => "x:",
            Service::Telegram => "t:",
            Service::Bluesky => "b:",
            Service::Discord => "d:",
            Service::Reddit => "r:",
            Service::TikTok => "o:",
            Service::LinkedIn => "l:",
            Service::Snapchat => "p:",
            Service::IMessage => "a:",
            Service::Slack => "k:",
            Service::GroupMe => "g:",
            Service::Irc => "c:",
            Service::Matrix => "e:",
            Service::Mastodon => "f:",
            Service::Xmpp => "j:",
            Service::Zulip => "z:",
            Service::Claude => "y:",
        }
    }

    /// Google, WhatsApp and Telegram really archive (their bridge's `archive`
    /// command); the others go through Jasette's archives
    /// (the marks).
    fn archive_native(self) -> bool {
        matches!(self, Service::GoogleMessages | Service::WhatsApp | Service::Telegram)
    }

    /// The bridges that can delete a conversation (`delete` command).
    fn supprimable(self) -> bool {
        matches!(self, Service::GoogleMessages | Service::Messenger | Service::Instagram | Service::Mastodon)
    }

    /// The service name in settings and in bridge news.
    fn cle(self) -> &'static str {
        match self {
            Service::GoogleMessages => "google",
            Service::Messenger => "messenger",
            Service::Instagram => "instagram",
            Service::Threads => "threads",
            Service::WhatsApp => "whatsapp",
            Service::Signal => "signal",
            Service::X => "x",
            Service::Telegram => "telegram",
            Service::Bluesky => "bluesky",
            Service::Discord => "discord",
            Service::Reddit => "reddit",
            Service::TikTok => "tiktok",
            Service::LinkedIn => "linkedin",
            Service::Snapchat => "snapchat",
            Service::IMessage => "imessage",
            Service::Slack => "slack",
            Service::GroupMe => "groupme",
            Service::Irc => "irc",
            Service::Matrix => "matrix",
            Service::Mastodon => "mastodon",
            Service::Xmpp => "xmpp",
            Service::Zulip => "zulip",
            Service::Claude => "claude",
        }
    }

    /// An optional service: its bridge only exists if its binary is present
    /// (or if the Jasette server offers it); otherwise it's absent from the interface.
    fn facultatif(self) -> bool {
        matches!(self, Service::Threads | Service::WhatsApp | Service::Signal | Service::X | Service::Telegram | Service::Bluesky | Service::Discord | Service::Reddit | Service::TikTok | Service::LinkedIn | Service::Snapchat | Service::IMessage | Service::Claude) || self.ouvert()
    }

    /// Element ids specific to this service (sidebar, badges).
    fn id_rail(self) -> &'static str {
        match self {
            Service::GoogleMessages => "r-gm",
            Service::Messenger => "r-messenger",
            Service::Instagram => "r-instagram",
            Service::Threads => "r-threads",
            Service::WhatsApp => "r-whatsapp",
            Service::Signal => "r-signal",
            Service::X => "r-x",
            Service::Telegram => "r-telegram",
            Service::Bluesky => "r-bluesky",
            Service::Discord => "r-discord",
            Service::Reddit => "r-reddit",
            Service::TikTok => "r-tiktok",
            Service::LinkedIn => "r-linkedin",
            Service::Snapchat => "r-snapchat",
            Service::IMessage => "r-imessage",
            Service::Slack => "r-slack",
            Service::GroupMe => "r-groupme",
            Service::Irc => "r-irc",
            Service::Matrix => "r-matrix",
            Service::Mastodon => "r-mastodon",
            Service::Xmpp => "r-xmpp",
            Service::Zulip => "r-zulip",
            Service::Claude => "r-claude",
        }
    }

    fn id_chargement(self) -> &'static str {
        match self {
            Service::GoogleMessages => "chargement-google",
            Service::Messenger => "chargement-messenger",
            Service::Instagram => "chargement-instagram",
            Service::Threads => "chargement-threads",
            Service::WhatsApp => "chargement-whatsapp",
            Service::Signal => "chargement-signal",
            Service::X => "chargement-x",
            Service::Telegram => "chargement-telegram",
            Service::Bluesky => "chargement-bluesky",
            Service::Discord => "chargement-discord",
            Service::Reddit => "chargement-reddit",
            Service::TikTok => "chargement-tiktok",
            Service::LinkedIn => "chargement-linkedin",
            Service::Snapchat => "chargement-snapchat",
            Service::IMessage => "chargement-imessage",
            Service::Slack => "chargement-slack",
            Service::GroupMe => "chargement-groupme",
            Service::Irc => "chargement-irc",
            Service::Matrix => "chargement-matrix",
            Service::Mastodon => "chargement-mastodon",
            Service::Xmpp => "chargement-xmpp",
            Service::Zulip => "chargement-zulip",
            Service::Claude => "chargement-claude",
        }
    }
}

/// The Jasette server to use, if any: in « serveur » mode (this
/// machine is one) as in « client » mode, the interface goes through it.
fn serveur_actif(r: &Reglages) -> Option<&pont::ConfigServeur> {
    if r.mode_serveur.is_empty() { None } else { r.serveur.as_ref() }
}

/// Where the local cache (cache.rs) comes from: this machine's bridges, or a
/// Jasette server. A cache from another source is ignored.
fn source_cache(r: &Reglages) -> String {
    match serveur_actif(r) {
        Some(cfg) => format!("serveur:{}", cfg.adresse),
        None => "local".into(),
    }
}

/// News that changes what the local cache keeps.
fn touche_cache(v: &Value) -> bool {
    matches!(
        v.get("ev").and_then(Value::as_str).unwrap_or_default(),
        "conversations" | "conversation" | "messages" | "message" | "media" | "avatar" | "deleted" | "state"
    )
}

/// A service's bridge: a process here, or this service on the Jasette server.
fn lancer_pont(r: &Reglages, svc: Service) -> Result<Pont, String> {
    pont::regler_presence(r.presence_en_ligne);
    pont::regler_notes(r.notes_contacts);
    pont::regler_stories(r.stories);
    // A service routed to an extra server (« Autres serveurs »), in every mode.
    if let Some(a) = annexes::annexe_de(&r.serveurs_annexes, svc.cle()) {
        return Ok(Pont::distant_annexe(&a.config, svc.cle()));
    }
    match serveur_actif(r) {
        Some(cfg) => Ok(Pont::distant(cfg, svc.cle())),
        None if svc == Service::GoogleMessages => Pont::lancer(),
        None => Pont::lancer_meta(svc.cle()),
    }
}

/// Services other than Google, all handled like a Meta account: the Meta
/// bridge (one copy per service) for Messenger and Instagram, one bridge each
/// (same protocol) for Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok and LinkedIn.
const SERVICES_META: [Service; 22] = [
    Service::Messenger,
    Service::Instagram,
    Service::Threads,
    Service::WhatsApp,
    Service::Signal,
    Service::X,
    Service::Telegram,
    Service::Bluesky,
    Service::Discord,
    Service::Reddit,
    Service::TikTok,
    Service::LinkedIn,
    Service::IMessage,
    Service::Slack,
    Service::GroupMe,
    Service::Irc,
    Service::Matrix,
    Service::Mastodon,
    Service::Xmpp,
    Service::Zulip,
    // After Zulip, as in the server's ordreServices (serveur/ponts.go).
    Service::Snapchat,
    // Last, as on the server.
    Service::Claude,
];

/// All services in the order chosen by the user (`ordre`, their
/// keys): those in the list first, then those not in it (a service
/// added later) in the default order (Google, then `SERVICES_META`).
/// An unknown or repeated key is ignored.
fn ordonner_services(ordre: &[String]) -> Vec<Service> {
    let defaut = || std::iter::once(Service::GoogleMessages).chain(SERVICES_META);
    let mut l: Vec<Service> = Vec::with_capacity(SERVICES_META.len() + 1);
    for cle in ordre {
        if let Some(s) = defaut().find(|s| s.cle() == cle)
            && !l.contains(&s)
        {
            l.push(s);
        }
    }
    for s in defaut() {
        if !l.contains(&s) {
            l.push(s);
        }
    }
    l
}

/// A Meta account: its bridge, its state, its login window.
struct CompteMeta {
    pont: Option<Pont>,
    etat: Etat,
    nom: Option<String>,
    /// Who is signed in, and on which server (« @moi:matrix.org »), for the
    /// services that have several; see `adresse_compte`.
    adresse: Option<String>,
    avatar: Option<PathBuf>,
    connexion: Arc<Mutex<Option<Result<Value, String>>>>,
    connexion_ouverte: bool,
    /// Optional service without a bridge (binary missing, or not offered by the
    /// Jasette server): nothing on screen, not even in Accounts.
    absent: bool,
    /// The pairing in progress (WhatsApp, Signal): the latest QR code, and the
    /// code to type on the phone (WhatsApp, « Associer avec un numéro »).
    qr: Option<qrcode::QrCode>,
    code: Option<String>,
}

/// The signed-in account with its server, from an `account` event: `address`,
/// otherwise (older server) an `id` that is itself an address: « @moi:matrix.org »,
/// « @moi@mastodon.social », « moi@jabber.org ». Other ids are only numbers.
fn adresse_compte(v: &Value) -> Option<String> {
    let champ = |k: &str| v.get(k).and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty());
    champ("address").or_else(|| champ("id").filter(|i| i.contains('@'))).map(str::to_string)
}

/// « Nom · adresse », or the address alone when it already says the name.
fn ligne_compte(nom: &str, adresse: Option<&str>) -> String {
    match adresse {
        Some(a) if a.to_lowercase().contains(&nom.to_lowercase()) => a.to_string(),
        Some(a) => format!("{nom} · {a}"),
        None => nom.to_string(),
    }
}

#[cfg(test)]
mod tests_compte {
    use super::*;

    #[test]
    fn adresse_et_ligne() {
        let a = |v: Value| adresse_compte(&v);
        assert_eq!(a(json!({"name": "Zoé", "id": "@zoe:matrix.org", "email": ""})).as_deref(), Some("@zoe:matrix.org"));
        assert_eq!(a(json!({"name": "Zoé", "id": "8", "address": "zoe@x.ca · x.zulipchat.com"})).as_deref(), Some("zoe@x.ca · x.zulipchat.com"));
        assert_eq!(a(json!({"name": "Zoé", "id": "123456"})), None);
        assert_eq!(ligne_compte("Zoé", Some("@zoe:matrix.org")), "Zoé · @zoe:matrix.org");
        assert_eq!(ligne_compte("zoe", Some("zoe@jabber.org")), "zoe@jabber.org");
        assert_eq!(ligne_compte("Zoé", None), "Zoé");
    }
}

impl CompteMeta {
    fn lancer(s: Service, r: &Reglages) -> Self {
        let pont = lancer_pont(r, s).map_err(|e| eprintln!("jasette : {e}")).ok();
        Self {
            absent: s.facultatif() && pont.is_none(),
            pont,
            etat: Etat::Demarrage,
            nom: None,
            adresse: None,
            avatar: None,
            connexion: Arc::new(Mutex::new(None)),
            connexion_ouverte: false,
            qr: None,
            code: None,
        }
    }

    /// Restarts the bridge (mode change: here, or through the server).
    fn relancer(&mut self, s: Service, r: &Reglages) {
        // The old one stops first: two bridges on the same session would steal it from each other.
        self.pont = None;
        let neuf = Self::lancer(s, r);
        self.pont = neuf.pont;
        self.absent = neuf.absent;
        self.etat = Etat::Demarrage;
        self.nom = None;
        self.adresse = None;
        self.qr = None;
        self.code = None;
    }

    /// Is the service really connected (not just pairing)?
    fn connecte(&self) -> bool {
        self.etat.associe()
    }

    /// Does this account count as connected on screen (sidebar,
    /// errors)? Messenger and Instagram: as soon as the cookies are sent.
    /// WhatsApp, Signal and X: only once paired (a displayed QR
    /// isn't an account yet).
    fn deja_connu(&self, s: Service) -> bool {
        if s.facultatif() { self.connecte() } else { self.associe() }
    }

    fn associe(&self) -> bool {
        !matches!(self.etat, Etat::NonAssocie | Etat::Demarrage)
    }
}

/// The services' official icons (Play Store), in the executable.
///
/// GPUI scales a large image down poorly: each display size takes the
/// already-reduced version (Lanczos) just above its actual on-screen
/// size (×2 on a HiDPI screen).
fn image_service(s: Service, taille: f32) -> Arc<gpui::Image> {
    macro_rules! variantes {
        ($nom:literal) => {
            [
                (40., include_bytes!(concat!("../assets/services/", $nom, "-40.png")).as_slice()),
                (64., include_bytes!(concat!("../assets/services/", $nom, "-64.png")).as_slice()),
                (96., include_bytes!(concat!("../assets/services/", $nom, "-96.png")).as_slice()),
                (128., include_bytes!(concat!("../assets/services/", $nom, "-128.png")).as_slice()),
            ]
        };
    }
    static CACHE: std::sync::OnceLock<Mutex<HashMap<(u8, usize), Arc<gpui::Image>>>> = std::sync::OnceLock::new();
    let (cle, liste) = match s {
        Service::GoogleMessages => (0u8, variantes!("google-messages")),
        Service::Messenger => (1u8, variantes!("messenger")),
        Service::Instagram => (2u8, variantes!("instagram")),
        // EGA, Live and Sirène: the mark in pixels, white on black.
        Service::Threads if th().ega || retro::retro() => (37u8, variantes!("threads-ega")),
        Service::Threads => (36u8, variantes!("threads")),
        Service::WhatsApp => (3u8, variantes!("whatsapp")),
        Service::Signal => (4u8, variantes!("signal")),
        Service::Telegram => (6u8, variantes!("telegram")),
        Service::Bluesky => (7u8, variantes!("bluesky")),
        // EGA, Live and Sirène: the gamepad in pixels, in EGA colors.
        Service::Discord if th().ega || retro::retro() => (9u8, variantes!("discord-ega")),
        Service::Discord => (8u8, variantes!("discord")),
        // EGA, Live and Sirène: Snoo in pixels, EGA light red.
        Service::Reddit if th().ega || retro::retro() => (11u8, variantes!("reddit-ega")),
        Service::Reddit => (10u8, variantes!("reddit")),
        // EGA, Live and Sirène: the note in pixels, in EGA colors.
        Service::TikTok if th().ega || retro::retro() => (35u8, variantes!("tiktok-ega")),
        Service::TikTok => (34u8, variantes!("tiktok")),
        // EGA, Live and Sirène: « in » in pixels, EGA light blue.
        Service::LinkedIn if th().ega || retro::retro() => (13u8, variantes!("linkedin-ega")),
        Service::LinkedIn => (12u8, variantes!("linkedin")),
        // EGA, Live and Sirène: the ghost in pixels on EGA yellow.
        Service::Snapchat if th().ega || retro::retro() => (31u8, variantes!("snapchat-ega")),
        Service::Snapchat => (30u8, variantes!("snapchat")),
        // EGA, Live and Sirène: the bubble in pixels, EGA green.
        Service::IMessage if th().ega || retro::retro() => (15u8, variantes!("imessage-ega")),
        Service::IMessage => (14u8, variantes!("imessage")),
        // EGA, Live and Sirène: the spark in pixels on EGA brown.
        Service::Claude if th().ega || retro::retro() => (33u8, variantes!("claude-ega")),
        Service::Claude => (32u8, variantes!("claude")),
        // EGA, Live and Sirène: each glyph in pixels, in EGA colors.
        Service::Slack if th().ega || retro::retro() => (17u8, variantes!("slack-ega")),
        Service::Slack => (16u8, variantes!("slack")),
        Service::GroupMe if th().ega || retro::retro() => (19u8, variantes!("groupme-ega")),
        Service::GroupMe => (18u8, variantes!("groupme")),
        Service::Irc if th().ega || retro::retro() => (21u8, variantes!("irc-ega")),
        Service::Irc => (20u8, variantes!("irc")),
        Service::Matrix if th().ega || retro::retro() => (23u8, variantes!("matrix-ega")),
        Service::Matrix => (22u8, variantes!("matrix")),
        Service::Mastodon if th().ega || retro::retro() => (25u8, variantes!("mastodon-ega")),
        Service::Mastodon => (24u8, variantes!("mastodon")),
        Service::Xmpp if th().ega || retro::retro() => (27u8, variantes!("xmpp-ega")),
        Service::Xmpp => (26u8, variantes!("xmpp")),
        Service::Zulip if th().ega || retro::retro() => (29u8, variantes!("zulip-ega")),
        Service::Zulip => (28u8, variantes!("zulip")),
        Service::X => return image_service_svg(s, taille),
    };
    let voulu = taille * 2.;
    let i = liste.iter().position(|(t, _)| *t >= voulu).unwrap_or(liste.len() - 1);
    let mut cache = CACHE.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
    cache
        .entry((cle, i))
        .or_insert_with(|| Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Png, liste[i].1.to_vec())))
        .clone()
}

/// The X logo: a simple SVG drawn for Jasette.
/// GPUI draws an SVG at its own size (×2): each display size therefore has
/// its own copy, with `width` and `height` at that size. X is black, white
/// in the dark theme (its color is replaced in the SVG text).
fn image_service_svg(s: Service, taille: f32) -> Arc<gpui::Image> {
    static CACHE: std::sync::OnceLock<Mutex<HashMap<(u8, u32, bool), Arc<gpui::Image>>>> = std::sync::OnceLock::new();
    let (cle, source) = match s {
        _ => (2u8, include_str!("../assets/services/x.svg")),
    };
    // The black X square keeps its colors in all themes.
    let blanc = false;
    let cote = taille.ceil().max(1.) as u32;
    let mut cache = CACHE.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
    cache
        .entry((cle, cote, blanc))
        .or_insert_with(|| {
            let mut texte = source.replacen("<svg ", &format!("<svg width=\"{cote}\" height=\"{cote}\" "), 1);
            if blanc {
                texte = texte.replace("#000000", "#ffffff");
            }
            Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Svg, texte.into_bytes()))
        })
        .clone()
}

/// A service tile: its official icon on a rounded white square,
/// as in the Play Store. The image is rounded too: GPUI doesn't
/// clip children to their parent's corners.
/// A stacked row's logos: the newest service whole on the right, the
/// others behind it towards the left (newest closest), each showing a part.
fn logos_empiles(principal: Service, autres: &[Service], taille: f32) -> AnyElement {
    if autres.is_empty() {
        return logo(principal, taille).into_any_element();
    }
    // At most 5 logos in all, tight enough to leave the online dot (bottom
    // left of the avatar) uncovered.
    let autres = &autres[..autres.len().min(4)];
    let decalage = (taille * 0.22).round();
    // The others are not shown: behind the active service's logo, a fake
    // stack of plain cards, one per other service, alternating dark (the
    // ring) and light (the card) edges towards the left.
    let n = autres.len();
    let r = px(taille * 0.3);
    let mut pile = div().relative().w(px(taille + n as f32 * decalage)).h(px(taille));
    for i in (0..n).rev() {
        pile = pile.child(
            div()
                .absolute()
                .top(px(0.))
                .right(px((i as f32 + 1.) * decalage))
                .size(px(taille))
                .rounded(r)
                .bg(ton(c(0xd1d1d6), c(0x8e8e93)))
                .border_2()
                .border_color(th().liste),
        );
    }
    pile.child(div().absolute().top(px(0.)).right(px(0.)).child(logo(principal, taille))).into_any_element()
}

fn logo(s: Service, taille: f32) -> Div {
    logo_image(image_service(s, taille), taille, false)
}

/// The logo of a service hidden from the inbox (`gris`): desaturated, at
/// 40 % opacity; in EGA, gray and opaque, on the dark gray fill.
fn logo_gris(s: Service, taille: f32, gris: bool) -> Div {
    logo_image(image_service(s, taille), taille, gris)
}

/// Another assistant than Claude writing through the Claude bridge (`y:`),
/// in its own conversation (src/ia.rs): that row wears its mark. The Claude
/// conversation stays Claude (its service logo, EGA included).
fn ia_autre(id: &str) -> Option<ia::Ia> {
    ia::Ia::de_conv(id).filter(|i| *i != ia::Ia::Claude)
}

/// The name shown for a conversation's service.
fn nom_service_id(id: &str) -> &'static str {
    match ia_autre(id) {
        Some(i) => i.nom(),
        None => service_de(id).nom(),
    }
}

/// The service badge of a conversation: its assistant's mark on `y:…`.
fn logo_de(id: &str, taille: f32) -> Div {
    match ia_autre(id) {
        Some(i) => logo_image(i.image(taille), taille, false),
        None => logo(service_de(id), taille),
    }
}

/// The service bar's tile. The bridge of the assistants shows the one in use.
fn logo_tuile(svc: Service, taille: f32, gris: bool) -> Div {
    if svc == Service::Claude { logo_image(ia::en_usage().image(taille), taille, gris) } else { logo_gris(svc, taille, gris) }
}

/// The name of that tile.
fn nom_tuile(svc: Service) -> &'static str {
    if svc == Service::Claude { ia::en_usage().nom() } else { svc.nom() }
}

/// An assistant's mark as its conversation's profile.
fn avatar_ia(i: ia::Ia, taille: f32) -> AnyElement {
    let r = if retro::retro() { taille * 0.11 } else { taille };
    div()
        .flex_none()
        .size(px(taille))
        .rounded(rayon(r))
        .overflow_hidden()
        .child(img(i.image(taille)).size_full().rounded(rayon(r)).object_fit(ObjectFit::Contain))
        .into_any_element()
}

fn logo_image(image: Arc<gpui::Image>, taille: f32, gris: bool) -> Div {
    let rayon = px(taille * 0.3);
    // EGA: no transparency; an EGA gray square, the desaturated logo inset in the center.
    if gris && th().ega {
        return div()
            .flex_none()
            .size(px(taille))
            .bg(c(EGA_GRIS))
            .border_1()
            .border_color(c(EGA_GRIS_CLAIR))
            .flex()
            .items_center()
            .justify_center()
            .child(img(image).size(px((taille * 0.6).round())).object_fit(ObjectFit::Contain).grayscale(true));
    }
    div()
        .flex_none()
        .size(px(taille))
        .rounded(rayon)
        // Dark, as on Android: the logo alone, without white background or rule;
        // as a badge on an avatar (small size), a dark ring sets it apart.
        .when(th().sombre && taille <= 20., |d| d.border_2().border_color(th().liste))
        .when(!th().sombre, |d| {
            d.bg(blanc(1.)).border_1().border_color(ton(rgba(0x0000001a).into(), hsla(0., 0., 0., 0.)))
        })
        .when(gris, |d| d.opacity(0.4))
        .child(img(image).size_full().rounded(rayon).object_fit(ObjectFit::Contain).grayscale(gris))
}

// ---- The data ----

#[derive(Clone, Debug, Deserialize, Serialize)]
struct Conv {
    id: String,
    name: String,
    #[serde(default)]
    preview: String,
    #[serde(default)]
    from_me: bool,
    #[serde(default)]
    time: i64,
    #[serde(default)]
    unread: bool,
    #[serde(default)]
    group: bool,
    #[serde(default)]
    rcs: bool,
    #[serde(default)]
    color: String,
    #[serde(default)]
    members: Vec<String>,
    #[serde(default)]
    read_only: bool,
    #[serde(default)]
    archived: bool,
    /// The other person's number (Google, one-to-one conversation): for calling.
    #[serde(default)]
    number: String,
    /// Messenger: end-to-end encrypted conversation.
    #[serde(default)]
    e2ee: bool,
    /// A large space (Discord server channel, Telegram channel or
    /// supergroup, WhatsApp community…): it lives in the Groups tab
    /// (PROTOCOLE.md §5.13).
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    large: bool,
    /// Its kind: "server", "channel", "supergroup", "community"…
    #[serde(default, skip_serializing_if = "String::is_empty")]
    kind: String,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    announce: bool,
    /// The space containing it (Discord server « g<guilde> », WhatsApp
    /// community), without service prefix, and its name.
    /// Which of my accounts it belongs to, where a service has several.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    account: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    parent: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    parent_name: String,
    /// A Discord channel's category, its position, and the channel's.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    section: String,
    #[serde(default)]
    section_order: i64,
    #[serde(default)]
    order: i64,
    /// Unread messages that mention me (service's count).
    #[serde(default)]
    mentions: u32,
    /// A message request not yet accepted (Reddit): « Accepter » or
    /// « Ignorer » above the field; replying accepts it too.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    request: bool,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(from = "PieceBrute")]
struct Piece {
    media_id: String,
    /// The decryption key, in base64, sent back as is to the bridge
    /// (`null` for Reddit: empty).
    #[serde(default, deserialize_with = "chaine_ou_nul")]
    key: String,
    /// Made regular when read (`mime_regulier`, after `name`).
    #[serde(default)]
    mime: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    size: i64,
    #[serde(default)]
    w: i64,
    #[serde(default)]
    h: i64,
}

#[derive(Deserialize)]
struct PieceBrute {
    media_id: String,
    /// The decryption key, in base64, sent back as is to the bridge
    /// (`null` for Reddit: empty).
    #[serde(default, deserialize_with = "chaine_ou_nul")]
    key: String,
    /// Made regular when read (`mime_regulier`, after `name`).
    #[serde(default)]
    mime: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    size: i64,
    #[serde(default)]
    w: i64,
    #[serde(default)]
    h: i64,
}

impl From<PieceBrute> for Piece {
    fn from(b: PieceBrute) -> Self {
        Piece {
            mime: mime_regulier(&b.mime, &b.name),
            media_id: b.media_id,
            key: b.key,
            name: b.name,
            size: b.size,
            w: b.w,
            h: b.h,
        }
    }
}

/// An attachment's type as the app expects it: an iPhone's MMS can say
/// « image/JPG » or nothing useful (application/octet-stream) for an
/// « IMG_0001.JPG »; as is, the photo would show as a file. Same as the
/// bridge's (pont/mime.go).
fn mime_regulier(mime: &str, nom: &str) -> String {
    let m = mime.split(';').next().unwrap_or("").trim().to_ascii_lowercase();
    match m.as_str() {
        "image/jpg" | "image/pjpeg" => "image/jpeg".into(),
        "" | "application/octet-stream" | "binary/octet-stream" | "application/binary" => {
            let ext = nom.rsplit_once('.').map(|(_, e)| e.to_ascii_lowercase()).unwrap_or_default();
            let t = match ext.as_str() {
                "jpg" | "jpeg" => "image/jpeg",
                "png" => "image/png",
                "gif" => "image/gif",
                "webp" => "image/webp",
                "heic" => "image/heic",
                "heif" => "image/heif",
                "bmp" => "image/bmp",
                "mp4" | "m4v" => "video/mp4",
                "mov" => "video/quicktime",
                "3gp" => "video/3gpp",
                _ => return m,
            };
            t.into()
        }
        _ => m,
    }
}


impl Piece {
    fn est_image(&self) -> bool {
        self.mime.starts_with("image/")
    }
    /// A video: shown like a photo (its first frame, ▶), opened in the system player.
    fn est_video(&self) -> bool {
        self.mime.starts_with("video/")
    }
    /// A voice message or a sound file, played in the thread (`lecteur_vocal`):
    /// an `audio/…` type, or an Ogg file (`application/ogg`), or, when the type
    /// says nothing, a sound file's extension (`.ogg`, `.opus`, `.m4a`…).
    fn est_audio(&self) -> bool {
        let m = self.mime.trim().to_ascii_lowercase();
        if m.starts_with("audio/") || m == "application/ogg" || m == "application/x-ogg" {
            return true;
        }
        if m.starts_with("image/") || m.starts_with("video/") {
            return false;
        }
        let ext = self.name.rsplit_once('.').map(|(_, e)| e.to_ascii_lowercase()).unwrap_or_default();
        matches!(ext.as_str(), "mp3" | "m4a" | "ogg" | "oga" | "opus" | "aac" | "wav" | "amr")
    }
    /// The display size: at most 300 × 340, aspect ratio kept.
    fn cadre(&self) -> (f32, f32) {
        if self.w <= 0 || self.h <= 0 {
            return (260., 200.);
        }
        let (w, h) = (self.w as f32, self.h as f32);
        let k = (300. / w).min(340. / h).min(1.);
        ((w * k).max(80.), (h * k).max(60.))
    }
}

#[derive(Clone, Debug, Deserialize, Serialize)]
struct Msg {
    id: String,
    conv: String,
    #[serde(default)]
    text: String,
    #[serde(default)]
    media: String,
    #[serde(default)]
    from_me: bool,
    #[serde(default)]
    sender: String,
    #[serde(default)]
    time: i64,
    #[serde(default)]
    status: String,
    #[serde(default)]
    kind: String,
    #[serde(default)]
    tmp_id: String,
    #[serde(default)]
    attachments: Vec<Piece>,
    /// The reactions: one per person (emoji, who, me?).
    #[serde(default)]
    reactions: Vec<Reaction>,
    /// Groups: who has read this message (if the bridge knows).
    #[serde(default)]
    read_by: Vec<String>,
    /// The link preview provided by the service (PROTOCOLE.md, §5.9).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    link_preview: Option<apercu::Apercu>,
    /// Mentions me, or replies to one of my messages (§5.13): an « @ »
    /// badge in the Groups tab.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    mentions_me: bool,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    reply_to_me: bool,
    /// The author's id at the service (without prefix): their photo arrives via
    /// `sender_avatar` (§5.13).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    sender_id: String,
    /// A known service message (« deleted »…, PROTOCOLE.md §5.14): its
    /// text comes from src/ponts_langue.rs rather than from `text`.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    system: String,
    /// Edited after sending (`edited`, pont-irc/SALONS.md §7): « (modifié) ».
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    edited: bool,
}

impl Msg {
    /// The text, in French (that of the `system` field if known).
    fn texte_fr(&self) -> &str {
        ponts_langue::francais(&self.text, &self.system)
    }

    /// The text shown: translated (src/ponts_langue.rs) if it comes from a bridge.
    fn texte_affiche(&self) -> Cow<'_, str> {
        ponts_langue::affiche(self.texte_fr(), self.kind == "admin")
    }

    /// The preview text for this message, in French like the bridges'
    /// (src/resume.rs): its text, otherwise what its attachments are.
    fn apercu_canonique(&self) -> String {
        let pieces: Vec<(&str, &str)> = self.attachments.iter().map(|p| (p.mime.as_str(), p.name.as_str())).collect();
        resume::canonique(self.texte_fr(), &pieces, &self.media, service_de(&self.conv) == Service::Snapchat)
    }

    /// A copy with the text shown, if it differs.
    fn traduit(&self) -> Option<Msg> {
        match self.texte_affiche() {
            Cow::Borrowed(t) if t == self.text => None,
            t => Some(Msg { text: t.into_owned(), system: String::new(), ..self.clone() }),
        }
    }
}

#[derive(Clone, Debug, Deserialize, Serialize)]
struct Reaction {
    #[serde(default)]
    emoji: String,
    #[serde(default)]
    sender: String,
    #[serde(default)]
    from_me: bool,
}

/// A message found by the global search (ids prefixed as everywhere).
#[derive(Clone, Debug)]
struct Trouve {
    conv: String,
    id: String,
    text: String,
    sender: String,
    time: i64,
    from_me: bool,
}

/// The six quick reactions.
const REACTIONS_RAPIDES: [&str; 6] = ["❤️", "😂", "😮", "😢", "😡", "👍"];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Etat {
    Demarrage,
    NonAssocie,
    Association,
    Connexion,
    Pret,
    TelephoneHorsLigne,
    Reconnexion,
}

impl Etat {
    fn texte(self) -> &'static str {
        match self {
            Etat::Demarrage => "Démarrage",
            Etat::NonAssocie => "Non connecté",
            Etat::Association => "Association",
            Etat::Connexion => "Connexion…",
            Etat::Pret => "Connecté",
            Etat::TelephoneHorsLigne => "Téléphone hors ligne",
            Etat::Reconnexion => "Reconnexion…",
        }
    }
    fn couleur(self) -> u32 {
        match self {
            Etat::Pret => SUCCES,
            Etat::TelephoneHorsLigne | Etat::NonAssocie => DANGER,
            _ => AVERTI,
        }
    }
    fn associe(self) -> bool {
        matches!(self, Etat::Connexion | Etat::Pret | Etat::TelephoneHorsLigne | Etat::Reconnexion)
    }
}

/// The summary of service status at the top of Accounts (client mode).
#[derive(Clone, PartialEq)]
enum Resume {
    /// The Jasette server no longer responds (for 10 s).
    Injoignable,
    /// A service has been (re)connecting for less than 30 s: nothing alarming yet.
    Verification,
    ToutVaBien,
    /// The services in trouble, in sidebar order.
    Soucis(Vec<(Service, Souci)>),
}

#[derive(Clone, Copy, PartialEq)]
enum Souci {
    /// Seen connected, now unpaired (or phone offline for 30 s).
    NonConnecte,
    /// Connecting or reconnecting for more than 30 s.
    Reconnexion,
    /// This service's bridge has stopped.
    PontArrete,
}

impl Souci {
    fn texte(self, svc: Service) -> String {
        match self {
            Souci::NonConnecte => t("Votre %s ne semble pas connecté.").replace("%s", svc.court()),
            Souci::Reconnexion => t("%s se reconnecte…").replace("%s", svc.court()),
            Souci::PontArrete => t("%s : pont arrêté.").replace("%s", svc.court()),
        }
    }
    fn couleur(self) -> Hsla {
        match self {
            Souci::Reconnexion => th().averti,
            Souci::NonConnecte | Souci::PontArrete => th().danger,
        }
    }
}

/// What the list shows.
#[derive(Clone, Copy, PartialEq, Eq)]
enum Vue {
    Tout,
    Favoris,
    /// The Groups tab: the large spaces (PROTOCOLE.md §5.13).
    Groupes,
    Archives,
    /// The Private List (src/prive.rs), opened with the code.
    Privees,
    /// The Spam folder (src/spam.rs), opened from Settings > Spam.
    Spam,
    Service(Service),
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Section {
    Comptes,
    Serveur,
    Notifications,
    /// The conversation sounds (src/sons.rs).
    Sons,
    Apparence,
    Langue,
    APropos,
    /// The Private List (src/prive.rs).
    Prive,
    /// The Spam folder (src/spam.rs).
    Spam,
    /// The trash (src/poubelle.rs).
    Poubelle,
    /// The « Moi » (Me) screen: « Quoi de neuf ? », the avatar (src/notes.rs).
    Moi,
    /// Settings > Quoi de neuf (src/notes.rs).
    QuoiDeNeuf,
}

/// The settings kept between launches.
#[derive(Clone, Serialize, Deserialize)]
struct Reglages {
    #[serde(default = "vrai")]
    notifications: bool,
    #[serde(default = "vrai")]
    apercu: bool,
    #[serde(default)]
    email: Option<String>,
    #[serde(default)]
    emojis_recents: Vec<String>,
    /// Where my avatar comes from: "initiale", "google", "messenger" or "fichier".
    #[serde(default)]
    avatar_source: String,
    #[serde(default)]
    avatar_fichier: Option<PathBuf>,
    /// "fr" (or empty) or "en".
    #[serde(default)]
    langue: String,
    /// The « Head »: the avatar grid at the top of the list (ids, prefixed for
    /// Messenger), in order of addition. Stored under the old name « favoris ».
    /// Jasette server: "" (everything on this device), "serveur" (this machine
    /// runs jasette-serveur) or "client" (a server elsewhere).
    #[serde(default)]
    mode_serveur: String,
    /// The paired server (address, pinned fingerprint, token: secret).
    #[serde(default)]
    serveur: Option<pont::ConfigServeur>,
    /// « Autres serveurs »: extra Jasette servers, each serving some services (src/annexes.rs).
    #[serde(default)]
    serveurs_annexes: Vec<annexes::ServeurAnnexe>,
    /// The app icon: « sombre » (default) or « blanche ».
    #[serde(default)]
    icone: String,
    #[serde(default, rename = "favoris")]
    head: Vec<String>,
    /// The favorites: the star view, in the rail.
    #[serde(default)]
    etoiles: Vec<String>,
    /// The conversations pinned at the top of the list, in pinning order.
    #[serde(default)]
    epingles: Vec<String>,
    /// Jasette's own archives (Messenger, Instagram, Signal, X; never
    /// Google or WhatsApp, which archive themselves), in archiving order.
    #[serde(default)]
    archives: Vec<String>,
    /// The time (ms) each id entered `archives`, kept on this
    /// device only: a newer received message brings it back to the Inbox.
    #[serde(default)]
    archives_depuis: HashMap<String, i64>,
    /// The Private List: hidden everywhere except in the Private view (mark
    /// `privees`, shared by the server). The code is in prive.json.
    #[serde(default)]
    privees: Vec<String>,
    /// The collapsed sections of the Groups tab (service names), on this
    /// device only.
    #[serde(default)]
    groupes_replies: Vec<String>,
    /// The Mood of each conversation (id → name in `mood::MOODS`): kept
    /// here, and shared by the Jasette server if there is one (mark `moods`).
    #[serde(default)]
    moods: std::collections::BTreeMap<String, String>,
    /// The quick emoji of each conversation (id → emoji), sent with one click
    /// by the button to the right of the input: kept here, and shared by the
    /// Jasette server if there is one (mark `emojis`). None by default.
    #[serde(default)]
    emojis: std::collections::BTreeMap<String, String>,
    /// The manual correction of automatic grouping (id → "codes",
    /// "promos", "rdv", "argent", "avis" or "aucun", src/groupes_auto.rs): kept here, and
    /// shared by the Jasette server if there is one (mark `groupes_auto`).
    #[serde(default)]
    groupes_auto: std::collections::BTreeMap<String, String>,
    /// « Regrouper automatiquement » (group automatically): the groups active on this device
    /// (keys "codes", "promos", "rdv", "argent", "avis"). None by default.
    #[serde(default)]
    groupes_actifs: Vec<String>,
    /// Appointments and Money were split out of Notices (2026-11): a device where
    /// Notices was checked gets them checked once (`maj_groupes_scindes`).
    #[serde(default)]
    groupes_scindes: bool,
    /// « Garder les conversations archivées hors de la boîte de réception »:
    /// a received message no longer unarchives. Kept here, and shared by the
    /// Jasette server if there is one (mark `garder_archives`). False by default.
    #[serde(default)]
    garder_archives: bool,
    /// « Cacher les conversations plus anciennes de la boîte de réception »,
    /// in days (0: show everything; steps in `CACHER_APRES_JOURS`). Kept
    /// here, and shared by the Jasette server if there is one (mark
    /// `cacher_apres_jours`). Only the display filters ([`trop_ancienne`]).
    #[serde(default)]
    cacher_apres_jours: u32,
    /// « Afficher qui est en ligne » (show who's online): green dot on active contacts,
    /// « Actif il y a 12 min » (PROTOCOLE.md §5.10). Kept here, and shared
    /// by the Jasette server if there is one (mark `presence_en_ligne`).
    /// True by default.
    #[serde(default = "vrai")]
    presence_en_ligne: bool,
    /// The conversation sound set (src/sons.rs): "bois", "verre" or
    /// "aucun"; empty means "bulle". Shared by the Jasette server if there is one
    /// (mark `sons_conversation`).
    #[serde(default)]
    sons_conversation: String,
    /// The sound volume, a step of `sons::CRANS_VOLUME` (in %, 100 by
    /// default; 0: muted, the set stays). Specific to this device, never synced.
    #[serde(default = "sons::volume_defaut")]
    volume_sons: u32,
    /// « Quoi de neuf ? » (src/notes.rs, PROTOCOLE.md §5.12): contacts' Instagram
    /// notes above their avatar in the Head (mark
    /// `notes_contacts`, true by default).
    #[serde(default = "vrai")]
    notes_contacts: bool,
    /// The device that publishes the music being played (mark `notes_musique`);
    /// empty: none.
    #[serde(default)]
    notes_musique: String,
    /// What the music note says: "genre", "titre"; empty means "artiste"
    /// (mark `notes_musique_format`).
    #[serde(default)]
    notes_musique_format: String,
    /// The services to publish to; empty: « Tout » (mark `notes_services`).
    #[serde(default)]
    notes_services: Vec<String>,
    /// The person profile: conversations linked by hand
    /// (mark `personnes`) and the « Pas la même personne » refusals (mark
    /// `personnes_refus`). Shared by the Jasette server if there is one.
    #[serde(default)]
    personnes: Vec<pont::Personne>,
    #[serde(default)]
    personnes_refus: Vec<(String, String)>,
    /// The name and photo chosen by hand in the profile (mark `contacts_perso`).
    #[serde(default)]
    contacts_perso: std::collections::BTreeMap<String, pont::ContactPerso>,
    /// « Afficher les stories Facebook et Instagram » (mark `stories`, false
    /// by default, src/stories.rs).
    #[serde(default)]
    stories: bool,
    /// The stories opened from Jasette (mark `stories_ouvertes`).
    #[serde(default)]
    stories_ouvertes: std::collections::BTreeMap<String, i64>,
    /// Per-conversation mute (src/sourdine.rs): id → expiry (ms),
    /// 0 = until turned back on. Kept here, and shared by the Jasette
    /// server if there is one (mark `sourdine`).
    #[serde(default)]
    sourdine: std::collections::BTreeMap<String, i64>,
    /// The conversations marked as spam (src/spam.rs): id → time (ms)
    /// of marking. Kept here, and shared by the Jasette server if there
    /// is one (mark `spam`).
    #[serde(default)]
    spam: std::collections::BTreeMap<String, i64>,
    /// The trash (src/poubelle.rs): id → time (ms). Positive: « Effacer »,
    /// listed in Réglages > Poubelle; negative: emptied, hidden for good.
    /// Kept here, and shared by the Jasette server if there is one (mark `poubelle`).
    #[serde(default)]
    poubelle: std::collections::BTreeMap<String, i64>,
    /// The Instagram notes audience: 0 mutual followers, 1 close friends.
    /// Specific to this device.
    #[serde(default)]
    notes_audience: u8,
    /// The Head grid: its number of columns, from 3 to 6 (« 5 »); empty = 4.
    /// An old « columns x rows » value (« 8x3 ») gives its columns,
    /// clamped between 3 and 6. Specific to this device.
    #[serde(default)]
    head_grille: String,
    /// The local cache of marked conversations (Head, favorites, pinned,
    /// Jasette archives): enough to show them when their service is
    /// disconnected, not ready or absent. Specific to this device.
    #[serde(default)]
    marques_cache: HashMap<String, ConvMarquee>,
    /// The theme: "sombre" (or empty, the default) or "verre".
    #[serde(default)]
    theme: String,
    /// The glass tint (id in `TEINTES`); empty = lavender.
    #[serde(default)]
    teinte: String,
    /// Show the time of each message (the thread's (i) stays a one-off toggle).
    #[serde(default)]
    heures_messages: bool,
    /// The list's stacked_on / stacked_off button: a person's linked
    /// conversations as one row (Inbox).
    #[serde(default)]
    empiler: bool,
    /// The hosted server's key (src/heberge.rs): other pairing codes. Secret.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    cle_hebergee: Option<String>,
    /// Its address (bob1234-srv.jasette.net), kept with the key even back
    /// « Sur cet appareil »: « Me rebrancher » pairs again with them.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    adresse_hebergee: Option<String>,
    /// The size of message text, relative to normal text (1 = normal).
    #[serde(default = "un")]
    taille_messages: f32,
    /// « Liste des conversations plus grosse » (bigger conversation list): names, previews, times and
    /// Head titles one and a half points bigger.
    #[serde(default)]
    liste_grosse: bool,
    /// « Pastille sur l'onglet Canaux » (badge on the Channels tab): the number of unread spaces (red
    /// on a mention) on the rail's Channels icon. Specific to this device.
    #[serde(default = "vrai")]
    pastille_canaux: bool,
    /// « Pastille sur l'onglet Archives » (badge on the Archives tab): the number of unread archived
    /// conversations on the rail's Archives icon. Specific to this device.
    #[serde(default = "vrai")]
    pastille_archives: bool,
    /// « Aperçus des liens » (link previews): Jasette fetches the preview of an address (through
    /// the Jasette server, otherwise by itself). The service's own stay displayed.
    #[serde(default = "vrai")]
    apercus_liens: bool,
    /// The hidden services (their keys: « google », « messenger »…): their
    /// conversations leave the inbox, the Head, favorites and
    /// archives, without any mark being removed (a display
    /// filter). The service view and search still show them;
    /// notifications continue. Specific to this device, never synced.
    #[serde(default)]
    services_caches: Vec<String>,
    /// The service order chosen in « Dans la boîte de réception » (their
    /// keys), applied wherever services are listed (see
    /// `ordonner_services`). Empty: the default order. Shared by the Jasette
    /// server if there is one (mark `ordre_services`, like the favorites
    /// order); kept here otherwise. An order chosen before sharing is sent
    /// to the server if it has none yet (`SuiviMarques::recu`).
    #[serde(default)]
    ordre_services: Vec<String>,
    /// « Utiliser les photos de mes contacts » (the phone's contacts, through Google Messages).
    #[serde(default = "vrai")]
    photos_contacts: bool,
    /// « Aussi pour les autres services (par le nom) ».
    #[serde(default)]
    photos_contacts_meta: bool,
    /// Jasette server: the latest version of the marks (Head, favorites,
    /// pinned) received from the server; 0 = never synced with it.
    #[serde(default)]
    marques_version: u64,
    /// Marks changed here, not yet confirmed by the server.
    #[serde(default)]
    marques_a_envoyer: bool,
    /// The fingerprint of the server `marques_version` comes from.
    #[serde(default)]
    marques_serveur: String,
    /// Unknown fields (written by a newer version of Jasette):
    /// read back and rewritten as is, never lost.
    #[serde(flatten)]
    autres: serde_json::Map<String, Value>,
    /// The marks as last read or written by this
    /// instance (not stored): the base of the three-way merge in `garder()`.
    #[serde(skip)]
    marques_base: Option<BlocMarques>,
}

/// A marked conversation, as last seen (`marques_cache`).
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
struct ConvMarquee {
    #[serde(default)]
    nom: String,
    /// The service key (« google », « messenger »…).
    #[serde(default)]
    service: String,
    /// The copy of its avatar, in the data folder.
    #[serde(default)]
    avatar: Option<PathBuf>,
    /// The copied avatar (to recopy it only if it changes).
    #[serde(default)]
    avatar_source: Option<PathBuf>,
    #[serde(default)]
    time: i64,
    #[serde(default)]
    apercu: String,
    #[serde(default)]
    groupe: bool,
    #[serde(default)]
    color: String,
}

/// What, in the settings, concerns the marks: the three lists and
/// their sync state with the Jasette server.
#[derive(Clone, Debug, PartialEq, Eq)]
struct BlocMarques {
    copie: pont::CopieMarques,
    serveur: String,
}

fn vrai() -> bool {
    true
}

fn un() -> f32 {
    1.
}

/// The steps of the « Cacher les conversations plus anciennes de la boîte
/// de réception » slider, in days: show everything, 7, 15, 30, 60, 90 days, 6 months, 1 year.
const CACHER_APRES_JOURS: [u32; 8] = [0, 7, 15, 30, 60, 90, 182, 365];

/// The name of a `CACHER_APRES_JOURS` step (« Tout afficher », « 7 jours », « 6 mois »…).
fn nom_cacher_apres(jours: u32) -> String {
    match jours {
        0 => t("Tout afficher").into(),
        182 => t("6 mois").into(),
        365 => t("1 an").into(),
        j => format!("{j} {}", t("jours")),
    }
}

/// True if a conversation is too old for the inbox:
/// its last message is older than `jours` (0: show everything). A
/// pinned or unread one always stays visible; so does an unknown time (0).
fn trop_ancienne(conv: &Conv, jours: u32, epinglee: bool, maintenant_ms: i64) -> bool {
    jours > 0 && !epinglee && !conv.unread && conv.time > 0 && maintenant_ms - conv.time > i64::from(jours) * 86_400_000
}

/// The steps of the « Grosseur du texte des messages » dimmer.
const TAILLES_MESSAGES: [f32; 8] = [0.85, 0.92, 1.0, 1.1, 1.2, 1.32, 1.45, 1.6];

impl Default for Reglages {
    fn default() -> Self {
        Self {
            notifications: true,
            apercu: true,
            email: None,
            emojis_recents: Vec::new(),
            avatar_source: String::new(),
            avatar_fichier: None,
            theme: String::new(),
            teinte: String::new(),
            langue: String::new(),
            head: Vec::new(),
            icone: String::new(),
            mode_serveur: String::new(),
            serveur: None,
            serveurs_annexes: Vec::new(),
            etoiles: Vec::new(),
            epingles: Vec::new(),
            archives: Vec::new(),
            archives_depuis: HashMap::new(),
            privees: Vec::new(),
            groupes_replies: Vec::new(),
            moods: Default::default(),
            emojis: Default::default(),
            groupes_auto: Default::default(),
            groupes_actifs: Vec::new(),
            groupes_scindes: true,
            garder_archives: false,
            cacher_apres_jours: 0,
            presence_en_ligne: true,
            sons_conversation: String::new(),
            volume_sons: sons::volume_defaut(),
            notes_contacts: true,
            notes_musique: String::new(),
            notes_musique_format: String::new(),
            notes_services: Vec::new(),
            personnes: Vec::new(),
            personnes_refus: Vec::new(),
            contacts_perso: Default::default(),
            stories: false,
            stories_ouvertes: Default::default(),
            sourdine: Default::default(),
            spam: Default::default(),
            poubelle: Default::default(),
            notes_audience: 0,
            head_grille: String::new(),
            marques_cache: HashMap::new(),
            heures_messages: true,
            empiler: false,
            cle_hebergee: None,
            adresse_hebergee: None,
            taille_messages: 1.,
            liste_grosse: false,
            pastille_canaux: true,
            pastille_archives: true,
            apercus_liens: true,
            services_caches: Vec::new(),
            ordre_services: Vec::new(),
            photos_contacts: true,
            photos_contacts_meta: false,
            marques_version: 0,
            marques_a_envoyer: false,
            marques_serveur: String::new(),
            autres: serde_json::Map::new(),
            marques_base: None,
        }
    }
}

fn dossier_donnees() -> PathBuf {
    if let Some(d) = std::env::var_os("JASETTE_DATA") {
        return PathBuf::from(d);
    }
    let base = std::env::var_os("XDG_DATA_HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from(std::env::var_os("HOME").unwrap_or_default()).join(".local/share"));
    base.join("jasette")
}

/// Downloaded photos and voice messages: like the bridge (see `pont.rs`).
fn dossier_medias() -> PathBuf {
    if let Some(d) = std::env::var_os("JASETTE_MEDIA") {
        return PathBuf::from(d);
    }
    let projet = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache");
    if projet.is_dir() { projet.join("media") } else { dossier_donnees().join("media") }
}

impl Reglages {
    /// Reads reglages.json. If damaged: field by field (what can be read
    /// is kept), the rest taken from reglages.json.bak, and the damaged file
    /// copied to reglages.json.illisible. Never a silent return to the
    /// defaults when something can still be read.
    fn charger() -> Self {
        let dir = dossier_donnees();
        let chemin = dir.join("reglages.json");
        let bak = dir.join("reglages.json.bak");
        let mut r = match std::fs::read_to_string(&chemin) {
            Ok(texte) => match serde_json::from_str::<Reglages>(&texte) {
                Ok(r) => r,
                Err(e) => {
                    eprintln!("jasette : reglages.json illisible ({e}) : lecture champ par champ, puis la copie .bak");
                    let _ = std::fs::write(dir.join("reglages.json.illisible"), &texte);
                    Self::reparer(&texte, &bak)
                }
            },
            // No reglages.json, but a copy: we take it back.
            Err(_) => Self::lire_fichier(&bak).unwrap_or_default(),
        };
        r.maj_archives_depuis();
        r.maj_groupes_scindes();
        r.marques_base = Some(r.bloc());
        r
    }

    /// Appointments and Money come from Notices: where Notices was checked, they
    /// are too (only once; unchecked afterwards, they stay so).
    fn maj_groupes_scindes(&mut self) {
        if self.groupes_scindes {
            return;
        }
        if self.groupes_actifs.iter().any(|k| k == "avis") {
            for k in ["rdv", "argent"] {
                if !self.groupes_actifs.iter().any(|x| x == k) {
                    self.groupes_actifs.push(k.to_string());
                }
            }
        }
        self.groupes_scindes = true;
    }

    /// A damaged reglages.json: its readable fields, the rest taken from the .bak copy.
    fn reparer(texte: &str, bak: &std::path::Path) -> Self {
        let base = Self::lire_fichier(bak).unwrap_or_default();
        match serde_json::from_str::<Value>(texte) {
            Ok(v) => Self::champ_par_champ(base, &v),
            Err(_) => base,
        }
    }

    /// A whole settings file, or field by field if damaged;
    /// None if missing or not JSON.
    fn lire_fichier(chemin: &std::path::Path) -> Option<Self> {
        let texte = std::fs::read_to_string(chemin).ok()?;
        if let Ok(r) = serde_json::from_str::<Reglages>(&texte) {
            return Some(r);
        }
        let v = serde_json::from_str::<Value>(&texte).ok()?;
        Some(Self::champ_par_champ(Reglages::default(), &v))
    }

    /// Takes from `v` each field that reads, one by one; the others stay those of `base`.
    fn champ_par_champ(base: Reglages, v: &Value) -> Reglages {
        let Some(objet) = v.as_object() else { return base };
        let Ok(mut courant) = serde_json::to_value(&base) else { return base };
        for (cle, valeur) in objet {
            let mut essai = courant.clone();
            essai[cle.as_str()] = valeur.clone();
            if serde_json::from_value::<Reglages>(essai.clone()).is_ok() {
                courant = essai;
            } else {
                eprintln!("jasette : réglage « {cle} » illisible : ignoré");
            }
        }
        serde_json::from_value(courant).unwrap_or(base)
    }

    fn bloc(&self) -> BlocMarques {
        BlocMarques {
            copie: pont::CopieMarques {
                listes: pont::Marques {
                    head: self.head.clone(),
                    favoris: self.etoiles.clone(),
                    epingles: self.epingles.clone(),
                    archives: self.archives.clone(),
                    privees: self.privees.clone(),
                    moods: self.moods.clone(),
                    emojis: self.emojis.clone(),
                    groupes_auto: self.groupes_auto.clone(),
                    garder_archives: self.garder_archives,
                    cacher_apres_jours: self.cacher_apres_jours,
                    presence_cachee: !self.presence_en_ligne,
                    sons: self.sons_conversation.clone(),
                    notes_contacts_cachees: !self.notes_contacts,
                    notes_musique: self.notes_musique.clone(),
                    notes_musique_format: self.notes_musique_format.clone(),
                    notes_services: self.notes_services.clone(),
                    ordre_services: self.ordre_services.clone(),
                    personnes: self.personnes.clone(),
                    personnes_refus: self.personnes_refus.clone(),
                    contacts_perso: self.contacts_perso.clone(),
                    stories: self.stories,
                    stories_ouvertes: self.stories_ouvertes.clone(),
                    sourdine: self.sourdine.clone(),
                    spam: self.spam.clone(),
                    poubelle: self.poubelle.clone(),
                },
                version: self.marques_version,
                a_envoyer: self.marques_a_envoyer,
            },
            serveur: self.marques_serveur.clone(),
        }
    }

    fn poser_bloc(&mut self, b: BlocMarques) {
        self.head = b.copie.listes.head;
        self.etoiles = b.copie.listes.favoris;
        self.epingles = b.copie.listes.epingles;
        self.archives = b.copie.listes.archives;
        self.privees = b.copie.listes.privees;
        self.moods = b.copie.listes.moods;
        self.emojis = b.copie.listes.emojis;
        self.groupes_auto = b.copie.listes.groupes_auto;
        self.garder_archives = b.copie.listes.garder_archives;
        self.cacher_apres_jours = b.copie.listes.cacher_apres_jours;
        self.presence_en_ligne = !b.copie.listes.presence_cachee;
        self.sons_conversation = b.copie.listes.sons;
        self.notes_contacts = !b.copie.listes.notes_contacts_cachees;
        self.notes_musique = b.copie.listes.notes_musique;
        self.notes_musique_format = b.copie.listes.notes_musique_format;
        self.notes_services = b.copie.listes.notes_services;
        self.ordre_services = b.copie.listes.ordre_services;
        self.personnes = b.copie.listes.personnes;
        self.personnes_refus = b.copie.listes.personnes_refus;
        self.contacts_perso = b.copie.listes.contacts_perso;
        self.stories = b.copie.listes.stories;
        self.stories_ouvertes = b.copie.listes.stories_ouvertes;
        self.sourdine = b.copie.listes.sourdine;
        self.spam = b.copie.listes.spam;
        self.poubelle = b.copie.listes.poubelle;
        self.marques_version = b.copie.version;
        self.marques_a_envoyer = b.copie.a_envoyer;
        self.marques_serveur = b.serveur;
        self.maj_archives_depuis();
    }

    /// An archiving time for each archive (now, if missing),
    /// none for the others (like Android's `Marques.majDepuis`).
    fn maj_archives_depuis(&mut self) {
        let maintenant = maintenant_ms();
        let archives = &self.archives;
        self.archives_depuis.retain(|id, _| archives.contains(id));
        for id in &self.archives {
            let t = self.archives_depuis.entry(id.clone()).or_insert(0);
            if *t <= 0 {
                *t = maintenant;
            }
        }
    }

    /// Archived by Jasette: only for services that don't archive themselves.
    fn archivee_jasette(&self, id: &str) -> bool {
        !service_de(id).archive_native() && self.archives.iter().any(|x| x == id)
    }

    /// A service hidden from the inbox (see `services_caches`).
    fn service_cache(&self, s: Service) -> bool {
        self.services_caches.iter().any(|c| c == s.cle())
    }

    /// Shows or hides a service in the inbox.
    fn montrer_service(&mut self, s: Service, montre: bool) {
        self.services_caches.retain(|c| c != s.cle());
        if !montre {
            self.services_caches.push(s.cle().to_string());
        }
    }

    /// All services (Google included), in the user's order.
    fn services_ordonnes(&self) -> Vec<Service> {
        ordonner_services(&self.ordre_services)
    }

    /// Swaps two services' positions in the user's order.
    fn echanger_services(&mut self, a: Service, b: Service) {
        let mut l = self.services_ordonnes();
        if let (Some(i), Some(j)) = (l.iter().position(|s| *s == a), l.iter().position(|s| *s == b)) {
            l.swap(i, j);
            self.ordre_services = l.into_iter().map(|s| s.cle().to_string()).collect();
        }
    }

    /// The Head columns: 3 to 6, 4 by default (old « columns x rows »
    /// values keep their columns, clamped between 3 and 6).
    fn colonnes_head(&self) -> usize {
        let c = self.head_grille.split(['x', '×']).next().unwrap_or("").trim();
        c.parse::<usize>().map(|c| c.clamp(3, 6)).unwrap_or(4)
    }

    /// Three-way merge of the marks with those on disk (`disque`), which another
    /// Jasette instance may have written since we read them: if we
    /// changed nothing, theirs win (a freshly started instance,
    /// or one left on an old copy, no longer overwrites anything); if
    /// it changed nothing, ours; if both changed, the union.
    fn fusionner_marques(&mut self, disque: BlocMarques) {
        let nous = self.bloc();
        if disque == nous {
            return;
        }
        match self.marques_base.clone() {
            Some(base) if nous == base => self.poser_bloc(disque),
            Some(base) if disque == base => {}
            _ => {
                let mut b = nous.clone();
                b.copie.listes = pont::Marques::union(&nous.copie.listes, &disque.copie.listes);
                b.copie.version = nous.copie.version.min(disque.copie.version);
                b.copie.a_envoyer = true;
                eprintln!("jasette : marques changées par une autre instance : union des deux");
                self.poser_bloc(b);
            }
        }
    }

    /// Writes reglages.json (0600, by renaming a synced temporary
    /// file), after copying the old one, if readable, to
    /// reglages.json.bak. The marks first go through the three-way merge.
    fn garder(&mut self) {
        let dir = dossier_donnees();
        let _ = std::fs::create_dir_all(&dir);
        let chemin = dir.join("reglages.json");
        let ancien = std::fs::read_to_string(&chemin).ok();
        if let Some(texte) = &ancien
            && let Ok(v) = serde_json::from_str::<Value>(texte)
        {
            // Read as charger() would read it, to compare against the same base.
            let disque = serde_json::from_value::<Reglages>(v)
                .unwrap_or_else(|_| Self::reparer(texte, &dir.join("reglages.json.bak")));
            self.fusionner_marques(disque.bloc());
            // A copy of the previous version, only if it reads.
            let _ = ecrire_atomique(&dir.join("reglages.json.bak"), texte.as_bytes());
        }
        match serde_json::to_string_pretty(self) {
            Ok(s) => match ecrire_atomique(&chemin, s.as_bytes()) {
                Ok(()) => self.marques_base = Some(self.bloc()),
                Err(e) => eprintln!("jasette : reglages.json non écrit : {e}"),
            },
            Err(e) => eprintln!("jasette : réglages : {e}"),
        }
    }
}

/// Writes a whole file: a temporary file specific to this process,
/// readable by me only (the Jasette server token is in the settings),
/// synced to disk, then renamed (never half-written).
fn ecrire_atomique(chemin: &std::path::Path, donnees: &[u8]) -> std::io::Result<()> {
    use std::io::Write as _;
    let nom = chemin.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    let tmp = chemin.with_file_name(format!(".{nom}.{}.tmp", std::process::id()));
    let mut options = std::fs::OpenOptions::new();
    options.write(true).create(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    let ecrit = (|| {
        let mut f = options.open(&tmp)?;
        f.write_all(donnees)?;
        f.sync_all()
    })();
    if let Err(e) = ecrit {
        let _ = std::fs::remove_file(&tmp);
        return Err(e);
    }
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(&tmp, std::fs::Permissions::from_mode(0o600));
    }
    std::fs::rename(&tmp, chemin)?;
    if let Some(d) = chemin.parent()
        && let Ok(d) = std::fs::File::open(d)
    {
        let _ = d.sync_all();
    }
    Ok(())
}

/// A result filled by a separate thread, read by the interface loop.
type Boite<T> = Arc<Mutex<Option<T>>>;

/// A voice message playing: ffplay without a window, started at `depuis` seconds.
struct Lecture {
    media_id: String,
    enfant: Child,
    debut: Instant,
    depuis: f32,
}

impl Lecture {
    fn position(&self) -> f32 {
        self.depuis + self.debut.elapsed().as_secs_f32()
    }
}

/// Number of bars in a voice message's waveform.
const BARRES: usize = 34;

/// The waveform and duration of an audio file (ffmpeg, 4 kHz mono).
fn calculer_onde(chemin: &std::path::Path) -> Option<(Vec<f32>, f32)> {
    let sortie = std::process::Command::new("ffmpeg")
        .args(["-v", "quiet", "-i"])
        .arg(chemin)
        .args(["-ac", "1", "-ar", "4000", "-f", "s16le", "-"])
        .stdin(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .output()
        .ok()?;
    let ech: Vec<f32> =
        sortie.stdout.chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]]) as f32 / 32768.).collect();
    if ech.is_empty() {
        return None;
    }
    let duree = ech.len() as f32 / 4000.;
    let par = ech.len().div_ceil(BARRES).max(1);
    let mut barres: Vec<f32> =
        ech.chunks(par).map(|ch| (ch.iter().map(|x| x * x).sum::<f32>() / ch.len() as f32).sqrt()).collect();
    let max = barres.iter().cloned().fold(0.0001, f32::max);
    for b in &mut barres {
        *b = (*b / max).powf(0.7).max(0.08);
    }
    barres.resize(BARRES, 0.08);
    Some((barres, duree))
}

/// A voice message being recorded.
struct Vocal {
    enfant: Child,
    fichier: PathBuf,
    debut: Instant,
}

struct Jasette {
    pont: Option<Pont>,
    etat: Etat,
    qr: Option<qrcode::QrCode>,
    emoji: Option<String>,
    connexion: Boite<Result<Value, String>>,
    connexion_ouverte: bool,
    /// Messenger and Instagram: one Meta bridge each. The history PIN belongs to Messenger.
    messenger: CompteMeta,
    instagram: CompteMeta,
    threads: CompteMeta,
    /// WhatsApp, Signal and X: one bridge each, handled like the Meta accounts.
    whatsapp: CompteMeta,
    signal: CompteMeta,
    x: CompteMeta,
    telegram: CompteMeta,
    bluesky: CompteMeta,
    discord: CompteMeta,
    reddit: CompteMeta,
    tiktok: CompteMeta,
    linkedin: CompteMeta,
    snapchat: CompteMeta,
    /// Snapchat (experimental): warning sheet and blocking state (src/snapchat.rs).
    snap: snapchat::EtatSnap,
    imessage: CompteMeta,
    /// serveur/claude.go: through a Jasette server only.
    claude: CompteMeta,
    slack: CompteMeta,
    groupme: CompteMeta,
    irc: CompteMeta,
    matrix: CompteMeta,
    mastodon: CompteMeta,
    xmpp: CompteMeta,
    zulip: CompteMeta,
    /// The forms, the Discover sheet and the edit of src/ouverts.rs.
    ouverts: ouverts::EtatOuverts,
    /// A message's « ⋮ » menu, reply and forward (src/options.rs).
    options: options::EtatOptions,
    /// The open pairing screen (WhatsApp, Signal or X), in Accounts.
    ajout_service: Option<Service>,
    /// WhatsApp: the number for « Associer avec un numéro de téléphone ».
    telephone_wa: Entity<InputState>,
    /// X: the x.com cookies (login window), waiting for the X Chat
    /// code, and the field for that code.
    cookies_x: Option<Value>,
    /// Messenger: the next login window opens facebook.com (« Avec Facebook »).
    messenger_par_facebook: bool,
    code_x: Entity<InputState>,
    /// Telegram: the login step (« code », « password »), the password
    /// hint, the configured application (api_id, api_hash: `ev api`)
    /// and the fields.
    etape_tg: Option<String>,
    indice_tg: Option<String>,
    api_tg: Option<bool>,
    telephone_tg: Entity<InputState>,
    code_tg: Entity<InputState>,
    mdp_tg: Entity<InputState>,
    api_id_tg: Entity<InputState>,
    api_hash_tg: Entity<InputState>,
    /// Bluesky: the identifier (handle or email) and the app password.
    ident_bs: Entity<InputState>,
    mdp_bs: Entity<InputState>,
    /// Discord: the token pasted by hand, and the name of the account that just
    /// scanned the QR code (to confirm on the phone).
    jeton_dc: Entity<InputState>,
    qr_lu_dc: Option<String>,
    besoin_nip: bool,
    nip: Entity<InputState>,
    /// « Quoi de neuf ? »: the note field, and everything else (src/notes.rs).
    note_saisie: Entity<InputState>,
    notes: notes::Notes,
    /// The contacts' stories (src/stories.rs).
    stories: stories::Stories,
    convs: Vec<Conv>,
    archives: Vec<Conv>,
    archives_chargees: bool,
    choisie: Option<String>,
    messages: HashMap<String, Vec<Msg>>,
    plus_anciens: HashMap<String, bool>,
    chargement: Option<String>,
    /// The threads received from the bridge since its service became ready: up to date. The
    /// others (local cache, server copy) are requested again on opening.
    frais: HashSet<String>,
    /// The local cache (cache.rs) needs rewriting; its last write.
    cache_sale: bool,
    cache_ecrit: Instant,
    erreur: Option<String>,
    // The list
    vue: Vue,
    non_lus_seulement: bool,
    /// « Afficher » under the inbox: conversations older
    /// than `cacher_apres_jours` are shown until we
    /// leave the view (the setting itself doesn't change).
    anciennes_montrees: bool,
    recherche_ouverte: bool,
    nouveau_ouvert: bool,
    banniere_fermee: bool,
    recherche: Entity<InputState>,
    numero: Entity<InputState>,
    /// « Nouveau message »: the service chip, group mode, the chosen
    /// people (src/nouveau.rs), and the group name.
    choix_nouveau: nouveau::ChoixNouveau,
    nom_groupe: Entity<InputState>,
    /// The second step of a new group (photo, mood, quick emoji), and the
    /// mood and emoji to put on the group the bridge is creating.
    groupe_neuf: nouveau::GroupeNeuf,
    groupe_attendu: Option<nouveau::GroupeAttendu>,
    /// Jasette server: an operation in progress, the code to pair a
    /// device (code, verification), the paired devices, the verification
    /// of a server to confirm (client mode), and the pairing fields.
    serveur_occupe: bool,
    /// The welcome screen shows the Google login (otherwise: the service choice).
    accueil_google: bool,
    /// The welcome screen: « Autonome » chosen (we move on to the service choice).
    accueil_autonome: bool,
    /// « Utiliser mon serveur Jasette » chosen, pairing not done yet.
    choix_client: bool,
    /// The last copied value (to show « Copié »).
    copie: Option<String>,
    /// The server's MCP connection (Claude): last state received, a
    /// request in progress, the last error.
    mcp: Option<pont::EtatMcp>,
    mcp_occupe: bool,
    mcp_erreur: Option<String>,
    /// « Continuité de conversation » (src/contexte.rs): its state, the key field,
    /// and a draft to put in the send field (at the next render).
    contexte: contexte::Contexte,
    /// "claude" or "grok": which key the field is for, before it is saved.
    contexte_ia: String,
    contexte_cle: Entity<InputState>,
    /// A finished draft (conversation, text), put in the send field when that conversation is open.
    brouillon_contexte: Option<(String, String)>,
    code_jumelage: Option<(String, String)>,
    /// « Sans Tailscale sur les autres appareils » (src/funnel.rs): Tailscale's
    /// state, a request in progress, the last error.
    funnel: Option<funnel::EtatFunnel>,
    funnel_occupe: bool,
    funnel_erreur: Option<String>,
    appareils: Vec<String>,
    verif_client: Option<(String, String, pont::Verification)>,
    /// « Autres serveurs » (src/annexes.rs): the pairing form, its verification, and the connections' states.
    adresse_annexe: Entity<InputState>,
    code_annexe: Entity<InputState>,
    ajout_annexe: bool,
    verif_annexe: Option<(String, String, pont::Verification)>,
    etats_annexes: Vec<Option<pont::EtatLien>>,
    adresse_serveur: Entity<InputState>,
    code_serveur: Entity<InputState>,
    /// « Serveur hébergé » (src/heberge.rs): chosen, the e-mail request, the fields,
    /// and another device's pairing code (code, verification).
    heberge_choisi: bool,
    heberge_demande: Option<String>,
    heberge_prenom: Entity<InputState>,
    heberge_courriel: Entity<InputState>,
    heberge_code: Entity<InputState>,
    heberge_jumelage: Option<(String, String)>,
    /// « J'ai déjà un serveur hébergé »: its address and key.
    heberge_deja: bool,
    heberge_adresse: Entity<InputState>,
    heberge_cle: Entity<InputState>,
    filtre: String,
    // The thread
    saisie: Entity<InputState>,
    defile: ScrollHandle,
    /// The conversation list scroll (the top fade only appears once scrolled).
    defil_liste: ScrollHandle,
    descendre: bool,
    /// Scroll down smoothly at the next draw (the « … » bubble appears).
    descendre_doux: bool,
    envoi_seq: u64,
    emojis_ouverts: bool,
    /// The « Moi » avatar chooser is open; the photo Google Messages knows.
    menu_avatar: bool,
    /// The « … » menu of the open conversation, and the delete confirmation.
    menu_conv: bool,
    /// The « Mood » sheet open: the conversation and the mood being tried (None: default).
    /// (And the quick emoji being tried; in EGA, the sheet has only that.)
    mood_feuille: Option<mood::FeuilleMood>,
    /// The right-click menu on a service icon, in the rail.
    menu_rail: Option<Service>,
    /// The rail's actual height at the last draw (0: not yet measured),
    /// to know how many services fit (`tuiles_rail`).
    haut_rail: Rc<std::cell::Cell<f32>>,
    /// The all-services modal (the rail's « ••• », on overflow).
    modale_services: bool,
    /// Automatic grouping (src/boite_groupes.rs): the detection
    /// kept per conversation, the group open in the inbox, and the
    /// right-click menu on a conversation.
    cache_groupes: boite_groupes::CacheDetection,
    groupe_ouvert: Option<groupes_auto::Groupe>,
    menu_groupe: Option<boite_groupes::MenuGroupe>,
    /// The right-click « Classer… » modal: the conversation id.
    modale_classer: Option<String>,
    /// The « Mettre en sourdine » modal (src/sourdine.rs): its conversations.
    modale_sourdine: Option<sourdine::ModaleSourdine>,
    /// Spam (src/spam.rs): the « Marquer comme spam » window and the
    /// Spam folder confirmations.
    spam: spam::EtatSpam,
    /// Réglages > Poubelle: « Vider » clicked once (src/poubelle.rs).
    poubelle_vider: bool,
    /// The last run of `sourdine_tic`.
    dernier_tic_sourdine: Option<Instant>,
    /// The Codes row is at the top (last draw), and when it was last seen.
    codes_en_haut: std::cell::Cell<bool>,
    codes_verifies: Instant,
    /// The Favorites view in « réorganiser » (reorder) mode (arrows on each row).
    reorganiser: bool,
    /// Live and Sirène: the « En ligne » and « Hors ligne » groups collapsed.
    retro_replie: [bool; 2],
    confirmer_suppression: bool,
    /// The « nouveau message » field and the people Messenger suggests (prefixed id, name, photo).
    nouveau_texte: String,
    resultats_meta: Vec<(String, String)>,
    /// Whose result it is (id → account), where a service has several accounts.
    resultats_compte: HashMap<String, String>,
    /// The gallery: closed (None), all accounts (Some(None)) or one conversation.
    galerie: Option<Option<String>>,
    galerie_onglet: u8,
    galerie_chargee: bool,
    /// A photo opened full size.
    apercu: Option<PathBuf>,
    /// The header's (i): the exact time under each message.
    details_heures: bool,
    avatar_google: Option<PathBuf>,
    emoji_groupe: &'static str,
    emoji_recherche: Entity<InputState>,
    emoji_filtre: String,
    indication: String,
    vocal: Option<Vocal>,
    /// The voice message playing, and the waveforms already computed
    /// (id → bars from 0 to 1, duration in seconds).
    lecture: Option<Lecture>,
    ondes: HashMap<String, (Vec<f32>, f32)>,
    ondes_demandees: HashSet<String>,
    /// Where each voice message was paused.
    pauses: HashMap<String, f32>,
    ondes_pretes: Arc<Mutex<Vec<(String, Vec<f32>, f32)>>>,
    /// The online presence of one-to-one conversations (src/presence.rs).
    presences: HashMap<String, presence::Presence>,
    /// Who is typing, per conversation (src/ecrit.rs).
    ecrits: HashMap<String, ecrit::Ecrit>,
    /// The conversation sounds: the last received, the « … » sent (src/sons.rs).
    memoire_sons: sons::Memoire,
    /// The link previews made by Jasette (address → preview; None: in
    /// progress, or nothing to show), the services' `image_url` images, and the
    /// fetches in progress.
    apercus: HashMap<String, Option<apercu::Apercu>>,
    images_apercu: HashMap<String, Option<PathBuf>>,
    travaux_apercus: Arc<apercu::Travaux>,
    /// What `demander_apercus` saw last time (nothing to redo if nothing moved).
    /// Link previews being fetched (`p` + address for a page, `i` + address for
    /// an image), and those that failed: how many times, and when last.
    apercus_en_cours: HashSet<String>,
    apercus_echecs: HashMap<String, (u8, Instant)>,
    // Attachments: downloaded (id → file), requested, failed, to open as soon as they arrive.
    medias: HashMap<String, PathBuf>,
    demandes: HashSet<String>,
    echecs: HashSet<String>,
    ouvrir_apres: HashSet<String>,
    /// The originals of attachments for which `medias` only has a thumbnail (Discord),
    /// requested to open the image full size or save it.
    originaux: HashMap<String, PathBuf>,
    avatars: HashMap<String, PathBuf>,
    /// Authors' photos ("service prefix + sender_id", §5.13).
    auteurs: HashMap<String, PathBuf>,
    /// Conversations marked missing (service disconnected, not ready or
    /// absent), rebuilt from `marques_cache`: shown greyed out.
    fantomes: Vec<Conv>,
    /// Large spaces where I was mentioned, or replied to, since the
    /// last read: the "@" badge on the Groups tab (they never
    /// come back into the inbox).
    attention: HashSet<String>,
    /// « Tout marquer comme lu ? » (Mark all as read?): the name of what is marked (service or
    /// parent) and the spaces to mark (Groups tab, §5.13).
    confirmer_tout_lu: Option<(String, Vec<String>)>,
    /// The Groups tab: the open Discord server (conversation id of
    /// its parent, prefixed: "d:g<guild>").
    serveur_ouvert: Option<String>,
    /// Ghosts have been built once (at startup, without waiting for a bridge).
    fantomes_faits: bool,
    /// Phone contact photos (Google bridge), in memory only:
    /// by number key (last 10 digits), and by folded name (ambiguous names dropped).
    photos_numeros: HashMap<String, PathBuf>,
    photos_noms: HashMap<String, PathBuf>,
    /// Phone contacts (Google bridge), in memory only: (name,
    /// E.164 number), for the person card (src/personne.rs).
    contacts_tel: Vec<(String, String)>,
    /// The open person card (src/personne.rs), and its search
    /// « Lier une autre conversation… » (Link another conversation…).
    fiche: Option<personne::Fiche>,
    /// The open group card (src/fiche_groupe.rs).
    fiche_groupe: Option<fiche_groupe::FicheGroupe>,
    fiche_recherche: Entity<InputState>,
    /// The Name field of the pencil window (person card).
    fiche_nom: Entity<InputState>,
    /// Local copies of `contacts_perso` photos, by key, and "to redo".
    photos_perso: HashMap<String, PathBuf>,
    photos_perso_a_faire: bool,
    /// Personal contact photos uploaded to the server: (key, Google slot,
    /// server path or error), waiting for the UI to set them.
    photos_televersees: Arc<std::sync::Mutex<Vec<(String, bool, Result<String, String>)>>>,
    /// The last `contacts` request to the Google bridge (redone every 30 minutes).
    contacts_demandes: Option<Instant>,
    /// The services summary (Accounts, client mode): each service's state
    /// and since when, the services seen connected (here or in the
    /// cache: only those count), since when the server has stopped
    /// answering, the last summary shown, and "Details" open.
    etats_depuis: HashMap<Service, (Etat, Instant)>,
    services_connus: HashSet<Service>,
    /// The Jasette server doesn't offer Google Messages (e.g. the Mac that
    /// serves iMessage only): Google is absent, without its banner or error.
    google_absent: bool,
    serveur_perdu: Option<Instant>,
    resume_vu: Option<Resume>,
    details_serveur: bool,
    /// Members of a group without a photo (name, color, photo), for the mosaic.
    mosaiques: HashMap<String, Vec<(String, String, Option<PathBuf>)>>,
    // Settings
    reglages: Reglages,
    /// Syncing marks with the Jasette server (client or server mode).
    suivi_marques: pont::SuiviMarques,
    section: Option<Section>,
    ajout_compte: bool,
    /// Is the window in the foreground (otherwise: notifications)?
    active: bool,
    /// The answers sent from a notification, not confirmed yet: tmp_id -> conversation.
    #[cfg(target_os = "linux")]
    reponses_notif: HashMap<String, String>,
    // Search in the open conversation (Ctrl+F): the field, the folded
    // text, the messages found (oldest to newest), the current one,
    // and « Recherche plus loin… » (Searching further…) while history loads.
    fil_cherche_ouvert: bool,
    fil_cherche: Entity<InputState>,
    fil_requete: String,
    fil_trouves: Vec<String>,
    fil_courant: Option<String>,
    fil_plus_loin: bool,
    /// How many history pages loaded for a single search (limit).
    fil_tours: u32,
    /// A message to reach in the open conversation (we load more
    /// history until it), then scroll to on screen.
    cible: Option<String>,
    a_defiler: Option<String>,
    /// The message opened from the global search: highlighted in the thread.
    surligne: Option<String>,
    /// Where each message is drawn (id → box), recorded every frame.
    positions: Rc<RefCell<HashMap<String, Bounds<Pixels>>>>,
    // Global search: the typing (for the delay), the text sent to the
    // bridges, and the messages found (all services, newest first).
    recherche_seq: u64,
    requete_globale: String,
    resultats_msgs: Vec<Trouve>,
    // Reactions: the quick bar open on a message, the hovered bubble
    // (🙂 button), the long press in progress, and the message targeted by the picker.
    barre_reactions: Option<String>,
    survol_bulle: Option<String>,
    appui: Option<(String, u64)>,
    appui_seq: u64,
    /// Where the press started: a drag (text selection) cancels it.
    appui_depart: Option<gpui::Point<Pixels>>,
    /// The message whose text was just copied (« Copié » in the bar).
    texte_copie: Option<String>,
    /// The message whose verification code was just copied (src/codes.rs).
    code_copie: Option<String>,
    reaction_cible: Option<String>,
    /// The page itself, focused when nothing else is: Ctrl+F and Esc always reach it.
    focus_page: gpui::FocusHandle,
    /// The Private list: the code hash, the lock, the keypad (src/prive.rs).
    prive: prive::EtatPrive,
    /// In-app update (src/maj.rs).
    maj: EtatMaj,
}

// Ids coming from Messenger carry the "m:" prefix in the UI, those
// from Instagram "i:": they can't be confused with Google's, and
// they tell which bridge to send a command to (see Service::prefixe).

/// An avatar cropped to a square (centered): GPUI rounds the image by its
/// own box, and a portrait photo would stick out of the circle.
fn carre(chemin: PathBuf) -> PathBuf {
    let Ok(img) = image::open(&chemin) else { return chemin };
    let (w, h) = (img.width(), img.height());
    if w == h {
        return chemin;
    }
    let cote = w.min(h);
    let sortie = chemin.with_file_name(format!(
        "{}-carre.png",
        chemin.file_stem().map(|s| s.to_string_lossy().to_string()).unwrap_or_default()
    ));
    if sortie.is_file() {
        return sortie;
    }
    let rogne = img.crop_imm((w - cote) / 2, (h - cote) / 2, cote, cote).resize(256.min(cote), 256.min(cote), image::imageops::FilterType::Lanczos3);
    match rogne.save(&sortie) {
        Ok(()) => sortie,
        Err(_) => chemin,
    }
}

/// Jasette's two icons (dark and white), at every icon theme size.
macro_rules! tailles_icone {
    ($dossier:literal, $nom:literal) => {
        [
            (16, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-16.png")).as_slice()),
            (24, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-24.png")).as_slice()),
            (32, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-32.png")).as_slice()),
            (48, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-48.png")).as_slice()),
            (64, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-64.png")).as_slice()),
            (128, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-128.png")).as_slice()),
            (256, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-256.png")).as_slice()),
            (512, include_bytes!(concat!("../assets/", $dossier, "/", $nom, "-512.png")).as_slice()),
        ]
    };
}
const ICONE_SOMBRE: [(u32, &[u8]); 8] = tailles_icone!("png", "jasette");
const ICONE_BLANCHE: [(u32, &[u8]); 8] = tailles_icone!("png-blanc", "jasette-blanc");
const ICONE_SOMBRE_SVG: &[u8] = include_bytes!("../assets/jasette.svg");
const ICONE_BLANCHE_SVG: &[u8] = include_bytes!("../assets/jasette-blanc.svg");

/// The wanted icon (dark or white) at a given size, as a GPUI image.
fn icone_variante(blanche: bool, taille: u32) -> Arc<gpui::Image> {
    static CACHE: std::sync::OnceLock<Mutex<HashMap<(bool, u32), Arc<gpui::Image>>>> = std::sync::OnceLock::new();
    let mut cache = CACHE.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
    cache
        .entry((blanche, taille))
        .or_insert_with(|| {
            let liste = if blanche { &ICONE_BLANCHE } else { &ICONE_SOMBRE };
            let octets = liste.iter().find(|(t, _)| *t == taille).map(|(_, o)| *o).unwrap_or(liste[3].1);
            Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Png, octets.to_vec()))
        })
        .clone()
}

/// Is the icon chosen in the settings the white one?
static ICONE_EST_BLANCHE: AtomicBool = AtomicBool::new(false);

/// Jasette's icon: small for the title bar, large for the home screen.
fn icone_app() -> Arc<gpui::Image> {
    icone_variante(ICONE_EST_BLANCHE.load(Ordering::Relaxed), 48)
}

fn icone_app_grande() -> Arc<gpui::Image> {
    icone_variante(ICONE_EST_BLANCHE.load(Ordering::Relaxed), 256)
}

/// Installs the chosen icon into the user's icon theme
/// (~/.local/share/icons/hicolor): the menu, dock and taskbar
/// pick it up. The .desktop launcher is touched so GNOME rereads it.
fn installer_icone(blanche: bool) -> Result<(), String> {
    ICONE_EST_BLANCHE.store(blanche, Ordering::Relaxed);
    // Windows and macOS: the icon comes from the executable or from Jasette.app.
    #[cfg(any(target_os = "windows", target_os = "macos"))]
    return Ok(());
    let donnees = std::env::var_os("XDG_DATA_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".local/share")))
        .ok_or("Dossier de données introuvable")?;
    let theme = donnees.join("icons/hicolor");
    let liste = if blanche { &ICONE_BLANCHE } else { &ICONE_SOMBRE };
    for (t, octets) in liste {
        let d = theme.join(format!("{t}x{t}/apps"));
        std::fs::create_dir_all(&d).map_err(|e| e.to_string())?;
        std::fs::write(d.join("jasette.png"), octets).map_err(|e| e.to_string())?;
    }
    let d = theme.join("scalable/apps");
    std::fs::create_dir_all(&d).map_err(|e| e.to_string())?;
    std::fs::write(d.join("jasette.svg"), if blanche { ICONE_BLANCHE_SVG } else { ICONE_SOMBRE_SVG }).map_err(|e| e.to_string())?;
    // The theme cache, if any, and the launcher: enough to get the icon reread.
    let _ = std::process::Command::new("gtk-update-icon-cache")
        .args(["-q", "-t", "-f"])
        .arg(&theme)
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .status();
    let lanceur = donnees.join("applications/jasette.desktop");
    if let Ok(contenu) = std::fs::read(&lanceur) {
        let _ = std::fs::write(&lanceur, contenu);
    }
    Ok(())
}

/// A phone number (digits, spaces, +, -, parentheses)?
fn est_numero(s: &str) -> bool {
    let chiffres = s.chars().filter(char::is_ascii_digit).count();
    chiffres >= 3 && s.chars().all(|c| c.is_ascii_digit() || " +-().".contains(c))
}

/// A large space (PROTOCOLE.md §5.13): it lives only in the Groups
/// tab, never in the inbox ("inbox = chat"), even with
/// a mention, a reply to me or a pin.
fn hors_boite(c: &Conv) -> bool {
    c.large
}

/// An author's photo next to their messages, in a group or a space.
const PHOTO_AUTEUR: f32 = 28.;

fn service_de(id: &str) -> Service {
    SERVICES_META.into_iter().find(|s| id.starts_with(s.prefixe())).unwrap_or(Service::GoogleMessages)
}

/// Adds the service prefix to the ids of an event from its Meta bridge.
fn prefixer_meta(v: &mut Value, service: Service) {
    let prefixe = service.prefixe();
    fn ids(v: &mut Value, dans_item: bool, prefixe: &str) {
        match v {
            Value::Object(o) => {
                for (k, x) in o.iter_mut() {
                    let cle = matches!(k.as_str(), "conv" | "media_id") || (dans_item && k == "id");
                    match x {
                        Value::String(s) if cle && !s.is_empty() && !s.starts_with(prefixe) => {
                            *s = format!("{prefixe}{s}");
                        }
                        _ => ids(x, matches!(k.as_str(), "item" | "items"), prefixe),
                    }
                }
            }
            Value::Array(a) => {
                for x in a {
                    ids(x, dans_item, prefixe);
                }
            }
            _ => {}
        }
    }
    ids(v, false, prefixe);
    v["_service"] = Value::String(service.cle().into());
}

/// A command for a Meta bridge? Which one (and the prefixes are then removed).
fn deprefixer_meta(v: &mut Value) -> Option<Service> {
    let mut service = None;
    if let Value::Object(o) = v {
        for (k, x) in o.iter_mut() {
            if matches!(k.as_str(), "conv" | "media_id" | "msg" | "id" | "reply_to")
                && let Value::String(s) = x
                && let Some(svc) = SERVICES_META.into_iter().find(|svc| s.starts_with(svc.prefixe()))
            {
                *s = s[svc.prefixe().len()..].to_string();
                service = Some(svc);
            }
        }
    }
    service
}

/// A login window (`jasette-connexion-meta.py`, `jasette-connexion-x.py`):
/// next to the executable, otherwise in the project's `connexion/`.
/// The python3 for a login window (GTK 4). Without WAYLAND_DISPLAY but with
/// DISPLAY (X11 session, VNC remote desktop), GTK would still try the
/// wayland-0 socket by default and open the window on the physical screen:
/// so we force it onto X11, the same screen as Jasette.
/// Forgets a login window's browser data (`dossier`: « connexion-meta » for
/// jasette-connexion-meta.py, « connexion-threads » and « connexion-tiktok » for theirs, in
/// <XDG_DATA_HOME>/jasette), so another account can sign in.
fn oublier_fenetre(dossier: &str) {
    let base = std::env::var_os("XDG_DATA_HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from(std::env::var_os("HOME").unwrap_or_default()).join(".local/share"));
    let _ = std::fs::remove_dir_all(base.join("jasette").join(dossier));
}

fn commande_fenetre_connexion() -> std::process::Command {
    // Windows: jasette-connexion.exe (WebView2), which gets the same arguments.
    #[cfg(target_os = "windows")]
    return windows::commande(windows::fenetre_connexion().unwrap_or_else(|| PathBuf::from("jasette-connexion.exe")));
    // macOS: jasette-connexion (WKWebView) instead of python3 + GTK.
    #[cfg(target_os = "macos")]
    return macos::commande_connexion();
    let mut c = std::process::Command::new("python3");
    let sans_wayland = std::env::var_os("WAYLAND_DISPLAY").map_or(true, |v| v.is_empty());
    if sans_wayland && std::env::var_os("DISPLAY").is_some() && std::env::var_os("GDK_BACKEND").is_none() {
        c.env("GDK_BACKEND", "x11");
    }
    c
}

fn script_connexion_nomme(nom: &str) -> Option<PathBuf> {
    // Windows: the script name, first argument of jasette-connexion.exe.
    #[cfg(target_os = "windows")]
    return windows::fenetre_connexion().map(|_| PathBuf::from(nom));
    #[cfg(target_os = "macos")]
    return macos::script_connexion(nom);
    let mut essais = Vec::new();
    if let Ok(exe) = std::env::current_exe()
        && let Some(dir) = exe.parent()
    {
        essais.push(dir.join(nom));
    }
    essais.push(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("connexion").join(nom));
    essais.into_iter().find(|p| p.is_file())
}

fn script_connexion() -> Option<PathBuf> {
    #[cfg(target_os = "windows")]
    return windows::fenetre_connexion().map(|_| PathBuf::from("jasette-connexion.py"));
    if let Some(p) = std::env::var_os("JASETTE_CONNEXION") {
        return Some(PathBuf::from(p));
    }
    #[cfg(target_os = "macos")]
    return macos::script_connexion("jasette-connexion.py");
    let mut essais = Vec::new();
    if let Ok(exe) = std::env::current_exe()
        && let Some(dir) = exe.parent()
    {
        essais.push(dir.join("jasette-connexion.py"));
    }
    essais.push(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("connexion/jasette-connexion.py"));
    essais.into_iter().find(|p| p.is_file())
}

/// The autostart launcher (XDG standard, read by GNOME, KDE, etc.).
fn fichier_demarrage() -> Option<PathBuf> {
    // macOS: a LaunchAgent (~/Library/LaunchAgents).
    #[cfg(target_os = "macos")]
    return macos::fichier_demarrage();
    // Snap: where snapd's session agent looks (see regler_demarrage_auto).
    #[cfg(target_os = "linux")]
    if dans_snap()
        && let Some(d) = std::env::var_os("SNAP_USER_DATA").filter(|d| !d.is_empty())
    {
        return Some(PathBuf::from(d).join(".config/autostart/jasette.desktop"));
    }
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".config")))?;
    Some(base.join("autostart").join("jasette.desktop"))
}

/// Does Jasette start with the computer? (the file on disk is authoritative)
fn demarrage_auto() -> bool {
    #[cfg(target_os = "windows")]
    return windows::demarrage_auto();
    fichier_demarrage().is_some_and(|f| f.is_file())
}

fn regler_demarrage_auto(actif: bool) -> Result<(), String> {
    #[cfg(target_os = "windows")]
    return windows::regler_demarrage_auto(actif);
    #[cfg(target_os = "macos")]
    return macos::regler_demarrage_auto(actif);
    let fichier = fichier_demarrage().ok_or("Dossier de configuration introuvable")?;
    // Flatpak: the sandbox's ~/.config/autostart is read by nobody; the
    // Background portal writes the host's launcher. The sandboxed file stays
    // as the remembered choice (written now, undone if the portal refuses).
    #[cfg(target_os = "linux")]
    if dans_flatpak() {
        if actif {
            if let Some(d) = fichier.parent() {
                std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
            }
            std::fs::write(&fichier, "# Jasette (Flatpak) : démarrage demandé au portail Background.\n").map_err(|e| e.to_string())?;
        } else {
            let _ = std::fs::remove_file(&fichier);
        }
        std::thread::spawn(move || match portail::demander_demarrage(actif) {
            Ok(true) => {}
            r => {
                eprintln!("Démarrage avec l'ordinateur (portail) : {r:?}");
                // Back to the previous state.
                if actif {
                    let _ = std::fs::remove_file(&fichier);
                } else {
                    let _ = std::fs::write(&fichier, "# Jasette (Flatpak) : démarrage demandé au portail Background.\n");
                }
            }
        });
        return Ok(());
    }
    // Snap: snapd's session agent reads $SNAP_USER_DATA/.config/autostart/<the
    // file named by « autostart: » in snapcraft.yaml> and starts the app with
    // the Exec line's arguments; the executable's path changes with every
    // revision, so the launcher names the command only.
    #[cfg(target_os = "linux")]
    if dans_snap() {
        if !actif {
            return match std::fs::remove_file(&fichier) {
                Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.to_string()),
                _ => Ok(()),
            };
        }
        if let Some(d) = fichier.parent() {
            std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
        }
        let contenu = "[Desktop Entry]\nType=Application\nName=Jasette\nComment=Messagerie\nExec=jasette\nTerminal=false\nX-GNOME-Autostart-enabled=true\nX-GNOME-Autostart-Delay=5\n";
        return std::fs::write(&fichier, contenu).map_err(|e| e.to_string());
    }
    if !actif {
        return match std::fs::remove_file(&fichier) {
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.to_string()),
            _ => Ok(()),
        };
    }
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    if let Some(d) = fichier.parent() {
        std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
    }
    let contenu = format!(
        "[Desktop Entry]\nType=Application\nName=Jasette\nComment=Messagerie\nExec=\"{}\"\nIcon=jasette\nTerminal=false\nX-GNOME-Autostart-enabled=true\nX-GNOME-Autostart-Delay=5\n",
        exe.display()
    );
    std::fs::write(&fichier, contenu).map_err(|e| e.to_string())
}

/// This machine's name (for the server: the paired device's name).
/// The addresses to reach this server: the machine name, then its
/// IPv4 addresses (local network, Tailscale). Read once.
fn adresses_serveur() -> Vec<String> {
    static ADRESSES: std::sync::OnceLock<Vec<String>> = std::sync::OnceLock::new();
    ADRESSES
        .get_or_init(|| {
            let mut v = vec![nom_machine()];
            if let Ok(sortie) = std::process::Command::new("hostname").arg("-I").output() {
                for a in String::from_utf8_lossy(&sortie.stdout).split_whitespace() {
                    // IPv4 only, without the Docker bridges.
                    if a.contains('.') && !a.starts_with("172.17.") && !a.starts_with("127.") {
                        v.push(a.to_string());
                    }
                }
            }
            v
        })
        .clone()
}

fn nom_machine() -> String {
    #[cfg(target_os = "windows")]
    return windows::nom_machine();
    #[cfg(target_os = "macos")]
    return macos::nom_machine();
    std::fs::read_to_string("/etc/hostname").map(|s| s.trim().to_string()).ok().filter(|s| !s.is_empty()).unwrap_or_else(|| "Jasette".into())
}

fn systemctl(args: &[&str]) -> bool {
    std::process::Command::new("systemctl")
        .arg("--user")
        .args(args)
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .status()
        .is_ok_and(|s| s.success())
}

/// `jasette-serveur <args>`: its standard output, or its error.
fn commande_serveur(args: &[&str]) -> Result<String, String> {
    // macOS: the server the LaunchAgent runs, with its data folder.
    #[cfg(target_os = "macos")]
    let out = macos::commande_serveur(args)?;
    #[cfg(not(target_os = "macos"))]
    let out = {
        let bin = pont::chemin("jasette-serveur", "JASETTE_SERVEUR").ok_or("jasette-serveur introuvable")?;
        std::process::Command::new(&bin).args(args).stdin(std::process::Stdio::null()).output().map_err(|e| e.to_string())?
    };
    let texte = String::from_utf8_lossy(&out.stdout).to_string();
    if out.status.success() {
        Ok(texte)
    } else {
        Err(format!("jasette-serveur : {}{}", texte.trim(), String::from_utf8_lossy(&out.stderr).trim()))
    }
}

/// Installs jasette-serveur as a systemd user service, starts it,
/// then pairs this UI with it (code read locally, fingerprint checked).
fn installer_serveur() -> Result<pont::ConfigServeur, String> {
    // Windows: no Jasette server (nor systemd); client mode works.
    #[cfg(target_os = "windows")]
    return Err(t("Le serveur Jasette n'est pas offert sous Windows : installez-le sur une machine Linux, puis branchez-vous-y.").into());
    // macOS: no systemd; a LaunchAgent (ca.jasette.serveur). One that already
    // runs jasette-serveur (installed separately, e.g. the Mac that serves
    // iMessage) is taken over as is; otherwise Jasette writes one for the
    // jasette-serveur inside Jasette.app and loads it.
    #[cfg(target_os = "macos")]
    {
        if macos::agent_serveur().is_none() {
            macos::creer_agent_serveur()?;
        } else {
            macos::demarrer_agent_serveur();
        }
        return jumeler_serveur_local();
    }
    let bin = pont::chemin("jasette-serveur", "JASETTE_SERVEUR").ok_or("jasette-serveur introuvable")?;
    let ponts = pont::chemin("jasette-pont", "JASETTE_PONT")
        .and_then(|p| p.parent().map(std::path::Path::to_path_buf))
        .ok_or("Les ponts de Jasette sont introuvables")?;
    let config = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".config")))
        .ok_or("Dossier de configuration introuvable")?;
    let unite = config.join("systemd/user/jasette-serveur.service");
    if let Some(d) = unite.parent() {
        std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
    }
    let contenu = format!(
        "# Écrit par Jasette (Réglages > Serveur Jasette).\n[Unit]\nDescription=Jasette, serveur de messagerie\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\nExecStart=\"{}\" --port {} --bin \"{}\"\nRestart=on-failure\nRestartSec=5\nUMask=0077\nNoNewPrivileges=yes\nPrivateTmp=yes\n\n[Install]\nWantedBy=default.target\n",
        bin.display(),
        pont::PORT_PAR_DEFAUT,
        ponts.display()
    );
    std::fs::write(&unite, contenu).map_err(|e| e.to_string())?;
    systemctl(&["daemon-reload"]);
    if !systemctl(&["enable", "--now", "jasette-serveur"]) {
        return Err("Impossible de démarrer le service jasette-serveur (voir journalctl --user -u jasette-serveur)".into());
    }
    // Let it run without a logged-in session too (no effect if already allowed).
    let _ = std::process::Command::new("loginctl").arg("enable-linger").status();
    jumeler_serveur_local()
}

/// Server mode off: the service stops and no longer starts with the session
/// (macOS: the LaunchAgent Jasette wrote is removed; one installed separately stays).
fn arreter_serveur_local() {
    #[cfg(target_os = "macos")]
    macos::arreter_agent_serveur();
    #[cfg(not(target_os = "macos"))]
    systemctl(&["disable", "--now", "jasette-serveur"]);
}

/// Waits for the server on this machine, then pairs this interface with it
/// (code read locally, fingerprint checked).
fn jumeler_serveur_local() -> Result<pont::ConfigServeur, String> {
    let adresse = format!("127.0.0.1:{}", pont::PORT_PAR_DEFAUT);
    let mut pret = false;
    for _ in 0..40 {
        if std::net::TcpStream::connect(&adresse).is_ok() {
            pret = true;
            break;
        }
        std::thread::sleep(Duration::from_millis(250));
    }
    if !pret {
        return Err("Le serveur ne répond pas (port 47800)".into());
    }
    let sortie = commande_serveur(&["--jumeler"])?;
    let code: String = sortie
        .lines()
        .find(|l| l.starts_with("Code de jumelage"))
        .and_then(|l| l.split_once(':'))
        .map(|(_, v)| v.chars().filter(char::is_ascii_digit).collect())
        .ok_or("Code de jumelage illisible")?;
    let empreinte = commande_serveur(&["--empreinte"])?.trim().to_lowercase();
    let v = pont::verifier_serveur(&adresse, &code)?;
    if v.empreinte.to_lowercase() != empreinte {
        return Err("Le serveur local n'a pas le certificat attendu : jumelage refusé".into());
    }
    pont::jumeler(&adresse, &code, &nom_machine(), &v.empreinte)
}

/// Running inside the Flatpak sandbox? (Linux only.)
fn dans_flatpak() -> bool {
    #[cfg(target_os = "linux")]
    return maj::dans_flatpak();
    #[cfg(not(target_os = "linux"))]
    false
}

/// Running inside a snap? (Linux only.)
fn dans_snap() -> bool {
    #[cfg(target_os = "linux")]
    return maj::dans_snap();
    #[cfg(not(target_os = "linux"))]
    false
}

/// Inside a confined package (Flatpak or snap): no self-update, no server
/// role, no icon switch (the icon comes from the package).
fn paquet_confine() -> bool {
    dans_flatpak() || dans_snap()
}

/// The desktop id (Wayland app_id, X11 WM_CLASS, notifications'
/// desktop-entry): « jasette » (jasette.desktop), the Flatpak app id inside
/// the sandbox (net.jasette.Jasette.desktop), or inside a snap the name snapd
/// gives the installed desktop file, <snap>_<app> (jasette_jasette.desktop).
fn id_bureau() -> String {
    if let Ok(id) = std::env::var("FLATPAK_ID")
        && !id.is_empty()
    {
        return id;
    }
    if dans_snap()
        && let Ok(nom) = std::env::var("SNAP_NAME")
    {
        return format!("{nom}_jasette");
    }
    "jasette".into()
}

/// Opens an address (https:, tel:) with the default application.
fn ouvrir_adresse(adresse: &str) {
    #[cfg(target_os = "windows")]
    return windows::ouvrir(std::ffi::OsStr::new(adresse));
    #[cfg(target_os = "macos")]
    return macos::ouvrir(adresse.as_ref());
    let _ = std::process::Command::new("xdg-open")
        .arg(adresse)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .spawn();
}

/// Calling from a conversation: Jasette doesn't place calls itself, it
/// opens the "normal" app. Google: the number (tel:, which NectarLink or
/// GSConnect has the phone dial). Messenger and Instagram: the
/// conversation on their website, where the call buttons are.
fn adresse_appel(conv: &Conv) -> Option<String> {
    let svc = service_de(&conv.id);
    let id = &conv.id[svc.prefixe().len()..];
    match svc {
        Service::GoogleMessages => (!conv.number.is_empty()).then(|| format!("tel:{}", conv.number.replace(' ', ""))),
        Service::Messenger if conv.e2ee => Some(format!("https://www.messenger.com/e2ee/t/{id}")),
        Service::Messenger => Some(format!("https://www.messenger.com/t/{id}")),
        Service::Instagram => Some(format!("https://www.instagram.com/direct/t/{id}/")),
        Service::Discord => Some(format!("https://discord.com/channels/@me/{id}")),
        // No web calling for these: the phone app.
        Service::Threads | Service::WhatsApp | Service::Signal | Service::X | Service::Telegram | Service::Bluesky | Service::Reddit | Service::TikTok | Service::LinkedIn | Service::Snapchat | Service::IMessage => None,
        _ => None,
    }
}

/// Opens a file with the default application.
fn ouvrir_fichier(p: &PathBuf) {
    #[cfg(target_os = "windows")]
    return windows::ouvrir(p.as_os_str());
    #[cfg(target_os = "macos")]
    return macos::ouvrir(p.as_os_str());
    let _ = std::process::Command::new("xdg-open")
        .arg(p)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .spawn();
}

/// A number's key: its last 10 digits (North America), otherwise all;
/// nothing under 7 digits (short numbers, addresses).
fn cle_numero(numero: &str) -> Option<String> {
    let chiffres: Vec<char> = numero.chars().filter(char::is_ascii_digit).collect();
    (chiffres.len() >= 7).then(|| chiffres[chiffres.len().saturating_sub(10)..].iter().collect())
}

/// Without accents or capitals, for searching.
fn plier(s: &str) -> String {
    s.chars()
        .flat_map(char::to_lowercase)
        .map(|c| match c {
            'à' | 'â' | 'ä' | 'á' => 'a',
            'é' | 'è' | 'ê' | 'ë' => 'e',
            'î' | 'ï' | 'í' => 'i',
            'ô' | 'ö' | 'ó' => 'o',
            'ù' | 'û' | 'ü' | 'ú' => 'u',
            'ç' => 'c',
            c => c,
        })
        .collect()
}

/// A notification's image: the automatic group's icon (rendered once, then
/// kept: off the UI thread), or the person's photo.
#[cfg(not(target_os = "macos"))]
fn image_notif(groupe: Option<(groupes_auto::Groupe, u32)>, photo: Option<String>) -> Option<String> {
    match groupe {
        Some((g, fond)) => boite_groupes::image_groupe(g, fond).map(|p| p.to_string_lossy().to_string()),
        None => photo,
    }
}

impl Jasette {
    fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let saisie = cx.new(|cx| InputState::new(window, cx).placeholder("Message"));
        cx.subscribe_in(&saisie, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { shift: false, .. } = ev {
                this.envoyer(window, cx);
            }
            // The dark theme's send button lights up as soon as there is text;
            // the quick emoji gives way to the send button.
            if matches!(ev, InputEvent::Change) && (th().sombre || this.emoji_rapide_fil().is_some()) {
                cx.notify();
            }
        })

        .detach();
        let recherche = cx.new(|cx| InputState::new(window, cx).placeholder(t("Rechercher")));
        cx.subscribe_in(&recherche, window, |this, state, ev: &InputEvent, _window, cx| {
            if let InputEvent::Change = ev {
                let brut = state.read(cx).value().trim().to_string();
                this.filtre = plier(&brut);
                // Message search starts 300 ms after the last keystroke.
                this.recherche_seq += 1;
                let seq = this.recherche_seq;
                cx.spawn(async move |this, cx| {
                    cx.background_executor().timer(Duration::from_millis(300)).await;
                    let _ = this.update(cx, |this, cx| {
                        if this.recherche_seq == seq {
                            this.chercher_partout(brut);
                            cx.notify();
                        }
                    });
                })
                .detach();
                cx.notify();
            }
        })
        .detach();
        let fil_cherche = cx.new(|cx| InputState::new(window, cx).placeholder(t("Rechercher dans la conversation")));
        cx.subscribe_in(&fil_cherche, window, |this, state, ev: &InputEvent, _window, cx| {
            match ev {
                InputEvent::Change => {
                    let q = plier(state.read(cx).value().trim());
                    if q != this.fil_requete {
                        this.fil_requete = q;
                        this.fil_courant = None;
                        this.fil_plus_loin = false;
                        this.recalculer_fil();
                        // Newest first.
                        if let Some(id) = this.fil_trouves.last().cloned() {
                            this.fil_courant = Some(id.clone());
                            this.a_defiler = Some(id);
                        }
                        cx.notify();
                    }
                }
                // Enter: previous (older); Shift+Enter: next.
                InputEvent::PressEnter { shift, .. } => {
                    this.fil_aller(if *shift { 1 } else { -1 });
                    cx.notify();
                }
                _ => {}
            }
        })
        .detach();
        let options = options::EtatOptions::new(window, cx);
        let emoji_recherche = cx.new(|cx| InputState::new(window, cx).placeholder(t("Chercher un emoji (en anglais)")));
        cx.subscribe_in(&emoji_recherche, window, |this, state, ev: &InputEvent, _window, cx| {
            if let InputEvent::Change = ev {
                this.emoji_filtre = state.read(cx).value().trim().to_lowercase();
                cx.notify();
            }
        })
        .detach();
        let note_saisie = cx.new(|cx| InputState::new(window, cx).placeholder(notes::tr("Écrire une note…", "Write a note…")));
        cx.subscribe_in(&note_saisie, window, |this, _state, ev: &InputEvent, window, cx| {
            match ev {
                InputEvent::PressEnter { .. } => this.publier_note(window, cx),
                InputEvent::Change => cx.notify(),
                _ => {}
            }
        })
        .detach();
        let nip = cx.new(|cx| InputState::new(window, cx).placeholder(t("NIP Messenger (6 chiffres), puis Entrée")).masked(true));
        cx.subscribe_in(&nip, window, |this, state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                let pin = state.read(cx).value().trim().to_string();
                this.commande_meta(json!({"cmd": "history_pin", "pin": pin}));
                this.nip.update(cx, |s, cx| s.set_value("", window, cx));
                cx.notify();
            }
        })
        .detach();
        let numero = cx.new(|cx| InputState::new(window, cx).placeholder(t("Nom ou numéro de téléphone")));
        let nom_groupe = cx.new(|cx| InputState::new(window, cx).placeholder(t("Nom du groupe (facultatif)")));
        // The person card: « Lier une autre conversation… » (Link another conversation…).
        let fiche_recherche = cx.new(|cx| {
            InputState::new(window, cx).placeholder(if anglais() { "Search a conversation" } else { "Chercher une conversation" })
        });
        cx.subscribe_in(&fiche_recherche, window, |_this, _state, ev: &InputEvent, _window, cx| {
            if let InputEvent::Change = ev {
                cx.notify();
            }
        })
        .detach();
        // The pencil window: Enter saves.
        let fiche_nom = cx.new(|cx| InputState::new(window, cx).placeholder(t("Nom (vide : celui du service)")));
        cx.subscribe_in(&fiche_nom, window, |this, _state, ev: &InputEvent, _window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.enregistrer_perso(cx);
            }
            cx.notify();
        })
        .detach();
        // WhatsApp: « Associer avec un numéro de téléphone » (Link with a phone number) (Enter sends).
        let telephone_wa = cx.new(|cx| InputState::new(window, cx).placeholder(t("Numéro, ex. : +1 514 555 1234")));
        cx.subscribe_in(&telephone_wa, window, |this, _state, ev: &InputEvent, _window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.associer_par_numero(cx);
                cx.notify();
            }
        })
        .detach();
        // X: the X Chat passcode (4 digits). Only one try per send.
        let code_x = cx.new(|cx| InputState::new(window, cx).placeholder(t("Code X Chat (4 chiffres)")).masked(true));
        cx.subscribe_in(&code_x, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.envoyer_code_x(window, cx);
                cx.notify();
            }
        })
        .detach();
        // Telegram: number, received code, password, and the application (my.telegram.org).
        let telephone_tg = cx.new(|cx| InputState::new(window, cx).placeholder(t("Numéro, ex. : +1 514 555 1234")));
        cx.subscribe_in(&telephone_tg, window, |this, _state, ev: &InputEvent, _window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.tg_envoyer_numero(cx);
                cx.notify();
            }
        })
        .detach();
        let code_tg = cx.new(|cx| InputState::new(window, cx).placeholder(t("Code reçu dans Telegram")));
        cx.subscribe_in(&code_tg, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.tg_envoyer_code(window, cx);
                cx.notify();
            }
        })
        .detach();
        let mdp_tg = cx.new(|cx| InputState::new(window, cx).placeholder(t("Mot de passe Telegram")).masked(true));
        cx.subscribe_in(&mdp_tg, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.tg_envoyer_mdp(window, cx);
                cx.notify();
            }
        })
        .detach();
        let api_id_tg = cx.new(|cx| InputState::new(window, cx).placeholder("api_id"));
        let api_hash_tg = cx.new(|cx| InputState::new(window, cx).placeholder("api_hash").masked(true));
        cx.subscribe_in(&api_hash_tg, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.tg_enregistrer_api(window, cx);
                cx.notify();
            }
        })
        .detach();
        // Bluesky: handle and app password.
        let ident_bs = cx.new(|cx| InputState::new(window, cx).placeholder(t("nom.bsky.social ou courriel")));
        let mdp_bs = cx.new(|cx| InputState::new(window, cx).placeholder(t("Mot de passe d'app (xxxx-xxxx-xxxx-xxxx)")).masked(true));
        cx.subscribe_in(&mdp_bs, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.bs_connecter(window, cx);
                cx.notify();
            }
        })
        .detach();
        // Discord: the token (second choice, after the QR code).
        let jeton_dc = cx.new(|cx| InputState::new(window, cx).placeholder(t("Jeton Discord")).masked(true));
        cx.subscribe_in(&jeton_dc, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.dc_connecter_jeton(window, cx);
                cx.notify();
            }
        })
        .detach();
        let contexte_cle = cx.new(|cx| InputState::new(window, cx).placeholder("sk-ant-… ou xai-…").masked(true));
        cx.subscribe_in(&contexte_cle, window, |this, _state, ev: &InputEvent, window, cx| {
            if let InputEvent::PressEnter { .. } = ev {
                this.action_contexte("cle", window, cx);
                cx.notify();
            }
        })
        .detach();
        let adresse_serveur = cx.new(|cx| InputState::new(window, cx).placeholder(t("Adresse du serveur (ex. : thinkcentretc)")));
        let code_serveur = cx.new(|cx| InputState::new(window, cx).placeholder(t("Code de jumelage (6 chiffres)")));
        let heberge_prenom = cx.new(|cx| InputState::new(window, cx).placeholder(if anglais() { "First name" } else { "Prénom" }));
        let heberge_courriel = cx.new(|cx| InputState::new(window, cx).placeholder(if anglais() { "E-mail" } else { "Courriel" }));
        let heberge_adresse = cx.new(|cx| InputState::new(window, cx).placeholder(if anglais() { "Address (bob1234-srv.jasette.net)" } else { "Adresse (bob1234-srv.jasette.net)" }));
        let heberge_cle = cx.new(|cx| InputState::new(window, cx).placeholder(if anglais() { "Server key" } else { "Clé du serveur" }));
        let heberge_code = cx.new(|cx| InputState::new(window, cx).placeholder(if anglais() { "Code received by e-mail (6 digits)" } else { "Code reçu par courriel (6 chiffres)" }));
        let adresse_annexe = cx.new(|cx| InputState::new(window, cx).placeholder(t("Adresse du serveur (ex. : thinkcentretc)")));
        // Slack, GroupMe, IRC, Matrix, Mastodon, XMPP and Zulip (src/ouverts.rs).
        let ouverts = ouverts::EtatOuverts::new(window, cx);
        let code_annexe = cx.new(|cx| InputState::new(window, cx).placeholder(t("Code de jumelage (6 chiffres)")));
        cx.subscribe_in(&numero, window, |this, state, ev: &InputEvent, window, cx| {
            if let InputEvent::Change = ev {
                let texte = state.read(cx).value().trim().to_string();
                if texte != this.nouveau_texte {
                    this.nouveau_texte = texte;
                    // Messenger searches your friends and contacts; Google, the
                    // phone's contacts; only the service of the chosen chip.
                    this.chercher_nouveau();
                    cx.notify();
                }
            }
            if let InputEvent::PressEnter { .. } = ev {
                let n = state.read(cx).value().trim().to_string();
                if !n.is_empty() && !this.choix_nouveau.groupe {
                    this.commande(json!({"cmd": "new", "number": n}));
                    this.nouveau_ouvert = false;
                    this.numero.update(cx, |s, cx| s.set_value("", window, cx));
                    cx.notify();
                }
            }
        })
        .detach();
        cx.observe_window_activation(window, |this, window, cx| {
            this.active = window.is_window_active();
            // The window loses focus: the Private view locks again.
            if !this.active {
                this.verrouiller();
            }
            // Back in the window: the open conversation is read.
            if this.active
                && let Some(id) = this.choisie.clone()
            {
                this.marquer_lu(&id);
            }
            cx.notify();
        })
        .detach();

        let reglages = Reglages::charger();
        // The local cache: lists, messages and files already there, shown right away.
        let cache = cache::CacheLocal::charger(&source_cache(&reglages));
        let (pont, erreur) = match lancer_pont(&reglages, Service::GoogleMessages) {
            Ok(p) => (Some(p), None),
            Err(e) => (None, Some(format!("Pont introuvable : {e}"))),
        };
        let fenetre = window.window_handle();
        // Events from the bridge, the login window and notifications, every 50 ms.
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(Duration::from_millis(50)).await;
                let mut activer = false;
                let ok = this
                    .update(cx, |this, cx| {
                        // The recording timer and playback move along.
                        let mut change = this.vocal.is_some() || this.lecture.is_some();
                        // "…" indicators with no news for 6 s go away.
                        change |= this.ecrits_perimes();
                        // « Quoi de neuf ? » (What's new?): contacts' notes, music (every 5 s at most).
                        change |= this.notes_tic();
                        // Expired stories go away (every 30 s).
                        change |= this.stories_tic();
                        // Expired mutes go away (every 15 s).
                        change |= this.sourdine_tic();
                        let finie = this.lecture.as_mut().is_some_and(|l| !matches!(l.enfant.try_wait(), Ok(None)));
                        if finie {
                            this.lecture = None;
                        }
                        let pretes: Vec<_> = this.ondes_pretes.lock().map(|mut v| std::mem::take(&mut *v)).unwrap_or_default();
                        for (id, barres, duree) in pretes {
                            this.ondes.insert(id, (barres, duree));
                            change = true;
                        }
                        let apercus: Vec<_> = this.travaux_apercus.prets.lock().map(|mut v| std::mem::take(&mut *v)).unwrap_or_default();
                        for a in apercus {
                            match a {
                                apercu::Pret::Page(u, a) => {
                                    this.apercu_recu(format!("p{u}"), a.is_some());
                                    this.apercus.insert(u, a);
                                }
                                apercu::Pret::Image(u, p) => {
                                    this.apercu_recu(format!("i{u}"), p.is_some());
                                    this.images_apercu.insert(u, p);
                                }
                            }
                            change = true;
                        }
                        let lignes: Vec<Value> = this.pont.as_ref().map(|p| p.recevoir()).unwrap_or_default();
                        for l in lignes {
                            this.cache_sale |= touche_cache(&l);
                            this.nouvelle(l);
                            change = true;
                        }
                        if change {
                            this.fermer_notifs_lues();
                        }
                        change |= this.suivre_services();
                        // The Codes row at the top drops back 15 minutes after the
                        // last code: redrawn every 30 seconds until then.
                        if this.codes_en_haut.get() && this.codes_verifies.elapsed() >= Duration::from_secs(30) {
                            this.codes_verifies = Instant::now();
                            change = true;
                        }
                        // Phone contact photos: once Google is ready, then every 30 minutes.
                        if this.etat == Etat::Pret
                            && this.reglages.photos_contacts
                            && this.contacts_demandes.is_none_or(|t| t.elapsed() >= Duration::from_secs(30 * 60))
                        {
                            this.contacts_demandes = Some(Instant::now());
                            this.commande(json!({"cmd": "contacts"}));
                        }
                        for svc in SERVICES_META {
                            let lignes: Vec<Value> = this.meta(svc).pont.as_ref().map(|p| p.recevoir()).unwrap_or_default();
                            for mut l in lignes {
                                prefixer_meta(&mut l, svc);
                                this.cache_sale |= touche_cache(&l);
                                this.nouvelle_meta(svc, l);
                                change = true;
                            }
                            let retour = this.meta(svc).connexion.lock().ok().and_then(|mut r| r.take());
                            if let Some(r) = retour {
                                this.meta_mut(svc).connexion_ouverte = false;
                                match r {
                                    // X: the cookies wait for the X Chat code, asked on screen.
                                    Ok(mut v) if svc == Service::X => {
                                        if let Some(o) = v["cookies"].as_object_mut() {
                                            o.remove("jasette_pin");
                                        }
                                        this.cookies_x = Some(v["cookies"].take());
                                        this.ajout_service = Some(Service::X);
                                        this.section = Some(Section::Comptes);
                                    }
                                    Ok(v) if svc.ouvert() => this.ouverts_retour_fenetre(svc, v),
                                    Ok(v) if svc == Service::Snapchat => this.snap_retour_fenetre(v),
                                    Ok(v) => {
                                        this.meta_mut(svc).etat = Etat::Association;
                                        this.commande_svc(svc, json!({
                                            "cmd": "login", "cookies": v["cookies"], "platform": v["platform"]
                                        }));
                                    }
                                    Err(e) => {
                                        if svc == Service::Snapchat {
                                            this.snap.risque_accepte = false;
                                        }
                                        this.erreur = Some(e)
                                    }
                                }
                                change = true;
                            }
                        }
                        // Marks from the Jasette server (one queue per connection, shared by the services).
                        let mut marques = this.pont.as_ref().map(|p| p.recevoir_marques()).unwrap_or_default();
                        for svc in SERVICES_META {
                            if let Some(p) = this.meta(svc).pont.as_ref() {
                                marques.extend(p.recevoir_marques());
                            }
                        }
                        for n in marques {
                            this.marques_recues(n);
                            change = true;
                        }
                        // Deadlines from the Jasette server (§10 bis): the ✨ on the avatars.
                        let mut echeances = this.pont.as_ref().and_then(|p| p.recevoir_echeances());
                        for svc in SERVICES_META {
                            if let Some(v) = this.meta(svc).pont.as_ref().and_then(|p| p.recevoir_echeances()) {
                                echeances = Some(v);
                            }
                        }
                        if let Some(v) = echeances {
                            this.contexte.echeances_recues(&v);
                            change = true;
                        }
                        // Personal contact photos: arrived from the server, or uploaded.
                        let televersees: Vec<_> = this.photos_televersees.lock().map(|mut v| std::mem::take(&mut *v)).unwrap_or_default();
                        for (cle, google, r) in televersees {
                            this.photo_perso_televersee(&cle, google, r);
                            change = true;
                        }
                        let arrivees = this.pont.as_ref().is_some_and(|p| p.photos_nouvelles())
                            | SERVICES_META.iter().any(|s| this.meta(*s).pont.as_ref().is_some_and(|p| p.photos_nouvelles()));
                        if this.suivre_annexes() {
                            change = true;
                        }
                        if arrivees || this.photos_perso_a_faire {
                            this.photos_perso_a_faire = false;
                            this.maj_photos_perso();
                            change = true;
                        }
                        change |= this.prive_tic();
                        // The assistants' tile: the last that wrote, otherwise the one chosen for continuity.
                        let choisie = this.contexte.service.as_deref().and_then(ia::Ia::de_cle).or_else(|| {
                            this.contexte.cle.as_deref().filter(|_| this.contexte.actif == Some(true)).and_then(ia::Ia::de_prefixe)
                        });
                        let derniere = this.convs.iter().filter(|c| c.id.starts_with("y:")).max_by_key(|c| c.time).and_then(|c| ia::Ia::de_conv(&c.id));
                        change |= ia::regler(choisie, derniere);
                        // The local cache: at most every 5 seconds, off the UI thread.
                        if this.cache_sale && this.cache_ecrit.elapsed() >= Duration::from_secs(5) {
                            this.garder_cache();
                        }
                        // The cache of marked conversations, and their ghosts.
                        if change || !this.fantomes_faits {
                            this.fantomes_faits = true;
                            this.maj_cache_marques();
                            change = true;
                        }
                        let retour = this.connexion.lock().ok().and_then(|mut r| r.take());
                        if let Some(r) = retour {
                            this.connexion_ouverte = false;
                            match r {
                                Ok(v) => {
                                    this.etat = Etat::Association;
                                    this.commande(json!({"cmd": "google", "cookies": v["cookies"], "botguard": v["botguard"].as_str().unwrap_or_default()}));
                                }
                                Err(e) => this.erreur = Some(e),
                            }
                            change = true;
                        }
                        #[cfg(target_os = "linux")]
                        for g in notifs::gestes() {
                            activer |= this.geste_notif(g);
                            change = true;
                        }
                        if change {
                            this.demander_apercus();
                            cx.notify();
                        }
                    })
                    .is_ok();
                if !ok {
                    break;
                }
                if activer {
                    let _ = cx.update_window(fenetre, |_, window, _| window.activate_window());
                }
            }
        })
        .detach();

        let mut jasette = Self {
            pont,
            etat: Etat::Demarrage,
            qr: None,
            emoji: None,
            connexion: Arc::new(Mutex::new(None)),
            connexion_ouverte: false,
            messenger: CompteMeta::lancer(Service::Messenger, &reglages),
            instagram: CompteMeta::lancer(Service::Instagram, &reglages),
            threads: CompteMeta::lancer(Service::Threads, &reglages),
            whatsapp: CompteMeta::lancer(Service::WhatsApp, &reglages),
            signal: CompteMeta::lancer(Service::Signal, &reglages),
            x: CompteMeta::lancer(Service::X, &reglages),
            telegram: CompteMeta::lancer(Service::Telegram, &reglages),
            bluesky: CompteMeta::lancer(Service::Bluesky, &reglages),
            discord: CompteMeta::lancer(Service::Discord, &reglages),
            reddit: CompteMeta::lancer(Service::Reddit, &reglages),
            tiktok: CompteMeta::lancer(Service::TikTok, &reglages),
            linkedin: CompteMeta::lancer(Service::LinkedIn, &reglages),
            snapchat: CompteMeta::lancer(Service::Snapchat, &reglages),
            snap: Default::default(),
            imessage: CompteMeta::lancer(Service::IMessage, &reglages),
            claude: CompteMeta::lancer(Service::Claude, &reglages),
            slack: CompteMeta::lancer(Service::Slack, &reglages),
            groupme: CompteMeta::lancer(Service::GroupMe, &reglages),
            irc: CompteMeta::lancer(Service::Irc, &reglages),
            matrix: CompteMeta::lancer(Service::Matrix, &reglages),
            mastodon: CompteMeta::lancer(Service::Mastodon, &reglages),
            xmpp: CompteMeta::lancer(Service::Xmpp, &reglages),
            zulip: CompteMeta::lancer(Service::Zulip, &reglages),
            ouverts,
            ajout_service: None,
            telephone_wa,
            cookies_x: None,
            messenger_par_facebook: false,
            code_x,
            etape_tg: None,
            indice_tg: None,
            api_tg: None,
            telephone_tg,
            code_tg,
            mdp_tg,
            api_id_tg,
            api_hash_tg,
            ident_bs,
            mdp_bs,
            jeton_dc,
            qr_lu_dc: None,
            besoin_nip: false,
            nip,
            note_saisie,
            notes: Default::default(),
            stories: Default::default(),
            plus_anciens: cache.fils.iter().map(|(k, f)| (k.clone(), f.more)).collect(),
            messages: cache.fils.into_iter().map(|(k, f)| (k, f.items)).collect(),
            services_connus: cache.convs.iter().chain(&cache.archives).map(|c| service_de(&c.id)).collect(),
            google_absent: false,
            convs: cache.convs,
            archives: cache.archives,
            archives_chargees: false,
            choisie: None,
            chargement: None,
            frais: HashSet::new(),
            cache_sale: false,
            cache_ecrit: Instant::now(),
            erreur,
            vue: Vue::Tout,
            non_lus_seulement: false,
            anciennes_montrees: false,
            recherche_ouverte: false,
            nouveau_ouvert: false,
            banniere_fermee: false,
            recherche,
            numero,
            choix_nouveau: nouveau::ChoixNouveau::default(),
            nom_groupe,
            groupe_neuf: nouveau::GroupeNeuf::default(),
            groupe_attendu: None,
            filtre: String::new(),
            saisie,
            defile: ScrollHandle::new(),
            defil_liste: ScrollHandle::new(),
            descendre: false,
            descendre_doux: false,
            envoi_seq: 0,
            emojis_ouverts: false,
            menu_avatar: false,
            menu_conv: false,
            mood_feuille: None,
            menu_rail: None,
            haut_rail: Rc::new(std::cell::Cell::new(0.)),
            modale_services: false,
            cache_groupes: Default::default(),
            groupe_ouvert: None,
            menu_groupe: None,
            modale_classer: None,
            modale_sourdine: None,
            spam: Default::default(),
            poubelle_vider: false,
            dernier_tic_sourdine: None,
            codes_en_haut: Default::default(),
            codes_verifies: Instant::now(),
            reorganiser: false,
            retro_replie: [false; 2],
            confirmer_suppression: false,
            nouveau_texte: String::new(),
            resultats_meta: Vec::new(),
            resultats_compte: HashMap::new(),
            details_heures: reglages.heures_messages,
            galerie: None,
            galerie_onglet: 0,
            galerie_chargee: false,
            apercu: None,
            avatar_google: None,
            emoji_groupe: "Smileys",
            emoji_recherche,
            emoji_filtre: String::new(),
            indication: String::new(),
            vocal: None,
            lecture: None,
            ondes: HashMap::new(),
            ondes_demandees: HashSet::new(),
            pauses: HashMap::new(),
            ondes_pretes: Arc::new(Mutex::new(Vec::new())),
            presences: HashMap::new(),
            ecrits: HashMap::new(),
            memoire_sons: Default::default(),
            apercus: HashMap::new(),
            images_apercu: HashMap::new(),
            travaux_apercus: Arc::new(apercu::Travaux::default()),
            apercus_en_cours: HashSet::new(),
            apercus_echecs: HashMap::new(),
            medias: cache.medias,
            demandes: HashSet::new(),
            echecs: HashSet::new(),
            ouvrir_apres: HashSet::new(),
            originaux: HashMap::new(),
            avatars: cache.avatars,
            auteurs: HashMap::new(),
            fantomes: Vec::new(),
            attention: HashSet::new(),
            confirmer_tout_lu: None,
            serveur_ouvert: None,
            fantomes_faits: false,
            photos_numeros: HashMap::new(),
            photos_noms: HashMap::new(),
            contacts_tel: Vec::new(),
            fiche: None,
            fiche_groupe: None,
            fiche_recherche,
            fiche_nom,
            photos_perso: HashMap::new(),
            photos_perso_a_faire: true,
            photos_televersees: Default::default(),
            contacts_demandes: None,
            etats_depuis: HashMap::new(),
            serveur_perdu: None,
            resume_vu: None,
            details_serveur: false,
            mosaiques: HashMap::new(),
            reglages,
            suivi_marques: pont::SuiviMarques::default(),
            serveur_occupe: false,
            mcp: None,
            mcp_occupe: false,
            mcp_erreur: None,
            contexte: Default::default(),
            contexte_ia: "claude".into(),
            contexte_cle,
            brouillon_contexte: None,
            accueil_google: false,
            accueil_autonome: false,
            choix_client: false,
            copie: None,
            code_jumelage: None,
            funnel: None,
            funnel_occupe: false,
            funnel_erreur: None,
            appareils: Vec::new(),
            verif_client: None,
            adresse_serveur,
            code_serveur,
            heberge_choisi: false,
            heberge_demande: None,
            heberge_prenom,
            heberge_courriel,
            heberge_code,
            heberge_jumelage: None,
            heberge_deja: false,
            heberge_adresse,
            heberge_cle,
            adresse_annexe,
            code_annexe,
            ajout_annexe: false,
            verif_annexe: None,
            etats_annexes: Vec::new(),
            section: None,
            ajout_compte: false,
            active: window.is_window_active(),
            #[cfg(target_os = "linux")]
            reponses_notif: HashMap::new(),
            fil_cherche_ouvert: false,
            fil_cherche,
            fil_requete: String::new(),
            fil_trouves: Vec::new(),
            fil_courant: None,
            fil_plus_loin: false,
            fil_tours: 0,
            cible: None,
            a_defiler: None,
            surligne: None,
            positions: Rc::new(RefCell::new(HashMap::new())),
            recherche_seq: 0,
            requete_globale: String::new(),
            resultats_msgs: Vec::new(),
            barre_reactions: None,
            survol_bulle: None,
            appui: None,
            appui_seq: 0,
            appui_depart: None,
            texte_copie: None,
            code_copie: None,
            reaction_cible: None,
            focus_page: cx.focus_handle(),
            prive: prive::EtatPrive::charger(),
            maj: EtatMaj::charger(),
            options,
        };
        // The local cache already shows a list: the first conversation opens
        // right away (its cached messages; the bridge's answer will merge in).
        if let Some(id) = jasette.premiere_de_boite() {
            jasette.choisir(id);
        }
        jasette.demarrer_prive();
        jasette.maj_demarrage(cx);
        jasette
    }

    /// A command for the bridge of the targeted conversation's (or attachment's) service.
    fn commande(&self, mut v: Value) {
        if let Some(svc) = deprefixer_meta(&mut v) {
            self.commande_svc(svc, v);
        } else if let Some(p) = &self.pont {
            p.envoyer(&v);
        }
    }

    /// A command for a specific service's bridge (ids already unprefixed).
    fn commande_svc(&self, svc: Service, v: Value) {
        let cmd = v.get("cmd").and_then(Value::as_str).unwrap_or_default();
        if !svc.accepte(cmd) || !svc.ouvert_accepte(cmd) {
            return;
        }
        let pont = if svc == Service::GoogleMessages { self.pont.as_ref() } else { self.meta(svc).pont.as_ref() };
        if let Some(p) = pont {
            p.envoyer(&v);
        }
    }

    fn commande_meta(&self, v: Value) {
        self.commande_svc(Service::Messenger, v);
    }

    /// The account of a service other than Google (Google: Messenger's, never asked).
    fn meta(&self, svc: Service) -> &CompteMeta {
        match svc {
            Service::Instagram => &self.instagram,
            Service::Threads => &self.threads,
            Service::WhatsApp => &self.whatsapp,
            Service::Signal => &self.signal,
            Service::X => &self.x,
            Service::Telegram => &self.telegram,
            Service::Bluesky => &self.bluesky,
            Service::Discord => &self.discord,
            Service::Reddit => &self.reddit,
            Service::TikTok => &self.tiktok,
            Service::LinkedIn => &self.linkedin,
            Service::Snapchat => &self.snapchat,
            Service::IMessage => &self.imessage,
            Service::Claude => &self.claude,
            Service::Slack => &self.slack,
            Service::GroupMe => &self.groupme,
            Service::Irc => &self.irc,
            Service::Matrix => &self.matrix,
            Service::Mastodon => &self.mastodon,
            Service::Xmpp => &self.xmpp,
            Service::Zulip => &self.zulip,
            Service::Messenger | Service::GoogleMessages => &self.messenger,
        }
    }

    fn meta_mut(&mut self, svc: Service) -> &mut CompteMeta {
        match svc {
            Service::Instagram => &mut self.instagram,
            Service::Threads => &mut self.threads,
            Service::WhatsApp => &mut self.whatsapp,
            Service::Signal => &mut self.signal,
            Service::X => &mut self.x,
            Service::Telegram => &mut self.telegram,
            Service::Bluesky => &mut self.bluesky,
            Service::Discord => &mut self.discord,
            Service::Reddit => &mut self.reddit,
            Service::TikTok => &mut self.tiktok,
            Service::LinkedIn => &mut self.linkedin,
            Service::Snapchat => &mut self.snapchat,
            Service::IMessage => &mut self.imessage,
            Service::Claude => &mut self.claude,
            Service::Slack => &mut self.slack,
            Service::GroupMe => &mut self.groupme,
            Service::Irc => &mut self.irc,
            Service::Matrix => &mut self.matrix,
            Service::Mastodon => &mut self.mastodon,
            Service::Xmpp => &mut self.xmpp,
            Service::Zulip => &mut self.zulip,
            Service::Messenger | Service::GoogleMessages => &mut self.messenger,
        }
    }

    /// The services other than Google that exist here (bridge present, or offered by the server).
    fn services_presents(&self) -> Vec<Service> {
        self.reglages.services_ordonnes().into_iter().filter(|s| *s != Service::GoogleMessages && !self.meta(*s).absent).collect()
    }

    /// A service's state, Google included.
    fn etat_de(&self, svc: Service) -> Etat {
        if svc == Service::GoogleMessages { self.etat } else { self.meta(svc).etat }
    }

    /// Tracks service states for the Accounts summary: since when
    /// each is in its state, those seen connected, the server reachable or
    /// not. True if the summary changes (it also changes with time: 30 s).
    fn suivre_services(&mut self) -> bool {
        let maintenant = Instant::now();
        for svc in std::iter::once(Service::GoogleMessages).chain(SERVICES_META) {
            let etat = self.etat_de(svc);
            if self.etats_depuis.get(&svc).is_none_or(|(e, _)| *e != etat) {
                self.etats_depuis.insert(svc, (etat, maintenant));
            }
            if etat == Etat::Pret {
                self.services_connus.insert(svc);
            }
        }
        if self.pont.as_ref().and_then(|p| p.serveur_joignable()) == Some(false) {
            self.serveur_perdu.get_or_insert(maintenant);
        } else {
            self.serveur_perdu = None;
        }
        let resume = Some(self.resume());
        let change = resume != self.resume_vu;
        self.resume_vu = resume;
        change
    }

    /// The services summary. Only counts services seen connected
    /// (in this session, or with conversations kept in
    /// cache), offered by the server and not hidden: a service never
    /// linked (Bluesky never set up) isn't a problem. A
    /// (re)connection is only one after 30 s, so it doesn't flicker.
    fn resume(&self) -> Resume {
        if self.serveur_perdu.is_some_and(|t| t.elapsed() >= Duration::from_secs(10)) {
            return Resume::Injoignable;
        }
        let mut soucis = Vec::new();
        let mut en_cours = false;
        for svc in std::iter::once(Service::GoogleMessages).chain(self.services_presents()) {
            if !self.services_connus.contains(&svc) || self.reglages.service_cache(svc) {
                continue;
            }
            let pont = if svc == Service::GoogleMessages { self.pont.as_ref() } else { self.meta(svc).pont.as_ref() };
            if pont.is_none() {
                soucis.push((svc, Souci::PontArrete));
                continue;
            }
            let etat = self.etat_de(svc);
            let long = self
                .etats_depuis
                .get(&svc)
                .is_some_and(|(e, depuis)| *e == etat && depuis.elapsed() >= Duration::from_secs(30));
            match etat {
                Etat::Pret | Etat::Association => {}
                Etat::NonAssocie => soucis.push((svc, Souci::NonConnecte)),
                _ if !long => en_cours = true,
                Etat::TelephoneHorsLigne => soucis.push((svc, Souci::NonConnecte)),
                Etat::Demarrage | Etat::Connexion | Etat::Reconnexion => soucis.push((svc, Souci::Reconnexion)),
            }
        }
        if !soucis.is_empty() {
            Resume::Soucis(soucis)
        } else if en_cours {
            Resume::Verification
        } else {
            Resume::ToutVaBien
        }
    }

    /// Removes from the screen everything that comes from a service (logout).
    fn oublier_service(&mut self, svc: Service) {
        // Disconnected on purpose: its absence is no longer a problem.
        self.services_connus.remove(&svc);
        self.convs.retain(|c| service_de(&c.id) != svc);
        self.archives.retain(|c| service_de(&c.id) != svc);
        if self.choisie.as_deref().is_some_and(|c| service_de(c) == svc) {
            self.choisie = None;
        }
    }

    /// Events from a Meta bridge (ids already prefixed).
    fn nouvelle_meta(&mut self, svc: Service, v: Value) {
        // Snapchat: its stop states and bilingual texts (src/snapchat.rs).
        let v = if svc == Service::Snapchat {
            match self.snap_evenement(v) {
                Some(v) => v,
                None => return,
            }
        } else {
            v
        };
        // Networks, encryption, OAuth, the channel directory (src/ouverts.rs).
        if (svc.ouvert() || svc.annuaire()) && self.ouverts_evenement(svc, &v) {
            return;
        }
        match v.get("ev").and_then(Value::as_str).unwrap_or_default() {
            "state" => {
                let avant = self.meta(svc).etat;
                let etat = match v.get("state").and_then(Value::as_str).unwrap_or_default() {
                    "unpaired" => Etat::NonAssocie,
                    "pairing" => Etat::Association,
                    "connecting" => Etat::Connexion,
                    "ready" => {
                        if avant != Etat::Pret {
                            self.commande_svc(svc, json!({"cmd": "conversations", "count": 50}));
                            self.service_pret(svc);
                        }
                        self.ajout_compte = false;
                        // Not the form of one more account: it closes by itself.
                        if self.ajout_service == Some(svc) && self.ouverts.ajout_vers.is_none() {
                            self.ajout_service = None;
                        }
                        if svc == Service::X {
                            self.cookies_x = None;
                        }
                        Etat::Pret
                    }
                    "reconnecting" => Etat::Reconnexion,
                    // iMessage: a macOS permission is missing on the Mac (Full Disk Access…).
                    "permission" => {
                        let cle = if anglais() { "text_en" } else { "text" };
                        if let Some(texte) = v.get(cle).or(v.get("text")).and_then(Value::as_str) {
                            self.erreur = Some(format!("{} : {texte}", svc.court()));
                        }
                        Etat::Connexion
                    }
                    _ => avant,
                };
                if etat != Etat::Pret {
                    // The bridge no longer listens: its presence is worthless now.
                    self.presences.retain(|id, _| service_de(id) != svc);
                }
                let m = self.meta_mut(svc);
                m.etat = etat;
                // The pairing code is no longer needed once connected or abandoned.
                if matches!(etat, Etat::Pret | Etat::NonAssocie) {
                    m.qr = None;
                    m.code = None;
                    if svc == Service::Telegram {
                        self.etape_tg = None;
                        self.indice_tg = None;
                    }
                    if svc == Service::Discord {
                        self.qr_lu_dc = None;
                    }
                }
                if etat == Etat::NonAssocie {
                    self.convs.retain(|c| service_de(&c.id) != svc);
                    self.archives.retain(|c| service_de(&c.id) != svc);
                    // The account is gone: its messages too (and from the local cache).
                    self.messages.retain(|id, _| service_de(id) != svc);
                }
            }
            "paired" => {
                let m = self.meta_mut(svc);
                m.etat = Etat::Connexion;
                m.qr = None;
                m.code = None;
            }
            // WhatsApp and Signal pairing: a renewed QR, or
            // (WhatsApp) the code to type on the phone, which replaces the QRs.
            // Discord: the QR code was scanned; it remains to confirm on the phone.
            "qr_scanned" => {
                self.qr_lu_dc = Some(v.get("name").and_then(Value::as_str).unwrap_or_default().to_string());
            }
            "qr" => {
                if svc == Service::Discord {
                    self.qr_lu_dc = None;
                }
                if let Some(data) = v.get("data").or(v.get("code")).and_then(Value::as_str) {
                    let m = self.meta_mut(svc);
                    m.qr = qrcode::QrCode::new(data.as_bytes()).ok();
                    m.code = None;
                }
            }
            "pair_code" => {
                if let Some(code) = v.get("code").and_then(Value::as_str) {
                    let m = self.meta_mut(svc);
                    m.code = Some(code.to_string());
                    m.qr = None;
                }
            }
            "account" => {
                let m = self.meta_mut(svc);
                m.nom = v.get("name").and_then(Value::as_str).map(str::to_string);
                m.adresse = adresse_compte(&v);
            }
            // Telegram: the next login step (received code, password).
            "login_step" => {
                let etape = v.get("step").and_then(Value::as_str).map(str::to_string);
                if etape.as_deref() == Some("password") {
                    if let Some(h) = v.get("hint").and_then(Value::as_str) {
                        self.indice_tg = Some(h.to_string());
                    }
                } else {
                    self.indice_tg = None;
                }
                self.etape_tg = etape;
                self.meta_mut(svc).qr = None;
            }
            // Telegram: is the application (api_id, api_hash) set?
            "api" => self.api_tg = v.get("set").and_then(Value::as_bool),
            "avatar_moi" => self.meta_mut(svc).avatar = v.get("path").and_then(Value::as_str).map(|p| carre(PathBuf::from(p))),
            "history_pin" => {
                if v.get("needed").and_then(Value::as_bool) == Some(true) {
                    self.besoin_nip = true;
                } else if v.get("ok").and_then(Value::as_bool) == Some(true) {
                    self.besoin_nip = false;
                } else if let Some(texte) = v.get("text").and_then(Value::as_str) {
                    self.erreur = Some(format!("Messenger : {texte}"));
                }
            }
            "search" => {
                if v.get("query").and_then(Value::as_str) == Some(self.nouveau_texte.as_str()) {
                    // Each service's results add up (prefixed ids).
                    self.resultats_meta.retain(|(id, _)| service_de(id) != svc);
                    self.resultats_compte.retain(|id, _| service_de(id) != svc);
                    if let Some(a) = v["items"].as_array() {
                        self.resultats_compte.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("account")?.as_str()?.to_string()))
                        }));
                        self.resultats_meta.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("name")?.as_str()?.to_string()))
                        }));
                    }
                }
            }
            "search_messages" => {
                if !self.requete_globale.is_empty()
                    && v.get("query").and_then(Value::as_str) == Some(self.requete_globale.as_str())
                {
                    let items = v["items"]
                        .as_array()
                        .map(|a| {
                            a.iter()
                                .filter_map(|x| {
                                    let champ = |k: &str| x.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                                    Some(Trouve {
                                        conv: x.get("conv")?.as_str()?.to_string(),
                                        id: x.get("id")?.as_str()?.to_string(),
                                        text: champ("text"),
                                        sender: champ("sender"),
                                        time: x.get("time").and_then(Value::as_i64).unwrap_or(0),
                                        from_me: x.get("from_me").or(x.get("fromMe")).and_then(Value::as_bool).unwrap_or(false),
                                    })
                                })
                                .collect()
                        })
                        .unwrap_or_default();
                    self.ajouter_trouves(svc, items);
                }
            }
            "presence" => self.presence_recue(&v),
            // « Quoi de neuf ? » (src/notes.rs).
            "note_moi" => self.note_moi_recue(svc, &v),
            "note_result" => self.note_resultat_recu(svc, &v),
            "notes" if svc == Service::Instagram => self.notes_contacts_recues(&v),
            "stories" if matches!(svc, Service::Instagram | Service::Messenger) => self.stories_recues(svc, &v),
            "hello" | "e2ee" => {}
            // A bridge from before global search: it doesn't know it, that's not a failure.
            "error" if v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("search_messages")) => {}
            // The Jasette server doesn't offer this service: it is absent, without error
            // (Messenger and Instagram too: a server may serve iMessage only).
            "error"
                if v.get("where").and_then(Value::as_str) == Some("serveur")
                    && v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("n'offre pas") || t.contains("non offert")) =>
            {
                let m = self.meta_mut(svc);
                m.absent = true;
                m.etat = Etat::NonAssocie;
                if self.ajout_service == Some(svc) {
                    self.ajout_service = None;
                }
            }
            "error" => {
                if let Some(texte) = v.get("text").and_then(Value::as_str) {
                    // No red error for a service never connected, except
                    // while it's being linked (add screen or window open).
                    let m = self.meta(svc);
                    // A failed deletion always shows: the conversation reappears.
                    let suppression = v.get("where").and_then(Value::as_str) == Some("delete");
                    if suppression || m.deja_connu(svc) || m.connexion_ouverte || self.ajout_service == Some(svc) {
                        self.erreur = Some(format!("{} : {texte}", svc.court()));
                    } else {
                        eprintln!("jasette : {} : {texte}", svc.court());
                    }
                }
            }
            // This service's bridge stopped: don't stay "pairing".
            "pont_ferme" => {
                let m = self.meta_mut(svc);
                let connu = m.deja_connu(svc);
                m.pont = None;
                m.etat = Etat::NonAssocie;
                m.qr = None;
                m.code = None;
                if connu || self.ajout_service == Some(svc) {
                    self.erreur = Some(format!("{} : {}", svc.court(), t("le pont s'est arrêté. Relancez Jasette pour réessayer.")));
                } else {
                    eprintln!("jasette : {} : le pont s'est arrêté", svc.court());
                }
            }
            _ => self.nouvelle(v),
        }
    }

    /// Connects a service other than Google. Messenger, Instagram and X: the
    /// login window (on this machine, even through a Jasette server),
    /// whose cookies come back through `connexion`. WhatsApp and Signal:
    /// the pairing screen, with the bridge's QRs (or the server's replay).
    fn connecter_meta(&mut self, svc: Service) {
        // Slack, GroupMe and the open protocols: their screen (src/ouverts.rs).
        if svc.ouvert() {
            self.ouverts_connecter(svc);
            return;
        }
        // Snapchat (experimental): the warning first (src/snapchat.rs).
        if svc == Service::Snapchat {
            self.snap_connecter();
            return;
        }
        // Telegram, Bluesky and Discord: their screen (number and code, QR code,
        // handle and app password, or token); nothing is sent yet.
        // iMessage: signed in on the Mac running its Jasette server; nothing to do here.
        if svc == Service::IMessage {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            return;
        }
        if matches!(svc, Service::Telegram | Service::Bluesky | Service::Discord) {
            self.erreur = None;
            self.qr_lu_dc = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            self.etape_tg = None;
            self.indice_tg = None;
            let m = self.meta_mut(svc);
            m.qr = None;
            m.code = None;
            return;
        }
        if matches!(svc, Service::WhatsApp | Service::Signal) {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            let m = self.meta_mut(svc);
            m.qr = None;
            m.code = None;
            self.commande_svc(svc, json!({"cmd": "pair"}));
            return;
        }
        if svc == Service::X {
            self.ajout_service = Some(Service::X);
            self.section = Some(Section::Comptes);
            self.cookies_x = None;
        }
        if self.meta(svc).connexion_ouverte {
            return;
        }
        // TikTok (experimental): the card first, with the risk; its button opens the window.
        if svc == Service::TikTok && !(self.ajout_service == Some(svc) && self.section == Some(Section::Comptes)) {
            self.erreur = None;
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
            return;
        }
        // Reddit, LinkedIn, TikTok and Threads: the site's window; its cookies go to the bridge through `login`.
        if matches!(svc, Service::Reddit | Service::TikTok | Service::LinkedIn | Service::Threads) {
            self.ajout_service = Some(svc);
            self.section = Some(Section::Comptes);
        }
        let (nom, option) = match svc {
            Service::Instagram => ("jasette-connexion-meta.py", "--instagram"),
            Service::X => ("jasette-connexion-x.py", "--sans-code"),
            Service::Reddit => ("jasette-connexion-reddit.py", "--reddit"),
            Service::TikTok => ("jasette-connexion-tiktok.py", "--tiktok"),
            Service::LinkedIn => ("jasette-connexion-linkedin.py", "--linkedin"),
            Service::Threads => ("jasette-connexion-threads.py", "--threads"),
            _ if std::mem::take(&mut self.messenger_par_facebook) => ("jasette-connexion-meta.py", "--facebook"),
            _ => ("jasette-connexion-meta.py", "--messenger"),
        };
        let Some(script) = script_connexion_nomme(nom) else {
            self.erreur = Some(format!("{nom} introuvable"));
            return;
        };
        self.erreur = None;
        self.meta_mut(svc).connexion_ouverte = true;
        let retour = self.meta(svc).connexion.clone();
        std::thread::spawn(move || {
            let res = commande_fenetre_connexion()
                .arg(&script)
                .arg(option)
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::inherit())
                .output();
            let r = match res {
                Ok(out) => {
                    let texte = String::from_utf8_lossy(&out.stdout);
                    match texte.lines().rev().find_map(|l| serde_json::from_str::<Value>(l).ok()) {
                        Some(v) if v.get("cookies").is_some() => Ok(v),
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

    /// WhatsApp: « Associer avec un numéro de téléphone » → a code to type on the phone.
    fn associer_par_numero(&mut self, cx: &mut Context<Self>) {
        let brut = self.telephone_wa.read(cx).value().trim().to_string();
        let chiffres: String = brut.chars().filter(char::is_ascii_digit).collect();
        if chiffres.len() < 8 || !est_numero(&brut) {
            self.erreur = Some(t("Entrez le numéro complet, avec l'indicatif du pays (ex. : +1 514 555 1234).").into());
            return;
        }
        self.erreur = None;
        self.whatsapp.code = None;
        self.commande_svc(Service::WhatsApp, json!({"cmd": "pair_phone", "number": format!("+{chiffres}")}));
    }

    /// Bluesky: the handle and app password. The bridge only keeps
    /// the session tokens (session.json, 0600), never the password.
    fn bs_connecter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let ident = self.ident_bs.read(cx).value().trim().to_string();
        let mdp = self.mdp_bs.read(cx).value().trim().to_string();
        if ident.is_empty() || mdp.is_empty() {
            self.erreur = Some(t("Entrez votre identifiant Bluesky et un mot de passe d'app.").into());
            return;
        }
        self.erreur = None;
        self.mdp_bs.update(cx, |s, cx| s.set_value("", window, cx));
        self.bluesky.etat = Etat::Association;
        self.commande_svc(Service::Bluesky, json!({"cmd": "login", "number": ident, "password": mdp}));
    }

    /// Discord: QR code login, to scan in the phone's Discord app
    /// (Settings → Scan QR Code).
    fn dc_qr(&mut self) {
        self.erreur = None;
        self.qr_lu_dc = None;
        self.discord.qr = None;
        self.discord.etat = Etat::Association;
        self.commande_svc(Service::Discord, json!({"cmd": "pair"}));
    }

    /// Discord: the account token, pasted by hand. Only the bridge keeps it
    /// (session.json, 0600).
    fn dc_connecter_jeton(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let jeton: String = self.jeton_dc.read(cx).value().trim().trim_matches('"').to_string();
        if jeton.len() < 50 || jeton.contains(char::is_whitespace) {
            self.erreur = Some(t("Collez le jeton de votre compte Discord (une longue suite de lettres et de chiffres, avec deux points).").into());
            return;
        }
        self.erreur = None;
        self.jeton_dc.update(cx, |s, cx| s.set_value("", window, cx));
        self.discord.qr = None;
        self.discord.etat = Etat::Association;
        self.commande_svc(Service::Discord, json!({"cmd": "login", "token": jeton}));
    }

    /// Telegram: the number → Telegram sends a code in the app (or by SMS).
    fn tg_envoyer_numero(&mut self, cx: &mut Context<Self>) {
        let brut = self.telephone_tg.read(cx).value().trim().to_string();
        let chiffres: String = brut.chars().filter(char::is_ascii_digit).collect();
        if chiffres.len() < 8 || !est_numero(&brut) {
            self.erreur = Some(t("Entrez le numéro complet, avec l'indicatif du pays (ex. : +1 514 555 1234).").into());
            return;
        }
        self.erreur = None;
        self.telegram.qr = None;
        self.telegram.etat = Etat::Association;
        self.commande_svc(Service::Telegram, json!({"cmd": "login", "number": format!("+{chiffres}")}));
    }

    /// Telegram: the received code.
    fn tg_envoyer_code(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let code: String = self.code_tg.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if code.len() < 4 {
            self.erreur = Some(t("Entrez le code reçu dans Telegram.").into());
            return;
        }
        self.erreur = None;
        self.code_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.etape_tg = Some("attente".into());
        self.commande_svc(Service::Telegram, json!({"cmd": "login_code", "code": code}));
    }

    /// Telegram: the password (two-step verification).
    fn tg_envoyer_mdp(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let mdp = self.mdp_tg.read(cx).value().to_string();
        if mdp.is_empty() {
            return;
        }
        self.erreur = None;
        self.mdp_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.etape_tg = Some("attente".into());
        self.commande_svc(Service::Telegram, json!({"cmd": "login_password", "password": mdp}));
    }

    /// Telegram: QR code login (Settings → Devices → Link Desktop Device).
    fn tg_qr(&mut self) {
        self.erreur = None;
        self.etape_tg = None;
        self.telegram.etat = Etat::Association;
        self.commande_svc(Service::Telegram, json!({"cmd": "pair"}));
    }

    /// Telegram: the api_id and api_hash of the user's application
    /// (my.telegram.org). Kept by the bridge only (api.json, 0600).
    fn tg_enregistrer_api(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let id = self.api_id_tg.read(cx).value().trim().to_string();
        let hash = self.api_hash_tg.read(cx).value().trim().to_lowercase();
        let id_ok = !id.is_empty() && id.len() <= 12 && id.chars().all(|c| c.is_ascii_digit());
        let hash_ok = hash.len() == 32 && hash.chars().all(|c| c.is_ascii_hexdigit());
        if !id_ok || !hash_ok {
            self.erreur = Some(t("L'api_id est un nombre et l'api_hash a 32 caractères (lettres a-f et chiffres).").into());
            return;
        }
        self.erreur = None;
        self.api_hash_tg.update(cx, |s, cx| s.set_value("", window, cx));
        self.commande_svc(Service::Telegram, json!({"cmd": "api", "api_id": id, "api_hash": hash}));
    }

    /// Telegram: the explanation and the application fields (api_id, api_hash).
    fn bloc_api_telegram(&self, cx: &mut Context<Self>) -> Div {
        let regle = self.api_tg == Some(true);
        div()
            .w_full()
            .flex()
            .flex_col()
            .gap(px(8.))
            .px(px(16.))
            .pb(px(13.))
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte)
                    .child(t("Telegram demande à chaque application son propre identifiant. Créez le vôtre, gratuitement : connectez-vous sur my.telegram.org avec votre numéro, ouvrez « API development tools », remplissez le formulaire (nom et nom court au choix), puis copiez ici l'api_id et l'api_hash. Ils restent sur cet appareil (ou sur votre serveur Jasette).")),
            )
            .child(
                div()
                    .id("tg-mytelegram")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(4.))
                    .text_size(px(13.))
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .child(icone("external-link", 14., th().accent))
                    .child("my.telegram.org")
                    .on_click(|_, _, _| ouvrir_adresse("https://my.telegram.org/apps")),
            )
            .when(regle, |d| {
                d.child(div().text_size(px(12.)).text_color(th().texte_pale).child(t("Application réglée. Pour la changer, entrez un autre api_id et api_hash.")))
            })
            .child(
                div()
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(champ_surface().w(px(110.)).flex_none().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.api_id_tg).appearance(false)))
                    .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.api_hash_tg).appearance(false)))
                    .child(bouton_texte("tg-api", t("Enregistrer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                        this.tg_enregistrer_api(window, cx);
                        cx.notify();
                    }))),
            )
    }

    /// X: sends the x.com cookies and the X Chat code to the bridge (only one try).
    fn envoyer_code_x(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let code = self.code_x.read(cx).value().trim().to_string();
        if code.len() != 4 || !code.chars().all(|c| c.is_ascii_digit()) {
            self.erreur = Some(t("Le code X Chat est fait de 4 chiffres.").into());
            return;
        }
        let Some(cookies) = self.cookies_x.take() else { return };
        self.erreur = None;
        self.code_x.update(cx, |s, cx| s.set_value("", window, cx));
        self.x.etat = Etat::Association;
        self.commande_svc(Service::X, json!({"cmd": "login", "cookies": cookies, "pin": code}));
    }

    fn conv(&self, id: &str) -> Option<&Conv> {
        self.convs.iter().chain(self.archives.iter()).chain(self.fantomes.iter()).find(|c| c.id == id)
    }

    /// A marked conversation that isn't loaded: shown from the cache.
    fn est_fantome(&self, id: &str) -> bool {
        self.fantomes.iter().any(|c| c.id == id)
    }

    /// The service is ready or connecting: its conversations
    /// are coming ("loading…" rather than "disconnected").
    fn service_en_route(&self, svc: Service) -> bool {
        if svc == Service::GoogleMessages {
            return matches!(self.etat, Etat::Pret | Etat::Connexion | Etat::Reconnexion | Etat::Demarrage);
        }
        let m = self.meta(svc);
        !m.absent
            && (matches!(m.etat, Etat::Pret | Etat::Connexion | Etat::Reconnexion)
                || (m.etat == Etat::Demarrage && m.pont.is_some() && m.deja_connu(svc)))
    }

    /// Marked ids: Head, favorites, pinned, Jasette archives.
    fn ids_marques(&self) -> Vec<String> {
        let r = &self.reglages;
        let mut ids: Vec<String> = Vec::new();
        for id in r.head.iter().chain(&r.etoiles).chain(&r.epingles).chain(&r.archives).chain(&r.privees) {
            if !ids.contains(id) {
                ids.push(id.clone());
            }
        }
        ids
    }

    /// Keeps the cache of marked conversations up to date (name, service, copied
    /// avatar, date, preview) and rebuilds ghosts for the missing ones.
    /// Only writes settings if the cache changes; never removes a mark.
    fn maj_cache_marques(&mut self) {
        let ids = self.ids_marques();
        let mut change = false;
        let dossier = dossier_donnees().join("marques-avatars");
        for id in &ids {
            let Some(c) = self.convs.iter().chain(self.archives.iter()).find(|c| &c.id == id) else { continue };
            let ancien = self.reglages.marques_cache.get(id).cloned().unwrap_or_default();
            let mut e = ConvMarquee {
                nom: c.name.clone(),
                service: service_de(id).cle().to_string(),
                time: c.time,
                apercu: c.preview.clone(),
                groupe: c.group,
                color: c.color.clone(),
                avatar: ancien.avatar.clone(),
                avatar_source: ancien.avatar_source.clone(),
            };
            // The avatar: copied into the data folder, only if it changed.
            if let Some(source) = self.photo_propre(c).cloned()
                && !source.starts_with(&dossier)
                && e.avatar_source.as_ref() != Some(&source)
            {
                let nom: String = id.chars().map(|x| if x.is_ascii_alphanumeric() { x } else { '_' }).collect();
                let ext = source.extension().and_then(|x| x.to_str()).unwrap_or("img");
                let cible = dossier.join(format!("{nom}.{ext}"));
                if std::fs::create_dir_all(&dossier).is_ok() && std::fs::copy(&source, &cible).is_ok() {
                    e.avatar = Some(cible);
                    e.avatar_source = Some(source);
                }
            }
            if e != ancien {
                self.reglages.marques_cache.insert(id.clone(), e);
                change = true;
            }
        }
        // A conversation no longer marked anywhere: its entry and its copy go.
        let orphelins: Vec<String> = self.reglages.marques_cache.keys().filter(|k| !ids.contains(k)).cloned().collect();
        for k in orphelins {
            if let Some(e) = self.reglages.marques_cache.remove(&k)
                && let Some(a) = e.avatar
            {
                let _ = std::fs::remove_file(a);
            }
            change = true;
        }
        if change {
            self.reglages.garder();
        }
        // Ghosts: the marked ones that aren't loaded.
        let mut fantomes = Vec::new();
        for id in &ids {
            if self.convs.iter().chain(self.archives.iter()).any(|c| &c.id == id) {
                continue;
            }
            let svc = service_de(id);
            let e = self.reglages.marques_cache.get(id).cloned().unwrap_or_default();
            let etat = t(if self.service_en_route(svc) { "chargement…" } else { "déconnecté" });
            let apercu = if e.apercu.is_empty() { etat.to_string() } else { format!("{etat} · {}", e.apercu) };
            let v = json!({"id": id, "name": e.nom, "preview": apercu, "time": e.time, "group": e.groupe, "color": e.color});
            if let Ok(c) = serde_json::from_value::<Conv>(v) {
                fantomes.push(c);
            }
            if let Some(a) = e.avatar
                && !self.avatars.contains_key(id)
                && a.is_file()
            {
                self.avatars.insert(id.clone(), a);
            }
        }
        self.fantomes = fantomes;
    }

    /// Unread in the inbox (without Jasette archives or hidden services).
    fn non_lus(&self) -> usize {
        self.convs
            .iter()
            .filter(|c| {
                c.unread
                    && !self.reglages.archivee_jasette(&c.id)
                    && !self.privee(&c.id)
                    && !self.ecartee(&c.id)
                    && !self.reglages.service_cache(service_de(&c.id))
                    && !self.hors_boite(c)
                    // Promotions (automatic grouping) don't count.
                    && !self.en_promotions(c)
            })
            .count()
    }

    fn hors_boite(&self, c: &Conv) -> bool {
        hors_boite(c)
    }

    /// Opening a large space from elsewhere (notification): through the
    /// Groups tab, at the parent (server, community…) that contains it.
    fn vers_espace(&mut self, id: &str) {
        if let Some(c) = self.conv(id).filter(|c| c.large) {
            let cle = groupes::cle_parent(c);
            self.serveur_ouvert = (!cle.is_empty()).then_some(cle);
            self.vue = Vue::Groupes;
        }
    }

    /// An unread mention or reply to me in a large space.
    fn mentions_groupes(&self) -> bool {
        self.convs.iter().any(|c| c.large && c.unread && !self.privee(&c.id) && !self.ecartee(&c.id) && (c.mentions > 0 || self.attention.contains(&c.id)))
    }

    /// Unread large spaces (the Groups tab badge); 0 without
    /// « Pastille sur l'onglet Canaux » (Badge on the Channels tab) (neither number nor "@").
    fn non_lus_groupes(&self) -> usize {
        if !self.reglages.pastille_canaux {
            return 0;
        }
        self.convs.iter().filter(|c| c.large && c.unread && !self.privee(&c.id) && !self.ecartee(&c.id)).count()
    }

    /// Unread archives (the Archives tab badge, as on
    /// Android: without hidden services); 0 without « Pastille sur l'onglet Archives ».
    fn non_lus_archives(&self) -> usize {
        if !self.reglages.pastille_archives {
            return 0;
        }
        self.toutes_archives()
            .iter()
            .filter(|c| c.unread && !self.reglages.service_cache(service_de(&c.id)))
            .count()
    }

    /// A service's unread (its rail icon, when it is hidden from the inbox).
    fn non_lus_service(&self, s: Service) -> usize {
        self.convs
            .iter()
            .filter(|c| {
                c.unread
                    && service_de(&c.id) == s
                    && !self.reglages.archivee_jasette(&c.id)
                    && !self.privee(&c.id)
                    && !self.ecartee(&c.id)
                    && !self.hors_boite(c)
                    && !self.en_promotions(c)
            })
            .count()
    }

    /// The inbox (and the Favorites and per-service views): without Jasette archives
    /// or spam (src/spam.rs).
    /// Ghosts are there too: pinned everywhere, favorites in the Favorites view.
    fn boite(&self) -> Vec<&Conv> {
        let r = &self.reglages;
        let mut l: Vec<&Conv> =
            self.convs.iter().filter(|c| !r.archivee_jasette(&c.id) && !self.privee(&c.id) && !self.ecartee(&c.id)).collect();
        l.extend(self.fantomes.iter().filter(|c| {
            !r.archivee_jasette(&c.id)
                && !self.privee(&c.id)
                && !self.ecartee(&c.id)
                && (r.epingles.contains(&c.id) || (self.vue == Vue::Favoris && r.etoiles.contains(&c.id)))
        }));
        l
    }

    /// The conversation to open at startup: the newest one in the
    /// inbox, not a large space (Groups tab) nor a sender filed
    /// in an automatic group (Codes, Promotions…).
    fn premiere_de_boite(&self) -> Option<String> {
        self.boite()
            .into_iter()
            .filter(|c| !hors_boite(c) && self.groupe_de(c).is_none())
            .max_by_key(|c| c.time)
            .map(|c| c.id.clone())
    }

    /// The Archives view: the services' and Jasette's, together, newest first.
    fn toutes_archives(&self) -> Vec<&Conv> {
        let mut vues = HashSet::new();
        let mut l: Vec<&Conv> = self
            .archives
            .iter()
            .chain(self.convs.iter().chain(self.fantomes.iter()).filter(|c| self.reglages.archivee_jasette(&c.id)))
            .filter(|c| !self.privee(&c.id) && !self.ecartee(&c.id) && vues.insert(c.id.as_str()))
            .collect();
        l.sort_by(|a, b| b.time.cmp(&a.time));
        l
    }

    /// Archived by its service (came from its archive folder) or by Jasette.
    fn est_archivee(&self, id: &str) -> bool {
        self.archives.iter().any(|c| c.id == id) || self.reglages.archivee_jasette(id)
    }

    /// Archives or unarchives, and shows it right away. Google and WhatsApp:
    /// through their bridge (the phone will confirm); the others: through Jasette's
    /// archives (the marks, shared by the server if there is one).
    fn archiver(&mut self, id: String, oui: bool) {
        if !service_de(&id).archive_native() {
            if oui == self.reglages.archives.contains(&id) {
                return;
            }
            if oui {
                self.reglages.archives.push(id);
                self.choisie = None;
            } else {
                self.reglages.archives.retain(|x| x != &id);
            }
            self.marques_changees();
            return;
        }
        self.commande(json!({"cmd": "archive", "conv": id, "archived": oui}));
        if !oui {
            if let Some(i) = self.archives.iter().position(|c| c.id == id) {
                let mut c = self.archives.remove(i);
                c.archived = false;
                self.convs.push(c);
                self.convs.sort_by(|a, b| b.time.cmp(&a.time));
            }
        } else if let Some(i) = self.convs.iter().position(|c| c.id == id) {
            let mut c = self.convs.remove(i);
            c.archived = true;
            self.archives.insert(0, c);
            self.choisie = None;
        }
    }

    /// A message received (not sent by me) in `id`, dated `temps` (ms):
    /// newer than Jasette's archiving, it brings the conversation back to the
    /// Inbox. Idempotent; in client mode, the server has usually already done it.
    fn desarchiver_si_recu(&mut self, id: &str, temps: i64) {
        // « Garder les conversations archivées hors de la boîte de réception » (Keep archived conversations out of the inbox):
        // it stays in Archives (unread and notified as usual).
        if self.reglages.garder_archives || !self.reglages.archivee_jasette(id) {
            return;
        }
        if self.reglages.archives_depuis.get(id).is_some_and(|depuis| temps > *depuis) {
            self.reglages.archives.retain(|x| x != id);
            self.marques_changees();
        }
    }

    /// « Supprimer la conversation » (Delete conversation) (Google, Messenger, Instagram: see
    /// `Service::supprimable`), after confirmation: removed right away;
    /// Messenger and Instagram confirm with "deleted", or report their
    /// error (it then reappears). Also the Spam folder (src/spam.rs).
    fn supprimer_conversation(&mut self, id: &str) {
        if !service_de(id).supprimable() {
            return;
        }
        self.commande(json!({"cmd": "delete", "conv": id}));
        self.retirer_conversation(id);
    }

    /// A deleted conversation (here, elsewhere or in the service's app):
    /// removed from the lists, messages and marks.
    fn retirer_conversation(&mut self, id: &str) {
        self.convs.retain(|c| c.id != id);
        self.archives.retain(|c| c.id != id);
        self.messages.remove(id);
        if self.choisie.as_deref() == Some(id) {
            self.choisie = None;
            self.menu_conv = false;
            self.confirmer_suppression = false;
        }
        let r = &mut self.reglages;
        let avant = r.head.len() + r.etoiles.len() + r.epingles.len() + r.archives.len() + r.privees.len();
        r.head.retain(|x| x != id);
        r.etoiles.retain(|x| x != id);
        r.epingles.retain(|x| x != id);
        r.archives.retain(|x| x != id);
        r.privees.retain(|x| x != id);
        let mood = r.moods.remove(id).is_some() | r.emojis.remove(id).is_some();
        if mood || r.head.len() + r.etoiles.len() + r.epingles.len() + r.archives.len() + r.privees.len() != avant {
            self.marques_changees();
        }
    }

    /// Asks the bridge to download an attachment (only once), on
    /// a user gesture: a failure is retried.
    fn telecharger(&mut self, p: &Piece) {
        self.demander_media(p, true);
    }

    /// The same for an attachment being displayed (thread, gallery): a failure
    /// isn't re-requested on its own (no loop), only on click.
    fn telecharger_auto(&mut self, p: &Piece) {
        self.demander_media(p, false);
    }

    fn demander_media(&mut self, p: &Piece, explicite: bool) {
        let id = &p.media_id;
        if !a_demander(id, self.medias.contains_key(id), self.demandes.contains(id), self.echecs.contains(id), explicite) {
            return;
        }
        self.demandes.insert(id.clone());
        self.echecs.remove(id);
        self.commande(json!({"cmd": "download", "media_id": p.media_id, "key": p.key, "mime": p.mime}));
    }

    /// An attachment's original (`full`: Discord otherwise only gives a
    /// thumbnail; the other bridges always give the original).
    fn telecharger_original(&mut self, p: &Piece) {
        let cle = cle_original(&p.media_id);
        if p.media_id.is_empty() || !self.demandes.insert(cle) {
            return;
        }
        self.echecs.remove(&p.media_id);
        self.commande(json!({"cmd": "download", "media_id": p.media_id, "key": p.key, "mime": p.mime, "full": true}));
    }

    /// Opens an attachment with the system application, at full
    /// resolution: right away if the original is there, otherwise after its
    /// download (`ouvrir_apres`). A missing file (send copy
    /// deleted, cache cleared) is requested again.
    fn ouvrir_piece(&mut self, p: &Piece) {
        let id = &p.media_id;
        let chemin = self.originaux.get(id).or(if vignette_possible(p) { None } else { self.medias.get(id) }).cloned();
        if let Some(chemin) = chemin {
            if chemin.is_file() {
                ouvrir_fichier(&chemin);
                return;
            }
            self.originaux.remove(id);
            if !vignette_possible(p) {
                self.medias.remove(id);
            }
        }
        self.ouvrir_apres.insert(id.clone());
        self.telecharger_original(p);
    }

    /// Images and voice notes of the open thread that are on screen, or nearly
    /// (one screen height above and below): only those are
    /// downloaded. Nothing for closed threads or off-screen history.
    fn telecharger_visibles(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let pieces: Vec<Piece> = {
            let Some(liste) = self.messages.get(&id) else { return };
            let vue = self.defile.bounds();
            let (haut, bas) = (f32::from(vue.top()), f32::from(vue.bottom()));
            let positions = self.positions.borrow();
            let places: Vec<Option<(f32, f32)>> = liste
                .iter()
                .map(|m| positions.get(&m.id).map(|b| (f32::from(b.top()), f32::from(b.bottom()))))
                .collect();
            messages_visibles(&places, haut, bas)
                .into_iter()
                .flat_map(|i| liste[i].attachments.iter())
                // Videos too, whatever their size (each service already caps it).
                .filter(|p| p.est_image() || p.est_audio() || p.est_video())
                .cloned()
                .collect()
        };
        for p in &pieces {
            self.telecharger_auto(p);
        }
    }

    /// The notifications (Linux) of the conversations now read, here or
    /// elsewhere, are closed (and the dock's number with them).
    fn fermer_notifs_lues(&self) {
        #[cfg(target_os = "linux")]
        notifs::fermer_si(|id| self.convs.iter().chain(self.archives.iter()).find(|c| c.id == id).is_some_and(|c| !c.unread));
    }

    fn marquer_lu(&mut self, id: &str) {
        // Read: a large space no longer needs my attention.
        self.attention.remove(id);
        let mut lu = false;
        if let Some(conv) = self.convs.iter_mut().find(|c| c.id == id) {
            lu = conv.unread;
            conv.unread = false;
        }
        if lu && let Some(last) = self.messages.get(id).and_then(|l| l.iter().rev().find(|m| !m.from_me)) {
            self.commande(json!({"cmd": "read", "conv": id, "msg": last.id}));
        }
        self.fermer_notifs_lues();
    }

    /// Opens the Google login window; its cookies come back through `self.connexion`.
    fn connecter_google(&mut self) {
        if self.connexion_ouverte {
            return;
        }
        let Some(script) = script_connexion() else {
            self.erreur = Some("jasette-connexion.py introuvable".into());
            return;
        };
        self.erreur = None;
        self.emoji = None;
        self.connexion_ouverte = true;
        let retour = self.connexion.clone();
        std::thread::spawn(move || {
            let res = commande_fenetre_connexion()
                .arg(&script)
                // Run in the page once signed in: the token Google may ask for (pont/botguard.go).
                .env("JASETTE_BOTGUARD_JS", include_str!("../connexion/botguard.js"))
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::inherit())
                .output();
            let r = match res {
                Ok(out) => {
                    let texte = String::from_utf8_lossy(&out.stdout);
                    match texte.lines().rev().find_map(|l| serde_json::from_str::<Value>(l).ok()) {
                        Some(v) if v.get("cookies").is_some() => Ok(v),
                        _ => Err("Connexion annulée".to_string()),
                    }
                }
                Err(e) => Err(format!("Fenêtre de connexion : {e}")),
            };
            if let Ok(mut slot) = retour.lock() {
                *slot = Some(r);
            }
        });
    }

    /// A desktop notification; a click opens the conversation.
    /// A conversation's preview line (src/resume.rs): a photo without text,
    /// a bare address or a bridge placeholder become a friendly line. An
    /// empty preview: the last message in memory says what it was, if any.
    pub(crate) fn apercu_conv(&self, conv: &Conv) -> String {
        let snap = service_de(&conv.id) == Service::Snapchat;
        if conv.preview.trim().is_empty()
            && let Some(m) = self.messages.get(&conv.id).and_then(|l| l.last()).filter(|m| m.time >= conv.time)
        {
            let c = m.apercu_canonique();
            if !c.is_empty() {
                return resume::texte(&c, m.from_me, m.kind == "admin", anglais());
            }
        }
        resume::conversation(&conv.preview, conv.from_me, snap, anglais())
    }

    fn notifier(&self, m: &Msg) {
        // A private conversation never notifies (not even a neutral bubble).
        if !self.reglages.notifications || self.privee(&m.conv) {
            return;
        }
        // A message more than a day old given back by a bridge (a catch-up after a
        // reconnect: an X invite from 2024 notified as new): never notified.
        if m.time > 0 && m.time < maintenant_ms() - 24 * 3600 * 1000 {
            return;
        }
        // A muted conversation (src/sourdine.rs): neither bubble nor sound of
        // notification; everything else (unread, list) goes on as usual.
        // Spam (src/spam.rs) never notifies, even if its mute was lifted.
        if self.en_poubelle_a(&m.conv, m.time) || !spam::notification_permise(&self.reglages.spam, &self.reglages.sourdine, &m.conv, maintenant_ms()) {
            return;
        }
        let conv = self.conv(&m.conv);
        // A large space (Channels tab) never notifies, even a mention
        // or a reply to me: the tab's "@" badge is enough.
        if conv.is_some_and(|c| self.hors_boite(c)) {
            return;
        }
        // Promotions (automatic grouping) never notify.
        if conv.is_some_and(|c| self.en_promotions(c)) {
            return;
        }
        let nom = conv.map(|c| self.nom_affiche(c)).unwrap_or_else(|| "Jasette".into());
        let titre = match conv {
            Some(c) if c.group && !m.sender.is_empty() => format!("{} · {nom}", m.sender),
            _ => nom,
        };
        let corps = if !self.reglages.apercu {
            t("Nouveau message").into()
        } else {
            // A photo without text, a bare address…: a friendly line (src/resume.rs).
            let c = m.apercu_canonique();
            resume::texte(&c, m.from_me, m.kind == "admin", anglais())
        };
        // The person's avatar (contact photo if there is one), as the
        // notification image: GNOME and KDE show it through the image-path hint
        // (the -i icon is often replaced by the app's).
        // An automated sender (Codes, Promotions, Notices, src/groupes_auto.rs),
        // grouping on or off: its group's icon, as in the list.
        let groupe = conv.and_then(|c| self.groupe_detecte(c)).map(|g| (g, boite_groupes::fond_rvb(g, th().ega)));
        let photo = if groupe.is_some() {
            None
        } else {
            conv.and_then(|c| self.photo_conv(c))
                .or_else(|| self.avatars.get(&m.conv))
                .filter(|p| p.is_file())
                .map(|p| p.to_string_lossy().to_string())
        };
        // macOS: Notification Center, through osascript (no image or click).
        #[cfg(target_os = "macos")]
        {
            let _ = photo;
            std::thread::spawn(move || macos::notifier(&titre, &corps));
        }
        // Windows: a system notification (no click action).
        #[cfg(target_os = "windows")]
        std::thread::spawn(move || {
            let photo = image_notif(groupe, photo);
            windows::notifier(&titre, &corps, photo.as_deref());
        });
        // Linux (src/notifs.rs): a click opens, the buttons react or answer.
        #[cfg(target_os = "linux")]
        {
            let svc = service_de(&m.conv);
            // An automated sender (codes, promotions, notices) or a notice in
            // the thread: nothing to answer.
            let parle = groupe.is_none() && m.kind != "admin" && conv.is_some_and(|c| !c.read_only && !c.request);
            let reactions: Vec<&'static str> = match svc.reactions_permises() {
                _ if !parle || !svc.reactions_envoyables() => Vec::new(),
                Some(l) => l.to_vec(),
                None => vec!["❤️", "👍", "😂"],
            };
            let repondre = conv.filter(|_| parle).map(|c| reponse::Invite {
                nom: self.nom_affiche(c),
                texte: corps.clone(),
                service: svc.cle().into(),
                couleur: c.color.clone(),
                groupe: c.group,
                photo: photo.as_ref().map(PathBuf::from),
            });
            let (conv, msg) = (m.conv.clone(), m.id.clone());
            std::thread::spawn(move || {
                let image = image_notif(groupe, photo);
                // Snap: jasette_jasette; Flatpak: net.jasette.Jasette ([id_bureau]).
                notifs::montrer(notifs::Bulle { conv, msg, titre, corps, image, reactions, repondre }, &id_bureau(), anglais());
            });
        }
    }

    /// What was done on a notification (Linux). True: bring the window forward.
    #[cfg(target_os = "linux")]
    fn geste_notif(&mut self, g: notifs::Geste) -> bool {
        match g {
            notifs::Geste::Ouvrir(id) => {
                self.section = None;
                self.galerie = None;
                self.vers_espace(&id);
                self.choisir(id);
                return true;
            }
            notifs::Geste::Reagir { conv, msg, emoji } => {
                self.poser_reaction(&conv, &msg, &emoji);
                self.marquer_lu(&conv);
            }
            notifs::Geste::Repondre { conv, texte } => {
                // The open thread keeps its place if the answer goes elsewhere.
                let descendre = self.descendre;
                let tmp = self.en_attente(&conv, texte.clone(), String::new(), Vec::new());
                if self.choisie.as_deref() != Some(conv.as_str()) {
                    self.descendre = descendre;
                }
                if self.etat_de(service_de(&conv)) == Etat::Pret {
                    self.reponses_notif.insert(tmp.clone(), conv.clone());
                    self.commande(json!({"cmd": "send", "conv": conv, "text": texte, "tmp_id": tmp}));
                    self.son_envoi(&conv, false);
                } else {
                    // Not connected: kept in the thread as failed (« Réessayer »).
                    if let Some(m) = self.messages.get_mut(&conv).and_then(|l| l.iter_mut().find(|m| m.tmp_id == tmp)) {
                        m.status = "ÉCHEC".into();
                    }
                    self.notifier_echec(&conv);
                }
                self.marquer_lu(&conv);
            }
        }
        false
    }

    /// An answer sent from a notification did not leave: nobody is looking at
    /// the thread, so another notification says it.
    #[cfg(target_os = "linux")]
    fn notifier_echec(&self, conv: &str) {
        let nom = self.conv(conv).map(|c| self.nom_affiche(c)).unwrap_or_else(|| "Jasette".into());
        let corps = if anglais() { "Your reply was not sent. Open the conversation to try again." } else { "Ta réponse n'est pas partie. Ouvre la conversation pour réessayer." };
        let b = notifs::Bulle { conv: conv.into(), msg: String::new(), titre: nom, corps: corps.into(), image: None, reactions: Vec::new(), repondre: None };
        std::thread::spawn(move || notifs::montrer(b, &id_bureau(), anglais()));
    }

    /// A line from the bridge.
    fn nouvelle(&mut self, v: Value) {
        let ev = v.get("ev").and_then(Value::as_str).unwrap_or_default();
        match ev {
            "state" => {
                let avant = self.etat;
                self.etat = match v.get("state").and_then(Value::as_str).unwrap_or_default() {
                    "unpaired" => {
                        self.emoji = None;
                        // No more phone: we forget its contacts.
                        self.photos_numeros.clear();
                        self.photos_noms.clear();
                        self.contacts_demandes = None;
                        Etat::NonAssocie
                    }
                    "pairing" => Etat::Association,
                    "connecting" => Etat::Connexion,
                    "ready" => {
                        self.qr = None;
                        self.emoji = None;
                        self.ajout_compte = false;
                        Etat::Pret
                    }
                    "phone_offline" => Etat::TelephoneHorsLigne,
                    "reconnecting" => Etat::Reconnexion,
                    _ => self.etat,
                };
                if avant != self.etat {
                    self.banniere_fermee = false;
                }
                // Ready: we ask for the list. The bridge sends it on its own at
                // startup, but a client of a Jasette server that connects
                // later would never get it (the server doesn't replay it).
                if avant != Etat::Pret && self.etat == Etat::Pret {
                    self.commande(json!({"cmd": "conversations", "count": 50}));
                    self.service_pret(Service::GoogleMessages);
                }
            }
            "account" => {
                // Replayed on every (re)connection: only write settings if it changes.
                if let Some(email) = v.get("email").and_then(Value::as_str)
                    && self.reglages.email.as_deref() != Some(email)
                {
                    self.reglages.email = Some(email.to_string());
                    self.reglages.garder();
                }
            }
            "emoji" => self.emoji = v.get("emoji").and_then(Value::as_str).map(str::to_string),
            "qr" => {
                if let Some(data) = v.get("data").and_then(Value::as_str) {
                    self.qr = qrcode::QrCode::new(data.as_bytes()).ok();
                }
            }
            "paired" => {
                self.qr = None;
                self.emoji = None;
                self.etat = Etat::Connexion;
            }
            "conversations" => {
                if let Ok(items) = serde_json::from_value::<Vec<Conv>>(v["items"].clone()) {
                    self.erreur = None;
                    // Google sometimes sends a conversation twice: only one per id.
                    let mut vues = HashSet::new();
                    let items: Vec<Conv> = items.into_iter().filter(|c| vues.insert(c.id.clone())).collect();
                    // Each bridge only replaces its own conversations.
                    let source = SERVICES_META
                        .into_iter()
                        .find(|s| v.get("_service").and_then(Value::as_str) == Some(s.cle()))
                        .unwrap_or(Service::GoogleMessages);
                    let garder = |c: &Conv| service_de(&c.id) != source;
                    let fusion = |anciennes: &mut Vec<Conv>, items: Vec<Conv>| {
                        anciennes.retain(garder);
                        anciennes.extend(items);
                        anciennes.sort_by(|a, b| b.time.cmp(&a.time));
                    };
                    if v.get("folder").and_then(Value::as_str) == Some("archive") || v.get("archive").and_then(Value::as_bool) == Some(true) {
                        fusion(&mut self.archives, items);
                    } else {
                        fusion(&mut self.convs, items);
                        if self.choisie.is_none()
                            && let Some(id) = self.premiere_de_boite()
                        {
                            self.choisir(id);
                        }
                    }
                }
            }
            "conversation" => {
                if let Ok(conv) = serde_json::from_value::<Conv>(v["item"].clone()) {
                    let id = conv.id.clone();
                    self.convs.retain(|c| c.id != id);
                    self.archives.retain(|c| c.id != id);
                    if conv.archived {
                        self.archives.push(conv);
                        self.archives.sort_by(|a, b| b.time.cmp(&a.time));
                    } else {
                        self.convs.push(conv);
                        self.convs.sort_by(|a, b| b.time.cmp(&a.time));
                    }
                    if v.get("open").and_then(Value::as_bool) == Some(true) {
                        // The group just created here: its mood and quick emoji.
                        self.appliquer_groupe_attendu(&id);
                        self.vue = Vue::Tout;
                        self.choisir(id);
                    }
                }
            }
            "avatars_groupe" => {
                if let (Some(conv), Some(membres)) =
                    (v.get("conv").and_then(Value::as_str), v.get("members").and_then(Value::as_array))
                {
                    let liste = membres
                        .iter()
                        .map(|m| {
                            let champ = |k: &str| m.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
                            let chemin = champ("path");
                            (champ("name"), champ("color"), (!chemin.is_empty()).then(|| carre(PathBuf::from(chemin))))
                        })
                        .collect::<Vec<_>>();
                    if !liste.is_empty() {
                        self.mosaiques.insert(conv.to_string(), liste);
                    }
                }
            }
            "contacts" => self.contacts_recus(&v),
            "search" => {
                // An already known photo of a found contact: kept for « Nouveau message » (New message).
                if let Some(a) = v["items"].as_array() {
                    for x in a {
                        if let (Some(cle), Some(chemin)) = (
                            x.get("id").and_then(Value::as_str).and_then(cle_numero),
                            x.get("path").and_then(Value::as_str).filter(|p| !p.is_empty()),
                        ) {
                            self.photos_numeros.entry(cle).or_insert_with(|| carre(PathBuf::from(chemin)));
                        }
                    }
                }
                // Phone contacts (Google bridge): ids = numbers, no prefix.
                if v.get("query").and_then(Value::as_str) == Some(self.nouveau_texte.as_str()) {
                    self.resultats_meta.retain(|(id, _)| service_de(id) != Service::GoogleMessages);
                    if let Some(a) = v["items"].as_array() {
                        self.resultats_meta.extend(a.iter().filter_map(|x| {
                            Some((x.get("id")?.as_str()?.to_string(), x.get("name")?.as_str()?.to_string()))
                        }));
                    }
                }
            }
            "avatar_moi" => {
                if let Some(path) = v.get("path").and_then(Value::as_str) {
                    self.avatar_google = Some(carre(PathBuf::from(path)));
                    // By default, as soon as a photo exists, we take it.
                    if self.reglages.avatar_source.is_empty() {
                        self.reglages.avatar_source = "google".into();
                        self.reglages.garder();
                    }
                }
            }
            "sender_avatar" => {
                let svc = v.get("service").and_then(Value::as_str).unwrap_or_default();
                let svc = std::iter::once(Service::GoogleMessages).chain(SERVICES_META).find(|s| s.cle() == svc);
                if let (Some(svc), Some(id), Some(path)) =
                    (svc, v.get("id").and_then(Value::as_str), v.get("path").and_then(Value::as_str))
                {
                    self.auteurs.insert(format!("{}{id}", svc.prefixe()), carre(PathBuf::from(path)));
                }
            }
            "avatar" => {
                if let (Some(conv), Some(path)) =
                    (v.get("conv").and_then(Value::as_str), v.get("path").and_then(Value::as_str))
                {
                    self.avatars.insert(conv.to_string(), carre(PathBuf::from(path)));
                }
            }
            "media" => {
                let id = v.get("media_id").and_then(Value::as_str).unwrap_or_default().to_string();
                // Discord says whether it's the original; the other bridges only
                // give originals.
                let full = v.get("full").and_then(Value::as_bool).unwrap_or(true);
                self.demandes.remove(&id);
                if full {
                    self.demandes.remove(&cle_original(&id));
                }
                if let Some(path) = v.get("path").and_then(Value::as_str) {
                    let path = PathBuf::from(path);
                    if full {
                        if self.ouvrir_apres.remove(&id) {
                            ouvrir_fichier(&path);
                        }
                        // The large preview showed the thumbnail: the original replaces it.
                        if self.apercu.is_some() && self.apercu.as_ref() == self.medias.get(&id) {
                            self.apercu = Some(path.clone());
                        }
                        self.originaux.insert(id.clone(), path.clone());
                    }
                    if !full || !self.medias.contains_key(&id) {
                        self.calculer_onde(&id, &path);
                        self.medias.insert(id, path);
                    }
                } else {
                    self.demandes.remove(&cle_original(&id));
                    self.ouvrir_apres.remove(&id);
                    self.echecs.insert(id);
                }
            }
            "messages" => {
                let conv = v.get("conv").and_then(Value::as_str).unwrap_or_default().to_string();
                let items = lire_messages(&v["items"]);
                let older = v.get("older").and_then(Value::as_bool).unwrap_or(false);
                let more = v.get("more").and_then(Value::as_bool).unwrap_or(false);
                // The Jasette server's copy (PROTOCOLE.md, §5.8), before the bridge's answer.
                let copie = v.get("cache").and_then(Value::as_bool).unwrap_or(false);
                let frais = self.frais.contains(&conv);
                let liste = self.messages.entry(conv.clone()).or_default();
                if older {
                    let mut nouveaux: Vec<Msg> =
                        items.into_iter().filter(|m| !liste.iter().any(|x| x.id == m.id)).collect();
                    nouveaux.append(liste);
                    *liste = nouveaux;
                } else if copie {
                    // Nothing is lost or doubled (by id); an already up-to-date thread ignores it.
                    if !frais {
                        *liste = cache::fusionner_copie(liste, items);
                        self.descendre = true;
                    }
                } else {
                    // The page is authoritative; local sends not yet confirmed stay.
                    *liste = cache::fusionner_page(liste, items);
                    self.descendre = true;
                    self.frais.insert(conv.clone());
                }
                if !(copie && frais) {
                    self.plus_anciens.insert(conv.clone(), more);
                }
                if self.chargement.as_deref() == Some(conv.as_str()) {
                    self.chargement = None;
                }
                if !older && !copie && self.choisie.as_deref() == Some(conv.as_str()) && self.active {
                    self.marquer_lu(&conv);
                }
                if self.choisie.as_deref() == Some(conv.as_str()) {
                    self.apres_chargement();
                }
            }
            "message" => {
                if let Ok(m) = serde_json::from_value::<Msg>(v["item"].clone()) {
                    let ouverte = self.choisie.as_deref() == Some(m.conv.as_str());
                    let liste = self.messages.entry(m.conv.clone()).or_default();
                    let nouveau;
                    if let Some(i) = liste
                        .iter()
                        .position(|x| x.id == m.id || (!m.tmp_id.is_empty() && x.tmp_id == m.tmp_id))
                        .or_else(|| cache::local_confirme(liste, &m))
                    {
                        let etait_local = liste[i].id == liste[i].tmp_id;
                        liste[i] = m.clone();
                        nouveau = etait_local && !m.from_me;
                    } else {
                        nouveau = true;
                        liste.push(m.clone());
                        liste.sort_by_key(|x| x.time);
                        if ouverte {
                            self.descendre = true;
                        }
                    }
                    if nouveau && ouverte {
                        // A lone emoji arriving live: its pop (src/pop.rs).
                        pop::arrive(&m.id, &m.text);
                    }
                    if nouveau && !m.from_me {
                        // The message is here: no more "…".
                        self.ecrit_fini(&m.conv);
                        self.son_recu(&m.conv, m.time);
                    }
                    let actif = self.active;
                    if let Some(conv) = self.convs.iter_mut().find(|c| c.id == m.conv) {
                        if nouveau || conv.time <= m.time {
                            // French, like the bridges' (« 📷 Photo »): shown through src/resume.rs.
                            conv.preview = m.apercu_canonique();
                            conv.from_me = m.from_me;
                        }
                        conv.time = conv.time.max(m.time);
                        if nouveau && !m.from_me && !(ouverte && actif) {
                            conv.unread = true;
                            // A mention or a reply to me: an
                            // "@" badge on the Groups tab (§5.13).
                            if conv.large && (m.mentions_me || m.reply_to_me) {
                                self.attention.insert(m.conv.clone());
                            }
                        }
                    }
                    self.convs.sort_by(|a, b| b.time.cmp(&a.time));
                    if ouverte && self.fil_cherche_ouvert {
                        self.recalculer_fil();
                    }
                    // Jasette archives: a received message brings the conversation back to the Inbox.
                    if nouveau && !m.from_me {
                        self.desarchiver_si_recu(&m.conv, m.time);
                    }
                    if nouveau && !m.from_me {
                        if ouverte && self.active {
                            let mut lu = json!({"cmd": "read", "conv": m.conv, "msg": m.id});
                            // Not a gesture: Snapchat must not show « Opened » for it.
                            if service_de(&m.conv) == Service::Snapchat {
                                lu["auto"] = json!(true);
                            }
                            self.commande(lu);
                        } else {
                            self.notifier(&m);
                        }
                    }
                }
            }
            "typing" => self.ecrit_recu(&v),
            "sent" => {
                let tmp = v.get("tmp_id").and_then(Value::as_str).unwrap_or_default();
                #[cfg(target_os = "linux")]
                if let Some(conv) = self.reponses_notif.remove(tmp)
                    && !v.get("ok").and_then(Value::as_bool).unwrap_or(false)
                {
                    self.notifier_echec(&conv);
                }
                if !v.get("ok").and_then(Value::as_bool).unwrap_or(false) {
                    for liste in self.messages.values_mut() {
                        if let Some(m) = liste.iter_mut().find(|m| m.tmp_id == tmp) {
                            m.status = "ÉCHEC".into();
                        }
                    }
                } else if !tmp.is_empty() {
                    // Snapchat: Snap gives our own message back (the echo that
                    // replaces the local bubble) only with its next sync,
                    // sometimes not before the next message: « Envoi… » stayed.
                    for (conv, liste) in self.messages.iter_mut() {
                        if service_de(conv) != Service::Snapchat {
                            continue;
                        }
                        if let Some(m) = liste.iter_mut().find(|m| m.tmp_id == tmp && m.id == tmp) {
                            m.status = "OUTGOING_COMPLETE".into();
                        }
                    }
                }
            }
            // The Jasette server doesn't offer Google Messages: absent, without error.
            "error"
                if v.get("where").and_then(Value::as_str) == Some("serveur")
                    && v.get("text").and_then(Value::as_str).is_some_and(|t| t.contains("n'offre pas") || t.contains("non offert")) =>
            {
                self.google_absent = true;
                self.etat = Etat::NonAssocie;
            }
            "error" => {
                let texte = v.get("text").and_then(Value::as_str).unwrap_or_default();
                self.erreur = Some(texte.to_string());
                if v.get("where").and_then(Value::as_str) == Some("messages") {
                    self.chargement = None;
                    self.fil_plus_loin = false;
                    self.cible = None;
                }
            }
            // Meta bridges: a deleted conversation (here, on another device or in the app).
            "deleted" => {
                if let Some(id) = v.get("conv").and_then(Value::as_str).filter(|id| !id.is_empty()) {
                    let id = id.to_string();
                    self.retirer_conversation(&id);
                }
            }
            "pont_ferme" => self.erreur = Some("Le pont s'est arrêté (voir le terminal).".into()),
            _ => {}
        }
    }

    /// Writes the local cache (on a separate thread).
    fn garder_cache(&mut self) {
        self.cache_sale = false;
        self.cache_ecrit = Instant::now();
        cache::CacheLocal::faire(
            &source_cache(&self.reglages),
            &self.convs,
            &self.archives,
            &self.messages,
            &self.plus_anciens,
            &self.medias,
            &self.avatars,
        )
        .garder();
    }

    /// A service becomes ready (again): its threads may no longer be up to date
    /// (outage, cache); the open one (or loading: requested
    /// before the bridge was ready) is requested again.
    fn service_pret(&mut self, svc: Service) {
        self.frais.retain(|id| service_de(id) != svc);
        if let Some(id) = self.choisie.clone()
            && service_de(&id) == svc
            && (self.messages.contains_key(&id) || self.chargement.as_deref() == Some(id.as_str()))
        {
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        }
    }

    fn choisir(&mut self, id: String) {
        // Switching conversation closes the gallery and the options menu.
        self.galerie = None;
        self.menu_conv = false;
        self.confirmer_suppression = false;
        self.emojis_ouverts = false;
        // Thread search, marks and reactions stay with the previous conversation.
        if self.choisie.as_deref() != Some(id.as_str()) {
            self.fil_cherche_ouvert = false;
            self.fil_requete.clear();
            self.fil_trouves.clear();
            self.fil_courant = None;
            self.fil_plus_loin = false;
            self.cible = None;
            self.surligne = None;
            self.details_heures = self.reglages.heures_messages;
            self.options.reponse = None;
        }
        self.barre_reactions = None;
        self.options.menu = None;
        self.reaction_cible = None;
        if !self.messages.contains_key(&id) {
            // Nothing cached: the loading indicator.
            self.chargement = Some(id.clone());
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        } else if !self.frais.contains(&id) {
            // The cache shows right away; the bridge's answer will merge in
            // (and it is what will mark the conversation as read).
            self.descendre = true;
            self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
        } else {
            self.descendre = true;
            self.marquer_lu(&id);
        }
        self.choisie = Some(id);
    }

    fn plus_vieux(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let Some(premier) = self.messages.get(&id).and_then(|l| l.first()).cloned() else { return };
        self.chargement = Some(id.clone());
        self.commande(json!({"cmd": "messages", "conv": id, "count": 60, "before": premier.id, "before_time": premier.time}));
    }

    // ---- Search in the open conversation ----

    fn ouvrir_recherche_fil(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.fil_cherche_ouvert = true;
        self.menu_conv = false;
        self.fil_cherche.update(cx, |s, cx| s.focus(window, cx));
        self.fil_requete = plier(self.fil_cherche.read(cx).value().trim());
        self.recalculer_fil();
    }

    fn fermer_recherche_fil(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.fil_cherche_ouvert = false;
        self.fil_requete.clear();
        self.fil_trouves.clear();
        self.fil_courant = None;
        self.fil_plus_loin = false;
        self.fil_cherche.update(cx, |s, cx| s.set_value("", window, cx));
    }

    /// The loaded messages of the open conversation that contain the
    /// searched text (accent- and case-insensitive), oldest to newest.
    fn recalculer_fil(&mut self) {
        self.fil_trouves.clear();
        if self.fil_cherche_ouvert
            && !self.fil_requete.is_empty()
            && let Some(liste) = self.choisie.as_ref().and_then(|id| self.messages.get(id))
        {
            self.fil_trouves =
                liste
                    .iter()
                    .filter(|m| {
                        plier(&m.text).contains(&self.fil_requete) || plier(&m.texte_affiche()).contains(&self.fil_requete)
                    })
                    .map(|m| m.id.clone())
                    .collect();
        }
        if self.fil_courant.as_ref().is_some_and(|c| !self.fil_trouves.contains(c)) {
            self.fil_courant = None;
        }
    }

    /// The previous (-1, older) or next (+1, newer) result.
    /// Before the oldest found, we load more history and keep going.
    fn fil_aller(&mut self, sens: i32) {
        if self.fil_requete.is_empty() {
            return;
        }
        let n = self.fil_trouves.len();
        let pos = self.fil_courant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c));
        let suivant = match pos {
            None if n > 0 => Some(n - 1),
            Some(i) if sens < 0 && i > 0 => Some(i - 1),
            Some(i) if sens > 0 && i + 1 < n => Some(i + 1),
            _ => None,
        };
        if let Some(i) = suivant {
            let id = self.fil_trouves[i].clone();
            self.fil_courant = Some(id.clone());
            self.a_defiler = Some(id);
            self.fil_plus_loin = false;
        } else if sens < 0 {
            self.fil_tours = 0;
            self.chercher_plus_loin();
        }
    }

    /// Loads one more page of history for the search (bounded).
    fn chercher_plus_loin(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        if self.chargement.as_deref() == Some(id.as_str()) {
            // A page is already coming: we'll continue when it arrives.
            self.fil_plus_loin = true;
        } else if self.plus_anciens.get(&id).copied().unwrap_or(false) && self.fil_tours < 40 {
            self.fil_tours += 1;
            self.fil_plus_loin = true;
            self.plus_vieux();
        } else {
            self.fil_plus_loin = false;
            self.cible = None;
        }
    }

    /// Messages of the open conversation just arrived: we
    /// continue the search or the run towards a targeted message.
    fn apres_chargement(&mut self) {
        if let Some(cible) = self.cible.clone() {
            let la = self.choisie.as_ref().and_then(|id| self.messages.get(id)).is_some_and(|l| l.iter().any(|m| m.id == cible));
            if la {
                self.cible = None;
                self.fil_plus_loin = false;
                self.a_defiler = Some(cible);
            } else {
                self.chercher_plus_loin();
            }
            return;
        }
        if !self.fil_cherche_ouvert {
            return;
        }
        let avant = self.fil_courant.clone();
        self.recalculer_fil();
        if self.fil_plus_loin {
            // The closest result older than the current one (or the newest if there was none).
            let pos = avant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c)).unwrap_or(self.fil_trouves.len());
            if pos > 0 {
                let id = self.fil_trouves[pos - 1].clone();
                self.fil_courant = Some(id.clone());
                self.a_defiler = Some(id);
                self.fil_plus_loin = false;
            } else {
                self.chercher_plus_loin();
            }
        }
    }

    /// Scrolls the thread to show message `id` (at a third of the height).
    fn defiler_vers(&self, id: String, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        let positions = self.positions.clone();
        cx.spawn(async move |_, cx| {
            // Several times: the layout of freshly loaded history finishes later.
            for attente in [16, 60, 180, 420] {
                cx.background_executor().timer(Duration::from_millis(attente)).await;
                let boite = positions.borrow().get(&id).copied();
                if let Some(b) = boite {
                    let vue = h.bounds();
                    let o = h.offset();
                    // The message's place in the content, whatever the scroll.
                    let dans_contenu = b.top() - o.y;
                    let voulu = vue.top() + vue.size.height * 0.35;
                    let y = (voulu - dans_contenu).min(px(0.)).max(-h.max_offset().y);
                    h.set_offset(point(o.x, y));
                }
                cx.update(|cx| cx.refresh_windows());
            }
        })
        .detach();
    }

    // ---- Search in all messages ----

    /// Sends the search to each bridge (local message cache); for
    /// Google, whose bridge has no cache, we search what is loaded.
    fn chercher_partout(&mut self, brut: String) {
        self.resultats_msgs.clear();
        if brut.chars().count() < 2 {
            self.requete_globale.clear();
            return;
        }
        self.requete_globale = brut.clone();
        for svc in SERVICES_META {
            if self.meta(svc).pont.is_some() && self.meta(svc).associe() {
                self.commande_svc(svc, json!({"cmd": "search_messages", "text": brut, "limit": 50}));
            }
        }
        let q = plier(&brut);
        let mut locaux = Vec::new();
        for (conv, liste) in &self.messages {
            if service_de(conv) != Service::GoogleMessages {
                continue;
            }
            for m in liste.iter().filter(|m| !m.text.is_empty() && m.id != m.tmp_id && plier(&m.text).contains(&q)) {
                locaux.push(Trouve {
                    conv: conv.clone(),
                    id: m.id.clone(),
                    text: m.text.clone(),
                    sender: m.sender.clone(),
                    time: m.time,
                    from_me: m.from_me,
                });
            }
        }
        self.ajouter_trouves(Service::GoogleMessages, locaux);
    }

    /// A service's results replace its previous ones; everything is sorted newest first.
    fn ajouter_trouves(&mut self, svc: Service, items: Vec<Trouve>) {
        self.resultats_msgs.retain(|r| service_de(&r.conv) != svc);
        // Global search finds nothing in private conversations.
        let privees = &self.reglages.privees;
        self.resultats_msgs.extend(items.into_iter().filter(|r| !privees.contains(&r.conv)));
        self.resultats_msgs.sort_by(|a, b| b.time.cmp(&a.time));
        let mut vus = HashSet::new();
        self.resultats_msgs.retain(|r| vus.insert((r.conv.clone(), r.id.clone())));
        self.resultats_msgs.truncate(150);
    }

    /// A clicked result: the conversation opens, scrolls to the message and highlights it.
    fn ouvrir_resultat(&mut self, conv: String, id: String) {
        if self.vue == Vue::Archives && !self.est_archivee(&conv) {
            self.vue = Vue::Tout;
        }
        self.choisir(conv.clone());
        self.surligne = Some(id.clone());
        self.fil_tours = 0;
        if self.messages.get(&conv).is_some_and(|l| l.iter().any(|m| m.id == id)) {
            self.a_defiler = Some(id);
        } else {
            // Not loaded yet: we look for it in the history, page by page.
            self.cible = Some(id);
            self.fil_plus_loin = true;
            if self.chargement.as_deref() != Some(conv.as_str()) {
                self.chercher_plus_loin();
            }
        }
    }

    // ---- Reactions ----

    /// Sets (or removes, if it's already mine) my reaction on a message of
    /// the open conversation. Shown right away; the bridge re-emits the message.
    fn reagir(&mut self, msg: &str, emoji: &str) {
        self.barre_reactions = None;
        self.reaction_cible = None;
        let Some(conv) = self.choisie.clone() else { return };
        if !service_de(&conv).reactions_envoyables() {
            return;
        }
        let Some(m) = self.messages.get(&conv).and_then(|l| l.iter().find(|m| m.id == msg)) else { return };
        if m.id == m.tmp_id {
            return;
        }
        let deja = m.reactions.iter().any(|r| r.from_me && r.emoji == emoji);
        self.poser_reaction(&conv, msg, if deja { "" } else { emoji });
    }

    /// My reaction on a message becomes this one (empty: none).
    fn poser_reaction(&mut self, conv: &str, msg: &str, emoji: &str) {
        if let Some(m) = self.messages.get_mut(conv).and_then(|l| l.iter_mut().find(|m| m.id == msg)) {
            m.reactions.retain(|r| !r.from_me);
            if !emoji.is_empty() {
                m.reactions.push(Reaction { emoji: emoji.into(), sender: t("Moi").into(), from_me: true });
            }
        }
        self.commande(json!({"cmd": "react", "conv": conv, "id": msg, "emoji": emoji}));
    }

    /// Resends a failed text message (local send never confirmed).
    fn reessayer(&mut self, id: &str) {
        let Some(conv) = self.choisie.clone() else { return };
        let Some(liste) = self.messages.get_mut(&conv) else { return };
        let Some(i) = liste.iter().position(|m| m.id == id && m.id == m.tmp_id && !m.text.is_empty()) else { return };
        let m = liste.remove(i);
        let tmp = self.en_attente(&conv, m.text.clone(), String::new(), Vec::new());
        self.commande(json!({"cmd": "send", "conv": conv, "text": m.text, "tmp_id": tmp}));
    }

    /// A local message awaiting the phone's confirmation.
    fn en_attente(&mut self, conv: &str, texte: String, media: String, pieces: Vec<Piece>) -> String {
        self.envoi_seq += 1;
        let tmp = format!("jasette_{}_{}", chrono::Utc::now().timestamp_millis(), self.envoi_seq);
        if self.choisie.as_deref() == Some(conv) {
            pop::arrive(&tmp, &texte);
        }
        self.messages.entry(conv.to_string()).or_default().push(Msg {
            id: tmp.clone(),
            conv: conv.to_string(),
            text: texte,
            media,
            from_me: true,
            sender: String::new(),
            time: chrono::Utc::now().timestamp_millis(),
            status: "ENVOI".into(),
            kind: String::new(),
            tmp_id: tmp.clone(),
            attachments: pieces,
            reactions: Vec::new(),
            read_by: Vec::new(),
            link_preview: None,
            mentions_me: false,
            reply_to_me: false,
            sender_id: String::new(),
            system: String::new(),
            edited: false,
        });
        self.descendre = true;
        tmp
    }

    fn envoyer(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.vocal.is_some() {
            self.arreter_vocal(true);
            cx.notify();
            return;
        }
        let texte = self.saisie.read(cx).value().trim().to_string();
        let Some(conv) = self.choisie.clone() else { return };
        // The conversation's own service must be ready (not Google's: a
        // server without Google Messages still sends on Messenger…).
        if texte.is_empty() || self.etat_de(service_de(&conv)) != Etat::Pret {
            return;
        }
        // Editing one of my messages (src/ouverts.rs): `edit`, not `send`.
        if self.envoyer_edition(&texte) {
            self.saisie.update(cx, |s, cx| s.set_value("", window, cx));
            cx.notify();
            return;
        }
        let tmp = self.en_attente(&conv, texte.clone(), String::new(), Vec::new());
        let mut cmd = json!({"cmd": "send", "conv": conv, "text": texte, "tmp_id": tmp});
        // Replying (src/options.rs): the message replied to.
        if let Some(r) = self.prendre_reponse(&conv) {
            cmd["reply_to"] = json!(r);
        }
        self.commande(cmd);
        self.son_envoi(&conv, false);
        self.saisie.update(cx, |s, cx| s.set_value("", window, cx));
        self.emojis_ouverts = false;
        cx.notify();
    }

    fn envoyer_fichier(&mut self, chemin: PathBuf, mime: Option<&str>) {
        let Some(conv) = self.choisie.clone() else { return };
        let reponse = self.prendre_reponse(&conv);
        self.envoyer_fichier_vers(&conv, chemin, mime, reponse);
    }

    /// Sends a file to a conversation (the open one, or a forward's), with
    /// the message it replies to, if any.
    fn envoyer_fichier_vers(&mut self, conv: &str, chemin: PathBuf, mime: Option<&str>, reponse: Option<String>) {
        let conv = conv.to_string();
        // Snapchat (experimental): JPEG or PNG photos only.
        if service_de(&conv) == Service::Snapchat && !snapchat::image_permise(mime.unwrap_or_default(), &chemin) {
            self.erreur = Some(ouverts::tr("Snapchat : photos JPEG ou PNG seulement.", "Snapchat: JPEG or PNG photos only.").into());
            return;
        }
        // TikTok (experimental): the same limit, in its website's messaging.
        if service_de(&conv) == Service::TikTok && !snapchat::image_permise(mime.unwrap_or_default(), &chemin) {
            self.erreur = Some(ouverts::tr("TikTok : photos JPEG ou PNG seulement.", "TikTok: JPEG or PNG photos only.").into());
            return;
        }
        let nom = chemin.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default();
        let ext = chemin.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
        let mime_local = mime.map(str::to_string).unwrap_or_else(|| {
            match ext.as_str() {
                "jpg" | "jpeg" => "image/jpeg",
                "png" => "image/png",
                "gif" => "image/gif",
                "webp" => "image/webp",
                "ogg" | "oga" | "opus" => "audio/ogg",
                "m4a" | "aac" => "audio/mp4",
                "mp3" => "audio/mpeg",
                "wav" => "audio/wav",
                _ => "application/octet-stream",
            }
            .to_string()
        });
        // The local preview: the attachment points to the file until the phone confirms.
        let id_local = format!("local:{}", chemin.display());
        let taille_fichier = std::fs::metadata(&chemin).map(|m| m.len() as i64).unwrap_or(0);
        let piece = Piece {
            media_id: id_local.clone(),
            key: String::new(),
            mime: mime_local,
            name: nom,
            size: taille_fichier,
            w: 0,
            h: 0,
        };
        self.medias.insert(id_local.clone(), chemin.clone());
        if piece.est_audio() {
            self.calculer_onde(&id_local, &chemin);
        }
        let tmp = self.en_attente(&conv, String::new(), String::new(), vec![piece]);
        self.son_envoi(&conv, false);
        let mut cmd = json!({
            "cmd": "send_media", "conv": conv, "path": chemin, "tmp_id": tmp, "mime": mime.unwrap_or_default()
        });
        if let Some(r) = reponse {
            cmd["reply_to"] = json!(r);
        }
        self.commande(cmd);
    }

    /// Computes a voice note's waveform on a separate thread.
    fn calculer_onde(&mut self, id: &str, chemin: &std::path::Path) {
        if self.ondes.contains_key(id) || !self.ondes_demandees.insert(id.to_string()) {
            return;
        }
        let (id, chemin, boite) = (id.to_string(), chemin.to_path_buf(), self.ondes_pretes.clone());
        std::thread::spawn(move || {
            if let Some((barres, duree)) = calculer_onde(&chemin)
                && let Ok(mut b) = boite.lock()
            {
                b.push((id, barres, duree));
            }
        });
    }

    fn arreter_lecture(&mut self) -> Option<(String, f32)> {
        let mut l = self.lecture.take()?;
        let pos = l.position();
        let _ = l.enfant.kill();
        let _ = l.enfant.wait();
        Some((l.media_id, pos))
    }

    /// Opens the gallery: all accounts (`None`) or one conversation.
    fn ouvrir_galerie(&mut self, conv: Option<String>) {
        self.section = None;
        if conv.is_none() && !self.galerie_chargee {
            // Google has no "media list": we load the recent messages
            // of each conversation, and the gallery fills up.
            self.galerie_chargee = true;
            // Not large spaces (Discord server channels…), and only
            // the newest: each page goes to every device.
            let ids: Vec<String> = self
                .convs
                .iter()
                .filter(|c| !c.large)
                .map(|c| c.id.clone())
                .filter(|id| !self.messages.contains_key(id) && !self.privee(id))
                .take(GALERIE_CONVS)
                .collect();
            for id in ids {
                self.commande(json!({"cmd": "messages", "conv": id, "count": 60}));
            }
        }
        self.galerie = Some(conv);
    }

    /// The media gallery: photos and videos, voice notes, files.
    fn galerie_vue(&mut self, cx: &mut Context<Self>) -> impl IntoElement {
        let filtre = self.galerie.clone().flatten();
        let mut pieces: Vec<(Msg, Piece)> = self
            .messages
            .iter()
            .filter(|(conv, _)| match &filtre {
                Some(f) => f == *conv && (!self.privee(f) || self.vue_privee()),
                // Media from all conversations: without the private ones.
                None => !self.privee(conv),
            })
            .flat_map(|(_, l)| l.iter())
            .flat_map(|m| m.attachments.iter().map(move |p| (m.clone(), p.clone())))
            .collect();
        pieces.sort_by(|a, b| b.0.time.cmp(&a.0.time));
        let est_visuel = |p: &Piece| p.est_image() || p.mime.starts_with("video/");
        let onglet = self.galerie_onglet;
        let choisies: Vec<(Msg, Piece)> = pieces
            .into_iter()
            .filter(|(_, p)| match onglet {
                0 => est_visuel(p),
                1 => p.est_audio(),
                _ => !est_visuel(p) && !p.est_audio(),
            })
            .collect();
        // The first images of the grid (what you see on opening)
        // are downloaded; the others on click.
        if onglet == 0 {
            for (_, p) in choisies.iter().filter(|(_, p)| p.est_image()).take(GALERIE_IMAGES) {
                self.telecharger_auto(p);
            }
        }
        let nom_conv = |id: &str| -> String {
            self.conv(id).map(|c| self.nom_affiche(c)).unwrap_or_else(|| t("Sans nom").into())
        };
        let titre = match &filtre {
            Some(id) => format!("{} · {}", t("Médias"), nom_conv(id)),
            None => t("Médias").to_string(),
        };

        let mut onglets = div().flex().flex_row().gap(px(6.));
        for (i, nom) in [t("Photos et vidéos"), t("Vocaux"), t("Fichiers")].into_iter().enumerate() {
            let actif = onglet as usize == i;
            onglets = onglets.child(
                div()
                    .id(("onglet-galerie", i))
                    .px(px(14.))
                    .py(px(6.))
                    .rounded(rayon(999.))
                    .cursor_pointer()
                    .text_size(px(13.))
                    .when(actif, |d| d.bg(th().accent).text_color(blanc(1.)))
                    .when(!actif, |d| d.bg(th().survol).text_color(th().texte).hover(|s| s.opacity(0.8)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.galerie_onglet = i as u8;
                        cx.notify();
                    }))
                    .child(nom),
            );
        }

        let mut contenu = div().flex().flex_col().gap(px(8.)).p(px(20.));
        if choisies.is_empty() {
            contenu = contenu.child(div().p(px(20.)).text_color(th().texte_pale).child(if self.galerie_chargee || filtre.is_some() {
                t("Rien ici pour l'instant.")
            } else {
                t("Chargement…")
            }));
        } else if onglet == 0 {
            let mut grille = div().flex().flex_row().flex_wrap().gap(px(8.));
            for (i, (m, p)) in choisies.iter().enumerate() {
                let chemin = self.medias.get(&p.media_id).cloned();
                let video = p.mime.starts_with("video/");
                let piece = p.clone();
                let ouvrir = chemin.clone();
                grille = grille.child(
                    div()
                        .id(("vignette", i))
                        .relative()
                        .size(px(150.))
                        .rounded(rayon(10.))
                        .overflow_hidden()
                        .bg(th().surface)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.85))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            match (&ouvrir, video) {
                                (Some(c), false) => {
                                    // Full size: the original (Discord only gave a thumbnail).
                                    this.apercu = Some(this.originaux.get(&piece.media_id).unwrap_or(c).clone());
                                    if vignette_possible(&piece) && !this.originaux.contains_key(&piece.media_id) {
                                        this.telecharger_original(&piece);
                                    }
                                }
                                (Some(c), true) => ouvrir_fichier(c),
                                (None, _) => {
                                    this.ouvrir_apres.insert(piece.media_id.clone());
                                    this.telecharger(&piece);
                                }
                            }
                            cx.notify();
                        }))
                        .child(match (&chemin, video) {
                            (Some(c), false) => img(c.clone()).size_full().rounded(rayon(10.)).object_fit(ObjectFit::Cover).into_any_element(),
                            _ => div()
                                .size_full()
                                .flex()
                                .items_center()
                                .justify_center()
                                .child(icone(if video { "play" } else { "image" }, 28., th().texte_pale))
                                .into_any_element(),
                        })
                        .child(div().absolute().right(px(6.)).bottom(px(6.)).child(logo_de(&m.conv, 18.))),
                );
            }
            contenu = contenu.child(grille);
        } else {
            for (m, p) in &choisies {
                let mut ligne = div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .p(px(10.))
                    .rounded(rayon(14.))
                    .bg(th().surface)
                    .child(logo_de(&m.conv, 22.))
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .w(px(200.))
                            .flex_none()
                            .child(div().truncate().text_color(th().texte_fort).child(nom_conv(&m.conv)))
                            .child(
                                div()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(format!("{} · {}", jour(m.time), heure(m.time, false))),
                            ),
                    );
                if onglet == 1 {
                    ligne = ligne.child(self.lecteur_vocal(m, p, cx));
                } else {
                    let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
                    let piece = p.clone();
                    ligne = ligne
                        .child(icone("file", 18., th().texte))
                        .child(div().flex_1().min_w(px(0.)).truncate().text_color(th().texte_fort).child(nom))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(taille(p.size)))
                        .child(
                            div()
                                .id(SharedString::from(format!("ouvrir-{}", p.media_id)))
                                .cursor_pointer()
                                .p(px(4.))
                                .rounded(rayon(8.))
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.ouvrir_piece(&piece);
                                    cx.notify();
                                }))
                                .child(icone("external-link", 16., th().accent)),
                        );
                }
                contenu = contenu.child(ligne);
            }
        }

        panneau(th().fil, th().rayon_fil)
            .flex_1()
            .h_full()
            .flex()
            .flex_col()
            .overflow_hidden()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(20.))
                    .pt(px(18.))
                    .pb(px(12.))
                    .child(icone("images", 22., th().texte_fort))
                    .child(div().flex_1().truncate().text_size(px(18.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(titre))
                    .child(onglets)
                    .when(filtre.is_some(), |d| {
                        d.child(
                            div()
                                .id("fermer-galerie")
                                .cursor_pointer()
                                .p(px(6.))
                                .rounded(rayon(999.))
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.galerie = None;
                                    cx.notify();
                                }))
                                .child(icone("x", 18., th().texte)),
                        )
                    }),
            )
            .child(div().id("galerie").flex_1().min_h(px(0.)).overflow_y_scroll().child(contenu))
    }

    /// Play / pause of a voice note, in the bubble.
    fn basculer_lecture(&mut self, p: &Piece) {
        let Some(chemin) = self.medias.get(&p.media_id).cloned() else {
            self.telecharger(p);
            return;
        };
        let duree = self.ondes.get(&p.media_id).map(|o| o.1).unwrap_or(0.);
        // The same voice note: pause, and we remember where we were.
        if let Some((id, pos)) = self.arreter_lecture() {
            if id == p.media_id {
                self.pauses.insert(id, pos);
                return;
            }
        }
        let mut depuis = self.pauses.remove(&p.media_id).unwrap_or(0.);
        if duree > 0. && depuis >= duree - 0.05 {
            depuis = 0.;
        }
        // macOS: ffplay if installed, otherwise afplay.
        #[cfg(target_os = "macos")]
        {
            match macos::lecture_vocal(&chemin, depuis) {
                Ok(enfant) => {
                    self.lecture = Some(Lecture { media_id: p.media_id.clone(), enfant, debut: Instant::now(), depuis })
                }
                Err(e) => self.erreur = Some(format!("Lecture : {e}")),
            }
            return;
        }
        match std::process::Command::new("ffplay")
            .args(["-nodisp", "-autoexit", "-loglevel", "quiet", "-ss", &format!("{depuis:.2}")])
            .arg(&chemin)
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .spawn()
        {
            Ok(enfant) => {
                self.lecture = Some(Lecture { media_id: p.media_id.clone(), enfant, debut: Instant::now(), depuis })
            }
            Err(e) => self.erreur = Some(format!("Lecture : {e}")),
        }
    }

    /// A conversation's avatar: its photo, otherwise (group) the mosaic of
    /// its members, otherwise the initials.
    fn avatar_conv(&self, conv: &Conv, nom: &str, taille: f32) -> AnyElement {
        // Another assistant has no photo: its mark is the profile. The badge stays beside it.
        if let Some(i) = ia_autre(&conv.id) {
            return avatar_ia(i, taille);
        }
        // A channel without its own image takes its parent's icon (server…).
        let photo = self.photo_conv(conv).or_else(|| self.icone_parent(conv));
        if conv.group
            && photo.is_none()
            && let Some(membres) = self.mosaiques.get(&conv.id)
        {
            return mosaique(membres, taille);
        }
        avatar(nom, &conv.color, conv.group, photo, taille)
    }

    /// The icon of a large space's parent (the parent's `avatar` event).
    fn icone_parent(&self, conv: &Conv) -> Option<&PathBuf> {
        if conv.parent.is_empty() {
            return None;
        }
        self.avatars.get(&format!("{}{}", service_de(&conv.id).prefixe(), conv.parent))
    }

    /// The photo shown for a conversation: the one picked by hand
    /// (card's pencil), otherwise that of its person's main
    /// conversation, otherwise its own.
    fn photo_conv(&self, conv: &Conv) -> Option<&PathBuf> {
        self.photo_perso(conv)
            .or_else(|| self.principale_de(conv).and_then(|p| self.photo_propre(p)))
            .or_else(|| self.photo_propre(conv))
    }

    /// A conversation's own photo. Setting on: the phone contact's
    /// (Google one-to-one: same number; Messenger and Instagram, if chosen: same exact
    /// folded name), otherwise the service's. Groups keep theirs.
    fn photo_propre(&self, conv: &Conv) -> Option<&PathBuf> {
        let service = self.avatars.get(&conv.id);
        if conv.group || !self.reglages.photos_contacts {
            return service;
        }
        let contact = match service_de(&conv.id) {
            Service::GoogleMessages => {
                let numero = if conv.number.is_empty() { conv.members.first().map(String::as_str).unwrap_or("") } else { &conv.number };
                cle_numero(numero).and_then(|k| self.photos_numeros.get(&k))
            }
            _ if self.reglages.photos_contacts_meta => {
                let nom = plier(conv.name.trim());
                if nom.is_empty() { None } else { self.photos_noms.get(&nom) }
            }
            _ => None,
        };
        contact.or(service)
    }

    /// The Google bridge's `contacts` list: both photo tables, rebuilt from scratch.
    fn contacts_recus(&mut self, v: &Value) {
        let mut numeros = HashMap::new();
        // Folded name → the photo, or None if two different contacts share that name.
        let mut noms: HashMap<String, Option<Option<String>>> = HashMap::new();
        for x in v["items"].as_array().map(Vec::as_slice).unwrap_or_default() {
            let chemin = x.get("path").and_then(Value::as_str).filter(|p| !p.is_empty()).map(str::to_string);
            if let (Some(cle), Some(c)) = (x.get("id").and_then(Value::as_str).and_then(cle_numero), &chemin) {
                numeros.entry(cle).or_insert_with(|| c.clone());
            }
            let nom = plier(x.get("name").and_then(Value::as_str).unwrap_or_default().trim());
            if nom.is_empty() {
                continue;
            }
            // The same contact comes back once per number, with the same photo:
            // a different (or missing) photo means another contact.
            noms.entry(nom)
                .and_modify(|e| {
                    if e.as_ref().is_some_and(|p| *p != chemin) {
                        *e = None;
                    }
                })
                .or_insert(Some(chemin));
        }
        // Photos are squared only once per path.
        let mut carres: HashMap<String, PathBuf> = HashMap::new();
        let mut au_carre = |c: String| carres.entry(c.clone()).or_insert_with(|| carre(PathBuf::from(c))).clone();
        self.photos_numeros = numeros.into_iter().map(|(k, c)| (k, au_carre(c))).collect();
        // Each contact's name and number: the bridge for the person card.
        self.contacts_tel = v["items"]
            .as_array()
            .map(Vec::as_slice)
            .unwrap_or_default()
            .iter()
            .filter_map(|x| {
                let nom = x.get("name")?.as_str()?.trim();
                let num = personne::cle_tel(x.get("id")?.as_str()?)?;
                (!nom.is_empty()).then(|| (nom.to_string(), num))
            })
            .take(20_000)
            .collect();
        self.photos_noms = noms.into_iter().filter_map(|(k, e)| Some((k, au_carre(e??)))).collect();
    }

    fn photo_moi(&self) -> Option<PathBuf> {
        match self.reglages.avatar_source.as_str() {
            "google" => self.avatar_google.clone(),
            "fichier" => self.reglages.avatar_fichier.clone().filter(|p| p.is_file()),
            cle => SERVICES_META.into_iter().find(|s| s.cle() == cle).and_then(|s| self.meta(s).avatar.clone()),
        }
    }

    /// My avatar: the chosen photo, otherwise the initial on green.
    fn mon_avatar(&self, initiale: &str, taille: f32) -> AnyElement {
        if let Some(photo) = self.photo_moi() {
            return avatar("", "", false, Some(&photo), taille);
        }
        if retro::retro() {
            return retro::cadre_avatar(taille, |t| {
                div()
                    .flex_none()
                    .size(px(t))
                    .rounded(rayon(t * 0.11))
                    .bg(fond_avatar(c(0x34d399), c(0x059669)))
                    .flex()
                    .items_center()
                    .justify_center()
                    .text_size(px(t * 0.42))
                    .text_color(blanc(1.))
                    .font_weight(FontWeight::BOLD)
                    .child(initiale.to_string())
                    .into_any_element()
            });
        }
        div()
            .flex_none()
            .size(px(taille))
            .rounded(rayon(taille))
            .bg(fond_avatar(c(0x34d399), c(0x059669)))
            .border_1()
            .border_color(ton(blanc(0.85), th().bord_avatar))
            .flex()
            .items_center()
            .justify_center()
            .text_color(blanc(1.))
            .font_weight(FontWeight::BOLD)
            .child(initiale.to_string())
            .into_any_element()
    }

    /// The « D'où vient mon avatar ? » (Where does my avatar come from?) menu.
    fn menu_avatar_vue(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let actuel = if self.reglages.avatar_source.is_empty() { "initiale" } else { self.reglages.avatar_source.as_str() };
        let ligne = |id: &'static str, source: &'static str, titre: &'static str, detail: String, vignette: AnyElement, dispo: bool| {
            let choisi = actuel == source;
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(10.))
                .py(px(7.))
                .rounded(rayon(12.))
                .when(choisi, |d| d.bg(ton(blanc(0.9), th().menu_champ)))
                .when(dispo, |d| d.cursor_pointer().hover(|s| s.bg(ton(blanc(0.75), th().menu_champ))))
                .when(!dispo, |d| d.opacity(0.5))
                .child(vignette)
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .flex_1()
                        .min_w(px(0.))
                        .child(div().text_size(px(14.)).text_color(th().texte_fort).child(titre))
                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                )
                .when(choisi, |d| d.child(icone("check", 16., th().accent)))
        };
        let avec_badge = |photo: AnyElement, s: Service| {
            div()
                .relative()
                .flex_none()
                .child(photo)
                .child(div().absolute().right(px(-3.)).bottom(px(-3.)).child(logo(s, 15.)))
                .into_any_element()
        };
        let google_dispo = self.avatar_google.is_some();
        let fichier = self.reglages.avatar_fichier.clone().filter(|p| p.is_file());
        verre(0.94, 18.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .mx(px(4.))
            .mb(px(8.))
            .p(px(6.))
            .flex()
            .flex_col()
            .gap(px(2.))
            .child(
                ligne(
                    "av-google",
                    "google",
                    t("Avatar de Google Messages"),
                    if google_dispo { t("Votre fiche sur le téléphone").into() } else { t("Aucune photo trouvée").into() },
                    avec_badge(avatar("G", "", false, self.avatar_google.as_ref(), 34.), Service::GoogleMessages),
                    google_dispo,
                )
                .when(google_dispo, |d| {
                    d.on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "google".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    }))
                }),
            )
            .child(
                ligne(
                    "av-fb",
                    "messenger",
                    t("Avatar de Facebook"),
                    if self.messenger.avatar.is_some() {
                        self.messenger.nom.clone().unwrap_or_else(|| "Messenger".into())
                    } else {
                        t("Quand Messenger sera connecté").into()
                    },
                    avec_badge(avatar("F", "#0084ff", false, self.messenger.avatar.as_ref(), 34.), Service::Messenger),
                    self.messenger.avatar.is_some(),
                )
                .when(self.messenger.avatar.is_some(), |d| {
                    d.on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "messenger".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    }))
                }),
            )
            .when(self.instagram.avatar.is_some(), |d| {
                d.child(
                    ligne(
                        "av-ig",
                        "instagram",
                        t("Avatar d'Instagram"),
                        self.instagram.nom.clone().unwrap_or_else(|| "Instagram".into()),
                        avec_badge(avatar("I", "#d62976", false, self.instagram.avatar.as_ref(), 34.), Service::Instagram),
                        true,
                    )
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "instagram".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    })),
                )
            })
            // WhatsApp, Signal and X: only if they gave a photo.
            .children([Service::Threads, Service::WhatsApp, Service::Signal, Service::X, Service::Telegram, Service::Bluesky, Service::Discord, Service::Reddit, Service::LinkedIn, Service::Snapchat, Service::IMessage, Service::Slack, Service::GroupMe, Service::Irc, Service::Matrix, Service::Mastodon, Service::Xmpp, Service::Zulip].into_iter().filter(|s| self.meta(*s).avatar.is_some()).map(|svc| {
                let (id, titre, initiale, couleur) = match svc {
                    Service::Threads => ("av-threads", t("Avatar de Threads"), "T", "#000000"),
                    Service::WhatsApp => ("av-wa", t("Avatar de WhatsApp"), "W", "#25d366"),
                    Service::Signal => ("av-signal", t("Avatar de Signal"), "S", "#3a76f0"),
                    Service::Telegram => ("av-telegram", t("Avatar de Telegram"), "T", "#2aabee"),
                    Service::Bluesky => ("av-bluesky", t("Avatar de Bluesky"), "B", "#1185fe"),
                    Service::Discord => ("av-discord", t("Avatar de Discord"), "D", "#5865f2"),
                    Service::Reddit => ("av-reddit", t("Avatar de Reddit"), "R", "#ff4500"),
                    Service::TikTok => ("av-tiktok", t("Avatar de TikTok"), "T", "#010101"),
                    Service::LinkedIn => ("av-linkedin", t("Avatar de LinkedIn"), "L", "#0a66c2"),
                    Service::Snapchat => ("av-snapchat", t("Avatar de Snapchat"), "S", "#fffc00"),
                    Service::IMessage => ("av-imessage", t("Avatar d'iMessage"), "A", "#34c759"),
                    Service::Slack => ("av-slack", t("Avatar de Slack"), "S", "#4a154b"),
                    Service::GroupMe => ("av-groupme", t("Avatar de GroupMe"), "G", "#00aff0"),
                    Service::Irc => ("av-irc", t("Avatar de IRC"), "#", "#4e6e58"),
                    Service::Matrix => ("av-matrix", t("Avatar de Matrix"), "M", "#0dbd8b"),
                    Service::Mastodon => ("av-mastodon", t("Avatar de Mastodon"), "M", "#6364ff"),
                    Service::Xmpp => ("av-xmpp", t("Avatar de XMPP"), "X", "#1d63ed"),
                    Service::Zulip => ("av-zulip", t("Avatar de Zulip"), "Z", "#6492fe"),
                    _ => ("av-x", t("Avatar de X"), "X", "#000000"),
                };
                let compte = self.meta(svc);
                ligne(
                    id,
                    svc.cle(),
                    titre,
                    compte.nom.clone().unwrap_or_else(|| svc.court().into()),
                    avec_badge(avatar(initiale, couleur, false, compte.avatar.as_ref(), 34.), svc),
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    this.reglages.avatar_source = svc.cle().into();
                    this.reglages.garder();
                    this.menu_avatar = false;
                    cx.notify();
                }))
            }))
            .child(
                ligne(
                    "av-fichier",
                    "fichier",
                    t("Choisir une image…"),
                    fichier
                        .as_ref()
                        .and_then(|p| p.file_name())
                        .map(|n| n.to_string_lossy().to_string())
                        .unwrap_or_else(|| t("Une photo de votre ordinateur").into()),
                    match &fichier {
                        Some(p) => avatar("", "", false, Some(p), 34.),
                        None => div()
                            .size(px(34.))
                            .flex_none()
                            .rounded(rayon(34.))
                            .bg(ton(blanc(0.8), th().menu_champ))
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(icone("image", 16., th().texte))
                            .into_any_element(),
                    },
                    true,
                )
                .on_click(cx.listener(|this, _, _, cx| this.choisir_photo(cx))),
            )
            .child(
                ligne("av-initiale", "initiale", t("Initiale"), t("Sans photo").into(), self.initiale_seule(34.), true)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.reglages.avatar_source = "initiale".into();
                        this.reglages.garder();
                        this.menu_avatar = false;
                        cx.notify();
                    })),
            )
    }

    fn initiale_seule(&self, taille: f32) -> AnyElement {
        div()
            .flex_none()
            .size(px(taille))
            .rounded(rayon(taille))
            .bg(fond_avatar(c(0x34d399), c(0x059669)))
            .flex()
            .items_center()
            .justify_center()
            .text_color(blanc(1.))
            .font_weight(FontWeight::BOLD)
            .child("J")
            .into_any_element()
    }

    fn choisir_photo(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            if let Ok(Ok(Some(chemins))) = choix.await
                && let Some(ch) = chemins.into_iter().next()
            {
                let _ = this.update(cx, |this, cx| {
                    this.reglages.avatar_fichier = Some(ch);
                    this.reglages.avatar_source = "fichier".into();
                    this.reglages.garder();
                    this.menu_avatar = false;
                    cx.notify();
                });
            }
        })
        .detach();
    }

    /// What « Coller » (Paste) found in the clipboard: copied images and
    /// files go out as attachments. False: nothing like that (just
    /// text), the input pastes it itself.
    fn coller_pieces(&mut self, item: &gpui::ClipboardItem, cx: &mut Context<Self>) -> bool {
        if self.choisie.is_none() {
            return false;
        }
        let mut envoye = false;
        for entree in item.entries() {
            match entree {
                gpui::ClipboardEntry::Image(image) => {
                    envoye |= self.envoyer_image_collee(image.bytes(), image.format.extension(), image.format.mime_type());
                }
                gpui::ClipboardEntry::ExternalPaths(chemins) => {
                    for ch in chemins.paths().iter().filter(|p| p.is_file()) {
                        self.envoyer_fichier(ch.clone(), None);
                        envoye = true;
                    }
                }
                // Copied files that arrive as file:// addresses.
                gpui::ClipboardEntry::String(texte) => {
                    if let Some(fichiers) = collage::fichiers_du_texte(texte.text()) {
                        for ch in fichiers {
                            self.envoyer_fichier(ch, None);
                        }
                        envoye = true;
                    }
                }
            }
        }
        if envoye {
            cx.notify();
        }
        envoye
    }

    /// Linux: Ctrl+V read before the input (src/collage.rs), for the files
    /// copied in a file manager and the images gpui does not see.
    /// False: nothing for attachments, the paste goes on as before.
    #[cfg(target_os = "linux")]
    fn coller_linux(&mut self, cx: &mut Context<Self>) -> bool {
        if self.choisie.is_none() {
            return false;
        }
        let envoye = match collage::lire() {
            Some(collage::Collage::Fichiers(fichiers)) => {
                for ch in fichiers {
                    self.envoyer_fichier(ch, None);
                }
                true
            }
            Some(collage::Collage::Image(octets, ext, mime)) => self.envoyer_image_collee(&octets, ext, mime),
            None => false,
        };
        if envoye {
            cx.notify();
        }
        envoye
    }

    /// A pasted image: written to medias/colles, then sent.
    fn envoyer_image_collee(&mut self, octets: &[u8], ext: &str, mime: &str) -> bool {
        let dir = dossier_medias().join("colles");
        let _ = std::fs::create_dir_all(&dir);
        let chemin = dir.join(format!("image-{}.{ext}", chrono::Local::now().format("%Y%m%d-%H%M%S%3f")));
        if std::fs::write(&chemin, octets).is_err() {
            return false;
        }
        self.envoyer_fichier(chemin, Some(mime));
        true
    }

    /// Files dropped on the conversation: sent as attachments (folders ignored).
    fn deposer_fichiers(&mut self, chemins: &gpui::ExternalPaths, cx: &mut Context<Self>) {
        if self.choisie.is_none() {
            return;
        }
        for ch in chemins.paths().iter().filter(|p| p.is_file()) {
            self.envoyer_fichier(ch.clone(), None);
        }
        cx.notify();
    }

    /// The veil shown while files are dragged over the conversation (group
    /// `groupe`, the element that takes the drop): transparent otherwise, and
    /// it never catches the mouse.
    fn voile_depot(groupe: &'static str, rayon_coins: f32) -> gpui::Div {
        div()
            .absolute()
            .top_0()
            .bottom_0()
            .left_0()
            .right_0()
            .rounded(rayon(rayon_coins))
            .flex()
            .items_center()
            .justify_center()
            .text_size(px(16.))
            .font_weight(FontWeight::SEMIBOLD)
            .text_color(hsla(0., 0., 0., 0.))
            .border_2()
            .border_color(hsla(0., 0., 0., 0.))
            .group_drag_over::<gpui::ExternalPaths>(groupe, |s| {
                s.bg(alpha(th().accent, 0.14)).border_color(th().accent).text_color(th().accent)
            })
            .child(ouverts::tr("Déposer pour envoyer", "Drop to send"))
    }

    /// The paste listener set before the input's own (Linux), on its parent.
    fn capter_collage(&self, d: gpui::Div, cx: &mut Context<Self>) -> gpui::Div {
        #[cfg(target_os = "linux")]
        {
            let vue = cx.entity().downgrade();
            return d.capture_action(move |_: &gpui_base::input::Paste, _, cx| {
                if vue.update(cx, |this, cx| this.coller_linux(cx)).unwrap_or(false) {
                    cx.stop_propagation();
                }
            });
        }
        #[allow(unreachable_code)]
        {
            let _ = cx;
            d
        }
    }

    /// The "+": choose files to send.
    fn joindre(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: true,
            prompt: Some(t("Envoyer").into()),
        });
        cx.spawn(async move |this, cx| {
            if let Ok(Ok(Some(chemins))) = choix.await {
                let _ = this.update(cx, |this, cx| {
                    for ch in chemins {
                        this.envoyer_fichier(ch, None);
                    }
                    cx.notify();
                });
            }
        })
        .detach();
    }

    /// The mic: one click records (PipeWire), another sends.
    fn basculer_vocal(&mut self) {
        if self.vocal.is_some() {
            self.arreter_vocal(true);
            return;
        }
        let dir = dossier_medias().join("vocaux");
        let _ = std::fs::create_dir_all(&dir);
        let fichier = dir.join(format!("vocal-{}.ogg", chrono::Local::now().format("%Y%m%d-%H%M%S")));
        // macOS: ffmpeg (AVFoundation) instead of pw-record.
        #[cfg(target_os = "macos")]
        {
            match macos::enregistrer_vocal(&fichier) {
                Ok(enfant) => self.vocal = Some(Vocal { enfant, fichier, debut: Instant::now() }),
                Err(e) => self.erreur = Some(format!("Micro : {e}")),
            }
            return;
        }
        match std::process::Command::new("pw-record")
            .args(["--channels", "1", "--rate", "48000"])
            .arg(&fichier)
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .spawn()
        {
            Ok(enfant) => self.vocal = Some(Vocal { enfant, fichier, debut: Instant::now() }),
            Err(e) => self.erreur = Some(format!("Micro : {e}")),
        }
    }

    fn arreter_vocal(&mut self, envoyer: bool) {
        let Some(mut v) = self.vocal.take() else { return };
        // SIGINT: pw-record cleanly finishes its file.
        let _ = std::process::Command::new("kill").args(["-INT", &v.enfant.id().to_string()]).status();
        let _ = v.enfant.wait();
        if envoyer && v.debut.elapsed() >= Duration::from_millis(600) && v.fichier.is_file() {
            self.envoyer_fichier(v.fichier, Some("audio/ogg"));
        } else {
            let _ = std::fs::remove_file(&v.fichier);
        }
    }

    /// Is the thread at the bottom (within 80 px)?
    fn fil_pres_du_bas(&self) -> bool {
        -self.defile.offset().y >= self.defile.max_offset().y - px(80.)
    }

    /// Scrolls smoothly to the bottom of the thread (about 180 ms), giving
    /// the new bubble time to take its place.
    fn descendre_doucement(&self, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        cx.spawn(async move |_, cx| {
            // One frame: the bubble enters the layout.
            cx.background_executor().timer(Duration::from_millis(16)).await;
            cx.update(|cx| cx.refresh_windows());
            cx.background_executor().timer(Duration::from_millis(16)).await;
            for k in 1..=8 {
                let o = h.offset();
                let but = -h.max_offset().y;
                let y = o.y + (but - o.y) * (k as f32 / 8.);
                h.set_offset(point(o.x, y));
                cx.update(|cx| cx.refresh_windows());
                cx.background_executor().timer(Duration::from_millis(22)).await;
            }
            h.scroll_to_bottom();
            cx.update(|cx| cx.refresh_windows());
        })
        .detach();
    }

    fn descendre_bientot(&self, cx: &mut Context<Self>) {
        let h = self.defile.clone();
        cx.spawn(async move |_, cx| {
            // Several times: large bubbles finish their layout one frame later.
            for attente in [16, 60, 180, 450] {
                cx.background_executor().timer(Duration::from_millis(attente)).await;
                h.scroll_to_bottom();
                cx.update(|cx| cx.refresh_windows());
            }
        })
        .detach();
    }

    // ---- Drawing: the rail ----

    fn bouton_rail(id: &'static str, actif: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .relative()
            .size(px(44.))
            .rounded(rayon(14.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            // th().choisi is the dark theme's 0x3a3a3c; in EGA, the selection blue.
            .when(actif && !retro::retro(), |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
            .when(!actif && !retro::retro(), |d| d.hover(|s| s.bg(ton(blanc(0.5), c(0x2c2c2e)))))
            // Live: the chosen key white with a blue edge; Sirène: pressed in.
            .when(actif && th().live, |d| {
                d.rounded(px(10.))
                    .border_1()
                    .border_color(c(0x6fa0de))
                    .bg(linear_gradient(180., linear_color_stop(c(0xffffff), 0.), linear_color_stop(c(0xd4e6fa), 1.)))
            })
            .when(!actif && th().live, |d| d.rounded(px(10.)).hover(|s| s.bg(blanc(0.6))))
            .when(actif && th().sirene, |d| d.bg(c(0xe8e6e0)).shadow(retro::relief(true)))
            .when(!actif && th().sirene, |d| d.hover(|s| s.shadow(retro::relief(false))))
    }

    fn rail(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let en_reglages = self.section.is_some();
        // Connected services, and how many fit in the height measured
        // at the last draw: the fixed buttons above the line, the gear
        // and my avatar below always stay visible.
        let services = self.services_rail();
        let fixes = if self.prive.deverrouille { 6. } else { 5. };
        // py 14 × 2, the fixed buttons and the two at the bottom (44 px), the line
        // (1 + 2 × 4), the 8 px gaps between all these children and the flexible space.
        let occupe = 28. + (fixes + 2.) * 44. + 9. + 8. * (fixes + 3.);
        let (n_montres, plus) = if self.haut_rail.get() > 0. {
            tuiles_rail(services.len(), self.haut_rail.get() - occupe, 52., 12.)
        } else {
            (services.len(), false)
        };
        let montres = &services[..n_montres];
        let haut_rail = self.haut_rail.clone();
        let non_lus = self.non_lus();
        let non_lus_groupes = self.non_lus_groupes();
        let non_lus_archives = self.non_lus_archives();
        let initiale = self
            .reglages
            .email
            .as_deref()
            .and_then(|e| e.chars().next())
            .or_else(|| std::env::var("USER").ok().and_then(|u| u.chars().next()))
            .unwrap_or('J')
            .to_uppercase()
            .to_string();
        panneau(th().rail, th().rayon_rail)
            .when(th().live, |d| {
                d.bg(linear_gradient(180., linear_color_stop(c(0xd6e8fb), 0.), linear_color_stop(c(0xb9d6f6), 1.)))
            })
            .when(th().sirene, |d| d.p(px(0.)).shadow(retro::relief(false)))
            .w(px(68.))
            .flex_none()
            .h_full()
            .flex()
            .flex_col()
            .items_center()
            .gap(px(8.))
            .py(px(14.))
            .child(
                Self::bouton_rail("r-tout", !en_reglages && self.vue == Vue::Tout)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Tout;
                        // An open group (automatic grouping) closes.
                        this.groupe_ouvert = None;
                        cx.notify();
                    }))
                    .child(icone("inbox", 22., th().texte_fort))
                    .when(non_lus > 0, |d| d.child(pastille_nombre(non_lus, th().accent))),
            )
            .child(
                Self::bouton_rail("r-favoris", !en_reglages && self.galerie.is_none() && self.vue == Vue::Favoris)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Favoris;
                        cx.notify();
                    }))
                    .child(icone("star", 22., ton(th().texte_fort, th().icone))),
            )
            // The Groups tab: Discord servers, Telegram channels, WhatsApp
            // communities… (PROTOCOLE.md §5.13).
            .child(
                Self::bouton_rail("r-groupes", !en_reglages && self.galerie.is_none() && self.vue == Vue::Groupes)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        if this.vue == Vue::Groupes {
                            // A second click goes back to the services list.
                            this.serveur_ouvert = None;
                        }
                        this.vue = Vue::Groupes;
                        cx.notify();
                    }))
                    .child(icone("users", 22., ton(th().texte_fort, th().icone)))
                    // Red when I'm mentioned there (badge only: nothing
                    // comes back into the inbox).
                    .when(non_lus_groupes > 0, |d| {
                        d.child(pastille_nombre(
                            non_lus_groupes,
                            if self.mentions_groupes() { c(DANGER) } else { ton(th().texte_pale, th().accent) },
                        ))
                    }),
            )
            .child(
                Self::bouton_rail("r-archives", !en_reglages && self.vue == Vue::Archives)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Archives;
                        if !this.archives_chargees {
                            this.archives_chargees = true;
                            this.commande(json!({"cmd": "conversations", "folder": "archive", "count": 100}));
                        }
                        cx.notify();
                    }))
                    .child(icone("archive", 22., ton(th().texte_fort, th().icone)))
                    .when(non_lus_archives > 0, |d| d.child(pastille_nombre(non_lus_archives, ton(th().texte_pale, th().accent)))),
            )
            // The Private view: only while it is unlocked.
            .when(self.prive.deverrouille, |d| {
                d.child(
                    Self::bouton_rail("r-privees", !en_reglages && self.galerie.is_none() && self.vue == Vue::Privees)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.ouvrir_privees();
                            cx.notify();
                        }))
                        .child(icone("lock-keyhole", 22., ton(th().texte_fort, th().icone))),
                )
            })
            .child(
                Self::bouton_rail("r-medias", !en_reglages && self.galerie == Some(None))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.ouvrir_galerie(None);
                        cx.notify();
                    }))
                    .child(icone("images", 22., ton(th().texte_fort, th().icone))),
            )
            .child(div().w(px(32.)).h(px(1.)).my(px(4.)).bg(ton(blanc(0.8), c(0x38383a))))
            .children(montres.iter().map(|svc| self.tuile_rail(*svc, en_reglages, cx)))
            // Overflow: services that don't fit move into a
            // modal; "•••" takes the last spot (never otherwise).
            .when(plus, |d| {
                let caches = &services[montres.len()..];
                let actif = !en_reglages && caches.iter().any(|s| self.vue == Vue::Service(*s));
                let n: usize = caches.iter().map(|s| self.non_lus_service(*s)).sum();
                d.child(
                    Self::bouton_rail("r-plus-services", actif || self.modale_services)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.modale_services = true;
                            cx.notify();
                        }))
                        .child(icone("ellipsis", 22., ton(th().texte_fort, th().icone)))
                        .when(n > 0, |d| d.child(pastille_nombre(n, ton(c(DANGER), th().accent)))),
                )
            })
            .child(div().flex_1())
            // The gear: Settings; my avatar, below: my profile
            // (« Quoi de neuf ? », the avatar), like « Moi » (Me) on Android.
            .child(
                Self::bouton_rail("r-reglages", en_reglages && self.section != Some(Section::Moi))
                    .on_click(cx.listener(|this, _, _, cx| {
                        // On entering Settings: the accounts list, not
                        // an add screen left open from a previous visit.
                        if this.section.is_none() || this.section == Some(Section::Moi) {
                            this.ajout_compte = false;
                            this.ajout_service = None;
                            this.section = Some(Section::Comptes);
                        }
                        cx.notify();
                    }))
                    .child(icone("settings", 22., ton(th().texte_fort, th().icone))),
            )
            .child(
                Self::bouton_rail("r-moi", self.section == Some(Section::Moi))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = Some(Section::Moi);
                        cx.notify();
                    }))
                    .child(self.mon_avatar(&initiale, 36.))
                    // My « Quoi de neuf ? » note: a thought bubble on the avatar.
                    .children(self.bulle_note_avatar()),
            )
            // The rail's real height (resized window, Sirène's menu
            // bar…): measured at every draw, a redraw if it changes.
            .relative()
            .child(
                gpui::canvas(
                    move |bornes, fenetre, _| {
                        let h = f32::from(bornes.size.height);
                        if (haut_rail.get() - h).abs() > 0.5 {
                            haut_rail.set(h);
                            fenetre.refresh();
                        }
                    },
                    |_, _, _, _| {},
                )
                .absolute()
                .top_0()
                .left_0()
                .size_full(),
            )
    }

    /// The left column's services, in its order: Google, then
    /// the other known accounts.
    fn services_rail(&self) -> Vec<Service> {
        let google = self.etat != Etat::NonAssocie && !self.google_absent;
        self.reglages
            .services_ordonnes()
            .into_iter()
            .filter(|s| if *s == Service::GoogleMessages { google } else { self.meta(*s).deja_connu(*s) })
            .collect()
    }

    /// A service's tile in the left column.
    fn tuile_rail(&self, svc: Service, en_reglages: bool, cx: &mut Context<Self>) -> gpui::Stateful<Div> {
        let etat = self.etat_de(svc);
        let cache = self.reglages.service_cache(svc);
        let charge = matches!(etat, Etat::Association | Etat::Connexion | Etat::Reconnexion);
        // Google: always its unread (its tile only counts its own), an
        // alert for any trouble. The others: their unread only if they
        // are hidden from the inbox, an alert if the phone is offline.
        let (alerte, non_lus) = if svc == Service::GoogleMessages {
            let probleme = !matches!(etat, Etat::Pret | Etat::Demarrage);
            (probleme && !charge, if probleme { 0 } else { self.non_lus_service(svc) })
        } else {
            let hors = matches!(etat, Etat::TelephoneHorsLigne);
            (hors, if cache && !hors { self.non_lus_service(svc) } else { 0 })
        };
        Self::bouton_rail(svc.id_rail(), !en_reglages && self.vue == Vue::Service(svc))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.section = None;
                this.galerie = None;
                this.vue = Vue::Service(svc);
                cx.notify();
            }))
            .on_mouse_down(MouseButton::Right, cx.listener(move |this, _, _, cx| {
                this.menu_rail = Some(svc);
                cx.stop_propagation();
                cx.notify();
            }))
            .child(logo_tuile(svc, 32., cache))
            .when(charge, |d| d.child(pastille_chargement(svc.id_chargement())))
            .when(alerte, |d| d.child(pastille_alerte()))
            .when(non_lus > 0, |d| d.child(pastille_nombre(non_lus, ton(c(DANGER), th().accent))))
            .children(self.menu_rail_vue(svc, cx))
    }

    /// The rail's "•••" modal: all connected services, like
    /// Settings > Accounts (logo, name, account, state, unread). A click opens the
    /// service's view, like its tile.
    fn modale_services(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.modale_services {
            return None;
        }
        // Scrollable, never taller than the window (measured by the rail).
        let haut = self.haut_rail.get();
        let haut_liste = if haut > 0. { (haut - 90.).clamp(120., 420.) } else { 420. };
        let mut liste = div().id("modale-services-liste").flex().flex_col().gap(px(2.)).max_h(px(haut_liste)).overflow_y_scroll();
        for svc in self.services_rail() {
            let etat = self.etat_de(svc);
            let n = self.non_lus_service(svc);
            let actif = self.section.is_none() && self.vue == Vue::Service(svc);
            let compte = if svc == Service::GoogleMessages { None } else { self.meta(svc).nom.clone() };
            liste = liste.child(
                div()
                    .id(SharedString::from(format!("modale-service-{}", svc.id_rail())))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .rounded(rayon(12.))
                    .cursor_pointer()
                    .when(actif, |d| d.bg(th().choisi))
                    .when(!actif, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.modale_services = false;
                        this.section = None;
                        this.galerie = None;
                        this.vue = Vue::Service(svc);
                        cx.notify();
                    }))
                    .child(logo_tuile(svc, 36., self.reglages.service_cache(svc)))
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .child(div().text_size(px(14.5)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(nom_tuile(svc)))
                            .children(compte.map(|c| div().truncate().text_size(px(12.5)).text_color(th().texte).child(c)))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(6.))
                                    .child(div().size(px(8.)).rounded(rayon(4.)).bg(c(etat.couleur())))
                                    .child(div().text_size(px(12.5)).text_color(th().texte_pale).child(t(etat.texte()))),
                            ),
                    )
                    .when(n > 0, |d| {
                        d.child(
                            div()
                                .flex_none()
                                .px(px(7.))
                                .py(px(1.))
                                .rounded(rayon(999.))
                                .bg(th().accent)
                                .text_size(px(12.))
                                .text_color(blanc(1.))
                                .child(if n > 99 { "99+".to_string() } else { n.to_string() }),
                        )
                    }),
            );
        }
        Some(
            div()
                .id("modale-services")
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .items_center()
                .justify_center()
                .bg(hsla(0., 0., 0., 0.35))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.modale_services = false;
                    cx.notify();
                }))
                .child(
                    groupe()
                        .id("modale-services-carte")
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .w(px(380.))
                        .px(px(14.))
                        .py(px(14.))
                        .gap(px(8.))
                        .on_click(|_, _, cx| cx.stop_propagation())
                        .child(
                            div()
                                .px(px(10.))
                                .text_size(px(16.))
                                .font_weight(FontWeight::BOLD)
                                .text_color(th().texte_fort)
                                .child(t("Services")),
                        )
                        .child(liste),
                )
                .into_any_element(),
        )
    }

    /// The right-click menu on a service icon: show it in or hide it from
    /// the inbox. Painted over the list, to the right of the icon.
    fn menu_rail_vue(&self, svc: Service, cx: &mut Context<Self>) -> Option<gpui::Deferred> {
        if self.menu_rail != Some(svc) {
            return None;
        }
        let cache = self.reglages.service_cache(svc);
        let texte = if cache { t("Montrer dans la boîte de réception") } else { t("Cacher de la boîte de réception") };
        let menu = verre(0.96, 14.)
            .id("menu-rail")
            .absolute()
            .left(px(50.))
            .top(px(4.))
            .w(px(290.))
            .p(px(6.))
            .shadow(ombre_verre())
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .on_mouse_down_out(cx.listener(|this, _, _, cx| {
                this.menu_rail = None;
                cx.notify();
            }))
            .child(
                div()
                    .id("menu-rail-basculer")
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
                    .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.reglages.montrer_service(svc, cache);
                        this.reglages.garder();
                        this.menu_rail = None;
                        cx.notify();
                    }))
                    .child(icone(if cache { "eye" } else { "eye-off" }, 16., th().texte_fort))
                    .child(texte),
            );
        Some(gpui::deferred(menu).with_priority(1))
    }

    // ---- Drawing: the list ----

    fn correspond(&self, conv: &Conv) -> bool {
        // Private ones only in the Private view (unlocked), and nowhere else.
        if self.privee(&conv.id) != (self.vue == Vue::Privees) || (self.vue == Vue::Privees && !self.prive.deverrouille) {
            return false;
        }
        // The trash: in no list at all (Réglages > Poubelle shows it).
        if self.en_poubelle(&conv.id) {
            return false;
        }
        // Spam only in the Spam folder (not inbox, Head or search).
        if self.vue != Vue::Privees && self.en_spam(&conv.id) != (self.vue == Vue::Spam) {
            return false;
        }
        if self.non_lus_seulement && !conv.unread {
            return false;
        }
        // A hidden service: absent from the inbox (and its Head), favorites and
        // archives, no search; its own view always shows it.
        if matches!(self.vue, Vue::Tout | Vue::Favoris | Vue::Archives)
            && self.filtre.is_empty()
            && self.reglages.service_cache(service_de(&conv.id))
        {
            return false;
        }
        if let Vue::Service(s) = self.vue
            && service_de(&conv.id) != s
        {
            return false;
        }
        // Large spaces live in the Groups tab (§5.13).
        if matches!(self.vue, Vue::Tout | Vue::Service(_)) && self.hors_boite(conv) {
            return false;
        }
        if self.vue == Vue::Favoris && !self.reglages.etoiles.contains(&conv.id) {
            return false;
        }
        if self.filtre.is_empty() {
            return true;
        }
        plier(&conv.name).contains(&self.filtre)
            || plier(&self.nom_affiche(conv)).contains(&self.filtre)
            || plier(&conv.preview).contains(&self.filtre)
            || conv.members.iter().any(|m| plier(m).contains(&self.filtre))
            || self.messages.get(&conv.id).is_some_and(|l| l.iter().any(|m| plier(&m.text).contains(&self.filtre)))
    }

    fn bouton_icone(id: impl Into<gpui::ElementId>, nom: &'static str, actif: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .size(px(32.))
            .rounded(rayon(10.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(actif, |d| d.bg(alpha(th().accent, mesure(0.14, 0.25))))
            .hover(|s| s.bg(ton(blanc(0.6), c(0x3a3a3c))))
            .child(icone(nom, 18., if actif { th().accent } else { ton(th().texte_fort, th().icone) }))
    }

    fn colonne_liste(&self, cx: &mut Context<Self>) -> AnyElement {
        let titre = t(match self.vue {
            Vue::Tout => "Boîte de réception",
            Vue::Favoris => "Favoris",
            Vue::Groupes => "Canaux",
            Vue::Archives => "Archives",
            Vue::Privees => "Privées",
            Vue::Spam => "Spam",
            Vue::Service(s) => nom_tuile(s),
        });
        // The floating header's height: title row, fields, banner.
        let mut haut = 58.;
        let mut col = div()
            .flex()
            .flex_col()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(2.))
                    .pl(px(20.))
                    .pr(px(12.))
                    .pt(px(16.))
                    .pb(px(10.))
                    .child(
                        div()
                            .flex_1()
                            .truncate()
                            .text_size(px(mesure(18., 16.)))
                            .font_weight(FontWeight::BOLD)
                            .text_color(th().texte_fort)
                            .child(titre),
                    )
                    .when(self.vue == Vue::Privees, |d| d.child(self.bouton_verrouiller(cx)))
                    .when(self.vue == Vue::Favoris && self.reglages.etoiles.len() > 1, |d| {
                        d.child(
                            Self::bouton_icone("f-ordre", if self.reorganiser { "check" } else { "arrow-up-down" }, self.reorganiser)
                                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Réorganiser")).build(w, cx))
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.reorganiser = !this.reorganiser;
                                    cx.notify();
                                })),
                        )
                    })
                    // The profile drawing (an avatar without a photo), as a button.
                    .child(
                        Self::bouton_icone("f-profil", if self.empile_actif() { "jasette-stacked_on" } else { "jasette-stacked_off" }, false)
                            // On or off, the same color: only the drawing changes.
                            .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Empiler les profils")).build(w, cx))
                            // No person linked by hand yet: grayed, does nothing.
                            .when(!self.personnes_liees(), |d| d.opacity(0.35).cursor_default())
                            .when(self.personnes_liees(), |d| {
                                d.on_click(cx.listener(|this, _, _, cx| {
                                    this.reglages.empiler = !this.reglages.empiler;
                                    this.reglages.garder();
                                    cx.notify();
                                }))
                            }),
                    )
                    .child(Self::bouton_icone("f-nonlus", "list-filter", self.non_lus_seulement)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Non lus seulement")).build(w, cx))
                        .on_click(
                        cx.listener(|this, _, _, cx| {
                            this.non_lus_seulement = !this.non_lus_seulement;
                            cx.notify();
                        }),
                    ))
                    .child(Self::bouton_icone("f-cherche", "search", self.recherche_ouverte)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Rechercher")).build(w, cx))
                        .on_click(cx.listener(
                        |this, _, window, cx| {
                            this.recherche_ouverte = !this.recherche_ouverte;
                            if this.recherche_ouverte {
                                this.recherche.update(cx, |s, cx| s.focus(window, cx));
                            } else {
                                this.filtre.clear();
                                this.recherche.update(cx, |s, cx| s.set_value("", window, cx));
                            }
                            cx.notify();
                        },
                    )))
                    .child(Self::bouton_icone("f-nouveau", "square-pen", self.nouveau_ouvert)
                        .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Nouveau message")).build(w, cx))
                        .on_click(cx.listener(
                        |this, _, window, cx| {
                            this.basculer_nouveau(window, cx);
                            cx.notify();
                        },
                    ))),
            );
        let champ = |etat: &Entity<InputState>, nom: &'static str| {
            div().px(px(14.)).pb(px(10.)).child(
                champ_rond()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .pl(px(14.))
                    .pr(px(6.))
                    .py(px(2.))
                    .child(icone(nom, 15., th().texte_pale))
                    .child(div().flex_1().child(Input::new(etat).appearance(false).cleanable(true))),
            )
        };
        if self.nouveau_ouvert && self.groupe_neuf.details && self.choix_nouveau.pret() {
            // « Nouveau groupe »: the second step (src/nouveau.rs).
            let (vue, h) = self.vue_groupe_neuf(cx);
            col = col.child(vue);
            haut += h;
        } else if self.nouveau_ouvert {
            col = col.child(champ(&self.numero, "pen-line"));
            haut += 46.;
            let (entete, h) = self.entete_nouveau(cx);
            col = col.child(entete);
            haut += h;
            let (suggestions, n) = self.suggestions(cx);
            if n > 0 {
                col = col.child(suggestions);
                haut += 10. + n as f32 * 50.;
            }
        }
        if self.recherche_ouverte {
            col = col.child(champ(&self.recherche, "search"));
            haut += 46.;
        }
        // The service's status banner.
        if self.etat != Etat::Pret && self.etat != Etat::Demarrage && !self.banniere_fermee && !self.google_absent {
            let texte = match self.etat {
                Etat::NonAssocie => "Google Messages déconnecté".to_string(),
                e => format!("Google Messages · {}", e.texte()),
            };
            haut += 54.;
            col = col.child(
                div().px(px(12.)).pb(px(10.)).child(
                    verre(0.75, 16.)
                        .when(th().sombre, |d| d.bg(th().champ).rounded(rayon(12.)))
                        .id("banniere")
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(10.))
                        .px(px(12.))
                        .py(px(9.))
                        .cursor_pointer()
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.section = Some(Section::Comptes);
                            cx.notify();
                        }))
                        .child(logo(Service::GoogleMessages, 26.))
                        .child(div().flex_1().text_size(px(13.)).text_color(th().texte_fort).child(texte))
                        .child(
                            div()
                                .id("banniere-x")
                                .cursor_pointer()
                                .on_click(cx.listener(|this, _, _, cx| {
                                    this.banniere_fermee = true;
                                    cx.stop_propagation();
                                    cx.notify();
                                }))
                                .child(icone("x", 16., th().texte)),
                        ),
                ),
            );
        }
        // The Head, in the fixed header: the gradient starts below it.
        if let Some((head, h)) = self.head_entete(cx) {
            col = col.child(head);
            haut += h;
        }
        // Live and Sirène: no veils; the "me" strip, the header, then the list.
        if retro::retro() {
            let (moi, _) = self.moi_retro();
            let liste = div().relative().flex_1().min_h(px(0.)).child(self.liste(0., cx));
            let colonne = if th().live {
                panneau(th().liste, 0.).child(moi).child(col).child(liste)
            } else {
                div().child(moi).child(panneau(th().liste, 0.).flex_1().min_h(px(0.)).flex().flex_col().child(col).child(liste))
            };
            return colonne
                .relative()
                .flex()
                .flex_col()
                .w(px(370.))
                .h_full()
                .overflow_hidden()
                .children(self.carte_maj(cx))
                .into_any_element();
        }
        // Like the thread: the list goes under a frosted header that fades
        // out in a gradient, and never draws in the rounded corners.
        let givre = |a: f32| alpha(th().givre_liste, a);
        // The fade under the header only appears once the list is scrolled: at
        // rest, the first conversation isn't shaded.
        let defilee = self.defil_liste.offset().y < px(-1.);
        let haut_voile = if defilee { haut + 24. } else { haut };
        // The veils inset by one pixel (the glass edge), rounded like the panel.
        let r = (th().rayon_liste - 1.).max(0.);
        panneau(th().liste, th().rayon_liste)
            .relative()
            .w(px(370.))
            .h_full()
            .overflow_hidden()
            .child(
                div()
                    .absolute()
                    .top(px(MARGE_FIL))
                    .left_0()
                    .right_0()
                    .bottom(px(MARGE_FIL))
                    .child(self.liste(haut - MARGE_FIL + 4., cx)),
            )
            .child(
                div()
                    .absolute()
                    .top(px(1.))
                    .left(px(1.))
                    .right(px(1.))
                    .rounded_t(rayon(r))
                    .when(!th().ega, |d| {
                        d.h(px(haut_voile)).bg(if defilee {
                            linear_gradient(
                                180.,
                                linear_color_stop(givre(mesure(0.97, 1.)), haut / haut_voile),
                                linear_color_stop(givre(0.), 1.),
                            )
                        } else {
                            givre(mesure(0.97, 1.)).into()
                        })
                    })
                    // In EGA, a solid black header, cut clean by a rule.
                    .when(th().ega, |d| d.h(px(haut)).bg(givre(1.)).border_b_1().border_color(th().trait_fin))
                    .child(col),
            )
            .child(
                div()
                    .absolute()
                    .bottom(px(1.))
                    .left(px(1.))
                    .right(px(1.))
                    .h(px(if th().ega { MARGE_FIL } else { MARGE_FIL + 18. }))
                    .rounded_b(rayon(r))
                    .when(!th().ega, |d| {
                        d.bg(linear_gradient(
                            180.,
                            linear_color_stop(givre(0.), 0.),
                            linear_color_stop(givre(mesure(0.9, 1.)), 0.6),
                        ))
                    })
                    .when(th().ega, |d| d.bg(givre(1.))),
            )
            .children(self.carte_maj(cx))
            .into_any_element()
    }

    /// Marks changed here (Head, favorites, pins, order): we
    /// keep them, and send them to the Jasette server if there is one.
    fn marques_changees(&mut self) {
        let mut b = self.reglages.bloc();
        let trame = self.suivi_marques.changement(&mut b.copie);
        self.reglages.poser_bloc(b);
        self.reglages.garder();
        if let Some(t) = trame {
            self.envoyer_marques(t);
        }
        self.maj_cache_marques();
        self.photos_perso_a_faire = true;
    }

    /// An event from the server about marks: the local copy follows.
    fn marques_recues(&mut self, n: pont::NouvelleMarques) {
        let avant = self.reglages.bloc();
        let mut b = avant.clone();
        // A server other than the local marks' one: never synced with it.
        if let Some(cfg) = serveur_actif(&self.reglages)
            && b.serveur != cfg.empreinte
        {
            b.serveur = cfg.empreinte.clone();
            b.copie.version = 0;
        }
        let trame = self.suivi_marques.recu(n, &mut b.copie);
        if b != avant {
            let presence = b.copie.listes.presence_cachee != avant.copie.listes.presence_cachee;
            let notes = b.copie.listes.notes_contacts_cachees != avant.copie.listes.notes_contacts_cachees;
            let stories = b.copie.listes.stories != avant.copie.listes.stories;
            self.reglages.poser_bloc(b);
            self.reglages.garder();
            self.photos_perso_a_faire = true;
            if presence {
                // Set on another device.
                self.presence_reglee();
            }
            if notes {
                self.notes_reglees();
            }
            if stories {
                self.stories_reglees();
            }
            // Made private on another device: it leaves the screen here too.
            self.cacher_privees_ouvertes();
        }
        if let Some(t) = trame {
            self.envoyer_marques(t);
        }
    }

    /// The three services share the server connection: the first remote bridge is enough.
    fn envoyer_marques(&mut self, trame: Value) {
        let envoye = self.pont.as_ref().is_some_and(|p| p.envoyer_marques(&trame))
            || SERVICES_META.iter().any(|s| self.meta(*s).pont.as_ref().is_some_and(|p| p.envoyer_marques(&trame)));
        if !envoye {
            self.suivi_marques.envoi_rate();
        }
    }

    /// Moves a favorite up (-1) or down (+1) one step, and keeps the order.
    fn deplacer_favori(&mut self, id: &str, sens: i32) {
        let f = &mut self.reglages.etoiles;
        if let Some(i) = f.iter().position(|x| x == id) {
            let j = i as i32 + sens;
            if j >= 0 && (j as usize) < f.len() {
                f.swap(i, j as usize);
                self.marques_changees();
            }
        }
    }

    /// The Head: the avatar grid at the top of the list (Inbox, no search
    /// or filter), placed in the fixed header, outside the scrolling area: the
    /// header's fade starts below it and never covers it. Returns the
    /// grid and its height. 3 to 6 columns (88 px at most; avatars
    /// shrink to fit), as many rows as needed: all the Heads.
    fn head_entete(&self, cx: &mut Context<Self>) -> Option<(gpui::Stateful<Div>, f32)> {
        if !self.filtre.is_empty() || self.non_lus_seulement || self.vue != Vue::Tout {
            return None;
        }
        let tous: Vec<&Conv> = self.reglages.head.iter().filter_map(|id| self.conv(id)).filter(|c| self.correspond(c)).collect();
        if tous.is_empty() {
            return None;
        }
        // All the rows needed: no hidden Head.
        let cols = self.reglages.colonnes_head();
        let montres = tous;
        let rangees = montres.len().div_ceil(cols);
        let mesures = MesuresHead::pour(cols);
        let h_grille = rangees as f32 * mesures.cellule_h;
        // One more pixel: rounding must never wrap the last column.
        let mut grille = div().flex_none().flex().flex_row().flex_wrap().w(px(mesures.cellule_w * cols as f32 + 1.));
        for conv in &montres {
            let id = conv.id.clone();
            let choisie = self.choisie.as_deref() == Some(conv.id.as_str());
            let nom = self.nom_affiche(&conv);
            let prenom = if conv.group { nom.clone() } else { nom.split_whitespace().next().unwrap_or(&nom).to_string() };
            let pastille = (mesures.avatar * 0.22).round().max(9.);
            grille = grille.child(
                div()
                    .id(SharedString::from(format!("fav-{}", conv.id)))
                    .when(self.est_fantome(&conv.id), |d| d.opacity(0.45))
                    .w(px(mesures.cellule_w))
                    .h(px(mesures.cellule_h))
                    .flex()
                    .flex_col()
                    .items_center()
                    .justify_center()
                    .gap(px(mesures.ecart))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .when(choisie, |d| d.bg(th().choisi))
                    .when(!choisie, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.choisir(id.clone());
                        cx.notify();
                    }))
                    .child(
                        div()
                            .relative()
                            // Ringed if the contact has a story: clicking the ring opens it
                            // (the name, below, opens the conversation).
                            .child(self.avatar_story_cliquable(format!("story-head-{}", conv.id), conv, self.avatar_affiche(conv, mesures.avatar), cx))
                            .when(self.en_ligne(conv), |d| {
                                d.child(presence::point_presence(mesures.avatar, if choisie { th().choisi } else { th().liste }))
                            })
                            // The contact's Instagram note, in a small bubble above (src/notes.rs).
                            .children(self.bulle_note_head(conv, mesures.avatar, mesures.cellule_w + 10.))
                            .child(
                                div()
                                    .absolute()
                                    .right(px(0.))
                                    .bottom(px(0.))
                                    .child(logo_de(&conv.id, (mesures.avatar * 0.36).round().max(12.))),
                            )
                            // A near or past deadline (§10 bis): ✨ top right, as in the list
                            // (the unread dot then moves top left).
                            .children(
                                self.badge_echeance(&conv.id, (mesures.avatar * 0.36).round().max(12.))
                                    .map(|b| div().absolute().right(px(0.)).top(px(0.)).child(b)),
                            )
                            .when(conv.unread, |d| {
                                let echeance = self.contexte.echeance_de(&conv.id).is_some();
                                d.child(
                                    div()
                                        .absolute()
                                        .top(px(0.))
                                        .when(echeance, |d| d.left(px(0.)))
                                        .when(!echeance, |d| d.right(px(0.)))
                                        .size(px(pastille))
                                        .rounded(rayon(999.))
                                        .bg(th().accent)
                                        .border_2()
                                        .border_color(th().liste),
                                )
                            }),
                    )
                    .child(
                        div()
                            .w_full()
                            .h(px(mesures.texte_h + self.plus_liste()))
                            .px(px(3.))
                            .text_center()
                            .truncate()
                            .text_size(px(mesures.texte + self.plus_liste()))
                            .text_color(if conv.unread { th().texte_fort } else { th().texte })
                            .child(texte_emoji(prenom, if conv.unread { th().texte_fort } else { th().texte }, None)),
                    ),
            );
        }
        let zone = div().flex().flex_row().justify_center().h(px(h_grille)).child(grille);
        let bloc = div()
            .id("head")
            .flex()
            .flex_col()
            .px(px(8.))
            .pt(px(HEAD_AIR_HAUT))
            .child(zone)
            .child(div().h(px(1.)).mx(px(10.)).mt(px(HEAD_AIR)).bg(th().survol));
        Some((bloc, HEAD_AIR_HAUT + h_grille + HEAD_AIR + 1.))
    }

    /// At least one person linked by hand (the profile's « Lier »).
    fn personnes_liees(&self) -> bool {
        self.reglages.personnes.iter().any(|p| p.convs.len() > 1)
    }

    /// Stacking applies: turned on, a linked person, and the Inbox list.
    fn empile_actif(&self) -> bool {
        self.reglages.empiler && self.vue == Vue::Tout && self.personnes_liees()
    }

    /// One row per person linked by hand: their newest conversation stays
    /// (at its place), the others leave the list; `piles` gets, for that row,
    /// the services of the others, newest first (one logo per service).
    fn empiler<'a>(&self, visibles: Vec<&'a Conv>, piles: &mut HashMap<String, Vec<Service>>) -> Vec<&'a Conv> {
        let personne = |id: &str| self.reglages.personnes.iter().position(|p| p.convs.len() > 1 && p.convs.iter().any(|c| c == id));
        let mut par_personne: HashMap<usize, Vec<&Conv>> = HashMap::new();
        for c in &visibles {
            if let Some(i) = personne(&c.id) {
                par_personne.entry(i).or_default().push(c);
            }
        }
        let mut retirees: HashSet<&str> = HashSet::new();
        for (i, l) in par_personne.iter_mut() {
            if l.len() < 2 {
                continue;
            }
            // An unread one first (its service comes whole on the right, and the
            // row shows its unread dot), then the newest.
            l.sort_by_key(|c| (!c.unread, std::cmp::Reverse(c.time)));
            let tete = l[0];
            for c in &l[1..] {
                retirees.insert(c.id.as_str());
            }
            // The person's services, from their links (not from what this
            // device's list holds): the same stack on every device.
            let mut services = vec![service_de(&tete.id)];
            for id in &self.reglages.personnes[*i].convs {
                let s = service_de(id);
                if !services.contains(&s) {
                    services.push(s);
                }
            }
            services.remove(0);
            if !services.is_empty() {
                piles.insert(tete.id.clone(), services);
            }
        }
        visibles.into_iter().filter(|c| !retirees.contains(c.id.as_str())).collect()
    }

    fn liste(&self, haut: f32, cx: &mut Context<Self>) -> impl IntoElement {
        if self.vue == Vue::Groupes {
            return self.liste_groupes(haut, cx);
        }
        // Jasette archives leave the inbox and join the services' ones.
        let source = match self.vue {
            Vue::Archives => self.toutes_archives(),
            Vue::Privees => self.liste_privees(),
            Vue::Spam => self.liste_spam(),
            _ => self.boite(),
        };
        let badge = matches!(self.vue, Vue::Tout | Vue::Archives | Vue::Privees | Vue::Spam);
        let mut col =
            div().id("convs").flex().flex_col().size_full().overflow_y_scroll().track_scroll(&self.defil_liste).px(px(8.)).pt(px(haut)).pb(px(18.));
        let mut visibles: Vec<&Conv> = source.iter().copied().filter(|c| self.correspond(c)).collect();
        // Stacked (the header's stacked_on button, Inbox only): a person's
        // conversations become one row, the newest one, with the logos of the others.
        let mut piles: HashMap<String, Vec<Service>> = HashMap::new();
        if self.empile_actif() {
            visibles = self.empiler(visibles, &mut piles);
        }
        // « Cacher les conversations plus anciennes de la boîte de réception » (Hide older conversations from the inbox):
        // only the Inbox, without search (Favorites, Archives, services,
        // Private and the Head always show them).
        let mut cachees = 0;
        if self.vue == Vue::Tout && self.filtre.is_empty() && !self.anciennes_montrees && self.reglages.cacher_apres_jours > 0 {
            let maintenant = chrono::Utc::now().timestamp_millis();
            let jours = self.reglages.cacher_apres_jours;
            let avant = visibles.len();
            visibles.retain(|c| !trop_ancienne(c, jours, self.reglages.epingles.contains(&c.id), maintenant));
            cachees = avant - visibles.len();
        }
        // Pinned first, in the order they were pinned.
        let rang = |c: &Conv| self.reglages.epingles.iter().position(|x| x == &c.id).unwrap_or(usize::MAX);
        visibles.sort_by_key(|c| rang(c));
        if self.vue == Vue::Favoris {
            let ordre = |c: &Conv| self.reglages.etoiles.iter().position(|x| x == &c.id).unwrap_or(usize::MAX);
            visibles.sort_by_key(|c| ordre(c));
        }
        let reorganiser = self.vue == Vue::Favoris && self.reorganiser;
        let mut nb_epingles = visibles.iter().filter(|c| rang(c) != usize::MAX).count();
        // Automatic grouping (src/boite_groupes.rs): an open group
        // only shows its conversations; otherwise each is a row.
        let aucune = visibles.is_empty();
        let regroupe = self.regroupe_ici();
        let ouvert = self.groupe_ouvert.filter(|_| regroupe);
        let (rangees, membres) = if let Some(g) = ouvert {
            let l: Vec<&Conv> = visibles.into_iter().filter(|c| self.groupe_de(c) == Some(g)).collect();
            nb_epingles = 0;
            let non_lus = l.iter().filter(|c| c.unread).count();
            col = col.child(self.entete_groupe(g, non_lus, cx));
            if l.is_empty() {
                col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucune conversation dans ce groupe")));
            }
            (l.into_iter().map(boite_groupes::Rangee::Conv).collect(), Vec::new())
        } else if regroupe {
            self.rangees(visibles, nb_epingles)
        } else {
            (visibles.into_iter().map(boite_groupes::Rangee::Conv).collect::<Vec<_>>(), Vec::new())
        };
        if source.is_empty() {
            let t = if self.vue == Vue::Archives && !self.archives_chargees {
                t("Chargement des archives…")
            } else if self.vue == Vue::Archives {
                t("Aucune conversation archivée")
            } else if self.vue == Vue::Privees {
                t("Aucune conversation privée : « Rendre privée » est dans le menu ⋮ d'une conversation.")
            } else if self.vue == Vue::Spam {
                t("Aucune conversation marquée comme spam.")
            } else {
                t("Chargement des conversations…")
            };
            col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t));
        } else if aucune && self.vue == Vue::Favoris && self.filtre.is_empty() {
            col = col.child(
                div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun favori : ajoutez-en par le menu « … » d'une conversation.")),
            );
        } else if aucune && self.resultats_msgs.is_empty() && cachees == 0 {
            col = col.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun résultat")));
        }
        if retro::retro() && !reorganiser {
            let visibles: Vec<&Conv> = rangees
                .into_iter()
                .filter_map(|r| match r {
                    boite_groupes::Rangee::Conv(c) => Some(c),
                    boite_groupes::Rangee::Groupe(_) => None,
                })
                .collect();
            col = self.lignes_retro(col.pt(px(4.)).px(px(6.)), visibles, badge, cx);
            if cachees > 0 {
                col = col.child(Self::ligne_anciennes(cachees, cx));
            }
            if !self.filtre.is_empty() {
                col = self.resultats_messages(col, cx);
            }
            return col;
        }
        let n = rangees.len();
        for (i, rangee) in rangees.into_iter().enumerate() {
            // A little air under the pinned ones.
            if nb_epingles > 0 && i == nb_epingles {
                col = col.child(div().h(px(1.)).mx(px(10.)).my(px(8.)).bg(th().survol));
            }
            let conv = match rangee {
                boite_groupes::Rangee::Conv(c) => c,
                boite_groupes::Rangee::Groupe(g) => {
                    let l = membres.iter().find(|(x, _)| *x == g).map(|(_, l)| l.as_slice()).unwrap_or(&[]);
                    col = col.child(self.rangee_groupe(g, l, i + 1 == n, cx));
                    continue;
                }
            };
            let epinglee = i < nb_epingles;
            let choisie = self.choisie.as_deref() == Some(conv.id.as_str());
            let id = conv.id.clone();
            let nom = self.nom_affiche(&conv);
            let lu_par_eux = conv.from_me
                && self
                    .messages
                    .get(&conv.id)
                    .and_then(|l| l.last())
                    .is_some_and(|m| m.from_me && m.status.contains("READ"));
            col = col.child(
                div()
                    .id(SharedString::from(format!("c-{}", conv.id)))
                    .when(self.est_fantome(&conv.id), |d| d.opacity(0.5))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .pl(px(10.))
                    .rounded(rayon(mesure(16., 10.)))
                    .cursor_pointer()
                    .when(choisie, |d| d.bg(th().choisi).shadow(ombre_flottante()))
                    .when(!choisie, |d| d.hover(|s| s.bg(th().survol)))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.choisir(id.clone());
                        cx.notify();
                    }))
                    // Right click: mute, and correct the automatic grouping.
                    .on_mouse_down(MouseButton::Right, {
                        let id = conv.id.clone();
                        cx.listener(move |this, ev: &gpui::MouseDownEvent, _, cx| {
                            cx.stop_propagation();
                            this.menu_groupe = Some(boite_groupes::MenuGroupe { id: id.clone(), pos: ev.position });
                            cx.notify();
                        })
                    })
                    .child(
                        div()
                            .relative()
                            .flex_none()
                            .py(px(10.))
                            .child(div().relative().child(self.avatar_liste_story(format!("story-rangee-{}", conv.id), conv, 50., cx)).when(self.en_ligne(conv), |d| {
                                d.child(presence::point_presence(50., if choisie { th().choisi } else { th().liste }))
                            }))
                            // As on Android: the service logo bottom right and the ✨ top
                            // right, both 36 % of the avatar (18 px), flush with its edges.
                            .when(badge, |d| {
                                let autres = piles.get(&conv.id).map(Vec::as_slice).unwrap_or(&[]);
                                let marque: AnyElement = if ia_autre(&conv.id).is_some() {
                                    logo_de(&conv.id, 18.).into_any_element()
                                } else {
                                    logos_empiles(service_de(&conv.id), autres, 18.)
                                };
                                d.child(div().absolute().right(px(0.)).bottom(px(10.)).child(marque))
                            })
                            // A near or past deadline (§10 bis): ✨ top right.
                            .children(
                                self.badge_echeance(&conv.id, 18.)
                                    .map(|b| div().absolute().right(px(0.)).top(px(10.)).child(b)),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .gap(px(2.))
                            .py(px(10.))
                            .pr(px(10.))
                            // The line stays on a chosen row, invisible, so it keeps its height (no 1 px jump).
                            .when(i + 1 < n, |d| d.border_b_1().border_color(if choisie { gpui::transparent_black() } else { th().trait_fin }))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .justify_between()
                                    .gap(px(8.))
                                    .child(
                                        div()
                                            .truncate()
                                            .text_size(px(15. + self.plus_liste()))
                                            .text_color(th().texte_fort)
                                            .font_weight(if conv.unread { FontWeight::BOLD } else { FontWeight::SEMIBOLD })
                                            .child(texte_emoji(nom, th().texte_fort, Some(if conv.unread { FontWeight::BOLD } else { FontWeight::SEMIBOLD }))),
                                    )
                                    .child(
                                        div()
                                            .flex_none()
                                            .flex()
                                            .flex_row()
                                            .items_center()
                                            .gap(px(4.))
                                            .text_size(px(12. + self.plus_liste()))
                                            .text_color(if conv.unread { th().accent } else { th().texte_pale })
                                            .when(self.en_sourdine(&conv.id), |d| d.child(Self::icone_sourdine(12. + self.plus_liste(), th().texte_pale)))
                                            .when(epinglee && !reorganiser, |d| d.child(icone("pin", 12., th().texte_pale)))
                                            .when(!reorganiser, |d| d.child(heure(conv.time, true)))
                                            .when(reorganiser, |d| {
                                                let (h, b) = (conv.id.clone(), conv.id.clone());
                                                d.child(
                                                    Self::bouton_icone(SharedString::from(format!("monte-{}", conv.id)), "chevron-up", false)
                                                        .on_click(cx.listener(move |this, _, _, cx| {
                                                            cx.stop_propagation();
                                                            this.deplacer_favori(&h, -1);
                                                            cx.notify();
                                                        })),
                                                )
                                                .child(
                                                    Self::bouton_icone(SharedString::from(format!("descend-{}", conv.id)), "chevron-down", false)
                                                        .on_click(cx.listener(move |this, _, _, cx| {
                                                            cx.stop_propagation();
                                                            this.deplacer_favori(&b, 1);
                                                            cx.notify();
                                                        })),
                                                )
                                            }),
                                    ),
                            )
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(5.))
                                    .when(conv.from_me, |d| {
                                        d.child(icone(
                                            if lu_par_eux { "check-check" } else { "check" },
                                            14.,
                                            if lu_par_eux { th().accent } else { th().texte_pale },
                                        ))
                                    })
                                    .when(self.ecrit(&conv.id).is_some(), |d| {
                                        d.child(div().flex_1().child(ecrit::apercu_ecrit(13. + self.plus_liste())))
                                    })
                                    .when(self.ecrit(&conv.id).is_none(), |d| d.child(
                                        div()
                                            .flex_1()
                                            .truncate()
                                            .text_size(px(13. + self.plus_liste()))
                                            .child(texte_emoji(
                                                une_ligne(&self.apercu_conv(&conv)),
                                                if conv.unread { th().texte_fort } else { th().apercu },

                                                None,
                                            )),
                                    ))
                                    .when(ia_autre(&conv.id).is_some() || !conv.account.is_empty(), |d| {
                                        let compte = match ia_autre(&conv.id) {
                                            Some(i) => i.nom().to_string(),
                                            None => conv.account.clone(),
                                        };
                                        d.child(
                                            div()
                                                .flex_none()
                                                .max_w(px(130.))
                                                .truncate()
                                                .text_size(px(11. + self.plus_liste()))
                                                .text_color(th().texte_pale)
                                                .child(compte),
                                        )
                                    })
                                    .when(conv.unread, |d| {
                                        d.child(div().flex_none().size(px(9.)).rounded(rayon(999.)).bg(degrade_accent()))
                                    }),
                            ),
                    ),
            );
        }
        if cachees > 0 {
            col = col.child(Self::ligne_anciennes(cachees, cx));
        }
        if !self.filtre.is_empty() {
            col = self.resultats_messages(col, cx);
        }
        col.children(self.menu_groupe_vue(cx))
    }

    /// Below the inbox: « N conversations plus anciennes cachées ·
    /// Afficher ». « Afficher » (Show) shows them until you leave the view.
    fn ligne_anciennes(n: usize, cx: &mut Context<Self>) -> impl IntoElement {
        let texte = if n == 1 {
            t("1 conversation plus ancienne cachée").to_string()
        } else {
            format!("{n} {}", t("conversations plus anciennes cachées"))
        };
        div()
            .flex()
            .flex_row()
            .flex_wrap()
            .justify_center()
            .gap(px(4.))
            .px(px(12.))
            .pt(px(14.))
            .pb(px(6.))
            .text_size(px(12.))
            .text_color(th().texte_pale)
            .child(format!("{texte} ·"))
            .child(
                div()
                    .id("afficher-anciennes")
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.anciennes_montrees = true;
                        cx.notify();
                    }))
                    .child(t("Afficher")),
            )
    }

    /// The search's « Messages » section: the messages containing
    /// the text, in all conversations, newest first.
    fn resultats_messages(&self, mut col: gpui::Stateful<Div>, cx: &mut Context<Self>) -> gpui::Stateful<Div> {
        let q = plier(&self.requete_globale);
        let resultats: Vec<&Trouve> = self
            .resultats_msgs
            .iter()
            .filter(|r| match self.vue {
                Vue::Service(s) => service_de(&r.conv) == s && !self.ecartee(&r.conv),
                _ => !self.privee(&r.conv) && !self.ecartee(&r.conv),
            })
            .take(100)
            .collect();
        if q.is_empty() || resultats.is_empty() {
            return col;
        }
        col = col.child(
            div()
                .px(px(12.))
                .pt(px(14.))
                .pb(px(6.))
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte)
                .child(t("Messages")),
        );
        for (i, r) in resultats.into_iter().enumerate() {
            let conv = self.conv(&r.conv);
            let nom = conv.map(|c| self.nom_affiche(c)).unwrap_or_else(|| t("Sans nom").to_string());
            let photo = match conv {
                Some(c) => self.avatar_liste_story(format!("story-trouve-{i}"), c, 40., cx),
                None => avatar(&nom, "", false, None, 40.),
            };
            // Who wrote it, before the excerpt (in a group, or me).
            let qui = if r.from_me {
                format!("{} : ", t("Moi"))
            } else if conv.is_some_and(|c| c.group) && !r.sender.is_empty() {
                format!("{} : ", r.sender)
            } else {
                String::new()
            };
            let (texte, plage) = extrait(&ponts_langue::affiche(&r.text, false), &q);
            let plage = plage.map(|p| (p.start + qui.len()..p.end + qui.len(), alpha(couleur_trouve(), if th().ega { 1. } else { 0.45 })));
            let (cid, mid) = (r.conv.clone(), r.id.clone());
            col = col.child(
                div()
                    .id(("trouve", i))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .rounded(rayon(mesure(14., 10.)))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ouvrir_resultat(cid.clone(), mid.clone());
                        cx.notify();
                    }))
                    .child(
                        div()
                            .relative()
                            .flex_none()
                            .child(photo)
                            .child(div().absolute().right(px(-3.)).bottom(px(-2.)).child(logo_de(&r.conv, 16.))),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .flex_1()
                            .min_w(px(0.))
                            .gap(px(2.))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .justify_between()
                                    .gap(px(8.))
                                    .child(div().truncate().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte_emoji(nom, th().texte_fort, Some(FontWeight::SEMIBOLD))))
                                    .child(div().flex_none().text_size(px(12.)).text_color(th().texte_pale).child(heure(r.time, true))),
                            )
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(13.))
                                    .child(texte_surligne(format!("{qui}{texte}"), th().apercu, None, plage)),
                            ),
                    ),
            );
        }
        col
    }

    // ---- Drawing: the thread ----

    /// A video in the thread: its first frame (once downloaded, see
    /// `vignette_video`) or a dark frame, with ▶; a click opens it in the system
    /// player (downloaded first if needed).
    fn piece_video(&self, p: &Piece, chemin: Option<PathBuf>, id: SharedString, cx: &mut Context<Self>) -> AnyElement {
        let vignette = chemin.as_deref().and_then(vignette_video);
        // The video's own shape (portrait from a phone…): the bridge's w/h,
        // otherwise its first frame's; 16:9 until then.
        let (w, h) = if p.w > 0 && p.h > 0 {
            p.cadre()
        } else if let Some((vw, vh)) = vignette.as_deref().and_then(dimensions_image) {
            Piece { w: vw as i64, h: vh as i64, ..p.clone() }.cadre()
        } else {
            (300., 169.)
        };
        let piece = p.clone();
        div()
            .id(id)
            .relative()
            .w(px(w))
            .h(px(h))
            .rounded(rayon(18.))
            .overflow_hidden()
            .bg(c(0x101012))
            .border_1()
            .border_color(th().surface_bord)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_piece(&piece);
                cx.notify();
            }))
            .children(vignette.map(|v| img(v).size_full().rounded(rayon(18.)).object_fit(ObjectFit::Cover)))
            .child(
                div().absolute().inset_0().flex().items_center().justify_center().child(
                    div()
                        .size(px(54.))
                        .rounded(rayon(999.))
                        .bg(hsla(0., 0., 0., 0.55))
                        .border_1()
                        .border_color(blanc(0.6))
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone("play", 24., blanc(1.))),
                ),
            )
            .when(p.size > 0, |d| {
                d.child(
                    div()
                        .absolute()
                        .right(px(8.))
                        .bottom(px(8.))
                        .px(px(6.))
                        .py(px(1.))
                        .rounded(rayon(8.))
                        .bg(hsla(0., 0., 0., 0.55))
                        .text_size(px(11.))
                        .text_color(blanc(0.95))
                        .child(taille(p.size)),
                )
            })
            .into_any_element()
    }

    /// An attachment: the image itself, or a chip to open.
    fn piece(&self, m: &Msg, p: &Piece, cx: &mut Context<Self>) -> AnyElement {
        if p.est_audio() {
            return self.lecteur_vocal(m, p, cx);
        }
        let chemin = self.medias.get(&p.media_id).cloned();
        let id = SharedString::from(format!("p-{}-{}", m.id, p.media_id));
        if p.est_image() {
            let (w, h) = p.cadre();
            // Live: the photo in a white frame with a bluish shadow; Sirène: a dark line.
            let r_image = if th().live { 6. } else { 18. };
            let cadre = div()
                .id(id)
                .w(px(w))
                .h(px(h))
                .rounded(rayon(r_image))
                .overflow_hidden()
                .bg(ton(blanc(0.55), th().surface))
                .border_1()
                .border_color(ton(blanc(0.9), th().surface_bord))
                .shadow(ombre_flottante())
                .when(th().live, |d| {
                    d.border_2().border_color(c(0xffffff)).bg(c(0xeaf3fd)).shadow(vec![BoxShadow {
                        color: ca(0x143c78, 0.3),
                        offset: point(px(0.), px(2.)),
                        blur_radius: px(8.),
                        spread_radius: px(0.),
                        inset: false,
                    }])
                })
                .when(th().sirene, |d| d.border_color(c(0x404040)))
                .flex()
                .items_center()
                .justify_center();
            return match chemin {
                Some(chemin) => {
                    let piece = p.clone();
                    cadre
                        .cursor_pointer()
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.ouvrir_piece(&piece);
                            cx.notify();
                        }))
                        .child(img(chemin).size_full().rounded(rayon(if th().live { 4. } else { 18. })).object_fit(ObjectFit::Cover))
                        .into_any_element()
                }
                None => {
                    let echec = self.echecs.contains(&p.media_id);
                    let piece = p.clone();
                    cadre
                        .text_size(px(12.))
                        .text_color(c(if echec { DANGER } else { TEXTE_PALE }))
                        .when(echec, |d| {
                            d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                this.telecharger(&piece);
                                cx.notify();
                            }))
                        })
                        .child(if echec { t("Image indisponible · réessayer") } else { t("Chargement de l'image…") })
                        .into_any_element()
                }
            };
        }
        if p.est_video() {
            return self.piece_video(p, chemin, id, cx);
        }
        let nom_icone = if p.mime.starts_with("video/") {
            "film"
        } else if p.mime.starts_with("audio/") {
            "audio-lines"
        } else {
            "paperclip"
        };
        let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
        let attente = self.demandes.contains(&p.media_id);
        let echec = !attente && self.echecs.contains(&p.media_id);
        let piece = p.clone();
        div()
            .id(id)
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .max_w(px(320.))
            .px(px(14.))
            .py(px(10.))
            .rounded(rayon(18.))
            .bg(th().surface)
            .border_1()
            .border_color(th().surface_bord)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .hover(|s| s.bg(ton(blanc(0.95), c(0x3a3a3c))))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_piece(&piece);
                cx.notify();
            }))
            .child(
                div()
                    .size(px(36.))
                    .flex_none()
                    .rounded(rayon(12.))
                    .bg(alpha(th().accent, 0.12))
                    .flex()
                    .items_center()
                    .justify_center()
                    .child(icone(nom_icone, 18., th().accent)),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .min_w(px(0.))
                    .child(div().truncate().text_size(px(13.)).text_color(th().texte_fort).child(nom))
                    .child(div().text_size(px(11.)).text_color(if echec { c(DANGER) } else { th().texte_pale }).child(
                        if attente {
                            t("Téléchargement…").to_string()
                        } else if echec {
                            t("Indisponible · réessayer").to_string()
                        } else {
                            taille(p.size)
                        },
                    )),
            )
            .into_any_element()
    }

    /// The scrolling thread, and below it the blurred copy that serves as frosted glass
    /// under the header (see `panneau_fil`).
    fn fil(&mut self, cx: &mut Context<Self>) -> AnyElement {
        // A marked conversation whose service isn't connected, with no cached messages.
        if let Some(id) = self.choisie.clone()
            && self.est_fantome(&id)
            && self.messages.get(&id).is_none_or(|l| l.is_empty())
        {
            let svc = service_de(&id);
            let pret = self.service_en_route(svc);
            let texte = if pret {
                t("Chargement…").to_string()
            } else {
                format!("{} {}", svc.court(), t("n'est pas connecté."))
            };
            return div()
                .flex()
                .flex_col()
                .gap(px(12.))
                .size_full()
                .items_center()
                .justify_center()
                .text_color(th().texte_pale)
                .child(logo(svc, 40.))
                .child(texte)
                .when(!pret, |d| {
                    d.child(
                        div()
                            .id("fantome-comptes")
                            .px(px(14.))
                            .py(px(7.))
                            .rounded(rayon(999.))
                            .bg(alpha(th().accent, 0.15))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.bg(alpha(th().accent, 0.25)))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.section = Some(Section::Comptes);
                                cx.notify();
                            }))
                            .child(t("Comptes")),
                    )
                })
                .into_any_element();
        }
        self.telecharger_visibles();
        self.demander_apercus();
        self.contexte_au_besoin(cx);
        let Some(contenu) = self.fil_contenu(false, cx) else {
            return div()
                .flex()
                .size_full()
                .items_center()
                .justify_center()
                .text_color(th().texte_pale)
                .child(t("Choisissez une conversation"))
                .into_any_element();
        };
        // A message to show (search) takes precedence over scrolling to the bottom of the thread.
        if let Some(id) = self.a_defiler.take() {
            self.descendre = false;
            self.defiler_vers(id, cx);
        }
        if self.descendre {
            self.descendre = false;
            self.descendre_doux = false;
            self.descendre_bientot(cx);
        }
        if self.descendre_doux {
            self.descendre_doux = false;
            self.descendre_doucement(cx);
        }
        div()
            .id("fil")
            .size_full()
            .overflow_y_scroll()
            .track_scroll(&self.defile)
            // A click anywhere but on a bubble closes the reactions bar.
            .on_click(cx.listener(|this, _, _, cx| {
                if this.barre_reactions.take().is_some() | this.options.menu.take().is_some() {
                    cx.notify();
                }
            }))
            // The blurred copy follows the scroll: we redraw at every step.
            .on_scroll(cx.listener(|_, _, _, cx| cx.notify()))
            .child(contenu)
            .into_any_element()
    }

    /// The open conversation's messages. With `flou`, the same
    /// layout, but each bubble is only a very blurred shadow of its
    /// color, without text or click: GPUI has no backdrop blur,
    /// this copy placed under the header stands in for it.
    fn fil_contenu(&self, flou: bool, cx: &mut Context<Self>) -> Option<Div> {
        let id = self.choisie.clone()?;
        let invisible = hsla(0., 0., 0., 0.);
        let tache = |couleur: Hsla, rayon: f32| {
            vec![BoxShadow {
                color: couleur,
                offset: point(px(0.), px(0.)),
                blur_radius: px(rayon),
                spread_radius: px(-2.),
                inset: false,
            }]
        };
        let groupe = self.conv(&id).is_some_and(|c| c.group || c.large);
        // Live and Sirène: no bubbles, one header per run, the text indented.
        let ligne_retro = retro::retro();
        let retrait = if th().live { 14. } else { 10. };
        let nom_conv = self.conv(&id).map(|c| self.nom_affiche(c)).unwrap_or_default();
        // The conversation's mood: my bubbles, the received ones (none in EGA).
        let mood = self.mood_fil();
        let tache_moi = mood.map(|m| m.tache_envoyee()).unwrap_or_else(tache_envoyee);
        let fond_recu = mood.map(|m| m.recue()).unwrap_or(th().surface);
        // The thread goes under the header and the send bar: the margin leaves room for them.
        let mut col = div()
            .flex()
            .flex_col()
            .gap(px(4.))
            .px(px(22.))
            .pt(px(HAUT_ENTETE + 14. - MARGE_FIL))
            .pb(px(HAUT_COMPOSEUR + 10. - MARGE_FIL))
            // Live and Sirène: the history is a frame of its own, nothing floats over it.
            .when(ligne_retro, |d| d.px(px(14.)).pt(px(8.)).pb(px(12.)).gap(px(2.)))
            .when(flou, |d| d.text_color(invisible));
        if self.chargement.as_deref() == Some(id.as_str()) {
            col = col.child(
                div()
                    .self_center()
                    .text_size(px(13.))
                    .text_color(if flou { invisible } else { th().texte_pale })
                    .child(t("Chargement…")),
            );
        } else if self.plus_anciens.get(&id).copied().unwrap_or(false) {
            let bouton = div()
                .self_center()
                .mb(px(8.))
                .px(px(14.))
                .py(px(5.))
                .rounded(rayon(999.))
                .border_1()
                .text_size(px(13.))
                .child(t("Messages plus anciens"));
            col = col.child(if flou {
                bouton.border_color(invisible).text_color(invisible).shadow(tache(ton(blanc(0.8), th().surface), 10.)).into_any_element()
            } else {
                bouton
                    .id("plus-vieux")
                    .bg(ton(blanc(0.6), th().surface))
                    .border_color(ton(blanc(0.85), th().surface_bord))
                    .text_color(ton(th().accent, c(0x6b9bff)))
                    .cursor_pointer()
                    .hover(|s| s.bg(ton(blanc(0.85), c(0x3a3a3c))))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.plus_vieux();
                        cx.notify();
                    }))
                    .into_any_element()
            });
        }
        let liste = self.messages.get(&id).cloned().unwrap_or_default();
        // What each child of the column shows (a message or something else),
        // to record each message's place on screen (scrolling to a result).
        let mut ordre: Vec<Option<String>> = vec![None; if self.chargement.as_deref() == Some(id.as_str()) || self.plus_anciens.get(&id).copied().unwrap_or(false) { 1 } else { 0 }];
        // Thread search: the messages found, and the current one (or the one opened from global search).
        let trouves: HashSet<&str> = if flou { HashSet::new() } else { self.fil_trouves.iter().map(String::as_str).collect() };
        let courant = if flou { None } else { self.fil_courant.as_deref().or(self.surligne.as_deref()) };
        let mut jour_prec = String::new();
        for (i, m) in liste.iter().enumerate() {
            let j = jour(m.time);
            if j != jour_prec {
                col = col.child(
                    div()
                        .self_center()
                        .my(px(10.))
                        .px(px(12.))
                        .py(px(3.))
                        .rounded(rayon(999.))
                        .text_size(px(12.))
                        .when(flou, |d| d.shadow(tache(ton(blanc(0.7), th().jour_fond), 10.)))
                        .when(!flou, |d| d.bg(th().jour_fond).text_color(th().jour_texte))
                        .child(j.clone()),
                );
                ordre.push(None);
                jour_prec = j;
            }
            // The last of a run on the same side carries the time (and the sharp corner).
            let dernier = liste.get(i + 1).is_none_or(|n| n.from_me != m.from_me || n.sender != m.sender);
            let premier = i == 0 || liste[i - 1].from_me != m.from_me || liste[i - 1].sender != m.sender;
            let mid = m.id.clone();
            let mut ligne = div()
                .id(SharedString::from(format!("m-{}", m.id)))
                .flex()
                .flex_col()
                .gap(px(4.))
                .when(m.from_me && !ligne_retro, |d| d.items_end())
                .when(!m.from_me || ligne_retro, |d| d.items_start())
                // Room for the hover buttons (🙂 ↩ ⋮, up to 100 px beside the bubble):
                // a wide bubble stops short of them, so they stay in the thread
                // instead of going under the conversation list or off the panel.
                .when(!flou && !ligne_retro && m.from_me, |d| d.pl(px(MARGE_ACTIONS)))
                .when(!flou && !ligne_retro && !m.from_me, |d| d.pr(px(MARGE_ACTIONS)))
                // Without bubbles: everything indented under the header (which sticks out of the indent).
                .when(ligne_retro, |d| d.pl(px(retrait)).gap(px(2.)));
            // Groups and spaces: the author's photo (or initial) to the left
            // of a run's first bubble; the following ones align.
            // A reply in a group: its « a répondu à » line replaces the author's name.
            let reponse = !flou && !ligne_retro && citation::separer(&m.text).is_some();
            if groupe && !ligne_retro && !m.from_me {
                ligne = ligne.relative().pl(px(PHOTO_AUTEUR + 6.));
                if premier && !flou {
                    let photo = (!m.sender_id.is_empty())
                        .then(|| self.auteurs.get(&format!("{}{}", service_de(&id).prefixe(), m.sender_id)))
                        .flatten();
                    let haut = if m.sender.is_empty() || reponse { 0. } else { 18. };
                    ligne = ligne.child(
                        div().absolute().left(px(0.)).top(px(haut)).child(avatar(&m.sender, "", false, photo, PHOTO_AUTEUR)),
                    );
                }
            }
            if !flou {
                // Hovering a message shows the 🙂 (react) button.
                let survole = mid.clone();
                ligne = ligne.on_hover(cx.listener(move |this, dessus: &bool, _, cx| {
                    if *dessus {
                        this.survol_bulle = Some(survole.clone());
                    } else if this.survol_bulle.as_deref() == Some(survole.as_str()) {
                        this.survol_bulle = None;
                    }
                    cx.notify();
                }));
            }
            if ligne_retro {
                if premier || self.details_heures {
                    ligne = ligne.child(div().ml(px(-retrait)).child(self.entete_retro(m, &nom_conv, flou)));
                }
            } else if groupe && !m.from_me && premier && !m.sender.is_empty() && !reponse {
                ligne = ligne.child(
                    div()
                        .ml(px(12.))
                        .text_size(px(12.))
                        .text_color(if flou { invisible } else { th().expediteur })
                        .when(th().sombre, |d| d.font_weight(FontWeight::SEMIBOLD))
                        .child(m.sender.clone()),
                );
            }
            // A text from a bridge (« 🚫 Message retiré »…), in the UI language.
            let traduit = m.traduit();
            let m = traduit.as_ref().unwrap_or(m);
            // A reply: its quote above the bubble (src/citation.rs); the rest is the text.
            let separe = if flou { None } else { citation::separer(&m.text) };
            let sans_citation = separe.as_ref().map(|(_, reste)| Msg { text: reste.to_string(), ..m.clone() });
            if let Some((cite, _)) = &separe {
                ligne = ligne.child(self.citation_vue(m, cite, &liste[..i], groupe, &nom_conv, fond_recu, ligne_retro, cx));
            }
            let m = sans_citation.as_ref().unwrap_or(m);
            // Without text, the last attachment carries the 🙂 button and the
            // reactions chip (beside the photo, not under it).
            let reactions_sur_piece = !flou && m.text.is_empty();
            for (k, p) in m.attachments.iter().enumerate() {
                ligne = ligne.child(if flou {
                    self.piece_floue(p)
                } else if reactions_sur_piece && k + 1 == m.attachments.len() {
                    let piece = self.piece(m, p, cx);
                    self.bulle_reactive(m, piece, flou, cx)
                } else {
                    self.piece(m, p, cx)
                });
            }
            if m.attachments.is_empty() && !m.media.is_empty() {
                ligne = ligne.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.))
                        .px(px(12.))
                        .py(px(8.))
                        .rounded(rayon(16.))
                        .text_size(px(13.))
                        .when(flou, |d| d.shadow(tache(ton(blanc(0.85), th().surface), 16.)))
                        .when(!flou, |d| d.bg(ton(blanc(0.7), th().surface)).text_color(th().texte))
                        .child(icone("paperclip", 14., if flou { invisible } else { th().texte }))
                        .child(ponts_langue::affiche(&m.media, false).into_owned()),
                );
            }
            // The original message (the preview card looks for its link in
            // the full text); `m`: the text shown, without the address if the
            // card has a title and an image.
            let orig = m;
            let sans_lien = if flou { None } else { self.texte_sans_lien(m).map(|text| Msg { text, ..m.clone() }) };
            let m = sans_lien.as_ref().unwrap_or(m);
            let echec = statut(&m.status) == "Échec";
            // My messages: the checkmarks, right of the time.
            let coches = if m.from_me && !flou { coche(&m.status) } else { None };
            // A lone emoji (src/pop.rs): large, without a bubble.
            // The time and checkmarks are always under the bubble, never in it
            // (like Android): the bubble is sized on its text alone.
            let seul = notes::emoji_seul(&m.text);
            // Without bubbles: the time is in the header; my checkmarks follow the end of a run.
            if ligne_retro && !flou && !m.text.is_empty() && !seul {
                let plage = (trouves.contains(m.id.as_str()) || courant == Some(m.id.as_str()))
                    .then(|| {
                        let q = if self.fil_requete.is_empty() { plier(&self.requete_globale) } else { self.fil_requete.clone() };
                        trouver_plie(&m.text, &q).map(|r| (r, alpha(couleur_trouve(), 0.55)))
                    })
                    .flatten();
                let est_courant = courant == Some(m.id.as_str());
                let texte = div()
                    .flex()
                    .flex_row()
                    .flex_wrap()
                    .items_end()
                    .gap_x(px(6.))
                    .max_w(px(620.))
                    .border_1()
                    .border_color(if est_courant { couleur_trouve() } else { hsla(0., 0., 0., 0.) })
                    .child(div().min_w(px(0.)).text_size(gpui::rems(self.reglages.taille_messages)).child(self.texte_bulle(m, plage)))
                    .when(echec && m.from_me, |d| {
                        d.child(div().text_size(px(11.)).text_color(th().danger).child(t("Échec")))
                    })
                    .when(m.edited, |d| d.child(div().text_size(px(11.)).text_color(th().texte_pale).child(ouverts::tr("(modifié)", "(edited)"))))
                    .when_some(coches.filter(|_| dernier || self.details_heures || echec), |d, k| {
                        d.child(div().pb(px(2.)).child(self.coches(m, k, th().texte_pale, cx)))
                    });
                ligne = ligne.child(self.bulle_reactive(m, texte.into_any_element(), flou, cx));
                if let Some(b) = self.bouton_code(orig, cx) {
                    ligne = ligne.child(b);
                }
                if let Some(carte) = self.carte_apercu(orig) {
                    ligne = ligne.child(carte);
                }
                col = col.child(ligne);
                ordre.push(Some(m.id.clone()));
                continue;
            }
            let trouve = trouves.contains(m.id.as_str());
            let est_courant = courant == Some(m.id.as_str());
            if seul {
                let vue = self.emoji_seul_vue(m, flou);
                ligne = ligne.child(if flou { vue } else { self.bulle_reactive(m, vue, flou, cx) });
            } else if !m.text.is_empty() {
                // The sender-side corner tightens on a run's last bubble.
                let r_bulle = mesure(20., 18.);
                let pointu = 5.;
                let bulle = div()
                    .max_w(px(520.))
                    .px(px(mesure(14., 12.)))
                    .py(px(mesure(8., 7.)))
                    .rounded(rayon(r_bulle))
                    .when(dernier && m.from_me, |d| d.rounded_br(rayon(pointu)))
                    .when(dernier && !m.from_me, |d| d.rounded_bl(rayon(pointu)))
                    .border_1();
                // The found passage, highlighted in the text.
                let plage = (trouve || est_courant)
                    .then(|| {
                        // The thread search text, otherwise the global search one.
                        let q = if self.fil_requete.is_empty() { plier(&self.requete_globale) } else { self.fil_requete.clone() };
                        trouver_plie(&m.text, &q).map(|r| (r, alpha(couleur_trouve(), if th().ega { 1. } else { 0.55 })))
                    })
                    .flatten();
                let bulle = match (flou, m.from_me) {
                    (true, true) => bulle.border_color(invisible).shadow(tache(tache_moi, 24.)),
                    (true, false) => bulle.border_color(invisible).shadow(tache(if mood.is_some() { fond_recu } else { ton(blanc(0.9), th().surface) }, 24.)),
                    (false, true) => bulle
                        .border_color(invisible)
                        .bg(mood.map(|m| m.envoye()).unwrap_or_else(degrade_accent))
                        .text_color(mood.map(|m| m.texte_envoye()).unwrap_or(blanc(1.)))
                        .shadow(ombre_flottante()),
                    (false, false) => bulle.bg(fond_recu).border_color(th().surface_bord).text_color(th().texte_fort),
                }
                // Found by search: an outline; the current one: thicker, with a halo.
                .when(trouve && !est_courant, |d| d.border_color(alpha(couleur_trouve(), 0.8)))
                .when(est_courant, |d| {
                    d.border_2().border_color(couleur_trouve()).when(!th().ega, |d| {
                        d.shadow(vec![BoxShadow {
                            color: alpha(couleur_trouve(), 0.55),
                            offset: point(px(0.), px(0.)),
                            blur_radius: px(12.),
                            spread_radius: px(1.),
                            inset: false,
                        }])
                    })
                })
                .child(div().min_w(px(0.)).text_size(gpui::rems(self.reglages.taille_messages)).child(if flou {
                    m.text.clone().into_any_element()
                } else {
                    self.texte_bulle(m, plage)
                }))
                .when(m.edited && !flou, |d| {
                    d.child(div().text_size(px(11.)).opacity(0.7).child(ouverts::tr("(modifié)", "(edited)")))
                });
                ligne = ligne.child(self.bulle_reactive(m, bulle.into_any_element(), flou, cx));
                // A received verification code: « 📋 482913 », under the bubble.
                if !flou && let Some(b) = self.bouton_code(orig, cx) {
                    ligne = ligne.child(b);
                }
                // The link preview, under the bubble, as soon as it's there.
                if !flou && let Some(carte) = self.carte_apercu(orig) {
                    ligne = ligne.child(carte);
                }
            } else if !flou && !orig.text.is_empty() && let Some(carte) = self.carte_apercu(orig) {
                // Only the address was left: the card alone, with the reactions.
                ligne = ligne.child(self.bulle_reactive(orig, carte, flou, cx));
            } else if !flou
                && (!m.reactions.is_empty()
                    || self.barre_reactions.as_deref() == Some(m.id.as_str())
                    || self.options.menu.as_deref() == Some(m.id.as_str()))
            {
                // A message with no text or attachment (voice note, file): the chip under it.
                if !m.attachments.is_empty() {
                    // Already carried by the last attachment, higher up.
                } else {
                ligne = ligne.child(self.bulle_reactive(m, div().h(px(2.)).w(px(60.)).into_any_element(), flou, cx));
                }
            }
            if ligne_retro && !flou {
                // A lone attachment: its checkmarks below, nothing else (the time is in the header).
                if m.from_me && (dernier || echec) {
                    ligne = ligne.when_some(coches, |d, k| d.child(self.coches(m, k, th().texte_pale, cx)));
                }
            } else if self.details_heures || dernier || echec || (m.from_me && m.text.is_empty()) {
                let mut pied =
                    if self.details_heures { format!("{} · {}", jour(m.time), heure(m.time, false)) } else { heure(m.time, false) };
                // Checkmarks replace the written status; only failure stays spelled out.
                if m.from_me && echec {
                    pied = format!("{pied} · {}", t("Échec"));
                }
                // The kind (SMS, RCS, MMS); « e2ee » (encrypted Messenger) is internal.
                if !m.kind.is_empty() && !m.kind.eq_ignore_ascii_case("e2ee") {
                    pied = format!("{pied} · {}", m.kind.to_uppercase());
                }
                let couleur = if flou {
                    invisible
                } else if echec {
                    th().danger
                } else {
                    th().texte_pale
                };
                ligne = ligne.child(
                    div()
                        .mx(px(6.))
                        .mb(px(6.))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(3.))
                        .text_size(px(11.))
                        .text_color(couleur)
                        .child(pied)
                        // The checkmarks follow the time, under the bubble (like Android).
                        .when_some(coches, |d, k| d.child(self.coches(m, k, couleur, cx))),
                );
            }
            col = col.child(ligne);
            ordre.push(Some(m.id.clone()));
        }
        // Someone is typing: the three-dot bubble, at the bottom (src/ecrit.rs).
        if !flou
            && let Some(b) = self.conv(&id).and_then(|c| self.bulle_ecrit(c, fond_recu))
        {
            col = col.child(b);
            ordre.push(None);
        }
        if !flou {
            let positions = self.positions.clone();
            col = col.on_children_prepainted(move |boites, _, _| {
                let mut p = positions.borrow_mut();
                p.clear();
                for (b, id) in boites.iter().zip(ordre.iter()) {
                    if let Some(id) = id {
                        p.insert(id.clone(), *b);
                    }
                }
            });
        }
        Some(col)
    }

    /// The ticks of one of my messages (⏱, ✓, ✓✓, ✓✓ read, ⚠ failed).
    fn coches(&self, m: &Msg, k: Coche, couleur: Hsla, cx: &mut Context<Self>) -> AnyElement {
        let (nom, teinte) = match k {
            Coche::Envoi => ("clock", couleur),
            Coche::Envoye => ("check", couleur),
            Coche::Distribue => ("check-check", couleur),
            // Read: the accent color (the checkmarks are under the bubble, like Android).
            Coche::Lu => ("check-check", if th().ega { c(EGA_CYAN_VIF) } else { th().accent }),
            Coche::Echec => ("triangle-alert", if th().ega { c(EGA_ROUGE_VIF) } else { th().danger }),
        };
        let mut boite = div().id(SharedString::from(format!("coche-{}", m.id))).flex_none().child(icone(nom, 14., teinte));
        // Who has read it (groups), if the bridge says so.
        if k == Coche::Lu && !m.read_by.is_empty() {
            let qui = format!("{} {}", t("Lu par"), m.read_by.join(", "));
            boite = boite.tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(qui.clone()).build(w, cx));
        }
        // A send from here failed: a click resends it.
        if k == Coche::Echec && m.id == m.tmp_id && !m.text.is_empty() {
            let id = m.id.clone();
            boite = boite
                .cursor_pointer()
                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Réessayer")).build(w, cx))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.reessayer(&id);
                    cx.notify();
                }));
        }
        boite.into_any_element()
    }

    /// A bubble you can react to: long press, right click or the 🙂 button
    /// on hover open the quick reactions bar; the badge of existing
    /// reactions overlaps the bottom of the bubble, on the sender's side.
    /// A bubble's text: emojis, highlighted search match, and underlined
    /// links that a click opens in the browser.
    fn texte_bulle(&self, m: &Msg, plage: Option<(Range<usize>, Hsla)>) -> AnyElement {
        let texte_moi = if retro::retro() {
            retro::texte_ligne(true)
        } else {
            self.mood_fil().map(|m| m.texte_envoye()).unwrap_or(blanc(1.))
        };
        let couleur = if retro::retro() {
            retro::texte_ligne(m.from_me)
        } else if m.from_me {
            texte_moi
        } else {
            th().texte_fort
        };
        let liens = if m.text.contains("://") || m.text.to_ascii_lowercase().contains("www.") {
            apercu::liens(&m.text)
        } else {
            Vec::new()
        };
        // The selection background (src/selection.rs): on my bubble (accent), a
        // veiled white; on a received one, the accent; in EGA, the palette's solid cyan.
        let fond_selection = if th().ega {
            c(0x00aaaa)
        } else if m.from_me && !retro::retro() {
            blanc(0.38)
        } else {
            alpha(th().accent, 0.45)
        };
        let id_sel = SharedString::from(format!("sel-{}", m.id));
        if liens.is_empty() {
            let st = texte_surligne(m.text.clone(), couleur, None, plage);
            let d = st.layout().clone();
            return selection::texte_selectionnable(id_sel, m.text.clone(), d, st.into_any_element(), fond_selection)
                .into_any_element();
        }
        // On my bubble (accent), underlined white; on a received one, the theme's readable accent.
        let couleur_lien = if retro::retro() {
            th().accent
        } else if m.from_me {
            texte_moi
        } else if th().ega {
            c(EGA_CYAN_VIF)
        } else {
            ton(th().accent, c(0x6b9bff))
        };
        let plages: Vec<Range<usize>> = liens.iter().map(|(r, _)| r.clone()).collect();
        let urls: Vec<String> = liens.into_iter().map(|(_, u)| u).collect();
        let st = texte_liens(m.text.clone(), couleur, None, plage, &plages, couleur_lien);
        let d = st.layout().clone();
        let interactif = gpui::InteractiveText::new(SharedString::from(format!("t-{}", m.id)), st)
            .on_click(plages, move |i, window, cx| {
                // A drag that ends on the link selects, it does not open.
                if gpui_base::TextSelection::has_selection(window, cx) {
                    return;
                }
                if let Some(u) = urls.get(i) {
                    ouvrir_adresse(u);
                }
            })
            .into_any_element();
        selection::texte_selectionnable(id_sel, m.text.clone(), d, interactif, fond_selection).into_any_element()
    }

    /// The previews to fetch for the open conversation, only for the messages
    /// on screen or nearly (as `telecharger_visibles`), so that scrolling
    /// fetches them as they come: the thumbnail of the service's previews
    /// (attachment to request from the bridge, or image_url), and, if the
    /// setting allows it, the preview of the first address in the other
    /// messages. One that failed is tried again when its message is seen
    /// again (`apercu::reessai_permis`).
    fn demander_apercus(&mut self) {
        let Some(id) = self.choisie.clone() else { return };
        let visibles: Vec<Msg> = {
            let Some(liste) = self.messages.get(&id) else { return };
            let vue = self.defile.bounds();
            let (haut, bas) = (f32::from(vue.top()), f32::from(vue.bottom()));
            let positions = self.positions.borrow();
            let places: Vec<Option<(f32, f32)>> = liste
                .iter()
                .map(|m| positions.get(&m.id).map(|b| (f32::from(b.top()), f32::from(b.bottom()))))
                .collect();
            messages_visibles(&places, haut, bas)
                .into_iter()
                .map(|i| &liste[i])
                .filter(|m| m.link_preview.is_some() || m.text.contains("://") || m.text.contains("www."))
                .cloned()
                .collect()
        };
        let (mut pieces, mut taches) = (Vec::new(), Vec::new());
        for m in &visibles {
            if let Some(lp) = &m.link_preview {
                if !lp.image.is_empty() {
                    continue;
                }
                // A service preview with no image at all (a Facebook reel shared
                // in Messenger): Jasette fetches the preview of its address, for the image.
                if lp.sans_image() {
                    if self.reglages.apercus_liens
                        && let Some(u) = Self::adresse_apercu(lp, &m.text)
                        && !matches!(self.apercus.get(&u), Some(Some(_)))
                        && self.apercu_a_essayer(format!("p{u}"))
                    {
                        taches.push(apercu::Tache::Page(u));
                    }
                    continue;
                }
                if let Some(p) = lp.image_media.as_ref().and_then(|v| serde_json::from_value::<Piece>(v.clone()).ok()) {
                    pieces.push(p);
                } else if !lp.image_url.is_empty()
                    && !matches!(self.images_apercu.get(&lp.image_url), Some(Some(_)))
                    && self.apercu_a_essayer(format!("i{}", lp.image_url))
                {
                    taches.push(apercu::Tache::Image(lp.image_url.clone()));
                }
            } else if self.reglages.apercus_liens
                && let Some(u) = apercu::premier_lien(&m.text)
                && !matches!(self.apercus.get(&u), Some(Some(_)))
                && self.apercu_a_essayer(format!("p{u}"))
            {
                taches.push(apercu::Tache::Page(u));
            }
        }
        for p in &pieces {
            self.telecharger_auto(p);
        }
        if taches.is_empty() {
            return;
        }
        let serveur = serveur_actif(&self.reglages).cloned();
        let dossier = dossier_medias().join("apercus");
        for t in taches {
            self.travaux_apercus.lancer(t, serveur.clone(), dossier.clone());
        }
    }

    /// May this preview be fetched now? Not while it is being fetched, nor
    /// too soon (or too often) after a failure. Yes: it is now being fetched.
    fn apercu_a_essayer(&mut self, cle: String) -> bool {
        if self.apercus_en_cours.contains(&cle) {
            return false;
        }
        if let Some((echecs, quand)) = self.apercus_echecs.get(&cle)
            && !apercu::reessai_permis(*echecs, quand.elapsed())
        {
            return false;
        }
        self.apercus_en_cours.insert(cle);
        true
    }

    /// A fetch came back: a failure is counted, for the next try.
    fn apercu_recu(&mut self, cle: String, reussi: bool) {
        self.apercus_en_cours.remove(&cle);
        if reussi {
            self.apercus_echecs.remove(&cle);
        } else {
            let e = self.apercus_echecs.entry(cle).or_insert((0, Instant::now()));
            *e = (e.0.saturating_add(1), Instant::now());
        }
    }

    /// A link's preview card (PROTOCOLE.md, §5.9): the service's one,
    /// otherwise the one Jasette made (if the setting allows it). Image on
    /// top (about 16:9), bold title, description, domain; a click
    /// opens the link.
    /// A message's link preview (from the service, otherwise fetched) and its image.
    fn apercu_de(&self, m: &Msg) -> Option<(apercu::Apercu, Option<PathBuf>)> {
        Some(if let Some(lp) = &m.link_preview {
            // No image from the service: the one from Jasette's fetched preview, if there is one.
            if lp.sans_image() && self.reglages.apercus_liens {
                let cherche = Self::adresse_apercu(lp, &m.text).and_then(|u| self.apercus.get(&u).cloned().flatten());
                let a = lp.complete_par(cherche.as_ref());
                let image = (!a.image.is_empty()).then(|| PathBuf::from(&a.image));
                return Some((a, image));
            }
            let image = if !lp.image.is_empty() {
                Some(PathBuf::from(&lp.image))
            } else if let Some(mid) = lp.image_media.as_ref().and_then(|v| v.get("media_id")).and_then(Value::as_str) {
                self.medias.get(mid).cloned()
            } else if !lp.image_url.is_empty() {
                self.images_apercu.get(&lp.image_url).cloned().flatten()
            } else {
                None
            };
            (lp.clone(), image)
        } else {
            if !self.reglages.apercus_liens {
                return None;
            }
            let a = self.apercus.get(&apercu::premier_lien(&m.text)?)?.clone()?;
            let image = (!a.image.is_empty()).then(|| PathBuf::from(&a.image));
            (a, image)
        })
    }

    /// The address whose preview to fetch when the service's one has no image:
    /// its own, otherwise the first in the text.
    fn adresse_apercu(lp: &apercu::Apercu, texte: &str) -> Option<String> {
        if lp.url.trim().is_empty() { apercu::premier_lien(texte) } else { Some(lp.url.trim().to_string()) }
    }

    /// The text to show in the bubble: without the address when the card already has
    /// a title and an image (it says where the link leads). None: the text as is.
    fn texte_sans_lien(&self, m: &Msg) -> Option<String> {
        let (a, image) = self.apercu_de(m)?;
        if a.title.is_empty() || !image.is_some_and(|p| p.is_file()) {
            return None;
        }
        let liens = apercu::liens(&m.text);
        let net = |u: &str| u.trim_end_matches('/').to_string();
        let (plage, _) = liens.iter().find(|(_, u)| net(u) == net(&a.url)).or_else(|| liens.first())?;
        let avant = m.text[..plage.start].trim_end();
        let apres = m.text[plage.end..].trim_start();
        // Punctuation that followed the lone address (« Lis ça : https://… . »)
        // no longer means anything; nor does a « : » that announced it.
        let ponct = |s: &str| s.chars().all(|c| ".,;:!?…".contains(c));
        let apres = if ponct(apres) { "" } else { apres };
        let avant = if apres.is_empty() { avant.trim_end_matches([':', ' ']) } else { avant };
        Some(format!("{avant} {apres}").trim().to_string())
    }

    fn carte_apercu(&self, m: &Msg) -> Option<AnyElement> {
        let (a, image) = self.apercu_de(m)?;
        if a.title.is_empty() && a.description.is_empty() {
            return None;
        }
        const LARGEUR: f32 = 300.;
        let ega = th().ega;
        let url = a.url.clone();
        let domaine = a.domaine();
        let bord = if ega { c(EGA_GRIS_CLAIR) } else { ton(blanc(0.9), c(0x3a3a3c)) };
        let mut carte = div()
            .id(SharedString::from(format!("apercu-{}", m.id)))
            .w(px(LARGEUR))
            .flex()
            .flex_col()
            .overflow_hidden()
            .rounded(rayon(16.))
            .bg(th().surface)
            .border_1()
            .border_color(bord)
            .when(!ega, |d| d.shadow(ombre_flottante()))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(move |_, _, cx| {
                cx.stop_propagation();
                ouvrir_adresse(&url);
            });
        if let Some(image) = image.filter(|p| p.is_file()) {
            carte = carte.child(
                div()
                    .w_full()
                    .h(px((LARGEUR * 9. / 16.).round()))
                    .flex_none()
                    .overflow_hidden()
                    .when(ega, |d| d.border_b_1().border_color(bord))
                    .when(!ega, |d| d.rounded_t(rayon(15.)))
                    // GPUI does not clip an image to its parent's corners: we
                    // round the image itself, like the card.
                    .child(img(image).size_full().object_fit(ObjectFit::Cover).when(!ega, |d| d.rounded_t(rayon(15.)))),
            );
        }
        let mut texte = div().flex().flex_col().gap(px(3.)).px(px(12.)).py(px(9.));
        if !a.title.is_empty() {
            texte = texte.child(
                div()
                    .text_size(px(14.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .line_clamp(2)
                    .child(texte_emoji(a.title.clone(), th().texte_fort, Some(FontWeight::BOLD))),
            );
        }
        if !a.description.is_empty() {
            texte = texte.child(
                div()
                    .text_size(px(12.5))
                    .text_color(th().texte)
                    .line_clamp(2)
                    .child(texte_emoji(a.description.clone(), th().texte, None)),
            );
        }
        let pied = if a.site.is_empty() || a.site.eq_ignore_ascii_case(&domaine) { domaine } else { format!("{} · {domaine}", a.site) };
        texte = texte.child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.))
                .text_size(px(11.5))
                .text_color(th().texte_pale)
                .child(icone("external-link", 11., th().texte_pale))
                .child(div().min_w(px(0.)).truncate().child(pied)),
        );
        Some(carte.child(texte).into_any_element())
    }

    /// A message's full text (the bubble may have shown it without its address).
    /// A reply's quote, above its bubble like Messenger: a dim line
    /// (« ↩ Alexandre t'a répondu »), then the quoted text in a small muted
    /// bubble tucked under the real one. A click scrolls to the quoted message
    /// if it is loaded. `avant`: the thread's earlier messages.
    #[allow(clippy::too_many_arguments)]
    fn citation_vue(
        &self,
        m: &Msg,
        cite: &citation::Citation,
        avant: &[Msg],
        groupe: bool,
        nom_conv: &str,
        fond_recu: Hsla,
        retro: bool,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let trouve = citation::trouver(&cite.texte, avant.iter().map(|x| x.text.as_str())).map(|k| &avant[k]);
        // In one-to-one conversations, the other person is the conversation.
        let nom = |x: &Msg| -> String {
            if x.from_me {
                String::new()
            } else if groupe {
                x.sender.clone()
            } else {
                nom_conv.to_string()
            }
        };
        let auteur = match &cite.auteur {
            Some(a) if citation::est_moi(a) => Some(String::new()),
            Some(a) => Some(a.clone()),
            None => trouve.map(nom).filter(|n| !n.is_empty() || trouve.is_some_and(|x| x.from_me)),
        };
        let libelle = citation::libelle(m.from_me, &nom(m), auteur.as_deref(), groupe, anglais());
        let texte = citation::sans_guillemets(&cite.texte).to_string();
        let cible = trouve.map(|x| x.id.clone());
        // A quoted photo (« 📷 Photo »): the last earlier image from that side, shown small.
        let photo_cite = citation::sans_guillemets(&cite.texte)
            .trim()
            .starts_with('📷')
            .then(|| {
                let moi = cite.auteur.as_deref().is_some_and(citation::est_moi);
                let autre = cite.auteur.is_some() && !moi;
                trouve
                    .filter(|x| x.attachments.iter().any(|p| p.mime.starts_with("image/")))
                    .or_else(|| {
                        avant
                            .iter()
                            .rev()
                            .filter(|x| x.attachments.iter().any(|p| p.mime.starts_with("image/")))
                            .find(|x| (!moi || x.from_me) && (!autre || !x.from_me))
                    })
                    .and_then(|x| x.attachments.iter().find(|p| p.mime.starts_with("image/")))
                    .and_then(|p| self.medias.get(&p.media_id).filter(|f| f.is_file()).cloned())
            })
            .flatten();
        let apercu_cite = trouve
            .filter(|_| citation::sans_guillemets(&cite.texte).trim().starts_with("http"))
            .and_then(|x| self.apercu_de(x))
            .filter(|(a, _)| !a.title.trim().is_empty());
        let bulle = div()
            .id(SharedString::from(format!("citation-{}", m.id)))
            .max_w(px(420.))
            .px(px(12.))
            .pt(px(6.))
            .pb(px(if retro { 6. } else { 14. }))
            .rounded(rayon(16.))
            .bg(alpha(fond_recu, 0.5))
            .text_size(px(13.))
            .text_color(th().texte_pale)
            // A link: its preview, small (image and title), instead of the address.
            .map(|d| match (photo_cite, apercu_cite) {
                (Some(chemin), _) => d.child(div().size(px(64.)).rounded(rayon(10.)).overflow_hidden().child(img(chemin).size_full().object_fit(ObjectFit::Cover))),
                (None, a) => match a {
                Some((a, image)) => d.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .max_w(px(300.))
                        .when_some(image, |d, chemin| {
                            d.child(div().size(px(44.)).flex_none().rounded(rayon(8.)).overflow_hidden().child(img(chemin).size_full().object_fit(ObjectFit::Cover)))
                        })
                        .child(
                            div()
                                .flex()
                                .flex_col()
                                .flex_1()
                                .min_w(px(0.))
                                // One line: a title can carry line breaks.
                                .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(a.title.split_whitespace().collect::<Vec<_>>().join(" ")))
                                .child(div().truncate().text_size(px(11.5)).child(a.domaine())),
                        ),
                ),
                None => d.line_clamp(3).child(texte),
                },
            })
            .when_some(cible, |d, id| {
                d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.a_defiler = Some(id.clone());
                    cx.notify();
                }))
            });
        div()
            .flex()
            .flex_col()
            .when(m.from_me && !retro, |d| d.items_end())
            .when(!m.from_me || retro, |d| d.items_start())
            .gap(px(2.))
            // Tucked just under the real bubble, which is drawn over it.
            .when(!retro, |d| d.mb(px(-12.)))
            .child(div().mx(px(8.)).text_size(px(11.5)).text_color(th().texte_pale).child(libelle))
            .child(bulle)
            .into_any_element()
    }

    fn texte_original(&self, m: &Msg) -> String {
        self.choisie
            .as_ref()
            .and_then(|c| self.messages.get(c))
            .and_then(|l| l.iter().find(|x| x.id == m.id))
            .map(|x| x.text.clone())
            .unwrap_or_else(|| m.text.clone())
    }

    /// A received verification code (src/codes.rs): a small button under the
    /// bubble, « 📋 482913 », that copies just the code; « Copié » for a moment.
    fn bouton_code(&self, m: &Msg, cx: &mut Context<Self>) -> Option<AnyElement> {
        if m.from_me || m.text.is_empty() {
            return None;
        }
        let code = codes::code_verification(&m.text)?;
        let fait = self.code_copie.as_deref() == Some(m.id.as_str());
        let id = m.id.clone();
        let ega = th().ega;
        let teinte = if fait { th().succes } else if ega { c(EGA_CYAN_VIF) } else { th().texte };
        let valeur = code.clone();
        Some(
            div()
                .id(SharedString::from(format!("code-{}", m.id)))
                .ml(px(4.))
                .flex_none()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.))
                .px(px(9.))
                .py(px(3.))
                .rounded(rayon(999.))
                .border_1()
                .border_color(if ega { c(EGA_GRIS) } else { th().trait_fin })
                .bg(if ega { c(EGA_NOIR) } else { ton(blanc(0.8), th().surface) })
                .text_size(px(12.))
                .text_color(teinte)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Copier le code")).build(w, cx))
                .child(icone(if fait { "check" } else { "copy" }, 13., teinte))
                .child(div().font_weight(FontWeight::SEMIBOLD).child(if fait { format!("{} {code}", t("Copié")) } else { code }))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(valeur.clone()));
                    this.code_copie = Some(id.clone());
                    cx.notify();
                    let id = id.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(1600)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.code_copie.as_deref() == Some(id.as_str()) {
                                this.code_copie = None;
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }))
                .into_any_element(),
        )
    }

    fn bulle_reactive(&self, m: &Msg, bulle: AnyElement, flou: bool, cx: &mut Context<Self>) -> AnyElement {
        // Never wider than its row (which keeps MARGE_ACTIONS for the buttons).
        let mut boite = div().relative().flex_none().max_w(px(540.)).child(bulle);
        if flou {
            return boite.into_any_element();
        }
        let local = m.id == m.tmp_id;
        if !m.reactions.is_empty() {
            boite = boite.mb(px(if retro::retro() { 22. } else { 14. })).child(self.pastille_reactions(m));
        }
        if local {
            return boite.into_any_element();
        }
        let id = m.id.clone();
        let (id_bas, id_haut, id_dehors, id_droit, id_clic) = (id.clone(), id.clone(), id.clone(), id.clone(), id.clone());
        let id_glisse = id.clone();
        let conv_appui = m.conv.clone();
        let mut boite = boite
            .id(SharedString::from(format!("bulle-{id}")))
            // Long press (450 ms): the reactions bar (the options menu where
            // reactions can't be sent).
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(move |this, e: &gpui::MouseDownEvent, window, cx| {
                    let en_bas = f32::from(e.position.y) < f32::from(window.viewport_size().height) * 0.45;
                    // A double or triple click selects a word, the bubble: no long press.
                    if e.click_count > 1 {
                        this.appui = None;
                        return;
                    }
                    this.appui_depart = Some(e.position);
                    this.appui_seq += 1;
                    let seq = this.appui_seq;
                    this.appui = Some((id_bas.clone(), seq));
                    let id = id_bas.clone();
                    let conv_appui = conv_appui.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_millis(450)).await;
                        let _ = this.update(cx, |this, cx| {
                            if this.appui.as_ref().is_some_and(|(a, s)| *a == id && *s == seq) {
                                this.appui = None;
                                if service_de(&conv_appui).reactions_envoyables() {
                                    this.options.menu = None;
                                    this.barre_reactions = Some(id);
                                } else {
                                    this.options.en_bas = en_bas;
                                    this.options.menu = Some(id);
                                }
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }),
            )
            // The mouse drags with the button down: we're selecting text, no long press.
            .on_mouse_move(cx.listener(move |this, e: &gpui::MouseMoveEvent, _, _| {
                if this.appui.as_ref().is_some_and(|(a, _)| *a == id_glisse)
                    && e.pressed_button == Some(MouseButton::Left)
                    && this.appui_depart.is_some_and(|d| {
                        let (dx, dy) = (f32::from(e.position.x - d.x), f32::from(e.position.y - d.y));
                        dx * dx + dy * dy > 25.
                    })
                {
                    this.appui = None;
                }
            }))
            .on_mouse_up(
                MouseButton::Left,
                cx.listener(move |this, _, _, _| {
                    if this.appui.as_ref().is_some_and(|(a, _)| *a == id_haut) {
                        this.appui = None;
                    }
                }),
            )
            .on_mouse_up_out(
                MouseButton::Left,
                cx.listener(move |this, _, _, _| {
                    if this.appui.as_ref().is_some_and(|(a, _)| *a == id_dehors) {
                        this.appui = None;
                    }
                }),
            )
            // Right click: the options menu (src/options.rs).
            .on_mouse_down(
                MouseButton::Right,
                cx.listener(move |this, e: &gpui::MouseDownEvent, window, cx| {
                    this.options.ferme = None;
                    this.ouvrir_options(&id_droit, f32::from(e.position.y), window);
                    cx.stop_propagation();
                    cx.notify();
                }),
            )
            // A click on the bubble does not close its own bar (the long press ends with a click).
            .on_click(cx.listener(move |this, _, _, cx| {
                // Released before the long press. (The click stops propagation: the
                // `on_mouse_up` above does not always see it, when an image
                // slipped between the press and the release, as after the
                // start of a text selection.)
                if this.appui.as_ref().is_some_and(|(a, _)| *a == id_clic) {
                    this.appui = None;
                }
                if this.barre_reactions.as_ref().is_some_and(|b| *b != id_clic) {
                    this.barre_reactions = None;
                    cx.notify();
                }
                if this.options.menu.as_ref().is_some_and(|b| *b != id_clic) {
                    this.options.menu = None;
                    cx.notify();
                }
                cx.stop_propagation();
            }));
        // The 🙂 button, next to the bubble, on hover.
        // iMessage: reactions are shown, but can only be sent from Messages.
        let reagit = service_de(&m.conv).reactions_envoyables();
        // From the bubble outward: 🙂, ↩ (reply, where possible), ⋮ (options),
        // 28 px rounds 4 px apart (src/options.rs).
        // Google Messages: no reply to an SMS or MMS (RCS only, like its own app).
        let repond = service_de(&m.conv).repondable() && m.system.is_empty() && !(service_de(&m.conv) == Service::GoogleMessages && matches!(m.kind.as_str(), "sms" | "mms"));
        let decalage_repondre = if reagit { 68. } else { 36. };
        let decalage_options = decalage_repondre + if repond { 32. } else { 0. };
        let survole = self.survol_bulle.as_deref() == Some(m.id.as_str()) && self.barre_reactions.is_none() && self.options.menu.is_none();
        if survole && repond {
            boite = boite.child(self.bouton_repondre(m, decalage_repondre, cx));
        }
        if survole {
            boite = boite.child(self.bouton_options(m, decalage_options, cx));
        }
        if let Some(menu) = self.menu_options(m, decalage_options, cx) {
            boite = boite.child(menu);
        }
        if reagit && survole {
            let id_b = id.clone();
            let bouton = div()
                .id(SharedString::from(format!("reagir-{id}")))
                .absolute()
                .top(px(2.))
                .size(px(28.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .bg(ton(blanc(0.75), th().surface))
                .border_1()
                .border_color(th().trait_fin)
                .hover(|s| s.bg(th().survol))
                .when(m.from_me && !retro::retro(), |d| d.left(px(-36.)))
                .when(!m.from_me || retro::retro(), |d| d.right(px(-36.)))
                .on_click(cx.listener(move |this, _, _, cx| {
                    cx.stop_propagation();
                    this.options.menu = None;
                    this.barre_reactions = Some(id_b.clone());
                    cx.notify();
                }))
                .child(icone("face-slightly-smiling-plus", 16., th().texte_pale));
            boite = boite.child(bouton);
        }
        // The quick reactions bar, above the bubble, on top of everything else.
        // The bar is deferred (painted after everything else): hidden while
        // a sheet or a modal is open, otherwise it would draw over it.
        if self.barre_reactions.as_deref() == Some(m.id.as_str()) && !self.superposition_ouverte() && reagit {
            let mienne = m.reactions.iter().find(|r| r.from_me).map(|r| r.emoji.clone());
            let mut barre = div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(2.))
                .p(px(4.))
                .rounded(rayon(999.))
                .bg(ton(blanc(0.97), th().menu))
                .border_1()
                .border_color(th().trait_fin)
                .shadow(ombre_verre());
            // GroupMe: only a like (❤️).
            let permises = service_de(&m.conv).reactions_permises();
            for (i, e) in REACTIONS_RAPIDES.iter().enumerate().filter(|(_, e)| permises.is_none_or(|p| p.contains(e))) {
                let id_e = id.clone();
                let choisie = mienne.as_deref() == Some(*e);
                barre = barre.child(
                    div()
                        .id(SharedString::from(format!("rapide-{i}-{id}")))
                        .size(px(34.))
                        .rounded(rayon(999.))
                        .flex()
                        .items_center()
                        .justify_center()
                        .font_family(POLICE_EMOJI)
                        .text_size(px(20.))
                        .cursor_pointer()
                        .when(choisie, |d| d.bg(alpha(th().accent, 0.22)))
                        .hover(|s| s.bg(th().survol))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.reagir(&id_e, e);
                            cx.notify();
                        }))
                        .child(*e),
                );
            }
            let id_plus = id.clone();
            barre = barre.when(permises.is_none(), |barre| barre.child(
                div()
                    .id(SharedString::from(format!("rapide-plus-{id}")))
                    .size(px(34.))
                    .rounded(rayon(999.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        // The composer's emoji picker, this time for reacting.
                        this.barre_reactions = None;
                        this.reaction_cible = Some(id_plus.clone());
                        this.emojis_ouverts = true;
                        cx.notify();
                    }))
                    .child(icone("plus", 18., th().texte)),
            ));
            boite = boite.child(gpui::deferred(
                div()
                    .absolute()
                    .top(px(-48.))
                    .when(m.from_me && !retro::retro(), |d| d.right(px(0.)))
                    .when(!m.from_me || retro::retro(), |d| d.left(px(0.)))
                    .child(barre),
            ));
        }
        boite.into_any_element()
    }

    /// Does a sheet or a modal window cover the thread?
    fn superposition_ouverte(&self) -> bool {
        self.fiche.is_some()
            || self.fiche_groupe.is_some()
            || self.modale_services
            || self.modale_classer.is_some()
            || self.modale_sourdine.is_some()
            || self.spam.modale.is_some()
            || self.mood_feuille.is_some()
            || self.apercu.is_some()
            || self.ouverts.dec.is_some()
            || self.options.transfert.is_some()
    }

    /// The reactions badge: grouped emojis and their count, half
    /// over the bottom of the bubble; on hover, who reacted. The same in
    /// every theme: dark gray, a hairline black border, nothing behind the
    /// emoji (mine is told by a bold count, not by a tint).
    fn pastille_reactions(&self, m: &Msg) -> impl IntoElement {
        // Emojis in order of arrival, each with its people.
        let mut groupes: Vec<(String, Vec<String>)> = Vec::new();
        for r in &m.reactions {
            let qui = if r.from_me { t("Moi").to_string() } else if r.sender.is_empty() { "?".into() } else { r.sender.clone() };
            match groupes.iter_mut().find(|(e, _)| *e == r.emoji) {
                Some((_, g)) => g.push(qui),
                None => groupes.push((r.emoji.clone(), vec![qui])),
            }
        }
        let emojis: String = groupes.iter().map(|(e, _)| e.as_str()).collect();
        let n = m.reactions.len();
        let texte = if n > 1 { format!("{emojis} {n}") } else { emojis };
        let infobulle = groupes.iter().map(|(e, g)| format!("{e} {}", g.join(", "))).collect::<Vec<_>>().join("\n");
        let mienne = m.reactions.iter().any(|r| r.from_me);
        div()
            .id(SharedString::from(format!("reactions-{}", m.id)))
            .absolute()
            .bottom(px(-15.))
            // Flush with the bubble's edge: its right for mine, its left for the others.
            .when(m.from_me && !retro::retro(), |d| d.right(px(0.)))
            .when(!m.from_me && !retro::retro(), |d| d.left(px(0.)))
            // Without bubbles: under the start of the text, without overlapping it.
            .when(retro::retro(), |d| d.left(px(0.)).bottom(px(-20.)))
            .px(px(6.))
            .py(px(1.))
            .rounded(rayon(999.))
            .bg(c(if th().ega { EGA_GRIS } else { PASTILLE_FOND }))
            .border_1()
            .border_color(c(EGA_NOIR))
            .text_size(px(13.))
            .text_color(blanc(0.92))
            .child(texte_emoji(texte, blanc(0.92), mienne.then_some(FontWeight::SEMIBOLD)))
            .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(infobulle.clone()).build(w, cx))
    }

    /// A voice message: play/pause, waveform that fills up, duration.
    fn lecteur_vocal(&self, m: &Msg, p: &Piece, cx: &mut Context<Self>) -> AnyElement {
        let onde = self.ondes.get(&p.media_id);
        let duree = onde.map(|o| o.1).unwrap_or(0.);
        let en_cours = self.lecture.as_ref().filter(|l| l.media_id == p.media_id);
        let pos = en_cours.map(|l| l.position()).or_else(|| self.pauses.get(&p.media_id).copied()).unwrap_or(0.);
        let fraction = if duree > 0. { (pos / duree).clamp(0., 1.) } else { 0. };
        let (fort, pale, fond_bouton, icone_bouton) = if th().ega {
            // Solid EGA colors: light gray button with a black triangle, played bars
            // in white, the others in bright cyan (on blue) or in gray.
            let pale = if m.from_me { c(EGA_CYAN_VIF) } else { c(EGA_GRIS) };
            (c(EGA_BLANC), pale, gpui::Background::from(c(EGA_GRIS_CLAIR)), c(EGA_NOIR))
        } else if m.from_me && let Some(mo) = self.mood_fil() {
            let t = mo.texte_envoye();
            (t, alpha(t, 0.45), gpui::Background::from(alpha(t, 0.95)), if t.l > 0.5 { alpha(mo.tache_envoyee(), 1.) } else { blanc(1.) })
        } else if m.from_me {
            (blanc(1.), blanc(0.45), gpui::Background::from(blanc(0.95)), th().accent)
        } else if th().sombre {
            (blanc(1.), blanc(0.3), gpui::Background::from(blanc(1.)), c(0x2c2c2e))
        } else {
            (th().accent, alpha(th().accent, 0.28), degrade_accent(), blanc(1.))
        };
        let pret = self.medias.contains_key(&p.media_id);
        let mut barres = div().flex().flex_row().items_center().gap(px(2.)).h(px(30.));
        for i in 0..BARRES {
            let h = onde.map(|o| o.0[i]).unwrap_or(0.15);
            let jouee = (i as f32 + 0.5) / BARRES as f32 <= fraction;
            barres = barres.child(div().w(px(3.)).h(px(4. + 26. * h)).rounded(rayon(2.)).bg(if jouee { fort } else { pale }));
        }
        let temps = if en_cours.is_some() || pos > 0. { pos } else { duree };
        let piece = p.clone();
        div()
            .id(SharedString::from(format!("v-{}-{}", m.id, p.media_id)))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .pl(px(6.))
            .pr(px(14.))
            .py(px(6.))
            .rounded(rayon(999.))
            .when(m.from_me, |d| d.bg(self.mood_fil().map(|m| m.envoye()).unwrap_or_else(degrade_accent)).shadow(ombre_flottante()))
            .when(!m.from_me, |d| {
                d.bg(self.mood_fil().map(|m| m.recue()).unwrap_or(th().surface)).border_1().border_color(th().surface_bord)
            })
            .child(
                div()
                    .id(SharedString::from(format!("vb-{}-{}", m.id, p.media_id)))
                    .size(px(36.))
                    .flex_none()
                    .rounded(rayon(999.))
                    .bg(fond_bouton)
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.85))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.basculer_lecture(&piece);
                        cx.notify();
                    }))
                    .child(icone(
                        if !pret { "loader" } else if en_cours.is_some() { "pause" } else { "play" },
                        16.,
                        icone_bouton,
                    )),
            )
            .child(barres)
            .child(
                div()
                    .w(px(34.))
                    .text_size(px(12.))
                    .text_color(match (th().ega, m.from_me) {
                        (true, true) => c(EGA_BLANC),
                        (true, false) => th().texte,
                        (false, true) => blanc(0.9),
                        (false, false) => ton(th().texte, th().heure_recue),
                    })
                    .child(if duree > 0. || pos > 0. {
                        format!("{}:{:02}", temps as u32 / 60, temps as u32 % 60)
                    } else {
                        "··".into()
                    }),
            )
            .into_any_element()
    }

    /// The blurred version of an attachment: same size, a blob of color.
    fn piece_floue(&self, p: &Piece) -> AnyElement {
        let ombre = |couleur: Hsla| {
            vec![BoxShadow {
                color: couleur,
                offset: point(px(0.), px(0.)),
                blur_radius: px(20.),
                spread_radius: px(-2.),
                inset: false,
            }]
        };
        if p.est_image() {
            let (w, h) = p.cadre();
            return div().w(px(w)).h(px(h)).rounded(rayon(18.)).shadow(ombre(ton(ca(0x8a90b8, 0.7), c(0x3a3a3c)))).into_any_element();
        }
        if p.est_audio() {
            // 6 + 36 + 10 + bars + 10 + 34 + 14 wide, 48 high.
            let w = 6. + 36. + 10. + BARRES as f32 * 5. - 2. + 10. + 34. + 14.;
            return div()
                .w(px(w))
                .h(px(48.))
                .rounded(rayon(999.))
                .shadow(ombre(tache_envoyee()))
                .into_any_element();
        }
        let nom = if p.name.is_empty() { p.mime.clone() } else { p.name.clone() };
        let invisible = hsla(0., 0., 0., 0.);
        div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .max_w(px(320.))
            .px(px(14.))
            .py(px(10.))
            .rounded(rayon(18.))
            .border_1()
            .border_color(invisible)
            .shadow(ombre(ton(blanc(0.9), th().surface)))
            .child(div().size(px(36.)).flex_none())
            .child(
                div()
                    .flex()
                    .flex_col()
                    .min_w(px(0.))
                    .text_color(invisible)
                    .child(div().truncate().text_size(px(13.)).child(nom))
                    .child(div().text_size(px(11.)).child(taille(p.size))),
            )
            .into_any_element()
    }

    fn bouton_rond(id: &'static str, nom: &'static str, plein: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .size(px(42.))
            .flex_none()
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(plein, |d| d.bg(degrade_accent()).shadow(ombre_flottante()))
            .when(!plein, |d| {
                d.bg(th().surface).border_1().border_color(th().surface_bord).shadow(ombre_flottante())
            })
            .hover(|s| s.opacity(0.88))
            .child(icone(nom, 20., if plein { blanc(1.) } else { ton(th().texte_fort, c(0xd1d1d6)) }))
    }

    fn composeur(&self, conv: Option<&Conv>, cx: &mut Context<Self>) -> AnyElement {
        let Some(c) = conv.filter(|c| c.request) else {
            return self.composeur_simple(conv, cx);
        };
        // A message request: accept it (the sender sees it) or
        // ignore it (hidden on Reddit, without telling them anything).
        let (id_a, id_i) = (c.id.clone(), c.id.clone());
        let bouton = |id: &'static str, texte: &'static str| {
            div()
                .id(id)
                .px(px(14.))
                .py(px(6.))
                .rounded(rayon(999.))
                .bg(th().surface)
                .border_1()
                .border_color(th().surface_bord)
                .cursor_pointer()
                .hover(|s| s.opacity(0.8))
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte_fort)
                .child(t(texte))
        };
        div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_center()
                    .gap(px(10.))
                    .child(div().text_size(px(13.)).text_color(th().texte_pale).child(t("Demande de message")))
                    .child(bouton("demande-accepter", "Accepter").on_click(cx.listener(move |this, _, _, cx| {
                        this.commande(json!({"cmd": "accept", "conv": id_a}));
                        cx.notify();
                    })))
                    .child(bouton("demande-ignorer", "Ignorer").on_click(cx.listener(move |this, _, _, cx| {
                        // Snapchat: a friend request goes to Jasette's archives
                        // (still there to accept); nothing is sent to Snap.
                        if service_de(&id_i) == Service::Snapchat {
                            this.archiver(id_i.clone(), true);
                        } else {
                            this.commande(json!({"cmd": "ignore", "conv": id_i}));
                        }
                        cx.notify();
                    }))),
            )
            .child(self.composeur_simple(conv, cx))
            .into_any_element()
    }

    fn composeur_simple(&self, conv: Option<&Conv>, cx: &mut Context<Self>) -> AnyElement {
        if conv.is_some_and(|c| c.read_only) {
            return div()
                .text_center()
                .text_size(px(13.))
                .text_color(th().texte_pale)
                .child(t("Conversation en lecture seule"))
                .into_any_element();
        }
        let centre: AnyElement = match &self.vocal {
            Some(v) => {
                let s = v.debut.elapsed().as_secs();
                div()
                    .flex_1()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(div().size(px(10.)).rounded(rayon(10.)).bg(th().danger))
                    .child(
                        div()
                            .text_color(th().texte_fort)
                            .child(format!("Enregistrement {}:{:02} · ↑ pour envoyer", s / 60, s % 60)),
                    )
                    .child(div().flex_1())
                    .child(
                        div()
                            .id("vocal-annuler")
                            .cursor_pointer()
                            .text_size(px(13.))
                            .text_color(th().danger)
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.arreter_vocal(false);
                                cx.notify();
                            }))
                            .child(t("Annuler")),
                    )
                    .into_any_element()
            }
            None => {
                // Paste an image (screenshot, image copied from a browser) or
                // copied files: they go out as attachments; text
                // pastes into the input as before.
                let vue = cx.entity().downgrade();
                let saisie = Input::new(&self.saisie).appearance(false).on_paste(move |item, _, cx| {
                    vue.update(cx, |this, cx| this.coller_pieces(item, cx)).unwrap_or(false)
                });
                self.capter_collage(div().flex_1().min_w(px(0.)), cx).child(saisie).into_any_element()
            }
        };
        let bandeau = self.bandeau_edition(cx).or_else(|| self.bandeau_reponse(cx));
        let bandeau_snap = self.snap_bandeau(cx);
        // Snapchat and TikTok take photos only: no voice notes.
        let snap = matches!(self.choisie.as_deref().map(service_de), Some(Service::Snapchat | Service::TikTok));
        let rangee = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .child(Self::bouton_rond("joindre", "plus", false).on_click(cx.listener(|this, _, _, cx| this.joindre(cx))))
            .child(
                verre(0.88, 999.)
                    .shadow(ombre_flottante())
                    .when(th().sombre, |d| d.bg(th().surface))
                    .flex_1()
                    .min_w(px(0.))
                    .h(px(44.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .pl(px(12.))
                    .pr(px(10.))
                    .child(logo_de(self.choisie.as_deref().unwrap_or(""), 20.))
                    .child(centre)
                    .child(
                        div()
                            .id("emojis")
                            .cursor_pointer()
                            .rounded(rayon(8.))
                            .p(px(3.))
                            .hover(|s| s.bg(ton(blanc(0.8), c(0x3a3a3c))))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.emojis_ouverts = !this.emojis_ouverts;
                                // Opened from here: for writing, not for reacting.
                                this.reaction_cible = None;
                                cx.notify();
                            }))
                            .child(icone("face-slightly-smiling", 21., if self.emojis_ouverts { th().accent } else { th().icone })),
                    )
                    .when(!snap, |d| d.child(
                        div()
                            .id("micro")
                            .cursor_pointer()
                            .rounded(rayon(8.))
                            .p(px(3.))
                            .hover(|s| s.bg(ton(blanc(0.8), c(0x3a3a3c))))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.basculer_vocal();
                                cx.notify();
                            }))
                            .child(icone("audio-lines", 21., if self.vocal.is_some() { th().danger } else { th().icone })),
                    )),
            )
            .child({
                let vide = self.saisie.read(cx).value().trim().is_empty();
                let rapide = self.emoji_rapide_fil();
                // A short fade when the quick emoji and the send button swap.
                use gpui::{Animation, AnimationExt};
                let fondu = |d: AnyElement, cle: &'static str| {
                    div()
                        .flex_none()
                        .child(d)
                        .with_animation(cle, Animation::new(Duration::from_millis(160)), |d, t| d.opacity(t))
                        .into_any_element()
                };
                match rapide.filter(|_| vide && self.vocal.is_none()) {
                    // Empty field and a quick emoji chosen: its button takes the
                    // place of the send button (like Messenger's thumb).
                    Some(e) => fondu(self.bouton_emoji_rapide(e, cx), "fondu-emoji-rapide"),
                    // In dark mode, the send button only lights up if there is something to send.
                    None => {
                        let envoi = Self::bouton_rond("envoyer", "arrow-up", !th().sombre || self.vocal.is_some() || !vide)
                            .on_click(cx.listener(|this, _, window, cx| this.envoyer(window, cx)))
                            .into_any_element();
                        if rapide.is_some() { fondu(envoi, "fondu-envoyer") } else { envoi }
                    }
                }
            });
        match (bandeau, bandeau_snap) {
            (None, None) => rangee.into_any_element(),
            // Editing a message (src/ouverts.rs): its bar above the field;
            // Snapchat stopped (src/snapchat.rs): its banner.
            (b, s) => div().flex().flex_col().children(s).children(b).child(rangee).into_any_element(),
        }
    }

    fn panneau_emojis(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let choix: Vec<&'static str> = if !self.emoji_filtre.is_empty() {
            catalogue().iter().filter(|(_, _, nom)| nom.contains(&self.emoji_filtre)).map(|(_, e, _)| *e).take(400).collect()
        } else if self.emoji_groupe == "Récents" {
            // The recents live in the settings: we find their &'static again in the catalog.
            self.reglages
                .emojis_recents
                .iter()
                .filter_map(|r| catalogue().iter().find(|(_, e, _)| e == r).map(|(_, e, _)| *e))
                .collect()
        } else {
            catalogue().iter().filter(|(g, _, _)| *g == self.emoji_groupe).map(|(_, e, _)| *e).collect()
        };
        let mut onglets = div().flex().flex_row().gap(px(2.)).px(px(6.)).pb(px(6.));
        for (i, (groupe, emoji)) in GROUPES_EMOJI.iter().enumerate() {
            let actif = self.emoji_filtre.is_empty() && self.emoji_groupe == *groupe;
            let groupe = *groupe;
            onglets = onglets.child(
                div()
                    .id(("onglet-emoji", i))
                    .size(px(34.))
                    .rounded(rayon(10.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .font_family(POLICE_EMOJI)
                    .text_size(px(19.))
                    .cursor_pointer()
                    .when(actif, |d| d.bg(ton(blanc(0.95), th().menu_champ)).shadow(ombre_flottante()))
                    .when(!actif, |d| d.opacity(0.75).hover(|s| s.bg(ton(blanc(0.7), th().menu_champ)).opacity(1.)))
                    .on_click(cx.listener(move |this, _, window, cx| {
                        this.emoji_groupe = groupe;
                        this.emoji_filtre.clear();
                        this.emoji_recherche.update(cx, |s, cx| s.set_value("", window, cx));
                        cx.notify();
                    }))
                    .child(*emoji),
            );
        }
        let mut grille = div().flex().flex_row().flex_wrap().gap(px(2.)).px(px(6.)).pb(px(8.));
        if choix.is_empty() {
            grille = grille.child(div().p(px(14.)).text_size(px(13.)).text_color(th().texte_pale).child(
                if self.emoji_groupe == "Récents" && self.emoji_filtre.is_empty() {
                    t("Les emojis que vous utilisez apparaîtront ici.")
                } else {
                    t("Aucun emoji")
                },
            ));
        }
        for (i, e) in choix.into_iter().enumerate() {
            grille = grille.child(
                div()
                    .id(("emoji", i))
                    .size(px(40.))
                    .rounded(rayon(10.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .font_family(POLICE_EMOJI)
                    .text_size(px(24.))
                    .cursor_pointer()
                    .hover(|s| s.bg(ton(blanc(0.95), th().menu_champ)))
                    .on_click(cx.listener(move |this, _, window, cx| {
                        // Opened by « Autre… » of the Mood sheet: it's the quick emoji being tried.
                        if let Some(f) = this.mood_feuille.as_mut()
                            && f.autre
                        {
                            f.emoji = Some(e.to_string());
                            f.autre = false;
                            cx.notify();
                            return;
                        }
                        // Opened by the reactions' « + »: it's a reaction.
                        if let Some(msg) = this.reaction_cible.take() {
                            this.emojis_ouverts = false;
                            this.reagir(&msg, e);
                            let r = &mut this.reglages.emojis_recents;
                            r.retain(|x| x != e);
                            r.insert(0, e.to_string());
                            r.truncate(32);
                            this.reglages.garder();
                            cx.notify();
                            return;
                        }
                        this.saisie.update(cx, |s, cx| {
                            let v = format!("{}{e}", s.value());
                            s.set_value(v, window, cx);
                            s.focus(window, cx);
                        });
                        let r = &mut this.reglages.emojis_recents;
                        r.retain(|x| x != e);
                        r.insert(0, e.to_string());
                        r.truncate(32);
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(e),
            );
        }
        verre(0.94, 22.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin).rounded(rayon(14.)))
            .shadow(ombre_verre())
            .w(px(392.))
            .h(px(380.))
            .flex()
            .flex_col()
            .pt(px(10.))
            .child(
                div().px(px(10.)).pb(px(8.)).child(
                    verre(0.8, 999.)
                        .when(th().sombre, |d| d.bg(th().menu_champ))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.))
                        .pl(px(12.))

                        .pr(px(6.))
                        .py(px(1.))
                        .child(icone("search", 14., th().texte_pale))
                        .child(div().flex_1().child(Input::new(&self.emoji_recherche).appearance(false).cleanable(true))),
                ),
            )
            .child(onglets)
            .child(div().id("grille-emojis").flex_1().min_h(px(0.)).overflow_y_scroll().child(grille))
    }

    fn panneau_fil(&mut self, cx: &mut Context<Self>) -> AnyElement {
        if retro::retro() {
            return self.panneau_fil_retro(cx);
        }
        let choisie = self.choisie.as_ref().and_then(|id| self.conv(id)).cloned();
        // (i): the exact time of each message, or not.
        let details = self.details_heures;
        let bouton_info = div()
            .id("details-heures")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(details, |d| d.bg(alpha(th().accent, 0.15)))
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.details_heures = !this.details_heures;
                cx.notify();
            }))
            .child(icone("info", 17., if details { th().accent } else { th().texte_pale }));
        let service = self.choisie.as_deref().map(service_de).unwrap_or(Service::GoogleMessages);
        // Call and video: through the service's « normal » app.
        // (Not for a large space: server room, channel…)
        let appel = self.choisie.as_deref().and_then(|id| self.conv(id)).filter(|c| !c.large).and_then(adresse_appel);
        let bouton_appel = |cle: &'static str, ic: &'static str, adresse: String| {
            div()
                .id(cle)
                .size(px(28.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .on_click(move |_, _, _| ouvrir_adresse(&adresse))
                .child(icone(ic, 17., th().texte_pale))
        };
        // Video: Messenger and Instagram, through their conversation on the website
        // (camera button there). Google Messages only does video on the
        // phone: no camera for it.
        let video = if service == Service::GoogleMessages { None } else { appel.clone() };
        let boutons_appel = div()
            .flex()
            .flex_row()
            .gap(px(2.))
            .when_some(video, |d, adresse| d.child(bouton_appel("video", "video", adresse)))
            .when_some(appel, |d, adresse| d.child(bouton_appel("appel", "phone", adresse)));
        let menu_ouvert = self.menu_conv;
        let bouton_options = div()
            .id("options-conv")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .when(menu_ouvert, |d| d.bg(th().survol))
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.menu_conv = !this.menu_conv;
                this.confirmer_suppression = false;
                cx.notify();
            }))
            .child(icone("ellipsis", 17., th().texte_pale));
        let conv_medias = self.choisie.clone();
        let bouton_medias = div()
            .id("medias-conv")
            .size(px(28.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.ouvrir_galerie(conv_medias.clone());
                cx.notify();
            }))
            .child(icone("images", 17., th().texte_pale));
        // The header floats over the thread: a gradient veil fades out the messages passing under it.
        // Inset by one pixel and rounded like the panel: GPUI does not clip
        // children to rounded corners, the veil would keep square corners.
        // With a mood, the frost takes the color of the top of its background (and the
        // bottom one under the send bar).
        let mood = self.mood_fil();
        let givre_haut = mood.map(|m| m.haut()).unwrap_or(th().givre_fil);
        let givre_bas = mood.map(|m| m.bas()).unwrap_or(th().givre_fil);
        let givre = |a: f32| alpha(givre_haut, a);
        let r = (th().rayon_fil - 1.).max(0.);
        let haut_voile = HAUT_ENTETE + 26.;
        // Frosted glass, in three layers under the header row:
        // 1. an opaque frosted background that hides the real thread, then fades over 26 px;
        // 2. the blurred copy of the thread (color blobs), synced with scrolling,
        //    kept away from the rounded corners (GPUI only clips to rectangles);
        // 3. a frosted wash that softens the blobs and melts them into the bottom.
        const BORD: f32 = 16.;
        let decalage = self.defile.offset().y + px(MARGE_FIL - 1. - 6.);
        // EGA has neither blur nor glass: a solid black header, a rule below.
        let ega = th().ega;
        let copie_floue = (!ega).then(|| self.fil_contenu(true, cx)).flatten().map(|contenu| {
            div()
                .absolute()
                .top(px(6.))
                .left(px(BORD))
                .right(px(BORD))
                .h(px(HAUT_ENTETE - 6.))
                .overflow_hidden()
                .child(div().absolute().top(decalage).left(px(-1. - BORD)).right(px(-1. - BORD)).child(contenu))
                // The edges of the cutout melt into the opaque frost beneath:
                // no sharp edge, neither at the top nor on the sides.
                .child(div().absolute().top_0().left_0().right_0().h(px(18.)).bg(linear_gradient(
                    180.,
                    linear_color_stop(givre(1.), 0.),
                    linear_color_stop(givre(0.), 1.),
                )))
                .child(div().absolute().top_0().bottom_0().left_0().w(px(48.)).bg(linear_gradient(
                    90.,
                    linear_color_stop(givre(1.), 0.),
                    linear_color_stop(givre(0.), 1.),
                )))
                .child(div().absolute().top_0().bottom_0().right_0().w(px(48.)).bg(linear_gradient(
                    90.,
                    linear_color_stop(givre(0.), 0.),
                    linear_color_stop(givre(1.), 1.),
                )))
        });
        let entete = div()
            .absolute()
            .top(px(1.))
            .left(px(1.))
            .right(px(1.))
            .rounded_t(rayon(r))
            .when(!ega, |d| {
                d.h(px(haut_voile)).bg(linear_gradient(
                    180.,
                    linear_color_stop(givre(1.), HAUT_ENTETE / haut_voile),
                    linear_color_stop(givre(0.), 1.),
                ))
            })
            .when(ega, |d| d.h(px(HAUT_ENTETE)).bg(givre(1.)).border_b_1().border_color(th().trait_fin))
            .children(copie_floue)
            .child(
                div()
                    .absolute()
                    .top_0()
                    .left_0()
                    .right_0()
                    .bottom_0()
                    .rounded_t(rayon(r))
                    .bg(linear_gradient(
                        180.,
                        linear_color_stop(givre(0.55), 0.),
                        linear_color_stop(givre(0.), 1.),
                    )),
            )
            // The bottom of the copy melts into the opaque frost, before the gradient.
            .child(
                div()
                    .absolute()
                    .top(px(HAUT_ENTETE - 22.))
                    .left_0()
                    .right_0()
                    .h(px(22.))
                    .bg(linear_gradient(180., linear_color_stop(givre(0.), 0.), linear_color_stop(givre(1.), 1.))),
            )
            .child(
                // `occlude`: the top bar floats over the thread; a click on it must
                // not also hit the message (link, image) scrolling underneath.
                div().h(px(HAUT_ENTETE)).occlude().flex().flex_row().items_center().gap(px(12.)).px(px(20.)).when_some(
                    choisie.clone(),
                    |d, conv| {
                        let nom = self.nom_affiche(&conv);
                        let detail = if conv.large {
                            // A large space: where it lives (server, community) rather
                            // than an unknown number of participants.
                            groupes::detail_espace(&conv, service)
                        } else if conv.group {
                            format!("{} participants · {}", conv.members.len() + 1, service.nom())
                        } else {
                            let qui = conv.members.first().filter(|m| **m != nom).cloned();
                            let ecrit = self.ecrit(&conv.id).map(|_| t("Écrit…").to_string());
                            let nom_svc = nom_service_id(&conv.id);
                            match (ecrit.or_else(|| self.activite(&conv)), qui) {
                                // « Actif il y a 12 min » (active 12 min ago) first (src/presence.rs).
                                (Some(a), _) => format!("{a} · {nom_svc}"),
                                (None, Some(q)) => format!("{q} · {nom_svc}"),
                                (None, None) => nom_svc.into(),
                            }
                        };
                        // Several accounts on this service: whose conversation it is.
                        // Grok's name is already the service; the bridge's account is « Claude ».
                        let detail = if ia_autre(&conv.id).is_some() || conv.account.is_empty() { detail } else { format!("{detail} · {}", conv.account) };
                        let en_ligne = self.en_ligne(&conv);
                        // Touching the name or avatar opens the person's profile
                        // (src/personne.rs), or the group's card (src/fiche_groupe.rs).
                        let a_fiche = !conv.large;
                        let est_groupe = conv.group;
                        let id_fiche = conv.id.clone();
                        d.child(
                            div()
                                .id("entete-personne")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(12.))
                                .flex_1()
                                .min_w(px(0.))
                                .when(a_fiche, |d| {
                                    d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                        if est_groupe {
                                            this.ouvrir_fiche_groupe(&id_fiche);
                                        } else {
                                            this.ouvrir_fiche(&id_fiche);
                                        }
                                        cx.notify();
                                    }))
                                })
                                .child(
                                    div()
                                        .relative()
                                        .child(self.avatar_affiche(&conv, 38.))
                                        .when(en_ligne, |d| d.child(presence::point_presence(38., givre_haut)))
                                        .child(div().absolute().right(px(-3.)).bottom(px(-2.)).child(logo_de(&conv.id, 16.))),
                                )
                                .child(
                                    div()
                                        .flex()
                                        .flex_col()
                                        .flex_1()
                                        .min_w(px(0.))
                                        .child(
                                            div()
                                                .flex()
                                                .flex_row()
                                                .items_center()
                                                .gap(px(6.))
                                                .min_w(px(0.))
                                                .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(texte_emoji(nom, th().texte_fort, Some(FontWeight::SEMIBOLD))))
                                                // Muted (src/sourdine.rs): the crossed-out bell.
                                                .when(self.en_sourdine(&conv.id), |d| d.child(Self::icone_sourdine(14., th().texte_pale))),
                                        )
                                        .child(div().truncate().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                                ),
                        )
                        .child(boutons_appel)
                        .child(bouton_medias)
                        .child(bouton_info)
                        .child(bouton_options)
                        // RCS / SMS: only for Google Messages.
                        .when(service_de(&conv.id) == Service::GoogleMessages, |d| {
                            d.child(
                                div()
                                    .px(px(10.))
                                    .py(px(2.))
                                    .rounded(rayon(999.))
                                    .text_size(px(11.))
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .when(conv.rcs, |d| d.bg(alpha(th().accent, 0.12)).text_color(th().accent).child("RCS"))
                                    .when(!conv.rcs, |d| d.bg(alpha(th().succes, 0.12)).text_color(th().succes).child("SMS")),
                            )
                        })
                    },
                ),
            );

        // The send bar floats too, over a fade toward the bottom.
        let composeur = div()
            .absolute()
            .bottom(px(1.))
            .left(px(1.))
            .right(px(1.))
            .rounded_b(rayon(r))
            .px(px(16.))
            .pb(px(14.))
            .when(!ega, |d| {
                d.pt(px(26.)).bg(linear_gradient(
                    0.,
                    linear_color_stop(alpha(givre_bas, mesure(0.9, 1.)), 0.35),
                    linear_color_stop(alpha(givre_bas, 0.), 1.),
                ))
            })
            .when(ega, |d| d.pt(px(14.)).bg(th().givre_fil).border_t_1().border_color(th().trait_fin));
        // The continuity's box open (src/contexte.rs): the send bar's content fades
        // out, then back in; its background stays (the panel's bottom keeps its color).
        let cachee = self.saisie_cachee();
        let composeur = composeur.child(gpui::AnimationExt::with_animation(
            div().child(self.composeur(choisie.as_ref(), cx)),
            if cachee { "saisie-cachee" } else { "saisie-visible" },
            gpui::Animation::new(Duration::from_millis(260)),
            move |d, t| d.opacity(if cachee { 1. - t } else { t }),
        ));

        let fil = self.fil(cx);
        // Files dragged from the file manager: dropped on the conversation, sent.
        let depot = choisie.is_some();
        panneau(th().fil, th().rayon_fil)
            .relative()
            .when(depot, |d| {
                d.group("depot-fil").on_drop(cx.listener(|this, chemins: &gpui::ExternalPaths, _, cx| this.deposer_fichiers(chemins, cx)))
            })
            .flex_1()
            .h_full()
            // In dark mode, the thread is a black panel set with a small margin.
            .when(th().marge_fil > 0., |d| d.h_auto().m(px(th().marge_fil)))
            .overflow_hidden()
            // The mood background: its gradient, and its blurred blobs kept out
            // of the rounded corners (under the header and the send bar, opaque).
            .when_some(mood, |d, m| {
                d.bg(m.fond()).child(
                    div().absolute().top(px(th().rayon_fil)).bottom(px(th().rayon_fil)).left_0().right_0().child(m.taches(460.)),
                )
            })
            // The thread does not draw over the panel's rounded corners: it starts
            // and ends under the veils of the header and the send bar.
            .child(div().absolute().top(px(MARGE_FIL)).left_0().right_0().bottom(px(MARGE_FIL)).child(fil))
            .child(entete)
            .child(composeur)
            // In EGA, the thread is a double-line DOS dialog box (╔═╗):
            // a second inset frame on top of the content, not clickable.
            .when(ega, |d| {
                d.child(div().absolute().top(px(3.)).left(px(3.)).right(px(3.)).bottom(px(3.)).border_1().border_color(c(EGA_GRIS_CLAIR)))
            })
            .when(self.emojis_ouverts, |d| {
                d.child(div().absolute().right(px(70.)).bottom(px(HAUT_COMPOSEUR + 4.)).child(self.panneau_emojis(cx)))
            })
            .when(self.fil_cherche_ouvert && choisie.is_some(), |d| {
                d.child(div().absolute().right(px(16.)).left(px(16.)).top(px(HAUT_ENTETE - 2.)).flex().flex_row().justify_end().child(self.barre_recherche_fil(cx)))
            })
            // Toward a message opened from global search: the history is loading.
            .when(!self.fil_cherche_ouvert && self.cible.is_some() && self.fil_plus_loin, |d| {
                d.child(
                    div().absolute().left_0().right_0().top(px(HAUT_ENTETE + 4.)).flex().flex_row().justify_center().child(
                        verre(0.94, 999.)
                            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
                            .shadow(ombre_verre())
                            .px(px(14.))
                            .py(px(5.))
                            .text_size(px(13.))
                            .text_color(th().texte)
                            .child(t("Recherche plus loin…")),
                    ),
                )
            })
            // « Continuité de conversation » (src/contexte.rs, src/sujet.rs): under the
            // header; its box open, the thread veiled and the send bar faded out.
            .when_some(self.voile_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, v| d.child(v))
            .when_some(self.bouton_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, b| {
                d.child(div().absolute().right(px(16.)).top(px(HAUT_ENTETE + 8.)).child(b))
            })
            // Down to the send field: where a finished draft flies.
            .when_some(self.bande_contexte(cx).filter(|_| !self.fil_cherche_ouvert && !self.menu_conv), |d, b| {
                d.child(div().absolute().right(px(16.)).left(px(16.)).top(px(HAUT_ENTETE + 60.)).bottom(px(16.)).child(b))
            })
            .when(self.menu_conv && choisie.is_some(), |d| {
                d.child(div().absolute().right(px(16.)).top(px(HAUT_ENTETE - 4.)).child(self.menu_conversation(cx)))
            })
            .when(depot, |d| d.child(Self::voile_depot("depot-fil", th().rayon_fil)))
            .into_any_element()
    }

    /// The thread's search bar: field, counter, previous/next, close.
    fn barre_recherche_fil(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let n = self.fil_trouves.len();
        let pos = self.fil_courant.as_ref().and_then(|c| self.fil_trouves.iter().position(|x| x == c));
        // Counted from the most recent: 1 is the last message found.
        let compteur = if self.fil_plus_loin {
            t("Recherche plus loin…").to_string()
        } else if self.fil_requete.is_empty() {
            String::new()
        } else {
            format!("{} / {n}", pos.map_or(0, |i| n - i))
        };
        let plus_vieux_possible = pos.is_some_and(|i| i > 0)
            || (pos.is_none() && n > 0)
            || self.choisie.as_ref().is_some_and(|id| self.plus_anciens.get(id).copied().unwrap_or(false));
        let plus_recent_possible = pos.is_some_and(|i| i + 1 < n);
        let bouton = |id: &'static str, ic: &'static str, actif: bool| {
            div()
                .id(id)
                .flex_none()
                .size(px(28.))
                .rounded(rayon(999.))
                .flex()
                .items_center()
                .justify_center()
                .when(actif, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
                .when(!actif, |d| d.opacity(0.35))
                .child(icone(ic, 16., th().texte))
        };
        verre(0.96, 999.)
            .when(th().sombre, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .shadow(ombre_verre())
            .w(px(440.))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(4.))
            .pl(px(14.))
            .pr(px(6.))
            .py(px(3.))
            .child(icone("search", 15., th().texte_pale))
            .child(div().flex_1().min_w(px(0.)).child(Input::new(&self.fil_cherche).appearance(false)))
            .child(div().flex_none().text_size(px(12.)).text_color(if n == 0 && !self.fil_requete.is_empty() && !self.fil_plus_loin { th().danger } else { th().texte_pale }).child(compteur))
            .child(
                bouton("fil-precedent", "chevron-up", plus_vieux_possible)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Précédent (Entrée)")).build(w, cx))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.fil_aller(-1);
                        cx.notify();
                    })),
            )
            .child(
                bouton("fil-suivant", "chevron-down", plus_recent_possible)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Suivant (Maj+Entrée)")).build(w, cx))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.fil_aller(1);
                        cx.notify();
                    })),
            )
            .child(
                bouton("fil-fermer", "x", true)
                    .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Fermer (Échap)")).build(w, cx))
                    .on_click(cx.listener(|this, _, window, cx| {
                        this.fermer_recherche_fil(window, cx);
                        cx.notify();
                    })),
            )
    }

    /// The « … » menu: media, archive, delete.
    fn menu_conversation(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let Some(id) = self.choisie.clone() else { return div() };
        let svc = service_de(&id);
        // Archive: everywhere. Google and WhatsApp through their bridge; the others through
        // Jasette's archives. Only exception: a conversation that
        // Messenger or Instagram archived themselves (coming from their archive
        // folder) can only be unarchived in their app.
        // Delete: Google, Messenger and Instagram (« delete » command).
        let archivee_service = self.archives.iter().any(|c| c.id == id);
        let archivable = svc.archive_native() || !archivee_service;
        let archivee = if svc.archive_native() { archivee_service } else { self.reglages.archivee_jasette(&id) };
        let item = |cle: &'static str, ic: &'static str, texte: String, couleur: Hsla, actif: bool| {
            div()
                .id(cle)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(12.))
                .py(px(9.))
                .rounded(rayon(10.))
                .text_size(px(14.))
                .text_color(couleur)
                .when(actif, |d| d.cursor_pointer().hover(|s| s.bg(th().survol)))
                .when(!actif, |d| d.opacity(0.45))
                .child(icone(ic, 16., couleur))
                .child(texte)
        };
        let id_m = id.clone();
        let id_a = id.clone();
        let id_f = id.clone();
        let favori = self.reglages.head.contains(&id);
        let etoile = self.reglages.etoiles.contains(&id);
        let id_t = id.clone();
        let epinglee = self.reglages.epingles.contains(&id);
        let id_e = id.clone();
        // « Mettre en sourdine… » / « Réactiver les notifications » (mute / unmute; src/sourdine.rs).
        let (ic_sourdine, texte_sourdine) = self.entree_sourdine(std::slice::from_ref(&id));
        let id_sd = id.clone();
        let nom_sd = self.conv(&id).map(|c| self.nom_affiche(c)).unwrap_or_default();
        let mut menu = verre(0.96, 16.)
            .shadow(ombre_verre())
            .w(px(240.))
            .p(px(6.))
            .flex()
            .flex_col()
            .child(
                item(
                    "menu-head",
                    "layout-grid",
                    if favori { t("Retirer du Head") } else { t("Ajouter au Head") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let f = &mut this.reglages.head;
                    if favori {
                        f.retain(|x| x != &id_f);
                    } else {
                        f.push(id_f.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(
                item(
                    "menu-etoile",
                    "star",
                    if etoile { t("Retirer des favoris") } else { t("Ajouter aux favoris") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let f = &mut this.reglages.etoiles;
                    if etoile {
                        f.retain(|x| x != &id_t);
                    } else {
                        f.push(id_t.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(
                item(
                    "menu-epingle",
                    if epinglee { "pin-off" } else { "pin" },
                    if epinglee { t("Désépingler") } else { t("Épingler en haut") }.into(),
                    th().texte_fort,
                    true,
                )
                .on_click(cx.listener(move |this, _, _, cx| {
                    let e = &mut this.reglages.epingles;
                    if epinglee {
                        e.retain(|x| x != &id_e);
                    } else {
                        e.push(id_e.clone());
                    }
                    this.marques_changees();
                    this.menu_conv = false;
                    cx.notify();
                })),
            )
            .child(item("menu-sourdine", ic_sourdine, texte_sourdine.into(), th().texte_fort, true).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.basculer_sourdine(vec![id_sd.clone()], nom_sd.clone());
                    cx.notify();
                },
            )))
            // « Classer… » / « Reclasser… » (the modal of src/boite_groupes.rs),
            // as with the list's right click; not for what can't be filed.
            .children(self.conv(&id).filter(|c| !self.hors_classement(c)).map(|c| {
                let texte = if self.groupe_detecte(c).is_some() { t("Reclasser…") } else { t("Classer…") };
                let id_cl = id.clone();
                item("menu-classer", "folder-input", texte.into(), th().texte_fort, true).on_click(cx.listener(
                    move |this, _, _, cx| {
                        this.menu_conv = false;
                        this.modale_classer = Some(id_cl.clone());
                        cx.notify();
                    },
                ))
            }))
            // « Marquer comme spam » / « Ce n'est pas du spam » (src/spam.rs), just under « Classer… ».
            .child({
                let (ic, texte) = self.entree_spam(&id);
                let id_sp = id.clone();
                item("menu-spam", ic, texte.into(), th().texte_fort, true).on_click(cx.listener(move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.basculer_spam(id_sp.clone());
                    cx.notify();
                }))
            })
            .children(self.item_menu_prive(&id, cx))
            .children(self.item_menu_mood(&id, cx))
            .children(self.item_menu_quitter(&id, cx))
            .child(item("menu-rechercher", "search", t("Rechercher").into(), th().texte_fort, true).on_click(cx.listener(
                |this, _, window, cx| {
                    this.ouvrir_recherche_fil(window, cx);
                    cx.notify();
                },
            )))
            .child(item("menu-medias", "images", t("Médias").into(), th().texte_fort, true).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.menu_conv = false;
                    this.ouvrir_galerie(Some(id_m.clone()));
                    cx.notify();
                },
            )))
            .child(
                item(
                    "menu-archiver",
                    "archive",
                    if archivee { t("Désarchiver") } else { t("Archiver") }.into(),
                    th().texte_fort,
                    archivable,
                )
                .when(archivable, |d| {
                    d.on_click(cx.listener(move |this, _, _, cx| {
                        this.menu_conv = false;
                        // Right away on screen; the phone (or the server) will confirm.
                        this.archiver(id_a.clone(), !archivee);
                        cx.notify();
                    }))
                }),
            );
        let note = (!archivable).then(|| t("Archivée par le service : désarchive-la dans son app."));
        if let Some(note) = note {
            menu = menu.child(div().px(px(12.)).py(px(6.)).text_size(px(12.)).text_color(th().texte_pale).child(note));
        }
        // « Supprimer »: into Jasette's trash (src/poubelle.rs, Réglages > Poubelle),
        // never deleted at the service.
        let id_s = id.clone();
        menu.child(div().h(px(1.)).mx(px(8.)).my(px(4.)).bg(th().survol)).child(
            item("menu-supprimer", "trash", t("Supprimer la conversation").into(), th().danger, true).on_click(cx.listener(move |this, _, _, cx| {
                this.menu_conv = false;
                this.effacer_conv(&id_s);
                cx.notify();
            })),
        )
    }

    // ---- Drawing: the settings ----

    /// Appearance: the choice of the Head grid, one tile per grid, with
    /// its preview (one dot per avatar, at the list's scale).
    /// The points added to the conversation list's text (« plus grosse », larger).
    fn plus_liste(&self) -> f32 {
        if self.reglages.liste_grosse { 1.5 } else { 0. }
    }

    /// A notched track (the text size dimmer, the older
    /// conversations slider): a line, one dot per notch, a knob
    /// on the `choisi` notch. A click, or dragging the knob: each notch
    /// hovered with the left button down becomes the value (`poser`: true if
    /// it changed).
    fn piste_crans(
        id: &'static str,
        n: usize,
        choisi: usize,
        poser: fn(&mut Self, usize) -> bool,
        cx: &mut Context<Self>,
    ) -> Div {
        let mut piste = div().flex_1().flex().flex_row().h(px(32.));
        for i in 0..n {
            let rempli = i <= choisi;
            let couleur = if rempli { th().accent } else { th().trait_fin };
            // Each notch: half a line on each side (nothing past the ends).
            let gauche = if i == 0 { hsla(0., 0., 0., 0.) } else { couleur };
            let droite = if i + 1 == n { hsla(0., 0., 0., 0.) } else if i < choisi { th().accent } else { th().trait_fin };
            piste = piste.child(
                div()
                    .id((id, i))
                    .flex_1()
                    .h_full()
                    .relative()
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        if poser(this, i) {
                            cx.notify();
                        }
                    }))
                    .on_mouse_move(cx.listener(move |this, ev: &gpui::MouseMoveEvent, _, cx| {
                        if ev.pressed_button == Some(MouseButton::Left) && poser(this, i) {
                            cx.notify();
                        }
                    }))
                    .child(div().absolute().left_0().w(gpui::relative(0.5)).top(px(14.)).h(px(4.)).bg(gauche))
                    .child(div().absolute().right_0().w(gpui::relative(0.5)).top(px(14.)).h(px(4.)).bg(droite))
                    .child(if i == choisi {
                        div()
                            .size(px(20.))
                            .rounded(rayon(999.))
                            .bg(th().accent)
                            .border_2()
                            .border_color(blanc(1.))
                            .shadow(ombre_flottante())
                    } else {
                        div().size(px(8.)).rounded(rayon(999.)).bg(couleur)
                    }),
            );
        }
        piste
    }

    /// The « Cacher les conversations plus anciennes de la boîte de
    /// réception » slider: the value right of the title, the notched track below.
    fn choix_cacher_apres(&self, cx: &mut Context<Self>) -> Div {
        let jours = self.reglages.cacher_apres_jours;
        // A value off the notches (coming from elsewhere): the closest notch.
        let choisi = CACHER_APRES_JOURS
            .iter()
            .enumerate()
            .min_by_key(|(_, j)| j.abs_diff(jours))
            .map(|(i, _)| i)
            .unwrap_or(0);
        let piste = Self::piste_crans("cacher-apres", CACHER_APRES_JOURS.len(), choisi, |this, i| {
            let j = CACHER_APRES_JOURS[i];
            if this.reglages.cacher_apres_jours == j {
                return false;
            }
            this.reglages.cacher_apres_jours = j;
            // A mark: kept, and shared by the Jasette server if there is one.
            this.marques_changees();
            true
        }, cx);
        div()
            .flex()
            .flex_col()
            .gap(px(6.))
            .px(px(16.))
            .pt(px(13.))
            .pb(px(8.))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_start()
                    .gap(px(14.))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(
                                div()
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(th().texte_fort)
                                    .child(t("Cacher les conversations plus anciennes de la boîte de réception")),
                            )
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(
                                "Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours.",
                            ))),
                    )
                    .child(
                        div()
                            .flex_none()
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(if jours > 0 { th().accent } else { th().texte_pale })
                            .child(nom_cacher_apres(CACHER_APRES_JOURS[choisi])),
                    ),
            )
            .child(piste)
    }

    /// The dimmer for message text size, with a live preview.
    fn choix_taille_messages(&self, cx: &mut Context<Self>) -> Div {
        let actuelle = self.reglages.taille_messages;
        let choisi = TAILLES_MESSAGES
            .iter()
            .enumerate()
            .min_by(|a, b| (a.1 - actuelle).abs().total_cmp(&(b.1 - actuelle).abs()))
            .map(|(i, _)| i)
            .unwrap_or(2);
        let piste = Self::piste_crans("taille-msg", TAILLES_MESSAGES.len(), choisi, |this, i| {
            let e = TAILLES_MESSAGES[i];
            if this.reglages.taille_messages == e {
                return false;
            }
            this.reglages.taille_messages = e;
            this.reglages.garder();
            true
        }, cx);
        let curseur = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .child(div().text_size(px(12.)).text_color(th().texte_pale).child("A"))
            .child(piste)
            .child(div().text_size(px(20.)).text_color(th().texte_pale).child("A"));
        // The preview: one received bubble, one sent, at the chosen size.
        let bulle = |texte: &'static str, moi: bool| {
            let d = div()
                .max_w(px(360.))
                .px(px(mesure(14., 12.)))
                .py(px(mesure(8., 7.)))
                .rounded(rayon(mesure(20., 18.)))
                .border_1()
                .text_size(gpui::rems(actuelle))
                .child(t(texte));
            if moi {
                d.border_color(hsla(0., 0., 0., 0.)).bg(degrade_accent()).text_color(blanc(1.))
            } else {
                d.bg(th().surface).border_color(th().surface_bord).text_color(th().texte_fort)
            }
        };
        let apercu = div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .p(px(14.))
            .rounded(rayon(14.))
            .bg(th().fil)
            .child(div().flex().flex_row().child(bulle("On se voit au chalet vendredi ?", false)))
            .child(div().flex().flex_row().justify_end().child(bulle("Oui ! J'apporte les guimauves.", true)));
        // The « Liste des conversations plus grosse » checkbox, just under the dimmer.
        let coche = self.reglages.liste_grosse;
        let case = div()
            .id("liste-grosse")
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .cursor_pointer()
            .on_click(cx.listener(|this, _, _, cx| {
                this.reglages.liste_grosse = !this.reglages.liste_grosse;
                this.reglages.garder();
                cx.notify();
            }))
            .child(
                div()
                    .size(px(20.))
                    .flex_none()
                    .rounded(rayon(5.))
                    .border_2()
                    .border_color(if coche { th().accent } else { th().texte_pale })
                    .when(coche, |d| d.bg(th().accent))
                    .flex()
                    .items_center()
                    .justify_center()
                    .when(coche, |d| d.child(icone("check", 14., blanc(1.)))),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .child(div().text_color(th().texte_fort).child(t("Liste des conversations plus grosse")))
                    .child(
                        div()
                            .text_size(px(12.))
                            .text_color(th().texte_pale)
                            .child(t("Noms, aperçus, heures et titres des Head un peu plus gros.")),
                    ),
            );
        div()
            .flex()
            .flex_col()
            .gap(px(14.))
            .p(px(14.))
            .child(curseur)
            .child(case)
            .child(apercu)
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte_pale)
                    .child(format!("{} {} %", t("Texte des messages :"), (actuelle * 100.).round())),
            )
    }

    fn choix_grille_head(&self, cx: &mut Context<Self>) -> Div {
        let mut tuiles = div().flex().flex_row().flex_wrap().gap(px(8.));
        for (i, cols) in COLONNES_HEAD.into_iter().enumerate() {
            let choisie = self.reglages.colonnes_head() == cols;
            // The preview: three rows of dots, at the list's scale (brought down to 76 px).
            let rangees = 3;
            let m = MesuresHead::pour(cols);
            let echelle = 76. / HEAD_LARGEUR;
            let cellule = (m.cellule_w * echelle).max(4.);
            let point = (m.avatar * echelle).max(3.).round();
            let mut apercu = div().flex().flex_col().gap(px(3.));
            for _ in 0..rangees {
                let mut rangee = div().flex().flex_row();
                for _ in 0..cols {
                    rangee = rangee.child(
                        div()
                            .w(px(cellule))
                            .flex()
                            .justify_center()
                            .child(div().size(px(point)).rounded(rayon(999.)).bg(alpha(th().accent, 0.85))),
                    );
                }
                apercu = apercu.child(rangee);
            }
            let titre = format!("{cols} {}", t("colonnes"));
            let detail = format!("{} px", m.avatar.round());
            let v = cols.to_string();
            tuiles = tuiles.child(
                div()
                    .id(("grille-head", i))
                    .w(px(104.))
                    .flex()
                    .flex_col()
                    .items_center()
                    .gap(px(6.))
                    .p(px(8.))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .border_2()
                    .border_color(if choisie { th().accent } else { hsla(0., 0., 0., 0.) })
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.reglages.head_grille = v.clone();
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(
                        div()
                            .w(px(84.))
                            .h(px(52.))
                            .rounded(rayon(8.))
                            .border_1()
                            .border_color(th().trait_fin)
                            .bg(th().liste)
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(apercu),
                    )
                    .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).whitespace_nowrap().child(titre))
                    .child(div().text_size(px(11.)).text_color(th().texte_pale).whitespace_nowrap().child(detail)),
            );
        }
        div()
            .flex()
            .flex_col()
            .gap(px(10.))
            .p(px(14.))
            .child(tuiles)
            .child(
                div()
                    .text_size(px(12.))
                    .text_color(th().texte_pale)
                    .child(t("Tous les Head sont montrés : la grille prend autant de rangées qu'il faut.")),
            )
    }

    fn reglages_vue(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let section = self.section.unwrap_or(Section::Comptes);
        let item = |id: &'static str, s: Section, nom: &'static str, ic: &'static str, couleur: u32, compte: Option<usize>| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(10.))
                .py(px(9.))
                .rounded(rayon(14.))
                .cursor_pointer()
                .when(section == s, |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
                .when(section != s, |d| d.hover(|st| st.bg(ton(blanc(0.5), th().survol))))
                .child(
                    div()
                        .size(px(30.))
                        .rounded(rayon(9.))
                        .bg(if th().ega { ega_fond(c(couleur)) } else { c(couleur) })
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(icone(ic, 17., blanc(1.))),
                )
                .child(div().flex_1().text_color(th().texte_fort).child(nom))
                .when_some(compte, |d, n| {
                    d.child(
                        div()
                            .px(px(8.))
                            .rounded(rayon(999.))
                            .bg(ton(blanc(0.7), c(0x48484a)))
                            .text_size(px(12.))
                            .text_color(th().texte)
                            .child(n.to_string()),
                    )
                })
        };
        let comptes_actifs = usize::from(self.etat.associe())
            + SERVICES_META.into_iter().filter(|s| self.meta(*s).connecte()).map(|s| self.comptes_de(s).len().max(1)).sum::<usize>();
        let gauche = panneau(th().liste, th().rayon_liste)
            .w(px(300.))
            .flex_none()
            .h_full()
            .flex()
            .flex_col()
            .gap(px(4.))
            .p(px(14.))
            .child(
                div()
                    .px(px(8.))
                    .pt(px(4.))
                    .pb(px(10.))
                    .text_size(px(mesure(22., 18.)))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .child(t("Réglages")),
            )
            .child(
                div()
                    .id("moi-entete")
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(10.))
                    .py(px(8.))
                    .mb(px(6.))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .when(section == Section::Moi, |d| d.bg(ton(blanc(0.85), th().choisi)).shadow(ombre_flottante()))
                    .when(section != Section::Moi, |d| d.hover(|st| st.bg(ton(blanc(0.5), th().survol))))
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.section = Some(Section::Moi);
                        cx.notify();
                    }))
                    .child(
                        div()
                            .id("moi-avatar")
                            .relative()
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.85))
                            .on_click(cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.section = Some(Section::Moi);
                                this.menu_avatar = true;
                                cx.notify();
                            }))
                            .child(self.mon_avatar("J", 40.))
                            .child(
                                div()
                                    .absolute()
                                    .right(px(-3.))
                                    .bottom(px(-3.))
                                    .size(px(18.))
                                    .rounded(rayon(18.))
                                    .bg(ton(blanc(1.), c(0x3a3a3c)))
                                    .border_1()
                                    .border_color(ton(rgba(0x0000001a).into(), th().liste))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .child(icone("pencil", 10., th().texte)),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .min_w(px(0.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Moi")))
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(12.))
                                    .text_color(th().texte_pale)
                                    .child(
                                        // My current note (« Quoi de neuf ? »), otherwise the account.
                                        self.note_actuelle()
                                            .map(|n| n.text.clone())
                                            .or_else(|| self.reglages.email.clone())
                                            .unwrap_or_else(|| t("Compte local").into()),
                                    ),
                            ),
                    ),
            )
            .child(
                item("s-comptes", Section::Comptes, t("Comptes"), "at-sign", ACCENT_2, Some(comptes_actifs)).on_click(
                    cx.listener(|this, _, _, cx| {
                        // « Comptes » always shows the list of connected accounts,
                        // even if the add screen was left open.
                        this.section = Some(Section::Comptes);
                        this.ajout_compte = false;
                        this.ajout_service = None;
                        cx.notify();
                    }),
                ),
            )
            .child(item("s-notifs", Section::Notifications, t("Notifications"), "bell", SUCCES, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::Notifications);
                    cx.notify();
                }),
            ))
            .child(item("s-sons", Section::Sons, t("Sons"), "volume-2", 0xf59e0b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Sons);
                    cx.notify();
                },
            )))
            .child(item("s-qdn", Section::QuoiDeNeuf, notes::tr("Quoi de neuf", "What's up"), "message-circle", 0x14b8a6, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::QuoiDeNeuf);
                    cx.notify();
                }),
            ))
            .child(item("s-apparence", Section::Apparence, t("Apparence"), "palette", ROSE, None).on_click(
                cx.listener(|this, _, _, cx| {
                    this.section = Some(Section::Apparence);
                    cx.notify();
                }),
            ))
            .child(item("s-serveur", Section::Serveur, t("Serveur Jasette"), "server", 0x8b5cf6, None).on_click(cx.listener(
                |this, _, window, cx| {
                    this.section = Some(Section::Serveur);
                    if this.reglages.mode_serveur == "serveur" {
                        this.lister_appareils(cx);
                        this.lire_funnel(cx);
                    }
                    if !this.reglages.mode_serveur.is_empty() {
                        this.action_mcp("etat", None, cx);
                        this.action_contexte("etat", window, cx);
                    }
                    cx.notify();
                },
            )))
            .child(item("s-prive", Section::Prive, t("Liste privée"), "lock", 0xf59e0b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Prive);
                    cx.notify();
                },
            )))
            .child(item("s-spam", Section::Spam, t("Spam"), "shield-alert", 0xef4444, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Spam);
                    this.spam.confirmer = None;
                    this.spam.vider = false;
                    cx.notify();
                },
            )))
            .child(item("s-poubelle", Section::Poubelle, ouverts::tr("Poubelle", "Trash"), "trash", 0x64748b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Poubelle);
                    this.poubelle_vider = false;
                    cx.notify();
                },
            )))
            .child(item("s-langue", Section::Langue, t("Langue"), "languages", 0x0ea5e9, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::Langue);
                    cx.notify();
                },
            )))
            .child(item("s-apropos", Section::APropos, t("À propos"), "info", 0x64748b, None).on_click(cx.listener(
                |this, _, _, cx| {
                    this.section = Some(Section::APropos);
                    cx.notify();
                },
            )));

        let contenu: AnyElement = match section {
            // The Google login screen only if Google is not connected;
            // otherwise « Ajouter un compte » shows the list of other services.
            // WhatsApp, Signal and X: their pairing screen, first.
            Section::Comptes if self.ajout_service.is_some() => self.ecran_ajout_service(cx),
            // Only when adding was requested: a Google login left
            // open in the background must not replace the account list.
            Section::Comptes if self.ajout_compte && !self.etat.associe() => {
                self.ecran_connexion(cx).into_any_element()
            }
            Section::Comptes if self.ajout_compte => self.ecran_choix_service(cx),
            Section::Comptes => self.comptes(cx).into_any_element(),
            Section::Serveur => self.serveur_vue(cx),
            Section::Prive => self.reglages_prive(cx),
            Section::Spam => self.reglages_spam(cx),
            Section::Poubelle => self.reglages_poubelle(cx),
            Section::Sons => self.reglages_sons(cx),
            Section::Moi => self.moi_vue(cx),
            Section::QuoiDeNeuf => self.reglages_quoi_de_neuf(cx),
            Section::Notifications => carte_section("Notifications")
                .child(
                    groupe()
                        .child(ligne_interrupteur(
                            "n-bureau",
                            t("Notifications de bureau"),
                            t("Une bulle quand un message arrive et que Jasette n'est pas au premier plan."),
                            self.reglages.notifications,
                            cx.listener(|this, _, _, cx| {
                                this.reglages.notifications = !this.reglages.notifications;
                                this.reglages.garder();
                                cx.notify();
                            }),
                        ))
                        .child(separateur())
                        .child(ligne_interrupteur(
                            "n-apercu",
                            t("Aperçu du message"),
                            t("Montrer le texte du message dans la notification."),
                            self.reglages.apercu,
                            cx.listener(|this, _, _, cx| {
                                this.reglages.apercu = !this.reglages.apercu;
                                this.reglages.garder();
                                cx.notify();
                            }),
                        )),
                )
                .child(div().h(px(14.)))
                .child(
                    groupe().child(ligne_interrupteur(
                        "n-demarrage",
                        t("Ouvrir avec l'ordinateur"),
                        t("Jasette s'ouvre toute seule à l'ouverture de session : les messages arrivent dès le départ."),
                        demarrage_auto(),
                        cx.listener(|this, _, _, cx| {
                            if let Err(e) = regler_demarrage_auto(!demarrage_auto()) {
                                this.erreur = Some(e);
                            }
                            cx.notify();
                        }),
                    )),
                )
                .into_any_element(),
            Section::Apparence => {
                // The rows of a rounded group: GPUI does not clip children
                // to corners, so the hover background itself takes the group's corners
                // (minus its border) at the top for the first, at the bottom for the last.
                let r = mesure(17., 12.);
                let choix = |id: &'static str, choix: Theme, titre: &'static str, detail: &'static str, apercu: Div| {
                    let teinte_id = teinte().id;
                    div()
                        .id(id)
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(14.))
                        .p(px(14.))
                        .cursor_pointer()
                        .when(choix == Theme::Sombre, |d| d.rounded_t(rayon(r)))
                        .when(choix == Theme::Sirene, |d| d.rounded_b(rayon(r)))
                        .hover(|s| s.bg(if th().ega { th().survol } else { ton(blanc(0.5), c(0x2a2a2c)) }))
                        .child(apercu.flex_none().size(px(54.)).rounded(rayon(14.)).border_1())
                        .child(
                            div()
                                .flex_1()
                                .flex()
                                .flex_col()
                                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre))
                                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                        )
                        .when(theme() == choix, |d| d.child(icone("check", 20., th().accent)))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.reglages.theme = choix.id().into();
                            this.reglages.garder();
                            appliquer_theme(choix, teinte_id, cx);
                            cx.refresh_windows();
                            cx.notify();
                        }))
                };
                // The EGA preview: a small DOS window, blue bar, lines of text.
                let ligne_ega = |w: f32, couleur: u32| div().h(px(3.)).w(px(w)).bg(c(couleur));
                let apercu_ega = div()
                    .bg(c(EGA_NOIR))
                    .border_color(c(EGA_GRIS_CLAIR))
                    .flex()
                    .flex_col()
                    .gap(px(4.))
                    // The blue title bar inset from the corners: GPUI does not clip
                    // children, a full-width bar would spill past the rounding.
                    .child(div().mt(px(7.)).mx(px(7.)).h(px(6.)).rounded(px(1.)).bg(c(EGA_BLEU)))
                    .child(div().flex().flex_col().gap(px(4.)).px(px(7.))
                        .child(ligne_ega(28., EGA_JAUNE))
                        .child(ligne_ega(38., EGA_GRIS_CLAIR))
                        .child(ligne_ega(22., EGA_CYAN_VIF))
                        .child(ligne_ega(32., EGA_MAGENTA_VIF)));
                // The glass tints: one round swatch per tint, the chosen one circled.
                let verre_actif = theme() == Theme::Verre;
                let mut pastilles = div().flex().flex_row().flex_wrap().gap(px(10.));
                for (i, t) in TEINTES.iter().enumerate() {
                    let choisie = verre_actif && teinte().id == t.id;
                    let id = t.id;
                    pastilles = pastilles.child(
                        div()
                            .id(("teinte", i))
                            .size(px(38.))
                            .rounded(rayon(999.))
                            .border_2()
                            .border_color(if choisie { c(t.accent) } else { hsla(0., 0., 0., 0.) })
                            .flex()
                            .items_center()
                            .justify_center()
                            .when(verre_actif, |d| {
                                d.cursor_pointer().on_click(cx.listener(move |this, _, _, cx| {
                                    this.reglages.teinte = id.into();
                                    this.reglages.garder();
                                    appliquer_theme(Theme::Verre, id, cx);
                                    cx.refresh_windows();
                                    cx.notify();
                                }))
                            })
                            .child(
                                div()
                                    .size(px(28.))
                                    .rounded(rayon(999.))
                                    .border_1()
                                    .border_color(ton(blanc(0.9), c(0x48484a)))
                                    .bg(linear_gradient(
                                        135.,
                                        linear_color_stop(hsla(t.angle / 360., 0.75, 0.86, 1.), 0.),
                                        linear_color_stop(c(t.accent), 1.),
                                    )),
                            ),
                    );
                }
                carte_section(t("Apparence"))
                    .child(
                        groupe()
                            .child(choix(
                                "t-sombre",
                                Theme::Sombre,
                                t("Sombre"),
                                t("Aplats gris et fil noir, bulles plates."),
                                div()
                                    .bg(linear_gradient(
                                        90.,
                                        linear_color_stop(c(0x252527), 0.5),
                                        linear_color_stop(c(0x000000), 0.5),
                                    ))
                                    .border_color(ton(blanc(0.9), c(0x48484a))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-verre",
                                Theme::Verre,
                                t("Verre"),
                                t("Verre clair sur halos pastel."),
                                div()
                                    .bg(linear_gradient(
                                        135.,
                                        linear_color_stop(ca(teinte().accent, 0.5), 0.),
                                        linear_color_stop(ca(teinte().halo, 0.6), 1.),
                                    ))
                                    .border_color(ton(blanc(0.9), c(0x48484a))),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-ega",
                                Theme::Ega,
                                t("EGA"),
                                t("Seize couleurs et police IBM, comme un PC de 1984."),
                                apercu_ega,
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-live",
                                Theme::Live,
                                "Live",
                                t("Bleu ciel brillant, photos au cadre vert, style messagerie rétro."),
                                retro::apercu_live(),
                            ))
                            .child(separateur())
                            .child(choix(
                                "t-sirene",
                                Theme::Sirene,
                                "Sirène",
                                t("Gris rétro, reliefs biseautés, barre de titre verte, coins carrés."),
                                retro::apercu_sirene(),
                            )),
                    )
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Grille du Head")),
                    )
                    .child(groupe().child(self.choix_grille_head(cx)))
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Grosseur du texte des messages")),
                    )
                    .child(groupe().child(self.choix_taille_messages(cx)))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-heures",
                        t("Afficher l'heure de chaque message"),
                        t("Le jour et l'heure sous chaque message. Le bouton (i) d'une conversation les bascule."),
                        self.reglages.heures_messages,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.heures_messages = !this.reglages.heures_messages;
                            this.reglages.garder();
                            this.details_heures = this.reglages.heures_messages;
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(
                        groupe()
                            .child(ligne_interrupteur(
                                "a-pastille-canaux",
                                t("Pastille sur l'onglet Canaux"),
                                t("Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux."),
                                self.reglages.pastille_canaux,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.pastille_canaux = !this.reglages.pastille_canaux;
                                    this.reglages.garder();
                                    cx.notify();
                                }),
                            ))
                            .child(separateur())
                            .child(ligne_interrupteur(
                                "a-pastille-archives",
                                t("Pastille sur l'onglet Archives"),
                                t("Le nombre de conversations archivées non lues sur l'onglet Archives."),
                                self.reglages.pastille_archives,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.pastille_archives = !this.reglages.pastille_archives;
                                    this.reglages.garder();
                                    cx.notify();
                                }),
                            )),
                    )
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-garder-archives",
                        t("Garder les conversations archivées hors de la boîte de réception"),
                        t("Un nouveau message ne les ramène plus dans la boîte de réception."),
                        self.reglages.garder_archives,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.garder_archives = !this.reglages.garder_archives;
                            // A mark: kept, and shared by the Jasette server if there is one.
                            this.marques_changees();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(groupe().child(self.choix_cacher_apres(cx)))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-presence",
                        t("Afficher qui est en ligne et qui écrit"),
                        t("Point vert sur les contacts actifs et « … » quand on vous écrit."),
                        self.reglages.presence_en_ligne,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.presence_en_ligne = !this.reglages.presence_en_ligne;
                            // A mark: kept, and shared by the Jasette server if there is one.
                            this.marques_changees();
                            this.presence_reglee();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(groupe().child(ligne_interrupteur(
                        "a-apercus-liens",
                        t("Aperçus des liens"),
                        t("Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés."),
                        self.reglages.apercus_liens,
                        cx.listener(|this, _, _, cx| {
                            this.reglages.apercus_liens = !this.reglages.apercus_liens;
                            this.reglages.garder();
                            cx.notify();
                        }),
                    )))
                    .child(div().h(px(14.)))
                    .child(
                        groupe()
                            .child(ligne_interrupteur(
                                "a-photos-contacts",
                                t("Utiliser les photos de mes contacts"),
                                t("La photo d'un contact du téléphone remplace celle de Google Messages, par le numéro."),
                                self.reglages.photos_contacts,
                                cx.listener(|this, _, _, cx| {
                                    this.reglages.photos_contacts = !this.reglages.photos_contacts;
                                    this.reglages.garder();
                                    // Re-enabled: requested again right away.
                                    this.contacts_demandes = None;
                                    cx.notify();
                                }),
                            ))
                            .child(separateur())
                            .child(
                                div().when(!self.reglages.photos_contacts, |d| d.opacity(0.45)).child(ligne_interrupteur(
                                    "a-photos-meta",
                                    t("Aussi pour les autres services (par le nom)"),
                                    t("Seulement quand un seul contact porte exactement le nom de la conversation."),
                                    self.reglages.photos_contacts && self.reglages.photos_contacts_meta,
                                    cx.listener(|this, _, _, cx| {
                                        if this.reglages.photos_contacts {
                                            this.reglages.photos_contacts_meta = !this.reglages.photos_contacts_meta;
                                            this.reglages.garder();
                                            cx.notify();
                                        }
                                    }),
                                )),
                            ),
                    )
                    .child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(if verre_actif {
                                format!("Teinte du verre · {}", teinte().nom)
                            } else {
                                t("Teinte du verre").to_string()
                            }),
                    )
                    .child(
                        groupe().child(
                            div()
                                .flex()
                                .flex_col()
                                .gap(px(10.))
                                .p(px(14.))
                                .child(pastilles.when(!verre_actif, |d| d.opacity(0.35)))
                                .when(!verre_actif, |d| {
                                    d.child(
                                        div()
                                            .text_size(px(12.))
                                            .text_color(th().texte_pale)
                                            .child(t("Choisissez le thème Verre pour changer de teinte.")),
                                    )
                                }),
                        ),
                    )
                    // Flatpak, snap: the icon comes from the package (no switch).
                    .when(!paquet_confine(), |d| d.child(
                        div()
                            .pt(px(22.))
                            .pb(px(12.))
                            .text_size(px(15.))
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(th().texte)
                            .child(t("Icône de l'app")),
                    )
                    .child(groupe().child({
                        let blanche = self.reglages.icone == "blanche";
                        let tuile = |id: &'static str, nom: &'static str, choisie: bool, image: Arc<gpui::Image>, valeur: &'static str| {
                            div()
                                .id(id)
                                .flex()
                                .flex_col()
                                .items_center()
                                .gap(px(8.))
                                .p(px(10.))
                                .rounded(rayon(14.))
                                .cursor_pointer()
                                .border_2()
                                .border_color(if choisie { th().accent } else { hsla(0., 0., 0., 0.) })
                                .hover(|s| s.bg(th().survol))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.reglages.icone = valeur.into();
                                    this.reglages.garder();
                                    if let Err(e) = installer_icone(valeur == "blanche") {
                                        this.erreur = Some(e);
                                    }
                                    cx.notify();
                                }))
                                .child(img(image).size(px(64.)))
                                .child(div().text_size(px(13.)).text_color(th().texte).child(t(nom)))
                        };
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(12.))
                            .p(px(14.))
                            .child(tuile("icone-sombre", "Sombre", !blanche, icone_variante(false, 128), "sombre"))
                            .child(tuile("icone-blanche", "Blanche", blanche, icone_variante(true, 128), "blanche"))
                    })))
                    .into_any_element()
            }
            Section::Langue => {
                let mut g = groupe();
                for (i, (code, nom)) in [("fr", "Français"), ("en", "English")].into_iter().enumerate() {
                    let actif = if code == "en" { anglais() } else { !anglais() };
                    if i > 0 {
                        g = g.child(separateur());
                    }
                    g = g.child(
                        div()
                            .id(code)
                            .flex()
                            .flex_row()
                            .items_center()
                            .px(px(16.))
                            .py(px(12.))
                            .cursor_pointer()
                            .when(i == 0, |d| d.rounded_t(rayon(15.)))
                            .when(i == 1, |d| d.rounded_b(rayon(15.)))
                            .hover(|s| s.bg(th().survol))
                            .on_click(cx.listener(move |this, _, _, cx| {
                                this.reglages.langue = code.to_string();
                                this.reglages.garder();
                                ANGLAIS.store(code == "en", std::sync::atomic::Ordering::Relaxed);
                                cx.refresh_windows();
                            }))
                            .child(div().flex_1().text_color(th().texte_fort).child(nom))
                            .when(actif, |d| d.child(icone("check", 16., th().accent))),
                    );
                }
                carte_section("Langue").child(g).into_any_element()
            }
            Section::APropos => carte_section("À propos")
                .child(self.apropos_maj(cx))
                .child(
                    groupe()
                        .child(ligne_info("Créé par", "Jonathan Guernon".into()))
                        .child(separateur())
                                                .child(ligne_info("Google Messages", "libgm (mautrix-gmessages)".into()))
                        .child(separateur())
                        .child(ligne_info("Messenger", "messagix (mautrix-meta)".into()))
                        .child(separateur())
                        .children(self.services_presents().into_iter().filter(|s| s.facultatif()).flat_map(|svc| {
                            let (nom, bibli) = match svc {
                                Service::Threads => ("Threads", t("Requêtes web de threads.com, dgw (mautrix-meta)")),
                                Service::WhatsApp => ("WhatsApp", "whatsmeow (mautrix-whatsapp)"),
                                Service::Signal => ("Signal", "signalmeow (mautrix-signal)"),
                                Service::Telegram => ("Telegram", "gotd/td"),
                                Service::Bluesky => ("Bluesky", "XRPC (AT Protocol)"),
                                Service::Discord => ("Discord", "mautrix-discord"),
                                Service::Reddit => ("Reddit", "mautrix-go (Matrix)"),
                                Service::TikTok => ("TikTok", t("messagerie du site de TikTok (expérimental)")),
                                Service::LinkedIn => ("LinkedIn", "linkedingo (mautrix-linkedin)"),
                                Service::Snapchat => ("Snapchat", "snapcap-native (MIT), Node.js"),
                                Service::IMessage => ("iMessage", "Messages (macOS)"),
                                Service::Slack => ("Slack", t("API web de Slack (comme app.slack.com)")),
                                Service::GroupMe => ("GroupMe", t("API publique GroupMe v3, Faye")),
                                Service::Irc => ("IRC", "ergochat/irc-go"),
                                Service::Matrix => ("Matrix", "mautrix-go (goolm)"),
                                Service::Mastodon => ("Mastodon", t("API REST de Mastodon")),
                                Service::Xmpp => ("XMPP", "mellium.im/xmpp"),
                                Service::Zulip => ("Zulip", t("API REST de Zulip")),
                                _ => ("X", "twittermeow (mautrix-twitter)"),
                            };
                            [ligne_info(nom, bibli.into()).into_any_element(), separateur().into_any_element()]
                        }))
                        .child(ligne_info("Interface", "GPUI · gpui-component".into()))
                        .child(separateur())
                        .child(ligne_info(t("Données"), dossier_donnees().display().to_string()))
                        .child(separateur())
                        .child(ligne_info(t("Médias"), dossier_medias().display().to_string())),
                )
                .into_any_element(),
        };

        div()
            .flex()
            .flex_row()
            .flex_1()
            .min_w(px(0.))
            .h_full()
            .gap(px(th().ecart))
            .when(th().sombre, |d| d.bg(th().liste))
            .child(gauche)
            .child(
                panneau(th().fil, th().rayon_fil)
                    .flex_1()
                    .min_w(px(0.))
                    .h_full()
                    .when(th().marge_fil > 0., |d| d.h_auto().m(px(th().marge_fil)))
                    .overflow_hidden()
                    // Long sections (Appearance…) scroll.
                    .child(div().id("reglages-defil").size_full().overflow_y_scroll().child(contenu)),
            )
    }

    fn comptes(&self, cx: &mut Context<Self>) -> AnyElement {
        // Through a Jasette server: services are managed on the server.
        if self.reglages.mode_serveur == "client" {
            let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
            // Each service's state, one line each (under « Détails »).
            let etats = std::iter::once(Service::GoogleMessages).chain(self.services_presents()).map(|s| {
                let e = self.etat_de(s);
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .child(div().size(px(7.)).rounded(rayon(7.)).bg(c(e.couleur())))
                    .child(format!("{}{} {}", s.court(), if anglais() { ":" } else { " :" }, t(e.texte())))
            });
            // Services other than Google connect from here, through the server:
            // commands go through it, QR codes come back through its replay, and
            // login windows (Messenger, Instagram, X) open here.
            let mut lignes = groupe();
            for (i, svc) in self.services_presents().into_iter().enumerate() {
                if i > 0 {
                    lignes = lignes.child(separateur());
                }
                lignes = lignes.child(self.ligne_compte_meta(svc, cx));
            }
            // Instead of each service's state: one line if all is
            // well, otherwise one per service in trouble (see `resume`).
            let ligne = |id: SharedString, nom_icone: &str, texte: String, couleur: Hsla| {
                div()
                    .id(id)
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(couleur)
                    .child(icone(nom_icone, 14., couleur))
                    .child(texte)
            };
            // A hosted server (src/heberge.rs): no screen of its own, so its
            // services always connect from here, their rows shown.
            let heberge = self.sur_heberge();
            let aucun_service = !self.services_presents().into_iter().any(|s| s != Service::Claude && self.meta(s).deja_connu(s));
            let mut resume = div().flex().flex_col().gap(px(3.)).pt(px(2.));
            match self.resume() {
                Resume::Injoignable => {
                    resume = resume.child(ligne("res-injoignable".into(), "triangle-alert", t("Serveur Jasette injoignable").into(), th().danger));
                }
                // A new hosted server: nothing connected yet, not « all is well ».
                Resume::ToutVaBien if heberge && aucun_service => {
                    resume = resume.child(ligne(
                        "res-aucun".into(),
                        "arrow-down",
                        if anglais() { "No service connected yet: connect them below." } else { "Aucun service connecté pour l'instant : connectez-les ci-dessous." }.into(),
                        th().accent,
                    ));
                }
                Resume::ToutVaBien => {
                    resume = resume.child(ligne("res-ok".into(), "check", t("Tous vos services sont en ligne.").into(), th().succes));
                }
                Resume::Verification => {
                    resume = resume.child(ligne("res-verif".into(), "ellipsis", t("Vérification de vos services…").into(), th().texte_pale));
                }
                Resume::Soucis(soucis) => {
                    for (svc, souci) in soucis {
                        let mut l = ligne(
                            SharedString::from(format!("res-{}", svc.cle())),
                            "triangle-alert",
                            souci.texte(svc),
                            souci.couleur(),
                        );
                        // A service to reconnect: a click opens its login
                        // (Google connects on the server, not from here).
                        if souci == Souci::NonConnecte && svc != Service::GoogleMessages && self.meta(svc).pont.is_some() {
                            l = l
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.75))
                                .child(icone("chevron-right", 13., souci.couleur()))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.connecter_meta(svc);
                                    cx.notify();
                                }));
                        }
                        resume = resume.child(l);
                    }
                }
            }
            // « Détails »: the old full list, collapsed by default.
            let ouvert = self.details_serveur;
            let details = div()
                .id("srv-details")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(2.))
                .pt(px(4.))
                .text_size(px(12.))
                .text_color(th().texte_pale)
                .cursor_pointer()
                .hover(|s| s.opacity(0.7))
                .on_click(cx.listener(|this, _, _, cx| {
                    this.details_serveur = !this.details_serveur;
                    cx.notify();
                }))
                .child(t("Détails"))
                .child(icone(if ouvert { "chevron-down" } else { "chevron-right" }, 12., th().texte_pale));
            return carte_section(t("Comptes"))
                .child(
                    groupe().child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(14.))
                            .px(px(16.))
                            .py(px(13.))
                            .child(icone("server", 26., th().accent))
                            .child(
                                div()
                                    .flex_1()
                                    .flex()
                                    .flex_col()
                                    .gap(px(2.))
                                    .child(
                                        div()
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(th().texte_fort)
                                            .child(format!("{} · {adresse}", t("Serveur Jasette"))),
                                    )
                                    .child(resume)
                                    .child(div().flex().child(details))
                                    .when(ouvert, |d| {
                                        d.child(div().flex().flex_col().gap(px(2.)).pt(px(2.)).text_size(px(12.)).text_color(th().texte_pale).children(etats))
                                    }),
                            )
                            .child(bouton_texte("srv-quitter", t("Ne plus l'utiliser"), DANGER).on_click(cx.listener(
                                |this, _, _, cx| {
                                    this.utiliser_cet_appareil(cx);
                                    cx.notify();
                                },
                            ))),
                    ),
                )
                .when(ouvert || heberge, |d| {
                    d.child(div().pt(px(12.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                        "Les services se connectent et se déconnectent sur le serveur.",
                    )))
                    .child(div().mt(px(14.)).child(lignes))
                })
                .child(self.boite_services(cx))
                .child(self.regrouper_reglages(cx))
                .child(self.stories_reglages(cx))
                .into_any_element();
        }
        let associe = self.etat.associe();
        let gm = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(14.))
            .px(px(16.))
            .py(px(13.))
            .child(logo(Service::GoogleMessages, 40.))
            .child(
                div()
                    .flex_1()
                    .flex()
                    .flex_col()
                    .gap(px(2.))
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(div().size(px(8.)).rounded(rayon(8.)).bg(c(self.etat.couleur())))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child("Google Messages")),
                    )
                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!(
                        "{} · {}",
                        self.reglages.email.clone().unwrap_or_else(|| t("SMS et RCS").into()),
                        self.etat.texte()
                    ))),
            )
            .when(!matches!(self.etat, Etat::Pret | Etat::Demarrage), |d| {
                d.child(
                    div()
                        .size(px(20.))
                        .rounded(rayon(20.))
                        .bg(th().danger)
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_size(px(12.))
                        .font_weight(FontWeight::BOLD)
                        .text_color(blanc(1.))
                        .child("!"),
                )
            })
            .child(if associe {
                bouton_texte("gm-deco", t("Déconnecter"), DANGER)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.commande(json!({"cmd": "unpair"}));
                        this.services_connus.remove(&Service::GoogleMessages);
                        this.convs.clear();
                        this.archives.clear();
                        this.messages.clear();
                        this.choisie = None;
                        this.reglages.email = None;
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .into_any_element()
            } else {
                bouton_texte("gm-co", t("Connecter"), ACCENT)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.ajout_compte = true;
                        cx.notify();
                    }))
                    .into_any_element()
            });
        // Messenger, Instagram, then WhatsApp, Signal and X if they are there.
        let mut lignes = groupe().child(gm);
        for svc in self.services_presents() {
            lignes = lignes.child(separateur()).child(self.ligne_compte_meta(svc, cx));
        }

        carte_section(t("Comptes"))
            .child(lignes)
            .child(
                div()
                    .id("ajouter-compte")
                    .self_center()
                    .mt(px(14.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .cursor_pointer()
                    .text_color(th().accent)
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(|this, _, _, cx| {
                        // Google not connected yet: the welcome screen; otherwise, the choice of other services.
                        this.erreur = None;
                        this.ajout_compte = true;
                        cx.notify();
                    }))
                    .child(icone("circle-plus", 17., th().accent))
                    .child(t("Ajouter un compte")),
            )
            // Without a Jasette server: Snapchat is not offered (src/snapchat.rs).
            .when(self.reglages.mode_serveur.is_empty(), |d| {
                d.child(
                    div()
                        .mt(px(10.))
                        .px(px(12.))
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t(snapchat::SERVEUR_SEULEMENT)),
                )
            })
            .child(self.boite_services(cx))
            .child(self.regrouper_reglages(cx))
                .child(self.stories_reglages(cx))
            .into_any_element()
    }

    /// « Dans la boîte de réception » (Settings → Accounts): one checkbox per
    /// service; unchecked, the service is hidden (like its right click in the rail).
    fn boite_services(&self, cx: &mut Context<Self>) -> Div {
        let google = (self.etat != Etat::NonAssocie || self.reglages.mode_serveur == "client") && !self.google_absent;
        let services: Vec<Service> = self
            .reglages
            .services_ordonnes()
            .into_iter()
            .filter(|s| if *s == Service::GoogleMessages { google } else { self.meta(*s).deja_connu(*s) })
            .collect();
        let mut lignes = groupe();
        for (i, svc) in services.iter().copied().enumerate() {
            // The displayed neighbors: moving up or down one step swaps with them
            // (like favorites in Reorganize mode).
            let avant = i.checked_sub(1).map(|j| services[j]);
            let apres = services.get(i + 1).copied();
            if i > 0 {
                lignes = lignes.child(separateur());
            }
            let montre = !self.reglages.service_cache(svc);
            lignes = lignes.child(
                div()
                    .id(SharedString::from(format!("boite-{}", svc.cle())))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(12.))
                    .px(px(16.))
                    .py(px(10.))
                    .cursor_pointer()
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.reglages.montrer_service(svc, !montre);
                        this.reglages.garder();
                        cx.notify();
                    }))
                    .child(logo_tuile(svc, 28., !montre))
                    .child(
                        div()
                            .flex_1()
                            .text_color(if montre { th().texte_fort } else { th().texte_pale })
                            .child(if svc == Service::Claude { ia::en_usage().nom() } else { svc.court() }),
                    )
                    .child(
                        Self::bouton_icone(SharedString::from(format!("boite-monte-{}", svc.cle())), "chevron-up", false).on_click(cx.listener(
                            move |this, _, _, cx| {
                                cx.stop_propagation();
                                if let Some(v) = avant {
                                    this.reglages.echanger_services(svc, v);
                                    this.marques_changees();
                                }
                                cx.notify();
                            },
                        )),
                    )
                    .child(
                        Self::bouton_icone(SharedString::from(format!("boite-descend-{}", svc.cle())), "chevron-down", false).on_click(cx.listener(
                            move |this, _, _, cx| {
                                cx.stop_propagation();
                                if let Some(v) = apres {
                                    this.reglages.echanger_services(svc, v);
                                    this.marques_changees();
                                }
                                cx.notify();
                            },
                        )),
                    )
                    .child(
                        div()
                            .size(px(20.))
                            .flex_none()
                            .rounded(rayon(5.))
                            .border_2()
                            .border_color(if montre { th().accent } else { th().texte_pale })
                            .when(montre, |d| d.bg(th().accent))
                            .flex()
                            .items_center()
                            .justify_center()
                            .when(montre, |d| d.child(icone("check", 14., blanc(1.)))),
                    ),
            );
        }
        div()
            .mt(px(22.))
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(div().px(px(4.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Dans la boîte de réception")))
            .child(lignes)
            .child(div().px(px(4.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                "Les services décochés sont cachés de la boîte de réception, des Head, des favoris et des archives. Rien n'est oublié : recochez-les pour les retrouver. Le clic droit sur l'icône d'un service fait la même chose.",
            )))
    }

    // ------------------------------------------------------------------
    // Jasette server
    // ------------------------------------------------------------------

    /// Rebuilds all bridges according to the chosen mode (here, or through the server).
    /// The old ones stop first: two bridges on the same session would steal it from each other.
    fn rebrancher(&mut self) {
        self.suivi_marques.reinitialiser();
        self.pont = None;
        self.arreter_ponts_meta();
        self.convs.clear();
        self.archives.clear();
        self.messages.clear();
        self.frais.clear();
        // The local cache of another source is no longer used (it will be rewritten for this one).
        self.cache_sale = true;
        self.choisie = None;
        self.etat = Etat::Demarrage;
        self.google_absent = false;
        match lancer_pont(&self.reglages, Service::GoogleMessages) {
            Ok(p) => self.pont = Some(p),
            Err(e) => self.erreur = Some(format!("Pont introuvable : {e}")),
        }
        self.ajout_service = None;
        self.cookies_x = None;
        let reglages = self.reglages.clone();
        for svc in SERVICES_META {
            self.meta_mut(svc).relancer(svc, &reglages);
        }
    }

    /// Stops the bridges of services other than Google.
    fn arreter_ponts_meta(&mut self) {
        for svc in SERVICES_META {
            self.meta_mut(svc).pont = None;
        }
    }

    /// A blocking job (network, systemctl) off the UI thread.
    fn tache_serveur<T: Send + 'static>(
        &mut self,
        cx: &mut Context<Self>,
        travail: impl FnOnce() -> Result<T, String> + Send + 'static,
        fin: impl FnOnce(&mut Self, T, &mut Context<Self>) + 'static,
    ) {
        self.serveur_occupe = true;
        self.erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { travail() }).await;
            let _ = this.update(cx, |this, cx| {
                this.serveur_occupe = false;
                match r {
                    Ok(v) => fin(this, v, cx),
                    Err(e) => this.erreur = Some(e),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Je suis le serveur Jasette » (I am the Jasette server): installs and starts jasette-serveur
    /// (user systemd service), then pairs this interface with it.
    fn devenir_serveur(&mut self, cx: &mut Context<Self>) {
        // Windows: no Jasette server; local bridges stay connected.
        #[cfg(target_os = "windows")]
        {
            if let Err(e) = installer_serveur() {
                self.erreur = Some(e);
            }
            cx.notify();
            return;
        }
        // Local bridges stop before the server launches its own.
        self.reglages.mode_serveur = String::new();
        self.pont = None;
        self.arreter_ponts_meta();
        self.tache_serveur(cx, installer_serveur, |this, cfg, _cx| {
            this.reglages.serveur = Some(cfg);
            this.reglages.mode_serveur = "serveur".into();
            this.reglages.garder();
            this.rebrancher();
        });
        self.lister_appareils(cx);
        self.lire_funnel(cx);
    }

    /// « Sur cet appareil » (on this device): no more server. If this machine was it, it stops.
    fn utiliser_cet_appareil(&mut self, cx: &mut Context<Self>) {
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.reglages.mode_serveur = String::new();
        self.reglages.serveur = None;
        self.reglages.garder();
        self.code_jumelage = None;
        self.verif_client = None;
        self.pont = None;
        self.arreter_ponts_meta();
        if etait_serveur {
            self.tache_serveur(
                cx,
                || {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                    Ok(())
                },
                |this, _, _| {
                    this.funnel = None;
                    this.rebrancher();
                },
            );
        } else {
            self.rebrancher();
        }
    }

    /// A code to pair another device (and its verification code).
    fn nouveau_code(&mut self, cx: &mut Context<Self>) {
        self.tache_serveur(
            cx,
            || {
                let sortie = commande_serveur(&["--jumeler"])?;
                let valeur = |debut: &str| {
                    sortie.lines().find(|l| l.starts_with(debut)).and_then(|l| l.split_once(':')).map(|(_, v)| v.trim().to_string())
                };
                match (valeur("Code de jumelage"), valeur("Vérification")) {
                    (Some(c), Some(v)) => Ok((c, v)),
                    _ => Err(format!("Réponse inattendue du serveur : {sortie}")),
                }
            },
            |this, code, _| this.code_jumelage = Some(code),
        );
    }

    fn lister_appareils(&mut self, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { commande_serveur(&["--appareils"]) }).await;
            let _ = this.update(cx, |this, cx| {
                this.appareils = r
                    .map(|s| {
                        s.lines()
                            .filter_map(|l| l.split_once(" jumelé le ").map(|(nom, reste)| format!("{}\t{}", nom.trim(), reste.trim())))
                            .collect()
                    })
                    .unwrap_or_default();
                cx.notify();
            });
        })
        .detach();
    }

    fn revoquer(&mut self, nom: String, cx: &mut Context<Self>) {
        self.tache_serveur(cx, move || commande_serveur(&["--revoquer", &nom]).map(|_| ()), |this, _, cx| this.lister_appareils(cx));
    }

    /// Client, step 1: connect to the server and compute the verification code.
    /// Nothing secret goes out until the user has compared the codes.
    fn verifier_client(&mut self, cx: &mut Context<Self>) {
        let adresse = self.adresse_serveur.read(cx).value().trim().to_string();
        let code: String = self.code_serveur.read(cx).value().chars().filter(char::is_ascii_digit).collect();
        if adresse.is_empty() || code.len() != 6 {
            self.erreur = Some(t("Entrez l'adresse du serveur et le code à 6 chiffres qu'il affiche.").into());
            return;
        }
        self.tache_serveur(
            cx,
            move || pont::verifier_serveur(&adresse, &code).map(|v| (adresse, code, v)),
            |this, v, _| this.verif_client = Some(v),
        );
    }

    /// Client, step 2: the codes match, we pair and go through the server.
    fn jumeler_client(&mut self, cx: &mut Context<Self>) {
        let Some((adresse, code, v)) = self.verif_client.take() else { return };
        let etait_serveur = self.reglages.mode_serveur == "serveur";
        self.tache_serveur(
            cx,
            move || {
                let cfg = pont::jumeler(&adresse, &code, &nom_machine(), &v.empreinte)?;
                // This machine was the server: we stop its service (its
                // sessions stay on disk) so there is only one
                // server, hence a single Google Messages session.
                if etait_serveur {
                    arreter_serveur_local();
                    funnel::fermer_avec_le_serveur();
                }
                Ok(cfg)
            },
            |this, cfg, _| {
                this.reglages.serveur = Some(cfg);
                this.reglages.mode_serveur = "client".into();
                this.choix_client = false;
                this.reglages.garder();
                this.rebrancher();
            },
        );
    }

    /// The server's MCP connection (for Claude): an `mcp` frame on the
    /// connection to the server, in Server mode as in Client mode.
    fn action_mcp(&mut self, action: &'static str, envoi: Option<bool>, cx: &mut Context<Self>) {
        let Some(cfg) = self.reglages.serveur.clone().filter(|_| !self.reglages.mode_serveur.is_empty()) else { return };
        if action == "etat" && self.mcp_occupe {
            return;
        }
        self.mcp_occupe = true;
        self.mcp_erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { pont::commande_mcp(&cfg, action, envoi) }).await;
            let _ = this.update(cx, |this, cx| {
                this.mcp_occupe = false;
                match r {
                    Ok(e) => {
                        this.mcp_erreur = e.erreur.clone();
                        this.mcp = Some(e);
                    }
                    Err(e) => this.mcp_erreur = Some(t(e).to_string()),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Connexion MCP », in the Jasette Server section. One address and one
    /// token: Claude and Grok (and any other MCP client) use the same one.
    fn mcp_vue(&self, cx: &mut Context<Self>) -> Div {
        let titre = div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte);
        let mut bloc = div().flex().flex_col().child(titre.child(t("Connexion MCP")));
        let texte = |s: String| div().text_size(px(13.)).text_color(th().texte).child(s);
        let pale = |s: String| div().text_size(px(12.)).text_color(th().texte_pale).child(s);
        let copie = self.copie.clone();
        // A long value (URL, token, command) that folds, with Copy.
        let copiable = |id: String, valeur: String| {
            let fait = copie.as_deref() == Some(valeur.as_str());
            let v = valeur.clone();
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(8.))
                .child(div().flex_1().min_w(px(0.)).text_size(px(13.)).text_color(th().texte_fort).child(valeur))
                .child(
                    div()
                        .id(gpui::ElementId::Name(id.into()))
                        .flex_none()
                        .flex()
                        .items_center()
                        .gap(px(4.))
                        .px(px(8.))
                        .py(px(3.))
                        .rounded(rayon(8.))
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                        .child(div().text_size(px(12.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                            this.copie = Some(v.clone());
                            cx.notify();
                        })),
                )
        };
        let ouvert = self.mcp.as_ref().is_some_and(|e| e.ouvert);
        let occupe = self.mcp_occupe;
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.));
        match self.mcp.as_ref().filter(|e| e.ouvert) {
            None => {
                boite = boite
                    .child(texte(t("Branchez Claude (claude.ai, Claude Code), Grok (grok.com, Grok en ligne de commande), ChatGPT (chatgpt.com, Codex) ou Gemini (Gemini CLI) sur les messageries de ce serveur : ils pourront lister vos conversations, les lire et y chercher. Lire ne marque rien comme lu.").into()))
                    .child(pale(t("Fermée par défaut. Un jeton secret protège l'accès ; Fermer le révoque.").into()));
                if self.mcp.is_some() || self.mcp_erreur.is_some() {
                    boite = boite.child(div().flex().flex_row().child(
                        bouton_texte("mcp-ouvrir", t("Ouvrir ma connexion MCP"), ACCENT)
                            .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("ouvrir", None, cx)))),
                    ));
                } else {
                    boite = boite.child(pale(t("Un instant…").into()));
                }
            }
            Some(e) => {
                let hote = self.reglages.serveur.as_ref().map(|c| pont::hote_de(&c.adresse)).unwrap_or_default();
                let urls = e.urls(&hote);
                let premiere = urls.first().cloned().unwrap_or_default();
                boite = boite.child(texte(t("Adresse du point MCP :").into()));
                for (i, u) in urls.iter().enumerate() {
                    boite = boite.child(copiable(format!("mcp-url-{i}"), u.clone()));
                }
                boite = boite.child(texte(t("Jeton (secret, comme un mot de passe) :").into())).child(copiable("mcp-jeton".into(), e.jeton.clone()));
                if !e.ecoute {
                    boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(format!(
                        "{} {}",
                        t("Le serveur n'a pas pu ouvrir le port MCP :"),
                        e.erreur.clone().unwrap_or_default()
                    )));
                }
                boite = boite.child(
                    div()
                        .flex()
                        .flex_row()
                        .gap(px(10.))
                        .child(
                            bouton_texte("mcp-regenerer", t("Régénérer le jeton"), ACCENT)
                                .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("regenerer", None, cx)))),
                        )
                        .child(
                            bouton_texte("mcp-fermer", t("Fermer"), DANGER)
                                .when(!occupe, |d| d.on_click(cx.listener(|this, _, _, cx| this.action_mcp("fermer", None, cx)))),
                        ),
                );
                boite = boite
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Claude Code")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd".into(),
                        format!("claude mcp add --transport http jasette {premiere} --header \"Authorization: Bearer {}\"", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("claude.ai")))
                    .child(pale(t("claude.ai joint le serveur depuis Internet : il lui faut une adresse HTTPS publique qui mène au port MCP. Au choix (à installer vous-même) : Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), ou un mandataire inverse (Caddy, nginx) avec un certificat.").replace("PORT", &e.port.to_string())))
                    .child(pale(t("claude.ai n'envoie pas d'en-tête choisi : donnez-lui l'URL secrète ci-dessous (Réglages > Connecteurs > Ajouter un connecteur personnalisé), en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-claude".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Grok")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd-grok".into(),
                        format!("grok mcp add --transport http jasette {premiere} --header \"Authorization: Bearer {}\"", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("grok.com")))
                    .child(pale(t("grok.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Connecteurs > Nouveau connecteur > Personnalisé, puis l'URL secrète ci-dessous, en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-grok".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("ChatGPT")))
                    .child(pale(t("chatgpt.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Plugins > + > Add custom MCP server, puis l'URL secrète ci-dessous, en remplaçant le nom public, sans authentification. Elle contient le jeton : gardez-la pour vous.").into()))
                    .child(copiable("mcp-url-chatgpt".into(), format!("https://{}/mcp/{}", t("VOTRE-NOM-PUBLIC"), e.jeton)))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Codex (ChatGPT en ligne de commande)")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans ~/.codex/config.toml :").into()))
                    .child(copiable(
                        "mcp-cmd-codex".into(),
                        format!("[mcp_servers.jasette]\nurl = \"{premiere}\"\nhttp_headers = {{ Authorization = \"Bearer {}\" }}", e.jeton),
                    ))
                    .child(div().pt(px(8.)).text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Gemini CLI")))
                    .child(pale(t("Sur une machine qui joint le serveur, dans un terminal :").into()))
                    .child(copiable(
                        "mcp-cmd-gemini".into(),
                        format!("gemini mcp add --scope user --transport http --header \"Authorization: Bearer {}\" jasette {premiere}", e.jeton),
                    ));
            }
        }
        if let Some(err) = &self.mcp_erreur {
            boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(err.clone()));
        }
        bloc = bloc.child(groupe().child(boite));
        if ouvert {
            let envoi = self.mcp.as_ref().is_some_and(|e| e.envoi);
            bloc = bloc.child(div().h(px(12.))).child(groupe().child(ligne_interrupteur(
                "mcp-envoi",
                t("Permettre d'envoyer des messages"),
                t("Désactivé par défaut. Seulement dans une conversation existante, au plus 5 envois par minute et 30 par heure."),
                envoi,
                cx.listener(move |this, _, _, cx| {
                    if !this.mcp_occupe {
                        this.action_mcp("envoi", Some(!envoi), cx);
                    }
                }),
            )));
        }
        bloc
    }

    /// The « Serveur Jasette » section of the settings.
    fn serveur_vue(&self, cx: &mut Context<Self>) -> AnyElement {
        let mode = self.reglages.mode_serveur.as_str();
        // Paired with a hosted server (src/heberge.rs).
        let heberge = self.sur_heberge();
        let occupe = self.serveur_occupe;
        let confine = paquet_confine();
        // GPUI does not clip children to corners: hovering the
        // first row takes the group's top corners, the last one the bottom ones.
        let r = mesure(17., 12.);
        let choix = |id: &'static str, ic: &'static str, titre: &'static str, detail: &'static str, actif: bool| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(14.))
                .px(px(16.))
                .py(px(13.))
                .cursor_pointer()
                .when(id == "srv-local", |d| d.rounded_t(rayon(r)))
                .when(id == "srv-heberge", |d| d.rounded_b(rayon(r)))
                .hover(|s| s.bg(th().survol))
                .child(icone(ic, 22., if actif { th().accent } else { th().texte_pale }))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .gap(px(2.))
                        .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t(titre)))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(detail))),
                )
                .when(actif, |d| d.child(icone("check", 18., th().accent)))
        };
        let mut carte = carte_section(t("Serveur Jasette")).child(
            groupe()
                .child(
                    choix(
                        "srv-local",
                        "laptop",
                        "Sur cet appareil",
                        "Jasette se connecte elle-même à chaque service.",
                        mode.is_empty() && !self.choix_client && !self.heberge_choisi,
                    )
                    .when(!occupe, |d| {
                        d.on_click(cx.listener(|this, _, _, cx| {
                            this.choix_client = false;
                            this.heberge_choisi = false;
                            this.verif_client = None;
                            if !this.reglages.mode_serveur.is_empty() {
                                this.utiliser_cet_appareil(cx);
                            }
                            cx.notify();
                        }))
                    }),
                )
                // Flatpak, snap: no server mode (a sandbox can't install the
                // systemd service); a note below points to the .deb.
                .when(!confine, |g| g.child(separateur()).child(
                    choix(
                        "srv-serveur",
                        "server",
                        "Je suis le serveur Jasette",
                        "Cette machine garde les sessions, même Jasette fermée. Vos autres appareils s'y branchent.",
                        mode == "serveur" && !self.choix_client,
                    )
                    .when(mode != "serveur" && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, _, cx| {
                            this.choix_client = false;
                            this.heberge_choisi = false;
                            this.devenir_serveur(cx);
                            cx.notify();
                        }))
                    }),
                ))
                .child(separateur())
                .child(
                    choix(
                        "srv-client",
                        "monitor",
                        "Utiliser mon serveur Jasette",
                        "Tous les services passent par votre serveur : rien à connecter ici.",
                        (mode == "client" && !heberge) || self.choix_client,
                    )
                    .when(mode != "client" && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, window, cx| {
                            this.choix_client = true;
                            this.heberge_choisi = false;
                            this.adresse_serveur.update(cx, |s, cx| s.focus(window, cx));
                            cx.notify();
                        }))
                    }),
                )
                .child(separateur())
                .child(
                    choix(
                        "srv-heberge",
                        "cloud",
                        "Serveur hébergé par Jasette",
                        "Pas d'ordinateur allumé en tout temps : Jasette vous prête un serveur.",
                        (mode == "client" && heberge) || self.heberge_choisi,
                    )
                    .when(!(mode == "client" && heberge) && !occupe, |d| {
                        d.on_click(cx.listener(|this, _, window, cx| {
                            this.heberge_choisi = true;
                            this.choix_client = false;
                            this.verif_client = None;
                            this.heberge_prenom.update(cx, |s, cx| s.focus(window, cx));
                            cx.notify();
                        }))
                    }),
                ),
        );
        if confine {
            let note = if dans_snap() {
                "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un snap ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur."
            } else {
                "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un Flatpak ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur."
            };
            carte = carte.child(
                div()
                    .pt(px(12.))
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .child(div().text_size(px(13.)).text_color(th().texte_pale).child(t(note)))
                    .child(
                        div()
                            .id("srv-deb")
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(4.))
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .child(icone("external-link", 14., th().accent))
                            .child(t("Télécharger le .deb : jasette.net/#telecharger"))
                            .on_click(|_, _, _| ouvrir_adresse("https://jasette.net/#telecharger")),
                    ),
            );
        }
        if occupe {
            carte = carte.child(div().pt(px(12.)).text_color(th().texte_pale).child(t("Un instant…")));
        }
        let titre = |texte: &'static str| {
            div().pt(px(22.)).pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(t(texte))
        };
        let champ_serveur = |e: &Entity<InputState>| champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
        match mode {
            _ if self.heberge_choisi => {
                carte = carte.child(titre("Serveur hébergé par Jasette")).child(groupe().child(self.heberge_formulaire(cx)));
            }
            m if self.choix_client && m != "client" => {
                let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.));
                if let Some((adresse, _, v)) = &self.verif_client {
                    boite = boite
                        .child(div().text_size(px(13.)).text_color(th().texte).child(format!(
                            "{} {adresse} {}",
                            t("Le serveur"),
                            t("affiche-t-il ce code de vérification ?")
                        )))
                        .child(div().text_size(px(28.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(format!(
                            "{} {}",
                            &v.code_verification[..3.min(v.code_verification.len())],
                            &v.code_verification[3.min(v.code_verification.len())..]
                        )))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(10.))
                                .child(bouton_texte("srv-oui", t("Oui, jumeler"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                                    this.jumeler_client(cx);
                                    cx.notify();
                                })))
                                .child(bouton_texte("srv-non", t("Non, annuler"), DANGER).on_click(cx.listener(|this, _, _, cx| {
                                    this.verif_client = None;
                                    this.erreur = Some(t("Jumelage annulé : les codes ne correspondaient pas.").into());
                                    cx.notify();
                                }))),
                        );
                } else {
                    boite = boite
                        .child(div().text_size(px(13.)).text_color(th().texte).child(t(
                            "Sur le serveur : Réglages > Serveur Jasette > Jumeler un appareil. Entrez ici son adresse et le code affiché.",
                        )))
                        .child(champ_serveur(&self.adresse_serveur))
                        .child(champ_serveur(&self.code_serveur))
                        .child(bouton_texte("srv-continuer", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                            this.verifier_client(cx);
                            cx.notify();
                        })));
                }
                carte = carte.child(titre("Utiliser mon serveur Jasette")).child(groupe().child(boite));
            }
            "serveur" => {
                let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
                // Each address with a Copy button (GPUI's text is not selectable).
                let copie = self.copie.clone();
                let ligne_copiable = |id: String, valeur: String, taille: f32, gras: bool| {
                    let fait = copie.as_deref() == Some(valeur.as_str());
                    let v = valeur.clone();
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .child(
                            div()
                                .text_size(px(taille))
                                .when(gras, |d| d.font_weight(FontWeight::BOLD))
                                .text_color(th().texte_fort)
                                .child(valeur),
                        )
                        .child(
                            div()
                                .id(gpui::ElementId::Name(id.into()))
                                .flex()
                                .items_center()
                                .gap(px(4.))
                                .px(px(8.))
                                .py(px(3.))
                                .rounded(rayon(8.))
                                .cursor_pointer()
                                .hover(|s| s.bg(th().survol))
                                .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                                .child(div().text_size(px(12.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                                    this.copie = Some(v.clone());
                                    cx.notify();
                                })),
                        )
                };
                let mut jumeler = div()
                    .flex()
                    .flex_col()
                    .gap(px(8.))
                    .p(px(16.))
                    .child(div().text_size(px(13.)).text_color(th().texte).child(t("Adresse pour les autres appareils :")));
                for (i, a) in adresses_serveur().into_iter().enumerate() {
                    jumeler = jumeler.child(ligne_copiable(format!("copier-adr-{i}"), a, 15., false));
                }
                jumeler = jumeler.child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!(
                    "{} {}",
                    t("Port (déjà rempli par défaut) :"),
                    pont::PORT_PAR_DEFAUT
                )));
                if let Some((code, verif)) = &self.code_jumelage {
                    jumeler = jumeler
                        .child(ligne_copiable("copier-code".into(), code.clone(), 28., true))
                        .child(div().text_size(px(13.)).text_color(th().texte).child(format!(
                            "{} {verif}",
                            t("L'autre appareil doit afficher ce code de vérification :")
                        )))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t("Valable 10 minutes, pour un seul appareil.")));
                }
                jumeler = jumeler.child(
                    bouton_texte("srv-code", if self.code_jumelage.is_some() { t("Nouveau code") } else { t("Jumeler un appareil") }, ACCENT)
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.nouveau_code(cx);
                            this.lister_appareils(cx);
                            cx.notify();
                        })),
                );
                carte = carte.child(titre("Jumeler un appareil")).child(groupe().child(jumeler));
                // Linux and macOS: the option needs this machine's own Tailscale (src/funnel.rs).
                if cfg!(any(target_os = "linux", target_os = "macos")) {
                    carte = carte.child(self.funnel_vue(cx));
                }
                let mut liste = groupe();
                let autres: Vec<&String> = self.appareils.iter().filter(|a| !a.starts_with(&format!("{}\t", nom_machine()))).collect();
                if autres.is_empty() {
                    liste = liste.child(div().p(px(16.)).text_color(th().texte_pale).child(t("Aucun autre appareil jumelé.")));
                }
                for (i, a) in autres.into_iter().enumerate() {
                    let (nom, detail) = a.split_once('\t').unwrap_or((a.as_str(), ""));
                    let nom_r = nom.to_string();
                    if i > 0 {
                        liste = liste.child(separateur());
                    }
                    liste = liste.child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(12.))
                            .px(px(16.))
                            .py(px(11.))
                            .child(
                                div()
                                    .flex_1()
                                    .flex()
                                    .flex_col()
                                    .child(div().text_color(th().texte_fort).child(nom.to_string()))
                                    .child(div().text_size(px(12.)).text_color(th().texte_pale).child(format!("{} {detail}", t("jumelé le")))),
                            )
                            .child(bouton_texte(SharedString::from(format!("revoquer-{i}")), t("Révoquer"), DANGER).on_click(cx.listener(
                                move |this, _, _, cx| {
                                    this.revoquer(nom_r.clone(), cx);
                                    cx.notify();
                                },
                            ))),
                    );
                }
                carte = carte.child(titre("Appareils jumelés")).child(liste);
                if !adresse.is_empty() {
                    carte = carte.child(div().pt(px(10.)).text_size(px(12.)).text_color(th().texte_pale).child(format!(
                        "{} {adresse}. {}",
                        t("Cette interface passe par le serveur local"),
                        t("Connectez les services dans Comptes.")
                    )));
                }
            }
            "client" => {
                let adresse = self.reglages.serveur.as_ref().map(|c| c.adresse.clone()).unwrap_or_default();
                carte = carte.child(titre("Votre serveur")).child(
                    groupe().child(
                        div()
                            .flex()
                            .flex_col()
                            .gap(px(4.))
                            .p(px(16.))
                            .child(div().text_color(th().texte_fort).child(adresse))
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(
                                "Pour changer de serveur, choisissez « Sur cet appareil », puis jumelez de nouveau.",
                            )))
                            .children(self.heberge_appareils(cx)),
                    ),
                );
            }
            _ => {}
        }
        if (mode == "serveur" || mode == "client") && !self.choix_client && !self.heberge_choisi {
            carte = carte.child(self.mcp_vue(cx)).child(self.contexte_vue(cx));
        }
        if !self.choix_client && !self.heberge_choisi {
            carte = carte.child(self.annexes_vue(cx));
        }
        if let Some(e) = &self.erreur {
            carte = carte.child(div().pt(px(12.)).text_size(px(13.)).text_color(c(DANGER)).child(e.clone()));
        }
        carte.into_any_element()
    }

    /// The row of a Meta account (Messenger or Instagram) in « Comptes ».
    fn ligne_compte_meta(&self, svc: Service, cx: &mut Context<Self>) -> Div {
        let compte = self.meta(svc);
        // WhatsApp, Signal and X being paired are not « connectés » yet.
        let meta_associe = compte.deja_connu(svc);
        // Telegram not connected yet: its application (api_id, api_hash).
        let api_tg = (svc == Service::Telegram && compte.pont.is_some() && !meta_associe).then(|| self.bloc_api_telegram(cx));
        let detail_meta = if compte.pont.is_none() {
            format!("{} ({})", t("Pont introuvable"), svc.court())
        } else if let Some(d) = (svc == Service::Snapchat && !compte.connexion_ouverte).then(|| self.snap_detail()).flatten() {
            d
        } else if compte.connexion_ouverte {
            match svc {
                Service::Instagram => t("Connectez-vous dans la fenêtre Instagram…").to_string(),
                Service::X => t("Connectez-vous dans la fenêtre x.com…").to_string(),
                Service::Reddit => t("Connectez-vous dans la fenêtre reddit.com…").to_string(),
                Service::TikTok => t("Connectez-vous dans la fenêtre tiktok.com…").to_string(),
                Service::LinkedIn => t("Connectez-vous dans la fenêtre linkedin.com…").to_string(),
                Service::Threads => t("Connectez-vous dans la fenêtre threads.com…").to_string(),
                Service::Snapchat => ouverts::tr("Connectez-vous dans la fenêtre web.snapchat.com…", "Sign in in the web.snapchat.com window…").to_string(),
                s if s.ouvert() => ouverts::tr("Connectez-vous dans la fenêtre de connexion…", "Sign in in the login window…").to_string(),
                _ => t("Connectez-vous dans la fenêtre Facebook…").to_string(),
            }
        } else if svc.facultatif() && compte.etat == Etat::Association {
            t("Association en cours…").to_string()
        } else if meta_associe && self.plusieurs_comptes(svc) {
            format!("{} {} · {}", self.comptes_de(svc).len(), ouverts::tr("comptes", "accounts"), t(compte.etat.texte()))
        } else if meta_associe {
            let nom = compte.nom.clone().unwrap_or_else(|| svc.court().into());
            // The bridge reports its own name as the account. The row title already says Grok.
            if svc == Service::Claude && nom == "Claude" {
                t(compte.etat.texte()).to_string()
            } else {
                format!("{} · {}", ligne_compte(&nom, compte.adresse.as_deref()), compte.etat.texte())
            }
        } else {
            t("Non connecté").to_string()
        };
        div()
            .flex()
            .flex_col()
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(16.))
                    .py(px(13.))
                    .child(logo_tuile(svc, 40., false))
                    .child(
                        div()
                            .flex_1()
                            // min_w_0: a long status (Snapchat's stop text) wraps
                            // instead of pushing the button off the row.
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(8.))
                                    .when(meta_associe, |d| {
                                        d.child(div().size(px(8.)).rounded(px(8.)).bg(c(compte.etat.couleur())))
                                    })
                                    .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(nom_tuile(svc)))
                                    .when(matches!(svc, Service::Snapchat | Service::TikTok), |d| d.child(snapchat::badge_experimental())),
                            )
                            .child(
                                div()
                                    .text_size(px(12.))
                                    .text_color(if svc == Service::Snapchat && self.snap.blocage.is_some() { c(DANGER) } else { th().texte_pale })
                                    .child(detail_meta),
                            ),
                    )
                    // Several accounts: each has its own button, below.
                    .when(compte.pont.is_some() && !(meta_associe && self.plusieurs_comptes(svc)), |d| {
                        d.child(if meta_associe {
                            bouton_texte(SharedString::from(format!("deco-{}", svc.cle())), t("Déconnecter"), DANGER)
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.commande_svc(svc, json!({"cmd": "unpair"}));
                                    this.oublier_service(svc);
                                    // The login window's own session (Linux): otherwise the next
                                    // login gives back the same account at once.
                                    if matches!(svc, Service::Messenger | Service::Instagram) {
                                        oublier_fenetre("connexion-meta");
                                    }
                                    // Threads: its own window data, never Instagram's.
                                    if svc == Service::Threads {
                                        oublier_fenetre("connexion-threads");
                                    }
                                    if svc == Service::TikTok {
                                        oublier_fenetre("connexion-tiktok");
                                    }
                                    cx.notify();
                                }))
                                .into_any_element()
                        } else if svc == Service::Messenger {
                            // Messenger: through messenger.com, or through facebook.com (needed
                            // for Facebook stories).
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(6.))
                                .child(bouton_texte("co-messenger", t("Avec Messenger"), ACCENT).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        this.connecter_meta(Service::Messenger);
                                        cx.notify();
                                    },
                                )))
                                .child(bouton_texte("co-messenger-fb", t("Avec Facebook"), ACCENT).on_click(cx.listener(
                                    |this, _, _, cx| {
                                        if !this.meta(Service::Messenger).connexion_ouverte {
                                            this.messenger_par_facebook = true;
                                        }
                                        this.connecter_meta(Service::Messenger);
                                        cx.notify();
                                    },
                                )))
                                .into_any_element()
                        } else {
                            let libelle = if svc == Service::Snapchat && self.snap.blocage.is_some() {
                                ouverts::tr("Se reconnecter", "Log in again")
                            } else {
                                t("Connecter")
                            };
                            bouton_texte(SharedString::from(format!("co-{}", svc.cle())), libelle, ACCENT)
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    this.connecter_meta(svc);
                                    cx.notify();
                                }))
                                .into_any_element()
                        })
                    }),
            )
            .children(api_tg)
            // IRC's networks, Matrix's recovery key (src/ouverts.rs).
            .children(self.ouverts_compte_extra(svc, cx))
            // Matrix, Mastodon, XMPP, Zulip: several accounts (src/comptes.rs).
            .children(meta_associe.then(|| self.lignes_comptes(svc, cx)).flatten())
            // Messenger's encrypted history asks for the PIN chosen in the Messenger app.
            .when(svc == Service::Messenger && self.besoin_nip, |d| {
                d.child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(6.))
                        .px(px(16.))
                        .pb(px(13.))
                        .child(div().text_size(px(12.)).text_color(th().texte).child(t(
                            "Pour voir l'historique chiffré, entrez le NIP de Messenger (celui choisi dans l'app).",
                        )))
                        .child(champ_rond().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.nip).appearance(false))),
                )
            })
    }

    fn bouton_principal(id: &'static str, texte: &'static str) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .flex()
            .items_center()
            .justify_center()
            .px(px(26.))
            .py(px(11.))
            .rounded(rayon(999.))
            .bg(degrade_accent())
            .text_color(blanc(1.))
            .font_weight(FontWeight::SEMIBOLD)
            .shadow(ombre_flottante())
            .cursor_pointer()
            .hover(|s| s.opacity(0.92))
            .child(texte)
    }

    /// The card of the add screens (same look as the welcome screen), scrolling if
    /// the window is short.
    fn carte_ajout(id: &'static str, carte: Div) -> AnyElement {
        div()
            .id(id)
            .size_full()
            .overflow_y_scroll()
            .child(div().flex().flex_col().items_center().py(px(24.)).child(carte))
            .into_any_element()
    }

    fn carte_ajout_vide() -> Div {
        verre(0.62, 28.)
            .when(th().sombre, |d| d.bg(th().liste).rounded(rayon(16.)))
            .shadow(ombre_verre())
            .w(px(460.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(14.))
            .px(px(40.))
            .py(px(34.))
    }

    /// « Ajouter un compte » when Google is already connected: the other
    /// services not connected yet.
    fn ecran_choix_service(&self, cx: &mut Context<Self>) -> AnyElement {
        let mut carte = Self::carte_ajout_vide()
            .child(div().text_size(px(22.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(t("Ajouter un compte")));
        let libres: Vec<Service> = self.services_presents().into_iter().filter(|s| !self.meta(*s).deja_connu(*s)).collect();
        if libres.is_empty() {
            carte = carte.child(div().text_center().text_color(th().texte).child(t("Tous vos services sont déjà connectés.")));
        }
        for svc in libres {
            let id = match svc {
                Service::Messenger => "choix-messenger",
                Service::Instagram => "choix-instagram",
                Service::Threads => "choix-threads",
                Service::WhatsApp => "choix-whatsapp",
                Service::Signal => "choix-signal",
                Service::Telegram => "choix-telegram",
                Service::Bluesky => "choix-bluesky",
                Service::Discord => "choix-discord",
                Service::Reddit => "choix-reddit",
                Service::TikTok => "choix-tiktok",
                Service::LinkedIn => "choix-linkedin",
                Service::Snapchat => "choix-snapchat",
                Service::IMessage => "choix-imessage",
                Service::Slack => "choix-slack",
                Service::GroupMe => "choix-groupme",
                Service::Irc => "choix-irc",
                Service::Matrix => "choix-matrix",
                Service::Mastodon => "choix-mastodon",
                Service::Xmpp => "choix-xmpp",
                Service::Zulip => "choix-zulip",
                _ => "choix-x",
            };
            carte = carte.child(
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(10.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(logo(svc, 34.))
                    .child(div().flex_1().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(svc.nom()))
                    .child(icone("chevron-right", 18., th().texte_pale))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.ajout_compte = false;
                        this.connecter_meta(svc);
                        cx.notify();
                    })),
            );
        }
        carte = carte.child(lien_retour("choix-retour").on_click(cx.listener(|this, _, _, cx| {
            this.ajout_compte = false;
            this.erreur = None;
            cx.notify();
        })));
        if let Some(e) = &self.erreur {
            carte = carte.child(boite_erreur(e.clone()));
        }
        Self::carte_ajout("choix-defile", carte)
    }

    /// Pairing WhatsApp (QR, or code by phone number), Signal (QR) or
    /// X (x.com window, then X Chat code).
    fn ecran_ajout_service(&self, cx: &mut Context<Self>) -> AnyElement {
        let svc = self.ajout_service.unwrap_or(Service::WhatsApp);
        let compte = self.meta(svc);
        let texte = |s: String| div().text_center().text_size(px(13.)).text_color(th().texte).child(s);
        let attente = |s: &'static str| div().mt(px(10.)).text_color(th().texte).child(t(s));
        let mut carte = Self::carte_ajout_vide()
            .child(logo(svc, 52.))
            .child(
                div()
                    .text_size(px(22.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().texte_fort)
                    .child(format!("{} {}", t("Connecter"), svc.court())),
            );
        let qr = |q: &qrcode::QrCode| div().mt(px(4.)).p(px(14.)).rounded(rayon(20.)).bg(blanc(1.)).child(dessiner_qr(q));
        match svc {
            Service::WhatsApp => {
                carte = carte.child(texte(t("Sur votre téléphone : WhatsApp → Appareils connectés → Connecter un appareil, puis scannez ce code.").into()));
                if let Some(code) = &compte.code {
                    // The 8-character code, large, with a Copy button.
                    let fait = self.copie.as_deref() == Some(code.as_str());
                    let v = code.clone();
                    carte = carte
                        .child(
                            div()
                                .mt(px(6.))
                                .px(px(22.))
                                .py(px(12.))
                                .rounded(rayon(16.))
                                .bg(ton(blanc(0.85), th().surface))
                                .text_size(px(36.))
                                .font_weight(FontWeight::BOLD)
                                .text_color(th().texte_fort)
                                .child(code.clone()),
                        )
                        .child(
                            div()
                                .id("copier-code-wa")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(4.))
                                .px(px(10.))
                                .py(px(4.))
                                .rounded(rayon(8.))
                                .cursor_pointer()
                                .hover(|s| s.bg(th().survol))
                                .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                                .child(div().text_size(px(13.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                                .on_click(cx.listener(move |this, _, _, cx| {
                                    cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                                    this.copie = Some(v.clone());
                                    cx.notify();
                                })),
                        )
                        .child(texte(
                            t("Sur le téléphone, dans « Connecter un appareil », touchez « Associer avec un numéro de téléphone à la place » et tapez ce code.").into(),
                        ));
                } else if let Some(q) = &compte.qr {
                    carte = carte.child(qr(q));
                } else if compte.etat == Etat::Connexion {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte.child(attente("Préparation du code QR…"));
                }
                // « Associer avec un numéro de téléphone »: the number, then a code.
                carte = carte
                    .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                    .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Associer avec un numéro de téléphone")))
                    .child(
                        div()
                            .w_full()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(
                                champ_surface()
                                    .flex_1()
                                    .pl(px(14.))
                                    .pr(px(6.))
                                    .py(px(1.))
                                    .child(Input::new(&self.telephone_wa).appearance(false)),
                            )
                            .child(bouton_texte("wa-code", t("Recevoir un code"), ACCENT).on_click(cx.listener(|this, _, _, cx| {
                                this.associer_par_numero(cx);
                                cx.notify();
                            }))),
                    );
            }
            Service::Signal => {
                carte = carte.child(texte(t("Sur votre téléphone : Signal → Paramètres → Appareils liés → +, puis scannez ce code.").into()));
                if let Some(q) = &compte.qr {
                    carte = carte.child(qr(q));
                } else if compte.etat == Etat::Connexion {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte.child(attente("Préparation du code QR…"));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Les anciens messages ne sont pas récupérés : seuls ceux reçus après la liaison s'affichent.")),
                );
            }
            Service::Bluesky => {
                let champ = |e: &Entity<InputState>| champ_surface().w_full().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages privés Bluesky. Il lui faut un mot de passe d'app qui a accès aux messages : dans Bluesky, Réglages → Confidentialité et sécurité → Mots de passe d'app → Ajouter, en cochant « Autoriser l'accès à vos messages privés ». Votre vrai mot de passe n'est jamais demandé.").into()))
                        .child(
                            div()
                                .id("bs-motsdepasse")
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(4.))
                                .text_size(px(13.))
                                .text_color(th().accent)
                                .cursor_pointer()
                                .hover(|s| s.opacity(0.7))
                                .child(icone("external-link", 14., th().accent))
                                .child(t("Ouvrir les mots de passe d'app"))
                                .on_click(|_, _, _| ouvrir_adresse("https://bsky.app/settings/app-passwords")),
                        )
                        .child(champ(&self.ident_bs))
                        .child(champ(&self.mdp_bs))
                        .child(Self::bouton_principal("bs-connecter", t("Se connecter")).on_click(cx.listener(|this, _, window, cx| {
                            this.bs_connecter(window, cx);
                            cx.notify();
                        })));
                }
            }
            Service::Discord => {
                let champ = |e: &Entity<InputState>| champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                if let Some(nom) = &self.qr_lu_dc {
                    // Read by the phone: Discord asks to confirm there.
                    let qui = if nom.is_empty() { String::new() } else { format!(" ({nom})") };
                    carte = carte.child(texte(format!("{}{qui}", t("Code lu. Confirmez la connexion sur votre téléphone, dans Discord."))));
                } else if let Some(q) = &compte.qr {
                    carte = carte
                        .child(texte(t("Sur votre téléphone : Discord → Paramètres → Scanner le code QR, puis scannez ce code.").into()))
                        .child(qr(q));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Un instant…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages privés Discord (pas les salons des serveurs). Le plus simple : un code QR à scanner avec l'app Discord du téléphone.").into()))
                        .child(Self::bouton_principal("dc-qr", t("Se connecter avec un code QR")).on_click(cx.listener(|this, _, _, cx| {
                            this.dc_qr();
                            cx.notify();
                        })))
                        .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                        .child(texte(t("Ou collez le jeton de votre compte (Discord dans un navigateur → outils de développement → Réseau → en-tête « Authorization » d'une requête). Ne le donnez à personne : il ouvre votre compte.").into()))
                        .child(
                            div().w_full().flex().flex_row().items_center().gap(px(8.)).child(champ(&self.jeton_dc)).child(
                                bouton_texte("dc-jeton", t("Se connecter"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                    this.dc_connecter_jeton(window, cx);
                                    cx.notify();
                                })),
                            ),
                        );
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Discord n'autorise pas officiellement les clients tiers : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions.")),
                );
                if compte.qr.is_some() || self.qr_lu_dc.is_some() {
                    carte = carte.child(
                        div()
                            .id("dc-recommencer")
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                // A new « pair » replaces the previous one.
                                this.dc_qr();
                                cx.notify();
                            }))
                            .child(t("Recommencer")),
                    );
                }
            }
            Service::Telegram => {
                let champ = |e: &Entity<InputState>| champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(e).appearance(false));
                let rangee = || div().w_full().flex().flex_row().items_center().gap(px(8.));
                if self.api_tg != Some(true) {
                    carte = carte.child(self.bloc_api_telegram(cx).px(px(0.)));
                } else if self.etape_tg.as_deref() == Some("code") {
                    carte = carte.child(texte(t("Entrez le code que Telegram vient d'envoyer dans l'app Telegram (sur votre téléphone ou un autre appareil connecté), ou par SMS.").into())).child(
                        rangee().child(champ(&self.code_tg)).child(bouton_texte("tg-code", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                            this.tg_envoyer_code(window, cx);
                            cx.notify();
                        }))),
                    );
                } else if self.etape_tg.as_deref() == Some("password") {
                    carte = carte.child(texte(t("Ce compte est protégé par un mot de passe (vérification en deux étapes). Entrez-le pour continuer.").into()));
                    if let Some(h) = &self.indice_tg {
                        carte = carte.child(texte(format!("{} {h}", t("Indice :"))));
                    }
                    carte = carte.child(rangee().child(champ(&self.mdp_tg)).child(bouton_texte("tg-mdp", t("Continuer"), ACCENT).on_click(cx.listener(
                        |this, _, window, cx| {
                            this.tg_envoyer_mdp(window, cx);
                            cx.notify();
                        },
                    ))));
                } else if let Some(q) = &compte.qr {
                    carte = carte
                        .child(texte(t("Sur votre téléphone : Telegram → Paramètres → Appareils → Connecter un appareil, puis scannez ce code.").into()))
                        .child(qr(q));
                } else if self.etape_tg.is_some() || matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Un instant…"));
                } else {
                    carte = carte
                        .child(texte(t("Entrez votre numéro Telegram, avec l'indicatif du pays : Telegram vous enverra un code.").into()))
                        .child(rangee().child(champ(&self.telephone_tg)).child(bouton_texte("tg-numero", t("Recevoir un code"), ACCENT).on_click(
                            cx.listener(|this, _, _, cx| {
                                this.tg_envoyer_numero(cx);
                                cx.notify();
                            }),
                        )))
                        .child(div().mt(px(8.)).w_full().h(px(1.)).bg(th().survol))
                        .child(texte(t("Plus simple : connectez-vous avec un code QR, à scanner sur le téléphone (Paramètres → Appareils → Connecter un appareil).").into()))
                        .child(Self::bouton_principal("tg-qr", t("Se connecter avec un code QR")).on_click(cx.listener(|this, _, _, cx| {
                            this.tg_qr();
                            cx.notify();
                        })));
                }
                // Back to the choice (number or QR), or a new QR code.
                if self.api_tg == Some(true) && (self.etape_tg.is_some() || compte.qr.is_some()) {
                    carte = carte.child(
                        div()
                            .id("tg-recommencer")
                            .text_size(px(13.))
                            .text_color(th().accent)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.connecter_meta(Service::Telegram);
                                cx.notify();
                            }))
                            .child(t("Recommencer")),
                    );
                }
            }
            Service::Reddit => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre reddit.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion au chat de Reddit…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages du chat de Reddit (conversations, groupes, chats de subreddit). Connectez-vous à reddit.com dans la fenêtre qui s'ouvre : captcha et double authentification s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("rd-fenetre", t("Se connecter à reddit.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::Reddit);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Reddit n'a pas d'API officielle pour le chat : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions.")),
                );
            }
            Service::IMessage => {
                carte = carte.child(texte(t("iMessage passe par le serveur Jasette de votre Mac : ouvrez Messages sur ce Mac et connectez-vous avec votre identifiant Apple. Rien à faire ici.").into()));
            }
            Service::Threads => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre threads.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie Threads…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages privés Threads (conversations, groupes, demandes de message). Connectez-vous à threads.com dans la fenêtre qui s'ouvre, avec votre compte Instagram : codes et vérifications s'y font comme d'habitude. Le service Instagram de Jasette reste à part.").into()))
                        .child(Self::bouton_principal("th-fenetre", t("Se connecter à threads.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::Threads);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("Threads n'a pas d'API officielle pour les messages : Meta peut limiter ou bloquer le compte, et le compte Instagram lié. Jasette va lentement et n'agit que sur vos actions. À vos risques.")),
                );
            }
            Service::TikTok => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre tiktok.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie TikTok…"));
                } else {
                    carte = carte
                        .child(texte(t("Expérimental : Jasette lit et envoie vos messages privés TikTok (texte, réponses, photos, réactions). Connectez-vous à tiktok.com dans la fenêtre qui s'ouvre : code QR, captcha et vérifications s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("tt-fenetre", t("Se connecter à tiktok.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::TikTok);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À vos risques.")),
                );
            }
            Service::LinkedIn => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre linkedin.com…"));
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à la messagerie LinkedIn…"));
                } else {
                    carte = carte
                        .child(texte(t("Jasette lit et envoie vos messages LinkedIn (conversations, groupes, demandes de message). Connectez-vous à linkedin.com dans la fenêtre qui s'ouvre : captcha et vérifications s'y font comme d'habitude.").into()))
                        .child(Self::bouton_principal("li-fenetre", t("Se connecter à linkedin.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::LinkedIn);
                            cx.notify();
                        })));
                }
                carte = carte.child(
                    div()
                        .text_center()
                        .text_size(px(12.))
                        .text_color(th().texte_pale)
                        .child(t("LinkedIn surveille l'automatisation : Jasette va lentement et n'agit que sur vos actions. À vos risques.")),
                );
            }
            s if s.ouvert() => {
                carte = self.ouverts_ecran(s, carte, cx);
            }
            Service::Snapchat => {
                carte = self.snap_ecran(carte, cx);
            }
            _ => {
                if compte.connexion_ouverte {
                    carte = carte.child(attente("Connectez-vous dans la fenêtre x.com…"));
                } else if self.cookies_x.is_some() {
                    // Logged in to x.com: the X Chat passcode, a single try.
                    carte = carte
                        .child(texte(t("Entrez le code d'accès X Chat (4 chiffres), celui choisi dans X Chat. Il sert une seule fois à récupérer vos clés.").into()))
                        .child(
                            div()
                                .w_full()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(8.))
                                .child(champ_surface().flex_1().pl(px(14.)).pr(px(6.)).py(px(1.)).child(Input::new(&self.code_x).appearance(false)))
                                .child(bouton_texte("x-continuer", t("Continuer"), ACCENT).on_click(cx.listener(|this, _, window, cx| {
                                    this.envoyer_code_x(window, cx);
                                    cx.notify();
                                }))),
                        )
                        .child(
                            div()
                                .px(px(14.))
                                .py(px(8.))
                                .rounded(rayon(14.))
                                .bg(alpha(c(AVERTI), 0.12))
                                .text_size(px(13.))
                                .text_color(th().texte_fort)
                                .child(t("X verrouille X Chat après quelques codes faux.")),
                        );
                } else if matches!(compte.etat, Etat::Association | Etat::Connexion) {
                    carte = carte.child(attente("Connexion à X…"));
                } else {
                    carte = carte
                        .child(texte(t("Connectez-vous à x.com dans la fenêtre qui s'ouvre. Jasette vous demandera ensuite votre code X Chat.").into()))
                        .child(Self::bouton_principal("x-fenetre", t("Se connecter à x.com")).mt(px(6.)).on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_meta(Service::X);
                            cx.notify();
                        })));
                }
            }
        }
        // WhatsApp and Signal: a new code if the previous one expired.
        if matches!(svc, Service::WhatsApp | Service::Signal) && compte.etat != Etat::Connexion {
            carte = carte.child(
                div()
                    .id("ajout-recommencer")
                    .text_size(px(13.))
                    .text_color(th().accent)
                    .cursor_pointer()
                    .hover(|s| s.opacity(0.7))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.connecter_meta(svc);
                        cx.notify();
                    }))
                    .child(t("Nouveau code QR")),
            );
        }
        carte = carte.child(lien_retour("ajout-retour").on_click(cx.listener(|this, _, _, cx| {
            this.ajout_service = None;
            this.cookies_x = None;
            this.erreur = None;
            this.etape_tg = None;
            cx.notify();
        })));
        if let Some(e) = &self.erreur {
            carte = carte.child(boite_erreur(e.clone()));
        }
        Self::carte_ajout("ajout-defile", carte)
    }

    fn ecran_connexion(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let mut carte = verre(0.62, 28.)
            .when(th().sombre, |d| d.bg(th().liste).rounded(rayon(16.)))
            .shadow(ombre_verre())
            .w(px(460.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(14.))
            .px(px(40.))
            .py(px(38.))
            .child(
                img(icone_app_grande())
                .size(px(84.)),
            )
            .child(div().text_size(px(26.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child("Jasette"))
            .child(
                div()
                    .text_center()
                    .text_color(th().texte)
                    .child(t("Google Messages, Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok et LinkedIn au même endroit.")),
            );

        if let Some(emoji) = &self.emoji {
            carte = carte
                .child(
                    div()
                        .mt(px(10.))
                        .size(px(150.))
                        .rounded(rayon(36.))
                        .bg(ton(blanc(0.85), th().surface))
                        .border_1()
                        .border_color(ton(blanc(1.), th().surface_bord))
                        .shadow(ombre_flottante())
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_size(px(84.))
                        .font_family(POLICE_EMOJI)
                        .child(emoji.clone()),
                )
                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t("Touchez cet emoji sur votre téléphone")))
                .child(
                    div()
                        .text_center()
                        .text_size(px(13.))
                        .text_color(th().texte)
                        .child(t("Google Messages vous montre quelques emojis : choisissez le même.")),
                );
        } else if matches!(self.etat, Etat::Association) || self.connexion_ouverte {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(if self.connexion_ouverte {
                t("Connectez-vous dans la fenêtre Google…")
            } else {
                t("Demande envoyée au téléphone…")
            }));
        } else if let Some(qr) = &self.qr {
            carte = carte
                .child(div().mt(px(6.)).p(px(14.)).rounded(rayon(20.)).bg(blanc(1.)).child(dessiner_qr(qr)))
                .child(
                    div()
                        .text_center()
                        .text_size(px(13.))
                        .text_color(th().texte)
                        .child("Google Messages > Association d'appareils > Scanner le code QR"),
                );
        } else if let Some(svc) = SERVICES_META.into_iter().find(|s| self.meta(*s).connexion_ouverte) {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(match svc {
                Service::Instagram => t("Connectez-vous dans la fenêtre Instagram…"),
                Service::X => t("Connectez-vous dans la fenêtre x.com…"),
                Service::Reddit => t("Connectez-vous dans la fenêtre reddit.com…"),
                Service::TikTok => t("Connectez-vous dans la fenêtre tiktok.com…"),
                Service::LinkedIn => t("Connectez-vous dans la fenêtre linkedin.com…"),
                Service::Threads => t("Connectez-vous dans la fenêtre threads.com…"),
                Service::Snapchat => ouverts::tr("Connectez-vous dans la fenêtre web.snapchat.com…", "Sign in in the web.snapchat.com window…"),
                s if s.ouvert() => ouverts::tr("Connectez-vous dans la fenêtre de connexion…", "Sign in in the login window…"),
                _ => t("Connectez-vous dans la fenêtre Facebook…"),
            }));
        } else if self.serveur_occupe {
            carte = carte.child(div().mt(px(10.)).text_color(th().texte).child(t("Un instant…")));
        } else if self.reglages.mode_serveur.is_empty() && !self.accueil_autonome {
            // First: how this device uses Jasette.
            let mode = |id: &'static str, ic: &'static str, titre: &'static str, detail: &'static str| {
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(11.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(icone(ic, 24., th().accent))
                    .child(
                        div()
                            .flex_1()
                            .min_w(px(0.))
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(t(titre)))
                            .child(div().text_size(px(12.)).text_color(th().texte_pale).child(t(detail))),
                    )
                    .child(icone("chevron-right", 18., th().texte_pale))
            };
            carte = carte
                .child(div().mt(px(6.)).text_size(px(13.)).text_color(th().texte_pale).child(t("Comment utiliser Jasette ici ?")))
                .child(
                    mode("mode-autonome", "laptop", "Autonome", "Cet appareil se connecte lui-même à vos services.").on_click(
                        cx.listener(|this, _, _, cx| {
                            this.accueil_autonome = true;
                            cx.notify();
                        }),
                    ),
                )
                .child(
                    mode(
                        "mode-serveur",
                        "server",
                        "Serveur",
                        "Cette machine garde les sessions, même Jasette fermée. Vos autres appareils s'y branchent.",
                    )
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.devenir_serveur(cx);
                        cx.notify();
                    })),
                )
                .child(
                    mode("mode-client", "monitor", "Client", "Se brancher à votre serveur Jasette : rien à connecter ici.").on_click(
                        cx.listener(|this, _, _, cx| {
                            this.choix_client = true;
                            this.section = Some(Section::Serveur);
                            cx.notify();
                        }),
                    ),
                );
        } else if !self.accueil_google {
            // The choice of the first service: none is required.
            let service = |id: &'static str, svc: Service| {
                div()
                    .id(id)
                    .w_full()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(14.))
                    .px(px(14.))
                    .py(px(10.))
                    .rounded(rayon(14.))
                    .bg(ton(blanc(0.55), th().surface))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .child(logo(svc, 34.))
                    .child(div().flex_1().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(svc.nom()))
                    .child(icone("chevron-right", 18., th().texte_pale))
            };
            carte = carte
                .child(div().mt(px(6.)).text_size(px(13.)).text_color(th().texte_pale).child(t("Connectez un premier service :")))
                .child(service("accueil-google", Service::GoogleMessages).on_click(cx.listener(|this, _, _, cx| {
                    this.accueil_google = true;
                    cx.notify();
                })))
                .child(service("accueil-messenger", Service::Messenger).on_click(cx.listener(|this, _, _, cx| {
                    this.connecter_meta(Service::Messenger);
                    cx.notify();
                })))
                .child(service("accueil-instagram", Service::Instagram).on_click(cx.listener(|this, _, _, cx| {
                    this.connecter_meta(Service::Instagram);
                    cx.notify();
                })))
                // WhatsApp, Signal and X: only if their bridge is there.
                .children(self.services_presents().into_iter().filter(|s| s.facultatif()).map(|svc| {
                    let id = match svc {
                        Service::Threads => "accueil-threads",
                        Service::WhatsApp => "accueil-whatsapp",
                        Service::Signal => "accueil-signal",
                        Service::Telegram => "accueil-telegram",
                        Service::Bluesky => "accueil-bluesky",
                        Service::Discord => "accueil-discord",
                        Service::Reddit => "accueil-reddit",
                        Service::TikTok => "accueil-tiktok",
                        Service::LinkedIn => "accueil-linkedin",
                        Service::Snapchat => "accueil-snapchat",
                        Service::IMessage => "accueil-imessage",
                        Service::Slack => "accueil-slack",
                        Service::GroupMe => "accueil-groupme",
                        Service::Irc => "accueil-irc",
                        Service::Matrix => "accueil-matrix",
                        Service::Mastodon => "accueil-mastodon",
                        Service::Xmpp => "accueil-xmpp",
                        Service::Zulip => "accueil-zulip",
                        _ => "accueil-x",
                    };
                    service(id, svc).on_click(cx.listener(move |this, _, _, cx| {
                        this.connecter_meta(svc);
                        cx.notify();
                    }))
                }))
                .when(self.reglages.mode_serveur.is_empty(), |d| {
                    d.child(
                        div()
                            .id("accueil-mode")
                            .mt(px(4.))
                            .text_size(px(13.))
                            .text_color(th().texte_pale)
                            .cursor_pointer()
                            .hover(|s| s.opacity(0.7))
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.accueil_autonome = false;
                                cx.notify();
                            }))
                            .child(t("← Changer de mode")),
                    )
                })
                .when(self.reglages.mode_serveur == "serveur", |d| {
                    d.child(div().mt(px(4.)).text_size(px(12.)).text_color(th().texte_pale).child(t(
                        "Cette machine est le serveur Jasette : les services connectés ici servent à tous vos appareils.",
                    )))
                });
        } else {
            carte = carte
                .child(
                    Self::bouton_principal("google", t("Se connecter avec Google"))
                        .mt(px(10.))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.connecter_google();
                            cx.notify();
                        })),
                )
                .child(
                    div()
                        .id("qr")
                        .text_size(px(13.))
                        .text_color(th().accent)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.erreur = None;
                            this.commande(json!({"cmd": "pair"}));
                            cx.notify();
                        }))
                        .child(t("Utiliser plutôt un code QR")),
                )
                .child(
                    div()
                        .id("autres-services")
                        .text_size(px(13.))
                        .text_color(th().texte_pale)
                        .cursor_pointer()
                        .hover(|s| s.opacity(0.7))
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.accueil_google = false;
                            cx.notify();
                        }))
                        .child(t("← Autres services")),
                );
        }
        if let Some(e) = &self.erreur {
            carte = carte.child(
                div()
                    .px(px(14.))
                    .py(px(8.))
                    .rounded(rayon(14.))
                    .bg(alpha(th().danger, 0.08))
                    .text_size(px(13.))
                    .text_color(th().danger)
                    .child(e.clone()),
            );
        }
        div().flex().size_full().items_center().justify_center().child(carte)
    }
}

impl Render for Jasette {
    /// The window draws its own title bar (GNOME does not draw it
    /// for an app that asks for client-side decorations) and its border.
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        // A draft from « Répondre avec le contexte », once its conversation is open:
        // in the field, focused, the cursor at its end.
        if let Some((_, b)) = self.brouillon_contexte.take_if(|(c, _)| self.choisie.as_deref() == Some(c.as_str())) {
            let derniere = b.split('\n').count().saturating_sub(1) as u32;
            self.saisie.update(cx, |s, cx| {
                s.set_value(b, window, cx);
                s.set_cursor_position(gpui_base::input::Position::new(derniere, u32::MAX), window, cx);
            });
        }
        // Leaving the inbox hides the older conversations again.
        if self.vue != Vue::Tout || self.section.is_some() {
            self.anciennes_montrees = false;
        }
        let contenu = self.rendu(window, cx);
        // The frame (shadow margin, border, resizable edges) is drawn by
        // gpui-component's Root, which wraps every window in `window_border()`.
        // A second border here declared a zero inset to the compositor while
        // Root's 20 px margin stayed: a transparent ring around the window.
        div().size_full().child(
            div()
                .size_full()
                .flex()
                .flex_col()
                .bg(th().fond)
                .child(
                    gpui_component::TitleBar::new()
                        .bg(th().rail)
                        .border_color(ton(blanc(0.6), c(0x2c2c2e)))
                        // Live: bright blue cut sharply in the middle; Sirène: green. Title in white.
                        .when(retro::retro(), |d| {
                            // No left margin: the (absolute) sheen starts from the edge, otherwise the
                            // 12 px of margin kept the bottom color. The margin goes to the title.
                            d.relative()
                                .pl(px(0.))
                                .bg(retro::fond_titre())
                                .border_color(if th().live { c(0x2a63b4) } else { c(0x0b4a15) })
                                .children(retro::reflet_titre())
                        })
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(8.))
                                .font_family(police())
                                .text_size(px(13.))
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(th().texte)
                                // macOS: 80 px, the room of the three window buttons (the bar's own margin, removed above).
                                .when(retro::retro(), |d| {
                                    d.relative()
                                        .pl(px(if cfg!(target_os = "macos") { 80. } else { 12. }))
                                        .text_color(c(0xffffff))
                                        .font_weight(FontWeight::BOLD)
                                })
                                .child(img(icone_app()).size(px(18.)))
                                .child("Jasette"),
                        ),
                )
                .child(
                    div().relative().flex_1().min_h(px(0.)).child(contenu).children(self.modale_tout_lu(cx)).children(self.modale_decouvrir(cx)),
                ),
        )
    }
}

impl Jasette {
    fn rendu(&mut self, window: &mut Window, cx: &mut Context<Self>) -> Div {
        // The field's placeholder names the open conversation.
        let nom = self.choisie.as_ref().and_then(|id| self.conv(id)).map(|c| self.nom_affiche(c));
        let nom_svc = nom_service_id(self.choisie.as_deref().unwrap_or(""));
        let indication = if anglais() {
            format!("Message {} on {}", nom.unwrap_or_else(|| "this contact".into()), nom_svc)
        } else {
            format!("Message à {} sur {}", nom.unwrap_or_else(|| "ce contact".into()), nom_svc)
        };
        if self.indication != indication {
            self.indication = indication.clone();
            self.saisie.update(cx, |s, cx| s.set_placeholder(indication, window, cx));
        }
        if window.focused(cx).is_none() {
            window.focus(&self.focus_page, cx);
        }
        let page = div()
            .track_focus(&self.focus_page)
            // Ctrl+F: search in the open conversation; Esc: close.
            .capture_key_down(cx.listener(|this, ev: &KeyDownEvent, window, cx| {
                let k = &ev.keystroke;
                this.prive_activite();
                // The Private List's code pad takes the whole keyboard.
                if this.prive_touche(k) {
                    cx.stop_propagation();
                    cx.notify();
                    return;
                }
                // Ctrl+Shift+P: the Private view (the code pad).
                if (k.modifiers.control || k.modifiers.platform) && k.modifiers.shift && k.key.eq_ignore_ascii_case("p") {
                    this.ouvrir_privees();
                    cx.stop_propagation();
                    cx.notify();
                    return;
                }
                if (k.modifiers.control || k.modifiers.platform) && k.key == "f" {
                    if this.choisie.is_some() && this.section.is_none() && this.galerie.is_none() {
                        this.ouvrir_recherche_fil(window, cx);
                        cx.stop_propagation();
                        cx.notify();
                    }
                } else if k.key == "escape" {
                    if this.modale_classer.take().is_some() || this.modale_sourdine.take().is_some() || this.spam.modale.take().is_some() {
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.fiche.as_ref().is_some_and(|f| f.lier) {
                        if let Some(f) = this.fiche.as_mut() {
                            f.lier = false;
                        }
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.fiche.take().is_some() {
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.mood_feuille.take().is_some() {
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.options.transfert.take().is_some() || this.options.menu.take().is_some() {
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.barre_reactions.is_some() || this.reaction_cible.is_some() {
                        this.barre_reactions = None;
                        if this.reaction_cible.take().is_some() {
                            this.emojis_ouverts = false;
                        }
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.fil_cherche_ouvert {
                        this.fermer_recherche_fil(window, cx);
                        cx.stop_propagation();
                        cx.notify();
                    } else if this.options.reponse.take().is_some() {
                        cx.stop_propagation();
                        cx.notify();
                    }
                }
            }))
            // Any activity keeps the Private view open (it relocks after 1 minute without).
            .capture_any_mouse_down(cx.listener(|this, _, _, _| this.prive_activite()))
            .on_mouse_move(cx.listener(|this, _, _, _| this.prive_activite()))
            .relative()
            .flex()
            .flex_col()
            .size_full()
            .overflow_hidden()
            .bg(th().fond)
            .font_family(police())
            .map(avec_repli_emoji)
            // The IBM 8x16 font is only crisp at 16 px.
            .text_size(px(if th().ega { 16. } else { 15. }))
            .text_color(th().texte_fort)
            // The glass theme's halos: blue at the top left, purple on the right, peach at the bottom.
            .when(!th().sombre && !retro::retro(), |d| {
                d.child(halo(teinte().accent, 0.42, -180., -220., 760.))
                    .child(halo(teinte().accent_2, 0.36, 760., -160., 720.))
                    .child(halo(teinte().halo, 0.40, 300., 520., 760.))
            });

        // First launch, no account: the welcome screen alone.
        if !self.etat.associe()
            && !SERVICES_META.into_iter().any(|s| self.meta(s).deja_connu(s))
            && self.reglages.mode_serveur != "client"
            && self.convs.is_empty()
            && self.section.is_none()
        {
            return page.child(self.ecran_connexion(cx));
        }

        let centre: AnyElement = if self.section.is_some() {
            self.reglages_vue(cx).into_any_element()
        } else if self.galerie == Some(None) {
            self.galerie_vue(cx).into_any_element()
        } else if self.galerie.is_some() {
            // A conversation's media: the list stays on the left.
            let liste = self.colonne_liste(cx).into_any_element();
            let galerie = self.galerie_vue(cx).into_any_element();
            div()
                .flex()
                .flex_row()
                .flex_1()
                .h_full()
                .gap(px(th().ecart))
                .when(th().sombre, |d| d.bg(th().liste))
                .child(liste)
                .child(galerie)
                .into_any_element()
        } else {
            let liste = self.colonne_liste(cx).into_any_element();
            let fil = self.panneau_fil(cx).into_any_element();
            div()
                .flex()
                .flex_row()
                .flex_1()
                .h_full()
                .gap(px(th().ecart))
                // In dark mode, the margin around the black thread takes the list's gray.
                .when(th().sombre, |d| d.bg(th().liste))
                .child(liste)
                .child(fil)
                .into_any_element()
        };

        page.when(th().sirene, |d| d.child(self.barre_menu_sirene(cx)))
        .child(
            div()
                .flex()
                .flex_row()
                .flex_1()
                .min_h(px(0.))
                .gap(px(th().ecart))
                .p(px(th().marge))
                .child(self.rail(cx))
                .child(centre),
        )
        .when(th().sirene, |d| d.child(self.barre_etat_sirene()))
        // The « Mood » sheet of the open conversation.
        .children(self.feuille_mood(cx))
        // The rail's « ••• »: all services.
        .children(self.modale_services(cx))
        // « Classer… » from the right click on a conversation (src/boite_groupes.rs).
        .children(self.modale_classer_vue(cx))
        // The person's profile (src/personne.rs).
        .children(self.fiche_vue(cx))
        // The group's card (src/fiche_groupe.rs).
        .children(self.fiche_groupe_vue(cx))
        // « Mettre en sourdine » (mute; src/sourdine.rs), on top of the profile.
        .children(self.modale_sourdine_vue(cx))
        // « Marquer comme spam » (src/spam.rs).
        .children(self.modale_spam_vue(cx))
        // « Transférer » (src/options.rs), and its « Transféré à … ».
        .children(self.modale_transfert_vue(cx))
        .children(self.confirmation_transfert())
        .when_some(self.apercu.clone(), |d, chemin| {
            d.child(
                div()
                    .id("apercu")
                    .occlude()
                    .absolute()
                    .top_0()
                    .left_0()
                    .right_0()
                    .bottom_0()
                    .bg(hsla(0., 0., 0., 0.88))
                    .p(px(40.))
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.apercu = None;
                        cx.notify();
                    }))
                    .child(img(chemin).size_full().object_fit(ObjectFit::Contain)),
            )
        })
        .when_some(self.erreur.clone().filter(|_| self.section.is_none()), |d, e| {
            d.child(
                div()
                    .id("erreur")
                    .absolute()
                    .top(px(22.))
                    .right(px(30.))
                    .max_w(px(460.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .px(px(16.))
                    .py(px(8.))
                    .rounded(rayon(999.))
                    .bg(ton(blanc(0.95), c(0x3a3a3c)))
                    .shadow(ombre_flottante())
                    .text_size(px(13.))
                    .text_color(th().danger)
                    .cursor_pointer()
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.erreur = None;
                        cx.notify();
                    }))
                    .child(icone("triangle-alert", 15., th().danger))
                    .child(div().truncate().child(e))
                    .child(icone("x", 14., th().texte_pale)),
            )
        })
        .children(self.pave_vue(cx))
    }
}

// ---- In-app update (src/maj.rs) ----

#[derive(Clone, Debug, PartialEq)]
enum PhaseMaj {
    Repos,
    Recherche,
    /// Answer to the button: nothing newer.
    AJour,
    Erreur(String),
    /// From 0 to 1, or -1 if the size is unknown.
    Telechargement(f32),
    /// Extraction and replacement (archive), or pkexec (.deb package).
    Installation,
    /// Installed: a restart remains.
    Installee,
}

struct EtatMaj {
    installation: maj::Installation,
    /// The published version newer than this one, if there is one.
    disponible: Option<maj::VersionDispo>,
    phase: PhaseMaj,
    memoire: maj::Memoire,
    /// The files replaced by the last install.
    remplaces: Vec<String>,
    /// The Jasette server runs as a user systemd service.
    serveur_systemd: bool,
    /// A jasette-serveur runs on this machine (systemd or not).
    serveur_tourne: bool,
    serveur_redemarre: bool,
}

fn dossier_maj() -> PathBuf {
    dossier_donnees().join("maj")
}

impl EtatMaj {
    fn charger() -> Self {
        let _ = maj::chemin_exe();
        let memoire = maj::Memoire::charger(&dossier_maj());
        let installation = maj::detecter();
        // Flatpak, snap: their store delivers updates, nothing is ever offered here.
        let confine = matches!(installation, maj::Installation::Flatpak | maj::Installation::Snap);
        let disponible = maj::lire(&memoire.json, maj::local_permis())
            .filter(|v| !confine && maj::plus_recente(Some(v), maj::code_installe()));
        // Downloads already installed (or abandoned) don't stay.
        if disponible.is_none() {
            maj::nettoyer(&dossier_maj());
        }
        Self {
            installation,
            disponible,
            phase: PhaseMaj::Repos,
            memoire,
            remplaces: Vec::new(),
            serveur_systemd: false,
            serveur_tourne: false,
            serveur_redemarre: false,
        }
    }

    fn occupe(&self) -> bool {
        matches!(self.phase, PhaseMaj::Recherche | PhaseMaj::Telechargement(_) | PhaseMaj::Installation)
    }

    fn dev(&self) -> bool {
        self.installation == maj::Installation::Dev
    }

    /// Inside Flatpak or a snap: the updater stays off (their store updates the app).
    fn confine(&self) -> bool {
        matches!(self.installation, maj::Installation::Flatpak | maj::Installation::Snap)
    }

    /// The list's card: a newer version, not postponed
    /// (or an update in progress), never for a development build.
    fn carte_visible(&self) -> bool {
        let Some(d) = &self.disponible else { return false };
        !self.dev() && !self.confine() && (d.code != self.memoire.ignoree || !matches!(self.phase, PhaseMaj::Repos | PhaseMaj::AJour))
    }

    /// The package suited to this installation.
    fn paquet(&self) -> Option<maj::Paquet> {
        let d = self.disponible.as_ref()?;
        match self.installation {
            maj::Installation::Deb => d.deb.clone(),
            maj::Installation::Archive(_) => d.targz.clone(),
            _ => None,
        }
    }
}

impl Jasette {
    /// At startup: at most one check every 6 hours, quiet,
    /// a few seconds after opening; never for a development build.
    fn maj_demarrage(&mut self, cx: &mut Context<Self>) {
        if self.maj.dev() || self.maj.confine() || maintenant_ms() - self.maj.memoire.derniere_verif < maj::INTERVALLE_MS {
            return;
        }
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(Duration::from_secs(4)).await;
            let _ = this.update(cx, |this, cx| this.maj_verifier(false, cx));
        })
        .detach();
    }

    /// Reads version-linux.json. `manuel`: the settings button (we report the result).
    fn maj_verifier(&mut self, manuel: bool, cx: &mut Context<Self>) {
        if self.maj.occupe() || self.maj.confine() {
            return;
        }
        if manuel {
            self.maj.phase = PhaseMaj::Recherche;
            cx.notify();
        }
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { maj::chercher() }).await;
            let _ = this.update(cx, |this, cx| {
                let m = &mut this.maj;
                match r {
                    Err(e) => {
                        eprintln!("jasette : mise à jour : {e}");
                        // Offline: silent at startup.
                        if manuel {
                            m.phase = PhaseMaj::Erreur(t("Impossible de joindre jonathanguernon.net. Réessaie plus tard.").into());
                        }
                    }
                    Ok((v, texte)) => {
                        m.memoire.derniere_verif = maintenant_ms();
                        m.memoire.json = texte;
                        m.disponible = Some(v).filter(|v| maj::plus_recente(Some(v), maj::code_installe()));
                        if manuel {
                            m.phase = if m.disponible.is_some() { PhaseMaj::Repos } else { PhaseMaj::AJour };
                            // The button shows a postponed version again.
                            if m.disponible.is_some() {
                                m.memoire.ignoree = 0;
                            }
                        }
                        m.memoire.garder(&dossier_maj());
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Plus tard » (later): the card stays hidden until the next version.
    fn maj_plus_tard(&mut self, cx: &mut Context<Self>) {
        if let Some(d) = &self.maj.disponible {
            self.maj.memoire.ignoree = d.code;
            self.maj.memoire.garder(&dossier_maj());
        }
        self.maj.phase = PhaseMaj::Repos;
        cx.notify();
    }

    /// « Mettre à jour » (update): downloads this installation's package, checks
    /// its SHA-256, then installs it (pkexec for the .deb, replacing the
    /// binaries for the archive).
    fn maj_installer(&mut self, cx: &mut Context<Self>) {
        if self.maj.occupe() || self.maj.confine() {
            return;
        }
        let Some(p) = self.maj.paquet() else {
            ouvrir_adresse(maj::PAGE);
            return;
        };
        let code = self.maj.disponible.as_ref().map_or(0, |d| d.code);
        let installation = self.maj.installation.clone();
        let taille = p.taille;
        let recu = Arc::new(std::sync::atomic::AtomicU64::new(0));
        let etape = Arc::new(AtomicU8::new(0));
        let (recu_t, etape_t) = (recu.clone(), etape.clone());
        let travail = move || -> Result<Vec<String>, String> {
            let dossier = dossier_maj();
            let deb = installation == maj::Installation::Deb;
            let fichier = dossier.join(if deb { format!("jasette-{code}.deb") } else { format!("jasette-{code}.tar.gz") });
            maj::telecharger(&p, &fichier, &recu_t)?;
            etape_t.store(1, Ordering::Relaxed);
            let r = match &installation {
                maj::Installation::Deb => maj::installer_deb(&fichier, &p.sha256).map(|_| vec!["jasette-serveur".to_string()]),
                maj::Installation::Archive(install) => {
                    let tmp = maj::dossier_extraction(install, code);
                    let r = maj::extraire_tgz(&fichier, &tmp).and_then(|_| maj::remplacer(&tmp, install));
                    let _ = std::fs::remove_dir_all(&tmp);
                    r
                }
                _ => Err("installation inconnue".into()),
            };
            let _ = std::fs::remove_file(&fichier);
            r
        };
        self.maj.phase = PhaseMaj::Telechargement(if taille > 0 { 0. } else { -1. });
        self.maj.serveur_redemarre = false;
        cx.notify();
        // The progress, four times per second.
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(Duration::from_millis(250)).await;
                let encore = this.update(cx, |this, cx| {
                    if !matches!(this.maj.phase, PhaseMaj::Telechargement(_)) {
                        return false;
                    }
                    this.maj.phase = if etape.load(Ordering::Relaxed) > 0 {
                        PhaseMaj::Installation
                    } else if taille > 0 {
                        PhaseMaj::Telechargement((recu.load(Ordering::Relaxed) as f32 / taille as f32).min(1.))
                    } else {
                        PhaseMaj::Telechargement(-1.)
                    };
                    cx.notify();
                    true
                });
                if !matches!(encore, Ok(true)) {
                    break;
                }
            }
        })
        .detach();
        cx.spawn(async move |this, cx| {
            let r = cx
                .background_executor()
                .spawn(async move {
                    let r = travail();
                    (r, (maj::serveur_systemd_actif(), maj::serveur_tourne()))
                })
                .await;
            let _ = this.update(cx, |this, cx| {
                match r {
                    (Ok(remplaces), (systemd, tourne)) => {
                        this.maj.remplaces = remplaces;
                        this.maj.serveur_systemd = systemd;
                        this.maj.serveur_tourne = systemd || tourne;
                        this.maj.phase = PhaseMaj::Installee;
                    }
                    (Err(e), _) => {
                        this.maj.phase = PhaseMaj::Erreur(format!("{}{e}", t("Échec de la mise à jour : ")));
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Redémarrer maintenant » (restart now): relaunches the new executable and quits.
    fn maj_redemarrer(&mut self, cx: &mut Context<Self>) {
        match maj::relancer() {
            Ok(()) => cx.quit(),
            Err(e) => {
                self.maj.phase = PhaseMaj::Erreur(format!("{}{e}", t("Échec de la mise à jour : ")));
                cx.notify();
            }
        }
    }

    fn maj_redemarrer_serveur(&mut self, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { maj::redemarrer_serveur() }).await;
            let _ = this.update(cx, |this, cx| {
                match r {
                    Ok(()) => this.maj.serveur_redemarre = true,
                    Err(e) => this.maj.phase = PhaseMaj::Erreur(format!("systemctl : {e}")),
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// The title, the notes, the state and the buttons (the card and the settings).
    fn contenu_maj(&self, plus_tard: bool, cx: &mut Context<Self>) -> Div {
        let m = &self.maj;
        let mut col = div().flex().flex_col().gap(px(8.));
        let Some(d) = &m.disponible else { return col };
        let petit = |texte: String, couleur: Hsla| div().text_size(px(13.)).text_color(couleur).child(texte);
        col = col.child(
            div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .child(div().size(px(8.)).flex_none().rounded(rayon(8.)).bg(th().accent))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(th().texte_fort)
                        .child(t("Jasette %s est disponible").replace("%s", &d.nom)),
                ),
        );
        let notes = d.notes(anglais());
        if !notes.is_empty() {
            col = col.child(div().text_size(px(13.)).text_color(th().texte).line_clamp(5).child(notes.to_string()));
        }
        match &m.phase {
            PhaseMaj::Telechargement(f) => {
                let texte = if *f >= 0. { format!("{} {} %", t("Téléchargement…"), (f * 100.) as u32) } else { t("Téléchargement…").into() };
                col = col.child(petit(texte, th().texte_pale)).child(
                    div().h(px(6.)).w_full().rounded(rayon(3.)).bg(th().trait_fin).child(
                        div().h_full().rounded(rayon(3.)).bg(th().accent).w(gpui::relative(if *f >= 0. { *f } else { 0.3 })),
                    ),
                );
            }
            PhaseMaj::Installation => {
                let texte = if m.installation == maj::Installation::Deb {
                    t("SHA-256 vérifié. La fenêtre du système demande ton mot de passe pour installer le paquet.")
                } else {
                    t("SHA-256 vérifié. Installation…")
                };
                col = col.child(petit(texte.into(), th().texte_pale));
            }
            PhaseMaj::Erreur(e) => col = col.child(petit(e.clone(), th().danger)),
            PhaseMaj::Installee => {
                col = col.child(petit(t("Mise à jour installée. Redémarre Jasette pour l'utiliser.").into(), th().succes));
                let serveur = m.remplaces.iter().any(|n| n == "jasette-serveur");
                let proposer = serveur && m.serveur_systemd && self.reglages.mode_serveur == "serveur";
                if m.serveur_redemarre {
                    col = col.child(petit(t("Serveur Jasette redémarré.").into(), th().succes));
                } else if serveur && (m.serveur_tourne || self.reglages.mode_serveur == "serveur") {
                    col = col.child(petit(
                        t("Le serveur Jasette doit aussi être redémarré : systemctl --user restart jasette-serveur").into(),
                        th().texte_fort,
                    ));
                }
                let mut boutons = div().flex().flex_row().flex_wrap().gap(px(8.)).child(
                    bouton_texte("maj-relancer", t("Redémarrer maintenant"), ACCENT)
                        .on_click(cx.listener(|this, _, _, cx| this.maj_redemarrer(cx))),
                );
                if proposer && !m.serveur_redemarre {
                    boutons = boutons.child(
                        bouton_texte("maj-serveur", t("Redémarrer le serveur Jasette"), AVERTI)
                            .on_click(cx.listener(|this, _, _, cx| this.maj_redemarrer_serveur(cx))),
                    );
                }
                return col.child(boutons);
            }
            _ => {}
        }
        if m.occupe() {
            return col;
        }
        let paquet = m.paquet();
        let mut detail = Vec::new();
        if let Some(p) = &paquet {
            if p.taille > 0 {
                let mo = (p.taille + (1 << 19)) >> 20;
                detail.push(format!("{mo} {}", if anglais() { "MB" } else { "Mo" }));
            }
            detail.push(t(if m.installation == maj::Installation::Deb { "paquet .deb" } else { "archive .tar.gz" }).to_string());
        } else {
            col = col.child(petit(
                t("Jasette ne peut pas se mettre à jour lui-même ici : télécharge la nouvelle version sur le site.").into(),
                th().texte,
            ));
        }
        if !detail.is_empty() {
            col = col.child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail.join(" · ")));
        }
        let mut boutons = div().flex().flex_row().flex_wrap().gap(px(8.)).child(
            bouton_texte("maj-installer", t(if paquet.is_some() { "Mettre à jour" } else { "Ouvrir la page" }), ACCENT)
                .on_click(cx.listener(|this, _, _, cx| this.maj_installer(cx))),
        );
        if plus_tard {
            boutons = boutons.child(
                bouton_texte("maj-plus-tard", t("Plus tard"), 0x8e8e93)
                    .on_click(cx.listener(|this, _, _, cx| this.maj_plus_tard(cx))),
            );
        }
        col.child(boutons)
    }

    /// The « Jasette X est disponible » card, at the bottom of the list.
    fn carte_maj(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.maj.carte_visible() {
            return None;
        }
        Some(
            div()
                .id("carte-maj")
                .absolute()
                .left(px(12.))
                .right(px(12.))
                .bottom(px(14.))
                .occlude()
                // Placed over the list: an almost opaque glass, so the
                // conversations underneath don't mix with the text.
                .child(
                    groupe()
                        .when(!th().sombre && !th().ega, |d| d.bg(blanc(0.97)))
                        .px(px(16.))
                        .py(px(14.))
                        .child(self.contenu_maj(true, cx)),
                )
                .into_any_element(),
        )
    }

    /// Settings > About: the installed version, how it is installed,
    /// and « Chercher une mise à jour ».
    fn apropos_maj(&self, cx: &mut Context<Self>) -> Div {
        let m = &self.maj;
        let installation = match &m.installation {
            maj::Installation::Deb => t("paquet .deb").to_string(),
            maj::Installation::Archive(d) => format!("{} · {}", t("archive .tar.gz"), d.display()),
            maj::Installation::Dev => t("cargo (développement)").to_string(),
            maj::Installation::Autre => t("autre").to_string(),
            maj::Installation::Flatpak => "Flatpak".to_string(),
            maj::Installation::Snap => "Snap Store".to_string(),
        };
        let mut corps = div().flex().flex_col().gap(px(10.)).px(px(16.)).py(px(14.));
        if m.dev() {
            corps = corps.child(
                div().text_size(px(13.)).text_color(th().texte).child(t("Version de développement : mise à jour par git et cargo.")),
            );
        }
        let petit = |texte: String, couleur: Hsla| div().text_size(px(13.)).text_color(couleur).child(texte);
        match (&m.disponible, &m.phase) {
            // Flatpak, snap: a short note instead of the updater.
            _ if m.installation == maj::Installation::Flatpak => {
                corps = corps.child(petit(t("Mises à jour par Flatpak (GNOME Logiciels, Discover ou flatpak update).").into(), th().texte))
            }
            _ if m.installation == maj::Installation::Snap => {
                corps = corps.child(petit(t("Mises à jour par le Snap Store (automatiques, ou snap refresh jasette).").into(), th().texte))
            }
            (Some(d), _) if m.dev() => {
                corps = corps.child(petit(
                    t("La version %s est publiée sur jonathanguernon.net/jasette.").replace("%s", &d.nom),
                    th().texte_fort,
                ))
            }
            (Some(_), _) => corps = corps.child(self.contenu_maj(false, cx)),
            (None, PhaseMaj::Recherche) => corps = corps.child(petit(t("Recherche…").into(), th().texte_pale)),
            (None, PhaseMaj::AJour) => corps = corps.child(petit(t("Jasette est à jour.").into(), th().succes)),
            (None, PhaseMaj::Erreur(e)) => corps = corps.child(petit(e.clone(), th().danger)),
            _ => {}
        }
        if (m.disponible.is_none() || m.dev()) && !m.confine() {
            corps = corps.child(div().flex().flex_row().child(
                bouton_texte("maj-chercher", t(if m.phase == PhaseMaj::Recherche { "Recherche…" } else { "Chercher une mise à jour" }), ACCENT)
                    .on_click(cx.listener(|this, _, _, cx| this.maj_verifier(true, cx))),
            ));
        }
        groupe()
            .mb(px(18.))
            .child(ligne_info("Version installée", maj::nom_installe().to_string()))
            .child(separateur())
            .child(ligne_info("Installé par", installation))
            .child(separateur())
            .child(corps)
    }
}

// ---- Small pieces ----

pub(crate) fn pastille_nombre(n: usize, couleur: Hsla) -> impl IntoElement {
    div()
        .absolute()
        .top(px(-3.))
        .right(px(-3.))
        .min_w(px(18.))
        .h(px(18.))
        .px(px(5.))
        .rounded(rayon(999.))
        .bg(couleur)
        .border_1()
        .border_color(ton(blanc(0.9), th().rail))
        .flex()
        .items_center()
        .justify_center()
        .text_size(px(11.))
        .font_weight(FontWeight::BOLD)
        .text_color(blanc(1.))
        .child(if n > 99 { "99+".to_string() } else { n.to_string() })
}

/// A small « … » bubble whose dots light up in turn: the
/// service is connecting.
fn pastille_chargement(id: &'static str) -> impl IntoElement {
    use gpui::{Animation, AnimationExt};
    let mut bulle = div()
        .absolute()
        .top(px(-4.))
        .right(px(-6.))
        .h(px(14.))
        .px(px(4.))
        .rounded(rayon(999.))
        .bg(th().accent)
        .border_1()
        .border_color(ton(blanc(0.9), th().rail))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(2.));
    for i in 0..3usize {
        bulle = bulle.child(
            div().size(px(3.)).rounded(rayon(999.)).bg(blanc(1.)).with_animation(
                (id, i),
                Animation::new(Duration::from_millis(1100)).repeat(),
                move |d, t| {
                    // Each dot peaks at its third of the cycle.
                    let phase = (t - i as f32 / 3.).rem_euclid(1.);
                    let eclat = (1. - (phase * 2. - 1.).abs()).powf(2.);
                    d.opacity(0.3 + 0.7 * eclat).mt(px(-2. * eclat))
                },
            ),
        );
    }
    bulle
}

fn pastille_alerte() -> impl IntoElement {
    div()
        .absolute()
        .top(px(-3.))
        .right(px(-3.))
        .size(px(18.))
        .rounded(rayon(999.))
        .bg(th().danger)
        .border_1()
        .border_color(ton(blanc(0.9), th().rail))
        .flex()
        .items_center()
        .justify_center()
        .text_size(px(11.))
        .font_weight(FontWeight::BOLD)
        .text_color(blanc(1.))
        .child("!")
}

fn carte_section(titre: &'static str) -> Div {
    let titre = t(titre);
    div()
        .flex()
        .flex_col()
        .w_full()
        .max_w(px(760.))
        .px(px(40.))
        .py(px(30.))
        .child(div().pb(px(12.)).text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(titre))
}

/// A rule between two rows, inset: it never touches the rounded corners.
fn separateur() -> Div {
    div().h(px(1.)).mx(px(16.)).bg(ton(blanc(0.65), th().trait_fin))
}

fn groupe() -> Div {
    verre(0.72, 18.)
        .when(th().sombre, |d| d.bg(th().carte).rounded(rayon(12.)))
        .shadow(ombre_flottante())
        // Sirène: the sunken frame (the shadow above would have erased it).
        .when(th().sirene, |d| d.shadow(retro::relief(true)))
        .flex()
        .flex_col()
        .overflow_hidden()
}

/// « ← Retour », under the add-account screens.
fn lien_retour(id: &'static str) -> gpui::Stateful<Div> {
    div()
        .id(id)
        .mt(px(4.))
        .text_size(px(13.))
        .text_color(th().texte_pale)
        .cursor_pointer()
        .hover(|s| s.opacity(0.7))
        .child(t("← Retour"))
}

/// An error in a card (welcome, add account).
fn boite_erreur(e: String) -> Div {
    div()
        .px(px(14.))
        .py(px(8.))
        .rounded(rayon(14.))
        .bg(alpha(th().danger, 0.08))
        .text_size(px(13.))
        .text_color(th().danger)
        .child(e)
}

fn bouton_texte(id: impl Into<gpui::ElementId>, texte: impl Into<SharedString>, couleur: u32) -> gpui::Stateful<Div> {
    div()
        .id(id)
        .flex_none()
        .px(px(14.))
        .py(px(6.))
        .rounded(rayon(999.))
        .text_size(px(13.))
        .font_weight(FontWeight::SEMIBOLD)
        .cursor_pointer()
        .when(!th().ega, |d| {
            d.bg(ca(couleur, 0.1)).text_color(c(couleur)).hover(|s| s.bg(ca(couleur, 0.18)))
        })
        // In EGA, a DOS button: dark EGA fill, white text, hard drop shadow.
        .when(th().ega, |d| {
            d.bg(ega_fond(c(couleur)))
                .text_color(c(EGA_BLANC))
                .shadow(ombre_flottante())
                .hover(|s| s.bg(ega_snap(c(couleur))))
        })
        .child(texte.into())
}

fn ligne_info(nom: &'static str, valeur: String) -> impl IntoElement {
    let nom = t(nom);
    div()
        .flex()
        .flex_row()
        .gap(px(14.))
        .px(px(16.))
        .py(px(12.))
        .child(div().w(px(150.)).flex_none().text_color(th().texte).child(nom))
        .child(div().flex_1().min_w(px(0.)).truncate().text_color(th().texte_fort).child(valeur))
}

fn ligne_interrupteur(
    id: &'static str,
    titre: impl Into<SharedString>,
    detail: impl Into<SharedString>,
    actif: bool,
    clic: impl Fn(&gpui::ClickEvent, &mut Window, &mut App) + 'static,
) -> impl IntoElement {
    div()
        .id(id)
        .flex()
        .flex_row()
        .items_center()
        .gap(px(14.))
        .px(px(16.))
        .py(px(13.))
        .cursor_pointer()
        .on_click(clic)
        .child(
            div()
                .flex_1()
                // A long detail wraps instead of pushing the switch out of the frame.
                .min_w(px(0.))
                .flex()
                .flex_col()
                .gap(px(2.))
                .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre.into()))
                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail.into())),
        )
        .child(
            div()
                .w(px(44.))
                .h(px(26.))
                .rounded(rayon(999.))
                .p(px(3.))
                .flex()
                .flex_row()
                .when(actif, |d| d.bg(degrade_accent()).justify_end())
                .when(!actif, |d| d.bg(ton(ca(TEXTE_PALE, 0.35), c(0x48484a))).justify_start())
                .child(div().size(px(20.)).rounded(rayon(999.)).bg(blanc(1.)).shadow(ombre_flottante())),
        )
}

/// A blurred color halo behind the glass.
fn halo(couleur: u32, opacite: f32, x: f32, y: f32, taille: f32) -> impl IntoElement {
    div()
        .absolute()
        .left(px(x))
        .top(px(y))
        .size(px(taille))
        .rounded(rayon(taille))
        // No background: only the very blurred shadow draws an edgeless halo.
        .shadow(vec![BoxShadow {
            color: ca(couleur, (opacite * 1.9).min(1.)),
            offset: point(px(0.), px(0.)),
            blur_radius: px(taille * 0.5),
            spread_radius: px(0.),
            inset: false,
        }])
}

/// A conversation's circle: the contact's photo, otherwise their initials on
/// the color Google gives them.
/// The photos of a group's members assembled in the avatar circle:
/// two diagonally, three in a triangle, four in a grid.
fn mosaique(membres: &[(String, String, Option<PathBuf>)], taille: f32) -> AnyElement {
    let n = membres.len().min(4);
    let (d, places): (f32, Vec<(f32, f32)>) = match n {
        1 => (taille, vec![(0., 0.)]),
        2 => {
            let d = taille * 0.66;
            (d, vec![(0., 0.), (taille - d, taille - d)])
        }
        3 => {
            let d = taille * 0.54;
            (d, vec![((taille - d) / 2., 0.), (0., taille - d), (taille - d, taille - d)])
        }
        _ => {
            let d = taille * 0.5;
            (d, vec![(0., 0.), (taille - d, 0.), (0., taille - d), (taille - d, taille - d)])
        }
    };
    let mut boite = div().relative().flex_none().size(px(taille));
    for ((nom, couleur, photo), (x, y)) in membres.iter().zip(places) {
        boite = boite.child(
            div()
                .absolute()
                .left(px(x))
                .top(px(y))
                .child(avatar(nom, couleur, false, photo.as_ref(), d)),
        );
    }
    boite.into_any_element()
}

/// An avatar: round, or in the Live and Sirène frame (src/retro.rs).
fn avatar(nom: &str, couleur: &str, groupe: bool, photo: Option<&PathBuf>, taille: f32) -> AnyElement {
    if retro::retro() {
        return retro::cadre_avatar(taille, |t| avatar_nu(nom, couleur, groupe, photo, t));
    }
    avatar_nu(nom, couleur, groupe, photo, taille)
}

fn avatar_nu(nom: &str, couleur: &str, groupe: bool, photo: Option<&PathBuf>, taille: f32) -> AnyElement {
    // In a Live frame, a square with barely rounded corners.
    let r = if retro::retro() { taille * 0.11 } else { taille };
    if let Some(photo) = photo {
        return div()
            .flex_none()
            .size(px(taille))
            .rounded(rayon(r))
            .overflow_hidden()
            .border_1()
            .border_color(th().bord_avatar)
            .child(
                // Live and Sirène: the pixelated photo, like back in the day (src/retro.rs).
                img(match retro::retro().then(|| retro::photo_pixel(photo)).flatten() {
                    Some(pixel) => gpui::ImageSource::from(pixel),
                    None => gpui::ImageSource::from(photo.clone()),
                })
                .size_full()
                .rounded(rayon(r))
                .object_fit(ObjectFit::Cover),
            )
            .into_any_element();
    }
    let base = hex(couleur).unwrap_or(ACCENT);
    // A very light colour (Snapchat's yellow): dark letters, readable.
    let encre = if snapchat::couleur_claire(base) { c(0x1a1a1a) } else { blanc(1.) };
    let initiales: Option<String> = if groupe {
        None
    } else {
        let lettres: String = nom
            .split_whitespace()
            .filter_map(|m| m.chars().find(|c| c.is_alphanumeric()))
            .take(2)
            .collect::<String>()
            .to_uppercase();
        (!lettres.is_empty() && !lettres.chars().all(|c| c.is_ascii_digit())).then_some(lettres)
    };
    div()
        .flex_none()
        .size(px(taille))
        .rounded(rayon(r))
        .bg(fond_avatar(ca(base, 0.75), c(base)))
        .border_1()
        .border_color(ton(blanc(0.7), th().bord_avatar))
        .flex()
        .items_center()
        .justify_center()
        .text_size(px(taille * 0.38))
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(encre)
        .child(match initiales {
            Some(l) => l.into_any_element(),
            None => icone(if groupe { "users" } else { "user-round" }, taille * 0.48, encre).into_any_element(),
        })
        .into_any_element()
}

fn dessiner_qr(qr: &qrcode::QrCode) -> impl IntoElement {
    let n = qr.width();
    let couleurs = qr.to_colors();
    let case = 5.0;
    let mut grille = div().flex().flex_col();
    for y in 0..n {
        let mut ligne = div().flex().flex_row();
        for x in 0..n {
            let fonce = couleurs[y * n + x] == qrcode::Color::Dark;
            ligne = ligne.child(div().w(px(case)).h(px(case)).bg(if fonce { c(TEXTE_FORT) } else { blanc(1.) }));
        }
        grille = grille.child(ligne);
    }
    grille
}

fn une_ligne(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

fn taille(octets: i64) -> String {
    match octets {
        n if n <= 0 => "Ouvrir".into(),
        n if n < 1024 * 1024 => format!("{} Ko", (n + 1023) / 1024),
        n => format!("{:.1} Mo", n as f64 / (1024. * 1024.)),
    }
}

/// The current time, in milliseconds (like messages' `time`).
fn maintenant_ms() -> i64 {
    chrono::Utc::now().timestamp_millis()
}

fn local(ms: i64) -> Option<chrono::DateTime<chrono::Local>> {
    chrono::DateTime::from_timestamp_millis(ms).map(|d| d.with_timezone(&chrono::Local))
}

const JOURS: [&str; 7] = ["lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi", "dimanche"];
const MOIS: [&str; 12] =
    ["janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."];

/// The interface in English (Settings › Language).
static ANGLAIS: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

fn anglais() -> bool {
    ANGLAIS.load(std::sync::atomic::Ordering::Relaxed)
}

/// The translation of an interface text (written in French in the code).
fn t(fr: &'static str) -> &'static str {
    // Windows: a few texts specific to that version (src/windows.rs).
    #[cfg(target_os = "windows")]
    if let Some(w) = windows::traduire(fr, anglais()) {
        return w;
    }
    if !anglais() {
        return fr;
    }
    match fr {
        "🎤 Message vocal" => "🎤 Voice message",
        "Changer le nom et la photo" => "Change name & picture",
        "Changer la photo" => "Change picture",
        "Nouveau groupe" => "New group",
        "Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)" => {
            "Only visible in Jasette (the service doesn't allow changing the group picture)"
        }
        "Retirer la photo locale" => "Remove local picture",
        "Aucun" => "None",
        "Emoji rapide" => "Quick emoji",
        "Par défaut" => "Default",
        "Créer le groupe" => "Create group",
        "Membres" => "Members",
        "Ajouter une photo" => "Add a picture",
        "Suivant" => "Next",
        "Créer un groupe avec cette personne (ou clic droit)" => "Create a group with this person (or right-click)",
        "Le mood et l'emoji rapide sont à toi seul, dans Jasette. Le nom et la photo sont ceux du groupe, pour tout le monde." => {
            "The mood and quick emoji are yours alone, in Jasette. The name and picture belong to the group, for everyone."
        }
        "Nom" => "Name",
        "Nom (vide : celui du service)" => "Name (empty: the service's)",
        "Rétablir" => "Restore",
        "Image illisible" => "Unreadable image",
        "La photo n'a pas pu être envoyée au serveur Jasette" => "The picture couldn't be sent to the Jasette server",
        "Aussi dans les Contacts Google" => "Also in Google Contacts",
        "Le téléphone jumelé l'enregistre dans son carnet, s'il en a la permission." => {
            "The paired phone saves it in its contacts, if it has permission."
        }
        "📎 Pièce jointe" => "📎 Attachment",
        "Activités" => "Activities",
        "Ajouter un compte" => "Add an account",
        "Annuler" => "Cancel",
        "Aperçu du message" => "Message preview",
        "Aplats gris et fil noir, bulles plates." => "Flat grays, black thread, flat bubbles.",
        "Apparence" => "Appearance",
        "Aperçus des liens" => "Link previews",
        "Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés." => {
            "Jasette fetches the image and title of links (through the Jasette server if there is one). Previews sent by the service are always shown."
        }
        "Aussi pour les autres services (par le nom)" => "Also for the other services (by name)",
        "La photo d'un contact du téléphone remplace celle de Google Messages, par le numéro." => {
            "A phone contact's photo replaces the Google Messages one, matched by number."
        }
        "Seulement quand un seul contact porte exactement le nom de la conversation." => {
            "Only when exactly one contact has the conversation's exact name."
        }
        "Utiliser les photos de mes contacts" => "Use my contacts' photos",
        "À propos" => "About",
        "Archives" => "Archive",
        "Association" => "Pairing",
        "Aucune conversation archivée" => "No archived conversations",
        "Aucune conversation privée : « Rendre privée » est dans le menu ⋮ d'une conversation." => {
            "No private conversations: “Make private” is in a conversation's ⋮ menu."
        }
        "Privées" => "Private",
        "Liste privée" => "Private list",
        "Aucun emoji" => "No emoji",
        "Aucune photo trouvée" => "No photo found",
        "Aucun résultat" => "No results",
        "Aujourd'hui" => "Today",
        "Avatar de Facebook" => "Facebook avatar",
        "Avatar de Google Messages" => "Google Messages avatar",
        "Bientôt disponible" => "Coming soon",
        "Boîte de réception" => "Inbox",
        "Chargement…" => "Loading…",
        "Chargement de l'image…" => "Loading image…",
        "Chargement des archives…" => "Loading archive…",
        "Chargement des conversations…" => "Loading conversations…",
        "Chercher un emoji (en anglais)" => "Search emoji",
        "Choisir" => "Choose",
        "Choisir une image…" => "Choose an image…",
        "Choisissez le thème Verre pour changer de teinte." => "Pick the Glass theme to change the tint.",
        "Choisissez une conversation" => "Pick a conversation",
        "Ciel" => "Sky",
        "Citron" => "Lemon",
        "Compte local" => "Local account",
        "Comptes" => "Accounts",
        "Connecté" => "Connected",
        "Connecter" => "Connect",
        "Avec Messenger" => "With Messenger",
        "Avec Facebook" => "With Facebook",
        "Connectez-vous dans la fenêtre Google…" => "Sign in in the Google window…",
        "Connexion…" => "Connecting…",
        "Connexion annulée" => "Sign-in cancelled",
        "Conversation en lecture seule" => "Read-only conversation",
        "Corail" => "Coral",
        "Déconnecter" => "Disconnect",
        "Demande envoyée au téléphone…" => "Request sent to the phone…",
        "Démarrage" => "Starting",
        "Distribué" => "Delivered",
        "Données" => "Data",
        "Drapeaux" => "Flags",
        "Échec" => "Failed",
        "Envoi…" => "Sending…",
        "Envoyé" => "Sent",
        "Envoyer" => "Send",
        "Google Messages déconnecté" => "Google Messages disconnected",
        "Google Messages vous montre quelques emojis : choisissez le même." => "Google Messages shows you a few emojis: pick the same one.",
        "Hier" => "Yesterday",
        "Image indisponible · réessayer" => "Image unavailable · retry",
        "Indisponible · réessayer" => "Unavailable · retry",
        "Initiale" => "Initial",
        "Lavande" => "Lavender",
        "Lilas" => "Lilac",
        "Les emojis que vous utilisez apparaîtront ici." => "Emojis you use will show up here.",
        "Garder les conversations archivées hors de la boîte de réception" => "Keep archived conversations out of the inbox",
        "Afficher qui est en ligne et qui écrit" => "Show who's online and typing",
        "Sons" => "Sounds",
        "Bulle" => "Bubble",
        "Bois" => "Wood",
        "Aucun son" => "No sounds",
        "Muet" => "Muted",
        "Volume sur cet appareil. Chaque cran relâché fait entendre le son reçu." => "Volume on this device. Each notch you release plays the received sound.",
        "Dans la conversation ouverte : à l'envoi, à la réception et quand on vous écrit." => "In the open conversation: when you send, when you receive and when someone is typing.",
        "Point vert sur les contacts actifs et « … » quand on vous écrit." => "Green dot on active contacts and “…” when someone is typing.",
        "écrit…" => "typing…",
        "Écrit…" => "Typing…",
        "Écrit" => "Typing",
        "Actif maintenant" => "Active now",
        "Cacher les conversations plus anciennes de la boîte de réception" => "Hide older conversations from the inbox",
        "Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours." => "Based on their last message. Pinned and unread ones stay; Favorites, Archives and search always show them.",
        "Tout afficher" => "Show all",
        "jours" => "days",
        "Afficher" => "Show",
        "6 mois" => "6 months",
        "1 an" => "1 year",
        "1 conversation plus ancienne cachée" => "1 older conversation hidden",
        "conversations plus anciennes cachées" => "older conversations hidden",
        "Un nouveau message ne les ramène plus dans la boîte de réception." => "A new message no longer brings them back to the inbox.",
        "Lu" => "Read",
        "Médias" => "Media",
        "Menthe" => "Mint",
        "Messages plus anciens" => "Older messages",
        "Messenger arrive bientôt ; Google Messages est déjà connecté." => "Messenger is coming soon; Google Messages is already connected.",
        "Moi" => "Me",
        "Montrer le texte du message dans la notification." => "Show the message text in the notification.",
        "Non connecté" => "Not connected",
        "Notifications de bureau" => "Desktop notifications",
        "Nourriture" => "Food",
        "Nouveau message" => "New message",
        "Non lus seulement" => "Unread only",
        "Empiler les profils" => "Stack profiles",
        "Réorganiser" => "Reorder",
        "Numéro de téléphone, puis Entrée" => "Phone number, then Enter",
        "Objets" => "Objects",
        "Ouvrir" => "Open",
        "Pêche" => "Peach",
        "Personnes" => "People",
        "Quand Messenger sera connecté" => "Once Messenger is connected",
        "Récents" => "Recent",
        "Rechercher" => "Search",
        "Reconnexion…" => "Reconnecting…",
        "Réglages" => "Settings",
        "Rose" => "Pink",
        "Sans nom" => "Unnamed",
        "Sans photo" => "No photo",
        "Se connecter avec Google" => "Sign in with Google",
        "SMS et RCS" => "SMS and RCS",
        "Sombre" => "Dark",
        "Symboles" => "Symbols",
        "Teinte du verre" => "Glass tint",
        "Téléchargement…" => "Downloading…",
        "Téléphone hors ligne" => "Phone offline",
        "Touchez cet emoji sur votre téléphone" => "Tap this emoji on your phone",
        "Une bulle quand un message arrive et que Jasette n'est pas au premier plan." => "A popup when a message arrives and Jasette isn't in front.",
        "Une photo de votre ordinateur" => "A photo from your computer",
        "Utiliser plutôt un code QR" => "Use a QR code instead",
        "Verre" => "Glass",
        "Verre clair sur halos pastel." => "Light glass over pastel halos.",
        "Vos SMS et RCS de Google Messages, avec tout l'historique, sur votre bureau." => "Your Google Messages SMS and RCS, with full history, on your desktop.",
        "Votre fiche sur le téléphone" => "Your contact card on the phone",
        "Voyages" => "Travel",
        "Le pont s'est arrêté (voir le terminal)." => "The bridge stopped (see the terminal).",
        "Langue" => "Language",
        "Message à {} sur Google Messages" => "Message {} on Google Messages",
        "Teinte du verre · {}" => "Glass tint · {}",
        "Enregistrement {}:{:02} · ↑ pour envoyer" => "Recording {}:{:02} · ↑ to send",
        "NIP Messenger (6 chiffres), puis Entrée" => "Messenger PIN (6 digits), then Enter",
        "Pont Messenger introuvable" => "Messenger bridge not found",
        "Connectez-vous dans la fenêtre Facebook…" => "Sign in in the Facebook window…",
        "Pour voir l'historique chiffré, entrez le NIP de Messenger (celui choisi dans l'app)." => "To see your encrypted history, enter your Messenger PIN (the one set in the app).",
        "Nouvelle conversation Instagram" => "New Instagram chat",
        "Avatar d'Instagram" => "Instagram avatar",
        "Pont introuvable" => "Bridge not found",
        "Connectez-vous dans la fenêtre Instagram…" => "Sign in in the Instagram window…",
        "le pont s'est arrêté. Relancez Jasette pour réessayer." => "the bridge stopped. Restart Jasette to try again.",
        "Ouvrir avec l'ordinateur" => "Open at startup",
        "Jasette s'ouvre toute seule à l'ouverture de session : les messages arrivent dès le départ." => "Jasette opens by itself when you log in, so messages arrive right away.",
        "Icône de l'app" => "App icon",
        "Blanche" => "White",
        "Google Messages, Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok et LinkedIn au même endroit." => {
            "Google Messages, Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok and LinkedIn in one place."
        }
        "Connectez un premier service :" => "Connect a first service:",
        "← Autres services" => "← Other services",
        "Comment utiliser Jasette ici ?" => "How do you want to use Jasette here?",
        "Autonome" => "Standalone",
        "Cet appareil se connecte lui-même à vos services." => "This device connects to your services by itself.",
        "Serveur" => "Server",
        "Cette machine garde les sessions, même Jasette fermée. Vos autres appareils s'y branchent." => "This machine keeps the sessions, even with Jasette closed. Your other devices connect to it.",
        "Client" => "Client",
        "Se brancher à votre serveur Jasette : rien à connecter ici." => "Connect to your Jasette server: nothing to sign in to here.",
        "← Changer de mode" => "← Change mode",
        "Cette machine est le serveur Jasette : les services connectés ici servent à tous vos appareils." => "This machine is the Jasette server: services connected here serve all your devices.",
        "Serveur Jasette" => "Jasette server",
        "Sur cet appareil" => "On this device",
        "Jasette se connecte elle-même à chaque service." => "Jasette connects to each service by itself.",
        "Je suis le serveur Jasette" => "I am the Jasette server",
        "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un Flatpak ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur." => {
            "To make this machine the Jasette server, you need the .deb (or .tar.gz) version: a Flatpak can't install the service. This version can connect to your server."
        }
        "Télécharger le .deb : jasette.net/#telecharger" => "Download the .deb: jasette.net/#telecharger",
        "Pour faire de cette machine le serveur Jasette, il faut la version .deb (ou .tar.gz) : un snap ne peut pas installer le service. Cette version-ci peut se brancher à votre serveur." => {
            "To make this machine the Jasette server, you need the .deb (or .tar.gz) version: a snap can't install the service. This version can connect to your server."
        }
        "Utiliser mon serveur Jasette" => "Use my Jasette server",
        "Serveur hébergé par Jasette" => "Server hosted by Jasette",
        "Pas d'ordinateur allumé en tout temps : Jasette vous prête un serveur." => "No computer that's always on: Jasette lends you a server.",
        "Tous les services passent par votre serveur : rien à connecter ici." => "All services go through your server: nothing to sign in to here.",
        "Un instant…" => "One moment…",
        "Jumeler un appareil" => "Pair a device",
        "Nouveau code" => "New code",
        "Adresse pour les autres appareils :" => "Address for your other devices:",
        "L'autre appareil doit afficher ce code de vérification :" => "The other device must show this verification code:",
        "Valable 10 minutes, pour un seul appareil." => "Valid for 10 minutes, for one device.",
        "Appareils jumelés" => "Paired devices",
        "Aucun autre appareil jumelé." => "No other paired device.",
        "jumelé le" => "paired on",
        "Révoquer" => "Revoke",
        "Cette interface passe par le serveur local" => "This window goes through the local server",
        snapchat::SERVEUR_SEULEMENT => snapchat::SERVEUR_SEULEMENT_EN,
        "Connectez les services dans Comptes." => "Connect services in Accounts.",
        "Tous vos services sont en ligne." => "All your services are online.",
        "Votre %s ne semble pas connecté." => "Your %s doesn't seem connected.",
        "%s se reconnecte…" => "%s is reconnecting…",
        "%s : pont arrêté." => "%s: bridge stopped.",
        "Serveur Jasette injoignable" => "Jasette server unreachable",
        "Vérification de vos services…" => "Checking your services…",
        "Détails" => "Details",
        "Votre serveur" => "Your server",
        "Pour changer de serveur, choisissez « Sur cet appareil », puis jumelez de nouveau." => "To change server, choose “On this device”, then pair again.",
        "Le serveur" => "Does the server",
        "affiche-t-il ce code de vérification ?" => "show this verification code?",
        "Oui, jumeler" => "Yes, pair",
        "Non, annuler" => "No, cancel",
        "Jumelage annulé : les codes ne correspondaient pas." => "Pairing cancelled: the codes did not match.",
        "Sur le serveur : Réglages > Serveur Jasette > Jumeler un appareil. Entrez ici son adresse et le code affiché." => "On the server: Settings > Jasette server > Pair a device. Enter its address and the code shown.",
        "Continuer" => "Continue",
        "Entrez l'adresse du serveur et le code à 6 chiffres qu'il affiche." => "Enter the server address and the 6-digit code it shows.",
        "Adresse du serveur (ex. : thinkcentretc)" => "Server address (e.g. thinkcentretc)",
        "Code de jumelage (6 chiffres)" => "Pairing code (6 digits)",
        "Ne plus l'utiliser" => "Stop using it",
        "Les services se connectent et se déconnectent sur le serveur." => "Services are connected and disconnected on the server.",
        "Copier" => "Copy",
        "Copié" => "Copied",
        "Copier le texte" => "Copy text",
        "Copier le code" => "Copy code",
        "Connexion MCP" => "MCP connection",
        "Branchez Claude (claude.ai, Claude Code), Grok (grok.com, Grok en ligne de commande), ChatGPT (chatgpt.com, Codex) ou Gemini (Gemini CLI) sur les messageries de ce serveur : ils pourront lister vos conversations, les lire et y chercher. Lire ne marque rien comme lu." => {
            "Connect Claude (claude.ai, Claude Code), Grok (grok.com, the Grok command line), ChatGPT (chatgpt.com, Codex) or Gemini (Gemini CLI) to this server's messaging: they can list your conversations, read them and search them. Reading marks nothing as read."
        }
        "Fermée par défaut. Un jeton secret protège l'accès ; Fermer le révoque." => "Closed by default. A secret token protects access; Close revokes it.",
        "Ouvrir ma connexion MCP" => "Open my MCP connection",
        "Adresse du point MCP :" => "MCP endpoint address:",
        "Jeton (secret, comme un mot de passe) :" => "Token (secret, like a password):",
        "Le serveur n'a pas pu ouvrir le port MCP :" => "The server could not open the MCP port:",
        "Régénérer le jeton" => "Regenerate token",
        "Fermer" => "Close",
        "Claude Code" => "Claude Code",
        "Sur une machine qui joint le serveur, dans un terminal :" => "On a machine that can reach the server, in a terminal:",
        "claude.ai" => "claude.ai",
        "claude.ai joint le serveur depuis Internet : il lui faut une adresse HTTPS publique qui mène au port MCP. Au choix (à installer vous-même) : Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), ou un mandataire inverse (Caddy, nginx) avec un certificat." => {
            "claude.ai reaches the server from the Internet: it needs a public HTTPS address leading to the MCP port. Your choice (to install yourself): Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), or a reverse proxy (Caddy, nginx) with a certificate."
        }
        "claude.ai n'envoie pas d'en-tête choisi : donnez-lui l'URL secrète ci-dessous (Réglages > Connecteurs > Ajouter un connecteur personnalisé), en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous." => {
            "claude.ai doesn't send custom headers: give it the secret URL below (Settings > Connectors > Add custom connector), replacing the public name. It contains the token: keep it to yourself."
        }
        "VOTRE-NOM-PUBLIC" => "YOUR-PUBLIC-NAME",
        "Grok" => "Grok",
        "ChatGPT" => "ChatGPT",
        "Gemini CLI" => "Gemini CLI",
        "Sur une machine qui joint le serveur, dans ~/.codex/config.toml :" => "On a machine that can reach the server, in ~/.codex/config.toml:",
        "Codex (ChatGPT en ligne de commande)" => "Codex (ChatGPT on the command line)",
        "chatgpt.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Plugins > + > Add custom MCP server, puis l'URL secrète ci-dessous, en remplaçant le nom public, sans authentification. Elle contient le jeton : gardez-la pour vous." => {
            "chatgpt.com reaches the server from the Internet, like claude.ai: the same public HTTPS address. Plugins > + > Add custom MCP server, then the secret URL below, replacing the public name, with no authentication. It contains the token: keep it to yourself."
        }
        "grok.com" => "grok.com",
        "grok.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Connecteurs > Nouveau connecteur > Personnalisé, puis l'URL secrète ci-dessous, en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous." => {
            "grok.com reaches the server from the Internet, like claude.ai: the same public HTTPS address. Connectors > New connector > Custom, then the secret URL below, replacing the public name. It contains the token: keep it to yourself."
        }
        "Permettre d'envoyer des messages" => "Allow sending messages",
        "Désactivé par défaut. Seulement dans une conversation existante, au plus 5 envois par minute et 30 par heure." => {
            "Off by default. Only in an existing conversation, at most 5 sends per minute and 30 per hour."
        }
        "Pas de connexion au serveur Jasette." => "No connection to the Jasette server.",
        "Le serveur Jasette ne répond pas. S'il est d'une version sans connexion MCP, mettez-le à jour." => {
            "The Jasette server isn't answering. If its version has no MCP connection, update it."
        }
        "Port (déjà rempli par défaut) :" => "Port (filled in by default):",
        "Contact" => "Contact",
        "Créé par" => "Created by",
        "Rechercher dans la conversation" => "Search in conversation",
        "Recherche plus loin…" => "Searching further…",
        "Précédent (Entrée)" => "Previous (Enter)",
        "Suivant (Maj+Entrée)" => "Next (Shift+Enter)",
        "Fermer (Échap)" => "Close (Esc)",
        "Messages" => "Messages",
        "Lu par" => "Read by",
        "Réessayer" => "Retry",
        "Afficher l'heure de chaque message" => "Show the time of every message",
        "Pastille sur l'onglet Canaux" => "Badge on the Channels tab",
        "Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux." => "The number of unread spaces, and the @ of a mention, on the Channels tab.",
        "Pastille sur l'onglet Archives" => "Badge on the Archives tab",
        "Le nombre de conversations archivées non lues sur l'onglet Archives." => "The number of unread archived conversations on the Archives tab.",
        "Le jour et l'heure sous chaque message. Le bouton (i) d'une conversation les bascule." => "The day and time under every message. A conversation's (i) button toggles them.",
        "Archiver" => "Archive",
        "Épingler en haut" => "Pin to top",
        "Désépingler" => "Unpin",
        "Ajouter aux favoris" => "Add to favorites",
        "Ajouter au Head" => "Add to Head",
        "Retirer du Head" => "Remove from Head",
        "Favoris" => "Favorites",
        "Canaux" => "Channels",
        "Aucun favori : ajoutez-en par le menu « … » d'une conversation." => "No favorites yet: add some from a conversation's “…” menu.",
        "Retirer des favoris" => "Remove from favorites",
        "Désarchiver" => "Unarchive",
        "Supprimer la conversation" => "Delete conversation",
        "Confirmer la suppression" => "Confirm delete",
        "Tout marquer comme lu" => "Mark all as read",
        "Archivée par le service : désarchive-la dans son app." => "Archived by the service: unarchive it in its app.",
        "Grille du Head" => "Head grid",
        "Grosseur du texte des messages" => "Message text size",
        "Liste des conversations plus grosse" => "Larger conversation list",
        "Montrer dans la boîte de réception" => "Show in the inbox",
        "Cacher de la boîte de réception" => "Hide from the inbox",
        "Dans la boîte de réception" => "In the inbox",
        // Automatic grouping (src/boite_groupes.rs).
        "Regrouper automatiquement" => "Group automatically",
        "Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés." => {
            "Jasette puts automated senders into a single row, on this device, without sending anything anywhere. Contacts, favorites, pinned conversations, groups and conversations you wrote in are never grouped."
        }
        "Codes de vérification" => "Verification codes",
        "livraisons, factures, alertes" => "deliveries, bills, alerts",
        "confirmations, rappels" => "confirmations, reminders",
        "virements, dépôts, achats, solde, paie" => "transfers, deposits, purchases, balance, pay",
        "Rendez-vous" => "Appointments",
        "Argent" => "Money",
        "Ce n'est pas un rendez-vous" => "Not an appointment",
        "Ce n'est pas de l'argent" => "Not about money",
        "Classer…" => "Classify…",
        "Mettre en sourdine…" => "Mute…",
        "Marquer comme spam" => "Mark as spam",
        "Marquer comme spam et envoyer STOP" => "Mark as spam and send STOP",
        "Envoie le message STOP à ce numéro pour te désinscrire." => "Sends the message STOP to this number to unsubscribe.",
        "Ce n'est pas du spam" => "Not spam",
        "Pas du spam" => "Not spam",
        "Tout vider" => "Empty all",
        "Supprimer" => "Delete",
        "Spam" => "Spam",
        "Elle quitte la boîte de réception, ne notifie plus et va dans Réglages > Spam." => "It leaves the inbox, stops notifying and moves to Settings > Spam.",
        "Aucune conversation marquée comme spam." => "No conversation marked as spam.",
        "Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… »." => "No conversation marked as spam. “Mark as spam” is in a conversation's menu, under “Classify…”.",
        "Mettre en sourdine" => "Mute",
        "Réactiver les notifications" => "Unmute",
        "Pendant 1 heure" => "For 1 hour",
        "Pendant 8 heures" => "For 8 hours",
        "Pendant 24 heures" => "For 24 hours",
        "Pendant 1 semaine" => "For 1 week",
        "Jusqu'à ce que je la réactive" => "Until I turn it back on",
        "Les messages arrivent comme d'habitude, sans notification." => "Messages still arrive as usual, without notifications.",
        "Reclasser…" => "Reclassify…",
        "Classer" => "Classify",
        "Reclasser" => "Reclassify",
        "Ne pas regrouper" => "Don't group",
        "Codes" => "Codes",
        "Promotions" => "Promotions",
        "Avis" => "Notices",
        "nouveau" => "new",
        "nouveaux" => "new",
        "Aucune conversation dans ce groupe" => "No conversations in this group",
        "Ce n'est pas un code" => "Not a code",
        "Ce n'est pas une promo" => "Not a promotion",
        "Ce n'est pas un avis" => "Not a notice",
        "Les services décochés sont cachés de la boîte de réception, des Head, des favoris et des archives. Rien n'est oublié : recochez-les pour les retrouver. Le clic droit sur l'icône d'un service fait la même chose." => "Unchecked services are hidden from the inbox, the Head, favorites and archives. Nothing is forgotten: check them again to bring them back. Right-clicking a service's icon does the same.",
        "Noms, aperçus, heures et titres des Head un peu plus gros." => "Slightly larger names, previews, times and Head titles.",
        "Texte des messages :" => "Message text:",
        "On se voit au chalet vendredi ?" => "See you at the cabin Friday?",
        "Oui ! J'apporte les guimauves." => "Yes! I'm bringing marshmallows.",
        "chargement…" => "loading…",
        "déconnecté" => "disconnected",
        "n'est pas connecté." => "is not connected.",
        "colonnes" => "columns",
        "Tous les Head sont montrés : la grille prend autant de rangées qu'il faut." => "Every Head is shown: the grid takes as many rows as needed.",
        "Nom ou numéro de téléphone" => "Name or phone number",
        "Nouvelle conversation Messenger" => "New Messenger chat",
        "Nouveau message par Google Messages" => "New message via Google Messages",
        "Photos et vidéos" => "Photos & videos",
        "Vocaux" => "Voice",
        "Fichiers" => "Files",
        "Rien ici pour l'instant." => "Nothing here yet.",
        "Seize couleurs et police IBM, comme un PC de 1984." => "Sixteen colors and the IBM font, like a 1984 PC.",
        "Bleu ciel brillant, photos au cadre vert, style messagerie rétro." => "Glossy sky blue, photos in a green frame, retro messenger style.",
        "Gris rétro, reliefs biseautés, barre de titre verte, coins carrés." => "Retro gray, beveled edges, green title bar, square corners.",
        "En ligne" => "Online",
        "Hors ligne" => "Offline",
        "services connectés" => "services connected",
        "service connecté" => "service connected",
        "Dernier message :" => "Last message:",
        "Fichier" => "File",
        "Contacts" => "Contacts",
        "Affichage" => "View",
        "Aide" => "Help",
        "Fichier…" => "File…",
        "Vocal" => "Voice",
        "Options" => "Options",
        "Heures" => "Times",
        "Interface" => "Interface",
        // WhatsApp, Signal and X
        "Numéro, ex. : +1 514 555 1234" => "Number, e.g. +1 514 555 1234",
        "Code X Chat (4 chiffres)" => "X Chat code (4 digits)",
        "Entrez le numéro complet, avec l'indicatif du pays (ex. : +1 514 555 1234)." => {
            "Enter the full number, with the country code (e.g. +1 514 555 1234)."
        }
        "Le code X Chat est fait de 4 chiffres." => "The X Chat code is 4 digits.",
        "Avatar de WhatsApp" => "WhatsApp avatar",
        "Avatar de Signal" => "Signal avatar",
        "Avatar de Telegram" => "Telegram avatar",
        "Avatar de Bluesky" => "Bluesky avatar",
        "Avatar de Discord" => "Discord avatar",
        "Nouvelle conversation Discord" => "New Discord chat",
        "Jeton Discord" => "Discord token",
        "Code lu. Confirmez la connexion sur votre téléphone, dans Discord." => "Code scanned. Confirm the login on your phone, in Discord.",
        "Sur votre téléphone : Discord → Paramètres → Scanner le code QR, puis scannez ce code." => {
            "On your phone: Discord → Settings → Scan QR Code, then scan this code."
        }
        "Jasette lit et envoie vos messages privés Discord (pas les salons des serveurs). Le plus simple : un code QR à scanner avec l'app Discord du téléphone." => {
            "Jasette reads and sends your Discord direct messages (not server channels). The easiest way: a QR code to scan with the Discord app on your phone."
        }
        "Ou collez le jeton de votre compte (Discord dans un navigateur → outils de développement → Réseau → en-tête « Authorization » d'une requête). Ne le donnez à personne : il ouvre votre compte." => {
            "Or paste your account token (Discord in a browser → developer tools → Network → “Authorization” header of a request). Never share it: it opens your account."
        }
        "Collez le jeton de votre compte Discord (une longue suite de lettres et de chiffres, avec deux points)." => {
            "Paste your Discord account token (a long string of letters and digits, with two dots)."
        }
        "Discord n'autorise pas officiellement les clients tiers : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions." => {
            "Discord doesn't officially allow third-party clients: use Jasette at your own risk. Jasette only acts on your actions."
        }
        "Nouvelle conversation Bluesky" => "New Bluesky chat",
        "nom.bsky.social ou courriel" => "name.bsky.social or email",
        "Mot de passe d'app (xxxx-xxxx-xxxx-xxxx)" => "App password (xxxx-xxxx-xxxx-xxxx)",
        "Entrez votre identifiant Bluesky et un mot de passe d'app." => "Enter your Bluesky handle and an app password.",
        "Jasette lit et envoie vos messages privés Bluesky. Il lui faut un mot de passe d'app qui a accès aux messages : dans Bluesky, Réglages → Confidentialité et sécurité → Mots de passe d'app → Ajouter, en cochant « Autoriser l'accès à vos messages privés ». Votre vrai mot de passe n'est jamais demandé." => {
            "Jasette reads and sends your Bluesky direct messages. It needs an app password with access to messages: in Bluesky, Settings → Privacy and security → App passwords → Add, checking “Allow access to your direct messages”. Your real password is never asked for."
        }
        "Ouvrir les mots de passe d'app" => "Open app passwords",
        "Se connecter" => "Sign in",
        "Nouvelle conversation Telegram" => "New Telegram chat",
        "Code reçu dans Telegram" => "Code received in Telegram",
        "Mot de passe Telegram" => "Telegram password",
        "Entrez le code reçu dans Telegram." => "Enter the code received in Telegram.",
        "L'api_id est un nombre et l'api_hash a 32 caractères (lettres a-f et chiffres)." => {
            "The api_id is a number and the api_hash has 32 characters (letters a-f and digits)."
        }
        "Telegram demande à chaque application son propre identifiant. Créez le vôtre, gratuitement : connectez-vous sur my.telegram.org avec votre numéro, ouvrez « API development tools », remplissez le formulaire (nom et nom court au choix), puis copiez ici l'api_id et l'api_hash. Ils restent sur cet appareil (ou sur votre serveur Jasette)." => {
            "Telegram requires each app to have its own identifier. Create yours for free: sign in at my.telegram.org with your number, open “API development tools”, fill in the form (any name and short name), then paste the api_id and api_hash here. They stay on this device (or on your Jasette server)."
        }
        "Application réglée. Pour la changer, entrez un autre api_id et api_hash." => {
            "App set. To change it, enter another api_id and api_hash."
        }
        "Enregistrer" => "Save",
        "Entrez le code que Telegram vient d'envoyer dans l'app Telegram (sur votre téléphone ou un autre appareil connecté), ou par SMS." => {
            "Enter the code Telegram just sent in the Telegram app (on your phone or another signed-in device), or by SMS."
        }
        "Ce compte est protégé par un mot de passe (vérification en deux étapes). Entrez-le pour continuer." => {
            "This account is protected by a password (two-step verification). Enter it to continue."
        }
        "Indice :" => "Hint:",
        "Sur votre téléphone : Telegram → Paramètres → Appareils → Connecter un appareil, puis scannez ce code." => {
            "On your phone: Telegram → Settings → Devices → Link Desktop Device, then scan this code."
        }
        "Entrez votre numéro Telegram, avec l'indicatif du pays : Telegram vous enverra un code." => {
            "Enter your Telegram number, with the country code: Telegram will send you a code."
        }
        "Plus simple : connectez-vous avec un code QR, à scanner sur le téléphone (Paramètres → Appareils → Connecter un appareil)." => {
            "Simpler: sign in with a QR code, scanned on your phone (Settings → Devices → Link Desktop Device)."
        }
        "Se connecter avec un code QR" => "Sign in with a QR code",
        "Recommencer" => "Start over",
        "Avatar de X" => "X avatar",
        "Nouvelle conversation WhatsApp" => "New WhatsApp chat",
        "Nouvelle conversation Signal" => "New Signal chat",
        "Nouvelle conversation X" => "New X chat",
        "Nouveau message par WhatsApp" => "New message via WhatsApp",
        "Nouveau message par Signal" => "New message via Signal",
        "Tout" => "All",
        "Créer un groupe" => "Create a group",
        "Créer" => "Create",
        "Un groupe reste sur un seul service" => "A group stays on a single service",
        "Pas encore offert pour ce service" => "Not offered yet for this service",
        "Nom du groupe (facultatif)" => "Group name (optional)",
        "Choisis au moins deux personnes" => "Pick at least two people",
        "Choisis les personnes du groupe" => "Pick the people for the group",
        "Supprimer : pas encore pour ce service." => "Delete: not yet for this service.",
        "Connectez-vous dans la fenêtre x.com…" => "Sign in in the x.com window…",
        "Connectez-vous dans la fenêtre reddit.com…" => "Sign in in the reddit.com window…",
        "Connexion au chat de Reddit…" => "Connecting to Reddit chat…",
        "Se connecter à reddit.com" => "Sign in to reddit.com",
        "Avatar de Reddit" => "Reddit avatar",
        "Nouvelle conversation Reddit" => "New Reddit chat",
        "Connectez-vous dans la fenêtre threads.com…" => "Sign in in the threads.com window…",
        "Connexion à la messagerie Threads…" => "Connecting to Threads messaging…",
        "Se connecter à threads.com" => "Sign in to threads.com",
        "Avatar de Threads" => "Threads avatar",
        "Requêtes web de threads.com, dgw (mautrix-meta)" => "threads.com's web requests, dgw (mautrix-meta)",
        "Nouvelle conversation Threads" => "New Threads conversation",
        "Jasette lit et envoie vos messages privés Threads (conversations, groupes, demandes de message). Connectez-vous à threads.com dans la fenêtre qui s'ouvre, avec votre compte Instagram : codes et vérifications s'y font comme d'habitude. Le service Instagram de Jasette reste à part." => {
            "Jasette reads and sends your Threads direct messages (conversations, groups, message requests). Sign in to threads.com in the window that opens, with your Instagram account: codes and verification work as usual. Jasette's Instagram service stays separate."
        }
        "Threads n'a pas d'API officielle pour les messages : Meta peut limiter ou bloquer le compte, et le compte Instagram lié. Jasette va lentement et n'agit que sur vos actions. À vos risques." => {
            "Threads has no official messaging API: Meta may limit or block the account, and the linked Instagram account. Jasette goes slowly and only acts on your actions. At your own risk."
        }
        "Connectez-vous dans la fenêtre tiktok.com…" => "Sign in in the tiktok.com window…",
        "Connexion à la messagerie TikTok…" => "Connecting to TikTok messaging…",
        "Se connecter à tiktok.com" => "Sign in to tiktok.com",
        "Avatar de TikTok" => "TikTok avatar",
        "Nouvelle conversation TikTok" => "New TikTok conversation",
        "messagerie du site de TikTok (expérimental)" => "TikTok website messaging (experimental)",
        "Expérimental : Jasette lit et envoie vos messages privés TikTok (texte, réponses, photos, réactions). Connectez-vous à tiktok.com dans la fenêtre qui s'ouvre : code QR, captcha et vérifications s'y font comme d'habitude." => {
            "Experimental: Jasette reads and sends your TikTok direct messages (text, replies, photos, reactions). Sign in to tiktok.com in the window that opens: QR code, captcha and verification work as usual."
        }
        "TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À vos risques." => {
            "TikTok has no official API for messages: Jasette goes through its website's messaging, which its terms don't allow. TikTok may ask for a verification, close the session or restrict the account. At your own risk."
        }
        "Connectez-vous dans la fenêtre linkedin.com…" => "Sign in in the linkedin.com window…",
        "Connexion à la messagerie LinkedIn…" => "Connecting to LinkedIn messaging…",
        "Se connecter à linkedin.com" => "Sign in to linkedin.com",
        "Avatar de LinkedIn" => "LinkedIn avatar",
        "Avatar de Snapchat" => "Snapchat avatar",
        "Avatar d'iMessage" => "iMessage avatar",
        "Nouvelle conversation iMessage" => "New iMessage conversation",
        "iMessage passe par le serveur Jasette de votre Mac : ouvrez Messages sur ce Mac et connectez-vous avec votre identifiant Apple. Rien à faire ici." => {
            "iMessage goes through the Jasette server on your Mac: open Messages on that Mac and sign in with your Apple ID. Nothing to do here."
        }
        "Nouvelle conversation LinkedIn" => "New LinkedIn conversation",
        "Jasette lit et envoie vos messages LinkedIn (conversations, groupes, demandes de message). Connectez-vous à linkedin.com dans la fenêtre qui s'ouvre : captcha et vérifications s'y font comme d'habitude." => {
            "Jasette reads and sends your LinkedIn messages (conversations, groups, message requests). Sign in to linkedin.com in the window that opens: captcha and verification work as usual."
        }
        "LinkedIn surveille l'automatisation : Jasette va lentement et n'agit que sur vos actions. À vos risques." => {
            "LinkedIn watches for automation: Jasette goes slowly and only acts on your actions. At your own risk."
        }
        "Jasette lit et envoie vos messages du chat de Reddit (conversations, groupes, chats de subreddit). Connectez-vous à reddit.com dans la fenêtre qui s'ouvre : captcha et double authentification s'y font comme d'habitude." => {
            "Jasette reads and sends your Reddit chat messages (chats, groups, subreddit chats). Sign in to reddit.com in the window that opens: captcha and two-factor authentication work as usual."
        }
        "Reddit n'a pas d'API officielle pour le chat : utilisez Jasette à vos risques. Jasette n'agit que sur vos actions." => {
            "Reddit has no official chat API: use Jasette at your own risk. Jasette only acts on your actions."
        }
        "Demande de message" => "Message request",
        "Accepter" => "Accept",
        "Ignorer" => "Ignore",
        "Association en cours…" => "Pairing…",
        "Tous vos services sont déjà connectés." => "All your services are already connected.",
        "Sur votre téléphone : WhatsApp → Appareils connectés → Connecter un appareil, puis scannez ce code." => {
            "On your phone: WhatsApp → Linked devices → Link a device, then scan this code."
        }
        "Sur le téléphone, dans « Connecter un appareil », touchez « Associer avec un numéro de téléphone à la place » et tapez ce code." => {
            "On your phone, in “Link a device”, tap “Link with phone number instead” and type this code."
        }
        "Préparation du code QR…" => "Preparing the QR code…",
        "Associer avec un numéro de téléphone" => "Link with a phone number",
        "Recevoir un code" => "Get a code",
        "Sur votre téléphone : Signal → Paramètres → Appareils liés → +, puis scannez ce code." => {
            "On your phone: Signal → Settings → Linked devices → +, then scan this code."
        }
        "Les anciens messages ne sont pas récupérés : seuls ceux reçus après la liaison s'affichent." => {
            "Older messages aren't retrieved: only those received after linking appear."
        }
        "Entrez le code d'accès X Chat (4 chiffres), celui choisi dans X Chat. Il sert une seule fois à récupérer vos clés." => {
            "Enter your X Chat passcode (4 digits), the one you chose in X Chat. It's used once to retrieve your keys."
        }
        "X verrouille X Chat après quelques codes faux." => {
            "X locks X Chat after a few wrong codes."
        }
        "Connexion à X…" => "Connecting to X…",
        "Connectez-vous à x.com dans la fenêtre qui s'ouvre. Jasette vous demandera ensuite votre code X Chat." => {
            "Sign in to x.com in the window that opens. Jasette will then ask for your X Chat code."
        }
        "Se connecter à x.com" => "Sign in to x.com",
        "Nouveau code QR" => "New QR code",
        "← Retour" => "← Back",
        // In-app update (src/maj.rs).
        "Jasette %s est disponible" => "Jasette %s is available",
        "Mettre à jour" => "Update",
        "Plus tard" => "Later",
        "Ouvrir la page" => "Open the page",
        "Chercher une mise à jour" => "Check for updates",
        "Recherche…" => "Checking…",
        "Jasette est à jour." => "Jasette is up to date.",
        "Impossible de joindre jonathanguernon.net. Réessaie plus tard." => {
            "Can't reach jonathanguernon.net. Try again later."
        }
        "SHA-256 vérifié. Installation…" => "SHA-256 verified. Installing…",
        "SHA-256 vérifié. La fenêtre du système demande ton mot de passe pour installer le paquet." => {
            "SHA-256 verified. The system window asks for your password to install the package."
        }
        "Mise à jour installée. Redémarre Jasette pour l'utiliser." => "Update installed. Restart Jasette to use it.",
        "Redémarrer maintenant" => "Restart now",
        "Le serveur Jasette doit aussi être redémarré : systemctl --user restart jasette-serveur" => {
            "The Jasette server must be restarted too: systemctl --user restart jasette-serveur"
        }
        "Redémarrer le serveur Jasette" => "Restart the Jasette server",
        "Serveur Jasette redémarré." => "Jasette server restarted.",
        "Échec de la mise à jour : " => "Update failed: ",
        "Jasette ne peut pas se mettre à jour lui-même ici : télécharge la nouvelle version sur le site." => {
            "Jasette can't update itself here: download the new version from the website."
        }
        "Version de développement : mise à jour par git et cargo." => "Development build: update with git and cargo.",
        "Mises à jour par Flatpak (GNOME Logiciels, Discover ou flatpak update)." => "Updates come through Flatpak (GNOME Software, Discover or flatpak update).",
        "Mises à jour par le Snap Store (automatiques, ou snap refresh jasette)." => "Updates come from the Snap Store (automatic, or snap refresh jasette).",
        "La version %s est publiée sur jonathanguernon.net/jasette." => {
            "Version %s is published on jonathanguernon.net/jasette."
        }
        "Version installée" => "Installed version",
        "Installé par" => "Installed from",
        "paquet .deb" => ".deb package",
        "archive .tar.gz" => ".tar.gz archive",
        "cargo (développement)" => "cargo (development)",
        "Avatar de Slack" => "Slack avatar",
        "Avatar de GroupMe" => "GroupMe avatar",
        "Avatar de IRC" => "IRC avatar",
        "Avatar de Matrix" => "Matrix avatar",
        "Avatar de Mastodon" => "Mastodon avatar",
        "Avatar de XMPP" => "XMPP avatar",
        "Avatar de Zulip" => "Zulip avatar",
        "API web de Slack (comme app.slack.com)" => "Slack web API (like app.slack.com)",
        "API publique GroupMe v3, Faye" => "GroupMe public API v3, Faye",
        "API REST de Mastodon" => "Mastodon REST API",
        "API REST de Zulip" => "Zulip REST API",
        "autre" => "other",
        _ => fr,
    }
}


fn heure(ms: i64, court: bool) -> String {
    use chrono::Datelike;
    let Some(t) = local(ms) else { return String::new() };
    let aujourdhui = chrono::Local::now().date_naive();
    if court && t.date_naive() != aujourdhui {
        if aujourdhui.pred_opt() == Some(t.date_naive()) {
            return crate::t("Hier").into();
        }
        if (aujourdhui - t.date_naive()).num_days() < 7 {
            return JOURS[t.weekday().num_days_from_monday() as usize][..3].to_string();
        }
        // A year other than the current one: the date also carries the year.
        if t.year() != aujourdhui.year() {
            return format!("{} {} {}", t.day(), MOIS[t.month0() as usize], t.year());
        }
        return format!("{} {}", t.day(), MOIS[t.month0() as usize]);
    }
    t.format("%H:%M").to_string()
}

fn jour(ms: i64) -> String {
    use chrono::Datelike;
    let Some(t) = local(ms) else { return String::new() };
    let aujourdhui = chrono::Local::now().date_naive();
    let d = t.date_naive();
    if d == aujourdhui {
        return crate::t("Aujourd'hui").into();
    }
    if aujourdhui.pred_opt() == Some(d) {
        return crate::t("Hier").into();
    }
    format!("{} {} {} {}", JOURS[t.weekday().num_days_from_monday() as usize], d.day(), MOIS[d.month0() as usize], d.year())
}

fn statut(s: &str) -> &'static str {
    match s {
        "ENVOI" => "Envoi…",
        "ÉCHEC" => "Échec",
        s if s.contains("FAILED") => "Échec",
        // Google says « DISPLAYED » for read.
        s if s.contains("READ") || s.contains("DISPLAYED") => "Lu",
        s if s.contains("DELIVERED") => "Distribué",
        s if s.contains("COMPLETE") => "Envoyé",
        s if s.contains("SENDING") || s.contains("YET_TO_SEND") => "Envoi…",
        _ => "",
    }
}

/// Fonts, components and the chosen theme: for the app's window and the quick answer's.
fn preparer_interface(cx: &mut App) {
    if let Err(e) = cx
        .text_system()
        .add_fonts(vec![std::borrow::Cow::Borrowed(include_bytes!("../assets/polices/JasetteEmoji.ttf").as_slice())])
    {
        eprintln!("jasette : police d'emojis : {e}");
    }
    gpui_component::init(cx);
    #[cfg(target_os = "macos")]
    macos::installer_menus(cx);
    gpui_component::Theme::update(cx, |t| {
        t.font_family = POLICE.into();
        t.font_size = px(15.);
        t.radius = px(12.);
        t.radius_lg = px(20.);
        t.focus_ring = false;
        t.input = blanc(0.);
    });
    let reglages = Reglages::charger();
    ANGLAIS.store(reglages.langue == "en", std::sync::atomic::Ordering::Relaxed);
    // Flatpak, snap: the icon comes from the package, the switch is hidden.
    ICONE_EST_BLANCHE.store(reglages.icone == "blanche" && !paquet_confine(), Ordering::Relaxed);
    appliquer_theme(Theme::depuis(&reglages.theme), &reglages.teinte, cx);
}

fn main() {
    #[cfg(target_os = "windows")]
    windows::preparer();
    // « jasette --version »: the version and its number (paquets/empaqueter.sh
    // reads it to write version-linux.json).
    if std::env::args().nth(1).as_deref() == Some("--version") {
        println!("jasette {} {}", maj::nom_installe(), maj::code_installe());
        return;
    }
    // macOS: data in ~/Library/Application Support/Jasette, Homebrew's PATH.
    #[cfg(target_os = "macos")]
    macos::preparer();
    // The quick answer window of a notification (src/reponse.rs).
    #[cfg(target_os = "linux")]
    if std::env::args().nth(1).as_deref() == Some("--repondre") {
        reponse::fenetre();
        return;
    }
    // Without a window: make this machine the Jasette server (like the
    // settings button), for a remote install.
    if std::env::args().any(|a| a == "--devenir-serveur") {
        match installer_serveur() {
            Ok(cfg) => {
                let mut r = Reglages::charger();
                r.serveur = Some(cfg);
                r.mode_serveur = "serveur".into();
                r.garder();
                println!("Cette machine est le serveur Jasette (port {}).", pont::PORT_PAR_DEFAUT);
            }
            Err(e) => {
                eprintln!("jasette : {e}");
                std::process::exit(1);
            }
        }
        return;
    }
    // macOS: the server's LaunchAgent that Jasette wrote follows this app
    // (updated or moved Jasette.app); off the main thread.
    #[cfg(target_os = "macos")]
    std::thread::spawn(macos::suivre_agent_serveur);
    // The notifications of a version before 1.0.9 (Linux), shown by notify-send,
    // which stayed after the app ended (`--wait`): closed.
    #[cfg(target_os = "linux")]
    let _ = std::process::Command::new("pkill")
        .args(["-f", "^notify-send --wait -a Jasette "])
        .stderr(std::process::Stdio::null())
        .status();
    gpui_platform::application().with_assets(Ressources).run(|cx: &mut App| {
        preparer_interface(cx);
        let bounds = Bounds::centered(None, size(px(1280.), px(800.)), cx);
        cx.open_window(
            WindowOptions {
                window_bounds: Some(WindowBounds::Windowed(bounds)),
                window_decorations: Some(gpui::WindowDecorations::Client),
                window_background: gpui::WindowBackgroundAppearance::Transparent,
                app_id: Some(id_bureau()),
                ..gpui_component::TitleBar::window_options()
            },
            |window, cx| {
                let vue = cx.new(|cx| Jasette::new(window, cx));
                cx.new(|cx| Root::new(vue, window, cx))
            },
        )
        .expect("fenêtre");
        cx.activate(true);
    });
}

/// A JSON string, or `null` (empty).
fn chaine_ou_nul<'de, D: serde::Deserializer<'de>>(d: D) -> Result<String, D::Error> {
    Ok(Option::<String>::deserialize(d)?.unwrap_or_default())
}

/// The messages of a `messages` page, one by one: an unreadable message is
/// skipped, it does not wipe the whole page (an empty page is « authoritative » and
/// would empty the thread).
fn lire_messages(items: &Value) -> Vec<Msg> {
    items
        .as_array()
        .map(|l| {
            l.iter()
                .filter_map(|x| match serde_json::from_value::<Msg>(x.clone()) {
                    Ok(m) => Some(m),
                    Err(e) => {
                        eprintln!("jasette : message illisible ignoré : {e}");
                        None
                    }
                })
                .collect()
        })
        .unwrap_or_default()
}

// ---- Attachment downloads ----

/// The all-accounts gallery: at most this many conversations loaded,
/// and this many images downloaded on their own (the first ones in the grid).
const GALERIE_CONVS: usize = 40;
const GALERIE_IMAGES: usize = 48;

/// With no known place on screen (thread not drawn yet), the last
/// messages are the visible ones: the thread opens at the bottom.
const DERNIERS_SANS_PLACE: usize = 12;

/// Should this media be requested from the bridge? Never if already there or requested;
/// after a failure, only on a gesture (`explicite`): no loop.
fn a_demander(id: &str, deja_la: bool, en_cours: bool, echoue: bool, explicite: bool) -> bool {
    !id.is_empty() && !deja_la && !en_cours && (explicite || !echoue)
}

/// The key, in `demandes`, of an attachment's original (`full` request).
fn cle_original(id: &str) -> String {
    format!("{id}\u{0}full")
}

/// Discord only gives a thumbnail of its images for display.
/// An image's size (its header only), kept: the thread asks at each drawing.
fn dimensions_image(chemin: &std::path::Path) -> Option<(u32, u32)> {
    static VUES: LazyLock<Mutex<HashMap<PathBuf, (u32, u32)>>> = LazyLock::new(|| Mutex::new(HashMap::new()));
    if let Some(d) = VUES.lock().ok()?.get(chemin) {
        return Some(*d);
    }
    let d = image::image_dimensions(chemin).ok().filter(|(w, h)| *w > 0 && *h > 0)?;
    VUES.lock().ok()?.insert(chemin.to_path_buf(), d);
    Some(d)
}

/// A downloaded (or sent) video's first frame, made once in the background
/// and kept in <data>/vignettes-video/. None while it's being made, or when no
/// tool can make it (ffmpeg; qlmanage on macOS): the frame stays dark with its ▶.
fn vignette_video(video: &std::path::Path) -> Option<PathBuf> {
    use std::hash::{Hash, Hasher};
    static EN_COURS: LazyLock<Mutex<HashSet<PathBuf>>> = LazyLock::new(|| Mutex::new(HashSet::new()));
    let mut h = std::collections::hash_map::DefaultHasher::new();
    video.hash(&mut h);
    std::fs::metadata(video).map(|m| m.len()).unwrap_or(0).hash(&mut h);
    let dossier = dossier_donnees().join("vignettes-video");
    let dest = dossier.join(format!("{:016x}.jpg", h.finish()));
    if dest.is_file() {
        return Some(dest);
    }
    if !video.is_file() || !EN_COURS.lock().ok()?.insert(dest.clone()) {
        return None;
    }
    let video = video.to_path_buf();
    std::thread::spawn(move || {
        let _ = std::fs::create_dir_all(&dossier);
        let tmp = dest.with_extension("tmp.jpg");
        let ok = std::process::Command::new("ffmpeg")
            .args(["-v", "error", "-y", "-ss", "0.5", "-i"])
            .arg(&video)
            .args(["-frames:v", "1", "-vf", "scale='min(640,iw)':-2"])
            .arg(&tmp)
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
            .is_ok_and(|s| s.success())
            && tmp.is_file();
        if ok {
            let _ = std::fs::rename(&tmp, &dest);
        } else if cfg!(target_os = "macos") {
            // Quick Look's thumbnail (PNG, named after the file).
            let ql = dossier.join("ql");
            let _ = std::fs::create_dir_all(&ql);
            let ok = std::process::Command::new("qlmanage")
                .args(["-t", "-s", "640", "-o"])
                .arg(&ql)
                .arg(&video)
                .stdout(std::process::Stdio::null())
                .stderr(std::process::Stdio::null())
                .status()
                .is_ok_and(|s| s.success());
            let png = ql.join(format!("{}.png", video.file_name().unwrap_or_default().to_string_lossy()));
            if ok && png.is_file() {
                let _ = std::fs::rename(&png, &dest);
            }
        }
        let _ = std::fs::remove_file(&tmp);
    });
    None
}

fn vignette_possible(p: &Piece) -> bool {
    p.media_id.starts_with("dc:") && p.est_image()
}

/// The messages (indices) on screen or nearly: their place (top, bottom) in
/// the window clips the view enlarged by one view height at top and bottom.
/// With no known place at all, the last DERNIERS_SANS_PLACE.
fn messages_visibles(places: &[Option<(f32, f32)>], haut: f32, bas: f32) -> Vec<usize> {
    let n = places.len();
    let marge = (bas - haut).max(0.);
    if bas <= haut || places.iter().all(Option::is_none) {
        return (n.saturating_sub(DERNIERS_SANS_PLACE)..n).collect();
    }
    places
        .iter()
        .enumerate()
        .filter(|(i, p)| match p {
            Some((h, b)) => *b >= haut - marge && *h <= bas + marge,
            // Arrived since the last draw: at the bottom of the thread.
            None => i + DERNIERS_SANS_PLACE >= n,
        })
        .map(|(i, _)| i)
        .collect()
}

#[cfg(test)]
mod essais_medias {
    use super::*;

    // An iPhone's MMS photo (« image/JPG », or octet-stream and « .JPG »): an image.
    #[test]
    fn photo_iphone_est_une_image() {
        let p: Piece = serde_json::from_str(r#"{"media_id":"m","key":null,"mime":"image/JPG","name":"IMG_0001.JPG"}"#).unwrap();
        assert!(p.est_image());
        assert_eq!(p.mime, "image/jpeg");
        assert_eq!(mime_regulier("application/octet-stream", "IMG_0001.JPG"), "image/jpeg");
        assert_eq!(mime_regulier("", "clip.MOV"), "video/quicktime");
        assert_eq!(mime_regulier("application/octet-stream", "notes.pdf"), "application/octet-stream");
        assert_eq!(mime_regulier("image/png", "x.jpg"), "image/png");
    }

    // A media that failed is not requested again on its own, only on click.
    #[test]
    fn pas_de_boucle_apres_un_echec() {
        assert!(a_demander("dc:1", false, false, false, false));
        assert!(!a_demander("dc:1", false, false, true, false), "redemandé en boucle");
        assert!(a_demander("dc:1", false, false, true, true), "le clic doit réessayer");
        assert!(!a_demander("dc:1", true, false, false, true), "déjà là");
        assert!(!a_demander("dc:1", false, true, false, true), "déjà demandé");
        assert!(!a_demander("", false, false, false, true));
    }

    // Only messages on screen (within one height) are downloaded.
    #[test]
    fn seulement_le_visible() {
        // View from 100 to 600; 100 px messages stacked, from -2000 to 1500.
        let places: Vec<Option<(f32, f32)>> = (0..35).map(|i| Some((-2000. + 100. * i as f32, -1900. + 100. * i as f32))).collect();
        let v = messages_visibles(&places, 100., 600.);
        assert_eq!(v.first(), Some(&15)); // -500..-400 touches 100 - 500
        assert_eq!(v.last(), Some(&31)); // 1100..1200 touches 600 + 500
        assert!(v.len() < 20, "trop : {v:?}");
        // Nothing drawn yet: only the last ones.
        let v = messages_visibles(&vec![None; 50], 0., 0.);
        assert_eq!(v, (38..50).collect::<Vec<_>>());
        // A message arrived since the last draw (no place): at the bottom, kept.
        let mut p = places.clone();
        p.push(None);
        assert!(messages_visibles(&p, 100., 600.).contains(&35));
    }

    // Reddit sends `"key": null`: the page is still read (before: the whole
    // thread empty), and an unreadable message only skips itself.
    #[test]
    fn page_reddit_avec_cle_nulle() {
        let items = json!([
            {"id": "$a", "conv": "!r1:reddit.com", "text": "salut", "time": 1},
            {"id": "$b", "conv": "!r1:reddit.com", "time": 2,
             "attachments": [{"media_id": "mxc://reddit.com/x", "key": null, "mime": "image/png", "name": "x.png", "size": 3, "w": 10, "h": 10}]},
            {"id": 42, "conv": "!r1:reddit.com"}
        ]);
        let l = lire_messages(&items);
        assert_eq!(l.len(), 2);
        assert_eq!(l[1].attachments[0].key, "");
        assert!(lire_messages(&Value::Null).is_empty());
    }

    #[test]
    fn fichiers_sonores_reconnus() {
        let piece = |mime: &str, nom: &str| -> Piece { serde_json::from_value(json!({"media_id": "id", "mime": mime, "name": nom})).unwrap() };
        assert!(piece("audio/ogg; codecs=opus", "").est_audio());
        assert!(piece("audio/mp4", "").est_audio());
        // An Ogg file sent as a document, or without a type: its type or its name says it.
        assert!(piece("application/ogg", "note.ogg").est_audio());
        assert!(piece("", "vocal-20261130.OGG").est_audio());
        assert!(piece("application/octet-stream", "memo.opus").est_audio());
        assert!(!piece("video/ogg", "film.ogg").est_audio());
        assert!(!piece("image/jpeg", "photo.jpg").est_audio());
        assert!(!piece("application/pdf", "facture.pdf").est_audio());
        assert!(!piece("", "").est_audio());
    }

    #[test]
    fn vignettes_de_discord_seulement() {
        let piece = |id: &str, mime: &str| -> Piece { serde_json::from_value(json!({"media_id": id, "mime": mime})).unwrap() };
        assert!(vignette_possible(&piece("dc:1", "image/png")));
        assert!(!vignette_possible(&piece("t:1", "image/png")));
        assert!(!vignette_possible(&piece("dc:2", "application/pdf")));
        assert_ne!(cle_original("dc:1"), "dc:1");
    }
}

#[cfg(test)]
mod essais_reglages {
    use super::*;

    /// The order of services: by default, the old one; a service missing from
    /// the list (added later) goes to the end; an unknown key is ignored.
    #[test]
    fn ordre_des_services() {
        let cles = |l: &[Service]| l.iter().map(|s| s.cle()).collect::<Vec<_>>();
        let defaut: Vec<Service> = std::iter::once(Service::GoogleMessages).chain(SERVICES_META).collect();
        assert_eq!(cles(&ordonner_services(&[])), cles(&defaut));
        let ordre: Vec<String> = ["signal", "inconnu", "google", "signal", "x"].iter().map(|s| s.to_string()).collect();
        let l = ordonner_services(&ordre);
        assert_eq!(l.len(), 23);
        assert_eq!(cles(&l[..4]), ["signal", "google", "x", "messenger"]);
        assert!(*l.last().unwrap() == Service::Claude);
        // A full order saved before Zulip: Zulip goes to the end.
        let sans: Vec<String> = defaut.iter().rev().filter(|s| **s != Service::Zulip).map(|s| s.cle().to_string()).collect();
        let l = ordonner_services(&sans);
        assert!(l[0] == Service::Claude);
        assert!(*l.last().unwrap() == Service::Zulip);
        // Saved before the new bridges: they come after, in the default order.
        let ancien: Vec<String> = defaut.iter().take(14).map(|s| s.cle().to_string()).collect();
        let l = ordonner_services(&ancien);
        assert_eq!(cles(&l[14..]), ["slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip", "snapchat", "claude"]);
        // Swapping two services keeps the others in place.
        let mut r = Reglages::default();
        r.echanger_services(Service::GoogleMessages, Service::Messenger);
        assert_eq!(cles(&r.services_ordonnes()[..3]), ["messenger", "google", "instagram"]);
        // The order is a mark: it goes through the marks block (and the server).
        assert_eq!(r.bloc().copie.listes.ordre_services, r.ordre_services);
        let mut b = r.bloc();
        b.copie.listes.ordre_services = vec!["x".into()];
        r.poser_bloc(b);
        assert_eq!(r.ordre_services, vec!["x".to_string()]);
    }

    /// The « Cacher les conversations plus anciennes » filter: the age of the last
    /// message, pinned ones, unread ones, the value 0 (show everything).
    #[test]
    fn cacher_conversations_anciennes() {
        let jour = 86_400_000_i64;
        let maintenant = 1_000 * jour;
        let conv = |age_jours: i64, unread: bool| -> Conv {
            serde_json::from_value(serde_json::json!({
                "id": "m:1", "name": "Essai", "time": maintenant - age_jours * jour, "unread": unread,
            }))
            .unwrap()
        };
        // Older than the duration: hidden; more recent: visible.
        assert!(trop_ancienne(&conv(31, false), 30, false, maintenant));
        assert!(!trop_ancienne(&conv(29, false), 30, false, maintenant));
        assert!(trop_ancienne(&conv(8, false), 7, false, maintenant));
        assert!(!trop_ancienne(&conv(200, false), 365, false, maintenant));
        // Pinned: visible.
        assert!(!trop_ancienne(&conv(400, false), 30, true, maintenant));
        // Unread: visible (never an unread message hidden).
        assert!(!trop_ancienne(&conv(400, true), 30, false, maintenant));
        // 0: show everything.
        assert!(!trop_ancienne(&conv(4000, false), 0, false, maintenant));
        // Unknown time: visible.
        let mut inconnue = conv(0, false);
        inconnue.time = 0;
        assert!(!trop_ancienne(&inconnue, 7, false, maintenant));
        // The notches and their names.
        assert_eq!(CACHER_APRES_JOURS[0], 0);
        assert_eq!(nom_cacher_apres(182), "6 mois");
        assert_eq!(nom_cacher_apres(15), "15 jours");
    }

    /// load/save in a .cache folder (JASETTE_DATA), never in the real data.
    #[test]
    fn colonnes_du_head() {
        let c = |v: &str| Reglages { head_grille: v.into(), ..Reglages::default() }.colonnes_head();
        assert_eq!(c(""), 4);
        assert_eq!(c("5"), 5);
        assert_eq!(c("8x3"), 6);
        assert_eq!(c("4x2"), 4);
        assert_eq!(c("2"), 3);
        assert_eq!(c("n'importe"), 4);
    }

    #[test]
    fn reglages_robustes() {
        let d = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache/essai-reglages");
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        // SAFETY: the only test of this binary that reads JASETTE_DATA.
        unsafe { std::env::set_var("JASETTE_DATA", &d) };
        let f = d.join("reglages.json");

        // An older file (without the sync fields), with an unknown field.
        std::fs::write(&f, r#"{"theme":"ega","etoiles":["a","m:b"],"favoris":["h"],"futur":{"x":1}}"#).unwrap();
        let mut r = Reglages::charger();
        assert_eq!(r.etoiles, ["a", "m:b"]);
        assert_eq!(r.head, ["h"]);
        assert_eq!(r.marques_version, 0);
        r.garder();
        let v: Value = serde_json::from_str(&std::fs::read_to_string(&f).unwrap()).unwrap();
        assert_eq!(v["futur"]["x"], 1, "champ inconnu gardé");
        assert!(d.join("reglages.json.bak").is_file());

        // A damaged field: the others are still read.
        std::fs::write(&f, r#"{"theme":"verre","etoiles":["a","m:b"],"notifications":"oui","epingles":["p"]}"#).unwrap();
        let r = Reglages::charger();
        assert_eq!(r.theme, "verre");
        assert_eq!(r.etoiles, ["a", "m:b"]);
        assert_eq!(r.epingles, ["p"]);
        assert!(r.notifications, "défaut pour le champ illisible");
        assert!(d.join("reglages.json.illisible").is_file());

        // Not JSON at all: the .bak copy.
        let mut r = Reglages::charger();
        r.etoiles = vec!["z".into()];
        r.garder(); // .bak = the damaged file (valid JSON), then the good one
        r.garder(); // .bak = the good one
        std::fs::write(&f, "{ tronqué").unwrap();
        let r = Reglages::charger();
        assert_eq!(r.etoiles, ["z"], "repli sur .bak");

        // Two instances: a freshly started one (empty lists) does not overwrite
        // those another one has written since.
        std::fs::write(&f, r#"{"etoiles":[]}"#).unwrap();
        let mut neuve = Reglages::charger();
        let mut autre = Reglages::charger();
        autre.etoiles = vec!["a".into(), "b".into()];
        autre.garder();
        neuve.theme = "ega".into(); // an unrelated setting
        neuve.garder();
        let r = Reglages::charger();
        assert_eq!(r.etoiles, ["a", "b"], "listes gardées");
        assert_eq!(r.theme, "ega");
        assert_eq!(neuve.etoiles, ["a", "b"], "l'instance suit");
        // But deliberately emptying a list, from an up-to-date copy, is allowed.
        let mut r = Reglages::charger();
        r.etoiles.clear();
        r.garder();
        assert!(Reglages::charger().etoiles.is_empty());
        // Both changed: union.
        std::fs::write(&f, r#"{"etoiles":["a"]}"#).unwrap();
        let mut x = Reglages::charger();
        let mut y = Reglages::charger();
        x.etoiles.push("x".into());
        x.garder();
        y.etoiles.push("y".into());
        y.garder();
        assert_eq!(Reglages::charger().etoiles, ["a", "y", "x"]);

        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(std::fs::metadata(&f).unwrap().permissions().mode() & 0o777, 0o600);
        }
        let _ = std::fs::remove_dir_all(&d);
    }
}

#[cfg(test)]
mod essais_rail {
    use super::tuiles_rail;

    /// The rail: everything that fits, otherwise the tiles that fit minus one and « ••• ».
    #[test]
    fn debordement_des_services() {
        // 9 services × 52 px + 12 of margin = 480 px: everything fits, no « ••• ».
        assert_eq!(tuiles_rail(9, 480., 52., 12.), (9, false));
        assert_eq!(tuiles_rail(9, 2000., 52., 12.), (9, false));
        // One pixel less: 8 slots, 7 services and « ••• » (the last two go).
        assert_eq!(tuiles_rail(9, 479., 52., 12.), (7, true));
        // Very short window: « ••• » alone.
        assert_eq!(tuiles_rail(4, 60., 52., 12.), (0, true));
        assert_eq!(tuiles_rail(4, -100., 52., 12.), (0, true));
        assert_eq!(tuiles_rail(0, 10., 52., 12.), (0, false));
    }
}
