//! The last-message line of a conversation (list preview, notification):
//! a photo without text, a shared Reel, a bare address or a bridge
//! placeholder become a short friendly line, « 📷 Vous avez reçu une
//! photo », « 🎬 Vous avez envoyé un Reel Facebook », « 🔗 Vous avez reçu
//! un lien · exemple.com ». Only previews and notifications: a message's
//! bubble keeps its text.
//!
//! The same rule, word for word, is in Android (`Resume.kt`, tables in
//! `Langue.kt`) and iOS (`Resume.swift`, tables in `Langue.swift`): the
//! `memes_tables_qu_android_et_ios` test checks the tables.

use crate::ponts_langue;

/// The sentence: « {x} » is what was received or sent.
pub const VERBES: &[(&str, &str)] = &[
    ("Vous avez reçu {x}", "You received {x}"),
    ("Vous avez envoyé {x}", "You sent {x}"),
    ("Vous avez passé {x}", "You made {x}"),
];

/// What was received or sent (« {n} »: a count).
pub const NOMS: &[(&str, &str)] = &[
    ("une photo", "a photo"),
    ("{n} photos", "{n} photos"),
    ("une vidéo", "a video"),
    ("{n} vidéos", "{n} videos"),
    ("un GIF", "a GIF"),
    ("un autocollant", "a sticker"),
    ("un message vocal", "a voice message"),
    ("un fichier", "a file"),
    ("{n} fichiers", "{n} files"),
    ("une position", "a location"),
    ("une position en direct", "a live location"),
    ("un contact", "a contact"),
    ("un sondage", "a poll"),
    ("un appel", "a call"),
    ("un appel de groupe", "a group call"),
    ("un snap", "a snap"),
    ("une photo ou une vidéo", "a photo or video"),
    ("une photo éphémère", "a disappearing photo"),
    ("une vidéo éphémère", "a disappearing video"),
    ("un média à vue unique", "a view-once media"),
    ("un message à vue unique", "a view-once message"),
    ("un contenu partagé", "shared content"),
    ("un paiement", "a payment"),
    ("un badge cadeau", "a gift badge"),
    ("un Reel Facebook", "a Facebook Reel"),
    ("une vidéo Facebook", "a Facebook video"),
    ("une publication Facebook", "a Facebook post"),
    ("un Reel Instagram", "an Instagram Reel"),
    ("une publication Instagram", "an Instagram post"),
    ("une story Instagram", "an Instagram story"),
    ("une vidéo YouTube", "a YouTube video"),
    ("un Short YouTube", "a YouTube Short"),
    ("un TikTok", "a TikTok"),
    ("une publication X", "an X post"),
    ("une publication Reddit", "a Reddit post"),
    ("un lien Spotify", "a Spotify link"),
    ("un lieu", "a place"),
    ("un lien", "a link"),
];

/// A message or friend request's line (list, notification): the Snapchat
/// bridge's text, and the « Demande de message » of the other bridges
/// (followed by « · … » or not).
pub const DEMANDE: (&str, &str) = ("👋 Voudrait discuter avec vous", "👋 Would like to chat with you");

/// The request line in the chosen language, what followed « · » kept; None
/// for any other text.
pub fn demande(texte: &str, anglais: bool) -> Option<String> {
    let t = texte.trim();
    let reste = t.strip_prefix(DEMANDE.0).or_else(|| t.strip_prefix("Demande de message"))?;
    if !(reste.is_empty() || reste.starts_with(" · ")) {
        return None;
    }
    Some(format!("{}{}", if anglais { DEMANDE.1 } else { DEMANDE.0 }, raccourcir_liens(reste)))
}

