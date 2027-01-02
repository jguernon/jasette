//! Jasette (Windows) — the web-page login window (WebView2).
//!
//! Does the same as the Python scripts of `connexion/` on Linux, in a
//! single program: Jasette launches it with the same arguments,
//!
//!   jasette-connexion.exe jasette-connexion.py                       Google
//!   jasette-connexion.exe jasette-connexion-meta.py --messenger      (or --facebook, --instagram)
//!   jasette-connexion.exe jasette-connexion-x.py --sans-code
//!   jasette-connexion.exe jasette-connexion-reddit.py --reddit
//!   jasette-connexion.exe jasette-connexion-linkedin.py --linkedin
//!   jasette-connexion.exe jasette-connexion-tiktok.py --tiktok
//!   jasette-connexion.exe jasette-connexion-threads.py --threads
//!
//! and reads its answer the same way: once logged in, a single line
//! of JSON on standard output, {"cookies": {…}, "platform": "…"}, then the
//! window closes (exit code 0). Closed before that: nothing written, code 1.
//!
//! Browsing data stays in
//! %LOCALAPPDATA%\jasette\<connexion…>\webview2 (the service remembers you
//! next time), except TikTok's, erased each time its window opens (an earlier
//! session would close it at once, always on the same account). Nothing else is read. Requires the WebView2 runtime
//! (included in Windows 11 and in up-to-date Windows 10).

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet};
use std::io::Write;
use std::path::PathBuf;
use std::time::Duration;

use serde_json::{Value, json};
use tao::dpi::LogicalSize;
use tao::event::{Event, WindowEvent};
use tao::event_loop::{ControlFlow, EventLoopBuilder, EventLoopProxy};
use tao::window::WindowBuilder;
use wry::{PageLoadEvent, WebContext, WebView, WebViewBuilder};

/// Google rejects "embedded" browsers: we present ourselves as Firefox
/// (like jasette-connexion.py).
const AGENT_FIREFOX: &str = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0";
/// The Meta and X bridges talk like Chrome: the window presents itself the same way.
const AGENT_CHROME: &str =
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36";

#[derive(Clone, Copy, PartialEq)]
enum Genre {
    Google,
    Meta,
    X,
    Reddit,
    LinkedIn,
    TikTok,
    Threads,
}

struct Service {
    genre: Genre,
    titre: &'static str,
    dossier: &'static str,
    debut: &'static str,
    agent: Option<&'static str>,
}

/// The service, from the Python scripts' arguments (script name, option).
fn service(args: &[String]) -> Option<Service> {
    let script = args.first()?.rsplit(['\\', '/']).next()?.to_string();
    let option = |o: &str| args.iter().skip(1).any(|a| a == o);
    let s = |genre, titre, dossier, debut, agent| Some(Service { genre, titre, dossier, debut, agent });
    match script.as_str() {
        "jasette-connexion.py" => s(
            Genre::Google,
            "Google",
            "connexion",
            "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config",
            Some(AGENT_FIREFOX),
        ),
        "jasette-connexion-meta.py" if option("--instagram") => {
            s(Genre::Meta, "Instagram", "connexion-meta", "https://www.instagram.com/direct/inbox/", Some(AGENT_CHROME))
        }
        "jasette-connexion-meta.py" if option("--facebook") => {
            s(Genre::Meta, "Messenger", "connexion-meta", "https://www.facebook.com/messages/", Some(AGENT_CHROME))
        }
        "jasette-connexion-meta.py" => {
            s(Genre::Meta, "Messenger", "connexion-meta", "https://www.messenger.com/?no_redirect=true", Some(AGENT_CHROME))
        }
        "jasette-connexion-x.py" => s(Genre::X, "X", "connexion-x", "https://x.com/i/flow/login", Some(AGENT_CHROME)),
        // Reddit and LinkedIn: the browser's own user agent (an engine that
        // claims to be something else gets spotted), as on Linux.
        "jasette-connexion-reddit.py" => s(Genre::Reddit, "Reddit", "connexion-reddit", "https://www.reddit.com/login/", None),
        "jasette-connexion-linkedin.py" => {
            s(Genre::LinkedIn, "LinkedIn", "connexion-linkedin", "https://www.linkedin.com/login", None)
        }
        "jasette-connexion-tiktok.py" => s(Genre::TikTok, "TikTok", "connexion-tiktok", "https://www.tiktok.com/login", None),
        "jasette-connexion-threads.py" => {
            s(Genre::Threads, "Threads", "connexion-threads", "https://www.threads.com/login", None)
        }
        _ => None,
    }
}

