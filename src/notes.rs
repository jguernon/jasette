// « Quoi de neuf ? » (serveur/PROTOCOLE.md, §5.12): post a note (or a
// status) to several services in one go, read contacts' Instagram
// notes (Head bubbles) and, optionally, the music being played (src/musique.rs).
//
// The « Moi » settings screen: the « Quoi de neuf ? » bubble (current note,
// field, Post, Clear, characters left), « Publier sur : Tout ▸ »
// (`notes_services` mark) and « Changer d'avatar ▸ ». Settings > Quoi de
// neuf: `notes_contacts`, `notes_musique` (this device), `notes_musique_format`
// and the same picker.
use super::*;

/// The services that can post a note, in screen order.
/// Discord (custom status, 128 characters) will be added here with its bridge.
pub(crate) const SERVICES_NOTES: [Service; 6] =
    [Service::Instagram, Service::Messenger, Service::WhatsApp, Service::Telegram, Service::Bluesky, Service::Discord];

/// The maximum length of a note on a service (code points).
pub(crate) fn limite(s: Service) -> usize {
    match s {
        Service::Instagram | Service::Messenger => 60,
        Service::WhatsApp => 139,
        Service::Telegram => 70,
        Service::Bluesky => 256,
        Service::Discord => 128,
        _ => 60,
    }
}

/// What the note changes on each service.
fn ce_qui_change(s: Service) -> &'static str {
    match s {
        Service::Instagram => tr("Note de la messagerie · 24 h", "Inbox note · 24 h"),
        Service::Messenger => tr("Note de Messenger · 24 h", "Messenger note · 24 h"),
        Service::WhatsApp => tr("Infos du profil · 24 h", "Profile About · 24 h"),
        Service::Telegram => tr("Bio du profil, jusqu'à l'effacement", "Profile bio, until cleared"),
        Service::Bluesky => tr("Description du profil (bio), jusqu'à l'effacement", "Profile description (bio), until cleared"),
        Service::Discord => tr("Statut personnalisé, jusqu'à l'effacement", "Custom status, until cleared"),
        _ => "",
    }
}

/// A text in French or English, depending on the UI language.
pub(crate) fn tr(fr: &'static str, en: &'static str) -> &'static str {
    if anglais() { en } else { fr }
}

/// Reading contacts' notes: at most every 15 minutes.
const INTERVALLE_LISTE: Duration = Duration::from_secs(15 * 60);

/// My note on a service (`note_moi`).
#[derive(Clone, Debug, Default)]
pub(crate) struct NoteMoi {
    pub text: String,
    pub time: i64,
    pub expires: i64,
    /// "main" or "musique".
    pub source: String,
    /// The hand-written note, set aside by the music.
    pub main_text: String,
}

/// A contact's note (Instagram).
#[derive(Clone, Debug)]
pub(crate) struct NoteContact {
    pub text: String,
    /// Its date (ms); 0: unknown. A note lives 24 h.
    pub time: i64,
}

/// Where a post stands, per service.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum EtatPublication {
    Attente,
    Ok,
    Erreur(String),
}

#[derive(Default)]
pub(crate) struct Notes {
    pub moi: HashMap<Service, NoteMoi>,
    /// Conversation (id prefixed « i: ») → the person's note.
    pub contacts: HashMap<String, NoteContact>,
    /// The result of the last post made here: (service, req, state).
    pub resultats: Vec<(Service, String, EtatPublication)>,
    req: u64,
    pub selecteur_moi: bool,
    pub selecteur_reglages: bool,
    dernier_liste: Option<Instant>,
    dernier_tic: Option<Instant>,
    /// What the avatar bubble showed at the last tick (text, time left):
    /// redraw when the note expires or the countdown changes.
    dernier_titre: Option<(String, String)>,
    moteur: musique::Moteur,
    pub lecteur: Arc<musique::Lecteur>,
}

/// A note is active: non-empty and not expired (`expires` 0: no expiry).
pub(crate) fn note_active(n: &NoteMoi, maintenant: i64) -> bool {
    !n.text.is_empty() && (n.expires == 0 || n.expires > maintenant)
}

/// The common expiry of active notes: the latest, or None if one
/// has none.
fn echeance<'a>(notes: impl Iterator<Item = &'a NoteMoi>) -> Option<i64> {
    let mut max = None;
    for n in notes {
        if n.expires == 0 {
            return None;
        }
        max = max.max(Some(n.expires));
    }
    max
}

/// The time left, short: « 23 h », « 45 min » (at least 1 min).
pub(crate) fn restant_court(ms: i64) -> String {
    let min = (ms.max(0) + 59_999) / 60_000;
    if min >= 60 { format!("{} h", min / 60) } else { format!("{} min", min.max(1)) }
}

/// A character that starts an emoji (Extended_Pictographic, roughly,
/// and the flags' regional indicators).
fn debut_emoji(c: char) -> bool {
    matches!(c as u32,
        0x1F000..=0x1FAFF | 0x2600..=0x27BF | 0x2300..=0x23FF | 0x2B05..=0x2B55 | 0x2190..=0x21FF
        | 0x2934 | 0x2935 | 0x25AA..=0x25FE | 0x203C | 0x2049 | 0x2122 | 0x2139 | 0x3030 | 0x303D
        | 0x3297 | 0x3299 | 0x00A9 | 0x00AE)
        && !(0x1F3FB..=0x1F3FF).contains(&(c as u32))
}

