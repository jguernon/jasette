# Jasette's App Store listing

Everything to paste into App Store Connect for the iOS app (`ca.jasette.ios`),
French (Canada) as the primary language and English (U.S.) as a localization.
Nothing here has been sent to Apple.

## Screenshots

```
ios/AppStore/captures/
├── fr-CA/
│   ├── bruts/iphone/      raw simulator screenshots, 1320 × 2868 (iPhone 17 Pro Max, 6.9")
│   ├── bruts/ipad/        raw, 2064 × 2752 (iPad Pro 13-inch M5)
│   ├── legendees/iphone/  captioned, 1320 × 2868: these go into App Store Connect
│   ├── legendees/ipad/    captioned, 2064 × 2752
│   └── services.png       1600 × 900: the 7 service icons + « et plus » (site, social)
└── en-US/                 same structure
```

Order (same in both languages):

| # | File | Caption (FR) | Caption (EN) |
|---|---|---|---|
| 1 | `01-liste` | Jusqu'à 20 messageries réunies + the 7 icons « et plus » | Up to 20 messaging services together + « and more » |
| 2 | `02-groupe` | Photos, réactions, groupes | Photos, reactions, groups |
| 3 | `03-ia` | L'essentiel, en un coup d'œil | What matters, at a glance |
| 4 | `04-verre` | Un look qui te ressemble | Make it yours |
| 5 | `05-canaux` | Tes salons, bien rangés | Your rooms, neatly sorted |
| 6 | `06-recherche` | Retrouve tout, vite | Find anything, fast |
| 7 | `07-fiche` | Une fiche par personne | A card for each person |
| 8 | `08-apparence` | Cinq thèmes au choix | Five themes to choose from |

Content rules (decided 2026-12-03): only the services with open protocols or
official third-party APIs appear (Telegram, Bluesky, IRC, Matrix, Mastodon,
XMPP, Zulip), always followed by « et plus » / « and more »; no other
service's name, icon or look-alike anywhere; no « alpha ». The data comes from
the demo server (`serveur/DEMO.md`): invented people, `example.org`.

How they were made: the demo server (`-demo`, FR on 127.0.0.1:47991, EN on
47992) on the Mac, the Debug build in fresh simulators made for this and
deleted afterwards, status bar overridden (9:41, full bars, 100 %), dark
appearance; the screens opened with the Debug launch arguments
(`-essaiAdresse 127.0.0.1:47991 -essaiCode 246810`, `-essaiOuvrir`,
`-essaiIA ouvrir`, `-essaiTheme verre -essaiTeinte lavande`,
`-essaiVue canaux`, `-essaiRecherche dimanche|Sunday`, `-essaiFiche 1`,
`-essaiEcran reglages -essaiReglages apparence`). Captions: HTML rendered by
headless Chromium (generator kept outside git, in `.cache/appstore/gen/`).

## App information

| Field | FR (primary) | EN |
|---|---|---|
| Name (30) | **Jasette** | **Jasette** |
| Subtitle (30) | Toutes tes messageries réunies (30) | All your chats in one place (27) |
| Primary category | Social Networking (Réseaux sociaux) | |
| Secondary category | Productivity (Productivité) | |
| Privacy Policy URL | https://jasette.net/confidentialite.html | same |
| Support URL | https://jasette.net/ | same |
| Marketing URL (optional) | https://jasette.net/ | same |
| Copyright | 2026 Jonathan Guernon | |
| Price | Free | |

If the name « Jasette » is already taken on the App Store, fall back to
« Jasette Messagerie » / « Jasette Chat » (no third-party brand in the name).

## Promotional text (170)

FR (141):

> Jusqu'à 20 messageries réunies, selon ce que fournit ton serveur Jasette. Une seule boîte, cinq thèmes et l'essentiel de chaque conversation.

EN (139):

> Up to 20 messaging services together, depending on what your Jasette server provides. One inbox, five themes, and what matters at a glance.

## Keywords (100, no third-party brands)

FR (96):

```
messagerie,unifiée,clavardage,chat,boîte de réception,groupes,salons,auto-hébergé,serveur,fédéré
```

EN (91):

```
messaging,unified,inbox,chat app,texting,groups,rooms,channels,self-hosted,server,federated
```

