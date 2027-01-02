//! The Jasette server client (`jasette-serveur`, see `serveur/PROTOCOLE.md`).
//!
//! A single TLS connection per server, shared between the services: each
//! [`PontDistant`] (one per service) reads its share of the stream. The
//! certificate fingerprint is pinned at pairing; the connection reconnects by itself.
//! During an outage, the interface receives `{"ev":"state","state":"reconnecting"}`
//! (or `connecting` if the server has never answered).
//!
//! The file paths in events (avatars, downloaded photos)
//! are the server's: we download these files into a local cache and
//! rewrite the paths before passing the event to the interface. For
//! `send_media`, the local file is first uploaded to the server.

use std::collections::{BTreeMap, HashMap};
use std::fmt;
use std::fs;
use std::io::{self, Read, Write};
use std::net::{Shutdown, SocketAddr, TcpStream, ToSocketAddrs};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, channel};
use std::sync::{Arc, Mutex, MutexGuard, Weak};
use std::time::{Duration, Instant};

use base64::Engine;
use base64::engine::general_purpose::STANDARD as B64;
use ring::rand::{SecureRandom, SystemRandom};
use ring::{digest, hmac};
use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, verify_tls12_signature, verify_tls13_signature};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{ClientConfig, ClientConnection, DigitallySignedStruct, SignatureScheme};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

/// The server port when the address doesn't give one.
#[allow(dead_code)] // API for the interface (« serveur Jasette » settings)
pub const PORT_PAR_DEFAUT: u16 = 47800;

const VERSION_PROTOCOLE: &str = "jasette/1";
const LIGNE_MAX: usize = 8 << 20;
const MORCEAU_DEPOT: usize = 256 << 10;
/// The server sends a ping every 25 s: with nothing for 90 s, it is lost.
const SILENCE_MAX: Duration = Duration::from_secs(90);
/// A file already checked is not requested again before this delay.
const FRAICHEUR: Duration = Duration::from_secs(600);
/// Event keys whose value may be a server file path.
const CLES_CHEMINS: &[&str] = &["path", "avatar", "photo", "image", "thumb", "fichier"];

/// What the interface keeps in its settings for a paired server.
#[derive(Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ConfigServeur {
    /// « hôte:port » (host:port; or « hôte », port 47800).
    pub adresse: String,
    /// SHA-256 of the server certificate, lowercase hex (pinned).
    pub empreinte: String,
    /// This device's token: secret, keep it like a password.
    pub jeton: String,
    /// The name under which the server knows this device.
    pub nom_appareil: String,
}

impl fmt::Debug for ConfigServeur {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("ConfigServeur")
            .field("adresse", &self.adresse)
            .field("empreinte", &self.empreinte)
            .field("jeton", &"…")
            .field("nom_appareil", &self.nom_appareil)
            .finish()
    }
}

/// The result of [`verifier_serveur`]: to show before pairing.
#[allow(dead_code)] // API for the interface (« serveur Jasette » settings)
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Verification {
    /// The fingerprint of the certificate seen, to pass as is to [`jumeler`].
    pub empreinte: String,
    /// 6 digits: must match those shown by `jasette-serveur --jumeler`.
    pub code_verification: String,
}

// ---------------------------------------------------------------------------
// Pairing
// ---------------------------------------------------------------------------

/// Pairing step 1: connect to the server without sending it anything
/// secret, and compute the verification code from the entered code and
/// the fingerprint seen. The interface shows it; the user confirms it is
/// identical to the server's (otherwise: someone is in the middle).
#[allow(dead_code)] // API for the interface (« serveur Jasette » settings)
pub fn verifier_serveur(adresse: &str, code: &str) -> Result<Verification, String> {
    let code = normaliser_code(code)?;
    let accueil = accueillir(adresse, None).map_err(|e| e.to_string())?;
    accueil.canal.fermer();
    Ok(Verification { code_verification: code_verification(&code, &accueil.empreinte), empreinte: accueil.empreinte })
}

/// Step 2: pair this device, requiring the certificate with fingerprint
/// `empreinte` (the one from [`verifier_serveur`], confirmed by the user).
/// Returns what's needed to connect afterwards ([`super::Pont::distant`]).
#[allow(dead_code)] // API for the interface (« serveur Jasette » settings)
pub fn jumeler(adresse: &str, code: &str, nom_appareil: &str, empreinte: &str) -> Result<ConfigServeur, String> {
    let code = normaliser_code(code)?;
    let empreinte = empreinte.trim().to_ascii_lowercase();
    let mut a = accueillir(adresse, Some(&empreinte)).map_err(|e| e.to_string())?;
    let nonce_client = B64.encode(aleatoire::<32>());
    let preuve = preuve(&code, "client", &a.empreinte, &a.nonce, &nonce_client);
    a.canal
        .ecrire_ligne(&json!({"jumeler": {"nom": nom_appareil, "nonce": nonce_client, "preuve": hex(&preuve)}}).to_string())
        .map_err(|e| format!("serveur : {e}"))?;
    let reponse = a.lecteur.ligne_json().map_err(|e| format!("serveur : {e}"));
    a.canal.fermer();
    let reponse = reponse?;
    if let Some(texte) = erreur_de(&reponse) {
        return Err(texte);
    }
    let j = reponse.get("jumele").ok_or("réponse inattendue du serveur")?;
    let jeton = j.get("jeton").and_then(Value::as_str).ok_or("pas de jeton")?;
    let nom = j.get("nom").and_then(Value::as_str).unwrap_or(nom_appareil);
    // The server in turn proves it knew the code.
    let attendue = preuve_hmac(&code, "serveur", &a.empreinte, &a.nonce, &nonce_client);
    let recue = j.get("preuve").and_then(Value::as_str).map(de_hex).unwrap_or_default();
    if hmac::verify(&attendue.0, &attendue.1, &recue).is_err() {
        return Err("le serveur n'a pas prouvé qu'il connaissait le code".into());
    }
    Ok(ConfigServeur {
        adresse: adresse.trim().to_string(),
        empreinte: a.empreinte,
        jeton: jeton.to_string(),
        nom_appareil: nom.to_string(),
    })
}

fn normaliser_code(code: &str) -> Result<String, String> {
    let chiffres: String = code.chars().filter(char::is_ascii_digit).collect();
    if chiffres.len() != 6 {
        return Err("le code de jumelage a 6 chiffres".into());
    }
    Ok(chiffres)
}

/// 6 digits: SHA-256("jasette/1/verification|<code>|<empreinte>"), first 4
/// bytes big-endian, modulo 1,000,000.
#[allow(dead_code)] // API for the interface (« serveur Jasette » settings)
pub fn code_verification(code: &str, empreinte: &str) -> String {
    let s = digest::digest(&digest::SHA256, format!("{VERSION_PROTOCOLE}/verification|{code}|{empreinte}").as_bytes());
    let n = u32::from_be_bytes([s.as_ref()[0], s.as_ref()[1], s.as_ref()[2], s.as_ref()[3]]);
    format!("{:06}", n % 1_000_000)
}

fn preuve_hmac(code: &str, role: &str, empreinte: &str, ns: &str, nc: &str) -> (hmac::Key, Vec<u8>) {
    let cle = hmac::Key::new(hmac::HMAC_SHA256, code.as_bytes());
    (cle, format!("{VERSION_PROTOCOLE}/{role}|{empreinte}|{ns}|{nc}").into_bytes())
}

fn preuve(code: &str, role: &str, empreinte: &str, ns: &str, nc: &str) -> Vec<u8> {
    let (cle, msg) = preuve_hmac(code, role, empreinte, ns, nc);
    hmac::sign(&cle, &msg).as_ref().to_vec()
}

// ---------------------------------------------------------------------------
// TLS: fingerprint pinning
// ---------------------------------------------------------------------------

#[derive(Debug)]
struct Epinglage {
    attendue: Option<String>,
    vue: Mutex<Option<String>>,
    fournisseur: Arc<CryptoProvider>,
}

impl ServerCertVerifier for Epinglage {
    fn verify_server_cert(
        &self,
        certificat: &CertificateDer<'_>,
        _intermediaires: &[CertificateDer<'_>],
        _nom: &ServerName<'_>,
        _ocsp: &[u8],
        _maintenant: UnixTime,
    ) -> Result<ServerCertVerified, rustls::Error> {
        let vue = hex(digest::digest(&digest::SHA256, certificat.as_ref()).as_ref());
        if let Ok(mut v) = self.vue.lock() {
            *v = Some(vue.clone());
        }
        match &self.attendue {
            Some(a) if *a != vue => Err(rustls::Error::General("empreinte du serveur inattendue".into())),
            _ => Ok(ServerCertVerified::assertion()),
        }
    }

    fn verify_tls12_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        verify_tls12_signature(message, cert, dss, &self.fournisseur.signature_verification_algorithms)
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        verify_tls13_signature(message, cert, dss, &self.fournisseur.signature_verification_algorithms)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.fournisseur.signature_verification_algorithms.supported_schemes()
    }
}

#[derive(Debug)]
enum ErreurLien {
    /// The server presents a certificate other than the pinned one.
    Empreinte(String),
    /// The server refuses (token revoked, wrong code…).
    Refus(String),
    Reseau(String),
}

impl fmt::Display for ErreurLien {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Empreinte(vue) => write!(
                f,
                "le certificat du serveur a changé (empreinte {vue}) : connexion refusée. \
                 Si le serveur a été réinstallé, jumelez de nouveau."
            ),
            Self::Refus(texte) => write!(f, "{texte}"),
            Self::Reseau(texte) => write!(f, "serveur injoignable : {texte}"),
        }
    }
}

/// The host of an address when it is a DNS name (not an IP): lower case, no
/// final dot. Sent as the TLS server name: a server reached without Tailscale
/// (Tailscale Funnel, « moins sécuritaire ») is routed by that name. The
/// pinning by fingerprint does not change, the name is never verified.
fn nom_dns(adresse: &str) -> Option<String> {
    let a = adresse.trim();
    if a.parse::<SocketAddr>().is_ok() {
        return None;
    }
    let h = match a.rsplit_once(':') {
        Some((h, p)) if !h.contains(':') && p.parse::<u16>().is_ok() => h,
        Some(_) => return None,
        None => a,
    };
    let h = h.trim_end_matches('.').to_ascii_lowercase();
    if h.is_empty() || h.parse::<std::net::IpAddr>().is_ok() {
        return None;
    }
    Some(h)
}

/// The ports Tailscale Funnel can serve: where a server opened « sans
/// Tailscale » may be, after the usual 47800.
const PORTS_FUNNEL: [u16; 3] = [443, 8443, 10000];

/// The addresses to try, in order. An address with a port, an IP or a name
/// outside Tailscale: itself only. A `….ts.net` name without a port: 47800
/// (through Tailscale), then Funnel's ports (without Tailscale on this
/// device, « moins sécuritaire »), so that the same address works both ways;
/// the port that answered last time goes first. Only a Jasette server is
/// accepted there, and once paired only the one with the pinned fingerprint.
fn candidates(adresse: &str) -> Vec<String> {
    let a = adresse.trim();
    let sans_port = !a.contains(':');
    match nom_dns(a) {
        Some(h) if sans_port && h.ends_with(".ts.net") => {
            let mut ports = vec![PORT_PAR_DEFAUT];
            ports.extend(PORTS_FUNNEL);
            if let Some(p) = verrou(&DERNIER_PORT).get(&h).copied()
                && let Some(i) = ports.iter().position(|x| *x == p)
            {
                ports.remove(i);
                ports.insert(0, p);
            }
            ports.into_iter().map(|p| format!("{h}:{p}")).collect()
        }
        _ => vec![a.to_string()],
    }
}

/// The port that answered last, per `….ts.net` name (this run only).
static DERNIER_PORT: std::sync::LazyLock<Mutex<HashMap<String, u16>>> = std::sync::LazyLock::new(|| Mutex::new(HashMap::new()));

/// Splits « hôte:port » (host:port); without a port, 47800.
fn adresses(adresse: &str) -> Result<Vec<SocketAddr>, String> {
    let a = adresse.trim();
    if let Ok(s) = a.parse::<SocketAddr>() {
        return Ok(vec![s]);
    }
    let avec_port = match a.rsplit_once(':') {
        Some((h, p)) if !h.contains(':') || h.ends_with(']') => {
            if p.parse::<u16>().is_ok() {
                a.to_string()
            } else {
                return Err(format!("port invalide : {p}"));
            }
        }
        Some(_) => format!("[{a}]:{PORT_PAR_DEFAUT}"), // IPv6 without brackets
        None => format!("{a}:{PORT_PAR_DEFAUT}"),
    };
    avec_port.to_socket_addrs().map(Iterator::collect).map_err(|e| format!("{a} : {e}"))
}

/// The write half of a TLS connection (shared), plus a way to cut it.
struct Canal {
    conn: Mutex<ClientConnection>,
    sock: Mutex<TcpStream>,
    coupe: TcpStream,
}

fn verrou<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

impl Canal {
    fn ecrire_ligne(&self, ligne: &str) -> io::Result<()> {
        let mut c = verrou(&self.conn);
        let mut s = verrou(&self.sock);
        let mut donnees = Vec::with_capacity(ligne.len() + 1);
        donnees.extend_from_slice(ligne.as_bytes());
        donnees.push(b'\n');
        let mut reste = &donnees[..];
        while !reste.is_empty() {
            let n = c.writer().write(reste)?;
            reste = &reste[n..];
            let mut vide = true;
            while c.wants_write() {
                vide = false;
                c.write_tls(&mut *s)?;
            }
            if n == 0 && vide {
                return Err(io::Error::new(io::ErrorKind::WriteZero, "tampon TLS plein"));
            }
        }
        s.flush()
    }

    fn fermer(&self) {
        let _ = self.coupe.shutdown(Shutdown::Both);
    }
}

/// The read half: only one thread uses it.
struct Lecteur {
    canal: Arc<Canal>,
    sock: TcpStream,
    tampon: Vec<u8>,
    ferme: bool,
}

impl Lecteur {
    /// Moves the already-decrypted text into the buffer.
    fn vider(&mut self, c: &mut ClientConnection) -> io::Result<()> {
        let mut morceau = [0u8; 16 << 10];
        loop {
            match c.reader().read(&mut morceau) {
                Ok(0) => {
                    self.ferme = true;
                    return Ok(());
                }
                Ok(n) => self.tampon.extend_from_slice(&morceau[..n]),
                Err(e) if e.kind() == io::ErrorKind::WouldBlock => return Ok(()),
                Err(e) => return Err(e),
            }
        }
    }

    fn ligne(&mut self) -> io::Result<Vec<u8>> {
        loop {
            if let Some(pos) = self.tampon.iter().position(|&b| b == b'\n') {
                let mut l: Vec<u8> = self.tampon.drain(..=pos).collect();
                l.pop();
                return Ok(l);
            }
            if self.ferme {
                return Err(io::Error::new(io::ErrorKind::UnexpectedEof, "connexion fermée"));
            }
            if self.tampon.len() > LIGNE_MAX {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "trame trop longue"));
            }
            let mut brut = [0u8; 64 << 10];
            let n = self.sock.read(&mut brut)?;
            if n == 0 {
                return Err(io::Error::new(io::ErrorKind::UnexpectedEof, "connexion fermée"));
            }
            let canal = self.canal.clone();
            let mut c = verrou(&canal.conn);
            let mut tranche = &brut[..n];
            while !tranche.is_empty() {
                c.read_tls(&mut tranche)?;
                c.process_new_packets().map_err(io::Error::other)?;
                self.vider(&mut c)?;
            }
            if c.wants_write() {
                let mut s = verrou(&canal.sock);
                while c.wants_write() {
                    c.write_tls(&mut *s)?;
                }
            }
        }
    }

    fn ligne_json(&mut self) -> io::Result<Value> {
        let l = self.ligne()?;
        serde_json::from_slice(&l).map_err(|e| io::Error::new(io::ErrorKind::InvalidData, e))
    }
}

struct Accueil {
    canal: Arc<Canal>,
    lecteur: Lecteur,
    empreinte: String,
    /// The server's nonce (base64), for the pairing proofs.
    nonce: String,
}

/// TCP + TLS connection (pinned if `attendue`), then reading the server's
/// greeting.
fn accueillir(adresse: &str, attendue: Option<&str>) -> Result<Accueil, ErreurLien> {
    let essais = candidates(adresse);
    let plusieurs = essais.len() > 1;
    let mut premiere = None;
    for essai in &essais {
        match accueillir_a(essai, attendue, plusieurs) {
            Ok(a) => {
                if plusieurs
                    && let (Some(h), Some(p)) = (nom_dns(essai), essai.rsplit_once(':').and_then(|(_, p)| p.parse().ok()))
                {
                    verrou(&DERNIER_PORT).insert(h, p);
                }
                return Ok(a);
            }
            // The first error is the one shown: the usual port's. Another
            // program on a Funnel port (wrong certificate, no greeting) is
            // not this server having changed.
            Err(e) => premiere = premiere.or(Some(e)),
        }
    }
    Err(premiere.unwrap_or(ErreurLien::Reseau("adresse vide".into())))
}

/// One address (with its port). `court`: one of several candidates, so
/// shorter waits (a closed port must not hold the others back).
fn accueillir_a(adresse: &str, attendue: Option<&str>, court: bool) -> Result<Accueil, ErreurLien> {
    let mut sock = None;
    let mut derniere = String::from("adresse vide");
    for a in adresses(adresse).map_err(ErreurLien::Reseau)? {
        match TcpStream::connect_timeout(&a, Duration::from_secs(if court { 4 } else { 10 })) {
            Ok(s) => {
                sock = Some(s);
                break;
            }
            Err(e) => derniere = e.to_string(),
        }
    }
    let mut sock = sock.ok_or(ErreurLien::Reseau(derniere))?;
    let reseau = |e: io::Error| ErreurLien::Reseau(e.to_string());
    let _ = sock.set_nodelay(true);
    // The greeting comes at once from a Jasette server; the usual waits come back after it.
    sock.set_read_timeout(Some(Duration::from_secs(if court { 6 } else { 20 }))).map_err(reseau)?;
    sock.set_write_timeout(Some(Duration::from_secs(30))).map_err(reseau)?;

    let fournisseur = Arc::new(rustls::crypto::ring::default_provider());
    let verif = Arc::new(Epinglage {
        attendue: attendue.map(str::to_string),
        vue: Mutex::new(None),
        fournisseur: fournisseur.clone(),
    });
    let config = ClientConfig::builder_with_provider(fournisseur)
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| ErreurLien::Reseau(e.to_string()))?
        .dangerous()
        .with_custom_certificate_verifier(verif.clone())
        .with_no_client_auth();
    let nom = nom_dns(adresse)
        .and_then(|h| ServerName::try_from(h).ok())
        .map_or_else(|| ServerName::try_from("jasette-serveur"), Ok)
        .map_err(|e| ErreurLien::Reseau(e.to_string()))?;
    let mut conn = ClientConnection::new(Arc::new(config), nom).map_err(|e| ErreurLien::Reseau(e.to_string()))?;
    while conn.is_handshaking() {
        if let Err(e) = conn.complete_io(&mut sock) {
            let vue = verrou(&verif.vue).clone();
            return Err(match (vue, attendue) {
                (Some(v), Some(a)) if v != a => ErreurLien::Empreinte(v),
                _ => ErreurLien::Reseau(e.to_string()),
            });
        }
    }
    let empreinte = verrou(&verif.vue).clone().ok_or(ErreurLien::Reseau("pas de certificat".into()))?;
    let lecture = sock.try_clone().map_err(reseau)?;
    let coupe = sock.try_clone().map_err(reseau)?;
    let canal = Arc::new(Canal { conn: Mutex::new(conn), sock: Mutex::new(sock), coupe });
    let mut lecteur = Lecteur { canal: canal.clone(), sock: lecture, tampon: Vec::new(), ferme: false };
    {
        let mut c = verrou(&canal.conn);
        lecteur.vider(&mut c).map_err(reseau)?;
    }
    let bonjour = lecteur.ligne_json().map_err(reseau)?;
    if bonjour.get("jasette").and_then(Value::as_str) != Some("serveur") {
        canal.fermer();
        return Err(ErreurLien::Reseau("ce n'est pas un serveur Jasette".into()));
    }
    let nonce = bonjour.get("nonce").and_then(Value::as_str).unwrap_or_default().to_string();
    if court {
        let _ = verrou(&canal.sock).set_read_timeout(Some(Duration::from_secs(20)));
        let _ = lecteur.sock.set_read_timeout(Some(Duration::from_secs(20)));
    }
    Ok(Accueil { canal, lecteur, empreinte, nonce })
}

