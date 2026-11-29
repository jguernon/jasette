// The Private List (desktop): conversations hidden everywhere in the app
// (inbox, Head, favorites, pinned, archives, search, media, unread,
// notifications), reopened in the « Privées » view with a
// 6-digit code.
//
// - The list of private conversations is a mark (`privees`, PROTOCOLE.md
//   §5.5), shared by the Jasette server like the Head or favorites.
// - The code itself stays on this device: never synced or sent. Only
//   its hash is kept (PBKDF2-HMAC-SHA256, random 16-byte salt), in
//   <data>/prive.json (0600), with the count of wrong codes.
// - The Private view relocks when the window loses focus, or after
//   1 minute of inactivity (click, key, mouse). After 5 wrong codes:
//   increasing wait (30 s, then doubled on each error, 1 h at most).
// - No notification for a private conversation (see `notifier`).
// - Entry points: Ctrl+Shift+P, Settings > Private List, and `jasette --prive`
//   (the « Jasette (privé) » launcher, installed only when the list is enabled).
use super::*;
use base64::Engine as _;
use ring::pbkdf2;
use ring::rand::{SecureRandom, SystemRandom};
use std::num::NonZeroU32;

const ITERATIONS: u32 = 310_000;
const CHIFFRES: usize = 6;
/// After this long without activity, the Private view relocks.
const DELAI_VERROU: Duration = Duration::from_secs(60);
/// Wrong codes allowed before waiting.
const ESSAIS_LIBRES: u32 = 5;

fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

fn b64() -> base64::engine::GeneralPurpose {
    base64::engine::general_purpose::STANDARD
}

/// <data>/prive.json: the code's hash and the error count. Missing
/// (or without a hash): the Private List is not enabled on this device.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub(crate) struct FichierPrive {
    #[serde(default)]
    sel: String,
    #[serde(default)]
    hache: String,
    #[serde(default)]
    iterations: u32,
    /// Consecutive wrong codes (kept: restarting the app doesn't clear them).
    #[serde(default)]
    echecs: u32,
    /// Time (ms) before which no code is accepted.
    #[serde(default)]
    attente_jusqu: i64,
}

fn chemin_prive() -> PathBuf {
    dossier_donnees().join("prive.json")
}

impl FichierPrive {
    pub(crate) fn charger() -> Self {
        std::fs::read_to_string(chemin_prive())
            .ok()
            .and_then(|t| serde_json::from_str(&t).ok())
            .unwrap_or_default()
    }

    fn garder(&self) {
        let chemin = chemin_prive();
        if !self.actif() {
            let _ = std::fs::remove_file(&chemin);
            return;
        }
        let _ = std::fs::create_dir_all(dossier_donnees());
        if let Ok(texte) = serde_json::to_vec_pretty(self)
            && let Err(e) = ecrire_atomique(&chemin, &texte)
        {
            eprintln!("jasette : prive.json : {e}");
        }
    }

    pub(crate) fn actif(&self) -> bool {
        !self.hache.is_empty() && !self.sel.is_empty()
    }

    fn poser_code(&mut self, code: &str) {
        let mut sel = [0u8; 16];
        if SystemRandom::new().fill(&mut sel).is_err() {
            eprintln!("jasette : pas d'aléa pour le sel du code");
            return;
        }
        let mut hache = [0u8; 32];
        let n = NonZeroU32::new(ITERATIONS).expect("itérations");
        pbkdf2::derive(pbkdf2::PBKDF2_HMAC_SHA256, n, &sel, code.as_bytes(), &mut hache);
        *self = FichierPrive {
            sel: b64().encode(sel),
            hache: b64().encode(hache),
            iterations: ITERATIONS,
            echecs: 0,
            attente_jusqu: 0,
        };
    }

    /// Constant-time comparison (ring).
    fn verifier(&self, code: &str) -> bool {
        let (Ok(sel), Ok(hache)) = (b64().decode(&self.sel), b64().decode(&self.hache)) else { return false };
        let Some(n) = NonZeroU32::new(self.iterations.max(1)) else { return false };
        pbkdf2::verify(pbkdf2::PBKDF2_HMAC_SHA256, n, &sel, code.as_bytes(), &hache).is_ok()
    }

