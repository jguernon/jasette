//! Links in messages: find them in the text (to make them
//! clickable) and build a preview (title, description, image, site).
//!
//! The preview supplied by the service (the message's `link_preview`, PROTOCOLE.md
//! §5.9) comes first. Otherwise we ask the Jasette server for it (`apercu`
//! frame), or, without a server, we read the page ourselves, with the same
//! safeguards as the server: 5 s, 2 MiB of HTML, 5 redirects, never
//! a private or local address (checked after name resolution).

use std::io::Read;
use std::net::{IpAddr, SocketAddr, ToSocketAddrs};
use std::ops::Range;
use std::path::{Path, PathBuf};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};

const DELAI: Duration = Duration::from_secs(5);
const HTML_MAX: u64 = 2 << 20;
const IMAGE_MAX: u64 = 8 << 20;
const LARGEUR: u32 = 640;
const DUREE_OK: i64 = 7 * 24 * 3600 * 1000;
const DUREE_ECHEC: i64 = 6 * 3600 * 1000;
const UA: &str = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
/// Facebook and Instagram refuse their pages to a logged-out browser,
/// but give their tags to Facebook's preview bot: for their
/// pages only, we present ourselves as that bot. TikTok gives a browser an
/// empty page (« TikTok - Make Your Day », no image): the same for it.
const UA_ROBOT_FB: &str = "facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)";

fn hote_de(url: &str) -> String {
    let apres = url.split_once("://").map(|(_, r)| r).unwrap_or(url);
    let hote = apres.split(['/', '?', '#']).next().unwrap_or("");
    hote.rsplit('@').next().unwrap_or(hote).split(':').next().unwrap_or("").to_ascii_lowercase()
}

fn sous_domaine(url: &str, domaines: &[&str]) -> bool {
    let hote = hote_de(url);
    domaines.iter().any(|d| hote == *d || hote.ends_with(&format!(".{d}")))
}

fn ua_pour(url: &str) -> &'static str {
    if sous_domaine(url, &["facebook.com", "fb.com", "fb.watch", "instagram.com", "tiktok.com"]) { UA_ROBOT_FB } else { UA }
}

/// A link preview, as the bridge sends it (`link_preview`) or as
/// we built it. `image`: a local file; `image_url`: an image to
/// fetch; `image_media`: an attachment to request from the bridge.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct Apercu {
    #[serde(default)]
    pub url: String,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub description: String,
    #[serde(default)]
    pub site: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub image: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub image_url: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub image_media: Option<serde_json::Value>,
}

impl Apercu {
    /// The domain shown under the card: the site, otherwise the address's host.
    pub fn domaine(&self) -> String {
        hote(&self.url).map(|h| h.trim_start_matches("www.").to_string()).unwrap_or_default()
    }

    /// True if the preview has no image source at all (no file, no address, no
    /// attachment): Messenger sends them like that for a shared Facebook reel. Jasette
    /// then fetches the preview of `url` itself to take its image.
    pub fn sans_image(&self) -> bool {
        self.image.is_empty() && self.image_url.is_empty() && self.image_media.is_none()
    }

    /// The service's preview completed with the one Jasette fetched: the image
    /// from `cherche`, plus its title, description and site where the service
    /// left them empty. Without `cherche` (not found yet), the service's one as is.
    pub fn complete_par(&self, cherche: Option<&Apercu>) -> Apercu {
        let Some(c) = cherche else { return self.clone() };
        let ou = |a: &String, b: &String| if a.trim().is_empty() { b.clone() } else { a.clone() };
        Apercu {
            url: ou(&self.url, &c.url),
            title: ou(&self.title, &c.title),
            description: ou(&self.description, &c.description),
            site: ou(&self.site, &c.site),
            image: c.image.clone(),
            image_url: String::new(),
            image_media: None,
        }
    }
}

// ---------------------------------------------------------------------------
// Links in the text
// ---------------------------------------------------------------------------