fn commence(url: &str, prefixes: &[&str]) -> bool {
    prefixes.iter().any(|p| url.starts_with(p))
}

/// TikTok: what the page says about this browser (the website's own start-up
/// data), as in jasette-connexion-tiktok.py.
const PORTRAIT_JS: &str = r#"(function () {
  var r = { ua: navigator.userAgent, langue: navigator.language || "" };
  try { r.fuseau = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) {}
  try {
    var d = JSON.parse(document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__").textContent);
    var c = d["__DEFAULT_SCOPE__"]["webapp.app-context"];
    r.wid = String(c.wid || ""); r.region = String(c.region || "");
  } catch (e) {}
  return JSON.stringify(r);
})()"#;
/// TikTok: how many checks wait for the page after the login, and for the
/// « web id » it carries, before doing without.
const PATIENCE: u32 = 6;

/// TikTok: is the page shown past the login?
fn tiktok_fini(url: &str) -> bool {
    let chemin = url.strip_prefix("https://www.tiktok.com").or_else(|| url.strip_prefix("https://tiktok.com"));
    chemin.is_some_and(|c| !commence(c, &["/login", "/signup"]))
}

/// Threads: the pages of a login under way (jasette-connexion-threads.py's EN_COURS).
const THREADS_EN_COURS: &[&str] = &["/login", "/challenge", "/checkpoint", "/accounts", "/auth_platform", "/consent", "/oauth", "/signup", "/two_factor"];

/// Is the displayed page the one where the session is checked? Returns the platform
/// (Meta: the page's platform, since Messenger may redirect to Facebook).
fn page_a_verifier(genre: Genre, url: &str) -> Option<&'static str> {
    match genre {
        Genre::Google => url.starts_with("https://messages.google.com/").then_some(""),
        Genre::Meta => {
            if commence(url, &["https://www.instagram.com/", "https://instagram.com/"]) {
                Some("instagram")
            } else if commence(url, &["https://www.facebook.com/", "https://facebook.com/"]) {
                Some("facebook")
            } else if commence(url, &["https://www.messenger.com/", "https://messenger.com/"]) {
                Some("messenger")
            } else {
                None
            }
        }
        Genre::X => commence(
            url,
            &[
                "https://x.com/",
                "https://www.x.com/",
                "https://twitter.com/",
                "https://www.twitter.com/",
                "https://mobile.x.com/",
                "https://mobile.twitter.com/",
            ],
        )
        .then_some("x"),
        Genre::Reddit => commence(
            url,
            &[
                "https://www.reddit.com/",
                "https://reddit.com/",
                "https://old.reddit.com/",
                "https://new.reddit.com/",
                "https://chat.reddit.com/",
                "https://sh.reddit.com/",
            ],
        )
        .then_some("reddit"),
        Genre::LinkedIn => {
            let chemin = url.strip_prefix("https://www.linkedin.com").or_else(|| url.strip_prefix("https://linkedin.com"))?;
            let en_cours = ["/login", "/checkpoint", "/uas/", "/authwall", "/signup"];
            (!en_cours.iter().any(|p| chemin.starts_with(p))).then_some("linkedin")
        }
        Genre::TikTok => commence(url, &["https://www.tiktok.com/", "https://tiktok.com/"]).then_some("tiktok"),
        Genre::Threads => {
            let reste = url.strip_prefix("https://www.threads.com").or_else(|| url.strip_prefix("https://threads.com"))?;
            let chemin = reste.split(['?', '#']).next().unwrap_or_default();
            if !(chemin.is_empty() || chemin.starts_with('/')) {
                return None; // another host (threads.com.example)
            }
            let en_cours = |p: &&str| chemin.strip_prefix(*p).is_some_and(|r| r.is_empty() || r.starts_with('/'));
            (!THREADS_EN_COURS.iter().any(en_cours)).then_some("threads")
        }
    }
}