    /// Seconds to wait before the next try (0: allowed now).
    fn attente(&self) -> i64 {
        let reste = self.attente_jusqu - maintenant_ms();
        if reste > 0 { (reste + 999) / 1000 } else { 0 }
    }

    fn echec(&mut self) {
        self.echecs += 1;
        if self.echecs >= ESSAIS_LIBRES {
            let n = (self.echecs - ESSAIS_LIBRES).min(7);
            let secondes = (30i64 << n).min(3600);
            self.attente_jusqu = maintenant_ms() + secondes * 1000;
        }
        self.garder();
    }

    fn reussite(&mut self) {
        if self.echecs > 0 || self.attente_jusqu > 0 {
            self.echecs = 0;
            self.attente_jusqu = 0;
            self.garder();
        }
    }
}

/// Where the code keypad stands.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum Etape {
    /// Open the Private view.
    Ouvrir,
    /// Enable: choose the code, then enter it again.
    Nouveau,
    Confirmer(String),
    /// Change: the old one, the new one, the new one again.
    Ancien,
    ChangerNouveau,
    ChangerConfirmer(String),
    /// Disable: the code, then (if private ones remain) what to do with them.
    Desactiver,
    QueFaire,
    ConfirmerRemettre,
}

#[derive(Clone, Debug)]
pub(crate) struct Pave {
    pub(crate) etape: Etape,
    saisie: String,
    message: Option<&'static str>,
}

#[derive(Default)]
pub(crate) struct EtatPrive {
    pub(crate) fichier: FichierPrive,
    /// The Private view is open (right code given, not relocked yet).
    pub(crate) deverrouille: bool,
    pub(crate) activite: Option<Instant>,
    pub(crate) pave: Option<Pave>,
}

impl EtatPrive {
    pub(crate) fn charger() -> Self {
        EtatPrive { fichier: FichierPrive::charger(), ..Default::default() }
    }
}

