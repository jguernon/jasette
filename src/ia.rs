//! The assistants (Claude, Grok, ChatGPT, Gemini). They all write through the
//! same bridge (`y:`), each in its own conversation (`y:claude`, `y:grok`,
//! `y:chatgpt`, `y:gemini`; the server names it from the MCP client). Each
//! conversation wears its assistant's mark. The service tile is shared.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

#[derive(Clone, Copy, PartialEq, Eq, Debug, Hash)]
pub(crate) enum Ia {
    Claude,
    Grok,
    ChatGpt,
    Gemini,
}

impl Ia {
    pub(crate) const TOUTES: [Ia; 4] = [Ia::Claude, Ia::Grok, Ia::ChatGpt, Ia::Gemini];

    /// Only the built-in conversations have an implicit provider.
    pub(crate) fn de_conv(id: &str) -> Option<Ia> {
        Ia::de_cle(id.strip_prefix("y:")?)
    }

    /// An explicit attribution belongs to a message, not to the thread name.
    pub(crate) fn source(id: &str, source: &str) -> Option<Ia> {
        id.strip_prefix("y:")?;
        if source.is_empty() { Ia::de_conv(id) } else { Ia::de_cle(source) }
    }

    /// From the server's key (`contexte.service`).
    pub(crate) fn de_cle(cle: &str) -> Option<Ia> {
        Ia::TOUTES.into_iter().find(|i| i.cle() == cle)
    }

    /// From an API key's prefix, for a server older than the choice.
    pub(crate) fn de_prefixe(cle: &str) -> Option<Ia> {
        if cle.starts_with("sk-ant-") {
            Some(Ia::Claude)
        } else if cle.starts_with("xai-") {
            Some(Ia::Grok)
        } else if cle.starts_with("AIza") {
            Some(Ia::Gemini)
        } else if cle.starts_with("sk-") {
            Some(Ia::ChatGpt)
        } else {
            None
        }
    }

    pub(crate) fn cle(self) -> &'static str {
        match self {
            Ia::Claude => "claude",
            Ia::Grok => "grok",
            Ia::ChatGpt => "chatgpt",
            Ia::Gemini => "gemini",
        }
    }

    pub(crate) fn nom(self) -> &'static str {
        match self {
            Ia::Claude => "Claude",
            Ia::Grok => "Grok",
            Ia::ChatGpt => "ChatGPT",
            Ia::Gemini => "Gemini",
        }
    }

    /// The start of its API keys.
    pub(crate) fn prefixe(self) -> &'static str {
        match self {
            Ia::Claude => "sk-ant-",
            Ia::Grok => "xai-",
            Ia::ChatGpt => "sk-",
            Ia::Gemini => "AIza",
        }
    }

    /// Does this key look like one of this assistant's?
    pub(crate) fn accepte(self, cle: &str) -> bool {
        Ia::de_prefixe(cle) == Some(self)
    }

    /// Where its keys are made.
    pub(crate) fn console(self) -> &'static str {
        match self {
            Ia::Claude => "console.anthropic.com",
            Ia::Grok => "console.x.ai",
            Ia::ChatGpt => "platform.openai.com",
            Ia::Gemini => "aistudio.google.com",
        }
    }

    /// Its official mark (Claude: its service logo, EGA variant included).
    pub(crate) fn image(self, taille: f32) -> Arc<gpui::Image> {
        macro_rules! variantes {
            ($nom:literal) => {
                [
                    (40., include_bytes!(concat!("../assets/services/", $nom, "-40.png")).as_slice()),
                    (64., include_bytes!(concat!("../assets/services/", $nom, "-64.png")).as_slice()),
                    (96., include_bytes!(concat!("../assets/services/", $nom, "-96.png")).as_slice()),
                    (128., include_bytes!(concat!("../assets/services/", $nom, "-128.png")).as_slice()),
                ]
            };
        }
        let liste = match self {
            Ia::Claude => return crate::image_service(crate::Service::Claude, taille),
            Ia::Grok => variantes!("grok"),
            Ia::ChatGpt => variantes!("chatgpt"),
            Ia::Gemini => variantes!("gemini"),
        };
        static CACHE: std::sync::OnceLock<Mutex<HashMap<(Ia, usize), Arc<gpui::Image>>>> = std::sync::OnceLock::new();
        let voulu = taille * 2.;
        let i = liste.iter().position(|(t, _)| *t >= voulu).unwrap_or(liste.len() - 1);
        let mut cache = CACHE.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
        cache
            .entry((self, i))
            .or_insert_with(|| Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Png, liste[i].1.to_vec())))
            .clone()
    }
}

#[derive(Default)]
pub(super) struct Assistants {
    pub(super) verification: Option<std::time::Instant>,
    pub(super) sessions: Option<Vec<String>>,
}

/// Keep past conversations separate from live sessions. Custom MCP clients
/// carry their own names regardless of the model used.
pub(super) fn noms<'a>(sessions: &[String], conversations: impl Iterator<Item = (&'a str, &'a str)>) -> (String, String) {
    use std::collections::BTreeSet;
    let actifs: BTreeSet<_> = sessions.iter().map(|s| s.trim()).filter(|s| !s.is_empty()).collect();
    let connus: BTreeSet<_> = conversations.filter_map(|(id, nom)| {
        let cle = id.strip_prefix("y:")?;
        let nom = Ia::de_cle(cle).map(Ia::nom).unwrap_or_else(|| nom.trim());
        (!nom.is_empty() && !actifs.contains(nom)).then_some(nom)
    }).collect();
    (actifs.into_iter().collect::<Vec<_>>().join(" · "), connus.into_iter().collect::<Vec<_>>().join(" · "))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn conversations_et_cles() {
        assert_eq!(Ia::de_conv("y:claude"), Some(Ia::Claude));
        assert_eq!(Ia::de_conv("y:mon-agent"), None);
        assert_eq!(Ia::de_conv("y:chatgpt"), Some(Ia::ChatGpt));
        assert_eq!(Ia::de_conv("y:gemini"), Some(Ia::Gemini));
        assert_eq!(Ia::de_conv("m:1"), None);
        assert!(Ia::ChatGpt.accepte("sk-proj-abc") && !Ia::ChatGpt.accepte("sk-ant-abc"));
        assert!(Ia::Gemini.accepte("AIzaSyabc") && Ia::Claude.accepte("sk-ant-abc"));
    }

    #[test]
    fn source_independante_du_nom() {
        assert_eq!(Ia::source("y:eero", "chatgpt"), Some(Ia::ChatGpt));
        assert_eq!(Ia::source("y:eero", ""), None);
        assert_eq!(Ia::source("y:claude", "gemini"), Some(Ia::Gemini));
        assert_eq!(Ia::source("y:wait-for-me", "chatgpt"), Some(Ia::ChatGpt));
        assert_eq!(Ia::source("y:test", "inconnu"), None);
        assert_eq!(Ia::source("m:1", "chatgpt"), None);
        assert_eq!(Ia::source("y:chatgpt", ""), Some(Ia::ChatGpt));
    }

    #[test]
    fn distingue_sessions_et_conversations() {
        let fils = [("y:eero", "Eero"), ("y:claude", "Claude"), ("y:chatgpt", "GPT"), ("m:1", "Autre"), ("y:eero", "Eero")];
        assert_eq!(noms(&["ChatGPT".into(), "ChatGPT".into()], fils.into_iter()), ("ChatGPT".into(), "Claude · Eero".into()));
        assert_eq!(noms(&[], [].into_iter()), (String::new(), String::new()));
    }
}
