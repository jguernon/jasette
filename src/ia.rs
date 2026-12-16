//! The assistants (Claude, Grok, ChatGPT, Gemini). They all write through the
//! same bridge (`y:`), each in its own conversation (`y:claude`, `y:grok`,
//! `y:chatgpt`, `y:gemini`; the server names it from the MCP client). Each
//! conversation wears its assistant's mark. The bridge's tile (service bar,
//! Accounts, Settings) wears the mark of the last assistant that wrote,
//! otherwise the one chosen for continuity, otherwise Claude.

use std::collections::HashMap;
use std::sync::atomic::{AtomicU8, Ordering};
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

    /// The assistant of a conversation (`y:…`); None outside the bridge.
    pub(crate) fn de_conv(id: &str) -> Option<Ia> {
        let reste = id.strip_prefix("y:")?;
        Some(match reste {
            "grok" => Ia::Grok,
            "chatgpt" => Ia::ChatGpt,
            "gemini" => Ia::Gemini,
            _ => Ia::Claude,
        })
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

static EN_USAGE: AtomicU8 = AtomicU8::new(0);

/// The assistant whose mark the bridge's tile wears.
pub(crate) fn en_usage() -> Ia {
    Ia::TOUTES[EN_USAGE.load(Ordering::Relaxed) as usize % Ia::TOUTES.len()]
}

/// The last assistant that wrote first, otherwise the continuity choice.
/// True when it changed.
pub(crate) fn regler(continuite: Option<Ia>, dernier: Option<Ia>) -> bool {
    let ia = dernier.or(continuite).unwrap_or(Ia::Claude);
    let i = Ia::TOUTES.iter().position(|x| *x == ia).unwrap_or(0) as u8;
    EN_USAGE.swap(i, Ordering::Relaxed) != i
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn conversations_et_cles() {
        assert_eq!(Ia::de_conv("y:claude"), Some(Ia::Claude));
        assert_eq!(Ia::de_conv("y:mon-agent"), Some(Ia::Claude));
        assert_eq!(Ia::de_conv("y:chatgpt"), Some(Ia::ChatGpt));
        assert_eq!(Ia::de_conv("y:gemini"), Some(Ia::Gemini));
        assert_eq!(Ia::de_conv("m:1"), None);
        assert!(Ia::ChatGpt.accepte("sk-proj-abc") && !Ia::ChatGpt.accepte("sk-ant-abc"));
        assert!(Ia::Gemini.accepte("AIzaSyabc") && Ia::Claude.accepte("sk-ant-abc"));
        assert!(regler(None, Some(Ia::Gemini)) && en_usage() == Ia::Gemini);
        assert!(regler(Some(Ia::ChatGpt), None) && en_usage() == Ia::ChatGpt);
        assert!(regler(Some(Ia::Grok), Some(Ia::Claude)) && en_usage() == Ia::Claude);
        regler(None, None);
        assert_eq!(en_usage(), Ia::Claude);
    }
}