/// The « Jasette (privé) » launcher (desktop bonus): installed in
/// ~/.local/share/applications when the list is enabled, removed with it.
fn dossier_applis() -> Option<PathBuf> {
    std::env::var_os("XDG_DATA_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".local/share")))
}

const ICONE_PRIVEE: &[u8] = include_bytes!("../assets/png/jasette-prive-256.png");

fn poser_lanceur(oui: bool) {
    // Windows: no .desktop launcher (« jasette --prive » still works).
    #[cfg(target_os = "windows")]
    return;
    // macOS: no .desktop launcher (« jasette --prive » from the Terminal).
    #[cfg(target_os = "macos")]
    {
        let _ = oui;
        return;
    }
    let Some(donnees) = dossier_applis() else { return };
    let lanceur = donnees.join("applications/jasette-prive.desktop");
    let icone = donnees.join("icons/hicolor/256x256/apps/jasette-prive.png");
    if !oui {
        let _ = std::fs::remove_file(&lanceur);
        let _ = std::fs::remove_file(&icone);
        return;
    }
    // (A binary replaced while the app runs: Linux appends “(deleted)”.)
    let exe = std::env::current_exe()
        .map(|p| p.display().to_string().trim_end_matches(" (deleted)").to_string())
        .unwrap_or_else(|_| "jasette".into());
    let texte = format!(
        "[Desktop Entry]\nType=Application\nName=Jasette (privé)\nName[en]=Jasette (private)\n\
         Exec=\"{exe}\" --prive\nIcon=jasette-prive\nTerminal=false\nCategories=Network;InstantMessaging;\n\
         StartupWMClass=jasette\nNoDisplay=false\n"
    );
    if let Some(d) = icone.parent()
        && std::fs::create_dir_all(d).is_ok()
    {
        let _ = std::fs::write(&icone, ICONE_PRIVEE);
    }
    if let Some(d) = lanceur.parent()
        && std::fs::create_dir_all(d).is_ok()
    {
        let _ = std::fs::write(&lanceur, texte);
    }
}

impl Jasette {
    /// Is this conversation in the Private List (from any device)?
    pub(crate) fn privee(&self, id: &str) -> bool {
        self.reglages.privees.iter().any(|x| x == id)
    }

    /// Is the Private view open and unlocked?
    pub(crate) fn vue_privee(&self) -> bool {
        self.vue == Vue::Privees && self.prive.deverrouille
    }

    /// The Private view's conversations: loaded, archived or cached.
    pub(crate) fn liste_privees(&self) -> Vec<&Conv> {
        if !self.prive.deverrouille {
            return Vec::new();
        }
        let mut vues = HashSet::new();
        let mut l: Vec<&Conv> = self
            .convs
            .iter()
            .chain(self.archives.iter())
            .chain(self.fantomes.iter())
            .filter(|c| self.privee(&c.id) && vues.insert(c.id.as_str()))
            .collect();
        l.sort_by(|a, b| b.time.cmp(&a.time));
        l
    }

    /// Opens the keypad (or, if already unlocked, the view right away).
    pub(crate) fn ouvrir_privees(&mut self) {
        if !self.prive.fichier.actif() {
            self.section = Some(Section::Prive);
            return;
        }
        if self.prive.deverrouille {
            self.aller_privees();
            return;
        }
        self.prive.pave = Some(Pave { etape: Etape::Ouvrir, saisie: String::new(), message: None });
    }

    fn aller_privees(&mut self) {
        self.prive.activite = Some(Instant::now());
        self.section = None;
        self.galerie = None;
        self.vue = Vue::Privees;
        if self.choisie.as_deref().is_some_and(|id| !self.privee(id)) {
            self.choisie = None;
        }
    }

    pub(crate) fn pave_reglages(&mut self, etape: Etape) {
        self.prive.pave = Some(Pave { etape, saisie: String::new(), message: None });
    }

    /// Closes the Private view: nothing private left on screen.
    pub(crate) fn verrouiller(&mut self) {
        if !self.prive.deverrouille && self.vue != Vue::Privees {
            return;
        }
        self.prive.deverrouille = false;
        self.prive.activite = None;
        if self.vue == Vue::Privees {
            self.vue = Vue::Tout;
        }
        self.cacher_privees_ouvertes();
    }

    /// A conversation made private (here or on another device), or the
    /// view closed: the open conversation and its media leave the screen.
    pub(crate) fn cacher_privees_ouvertes(&mut self) {
        if self.vue_privee() {
            return;
        }
        if self.choisie.as_deref().is_some_and(|id| self.privee(id)) {
            self.choisie = None;
            self.menu_conv = false;
            self.fil_cherche_ouvert = false;
        }
        if self.galerie.as_ref().and_then(|g| g.as_deref()).is_some_and(|id| self.privee(id)) {
            self.galerie = None;
        }
        let privees = self.reglages.privees.clone();
        self.resultats_msgs.retain(|r| !privees.contains(&r.conv));
    }

    /// Every 50 ms: relocks after 1 minute of inactivity. True if a redraw is needed.
    pub(crate) fn prive_tic(&mut self) -> bool {
        if self.prive.deverrouille && self.prive.activite.is_none_or(|t| t.elapsed() >= DELAI_VERROU) {
            self.verrouiller();
            return true;
        }
        // The wait countdown, once per second.
        if self.prive.pave.is_some() && self.prive.fichier.attente_jusqu > 0 {
            static DERNIER: AtomicU8 = AtomicU8::new(0);
            let s = (maintenant_ms() / 1000 % 250) as u8;
            return DERNIER.swap(s, Ordering::Relaxed) != s;
        }
        false
    }

    pub(crate) fn prive_activite(&mut self) {
        if self.prive.deverrouille {
            self.prive.activite = Some(Instant::now());
        }
    }

    /// Make private (or not anymore). Outside the Private view, it leaves the screen.
    pub(crate) fn rendre_privee(&mut self, id: String, oui: bool) {
        if oui == self.privee(&id) {
            return;
        }
        if oui {
            self.reglages.privees.push(id.clone());
        } else {
            self.reglages.privees.retain(|x| x != &id);
        }
        if self.choisie.as_deref() == Some(id.as_str()) {
            self.choisie = None;
        }
        self.menu_conv = false;
        self.marques_changees();
        self.cacher_privees_ouvertes();
    }

    /// A key, while the keypad is open: true if it is consumed.
    pub(crate) fn prive_touche(&mut self, k: &gpui::Keystroke) -> bool {
        let Some(pave) = self.prive.pave.as_mut() else { return false };
        if k.key == "escape" {
            self.prive.pave = None;
            return true;
        }
        if k.modifiers.control || k.modifiers.alt || k.modifiers.platform {
            return true;
        }
        if k.key == "backspace" {
            pave.saisie.pop();
            return true;
        }
        let ch = k.key.strip_prefix("numpad").unwrap_or(&k.key);
        if ch.len() == 1
            && let Some(d) = ch.chars().next().filter(char::is_ascii_digit)
        {
            self.prive_chiffre(d);
        }
        true
    }

    fn prive_chiffre(&mut self, d: char) {
        let attente = self.prive.fichier.attente() > 0;
        let Some(pave) = self.prive.pave.as_mut() else { return };
        if matches!(pave.etape, Etape::QueFaire | Etape::ConfirmerRemettre) {
            return;
        }
        let verifie = matches!(pave.etape, Etape::Ouvrir | Etape::Ancien | Etape::Desactiver);
        if verifie && attente {
            return;
        }
        if pave.saisie.len() < CHIFFRES {
            pave.saisie.push(d);
        }
        if pave.saisie.len() == CHIFFRES {
            self.prive_valider();
        }
    }

    fn prive_valider(&mut self) {
        let Some(pave) = self.prive.pave.as_mut() else { return };
        let code = std::mem::take(&mut pave.saisie);
        pave.message = None;
        let etape = pave.etape.clone();
        let bon = |s: &mut Self| {
            if s.prive.fichier.verifier(&code) {
                s.prive.fichier.reussite();
                true
            } else {
                s.prive.fichier.echec();
                if let Some(p) = s.prive.pave.as_mut() {
                    p.message = Some(tr("Code incorrect", "Wrong code"));
                }
                false
            }
        };
        match etape.clone() {
            Etape::Ouvrir => {
                if bon(self) {
                    self.prive.pave = None;
                    self.prive.deverrouille = true;
                    self.aller_privees();
                }
            }
            Etape::Nouveau | Etape::ChangerNouveau => {
                let suite = if etape == Etape::Nouveau { Etape::Confirmer(code) } else { Etape::ChangerConfirmer(code) };
                self.pave_reglages(suite);
            }
            Etape::Confirmer(premier) | Etape::ChangerConfirmer(premier) => {
                if premier != code {
                    let retour = if matches!(etape, Etape::Confirmer(_)) { Etape::Nouveau } else { Etape::ChangerNouveau };
                    self.pave_reglages(retour);
                    if let Some(p) = self.prive.pave.as_mut() {
                        p.message = Some(tr("Les deux codes diffèrent : recommence.", "The codes don't match: try again."));
                    }
                    return;
                }
                let nouveau = !self.prive.fichier.actif();
                self.prive.fichier.poser_code(&code);
                self.prive.fichier.garder();
                self.prive.pave = None;
                if nouveau {
                    poser_lanceur(true);
                }
            }
            Etape::Ancien => {
                if bon(self) {
                    self.pave_reglages(Etape::ChangerNouveau);
                }
            }
            Etape::Desactiver => {
                if bon(self) {
                    if self.reglages.privees.is_empty() {
                        self.desactiver_prive();
                    } else {
                        self.pave_reglages(Etape::QueFaire);
                    }
                }
            }
            Etape::QueFaire | Etape::ConfirmerRemettre => {}
        }
    }

    /// Disables the list on this device (the hash goes, the launcher too).
    fn desactiver_prive(&mut self) {
        self.prive.fichier = FichierPrive::default();
        self.prive.fichier.garder();
        self.prive.pave = None;
        self.verrouiller();
        poser_lanceur(false);
    }

    /// Private ones become normal conversations again (on all devices).
    fn remettre_privees(&mut self) {
        self.reglages.privees.clear();
        self.marques_changees();
        self.desactiver_prive();
    }

    /// `jasette --prive`: the keypad right at startup.
    pub(crate) fn demarrer_prive(&mut self) {
        if std::env::args().any(|a| a == "--prive") {
            self.ouvrir_privees();
        }
    }

    // ---- Drawing ----

    /// The « Rendre privée » / « Retirer des privées » item of the ⋮ menu.
    pub(crate) fn item_menu_prive(&self, id: &str, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !self.prive.fichier.actif() {
            return None;
        }
        let privee = self.privee(id);
        let texte = if privee { tr("Retirer des privées", "Remove from private") } else { tr("Rendre privée", "Make private") };
        let id = id.to_string();
        Some(
            div()
                .id("menu-prive")
                .flex()
                .flex_row()
                .items_center()
                .gap(px(10.))
                .px(px(12.))
                .py(px(9.))
                .rounded(rayon(10.))
                .text_size(px(14.))
                .text_color(th().texte_fort)
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(icone(if privee { "lock-open" } else { "lock" }, 16., th().texte_fort))
                .child(texte)
                .on_click(cx.listener(move |this, _, _, cx| {
                    this.rendre_privee(id.clone(), !privee);
                    cx.notify();
                }))
                .into_any_element(),
        )
    }

    /// The « Verrouiller » (Lock) button in the Private view's header.
    pub(crate) fn bouton_verrouiller(&self, cx: &mut Context<Self>) -> impl IntoElement {
        Self::bouton_icone("f-verrou", "lock", false).on_click(cx.listener(|this, _, _, cx| {
            this.verrouiller();
            cx.notify();
        }))
    }

    /// Settings > Private List.
    pub(crate) fn reglages_prive(&self, cx: &mut Context<Self>) -> AnyElement {
        let actif = self.prive.fichier.actif();
        let n = self.reglages.privees.len();
        let mut g = groupe().child(ligne_interrupteur(
            "p-actif",
            tr("Liste privée", "Private list"),
            tr(
                "Des conversations cachées partout dans Jasette, qu'on rouvre avec un code à 6 chiffres. Le code reste sur cet appareil.",
                "Conversations hidden everywhere in Jasette, reopened with a 6-digit code. The code stays on this device.",
            ),
            actif,
            cx.listener(move |this, _, _, cx| {
                this.pave_reglages(if actif { Etape::Desactiver } else { Etape::Nouveau });
                cx.notify();
            }),
        ));
        let ligne = |id: &'static str, ic: &'static str, titre: &'static str, detail: String| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(14.))
                .px(px(16.))
                .py(px(13.))
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(icone(ic, 18., th().accent))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .gap(px(2.))
                        .child(div().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre))
                        .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                )
        };
        if actif {
            let detail = if anglais() {
                format!("{n} private conversation(s) · shortcut Ctrl+Shift+P")
            } else {
                format!("{n} conversation(s) privée(s) · raccourci Ctrl+Maj+P")
            };
            g = g
                .child(separateur())
                .child(ligne("p-ouvrir", "lock-keyhole", tr("Ouvrir les conversations privées", "Open private conversations"), detail).on_click(
                    cx.listener(|this, _, _, cx| {
                        this.ouvrir_privees();
                        cx.notify();
                    }),
                ))
                .child(separateur())
                .child(
                    ligne("p-changer", "key-round", tr("Changer le code", "Change the code"), tr("Il faut l'ancien code.", "The current code is required.").into())
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.pave_reglages(Etape::Ancien);
                            cx.notify();
                        })),
                );
        }
        let note = if !actif && n > 0 {
            if anglais() {
                format!("{n} conversation(s) made private on another device stay hidden here. Turn on the private list to see them.")
            } else {
                format!("{n} conversation(s) rendue(s) privée(s) sur un autre appareil reste(nt) cachée(s) ici. Active la Liste privée pour les voir.")
            }
        } else {
            tr(
                "« Rendre privée » apparaît dans le menu ⋮ d'une conversation. Une conversation privée ne donne aucune notification. La vue se reverrouille quand la fenêtre perd le focus, ou après 1 minute sans activité. La liste des privées est partagée par le serveur Jasette ; le code, jamais.",
                "“Make private” appears in a conversation's ⋮ menu. A private conversation never notifies. The view locks again when the window loses focus, or after 1 minute without activity. The private list is shared by the Jasette server; the code never is.",
            )
            .to_string()
        };
        carte_section(tr("Liste privée", "Private list"))
            .child(g)
            .child(div().px(px(6.)).pt(px(12.)).text_size(px(12.)).text_color(th().texte_pale).child(note))
            .into_any_element()
    }

    /// The code keypad, on top of everything.
    pub(crate) fn pave_vue(&self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let pave = self.prive.pave.as_ref()?;
        let n = self.reglages.privees.len();
        let (titre, sous_titre): (&'static str, String) = match &pave.etape {
            Etape::Ouvrir => (tr("Conversations privées", "Private conversations"), tr("Entre ton code", "Enter your code").into()),
            Etape::Nouveau => (tr("Liste privée", "Private list"), tr("Choisis un code à 6 chiffres", "Choose a 6-digit code").into()),
            Etape::Confirmer(_) | Etape::ChangerConfirmer(_) => {
                (tr("Liste privée", "Private list"), tr("Entre le code une 2e fois", "Enter the code again").into())
            }
            Etape::Ancien => (tr("Changer le code", "Change the code"), tr("Entre le code actuel", "Enter the current code").into()),
            Etape::ChangerNouveau => (tr("Changer le code", "Change the code"), tr("Choisis le nouveau code", "Choose the new code").into()),
            Etape::Desactiver => (tr("Désactiver la liste", "Turn off the list"), tr("Entre ton code", "Enter your code").into()),
            Etape::QueFaire | Etape::ConfirmerRemettre => (
                tr("Désactiver la liste", "Turn off the list"),
                if anglais() {
                    format!("{n} conversation(s) are still private. What should happen to them?")
                } else {
                    format!("Il reste {n} conversation(s) privée(s). Qu'en fait-on ?")
                },
            ),
        };
        let attente = self.prive.fichier.attente();
        let verifie = matches!(pave.etape, Etape::Ouvrir | Etape::Ancien | Etape::Desactiver);
        let message: Option<String> = if verifie && attente > 0 {
            Some(if anglais() { format!("Too many tries: wait {attente} s") } else { format!("Trop d'essais : attends {attente} s") })
        } else {
            pave.message.map(str::to_string)
        };
        let mut carte = verre(0.97, 22.)
            .shadow(ombre_verre())
            .w(px(320.))
            .p(px(24.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(12.))
            .child(icone("lock", 26., th().accent))
            .child(div().text_size(px(18.)).font_weight(FontWeight::BOLD).text_color(th().texte_fort).child(titre))
            .child(div().text_size(px(13.)).text_color(th().texte_pale).text_center().child(sous_titre));

        if matches!(pave.etape, Etape::QueFaire | Etape::ConfirmerRemettre) {
            let confirmer = pave.etape == Etape::ConfirmerRemettre;
            carte = carte
                .child(
                    bouton_texte(
                        "p-remettre",
                        if confirmer {
                            tr("Oui, les remettre", "Yes, put them back")
                        } else {
                            tr("Les remettre dans l'app (conseillé)", "Put them back in the app (recommended)")
                        },
                        ACCENT,
                    )
                    .on_click(cx.listener(move |this, _, _, cx| {
                        if confirmer {
                            this.remettre_privees();
                        } else {
                            this.pave_reglages(Etape::ConfirmerRemettre);
                        }
                        cx.notify();
                    })),
                )
                .when(!confirmer, |d| {
                    d.child(
                        bouton_texte("p-garder", tr("Les garder cachées", "Keep them hidden"), DANGER).on_click(cx.listener(
                            |this, _, _, cx| {
                                this.desactiver_prive();
                                cx.notify();
                            },
                        )),
                    )
                    .child(
                        div().text_size(px(11.)).text_color(th().texte_pale).text_center().child(tr(
                            "Cachées, elles ne se verront plus avant de réactiver la Liste privée.",
                            "Hidden, they won't show again until the private list is turned back on.",
                        )),
                    )
                })
                .child(lien_annuler(cx));
            return Some(voile(carte).into_any_element());
        }

        // The six dots.
        let mut points = div().flex().flex_row().gap(px(12.)).py(px(6.));
        for i in 0..CHIFFRES {
            let plein = i < pave.saisie.len();
            points = points.child(
                div()
                    .size(px(14.))
                    .rounded(rayon(999.))
                    .border_2()
                    .border_color(th().accent)
                    .when(plein, |d| d.bg(th().accent)),
            );
        }
        carte = carte.child(points).child(
            div()
                .h(px(18.))
                .text_size(px(13.))
                .text_color(th().danger)
                .children(message),
        );
        // The keypad: 1 to 9, then ⌫ 0 (Esc closes).
        let touche = |id: usize, contenu: AnyElement| {
            div()
                .id(("p-touche", id))
                .w(px(72.))
                .h(px(52.))
                .rounded(rayon(14.))
                .flex()
                .items_center()
                .justify_center()
                .cursor_pointer()
                .bg(ton(blanc(0.55), th().menu_champ))
                .hover(|s| s.bg(th().survol))
                .text_size(px(20.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(th().texte_fort)
                .child(contenu)
        };
        let mut grille = div().flex().flex_row().flex_wrap().w(px(72. * 3. + 24.)).gap(px(12.));
        for d in ['1', '2', '3', '4', '5', '6', '7', '8', '9'] {
            grille = grille.child(touche(d as usize, d.to_string().into_any_element()).on_click(cx.listener(
                move |this, _, _, cx| {
                    this.prive_chiffre(d);
                    cx.notify();
                },
            )));
        }
        grille = grille
            .child(div().w(px(72.)).h(px(52.)))
            .child(touche('0' as usize, "0".into_any_element()).on_click(cx.listener(|this, _, _, cx| {
                this.prive_chiffre('0');
                cx.notify();
            })))
            .child(touche(99, icone("delete", 20., th().texte_fort).into_any_element()).on_click(cx.listener(
                |this, _, _, cx| {
                    if let Some(p) = this.prive.pave.as_mut() {
                        p.saisie.pop();
                    }
                    cx.notify();
                },
            )));
        carte = carte.child(grille).child(lien_annuler(cx));
        Some(voile(carte).into_any_element())
    }
}

fn voile(carte: Div) -> gpui::Stateful<Div> {
    div()
        .id("pave-prive")
        .absolute()
        .top_0()
        .left_0()
        .right_0()
        .bottom_0()
        .bg(hsla(0., 0., 0., 0.62))
        .flex()
        .items_center()
        .justify_center()
        // Clicks beside it don't reach the app behind.
        .on_mouse_down(gpui::MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .child(carte)
}

fn lien_annuler(cx: &mut Context<Jasette>) -> gpui::Stateful<Div> {
    div()
        .id("p-annuler")
        .pt(px(4.))
        .text_size(px(13.))
        .text_color(th().texte_pale)
        .cursor_pointer()
        .hover(|s| s.opacity(0.7))
        .child(tr("Annuler", "Cancel"))
        .on_click(cx.listener(|this, _, _, cx| {
            this.prive.pave = None;
            cx.notify();
        }))
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn code_hache() {
        let mut f = FichierPrive::default();
        assert!(!f.actif());
        f.poser_code("123456");
        assert!(f.actif());
        assert!(!f.hache.contains("123456") && !f.sel.is_empty());
        assert!(f.verifier("123456"));
        assert!(!f.verifier("123457"));
        // Two different salts: two different hashes.
        let mut g = FichierPrive::default();
        g.poser_code("123456");
        assert_ne!(f.hache, g.hache);
    }

    #[test]
    fn attente_croissante() {
        let mut f = FichierPrive { sel: "x".into(), hache: "y".into(), iterations: 1, ..Default::default() };
        // Without writing to disk: we simulate echec() without garder().
        for _ in 0..4 {
            f.echecs += 1;
        }
        assert_eq!(f.attente(), 0);
        f.echecs += 1;
        let n = (f.echecs - ESSAIS_LIBRES).min(7);
        f.attente_jusqu = maintenant_ms() + (30i64 << n) * 1000;
        assert!((29..=31).contains(&f.attente()));
    }
}
