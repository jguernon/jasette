//! The Go bridge (`jasette-pont`), launched as a child process.
//!
//! Commands: one JSON line on its standard input. News: one JSON line
//! on its standard output, read by a separate thread and kept until
//! the UI takes it ([`Pont::recevoir`]). Its logs go straight
//! to Jasette's standard error.
//!
//! Or the same service served by a Jasette server ([`Pont::distant`],
//! see `distant.rs`): same interface, the UI only has to choose which one to
//! create.

use std::io::{BufRead, BufReader, Write};
use std::path::PathBuf;
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::Mutex;
use std::sync::mpsc::{Receiver, channel};

use serde_json::{Value, json};

#[path = "distant.rs"]
pub mod distant;

#[allow(unused_imports)] // used by the UI (“Jasette server” settings)
pub use distant::{ConfigServeur, PORT_PAR_DEFAUT, Verification, code_verification, jumeler, verifier_serveur};
pub use distant::{CopieMarques, Marques, NouvelleMarques, Personne, SuiviMarques, nettoyer_personnes, nettoyer_refus};
pub use distant::{ContactPerso, nettoyer_contacts_perso, photo_en_cache};
pub use distant::{EtatMcp, commande_contexte, commande_contexte_flux, commande_mcp, hote_de};
pub use distant::apercu_lien;
pub use distant::{EtatLien, etat_lien, services_offerts};

pub struct Pont {
    genre: Genre,
}

/// « Afficher qui est en ligne » (Show who's online): passed to local bridges at launch
/// (`JASETTE_PRESENCE`, PROTOCOLE.md §5.10), then via the `presence` command.
static PRESENCE: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(true);

pub fn regler_presence(oui: bool) {
    PRESENCE.store(oui, std::sync::atomic::Ordering::Relaxed);
}

/// « Afficher les notes de mes contacts » (Show my contacts' notes): passed to local bridges at
/// launch (`JASETTE_NOTES`, PROTOCOLE.md §5.12), then via `notes_contacts`.
static NOTES: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(true);

pub fn regler_notes(oui: bool) {
    NOTES.store(oui, std::sync::atomic::Ordering::Relaxed);
}

/// « Afficher les stories Facebook et Instagram »: passed to local bridges at
/// launch (`JASETTE_STORIES`, PROTOCOLE.md §5.15), then via `stories`.
static STORIES: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

pub fn regler_stories(oui: bool) {
    STORIES.store(oui, std::sync::atomic::Ordering::Relaxed);
}

enum Genre {
    /// A child process on this machine.
    Local { enfant: Mutex<Child>, entree: Mutex<ChildStdin>, nouvelles: Mutex<Receiver<Value>> },
    /// A service of a Jasette server.
    Distant(distant::PontDistant),
}

