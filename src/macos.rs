//! What is specific to macOS (compiled for macOS only).
//!
//! The Linux version doesn't depend on it: every call comes from a
//! `#[cfg(target_os = "macos")]` block in main.rs, maj.rs or prive.rs, which replaces
//! the matching Linux tool:
//!   - data: ~/Library/Application Support/Jasette (JASETTE_DATA, which the
//!     bridges receive too), instead of ~/.local/share/jasette;
//!   - links and files: `open` instead of xdg-open;
//!   - notifications: `osascript` (display notification) instead of notify-send;
//!   - voice messages: ffplay/ffmpeg if installed (Homebrew), otherwise afplay;
//!   - start with the computer: a LaunchAgent instead of the XDG launcher;
//!   - login windows: jasette-connexion (WKWebView, macos/connexion)
//!     instead of the Python GTK scripts;
//!   - Jasette server: a LaunchAgent (ca.jasette.serveur) instead of the
//!     systemd user service. « Je suis le serveur Jasette » takes over the
//!     agent if this Mac already has one (installed separately: its own
//!     program and data folder, never rewritten nor removed by the app);
//!     otherwise it writes one for the jasette-serveur inside Jasette.app
//!     (data: the app's folder, services: the defaults and iMessage), loads
//!     it and pairs with it. That agent follows the app (rewritten and
//!     restarted at startup when Jasette.app was updated or moved) and is
//!     removed when server mode is turned off.

use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

/// Jasette's data folder on macOS.
pub fn dossier_donnees() -> PathBuf {
    let home = std::env::var_os("HOME").map(PathBuf::from).unwrap_or_else(|| PathBuf::from("."));
    home.join("Library/Application Support/Jasette")
}

/// At the very start of main(), before any thread: the environment variables
/// that Jasette and its bridges (child processes) will read.
pub fn preparer() {
    // The Go bridges look for their data in JASETTE_DATA (otherwise
    // ~/.local/share/jasette): everyone in the same macOS folder.
    if std::env::var_os("JASETTE_DATA").is_none() {
        let d = dossier_donnees();
        let _ = std::fs::create_dir_all(&d);
        // SAFETY: called at the start of main(), before any thread is created.
        unsafe { std::env::set_var("JASETTE_DATA", &d) };
    }
    // An app launched from Finder only has /usr/bin:/bin:/usr/sbin:/sbin: we
    // add Homebrew's folders (ffmpeg, ffplay, if they're there).
    let chemin = std::env::var("PATH").unwrap_or_default();
    let mut morceaux: Vec<&str> = chemin.split(':').filter(|s| !s.is_empty()).collect();
    for d in ["/opt/homebrew/bin", "/usr/local/bin"] {
        if !morceaux.contains(&d) {
            morceaux.push(d);
        }
    }
    if morceaux.is_empty() {
        morceaux = vec!["/usr/bin", "/bin", "/usr/sbin", "/sbin"];
    }
    // SAFETY: same.
    unsafe { std::env::set_var("PATH", morceaux.join(":")) };
}

/// Is a program in the PATH?
pub fn trouve(nom: &str) -> bool {
    std::env::var_os("PATH").is_some_and(|p| std::env::split_paths(&p).any(|d| d.join(nom).is_file()))
}

/// Opens a URL or a file with the default application.
pub fn ouvrir(cible: &std::ffi::OsStr) {
    let _ = Command::new("/usr/bin/open")
        .arg(cible)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn();
}

/// A quoted AppleScript string.
fn chaine_applescript(s: &str) -> String {
    let mut r = String::with_capacity(s.len() + 2);
    r.push('"');
    for c in s.chars() {
        match c {
            '"' => r.push_str("\\\""),
            '\\' => r.push_str("\\\\"),
            '\n' | '\r' => r.push(' '),
            c if c.is_control() => {}
            c => r.push(c),
        }
    }
    r.push('"');
    r
}

/// A notification (Notification Center). Without a Developer ID signature,
/// macOS attributes it to "Script Editor" and a click doesn't open the conversation.
pub fn notifier(titre: &str, corps: &str) {
    let tronque = |s: &str, n: usize| s.chars().take(n).collect::<String>();
    let script = format!(
        "display notification {} with title {}",
        chaine_applescript(&tronque(corps, 400)),
        chaine_applescript(&tronque(titre, 120))
    );
    let _ = Command::new("/usr/bin/osascript")
        .arg("-e")
        .arg(script)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .and_then(|mut e| e.wait());
}

