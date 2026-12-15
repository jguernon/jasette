//! Desktop notifications on Linux, over D-Bus (org.freedesktop.Notifications):
//! a click opens the conversation, the buttons react or answer without opening
//! Jasette. Where the desktop offers the « inline-reply » action (KDE, or GNOME
//! with Jasette's extension, gnome/reponse@jasette.net), the answer is written in
//! the notification itself; elsewhere « Répondre » opens a small window
//! (src/reponse.rs).
//!
//! One connection for the whole run: GNOME removes an app's notifications as
//! soon as their sender leaves the bus.

use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use zbus::blocking::{Connection, MessageIterator};
use zbus::zvariant::Value;

use crate::reponse::Invite;

const BUS: &str = "org.freedesktop.Notifications";
const CHEMIN: &str = "/org/freedesktop/Notifications";
const REAGIR: &str = "reagir:";
const REPONDRE: &str = "inline-reply";
const FENETRE: &str = "repondre";

/// What was done on a notification, for the app to carry out.
#[derive(Clone, Debug, PartialEq)]
pub enum Geste {
    Ouvrir(String),
    Reagir { conv: String, msg: String, emoji: String },
    Repondre { conv: String, texte: String },
}

/// A notification to show.
pub struct Bulle {
    pub conv: String,
    pub msg: String,
    pub titre: String,
    pub corps: String,
    pub image: Option<String>,
    /// The reactions the service takes, in order of preference.
    pub reactions: Vec<&'static str>,
    /// None: no answer from this notification.
    pub repondre: Option<Invite>,
}

struct Ouverte {
    conv: String,
    msg: String,
    invite: Option<Invite>,
    jeton: Option<String>,
}

static GESTES: Mutex<Vec<Geste>> = Mutex::new(Vec::new());
static OUVERTES: LazyLock<Mutex<HashMap<u32, Ouverte>>> = LazyLock::new(Default::default);
static CONNEXION: Mutex<Option<Connection>> = Mutex::new(None);

/// The gestures since the last call.
pub fn gestes() -> Vec<Geste> {
    GESTES.lock().map(|mut g| std::mem::take(&mut *g)).unwrap_or_default()
}

fn poser(g: Geste) {
    if let Ok(mut l) = GESTES.lock() {
        l.push(g);
    }
}

/// The session bus, connected at the first notification, with its listener.
fn connexion() -> Option<Connection> {
    let mut c = CONNEXION.lock().ok()?;
    if let Some(c) = c.as_ref() {
        return Some(c.clone());
    }
    let conn = Connection::session().map_err(|e| eprintln!("jasette : notifications : {e}")).ok()?;
    // No sender filter: GNOME's signals come from its notification service,
    // NotificationReplied (the extension) from the shell itself.
    let regle = zbus::MatchRule::builder()
        .msg_type(zbus::message::Type::Signal)
        .interface(BUS)
        .ok()?
        .path(CHEMIN)
        .ok()?
        .build();
    let signaux = MessageIterator::for_match_rule(regle, &conn, Some(64)).ok()?;
    std::thread::spawn(move || {
        for m in signaux.flatten() {
            signal(&m);
        }
        // The bus is gone: the next notification connects again.
        if let Ok(mut c) = CONNEXION.lock() {
            *c = None;
        }
    });
    *c = Some(conn.clone());
    Some(conn)
}