/// A character that cannot be part of an address written in a
/// message (spaces, quotes, emojis…).
fn hors_lien(c: char) -> bool {
    c.is_whitespace()
        || c.is_control()
        || matches!(c, '<' | '>' | '"' | '`' | '«' | '»' | '“' | '”' | '‘' | '’' | '，' | '。' | '、' | '「' | '」')
        || matches!(c as u32, 0x1F000..=0x1FAFF | 0x2600..=0x27BF | 0x2B00..=0x2BFF | 0xFE0F | 0x200D | 0x200B | 0x2060)
}

/// The addresses in the text: their range (bytes) and the address to open
/// (`www.…` becomes `https://www.…`). Trailing punctuation (`.`, `,`, `!`,
/// `?`, `:`, `;`, a closing parenthesis without an opening one…) is not part of it.
pub fn liens(texte: &str) -> Vec<(Range<usize>, String)> {
    let mut r = Vec::new();
    let bas = texte.to_ascii_lowercase();
    let mut i = 0;
    while i < texte.len() {
        let reste = &bas[i..];
        let debut = if reste.starts_with("https://") || reste.starts_with("http://") {
            Some(false)
        } else if reste.starts_with("www.") {
            Some(true)
        } else {
            None
        };
        // The link starts at a word boundary (not « abcwww. », not « x@www. »).
        let frontiere = texte[..i].chars().next_back().is_none_or(|p| !(p.is_alphanumeric() || matches!(p, '.' | '@' | '/' | '-' | '_')));
        let Some(www) = debut.filter(|_| frontiere) else {
            i += texte[i..].chars().next().map_or(1, char::len_utf8);
            continue;
        };
        let mut fin = i;
        for (k, c) in texte[i..].char_indices() {
            if hors_lien(c) {
                break;
            }
            fin = i + k + c.len_utf8();
        }
        // Trailing punctuation, and closing brackets without an opening one.
        loop {
            let Some(c) = texte[i..fin].chars().next_back() else { break };
            let enlever = match c {
                '.' | ',' | ';' | ':' | '!' | '?' | '\'' | '…' | '*' | '_' => true,
                ')' => texte[i..fin].matches('(').count() < texte[i..fin].matches(')').count(),
                ']' => texte[i..fin].matches('[').count() < texte[i..fin].matches(']').count(),
                '}' => texte[i..fin].matches('{').count() < texte[i..fin].matches('}').count(),
                _ => false,
            };
            if !enlever {
                break;
            }
            fin -= c.len_utf8();
        }
        let brut = &texte[i..fin];
        // A host is required: « https:// » alone, or « www.x » without a dot, don't count.
        let sans_schema = if www { brut } else { brut.split_once("://").map_or("", |(_, b)| b) };
        let hote_brut = sans_schema.split(['/', '?', '#']).next().unwrap_or("");
        let valide = if www {
            hote_brut.len() > 4 && hote_brut[4..].contains('.') && !hote_brut.ends_with('.')
        } else {
            !hote_brut.is_empty() && hote_brut.chars().any(char::is_alphanumeric)
        };
        if valide {
            let url = if www { format!("https://{brut}") } else { brut.to_string() };
            r.push((i..fin, url));
            i = fin.max(i + 1);
        } else {
            i += 4;
        }
        while i < texte.len() && !texte.is_char_boundary(i) {
            i += 1;
        }
    }
    r
}

/// The first address in the text.
pub fn premier_lien(texte: &str) -> Option<String> {
    if !texte.contains("://") && !texte.to_ascii_lowercase().contains("www.") {
        return None;
    }
    liens(texte).into_iter().next().map(|(_, u)| u)
}

/// The host of an address (lowercase, without port or credentials).
pub fn hote(url: &str) -> Option<String> {
    let apres = url.split_once("://").map_or(url, |(_, b)| b);
    let autorite = apres.split(['/', '?', '#']).next()?;
    let autorite = autorite.rsplit_once('@').map_or(autorite, |(_, h)| h);
    let h = if let Some(r) = autorite.strip_prefix('[') {
        r.split(']').next()?.to_string()
    } else {
        autorite.split(':').next()?.to_string()
    };
    (!h.is_empty()).then(|| h.to_lowercase())
}