type Voulus = (Vec<&'static str>, Option<Vec<&'static str>>, Vec<&'static str>);

/// The URLs whose cookies we read, the ones we keep (None: all those
/// with a reasonable name) and the ones without which we are not logged in
/// (the same lists as the Python scripts).
fn cookies_voulus(genre: Genre, plateforme: &str) -> Voulus {
    let meta = vec![
        "c_user", "xs", "datr", "fr", "sb", "wd", "dpr", "presence", "sessionid", "csrftoken", "ds_user_id", "mid", "ig_did",
        "rur", "shbid", "shbts",
    ];
    match (genre, plateforme) {
        (Genre::Google, _) => (
            vec!["https://messages.google.com/", "https://www.google.com/", "https://accounts.google.com/"],
            Some(vec!["SID", "HSID", "SSID", "APISID", "SAPISID", "OSID", "__Secure-1PSIDTS"]),
            vec!["SID", "HSID", "SSID", "APISID", "SAPISID", "OSID"],
        ),
        (Genre::Meta, "instagram") => (
            vec!["https://www.instagram.com/", "https://instagram.com/"],
            Some(meta),
            vec!["sessionid", "csrftoken", "ds_user_id"],
        ),
        (Genre::Meta, "facebook") => (
            vec!["https://www.facebook.com/", "https://facebook.com/", "https://www.messenger.com/"],
            Some(meta),
            vec!["c_user", "xs", "datr"],
        ),
        (Genre::Meta, _) => (
            vec!["https://www.messenger.com/", "https://messenger.com/", "https://www.facebook.com/"],
            Some(meta),
            vec!["c_user", "xs", "datr"],
        ),
        (Genre::X, _) => (
            vec!["https://x.com/", "https://twitter.com/", "https://api.x.com/"],
            Some(vec![
                "auth_token", "ct0", "twid", "kdt", "att", "guest_id", "guest_id_ads", "guest_id_marketing",
                "personalization_id", "lang", "dnt", "d_prefs", "__cf_bm", "gt",
            ]),
            vec!["auth_token", "ct0"],
        ),
        (Genre::Reddit, _) => (
            vec!["https://www.reddit.com/", "https://reddit.com/", "https://chat.reddit.com/"],
            Some(vec!["reddit_session", "csrf_token", "token_v2", "loid", "session_tracker", "edgebucket", "rdt", "csv"]),
            vec!["reddit_session"],
        ),
        (Genre::LinkedIn, _) => (vec!["https://www.linkedin.com/", "https://linkedin.com/"], None, vec!["li_at", "JSESSIONID"]),
        (Genre::TikTok, _) => (vec!["https://www.tiktok.com/", "https://tiktok.com/"], None, vec!["sessionid"]),
        (Genre::Threads, _) => (
            vec!["https://www.threads.com/", "https://threads.com/"],
            None,
            vec!["sessionid", "csrftoken", "ds_user_id"],
        ),
    }
}

fn nom_valide(n: &str) -> bool {
    !n.is_empty() && n.len() <= 64 && n.bytes().all(|b| b.is_ascii_alphanumeric() || b"_.-".contains(&b))
}

/// %LOCALAPPDATA%\jasette\<dossier>\webview2 (XDG_DATA_HOME, set by Jasette, first).
fn dossier_donnees(dossier: &str) -> PathBuf {
    std::env::var_os("XDG_DATA_HOME")
        .filter(|v| !v.is_empty())
        .or_else(|| std::env::var_os("LOCALAPPDATA"))
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("."))
        .join("jasette")
        .join(dossier)
        .join("webview2")
}

