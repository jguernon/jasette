package ca.jasette.android

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.SoundPool
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue

/**
 * Conversation sounds, like Messenger (`sons_conversation` mark,
 * serveur/PROTOCOLE.md §5.5): a set (Bulle, Bois, Verre) for sending and
 * receiving, plus "écrit" (the "…") and the quick emoji, shared by the sets.
 * The mp3s are in res/raw (copies of assets/sons, normalized: `GAIN_RAW`).
 *
 * Only in the open, visible conversation, with the app in the foreground,
 * and never if the ringer is off (silent or vibrate). SoundPool, as
 * "assistance sonification" (the UI sounds volume).
 */
object Sons {
    enum class Son { ENVOYE, RECU, ECRIT, EMOJI }

    /** The sets, in Settings order: (id, name). */
    val JEUX = listOf("bulle" to "Bulle", "bois" to "Bois", "verre" to "Verre", "aucun" to "Aucun son")

    /** The volume at the 100% step (the one before the slider), relative to the mp3s in assets/sons. */
    private const val VOLUME = 0.5f

    /**
     * The volume slider steps (Settings > Sounds), in %: 100 keeps the
     * previous volume, up to 200 to go louder, 0 mutes the sounds (the set stays).
     * As on desktop (src/sons.rs).
     */
    val CRANS_VOLUME = listOf(0, 25, 50, 75, 100, 125, 150, 175, 200)

    /** The volume chosen on this device (local preferences, never synced). */
    var volume by mutableIntStateOf(100)
        private set
    private var prefs: android.content.SharedPreferences? = null

    /**
     * SoundPool doesn't go above 1: the res/raw copies are therefore
     * normalized (peak toward -1.5 dBFS) and played lower by as much, in dB
     * (measured: RMS peak difference with assets/sons). Capping at 1 thus keeps
     * the peak under -1.5 dBFS: the limiter.
     */
    private val GAIN_RAW = mapOf(
        R.raw.ecrit to 4.62f, R.raw.emoji to 27.1f,
        R.raw.envoye_bois to 20.96f, R.raw.recu_bois to 17.15f,
        R.raw.envoye_bulle to 17.18f, R.raw.recu_bulle to 19.25f,
        R.raw.envoye_verre to 19.65f, R.raw.recu_verre to 20.25f,
    )

    /** The nearest step for a volume (a value from elsewhere). */
    fun cran(v: Int): Int = CRANS_VOLUME.indices.minByOrNull { kotlin.math.abs(CRANS_VOLUME[it] - v) } ?: 4

    /** A step's gain, on a squared curve (25% ≈ -24 dB, 200% ≈ +12 dB). */
    fun gain(v: Int): Float {
        val r = v.coerceIn(0, 200) / 100f
        return VOLUME * r * r
    }

    /** The SoundPool volume of a res/raw file at volume [v], capped at 1. */
    private fun volumePool(r: Int, v: Int): Float =
        (gain(v) * Math.pow(10.0, -(GAIN_RAW[r] ?: 0f) / 20.0).toFloat()).coerceAtMost(1f)

    /** Settings > Sounds: set a step (saved right away). */
    fun choisirVolume(v: Int) {
        if (v == volume) return
        volume = v
        prefs?.edit()?.putInt("volume_sons", v)?.apply()
    }
    /** At most one receive sound per 400 ms. */
    private const val ECART_RECU_MS = 400L
    /** The "…" only sound again if they had disappeared for at least 3 s. */
    private const val ECART_ECRIT_MS = 3_000L
    /** An older message is not "new" (sync, catch-up). */
    private const val RECU_RECENT_MS = 120_000L

    private var pool: SoundPool? = null
    private var audio: AudioManager? = null
    /** The file (res/raw) → the SoundPool id. */
    private val charges = HashMap<Int, Int>()
    private var dernierRecu = 0L
    private val ecritParti = HashMap<String, Long>()