// ---------------------------------------------------------------------------
// Network safeguards
// ---------------------------------------------------------------------------

/// Addresses a preview never reaches (local network, loopback, link-
/// local, reserved ranges).
pub fn ip_interdite(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(v) => {
            let o = v.octets();
            v.is_loopback()
                || v.is_private()
                || v.is_link_local()
                || v.is_unspecified()
                || v.is_broadcast()
                || v.is_multicast()
                || v.is_documentation()
                || o[0] == 0
                || (o[0] == 100 && (64..128).contains(&o[1]))
                || (o[0] == 192 && o[1] == 0 && o[2] == 0)
                || (o[0] == 198 && (18..20).contains(&o[1]))
                || o[0] >= 240
        }
        IpAddr::V6(v) => {
            if let Some(v4) = v.to_ipv4_mapped() {
                return ip_interdite(IpAddr::V4(v4));
            }
            let s = v.segments();
            v.is_loopback()
                || v.is_unspecified()
                || v.is_multicast()
                || (s[0] & 0xfe00) == 0xfc00 // fc00::/7
                || (s[0] & 0xffc0) == 0xfe80 // fe80::/10
                || (s[0] & 0xffc0) == 0xfec0 // fec0::/10
                || (s[0] == 0x64 && s[1] == 0xff9b) // NAT64
                || (s[0] == 0x2001 && s[1] == 0x0db8) // documentation
        }
    }
}

/// A host name refused without even resolving it.
fn nom_interdit(h: &str) -> bool {
    let h = h.trim_end_matches('.');
    h == "localhost"
        || h.ends_with(".localhost")
        || h.ends_with(".local")
        || h.ends_with(".internal")
        || h.parse::<IpAddr>().is_ok_and(ip_interdite)
        || (!h.contains('.') && !h.contains(':'))
}

/// Resolves a name and refuses if it leads, even partly, to a forbidden address.
struct ResolveurSur;

impl ureq::Resolver for ResolveurSur {
    fn resolve(&self, netloc: &str) -> std::io::Result<Vec<SocketAddr>> {
        let refus = || std::io::Error::new(std::io::ErrorKind::PermissionDenied, "adresse privée ou locale refusée");
        let h = netloc.rsplit_once(':').map_or(netloc, |(h, _)| h).trim_start_matches('[').trim_end_matches(']');
        if nom_interdit(&h.to_lowercase()) {
            return Err(refus());
        }
        let adresses: Vec<SocketAddr> = netloc.to_socket_addrs()?.collect();
        if adresses.is_empty() || adresses.iter().any(|a| ip_interdite(a.ip())) {
            return Err(refus());
        }
        Ok(adresses)
    }
}

fn agent() -> ureq::Agent {
    ureq::AgentBuilder::new()
        .resolver(ResolveurSur)
        .timeout(DELAI)
        .redirects(5)
        .user_agent(UA)
        .try_proxy_from_env(false)
        .build()
}

/// http or https, a real host name, no credentials.
fn adresse_acceptable(url: &str) -> bool {
    let bas = url.to_ascii_lowercase();
    if !(bas.starts_with("http://") || bas.starts_with("https://")) || url.len() > 2048 {
        return false;
    }
    let apres = &url[url.find("://").unwrap_or(0) + 3..];
    let autorite = apres.split(['/', '?', '#']).next().unwrap_or("");
    !autorite.contains('@') && hote(url).is_some_and(|h| !nom_interdit(&h))
}

// ---------------------------------------------------------------------------
// Building the preview ourselves (without a Jasette server)
// ---------------------------------------------------------------------------

#[derive(Serialize, Deserialize)]
struct EnCache {
    quand: i64,
    #[serde(default)]
    apercu: Option<Apercu>,
}

fn maintenant() -> i64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_millis() as i64)
}

