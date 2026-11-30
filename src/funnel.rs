//! « Sans Tailscale sur les autres appareils » (moins sécuritaire), Linux
//! and macOS, server mode (Réglages > Serveur Jasette; serveur/PROTOCOLE.md §1).
//! macOS: the server's own `jasette-serveur --funnel etat|ouvrir|fermer`
//! (serveur/funnel.go: Tailscale.app's local API) does the work, through the
//! LaunchAgent's program (macos::commande_serveur).
//!
//! The server machine's own Tailscale forwards one Funnel port to the Jasette
//! server, as raw TCP: `tailscale funnel --bg --proxy-protocol 1 --tcp PORT
//! tcp://127.0.0.1:47800`. The other devices then reach
//! `<machine>.<tailnet>.ts.net:PORT` from anywhere, without Tailscale. TLS is
//! still ended by jasette-serveur (same pinned fingerprint), and pairing and
//! tokens protect it as before; but the port is open to the whole Internet,
//! hence the « Moins sécuritaire » mention, and off by default.
//!
//! Nothing is kept in Jasette's settings: the state is Tailscale's own
//! (`tailscale funnel status --json`), read when the section opens.

use super::*;

use crate::ouverts::tr;

/// What Tailscale says, as far as this option goes.
#[derive(Clone, Debug, Default, PartialEq)]
pub(crate) struct EtatFunnel {
    /// `<machine>.<tailnet>.ts.net`.
    pub nom: String,
    /// The Funnel port that leads to the Jasette server, when the option is on.
    pub port: Option<u16>,
}

impl EtatFunnel {
    /// The address to type on the other devices (443 is their default for `….ts.net`).
    pub(crate) fn adresse(&self) -> Option<String> {
        self.port.map(|p| if p == 443 { self.nom.clone() } else { format!("{}:{p}", self.nom) })
    }
}

/// Funnel only serves these ports when the tailnet says nothing else.
const PORTS_FUNNEL: [u16; 3] = [443, 8443, 10000];

/// `tailscale status --json`: this machine's name and the ports Funnel may
/// use, or why the option can't work.
fn lire_statut(statut: &Value) -> Result<(String, Vec<u16>), String> {
    if statut.get("BackendState").and_then(Value::as_str) != Some("Running") {
        return Err(tr("Tailscale n'est pas connecté sur cette machine.", "Tailscale is not connected on this machine.").into());
    }
    let moi = statut.get("Self").cloned().unwrap_or_default();
    let nom = moi.get("DNSName").and_then(Value::as_str).unwrap_or_default().trim_end_matches('.').to_ascii_lowercase();
    let caps: Vec<&str> = moi.get("CapMap").and_then(Value::as_object).map(|o| o.keys().map(String::as_str).collect()).unwrap_or_default();
    if nom.is_empty() || !caps.iter().any(|k| *k == "funnel" || k.ends_with("/cap/funnel")) {
        return Err(tr(
            "Funnel n'est pas permis pour cette machine : activez HTTPS et Funnel dans la console d'administration Tailscale, puis réessayez.",
            "Funnel is not allowed for this machine: enable HTTPS and Funnel in the Tailscale admin console, then try again.",
        )
        .into());
    }
    let mut ports = Vec::new();
    for k in &caps {
        let Some((_, liste)) = k.split_once("funnel-ports?ports=") else { continue };
        for morceau in liste.split(',') {
            match morceau.split_once('-') {
                // A wide range: only its ends matter here.
                Some((a, b)) => ports.extend([a, b].iter().filter_map(|p| p.trim().parse::<u16>().ok())),
                None => ports.extend(morceau.trim().parse::<u16>().ok()),
            }
        }
    }
    if ports.is_empty() {
        ports.extend(PORTS_FUNNEL);
    }
    Ok((nom, ports))
}