fn regional(c: char) -> bool {
    (0x1F1E6..=0x1F1FF).contains(&(c as u32))
}

/// What extends an emoji: variation selector, skin tone, keycap,
/// tags (flags of Scotland, etc.).
fn modificateur(c: char) -> bool {
    matches!(c as u32, 0xFE0F | 0xFE0E | 0x1F3FB..=0x1F3FF | 0x20E3 | 0xE0020..=0xE007F)
}

/// The first emoji in the text, with its sequences (ZWJ, variation, skin,
/// flags, keycaps « 1️⃣ »); None if there is none.
pub(crate) fn premier_emoji(texte: &str) -> Option<String> {
    let v: Vec<char> = texte.chars().collect();
    let mut i = 0;
    while i < v.len() {
        let c = v[i];
        // A keycap: digit, # or *, (FE0F), 20E3.
        let touche = (c.is_ascii_digit() || c == '#' || c == '*')
            && (v.get(i + 1) == Some(&'\u{20E3}') || (v.get(i + 1) == Some(&'\u{FE0F}') && v.get(i + 2) == Some(&'\u{20E3}')));
        if !touche && !debut_emoji(c) {
            i += 1;
            continue;
        }
        let mut fin = i + 1;
        if regional(c) {
            if v.get(fin).copied().is_some_and(regional) {
                fin += 1;
            }
            return Some(v[i..fin].iter().collect());
        }
        loop {
            while v.get(fin).copied().is_some_and(modificateur) {
                fin += 1;
            }
            // ZWJ followed by another emoji: the sequence continues.
            if v.get(fin) == Some(&'\u{200D}') && v.get(fin + 1).copied().is_some_and(debut_emoji) {
                fin += 2;
                continue;
            }
            break;
        }
        return Some(v[i..fin].iter().collect());
    }
    None
}

impl Jasette {
    // ---- News from the bridges ----

    /// `note_moi`: my current note on this service.
    pub(crate) fn note_moi_recue(&mut self, svc: Service, v: &Value) {
        let s = |k: &str| v.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
        let n = |k: &str| v.get(k).and_then(Value::as_i64).unwrap_or(0);
        self.notes.moi.insert(
            svc,
            NoteMoi { text: s("text"), time: n("time"), expires: n("expires"), source: s("source"), main_text: s("main_text") },
        );
    }

    /// `note_result`: a post's ✓ or error.
    pub(crate) fn note_resultat_recu(&mut self, svc: Service, v: &Value) {
        let req = v.get("req").and_then(Value::as_str).unwrap_or_default();
        let ok = v.get("ok").and_then(Value::as_bool).unwrap_or(false);
        let erreur = v.get("error").and_then(Value::as_str).unwrap_or(tr("échec", "failed")).to_string();
        if !ok && req.starts_with('m') {
            // A music post: in the log only.
            eprintln!("jasette : note musicale {} : {erreur}", svc.court());
        }
        for (s, r, e) in &mut self.notes.resultats {
            if *s == svc && (r == req || req.is_empty()) && *e == EtatPublication::Attente {
                *e = if ok { EtatPublication::Ok } else { EtatPublication::Erreur(erreur.clone()) };
            }
        }
    }

    /// `notes` (Instagram): contacts' notes, full list.
    pub(crate) fn notes_contacts_recues(&mut self, v: &Value) {
        if !self.reglages.notes_contacts {
            return;
        }
        self.notes.contacts.clear();
        for it in v.get("items").and_then(Value::as_array).into_iter().flatten() {
            let (Some(conv), Some(text)) = (it.get("conv").and_then(Value::as_str), it.get("text").and_then(Value::as_str)) else {
                continue;
            };
            if !conv.is_empty() && !text.trim().is_empty() {
                self.notes.contacts.insert(conv.to_string(), NoteContact {
                    text: text.trim().to_string(),
                    time: it.get("time").and_then(Value::as_i64).unwrap_or(0),
                });
            }
        }
    }

    /// The `notes_contacts` mark just changed (here or elsewhere): the local
    /// Instagram bridge receives it (the server notifies its own).
    pub(crate) fn notes_reglees(&mut self) {
        let oui = self.reglages.notes_contacts;
        pont::regler_notes(oui);
        if !oui {
            self.notes.contacts.clear();
        }
        self.notes.dernier_liste = None;
        if let Some(p) = self.meta(Service::Instagram).pont.as_ref()
            && p.local()
        {
            p.envoyer(&json!({"cmd": "notes_contacts", "on": oui}));
        }
    }

    // ---- What is chosen ----

    /// The compatible, connected services.
    pub(crate) fn services_notes_connectes(&self) -> Vec<Service> {
        SERVICES_NOTES.into_iter().filter(|s| !self.meta(*s).absent && self.meta(*s).etat == Etat::Pret).collect()
    }

    fn service_note_choisi(&self, s: Service) -> bool {
        self.reglages.notes_services.is_empty() || self.reglages.notes_services.iter().any(|x| x == s.cle())
    }