/// A file key for an address (SHA-256, 16 bytes in hex).
pub fn cle(url: &str) -> String {
    let d = ring::digest::digest(&ring::digest::SHA256, url.as_bytes());
    d.as_ref()[..16].iter().map(|o| format!("{o:02x}")).collect()
}

/// The preview of an address: from the cache (`dossier`), otherwise from the network. None:
/// no preview (site refuses, no tags, forbidden address…).
/// Blocking (a few seconds at most): off the UI thread.
pub fn chercher(url: &str, dossier: &Path) -> Option<Apercu> {
    let k = cle(url);
    let fichier = dossier.join(format!("{k}.json"));
    if let Some(c) = std::fs::read(&fichier).ok().and_then(|b| serde_json::from_slice::<EnCache>(&b).ok()) {
        // TikTok without an image: its empty page, no better than a failure.
        let bon = c.apercu.as_ref().is_some_and(|a| !a.image.is_empty() || !sous_domaine(url, &["tiktok.com"]));
        let duree = if bon { DUREE_OK } else { DUREE_ECHEC };
        let image_ok = c.apercu.as_ref().is_none_or(|a| a.image.is_empty() || Path::new(&a.image).is_file());
        if maintenant() - c.quand < duree && image_ok {
            return c.apercu;
        }
    }
    let apercu = lire_page(url, dossier, &k);
    let _ = std::fs::create_dir_all(dossier);
    if let Ok(b) = serde_json::to_vec(&EnCache { quand: maintenant(), apercu: apercu.clone() }) {
        let tmp = fichier.with_extension("tmp");
        if std::fs::write(&tmp, b).is_ok() {
            let _ = std::fs::rename(&tmp, &fichier);
        }
    }
    apercu
}

fn lire_page(url: &str, dossier: &Path, k: &str) -> Option<Apercu> {
    if !adresse_acceptable(url) {
        return None;
    }
    let rep = agent()
        .get(url)
        .set("User-Agent", ua_pour(url))
        .set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
        .set("Accept-Language", "fr-CA,fr;q=0.9,en;q=0.8")
        .call()
        .ok()?;
    let ct = rep.content_type().to_ascii_lowercase();
    if !ct.is_empty() && ct != "text/html" && ct != "application/xhtml+xml" {
        return None;
    }
    let finale = rep.get_url().to_string();
    let mut corps = Vec::new();
    rep.into_reader().take(HTML_MAX).read_to_end(&mut corps).ok()?;
    let html = String::from_utf8_lossy(&corps);
    let mut a = balises(&html, &finale);
    if a.title.is_empty() && a.description.is_empty() {
        return None;
    }
    a.url = url.to_string();
    if !a.image_url.is_empty() {
        a.image = image(&a.image_url, &dossier.join(format!("{k}.jpg"))).map(|p| p.to_string_lossy().into_owned()).unwrap_or_default();
        a.image_url.clear();
    }
    Some(a)
}

/// Downloads an image (8 MiB at most) and keeps it shrunk to 640 px
/// wide, as JPEG, in `sortie`. For `image_url` (supplied by a service)
/// as well as a page's image.
pub fn image(url: &str, sortie: &Path) -> Option<PathBuf> {
    if sortie.is_file() {
        return Some(sortie.to_path_buf());
    }
    if !adresse_acceptable(url) {
        return None;
    }
    let rep = agent().get(url).set("Accept", "image/webp,image/png,image/jpeg,image/*;q=0.8").call().ok()?;
    let mut brut = Vec::new();
    rep.into_reader().take(IMAGE_MAX + 1).read_to_end(&mut brut).ok()?;
    if brut.len() as u64 > IMAGE_MAX {
        return None;
    }
    let img = image::load_from_memory(&brut).ok()?;
    if img.width() == 0 || img.height() == 0 || (img.width() as u64 * img.height() as u64) > 40_000_000 {
        return None;
    }
    let img = if img.width() > LARGEUR {
        let h = (img.height() as u64 * LARGEUR as u64 / img.width() as u64).max(1) as u32;
        img.resize_exact(LARGEUR, h, image::imageops::FilterType::Triangle)
    } else {
        img
    };
    let rgb = image::DynamicImage::ImageRgb8(img.to_rgb8());
    if let Some(d) = sortie.parent() {
        let _ = std::fs::create_dir_all(d);
    }
    let tmp = sortie.with_extension("tmp");
    let mut f = std::fs::File::create(&tmp).ok()?;
    rgb.write_with_encoder(image::codecs::jpeg::JpegEncoder::new_with_quality(&mut f, 82)).ok()?;
    drop(f);
    std::fs::rename(&tmp, sortie).ok()?;
    Some(sortie.to_path_buf())
}