/// A whole preview (trimmed) that is only a placeholder: its emoji and what it is.
/// The bridges' French texts, plus the English ones an older Android cache kept.
const EXACTS: &[(&str, &str, &str)] = &[
    ("📷 Photo", "📷", "une photo"),
    ("🎬 Vidéo", "🎥", "une vidéo"),
    ("🎥 Vidéo", "🎥", "une vidéo"),
    ("🎬 Video", "🎥", "une vidéo"),
    ("GIF", "🎞️", "un GIF"),
    ("🎞️ GIF", "🎞️", "un GIF"),
    ("Autocollant", "🩷", "un autocollant"),
    ("(autocollant)", "🩷", "un autocollant"),
    ("autocollant", "🩷", "un autocollant"),
    ("Sticker", "🩷", "un autocollant"),
    ("(sticker)", "🩷", "un autocollant"),
    ("🎤 Message vocal", "🎤", "un message vocal"),
    ("🎤 Voice message", "🎤", "un message vocal"),
    ("🎤 Audio", "🎤", "un message vocal"),
    ("message vocal", "🎤", "un message vocal"),
    ("📎 Pièce jointe", "📎", "un fichier"),
    ("📎 Attachment", "📎", "un fichier"),
    ("pièce jointe", "📎", "un fichier"),
    ("(pièce jointe non prise en charge)", "📎", "un fichier"),
    ("📎 Fichier", "📎", "un fichier"),
    ("📎 File", "📎", "un fichier"),
    ("📍 Position", "📍", "une position"),
    ("📍 Location", "📍", "une position"),
    ("📍 Position en direct", "📍", "une position en direct"),
    ("📍 Partage de position en direct (visible dans Messenger)", "📍", "une position en direct"),
    ("👤 Fiche de contact (visible dans Messenger)", "👤", "un contact"),
    ("📞 Appel", "📞", "un appel"),
    ("📞 Call", "📞", "un appel"),
    ("📞 Appel Signal : réponds sur le téléphone", "📞", "un appel"),
    ("📞 Appel de groupe Signal", "📞", "un appel de groupe"),
    ("(photo éphémère : ouvre Messenger)", "📷", "une photo éphémère"),
    ("📷 Photo éphémère : ouvre Instagram pour la voir", "📷", "une photo éphémère"),
    ("🎬 Vidéo éphémère : ouvre Instagram pour la voir", "🎥", "une vidéo éphémère"),
    ("👁 Média à vue unique : ouvre Signal sur le téléphone pour le voir", "👁", "un média à vue unique"),
    ("👁 Message à vue unique : ouvre WhatsApp sur le téléphone", "👁", "un message à vue unique"),
    ("(contenu partagé : ouvre Messenger)", "🔗", "un contenu partagé"),
    ("💸 Paiement Signal : ouvre Signal sur le téléphone", "💸", "un paiement"),
    ("🎁 Badge cadeau : ouvre Signal sur le téléphone", "🎁", "un badge cadeau"),
];

/// Counts written by the clients (« 📷 3 photos »): prefix, emoji, what.
const COMPTES: &[(&str, &str, &str, &str)] = &[
    ("📷 ", " photos", "📷", "{n} photos"),
    ("🎬 ", " vidéos", "🎥", "{n} vidéos"),
    ("📎 ", " pièces jointes", "📎", "{n} fichiers"),
    ("📎 ", " fichiers", "📎", "{n} fichiers"),
];

/// What a preview says, recognized.
#[derive(Clone, Debug, PartialEq)]
pub struct Sorte {
    pub emoji: &'static str,
    /// French, from [NOMS].
    pub nom: &'static str,
    pub n: usize,
    /// Shown after « · » (file name, poll question, domain…).
    pub detail: String,
}

fn sorte(emoji: &'static str, nom: &'static str) -> Sorte {
    Sorte { emoji, nom, n: 1, detail: String::new() }
}

fn avec(emoji: &'static str, nom: &'static str, detail: &str) -> Sorte {
    Sorte { emoji, nom, n: 1, detail: detail.trim().to_string() }
}