    /// The services to post to now: chosen, compatible and ready.
    pub(crate) fn services_notes_choisis(&self) -> Vec<Service> {
        self.services_notes_connectes().into_iter().filter(|s| self.service_note_choisi(*s)).collect()
    }

    /// The limit of the most limiting chosen service.
    fn limite_choisie(&self) -> Option<usize> {
        self.services_notes_choisis().into_iter().map(limite).min()
    }

    /// My current note: the most recent of the non-empty, non-expired notes.
    pub(crate) fn note_actuelle(&self) -> Option<&NoteMoi> {
        let m = maintenant_ms();
        self.notes.moi.values().filter(|n| note_active(n, m)).max_by_key(|n| n.time)
    }

    /// The expiry (ms) of my current note: the latest of the services that
    /// carry it; None if one of them keeps it without expiry (a bio).
    pub(crate) fn echeance_note(&self) -> Option<i64> {
        let m = maintenant_ms();
        let a = self.note_actuelle()?;
        echeance(self.notes.moi.values().filter(|n| note_active(n, m) && n.text == a.text))
    }

    /// What the avatar bubble shows: (text, time left).
    fn etat_bulle_avatar(&self) -> (String, String) {
        match self.note_actuelle() {
            Some(a) => (a.text.clone(), self.echeance_note().map(|e| restant_court(e - maintenant_ms())).unwrap_or_default()),
            None => (String::new(), String::new()),
        }
    }

    fn basculer_service_note(&mut self, s: Service, cx: &mut Context<Self>) {
        let mut l: Vec<String> = if self.reglages.notes_services.is_empty() {
            self.services_notes_connectes().iter().map(|x| x.cle().to_string()).collect()
        } else {
            self.reglages.notes_services.clone()
        };
        if l.iter().any(|x| x == s.cle()) {
            l.retain(|x| x != s.cle());
            if l.is_empty() {
                // At least one service: unchecking the last one doesn't mean « all ».
                return;
            }
        } else {
            l.push(s.cle().to_string());
        }
        self.reglages.notes_services = l;
        self.marques_changees();
        cx.notify();
    }

    fn choisir_tout_notes(&mut self, cx: &mut Context<Self>) {
        if !self.reglages.notes_services.is_empty() {
            self.reglages.notes_services.clear();
            self.marques_changees();
        }
        cx.notify();
    }

    // ---- Posting ----

    fn prochaine_req(&mut self, prefixe: char) -> String {
        self.notes.req += 1;
        format!("{prefixe}{}", self.notes.req)
    }

    /// Post: one `note_set` frame per chosen, ready service, only once.
    pub(crate) fn publier_note(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let texte = self.note_saisie.read(cx).value().trim().to_string();
        let services = self.services_notes_choisis();
        let Some(max) = self.limite_choisie() else { return };
        if texte.is_empty() || texte.chars().count() > max {
            return;
        }
        let audience = self.reglages.notes_audience.min(1);
        self.notes.resultats.clear();
        for s in services {
            let req = self.prochaine_req('n');
            self.commande_svc(
                s,
                json!({"cmd": "note_set", "text": texte, "audience": audience, "source": "main", "req": req}),
            );
            self.notes.resultats.push((s, req, EtatPublication::Attente));
        }
        self.note_saisie.update(cx, |s, cx| s.set_value("", window, cx));
        cx.notify();
    }

    /// Clear: one `note_clear` frame per chosen, ready service.
    fn effacer_note(&mut self, cx: &mut Context<Self>) {
        self.notes.resultats.clear();
        for s in self.services_notes_choisis() {
            let req = self.prochaine_req('n');
            self.commande_svc(s, json!({"cmd": "note_clear", "req": req}));
            self.notes.resultats.push((s, req, EtatPublication::Attente));
        }
        cx.notify();
    }

    // ---- The tick: contacts' notes, the music ----

    /// Called by the news loop (50 ms); only works every
    /// 5 s. True if the screen must be redrawn.
    pub(crate) fn notes_tic(&mut self) -> bool {
        if self.notes.dernier_tic.is_some_and(|t| t.elapsed() < Duration::from_secs(5)) {
            return false;
        }
        self.notes.dernier_tic = Some(Instant::now());
        // The avatar bubble: the expired note goes away, the countdown moves on.
        let titre = self.etat_bulle_avatar();
        let redessiner = self.notes.dernier_titre.as_ref() != Some(&titre);
        self.notes.dernier_titre = Some(titre);
        // Contacts' notes: at most every 15 minutes, if the Head shows any.
        if self.reglages.notes_contacts
            && self.instagram.etat == Etat::Pret
            && self.reglages.head.iter().any(|id| id.starts_with(Service::Instagram.prefixe()))
            && self.notes.dernier_liste.is_none_or(|t| t.elapsed() >= INTERVALLE_LISTE)
        {
            // The bridge reads the tray itself as soon as it is ready: the first tick waits.
            if self.notes.dernier_liste.is_some() {
                self.commande_svc(Service::Instagram, json!({"cmd": "notes_list"}));
            }
            self.notes.dernier_liste = Some(Instant::now());
        }
        self.musique_tic() | redessiner
    }

