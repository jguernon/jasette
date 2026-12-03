# Jasette's Google Play listing

The listing texts are laid out the way `fastlane supply` expects them: they
can be copy-pasted by hand into the Play Console, or uploaded later
with `fastlane supply` (not required).

```
android/play/metadata/android/
├── fr-CA/                       French (Canada): default language
│   ├── title.txt                title (30 chars max)         28
│   ├── short_description.txt    short description (80 max)   77
│   ├── full_description.txt     full description (4000)      ~2,800
│   ├── changelogs/1000.txt      release notes for versionCode 1000 (500 max)
│   └── images/
│       ├── icon.png             512 × 512, 24-bit PNG without transparency
│       ├── featureGraphic.png   1024 × 500 (banner)
│       ├── phoneScreenshots/    TO BE TAKEN (see below)
│       ├── sevenInchScreenshots/   optional
│       └── tenInchScreenshots/     optional
└── en-US/                       English (United States), same structure
```

## The Play version needs a server

The listing describes the `play` variant: client mode only. The « Autonome »
bullet is gone, « Client » comes first, and the description opens with « A
Jasette server is required » and the link to jasette.net/downloads (where the
server and the full version with standalone mode are). Same text in
`metadata/android/*/full_description.txt`.

## Contact details and categorization (Play Console › Store presence)

| Field | Value |
|---|---|
| App name | Jasette |
| Default language | French (Canada) – fr-CA; translation: English (United States) – en-US |
| Type | App (not a game) |
| Category | **Communication** |
| Tags | Messaging, Chat (pick from the proposed list; not SMS: the Play version has no SMS permission) |
| Contact email (public, required) | **TO FILL IN** (an address you are willing to show publicly) |
| Phone | (leave empty) |
| Website | https://jonathanguernon.net/jasette/ |
| Privacy policy | https://jonathanguernon.net/jasette/confidentialite.html |
| Price | Free (a free app can no longer become paid) |
| Countries | All, or at least Canada and the United States |

The names Google Messages, Messenger, Instagram, WhatsApp, Signal and X
appear **neither in the title, nor in the icon, nor in the banner**: Play's
« Impersonation » policy forbids anything that suggests a link
with these brands. They are only named in the description, with the
« not affiliated » notice at the end (see `RISQUES.md`).

## Graphics

- `icon.png`: Jasette's icon as a full square (Play rounds the
  corners itself; do not put rounded corners or a shadow in the file).
- `featureGraphic.png`: the banner, one per language (« Toutes tes
  messageries. Une seule app. » / « All your messengers. One app. »), in the
  page's colors (coral → pink → purple → blue gradient, Unbounded font).
  Sources: `.cache/play-visuels/` (outside git), rendered with headless Chrome.

## Screenshots: to be taken by Jonathan

I could not run the Android app here (no KVM, so no
emulator, and the phone is off limits). The desktop screenshots do not
qualify: Play requires that screenshots show **the Android app
itself** (« Metadata » policy: no misleading visuals). So:

### Fake data, without touching your real accounts

`android/play/serveur-fictif.sh` starts a Jasette server filled with the **same
made-up conversations** as the desktop screenshots (Camille Tremblay, Club de
lecture, Pizzeria Chez Gino…), with no network or account. I checked that it starts
the six fake bridges.

1. On the PC: `android/play/serveur-fictif.sh fr` (or `en` for the English
   screenshots; restart it to switch language).
2. On the phone, **in a guest profile or a 2nd Android user**
   (Settings › System › Users), so as not to touch your real Jasette:
   install the APK (`adb install --user <id> …` or the file), choose
   **Client**, address `<PC IP>:47801`.
3. In a 2nd terminal: `android/play/serveur-fictif.sh --jumeler`, enter the
   code in the app, check the verification code.
4. Take the screenshots (Power + Volume down). A tablet paired the
   same way gives the tablet screenshots.
5. Then delete the guest profile and `.cache/serveur-fictif/`.

### List of screenshots (per language, 4 to 8)

1. The inbox, Dark theme, Head shown (6 services visible).
2. A group conversation with reactions and read receipts.
3. Global search (a word found in several services).
4. The Glass theme (a pastel tint).
5. The EGA theme.
6. Settings › Serveur Jasette, or the « Comment utiliser Jasette ici ? » screen.
7. (optional) A notification with the person's photo.

No screenshot of a service's login page (third-party logos and pages).

### Formats required by Play

- PNG or JPEG, **without transparency**, 320 to 3840 px per side, and the long side
  must not exceed **2 times** the short one. A screenshot from a recent phone
  (1080 × 2400 or 1080 × 2520) is too elongated: it has to be cropped.
- To be featured, Play recommends 1080 × 1920 (9:16). Cropping:

```sh
cd android/play/metadata/android/fr-CA/images/phoneScreenshots
for f in *.png; do magick "$f" -gravity north -crop 1080x2160+0+0 +repage -resize 1080x1920! -alpha off "$f"; done
```

  (The `north` crop removes the bottom, often empty; adjust as needed. The
  `-resize …!` barely squashes from 2160 to 1920; otherwise, `-crop 1080x1920+0+120`.)
- Tablet (optional but recommended): `sevenInchScreenshots/` and
  `tenInchScreenshots/`, same proportion rule, at least 1080 px wide
  to be featured.

Name them `01-boite.png`, `02-groupe.png`…: fastlane uploads them in
alphabetical order.