// ---------------------------------------------------------------------------
// Background fetches (three threads at most)
// ---------------------------------------------------------------------------

/// A fetch: a page's preview, or a service's `image_url` image.
pub enum Tache {
    Page(String),
    Image(String),
}

/// A result, picked up by the UI.
pub enum Pret {
    Page(String, Option<Apercu>),
    Image(String, Option<PathBuf>),
}

/// A preview that failed `echecs` times, the last one `depuis` ago: may it
/// be fetched again (its message is on screen once more)? 30 s, 2 min then
/// 8 min after a failure, and no more after the fourth: a page that keeps
/// refusing is left alone (PROTOCOLE.md §5.9).
pub fn reessai_permis(echecs: u8, depuis: std::time::Duration) -> bool {
    let attente = match echecs {
        0 => return true,
        1 => 30,
        2 => 120,
        3 => 480,
        _ => return false,
    };
    depuis.as_secs() >= attente
}

/// The fetch queue, its threads, and the pending results.
#[derive(Default)]
pub struct Travaux {
    file: std::sync::Mutex<(std::collections::VecDeque<Tache>, usize)>,
    pub prets: std::sync::Mutex<Vec<Pret>>,
}

const FILS: usize = 3;

impl Travaux {
    /// Adds a fetch. `serveur`: the Jasette server to ask for
    /// pages (otherwise, or if it doesn't answer, we read them ourselves);
    /// `dossier`: the on-disk cache.
    pub fn lancer(self: &std::sync::Arc<Self>, t: Tache, serveur: Option<crate::pont::ConfigServeur>, dossier: PathBuf) {
        {
            let Ok(mut f) = self.file.lock() else { return };
            f.0.push_back(t);
            if f.1 >= FILS {
                return;
            }
            f.1 += 1;
        }
        let moi = self.clone();
        let _ = std::thread::Builder::new().name("apercus".into()).spawn(move || {
            loop {
                let t = {
                    let Ok(mut f) = moi.file.lock() else { return };
                    match f.0.pop_front() {
                        Some(t) => t,
                        None => {
                            f.1 -= 1;
                            return;
                        }
                    }
                };
                let r = match t {
                    Tache::Page(u) => {
                        let a = page(&u, serveur.as_ref(), &dossier);
                        Pret::Page(u, a)
                    }
                    Tache::Image(u) => {
                        let p = image(&u, &dossier.join(format!("i-{}.jpg", cle(&u))));
                        Pret::Image(u, p)
                    }
                };
                if let Ok(mut p) = moi.prets.lock() {
                    p.push(r);
                }
            }
        });
    }
}

/// A page's preview: through the Jasette server if there is one (and it
/// answers), otherwise ourselves.
fn page(url: &str, serveur: Option<&crate::pont::ConfigServeur>, dossier: &Path) -> Option<Apercu> {
    if let Some(cfg) = serveur {
        match crate::pont::apercu_lien(cfg, url) {
            Ok(Some(v)) => {
                return serde_json::from_value::<Apercu>(v).ok().map(|mut a| {
                    a.url = url.to_string();
                    a
                });
            }
            Ok(None) => return None,
            Err(()) => {}
        }
    }
    chercher(url, dossier)
}

// ---------------------------------------------------------------------------
// OpenGraph and Twitter card tags
// ---------------------------------------------------------------------------

