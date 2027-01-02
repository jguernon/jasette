//! Per-thread colours and wallpaper. The versioned mood fits the existing
//! 64-byte mark. Only the private image mark carries a server path.
use super::*;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(super) struct Custom {
    pub colors: [u32; 2],
    pub opacity: u8,
    pub blur: u8,
    pub white: bool,
    pub photo: Option<u128>,
}

impl Default for Custom {
    fn default() -> Self {
        Self {
            colors: [0x326aff, 0x303034],
            opacity: 70,
            blur: 0,
            white: false,
            photo: None,
        }
    }
}

impl Custom {
    pub fn parse(s: &str) -> Option<Self> {
        let mut parts = s.split(':');
        if parts.next()? != "c1" {
            return None;
        }
        let hex = |s: &str| {
            (s.len() == 6 && s.bytes().all(|b| b.is_ascii_hexdigit()))
                .then(|| u32::from_str_radix(s, 16).ok())
                .flatten()
        };
        let colors = [hex(parts.next()?)?, hex(parts.next()?)?];
        let opacity = parts.next()?.parse().ok()?;
        let blur = parts.next()?.parse().ok()?;
        let white = match parts.next()? {
            "w" => true,
            "b" => false,
            _ => return None,
        };
        let photo = match parts.next()? {
            "-" => None,
            v if v.len() == 32 && v.bytes().all(|b| b.is_ascii_hexdigit()) => {
                Some(u128::from_str_radix(v, 16).ok()?)
            }
            _ => return None,
        };
        (parts.next().is_none() && opacity <= 100 && blur <= 30).then_some(Self {
            colors,
            opacity,
            blur,
            white,
            photo,
        })
    }
    pub fn encode(self) -> String {
        format!(
            "c1:{:06x}:{:06x}:{}:{}:{}:{}",
            self.colors[0],
            self.colors[1],
            self.opacity,
            self.blur,
            if self.white { "w" } else { "b" },
            self.photo
                .map(|x| format!("{x:032x}"))
                .unwrap_or_else(|| "-".into())
        )
    }
    pub fn key(self) -> Option<String> {
        self.photo.map(|id| format!("@mood/{id:032x}"))
    }
    pub fn mood(self) -> Mood {
        Mood {
            id: "custom",
            fr: "Sur mesure",
            en: "Custom",
            envoye: (self.colors[0], self.colors[0]),
            texte: ink(self.colors[0]),
            taches: [self.colors[1], if self.white { 0xffffff } else { 0 }, 0],
        }
    }
}

// Black or white, whichever gives the higher WCAG contrast.
pub(super) fn ink(rgb: u32) -> u32 {
    let f = |shift: u32| {
        let x = ((rgb >> shift) & 255) as f32 / 255.;
        if x <= 0.04045 {
            x / 12.92
        } else {
            ((x + 0.055) / 1.055).powf(2.4)
        }
    };
    if 0.2126 * f(16) + 0.7152 * f(8) + 0.0722 * f(0) > 0.17912878 {
        0
    } else {
        0xffffff
    }
}

#[derive(Default, Clone)]
pub(super) struct Editor {
    pub value: Custom,
    pub second: bool,
    pub path: Option<PathBuf>,
    pub busy: bool,
    pub error: Option<String>,
}
#[derive(Default)]
pub(crate) struct WallpaperCache {
    key: Option<(PathBuf, u8)>,
    image: Option<Arc<gpui::Image>>,
}

fn prepare(path: PathBuf) -> Result<(u128, PathBuf), String> {
    let mut decoder = image::ImageReader::open(path)
        .map_err(|e| e.to_string())?
        .with_guessed_format()
        .map_err(|e| e.to_string())?
        .into_decoder()
        .map_err(|e| e.to_string())?;
    use image::ImageDecoder;
    if decoder.total_bytes() > 256 * 1024 * 1024 {
        return Err(tr("Image trop grande", "Image too large").into());
    }
    let orientation = decoder.orientation().ok();
    let mut pic = image::DynamicImage::from_decoder(decoder).map_err(|e| e.to_string())?;
    if let Some(o) = orientation {
        pic.apply_orientation(o)
    }
    if pic.width().max(pic.height()) > 1920 {
        pic = pic.resize(1920, 1920, image::imageops::FilterType::Triangle)
    }
    let mut bytes = vec![];
    image::codecs::jpeg::JpegEncoder::new_with_quality(&mut bytes, 88)
        .encode_image(&pic.to_rgb8())
        .map_err(|e| e.to_string())?;
    let id = u128::from_be_bytes(
        ring::rand::generate::<[u8; 16]>(&ring::rand::SystemRandom::new())
            .map_err(|_| "Random ID")?
            .expose(),
    );
    let dir = dossier_medias().join("wallpapers");
    std::fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    let dest = dir.join(format!("{id:032x}.jpg"));
    std::fs::write(&dest, bytes).map_err(|e| e.to_string())?;
    Ok((id, dest))
}