/// Plays a voice message: ffplay if present (as on Linux), otherwise afplay
/// (no resuming midway, and no Ogg/Opus).
pub fn lecture_vocal(chemin: &Path, depuis: f32) -> std::io::Result<std::process::Child> {
    let mut c = if trouve("ffplay") {
        let mut c = Command::new("ffplay");
        c.args(["-nodisp", "-autoexit", "-loglevel", "quiet", "-ss", &format!("{depuis:.2}")]);
        c
    } else {
        Command::new("/usr/bin/afplay")
    };
    c.arg(chemin).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn()
}

/// Records a voice message (Ogg/Opus, like pw-record on Linux): ffmpeg
/// (Homebrew) through AVFoundation; SIGINT finishes the file cleanly.
pub fn enregistrer_vocal(fichier: &Path) -> Result<std::process::Child, String> {
    if !trouve("ffmpeg") {
        return Err("ffmpeg est nécessaire pour enregistrer un vocal sur macOS (brew install ffmpeg)".into());
    }
    Command::new("ffmpeg")
        .args(["-loglevel", "quiet", "-nostdin", "-f", "avfoundation", "-i", ":0", "-ac", "1", "-ar", "48000", "-c:a", "libopus"])
        .arg(fichier)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|e| e.to_string())
}

/// The login-window program (WKWebView), next to the executable.
pub fn programme_connexion() -> Option<PathBuf> {
    if let Some(p) = std::env::var_os("JASETTE_CONNEXION_MAC") {
        return Some(PathBuf::from(p));
    }
    let exe = std::env::current_exe().ok()?;
    let p = exe.parent()?.join("jasette-connexion");
    p.is_file().then_some(p)
}

/// The command for a login window: jasette-connexion receives the name
/// of the Linux script it replaces (see macos/connexion/main.swift).
pub fn commande_connexion() -> Command {
    Command::new(programme_connexion().unwrap_or_else(|| PathBuf::from("jasette-connexion")))
}

/// The login "script": just its name, which jasette-connexion recognizes.
pub fn script_connexion(nom: &str) -> Option<PathBuf> {
    programme_connexion().map(|_| PathBuf::from(nom))
}

/// The LaunchAgent that opens Jasette with the session.
pub fn fichier_demarrage() -> Option<PathBuf> {
    let home = std::env::var_os("HOME")?;
    Some(PathBuf::from(home).join("Library/LaunchAgents/ca.jasette.Jasette.plist"))
}

/// The Jasette.app folder containing this executable, if any.
fn paquet_app() -> Option<PathBuf> {
    let exe = std::env::current_exe().ok()?;
    exe.ancestors().find(|a| a.extension().is_some_and(|e| e == "app")).map(Path::to_path_buf)
}

fn xml(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&quot;")
}

pub fn regler_demarrage_auto(actif: bool) -> Result<(), String> {
    let fichier = fichier_demarrage().ok_or("Dossier personnel introuvable")?;
    if !actif {
        return match std::fs::remove_file(&fichier) {
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.to_string()),
            _ => Ok(()),
        };
    }
    let arguments: Vec<String> = match paquet_app() {
        Some(app) => vec!["/usr/bin/open".into(), "-a".into(), app.display().to_string()],
        None => vec![std::env::current_exe().map_err(|e| e.to_string())?.display().to_string()],
    };
    let args: String = arguments.iter().map(|a| format!("\t\t<string>{}</string>\n", xml(a))).collect();
    let contenu = format!(
        "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n\
         <!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n\
         <plist version=\"1.0\">\n<dict>\n\
         \t<key>Label</key>\n\t<string>ca.jasette.Jasette</string>\n\
         \t<key>ProgramArguments</key>\n\t<array>\n{args}\t</array>\n\
         \t<key>RunAtLoad</key>\n\t<true/>\n\
         </dict>\n</plist>\n"
    );
    if let Some(d) = fichier.parent() {
        std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
    }
    std::fs::write(&fichier, contenu).map_err(|e| e.to_string())
}

/// This machine's name (Settings > General > About > Name).
pub fn nom_machine() -> String {
    Command::new("/usr/sbin/scutil")
        .args(["--get", "ComputerName"])
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "Jasette".into())
}