/// Does this TCP forward lead to the Jasette server on this machine?
fn vers_serveur(cible: &str, port_serveur: u16) -> bool {
    let c = cible.trim_start_matches("tcp://");
    [format!("127.0.0.1:{port_serveur}"), format!("localhost:{port_serveur}")].iter().any(|a| a == c)
}

/// `tailscale funnel status --json`: the Funnel port that forwards to the
/// Jasette server, if any.
fn port_actif(serve: &Value, nom: &str, port_serveur: u16) -> Option<u16> {
    let tcp = serve.get("TCP")?.as_object()?;
    tcp.iter().find_map(|(port, h)| {
        let cible = h.get("TCPForward").and_then(Value::as_str)?;
        let ouvert = serve.get("AllowFunnel").and_then(|a| a.get(format!("{nom}:{port}"))).and_then(Value::as_bool) == Some(true);
        (vers_serveur(cible, port_serveur) && ouvert).then(|| port.parse().ok()).flatten()
    })
}

/// A port forwarded to the Jasette server but only inside the tailnet (a
/// half-done setup): reused rather than taking a second port.
fn port_a_nous(serve: &Value, port_serveur: u16) -> Option<u16> {
    serve.get("TCP")?.as_object()?.iter().find_map(|(port, h)| {
        let cible = h.get("TCPForward").and_then(Value::as_str)?;
        vers_serveur(cible, port_serveur).then(|| port.parse().ok()).flatten()
    })
}

/// The first permitted port that Tailscale serves nothing on yet (never
/// taken from another program's `tailscale serve`).
fn port_libre(serve: &Value, permis: &[u16]) -> Option<u16> {
    let pris = |p: u16| serve.get("TCP").and_then(|t| t.get(p.to_string())).is_some();
    permis.iter().copied().find(|p| !pris(*p))
}

/// `tailscale <args>`: its standard output, or its error. Never waits on a
/// question (no terminal; 20 s at most).
fn tailscale(args: &[&str]) -> Result<String, String> {
    use std::io::Read;
    use std::process::{Command, Stdio};
    let mut enfant = Command::new("tailscale")
        .args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|_| tr("Tailscale n'est pas installé sur cette machine.", "Tailscale is not installed on this machine.").to_string())?;
    let debut = Instant::now();
    let statut = loop {
        match enfant.try_wait() {
            Ok(Some(s)) => break s,
            Ok(None) if debut.elapsed() < Duration::from_secs(20) => std::thread::sleep(Duration::from_millis(100)),
            _ => {
                let _ = enfant.kill();
                let _ = enfant.wait();
                return Err(tr("Tailscale ne répond pas.", "Tailscale does not answer.").into());
            }
        }
    };
    let lire = |flux: Option<&mut dyn Read>| {
        let mut s = String::new();
        if let Some(f) = flux {
            let _ = f.read_to_string(&mut s);
        }
        s
    };
    let sortie = lire(enfant.stdout.as_mut().map(|f| f as &mut dyn Read));
    let erreurs = lire(enfant.stderr.as_mut().map(|f| f as &mut dyn Read));
    if statut.success() {
        Ok(sortie)
    } else {
        let texte = format!("{} {}", sortie.trim(), erreurs.trim());
        Err(format!("Tailscale : {}", texte.trim()))
    }
}

fn lire_json(args: &[&str]) -> Result<Value, String> {
    let sortie = tailscale(args)?;
    if sortie.trim().is_empty() {
        return Ok(json!({}));
    }
    serde_json::from_str(&sortie).map_err(|e| format!("Tailscale : {e}"))
}

/// macOS: `jasette-serveur --funnel <action>`, its answer read back
/// (« Adresse à entrer sur les autres appareils : nom[:port] »).
#[cfg(target_os = "macos")]
fn par_le_serveur(action: &str, port_serveur: u16) -> Result<EtatFunnel, String> {
    let sortie = commande_serveur(&["--port", &port_serveur.to_string(), "--funnel", action])?;
    Ok(lire_reponse_serveur(&sortie))
}

