// « Ce que j'écoute » ("What I'm listening to", serveur/PROTOCOLE.md, §5.12): the music note.
//
// No Spotify API: the local player, through MPRIS on D-Bus
// (`org.mpris.MediaPlayer2.spotify`), polled every 30 s by a separate thread,
// only if sharing is on for this device. The engine (pure, tested)
// decides when to publish: at most once every 15 minutes, only if
// the text changes; the artist (or genre) chosen is the one that played the
// longest during the period; cleared only once, after
// 20 minutes without playback. The genre comes from MusicBrainz (« genre »
// format only), at most one request per second, with a local cache.
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use serde_json::Value;

/// At most one music publication per 15-minute period.
pub const PERIODE_MS: i64 = 15 * 60_000;
/// The music note is cleared after 20 minutes without playback.
pub const SILENCE_MS: i64 = 20 * 60_000;
/// A longer gap between two polls doesn't count in full.
const ECART_MAX_MS: i64 = 90_000;
/// We wait for the genre at most this long before publishing without it.
const ATTENTE_GENRE_MS: i64 = 30_000;

/// What Spotify is playing.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Lecture {
    pub titre: String,
    pub artiste: String,
    /// A podcast: the show's name (otherwise empty).
    pub emission: String,
    pub balado: bool,
    pub joue: bool,
}

/// An artist's genre: not known yet (request in progress), or known (maybe none).
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Genre {
    Attente,
    Connu(Option<String>),
}

/// What the engine asks for.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Action {
    Publier(String),
    Effacer,
}

/// What played during the period: a key (artist, show or title) and its duration.
#[derive(Clone, Debug, PartialEq, Eq)]
struct Joue {
    lecture: Lecture,
    ms: i64,
}

#[derive(Debug, Default)]
pub struct Moteur {
    /// Start of the current period (ms); 0: none.
    debut: i64,
    /// The last music publication (ms) and its text.
    publie_a: i64,
    publie: Option<String>,
    /// Last poll, last playback heard (ms).
    dernier_sondage: i64,
    derniere_lecture: i64,
    /// The music note has already been cleared after the silence.
    efface: bool,
    periode: Vec<(String, Joue)>,
}

impl Moteur {
    /// A poll, at time `maintenant` (ms). `musicale`: the current note
    /// (on one of the services) comes from the music. `format`: "artiste" (or
    /// empty), "genre" or "titre". `limite`: the maximum text length.
    pub fn sondage(
        &mut self,
        maintenant: i64,
        lecture: Option<&Lecture>,
        musicale: bool,
        format: &str,
        anglais: bool,
        limite: usize,
        genre: &dyn Fn(&str) -> Genre,
    ) -> Option<Action> {
        let ecart = if self.dernier_sondage > 0 { (maintenant - self.dernier_sondage).clamp(0, ECART_MAX_MS) } else { 0 };
        self.dernier_sondage = maintenant;
        if let Some(l) = lecture.filter(|l| l.joue && !(l.artiste.is_empty() && l.titre.is_empty() && l.emission.is_empty())) {
            self.derniere_lecture = maintenant;
            if self.debut == 0 {
                self.debut = maintenant;
            }
            let cle = cle_de(l, format);
            match self.periode.iter_mut().find(|(c, _)| *c == cle) {
                Some((_, j)) => {
                    j.ms += ecart;
                    j.lecture = l.clone();
                }
                None => self.periode.push((cle, Joue { lecture: l.clone(), ms: ecart })),
            }
            // First publication right away; then, at the end of each period.
            // (After a clear, music that resumes is also published right away.)
            let due = self.publie_a == 0 || maintenant - self.publie_a >= PERIODE_MS;
            if !due || (self.publie.is_some() && maintenant - self.debut < PERIODE_MS) {
                return None;
            }
            // What played the longest (on a tie: the most recent).
            let gagnant = self.periode.iter().rev().max_by_key(|(_, j)| j.ms).map(|(_, j)| j.lecture.clone())?;
            let g = if format == "genre" && !gagnant.balado {
                match genre(&gagnant.artiste) {
                    Genre::Attente if maintenant - self.debut < ATTENTE_GENRE_MS => return None,
                    Genre::Attente => None,
                    Genre::Connu(g) => g,
                }
            } else {
                None
            };
            let texte = tronquer(&texte_note(&gagnant, format, g.as_deref(), anglais), limite);
            // The period is judged: the next one starts.
            self.periode.clear();
            self.debut = maintenant;
            if musicale && self.publie.as_deref() == Some(texte.as_str()) {
                return None;
            }
            self.publie_a = maintenant;
            self.publie = Some(texte.clone());
            self.efface = false;
            return Some(Action::Publier(texte));
        }
        // Nothing playing: a pause clears nothing, 20 minutes of silence does.
        if self.publie.is_some() && !self.efface && self.derniere_lecture > 0 && maintenant - self.derniere_lecture >= SILENCE_MS {
            self.efface = true;
            self.publie = None;
            self.periode.clear();
            self.debut = 0;
            return Some(Action::Effacer);
        }
        None
    }
}

