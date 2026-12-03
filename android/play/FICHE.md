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
│       ├── phoneScreenshots/    see android/play/captures/ (below)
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

## Screenshots and graphics (taken 2026-12-03)

Ready to upload, in `android/play/captures/`:

```
captures/
├── fr-CA/                     phone screenshots, 1080 × 1920 (9:16), framed with a caption
│   ├── 01-boite.png           inbox + Head, dark; the 7 service icons « et plus »
│   ├── 02-groupe.png          group (Telegram): reactions, quoted reply, voice message
│   ├── 03-mood.png            Maya's conversation: Océan Mood, photo, reaction
│   ├── 04-canaux.png          Canaux tab: one accordion per service
│   ├── 05-recherche.png       search « samedi » (Telegram + Matrix)
│   ├── 06-services.png        Réglages › Comptes: the 7 services, reorderable
│   ├── 07-verre.png           Verre theme (light)
│   └── 08-ega.png             EGA theme
├── en-US/                     the same in English (01-inbox, 02-group, 03-mood,
│                              04-channels, 05-search, 06-services, 07-glass, 08-ega)
└── graphiques/
    ├── feature-graphic-fr-CA.png   1024 × 500: icon, « Toutes tes messageries. Une seule app. »,
    │                               the 7 service icons « et plus »
    ├── feature-graphic-en-US.png   1024 × 500, same in English (« and more »)
    └── icon-512.png                512 × 512, no transparency (same as metadata/…/icon.png)
```

How they were made: the `play` variant (debug APK) in an Android 14 emulator
(AOSP image, software emulation), paired with a local demo server
(`jasette-serveur -demo`, FR then `-demo-langue en`, `serveur/DEMO.md`), so
every conversation is made up. Status bar in demo mode (14:45, full battery).
Only the demo's services appear (Telegram, Bluesky, IRC, Matrix, Mastodon,
XMPP, Zulip); captions use the 7 icons followed by « et plus » / « and more »
and « Jusqu'à 20 messageries réunies, selon ce que fournit ton serveur
Jasette ». Frames and captions: HTML rendered with headless Chromium (sources
in `.cache/captures-play/`, outside git). No AI points screenshot (the ✨ list
did not open in the emulator).

The older instructions below (a fake server and a guest profile on a phone)
are kept for later re-takes.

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