    /// Does this device post the music?
    /// Never inside a snap: reading Spotify's MPRIS name there would need a
    /// D-Bus plug the Snap Store grants only on request (the row is hidden).
    pub(crate) fn musique_ici(&self) -> bool {
        !dans_snap() && !self.reglages.notes_musique.is_empty() && self.reglages.notes_musique == nom_machine()
    }

    fn musique_tic(&mut self) -> bool {
        let ici = self.musique_ici();
        self.notes.lecteur.actif.store(ici, std::sync::atomic::Ordering::Relaxed);
        if !ici {
            return false;
        }
        self.notes.lecteur.demarrer(dossier_donnees().join("musique-genres.json"));
        let Some(lu) = self.notes.lecteur.derniere.lock().ok().and_then(|mut d| d.take()) else { return false };
        let musicale = self.notes.moi.values().any(|n| n.source == "musique" && !n.text.is_empty());
        let Some(max) = self.limite_choisie() else { return false };
        let lecteur = self.notes.lecteur.clone();
        let format = self.reglages.notes_musique_format.clone();
        let action =
            self.notes.moteur.sondage(maintenant_ms(), lu.as_ref(), musicale, &format, anglais(), max, &|a| lecteur.genre(a));
        match action {
            Some(musique::Action::Publier(texte)) => {
                let audience = self.reglages.notes_audience.min(1);
                for s in self.services_notes_choisis() {
                    let req = self.prochaine_req('m');
                    self.commande_svc(
                        s,
                        json!({"cmd": "note_set", "text": texte, "audience": audience, "source": "musique", "req": req}),
                    );
                }
                true
            }
            Some(musique::Action::Effacer) => {
                for s in self.services_notes_choisis() {
                    let req = self.prochaine_req('m');
                    self.commande_svc(s, json!({"cmd": "note_clear", "source": "musique", "req": req}));
                }
                true
            }
            None => false,
        }
    }

    // ---- The UI ----

    /// A contact's note bubble, above their avatar in the Head.
    pub(crate) fn bulle_note_head(&self, conv: &Conv, avatar: f32, largeur: f32) -> Option<Div> {
        if !self.reglages.notes_contacts || conv.group {
            return None;
        }
        let n = self.notes.contacts.get(&conv.id)?;
        let ega = th().ega || retro::retro();
        let bulle = div()
            .max_w(px(largeur))
            .px(px(6.))
            .py(px(2.))
            .when(!ega, |d| d.rounded(rayon(9.)))
            .bg(ton(blanc(0.97), th().menu))
            .border_1()
            .border_color(ton(blanc(1.), th().trait_fin))
            .shadow(ombre_flottante())
            .text_size(px(10.5))
            .line_height(px(13.))
            .text_color(th().texte_fort)
            .child(div().truncate().child(n.text.clone()));
        Some(
            div()
                .absolute()
                // Above the head, without hiding the unread badge.
                .top(px(-17.))
                .left(px((avatar - largeur) / 2.))
                .w(px(largeur))
                .flex()
                .flex_row()
                .justify_center()
                .child(bulle),
        )
    }

    /// The thought bubble on my avatar (the rail's « Moi » button) when I have
    /// an active note: its first emoji, or « ! ». Top right,
    /// overflowing a bit, like Instagram Notes; hovering shows the note
    /// and the time left (« En vacances ! · 23 h »).
    pub(crate) fn bulle_note_avatar(&self) -> Option<gpui::Stateful<Div>> {
        let a = self.note_actuelle()?;
        let carre = th().ega || retro::retro();
        let signe = premier_emoji(&a.text).unwrap_or_else(|| "!".into());
        let infobulle: SharedString = match self.echeance_note() {
            Some(e) => format!("{} · {}", a.text, restant_court(e - maintenant_ms())).into(),
            None => a.text.clone().into(),
        };
        Some(
            div()
                .id("note-avatar")
                .absolute()
                .top(px(-4.))
                .right(px(-4.))
                .size(px(20.))
                .flex()
                .items_center()
                .justify_center()
                .when(!carre, |d| d.rounded(px(9.)))
                .overflow_hidden()
                // A flat fill in the theme's accent color (the blue of the « + »
                // in dark…), halfway between pale and dark: pale and dark
                // emojis both stay readable on it. A black accent becomes
                // dark gray, a white accent light gray; in EGA, the palette's
                // dark gray instead of black.
                .bg(fond_pastille_note())
                // The border in the background color sets the bubble apart from the avatar;
                // in EGA, a solid light-gray line.
                .border_2()
                .border_color(if th().ega {
                    th().texte_pale
                } else if th().sombre || retro::retro() {
                    alpha(th().rail, 1.)
                } else {
                    c(FOND)
                })
                .when(!carre, |d| d.shadow(ombre_flottante()))
                .text_size(px(12.))
                .line_height(px(14.))
                .font_weight(FontWeight::BOLD)
                .text_color(if th().ega {
                    th().accent
                } else if fond_pastille_note().l > 0.7 {
                    c(0x1c1c1e)
                } else {
                    blanc(1.)
                })
                .child(signe)
                .tooltip(move |w, cx| gpui_component::tooltip::Tooltip::new(infobulle.clone()).build(w, cx)),
        )
    }