fn erreur_de(v: &Value) -> Option<String> {
    let code = v.get("erreur")?.as_str().unwrap_or("erreur");
    Some(v.get("texte").and_then(Value::as_str).unwrap_or(code).to_string())
}

// ---------------------------------------------------------------------------
// The shared connection
// ---------------------------------------------------------------------------

struct Connexion {
    config: ConfigServeur,
    /// The main server (the one that keeps the marks). An extra server
    /// (« Autres serveurs », a server per service) only serves its
    /// services: its marks are ignored and never sent to it.
    principal: bool,
    /// The services the server offers (its last `auth` reply), and the
    /// last connection error: for the settings' state badge.
    services: Mutex<Option<Vec<String>>>,
    erreur: Mutex<Option<String>>,
    cache: PathBuf,
    abonnes: Mutex<HashMap<String, Sender<Value>>>,
    /// The current connection (None during an outage), and the commands
    /// set aside in the meantime: under the same lock.
    lien: Mutex<(Option<Arc<Canal>>, Vec<String>)>,
    /// Expected replies (files, uploads), by request id.
    attentes: Mutex<HashMap<u64, Sender<Value>>>,
    prochain: AtomicU64,
    arret: AtomicBool,
    deja_connecte: AtomicBool,
    vus: Mutex<HashMap<String, (PathBuf, Instant)>>,
    /// The `marques` frames received (and the outages), in order, waiting
    /// for the interface to take them.
    marques: Mutex<Vec<NouvelleMarques>>,
    /// The custom contact photos (`contacts_perso` mark): server path
    /// → local copy; and the queue of the thread that downloads them.
    photos: Mutex<HashMap<String, PathBuf>>,
    photos_a_prendre: Mutex<Option<Sender<String>>>,
    /// A custom contact photo just arrived (the interface redraws).
    photos_nouvelles: AtomicBool,
    /// The last `contexte` frame of action `echeances` (§10 bis: broadcast,
    /// or the reply to the request sent after connecting), waiting for the
    /// interface to take it. Main server only.
    echeances: Mutex<Option<Value>>,
}

static CONNEXIONS: Mutex<Vec<Weak<Connexion>>> = Mutex::new(Vec::new());

impl Connexion {
    /// The connection to this server, created (and started) as needed.
    fn obtenir(config: &ConfigServeur, principal: bool) -> Arc<Connexion> {
        let mut liste = verrou(&CONNEXIONS);
        liste.retain(|w| w.strong_count() > 0);
        for w in liste.iter() {
            if let Some(cx) = w.upgrade()
                && cx.config.adresse == config.adresse
                && cx.config.jeton == config.jeton
                && cx.principal == principal
                && !cx.arret.load(Ordering::SeqCst)
            {
                return cx;
            }
        }
        let cx = Arc::new(Connexion {
            cache: dossier_cache(&config.adresse),
            config: config.clone(),
            principal,
            services: Mutex::new(None),
            erreur: Mutex::new(None),
            abonnes: Mutex::new(HashMap::new()),
            lien: Mutex::new((None, Vec::new())),
            attentes: Mutex::new(HashMap::new()),
            prochain: AtomicU64::new(1),
            arret: AtomicBool::new(false),
            deja_connecte: AtomicBool::new(false),
            vus: Mutex::new(HashMap::new()),
            marques: Mutex::new(Vec::new()),
            photos: Mutex::new(HashMap::new()),
            photos_a_prendre: Mutex::new(None),
            photos_nouvelles: AtomicBool::new(false),
            echeances: Mutex::new(None),
        });
        liste.push(Arc::downgrade(&cx));
        // The custom contact photos: downloaded on their own thread (never
        // on the reading one, which must receive the chunks).
        let (tx_photos, rx_photos) = channel::<String>();
        *verrou(&cx.photos_a_prendre) = Some(tx_photos);
        let faible = Arc::downgrade(&cx);
        let _ = std::thread::Builder::new().name("serveur-photos".into()).spawn(move || {
            for distant in rx_photos {
                let Some(cx) = faible.upgrade() else { break };
                if cx.photo_locale(&distant).is_some() {
                    continue;
                }
                if let Some(local) = cx.telecharger(&distant) {
                    verrou(&cx.photos).insert(distant, local);
                    cx.photos_nouvelles.store(true, Ordering::SeqCst);
                }
            }
        });
        let (tx, rx) = channel();
        let a = cx.clone();
        let _ = std::thread::Builder::new().name("serveur".into()).spawn(move || a.boucle(tx));
        let b = cx.clone();
        let _ = std::thread::Builder::new().name("serveur-evs".into()).spawn(move || b.traitement(rx));
        cx
    }

    fn canal(&self) -> Option<Arc<Canal>> {
        verrou(&self.lien).0.clone()
    }

    fn abonner(&self, svc: &str) -> Receiver<Value> {
        let (tx, rx) = channel();
        let canal = self.canal();
        if canal.is_none() {
            let etat = if self.deja_connecte.load(Ordering::SeqCst) { "reconnecting" } else { "connecting" };
            let _ = tx.send(json!({"ev": "state", "state": etat}));
        }
        verrou(&self.abonnes).insert(svc.to_string(), tx);
        // Already connected: the server replayed the state before we arrived.
        if let Some(c) = canal {
            let _ = c.ecrire_ligne(&json!({"rejouer": svc}).to_string());
        }
        rx
    }

    fn desabonner(&self, svc: &str) {
        let vide = {
            let mut a = verrou(&self.abonnes);
            a.remove(svc);
            a.is_empty()
        };
        if vide {
            self.arret.store(true, Ordering::SeqCst);
            if let Some(c) = self.canal() {
                c.fermer();
            }
        }
    }

    fn vers(&self, svc: &str, ev: Value) {
        if let Some(tx) = verrou(&self.abonnes).get(svc) {
            let _ = tx.send(ev);
        }
    }

    fn vers_tous(&self, ev: &Value) {
        for tx in verrou(&self.abonnes).values() {
            let _ = tx.send(ev.clone());
        }
    }

    /// Sends a line, or keeps it for the next connection.
    fn envoyer_ligne(&self, ligne: String) {
        let canal = {
            let mut l = verrou(&self.lien);
            match l.0.clone() {
                Some(c) => c,
                None => {
                    if l.1.len() >= 500 {
                        l.1.remove(0);
                    }
                    l.1.push(ligne);
                    return;
                }
            }
        };
        if canal.ecrire_ligne(&ligne).is_err() {
            canal.fermer();
            verrou(&self.lien).1.push(ligne);
        }
    }

    /// Sends a line right away, without keeping it during an outage
    /// (the marks: the next replay will tell where the server stands).
    fn envoyer_direct(&self, ligne: &str) -> bool {
        let Some(canal) = self.canal() else { return false };
        if canal.ecrire_ligne(ligne).is_err() {
            canal.fermer();
            return false;
        }
        true
    }

    fn envoyer(self: &Arc<Self>, svc: &str, commande: &Value) {
        // A queued invite could start a call minutes after the user hung up.
        if commande["cmd"] == "call" {
            if !self.envoyer_direct(&json!({"svc":svc,"cmd":commande}).to_string()) {
                self.vers(svc, json!({"ev":"call","action":"failed","reason":"network",
                    "conv":commande["conv"],"call_id":commande["call_id"]}));
            }
            return;
        }
        // Never replay a billable SMS after a network failure.
        if svc == "sms" && commande["cmd"] == "send" {
            if !self.envoyer_direct(&json!({"svc": svc, "cmd": commande}).to_string()) {
                self.vers(svc, json!({"ev":"sent","ok":false,"tmp_id":commande["tmp_id"]}));
                self.vers(svc, json!({"ev":"error","where":"send","text":"Serveur SMS hors ligne"}));
            }
            return;
        }
        match commande.get("cmd").and_then(Value::as_str) {
            // The bridge belongs to the server.
            Some("quit") => {}
            Some("send_media") if commande.get("path").and_then(Value::as_str).is_some() => {
                let cx = self.clone();
                let svc = svc.to_string();
                let mut cmd = commande.clone();
                let _ = std::thread::Builder::new().name("televersement".into()).spawn(move || {
                    let local = cmd.get("path").and_then(Value::as_str).unwrap_or_default().to_string();
                    match cx.televerser(Path::new(&local)) {
                        Ok(chemin) => {
                            cmd["path"] = Value::String(chemin);
                            let ligne = json!({"svc": svc, "cmd": cmd}).to_string();
                            if svc != "sms" {
                                cx.envoyer_ligne(ligne);
                            } else if !cx.envoyer_direct(&ligne) {
                                cx.vers(&svc, json!({"ev":"sent","ok":false,"tmp_id":cmd["tmp_id"]}));
                                cx.vers(&svc, json!({"ev":"error","where":"send_media","text":"Serveur SMS hors ligne"}));
                            }
                        }
                        Err(e) => {
                            eprintln!("jasette : téléversement : {e}");
                            cx.vers(&svc, json!({"ev": "error", "where": "send", "text": e}));
                            cx.vers(
                                &svc,
                                json!({"ev": "sent", "conv": cmd.get("conv"), "tmp_id": cmd.get("tmp_id"), "ok": false}),
                            );
                        }
                    }
                });
            }
            // A group's photo (creation, or change): uploaded first (§6.2), then its path on the server.
            Some("create_group" | "set_group_photo") if commande.get("photo").and_then(Value::as_str).is_some_and(|p| !p.is_empty()) => {
                let cx = self.clone();
                let svc = svc.to_string();
                let mut cmd = commande.clone();
                let _ = std::thread::Builder::new().name("televersement".into()).spawn(move || {
                    let local = cmd.get("photo").and_then(Value::as_str).unwrap_or_default().to_string();
                    match cx.televerser(Path::new(&local)) {
                        Ok(chemin) => cmd["photo"] = Value::String(chemin),
                        Err(e) => {
                            // The group all the same, without its photo.
                            eprintln!("jasette : téléversement de la photo du groupe : {e}");
                            if let Some(o) = cmd.as_object_mut() {
                                o.remove("photo");
                            }
                            let texte = if crate::anglais() { "The group picture couldn't be sent" } else { "La photo du groupe n'a pas pu être envoyée" };
                            let ou = cmd.get("cmd").and_then(Value::as_str).unwrap_or("create_group").to_string();
                            cx.vers(&svc, json!({"ev": "error", "where": ou, "text": texte}));
                            // Changing the photo of an existing group: nothing more to send.
                            if ou == "set_group_photo" {
                                return;
                            }
                        }
                    }
                    cx.envoyer_ligne(json!({"svc": svc, "cmd": cmd}).to_string());
                });
            }
            _ => self.envoyer_ligne(json!({"svc": svc, "cmd": commande}).to_string()),
        }
    }

    fn connecter(&self) -> Result<(Arc<Canal>, Lecteur, Vec<String>), ErreurLien> {
        let mut a = accueillir(&self.config.adresse, Some(&self.config.empreinte))?;
        let reseau = |e: io::Error| ErreurLien::Reseau(e.to_string());
        a.canal.ecrire_ligne(&json!({"auth": {"jeton": self.config.jeton}}).to_string()).map_err(reseau)?;
        let r = a.lecteur.ligne_json().map_err(reseau)?;
        if let Some(texte) = erreur_de(&r) {
            a.canal.fermer();
            return Err(ErreurLien::Refus(texte));
        }
        if r.get("auth").and_then(Value::as_str) != Some("ok") {
            a.canal.fermer();
            return Err(ErreurLien::Reseau("réponse inattendue du serveur".into()));
        }
        let services = r
            .get("services")
            .and_then(Value::as_array)
            .map(|l| l.iter().filter_map(Value::as_str).map(str::to_string).collect())
            .unwrap_or_default();
        a.lecteur.sock.set_read_timeout(Some(SILENCE_MAX)).map_err(reseau)?;
        Ok((a.canal, a.lecteur, services))
    }

    /// The connection thread: connect, read, reconnect.
    fn boucle(self: Arc<Self>, evs: Sender<(String, Value)>) {
        let mut attente = Duration::from_secs(1);
        let mut erreur_dite = String::new();
        let mut etat_dit = false;
        while !self.arret.load(Ordering::SeqCst) {
            match self.connecter() {
                Ok((canal, mut lecteur, services)) => {
                    eprintln!("jasette : branché au serveur {}", self.config.adresse);
                    attente = Duration::from_secs(1);
                    erreur_dite.clear();
                    *verrou(&self.erreur) = None;
                    *verrou(&self.services) = Some(services.clone());
                    self.deja_connecte.store(true, Ordering::SeqCst);
                    let en_attente = {
                        let mut l = verrou(&self.lien);
                        l.0 = Some(canal.clone());
                        std::mem::take(&mut l.1)
                    };
                    for svc in verrou(&self.abonnes).keys() {
                        if svc == "sms" && services.iter().any(|s| s == svc) {
                            let _ = canal.ecrire_ligne(r#"{"rejouer":"sms"}"#);
                        }
                        if !services.iter().any(|s| s == svc) {
                            let _ = evs.send((
                                svc.clone(),
                                json!({"ev": "error", "where": "serveur", "text": format!("le serveur n'offre pas {svc}")}),
                            ));
                        }
                    }
                    for l in en_attente {
                        self.envoyer_ligne(l);
                    }
                    // The deadlines (§10 bis), once per connection: the reply
                    // is kept like a broadcast (see `trame`).
                    if self.principal {
                        let id = self.prochain.fetch_add(1, Ordering::SeqCst);
                        self.envoyer_direct(&json!({"contexte": {"id": id, "action": "echeances"}}).to_string());
                    }
                    while let Ok(l) = lecteur.ligne() {
                        self.trame(&l, &evs, &canal);
                    }
                    verrou(&self.lien).0 = None;
                    canal.fermer();
                    // Pending file requests fail right away.
                    verrou(&self.attentes).clear();
                    if self.principal {
                        verrou(&self.marques).push(NouvelleMarques::Coupure);
                    }
                    if self.arret.load(Ordering::SeqCst) {
                        break;
                    }
                    eprintln!("jasette : serveur {} : connexion perdue", self.config.adresse);
                    self.vers_tous(&json!({"ev": "state", "state": "reconnecting"}));
                    etat_dit = true;
                }
                Err(e) => {
                    let texte = e.to_string();
                    *verrou(&self.erreur) = Some(texte.clone());
                    if texte != erreur_dite {
                        eprintln!("jasette : serveur {} : {texte}", self.config.adresse);
                        if matches!(e, ErreurLien::Empreinte(_) | ErreurLien::Refus(_)) {
                            self.vers_tous(&json!({"ev": "error", "where": "serveur", "text": texte}));
                        }
                        erreur_dite = texte;
                    }
                    if !etat_dit {
                        let etat = if self.deja_connecte.load(Ordering::SeqCst) { "reconnecting" } else { "connecting" };
                        self.vers_tous(&json!({"ev": "state", "state": etat}));
                        etat_dit = true;
                    }
                    if matches!(e, ErreurLien::Empreinte(_) | ErreurLien::Refus(_)) {
                        attente = Duration::from_secs(60);
                    }
                }
            }
            let fin = Instant::now() + attente;
            while Instant::now() < fin && !self.arret.load(Ordering::SeqCst) {
                std::thread::sleep(Duration::from_millis(200));
            }
            // Progressive backoff: 1, 2, 4… 30 s (60 s after a refusal).
            if attente < Duration::from_secs(30) {
                attente = (attente * 2).min(Duration::from_secs(30));
            }
        }
    }

    fn trame(&self, ligne: &[u8], evs: &Sender<(String, Value)>, canal: &Canal) {
        let Ok(mut v) = serde_json::from_slice::<Value>(ligne) else {
            eprintln!("jasette : trame illisible du serveur");
            return;
        };
        if let Some(svc) = v.get("svc").and_then(Value::as_str).map(str::to_string) {
            if let Some(ev) = v.get_mut("ev").map(Value::take) {
                let _ = evs.send((svc, ev));
            }
        } else if let Some(p) = v.get("ping") {
            let _ = canal.ecrire_ligne(&json!({"pong": p}).to_string());
        } else if let Some(m) = v.get("marques") {
            // The marks live on the main server only.
            if !self.principal {
                return;
            }
            // The custom contact photos: copied here in the background (on
            // replay too: a device that arrives later gets them).
            if let Some(Value::Object(o)) = m.get("contacts_perso")
                && let Some(tx) = verrou(&self.photos_a_prendre).as_ref()
            {
                for p in o.values().filter_map(|e| e.get("photo")?.as_str()).filter(|p| p.starts_with('/')) {
                    let _ = tx.send(p.to_string());
                }
            }
            match NouvelleMarques::lire(m) {
                Some(n) => verrou(&self.marques).push(n),
                None => eprintln!("jasette : marques illisibles du serveur"),
            }
        } else if let Some(r) = v.get("contexte").filter(|r| r.get("action").and_then(Value::as_str) == Some("echeances")) {
            // The deadlines: broadcast (id 0) or a reply; kept for the
            // interface, and handed to a request waiting for it, if any.
            if self.principal {
                *verrou(&self.echeances) = Some(r.clone());
            }
            if let Some(id) = r.get("id").and_then(Value::as_u64)
                && let Some(tx) = verrou(&self.attentes).get(&id)
            {
                let _ = tx.send(r.clone());
            }
        } else if let Some(r) = ["fichier", "depose", "mcp", "apercu", "contexte"]
            .into_iter()
            .find(|k| v.get(*k).is_some())
            .and_then(|k| v.get_mut(k).map(Value::take))
            && let Some(id) = r.get("id").and_then(Value::as_u64)
            && let Some(tx) = verrou(&self.attentes).get(&id)
        {
            let _ = tx.send(r);
        }
    }

    /// The event thread: rewrite the paths (downloading), then
    /// hand over to the right service, in arrival order. Attachments
    /// (`media`) go through their own thread: a message must never
    /// wait behind image downloads.
    fn traitement(self: Arc<Self>, rx: Receiver<(String, Value)>) {
        let (tx_medias, rx_medias) = channel::<(String, Value)>();
        let m = self.clone();
        let _ = std::thread::Builder::new().name("serveur-medias".into()).spawn(move || {
            for (svc, mut ev) in rx_medias {
                if !verrou(&m.abonnes).contains_key(&svc) {
                    continue;
                }
                m.reecrire_media(&mut ev);
                m.vers(&svc, ev);
            }
        });
        for (svc, mut ev) in rx {
            if !verrou(&self.abonnes).contains_key(&svc) {
                continue;
            }
            if est_media(&ev) {
                let _ = tx_medias.send((svc, ev));
                continue;
            }
            self.reecrire(&mut ev);
            self.vers(&svc, ev);
        }
    }

    /// A `media`: the file copied here; if it couldn't be, the event
    /// becomes a failure (the interface doesn't keep a server path, and doesn't
    /// request again on its own).
    fn reecrire_media(&self, ev: &mut Value) {
        let Some(distant) = ev.get("path").and_then(Value::as_str).map(str::to_string) else { return };
        match self.telecharger(&distant) {
            Some(local) => ev["path"] = Value::String(local.to_string_lossy().into_owned()),
            None => {
                if let Some(m) = ev.as_object_mut() {
                    m.remove("path");
                    m.insert("error".into(), Value::String("fichier du serveur non reçu".into()));
                }
            }
        }
    }

    fn reecrire(&self, v: &mut Value) {
        match v {
            Value::Object(m) => {
                for (k, x) in m.iter_mut() {
                    if let Value::String(s) = x
                        && s.starts_with('/')
                        && CLES_CHEMINS.contains(&k.as_str())
                    {
                        if let Some(local) = self.telecharger(s) {
                            *s = local.to_string_lossy().into_owned();
                        }
                    } else {
                        self.reecrire(x);
                    }
                }
            }
            Value::Array(a) => a.iter_mut().for_each(|x| self.reecrire(x)),
            _ => {}
        }
    }

    fn attendre(&self) -> (u64, Receiver<Value>) {
        let id = self.prochain.fetch_add(1, Ordering::SeqCst);
        let (tx, rx) = channel();
        verrou(&self.attentes).insert(id, tx);
        (id, rx)
    }

    /// Local copy of a server file (nothing is requested again if it
    /// hasn't changed: the server compares the SHA-256).
    fn telecharger(&self, distant: &str) -> Option<PathBuf> {
        if let Some((p, quand)) = verrou(&self.vus).get(distant)
            && quand.elapsed() < FRAICHEUR
            && p.is_file()
        {
            return Some(p.clone());
        }
        let local = self.cache.join(nom_local(distant));
        let canal = self.canal()?;
        let connu = sha256_fichier(&local).unwrap_or_default();
        let (id, rx) = self.attendre();
        let r = (|| {
            canal
                .ecrire_ligne(&json!({"get": {"id": id, "chemin": distant, "sha256": connu}}).to_string())
                .map_err(|e| e.to_string())?;
            let _ = fs::create_dir_all(&self.cache);
            let partiel = self.cache.join(format!(".{}.part", nom_local(distant)));
            let mut f: Option<fs::File> = None;
            loop {
                let m = match rx.recv_timeout(Duration::from_secs(120)) {
                    Ok(m) => m,
                    Err(RecvTimeoutError::Timeout) => return Err("délai dépassé".to_string()),
                    Err(RecvTimeoutError::Disconnected) => return Err("connexion perdue".to_string()),
                };
                if let Some(e) = m.get("erreur").and_then(Value::as_str) {
                    return Err(e.to_string());
                }
                if m.get("inchange").and_then(Value::as_bool) == Some(true) {
                    return Ok(());
                }
                if f.is_none() {
                    f = Some(fs::File::create(&partiel).map_err(|e| e.to_string())?);
                }
                if let (Some(d), Some(f)) = (m.get("donnees").and_then(Value::as_str), f.as_mut()) {
                    let brut = B64.decode(d).map_err(|e| e.to_string())?;
                    f.write_all(&brut).map_err(|e| e.to_string())?;
                }
                if m.get("fin").and_then(Value::as_bool) == Some(true) {
                    drop(f);
                    return fs::rename(&partiel, &local).map_err(|e| e.to_string());
                }
            }
        })();
        verrou(&self.attentes).remove(&id);
        match r {
            Ok(()) => {
                verrou(&self.vus).insert(distant.to_string(), (local.clone(), Instant::now()));
                Some(local)
            }
            Err(e) => {
                eprintln!("jasette : fichier du serveur non reçu : {e}");
                None
            }
        }
    }

    /// The local copy of a server custom contact photo, if it is there.
    fn photo_locale(&self, distant: &str) -> Option<PathBuf> {
        if let Some(p) = verrou(&self.photos).get(distant).filter(|p| p.is_file()) {
            return Some(p.clone());
        }
        let p = self.cache.join(nom_local(distant));
        p.is_file().then_some(p)
    }

    /// Uploads a local file; returns its path on the server.
    fn televerser(&self, local: &Path) -> Result<String, String> {
        self.televerser_garde(local, None)
    }

    /// Uploads a local file; `garder`: "contact" for a custom contact
    /// photo, kept by the server (PROTOCOLE.md §6.2).
    fn televerser_garde(&self, local: &Path, garder: Option<&str>) -> Result<String, String> {
        let mut f = fs::File::open(local).map_err(|e| format!("{} : {e}", local.display()))?;
        let taille = f.metadata().map_err(|e| e.to_string())?.len();
        let nom = local.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_else(|| "fichier".into());
        let canal = self.canal().ok_or("serveur injoignable")?;
        let (id, rx) = self.attendre();
        let r = (|| {
            let mut envoye = 0u64;
            let mut morceau = vec![0u8; MORCEAU_DEPOT];
            loop {
                let n = lire_plein(&mut f, &mut morceau).map_err(|e| e.to_string())?;
                envoye += n as u64;
                let fin = n < morceau.len() || envoye >= taille;
                let mut put = json!({"id": id, "donnees": B64.encode(&morceau[..n]), "fin": fin});
                if envoye == n as u64 {
                    put["nom"] = Value::String(nom.clone());
                    if let Some(g) = garder {
                        put["garder"] = Value::String(g.to_string());
                    }
                }
                canal.ecrire_ligne(&json!({ "put": put }).to_string()).map_err(|e| e.to_string())?;
                // The server only answers at the end, or on error.
                if let Ok(m) = rx.try_recv()
                    && let Some(e) = m.get("erreur").and_then(Value::as_str)
                {
                    return Err(e.to_string());
                }
                if fin {
                    break;
                }
            }
            let m = rx.recv_timeout(Duration::from_secs(120)).map_err(|_| "le serveur n'a pas confirmé le dépôt")?;
            if let Some(e) = m.get("erreur").and_then(Value::as_str) {
                return Err(e.to_string());
            }
            m.get("chemin").and_then(Value::as_str).map(str::to_string).ok_or_else(|| "dépôt sans chemin".to_string())
        })();
        verrou(&self.attentes).remove(&id);
        r
    }
}

/// A `media` event carrying a server file.
fn est_media(ev: &Value) -> bool {
    ev.get("ev").and_then(Value::as_str) == Some("media") && ev.get("path").and_then(Value::as_str).is_some_and(|p| p.starts_with('/'))
}

fn lire_plein(f: &mut fs::File, buf: &mut [u8]) -> io::Result<usize> {
    let mut n = 0;
    while n < buf.len() {
        match f.read(&mut buf[n..])? {
            0 => break,
            k => n += k,
        }
    }
    Ok(n)
}

// ---------------------------------------------------------------------------
// The server's MCP connection (PROTOCOLE.md, §9)
// ---------------------------------------------------------------------------

/// The state of the server's MCP connection, as it answers the `mcp` frame.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct EtatMcp {
    pub ouvert: bool,
    /// Empty if closed.
    pub jeton: String,
    pub envoi: bool,
    pub port: u16,
    pub chemin: String,
    /// The server's IPv4 addresses, then 127.0.0.1.
    pub adresses: Vec<String>,
    /// False if the port couldn't be opened (see `erreur`).
    pub ecoute: bool,
    pub erreur: Option<String>,
}

