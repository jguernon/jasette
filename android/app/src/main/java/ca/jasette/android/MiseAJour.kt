package ca.jasette.android

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageInfo
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.IntentCompat
import androidx.core.content.pm.PackageInfoCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * In-app update, for the APK published on jonathanguernon.net/jasette:
 *
 *  1. [verifier] reads `version.json` (HTTPS, short timeouts; offline, nothing
 *     happens) at startup, at most once every 6 hours, or through the
 *     « Chercher une mise à jour » button in settings;
 *  2. a newer version (higher versionCode) shows a card at the top
 *     of the list: Update or Later (hidden until the next version);
 *  3. Update downloads the APK into the app cache (never on its own:
 *     only when the button is tapped, mobile network or not), checks its
 *     SHA-256, its package name and its certificate (the same as the installed app),
 *     then installs it through a [PackageInstaller] session. Android asks for
 *     confirmation; the "install unknown apps" permission is requested
 *     first, through Android's settings screen.
 *
 * A debug build (installed by adb, signed with the debug key) doesn't
 * update itself: the button only says a release exists.
 */
object MiseAJour {
    private const val PREFS = "mise_a_jour"
    private const val CLE_VERIF = "derniere_verif"
    private const val CLE_IGNOREE = "ignoree"
    private const val CLE_JSON = "version_json"
    private const val INTERVALLE = 6 * 60 * 60 * 1000L
    private const val TAILLE_MAX = 400L * 1024 * 1024
    private const val ACTION_STATUT = "ca.jasette.android.MISE_A_JOUR_STATUT"

    sealed interface Etat {
        data object Repos : Etat
        data object Recherche : Etat
        /** Answer to the button: nothing newer. */
        data object AJour : Etat
        data class Erreur(val message: String) : Etat
        /** [fraction] from 0 to 1, or -1 if the size is unknown. */
        data class Telechargement(val fraction: Float) : Etat
        data object Verification : Etat
        /** The APK is verified; "install unknown apps" is missing. */
        data object Permission : Etat
        /** The session is sent: Android asks for confirmation. */
        data object Installation : Etat
    }

    private val portee = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var app: Context? = null
    private var tache: Job? = null

    /** The most recent published version known (kept between launches). */
    var disponible by mutableStateOf<VersionDispo?>(null)
        private set
    var etat by mutableStateOf<Etat>(Etat.Repos)
        private set
    /** The versionCode postponed (« Plus tard »): its card stays hidden. */
    var ignoree by mutableStateOf(0L)
        private set

    var codeInstalle = 0L
        private set
    var nomInstalle = ""
        private set
    /** A debug build (adb): no update through the app. */
    var debug = false
        private set

    /**
     * Updates through the website's APK exist in this build? False in the
     * « play » variant: the store installs updates, the app never checks
     * version.json nor downloads an APK (no REQUEST_INSTALL_PACKAGES).
     */
    val actif: Boolean get() = BuildConfig.MISE_A_JOUR_SITE