/// The answer of `jasette-serveur --funnel`: no address line when it is off.
#[cfg_attr(not(target_os = "macos"), allow(dead_code))]
fn lire_reponse_serveur(sortie: &str) -> EtatFunnel {
    let adresse = sortie.lines().find_map(|l| l.strip_prefix("Adresse à entrer sur les autres appareils :")).map(str::trim).unwrap_or_default();
    if adresse.is_empty() {
        return EtatFunnel::default();
    }
    match adresse.rsplit_once(':').and_then(|(n, p)| Some((n, p.parse::<u16>().ok()?))) {
        Some((nom, port)) => EtatFunnel { nom: nom.to_string(), port: Some(port) },
        None => EtatFunnel { nom: adresse.to_string(), port: Some(443) },
    }
}

/// Where the option stands.
pub(crate) fn etat(port_serveur: u16) -> Result<EtatFunnel, String> {
    #[cfg(target_os = "macos")]
    return par_le_serveur("etat", port_serveur);
    let (nom, _) = lire_statut(&lire_json(&["status", "--json", "--peers=false"])?)?;
    let serve = lire_json(&["funnel", "status", "--json"])?;
    Ok(EtatFunnel { port: port_actif(&serve, &nom, port_serveur), nom })
}

/// Opens a Funnel port to the Jasette server.
pub(crate) fn activer(port_serveur: u16) -> Result<EtatFunnel, String> {
    #[cfg(target_os = "macos")]
    return par_le_serveur("ouvrir", port_serveur);
    let (nom, permis) = lire_statut(&lire_json(&["status", "--json", "--peers=false"])?)?;
    let serve = lire_json(&["funnel", "status", "--json"])?;
    if let Some(port) = port_actif(&serve, &nom, port_serveur) {
        return Ok(EtatFunnel { nom, port: Some(port) });
    }
    let port = port_a_nous(&serve, port_serveur).or_else(|| port_libre(&serve, &permis)).ok_or_else(|| {
        tr(
            "Tous les ports de Funnel (443, 8443, 10000) servent déjà à autre chose sur cette machine (voir : tailscale funnel status).",
            "Every Funnel port (443, 8443, 10000) is already used for something else on this machine (see: tailscale funnel status).",
        )
        .to_string()
    })?;
    tailscale(&["funnel", "--bg", "--yes", "--proxy-protocol=1", &format!("--tcp={port}"), &format!("tcp://127.0.0.1:{port_serveur}")])?;
    let e = etat(port_serveur)?;
    if e.port.is_none() {
        return Err(tr("Tailscale n'a pas ouvert le port.", "Tailscale did not open the port.").into());
    }
    Ok(e)
}

/// The serve configuration without what leads to the Jasette server: its TCP
/// forwards and their « open to the Internet » marks. `None` if nothing is ours.
fn sans_nous(serve: &Value, port_serveur: u16) -> Option<Value> {
    let a_nous: Vec<String> = serve
        .get("TCP")?
        .as_object()?
        .iter()
        .filter(|(_, h)| h.get("TCPForward").and_then(Value::as_str).is_some_and(|c| vers_serveur(c, port_serveur)))
        .map(|(port, _)| port.clone())
        .collect();
    if a_nous.is_empty() {
        return None;
    }
    let mut neuf = serve.clone();
    let objet = neuf.as_object_mut()?;
    for cle in ["TCP", "AllowFunnel"] {
        let vide = objet.get_mut(cle).and_then(Value::as_object_mut).is_some_and(|m| {
            m.retain(|k, _| !a_nous.iter().any(|p| if cle == "TCP" { k == p } else { k.ends_with(&format!(":{p}")) }));
            m.is_empty()
        });
        if vide {
            objet.remove(cle);
        }
    }
    Some(neuf)
}