fn signal(m: &zbus::Message) {
    let entete = m.header();
    let Some(membre) = entete.member().map(|x| x.as_str().to_string()) else { return };
    let corps = m.body();
    if membre == "NotificationClosed" {
        if let Ok((id, _)) = corps.deserialize::<(u32, u32)>()
            && let Ok(mut o) = OUVERTES.lock()
        {
            o.remove(&id);
        }
        return;
    }
    let Ok((id, texte)) = corps.deserialize::<(u32, String)>() else { return };
    let Ok(mut ouvertes) = OUVERTES.lock() else { return };
    match membre.as_str() {
        "ActivationToken" => {
            if let Some(o) = ouvertes.get_mut(&id) {
                o.jeton = Some(texte);
            }
        }
        "ActionInvoked" | "NotificationReplied" => {
            // Taken out: GNOME may repeat the signal, the gesture is done once.
            let Some(o) = ouvertes.remove(&id) else { return };
            drop(ouvertes);
            if membre == "ActionInvoked" && texte == FENETRE {
                let Some(invite) = o.invite else { return };
                std::thread::spawn(move || {
                    if let Some(texte) = crate::reponse::demander(&invite, o.jeton.as_deref()) {
                        poser(Geste::Repondre { conv: o.conv, texte });
                    }
                });
            } else if let Some(g) = geste(&membre, &texte, o) {
                poser(g);
            }
            // Some desktops keep the bubble after a gesture.
            std::thread::spawn(move || fermer_ids(&[id]));
        }
        _ => {}
    }
}

fn geste(membre: &str, texte: &str, o: Ouverte) -> Option<Geste> {
    if membre == "NotificationReplied" {
        let texte = texte.trim().to_string();
        return (!texte.is_empty() && o.invite.is_some()).then_some(Geste::Repondre { conv: o.conv, texte });
    }
    if texte == "default" {
        return Some(Geste::Ouvrir(o.conv));
    }
    let emoji = texte.strip_prefix(REAGIR)?.to_string();
    Some(Geste::Reagir { conv: o.conv, msg: o.msg, emoji })
}

/// The actions, as (key, label) pairs one after the other. GNOME shows three
/// buttons at most: two reactions and « Répondre »; three where the answer has
/// its own field.
fn actions(b: &Bulle, champ: bool, anglais: bool) -> Vec<String> {
    let repondre = if anglais { "Reply" } else { "Répondre" };
    let mut l = vec!["default".to_string(), if anglais { "Open" } else { "Ouvrir" }.to_string()];
    for e in b.reactions.iter().take(if champ || b.repondre.is_none() { 3 } else { 2 }) {
        l.extend([format!("{REAGIR}{e}"), e.to_string()]);
    }
    if b.repondre.is_some() {
        l.extend([if champ { REPONDRE } else { FENETRE }.to_string(), repondre.to_string()]);
    }
    l
}

fn echapper(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;")
}

/// Shows a notification (blocks for a few ms: off the UI thread).
pub fn montrer(b: Bulle, bureau: &str, anglais: bool) {
    if let Err(e) = essayer(b, bureau, anglais) {
        eprintln!("jasette : notification : {e}");
    }
}

fn essayer(b: Bulle, bureau: &str, anglais: bool) -> zbus::Result<()> {
    let Some(c) = connexion() else { return Ok(()) };
    let appel = |nom: &str| c.call_method(Some(BUS), CHEMIN, Some(BUS), nom, &());
    let sait: Vec<String> = appel("GetCapabilities").and_then(|m| m.body().deserialize()).unwrap_or_default();
    let sait = |x: &str| sait.iter().any(|s| s == x);
    // Flatpak's bus filter only lets the notification service's own signals
    // through, not the shell's: GNOME's field would answer into the void.
    let gnome = || {
        appel("GetServerInformation")
            .and_then(|m| m.body().deserialize::<(String, String, String, String)>())
            .is_ok_and(|(nom, ..)| nom == "gnome-shell")
    };
    let champ = sait(REPONDRE) && !(std::env::var_os("FLATPAK_ID").is_some() && gnome());
    let actions = if sait("actions") { actions(&b, champ, anglais) } else { Vec::new() };
    let corps = if sait("body-markup") { echapper(&b.corps) } else { b.corps.clone() };
    let icone = b.image.clone().unwrap_or_else(|| "mail-message-new".into());
    let mut indices: HashMap<&str, Value> = HashMap::new();
    // GNOME shows Jasette's logo and name in the header.
    indices.insert("desktop-entry", Value::from(bureau));
    indices.insert("category", Value::from("im.received"));
    if let Some(i) = &b.image {
        indices.insert("image-path", Value::from(i.as_str()));
    }
    if let Some(i) = &b.repondre {
        let indice = if anglais { format!("Reply to {}…", i.nom) } else { format!("Répondre à {}…", i.nom) };
        indices.insert("x-kde-reply-placeholder-text", Value::from(indice));
        indices.insert("x-kde-reply-submit-button-text", Value::from(if anglais { "Send" } else { "Envoyer" }));
    }
    // Held during the call: a signal for this id waits until it is known.
    let Ok(mut ouvertes) = OUVERTES.lock() else { return Ok(()) };
    let id: u32 = c
        .call_method(Some(BUS), CHEMIN, Some(BUS), "Notify", &("Jasette", 0u32, icone, &b.titre, corps, actions, indices, -1i32))?
        .body()
        .deserialize()?;
    ouvertes.insert(id, Ouverte { conv: b.conv, msg: b.msg, invite: b.repondre, jeton: None });
    Ok(())
}

