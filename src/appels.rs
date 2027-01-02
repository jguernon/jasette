//! The media process is isolated from account credentials and chat history.
use super::*;
use ring::rand::{SecureRandom, SystemRandom};
use std::io::{BufRead, BufReader, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{self, Receiver};

const HELPER: &str = include_str!("../connexion/jasette-appel.py");
const HTML: &str = include_str!("../assets/appels/appel.html");

fn native_root() -> Option<std::path::PathBuf> {
    Some(std::env::current_exe().ok()?.parent()?.join("appels"))
}

pub(super) fn supported(svc: Service) -> bool {
    match svc {
        Service::Matrix | Service::Xmpp => true,
        Service::Telegram | Service::Signal if cfg!(target_os = "linux") => native_root()
            .is_some_and(|p| {
                p.join("ready").is_file()
                    && p.join(if svc == Service::Signal {
                        "signal.cjs"
                    } else {
                        "telegram.py"
                    })
                    .is_file()
            }),
        _ => false,
    }
}

pub(super) struct Appel {
    conv: String,
    key: String,
    child: Child,
    input: ChildStdin,
    events: Receiver<Value>,
    done: bool,
}
impl Appel {
    fn send(&mut self, msg: &Value) -> std::io::Result<()> {
        writeln!(self.input, "{msg}")
    }
    fn open(conv: String, key: String, init: Value) -> std::io::Result<Self> {
        let python = if cfg!(target_os = "windows") {
            "python"
        } else if cfg!(target_os = "linux") {
            "/usr/bin/python3"
        } else {
            "python3"
        };
        let mut cmd = Command::new(python);
        #[cfg(target_os = "windows")]
        {
            use std::os::windows::process::CommandExt;
            cmd.creation_flags(0x0800_0000);
        }
        let mut child = cmd
            .args(["-c", HELPER, HELPER])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()?;
        let input = child.stdin.take().unwrap();
        let stream = child.stdout.take().unwrap();
        let (tx, events) = mpsc::channel();
        std::thread::spawn(move || {
            for line in BufReader::new(stream).lines().map_while(Result::ok) {
                if let Ok(v) = serde_json::from_str::<Value>(&line)
                    && tx.send(v).is_err()
                {
                    break;
                }
            }
        });
        let mut call = Self {
            conv,
            key,
            child,
            input,
            events,
            done: init["noticeService"]
                .as_str()
                .is_some_and(|s| !s.is_empty()),
        };
        call.send(
            &json!({"html":HTML,"video":init["video"],"init":init,"native_root":native_root()}),
        )?;
        Ok(call)
    }
}
impl Drop for Appel {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
impl Jasette {
    pub(super) fn appeler(&mut self, video: bool) {
        let Some(c) = self.choisie.as_deref().and_then(|id| self.conv(id)) else {
            return;
        };
        if self.appel.is_some() || !supported(service_de(&c.id)) || c.group || c.large {
            return;
        }
        let mut key = [0u8; 16];
        if SystemRandom::new().fill(&mut key).is_err() {
            return;
        }
        let key = key.iter().map(|b| format!("{b:02x}")).collect::<String>();
        self.ouvrir_appel(
            c.id.clone(),
            key,
            json!({"name":c.name,"video":video,"incoming":false}),
        );
    }
    fn ouvrir_appel(&mut self, conv: String, key: String, mut v: Value) {
        v["action"] = json!("init");
        let native = match service_de(&conv) {
            Service::Telegram => "telegram",
            Service::Signal => "signal",
            _ => "",
        };
        let passive = v["noticeService"].as_str().is_some_and(|s| !s.is_empty());
        v["nativeService"] = json!(if passive { "" } else { native });
        v["english"] = json!(anglais());
        match Appel::open(conv, key, v) {
            Ok(call) => self.appel = Some(call),
            Err(_) => self.erreur_appel(),
        }
    }
    fn erreur_appel(&mut self) {
        self.erreur = Some(
            if anglais() {
                "Calls require Python and PyQt6 WebEngine."
            } else {
                "Les appels nécessitent Python et PyQt6 WebEngine."
            }
            .into(),
        );
    }
    pub(super) fn evenement_appel(&mut self, v: Value) {
        let (Some(conv), Some(key)) = (v["conv"].as_str(), v["call_id"].as_str()) else {
            return;
        };
        if key.is_empty() {
            return;
        }
        let notice = match service_de(conv) {
            Service::Signal => "Signal",
            Service::Telegram => "Telegram",
            Service::Matrix | Service::Xmpp => "",
            _ => return,
        };
        let passive =
            !notice.is_empty() && (!supported(service_de(conv)) || v["native_call"] != true);
        if v["action"] == "ring" && !notice.is_empty() && v["notice"] != true {
            return;
        }
        if v["action"] == "ring" && self.appel.is_none() {
            let mut init = v.clone();
            init["incoming"] = json!(true);
            init["noticeService"] = json!(if passive { notice } else { "" });
            self.ouvrir_appel(conv.to_owned(), key.to_owned(), init);
        } else if let Some(c) = self.appel.as_mut()
            && c.conv == conv
            && c.key == key
        {
            if matches!(v["action"].as_str(), Some("end" | "taken" | "failed")) {
                c.done = true
            }
            if matches!(
                v["action"].as_str(),
                Some("end" | "taken" | "failed" | "answer" | "candidates" | "prepare" | "native")
            ) {
                let _ = c.send(&v);
            }
        }
    }
    pub(super) fn appels_tick(&mut self) -> bool {
        let Some(mut c) = self.appel.take() else {
            return false;
        };
        let status = c.child.try_wait().ok().flatten();
        for v in c.events.try_iter() {
            let Some(a) = v["action"].as_str() else {
                continue;
            };
            if c.done
                || !matches!(
                    a,
                    "start" | "accept" | "reject" | "hangup" | "sdp" | "alive" | "native"
                )
            {
                continue;
            }
            c.done = matches!(a, "reject" | "hangup");
            self.commande(json!({"cmd":"call","conv":c.conv,"call_id":c.key,"action":a,"video":v["video"],"sdp":v["sdp"],"native_data":v["native_data"]}));
        }
        if let Some(status) = status {
            if !c.done {
                self.commande(
                    json!({"cmd":"call","conv":c.conv,"call_id":c.key,"action":"hangup"}),
                );
            }
            if !status.success() {
                self.erreur_appel();
            }
            return true;
        }
        self.appel = Some(c);
        false
    }
}