fn cle_de(l: &Lecture, format: &str) -> String {
    match format {
        "titre" => format!("{}\u{1}{}", l.titre, if l.balado { &l.emission } else { &l.artiste }),
        _ if l.balado => format!("\u{2}{}", if l.emission.is_empty() { &l.artiste } else { &l.emission }),
        _ => l.artiste.clone(),
    }
}

/// The note's text, before truncation.
pub fn texte_note(l: &Lecture, format: &str, genre: Option<&str>, anglais: bool) -> String {
    let emission = if l.emission.is_empty() { &l.artiste } else { &l.emission };
    let ecoute = if anglais { "Listening to" } else { "Écoute" };
    match (format, l.balado) {
        ("titre", true) => format!("🎙️ {} — {emission}", l.titre),
        ("titre", false) => format!("🎵 {} — {}", l.titre, l.artiste),
        ("genre", true) => if anglais { "🎙️ Listening to a podcast".into() } else { "🎙️ Écoute un podcast".into() },
        ("genre", false) if genre.is_some() => {
            let g = genre.unwrap_or_default();
            if anglais { format!("🎵 Listening to {}!", genre_anglais(g)) } else { format!("🎵 Écoute {} !", genre_francais(g)) }
        }
        (_, true) => format!("🎙️ {ecoute} {emission}"),
        _ => format!("🎵 {ecoute} {}", l.artiste),
    }
}

/// Truncates to `max` characters (code points), with « … ».
pub fn tronquer(s: &str, max: usize) -> String {
    if s.chars().count() <= max || max == 0 {
        return s.to_string();
    }
    let mut r: String = s.chars().take(max.saturating_sub(1)).collect::<String>().trim_end().to_string();
    r.push('…');
    r
}

/// Common genres (MusicBrainz tags): key, in French with
/// the article, in English.
const GENRES: [(&str, &str, &str); 24] = [
    ("rock", "du rock", "rock"),
    ("pop", "de la pop", "pop"),
    ("hip hop", "du hip-hop", "hip-hop"),
    ("hip-hop", "du hip-hop", "hip-hop"),
    ("rap", "du rap", "rap"),
    ("jazz", "du jazz", "jazz"),
    ("electronic", "de l'électro", "electronic music"),
    ("electro", "de l'électro", "electro"),
    ("techno", "de la techno", "techno"),
    ("house", "de la house", "house"),
    ("classical", "de la musique classique", "classical music"),
    ("metal", "du métal", "metal"),
    ("heavy metal", "du métal", "heavy metal"),
    ("country", "du country", "country"),
    ("rnb", "du R&B", "R&B"),
    ("r&b", "du R&B", "R&B"),
    ("folk", "du folk", "folk"),
    ("punk", "du punk", "punk"),
    ("blues", "du blues", "blues"),
    ("reggae", "du reggae", "reggae"),
    ("soul", "du soul", "soul"),
    ("funk", "du funk", "funk"),
    ("indie", "de l'indie", "indie"),
    ("alternative rock", "du rock alternatif", "alternative rock"),
];

