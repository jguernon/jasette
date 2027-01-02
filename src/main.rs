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
// Desktop interactions and views.
mod services;
mod boite;
mod medias;
mod notifications;
mod evenements;
mod recherche;
mod envoi;
mod avatars;
mod rail;
mod liste;
mod fil;
mod bulles;
mod composeur;
mod panneau_fil;
mod vue_reglages;
mod vue_comptes;
mod vue_serveur;
mod connexion;

mod apercu;
mod resume;
mod cache;
mod pont;
mod prive;
mod auto_clean;
mod appels;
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

// ---- Appearance themes ----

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
    /// Material 3 Expressive: tonal surfaces, violet actions and a mint selection.
    Expressive,
    ExpressiveDark,
}

impl Theme {
    fn id(self) -> &'static str {
        match self {
            Theme::Sombre => "sombre",
            Theme::Expressive => "expressive",
            Theme::ExpressiveDark => "expressive_dark",
            Theme::Verre => "verre",
            Theme::Ega => "ega",
            Theme::Live => "live",
            Theme::Sirene => "sirene",
        }
    }
    /// The theme for a settings id; dark by default.
    fn depuis(id: &str) -> Self {
        match id {
            "expressive" => Theme::Expressive,
            "expressive_dark" => Theme::ExpressiveDark,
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

fn expressive() -> bool {
    matches!(theme(), Theme::Expressive | Theme::ExpressiveDark)
}

fn theme() -> Theme {
    match THEME.load(Ordering::Relaxed) {
        x if x == Theme::Expressive as u8 => Theme::Expressive,
        x if x == Theme::ExpressiveDark as u8 => Theme::ExpressiveDark,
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
    if th().ega || th().sirene {
        px(0.)
    } else if expressive() && (12.0..24.0).contains(&r) {
        px(r + 5.)
    } else {
        px(r)
    }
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
    fn expressive() -> Self {
        Palette {
            sombre: false,
            ega: false,
            live: false,
            sirene: false,
            fond: c(0xf1eafa),
            rail: c(0xe9dffd),
            liste: c(0xf1eafa),
            fil: c(0xf7f2ff),
            rayon_rail: 28.,
            rayon_liste: 28.,
            rayon_fil: 32.,
            marge: 10.,
            ecart: 8.,
            marge_fil: 0.,
            givre_liste: c(0xf1eafa),
            givre_fil: c(0xf7f2ff),
            surface: c(0xe9dffd),
            surface_bord: gpui::transparent_black(),
            champ: c(0xe9dffd),
            choisi: c(0xafeedd),
            survol: c(0xd9f8ef),
            trait_fin: c(0xdad1e6),
            menu: c(0xfffaff),
            menu_champ: c(0xe9dffd),
            carte: c(0xfffaff),
            texte_fort: c(0x241837),
            texte: c(0x453955),
            texte_pale: c(0x60556f),
            apercu: c(0x544963),
            icone: c(0x544963),
            accent: c(0x5a2bb8),
            expediteur: c(0x994059),
            jour_fond: c(0xffdccc),
            jour_texte: c(0x702b12),
            heure_recue: c(0x60556f),
            bord_avatar: c(0xfffaff),
            danger: c(0xb3261e),
            succes: c(0x00664e),
            averti: c(0x904100),
        }
    }
    fn expressive_dark() -> Self {
        Palette {
            sombre: true,
            ega: false,
            live: false,
            sirene: false,
            fond: c(0x000000),
            rail: c(0x292338),
            liste: c(0x000000),
            fil: c(0x000000),
            rayon_rail: 28.,
            rayon_liste: 28.,
            rayon_fil: 32.,
            marge: 10.,
            ecart: 8.,
            marge_fil: 0.,
            givre_liste: c(0x000000),
            givre_fil: c(0x000000),
            surface: c(0x292338),
            surface_bord: gpui::transparent_black(),
            champ: c(0x292338),
            choisi: c(0x12483f),
            survol: c(0x302744),
            trait_fin: c(0x473e56),
            menu: c(0x191520),
            menu_champ: c(0x292338),
            carte: c(0x191520),
            texte_fort: c(0xfbf6ff),
            texte: c(0xeae0f7),
            texte_pale: c(0xc0b5d1),
            apercu: c(0xd5c8e7),
            icone: c(0xd5c8e7),
            accent: c(0xccb4ff),
            expediteur: c(0xffb2ca),
            jour_fond: c(0x56311e),
            jour_texte: c(0xffdcca),
            heure_recue: c(0xc0b5d1),
            bord_avatar: c(0x191520),
            danger: c(0xffaba5),
            succes: c(0x79e3c8),
            averti: c(0xffb78b),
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
    static EXPRESSIVE: LazyLock<Palette> = LazyLock::new(Palette::expressive);
    static EXPRESSIVE_DARK: LazyLock<Palette> = LazyLock::new(Palette::expressive_dark);
    static SOMBRE: LazyLock<Palette> = LazyLock::new(Palette::sombre);
    static EGA: LazyLock<Palette> = LazyLock::new(Palette::ega);
    static LIVE: LazyLock<Palette> = LazyLock::new(Palette::live);
    static SIRENE: LazyLock<Palette> = LazyLock::new(Palette::sirene);
    match theme() {
        Theme::Sombre => &SOMBRE,
        Theme::Expressive => &EXPRESSIVE,
        Theme::ExpressiveDark => &EXPRESSIVE_DARK,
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
    if th().sombre || expressive() {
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
    } else if th().sombre || expressive() {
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
    if th().sombre || th().sirene || expressive() {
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
    if expressive() {
        return div().bg(if opacite >= 0.9 { th().menu } else { th().champ }).rounded(rayon(r));
    }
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
    if expressive() {
        return c(if th().sombre { 0x7041cc } else { 0x6638cb }).into();
    }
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
    Sms,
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
            Service::Sms => t("SMS du téléphone"),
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
            Service::Sms => t("SMS du téléphone"),
            Service::Slack => "Slack",
            Service::GroupMe => "GroupMe",
            Service::Irc => "IRC",
            Service::Matrix => "Matrix",
            Service::Mastodon => "Mastodon",
            Service::Xmpp => "XMPP",
            Service::Zulip => "Zulip",
            Service::Claude => t("IA"),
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
            Service::Sms => "sms:",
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
            Service::Sms => "sms",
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
        matches!(self, Service::Threads | Service::WhatsApp | Service::Signal | Service::X | Service::Telegram | Service::Bluesky | Service::Discord | Service::Reddit | Service::TikTok | Service::LinkedIn | Service::Snapchat | Service::IMessage | Service::Sms | Service::Claude) || self.ouvert()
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
            Service::Sms => "r-sms",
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
            Service::Sms => "chargement-sms",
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
const SERVICES_META: [Service; 23] = [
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
    Service::Sms,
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
        Service::Sms => return image_service_svg(s, taille),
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

// The launcher has its own margin and squircle. Give GPUI a full square
// so the same image corner mask as Google Messages defines the entire edge.
fn svg_sms(blanche: bool, cote: u32) -> String {
    let source = if blanche { include_str!("../assets/jasette-blanc.svg") } else { include_str!("../assets/jasette.svg") };
    source.replace(r#"viewBox="0 0 512 512" width="512" height="512""#,
                   &format!(r#"viewBox="40 40 432 432" width="{cote}" height="{cote}""#))
        .replace(r##"<use href="#tuile""##, r#"<rect x="40" y="40" width="432" height="432""#)
}

/// GPUI rasterizes SVGs at their declared size (×2).
fn image_service_svg(s: Service, taille: f32) -> Arc<gpui::Image> {
    static CACHE: std::sync::OnceLock<Mutex<HashMap<(u8, u32), Arc<gpui::Image>>>> = std::sync::OnceLock::new();
    let cle = if s == Service::Sms { ICONE_EST_BLANCHE.load(Ordering::Relaxed) as u8 } else { 2 };
    let cote = taille.ceil().max(1.) as u32;
    let mut cache = CACHE.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
    cache.entry((cle, cote)).or_insert_with(|| {
        let texte = if s == Service::Sms {
            svg_sms(cle == 1, cote)
        } else {
            include_str!("../assets/services/x.svg").replacen("<svg ", &format!(r#"<svg width="{cote}" height="{cote}" "#), 1)
        };
        Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Svg, texte.into_bytes()))
    }).clone()
}

/// A service tile: its official icon on a rounded white square,
/// as in the Play Store. The image is rounded too: GPUI doesn't
/// clip children to their parent's corners.
/// A stacked row's logos: the newest service whole on the right, the
/// others behind it towards the left (newest closest), each showing a part.
fn logos_empiles(principal: Service, autres: &[Service], taille: f32) -> AnyElement {
    if autres.is_empty() {
        return badge_service(principal, taille).into_any_element();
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
    pile.child(div().absolute().top(px(0.)).right(px(0.)).child(badge_service(principal, taille))).into_any_element()
}

fn badge_service(s: Service, taille: f32) -> Div {
    logo_image(image_service(s, taille), taille, false)
}

fn logo(s: Service, taille: f32) -> Div {
    logo_gris(s, taille, false)
}

/// The logo of a service hidden from the inbox (`gris`): desaturated, at
/// 40 % opacity; in EGA, gray and opaque, on the dark gray fill.
fn logo_gris(s: Service, taille: f32, gris: bool) -> Div {
    // Small standalone SMS icons (e.g. the composer) have no avatar rim.
    tuile_image(image_service(s, taille), taille, gris, s != Service::Sms)
}

impl Jasette {
    fn source_ia(&self, id: &str) -> Option<ia::Ia> {
        if !id.starts_with("y:") {
            return None;
        }
        let Some(conv) = self.conv(id) else { return ia::Ia::de_conv(id) };
        ia::Ia::source(id, &conv.source_ia)
    }

    fn nom_service_id(&self, id: &str) -> &'static str {
        if id.starts_with("y:") {
            self.source_ia(id).map_or_else(|| t("IA"), ia::Ia::nom)
        } else {
            service_de(id).nom()
        }
    }

    fn badge_avatar(&self, id: &str, taille: f32) -> Div {
        if id.starts_with("y:") {
            self.logo_de(id, taille)
        } else {
            badge_service(service_de(id), taille)
        }
    }

    fn logo_de(&self, id: &str, taille: f32) -> Div {
        if !id.starts_with("y:") {
            return logo(service_de(id), taille);
        }
        avatars::logo_assistant(id, taille).unwrap_or_else(|| Self::logo_source(self.source_ia(id), taille))
    }

    fn logo_message(&self, m: &Msg, taille: f32) -> Div {
        if !m.conv.starts_with("y:") || m.from_me {
            return self.logo_de(&m.conv, taille);
        }
        if let Some(logo) = avatars::logo_assistant(&m.conv, taille) { return logo; }
        let source = ia::Ia::source(&m.conv, &m.source_ia);
        Self::logo_source(source, taille)
    }

    fn logo_source(source: Option<ia::Ia>, taille: f32) -> Div {
        match source {
            Some(i) => logo_ia(i, taille),
            None => div().flex_none().size(px(taille)).rounded(rayon(taille * 0.3))
                .flex().items_center().justify_center().bg(c(ACCENT))
                .child(icone("jasette-etincelles", (taille * 0.85).round(), c(0xffffff))),
        }
    }
}

/// The shared service tile stays the same regardless of the last sender.
fn logo_tuile(svc: Service, taille: f32, gris: bool) -> Div {
    if svc != Service::Claude {
        return logo_gris(svc, taille, gris);
    }
    div()
        .flex_none()
        .size(px(taille))
        .rounded(rayon(taille * 0.3))
        .bg(if gris { c(EGA_GRIS) } else { c(ACCENT) })
        .when(gris && !th().ega, |d| d.opacity(0.4))
        .flex()
        .flex_col()
        .items_center()
        .justify_center()
        .child(icone("jasette-etincelles", (taille * 0.5).round(), c(0xffffff)))
        .child(div().text_size(px((taille * 0.36).round())).line_height(px((taille * 0.38).round()))
            .font_weight(FontWeight::BOLD).text_color(c(0xffffff)).child(t("IA")))
}

fn nom_tuile(svc: Service) -> &'static str {
    if svc == Service::Claude { svc.court() } else { svc.nom() }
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

fn logo_ia(i: ia::Ia, taille: f32) -> Div {
    if i != ia::Ia::Grok {
        return logo_image(i.image(taille), taille, false);
    }
    // The Grok PNG already has transparent rounded corners. Fill the tile
    // behind it and avoid a second inset around the small service mark.
    div().flex_none().size(px(taille)).rounded(px(taille * 0.3))
        .overflow_hidden().bg(c(0x000000)).flex().items_center().justify_center()
        .child(img(i.image(taille)).size_full().object_fit(ObjectFit::Contain))
}

fn logo_image(image: Arc<gpui::Image>, taille: f32, gris: bool) -> Div {
    tuile_image(image, taille, gris, true)
}

fn tuile_image(image: Arc<gpui::Image>, taille: f32, gris: bool, contour: bool) -> Div {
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
        .when(contour && th().sombre && taille <= 20., |d| d.border_2().border_color(th().liste))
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
    #[serde(default, skip_serializing_if = "String::is_empty")]
    source_ia: String,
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
    #[serde(default, skip_serializing_if = "String::is_empty")]
    source_ia: String,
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
    Service(Service, Option<u32>),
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
    #[serde(default)]
    contacts_ia: std::collections::BTreeSet<String>,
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
    /// Theme id from Theme::id (empty selects the default dark theme).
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
    /// tiles leave the rail and conversations leave the inbox, Head, favorites and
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
    // Local only: match either phone service while the other one reconnects.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    numero_google: String,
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
            contacts_ia: Default::default(),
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
        let mut services = ordonner_services(&self.ordre_services);
        // Orders saved before the phone relay would hide SMS in the overflow.
        // Keep both phone services together until the user places SMS explicitly.
        if !self.ordre_services.iter().any(|key| key == Service::Sms.cle()) {
            services.retain(|s| *s != Service::Sms);
            let google = services.iter().position(|s| *s == Service::GoogleMessages).unwrap_or(0);
            services.insert(google, Service::Sms);
        }
        services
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
    sms: CompteMeta,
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
    cibles_connexion: HashMap<Service, String>,
    nip_messenger: Option<String>,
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
    sauvegarde_cache: Option<cache::Sauvegarde>,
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
    assistants: ia::Assistants,
    dialogue_assistant: Option<nouveau::DialogueAssistant>,
    assistant_en_cours: Option<&'static str>,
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
    appel: Option<appels::Appel>,
    auto_clean: auto_clean::AutoClean,
    /// The « Mood » sheet open: the conversation and the mood being tried (None: default).
    /// (And the quick emoji being tried; in EGA, the sheet has only that.)
    mood_feuille: Option<mood::FeuilleMood>,
    wallpapers: [std::cell::RefCell<mood::WallpaperCache>; 2],
    /// The right-click menu on a service icon, in the rail.
    menu_rail: Option<(Service, Option<u32>)>,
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
    galerie_chargee: [bool; 2],
    galerie_source: medias::SourcePhotos,
    confirmer_cache_canaux: bool,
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
    liens_sms: boite::LiensSms,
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
fn icone_app_taille(taille: u32) -> Arc<gpui::Image> {
    icone_variante(ICONE_EST_BLANCHE.load(Ordering::Relaxed), taille)
}

fn icone_app() -> Arc<gpui::Image> {
    icone_app_taille(48)
}

fn icone_app_grande() -> Arc<gpui::Image> {
    icone_app_taille(256)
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
        Service::GoogleMessages | Service::Sms => (!conv.number.is_empty()).then(|| format!("tel:{}", conv.number.replace(' ', ""))),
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
                let mut cmd = json!({"cmd": "history_pin", "pin": pin});
                if let Some(n) = &this.nip_messenger { cmd["compte"] = json!(n); }
                this.commande_meta(cmd);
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
                if !n.is_empty() && !this.choix_nouveau.groupe && !this.choix_nouveau.catalogue {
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
        // A window closed before the five-second timer still saves its last changes.
        cx.on_release(|this, _| {
            if this.cache_sale {
                this.garder_cache();
            }
        })
        .detach();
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
                                let cible = this.cibles_connexion.get(&svc).cloned();
                                match r {
                                    Ok(v) if cible.is_some() && svc != Service::X => {
                                        this.commande_svc(svc, json!({
                                            "cmd": "login", "compte": cible, "cookies": v["cookies"], "platform": v["platform"]
                                        }));
                                        if this.ajout_service != Some(svc) {
                                            this.cibles_connexion.remove(&svc);
                                        }
                                    }
                                    Ok(v) if svc == Service::Claude => {
                                        if this.meta(svc).etat == Etat::Pret && serveur_actif(&this.reglages).is_some_and(|cfg| v["cible"] == cfg.empreinte)
                                            && annexes::annexe_de(&this.reglages.serveurs_annexes, svc.cle()).is_none() {
                                            this.commande_svc(svc, json!({"cmd":"dots_login","session":v["session"]}));
                                        } else { this.erreur = Some(t("Pas de connexion au serveur Jasette.").into()); }
                                    }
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
                                        if this.ajout_service != Some(svc) {
                                            this.cibles_connexion.remove(&svc);
                                        }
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
                        this.suivre_assistants(cx);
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
                        if this.appels_tick() { change = true; }
                        if this.auto_clean.tick(this.choisie.as_deref()) { cx.notify(); }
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
            sms: CompteMeta::lancer(Service::Sms, &reglages),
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
            cibles_connexion: HashMap::new(),
            nip_messenger: None,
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
            sauvegarde_cache: None,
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
            appel: None,
            auto_clean: Default::default(),
            mood_feuille: None,
            wallpapers: Default::default(),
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
            galerie_chargee: [false; 2],
            galerie_source: medias::SourcePhotos::Conversations,
            confirmer_cache_canaux: false,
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
            liens_sms: Default::default(),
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
            assistants: Default::default(),
            dialogue_assistant: None,
            assistant_en_cours: None,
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
        let nom_svc = self.nom_service_id(self.choisie.as_deref().unwrap_or(""));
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
                if this.dialogue_assistant.is_some() {
                    if k.key == "escape" { this.fermer_dialogue_assistant(false, cx); }
                    cx.stop_propagation();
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
                    } else if this.auto_clean.draft.take().is_some() || this.mood_feuille.take().is_some() {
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
            .when(theme() == Theme::Verre, |d| {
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
        .children(self.feuille_auto_clean(cx))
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
        .children(self.modale_assistant(cx))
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
    pastille_en_ligne(n, couleur).absolute().top(px(-3.)).right(px(-3.))
}

fn pastille_en_ligne(n: usize, couleur: Hsla) -> Div {
    div()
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
    div().h(px(1.)).mx(px(16.)).bg(if expressive() { th().trait_fin } else { ton(blanc(0.65), th().trait_fin) })
}

fn groupe() -> Div {
    verre(0.72, 18.)
        .when(expressive(), |d| d.bg(th().carte).rounded(px(24.)))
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
        "Ambiance" => "Mood",
        "L’ambiance et l’emoji rapide sont visibles seulement pour toi dans Jasette. Tout le groupe voit le nom et la photo." => {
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
        "Violet éclatant, sélection menthe et formes arrondies." => "Vivid violet, mint highlights and rounded shapes.",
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
        "IA" => "AI",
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
        "＋ Ajouter un assistant" => "+ Add an assistant",
        "Connecter mon Dot" => "Connect my Dot",
        "Ouvrir dans ChatGPT" => "Open in ChatGPT",
        "Ouvrir ChatGPT Dots" => "Open ChatGPT Dots",
        "Navigateur indisponible" => "Browser unavailable",
        "Application externe" => "External app",
        "Application Grok Bot" => "Grok Bot app",
        "Retirer" => "Remove",
        "Ajouter" => "Add",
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
        "Tous" => "All",
        "Vider le cache photo des canaux sur cet appareil ?" => "Clear cached channel photos on this device?",
        "Vider le cache" => "Clear cache",
        "Les messages sont conservés. Les photos seront téléchargées à nouveau au besoin." => "Messages are kept. Photos will download again when needed.",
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
        "Masquer ce service" => "Hide this service",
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
        "Décochez un service pour le masquer dans la barre latérale, la boîte de réception, le Head, les favoris et les archives. Recochez-le ici pour le réafficher." => "Uncheck a service to hide it from the sidebar, inbox, Head, favorites and archives. Check it here to show it again.",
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
        "SMS du téléphone" => "Phone SMS",
        "Nouveau SMS via le téléphone" => "New SMS via phone",
        "Sur Android, choisissez Jasette comme appli SMS par défaut, puis activez le relais SMS dans les comptes du même serveur." => "On Android, set Jasette as the default SMS app, then enable SMS relay in Accounts on the same server.",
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
        "Scannez le code QR avec Discord sur votre téléphone, puis confirmez. Aucune adresse de serveur à saisir. Retrouvez vos messages privés dans Conversations et les salons accessibles dans Groupes." => {
            "Scan the QR code with Discord on your phone, then confirm. No server address is needed. Find direct messages in Chats and available channels in Groups."
        }
        "Option avancée pour un jeton de session déjà disponible. Discord ne fournit pas de jeton personnel dans ses réglages. Ce secret donne accès au compte. Ne le partagez jamais. Les jetons de bot ne sont pas compatibles." => {
            "Advanced option for an existing session token. Discord does not provide a personal token in Settings. This secret gives access to the account. Never share it. Bot tokens are not supported."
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
    #[cfg(target_os = "linux")]
    if let Some(a) = std::env::args().nth(1).filter(|a| matches!(a.as_str(), "--connecter-dot" | "--deconnecter-dot")) {
        if let Err(e) = services::connecter_dot_seul(a == "--deconnecter-dot") {
            eprintln!("Jasette : {e}");
            std::process::exit(1);
        }
        return;
    }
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

    #[test]
    fn badge_sms_sans_marge() {
        // No transparent edge or corner before the shared GPUI mask.
        for cote in [12, 14, 16, 18, 20, 24, 32, 40, 48] {
            for blanche in [false, true] {
                let arbre = resvg::usvg::Tree::from_str(&svg_sms(blanche, cote), &Default::default()).unwrap();
                assert_eq!(arbre.size().width(), cote as f32);
                let mut pix = resvg::tiny_skia::Pixmap::new(cote, cote).unwrap();
                resvg::render(&arbre, Default::default(), &mut pix.as_mut());
                assert!(pix.pixels().iter().all(|p| p.alpha() >= 250), "{cote}px");
                assert_eq!(pix.pixels()[0].red() > 200, blanche);
                assert!(pix.pixels().iter().any(|p| p.blue() > 230 && p.red() < 100));
            }
        }
    }

    #[test]
    fn theme_ids_round_trip() {
        for value in [Theme::Sombre, Theme::Expressive, Theme::ExpressiveDark, Theme::Verre, Theme::Ega, Theme::Live, Theme::Sirene] {
            assert!(Theme::depuis(value.id()) == value);
        }
        assert!(Theme::depuis("unknown") == Theme::Sombre);
        assert!(Theme::depuis("") == Theme::Sombre);
    }

    /// The order of services: by default, the old one; a service missing from
    /// the list (added later) goes to the end; an unknown key is ignored.
    #[test]
    fn ordre_des_services() {
        let cles = |l: &[Service]| l.iter().map(|s| s.cle()).collect::<Vec<_>>();
        let defaut: Vec<Service> = std::iter::once(Service::GoogleMessages).chain(SERVICES_META).collect();
        assert_eq!(cles(&ordonner_services(&[])), cles(&defaut));
        let ordre: Vec<String> = ["signal", "inconnu", "google", "signal", "x"].iter().map(|s| s.to_string()).collect();
        let l = ordonner_services(&ordre);
        assert_eq!(l.len(), 24);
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
        assert_eq!(cles(&l[14..]), ["sms", "slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip", "snapchat", "claude"]);
        // Existing installations have no SMS key. Keep it visible next to Google.
        let mut migrated = Reglages::default();
        migrated.ordre_services = ["google", "messenger", "instagram", "whatsapp"].map(String::from).to_vec();
        assert_eq!(cles(&migrated.services_ordonnes()[..4]), ["sms", "google", "messenger", "instagram"]);
        migrated.echanger_services(Service::Sms, Service::Instagram);
        assert_eq!(cles(&migrated.services_ordonnes()[..4]), ["instagram", "google", "messenger", "sms"]);
        // Swapping two services keeps the others in place.
        let mut r = Reglages::default();
        r.echanger_services(Service::GoogleMessages, Service::Messenger);
        assert_eq!(cles(&r.services_ordonnes()[..4]), ["sms", "messenger", "google", "instagram"]);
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