    /// A checkbox.
    fn case_note(actif: bool) -> Div {
        let carre = th().ega || retro::retro();
        div()
            .size(px(18.))
            .flex_none()
            .flex()
            .items_center()
            .justify_center()
            .when(!carre, |d| d.rounded(px(5.)))
            .border_2()
            .border_color(if actif { th().accent } else { th().texte_pale })
            .when(actif, |d| d.bg(th().accent).child(icone("check", 12., blanc(1.))))
    }

    /// A radio button.
    fn rond_note(actif: bool) -> Div {
        let carre = th().ega || retro::retro();
        div()
            .size(px(18.))
            .flex_none()
            .flex()
            .items_center()
            .justify_center()
            .when(!carre, |d| d.rounded(px(9.)))
            .border_2()
            .border_color(if actif { th().accent } else { th().texte_pale })
            .when(actif, |d| d.child(div().size(px(8.)).when(!carre, |d| d.rounded(px(4.))).bg(th().accent)))
    }

    /// A collapsible row: « Publier sur : Tout ▸ », « Changer d'avatar ▸ ».
    fn rangee_repliable(id: &'static str, titre: String, ouvert: bool) -> gpui::Stateful<Div> {
        div()
            .id(id)
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .px(px(16.))
            .py(px(13.))
            .cursor_pointer()
            .hover(|s| s.bg(th().survol))
            .child(div().flex_1().min_w(px(0.)).truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(titre))
            .child(icone(if ouvert { "chevron-down" } else { "chevron-right" }, 16., th().texte_pale))
    }

    /// The summary of the choice: « Tout », or the chosen services.
    fn resume_services(&self) -> String {
        if self.reglages.notes_services.is_empty() {
            return tr("Tout", "All").into();
        }
        let noms: Vec<&str> = SERVICES_NOTES
            .into_iter()
            .filter(|s| self.reglages.notes_services.iter().any(|x| x == s.cle()))
            .map(Service::court)
            .collect();
        if noms.is_empty() { tr("Aucun service", "No service").into() } else { noms.join(", ") }
    }