fn genre_francais(g: &str) -> String {
    let b = g.to_lowercase();
    if let Some((_, fr, _)) = GENRES.iter().find(|(k, _, _)| *k == b) {
        return fr.to_string();
    }
    // A rare genre: as is, with the article.
    if b.starts_with(['a', 'e', 'é', 'i', 'o', 'u', 'h']) { format!("de l'{g}") } else { format!("du {g}") }
}

fn genre_anglais(g: &str) -> String {
    let b = g.to_lowercase();
    GENRES.iter().find(|(k, _, _)| *k == b).map(|(_, _, en)| en.to_string()).unwrap_or_else(|| g.to_string())
}

/// The genre from a MusicBrainz answer (`/ws/2/artist/?query=…&fmt=json`):
/// the most-voted tag of the first artist.
pub fn genre_musicbrainz(v: &Value) -> Option<String> {
    let tags = v.get("artists")?.as_array()?.first()?.get("tags")?.as_array()?;
    tags.iter()
        .filter_map(|t| Some((t.get("count").and_then(Value::as_i64).unwrap_or(0), t.get("name")?.as_str()?)))
        .filter(|(_, n)| !n.trim().is_empty())
        .max_by_key(|(c, _)| *c)
        .map(|(_, n)| n.trim().to_string())
}

// ---------------------------------------------------------------------------
// The player (MPRIS) and MusicBrainz, off the UI thread
// ---------------------------------------------------------------------------

/// What the music thread shares with the UI.
#[derive(Default)]
pub struct Lecteur {
    /// Poll MPRIS (sharing is on for this device).
    pub actif: AtomicBool,
    /// The last poll: nothing (Spotify absent or stopped), or what's playing.
    pub derniere: Mutex<Option<Option<Lecture>>>,
    /// Known genres (artist → genre) and the artists to look up.
    genres: Mutex<HashMap<String, Option<String>>>,
    a_chercher: Mutex<Vec<String>>,
    lance: AtomicBool,
}

impl Lecteur {
    /// Starts the thread (only once); it does nothing while `actif` is false.
    pub fn demarrer(self: &Arc<Self>, cache_genres: PathBuf) {
        if self.lance.swap(true, Ordering::SeqCst) {
            return;
        }
        if let Ok(t) = std::fs::read_to_string(&cache_genres)
            && let Ok(m) = serde_json::from_str::<HashMap<String, Option<String>>>(&t)
            && let Ok(mut g) = self.genres.lock()
        {
            *g = m;
        }
        let moi = self.clone();
        let _ = std::thread::Builder::new().name("musique".into()).spawn(move || moi.boucle(cache_genres));
    }

    /// An artist's genre; if unknown, it is queued for MusicBrainz.
    pub fn genre(&self, artiste: &str) -> Genre {
        let cle = artiste.trim().to_lowercase();
        if let Some(g) = self.genres.lock().ok().and_then(|g| g.get(&cle).cloned()) {
            return Genre::Connu(g);
        }
        if let Ok(mut f) = self.a_chercher.lock()
            && !f.contains(&cle)
        {
            f.push(cle);
        }
        Genre::Attente
    }