/// Decodes common HTML entities.
fn entites(s: &str) -> String {
    if !s.contains('&') {
        return s.to_string();
    }
    let mut r = String::with_capacity(s.len());
    let mut reste = s;
    while let Some(p) = reste.find('&') {
        r.push_str(&reste[..p]);
        reste = &reste[p..];
        let Some(fin) = reste[..reste.len().min(12)].find(';') else {
            r.push('&');
            reste = &reste[1..];
            continue;
        };
        let nom = &reste[1..fin];
        let c = match nom {
            "amp" => Some('&'),
            "lt" => Some('<'),
            "gt" => Some('>'),
            "quot" => Some('"'),
            "apos" => Some('\''),
            "nbsp" => Some(' '),
            _ if nom.starts_with("#x") || nom.starts_with("#X") => u32::from_str_radix(&nom[2..], 16).ok().and_then(char::from_u32),
            _ if nom.starts_with('#') => nom[1..].parse().ok().and_then(char::from_u32),
            _ => None,
        };
        match c {
            Some(c) => {
                r.push(c);
                reste = &reste[fin + 1..];
            }
            None => {
                r.push('&');
                reste = &reste[1..];
            }
        }
    }
    r.push_str(reste);
    r
}

/// The attributes of a tag (`<meta …>`), names in lowercase.
fn attributs(balise: &str) -> Vec<(String, String)> {
    let mut r = Vec::new();
    let b = balise.as_bytes();
    let mut i = 0;
    while i < b.len() {
        while i < b.len() && (b[i].is_ascii_whitespace() || b[i] == b'/') {
            i += 1;
        }
        let d = i;
        while i < b.len() && !b[i].is_ascii_whitespace() && b[i] != b'=' && b[i] != b'/' {
            i += 1;
        }
        let nom = balise[d..i].to_ascii_lowercase();
        while i < b.len() && b[i].is_ascii_whitespace() {
            i += 1;
        }
        let mut valeur = String::new();
        if i < b.len() && b[i] == b'=' {
            i += 1;
            while i < b.len() && b[i].is_ascii_whitespace() {
                i += 1;
            }
            if i < b.len() && (b[i] == b'"' || b[i] == b'\'') {
                let q = b[i];
                i += 1;
                let d = i;
                while i < b.len() && b[i] != q {
                    i += 1;
                }
                valeur = balise[d..i].to_string();
                i += 1;
            } else {
                let d = i;
                while i < b.len() && !b[i].is_ascii_whitespace() {
                    i += 1;
                }
                valeur = balise[d..i].to_string();
            }
        }
        if nom.is_empty() {
            i += 1;
            continue;
        }
        r.push((nom, entites(&valeur)));
    }
    r
}

fn couper(s: &str, n: usize) -> String {
    let s = s.split_whitespace().collect::<Vec<_>>().join(" ");
    if s.chars().count() <= n {
        return s;
    }
    let mut c: String = s.chars().take(n - 1).collect();
    c = c.trim_end().to_string();
    c.push('…');
    c
}

/// Reads a page's tags. `base`: the final address (for a relative image).
pub fn balises(html: &str, base: &str) -> Apercu {
    let bas = html.to_ascii_lowercase();
    let mut metas: Vec<(String, String)> = Vec::new();
    let mut i = 0;
    while let Some(p) = bas[i..].find("<meta") {
        let d = i + p + 5;
        let Some(f) = bas[d..].find('>') else { break };
        let attrs = attributs(&html[d..d + f]);
        let prop = attrs
            .iter()
            .find(|(k, _)| k == "property" || k == "name" || k == "itemprop")
            .map(|(_, v)| v.trim().to_ascii_lowercase());
        let contenu = attrs.iter().find(|(k, _)| k == "content").map(|(_, v)| v.trim().to_string());
        if let (Some(p), Some(c)) = (prop, contenu)
            && !c.is_empty()
            && !metas.iter().any(|(k, _)| *k == p)
        {
            metas.push((p, c));
        }
        i = d + f;
    }
    let premier = |cles: &[&str]| {
        cles.iter().find_map(|k| metas.iter().find(|(p, _)| p == k).map(|(_, v)| v.clone())).unwrap_or_default()
    };
    let mut titre = premier(&["og:title", "twitter:title"]);
    if titre.is_empty()
        && let Some(p) = bas.find("<title")
        && let Some(d) = bas[p..].find('>')
        && let Some(f) = bas[p + d..].find("</title")
    {
        titre = entites(&html[p + d + 1..p + d + f]);
    }
    let mut image = premier(&["og:image:secure_url", "og:image", "og:image:url", "twitter:image", "twitter:image:src", "image"]);
    if !image.is_empty() {
        image = absolue(&image, base);
    }
    let mut site = premier(&["og:site_name", "application-name"]);
    if site.is_empty() {
        site = hote(base).unwrap_or_default().trim_start_matches("www.").to_string();
    }
    Apercu {
        url: base.to_string(),
        title: couper(&titre, 300),
        description: couper(&premier(&["og:description", "twitter:description", "description"]), 500),
        site: couper(&site, 100),
        image: String::new(),
        image_url: image,
        image_media: None,
    }
}