(Keywords never name Telegram, Bluesky, Matrix, Mastodon, Zulip or any other
service: guideline 2.3.7 forbids other apps' names and trademarks there.)

## Description FR

```
Un serveur Jasette est requis (gratuit, pour Linux, Mac ou Windows) : cette app s'y branche. Serveur et apps de bureau : jasette.net

Jasette réunit tes conversations de Telegram, Bluesky, IRC, Matrix, Mastodon, XMPP, Zulip et plus dans une seule boîte de réception, triées dans l'ordre où elles arrivent. Jusqu'à 20 messageries réunies, selon ce que fournit ton serveur Jasette.

Sans intermédiaire : l'app ne parle qu'à ton propre serveur Jasette, qui garde tes sessions. Il n'y a pas de « nuage Jasette », pas de compte Jasette, pas de publicité, pas de pistage. Le code est ouvert (AGPL-3.0).

UNE SEULE BOÎTE
• Toutes tes conversations, tous services confondus, avec leurs vrais groupes, photos et réactions.
• Le Head : la grille de visages de tes gens les plus importants, en tête de ta boîte.
• Favoris, épingles et archives.
• Canaux : tes serveurs, espaces et réseaux rangés en accordéons, avec leurs salons.
• Recherche : un mot, et Jasette retrouve les conversations de tous tes services à la fois.

POUR CEUX QUI JASENT BEAUCOUP
• Réactions, réponses citées, messages modifiés, photos et messages vocaux.
• La fiche d'une personne : relie ses conversations d'un service à l'autre, mets-la en sourdine.
• L'essentiel (optionnel) : ton serveur peut noter les points à retenir de chaque conversation, avec ta propre clé d'IA. Rien n'est envoyé sans ton geste.

TON SERVEUR, TES SESSIONS
• Jumelage par code à six chiffres, puis un code de vérification à comparer.
• Connexion TLS 1.3 avec certificat épinglé ; identifiants gardés dans le trousseau iOS.
• Notifications, même app fermée, envoyées par ton propre serveur (avec ta clé APNs).

À TON GOÛT
• Cinq thèmes : Sombre, Verre (huit teintes), EGA, Live et Sirène.
• Une ambiance par conversation, la taille des messages, la grille du Head.
• Interface en français ou en anglais.

VIE PRIVÉE
Tes messages et tes sessions restent sur ton appareil et sur ton propre serveur. Le développeur ne reçoit rien et ne voit rien.

À SAVOIR
Jasette est un projet indépendant. Il n'est ni affilié, ni approuvé, ni commandité par les services auxquels ton serveur se connecte. Les noms des services sont des marques de leurs propriétaires respectifs et ne servent ici qu'à indiquer avec quoi Jasette fonctionne. Utilise Jasette dans le respect des conditions de chaque service.
```

## Description EN

```
A Jasette server is required (free, for Linux, Mac or Windows): this app connects to it. Server and desktop apps: jasette.net

Jasette brings your conversations from Telegram, Bluesky, IRC, Matrix, Mastodon, XMPP, Zulip and more into a single inbox, sorted in the order they arrive. Up to 20 messaging services together, depending on what your Jasette server provides.

No middleman: the app only talks to your own Jasette server, which keeps your sessions. There is no « Jasette cloud », no Jasette account, no ads, no tracking. The code is open (AGPL-3.0).

ONE INBOX
• All your conversations, across services, with their real groups, photos and reactions.
• The Head: a grid of your most important people's faces at the top of your inbox.
• Favorites, pins and archives.
• Channels: your servers, spaces and networks as accordions, with their rooms.
• Search: one word, and Jasette finds conversations across all your services at once.

FOR PEOPLE WHO CHAT A LOT
• Reactions, quoted replies, edited messages, photos and voice messages.
• A person's card: link their conversations across services, mute them.
• What matters (optional): your server can note the points to remember from each conversation, with your own AI key. Nothing is sent without your action.

YOUR SERVER, YOUR SESSIONS
• Pairing with a six-digit code, then a verification code to compare.
• TLS 1.3 with a pinned certificate; credentials kept in the iOS Keychain.
• Notifications, even with the app closed, sent by your own server (with your APNs key).

YOUR WAY
• Five themes: Dark, Glass (eight tints), EGA, Live and Sirène.
• A mood per conversation, message size, the Head's grid.
• French or English interface.

PRIVACY
Your messages and sessions stay on your device and on your own server. The developer receives nothing and sees nothing.

GOOD TO KNOW
Jasette is an independent project. It is not affiliated with, endorsed or sponsored by the services your server connects to. Service names are trademarks of their respective owners and are only used here to say what Jasette works with. Use Jasette in accordance with each service's terms.
```

## App Review Information

| Field | Value |
|---|---|
| Sign-in required | Yes (pairing with a Jasette server, no username/password) |
| User name | `thinkcentretc.tail14026a.ts.net:10000` (server address, with its port) |
| Password | `246810` (pairing code) |
| Contact | Jonathan Guernon, email and phone: TO FILL IN |

Notes (paste as is, English):

```
Jasette is a client for a self-hosted Jasette server: the app has no account system and no cloud of ours; it pairs with the user's own server, which runs on their computer and keeps their messaging sessions.

For the review we host a demo server. It contains only invented conversations (made-up people, example.org addresses) on open services: Telegram, Bluesky, IRC, Matrix, Mastodon, XMPP and Zulip. It never connects to any real service.

To sign in:
1. Open Jasette and enter the server address exactly as written, with its port: thinkcentretc.tail14026a.ts.net:10000
2. Enter the pairing code: 246810 (permanent, works for any number of devices).
3. The app shows a verification code: it must be 043 689. Confirm it.

You then see the inbox. You can open conversations, send messages (the invented person answers after a few seconds), react, search, browse the Channels tab, open a person's card (tap the name at the top of a conversation), and change the theme in Settings > Appearance. The ✨ button at the top right of a conversation shows the demo's pre-written "points to remember" (no AI service is called by the demo).

Push notifications need the server owner's own APNs key and are not active on the demo server.
```

## Before submitting

- Contact email and phone in « App Review Information » (not public).
- App Privacy: « Data Not Collected » is accurate for the developer (nothing
  reaches us); the messages go only to the user's own server.
- Age rating: user-generated content and unrestricted messaging with other
  people → answer « Yes » to user-generated content / messaging.
- Export compliance: the app uses TLS only (standard encryption, exempt);
  `Info.plist` already declares `ITSAppUsesNonExemptEncryption`.
- The build: a Release archive signed for distribution (not the unsigned
  `.ipa` of `empaqueter-ios.sh`): `paquets/empaqueter-ios.sh appstore`.
- `ios/README.md` no longer says « alpha »; the app itself shows « 1.0.6 (567) »
  in Réglages, without « alpha ».

## Internal notes: review risks (do not paste anywhere public)

- **5.2.2 (third-party services)**: « if your app uses, accesses, monetizes
  access to, or displays content from a third-party service, ensure that you
  are specifically permitted to do so under the service's terms of use ».
  The app itself only talks to the user's Jasette server, but a real server
  can bridge WhatsApp, Messenger, Instagram, Signal, X, Snapchat, iMessage…
  through unofficial clients whose terms forbid it. If Apple sees those in the
  app (in a real user's list, in Settings › Accounts, or on jasette.net), it
  can ask for proof of authorization for each. The listing and the demo only
  show the seven open services for that reason. Keep the description's list
  to those seven.
- **2.3.1 (hidden features)**: the reviewer sees seven services, users may
  see twenty. Defense: the app shows whatever the user's own server offers;
  the listing says « selon ce que fournit ton serveur ». Avoid any wording
  that promises a specific big-brand service.
- **4.2 / 2.1 (minimum functionality, completeness)**: an app that needs a
  server the reviewer must not install. The hosted demo server answers it;
  it must stay up during review (ThinkCentreTC, `systemctl --user status
  jasette-demo`, Funnel on TCP 10000).
- **5.1.2 (AI)**: the ✨ points are made by the user's server with the user's
  own Claude or Grok API key; the app sends nothing to an AI. If asked, explain that
  it is off by default and configured on the server by its owner.
- **Trademarks**: the service badges in the app are the real logos
  (nominative use); never look-alike logos.