impl EtatMcp {
    fn lire(v: &Value) -> Self {
        let ch = |k: &str| v.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
        Self {
            ouvert: v.get("ouvert").and_then(Value::as_bool).unwrap_or(false),
            jeton: ch("jeton"),
            envoi: v.get("envoi").and_then(Value::as_bool).unwrap_or(false),
            port: v.get("port").and_then(Value::as_u64).unwrap_or(47810) as u16,
            chemin: v.get("chemin").and_then(Value::as_str).unwrap_or("/mcp").to_string(),
            adresses: v
                .get("adresses")
                .and_then(Value::as_array)
                .map(|a| a.iter().filter_map(|x| x.as_str().map(str::to_string)).collect())
                .unwrap_or_default(),
            ecoute: v.get("ecoute").and_then(Value::as_bool).unwrap_or(false),
            erreur: v.get("erreur").and_then(Value::as_str).filter(|e| !e.is_empty()).map(str::to_string),
        }
    }

    /// The MCP endpoint URLs: first through `hote` (the one through which this
    /// device reaches the server), then through the server's addresses.
    pub fn urls(&self, hote: &str) -> Vec<String> {
        let mut v: Vec<String> = Vec::new();
        let hotes = std::iter::once(hote.to_string()).chain(self.adresses.iter().cloned());
        for h in hotes.filter(|h| !h.is_empty()) {
            let h = if h.contains(':') && !h.starts_with('[') { format!("[{h}]") } else { h };
            let u = format!("http://{h}:{}{}", self.port, self.chemin);
            if !v.contains(&u) {
                v.push(u);
            }
        }
        v
    }
}

/// The host of an address « hôte », « hôte:port » or « [ipv6]:port ».
pub fn hote_de(adresse: &str) -> String {
    let a = adresse.trim();
    if let Some(reste) = a.strip_prefix('[') {
        return reste.split(']').next().unwrap_or_default().to_string();
    }
    match a.rsplit_once(':') {
        Some((h, p)) if !h.contains(':') && p.parse::<u16>().is_ok() => h.to_string(),
        _ => a.to_string(),
    }
}

/// Sends an `mcp` frame (`assistants`, `etat`, `ouvrir`, `fermer`, `regenerer`, `envoi`)
/// on the connection already open with this server, and waits for the reply.
/// Blocking (10 s at most): call it off the interface thread.
fn demande_mcp(config: &ConfigServeur, action: &str, envoi: Option<bool>) -> Result<Value, &'static str> {
    let cx = {
        let liste = verrou(&CONNEXIONS);
        liste
            .iter()
            .filter_map(Weak::upgrade)
            .find(|c| c.config.adresse == config.adresse && c.config.jeton == config.jeton && !c.arret.load(Ordering::SeqCst))
    };
    let Some(cx) = cx else { return Err("Pas de connexion au serveur Jasette.") };
    let (id, rx) = cx.attendre();
    let mut m = json!({"id": id, "action": action});
    if let Some(e) = envoi {
        m["envoi"] = json!(e);
    }
    let r = if cx.envoyer_direct(&json!({ "mcp": m }).to_string()) {
        match rx.recv_timeout(Duration::from_secs(10)) {
            Ok(v) => Ok(v),
            Err(_) => Err("Le serveur Jasette ne répond pas. S'il est d'une version sans connexion MCP, mettez-le à jour."),
        }
    } else {
        Err("Pas de connexion au serveur Jasette.")
    };
    verrou(&cx.attentes).remove(&id);
    r
}

/// Only session names, without requesting the server's MCP credentials.
pub fn assistants_mcp(config: &ConfigServeur) -> Option<Vec<String>> {
    let v = demande_mcp(config, "assistants", None).ok()?;
    serde_json::from_value(v.get("assistants")?.clone()).ok()
}

pub fn commande_mcp(config: &ConfigServeur, action: &str, envoi: Option<bool>) -> Result<EtatMcp, &'static str> {
    let v = demande_mcp(config, action, envoi)?;
    let e = EtatMcp::lire(&v);
    // A server older than the MCP connection never answers; a reply without
    // `port` doesn't come from one either.
    if v.get("port").is_none() {
        return Err("Le serveur Jasette ne répond pas. S'il est d'une version sans connexion MCP, mettez-le à jour.");
    }
    Ok(e)
}

/// « Continuité de conversation » (serveur/contexte.go): a `contexte` frame
/// (`etat`, `cle`, `retirer`, `analyser`, `repondre`, `resumer`) on the
/// connection already open with this server; its reply as is. Blocking
/// (`delai` at most): off the interface thread.
pub fn commande_contexte(config: &ConfigServeur, m: Value, delai: Duration) -> Result<Value, &'static str> {
    commande_contexte_flux(config, m, delai, None)
}

/// [`commande_contexte`], streamed when `partiel` is given: the request goes
/// with `flux`, and each `partiel` frame (the text so far, same `id`) is
/// handed to it before the reply.
pub fn commande_contexte_flux(config: &ConfigServeur, mut m: Value, delai: Duration, mut partiel: Option<&mut dyn FnMut(&str)>) -> Result<Value, &'static str> {
    const MUET: &str = "Le serveur Jasette ne répond pas. S'il est d'une version sans continuité de conversation, mettez-le à jour.";
    let cx = {
        let liste = verrou(&CONNEXIONS);
        liste
            .iter()
            .filter_map(Weak::upgrade)
            .find(|c| c.config.adresse == config.adresse && c.config.jeton == config.jeton && !c.arret.load(Ordering::SeqCst))
    };
    let Some(cx) = cx else { return Err("Pas de connexion au serveur Jasette.") };
    let (id, rx) = cx.attendre();
    m["id"] = json!(id);
    if partiel.is_some() {
        m["flux"] = json!(true);
    }
    let fin = Instant::now() + delai;
    let r = if cx.envoyer_direct(&json!({ "contexte": m }).to_string()) {
        loop {
            match rx.recv_timeout(fin.saturating_duration_since(Instant::now())) {
                Ok(v) => match (v.get("partiel").and_then(Value::as_str), partiel.as_mut()) {
                    (Some(x), Some(f)) => f(x),
                    (Some(_), None) => {}
                    (None, _) => break Ok(v),
                },
                Err(_) => break Err(MUET),
            }
        }
    } else {
        Err("Pas de connexion au serveur Jasette.")
    };
    verrou(&cx.attentes).remove(&id);
    r
}

/// A link preview, requested from the Jasette server (PROTOCOLE.md, §5.9) on
/// the already-open connection: `Ok(Some(réponse))` (its `image` already
/// downloaded here), `Ok(None)` if the server didn't make one, `Err` if it
/// doesn't answer (no connection, or a server older than previews).
/// Blocking (12 s at most): off the interface thread.
pub fn apercu_lien(config: &ConfigServeur, url: &str) -> Result<Option<Value>, ()> {
    let cx = {
        let liste = verrou(&CONNEXIONS);
        liste
            .iter()
            .filter_map(Weak::upgrade)
            .find(|c| c.config.adresse == config.adresse && c.config.jeton == config.jeton && !c.arret.load(Ordering::SeqCst))
    };
    let cx = cx.ok_or(())?;
    let (id, rx) = cx.attendre();
    let r = if cx.envoyer_direct(&json!({"apercu": {"id": id, "url": url}}).to_string()) {
        rx.recv_timeout(Duration::from_secs(12)).map_err(|_| ())
    } else {
        Err(())
    };
    verrou(&cx.attentes).remove(&id);
    let mut v = r?;
    if v.get("erreur").is_some() {
        return Ok(None);
    }
    if let Some(Value::String(image)) = v.get_mut("image") {
        match image.starts_with('/').then(|| cx.telecharger(image)).flatten() {
            Some(local) => *image = local.to_string_lossy().into_owned(),
            None => image.clear(),
        }
    }
    Ok(Some(v))
}

// ---------------------------------------------------------------------------
// Extra servers (« Autres serveurs »: a server per service)
// ---------------------------------------------------------------------------

/// The live state of the connection to a server, for the settings.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct EtatLien {
    /// Connected right now.
    pub joignable: bool,
    /// The services it offered at its last `auth` (None: never answered).
    pub services: Option<Vec<String>>,
    /// The last connection error (refusal, fingerprint, network).
    pub erreur: Option<String>,
}

/// The state of the running connection to `config` (`principal` as in
/// [`PontDistant::brancher`]); None if no service uses that server now.
pub fn etat_lien(config: &ConfigServeur, principal: bool) -> Option<EtatLien> {
    let liste = verrou(&CONNEXIONS);
    liste.iter().filter_map(Weak::upgrade).find(|cx| {
        cx.config.adresse == config.adresse && cx.config.jeton == config.jeton && cx.principal == principal && !cx.arret.load(Ordering::SeqCst)
    }).map(|cx| EtatLien {
        joignable: cx.canal().is_some(),
        services: verrou(&cx.services).clone(),
        erreur: verrou(&cx.erreur).clone(),
    })
}

/// Connects once to a paired server, authenticates, and returns the
/// services it offers (then closes). Blocking: off the UI thread.
pub fn services_offerts(config: &ConfigServeur) -> Result<Vec<String>, String> {
    let cx = Connexion {
        config: config.clone(),
        principal: false,
        services: Mutex::new(None),
        erreur: Mutex::new(None),
        cache: PathBuf::new(),
        abonnes: Mutex::new(HashMap::new()),
        lien: Mutex::new((None, Vec::new())),
        attentes: Mutex::new(HashMap::new()),
        prochain: AtomicU64::new(1),
        arret: AtomicBool::new(true),
        deja_connecte: AtomicBool::new(false),
        vus: Mutex::new(HashMap::new()),
        marques: Mutex::new(Vec::new()),
        photos: Mutex::new(HashMap::new()),
        photos_a_prendre: Mutex::new(None),
        photos_nouvelles: AtomicBool::new(false),
        echeances: Mutex::new(None),
    };
    let (canal, _lecteur, services) = cx.connecter().map_err(|e| e.to_string())?;
    canal.fermer();
    Ok(services)
}

// ---------------------------------------------------------------------------
// A service's remote bridge
// ---------------------------------------------------------------------------

/// A service served by a Jasette server: same use as a local bridge.
pub struct PontDistant {
    cx: Arc<Connexion>,
    svc: String,
    nouvelles: Mutex<Receiver<Value>>,
}

impl PontDistant {
    /// `service`: « google », « messenger », « imessage »… `principal`:
    /// false for an extra server (« Autres serveurs »), which serves this
    /// service but not the marks.
    pub fn brancher(config: &ConfigServeur, service: &str, principal: bool) -> Self {
        let cx = Connexion::obtenir(config, principal);
        let rx = cx.abonner(service);
        Self { cx, svc: service.to_string(), nouvelles: Mutex::new(rx) }
    }

    pub fn envoyer(&self, commande: &Value) {
        self.cx.envoyer(&self.svc, commande);
    }

    pub fn recevoir(&self) -> Vec<Value> {
        verrou(&self.nouvelles).try_iter().collect()
    }

    /// The marks received from the server (and the outages) since last
    /// time. The queue is the connection's, shared by the services:
    /// the first one to read it takes everything.
    pub fn recevoir_marques(&self) -> Vec<NouvelleMarques> {
        if !self.cx.principal {
            return Vec::new();
        }
        std::mem::take(&mut *verrou(&self.cx.marques))
    }

    /// The last deadlines frame received (§10 bis), since last time. Like
    /// the marks, the connection's: the first service to read it takes it.
    pub fn recevoir_echeances(&self) -> Option<Value> {
        verrou(&self.cx.echeances).take()
    }

    /// Sends a `marques` frame (made by [`SuiviMarques`]); false if the
    /// connection is down.
    pub fn envoyer_marques(&self, trame: &Value) -> bool {
        self.cx.principal
            && self.cx.envoyer_direct(&trame.to_string())
    }

    /// Is this service served by the main server (not an extra one)?
    pub fn principal(&self) -> bool {
        self.cx.principal
    }

    /// Is the connection to the server established right now?
    pub fn joignable(&self) -> bool {
        self.cx.canal().is_some()
    }

    /// The local copy of a custom contact photo (server path).
    pub fn photo_locale(&self, distant: &str) -> Option<PathBuf> {
        self.cx.photo_locale(distant)
    }

    /// Copies a contact photo (server path) here, on the photos' thread.
    pub fn prendre_photo(&self, distant: &str) {
        if distant.starts_with('/')
            && let Some(tx) = verrou(&self.cx.photos_a_prendre).as_ref()
        {
            let _ = tx.send(distant.to_string());
        }
    }

    /// Has a custom contact photo arrived since last time?
    pub fn photos_nouvelles(&self) -> bool {
        self.cx.photos_nouvelles.swap(false, Ordering::SeqCst)
    }

    /// Uploads a custom contact photo, on a separate thread; `fini` receives
    /// its path on the server (or the error).
    pub fn televerser_photo(&self, local: PathBuf, fini: impl FnOnce(Result<String, String>) + Send + 'static) {
        let cx = self.cx.clone();
        let _ = std::thread::Builder::new().name("televersement-photo".into()).spawn(move || {
            let r = cx.televerser_garde(&local, Some("contact"));
            if let Ok(distant) = &r {
                // Already here: no need to download it again.
                verrou(&cx.photos).insert(distant.clone(), local);
            }
            fini(r);
        });
    }
}

impl Drop for PontDistant {
    fn drop(&mut self) {
        self.cx.desabonner(&self.svc);
    }
}