    fun init(ctx: Context) {
        if (pool != null) return
        val app = ctx.applicationContext
        prefs = app.getSharedPreferences("sons", Context.MODE_PRIVATE).also {
            volume = CRANS_VOLUME[cran(it.getInt("volume_sons", 100))]
        }
        audio = app.getSystemService(Context.AUDIO_SERVICE) as? AudioManager
        val p = SoundPool.Builder().setMaxStreams(3).setAudioAttributes(
            AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_ASSISTANCE_SONIFICATION)
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                .build(),
        ).build()
        for (r in listOf(
            R.raw.envoye_bulle, R.raw.recu_bulle, R.raw.envoye_bois, R.raw.recu_bois,
            R.raw.envoye_verre, R.raw.recu_verre, R.raw.ecrit, R.raw.emoji,
        )) {
            charges[r] = p.load(app, r, 1)
        }
        pool = p
    }

    private fun fichier(jeu: String, son: Son): Int? = when {
        jeu == "aucun" -> null
        son == Son.ECRIT -> R.raw.ecrit
        son == Son.EMOJI -> R.raw.emoji
        jeu == "bois" -> if (son == Son.ENVOYE) R.raw.envoye_bois else R.raw.recu_bois
        jeu == "verre" -> if (son == Son.ENVOYE) R.raw.envoye_verre else R.raw.recu_verre
        else -> if (son == Son.ENVOYE) R.raw.envoye_bulle else R.raw.recu_bulle
    }

    /** Plays a sound of [jeu] at the chosen volume, if the ringer isn't off. */
    fun jouer(jeu: String, son: Son) {
        val r = fichier(jeu, son) ?: return
        if (volume <= 0 || audio?.ringerMode != AudioManager.RINGER_MODE_NORMAL) return
        val id = charges[r] ?: return
        val v = volumePool(r, volume)
        pool?.play(id, v, v, 1, 0, 1f)
    }

    /** Is the conversation open and visible (app in the foreground)? */
    private fun ici(conv: String) = Depot.visible && Depot.ouverte == conv && Marques.sonsConversation != "aucun" && volume > 0

    /** My message goes out (local bubble); [emoji]: the quick emoji. */
    fun envoi(conv: String, emoji: Boolean) {
        if (ici(conv)) jouer(Marques.sonsConversation, if (emoji) Son.EMOJI else Son.ENVOYE)
    }

    /** A new received message (not history, nor a reaction), at time [temps] (ms). */
    fun recu(conv: String, temps: Long) {
        if (!ici(conv) || temps < System.currentTimeMillis() - RECU_RECENT_MS) return
        val t = SystemClock.elapsedRealtime()
        if (t - dernierRecu < ECART_RECU_MS) return
        dernierRecu = t
        jouer(Marques.sonsConversation, Son.RECU)
    }

    /** The "…" appear. */
    fun ecrit(conv: String) {
        val parti = ecritParti[conv]
        if (parti != null && SystemClock.elapsedRealtime() - parti < ECART_ECRIT_MS) return
        if (ici(conv)) jouer(Marques.sonsConversation, Son.ECRIT)
    }

    private var derniereFrappe = 0L

    /**
     * Claude writes a draft (« Répondre avec le contexte »): the typing sound
     * as the text arrives, at most every 420 ms (the sound lasts 0.36 s).
     */
    fun redaction(conv: String) {
        val t = SystemClock.elapsedRealtime()
        if (t - derniereFrappe < 420) return
        derniereFrappe = t
        if (ici(conv)) jouer(Marques.sonsConversation, Son.ECRIT)
    }

    /** The "…" just disappeared. */
    fun ecritParti(conv: String) {
        val t = SystemClock.elapsedRealtime()
        ecritParti.entries.removeAll { t - it.value >= ECART_ECRIT_MS }
        ecritParti[conv] = t
    }

    /** Settings > Sounds: a set's preview, the send then the receive 0.5 s later. */
    fun apercu(jeu: String) {
        if (jeu == "aucun") return
        jouer(jeu, Son.ENVOYE)
        android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({ jouer(jeu, Son.RECU) }, 500)
    }
}
