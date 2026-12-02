//! A reply's quote. Every bridge puts it on the message's first line,
//! « ↪ « quoted text » » (Messenger e2ee, LinkedIn: no author) or
//! « ↪ Name : quoted text » (« ↪ You: … » once translated, src/ponts_langue.rs),
//! then the real text on the following lines. The thread shows it as a small
//! quote above the bubble, like Messenger.

/// The quoted message: its author if the bridge gives one, and its text.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Citation {
    pub auteur: Option<String>,
    pub texte: String,
}

/// Splits a reply into its quote and the rest of the text. Only when the text
/// starts with « ↪ » and has a following line: a message that is only a quote
/// line stays as is.
pub fn separer(texte: &str) -> Option<(Citation, &str)> {
    let reste = texte.strip_prefix("↪ ")?;
    let (premiere, suite) = reste.split_once('\n')?;
    let premiere = premiere.trim_end_matches('\r');
    Some((lire(premiere), suite))
}

/// The quote line (without « ↪ »): « « text » », « Name : text » or « Name: text ».
fn lire(l: &str) -> Citation {
    let l = l.trim();
    if l.starts_with('«') {
        return Citation { auteur: None, texte: l.to_string() };
    }
    let coupe = l.split_once(" : ").or_else(|| l.split_once(": "));
    match coupe {
        // A name is short and has no quote mark of its own.
        Some((qui, cite)) if !qui.trim().is_empty() && qui.chars().count() <= 60 && !qui.contains('«') => {
            Citation { auteur: Some(qui.trim().to_string()), texte: cite.trim().to_string() }
        }
        _ => Citation { auteur: None, texte: l.to_string() },
    }
}

/// The author « Vous » / « You »: it's me.
pub fn est_moi(auteur: &str) -> bool {
    matches!(auteur, "Vous" | "You")
}

/// The quoted text to compare: without « », a trailing … or ..., trimmed.
fn noyau(cite: &str) -> &str {
    let mut s = cite.trim();
    s = s.strip_prefix('«').unwrap_or(s).trim_start();
    s = s.strip_suffix('»').unwrap_or(s).trim_end();
    s = s.strip_suffix('…').or_else(|| s.strip_suffix("...")).unwrap_or(s).trim_end();
    s
}

/// The quote as shown: without its « ».
pub fn sans_guillemets(cite: &str) -> &str {
    let s = cite.trim();
    match s.strip_prefix('«') {
        Some(r) => r.strip_suffix('»').unwrap_or(r).trim(),
        None => s,
    }
}

/// The index of the quoted message among the earlier ones (the most recent
/// whose text, without its own quote line, starts with the quote).
pub fn trouver<'a>(cite: &str, avant: impl Iterator<Item = &'a str>) -> Option<usize> {
    let n = noyau(cite);
    if n.is_empty() {
        return None;
    }
    let textes: Vec<&str> = avant.collect();
    textes.iter().rposition(|t| {
        let t = separer(t).map(|(_, r)| r).unwrap_or(t).trim();
        !t.is_empty() && t.starts_with(n)
    })
}

/// A first name: the first word of a name (in a group). In a one-to-one
/// conversation the whole name is kept (a nickname like « Mon Amour ❤️ »).
fn prenom(nom: &str, groupe: bool) -> &str {
    if groupe { nom.split_whitespace().next().unwrap_or(nom) } else { nom.trim() }
}

/// The dim line over the quote. `envoyeur`: the reply's sender (empty if
/// unknown); `auteur`: the quote's, `Some("")` for me, `None` if unknown.
pub fn libelle(de_moi: bool, envoyeur: &str, auteur: Option<&str>, groupe: bool, anglais: bool) -> String {
    let tr = |fr: String, en: String| if anglais { en } else { fr };
    let qui = prenom(envoyeur, groupe);
    let Some(auteur) = auteur else {
        return match (de_moi, qui.is_empty()) {
            (true, _) => tr("↩ Tu as répondu".into(), "↩ You replied".into()),
            (false, true) => tr("↩ Réponse".into(), "↩ Reply".into()),
            (false, false) => tr(format!("↩ {qui} a répondu"), format!("↩ {qui} replied")),
        };
    };
    let a_moi = auteur.is_empty();
    let aut = prenom(auteur, groupe);
    match (de_moi, a_moi) {
        (true, true) => tr("↩ Tu t'es répondu".into(), "↩ You replied to yourself".into()),
        (true, false) => tr(format!("↩ Tu as répondu à {aut}"), format!("↩ You replied to {aut}")),
        (false, _) if qui.is_empty() => {
            if a_moi {
                tr("↩ Réponse à toi".into(), "↩ Reply to you".into())
            } else {
                tr(format!("↩ Réponse à {aut}"), format!("↩ Reply to {aut}"))
            }
        }
        (false, true) => tr(format!("↩ {qui} t'a répondu"), format!("↩ {qui} replied to you")),
        (false, false) if aut == qui => tr(format!("↩ {qui} s'est répondu"), format!("↩ {qui} replied to themself")),
        (false, false) => tr(format!("↩ {qui} a répondu à {aut}"), format!("↩ {qui} replied to {aut}")),
    }
}