// ---------------------------------------------------------------------------
// The marks (Head, favorites, pinned, archives), kept by the server
// ---------------------------------------------------------------------------

/// Beyond ten years, might as well show everything (`cacher_apres_jours`, like the server).
pub const CACHER_APRES_JOURS_MAX: u32 = 3650;

/// A person from the person card (`personnes` mark,
/// PROTOCOLE.md §5.5, « Règle des personnes »): one-on-one conversations,
/// linked by hand, that are the same person. `principal`: the
/// conversation whose name is the person's (empty: none).
#[derive(Clone, Debug, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct Personne {
    pub id: String,
    #[serde(default)]
    pub convs: Vec<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub principal: String,
}

/// Like the server: unique person ids (64 bytes at most), each
/// conversation in a single person, 32 conversations at most per person,
/// at least two, `principal` among them; 2000 persons at most.
pub fn nettoyer_personnes(l: Vec<Personne>) -> Vec<Personne> {
    let mut r: Vec<Personne> = Vec::new();
    let mut vues: std::collections::HashSet<String> = Default::default();
    for p in l {
        if p.id.is_empty() || p.id.len() > 64 || r.iter().any(|x| x.id == p.id) {
            continue;
        }
        let mut convs: Vec<String> = Vec::new();
        for c in p.convs {
            if c.is_empty() || c.len() > 512 || vues.contains(&c) || convs.contains(&c) {
                continue;
            }
            if convs.len() >= 32 {
                break;
            }
            convs.push(c);
        }
        if convs.len() < 2 {
            continue;
        }
        vues.extend(convs.iter().cloned());
        let principal = if convs.contains(&p.principal) { p.principal } else { String::new() };
        r.push(Personne { id: p.id, convs, principal });
        if r.len() >= 2000 {
            break;
        }
    }
    r
}

/// Like the server: pairs of two different ids, sorted, no duplicates, 5000 at most.
pub fn nettoyer_refus(l: Vec<(String, String)>) -> Vec<(String, String)> {
    let mut r: Vec<(String, String)> = Vec::new();
    for (a, b) in l {
        if a.is_empty() || b.is_empty() || a == b || a.len() > 512 || b.len() > 512 {
            continue;
        }
        let p = if b < a { (b, a) } else { (a, b) };
        if !r.contains(&p) {
            r.push(p);
        }
        if r.len() >= 5000 {
            break;
        }
    }
    r
}

/// Union of the persons: those of `dabord` (same id: its own, whole),
/// then those of `ensuite` it doesn't have, minus the conversations already
/// linked by `dabord`.
pub fn unir_personnes(dabord: &[Personne], ensuite: &[Personne]) -> Vec<Personne> {
    let mut r: Vec<Personne> = dabord.to_vec();
    for p in ensuite {
        if dabord.iter().any(|d| d.id == p.id) {
            continue;
        }
        let convs = p.convs.iter().filter(|c| !dabord.iter().any(|d| d.convs.contains(c))).cloned().collect();
        r.push(Personne { id: p.id.clone(), convs, principal: p.principal.clone() });
    }
    nettoyer_personnes(r)
}

/// The name and photo chosen by hand for a person (`contacts_perso`
/// mark, PROTOCOLE.md §5.5, « Règle des contacts perso »).
/// Empty `nom`: the service's; empty `photo`: the service's (in server
/// mode, a server path; otherwise a local path). `google`:
/// also saved in Google Contacts (a phone applies it).
#[derive(Clone, Debug, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct ContactPerso {
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub nom: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub photo: String,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub google: bool,
}

/// Like the server: ids of 512 bytes at most; name trimmed,
/// 256 bytes at most, no line break (otherwise emptied); path of 1024
/// bytes at most; an entry with neither name nor photo disappears; 5000 at most.
pub fn nettoyer_contacts_perso(m: BTreeMap<String, ContactPerso>) -> BTreeMap<String, ContactPerso> {
    let mut r = BTreeMap::new();
    for (id, mut c) in m {
        if id.is_empty() || id.len() > 512 {
            continue;
        }
        c.nom = c.nom.trim().to_string();
        if c.nom.len() > 256 || c.nom.contains(['\0', '\n', '\r']) {
            c.nom.clear();
        }
        if c.photo.len() > 1024 || c.photo.contains('\0') {
            c.photo.clear();
        }
        if c.nom.is_empty() && c.photo.is_empty() {
            continue;
        }
        if r.len() >= 5000 {
            break;
        }
        r.insert(id, c);
    }
    r
}

/// `contacts_perso` from a frame, leniently (a malformed entry is skipped).
pub fn lire_contacts_perso(v: Option<&Value>) -> BTreeMap<String, ContactPerso> {
    let Some(Value::Object(o)) = v else { return BTreeMap::new() };
    nettoyer_contacts_perso(
        o.iter()
            .filter_map(|(k, e)| {
                let e = e.as_object()?;
                let texte = |c: &str| e.get(c).and_then(Value::as_str).unwrap_or_default().to_string();
                Some((
                    k.clone(),
                    ContactPerso { nom: texte("nom"), photo: texte("photo"), google: e.get("google").and_then(Value::as_bool).unwrap_or(false) },
                ))
            })
            .collect(),
    )
}

/// The four ordered lists of conversation ids (PROTOCOLE.md, §5.5).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Marques {
    pub head: Vec<String>,
    /// The star view (`etoiles` in the desktop settings).
    pub favoris: Vec<String>,
    pub epingles: Vec<String>,
    /// Jasette's own archiving (Messenger, Instagram, Signal, X).
    pub archives: Vec<String>,
    /// The Private list: hidden everywhere except in the Private view. The code
    /// that opens this view is never synced.
    pub privees: Vec<String>,
    /// The Mood of each conversation (id → name), PROTOCOLE.md §5.5.
    pub moods: BTreeMap<String, String>,
    /// The quick emoji of each conversation (id → emoji), PROTOCOLE.md §5.5.
    pub emojis: BTreeMap<String, String>,
    /// The manual correction of automatic grouping (id → "codes",
    /// "promos", "rdv", "argent", "avis" or "aucun"), PROTOCOLE.md §5.5 (src/groupes_auto.rs).
    pub groupes_auto: BTreeMap<String, String>,
    /// « Garder les conversations archivées hors de la boîte de réception » (keep archived out of the inbox):
    /// a received message no longer unarchives (PROTOCOLE.md §5.5). False by default.
    pub garder_archives: bool,
    /// « Cacher les conversations plus anciennes de la boîte de réception » (hide older ones),
    /// in days (0: show everything), PROTOCOLE.md §5.5. Filtered at display time.
    pub cacher_apres_jours: u32,
    /// « Afficher qui est en ligne » (show who's online) disabled (`presence_en_ligne` mark
    /// false, PROTOCOLE.md §5.10). Stored inverted: false, the default
    /// setting, means « show ».
    pub presence_cachee: bool,
    /// The conversation sound set (`sons_conversation` mark,
    /// PROTOCOLE.md §5.5): "bois", "verre" or "aucun"; empty, the default
    /// ("bulle"). Always go through `jeu_sons`.
    pub sons: String,
    /// « Afficher les notes de mes contacts » (show my contacts' notes) disabled (`notes_contacts`
    /// mark false, PROTOCOLE.md §5.12). Stored inverted, like
    /// `presence_cachee`.
    pub notes_contacts_cachees: bool,
    /// « Partager ce que j'écoute sur Spotify » (share what I listen to): the device that publishes the
    /// music (`notes_musique` mark); empty: nobody.
    pub notes_musique: String,
    /// What the music note says (`notes_musique_format` mark): "genre"
    /// or "titre"; empty, the default ("artiste"). Always go through `format_musique`.
    pub notes_musique_format: String,
    /// The services where « Quoi de neuf ? » publishes (`notes_services` mark);
    /// empty: « tout » (all; `["tout"]` on the wire). Always go through `services_notes`.
    pub notes_services: Vec<String>,
    /// The service order chosen in « Dans la boîte de réception » (`ordre_services`
    /// mark, their keys); empty: the default order. Always go
    /// through `ordre_services`.
    pub ordre_services: Vec<String>,
    /// The person card: links made by hand (`personnes` mark).
    pub personnes: Vec<Personne>,
    /// The « Pas la même personne » (not the same person) pairs (`personnes_refus` mark), sorted.
    pub personnes_refus: Vec<(String, String)>,
    /// The name and photo chosen by hand (`contacts_perso` mark).
    pub contacts_perso: BTreeMap<String, ContactPerso>,
    /// « Afficher les stories Facebook et Instagram » (`stories` mark,
    /// false by default, PROTOCOLE.md §5.15).
    pub stories: bool,
    /// The stories opened from Jasette (`stories_ouvertes` mark): conversation
    /// id → time (ms) of the most recent story opened.
    /// Always merged (the latest time) and purged after 48 h.
    pub stories_ouvertes: BTreeMap<String, i64>,
    /// Per-conversation mute (`sourdine` mark, PROTOCOLE.md §5.5):
    /// id → expiry (ms), 0 = until re-enabled. No expired entries.
    pub sourdine: BTreeMap<String, i64>,
    /// Conversations marked as spam (`spam` mark, PROTOCOLE.md
    /// §5.5): id → time (ms) of marking.
    pub spam: BTreeMap<String, i64>,
    /// The trash (`poubelle` mark, PROTOCOLE.md §5.5): id → time (ms).
    /// Positive: in the trash; negative: the trash was emptied (hidden for good).
    pub poubelle: BTreeMap<String, i64>,
}

/// The trash without empty or oversized ids nor zero times (like the server).
pub fn nettoyer_poubelle(m: &BTreeMap<String, i64>) -> BTreeMap<String, i64> {
    m.iter().filter(|(k, t)| !k.is_empty() && k.len() <= 512 && **t != 0 && **t != i64::MIN).map(|(k, t)| (k.clone(), *t)).collect()
}

/// The spam without empty, oversized or negative entries (like the server).
pub fn nettoyer_spam(m: &BTreeMap<String, i64>) -> BTreeMap<String, i64> {
    m.iter().filter(|(k, t)| !k.is_empty() && k.len() <= 512 && **t >= 0).map(|(k, t)| (k.clone(), *t)).collect()
}

/// The mute without expired, empty, oversized or negative entries (like the
/// server): a past expiry is no longer muted.
pub fn nettoyer_sourdine(m: &BTreeMap<String, i64>, maintenant: i64) -> BTreeMap<String, i64> {
    m.iter()
        .filter(|(k, t)| !k.is_empty() && k.len() <= 512 && (**t == 0 || **t > maintenant))
        .map(|(k, t)| (k.clone(), *t))
        .collect()
}

/// A story lasts 24 h: beyond 48 h, a `stories_ouvertes` entry
/// is useless (the server purges it too).
pub const STORIES_OUVERTES_DUREE_MS: i64 = 48 * 3600 * 1000;

fn maintenant_ms_distant() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as i64).unwrap_or(0)
}

/// No expired or empty entries; the latest time from each side.
pub fn unir_stories_ouvertes(a: &BTreeMap<String, i64>, b: &BTreeMap<String, i64>) -> BTreeMap<String, i64> {
    let limite = maintenant_ms_distant() - STORIES_OUVERTES_DUREE_MS;
    let mut r: BTreeMap<String, i64> = BTreeMap::new();
    for (k, t) in a.iter().chain(b.iter()) {
        if k.is_empty() || *t <= limite {
            continue;
        }
        let e = r.entry(k.clone()).or_insert(*t);
        *e = (*e).max(*t);
    }
    r
}

/// The `notes_musique_format` mark normalized as in `Marques` (empty: "artiste").
pub fn format_musique(v: Option<&Value>) -> String {
    match v.and_then(Value::as_str) {
        Some(f @ ("genre" | "titre")) => f.to_string(),
        _ => String::new(),
    }
}

/// The `notes_services` mark normalized as in `Marques::notes_services`:
/// empty for « tout » (absent, empty or containing "tout"), otherwise the names,
/// no duplicates (32 at most, of 32 bytes at most).
pub fn services_notes(v: Option<&Value>) -> Vec<String> {
    let Some(Value::Array(a)) = v else { return Vec::new() };
    let mut r: Vec<String> = Vec::new();
    for n in a.iter().filter_map(Value::as_str) {
        if n == "tout" {
            return Vec::new();
        }
        if !n.is_empty() && n.len() <= 32 && !r.iter().any(|x| x == n) && r.len() < 32 {
            r.push(n.to_string());
        }
    }
    r
}

/// The `ordre_services` mark normalized as in `Marques::ordre_services`:
/// the keys, no duplicates or empty key (32 at most, of 32 bytes at most),
/// like the server; absent or malformed: empty.
pub fn ordre_services(v: Option<&Value>) -> Vec<String> {
    let Some(Value::Array(a)) = v else { return Vec::new() };
    let mut r: Vec<String> = Vec::new();
    for n in a.iter().filter_map(Value::as_str) {
        if !n.is_empty() && n.len() <= 32 && !r.iter().any(|x| x == n) && r.len() < 32 {
            r.push(n.to_string());
        }
    }
    r
}

/// `notes_services` for the wire: `["tout"]` if empty.
pub fn services_notes_json(l: &[String]) -> Value {
    if l.is_empty() { json!(["tout"]) } else { json!(l) }
}

/// A known sound set, normalized as in `Marques::sons` (empty: "bulle").
pub fn jeu_sons(v: Option<&Value>) -> String {
    match v {
        Some(Value::Bool(false)) => "aucun".into(),
        Some(Value::String(j)) if matches!(j.as_str(), "bois" | "verre" | "aucun") => j.clone(),
        _ => String::new(),
    }
}

impl Marques {
    pub fn vide(&self) -> bool {
        self.head.is_empty()
            && self.favoris.is_empty()
            && self.epingles.is_empty()
            && self.archives.is_empty()
            && self.privees.is_empty()
            && self.moods.is_empty()
            && self.emojis.is_empty()
            && self.groupes_auto.is_empty()
            && !self.garder_archives
            && self.cacher_apres_jours == 0
            && !self.presence_cachee
            && self.sons.is_empty()
            && !self.notes_contacts_cachees
            && self.notes_musique.is_empty()
            && self.notes_musique_format.is_empty()
            && self.notes_services.is_empty()
            && self.ordre_services.is_empty()
            && self.personnes.is_empty()
            && self.personnes_refus.is_empty()
            && self.contacts_perso.is_empty()
            && !self.stories
            && self.stories_ouvertes.is_empty()
            && self.sourdine.is_empty()
            && self.spam.is_empty()
            && self.poubelle.is_empty()
    }

    /// Each list of `dabord`, in its order, then the ids of `ensuite` not in it.
    pub fn union(dabord: &Marques, ensuite: &Marques) -> Marques {
        let unir = |a: &Vec<String>, b: &Vec<String>| {
            let mut r: Vec<String> = Vec::with_capacity(a.len() + b.len());
            for id in a.iter().chain(b.iter()) {
                if !id.is_empty() && !r.contains(id) {
                    r.push(id.clone());
                }
            }
            r
        };
        Marques {
            head: unir(&dabord.head, &ensuite.head),
            favoris: unir(&dabord.favoris, &ensuite.favoris),
            epingles: unir(&dabord.epingles, &ensuite.epingles),
            archives: unir(&dabord.archives, &ensuite.archives),
            privees: unir(&dabord.privees, &ensuite.privees),
            // The moods of `dabord` win, `ensuite` adds the missing ids.
            moods: ensuite.moods.iter().chain(dabord.moods.iter()).map(|(k, v)| (k.clone(), v.clone())).collect(),
            // Same for the quick emojis.
            emojis: ensuite.emojis.iter().chain(dabord.emojis.iter()).map(|(k, v)| (k.clone(), v.clone())).collect(),
            // And for the automatic grouping corrections.
            groupes_auto: ensuite
                .groupes_auto
                .iter()
                .chain(dabord.groupes_auto.iter())
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect(),
            // A yes/no: the one from `dabord`.
            garder_archives: dabord.garder_archives,
            cacher_apres_jours: dabord.cacher_apres_jours,
            presence_cachee: dabord.presence_cachee,
            sons: dabord.sons.clone(),
            notes_contacts_cachees: dabord.notes_contacts_cachees,
            notes_musique: dabord.notes_musique.clone(),
            notes_musique_format: dabord.notes_musique_format.clone(),
            notes_services: dabord.notes_services.clone(),
            // The order of `dabord`; empty (never chosen), the one from `ensuite`.
            ordre_services: if dabord.ordre_services.is_empty() { ensuite.ordre_services.clone() } else { dabord.ordre_services.clone() },
            personnes: unir_personnes(&dabord.personnes, &ensuite.personnes),
            personnes_refus: nettoyer_refus(dabord.personnes_refus.iter().chain(ensuite.personnes_refus.iter()).cloned().collect()),
            // Like the moods: the entries of `dabord` win.
            contacts_perso: ensuite.contacts_perso.iter().chain(dabord.contacts_perso.iter()).map(|(k, v)| (k.clone(), v.clone())).collect(),
            stories: dabord.stories,
            // The latest time from each side: nothing is lost.
            stories_ouvertes: unir_stories_ouvertes(&dabord.stories_ouvertes, &ensuite.stories_ouvertes),
            // Like the moods (the entries of `dabord` win), without the expired ones.
            sourdine: nettoyer_sourdine(
                &ensuite.sourdine.iter().chain(dabord.sourdine.iter()).map(|(k, v)| (k.clone(), *v)).collect(),
                maintenant_ms_distant(),
            ),
            // Like the mute: the entries of `dabord` win.
            spam: nettoyer_spam(&ensuite.spam.iter().chain(dabord.spam.iter()).map(|(k, v)| (k.clone(), *v)).collect()),
            poubelle: nettoyer_poubelle(&ensuite.poubelle.iter().chain(dabord.poubelle.iter()).map(|(k, v)| (k.clone(), *v)).collect()),
        }
    }

    /// The ids of `self` missing from `autre`, list by list.
    fn moins(&self, autre: &Marques) -> Marques {
        let garder = |a: &Vec<String>, b: &Vec<String>| a.iter().filter(|id| !b.contains(id)).cloned().collect();
        Marques {
            head: garder(&self.head, &autre.head),
            favoris: garder(&self.favoris, &autre.favoris),
            epingles: garder(&self.epingles, &autre.epingles),
            archives: garder(&self.archives, &autre.archives),
            privees: garder(&self.privees, &autre.privees),
            moods: self.moods.iter().filter(|(k, v)| autre.moods.get(*k) != Some(*v)).map(|(k, v)| (k.clone(), v.clone())).collect(),
            emojis: self.emojis.iter().filter(|(k, v)| autre.emojis.get(*k) != Some(*v)).map(|(k, v)| (k.clone(), v.clone())).collect(),
            groupes_auto: self
                .groupes_auto
                .iter()
                .filter(|(k, v)| autre.groupes_auto.get(*k) != Some(*v))
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect(),
            garder_archives: self.garder_archives,
            cacher_apres_jours: self.cacher_apres_jours,
            presence_cachee: self.presence_cachee,
            sons: self.sons.clone(),
            notes_contacts_cachees: self.notes_contacts_cachees,
            notes_musique: self.notes_musique.clone(),
            notes_musique_format: self.notes_musique_format.clone(),
            notes_services: self.notes_services.clone(),
            ordre_services: self.ordre_services.clone(),
            // The persons changed here (missing or different in `autre`).
            personnes: self.personnes.iter().filter(|p| !autre.personnes.contains(p)).cloned().collect(),
            personnes_refus: self.personnes_refus.iter().filter(|p| !autre.personnes_refus.contains(p)).cloned().collect(),
            contacts_perso: self
                .contacts_perso
                .iter()
                .filter(|(k, v)| autre.contacts_perso.get(*k) != Some(*v))
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect(),
            stories: self.stories,
            stories_ouvertes: self
                .stories_ouvertes
                .iter()
                .filter(|(k, t)| autre.stories_ouvertes.get(*k).is_none_or(|a| a < *t))
                .map(|(k, t)| (k.clone(), *t))
                .collect(),
            sourdine: self.sourdine.iter().filter(|(k, v)| autre.sourdine.get(*k) != Some(*v)).map(|(k, v)| (k.clone(), *v)).collect(),
            spam: self.spam.iter().filter(|(k, v)| autre.spam.get(*k) != Some(*v)).map(|(k, v)| (k.clone(), *v)).collect(),
            poubelle: self.poubelle.iter().filter(|(k, v)| autre.poubelle.get(*k) != Some(*v)).map(|(k, v)| (k.clone(), *v)).collect(),
        }
    }
}