fn message(texte: &str) {
    use windows_sys::Win32::UI::WindowsAndMessaging::{MB_ICONERROR, MB_OK, MessageBoxW};
    let t: Vec<u16> = texte.encode_utf16().chain([0]).collect();
    let titre: Vec<u16> = "Jasette".encode_utf16().chain([0]).collect();
    // SAFETY: null-terminated strings, alive for the duration of the call.
    unsafe {
        MessageBoxW(std::ptr::null_mut(), t.as_ptr(), titre.as_ptr(), MB_OK | MB_ICONERROR);
    }
}

#[derive(Debug)]
enum Signal {
    Minuterie,
    Chargee,
    /// Reddit: the chat page's HTML (for the web client version).
    HtmlReddit(String),
    /// LinkedIn and Threads: the browser's user agent (the bridge reuses it).
    Agent(String),
    /// TikTok: PORTRAIT_JS's answer.
    Portrait(String),
    /// Google: the BotGuard token, "" while the page is making it.
    Jeton(String),
}

/// Reddit: the displayed page's HTML (truncated).
fn lire_html(vue: &WebView, proxy: &EventLoopProxy<Signal>) {
    let p = proxy.clone();
    let r = vue.evaluate_script_with_callback("document.documentElement.outerHTML.slice(0, 400000)", move |r| {
        let _ = p.send_event(Signal::HtmlReddit(serde_json::from_str::<String>(&r).unwrap_or_default()));
    });
    if r.is_err() {
        let _ = proxy.send_event(Signal::HtmlReddit(String::new()));
    }
}

/// The state of a login, between two checks.
struct Etat {
    genre: Genre,
    /// Reddit: the chat page (which sets fresh csrf_token and token_v2), opened then read.
    chat_ouvert: Cell<bool>,
    chat_pret: Cell<bool>,
    version_reddit: RefCell<Option<String>>,
    agent: RefCell<Option<String>>,
    /// TikTok: what the page said about this browser, and the checks since the login.
    portrait: RefCell<BTreeMap<String, String>>,
    essais: Cell<u32>,
    /// Google: the token made by the page (JASETTE_BOTGUARD_JS, pont/botguard.go).
    jeton: RefCell<String>,
}

/// Google: runs the token script (once per page) and reads its result.
fn lire_jeton(vue: &WebView, proxy: &EventLoopProxy<Signal>, script: &str) {
    let p = proxy.clone();
    let _ = vue.evaluate_script_with_callback(&format!("{script}\nwindow.__jasetteBotguard"), move |r| {
        let _ = p.send_event(Signal::Jeton(serde_json::from_str::<String>(&r).unwrap_or_default()));
    });
}

/// TikTok: asks the page what it says about this browser.
fn lire_portrait(vue: &WebView, proxy: &EventLoopProxy<Signal>) {
    let p = proxy.clone();
    let _ = vue.evaluate_script_with_callback(PORTRAIT_JS, move |r| {
        let _ = p.send_event(Signal::Portrait(serde_json::from_str::<String>(&r).unwrap_or_default()));
    });
}

