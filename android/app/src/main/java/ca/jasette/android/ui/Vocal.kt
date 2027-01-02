package ca.jasette.android.ui

import android.media.AudioAttributes
import android.media.MediaCodec
import android.media.MediaExtractor
import android.media.MediaFormat
import android.media.MediaPlayer
import android.os.Handler
import android.os.Looper
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Piece
import ca.jasette.android.t
import kotlinx.coroutines.delay
import java.io.File
import java.nio.ByteOrder
import kotlin.math.pow
import kotlin.math.sqrt

/** Number of bars in a voice message's waveform (as on the desktop). */
private const val BARRES = 34

/** A voice message's waveform (bars from 0.08 to 1) and its length in seconds (0 if unknown). */
class Onde(val barres: FloatArray, val duree: Float)

/**
 * Voice messages, played in the thread: one at a time, with pause and resume.
 * `.ogg` (Opus, Vorbis), `.m4a`, `.mp3`, `.amr`, `.wav`: whatever Android's own
 * decoders read. Nothing leaves the phone: the file is the one the bridge
 * already downloaded.
 */
object Vocal {
    /** The waveforms already computed, by attachment. */
    val ondes = mutableStateMapOf<String, Onde>()

    /** The attachment playing now, and where it is (seconds). */
    var enCours by mutableStateOf<String?>(null)
        private set
    var position by mutableFloatStateOf(0f)
        private set

    /** Where each paused voice message stopped. */
    val pauses = mutableStateMapOf<String, Float>()

    /** Tapped before its file had arrived: played as soon as it is there. */
    var attente by mutableStateOf<String?>(null)

    /** Could not be read (unknown format, damaged file). */
    val illisibles = mutableStateMapOf<String, Boolean>()

    private var lecteur: MediaPlayer? = null
    private val calculs = HashSet<String>()
    private val principal = Handler(Looper.getMainLooper())

    /** Play, or pause if it is the one playing. */
    fun basculer(id: String, chemin: String) {
        if (enCours == id) {
            pauses[id] = position
            arreter()
            return
        }
        arreter()
        illisibles.remove(id)
        val duree = ondes[id]?.duree ?: 0f
        var depuis = pauses.remove(id) ?: 0f
        if (duree > 0f && depuis >= duree - 0.05f) depuis = 0f
        val l = MediaPlayer()
        try {
            l.setAudioAttributes(
                AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build(),
            )
            l.setDataSource(chemin)
            l.setOnPreparedListener {
                if (lecteur !== it) return@setOnPreparedListener
                if (depuis > 0f) it.seekTo((depuis * 1000).toInt())
                it.start()
            }
            l.setOnCompletionListener {
                if (lecteur === it) arreter()
            }
            l.setOnErrorListener { it, _, _ ->
                if (lecteur === it) {
                    illisibles[id] = true
                    arreter()
                }
                true
            }
            lecteur = l
            enCours = id
            position = depuis
            l.prepareAsync()
        } catch (_: Exception) {
            l.release()
            lecteur = null
            enCours = null
            illisibles[id] = true
        }
    }

    /** Stops whatever plays (the position is not kept: see [basculer] for a pause). */
    fun arreter() {
        lecteur?.let {
            try {
                it.release()
            } catch (_: Exception) {
            }
        }
        lecteur = null
        enCours = null
        position = 0f
    }

    /** Called while a voice message plays: where the player is. */
    fun suivre() {
        val l = lecteur ?: return
        try {
            if (l.isPlaying) position = l.currentPosition / 1000f
        } catch (_: Exception) {
        }
    }

    /** Computes the waveform of [chemin] once, off the main thread. */
    fun demanderOnde(id: String, chemin: String) {
        if (ondes.containsKey(id) || !calculs.add(id)) return
        Thread({
            val o = calculerOnde(chemin)
            principal.post {
                // Kept even when unreadable (flat bars): never computed twice.
                ondes[id] = o ?: Onde(FloatArray(BARRES) { 0.15f }, 0f)
            }
        }, "onde").start()
    }
}

/**
 * A voice message being recorded (the microphone of the send bar): one at a
 * time, into the app's cache (`capture/`, served by the FileProvider like a
 * photo just taken). Ogg/Opus, what the other apps and the desktop send; on
 * Android 9 and older, which can't write it, AAC in an `.m4a`.
 */
object Enregistrement {
    private var enregistreur: android.media.MediaRecorder? = null
    private var fichier: File? = null