/// « Je suis le serveur Jasette » failed: no server could be set up on this Mac.
pub const SERVEUR_NON_OFFERT: &str = "Impossible d'installer le serveur Jasette sur ce Mac (agent launchd ca.jasette.serveur). Choisissez « Utiliser mon serveur Jasette » pour vous brancher à un autre serveur.";

/// The LaunchAgent that runs jasette-serveur on this Mac.
const AGENT_SERVEUR: &str = "ca.jasette.serveur";

/// Marks an agent that Jasette wrote itself (EnvironmentVariables): the app's
/// version code. An agent without it (installed separately) is never rewritten
/// nor removed by the app.
const MARQUE_AGENT: &str = "JASETTE_AGENT_APP";

/// The services of the agent Jasette writes: the server's defaults, and
/// iMessage (only served when named; its bridge waits for Full Disk Access).
const SERVICES_AGENT: &str = "defaut,imessage";

/// A LaunchAgent that runs jasette-serveur, as read from its plist.
#[derive(Debug, Clone, PartialEq)]
pub struct Agent {
    pub programme: PathBuf,
    /// JASETTE_DATA, if the agent sets one.
    pub donnees: Option<String>,
    /// MARQUE_AGENT: written by Jasette (and by which version).
    pub marque: Option<String>,
}

fn fichier_agent_serveur() -> Option<PathBuf> {
    let home = std::env::var_os("HOME").map(PathBuf::from)?;
    Some(home.join("Library/LaunchAgents").join(format!("{AGENT_SERVEUR}.plist")))
}

/// Reads an agent's plist (XML or binary: `plutil` gives it as JSON).
fn lire_agent(plist: &Path) -> Option<Agent> {
    let out = Command::new("/usr/bin/plutil").args(["-convert", "json", "-o", "-"]).arg(plist).stderr(Stdio::null()).output().ok()?;
    if !out.status.success() {
        return None;
    }
    let v: serde_json::Value = serde_json::from_slice(&out.stdout).ok()?;
    let programme = v.get("ProgramArguments").and_then(|a| a.get(0)).or_else(|| v.get("Program")).and_then(|p| p.as_str())?;
    let env = |k: &str| v.get("EnvironmentVariables").and_then(|e| e.get(k)).and_then(|d| d.as_str()).map(str::to_string);
    Some(Agent { programme: PathBuf::from(programme), donnees: env("JASETTE_DATA"), marque: env(MARQUE_AGENT) })
}

/// The Jasette server this Mac runs (LaunchAgent ca.jasette.serveur): its
/// program and data folder; installed separately, or written by Jasette.
pub fn agent_serveur() -> Option<Agent> {
    lire_agent(&fichier_agent_serveur()?)
}

/// `jasette-serveur <args>` as the agent runs it (same program, same data folder).
pub fn commande_serveur(args: &[&str]) -> Result<std::process::Output, String> {
    let agent = agent_serveur().ok_or(SERVEUR_NON_OFFERT)?;
    commande_agent(&agent, args)
}

fn commande_agent(agent: &Agent, args: &[&str]) -> Result<std::process::Output, String> {
    let mut c = Command::new(&agent.programme);
    c.args(args).stdin(Stdio::null());
    match &agent.donnees {
        Some(d) => c.env("JASETTE_DATA", d),
        // Not the app's own folder (main() set it): the server's default.
        None => c.env_remove("JASETTE_DATA"),
    };
    c.output().map_err(|e| format!("{}: {e}", agent.programme.display()))
}

fn uid() -> Option<String> {
    let o = Command::new("/usr/bin/id").arg("-u").stderr(Stdio::null()).output().ok()?;
    let u = String::from_utf8_lossy(&o.stdout).trim().to_string();
    (!u.is_empty() && u.chars().all(|c| c.is_ascii_digit())).then_some(u)
}

/// `launchctl <args>`: Ok, or its message.
fn launchctl(args: &[&str]) -> Result<(), String> {
    let o = Command::new("/bin/launchctl").args(args).stdin(Stdio::null()).output().map_err(|e| format!("launchctl : {e}"))?;
    if o.status.success() {
        Ok(())
    } else {
        Err(format!("launchctl {} : {}{}", args.first().unwrap_or(&""), String::from_utf8_lossy(&o.stdout).trim(), String::from_utf8_lossy(&o.stderr).trim()))
    }
}