/// What the interface received from the server about the marks.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum NouvelleMarques {
    /// A `{"marques":{…}}` frame: replay, broadcast or reply to our send.
    /// `avec_archives`: false for a server older than `archives` (field missing);
    /// the client then keeps its archives to itself.
    /// `avec_privees`: same for a server older than `privees`.
    /// `avec_moods`: same for a server older than `moods`.
    /// `avec_emojis`: same for a server older than `emojis`.
    /// `avec_groupes_auto`: same for a server older than `groupes_auto`.
    /// `avec_garder`: same for a server older than `garder_archives`.
    /// `avec_cacher`: same for a server older than `cacher_apres_jours`.
    /// `avec_presence`: same for a server older than `presence_en_ligne`.
    /// `avec_sons`: same for a server older than `sons_conversation`.
    /// `avec_notes`: same for a server older than the `notes_*` marks.
    /// `avec_personnes`: same for a server older than `personnes`.
    /// `avec_contacts_perso`: same for a server older than `contacts_perso`.
    /// `avec_ordre`: same for a server older than `ordre_services`.
    /// `avec_stories`: same for a server older than `stories`.
    /// `avec_sourdine`: same for a server older than `sourdine`.
    /// `avec_spam`: same for a server older than `spam`.
    /// `avec_poubelle`: same for a server older than `poubelle`.
    Recues {
        marques: Marques,
        version: u64,
        id: Option<u64>,
        refus: Option<String>,
        avec_archives: bool,
        avec_privees: bool,
        avec_moods: bool,
        avec_emojis: bool,
        avec_groupes_auto: bool,
        avec_garder: bool,
        avec_cacher: bool,
        avec_presence: bool,
        avec_sons: bool,
        avec_notes: bool,
        avec_personnes: bool,
        avec_contacts_perso: bool,
        avec_ordre: bool,
        avec_stories: bool,
        avec_sourdine: bool,
        avec_spam: bool,
        avec_poubelle: bool,
    },
    /// The connection dropped: nothing is in flight anymore.
    Coupure,
}

impl NouvelleMarques {
    fn lire(v: &Value) -> Option<Self> {
        let liste = |k: &str| -> Option<Vec<String>> {
            match v.get(k) {
                None | Some(Value::Null) => Some(Vec::new()),
                Some(Value::Array(a)) => Some(a.iter().filter_map(Value::as_str).map(str::to_string).collect()),
                Some(_) => None,
            }
        };
        // A {id: text} object: empty or oversized entries ignored.
        let objet = |nom: &str, max: usize| -> BTreeMap<String, String> {
            match v.get(nom) {
                Some(Value::Object(o)) => o
                    .iter()
                    .filter_map(|(k, n)| Some((k.clone(), n.as_str()?.to_string())))
                    .filter(|(k, n)| !k.is_empty() && !n.is_empty() && n.len() <= max)
                    .collect(),
                _ => BTreeMap::new(),
            }
        };
        Some(Self::Recues {
            marques: Marques {
                head: liste("head")?,
                favoris: liste("favoris")?,
                epingles: liste("epingles")?,
                archives: liste("archives")?,
                privees: liste("privees")?,
                moods: objet("moods", 64),
                emojis: objet("emojis", EMOJI_RAPIDE_MAX),
                // Only known values remain, like on the server.
                groupes_auto: objet("groupes_auto", 16)
                    .into_iter()
                    .filter(|(_, g)| matches!(g.as_str(), "codes" | "promos" | "rdv" | "argent" | "avis" | "aucun"))
                    .collect(),
                garder_archives: v.get("garder_archives").and_then(Value::as_bool).unwrap_or(false),
                // Negative or oversized: 0 (show everything), like the server.
                cacher_apres_jours: v
                    .get("cacher_apres_jours")
                    .and_then(Value::as_u64)
                    .filter(|j| *j <= CACHER_APRES_JOURS_MAX as u64)
                    .unwrap_or(0) as u32,
                // Absent: true (show).
                presence_cachee: v.get("presence_en_ligne").and_then(Value::as_bool) == Some(false),
                // Absent or unknown: "bulle"; a boolean: true "bulle", false "aucun".
                sons: jeu_sons(v.get("sons_conversation")),
                // Absent: true (show).
                notes_contacts_cachees: v.get("notes_contacts").and_then(Value::as_bool) == Some(false),
                notes_musique: v
                    .get("notes_musique")
                    .and_then(Value::as_str)
                    .map(|n| n.chars().take(128).collect())
                    .unwrap_or_default(),
                notes_musique_format: format_musique(v.get("notes_musique_format")),
                notes_services: services_notes(v.get("notes_services")),
                ordre_services: ordre_services(v.get("ordre_services")),
                personnes: lire_personnes(v.get("personnes")),
                personnes_refus: lire_refus(v.get("personnes_refus")),
                contacts_perso: lire_contacts_perso(v.get("contacts_perso")),
                // Absent: false.
                stories: v.get("stories").and_then(Value::as_bool).unwrap_or(false),
                stories_ouvertes: unir_stories_ouvertes(
                    &v.get("stories_ouvertes")
                        .and_then(Value::as_object)
                        .map(|o| {
                            o.iter()
                                .filter(|(k, _)| k.len() <= 512)
                                .filter_map(|(k, t)| Some((k.clone(), t.as_i64()?)))
                                .collect()
                        })
                        .unwrap_or_default(),
                    &BTreeMap::new(),
                ),
                sourdine: nettoyer_sourdine(
                    &v.get("sourdine")
                        .and_then(Value::as_object)
                        .map(|o| o.iter().filter_map(|(k, t)| Some((k.clone(), t.as_i64()?))).collect())
                        .unwrap_or_default(),
                    maintenant_ms_distant(),
                ),
                spam: nettoyer_spam(
                    &v.get("spam")
                        .and_then(Value::as_object)
                        .map(|o| o.iter().filter_map(|(k, t)| Some((k.clone(), t.as_i64()?))).collect())
                        .unwrap_or_default(),
                ),
                poubelle: nettoyer_poubelle(
                    &v.get("poubelle")
                        .and_then(Value::as_object)
                        .map(|o| o.iter().filter_map(|(k, t)| Some((k.clone(), t.as_i64()?))).collect())
                        .unwrap_or_default(),
                ),
            },
            version: v.get("version")?.as_u64()?,
            id: v.get("id").and_then(Value::as_u64),
            refus: v.get("refus").and_then(Value::as_str).map(str::to_string),
            avec_archives: v.get("archives").is_some_and(Value::is_array),
            avec_privees: v.get("privees").is_some_and(Value::is_array),
            avec_moods: v.get("moods").is_some_and(Value::is_object),
            avec_emojis: v.get("emojis").is_some_and(Value::is_object),
            avec_groupes_auto: v.get("groupes_auto").is_some_and(Value::is_object),
            avec_garder: v.get("garder_archives").is_some_and(Value::is_boolean),
            avec_cacher: v.get("cacher_apres_jours").is_some_and(Value::is_number),
            avec_presence: v.get("presence_en_ligne").is_some_and(Value::is_boolean),
            avec_sons: v.get("sons_conversation").is_some_and(|j| j.is_string() || j.is_boolean()),
            avec_notes: v.get("notes_services").is_some_and(Value::is_array),
            avec_personnes: v.get("personnes").is_some_and(Value::is_array),
            avec_contacts_perso: v.get("contacts_perso").is_some_and(Value::is_object),
            avec_ordre: v.get("ordre_services").is_some_and(Value::is_array),
            avec_stories: v.get("stories").is_some_and(Value::is_boolean),
            avec_sourdine: v.get("sourdine").is_some_and(Value::is_object),
            avec_spam: v.get("spam").is_some_and(Value::is_object),
            avec_poubelle: v.get("poubelle").is_some_and(Value::is_object),
        })
    }
}

/// `personnes` from a frame, leniently (a malformed item is skipped).
pub fn lire_personnes(v: Option<&Value>) -> Vec<Personne> {
    let Some(Value::Array(a)) = v else { return Vec::new() };
    nettoyer_personnes(
        a.iter()
            .filter_map(|p| {
                Some(Personne {
                    id: p.get("id")?.as_str()?.to_string(),
                    convs: p.get("convs")?.as_array()?.iter().filter_map(Value::as_str).map(str::to_string).collect(),
                    principal: p.get("principal").and_then(Value::as_str).unwrap_or_default().to_string(),
                })
            })
            .collect(),
    )
}

/// `personnes_refus` from a frame: pairs `[a, b]`.
pub fn lire_refus(v: Option<&Value>) -> Vec<(String, String)> {
    let Some(Value::Array(a)) = v else { return Vec::new() };
    nettoyer_refus(
        a.iter()
            .filter_map(|p| match p.as_array()?.as_slice() {
                [a, b] => Some((a.as_str()?.to_string(), b.as_str()?.to_string())),
                _ => None,
            })
            .collect(),
    )
}

/// The persons for the wire.
pub fn personnes_json(l: &[Personne]) -> Value {
    json!(l)
}

/// The refusals for the wire: `[[a, b]]`.
pub fn refus_json(l: &[(String, String)]) -> Value {
    Value::Array(l.iter().map(|(a, b)| json!([a, b])).collect())
}

/// A quick emoji is at most 32 bytes (one grapheme, PROTOCOLE.md §5.5).
pub const EMOJI_RAPIDE_MAX: usize = 32;

/// The local copy of the marks, kept in the settings: the lists, the
/// last version received from the server (0: never synced with it) and
/// « changed here, not yet confirmed by the server ».
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct CopieMarques {
    pub listes: Marques,
    pub version: u64,
    pub a_envoyer: bool,
}

/// Syncing the marks with the server (PROTOCOLE.md, §5.5):
/// a single frame in flight at a time; changes made meanwhile
/// go out with the reply. Keeps nothing on disk: [`CopieMarques`] does.
#[derive(Debug, Default)]
pub struct SuiviMarques {
    /// The server gave its state on this connection (replay received).
    synchro: bool,
    /// Our frame awaiting a reply: its id and what it carried.
    en_vol: Option<(u64, Marques)>,
    prochain: u64,
}

impl SuiviMarques {
    /// Everything starts over (server or mode change): we wait for the replay.
    pub fn reinitialiser(&mut self) {
        self.synchro = false;
        self.en_vol = None;
    }

    /// Sending a frame failed: the connection drops, the next replay will decide.
    pub fn envoi_rate(&mut self) {
        self.reinitialiser();
    }

    /// The marks just changed here. Returns the frame to send, if needed now.
    pub fn changement(&mut self, c: &mut CopieMarques) -> Option<Value> {
        c.a_envoyer = true;
        self.pousser(c)
    }

    fn pousser(&mut self, c: &CopieMarques) -> Option<Value> {
        if !self.synchro || self.en_vol.is_some() || !c.a_envoyer {
            return None;
        }
        self.prochain += 1;
        let id = self.prochain;
        self.en_vol = Some((id, c.listes.clone()));
        Some(json!({"marques": {
            "head": c.listes.head,
            "favoris": c.listes.favoris,
            "epingles": c.listes.epingles,
            "archives": c.listes.archives,
            "privees": c.listes.privees,
            "moods": c.listes.moods,
            "emojis": c.listes.emojis,
            "groupes_auto": c.listes.groupes_auto,
            "garder_archives": c.listes.garder_archives,
            "cacher_apres_jours": c.listes.cacher_apres_jours,
            "presence_en_ligne": !c.listes.presence_cachee,
            "sons_conversation": if c.listes.sons.is_empty() { "bulle" } else { c.listes.sons.as_str() },
            "notes_contacts": !c.listes.notes_contacts_cachees,
            "notes_musique": c.listes.notes_musique,
            "notes_musique_format": if c.listes.notes_musique_format.is_empty() { "artiste" } else { c.listes.notes_musique_format.as_str() },
            "notes_services": services_notes_json(&c.listes.notes_services),
            "ordre_services": c.listes.ordre_services,
            "personnes": personnes_json(&c.listes.personnes),
            "personnes_refus": refus_json(&c.listes.personnes_refus),
            "contacts_perso": c.listes.contacts_perso,
            "stories": c.listes.stories,
            "stories_ouvertes": c.listes.stories_ouvertes,
            "sourdine": c.listes.sourdine,
            "spam": c.listes.spam,
            "poubelle": c.listes.poubelle,
            "version": c.version,
            "id": id,
        }}))
    }

    /// News from the server: updates the local copy, and returns the frame
    /// to send back if needed (union, changes made during the send…).
    pub fn recu(&mut self, n: NouvelleMarques, c: &mut CopieMarques) -> Option<Value> {
        let (s, v, id, refus) = match n {
            NouvelleMarques::Coupure => {
                self.reinitialiser();
                return None;
            }
            NouvelleMarques::Recues {
                marques,
                version,
                id,
                refus,
                avec_archives,
                avec_privees,
                avec_moods,
                avec_emojis,
                avec_groupes_auto,
                avec_garder,
                avec_cacher,
                avec_presence,
                avec_sons,
                avec_notes,
                avec_personnes,
                avec_contacts_perso,
                avec_ordre,
                avec_stories,
                avec_sourdine,
                avec_spam,
                avec_poubelle,
            } => {
                // A server older than `archives`: our archives stay ours, never emptied.
                let mut marques = marques;
                if !avec_archives {
                    marques.archives = c.listes.archives.clone();
                }
                // Same for the private ones (server older than `privees`).
                if !avec_privees {
                    marques.privees = c.listes.privees.clone();
                }
                // And for the moods (server older than `moods`).
                if !avec_moods {
                    marques.moods = c.listes.moods.clone();
                }
                // And for the quick emojis (server older than `emojis`).
                if !avec_emojis {
                    marques.emojis = c.listes.emojis.clone();
                }
                // And for automatic grouping (server older than `groupes_auto`).
                if !avec_groupes_auto {
                    marques.groupes_auto = c.listes.groupes_auto.clone();
                }
                // And for `garder_archives` (server older than this setting).
                if !avec_garder {
                    marques.garder_archives = c.listes.garder_archives;
                }
                // And for `cacher_apres_jours`.
                if !avec_cacher {
                    marques.cacher_apres_jours = c.listes.cacher_apres_jours;
                }
                // And for `presence_en_ligne`.
                if !avec_presence {
                    marques.presence_cachee = c.listes.presence_cachee;
                }
                // And for `sons_conversation`.
                if !avec_sons {
                    marques.sons = c.listes.sons.clone();
                }
                // And for the `notes_*` marks (server older than « Quoi de neuf ? »).
                if !avec_notes {
                    marques.notes_contacts_cachees = c.listes.notes_contacts_cachees;
                    marques.notes_musique = c.listes.notes_musique.clone();
                    marques.notes_musique_format = c.listes.notes_musique_format.clone();
                    marques.notes_services = c.listes.notes_services.clone();
                }
                // And for `personnes` (server older than the person card).
                if !avec_personnes {
                    marques.personnes = c.listes.personnes.clone();
                    marques.personnes_refus = c.listes.personnes_refus.clone();
                }
                // And for `contacts_perso` (server older than the card's pencil).
                if !avec_contacts_perso {
                    marques.contacts_perso = c.listes.contacts_perso.clone();
                }
                // And for `ordre_services` (server older than the shared order): ours stays.
                if !avec_ordre {
                    marques.ordre_services = c.listes.ordre_services.clone();
                }
                // And for the stories (server older than §5.15): ours stay.
                if !avec_stories {
                    marques.stories = c.listes.stories;
                    marques.stories_ouvertes = c.listes.stories_ouvertes.clone();
                }
                // And for the mute (server older than it): ours stays.
                if !avec_sourdine {
                    marques.sourdine = c.listes.sourdine.clone();
                }
                // And for the spam (server older than it): ours stays.
                if !avec_spam {
                    marques.spam = c.listes.spam.clone();
                }
                // And for the trash (server older than it): ours stays.
                if !avec_poubelle {
                    marques.poubelle = c.listes.poubelle.clone();
                }
                (marques, version, id, refus)
            }
        };
        self.synchro = true;
        let notre = matches!((&self.en_vol, id), (Some((e, _)), Some(i)) if *e == i);
        if notre {
            let (_, envoyees) = self.en_vol.take().unwrap_or_default();
            c.version = v;
            c.listes = if refus.is_some() {
                // Frame refused (stale version that would have emptied a list):
                // the server's order, then what we have in addition.
                eprintln!("jasette : marques refusées par le serveur ; union avec les siennes");
                Marques::union(&s, &c.listes)
            } else {
                // Accepted: what we changed since, plus what the
                // server added on its side (union done by it).
                Marques::union(&c.listes, &s.moins(&envoyees))
            };
            c.a_envoyer = c.listes != s;
            return self.pousser(c);
        }
        if self.en_vol.is_some() {
            // Another device's broadcast crossed our frame: the
            // reply to ours will give the final state.
            return None;
        }
        if v == 0 {
            // The server has nothing yet: it takes our marks.
            c.version = 0;
            c.a_envoyer = !c.listes.vide();
            return self.pousser(c);
        }
        // The service order chosen here before it was shared, and the
        // server doesn't have one yet: ours goes out (only once; after that
        // the mark is authoritative). See the union, which then takes ours.
        let migrer_ordre = s.ordre_services.is_empty() && !c.listes.ordre_services.is_empty();
        if !c.a_envoyer && c.version > 0 && c.version <= v && !migrer_ordre {
            // Nothing changed here: the server is the source.
            c.listes = s;
            c.version = v;
            return None;
        }
        if c.a_envoyer && c.version == v {
            // Changed here during an outage, and nobody else changed anything.
            return self.pousser(c);
        }
        // First sync with this server, or changed on both sides:
        // union, the server's order first. Nobody loses anything.
        c.listes = Marques::union(&s, &c.listes);
        c.version = v;
        c.a_envoyer = c.listes != s;
        self.pousser(c)
    }
}

// ---------------------------------------------------------------------------
// Small tools
// ---------------------------------------------------------------------------

/// The local cache of a server's files: under JASETTE_MEDIA, otherwise
/// JASETTE_DATA, otherwise (in development) the project's .cache, otherwise
/// ~/.local/share/jasette/distant/<host>.
fn dossier_cache(adresse: &str) -> PathBuf {
    let hote: String = adresse
        .trim()
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '.' || c == '-' { c } else { '_' })
        .collect();
    let base = if let Some(m) = std::env::var_os("JASETTE_MEDIA") {
        PathBuf::from(m)
    } else if let Some(d) = std::env::var_os("JASETTE_DATA") {
        PathBuf::from(d)
    } else if PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache").is_dir() {
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(".cache/media")
    } else {
        let donnees = std::env::var_os("XDG_DATA_HOME")
            .map(PathBuf::from)
            .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".local/share")))
            .unwrap_or_else(|| PathBuf::from("."));
        donnees.join("jasette")
    };
    let d = base.join("distant").join(hote);
    let _ = fs::create_dir_all(&d);
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(&d, fs::Permissions::from_mode(0o700));
    }
    d
}

/// A previously downloaded wallpaper can be displayed before any bridge reconnects.
pub fn photo_en_cache(config: &ConfigServeur, distant: &str) -> Option<PathBuf> {
    let path = dossier_cache(&config.adresse).join(nom_local(distant));
    path.is_file().then_some(path)
}

