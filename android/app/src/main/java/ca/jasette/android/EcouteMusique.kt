package ca.jasette.android

import android.content.ComponentName
import android.media.MediaMetadata
import android.media.session.MediaController
import android.media.session.MediaSessionManager
import android.media.session.PlaybackState
import android.os.Handler
import android.os.Looper
import android.service.notification.NotificationListenerService
import android.util.Log

/**
 * The notification listener: Android only gives other apps' media
 * sessions (MediaSessionManager.getActiveSessions) to a listener to which
 * the user has granted notification access. We read **no**
 * notification there: only Spotify's session (title, artist, playback),
 * passed to [Musique] (« Partager ce que j'écoute », PROTOCOLE.md §5.12).
 */
class EcouteMusique : NotificationListenerService() {
    private val principal = Handler(Looper.getMainLooper())
    private var gestionnaire: MediaSessionManager? = null
    private var controleur: MediaController? = null

    private val rappel = object : MediaController.Callback() {
        override fun onPlaybackStateChanged(state: PlaybackState?) = lire()
        override fun onMetadataChanged(metadata: MediaMetadata?) = lire()
        override fun onSessionDestroyed() {
            controleur?.unregisterCallback(this)
            controleur = null
            lire()
        }
    }

    private val sessionsChangees = MediaSessionManager.OnActiveSessionsChangedListener { suivre(it) }

    /** One step per minute: anti-burst and clearing after 20 minutes without playback. */
    private val minute = object : Runnable {
        override fun run() {
            Musique.pas()
            principal.postDelayed(this, 60_000L)
        }
    }

    override fun onListenerConnected() {
        Musique.branche = true
        val g = getSystemService(MediaSessionManager::class.java)
        gestionnaire = g
        try {
            val cn = ComponentName(this, EcouteMusique::class.java)
            g?.addOnActiveSessionsChangedListener(sessionsChangees, cn, principal)
            suivre(g?.getActiveSessions(cn))
        } catch (e: SecurityException) {
            Log.w("jasette", "sessions multimédia refusées : ${e.message}")
        }
        principal.removeCallbacks(minute)
        principal.postDelayed(minute, 60_000L)
    }

    override fun onListenerDisconnected() {
        Musique.branche = false
        principal.removeCallbacks(minute)
        runCatching { gestionnaire?.removeOnActiveSessionsChangedListener(sessionsChangees) }
        controleur?.unregisterCallback(rappel)
        controleur = null
        Musique.lu(null)
    }

    /** Spotify's session among the active sessions (only one tracked). */
    private fun suivre(sessions: List<MediaController>?) {
        val s = sessions?.firstOrNull { it.packageName == Musique.SPOTIFY }
        if (s?.sessionToken != controleur?.sessionToken) {
            controleur?.unregisterCallback(rappel)
            controleur = s
            s?.registerCallback(rappel, principal)
        }
        lire()
    }

    private fun lire() {
        val c = controleur
        val joue = c?.playbackState?.state == PlaybackState.STATE_PLAYING
        val m = c?.metadata
        Musique.lu(
            if (!joue || m == null) null else ecouteSpotify(
                m.getString(MediaMetadata.METADATA_KEY_TITLE),
                m.getString(MediaMetadata.METADATA_KEY_ARTIST) ?: m.getString(MediaMetadata.METADATA_KEY_ALBUM_ARTIST),
                m.getString(MediaMetadata.METADATA_KEY_ALBUM),
                m.getString(MediaMetadata.METADATA_KEY_MEDIA_ID),
            ),
        )
    }
}
