//! Automatic grouping in the inbox (Settings >
//! « Regrouper automatiquement », off by default): senders of
//! verification codes (🔐 Codes), ads (🏷️ Promotions),
//! appointments (📅 Rendez-vous: confirmations and reminders), money
//! (💵 Argent: transfers, deposits, withdrawals, purchases, balance, pay) and notices
//! (📦 Avis: deliveries, bills, alerts) each become a single
//! collapsible inbox row.
//!
//! Everything is decided here, locally, without AI or an external service, per
//! SENDER (conversation) and not message by message:
//!
//! 1. each received message gets a kind (`sorte_message`): a verification
//!    code (src/codes.rs), a promo, an appointment, money,
//!    a notice, or nothing;
//! 2. is the sender a short code, an alphanumeric name
//!    (« Desjardins ») or an ordinary sender (`sorte_expediteur`);
//! 3. `classer` picks the group from the last received messages: at least
//!    two must agree (three outside SMS for an ordinary
//!    sender), and they must be at least half; a single code is enough
//!    from a short code or an alphanumeric name. Appointments, Money and
//!    Notices count together against promos (a bank sending deposits
//!    and statements stays grouped); then the most frequent of the three wins,
//!    ties going to Money, then Appointments, then Notices.
//!
//! Never classified (the caller says so through `exclue`): a contact (phone
//! contacts, person card, name picked by hand), a favorite, the Head,
//! a pinned one, a group, a big space, a private conversation. Nor a
//! conversation where I already wrote (`j_ai_ecrit`).
//!
//! The manual correction (`groupes_auto` mark, PROTOCOLE.md §5.5) always wins
//! over detection (`groupe_final`).
//!
//! The same logic, step by step, is in android/…/GroupesAuto.kt; both
//! sides read the same tests: assets/essais/groupes-auto.txt.

use crate::codes::code_verification;

/// An inbox group.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum Groupe {
    Codes,
    Promos,
    Rdv,
    Argent,
    Avis,
}

impl Groupe {
    pub const TOUS: [Groupe; 5] = [Groupe::Codes, Groupe::Promos, Groupe::Rdv, Groupe::Argent, Groupe::Avis];

    /// Its value in the `groupes_auto` mark.
    pub fn cle(self) -> &'static str {
        match self {
            Groupe::Codes => "codes",
            Groupe::Promos => "promos",
            Groupe::Rdv => "rdv",
            Groupe::Argent => "argent",
            Groupe::Avis => "avis",
        }
    }

    /// Its Lucide icon, white on its color, like the Settings tiles.
    pub fn icone(self) -> &'static str {
        match self {
            Groupe::Codes => "key-round",
            Groupe::Promos => "tag",
            Groupe::Rdv => "calendar-clock",
            Groupe::Argent => "banknote",
            Groupe::Avis => "package",
        }
    }

    /// Its circle color (RGB), taken from the Settings palette.
    pub fn fond(self) -> u32 {
        match self {
            Groupe::Codes => 0x8b5cf6,
            Groupe::Promos => 0xec4899,
            // Sky blue (EGA: cyan) and green (EGA: green; the lighter green
            // 0x22c55e would land on EGA cyan, like Rendez-vous).
            Groupe::Rdv => 0x0ea5e9,
            Groupe::Argent => 0x16a34a,
            Groupe::Avis => 0xf59e0b,
        }
    }
}

/// A `groupes_auto` mark value: Some(Some(g)) « put in g »,
/// Some(None) « aucun » (never grouped), None unknown value.
pub fn lire_correction(v: &str) -> Option<Option<Groupe>> {
    match v {
        "codes" => Some(Some(Groupe::Codes)),
        "promos" => Some(Some(Groupe::Promos)),
        "rdv" => Some(Some(Groupe::Rdv)),
        "argent" => Some(Some(Groupe::Argent)),
        "avis" => Some(Some(Groupe::Avis)),
        "aucun" => Some(None),
        _ => None,
    }
}

/// A conversation's group: the manual correction first (an
/// unknown value doesn't count), otherwise detection.
pub fn groupe_final(correction: Option<&str>, detecte: Option<Groupe>) -> Option<Groupe> {
    match correction.and_then(lire_correction) {
        Some(c) => c,
        None => detecte,
    }
}

/// The kind of a received message.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Sorte {
    Code,
    Promo,
    Rdv,
    Argent,
    Avis,
    Autre,
}