/// The friendly form of a placeholder or of a bare address; None for an
/// ordinary text.
pub fn reconnaitre(texte: &str) -> Option<Sorte> {
    let t = texte.trim();
    if t.is_empty() {
        return None;
    }
    // The Snapchat bridge's bilingual placeholders (« … — ouvrez Snapchat pour le voir / … »).
    if t.contains("ouvrez Snapchat pour le voir") || t.contains("open Snapchat to see it") {
        if t.starts_with("👻") {
            return Some(sorte("👻", "un snap"));
        }
        return Some(sorte("📷", "une photo ou une vidéo"));
    }
    if let Some((_, e, n)) = EXACTS.iter().find(|(x, _, _)| *x == t) {
        return Some(sorte(e, n));
    }
    for (avant, apres, e, nom) in COMPTES {
        if let Some(n) = t.strip_prefix(avant).and_then(|r| r.strip_suffix(apres)).and_then(|n| n.parse::<usize>().ok()) {
            return Some(Sorte { emoji: e, nom, n, detail: String::new() });
        }
    }
    let premiere = t.lines().next().unwrap_or("").trim();
    if let Some(q) = premiere.strip_prefix("📊 Sondage : ") {
        return Some(avec("📊", "un sondage", q));
    }
    if let Some(q) = premiere.strip_prefix("👤 Contact : ").or_else(|| premiere.strip_prefix("👥 Contacts : ")) {
        return Some(avec("👤", "un contact", q));
    }
    // A location: « 📍 Nom » then its map address on the next line.
    if let Some(nom) = premiere.strip_prefix("📍") {
        if t.lines().skip(1).any(|l| est_adresse(l.trim())) {
            let nom = nom.trim();
            if nom == "Position en direct" {
                return Some(sorte("📍", "une position en direct"));
            }
            return Some(avec("📍", "une position", if nom == "Position" { "" } else { nom }));
        }
    }
    // « 📎 rapport.pdf »: a file and its name (short).
    if let Some(nom) = t.strip_prefix("📎 ")
        && !nom.contains('\n')
        && !nom.trim().is_empty()
    {
        let nom = nom.trim();
        return Some(avec("📎", "un fichier", if nom.chars().count() <= 40 { nom } else { "" }));
    }
    if est_adresse(t) {
        return Some(lien(t));
    }
    None
}

/// A text that is only an address (no space). Never slices inside a
/// multi-byte character (« Méthode… » used to panic here).
fn est_adresse(t: &str) -> bool {
    !t.is_empty()
        && !t.contains(char::is_whitespace)
        && ["https://", "http://", "www."].iter().any(|p| t.len() > p.len() && t.get(..p.len()).is_some_and(|d| d.eq_ignore_ascii_case(p)))
}

/// An address's host (lower case, without « www. ») and path (lower case).
fn hote_chemin(url: &str) -> (String, String) {
    let bas = url.to_lowercase();
    let reste = bas.split_once("://").map_or(bas.as_str(), |(_, r)| r);
    let fin = reste.find(['/', '?', '#']).unwrap_or(reste.len());
    let hote = reste[..fin].rsplit('@').next().unwrap_or("").split(':').next().unwrap_or("");
    let hote = hote.strip_prefix("www.").unwrap_or(hote).to_string();
    (hote, reste[fin..].to_string())
}

/// The domain shown for an address: its host without « www. ».
pub fn domaine(url: &str) -> String {
    hote_chemin(url).0
}

fn sur(hote: &str, d: &str) -> bool {
    hote == d || hote.ends_with(&format!(".{d}"))
}

/// A bare address: what it shows (Reel, YouTube video…) or « un lien · domaine ».
pub fn lien(url: &str) -> Sorte {
    let (h, p) = hote_chemin(url);
    let h = h.as_str();
    let commence = |x: &str| p.starts_with(x);
    if sur(h, "fb.watch") {
        return sorte("🎬", "un Reel Facebook");
    }
    if sur(h, "facebook.com") || sur(h, "fb.com") {
        if commence("/reel") || commence("/share/r/") {
            return sorte("🎬", "un Reel Facebook");
        }
        if commence("/watch") || p.contains("/videos/") || commence("/share/v/") {
            return sorte("🎥", "une vidéo Facebook");
        }
        return sorte("🔗", "une publication Facebook");
    }
    if sur(h, "instagram.com") {
        if commence("/reel") {
            return sorte("🎬", "un Reel Instagram");
        }
        if commence("/p/") {
            return sorte("🖼️", "une publication Instagram");
        }
        if commence("/stories/") {
            return sorte("📖", "une story Instagram");
        }
    }
    if sur(h, "youtu.be") {
        return sorte("▶️", "une vidéo YouTube");
    }
    if sur(h, "youtube.com") {
        if commence("/shorts/") {
            return sorte("▶️", "un Short YouTube");
        }
        if commence("/watch") || commence("/live/") {
            return sorte("▶️", "une vidéo YouTube");
        }
    }
    if sur(h, "tiktok.com") {
        return sorte("🎵", "un TikTok");
    }
    if (sur(h, "x.com") || sur(h, "twitter.com")) && p.contains("/status/") {
        return sorte("🐦", "une publication X");
    }
    if sur(h, "reddit.com") || sur(h, "redd.it") {
        return sorte("🔗", "une publication Reddit");
    }
    if sur(h, "spotify.com") || sur(h, "spotify.link") {
        return sorte("🎧", "un lien Spotify");
    }
    let google = h.split('.').any(|l| l == "google");
    if (google && (h.starts_with("maps.") || commence("/maps")))
        || sur(h, "maps.app.goo.gl")
        || (h == "goo.gl" && commence("/maps"))
        || sur(h, "maps.apple.com")
        || sur(h, "openstreetmap.org")
    {
        return sorte("📍", "un lieu");
    }
    avec("🔗", "un lien", h)
}