/// Local name of a server file: SHA-256 of the path, plus its extension.
fn nom_local(distant: &str) -> String {
    let h = hex(&digest::digest(&digest::SHA256, distant.as_bytes()).as_ref()[..16]);
    let ext: String = Path::new(distant)
        .extension()
        .map(|e| e.to_string_lossy().chars().filter(char::is_ascii_alphanumeric).take(8).collect())
        .unwrap_or_default();
    if ext.is_empty() { h } else { format!("{h}.{ext}") }
}

fn sha256_fichier(p: &Path) -> Option<String> {
    let mut f = fs::File::open(p).ok()?;
    let mut ctx = digest::Context::new(&digest::SHA256);
    let mut buf = vec![0u8; 64 << 10];
    loop {
        match f.read(&mut buf) {
            Ok(0) => break,
            Ok(n) => ctx.update(&buf[..n]),
            Err(_) => return None,
        }
    }
    Some(hex(ctx.finish().as_ref()))
}

fn aleatoire<const N: usize>() -> [u8; N] {
    let mut b = [0u8; N];
    let _ = SystemRandom::new().fill(&mut b);
    b
}

fn hex(b: &[u8]) -> String {
    b.iter().map(|o| format!("{o:02x}")).collect()
}

fn de_hex(s: &str) -> Vec<u8> {
    (0..s.len() / 2).filter_map(|i| u8::from_str_radix(s.get(2 * i..2 * i + 2)?, 16).ok()).collect()
}