    /** Starts recording; false if the microphone can't be opened. */
    fun commencer(ctx: android.content.Context): Boolean {
        annuler()
        val ogg = android.os.Build.VERSION.SDK_INT >= 29
        val dossier = File(ctx.cacheDir, "capture").apply { mkdirs() }
        val date = java.text.SimpleDateFormat("yyyyMMdd-HHmmss", java.util.Locale.US).format(java.util.Date())
        val f = File(dossier, "vocal-$date.${if (ogg) "ogg" else "m4a"}")
        @Suppress("DEPRECATION")
        val e = if (android.os.Build.VERSION.SDK_INT >= 31) android.media.MediaRecorder(ctx) else android.media.MediaRecorder()
        return try {
            e.setAudioSource(android.media.MediaRecorder.AudioSource.MIC)
            if (ogg) {
                e.setOutputFormat(android.media.MediaRecorder.OutputFormat.OGG)
                e.setAudioEncoder(android.media.MediaRecorder.AudioEncoder.OPUS)
                e.setAudioSamplingRate(48_000)
                e.setAudioEncodingBitRate(32_000)
            } else {
                e.setOutputFormat(android.media.MediaRecorder.OutputFormat.MPEG_4)
                e.setAudioEncoder(android.media.MediaRecorder.AudioEncoder.AAC)
                e.setAudioSamplingRate(44_100)
                e.setAudioEncodingBitRate(64_000)
            }
            e.setAudioChannels(1)
            e.setOutputFile(f.path)
            e.prepare()
            e.start()
            enregistreur = e
            fichier = f
            true
        } catch (_: Exception) {
            e.release()
            f.delete()
            false
        }
    }

    /** Stops and gives the file to send; null if nothing usable was recorded (too short). */
    fun terminer(): File? {
        val e = enregistreur ?: return null
        val f = fichier
        enregistreur = null
        fichier = null
        val bon = try {
            e.stop()
            true
        } catch (_: Exception) {
            false
        }
        e.release()
        if (!bon || f == null || f.length() == 0L) {
            f?.delete()
            return null
        }
        return f
    }

    /** Stops and throws the recording away. */
    fun annuler() {
        terminer()?.delete()
    }
}

/**
 * The waveform and length of a sound file: decoded with Android's codecs
 * (MediaExtractor + MediaCodec, 16-bit PCM), one energy value every 50 ms,
 * then gathered into [BARRES] bars normalised like the desktop's. Null if
 * the file can't be decoded. At most 15 minutes are read.
 */
internal fun calculerOnde(chemin: String): Onde? {
    val ex = MediaExtractor()
    var codec: MediaCodec? = null
    try {
        ex.setDataSource(chemin)
        val piste = (0 until ex.trackCount).firstOrNull {
            ex.getTrackFormat(it).getString(MediaFormat.KEY_MIME)?.startsWith("audio/") == true
        } ?: return null
        val format = ex.getTrackFormat(piste)
        ex.selectTrack(piste)
        var taux = format.getInteger(MediaFormat.KEY_SAMPLE_RATE)
        var canaux = format.getInteger(MediaFormat.KEY_CHANNEL_COUNT)
        codec = MediaCodec.createDecoderByType(format.getString(MediaFormat.KEY_MIME)!!)
        codec.configure(format, null, null, 0)
        codec.start()
        val info = MediaCodec.BufferInfo()
        val energies = ArrayList<Float>()
        var somme = 0.0
        var n = 0
        var total = 0L
        var finEntree = false
        var tours = 0
        while (tours++ < 2_000_000 && energies.size < 15 * 60 * 20) {
            if (!finEntree) {
                val i = codec.dequeueInputBuffer(10_000)
                if (i >= 0) {
                    val lu = ex.readSampleData(codec.getInputBuffer(i)!!, 0)
                    if (lu < 0) {
                        codec.queueInputBuffer(i, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                        finEntree = true
                    } else {
                        codec.queueInputBuffer(i, 0, lu, ex.sampleTime, 0)
                        ex.advance()
                    }
                }
            }
            val o = codec.dequeueOutputBuffer(info, 10_000)
            if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                val f = codec.outputFormat
                taux = f.getInteger(MediaFormat.KEY_SAMPLE_RATE)
                canaux = f.getInteger(MediaFormat.KEY_CHANNEL_COUNT)
            } else if (o >= 0) {
                val parBloc = (taux * canaux / 20).coerceAtLeast(1)
                val tampon = codec.getOutputBuffer(o)!!
                tampon.position(info.offset).limit(info.offset + info.size)
                val ech = tampon.order(ByteOrder.LITTLE_ENDIAN).asShortBuffer()
                while (ech.hasRemaining()) {
                    val v = ech.get() / 32768.0
                    somme += v * v
                    n++
                    total++
                    if (n >= parBloc) {
                        energies.add(sqrt(somme / n).toFloat())
                        somme = 0.0
                        n = 0
                    }
                }
                codec.releaseOutputBuffer(o, false)
                if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) break
            }
        }
        if (n > 0) energies.add(sqrt(somme / n).toFloat())
        if (energies.isEmpty()) return null
        return Onde(barresDe(energies), total.toFloat() / (taux * canaux).coerceAtLeast(1))
    } catch (_: Exception) {
        return null
    } finally {
        try {
            codec?.stop()
        } catch (_: Exception) {
        }
        codec?.release()
        ex.release()
    }
}