    fun charger(ctx: Context) {
        val a = ctx.applicationContext
        app = a
        debug = (a.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
        try {
            val pi = a.packageManager.getPackageInfo(a.packageName, 0)
            codeInstalle = PackageInfoCompat.getLongVersionCode(pi)
            nomInstalle = pi.versionName.orEmpty()
        } catch (_: Exception) {}
        val p = prefs(a)
        ignoree = p.getLong(CLE_IGNOREE, 0L)
        disponible = if (!actif) null else p.getString(CLE_JSON, null)?.let { VersionDispo.lire(it) }
            ?.takeIf { VersionDispo.plusRecente(it, codeInstalle) }
        // APKs already installed (or abandoned) don't stay in the cache.
        if (disponible == null) dossier(a).deleteRecursively()
    }

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private fun dossier(ctx: Context) = File(ctx.cacheDir, "mise-a-jour")
    private fun fichier(ctx: Context, v: VersionDispo) = File(dossier(ctx), "jasette-${v.versionCode}.apk")

    /** The card at the top of the list: a newer release, not postponed. */
    val carteVisible: Boolean
        get() {
            val d = disponible ?: return false
            if (!actif || debug || !VersionDispo.plusRecente(d, codeInstalle)) return false
            return d.versionCode != ignoree || etat.enCours()
        }

    private fun Etat.enCours() =
        this is Etat.Telechargement || this == Etat.Verification || this == Etat.Permission || this == Etat.Installation

    /** At startup: at most one check every 6 hours, never in debug. */
    fun auDemarrage(ctx: Context) {
        if (debug || !actif) return
        val derniere = prefs(ctx.applicationContext).getLong(CLE_VERIF, 0L)
        val maintenant = System.currentTimeMillis()
        if (maintenant - derniere in 0 until INTERVALLE) return
        verifier(ctx, manuel = false)
    }

    /** Reads version.json. [manuel]: the settings button (the result is reported, even "up to date"). */
    fun verifier(ctx: Context, manuel: Boolean) {
        val a = ctx.applicationContext
        if (!actif || tache?.isActive == true || etat.enCours()) return
        if (manuel) etat = Etat.Recherche
        tache = portee.launch {
            val v = try {
                lireVersion()
            } catch (_: Exception) {
                null
            }
            withContext(Dispatchers.Main) {
                if (v == null) {
                    // Offline or unreadable file: silent at startup.
                    if (manuel) etat = Etat.Erreur(t("Impossible de joindre jonathanguernon.net. Réessaie plus tard."))
                    return@withContext
                }
                prefs(a).edit().putLong(CLE_VERIF, System.currentTimeMillis())
                    .putString(CLE_JSON, v.second).apply()
                val d = v.first
                disponible = d.takeIf { VersionDispo.plusRecente(it, codeInstalle) }
                if (manuel) {
                    etat = if (disponible == null) Etat.AJour else Etat.Repos
                    // The button shows a postponed version again.
                    if (disponible != null) remettre(a, 0L)
                }
            }
        }
    }

    /** version.json and its text; null if the response isn't a readable 200. */
    private fun lireVersion(): Pair<VersionDispo, String>? {
        // The parameter bypasses caches between the app and the site.
        val c = ouvrir("${VersionDispo.ADRESSE_VERSION}?t=${System.currentTimeMillis() / 60_000}")
        try {
            if (c.responseCode != 200) return null
            val octets = c.inputStream.use { it.readNBytesCompat(64 * 1024) }
            val texte = String(octets, Charsets.UTF_8)
            return VersionDispo.lire(texte)?.let { it to texte }
        } finally {
            c.disconnect()
        }
    }

    private fun java.io.InputStream.readNBytesCompat(max: Int): ByteArray {
        val sortie = java.io.ByteArrayOutputStream()
        val tampon = ByteArray(8192)
        while (sortie.size() < max) {
            val n = read(tampon, 0, minOf(tampon.size, max - sortie.size()))
            if (n < 0) break
            sortie.write(tampon, 0, n)
        }
        return sortie.toByteArray()
    }

    /** An HTTPS connection to the site, short timeouts. Redirects don't leave HTTPS. */
    private fun ouvrir(adresse: String): HttpURLConnection {
        require(VersionDispo.adresseSure(adresse.substringBefore('?')))
        val c = URL(adresse).openConnection() as HttpURLConnection
        c.connectTimeout = 6_000
        c.readTimeout = 10_000
        c.instanceFollowRedirects = false
        c.setRequestProperty("User-Agent", "Jasette-Android/$nomInstalle")
        c.setRequestProperty("Cache-Control", "no-cache")
        return c
    }

    /** « Plus tard »: the card hides until the next version. */
    fun plusTard() {
        val d = disponible ?: return
        app?.let { remettre(it, d.versionCode) }
    }

    private fun remettre(ctx: Context, code: Long) {
        ignoree = code
        prefs(ctx).edit().putLong(CLE_IGNOREE, code).apply()
    }

    /** Is the active network metered (mobile)? Only to say so on the button. */
    fun reseauMobile(ctx: Context): Boolean = try {
        val cm = ctx.getSystemService(android.net.ConnectivityManager::class.java)
        cm?.isActiveNetworkMetered == true
    } catch (_: Exception) {
        false
    }

    /** Update (the button): download, verify, install. */
    fun mettreAJour(ctx: Context) {
        val a = ctx.applicationContext
        val connue = disponible ?: return
        if (!actif || debug || tache?.isActive == true) return
        etat = Etat.Telechargement(-1f)
        tache = portee.launch {
            // The version.json read earlier may be old (the APK at its address
            // has since been replaced): read it again, then download; a file
            // that doesn't match (cut short, cached) is downloaded once more.
            val d = runCatching { lireVersion() }.getOrNull()?.also { v ->
                prefs(a).edit().putString(CLE_JSON, v.second).apply()
            }?.first?.takeIf { VersionDispo.plusRecente(it, codeInstalle) } ?: connue
            withContext(Dispatchers.Main) { disponible = d }
            val f = fichier(a, d)
            val erreur = try {
                if (!f.isFile || sha256(f) != d.sha256) {
                    val premier = try { telecharger(d, f); true } catch (e: java.io.IOException) { false }
                    if (!premier || sha256(f) != d.sha256) telecharger(d, f, frais = true)
                }
                withContext(Dispatchers.Main) { etat = Etat.Verification }
                verifierApk(a, d, f)
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                t("Le téléchargement a échoué. Vérifie ta connexion et réessaie.")
            }
            withContext(Dispatchers.Main) {
                if (erreur != null) {
                    f.delete()
                    etat = Etat.Erreur(erreur)
                } else {
                    installer(a)
                }
            }
        }
    }

    private suspend fun telecharger(d: VersionDispo, f: File, frais: Boolean = false) {
        f.parentFile?.let { it.deleteRecursively(); it.mkdirs() }
        // [frais]: a second try, past any cache on the way.
        val c = ouvrir(if (frais) d.url + (if ('?' in d.url) "&" else "?") + "t=${System.currentTimeMillis()}" else d.url)
        try {
            c.readTimeout = 30_000
            if (c.responseCode != 200) throw java.io.IOException("HTTP ${c.responseCode}")
            val total = c.contentLengthLong.takeIf { it > 0 } ?: d.taille
            if (total > TAILLE_MAX) throw java.io.IOException("trop gros")
            var lu = 0L
            var dernier = -1
            val partiel = File(f.path + ".partiel")
            c.inputStream.use { entree ->
                partiel.outputStream().use { sortie ->
                    val tampon = ByteArray(64 * 1024)
                    while (true) {
                        kotlin.coroutines.coroutineContext.ensureActive()
                        val n = entree.read(tampon)
                        if (n < 0) break
                        sortie.write(tampon, 0, n)
                        lu += n
                        if (lu > TAILLE_MAX) throw java.io.IOException("trop gros")
                        val pc = if (total > 0) (lu * 100 / total).toInt() else -1
                        if (pc != dernier) {
                            dernier = pc
                            val fr = if (total > 0) (lu.toFloat() / total).coerceIn(0f, 1f) else -1f
                            withContext(Dispatchers.Main) { etat = Etat.Telechargement(fr) }
                        }
                    }
                }
            }
            // Cut short (the connection closed early): not a whole file.
            if (total > 0 && lu != total) throw java.io.IOException("incomplet")
            if (!partiel.renameTo(f)) throw java.io.IOException("renommage")
        } finally {
            c.disconnect()
        }
    }

    /** null if the APK is good; otherwise, the message for the user. */
    private fun verifierApk(ctx: Context, d: VersionDispo, f: File): String? {
        if (sha256(f) != d.sha256) {
            return t("Le fichier téléchargé ne correspond pas à son empreinte SHA-256. Rien n'a été installé.")
        }
        val pm = ctx.packageManager
        val flags = if (Build.VERSION.SDK_INT >= 28) PackageManager.GET_SIGNING_CERTIFICATES
        else @Suppress("DEPRECATION") PackageManager.GET_SIGNATURES
        @Suppress("DEPRECATION")
        val archive = pm.getPackageArchiveInfo(f.path, flags)
            ?: return t("Le fichier téléchargé n'est pas un APK valide. Rien n'a été installé.")
        if (archive.packageName != ctx.packageName) {
            return t("Le fichier téléchargé n'est pas Jasette. Rien n'a été installé.")
        }
        if (PackageInfoCompat.getLongVersionCode(archive) <= codeInstalle) {
            return t("Le fichier téléchargé n'est pas plus récent que la version installée.")
        }
        @Suppress("DEPRECATION")
        val installee = pm.getPackageInfo(ctx.packageName, flags)
        val a = certificats(archive)
        val i = certificats(installee)
        if (a.isEmpty() || i.isEmpty() || a.intersect(i).isEmpty()) {
            return t("Cette mise à jour n'est pas signée par le même certificat que la Jasette installée : Android la refuserait. Rien n'a été installé.")
        }
        return null
    }

    /** The SHA-256 fingerprints of the signing certificates (with their rotation history). */
    private fun certificats(pi: PackageInfo): Set<String> {
        val signatures = if (Build.VERSION.SDK_INT >= 28) {
            val si = pi.signingInfo ?: return emptySet()
            if (si.hasMultipleSigners()) si.apkContentsSigners else si.signingCertificateHistory
        } else {
            @Suppress("DEPRECATION") pi.signatures
        }
        return signatures.orEmpty().map { hex(MessageDigest.getInstance("SHA-256").digest(it.toByteArray())) }.toSet()
    }

    private fun sha256(f: File): String {
        val md = MessageDigest.getInstance("SHA-256")
        f.inputStream().use { e ->
            val tampon = ByteArray(64 * 1024)
            while (true) {
                val n = e.read(tampon)
                if (n < 0) break
                md.update(tampon, 0, n)
            }
        }
        return hex(md.digest())
    }

    private fun hex(b: ByteArray) = b.joinToString("") { "%02x".format(it) }

    /** Can Jasette install apps? ("install unknown apps") */
    fun installationPermise(ctx: Context): Boolean = ctx.packageManager.canRequestPackageInstalls()

    /** Android's "Install unknown apps" screen, for Jasette. */
    fun ouvrirAutorisation(ctx: Context) {
        val i = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${ctx.packageName}"))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        try {
            ctx.startActivity(i)
        } catch (_: Exception) {
            ctx.startActivity(Intent(Settings.ACTION_SECURITY_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }

    /** Back from Android's settings: the permission is granted, install. */
    fun auRetour(ctx: Context) {
        if (etat == Etat.Permission && installationPermise(ctx)) installer(ctx.applicationContext)
    }

    /** Installs the verified APK through a PackageInstaller session (on the main thread). */
    fun installer(ctx: Context) {
        if (!actif) return
        val d = disponible ?: return
        val f = fichier(ctx, d)
        if (!f.isFile) {
            etat = Etat.Repos
            return
        }
        if (!installationPermise(ctx)) {
            etat = Etat.Permission
            return
        }
        etat = Etat.Installation
        portee.launch {
            val erreur = try {
                // The APK is re-verified just before: the cache could have changed.
                verifierApk(ctx, d, f) ?: run {
                    session(ctx, f)
                    null
                }
            } catch (_: Exception) {
                t("L'installation n'a pas pu commencer.")
            }
            if (erreur != null) withContext(Dispatchers.Main) { etat = Etat.Erreur(erreur) }
        }
    }

    private fun session(ctx: Context, f: File) {
        val installeur = ctx.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(ctx.packageName)
        params.setSize(f.length())
        val id = installeur.createSession(params)
        installeur.openSession(id).use { s ->
            s.openWrite("jasette.apk", 0, f.length()).use { sortie ->
                f.inputStream().use { it.copyTo(sortie, 64 * 1024) }
                s.fsync(sortie)
            }
            val retour = Intent(ctx, MiseAJourRecepteur::class.java).setAction(ACTION_STATUT)
            val drapeaux = PendingIntent.FLAG_UPDATE_CURRENT or
                (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
            s.commit(PendingIntent.getBroadcast(ctx, id, retour, drapeaux).intentSender)
        }
    }

    /** The session's status (MiseAJourRecepteur). */
    internal fun statut(ctx: Context, intent: Intent) {
        when (intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirmer = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_INTENT, Intent::class.java)
                if (confirmer != null) {
                    try {
                        ctx.startActivity(confirmer.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    } catch (_: Exception) {
                        etat = Etat.Erreur(t("L'installation n'a pas pu commencer."))
                    }
                }
            }
            // On success, Android replaces the app (and stops this process).
            PackageInstaller.STATUS_SUCCESS -> etat = Etat.Repos
            // Cancelled by the user: the card comes back, the verified APK stays ready.
            PackageInstaller.STATUS_FAILURE_ABORTED -> etat = Etat.Repos
            PackageInstaller.STATUS_FAILURE_CONFLICT, PackageInstaller.STATUS_FAILURE_INCOMPATIBLE ->
                etat = Etat.Erreur(t("Android refuse cette mise à jour : elle n'est pas signée par le même certificat que la Jasette installée."))
            else -> {
                val m = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
                etat = Etat.Erreur(t("L'installation a échoué.") + (m?.let { " ($it)" } ?: ""))
            }
        }
    }

    /** Clears the error or "up to date" message. */
    /** Android's confirmation was missed: back to « Mettre à jour ». */
    fun annulerInstallation() {
        if (etat == Etat.Installation || etat == Etat.Permission) etat = Etat.Repos
    }

    fun effacerMessage() {
        if (etat is Etat.Erreur || etat == Etat.AJour) etat = Etat.Repos
    }
}

/** Receives the install session's status ([MiseAJour.session]). */
class MiseAJourRecepteur : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        MiseAJour.statut(context, intent)
    }
}