/// The kind of a sender.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Expediteur {
    /// A short code (3 to 6 digits): 72345, 2222…
    Court,
    /// A name instead of a number (« Google », « Desjardins », « AMAZON »).
    Alphanumerique,
    /// An ordinary number, or a person on another service.
    Ordinaire,
}

/// A promo's strong words (2 points each).
const PROMO_FORTS: [&str; 16] = [
    "rabais", "discount", "code promo", "promo code", "coupon", "en solde", "soldes", "économisez", "economisez",
    "% off", "% de rabais", "black friday", "cyber monday", "liquidation", "clearance", "save up to",
];

/// A promo's weak words (1 point each).
const PROMO_FAIBLES: [&str; 27] = [
    "promo", "promotion", "promotions", "offre", "offres", "offer", "offers", "deal", "deals", "sale", "gratuit",
    "gratuite", "free", "exclusif", "exclusive", "limited time", "durée limitée", "aujourd'hui seulement", "today only",
    "magasinez", "obtenez", "remise", "cashback", "cash back", "remise en argent", "prime", "bonus",
];

/// Unsubscribe: 1 point each (an appointment reminder mentions it too).
const DESABONNER: [&str; 8] =
    ["désabonner", "désabonnement", "désinscrire", "unsubscribe", "opt out", "opt-out", "se retirer", "unsub"];

/// The all-caps words of a commercial text (« Répondez STOP »).
const STOP: [&str; 3] = ["STOP", "ARRET", "ARRÊT"];

/// Link shorteners.
const LIENS_COURTS: [&str; 16] = [
    "bit.ly/", "tinyurl.com/", "t.co/", "goo.gl/", "ow.ly/", "amzn.to/", "rb.gy/", "cutt.ly/", "is.gd/", "buff.ly/",
    "shorturl.at/", "tiny.cc/", "lnkd.in/", "qrco.de/", "bit.do/", "s.id/",
];

/// Appointment words (1 point each).
const RDV: [&str; 27] = [
    "rendez-vous", "rdv", "appointment", "appointments", "appt", "réservation", "reservation", "booking", "booked",
    "réservé", "réservée", "consultation", "clinique", "clinic", "dentiste", "dentist", "hygiéniste", "médecin",
    "docteur", "doctor", "dr", "dre", "vétérinaire", "veterinary", "coiffeur", "coiffeuse", "physiothérapie",
];

/// Money words (1 point each): transfers, deposits, purchases, balance, pay.
const ARGENT: [&str; 48] = [
    "virement", "virements", "interac", "e-transfer", "etransfer", "e-transfert", "dépôt", "dépôts", "deposit",
    "deposited", "retrait", "withdrawal", "prélèvement", "transaction", "transactions", "achat", "achats", "purchase",
    "solde", "balance", "paiement", "payment", "paie", "payroll", "paycheque", "paycheck", "salaire", "remboursement",
    "remboursé", "refund", "refunded", "crédité", "créditée", "credited", "débité", "débitée", "debited", "fonds",
    "funds", "paypal", "argent", "money", "carte de crédit", "credit card", "carte de débit", "debit card",
    "se terminant par", "ending in",
];

/// Notice words (1 point each): deliveries, bills, alerts.
const AVIS: [&str; 27] = [
    "colis", "package", "parcel", "livraison", "livré", "livrée", "delivered", "delivery", "expédié", "expédiée",
    "shipped", "suivi", "tracking", "rappel", "reminder", "facture", "invoice", "bill", "alerte", "alert", "commande",
    "order", "ramassage", "pickup", "échéance", "relevé", "statement",
];

/// A whole word (or phrase) in `t`: no letter or digit right
/// before or right after. A phrase that starts or ends with a symbol
/// (« % off », « bit.ly/ ») needs no boundary on that side.
fn mot(t: &[char], m: &str) -> bool {
    let m: Vec<char> = m.chars().collect();
    if m.is_empty() || m.len() > t.len() {
        return false;
    }
    let limite_avant = m[0].is_alphanumeric();
    let limite_apres = m[m.len() - 1].is_alphanumeric();
    (0..=t.len() - m.len()).any(|i| {
        t[i..i + m.len()] == m[..]
            && (!limite_avant || i == 0 || !t[i - 1].is_alphanumeric())
            && (!limite_apres || i + m.len() == t.len() || !t[i + m.len()].is_alphanumeric())
    })
}

/// A percentage: a digit, at most one space, then « % ».
fn pourcentage(t: &[char]) -> bool {
    (0..t.len()).any(|i| {
        t[i] == '%'
            && i >= 1
            && (t[i - 1].is_ascii_digit() || (i >= 2 && t[i - 1].is_whitespace() && t[i - 2].is_ascii_digit()))
    })
}