/// Closes the notifications of the conversations read here or elsewhere
/// (and the dock's number with them).
pub fn fermer_si(lue: impl Fn(&str) -> bool) {
    // Never waits on the UI thread: a notification being sent is closed at the next turn.
    let Ok(mut o) = OUVERTES.try_lock() else { return };
    let ids: Vec<u32> = o.iter().filter(|(_, x)| lue(&x.conv)).map(|(id, _)| *id).collect();
    if ids.is_empty() {
        return;
    }
    for id in &ids {
        o.remove(id);
    }
    drop(o);
    std::thread::spawn(move || fermer_ids(&ids));
}

fn fermer_ids(ids: &[u32]) {
    let Some(c) = connexion() else { return };
    for id in ids {
        let _ = c.call_method(Some(BUS), CHEMIN, Some(BUS), "CloseNotification", &(id,));
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    fn bulle(repondre: bool) -> Bulle {
        Bulle {
            conv: "m:1".into(),
            msg: "m:a".into(),
            titre: "Camille".into(),
            corps: "Allo".into(),
            image: None,
            reactions: vec!["❤️", "👍", "😂"],
            repondre: repondre.then(Invite::default),
        }
    }

    fn ouverte() -> Ouverte {
        Ouverte { conv: "m:1".into(), msg: "m:a".into(), invite: Some(Invite::default()), jeton: None }
    }

    #[test]
    fn trois_boutons_au_plus() {
        assert_eq!(actions(&bulle(true), false, false), ["default", "Ouvrir", "reagir:❤️", "❤️", "reagir:👍", "👍", "repondre", "Répondre"]);
        let champ = actions(&bulle(true), true, true);
        assert_eq!(champ.len(), 10);
        assert_eq!(champ[8..], ["inline-reply", "Reply"]);
        let mut sans = bulle(false);
        sans.reactions.clear();
        assert_eq!(actions(&sans, true, false), ["default", "Ouvrir"]);
    }

    #[test]
    fn gestes_compris() {
        assert_eq!(geste("ActionInvoked", "default", ouverte()), Some(Geste::Ouvrir("m:1".into())));
        assert_eq!(
            geste("ActionInvoked", "reagir:❤️", ouverte()),
            Some(Geste::Reagir { conv: "m:1".into(), msg: "m:a".into(), emoji: "❤️".into() })
        );
        assert_eq!(geste("NotificationReplied", " Oui ", ouverte()), Some(Geste::Repondre { conv: "m:1".into(), texte: "Oui".into() }));
        assert_eq!(geste("NotificationReplied", "  ", ouverte()), None);
        assert_eq!(geste("ActionInvoked", "autre", ouverte()), None);
    }

    #[test]
    fn texte_sans_balises() {
        assert_eq!(echapper("a <b> & c"), "a &lt;b&gt; &amp; c");
    }
}