    fn boucle(&self, cache_genres: PathBuf) {
        let mut connexion: Option<zbus::blocking::Connection> = None;
        let mut prochain_sondage = Instant::now();
        let mut derniere_requete: Option<Instant> = None;
        loop {
            std::thread::sleep(Duration::from_millis(500));
            if !self.actif.load(Ordering::Relaxed) {
                continue;
            }
            // MusicBrainz: one artist at a time, at most one request per second.
            let artiste = self.a_chercher.lock().ok().and_then(|mut f| (!f.is_empty()).then(|| f.remove(0)));
            if let Some(a) = artiste {
                if let Some(t) = derniere_requete {
                    let ecoule = t.elapsed();
                    if ecoule < Duration::from_secs(1) {
                        std::thread::sleep(Duration::from_secs(1) - ecoule);
                    }
                }
                derniere_requete = Some(Instant::now());
                let g = chercher_genre(&a);
                if let Ok(mut m) = self.genres.lock() {
                    m.insert(a, g);
                    if let Ok(t) = serde_json::to_string(&*m) {
                        let _ = std::fs::write(&cache_genres, t);
                    }
                }
            }
            if Instant::now() < prochain_sondage {
                continue;
            }
            prochain_sondage = Instant::now() + Duration::from_secs(30);
            if connexion.is_none() {
                connexion = zbus::blocking::Connection::session().ok();
            }
            let lu = match connexion.as_ref().map(lire_mpris) {
                Some(Ok(l)) => l,
                Some(Err(Absent::Bus)) => {
                    connexion = None;
                    None
                }
                _ => None,
            };
            if let Ok(mut d) = self.derniere.lock() {
                *d = Some(lu);
            }
        }
    }
}

enum Absent {
    /// Spotify isn't running.
    Lecteur,
    /// The bus itself no longer answers.
    Bus,
}

/// What Spotify is playing, through MPRIS; Ok(None): nothing.
fn lire_mpris(c: &zbus::blocking::Connection) -> Result<Option<Lecture>, Absent> {
    use zbus::zvariant::OwnedValue;
    let p = zbus::blocking::Proxy::new(c, "org.mpris.MediaPlayer2.spotify", "/org/mpris/MediaPlayer2", "org.mpris.MediaPlayer2.Player")
        .map_err(|_| Absent::Bus)?;
    let statut: String = match p.get_property("PlaybackStatus") {
        Ok(s) => s,
        Err(zbus::Error::MethodError(..)) | Err(zbus::Error::FDO(_)) => return Err(Absent::Lecteur),
        Err(_) => return Err(Absent::Bus),
    };
    let meta: HashMap<String, OwnedValue> = p.get_property("Metadata").map_err(|_| Absent::Lecteur)?;
    let texte = |k: &str| -> String {
        meta.get(k).and_then(|v| String::try_from(v.try_clone().ok()?).ok()).unwrap_or_default()
    };
    let artistes: Vec<String> =
        meta.get("xesam:artist").and_then(|v| Vec::<String>::try_from(v.try_clone().ok()?).ok()).unwrap_or_default();
    // mpris:trackid is an object path (sometimes a string).
    let piste = meta
        .get("mpris:trackid")
        .and_then(|v| {
            let v = v.try_clone().ok()?;
            zbus::zvariant::OwnedObjectPath::try_from(v.try_clone().ok()?)
                .map(|o| o.as_str().to_string())
                .ok()
                .or_else(|| String::try_from(v).ok())
        })
        .unwrap_or_default();
    Ok(Some(lecture_de(&statut, &texte("xesam:title"), &artistes, &texte("xesam:album"), &piste)))
}

/// A playback from the MPRIS fields.
pub fn lecture_de(statut: &str, titre: &str, artistes: &[String], album: &str, piste: &str) -> Lecture {
    let balado = piste.contains("spotify:episode:") || piste.contains("/episode/");
    let artiste = artistes.iter().filter(|a| !a.trim().is_empty()).cloned().collect::<Vec<_>>().join(", ");
    Lecture {
        titre: titre.trim().to_string(),
        emission: if balado { if album.trim().is_empty() { artiste.clone() } else { album.trim().to_string() } } else { String::new() },
        artiste,
        balado,
        joue: statut == "Playing",
    }
}