/// A relative address made absolute against `base`.
fn absolue(lien: &str, base: &str) -> String {
    let l = lien.trim();
    if l.starts_with("http://") || l.starts_with("https://") {
        return l.to_string();
    }
    let schema = base.split_once("://").map_or("https", |(s, _)| s);
    if let Some(r) = l.strip_prefix("//") {
        return format!("{schema}://{r}");
    }
    let apres = base.split_once("://").map_or(base, |(_, b)| b);
    let autorite = apres.split(['/', '?', '#']).next().unwrap_or("");
    if l.starts_with('/') {
        return format!("{schema}://{autorite}{l}");
    }
    if l.contains(':') {
        return String::new(); // data:, javascript:…
    }
    let chemin = &apres[autorite.len()..];
    let chemin = chemin.split(['?', '#']).next().unwrap_or("");
    let dossier = chemin.rsplit_once('/').map_or("", |(d, _)| d);
    format!("{schema}://{autorite}{dossier}/{l}")
}

#[cfg(test)]
mod essais {
    use super::*;
    use ureq::Resolver;

    /// A failed preview is tried again when seen again: later each time, then no more.
    #[test]
    fn nouveaux_essais_espaces() {
        let s = std::time::Duration::from_secs;
        assert!(reessai_permis(0, s(0)));
        assert!(!reessai_permis(1, s(29)));
        assert!(reessai_permis(1, s(30)));
        assert!(!reessai_permis(2, s(119)));
        assert!(reessai_permis(2, s(120)));
        assert!(!reessai_permis(3, s(479)));
        assert!(reessai_permis(3, s(480)));
        assert!(!reessai_permis(4, s(86_400)));
    }

    /// A service preview without an image (Facebook reel in Messenger): it
    /// takes the image from the one Jasette fetched and keeps its title.
    #[test]
    fn apercu_du_service_sans_image() {
        let service = Apercu {
            url: "https://www.facebook.com/share/r/1ALWXsFjZY/".into(),
            title: "Reel de Camille".into(),
            site: "facebook.com".into(),
            ..Default::default()
        };
        assert!(service.sans_image());
        assert_eq!(service.complete_par(None), service);
        let cherche = Apercu {
            url: service.url.clone(),
            title: "Autre titre".into(),
            description: "Une description".into(),
            image: "/medias/apercus/abc.jpg".into(),
            ..Default::default()
        };
        let a = service.complete_par(Some(&cherche));
        assert_eq!(a.title, "Reel de Camille");
        assert_eq!(a.description, "Une description");
        assert_eq!(a.site, "facebook.com");
        assert_eq!(a.image, "/medias/apercus/abc.jpg");
        // A service image, in any form: nothing to fetch.
        assert!(!Apercu { image_url: "https://x/y.jpg".into(), ..Default::default() }.sans_image());
        assert!(!Apercu { image_media: Some(serde_json::json!({"media_id": "1"})), ..Default::default() }.sans_image());
    }

