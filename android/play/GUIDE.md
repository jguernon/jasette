# Publishing Jasette on Google Play: the step-by-step guide

For Jonathan. Everything to copy-paste is ready in this folder:

| File | Contents |
|---|---|
| `FICHE.md` + `metadata/android/<language>/` | title, descriptions, release notes, icon, banner, screenshot instructions |
| `FORMULAIRES.md` | answers for all the « App content » forms |
| `RISQUES.md` | the policies at stake and the recommendation (read it before step 3) |
| `serveur-fictif.sh` | server with made-up conversations, for the screenshots and the video |

The AAB: `.cache/paquets/jasette-<version>.aab` (outside git), built with
`android/compiler.sh --aab`. It is the **`play` variant** (Gradle flavor
`play`, task `bundlePlayRelease`): optional default SMS app, server-based
chat bridges and Play-managed updates. Complete the [SMS declaration](SMS.md)
before submission. It needs the upload key,
`signing/jasette-release.properties`. To try that variant as an APK:
`android/compiler.sh --play` (debug) or `--play --release`, output in `.cache/`;
`--installer` with `--play` refuses a real phone (same `ca.jasette`: it would
replace the full version and its data), use an emulator or a spare phone with
`--forcer`. The website APK (`--release`) is still the full `complet` variant.

---

## Step 0: before you start (10 min)

1. Read `RISQUES.md`. Option B (the `play` variant) is the one built:
   `compiler.sh --aab` makes it. Still missing before sending it to Google:
   the **demo mode** (`RISQUES.md`, point 4), so the reviewer can test without
   a server.