/// MusicBrainz: an artist's genre (None: none, or error).
fn chercher_genre(artiste: &str) -> Option<String> {
    let nom = artiste.replace('"', " ");
    let requete = format!("artist:\"{nom}\"");
    let r = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(10))
        .user_agent("Jasette/0.1 (https://jonathanguernon.net/jasette)")
        .build()
        .get("https://musicbrainz.org/ws/2/artist/")
        .query("query", &requete)
        .query("fmt", "json")
        .call()
        .ok()?;
    let v: Value = serde_json::from_reader(r.into_reader().take(1 << 20)).ok()?;
    genre_musicbrainz(&v)
}

use std::io::Read as _;

#[cfg(test)]
mod essais {
    use super::*;
    use serde_json::json;

    const MIN: i64 = 60_000;

    fn chanson(artiste: &str, titre: &str) -> Lecture {
        Lecture { titre: titre.into(), artiste: artiste.into(), emission: String::new(), balado: false, joue: true }
    }

    fn sans_genre(_: &str) -> Genre {
        Genre::Connu(None)
    }

    #[test]
    fn textes() {
        let l = chanson("Daft Punk", "One More Time");
        assert_eq!(texte_note(&l, "artiste", None, false), "🎵 Écoute Daft Punk");
        assert_eq!(texte_note(&l, "", None, true), "🎵 Listening to Daft Punk");
        assert_eq!(texte_note(&l, "genre", Some("rock"), false), "🎵 Écoute du rock !");
        assert_eq!(texte_note(&l, "genre", Some("electronic"), false), "🎵 Écoute de l'électro !");
        assert_eq!(texte_note(&l, "genre", Some("rock"), true), "🎵 Listening to rock!");
        assert_eq!(texte_note(&l, "genre", None, false), "🎵 Écoute Daft Punk");
        assert_eq!(texte_note(&l, "titre", None, false), "🎵 One More Time — Daft Punk");
        let b = lecture_de("Playing", "Épisode 2100", &["Joe Rogan".into()], "The Joe Rogan Experience", "spotify:episode:abc");
        assert!(b.balado);
        assert_eq!(texte_note(&b, "artiste", None, false), "🎙️ Écoute The Joe Rogan Experience");
        assert_eq!(texte_note(&b, "genre", None, true), "🎙️ Listening to a podcast");
        let c = lecture_de("Paused", "Get Lucky", &["Daft Punk".into(), "Pharrell Williams".into()], "RAM", "/com/spotify/track/123");
        assert!(!c.balado && !c.joue);
        assert_eq!(c.artiste, "Daft Punk, Pharrell Williams");
        let t = tronquer("🎵 Écoute Godspeed You! Black Emperor", 20);
        assert!(t.chars().count() <= 20 && t.ends_with('…'), "{t}");
        assert_eq!(tronquer("court", 60), "court");
        assert_eq!(tronquer(&"é".repeat(80), 60).chars().count(), 60);
    }

    #[test]
    fn musicbrainz() {
        // An answer like those from /ws/2/artist/?query=…&fmt=json (shortened).
        let v = json!({"created": "2026-11-26T00:00:00.000Z", "count": 2, "offset": 0, "artists": [
            {"id": "056e4f3e-d505-4dad-8ec1-d04f521cbb56", "name": "Daft Punk", "score": 100,
             "tags": [{"count": 3, "name": "house"}, {"count": 12, "name": "electronic"}, {"count": 5, "name": "french"}]},
            {"id": "x", "name": "Daft Punk Tribute", "tags": [{"count": 40, "name": "rock"}]}]});
        assert_eq!(genre_musicbrainz(&v).as_deref(), Some("electronic"));
        assert_eq!(genre_musicbrainz(&json!({"artists": [{"name": "Inconnu"}]})), None);
        assert_eq!(genre_musicbrainz(&json!({"artists": []})), None);
        assert_eq!(genre_musicbrainz(&json!({"error": "rate limited"})), None);
    }