#[cfg(test)]
mod essais {
    use super::*;

    fn c(auteur: Option<&str>, texte: &str) -> Citation {
        Citation { auteur: auteur.map(str::to_string), texte: texte.to_string() }
    }

    #[test]
    fn separe() {
        assert_eq!(separer("↪ « salut toi »\nyo"), Some((c(None, "« salut toi »"), "yo")));
        assert_eq!(separer("↪ Alice : on se voit ?\noui\nà 8 h"), Some((c(Some("Alice"), "on se voit ?"), "oui\nà 8 h")));
        assert_eq!(separer("↪ You: 📷 Photo\nbelle"), Some((c(Some("You"), "📷 Photo"), "belle")));
        assert_eq!(separer("↪ Vous : a : b\nok"), Some((c(Some("Vous"), "a : b"), "ok")));
        assert_eq!(separer("↪ Message supprimé\nOK"), Some((c(None, "Message supprimé"), "OK")));
        assert_eq!(separer("↪ « note: x »\nok"), Some((c(None, "« note: x »"), "ok")));
        // Only a quote line, or no arrow: unchanged.
        assert_eq!(separer("↪ Alice : salut"), None);
        assert_eq!(separer("salut\n↪ x"), None);
        assert_eq!(separer("↪Alice : x\ny"), None);
    }

    #[test]
    fn trouve() {
        let avant = ["↪ « a »\nbonjour à tous", "salut toi, ça va bien ?", "autre", "salut toi"];
        assert_eq!(trouver("« salut toi »", avant.iter().copied()), Some(3));
        assert_eq!(trouver("« salut toi, ça va… »", avant.iter().copied()), Some(1));
        assert_eq!(trouver("« salut toi, ça va... »", avant.iter().copied()), Some(1));
        assert_eq!(trouver("« bonjour à tous »", avant.iter().copied()), Some(0));
        assert_eq!(trouver("« inconnu »", avant.iter().copied()), None);
        assert_eq!(trouver("« »", avant.iter().copied()), None);
    }

    #[test]
    fn libelles() {
        assert_eq!(libelle(false, "Alexandre Tremblay", Some(""), true, false), "↩ Alexandre t'a répondu");
        assert_eq!(libelle(true, "", Some("Alexandre"), true, false), "↩ Tu as répondu à Alexandre");
        assert_eq!(libelle(true, "", Some(""), true, false), "↩ Tu t'es répondu");
        assert_eq!(libelle(false, "Julie", Some("Marc"), true, false), "↩ Julie a répondu à Marc");
        assert_eq!(libelle(false, "", Some("Marc"), true, false), "↩ Réponse à Marc");
        assert_eq!(libelle(false, "Julie", None, true, false), "↩ Julie a répondu");
        assert_eq!(libelle(false, "", None, true, false), "↩ Réponse");
        assert_eq!(libelle(false, "Martin Roy", Some("Christ Paul"), true, false), "↩ Martin a répondu à Christ");
        assert_eq!(libelle(false, "Alexandre", Some(""), true, true), "↩ Alexandre replied to you");
        // One-to-one: the whole name (a nickname).
        assert_eq!(libelle(true, "", Some("Mon Amour ❤️"), false, false), "↩ Tu as répondu à Mon Amour ❤️");
        assert_eq!(libelle(true, "", Some("Alexandre"), true, true), "↩ You replied to Alexandre");
        assert_eq!(sans_guillemets("« salut toi… »"), "salut toi…");
        assert_eq!(sans_guillemets("a « b »"), "a « b »");
        assert!(est_moi("Vous") && est_moi("You") && !est_moi("Alice"));
    }
}
