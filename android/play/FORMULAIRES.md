# Play Console forms: ready-made answers

Play Console › your app › **App content** (under
« Monitor and improve › Policy and programs »). Each section below
matches a card on that page. The answers target the full app
(embedded bridges); for the `play` variant described in `RISQUES.md`, the
differences are noted.

---

## 1. Privacy policy

URL: `https://jguernon.github.io/jasette/privacy.html`

Both the privacy policy and the deletion instructions are static HTML on
the `gh-pages` branch. Keep Play Console and Settings → About in sync.
Check both URLs without authentication after deployment.

---

## 2. Data safety

### Google's definitions, and what they mean for Jasette

Source: [Data safety, Play Console Help](https://support.google.com/googleplay/android-developer/answer/10787469).

- **Collecting** means « transmitting data from your app off a user's
  device ». The definition does not depend on the destination. Data
  sent directly to a third party therefore also counts, even if it **never**
  reaches the developer. For Jasette, a message sent to WhatsApp or
  a photo uploaded to Messenger is **collected** data.
- **Processed only on the device**: data that never leaves the
  device does not have to be declared. That is the case for **contacts** (Jasette
  reads them for photos and names, without ever sending them), settings and
  marks (Head, Favorites, pins, archives), which otherwise only go to the
  user's own server.
- **End-to-end encryption**: data unreadable by any
  intermediary, *the developer included*, is exempt. Here it covers
  **only** WhatsApp, Signal and Messenger's encrypted conversations, not
  the rest (SMS/RCS via Google, Instagram, X). So we do not use it to
  exempt everything: we declare.
- **Sharing** means transferring collected data to a **third party**. An
  exception exists: a transfer « based on a specific user action, when the
  user reasonably expects it ». That is then not
  sharing. Here, the user connects each service themselves and sends
  each message themselves. → **No sharing.**
- **The Jasette server** belongs to the user. The developer has no
  access to it. It falls under the same case: a transfer the user wants, which
  is not sharing.

### Answers, screen by screen

**Overview**

| Question | Answer |
|---|---|
| Does your app collect or share any of the required user data types? | **Yes** |
| Is all of the user data collected by your app encrypted in transit? | **Yes** (TLS to the services; pinned TLS 1.3 to the Jasette server) |
| Which of the following methods of account creation does your app support? | **My app does not allow users to create an account** (you sign in to the services' existing accounts; no Jasette account) |
| Can users request that their data be deleted? | **Yes**: Settings › Accounts › Disconnect erases a service's session; uninstalling the app erases everything. No data is kept by the developer. |
| Data deletion URL (if requested) | `https://jguernon.github.io/jasette/delete-data.html` |

**Data types to check**, all with the same answers:
*Collected: Yes · Shared: No · Processed ephemerally: No ·
Required (not optional) · Purpose: App functionality*.

| Category | Type | Why |
|---|---|---|
| Messages | **SMS or MMS** | Google Messages SMS/RCS messages, sent and received by the user's Jasette server. (`play` variant without Google: keep it, since Client mode relays them.) |
| Messages | **Other in-app messages** | Messenger, Instagram, WhatsApp, Signal, X |
| Photos and videos | **Photos**, **Videos** | Attachments sent by the user |
| Audio files | **Voice or sound recordings** | Voice messages |
| Files and docs | **Files and docs** | Attachments |
| Personal info | **User IDs** | Each service's identifier and session tokens, sent to that service (and to the Jasette server in Client mode) |

**Do not check** (and why, if a reviewer asks):

- **Contacts**: read and used only on the device. When the user
  writes to a number from their address book, that number becomes the recipient of a
  message, already declared under « Messages ».
- Location, Health, Financial info, Web browsing, Call history, Calendar,
  Advertising IDs: never touched.
- App info and performance (crashes, diagnostics): nothing is sent.
- App activity: marks (Head, pins, archives) stay on the
  device, or go only to **the user's** server. If
  the reviewer insists, add « App activity › Other actions »,
  with the same answers as above.
- The **device name** (« Pixel de Jonathan ») is sent once to the
  user's Jasette server during pairing. It is a label chosen
  by the user, not a device identifier in Google's sense: we do not
  declare it.

**Security practices**: « Encrypted in transit »: Yes. « Data
deletion »: Yes. (Do not check « independent security review », there has been
none.)

---

## 3. Ads

**No, my app does not contain ads.**

## 4. App access: how the reviewer can test

Under **App content → Sign in details**, keep restricted access enabled.
Google rejected build 10671 under Android Auto because two test credentials
or a way past all login screens were missing. Preserve both saved entries
(Device A and Device B). For each one, fill in all three fields:

- Username: the complete demo hostname with the literal suffix `:10000`.
- Password: that device’s permanent six-digit demo pairing code.
- Instructions: select Client, then Use my Jasette server. Map the username
  to Server address and the password to 6-digit code. Tap Continue, verify
  the number for that specific code and tap Yes, pair. No external login.
  Allow notifications for Android Auto. Send a text to Noah in Matrix and
  return Home to test the automatic reply, read aloud and dictated reply.

Both codes grant access to the same simulated mailbox. They are separate
pairings, not independent users. Do not paste production credentials or
real conversations into this demo. See `serveur/DEMO.md`.

**Always write the port attached to the address.** On 2026-12-15 Play
rejected 10628 (« Login Credentials »): the instructions said « Address: …,
port 10000 », the reviewer typed the address alone, and the app, trying
Funnel's ports in order, reached the real server on 8443, which refused the
demo code. Their screenshot showed another verification code than 043 689.

Demo server: hosted on ThinkCentreTC since 2026-12-03 (`serveur/DEMO.md`,
« Hosted for the reviewers »). No real account is needed.

## 5. Content rating (IARC questionnaire)

- Email: **TO FILL IN**
- Category: **« Utility, Productivity, Communication, or Other »**.
  Not « Social networking… user-generated content sharing »: Jasette has no public content.

Answers (Jasette creates no content: it displays private messages that
the user exchanges with their contacts):

| Question | Answer |
|---|---|
| Violence, blood, fear | No |
| Sexuality, nudity | No |
| Crude language | No |
| Controlled substances (drugs, alcohol, tobacco) | No |
| Simulated or real gambling | No |
| Digital / in-app purchases | No |
| **Can users interact or exchange content with each other?** | **Yes** (user-to-user messaging, photos, videos) |
| Does the app share the user's location with others? | No |
| Does the app allow buying digital goods? | No |
| User-generated content: is there moderation? | Not applicable: Jasette publishes nothing; moderation and reporting are each service's responsibility (Jasette has no public content) |
| Is the app a web browser or a search engine? | No |
| Is the app primarily a news or education app? | No |

Expected rating: **Everyone / 3+ (PEGI 3, ESRB Everyone)**, with the
interactive elements **« Users Interact »** and **« Shares
Info »**. A messaging app may come out as **Teen/12+** depending on the country.
That is normal, nothing to fix.

## 6. Target audience and content

| Question | Answer |
|---|---|
| Target age groups | **18 and over** only (checking 16-17 too is possible, but it adds requirements; the connected services require 13+ and WhatsApp 13/16+ depending on the country) |
| Could the app unintentionally appeal to children? | **No** (no characters, no game; a messaging tool) |
| Listing: « Designed for Families » | No |

## 7. News apps

**No, my app is not a news app.**

## 8. Government apps

**No** (the app is neither developed nor published on behalf of a government).

## 9. Financial features

**My app doesn't provide any financial features** (check the « none » box).

## 10. Health apps

**No / no health features.**

## 11. Contact tracing / COVID-19 status

**No.**

## 12. Sensitive permissions declaration

### No SMS permission, no package installation

The `play` variant (the AAB) declares **neither** `READ_SMS`, `SEND_SMS`,
`RECEIVE_SMS`, `RECEIVE_MMS` **nor** `REQUEST_INSTALL_PACKAGES`: they are removed
from its manifest (`app/src/play/AndroidManifest.xml`), checked in the merged
manifest. So no « SMS and Call Log » declaration form, and Play handles the
updates. (The website APK, `complet`, keeps them: see `SMS.md`.)

### READ_CONTACTS (Contacts)

Contacts are **not** a « high-risk » Play permission (unlike
SMS, Call log, Accessibility, All files). There is no dedicated declaration
form. The check goes through the Data safety form (§ 2) and the policy.
If a reviewer asks for a justification
(Policy › « Permissions and APIs that Access Sensitive Information »):

> Jasette reads the device's contacts (names, phone numbers and photos) only on
> the device, to show each person's photo next to their conversations and to
> let the user pick a recipient in "New message". The permission is requested
> only when the user opens one of these two features, never at launch, and the
> app works fully if it is denied. Contacts are never uploaded or sent anywhere.

### POST_NOTIFICATIONS

Ordinary runtime permission, no declaration. It is used to announce
new messages. Jasette requests it on first launch, and it can be
denied.

### INTERNET, ACCESS_NETWORK_STATE

Normal permissions, no declaration.

### `ca.jasette.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION`

Added by AndroidX. It is internal to the app and requires no declaration.

## 13. Foreground service permissions

The Console requires a declaration for `FOREGROUND_SERVICE_REMOTE_MESSAGING`
(`remoteMessaging` type of `PontService`):
[Play help](https://support.google.com/googleplay/android-developer/answer/13392821).

- **Type**: Remote messaging.
- **Use case** (list): « Relay text communication to another device ».
- **Description**:

> Jasette is a client for the user's messaging accounts. It runs as a linked
> device or web client of Google Messages, WhatsApp, Signal, Messenger,
> Instagram and X, or as a client of the user's own Jasette server, which
> relays the messages from those services. The foreground service keeps these
> connections open so incoming text messages are synced to this device and
> outgoing messages are sent, the same way a messaging web client stays
> connected. It starts when the user opens the app with at least one account
> connected. A permanent notification shows it, and the notification has a
> "Quit" button that stops it.

- **Impact if the system defers or interrupts the task**:

> If the service is deferred or stopped, the user stops receiving new messages
> and notifications until they reopen the app, and messages being sent may
> fail.

- **Video** (required, unlisted YouTube link or public Drive):
  20 to 40 s, filmed with the **fake server** (see `FICHE.md`). Show:
  Jasette opening; the connection (pairing in Client mode); the
  permanent notification; then, with the app closed, a message arriving with its
  notification and its sync. To make a message « arrive » during
  filming, send it from Jasette for desktop, connected to the same fake
  server.

If Play rejects `remoteMessaging` for this use case, the fallback is the
`specialUse` type, with a similar justification. It requires
`FOREGROUND_SERVICE_SPECIAL_USE`, a `<property
android:name="android.app.PROPERTY_SPECIAL_USE_FGS_SUBTYPE">` in the
manifest and a new review. Only do it after a rejection.