    #[test]
    fn anti_rafale() {
        let mut m = Moteur::default();
        let t0 = 1_000_000_000_000;
        let a = chanson("Daft Punk", "One More Time");
        // First poll with music: publish right away.
        assert_eq!(m.sondage(t0, Some(&a), false, "", false, 60, &sans_genre), Some(Action::Publier("🎵 Écoute Daft Punk".into())));
        // Another song, 30 s later: nothing before 15 minutes.
        let b = chanson("Justice", "D.A.N.C.E.");
        let mut t = t0;
        let mut publications = 0;
        for _ in 0..60 {
            t += MIN / 2;
            // Justice plays 20 min, Daft Punk (again) the last 10.
            let l = if t - t0 <= 20 * MIN { &b } else { &a };
            if let Some(Action::Publier(_)) = m.sondage(t, Some(l), true, "", false, 60, &sans_genre) {
                publications += 1;
            }
        }
        // 30 minutes: at most two periods judged.
        assert!(publications <= 2, "{publications}");
        // 19 min pause: nothing; at 20 min: cleared, only once.
        let pause = t;
        let arret = Lecture { joue: false, ..a.clone() };
        for k in 1..=38 {
            let r = m.sondage(pause + k * MIN / 2, Some(&arret), true, "", false, 60, &sans_genre);
            assert_eq!(r, None, "pause {k}");
        }
        assert_eq!(m.sondage(pause + 20 * MIN, None, true, "", false, 60, &sans_genre), Some(Action::Effacer));
        assert_eq!(m.sondage(pause + 25 * MIN, None, false, "", false, 60, &sans_genre), None);
    }

    #[test]
    fn le_plus_long_gagne() {
        let mut m = Moteur::default();
        let t0 = 2_000_000_000_000;
        let a = chanson("Daft Punk", "x");
        let b = chanson("Justice", "y");
        assert!(m.sondage(t0, Some(&a), false, "", false, 60, &sans_genre).is_some());
        let mut t = t0;
        let mut r = None;
        // 15 minutes: Justice 11 min, then Daft Punk 4 min (the last one).
        while t < t0 + 15 * MIN {
            t += MIN / 2;
            let l = if t - t0 <= 11 * MIN { &b } else { &a };
            if let Some(x) = m.sondage(t, Some(l), true, "", false, 60, &sans_genre) {
                r = Some(x);
            }
        }
        assert_eq!(r, Some(Action::Publier("🎵 Écoute Justice".into())));
        // Same text, note still musical: no new publication.
        let mut t2 = t;
        let mut encore = None;
        while t2 < t + 16 * MIN {
            t2 += MIN / 2;
            if let Some(x) = m.sondage(t2, Some(&b), true, "", false, 60, &sans_genre) {
                encore = Some(x);
            }
        }
        assert_eq!(encore, None);
        // The note is no longer musical (written by hand): the music goes over it.
        let mut t3 = t2;
        let mut apres = None;
        while t3 < t2 + 16 * MIN && apres.is_none() {
            t3 += MIN / 2;
            apres = m.sondage(t3, Some(&b), false, "", false, 60, &sans_genre);
        }
        assert_eq!(apres, Some(Action::Publier("🎵 Écoute Justice".into())));
    }

    #[test]
    fn attend_le_genre() {
        let mut m = Moteur::default();
        let t0 = 3_000_000_000_000;
        let a = chanson("Daft Punk", "x");
        let attente = |_: &str| Genre::Attente;
        assert_eq!(m.sondage(t0, Some(&a), false, "genre", false, 60, &attente), None);
        let connu = |_: &str| Genre::Connu(Some("electronic".into()));
        assert_eq!(
            m.sondage(t0 + 2_000, Some(&a), false, "genre", false, 60, &connu),
            Some(Action::Publier("🎵 Écoute de l'électro !".into()))
        );
    }
}