/// The sentence for a recognized preview.
pub fn phrase(s: &Sorte, from_me: bool, anglais: bool) -> String {
    let appel = s.nom.starts_with("un appel");
    let verbe = VERBES[if !from_me { 0 } else if appel { 2 } else { 1 }];
    let nom = if anglais { NOMS.iter().find(|(f, _)| *f == s.nom).map_or(s.nom, |(_, e)| *e) } else { s.nom };
    let nom = nom.replace("{n}", &s.n.to_string());
    let corps = (if anglais { verbe.1 } else { verbe.0 }).replace("{x}", &nom);
    if s.detail.is_empty() { format!("{} {corps}", s.emoji) } else { format!("{} {corps} · {}", s.emoji, s.detail) }
}

/// The addresses inside a text replaced by their domain (a preview only).
pub fn raccourcir_liens(texte: &str) -> String {
    let mut sortie = String::with_capacity(texte.len());
    let mut mot = String::new();
    let vider = |mot: &mut String, sortie: &mut String| {
        if est_adresse(mot) {
            sortie.push_str(&domaine(mot));
        } else {
            sortie.push_str(mot);
        }
        mot.clear();
    };
    for c in texte.chars() {
        if c.is_whitespace() {
            vider(&mut mot, &mut sortie);
            sortie.push(c);
        } else {
            mot.push(c);
        }
    }
    vider(&mut mot, &mut sortie);
    sortie
}

/// A message's (or preview's) text, French, as shown in a preview or a
/// notification: the friendly line if it is a placeholder or a bare address,
/// otherwise the text translated (src/ponts_langue.rs), its addresses shortened.
pub fn texte(texte_fr: &str, from_me: bool, service: bool, anglais: bool) -> String {
    // A reply: « ↪ » and what it answers as one emoji (🔗 a link, 🎤 a voice
    // message, 📷 a photo…), then the reply itself; a quoted text: « ↪ » alone.
    if let Some((c, reste)) = crate::citation::separer(texte_fr)
        && !reste.trim().is_empty()
    {
        let corps = texte(reste, from_me, service, anglais);
        return match emoji_cite(crate::citation::sans_guillemets(&c.texte)) {
            Some(e) => format!("↪ {e} {corps}"),
            None => format!("↪ {corps}"),
        };
    }
    if let Some(d) = demande(texte_fr, anglais) {
        return d;
    }
    match reconnaitre(texte_fr) {
        Some(s) => phrase(&s, from_me, anglais),
        None => raccourcir_liens(&ponts_langue::traduire(texte_fr, service, anglais)),
    }
}

/// What a quote is, as one emoji: a placeholder's (📷, 🎤, 🎥, 📎, 📍…) or 🔗 for
/// an address, also a bare domain (« facebook.com ») or one cut short (« … »).
/// None for a quoted text.
pub fn emoji_cite(cite: &str) -> Option<&'static str> {
    let q = cite.trim();
    if let Some(s) = reconnaitre(q) {
        return Some(s.emoji);
    }
    // A placeholder cut short (« 🎤 Message voc… »): its leading emoji.
    for e in ["📷", "🎤", "📎", "📍", "📊", "👤"] {
        if q.starts_with(e) {
            return Some(e);
        }
    }
    if q.starts_with("🎬") || q.starts_with("🎥") {
        return Some("🎥");
    }
    let q = q.trim_end_matches('…').trim_end_matches("...");
    let domaine = q.split(['/', '?', '#']).next().unwrap_or("");
    let fin = domaine.rsplit('.').next().unwrap_or("");
    if !q.is_empty()
        && !q.contains(char::is_whitespace)
        && (est_adresse(q)
            || domaine.contains('.')
                && (2..=12).contains(&fin.len())
                && fin.chars().all(|c| c.is_ascii_alphabetic())
                && domaine.chars().all(|c| c.is_ascii_alphanumeric() || c == '.' || c == '-'))
    {
        return Some("🔗");
    }
    None
}

