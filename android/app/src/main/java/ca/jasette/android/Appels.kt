package ca.jasette.android

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.widget.Toast

/**
 * The call buttons in a conversation's header.
 *
 * Google Messages (one-to-one conversation): the phone opens the dialer;
 * the camera starts Google Messages' video call, that is Google Meet
 * (formerly Duo, "tachyon" package) called directly on the number, like
 * Google Messages' camera button. Never a meet.google.com meeting.
 *
 * Messenger / Instagram: the conversation opens in the official app if
 * installed (otherwise the website); the call button is there.
 */
object Appels {
    private const val MEET = "com.google.android.apps.tachyon"
    private const val MEET_APPEL = "com.google.android.apps.tachyon.action.CALL"
    private const val MESSENGER = "com.facebook.orca"
    private const val INSTAGRAM = "com.instagram.android"

    fun telephone(activite: Activity, numero: String) {
        try {
            activite.startActivity(Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", numero, null)))
        } catch (_: ActivityNotFoundException) {
            Toast.makeText(activite, t("Aucune app de téléphone sur cet appareil"), Toast.LENGTH_LONG).show()
        }
    }

    /**
     * The direct video call through Google Meet. The action and package are those used by
     * Google's dialer (DuoConstants); Meet expects to be launched "for result".
     * The two extras request video (an unknown extra is simply ignored).
     */
    @Suppress("DEPRECATION")
    fun video(activite: Activity, numero: String) {
        val intent = Intent(MEET_APPEL, Uri.fromParts("tel", numero, null))
            .setPackage(MEET)
            .putExtra("com.google.android.apps.tachyon.extra.IS_AUDIO_ONLY", false)
            .putExtra("android.telecom.extra.START_CALL_WITH_VIDEO_STATE", 3) // VideoProfile.STATE_BIDIRECTIONAL
        try {
            activite.startActivityForResult(intent, 0)
        } catch (_: ActivityNotFoundException) {
            Toast.makeText(
                activite,
                t("L'appel vidéo passe par l'app Google Meet, qui n'est pas installée."),
                Toast.LENGTH_LONG,
            ).show()
        } catch (_: SecurityException) {
            Toast.makeText(activite, t("Google Meet refuse l'appel vidéo direct"), Toast.LENGTH_LONG).show()
        }
    }

    /** Opens a Messenger or Instagram conversation in the official app, otherwise the website. */
    fun ouvrirMeta(activite: Activity, conv: Conv) {
        val id = conv.id.removePrefix(conv.service.prefixe)
        val (url, paquet) = when (conv.service) {
            Service.INSTAGRAM -> "https://www.instagram.com/direct/t/$id/" to INSTAGRAM
            else -> (if (conv.e2ee) "https://www.messenger.com/e2ee/t/$id" else "https://www.messenger.com/t/$id") to MESSENGER
        }
        val vue = Intent(Intent.ACTION_VIEW, Uri.parse(url))
        try {
            activite.startActivity(Intent(vue).setPackage(paquet))
        } catch (_: ActivityNotFoundException) {
            try {
                activite.startActivity(vue)
            } catch (_: ActivityNotFoundException) {
                Toast.makeText(activite, "${t("Aucun navigateur pour ouvrir")} $url", Toast.LENGTH_LONG).show()
            }
        }
    }
}