impl Jasette {
    pub(crate) fn wallpaper(&self, preview: bool, cx: &mut Context<Self>) -> Option<Div> {
        let (value, path) = if preview {
            let f = self.mood_feuille.as_ref()?;
            if f.essai != Some("custom") {
                return None;
            }
            (f.editor.value, f.editor.path.clone())
        } else {
            (
                Custom::parse(self.reglages.moods.get(self.choisie.as_ref()?)?)?,
                None,
            )
        };
        let path = path.or_else(|| self.photos_perso.get(&value.key()?).cloned())?;
        let layer = div()
            .absolute()
            .inset_0()
            .overflow_hidden()
            .opacity(value.opacity as f32 / 100.);
        if value.blur == 0 {
            return Some(layer.child(img(path).size_full().object_fit(ObjectFit::Cover)));
        }
        let slot = usize::from(preview);
        let mut cache = self.wallpapers[slot].borrow_mut();
        let key = (path, value.blur);
        if cache.key.as_ref() != Some(&key) {
            if cache.key.as_ref().map(|k| &k.0) != Some(&key.0) {
                cache.image = None
            }
            cache.key = Some(key.clone());
            cx.spawn(async move |this, cx| {
                cx.background_executor()
                    .timer(std::time::Duration::from_millis(90))
                    .await;
                if !this
                    .read_with(cx, |s, _| {
                        s.wallpapers[slot].borrow().key.as_ref() == Some(&key)
                    })
                    .unwrap_or(false)
                {
                    return;
                }
                let (p, b) = key.clone();
                let output = cx
                    .background_executor()
                    .spawn(async move {
                        let pic = image::open(p).ok()?.thumbnail(960, 960);
                        let sigma = b as f32 * pic.width().min(pic.height()) as f32 / 400.;
                        let blurred = pic.fast_blur(sigma);
                        let mut bytes = vec![];
                        image::codecs::jpeg::JpegEncoder::new_with_quality(&mut bytes, 88)
                            .encode_image(&blurred.to_rgb8())
                            .ok()?;
                        Some(Arc::new(gpui::Image::from_bytes(
                            gpui::ImageFormat::Jpeg,
                            bytes,
                        )))
                    })
                    .await;
                let _ = this.update(cx, |s, cx| {
                    let mut cache = s.wallpapers[slot].borrow_mut();
                    if cache.key.as_ref() == Some(&key) {
                        cache.image = output;
                        cx.notify()
                    }
                });
            })
            .detach();
        }
        Some(
            layer.child(
                img(cache.image.clone()?)
                    .size_full()
                    .object_fit(ObjectFit::Cover),
            ),
        )
    }