/// What an attachment is, from its mime type, otherwise its name's extension.
/// Snapchat: a received media's type is only known once downloaded; until
/// then, a photo unless its name says video.
fn genre(mime: &str, nom: &str, snapchat: bool) -> &'static str {
    let m = mime.trim().to_ascii_lowercase();
    if nom == "autocollant" {
        return "autocollant";
    }
    if m == "image/gif" {
        return "gif";
    }
    for (p, g) in [("image/", "image"), ("video/", "video"), ("audio/", "audio")] {
        if m.starts_with(p) {
            return g;
        }
    }
    let ext = nom.rsplit_once('.').map(|(_, e)| e.to_ascii_lowercase()).unwrap_or_default();
    match ext.as_str() {
        "gif" => return "gif",
        "jpg" | "jpeg" | "png" | "webp" | "heic" | "heif" | "bmp" => return "image",
        "mp4" | "mov" | "m4v" | "webm" | "mkv" | "3gp" => return "video",
        "mp3" | "m4a" | "ogg" | "oga" | "opus" | "aac" | "wav" | "amr" => return "audio",
        _ => {}
    }
    if snapchat && (m.is_empty() || m == "application/octet-stream") {
        return "image";
    }
    "autre"
}

/// The preview text stored for a message (French, like the bridges'): its
/// text, otherwise what its attachments are (« 📷 3 photos »).
/// `pieces`: (mime, name); `media`: the bridge's summary when there is no
/// attachment; `snapchat`: a Snapchat conversation (see [genre]).
pub fn canonique(texte_fr: &str, pieces: &[(&str, &str)], media: &str, snapchat: bool) -> String {
    if !texte_fr.trim().is_empty() {
        return texte_fr.to_string();
    }
    let n = pieces.len();
    if n == 0 {
        return if media.trim().is_empty() {
            String::new()
        } else if reconnaitre(media).is_some() {
            media.to_string()
        } else {
            "📎 Fichier".into()
        };
    }
    let genres: Vec<&str> = pieces.iter().map(|(m, nom)| genre(m, nom, snapchat)).collect();
    let tous = |g: &str| genres.iter().all(|x| *x == g);
    if n == 1 && tous("autocollant") {
        return "Autocollant".into();
    }
    if n == 1 && tous("gif") {
        return "GIF".into();
    }
    if genres.iter().all(|g| *g == "image" || *g == "gif") {
        return if n == 1 { "📷 Photo".into() } else { format!("📷 {n} photos") };
    }
    if tous("video") {
        return if n == 1 { "🎬 Vidéo".into() } else { format!("🎬 {n} vidéos") };
    }
    if tous("audio") {
        return "🎤 Message vocal".into();
    }
    if n == 1 {
        let nom = pieces[0].1.trim();
        return if nom.is_empty() { "📎 Fichier".into() } else { format!("📎 {nom}") };
    }
    format!("📎 {n} fichiers")
}

/// A conversation's preview line (list). An empty preview: Snapchat leaves it
/// empty for a received photo; elsewhere, a file.
pub fn conversation(preview: &str, from_me: bool, snapchat: bool, anglais: bool) -> String {
    if preview.trim().is_empty() {
        let s = if snapchat { sorte("📷", "une photo") } else { sorte("📎", "un fichier") };
        return phrase(&s, from_me, anglais);
    }
    texte(preview, from_me, false, anglais)
}

#[cfg(test)]
mod essais {
    use super::*;

    fn fr(t: &str, moi: bool) -> String {
        texte(t, moi, false, false)
    }

    fn en(t: &str, moi: bool) -> String {
        texte(t, moi, false, true)
    }