/** [BARRES] bars from the energy values: mean per slice, then the loudest at 1 (power 0.7, 0.08 at least). */
internal fun barresDe(energies: List<Float>): FloatArray {
    val par = ((energies.size + BARRES - 1) / BARRES).coerceAtLeast(1)
    val brut = energies.chunked(par).map { ch -> sqrt(ch.sumOf { (it * it).toDouble() } / ch.size).toFloat() }
    val max = maxOf(brut.maxOrNull() ?: 0f, 0.0001f)
    return FloatArray(BARRES) { i -> brut.getOrNull(i)?.let { (it / max).pow(0.7f).coerceAtLeast(0.08f) } ?: 0.08f }
}

/** « 0:15 ». */
internal fun dureeVocale(secondes: Float): String {
    val s = secondes.toInt().coerceAtLeast(0)
    return "${s / 60}:${(s % 60).toString().padStart(2, '0')}"
}

/**
 * A voice message in the thread: play or pause, the waveform (played bars
 * strong, the rest pale) and the time, in a bubble of the message's colors.
 * The file is fetched at the first tap, then played right away.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun PieceVocale(deMoi: Boolean, p: Piece, mood: Mood?, appuiLong: () -> Unit, doubleToucher: (() -> Unit)?) {
    val id = p.mediaId
    val chemin = Depot.medias[id]?.takeIf { File(it).isFile }
    val attente = chemin == null && Depot.telechargements.containsKey(id)
    val echec = Vocal.illisibles.containsKey(id) || (chemin == null && !attente && Depot.echecs.containsKey(id))
    val joue = Vocal.enCours == id
    val onde = Vocal.ondes[id]
    // The file arrived: its waveform, and the playback asked for by the tap that fetched it.
    LaunchedEffect(id, chemin) {
        if (chemin != null) {
            Vocal.demanderOnde(id, chemin)
            if (Vocal.attente == id) {
                Vocal.attente = null
                Vocal.basculer(id, chemin)
            }
        }
    }
    LaunchedEffect(joue) {
        while (joue) {
            Vocal.suivre()
            delay(50)
        }
    }
    // The file's own length once read; before that, the one the bridge gave (if any).
    val duree = onde?.duree?.takeIf { it > 0f } ?: p.duree
    val pos = if (joue) Vocal.position else Vocal.pauses[id] ?: 0f
    val fraction = if (duree > 0f) (pos / duree).coerceIn(0f, 1f) else 0f
    // Sent: light on the accent gradient (or the Mood's); received: the accent on the surface.
    val fort: Color
    val pale: Color
    when {
        deMoi && mood != null -> { fort = mood.texteEnvoye; pale = mood.texteEnvoye.copy(alpha = 0.45f) }
        deMoi -> { fort = P.surAccent; pale = P.surAccent.copy(alpha = 0.45f) }
        mood != null -> { fort = mood.texteRecu(P.clair); pale = mood.texteRecu(P.clair).copy(alpha = 0.35f) }
        else -> { fort = P.accent; pale = P.accent.copy(alpha = 0.3f) }
    }
    val f = forme(20.dp)
    Row(
        Modifier.clip(f)
            .let {
                when {
                    mood != null && deMoi -> it.background(mood.envoye)
                    mood != null -> it.background(mood.recue(P.clair))
                    deMoi -> it.background(P.degrade)
                    else -> it.background(P.surface)
                }
            }
            .let { if (!deMoi && P.bordBulle.alpha > 0f) it.border(1.dp, P.bordBulle, f) else it }
            .combinedClickable(
                onClick = {
                    when {
                        chemin != null -> Vocal.basculer(id, chemin)
                        // Not there yet: fetched, then played when it arrives (a failure is retried this way).
                        else -> {
                            Vocal.attente = id
                            Depot.echecs.remove(id)
                            Depot.telecharger(p, original = true)
                        }
                    }
                },
                onLongClick = appuiLong,
                onDoubleClick = doubleToucher,
            )
            .semantics { contentDescription = if (joue) t("Pause") else t("Écouter le message vocal") }
            .padding(start = 12.dp, end = 14.dp, top = 9.dp, bottom = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.size(26.dp), contentAlignment = Alignment.Center) {
            when {
                attente -> CircularProgressIndicator(Modifier.size(18.dp), color = fort, strokeWidth = 2.dp)
                joue -> Row(horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    repeat(2) { Box(Modifier.width(6.dp).height(20.dp).clip(forme(2.dp)).background(fort)) }
                }
                else -> Icon(Icons.Filled.PlayArrow, null, tint = fort, modifier = Modifier.size(26.dp))
            }
        }
        Row(
            Modifier.height(30.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            for (i in 0 until BARRES) {
                val h = onde?.barres?.get(i) ?: 0.15f
                val jouee = (i + 0.5f) / BARRES <= fraction
                Box(Modifier.width(3.dp).height((4 + 26 * h).dp).clip(forme(2.dp)).background(if (jouee) fort else pale))
            }
        }
        Text(
            when {
                echec -> t("Indisponible")
                joue || pos > 0f -> dureeVocale(pos)
                duree > 0f -> dureeVocale(duree)
                else -> "–:––"
            },
            color = if (echec) (if (deMoi) fort else P.danger) else fort,
            fontSize = 12.sp,
        )
    }
}