/// The kind of a received message. A verification code first; otherwise the
/// promo points (strong 2, weak 1, percentage 1, link shortener 1,
/// all-caps « STOP » 1, unsubscribe 1) against those of notices in the broad
/// sense (appointments, money and notices, 1 per word): promo if it has at
/// least 2 and more than those; otherwise, if there is at least one word, the most
/// frequent of the three (ties: money, then appointments, then notices);
/// otherwise nothing.
pub fn sorte_message(texte: &str) -> Sorte {
    if code_verification(texte).is_some() {
        return Sorte::Code;
    }
    let original: Vec<char> = texte.chars().map(|c| if c == '’' { '\'' } else { c }).collect();
    let t: Vec<char> = original.iter().map(|c| c.to_lowercase().next().unwrap_or(*c)).collect();
    let mut promo = 0;
    promo += 2 * PROMO_FORTS.iter().filter(|m| mot(&t, m)).count();
    promo += PROMO_FAIBLES.iter().filter(|m| mot(&t, m)).count();
    promo += DESABONNER.iter().filter(|m| mot(&t, m)).count().min(1);
    promo += usize::from(STOP.iter().any(|m| mot(&original, m)));
    promo += usize::from(pourcentage(&t));
    promo += usize::from(LIENS_COURTS.iter().any(|m| mot(&t, m)));
    let rdv = RDV.iter().filter(|m| mot(&t, m)).count();
    let argent = ARGENT.iter().filter(|m| mot(&t, m)).count();
    let avis = AVIS.iter().filter(|m| mot(&t, m)).count();
    if promo >= 2 && promo > rdv + argent + avis {
        Sorte::Promo
    } else if rdv + argent + avis == 0 {
        Sorte::Autre
    } else if argent >= rdv && argent >= avis {
        Sorte::Argent
    } else if rdv >= avis {
        Sorte::Rdv
    } else {
        Sorte::Avis
    }
}

/// A sender's kind, from its number (Google) or, without a number, its
/// name. Short code: 3 to 6 digits (spaces, dashes and « + » ignored), no
/// letter. Alphanumeric: a number containing a letter. Without a number,
/// the name stands in for the number only if it is all digits.
pub fn sorte_expediteur(nom: &str, numero: &str) -> Expediteur {
    let source = if numero.trim().is_empty() { nom } else { numero };
    let utiles: Vec<char> = source.chars().filter(|c| !c.is_whitespace() && !matches!(c, '-' | '+' | '(' | ')' | '.')).collect();
    if utiles.is_empty() {
        return Expediteur::Ordinaire;
    }
    if utiles.iter().all(char::is_ascii_digit) {
        return if (3..=6).contains(&utiles.len()) { Expediteur::Court } else { Expediteur::Ordinaire };
    }
    if !numero.trim().is_empty() && utiles.iter().any(|c| c.is_alphabetic()) {
        return Expediteur::Alphanumerique;
    }
    Expediteur::Ordinaire
}

/// The received messages that count: the last 10.
pub const MESSAGES_MAX: usize = 10;

/// What `classer` knows about a conversation.
#[derive(Clone, Debug)]
pub struct Entree {
    /// An SMS / RCS (Google Messages).
    pub sms: bool,
    pub expediteur: Expediteur,
    /// A contact, a favorite, the Head, a pinned one, a group, a big
    /// space, a private one: never classified.
    pub exclue: bool,
    /// I already wrote there: never classified.
    pub j_ai_ecrit: bool,
    /// The kinds of the received messages, oldest to newest.
    pub sortes: Vec<Sorte>,
}