/// tailscaled's local API (the socket the `tailscale` command talks to):
/// `methode /localapi/v0/serve-config`; the body and the ETag of the answer.
/// HTTP/1.0: one request per connection, an answer that is never chunked.
#[cfg(unix)]
fn api_serve(methode: &str, corps: Option<(&Value, &str)>) -> Result<(String, String), String> {
    use std::io::{Read, Write};
    let muet = || tr("Tailscale ne répond pas.", "Tailscale does not answer.").to_string();
    let mut s = ["/var/run/tailscale/tailscaled.sock", "/run/tailscale/tailscaled.sock"]
        .iter()
        .find_map(|c| std::os::unix::net::UnixStream::connect(c).ok())
        .ok_or_else(muet)?;
    let _ = s.set_read_timeout(Some(Duration::from_secs(10)));
    let _ = s.set_write_timeout(Some(Duration::from_secs(10)));
    let mut requete = format!("{methode} /localapi/v0/serve-config HTTP/1.0\r\nHost: local-tailscaled.sock\r\n");
    let texte = corps.map(|(v, etag)| {
        requete.push_str(&format!("If-Match: {etag}\r\nContent-Type: application/json\r\n"));
        v.to_string()
    });
    requete.push_str(&format!("Content-Length: {}\r\n\r\n{}", texte.as_deref().map_or(0, str::len), texte.as_deref().unwrap_or_default()));
    s.write_all(requete.as_bytes()).map_err(|_| muet())?;
    let mut reponse = String::new();
    s.read_to_string(&mut reponse).map_err(|_| muet())?;
    let (entetes, corps) = reponse.split_once("\r\n\r\n").ok_or_else(muet)?;
    if entetes.split_whitespace().nth(1) != Some("200") {
        return Err(format!("Tailscale : {}", corps.trim().lines().next().unwrap_or(entetes.lines().next().unwrap_or_default())));
    }
    let etag = entetes
        .lines()
        .filter_map(|l| l.split_once(':'))
        .find(|(n, _)| n.eq_ignore_ascii_case("etag"))
        .map(|(_, v)| v.trim().to_string())
        .unwrap_or_default();
    Ok((corps.to_string(), etag))
}

/// Windows: tailscaled has no Unix socket there, and the option is offered
/// on Linux only (the machine that is the server).
#[cfg(not(unix))]
fn api_serve(_methode: &str, _corps: Option<(&Value, &str)>) -> Result<(String, String), String> {
    Err(tr("Tailscale ne répond pas.", "Tailscale does not answer.").into())
}

/// Closes it again: only what leads to the Jasette server, in one write.
/// Through the local API and not `tailscale funnel --tcp=PORT off`, which
/// (1.104) leaves the port marked « open to the Internet » for whatever is
/// served there next. The ETag refuses the write if the configuration
/// changed meanwhile.
pub(crate) fn desactiver(port_serveur: u16) -> Result<EtatFunnel, String> {
    #[cfg(target_os = "macos")]
    return par_le_serveur("fermer", port_serveur);
    let (corps, etag) = api_serve("GET", None)?;
    let serve: Value = if corps.trim().is_empty() { json!({}) } else { serde_json::from_str(&corps).map_err(|e| format!("Tailscale : {e}"))? };
    if let Some(neuf) = sans_nous(&serve, port_serveur) {
        api_serve("POST", Some((&neuf, &etag)))?;
    }
    let e = etat(port_serveur)?;
    if e.port.is_some() {
        return Err(tr("Tailscale n'a pas fermé le port.", "Tailscale did not close the port.").into());
    }
    Ok(e)
}

/// This machine stops being the server: no port stays open to the Internet
/// for it (silently: without Tailscale, or with the option off, nothing to do).
/// (Linux only: on macOS the LaunchAgent's server keeps running for the other
/// devices, and its Funnel with it; `--funnel fermer` closes it.)
pub(crate) fn fermer_avec_le_serveur() {
    if cfg!(target_os = "linux") {
        let _ = desactiver(pont::PORT_PAR_DEFAUT);
    }
}