// ---------------------------------------------------------------------------
// End-to-end test (against a test server, see serveur/PROTOCOLE.md)
// ---------------------------------------------------------------------------

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn nom_et_port_pour_funnel() {
        assert_eq!(nom_dns("Maison.tail1234.ts.net."), Some("maison.tail1234.ts.net".into()));
        assert_eq!(nom_dns("maison.tail1234.ts.net:10000"), Some("maison.tail1234.ts.net".into()));
        assert_eq!(nom_dns("serveur.maison:47800"), Some("serveur.maison".into()));
        assert_eq!(nom_dns("100.64.0.1"), None);
        assert_eq!(nom_dns("100.64.0.1:47800"), None);
        assert_eq!(nom_dns("[fd7a::1]:47800"), None);
        assert_eq!(nom_dns("fd7a::1"), None);
    }

    /// Against a real server opened « sans Tailscale » (TLS and greeting only, nothing sent):
    /// JASETTE_ESSAI_NOM=maison.tail1234.ts.net JASETTE_ESSAI_EMPREINTE=… JASETTE_ESSAI_PORT_FUNNEL=8443 \
    /// cargo test essai_ports_funnel -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_ports_funnel() {
        let nom = std::env::var("JASETTE_ESSAI_NOM").expect("JASETTE_ESSAI_NOM");
        let pin = std::env::var("JASETTE_ESSAI_EMPREINTE").expect("JASETTE_ESSAI_EMPREINTE");
        let port: u16 = std::env::var("JASETTE_ESSAI_PORT_FUNNEL").expect("JASETTE_ESSAI_PORT_FUNNEL").parse().unwrap();
        // Each Funnel port on its own: only the server's is accepted.
        for p in PORTS_FUNNEL {
            let r = accueillir_a(&format!("{nom}:{p}"), Some(&pin), true);
            println!("{p} : {}", r.as_ref().map(|a| a.empreinte.clone()).unwrap_or_else(|e| e.to_string()));
            assert_eq!(r.is_ok(), p == port, "port {p}");
        }
        // The usual port made unreachable: the name alone still finds the server.
        verrou(&DERNIER_PORT).insert(nom.clone(), 443);
        let a = accueillir(&nom, Some(&pin)).map_err(|e| e.to_string()).expect("par le nom seul");
        assert_eq!(a.empreinte, pin);
    }

    #[test]
    fn ports_essayes() {
        // A Tailscale name without a port: 47800 (through Tailscale), then Funnel's ports.
        assert_eq!(
            candidates(" Maison.tail1234.ts.net. "),
            ["maison.tail1234.ts.net:47800", "maison.tail1234.ts.net:443", "maison.tail1234.ts.net:8443", "maison.tail1234.ts.net:10000"]
        );
        // The port that answered last goes first.
        verrou(&DERNIER_PORT).insert("essai.tail1234.ts.net".into(), 8443);
        assert_eq!(candidates("essai.tail1234.ts.net")[..2], ["essai.tail1234.ts.net:8443", "essai.tail1234.ts.net:47800"]);
        // Anything else: itself only.
        for a in ["maison.tail1234.ts.net:8443", "serveur.maison", "100.64.0.1", "100.64.0.1:47800", "[fd7a::1]:47800", "fd7a::1"] {
            assert_eq!(candidates(a), [a]);
        }
    }

    /// JASETTE_ESSAI_ADRESSE=127.0.0.1:47899 JASETTE_ESSAI_CODE=123456 \
    /// cargo test essai_serveur -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_serveur() {
        let adresse = std::env::var("JASETTE_ESSAI_ADRESSE").expect("JASETTE_ESSAI_ADRESSE");
        let code = std::env::var("JASETTE_ESSAI_CODE").expect("JASETTE_ESSAI_CODE");
        let v = verifier_serveur(&adresse, &code).expect("vérification");
        println!("empreinte {} vérification {}", v.empreinte, v.code_verification);
        if let Ok(attendu) = std::env::var("JASETTE_ESSAI_VERIF") {
            assert_eq!(v.code_verification, attendu, "code de vérification");
        }
        // A wrong fingerprint must be refused before anything is sent.
        let faux = "00".repeat(32);
        assert!(jumeler(&adresse, &code, "essai", &faux).unwrap_err().contains("certificat"));
        let config = jumeler(&adresse, &code, "essai", &v.empreinte).expect("jumelage");
        println!("jumelé : {config:?}");
        // The code works only once.
        assert!(jumeler(&adresse, &code, "essai2", &v.empreinte).is_err());

        let google = PontDistant::brancher(&config, "google", true);
        let messenger = PontDistant::brancher(&config, "messenger", true);
        let mut vus_g = Vec::new();
        let mut vus_m = Vec::new();
        let fin = Instant::now() + Duration::from_secs(20);
        while Instant::now() < fin {
            vus_g.extend(google.recevoir());
            vus_m.extend(messenger.recevoir());
            let a = |l: &Vec<Value>, e: &str| l.iter().any(|v| v["ev"] == e);
            if a(&vus_g, "hello") && a(&vus_g, "state") && a(&vus_m, "hello") && a(&vus_m, "state") {
                break;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
        println!("google : {vus_g:?}");
        println!("messenger : {vus_m:?}");
        for (nom, l) in [("google", &vus_g), ("messenger", &vus_m)] {
            assert!(l.iter().any(|v| v["ev"] == "hello"), "{nom} : pas de hello");
            assert!(l.iter().any(|v| v["ev"] == "state" && v["state"] != "connecting"), "{nom} : pas de state");
        }
        // « quit » is ignored: the server's bridge stays alive.
        google.envoyer(&json!({"cmd": "quit"}));

        // Files: a server media, downloaded and rewritten.
        if let Ok(fichier) = std::env::var("JASETTE_ESSAI_FICHIER") {
            let local = google.cx.telecharger(&fichier).expect("téléchargement");
            assert_eq!(fs::read(&local).unwrap(), fs::read(&fichier).unwrap());
            let mut ev = json!({"ev": "avatar", "conv": "x", "path": fichier});
            google.cx.reecrire(&mut ev);
            assert_eq!(ev["path"].as_str().unwrap(), local.to_str().unwrap());
            // Also in a list (the contacts: `items[].path`).
            let mut ev = json!({"ev": "contacts", "items": [{"id": "5145550000", "name": "x", "path": fichier}]});
            google.cx.reecrire(&mut ev);
            assert_eq!(ev["items"][0]["path"].as_str().unwrap(), local.to_str().unwrap());
            // Outside the roots: refused.
            assert!(google.cx.telecharger("/etc/passwd").is_none());
            assert!(google.cx.telecharger(&format!("{fichier}/../../serveur/cle.pem")).is_none());
            // Upload.
            let chemin = google.cx.televerser(Path::new(&fichier)).expect("téléversement");
            println!("déposé : {chemin}");
            assert_eq!(fs::read(&chemin).unwrap(), fs::read(&fichier).unwrap());
        }

        // Custom contacts: the photo kept by the server (`"garder":"contact"`),
        // put in the mark, then copied here by a device that arrives later.
        let mut gardee: Option<String> = None;
        if let Ok(dossier) = std::env::var("JASETTE_ESSAI_DOSSIER") {
            let photo = Path::new(&dossier).join("visage.jpg");
            fs::write(&photo, b"\xff\xd8\xff fausse photo de contact").unwrap();
            let g = google.cx.televerser_garde(&photo, Some("contact")).expect("photo de contact");
            println!("gardée : {g}");
            assert!(g.contains("/contacts/") && g.ends_with(".jpg"), "{g}");
            let marques = json!({"marques": {"contacts_perso": {"123": {"nom": "Maman", "photo": g}}, "version": 0, "id": 1}});
            assert!(google.envoyer_marques(&marques));
            let fin = Instant::now() + Duration::from_secs(5);
            while Instant::now() < fin && !google.recevoir_marques().iter().any(|n| matches!(n, NouvelleMarques::Recues { marques, .. } if marques.contacts_perso.contains_key("123"))) {
                std::thread::sleep(Duration::from_millis(50));
            }
            gardee = Some(g);
        }

        // Replay for a service connected late.
        drop(messenger);
        let messenger = PontDistant::brancher(&config, "messenger", true);
        let fin = Instant::now() + Duration::from_secs(5);
        let mut l = Vec::new();
        while Instant::now() < fin && !l.iter().any(|v: &Value| v["ev"] == "hello") {
            l.extend(messenger.recevoir());
            std::thread::sleep(Duration::from_millis(50));
        }
        assert!(l.iter().any(|v| v["ev"] == "hello"), "rejeu : {l:?}");
        println!("rejeu : {l:?}");
        if let Ok(dossier) = std::env::var("JASETTE_ESSAI_DOSSIER") {
            let photo = Path::new(&dossier).join("visage.jpg");
            let gardee = gardee.expect("photo gardée");
            // Another device (other cache, fresh connection): the photo arrives with the replay.
            drop((google, messenger));
            std::thread::sleep(Duration::from_millis(500));
            unsafe { std::env::set_var("JASETTE_MEDIA", Path::new(&dossier).join("autre-appareil")) };
            let autre = PontDistant::brancher(&config, "google", true);
            let fin = Instant::now() + Duration::from_secs(10);
            let mut locale = None;
            while Instant::now() < fin && locale.is_none() {
                let _ = autre.recevoir_marques();
                locale = autre.photo_locale(&gardee);
                std::thread::sleep(Duration::from_millis(100));
            }
            let locale = locale.expect("photo copiée au rejeu");
            assert!(autre.photos_nouvelles());
            assert_eq!(fs::read(&locale).unwrap(), fs::read(&photo).unwrap());
            println!("photo copiée : {}", locale.display());
        }
    }

    /// Like essai_serveur; during the next 40 s, stop then
    /// restart the server: we should see « reconnecting » then the real state.
    #[test]
    #[ignore]
    fn essai_reconnexion() {
        let adresse = std::env::var("JASETTE_ESSAI_ADRESSE").expect("JASETTE_ESSAI_ADRESSE");
        let code = std::env::var("JASETTE_ESSAI_CODE").expect("JASETTE_ESSAI_CODE");
        let v = verifier_serveur(&adresse, &code).expect("vérification");
        let config = jumeler(&adresse, &code, "reconnexion", &v.empreinte).expect("jumelage");
        let google = PontDistant::brancher(&config, "google", true);
        let mut etats = Vec::new();
        let fin = Instant::now() + Duration::from_secs(40);
        while Instant::now() < fin {
            for ev in google.recevoir() {
                if ev["ev"] == "state" {
                    println!("{:>5.1} s : {}", 40.0 - (fin - Instant::now()).as_secs_f32(), ev["state"]);
                    etats.push(ev["state"].as_str().unwrap_or_default().to_string());
                }
            }
            std::thread::sleep(Duration::from_millis(100));
        }
        let i = etats.iter().position(|e| e == "reconnecting").expect("pas de reconnecting");
        assert!(etats[i..].iter().any(|e| e == "unpaired"), "pas d'état après la reconnexion : {etats:?}");
    }

    // -----------------------------------------------------------------------
    // The marks
    // -----------------------------------------------------------------------

    fn m(head: &[&str], favoris: &[&str], epingles: &[&str]) -> Marques {
        let v = |l: &[&str]| l.iter().map(|x| x.to_string()).collect();
        Marques { head: v(head), favoris: v(favoris), epingles: v(epingles), ..Default::default() }
    }

    fn recues(marques: Marques, version: u64, id: Option<u64>) -> NouvelleMarques {
        NouvelleMarques::Recues { marques, version, id, refus: None,
            avec_archives: true,
            avec_privees: true,
            avec_moods: true,
            avec_emojis: true,
            avec_groupes_auto: true,
            avec_garder: true,
            avec_cacher: true,
            avec_presence: true,
            avec_sons: true,
            avec_notes: true,
            avec_personnes: true,
            avec_contacts_perso: true,
            avec_ordre: true,
            avec_stories: true,
            avec_sourdine: true,
            avec_spam: true,
            avec_poubelle: true,
        }
    }

    fn id_de(t: &Value) -> u64 {
        t["marques"]["id"].as_u64().unwrap()
    }

    #[test]
    fn marques_serveur_vide_recoit_les_locales() {
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a", "b"], &[]), version: 0, a_envoyer: false };
        let t = s.recu(recues(Marques::default(), 0, None), &mut c).expect("envoi");
        assert_eq!(t["marques"]["version"], 0);
        assert_eq!(t["marques"]["favoris"], json!(["a", "b"]));
        // Reply: accepted, version 1.
        assert!(s.recu(recues(m(&[], &["a", "b"], &[]), 1, Some(id_de(&t))), &mut c).is_none());
        assert_eq!(c, CopieMarques { listes: m(&[], &["a", "b"], &[]), version: 1, a_envoyer: false });
    }

    #[test]
    fn marques_premiere_connexion_union_ordre_du_serveur() {
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&["h"], &["b", "x"], &[]), version: 0, a_envoyer: false };
        let t = s.recu(recues(m(&[], &["a", "b"], &["p"]), 4, None), &mut c).expect("union envoyée");
        assert_eq!(c.listes, m(&["h"], &["a", "b", "x"], &["p"]));
        assert_eq!(t["marques"]["version"], 4);
        // Nothing extra locally: we adopt without sending anything.
        let mut s2 = SuiviMarques::default();
        let mut c2 = CopieMarques::default();
        assert!(s2.recu(recues(m(&[], &["a"], &[]), 4, None), &mut c2).is_none());
        assert_eq!(c2, CopieMarques { listes: m(&[], &["a"], &[]), version: 4, a_envoyer: false });
    }

    #[test]
    fn marques_le_serveur_est_la_source() {
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a", "b"], &[]), version: 3, a_envoyer: false };
        // Another device removed « b »: we follow, even toward less.
        assert!(s.recu(recues(m(&[], &["a"], &[]), 4, None), &mut c).is_none());
        assert_eq!(c.listes, m(&[], &["a"], &[]));
        assert_eq!(c.version, 4);
    }

    #[test]
    fn marques_une_trame_en_vol_a_la_fois() {
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a", "b", "c"], &[]), version: 5, a_envoyer: false };
        assert!(s.recu(recues(c.listes.clone(), 5, None), &mut c).is_none());
        c.listes.favoris.retain(|x| x != "b");
        let t1 = s.changement(&mut c).expect("premier envoi");
        c.listes.favoris.retain(|x| x != "c");
        assert!(s.changement(&mut c).is_none(), "attend la réponse");
        // Reply to the first: the second goes out, with the new version.
        let t2 = s.recu(recues(m(&[], &["a", "c"], &[]), 6, Some(id_de(&t1))), &mut c).expect("second envoi");
        assert_eq!(t2["marques"]["version"], 6);
        assert_eq!(t2["marques"]["favoris"], json!(["a"]));
        assert!(s.recu(recues(m(&[], &["a"], &[]), 7, Some(id_de(&t2))), &mut c).is_none());
        assert_eq!(c, CopieMarques { listes: m(&[], &["a"], &[]), version: 7, a_envoyer: false });
    }

    #[test]
    fn marques_archives() {
        // Read and sent like the other lists.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": ["m:1"], "version": 3}));
        assert!(matches!(&n, Some(NouvelleMarques::Recues { marques, avec_archives: true, .. }) if marques.archives == ["m:1"]));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &[], &[]), version: 3, a_envoyer: false };
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert_eq!(c.listes.archives, ["m:1"]);
        c.listes.archives.push("s:2".into());
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["archives"], json!(["m:1", "s:2"]));
        // A server older than `archives` (field missing): ours stay, nothing sent back.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a"], &[]), version: 3, a_envoyer: false };
        c.listes.archives = vec!["m:1".into()];
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "version": 4})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.favoris, ["b"]);
        assert_eq!(c.listes.archives, ["m:1"]);
    }

    #[test]
    fn marques_privees() {
        // The `privees` list comes and goes like the others.
        let n = NouvelleMarques::lire(
            &json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": ["s:1"], "version": 3}),
        );
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert_eq!(c.listes.privees, ["s:1"]);
        c.listes.privees.push("m:2".into());
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["privees"], json!(["s:1", "m:2"]));
        // A server older than `privees`: ours stay, never emptied.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.privees = vec!["s:1".into()];
        let vieux = NouvelleMarques::lire(
            &json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "version": 4}),
        )
        .unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.privees, ["s:1"]);
    }

    #[test]
    fn marques_emojis() {
        // The quick emoji comes and goes; too long (over 32 bytes): ignored.
        let long = "👍".repeat(9);
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {"m:1": "👍", "x:2": "", "w:3": long}, "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert_eq!(c.listes.emojis.len(), 1);
        c.listes.emojis.insert("s:1".into(), "❤️".into());
        c.listes.emojis.remove("m:1");
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["emojis"], json!({"s:1": "❤️"}));
        // A server older than `emojis`: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.emojis.insert("s:1".into(), "🔥".into());
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [], "moods": {}, "version": 4})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.emojis.get("s:1").map(String::as_str), Some("🔥"));
        // Union: the first wins for the same id.
        let mut a = Marques::default();
        a.emojis.insert("k".into(), "👍".into());
        let mut b = Marques::default();
        b.emojis.insert("k".into(), "🎉".into());
        b.emojis.insert("j".into(), "🌹".into());
        let u = Marques::union(&a, &b);
        assert_eq!(u.emojis.get("k").map(String::as_str), Some("👍"));
        assert_eq!(u.emojis.len(), 2);
    }

    #[test]
    fn marques_groupes_auto() {
        // Received: only known values remain.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "groupes_auto": {"12345": "codes", "t:7": "aucun", "m:1": "pub", "x:2": "", "w:3": "rdv", "s:4": "argent"}, "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert_eq!(c.listes.groupes_auto.len(), 4);
        assert_eq!(c.listes.groupes_auto.get("s:4").map(String::as_str), Some("argent"));
        assert_eq!(c.listes.groupes_auto.get("t:7").map(String::as_str), Some("aucun"));
        // A correction goes out with the other marks.
        c.listes.groupes_auto.insert("12345".into(), "aucun".into());
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["groupes_auto"], json!({"12345": "aucun", "t:7": "aucun", "w:3": "rdv", "s:4": "argent"}));
        // A server older than `groupes_auto`: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.groupes_auto.insert("s:1".into(), "promos".into());
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [], "version": 4})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.groupes_auto.get("s:1").map(String::as_str), Some("promos"));
        // Union: the first wins for the same id.
        let mut a = Marques::default();
        a.groupes_auto.insert("k".into(), "codes".into());
        let mut b = Marques::default();
        b.groupes_auto.insert("k".into(), "aucun".into());
        b.groupes_auto.insert("j".into(), "avis".into());
        let u = Marques::union(&a, &b);
        assert_eq!(u.groupes_auto.get("k").map(String::as_str), Some("codes"));
        assert_eq!(u.groupes_auto.len(), 2);
    }

    #[test]
    fn marques_personnes() {
        let p1 = Personne { id: "p1".into(), convs: vec!["123".into(), "m:9".into()], principal: "123".into() };
        // Received: cleaned (malformed item skipped, refusal sorted).
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "personnes": [{"id": "p1", "convs": ["123", "m:9"], "principal": "123"}, {"id": 4}, {"id": "p2", "convs": ["x"]}],
            "personnes_refus": [["m:9", "123"], ["a"]], "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 2, ..Default::default() };
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert_eq!(c.listes.personnes, vec![p1.clone()]);
        assert_eq!(c.listes.personnes_refus, vec![("123".to_string(), "m:9".to_string())]);
        // Changed here: sent, as lists.
        c.listes.personnes_refus.clear();
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["personnes"][0]["convs"], json!(["123", "m:9"]));
        assert_eq!(t["marques"]["personnes_refus"], json!([]));
        // A server older than `personnes`: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.personnes = vec![p1.clone()];
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [], "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.personnes, vec![p1.clone()]);
        assert!(!c.listes.vide());
        // Union: same id, ours wins; a conversation in a single person.
        let a = Marques { personnes: vec![p1.clone()], ..Default::default() };
        let b = Marques {
            personnes: vec![
                Personne { id: "p1".into(), convs: vec!["123".into(), "i:4".into()], principal: String::new() },
                Personne { id: "p3".into(), convs: vec!["m:9".into(), "w:1".into(), "t:2".into()], principal: String::new() },
            ],
            ..Default::default()
        };
        let u = Marques::union(&a, &b);
        assert_eq!(u.personnes.len(), 2);
        assert_eq!(u.personnes[0], p1);
        assert_eq!(u.personnes[1].convs, vec!["w:1".to_string(), "t:2".into()]);
    }

    #[test]
    fn marques_garder_archives() {
        // Missing from an up-to-date server's replay? It always sends it; false by default.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": ["m:1"], "privees": [],
            "moods": {}, "emojis": {}, "garder_archives": false, "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert!(!c.listes.garder_archives);
        // Enabled here: sent.
        c.listes.garder_archives = true;
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["garder_archives"], json!(true));
        // Enabled elsewhere: received.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "garder_archives": true, "version": 5}));
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert!(c.listes.garder_archives);
        // A server older than `garder_archives`: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.garder_archives = true;
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert!(c.listes.garder_archives);
        // Only setting set: it's not « empty », the new server receives it.
        assert!(!c.listes.vide());
    }

    #[test]
    fn marques_presence_en_ligne() {
        // Absent: true (show); sent as is.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "presence_en_ligne": false, "version": 5}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert!(c.listes.presence_cachee);
        // No `sons_conversation` in this frame: the default stays.
        assert_eq!(c.listes.sons, "");
        c.listes.presence_cachee = false;
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["presence_en_ligne"], json!(true));
        // A server older than `presence_en_ligne`: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.presence_cachee = true;
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert!(c.listes.presence_cachee);
        assert!(!c.listes.vide());
        // The default (show): empty.
        assert!(Marques::default().vide());
    }

    #[test]
    fn marques_sons_conversation() {
        assert_eq!(jeu_sons(None), "");
        assert_eq!(jeu_sons(Some(&json!("bois"))), "bois");
        assert_eq!(jeu_sons(Some(&json!("klaxon"))), "");
        assert_eq!(jeu_sons(Some(&json!(true))), "");
        assert_eq!(jeu_sons(Some(&json!(false))), "aucun");
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "sons_conversation": "verre", "version": 5}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert_eq!(c.listes.sons, "verre");
        c.listes.sons = String::new();
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["sons_conversation"], json!("bulle"));
        // A server older than `sons_conversation`: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.sons = "aucun".into();
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.sons, "aucun");
    }

    #[test]
    fn marques_notes() {
        // Received: specific services, music on one device, contacts' notes hidden.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "notes_contacts": false, "notes_musique": "portable",
            "notes_services": ["instagram", "telegram", "instagram"], "notes_musique_format": "genre", "version": 5}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert!(c.listes.notes_contacts_cachees);
        assert_eq!(c.listes.notes_musique, "portable");
        assert_eq!(c.listes.notes_musique_format, "genre");
        assert_eq!(c.listes.notes_services, vec!["instagram".to_string(), "telegram".to_string()]);
        // Re-checking « Tout »: ["tout"] on the wire.
        c.listes.notes_services.clear();
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["notes_services"], json!(["tout"]));
        assert_eq!(t["marques"]["notes_contacts"], json!(false));
        assert_eq!(format_musique(Some(&json!("klaxon"))), "");
        assert_eq!(services_notes(Some(&json!(["whatsapp", "tout"]))), Vec::<String>::new());
        // A server older than notes: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.notes_services = vec!["bluesky".into()];
        c.listes.notes_musique = "bureau".into();
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.notes_services, vec!["bluesky".to_string()]);
        assert_eq!(c.listes.notes_musique, "bureau");
    }

    #[test]
    fn marques_cacher_apres_jours() {
        // Received from the server.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "garder_archives": false, "cacher_apres_jours": 30, "version": 5}));
        assert!(s.recu(n.unwrap(), &mut c).is_none());
        assert_eq!(c.listes.cacher_apres_jours, 30);
        // Changed here: sent.
        c.listes.cacher_apres_jours = 365;
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["cacher_apres_jours"], json!(365));
        // A server older than this setting: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.cacher_apres_jours = 7;
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [],
            "moods": {}, "emojis": {}, "garder_archives": false, "version": 5})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.cacher_apres_jours, 7);
        assert!(!c.listes.vide());
        // An absurd value: 0.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "cacher_apres_jours": -3, "version": 5})).unwrap();
        let NouvelleMarques::Recues { marques, .. } = n else { panic!() };
        assert_eq!(marques.cacher_apres_jours, 0);
    }

    #[test]
    fn marques_moods() {
        // The moods come and go; an object, never null.
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "moods": {"m:1": "amour", "x:2": ""}, "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert_eq!(c.listes.moods.len(), 1);
        c.listes.moods.insert("s:1".into(), "ocean".into());
        c.listes.moods.remove("m:1");
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["moods"], json!({"s:1": "ocean"}));
        // A server older than `moods`: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.moods.insert("s:1".into(), "menthe".into());
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [], "version": 4})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.moods.get("s:1").map(String::as_str), Some("menthe"));
        // Union: the first wins for the same id.
        let mut a = Marques::default();
        a.moods.insert("k".into(), "amour".into());
        let mut b = Marques::default();
        b.moods.insert("k".into(), "soleil".into());
        b.moods.insert("j".into(), "nuit".into());
        let u = Marques::union(&a, &b);
        assert_eq!(u.moods.get("k").map(String::as_str), Some("amour"));
        assert_eq!(u.moods.len(), 2);
    }

    #[test]
    fn marques_contacts_perso() {
        // Received from the server, cleaned (empty entry removed, name trimmed).
        let n = NouvelleMarques::lire(&json!({"head": [], "favoris": [], "epingles": [], "archives": [], "privees": [],
            "contacts_perso": {"123": {"nom": " Maman ", "photo": "/srv/media/contacts/ab.jpg", "google": true}, "m:9": {}, "x": 3},
            "version": 3}));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques::default();
        s.recu(n.unwrap(), &mut c);
        assert_eq!(c.listes.contacts_perso.len(), 1);
        let e = &c.listes.contacts_perso["123"];
        assert_eq!((e.nom.as_str(), e.photo.as_str(), e.google), ("Maman", "/srv/media/contacts/ab.jpg", true));
        // Changed here (« Rétablir » and a new one): the whole object goes out.
        c.listes.contacts_perso.remove("123");
        c.listes.contacts_perso.insert("w:1".into(), ContactPerso { nom: "Steph".into(), ..Default::default() });
        let t = s.changement(&mut c).expect("envoi");
        assert_eq!(t["marques"]["contacts_perso"], json!({"w:1": {"nom": "Steph"}}));
        // A server older than `contacts_perso`: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { version: 4, ..Default::default() };
        c.listes.contacts_perso.insert("w:1".into(), ContactPerso { nom: "Steph".into(), ..Default::default() });
        let vieux = NouvelleMarques::lire(&json!({"head": [], "favoris": ["b"], "epingles": [], "archives": [], "privees": [], "version": 4})).unwrap();
        assert!(s.recu(vieux, &mut c).is_none());
        assert_eq!(c.listes.contacts_perso["w:1"].nom, "Steph");
        assert!(!c.listes.vide());
        // Union: the first wins for the same id, the other adds its own.
        let mut a = Marques::default();
        a.contacts_perso.insert("k".into(), ContactPerso { nom: "A".into(), ..Default::default() });
        let mut b = Marques::default();
        b.contacts_perso.insert("k".into(), ContactPerso { nom: "B".into(), ..Default::default() });
        b.contacts_perso.insert("j".into(), ContactPerso { photo: "/p.jpg".into(), ..Default::default() });
        let u = Marques::union(&a, &b);
        assert_eq!(u.contacts_perso["k"].nom, "A");
        assert_eq!(u.contacts_perso.len(), 2);
        // Cleaning like the server.
        let mut m = BTreeMap::new();
        m.insert("a".to_string(), ContactPerso { nom: "x\ny".into(), photo: "/p".into(), google: false });
        m.insert("b".to_string(), ContactPerso { nom: "é".repeat(200), ..Default::default() });
        let m = nettoyer_contacts_perso(m);
        assert_eq!(m.len(), 1);
        assert_eq!(m["a"].nom, "");
    }

    #[test]
    fn marques_hors_ligne() {
        // Changed during an outage, nobody else: the local copy goes out as is.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a", "b"], &[]), version: 5, a_envoyer: false };
        c.listes.favoris.clear();
        assert!(s.changement(&mut c).is_none(), "pas branché");
        let t = s.recu(recues(m(&[], &["a", "b"], &[]), 5, None), &mut c).expect("envoi");
        assert_eq!(t["marques"]["favoris"], json!([]));
        assert_eq!(t["marques"]["version"], 5);
        // Changed here and elsewhere: union.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: m(&[], &["a", "x"], &[]), version: 5, a_envoyer: true };
        let t = s.recu(recues(m(&[], &["a", "y"], &[]), 6, None), &mut c).expect("union");
        assert_eq!(t["marques"]["favoris"], json!(["a", "y", "x"]));
        // Server refusal: union with its own.
        let id = id_de(&t);
        let r = NouvelleMarques::Recues {
            marques: m(&[], &["z"], &[]),
            version: 9,
            id: Some(id),
            refus: Some("non".into()),
            avec_archives: true,
            avec_privees: true,
            avec_moods: true,
            avec_emojis: true,
            avec_groupes_auto: true,
            avec_garder: true,
            avec_cacher: true,
            avec_presence: true,
            avec_sons: true,
            avec_notes: true,
            avec_personnes: true,
            avec_contacts_perso: true,
            avec_ordre: true,
            avec_stories: true,
            avec_sourdine: true,
            avec_spam: true,
            avec_poubelle: true,
        };
        let t = s.recu(r, &mut c).expect("renvoi");
        assert_eq!(t["marques"]["favoris"], json!(["z", "a", "y", "x"]));
        assert_eq!(t["marques"]["version"], 9);
        // An outage: nothing in flight anymore, we wait for the replay.
        s.recu(NouvelleMarques::Coupure, &mut c);
        assert!(s.changement(&mut c).is_none());
    }

    /// The stories: read, sent, and `stories_ouvertes` merged (the latest
    /// time) and purged after 48 h; an older server: ours stay.
    #[test]
    fn marques_stories() {
        let maint = maintenant_ms_distant();
        let v = json!({"head": [], "favoris": [], "epingles": [], "version": 3, "stories": true,
            "stories_ouvertes": {"i:1": maint, "i:2": maint - STORIES_OUVERTES_DUREE_MS - 1, "": maint}});
        let Some(NouvelleMarques::Recues { marques, avec_stories: true, .. }) = NouvelleMarques::lire(&v) else { panic!("non lue") };
        assert!(marques.stories);
        assert_eq!(marques.stories_ouvertes.len(), 1);
        let a = BTreeMap::from([("i:1".to_string(), maint - 10), ("m:3".to_string(), maint)]);
        let b = BTreeMap::from([("i:1".to_string(), maint)]);
        let u = unir_stories_ouvertes(&a, &b);
        assert_eq!(u.get("i:1"), Some(&maint));
        assert_eq!(u.len(), 2);
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { stories: true, stories_ouvertes: b.clone(), ..m(&[], &["a"], &[]) }, version: 0, a_envoyer: false };
        // The server has nothing yet (version 0): it takes ours.
        let t = s.recu(recues(Marques::default(), 0, None), &mut c).expect("trame");
        assert_eq!(t["marques"]["stories"], json!(true));
        assert_eq!(t["marques"]["stories_ouvertes"]["i:1"], json!(maint));
        // A server older than stories: ours stay.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { stories: true, stories_ouvertes: b.clone(), ..m(&[], &["a"], &[]) }, version: 2, a_envoyer: false };
        let vieux = json!({"head": [], "favoris": ["a"], "epingles": [], "version": 2});
        let Some(n) = NouvelleMarques::lire(&vieux) else { panic!("non lue") };
        s.recu(n, &mut c);
        assert!(c.listes.stories);
        assert_eq!(c.listes.stories_ouvertes, b);
    }

    /// The mute: read without expired ones, sent, re-enabled (the key goes away),
    /// merged; an older server: ours stays.
    #[test]
    fn marques_sourdine() {
        let maint = maintenant_ms_distant();
        let v = json!({"head": [], "favoris": [], "epingles": [], "version": 3,
            "sourdine": {"m:1": 0, "w:2": maint + 3_600_000, "i:3": maint - 1, "": 0}});
        let Some(NouvelleMarques::Recues { marques, avec_sourdine: true, .. }) = NouvelleMarques::lire(&v) else { panic!("non lue") };
        assert_eq!(marques.sourdine, BTreeMap::from([("m:1".to_string(), 0), ("w:2".to_string(), maint + 3_600_000)]));
        // Re-enabled here: the key disappears from the frame.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { sourdine: marques.sourdine.clone(), ..m(&[], &["a"], &[]) }, version: 3, a_envoyer: false };
        assert!(s.recu(recues(Marques { sourdine: marques.sourdine.clone(), ..m(&[], &["a"], &[]) }, 3, None), &mut c).is_none());
        c.listes.sourdine.remove("m:1");
        let t = s.changement(&mut c).expect("trame");
        assert_eq!(t["marques"]["sourdine"], json!({"w:2": maint + 3_600_000}));
        // The union: the entries of `dabord` win, the expired ones drop.
        let a = Marques { sourdine: BTreeMap::from([("k".to_string(), 0), ("vieille".to_string(), maint - 5)]), ..Default::default() };
        let b = Marques { sourdine: BTreeMap::from([("k".to_string(), maint + 9_000), ("j".to_string(), 0)]), ..Default::default() };
        let u = Marques::union(&a, &b);
        assert_eq!(u.sourdine, BTreeMap::from([("k".to_string(), 0), ("j".to_string(), 0)]));
        // A server older than the mute: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { sourdine: BTreeMap::from([("k".to_string(), 0)]), ..m(&[], &["a"], &[]) }, version: 2, a_envoyer: false };
        let Some(n) = NouvelleMarques::lire(&json!({"head": [], "favoris": ["a"], "epingles": [], "version": 2})) else { panic!("non lue") };
        s.recu(n, &mut c);
        assert_eq!(c.listes.sourdine.get("k"), Some(&0));
    }

    /// The trash: read (positive: in it; negative: emptied), sent, put back
    /// (the key goes away), merged; a server older than it leaves ours alone.
    #[test]
    fn marques_poubelle() {
        let v = json!({"head": [], "favoris": ["a"], "epingles": [], "version": 3,
            "poubelle": {"15145550000": 1_764_370_800_000_i64, "m:1": -5, "": 1, "w:2": 0}});
        let Some(NouvelleMarques::Recues { marques, avec_poubelle: true, .. }) = NouvelleMarques::lire(&v) else { panic!("non lue") };
        assert_eq!(marques.poubelle, BTreeMap::from([("15145550000".to_string(), 1_764_370_800_000), ("m:1".to_string(), -5)]));
        let a = Marques { poubelle: BTreeMap::from([("k".to_string(), -9)]), ..Default::default() };
        let b = Marques { poubelle: BTreeMap::from([("k".to_string(), 1), ("j".to_string(), 2)]), ..Default::default() };
        assert_eq!(Marques::union(&a, &b).poubelle, BTreeMap::from([("k".to_string(), -9), ("j".to_string(), 2)]));
        let vieux = json!({"head": [], "favoris": ["a"], "epingles": [], "version": 3});
        assert!(matches!(NouvelleMarques::lire(&vieux), Some(NouvelleMarques::Recues { avec_poubelle: false, .. })));
    }

    /// The spam: read, sent, removed (« Ce n'est pas du spam »: the key goes away),
    /// merged; an older server: ours stays.
    #[test]
    fn marques_spam() {
        let v = json!({"head": [], "favoris": [], "epingles": [], "version": 3,
            "spam": {"15145550000": 1_764_370_800_000_i64, "m:1": 5, "": 1, "w:2": -3}});
        let Some(NouvelleMarques::Recues { marques, avec_spam: true, .. }) = NouvelleMarques::lire(&v) else { panic!("non lue") };
        assert_eq!(marques.spam, BTreeMap::from([("15145550000".to_string(), 1_764_370_800_000), ("m:1".to_string(), 5)]));
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { spam: marques.spam.clone(), ..m(&[], &["a"], &[]) }, version: 3, a_envoyer: false };
        assert!(s.recu(recues(Marques { spam: marques.spam.clone(), ..m(&[], &["a"], &[]) }, 3, None), &mut c).is_none());
        c.listes.spam.remove("m:1");
        let t = s.changement(&mut c).expect("trame");
        assert_eq!(t["marques"]["spam"], json!({"15145550000": 1_764_370_800_000_i64}));
        let a = Marques { spam: BTreeMap::from([("k".to_string(), 9)]), ..Default::default() };
        let b = Marques { spam: BTreeMap::from([("k".to_string(), 1), ("j".to_string(), 2)]), ..Default::default() };
        assert_eq!(Marques::union(&a, &b).spam, BTreeMap::from([("k".to_string(), 9), ("j".to_string(), 2)]));
        // A server older than spam: ours stays.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { spam: BTreeMap::from([("k".to_string(), 4)]), ..m(&[], &["a"], &[]) }, version: 2, a_envoyer: false };
        let Some(n) = NouvelleMarques::lire(&json!({"head": [], "favoris": ["a"], "epingles": [], "version": 2})) else { panic!("non lue") };
        s.recu(n, &mut c);
        assert_eq!(c.listes.spam.get("k"), Some(&4));
    }

    fn ordre(l: &[&str]) -> Vec<String> {
        l.iter().map(|x| x.to_string()).collect()
    }

    /// The service order chosen before sharing: sent once to the
    /// server that has none; after that, the server's mark is authoritative.
    #[test]
    fn marques_ordre_services_migration() {
        let mut s = SuiviMarques::default();
        let local = Marques { ordre_services: ordre(&["signal", "google"]), ..m(&[], &["a"], &[]) };
        let mut c = CopieMarques { listes: local.clone(), version: 5, a_envoyer: false };
        // The server (already synced, version 6) has no order: ours goes out.
        let t = s.recu(recues(m(&[], &["a", "b"], &[]), 6, None), &mut c).expect("migration");
        assert_eq!(t["marques"]["ordre_services"], json!(["signal", "google"]));
        assert_eq!(t["marques"]["favoris"], json!(["a", "b"]));
        assert_eq!(t["marques"]["version"], 6);
        let accepte = Marques { ordre_services: ordre(&["signal", "google"]), ..m(&[], &["a", "b"], &[]) };
        assert!(s.recu(recues(accepte.clone(), 7, Some(id_de(&t))), &mut c).is_none());
        assert_eq!(c, CopieMarques { listes: accepte, version: 7, a_envoyer: false });
        // Another device changes the order: the mark is authoritative, nothing goes back out.
        let autre = Marques { ordre_services: ordre(&["x", "signal"]), ..m(&[], &["a", "b"], &[]) };
        assert!(s.recu(recues(autre.clone(), 8, None), &mut c).is_none());
        assert_eq!(c.listes.ordre_services, ordre(&["x", "signal"]));
        // Changed here: the whole order goes out.
        c.listes.ordre_services = ordre(&["signal", "x"]);
        let t = s.changement(&mut c).expect("changement");
        assert_eq!(t["marques"]["ordre_services"], json!(["signal", "x"]));
    }

    /// The server already has an order: it replaces the local order, no union.
    #[test]
    fn marques_ordre_services_du_serveur() {
        let mut s = SuiviMarques::default();
        let local = Marques { ordre_services: ordre(&["signal"]), ..Default::default() };
        let mut c = CopieMarques { listes: local, version: 3, a_envoyer: false };
        let serveur = Marques { ordre_services: ordre(&["x", "google"]), ..Default::default() };
        assert!(s.recu(recues(serveur, 4, None), &mut c).is_none());
        assert_eq!(c.listes.ordre_services, ordre(&["x", "google"]));
        // First connection (union): the server's order wins too.
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { ordre_services: ordre(&["signal"]), ..m(&[], &["z"], &[]) }, version: 0, a_envoyer: true };
        let serveur = Marques { ordre_services: ordre(&["x"]), ..m(&[], &["a"], &[]) };
        let t = s.recu(recues(serveur, 4, None), &mut c).expect("union");
        assert_eq!(t["marques"]["ordre_services"], json!(["x"]));
        assert_eq!(t["marques"]["favoris"], json!(["a", "z"]));
    }

    /// A server older than `ordre_services`: the local order stays, for this device only.
    #[test]
    fn marques_ordre_services_ancien_serveur() {
        let mut s = SuiviMarques::default();
        let mut c = CopieMarques { listes: Marques { ordre_services: ordre(&["signal"]), ..Default::default() }, version: 3, a_envoyer: false };
        let v = json!({"head": [], "favoris": ["a"], "epingles": [], "version": 4});
        let n = NouvelleMarques::lire(&v).expect("lue");
        assert!(matches!(n, NouvelleMarques::Recues { avec_ordre: false, .. }));
        assert!(s.recu(n, &mut c).is_none());
        assert_eq!(c.listes.ordre_services, ordre(&["signal"]));
        assert_eq!(c.listes.favoris, ordre(&["a"]));
        // Read from an up-to-date server: cleaned as by the server.
        let v = json!({"head": [], "favoris": [], "epingles": [], "version": 4, "ordre_services": ["x", "", "x", 3, "google"]});
        let Some(NouvelleMarques::Recues { marques, avec_ordre: true, .. }) = NouvelleMarques::lire(&v) else { panic!("non lue") };
        assert_eq!(marques.ordre_services, ordre(&["x", "google"]));
    }

    /// A device connected to the test server, with its copy of the marks.
    struct Appareil {
        nom: &'static str,
        pont: PontDistant,
        suivi: SuiviMarques,
        copie: CopieMarques,
    }

    impl Appareil {
        fn brancher(nom: &'static str, config: &ConfigServeur, copie: CopieMarques) -> Self {
            Self { nom, pont: PontDistant::brancher(config, "google", true), suivi: SuiviMarques::default(), copie }
        }

        /// Processes what arrived, for `ms` milliseconds.
        fn pomper(&mut self, ms: u64) {
            let fin = Instant::now() + Duration::from_millis(ms);
            while Instant::now() < fin {
                let _ = self.pont.recevoir();
                for n in self.pont.recevoir_marques() {
                    println!("{} reçoit {n:?}", self.nom);
                    if let Some(t) = self.suivi.recu(n, &mut self.copie) {
                        println!("{} envoie {t}", self.nom);
                        assert!(self.pont.envoyer_marques(&t));
                    }
                }
                std::thread::sleep(Duration::from_millis(20));
            }
        }

        fn changer(&mut self, f: impl FnOnce(&mut Marques)) {
            f(&mut self.copie.listes);
            if let Some(t) = self.suivi.changement(&mut self.copie) {
                println!("{} envoie {t}", self.nom);
                assert!(self.pont.envoyer_marques(&t));
            }
        }
    }

    /// Pairs a device with the test server: `--jumeler` run here, with
    /// the same JASETTE_DATA as the server.
    fn jumeler_essai(adresse: &str, nom: &str) -> ConfigServeur {
        let bin = std::env::var("JASETTE_ESSAI_SERVEUR").expect("JASETTE_ESSAI_SERVEUR");
        let sortie = std::process::Command::new(bin).arg("--jumeler").output().expect("--jumeler");
        let texte = String::from_utf8_lossy(&sortie.stdout);
        let code: String = texte
            .lines()
            .find(|l| l.starts_with("Code de jumelage"))
            .map(|l| l.chars().filter(char::is_ascii_digit).collect())
            .expect("code");
        let v = verifier_serveur(adresse, &code).expect("vérification");
        jumeler(adresse, &code, nom, &v.empreinte).expect("jumelage")
    }

    fn marques_du_serveur() -> Value {
        let d = std::env::var("JASETTE_DATA").expect("JASETTE_DATA");
        serde_json::from_str(&fs::read_to_string(Path::new(&d).join("serveur/marques.json")).unwrap()).unwrap()
    }

    /// Pairs a « bureau » (desktop) with the test server and writes its reglages.json
    /// (client mode, with favorites) into JASETTE_ESSAI_BUREAU, to run
    /// the real interface on it.
    #[test]
    #[ignore]
    fn essai_config_bureau() {
        let adresse = std::env::var("JASETTE_ESSAI_ADRESSE").expect("JASETTE_ESSAI_ADRESSE");
        let dossier = PathBuf::from(std::env::var("JASETTE_ESSAI_BUREAU").expect("JASETTE_ESSAI_BUREAU"));
        let cfg = jumeler_essai(&adresse, "bureau-ui");
        fs::create_dir_all(&dossier).unwrap();
        let r = json!({
            "mode_serveur": "client", "serveur": cfg, "notifications": false,
            "etoiles": ["f1", "m:f2", "i:f3"], "favoris": ["h1"], "epingles": [],
        });
        fs::write(dossier.join("reglages.json"), serde_json::to_string_pretty(&r).unwrap()).unwrap();
    }

    /// Against a test server (see the test in .cache/essai-marques):
    /// JASETTE_DATA=… JASETTE_ESSAI_ADRESSE=127.0.0.1:PORT JASETTE_ESSAI_SERVEUR=…/jasette-serveur \
    /// cargo test essai_marques -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_marques() {
        let adresse = std::env::var("JASETTE_ESSAI_ADRESSE").expect("JASETTE_ESSAI_ADRESSE");
        let cfg_a = jumeler_essai(&adresse, "bureau");
        let cfg_b = jumeler_essai(&adresse, "fold");
        let cfg_c = jumeler_essai(&adresse, "neuf");

        // 1. The desktop already has favorites; the server has nothing: they go up.
        let favoris_bureau = ["a1", "a2", "a3", "m:a4", "i:a5"];
        let mut a = Appareil::brancher(
            "bureau",
            &cfg_a,
            CopieMarques { listes: m(&[], &favoris_bureau, &[]), version: 0, a_envoyer: false },
        );
        a.pomper(1500);
        assert_eq!(a.copie.version, 1, "{:?}", a.copie);
        assert_eq!(marques_du_serveur()["favoris"], json!(favoris_bureau));
        assert_eq!(marques_du_serveur()["version"], 1);

        // 2. The Fold has its own: union, the server's order first; broadcast to the desktop.
        let mut b = Appareil::brancher(
            "fold",
            &cfg_b,
            CopieMarques { listes: m(&["b1"], &["a2", "b2"], &["e1"]), version: 0, a_envoyer: false },
        );
        b.pomper(1500);
        a.pomper(500);
        let attendu = m(&["b1"], &["a1", "a2", "a3", "m:a4", "i:a5", "b2"], &["e1"]);
        assert_eq!(b.copie.listes, attendu);
        assert_eq!(a.copie.listes, attendu, "diffusion");
        assert_eq!(a.copie.version, 2);
        assert_eq!(b.copie.version, 2);

        // 3. A fresh device (nothing): it takes everything, without sending anything.
        let mut c = Appareil::brancher("neuf", &cfg_c, CopieMarques::default());
        c.pomper(1500);
        assert_eq!(c.copie.listes, attendu);
        assert_eq!(marques_du_serveur()["version"], 2);

        // 4. A removal and a reordering, everywhere.
        a.changer(|l| l.favoris.retain(|x| x != "a3"));
        a.pomper(500);
        a.changer(|l| l.favoris.swap(0, 1));
        a.pomper(500);
        b.pomper(500);
        c.pomper(500);
        let attendu = m(&["b1"], &["a2", "a1", "m:a4", "i:a5", "b2"], &["e1"]);
        for x in [&a, &b, &c] {
            assert_eq!(x.copie.listes, attendu, "{}", x.nom);
            assert_eq!(x.copie.version, 4, "{}", x.nom);
        }

        // 5. Safeguard: empty lists from a stale version are refused.
        let brute = json!({"marques": {"head": [], "favoris": [], "epingles": [], "version": 1, "id": 999}});
        assert!(c.pont.envoyer_marques(&brute));
        std::thread::sleep(Duration::from_millis(500));
        let reponses = c.pont.recevoir_marques();
        println!("refus : {reponses:?}");
        assert!(reponses.iter().any(|n| matches!(n,
            NouvelleMarques::Recues { id: Some(999), refus: Some(_), version: 4, marques, .. } if *marques == attendu)));
        assert_eq!(marques_du_serveur()["version"], 4);
        assert_eq!(marques_du_serveur()["favoris"], json!(["a2", "a1", "m:a4", "i:a5", "b2"]));
        // A non-empty stale version: union, nothing is lost.
        let brute = json!({"marques": {"head": ["b1"], "favoris": ["z"], "epingles": ["e1"], "version": 1, "id": 1000}});
        assert!(c.pont.envoyer_marques(&brute));
        std::thread::sleep(Duration::from_millis(500));
        assert_eq!(marques_du_serveur()["favoris"], json!(["z", "a2", "a1", "m:a4", "i:a5", "b2"]));
        assert_eq!(marques_du_serveur()["version"], 5);
        a.pomper(300);
        b.pomper(300);
        c.pomper(300);
        a.changer(|l| l.favoris.retain(|x| x != "z"));
        a.pomper(500);
        b.pomper(300);
        c.pomper(300);

        // 6. Emptying a list on purpose, up to date: accepted and broadcast.
        a.changer(|l| l.head.clear());
        a.pomper(500);
        b.pomper(500);
        c.pomper(500);
        assert_eq!(marques_du_serveur()["head"], json!([]));
        assert!(b.copie.listes.head.is_empty() && c.copie.listes.head.is_empty());
        let v = a.copie.version;
        assert_eq!(b.copie.version, v);

        // 7. Replay: the Fold disconnects, changes offline; the desktop too.
        let copie_b = b.copie.clone();
        drop(b);
        std::thread::sleep(Duration::from_millis(300));
        a.changer(|l| l.favoris.push("y".into()));
        a.pomper(500);
        let mut copie_b = copie_b;
        copie_b.listes.favoris.push("x".into());
        copie_b.a_envoyer = true;
        let mut b = Appareil::brancher("fold", &cfg_b, copie_b);
        b.pomper(1500);
        a.pomper(500);
        c.pomper(500);
        for x in [&a, &b, &c] {
            assert!(x.copie.listes.favoris.contains(&"x".to_string()), "{} : x", x.nom);
            assert!(x.copie.listes.favoris.contains(&"y".to_string()), "{} : y", x.nom);
            assert_eq!(x.copie.listes, a.copie.listes, "{}", x.nom);
        }
        // An up-to-date device that reconnects receives the replay and changes nothing.
        let copie_c = c.copie.clone();
        drop(c);
        std::thread::sleep(Duration::from_millis(300));
        let mut c = Appareil::brancher("neuf", &cfg_c, copie_c.clone());
        c.pomper(1500);
        assert_eq!(c.copie, copie_c, "rejeu");
        println!("final : {}", marques_du_serveur());

        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let d = std::env::var("JASETTE_DATA").unwrap();
            let mode = fs::metadata(Path::new(&d).join("serveur/marques.json")).unwrap().permissions().mode();
            assert_eq!(mode & 0o777, 0o600);
        }
    }

    /// The server cache (PROTOCOLE.md, §5.8), against a test server whose
    /// Google bridge is a fake bridge that counts its commands in
    /// FAUX_COMPTES (see .cache/essai-cache):
    /// JASETTE_DATA=… FAUX_COMPTES=… JASETTE_ESSAI_ADRESSE=127.0.0.1:PORT \
    /// JASETTE_ESSAI_SERVEUR=…/jasette-serveur cargo test essai_cache -- --ignored --nocapture
    #[test]
    #[ignore]
    fn essai_cache() {
        let adresse = std::env::var("JASETTE_ESSAI_ADRESSE").expect("JASETTE_ESSAI_ADRESSE");
        let comptes_f = std::env::var("FAUX_COMPTES").expect("FAUX_COMPTES");
        let comptes = || -> Value {
            fs::read_to_string(&comptes_f).ok().and_then(|t| serde_json::from_str(&t).ok()).unwrap_or(json!({}))
        };
        let n = |c: &Value, k: &str| c.get(k).and_then(Value::as_u64).unwrap_or(0);
        let cfg = jumeler_essai(&adresse, "cache");
        let google = PontDistant::brancher(&cfg, "google", true);

        // 1. Preloading: 30 recent + the marked c35 (Head) and c38
        //    (pinned), one at a time; nothing reaches the clients, no `read`.
        let mut vus = Vec::new();
        let fin = Instant::now() + Duration::from_secs(120);
        while Instant::now() < fin && n(&comptes(), "messages") < 32 {
            vus.extend(google.recevoir());
            std::thread::sleep(Duration::from_millis(200));
        }
        std::thread::sleep(Duration::from_secs(3));
        vus.extend(google.recevoir());
        let c = comptes();
        println!("commandes reçues par le faux pont : {c}");
        assert_eq!(n(&c, "messages"), 32, "préchargement");
        for k in ["messages:c01", "messages:c30", "messages:c35", "messages:c38"] {
            assert_eq!(n(&c, k), 1, "{k}");
        }
        assert_eq!(n(&c, "messages:c31"), 0);
        assert_eq!(n(&c, "read"), 0, "aucun read");
        assert!(!vus.iter().any(|v| v["ev"] == "messages" || v["ev"] == "error"), "préchargement diffusé : {vus:?}");
        let listes: Vec<&Value> = vus.iter().filter(|v| v["ev"] == "conversations").collect();
        assert!(!listes.is_empty() && listes[0]["items"].as_array().unwrap().len() == 40, "liste");

        // 2. Immediate reply: the copy (cache:true, 40 messages), then the bridge (50).
        let attendre = |p: &PontDistant, conv: &str, nb: usize| -> Vec<Value> {
            let mut l = Vec::new();
            let fin = Instant::now() + Duration::from_secs(10);
            while Instant::now() < fin && l.len() < nb {
                l.extend(p.recevoir().into_iter().filter(|v| v["ev"] == "messages" && v["conv"] == conv));
                std::thread::sleep(Duration::from_millis(20));
            }
            l
        };
        let t0 = Instant::now();
        google.envoyer(&json!({"cmd": "messages", "conv": "c05", "count": 60}));
        let mut premiere = None;
        let mut l = Vec::new();
        let fin = Instant::now() + Duration::from_secs(10);
        while Instant::now() < fin && l.len() < 2 {
            for v in google.recevoir().into_iter().filter(|v| v["ev"] == "messages" && v["conv"] == "c05") {
                premiere.get_or_insert(t0.elapsed());
                l.push(v);
            }
            std::thread::sleep(Duration::from_millis(5));
        }
        println!("copie en {:?} ; réponse du pont en {:?}", premiere.unwrap(), t0.elapsed());
        assert_eq!(l.len(), 2);
        assert_eq!(l[0]["cache"], true);
        assert_eq!(l[0]["items"].as_array().unwrap().len(), 40);
        assert!(l[1].get("cache").is_none());
        assert_eq!(l[1]["items"].as_array().unwrap().len(), 50);
        // Merged like the desktop: no duplicates, by id.
        let msgs = |v: &Value| serde_json::from_value::<Vec<crate::Msg>>(v["items"].clone()).unwrap();
        let f = crate::cache::fusionner_copie(&[], msgs(&l[0]));
        let f = crate::cache::fusionner_page(&f, msgs(&l[1]));
        let ids: std::collections::HashSet<_> = f.iter().map(|m| m.id.clone()).collect();
        assert_eq!(f.len(), 50);
        assert_eq!(ids.len(), 50);

        // 3. Events keep the cache up to date: a message, a reaction.
        google.envoyer(&json!({"cmd": "faux_message", "conv": "c05", "text": "tout neuf"}));
        google.envoyer(&json!({"cmd": "faux_reaction", "conv": "c05"}));
        std::thread::sleep(Duration::from_millis(500));
        let _ = google.recevoir();
        google.envoyer(&json!({"cmd": "messages", "conv": "c05", "count": 60}));
        let l = attendre(&google, "c05", 2);
        assert_eq!(l[0]["cache"], true);
        let items = l[0]["items"].as_array().unwrap();
        assert_eq!(items.len(), 51, "nouveau message dans la copie");
        assert_eq!(items.last().unwrap()["text"], "tout neuf");
        assert!(items.iter().any(|m| m["id"] == "c05-m50" && m["reactions"][0]["emoji"] == "👍"), "réaction");

        // 4. A conversation not in cache: only the bridge's reply.
        google.envoyer(&json!({"cmd": "messages", "conv": "c39", "count": 60}));
        let l = attendre(&google, "c39", 1);
        assert_eq!(l.len(), 1);
        assert!(l[0].get("cache").is_none());

        // 5. Replay of the lists (inbox, then archives) to a client that arrives.
        google.envoyer(&json!({"cmd": "conversations", "folder": "archive"}));
        std::thread::sleep(Duration::from_millis(500));
        let cfg2 = jumeler_essai(&adresse, "cache2");
        let autre = PontDistant::brancher(&cfg2, "google", true);
        let mut r = Vec::new();
        let fin = Instant::now() + Duration::from_secs(5);
        while Instant::now() < fin && r.iter().filter(|v: &&Value| v["ev"] == "conversations").count() < 2 {
            r.extend(autre.recevoir());
            std::thread::sleep(Duration::from_millis(50));
        }
        let evs: Vec<&str> = r.iter().filter_map(|v| v["ev"].as_str()).collect();
        println!("rejeu : {evs:?}");
        let i = evs.iter().position(|e| *e == "conversations").expect("liste rejouée");
        assert!(evs[..i].contains(&"state"), "l'état avant les listes");
        assert!(r[i].get("folder").is_none());
        assert_eq!(r[i + 1]["folder"], "archive");

        // 6. Still no read; the cache file is 0600.
        std::thread::sleep(Duration::from_secs(6));
        assert_eq!(n(&comptes(), "read"), 0);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let d = std::env::var("JASETTE_DATA").unwrap();
            let f = Path::new(&d).join("serveur/cache-google.json");
            assert_eq!(fs::metadata(&f).unwrap().permissions().mode() & 0o777, 0o600);
            let v: Value = serde_json::from_str(&fs::read_to_string(&f).unwrap()).unwrap();
            assert_eq!(v["convs"].as_object().unwrap().len(), 33);
            assert_eq!(v["convs"]["c05"]["items"].as_array().unwrap().len(), 51);
        }
    }
}