impl Etat {
    /// Checks the session; Some(JSON line) once logged in.
    fn verifier(&self, vue: &WebView, proxy: &EventLoopProxy<Signal>) -> Option<String> {
        let url = vue.url().ok()?;
        let plateforme = page_a_verifier(self.genre, &url)?;
        let (domaines, voulus, requis) = cookies_voulus(self.genre, plateforme);
        let mut trouves: BTreeMap<String, String> = BTreeMap::new();
        for d in domaines {
            match vue.cookies_for_url(d) {
                Ok(liste) => {
                    for c in liste {
                        let (n, v) = (c.name().to_string(), c.value().to_string());
                        let garde = match &voulus {
                            Some(l) => l.contains(&n.as_str()),
                            None => nom_valide(&n),
                        };
                        if garde && !v.is_empty() {
                            trouves.entry(n).or_insert(v);
                        }
                    }
                }
                Err(e) => eprintln!("jasette-connexion : cookies de {d} : {e}"),
            }
        }
        let presents: BTreeSet<&str> = trouves.keys().map(String::as_str).collect();
        if !requis.iter().all(|r| presents.contains(r)) {
            // Not logged in yet: the timer checks again.
            return None;
        }
        match self.genre {
            Genre::Reddit => {
                if !self.chat_ouvert.get() {
                    self.chat_ouvert.set(true);
                    if url.starts_with("https://www.reddit.com/chat/") {
                        lire_html(vue, proxy);
                    } else {
                        let _ = vue.load_url("https://www.reddit.com/chat/");
                    }
                    return None;
                }
                if !self.chat_pret.get() || (!presents.contains("csrf_token") && !presents.contains("token_v2")) {
                    return None;
                }
                if let Some(v) = self.version_reddit.borrow().clone() {
                    trouves.insert("jasette_client_version".into(), v);
                }
            }
            Genre::LinkedIn | Genre::Threads => {
                let Some(a) = self.agent.borrow().clone() else {
                    let p = proxy.clone();
                    let _ = vue.evaluate_script_with_callback("navigator.userAgent", move |r| {
                        let _ = p.send_event(Signal::Agent(serde_json::from_str::<String>(&r).unwrap_or_default()));
                    });
                    return None;
                };
                trouves.insert("jasette_user_agent".into(), a);
            }
            Genre::Google => {
                // The timer (2 s) checks again: 8 tries at most.
                let script = std::env::var("JASETTE_BOTGUARD_JS").unwrap_or_default();
                if !script.is_empty() && self.jeton.borrow().is_empty() && self.essais.get() < 8 {
                    self.essais.set(self.essais.get() + 1);
                    lire_jeton(vue, proxy, &script);
                    return None;
                }
            }
            Genre::TikTok => {
                let portrait = self.portrait.borrow();
                if self.essais.get() < PATIENCE && (!tiktok_fini(&url) || !portrait.contains_key("wid")) {
                    self.essais.set(self.essais.get() + 1);
                    lire_portrait(vue, proxy);
                    return None;
                }
                for (champ, cle) in
                    [("ua", "user_agent"), ("wid", "wid"), ("region", "region"), ("langue", "langue"), ("fuseau", "fuseau")]
                {
                    if let Some(v) = portrait.get(champ) {
                        trouves.insert(format!("jasette_{cle}"), v.clone());
                    }
                }
            }
            _ => {}
        }
        let mut sortie = json!({ "cookies": trouves });
        if self.genre == Genre::Google {
            sortie["botguard"] = Value::String(self.jeton.borrow().clone());
        } else {
            sortie["platform"] = Value::String(plateforme.to_string());
        }
        Some(sortie.to_string())
    }
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let Some(svc) = service(&args) else {
        eprintln!("jasette-connexion : service inconnu ({args:?})");
        std::process::exit(2);
    };
    let donnees = dossier_donnees(svc.dossier);
    let autre_compte = std::env::var("JASETTE_META_EPHEMERE").as_deref() == Ok("1");
    if svc.genre == Genre::TikTok && !autre_compte {
        let _ = std::fs::remove_dir_all(&donnees); // always a new login
    }
    let _ = std::fs::create_dir_all(&donnees);

    let boucle = EventLoopBuilder::<Signal>::with_user_event().build();
    let fenetre = match WindowBuilder::new()
        .with_title(format!("Connexion à {} — Jasette", svc.titre))
        .with_inner_size(LogicalSize::new(560.0, 760.0))
        .build(&boucle)
    {
        Ok(f) => f,
        Err(e) => {
            eprintln!("jasette-connexion : fenêtre : {e}");
            std::process::exit(1);
        }
    };