/// Starts the agent if it isn't running (nothing if it is: it keeps serving);
/// loads its plist first if launchd doesn't have it.
pub fn demarrer_agent_serveur() {
    let Some(uid) = uid() else { return };
    if launchctl(&["kickstart", &format!("gui/{uid}/{AGENT_SERVEUR}")]).is_err()
        && let Some(plist) = fichier_agent_serveur()
    {
        let _ = launchctl(&["bootstrap", &format!("gui/{uid}"), &plist.to_string_lossy()]);
    }
}

/// The jasette-serveur inside this Jasette.app (next to the executable, like
/// the bridges), if the app sits somewhere stable: not run from the .dmg
/// (/Volumes) nor translocated by Gatekeeper (a random, temporary path).
fn serveur_inclus() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let p = exe.parent().ok_or("exécutable sans dossier")?.join("jasette-serveur");
    if !p.is_file() {
        return Err(format!("{SERVEUR_NON_OFFERT} (jasette-serveur absent de Jasette.app)"));
    }
    let texte = p.to_string_lossy();
    if texte.contains("/AppTranslocation/") || texte.starts_with("/Volumes/") {
        return Err("Glissez d'abord Jasette dans le dossier Applications, ouvrez-le de là, puis choisissez « Je suis le serveur Jasette ».".into());
    }
    Ok(p)
}

/// The plist of the agent Jasette writes: like the Linux systemd service
/// (src/main.rs, installer_serveur): always on, restarted if it stops,
/// umask 077; logs in ~/Library/Logs/Jasette.
fn contenu_agent(label: &str, programme: &Path, donnees: &str, journal: &Path, port: u16, services: &str, marque: &str) -> String {
    let programme = xml(&programme.to_string_lossy());
    let journal = xml(&journal.to_string_lossy());
    let donnees = xml(donnees);
    format!(
        "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n\
         <!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n\
         <!-- Écrit par Jasette (Réglages > Serveur Jasette) ; réécrit quand Jasette.app change. -->\n\
         <plist version=\"1.0\">\n<dict>\n\
         \t<key>Label</key>\n\t<string>{label}</string>\n\
         \t<key>ProgramArguments</key>\n\t<array>\n\
         \t\t<string>{programme}</string>\n\t\t<string>--port</string>\n\t\t<string>{port}</string>\n\
         \t\t<string>--services</string>\n\t\t<string>{services}</string>\n\
         \t</array>\n\
         \t<key>EnvironmentVariables</key>\n\t<dict>\n\
         \t\t<key>JASETTE_DATA</key>\n\t\t<string>{donnees}</string>\n\
         \t\t<key>PATH</key>\n\t\t<string>/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin:/opt/homebrew/bin</string>\n\
         \t\t<key>{MARQUE_AGENT}</key>\n\t\t<string>{marque}</string>\n\
         \t</dict>\n\
         \t<key>WorkingDirectory</key>\n\t<string>{donnees}</string>\n\
         \t<key>RunAtLoad</key>\n\t<true/>\n\
         \t<key>KeepAlive</key>\n\t<true/>\n\
         \t<key>ThrottleInterval</key>\n\t<integer>10</integer>\n\
         \t<key>Umask</key>\n\t<integer>63</integer>\n\
         \t<key>StandardOutPath</key>\n\t<string>{journal}</string>\n\
         \t<key>StandardErrorPath</key>\n\t<string>{journal}</string>\n\
         </dict>\n</plist>\n"
    )
}