/// A conversation's detected group (None: it stays in the inbox).
pub fn classer(e: &Entree) -> Option<Groupe> {
    if e.exclue || e.j_ai_ecrit || e.sortes.is_empty() {
        return None;
    }
    let s = &e.sortes[e.sortes.len().saturating_sub(MESSAGES_MAX)..];
    let n = s.len();
    let compte = |x: Sorte| s.iter().filter(|y| **y == x).count();
    let commercial = e.expediteur != Expediteur::Ordinaire;
    // An obvious code from a short code or a name: right away.
    if commercial && s[n - 1] == Sorte::Code {
        return Some(Groupe::Codes);
    }
    let codes = compte(Sorte::Code);
    if codes >= 2 && codes * 2 >= n {
        return Some(Groupe::Codes);
    }
    let seuil = if commercial || e.sms { 2 } else { 3 };
    let (rdv, argent, avis, promos) = (compte(Sorte::Rdv), compte(Sorte::Argent), compte(Sorte::Avis), compte(Sorte::Promo));
    // Appointments, Money and Notices together against promos; on a tie, them
    // (the most useful). Then the most frequent of the three: Money, then
    // Appointments, then Notices on a tie.
    let tous = rdv + argent + avis;
    let (g, c) = if promos > tous {
        (Groupe::Promos, promos)
    } else if argent >= rdv && argent >= avis {
        (Groupe::Argent, tous)
    } else if rdv >= avis {
        (Groupe::Rdv, tous)
    } else {
        (Groupe::Avis, tous)
    };
    (c >= seuil && c * 2 >= n).then_some(g)
}

/// The Codes row rises to the top for 15 minutes after a code arrives.
pub const CODES_EN_HAUT_MS: i64 = 15 * 60 * 1000;

/// Is the Codes row on top? (last code received at `code_ms`)
pub fn codes_en_haut(code_ms: i64, maintenant_ms: i64) -> bool {
    code_ms > 0 && maintenant_ms >= code_ms && maintenant_ms - code_ms < CODES_EN_HAUT_MS
}

#[cfg(test)]
mod essais {
    use super::*;

    /// The tests shared with Android (GroupesAutoTest.kt).
    const ESSAIS: &str = include_str!("../assets/essais/groupes-auto.txt");

    fn champs(l: &str) -> Vec<String> {
        l.split('\t').map(|c| c.replace("\\n", "\n")).collect()
    }

    fn sorte(c: char) -> Sorte {
        match c {
            'c' => Sorte::Code,
            'p' => Sorte::Promo,
            'a' => Sorte::Avis,
            'r' => Sorte::Rdv,
            '$' => Sorte::Argent,
            _ => Sorte::Autre,
        }
    }

    #[test]
    fn essais_partages() {
        let mut n = 0;
        for l in ESSAIS.lines().filter(|l| !l.trim().is_empty() && !l.starts_with('#')) {
            let c = champs(l);
            match c[0].as_str() {
                "M" => {
                    let attendu = match c[1].as_str() {
                        "code" => Sorte::Code,
                        "promo" => Sorte::Promo,
                        "avis" => Sorte::Avis,
                        "rdv" => Sorte::Rdv,
                        "argent" => Sorte::Argent,
                        _ => Sorte::Autre,
                    };
                    assert_eq!(sorte_message(&c[2]), attendu, "message : {}", c[2]);
                }
                "X" => {
                    let attendu = match c[1].as_str() {
                        "court" => Expediteur::Court,
                        "alpha" => Expediteur::Alphanumerique,
                        _ => Expediteur::Ordinaire,
                    };
                    assert_eq!(sorte_expediteur(&c[2], c.get(3).map(String::as_str).unwrap_or("")), attendu, "expéditeur : {l}");
                }
                "G" => {
                    let e = Entree {
                        sms: c[2] == "sms",
                        expediteur: match c[3].as_str() {
                            "court" => Expediteur::Court,
                            "alpha" => Expediteur::Alphanumerique,
                            _ => Expediteur::Ordinaire,
                        },
                        exclue: c[4].split(',').any(|d| d == "exclue"),
                        j_ai_ecrit: c[4].split(',').any(|d| d == "ecrit"),
                        sortes: c[5].chars().map(sorte).collect(),
                    };
                    let attendu = lire_correction(&c[1]).expect("groupe attendu");
                    assert_eq!(classer(&e), attendu, "classement : {l}");
                }
                "F" => {
                    let correction = (c[2] != "-").then(|| c[2].as_str());
                    let detecte = lire_correction(&c[3]).expect("détecté");
                    assert_eq!(groupe_final(correction, detecte), lire_correction(&c[1]).expect("attendu"), "final : {l}");
                }
                autre => panic!("ligne inconnue : {autre}"),
            }
            n += 1;
        }
        assert!(n > 40, "trop peu d'essais ({n})");
    }

    #[test]
    fn codes_quinze_minutes() {
        assert!(codes_en_haut(1_000_000, 1_000_000 + 60_000));
        assert!(!codes_en_haut(1_000_000, 1_000_000 + CODES_EN_HAUT_MS));
        assert!(!codes_en_haut(0, 5));
        assert!(!codes_en_haut(2_000, 1_000));
    }
}
