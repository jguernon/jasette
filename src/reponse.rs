//! The quick answer window (Linux): « Répondre » in a notification, where the
//! desktop has no field of its own in its notifications. It is the same program
//! run with `--repondre`: the invite comes in as JSON, the answer goes out as
//! JSON, and the running Jasette sends it. A separate process, with its own
//! identity for the desktop: Jasette's window doesn't move, and a rule that
//! sends Jasette to a workspace doesn't take this window along. It also starts
//! with the click's activation token, so Wayland gives it the keyboard.

use super::*;
use std::io::{Read, Write};
use std::process::{Command, Stdio};

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Invite {
    /// The conversation's name.
    pub nom: String,
    /// The message answered, as the notification shows it.
    pub texte: String,
    pub service: String,
    pub couleur: String,
    pub groupe: bool,
    pub photo: Option<PathBuf>,
}

/// Opens the window and waits for the answer. None: closed without sending.
pub fn demander(invite: &Invite, jeton: Option<&str>) -> Option<String> {
    let mut cmd = Command::new(maj::chemin_exe()?);
    cmd.arg("--repondre").stdin(Stdio::piped()).stdout(Stdio::piped());
    if let Some(j) = jeton {
        cmd.env("XDG_ACTIVATION_TOKEN", j).env("DESKTOP_STARTUP_ID", j);
    }
    let mut enfant = cmd.spawn().map_err(|e| eprintln!("jasette : réponse rapide : {e}")).ok()?;
    enfant.stdin.take()?.write_all(&serde_json::to_vec(invite).ok()?).ok()?;
    let sortie = enfant.wait_with_output().ok()?;
    lire(&String::from_utf8_lossy(&sortie.stdout))
}

/// The answer is the last line, a JSON string (the graphics stack may print before it).
fn lire(sortie: &str) -> Option<String> {
    let texte: String = serde_json::from_str(sortie.lines().last()?).ok()?;
    let texte = texte.trim().to_string();
    (!texte.is_empty()).then_some(texte)
}

struct Reponse {
    invite: Invite,
    saisie: Entity<InputState>,
}

impl Reponse {
    fn new(invite: Invite, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let indice = if anglais() { format!("Reply to {}…", invite.nom) } else { format!("Répondre à {}…", invite.nom) };
        let saisie = cx.new(|cx| InputState::new(window, cx).placeholder(indice));
        cx.subscribe_in(&saisie, window, |this, _, ev: &InputEvent, _, cx| {
            if let InputEvent::PressEnter { shift: false, .. } = ev {
                this.envoyer(cx);
            }
        })
        .detach();
        saisie.update(cx, |s, cx| s.focus(window, cx));
        Self { invite, saisie }
    }

    fn envoyer(&mut self, cx: &mut Context<Self>) {
        let texte = self.saisie.read(cx).value().trim().to_string();
        if texte.is_empty() {
            return;
        }
        println!("{}", json!(texte));
        let _ = std::io::stdout().flush();
        cx.quit();
    }
}

impl Render for Reponse {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let i = &self.invite;
        let service = SERVICES_META.into_iter().find(|s| s.cle() == i.service).unwrap_or(Service::GoogleMessages);
        let entete = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(12.))
            .child(avatar(&i.nom, &i.couleur, i.groupe, i.photo.as_ref(), 40.))
            .child(
                div()
                    .flex_1()
                    .min_w(px(0.))
                    .child(div().truncate().font_weight(FontWeight::SEMIBOLD).text_color(th().texte_fort).child(i.nom.clone()))
                    .child(div().text_size(px(13.)).text_color(th().texte).line_clamp(2).child(i.texte.clone())),
            );
        let champ = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(10.))
            .child(
                verre(0.88, 999.)
                    .when(th().sombre, |d| d.bg(th().surface))
                    .flex_1()
                    .min_w(px(0.))
                    .h(px(44.))
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .px(px(12.))
                    .child(logo(service, 20.))
                    .child(div().flex_1().min_w(px(0.)).child(Input::new(&self.saisie).appearance(false))),
            )
            .child(Jasette::bouton_rond("repondre-envoyer", "arrow-up", true).on_click(cx.listener(|this, _, _, cx| this.envoyer(cx))));
        div()
            .size_full()
            .font_family(police())
            .text_size(px(15.))
            .capture_key_down(cx.listener(|_, ev: &KeyDownEvent, _, cx| {
                if ev.keystroke.key == "escape" {
                    cx.quit();
                }
            }))
            .flex()
            .flex_col()
            .bg(th().fond)
            .child(
                gpui_component::TitleBar::new().bg(th().rail).border_color(ton(blanc(0.6), c(0x2c2c2e))).child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.))
                        .text_size(px(13.))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(th().texte)
                        .child(img(icone_app()).size(px(18.)))
                        .child(if anglais() { "Reply" } else { "Répondre" }),
                ),
            )
            .child(div().flex_1().flex().flex_col().justify_between().p(px(16.)).gap(px(12.)).child(entete).child(champ))
    }
}

/// `jasette --repondre`: shows the window, prints the answer.
pub fn fenetre() {
    let mut entree = String::new();
    let _ = std::io::stdin().read_to_string(&mut entree);
    let Ok(invite) = serde_json::from_str::<Invite>(&entree) else {
        eprintln!("jasette : --repondre attend une invitation sur son entrée");
        std::process::exit(2);
    };
    gpui_platform::application().with_assets(Ressources).run(move |cx: &mut App| {
        preparer_interface(cx);
        let mut bounds = Bounds::centered(None, size(px(500.), px(230.)), cx);
        // Near the notifications where the app may place its window (X11).
        bounds.origin.y = px(48.);
        cx.open_window(
            WindowOptions {
                window_bounds: Some(WindowBounds::Windowed(bounds)),
                window_decorations: Some(gpui::WindowDecorations::Client),
                window_background: gpui::WindowBackgroundAppearance::Transparent,
                app_id: Some("jasette-reponse".into()),
                is_resizable: false,
                ..gpui_component::TitleBar::window_options()
            },
            |window, cx| {
                window.on_window_should_close(cx, |_, cx| {
                    cx.quit();
                    true
                });
                let vue = cx.new(|cx| Reponse::new(invite, window, cx));
                cx.new(|cx| Root::new(vue, window, cx))
            },
        )
        .expect("fenêtre");
        cx.activate(true);
    });
}

#[cfg(test)]
mod essais {
    use super::*;

    #[test]
    fn reponse_lue() {
        assert_eq!(lire("bruit\n\"Oui, \\\"parfait\\\" ❤️\"\n").as_deref(), Some("Oui, \"parfait\" ❤️"));
        assert_eq!(lire(""), None);
        assert_eq!(lire("\"  \""), None);
        assert_eq!(lire("bruit"), None);
    }
}
