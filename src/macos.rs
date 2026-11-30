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
//!   - Jasette server: no systemd; « Je suis le serveur Jasette » takes over
//!     the LaunchAgent that already runs jasette-serveur (ca.jasette.serveur,
//!     its own program and data folder) and pairs with it.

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

/// The « Je suis le serveur Jasette » mode (systemd service) doesn't exist on macOS.
pub const SERVEUR_NON_OFFERT: &str = "Aucun serveur Jasette n'est installé sur ce Mac (agent launchd ca.jasette.serveur). Installez-le, ou choisissez « Utiliser mon serveur Jasette » pour vous brancher à un autre serveur.";

/// The LaunchAgent that runs jasette-serveur on this Mac.
const AGENT_SERVEUR: &str = "ca.jasette.serveur";

/// The Jasette server this Mac already runs (LaunchAgent ca.jasette.serveur):
/// its program and its data folder (JASETTE_DATA, if the agent sets one).
/// `plutil` reads the plist (XML or binary) as JSON.
pub fn agent_serveur() -> Option<(PathBuf, Option<String>)> {
    let home = std::env::var_os("HOME").map(PathBuf::from)?;
    let plist = home.join("Library/LaunchAgents").join(format!("{AGENT_SERVEUR}.plist"));
    let out = Command::new("/usr/bin/plutil").args(["-convert", "json", "-o", "-"]).arg(&plist).stderr(Stdio::null()).output().ok()?;
    if !out.status.success() {
        return None;
    }
    let v: serde_json::Value = serde_json::from_slice(&out.stdout).ok()?;
    let programme = v.get("ProgramArguments").and_then(|a| a.get(0)).or_else(|| v.get("Program")).and_then(|p| p.as_str())?;
    let donnees = v.get("EnvironmentVariables").and_then(|e| e.get("JASETTE_DATA")).and_then(|d| d.as_str()).map(str::to_string);
    Some((PathBuf::from(programme), donnees))
}

/// `jasette-serveur <args>` as the agent runs it (same program, same data folder).
pub fn commande_serveur(args: &[&str]) -> Result<std::process::Output, String> {
    let (programme, donnees) = agent_serveur().ok_or(SERVEUR_NON_OFFERT)?;
    let mut c = Command::new(&programme);
    c.args(args).stdin(Stdio::null());
    match donnees {
        Some(d) => c.env("JASETTE_DATA", d),
        // Not the app's own folder (main() set it): the server's default.
        None => c.env_remove("JASETTE_DATA"),
    };
    c.output().map_err(|e| format!("{}: {e}", programme.display()))
}

/// Starts the agent if it isn't running (nothing if it is: it keeps serving).
pub fn demarrer_agent_serveur() {
    let uid = Command::new("/usr/bin/id").arg("-u").output().ok().map(|o| String::from_utf8_lossy(&o.stdout).trim().to_string()).unwrap_or_default();
    if uid.is_empty() {
        return;
    }
    let _ = Command::new("/bin/launchctl")
        .args(["kickstart", &format!("gui/{uid}/{AGENT_SERVEUR}")])
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status();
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
