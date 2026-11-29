//! The desktop's local cache: enough to show everything before the bridges (or
//! the Jasette server) have answered.
//!
//! A single file, `<data>/cache-bureau.json` (0600, written by
//! rename, off the UI thread): the last conversation list of
//! each service (and of the archives), the latest messages
//! of opened or received conversations, and where attachments
//! and downloaded photos already are (only files that still exist).
//! Bounded: CONVS_MAX conversations per service in each list, FILS_MAX
//! threads of MSGS_MAX messages. The same cache serves standalone mode (local
//! bridges) and client mode; `source` says where it comes from (a cache from
//! another source is ignored).

use std::collections::{HashMap, HashSet};
use std::path::PathBuf;
use std::sync::Mutex;

use serde::{Deserialize, Serialize};

use super::{Conv, Msg, Service, dossier_donnees, ecrire_atomique, service_de};

/// Conversations kept per service, in each list.
pub const CONVS_MAX: usize = 300;
/// Threads (conversations) whose messages are kept.
pub const FILS_MAX: usize = 200;
/// Messages kept per thread.
pub const MSGS_MAX: usize = 60;

#[derive(Default, Serialize, Deserialize)]
pub struct CacheLocal {
    #[serde(default)]
    pub source: String,
    #[serde(default)]
    pub convs: Vec<Conv>,
    #[serde(default)]
    pub archives: Vec<Conv>,
    #[serde(default)]
    pub fils: HashMap<String, Fil>,
    #[serde(default)]
    pub medias: HashMap<String, PathBuf>,
    #[serde(default)]
    pub avatars: HashMap<String, PathBuf>,
}

#[derive(Default, Serialize, Deserialize)]
pub struct Fil {
    #[serde(default)]
    pub more: bool,
    #[serde(default)]
    pub items: Vec<Msg>,
}

fn chemin() -> PathBuf {
    dossier_donnees().join("cache-bureau.json")
}

impl CacheLocal {
    /// The cache for this source (empty if missing, unreadable or from
    /// elsewhere). Files that disappeared are forgotten.
    pub fn charger(source: &str) -> Self {
        let Ok(texte) = std::fs::read_to_string(chemin()) else { return Self::default() };
        let mut c: Self = match serde_json::from_str(&texte) {
            Ok(c) => c,
            Err(e) => {
                eprintln!("jasette : cache-bureau.json illisible ({e}) : ignoré");
                return Self::default();
            }
        };
        if c.source != source {
            return Self::default();
        }
        c.medias.retain(|_, p| p.is_file());
        c.avatars.retain(|_, p| p.is_file());
        c
    }

    /// Builds the cache from the UI state, bounded.
    pub fn faire(
        source: &str,
        convs: &[Conv],
        archives: &[Conv],
        messages: &HashMap<String, Vec<Msg>>,
        plus_anciens: &HashMap<String, bool>,
        medias: &HashMap<String, PathBuf>,
        avatars: &HashMap<String, PathBuf>,
    ) -> Self {
        let borner = |l: &[Conv]| -> Vec<Conv> {
            let mut par_service: HashMap<Service, usize> = HashMap::new();
            l.iter()
                .filter(|c| {
                    let n = par_service.entry(service_de(&c.id)).or_default();
                    *n += 1;
                    *n <= CONVS_MAX
                })
                .cloned()
                .collect()
        };
        // Most recent threads (last message) first.
        let mut ids: Vec<(&String, i64)> = messages
            .iter()
            .filter(|(_, l)| l.iter().any(|m| !m.local()))
            .map(|(k, l)| (k, l.iter().map(|m| m.time).max().unwrap_or(0)))
            .collect();
        ids.sort_by(|a, b| b.1.cmp(&a.1));
        ids.truncate(FILS_MAX);
        let mut fils = HashMap::new();
        let mut pieces = HashSet::new();
        for (id, _) in ids {
            let l: Vec<Msg> = messages[id].iter().filter(|m| !m.local()).cloned().collect();
            let coupe = l.len() > MSGS_MAX;
            let items: Vec<Msg> = l[l.len().saturating_sub(MSGS_MAX)..].to_vec();
            for p in items.iter().flat_map(|m| m.attachments.iter()) {
                pieces.insert(p.media_id.clone());
            }
            let more = coupe || plus_anciens.get(id).copied().unwrap_or(false);
            fils.insert(id.clone(), Fil { more, items });
        }
        let convs = borner(convs);
        let archives = borner(archives);
        let ids_convs: HashSet<&str> = convs.iter().chain(archives.iter()).map(|c| c.id.as_str()).collect();
        Self {
            source: source.to_string(),
            medias: medias.iter().filter(|(k, _)| pieces.contains(*k)).map(|(k, v)| (k.clone(), v.clone())).collect(),
            avatars: avatars
                .iter()
                .filter(|(k, _)| ids_convs.contains(k.as_str()))
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect(),
            convs,
            archives,
            fils,
        }
    }