    /// The « Publier sur : Tout ▸ » picker (« Moi » screen and Settings: the
    /// same `notes_services` mark).
    fn selecteur_services(&self, reglages: bool, cx: &mut Context<Self>) -> Div {
        let ouvert = if reglages { self.notes.selecteur_reglages } else { self.notes.selecteur_moi };
        let titre = format!("{} {}", tr("Publier sur :", "Post to:"), self.resume_services());
        let mut g = groupe().child(
            Self::rangee_repliable(if reglages { "notes-sel-r" } else { "notes-sel-m" }, titre, ouvert).on_click(cx.listener(
                move |this, _, _, cx| {
                    if reglages {
                        this.notes.selecteur_reglages = !this.notes.selecteur_reglages;
                    } else {
                        this.notes.selecteur_moi = !this.notes.selecteur_moi;
                    }
                    cx.notify();
                },
            )),
        );
        if !ouvert {
            return g;
        }
        let tout = self.reglages.notes_services.is_empty();
        let rangee = |id: SharedString, actif: bool, titre: String, detail: String, logo_svc: Option<Service>| {
            div()
                .id(id)
                .flex()
                .flex_row()
                .items_center()
                .gap(px(12.))
                .px(px(16.))
                .py(px(10.))
                .cursor_pointer()
                .hover(|s| s.bg(th().survol))
                .child(Self::case_note(actif))
                .when_some(logo_svc, |d, s| d.child(logo(s, 20.)))
                .child(
                    div()
                        .flex_1()
                        .min_w(px(0.))
                        .flex()
                        .flex_col()
                        .child(div().text_color(th().texte_fort).child(titre))
                        .when(!detail.is_empty(), |d| d.child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail))),
                )
        };
        g = g.child(separateur()).child(
            rangee(
                SharedString::from(format!("notes-tout-{reglages}")),
                tout,
                tr("Tout", "All").into(),
                tr("Tous les services connectés, y compris ceux ajoutés plus tard", "Every connected service, including ones added later")
                    .into(),
                None,
            )
            .on_click(cx.listener(|this, _, _, cx| this.choisir_tout_notes(cx))),
        );
        let connectes = self.services_notes_connectes();
        if connectes.is_empty() {
            g = g.child(separateur()).child(
                div()
                    .px(px(16.))
                    .py(px(10.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(tr("Aucun service compatible n'est connecté.", "No compatible service is connected.")),
            );
        }
        for s in connectes {
            let detail = format!("{} · {} {}", ce_qui_change(s), limite(s), tr("caractères", "characters"));
            g = g.child(separateur()).child(
                rangee(SharedString::from(format!("notes-{}-{reglages}", s.cle())), self.service_note_choisi(s), s.court().into(), detail, Some(s))
                    .on_click(cx.listener(move |this, _, _, cx| this.basculer_service_note(s, cx))),
            );
        }
        // The Instagram audience (specific to this device).
        if self.instagram.etat == Etat::Pret && self.service_note_choisi(Service::Instagram) {
            g = g.child(separateur()).child(
                div()
                    .px(px(16.))
                    .pt(px(10.))
                    .text_size(px(12.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(th().texte_pale)
                    .child(tr("Audience Instagram", "Instagram audience")),
            );
            for (a, titre) in [
                (0u8, tr("Abonnés que je suis en retour", "Followers you follow back")),
                (1u8, tr("Amis proches", "Close friends")),
            ] {
                g = g.child(
                    div()
                        .id(SharedString::from(format!("notes-aud-{a}-{reglages}")))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(12.))
                        .px(px(16.))
                        .py(px(8.))
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(Self::rond_note(self.reglages.notes_audience == a))
                        .child(div().text_color(th().texte_fort).child(titre))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.reglages.notes_audience = a;
                            this.reglages.garder();
                            cx.notify();
                        })),
                );
            }
            g = g.child(div().h(px(6.)));
        }
        g
    }

    /// The « Moi » screen: « Quoi de neuf ? », where to post, the avatar.
    pub(crate) fn moi_vue(&self, cx: &mut Context<Self>) -> AnyElement {
        let actuelle = self.note_actuelle().cloned();
        let texte = self.note_saisie.read(cx).value().to_string();
        let n = texte.trim().chars().count();
        let max = self.limite_choisie();
        let restant = max.map(|m| m as i64 - n as i64);
        let peut_publier = n > 0 && restant.is_some_and(|r| r >= 0);
        let peut_effacer = actuelle.is_some() && max.is_some();
        let musicale = actuelle.as_ref().is_some_and(|a| a.source == "musique");
        let ega = th().ega || retro::retro();

        // The current note's bubble, right of my avatar.
        let bulle = div()
            .flex_1()
            .min_w(px(0.))
            .px(px(14.))
            .py(px(10.))
            .when(!ega, |d| d.rounded(rayon(18.)).rounded_tl(rayon(4.)))
            .bg(ton(blanc(0.92), th().surface))
            .border_1()
            .border_color(ton(blanc(1.), th().surface_bord))
            .child(
                div()
                    .text_size(px(16.))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(if actuelle.is_some() { th().texte_fort } else { th().texte_pale })
                    .child(actuelle.as_ref().map(|a| a.text.clone()).unwrap_or_else(|| tr("Quoi de neuf ?", "What's up?").into())),
            )
            .when_some(actuelle.as_ref().filter(|a| a.time > 0), |d, a| {
                let depuis = (maintenant_ms() - a.time).max(0) / 60_000;
                let quand = if depuis < 60 {
                    if anglais() { format!("{} min ago", depuis.max(1)) } else { format!("il y a {} min", depuis.max(1)) }
                } else if anglais() {
                    format!("{} h ago", depuis / 60)
                } else {
                    format!("il y a {} h", depuis / 60)
                };
                d.child(div().text_size(px(12.)).text_color(th().texte_pale).child(quand))
            });

        let compteur = match restant {
            Some(r) => div()
                .flex_none()
                .text_size(px(12.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(if r < 0 { th().danger } else if r <= 10 { c(0xf59e0b) } else { th().texte_pale })
                .child(r.to_string()),
            None => div(),
        };

        let bouton_plein = |id: &'static str, titre: &'static str, actif: bool| {
            div()
                .id(id)
                .px(px(18.))
                .py(px(7.))
                .when(!th().ega, |d| d.rounded(rayon(999.)))
                .text_size(px(13.))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(blanc(1.))
                .bg(degrade_accent())
                .when(actif, |d| d.cursor_pointer().hover(|s| s.opacity(0.88)))
                .when(!actif, |d| d.opacity(0.4))
                .child(titre)
        };

        let mut carte = groupe()
            .p(px(16.))
            .gap(px(12.))
            .child(
                div()
                    .text_size(px(13.))
                    .font_weight(FontWeight::BOLD)
                    .text_color(th().accent)
                    .child(tr("Quoi de neuf ?", "What's up?")),
            )
            .child(div().flex().flex_row().items_start().gap(px(12.)).child(self.mon_avatar("J", 44.)).child(bulle));
        if musicale {
            let mut m = div()
                .flex()
                .flex_col()
                .gap(px(2.))
                .text_size(px(12.))
                .text_color(th().texte_pale)
                .child(tr("🎵 La musique remplace ta note pendant que tu écoutes", "🎵 Music replaces your note while you listen"));
            if let Some(a) = actuelle.as_ref().filter(|a| !a.main_text.is_empty()) {
                m = m.child(format!("{} « {} »", tr("Ta note :", "Your note:"), a.main_text));
            }
            carte = carte.child(m);
        }
        carte = carte
            .child(
                champ_surface()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .pl(px(14.))
                    .pr(px(12.))
                    .py(px(2.))
                    .child(div().flex_1().child(Input::new(&self.note_saisie).appearance(false)))
                    .child(compteur),
            )
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .child(bouton_plein("note-publier", tr("Publier", "Post"), peut_publier).when(peut_publier, |d| {
                        d.on_click(cx.listener(|this, _, window, cx| this.publier_note(window, cx)))
                    }))
                    .child(
                        bouton_texte("note-effacer", tr("Effacer", "Clear"), 0xef4444)
                            .when(!peut_effacer, |d| d.opacity(0.4))
                            .when(peut_effacer, |d| d.on_click(cx.listener(|this, _, _, cx| this.effacer_note(cx)))),
                    )
                    .when(max.is_none(), |d| {
                        d.child(
                            div()
                                .text_size(px(12.))
                                .text_color(th().texte_pale)
                                .child(tr("Aucun service choisi n'est connecté.", "No chosen service is connected.")),
                        )
                    }),
            );
        // After posting: ✓ or the error, per service.
        if !self.notes.resultats.is_empty() {
            let mut r = div().flex().flex_col().gap(px(4.));
            for (s, _, e) in &self.notes.resultats {
                let (marque, couleur, detail) = match e {
                    EtatPublication::Attente => ("…", th().texte_pale, String::new()),
                    EtatPublication::Ok => ("✓", th().succes, String::new()),
                    EtatPublication::Erreur(x) => ("✕", th().danger, x.clone()),
                };
                r = r.child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .text_size(px(13.))
                        .child(div().w(px(14.)).font_weight(FontWeight::BOLD).text_color(couleur).child(marque))
                        .child(logo(*s, 16.))
                        .child(div().text_color(th().texte_fort).child(s.court()))
                        .when(!detail.is_empty(), |d| {
                            d.child(div().flex_1().min_w(px(0.)).text_size(px(12.)).text_color(th().danger).child(detail))
                        }),
                );
            }
            carte = carte.child(r);
        }

        let avatar = groupe()
            .child(
                Self::rangee_repliable("moi-avatar-ligne", tr("Changer d'avatar", "Change avatar").into(), self.menu_avatar)
                    .on_click(cx.listener(|this, _, _, cx| {
                        this.menu_avatar = !this.menu_avatar;
                        cx.notify();
                    })),
            )
            .when(self.menu_avatar, |d| d.child(div().p(px(6.)).child(self.menu_avatar_vue(cx))));

        carte_section(tr("Moi", "Me"))
            .child(carte)
            .child(div().h(px(14.)))
            .child(self.selecteur_services(false, cx))
            .child(div().h(px(14.)))
            .child(avatar)
            .into_any_element()
    }

    /// Settings > Quoi de neuf.
    pub(crate) fn reglages_quoi_de_neuf(&self, cx: &mut Context<Self>) -> AnyElement {
        let ici = self.musique_ici();
        let ailleurs = (!self.reglages.notes_musique.is_empty() && !ici).then(|| self.reglages.notes_musique.clone());
        let detail_musique: String = match &ailleurs {
            Some(app) => {
                if anglais() {
                    format!("On for {app}. Turn it on here to share from this computer.")
                } else {
                    format!("Activé sur {app}. Activez-le ici pour partager depuis cet ordinateur.")
                }
            }
            None => tr(
                "Votre note devient ce que Spotify joue sur cet ordinateur (au plus une fois toutes les 15 min).",
                "Your note becomes what Spotify plays on this computer (at most once every 15 min).",
            )
            .into(),
        };
        let g = groupe().child(ligne_interrupteur(
            "qdn-contacts",
            tr("Afficher les notes de mes contacts", "Show my contacts' notes"),
            tr(
                "Les notes Instagram en petite bulle au-dessus des avatars du Head (lues au plus toutes les 15 min).",
                "Instagram notes in a small bubble above Head avatars (read at most every 15 min).",
            ),
            self.reglages.notes_contacts,
            cx.listener(|this, _, _, cx| {
                this.reglages.notes_contacts = !this.reglages.notes_contacts;
                this.marques_changees();
                this.notes_reglees();
                cx.notify();
            }),
        ));
        // Snap: no « Share what I'm listening to » (see musique_ici).
        let g = if dans_snap() { g } else { self.reglages_musique(g, ici, detail_musique, cx) };
        carte_section(tr("Quoi de neuf", "What's up"))
            .child(
                div()
                    .px(px(4.))
                    .pb(px(8.))
                    .text_size(px(13.))
                    .text_color(th().texte_pale)
                    .child(tr(
                        "Une note courte publiée d'un geste sur vos services, depuis l'écran « Moi ».",
                        "A short note posted in one go to your services, from the “Me” screen.",
                    )),
            )
            .child(g)
            .child(div().h(px(14.)))
            .child(self.selecteur_services(true, cx))
            .into_any_element()
    }

    /// « Share what I'm listening to on Spotify » and its formats.
    fn reglages_musique(&self, g: Div, ici: bool, detail_musique: String, cx: &mut Context<Self>) -> Div {
        let mut g = g.child(separateur()).child(ligne_interrupteur(
            "qdn-musique",
            tr("Partager ce que j'écoute sur Spotify", "Share what I'm listening to on Spotify"),
            detail_musique,
            ici,
            cx.listener(move |this, _, _, cx| {
                this.reglages.notes_musique = if this.musique_ici() { String::new() } else { nom_machine() };
                this.marques_changees();
                cx.notify();
            }),
        ));
        if ici {
            let format = self.reglages.notes_musique_format.clone();
            for (cle, titre, detail) in [
                ("", tr("Artiste ou émission", "Artist or show"), tr("« 🎵 Écoute Daft Punk »", "“🎵 Listening to Daft Punk”")),
                (
                    "genre",
                    tr("Genre", "Genre"),
                    tr(
                        "Le genre est trouvé sur MusicBrainz à partir du nom de l'artiste.",
                        "The genre is looked up on MusicBrainz from the artist's name.",
                    ),
                ),
                ("titre", tr("Titre de la chanson", "Song title"), tr("« 🎵 Titre — Artiste »", "“🎵 Title — Artist”")),
            ] {
                g = g.child(
                    div()
                        .id(SharedString::from(format!("qdn-format-{cle}")))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(12.))
                        .pl(px(32.))
                        .pr(px(16.))
                        .py(px(8.))
                        .cursor_pointer()
                        .hover(|s| s.bg(th().survol))
                        .child(Self::rond_note(format == cle))
                        .child(
                            div()
                                .flex_1()
                                .min_w(px(0.))
                                .flex()
                                .flex_col()
                                .child(div().text_color(th().texte_fort).child(titre))
                                .child(div().text_size(px(12.)).text_color(th().texte_pale).child(detail)),
                        )
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.reglages.notes_musique_format = cle.to_string();
                            this.marques_changees();
                            cx.notify();
                        })),
                );
            }
            g = g.child(div().h(px(6.)));
        }
        g
    }
}