    #[test]
    fn reponses() {
        assert_eq!(fr("↪ « facebook.com »\nC'est drole", true), "↪ 🔗 C'est drole");
        assert_eq!(fr("↪ Stéphanie : instagram.com/reel/abc…\nOui", false), "↪ 🔗 Oui");
        assert_eq!(fr("↪ Stéphanie : https://exemple.com/x\nOui", false), "↪ 🔗 Oui");
        assert_eq!(fr("↪ Vous : 🎤 Message vocal\nJe t'ai entendu", false), "↪ 🎤 Je t'ai entendu");
        assert_eq!(fr("↪ Vous : 📷 Photo\nBelle", false), "↪ 📷 Belle");
        assert_eq!(fr("↪ Alice : 🎬 Vidéo\nWow", false), "↪ 🎥 Wow");
        assert_eq!(fr("↪ Alice : On mange où ?\nChez moi", false), "↪ Chez moi");
        assert_eq!(fr("↪ Alice : Bonjour. Ça va ?\nOui", false), "↪ Oui");
        // The reply itself a photo: its friendly line.
        assert_eq!(fr("↪ Alice : salut\n📷 Photo", true), "↪ 📷 Vous avez envoyé une photo");
        // Not a reply (no second line): unchanged.
        assert_eq!(fr("↪ seul", false), "↪ seul");
    }

    #[test]
    fn pieces() {
        assert_eq!(fr("📷 Photo", false), "📷 Vous avez reçu une photo");
        assert_eq!(fr("📷 Photo", true), "📷 Vous avez envoyé une photo");
        assert_eq!(en("📷 Photo", true), "📷 You sent a photo");
        assert_eq!(fr("📷 3 photos", false), "📷 Vous avez reçu 3 photos");
        assert_eq!(en("🎬 2 vidéos", false), "🎥 You received 2 videos");
        assert_eq!(fr("🎬 Vidéo", false), "🎥 Vous avez reçu une vidéo");
        assert_eq!(fr("GIF", false), "🎞️ Vous avez reçu un GIF");
        assert_eq!(fr("Autocollant", true), "🩷 Vous avez envoyé un autocollant");
        assert_eq!(en("🎤 Message vocal", false), "🎤 You received a voice message");
        assert_eq!(fr("🎤 Voice message", false), "🎤 Vous avez reçu un message vocal");
        assert_eq!(fr("📎 Pièce jointe", false), "📎 Vous avez reçu un fichier");
        assert_eq!(en("📎 Attachment", false), "📎 You received a file");
        assert_eq!(fr("📎 rapport.pdf", false), "📎 Vous avez reçu un fichier · rapport.pdf");
        assert_eq!(fr("📎 4 fichiers", true), "📎 Vous avez envoyé 4 fichiers");
        assert_eq!(fr("📞 Appel", true), "📞 Vous avez passé un appel");
        assert_eq!(en("📞 Appel", false), "📞 You received a call");
        assert_eq!(fr("📊 Sondage : On mange où ?\n• Ici\n• Là", false), "📊 Vous avez reçu un sondage · On mange où ?");
        assert_eq!(fr("👤 Contact : Alice", false), "👤 Vous avez reçu un contact · Alice");
        assert_eq!(fr("📍 Café Névé\nhttps://maps.google.com/?q=45.5,-73.6", false), "📍 Vous avez reçu une position · Café Névé");
        assert_eq!(fr("📍 Position en direct\nhttps://maps.google.com/?q=1,2", false), "📍 Vous avez reçu une position en direct");
        assert_eq!(fr("📍 on se voit là", false), "📍 on se voit là");
    }

    #[test]
    fn snapchat() {
        let media = "📷 Média Snapchat — ouvrez Snapchat pour le voir / Snapchat media — open Snapchat to see it";
        assert_eq!(fr(media, false), "📷 Vous avez reçu une photo ou une vidéo");
        assert_eq!(en("👻 Snap — ouvrez Snapchat pour le voir / Snap — open Snapchat to see it", false), "👻 You received a snap");
        assert_eq!(fr("📷 Snapchat media — open Snapchat to see it", false), "📷 Vous avez reçu une photo ou une vidéo");
        assert_eq!(en("📷 Média Snapchat — ouvrez Snapchat pour le voir", true), "📷 You sent a photo or video");
        assert_eq!(conversation("", false, true, false), "📷 Vous avez reçu une photo");
        assert_eq!(conversation(" ", false, false, true), "📎 You received a file");
    }

