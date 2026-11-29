//! « Ouvrir avec l'ordinateur » inside the Flatpak sandbox: the XDG Background
//! portal (org.freedesktop.portal.Background.RequestBackground) writes the
//! autostart launcher on the host, since the sandbox can't reach
//! ~/.config/autostart. Outside Flatpak, Jasette writes that file itself.

use std::collections::HashMap;
use std::time::Duration;
use zbus::zvariant::{OwnedValue, Value};

const BUS: &str = "org.freedesktop.portal.Desktop";
const CHEMIN: &str = "/org/freedesktop/portal/desktop";

/// Asks the portal to start (or no longer start) Jasette at login.
/// Blocks until the portal answers (it may show a dialog), at most 2 minutes.
/// Ok(true): autostart is now what was asked.
pub fn demander_demarrage(actif: bool) -> Result<bool, String> {
    let conn = zbus::blocking::Connection::session().map_err(|e| e.to_string())?;
    // The Request object's path is predictable (sender + token): subscribe
    // to its Response before calling, so the answer can't be missed.
    let expediteur = conn.unique_name().ok_or("D-Bus : nom unique absent")?.trim_start_matches(':').replace('.', "_");
    let jeton = format!(
        "jasette_{}_{}",
        std::process::id(),
        std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis()).unwrap_or(0)
    );
    let requete = format!("{CHEMIN}/request/{expediteur}/{jeton}");
    let proxy = zbus::blocking::Proxy::new(&conn, BUS, requete.as_str(), "org.freedesktop.portal.Request").map_err(|e| e.to_string())?;
    let mut reponses = proxy.receive_signal("Response").map_err(|e| e.to_string())?;

    let mut options: HashMap<&str, Value> = HashMap::new();
    options.insert("handle_token", Value::from(jeton.as_str()));
    options.insert("reason", Value::from("Jasette s'ouvre à l'ouverture de session pour recevoir vos messages."));
    options.insert("autostart", Value::from(actif));
    options.insert("commandline", Value::from(vec!["jasette"]));
    options.insert("dbus-activatable", Value::from(false));
    conn.call_method(Some(BUS), CHEMIN, Some("org.freedesktop.portal.Background"), "RequestBackground", &("", options))
        .map_err(|e| format!("Portail Background : {e}"))?;

    // The blocking iterator has no timeout: wait for it in a helper thread.
    let (tx, rx) = std::sync::mpsc::channel();
    std::thread::spawn(move || {
        let _ = tx.send(reponses.next());
    });
    let msg = match rx.recv_timeout(Duration::from_secs(120)) {
        Ok(Some(m)) => m,
        _ => return Err("Le portail Background n'a pas répondu".into()),
    };
    let (code, resultats): (u32, HashMap<String, OwnedValue>) = msg.body().deserialize().map_err(|e| e.to_string())?;
    if code != 0 {
        return Ok(false);
    }
    let autostart = resultats.get("autostart").and_then(|v| bool::try_from(v).ok()).unwrap_or(actif);
    Ok(autostart == actif)
}