/// The environment variable `var`, otherwise `nom` next to the executable,
/// otherwise in the project's `.cache/bin`.
pub(crate) fn chemin(nom: &str, var: &str) -> Option<PathBuf> {
    if let Some(p) = std::env::var_os(var) {
        return Some(PathBuf::from(p));
    }
    // Windows: jasette-pont.exe, etc.
    #[cfg(target_os = "windows")]
    let nom = &format!("{nom}.exe");
    let mut essais = Vec::new();
    if let Ok(exe) = std::env::current_exe()
        && let Some(dir) = exe.parent()
    {
        essais.push(dir.join(nom));
    }
    essais.push(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache/bin").join(nom));
    essais.into_iter().find(|p| p.is_file())
}

impl Pont {
    /// The Google Messages bridge.
    pub fn lancer() -> Result<Self, String> {
        Self::lancer_nomme("jasette-pont", "JASETTE_PONT", None)
    }

    /// The bridge of a service other than Google: “messenger” or “instagram”
    /// (the Meta bridge, one copy per service, each with its own data
    /// folder), or “threads”, “whatsapp”, “signal”, “x”, “telegram”, “bluesky”, “discord”, “reddit”, “tiktok”, “linkedin”, “slack”, “groupme”, “irc”, “matrix”, “mastodon”, “xmpp”, “zulip” (one bridge each, speaking
    /// the same protocol; error if its binary is missing).
    pub fn lancer_meta(service: &str) -> Result<Self, String> {
        match service {
            "threads" => return Self::lancer_nomme("jasette-threads", "JASETTE_THREADS", None),
            "whatsapp" => return Self::lancer_nomme("jasette-wa", "JASETTE_WA", None),
            "signal" => return Self::lancer_nomme("jasette-signal", "JASETTE_SIGNAL", None),
            "x" => return Self::lancer_nomme("jasette-x", "JASETTE_X", None),
            "telegram" => return Self::lancer_nomme("jasette-telegram", "JASETTE_TELEGRAM", None),
            "bluesky" => return Self::lancer_nomme("jasette-bluesky", "JASETTE_BLUESKY", None),
            "discord" => return Self::lancer_nomme("jasette-discord", "JASETTE_DISCORD", None),
            "reddit" => return Self::lancer_nomme("jasette-reddit", "JASETTE_REDDIT", None),
            "tiktok" => return Self::lancer_nomme("jasette-tiktok", "JASETTE_TIKTOK", None),
            "linkedin" => return Self::lancer_nomme("jasette-linkedin", "JASETTE_LINKEDIN", None),
            "slack" => return Self::lancer_nomme("jasette-slack", "JASETTE_SLACK", None),
            "groupme" => return Self::lancer_nomme("jasette-groupme", "JASETTE_GROUPME", None),
            "irc" => return Self::lancer_nomme("jasette-irc", "JASETTE_IRC", None),
            "matrix" => return Self::lancer_nomme("jasette-matrix", "JASETTE_MATRIX", None),
            "mastodon" => return Self::lancer_nomme("jasette-mastodon", "JASETTE_MASTODON", None),
            "xmpp" => return Self::lancer_nomme("jasette-xmpp", "JASETTE_XMPP", None),
            "zulip" => return Self::lancer_nomme("jasette-zulip", "JASETTE_ZULIP", None),
            // iMessage has no local bridge: only a Jasette server on a Mac offers it.
            "sms" => return Err("SMS : seulement par un serveur Jasette".into()),
            "imessage" => return Err("iMessage : seulement par un serveur Jasette sur Mac".into()),
            // Snapchat (experimental): only through a Jasette server, always on,
            // which keeps the session alive; never a local bridge (any system).
            "snapchat" => return Err("Snapchat : seulement par un serveur Jasette".into()),
            // Claude writes through the MCP connection of a Jasette server (serveur/claude.go).
            "claude" => return Err("Claude : seulement par un serveur Jasette".into()),
            _ => {}
        }
        // Instagram changed protocol: its own bridge (instameow), if present.
        if service == "instagram" && chemin("jasette-ig", "JASETTE_IG").is_some() {
            return Self::lancer_nomme("jasette-ig", "JASETTE_IG", Some(service));
        }
        Self::lancer_nomme("jasette-meta", "JASETTE_META", Some(service))
    }

    fn lancer_nomme(nom: &str, var: &str, service: Option<&str>) -> Result<Self, String> {
        let chemin = chemin(nom, var).ok_or_else(|| format!("{nom} introuvable"))?;
        let mut cmd = Command::new(&chemin);
        // Windows: a bridge is a “console” program; no black window.
        #[cfg(target_os = "windows")]
        {
            use std::os::windows::process::CommandExt;
            cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW
        }
        if let Some(s) = service {
            cmd.env("JASETTE_META_SERVICE", s);
        }
        cmd.env("JASETTE_PRESENCE", if PRESENCE.load(std::sync::atomic::Ordering::Relaxed) { "1" } else { "0" });
        cmd.env("JASETTE_NOTES", if NOTES.load(std::sync::atomic::Ordering::Relaxed) { "1" } else { "0" });
        cmd.env("JASETTE_STORIES", if STORIES.load(std::sync::atomic::Ordering::Relaxed) { "1" } else { "0" });
        // In development, downloaded photos stay in the project's .cache.
        if std::env::var_os("JASETTE_MEDIA").is_none() {
            let projet = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache");
            if projet.is_dir() {
                cmd.env("JASETTE_MEDIA", projet.join("media"));
            }
        }
        let mut enfant = cmd
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .map_err(|e| format!("{}: {e}", chemin.display()))?;
        let entree = enfant.stdin.take().ok_or("pas d'entrée")?;
        let sortie = enfant.stdout.take().ok_or("pas de sortie")?;
        let (tx, rx) = channel();
        std::thread::Builder::new()
            .name("pont".into())
            .spawn(move || {
                for ligne in BufReader::new(sortie).lines() {
                    let Ok(ligne) = ligne else { break };
                    match serde_json::from_str::<Value>(&ligne) {
                        Ok(v) => {
                            if tx.send(v).is_err() {
                                return;
                            }
                        }
                        Err(e) => eprintln!("jasette : ligne illisible du pont : {e}"),
                    }
                }
                let _ = tx.send(json!({"ev": "pont_ferme"}));
            })
            .map_err(|e| e.to_string())?;
        Ok(Self {
            genre: Genre::Local { enfant: Mutex::new(enfant), entree: Mutex::new(entree), nouvelles: Mutex::new(rx) },
        })
    }

    /// The service `service` (“google”, “messenger”, “instagram”,
    /// “whatsapp”, “signal”, “x”, “telegram”, “bluesky” or “discord”) of a
    /// paired Jasette server. Non-blocking: the connection (only one per
    /// server, shared between services) happens in the background, and
    /// the UI receives `state: connecting` then the real state of the
    /// server's bridge.
    #[allow(dead_code)] // called by the UI in « Utiliser un serveur Jasette » (Use a Jasette server) mode
    pub fn distant(config: &ConfigServeur, service: &str) -> Self {
        Self { genre: Genre::Distant(distant::PontDistant::brancher(config, service, true)) }
    }

    /// The service `service` of an extra Jasette server (« Autres
    /// serveurs »): same as [`Pont::distant`], but the marks stay on the
    /// main server (none are read from or sent to this one).
    pub fn distant_annexe(config: &ConfigServeur, service: &str) -> Self {
        Self { genre: Genre::Distant(distant::PontDistant::brancher(config, service, false)) }
    }

    /// A service of the main Jasette server (the one that keeps the marks).
    pub fn serveur_principal(&self) -> bool {
        matches!(&self.genre, Genre::Distant(d) if d.principal())
    }

    pub fn envoyer(&self, commande: &Value) {
        match &self.genre {
            Genre::Local { entree, .. } => {
                if let Ok(mut e) = entree.lock() {
                    let _ = writeln!(e, "{commande}");
                    let _ = e.flush();
                }
            }
            Genre::Distant(d) => d.envoyer(commande),
        }
    }

    /// A process on this machine (not a Jasette server service).
    pub fn local(&self) -> bool {
        matches!(self.genre, Genre::Local { .. })
    }

    /// Everything that arrived since last time.
    pub fn recevoir(&self) -> Vec<Value> {
        match &self.genre {
            Genre::Local { nouvelles, .. } => nouvelles.lock().map(|rx| rx.try_iter().collect()).unwrap_or_default(),
            Genre::Distant(d) => d.recevoir(),
        }
    }
}

impl Pont {
    /// Is the Jasette server reachable right now? `None` for a local bridge.
    pub fn serveur_joignable(&self) -> Option<bool> {
        match &self.genre {
            Genre::Local { .. } => None,
            Genre::Distant(d) => Some(d.joignable()),
        }
    }

    /// The marks received from the Jasette server (nothing for a local bridge).
    pub fn recevoir_marques(&self) -> Vec<NouvelleMarques> {
        match &self.genre {
            Genre::Local { .. } => Vec::new(),
            Genre::Distant(d) => d.recevoir_marques(),
        }
    }

    /// The deadlines frame received from the Jasette server, if a new one came (§10 bis).
    pub fn recevoir_echeances(&self) -> Option<Value> {
        match &self.genre {
            Genre::Local { .. } => None,
            Genre::Distant(d) => d.recevoir_echeances(),
        }
    }

    /// The local copy of a server's custom contact photo (nothing for a local bridge).
    pub fn photo_locale(&self, distant: &str) -> Option<PathBuf> {
        match &self.genre {
            Genre::Local { .. } => None,
            Genre::Distant(d) => d.photo_locale(distant),
        }
    }

    /// Copies a server's contact photo here in the background (like those of
    /// the marks); `photos_nouvelles` tells when it arrived.
    pub fn prendre_photo(&self, distant: &str) {
        if let Genre::Distant(d) = &self.genre {
            d.prendre_photo(distant);
        }
    }

    /// Has a custom contact photo arrived from the server since last time?
    pub fn photos_nouvelles(&self) -> bool {
        match &self.genre {
            Genre::Local { .. } => false,
            Genre::Distant(d) => d.photos_nouvelles(),
        }
    }

    /// Uploads a custom contact photo to the server, on a separate thread;
    /// false for a local bridge (nothing is done).
    pub fn televerser_photo(&self, local: PathBuf, fini: impl FnOnce(Result<String, String>) + Send + 'static) -> bool {
        match &self.genre {
            Genre::Local { .. } => false,
            Genre::Distant(d) => {
                d.televerser_photo(local, fini);
                true
            }
        }
    }

    /// Sends a `marques` frame to the server; false for a local bridge or
    /// a dropped connection.
    pub fn envoyer_marques(&self, trame: &Value) -> bool {
        match &self.genre {
            Genre::Local { .. } => false,
            Genre::Distant(d) => d.envoyer_marques(trame),
        }
    }
}

impl Drop for Pont {
    fn drop(&mut self) {
        // A remote bridge belongs to the server: we only disconnect.
        if let Genre::Local { enfant, .. } = &self.genre {
            self.envoyer(&json!({"cmd": "quit"}));
            if let Ok(mut e) = enfant.lock() {
                let _ = e.wait();
            }
        }
    }
}