/// The fill of my note's emoji badge: the theme's accent, except a
/// near-black accent (dark gray) or near-white one (light gray).
fn fond_pastille_note() -> Hsla {
    if th().ega {
        return c(0x555555);
    }
    let a = th().accent;
    if a.l < 0.18 {
        c(0x48484a)
    } else if a.l > 0.88 {
        c(0xc7c7cc)
    } else {
        hsla(a.h, a.s, a.l, 1.)
    }
}

/// Is the message a single emoji (one grapheme: ZWJ, skin, flag,
/// keycap included), spaces removed? It then shows large, without a bubble
/// (src/pop.rs). Two or more emojis stay ordinary text.
pub(crate) fn emoji_seul(texte: &str) -> bool {
    let t = texte.trim();
    let Some(e) = premier_emoji(t) else { return false };
    if e != t {
        return false;
    }
    // A lone text symbol (©, ®, ™, ↔…) is not an emoji without its variation selector.
    let c = e.chars().next().map(|c| c as u32).unwrap_or(0);
    e.chars().count() > 1 || c >= 0x1F000 || (0x2600..=0x27BF).contains(&c) || (0x2B05..=0x2B55).contains(&c) || (0x2300..=0x23FF).contains(&c)
}

#[cfg(test)]
mod essais_bulle_note {
    use super::*;

