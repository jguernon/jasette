//! Pasting files and images as attachments, and recognizing copied files.
//!
//! On Linux, gpui reads only text and images from the clipboard: files copied
//! in a file manager (Files, Dolphin, Thunar…) offer `text/uri-list` or
//! `x-special/gnome-copied-files`, which it never reads, and an image that also
//! offers text arrives as that text.
//! - The text those file managers also offer (the paths, or `file://`
//!   addresses) is recognized: [fichiers_du_texte].
//! - On X11, the clipboard is first read with `xclip`: copied files, then an
//!   image. Not on Wayland: `wl-paste` would open a window there (GNOME has no
//!   data-control protocol) and take the focus at each Ctrl+V.

use std::path::PathBuf;

/// What the clipboard holds that goes out as attachments.
pub enum Collage {
    Fichiers(Vec<PathBuf>),
    /// The bytes, the extension, the MIME type.
    Image(Vec<u8>, &'static str, &'static str),
}

/// The images taken, in order of preference: (MIME type, extension).
const IMAGES: [(&str, &str); 4] =
    [("image/png", "png"), ("image/jpeg", "jpg"), ("image/webp", "webp"), ("image/gif", "gif")];

/// The files of a `text/uri-list`, of `x-special/gnome-copied-files` (« copy » or
/// « cut » then the addresses) or of text made only of `file://` addresses or
/// absolute paths (what Files puts as text). None: a line is something else,
/// or a file does not exist (a folder doesn't count).
pub fn fichiers_du_texte(texte: &str) -> Option<Vec<PathBuf>> {
    let mut fichiers = Vec::new();
    for (i, ligne) in texte.lines().map(str::trim).enumerate() {
        if ligne.is_empty() || ligne.starts_with('#') || (i == 0 && (ligne == "copy" || ligne == "cut")) {
            continue;
        }
        let chemin = match ligne.strip_prefix("file://") {
            Some(adresse) => PathBuf::from(decoder(adresse)?),
            None => PathBuf::from(ligne),
        };
        if !chemin.is_absolute() || !chemin.is_file() {
            return None;
        }
        fichiers.push(chemin);
    }
    (!fichiers.is_empty()).then_some(fichiers)
}

/// `%20` → space, etc. (after `file://`: an optional host, then the path).
fn decoder(adresse: &str) -> Option<String> {
    // file://host/path: the host (localhost, the machine's name) is dropped.
    let chemin = &adresse[adresse.find('/')?..];
    let octets = chemin.as_bytes();
    let mut sortie = Vec::with_capacity(octets.len());
    let mut i = 0;
    while i < octets.len() {
        if octets[i] == b'%' && i + 2 < octets.len() {
            let h = std::str::from_utf8(&octets[i + 1..i + 3]).ok()?;
            sortie.push(u8::from_str_radix(h, 16).ok()?);
            i += 3;
        } else {
            sortie.push(octets[i]);
            i += 1;
        }
    }
    String::from_utf8(sortie).ok()
}

/// X11: the clipboard read with xclip. None: Wayland, nothing for attachments
/// (just text), or no xclip: gpui's reading takes over.
#[cfg(target_os = "linux")]
pub fn lire() -> Option<Collage> {
    if std::env::var_os("WAYLAND_DISPLAY").is_some() || std::env::var_os("DISPLAY").is_none() {
        return None;
    }
    let types = executer("xclip", &["-selection", "clipboard", "-t", "TARGETS", "-o"])?;
    let types = String::from_utf8_lossy(&types).to_string();
    let offerts: Vec<&str> = types.lines().map(str::trim).collect();
    let lire_type = |t: &str| executer("xclip", &["-selection", "clipboard", "-t", t, "-o"]);
    for t in ["text/uri-list", "x-special/gnome-copied-files"] {
        if offerts.contains(&t)
            && let Some(octets) = lire_type(t)
            && let Some(f) = fichiers_du_texte(&String::from_utf8_lossy(&octets))
        {
            return Some(Collage::Fichiers(f));
        }
    }
    for (mime, ext) in IMAGES {
        if offerts.contains(&mime)
            && let Some(octets) = lire_type(mime)
            && !octets.is_empty()
        {
            return Some(Collage::Image(octets, ext, mime));
        }
    }
    None
}

/// A command's output, at most 2 s (an application that holds the clipboard
/// and no longer answers must not freeze the window). None: absent, failed, too slow.
#[cfg(target_os = "linux")]
fn executer(commande: &str, args: &[&str]) -> Option<Vec<u8>> {
    use std::io::Read;
    use std::process::{Command, Stdio};
    use std::time::{Duration, Instant};
    let mut enfant = Command::new(commande)
        .args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .ok()?;
    let mut sortie = enfant.stdout.take()?;
    let lecteur = std::thread::spawn(move || {
        let mut v = Vec::new();
        let _ = sortie.read_to_end(&mut v);
        v
    });
    let debut = Instant::now();
    loop {
        match enfant.try_wait() {
            Ok(Some(etat)) => {
                let v = lecteur.join().ok()?;
                return etat.success().then_some(v);
            }
            Ok(None) if debut.elapsed() < Duration::from_secs(2) => std::thread::sleep(Duration::from_millis(5)),
            _ => {
                let _ = enfant.kill();
                let _ = enfant.wait();
                return None;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn adresses_de_fichiers() {
        let dir = std::env::temp_dir().join(format!("jasette-collage-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let a = dir.join("été 1.png");
        std::fs::write(&a, b"x").unwrap();
        let uri = format!("file://{}", dir.display()).replace(' ', "%20") + "/%C3%A9t%C3%A9%201.png";
        assert_eq!(fichiers_du_texte(&uri), Some(vec![a.clone()]));
        assert_eq!(fichiers_du_texte(&format!("copy\n{uri}\n")), Some(vec![a.clone()]));
        assert_eq!(fichiers_du_texte(&format!("{uri}\r\n{uri}")).map(|v| v.len()), Some(2));
        let hote = format!("file://localhost{}", a.display()).replace(' ', "%20").replace('é', "%C3%A9");
        assert_eq!(fichiers_du_texte(&hote), Some(vec![a.clone()]));
        // Files' text: the paths.
        assert_eq!(fichiers_du_texte(&a.display().to_string()), Some(vec![a.clone()]));
        // Ordinary text, a folder, a missing file, a relative path: not files.
        assert_eq!(fichiers_du_texte("allo toi"), None);
        assert_eq!(fichiers_du_texte(&format!("file://{}", dir.display())), None);
        assert_eq!(fichiers_du_texte(&dir.display().to_string()), None);
        assert_eq!(fichiers_du_texte("file:///nulle/part.png"), None);
        assert_eq!(fichiers_du_texte("Cargo.toml"), None);
        assert_eq!(fichiers_du_texte(&format!("{uri}\nallo")), None);
        let _ = std::fs::remove_dir_all(&dir);
    }
}