    fn choose_wallpaper(&mut self, cx: &mut Context<Self>) {
        let Some(f) = self.mood_feuille.as_mut() else {
            return;
        };
        if f.editor.busy {
            return;
        }
        f.editor.busy = true;
        f.editor.error = None;
        let session = f.session.clone();
        let dialog = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some(t("Choisir").into()),
        });
        cx.spawn(async move |this, cx| {
            let result = match dialog.await {
                Ok(Ok(Some(files))) if !files.is_empty() => Some(
                    cx.background_executor()
                        .spawn(async move { prepare(files[0].clone()) })
                        .await,
                ),
                _ => None,
            };
            let _ = this.update(cx, |s, cx| {
                if let Some(f) = s.mood_feuille.as_mut().filter(|f| f.session == session) {
                    f.editor.busy = false;
                    match result {
                        Some(Ok((id, path))) => {
                            f.editor.value.photo = Some(id);
                            f.editor.path = Some(path)
                        }
                        Some(Err(e)) => {
                            f.editor.error = Some(format!("{} · {e}", t("Image illisible")))
                        }
                        None => {}
                    }
                    cx.notify();
                }
            });
        })
        .detach();
    }

    pub(super) fn save_custom(&mut self, f: FeuilleMood, cx: &mut Context<Self>) {
        if f.editor.busy {
            return;
        }
        if let Some(path) = f.editor.path.clone() {
            let (tx, rx) = std::sync::mpsc::channel();
            if self.pont_distant().is_some_and(|p| {
                p.televerser_photo(path.clone(), move |r| {
                    let _ = tx.send(r);
                })
            }) {
                self.mood_feuille.as_mut().unwrap().editor.busy = true;
                cx.spawn(async move |this, cx| {
                    let result = cx
                        .background_executor()
                        .spawn(async move {
                            rx.recv_timeout(std::time::Duration::from_secs(90))
                                .ok()
                                .and_then(Result::ok)
                        })
                        .await;
                    let _ = this.update(cx, |s, cx| {
                        if let Some(current) =
                            s.mood_feuille.as_mut().filter(|x| x.session == f.session)
                        {
                            current.editor.busy = false;
                            if let Some(remote) = result {
                                s.commit_custom(f, Some(remote))
                            } else {
                                current.editor.error = Some(
                                    tr("Envoi impossible. Réessaie.", "Upload failed. Try again.")
                                        .into(),
                                )
                            }
                            cx.notify();
                        }
                    });
                })
                .detach();
                return;
            }
        }
        let local = f
            .editor
            .path
            .as_ref()
            .map(|p| p.to_string_lossy().into_owned());
        self.commit_custom(f, local)
    }

    fn commit_custom(&mut self, f: FeuilleMood, photo: Option<String>) {
        self.mood_feuille = None;
        if let (Some(key), Some(path)) = (f.editor.value.key(), photo) {
            personne::poser_contact_perso(
                &mut self.reglages.contacts_perso,
                &key,
                "",
                Some(path),
                false,
            );
            if let Some(local) = f.editor.path {
                self.photos_perso.insert(key, local);
            }
        }
        self.poser_mood(&f.id, Some(&f.editor.value.encode()));
        self.poser_emoji_rapide(&f.id, f.emoji);
        self.poser_emoji_rapide(&super::cle_reaction(&f.id), f.reaction);
    }
    pub(super) fn editor_controls(&self, f: &FeuilleMood, cx: &mut Context<Self>) -> Div {
        let value = f.editor.value;
        let mut body = div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .text_size(px(14.))
            .text_color(th().texte_fort);
        let mut colors = div().flex().flex_row().gap(px(10.));
        for (i, label) in [
            tr("Bulle 1 · Envoi", "Bubble 1 · Sent"),
            tr("Bulle 2 · Réception", "Bubble 2 · Received"),
        ]
        .into_iter()
        .enumerate()
        {
            let color = value.colors[i];
            colors = colors.child(
                div()
                    .id(("custom-bubble", i))
                    .flex_1()
                    .rounded(px(14.))
                    .p(px(12.))
                    .cursor_pointer()
                    .bg(c(color))
                    .text_color(c(ink(color)))
                    .border_2()
                    .border_color(if f.editor.second == (i == 1) {
                        th().accent
                    } else {
                        th().trait_fin
                    })
                    .child(format!("{label}   #{color:06X}"))
                    .on_click(cx.listener(move |s, _, _, cx| {
                        if let Some(f) = s.mood_feuille.as_mut() {
                            f.editor.second = i == 1;
                            cx.notify()
                        }
                    })),
            );
        }
        body = body.child(colors);
        let current = value.colors[f.editor.second as usize];
        for (index, (key, label, n, selected)) in [
            (
                "custom-red",
                tr("Rouge", "Red"),
                256,
                (current >> 16) as usize,
            ),
            (
                "custom-green",
                tr("Vert", "Green"),
                256,
                ((current >> 8) & 255) as usize,
            ),
            (
                "custom-blue",
                tr("Bleu", "Blue"),
                256,
                (current & 255) as usize,
            ),
            (
                "custom-opacity",
                tr("Opacité", "Opacity"),
                101,
                value.opacity as usize,
            ),
            ("custom-blur", tr("Flou", "Blur"), 31, value.blur as usize),
        ]
        .into_iter()
        .enumerate()
        {
            if index == 3 {
                let mut buttons = div()
                    .flex()
                    .flex_row()
                    .flex_wrap()
                    .items_center()
                    .gap(px(8.));
                for (i, title) in [
                    tr("Fond d’écran…", "Wallpaper…"),
                    tr("Noir", "Black"),
                    tr("Blanc", "White"),
                    tr("Retirer", "Remove"),
                ]
                .into_iter()
                .enumerate()
                {
                    if i == 3 && value.photo.is_none() {
                        continue;
                    }
                    let active = i == 1 + value.white as usize;
                    buttons = buttons.child(
                        div()
                            .id(("wall-option", i))
                            .bg(if active { th().accent } else { th().menu_champ })
                            .when(active, |d| d.text_color(blanc(1.)))
                            .rounded(px(12.))
                            .px(px(14.))
                            .py(px(8.))
                            .cursor_pointer()
                            .child(title)
                            .on_click(cx.listener(move |s, _, _, cx| {
                                if i == 0 {
                                    s.choose_wallpaper(cx)
                                } else if let Some(f) = s.mood_feuille.as_mut() {
                                    if i == 3 {
                                        f.editor.value.photo = None;
                                        f.editor.path = None
                                    } else {
                                        f.editor.value.white = i == 2
                                    }
                                }
                                cx.notify()
                            })),
                    );
                }
                body = body.child(buttons);
                if value.photo.is_none() {
                    break;
                }
            }
            let bounds = std::rc::Rc::new(std::cell::Cell::new((0f32, 0f32)));
            let measured = bounds.clone();
            let apply = move |s: &mut Self, x: gpui::Pixels, cx: &mut Context<Self>| {
                let (left, width) = bounds.get();
                if width <= 0. {
                    return;
                }
                let step = (((f32::from(x) - left) / width).clamp(0., 1.) * (n - 1) as f32).round()
                    as usize;
                if step == selected {
                    return;
                }
                if let Some(f) = s.mood_feuille.as_mut() {
                    let v = &mut f.editor.value;
                    match index {
                        3 => v.opacity = step as u8,
                        4 => v.blur = step as u8,
                        _ => {
                            let channel = &mut v.colors[f.editor.second as usize];
                            let shift = 16 - 8 * index;
                            *channel = (*channel & !(255 << shift)) | ((step as u32) << shift);
                        }
                    }
                    cx.notify()
                }
            };
            let click = apply.clone();
            let ratio = selected as f32 / (n - 1) as f32;
            let strip = div()
                .id(key)
                .flex_1()
                .relative()
                .h(px(24.))
                .cursor_pointer()
                .child(
                    div().absolute().left_0().right_0().top(px(4.)).h(px(16.)).rounded(px(8.))
                        .when(index < 3, |d| {
                            let shift = 16 - 8 * index;
                            let start = current & !(255 << shift);
                            d.bg(linear_gradient(
                                90.,
                                linear_color_stop(c(start), 0.),
                                linear_color_stop(c(start | (255 << shift)), 1.),
                            ))
                        })
                        .when(index >= 3, |d| {
                            d.bg(th().trait_fin)
                                .child(div().h_full().w(gpui::relative(ratio)).rounded(px(8.)).bg(th().accent))
                        }),
                )
                // The measured range is the actual travel of the thumb's centre.
                .child(
                    div().absolute().left(px(5.)).right(px(5.)).top_0().bottom_0()
                        .child(
                            div().absolute().left(gpui::relative(ratio)).top_0().ml(px(-5.))
                                .w(px(10.)).h_full().rounded(px(5.)).border_1()
                                .border_color(c(0)).bg(blanc(1.)),
                        )
                        .child(
                            gpui::canvas(
                                move |r, _, _| measured.set((r.origin.x.into(), r.size.width.into())),
                                |_, _, _, _| {},
                            ).absolute().inset_0().size_full(),
                        ),
                )
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |s, e: &gpui::MouseDownEvent, _, cx| {
                        click(s, e.position.x, cx)
                    }),
                )
                .on_mouse_move(cx.listener(move |s, e: &gpui::MouseMoveEvent, _, cx| {
                    if e.pressed_button == Some(MouseButton::Left) {
                        apply(s, e.position.x, cx)
                    }
                }));
            body = body.child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(div().w(px(72.)).child(label))
                    .child(strip)
                    .child(
                        div()
                            .w(px(40.))
                            .child(format!("{selected}{}", if index == 3 { "%" } else { "" })),
                    ),
            );
        }
        body.children(f.editor.error.clone())
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn custom_wire() {
        let s = "c1:123456:abcdef:100:30:w:0123456789abcdef0123456789abcdef";
        let value = Custom::parse(s).unwrap();
        assert_eq!(value.encode(), s);
        assert!(s.len() <= 64);
        assert_eq!(
            value.key().unwrap(),
            "@mood/0123456789abcdef0123456789abcdef"
        );
        assert_eq!(
            Custom::parse(&Custom::default().encode()),
            Some(Custom::default())
        );
        for invalid in [
            "rose_bebe",
            "c1:123456:abcdef:101:30:w:-",
            "c1:123456:abcdef:100:31:b:-",
            "c1:123456:abcdef:0:0:w:../../test",
        ] {
            assert!(Custom::parse(invalid).is_none())
        }
        assert_eq!((ink(0), ink(0xffffff)), (0xffffff, 0));
    }
}