/// Writes the agent `label` (plist in `dossier_agents`) and loads it into the
/// user's launchd session. `remplacer`: the agent Jasette wrote is loaded,
/// unload it first (never for an agent installed separately).
fn installer_agent(dossier_agents: &Path, label: &str, programme: &Path, donnees: &str, journal: &Path, port: u16, remplacer: bool) -> Result<PathBuf, String> {
    let uid = uid().ok_or("uid introuvable")?;
    std::fs::create_dir_all(dossier_agents).map_err(|e| e.to_string())?;
    std::fs::create_dir_all(donnees).map_err(|e| e.to_string())?;
    if let Some(d) = journal.parent() {
        std::fs::create_dir_all(d).map_err(|e| e.to_string())?;
    }
    let plist = dossier_agents.join(format!("{label}.plist"));
    let contenu = contenu_agent(label, programme, donnees, journal, port, SERVICES_AGENT, &crate::maj::code_installe().to_string());
    let tmp = plist.with_extension("plist.tmp");
    std::fs::write(&tmp, contenu).map_err(|e| e.to_string())?;
    std::fs::rename(&tmp, &plist).map_err(|e| e.to_string())?;
    if remplacer {
        let _ = launchctl(&["bootout", &format!("gui/{uid}/{label}")]);
    }
    // bootout returns before the process is gone: bootstrap retries a little.
    let mut r = Ok(());
    for _ in 0..20 {
        r = launchctl(&["bootstrap", &format!("gui/{uid}"), &plist.to_string_lossy()]);
        if r.is_ok() {
            break;
        }
        std::thread::sleep(std::time::Duration::from_millis(250));
    }
    r.map(|_| plist)
}

fn journal_serveur() -> Option<PathBuf> {
    let home = std::env::var_os("HOME").map(PathBuf::from)?;
    Some(home.join("Library/Logs/Jasette/serveur.log"))
}

/// « Je suis le serveur Jasette » on a Mac without a server: writes the
/// LaunchAgent ca.jasette.serveur for the jasette-serveur inside Jasette.app,
/// with the app's data folder (as on Linux), and starts it.
pub fn creer_agent_serveur() -> Result<(), String> {
    let programme = serveur_inclus()?;
    let plist = fichier_agent_serveur().ok_or("Dossier personnel introuvable")?;
    let journal = journal_serveur().ok_or("Dossier personnel introuvable")?;
    let donnees = dossier_donnees().to_string_lossy().into_owned();
    installer_agent(plist.parent().ok_or("LaunchAgents")?, AGENT_SERVEUR, &programme, &donnees, &journal, crate::pont::PORT_PAR_DEFAUT, false).map(|_| ())
}

/// Server mode off (like `systemctl --user disable --now` on Linux): the agent
/// Jasette wrote is stopped and removed. One installed separately stays as is.
pub fn arreter_agent_serveur() {
    let (Some(plist), Some(uid)) = (fichier_agent_serveur(), uid()) else { return };
    if lire_agent(&plist).is_none_or(|a| a.marque.is_none()) {
        return;
    }
    let _ = launchctl(&["bootout", &format!("gui/{uid}/{AGENT_SERVEUR}")]);
    let _ = std::fs::remove_file(&plist);
}