    /// Writes the cache on a separate thread (one write at a time).
    pub fn garder(self) {
        let Ok(texte) = serde_json::to_vec(&self) else { return };
        static ECRITURE: Mutex<()> = Mutex::new(());
        let _ = std::thread::Builder::new().name("cache".into()).spawn(move || {
            let _verrou = ECRITURE.lock();
            let dir = dossier_donnees();
            let _ = std::fs::create_dir_all(&dir);
            if let Err(e) = ecrire_atomique(&chemin(), &texte) {
                eprintln!("jasette : cache-bureau.json non écrit : {e}");
            }
        });
    }
}

impl Msg {
    /// A local send not yet confirmed by the bridge.
    pub fn local(&self) -> bool {
        !self.tmp_id.is_empty() && self.id == self.tmp_id
    }

    /// Is this local send the same as `m`, the confirmed message? By
    /// tmp_id, otherwise (the service doesn't always return our tmp_id, e.g. RCS
    /// through the server): from me, same text, same number of attachments, less than
    /// 10 minutes apart.
    pub fn local_pour(&self, m: &Msg) -> bool {
        if !self.local() || m.local() {
            return false;
        }
        if !m.tmp_id.is_empty() && self.tmp_id == m.tmp_id {
            return true;
        }
        m.from_me
            && self.text == m.text
            && self.attachments.len() == m.attachments.len()
            && (m.time - self.time).abs() < 10 * 60 * 1000
    }
}

/// The index of the local send that `m` confirms, if any.
pub fn local_confirme(liste: &[Msg], m: &Msg) -> Option<usize> {
    liste.iter().position(|x| x.local_pour(m))
}

/// The most recent page of a thread (`page`, fresh answer from the bridge) merged
/// with what we had (`anc`): the page is authoritative within its range (a message
/// no longer in it was removed); from `anc` we keep local sends not yet
/// confirmed, whatever is newer than the page (arrived meanwhile)
/// and, if the page touches `anc` (its oldest message is in it), whatever is
/// older than it (pages already loaded upward). No duplicate ids.
pub fn fusionner_page(anc: &[Msg], page: Vec<Msg>) -> Vec<Msg> {
    let ids: HashSet<&str> = page.iter().map(|m| m.id.as_str()).collect();
    let tmps: HashSet<&str> = page.iter().map(|m| m.tmp_id.as_str()).filter(|t| !t.is_empty()).collect();
    let premier = page.iter().map(|m| m.time).min();
    let dernier = page.iter().map(|m| m.time).max();
    let touche = page.iter().min_by_key(|m| m.time).is_some_and(|p| anc.iter().any(|m| m.id == p.id));
    let mut garde: Vec<Msg> = anc
        .iter()
        .filter(|m| !ids.contains(m.id.as_str()) && !(!m.tmp_id.is_empty() && tmps.contains(m.tmp_id.as_str())))
        // A local send the page confirms (even without tmp_id) disappears.
        .filter(|m| !page.iter().any(|p| m.local_pour(p)))
        .filter(|m| {
            m.local()
                || dernier.is_some_and(|d| m.time > d)
                || (touche && premier.is_some_and(|p| m.time < p))
        })
        .cloned()
        .collect();
    let mut r = page;
    let mut vus: HashSet<String> = HashSet::new();
    r.retain(|m| vus.insert(m.id.clone()));
    r.append(&mut garde);
    r.sort_by_key(|m| m.time);
    r
}

