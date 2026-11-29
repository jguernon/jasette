package ca.jasette.android

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.util.concurrent.Executors

/**
 * « Partager ce que j'écoute sur Spotify » (serveur/PROTOCOLE.md §5.12), Android
 * side: [EcouteMusique] reads Spotify's session and calls [lu]; here,
 * we decide with [MoteurMusique] (anti-burst) and publish through [Notes].
 * Only the device named by the `notes_musique` mark publishes. On the main thread.
 */
object Musique {
    const val SPOTIFY = "com.spotify.music"

    private val principal = Handler(Looper.getMainLooper())
    private val moteur = MoteurMusique()
    private var prefs: android.content.SharedPreferences? = null

    /** What is playing now (null: nothing, or no access). */
    var lecture by mutableStateOf<Ecoute?>(null)
        private set

    /** Is the notification listener connected (access granted)? */
    var branche by mutableStateOf(false)

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences("musique", Context.MODE_PRIVATE)
        prefs = p
        moteur.derniereLecture = p.getLong("derniere_lecture", 0)
        moteur.dernierePublication = p.getLong("derniere_publication", 0)
        moteur.texteMusical = p.getString("texte", null)
        Genres.charger(ctx)
    }

    private fun garder() {
        prefs?.edit()
            ?.putLong("derniere_lecture", moteur.derniereLecture)
            ?.putLong("derniere_publication", moteur.dernierePublication)
            ?.putString("texte", moteur.texteMusical)
            ?.apply()
    }

    /** This device's name, as the `notes_musique` mark keeps it. */
    fun nomAppareil(): String {
        val m = Build.MODEL.orEmpty().trim()
        val f = Build.MANUFACTURER.orEmpty().trim()
        val nom = if (f.isNotEmpty() && !m.startsWith(f, ignoreCase = true)) "$f $m" else m
        return bornerOctets("Android · ${nom.ifEmpty { "téléphone" }}", 128)
    }

    /** Is sharing entrusted to this device? */
    fun actifIci(): Boolean = Marques.notesMusique.isNotEmpty() && Marques.notesMusique == nomAppareil()

    /** Is notification access (needed to read Spotify's session) granted? */
    fun accesAccorde(ctx: Context): Boolean {
        val cn = ComponentName(ctx, EcouteMusique::class.java).flattenToString()
        val liste = Settings.Secure.getString(ctx.contentResolver, "enabled_notification_listeners").orEmpty()
        return liste.split(":").any { it == cn }
    }

    /** Opens Android's screen where notification access is granted. */
    fun ouvrirAcces(ctx: Context) {
        val i = Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { ctx.startActivity(i) }
    }

    /** Enables (on this device) or disables sharing. */
    fun activer(oui: Boolean) {
        if (oui) {
            Marques.choisirNotesMusique(nomAppareil())
            pas()
        } else {
            Marques.choisirNotesMusique("")
            pas()
        }
    }

    /** News from the Spotify session (from any thread). */
    fun lu(e: Ecoute?) {
        principal.post {
            lecture = e
            pas()
        }
    }

    /** An engine step: every minute, and at each change. */
    fun pas() {
        val maintenant = System.currentTimeMillis()
        if (!actifIci()) {
            // Disabled (not entrusted to another device): the music note goes, once.
            if (Marques.notesMusique.isEmpty() && moteur.texteMusical != null) {
                moteur.texteMusical = null
                Notes.effacer("musique")
                garder()
            }
            return
        }
        val services = Notes.choisis()
        val limite = Notes.limite(services)
        val format = Marques.notesMusiqueFormat
        val action = moteur.pas(maintenant, lecture, format, Notes.musicale(maintenant), services.isNotEmpty()) { e ->
            val genre = if (format == "genre" && !e.balado) Genres.genre(e.artiste) { principal.post { pas() } } else ""
            // Genre lookup in progress: wait for the answer (or the next step).
            if (genre == null) null else texteMusique(e, format, genre.ifEmpty { null }, Langue.anglais, limite)
        }
        when (action) {
            is MoteurMusique.Action.Publier -> Notes.publier(action.texte, "musique", services)
            MoteurMusique.Action.Effacer -> Notes.effacer("musique")
            null -> {}
        }
        garder()
    }
}

/**
 * An artist's genre, through MusicBrainz (public API without a key), only
 * for the "genre" format: at most one request per second, a User-Agent
 * without any personal data, and a local artist → genre cache (never
 * the same artist twice). Off the main thread.
 */
object Genres {
    private const val UA = "Jasette/0.1 (https://jonathanguernon.net/jasette)"
    private var prefs: android.content.SharedPreferences? = null
    private val fil = Executors.newSingleThreadExecutor { r -> Thread(r, "genres-musique").apply { isDaemon = true } }
    private val enCours = HashSet<String>()
    /** Failures (network): the time, so as not to retry before an hour. */
    private val echecs = HashMap<String, Long>()
    @Volatile private var derniere = 0L

    fun charger(ctx: Context) {
        prefs = ctx.applicationContext.getSharedPreferences("genres_musique", Context.MODE_PRIVATE)
    }

    /**
     * The kept genre of [artiste] ("": unknown), or null if it must be looked up:
     * the lookup then starts, and [pret] is called on the answer. Main thread.
     */
    fun genre(artiste: String, pret: () -> Unit): String? {
        val cle = artiste.trim().lowercase()
        if (cle.isEmpty()) return ""
        prefs?.getString(cle, null)?.let { return it }
        echecs[cle]?.let { if (System.currentTimeMillis() - it < 3_600_000L) return "" }
        if (cle in enCours) return null
        enCours.add(cle)
        fil.execute {
            val g = chercher(artiste.trim())
            Handler(Looper.getMainLooper()).post {
                enCours.remove(cle)
                if (g == null) echecs[cle] = System.currentTimeMillis()
                else prefs?.edit()?.putString(cle, g)?.apply()
                pret()
            }
        }
        return null
    }

    /** The request (separate thread): the genre, "" if MusicBrainz knows none, null on failure. */
    private fun chercher(artiste: String): String? {
        val attente = 1_100L - (System.currentTimeMillis() - derniere)
        if (attente > 0) Thread.sleep(attente)
        derniere = System.currentTimeMillis()
        val q = URLEncoder.encode("artist:\"${artiste.replace("\"", "")}\"", "UTF-8")
        return try {
            val c = (URL("https://musicbrainz.org/ws/2/artist/?query=$q&limit=1&fmt=json").openConnection() as HttpURLConnection).apply {
                connectTimeout = 10_000
                readTimeout = 10_000
                setRequestProperty("User-Agent", UA)
                setRequestProperty("Accept", "application/json")
            }
            try {
                if (c.responseCode != 200) return null
                val texte = c.inputStream.use { it.readBytes().toString(Charsets.UTF_8) }
                genreMusicBrainz(texte) ?: ""
            } finally {
                c.disconnect()
            }
        } catch (e: Exception) {
            Log.d("jasette", "musicbrainz : ${e.javaClass.simpleName}")
            null
        }
    }
}
