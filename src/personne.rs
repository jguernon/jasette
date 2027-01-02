//! The person profile: touching the name or avatar in the header of a
//! one-on-one conversation opens a sheet with their large avatar, their thought
//! (the « Quoi de neuf ? » note), and the other services where this same
//! person exists; touching a row opens that service's conversation.
//!
//! Matching is done here, locally, without any request to the
//! services (serveur/PROTOCOLE.md §5.5, « Règle des personnes »):
//! - **sure**: the same phone number (Google, WhatsApp, Signal,
//!   Telegram);
//! - **suggested**: a very close name, or the exact name of a phone
//!   contact that carries the number of one of the person's conversations.
//!
//! Links made by hand (`personnes` mark) and refusals (`personnes_refus`
//! mark) are shared by the Jasette server.

use super::*;
use pont::{ContactPerso, Personne};
use std::collections::BTreeMap;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

// ---------------------------------------------------------------------------
// Matching (no UI: tested below)
// ---------------------------------------------------------------------------

/// A number in E.164, North American style for numbers without a country code:
/// `(418) 555-1234`, `418-555-1234` → `+14185551234`; `1-418-555-1234`,
/// `+1 418 555 1234` → `+14185551234`; `+33 6 12 34 56 78` → `+33612345678`.
/// None under 7 digits (short numbers, addresses) or beyond 15.
pub(crate) fn e164(s: &str) -> Option<String> {
    let s = s.trim();
    // Not a number: letters (apart from a WhatsApp id's « @… », already removed).
    if s.chars().any(|c| c.is_alphabetic()) {
        return None;
    }
    let chiffres: String = s.chars().filter(char::is_ascii_digit).collect();
    let plus = s.starts_with('+') || s.starts_with("00");
    let chiffres = if s.starts_with("00") { chiffres[2..].to_string() } else { chiffres };
    if chiffres.len() < 7 || chiffres.len() > 15 {
        return None;
    }
    Some(if plus {
        format!("+{chiffres}")
    } else if chiffres.len() == 10 {
        format!("+1{chiffres}")
    } else if chiffres.len() == 11 && chiffres.starts_with('1') {
        format!("+{chiffres}")
    } else {
        format!("+{chiffres}")
    })
}

/// An E.164 number made readable: `+14185551234` → `+1 418-555-1234` (North
/// America); other countries stay as is.
pub(crate) fn numero_lisible(e164: &str) -> String {
    let c: String = e164.chars().filter(char::is_ascii_digit).collect();
    if c.len() == 11 && c.starts_with('1') {
        format!("+1 {}-{}-{}", &c[1..4], &c[4..7], &c[7..])
    } else {
        e164.to_string()
    }
}

/// A number's comparison key: its E.164.
pub(crate) fn cle_tel(s: &str) -> Option<String> {
    e164(s)
}

/// The number (E.164) of a one-on-one conversation, if known without asking
/// anything: Google (`number`, otherwise the member or the name if they are a
/// number), WhatsApp (the id `<numéro>@s.whatsapp.net`), Signal and Telegram
/// (the bridge's `number`; Signal: an id `+…`). Other services have none.
pub(crate) fn numero_de(id: &str, numero: &str, membre: Option<&str>, nom: &str) -> Option<String> {
    let svc = service_de(id);
    let brut = &id[svc.prefixe().len()..];
    match svc {
        Service::GoogleMessages => cle_tel(numero)
            .or_else(|| membre.filter(|m| est_numero(m)).and_then(cle_tel))
            .or_else(|| est_numero(nom).then(|| cle_tel(nom)).flatten()),
        Service::Sms => cle_tel(numero),
        Service::WhatsApp => brut.strip_suffix("@s.whatsapp.net").and_then(|n| cle_tel(&format!("+{n}"))),
        Service::Signal => cle_tel(numero).or_else(|| brut.starts_with('+').then(|| cle_tel(brut)).flatten()),
        Service::Telegram => cle_tel(numero),
        _ => None,
    }
}

/// The words of a name, folded (no accents or case), without punctuation,
/// sorted (first/last name order doesn't matter).
pub(crate) fn mots(nom: &str) -> Vec<String> {
    let plie: String = plier(nom).chars().map(|c| if c.is_alphanumeric() { c } else { ' ' }).collect();
    let mut m: Vec<String> = plie.split_whitespace().map(str::to_string).collect();
    m.sort();
    m
}

/// The edit distance (Levenshtein), in characters.
fn distance(a: &str, b: &str) -> usize {
    let b: Vec<char> = b.chars().collect();
    let mut ligne: Vec<usize> = (0..=b.len()).collect();
    for (i, ca) in a.chars().enumerate() {
        let mut prec = ligne[0];
        ligne[0] = i + 1;
        for j in 0..b.len() {
            let tmp = ligne[j + 1];
            ligne[j + 1] = if ca == b[j] { prec } else { 1 + prec.min(ligne[j]).min(ligne[j + 1]) };
            prec = tmp;
        }
    }
    ligne[b.len()]
}

/// Two very close names? Same words (accents, case, punctuation and
/// order ignored); or, for two names of at least two words, an abbreviated word
/// (« Steph » for « Stephanie », at least 4 letters) or a typo
/// (one letter per 8). A name that is too short (under 4 letters) or
/// a number is not compared.
pub(crate) fn noms_proches(a: &str, b: &str) -> bool {
    if est_numero(a) || est_numero(b) {
        return false;
    }
    let (ma, mb) = (mots(a), mots(b));
    let long = |m: &[String]| m.iter().map(String::len).sum::<usize>();
    if ma.is_empty() || mb.is_empty() || long(&ma) < 4 || long(&mb) < 4 {
        return false;
    }
    if ma == mb {
        return true;
    }
    if ma.len() < 2 || ma.len() != mb.len() {
        return false;
    }
    // An abbreviated word: each word of one equals a word of the other, or
    // is its start (at least 4 letters), and at least one is equal.
    let abrege = |x: &[String], y: &[String]| {
        let mut restants: Vec<&String> = y.iter().collect();
        let mut egaux = 0;
        for m in x {
            if let Some(i) = restants.iter().position(|r| *r == m) {
                restants.remove(i);
                egaux += 1;
            } else if let Some(i) = restants.iter().position(|r| m.len() >= 4 && (r.starts_with(m.as_str()) || m.starts_with(r.as_str())) && r.len().min(m.len()) >= 4) {
                restants.remove(i);
            } else {
                return false;
            }
        }
        egaux >= 1
    };
    if abrege(&ma, &mb) {
        return true;
    }
    let (ja, jb) = (ma.join(" "), mb.join(" "));
    let tolere = ja.chars().count().min(jb.chars().count()) / 8;
    tolere >= 1 && distance(&ja, &jb) <= tolere
}

/// A candidate conversation: one-on-one, not a large space.
#[derive(Clone, Debug)]
pub(crate) struct Candidat {
    pub id: String,
    pub nom: String,
    /// Its number (E.164), if known.
    pub numero: Option<String>,
}

/// Why a conversation is on the profile.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Lien {
    /// The conversation the profile was opened from.
    Ancre,
    /// Linked by hand (`personnes` mark).
    Main,
    /// The same phone number: sure.
    Numero,
}

/// Why a conversation is suggested.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Raison {
    /// The exact name of a phone contact that carries the number of one of the
    /// person's conversations.
    Contact,
    /// A very close name.
    Nom,
}

/// The person around a conversation: their conversations (the anchor
/// first) and the suggestions.
#[derive(Clone, Debug, Default)]
pub(crate) struct Groupe {
    pub membres: Vec<(String, Lien)>,
    pub suggestions: Vec<(String, Raison)>,
}

fn service_fiche(s: Service) -> &'static str {
    if s == Service::Sms { "SMS" } else { s.nom() }
}

impl Groupe {
    /// Project only the navigation rows. Edits still address the original
    /// person, so changing providers never rewrites the synchronized links.
    fn affiche(&self, ancre: &str, liens: &boite::LiensSms, r: &Reglages) -> Self {
        let mut resultat = Self::default();
        let mut vus = HashSet::new();
        let visible = |id: &str| !r.service_cache(service_de(id));
        for (id, lien) in &self.membres {
            let premier = if *lien == Lien::Ancre { ancre } else { id };
            for cible in std::iter::once(premier).chain(liens.autre(premier)) {
                if visible(cible) && vus.insert(cible.to_string()) {
                    let raison = if cible != premier && visible(premier) { Lien::Numero } else { *lien };
                    resultat.membres.push((cible.to_string(), raison));
                }
            }
        }
        for (id, raison) in &self.suggestions {
            let cible = liens.cible(id);
            if visible(cible) && vus.insert(cible.to_string()) {
                resultat.suggestions.push((cible.to_string(), *raison));
            }
        }
        resultat
    }

    pub fn ids(&self) -> Vec<String> {
        self.membres.iter().map(|(id, _)| id.clone()).collect()
    }
}

fn refuse(refus: &[(String, String)], a: &str, b: &str) -> bool {
    refus.iter().any(|(x, y)| (x == a && y == b) || (x == b && y == a))
}

/// At most this many suggestions.
const SUGGESTIONS_MAX: usize = 6;

