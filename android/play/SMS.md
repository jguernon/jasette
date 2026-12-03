# Phone SMS and Google Play

> **Done (December 3, 2026): option 1.** The `play` flavor removes the four SMS
> permissions (`app/src/play/AndroidManifest.xml`) and `Depot.smsActif` stays
> false there. The website APK (`complet`) keeps the feature.

Notes for later (Google Play publication on hold since November 25, 2026).

## What was added

In standalone mode, Settings → Google Messages offers « Utiliser les SMS du
téléphone » (`PontSms.kt`): Jasette reads and sends the device's SMS and MMS,
without a Google account. The manifest therefore requests:

- `READ_SMS`, `SEND_SMS`, `RECEIVE_SMS`, `RECEIVE_MMS` (SMS group);
- `READ_CONTACTS` (already there, for names);
- `android.hardware.telephony` is declared optional.

## The problem with Google Play

Play's « Use of SMS or Call Log permission groups » policy
reserves these permissions for apps **chosen as the default SMS
handler** (or a few listed exceptions: backup, security, etc.).
Jasette does not declare itself a default SMS app (it would need an
`SMS_DELIVER` `SmsReceiver`, a `WAP_PUSH_DELIVER` `MmsReceiver`, a
`RESPOND_VIA_MESSAGE` service and a `SENDTO` activity, and to handle all of the
phone's SMS/MMS messaging itself). An AAB containing these permissions would
therefore be rejected at review, unless a declaration is accepted in the Play Console
(« Sensitive permissions » form), which is unlikely here.

It is not blocking today: the APK is distributed through the website
(jonathanguernon.net/jasette).

## Options the day Play resumes

1. **A Play variant without SMS** (the simplest): a `play` Gradle flavor
   whose manifest removes the four SMS permissions
   (`tools:node="remove"`), and `Depot.smsActif` always false (the button
   does not appear). The website APK keeps the feature.
2. **Become the default SMS app**: a lot of work (receiving, MMS,
   carrier notifications, quick replies), plus the Play declaration.
3. Remove the feature from all versions.

Recommendation: option 1. Then add a line in `RISQUES.md` and the
permission declaration form (`FORMULAIRES.md`).