    fn note(text: &str, time: i64, expires: i64, source: &str) -> NoteMoi {
        NoteMoi { text: text.into(), time, expires, source: source.into(), main_text: String::new() }
    }

    #[test]
    fn restant() {
        assert_eq!(restant_court(23 * 3_600_000 + 59 * 60_000), "23 h");
        assert_eq!(restant_court(24 * 3_600_000), "24 h");
        assert_eq!(restant_court(45 * 60_000), "45 min");
        assert_eq!(restant_court(10_000), "1 min");
        assert_eq!(restant_court(-5), "1 min");
    }

    #[test]
    fn active_et_echue() {
        assert!(note_active(&note("Salut", 1, 1000, "main"), 999));
        assert!(!note_active(&note("Salut", 1, 1000, "main"), 1000));
        assert!(note_active(&note("Bio", 1, 0, "main"), i64::MAX));
        assert!(!note_active(&note("", 1, 0, "main"), 0));
    }

    #[test]
    fn echeance_commune() {
        let a = note("x", 1, 500, "main");
        let b = note("x", 2, 900, "main");
        let bio = note("x", 3, 0, "main");
        assert_eq!(echeance([&a, &b].into_iter()), Some(900));
        assert_eq!(echeance([&a, &bio].into_iter()), None);
    }

    #[test]
    fn seul() {
        for oui in ["👍", "  ❤️ ", "👨‍👩‍👧‍👦", "👍🏽", "🇨🇦", "1️⃣", "🏴󠁧󠁢󠁳󠁣󠁴󠁿"] {
            assert!(emoji_seul(oui), "{oui}");
        }
        for non in ["👍👍", "👍 ok", "ok", "", "©", "1", "😀😀😀"] {
            assert!(!emoji_seul(non), "{non}");
        }
    }

    #[test]
    fn emoji() {
        assert_eq!(premier_emoji("🌴 En vacances").as_deref(), Some("🌴"));
        assert_eq!(premier_emoji("🎵 Écoute Daft Punk").as_deref(), Some("🎵"));
        assert_eq!(premier_emoji("En vacances !"), None);
        assert_eq!(premier_emoji("Go 🇨🇦 !").as_deref(), Some("🇨🇦"));
        assert_eq!(premier_emoji("👩‍💻 au boulot").as_deref(), Some("👩‍💻"));
        assert_eq!(premier_emoji("Famille 👨‍👩‍👧‍👦").as_deref(), Some("👨‍👩‍👧‍👦"));
        assert_eq!(premier_emoji("❤️ toi").as_deref(), Some("❤️"));
        assert_eq!(premier_emoji("👍🏽 ok").as_deref(), Some("👍🏽"));
        assert_eq!(premier_emoji("Top 1️⃣").as_deref(), Some("1️⃣"));
        assert_eq!(premier_emoji("🏴󠁧󠁢󠁳󠁣󠁴󠁿 Écosse").as_deref(), Some("🏴󠁧󠁢󠁳󠁣󠁴󠁿"));
        assert_eq!(premier_emoji("Prix 12 $"), None);
    }
}