/// The person of `ancre`, among `cands`: hand-made links first, then
/// the same number, step by step; a conversation refused with one
/// of the conversations already taken does not get in. Then the suggestions: the
/// other conversations (outside any other hand-made person) whose
/// name is very close to one of the person's conversations, or is the exact name of a
/// phone contact (`contacts`: name, E.164 number) that carries one of their
/// numbers.
pub(crate) fn regrouper(
    ancre: &str,
    cands: &[Candidat],
    personnes: &[Personne],
    refus: &[(String, String)],
    contacts: &[(String, String)],
) -> Groupe {
    let cand = |id: &str| cands.iter().find(|c| c.id == id);
    let mut g = Groupe::default();
    if cand(ancre).is_none() {
        return g;
    }
    g.membres.push((ancre.to_string(), Lien::Ancre));
    let mut i = 0;
    while i < g.membres.len() {
        let x = g.membres[i].0.clone();
        i += 1;
        let mut voisins: Vec<(String, Lien)> = Vec::new();
        for p in personnes.iter().filter(|p| p.convs.contains(&x)) {
            voisins.extend(p.convs.iter().filter(|c| **c != x).map(|c| (c.clone(), Lien::Main)));
        }
        if let Some(n) = cand(&x).and_then(|c| c.numero.as_ref()) {
            voisins.extend(cands.iter().filter(|c| c.id != x && c.numero.as_ref() == Some(n)).map(|c| (c.id.clone(), Lien::Numero)));
        }
        for (y, lien) in voisins {
            if cand(&y).is_none() || g.membres.iter().any(|(m, _)| *m == y) || g.membres.iter().any(|(m, _)| refuse(refus, m, &y)) {
                continue;
            }
            g.membres.push((y, lien));
        }
    }
    // The suggestions.
    let pris = |id: &str| g.membres.iter().any(|(m, _)| m == id);
    let numeros: Vec<&String> = g.membres.iter().filter_map(|(m, _)| cand(m)?.numero.as_ref()).collect();
    let noms: Vec<&str> = g.membres.iter().filter_map(|(m, _)| cand(m).map(|c| c.nom.as_str())).collect();
    // The names of phone contacts that carry one of the person's numbers.
    let noms_contacts: Vec<Vec<String>> =
        contacts.iter().filter(|(_, n)| numeros.contains(&n)).map(|(nom, _)| mots(nom)).filter(|m| !m.is_empty()).collect();
    let mut sugg: Vec<(String, Raison)> = Vec::new();
    for c in cands {
        if pris(&c.id)
            || g.membres.iter().any(|(m, _)| refuse(refus, m, &c.id))
            || personnes.iter().any(|p| p.convs.contains(&c.id))
        {
            continue;
        }
        let m = mots(&c.nom);
        if !est_numero(&c.nom) && !m.is_empty() && noms_contacts.contains(&m) {
            sugg.push((c.id.clone(), Raison::Contact));
        } else if noms.iter().any(|n| noms_proches(n, &c.nom)) {
            sugg.push((c.id.clone(), Raison::Nom));
        }
    }
    sugg.sort_by_key(|(_, r)| *r == Raison::Nom);
    sugg.truncate(SUGGESTIONS_MAX);
    g.suggestions = sugg;
    g
}

/// A new person id: « p », the time in ms, and a bit of randomness.
pub(crate) fn nouvel_id() -> String {
    use std::hash::{BuildHasher, Hasher};
    let mut h = std::collections::hash_map::RandomState::new().build_hasher();
    h.write_i64(maintenant_ms());
    format!("p{}{:04x}", maintenant_ms(), h.finish() & 0xffff)
}

fn ranger(a: &str, b: &str) -> (String, String) {
    if b < a { (b.to_string(), a.to_string()) } else { (a.to_string(), b.to_string()) }
}

/// « Lier » (link; or « Oui » on a suggestion): `x` joins the profile's
/// person (`groupe`: its conversations, the anchor first). Removed from any
/// other person; the person is created if needed; refusals between `x` and
/// the profile are cleared.
pub(crate) fn lier(personnes: &mut Vec<Personne>, refus: &mut Vec<(String, String)>, groupe: &[String], x: &str, id_neuf: String) {
    let Some(ancre) = groupe.first() else { return };
    if groupe.iter().any(|g| g == x) {
        return;
    }
    for p in personnes.iter_mut() {
        p.convs.retain(|c| c != x);
    }
    match personnes.iter().position(|p| p.convs.contains(ancre)).or_else(|| personnes.iter().position(|p| p.convs.iter().any(|c| groupe.contains(c)))) {
        Some(i) => personnes[i].convs.push(x.to_string()),
        None => personnes.push(Personne { id: id_neuf, convs: vec![ancre.clone(), x.to_string()], principal: String::new() }),
    }
    refus.retain(|(a, b)| !((a == x && groupe.contains(b)) || (b == x && groupe.contains(a))));
    *personnes = pont::nettoyer_personnes(std::mem::take(personnes));
}

/// « Délier » (unlink) `x` from the profile: removed from its person, and a refusal between
/// it and each other conversation of the profile (a shared number does not
/// bring it back).
pub(crate) fn delier(personnes: &mut Vec<Personne>, refus: &mut Vec<(String, String)>, groupe: &[String], x: &str) {
    for p in personnes.iter_mut() {
        p.convs.retain(|c| c != x);
    }
    *personnes = pont::nettoyer_personnes(std::mem::take(personnes));
    refuser(refus, groupe, x);
}

/// « Pas la même personne » (not the same person): a refusal between `x` and each conversation of the profile.
pub(crate) fn refuser(refus: &mut Vec<(String, String)>, groupe: &[String], x: &str) {
    for g in groupe.iter().filter(|g| *g != x) {
        refus.push(ranger(g, x));
    }
    *refus = pont::nettoyer_refus(std::mem::take(refus));
}

/// The main conversation of the person of `id`, if a main one is
/// chosen (and still linked): its name and photo apply to all.
pub(crate) fn principal_de<'a>(personnes: &'a [Personne], id: &str) -> Option<&'a str> {
    let p = personnes.iter().find(|p| p.convs.iter().any(|c| c == id))?;
    let x = p.principal.as_str();
    (!x.is_empty() && x != id && p.convs.iter().any(|c| c == x)).then_some(x)
}

/// « Utiliser ce nom et cette photo »: `x` becomes the person's main name (person created
/// if needed with the profile's conversations that belong to no one else).
pub(crate) fn choisir_principal(personnes: &mut Vec<Personne>, groupe: &[String], x: &str, id_neuf: String) {
    let Some(ancre) = groupe.first() else { return };
    let i = match personnes.iter().position(|p| p.convs.contains(ancre)).or_else(|| personnes.iter().position(|p| p.convs.iter().any(|c| groupe.contains(c)))) {
        Some(i) => i,
        None => {
            let libres: Vec<String> = groupe.iter().filter(|g| !personnes.iter().any(|p| p.convs.contains(g))).cloned().collect();
            personnes.push(Personne { id: id_neuf, convs: libres, principal: String::new() });
            personnes.len() - 1
        }
    };
    if !personnes[i].convs.iter().any(|c| c == x) {
        personnes[i].convs.push(x.to_string());
    }
    personnes[i].principal = x.to_string();
    *personnes = pont::nettoyer_personnes(std::mem::take(personnes));
}

// ---------------------------------------------------------------------------
// The name and photo chosen by hand (`contacts_perso` mark)
// ---------------------------------------------------------------------------

/// The `contacts_perso` entry that applies to `id` (PROTOCOLE.md §5.5,
/// « Règle des contacts perso »): its own, otherwise its person's main
/// one's, otherwise that of another of its conversations. Returns its key.
pub(crate) fn contact_perso_de<'a>(
    perso: &'a BTreeMap<String, ContactPerso>,
    personnes: &[Personne],
    id: &str,
) -> Option<(&'a str, &'a ContactPerso)> {
    if let Some((k, c)) = perso.get_key_value(id) {
        return Some((k.as_str(), c));
    }
    let p = personnes.iter().find(|p| p.convs.iter().any(|c| c == id))?;
    std::iter::once(&p.principal)
        .filter(|x| !x.is_empty())
        .chain(p.convs.iter())
        .find_map(|x| perso.get_key_value(x.as_str()))
        .map(|(k, c)| (k.as_str(), c))
}

/// The key under which to save the name and photo of the `groupe` profile (the anchor
/// first): that of the entry already applying to one of its conversations,
/// otherwise its person's main one, otherwise the anchor.
pub(crate) fn cle_contact_perso(perso: &BTreeMap<String, ContactPerso>, personnes: &[Personne], groupe: &[String]) -> String {
    let Some(ancre) = groupe.first() else { return String::new() };
    if let Some((k, _)) = groupe.iter().find_map(|id| contact_perso_de(perso, personnes, id)) {
        return k.to_string();
    }
    personnes
        .iter()
        .find(|p| p.convs.contains(ancre))
        .map(|p| p.principal.clone())
        .filter(|x| !x.is_empty())
        .unwrap_or_else(|| ancre.clone())
}

/// The profile's conversations (same number included) linked by hand into
/// a person, created if needed, without touching its main one: the chosen name
/// then applies to all. A conversation already in another person stays there.
pub(crate) fn relier_fiche(personnes: &mut Vec<Personne>, groupe: &[String], id_neuf: String) {
    let Some(ancre) = groupe.first() else { return };
    if groupe.len() < 2 {
        return;
    }
    let libres: Vec<String> = groupe.iter().filter(|g| !personnes.iter().any(|p| p.convs.contains(g))).cloned().collect();
    match personnes.iter().position(|p| p.convs.contains(ancre)).or_else(|| personnes.iter().position(|p| p.convs.iter().any(|c| groupe.contains(c)))) {
        Some(i) => personnes[i].convs.extend(libres),
        None => personnes.push(Personne { id: id_neuf, convs: libres, principal: String::new() }),
    }
    *personnes = pont::nettoyer_personnes(std::mem::take(personnes));
}

/// Saves the name (empty: the service's one) under `cle`; the photo and the
/// Google checkbox stay those of the entry, unless `photo` is given. An entry
/// with neither name nor photo disappears (like « Rétablir »).
pub(crate) fn poser_contact_perso(perso: &mut BTreeMap<String, ContactPerso>, cle: &str, nom: &str, photo: Option<String>, google: bool) {
    let mut e = perso.remove(cle).unwrap_or_default();
    e.nom = nom.trim().to_string();
    if let Some(p) = photo {
        e.photo = p;
    }
    e.google = google;
    perso.insert(cle.to_string(), e);
    *perso = pont::nettoyer_contacts_perso(std::mem::take(perso));
}

/// « Changer la photo »: `src` cropped to a centered square, reduced to 512 px
/// (at most), as JPEG, in `dossier` (named by its content). Returns its path.
pub(crate) fn photo_carree(src: &std::path::Path, dossier: &std::path::Path) -> Result<PathBuf, String> {
    let img = image::open(src).map_err(|e| e.to_string())?;
    let (l, h) = (img.width(), img.height());
    let cote = l.min(h);
    if cote == 0 {
        return Err("image vide".into());
    }
    let carre = img.crop_imm((l - cote) / 2, (h - cote) / 2, cote, cote);
    let cible = cote.min(512);
    let petite = if cible == cote { carre } else { carre.resize_exact(cible, cible, image::imageops::FilterType::Lanczos3) };
    let mut octets = Vec::new();
    image::codecs::jpeg::JpegEncoder::new_with_quality(&mut octets, 88)
        .encode_image(&petite.to_rgb8())
        .map_err(|e| e.to_string())?;
    use std::hash::{Hash, Hasher};
    let mut h = std::collections::hash_map::DefaultHasher::new();
    octets.hash(&mut h);
    std::fs::create_dir_all(dossier).map_err(|e| e.to_string())?;
    let chemin = dossier.join(format!("{:016x}.jpg", h.finish()));
    std::fs::write(&chemin, &octets).map_err(|e| e.to_string())?;
    Ok(chemin)
}