    #[test]
    fn liens() {
        let cas = [
            ("https://www.facebook.com/reel/123456", "🎬 Vous avez reçu un Reel Facebook"),
            ("https://fb.watch/abc/", "🎬 Vous avez reçu un Reel Facebook"),
            ("https://www.facebook.com/share/r/1AbC/", "🎬 Vous avez reçu un Reel Facebook"),
            ("https://www.facebook.com/share/p/1AbC/", "🔗 Vous avez reçu une publication Facebook"),
            ("https://m.facebook.com/story.php?id=1", "🔗 Vous avez reçu une publication Facebook"),
            ("https://www.instagram.com/reel/C1x2y3/?igsh=abc", "🎬 Vous avez reçu un Reel Instagram"),
            ("https://instagram.com/reels/C1x2y3/", "🎬 Vous avez reçu un Reel Instagram"),
            ("https://www.instagram.com/p/C1x2y3/", "🖼️ Vous avez reçu une publication Instagram"),
            ("https://www.youtube.com/watch?v=dQw4w9WgXcQ", "▶️ Vous avez reçu une vidéo YouTube"),
            ("https://youtu.be/dQw4w9WgXcQ", "▶️ Vous avez reçu une vidéo YouTube"),
            ("https://youtube.com/shorts/abc", "▶️ Vous avez reçu un Short YouTube"),
            ("https://vm.tiktok.com/ZM123/", "🎵 Vous avez reçu un TikTok"),
            ("https://x.com/jack/status/20", "🐦 Vous avez reçu une publication X"),
            ("https://twitter.com/jack/status/20", "🐦 Vous avez reçu une publication X"),
            ("https://www.reddit.com/r/rust/comments/abc/", "🔗 Vous avez reçu une publication Reddit"),
            ("https://open.spotify.com/track/abc", "🎧 Vous avez reçu un lien Spotify"),
            ("https://maps.app.goo.gl/abc", "📍 Vous avez reçu un lieu"),
            ("https://www.google.com/maps/place/Montreal", "📍 Vous avez reçu un lieu"),
            ("https://goo.gl/maps/abc", "📍 Vous avez reçu un lieu"),
            ("https://www.lapresse.ca/actualites/2026-11-29/article.php", "🔗 Vous avez reçu un lien · lapresse.ca"),
            ("  https://exemple.com/page \n", "🔗 Vous avez reçu un lien · exemple.com"),
        ];
        for (u, attendu) in cas {
            assert_eq!(fr(u, false), attendu, "{u}");
        }
        assert_eq!(en("https://www.instagram.com/reel/x/", true), "🎬 You sent an Instagram Reel");
        assert_eq!(fr("https://x.com/jack", false), "🔗 Vous avez reçu un lien · x.com");
        // Text around: kept, the address shortened.
        assert_eq!(fr("regarde ça https://www.youtube.com/watch?v=abc !", false), "regarde ça youtube.com !");
        assert_eq!(fr("bonjour", true), "bonjour");
    }

    #[test]
    fn demandes() {
        assert_eq!(fr("👋 Voudrait discuter avec vous · @zoe", false), "👋 Voudrait discuter avec vous · @zoe");
        assert_eq!(en("👋 Voudrait discuter avec vous · @zoe", false), "👋 Would like to chat with you · @zoe");
        assert_eq!(fr("Demande de message", false), "👋 Voudrait discuter avec vous");
        assert_eq!(en("Demande de message · Bonjour", false), "👋 Would like to chat with you · Bonjour");
        assert_eq!(fr("Demande de messages groupés", false), "Demande de messages groupés");
        assert_eq!(conversation("👋 Voudrait discuter avec vous", false, true, true), "👋 Would like to chat with you");
    }

    #[test]
    fn textes_du_pont_traduits() {
        assert_eq!(en("🚫 Message retiré", false), "🚫 Message removed");
        assert_eq!(fr("🚫 Message retiré", false), "🚫 Message retiré");
    }