/// At startup: the agent Jasette wrote follows the app. If Jasette.app was
/// updated (another version) or moved, the agent is rewritten for this app's
/// jasette-serveur (same data folder) and restarted with it. An agent
/// installed separately is never touched.
pub fn suivre_agent_serveur() {
    let Some(plist) = fichier_agent_serveur() else { return };
    let Some(agent) = lire_agent(&plist) else { return };
    let Some(marque) = &agent.marque else { return };
    let Ok(programme) = serveur_inclus() else { return };
    if *marque == crate::maj::code_installe().to_string() && agent.programme == programme {
        return;
    }
    let (Some(dossier), Some(journal)) = (plist.parent(), journal_serveur()) else { return };
    let donnees = agent.donnees.unwrap_or_else(|| dossier_donnees().to_string_lossy().into_owned());
    if let Err(e) = installer_agent(dossier, AGENT_SERVEUR, &programme, &donnees, &journal, crate::pont::PORT_PAR_DEFAUT, true) {
        eprintln!("jasette : agent du serveur : {e}");
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    fn dossier_essai(nom: &str) -> PathBuf {
        let d = std::env::temp_dir().join(format!("jasette-essai-{nom}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        d
    }

    /// The plist is valid, and reads back as an agent written by Jasette.
    #[test]
    fn plist_agent() {
        let d = dossier_essai("plist");
        let plist = d.join("x.plist");
        let prog = Path::new("/Applications/Jasette & co.app/Contents/MacOS/jasette-serveur");
        std::fs::write(&plist, contenu_agent("ca.jasette.essai", prog, "/Users/a/Library/Application Support/Jasette", &d.join("j.log"), 47800, SERVICES_AGENT, "10596")).unwrap();
        assert!(Command::new("/usr/bin/plutil").arg("-lint").arg(&plist).status().unwrap().success());
        let a = lire_agent(&plist).unwrap();
        assert_eq!(a.programme, prog);
        assert_eq!(a.donnees.as_deref(), Some("/Users/a/Library/Application Support/Jasette"));
        assert_eq!(a.marque.as_deref(), Some("10596"));
        // A separately installed agent (no marker) is not ours.
        let autre = d.join("autre.plist");
        std::fs::write(&autre, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\"><dict><key>Label</key><string>ca.jasette.serveur</string><key>ProgramArguments</key><array><string>/u/bin/jasette-serveur</string></array><key>EnvironmentVariables</key><dict><key>JASETTE_DATA</key><string>/u/data</string></dict></dict></plist>\n").unwrap();
        let a = lire_agent(&autre).unwrap();
        assert_eq!(a.marque, None);
        assert_eq!(a.donnees.as_deref(), Some("/u/data"));
        let _ = std::fs::remove_dir_all(&d);
    }

    /// End to end, with launchd: another label and port, a temporary data
    /// folder; never ca.jasette.serveur. JASETTE_SERVEUR_ESSAI: the
    /// jasette-serveur to run (e.g. the one in the built Jasette.app).
    /// `cargo test --release macos::essais -- --ignored`
    #[test]
    #[ignore]
    fn agent_launchd() {
        let Some(prog) = std::env::var_os("JASETTE_SERVEUR_ESSAI").map(PathBuf::from) else { panic!("JASETTE_SERVEUR_ESSAI") };
        let label = "ca.jasette.serveur-essai";
        let port = 47899;
        let d = dossier_essai("launchd");
        let donnees = d.join("donnees");
        let r = (|| -> Result<(), String> {
            let plist = installer_agent(&d.join("agents"), label, &prog, &donnees.to_string_lossy(), &d.join("logs/serveur.log"), port, false)?;
            let agent = lire_agent(&plist).ok_or("plist illisible")?;
            let mut pret = false;
            for _ in 0..40 {
                if std::net::TcpStream::connect(("127.0.0.1", port)).is_ok() {
                    pret = true;
                    break;
                }
                std::thread::sleep(std::time::Duration::from_millis(250));
            }
            if !pret {
                return Err(format!("pas de réponse sur {port} : {}", std::fs::read_to_string(d.join("logs/serveur.log")).unwrap_or_default()));
            }
            let e = commande_agent(&agent, &["--empreinte"])?;
            let empreinte = String::from_utf8_lossy(&e.stdout).trim().to_string();
            if !e.status.success() || empreinte.len() < 32 {
                return Err(format!("--empreinte : {empreinte}"));
            }
            if !donnees.join("serveur").is_dir() {
                return Err("dossier serveur absent des données".into());
            }
            eprintln!("agent {label} : port {port}, empreinte {empreinte}");
            eprintln!("journal :\n{}", std::fs::read_to_string(d.join("logs/serveur.log")).unwrap_or_default());
            Ok(())
        })();
        let _ = launchctl(&["bootout", &format!("gui/{}/{label}", uid().unwrap_or_default())]);
        let _ = std::fs::remove_dir_all(&d);
        r.unwrap();
    }
}

gpui::actions!(jasette_macos, [Quitter, Masquer, MasquerAutres]);

/// The app menu (macOS menu bar) and ⌘Q, ⌘H; Jasette
/// quits with its last window, as on Linux.
pub fn installer_menus(cx: &mut gpui::App) {
    use gpui::{KeyBinding, Menu, MenuItem};
    cx.on_action(|_: &Quitter, cx| cx.quit());
    cx.on_action(|_: &Masquer, cx| cx.hide());
    cx.on_action(|_: &MasquerAutres, cx| cx.hide_other_apps());
    cx.bind_keys([
        KeyBinding::new("cmd-q", Quitter, None),
        KeyBinding::new("cmd-h", Masquer, None),
        KeyBinding::new("cmd-alt-h", MasquerAutres, None),
    ]);
    cx.set_menus(vec![Menu::new("Jasette").items([
        MenuItem::action("Masquer Jasette", Masquer),
        MenuItem::action("Masquer les autres", MasquerAutres),
        MenuItem::separator(),
        MenuItem::action("Quitter Jasette", Quitter),
    ])]);
    cx.on_window_closed(|cx, _| {
        if cx.windows().is_empty() {
            cx.quit();
        }
    })
    .detach();
}