// ---------------------------------------------------------------------------
// The interface
// ---------------------------------------------------------------------------

/// The open profile: the conversation it was opened from, and the
/// « Lier une autre conversation… » picker (open, service chip).
#[derive(Clone, Default)]
pub(crate) struct Fiche {
    pub ancre: String,
    pub lier: bool,
    pub filtre: Option<Service>,
    /// The pencil window (name and photo), if it is open.
    pub edition: Option<EditionPerso>,
}

/// The pencil window: the chosen photo (already cropped, not yet
/// saved), the « Aussi dans les Contacts Google » checkbox and an error.
#[derive(Clone, Default)]
pub(crate) struct EditionPerso {
    pub photo: Option<PathBuf>,
    pub google: bool,
    pub erreur: Option<String>,
}

/// The size of the large avatar.
const GRAND: f32 = 140.;

impl Jasette {
    /// The main conversation of the person of `conv` (never for a group).
    pub(crate) fn principale_de(&self, conv: &Conv) -> Option<&Conv> {
        if conv.group || conv.large {
            return None;
        }
        let cle = self.liens_sms.identite(&conv.id);
        let x = principal_de(&self.reglages.personnes, cle).or_else(|| (cle != conv.id).then_some(cle))?;
        self.conv(x).filter(|c| !c.group)
    }

    /// The `contacts_perso` entry that applies to `conv` (never for a group), and its key.
    pub(crate) fn contact_perso(&self, conv: &Conv) -> Option<(&str, &ContactPerso)> {
        if conv.group || conv.large {
            return None;
        }
        contact_perso_de(&self.reglages.contacts_perso, &self.reglages.personnes, &conv.id)
            .or_else(|| contact_perso_de(&self.reglages.contacts_perso, &self.reglages.personnes, self.liens_sms.autre(&conv.id)?))
    }

    /// The photo chosen by hand for `conv` (its local copy), if there is one.
    pub(crate) fn photo_perso(&self, conv: &Conv) -> Option<&PathBuf> {
        // A group: its photo seen only in Jasette (src/fiche_groupe.rs), keyed by its own id.
        if conv.group && !conv.large {
            return self.photo_locale_groupe(&conv.id);
        }
        let (cle, _) = self.contact_perso(conv)?;
        self.photos_perso.get(cle)
    }

    /// The bridge going through the Jasette server (client mode), if there is one.
    pub(crate) fn pont_distant(&self) -> Option<&pont::Pont> {
        self.pont
            .as_ref()
            .filter(|p| p.serveur_principal())
            .or_else(|| SERVICES_META.iter().find_map(|s| self.meta(*s).pont.as_ref().filter(|p| p.serveur_principal())))
    }

    /// The local copies of `contacts_perso` photos: the file itself
    /// (local mode, or photo chosen here), otherwise the copy received from the server.
    pub(crate) fn maj_photos_perso(&mut self) {
        let mut r = HashMap::new();
        for (cle, c) in &self.reglages.contacts_perso {
            if c.photo.is_empty() {
                continue;
            }
            let p = PathBuf::from(&c.photo);
            let local = if cle.starts_with("@mood/") && let Some(config) = serveur_actif(&self.reglages) {
                let bridge = self.pont_distant();
                let cached = bridge.and_then(|x| x.photo_locale(&c.photo))
                    .or_else(|| pont::photo_en_cache(config, &c.photo));
                if cached.is_none() && let Some(bridge) = bridge {
                    bridge.prendre_photo(&c.photo);
                }
                cached
            } else if p.is_file() {
                Some(p)
            } else {
                self.pont_distant().and_then(|x| x.photo_locale(&c.photo))
            };
            if let Some(l) = local {
                r.insert(cle.clone(), l);
            }
        }
        self.photos_perso = r;
    }

    /// The name shown everywhere for a conversation: the one chosen by hand
    /// (the profile's pencil), otherwise that of its person's main one,
    /// otherwise its own. Search also finds the original name.
    pub(crate) fn nom_affiche(&self, conv: &Conv) -> String {
        if let Some((_, c)) = self.contact_perso(conv).filter(|(_, c)| !c.nom.is_empty()) {
            return c.nom.clone();
        }
        let principal = self.principale_de(conv).map(|p| p.name.trim()).filter(|n| !n.is_empty());
        let mut nom = principal.unwrap_or(conv.name.trim());
        if matches!(service_de(&conv.id), Service::Sms | Service::GoogleMessages) && !conv.group
            && (nom.is_empty() || est_numero(nom))
        {
            if let Some(n) = std::iter::once(conv)
                .chain(self.liens_sms.autre(&conv.id).and_then(|id| self.conv(id)))
                .map(|c| c.name.trim()).find(|n| !n.is_empty() && !est_numero(n))
            {
                nom = n;
            } else if let Some(tel) = cle_tel(&conv.number) {
                let mut noms = self.contacts_tel.iter().filter(|(_, n)| *n == tel).map(|(n, _)| n.as_str());
                if let Some(n) = noms.next() && noms.all(|autre| autre == n) {
                    nom = n;
                }
            }
        }
        if nom.is_empty() { t("Sans nom").to_string() } else { nom.to_string() }
    }

    /// The avatar shown everywhere for a conversation (see `photo_conv`).
    /// Circled if the contact has a story (src/stories.rs).
    pub(crate) fn avatar_affiche(&self, conv: &Conv, taille: f32) -> AnyElement {
        let nom = self.nom_affiche(conv);
        self.avatar_story(conv, taille, |t| self.avatar_conv(conv, &nom, t))
    }

    /// The known one-on-one conversations (loaded, archived or cached),
    /// without duplicates; private ones only in the Private view.
    pub(crate) fn candidats_personne(&self) -> Vec<Candidat> {
        let prive = self.vue_privee();
        let mut vus = HashSet::new();
        self.convs
            .iter()
            .chain(self.archives.iter())
            .chain(self.fantomes.iter())
            .filter(|c| !c.group && !c.large && vus.insert(c.id.as_str()))
            .filter(|c| prive || !self.privee(&c.id))
            .map(|c| Candidat {
                id: c.id.clone(),
                nom: c.name.clone(),
                numero: numero_de(&c.id, &c.number, c.members.first().map(String::as_str), &c.name),
            })
            .collect()
    }

    /// The person of this conversation.
    pub(crate) fn groupe_personne(&self, ancre: &str) -> Groupe {
        let ancre = self.liens_sms.identite(ancre);
        let mut cands = self.candidats_personne();
        cands.retain(|c| self.liens_sms.identite(&c.id) == c.id);
        // Unmatched or ambiguous SMS threads must not join a profile by number.
        for c in &mut cands {
            if service_de(&c.id) == Service::Sms && self.liens_sms.autre(&c.id).is_none() {
                c.numero = None;
            }
        }
        regrouper(ancre, &cands, &self.reglages.personnes, &self.reglages.personnes_refus, &self.contacts_tel)
    }

    /// Opens the profile (one-on-one conversation only).
    pub(crate) fn ouvrir_fiche(&mut self, id: &str) {
        if self.conv(id).is_some_and(|c| !c.group && !c.large) {
            self.menu_conv = false;
            self.fiche = Some(Fiche { ancre: id.to_string(), ..Default::default() });
        }
    }

    /// The person marks changed here: kept and shared.
    fn personnes_changees(&mut self) {
        self.marques_changees();
    }

    fn fiche_lier(&mut self, x: &str) {
        let x = self.liens_sms.identite(x);
        let Some(f) = self.fiche.as_ref() else { return };
        let groupe = self.groupe_personne(&f.ancre).ids();
        lier(&mut self.reglages.personnes, &mut self.reglages.personnes_refus, &groupe, x, nouvel_id());
        if let Some(f) = self.fiche.as_mut() {
            f.lier = false;
        }
        self.personnes_changees();
    }

    fn fiche_delier(&mut self, x: &str) {
        let x = self.liens_sms.identite(x);
        let Some(f) = self.fiche.as_ref() else { return };
        let groupe = self.groupe_personne(&f.ancre).ids();
        delier(&mut self.reglages.personnes, &mut self.reglages.personnes_refus, &groupe, x);
        self.personnes_changees();
    }

    fn fiche_refuser(&mut self, x: &str) {
        let x = self.liens_sms.identite(x);
        let Some(f) = self.fiche.as_ref() else { return };
        let groupe = self.groupe_personne(&f.ancre).ids();
        refuser(&mut self.reglages.personnes_refus, &groupe, x);
        self.personnes_changees();
    }

    fn fiche_principal(&mut self, x: &str) {
        let x = self.liens_sms.identite(x);
        let Some(f) = self.fiche.as_ref() else { return };
        let groupe = self.groupe_personne(&f.ancre).ids();
        choisir_principal(&mut self.reglages.personnes, &groupe, x, nouvel_id());
        self.personnes_changees();
    }

    /// The number of the profile's person (E.164), if known.
    fn numero_fiche(&self, groupe: &Groupe) -> Option<String> {
        let ids = groupe.ids();
        self.candidats_personne().into_iter().filter(|c| ids.contains(&c.id)).find_map(|c| c.numero)
    }

    /// The large avatar's pencil: opens the window, the chosen name in the field.
    fn ouvrir_edition(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(f) = self.fiche.as_ref() else { return };
        let ids = self.groupe_personne(&f.ancre).ids();
        let (nom, google) = self.perso_fiche(&ids).map(|(_, c)| (c.nom.clone(), c.google)).unwrap_or_default();
        if let Some(f) = self.fiche.as_mut() {
            f.edition = Some(EditionPerso { photo: None, google, erreur: None });
        }
        self.fiche_nom.update(cx, |s, cx| {
            s.set_value(nom, window, cx);
            s.focus(window, cx);
        });
        cx.notify();
    }