    let proxy = boucle.create_proxy();
    let p_charge = proxy.clone();
    let mut contexte = WebContext::new(Some(donnees));
    let mut constructeur = WebViewBuilder::new_with_web_context(&mut contexte)
        .with_incognito(autre_compte)
        .with_url(svc.debut)
        .with_devtools(false)
        .with_on_page_load_handler(move |e, _url| {
            if matches!(e, PageLoadEvent::Finished) {
                let _ = p_charge.send_event(Signal::Chargee);
            }
        });
    if let Some(a) = svc.agent {
        constructeur = constructeur.with_user_agent(a);
    }
    let vue = match constructeur.build(&fenetre) {
        Ok(v) => v,
        Err(e) => {
            eprintln!("jasette-connexion : WebView2 : {e}");
            message(
                "La fenêtre de connexion a besoin du runtime Microsoft Edge WebView2.\n\n\
                 Installez-le depuis https://go.microsoft.com/fwlink/p/?LinkId=2124703 puis réessayez.",
            );
            std::process::exit(1);
        }
    };

    // Cookies sometimes arrive after the last URL change: we
    // check again every 2 seconds (like the Python scripts).
    let p_minuterie = proxy.clone();
    std::thread::spawn(move || {
        loop {
            std::thread::sleep(Duration::from_secs(2));
            if p_minuterie.send_event(Signal::Minuterie).is_err() {
                return;
            }
        }
    });

    let etat = Etat {
        genre: svc.genre,
        chat_ouvert: Cell::new(false),
        chat_pret: Cell::new(false),
        version_reddit: RefCell::new(None),
        agent: RefCell::new(None),
        portrait: RefCell::new(BTreeMap::new()),
        essais: Cell::new(0),
        jeton: RefCell::new(String::new()),
    };
    let motif_version =
        regex_lite::Regex::new(r#""?(?:client[-_]?version|clientVersion)"?\s*[:=]\s*"(\d{4}-\d{2}-\d{2}T[^"]{1,40})""#)
            .expect("motif");

    boucle.run(move |evenement, _, controle| {
        *controle = ControlFlow::Wait;
        let verifier = || {
            if let Some(ligne) = etat.verifier(&vue, &proxy) {
                let mut out = std::io::stdout().lock();
                let ok = writeln!(out, "{ligne}").and_then(|_| out.flush()).is_ok();
                std::process::exit(if ok { 0 } else { 1 });
            }
        };
        match evenement {
            Event::UserEvent(Signal::Minuterie) => verifier(),
            Event::UserEvent(Signal::Chargee) => {
                if etat.genre == Genre::Reddit && etat.chat_ouvert.get() && !etat.chat_pret.get() {
                    lire_html(&vue, &proxy);
                }
                if etat.genre == Genre::TikTok {
                    lire_portrait(&vue, &proxy); // the next page may not have it
                }
                verifier();
            }
            Event::UserEvent(Signal::HtmlReddit(html)) => {
                etat.chat_pret.set(true);
                if let Some(m) = motif_version.captures(&html) {
                    *etat.version_reddit.borrow_mut() = Some(m[1].to_string());
                }
                verifier();
            }
            Event::UserEvent(Signal::Agent(a)) => {
                if a.starts_with("Mozilla/") {
                    *etat.agent.borrow_mut() = Some(a.chars().take(400).collect());
                    verifier();
                }
            }
            // Empty: not ready yet, the timer checks again.
            Event::UserEvent(Signal::Jeton(j)) => {
                if !j.is_empty() {
                    *etat.jeton.borrow_mut() = j;
                    verifier();
                }
            }
            // The timer checks again: no check here, it would use up PATIENCE at once.
            Event::UserEvent(Signal::Portrait(json)) => {
                let lu = serde_json::from_str::<BTreeMap<String, Value>>(&json).unwrap_or_default();
                for (cle, v) in lu {
                    if let Some(v) = v.as_str().filter(|v| !v.is_empty()) {
                        etat.portrait.borrow_mut().insert(cle, v.chars().take(400).collect());
                    }
                }
            }
            Event::WindowEvent { event: WindowEvent::CloseRequested, .. } => {
                eprintln!("jasette-connexion : fenêtre fermée sans connexion");
                std::process::exit(1);
            }
            _ => {}
        }
    });
}