    #[test]
    fn canonique_des_pieces() {
        assert_eq!(canonique("salut", &[("image/jpeg", "")], "", false), "salut");
        assert_eq!(canonique("", &[("image/jpeg", "")], "", false), "📷 Photo");
        assert_eq!(canonique("", &[("image/jpeg", ""), ("image/png", ""), ("image/jpeg", "")], "", false), "📷 3 photos");
        assert_eq!(canonique("", &[("video/mp4", "snapchat-1.mp4")], "", false), "🎬 Vidéo");
        assert_eq!(canonique("", &[("image/gif", "")], "", false), "GIF");
        assert_eq!(canonique("", &[("image/png", "autocollant")], "", false), "Autocollant");
        assert_eq!(canonique("", &[("audio/ogg", "")], "", false), "🎤 Message vocal");
        assert_eq!(canonique("", &[("application/pdf", "rapport.pdf")], "", false), "📎 rapport.pdf");
        assert_eq!(canonique("", &[("application/pdf", "")], "", false), "📎 Fichier");
        assert_eq!(canonique("", &[("application/pdf", "a"), ("image/png", "")], "", false), "📎 2 fichiers");
        assert_eq!(canonique("", &[], "autocollant", false), "autocollant");
        assert_eq!(canonique("", &[], "application/zip", false), "📎 Fichier");
        assert_eq!(canonique("", &[], "", false), "");
        // Snapchat: mime unknown until downloaded.
        assert_eq!(canonique("", &[("", "snapchat-1.jpg")], "", true), "📷 Photo");
        assert_eq!(canonique("", &[("", "x")], "", true), "📷 Photo");
        assert_eq!(canonique("", &[("application/octet-stream", "snapchat-1.mp4")], "", true), "🎬 Vidéo");
        assert_eq!(canonique("", &[("", "x")], "", false), "📎 x");
        assert_eq!(canonique("", &[("", "photo.HEIC")], "", false), "📷 Photo");
    }

    #[test]
    fn chaque_nom_a_son_anglais() {
        for (_, _, n) in EXACTS {
            assert!(NOMS.iter().any(|(f, _)| f == n), "{n}");
        }
        for (_, _, _, n) in COMPTES {
            assert!(NOMS.iter().any(|(f, _)| f == n), "{n}");
        }
    }

    /// Android (Langue.kt) and iOS (Langue.swift) have the same tables.
    #[test]
    fn memes_tables_qu_android_et_ios() {
        let racine = env!("CARGO_MANIFEST_DIR");
        let kt = std::fs::read_to_string(format!("{racine}/android/app/src/main/java/ca/jasette/android/Langue.kt")).unwrap();
        let swift = std::fs::read_to_string(format!("{racine}/ios/Jasette/Langue.swift")).unwrap();
        for (fr, en) in VERBES.iter().chain(NOMS) {
            let paire = format!("\"{fr}\" to \"{en}\"");
            assert!(kt.contains(&paire), "Langue.kt n'a pas {paire}");
            let paire = format!("(\"{fr}\", \"{en}\")");
            assert!(swift.contains(&paire), "Langue.swift n'a pas {paire}");
        }
        let kt = std::fs::read_to_string(format!("{racine}/android/app/src/main/java/ca/jasette/android/Resume.kt")).unwrap();
        let swift = std::fs::read_to_string(format!("{racine}/ios/Jasette/Resume.swift")).unwrap();
        let paire = format!("\"{}\" to \"{}\"", DEMANDE.0, DEMANDE.1);
        assert!(kt.contains(&paire), "Resume.kt n'a pas {paire}");
        let paire = format!("(\"{}\", \"{}\")", DEMANDE.0, DEMANDE.1);
        assert!(swift.contains(&paire), "Resume.swift n'a pas {paire}");
        for (x, e, n) in EXACTS {
            let ligne = format!("Triple(\"{x}\", \"{e}\", \"{n}\")");
            assert!(kt.contains(&ligne), "Resume.kt n'a pas {ligne}");
            let ligne = format!("(\"{x}\", \"{e}\", \"{n}\")");
            assert!(swift.contains(&ligne), "Resume.swift n'a pas {ligne}");
        }
    }
}

#[cfg(test)]
mod tests_accents {
    #[test]
    fn texte_accentue_court_ne_panique_pas() {
        for t in ["Méthodes", "é", "wwé", "htté", "https:/é", "Écris une histoire"] {
            let _ = super::est_adresse(t);
        }
        assert!(!super::est_adresse("Méthodes"));
        assert!(super::est_adresse("https://exemple.com"));
    }
}