    /// « Changer la photo »: the file picker (like
    /// attachments), then the 512 px square crop, off the UI thread.
    fn choisir_photo_perso(&mut self, cx: &mut Context<Self>) {
        let choix = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            let Ok(Ok(Some(chemins))) = choix.await else { return };
            let Some(src) = chemins.into_iter().next() else { return };
            let dossier = dossier_medias().join("contacts");
            let r = cx.background_executor().spawn(async move { photo_carree(&src, &dossier) }).await;
            let _ = this.update(cx, |this, cx| {
                if let Some(e) = this.fiche.as_mut().and_then(|f| f.edition.as_mut()) {
                    match r {
                        Ok(p) => {
                            e.photo = Some(p);
                            e.erreur = None;
                        }
                        Err(err) => e.erreur = Some(format!("{} : {err}", t("Image illisible"))),
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    /// « Enregistrer » (save): the `contacts_perso` mark (the name right away; the
    /// photo too in local mode, otherwise once uploaded to the server).
    pub(crate) fn enregistrer_perso(&mut self, cx: &mut Context<Self>) {
        let Some(f) = self.fiche.as_ref() else { return };
        let Some(e) = f.edition.clone() else { return };
        let ancre = f.ancre.clone();
        let nom = self.fiche_nom.read(cx).value().trim().to_string();
        let groupe = self.groupe_personne(&ancre).ids();
        self.garder_groupes(&groupe);
        relier_fiche(&mut self.reglages.personnes, &groupe, nouvel_id());
        let cle = cle_contact_perso(&self.reglages.contacts_perso, &self.reglages.personnes, &groupe);
        if cle.is_empty() {
            return;
        }
        let mut photo = None;
        if let Some(local) = e.photo {
            let sortie = self.photos_televersees.clone();
            let (c, google) = (cle.clone(), e.google);
            let distant = self.pont_distant().is_some_and(|p| {
                p.televerser_photo(local.clone(), move |r| {
                    if let Ok(mut v) = sortie.lock() {
                        v.push((c, google, r));
                    }
                })
            });
            if !distant {
                photo = Some(local.to_string_lossy().into_owned());
            } else {
                // While waiting for the server: already shown here.
                self.photos_perso.insert(cle.clone(), local);
            }
        }
        // A photo on its way to the server will enter the mark when it arrives
        // (photo_perso_televersee); an entry with neither name nor photo is never in it.
        poser_contact_perso(&mut self.reglages.contacts_perso, &cle, &nom, photo, e.google);
        if let Some(f) = self.fiche.as_mut() {
            f.edition = None;
        }
        self.marques_changees();
        // The photo on its way stays shown until the server answers.
        self.photos_perso_a_faire = false;
        cx.notify();
    }

    /// A personal contact's photo reached the server: its path goes into the mark.
    pub(crate) fn photo_perso_televersee(&mut self, cle: &str, google: bool, r: Result<String, String>) {
        match r {
            Ok(distant) => {
                let e = self.reglages.contacts_perso.get(cle).cloned().unwrap_or_default();
                poser_contact_perso(&mut self.reglages.contacts_perso, cle, &e.nom, Some(distant), e.google || google);
                self.marques_changees();
            }
            Err(err) => {
                self.erreur = Some(format!("{} : {err}", t("La photo n'a pas pu être envoyée au serveur Jasette")));
                self.photos_perso_a_faire = true;
            }
        }
    }

    /// « Rétablir » (restore): no more name or photo chosen by hand.
    fn retablir_perso(&mut self, cx: &mut Context<Self>) {
        let Some(f) = self.fiche.as_ref() else { return };
        let ids = self.groupe_personne(&f.ancre).ids();
        while let Some(cle) = self.perso_fiche(&ids).map(|(k, _)| k.to_string()) {
            self.reglages.contacts_perso.remove(&cle);
        }
        if let Some(f) = self.fiche.as_mut() {
            f.edition = None;
        }
        self.marques_changees();
        cx.notify();
    }

    /// The pencil: a small round badge (square in EGA, Live and Sirène) on the bottom of the large avatar.
    fn crayon_avatar(&self, taille: f32, fond: Hsla, cx: &mut Context<Self>) -> impl IntoElement {
        let carre = th().ega || retro::retro();
        let d = (taille * 0.25).max(26.);
        div()
            .id("fiche-crayon")
            .absolute()
            .right(px(if carre { -4. } else { taille * 0.02 }))
            .bottom(px(if carre { -4. } else { taille * 0.02 }))
            .size(px(d))
            .when(!carre, |b| b.rounded(px(d)))
            .bg(th().accent)
            .border_3()
            .border_color(fond)
            .when(th().ega, |b| b.shadow(ombre_dure(2.)))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.opacity(0.85))
            .tooltip(|w, cx| gpui_component::tooltip::Tooltip::new(t("Changer le nom et la photo")).build(w, cx))
            .on_click(cx.listener(|this, _, window, cx| {
                cx.stop_propagation();
                this.ouvrir_edition(window, cx);
            }))
            .child(icone("pencil", d * 0.46, if th().ega { c(EGA_NOIR) } else { blanc(1.) }))
    }

    /// The pencil window: the preview, « Changer la photo », the Name field, the
    /// Google checkbox (server mode, person with a number) and the buttons.
    fn fenetre_edition(&self, groupe: &Groupe, ancre: &Conv, e: &EditionPerso, cx: &mut Context<Self>) -> AnyElement {
        let ids = groupe.ids();
        let existe = self.perso_fiche(&ids).is_some();
        let saisi = self.fiche_nom.read(cx).value().trim().to_string();
        let nom = if saisi.is_empty() { self.nom_service_personne(groupe) } else { saisi };
        let photo = e.photo.clone().or_else(|| self.meilleure_photo(groupe));
        let offrir_google = self.pont_distant().is_some() && self.numero_fiche(groupe).is_some();
        let mut boite = div()
            .id("fiche-edition")
            .w(px(380.))
            .max_w_full()
            .p(px(20.))
            .flex()
            .flex_col()
            .gap(px(14.))
            .bg(th().menu)
            .border_1()
            .border_color(th().trait_fin)
            .rounded(rayon(20.))
            .when(th().ega, |d| d.shadow(ombre_dure(6.)))
            .when(!th().ega && !retro::retro(), |d| d.shadow(ombre_verre()))
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(div().text_size(px(17.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(t("Changer le nom et la photo")))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(16.))
                    .child(avatar(&nom, &ancre.color, false, photo.as_ref(), 84.))
                    .child(
                        div().flex().flex_col().gap(px(6.)).child(
                            Self::bouton_fiche("edition-photo", t("Changer la photo"), false).on_click(cx.listener(|this, _, _, cx| {
                                this.choisir_photo_perso(cx);
                            })),
                        ),
                    ),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(6.))
                    .child(div().text_size(px(12.)).font_weight(FontWeight::BOLD).text_color(th().texte_pale).child(t("Nom")))
                    .child(champ_surface().px(px(10.)).py(px(1.)).child(Input::new(&self.fiche_nom).appearance(false).cleanable(true))),
            );
        if offrir_google {
            boite = boite.child(div().mx(px(-16.)).child(ligne_interrupteur(
                "edition-google",
                t("Aussi dans les Contacts Google"),
                t("Le téléphone jumelé l'enregistre dans son carnet, s'il en a la permission."),
                e.google,
                cx.listener(|this, _, _, cx| {
                    if let Some(e) = this.fiche.as_mut().and_then(|f| f.edition.as_mut()) {
                        e.google = !e.google;
                    }
                    cx.notify();
                }),
            )));
        }
        if let Some(err) = &e.erreur {
            boite = boite.child(div().text_size(px(12.)).text_color(th().danger).child(err.clone()));
        }
        let mut pied = div().flex().flex_row().items_center().gap(px(8.)).pt(px(4.));
        if existe {
            pied = pied.child(Self::bouton_fiche("edition-retablir", t("Rétablir"), false).on_click(cx.listener(|this, _, _, cx| {
                this.retablir_perso(cx);
            })));
        }
        pied = pied
            .child(div().flex_1())
            .child(Self::bouton_fiche("edition-annuler", t("Annuler"), false).on_click(cx.listener(|this, _, _, cx| {
                if let Some(f) = this.fiche.as_mut() {
                    f.edition = None;
                }
                cx.notify();
            })))
            .child(Self::bouton_fiche("edition-enregistrer", t("Enregistrer"), true).on_click(cx.listener(|this, _, _, cx| {
                this.enregistrer_perso(cx);
            })));
        boite = boite.child(pied);
        div()
            .id("fiche-edition-voile")
            .absolute()
            .top_0()
            .left_0()
            .right_0()
            .bottom_0()
            .bg(hsla(0., 0., 0., if th().sombre || th().ega { 0.45 } else { 0.2 }))
            .flex()
            .items_center()
            .justify_center()
            .on_click(cx.listener(|this, _, _, cx| {
                cx.stop_propagation();
                if let Some(f) = this.fiche.as_mut() {
                    f.edition = None;
                }
                cx.notify();
            }))
            .child(boite)
            .into_any_element()
    }

    /// The person's name: that of the main conversation, otherwise
    /// that of the conversation the profile was opened from.
    pub(crate) fn nom_personne(&self, groupe: &Groupe) -> String {
        let ids = groupe.ids();
        if let Some(n) = self.perso_fiche(&ids).map(|(_, c)| c.nom.clone()).filter(|n| !n.is_empty()) {
            return n;
        }
        self.nom_service_personne(groupe)
    }

    /// The profile's `contacts_perso` entry (one of its conversations), and its key.
    pub(crate) fn perso_fiche(&self, ids: &[String]) -> Option<(&str, &ContactPerso)> {
        ids.iter().find_map(|id| contact_perso_de(&self.reglages.contacts_perso, &self.reglages.personnes, id))
    }

    /// The person's name according to the services (without the name chosen by hand).
    fn nom_service_personne(&self, groupe: &Groupe) -> String {
        let ids = groupe.ids();
        let principal = self
            .reglages
            .personnes
            .iter()
            .find(|p| !p.principal.is_empty() && p.convs.iter().any(|c| ids.contains(c)))
            .map(|p| p.principal.clone())
            .filter(|p| ids.contains(p));
        let id = principal.or_else(|| ids.first().cloned()).unwrap_or_default();
        self.conv(&id).map(|c| c.name.clone()).filter(|n| !n.is_empty()).unwrap_or_else(|| t("Sans nom").to_string())
    }

    /// The best photo among the person's conversations: the one with the
    /// biggest file (usually the largest).
    fn meilleure_photo(&self, groupe: &Groupe) -> Option<PathBuf> {
        let ids = groupe.ids();
        // The photo chosen by hand wins.
        if let Some(p) = self.perso_fiche(&ids).and_then(|(cle, _)| self.photos_perso.get(cle)) {
            return Some(p.clone());
        }
        self.meilleure_photo_service(groupe)
    }

    /// The best photo according to the services (without the one chosen by hand).
    fn meilleure_photo_service(&self, groupe: &Groupe) -> Option<PathBuf> {
        // The main one's photo, if it has one, wins.
        let ids = groupe.ids();
        if let Some(p) = ids.iter().filter_map(|id| self.conv(id)).find_map(|c| self.principale_de(c)).and_then(|p| self.photo_propre(p)) {
            return Some(p.clone());
        }
        groupe
            .membres
            .iter()
            .filter_map(|(id, _)| self.photo_conv(self.conv(id)?))
            .max_by_key(|p| std::fs::metadata(p).map(|m| m.len()).unwrap_or(0))
            .cloned()
    }

    /// The person's thought: their note (the service, the text, the time left).
    fn pensee(&self, groupe: &Groupe) -> Option<(Service, String, Option<i64>)> {
        if !self.reglages.notes_contacts {
            return None;
        }
        groupe.membres.iter().find_map(|(id, _)| {
            let n = self.notes.contacts.get(id)?;
            let reste = (n.time > 0).then(|| n.time + 24 * 3600 * 1000 - maintenant_ms()).filter(|r| *r > 0);
            Some((service_de(id), n.text.clone(), reste))
        })
    }

    /// A small text button of the profile.
    fn bouton_fiche(id: impl Into<gpui::ElementId>, texte: impl Into<SharedString>, plein: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .flex_none()
            .px(px(12.))
            .py(px(5.))
            .rounded(rayon(999.))
            .text_size(px(12.5))
            .font_weight(FontWeight::SEMIBOLD)
            .cursor_pointer()
            .when(plein, |d| d.bg(th().accent).text_color(if th().ega { c(EGA_NOIR) } else { blanc(1.) }))
            .when(!plein, |d| d.bg(th().menu_champ).text_color(th().texte_fort).border_1().border_color(th().trait_fin))
            .hover(|s| s.opacity(0.85))
            .child(texte.into())
    }

    /// The thought bubble above the large avatar: the text in large, and
    /// three small circles going down toward the head.
    fn bulle_pensee(svc: Service, texte: String, reste: Option<i64>) -> Div {
        let carre = th().ega || retro::retro();
        let fond = if th().ega { c(EGA_NOIR) } else { ton(blanc(1.), th().menu_champ) };
        let bord = if th().ega { th().texte_pale } else { ton(blanc(1.), th().trait_fin) };
        let rond = |t: f32| {
            div().size(px(t)).flex_none().when(!carre, |d| d.rounded(px(t))).bg(fond).border_1().border_color(bord).when(!carre, |d| d.shadow(ombre_flottante()))
        };
        let legende = match reste {
            Some(r) => format!("{} · {}", svc.nom(), notes::restant_court(r)),
            None => svc.nom().to_string(),
        };
        div()
            .flex()
            .flex_col()
            .items_center()
            .child(
                div()
                    .max_w(px(320.))
                    .px(px(18.))
                    .py(px(10.))
                    .when(!carre, |d| d.rounded(px(22.)).shadow(ombre_flottante()))
                    .bg(fond)
                    .border_1()
                    .border_color(bord)
                    .flex()
                    .flex_col()
                    .items_center()
                    .gap(px(2.))
                    .child(div().text_size(px(19.)).line_height(px(25.)).text_color(th().texte_fort).text_center().child(texto_emoji(texte)))
                    .child(div().text_size(px(11.)).text_color(th().texte_pale).child(legende)),
            )
            .child(div().pt(px(3.)).pl(px(34.)).child(rond(11.)))
            .child(div().pt(px(1.)).pl(px(54.)).child(rond(6.)))
    }

    /// The person profile (sheet over the app), if it is open.
    pub(crate) fn fiche_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let f = self.fiche.clone()?;
        let ancre = self.conv(&f.ancre)?.clone();
        let origine = self.groupe_personne(&f.ancre);
        let nom = self.nom_personne(&origine);
        let photo = self.meilleure_photo(&origine);
        let groupe = origine.affiche(&f.ancre, &self.liens_sms, &self.reglages);
        let en_ligne = groupe.membres.iter().any(|(id, _)| self.conv(id).is_some_and(|c| self.en_ligne(c)));
        let fond_feuille = if th().sombre || retro::retro() || th().ega { th().menu } else { blanc(0.97) };

        let fermer = div()
            .id("fiche-fermer")
            .absolute()
            .top(px(12.))
            .right(px(12.))
            .size(px(30.))
            .rounded(rayon(999.))
            .flex()
            .items_center()
            .justify_center()
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(|this, _, _, cx| {
                this.fiche = None;
                cx.notify();
            }))
            .child(icone("x", 16., th().texte_pale));

        // The top: the thought, the large avatar, the name and the names per service.
        // During « Lier une autre conversation… », the avatar gets smaller.
        let grand_t = if f.lier { 72. } else { GRAND };
        let crayon = (!f.lier).then(|| self.crayon_avatar(grand_t, fond_feuille, cx));
        // The story of one of the person's accounts (src/stories.rs): a circle
        // around the large avatar (the pencil keeps its gesture) and « Voir la story ».
        let story = groupe
            .membres
            .iter()
            .filter_map(|(id, _)| self.conv(id))
            .filter_map(|c| self.story_de(c))
            .min_by_key(|(_, s)| s.sorte != stories::SorteStory::Instagram)
            .map(|(id, s)| (id.to_string(), s.sorte));
        let grand_avatar = match &story {
            Some((_, sorte)) => stories::anneau_story(*sorte, grand_t, |t| avatar(&nom, &ancre.color, false, photo.as_ref(), t)),
            None => avatar(&nom, &ancre.color, false, photo.as_ref(), grand_t),
        };
        let grand = div()
            .relative()
            .child(grand_avatar)
            .children(crayon)
            .when(en_ligne, |d| {
                // The green dot, at the large avatar's scale (square in EGA, Live and Sirène).
                let carre = th().ega || retro::retro();
                d.child(
                    div()
                        .absolute()
                        .left(px(if carre { -2. } else { grand_t * 0.08 }))
                        .bottom(px(if carre { -2. } else { grand_t * 0.08 }))
                        .size(px(grand_t * 0.19))
                        .when(!carre, |p| p.rounded(px(grand_t * 0.1)))
                        .bg(if th().ega { c(0x55ff55) } else if carre { c(0x2fb52a) } else { c(0x31c45a) })
                        .border_4()
                        .border_color(fond_feuille),
                )
            });
        let mut haut = div().flex().flex_col().items_center().gap(px(4.)).pt(px(8.));
        if let Some((svc, texte, reste)) = self.pensee(&groupe).filter(|_| !f.lier) {
            haut = haut.child(Self::bulle_pensee(svc, texte, reste));
        }
        haut = haut.child(grand).child(
            div()
                .pt(px(10.))
                .text_size(px(24.))
                .font_weight(FontWeight::BOLD)
                .text_color(th().texte_fort)
                .text_center()
                .child(texte_emoji(nom.clone(), th().texte_fort, Some(FontWeight::BOLD))),
        );
        // Muted (src/sourdine.rs): the crossed-out bell and until when.
        if let Some(fin) = sourdine::echeance_de(&self.reglages.sourdine, &groupe.ids(), maintenant_ms()).filter(|_| !f.lier) {
            haut = haut.child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(Self::icone_sourdine(14., th().texte_pale))
                    .child(sourdine::libelle(fin)),
            );
        }
        if let Some((id_story, sorte)) = story.filter(|_| !f.lier) {
            let titre = match sorte {
                stories::SorteStory::Instagram => notes::tr("Voir la story Instagram", "View Instagram story"),
                stories::SorteStory::Facebook => notes::tr("Voir la story Facebook", "View Facebook story"),
            };
            haut = haut.child(div().pt(px(6.)).child(Self::bouton_fiche("fiche-story", titre, true).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.ouvrir_story(&id_story);
                    cx.notify();
                },
            ))));
        }
        let nom_plie = mots(&nom);
        let mut autres_noms: Vec<(&str, String)> = Vec::new();
        for (id, _) in &groupe.membres {
            if let Some(c) = self.conv(id)
                && !c.name.is_empty()
                && !(service_de(id) == Service::Sms && est_numero(&c.name))
                && mots(&c.name) != nom_plie
                && !autres_noms.iter().any(|(_, n)| mots(n) == mots(&c.name))
            {
                autres_noms.push((id, c.name.clone()));
            }
        }
        for (id, n) in autres_noms {
            haut = haut.child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(self.logo_de(id, 14.))
                    .child(texte_emoji(
                        if anglais() { format!("“{n}” on {}", self.nom_numero(id, self.nom_service_id(id))) } else { format!("« {n} » sur {}", self.nom_numero(id, self.nom_service_id(id))) },
                        th().texte_pale,
                        None,
                    )),
            );
        }

        // Phone numbers (very useful): « +1 418-555-1234 sur Google
        // Messages, WhatsApp », one per distinct number.
        let mut numeros: Vec<(String, Vec<Service>)> = Vec::new();
        for (id, _) in &groupe.membres {
            let Some(c) = self.conv(id) else { continue };
            if c.group {
                continue;
            }
            let Some(n) = numero_de(&c.id, &c.number, c.members.first().map(String::as_str), &c.name) else { continue };
            let svc = service_de(id);
            match numeros.iter_mut().find(|(x, _)| *x == n) {
                Some((_, l)) => {
                    if !l.contains(&svc) {
                        l.push(svc);
                    }
                }
                None => numeros.push((n, vec![svc])),
            }
        }
        for (n, svcs) in numeros {
            let noms = svcs.iter().map(|s| service_fiche(*s)).collect::<Vec<_>>().join(", ");
            let joli = numero_lisible(&n);
            haut = haut.child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(icone("phone", 14., th().texte_pale))
                    .child(div().text_color(th().texte).font_weight(FontWeight::SEMIBOLD).child(joli))
                    .child(if anglais() { format!("on {noms}") } else { format!("sur {noms}") }),
            );
        }

        let corps = if f.lier { self.fiche_choix_lier(&groupe, cx) } else { self.fiche_lignes(&groupe, &nom, cx) };

        let feuille = verre(0.97, 26.)
            .when(th().sombre || th().ega, |d| d.bg(th().menu).border_1().border_color(th().trait_fin))
            .when(!th().ega && !retro::retro(), |d| d.shadow(ombre_verre()))
            .when(th().ega, |d| d.shadow(ombre_dure(6.)))
            .id("fiche-feuille")
            .relative()
            .w(px(480.))
            .max_h_full()
            .overflow_y_scroll()
            .p(px(22.))
            .flex()
            .flex_col()
            .gap(px(16.))
            .on_click(|_, _, cx| cx.stop_propagation())
            .child(haut.flex_none())
            .child(corps.flex_none())
            .child(fermer);
        Some(
            div()
                .id("fiche-voile")
                // Blocks the mouse (and the wheel) for what's behind:
                // only the profile scrolls.
                .occlude()
                .absolute()
                .top_0()
                .left_0()
                .right_0()
                .bottom_0()
                .bg(hsla(0., 0., 0., if th().sombre || th().ega { 0.55 } else { 0.25 }))
                .p(px(24.))
                .flex()
                .items_center()
                .justify_center()
                .on_click(cx.listener(|this, _, _, cx| {
                    this.fiche = None;
                    cx.notify();
                }))
                .child(feuille)
                .children(f.edition.as_ref().map(|e| self.fenetre_edition(&origine, &ancre, e, cx)))
                .into_any_element(),
        )
    }

    /// A section title of the profile.
    fn titre_fiche(texte: &'static str) -> Div {
        div().pt(px(4.)).text_size(px(12.)).font_weight(FontWeight::BOLD).text_color(th().texte_pale).child(texte)
    }

    /// A conversation's row (on the profile or in the link picker):
    /// avatar and service badge, name, last message and date, unread, presence.
    fn ligne_conv_fiche(&self, conv: &Conv, active: bool, detail: Option<String>, boutons: Option<Div>) -> Div {
        let svc = service_de(&conv.id);
        let nom = if svc == Service::Sms {
            self.nom_affiche(conv)
        } else if conv.name.is_empty() { t("Sans nom").to_string() } else { conv.name.clone() };
        let fond = if active { th().choisi } else if th().sombre || retro::retro() || th().ega { th().menu } else { blanc(0.97) };
        let apercu = match self.activite(conv) {
            Some(a) => a,
            None if conv.preview.is_empty() && svc == Service::Sms => "SMS".to_string(),
            None if conv.preview.is_empty() => self.nom_service_id(&conv.id).to_string(),
            None => self.apercu_conv(conv).replace('\n', " "),
        };
        div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .px(px(10.))
            .py(px(8.))
            .rounded(rayon(14.))
            .when(active, |d| d.bg(th().choisi).border_1().border_color(th().accent))
            .child(
                div()
                    .relative()
                    .flex_none()
                    // Each row of the profile keeps its own service's name and photo.
                    .child(match self.story_de(conv).filter(|(id, _)| *id == conv.id) {
                        Some((_, s)) => stories::anneau_story(s.sorte, 40., |t| avatar(&nom, &conv.color, false, self.photo_propre(conv), t)),
                        None => avatar(&nom, &conv.color, false, self.photo_propre(conv), 40.),
                    })
                    .when(self.en_ligne(conv), |d| d.child(presence::point_presence(40., fond)))
                    .child(div().absolute().right(px(-3.)).bottom(px(-2.)).child(self.badge_avatar(&conv.id, 16.))),
            )
            .child(
                div()
                    .flex()
                    .flex_col()
                    .flex_1()
                    .min_w(px(0.))
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(
                                div()
                                    .truncate()
                                    .text_size(px(14.5))
                                    .font_weight(if conv.unread { FontWeight::BOLD } else { FontWeight::SEMIBOLD })
                                    .text_color(th().texte_fort)
                                    .child(texte_emoji(nom, th().texte_fort, None)),
                            )
                            .child(div().flex_none().text_size(px(11.5)).text_color(th().texte_pale).child(self.nom_numero(&conv.id, if svc == Service::Claude { self.nom_service_id(&conv.id) } else if svc == Service::Sms { "SMS" } else { svc.court() })))
                            .when(active, |d| {
                                d.child(
                                    div()
                                        .flex_none()
                                        .px(px(6.))
                                        .rounded(rayon(999.))
                                        .bg(alpha(th().accent, 0.15))
                                        .text_size(px(11.))
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .text_color(th().accent)
                                        .child(tr("Ici", "Here")),
                                )
                            }),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(6.))
                            .text_size(px(12.5))
                            .text_color(if conv.unread { th().texte_fort } else { th().texte_pale })
                            .child(div().flex_1().min_w(px(0.)).truncate().child(texte_emoji(apercu, if conv.unread { th().texte_fort } else { th().texte_pale }, None)))
                            .when(self.en_sourdine(&conv.id), |d| d.child(Self::icone_sourdine(12., th().texte_pale)))
                            .when(conv.time > 0, |d| d.child(div().flex_none().child(heure(conv.time, true)))),
                    )
                    .when(detail.is_some() || boutons.is_some(), |d| {
                        d.child(
                            div()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(6.))
                                .pt(px(2.))
                                .child(div().flex_1().min_w(px(0.)).truncate().text_size(px(11.)).text_color(th().texte_pale).children(detail))
                                .children(boutons),
                        )
                    }),
            )
            .when(conv.unread, |d| d.child(div().flex_none().size(px(10.)).when(!th().ega, |d| d.rounded(px(5.))).bg(th().accent)))
    }

    /// The profile's rows: « Même personne sur », the suggestions, « Lier… ».
    fn fiche_lignes(&self, groupe: &Groupe, nom: &str, cx: &mut Context<Self>) -> Div {
        let choisie = self.choisie.clone().unwrap_or_default();
        let mut col = div().flex().flex_col().gap(px(4.)).child(Self::titre_fiche(tr("Même personne sur", "Same person on")));
        let seule = groupe.membres.len() == 1;
        for (i, (id, lien)) in groupe.membres.iter().enumerate() {
            let Some(conv) = self.conv(id) else { continue };
            let detail = match lien {
                Lien::Ancre => None,
                Lien::Main => Some(tr("Lié à la main", "Linked by hand").to_string()),
                Lien::Numero => Some(tr("Même numéro", "Same number").to_string()),
            };
            let active = *id == choisie;
            let (a, b, c) = (id.clone(), id.clone(), id.clone());
            let mut boutons = div().flex_none().flex().flex_row().gap(px(6.));
            let mut des_boutons = false;
            // Offered on every row that is not already the main one: even with a
            // similar name (« Genevieve » / « Geneviève »), the photo may differ.
            let cle = self.liens_sms.identite(id);
            let est_principale = self.reglages.personnes.iter().any(|p| p.principal == cle && p.convs.iter().any(|c| c == cle));
            if !seule && !est_principale {
                des_boutons = true;
                boutons = boutons.child(Self::bouton_fiche(SharedString::from(format!("fiche-nom-{i}")), tr("Utiliser ce nom et cette photo", "Use this name & picture"), false).on_click(
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.fiche_principal(&b);
                        cx.notify();
                    }),
                ));
            }
            if *lien != Lien::Ancre {
                des_boutons = true;
                boutons = boutons.child(Self::bouton_fiche(SharedString::from(format!("fiche-delier-{i}")), tr("Délier", "Unlink"), false).on_click(
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.fiche_delier(&c);
                        cx.notify();
                    }),
                ));
            }
            col = col.child(
                div()
                    .id(SharedString::from(format!("fiche-ligne-{i}")))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    // « Changer de service » (switch service): open this conversation.
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.fiche = None;
                        this.choisir(a.clone());
                        cx.notify();
                    }))
                    .child(self.ligne_conv_fiche(conv, active, detail, des_boutons.then_some(boutons))),
            );
        }
        if seule {
            col = col.child(
                div()
                    .px(px(10.))
                    .text_size(px(12.5))
                    .text_color(th().texte_pale)
                    .child(tr("Aucune autre conversation trouvée pour cette personne.", "No other conversation found for this person.")),
            );
        }
        // The suggestions: « Est-ce la même personne ? Oui / Non ».
        if !groupe.suggestions.is_empty() {
            col = col.child(div().h(px(8.))).child(Self::titre_fiche(tr("Est-ce la même personne ?", "Is this the same person?")));
            for (i, (id, raison)) in groupe.suggestions.iter().enumerate() {
                let Some(conv) = self.conv(id) else { continue };
                let pourquoi = match raison {
                    Raison::Contact => tr("Nom d'un contact du téléphone qui a ce numéro", "Name of a phone contact with this number"),
                    Raison::Nom => tr("Nom très proche", "Very similar name"),
                };
                let (oui, non) = (id.clone(), id.clone());
                col = col.child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(2.))
                        .rounded(rayon(14.))
                        .border_1()
                        .border_color(th().trait_fin)
                        .child(self.ligne_conv_fiche(
                            conv,
                            false,
                            Some(pourquoi.to_string()),
                            Some(
                            div()
                                .flex_none()
                                .flex()
                                .flex_row()
                                .gap(px(6.))
                                .child(Self::bouton_fiche(SharedString::from(format!("fiche-oui-{i}")), tr("Oui", "Yes"), true).on_click(cx.listener(
                                    move |this, _, _, cx| {
                                        this.fiche_lier(&oui);
                                        cx.notify();
                                    },
                                )))
                                .child(
                                    Self::bouton_fiche(SharedString::from(format!("fiche-non-{i}")), tr("Pas la même personne", "Not the same person"), false)
                                        .on_click(cx.listener(move |this, _, _, cx| {
                                            this.fiche_refuser(&non);
                                            cx.notify();
                                        })),
                                ),
                            ),
                        )),
                );
            }
        }
        col.child(div().h(px(8.))).child(
            div()
                .id("fiche-lier")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(10.))
                .py(px(9.))
                .rounded(rayon(14.))
                .cursor_pointer()
                .text_color(th().accent)
                .font_weight(FontWeight::SEMIBOLD)
                .hover(|s| s.bg(th().survol))
                .on_click(cx.listener(|this, _, window, cx| {
                    if let Some(f) = this.fiche.as_mut() {
                        f.lier = true;
                        f.filtre = None;
                    }
                    this.fiche_recherche.update(cx, |s, cx| {
                        s.set_value("", window, cx);
                        s.focus(window, cx);
                    });
                    cx.notify();
                }))
                .child(icone("link", 17., th().accent))
                .child(tr("Lier une autre conversation…", "Link another conversation…")),
        )
        .child(self.fiche_sourdine(groupe, nom, cx))
    }

    /// « Mettre en sourdine… » / « Réactiver les notifications »: for
    /// all of the person's conversations (src/sourdine.rs).
    fn fiche_sourdine(&self, groupe: &Groupe, nom: &str, cx: &mut Context<Self>) -> impl IntoElement {
        let ids = groupe.ids();
        let (ic, texte) = self.entree_sourdine(&ids);
        let nom = nom.to_string();
        div()
            .id("fiche-sourdine")
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .px(px(10.))
            .py(px(9.))
            .rounded(rayon(14.))
            .cursor_pointer()
            .text_color(th().accent)
            .font_weight(FontWeight::SEMIBOLD)
            .hover(|s| s.bg(th().survol))
            .on_click(cx.listener(move |this, _, _, cx| {
                this.basculer_sourdine(ids.clone(), nom.clone());
                cx.notify();
            }))
            .child(icone(ic, 17., th().accent))
            .child(texte)
    }

    /// « Lier une autre conversation… »: a search, chips per
    /// service, and one-on-one conversations not already on the profile.
    fn fiche_choix_lier(&self, groupe: &Groupe, cx: &mut Context<Self>) -> Div {
        let filtre = self.fiche.as_ref().and_then(|f| f.filtre);
        let q = plier(self.fiche_recherche.read(cx).value().trim());
        let ids = groupe.ids();
        let mut cands: Vec<&Conv> = Vec::new();
        let mut vus = HashSet::new();
        let prive = self.vue_privee();
        for c in self.convs.iter().chain(self.archives.iter()).chain(self.fantomes.iter()) {
            if c.group || c.large || self.reglages.service_cache(service_de(&c.id)) || ids.contains(&c.id) || !vus.insert(c.id.as_str()) || (!prive && self.privee(&c.id)) {
                continue;
            }
            cands.push(c);
        }
        let services: Vec<Service> = self.reglages.services_ordonnes().into_iter().filter(|s| cands.iter().any(|c| service_de(&c.id) == *s)).collect();
        let chiffres: String = q.chars().filter(char::is_ascii_digit).collect();
        let mut liste: Vec<&Conv> = cands
            .into_iter()
            .filter(|c| filtre.is_none_or(|s| service_de(&c.id) == s))
            .filter(|c| {
                q.is_empty()
                    || plier(&c.name).contains(&q)
                    || (chiffres.len() >= 3 && (c.number.contains(&chiffres) || c.id.contains(&chiffres)))
            })
            .collect();
        liste.sort_by(|a, b| b.time.cmp(&a.time));
        liste.truncate(40);

        let mut puces = div().flex().flex_row().flex_wrap().gap(px(4.)).child(
            nouveau::puce("fiche-tout", filtre.is_none(), true).child(t("Tout")).on_click(cx.listener(|this, _, _, cx| {
                if let Some(f) = this.fiche.as_mut() {
                    f.filtre = None;
                }
                cx.notify();
            })),
        );
        for s in services {
            let choisie = filtre == Some(s);
            let nom = s.court();
            puces = puces.child(
                nouveau::puce(SharedString::from(format!("fiche-{}", s.cle())), choisie, true)
                    .child(logo(s, 18.))
                    .when(choisie, |d| d.child(nom))
                    .when(!choisie, |d| {
                        d.w(px(28.)).px(px(0.)).justify_center().tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(nom).build(w, cx))
                    })
                    .on_click(cx.listener(move |this, _, _, cx| {
                        if let Some(f) = this.fiche.as_mut() {
                            f.filtre = Some(s);
                        }
                        cx.notify();
                    })),
            );
        }
        let mut col = div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(
                        div()
                            .id("fiche-retour")
                            .size(px(28.))
                            .rounded(rayon(999.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .cursor_pointer()
                            .hover(|s| s.bg(th().survol))
                            .on_click(cx.listener(|this, _, _, cx| {
                                if let Some(f) = this.fiche.as_mut() {
                                    f.lier = false;
                                }
                                cx.notify();
                            }))
                            .child(icone("chevron-left", 17., th().texte_fort)),
                    )
                    .child(div().font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(tr("Lier une autre conversation…", "Link another conversation…"))),
            )
            .child(
                champ_surface()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .pl(px(12.))
                    .pr(px(6.))
                    .py(px(1.))
                    .child(icone("search", 15., th().texte_pale))
                    .child(div().flex_1().child(Input::new(&self.fiche_recherche).appearance(false).cleanable(true))),
            )
            .child(puces);
        if liste.is_empty() {
            col = col.child(div().px(px(10.)).py(px(8.)).text_size(px(13.)).text_color(th().texte_pale).child(tr("Aucune conversation", "No conversation")));
        }
        for (i, conv) in liste.into_iter().enumerate() {
            let id = conv.id.clone();
            col = col.child(
                div()
                    .id(SharedString::from(format!("fiche-choix-{i}")))
                    .rounded(rayon(14.))
                    .cursor_pointer()
                    .hover(|s| s.bg(th().survol))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.fiche_lier(&id);
                        cx.notify();
                    }))
                    .child(self.ligne_conv_fiche(conv, false, None, None)),
            );
        }
        col
    }
}