/// A copy (the server's `"cache":true` answer) added to what we have:
/// by id, the copy replaces the message we had; nothing is removed.
pub fn fusionner_copie(anc: &[Msg], copie: Vec<Msg>) -> Vec<Msg> {
    let mut r: Vec<Msg> = anc.to_vec();
    for m in copie {
        match r.iter().position(|x| x.id == m.id || (!m.tmp_id.is_empty() && x.tmp_id == m.tmp_id)).or_else(|| local_confirme(&r, &m)) {
            Some(i) => r[i] = m,
            None => r.push(m),
        }
    }
    r.sort_by_key(|m| m.time);
    r
}

#[cfg(test)]
mod essais {
    use super::*;
    use serde_json::json;

    fn m(id: &str, t: i64) -> Msg {
        serde_json::from_value(json!({"id": id, "conv": "c", "time": t, "text": id})).unwrap()
    }

    fn ids(l: &[Msg]) -> Vec<&str> {
        l.iter().map(|m| m.id.as_str()).collect()
    }

    #[test]
    fn page_puis_copie_sans_doublon() {
        // The server's cache arrives first, then the bridge's answer.
        let copie = vec![m("a", 1), m("b", 2), m("c", 3)];
        let l = fusionner_copie(&[], copie);
        let l = fusionner_page(&l, vec![m("b", 2), m("c", 3), m("d", 4)]);
        assert_eq!(ids(&l), ["a", "b", "c", "d"]);
        // The copy, again: nothing is duplicated.
        let l = fusionner_copie(&l, vec![m("c", 3), m("d", 4)]);
        assert_eq!(ids(&l), ["a", "b", "c", "d"]);
    }

    #[test]
    fn page_fait_foi_dans_sa_plage() {
        // "b" was removed; "e" arrived during the request; a local send is pending.
        let mut local = m("tmp1", 9);
        local.tmp_id = "tmp1".into();
        let anc = vec![m("a", 1), m("b", 2), m("c", 3), m("e", 8), local];
        let l = fusionner_page(&anc, vec![m("a", 1), m("c", 3), m("d", 4)]);
        assert_eq!(ids(&l), ["a", "c", "d", "e", "tmp1"]);
    }

    #[test]
    fn page_sans_lien_remplace() {
        // An old (disk) cache that doesn't touch the page: no gap.
        let anc = vec![m("v1", 1), m("v2", 2)];
        let l = fusionner_page(&anc, vec![m("n1", 100), m("n2", 101)]);
        assert_eq!(ids(&l), ["n1", "n2"]);
        // A page that touches: older messages loaded upward stay.
        let anc = vec![m("v1", 1), m("v2", 2), m("n1", 100)];
        let l = fusionner_page(&anc, vec![m("n1", 100), m("n2", 101)]);
        assert_eq!(ids(&l), ["v1", "v2", "n1", "n2"]);
    }

    #[test]
    fn envoi_confirme_remplace_le_local() {
        let mut local = m("tmp1", 5);
        local.tmp_id = "tmp1".into();
        let mut confirme = m("vrai", 5);
        confirme.tmp_id = "tmp1".into();
        let l = fusionner_page(&[m("a", 1), local], vec![m("a", 1), confirme]);
        assert_eq!(ids(&l), ["a", "vrai"]);
    }

    #[test]
    fn faire_borne_et_garde_les_pieces() {
        let mut messages = HashMap::new();
        for f in 0..(FILS_MAX + 10) {
            let l: Vec<Msg> = (0..(MSGS_MAX as i64 + 5)).map(|i| m(&format!("{f}-{i}"), f as i64 * 1000 + i)).collect();
            messages.insert(format!("f{f}"), l);
        }
        let c = CacheLocal::faire("local", &[], &[], &messages, &HashMap::new(), &HashMap::new(), &HashMap::new());
        assert_eq!(c.fils.len(), FILS_MAX);
        // The most recent are kept, each bounded, with "older ones".
        assert!(c.fils.contains_key(&format!("f{}", FILS_MAX + 9)));
        assert!(!c.fils.contains_key("f0"));
        let f = &c.fils[&format!("f{}", FILS_MAX + 9)];
        assert_eq!(f.items.len(), MSGS_MAX);
        assert!(f.more);
        let texte = serde_json::to_string(&c).unwrap();
        let relu: CacheLocal = serde_json::from_str(&texte).unwrap();
        assert_eq!(relu.fils.len(), FILS_MAX);
    }
}