2. Have ready:
   - an official **ID** (driver's licence or passport) and a proof
     of address if asked;
   - a **credit card** (US$25, one time);
   - a **public contact email** for the listing (an address you are
     willing to make public);
   - an **Android phone** for device verification (the Play
     Console app);
   - for option A: an Instagram or Messenger **test account**, without
     two-factor authentication (`FORMULAIRES.md` § 4).

## Step 1: create the developer account (30 min, then a few days of waiting)

1. Go to <https://play.google.com/console/signup> with the Google account that
   will own the app. Use an account you keep for life, not a throwaway one.
2. Account type: **« Yourself »** (personal account). An
   organization account requires a D-U-N-S number, which you do not need to get
   for Jasette.
3. Fill in the developer profile. The **developer name** will be public:
   « Jonathan Guernon ». The website: `https://jonathanguernon.net`.
4. Pay the **US$25**.
5. **Identity verification**: send the ID. The legal name must
   match the one in the payments profile. Expect a few hours to
   a few days.
6. **Device verification**: install the **Google Play Console** app on
   your phone and sign in with the same account. The Console asks for it.
7. Also verify your contact **phone number** and **email**
   (codes sent by the Console).

> **For new personal accounts**, the rule is still in force
> in November 2026 ([Play help](https://support.google.com/googleplay/android-developer/answer/14151465)):
> before production, you need a **closed test with at least 12 testers
> opted in continuously for at least 14 days**. A tester who
> opts out then comes back restarts their 14-day count. Recruit your 12 to
> 15 testers right now (family, friends, readers, followers), each with a
> Google account and an **arm64** Android phone (almost every phone
> since 2017).

## Step 2: create the app (10 min)

Console › **Create app**:

- Name: **Jasette**
- Default language: **French (Canada) – fr-CA**
- App or game: **App**
- Free or paid: **Free**
- Check both declarations (program policies, US export
  laws).

## Step 3: Play App Signing (5 min)

Console › Test and release › **App integrity › App signing**.

For a new app, Play enables Play signing **automatically**,
with a key that **Google** generates. In 2026, it is a hybrid
« quantum » signature ([help](https://support.google.com/googleplay/android-developer/answer/9842756)).
Your key `signing/jasette-release.jks` (alias `jasette`) then becomes your
**upload key**: it signs what you upload, then Google re-signs
for the phones. Nothing else to do. The first AAB you upload
registers this upload key.

- **Decided (2026-12-03): keep the Google-generated key.** Never press « Change key ». Consequence: the
  phones that have the website APK (signed with your key) cannot move to
  the Play version without uninstalling. With option B, that is intended
  anyway (two distinct variants).
- Alternative: the **« Change key »** button, then « provide a copy of your
  signing key », **before** any open-testing or production release. Play
  would then sign with `jasette-release.jks`, and the website APK and the Play
  version would be interchangeable. Follow the displayed instructions (PEPK tool,
  which encrypts the key for Google). Google then recommends **generating a
  different upload key** (« your upload key and app signing key should be
  different »).

**Back up** `signing/jasette-release.jks` and
`signing/jasette-release.properties` off this computer (encrypted USB key +
password manager). If you lose the upload key, Google can
reset it (Console › Signing › request a reset). If you
choose your own signing key and lose it, you can no longer update
the app.

## Step 4: fill in « App content » (45 min)

Console › Monitor and improve › **Policy and programs › App
content**. Fill in each card with `FORMULAIRES.md`:

1. Privacy policy (§ 1). **First add** the
   « Au sens de Google Play » paragraph to `confidentialite.html` and publish the site.
2. App access (§ 4)
3. Ads: no (§ 3)
4. Content rating, IARC questionnaire (§ 5)
5. Target audience: 18 and over (§ 6)
6. News apps: no (§ 7)
7. Data safety (§ 2)
8. Government apps: no (§ 8)
9. Financial features: none (§ 9)
10. Health: no (§ 10)
11. Foreground service permissions (§ 13): first prepare the
    **video** (unlisted YouTube), filmed with `serveur-fictif.sh`.

## Step 5: the Play Store listing (30 min)

Console › Grow users › **Store presence › Main store
listing**:

1. Copy `metadata/android/fr-CA/title.txt`, `short_description.txt` and
   `full_description.txt`.
2. Upload `images/icon.png` (512 × 512) and `images/featureGraphic.png`
   (1024 × 500).
3. Phone screenshots: take them with the fake server (`FICHE.md`), at
   least 2 and ideally 4 to 8. 7-inch and 10-inch tablet: optional.
4. **Manage translations › Add › English (United States)**: same thing
   with `metadata/android/en-US/`.
5. **Store settings**: category
   **Communication**, contact email, website
   `https://jonathanguernon.net/jasette/` (table in `FICHE.md`).

## Step 6: internal testing, your own phone (15 min)

Console › Test and release › Testing › **Internal testing**:

1. **Testers**: create a list with your Gmail address. Copy the **opt-in
   link**.
2. **Create new release** → upload `.cache/paquets/jasette-<version>.aab`.
   Release name: `0.1.0`. Notes: paste `changelogs/1000.txt` (fr-CA and
   en-US).
3. Save → Review → **Start rollout to internal testing**.
4. On your phone, open the opt-in link, accept, then install
   Jasette **from the Play Store**. First uninstall the website APK: the
   signatures differ if you keep Google's key.
5. **Check client mode**: pair with your Jasette server, check that the
   conversations arrive, and that « Autonome » only shows the
   jasette.net/downloads link (the `play` variant embeds no bridge).

For later versions: bump `version` in `Cargo.toml` (the
versionCode follows by itself: 0.1.1 → 1001, 0.2.0 → 2000), then
`android/compiler.sh --aab`, and add `changelogs/<versionCode>.txt`.

## Step 7: closed testing, 12 testers for 14 days

Console › Testing › **Closed testing** › « Alpha » track (or create one):

1. Testers: an **email list** (12 minimum, aim for 15 to have some
   margin) or a **Google Group** (simpler: they join it themselves).
2. Countries: Canada (+ United States, France…).
3. Create a release → **reuse the AAB** from the internal track (« Add
   from library ») → **Send for review**. This is **Google's first real
   review**: expect a few days, sometimes more for a new
   account.
4. Once the review passes, send the **opt-in link** to the testers.
   Each must: open the link with their Google account, click « Become a
   tester », install from Play, and **not opt out** for
   14 days. Ask them to really use it: Google looks at activity
   during the test and asks questions about it at the next step.
5. Fix what they report; you can publish new versions during
   the test without resetting the counter.

## Step 8: apply for production access

After 14 days with at least 12 testers, the Console (Dashboard) enables
**« Apply for production »**. There is a questionnaire, to fill in
honestly:

- How you recruited the testers: family, friends, readers.
- What they tested: unified inbox, sending and receiving, search, themes,
  notifications.
- What you fixed thanks to them: write it down during the test.
- Why the app is ready, and who it targets: people who juggle
  several messaging apps and care about their privacy.

Answer in about 7 days.

## Step 9: production

Console › **Production** › Create new release → AAB from the library → countries
→ **staged rollout** (start at 20%) → Send for review. Once
the review passes, Jasette is public.

Then:
- replace « Bientôt sur Google Play » on the page with the official
  « Get it on Google Play » badge (badge usage rules:
  <https://play.google.com/intl/fr/badges/>);
- watch **Android vitals › Crashes and ANRs**;
- reply to reviews.

## If Google rejects it

The email cites the policy at issue. The most likely causes, and the
countermeasure for each:

| Rejection | What to do |
|---|---|
| Foreground service (video or use case) | Redo the video more clearly; otherwise the `specialUse` fallback (`FORMULAIRES.md` § 13) |
| App access impossible | Check the test account (2FA disabled); or demo mode |
| Inconsistent data safety | Align the policy (§ 1) and the form |
| Network abuse / third-party terms | Switch to option B (`RISQUES.md`); do not resubmit the same version |
| Impersonation / trademark | Remove the offending logo or name from the screenshots or the listing |

You can **appeal** once per decision (Console › Policy
inbox). **Never** create a second account to get around a rejection:
it is a cause for permanent termination of all your accounts.

## Outside Play, good to know

Google is rolling out **Android developer verification** in 2026-2027:
even APKs installed outside Play will have to come from a verified developer, on
certified devices. The Play Console account you create here also serves to
register `ca.jasette` for your website's APK. After signing up, look at
the « Android developer verification » section of the Console.