impl Jasette {
    /// Reads the option's state (section opened, in server mode).
    pub(crate) fn lire_funnel(&mut self, cx: &mut Context<Self>) {
        if !cfg!(any(target_os = "linux", target_os = "macos")) {
            return;
        }
        self.tache_funnel(cx, || etat(pont::PORT_PAR_DEFAUT), false);
    }

    fn basculer_funnel(&mut self, cx: &mut Context<Self>) {
        let ouvert = self.funnel.as_ref().is_some_and(|e| e.port.is_some());
        self.tache_funnel(cx, move || if ouvert { desactiver(pont::PORT_PAR_DEFAUT) } else { activer(pont::PORT_PAR_DEFAUT) }, true);
    }

    fn tache_funnel(&mut self, cx: &mut Context<Self>, travail: impl FnOnce() -> Result<EtatFunnel, String> + Send + 'static, montrer_erreur: bool) {
        if self.funnel_occupe {
            return;
        }
        self.funnel_occupe = true;
        self.funnel_erreur = None;
        cx.spawn(async move |this, cx| {
            let r = cx.background_executor().spawn(async move { travail() }).await;
            let _ = this.update(cx, |this, cx| {
                this.funnel_occupe = false;
                match r {
                    Ok(e) => this.funnel = Some(e),
                    // Just reading: no Tailscale here is not an error to show.
                    Err(e) if montrer_erreur => this.funnel_erreur = Some(e),
                    Err(_) => {}
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// The block under « Jumeler un appareil », in server mode.
    pub(crate) fn funnel_vue(&self, cx: &mut Context<Self>) -> Div {
        let ouvert = self.funnel.as_ref().is_some_and(|e| e.port.is_some());
        let entete = div()
            .pt(px(22.))
            .pb(px(12.))
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .child(div().text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(th().texte).child(tr(
                "Sans Tailscale sur les autres appareils",
                "Without Tailscale on the other devices",
            )))
            .child(
                div()
                    .px(px(8.))
                    .py(px(2.))
                    .rounded(rayon(8.))
                    .bg(alpha(c(AVERTI), 0.14))
                    .text_size(px(11.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(c(AVERTI))
                    .child(tr("Moins sécuritaire", "Less secure")),
            );
        let mut boite = div().flex().flex_col().gap(px(10.)).p(px(16.)).child(div().text_size(px(13.)).text_color(th().texte).child(tr(
            "Vos autres appareils se branchent à ce serveur de partout, sans installer Tailscale (Tailscale Funnel, sur cette machine seulement).",
            "Your other devices reach this server from anywhere, without installing Tailscale (Tailscale Funnel, on this machine only).",
        )))
        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(tr(
            "Le serveur devient alors joignable depuis tout Internet. Le jumelage par code et l'empreinte du certificat le protègent toujours, mais par Tailscale seul, personne d'autre ne peut même l'atteindre. Désactivé par défaut.",
            "The server then becomes reachable from the whole Internet. Pairing by code and the certificate fingerprint still protect it, but through Tailscale alone nobody else can even reach it. Off by default.",
        )));
        if let Some(adresse) = self.funnel.as_ref().and_then(EtatFunnel::adresse) {
            let fait = self.copie.as_deref() == Some(adresse.as_str());
            let v = adresse.clone();
            boite = boite.child(div().text_size(px(13.)).text_color(th().texte).child(tr("Adresse à entrer sur les autres appareils :", "Address to enter on the other devices:"))).child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(div().min_w(px(0.)).text_size(px(15.)).text_color(th().texte_fort).child(adresse))
                    .child(
                        div()
                            .id("copier-funnel")
                            .flex_none()
                            .flex()
                            .items_center()
                            .gap(px(4.))
                            .px(px(8.))
                            .py(px(3.))
                            .rounded(rayon(8.))
                            .cursor_pointer()
                            .hover(|s| s.bg(th().survol))
                            .child(icone(if fait { "check" } else { "copy" }, 14., th().accent))
                            .child(div().text_size(px(12.)).text_color(th().accent).child(if fait { t("Copié") } else { t("Copier") }))
                            .on_click(cx.listener(move |this, _, _, cx| {
                                cx.write_to_clipboard(gpui::ClipboardItem::new_string(v.clone()));
                                this.copie = Some(v.clone());
                                cx.notify();
                            })),
                    ),
            );
        }
        if self.funnel_occupe {
            boite = boite.child(div().text_size(px(13.)).text_color(th().texte_pale).child(t("Un instant…")));
        } else {
            let (libelle, couleur) =
                if ouvert { (tr("Désactiver", "Turn off"), ACCENT) } else { (tr("Activer (moins sécuritaire)", "Turn on (less secure)"), AVERTI) };
            boite = boite.child(bouton_texte("funnel-basculer", libelle, couleur).on_click(cx.listener(|this, _, _, cx| {
                this.basculer_funnel(cx);
                cx.notify();
            })));
        }
        if let Some(e) = &self.funnel_erreur {
            boite = boite.child(div().text_size(px(13.)).text_color(c(DANGER)).child(e.clone()));
        }
        div().flex().flex_col().child(entete).child(groupe().child(boite))
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    fn statut() -> Value {
        json!({"BackendState": "Running", "Self": {"DNSName": "Maison.tail1234.ts.net.", "CapMap": {
            "funnel": null,
            "https://tailscale.com/cap/funnel-ports?ports=443,8443,10000": null,
        }}})
    }

    #[test]
    fn statut_lu() {
        assert_eq!(lire_statut(&statut()), Ok(("maison.tail1234.ts.net".to_string(), vec![443, 8443, 10000])));
        // Not connected, or Funnel not granted: refused with a reason.
        assert!(lire_statut(&json!({"BackendState": "Stopped"})).is_err());
        assert!(lire_statut(&json!({"BackendState": "Running", "Self": {"DNSName": "maison.tail1234.ts.net.", "CapMap": {}}})).is_err());
        // Granted without a port list: Funnel's usual three.
        let sans = json!({"BackendState": "Running", "Self": {"DNSName": "m.t.ts.net.", "CapMap": {"funnel": null}}});
        assert_eq!(lire_statut(&sans).unwrap().1, PORTS_FUNNEL.to_vec());
    }

    #[test]
    fn ports() {
        let nom = "maison.tail1234.ts.net";
        // Another program's `tailscale serve` on 443 and 8443: never touched.
        let autres = json!({"TCP": {"443": {"HTTPS": true}, "8443": {"HTTPS": true}},
            "Web": {"maison.tail1234.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:8642"}}}}});
        assert_eq!(port_actif(&autres, nom, 47800), None);
        assert_eq!(port_a_nous(&autres, 47800), None);
        assert_eq!(port_libre(&autres, &[443, 8443, 10000]), Some(10000));
        assert_eq!(port_libre(&autres, &[443, 8443]), None);
        assert_eq!(port_libre(&json!({}), &[443, 8443, 10000]), Some(443));
        // Ours, open to the Internet.
        let ouvert = json!({"TCP": {"443": {"HTTPS": true}, "10000": {"TCPForward": "127.0.0.1:47800", "ProxyProtocol": 1}},
            "AllowFunnel": {"maison.tail1234.ts.net:10000": true}});
        assert_eq!(port_actif(&ouvert, nom, 47800), Some(10000));
        assert_eq!(port_actif(&ouvert, nom, 47801), None);
        // Ours, but inside the tailnet only: not « on », and reused.
        let interne = json!({"TCP": {"10000": {"TCPForward": "localhost:47800"}}});
        assert_eq!(port_actif(&interne, nom, 47800), None);
        assert_eq!(port_a_nous(&interne, 47800), Some(10000));
    }

    /// The real thing, on this machine's Tailscale (opens a port to the
    /// Internet towards 127.0.0.1:PORT, then closes it):
    /// JASETTE_ESSAI_PORT=47899 cargo test essai_funnel_activer -- --ignored --nocapture
    /// JASETTE_ESSAI_PORT=47899 cargo test essai_funnel_desactiver -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_funnel_activer() {
        let port: u16 = std::env::var("JASETTE_ESSAI_PORT").expect("JASETTE_ESSAI_PORT").parse().unwrap();
        let e = activer(port).expect("activer");
        println!("adresse : {}", e.adresse().expect("ouvert"));
        assert_eq!(etat(port).unwrap(), e);
        // A second time: the same port, nothing more.
        assert_eq!(activer(port).unwrap(), e);
    }

    #[test]
    #[ignore]
    fn essai_funnel_desactiver() {
        let port: u16 = std::env::var("JASETTE_ESSAI_PORT").expect("JASETTE_ESSAI_PORT").parse().unwrap();
        let e = desactiver(port).expect("désactiver");
        assert_eq!(e.port, None);
        assert_eq!(etat(port).unwrap().port, None);
    }

    #[test]
    fn fermeture() {
        // Ours on 10000, someone else's on 443 and 8443 (one of them through Funnel).
        let serve = json!({
            "TCP": {"443": {"HTTPS": true}, "8443": {"HTTPS": true}, "10000": {"TCPForward": "127.0.0.1:47800", "ProxyProtocol": 1}},
            "Web": {"m.t.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:8642"}}}},
            "AllowFunnel": {"m.t.ts.net:10000": true, "m.t.ts.net:8443": true},
        });
        let neuf = sans_nous(&serve, 47800).unwrap();
        assert_eq!(
            neuf,
            json!({
                "TCP": {"443": {"HTTPS": true}, "8443": {"HTTPS": true}},
                "Web": {"m.t.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:8642"}}}},
                "AllowFunnel": {"m.t.ts.net:8443": true},
            })
        );
        // Nothing of ours: nothing to write.
        assert_eq!(sans_nous(&neuf, 47800), None);
        assert_eq!(sans_nous(&json!({}), 47800), None);
        // Only ours: the emptied maps go away.
        let seul = json!({"TCP": {"443": {"TCPForward": "127.0.0.1:47800"}}, "AllowFunnel": {"m.t.ts.net:443": true}});
        assert_eq!(sans_nous(&seul, 47800), Some(json!({})));
    }

    #[test]
    fn reponse_du_serveur() {
        let ouvert = "Sans Tailscale sur les autres appareils : ACTIVÉ (moins sécuritaire : …)\nAdresse à entrer sur les autres appareils : mac.t.ts.net\n";
        assert_eq!(lire_reponse_serveur(ouvert), EtatFunnel { nom: "mac.t.ts.net".into(), port: Some(443) });
        let p = "Adresse à entrer sur les autres appareils : mac.t.ts.net:8443\n";
        assert_eq!(lire_reponse_serveur(p), EtatFunnel { nom: "mac.t.ts.net".into(), port: Some(8443) });
        assert_eq!(lire_reponse_serveur("Sans Tailscale sur les autres appareils : désactivé\n").port, None);
    }

    #[test]
    fn adresse_affichee() {
        let e = |port| EtatFunnel { nom: "maison.tail1234.ts.net".into(), port };
        assert_eq!(e(Some(443)).adresse().as_deref(), Some("maison.tail1234.ts.net"));
        assert_eq!(e(Some(10000)).adresse().as_deref(), Some("maison.tail1234.ts.net:10000"));
        assert_eq!(e(None).adresse(), None);
    }
}
