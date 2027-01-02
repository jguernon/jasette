# Android default SMS app

Both distributions expose the Android SMS role. Choose **Set Jasette as default SMS app**
on the welcome screen or in **Settings → Accounts**. Android owns the choice.
**Change SMS app** opens Android settings. The choice applies to this Android
profile only.

## Scope

- Phone SMS works without a Jasette server. When paired, local SMS takes the
  Google Messages slot on this device. Other routes stay connected. Changing
  the default app releases that slot without unpairing the server.
- Jasette receives and sends individual SMS, accepts SMS links as drafts and
  handles Android's protected quick replies. It stores sends in Android's
  outbox and updates their status after the multipart callbacks.
- Incoming MMS require a tap on the download notification or on the pending
  MMS button under Accounts. The carrier may require mobile data. Outgoing
  MMS, group sends and RCS are unsupported.
- Deletion requires confirmation and affects the shared phone provider. Drafts,
  locked messages, pending sends and later arrivals are excluded. Other apps
  can maintain private copies. Recipients keep their messages.
- The website APK also retains its optional standalone access without the role.
  Only the role holder can edit the shared message store.

## Play submission checklist

The Play app requests SMS access only after Android confirms the role. The
merged manifest contains READ_SMS, SEND_SMS, RECEIVE_SMS, RECEIVE_MMS and
RECEIVE_WAP_PUSH. Complete the Play Console permissions declaration for
**Default SMS handler** before publishing. Review the store listing, privacy
policy, Data safety answers and the applicable
[Google Play policy](https://support.google.com/googleplay/android-developer/answer/10208820).
Google reviews eligibility independently.

Test granting and declining the role, revocation, cold start, SMS delivery and
outbox status, SENDTO, call replies, MMS downloads with a carrier SIM, and
deletion on a test handset. Include the Android role picker and message flow
in the review instructions. Never use customer conversations as test data.
