# Rejection risks on Google Play, and recommendation

> **Update, December 3, 2026: option B is implemented.** The `play` Gradle
> flavor exists (see « The `play` variant » below): no embedded bridge, no SMS
> permission, no `REQUEST_INSTALL_PACKAGES`, client mode only. `compiler.sh
> --aab` builds it (about 11.5 MB instead of 57 MB). Still to do: the demo mode
> (point 4).

Status as of November 25, 2026. I am not a lawyer. What follows reads
Google Play's public policies and the services' terms. Nobody
can predict a review decision with certainty.

## What Jasette does, as seen by Google

The full Android app (the built AAB, `ca.jasette` 0.1.0, versionCode 1000):

- embeds five Go executables (`libjasette-pont/meta/wa/signal/x.so`), launched
  from `nativeLibraryDir`;
- connects as an **unofficial web client or « linked device »** to Messenger,
  Instagram, WhatsApp, Signal and X (mautrix libraries: the same base as
  Beeper), and to Google Messages through the user's Jasette server;
- retrieves session cookies after a login in a WebView;
- runs as a `remoteMessaging` foreground service;
- shows the services' logos in the app (`res/drawable-nodpi/service_*.png`).

## The policies at stake

### 1. Device and network abuse: risk no. 1

[Device and Network Abuse](https://support.google.com/googleplay/android-developer/answer/16559646):

> « We don't allow apps that interfere with, disrupt, damage, or access in an
> unauthorized manner […] application programming interfaces (APIs), or
> services »
> Example of a violation: « Apps that access or use a service or API in a
> manner that violates its terms of service. »

Yet the terms of the targeted services forbid what Jasette does, more or
less clearly:

| Service | Clause | Risk |
|---|---|---|
| **WhatsApp** | [Terms](https://www.whatsapp.com/legal/terms-of-service): forbids accessing the service « through automated or other means » that are not authorized and offering software that « function[s] substantially the same as our Services » in an unauthorized way. Meta regularly bans accounts that go through modified clients. | **High**, for the app and for users (number ban) |
| **Messenger / Instagram** | Meta's terms: no automated access without permission. Meta files intellectual property complaints with app stores. | **High** |
| **X** | X's terms forbid accessing the service other than through its published interfaces. X is known for its lawsuits. | **Medium to high** |
| **Signal** | [Terms](https://signal.org/legal/): « You must not […] access, use, modify […] our Services in unauthorized manners ». Signal has already publicly opposed third-party clients that use its servers (LibreSignal, 2016). | **Medium** |
| **Google Messages** | Unofficial « Messages for Web » protocol. Here, it is **Google itself** that reviews the app. On Android, it already goes through the Jasette server. | **Medium** |

In practice, Play's review mostly checks the listing, the permissions, the
declarations and the visible behavior. It rarely analyzes protocols.
The danger comes mostly **after** publication: a complaint from Meta or X
leads to the app's removal and a **strike** on the account.
Several strikes can get the **developer account terminated**, along with
all associated accounts and all apps, including your future games.

**Favorable precedent**: Beeper (Automattic) is on Google Play, in the
Communication category, with « on-device » connections to WhatsApp, Signal,
Messenger, Instagram, X and Google Messages, on the same mautrix base
([Beeper FAQ](https://beeper.com/faq), [Android announcement](https://blog.beeper.com/2024/04/09/beeper-is-now-available/)).
So the concept passes review. But Beeper is a company with
lawyers, and nothing says it has no agreement. Beeper Mini (iMessage),
for its part, left the Play Store
([Android Central](https://androidcentral.com/apps-software/beeper-mini-removed-from-the-play-store)).

### 2. Impersonation and intellectual property

[Impersonation](https://support.google.com/googleplay/android-developer/answer/9888374),
[Intellectual Property](https://support.google.com/googleplay/android-developer/answer/9888072),
[Metadata](https://support.google.com/googleplay/android-developer/answer/9898842):

- Forbidden: suggesting a link with a brand (« Don't imply that your app is
  related to or authorized by someone that it isn't »), copying a logo, putting
  third-party names in the title or the icon.
- **Already done**: title, icon and banner without any third-party
  brand; the description names the services as compatibility, with an explicit
  « not affiliated » notice.
- **To watch**: the **services' logos in the app** (service
  badges, login screens) and therefore **in the screenshots**. Nominative
  use (« this is your WhatsApp conversation ») is defensible, but it is
  what triggers a trademark complaint. Simple measure: in the screenshots,
  prefer views where the badges are small. For the `play` variant,
  consider neutral badges (initial and color).

### 3. Embedded or downloaded executable code: low

The same policy forbids **downloading** executable code (« an app may
not download executable code (such as dex, JAR, .so files) from a source other
than Google Play »). Jasette's bridges are **in the AAB**, signed and
reviewed with it, and Jasette downloads no code. Launching them from
`nativeLibraryDir` is exactly what Android allows (W^X). Termux and
others do the same. **Low risk**, provided no update of the bridges
outside Play is ever added.

### 4. `remoteMessaging` foreground service: medium

Mandatory declaration, with a video ([help](https://support.google.com/googleplay/android-developer/answer/13392821)).
The official use case is « relaying text messages to another
device ». Jasette is the **other device**, the web client or linked device:
that is defensible, and even clearer in Client mode (the server relays).
The answers are ready in `FORMULAIRES.md` § 13, with the
`specialUse` fallback. A first rejection here is common and can be fixed.

### 5. Access for review: medium

Without a working test account, Play rejects with « unable to access
the app ». The countermeasure: a secondary Instagram or Messenger account, without two-factor
authentication (`FORMULAIRES.md` § 4), or better, a **demo mode** (see
below).

### 6. Privacy consistency: low, but to be fixed

The page says « no collection », but the Data safety form must
declare a « collection » in Google's sense. The paragraph to add is ready
in `FORMULAIRES.md` § 1.

### 7. Technical requirements: compliant

- `targetSdk 36`: the minimum required since August 31, 2026 for
  new apps and updates
  ([target API requirements](https://developer.android.com/google/play/requirements/target-sdk)).
- AAB signed with the upload key. `bundletool validate` passes.
- 16 KB memory pages: the Go `.so` files are aligned on 0x4000 (checked with
  `readelf`), and BundleConfig says `PAGE_ALIGNMENT_16K`.
- `extractNativeLibs="true"` in the merged manifest, and `.so` files compressed
  in the APKs that Play generates (checked with `bundletool build-apks`, arm64
  device and universal APK). Android therefore extracts them into `nativeLibraryDir` at
  install from Play, as for the website APK.
- No « high-risk » permission (SMS, call log, accessibility,
  all files). Contacts have no dedicated form.

---

## Honest recommendation

### Option A: publish the full app

- **For**: it is the real app; Beeper shows the concept passes review;
  nothing to develop.
- **Against**: the app itself violates the terms of WhatsApp, Meta and X,
  hence the written example of the « Device and Network Abuse » policy. A single
  complaint is enough for a removal and a strike, on a **personal account**
  that you may want to use for your games. If you choose A, remove at
  least **WhatsApp** from the Play version: it is the most aggressive service and
  the one that exposes users the most (bans).

### Option B, recommended: a `play` variant, « Jasette server client » with demo mode

The Play app talks only **to the user's Jasette server**, a machine that
belongs to them. The bridges run on that server, outside the app.

- The « accesses a service in violation of its terms » clause no longer targets
  the app itself. The main risk drops from « high » to « low » or
  « medium » (the listing still describes what the server is for).
- No more embedded executables: the AAB goes from about 57 MB to about 11.5 MB
  (measured, December 3, 2026).
- The foreground service matches the `remoteMessaging` case word for word.
- The full app (Standalone) stays on your website and on GitHub (signed APK, and
  Obtainium or F-Droid later).
- **Frank drawback**: on Play, only those who install a server
  can use it. The Play listing mostly becomes a showcase and a gateway
  to the full version.

With B, **start with the closed testing track** (mandatory anyway,
see `GUIDE.md`): the review already happens at that point, without public
exposure.

### The `play` variant, in detail (implemented December 3, 2026, except the demo mode)

What exists now (one `main`, so the Play version gets everything else that is
developed, automatically):

- `app/build.gradle.kts`: flavors `complet` and `play` (dimension
  `distribution`), `BuildConfig.PONTS` and `BuildConfig.MISE_A_JOUR_SITE`
  (true / false). The Go bridges (`../.cache/android-jni`) are a `complet`
  jniLibs folder, and the `ponts` task only hangs on the `preComplet*Build`
  tasks: building `play` never compiles Go.
- `app/src/play/AndroidManifest.xml` removes (`tools:node="remove"`)
  `READ_SMS`, `SEND_SMS`, `RECEIVE_SMS`, `RECEIVE_MMS`,
  `REQUEST_INSTALL_PACKAGES` and the `MiseAJourRecepteur` receiver. The merged
  manifests differ by exactly these six entries.
- `Depot.kt`: every local bridge, Google and Meta included, goes through
  `embarque()`; with `PONTS` false (`Depot.autonomePossible`), nothing starts
  without a server, `modeSms` stays false, and the welcome screen stays until
  a server is paired (a Play user somehow in standalone mode lands back on the
  choice).
- Interface: « Autonome » (welcome) and « Sur cet appareil » (Settings ›
  Serveur Jasette) stay visible, but only show « Pour utiliser le mode
  autonome, sans serveur, vous devez télécharger la version disponible sur
  jasette.net/downloads », with a tappable capsule that opens
  https://jasette.net/downloads/ in the browser (`ui/Autonome.kt`).
- `MiseAJour.kt`: in `play`, no `version.json` check, no APK download; About
  says the updates come through the app store.
- `compiler.sh`: `--aab` → `bundlePlayRelease`; `--release` and the default
  stay `complet` (same file names); `--play` (with or without `--release`)
  builds the play APK into `.cache/`.
- Test: `app/src/testPlay/…/VariantePlayTest.kt` (flags, and screenshots of
  the welcome screen with `JASETTE_CAPTURES`).

The original plan, for reference:

1. **`app/build.gradle.kts`**

   ```kotlin
   flavorDimensions += "distribution"
   productFlavors {
       create("complet") { dimension = "distribution" }   // website, GitHub
       create("play") {
           dimension = "distribution"
           buildConfigField("boolean", "PONTS", "false")
       }
   }
   // jniLibs for « complet » only (instead of main):
   sourceSets["complet"].jniLibs.directories.add(rootProject.file("../.cache/android-jni").path)
   ```

   It also needs `buildConfigField("boolean", "PONTS", "true")` for
   `complet`, `buildFeatures { buildConfig = true }`, and hooking the
   `ponts` task onto `preCompleteBuild` rather than `preBuild`.
   `compiler.sh --aab` would build `bundlePlayRelease`, and `--release`
   would build `assembleCompletRelease`.

2. **`Depot.kt`**: today, Google and Meta start without checking
   `embarque()`. **All** services must go through `embarque()`.
   If `BuildConfig.PONTS` is false, Standalone mode does not exist:
   startup goes straight to Client pairing.
3. **Interface (`ui/`, to do once the other agent is done)**: the
   « Comment utiliser Jasette ici ? » screen hides « Autonome » and adds
   « Essayer la démo ».
4. **Demo mode** (about a day): a `PontDemo` that replays in Kotlin the
   made-up conversations of `.cache/captures/faux-pont.py` (same
   JSON events, avatars in `assets/`). It serves three purposes: the reviewer
   tests without an account or server, the Play screenshots become easy, and a
   curious person can try the app before installing a server.
5. **Listing**: remove the « Autonome » bullet, put « Client » first, and
   add « A Jasette server is required (free, Linux): see the website » at the
   start of the description.
6. **Identifier**: keep `ca.jasette` for Play. The website's full APK, signed
   with the same key (if you choose « your own key » in Play App Signing, see
   `GUIDE.md`), can then be installed over it. But Play will then replace
   the full version with the Play version on every automatic update.
   To avoid that, give the `complet` flavor an `applicationIdSuffix = ".complet"`
   (two distinct apps). That is the clearest choice if both versions
   coexist. **Decision (December 2026): same `ca.jasette` for both**; the
   website APK stays the way to get standalone mode.

### In short

- **The safest**: B, closed track first.
- **The most useful, but risky**: A without WhatsApp.
- **To avoid**: A with all six services on your only personal account.