    fn urls(t: &str) -> Vec<String> {
        liens(t).into_iter().map(|(r, _)| t[r].to_string()).collect()
    }

    #[test]
    fn trouve_les_liens() {
        assert_eq!(
            urls("I love pickles✨🥒 https://www.facebook.com/share/r/18fH8X7YXK/?mibextid=wwXIfr"),
            vec!["https://www.facebook.com/share/r/18fH8X7YXK/?mibextid=wwXIfr"]
        );
        assert_eq!(urls("Va voir www.lapresse.ca."), vec!["www.lapresse.ca"]);
        assert_eq!(liens("Va voir www.lapresse.ca.")[0].1, "https://www.lapresse.ca");
        assert_eq!(urls("(voir https://exemple.com/a)"), vec!["https://exemple.com/a"]);
        assert_eq!(urls("https://fr.wikipedia.org/wiki/Python_(langage)!"), vec!["https://fr.wikipedia.org/wiki/Python_(langage)"]);
        assert_eq!(urls("Quoi? http://a.ca/x?y=1, et https://b.ca!"), vec!["http://a.ca/x?y=1", "https://b.ca"]);
        assert_eq!(urls("https://fr.wikipedia.org/wiki/Québec?"), vec!["https://fr.wikipedia.org/wiki/Québec"]);
        assert!(urls("allo www. rien, https:// et abcwww.x.ca, moi@www.x.ca").is_empty());
        assert_eq!(urls("«https://x.ca/é»"), vec!["https://x.ca/é"]);
        assert_eq!(urls("HTTPS://X.CA/A"), vec!["HTTPS://X.CA/A"]);
    }

    #[test]
    fn adresses_interdites() {
        for u in [
            "http://127.0.0.1/",
            "http://localhost:8080/",
            "http://10.0.0.1/",
            "http://192.168.1.1/",
            "http://172.16.0.1/",
            "http://169.254.169.254/",
            "http://[::1]/",
            "http://[fc00::1]/",
            "http://intranet/",
            "ftp://exemple.com/",
            "https://moi:secret@exemple.com/",
        ] {
            assert!(!adresse_acceptable(u), "{u}");
        }
        assert!(adresse_acceptable("https://fr.wikipedia.org/wiki/Cornichon"));
        assert!(ResolveurSur.resolve("localtest.me:80").is_err());
    }

    #[test]
    fn lit_les_balises() {
        let html = r#"<html><head><title>Titre &amp; page</title>
            <meta property="og:title" content="Le titre OG">
            <meta name="description" content='Une description'>
            <meta property=og:image content="/img/a.png" />
            </head><body></body></html>"#;
        let a = balises(html, "https://www.exemple.com/x/y.html");
        assert_eq!(a.title, "Le titre OG");
        assert_eq!(a.description, "Une description");
        assert_eq!(a.site, "exemple.com");
        assert_eq!(a.image_url, "https://www.exemple.com/img/a.png");
        let b = balises("<title>Seul &#233;t&eacute;</title>", "https://a.ca/");
        assert_eq!(b.title, "Seul ét&eacute;");
    }

    /// With network: JASETTE_ESSAI_APERCUS=<dossier> cargo test essai_reseau -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_reseau() {
        let d = PathBuf::from(std::env::var("JASETTE_ESSAI_APERCUS").expect("JASETTE_ESSAI_APERCUS"));
        for u in ["https://fr.wikipedia.org/wiki/Cornichon", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", "https://www.lapresse.ca"] {
            let a = chercher(u, &d).unwrap_or_else(|| panic!("pas d'aperçu : {u}"));
            println!("{a:#?}");
            assert!(!a.title.is_empty() && Path::new(&a.image).is_file(), "{u}");
        }
        for u in ["https://www.facebook.com/share/r/18fH8X7YXK/?mibextid=wwXIfr", "http://127.0.0.1:47800/", "http://localtest.me/"] {
            println!("{u} : {:?}", chercher(u, &d).map(|a| a.title));
        }
        assert!(chercher("http://localtest.me/", &d).is_none());
    }
}