/// The thought's text, emojis included (emoji font).
fn texto_emoji(texte: String) -> gpui::StyledText {
    texte_emoji(texte, th().texte_fort, None)
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn fiche_telephone_reversible_sans_perdre_la_personne() {
        let mut r = Reglages::default();
        let fils: [Conv; 2] = ["14", "sms:7"].map(|id| serde_json::from_value(
            json!({"id":id, "number":"+14185550101", "name":"Alex"})
        ).unwrap());
        for (origine, cible, service) in [("14", "sms:7", Service::GoogleMessages), ("sms:7", "14", Service::Sms)] {
            r.personnes = vec![Personne { id:"p1".into(), convs:vec!["i:99".into(), origine.into(), "m:4".into()], principal:origine.into() }];
            r.contacts_perso.insert(origine.into(), ContactPerso { nom:"Alex Test".into(), photo:"photo.jpg".into(), google:false });
            r.head = vec![origine.into()];
            r.etoiles = r.head.clone();
            r.services_caches.clear();
            r.montrer_service(service, false);
            let liens = boite::LiensSms::calculer(&r, fils.iter());
            assert_eq!(liens.identite(cible), origine);
            assert_eq!(liens.autre(cible), Some(origine));
            assert_eq!(liens.position(&r.head, cible), Some(0));
            assert_eq!(liens.position(&r.etoiles, cible), Some(0));
            let c = contact_perso_de(&r.contacts_perso, &r.personnes, liens.identite(cible)).unwrap().1;
            assert_eq!((&*c.nom, &*c.photo), ("Alex Test", "photo.jpg"));
            let brut = Groupe { membres: vec![("i:99".into(), Lien::Ancre), (origine.into(), Lien::Main), ("m:4".into(), Lien::Main)], suggestions: vec![] };
            let fiche = brut.affiche("i:99", &liens, &r);
            assert_eq!(fiche.ids(), ["i:99", cible, "m:4"]);
            assert_eq!(fiche.membres[1].1, Lien::Main);
            assert_eq!(r.personnes[0].principal, origine);
            r.contacts_perso.clear();
        }
    }

    #[test]
    fn numeros_quebecois() {
        for n in ["(418) 555-1234", "418-555-1234", "418 555 1234", "+1 418 555 1234", "1-418-555-1234", "+14185551234", "1 (418) 555-1234", "001 418 555 1234"] {
            assert_eq!(e164(n).as_deref(), Some("+14185551234"), "{n}");
        }
        assert_eq!(e164("+33 6 12 34 56 78").as_deref(), Some("+33612345678"));
        assert_eq!(e164("555-12"), None);
        assert_eq!(numero_lisible("+14185551234"), "+1 418-555-1234");
        assert_eq!(numero_lisible("+33612345678"), "+33612345678");
        assert_eq!(e164("Mon Amour"), None);
        assert_eq!(e164("32665"), None);
    }

    #[test]
    fn numeros_des_services() {
        assert_eq!(numero_de("123", "(418) 555-1234", None, "Mon Amour").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("123", "", Some("418-555-1234"), "Mon Amour").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("123", "", None, "+1 418 555 1234").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("w:14185551234@s.whatsapp.net", "", None, "Steph").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("w:123456789012345@lid", "", None, "Steph"), None);
        assert_eq!(numero_de("w:1203630@g.us", "", None, "Groupe"), None);
        assert_eq!(numero_de("s:8f0c-uuid", "+14185551234", None, "S").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("t:u42", "+14185551234", None, "T").as_deref(), Some("+14185551234"));
        assert_eq!(numero_de("m:99", "+14185551234", None, "M"), None);
    }

    #[test]
    fn noms() {
        assert!(noms_proches("Stephanie Legendre", "Stéphanie Legendre"));
        assert!(noms_proches("Stephanie Legendre", "LEGENDRE, Stéphanie"));
        assert!(noms_proches("Steph Legendre", "Stéphanie Legendre"));
        assert!(noms_proches("Stephanie Legendre", "Stephanie Legendree"));
        assert!(!noms_proches("Stephanie Legendre", "Stephanie Tremblay"));
        assert!(!noms_proches("Mon Amour", "Stephanie Legendre"));
        assert!(!noms_proches("Al", "Al"));
        assert!(!noms_proches("418-555-1234", "418-555-1234"));
        assert!(noms_proches("Camille", "camille"));
        assert!(!noms_proches("Marc Roy", "Marc Rioux"));
    }

    fn cand(id: &str, nom: &str, numero: Option<&str>) -> Candidat {
        Candidat { id: id.into(), nom: nom.into(), numero: numero.map(Into::into) }
    }

    fn base() -> Vec<Candidat> {
        vec![
            cand("123", "Mon Amour", Some("+14185551234")),
            cand("w:14185551234@s.whatsapp.net", "Steph 💕", Some("+14185551234")),
            cand("m:99", "Stephanie Legendre", None),
            cand("i:42", "Stéphanie Legendre", None),
            cand("m:7", "Marc Tremblay", None),
        ]
    }

    #[test]
    fn regrouper_par_numero_et_suggestions() {
        let g = regrouper("123", &base(), &[], &[], &[]);
        assert_eq!(g.ids(), vec!["123".to_string(), "w:14185551234@s.whatsapp.net".into()]);
        assert_eq!(g.membres[1].1, Lien::Numero);
        // No name close to « Mon Amour » or « Steph 💕 »: no suggestion.
        assert!(g.suggestions.is_empty());
        // A phone contact « Stephanie Legendre » carries this number: suggestion.
        let contacts = vec![("Stephanie Legendre".to_string(), "+14185551234".to_string())];
        let g = regrouper("123", &base(), &[], &[], &contacts);
        assert_eq!(g.suggestions, vec![("m:99".to_string(), Raison::Contact), ("i:42".to_string(), Raison::Contact)]);
        // From Messenger: Instagram with a very close name is suggested.
        let g = regrouper("m:99", &base(), &[], &[], &[]);
        assert_eq!(g.ids(), vec!["m:99".to_string()]);
        assert_eq!(g.suggestions, vec![("i:42".to_string(), Raison::Nom)]);
    }

    #[test]
    fn lier_delier_refuser() {
        let cands = base();
        let (mut p, mut r) = (Vec::new(), Vec::new());
        // Link Messenger to « Mon Amour » by hand.
        let g = regrouper("123", &cands, &p, &r, &[]).ids();
        lier(&mut p, &mut r, &g, "m:99", "p1".into());
        assert_eq!(p, vec![Personne { id: "p1".into(), convs: vec!["123".into(), "m:99".into()], principal: String::new() }]);
        let g = regrouper("m:99", &cands, &p, &r, &[]);
        // From Messenger: Google (by hand), WhatsApp (same number as Google).
        assert_eq!(g.ids(), vec!["m:99".to_string(), "123".into(), "w:14185551234@s.whatsapp.net".into()]);
        assert_eq!(g.membres[1].1, Lien::Main);
        assert_eq!(g.membres[2].1, Lien::Numero);
        // Instagram with a name close to Messenger: suggested; « Pas la même personne ».
        assert_eq!(g.suggestions, vec![("i:42".to_string(), Raison::Nom)]);
        refuser(&mut r, &g.ids(), "i:42");
        assert_eq!(r.len(), 3);
        assert!(regrouper("m:99", &cands, &p, &r, &[]).suggestions.is_empty());
        // Unlink WhatsApp: the same number no longer brings it back.
        let g = regrouper("123", &cands, &p, &r, &[]).ids();
        delier(&mut p, &mut r, &g, "w:14185551234@s.whatsapp.net");
        assert_eq!(regrouper("123", &cands, &p, &r, &[]).ids(), vec!["123".to_string(), "m:99".into()]);
        // Relinking it by hand clears its refusals.
        let g = regrouper("123", &cands, &p, &r, &[]).ids();
        lier(&mut p, &mut r, &g, "w:14185551234@s.whatsapp.net", "p2".into());
        assert_eq!(p.len(), 1);
        assert_eq!(p[0].convs.len(), 3);
        assert_eq!(regrouper("w:14185551234@s.whatsapp.net", &cands, &p, &r, &[]).ids().len(), 3);
        // Unlink Messenger, the person keeps Google and WhatsApp.
        let g = regrouper("123", &cands, &p, &r, &[]).ids();
        delier(&mut p, &mut r, &g, "m:99");
        assert_eq!(p[0].convs, vec!["123".to_string(), "w:14185551234@s.whatsapp.net".into()]);
        assert!(!regrouper("123", &cands, &p, &r, &[]).ids().contains(&"m:99".to_string()));
    }

    #[test]
    fn principal_affiche() {
        let w = "w:14185551234@s.whatsapp.net";
        let mut p = vec![Personne { id: "p1".into(), convs: vec!["105".into(), w.into(), "m:2005".into()], principal: String::new() }];
        // No main one: each keeps its own.
        assert_eq!(principal_de(&p, w), None);
        p[0].principal = "105".into();
        assert_eq!(principal_de(&p, w), Some("105"));
        assert_eq!(principal_de(&p, "m:2005"), Some("105"));
        assert_eq!(principal_de(&p, "105"), None);
        assert_eq!(principal_de(&p, "i:3005"), None);
        // Unlinking gives the conversation back its name and photo.
        let mut refus = Vec::new();
        let g: Vec<String> = p[0].convs.clone();
        delier(&mut p, &mut refus, &g, "m:2005");
        assert_eq!(principal_de(&p, "m:2005"), None);
        assert_eq!(principal_de(&p, w), Some("105"));
        // The main one unlinked: no more main one for the others.
        delier(&mut p, &mut refus, &g, "105");
        assert_eq!(principal_de(&p, w), None);
    }

    #[test]
    fn nom_principal() {
        let cands = base();
        let mut p = Vec::new();
        // No person yet: it is created with the profile (Google + WhatsApp).
        let g = regrouper("123", &cands, &p, &[], &[]).ids();
        choisir_principal(&mut p, &g, "w:14185551234@s.whatsapp.net", "p1".into());
        assert_eq!(p[0].principal, "w:14185551234@s.whatsapp.net");
        assert_eq!(p[0].convs.len(), 2);
    }

    #[test]
    fn contacts_perso_cle_et_application() {
        let w = "w:14185551234@s.whatsapp.net";
        let mut perso: BTreeMap<String, ContactPerso> = BTreeMap::new();
        let mut p = vec![Personne { id: "p1".into(), convs: vec!["123".into(), w.into(), "m:9".into()], principal: w.into() }];
        let g: Vec<String> = vec!["123".into(), w.into()];
        // Nothing yet: the key is the main one.
        assert!(contact_perso_de(&perso, &p, "123").is_none());
        assert_eq!(cle_contact_perso(&perso, &p, &g), w);
        // Set on the main one: applies to all of the person's conversations.
        poser_contact_perso(&mut perso, w, "  Maman ", None, false);
        assert_eq!(perso[w].nom, "Maman");
        for id in ["123", w, "m:9"] {
            assert_eq!(contact_perso_de(&perso, &p, id).map(|(k, _)| k), Some(w), "{id}");
        }
        // Not for a conversation of another person.
        assert!(contact_perso_de(&perso, &p, "i:4").is_none());
        // An entry on the conversation itself wins.
        perso.insert("m:9".into(), ContactPerso { nom: "Steph".into(), ..Default::default() });
        assert_eq!(contact_perso_de(&perso, &p, "m:9").map(|(_, c)| c.nom.as_str()), Some("Steph"));
        perso.remove("m:9");
        // The existing key is kept, even when opened from another conversation.
        assert_eq!(cle_contact_perso(&perso, &p, &["m:9".to_string()]), w);
        // A photo: the name stays; emptying the name keeps the photo; with nothing, the entry goes.
        poser_contact_perso(&mut perso, w, "Maman", Some("/m/contacts/a.jpg".into()), true);
        poser_contact_perso(&mut perso, w, "", None, true);
        assert_eq!((perso[w].nom.as_str(), perso[w].photo.as_str(), perso[w].google), ("", "/m/contacts/a.jpg", true));
        poser_contact_perso(&mut perso, w, "", Some(String::new()), false);
        assert!(perso.is_empty());
        // No person nor main one: the anchor.
        p.clear();
        assert_eq!(cle_contact_perso(&perso, &p, &g), "123");
    }

    #[test]
    fn relier_la_fiche() {
        let cands = base();
        let mut p = Vec::new();
        // Same number (Google + WhatsApp): linked by hand, without a main one.
        let g = regrouper("123", &cands, &p, &[], &[]).ids();
        relier_fiche(&mut p, &g, "p1".into());
        assert_eq!(p.len(), 1);
        assert_eq!(p[0].convs, g);
        assert_eq!(p[0].principal, "");
        // Alone: nothing to link.
        let mut q = Vec::new();
        relier_fiche(&mut q, &["m:9".to_string()], "p2".into());
        assert!(q.is_empty());
        // An existing person gains the profile's free conversations.
        let mut r = vec![Personne { id: "p3".into(), convs: vec!["123".into(), "m:7".into()], principal: "m:7".into() }];
        relier_fiche(&mut r, &g, "p4".into());
        assert_eq!(r.len(), 1);
        assert_eq!(r[0].convs.len(), 3);
        assert_eq!(r[0].principal, "m:7");
    }

    #[test]
    fn photo_recadree() {
        let dir = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join(format!(".cache/essai-photo-{}", std::process::id()));
        let _ = std::fs::create_dir_all(&dir);
        let src = dir.join("large.png");
        image::RgbImage::from_fn(900, 600, |x, _| if x < 150 || x >= 750 { image::Rgb([255, 0, 0]) } else { image::Rgb([0, 0, 255]) })
            .save(&src)
            .unwrap();
        let p = photo_carree(&src, &dir.join("contacts")).expect("photo");
        let img = image::open(&p).unwrap();
        assert_eq!((img.width(), img.height()), (512, 512));
        // The center: the red bands on the sides are cut off.
        let px = img.to_rgb8();
        assert!(px.get_pixel(2, 256)[2] > 200 && px.get_pixel(509, 256)[2] > 200);
        // Small: kept at its size, square.
        let petite = dir.join("petite.png");
        image::RgbImage::new(100, 300).save(&petite).unwrap();
        let q = image::open(photo_carree(&petite, &dir.join("contacts")).unwrap()).unwrap();
        assert_eq!((q.width(), q.height()), (100, 100));
        assert!(photo_carree(&dir.join("absente.png"), &dir).is_err());
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn refus_l_emporte_sur_le_numero() {
        let cands = base();
        let r = vec![("123".to_string(), "w:14185551234@s.whatsapp.net".to_string())];
        assert_eq!(regrouper("123", &cands, &[], &r, &[]).ids(), vec!["123".to_string()]);
    }
}
